package realtime

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// SessionChecker reports whether a session was revoked (the auth deny-list).
type SessionChecker interface {
	IsRevoked(ctx context.Context, id uuid.UUID) (bool, error)
}

// StreamSettings tune one event stream. Zero values use the defaults.
type StreamSettings struct {
	// PingInterval between ": ping" comments; each ping re-checks the session.
	PingInterval time.Duration
	// MaxLifetime closes the stream so the client reconnects with a new ticket.
	MaxLifetime time.Duration
}

// Stream defaults.
const (
	DefaultPingInterval = 25 * time.Second
	DefaultMaxLifetime  = time.Hour
	// writeGrace is added to the ping interval for each write deadline: a
	// client that stops reading is cut off instead of pinning the goroutine.
	writeGrace   = 15 * time.Second
	checkTimeout = 3 * time.Second
)

func (s StreamSettings) withDefaults() StreamSettings {
	if s.PingInterval <= 0 {
		s.PingInterval = DefaultPingInterval
	}
	if s.MaxLifetime <= 0 {
		s.MaxLifetime = DefaultMaxLifetime
	}
	return s
}

// CloseReason says why Serve returned.
type CloseReason string

const (
	ClosedByClient    CloseReason = "client"   // request context cancelled
	ClosedRevoked     CloseReason = "revoked"  // session deny-listed
	ClosedCheckFailed CloseReason = "check"    // deny-list unreachable (fail closed)
	ClosedLifetime    CloseReason = "lifetime" // MaxLifetime reached
	ClosedDropped     CloseReason = "dropped"  // subscription closed (lagging or shutdown)
	ClosedWriteFailed CloseReason = "write"    // write or flush failed
)

// Serve writes the text/event-stream response for sub until the client goes
// away, the session is revoked, the lifetime cap is reached or a write fails.
// The caller has already authorised the request and owns sub (Serve does not
// close it).
func Serve(w http.ResponseWriter, r *http.Request, sub *Subscription, sessions SessionChecker, sessionID uuid.UUID, set StreamSettings) CloseReason {
	set = set.withDefaults()
	ctx := r.Context()
	rc := http.NewResponseController(w)
	// The server's ReadTimeout would otherwise cancel the request context of a
	// long-lived GET, and its WriteTimeout would fail writes after 60 s.
	_ = ignoreUnsupported(rc.SetReadDeadline(time.Time{}))

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	write := func(b []byte) bool {
		if err := ignoreUnsupported(rc.SetWriteDeadline(time.Now().Add(set.PingInterval + writeGrace))); err != nil {
			return false
		}
		if _, err := w.Write(b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !write([]byte(": connected\n\n")) {
		return ClosedWriteFailed
	}

	ping := time.NewTicker(set.PingInterval)
	defer ping.Stop()
	life := time.NewTimer(set.MaxLifetime)
	defer life.Stop()
	for {
		select {
		case <-ctx.Done():
			return ClosedByClient
		case <-life.C:
			return ClosedLifetime
		case e, ok := <-sub.Events():
			if !ok {
				return ClosedDropped
			}
			if !write(e.SSE()) {
				return ClosedWriteFailed
			}
		case <-ping.C:
			cctx, cancel := context.WithTimeout(ctx, checkTimeout)
			revoked, err := sessions.IsRevoked(cctx, sessionID)
			cancel()
			switch {
			case ctx.Err() != nil:
				return ClosedByClient
			case err != nil:
				return ClosedCheckFailed
			case revoked:
				return ClosedRevoked
			}
			if !write([]byte(": ping\n\n")) {
				return ClosedWriteFailed
			}
		}
	}
}

func ignoreUnsupported(err error) error {
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}
