package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/repository"
)

// PTTPermissions changes a participant's LiveKit publish permission in the
// meeting's TALK room (ADR-0005). Implementations call
// RoomService.UpdateParticipant; Revoke must return nil when the participant
// is no longer in the room (no permission can exist then).
type PTTPermissions interface {
	GrantPublish(ctx context.Context, talkRoom, identity string) error
	RevokePublish(ctx context.Context, talkRoom, identity string) error
}

// PTTSettings configure server-enforced PTT. All values are provisional
// defaults pending Flutter measurements (ADR-0005 §6).
type PTTSettings struct {
	LeaseTTL      time.Duration // lease without renewal; client renews while pressed
	GrantTimeout  time.Duration // max time for the LiveKit grant call
	RevokeTimeout time.Duration // max time for a synchronous revoke attempt
	StartLimit    int           // PTT starts per User per StartWindow (Redis; fails closed)
	StartWindow   time.Duration
	BatchSize     int // rows per reaper/outbox pass
}

// DefaultPTTSettings returns the provisional defaults.
func DefaultPTTSettings() PTTSettings {
	return PTTSettings{LeaseTTL: 10 * time.Second, GrantTimeout: 2 * time.Second, RevokeTimeout: 2 * time.Second,
		StartLimit: 30, StartWindow: 10 * time.Second, BatchSize: 200}
}

// PTTService grants and revokes publish permission per press.
type PTTService struct {
	d     *Deps
	perms PTTPermissions
	set   PTTSettings
	cache LeaseIndex // optional fast index for the guard (nil = database only)
}

// LeaseIndex is a fast index of identities holding a granted lease (Redis).
type LeaseIndex interface {
	Set(ctx context.Context, identity string, ttl time.Duration) error
	Delete(ctx context.Context, identity string) error
	Has(ctx context.Context, identity string) (bool, error)
	RegisterRoom(ctx context.Context, room string) error
	UnregisterRoom(ctx context.Context, room string) error
	RoomRegistered(ctx context.Context, room string) (bool, error)
}

// WithLeaseIndex enables the guard fast path (ADR-0005 §4).
func (s *PTTService) WithLeaseIndex(c LeaseIndex) *PTTService { s.cache = c; return s }

func (s *PTTService) indexTTL() time.Duration { return s.set.LeaseTTL + 2*time.Second }

func (s *PTTService) unindex(ctx context.Context, identity string) {
	if s.cache != nil && identity != "" {
		_ = s.cache.Delete(context.WithoutCancel(ctx), identity)
	}
}

// NewPTTService creates the service.
func NewPTTService(d *Deps, perms PTTPermissions, set PTTSettings) *PTTService {
	return &PTTService{d: d, perms: perms, set: set}
}

// PTTLease is the result of a successful start or renew.
type PTTLease struct {
	PTTID          uuid.UUID
	ClientSeq      int64
	GrantedAt      time.Time
	LeaseExpiresAt time.Time
	RenewAfter     time.Duration
}

// PTTStopResult is the (idempotent) result of a stop.
type PTTStopResult struct {
	PTTID     *uuid.UUID
	ClientSeq int64
	EndedAt   *time.Time
	EndReason string // empty if the sequence was never started and nothing was recorded
}

func (s *PTTService) lease(seg *repository.PTTSegment) PTTLease {
	return PTTLease{PTTID: seg.ID, ClientSeq: seg.ClientSeq, GrantedAt: *seg.GrantedAt,
		LeaseExpiresAt: *seg.LeaseExpiresAt, RenewAfter: s.set.LeaseTTL / 3}
}

func requireUser(p auth.Principal) error {
	if !p.IsUser() {
		return apperror.New(apperror.CodeForbidden, "Only Users can use Push-to-Talk.")
	}
	return nil
}

// session resolves the meeting (tenant-scoped; outside scope → 404) and the
// caller's open participant session.
func (s *PTTService) session(ctx context.Context, r *repository.Repos, p auth.Principal, meetingID uuid.UUID) (*repository.PTTMeeting, *repository.PTTParticipant, error) {
	m, err := r.PTT.Meeting(ctx, p.Tenant, meetingID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, nil, apperror.New(apperror.CodeNotFound, "Meeting not found.")
	}
	if err != nil {
		return nil, nil, err
	}
	part, err := r.PTT.OpenParticipant(ctx, meetingID, p.ID)
	if errors.Is(err, repository.ErrNotFound) {
		return m, nil, nil
	}
	return m, part, err
}

func mapPTTViolation(err error) error {
	switch {
	case repository.ConstraintViolated(err, repository.PTTConstraintLive):
		return apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
	case repository.ConstraintViolated(err, repository.PTTConstraintOpen):
		return apperror.New(apperror.CodePTTNotInMeeting, "Join the meeting before using Push-to-Talk.")
	case repository.ConstraintViolated(err, repository.PTTConstraintActive):
		return apperror.New(apperror.CodeForbidden, "Your account is not active.")
	case repository.ConstraintViolated(err, repository.PTTConstraintGlobal):
		return apperror.New(apperror.CodePTTGlobalMuted, "The Host has muted all participants.")
	case repository.ConstraintViolated(err, repository.PTTConstraintMuted):
		return apperror.New(apperror.CodePTTMuted, "The Host has muted you.")
	}
	return err
}

var errPTTRetry = errors.New("ptt: concurrent duplicate start")

// Start validates the caller and grants LiveKit publish permission for one
// press. Publish permission exists only after this returns successfully.
// Repeating a start with the same clientSeq returns the same lease.
func (s *PTTService) Start(ctx context.Context, p auth.Principal, meetingID uuid.UUID, clientSeq int64) (PTTLease, error) {
	if err := requireUser(p); err != nil {
		return PTTLease{}, err
	}
	if clientSeq < 0 {
		return PTTLease{}, apperror.Validation(apperror.FieldError{Field: "clientSeq", Message: "must be zero or greater"})
	}
	// Redis failure fails closed: no new grant.
	ok, _, err := s.d.Limiter.Allow(ctx, "ptt:start:"+p.ID.String(), s.set.StartLimit, s.set.StartWindow)
	if err != nil {
		s.d.Log.ErrorContext(ctx, "PTT rate limiter unavailable; refusing grant", slog.Any("error", err))
		return PTTLease{}, apperror.Wrap(err, apperror.CodeUnavailable, "Push-to-Talk is temporarily unavailable.")
	}
	if !ok {
		return PTTLease{}, apperror.New(apperror.CodeRateLimited, "Too many Push-to-Talk presses. Please wait a moment.")
	}

	for attempt := 0; attempt < 3; attempt++ {
		lease, err := s.startOnce(ctx, p, meetingID, clientSeq)
		if errors.Is(err, errPTTRetry) {
			continue
		}
		return lease, err
	}
	return PTTLease{}, apperror.New(apperror.CodeConflict, "Push-to-Talk request conflicted; please retry.")
}

func (s *PTTService) startOnce(ctx context.Context, p auth.Principal, meetingID uuid.UUID, seq int64) (PTTLease, error) {
	var (
		result      PTTLease
		grantFailed bool
		granted     bool // LiveKit permission may exist
		talkRoom    string
		identity    string
	)
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		// One round trip for all validation reads (each query costs a full DB RTT).
		st, err := r.PTT.StartState(ctx, p.Tenant, meetingID, p.ID, seq)
		if errors.Is(err, repository.ErrNotFound) {
			return apperror.New(apperror.CodeNotFound, "Meeting not found.")
		}
		if err != nil {
			return err
		}
		if st.MeetingStatus != "LIVE" || st.TalkRoom == nil {
			return apperror.New(apperror.CodeMeetingNotLive, "The meeting is not live.")
		}
		if st.ParticipantID == nil {
			return apperror.New(apperror.CodePTTNotInMeeting, "Join the meeting before using Push-to-Talk.")
		}
		part := &repository.PTTParticipant{ID: *st.ParticipantID, Identity: st.Identity}
		talkRoom, identity = *st.TalkRoom, part.Identity

		// Idempotency: the same clientSeq returns the same lease.
		if seg := st.Seg; seg != nil {
			if seg.Open() && seg.GrantedAt != nil {
				result = s.lease(seg)
				return nil
			}
			return apperror.New(apperror.CodePTTNotActive, "This Push-to-Talk press has already ended.")
		}
		if seq <= st.MaxSeq {
			return apperror.New(apperror.CodePTTSequenceStale, "Out-of-order Push-to-Talk request.")
		}
		// A newer press supersedes an open one (e.g. a lost release). The new
		// grant keeps permission continuous; on grant failure we revoke below.
		if st.OpenSegID != nil {
			if err := r.PTT.Supersede(ctx, *st.OpenSegID); err != nil {
				return err
			}
		}

		seg, err := r.PTT.InsertOpen(ctx, p.Tenant, meetingID, p.ID, part.ID, seq, s.set.LeaseTTL)
		if repository.ConstraintViolated(err, repository.PTTConstraintSeqKey) ||
			repository.ConstraintViolated(err, repository.PTTConstraintOneOpen) {
			// A concurrent start for this session committed first: re-evaluate.
			return errPTTRetry
		}
		if err != nil {
			return mapPTTViolation(err)
		}

		// The grant runs while this transaction holds FOR SHARE on the meeting,
		// participant and user rows, so a concurrent mute/end/deactivation
		// waits and then closes this segment (revoke follows the grant).
		// Index the lease BEFORE granting so the guard never fast-revokes a
		// legitimate press. Redis failure: no grant (fail closed).
		if s.cache != nil {
			if err := s.cache.Set(ctx, identity, s.indexTTL()); err != nil {
				return apperror.Wrap(err, apperror.CodeUnavailable, "Push-to-Talk is temporarily unavailable.")
			}
		}
		gctx, cancel := context.WithTimeout(ctx, s.set.GrantTimeout)
		gerr := s.perms.GrantPublish(gctx, talkRoom, identity)
		cancel()
		granted = true // even a timed-out call may have been applied
		if gerr != nil {
			s.d.Log.WarnContext(ctx, "PTT grant failed", slog.String("meeting_id", meetingID.String()), slog.Any("error", gerr))
			grantFailed = true
			s.unindex(ctx, identity)
			if _, err := r.PTT.End(ctx, seg.ID, repository.PTTEndGrantFailed); err != nil {
				return err
			}
			if s.revokeNow(ctx, talkRoom, identity) == nil {
				granted = false
				return r.PTT.MarkRevoked(ctx, seg.ID)
			}
			return nil // stays in the revoke outbox
		}
		seg, err = r.PTT.MarkGranted(ctx, seg.ID, s.set.LeaseTTL)
		if err != nil {
			return err
		}
		result = s.lease(seg)
		return nil
	})
	if errors.Is(err, errPTTRetry) {
		return PTTLease{}, err
	}
	if err != nil {
		var ae *apperror.Error
		if granted && !errors.As(err, &ae) {
			// Commit failed after LiveKit applied the grant: no lease row exists,
			// so revoke immediately (the in-room guard is the backstop).
			if rerr := s.revokeNow(context.WithoutCancel(ctx), talkRoom, identity); rerr != nil {
				s.d.Log.ErrorContext(ctx, "PTT revoke after failed commit failed", slog.Any("error", rerr))
			}
		}
		return PTTLease{}, err
	}
	if grantFailed {
		return PTTLease{}, apperror.New(apperror.CodePTTGrantFailed, "Could not enable your microphone. Please try again.")
	}
	return result, nil
}

func (s *PTTService) revokeNow(ctx context.Context, talkRoom, identity string) error {
	rctx, cancel := context.WithTimeout(ctx, s.set.RevokeTimeout)
	defer cancel()
	return s.perms.RevokePublish(rctx, talkRoom, identity)
}

// Stop ends the press identified by clientSeq and revokes publish permission.
// It is idempotent; a stop for a press whose start never arrived records a
// CANCELLED tombstone so a delayed start can never be granted.
func (s *PTTService) Stop(ctx context.Context, p auth.Principal, meetingID uuid.UUID, clientSeq int64, backgrounded bool) (PTTStopResult, error) {
	if err := requireUser(p); err != nil {
		return PTTStopResult{}, err
	}
	if clientSeq < 0 {
		return PTTStopResult{}, apperror.Validation(apperror.FieldError{Field: "clientSeq", Message: "must be zero or greater"})
	}
	reason := repository.PTTEndReleased
	if backgrounded {
		reason = repository.PTTEndBackgrounded
	}
	res := PTTStopResult{ClientSeq: clientSeq}
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		// Meeting check + session lock + sequence state in two round trips.
		st, err := r.PTT.StopState(ctx, p.Tenant, meetingID, p.ID, clientSeq)
		if errors.Is(err, repository.ErrNotFound) {
			return apperror.New(apperror.CodeNotFound, "Meeting not found.")
		}
		if err != nil {
			return err
		}
		if st.ParticipantID == nil {
			return nil // no session: nothing can be granted; idempotent no-op
		}
		part := &repository.PTTParticipant{ID: *st.ParticipantID, Identity: st.Identity}
		m := &repository.PTTMeeting{TalkRoom: st.TalkRoom}
		seg := st.Seg
		if seg == nil {
			if clientSeq > st.MaxSeq {
				seg, err = r.PTT.InsertCancelled(ctx, p.Tenant, meetingID, p.ID, part.ID, clientSeq)
				if err != nil {
					return err
				}
				res.PTTID, res.EndedAt, res.EndReason = &seg.ID, seg.EndedAt, *seg.EndReason
			}
			return nil
		}
		if seg.Open() {
			if seg, err = r.PTT.End(ctx, seg.ID, reason); err != nil {
				return err
			}
			s.unindex(ctx, part.Identity)
			// Revoke while holding the participant lock so a following start
			// cannot be granted before this revoke is applied.
			if m.TalkRoom != nil {
				if rerr := s.revokeNow(ctx, *m.TalkRoom, part.Identity); rerr != nil {
					s.d.Log.ErrorContext(ctx, "PTT revoke failed; queued for retry", slog.Any("error", rerr))
				} else if err := r.PTT.MarkRevoked(ctx, seg.ID); err != nil {
					return err
				}
			}
		}
		res.PTTID, res.EndedAt, res.EndReason = &seg.ID, seg.EndedAt, *seg.EndReason
		return nil
	})
	return res, err
}

// Renew extends the lease of the press identified by clientSeq. A client that
// receives PTT_NOT_ACTIVE must stop transmitting.
func (s *PTTService) Renew(ctx context.Context, p auth.Principal, meetingID uuid.UUID, clientSeq int64) (PTTLease, error) {
	if err := requireUser(p); err != nil {
		return PTTLease{}, err
	}
	var out PTTLease
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		_, part, err := s.session(ctx, r, p, meetingID)
		if err != nil {
			return err
		}
		if part == nil {
			return apperror.New(apperror.CodePTTNotActive, "Push-to-Talk is not active.")
		}
		seg, err := r.PTT.Renew(ctx, part.ID, clientSeq, s.set.LeaseTTL)
		if errors.Is(err, repository.ErrNotFound) {
			return apperror.New(apperror.CodePTTNotActive, "Push-to-Talk is not active.")
		}
		if err != nil {
			return err
		}
		if s.cache != nil {
			_ = s.cache.Set(ctx, part.Identity, s.indexTTL())
		}
		out = s.lease(seg)
		return nil
	})
	return out, err
}

// ExpireLeases closes abandoned presses (no release, no renewal) and revokes
// them. Run periodically (e.g. every second).
func (s *PTTService) ExpireLeases(ctx context.Context) (int, error) {
	var n int
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		segs, err := r.PTT.ExpireLeases(ctx, s.set.BatchSize)
		n = len(segs)
		return err
	})
	if err != nil || n == 0 {
		return n, err
	}
	_, err = s.ProcessRevokeOutbox(ctx)
	return n, err
}

// ProcessRevokeOutbox revokes LiveKit permission for every ended segment whose
// revoke is unconfirmed (closed by mute, meeting end, deactivation,
// disconnect, lease expiry or a failed synchronous revoke).
func (s *PTTService) ProcessRevokeOutbox(ctx context.Context) (int, error) {
	items, err := s.d.Store.R().PTT.RevokeOutbox(ctx, s.set.BatchSize)
	if err != nil {
		return 0, err
	}
	done := 0
	var firstErr error
	for _, it := range items {
		err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
			if err := r.PTT.LockParticipant(ctx, it.ParticipantID); err != nil {
				return err
			}
			seg, err := r.PTT.SegmentForUpdate(ctx, it.SegmentID)
			if err != nil {
				return err
			}
			if seg.RevokedAt != nil {
				return nil
			}
			// A newer granted lease legitimately holds the permission.
			held, err := r.PTT.HasOpenGranted(ctx, it.ParticipantID)
			if err != nil {
				return err
			}
			if !held {
				s.unindex(ctx, it.Identity)
			}
			if !held && it.TalkRoom != nil {
				if err := s.revokeNow(ctx, *it.TalkRoom, it.Identity); err != nil {
					return fmt.Errorf("revoke %s: %w", it.SegmentID, err)
				}
			}
			return r.PTT.MarkRevoked(ctx, it.SegmentID)
		})
		if err != nil {
			s.d.Log.ErrorContext(ctx, "PTT revoke outbox item failed", slog.Any("error", err))
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		done++
	}
	return done, firstErr
}

// EnforcePublishLease is called by the in-room guard (the hidden recorder) on
// participant_connected / track_published in a TALK room. It revokes publish
// permission from any User session without an open granted lease — e.g. a
// client replaying a refreshed LiveKit token captured during an earlier grant
// (ADR-0005 §4, PoC P6/P7). Returns true if a revoke was issued.
func (s *PTTService) EnforcePublishLease(ctx context.Context, talkRoom, identity string) (bool, error) {
	revoked := false
	// Fast path: no index entry means no lease can exist → revoke now (one local
	// Redis lookup + one LiveKit call), then verify against the database.
	fastRevoked := false
	if s.cache != nil {
		if has, err := s.cache.Has(ctx, identity); err == nil && !has {
			if s.revokeNow(ctx, talkRoom, identity) == nil {
				fastRevoked = true
			}
		}
	}
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		part, err := r.PTT.ParticipantByIdentity(ctx, talkRoom, identity)
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		if part != nil {
			if err := r.PTT.LockParticipant(ctx, part.ID); err != nil {
				return err
			}
			held, err := r.PTT.HasOpenGranted(ctx, part.ID)
			if err != nil {
				return err
			}
			if held {
				if fastRevoked {
					// Index was stale (e.g. Redis lost keys): restore the legitimate grant.
					if s.cache != nil {
						_ = s.cache.Set(ctx, identity, s.indexTTL())
					}
					gctx, cancel := context.WithTimeout(ctx, s.set.GrantTimeout)
					defer cancel()
					return s.perms.GrantPublish(gctx, talkRoom, identity)
				}
				return nil
			}
		}
		// Unknown identity or no lease: no publish permission may exist.
		revoked = true
		if fastRevoked {
			return nil
		}
		return s.revokeNow(ctx, talkRoom, identity)
	})
	return revoked, err
}

// FastRevokeIfUnleased is the guard's first action for a TALK-room participant:
// a single local index lookup; no entry → revoke at once (before any database
// query). Returns true if it revoked. The caller then runs the authoritative
// database check (EnforcePublishLease), which restores a legitimate grant if
// the index was stale.
func (s *PTTService) FastRevokeIfUnleased(ctx context.Context, talkRoom, identity string) bool {
	if s.cache == nil {
		return false
	}
	// Only rooms this deployment registered (another deployment may share the SFU).
	if owned, err := s.cache.RoomRegistered(ctx, talkRoom); err != nil || !owned {
		return false
	}
	has, err := s.cache.Has(ctx, identity)
	if err != nil || has {
		return false
	}
	return s.revokeNow(ctx, talkRoom, identity) == nil
}

// RegisterTalkRoom marks a TALK room as owned by this deployment (guard fast path).
func (s *PTTService) RegisterTalkRoom(ctx context.Context, room string) {
	if s.cache != nil {
		if err := s.cache.RegisterRoom(ctx, room); err != nil {
			s.d.Log.WarnContext(ctx, "register talk room failed; guard uses the database path", slog.Any("error", err))
		}
	}
}

// UnregisterTalkRoom removes the ownership mark.
func (s *PTTService) UnregisterTalkRoom(ctx context.Context, room string) {
	if s.cache != nil {
		_ = s.cache.UnregisterRoom(context.WithoutCancel(ctx), room)
	}
}
