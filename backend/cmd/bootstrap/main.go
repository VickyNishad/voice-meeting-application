// Command bootstrap creates the first Super Admin. Public registration does not
// exist, so this is the only way to create the initial platform account.
//
// Default (recommended): invitation. The account is created without a password
// and a single-use, expiring link is emailed to the owner, who chooses the
// password in the Admin Dashboard. No password passes through the operator.
//
//	bootstrap --env-file ../.env --username platform.superadmin --display-name "Platform Owner" --email owner@example.test
//	bootstrap --env-file ../.env --resend --username platform.superadmin --email owner@example.test
//
// Legacy: --temporary-password reads a temporary password from
// BOOTSTRAP_SUPER_ADMIN_PASSWORD or stdin; it must be changed at first login.
//
// The command refuses to run if any Super Admin already exists.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"time"

	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/bootstrap"
	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/database"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/domain/audit"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/repository"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{3,64}$`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bootstrap:", err)
		os.Exit(1)
	}
}

func run() error {
	envFile := flag.String("env-file", "", "optional .env file")
	username := flag.String("username", "", "Super Admin username")
	displayName := flag.String("display-name", "", "Super Admin display name")
	email := flag.String("email", "", "Super Admin email")
	resend := flag.Bool("resend", false, "revoke the pending invitation and email a new link")
	tempPassword := flag.Bool("temporary-password", false, "legacy: set a temporary password instead of emailing an invitation")
	flag.Parse()

	if *envFile != "" {
		if err := config.LoadDotEnv(*envFile); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if *tempPassword {
		return runTemporaryPassword(ctx, *username, *displayName, *email)
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := database.RequireCurrentSchema(cfg.Database.URL); err != nil {
		return err
	}
	pool, err := database.Connect(ctx, config.DatabaseConfig{URL: cfg.Database.URL, MaxConns: 2, MinConns: 0})
	if err != nil {
		return err
	}
	defer pool.Close()
	store := repository.NewStore(pool)
	m := mailer.NewSMTP(mailer.SMTPConfig{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, From: cfg.SMTP.From,
		Username: cfg.SMTP.Username, Password: cfg.SMTP.Password})
	in := bootstrap.Invite{Username: *username, DisplayName: *displayName, Email: *email,
		DashboardURL: cfg.URLs.AdminDashboard, TTL: cfg.Auth.InvitationTTL}

	var res bootstrap.Result
	if *resend {
		res, err = bootstrap.ResendSuperAdminInvitation(ctx, store, m, in)
	} else {
		res, err = bootstrap.InviteSuperAdmin(ctx, store, m, in)
	}
	if err != nil {
		return err
	}
	fmt.Printf("Super Admin %q (id %s) is PENDING_INVITATION; invitation expires %s.\n",
		res.Admin.Username, res.Admin.ID, res.ExpiresAt.UTC().Format(time.RFC3339))
	if !res.EmailSent {
		return fmt.Errorf("account created but the invitation email was NOT sent (%v); fix SMTP and run again with --resend", res.EmailErr)
	}
	fmt.Printf("Invitation email accepted by %s for %s. The link opens %s/accept-invitation.\n",
		cfg.SMTP.Host, res.Admin.Email, cfg.URLs.AdminDashboard)
	return nil
}

func runTemporaryPassword(ctx context.Context, username, displayName, email string) error {
	if !usernameRe.MatchString(username) {
		return errors.New("--username must be 3-64 characters: letters, digits, '.', '_' or '-'")
	}
	if n := len([]rune(strings.TrimSpace(displayName))); n < 1 || n > 100 {
		return errors.New("--display-name is required (1-100 characters)")
	}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return errors.New("--email must be a valid email address")
	}
	password := os.Getenv("BOOTSTRAP_SUPER_ADMIN_PASSWORD")
	if password == "" {
		fmt.Fprint(os.Stderr, "Initial (temporary) password: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no password provided")
		}
		password = strings.TrimRight(line, "\r\n")
	}
	if p := auth.ValidatePasswordPolicy(password); p != "" {
		return fmt.Errorf("password %s", p)
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := database.Connect(ctx, config.DatabaseConfig{URL: dbURL, MaxConns: 2, MinConns: 0})
	if err != nil {
		return err
	}
	defer pool.Close()

	hash, err := auth.NewPasswordHasher(auth.DefaultArgon2Params).Hash(password)
	if err != nil {
		return err
	}
	store := repository.NewStore(pool)
	var created account.Admin
	err = store.InTx(ctx, func(r *repository.Repos) error {
		// Serialise concurrent bootstrap runs so two cannot both see "no Super Admin".
		if err := r.Admins.LockBootstrap(ctx); err != nil {
			return err
		}
		exists, err := r.Admins.SuperAdminExists(ctx)
		if err != nil {
			return err
		}
		if exists {
			return bootstrap.ErrSuperAdminExists
		}
		created, err = r.Admins.Create(ctx, repository.NewAdmin{Role: "SUPER_ADMIN", Username: username,
			DisplayName: strings.TrimSpace(displayName),
			Email:       strings.ToLower(email), PasswordHash: &hash, Status: account.AdminActive, MustChangePassword: true})
		if err != nil {
			return err
		}
		return r.Audit.Insert(ctx, audit.Event{ActorType: audit.ActorSystem, Action: "admin.bootstrap_super_admin",
			TargetType: "admin", TargetID: created.ID.String(), Outcome: audit.Success}, repository.RequestMeta{})
	})
	if err != nil {
		return err
	}
	fmt.Printf("Super Admin %q created (id %s). The password must be changed at first login.\n", created.Username, created.ID)
	return nil
}
