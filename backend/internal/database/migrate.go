package database

import (
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers pgx5:// driver
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"voicemeetingplatform/backend/migrations"
)

// Migrator applies the embedded schema migrations.
type Migrator struct {
	m *migrate.Migrate
}

// NewMigrator creates a migrator for the given postgres:// URL.
func NewMigrator(databaseURL string) (*Migrator, error) {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return nil, fmt.Errorf("load embedded migrations: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, toMigrateURL(databaseURL))
	if err != nil {
		// golang-migrate errors may echo the URL; do not wrap to avoid leaking credentials.
		return nil, errors.New("connect migrator: unable to open database (check DATABASE_URL)")
	}
	return &Migrator{m: m}, nil
}

// Up applies all pending migrations. No pending migrations is not an error.
func (mg *Migrator) Up() error { return ignoreNoChange(mg.m.Up()) }

// Steps applies n migrations (negative n rolls back).
func (mg *Migrator) Steps(n int) error { return ignoreNoChange(mg.m.Steps(n)) }

// Down rolls back every migration. Destructive: callers must guard its use.
func (mg *Migrator) Down() error { return ignoreNoChange(mg.m.Down()) }

// Version reports the current schema version and whether it is dirty.
// Version 0 means no migration has been applied.
func (mg *Migrator) Version() (uint, bool, error) {
	v, dirty, err := mg.m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return 0, false, nil
	}
	return v, dirty, err
}

// Force sets the version without running migrations (dirty-state recovery).
func (mg *Migrator) Force(version int) error { return mg.m.Force(version) }

// Close releases the migrator's resources.
func (mg *Migrator) Close() error {
	srcErr, dbErr := mg.m.Close()
	return errors.Join(srcErr, dbErr)
}

func ignoreNoChange(err error) error {
	if errors.Is(err, migrate.ErrNoChange) {
		return nil
	}
	return err
}

// toMigrateURL converts postgres:// URLs to the pgx5:// scheme golang-migrate expects.
func toMigrateURL(u string) string {
	for _, prefix := range []string{"postgres://", "postgresql://"} {
		if strings.HasPrefix(u, prefix) {
			return "pgx5://" + strings.TrimPrefix(u, prefix)
		}
	}
	return u
}

// LatestVersion is the highest embedded migration version.
func LatestVersion() (uint, error) {
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		return 0, err
	}
	var latest uint
	for _, e := range entries {
		var v uint
		if _, err := fmt.Sscanf(e.Name(), "%d_", &v); err == nil && v > latest {
			latest = v
		}
	}
	return latest, nil
}

// RequireCurrentSchema fails unless the database is at the embedded schema
// version and not dirty (the API must not run against an outdated schema).
func RequireCurrentSchema(databaseURL string) error {
	want, err := LatestVersion()
	if err != nil {
		return err
	}
	mg, err := NewMigrator(databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = mg.Close() }()
	v, dirty, err := mg.Version()
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if dirty || v != want {
		return fmt.Errorf("database schema is at version %d (dirty=%v) but this build requires %d: run `migrate up`", v, dirty, want)
	}
	return nil
}
