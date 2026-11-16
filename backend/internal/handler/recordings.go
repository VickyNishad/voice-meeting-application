package handler

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/service"
)

// Recordings serves the recording library API.
type Recordings struct {
	API *API
	R   *service.RecordingService
}

func (h *Recordings) fail(w http.ResponseWriter, r *http.Request, err error) { h.API.fail(w, r, err) }

type recordingDTO struct {
	ID         string     `json:"id"`
	MeetingID  string     `json:"meetingId"`
	Type       string     `json:"type"`
	UserID     *string    `json:"userId"`
	Status     string     `json:"status"`
	DurationMs *int64     `json:"durationMs"`
	SizeBytes  *int64     `json:"sizeBytes"`
	StartedAt  *time.Time `json:"startedAt"`
	EndedAt    *time.Time `json:"endedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	// COMPLETE only.
	ParticipantCount *int `json:"participantCount"`
	// PTT only.
	UserDisplayName *string `json:"userDisplayName"`
	PublicUserID    *string `json:"publicUserId"`
	PTTSegmentID    *string `json:"pttSegmentId"`
	// FAILED only: why the recording could not be produced.
	FailureReason *string `json:"failureReason"`
	// Readable identifiers: PTT-USR100001-20261116-143205 / MTG-ADM100001-20261116-1430.
	Code        string `json:"code"`
	MeetingCode string `json:"meetingCode"`
}

func (h *Recordings) toRecordingDTO(x *repository.Recording) recordingDTO {
	str := func(id *uuid.UUID) *string {
		if id == nil {
			return nil
		}
		s := id.String()
		return &s
	}
	dto := recordingDTO{ID: x.ID.String(), MeetingID: x.MeetingID.String(), Type: x.Type, UserID: str(x.UserID),
		Status: x.Status, DurationMs: x.DurationMs, SizeBytes: x.SizeBytes, StartedAt: x.StartedAt, EndedAt: x.EndedAt,
		CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt, ParticipantCount: x.ParticipantCount,
		UserDisplayName: x.UserDisplayName, PublicUserID: x.PublicUserID, PTTSegmentID: str(x.PTTEventID), FailureReason: x.FailureReason}
	dto.Code, dto.MeetingCode = h.R.Codes(x)
	return dto
}

var (
	recordingTypes    = map[string]bool{service.RecordingComplete: true, service.RecordingPTT: true}
	recordingStatuses = map[string]bool{"PENDING": true, "PROCESSING": true, "COMPLETED": true, "FAILED": true}
)

const maxRecordingQuery = 100

// List: GET /recordings
func (h *Recordings) List(w http.ResponseWriter, r *http.Request) {
	pg, err := queryPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var q service.RecordingQuery
	if q.From, err = queryTime(r, "from"); err != nil {
		h.fail(w, r, err)
		return
	}
	if q.To, err = queryTime(r, "to"); err != nil {
		h.fail(w, r, err)
		return
	}
	if q.MeetingID, err = queryUUID(r, "meetingId"); err != nil {
		h.fail(w, r, err)
		return
	}
	if q.UserID, err = queryUUID(r, "userId"); err != nil {
		h.fail(w, r, err)
		return
	}
	v := r.URL.Query()
	var bad []apperror.FieldError
	if t := v.Get("type"); t != "" {
		if !recordingTypes[t] {
			bad = append(bad, apperror.FieldError{Field: "type", Message: "must be COMPLETE or PTT"})
		}
		q.Type = &t
	}
	if s := v.Get("status"); s != "" {
		if !recordingStatuses[s] {
			bad = append(bad, apperror.FieldError{Field: "status", Message: "must be PENDING, PROCESSING, COMPLETED or FAILED"})
		}
		q.Status = &s
	}
	q.Sort = v.Get("sort")
	if q.Sort == "" {
		q.Sort = "newest"
	} else if _, ok := repository.RecordingSorts[q.Sort]; !ok {
		bad = append(bad, apperror.FieldError{Field: "sort", Message: "must be newest, oldest, longest or shortest"})
	}
	q.Query = v.Get("q")
	if utf8.RuneCountInString(q.Query) > maxRecordingQuery {
		bad = append(bad, apperror.FieldError{Field: "q", Message: "must be at most 100 characters"})
	}
	if len(bad) > 0 {
		h.fail(w, r, apperror.Validation(bad...))
		return
	}
	items, total, err := h.R.List(r.Context(), principal(r), q, pg)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]recordingDTO, 0, len(items))
	for _, x := range items {
		out = append(out, h.toRecordingDTO(x))
	}
	pg = pg.Normalize()
	httpx.OK(w, r, "OK", map[string]any{"items": out, "page": pg.Number, "pageSize": pg.Size, "total": total})
}

// Get: GET /recordings/{recordingId}
func (h *Recordings) Get(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	x, err := h.R.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", h.toRecordingDTO(x))
}

type deleteRecordingReq struct {
	Confirm bool `json:"confirm"`
}

// Delete: DELETE /recordings/{recordingId} with {"confirm": true}
func (h *Recordings) Delete(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var req deleteRecordingReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if !req.Confirm {
		h.fail(w, r, apperror.Validation(apperror.FieldError{Field: "confirm", Message: "must be true"}))
		return
	}
	if err := h.R.Delete(r.Context(), principal(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Recording deleted.", nil)
}

// DownloadURL: POST /recordings/{recordingId}/download-url[?download=true]
// Returns a time-limited URL (relative to the API origin) for playback, or for
// a file download when download=true.
func (h *Recordings) DownloadURL(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	download, _ := strconv.ParseBool(r.URL.Query().Get("download"))
	u, err := h.R.URL(r.Context(), principal(r), id, download)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", map[string]any{"url": u.Path, "expiresAt": u.ExpiresAt})
}

// Content: GET /recordings/{recordingId}/content?exp=…&sig=…[&dl=1]
//
// Public route authenticated by the signed, short-lived URL (an <audio>
// element cannot send an Authorization header). Supports Range requests so
// players can seek.
func (h *Recordings) Content(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	q := r.URL.Query()
	c, err := h.R.Content(r.Context(), id, q.Get("exp"), q.Get("sig"), q.Get("dl") == "1")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	defer func() { _ = c.Body.Close() }()
	w.Header().Set("Content-Type", c.ContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	disp := "inline"
	if c.Download {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": c.Filename}))
	if rs, ok := c.Body.(io.ReadSeeker); ok {
		http.ServeContent(w, r, "", c.Modified, rs)
		return
	}
	if c.Size != nil {
		w.Header().Set("Content-Length", strconv.FormatInt(*c.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, c.Body); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		h.API.Log.WarnContext(r.Context(), "recording stream interrupted", "error", err)
	}
}
