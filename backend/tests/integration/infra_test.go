//go:build integration

// Integration tests run against the real local Docker stack:
//
//	docker compose up -d postgres redis
//	go test -tags=integration ./tests/integration/...
//
// Configuration comes from the environment or the repository-root .env.
package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/database"
	"voicemeetingplatform/backend/internal/handler"
	"voicemeetingplatform/backend/internal/redisclient"
	"voicemeetingplatform/backend/internal/server"
)

func loadConfig(t *testing.T) *config.Config {
	t.Helper()
	if err := config.LoadDotEnv("../../../.env.dev"); err != nil {
		t.Fatalf("load .env.dev: %v", err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	return cfg
}

func TestInfrastructure_ReadinessAgainstRealDependencies(t *testing.T) {
	cfg := loadConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := database.Connect(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	var version string
	if err := pool.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		t.Fatalf("query: %v", err)
	}
	t.Logf("postgres server_version=%s", version)

	rdb, err := redisclient.Connect(ctx, cfg.Redis)
	if err != nil {
		t.Fatalf("redis: %v", err)
	}
	defer func() { _ = rdb.Close() }()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	health := handler.NewHealthHandler(log, 3*time.Second, map[string]handler.Checker{
		"postgres": handler.CheckerFunc(pool.Ping),
		"redis":    handler.CheckerFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
	})
	router := server.NewRouter(server.Deps{Log: log, Health: health})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("readyz: %d %s", rec.Code, rec.Body.String())
	}
}

func TestInfrastructure_RedisRejectsWrongPassword(t *testing.T) {
	cfg := loadConfig(t)
	bad := cfg.Redis
	bad.Password = "definitely-wrong"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if c, err := redisclient.Connect(ctx, bad); err == nil {
		_ = c.Close()
		t.Fatal("expected authentication failure with wrong Redis password")
	}
}
