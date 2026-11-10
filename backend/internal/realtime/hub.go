package realtime

import (
	"errors"
	"sync"

	"github.com/google/uuid"
)

// ErrTooManyStreams is returned when a User already has the maximum number of
// open streams on this instance.
var ErrTooManyStreams = errors.New("too many event streams")

// subscriberBuffer is the per-stream queue. Meeting events are rare; a stream
// that falls this far behind is closed (the client reconnects and re-polls).
const subscriberBuffer = 16

// Hub fans events out to the local subscribers of their tenant. Safe for
// concurrent use.
type Hub struct {
	maxPerUser int

	mu       sync.Mutex
	byTenant map[uuid.UUID]map[*Subscription]struct{}
	perUser  map[uuid.UUID]int
}

// NewHub creates a hub allowing maxPerUser concurrent streams per User
// (<= 0 means unlimited).
func NewHub(maxPerUser int) *Hub {
	return &Hub{maxPerUser: maxPerUser, byTenant: map[uuid.UUID]map[*Subscription]struct{}{}, perUser: map[uuid.UUID]int{}}
}

// Subscription receives the events of one tenant.
type Subscription struct {
	hub    *Hub
	tenant uuid.UUID
	user   uuid.UUID
	ch     chan Event
}

// Events yields the tenant's events. It is closed when the subscription is
// closed, including when the hub drops a subscriber that fell behind.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Close unsubscribes. Idempotent.
func (s *Subscription) Close() { s.hub.remove(s) }

// Subscribe registers a subscriber for tenant on behalf of user.
func (h *Hub) Subscribe(tenant, user uuid.UUID) (*Subscription, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.maxPerUser > 0 && h.perUser[user] >= h.maxPerUser {
		return nil, ErrTooManyStreams
	}
	s := &Subscription{hub: h, tenant: tenant, user: user, ch: make(chan Event, subscriberBuffer)}
	set := h.byTenant[tenant]
	if set == nil {
		set = map[*Subscription]struct{}{}
		h.byTenant[tenant] = set
	}
	set[s] = struct{}{}
	h.perUser[user]++
	return s, nil
}

// Deliver sends e to every local subscriber of e.AdminID and nobody else.
// It never blocks: subscribers whose queue is full are dropped.
func (h *Hub) Deliver(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.byTenant[e.AdminID] {
		select {
		case s.ch <- e:
		default:
			h.removeLocked(s)
		}
	}
}

// Count returns the number of open subscriptions (tests, metrics).
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, set := range h.byTenant {
		n += len(set)
	}
	return n
}

func (h *Hub) remove(s *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(s)
}

// removeLocked unregisters s and closes its channel exactly once (all sends
// and closes happen under h.mu).
func (h *Hub) removeLocked(s *Subscription) {
	set := h.byTenant[s.tenant]
	if _, ok := set[s]; !ok {
		return
	}
	delete(set, s)
	if len(set) == 0 {
		delete(h.byTenant, s.tenant)
	}
	if h.perUser[s.user]--; h.perUser[s.user] <= 0 {
		delete(h.perUser, s.user)
	}
	close(s.ch)
}
