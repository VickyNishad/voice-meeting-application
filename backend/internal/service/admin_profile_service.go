package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/phone"
	"voicemeetingplatform/backend/internal/repository"
)

// Admin profile rules (ADR-0004):
//   - Self-service (Admin and Super Admin, own account only): display name,
//     mobile number (optional), organization name (optional), email (verified).
//   - Super Admin manages usernames and account status of Admins.
//   - Nobody changes their own role or status through the profile.

// AdminProfileInput is a self-service patch. For optional fields, a non-nil
// empty string removes the value.
type AdminProfileInput struct {
	DisplayName      *string
	MobileNumber     *string
	OrganizationName *string
}

// UpdateOwnProfile updates the calling Admin's own profile.
func (s *AdminService) UpdateOwnProfile(ctx context.Context, p auth.Principal, in AdminProfileInput) (account.Admin, error) {
	if p.Kind != auth.KindAdmin {
		return account.Admin{}, errForbidden
	}
	var (
		v     validator
		patch repository.AdminProfilePatch
	)
	if in.DisplayName == nil && in.MobileNumber == nil && in.OrganizationName == nil {
		v.add("body", "at least one field must be provided")
	}
	if in.DisplayName != nil {
		patch.DisplayName = ptr(v.displayName("displayName", *in.DisplayName))
	}
	if in.MobileNumber != nil {
		if strings.TrimSpace(*in.MobileNumber) == "" {
			patch.ClearMobile = true
		} else if e164, err := phone.NormalizeIndianMobile(*in.MobileNumber); err != nil {
			v.add("mobileNumber", err.Error())
		} else {
			patch.MobileNumber = &e164
		}
	}
	if in.OrganizationName != nil {
		org := strings.TrimSpace(*in.OrganizationName)
		switch n := len([]rune(org)); {
		case n == 0:
			patch.ClearOrganization = true
		case n > 200:
			v.add("organizationName", "must be at most 200 characters")
		default:
			patch.OrganizationName = &org
		}
	}
	if err := v.err(); err != nil {
		return account.Admin{}, err
	}
	var out account.Admin
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		a, err := r.Admins.UpdateProfile(ctx, p.ID, patch)
		if err != nil {
			return mapNotFound(err)
		}
		out = a
		var fields []string
		if in.DisplayName != nil {
			fields = append(fields, "displayName")
		}
		if in.MobileNumber != nil {
			fields = append(fields, "mobileNumber")
		}
		if in.OrganizationName != nil {
			fields = append(fields, "organizationName")
		}
		at, aid := actorOf(p)
		return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: tenantOfAdmin(a),
			Action: audit.AdminProfileUpdate, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"fields": fields}})
	})
	return out, err
}

// RequestEmailChange starts a verified email change for the calling Admin.
// The current password is required (re-authentication). The new address only
// takes effect after its single-use link is confirmed; the current address is
// informed of the request.
// Super Admin only: regular Admins have no email address.
func (s *AdminService) RequestEmailChange(ctx context.Context, p auth.Principal, newEmail, currentPassword string) (time.Time, error) {
	if p.Kind != auth.KindAdmin || p.Role != auth.RoleSuperAdmin {
		return time.Time{}, errForbidden
	}
	var v validator
	email := v.email("newEmail", newEmail)
	if err := v.err(); err != nil {
		return time.Time{}, err
	}
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return time.Time{}, err
	}
	expires := time.Now().Add(s.d.Settings.EmailChangeTTL)
	var a account.Admin
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		var err error
		if a, err = r.Admins.LockByID(ctx, p.ID); err != nil {
			return mapNotFound(err)
		}
		if a.PasswordHash == nil || !s.d.Hasher.Verify(currentPassword, *a.PasswordHash) {
			return apperror.Validation(apperror.FieldError{Field: "currentPassword", Message: "is incorrect"})
		}
		if strings.EqualFold(a.Email, email) {
			return apperror.Validation(apperror.FieldError{Field: "newEmail", Message: "is already your email address"})
		}
		if _, err := r.Admins.GetByEmail(ctx, email); err == nil {
			return apperror.Validation(apperror.FieldError{Field: "newEmail", Message: "is already registered"})
		} else if !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		if err := r.Credentials.CancelOpenEmailChanges(ctx, a.ID); err != nil {
			return err
		}
		if err := r.Credentials.CreateEmailChange(ctx, a.ID, email, hash, expires); err != nil {
			return err
		}
		at, aid := actorOf(p)
		return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: tenantOfAdmin(a),
			Action: audit.AdminEmailChangeRequest, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return time.Time{}, err
	}
	link := strings.TrimRight(s.d.Settings.AdminDashboardURL, "/") + "/verify-email#token=" + raw
	if err := s.d.Mailer.Send(ctx, mailer.Message{To: email, Subject: "Confirm your new VoiceMeeting email address",
		Body: "Confirm that this address should be used for your VoiceMeeting admin account (\"" + a.Username + "\").\n\n" +
			"Open this link (valid for " + s.d.Settings.EmailChangeTTL.String() + ", single use):\n" + link +
			"\n\nIf you did not request this, ignore this email."}); err != nil {
		s.d.Log.ErrorContext(ctx, "email verification send failed", slog.Any("error", err))
		return time.Time{}, apperror.Wrap(err, apperror.CodeUnavailable,
			"The verification email could not be sent. Please try again later.")
	}
	if err := s.d.Mailer.Send(ctx, mailer.Message{To: a.Email, Subject: "Email change requested for your VoiceMeeting account",
		Body: "A change of the email address for your VoiceMeeting admin account was requested.\n" +
			"It will take effect only after the new address is confirmed. If this was not you, " +
			"change your password and contact your platform administrator."}); err != nil {
		s.d.Log.ErrorContext(ctx, "email change notice to current address failed", slog.Any("error", err))
	}
	return expires, nil
}

// ConfirmEmailChange applies a pending email change using its single-use token.
func (s *AdminService) ConfirmEmailChange(ctx context.Context, token string) error {
	invalid := apperror.New(apperror.CodeNotFound, "This verification link is invalid or has expired")
	var oldEmail, newEmail string
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		ch, err := r.Credentials.LockOpenEmailChange(ctx, auth.HashOpaqueToken(token))
		if errors.Is(err, repository.ErrNotFound) {
			return invalid
		}
		if err != nil {
			return err
		}
		if time.Now().After(ch.ExpiresAt) {
			return invalid
		}
		a, err := r.Admins.LockByID(ctx, ch.AdminID)
		if err != nil {
			return err
		}
		if a.Status == account.AdminDeactivated {
			return invalid
		}
		oldEmail = a.Email
		updated, err := r.Admins.SetEmail(ctx, a.ID, ch.NewEmail)
		if repository.ConstraintViolated(err, "admins_email_key") {
			return apperror.New(apperror.CodeConflict, "This email address has been registered by another account")
		}
		if err != nil {
			return err
		}
		newEmail = updated.Email
		if err := r.Credentials.ConfirmEmailChange(ctx, ch.ID); err != nil {
			return err
		}
		// Old reset links were sent to the old address; invalidate them.
		if err := r.Credentials.InvalidateEmailResets(ctx, a.ID); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: adminActorType(a), ActorID: &a.ID, TenantID: tenantOfAdmin(a),
			Action: audit.AdminEmailChangeConfirm, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return err
	}
	if err := s.d.Mailer.Send(ctx, mailer.Message{To: oldEmail, Subject: "Your VoiceMeeting email address was changed",
		Body: "The email address of your VoiceMeeting admin account was changed to " + newEmail + ".\n" +
			"If this was not you, contact your platform administrator immediately."}); err != nil {
		s.d.Log.ErrorContext(ctx, "email changed notice failed", slog.Any("error", err))
	}
	return nil
}

// PendingEmailChange returns the caller's open email change, if any.
func (s *AdminService) PendingEmailChange(ctx context.Context, p auth.Principal) (*repository.EmailChange, error) {
	if p.Kind != auth.KindAdmin {
		return nil, nil
	}
	ch, err := s.d.Store.R().Credentials.PendingEmailChange(ctx, p.ID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ch, nil
}
