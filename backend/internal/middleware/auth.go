package middleware

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/reqctx"
)

// ClientInfo records the client IP and user agent for audit and rate limiting.
// X-Forwarded-For is honoured only when the direct peer is a trusted proxy;
// the right-most untrusted address is used so clients cannot spoof their IP.
func ClientInfo(trusted []netip.Prefix) func(http.Handler) http.Handler {
	isTrusted := func(a netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m := reqctx.Meta{RequestID: httpx.RequestID(r.Context()), UserAgent: r.UserAgent()}
			if ip, ok := peerIP(r.RemoteAddr); ok {
				client := ip
				if isTrusted(ip) {
					hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
					for i := len(hops) - 1; i >= 0; i-- {
						h, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
						if err != nil {
							break
						}
						client = h.Unmap()
						if !isTrusted(client) {
							break
						}
					}
				}
				m.IP = &client
			}
			next.ServeHTTP(w, r.WithContext(reqctx.With(r.Context(), m)))
		})
	}
}

func peerIP(remote string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}

// Authenticator verifies access tokens.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (auth.Principal, error)
}

// RequireAuth authenticates the bearer token and stores the Principal.
func RequireAuth(a Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := r.Header.Get("Authorization")
			token, ok := strings.CutPrefix(h, "Bearer ")
			if !ok || strings.TrimSpace(token) == "" {
				httpx.Error(w, r, nil, apperror.New(apperror.CodeUnauthenticated, "Authentication required"))
				return
			}
			p, err := a.Authenticate(r.Context(), strings.TrimSpace(token))
			if err != nil {
				httpx.Error(w, r, nil, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
}

// RequirePasswordChanged blocks principals that must change a temporary
// password. Mount it on every authenticated route except change-password,
// logout and /me.
func RequirePasswordChanged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.PrincipalFrom(r.Context()); ok && p.PasswordChangeRequired {
			httpx.Error(w, r, nil, apperror.New(apperror.CodePasswordChangeRequired,
				"You must change your temporary password before continuing"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireKind restricts a route group to Admin-table or User-table principals.
func RequireKind(k auth.Kind) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p, ok := auth.PrincipalFrom(r.Context()); !ok || p.Kind != k {
				httpx.Error(w, r, nil, apperror.New(apperror.CodeForbidden, "You do not have permission to perform this action"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
