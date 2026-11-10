package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PTT segment end reasons (ptt_events.end_reason).
const (
	PTTEndReleased       = "RELEASED"
	PTTEndBackgrounded   = "APP_BACKGROUNDED"
	PTTEndLeaseExpired   = "LEASE_EXPIRED"
	PTTEndGrantFailed    = "GRANT_FAILED"
	PTTEndCancelled      = "CANCELLED"
	PTTEndSuperseded     = "SUPERSEDED"
	PTTEndHostMuted      = "HOST_MUTED"
	PTTEndGlobalMuted    = "GLOBAL_MUTED"
	PTTEndMeetingEnded   = "MEETING_ENDED"
	PTTEndDisconnected   = "DISCONNECTED"
	PTTEndAccountDeact   = "ACCOUNT_DEACTIVATED"
	PTTConstraintSeqKey  = "ptt_events_participant_seq_key"
	PTTConstraintLive    = "ptt_meeting_live"
	PTTConstraintOpen    = "ptt_participant_open"
	PTTConstraintActive  = "ptt_user_active"
	PTTConstraintGlobal  = "ptt_not_global_muted"
	PTTConstraintMuted   = "ptt_not_muted"
	PTTConstraintImmut   = "ptt_events_ended_immutable"
	PTTConstraintOneOpen = "ptt_events_one_open_per_participant"
	pttSegmentCols       = `id, admin_id, meeting_id, user_id, participant_id, client_seq, started_at, granted_at, lease_expires_at, ended_at, end_reason, revoked_at`
	pttSegmentColsE      = `e.id, e.admin_id, e.meeting_id, e.user_id, e.participant_id, e.client_seq, e.started_at, e.granted_at, e.lease_expires_at, e.ended_at, e.end_reason, e.revoked_at`
)

// PTTSegment is one server-authorised PTT lease (ptt_events row).
type PTTSegment struct {
	ID             uuid.UUID
	AdminID        uuid.UUID
	MeetingID      uuid.UUID
	UserID         uuid.UUID
	ParticipantID  uuid.UUID
	ClientSeq      int64
	StartedAt      time.Time
	GrantedAt      *time.Time
	LeaseExpiresAt *time.Time
	EndedAt        *time.Time
	EndReason      *string
	RevokedAt      *time.Time
}

// Open reports whether the segment has not ended.
func (s *PTTSegment) Open() bool { return s.EndedAt == nil }

// PTTMeeting is the meeting data PTT needs.
type PTTMeeting struct {
	ID       uuid.UUID
	AdminID  uuid.UUID
	Status   string
	TalkRoom *string
}

// PTTParticipant is an open participant session.
type PTTParticipant struct {
	ID       uuid.UUID
	Identity string
}

// PTTOutboxItem is an ended segment whose LiveKit revoke is unconfirmed.
type PTTOutboxItem struct {
	SegmentID     uuid.UUID
	ParticipantID uuid.UUID
	Identity      string
	TalkRoom      *string
}

// PTTRepo persists PTT leases.
type PTTRepo struct{ db DBTX }

func scanSegment(row pgx.Row) (*PTTSegment, error) {
	var s PTTSegment
	err := row.Scan(&s.ID, &s.AdminID, &s.MeetingID, &s.UserID, &s.ParticipantID, &s.ClientSeq, &s.StartedAt,
		&s.GrantedAt, &s.LeaseExpiresAt, &s.EndedAt, &s.EndReason, &s.RevokedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &s, nil
}

// Meeting returns a meeting of the given tenant.
func (r *PTTRepo) Meeting(ctx context.Context, adminID, meetingID uuid.UUID) (*PTTMeeting, error) {
	var m PTTMeeting
	err := r.db.QueryRow(ctx,
		`SELECT id, admin_id, status, livekit_talk_room_name FROM meetings WHERE id = $1 AND admin_id = $2`,
		meetingID, adminID).Scan(&m.ID, &m.AdminID, &m.Status, &m.TalkRoom)
	if err != nil {
		return nil, notFound(err)
	}
	return &m, nil
}

// OpenParticipant returns the User's open session in the meeting.
func (r *PTTRepo) OpenParticipant(ctx context.Context, meetingID, userID uuid.UUID) (*PTTParticipant, error) {
	var p PTTParticipant
	err := r.db.QueryRow(ctx,
		`SELECT id, livekit_identity FROM meeting_participants
		  WHERE meeting_id = $1 AND user_id = $2 AND left_at IS NULL`, meetingID, userID).Scan(&p.ID, &p.Identity)
	if err != nil {
		return nil, notFound(err)
	}
	return &p, nil
}

// LockParticipant serialises stop/revoke with PTT start for one session.
// The lock conflicts with the FOR SHARE taken by the start validation trigger.
func (r *PTTRepo) LockParticipant(ctx context.Context, participantID uuid.UUID) error {
	var id uuid.UUID
	return notFound(r.db.QueryRow(ctx,
		`SELECT id FROM meeting_participants WHERE id = $1 FOR NO KEY UPDATE`, participantID).Scan(&id))
}

// BySeq returns the participant's segment with clientSeq.
func (r *PTTRepo) BySeq(ctx context.Context, participantID uuid.UUID, seq int64) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`SELECT `+pttSegmentCols+` FROM ptt_events WHERE participant_id = $1 AND client_seq = $2`, participantID, seq))
}

// MaxSeq returns the highest clientSeq used in the session (-1 if none).
func (r *PTTRepo) MaxSeq(ctx context.Context, participantID uuid.UUID) (int64, error) {
	var m int64
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(max(client_seq), -1) FROM ptt_events WHERE participant_id = $1`, participantID).Scan(&m)
	return m, err
}

// OpenSegment returns the session's open segment.
func (r *PTTRepo) OpenSegment(ctx context.Context, participantID uuid.UUID) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`SELECT `+pttSegmentCols+` FROM ptt_events WHERE participant_id = $1 AND ended_at IS NULL`, participantID))
}

// InsertOpen creates an open, not yet granted segment. The insert trigger
// validates meeting, participant, user and mute state under row locks.
func (r *PTTRepo) InsertOpen(ctx context.Context, adminID, meetingID, userID, participantID uuid.UUID, seq int64, lease time.Duration) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`INSERT INTO ptt_events (admin_id, meeting_id, user_id, participant_id, client_seq, started_at, lease_expires_at)
		 VALUES ($1, $2, $3, $4, $5, clock_timestamp(), clock_timestamp() + make_interval(secs => $6))
		 RETURNING `+pttSegmentCols, adminID, meetingID, userID, participantID, seq, lease.Seconds()))
}

// InsertCancelled records a stop for a clientSeq whose start never arrived,
// so a late start with that sequence can never be granted.
func (r *PTTRepo) InsertCancelled(ctx context.Context, adminID, meetingID, userID, participantID uuid.UUID, seq int64) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`INSERT INTO ptt_events (admin_id, meeting_id, user_id, participant_id, client_seq, started_at, ended_at, end_reason, revoked_at)
		 VALUES ($1, $2, $3, $4, $5, clock_timestamp(), clock_timestamp(), 'CANCELLED', clock_timestamp())
		 RETURNING `+pttSegmentCols, adminID, meetingID, userID, participantID, seq))
}

// MarkGranted records the authoritative start (LiveKit grant confirmed) and
// starts the lease from that moment.
func (r *PTTRepo) MarkGranted(ctx context.Context, id uuid.UUID, lease time.Duration) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`UPDATE ptt_events e SET granted_at = c.t, lease_expires_at = c.t + make_interval(secs => $2)
		   FROM (SELECT clock_timestamp() AS t) c
		  WHERE e.id = $1 AND e.ended_at IS NULL AND e.granted_at IS NULL RETURNING `+pttSegmentColsE, id, lease.Seconds()))
}

// End closes an open segment (authoritative end = now). ErrNotFound if it was
// already closed.
func (r *PTTRepo) End(ctx context.Context, id uuid.UUID, reason string) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`UPDATE ptt_events SET ended_at = clock_timestamp(), end_reason = $2
		  WHERE id = $1 AND ended_at IS NULL RETURNING `+pttSegmentCols, id, reason))
}

// MarkRevoked confirms that LiveKit publish permission was revoked (or is
// legitimately held by a newer lease).
func (r *PTTRepo) MarkRevoked(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.Exec(ctx,
		`UPDATE ptt_events SET revoked_at = clock_timestamp() WHERE id = $1 AND ended_at IS NOT NULL AND revoked_at IS NULL`, id)
	return err
}

// Renew extends an open, granted lease.
func (r *PTTRepo) Renew(ctx context.Context, participantID uuid.UUID, seq int64, lease time.Duration) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx,
		`UPDATE ptt_events SET lease_expires_at = clock_timestamp() + make_interval(secs => $3)
		  WHERE participant_id = $1 AND client_seq = $2 AND ended_at IS NULL AND granted_at IS NOT NULL
		    AND lease_expires_at > clock_timestamp()
		 RETURNING `+pttSegmentCols, participantID, seq, lease.Seconds()))
}

// ExpireLeases closes open segments whose lease has expired.
func (r *PTTRepo) ExpireLeases(ctx context.Context, limit int) ([]*PTTSegment, error) {
	rows, err := r.db.Query(ctx,
		`UPDATE ptt_events SET ended_at = clock_timestamp(), end_reason = 'LEASE_EXPIRED'
		  WHERE id IN (SELECT id FROM ptt_events
		                WHERE ended_at IS NULL AND lease_expires_at <= clock_timestamp()
		                ORDER BY lease_expires_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		 RETURNING `+pttSegmentCols, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PTTSegment
	for rows.Next() {
		s, err := scanSegment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RevokeOutbox lists ended segments whose revoke is not yet confirmed.
func (r *PTTRepo) RevokeOutbox(ctx context.Context, limit int) ([]PTTOutboxItem, error) {
	rows, err := r.db.Query(ctx,
		`SELECT e.id, e.participant_id, p.livekit_identity, m.livekit_talk_room_name
		   FROM ptt_events e
		   JOIN meeting_participants p ON p.id = e.participant_id
		   JOIN meetings m ON m.id = e.meeting_id
		  WHERE e.ended_at IS NOT NULL AND e.revoked_at IS NULL
		  ORDER BY e.ended_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PTTOutboxItem
	for rows.Next() {
		var it PTTOutboxItem
		if err := rows.Scan(&it.SegmentID, &it.ParticipantID, &it.Identity, &it.TalkRoom); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SegmentForUpdate locks one segment row.
func (r *PTTRepo) SegmentForUpdate(ctx context.Context, id uuid.UUID) (*PTTSegment, error) {
	return scanSegment(r.db.QueryRow(ctx, `SELECT `+pttSegmentCols+` FROM ptt_events WHERE id = $1 FOR UPDATE`, id))
}

// HasOpenGranted reports whether the session currently holds a granted lease.
func (r *PTTRepo) HasOpenGranted(ctx context.Context, participantID uuid.UUID) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM ptt_events WHERE participant_id = $1 AND ended_at IS NULL AND granted_at IS NOT NULL)`,
		participantID).Scan(&ok)
	return ok, err
}

// ParticipantByIdentity finds the open session for a LiveKit identity in a talk room.
func (r *PTTRepo) ParticipantByIdentity(ctx context.Context, talkRoom, identity string) (*PTTParticipant, error) {
	var p PTTParticipant
	err := r.db.QueryRow(ctx,
		`SELECT p.id, p.livekit_identity FROM meeting_participants p
		   JOIN meetings m ON m.id = p.meeting_id
		  WHERE m.livekit_talk_room_name = $1 AND p.livekit_identity = $2 AND p.left_at IS NULL`,
		talkRoom, identity).Scan(&p.ID, &p.Identity)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// PTTStartState is everything a PTT start needs, read in ONE round trip
// (latency: every query costs a full database RTT, ADR-0005 §7 / T-21).
type PTTStartState struct {
	MeetingStatus string
	TalkRoom      *string
	ParticipantID *uuid.UUID
	Identity      string
	Seg           *PTTSegment // segment with the requested clientSeq, if any
	MaxSeq        int64
	OpenSegID     *uuid.UUID
}

// StartState returns the tenant-scoped meeting, the caller's open session and
// its PTT sequence state. ErrNotFound if the meeting is not in the tenant.
func (r *PTTRepo) StartState(ctx context.Context, adminID, meetingID, userID uuid.UUID, seq int64) (*PTTStartState, error) {
	var st PTTStartState
	var segID *uuid.UUID
	var segSeq *int64
	var segGranted, segLease, segEnded *time.Time
	var segReason *string
	var ident *string
	err := r.db.QueryRow(ctx, `
		SELECT m.status, m.livekit_talk_room_name, p.id, p.livekit_identity,
		       s.id, s.client_seq, s.granted_at, s.lease_expires_at, s.ended_at, s.end_reason,
		       COALESCE((SELECT max(client_seq) FROM ptt_events WHERE participant_id = p.id), -1),
		       (SELECT id FROM ptt_events WHERE participant_id = p.id AND ended_at IS NULL)
		  FROM meetings m
		  LEFT JOIN meeting_participants p ON p.meeting_id = m.id AND p.user_id = $3 AND p.left_at IS NULL
		  LEFT JOIN ptt_events s ON s.participant_id = p.id AND s.client_seq = $4
		 WHERE m.id = $2 AND m.admin_id = $1`, adminID, meetingID, userID, seq).
		Scan(&st.MeetingStatus, &st.TalkRoom, &st.ParticipantID, &ident, &segID, &segSeq, &segGranted, &segLease,
			&segEnded, &segReason, &st.MaxSeq, &st.OpenSegID)
	if err != nil {
		return nil, notFound(err)
	}
	if ident != nil {
		st.Identity = *ident
	}
	if segID != nil {
		st.Seg = &PTTSegment{ID: *segID, ClientSeq: *segSeq, GrantedAt: segGranted, LeaseExpiresAt: segLease,
			EndedAt: segEnded, EndReason: segReason}
	}
	return &st, nil
}

// Supersede ends an open segment and marks it revoked in one statement (the
// following grant keeps permission continuous; a failed grant revokes).
func (r *PTTRepo) Supersede(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE ptt_events e SET ended_at = c.t, end_reason = 'SUPERSEDED', revoked_at = c.t
		FROM (SELECT clock_timestamp() AS t) c WHERE e.id = $1 AND e.ended_at IS NULL`, id)
	return err
}

// PTTStopState is a PTT stop's state, read and locked in ONE round trip.
type PTTStopState struct {
	TalkRoom      *string
	ParticipantID *uuid.UUID
	Identity      string
	Seg           *PTTSegment
	MaxSeq        int64
}

// StopState locks the caller's open session (FOR NO KEY UPDATE, conflicting
// with a concurrent start's FOR SHARE) and returns its sequence state.
// ErrNotFound if the meeting is not in the tenant.
func (r *PTTRepo) StopState(ctx context.Context, adminID, meetingID, userID uuid.UUID, seq int64) (*PTTStopState, error) {
	var st PTTStopState
	var talk *string
	if err := r.db.QueryRow(ctx, `SELECT livekit_talk_room_name FROM meetings WHERE id = $1 AND admin_id = $2`,
		meetingID, adminID).Scan(&talk); err != nil {
		return nil, notFound(err)
	}
	st.TalkRoom = talk
	var pid uuid.UUID
	var ident string
	var segID *uuid.UUID
	var segSeq *int64
	var segGranted, segLease, segEnded *time.Time
	var segReason *string
	err := r.db.QueryRow(ctx, `
		SELECT p.id, p.livekit_identity, s.id, s.client_seq, s.granted_at, s.lease_expires_at, s.ended_at, s.end_reason,
		       COALESCE((SELECT max(client_seq) FROM ptt_events WHERE participant_id = p.id), -1)
		  FROM meeting_participants p
		  LEFT JOIN ptt_events s ON s.participant_id = p.id AND s.client_seq = $3
		 WHERE p.meeting_id = $1 AND p.user_id = $2 AND p.left_at IS NULL
		   FOR NO KEY UPDATE OF p`, meetingID, userID, seq).
		Scan(&pid, &ident, &segID, &segSeq, &segGranted, &segLease, &segEnded, &segReason, &st.MaxSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return &st, nil // no open session
	}
	if err != nil {
		return nil, err
	}
	st.ParticipantID, st.Identity = &pid, ident
	if segID != nil {
		st.Seg = &PTTSegment{ID: *segID, ClientSeq: *segSeq, GrantedAt: segGranted, LeaseExpiresAt: segLease,
			EndedAt: segEnded, EndReason: segReason}
	}
	return &st, nil
}
