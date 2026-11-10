package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"voicemeetingplatform/backend/internal/domain/account"
)

// AdminRepo persists admins.
type AdminRepo struct{ db DBTX }

// Admins have no email (NULL); it is read as "".
const adminColumns = `id, role, username::text, display_name, coalesce(email::text, ''), mobile_number, organization_name,
	password_hash, status, must_change_password, last_login_at, created_by_admin_id, created_at, updated_at, public_admin_id`

func scanAdmin(row pgx.Row) (account.Admin, error) {
	var a account.Admin
	err := row.Scan(adminDest(&a)...)
	return a, notFound(err)
}

// NewAdmin holds the fields for creating an admin.
type NewAdmin struct {
	Role               string
	Username           string
	DisplayName        string
	Email              string
	MobileNumber       *string
	OrganizationName   *string
	PasswordHash       *string
	Status             account.AdminStatus
	MustChangePassword bool
	CreatedByAdminID   *uuid.UUID
}

// Create inserts an admin.
func (r *AdminRepo) Create(ctx context.Context, n NewAdmin) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `
		INSERT INTO admins (role, username, display_name, email, mobile_number, organization_name,
		                    password_hash, status, must_change_password, created_by_admin_id)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7, $8, $9, $10)
		RETURNING `+adminColumns,
		n.Role, n.Username, n.DisplayName, n.Email, n.MobileNumber, n.OrganizationName,
		n.PasswordHash, n.Status, n.MustChangePassword, n.CreatedByAdminID))
}

// GetByID returns an admin by ID.
func (r *AdminRepo) GetByID(ctx context.Context, id uuid.UUID) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `SELECT `+adminColumns+` FROM admins WHERE id = $1`, id))
}

// LockByID returns an admin by ID, locking the row for update.
func (r *AdminRepo) LockByID(ctx context.Context, id uuid.UUID) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `SELECT `+adminColumns+` FROM admins WHERE id = $1 FOR UPDATE`, id))
}

// GetByUsername returns an admin by case-insensitive username.
func (r *AdminRepo) GetByUsername(ctx context.Context, username string) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `SELECT `+adminColumns+` FROM admins WHERE username = $1`, username))
}

// GetByPublicAdminID returns a regular Admin by User ID (ADM…).
func (r *AdminRepo) GetByPublicAdminID(ctx context.Context, id string) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `SELECT `+adminColumns+` FROM admins WHERE public_admin_id = $1`, id))
}

// GetByEmail returns an admin by case-insensitive email.
func (r *AdminRepo) GetByEmail(ctx context.Context, email string) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `SELECT `+adminColumns+` FROM admins WHERE email = $1`, email))
}

// SuperAdminExists reports whether any Super Admin account exists.
func (r *AdminRepo) SuperAdminExists(ctx context.Context) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admins WHERE role = 'SUPER_ADMIN')`).Scan(&ok)
	return ok, err
}

// ListTenantAdmins lists role=ADMIN accounts, optionally filtered by status.
func (r *AdminRepo) ListTenantAdmins(ctx context.Context, status *account.AdminStatus, p Page) ([]account.Admin, int, error) {
	p = p.Normalize()
	rows, err := r.db.Query(ctx, `
		SELECT `+adminColumns+`, count(*) OVER ()
		FROM admins
		WHERE role = 'ADMIN' AND ($1::text IS NULL OR status = $1)
		ORDER BY created_at DESC, id
		LIMIT $2 OFFSET $3`, status, p.Size, p.offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []account.Admin
	total := 0
	for rows.Next() {
		var a account.Admin
		if err := rows.Scan(append(adminDest(&a), &total)...); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// SetStatus updates an admin's status (maintaining deactivated_at).
func (r *AdminRepo) SetStatus(ctx context.Context, id uuid.UUID, s account.AdminStatus) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `
		UPDATE admins
		   SET status = $2,
		       deactivated_at = CASE WHEN $2 = 'DEACTIVATED' THEN now() ELSE NULL END
		 WHERE id = $1
		RETURNING `+adminColumns, id, s))
}

// SetPassword stores a new password hash.
func (r *AdminRepo) SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error {
	return execOne(ctx, r.db, `
		UPDATE admins SET password_hash = $2, must_change_password = $3, password_changed_at = now() WHERE id = $1`,
		id, hash, mustChange)
}

// Activate sets the password and activates a pending (invited) admin.
func (r *AdminRepo) ActivateInvited(ctx context.Context, id uuid.UUID, hash string) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `
		UPDATE admins SET password_hash = $2, status = 'ACTIVE', must_change_password = false, password_changed_at = now()
		 WHERE id = $1 AND status = 'PENDING_INVITATION'
		RETURNING `+adminColumns, id, hash))
}

// TouchLogin records a successful login.
func (r *AdminRepo) TouchLogin(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, `UPDATE admins SET last_login_at = now() WHERE id = $1`, id)
}

func execOne(ctx context.Context, db DBTX, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("%w: expected 1 row, affected %d", ErrNotFound, tag.RowsAffected())
	}
	return nil
}

// LockBootstrap takes a transaction-scoped advisory lock serialising
// first-Super-Admin creation.
func (r *AdminRepo) LockBootstrap(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('bootstrap-super-admin', 0))`)
	return err
}

func adminDest(a *account.Admin) []any {
	return []any{&a.ID, &a.Role, &a.Username, &a.DisplayName, &a.Email, &a.MobileNumber, &a.OrganizationName,
		&a.PasswordHash, &a.Status, &a.MustChangePassword, &a.LastLoginAt, &a.CreatedByAdminID, &a.CreatedAt, &a.UpdatedAt, &a.PublicAdminID}
}

// AdminProfilePatch carries self-service profile changes. Clear* removes an
// optional field.
type AdminProfilePatch struct {
	DisplayName       *string
	MobileNumber      *string
	ClearMobile       bool
	OrganizationName  *string
	ClearOrganization bool
}

// UpdateProfile applies a self-service profile patch.
func (r *AdminRepo) UpdateProfile(ctx context.Context, id uuid.UUID, p AdminProfilePatch) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `
		UPDATE admins SET
		    display_name      = COALESCE($2, display_name),
		    mobile_number     = CASE WHEN $4 THEN NULL ELSE COALESCE($3, mobile_number) END,
		    organization_name = CASE WHEN $6 THEN NULL ELSE COALESCE($5, organization_name) END
		 WHERE id = $1
		RETURNING `+adminColumns, id, p.DisplayName, p.MobileNumber, p.ClearMobile, p.OrganizationName, p.ClearOrganization))
}

// SetUsername changes an admin's username (Super Admin action).
func (r *AdminRepo) SetUsername(ctx context.Context, id uuid.UUID, username string) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `UPDATE admins SET username = $2 WHERE id = $1 RETURNING `+adminColumns, id, username))
}

// SetEmail changes an admin's email (after verification).
func (r *AdminRepo) SetEmail(ctx context.Context, id uuid.UUID, email string) (account.Admin, error) {
	return scanAdmin(r.db.QueryRow(ctx, `UPDATE admins SET email = $2 WHERE id = $1 RETURNING `+adminColumns, id, email))
}
