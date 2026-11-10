package config

import (
	"runtime"
	"strings"
	"testing"

	"voicemeetingplatform/backend/internal/storage"
)

// envFor returns a valid configuration for env (S3 settings only where given).
func envFor(appEnv string, extra map[string]string) map[string]string {
	e := validEnv()
	e["APP_ENV"] = appEnv
	if appEnv == "uat" || appEnv == "production" {
		e["DATABASE_URL"] = "postgres://u:p@db:5432/x?sslmode=require"
		e["REDIS_PASSWORD"] = "secret"
		e["API_CORS_ALLOWED_ORIGINS"] = "https://admin.example.test"
		e["LIVEKIT_URL"] = "wss://livekit.example.test"
		e["PUBLIC_BASE_URL"] = "https://app.example.test"
		e["ADMIN_DASHBOARD_URL"] = "https://admin.example.test"
	}
	for k, v := range extra {
		e[k] = v
	}
	return e
}

var s3Env = map[string]string{"STORAGE_S3_BUCKET": "vm-recordings", "STORAGE_S3_REGION": "ap-south-1"}

func TestStorage_DevelopmentUsesLocalFilesystem(t *testing.T) {
	for _, env := range []string{"development", "local"} {
		cfg, err := LoadFrom(lookupFrom(envFor(env, nil)))
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if cfg.Storage.Driver != storage.DriverLocal {
			t.Fatalf("%s: driver %q", env, cfg.Storage.Driver)
		}
		want := "./data/recordings"
		if runtime.GOOS == "windows" {
			want = `D:\MeetingApplication\Recordings`
		}
		if cfg.Storage.LocalRoot != want {
			t.Fatalf("%s: default root %q, want %q", env, cfg.Storage.LocalRoot, want)
		}
	}
	cfg, err := LoadFrom(lookupFrom(envFor("development", map[string]string{"STORAGE_LOCAL_ROOT": `E:\Rec`})))
	if err != nil || cfg.Storage.LocalRoot != `E:\Rec` {
		t.Fatalf("configurable root: %v %q", err, cfg.Storage.LocalRoot)
	}
}

func TestStorage_UATAndProductionUseS3(t *testing.T) {
	for _, env := range []string{"uat", "production"} {
		cfg, err := LoadFrom(lookupFrom(envFor(env, s3Env)))
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		s := cfg.Storage.StorageConfig()
		if s.Driver != storage.DriverS3 || s.S3.Bucket != "vm-recordings" || s.S3.Region != "ap-south-1" {
			t.Fatalf("%s: %+v", env, s)
		}
	}
	// AWS_REGION is accepted when STORAGE_S3_REGION is not set.
	cfg, err := LoadFrom(lookupFrom(envFor("uat", map[string]string{"STORAGE_S3_BUCKET": "b", "AWS_REGION": "eu-west-1"})))
	if err != nil || cfg.Storage.S3.Region != "eu-west-1" {
		t.Fatalf("AWS_REGION: %v %+v", err, cfg.Storage.S3)
	}
}

func TestStorage_InvalidConfigurationsFailStartup(t *testing.T) {
	cases := map[string]struct {
		env   string
		extra map[string]string
		want  string
	}{
		"uat without bucket":        {"uat", map[string]string{"STORAGE_S3_REGION": "ap-south-1"}, "STORAGE_S3_BUCKET"},
		"production without region": {"production", map[string]string{"STORAGE_S3_BUCKET": "b"}, "STORAGE_S3_REGION"},
		"uat forced to local":       {"uat", map[string]string{"STORAGE_DRIVER": "local", "STORAGE_S3_BUCKET": "b", "STORAGE_S3_REGION": "r"}, "requires S3"},
		"production forced to local": {"production", map[string]string{"STORAGE_DRIVER": "local", "STORAGE_S3_BUCKET": "b",
			"STORAGE_S3_REGION": "r"}, "requires S3"},
		"production http endpoint": {"production", map[string]string{"STORAGE_S3_BUCKET": "b", "STORAGE_S3_REGION": "r",
			"STORAGE_S3_ENDPOINT": "http://s3.internal"}, "https"},
		"unknown driver":     {"development", map[string]string{"STORAGE_DRIVER": "ftp"}, "STORAGE_DRIVER"},
		"absolute s3 prefix": {"uat", map[string]string{"STORAGE_S3_BUCKET": "b", "STORAGE_S3_REGION": "r", "STORAGE_S3_PREFIX": "/x"}, "PREFIX"},
		"bad path-style flag": {"uat", map[string]string{"STORAGE_S3_BUCKET": "b", "STORAGE_S3_REGION": "r",
			"STORAGE_S3_FORCE_PATH_STYLE": "maybe"}, "FORCE_PATH_STYLE"},
	}
	for name, c := range cases {
		_, err := LoadFrom(lookupFrom(envFor(c.env, c.extra)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error containing %q, got %v", name, c.want, err)
		}
	}
}

func TestStorage_DevelopmentMayOptIntoS3(t *testing.T) {
	cfg, err := LoadFrom(lookupFrom(envFor("development", map[string]string{"STORAGE_DRIVER": "S3",
		"STORAGE_S3_BUCKET": "b", "STORAGE_S3_REGION": "r", "STORAGE_S3_ENDPOINT": "http://localhost:9000"})))
	if err != nil || cfg.Storage.Driver != storage.DriverS3 {
		t.Fatalf("explicit S3 in development: %v %q", err, cfg.Storage.Driver)
	}
}
