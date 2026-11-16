// Command migrate applies the embedded database schema migrations to ONE
// explicitly selected environment. The API never migrates by itself (it only
// refuses to start on an outdated schema).
//
//	migrate --env dev [--env-file ../.env.dev] version
//	migrate --env dev [--env-file ../.env.dev] up
//	migrate --env uat --confirm-database <name> up
//	migrate --env dev down -steps N          (refused for prod)
//	migrate --env dev force V                (dirty-state recovery)
//
// Safety:
//   - --env is mandatory and must equal APP_ENV from the environment/env file;
//   - the target (host and database, never credentials), the current version
//     and the latest embedded version are printed before anything changes;
//   - for uat and prod every changing command (up, down, force) additionally
//     requires --confirm-database equal to the connected database name, and
//     DATABASE_EXPECTED_NAME (when set) must match too;
//   - down is never allowed for prod; full rollback is never offered.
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
	envFile := fs.String("env-file", "", "optional env file (existing env vars take precedence)")
	envFlag := fs.String("env", "", "target environment: dev | uat | prod (required, must equal APP_ENV)")
	confirm := fs.String("confirm-database", "", "uat/prod: the target database name, typed out to confirm")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *envFile != "" {
		if err := config.LoadDotEnv(*envFile); err != nil {
			return err
		}
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: migrate --env dev|uat|prod [--env-file F] [--confirm-database NAME] up|version|down -steps N|force V")
	}

	target, err := config.ParseEnvironment(*envFlag)
	if err != nil {
		return fmt.Errorf("--env: %w", err)
	}
	appEnv, err := config.ParseEnvironment(os.Getenv("APP_ENV"))
	if err != nil {
		return err
	}
	if appEnv != target {
		return fmt.Errorf("--env %s does not match APP_ENV=%s in the loaded configuration; refusing", target, appEnv)
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	dbName := config.DatabaseName(dbURL)
	if exp := os.Getenv("DATABASE_EXPECTED_NAME"); exp != "" && exp != dbName {
		return fmt.Errorf("DATABASE_URL points to %q but DATABASE_EXPECTED_NAME is %q; refusing", dbName, exp)
	}

	m, err := database.NewMigrator(dbURL)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	cur, dirty, err := m.Version()
	if err != nil {
		return err
	}
	latest, err := database.LatestVersion()
	if err != nil {
		return err
	}
	fmt.Printf("environment: %s\ntarget:      %s\nversion:     %d (dirty=%t), latest available %d\n",
		target, config.RedactDatabaseURL(dbURL), cur, dirty, latest)

	cmd := fs.Arg(0)
	changing := cmd == "up" || cmd == "down" || cmd == "force"
	if changing && target != config.EnvDev && *confirm != dbName {
		return fmt.Errorf("APP_ENV=%s: add --confirm-database %s to confirm this %s against that database", target, dbName, cmd)
	}

	switch cmd {
	case "up":
		if err := m.Up(); err != nil {
			return err
		}
	case "down":
		if target == config.EnvProd {
			return fmt.Errorf("down is disabled for prod")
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
		return nil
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
