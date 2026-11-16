// Package config loads and validates process configuration from environment
// variables. Configuration is validated once at startup; the process refuses
// to start with missing or invalid values rather than falling back to unsafe
// defaults.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // RECORDING_TIME_ZONE works without host tzdata

	"voicemeetingplatform/backend/internal/domain/retention"
)

// Environment identifies the deployment environment. There are exactly three;
// anything else (including the pre-2026-11-14 names local, development and
// production) is rejected at startup.
type Environment string

const (
	EnvDev  Environment = "dev"  // local development (Windows host or Docker)
	EnvUAT  Environment = "uat"  // user acceptance testing (deployed)
	EnvProd Environment = "prod" // production (deployed)
)

// Environments lists the valid values of APP_ENV.
var Environments = []Environment{EnvDev, EnvUAT, EnvProd}

// ParseEnvironment validates an APP_ENV value.
func ParseEnvironment(s string) (Environment, error) {
	switch e := Environment(strings.TrimSpace(s)); e {
	case EnvDev, EnvUAT, EnvProd:
		return e, nil
	case "":
		return "", errors.New("APP_ENV is required (dev|uat|prod)")
	case "local", "development", "production":
		return "", fmt.Errorf("APP_ENV %q is no longer supported; use dev, uat or prod", s)
	default:
		return "", fmt.Errorf("APP_ENV %q is invalid (dev|uat|prod)", s)
	}
}

// Config is the fully validated application configuration.
type Config struct {
	Env      Environment
	HTTP     HTTPConfig
	Log      LogConfig
	Database DatabaseConfig
	Redis    RedisConfig
	// Retention holds optional legal/business limits. Unset means no limit
	// (ADR-0001 §2); the technical range is always enforced.
	Retention retention.Limits
	Auth      AuthConfig
	URLs      URLConfig
	SMTP      SMTPConfig
	Storage   StorageConfig
	LiveKit   LiveKitConfig
	PTT       PTTConfig
	Meetings  MeetingConfig
}

// LiveKitConfig configures the SFU integration. The API secret never leaves the backend.
type LiveKitConfig struct {
	URL       string // WebSocket URL given to clients
	APIURL    string // HTTP(S) URL for RoomService (server-to-server)
	APIKey    string
	APISecret string
	TokenTTL  time.Duration // validity of minted join tokens (LiveKit refreshes while connected)
}

// PTTConfig holds the server-enforced PTT values (ADR-0005 §6). All are
// PROVISIONAL engineering defaults, not product limits.
type PTTConfig struct {
	LeaseTTL       time.Duration
	GrantTimeout   time.Duration
	RevokeTimeout  time.Duration
	StartLimit     int
	StartWindow    time.Duration
	WorkerInterval time.Duration // lease expiry + revoke outbox
}

// MeetingConfig configures meeting runtime behaviour.
type MeetingConfig struct {
	MaxParticipants   int           // hard cap 300 (schema check)
	ReconcileInterval time.Duration // LiveKit state vs. database
	ConsentNotice     string        // placeholder until legal wording is approved (L-1)
	GuardEnabled      bool          // in-room lease guard (ADR-0005 §4)
	// RecordingEnabled starts the recorder with every meeting (default true;
	// COMPLETE + per-PTT recordings). FFmpegPath mixes the captured audio.
	RecordingEnabled bool
	FFmpegPath       string
	// RecordingTimeZone is used in readable recording names (default Asia/Kolkata).
	RecordingTimeZone string
	// AdminRefreshCookieSecure sets the Secure attribute (browsers accept Secure on http://localhost).
	AdminRefreshCookieSecure bool
}

// AuthConfig configures credentials, sessions and brute-force protection.
type AuthConfig struct {
	JWTSigningKey    []byte
	AccessTokenTTL   time.Duration
	AdminRefreshTTL  time.Duration
	UserRefreshTTL   time.Duration
	InvitationTTL    time.Duration
	PasswordResetTTL time.Duration
	EmailChangeTTL   time.Duration
	LoginLimit       int
	LoginIPLimit     int
	LoginWindow      time.Duration
	// TrustedProxies are CIDRs whose X-Forwarded-For header is honoured.
	TrustedProxies []netip.Prefix
}

// URLConfig holds externally visible base URLs (no production domain is assumed).
type URLConfig struct {
	PublicBase     string // permanent access links
	AdminDashboard string // invitation and password-reset links
}

// SMTPConfig configures outgoing email.
type SMTPConfig struct {
	Host     string
	Port     int
	From     string
	Username string
	Password string
}

// StorageConfig configures recording object storage: local filesystem in dev,
// AWS S3 in uat and prod (STORAGE_PROVIDER must match APP_ENV).
type StorageConfig struct {
	Provider  string // storage.DriverLocal | storage.DriverS3 (STORAGE_PROVIDER)
	LocalPath string // LOCAL_RECORDING_PATH (dev only)
	S3        S3StorageConfig
	// Lifetimes of signed (local) or presigned (S3) recording URLs.
	PlaybackURLTTL time.Duration
	DownloadURLTTL time.Duration
}

type HTTPConfig struct {
	Addr               string
	CORSAllowedOrigins []string
	ReadHeaderTimeout  time.Duration
	ReadTimeout        time.Duration
	WriteTimeout       time.Duration
	IdleTimeout        time.Duration
	ShutdownTimeout    time.Duration
}

type LogConfig struct {
	Level  string // debug | info | warn | error
	Format string // text | json
}

type DatabaseConfig struct {
	URL            string
	MaxConns       int32
	MinConns       int32
	ConnectTimeout time.Duration
	// ExpectedName, when set, must equal current_database() of the connected
	// server (checked at startup). Required in uat and prod so an environment
	// can never run against another environment's database.
	ExpectedName string
}

// Redacted describes the database target without credentials, e.g.
// "host=db.example.com db=meet" (safe to log).
func (d DatabaseConfig) Redacted() string { return RedactDatabaseURL(d.URL) }

// RedactDatabaseURL returns host and database name of a postgres URL, never
// the user name or password.
func RedactDatabaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "host=? db=?"
	}
	return fmt.Sprintf("host=%s db=%s", u.Hostname(), strings.TrimPrefix(u.Path, "/"))
}

// DatabaseName is the database name in a postgres URL ("" if none).
func DatabaseName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Path, "/")
}

type RedisConfig struct {
	Addr     string
	Password string
	DB       int
	// KeyPrefix namespaces every key the backend writes (rate limits, deny-list).
	KeyPrefix   string
	TLS         bool          // REDIS_TLS: connect over TLS (managed Redis)
	DialTimeout time.Duration // REDIS_DIAL_TIMEOUT
}

// Load reads configuration from the process environment.
func Load() (*Config, error) {
	return LoadFrom(os.LookupEnv)
}

// LookupFunc matches os.LookupEnv; injected for testability.
type LookupFunc func(key string) (string, bool)

// LoadFrom reads configuration using the supplied lookup function.
// All validation problems are collected and reported together.
func LoadFrom(lookup LookupFunc) (*Config, error) {
	r := reader{lookup: lookup}
	env, envErr := ParseEnvironment(r.str("APP_ENV", ""))
	if envErr != nil {
		r.fail(envErr.Error())
	}
	// Renamed settings fail loudly instead of being silently ignored.
	r.renamed("STORAGE_DRIVER", "STORAGE_PROVIDER")
	r.renamed("STORAGE_LOCAL_ROOT", "LOCAL_RECORDING_PATH")
	r.renamed("STORAGE_S3_BUCKET", "S3_BUCKET")
	r.renamed("STORAGE_S3_REGION", "AWS_REGION")
	r.renamed("STORAGE_S3_PREFIX", "S3_PREFIX")
	r.renamed("STORAGE_S3_KMS_KEY_ID", "S3_KMS_KEY_ID")
	r.renamed("STORAGE_S3_ENDPOINT", "S3_ENDPOINT")
	r.renamed("STORAGE_S3_FORCE_PATH_STYLE", "S3_FORCE_PATH_STYLE")
	r.renamed("RECORDING_URL_TTL", "RECORDING_PLAYBACK_URL_TTL and RECORDING_DOWNLOAD_URL_TTL")

	cfg := &Config{
		Env: env,
		HTTP: HTTPConfig{
			Addr:               r.str("API_HTTP_ADDR", ":8080"),
			CORSAllowedOrigins: r.list("API_CORS_ALLOWED_ORIGINS"),
			ReadHeaderTimeout:  10 * time.Second,
			ReadTimeout:        30 * time.Second,
			WriteTimeout:       60 * time.Second,
			IdleTimeout:        120 * time.Second,
			ShutdownTimeout:    20 * time.Second,
		},
		Log: LogConfig{
			Level:  strings.ToLower(r.str("LOG_LEVEL", "info")),
			Format: strings.ToLower(r.str("LOG_FORMAT", "json")),
		},
		Database: DatabaseConfig{
			URL:            r.required("DATABASE_URL"),
			MaxConns:       int32(r.intRange("DATABASE_MAX_CONNS", 20, 1, 1000)),
			MinConns:       int32(r.intRange("DATABASE_MIN_CONNS", 2, 0, 1000)),
			ConnectTimeout: r.duration("DATABASE_CONNECT_TIMEOUT", 10*time.Second, time.Second, 2*time.Minute),
			ExpectedName:   r.str("DATABASE_EXPECTED_NAME", ""),
		},
		Redis: RedisConfig{
			Addr:        r.required("REDIS_ADDR"),
			Password:    r.str("REDIS_PASSWORD", ""),
			DB:          r.intRange("REDIS_DB", 1, 0, 15),
			KeyPrefix:   r.str("REDIS_KEY_PREFIX", "vm:"),
			TLS:         r.boolean("REDIS_TLS", false),
			DialTimeout: r.duration("REDIS_DIAL_TIMEOUT", 5*time.Second, time.Second, time.Minute),
		},
		Retention: retention.Limits{
			MinDays: r.optionalInt("RETENTION_MIN_DAYS"),
			MaxDays: r.optionalInt("RETENTION_MAX_DAYS"),
		},
		Auth: AuthConfig{
			JWTSigningKey:    []byte(r.required("JWT_SIGNING_KEY")),
			AccessTokenTTL:   r.duration("ACCESS_TOKEN_TTL", 15*time.Minute, time.Minute, time.Hour),
			AdminRefreshTTL:  r.duration("ADMIN_REFRESH_TTL", 7*24*time.Hour, time.Hour, 90*24*time.Hour),
			UserRefreshTTL:   r.duration("USER_REFRESH_TTL", 30*24*time.Hour, time.Hour, 365*24*time.Hour),
			InvitationTTL:    r.duration("INVITATION_TTL", 72*time.Hour, time.Hour, 30*24*time.Hour),
			PasswordResetTTL: r.duration("PASSWORD_RESET_TTL", 30*time.Minute, 5*time.Minute, 24*time.Hour),
			EmailChangeTTL:   r.duration("EMAIL_CHANGE_TTL", 24*time.Hour, 15*time.Minute, 7*24*time.Hour),
			LoginLimit:       r.intRange("LOGIN_RATE_LIMIT", 10, 1, 1000),
			LoginIPLimit:     r.intRange("LOGIN_IP_RATE_LIMIT", 50, 1, 100000),
			LoginWindow:      r.duration("LOGIN_RATE_WINDOW", 15*time.Minute, time.Minute, 24*time.Hour),
			TrustedProxies:   r.prefixes("TRUSTED_PROXIES"),
		},
		URLs: URLConfig{
			PublicBase:     strings.TrimRight(r.required("PUBLIC_BASE_URL"), "/"),
			AdminDashboard: strings.TrimRight(r.required("ADMIN_DASHBOARD_URL"), "/"),
		},
		SMTP: SMTPConfig{
			Host:     r.str("SMTP_HOST", "localhost"),
			Port:     r.intRange("SMTP_PORT", 25, 1, 65535),
			From:     r.required("SMTP_FROM"),
			Username: r.str("SMTP_USERNAME", ""),
			Password: r.str("SMTP_PASSWORD", ""),
		},
		Storage: StorageConfig{
			Provider:  strings.ToLower(r.str("STORAGE_PROVIDER", "")),
			LocalPath: r.str("LOCAL_RECORDING_PATH", ""),
			S3: S3StorageConfig{
				Bucket:       r.str("S3_BUCKET", ""),
				Region:       r.str("AWS_REGION", ""),
				Prefix:       r.str("S3_PREFIX", ""),
				KMSKeyID:     r.str("S3_KMS_KEY_ID", ""),
				Endpoint:     r.str("S3_ENDPOINT", ""),
				UsePathStyle: r.boolean("S3_FORCE_PATH_STYLE", false),
			},
			PlaybackURLTTL: r.duration("RECORDING_PLAYBACK_URL_TTL", 5*time.Minute, 30*time.Second, time.Hour),
			DownloadURLTTL: r.duration("RECORDING_DOWNLOAD_URL_TTL", 5*time.Minute, 30*time.Second, time.Hour),
		},
		LiveKit: LiveKitConfig{
			URL:       r.required("LIVEKIT_URL"),
			APIURL:    r.str("LIVEKIT_API_URL", ""),
			APIKey:    r.required("LIVEKIT_API_KEY"),
			APISecret: r.required("LIVEKIT_API_SECRET"),
			TokenTTL:  r.duration("LIVEKIT_TOKEN_TTL", 10*time.Minute, time.Minute, time.Hour),
		},
		PTT: PTTConfig{
			LeaseTTL:       r.duration("PTT_LEASE_TTL", 10*time.Second, 2*time.Second, 5*time.Minute),
			GrantTimeout:   r.duration("PTT_GRANT_TIMEOUT", 2*time.Second, 100*time.Millisecond, 30*time.Second),
			RevokeTimeout:  r.duration("PTT_REVOKE_TIMEOUT", 2*time.Second, 100*time.Millisecond, 30*time.Second),
			StartLimit:     r.intRange("PTT_START_LIMIT", 30, 1, 10000),
			StartWindow:    r.duration("PTT_START_WINDOW", 10*time.Second, time.Second, time.Hour),
			WorkerInterval: r.duration("PTT_WORKER_INTERVAL", time.Second, 100*time.Millisecond, time.Minute),
		},
		Meetings: MeetingConfig{
			MaxParticipants:          r.intRange("MEETING_MAX_PARTICIPANTS", 300, 1, 300),
			ReconcileInterval:        r.duration("MEETING_RECONCILE_INTERVAL", 15*time.Second, time.Second, 10*time.Minute),
			ConsentNotice:            r.str("RECORDING_CONSENT_NOTICE", ""),
			GuardEnabled:             r.str("PTT_GUARD_ENABLED", "true") == "true",
			RecordingEnabled:         r.boolean("RECORDING_ENABLED", true),
			FFmpegPath:               r.str("FFMPEG_PATH", "ffmpeg"),
			RecordingTimeZone:        r.str("RECORDING_TIME_ZONE", "Asia/Kolkata"),
			AdminRefreshCookieSecure: r.str("ADMIN_REFRESH_COOKIE_SECURE", "true") == "true",
		},
	}

	cfg.validate(&r)
	if len(r.errs) > 0 {
		return nil, fmt.Errorf("invalid configuration: %w", errors.Join(r.errs...))
	}
	return cfg, nil
}

// IsProduction reports whether strict production rules apply.
func (c *Config) IsProduction() bool { return c.Env == EnvProd }

// IsDeployed reports whether this is a deployed environment (uat or prod):
// S3 storage, a managed database and an explicit database identity check.
func (c *Config) IsDeployed() bool { return c.Env == EnvUAT || c.Env == EnvProd }

func (c *Config) validate(r *reader) {
	if err := c.Retention.Validate(); err != nil {
		r.fail(err.Error())
	}
	if len(c.Auth.JWTSigningKey) > 0 && len(c.Auth.JWTSigningKey) < 32 {
		r.fail("JWT_SIGNING_KEY must be at least 32 bytes")
	}
	if c.LiveKit.APIURL == "" {
		c.LiveKit.APIURL = strings.Replace(strings.Replace(c.LiveKit.URL, "wss://", "https://", 1), "ws://", "http://", 1)
	}
	if c.IsProduction() && !strings.HasPrefix(c.LiveKit.URL, "wss://") {
		r.fail("LIVEKIT_URL must use wss:// in prod")
	}
	if c.IsProduction() && !c.Meetings.AdminRefreshCookieSecure {
		r.fail("ADMIN_REFRESH_COOKIE_SECURE must be true in prod")
	}
	for _, o := range c.HTTP.CORSAllowedOrigins {
		if strings.Contains(o, "*") || o == "null" {
			r.fail("API_CORS_ALLOWED_ORIGINS must list explicit origins (no wildcards; credentials are allowed)")
		}
	}
	if len(c.LiveKit.APISecret) > 0 && len(c.LiveKit.APISecret) < 32 {
		r.fail("LIVEKIT_API_SECRET must be at least 32 characters")
	}
	for name, u := range map[string]string{"PUBLIC_BASE_URL": c.URLs.PublicBase, "ADMIN_DASHBOARD_URL": c.URLs.AdminDashboard} {
		if u == "" {
			continue
		}
		pu, err := url.Parse(u)
		if err != nil || pu.Host == "" || (pu.Scheme != "http" && pu.Scheme != "https") || pu.RawQuery != "" || pu.Fragment != "" {
			r.fail(name + " must be an absolute http(s) URL without query or fragment")
		} else if c.IsProduction() && pu.Scheme != "https" {
			r.fail(name + " must use https in prod")
		}
	}
	c.validateStorage(r)
	if c.Auth.AccessTokenTTL >= c.Auth.AdminRefreshTTL {
		r.fail("ACCESS_TOKEN_TTL must be shorter than ADMIN_REFRESH_TTL")
	}

	c.validateEnvironmentIsolation(r)
	if _, err := time.LoadLocation(c.Meetings.RecordingTimeZone); err != nil {
		r.fail(fmt.Sprintf("RECORDING_TIME_ZONE %q is not a known time zone (e.g. Asia/Kolkata, UTC)", c.Meetings.RecordingTimeZone))
	}

	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		r.fail(fmt.Sprintf("LOG_LEVEL %q is invalid (debug|info|warn|error)", c.Log.Level))
	}
	switch c.Log.Format {
	case "text", "json":
	default:
		r.fail(fmt.Sprintf("LOG_FORMAT %q is invalid (text|json)", c.Log.Format))
	}

	if c.Database.MinConns > c.Database.MaxConns {
		r.fail("DATABASE_MIN_CONNS must not exceed DATABASE_MAX_CONNS")
	}
	if c.Database.URL != "" {
		if u, err := url.Parse(c.Database.URL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			r.fail("DATABASE_URL must be a postgres:// URL")
		}
	}

	for _, o := range c.HTTP.CORSAllowedOrigins {
		if o == "*" {
			r.fail("API_CORS_ALLOWED_ORIGINS must list explicit origins; '*' is not allowed")
			continue
		}
		u, err := url.Parse(o)
		if err != nil || u.Scheme == "" || u.Host == "" || (u.Path != "" && u.Path != "/") {
			r.fail(fmt.Sprintf("API_CORS_ALLOWED_ORIGINS entry %q must be an origin like https://host[:port]", o))
			continue
		}
		if c.IsProduction() && u.Scheme != "https" {
			r.fail(fmt.Sprintf("API_CORS_ALLOWED_ORIGINS entry %q must use https in production", o))
		}
	}

}

type reader struct {
	lookup LookupFunc
	errs   []error
}

func (r *reader) fail(msg string) { r.errs = append(r.errs, errors.New(msg)) }

func (r *reader) str(key, def string) string {
	if v, ok := r.lookup(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func (r *reader) required(key string) string {
	v := r.str(key, "")
	if v == "" {
		r.fail(key + " is required")
	}
	return v
}

func (r *reader) list(key string) []string {
	raw := r.str(key, "")
	if raw == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.TrimRight(p, "/"))
		}
	}
	return out
}

func (r *reader) intRange(key string, def, min, max int) int {
	raw := r.str(key, "")
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		r.fail(fmt.Sprintf("%s must be an integer", key))
		return def
	}
	if n < min || n > max {
		r.fail(fmt.Sprintf("%s must be between %d and %d", key, min, max))
		return def
	}
	return n
}

// optionalInt returns nil when key is unset or empty.
func (r *reader) optionalInt(key string) *int {
	raw := r.str(key, "")
	if raw == "" {
		return nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		r.fail(fmt.Sprintf("%s must be an integer", key))
		return nil
	}
	return &n
}

// duration parses a Go duration (e.g. "15m", "168h") within [min, max].
func (r *reader) duration(key string, def, min, max time.Duration) time.Duration {
	raw := r.str(key, "")
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		r.fail(fmt.Sprintf("%s must be a duration such as 15m or 168h", key))
		return def
	}
	if d < min || d > max {
		r.fail(fmt.Sprintf("%s must be between %s and %s", key, min, max))
		return def
	}
	return d
}

// prefixes parses a comma-separated list of CIDRs or single IPs.
func (r *reader) prefixes(key string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range r.list(key) {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		r.fail(fmt.Sprintf("%s entry %q is not a valid IP or CIDR", key, s))
	}
	return out
}
