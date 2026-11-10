package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/livekit"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/service"
)

// WebhookVerifier authenticates LiveKit webhooks.
type WebhookVerifier interface {
	VerifyWebhook(r *http.Request) (livekit.Event, error)
}

// Meetings serves meeting, participant, PTT and webhook endpoints (Phase 6).
type Meetings struct {
	API      *API
	M        *service.MeetingService
	PTT      *service.PTTService
	Webhooks WebhookVerifier
}

type capacityDTO struct {
	Max     int `json:"max"`
	Current int `json:"current"`
}

type meetingDTO struct {
	ID            uuid.UUID   `json:"id"`
	AdminID       uuid.UUID   `json:"adminId"`
	Status        string      `json:"status"`
	StartedAt     time.Time   `json:"startedAt"`
	EndedAt       *time.Time  `json:"endedAt"`
	GlobalMute    bool        `json:"globalMute"`
	Capacity      capacityDTO `json:"capacity"`
	RetentionDays *int        `json:"retentionDays,omitempty"`
}

func (h *Meetings) meeting(ctx context.Context, m *repository.Meeting, withRetention bool) meetingDTO {
	n, _ := h.M.OpenCount(ctx, m.ID)
	out := meetingDTO{ID: m.ID, AdminID: m.AdminID, Status: m.Status, StartedAt: m.StartedAt, EndedAt: m.EndedAt,
		GlobalMute: m.GlobalMute, Capacity: capacityDTO{Max: m.MaxParticipants, Current: n}}
	if withRetention {
		d := m.RetentionDays
		out.RetentionDays = &d
	}
	return out
}

type connectionDTO struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type meetingConnectionDTO struct {
	MeetingID     uuid.UUID     `json:"meetingId"`
	ParticipantID *uuid.UUID    `json:"participantId,omitempty"`
	Identity      string        `json:"identity"`
	Listen        connectionDTO `json:"listen"`
	Talk          connectionDTO `json:"talk"`
}

func connDTO(c *service.MeetingConnection) meetingConnectionDTO {
	return meetingConnectionDTO{MeetingID: c.MeetingID, ParticipantID: c.ParticipantID, Identity: c.Identity,
		Listen: connectionDTO{c.Listen.URL, c.Listen.Token, c.Listen.ExpiresAt},
		Talk:   connectionDTO{c.Talk.URL, c.Talk.Token, c.Talk.ExpiresAt}}
}

func (h *Meetings) fail(w http.ResponseWriter, r *http.Request, err error) { h.API.fail(w, r, err) }

// Start: POST /meetings
func (h *Meetings) Start(w http.ResponseWriter, r *http.Request) {
	m, err := h.M.Start(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, r, http.StatusCreated, "Meeting started", h.meeting(r.Context(), m, true))
}

// List: GET /meetings
func (h *Meetings) List(w http.ResponseWriter, r *http.Request) {
	pg, err := queryPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	from, err := queryTime(r, "from")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	to, err := queryTime(r, "to")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	adminID, err := queryUUID(r, "adminId")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, total, err := h.M.List(r.Context(), principal(r), adminID, from, to, pg)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]meetingDTO, 0, len(items))
	for _, m := range items {
		out = append(out, h.meeting(r.Context(), m, true))
	}
	pg = pg.Normalize()
	httpx.OK(w, r, "OK", map[string]any{"items": out, "page": pg.Number, "pageSize": pg.Size, "total": total})
}

// Get: GET /meetings/{meetingId}
func (h *Meetings) Get(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	m, err := h.M.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", h.meeting(r.Context(), m, true))
}

// Current: GET /meetings/current
func (h *Meetings) Current(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	m, err := h.M.Current(r.Context(), p)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	data := map[string]any{"meeting": nil}
	if m != nil {
		data["meeting"] = h.meeting(r.Context(), m, !p.IsUser())
	}
	if p.IsUser() {
		data["recordingConsentNotice"] = h.M.ConsentNotice()
		// The caller's own individual mute, so the app can show it before the
		// next press (PTT start still enforces it).
		muted := false
		if m != nil {
			if muted, err = h.M.MutedByHost(r.Context(), p, m.ID); err != nil {
				h.fail(w, r, err)
				return
			}
		}
		data["mutedByHost"] = muted
	}
	httpx.OK(w, r, "OK", data)
}

// End: POST /meetings/{meetingId}/end
func (h *Meetings) End(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	m, err := h.M.End(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Meeting ended", h.meeting(r.Context(), m, true))
}

// HostToken: POST /meetings/{meetingId}/host-token
func (h *Meetings) HostToken(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	c, err := h.M.HostConnection(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", connDTO(c))
}

// Join: POST /meetings/{meetingId}/join
func (h *Meetings) Join(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	c, err := h.M.Join(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Joined", connDTO(c))
}

// Leave: POST /meetings/{meetingId}/leave
func (h *Meetings) Leave(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	if err := h.M.Leave(r.Context(), principal(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Left the meeting", nil)
}

type participantDTO struct {
	ParticipantID   uuid.UUID `json:"participantId"`
	UserID          uuid.UUID `json:"userId"`
	PublicUserID    string    `json:"publicUserId"`
	DisplayName     string    `json:"displayName"`
	JoinedAt        time.Time `json:"joinedAt"`
	Muted           bool      `json:"muted"`
	ConnectionState string    `json:"connectionState"`
}

// Participants: GET /meetings/{meetingId}/participants
func (h *Meetings) Participants(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	m, ps, err := h.M.Participants(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]participantDTO, 0, len(ps))
	for _, p := range ps {
		// Open session = admitted and not disconnected (LiveKit-level state is reconciled).
		items = append(items, participantDTO{p.ID, p.UserID, p.PublicUserID, p.DisplayName, p.JoinedAt, p.Muted, "CONNECTED"})
	}
	httpx.OK(w, r, "OK", map[string]any{"items": items, "globalMute": m.GlobalMute,
		"capacity": capacityDTO{Max: m.MaxParticipants, Current: len(ps)}})
}

func (h *Meetings) withUser(fn func(w http.ResponseWriter, r *http.Request, meetingID, userID uuid.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mid, err := pathUUID(r, "meetingId")
		if err != nil {
			h.fail(w, r, err)
			return
		}
		uid, err := pathUUID(r, "userId")
		if err != nil {
			h.fail(w, r, err)
			return
		}
		fn(w, r, mid, uid)
	}
}

// SetUserMute: POST /meetings/{meetingId}/participants/{userId}/mute|unmute
func (h *Meetings) SetUserMute(mute bool) http.HandlerFunc {
	return h.withUser(func(w http.ResponseWriter, r *http.Request, mid, uid uuid.UUID) {
		if err := h.M.SetUserMute(r.Context(), principal(r), mid, uid, mute); err != nil {
			h.fail(w, r, err)
			return
		}
		httpx.OK(w, r, map[bool]string{true: "Participant muted", false: "Participant unmuted"}[mute], nil)
	})
}

// SetGlobalMute: POST /meetings/{meetingId}/mute-all|unmute-all
func (h *Meetings) SetGlobalMute(mute bool) func(http.ResponseWriter, *http.Request, uuid.UUID) {
	return func(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
		if err := h.M.SetGlobalMute(r.Context(), principal(r), id, mute); err != nil {
			h.fail(w, r, err)
			return
		}
		httpx.OK(w, r, map[bool]string{true: "All participants muted", false: "All participants unmuted"}[mute], nil)
	}
}

// ---- PTT ---------------------------------------------------------------------------

type pttReq struct {
	ClientSeq *int64 `json:"clientSeq"`
	Reason    string `json:"reason"`
}

func decodePTT(r *http.Request) (pttReq, error) {
	var req pttReq
	if err := decodeJSON(r, &req); err != nil {
		return req, err
	}
	if req.ClientSeq == nil {
		return req, apperror.Validation(apperror.FieldError{Field: "clientSeq", Message: "is required"})
	}
	return req, nil
}

type leaseDTO struct {
	PttID          uuid.UUID `json:"pttId"`
	ClientSeq      int64     `json:"clientSeq"`
	GrantedAt      time.Time `json:"grantedAt"`
	LeaseExpiresAt time.Time `json:"leaseExpiresAt"`
	RenewAfterMs   int64     `json:"renewAfterMs"`
}

func lease(l service.PTTLease) leaseDTO {
	return leaseDTO{l.PTTID, l.ClientSeq, l.GrantedAt, l.LeaseExpiresAt, l.RenewAfter.Milliseconds()}
}

// PTTStart: POST /meetings/{meetingId}/ptt/start
func (h *Meetings) PTTStart(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	req, err := decodePTT(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	l, err := h.PTT.Start(r.Context(), principal(r), id, *req.ClientSeq)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Microphone enabled", lease(l))
}

// PTTRenew: POST /meetings/{meetingId}/ptt/renew
func (h *Meetings) PTTRenew(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	req, err := decodePTT(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	l, err := h.PTT.Renew(r.Context(), principal(r), id, *req.ClientSeq)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", lease(l))
}

// PTTStop: POST /meetings/{meetingId}/ptt/stop
func (h *Meetings) PTTStop(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	req, err := decodePTT(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if req.Reason != "" && req.Reason != "RELEASED" && req.Reason != "APP_BACKGROUNDED" {
		h.fail(w, r, apperror.Validation(apperror.FieldError{Field: "reason", Message: "must be RELEASED or APP_BACKGROUNDED"}))
		return
	}
	res, err := h.PTT.Stop(r.Context(), principal(r), id, *req.ClientSeq, req.Reason == "APP_BACKGROUNDED")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var reason *string
	if res.EndReason != "" {
		reason = &res.EndReason
	}
	httpx.OK(w, r, "Microphone disabled", map[string]any{"pttId": res.PTTID, "clientSeq": res.ClientSeq,
		"endedAt": res.EndedAt, "endReason": reason})
}

// ---- webhook -----------------------------------------------------------------------

// Webhook: POST /webhooks/livekit (signature-verified; no user authentication).
func (h *Meetings) Webhook(w http.ResponseWriter, r *http.Request) {
	ev, err := h.Webhooks.VerifyWebhook(r)
	if err != nil {
		h.fail(w, r, apperror.Wrap(err, apperror.CodeUnauthenticated, "Invalid webhook signature"))
		return
	}
	ctx := context.WithoutCancel(r.Context())
	switch ev.Name {
	case "participant_joined", "track_published":
		h.M.OnParticipantSeen(ctx, ev.Room, ev.Identity)
	case "participant_left":
		h.M.OnParticipantLeft(ctx, ev.Room, ev.Identity)
	case "room_finished":
		h.M.OnRoomFinished(ctx, ev.Room)
	}
	httpx.OK(w, r, "OK", nil)
}
