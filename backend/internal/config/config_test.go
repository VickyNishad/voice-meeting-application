package config

import (
	"bufio"
	"strings"
	"testing"
	"time"
)

func lookupFrom(m map[string]string) LookupFunc {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func validEnv() map[string]string {
	return map[string]string{
		"APP_ENV":                  "dev",
		"DATABASE_URL":             "postgres://u:p@localhost:5432/db?sslmode=disable",
		"REDIS_ADDR":               "localhost:6379",
		"API_CORS_ALLOWED_ORIGINS": "http://localhost:58100, http://localhost:58200/",
		"JWT_SIGNING_KEY":          "0123456789abcdef0123456789abcdef",
		"LIVEKIT_URL":              "ws://localhost:7880", "LIVEKIT_API_KEY": "devkey", "LIVEKIT_API_SECRET": "0123456789abcdef0123456789abcdef",
		"PUBLIC_BASE_URL":      "http://localhost:58080",
		"ADMIN_DASHBOARD_URL":  "http://localhost:58100",
		"SMTP_FROM":            "no-reply@localhost",
		"STORAGE_PROVIDER":     "local",
		"LOCAL_RECORDING_PATH": "/app/data/recordings",
	}
}

func TestLoadFrom_ValidDefaults(t *testing.T) {
	cfg, err := LoadFrom(lookupFrom(validEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTP.Addr != ":8080" || cfg.Database.MaxConns != 20 || cfg.Redis.DB != 1 {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	want := []string{"http://localhost:58100", "http://localhost:58200"}
	if strings.Join(cfg.HTTP.CORSAllowedOrigins, ",") != strings.Join(want, ",") {
		t.Fatalf("origins = %v, want %v", cfg.HTTP.CORSAllowedOrigins, want)
	}
}

func TestLoadFrom_ReportsAllErrors(t *testing.T) {
	_, err := LoadFrom(lookupFrom(map[string]string{"LOG_LEVEL": "loud", "DATABASE_MAX_CONNS": "x"}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"APP_ENV is required", "DATABASE_URL is required", "REDIS_ADDR is required", "LOG_LEVEL", "DATABASE_MAX_CONNS must be an integer"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestLoadFrom_Rejections(t *testing.T) {
	cases := map[string]map[string]string{
		"wildcard cors":         {"API_CORS_ALLOWED_ORIGINS": "*"},
		"cors with path":        {"API_CORS_ALLOWED_ORIGINS": "http://a.test/app"},
		"invalid env":           {"APP_ENV": "staging"},
		"non-postgres url":      {"DATABASE_URL": "mysql://x"},
		"min > max conns":       {"DATABASE_MIN_CONNS": "10", "DATABASE_MAX_CONNS": "5"},
		"redis db range":        {"REDIS_DB": "99"},
		"legacy env name":       {"APP_ENV": "local"},
		"legacy production":     {"APP_ENV": "production"},
		"prod http origin":      {"APP_ENV": "prod", "REDIS_PASSWORD": "x", "DATABASE_URL": "postgres://h/db?sslmode=require"},
		"prod no redis pass":    {"APP_ENV": "prod", "API_CORS_ALLOWED_ORIGINS": "https://a.test", "DATABASE_URL": "postgres://h/db?sslmode=require"},
		"prod sslmode=disable":  {"APP_ENV": "prod", "REDIS_PASSWORD": "x", "API_CORS_ALLOWED_ORIGINS": "https://a.test"},
		"renamed storage var":   {"STORAGE_LOCAL_ROOT": "/x"},
		"renamed url ttl":       {"RECORDING_URL_TTL": "5m"},
		"short jwt key":         {"JWT_SIGNING_KEY": "short"},
		"base url with query":   {"PUBLIC_BASE_URL": "http://a.test/?x=1"},
		"relative base url":     {"ADMIN_DASHBOARD_URL": "/admin"},
		"bad duration":          {"ACCESS_TOKEN_TTL": "soon"},
		"duration out of range": {"ACCESS_TOKEN_TTL": "5s"},
		"bad trusted proxy":     {"TRUSTED_PROXIES": "not-an-ip"},
		"dev with s3":           {"STORAGE_PROVIDER": "s3"},
	}
	for name, override := range cases {
		t.Run(name, func(t *testing.T) {
			env := validEnv()
			for k, v := range override {
				env[k] = v
			}
			if _, err := LoadFrom(lookupFrom(env)); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestLoadFrom_ProductionValid(t *testing.T) {
	cfg, err := LoadFrom(lookupFrom(prodEnv(nil)))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.IsProduction() || !cfg.IsDeployed() || cfg.Storage.Provider != "s3" {
		t.Fatalf("expected prod with s3: %+v", cfg.Storage)
	}
}

// prodEnv is a complete, valid prod configuration (with optional overrides).
func prodEnv(over map[string]string) map[string]string {
	env := map[string]string{
		"APP_ENV":                  "prod",
		"DATABASE_URL":             "postgres://u:p@db.example.test:5432/vm_prod?sslmode=require",
		"DATABASE_EXPECTED_NAME":   "vm_prod",
		"REDIS_ADDR":               "redis:6379",
		"REDIS_PASSWORD":           "secret",
		"API_CORS_ALLOWED_ORIGINS": "https://admin.example.test",
		"JWT_SIGNING_KEY":          "0123456789abcdef0123456789abcdef",
		"LIVEKIT_URL":              "wss://livekit.example.test", "LIVEKIT_API_KEY": "prodkey", "LIVEKIT_API_SECRET": "0123456789abcdef0123456789abcdef",
		"PUBLIC_BASE_URL":     "https://app.example.test",
		"ADMIN_DASHBOARD_URL": "https://admin.example.test",
		"SMTP_FROM":           "no-reply@example.test",
		"LOG_FORMAT":          "json",
		"STORAGE_PROVIDER":    "s3", "S3_BUCKET": "vm-recordings-prod", "AWS_REGION": "ap-south-1", "S3_PREFIX": "prod/recordings",
	}
	for k, v := range over {
		env[k] = v
	}
	return env
}

func TestParseDotEnv(t *testing.T) {
	in := "# comment\n\nA=1\nexport B = two \nC=\"quoted value\"\nD='x=y'\nE=\n"
	got, err := parseDotEnv(bufio.NewScanner(strings.NewReader(in)))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "two", "C": "quoted value", "D": "x=y", "E": ""}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, err := parseDotEnv(bufio.NewScanner(strings.NewReader("NOEQUALS\n"))); err == nil {
		t.Error("expected error for malformed line")
	}
}

func TestLoadDotEnv_DoesNotOverrideAndIgnoresMissing(t *testing.T) {
	if err := LoadDotEnv(t.TempDir() + "/missing.env"); err != nil {
		t.Fatalf("missing file should be ignored: %v", err)
	}
	path := t.TempDir() + "/.env"
	if err := writeFile(path, "VMP_TEST_EXISTING=fromfile\nVMP_TEST_NEW=fromfile\n"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VMP_TEST_EXISTING", "fromenv")
	t.Setenv("VMP_TEST_NEW", "") // registered for cleanup by t.Setenv
	unsetenv(t, "VMP_TEST_NEW")
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if v := getenv("VMP_TEST_EXISTING"); v != "fromenv" {
		t.Errorf("existing var overwritten: %q", v)
	}
	if v := getenv("VMP_TEST_NEW"); v != "fromfile" {
		t.Errorf("new var not loaded: %q", v)
	}
}

func TestLoadFrom_RetentionLimitsOptional(t *testing.T) {
	cfg, err := LoadFrom(lookupFrom(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Retention.MinDays != nil || cfg.Retention.MaxDays != nil {
		t.Fatal("retention limits must default to unset (no hidden limits)")
	}

	env := validEnv()
	env["RETENTION_MIN_DAYS"], env["RETENTION_MAX_DAYS"] = "7", "365"
	cfg, err = LoadFrom(lookupFrom(env))
	if err != nil {
		t.Fatal(err)
	}
	if *cfg.Retention.MinDays != 7 || *cfg.Retention.MaxDays != 365 {
		t.Fatalf("limits not loaded: %+v", cfg.Retention)
	}

	env["RETENTION_MIN_DAYS"] = "400"
	if _, err := LoadFrom(lookupFrom(env)); err == nil {
		t.Fatal("min > max must be rejected")
	}
	env["RETENTION_MIN_DAYS"] = "abc"
	if _, err := LoadFrom(lookupFrom(env)); err == nil {
		t.Fatal("non-integer must be rejected")
	}
}

func TestLoadFrom_AuthDefaultsAndProxies(t *testing.T) {
	env := validEnv()
	env["TRUSTED_PROXIES"] = "10.0.0.0/8, 172.20.0.1"
	cfg, err := LoadFrom(lookupFrom(env))
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Auth
	if a.AccessTokenTTL != 15*time.Minute || a.AdminRefreshTTL != 7*24*time.Hour || a.LoginLimit != 10 {
		t.Fatalf("unexpected auth defaults: %+v", a)
	}
	if len(a.TrustedProxies) != 2 || a.TrustedProxies[1].Bits() != 32 {
		t.Fatalf("proxies not parsed: %v", a.TrustedProxies)
	}
	if cfg.URLs.PublicBase != "http://localhost:58080" {
		t.Fatalf("base url: %q", cfg.URLs.PublicBase)
	}
}

func TestLoadFrom_ProductionRequiresHTTPSURLs(t *testing.T) {
	if _, err := LoadFrom(lookupFrom(prodEnv(map[string]string{"PUBLIC_BASE_URL": "http://app.example.test"}))); err == nil ||
		!strings.Contains(err.Error(), "PUBLIC_BASE_URL must use https") {
		t.Fatalf("expected https error, got %v", err)
	}
}
