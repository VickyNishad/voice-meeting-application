package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/phone"
	"voicemeetingplatform/backend/internal/repository"
)

// UserService manages User accounts.
//
// Authorization summary (see docs/architecture/03-auth-and-authorization.md):
// create / update profile / ensure link → owning ADMIN only;
// read / deactivate / reactivate / reset password → owning ADMIN or SUPER_ADMIN;
// permanent deletion → SUPER_ADMIN only.
type UserService struct{ d *Deps }

// CreateUserInput creates a User.
type CreateUserInput struct {
	MobileNumber      string
	DisplayName       string
	Email             *string
	TemporaryPassword string
}

// UserWithLink is a User plus its permanent access link URL.
type UserWithLink struct {
	User      account.User
	AccessURL string
}

func mapUserConflict(err error) error {
	if repository.ConstraintViolated(err, "users_admin_mobile_key") {
		return apperror.Validation(apperror.FieldError{Field: "mobileNumber",
			Message: "is already registered to another of your Users"})
	}
	return err
}

// AccessURL builds the permanent access link URL. It contains only the link
// code — never credentials or LiveKit tokens.
func (s *UserService) AccessURL(code string) string {
	return strings.TrimRight(s.d.Settings.PublicBaseURL, "/") + "/link/" + code
}

// Create creates an ACTIVE User owned by the calling Admin, with a permanent
// access link, in one transaction.
func (s *UserService) Create(ctx context.Context, p auth.Principal, in CreateUserInput) (UserWithLink, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin); err != nil {
		return UserWithLink{}, err
	}
	var v validator
	e164, perr := phone.NormalizeIndianMobile(in.MobileNumber)
	if perr != nil {
		v.add("mobileNumber", perr.Error())
	}
	name := v.displayName("displayName", in.DisplayName)
	var email *string
	if in.Email != nil && strings.TrimSpace(*in.Email) != "" {
		email = ptr(v.email("email", *in.Email))
	}
	v.password("temporaryPassword", in.TemporaryPassword)
	if err := v.err(); err != nil {
		return UserWithLink{}, err
	}
	hash, err := s.d.Hasher.Hash(in.TemporaryPassword)
	if err != nil {
		return UserWithLink{}, err
	}
	code, err := auth.NewLinkCode()
	if err != nil {
		return UserWithLink{}, err
	}
	var out UserWithLink
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		u, err := r.Users.Create(ctx, repository.NewUser{AdminID: p.ID, MobileNumber: e164, DisplayName: name,
			Email: email, PasswordHash: hash, CreatedBy: p.ID})
		if err != nil {
			return mapUserConflict(err)
		}
		if _, err := r.AccessLinks.Create(ctx, p.ID, u.ID, code); err != nil {
			return err
		}
		out = UserWithLink{User: u, AccessURL: s.AccessURL(code)}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &p.ID,
			Action: audit.UserCreate, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"publicUserId": u.PublicUserID}})
	})
	return out, err
}

// List lists Users within the caller's scope (optionally narrowed by a Super
// Admin to one tenant). DELETED Users are only listed on explicit request by a
// Super Admin.
func (s *UserService) List(ctx context.Context, p auth.Principal, tenant *uuid.UUID, f repository.UserFilter, pg repository.Page) ([]account.User, int, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin, auth.RoleSuperAdmin); err != nil {
		return nil, 0, err
	}
	scope, err := authorization.ForPrincipal(p).Narrow(tenant)
	if err != nil {
		return nil, 0, err
	}
	if f.Status != nil && *f.Status == account.UserDeleted && !p.IsSuperAdmin() {
		return nil, 0, errForbidden
	}
	f.Query = escapeLike(strings.TrimSpace(f.Query))
	return s.d.Store.R().Users.List(ctx, scope, f, pg)
}

// Get returns a User within scope. Admins never see DELETED Users.
func (s *UserService) Get(ctx context.Context, p auth.Principal, id uuid.UUID) (account.User, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin, auth.RoleSuperAdmin); err != nil {
		return account.User{}, err
	}
	u, err := s.d.Store.R().Users.Get(ctx, authorization.ForPrincipal(p), id)
	if err != nil {
		return account.User{}, mapNotFound(err)
	}
	if u.Status == account.UserDeleted && !p.IsSuperAdmin() {
		return account.User{}, errNotFound
	}
	return u, nil
}

// UpdateUserInput is a profile patch. Email: nil = unchanged, "" = remove.
type UpdateUserInput struct {
	DisplayName  *string
	MobileNumber *string
	Email        *string
}

// Update changes a User's profile. Only the owning Admin may do this
// (ADR-0002 §3).
func (s *UserService) Update(ctx context.Context, p auth.Principal, id uuid.UUID, in UpdateUserInput) (account.User, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin); err != nil {
		return account.User{}, err
	}
	var (
		v     validator
		patch repository.UserPatch
	)
	if in.DisplayName != nil {
		patch.DisplayName = ptr(v.displayName("displayName", *in.DisplayName))
	}
	if in.MobileNumber != nil {
		e164, perr := phone.NormalizeIndianMobile(*in.MobileNumber)
		if perr != nil {
			v.add("mobileNumber", perr.Error())
		}
		patch.MobileNumber = &e164
	}
	if in.Email != nil {
		if strings.TrimSpace(*in.Email) == "" {
			patch.ClearEmail = true
		} else {
			patch.Email = ptr(v.email("email", *in.Email))
		}
	}
	if in.DisplayName == nil && in.MobileNumber == nil && in.Email == nil {
		v.add("body", "at least one field must be provided")
	}
	if err := v.err(); err != nil {
		return account.User{}, err
	}
	var out account.User
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		u, err := r.Users.Update(ctx, authorization.ForPrincipal(p), id, patch)
		if err != nil {
			return mapUserConflict(mapNotFound(err))
		}
		out = u
		var changed []string
		if in.DisplayName != nil {
			changed = append(changed, "displayName")
		}
		if in.MobileNumber != nil {
			changed = append(changed, "mobileNumber")
		}
		if in.Email != nil {
			changed = append(changed, "email")
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &u.AdminID,
			Action: audit.UserUpdate, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"fields": changed}})
	})
	return out, err
}

// SetActive deactivates or reactivates a User. Deactivation revokes sessions;
// reactivation restores the same User ID, password and access link.
func (s *UserService) SetActive(ctx context.Context, p auth.Principal, id uuid.UUID, active bool) (account.User, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin, auth.RoleSuperAdmin); err != nil {
		return account.User{}, err
	}
	var (
		out     account.User
		revoked []uuid.UUID
		closed  []repository.Participant
	)
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		u, err := s.lockVisible(ctx, r, p, id)
		if err != nil {
			return err
		}
		action, target, notifType, title, body := audit.UserReactivate, account.UserActive, "ACCOUNT_REACTIVATED",
			"Account reactivated", "Your account has been reactivated. You can sign in again."
		if !active {
			action, target, notifType, title, body = audit.UserDeactivate, account.UserDeactivated, "ACCOUNT_DEACTIVATED",
				"Account deactivated", "Your account has been deactivated by your administrator."
			if u.Status != account.UserActive {
				return apperror.New(apperror.CodeConflict, "Only an active User can be deactivated")
			}
		} else if u.Status != account.UserDeactivated {
			return apperror.New(apperror.CodeConflict, "Only a deactivated User can be reactivated")
		}
		if out, err = r.Users.SetStatus(ctx, u.ID, target, p.ID); err != nil {
			return err
		}
		if !active {
			if revoked, err = r.Sessions.RevokeAllForUser(ctx, u.ID, "ACCOUNT_DEACTIVATED"); err != nil {
				return err
			}
			// Close meeting sessions in the same transaction (triggers close open PTT leases).
			if closed, err = r.Meetings.CloseUserSessions(ctx, u.ID, "ACCOUNT_DEACTIVATED"); err != nil {
				return err
			}
		}
		// In-app notification; push delivery is added with the notification pipeline (Phase 5/6).
		if err := r.UserData.InsertUserNotification(ctx, u.AdminID, u.ID, notifType, title, body); err != nil {
			return err
		}
		at, aid := actorOf(p)
		return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: &u.AdminID,
			Action: action, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err == nil {
		s.d.revokeTokens(ctx, revoked)
		s.d.sessionsClosed(ctx, closed)
	}
	return out, err
}

// ResetPassword issues a one-time temporary password for a User.
func (s *UserService) ResetPassword(ctx context.Context, p auth.Principal, id uuid.UUID) (string, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin, auth.RoleSuperAdmin); err != nil {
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
		u, err := s.lockVisible(ctx, r, p, id)
		if err != nil {
			return err
		}
		if err := r.Users.SetPassword(ctx, u.ID, hash, true); err != nil {
			return err
		}
		if err := r.Credentials.RecordUserReset(ctx, u.AdminID, u.ID, p.ID); err != nil {
			return err
		}
		if revoked, err = r.Sessions.RevokeAllForUser(ctx, u.ID, "PASSWORD_RESET"); err != nil {
			return err
		}
		at, aid := actorOf(p)
		return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: &u.AdminID,
			Action: audit.UserPasswordReset, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return "", err
	}
	s.d.revokeTokens(ctx, revoked)
	return tmp, nil
}

// DeletionResult summarises a permanent deletion.
type DeletionResult struct {
	PTTRecordingsDeleted       int64
	StorageObjectsPendingRetry int
}

// PermanentlyDelete anonymises a User (ADR-0002 §4): credentials, access link,
// sessions, push devices, in-app notifications and personal data are removed;
// the User ID is retained (never reused) with the placeholder "Deleted User";
// the User's individual PTT recordings are deleted. Complete meeting
// recordings are NOT modified — they contain multiple participants' voices and
// are governed by a separate compliance-aware process. Removing database PII
// does not anonymise any audio.
func (s *UserService) PermanentlyDelete(ctx context.Context, p auth.Principal, id uuid.UUID, confirmPublicID, reason string) (DeletionResult, error) {
	if err := authorization.RequireRole(p, auth.RoleSuperAdmin); err != nil {
		return DeletionResult{}, err
	}
	var v validator
	why := v.reason("reason", reason, true)
	if err := v.err(); err != nil {
		return DeletionResult{}, err
	}
	var (
		res     DeletionResult
		revoked []uuid.UUID
		pending []repository.PendingObject
		closed  []repository.Participant
	)
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		u, err := r.Users.Lock(ctx, authorization.ForPrincipal(p), id)
		if err != nil {
			return mapNotFound(err)
		}
		if u.Status == account.UserDeleted {
			return apperror.New(apperror.CodeConflict, "This User has already been deleted")
		}
		if normalizeSignInID(confirmPublicID) != u.PublicUserID {
			return apperror.Validation(apperror.FieldError{Field: "confirmPublicUserId", Message: "does not match the User being deleted"})
		}
		if _, err := r.Users.Anonymize(ctx, u.ID, p.ID); err != nil {
			return err
		}
		if revoked, err = r.Sessions.RevokeAllForUser(ctx, u.ID, "ACCOUNT_DELETED"); err != nil {
			return err
		}
		if closed, err = r.Meetings.CloseUserSessions(ctx, u.ID, "ACCOUNT_DEACTIVATED"); err != nil {
			return err
		}
		linkRevoked, err := r.AccessLinks.DeleteByUser(ctx, u.ID)
		if err != nil {
			return err
		}
		devices, err := r.UserData.DeleteDevices(ctx, u.ID)
		if err != nil {
			return err
		}
		notifs, err := r.UserData.DeleteNotifications(ctx, u.ID)
		if err != nil {
			return err
		}
		if res.PTTRecordingsDeleted, pending, err = r.UserData.MarkUserPTTRecordingsDeleted(ctx, u.ID, p.ID); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorSuperAdmin, ActorID: &p.ID, TenantID: &u.AdminID,
			Action: audit.UserPermanentDelete, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{
				"publicUserId":           u.PublicUserID,
				"reason":                 *why,
				"sessionsRevoked":        len(revoked),
				"accessLinkRevoked":      linkRevoked,
				"devicesRemoved":         devices,
				"notificationsRemoved":   notifs,
				"pttRecordingsDeleted":   res.PTTRecordingsDeleted,
				"completeRecordingsNote": "complete meeting recordings unchanged; separate compliance process",
			}})
	})
	if err != nil {
		return DeletionResult{}, err
	}
	s.d.revokeTokens(ctx, revoked)
	s.d.sessionsClosed(ctx, closed)
	res.StorageObjectsPendingRetry = s.d.purgeObjects(ctx, pending)
	return res, nil
}

// purgeObjects removes storage objects of already-DELETED recordings. Failures
// are audited and left for the retry worker (status=DELETED,
// storage_deleted_at IS NULL). Returns the number still pending.
func (d *Deps) purgeObjects(ctx context.Context, objs []repository.PendingObject) int {
	pending := 0
	for _, o := range objs {
		if err := d.Objects.Delete(ctx, o.StorageKey); err != nil {
			pending++
			d.Log.ErrorContext(ctx, "recording object deletion failed; will retry",
				slog.String("recording_id", o.RecordingID.String()), slog.Any("error", err))
			d.recordOutsideTx(ctx, audit.Event{ActorType: audit.ActorSystem, Action: audit.RecordingStorageDeleteError,
				TargetType: "recording", TargetID: o.RecordingID.String(), Outcome: audit.Failure})
			continue
		}
		if err := d.Store.R().UserData.MarkStorageDeleted(ctx, o.RecordingID); err != nil {
			pending++
			d.Log.ErrorContext(ctx, "marking recording storage deleted failed", slog.Any("error", err))
		}
	}
	return pending
}

// AccessLink returns a User's permanent access link.
func (s *UserService) AccessLink(ctx context.Context, p auth.Principal, id uuid.UUID) (repository.AccessLink, string, error) {
	u, err := s.Get(ctx, p, id)
	if err != nil {
		return repository.AccessLink{}, "", err
	}
	l, err := s.d.Store.R().AccessLinks.GetByUser(ctx, u.ID)
	if err != nil {
		return repository.AccessLink{}, "", mapNotFound(err)
	}
	return l, s.AccessURL(l.Code), nil
}

// EnsureAccessLink creates the permanent access link if missing (owning Admin only).
func (s *UserService) EnsureAccessLink(ctx context.Context, p auth.Principal, id uuid.UUID) (repository.AccessLink, string, error) {
	if err := authorization.RequireRole(p, auth.RoleAdmin); err != nil {
		return repository.AccessLink{}, "", err
	}
	var out repository.AccessLink
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		u, err := r.Users.Lock(ctx, authorization.ForPrincipal(p), id)
		if err != nil {
			return mapNotFound(err)
		}
		if u.Status == account.UserDeleted {
			return errNotFound
		}
		out, err = r.AccessLinks.GetByUser(ctx, u.ID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		code, err := auth.NewLinkCode()
		if err != nil {
			return err
		}
		if out, err = r.AccessLinks.Create(ctx, u.AdminID, u.ID, code); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAdmin, ActorID: &p.ID, TenantID: &u.AdminID,
			Action: audit.UserAccessLinkCreate, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return repository.AccessLink{}, "", err
	}
	return out, s.AccessURL(out.Code), nil
}

// lockVisible locks a non-deleted User within the caller's scope.
func (s *UserService) lockVisible(ctx context.Context, r *repository.Repos, p auth.Principal, id uuid.UUID) (account.User, error) {
	u, err := r.Users.Lock(ctx, authorization.ForPrincipal(p), id)
	if err != nil {
		return account.User{}, mapNotFound(err)
	}
	if u.Status == account.UserDeleted {
		return account.User{}, errNotFound
	}
	return u, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
