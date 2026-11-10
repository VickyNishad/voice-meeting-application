//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"voicemeetingplatform/backend/internal/livekit"
)

// fakeLiveKit models the SFU state the backend controls: rooms, participants
// and their publish permission. Participants appear when a test "connects"
// them (simulating a client joining with a token).
type fakeLiveKit struct {
	mu        sync.Mutex
	rooms     map[string]map[string]*livekit.Participant
	calls     []string
	failGrant bool
	failRooms bool
	// failExists makes RoomExists fail (SFU API unreachable).
	failExists bool
	// capacity records the maxParticipants each room was (re)created with.
	capacity map[string]int
	// beforeCreate, when set, runs (outside the lock) at the start of every
	// CreateRoom — lets a test hold a recovery in flight.
	beforeCreate func(name string)
	// nextEvent is returned by VerifyWebhook (signature already "verified").
	nextEvent *livekit.Event
}

func newFakeLiveKit() *fakeLiveKit {
	return &fakeLiveKit{rooms: map[string]map[string]*livekit.Participant{}, capacity: map[string]int{}}
}

func (f *fakeLiveKit) log(s string) { f.calls = append(f.calls, s) }

// CreateRoom is idempotent like LiveKit's: an existing room is kept as is.
func (f *fakeLiveKit) CreateRoom(_ context.Context, name string, maxParticipants int) error {
	f.mu.Lock()
	hook := f.beforeCreate
	f.mu.Unlock()
	if hook != nil {
		hook(name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("create:" + name)
	if f.failRooms {
		return errors.New("livekit down")
	}
	if _, ok := f.rooms[name]; !ok {
		f.rooms[name] = map[string]*livekit.Participant{}
		f.capacity[name] = maxParticipants
	}
	return nil
}

// vanish closes a room the way the SFU does after its empty/departure timeout
// (not through the backend): everyone in it is gone.
func (f *fakeLiveKit) vanish(rooms ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range rooms {
		delete(f.rooms, r)
		delete(f.capacity, r)
	}
}

func (f *fakeLiveKit) set(fn func(f *fakeLiveKit)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeLiveKit) DeleteRoom(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("delete:" + name)
	delete(f.rooms, name)
	return nil
}

func (f *fakeLiveKit) SetPublish(_ context.Context, room, id string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if on {
		f.log("grant:" + id)
		if f.failGrant {
			return errors.New("grant failed")
		}
	} else {
		f.log("revoke:" + id)
	}
	p, ok := f.rooms[room][id]
	if !ok {
		return livekit.ErrNotFound
	}
	p.CanPublish = on
	return nil
}

func (f *fakeLiveKit) RemoveParticipant(_ context.Context, room, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("remove:" + room + ":" + id)
	delete(f.rooms[room], id)
	return nil
}

func (f *fakeLiveKit) ListParticipants(_ context.Context, room string) ([]livekit.Participant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rooms[room]
	if !ok {
		return nil, livekit.ErrNotFound
	}
	out := make([]livekit.Participant, 0, len(r))
	for _, p := range r {
		out = append(out, *p)
	}
	return out, nil
}

func (f *fakeLiveKit) RoomExists(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failExists {
		return false, errors.New("livekit unreachable")
	}
	_, ok := f.rooms[name]
	return ok, nil
}

func (f *fakeLiveKit) VerifyWebhook(r *http.Request) (livekit.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "valid-signature" || f.nextEvent == nil {
		return livekit.Event{}, errors.New("invalid signature")
	}
	return *f.nextEvent, nil
}

// connect simulates a client joining a room with a token's identity. canPublish
// lets a test simulate a client holding a replayed token with publish rights.
func (f *fakeLiveKit) connect(room, id string, canPublish bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.rooms[room]; ok {
		r[id] = &livekit.Participant{Identity: id, CanPublish: canPublish}
	}
}

func (f *fakeLiveKit) canPublish(room, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.rooms[room][id]
	return ok && p.CanPublish
}

func (f *fakeLiveKit) present(room, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.rooms[room][id]
	return ok
}

func (f *fakeLiveKit) roomExists(room string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.rooms[room]
	return ok
}

func (f *fakeLiveKit) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// videoGrant decodes the LiveKit grant from a minted token (no verification).
func videoGrant(t *testing.T, token string) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token is not a JWT")
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	requireNoErr(t, err)
	var c map[string]any
	requireNoErr(t, json.Unmarshal(b, &c))
	c["_sub"] = c["sub"]
	v, _ := c["video"].(map[string]any)
	if v == nil {
		t.Fatalf("token has no video grant")
	}
	v["_identity"] = c["sub"]
	return v
}
