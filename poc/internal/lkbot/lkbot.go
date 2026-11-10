// Package lkbot provides LiveKit test participants ("bots") for PoC
// experiments: they join rooms with server-minted grants, publish Opus files
// and count RTP packets received from each remote participant.
package lkbot

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
)

// Env holds LiveKit connection settings.
type Env struct {
	WSURL, HTTPURL, Key, Secret string
	RS                          *lksdk.RoomServiceClient
	SinglePC                    bool
	// TokenTTL is the validity of minted join tokens (default 1h).
	TokenTTL time.Duration
}

// LoadEnv reads LiveKit settings from a .env file.
func LoadEnv(path string) (*Env, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	vals := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	port := vals["LIVEKIT_HTTP_HOST_PORT"]
	if port == "" {
		port = "57880"
	}
	e := &Env{WSURL: "ws://localhost:" + port, HTTPURL: "http://localhost:" + port,
		Key: vals["LIVEKIT_API_KEY"], Secret: vals["LIVEKIT_API_SECRET"]}
	if e.Key == "" || e.Secret == "" {
		return nil, fmt.Errorf("LIVEKIT_API_KEY/SECRET missing in %s", path)
	}
	e.RS = lksdk.NewRoomServiceClient(e.HTTPURL, e.Key, e.Secret)
	return e, nil
}

// T returns a pointer to b (grant helper).
func T(b bool) *bool { return &b }

// Token mints a room token.
func (e *Env) Token(room, identity string, g auth.VideoGrant) (string, error) {
	g.Room, g.RoomJoin = room, true
	ttl := e.TokenTTL
	if ttl == 0 {
		ttl = time.Hour
	}
	return auth.NewAccessToken(e.Key, e.Secret).SetIdentity(identity).SetValidFor(ttl).SetVideoGrant(&g).ToJWT()
}

// Bot is one connection of one participant to one room.
type Bot struct {
	Name string
	Room *lksdk.Room
	mu   sync.Mutex
	rx   map[string]*atomic.Int64
	// OnTrack, if set, receives every subscribed remote track (e.g. a recorder).
	OnTrack func(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant)
}

// Opts configure a bot.
type Opts struct {
	AutoSubscribe bool
	Aggressive    bool // subscribe to every publication (modified client)
	OnTrack       func(tr *webrtc.TrackRemote, rp *lksdk.RemoteParticipant)
	// Observer hooks (server-side recorder/agent behaviour).
	OnParticipantConnected func(rp *lksdk.RemoteParticipant)
	OnTrackPublished       func(pub *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant)
}

// Join connects a bot.
func (e *Env) Join(room, identity string, g auth.VideoGrant, o Opts) (*Bot, error) {
	b := &Bot{Name: identity, rx: map[string]*atomic.Int64{}, OnTrack: o.OnTrack}
	cb := lksdk.NewRoomCallback()
	cb.ParticipantCallback.OnTrackSubscribed = func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
		if b.OnTrack != nil {
			b.OnTrack(tr, rp)
			return
		}
		ctr := b.counter(rp.Identity())
		go func() {
			for {
				if _, _, err := tr.ReadRTP(); err != nil {
					return
				}
				ctr.Add(1)
			}
		}()
	}
	if o.Aggressive {
		cb.ParticipantCallback.OnTrackPublished = func(pub *lksdk.RemoteTrackPublication, _ *lksdk.RemoteParticipant) {
			_ = pub.SetSubscribed(true)
		}
	}
	if o.OnTrackPublished != nil {
		cb.ParticipantCallback.OnTrackPublished = o.OnTrackPublished
	}
	if o.OnParticipantConnected != nil {
		cb.OnParticipantConnected = o.OnParticipantConnected
	}
	tok, err := e.Token(room, identity, g)
	if err != nil {
		return nil, err
	}
	opts := []lksdk.ConnectOption{lksdk.WithAutoSubscribe(o.AutoSubscribe)}
	if e.SinglePC {
		opts = append(opts, lksdk.WithSinglePeerConnection())
	}
	r, err := lksdk.ConnectToRoomWithToken(e.WSURL, tok, cb, opts...)
	if err != nil {
		return nil, fmt.Errorf("%s join %s: %w", identity, room, err)
	}
	b.Room = r
	if o.Aggressive {
		for _, rp := range r.GetRemoteParticipants() {
			for _, p := range rp.TrackPublications() {
				if rpub, ok := p.(*lksdk.RemoteTrackPublication); ok {
					_ = rpub.SetSubscribed(true)
				}
			}
		}
	}
	return b, nil
}

func (b *Bot) counter(id string) *atomic.Int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c, ok := b.rx[id]; ok {
		return c
	}
	c := &atomic.Int64{}
	b.rx[id] = c
	return c
}

// Received returns RTP packets received from a publisher identity.
func (b *Bot) Received(from string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c, ok := b.rx[from]; ok {
		return c.Load()
	}
	return 0
}

// ReceivedFromOthers sums packets from every identity except the given ones.
func (b *Bot) ReceivedFromOthers(except ...string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	var n int64
outer:
	for id, c := range b.rx {
		for _, e := range except {
			if id == e {
				continue outer
			}
		}
		n += c.Load()
	}
	return n
}

// Publish publishes an Opus/Ogg file as the microphone track.
func (b *Bot) Publish(file string) (*lksdk.LocalTrackPublication, error) {
	tr, err := lksdk.NewLocalFileTrack(file, lksdk.ReaderTrackWithFrameDuration(20*time.Millisecond))
	if err != nil {
		return nil, err
	}
	return b.Room.LocalParticipant.PublishTrack(tr, &lksdk.TrackPublicationOptions{Name: "mic", Source: livekit.TrackSource_MICROPHONE})
}

// Leave disconnects.
func (b *Bot) Leave() {
	if b != nil && b.Room != nil {
		b.Room.Disconnect()
	}
}

// Snapshot returns packets received per publisher identity.
func (b *Bot) Snapshot() map[string]int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]int64, len(b.rx))
	for id, c := range b.rx {
		out[id] = c.Load()
	}
	return out
}
