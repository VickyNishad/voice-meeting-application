//go:build integration

package integration

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Dashboard refresh-cookie security (Phase 6 decision; risk T-19).

func TestAdminCookie_LoginSetsHardenedCookieAndHidesToken(t *testing.T) {
	a := newTestApp(t, nil)
	u := seedSuperAdmin(t, false)
	r := a.adminLogin(u, strongPW).expect(t, 200, "")
	if _, ok := r.Data["refreshToken"]; ok || strings.Contains(r.Raw, `"refreshToken"`) {
		t.Fatal("admin refresh token must never appear in a response body")
	}
	c := r.cookie("vm_admin_refresh")
	if c == nil || c.Value == "" {
		t.Fatal("login must set the refresh cookie")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/v1/auth/admin" || c.MaxAge <= 0 {
		t.Fatalf("cookie attributes: %+v", c)
	}
}

func TestAdminCookie_RefreshRequiresCSRFAndOriginAndRotates(t *testing.T) {
	a := newTestApp(t, nil)
	u := seedSuperAdmin(t, false)
	c1 := a.adminLogin(u, strongPW).expect(t, 200, "").cookie("vm_admin_refresh").Value
	send := func(h map[string]string) resp {
		return a.doWithHeaders(http.MethodPost, "/auth/admin/refresh", h, nil)
	}
	cookie := "vm_admin_refresh=" + c1
	send(map[string]string{"Cookie": cookie, "Origin": dashboardOrigin}).expect(t, 403, "FORBIDDEN")                                  // no CSRF header
	send(map[string]string{"Cookie": cookie, "X-CSRF-Protection": "1"}).expect(t, 403, "FORBIDDEN")                                   // no Origin
	send(map[string]string{"Cookie": cookie, "X-CSRF-Protection": "1", "Origin": "https://evil.example"}).expect(t, 403, "FORBIDDEN") // foreign Origin
	send(map[string]string{"Origin": dashboardOrigin, "X-CSRF-Protection": "1"}).expect(t, 401, "UNAUTHENTICATED")                    // no cookie
	// A token in the body is ignored for Admins.
	a.doWithHeaders(http.MethodPost, "/auth/admin/refresh", map[string]string{"Origin": dashboardOrigin, "X-CSRF-Protection": "1"},
		map[string]string{"refreshToken": c1}).expect(t, 401, "UNAUTHENTICATED")

	r := a.adminRefresh(c1).expect(t, 200, "")
	c2 := r.cookie("vm_admin_refresh")
	if c2 == nil || c2.Value == c1 || strings.Contains(r.Raw, `"refreshToken"`) {
		t.Fatal("refresh must rotate the cookie and keep the token out of the body")
	}
	a.do(http.MethodGet, "/me", r.str("accessToken"), nil).expect(t, 200, "")

	// Replaying the old cookie revokes the whole family and clears the cookie.
	re := a.adminRefresh(c1).expect(t, 401, "UNAUTHENTICATED")
	if cl := re.cookie("vm_admin_refresh"); cl == nil || cl.MaxAge >= 0 {
		t.Fatal("failed refresh must clear the cookie")
	}
	a.adminRefresh(c2.Value).expect(t, 401, "UNAUTHENTICATED")
}

func TestAdminCookie_LogoutClearsCookieAndRevokesServerSide(t *testing.T) {
	a := newTestApp(t, nil)
	u := seedSuperAdmin(t, false)
	l := a.adminLogin(u, strongPW).expect(t, 200, "")
	c := l.cookie("vm_admin_refresh").Value
	out := a.do(http.MethodPost, "/auth/admin/logout", l.str("accessToken"), nil).expect(t, 200, "")
	if cl := out.cookie("vm_admin_refresh"); cl == nil || cl.MaxAge >= 0 || cl.Value != "" {
		t.Fatal("logout must clear the cookie")
	}
	a.adminRefresh(c).expect(t, 401, "UNAUTHENTICATED")
}

func TestAdminCookie_PasswordChangeReissuesCookie(t *testing.T) {
	a := newTestApp(t, nil)
	u := seedSuperAdmin(t, true)
	l := a.adminLogin(u, strongPW).expect(t, 200, "")
	old := l.cookie("vm_admin_refresh").Value
	ch := a.do(http.MethodPost, "/auth/admin/change-password", l.str("accessToken"),
		map[string]string{"currentPassword": strongPW, "newPassword": "BrNew9"}).expect(t, 200, "")
	nc := ch.cookie("vm_admin_refresh")
	if nc == nil || nc.Value == old || strings.Contains(ch.Raw, `"refreshToken"`) {
		t.Fatal("password change must issue a new cookie, not a body token")
	}
	a.adminRefresh(old).expect(t, 401, "UNAUTHENTICATED")
	a.adminRefresh(nc.Value).expect(t, 200, "")
}

func TestAdminCookie_CORSAllowsOnlyListedOriginsWithCredentials(t *testing.T) {
	a := newTestApp(t, nil)
	preflight := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/auth/admin/refresh", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "x-csrf-protection")
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec
	}
	ok := preflight(dashboardOrigin)
	if ok.Header().Get("Access-Control-Allow-Origin") != dashboardOrigin || ok.Header().Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(strings.ToLower(ok.Header().Get("Access-Control-Allow-Headers")), "x-csrf-protection") {
		t.Fatalf("allowed origin preflight: %v", ok.Header())
	}
	if bad := preflight("https://evil.example"); bad.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("foreign origin must not be allowed")
	}
}
