// Command migrate applies the embedded database schema migrations.
//
//	migrate [--env-file ../.env] up              apply all pending migrations
//	migrate [--env-file ../.env] version         print current version
//	migrate [--env-file ../.env] down -steps N   roll back N migrations
//	migrate [--env-file ../.env] force V         mark version V clean (dirty-state recovery)
//
// Rolling back is refused when APP_ENV=production.
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"

	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/database"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	envFile := fs.String("env-file", "", "optional .env file (existing env vars take precedence)")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *envFile != "" {
		if err := config.LoadDotEnv(*envFile); err != nil {
			return err
		}
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: migrate [--env-file F] up|version|down -steps N|force V")
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	m, err := database.NewMigrator(dbURL)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	switch cmd := fs.Arg(0); cmd {
	case "up":
		if err := m.Up(); err != nil {
			return err
		}
	case "down":
		if os.Getenv("APP_ENV") == string(config.EnvProduction) {
			return fmt.Errorf("down is disabled when APP_ENV=production")
		}
		downFS := flag.NewFlagSet("down", flag.ContinueOnError)
		steps := downFS.Int("steps", 0, "number of migrations to roll back")
		if err := downFS.Parse(fs.Args()[1:]); err != nil {
			return err
		}
		if *steps <= 0 {
			return fmt.Errorf("down requires -steps N (N > 0); full rollback is intentionally not offered")
		}
		if err := m.Steps(-*steps); err != nil {
			return err
		}
	case "force":
		if fs.NArg() != 2 {
			return fmt.Errorf("usage: migrate force VERSION")
		}
		v, err := strconv.Atoi(fs.Arg(1))
		if err != nil {
			return fmt.Errorf("invalid version %q", fs.Arg(1))
		}
		if err := m.Force(v); err != nil {
			return err
		}
	case "version":
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}

	v, dirty, err := m.Version()
	if err != nil {
		return err
	}
	fmt.Printf("schema version %d (dirty=%t)\n", v, dirty)
	return nil
}
