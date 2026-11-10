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
	if env == "production" {
		// Production rules: TLS database, Redis password (not used for a connection here).
		vals["DATABASE_URL"] = strings.Replace(vals["DATABASE_URL"], "sslmode=disable", "sslmode=require", 1)
		if vals["REDIS_PASSWORD"] == "" {
			vals["REDIS_PASSWORD"] = "unused-in-this-test"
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
		LiveKit: newFakeLiveKit(), DisableGuard: true})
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

func TestStorageEnv_DevelopmentUsesLocalFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "MeetingApplication", "Recordings")
	if _, err := startApp(t, "development", map[string]string{"STORAGE_LOCAL_ROOT": root}); err != nil {
		t.Fatal(err)
	}
	for _, f := range storage.Folders() {
		if st, err := os.Stat(filepath.Join(root, f)); err != nil || !st.IsDir() {
			t.Fatalf("development startup must create %s/: %v", f, err)
		}
	}
}

func TestStorageEnv_UATUsesS3AndNeverFallsBack(t *testing.T) {
	awsEnv(t)
	srv := s3test.New("vm-uat-recordings")
	defer srv.Close()
	root := filepath.Join(t.TempDir(), "must-not-be-created")
	s3 := map[string]string{"STORAGE_S3_BUCKET": srv.Bucket, "STORAGE_S3_REGION": s3test.Region,
		"STORAGE_S3_ENDPOINT": srv.URL, "STORAGE_S3_FORCE_PATH_STYLE": "true", "STORAGE_LOCAL_ROOT": root}
	if _, err := startApp(t, "uat", s3); err != nil {
		t.Fatalf("uat with a reachable bucket: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("uat must not create local recording storage")
	}
	// Unreachable bucket → startup fails (no fallback to local storage).
	bad := map[string]string{}
	for k, v := range s3 {
		bad[k] = v
	}
	bad["STORAGE_S3_BUCKET"] = "does-not-exist"
	if _, err := startApp(t, "uat", bad); err == nil || !strings.Contains(err.Error(), "recording storage") {
		t.Fatalf("uat with an unreachable bucket must fail startup, got %v", err)
	}
	// Wrong credentials → startup fails.
	t.Setenv("AWS_SECRET_ACCESS_KEY", "wrong")
	if _, err := startApp(t, "uat", s3); err == nil {
		t.Fatal("uat with invalid credentials must fail startup")
	}
	// Local storage is refused outright.
	local := map[string]string{"STORAGE_DRIVER": "local", "STORAGE_S3_BUCKET": "b", "STORAGE_S3_REGION": "r"}
	if _, err := startApp(t, "uat", local); err == nil || !strings.Contains(err.Error(), "requires S3") {
		t.Fatalf("uat with local storage must fail: %v", err)
	}
}

func TestStorageEnv_ProductionUsesS3OverTLS(t *testing.T) {
	awsEnv(t)
	srv := s3test.NewTLS("vm-prod-recordings")
	defer srv.Close()
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	requireNoErr(t, os.WriteFile(bundle, srv.CertPEM(), 0o600))
	t.Setenv("AWS_CA_BUNDLE", bundle)
	s3 := map[string]string{"STORAGE_S3_BUCKET": srv.Bucket, "AWS_REGION": s3test.Region,
		"STORAGE_S3_ENDPOINT": srv.URL, "STORAGE_S3_FORCE_PATH_STYLE": "true"}
	if _, err := startApp(t, "production", s3); err != nil {
		t.Fatalf("production with a reachable bucket: %v", err)
	}
	if _, err := startApp(t, "production", map[string]string{"STORAGE_S3_BUCKET": srv.Bucket}); err == nil {
		t.Fatal("production without a region must fail")
	}
	plain := map[string]string{"STORAGE_S3_BUCKET": "b", "AWS_REGION": "r", "STORAGE_S3_ENDPOINT": "http://s3.internal"}
	if _, err := startApp(t, "production", plain); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("production with an http endpoint must fail: %v", err)
	}
}
