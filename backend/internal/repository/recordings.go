package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Recording is a recordings row with the display metadata the Admin library
// needs. DELETED rows are never returned by the read methods.
type Recording struct {
	ID         uuid.UUID
	AdminID    uuid.UUID
	MeetingID  uuid.UUID
	Type       string // COMPLETE | PTT
	Status     string // PENDING | PROCESSING | COMPLETED | FAILED
	UserID     *uuid.UUID
	PTTEventID *uuid.UUID // PTT segment ID
	// PTT only: the User's current display name and public User ID.
	UserDisplayName *string
	PublicUserID    *string
	StorageKey      *string
	ContentType     *string
	DurationMs      *int64
	SizeBytes       *int64
	StartedAt       *time.Time
	EndedAt         *time.Time
	CreatedAt       time.Time
	ExpiresAt       time.Time
	// COMPLETE only: distinct Users who joined the meeting.
	ParticipantCount *int
	// FAILED only: why the recording could not be produced (user-facing text).
	FailureReason *string
	// For readable identifiers: when the meeting started and the owning Admin's
	// sign-in User ID (ADM…).
	MeetingStartedAt *time.Time
	PublicAdminID    *string
}

// RecordingFilter narrows List. Tenant/User restrictions are set by the
// service from the principal, never from request input alone.
type RecordingFilter struct {
	AdminID   *uuid.UUID // nil = platform scope (Super Admin only)
	UserID    *uuid.UUID
	Type      *string
	MeetingID *uuid.UUID
	Status    *string
	From      *time.Time
	To        *time.Time
	Query     string
	Sort      string // key of RecordingSorts
}

// RecordingSorts maps API sort values to ORDER BY clauses (whitelist; values
// are never interpolated from input).
var RecordingSorts = map[string]string{
	"newest":   "COALESCE(r.started_at, r.created_at) DESC",
	"oldest":   "COALESCE(r.started_at, r.created_at) ASC",
	"longest":  "r.duration_ms DESC NULLS LAST, COALESCE(r.started_at, r.created_at) DESC",
	"shortest": "r.duration_ms ASC NULLS LAST, COALESCE(r.started_at, r.created_at) DESC",
}

// RecordingRepo reads and deletes recording metadata.
type RecordingRepo struct{ db DBTX }

const recordingCols = `r.id, r.admin_id, r.meeting_id, r.type, r.status, r.user_id, r.ptt_event_id,
	u.display_name, u.public_user_id, r.storage_key, r.content_type, r.duration_ms, r.size_bytes,
	r.started_at, r.ended_at, r.created_at, r.expires_at,
	CASE WHEN r.type = 'COMPLETE' THEN
		(SELECT count(DISTINCT mp.user_id)::int FROM meeting_participants mp WHERE mp.meeting_id = r.meeting_id)
	END, r.failure_reason,
	(SELECT m.started_at FROM meetings m WHERE m.id = r.meeting_id),
	(SELECT a.public_admin_id FROM admins a WHERE a.id = r.admin_id)`

const recordingFrom = ` FROM recordings r LEFT JOIN users u ON u.id = r.user_id AND u.admin_id = r.admin_id`

func scanRecording(row pgx.Row) (*Recording, error) {
	var x Recording
	err := row.Scan(&x.ID, &x.AdminID, &x.MeetingID, &x.Type, &x.Status, &x.UserID, &x.PTTEventID,
		&x.UserDisplayName, &x.PublicUserID, &x.StorageKey, &x.ContentType, &x.DurationMs, &x.SizeBytes,
		&x.StartedAt, &x.EndedAt, &x.CreatedAt, &x.ExpiresAt, &x.ParticipantCount, &x.FailureReason,
		&x.MeetingStartedAt, &x.PublicAdminID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// likePattern escapes LIKE wildcards in user input.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// List returns one page of non-deleted recordings matching f, plus the total.
func (r *RecordingRepo) List(ctx context.Context, f RecordingFilter, pg Page) ([]*Recording, int, error) {
	pg = pg.Normalize()
	order, ok := RecordingSorts[f.Sort]
	if !ok {
		order = RecordingSorts["newest"]
	}
	q := ""
	if f.Query != "" {
		q = likePattern(f.Query)
	}
	where := ` WHERE r.status <> 'DELETED'
		AND ($1::uuid IS NULL OR r.admin_id = $1)
		AND ($2::uuid IS NULL OR r.user_id = $2)
		AND ($3::text IS NULL OR r.type = $3)
		AND ($4::uuid IS NULL OR r.meeting_id = $4)
		AND ($5::text IS NULL OR r.status = $5)
		AND ($6::timestamptz IS NULL OR COALESCE(r.started_at, r.created_at) >= $6)
		AND ($7::timestamptz IS NULL OR COALESCE(r.started_at, r.created_at) < $7)
		AND ($8::text = '' OR r.meeting_id::text ILIKE $8 OR r.id::text ILIKE $8 OR r.ptt_event_id::text ILIKE $8
			OR u.display_name ILIKE $8 OR u.public_user_id ILIKE $8)`
	args := []any{f.AdminID, f.UserID, f.Type, f.MeetingID, f.Status, f.From, f.To, q}
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*)`+recordingFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `SELECT `+recordingCols+recordingFrom+where+
		` ORDER BY `+order+`, r.id LIMIT $9 OFFSET $10`, append(args, pg.Size, (pg.Number-1)*pg.Size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Recording
	for rows.Next() {
		x, err := scanRecording(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// Get returns a non-deleted recording in scope (adminID nil = platform).
func (r *RecordingRepo) Get(ctx context.Context, adminID *uuid.UUID, id uuid.UUID) (*Recording, error) {
	return scanRecording(r.db.QueryRow(ctx, `SELECT `+recordingCols+recordingFrom+
		` WHERE r.id = $1 AND r.status <> 'DELETED' AND ($2::uuid IS NULL OR r.admin_id = $2)`, id, adminID))
}

// Lock locks a non-deleted recording in scope for deletion.
func (r *RecordingRepo) Lock(ctx context.Context, adminID *uuid.UUID, id uuid.UUID) (*Recording, error) {
	return scanRecording(r.db.QueryRow(ctx, `SELECT `+recordingCols+recordingFrom+
		` WHERE r.id = $1 AND r.status <> 'DELETED' AND ($2::uuid IS NULL OR r.admin_id = $2) FOR UPDATE OF r`, id, adminID))
}

// MarkDeleted marks a recording DELETED (access stops at commit). The storage
// object is removed afterwards; failures are retried (storage_deleted_at IS NULL).
func (r *RecordingRepo) MarkDeleted(ctx context.Context, id, actor uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE recordings SET status = 'DELETED', deleted_at = now(), deleted_by_admin_id = $2, deletion_reason = 'MANUAL'
		 WHERE id = $1 AND status <> 'DELETED'`, id, actor)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
