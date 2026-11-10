// Package bootstrap creates the first Super Admin. Public registration does not
// exist, so this is the only way to create the initial platform account.
//
// The recommended flow is InviteSuperAdmin: the account is created in
// PENDING_INVITATION state without any password, and a single-use, expiring
// link is emailed to the owner, who chooses the password in the Admin
// Dashboard. Nobody else (operator, logs, shell history) ever learns it; only
// a hash of the link token is stored.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/repository"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{3,64}$`)

// ErrSuperAdminExists is returned when a Super Admin (in any status) already exists.
var ErrSuperAdminExists = errors.New("a Super Admin already exists; refusing to create another")

// Invite describes the first Super Admin.
type Invite struct {
	Username     string
	DisplayName  string
	Email        string
	DashboardURL string        // base URL of the Admin Dashboard (link target)
	TTL          time.Duration // invitation validity
}

// Result reports what happened. It never contains the link token.
type Result struct {
	Admin     account.Admin
	ExpiresAt time.Time
	EmailSent bool
	EmailErr  error
}

func (in *Invite) normalize(needDisplayName bool) error {
	in.Username = strings.TrimSpace(in.Username)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !usernameRe.MatchString(in.Username) {
		return errors.New("username must be 3-64 characters: letters, digits, '.', '_' or '-'")
	}
	if n := len([]rune(in.DisplayName)); needDisplayName && (n < 1 || n > 100) {
		return errors.New("display name is required (1-100 characters)")
	}
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email {
		return errors.New("email must be a valid email address")
	}
	if !strings.HasPrefix(in.DashboardURL, "http://") && !strings.HasPrefix(in.DashboardURL, "https://") {
		return errors.New("dashboard URL must be http(s)")
	}
	if in.TTL < time.Hour {
		return errors.New("invitation TTL must be at least 1h")
	}
	return nil
}

// InviteSuperAdmin creates the first Super Admin in PENDING_INVITATION state and
// emails a single-use link. It refuses if any Super Admin exists (pending,
// active or deactivated). Concurrent runs are serialised by an advisory lock.
func InviteSuperAdmin(ctx context.Context, store *repository.Store, m mailer.Mailer, in Invite) (Result, error) {
	if err := in.normalize(true); err != nil {
		return Result{}, err
	}
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return Result{}, err
	}
	expires := time.Now().Add(in.TTL)
	var a account.Admin
	err = store.InTx(ctx, func(r *repository.Repos) error {
		if err := r.Admins.LockBootstrap(ctx); err != nil {
			return err
		}
		exists, err := r.Admins.SuperAdminExists(ctx)
		if err != nil {
			return err
		}
		if exists {
			return ErrSuperAdminExists
		}
		a, err = r.Admins.Create(ctx, repository.NewAdmin{Role: string(auth.RoleSuperAdmin), Username: in.Username,
			DisplayName: in.DisplayName, Email: in.Email, Status: account.AdminPendingInvitation})
		if err != nil {
			return err
		}
		// There is no inviting Admin; the invitation is attributed to the account itself
		// (admin_invitations.created_by_admin_id is NOT NULL). The audit event says SYSTEM.
		if err := r.Credentials.CreateInvitation(ctx, a.ID, a.ID, hash, expires); err != nil {
			return err
		}
		return r.Audit.Insert(ctx, audit.Event{ActorType: audit.ActorSystem, Action: "admin.bootstrap_super_admin",
			TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"method": "invitation"}}, repository.RequestMeta{})
	})
	if err != nil {
		return Result{}, err
	}
	res := Result{Admin: a, ExpiresAt: expires}
	res.EmailErr = send(ctx, m, a, raw, in)
	res.EmailSent = res.EmailErr == nil
	return res, nil
}

// ResendSuperAdminInvitation revokes the open invitation of the (still pending)
// Super Admin with this username and emails a new link. It refuses once the
// invitation has been accepted.
func ResendSuperAdminInvitation(ctx context.Context, store *repository.Store, m mailer.Mailer, in Invite) (Result, error) {
	if err := in.normalize(false); err != nil {
		return Result{}, err
	}
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return Result{}, err
	}
	expires := time.Now().Add(in.TTL)
	var a account.Admin
	err = store.InTx(ctx, func(r *repository.Repos) error {
		if err := r.Admins.LockBootstrap(ctx); err != nil {
			return err
		}
		var err error
		a, err = r.Admins.GetByUsername(ctx, in.Username)
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("no account %q", in.Username)
		}
		if err != nil {
			return err
		}
		if a.Role != string(auth.RoleSuperAdmin) || a.Status != account.AdminPendingInvitation {
			return fmt.Errorf("account %q is not a pending Super Admin (role %s, status %s)", a.Username, a.Role, a.Status)
		}
		if !strings.EqualFold(a.Email, in.Email) {
			return errors.New("email does not match the pending account")
		}
		if err := r.Credentials.RevokeOpenInvitations(ctx, a.ID); err != nil {
			return err
		}
		if err := r.Credentials.CreateInvitation(ctx, a.ID, a.ID, hash, expires); err != nil {
			return err
		}
		return r.Audit.Insert(ctx, audit.Event{ActorType: audit.ActorSystem, Action: "admin.bootstrap_super_admin",
			TargetType: "admin", TargetID: a.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"method": "invitation", "resend": true}}, repository.RequestMeta{})
	})
	if err != nil {
		return Result{}, err
	}
	res := Result{Admin: a, ExpiresAt: expires}
	res.EmailErr = send(ctx, m, a, raw, in)
	res.EmailSent = res.EmailErr == nil
	return res, nil
}

func send(ctx context.Context, m mailer.Mailer, a account.Admin, raw string, in Invite) error {
	link := strings.TrimRight(in.DashboardURL, "/") + "/accept-invitation#token=" + raw
	return m.Send(ctx, mailer.Message{To: a.Email, Subject: "Set up your VoiceMeeting Super Admin account",
		Body: "A VoiceMeeting Super Admin account was created for you with the username \"" + a.Username + "\".\n\n" +
			"Open this link to choose your password (valid for " + in.TTL.String() + ", single use):\n" +
			link + "\n\n" +
			"If you did not expect this email, do not open the link and contact your platform operator.\n"})
}
