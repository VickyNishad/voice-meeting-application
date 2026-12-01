// Package database owns the PostgreSQL connection pool (pgx).
package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"voicemeetingplatform/backend/internal/config"
)

// Connect creates a pgx pool and verifies connectivity.
func Connect(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		// Do not wrap err: it may echo the connection string, including the password.
		return nil, fmt.Errorf("parse DATABASE_URL: invalid connection string")
	}
	pc.MaxConns = cfg.MaxConns
	if cfg.ConnectTimeout > 0 {
		pc.ConnConfig.ConnectTimeout = cfg.ConnectTimeout
	}
	pc.MinConns = cfg.MinConns
	pc.MaxConnLifetime = time.Hour
	pc.MaxConnIdleTime = 15 * time.Minute
	pc.HealthCheckPeriod = 30 * time.Second
	pc.ConnConfig.RuntimeParams["application_name"] = "voicemeeting-api"
	pc.ConnConfig.Tracer = queryTracer{} // per-request statement counts in the access log
	// Guard against runaway queries holding connections indefinitely.
	pc.ConnConfig.RuntimeParams["statement_timeout"] = "30000"

	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	timeout := cfg.ConnectTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres (%s): %w", cfg.Redacted(), err)
	}
	// Environment isolation: refuse to run against a database other than the
	// configured one (DATABASE_EXPECTED_NAME; required in uat and prod).
	if cfg.ExpectedName != "" {
		var name string
		if err := pool.QueryRow(pingCtx, "SELECT current_database()").Scan(&name); err != nil {
			pool.Close()
			return nil, fmt.Errorf("read current database: %w", err)
		}
		if name != cfg.ExpectedName {
			pool.Close()
			return nil, fmt.Errorf("connected to database %q but DATABASE_EXPECTED_NAME is %q; refusing to start", name, cfg.ExpectedName)
		}
	}
	return pool, nil
}
