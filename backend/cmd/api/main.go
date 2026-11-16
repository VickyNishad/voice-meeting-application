// Command api runs the VoiceMeetingPlatform REST API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"voicemeetingplatform/backend/internal/app"
	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/database"
	"voicemeetingplatform/backend/internal/logger"
	"voicemeetingplatform/backend/internal/redisclient"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	envFile := flag.String("env-file", "", "optional env file, e.g. ../.env.dev (existing env vars take precedence)")
	health := flag.Bool("healthcheck", false, "probe GET /readyz on API_HTTP_ADDR (container health check) and exit 0 when ready")
	checkOnly := flag.Bool("check-config", false, "validate the configuration, print a summary without secrets and exit")
	flag.Parse()
	if *health {
		return healthcheck()
	}

	if *envFile != "" {
		if err := config.LoadDotEnv(*envFile); err != nil {
			return err
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if *checkOnly {
		fmt.Printf("configuration valid\nenv:      %s\ndatabase: %s (expected %q)\nredis:    %s (tls=%t)\nlivekit:  %s\nstorage:  %s %s\n",
			cfg.Env, cfg.Database.Redacted(), cfg.Database.ExpectedName, cfg.Redis.Addr, cfg.Redis.TLS, cfg.LiveKit.URL,
			cfg.Storage.Provider, storageTarget(cfg))
		return nil
	}

	log := logger.New(os.Stdout, cfg.Log.Level, cfg.Log.Format)
	slog.SetDefault(log)
	// Which environment and targets this process uses (never credentials).
	log.Info("configuration loaded",
		slog.String("env", string(cfg.Env)),
		slog.String("database", cfg.Database.Redacted()),
		slog.String("redis", cfg.Redis.Addr),
		slog.String("livekit", cfg.LiveKit.URL),
		slog.String("storage", cfg.Storage.Provider))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := database.RequireCurrentSchema(cfg.Database.URL); err != nil {
		return err
	}
	pool, err := database.Connect(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	rdb, err := redisclient.Connect(ctx, cfg.Redis)
	if err != nil {
		return err
	}
	defer func() { _ = rdb.Close() }()

	a, err := app.New(cfg, pool, rdb, log, app.Overrides{})
	if err != nil {
		return err
	}
	// Background workers: PTT lease expiry, revoke outbox, LiveKit reconciliation, guard.
	workers := make(chan struct{})
	go func() { defer close(workers); a.Run(ctx) }()
	defer func() { stop(); <-workers }()

	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           a.Handler,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", slog.String("addr", cfg.HTTP.Addr), slog.String("env", string(cfg.Env)))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	log.Info("shutdown complete")
	return nil
}

// storageTarget describes where recordings go (path or bucket/prefix, no credentials).
func storageTarget(cfg *config.Config) string {
	if cfg.Storage.Provider == "s3" {
		return "s3://" + cfg.Storage.S3.Bucket + "/" + cfg.Storage.S3.Prefix + " (" + cfg.Storage.S3.Region + ")"
	}
	return cfg.Storage.LocalPath
}

// healthcheck is used by Docker HEALTHCHECK: the distroless image has no shell
// or curl, so the binary probes its own readiness endpoint.
func healthcheck() error {
	addr := os.Getenv("API_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 4 * time.Second}
	resp, err := c.Get("http://" + addr + "/readyz")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readyz returned %d", resp.StatusCode)
	}
	return nil
}
