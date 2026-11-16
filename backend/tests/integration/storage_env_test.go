//go:build integration

package integration

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"

	"voicemeetingplatform/backend/internal/app"
	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/database"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/storage"
	"voicemeetingplatform/backend/internal/storage/s3test"
)

// startApp wires the real application for APP_ENV=env with the given extra
// settings and NO storage override, so storage comes from the environment
// exactly as in a deployment.
func startApp(t *testing.T, env string, extra map[string]string) (*app.App, error) {
	t.Helper()
	vals := map[string]string{
		"APP_ENV": env, "DATABASE_URL": os.Getenv("DATABASE_URL"), "REDIS_ADDR": os.Getenv("REDIS_ADDR"),
		"REDIS_PASSWORD": os.Getenv("REDIS_PASSWORD"), "REDIS_KEY_PREFIX": "vmtest:" + randHex(4) + ":",
		"JWT_SIGNING_KEY": "test-signing-key-0123456789abcdef0123456789",
		"PUBLIC_BASE_URL": "https://app.test", "ADMIN_DASHBOARD_URL": "https://admin.test",
		"SMTP_FROM":                "no-reply@test",
		"API_CORS_ALLOWED_ORIGINS": "https://admin.test", "ADMIN_REFRESH_COOKIE_SECURE": "true",
		"LIVEKIT_URL": "wss://livekit.test", "LIVEKIT_API_KEY": "testkey",
		"LIVEKIT_API_SECRET": "test-livekit-secret-0123456789abcdef",
	}
	if env == "dev" {
		vals["STORAGE_PROVIDER"] = "local"
	} else {
		// Deployed-environment rules: S3, TLS database with its expected name,
		// Redis password (not used for a connection here), environment S3 prefix.
		vals["STORAGE_PROVIDER"] = "s3"
		vals["S3_PREFIX"] = env + "/recordings"
		vals["DATABASE_URL"] = strings.Replace(vals["DATABASE_URL"], "sslmode=disable", "sslmode=require", 1)
		vals["DATABASE_EXPECTED_NAME"] = config.DatabaseName(vals["DATABASE_URL"])
		if vals["REDIS_PASSWORD"] == "" {
			vals["REDIS_PASSWORD"] = "unused-in-this-test"
		}
		if env == "prod" {
			vals["LOG_FORMAT"] = "json"
		}
	}
	for k, v := range extra {
		vals[k] = v
	}
	cfg, err := config.LoadFrom(func(k string) (string, bool) { v, ok := vals[k]; return v, ok })
	if err != nil {
		return nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr})
	t.Cleanup(func() { _ = rdb.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return app.New(cfg, testDB, rdb, log, app.Overrides{Mailer: &mailer.Capture{}, Argon2Params: &fastArgon,
		LiveKit: newFakeLiveKit(), DisableGuard: true, DisableRecorder: true})
}

// awsEnv supplies credentials the way deployments do: through the AWS SDK
// default chain (environment here; an IAM role in AWS), never app settings.
func awsEnv(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", s3test.AccessKey)
	t.Setenv("AWS_SECRET_ACCESS_KEY", s3test.SecretKey)
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func TestStorageEnv_DevUsesLocalFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "MeetingApplication", "Recordings")
	if _, err := startApp(t, "dev", map[string]string{"LOCAL_RECORDING_PATH": root}); err != nil {
		t.Fatal(err)
	}
	for _, f := range storage.Folders() {
		if st, err := os.Stat(filepath.Join(root, f)); err != nil || !st.IsDir() {
			t.Fatalf("dev startup must create %s/: %v", f, err)
		}
	}
}

func TestStorageEnv_UATUsesS3AndNeverFallsBack(t *testing.T) {
	awsEnv(t)
	srv := s3test.New("vm-uat-recordings")
	defer srv.Close()
	s3 := map[string]string{"S3_BUCKET": srv.Bucket, "AWS_REGION": s3test.Region,
		"S3_ENDPOINT": srv.URL, "S3_FORCE_PATH_STYLE": "true"}
	if _, err := startApp(t, "uat", s3); err != nil {
		t.Fatalf("uat with a reachable bucket: %v", err)
	}
	// Unreachable bucket → startup fails (no fallback to local storage).
	bad := map[string]string{}
	for k, v := range s3 {
		bad[k] = v
	}
	bad["S3_BUCKET"] = "does-not-exist"
	if _, err := startApp(t, "uat", bad); err == nil || !strings.Contains(err.Error(), "recording storage") {
		t.Fatalf("uat with an unreachable bucket must fail startup, got %v", err)
	}
	// Wrong credentials → startup fails.
	t.Setenv("AWS_SECRET_ACCESS_KEY", "wrong")
	if _, err := startApp(t, "uat", s3); err == nil {
		t.Fatal("uat with invalid credentials must fail startup")
	}
	// Local storage is refused outright.
	local := map[string]string{"STORAGE_PROVIDER": "local", "LOCAL_RECORDING_PATH": filepath.Join(t.TempDir(), "rec")}
	if _, err := startApp(t, "uat", local); err == nil || !strings.Contains(err.Error(), "requires STORAGE_PROVIDER=s3") {
		t.Fatalf("uat with local storage must fail: %v", err)
	}
}

func TestStorageEnv_ProdUsesS3OverTLS(t *testing.T) {
	awsEnv(t)
	srv := s3test.NewTLS("vm-prod-recordings")
	defer srv.Close()
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	requireNoErr(t, os.WriteFile(bundle, srv.CertPEM(), 0o600))
	t.Setenv("AWS_CA_BUNDLE", bundle)
	s3 := map[string]string{"S3_BUCKET": srv.Bucket, "AWS_REGION": s3test.Region,
		"S3_ENDPOINT": srv.URL, "S3_FORCE_PATH_STYLE": "true"}
	if _, err := startApp(t, "prod", s3); err != nil {
		t.Fatalf("prod with a reachable bucket: %v", err)
	}
	if _, err := startApp(t, "prod", map[string]string{"S3_BUCKET": srv.Bucket}); err == nil {
		t.Fatal("prod without a region must fail")
	}
	plain := map[string]string{"S3_BUCKET": "b", "AWS_REGION": "r", "S3_ENDPOINT": "http://s3.internal"}
	if _, err := startApp(t, "prod", plain); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("prod with an http endpoint must fail: %v", err)
	}
}

// Environment isolation: the API refuses to run against a database other than
// DATABASE_EXPECTED_NAME (required in uat and prod).
func TestDatabase_RefusesUnexpectedDatabase(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	name := config.DatabaseName(url)
	pool, err := database.Connect(t.Context(), config.DatabaseConfig{URL: url, MaxConns: 2, ExpectedName: name})
	if err != nil {
		t.Fatalf("expected database must connect: %v", err)
	}
	pool.Close()
	_, err = database.Connect(t.Context(), config.DatabaseConfig{URL: url, MaxConns: 2, ExpectedName: name + "_other_env"})
	if err == nil || !strings.Contains(err.Error(), "refusing to start") {
		t.Fatalf("a different database must be refused, got %v", err)
	}
	if strings.Contains(err.Error(), "@") || strings.Contains(err.Error(), "password") {
		t.Fatalf("error leaks connection details: %v", err)
	}
}
