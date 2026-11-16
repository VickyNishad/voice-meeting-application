package config

import (
	"strings"
	"testing"

	"voicemeetingplatform/backend/internal/storage"
)

// envFor returns a valid configuration for appEnv (dev: local storage;
// uat/prod: S3 and deployed-environment settings) with overrides.
func envFor(appEnv string, extra map[string]string) map[string]string {
	var e map[string]string
	if appEnv == "dev" {
		e = validEnv()
	} else {
		e = prodEnv(map[string]string{
			"APP_ENV":                appEnv,
			"S3_PREFIX":              appEnv + "/recordings",
			"DATABASE_URL":           "postgres://u:p@db.example.test:5432/vm_" + appEnv + "?sslmode=require",
			"DATABASE_EXPECTED_NAME": "vm_" + appEnv,
		})
	}
	for k, v := range extra {
		if v == "" {
			delete(e, k)
		} else {
			e[k] = v
		}
	}
	return e
}

func TestStorage_DevUsesConfiguredLocalPath(t *testing.T) {
	for _, path := range []string{"/app/data/recordings", `D:\MeetingApplication\Recordings`, "D:/MeetingApplication/Recordings"} {
		cfg, err := LoadFrom(lookupFrom(envFor("dev", map[string]string{"LOCAL_RECORDING_PATH": path})))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		s := cfg.Storage.StorageConfig()
		if s.Driver != storage.DriverLocal || s.LocalRoot != path {
			t.Fatalf("%s: %+v", path, s)
		}
	}
}

func TestStorage_UATAndProdUseS3(t *testing.T) {
	for _, env := range []string{"uat", "prod"} {
		cfg, err := LoadFrom(lookupFrom(envFor(env, nil)))
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		s := cfg.Storage.StorageConfig()
		if s.Driver != storage.DriverS3 || s.S3.Bucket == "" || s.S3.Region != "ap-south-1" || s.S3.Prefix != env+"/recordings" {
			t.Fatalf("%s: %+v", env, s)
		}
		if RequiredStorageProvider(Environment(env)) != storage.DriverS3 {
			t.Fatalf("%s must require s3", env)
		}
	}
	if RequiredStorageProvider(EnvDev) != storage.DriverLocal {
		t.Fatal("dev must require local")
	}
}

func TestStorage_InvalidConfigurationsFailStartup(t *testing.T) {
	cases := map[string]struct {
		env   string
		extra map[string]string
		want  string
	}{
		"provider missing (dev)":    {"dev", map[string]string{"STORAGE_PROVIDER": ""}, "STORAGE_PROVIDER is required"},
		"provider missing (prod)":   {"prod", map[string]string{"STORAGE_PROVIDER": ""}, "STORAGE_PROVIDER is required"},
		"unknown provider":          {"dev", map[string]string{"STORAGE_PROVIDER": "ftp"}, "invalid"},
		"dev with s3":               {"dev", map[string]string{"STORAGE_PROVIDER": "s3"}, "requires STORAGE_PROVIDER=local"},
		"dev with s3 bucket":        {"dev", map[string]string{"S3_BUCKET": "b"}, "S3_BUCKET is set"},
		"dev without local path":    {"dev", map[string]string{"LOCAL_RECORDING_PATH": ""}, "LOCAL_RECORDING_PATH is required"},
		"dev relative local path":   {"dev", map[string]string{"LOCAL_RECORDING_PATH": "data/rec"}, "absolute"},
		"uat with local":            {"uat", map[string]string{"STORAGE_PROVIDER": "local"}, "requires STORAGE_PROVIDER=s3"},
		"prod with local":           {"prod", map[string]string{"STORAGE_PROVIDER": "local"}, "requires STORAGE_PROVIDER=s3"},
		"prod with local path":      {"prod", map[string]string{"LOCAL_RECORDING_PATH": "/app/data/recordings"}, "LOCAL_RECORDING_PATH must not be set"},
		"uat without bucket":        {"uat", map[string]string{"S3_BUCKET": ""}, "S3_BUCKET is required"},
		"prod without region":       {"prod", map[string]string{"AWS_REGION": ""}, "AWS_REGION is required"},
		"prod without prefix":       {"prod", map[string]string{"S3_PREFIX": ""}, "S3_PREFIX is required"},
		"uat using prod prefix":     {"uat", map[string]string{"S3_PREFIX": "prod/recordings"}, "must start with"},
		"absolute prefix":           {"uat", map[string]string{"S3_PREFIX": "/uat"}, "relative"},
		"prod http endpoint":        {"prod", map[string]string{"S3_ENDPOINT": "http://s3.internal"}, "https"},
		"bad path-style flag":       {"uat", map[string]string{"S3_FORCE_PATH_STYLE": "maybe"}, "FORCE_PATH_STYLE"},
		"old driver variable":       {"dev", map[string]string{"STORAGE_DRIVER": "local"}, "renamed to STORAGE_PROVIDER"},
		"old s3 bucket variable":    {"prod", map[string]string{"STORAGE_S3_BUCKET": "b"}, "renamed to S3_BUCKET"},
		"old local root variable":   {"dev", map[string]string{"STORAGE_LOCAL_ROOT": "D:/x"}, "renamed to LOCAL_RECORDING_PATH"},
		"playback ttl out of range": {"dev", map[string]string{"RECORDING_PLAYBACK_URL_TTL": "2h"}, "RECORDING_PLAYBACK_URL_TTL"},
	}
	for name, c := range cases {
		_, err := LoadFrom(lookupFrom(envFor(c.env, c.extra)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error containing %q, got %v", name, c.want, err)
		}
	}
}

func TestEnvironment_IsolationRules(t *testing.T) {
	cases := map[string]struct {
		env   string
		extra map[string]string
		want  string
	}{
		"uat without expected db name": {"uat", map[string]string{"DATABASE_EXPECTED_NAME": ""}, "DATABASE_EXPECTED_NAME is required"},
		"prod pointing at another db": {"prod", map[string]string{
			"DATABASE_URL": "postgres://u:p@db.example.test/vm_uat?sslmode=require"}, "DATABASE_EXPECTED_NAME is \"vm_prod\""},
		"dev expected name mismatch": {"dev", map[string]string{"DATABASE_EXPECTED_NAME": "other"}, "DATABASE_EXPECTED_NAME"},
		"uat on localhost db": {"uat", map[string]string{
			"DATABASE_URL": "postgres://u:p@localhost/vm_uat?sslmode=require"}, "managed uat database"},
		"uat sslmode disable": {"uat", map[string]string{
			"DATABASE_URL": "postgres://u:p@db.example.test/vm_uat?sslmode=disable"}, "sslmode=disable"},
		"uat without redis password": {"uat", map[string]string{"REDIS_PASSWORD": ""}, "REDIS_PASSWORD is required"},
		"prod debug logging":         {"prod", map[string]string{"LOG_LEVEL": "debug"}, "LOG_LEVEL=debug"},
		"prod text logs":             {"prod", map[string]string{"LOG_FORMAT": "text"}, "LOG_FORMAT must be json"},
		"prod localhost origin":      {"prod", map[string]string{"API_CORS_ALLOWED_ORIGINS": "https://localhost:58100"}, "must not be localhost"},
		"prod placeholder secret": {"prod", map[string]string{
			"JWT_SIGNING_KEY": "CHANGE_ME_JWT_SIGNING_KEY_AT_LEAST_32_BYTES"}, "CHANGE_ME"},
		"uat placeholder consent": {"uat", map[string]string{
			"RECORDING_CONSENT_NOTICE": "CHANGE_ME_APPROVED_RECORDING_CONSENT_TEXT"}, "CHANGE_ME"},
	}
	for name, c := range cases {
		_, err := LoadFrom(lookupFrom(envFor(c.env, c.extra)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error containing %q, got %v", name, c.want, err)
		}
	}
	// Dev may run without an expected name and with local services.
	if _, err := LoadFrom(lookupFrom(envFor("dev", nil))); err != nil {
		t.Fatalf("dev: %v", err)
	}
}

func TestParseEnvironment(t *testing.T) {
	for _, ok := range []string{"dev", "uat", "prod"} {
		if e, err := ParseEnvironment(ok); err != nil || string(e) != ok {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "local", "development", "production", "staging", "PROD"} {
		if _, err := ParseEnvironment(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestRedactDatabaseURL_NeverShowsCredentials(t *testing.T) {
	got := RedactDatabaseURL("postgres://user:s3cret@ep-x.neon.tech:5432/meet?sslmode=require")
	if got != "host=ep-x.neon.tech db=meet" || strings.Contains(got, "s3cret") || strings.Contains(got, "user") {
		t.Fatalf("redacted = %q", got)
	}
}
