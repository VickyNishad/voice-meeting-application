package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/storage"
	"voicemeetingplatform/backend/internal/storage/s3test"
)

var ctx = context.Background()

func read(t *testing.T, s storage.RecordingStorage, key string) string {
	t.Helper()
	rc, err := s.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	b, _ := io.ReadAll(rc)
	return string(b)
}

// contract runs the behaviour every RecordingStorage must have.
func contract(t *testing.T, s storage.RecordingStorage) {
	t.Helper()
	key := storage.PTTRecordingKey(uuid.New(), uuid.New(), uuid.New(), uuid.New(), "ogg")
	if err := s.Put(ctx, key, strings.NewReader("audio"), storage.PutOptions{ContentType: "audio/ogg"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s, key); got != "audio" {
		t.Fatalf("got %q", got)
	}
	if err := s.Put(ctx, key, strings.NewReader("replaced"), storage.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s, key); got != "replaced" {
		t.Fatalf("overwrite: got %q", got)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatalf("second delete must be a no-op: %v", err)
	}
	if _, err := s.Open(ctx, key); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	for _, k := range []string{"../escape", "a/../../b", "/abs", "a//b", "", `a\..\b`} {
		if err := s.Put(ctx, k, strings.NewReader("x"), storage.PutOptions{}); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
}

func TestKeys_SeparateFoldersPerRecordingType(t *testing.T) {
	a, m, u, r := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	c := storage.CompleteRecordingKey(a, m, r, ".ogg")
	p := storage.PTTRecordingKey(a, m, u, r, "ogg")
	if c != "complete/"+a.String()+"/"+m.String()+"/"+r.String()+".ogg" {
		t.Fatalf("complete key %q", c)
	}
	if p != "ptt/"+a.String()+"/"+m.String()+"/"+u.String()+"/"+r.String()+".ogg" {
		t.Fatalf("ptt key %q", p)
	}
	if k := storage.CompleteRecordingKey(a, m, r, "../x"); strings.Contains(k, "..") {
		t.Fatalf("extension must be sanitised: %q", k)
	}
}

func TestLocal_Contract(t *testing.T) {
	s, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	contract(t, s)
}

func TestLocal_CreatesFoldersAndFilesSurviveRestart(t *testing.T) {
	root := filepath.Join(t.TempDir(), "MeetingApplication", "Recordings")
	s, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range storage.Folders() {
		if st, err := os.Stat(filepath.Join(root, f)); err != nil || !st.IsDir() {
			t.Fatalf("folder %s not created: %v", f, err)
		}
	}
	a, m, u := uuid.New(), uuid.New(), uuid.New()
	ck, pk := storage.CompleteRecordingKey(a, m, uuid.New(), "ogg"), storage.PTTRecordingKey(a, m, u, uuid.New(), "ogg")
	for _, k := range []string{ck, pk} {
		if err := s.Put(ctx, k, strings.NewReader(k), storage.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "complete", a.String(), m.String())); err != nil {
		t.Fatalf("complete recording not under complete/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "ptt", a.String(), m.String(), u.String())); err != nil {
		t.Fatalf("PTT recording not under ptt/: %v", err)
	}
	// "Restart": a new instance on the same directory sees the same files.
	s2, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, s2, ck) != ck || read(t, s2, pk) != pk {
		t.Fatal("recordings must persist across restarts")
	}
	if _, err := s2.DirectURL(ctx, ck, time.Minute, storage.URLOptions{}); !errors.Is(err, storage.ErrNoDirectURL) {
		t.Fatalf("local storage must never expose file paths: %v", err)
	}
}

func TestLocal_RejectsUnusableRoot(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewLocal(file); err == nil {
		t.Fatal("a file as root must fail")
	}
	if _, err := storage.NewLocal("  "); err == nil {
		t.Fatal("an empty root must fail")
	}
}

func newS3(t *testing.T, srv *s3test.Server, prefix string) *storage.S3RecordingStorage {
	t.Helper()
	s, err := storage.NewS3(ctx, storage.S3Config{Bucket: srv.Bucket, Region: s3test.Region, Prefix: prefix,
		Endpoint: srv.URL, UsePathStyle: true, Credentials: s3test.Credentials()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestS3_Contract(t *testing.T) {
	srv := s3test.New("recordings")
	defer srv.Close()
	contract(t, newS3(t, srv, ""))
	if srv.Rejected != 0 {
		t.Fatalf("valid SDK requests were rejected %d times", srv.Rejected)
	}
}

func TestS3_EncryptedPrefixedObjectsInSeparateFolders(t *testing.T) {
	srv := s3test.New("recordings")
	defer srv.Close()
	s := newS3(t, srv, "uat/")
	a, m, u, r := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pk := storage.PTTRecordingKey(a, m, u, r, "ogg")
	if err := s.Put(ctx, pk, strings.NewReader("ptt"), storage.PutOptions{ContentType: "audio/ogg"}); err != nil {
		t.Fatal(err)
	}
	o, ok := srv.Get("uat/" + pk)
	if !ok || o.SSE != "AES256" || o.ContentType != "audio/ogg" || !strings.HasPrefix(pk, "ptt/") {
		t.Fatalf("stored %v %+v", ok, o)
	}
}

func TestS3_PresignedURLs(t *testing.T) {
	srv := s3test.New("recordings")
	defer srv.Close()
	s := newS3(t, srv, "")
	key := storage.CompleteRecordingKey(uuid.New(), uuid.New(), uuid.New(), "ogg")
	data := bytes.Repeat([]byte("0123456789"), 100)
	if err := s.Put(ctx, key, bytes.NewReader(data), storage.PutOptions{ContentType: "audio/ogg"}); err != nil {
		t.Fatal(err)
	}
	u, err := s.DirectURL(ctx, key, 5*time.Minute, storage.URLOptions{ContentType: "audio/ogg", Filename: "rec.ogg", Download: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u, "X-Amz-Signature=") || !strings.Contains(u, "X-Amz-Expires=300") {
		t.Fatalf("not a presigned URL: %s", u)
	}
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(b, data) || resp.Header.Get("Content-Type") != "audio/ogg" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("presigned GET: %d %v", resp.StatusCode, resp.Header)
	}
	// Range requests work through presigned URLs (seeking).
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("Range", "bytes=10-19")
	rr, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := io.ReadAll(rr.Body)
	_ = rr.Body.Close()
	if rr.StatusCode != http.StatusPartialContent || !bytes.Equal(rb, data[10:20]) {
		t.Fatalf("range: %d", rr.StatusCode)
	}
	// Tampering with the object or the response headers breaks the signature.
	other := storage.CompleteRecordingKey(uuid.New(), uuid.New(), uuid.New(), "ogg")
	for _, bad := range []string{
		strings.Replace(u, key, other, 1),
		strings.Replace(u, "attachment", "inline", 1),
		strings.Replace(u, "X-Amz-Expires=300", "X-Amz-Expires=86400", 1),
	} {
		r, err := http.Get(bad)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("tampered URL answered %d: %s", r.StatusCode, bad)
		}
	}
	// Expired URLs are refused.
	srv.Now = func() time.Time { return time.Now().Add(6 * time.Minute) }
	r, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("expired URL answered %d", r.StatusCode)
	}
}

func TestS3_StartupFailsWithoutAccess(t *testing.T) {
	srv := s3test.New("recordings")
	defer srv.Close()
	base := storage.S3Config{Bucket: "recordings", Region: s3test.Region, Endpoint: srv.URL, UsePathStyle: true,
		Credentials: s3test.Credentials()}
	cases := map[string]storage.S3Config{}
	c := base
	c.Bucket = "no-such-bucket"
	cases["missing bucket"] = c
	c = base
	c.Credentials = credentials.NewStaticCredentialsProvider(s3test.AccessKey, "wrong-secret", "")
	cases["wrong secret"] = c
	c = base
	c.Bucket = ""
	cases["no bucket configured"] = c
	c = base
	c.Region = ""
	cases["no region configured"] = c
	for name, cfg := range cases {
		if _, err := storage.NewS3(ctx, cfg); err == nil {
			t.Errorf("%s: startup must fail", name)
		}
	}
}

func TestFactory_NoFallback(t *testing.T) {
	srv := s3test.New("recordings")
	defer srv.Close()
	s, err := storage.New(ctx, storage.Config{Driver: storage.DriverLocal, LocalRoot: t.TempDir()})
	if err != nil || s.Name() != "local" {
		t.Fatalf("local: %v %v", s, err)
	}
	s, err = storage.New(ctx, storage.Config{Driver: storage.DriverS3, LocalRoot: t.TempDir(), S3: storage.S3Config{
		Bucket: "recordings", Region: s3test.Region, Endpoint: srv.URL, UsePathStyle: true, Credentials: s3test.Credentials()}})
	if err != nil || s.Name() != "s3" {
		t.Fatalf("s3: %v %v", s, err)
	}
	// A broken S3 configuration is an error even though a local root is set.
	if _, err := storage.New(ctx, storage.Config{Driver: storage.DriverS3, LocalRoot: t.TempDir(), S3: storage.S3Config{
		Bucket: "missing", Region: s3test.Region, Endpoint: srv.URL, UsePathStyle: true, Credentials: s3test.Credentials()}}); err == nil {
		t.Fatal("must not fall back to local storage")
	}
	if _, err := storage.New(ctx, storage.Config{Driver: "ftp"}); err == nil {
		t.Fatal("unknown driver must fail")
	}
}
