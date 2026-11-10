package handler

import (
	"log/slog"
	"net/http"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/domain/account"
	"voicemeetingplatform/backend/internal/dto"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/service"
)

// API holds the feature handlers. Each method decodes input, calls one service
// method, and writes the standard envelope. No business logic lives here.
type API struct {
	S      *service.Services
	Log    *slog.Logger
	Cookie CookieSettings
}

func (h *API) fail(w http.ResponseWriter, r *http.Request, err error) { httpx.Error(w, r, h.Log, err) }

// ---- auth: admin ------------------------------------------------------------------

// loginAdminReq: regular Admins send their User ID (userId, ADM-…); the Super
// Admin sends its username. Email and mobile are never accepted.
type loginAdminReq struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *API) AdminLogin(w http.ResponseWriter, r *http.Request) {
	var req loginAdminReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if (req.UserID == "") == (req.Username == "") {
		h.fail(w, r, apperror.Validation(apperror.FieldError{Field: "userId", Message: "send exactly one of userId (Admin) or username (Super Admin)"}))
		return
	}
	s, err := h.S.Auth.AdminLogin(r.Context(), req.UserID, req.Username, req.Password)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Signed in", dto.AdminSession{TokenPair: h.adminTokens(w, s.TokenPair), Admin: dto.FromAdmin(s.Admin)})
}

type refreshReq struct {
	RefreshToken string `json:"refreshToken"`
}

func (h *API) refresh(w http.ResponseWriter, r *http.Request, kind auth.Kind) {
	var token string
	if kind == auth.KindAdmin {
		// Admin: the refresh token comes only from the HttpOnly cookie (CSRF-checked).
		if err := h.checkCSRF(r); err != nil {
			h.fail(w, r, err)
			return
		}
		c, err := r.Cookie(AdminRefreshCookie)
		if err != nil || c.Value == "" {
			h.fail(w, r, apperror.New(apperror.CodeUnauthenticated, "Session has ended. Please sign in again."))
			return
		}
		token = c.Value
	} else {
		var req refreshReq
		if err := decodeJSON(r, &req); err != nil {
			h.fail(w, r, err)
			return
		}
		token = req.RefreshToken
	}
	tp, a, u, err := h.S.Auth.Refresh(r.Context(), kind, token)
	if err != nil {
		if kind == auth.KindAdmin {
			h.clearAdminCookie(w)
		}
		h.fail(w, r, err)
		return
	}
	if a != nil {
		httpx.OK(w, r, "Session refreshed", dto.AdminSession{TokenPair: h.adminTokens(w, tp), Admin: dto.FromAdmin(*a)})
		return
	}
	httpx.OK(w, r, "Session refreshed", dto.UserSession{TokenPair: dto.FromTokens(tp), User: dto.FromUser(*u)})
}

func (h *API) AdminRefresh(w http.ResponseWriter, r *http.Request) { h.refresh(w, r, auth.KindAdmin) }
func (h *API) UserRefresh(w http.ResponseWriter, r *http.Request)  { h.refresh(w, r, auth.KindUser) }

func (h *API) Logout(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if p.Kind == auth.KindAdmin {
		h.clearAdminCookie(w) // cleared even if revocation fails
	}
	if err := h.S.Auth.Logout(r.Context(), p); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Signed out", nil)
}

type changePasswordReq struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (h *API) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	tp, err := h.S.Auth.ChangePassword(r.Context(), principal(r), req.CurrentPassword, req.NewPassword)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if principal(r).Kind == auth.KindAdmin {
		httpx.OK(w, r, "Password changed", h.adminTokens(w, tp))
		return
	}
	httpx.OK(w, r, "Password changed", dto.FromTokens(tp))
}

type tokenPasswordReq struct {
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

func (h *API) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	var req tokenPasswordReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	s, err := h.S.Auth.AcceptInvitation(r.Context(), req.Token, req.NewPassword)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Invitation accepted", dto.AdminSession{TokenPair: h.adminTokens(w, s.TokenPair), Admin: dto.FromAdmin(s.Admin)})
}

type emailReq struct {
	Email string `json:"email"`
}

func (h *API) RequestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req emailReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.S.Auth.RequestAdminPasswordReset(r.Context(), req.Email); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, r, http.StatusAccepted, "If an active account uses this email, a reset link has been sent", nil)
}

func (h *API) ConfirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req tokenPasswordReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.S.Auth.ConfirmAdminPasswordReset(r.Context(), req.Token, req.NewPassword); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Password has been reset. Please sign in.", nil)
}

// ---- auth: user ---------------------------------------------------------------------

// userLoginReq: Users sign in with their User ID and password only (decision
// 2026-11-08: mobile-number login removed; unknown fields such as
// mobileNumber/linkCode are rejected by decodeJSON).
type userLoginReq struct {
	Method   string `json:"method"`
	UserID   string `json:"userId"`
	Password string `json:"password"`
}

func (h *API) UserLogin(w http.ResponseWriter, r *http.Request) {
	var req userLoginReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	var (
		s   service.UserSession
		err error
	)
	switch req.Method {
	case "USER_ID":
		if req.UserID == "" {
			h.fail(w, r, apperror.Validation(apperror.FieldError{Field: "userId", Message: "is required"}))
			return
		}
		s, err = h.S.Auth.UserLoginByID(r.Context(), req.UserID, req.Password)
	default:
		h.fail(w, r, apperror.Validation(apperror.FieldError{Field: "method", Message: "must be USER_ID"}))
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Signed in", dto.UserSession{TokenPair: dto.FromTokens(s.TokenPair), User: dto.FromUser(s.User)})
}

// ---- profile, links, audit, admin notifications ------------------------------------

func (h *API) Me(w http.ResponseWriter, r *http.Request) {
	a, u, err := h.S.Queries.Me(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if a != nil {
		pending, err := h.S.Admins.PendingEmailChange(r.Context(), principal(r))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out := struct {
			dto.Admin
			PendingEmailChange any `json:"pendingEmailChange"`
		}{Admin: dto.FromAdmin(*a)}
		if pending != nil {
			out.PendingEmailChange = map[string]any{"email": pending.NewEmail, "expiresAt": pending.ExpiresAt}
		}
		httpx.OK(w, r, "OK", out)
		return
	}
	httpx.OK(w, r, "OK", dto.FromUser(*u))
}

func (h *API) ResolveLink(w http.ResponseWriter, r *http.Request) {
	code := chiParam(r, "linkCode")
	if !validLinkCode(code) {
		h.fail(w, r, apperror.New(apperror.CodeNotFound, "Resource not found"))
		return
	}
	if err := h.S.Queries.ResolveLink(r.Context(), code); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Link is valid. Please sign in.", map[string]any{"loginMethods": []string{"USER_ID"}})
}

func (h *API) AuditLogs(w http.ResponseWriter, r *http.Request) {
	pg, err := queryPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	from, err := queryTime(r, "from")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	to, err := queryTime(r, "to")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, total, err := h.S.Queries.AuditLog(r.Context(), principal(r),
		repository.AuditFilter{Action: r.URL.Query().Get("action"), From: from, To: to}, pg)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.NewPage(dto.AuditEvents(items), pg, total))
}

func (h *API) AdminNotifications(w http.ResponseWriter, r *http.Request) {
	pg, err := queryPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, total, unread, err := h.S.Queries.AdminNotifications(r.Context(), principal(r), pg)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", struct {
		dto.Page[dto.AdminNotification]
		UnreadCount int `json:"unreadCount"`
	}{dto.NewPage(dto.AdminNotifications(items), pg, total), unread})
}

func (h *API) setAdminNotificationRead(read bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathUUID(r, "notificationId")
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if err := h.S.Queries.SetAdminNotificationRead(r.Context(), principal(r), id, read); err != nil {
			h.fail(w, r, err)
			return
		}
		httpx.OK(w, r, "OK", nil)
	}
}

func (h *API) MarkAdminNotificationRead() http.HandlerFunc { return h.setAdminNotificationRead(true) }
func (h *API) MarkAdminNotificationUnread() http.HandlerFunc {
	return h.setAdminNotificationRead(false)
}

func parseAdminStatus(r *http.Request) (*account.AdminStatus, error) {
	s := r.URL.Query().Get("status")
	if s == "" {
		return nil, nil
	}
	st := account.AdminStatus(s)
	switch st {
	case account.AdminActive, account.AdminDeactivated, account.AdminPendingInvitation:
		return &st, nil
	}
	return nil, apperror.Validation(apperror.FieldError{Field: "status", Message: "is invalid"})
}

func parseUserStatus(r *http.Request) (*account.UserStatus, error) {
	s := r.URL.Query().Get("status")
	if s == "" {
		return nil, nil
	}
	st := account.UserStatus(s)
	switch st {
	case account.UserActive, account.UserDeactivated, account.UserDeleted:
		return &st, nil
	}
	return nil, apperror.Validation(apperror.FieldError{Field: "status", Message: "is invalid"})
}
