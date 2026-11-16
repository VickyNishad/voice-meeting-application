package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NewRecording is a recording row created by the recording pipeline. Retention
// policy and expiry are derived by the database from the meeting.
type NewRecording struct {
	ID         uuid.UUID
	AdminID    uuid.UUID
	MeetingID  uuid.UUID
	Type       string     // COMPLETE | PTT
	UserID     *uuid.UUID // PTT only
	PTTEventID *uuid.UUID // PTT only
	StartedAt  *time.Time
	EndedAt    *time.Time
}

// CreateProcessing inserts a PROCESSING recording. It returns false (and no
// error) when the recording already exists: one COMPLETE per meeting and one
// recording per PTT segment are enforced by unique indexes, so concurrent or
// repeated attempts create exactly one row.
func (r *RecordingRepo) CreateProcessing(ctx context.Context, n NewRecording) (bool, error) {
	var conflict string
	if n.Type == "COMPLETE" {
		conflict = `ON CONFLICT (meeting_id) WHERE type = 'COMPLETE' DO NOTHING`
	} else {
		conflict = `ON CONFLICT (ptt_event_id) WHERE type = 'PTT' DO NOTHING`
	}
	tag, err := r.db.Exec(ctx, `INSERT INTO recordings
		(id, admin_id, meeting_id, type, user_id, ptt_event_id, status, started_at, ended_at, expires_at, retention_policy_id, retention_days)
		SELECT $1, $2, $3, $4, $5, $6, 'PROCESSING', $7, $8, now() + interval '1 day', m.retention_policy_id, 1
		  FROM meetings m WHERE m.id = $3 AND m.admin_id = $2
		`+conflict, n.ID, n.AdminID, n.MeetingID, n.Type, n.UserID, n.PTTEventID, n.StartedAt, n.EndedAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RecordingResult is the outcome of producing a recording file.
type RecordingResult struct {
	Status        string // COMPLETED | FAILED
	StorageKey    *string
	ContentType   *string
	DurationMs    *int64
	SizeBytes     *int64
	EndedAt       *time.Time
	FailureReason *string
}

// Finish moves a PROCESSING recording to its final status. Recordings that
// were deleted meanwhile are left untouched.
func (r *RecordingRepo) Finish(ctx context.Context, id uuid.UUID, res RecordingResult) error {
	_, err := r.db.Exec(ctx, `UPDATE recordings
		SET status = $2, storage_key = $3, content_type = $4, duration_ms = $5, size_bytes = $6,
		    ended_at = COALESCE($7, ended_at), failure_reason = $8
		WHERE id = $1 AND status = 'PROCESSING'`,
		id, res.Status, res.StorageKey, res.ContentType, res.DurationMs, res.SizeBytes, res.EndedAt, res.FailureReason)
	return err
}

// ProcessingComplete returns the PROCESSING complete recording of a meeting.
func (r *RecordingRepo) ProcessingComplete(ctx context.Context, meetingID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.db.QueryRow(ctx, `SELECT id FROM recordings
		WHERE meeting_id = $1 AND type = 'COMPLETE' AND status = 'PROCESSING'`, meetingID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return id, err
}

// RecordablePTTSegment is an ended, granted PTT lease and the LiveKit identity of the
// participant session that spoke in it.
type RecordablePTTSegment struct {
	EventID   uuid.UUID
	AdminID   uuid.UUID
	MeetingID uuid.UUID
	UserID    uuid.UUID
	Identity  string
	GrantedAt time.Time
	EndedAt   time.Time
}

// UnrecordedPTTSegments lists granted PTT segments of a meeting that ended in
// [endedAfter, endedBefore] and have no recording yet, oldest first. Segments
// that ended before the recorder joined are never recorded (no audio exists).
func (r *RecordingRepo) UnrecordedPTTSegments(ctx context.Context, meetingID uuid.UUID, endedAfter, endedBefore time.Time) ([]RecordablePTTSegment, error) {
	rows, err := r.db.Query(ctx, `SELECT e.id, e.admin_id, e.meeting_id, e.user_id, mp.livekit_identity, e.granted_at, e.ended_at
		FROM ptt_events e
		JOIN meeting_participants mp ON mp.id = e.participant_id
		WHERE e.meeting_id = $1 AND e.granted_at IS NOT NULL AND e.ended_at IS NOT NULL AND e.ended_at <= $2 AND e.ended_at >= $3
		  AND NOT EXISTS (SELECT 1 FROM recordings r WHERE r.ptt_event_id = e.id)
		ORDER BY e.ended_at`, meetingID, endedBefore, endedAfter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecordablePTTSegment
	for rows.Next() {
		var s RecordablePTTSegment
		if err := rows.Scan(&s.EventID, &s.AdminID, &s.MeetingID, &s.UserID, &s.Identity, &s.GrantedAt, &s.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// FailStaleProcessing marks recordings stuck in PROCESSING (e.g. the process
// stopped while producing them) as FAILED so they never stay pending forever.
// Complete recordings of meetings that are still LIVE are left alone.
func (r *RecordingRepo) FailStaleProcessing(ctx context.Context, olderThan time.Time, reason string) (int64, error) {
	tag, err := r.db.Exec(ctx, `UPDATE recordings rec SET status = 'FAILED', failure_reason = $2
		FROM meetings m
		WHERE rec.meeting_id = m.id AND rec.status = 'PROCESSING' AND rec.updated_at < $1
		  AND NOT (rec.type = 'COMPLETE' AND m.status = 'LIVE')`, olderThan, reason)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
