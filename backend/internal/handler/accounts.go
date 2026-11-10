package handler

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/dto"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/repository"
	"voicemeetingplatform/backend/internal/service"
)

var linkCodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)

func validLinkCode(s string) bool               { return linkCodeRe.MatchString(s) }
func chiParam(r *http.Request, k string) string { return chi.URLParam(r, k) }

// WithID wraps handlers that take a UUID path parameter.
func (h *API) WithID(param string, fn func(w http.ResponseWriter, r *http.Request, id uuid.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathUUID(r, param)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		fn(w, r, id)
	}
}

// ---- admins (Super Admin) -----------------------------------------------------------

// createAdminReq: the User ID is generated; Admins have no username or email.
type createAdminReq struct {
	DisplayName       string `json:"displayName"`
	TemporaryPassword string `json:"temporaryPassword"`
}

func (h *API) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req createAdminReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	a, err := h.S.Admins.Create(r.Context(), principal(r), service.CreateAdminInput(req))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, r, http.StatusCreated, "Admin created", dto.FromAdmin(a))
}

func (h *API) ListAdmins(w http.ResponseWriter, r *http.Request) {
	pg, err := queryPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	st, err := parseAdminStatus(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, total, err := h.S.Admins.List(r.Context(), principal(r), st, pg)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.NewPage(dto.Admins(items), pg, total))
}

func (h *API) GetAdmin(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	a, err := h.S.Admins.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.FromAdmin(a))
}

func (h *API) SetAdminActive(active bool) func(http.ResponseWriter, *http.Request, uuid.UUID) {
	return func(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
		a, err := h.S.Admins.SetActive(r.Context(), principal(r), id, active)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		httpx.OK(w, r, "Admin updated", dto.FromAdmin(a))
	}
}

func (h *API) ResetAdminPassword(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	tmp, err := h.S.Admins.ResetPassword(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Temporary password issued. It is shown only once.", map[string]string{"temporaryPassword": tmp})
}

// ---- users --------------------------------------------------------------------------

type createUserReq struct {
	MobileNumber      string  `json:"mobileNumber"`
	DisplayName       string  `json:"displayName"`
	Email             *string `json:"email"`
	TemporaryPassword string  `json:"temporaryPassword"`
}

type userWithLinkResp struct {
	dto.User
	AccessLink string `json:"accessLink"`
}

func (h *API) CreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.S.Users.Create(r.Context(), principal(r), service.CreateUserInput(req))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, r, http.StatusCreated, "User created", userWithLinkResp{dto.FromUser(res.User), res.AccessURL})
}

func (h *API) ListUsers(w http.ResponseWriter, r *http.Request) {
	pg, err := queryPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	st, err := parseUserStatus(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tenant, err := queryUUID(r, "adminId")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, total, err := h.S.Users.List(r.Context(), principal(r), tenant,
		repository.UserFilter{Status: st, Query: r.URL.Query().Get("q")}, pg)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.NewPage(dto.Users(items), pg, total))
}

func (h *API) GetUser(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	u, err := h.S.Users.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.FromUser(u))
}

type updateUserReq struct {
	DisplayName  Optional[string] `json:"displayName"`
	MobileNumber Optional[string] `json:"mobileNumber"`
	Email        Optional[string] `json:"email"`
}

func (h *API) UpdateUser(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var req updateUserReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	var in service.UpdateUserInput
	var v []apperror.FieldError
	if req.DisplayName.Set {
		if req.DisplayName.Null {
			v = append(v, apperror.FieldError{Field: "displayName", Message: "is mandatory and cannot be removed"})
		}
		in.DisplayName = &req.DisplayName.Value
	}
	if req.MobileNumber.Set {
		if req.MobileNumber.Null {
			v = append(v, apperror.FieldError{Field: "mobileNumber", Message: "is mandatory and cannot be removed"})
		}
		in.MobileNumber = &req.MobileNumber.Value
	}
	if req.Email.Set {
		e := req.Email.Value // null or "" removes the optional email
		in.Email = &e
	}
	if len(v) > 0 {
		h.fail(w, r, apperror.Validation(v...))
		return
	}
	u, err := h.S.Users.Update(r.Context(), principal(r), id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "User updated", dto.FromUser(u))
}

func (h *API) SetUserActive(active bool) func(http.ResponseWriter, *http.Request, uuid.UUID) {
	return func(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
		u, err := h.S.Users.SetActive(r.Context(), principal(r), id, active)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		httpx.OK(w, r, "User updated", dto.FromUser(u))
	}
}

func (h *API) ResetUserPassword(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	tmp, err := h.S.Users.ResetPassword(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Temporary password issued. It is shown only once.", map[string]string{"temporaryPassword": tmp})
}

type deleteUserReq struct {
	ConfirmPublicUserID string `json:"confirmPublicUserId"`
	Reason              string `json:"reason"`
}

func (h *API) DeleteUser(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var req deleteUserReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.S.Users.PermanentlyDelete(r.Context(), principal(r), id, req.ConfirmPublicUserID, req.Reason)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "User permanently deleted (anonymised). Complete meeting recordings were not modified.", map[string]any{
		"pttRecordingsDeleted":       res.PTTRecordingsDeleted,
		"storageObjectsPendingRetry": res.StorageObjectsPendingRetry,
	})
}

func (h *API) GetAccessLink(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	l, url, err := h.S.Users.AccessLink(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.AccessLink{URL: url, CreatedAt: l.CreatedAt})
}

func (h *API) EnsureAccessLink(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	l, url, err := h.S.Users.EnsureAccessLink(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.AccessLink{URL: url, CreatedAt: l.CreatedAt})
}

// ---- retention --------------------------------------------------------------------

type setRetentionReq struct {
	RetentionDays int    `json:"retentionDays"`
	Reason        string `json:"reason"`
}

func (h *API) GetOwnRetention(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	h.getRetention(w, r, p.ID)
}

func (h *API) SetOwnRetention(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !p.IsAdmin() {
		h.fail(w, r, apperror.New(apperror.CodeForbidden, "Use /admins/{adminId}/retention-policy to manage an Admin's policy"))
		return
	}
	h.setRetention(w, r, p.ID)
}

func (h *API) GetAdminRetention(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	h.getRetention(w, r, id)
}
func (h *API) SetAdminRetention(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	h.setRetention(w, r, id)
}

func (h *API) getRetention(w http.ResponseWriter, r *http.Request, adminID uuid.UUID) {
	st, err := h.S.Retention.State(r.Context(), principal(r), adminID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "OK", dto.FromRetention(st))
}

func (h *API) setRetention(w http.ResponseWriter, r *http.Request, adminID uuid.UUID) {
	var req setRetentionReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	st, err := h.S.Retention.Set(r.Context(), principal(r), adminID, req.RetentionDays, req.Reason)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Retention policy saved. It applies to meetings started from now on.", dto.FromRetention(st))
}

// ---- admin self-service profile (ADR-0004) ----------------------------------------

type adminProfileReq struct {
	DisplayName      Optional[string] `json:"displayName"`
	MobileNumber     Optional[string] `json:"mobileNumber"`
	OrganizationName Optional[string] `json:"organizationName"`
}

func (h *API) UpdateOwnAdminProfile(w http.ResponseWriter, r *http.Request) {
	var req adminProfileReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	var in service.AdminProfileInput
	if req.DisplayName.Set {
		if req.DisplayName.Null {
			h.fail(w, r, apperror.Validation(apperror.FieldError{Field: "displayName", Message: "is mandatory and cannot be removed"}))
			return
		}
		in.DisplayName = &req.DisplayName.Value
	}
	if req.MobileNumber.Set {
		v := req.MobileNumber.Value // null or "" removes
		in.MobileNumber = &v
	}
	if req.OrganizationName.Set {
		v := req.OrganizationName.Value
		in.OrganizationName = &v
	}
	a, err := h.S.Admins.UpdateOwnProfile(r.Context(), principal(r), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Profile updated", dto.FromAdmin(a))
}

type emailChangeReq struct {
	NewEmail        string `json:"newEmail"`
	CurrentPassword string `json:"currentPassword"`
}

func (h *API) RequestEmailChange(w http.ResponseWriter, r *http.Request) {
	var req emailChangeReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	exp, err := h.S.Admins.RequestEmailChange(r.Context(), principal(r), req.NewEmail, req.CurrentPassword)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, r, http.StatusAccepted, "Check the new email address for a verification link. Your email changes only after it is confirmed.",
		map[string]any{"pendingEmail": strings.ToLower(strings.TrimSpace(req.NewEmail)), "expiresAt": exp})
}

type tokenReq struct {
	Token string `json:"token"`
}

func (h *API) ConfirmEmailChange(w http.ResponseWriter, r *http.Request) {
	var req tokenReq
	if err := decodeJSON(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.S.Admins.ConfirmEmailChange(r.Context(), req.Token); err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.OK(w, r, "Email address updated", nil)
}
