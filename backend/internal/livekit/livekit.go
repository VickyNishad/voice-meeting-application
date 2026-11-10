// Package livekit is the backend's only integration point with the LiveKit SFU:
// room lifecycle, server-side permission changes, participant removal, token
// minting and webhook verification. The API secret never leaves this process.
package livekit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/livekit/protocol/auth"
	lk "github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/webhook"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/twitchtv/twirp"
)

// Participant is a LiveKit participant as seen by the server.
type Participant struct {
	Identity   string
	CanPublish bool
	Published  int // published tracks
}

// RoomAPI is the server-side room control used by services and workers.
type RoomAPI interface {
	CreateRoom(ctx context.Context, name string, maxParticipants int) error
	// DeleteRoom disconnects everyone; a missing room is not an error.
	DeleteRoom(ctx context.Context, name string) error
	// SetPublish grants or revokes microphone publishing. ErrNotFound if the
	// participant is not in the room.
	SetPublish(ctx context.Context, room, identity string, on bool) error
	// RemoveParticipant disconnects one participant; missing is not an error.
	RemoveParticipant(ctx context.Context, room, identity string) error
	ListParticipants(ctx context.Context, room string) ([]Participant, error)
	// RoomExists reports whether the room is open on the SFU.
	RoomExists(ctx context.Context, name string) (bool, error)
}

// ErrNotFound reports a missing room or participant.
var ErrNotFound = errors.New("livekit: not found")

// Client implements RoomAPI and token minting against a LiveKit server.
type Client struct {
	rs        *lksdk.RoomServiceClient
	key       string
	secret    string
	wsURL     string
	serverURL string
}

// New creates a client. apiURL is the HTTP(S) base, wsURL the client URL.
func New(apiURL, wsURL, key, secret string) *Client {
	return &Client{rs: lksdk.NewRoomServiceClient(apiURL, key, secret), key: key, secret: secret, wsURL: wsURL,
		serverURL: serverWS(apiURL)}
}

// WSURL is the URL clients connect to.
func (c *Client) WSURL() string { return c.wsURL }

// ServerWSURL is the WebSocket URL for server-side participants (the guard): it
// is derived from the API URL, which may be an internal address (e.g.
// http://livekit:7880 in Compose) that clients cannot reach.
func (c *Client) ServerWSURL() string { return c.serverURL }

func serverWS(apiURL string) string {
	switch {
	case strings.HasPrefix(apiURL, "https://"):
		return "wss://" + strings.TrimPrefix(apiURL, "https://")
	case strings.HasPrefix(apiURL, "http://"):
		return "ws://" + strings.TrimPrefix(apiURL, "http://")
	}
	return apiURL
}

func notFound(err error) bool {
	var te twirp.Error
	return errors.As(err, &te) && te.Code() == twirp.NotFound
}

func (c *Client) CreateRoom(ctx context.Context, name string, maxParticipants int) error {
	_, err := c.rs.CreateRoom(ctx, &lk.CreateRoomRequest{Name: name, MaxParticipants: uint32(maxParticipants),
		EmptyTimeout: 600, DepartureTimeout: 60})
	return err
}

func (c *Client) DeleteRoom(ctx context.Context, name string) error {
	if _, err := c.rs.DeleteRoom(ctx, &lk.DeleteRoomRequest{Room: name}); err != nil && !notFound(err) {
		return err
	}
	return nil
}

func (c *Client) SetPublish(ctx context.Context, room, identity string, on bool) error {
	p := &lk.ParticipantPermission{CanPublish: on, CanSubscribe: false, CanPublishData: false}
	if on {
		p.CanPublishSources = []lk.TrackSource{lk.TrackSource_MICROPHONE}
	}
	_, err := c.rs.UpdateParticipant(ctx, &lk.UpdateParticipantRequest{Room: room, Identity: identity, Permission: p})
	if notFound(err) {
		return ErrNotFound
	}
	return err
}

func (c *Client) RemoveParticipant(ctx context.Context, room, identity string) error {
	_, err := c.rs.RemoveParticipant(ctx, &lk.RoomParticipantIdentity{Room: room, Identity: identity})
	if err != nil && !notFound(err) {
		return err
	}
	return nil
}

func (c *Client) ListParticipants(ctx context.Context, room string) ([]Participant, error) {
	res, err := c.rs.ListParticipants(ctx, &lk.ListParticipantsRequest{Room: room})
	if notFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := make([]Participant, 0, len(res.Participants))
	for _, p := range res.Participants {
		out = append(out, Participant{Identity: p.Identity, CanPublish: p.Permission.GetCanPublish(), Published: len(p.Tracks)})
	}
	return out, nil
}

func (c *Client) RoomExists(ctx context.Context, name string) (bool, error) {
	res, err := c.rs.ListRooms(ctx, &lk.ListRoomsRequest{Names: []string{name}})
	if err != nil {
		return false, err
	}
	return len(res.Rooms) > 0, nil
}

// Grant describes what a token allows. Publishing is only ever the
// microphone; Users never receive publish permission in a token (ADR-0005).
type Grant struct {
	CanPublish   bool
	CanSubscribe bool
	Hidden       bool
}

// Token mints a single-room token.
func (c *Client) Token(room, identity, name string, g Grant, ttl time.Duration) (string, time.Time, error) {
	vg := &auth.VideoGrant{RoomJoin: true, Room: room, Hidden: g.Hidden}
	vg.SetCanPublish(g.CanPublish)
	vg.SetCanSubscribe(g.CanSubscribe)
	vg.SetCanPublishData(false)
	vg.CanPublishSources = []string{"microphone"}
	exp := time.Now().Add(ttl)
	tok, err := auth.NewAccessToken(c.key, c.secret).SetIdentity(identity).SetName(name).
		SetValidFor(ttl).SetVideoGrant(vg).ToJWT()
	if err != nil {
		return "", time.Time{}, fmt.Errorf("mint token: %w", err)
	}
	return tok, exp, nil
}

// Event is a verified webhook event.
type Event struct {
	Name     string // participant_joined, participant_left, room_finished, track_published, ...
	Room     string
	Identity string
}

// VerifyWebhook authenticates a LiveKit webhook request (signed JWT with the
// body hash) and returns the event. Unsigned or tampered requests are rejected.
func (c *Client) VerifyWebhook(r *http.Request) (Event, error) {
	ev, err := webhook.ReceiveWebhookEvent(r, auth.NewSimpleKeyProvider(c.key, c.secret))
	if err != nil {
		return Event{}, err
	}
	out := Event{Name: ev.GetEvent(), Room: ev.GetRoom().GetName()}
	if p := ev.GetParticipant(); p != nil {
		out.Identity = p.GetIdentity()
	}
	return out, nil
}
