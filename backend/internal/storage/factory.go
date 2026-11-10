package storage

import (
	"context"
	"fmt"
)

// Drivers.
const (
	DriverLocal = "local"
	DriverS3    = "s3"
)

// Config selects and configures the recording storage.
type Config struct {
	Driver    string // DriverLocal | DriverS3 (derived from APP_ENV by the config package)
	LocalRoot string
	S3        S3Config
}

// New builds the configured storage. It never falls back to another driver:
// any configuration or connectivity problem is returned so startup fails.
func New(ctx context.Context, c Config) (RecordingStorage, error) {
	switch c.Driver {
	case DriverLocal:
		return NewLocal(c.LocalRoot)
	case DriverS3:
		return NewS3(ctx, c.S3)
	default:
		return nil, fmt.Errorf("unknown recording storage driver %q", c.Driver)
	}
}
