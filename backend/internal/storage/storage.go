// Package storage abstracts recording object storage.
//
// One interface, RecordingStorage, serves every recording type (complete
// meeting and individual PTT). The implementation is chosen from the
// environment by New: the local filesystem in development, AWS S3 in UAT and
// production. Callers (services, the recording pipeline) never contain
// filesystem or S3 logic; they only use opaque keys built by RecordingKey.
// Keys and storage locations are never exposed to clients.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// RecordingStorage stores recording objects.
type RecordingStorage interface {
	// Put writes an object (replacing any existing object with the same key).
	Put(ctx context.Context, key string, r io.Reader, o PutOptions) error
	// Open opens an object for reading; ErrNotFound if it does not exist.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes an object. Deleting a missing object is not an error
	// (deletion must be idempotent so it can be retried safely).
	Delete(ctx context.Context, key string) error
	// DirectURL returns a time-limited URL a client can fetch the object from
	// directly (S3 presigned URL). It returns ErrNoDirectURL when the storage
	// has no such mechanism; the API then streams the object itself through
	// its own signed URL.
	DirectURL(ctx context.Context, key string, ttl time.Duration, o URLOptions) (string, error)
	// Name identifies the backend in logs ("local", "s3").
	Name() string
}

// PutOptions describe a stored object.
type PutOptions struct {
	ContentType string
}

// URLOptions shape the response served through a direct URL.
type URLOptions struct {
	ContentType string
	// Filename, when set with Download, makes the client save the file.
	Filename string
	Download bool
}

var (
	// ErrNotFound is returned by Open for missing objects.
	ErrNotFound = errors.New("object not found")
	// ErrNoDirectURL means the storage cannot issue direct client URLs.
	ErrNoDirectURL = errors.New("storage does not issue direct URLs")
)

var validKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/_.-]{0,511}$`)

var validExt = regexp.MustCompile(`^\.[a-z0-9]{1,8}$`)

// checkKey rejects keys that could escape a root directory or be ambiguous.
func checkKey(key string) error {
	if !validKey.MatchString(key) || strings.Contains(key, "..") || strings.Contains(key, "//") {
		return fmt.Errorf("invalid storage key")
	}
	return nil
}

// Top-level folders: complete meeting and individual PTT recordings are kept
// apart in every storage backend.
const (
	CompleteFolder = "complete"
	PTTFolder      = "ptt"
)

// Folders lists the top-level recording folders.
func Folders() []string { return []string{CompleteFolder, PTTFolder} }

// CompleteRecordingKey is the key of a complete meeting recording:
// complete/<adminId>/<meetingId>/<recordingId><ext>.
func CompleteRecordingKey(adminID, meetingID, recordingID uuid.UUID, ext string) string {
	return fmt.Sprintf("%s/%s/%s/%s%s", CompleteFolder, adminID, meetingID, recordingID, cleanExt(ext))
}

// PTTRecordingKey is the key of an individual PTT recording:
// ptt/<adminId>/<meetingId>/<userId>/<recordingId><ext>.
func PTTRecordingKey(adminID, meetingID, userID, recordingID uuid.UUID, ext string) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s%s", PTTFolder, adminID, meetingID, userID, recordingID, cleanExt(ext))
}

func cleanExt(ext string) string {
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if !validExt.MatchString(ext) {
		return ""
	}
	return ext
}
