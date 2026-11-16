package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// validateEnvironmentIsolation enforces the rules that keep dev, uat and prod
// apart and reject unsafe defaults in deployed environments.
func (c *Config) validateEnvironmentIsolation(r *reader) {
	if c.Env == "" {
		return // APP_ENV itself is already reported
	}

	// Database identity: DATABASE_EXPECTED_NAME must match the URL (and is
	// checked again against the live server at startup).
	dbName := DatabaseName(c.Database.URL)
	switch {
	case c.Database.ExpectedName != "" && dbName != "" && c.Database.ExpectedName != dbName:
		r.fail(fmt.Sprintf("DATABASE_URL points to database %q but DATABASE_EXPECTED_NAME is %q", dbName, c.Database.ExpectedName))
	case c.IsDeployed() && c.Database.ExpectedName == "":
		r.fail(fmt.Sprintf("DATABASE_EXPECTED_NAME is required when APP_ENV=%s (the %s database name)", c.Env, c.Env))
	}

	if c.IsDeployed() {
		if host := hostOf(c.Database.URL); isLoopback(host) {
			r.fail(fmt.Sprintf("DATABASE_URL must point to the managed %s database, not %s", c.Env, host))
		}
		if strings.Contains(c.Database.URL, "sslmode=disable") {
			r.fail(fmt.Sprintf("DATABASE_URL must not use sslmode=disable when APP_ENV=%s", c.Env))
		}
		if c.Redis.Password == "" {
			r.fail(fmt.Sprintf("REDIS_PASSWORD is required when APP_ENV=%s", c.Env))
		}
		// Placeholders from the .env templates must never reach a deployment.
		for name, v := range map[string]string{
			"JWT_SIGNING_KEY":          string(c.Auth.JWTSigningKey),
			"LIVEKIT_API_KEY":          c.LiveKit.APIKey,
			"LIVEKIT_API_SECRET":       c.LiveKit.APISecret,
			"SMTP_FROM":                c.SMTP.From,
			"PUBLIC_BASE_URL":          c.URLs.PublicBase,
			"ADMIN_DASHBOARD_URL":      c.URLs.AdminDashboard,
			"RECORDING_CONSENT_NOTICE": c.Meetings.ConsentNotice,
		} {
			if strings.Contains(v, "CHANGE_ME") {
				r.fail(fmt.Sprintf("%s still contains a CHANGE_ME placeholder (APP_ENV=%s)", name, c.Env))
			}
		}
	}

	if c.IsProduction() {
		if c.Log.Level == "debug" {
			r.fail("LOG_LEVEL=debug is not allowed in prod")
		}
		if c.Log.Format != "json" {
			r.fail("LOG_FORMAT must be json in prod (structured logs)")
		}
		for name, u := range map[string]string{
			"PUBLIC_BASE_URL": c.URLs.PublicBase, "ADMIN_DASHBOARD_URL": c.URLs.AdminDashboard, "LIVEKIT_URL": c.LiveKit.URL,
		} {
			if isLoopback(hostOf(u)) {
				r.fail(name + " must not point to localhost in prod")
			}
		}
		for _, o := range c.HTTP.CORSAllowedOrigins {
			if isLoopback(hostOf(o)) {
				r.fail(fmt.Sprintf("API_CORS_ALLOWED_ORIGINS entry %q must not be localhost in prod", o))
			}
		}
	}
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func isLoopback(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "host.docker.internal":
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// renamed fails when a setting that was renamed is still present, so an old
// .env file can never be silently ignored.
func (r *reader) renamed(oldKey, newKey string) {
	if v, ok := r.lookup(oldKey); ok && strings.TrimSpace(v) != "" {
		r.fail(fmt.Sprintf("%s was renamed to %s; update your environment file", oldKey, newKey))
	}
}
