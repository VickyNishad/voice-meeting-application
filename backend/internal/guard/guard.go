// Package guard runs the in-room lease guard (ADR-0005 §4): a hidden server
// participant in both rooms of every LIVE meeting that reports every
// participant connection and track publication to the meeting service, which
// removes identities without an open session and revokes publishing without an
// open granted lease (e.g. a client replaying a refreshed LiveKit token).
//
// The guard subscribes to no media. In Phase 7 it is merged into the recorder.
package guard

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	lksdk "github.com/livekit/server-sdk-go/v2"

	"voicemeetingplatform/backend/internal/livekit"
	"voicemeetingplatform/backend/internal/repository"
)

// SeenFunc is invoked (asynchronously) for every participant seen in a room.
type SeenFunc func(ctx context.Context, room, identity string)

// Minter mints guard tokens.
type Minter interface {
	Token(room, identity, name string, g livekit.Grant, ttl time.Duration) (string, time.Time, error)
	// ServerWSURL is the address server-side participants connect to.
	ServerWSURL() string
}

// Manager keeps one guard connection per room of each LIVE meeting.
type Manager struct {
	mint Minter
	seen SeenFunc
	log  *slog.Logger
	mu   sync.Mutex
	rms  map[uuid.UUID]*guarded
}

// guarded is the guard state of one meeting: one connection per room.
type guarded struct {
	rooms   map[string]*lksdk.Room
	joining bool
}

// New creates a manager.
func New(mint Minter, seen SeenFunc, log *slog.Logger) *Manager {
	return &Manager{mint: mint, seen: seen, log: log, rms: map[uuid.UUID]*guarded{}}
}

// Start joins both rooms of a meeting. It is idempotent and also repairs: rooms
// whose join failed or whose connection dropped are joined again, so calling it
// periodically (the reconciler does) keeps the guard present.
func (g *Manager) Start(m *repository.Meeting) {
	g.mu.Lock()
	st := g.rms[m.ID]
	if st == nil {
		st = &guarded{rooms: map[string]*lksdk.Room{}}
		g.rms[m.ID] = st
	}
	if st.joining {
		g.mu.Unlock()
		return
	}
	var need []string
	for _, name := range []string{m.TalkRoom, m.ListenRoom} {
		if st.rooms[name] == nil {
			need = append(need, name)
		}
	}
	if len(need) == 0 {
		g.mu.Unlock()
		return
	}
	st.joining = true
	g.mu.Unlock()
	go func() {
		joined := map[string]*lksdk.Room{}
		for _, name := range need {
			r, err := g.join(name, m.ID)
			if err != nil {
				g.log.Error("guard: join failed (retried by the reconciler)", slog.String("room", name), slog.Any("error", err))
				continue
			}
			joined[name] = r
		}
		g.mu.Lock()
		stopped := g.rms[m.ID] != st
		if !stopped {
			for name, r := range joined {
				st.rooms[name] = r
			}
			st.joining = false
		}
		g.mu.Unlock()
		if stopped { // outside the lock: Disconnect may run OnDisconnected
			for _, r := range joined {
				r.Disconnect()
			}
		}
	}()
}

// Rejoin replaces the meeting's guard connections (after its rooms were
// recreated, the old connections belong to closed rooms).
func (g *Manager) Rejoin(m *repository.Meeting) {
	g.Stop(m.ID)
	g.Start(m)
}

func (g *Manager) join(room string, meetingID uuid.UUID) (*lksdk.Room, error) {
	tok, _, err := g.mint.Token(room, "guard:"+meetingID.String(), "guard", livekit.Grant{Hidden: true}, time.Hour)
	if err != nil {
		return nil, err
	}
	report := func(identity string) {
		go g.seen(context.Background(), room, identity)
	}
	var self *lksdk.Room
	cb := lksdk.NewRoomCallback()
	cb.OnParticipantConnected = func(rp *lksdk.RemoteParticipant) { report(rp.Identity()) }
	cb.OnTrackPublished = func(_ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
		report(rp.Identity())
	}
	// A dropped connection (room closed, network) is forgotten so that the next
	// Start joins again.
	cb.OnDisconnected = func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if st := g.rms[meetingID]; st != nil && self != nil && st.rooms[room] == self {
			delete(st.rooms, room)
		}
	}
	r, err := lksdk.ConnectToRoomWithToken(g.mint.ServerWSURL(), tok, cb, lksdk.WithAutoSubscribe(false))
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	self = r
	g.mu.Unlock()
	for _, rp := range r.GetRemoteParticipants() {
		report(rp.Identity())
	}
	return r, nil
}

// Stop leaves a meeting's rooms.
func (g *Manager) Stop(meetingID uuid.UUID) {
	g.mu.Lock()
	st := g.rms[meetingID]
	delete(g.rms, meetingID)
	var rooms []*lksdk.Room
	if st != nil {
		for _, r := range st.rooms {
			rooms = append(rooms, r)
		}
	}
	g.mu.Unlock()
	for _, r := range rooms {
		r.Disconnect()
	}
}

// StopAll leaves every room (shutdown).
func (g *Manager) StopAll() {
	g.mu.Lock()
	ids := make([]uuid.UUID, 0, len(g.rms))
	for id := range g.rms {
		ids = append(ids, id)
	}
	g.mu.Unlock()
	for _, id := range ids {
		g.Stop(id)
	}
}

// Active reports how many meetings are guarded.
func (g *Manager) Active() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.rms)
}
