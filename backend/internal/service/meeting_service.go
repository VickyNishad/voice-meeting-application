package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/domain/retention"
	"voicemeetingplatform/backend/internal/livekit"
	"voicemeetingplatform/backend/internal/repository"
)

// TokenMinter mints LiveKit join tokens.
type TokenMinter interface {
	Token(room, identity, name string, g livekit.Grant, ttl time.Duration) (string, time.Time, error)
	WSURL() string
}

// MeetingSettings configure the meeting runtime.
type MeetingSettings struct {
	MaxParticipants int
	TokenTTL        time.Duration
	ConsentNotice   string
	LiveKitTimeout  time.Duration
}

// MeetingHooks notify the in-room guard when meetings start or end.
type MeetingHooks struct {
	Started func(m *repository.Meeting)
	Ended   func(meetingID uuid.UUID)
	// RoomsRecreated runs after missing LiveKit rooms of a LIVE meeting were
	// recreated. Server-side participants must re-attach: the guard here, and
	// (Phase 7) the recorder, which must treat the gap as a recording break —
	// any Egress bound to the old room ended with it.
	RoomsRecreated func(m *repository.Meeting)
}

// MeetingService implements the meeting lifecycle (ADR-0003 split rooms) and
// Host controls; PTT itself is PTTService (ADR-0005).
type MeetingService struct {
	d     *Deps
	rooms livekit.RoomAPI
	mint  TokenMinter
	ptt   *PTTService
	set   MeetingSettings
	Hooks MeetingHooks
}

// NewMeetingService wires the service.
func NewMeetingService(d *Deps, rooms livekit.RoomAPI, mint TokenMinter, ptt *PTTService, set MeetingSettings) *MeetingService {
	if set.LiveKitTimeout == 0 {
		set.LiveKitTimeout = 5 * time.Second
	}
	return &MeetingService{d: d, rooms: rooms, mint: mint, ptt: ptt, set: set}
}

// Connection is one LiveKit room connection for a client.
type Connection struct {
	URL       string
	Token     string
	ExpiresAt time.Time
}

// MeetingConnection holds both rooms' connections.
type MeetingConnection struct {
	MeetingID     uuid.UUID
	ParticipantID *uuid.UUID
	Identity      string
	Listen        Connection
	Talk          Connection
}

func hostIdentity(adminID uuid.UUID) string { return "host:" + adminID.String() }

// UserIdentityPrefix marks User participant identities ("user:<session id>").
const UserIdentityPrefix = "user:"

func (s *MeetingService) lk(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.set.LiveKitTimeout)
}

func meetingNotFound() error { return apperror.New(apperror.CodeNotFound, "Meeting not found.") }

// scope returns the tenant filter for a principal (nil = platform scope).
func scope(p auth.Principal) *uuid.UUID {
	if p.IsSuperAdmin() {
		return nil
	}
	t := p.Tenant
	return &t
}

// ---- lifecycle --------------------------------------------------------------------

// Start creates a LIVE meeting and both LiveKit rooms. Only the owning Admin
// can start meetings; the retention gate is enforced in the database.
func (s *MeetingService) Start(ctx context.Context, p auth.Principal) (*repository.Meeting, error) {
	if !p.IsAdmin() {
		return nil, apperror.New(apperror.CodeForbidden, "Only an Admin can start a meeting.")
	}
	id := uuid.New()
	listen, talk := "m-"+id.String()+"-l", "m-"+id.String()+"-t"
	var out *repository.Meeting
	created := false
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		pol, err := r.Retention.GetActive(ctx, p.ID, false)
		if errors.Is(err, repository.ErrNotFound) {
			return apperror.New(apperror.CodeRetentionPolicyRequired, "Configure a recording retention policy before starting a meeting")
		}
		if err != nil {
			return err
		}
		if v := retention.CheckDays(pol.RetentionDays, s.d.Settings.RetentionLimits); v != nil {
			return apperror.New(apperror.CodeRetentionPolicyInvalid, "Your retention policy is outside the allowed limits: "+v.Reason)
		}
		if err := r.Meetings.Insert(ctx, id, p.ID, pol.ID, listen, talk, s.set.MaxParticipants); err != nil {
			switch {
			case repository.ConstraintViolated(err, "meetings_one_active_per_admin"):
				return apperror.New(apperror.CodeMeetingAlreadyActive, "You already have an active meeting.")
			case repository.ConstraintViolated(err, "meetings_retention_policy_active"):
				return apperror.New(apperror.CodeRetentionPolicyRequired, "Configure a recording retention policy before starting a meeting")
			}
			return err
		}
		// Rooms are created inside the transaction: if LiveKit fails, no meeting exists.
		lctx, cancel := s.lk(ctx)
		defer cancel()
		for _, room := range []string{listen, talk} {
			if err := s.rooms.CreateRoom(lctx, room, roomCapacity(s.set.MaxParticipants)); err != nil {
				return audioUnavailable(err)
			}
		}
		created = true
		if err := record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &p.ID,
			Action: audit.MeetingStart, TargetType: "meeting", TargetID: id.String(), Outcome: audit.Success,
			Metadata: map[string]any{"retentionDays": pol.RetentionDays, "retentionPolicyId": pol.ID.String()}}); err != nil {
			return err
		}
		out, err = r.Meetings.Get(ctx, &p.ID, id)
		return err
	})
	if err != nil {
		if created {
			s.deleteRooms(context.WithoutCancel(ctx), listen, talk)
		}
		return nil, err
	}
	s.ptt.RegisterTalkRoom(ctx, talk)
	if s.Hooks.Started != nil {
		s.Hooks.Started(out)
	}
	return out, nil
}

// roomCapacity is the LiveKit room limit: Users plus the Host and the hidden
// guard/recorder participants.
func roomCapacity(maxUsers int) int { return maxUsers + 3 } // + Host, guard, recorder

func audioUnavailable(err error) error {
	return apperror.Wrap(err, apperror.CodeUnavailable, "The audio service is unavailable. Please try again.")
}

// errRoomsMissing is wrapped by ensureRooms recreation failures (retryable).
var errRoomsMissing = errors.New("livekit room missing")

// ensureRooms makes sure both LiveKit rooms of a LIVE meeting exist before any
// client is sent to them. LiveKit closes a room once it has been empty for its
// departure/empty timeout (e.g. the guard left during a backend restart while
// no client was connected); the meeting itself stays LIVE until the Host ends
// it, so missing rooms are recreated with the same names and configuration.
//
// Fast path: one existence check per room, no lock. Recovery path: the meeting
// row is locked (the same lock End takes), status and rooms are re-checked
// under it, and only then are rooms created — so concurrent joins create each
// room at most once and End can never be overtaken by a recovery (if End
// commits first the meeting is no longer LIVE and nothing is created; if the
// recovery commits first, End deletes the recreated rooms). CreateRoom with an
// existing name is idempotent on LiveKit, which also covers other instances.
func (s *MeetingService) ensureRooms(ctx context.Context, m *repository.Meeting) error {
	missing, err := s.missingRooms(ctx, m)
	if err != nil {
		return audioUnavailable(err)
	}
	if len(missing) == 0 {
		return nil
	}
	var cur *repository.Meeting
	var created []string
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		if cur, err = r.Meetings.ForUpdate(ctx, m.AdminID, m.ID); errors.Is(err, repository.ErrNotFound) {
			return meetingNotFound()
		} else if err != nil {
			return err
		}
		if cur.Status != "LIVE" {
			return apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
		}
		if missing, err = s.missingRooms(ctx, cur); err != nil {
			return audioUnavailable(err)
		}
		for _, room := range missing {
			lctx, cancel := s.lk(ctx)
			err := s.rooms.CreateRoom(lctx, room, roomCapacity(cur.MaxParticipants))
			cancel()
			if err != nil {
				return audioUnavailable(fmt.Errorf("%w: recreate %s: %w", errRoomsMissing, room, err))
			}
			created = append(created, room)
		}
		if len(created) == 0 {
			return nil
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorSystem, TenantID: &cur.AdminID,
			Action: audit.MeetingRoomsRecreate, TargetType: "meeting", TargetID: cur.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"rooms": created}})
	})
	if err != nil {
		// Rooms created before a failure stay: they are the meeting's own rooms
		// (correct names and configuration) and the next attempt finds them.
		s.d.Log.WarnContext(ctx, "recreate LiveKit rooms failed", slog.String("meeting", m.ID.String()), slog.Any("error", err))
		return err
	}
	if len(created) > 0 {
		s.d.Log.InfoContext(ctx, "recreated missing LiveKit rooms", slog.String("meeting", cur.ID.String()), slog.Any("rooms", created))
		s.ptt.RegisterTalkRoom(ctx, cur.TalkRoom)
		if s.Hooks.RoomsRecreated != nil {
			s.Hooks.RoomsRecreated(cur)
		}
	}
	return nil
}

func (s *MeetingService) missingRooms(ctx context.Context, m *repository.Meeting) ([]string, error) {
	var missing []string
	for _, room := range []string{m.ListenRoom, m.TalkRoom} {
		lctx, cancel := s.lk(ctx)
		ok, err := s.rooms.RoomExists(lctx, room)
		cancel()
		if err != nil {
			return nil, err
		}
		if !ok {
			missing = append(missing, room)
		}
	}
	return missing, nil
}

// OnRoomFinished handles LiveKit's room_finished event: a room of a meeting
// that is still LIVE was closed by the SFU (not by End), so it is recreated now
// rather than at the next join or reconcile tick.
func (s *MeetingService) OnRoomFinished(ctx context.Context, room string) {
	m, err := s.meetingForRoom(ctx, room)
	if err != nil || m.Status != "LIVE" {
		return
	}
	_ = s.ensureRooms(ctx, m) // logged; the reconciler retries
}

func (s *MeetingService) deleteRooms(ctx context.Context, rooms ...string) bool {
	ok := true
	for _, room := range rooms {
		lctx, cancel := s.lk(ctx)
		if err := s.rooms.DeleteRoom(lctx, room); err != nil {
			ok = false
			s.d.Log.WarnContext(ctx, "delete LiveKit room failed; reconciler will retry", slog.String("room", room), slog.Any("error", err))
		}
		cancel()
	}
	return ok
}

// End ends the meeting: participants and open PTT leases are closed in the
// database first, then both LiveKit rooms are deleted (disconnecting everyone).
func (s *MeetingService) End(ctx context.Context, p auth.Principal, id uuid.UUID) (*repository.Meeting, error) {
	if !p.IsAdmin() {
		return nil, apperror.New(apperror.CodeForbidden, "Only the Host can end the meeting.")
	}
	var m *repository.Meeting
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		if m, err = r.Meetings.ForUpdate(ctx, p.ID, id); errors.Is(err, repository.ErrNotFound) {
			return meetingNotFound()
		} else if err != nil {
			return err
		}
		if m.Status == "ENDED" {
			return apperror.New(apperror.CodeConflict, "The meeting has already ended.")
		}
		if err := r.Meetings.End(ctx, id, "HOST_ENDED"); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &p.ID,
			Action: audit.MeetingEnd, TargetType: "meeting", TargetID: id.String(), Outcome: audit.Success})
	})
	if err != nil {
		return nil, err
	}
	s.ptt.UnregisterTalkRoom(ctx, m.TalkRoom)
	if s.Hooks.Ended != nil {
		s.Hooks.Ended(id)
	}
	if s.deleteRooms(ctx, m.ListenRoom, m.TalkRoom) {
		_ = s.d.Store.R().Meetings.MarkRoomsClosed(ctx, id)
	}
	_, _ = s.ptt.ProcessRevokeOutbox(ctx) // rooms are gone: outbox entries resolve as revoked
	return s.d.Store.R().Meetings.Get(ctx, &p.ID, id)
}

// Get returns one meeting in scope.
func (s *MeetingService) Get(ctx context.Context, p auth.Principal, id uuid.UUID) (*repository.Meeting, error) {
	if p.IsUser() {
		return nil, apperror.New(apperror.CodeForbidden, "Not allowed.")
	}
	m, err := s.d.Store.R().Meetings.Get(ctx, scope(p), id)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, meetingNotFound()
	}
	return m, err
}

// List returns meeting history in scope. A Super Admin may filter by Admin.
func (s *MeetingService) List(ctx context.Context, p auth.Principal, adminID *uuid.UUID, from, to *time.Time, pg repository.Page) ([]*repository.Meeting, int, error) {
	if p.IsUser() {
		return nil, 0, apperror.New(apperror.CodeForbidden, "Not allowed.")
	}
	sc := scope(p)
	if sc == nil {
		sc = adminID
	}
	return s.d.Store.R().Meetings.List(ctx, sc, from, to, pg)
}

// Current returns the Admin's active meeting, or the owning Admin's LIVE
// meeting for a User (nil when none).
func (s *MeetingService) Current(ctx context.Context, p auth.Principal) (*repository.Meeting, error) {
	if p.IsSuperAdmin() {
		return nil, apperror.New(apperror.CodeForbidden, "Super Admins do not host meetings.")
	}
	m, err := s.d.Store.R().Meetings.Active(ctx, p.Tenant)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && p.IsUser() && m.Status != "LIVE") {
		return nil, nil
	}
	return m, err
}

// MutedByHost reports whether the calling User is individually muted in the
// meeting (shown in the User App; enforcement stays in PTT start).
func (s *MeetingService) MutedByHost(ctx context.Context, p auth.Principal, meetingID uuid.UUID) (bool, error) {
	if !p.IsUser() {
		return false, nil
	}
	return s.d.Store.R().Meetings.IsMuted(ctx, meetingID, p.ID)
}

// ConsentNotice is the configurable placeholder shown before joining (L-1).
func (s *MeetingService) ConsentNotice() string { return s.set.ConsentNotice }

// ---- connections ------------------------------------------------------------------

func (s *MeetingService) connection(room, identity, name string, g livekit.Grant) (Connection, error) {
	tok, exp, err := s.mint.Token(room, identity, name, g, s.set.TokenTTL)
	if err != nil {
		return Connection{}, err
	}
	return Connection{URL: s.mint.WSURL(), Token: tok, ExpiresAt: exp}, nil
}

// HostConnection mints the Host's tokens: publish in LISTEN, subscribe in TALK.
func (s *MeetingService) HostConnection(ctx context.Context, p auth.Principal, id uuid.UUID) (*MeetingConnection, error) {
	if !p.IsAdmin() {
		return nil, apperror.New(apperror.CodeForbidden, "Only the Host can join as Host.")
	}
	m, err := s.d.Store.R().Meetings.Get(ctx, &p.ID, id)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, meetingNotFound()
	}
	if err != nil {
		return nil, err
	}
	if m.Status != "LIVE" {
		return nil, apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
	}
	if err := s.ensureRooms(ctx, m); err != nil {
		return nil, err
	}
	ident := hostIdentity(p.ID)
	out := &MeetingConnection{MeetingID: id, Identity: ident}
	if out.Listen, err = s.connection(m.ListenRoom, ident, "Host", livekit.Grant{CanPublish: true}); err != nil {
		return nil, err
	}
	if out.Talk, err = s.connection(m.TalkRoom, ident, "Host", livekit.Grant{CanSubscribe: true}); err != nil {
		return nil, err
	}
	return out, nil
}

// Join admits a User (capacity is checked under an admission lock) and mints
// tokens WITHOUT publish permission: LISTEN subscribe-only, TALK nothing
// (publishing is granted per press, ADR-0005). Re-joining while a session is
// open reuses it (same identity).
func (s *MeetingService) Join(ctx context.Context, p auth.Principal, id uuid.UUID) (*MeetingConnection, error) {
	if !p.IsUser() {
		return nil, apperror.New(apperror.CodeForbidden, "Only Users can join as participants.")
	}
	// The rooms must exist before a session is admitted: a successful join is
	// never returned while audio is unreachable. Tenant scope first, so only the
	// owning Admin's Users can trigger a recovery.
	m, err := s.d.Store.R().Meetings.Get(ctx, &p.Tenant, id)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, meetingNotFound()
	}
	if err != nil {
		return nil, err
	}
	if m.Status != "LIVE" {
		return nil, apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
	}
	if err := s.ensureRooms(ctx, m); err != nil {
		return nil, err
	}
	var sess *repository.Participant
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		// Share lock: a concurrent End waits for this admission (and then closes
		// the new session), or this admission sees the ENDED meeting.
		m, err = r.Meetings.ForShare(ctx, p.Tenant, id)
		if errors.Is(err, repository.ErrNotFound) {
			return meetingNotFound()
		}
		if err != nil {
			return err
		}
		if m.Status != "LIVE" {
			return apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
		}
		if err := r.Meetings.LockAdmission(ctx, id); err != nil {
			return err
		}
		if sess, err = r.Meetings.OpenSession(ctx, id, p.ID); err == nil {
			return nil // reconnect: same session
		} else if !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		n, err := r.Meetings.CountOpen(ctx, id)
		if err != nil {
			return err
		}
		if n >= m.MaxParticipants {
			return apperror.New(apperror.CodeMeetingFull, "The meeting is full.")
		}
		sid := uuid.New()
		if err := r.Meetings.InsertSession(ctx, sid, p.Tenant, id, p.ID, UserIdentityPrefix+sid.String()); err != nil {
			return err
		}
		if err := record(ctx, r, audit.Event{ActorType: audit.ActorUser, ActorID: &p.ID, TenantID: &p.Tenant,
			Action: audit.MeetingJoin, TargetType: "meeting", TargetID: id.String(), Outcome: audit.Success,
			Metadata: map[string]any{"participantId": sid.String()}}); err != nil {
			return err
		}
		sess, err = r.Meetings.OpenSession(ctx, id, p.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &MeetingConnection{MeetingID: id, ParticipantID: &sess.ID, Identity: sess.Identity}
	if out.Listen, err = s.connection(m.ListenRoom, sess.Identity, sess.DisplayName, livekit.Grant{CanSubscribe: true}); err != nil {
		return nil, err
	}
	if out.Talk, err = s.connection(m.TalkRoom, sess.Identity, sess.DisplayName, livekit.Grant{}); err != nil {
		return nil, err
	}
	return out, nil
}

// Leave closes the caller's session (its open lease closes in the same
// transaction) and disconnects it from both rooms.
func (s *MeetingService) Leave(ctx context.Context, p auth.Principal, id uuid.UUID) error {
	if !p.IsUser() {
		return apperror.New(apperror.CodeForbidden, "Only Users can leave as participants.")
	}
	m, err := s.d.Store.R().Meetings.Get(ctx, &p.Tenant, id)
	if errors.Is(err, repository.ErrNotFound) {
		return meetingNotFound()
	}
	if err != nil {
		return err
	}
	var sess *repository.Participant
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		if sess, err = r.Meetings.OpenSession(ctx, id, p.ID); errors.Is(err, repository.ErrNotFound) {
			sess = nil
			return nil // idempotent
		} else if err != nil {
			return err
		}
		if _, err := r.Meetings.CloseSession(ctx, sess.ID, "LEFT"); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorUser, ActorID: &p.ID, TenantID: &p.Tenant,
			Action: audit.MeetingLeave, TargetType: "meeting", TargetID: id.String(), Outcome: audit.Success})
	})
	if err != nil || sess == nil {
		return err
	}
	s.disconnect(ctx, m, sess.Identity)
	return nil
}

// disconnect revokes and removes an identity from both rooms (best effort;
// the reconciler retries anything left behind).
func (s *MeetingService) disconnect(ctx context.Context, m *repository.Meeting, identity string) {
	_, _ = s.ptt.ProcessRevokeOutbox(ctx)
	for _, room := range []string{m.TalkRoom, m.ListenRoom} {
		lctx, cancel := s.lk(ctx)
		if err := s.rooms.RemoveParticipant(lctx, room, identity); err != nil {
			s.d.Log.WarnContext(ctx, "remove participant failed; reconciler will retry", slog.String("room", room), slog.Any("error", err))
		}
		cancel()
	}
}

// DisconnectSessions removes closed sessions from LiveKit (deactivation,
// permanent deletion). Called after the closing transaction committed.
func (s *MeetingService) DisconnectSessions(ctx context.Context, sessions []repository.Participant) {
	for _, sess := range sessions {
		m, err := s.d.Store.R().Meetings.Get(ctx, nil, sess.MeetingID)
		if err != nil {
			continue
		}
		s.disconnect(ctx, m, sess.Identity)
	}
}

// Participants lists open sessions (Host or Super Admin).
func (s *MeetingService) Participants(ctx context.Context, p auth.Principal, id uuid.UUID) (*repository.Meeting, []*repository.Participant, error) {
	m, err := s.Get(ctx, p, id)
	if err != nil {
		return nil, nil, err
	}
	ps, err := s.d.Store.R().Meetings.OpenParticipants(ctx, id)
	return m, ps, err
}

// ---- Host controls -----------------------------------------------------------------

// SetUserMute mutes or unmutes one User (owning Host only). Muting closes the
// User's open lease in the same transaction and revokes publishing; unmuting
// grants nothing — the User may press again.
func (s *MeetingService) SetUserMute(ctx context.Context, p auth.Principal, id, userID uuid.UUID, mute bool) error {
	if !p.IsAdmin() {
		return apperror.New(apperror.CodeForbidden, "Only the Host can mute participants.")
	}
	var m *repository.Meeting
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		if m, err = r.Meetings.Get(ctx, &p.ID, id); errors.Is(err, repository.ErrNotFound) {
			return meetingNotFound()
		} else if err != nil {
			return err
		}
		if m.Status != "LIVE" {
			return apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
		}
		if _, err := r.Users.Get(ctx, authorization.Tenant(p.ID), userID); errors.Is(err, repository.ErrNotFound) {
			return apperror.New(apperror.CodeNotFound, "User not found.")
		} else if err != nil {
			return err
		}
		var changed bool
		action, ev := audit.ParticipantUnmute, "UNMUTE"
		if mute {
			action, ev = audit.ParticipantMute, "MUTE"
			changed, err = r.Meetings.Mute(ctx, p.ID, id, userID, p.ID)
		} else {
			changed, err = r.Meetings.Unmute(ctx, id, userID)
		}
		if err != nil || !changed {
			return err // idempotent
		}
		if mute {
			// Revoke at the SFU before the remaining bookkeeping: the mute row's
			// trigger already waited for any in-flight grant, so this revoke follows it.
			// If the transaction later fails the User is revoked but not muted (fail closed).
			if sess, err := r.Meetings.OpenSession(ctx, id, userID); err == nil {
				s.revokeIdentity(ctx, m.TalkRoom, sess.Identity)
			}
		}
		if err := r.Meetings.MuteEvent(ctx, p.ID, id, &userID, ev, p.ID); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &p.ID,
			Action: action, TargetType: "user", TargetID: userID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"meetingId": id.String()}})
	})
	if err != nil {
		return err
	}
	if mute {
		s.revokeNow(ctx, m, &userID)
	}
	return nil
}

// SetGlobalMute mutes or unmutes every User (Host unaffected).
func (s *MeetingService) SetGlobalMute(ctx context.Context, p auth.Principal, id uuid.UUID, mute bool) error {
	if !p.IsAdmin() {
		return apperror.New(apperror.CodeForbidden, "Only the Host can mute participants.")
	}
	var m *repository.Meeting
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		if m, err = r.Meetings.ForUpdate(ctx, p.ID, id); errors.Is(err, repository.ErrNotFound) {
			return meetingNotFound()
		} else if err != nil {
			return err
		}
		if m.Status != "LIVE" {
			return apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
		}
		if m.GlobalMute == mute {
			return nil
		}
		if err := r.Meetings.SetGlobalMute(ctx, id, mute); err != nil {
			return err
		}
		if mute {
			// Same ordering argument as SetUserMute: revoke every open session now.
			if ps, err := r.Meetings.OpenParticipants(ctx, id); err == nil {
				for _, sp := range ps {
					s.revokeIdentity(ctx, m.TalkRoom, sp.Identity)
				}
			}
		}
		action, ev := audit.MeetingUnmuteAll, "UNMUTE"
		if mute {
			action, ev = audit.MeetingMuteAll, "MUTE"
		}
		if err := r.Meetings.MuteEvent(ctx, p.ID, id, nil, ev, p.ID); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &p.ID,
			Action: action, TargetType: "meeting", TargetID: id.String(), Outcome: audit.Success})
	})
	if err != nil {
		return err
	}
	if mute {
		s.revokeNow(ctx, m, nil)
	}
	return nil
}

// revokeNow processes the revoke outbox and, defensively, revokes publishing
// for the affected open sessions even if no lease existed (stale permission).
func (s *MeetingService) revokeNow(ctx context.Context, m *repository.Meeting, userID *uuid.UUID) {
	_, _ = s.ptt.ProcessRevokeOutbox(ctx)
	ps, err := s.d.Store.R().Meetings.OpenParticipants(ctx, m.ID)
	if err != nil {
		return
	}
	for _, sp := range ps {
		if userID != nil && sp.UserID != *userID {
			continue
		}
		lctx, cancel := s.lk(ctx)
		if err := s.rooms.SetPublish(lctx, m.TalkRoom, sp.Identity, false); err != nil && !errors.Is(err, livekit.ErrNotFound) {
			s.d.Log.WarnContext(ctx, "defensive revoke failed", slog.Any("error", err))
		}
		cancel()
	}
}

// ---- LiveKit events, guard and reconciliation -------------------------------------

// meetingForRoom finds the meeting owning a LiveKit room name.
func (s *MeetingService) meetingForRoom(ctx context.Context, room string) (*repository.Meeting, error) {
	idStr, ok := strings.CutPrefix(room, "m-")
	if !ok || len(idStr) < 3 {
		return nil, repository.ErrNotFound
	}
	id, err := uuid.Parse(idStr[:len(idStr)-2])
	if err != nil {
		return nil, repository.ErrNotFound
	}
	m, err := s.d.Store.R().Meetings.Get(ctx, nil, id)
	if err != nil {
		return nil, err
	}
	if room != m.ListenRoom && room != m.TalkRoom {
		return nil, repository.ErrNotFound
	}
	return m, nil
}

// OnParticipantSeen is called by the in-room guard (participant connected or
// track published) and the participant_joined/track_published webhooks. Any
// User identity without an open session in this meeting is removed; in the
// TALK room, publishing without an open granted lease is revoked.
func (s *MeetingService) OnParticipantSeen(ctx context.Context, room, identity string) {
	if !strings.HasPrefix(identity, UserIdentityPrefix) {
		return // Host, guard, recorder
	}
	// TALK rooms: revoke unleased publishers before any database round trip.
	if strings.HasSuffix(room, "-t") {
		s.ptt.FastRevokeIfUnleased(ctx, room, identity)
	}
	m, err := s.meetingForRoom(ctx, room)
	if err != nil {
		return
	}
	sess, err := s.d.Store.R().Meetings.SessionByIdentity(ctx, identity)
	if err != nil || sess.MeetingID != m.ID || m.Status != "LIVE" {
		s.removeUnknown(ctx, m, room, identity)
		return
	}
	if room == m.TalkRoom {
		if revoked, err := s.ptt.EnforcePublishLease(ctx, room, identity); err == nil && revoked {
			s.d.recordOutsideTx(ctx, audit.Event{ActorType: audit.ActorSystem, TenantID: &m.AdminID,
				Action: audit.PTTUnauthorizedPublish, TargetType: "participant", TargetID: sess.ID.String(),
				Outcome: audit.Success, Metadata: map[string]any{"meetingId": m.ID.String()}})
		}
	}
}

func (s *MeetingService) removeUnknown(ctx context.Context, m *repository.Meeting, room, identity string) {
	lctx, cancel := s.lk(ctx)
	defer cancel()
	if err := s.rooms.RemoveParticipant(lctx, room, identity); err != nil {
		return
	}
	s.d.recordOutsideTx(ctx, audit.Event{ActorType: audit.ActorSystem, TenantID: &m.AdminID,
		Action: audit.LiveKitParticipantRemove, TargetType: "livekit_identity", TargetID: identity, Outcome: audit.Success,
		Metadata: map[string]any{"meetingId": m.ID.String(), "room": room, "reason": "no open session"}})
}

// OnParticipantLeft closes the session when a User's connection to either room
// ends (participant_left webhook) and removes it from the other room.
func (s *MeetingService) OnParticipantLeft(ctx context.Context, room, identity string) {
	if !strings.HasPrefix(identity, UserIdentityPrefix) {
		return
	}
	m, err := s.meetingForRoom(ctx, room)
	if err != nil {
		return
	}
	sess, err := s.d.Store.R().Meetings.SessionByIdentity(ctx, identity)
	if err != nil || sess.MeetingID != m.ID {
		return
	}
	if closed, err := s.d.Store.R().Meetings.CloseSession(ctx, sess.ID, "DISCONNECTED"); err == nil && closed {
		s.disconnect(ctx, m, identity)
	}
}

// Reconcile compares LiveKit state with the database (periodic):
// unknown or closed User identities are removed, publishers without a lease are
// revoked, and rooms of ended meetings are deleted.
func (s *MeetingService) Reconcile(ctx context.Context) error {
	live, err := s.d.Store.R().Meetings.Live(ctx)
	if err != nil {
		return err
	}
	for _, m := range live {
		// A LIVE meeting must always have both rooms: recreate any the SFU
		// closed (formerly skipped here, leaving the meeting LIVE but unjoinable).
		if err := s.ensureRooms(ctx, m); err != nil {
			s.d.Log.WarnContext(ctx, "reconcile: rooms unavailable", slog.String("meeting", m.ID.String()), slog.Any("error", err))
			continue
		}
		// Re-attach the guard if its connection failed or dropped (idempotent).
		// Re-read first: the meeting may have ended since Live() listed it, and
		// End has already stopped its guard.
		if s.Hooks.Started != nil {
			if cur, err := s.d.Store.R().Meetings.Get(ctx, nil, m.ID); err == nil && cur.Status == "LIVE" {
				s.Hooks.Started(cur)
			}
		}
		for _, room := range []string{m.ListenRoom, m.TalkRoom} {
			lctx, cancel := s.lk(ctx)
			ps, err := s.rooms.ListParticipants(lctx, room)
			cancel()
			if errors.Is(err, livekit.ErrNotFound) {
				continue // closed since ensureRooms; the next tick recreates it
			}
			if err != nil {
				s.d.Log.WarnContext(ctx, "reconcile: list participants failed", slog.String("room", room), slog.Any("error", err))
				continue
			}
			for _, lp := range ps {
				if room == m.TalkRoom && !lp.CanPublish && lp.Published == 0 {
					// Not publishing: still verify the identity has a session.
					if sess, err := s.d.Store.R().Meetings.SessionByIdentity(ctx, lp.Identity); err == nil && sess.MeetingID == m.ID {
						continue
					}
				}
				s.OnParticipantSeen(ctx, room, lp.Identity)
			}
		}
	}
	ended, err := s.d.Store.R().Meetings.EndedWithOpenRooms(ctx, 50)
	if err != nil {
		return err
	}
	for _, m := range ended {
		if s.deleteRooms(ctx, m.ListenRoom, m.TalkRoom) {
			_ = s.d.Store.R().Meetings.MarkRoomsClosed(ctx, m.ID)
		}
	}
	return nil
}

// String helps logging.
func (c Connection) String() string {
	return fmt.Sprintf("connection(%s, expires %s)", c.URL, c.ExpiresAt)
}

// OpenCount returns the number of open participant sessions.
func (s *MeetingService) OpenCount(ctx context.Context, id uuid.UUID) (int, error) {
	return s.d.Store.R().Meetings.CountOpen(ctx, id)
}

// LiveMeetings returns every LIVE meeting (startup of the guard).
func (s *MeetingService) LiveMeetings(ctx context.Context) ([]*repository.Meeting, error) {
	return s.d.Store.R().Meetings.Live(ctx)
}

func (s *MeetingService) revokeIdentity(ctx context.Context, room, identity string) {
	lctx, cancel := s.lk(ctx)
	defer cancel()
	if err := s.rooms.SetPublish(lctx, room, identity, false); err != nil && !errors.Is(err, livekit.ErrNotFound) {
		s.d.Log.WarnContext(ctx, "immediate revoke failed; outbox will retry", slog.Any("error", err))
	}
}
