package realtime

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/repository"
)

// Publisher is what the notifier needs from the broker.
type Publisher interface {
	PublishOnce(ctx context.Context, e Event, ttl time.Duration) (bool, error)
}

// AdminLookup returns the owning Admin of a meeting.
type AdminLookup func(ctx context.Context, meetingID uuid.UUID) (uuid.UUID, error)

const (
	publishTimeout = 3 * time.Second
	// dedupTTL suppresses repeats of the same (meeting, status): the
	// reconciler re-runs MeetingHooks.Started for every LIVE meeting on each
	// tick, which must not re-announce the meeting.
	dedupTTL = 24 * time.Hour
)

// MeetingNotifier adapts service.MeetingHooks to published events. Failures
// are logged and never propagate to the meeting lifecycle.
type MeetingNotifier struct {
	Pub    Publisher
	Lookup AdminLookup
	Log    *slog.Logger
}

// Started publishes meeting.started (MeetingHooks.Started).
func (n *MeetingNotifier) Started(m *repository.Meeting) {
	if m == nil || m.Status != StatusLive {
		return
	}
	n.publish(Started(m.AdminID, m.ID))
}

// Ended publishes meeting.ended (MeetingHooks.Ended).
func (n *MeetingNotifier) Ended(meetingID uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()
	adminID, err := n.Lookup(ctx, meetingID)
	if err != nil {
		n.Log.Warn("meeting event not published: owner lookup failed",
			slog.String("meeting", meetingID.String()), slog.Any("error", err))
		return
	}
	n.publish(Ended(adminID, meetingID))
}

func (n *MeetingNotifier) publish(e Event) {
	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()
	if _, err := n.Pub.PublishOnce(ctx, e, dedupTTL); err != nil {
		n.Log.Warn("meeting event not published", slog.String("type", e.Type),
			slog.String("meeting", e.MeetingID.String()), slog.Any("error", err))
	}
}
