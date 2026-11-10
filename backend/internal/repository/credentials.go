package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// AccessLinkRepo persists permanent User access links.
type AccessLinkRepo struct{ db DBTX }

// AccessLink is a permanent link record.
type AccessLink struct {
	AdminID   uuid.UUID
	UserID    uuid.UUID
	Code      string
	CreatedAt time.Time
}

// Create inserts the link for a user.
func (r *AccessLinkRepo) Create(ctx context.Context, adminID, userID uuid.UUID, code string) (AccessLink, error) {
	l := AccessLink{AdminID: adminID, UserID: userID, Code: code}
	err := r.db.QueryRow(ctx, `
		INSERT INTO user_access_links (admin_id, user_id, link_code) VALUES ($1, $2, $3) RETURNING created_at`,
		adminID, userID, code).Scan(&l.CreatedAt)
	return l, err
}

// GetByUser returns the link of a user.
func (r *AccessLinkRepo) GetByUser(ctx context.Context, userID uuid.UUID) (AccessLink, error) {
	var l AccessLink
	err := r.db.QueryRow(ctx, `SELECT admin_id, user_id, link_code, created_at FROM user_access_links WHERE user_id = $1`,
		userID).Scan(&l.AdminID, &l.UserID, &l.Code, &l.CreatedAt)
	return l, notFound(err)
}

// GetByCode resolves a link code.
func (r *AccessLinkRepo) GetByCode(ctx context.Context, code string) (AccessLink, error) {
	var l AccessLink
	err := r.db.QueryRow(ctx, `SELECT admin_id, user_id, link_code, created_at FROM user_access_links WHERE link_code = $1`,
		code).Scan(&l.AdminID, &l.UserID, &l.Code, &l.CreatedAt)
	return l, notFound(err)
}

// DeleteByUser revokes a user's link. Returns whether a link existed.
func (r *AccessLinkRepo) DeleteByUser(ctx context.Context, userID uuid.UUID) (bool, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM user_access_links WHERE user_id = $1`, userID)
	return tag.RowsAffected() > 0, err
}

// CredentialRepo persists invitations and password-reset records.
type CredentialRepo struct{ db DBTX }

// Invitation is an Admin invitation.
type Invitation struct {
	ID        uuid.UUID
	AdminID   uuid.UUID
	ExpiresAt time.Time
}

// CreateInvitation stores an invitation token hash.
func (r *CredentialRepo) CreateInvitation(ctx context.Context, adminID, createdBy uuid.UUID, hash []byte, expires time.Time) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO admin_invitations (admin_id, token_hash, created_by_admin_id, expires_at) VALUES ($1, $2, $3, $4)`,
		adminID, hash, createdBy, expires)
	return err
}

// LockOpenInvitation returns an unaccepted, unrevoked invitation by token hash.
func (r *CredentialRepo) LockOpenInvitation(ctx context.Context, hash []byte) (Invitation, error) {
	var inv Invitation
	err := r.db.QueryRow(ctx, `
		SELECT id, admin_id, expires_at FROM admin_invitations
		 WHERE token_hash = $1 AND accepted_at IS NULL AND revoked_at IS NULL FOR UPDATE`, hash).
		Scan(&inv.ID, &inv.AdminID, &inv.ExpiresAt)
	return inv, notFound(err)
}

// AcceptInvitation marks an invitation accepted.
func (r *CredentialRepo) AcceptInvitation(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, `UPDATE admin_invitations SET accepted_at = now() WHERE id = $1 AND accepted_at IS NULL`, id)
}

// CreateEmailReset stores a single-use email reset token hash.
func (r *CredentialRepo) CreateEmailReset(ctx context.Context, adminID uuid.UUID, hash []byte, expires time.Time) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO admin_password_resets (admin_id, method, token_hash, expires_at) VALUES ($1, 'EMAIL_LINK', $2, $3)`,
		adminID, hash, expires)
	return err
}

// EmailReset is a pending email reset.
type EmailReset struct {
	ID        uuid.UUID
	AdminID   uuid.UUID
	ExpiresAt time.Time
}

// LockUnusedEmailReset returns an unused email reset by token hash.
func (r *CredentialRepo) LockUnusedEmailReset(ctx context.Context, hash []byte) (EmailReset, error) {
	var e EmailReset
	err := r.db.QueryRow(ctx, `
		SELECT id, admin_id, expires_at FROM admin_password_resets
		 WHERE token_hash = $1 AND method = 'EMAIL_LINK' AND used_at IS NULL FOR UPDATE`, hash).
		Scan(&e.ID, &e.AdminID, &e.ExpiresAt)
	return e, notFound(err)
}

// MarkResetUsed marks a reset record used.
func (r *CredentialRepo) MarkResetUsed(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, `UPDATE admin_password_resets SET used_at = now() WHERE id = $1 AND used_at IS NULL`, id)
}

// InvalidateEmailResets marks all unused email resets of an admin as used
// (after a successful reset, older links must stop working).
func (r *CredentialRepo) InvalidateEmailResets(ctx context.Context, adminID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE admin_password_resets SET used_at = now()
		 WHERE admin_id = $1 AND method = 'EMAIL_LINK' AND used_at IS NULL`, adminID)
	return err
}

// RecordSuperAdminReset records a Super Admin-initiated admin reset.
func (r *CredentialRepo) RecordSuperAdminReset(ctx context.Context, adminID, superAdminID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO admin_password_resets (admin_id, method, initiated_by_admin_id, used_at)
		VALUES ($1, 'SUPER_ADMIN_RESET', $2, now())`, adminID, superAdminID)
	return err
}

// RecordUserReset records an Admin-initiated user password reset.
func (r *CredentialRepo) RecordUserReset(ctx context.Context, adminID, userID, initiatedBy uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO user_password_resets (admin_id, user_id, initiated_by_admin_id) VALUES ($1, $2, $3)`,
		adminID, userID, initiatedBy)
	return err
}

// RevokeOpenInvitations revokes all open invitations of an admin.
func (r *CredentialRepo) RevokeOpenInvitations(ctx context.Context, adminID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE admin_invitations SET revoked_at = now()
		 WHERE admin_id = $1 AND accepted_at IS NULL AND revoked_at IS NULL`, adminID)
	return err
}

// EmailChange is a pending, verifiable email change.
type EmailChange struct {
	ID        uuid.UUID
	AdminID   uuid.UUID
	NewEmail  string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// CancelOpenEmailChanges cancels any open email change for an admin.
func (r *CredentialRepo) CancelOpenEmailChanges(ctx context.Context, adminID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE admin_email_changes SET cancelled_at = now()
		 WHERE admin_id = $1 AND confirmed_at IS NULL AND cancelled_at IS NULL`, adminID)
	return err
}

// CreateEmailChange stores a pending email change (token hash only).
func (r *CredentialRepo) CreateEmailChange(ctx context.Context, adminID uuid.UUID, newEmail string, hash []byte, expires time.Time) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO admin_email_changes (admin_id, new_email, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		adminID, newEmail, hash, expires)
	return err
}

// LockOpenEmailChange returns an open email change by token hash, locked.
func (r *CredentialRepo) LockOpenEmailChange(ctx context.Context, hash []byte) (EmailChange, error) {
	var e EmailChange
	err := r.db.QueryRow(ctx, `
		SELECT id, admin_id, new_email::text, expires_at, created_at FROM admin_email_changes
		 WHERE token_hash = $1 AND confirmed_at IS NULL AND cancelled_at IS NULL FOR UPDATE`, hash).
		Scan(&e.ID, &e.AdminID, &e.NewEmail, &e.ExpiresAt, &e.CreatedAt)
	return e, notFound(err)
}

// ConfirmEmailChange marks a change confirmed.
func (r *CredentialRepo) ConfirmEmailChange(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, `UPDATE admin_email_changes SET confirmed_at = now() WHERE id = $1 AND confirmed_at IS NULL`, id)
}

// PendingEmailChange returns the open, unexpired change of an admin, if any.
func (r *CredentialRepo) PendingEmailChange(ctx context.Context, adminID uuid.UUID) (EmailChange, error) {
	var e EmailChange
	err := r.db.QueryRow(ctx, `
		SELECT id, admin_id, new_email::text, expires_at, created_at FROM admin_email_changes
		 WHERE admin_id = $1 AND confirmed_at IS NULL AND cancelled_at IS NULL AND expires_at > now()`, adminID).
		Scan(&e.ID, &e.AdminID, &e.NewEmail, &e.ExpiresAt, &e.CreatedAt)
	return e, notFound(err)
}
