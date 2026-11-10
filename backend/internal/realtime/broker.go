package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ErrUnavailable is returned when the Redis subscription is not ready.
var ErrUnavailable = errors.New("event delivery unavailable")

// subscribeTimeout bounds how long a new stream waits for the instance's Redis
// subscription to be confirmed.
const subscribeTimeout = 5 * time.Second

// Broker delivers events across backend instances: Publish sends on the Redis
// channel <prefix>meeting-events:<adminId>; every instance pattern-subscribes
// to <prefix>meeting-events:* (lazily, on its first local stream) and hands
// each message to its Hub, which delivers it only to that tenant's streams.
type Broker struct {
	hub    *Hub
	rdb    *redis.Client
	prefix string // <REDIS_KEY_PREFIX>meeting-events:
	dedup  string // <REDIS_KEY_PREFIX>meeting-event-sent:
	log    *slog.Logger

	startOnce sync.Once
	readyOnce sync.Once
	ready     chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	ps        *redis.PubSub
}

// NewBroker creates a broker. keyPrefix is REDIS_KEY_PREFIX.
func NewBroker(rdb *redis.Client, keyPrefix string, hub *Hub, log *slog.Logger) *Broker {
	ctx, cancel := context.WithCancel(context.Background())
	return &Broker{hub: hub, rdb: rdb, prefix: keyPrefix + "meeting-events:", dedup: keyPrefix + "meeting-event-sent:",
		log: log, ready: make(chan struct{}), ctx: ctx, cancel: cancel}
}

// Hub returns the local hub.
func (b *Broker) Hub() *Hub { return b.hub }

// Channel is the Redis channel for a tenant.
func (b *Broker) Channel(adminID uuid.UUID) string { return b.prefix + adminID.String() }

// Publish sends e to every instance.
func (b *Broker) Publish(ctx context.Context, e Event) error {
	if !e.valid() {
		return fmt.Errorf("realtime: invalid event %+v", e)
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return b.rdb.Publish(ctx, b.Channel(e.AdminID), payload).Err()
}

// PublishOnce publishes e unless the same (meeting, status) was already
// published within ttl by any instance. It reports whether it published.
// The marker is removed again if publishing fails, so a retry can succeed;
// if the marker cannot be written the event is published anyway (a duplicate
// is harmless, a lost event is not).
func (b *Broker) PublishOnce(ctx context.Context, e Event, ttl time.Duration) (bool, error) {
	key := b.dedup + e.MeetingID.String() + ":" + e.Status
	first, err := b.rdb.SetNX(ctx, key, 1, ttl).Result()
	if err == nil && !first {
		return false, nil
	}
	if perr := b.Publish(ctx, e); perr != nil {
		if err == nil {
			_ = b.rdb.Del(context.WithoutCancel(ctx), key).Err()
		}
		return false, perr
	}
	return true, nil
}

// Subscribe opens a local subscription for tenant once this instance's Redis
// subscription is confirmed, so no event published after it returns is missed.
func (b *Broker) Subscribe(ctx context.Context, tenant, user uuid.UUID) (*Subscription, error) {
	b.startOnce.Do(b.start)
	t := time.NewTimer(subscribeTimeout)
	defer t.Stop()
	select {
	case <-b.ready:
	case <-t.C:
		return nil, ErrUnavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-b.ctx.Done():
		return nil, ErrUnavailable
	}
	return b.hub.Subscribe(tenant, user)
}

// Close stops the Redis subscription. Open local streams stay open but no
// longer receive events.
func (b *Broker) Close() {
	b.cancel()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ps != nil {
		_ = b.ps.Close()
	}
}

func (b *Broker) start() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return
	}
	// go-redis reconnects and re-subscribes on its own; each confirmation is
	// delivered as a *redis.Subscription.
	b.ps = b.rdb.PSubscribe(b.ctx, globEscape(b.prefix)+"*")
	ch := b.ps.ChannelWithSubscriptions(redis.WithChannelSize(256))
	go b.listen(ch)
}

func (b *Broker) listen(ch <-chan any) {
	for {
		select {
		case <-b.ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			switch m := msg.(type) {
			case *redis.Subscription:
				if m.Kind == "psubscribe" {
					b.readyOnce.Do(func() { close(b.ready) })
				}
			case *redis.Message:
				b.dispatch(m)
			}
		}
	}
}

func (b *Broker) dispatch(m *redis.Message) {
	var e Event
	if err := json.Unmarshal([]byte(m.Payload), &e); err != nil || !e.valid() || m.Channel != b.Channel(e.AdminID) {
		// The channel must match the payload's tenant: never route on one and deliver the other.
		b.log.Warn("dropping malformed meeting event", slog.String("channel", m.Channel))
		return
	}
	b.hub.Deliver(e)
}

// globEscape escapes Redis glob metacharacters in a literal prefix.
func globEscape(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '*', '?', '[', ']', '\\':
			sb.WriteByte('\\')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}
