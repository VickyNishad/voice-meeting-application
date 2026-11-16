package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"voicemeetingplatform/backend/internal/storage"
)

// S3StorageConfig configures S3 recording storage (uat and prod).
//
// Credentials are deliberately NOT configured here: the AWS SDK default chain
// supplies them (IAM role on EC2/ECS/EKS, web identity, environment variables
// AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY, or a shared profile), so they never
// live in application settings, source code or build artifacts.
type S3StorageConfig struct {
	Bucket       string // S3_BUCKET (required for s3)
	Region       string // AWS_REGION (required for s3)
	Prefix       string // S3_PREFIX: required; must start with the environment name
	KMSKeyID     string // S3_KMS_KEY_ID: SSE-KMS key; empty = SSE-S3 (AES256)
	Endpoint     string // S3_ENDPOINT: S3-compatible endpoint (tests); empty = AWS
	UsePathStyle bool   // S3_FORCE_PATH_STYLE
}

// RequiredStorageProvider returns the only recording storage provider an
// environment may use: local filesystem in dev, AWS S3 in uat and prod.
func RequiredStorageProvider(env Environment) string {
	if env == EnvDev {
		return storage.DriverLocal
	}
	return storage.DriverS3
}

// validateStorage checks STORAGE_PROVIDER against APP_ENV. There is no
// default and no fallback: a missing or mismatching provider is a startup error.
func (c *Config) validateStorage(r *reader) {
	s := &c.Storage
	if c.Env == "" {
		return
	}
	want := RequiredStorageProvider(c.Env)
	switch s.Provider {
	case "":
		r.fail(fmt.Sprintf("STORAGE_PROVIDER is required (APP_ENV=%s uses %s)", c.Env, want))
		return
	case storage.DriverLocal, storage.DriverS3:
	default:
		r.fail(fmt.Sprintf("STORAGE_PROVIDER %q is invalid (local|s3)", s.Provider))
		return
	}
	if s.Provider != want {
		r.fail(fmt.Sprintf("APP_ENV=%s requires STORAGE_PROVIDER=%s; %s is not allowed", c.Env, want, s.Provider))
		return
	}

	switch s.Provider {
	case storage.DriverLocal:
		switch {
		case strings.TrimSpace(s.LocalPath) == "":
			r.fail("LOCAL_RECORDING_PATH is required for local recording storage")
		case !isAbsPath(s.LocalPath):
			r.fail(fmt.Sprintf("LOCAL_RECORDING_PATH %q must be an absolute path (e.g. /app/data/recordings or D:\\MeetingApplication\\Recordings)", s.LocalPath))
		}
		// S3 settings in dev are a configuration mistake (dev never uses S3).
		for key, v := range map[string]string{"S3_BUCKET": s.S3.Bucket, "S3_PREFIX": s.S3.Prefix, "S3_ENDPOINT": s.S3.Endpoint} {
			if v != "" {
				r.fail(fmt.Sprintf("%s is set but APP_ENV=dev stores recordings locally; remove it", key))
			}
		}
	case storage.DriverS3:
		if s.LocalPath != "" {
			r.fail(fmt.Sprintf("LOCAL_RECORDING_PATH must not be set when APP_ENV=%s (recordings go to S3)", c.Env))
		}
		if s.S3.Bucket == "" {
			r.fail("S3_BUCKET is required for S3 recording storage")
		}
		if s.S3.Region == "" {
			r.fail("AWS_REGION is required for S3 recording storage")
		}
		p := s.S3.Prefix
		switch {
		case p == "":
			r.fail(fmt.Sprintf("S3_PREFIX is required (e.g. %s/recordings) so environments never share objects", c.Env))
		case strings.Contains(p, "..") || strings.HasPrefix(p, "/"):
			r.fail("S3_PREFIX must be a relative key prefix")
		case p != string(c.Env) && !strings.HasPrefix(p, string(c.Env)+"/"):
			r.fail(fmt.Sprintf("S3_PREFIX %q must start with %q (environment isolation)", p, string(c.Env)+"/"))
		}
		if s.S3.Endpoint != "" {
			u, err := url.Parse(s.S3.Endpoint)
			switch {
			case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
				r.fail("S3_ENDPOINT must be an http(s) URL")
			case c.IsProduction() && u.Scheme != "https":
				r.fail("S3_ENDPOINT must use https in prod")
			}
		}
	}
}

// isAbsPath accepts container paths (/app/...) and Windows paths (D:\... or D:/...).
func isAbsPath(p string) bool {
	if strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// StorageConfig converts the settings for storage.New.
func (s StorageConfig) StorageConfig() storage.Config {
	return storage.Config{
		Driver:    s.Provider,
		LocalRoot: s.LocalPath,
		S3: storage.S3Config{
			Bucket: s.S3.Bucket, Region: s.S3.Region, Prefix: s.S3.Prefix, KMSKeyID: s.S3.KMSKeyID,
			Endpoint: s.S3.Endpoint, UsePathStyle: s.S3.UsePathStyle,
		},
	}
}

func (r *reader) boolean(key string, def bool) bool {
	raw := r.str(key, "")
	if raw == "" {
		return def
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		r.fail(key + " must be true or false")
		return def
	}
	return b
}
