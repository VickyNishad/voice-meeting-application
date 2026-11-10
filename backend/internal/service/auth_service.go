package service

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/authorization"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/reqctx"
)

// AuthService implements authentication flows for Admins and Users.
type AuthService struct{ d *Deps }

// TokenPair is returned after successful authentication.
type TokenPair struct {
	AccessToken           string
	AccessTokenExpiresAt  time.Time
	RefreshToken          string
	RefreshTokenExpiresAt time.Time
	MustChangePassword    bool
}

// AdminSession is an authenticated Admin session.
type AdminSession struct {
	TokenPair
	Admin account.Admin
}

// UserSession is an authenticated User session.
type UserSession struct {
	TokenPair
	User account.User
}

// ---- Authenticate (per request) ---------------------------------------------------

// Authenticate verifies an access token and returns the Principal. Revoked
// sessions are rejected immediately via the deny-list; if the deny-list cannot
// be checked the request fails closed.
func (s *AuthService) Authenticate(ctx context.Context, token string) (auth.Principal, error) {
	c, sub, err := s.d.Tokens.ParseAccess(token)
	if err != nil {
		return auth.Principal{}, apperror.New(apperror.CodeUnauthenticated, "Authentication required")
	}
	revoked, err := s.d.Denylist.IsRevoked(ctx, c.SessionID)
	if err != nil {
		return auth.Principal{}, apperror.Wrap(err, apperror.CodeUnavailable, "Service temporarily unavailable. Please try again.")
	}
	if revoked {
		return auth.Principal{}, apperror.New(apperror.CodeUnauthenticated, "Session has ended. Please sign in again.")
	}
	p := auth.Principal{Kind: c.Kind, Role: c.Role, ID: sub, SessionID: c.SessionID, PasswordChangeRequired: c.PasswordChangeRequired}
	switch c.Role {
	case auth.RoleAdmin:
		p.Tenant = sub
	case auth.RoleUser:
		if c.Tenant == uuid.Nil {
			return auth.Principal{}, apperror.New(apperror.CodeUnauthenticated, "Authentication required")
		}
		p.Tenant = c.Tenant
	}
	return p, nil
}

// ---- Admin login -------------------------------------------------------------------

// adminUserIDRe is the format of a regular Admin's sign-in User ID.
var adminUserIDRe = regexp.MustCompile(`^ADM[0-9]{6,}$`)

// normalizeSignInID canonicalises a typed User ID (Admin or User): trimmed,
// upper-case, without hyphens or spaces, so the pre-2026-11-10 form
// "USR-100001" still finds "USR100001".
func normalizeSignInID(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
}

// AdminLogin authenticates with exactly one identifier:
//   - a regular Admin by User ID (ADM…) and password only;
//   - the Super Admin by username and password (unchanged).
//
// Each role is accepted only through its own identifier: an Admin cannot sign in
// with a username, the Super Admin cannot sign in with a User ID, and email or
// mobile number are never looked up.
func (s *AuthService) AdminLogin(ctx context.Context, userID, username, password string) (AdminSession, error) {
	userID = normalizeSignInID(userID)
	username = strings.TrimSpace(username)
	key := username
	if userID != "" {
		key = userID
	}
	if err := s.d.rateLimit(ctx, "login:admin:ip:"+reqctx.From(ctx).IPString(), s.d.Settings.LoginIPLimit); err != nil {
		return AdminSession{}, err
	}
	if err := s.d.rateLimit(ctx, "login:admin:user:"+strings.ToLower(key), s.d.Settings.LoginLimit); err != nil {
		s.d.recordOutsideTx(ctx, audit.Event{ActorType: audit.ActorAnonymous, Action: audit.AdminLogin,
			Outcome: audit.Failure, Metadata: map[string]any{"reason": "rate_limited"}})
		return AdminSession{}, err
	}

	var (
		a   account.Admin
		err error
	)
	switch {
	case userID != "" && adminUserIDRe.MatchString(userID):
		a, err = s.d.Store.R().Admins.GetByPublicAdminID(ctx, userID)
		if err == nil && a.Role != string(auth.RoleAdmin) {
			err = repository.ErrNotFound
		}
	case userID == "" && username != "":
		a, err = s.d.Store.R().Admins.GetByUsername(ctx, username)
		if err == nil && a.Role != string(auth.RoleSuperAdmin) {
			err = repository.ErrNotFound // regular Admins sign in with their User ID only
		}
	default:
		err = repository.ErrNotFound
	}
	if errors.Is(err, repository.ErrNotFound) || (err == nil && a.PasswordHash == nil) {
		s.d.Hasher.VerifyDummy(password)
		s.failLogin(ctx, audit.AdminLogin, "admin", nil, nil, "unknown_account")
		return AdminSession{}, errInvalidCredentials
	}
	if err != nil {
		return AdminSession{}, err
	}
	if !s.d.Hasher.Verify(password, *a.PasswordHash) {
		s.failLogin(ctx, audit.AdminLogin, "admin", &a.ID, tenantOfAdmin(a), "bad_password")
		return AdminSession{}, errInvalidCredentials
	}
	if a.Status != account.AdminActive {
		s.failLogin(ctx, audit.AdminLogin, "admin", &a.ID, tenantOfAdmin(a), "inactive_account")
		return AdminSession{}, errInvalidCredentials
	}

	var out AdminSession
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		tp, err := s.newSession(ctx, r, auth.KindAdmin, auth.Role(a.Role), a.ID, adminTenant(a), a.MustChangePassword, uuid.New())
		if err != nil {
			return err
		}
		if err := r.Admins.TouchLogin(ctx, a.ID); err != nil {
			return err
		}
		out = AdminSession{TokenPair: tp, Admin: a}
		return record(ctx, r, audit.Event{ActorType: adminActorType(a), ActorID: &a.ID, TenantID: tenantOfAdmin(a),
			Action: audit.AdminLogin, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	return out, err
}

// ---- User login ---------------------------------------------------------------------

// UserLoginByID authenticates a User by globally unique User ID.
func (s *AuthService) UserLoginByID(ctx context.Context, publicUserID, password string) (UserSession, error) {
	publicUserID = normalizeSignInID(publicUserID)
	if err := s.userRateLimits(ctx, "id:"+publicUserID); err != nil {
		return UserSession{}, err
	}
	u, err := s.d.Store.R().Users.GetByPublicID(ctx, publicUserID)
	return s.completeUserLogin(ctx, u, err, password)
}

func (s *AuthService) userRateLimits(ctx context.Context, identifier string) error {
	if err := s.d.rateLimit(ctx, "login:user:ip:"+reqctx.From(ctx).IPString(), s.d.Settings.LoginIPLimit); err != nil {
		return err
	}
	if err := s.d.rateLimit(ctx, "login:user:"+identifier, s.d.Settings.LoginLimit); err != nil {
		s.d.recordOutsideTx(ctx, audit.Event{ActorType: audit.ActorAnonymous, Action: audit.UserLogin,
			Outcome: audit.Failure, Metadata: map[string]any{"reason": "rate_limited"}})
		return err
	}
	return nil
}

func (s *AuthService) completeUserLogin(ctx context.Context, u account.User, lookupErr error, password string) (UserSession, error) {
	if errors.Is(lookupErr, repository.ErrNotFound) || (lookupErr == nil && u.PasswordHash == nil) {
		s.d.Hasher.VerifyDummy(password)
		var id *uuid.UUID
		if lookupErr == nil {
			id = &u.ID
		}
		s.failLogin(ctx, audit.UserLogin, "user", id, nil, "unknown_account")
		return UserSession{}, errInvalidCredentials
	}
	if lookupErr != nil {
		return UserSession{}, lookupErr
	}
	if !s.d.Hasher.Verify(password, *u.PasswordHash) {
		s.failLogin(ctx, audit.UserLogin, "user", &u.ID, &u.AdminID, "bad_password")
		return UserSession{}, errInvalidCredentials
	}
	if u.Status != account.UserActive {
		s.failLogin(ctx, audit.UserLogin, "user", &u.ID, &u.AdminID, "inactive_account")
		return UserSession{}, errInvalidCredentials
	}
	var out UserSession
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		tp, err := s.newSession(ctx, r, auth.KindUser, auth.RoleUser, u.ID, u.AdminID, u.MustChangePassword, uuid.New())
		if err != nil {
			return err
		}
		if err := r.Users.TouchLogin(ctx, u.ID); err != nil {
			return err
		}
		out = UserSession{TokenPair: tp, User: u}
		return record(ctx, r, audit.Event{ActorType: audit.ActorUser, ActorID: &u.ID, TenantID: &u.AdminID,
			Action: audit.UserLogin, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	return out, err
}

func (s *AuthService) failLogin(ctx context.Context, action, targetType string, target, tenant *uuid.UUID, reason string) {
	e := audit.Event{ActorType: audit.ActorAnonymous, TenantID: tenant, Action: action, Outcome: audit.Failure,
		Metadata: map[string]any{"reason": reason}}
	if target != nil {
		e.TargetType, e.TargetID = targetType, target.String()
	}
	s.d.recordOutsideTx(ctx, e)
	s.d.Log.WarnContext(ctx, "login failed", slog.String("action", action), slog.String("reason", reason),
		slog.String("ip", reqctx.From(ctx).IPString()))
}

// ---- Sessions ---------------------------------------------------------------------

func (s *AuthService) newSession(ctx context.Context, r *repository.Repos, kind auth.Kind, role auth.Role,
	subject, tenant uuid.UUID, mustChange bool, family uuid.UUID) (TokenPair, error) {
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return TokenPair{}, err
	}
	ttl := s.d.Settings.UserRefreshTTL
	ns := repository.NewSession{SubjectType: string(kind), FamilyID: family, TokenHash: hash,
		UserAgent: reqctx.From(ctx).UserAgent, IP: reqctx.From(ctx).IP}
	if kind == auth.KindAdmin {
		ttl = s.d.Settings.AdminRefreshTTL
		ns.AdminID = &subject
	} else {
		ns.UserID = &subject
	}
	refreshExp := time.Now().Add(ttl)
	ns.ExpiresAt = refreshExp
	sid, err := r.Sessions.Create(ctx, ns)
	if err != nil {
		return TokenPair{}, err
	}
	access, accessExp, err := s.d.Tokens.IssueAccess(subject, auth.AccessClaims{
		Kind: kind, Role: role, Tenant: tenant, SessionID: sid, PasswordChangeRequired: mustChange})
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, AccessTokenExpiresAt: accessExp, RefreshToken: raw,
		RefreshTokenExpiresAt: refreshExp, MustChangePassword: mustChange}, nil
}

// Refresh rotates a refresh token. Presenting an already-rotated token is
// treated as theft: the whole session family is revoked.
func (s *AuthService) Refresh(ctx context.Context, kind auth.Kind, rawRefresh string) (TokenPair, *account.Admin, *account.User, error) {
	var (
		out      TokenPair
		admin    *account.Admin
		user     *account.User
		reuse    bool
		revoked  []uuid.UUID
		rejected bool
	)
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		sess, err := r.Sessions.LockByTokenHash(ctx, auth.HashOpaqueToken(rawRefresh))
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				rejected = true
				return nil
			}
			return err
		}
		if sess.SubjectType != string(kind) {
			rejected = true
			return nil
		}
		if sess.RevokedAt != nil {
			rejected = true
			if sess.RevokeReason != nil && *sess.RevokeReason == "ROTATED" {
				reuse = true
				if revoked, err = r.Sessions.RevokeFamily(ctx, sess.FamilyID, "REUSE_DETECTED"); err != nil {
					return err
				}
				return record(ctx, r, sessionEvent(sess, audit.SessionReuseDetected))
			}
			return nil
		}
		if time.Now().After(sess.ExpiresAt) {
			rejected = true
			return nil
		}

		var (
			role       auth.Role
			subject    uuid.UUID
			tenant     uuid.UUID
			mustChange bool
		)
		if kind == auth.KindAdmin {
			a, err := r.Admins.GetByID(ctx, *sess.AdminID)
			if err != nil {
				return err
			}
			if a.Status != account.AdminActive {
				rejected = true
				_, err := r.Sessions.Revoke(ctx, sess.ID, "ACCOUNT_DEACTIVATED")
				return err
			}
			role, subject, tenant, mustChange, admin = auth.Role(a.Role), a.ID, adminTenant(a), a.MustChangePassword, &a
		} else {
			u, err := r.Users.GetForAuthentication(ctx, *sess.UserID)
			if err != nil {
				return err
			}
			if u.Status != account.UserActive {
				rejected = true
				_, err := r.Sessions.Revoke(ctx, sess.ID, "ACCOUNT_DEACTIVATED")
				return err
			}
			role, subject, tenant, mustChange, user = auth.RoleUser, u.ID, u.AdminID, u.MustChangePassword, &u
		}
		tp, err := s.newSession(ctx, r, kind, role, subject, tenant, mustChange, sess.FamilyID)
		if err != nil {
			return err
		}
		newID, err := sessionIDOf(s.d.Tokens, tp.AccessToken)
		if err != nil {
			return err
		}
		if err := r.Sessions.MarkRotated(ctx, sess.ID, newID); err != nil {
			return err
		}
		revoked = []uuid.UUID{sess.ID}
		out = tp
		return nil
	})
	if err != nil {
		return TokenPair{}, nil, nil, err
	}
	if len(revoked) > 0 {
		s.d.revokeTokens(ctx, revoked)
	}
	if reuse {
		s.d.Log.WarnContext(ctx, "refresh token reuse detected; session family revoked",
			slog.Int("sessions", len(revoked)), slog.String("ip", reqctx.From(ctx).IPString()))
	}
	if rejected {
		return TokenPair{}, nil, nil, apperror.New(apperror.CodeUnauthenticated, "Session has ended. Please sign in again.")
	}
	return out, admin, user, nil
}

func sessionEvent(s repository.Session, action string) audit.Event {
	e := audit.Event{ActorType: audit.ActorAnonymous, Action: action, TargetType: "session",
		TargetID: s.ID.String(), Outcome: audit.Failure}
	if s.UserID != nil {
		e.Metadata = map[string]any{"userId": s.UserID.String()}
	} else if s.AdminID != nil {
		e.Metadata = map[string]any{"adminId": s.AdminID.String()}
	}
	return e
}

func sessionIDOf(t *auth.TokenIssuer, access string) (uuid.UUID, error) {
	c, _, err := t.ParseAccess(access)
	if err != nil {
		return uuid.Nil, err
	}
	return c.SessionID, nil
}

// Logout revokes the caller's current session.
func (s *AuthService) Logout(ctx context.Context, p auth.Principal) error {
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		if _, err := r.Sessions.Revoke(ctx, p.SessionID, "LOGOUT"); err != nil {
			return err
		}
		action := audit.UserLogout
		var tenant *uuid.UUID
		if p.Kind == auth.KindAdmin {
			action = audit.AdminLogout
			if p.IsAdmin() {
				tenant = &p.ID
			}
		} else {
			tenant = &p.Tenant
		}
		at, aid := actorOf(p)
		return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: tenant, Action: action,
			TargetType: "session", TargetID: p.SessionID.String(), Outcome: audit.Success})
	})
	if err == nil {
		s.d.revokeTokens(ctx, []uuid.UUID{p.SessionID})
	}
	return err
}

// ChangePassword changes the caller's password, revokes every existing
// session and returns a fresh session.
func (s *AuthService) ChangePassword(ctx context.Context, p auth.Principal, current, next string) (TokenPair, error) {
	var v validator
	v.password("newPassword", next)
	if current == next {
		v.add("newPassword", "must differ from the current password")
	}
	if err := v.err(); err != nil {
		return TokenPair{}, err
	}
	var (
		out     TokenPair
		revoked []uuid.UUID
	)
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		hash, err := s.d.Hasher.Hash(next)
		if err != nil {
			return err
		}
		at, aid := actorOf(p)
		if p.Kind == auth.KindAdmin {
			a, err := r.Admins.LockByID(ctx, p.ID)
			if err != nil {
				return err
			}
			if a.PasswordHash == nil || !s.d.Hasher.Verify(current, *a.PasswordHash) {
				return apperror.Validation(apperror.FieldError{Field: "currentPassword", Message: "is incorrect"})
			}
			if err := r.Admins.SetPassword(ctx, a.ID, hash, false); err != nil {
				return err
			}
			if revoked, err = r.Sessions.RevokeAllForAdmin(ctx, a.ID, "PASSWORD_CHANGED"); err != nil {
				return err
			}
			if out, err = s.newSession(ctx, r, auth.KindAdmin, auth.Role(a.Role), a.ID, adminTenant(a), false, uuid.New()); err != nil {
				return err
			}
			return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: tenantOfAdmin(a),
				Action: audit.AdminPasswordChange, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
		}
		u, err := r.Users.Lock(ctx, authorization.Tenant(p.Tenant), p.ID)
		if err != nil {
			return err
		}
		if u.PasswordHash == nil || !s.d.Hasher.Verify(current, *u.PasswordHash) {
			return apperror.Validation(apperror.FieldError{Field: "currentPassword", Message: "is incorrect"})
		}
		if err := r.Users.SetPassword(ctx, u.ID, hash, false); err != nil {
			return err
		}
		if revoked, err = r.Sessions.RevokeAllForUser(ctx, u.ID, "PASSWORD_CHANGED"); err != nil {
			return err
		}
		if out, err = s.newSession(ctx, r, auth.KindUser, auth.RoleUser, u.ID, u.AdminID, false, uuid.New()); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: at, ActorID: aid, TenantID: &u.AdminID,
			Action: audit.UserPasswordChange, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err == nil {
		s.d.revokeTokens(ctx, revoked)
	}
	return out, err
}

// ---- Invitations & password recovery (Admins) ----------------------------------------

// AcceptInvitation sets the password of an invited Admin and activates it.
func (s *AuthService) AcceptInvitation(ctx context.Context, token, password string) (AdminSession, error) {
	var v validator
	v.password("newPassword", password)
	if err := v.err(); err != nil {
		return AdminSession{}, err
	}
	invalid := apperror.New(apperror.CodeNotFound, "This invitation is invalid or has expired")
	var out AdminSession
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		inv, err := r.Credentials.LockOpenInvitation(ctx, auth.HashOpaqueToken(token))
		if errors.Is(err, repository.ErrNotFound) {
			return invalid
		}
		if err != nil {
			return err
		}
		if time.Now().After(inv.ExpiresAt) {
			return invalid
		}
		hash, err := s.d.Hasher.Hash(password)
		if err != nil {
			return err
		}
		a, err := r.Admins.ActivateInvited(ctx, inv.AdminID, hash)
		if errors.Is(err, repository.ErrNotFound) {
			return invalid
		}
		if err != nil {
			return err
		}
		if err := r.Credentials.AcceptInvitation(ctx, inv.ID); err != nil {
			return err
		}
		tp, err := s.newSession(ctx, r, auth.KindAdmin, auth.Role(a.Role), a.ID, adminTenant(a), false, uuid.New())
		if err != nil {
			return err
		}
		out = AdminSession{TokenPair: tp, Admin: a}
		return record(ctx, r, audit.Event{ActorType: adminActorType(a), ActorID: &a.ID, TenantID: tenantOfAdmin(a),
			Action: audit.AdminInvitationAccept, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	return out, err
}

// RequestAdminPasswordReset emails a single-use reset link if an ACTIVE Admin
// has this email. The outcome is never revealed to the caller.
func (s *AuthService) RequestAdminPasswordReset(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := s.d.rateLimit(ctx, "reset:ip:"+reqctx.From(ctx).IPString(), s.d.Settings.LoginIPLimit); err != nil {
		return err
	}
	if err := s.d.rateLimit(ctx, "reset:email:"+email, s.d.Settings.LoginLimit); err != nil {
		return err
	}
	// Email-based recovery exists for the Super Admin only. Regular Admins have no
	// email; their passwords are reset by the Super Admin (temporary password).
	a, err := s.d.Store.R().Admins.GetByEmail(ctx, email)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && a.Status != account.AdminActive) ||
		(err == nil && a.Role != string(auth.RoleSuperAdmin)) {
		s.d.recordOutsideTx(ctx, audit.Event{ActorType: audit.ActorAnonymous, Action: audit.AdminPasswordResetRequest,
			Outcome: audit.Failure, Metadata: map[string]any{"reason": "no_active_account"}})
		return nil
	}
	if err != nil {
		return err
	}
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return err
	}
	err = s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		if err := r.Credentials.CreateEmailReset(ctx, a.ID, hash, time.Now().Add(s.d.Settings.PasswordResetTTL)); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAnonymous, TenantID: tenantOfAdmin(a),
			Action: audit.AdminPasswordResetRequest, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return err
	}
	link := strings.TrimRight(s.d.Settings.AdminDashboardURL, "/") + "/reset-password#token=" + raw
	if err := s.d.Mailer.Send(ctx, mailer.Message{To: a.Email, Subject: "Reset your VoiceMeeting password",
		Body: "A password reset was requested for your VoiceMeeting admin account.\n\n" +
			"Open this link to choose a new password (valid for " + s.d.Settings.PasswordResetTTL.String() + ", single use):\n" +
			link + "\n\nIf you did not request this, you can ignore this email."}); err != nil {
		// The caller always receives 202; delivery failures are operational issues.
		s.d.Log.ErrorContext(ctx, "password reset email failed", slog.Any("error", err))
	}
	return nil
}

// ConfirmAdminPasswordReset completes an email reset.
func (s *AuthService) ConfirmAdminPasswordReset(ctx context.Context, token, password string) error {
	var v validator
	v.password("newPassword", password)
	if err := v.err(); err != nil {
		return err
	}
	invalid := apperror.New(apperror.CodeNotFound, "This reset link is invalid or has expired")
	var revoked []uuid.UUID
	err := s.d.Store.InTx(ctx, func(r *repository.Repos) error {
		rs, err := r.Credentials.LockUnusedEmailReset(ctx, auth.HashOpaqueToken(token))
		if errors.Is(err, repository.ErrNotFound) {
			return invalid
		}
		if err != nil {
			return err
		}
		if time.Now().After(rs.ExpiresAt) {
			return invalid
		}
		a, err := r.Admins.LockByID(ctx, rs.AdminID)
		if err != nil {
			return err
		}
		if a.Status != account.AdminActive {
			return invalid
		}
		hash, err := s.d.Hasher.Hash(password)
		if err != nil {
			return err
		}
		if err := r.Admins.SetPassword(ctx, a.ID, hash, false); err != nil {
			return err
		}
		if err := r.Credentials.MarkResetUsed(ctx, rs.ID); err != nil {
			return err
		}
		if err := r.Credentials.InvalidateEmailResets(ctx, a.ID); err != nil {
			return err
		}
		if revoked, err = r.Sessions.RevokeAllForAdmin(ctx, a.ID, "PASSWORD_RESET"); err != nil {
			return err
		}
		return record(ctx, r, audit.Event{ActorType: audit.ActorAnonymous, TenantID: tenantOfAdmin(a),
			Action: audit.AdminPasswordResetConfirm, TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success})
	})
	if err == nil {
		s.d.revokeTokens(ctx, revoked)
	}
	return err
}

// ---- helpers ----------------------------------------------------------------------

func adminTenant(a account.Admin) uuid.UUID {
	if a.Role == string(auth.RoleAdmin) {
		return a.ID
	}
	return uuid.Nil
}

func tenantOfAdmin(a account.Admin) *uuid.UUID {
	if a.Role == string(auth.RoleAdmin) {
		return &a.ID
	}
	return nil
}

func adminActorType(a account.Admin) audit.ActorType {
	if a.Role == string(auth.RoleSuperAdmin) {
		return audit.ActorSuperAdmin
	}
	return audit.ActorAdmin
}
