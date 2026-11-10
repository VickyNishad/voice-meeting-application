package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LocalRecordingStorage stores recordings under a root directory on the local
// filesystem (development only). Files persist across restarts.
type LocalRecordingStorage struct{ root string }

// NewLocal creates the store, creating the root and the complete/ and ptt/
// folders if they do not exist.
func NewLocal(dir string) (*LocalRecordingStorage, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("local recording storage: root directory is empty")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range append([]string{""}, Folders()...) {
		if err := os.MkdirAll(filepath.Join(abs, d), 0o750); err != nil {
			return nil, fmt.Errorf("create recording storage directory: %w", err)
		}
	}
	// Fail at startup, not at the first recording, if the root is not writable.
	probe, err := os.CreateTemp(abs, ".write-check-*")
	if err != nil {
		return nil, fmt.Errorf("recording storage directory %s is not writable: %w", abs, err)
	}
	_ = probe.Close()
	_ = os.Remove(probe.Name())
	return &LocalRecordingStorage{root: abs}, nil
}

// Root returns the absolute root directory.
func (l *LocalRecordingStorage) Root() string { return l.root }

func (l *LocalRecordingStorage) Name() string { return "local" }

// path maps a key to a file path, rejecting traversal.
func (l *LocalRecordingStorage) path(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	p := filepath.Join(l.root, filepath.FromSlash(key))
	if !strings.HasPrefix(p, l.root+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid storage key")
	}
	return p, nil
}

// Put writes an object atomically (temp file + rename).
func (l *LocalRecordingStorage) Put(_ context.Context, key string, r io.Reader, _ PutOptions) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// Open opens an object for reading. The returned file is seekable, so the API
// can serve Range requests.
func (l *LocalRecordingStorage) Open(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// Delete removes an object; missing objects are ignored.
func (l *LocalRecordingStorage) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// DirectURL: local files are never exposed; the API streams them through its
// own signed URL.
func (l *LocalRecordingStorage) DirectURL(context.Context, string, time.Duration, URLOptions) (string, error) {
	return "", ErrNoDirectURL
}
