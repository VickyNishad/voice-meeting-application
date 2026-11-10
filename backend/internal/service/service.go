// Package service implements business use cases. Services own authorization
// decisions (role + tenant scope), validation and transactions; handlers only
// translate HTTP to service calls.
package service

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/domain/retention"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/redisclient"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/reqctx"
	"voicemeetingplatform/backend/internal/storage"
)

// Settings are business-relevant configuration values.
type Settings struct {
	PublicBaseURL     string // base for permanent access links
	AdminDashboardURL string // base for invitation / reset links
	AdminRefreshTTL   time.Duration
	UserRefreshTTL    time.Duration
	InvitationTTL     time.Duration
	PasswordResetTTL  time.Duration
	EmailChangeTTL    time.Duration
	LoginLimit        int           // attempts per identifier per window
	LoginIPLimit      int           // attempts per IP per window
	LoginWindow       time.Duration // rate-limit window
	RetentionLimits   retention.Limits
}

// Deps are shared service dependencies.
type Deps struct {
	Store    *repository.Store
	Hasher   *auth.PasswordHasher
	Tokens   *auth.TokenIssuer
	Denylist *redisclient.SessionDenylist
	Limiter  *redisclient.RateLimiter
	Mailer   mailer.Mailer
	Objects  storage.RecordingStorage
	Settings Settings
	Log      *slog.Logger
	// SessionsClosed is called after a transaction closed meeting sessions
	// (deactivation, permanent deletion) so they are removed from LiveKit.
	SessionsClosed func(ctx context.Context, sessions []repository.Participant)
}

// Services groups all use cases.
type Services struct {
	Auth      *AuthService
	Admins    *AdminService
	Users     *UserService
	Retention *RetentionService
	Queries   *QueryService
	// Set by the composition root when LiveKit is configured.
	Meetings   *MeetingService
	PTT        *PTTService
	Recordings *RecordingService
}

// New wires all services.
func New(d *Deps) *Services {
	return &Services{
		Auth:      &AuthService{d: d},
		Admins:    &AdminService{d: d},
		Users:     &UserService{d: d},
		Retention: &RetentionService{d: d},
		Queries:   &QueryService{d: d},
	}
}

// ---- shared helpers ----------------------------------------------------------

func meta(ctx context.Context) repository.RequestMeta {
	m := reqctx.From(ctx)
	return repository.RequestMeta{RequestID: m.RequestID, IP: m.IP, UserAgent: m.UserAgent}
}

// record appends an audit event using the given repositories (inside the
// business transaction whenever the action changes state).
func record(ctx context.Context, r *repository.Repos, e audit.Event) error {
	return r.Audit.Insert(ctx, e, meta(ctx))
}

// recordOutsideTx appends an audit event that must persist even though the
// surrounding operation failed (e.g. failed logins). Errors are logged.
func (d *Deps) recordOutsideTx(ctx context.Context, e audit.Event) {
	if err := d.Store.R().Audit.Insert(ctx, e, meta(ctx)); err != nil {
		d.Log.ErrorContext(ctx, "audit write failed", slog.String("action", e.Action), slog.Any("error", err))
	}
}

func actorOf(p auth.Principal) (audit.ActorType, *uuid.UUID) {
	id := p.ID
	switch p.Role {
	case auth.RoleSuperAdmin:
		return audit.ActorSuperAdmin, &id
	case auth.RoleAdmin:
		return audit.ActorAdmin, &id
	default:
		return audit.ActorUser, &id
	}
}

func ptr[T any](v T) *T { return &v }

// revokeTokens deny-lists sessions after their DB revocation committed.
// A Redis failure is logged loudly: DB revocation already prevents refresh,
// and access tokens expire within the access TTL.
func (d *Deps) revokeTokens(ctx context.Context, ids []uuid.UUID) {
	if err := d.Denylist.Revoke(ctx, ids...); err != nil {
		d.Log.ErrorContext(ctx, "session deny-list update failed; access tokens remain valid until expiry",
			slog.Int("sessions", len(ids)), slog.Any("error", err))
	}
}

// rateLimit enforces a limit; Redis failures fail closed.
func (d *Deps) rateLimit(ctx context.Context, key string, limit int) error {
	ok, retry, err := d.Limiter.Allow(ctx, key, limit, d.Settings.LoginWindow)
	if err != nil {
		d.Log.ErrorContext(ctx, "rate limiter unavailable", slog.Any("error", err))
		return apperror.Wrap(err, apperror.CodeUnavailable, "Service temporarily unavailable. Please try again.")
	}
	if !ok {
		mins := int(retry.Round(time.Minute).Minutes())
		if mins < 1 {
			mins = 1
		}
		return apperror.New(apperror.CodeRateLimited, "Too many attempts. Please wait "+strconv.Itoa(mins)+" minute(s) and try again.")
	}
	return nil
}

var (
	errInvalidCredentials = apperror.New(apperror.CodeUnauthenticated, "Invalid credentials")
	errNotFound           = apperror.New(apperror.CodeNotFound, "Resource not found")
	errForbidden          = apperror.New(apperror.CodeForbidden, "You do not have permission to perform this action")
)

func mapNotFound(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return errNotFound
	}
	return err
}

// ---- validation ----------------------------------------------------------------

type validator struct{ errs []apperror.FieldError }

func (v *validator) add(field, msg string) {
	v.errs = append(v.errs, apperror.FieldError{Field: field, Message: msg})
}

func (v *validator) err() error {
	if len(v.errs) == 0 {
		return nil
	}
	return apperror.Validation(v.errs...)
}

func (v *validator) password(field, pw string) {
	if p := auth.ValidatePasswordPolicy(pw); p != "" {
		v.add(field, p)
	}
}

// email validates and normalises an email address (lower-cased).
func (v *validator) email(field, raw string) string {
	s := strings.TrimSpace(raw)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 || !strings.Contains(s[strings.LastIndex(s, "@"):], ".") {
		v.add(field, "must be a valid email address")
		return ""
	}
	return strings.ToLower(s)
}

func (v *validator) displayName(field, raw string) string {
	s := strings.TrimSpace(raw)
	n := len([]rune(s))
	if n < 1 || n > 100 {
		v.add(field, "must be between 1 and 100 characters")
	}
	return s
}

func (v *validator) reason(field, raw string, required bool) *string {
	s := strings.TrimSpace(raw)
	if s == "" {
		if required {
			v.add(field, "is required")
		}
		return nil
	}
	if n := len([]rune(s)); n < 3 || n > 500 {
		v.add(field, "must be between 3 and 500 characters")
	}
	return &s
}

func (d *Deps) sessionsClosed(ctx context.Context, s []repository.Participant) {
	if len(s) > 0 && d.SessionsClosed != nil {
		d.SessionsClosed(context.WithoutCancel(ctx), s)
	}
}
