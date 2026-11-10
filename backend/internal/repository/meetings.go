package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Meeting is a meetings row plus its retention days (policy version at start).
type Meeting struct {
	ID              uuid.UUID
	AdminID         uuid.UUID
	Status          string
	ListenRoom      string
	TalkRoom        string
	MaxParticipants int
	GlobalMute      bool
	StartedAt       time.Time
	EndedAt         *time.Time
	EndReason       *string
	RoomsClosedAt   *time.Time
	RetentionDays   int
}

// Participant is an open participant session with user details.
type Participant struct {
	ID           uuid.UUID
	MeetingID    uuid.UUID
	AdminID      uuid.UUID
	UserID       uuid.UUID
	PublicUserID string
	DisplayName  string
	Identity     string
	JoinedAt     time.Time
	Muted        bool
}

// MeetingRepo persists meetings and participant sessions.
type MeetingRepo struct{ db DBTX }

const meetingCols = `m.id, m.admin_id, m.status, m.livekit_room_name, m.livekit_talk_room_name, m.max_participants,
	m.global_mute, m.started_at, m.ended_at, m.end_reason, m.livekit_rooms_closed_at, p.retention_days`

const meetingFrom = ` FROM meetings m JOIN recording_retention_policies p ON p.id = m.retention_policy_id`

func scanMeeting(row pgx.Row) (*Meeting, error) {
	var m Meeting
	err := row.Scan(&m.ID, &m.AdminID, &m.Status, &m.ListenRoom, &m.TalkRoom, &m.MaxParticipants, &m.GlobalMute,
		&m.StartedAt, &m.EndedAt, &m.EndReason, &m.RoomsClosedAt, &m.RetentionDays)
	if err != nil {
		return nil, notFound(err)
	}
	return &m, nil
}

func scanMeetings(rows pgx.Rows) ([]*Meeting, error) {
	defer rows.Close()
	var out []*Meeting
	for rows.Next() {
		m, err := scanMeeting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Insert creates a LIVE meeting. The retention gate trigger validates the
// policy (ADR-0001 §7); the unique index enforces one active meeting per Admin.
func (r *MeetingRepo) Insert(ctx context.Context, id, adminID, policyID uuid.UUID, listen, talk string, max int) error {
	_, err := r.db.Exec(ctx, `INSERT INTO meetings (id, admin_id, retention_policy_id, livekit_room_name, livekit_talk_room_name, max_participants)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, adminID, policyID, listen, talk, max)
	return err
}

// Get returns a meeting; adminID scopes it to a tenant (nil = platform scope).
func (r *MeetingRepo) Get(ctx context.Context, adminID *uuid.UUID, id uuid.UUID) (*Meeting, error) {
	return scanMeeting(r.db.QueryRow(ctx, `SELECT `+meetingCols+meetingFrom+
		` WHERE m.id = $1 AND ($2::uuid IS NULL OR m.admin_id = $2)`, id, adminID))
}

// ForUpdate locks a meeting row (Host controls, end).
func (r *MeetingRepo) ForUpdate(ctx context.Context, adminID, id uuid.UUID) (*Meeting, error) {
	return scanMeeting(r.db.QueryRow(ctx, `SELECT `+meetingCols+meetingFrom+
		` WHERE m.id = $1 AND m.admin_id = $2 FOR UPDATE OF m`, id, adminID))
}

// ForShare reads a meeting with a share lock: it blocks End (FOR UPDATE) until
// the caller commits, so a session admitted under it is always closed by a
// later End rather than surviving it.
func (r *MeetingRepo) ForShare(ctx context.Context, adminID, id uuid.UUID) (*Meeting, error) {
	return scanMeeting(r.db.QueryRow(ctx, `SELECT `+meetingCols+meetingFrom+
		` WHERE m.id = $1 AND m.admin_id = $2 FOR SHARE OF m`, id, adminID))
}

// Active returns the Admin's LIVE/ENDING meeting.
func (r *MeetingRepo) Active(ctx context.Context, adminID uuid.UUID) (*Meeting, error) {
	return scanMeeting(r.db.QueryRow(ctx, `SELECT `+meetingCols+meetingFrom+
		` WHERE m.admin_id = $1 AND m.status IN ('LIVE','ENDING')`, adminID))
}

// List returns meetings newest first.
func (r *MeetingRepo) List(ctx context.Context, adminID *uuid.UUID, from, to *time.Time, pg Page) ([]*Meeting, int, error) {
	pg = pg.Normalize()
	where := ` WHERE ($1::uuid IS NULL OR m.admin_id = $1) AND ($2::timestamptz IS NULL OR m.started_at >= $2)
		AND ($3::timestamptz IS NULL OR m.started_at < $3)`
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*)`+meetingFrom+where, adminID, from, to).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `SELECT `+meetingCols+meetingFrom+where+` ORDER BY m.started_at DESC LIMIT $4 OFFSET $5`,
		adminID, from, to, pg.Size, (pg.Number-1)*pg.Size)
	if err != nil {
		return nil, 0, err
	}
	ms, err := scanMeetings(rows)
	return ms, total, err
}

// Live returns every LIVE meeting (workers, guard).
func (r *MeetingRepo) Live(ctx context.Context) ([]*Meeting, error) {
	rows, err := r.db.Query(ctx, `SELECT `+meetingCols+meetingFrom+` WHERE m.status = 'LIVE'`)
	if err != nil {
		return nil, err
	}
	return scanMeetings(rows)
}

// EndedWithOpenRooms returns ENDED meetings whose rooms are not confirmed closed.
func (r *MeetingRepo) EndedWithOpenRooms(ctx context.Context, limit int) ([]*Meeting, error) {
	rows, err := r.db.Query(ctx, `SELECT `+meetingCols+meetingFrom+
		` WHERE m.status = 'ENDED' AND m.livekit_rooms_closed_at IS NULL ORDER BY m.ended_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return scanMeetings(rows)
}

// End marks the meeting ENDED and closes every open participant session. The
// database triggers close open PTT leases (MEETING_ENDED) in the same transaction.
func (r *MeetingRepo) End(ctx context.Context, id uuid.UUID, reason string) error {
	if _, err := r.db.Exec(ctx, `UPDATE meeting_participants SET left_at = now(), leave_reason = 'MEETING_ENDED'
		WHERE meeting_id = $1 AND left_at IS NULL`, id); err != nil {
		return err
	}
	return execOne(ctx, r.db, `UPDATE meetings SET status = 'ENDED', ending_at = COALESCE(ending_at, now()),
		ended_at = now(), end_reason = $2 WHERE id = $1 AND status IN ('LIVE','ENDING')`, id, reason)
}

// MarkRoomsClosed records that both LiveKit rooms are gone.
func (r *MeetingRepo) MarkRoomsClosed(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE meetings SET livekit_rooms_closed_at = now() WHERE id = $1 AND livekit_rooms_closed_at IS NULL`, id)
	return err
}

// SetGlobalMute changes the global mute flag (trigger closes open leases on mute).
func (r *MeetingRepo) SetGlobalMute(ctx context.Context, id uuid.UUID, on bool) error {
	return execOne(ctx, r.db, `UPDATE meetings SET global_mute = $2 WHERE id = $1 AND status = 'LIVE'`, id, on)
}

// LockAdmission serialises joins of one meeting (capacity check). Separate from
// the row locks PTT uses, so joins never wait for in-flight grants.
func (r *MeetingRepo) LockAdmission(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('admission:' || $1::text, 0))`, id)
	return err
}

// CountOpen counts open participant sessions.
func (r *MeetingRepo) CountOpen(ctx context.Context, meetingID uuid.UUID) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT count(*) FROM meeting_participants WHERE meeting_id = $1 AND left_at IS NULL`, meetingID).Scan(&n)
	return n, err
}

const participantCols = `mp.id, mp.meeting_id, mp.admin_id, mp.user_id, u.public_user_id, u.display_name, mp.livekit_identity,
	mp.joined_at, EXISTS (SELECT 1 FROM meeting_user_mutes mu WHERE mu.meeting_id = mp.meeting_id AND mu.user_id = mp.user_id)`

const participantFrom = ` FROM meeting_participants mp JOIN users u ON u.id = mp.user_id`

func scanParticipant(row pgx.Row) (*Participant, error) {
	var p Participant
	var name *string
	err := row.Scan(&p.ID, &p.MeetingID, &p.AdminID, &p.UserID, &p.PublicUserID, &name, &p.Identity, &p.JoinedAt, &p.Muted)
	if err != nil {
		return nil, notFound(err)
	}
	if name != nil {
		p.DisplayName = *name
	}
	return &p, nil
}

// OpenSession returns the User's open session in the meeting.
func (r *MeetingRepo) OpenSession(ctx context.Context, meetingID, userID uuid.UUID) (*Participant, error) {
	return scanParticipant(r.db.QueryRow(ctx, `SELECT `+participantCols+participantFrom+
		` WHERE mp.meeting_id = $1 AND mp.user_id = $2 AND mp.left_at IS NULL`, meetingID, userID))
}

// SessionByIdentity returns an open session by LiveKit identity.
func (r *MeetingRepo) SessionByIdentity(ctx context.Context, identity string) (*Participant, error) {
	return scanParticipant(r.db.QueryRow(ctx, `SELECT `+participantCols+participantFrom+
		` WHERE mp.livekit_identity = $1 AND mp.left_at IS NULL`, identity))
}

// InsertSession opens a participant session (one open per User, DB-enforced).
func (r *MeetingRepo) InsertSession(ctx context.Context, id, adminID, meetingID, userID uuid.UUID, identity string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO meeting_participants (id, admin_id, meeting_id, user_id, livekit_identity)
		VALUES ($1, $2, $3, $4, $5)`, id, adminID, meetingID, userID, identity)
	return err
}

// CloseSession ends an open session (triggers close its open lease).
func (r *MeetingRepo) CloseSession(ctx context.Context, id uuid.UUID, reason string) (bool, error) {
	tag, err := r.db.Exec(ctx, `UPDATE meeting_participants SET left_at = now(), leave_reason = $2
		WHERE id = $1 AND left_at IS NULL`, id, reason)
	return tag.RowsAffected() == 1, err
}

// CloseUserSessions ends every open session of a User (deactivation).
func (r *MeetingRepo) CloseUserSessions(ctx context.Context, userID uuid.UUID, reason string) ([]Participant, error) {
	rows, err := r.db.Query(ctx, `UPDATE meeting_participants mp SET left_at = now(), leave_reason = $2
		WHERE mp.user_id = $1 AND mp.left_at IS NULL RETURNING mp.id, mp.meeting_id, mp.livekit_identity`, userID, reason)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Participant
	for rows.Next() {
		var p Participant
		if err := rows.Scan(&p.ID, &p.MeetingID, &p.Identity); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// OpenParticipants lists open sessions of a meeting.
func (r *MeetingRepo) OpenParticipants(ctx context.Context, meetingID uuid.UUID) ([]*Participant, error) {
	rows, err := r.db.Query(ctx, `SELECT `+participantCols+participantFrom+
		` WHERE mp.meeting_id = $1 AND mp.left_at IS NULL ORDER BY mp.joined_at`, meetingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Participant
	for rows.Next() {
		p, err := scanParticipant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Mute records the Host's individual mute (idempotent). The trigger closes the
// User's open lease (HOST_MUTED). Returns false if already muted.
func (r *MeetingRepo) Mute(ctx context.Context, adminID, meetingID, userID, actor uuid.UUID) (bool, error) {
	tag, err := r.db.Exec(ctx, `INSERT INTO meeting_user_mutes (meeting_id, user_id, admin_id, muted_by_admin_id)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, meetingID, userID, adminID, actor)
	return tag.RowsAffected() == 1, err
}

// IsMuted reports whether the Host has individually muted the User in the meeting.
func (r *MeetingRepo) IsMuted(ctx context.Context, meetingID, userID uuid.UUID) (bool, error) {
	var muted bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meeting_user_mutes WHERE meeting_id = $1 AND user_id = $2)`,
		meetingID, userID).Scan(&muted)
	return muted, err
}

// Unmute removes an individual mute. Returns false if not muted.
func (r *MeetingRepo) Unmute(ctx context.Context, meetingID, userID uuid.UUID) (bool, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM meeting_user_mutes WHERE meeting_id = $1 AND user_id = $2`, meetingID, userID)
	return tag.RowsAffected() == 1, err
}

// MuteEvent appends to participant_mute_events (userID nil = global).
func (r *MeetingRepo) MuteEvent(ctx context.Context, adminID, meetingID uuid.UUID, userID *uuid.UUID, action string, actor uuid.UUID) error {
	scope := "INDIVIDUAL"
	if userID == nil {
		scope = "GLOBAL"
	}
	_, err := r.db.Exec(ctx, `INSERT INTO participant_mute_events (admin_id, meeting_id, user_id, scope, action, actor_admin_id)
		VALUES ($1, $2, $3, $4, $5, $6)`, adminID, meetingID, userID, scope, action, actor)
	return err
}
