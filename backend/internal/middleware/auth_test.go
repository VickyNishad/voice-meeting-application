package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/reqctx"
)

func clientIP(t *testing.T, trusted []netip.Prefix, remote, xff string) string {
	t.Helper()
	var got string
	h := ClientInfo(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = reqctx.From(r.Context()).IPString()
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientInfo_ForwardedForOnlyFromTrustedProxies(t *testing.T) {
	proxy := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	// Untrusted peer: header ignored (spoofing attempt).
	if ip := clientIP(t, proxy, "203.0.113.9:5000", "1.2.3.4"); ip != "203.0.113.9" {
		t.Errorf("spoofed XFF honoured: %s", ip)
	}
	// Trusted proxy: right-most untrusted hop wins; client-supplied left hops ignored.
	if ip := clientIP(t, proxy, "10.0.0.2:5000", "6.6.6.6, 198.51.100.7, 10.0.0.3"); ip != "198.51.100.7" {
		t.Errorf("got %s, want 198.51.100.7", ip)
	}
	// No proxies configured: always the peer.
	if ip := clientIP(t, nil, "10.0.0.2:5000", "198.51.100.7"); ip != "10.0.0.2" {
		t.Errorf("got %s", ip)
	}
}

type fakeAuth struct {
	p   auth.Principal
	err error
}

func (f fakeAuth) Authenticate(context.Context, string) (auth.Principal, error) { return f.p, f.err }

func TestRequireAuthAndPasswordGate(t *testing.T) {
	reached := false
	final := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })

	run := func(a Authenticator, header string, h http.Handler) int {
		reached = false
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		RequireAuth(a)(h).ServeHTTP(rec, req)
		return rec.Code
	}

	ok := fakeAuth{p: auth.Principal{Kind: auth.KindAdmin, Role: auth.RoleAdmin}}
	if c := run(ok, "", final); c != 401 || reached {
		t.Errorf("missing header: %d", c)
	}
	if c := run(ok, "Basic abc", final); c != 401 {
		t.Errorf("wrong scheme: %d", c)
	}
	if c := run(fakeAuth{err: errors.New("bad")}, "Bearer x", final); c != 500 && c != 401 {
		t.Errorf("auth error: %d", c)
	}
	if c := run(ok, "Bearer x", final); c != 200 || !reached {
		t.Errorf("valid token: %d", c)
	}

	pwc := fakeAuth{p: auth.Principal{Kind: auth.KindUser, Role: auth.RoleUser, PasswordChangeRequired: true}}
	if c := run(pwc, "Bearer x", RequirePasswordChanged(final)); c != 403 || reached {
		t.Errorf("password gate: %d", c)
	}
	if c := run(ok, "Bearer x", RequireKind(auth.KindUser)(final)); c != 403 || reached {
		t.Errorf("kind gate: %d", c)
	}
}
