package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/recordingname"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/storage"
)

// Recording types and statuses (recordings table).
const (
	RecordingComplete  = "COMPLETE"
	RecordingPTT       = "PTT"
	RecordingCompleted = "COMPLETED"
)

// RecordingService implements the recording library API (list, details,
// delete, time-limited playback/download URLs).
//
// Visibility (enforced here, never by clients):
//   - SUPER_ADMIN: every tenant's recordings;
//   - ADMIN: only its own tenant's recordings;
//   - USER: only its own individual PTT recordings (never COMPLETE ones).
//
// Anything outside the caller's scope is reported as not found.
type RecordingService struct {
	d     *Deps
	key   []byte
	ttl   time.Duration  // playback URLs
	dlTTL time.Duration  // download URLs
	loc   *time.Location // time zone of readable recording names
	now   func() time.Time
}

// NewRecordingService wires the service. signingKey authenticates playback
// URLs; ttl is the lifetime of playback URLs and downloadTTL (optional, default
// ttl) the lifetime of download URLs.
func NewRecordingService(d *Deps, signingKey []byte, ttl time.Duration, downloadTTL ...time.Duration) *RecordingService {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	dl := ttl
	if len(downloadTTL) > 0 && downloadTTL[0] > 0 {
		dl = downloadTTL[0]
	}
	m := hmac.New(sha256.New, signingKey)
	m.Write([]byte("voicemeeting/recording-url/v1"))
	return &RecordingService{d: d, key: m.Sum(nil), ttl: ttl, dlTTL: dl, loc: time.UTC, now: time.Now}
}

// WithTimeZone sets the time zone used in readable recording names.
func (s *RecordingService) WithTimeZone(loc *time.Location) *RecordingService {
	if loc != nil {
		s.loc = loc
	}
	return s
}

// NameInfo describes a recording for readable naming (codes, file names).
func NameInfo(x *repository.Recording) recordingname.Info {
	i := recordingname.Info{ID: x.ID, Type: x.Type}
	if x.PublicAdminID != nil {
		i.PublicAdminID = *x.PublicAdminID
	}
	if x.PublicUserID != nil {
		i.PublicUserID = *x.PublicUserID
	}
	if x.UserDisplayName != nil {
		i.UserDisplayName = *x.UserDisplayName
	}
	if x.MeetingStartedAt != nil {
		i.MeetingStartedAt = *x.MeetingStartedAt
	}
	switch {
	case x.StartedAt != nil:
		i.StartedAt = *x.StartedAt
	default:
		i.StartedAt = x.CreatedAt
	}
	if i.MeetingStartedAt.IsZero() {
		i.MeetingStartedAt = i.StartedAt
	}
	return i
}

// Codes returns the readable recording code and meeting code.
func (s *RecordingService) Codes(x *repository.Recording) (code, meetingCode string) {
	i := NameInfo(x)
	return recordingname.Code(i, s.loc), recordingname.MeetingCode(i.PublicAdminID, i.MeetingStartedAt, s.loc)
}

func recordingNotFound() error { return apperror.New(apperror.CodeNotFound, "Recording not found.") }

// RecordingQuery is the caller's requested filter (validated by the handler).
type RecordingQuery struct {
	Type      *string
	MeetingID *uuid.UUID
	UserID    *uuid.UUID
	Status    *string
	From, To  *time.Time
	Query     string
	Sort      string
}

// filterFor narrows q to what p may see.
func filterFor(p auth.Principal, q RecordingQuery) repository.RecordingFilter {
	f := repository.RecordingFilter{Type: q.Type, MeetingID: q.MeetingID, UserID: q.UserID, Status: q.Status,
		From: q.From, To: q.To, Query: q.Query, Sort: q.Sort}
	switch {
	case p.IsSuperAdmin():
		// Platform scope.
	case p.IsAdmin():
		t := p.Tenant
		f.AdminID = &t
	default: // USER: own PTT only, regardless of the requested filter.
		t, id, ptt := p.Tenant, p.ID, RecordingPTT
		f.AdminID, f.UserID, f.Type = &t, &id, &ptt
	}
	return f
}

// visible reports whether p may access x (row already tenant-scoped).
func visible(p auth.Principal, x *repository.Recording) bool {
	if !p.IsUser() {
		return true
	}
	return x.Type == RecordingPTT && x.UserID != nil && *x.UserID == p.ID
}

// List returns a page of recordings visible to p.
func (s *RecordingService) List(ctx context.Context, p auth.Principal, q RecordingQuery, pg repository.Page) ([]*repository.Recording, int, error) {
	return s.d.Store.R().Recordings.List(ctx, filterFor(p, q), pg)
}

// Get returns one recording visible to p.
func (s *RecordingService) Get(ctx context.Context, p auth.Principal, id uuid.UUID) (*repository.Recording, error) {
	x, err := s.d.Store.R().Recordings.Get(ctx, scope(p), id)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && !visible(p, x)) {
		return nil, recordingNotFound()
	}
	return x, err
}

// Delete removes a server-side recording (owning Admin or Super Admin). Users
// can never delete server recordings. The row is marked DELETED and audited in
// one transaction; the storage object is removed after commit (retried on failure).
func (s *RecordingService) Delete(ctx context.Context, p auth.Principal, id uuid.UUID) error {
	if p.IsUser() {
		return apperror.New(apperror.CodeForbidden, "Users cannot delete recordings.")
	}
	var pending []repository.PendingObject
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		x, err := r.Recordings.Lock(ctx, scope(p), id)
		if errors.Is(err, repository.ErrNotFound) {
			return recordingNotFound()
		}
		if err != nil {
			return err
		}
		if err := r.Recordings.MarkDeleted(ctx, id, p.ID); err != nil {
			return mapNotFound(err)
		}
		at, actor := actorOf(p)
		tenant := x.AdminID
		if err := record(ctx, r, audit.Event{ActorType: at, ActorID: actor, TenantID: &tenant,
			Action: audit.RecordingDelete, TargetType: "recording", TargetID: id.String(), Outcome: audit.Success,
			Metadata: map[string]any{"type": x.Type, "meetingId": x.MeetingID.String()}}); err != nil {
			return err
		}
		if x.StorageKey != nil {
			pending = append(pending, repository.PendingObject{RecordingID: id, StorageKey: *x.StorageKey})
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.d.purgeObjects(ctx, pending)
	return nil
}

// PlaybackURL is a time-limited URL for streaming or downloading a recording.
type PlaybackURL struct {
	// Either a path relative to the API origin (local storage), e.g.
	// /api/v1/recordings/{id}/content?..., or an absolute S3 presigned URL.
	Path      string
	ExpiresAt time.Time
}

// URL issues a short-lived signed URL for a COMPLETED recording visible to p.
// The URL carries no credentials beyond its signature and expires after the
// configured TTL; storage keys are never exposed.
func (s *RecordingService) URL(ctx context.Context, p auth.Principal, id uuid.UUID, download bool) (PlaybackURL, error) {
	x, err := s.Get(ctx, p, id)
	if err != nil {
		return PlaybackURL{}, err
	}
	if x.Status != RecordingCompleted || x.StorageKey == nil {
		return PlaybackURL{}, apperror.New(apperror.CodeConflict, "This recording is not available for playback yet.")
	}
	ttl := s.ttl
	if download {
		ttl = s.dlTTL
	}
	exp := s.now().Add(ttl).Truncate(time.Second)
	ct := "application/octet-stream"
	if x.ContentType != nil {
		ct = *x.ContentType
	}
	// S3: a presigned URL for this one object (absolute, time-limited). Local
	// storage has none, so the API streams the file through its own signed URL.
	direct, err := s.d.Objects.DirectURL(ctx, *x.StorageKey, ttl, storage.URLOptions{
		ContentType: ct, Download: download, Filename: recordingname.DownloadName(NameInfo(x), s.loc, extFor(ct))})
	switch {
	case err == nil:
		return PlaybackURL{Path: direct, ExpiresAt: exp}, nil
	case !errors.Is(err, storage.ErrNoDirectURL):
		return PlaybackURL{}, err
	}
	v := url.Values{}
	v.Set("exp", strconv.FormatInt(exp.Unix(), 10))
	if download {
		v.Set("dl", "1")
	}
	v.Set("sig", s.sign(id, exp.Unix(), download))
	return PlaybackURL{Path: "/api/v1/recordings/" + id.String() + "/content?" + v.Encode(), ExpiresAt: exp}, nil
}

func (s *RecordingService) sign(id uuid.UUID, exp int64, download bool) string {
	m := hmac.New(sha256.New, s.key)
	_, _ = fmt.Fprintf(m, "%s|%d|%t", id, exp, download) // hash.Hash writes never fail
	return hex.EncodeToString(m.Sum(nil))
}

// RecordingContent is an opened recording object.
type RecordingContent struct {
	Body        io.ReadCloser
	ContentType string
	Size        *int64
	Filename    string
	Download    bool
	Modified    time.Time
}

// errLinkInvalid is returned for bad or expired signatures (no detail leaked).
func errLinkInvalid() error {
	return apperror.New(apperror.CodeForbidden, "This playback link is invalid or has expired.")
}

// Content verifies a signed URL and opens the recording. The recording is
// re-checked at access time, so deleted or no-longer-ready recordings stop
// being served even while a link is still within its lifetime.
func (s *RecordingService) Content(ctx context.Context, id uuid.UUID, expRaw, sig string, download bool) (*RecordingContent, error) {
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || sig == "" {
		return nil, errLinkInvalid()
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(id, exp, download))) {
		return nil, errLinkInvalid()
	}
	if s.now().Unix() > exp {
		return nil, errLinkInvalid()
	}
	x, err := s.d.Store.R().Recordings.Get(ctx, nil, id)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, recordingNotFound()
	}
	if err != nil {
		return nil, err
	}
	if x.Status != RecordingCompleted || x.StorageKey == nil {
		return nil, apperror.New(apperror.CodeConflict, "This recording is not available.")
	}
	body, err := s.d.Objects.Open(ctx, *x.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, apperror.New(apperror.CodeNotFound, "The recording file is missing.")
	}
	if err != nil {
		return nil, err
	}
	ct := "application/octet-stream"
	if x.ContentType != nil {
		ct = *x.ContentType
	}
	return &RecordingContent{Body: body, ContentType: ct, Size: x.SizeBytes, Download: download,
		Filename: recordingname.DownloadName(NameInfo(x), s.loc, extFor(ct)), Modified: x.CreatedAt}, nil
}

func extFor(contentType string) string {
	switch contentType {
	case "audio/ogg", "audio/ogg; codecs=opus", "audio/opus":
		return ".ogg"
	case "audio/webm":
		return ".webm"
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4", "audio/aac":
		return ".m4a"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	}
	return ""
}
