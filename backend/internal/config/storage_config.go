package config

import (
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"

	"voicemeetingplatform/backend/internal/storage"
)

// S3StorageConfig configures S3 recording storage (UAT and production).
//
// Credentials are deliberately NOT configured here: the AWS SDK default chain
// supplies them (IAM role on EC2/ECS/EKS, web identity, environment variables
// AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY, or a shared profile), so they never
// live in application settings, source code or build artifacts.
type S3StorageConfig struct {
	Bucket       string // STORAGE_S3_BUCKET (required for s3)
	Region       string // STORAGE_S3_REGION, else AWS_REGION (required for s3)
	Prefix       string // STORAGE_S3_PREFIX, optional key prefix
	KMSKeyID     string // STORAGE_S3_KMS_KEY_ID: SSE-KMS key; empty = SSE-S3 (AES256)
	Endpoint     string // STORAGE_S3_ENDPOINT: S3-compatible endpoint (tests); empty = AWS
	UsePathStyle bool   // STORAGE_S3_FORCE_PATH_STYLE
}

// windowsLocalRecordingRoot is the development default on Windows.
const windowsLocalRecordingRoot = `D:\MeetingApplication\Recordings`

// DefaultLocalRecordingRoot is the development recording directory when
// STORAGE_LOCAL_ROOT is not set: D:\MeetingApplication\Recordings on Windows,
// ./data/recordings elsewhere (containers set STORAGE_LOCAL_ROOT explicitly).
func DefaultLocalRecordingRoot() string {
	if runtime.GOOS == "windows" {
		return windowsLocalRecordingRoot
	}
	return "./data/recordings"
}

// RequiredStorageDriver returns the storage driver an environment uses by
// default and whether that choice is mandatory (no override allowed).
func RequiredStorageDriver(env Environment) (driver string, mandatory bool) {
	switch env {
	case EnvUAT, EnvProduction:
		return storage.DriverS3, true
	default: // local, development
		return storage.DriverLocal, false
	}
}

// validateStorage selects the driver from APP_ENV and validates it. UAT and
// production must use S3: local storage there is a startup error, never a
// silent fallback.
func (c *Config) validateStorage(r *reader) {
	s := &c.Storage
	want, mandatory := RequiredStorageDriver(c.Env)
	if s.Driver == "" {
		s.Driver = want
	}
	switch s.Driver {
	case storage.DriverLocal, storage.DriverS3:
	default:
		r.fail(fmt.Sprintf("STORAGE_DRIVER %q is invalid (local|s3)", s.Driver))
		return
	}
	if mandatory && s.Driver != want {
		r.fail(fmt.Sprintf("APP_ENV=%s requires S3 recording storage; STORAGE_DRIVER=%s is not allowed", c.Env, s.Driver))
		return
	}
	switch s.Driver {
	case storage.DriverLocal:
		if strings.TrimSpace(s.LocalRoot) == "" {
			r.fail("STORAGE_LOCAL_ROOT must not be empty")
		}
	case storage.DriverS3:
		if s.S3.Bucket == "" {
			r.fail("STORAGE_S3_BUCKET is required for S3 recording storage")
		}
		if s.S3.Region == "" {
			r.fail("STORAGE_S3_REGION (or AWS_REGION) is required for S3 recording storage")
		}
		if s.S3.Endpoint != "" {
			u, err := url.Parse(s.S3.Endpoint)
			switch {
			case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
				r.fail("STORAGE_S3_ENDPOINT must be an http(s) URL")
			case c.IsProduction() && u.Scheme != "https":
				r.fail("STORAGE_S3_ENDPOINT must use https in production")
			}
		}
		if strings.Contains(s.S3.Prefix, "..") || strings.HasPrefix(s.S3.Prefix, "/") {
			r.fail("STORAGE_S3_PREFIX must be a relative key prefix")
		}
	}
}

// StorageConfig converts the settings for storage.New.
func (s StorageConfig) StorageConfig() storage.Config {
	return storage.Config{
		Driver:    s.Driver,
		LocalRoot: s.LocalRoot,
		S3: storage.S3Config{
			Bucket: s.S3.Bucket, Region: s.S3.Region, Prefix: s.S3.Prefix, KMSKeyID: s.S3.KMSKeyID,
			Endpoint: s.S3.Endpoint, UsePathStyle: s.S3.UsePathStyle,
		},
	}
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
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
