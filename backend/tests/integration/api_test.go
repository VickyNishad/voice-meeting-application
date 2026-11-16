//go:build integration

package integration

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"voicemeetingplatform/backend/internal/config"
	"voicemeetingplatform/backend/internal/storage"
)

// ---- authentication -----------------------------------------------------------------

func TestAPI_TemporaryPasswordGateAndPasswordChangeRevokesSessions(t *testing.T) {
	a := newTestApp(t, nil)
	u := seedSuperAdmin(t, true)
	login := a.adminLogin(u, strongPW).expect(t, 200, "")
	if login.str("mustChangePassword") != "true" {
		t.Fatal("mustChangePassword should be true")
	}
	tok, refresh := login.str("accessToken"), login.cookie("vm_admin_refresh").Value

	a.do(http.MethodGet, "/admins", tok, nil).expect(t, 403, "PASSWORD_CHANGE_REQUIRED")
	a.do(http.MethodGet, "/me", tok, nil).expect(t, 200, "")

	a.do(http.MethodPost, "/auth/admin/change-password", tok, map[string]string{
		"currentPassword": strongPW, "newPassword": strongPW}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/auth/admin/change-password", tok, map[string]string{
		"currentPassword": "wrng12", "newPassword": "BrNew9"}).expect(t, 422, "VALIDATION_FAILED")
	// Policy: exactly 6 letters or digits.
	for _, bad := range []string{"short", "Ab12cd7", "Ab12c!", "Ab 12c", "Correct-Horse-Battery-1"} {
		a.do(http.MethodPost, "/auth/admin/change-password", tok, map[string]string{
			"currentPassword": strongPW, "newPassword": bad}).expect(t, 422, "VALIDATION_FAILED")
	}

	changed := a.do(http.MethodPost, "/auth/admin/change-password", tok, map[string]string{
		"currentPassword": strongPW, "newPassword": "BrNew9"}).expect(t, 200, "")
	if changed.str("mustChangePassword") != "false" {
		t.Fatal("mustChangePassword should be cleared")
	}
	newTok := changed.str("accessToken")
	a.do(http.MethodGet, "/admins", newTok, nil).expect(t, 200, "")

	// The pre-change session is revoked immediately (deny-list), not after token expiry.
	a.do(http.MethodGet, "/me", tok, nil).expect(t, 401, "UNAUTHENTICATED")
	a.adminRefresh(refresh).expect(t, 401, "UNAUTHENTICATED")
	a.adminLogin(u, strongPW).expect(t, 401, "UNAUTHENTICATED")
	a.adminLogin(u, "BrNew9").expect(t, 200, "")
}

func TestAPI_LoginRateLimit(t *testing.T) {
	a := newTestApp(t, func(c *config.Config) { c.Auth.LoginLimit = 3 })
	u := seedSuperAdmin(t, false)
	for i := 0; i < 3; i++ {
		a.adminLogin(u, "Wrong-Password-123").expect(t, 401, "UNAUTHENTICATED")
	}
	// Even the correct password is refused once the identifier is rate limited.
	a.adminLogin(u, strongPW).expect(t, 429, "RATE_LIMITED")
}

func TestAPI_RefreshRotationAndReuseDetection(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, admin := a.newAdmin(sa)
	u, _ := a.readyUser(admin, mobile())

	if !userIDRe.MatchString(u.PublicID) {
		t.Fatalf("User ID not alphanumeric: %q", u.PublicID)
	}
	// The old hyphenated form and lower case still sign in.
	a.userLoginByID("usr-"+u.PublicID[3:], strongPW).expect(t, 200, "")
	login := a.userLoginByID(u.PublicID, strongPW).expect(t, 200, "")
	r1 := login.str("refreshToken")
	rot := a.do(http.MethodPost, "/auth/user/refresh", "", map[string]string{"refreshToken": r1}).expect(t, 200, "")
	r2, access2 := rot.str("refreshToken"), rot.str("accessToken")
	if r2 == r1 {
		t.Fatal("refresh token was not rotated")
	}
	a.do(http.MethodGet, "/me", access2, nil).expect(t, 200, "")

	// Replaying the old token = theft signal: the whole family is revoked.
	a.do(http.MethodPost, "/auth/user/refresh", "", map[string]string{"refreshToken": r1}).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodPost, "/auth/user/refresh", "", map[string]string{"refreshToken": r2}).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodGet, "/me", access2, nil).expect(t, 401, "UNAUTHENTICATED")

	// A user refresh token is not accepted on the admin endpoint.
	r3 := a.userLoginByID(u.PublicID, strongPW).expect(t, 200, "").str("refreshToken")
	a.adminRefresh(r3).expect(t, 401, "UNAUTHENTICATED")
}

func TestAPI_LoginFailuresAreIndistinguishableAndAudited(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, userID, _ := a.newAdmin(sa)

	unknown := a.adminLoginID("ADM999999999", strongPW).expect(t, 401, "UNAUTHENTICATED")
	wrong := a.adminLoginID(userID, "Wrong-Password-123").expect(t, 401, "UNAUTHENTICATED")
	if unknown.Message != wrong.Message {
		t.Fatalf("login failures reveal account existence: %q vs %q", unknown.Message, wrong.Message)
	}
	var n int
	requireNoErr(t, testDB.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_logs WHERE action='admin.login' AND outcome='FAILURE' AND metadata->>'reason'='bad_password'
		   AND target_id = (SELECT id::text FROM admins WHERE public_admin_id=$1)`, userID).Scan(&n))
	if n != 1 {
		t.Fatalf("failed login not audited (count=%d)", n)
	}
	var leaked int
	requireNoErr(t, testDB.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_logs WHERE metadata::text ILIKE '%Wrong-Password-123%'`).Scan(&leaked))
	if leaked != 0 {
		t.Fatal("password leaked into audit metadata")
	}
}

// Regular Admins sign in with User ID + password only (2026-11-08).
func TestAPI_AdminSignInIsUserIDOnly(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	id, userID, _ := a.newAdmin(sa)
	var username, email string
	requireNoErr(t, testDB.QueryRow(context.Background(),
		`SELECT username::text, coalesce(email::text, '') FROM admins WHERE id=$1`, id).Scan(&username, &email))
	if email != "" {
		t.Fatalf("new Admin has an email: %q", email)
	}

	// Valid User ID + password works; case-insensitive and trimmed.
	a.adminLoginID(userID, strongPW).expect(t, 200, "")
	a.adminLoginID("  "+strings.ToLower(userID)+" ", strongPW).expect(t, 200, "")
	// The pre-2026-11-10 hyphenated form (ADM-100001) still signs in.
	a.adminLoginID("ADM-"+userID[3:], strongPW).expect(t, 200, "")
	// Invalid credentials are rejected.
	a.adminLoginID(userID, "Wrong-Password-123").expect(t, 401, "UNAUTHENTICATED")
	// Only the User ID: the internal username, the User ID sent as username, an email
	// or a mobile number never sign a regular Admin in.
	a.adminLogin(username, strongPW).expect(t, 401, "UNAUTHENTICATED")
	a.adminLogin(userID, strongPW).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodPost, "/auth/admin/login", "", map[string]string{"email": "x@example.test", "password": strongPW}).
		expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/auth/admin/login", "", map[string]string{"mobileNumber": "+919800000099", "password": strongPW}).
		expect(t, 422, "VALIDATION_FAILED")
	// Exactly one identifier.
	a.do(http.MethodPost, "/auth/admin/login", "", map[string]string{"userId": userID, "username": username, "password": strongPW}).
		expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/auth/admin/login", "", map[string]string{"password": strongPW}).expect(t, 422, "VALIDATION_FAILED")

	// The Super Admin keeps username sign-in and has no User ID.
	su := seedSuperAdmin(t, false)
	if r := a.adminLogin(su, strongPW).expect(t, 200, ""); r.str("admin", "userId") != "" {
		t.Fatalf("Super Admin has a User ID: %s", r.Raw)
	}

	// The response shows the User ID and never an email for regular Admins.
	me := a.adminLoginID(userID, strongPW).expect(t, 200, "")
	if me.str("admin", "userId") != userID || me.str("admin", "email") != "" {
		t.Fatalf("admin view: %s", me.Raw)
	}
}

// Admins are created by the Super Admin only, without email, mobile or username;
// each gets a unique, immutable, generated User ID.
func TestAPI_AdminCreationGeneratesUniqueUserIDs(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, id1, admin := a.newAdmin(sa)
	_, id2, _ := a.newAdmin(sa)
	if id1 == id2 {
		t.Fatalf("duplicate User IDs %s", id1)
	}
	// Email / username are not accepted when creating an Admin.
	a.do(http.MethodPost, "/admins", sa, map[string]string{"displayName": "X", "email": "x@example.test",
		"temporaryPassword": "Temp12"}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/admins", sa, map[string]string{"displayName": "X", "username": "chosen",
		"temporaryPassword": "Temp12"}).expect(t, 422, "VALIDATION_FAILED")
	// Only the Super Admin creates Admins.
	a.do(http.MethodPost, "/admins", admin, map[string]string{"displayName": "X", "temporaryPassword": "Temp12"}).
		expect(t, 403, "FORBIDDEN")
	// The User ID cannot be changed.
	_, err := testDB.Exec(context.Background(), `UPDATE admins SET public_admin_id='ADM999998' WHERE public_admin_id=$1`, id1)
	requireViolation(t, err, "admins_public_admin_id_immutable")
}

func TestAPI_EmailPasswordResetIsSuperAdminOnly(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, userID, _ := a.newAdmin(sa)

	// A regular Admin's legacy email (pre-migration rows keep it, hidden) is never usable.
	legacy := strings.ToLower(userID) + "@example.test"
	_, err := testDB.Exec(context.Background(), `UPDATE admins SET email=$1 WHERE public_admin_id=$2`, legacy, userID)
	requireNoErr(t, err)
	before := len(a.mail.Messages())
	a.do(http.MethodPost, "/auth/admin/password-reset/request", "", map[string]string{"email": legacy}).expect(t, 202, "")
	a.do(http.MethodPost, "/auth/admin/password-reset/request", "", map[string]string{"email": "nobody@example.test"}).expect(t, 202, "")
	if len(a.mail.Messages()) != before {
		t.Fatal("password-reset email sent for a regular Admin or unknown address")
	}

	// The Super Admin's email recovery is unchanged.
	su := seedSuperAdmin(t, false)
	email := su + "@example.test"
	a.do(http.MethodPost, "/auth/admin/password-reset/request", "", map[string]string{"email": strings.ToUpper(email)}).expect(t, 202, "")
	token := a.mailToken(email)
	a.do(http.MethodPost, "/auth/admin/password-reset/confirm", "", map[string]string{"token": token, "newPassword": "Rst777"}).
		expect(t, 200, "")
	a.do(http.MethodPost, "/auth/admin/password-reset/confirm", "", map[string]string{"token": token, "newPassword": "Anth01"}).
		expect(t, 404, "NOT_FOUND")
	a.adminLogin(su, strongPW).expect(t, 401, "")
	a.adminLogin(su, "Rst777").expect(t, 200, "")
}

// ---- admin management ----------------------------------------------------------------

func TestAPI_AdminLifecycleBySuperAdmin(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	id, userID, admin := a.newAdmin(sa)

	// Admins cannot manage Admins.
	a.do(http.MethodGet, "/admins", admin, nil).expect(t, 403, "FORBIDDEN")
	a.do(http.MethodPost, "/admins/"+id+"/deactivate", admin, nil).expect(t, 403, "FORBIDDEN")

	a.do(http.MethodPost, "/admins/"+id+"/deactivate", sa, nil).expect(t, 200, "")
	a.do(http.MethodGet, "/me", admin, nil).expect(t, 401, "UNAUTHENTICATED") // effective immediately
	a.adminLoginID(userID, strongPW).expect(t, 401, "UNAUTHENTICATED")        // inactive Admins cannot sign in
	a.do(http.MethodPost, "/admins/"+id+"/deactivate", sa, nil).expect(t, 409, "CONFLICT")

	a.do(http.MethodPost, "/admins/"+id+"/activate", sa, nil).expect(t, 200, "")
	a.adminLoginID(userID, strongPW).expect(t, 200, "")

	tmp := a.do(http.MethodPost, "/admins/"+id+"/reset-password", sa, nil).expect(t, 200, "").str("temporaryPassword")
	a.adminLoginID(userID, strongPW).expect(t, 401, "")
	if a.adminLoginID(userID, tmp).expect(t, 200, "").str("mustChangePassword") != "true" {
		t.Fatal("reset must force a password change")
	}
	if auditCount(t, "admin.password_reset.super_admin", id) != 1 {
		t.Fatal("super admin reset not audited")
	}
}

// ---- users ------------------------------------------------------------------------------

func TestAPI_UserCreationIndianMobileAndAdminWiseMobileUniqueness(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, adminA := a.newAdmin(sa)
	_, _, adminB := a.newAdmin(sa)
	local := mobile()[3:] // national part
	pretty := "+91 " + local[:5] + " " + local[5:]

	u := a.newUser(adminA, pretty)
	if u.Mobile != e164(local) || !userIDRe.MatchString(u.PublicID) {
		t.Fatalf("not normalised to +91: %+v", u)
	}
	// Only Indian mobile numbers are accepted.
	for _, bad := range []string{"+44 7911 123456", "+1 415 555 2671", "5876543210", "98765 4321"} {
		a.do(http.MethodPost, "/users", adminA, map[string]any{"mobileNumber": bad, "displayName": "Not India",
			"temporaryPassword": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	}
	// A 10-digit number without +91 is the same (normalised) number: duplicate.
	a.do(http.MethodPost, "/users", adminA, map[string]any{"mobileNumber": local, "displayName": "No CC",
		"temporaryPassword": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/users", adminA, map[string]any{"mobileNumber": e164(local), "displayName": "Dup",
		"temporaryPassword": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/users", adminA, map[string]any{"mobileNumber": "+919999999999", "displayName": "",
		"temporaryPassword": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	// Same number under another Admin is allowed.
	a.newUser(adminB, e164(local))

	// Only Admins create Users — not Super Admins, not Users.
	a.do(http.MethodPost, "/users", sa, map[string]any{"mobileNumber": "+919888888888", "displayName": "X",
		"temporaryPassword": "UTmp01"}).expect(t, 403, "FORBIDDEN")
}

// TestAPI_UserLoginIsUserIDOnly: Users sign in with User ID + password only
// (decision 2026-11-08). Mobile-number login is refused even with a valid
// access link; the link stays a valid entry point but is never a credential.
func TestAPI_UserLoginIsUserIDOnly(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, admin := a.newAdmin(sa)
	u := a.newUser(admin, mobile())

	// Mobile login (any shape) is rejected before any account lookup.
	a.do(http.MethodPost, "/auth/user/login", "", map[string]string{"method": "MOBILE", "mobileNumber": u.Mobile,
		"linkCode": u.LinkCode, "password": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/auth/user/login", "", map[string]string{"method": "MOBILE", "mobileNumber": u.Mobile,
		"password": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	// Extra fields alongside a User ID login are rejected too.
	a.do(http.MethodPost, "/auth/user/login", "", map[string]string{"method": "USER_ID", "userId": u.PublicID,
		"linkCode": u.LinkCode, "password": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/auth/user/login", "", map[string]string{"userId": u.PublicID,
		"password": "UTmp01"}).expect(t, 422, "VALIDATION_FAILED")
	// The link alone signs nobody in; User ID + password does.
	a.do(http.MethodPost, "/auth/user/login", "", map[string]string{"method": "USER_ID", "userId": u.LinkCode,
		"password": "UTmp01"}).expect(t, 401, "UNAUTHENTICATED")
	a.userLoginByID(u.PublicID, "UTmp01").expect(t, 200, "")

	// The access link remains a valid entry point and advertises User ID only.
	l := a.do(http.MethodGet, "/links/"+u.LinkCode, "", nil).expect(t, 200, "")
	if ms, _ := l.Data["loginMethods"].([]any); len(ms) != 1 || ms[0] != "USER_ID" {
		t.Fatalf("loginMethods = %v", l.Data["loginMethods"])
	}
	a.do(http.MethodGet, "/links/"+strings.Repeat("Z", 22), "", nil).expect(t, 404, "NOT_FOUND")
}

func TestAPI_TenantIsolationAdminAvsAdminB(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, adminA := a.newAdmin(sa)
	idB, _, adminB := a.newAdmin(sa)
	uB := a.newUser(adminB, mobile())
	a.newUser(adminA, mobile())

	// Every User endpoint: Admin A gets 404 for Admin B's User (existence not disclosed).
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/users/" + uB.ID, nil},
		{http.MethodPatch, "/users/" + uB.ID, map[string]string{"displayName": "Hijacked"}},
		{http.MethodPost, "/users/" + uB.ID + "/deactivate", nil},
		{http.MethodPost, "/users/" + uB.ID + "/reactivate", nil},
		{http.MethodPost, "/users/" + uB.ID + "/reset-password", nil},
		{http.MethodGet, "/users/" + uB.ID + "/access-link", nil},
		{http.MethodPost, "/users/" + uB.ID + "/access-link", nil},
		{http.MethodGet, "/admins/" + idB + "/retention-policy", nil},
		{http.MethodPut, "/admins/" + idB + "/retention-policy", map[string]any{"retentionDays": 1, "reason": "takeover"}},
	} {
		r := a.do(c.method, c.path, adminA, c.body)
		if r.Status != 404 {
			t.Errorf("%s %s by other tenant: got %d %s", c.method, c.path, r.Status, r.Raw)
		}
	}
	// B's User is untouched.
	if got := a.do(http.MethodGet, "/users/"+uB.ID, adminB, nil).expect(t, 200, ""); got.str("displayName") != "Test User" ||
		got.str("status") != "ACTIVE" {
		t.Fatalf("other tenant's user was modified: %s", got.Raw)
	}

	// Lists contain only own Users; filtering by another tenant is refused.
	list := a.do(http.MethodGet, "/users?pageSize=100", adminA, nil).expect(t, 200, "")
	if strings.Contains(list.Raw, uB.ID) || list.str("total") != "1" {
		t.Fatalf("Admin A's list leaks other tenants: %s", list.Raw)
	}
	a.do(http.MethodGet, "/users?adminId="+idB, adminA, nil).expect(t, 403, "FORBIDDEN")
	// Super Admin sees both and can filter.
	if r := a.do(http.MethodGet, "/users?adminId="+idB, sa, nil).expect(t, 200, ""); !strings.Contains(r.Raw, uB.ID) {
		t.Fatal("super admin filter failed")
	}

	// Audit log is tenant-scoped.
	audit := a.do(http.MethodGet, "/audit-logs?pageSize=100", adminA, nil).expect(t, 200, "")
	if strings.Contains(audit.Raw, uB.ID) || strings.Contains(audit.Raw, idB) {
		t.Fatal("audit log leaks other tenant's events")
	}
}

func TestAPI_UsersCannotUseAdminEndpoints(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, admin := a.newAdmin(sa)
	u, userTok := a.readyUser(admin, mobile())

	for _, p := range []string{"/users", "/users/" + u.ID, "/admins", "/audit-logs", "/retention-policy", "/admin-notifications"} {
		a.do(http.MethodGet, p, userTok, nil).expect(t, 403, "FORBIDDEN")
	}
	a.do(http.MethodPatch, "/users/"+u.ID, userTok, map[string]string{"displayName": "Self edit"}).expect(t, 403, "FORBIDDEN")
	me := a.do(http.MethodGet, "/me", userTok, nil).expect(t, 200, "")
	if me.str("id") != u.ID || strings.Contains(me.Raw, "passwordHash") || strings.Contains(me.Raw, "argon2") {
		t.Fatalf("unexpected /me: %s", me.Raw)
	}
}

func TestAPI_DeactivationBlocksAndReactivationRestores(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, admin := a.newAdmin(sa)
	u, userTok := a.readyUser(admin, mobile())
	refresh := a.userLoginByID(u.PublicID, strongPW).expect(t, 200, "").str("refreshToken")

	a.do(http.MethodPost, "/users/"+u.ID+"/deactivate", admin, nil).expect(t, 200, "")
	a.do(http.MethodGet, "/me", userTok, nil).expect(t, 401, "UNAUTHENTICATED")
	a.userLoginByID(u.PublicID, strongPW).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodPost, "/auth/user/refresh", "", map[string]string{"refreshToken": refresh}).expect(t, 401, "")

	// Super Admin may reactivate; the same User ID and password work again.
	a.do(http.MethodPost, "/users/"+u.ID+"/reactivate", sa, nil).expect(t, 200, "")
	a.userLoginByID(u.PublicID, strongPW).expect(t, 200, "")

	var n int
	requireNoErr(t, testDB.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications WHERE user_id=$1 AND type IN ('ACCOUNT_DEACTIVATED','ACCOUNT_REACTIVATED')`, u.ID).Scan(&n))
	if n != 2 {
		t.Fatalf("expected 2 account notifications, got %d", n)
	}
}

func TestAPI_ProfileUpdateOwningAdminOnly(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	_, _, admin := a.newAdmin(sa)
	u := a.newUser(admin, mobile())
	newMobile := mobile()

	r := a.do(http.MethodPatch, "/users/"+u.ID, admin, map[string]any{"displayName": "  Renamed  ",
		"mobileNumber": "+91 " + newMobile[3:], "email": "Person@Example.test"}).expect(t, 200, "")
	if r.str("displayName") != "Renamed" || r.str("mobileNumber") != newMobile || r.str("email") != "person@example.test" {
		t.Fatalf("patch not applied/normalised: %s", r.Raw)
	}
	if a.do(http.MethodPatch, "/users/"+u.ID, admin, map[string]any{"email": nil}).expect(t, 200, "").str("email") != "" {
		t.Fatal("email not cleared")
	}
	a.do(http.MethodPatch, "/users/"+u.ID, admin, map[string]any{"displayName": nil}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPatch, "/users/"+u.ID, admin, map[string]any{"unknownField": 1}).expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPatch, "/users/"+u.ID, admin, map[string]any{}).expect(t, 422, "VALIDATION_FAILED")
	// ADR-0002 §3: only the owning Admin updates profiles — not Super Admin.
	a.do(http.MethodPatch, "/users/"+u.ID, sa, map[string]any{"displayName": "By SA"}).expect(t, 403, "FORBIDDEN")
}

// ---- retention ----------------------------------------------------------------------------

func TestAPI_RetentionPolicyByAdminAndSuperAdmin(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	adminID, _, admin := a.newAdmin(sa)

	if st := a.do(http.MethodGet, "/retention-policy", admin, nil).expect(t, 200, ""); st.str("configured") != "false" {
		t.Fatalf("new admin must start unconfigured (no hidden default): %s", st.Raw)
	}
	a.do(http.MethodPut, "/retention-policy", admin, map[string]any{"retentionDays": 0}).expect(t, 422, "VALIDATION_FAILED")
	st := a.do(http.MethodPut, "/retention-policy", admin, map[string]any{"retentionDays": 30}).expect(t, 200, "")
	if st.str("configured") != "true" || st.str("valid") != "true" || st.str("policy", "retentionDays") != "30" {
		t.Fatalf("unexpected state: %s", st.Raw)
	}
	// Same value: no new version and no audit noise.
	a.do(http.MethodPut, "/retention-policy", admin, map[string]any{"retentionDays": 30}).expect(t, 200, "")
	if n := auditCount(t, "retention.policy.set", adminID); n != 1 {
		t.Fatalf("expected 1 retention audit event, got %d", n)
	}

	// Super Admin: reason mandatory.
	a.do(http.MethodPut, "/admins/"+adminID+"/retention-policy", sa, map[string]any{"retentionDays": 90}).
		expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPut, "/admins/"+adminID+"/retention-policy", sa, map[string]any{"retentionDays": 90,
		"reason": "Compliance review CR-12"}).expect(t, 200, "")

	var oldDays, newDays, reason, actorType string
	requireNoErr(t, testDB.QueryRow(context.Background(), `
		SELECT metadata->>'oldRetentionDays', metadata->>'newRetentionDays', metadata->>'reason', actor_type
		  FROM audit_logs WHERE action='retention.policy.set' AND target_id=$1 ORDER BY id DESC LIMIT 1`, adminID).
		Scan(&oldDays, &newDays, &reason, &actorType))
	if oldDays != "30" || newDays != "90" || reason != "Compliance review CR-12" || actorType != "SUPER_ADMIN" {
		t.Fatalf("audit incomplete: old=%s new=%s reason=%s actor=%s", oldDays, newDays, reason, actorType)
	}

	// The affected Admin is notified in-app (regular Admins have no email).
	notes := a.do(http.MethodGet, "/admin-notifications", admin, nil).expect(t, 200, "")
	if notes.str("unreadCount") != "1" || !strings.Contains(notes.Raw, "Compliance review CR-12") {
		t.Fatalf("admin not notified: %s", notes.Raw)
	}
	for _, m := range a.mail.Messages() {
		if strings.Contains(m.Body, "from 30 days to 90 days") {
			t.Fatal("retention change emailed; regular Admins have no email")
		}
	}
	items := notes.Data["items"].([]any)
	nid := items[0].(map[string]any)["id"].(string)
	a.do(http.MethodPost, "/admin-notifications/"+nid+"/read", admin, nil).expect(t, 200, "")
	if a.do(http.MethodGet, "/admin-notifications", admin, nil).str("unreadCount") != "0" {
		t.Fatal("mark read failed")
	}

	// Super Admin cannot own a policy.
	a.do(http.MethodPut, "/retention-policy", sa, map[string]any{"retentionDays": 30}).expect(t, 403, "FORBIDDEN")
}

func TestAPI_RetentionLimitsMakeExistingPolicyInvalid(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	adminID, _, admin := a.newAdmin(sa)
	a.do(http.MethodPut, "/retention-policy", admin, map[string]any{"retentionDays": 400}).expect(t, 200, "")

	// Legal limits introduced later (e.g. after legal review).
	limited := newTestApp(t, func(c *config.Config) { max := 365; c.Retention.MaxDays = &max })
	tok := limited.adminLoginID(adminUserID(t, adminID), strongPW).expect(t, 200, "").str("accessToken")
	st := limited.do(http.MethodGet, "/retention-policy", tok, nil).expect(t, 200, "")
	if st.str("configured") != "true" || st.str("valid") != "false" || st.str("limits", "maxDays") != "365" {
		t.Fatalf("existing out-of-limit policy must be reported invalid: %s", st.Raw)
	}
	limited.do(http.MethodPut, "/retention-policy", tok, map[string]any{"retentionDays": 366}).expect(t, 422, "VALIDATION_FAILED")
}

func adminUserID(t *testing.T, id string) string {
	var u string
	requireNoErr(t, testDB.QueryRow(context.Background(), `SELECT public_admin_id FROM admins WHERE id=$1`, id).Scan(&u))
	return u
}

// ---- permanent deletion (ADR-0002 §4) -------------------------------------------------------

func TestAPI_PermanentDeletionAnonymisesAndDeletesPTTRecordingsOnly(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	adminID, _, admin := a.newAdmin(sa)
	u, userTok := a.readyUser(admin, mobile())

	// Seed: meeting with a COMPLETE recording and one PTT recording of this User (with a stored object).
	c := context.Background()
	f := fx(t)
	m := f.meeting(adminID, f.policy(adminID, 30))
	part := f.participant(adminID, m, u.ID)
	ev := f.ptt(adminID, m, u.ID, part, 1)
	pttKey := adminID + "/" + m + "/ptt-" + randHex(4) + ".ogg"
	requireNoErr(t, a.objects.Put(c, pttKey, strings.NewReader("ptt-audio"), storage.PutOptions{}))
	var pttID, completeID string
	requireNoErr(t, testDB.QueryRow(c, `INSERT INTO recordings (admin_id, meeting_id, type, user_id, ptt_event_id, retention_policy_id,
		retention_days, expires_at, status, storage_key, content_type, size_bytes)
		SELECT $1, $2, 'PTT', $3, $4, retention_policy_id, 0, now(), 'COMPLETED', $5, 'audio/ogg', 9 FROM meetings WHERE id=$2
		RETURNING id`, adminID, m, u.ID, ev, pttKey).Scan(&pttID))
	requireNoErr(t, testDB.QueryRow(c, `INSERT INTO recordings (admin_id, meeting_id, type, retention_policy_id, retention_days,
		expires_at, status, storage_key, content_type, size_bytes)
		SELECT $1, $2, 'COMPLETE', retention_policy_id, 0, now(), 'COMPLETED', $3, 'audio/ogg', 9 FROM meetings WHERE id=$2
		RETURNING id`, adminID, m, adminID+"/"+m+"/complete-"+randHex(4)+".ogg").Scan(&completeID))

	// Only Super Admin; explicit confirmation required.
	a.do(http.MethodDelete, "/users/"+u.ID, admin, map[string]string{"confirmPublicUserId": u.PublicID, "reason": "GDPR request"}).
		expect(t, 403, "FORBIDDEN")
	a.do(http.MethodDelete, "/users/"+u.ID, sa, map[string]string{"confirmPublicUserId": "USR000000", "reason": "GDPR request"}).
		expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodDelete, "/users/"+u.ID, sa, map[string]string{"confirmPublicUserId": u.PublicID}).
		expect(t, 422, "VALIDATION_FAILED")

	res := a.do(http.MethodDelete, "/users/"+u.ID, sa, map[string]string{"confirmPublicUserId": u.PublicID,
		"reason": "Erasure request ER-7"}).expect(t, 200, "")
	if res.str("pttRecordingsDeleted") != "1" || res.str("storageObjectsPendingRetry") != "0" {
		t.Fatalf("unexpected deletion result: %s", res.Raw)
	}

	// Anonymised row; User ID retained (not reused); credentials and link revoked.
	var status, name string
	var mob, email, pw *string
	requireNoErr(t, testDB.QueryRow(c, `SELECT status, display_name, mobile_number, email, password_hash FROM users WHERE id=$1`, u.ID).
		Scan(&status, &name, &mob, &email, &pw))
	if status != "DELETED" || name != "Deleted User" || mob != nil || email != nil || pw != nil {
		t.Fatalf("not anonymised: %s %s %v %v %v", status, name, mob, email, pw)
	}
	a.do(http.MethodGet, "/me", userTok, nil).expect(t, 401, "UNAUTHENTICATED")
	a.userLoginByID(u.PublicID, strongPW).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodGet, "/links/"+u.LinkCode, "", nil).expect(t, 404, "NOT_FOUND")
	a.do(http.MethodGet, "/users/"+u.ID, admin, nil).expect(t, 404, "NOT_FOUND")
	a.do(http.MethodDelete, "/users/"+u.ID, sa, map[string]string{"confirmPublicUserId": u.PublicID, "reason": "again"}).
		expect(t, 409, "CONFLICT")

	// PTT recording deleted (row + object); COMPLETE recording untouched.
	var pttStatus, reason string
	var storageDeleted bool
	requireNoErr(t, testDB.QueryRow(c, `SELECT status, deletion_reason, storage_deleted_at IS NOT NULL FROM recordings WHERE id=$1`, pttID).
		Scan(&pttStatus, &reason, &storageDeleted))
	if pttStatus != "DELETED" || reason != "USER_DELETION" || !storageDeleted {
		t.Fatalf("PTT recording not deleted: %s %s %v", pttStatus, reason, storageDeleted)
	}
	if _, err := os.Stat(filepath.Join(a.cfg.Storage.LocalPath, filepath.FromSlash(pttKey))); !os.IsNotExist(err) {
		t.Fatal("PTT audio object still exists")
	}
	var completeStatus string
	requireNoErr(t, testDB.QueryRow(c, `SELECT status FROM recordings WHERE id=$1`, completeID).Scan(&completeStatus))
	if completeStatus != "COMPLETED" {
		t.Fatalf("complete meeting recording must not be modified (got %s)", completeStatus)
	}

	// Audited with reason; a new User never reuses the deleted User ID.
	var auditReason string
	requireNoErr(t, testDB.QueryRow(c, `SELECT metadata->>'reason' FROM audit_logs WHERE action='user.permanent_delete' AND target_id=$1`, u.ID).
		Scan(&auditReason))
	if auditReason != "Erasure request ER-7" {
		t.Fatalf("deletion reason not audited: %q", auditReason)
	}
	if n := a.newUser(admin, mobile()); n.PublicID == u.PublicID {
		t.Fatal("deleted User ID was reused")
	}
}

func TestAPI_StrictRequestHandling(t *testing.T) {
	a := newTestApp(t, nil)
	a.do(http.MethodPost, "/auth/admin/login", "", map[string]any{"username": "x", "password": "y", "role": "SUPER_ADMIN"}).
		expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodGet, "/users", "", nil).expect(t, 401, "UNAUTHENTICATED")
	a.do(http.MethodGet, "/users", "not-a-jwt", nil).expect(t, 401, "UNAUTHENTICATED")
	sa := a.superAdminToken()
	a.do(http.MethodGet, "/users/not-a-uuid", sa, nil).expect(t, 404, "NOT_FOUND")
	a.do(http.MethodGet, "/users?pageSize=1000", sa, nil).expect(t, 422, "VALIDATION_FAILED")
}

// ---- Admin profile (ADR-0004) --------------------------------------------------------------

func TestAPI_AdminProfileSelfService(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	id, _, admin := a.newAdmin(sa)
	m := mobile()

	r := a.do(http.MethodPatch, "/me/profile", admin, map[string]any{"displayName": "  Studio Host ",
		"mobileNumber": "+91 " + m[3:], "organizationName": "Acme Choir"}).expect(t, 200, "")
	if r.str("displayName") != "Studio Host" || r.str("mobileNumber") != m || r.str("organizationName") != "Acme Choir" {
		t.Fatalf("profile not applied/normalised: %s", r.Raw)
	}
	if r := a.do(http.MethodPatch, "/me/profile", admin, map[string]any{"organizationName": nil, "mobileNumber": ""}).
		expect(t, 200, ""); r.str("organizationName") != "" || r.str("mobileNumber") != "" {
		t.Fatalf("optional fields not cleared: %s", r.Raw)
	}
	// Only Indian mobiles; a bare 10-digit number is accepted and stored with +91.
	for _, bad := range []string{"+44 7911 123456", "5876543210", m[3:12]} {
		a.do(http.MethodPatch, "/me/profile", admin, map[string]any{"mobileNumber": bad}).expect(t, 422, "VALIDATION_FAILED")
	}
	if r := a.do(http.MethodPatch, "/me/profile", admin, map[string]any{"mobileNumber": m[3:]}).
		expect(t, 200, ""); r.str("mobileNumber") != m {
		t.Fatalf("10-digit number not stored as +91: %s", r.Raw)
	}
	a.do(http.MethodPatch, "/me/profile", admin, map[string]any{"displayName": nil}).expect(t, 422, "VALIDATION_FAILED")
	// Role, status, username and email are not self-service profile fields.
	for _, f := range []string{"role", "status", "username", "email"} {
		a.do(http.MethodPatch, "/me/profile", admin, map[string]any{f: "SUPER_ADMIN"}).expect(t, 422, "VALIDATION_FAILED")
	}
	if auditCount(t, "admin.profile.update", id) != 3 { // two edits above + the 10-digit mobile update
		t.Fatal("profile updates not audited")
	}
	// Users cannot use the Admin profile endpoint.
	_, userTok := a.readyUser(admin, mobile())
	a.do(http.MethodPatch, "/me/profile", userTok, map[string]any{"displayName": "x"}).expect(t, 403, "FORBIDDEN")
}

// superAdmin seeds a Super Admin and returns (id, username, accessToken).
func (a *testApp) superAdmin() (id, username, token string) {
	a.t.Helper()
	username = seedSuperAdmin(a.t, false)
	token = a.adminLogin(username, strongPW).expect(a.t, 200, "").str("accessToken")
	requireNoErr(a.t, testDB.QueryRow(context.Background(), `SELECT id::text FROM admins WHERE username=$1`, username).Scan(&id))
	return id, username, token
}

// The Super Admin's verified email change is unchanged (regular Admins have no email).
func TestAPI_SuperAdminEmailChangeRequiresVerification(t *testing.T) {
	a := newTestApp(t, nil)
	id, username, sa := a.superAdmin()
	_, other, _ := a.superAdmin()
	oldEmail, newEmail := username+"@example.test", "new-"+username+"@example.test"

	a.do(http.MethodPost, "/me/email-change", sa, map[string]string{"newEmail": newEmail, "currentPassword": "Wrng01"}).
		expect(t, 422, "VALIDATION_FAILED")
	a.do(http.MethodPost, "/me/email-change", sa, map[string]string{"newEmail": other + "@example.test", "currentPassword": strongPW}).
		expect(t, 422, "VALIDATION_FAILED") // taken by another account
	a.do(http.MethodPost, "/me/email-change", sa, map[string]string{"newEmail": newEmail, "currentPassword": strongPW}).
		expect(t, 202, "")

	me := a.do(http.MethodGet, "/me", sa, nil).expect(t, 200, "")
	if me.str("email") != oldEmail || me.str("pendingEmailChange", "email") != newEmail {
		t.Fatalf("email must not change before verification: %s", me.Raw)
	}
	if m, ok := a.mail.Last(oldEmail); !ok || !strings.Contains(m.Subject, "Email change requested") {
		t.Fatal("current address not informed of the request")
	}
	token := a.mailToken(newEmail)
	a.do(http.MethodPost, "/auth/admin/email-change/confirm", "", map[string]string{"token": token}).expect(t, 200, "")
	a.do(http.MethodPost, "/auth/admin/email-change/confirm", "", map[string]string{"token": token}).expect(t, 404, "NOT_FOUND")

	if got := a.do(http.MethodGet, "/me", sa, nil).str("email"); got != newEmail {
		t.Fatalf("email not updated after verification: %s", got)
	}
	if m, ok := a.mail.Last(oldEmail); !ok || !strings.Contains(m.Subject, "was changed") {
		t.Fatal("old address not informed of the completed change")
	}
	if auditCount(t, "admin.email_change.confirm", id) != 1 {
		t.Fatal("email change not audited")
	}
	// Password reset now goes to the new address only.
	before := len(a.mail.Messages())
	a.do(http.MethodPost, "/auth/admin/password-reset/request", "", map[string]string{"email": oldEmail}).expect(t, 202, "")
	if len(a.mail.Messages()) != before {
		t.Fatal("reset email sent to the old address")
	}
}

func TestAPI_EmailChangeLosesRaceToAnotherAccount(t *testing.T) {
	a := newTestApp(t, nil)
	_, username, sa := a.superAdmin()
	target := "contested-" + username + "@example.test"
	a.do(http.MethodPost, "/me/email-change", sa, map[string]string{"newEmail": target, "currentPassword": strongPW}).
		expect(t, 202, "")
	token := a.mailToken(target)
	// Another account takes that address before verification completes.
	otherID, _, _ := a.superAdmin()
	_, err := testDB.Exec(context.Background(), `UPDATE admins SET email=$1 WHERE id=$2`, target, otherID)
	requireNoErr(t, err)
	a.do(http.MethodPost, "/auth/admin/email-change/confirm", "", map[string]string{"token": token}).expect(t, 409, "CONFLICT")
}

// Regular Admins have no email or username flows (2026-11-08).
func TestAPI_RegularAdminsHaveNoEmailOrUsernameFlows(t *testing.T) {
	a := newTestApp(t, nil)
	sa := a.superAdminToken()
	id, _, admin := a.newAdmin(sa)

	a.do(http.MethodPost, "/me/email-change", admin, map[string]string{"newEmail": "a@example.test", "currentPassword": strongPW}).
		expect(t, 403, "FORBIDDEN")
	if got := a.do(http.MethodGet, "/me", admin, nil).expect(t, 200, "").str("email"); got != "" {
		t.Fatalf("regular Admin shows an email: %q", got)
	}
	// Username changes and email invitations for Admins no longer exist.
	a.do(http.MethodPatch, "/admins/"+id, sa, map[string]string{"username": "renamed"}).expect(t, 405, "")
	a.do(http.MethodPost, "/admins/invitations", sa, map[string]string{"displayName": "X"}).expect(t, 405, "METHOD_NOT_ALLOWED")
	a.do(http.MethodPost, "/admins/"+id+"/invitations/resend", sa, nil).expect(t, 404, "")
	// Creation requires a display name.
	a.do(http.MethodPost, "/admins", sa, map[string]string{"temporaryPassword": "Temp12"}).
		expect(t, 422, "VALIDATION_FAILED")
}
