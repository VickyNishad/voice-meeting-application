package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AdminNotification is an in-app notification for an Admin.
type AdminNotification struct {
	ID        uuid.UUID
	AdminID   uuid.UUID
	Type      string
	Title     string
	Body      string
	Metadata  map[string]any
	ReadAt    *time.Time
	CreatedAt time.Time
}

// AdminNotificationRepo persists admin notifications.
type AdminNotificationRepo struct{ db DBTX }

// Insert creates a notification.
func (r *AdminNotificationRepo) Insert(ctx context.Context, n AdminNotification) (uuid.UUID, error) {
	b, err := json.Marshal(n.Metadata)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = r.db.QueryRow(ctx, `
		INSERT INTO admin_notifications (admin_id, type, title, body, metadata) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		n.AdminID, n.Type, n.Title, n.Body, b).Scan(&id)
	return id, err
}

// List returns an admin's notifications, newest first, and the unread count.
func (r *AdminNotificationRepo) List(ctx context.Context, adminID uuid.UUID, p Page) ([]AdminNotification, int, int, error) {
	p = p.Normalize()
	var unread int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM admin_notifications WHERE admin_id = $1 AND read_at IS NULL`,
		adminID).Scan(&unread); err != nil {
		return nil, 0, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, admin_id, type, title, body, metadata, read_at, created_at, count(*) OVER ()
		  FROM admin_notifications WHERE admin_id = $1
		 ORDER BY created_at DESC, id LIMIT $2 OFFSET $3`, adminID, p.Size, p.offset())
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	var out []AdminNotification
	total := 0
	for rows.Next() {
		var n AdminNotification
		if err := rows.Scan(&n.ID, &n.AdminID, &n.Type, &n.Title, &n.Body, &n.Metadata, &n.ReadAt, &n.CreatedAt, &total); err != nil {
			return nil, 0, 0, err
		}
		out = append(out, n)
	}
	return out, total, unread, rows.Err()
}

// SetRead marks a notification read or unread, scoped to its admin.
func (r *AdminNotificationRepo) SetRead(ctx context.Context, adminID, id uuid.UUID, read bool) error {
	return execOne(ctx, r.db, `
		UPDATE admin_notifications SET read_at = CASE WHEN $3 THEN COALESCE(read_at, now()) ELSE NULL END
		 WHERE id = $1 AND admin_id = $2`, id, adminID, read)
}

// UserDataRepo covers User-owned data touched by account lifecycle operations
// (in-app notifications, push devices, PTT recordings).
type UserDataRepo struct{ db DBTX }

// InsertUserNotification creates an in-app notification for a user.
func (r *UserDataRepo) InsertUserNotification(ctx context.Context, adminID, userID uuid.UUID, typ, title, body string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO notifications (admin_id, user_id, type, title, body) VALUES ($1, $2, $3, $4, $5)`,
		adminID, userID, typ, title, body)
	return err
}

// DeleteNotifications removes all in-app notifications of a user.
func (r *UserDataRepo) DeleteNotifications(ctx context.Context, userID uuid.UUID) (int64, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM notifications WHERE user_id = $1`, userID)
	return tag.RowsAffected(), err
}

// DeleteDevices removes all push registrations of a user.
func (r *UserDataRepo) DeleteDevices(ctx context.Context, userID uuid.UUID) (int64, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM device_tokens WHERE user_id = $1`, userID)
	return tag.RowsAffected(), err
}

// PendingObject is a recording whose storage object must be removed.
type PendingObject struct {
	RecordingID uuid.UUID
	StorageKey  string
}

// MarkUserPTTRecordingsDeleted marks every non-deleted PTT recording of a user
// DELETED (access stops at commit) and returns all of that user's deleted PTT
// recordings whose storage objects still need removal.
func (r *UserDataRepo) MarkUserPTTRecordingsDeleted(ctx context.Context, userID, actor uuid.UUID) (int64, []PendingObject, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE recordings
		   SET status = 'DELETED', deleted_at = now(), deleted_by_admin_id = $2, deletion_reason = 'USER_DELETION'
		 WHERE user_id = $1 AND type = 'PTT' AND status <> 'DELETED'`, userID, actor)
	if err != nil {
		return 0, nil, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, storage_key FROM recordings
		 WHERE user_id = $1 AND type = 'PTT' AND status = 'DELETED'
		   AND storage_key IS NOT NULL AND storage_deleted_at IS NULL`, userID)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []PendingObject
	for rows.Next() {
		var p PendingObject
		if err := rows.Scan(&p.RecordingID, &p.StorageKey); err != nil {
			return 0, nil, err
		}
		out = append(out, p)
	}
	return tag.RowsAffected(), out, rows.Err()
}

// MarkStorageDeleted records that a recording's storage object was removed.
func (r *UserDataRepo) MarkStorageDeleted(ctx context.Context, recordingID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE recordings SET storage_deleted_at = now() WHERE id = $1 AND status = 'DELETED' AND storage_deleted_at IS NULL`,
		recordingID)
	return err
}
