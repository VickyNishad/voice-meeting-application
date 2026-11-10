package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/realtime"
)

// MeetingEvents serves the User meeting event stream (SSE) and its tickets.
type MeetingEvents struct {
	API      *API
	Tickets  *realtime.TicketStore
	Broker   *realtime.Broker
	Sessions realtime.SessionChecker
	Stream   realtime.StreamSettings
}

type eventTicketDTO struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func unavailable(err error) error {
	return apperror.Wrap(err, apperror.CodeUnavailable, "Service temporarily unavailable. Please try again.")
}

// IssueTicket returns a single-use ticket for GET /meetings/events, bound to
// the caller's session. Users only (enforced by the router and here).
func (h *MeetingEvents) IssueTicket(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || !p.IsUser() {
		h.API.fail(w, r, apperror.New(apperror.CodeForbidden, "Only Users can subscribe to meeting events."))
		return
	}
	ticket, exp, err := h.Tickets.Issue(r.Context(), p.SessionID, p.ID, p.Tenant)
	if err != nil {
		h.API.fail(w, r, unavailable(err))
		return
	}
	httpx.OK(w, r, "Ticket issued", eventTicketDTO{Ticket: ticket, ExpiresAt: exp})
}

// Events redeems the ticket and streams the caller's tenant's meeting events.
// Every rejection happens before the response switches to text/event-stream.
func (h *MeetingEvents) Events(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := h.Tickets.Redeem(ctx, r.URL.Query().Get("ticket"))
	if errors.Is(err, realtime.ErrTicketInvalid) {
		h.API.fail(w, r, apperror.New(apperror.CodeUnauthenticated, "The event stream ticket is invalid, expired or already used."))
		return
	}
	if err != nil {
		h.API.fail(w, r, unavailable(err))
		return
	}
	revoked, err := h.Sessions.IsRevoked(ctx, t.SessionID)
	if err != nil {
		h.API.fail(w, r, unavailable(err))
		return
	}
	if revoked {
		h.API.fail(w, r, apperror.New(apperror.CodeUnauthenticated, "Session has ended. Please sign in again."))
		return
	}
	sub, err := h.Broker.Subscribe(ctx, t.TenantID, t.UserID)
	switch {
	case errors.Is(err, realtime.ErrTooManyStreams):
		h.API.fail(w, r, apperror.New(apperror.CodeRateLimited, "Too many open event streams."))
		return
	case errors.Is(err, context.Canceled):
		return // client went away
	case err != nil:
		h.API.fail(w, r, unavailable(err))
		return
	}
	defer sub.Close()
	reason := realtime.Serve(w, r, sub, h.Sessions, t.SessionID, h.Stream)
	h.API.Log.DebugContext(ctx, "meeting event stream closed",
		slog.String("request_id", httpx.RequestID(ctx)), slog.String("reason", string(reason)))
}
