//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"voicemeetingplatform/backend/internal/bootstrap"
	"voicemeetingplatform/backend/internal/database"
	"voicemeetingplatform/backend/internal/mailer"
	"voicemeetingplatform/backend/internal/repository"
)

// freshDB creates its own empty, migrated database (the shared test database
// already contains Super Admins seeded by other tests).
func freshDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	u, drop, err := createDatabase(c, testBaseURL)
	requireNoErr(t, err)
	t.Cleanup(drop)
	mg, err := database.NewMigrator(u)
	requireNoErr(t, err)
	requireNoErr(t, mg.Up())
	_ = mg.Close()
	pool, err := pgxpool.New(c, u)
	requireNoErr(t, err)
	t.Cleanup(pool.Close)
	return pool
}

// TestBootstrap_SuperAdminInvitation rehearses the production first-Super-Admin
// flow end to end: invitation bootstrap (no password anywhere), duplicate
// prevention under concurrency, resend, single-use link, login and the
// platform-wide Super Admin permissions.
func TestBootstrap_SuperAdminInvitation(t *testing.T) {
	db := freshDB(t)
	a := newTestAppOn(t, db, nil)
	store := repository.NewStore(db)
	c := ctx(t)
	in := func(u string) bootstrap.Invite {
		return bootstrap.Invite{Username: u, DisplayName: "Platform Owner", Email: u + "@example.test",
			DashboardURL: "http://admin.test", TTL: 72 * time.Hour}
	}

	// 1. Concurrent bootstrap runs: exactly one wins, no duplicate Super Admin.
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, refused := 0, 0
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := bootstrap.InviteSuperAdmin(c, store, a.mail, in(fmt.Sprintf("race%d.superadmin", i)))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, bootstrap.ErrSuperAdminExists):
				refused++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || refused != 5 {
		t.Fatalf("concurrent bootstrap: %d created, %d refused; want 1 and 5", wins, refused)
	}
	var winner string
	var supers int
	requireNoErr(t, db.QueryRow(c, `SELECT count(*), min(username::text) FROM admins WHERE role='SUPER_ADMIN'`).Scan(&supers, &winner))
	if supers != 1 {
		t.Fatalf("%d Super Admins after concurrent bootstrap", supers)
	}

	// 2. Stored state: pending, no password hash, exactly one open invitation, token only as a hash.
	var status string
	var hasHash bool
	requireNoErr(t, db.QueryRow(c, `SELECT status, password_hash IS NOT NULL FROM admins WHERE username=$1`, winner).Scan(&status, &hasHash))
	if status != "PENDING_INVITATION" || hasHash {
		t.Fatalf("after bootstrap: status=%s hasPasswordHash=%v", status, hasHash)
	}
	email := winner + "@example.test"
	tok1 := a.mailToken(email)
	var open int
	requireNoErr(t, db.QueryRow(c, `SELECT count(*) FROM admin_invitations i JOIN admins a ON a.id=i.admin_id
	   WHERE a.username=$1 AND accepted_at IS NULL AND revoked_at IS NULL`, winner).Scan(&open))
	if open != 1 {
		t.Fatalf("open invitations = %d", open)
	}
	var rawStored int
	requireNoErr(t, db.QueryRow(c, `SELECT count(*) FROM admin_invitations WHERE encode(token_hash,'escape') LIKE '%'||$1||'%'`, tok1).Scan(&rawStored))
	if rawStored != 0 {
		t.Fatal("raw invitation token stored in the database")
	}

	// 3. A later run with the requested account details is refused too.
	if _, err := bootstrap.InviteSuperAdmin(c, store, a.mail, in("platform.superadmin")); !errors.Is(err, bootstrap.ErrSuperAdminExists) {
		t.Fatalf("second bootstrap: %v", err)
	}

	// 4. No login is possible before the invitation is accepted.
	a.adminLogin(winner, strongPW).expect(t, 401, "")

	// 5. Resend revokes the first link.
	rs := in(winner)
	if _, err := bootstrap.ResendSuperAdminInvitation(c, store, a.mail, rs); err != nil {
		t.Fatal(err)
	}
	tok2 := a.mailToken(email)
	if tok2 == tok1 {
		t.Fatal("resend reused the token")
	}
	wrong := rs
	wrong.Email = "someone.else@example.test"
	if _, err := bootstrap.ResendSuperAdminInvitation(c, store, a.mail, wrong); err == nil {
		t.Fatal("resend to a different email was accepted")
	}
	accept := func(tok, pw string) resp {
		return a.doWithHeaders(http.MethodPost, "/auth/admin/invitations/accept",
			map[string]string{"Origin": dashboardOrigin, "X-CSRF-Protection": "1"},
			map[string]string{"token": tok, "newPassword": pw})
	}
	accept(tok1, strongPW).expect(t, 404, "NOT_FOUND")
	accept(tok2, "short").expect(t, 422, "VALIDATION_FAILED")

	// 6. Accepting sets the password chosen by the owner and opens a cookie session.
	acc := accept(tok2, strongPW).expect(t, 200, "")
	if acc.str("admin", "role") != "SUPER_ADMIN" || acc.str("admin", "status") != "ACTIVE" {
		t.Fatalf("accepted admin: %s", acc.Raw)
	}
	if strings.Contains(acc.Raw, `"refreshToken":`) || acc.cookie("vm_admin_refresh") == nil {
		t.Fatalf("refresh token must be cookie-only: %s", acc.Raw)
	}
	accept(tok2, strongPW).expect(t, 404, "NOT_FOUND") // single use
	if _, err := bootstrap.ResendSuperAdminInvitation(c, store, a.mail, rs); err == nil {
		t.Fatal("resend after acceptance was accepted")
	}

	// 7. Login and platform-wide Super Admin permissions.
	login := a.adminLogin(winner, strongPW).expect(t, 200, "")
	sa := login.str("accessToken")
	if login.str("admin", "mustChangePassword") != "false" {
		t.Fatalf("mustChangePassword after choosing own password: %s", login.Raw)
	}
	a.do(http.MethodGet, "/me", sa, nil).expect(t, 200, "")
	a.do(http.MethodGet, "/admins", sa, nil).expect(t, 200, "")
	a.do(http.MethodGet, "/audit-logs", sa, nil).expect(t, 200, "")
	adminID, _, adminTok := a.newAdmin(sa) // creates an Admin via POST /admins
	// Admins are created with a generated User ID only; email invitations for Admins no longer exist.
	a.do(http.MethodPost, "/admins/invitations", sa, map[string]string{"displayName": "Invited Host"}).expect(t, 405, "METHOD_NOT_ALLOWED")
	a.do(http.MethodGet, "/admins/"+adminID+"/retention-policy", sa, nil).expect(t, 200, "")
	// A regular Admin does not get platform-wide powers.
	a.do(http.MethodGet, "/admins", adminTok, nil).expect(t, 403, "FORBIDDEN")
	// Deactivation ends the Admin's sessions; activation does not revive them.
	a.do(http.MethodPost, "/admins/"+adminID+"/deactivate", sa, nil).expect(t, 200, "")
	a.do(http.MethodGet, "/me", adminTok, nil).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodPost, "/admins/"+adminID+"/activate", sa, nil).expect(t, 200, "")

	// 8. Audit trail.
	var boot, accepted int
	requireNoErr(t, db.QueryRow(c, `SELECT count(*) FILTER (WHERE action='admin.bootstrap_super_admin'),
	        count(*) FILTER (WHERE action='admin.invitation.accept') FROM audit_logs`).Scan(&boot, &accepted))
	if boot != 2 || accepted != 1 { // initial + resend; one acceptance
		t.Fatalf("audit: bootstrap=%d accept=%d", boot, accepted)
	}
	for _, m := range a.mail.Messages() {
		if strings.Contains(m.Body, strongPW) {
			t.Fatal("a password appeared in an email")
		}
	}
}

// TestBootstrap_EmailFailureLeavesResendableAccount checks that an SMTP failure
// is reported and recoverable with a resend, without creating a second account.
func TestBootstrap_EmailFailureLeavesResendableAccount(t *testing.T) {
	db := freshDB(t)
	store := repository.NewStore(db)
	c := ctx(t)
	in := bootstrap.Invite{Username: "owner.superadmin", DisplayName: "Owner", Email: "owner@example.test",
		DashboardURL: "http://admin.test", TTL: 72 * time.Hour}
	broken := &mailer.Capture{Err: errors.New("smtp down")}
	res, err := bootstrap.InviteSuperAdmin(c, store, broken, in)
	requireNoErr(t, err)
	if res.EmailSent || res.EmailErr == nil {
		t.Fatal("email failure not reported")
	}
	ok := &mailer.Capture{}
	res, err = bootstrap.ResendSuperAdminInvitation(c, store, ok, in)
	requireNoErr(t, err)
	if !res.EmailSent || len(ok.Messages()) != 1 {
		t.Fatal("resend did not deliver")
	}
	var n, open int
	requireNoErr(t, db.QueryRow(c, `SELECT (SELECT count(*) FROM admins),
	   (SELECT count(*) FROM admin_invitations WHERE accepted_at IS NULL AND revoked_at IS NULL)`).Scan(&n, &open))
	if n != 1 || open != 1 {
		t.Fatalf("admins=%d open invitations=%d", n, open)
	}
}
