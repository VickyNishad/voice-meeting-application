package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/account"
)

// UserRepo persists users. Every read/write that targets an existing User is
// tenant-scoped: rows outside the scope behave as if they do not exist.
type UserRepo struct{ db DBTX }

const userColumns = `id, admin_id, public_user_id, mobile_number, display_name, email::text, password_hash,
	status, must_change_password, last_login_at, created_at, updated_at`

func scanUser(row pgx.Row) (account.User, error) {
	var u account.User
	var displayName *string
	err := row.Scan(&u.ID, &u.AdminID, &u.PublicUserID, &u.MobileNumber, &displayName, &u.Email, &u.PasswordHash,
		&u.Status, &u.MustChangePassword, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt)
	if displayName != nil {
		u.DisplayName = *displayName
	}
	return u, notFound(err)
}

// NewUser holds fields for creating a User.
type NewUser struct {
	AdminID      uuid.UUID
	MobileNumber string // E.164
	DisplayName  string
	Email        *string
	PasswordHash string
	CreatedBy    uuid.UUID
}

// Create inserts an ACTIVE user that must change its temporary password.
func (r *UserRepo) Create(ctx context.Context, n NewUser) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		INSERT INTO users (admin_id, mobile_number, display_name, email, password_hash, created_by_admin_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING `+userColumns,
		n.AdminID, n.MobileNumber, n.DisplayName, n.Email, n.PasswordHash, n.CreatedBy))
}

// Get returns a user within scope.
func (r *UserRepo) Get(ctx context.Context, s authorization.Scope, id uuid.UUID) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		SELECT `+userColumns+` FROM users WHERE id = $1 AND ($2::uuid IS NULL OR admin_id = $2)`,
		id, s.TenantFilter()))
}

// Lock returns a user within scope and locks the row for update.
func (r *UserRepo) Lock(ctx context.Context, s authorization.Scope, id uuid.UUID) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		SELECT `+userColumns+` FROM users WHERE id = $1 AND ($2::uuid IS NULL OR admin_id = $2) FOR UPDATE`,
		id, s.TenantFilter()))
}

// GetByPublicID resolves a globally unique User ID (login by User ID).
func (r *UserRepo) GetByPublicID(ctx context.Context, publicID string) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE public_user_id = $1`, publicID))
}

// UserFilter narrows List results.
type UserFilter struct {
	Status *account.UserStatus // nil = ACTIVE and DEACTIVATED (never DELETED unless requested)
	Query  string              // matches User ID prefix, mobile substring or display name substring
}

// List returns users within scope.
func (r *UserRepo) List(ctx context.Context, s authorization.Scope, f UserFilter, p Page) ([]account.User, int, error) {
	p = p.Normalize()
	rows, err := r.db.Query(ctx, `
		SELECT `+userColumns+`, count(*) OVER ()
		FROM users
		WHERE ($1::uuid IS NULL OR admin_id = $1)
		  AND (($2::text IS NULL AND status <> 'DELETED') OR status = $2)
		  AND ($3 = '' OR public_user_id ILIKE $3 || '%' OR mobile_number LIKE '%' || $3 || '%'
		       OR display_name ILIKE '%' || $3 || '%')
		ORDER BY created_at DESC, id
		LIMIT $4 OFFSET $5`, s.TenantFilter(), f.Status, f.Query, p.Size, p.offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []account.User
	total := 0
	for rows.Next() {
		var u account.User
		var dn *string
		if err := rows.Scan(&u.ID, &u.AdminID, &u.PublicUserID, &u.MobileNumber, &dn, &u.Email, &u.PasswordHash,
			&u.Status, &u.MustChangePassword, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt, &total); err != nil {
			return nil, 0, err
		}
		if dn != nil {
			u.DisplayName = *dn
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

// UserPatch carries optional profile changes. ClearEmail removes the email.
type UserPatch struct {
	DisplayName  *string
	MobileNumber *string // E.164
	Email        *string
	ClearEmail   bool
}

// Update applies a profile patch to a non-deleted user within scope.
func (r *UserRepo) Update(ctx context.Context, s authorization.Scope, id uuid.UUID, p UserPatch) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		UPDATE users SET
		    display_name  = COALESCE($3, display_name),
		    mobile_number = COALESCE($4, mobile_number),
		    email         = CASE WHEN $6 THEN NULL ELSE COALESCE($5::citext, email) END
		WHERE id = $1 AND ($2::uuid IS NULL OR admin_id = $2) AND status <> 'DELETED'
		RETURNING `+userColumns,
		id, s.TenantFilter(), p.DisplayName, p.MobileNumber, p.Email, p.ClearEmail))
}

// SetStatus switches between ACTIVE and DEACTIVATED.
func (r *UserRepo) SetStatus(ctx context.Context, id uuid.UUID, st account.UserStatus, actor uuid.UUID) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		UPDATE users SET status = $2,
		       deactivated_at          = CASE WHEN $2 = 'DEACTIVATED' THEN now() ELSE NULL END,
		       deactivated_by_admin_id = CASE WHEN $2 = 'DEACTIVATED' THEN $3::uuid ELSE NULL END
		 WHERE id = $1 AND status <> 'DELETED'
		RETURNING `+userColumns, id, st, actor))
}

// SetPassword stores a new password hash for a non-deleted user.
func (r *UserRepo) SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error {
	return execOne(ctx, r.db, `
		UPDATE users SET password_hash = $2, must_change_password = $3, password_changed_at = now()
		 WHERE id = $1 AND status <> 'DELETED'`, id, hash, mustChange)
}

// TouchLogin records a successful login.
func (r *UserRepo) TouchLogin(ctx context.Context, id uuid.UUID) error {
	return execOne(ctx, r.db, `UPDATE users SET last_login_at = now() WHERE id = $1`, id)
}

// Anonymize permanently deletes a user's personal data and credentials while
// keeping the row (and its User ID) so history stays referentially intact.
func (r *UserRepo) Anonymize(ctx context.Context, id uuid.UUID, actor uuid.UUID) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		UPDATE users SET status = 'DELETED', display_name = $3, mobile_number = NULL, email = NULL,
		       password_hash = NULL, must_change_password = false,
		       deactivated_at = NULL, deactivated_by_admin_id = NULL,
		       deleted_at = now(), deleted_by_admin_id = $2
		 WHERE id = $1 AND status <> 'DELETED'
		RETURNING `+userColumns, id, actor, account.DeletedUserDisplayName))
}

// GetForAuthentication loads a user by ID for credential flows where the ID
// comes from a server-side record (a refresh-token session), never from
// client input. Not for tenant-facing reads — use Get with a Scope.
func (r *UserRepo) GetForAuthentication(ctx context.Context, id uuid.UUID) (account.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
}
