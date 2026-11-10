package repository

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
)

// Session is a refresh-token session.
type Session struct {
	ID           uuid.UUID
	SubjectType  string // ADMIN | USER
	AdminID      *uuid.UUID
	UserID       *uuid.UUID
	FamilyID     uuid.UUID
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	RevokeReason *string
}

// SessionRepo persists refresh-token sessions (token hashes only).
type SessionRepo struct{ db DBTX }

// NewSession holds fields for a new session.
type NewSession struct {
	SubjectType string
	AdminID     *uuid.UUID
	UserID      *uuid.UUID
	FamilyID    uuid.UUID
	TokenHash   []byte
	ExpiresAt   time.Time
	UserAgent   string
	IP          *netip.Addr
}

// Create inserts a session and returns its ID.
func (r *SessionRepo) Create(ctx context.Context, n NewSession) (uuid.UUID, error) {
	var id uuid.UUID
	ua := truncate(n.UserAgent, 512)
	err := r.db.QueryRow(ctx, `
		INSERT INTO sessions (subject_type, admin_id, user_id, family_id, token_hash, expires_at, user_agent, ip_address)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8) RETURNING id`,
		n.SubjectType, n.AdminID, n.UserID, n.FamilyID, n.TokenHash, n.ExpiresAt, ua, n.IP).Scan(&id)
	return id, err
}

// LockByTokenHash returns the session for a presented refresh token, locked.
func (r *SessionRepo) LockByTokenHash(ctx context.Context, hash []byte) (Session, error) {
	var s Session
	err := r.db.QueryRow(ctx, `
		SELECT id, subject_type, admin_id, user_id, family_id, expires_at, revoked_at, revoke_reason
		  FROM sessions WHERE token_hash = $1 FOR UPDATE`, hash).
		Scan(&s.ID, &s.SubjectType, &s.AdminID, &s.UserID, &s.FamilyID, &s.ExpiresAt, &s.RevokedAt, &s.RevokeReason)
	return s, notFound(err)
}

// MarkRotated revokes a session as ROTATED, linking its replacement.
func (r *SessionRepo) MarkRotated(ctx context.Context, id, replacedBy uuid.UUID) error {
	return execOne(ctx, r.db, `
		UPDATE sessions SET revoked_at = now(), revoke_reason = 'ROTATED', replaced_by_id = $2, last_used_at = now()
		 WHERE id = $1 AND revoked_at IS NULL`, id, replacedBy)
}

// Revoke revokes one session if still active. Returns whether it was active.
func (r *SessionRepo) Revoke(ctx context.Context, id uuid.UUID, reason string) (bool, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE sessions SET revoked_at = now(), revoke_reason = $2 WHERE id = $1 AND revoked_at IS NULL`, id, reason)
	return tag.RowsAffected() == 1, err
}

// RevokeFamily revokes all active sessions in a rotation family.
func (r *SessionRepo) RevokeFamily(ctx context.Context, family uuid.UUID, reason string) ([]uuid.UUID, error) {
	return r.revokeWhere(ctx, `family_id = $1`, family, reason)
}

// RevokeAllForAdmin revokes all active sessions of an admin.
func (r *SessionRepo) RevokeAllForAdmin(ctx context.Context, adminID uuid.UUID, reason string) ([]uuid.UUID, error) {
	return r.revokeWhere(ctx, `admin_id = $1`, adminID, reason)
}

// RevokeAllForUser revokes all active sessions of a user.
func (r *SessionRepo) RevokeAllForUser(ctx context.Context, userID uuid.UUID, reason string) ([]uuid.UUID, error) {
	return r.revokeWhere(ctx, `user_id = $1`, userID, reason)
}

// RevokeOthersForSubject revokes all active sessions of a subject except keep.
func (r *SessionRepo) RevokeOthers(ctx context.Context, subjectType string, subject, keep uuid.UUID, reason string) ([]uuid.UUID, error) {
	col := "admin_id"
	if subjectType == "USER" {
		col = "user_id"
	}
	rows, err := r.db.Query(ctx, `
		UPDATE sessions SET revoked_at = now(), revoke_reason = $3
		 WHERE `+col+` = $1 AND id <> $2 AND revoked_at IS NULL RETURNING id`, subject, keep, reason)
	if err != nil {
		return nil, err
	}
	return collectIDs(rows)
}

func (r *SessionRepo) revokeWhere(ctx context.Context, where string, arg any, reason string) ([]uuid.UUID, error) {
	rows, err := r.db.Query(ctx, `
		UPDATE sessions SET revoked_at = now(), revoke_reason = $2
		 WHERE `+where+` AND revoked_at IS NULL RETURNING id`, arg, reason)
	if err != nil {
		return nil, err
	}
	return collectIDs(rows)
}

type idRows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close()
}

func collectIDs(rows idRows) ([]uuid.UUID, error) {
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
