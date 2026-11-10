package handler

import (
	"net/http"
	"slices"
	"time"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/dto"
	"voicemeetingplatform/backend/internal/service"
)

// Admin dashboard sessions (Phase 6 decision): the refresh token lives only in
// an HttpOnly, Secure, SameSite=Strict cookie scoped to the admin auth path. It
// is never returned in a response body, so page scripts (and any XSS) cannot
// read it. Cookie-authenticated endpoints require an allowed Origin and the
// X-CSRF-Protection header (a custom header forces a CORS preflight, which only
// allowed origins pass).
const (
	AdminRefreshCookie = "vm_admin_refresh"
	adminCookiePath    = "/api/v1/auth/admin"
	CSRFHeader         = "X-CSRF-Protection"
)

// CookieSettings configure the admin refresh cookie.
type CookieSettings struct {
	Secure         bool
	AllowedOrigins []string // same list as CORS; no wildcards
}

func (h *API) setAdminCookie(w http.ResponseWriter, tp service.TokenPair) {
	http.SetCookie(w, &http.Cookie{
		Name: AdminRefreshCookie, Value: tp.RefreshToken, Path: adminCookiePath,
		Expires: tp.RefreshTokenExpiresAt, MaxAge: int(time.Until(tp.RefreshTokenExpiresAt).Seconds()),
		HttpOnly: true, Secure: h.Cookie.Secure, SameSite: http.SameSiteStrictMode,
	})
}

func (h *API) clearAdminCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: AdminRefreshCookie, Value: "", Path: adminCookiePath, MaxAge: -1,
		Expires: time.Unix(0, 0), HttpOnly: true, Secure: h.Cookie.Secure, SameSite: http.SameSiteStrictMode})
}

// adminTokens sets the cookie and returns the body form (no refresh token).
func (h *API) adminTokens(w http.ResponseWriter, tp service.TokenPair) dto.TokenPair {
	h.setAdminCookie(w, tp)
	out := dto.FromTokens(tp)
	out.RefreshToken = ""
	return out
}

// checkCSRF validates a cookie-authenticated request: the Origin must be an
// allowed dashboard origin and the custom header must be present.
func (h *API) checkCSRF(r *http.Request) error {
	if r.Header.Get(CSRFHeader) != "1" {
		return apperror.New(apperror.CodeForbidden, "Missing CSRF protection header")
	}
	origin := r.Header.Get("Origin")
	if origin == "" || !slices.Contains(h.Cookie.AllowedOrigins, origin) {
		return apperror.New(apperror.CodeForbidden, "Origin not allowed")
	}
	return nil
}
