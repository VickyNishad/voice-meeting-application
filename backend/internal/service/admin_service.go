package service

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/repository"
)

// AdminService manages Admin accounts (Super Admin only).
type AdminService struct{ d *Deps }

// CreateAdminInput creates a regular Admin. The User ID (ADM…) is generated;
// Admins have no username to choose and no email (sign-in is User ID + password).
type CreateAdminInput struct {
	DisplayName       string
	TemporaryPassword string
}

func mapAdminConflict(err error) error {
	switch {
	case repository.ConstraintViolated(err, "admins_username_key"):
		return apperror.Validation(apperror.FieldError{Field: "username", Message: "is already taken"})
	case repository.ConstraintViolated(err, "admins_email_key"):
		return apperror.Validation(apperror.FieldError{Field: "email", Message: "is already registered"})
	}
	return err
}

// Create creates an ACTIVE Admin who must change the temporary password at
// first sign-in. The database assigns the User ID.
func (s *AdminService) Create(ctx context.Context, p auth.Principal, in CreateAdminInput) (account.Admin, error) {
	if err := authorization.RequireRole(p, auth.RoleSuperAdmin); err != nil {
		return account.Admin{}, err
	}
	var v validator
	displayName := v.displayName("displayName", in.DisplayName)
	v.password("temporaryPassword", in.TemporaryPassword)
	if err := v.err(); err != nil {
		return account.Admin{}, err
	}
	hash, err := s.d.Hasher.Hash(in.TemporaryPassword)
	if err != nil {
		return account.Admin{}, err
	}
	var out account.Admin
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		a, err := r.Admins.Create(ctx, repository.NewAdmin{Role: string(auth.RoleAdmin),
			DisplayName: displayName, PasswordHash: &hash, Status: account.AdminActive, MustChangePassword: true, CreatedByAdminID: &p.ID})
		if err != nil {
			return mapAdminConflict(err)
		}
		out = a
		return record(ctx, r, audit.Event{ActorType: audit.ActorSuperAdmin, ActorID: &p.ID, TenantID: &a.ID,
			Action: audit.AdminCreate, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"method": "MANUAL"}})
	})
	return out, err
}

// List lists Admin (role ADMIN) accounts.
func (s *AdminService) List(ctx context.Context, p auth.Principal, status *account.AdminStatus, pg repository.Page) ([]account.Admin, int, error) {
	if err := authorization.RequireRole(p, auth.RoleSuperAdmin); err != nil {
		return nil, 0, err
	}
	return s.d.Store.R().Admins.ListTenantAdmins(ctx, status, pg)
}

// Get returns one Admin (role ADMIN) account.
func (s *AdminService) Get(ctx context.Context, p auth.Principal, id uuid.UUID) (account.Admin, error) {
	if err := authorization.RequireRole(p, auth.RoleSuperAdmin); err != nil {
		return account.Admin{}, err
	}
	a, err := s.d.Store.R().Admins.GetByID(ctx, id)
	if err != nil || a.Role != string(auth.RoleAdmin) {
		return account.Admin{}, errNotFound
	}
	return a, nil
}

// SetActive activates or deactivates an Admin. Deactivation revokes sessions.
func (s *AdminService) SetActive(ctx context.Context, p auth.Principal, id uuid.UUID, active bool) (account.Admin, error) {
	if err := authorization.RequireRole(p, auth.RoleSuperAdmin); err != nil {
		return account.Admin{}, err
	}
	var (
		out     account.Admin
		revoked []uuid.UUID
	)
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		a, err := s.lockTenantAdmin(ctx, r, id)
		if err != nil {
			return err
		}
		action := audit.AdminActivate
		target := account.AdminActive
		if !active {
			action, target = audit.AdminDeactivate, account.AdminDeactivated
			if a.Status != account.AdminActive {
				return apperror.New(apperror.CodeConflict, "Only an active Admin can be deactivated")
			}
		} else if a.Status != account.AdminDeactivated {
			return apperror.New(apperror.CodeConflict, "Only a deactivated Admin can be activated")
		}
		if out, err = r.Admins.SetStatus(ctx, a.ID, target); err != nil {
			return err
		}
		if !active {
			if revoked, err = r.Sessions.RevokeAllForAdmin(ctx, a.ID, "ACCOUNT_DEACTIVATED"); err != nil {
				return err
			}
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorSuperAdmin, ActorID: &p.ID, TenantID: &a.ID,
			Action: action, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	if err == nil {
		s.d.revokeTokens(ctx, revoked)
	}
	return out, err
}

// ResetPassword issues a one-time temporary password for an Admin.
func (s *AdminService) ResetPassword(ctx context.Context, p auth.Principal, id uuid.UUID) (string, error) {
	if err := authorization.RequireRole(p, auth.RoleSuperAdmin); err != nil {
		return "", err
	}
	tmp, err := auth.GenerateTemporaryPassword()
	if err != nil {
		return "", err
	}
	hash, err := s.d.Hasher.Hash(tmp)
	if err != nil {
		return "", err
	}
	var revoked []uuid.UUID
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		a, err := s.lockTenantAdmin(ctx, r, id)
		if err != nil {
			return err
		}
		if a.Status == account.AdminPendingInvitation {
			return apperror.New(apperror.CodeConflict, "This Admin has not accepted the invitation yet; resend it instead")
		}
		if err := r.Admins.SetPassword(ctx, a.ID, hash, true); err != nil {
			return err
		}
		if err := r.Credentials.RecordSuperAdminReset(ctx, a.ID, p.ID); err != nil {
			return err
		}
		if err := r.Credentials.InvalidateEmailResets(ctx, a.ID); err != nil {
			return err
		}
		if revoked, err = r.Sessions.RevokeAllForAdmin(ctx, a.ID, "PASSWORD_RESET"); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorSuperAdmin, ActorID: &p.ID, TenantID: &a.ID,
			Action: audit.AdminPasswordResetBySuper, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return "", err
	}
	s.d.revokeTokens(ctx, revoked)
	return tmp, nil
}

// lockTenantAdmin locks a role=ADMIN account (Super Admins are not managed here).
func (s *AdminService) lockTenantAdmin(ctx context.Context, r *repository.Repos, id uuid.UUID) (account.Admin, error) {
	a, err := r.Admins.LockByID(ctx, id)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && a.Role != string(auth.RoleAdmin)) {
		return account.Admin{}, errNotFound
	}
	return a, err
}
