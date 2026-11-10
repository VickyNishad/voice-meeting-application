package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/handler"
	"voicemeetingplatform/backend/internal/server"
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false
	doc, err := loader.LoadFromData(OpenAPISpec)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("spec is invalid: %v", err)
	}
	return doc
}

func TestOpenAPI_IsValid(t *testing.T) { loadSpec(t) }

var allowedRoles = []string{"PUBLIC", "SUPER_ADMIN", "ADMIN", "USER", "LIVEKIT"}

// Every operation must declare an operationId and its allowed roles, and
// public operations must explicitly opt out of bearer auth.
func TestOpenAPI_EveryOperationDeclaresAuthorization(t *testing.T) {
	doc := loadSpec(t)
	seenIDs := map[string]string{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			where := method + " " + path
			if op.OperationID == "" {
				t.Errorf("%s: missing operationId", where)
			} else if prev, dup := seenIDs[op.OperationID]; dup {
				t.Errorf("%s: duplicate operationId %q (also %s)", where, op.OperationID, prev)
			}
			seenIDs[op.OperationID] = where

			roles := extRoles(t, where, op)
			if len(roles) == 0 {
				t.Errorf("%s: missing x-roles", where)
				continue
			}
			for _, r := range roles {
				if !slices.Contains(allowedRoles, r) {
					t.Errorf("%s: unknown role %q", where, r)
				}
			}
			unauthenticated := slices.Contains(roles, "PUBLIC") || slices.Contains(roles, "LIVEKIT")
			optsOut := op.Security != nil && len(*op.Security) == 0
			if unauthenticated != optsOut {
				t.Errorf("%s: roles %v but security opt-out=%v", where, roles, optsOut)
			}
		}
	}
}

// Business rules encoded in the contract (ADR-0001 and the authorization matrix).
func TestOpenAPI_CriticalAuthorizationRules(t *testing.T) {
	doc := loadSpec(t)
	cases := []struct {
		method, path string
		want         []string
	}{
		// Only Admins start meetings; Super Admin cannot bypass the retention gate by starting one.
		{http.MethodPost, "/meetings", []string{"ADMIN"}},
		// The owning Admin configures its own policy here; Super Admin uses /admins/{adminId}/retention-policy.
		{http.MethodPut, "/retention-policy", []string{"ADMIN"}},
		{http.MethodGet, "/admins/{adminId}/retention-policy", []string{"SUPER_ADMIN"}},
		// ADR-0002 §1: Super Admin may change any Admin's policy (audited, reason required).
		{http.MethodPut, "/admins/{adminId}/retention-policy", []string{"SUPER_ADMIN"}},
		// ADR-0002 §3: only the owning Admin updates User profiles.
		{http.MethodPatch, "/users/{userId}", []string{"ADMIN"}},
		// ADR-0004: profiles are self-service. Regular Admins have no email (2026-11-08),
		// so only the Super Admin has a verified email change.
		{http.MethodPatch, "/me/profile", []string{"SUPER_ADMIN", "ADMIN"}},
		{http.MethodPost, "/me/email-change", []string{"SUPER_ADMIN"}},
		// Only the owning Admin creates Users.
		{http.MethodPost, "/users", []string{"ADMIN"}},
		// Only Super Admin permanently deletes Users.
		{http.MethodDelete, "/users/{userId}", []string{"SUPER_ADMIN"}},
		// Users cannot delete server-side recordings.
		{http.MethodDelete, "/recordings/{recordingId}", []string{"SUPER_ADMIN", "ADMIN"}},
		// Host controls are Admin-only.
		{http.MethodPost, "/meetings/{meetingId}/participants/{userId}/mute", []string{"ADMIN"}},
		{http.MethodPost, "/meetings/{meetingId}/mute-all", []string{"ADMIN"}},
		// ADR-0005: only Users press PTT; publish permission is granted per press.
		{http.MethodPost, "/meetings/{meetingId}/ptt/start", []string{"USER"}},
		{http.MethodPost, "/meetings/{meetingId}/ptt/renew", []string{"USER"}},
		{http.MethodPost, "/meetings/{meetingId}/ptt/stop", []string{"USER"}},
		// Admin management is Super Admin-only.
		{http.MethodPost, "/admins", []string{"SUPER_ADMIN"}},
	}
	for _, c := range cases {
		pi := doc.Paths.Find(c.path)
		if pi == nil {
			t.Errorf("%s %s: missing path", c.method, c.path)
			continue
		}
		op := pi.GetOperation(c.method)
		if op == nil {
			t.Errorf("%s %s: missing operation", c.method, c.path)
			continue
		}
		got := extRoles(t, c.path, op)
		sort.Strings(got)
		want := slices.Clone(c.want)
		sort.Strings(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s %s: x-roles=%v, want %v", c.method, c.path, got, want)
		}
	}
}

func TestOpenAPI_StartMeetingDocumentsRetentionGate(t *testing.T) {
	op := loadSpec(t).Paths.Find("/meetings").Post
	if op.Responses.Status(http.StatusConflict) == nil {
		t.Fatal("POST /meetings must document 409")
	}
	for _, code := range []string{"RETENTION_POLICY_REQUIRED", "RETENTION_POLICY_INVALID", "MEETING_ALREADY_ACTIVE"} {
		if !strings.Contains(op.Description, code) {
			t.Errorf("POST /meetings description must document %s", code)
		}
	}
}

// The contract's ErrorCode enum and the backend's apperror codes must match exactly.
// ADR-0005: the contract must state the PTT failure modes and that a join token
// never carries publish permission.
func TestOpenAPI_PTTIsServerEnforced(t *testing.T) {
	doc := loadSpec(t)
	if doc.Paths.Find("/meetings/{meetingId}/ptt-events") != nil {
		t.Error("client-reported /ptt-events must not exist; PTT is server-enforced")
	}
	start := doc.Paths.Find("/meetings/{meetingId}/ptt/start").Post
	for _, code := range []string{"PTT_MUTED", "PTT_GLOBAL_MUTED", "MEETING_NOT_LIVE", "PTT_NOT_IN_MEETING",
		"PTT_SEQUENCE_STALE", "PTT_GRANT_FAILED", "fails closed"} {
		if !strings.Contains(start.Description, code) {
			t.Errorf("ptt/start description must document %q", code)
		}
	}
	for _, st := range []int{http.StatusForbidden, http.StatusConflict, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		if start.Responses.Status(st) == nil {
			t.Errorf("ptt/start must document %d", st)
		}
	}
	join := doc.Paths.Find("/meetings/{meetingId}/join").Post
	if !strings.Contains(join.Description, "canPublish=false") {
		t.Error("join must document that tokens carry no publish permission")
	}
}

func TestOpenAPI_ErrorCodesMatchBackend(t *testing.T) {
	doc := loadSpec(t)
	var spec []string
	for _, v := range doc.Components.Schemas["ErrorCode"].Value.Enum {
		spec = append(spec, v.(string))
	}
	var backend []string
	for _, c := range apperror.AllCodes() {
		backend = append(backend, string(c))
	}
	sort.Strings(spec)
	sort.Strings(backend)
	if !slices.Equal(spec, backend) {
		t.Fatalf("ErrorCode enum mismatch\n spec:    %v\n backend: %v", spec, backend)
	}
}

func extRoles(t *testing.T, where string, op *openapi3.Operation) []string {
	t.Helper()
	raw, ok := op.Extensions["x-roles"]
	if !ok {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("%s: x-roles must be a list, got %T", where, raw)
	}
	out := make([]string, 0, len(list))
	for _, r := range list {
		s, _ := r.(string)
		out = append(out, s)
	}
	return out
}

// Every route the server actually serves must be documented in the contract,
// so the spec cannot silently drift from the implementation.
func TestOpenAPI_EveryServedRouteIsDocumented(t *testing.T) {
	doc := loadSpec(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := server.NewRouter(server.Deps{
		Log:    log,
		Health: handler.NewHealthHandler(log, time.Second, nil),
		API:    &handler.API{Log: log},
		Auth:   nopAuth{},
	})
	routes, ok := r.(chi.Routes)
	if !ok {
		t.Fatal("router does not expose routes")
	}
	served := 0
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		path, isAPI := strings.CutPrefix(route, "/api/v1")
		if !isAPI {
			return nil // infrastructure probes (/livez, /readyz)
		}
		served++
		item := doc.Paths.Find(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("served route %s %s is not documented in openapi.yaml", method, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if served < 30 {
		t.Fatalf("only %d API routes found; router walk is broken", served)
	}
}

type nopAuth struct{}

func (nopAuth) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{}, nil
}

// Phase 6: stable contract for the Flutter User App and the dashboard cookie session.
func TestOpenAPI_Phase6Contract(t *testing.T) {
	doc := loadSpec(t)
	mc := doc.Components.Schemas["MeetingConnection"]
	if mc == nil {
		t.Fatal("MeetingConnection schema missing")
	}
	for _, f := range []string{"meetingId", "identity", "listen", "talk"} {
		if !slices.Contains(mc.Value.Required, f) {
			t.Errorf("MeetingConnection must require %s", f)
		}
	}
	for _, p := range []string{"/meetings/{meetingId}/join", "/meetings/{meetingId}/host-token"} {
		if ref := doc.Paths.Find(p).Post.Responses.Status(200).Ref; ref != "#/components/responses/MeetingConnectionResult" {
			t.Errorf("%s must return MeetingConnection, got %q", p, ref)
		}
	}
	tp := doc.Components.Schemas["TokenPair"].Value
	if slices.Contains(tp.Required, "refreshToken") {
		t.Error("refreshToken must not be required (Admins receive it only as an HttpOnly cookie)")
	}
	ref := doc.Paths.Find("/auth/admin/refresh").Post
	if ref.RequestBody != nil || !strings.Contains(ref.Description, "HttpOnly") || !strings.Contains(ref.Description, "X-CSRF-Protection") ||
		ref.Responses.Status(http.StatusForbidden) == nil {
		t.Error("admin refresh must document the cookie, CSRF header, no body and 403")
	}
}

// Regular Admin authentication (2026-11-08): User ID + password only; no Admin
// invitation, username change or email-based flows for regular Admins.
func TestOpenAPI_AdminSignInIsUserIDOnly(t *testing.T) {
	doc := loadSpec(t)
	for _, gone := range []string{"/admins/invitations", "/admins/{adminId}/invitations/resend"} {
		if doc.Paths.Find(gone) != nil {
			t.Errorf("%s must not exist", gone)
		}
	}
	if pi := doc.Paths.Find("/admins/{adminId}"); pi != nil && pi.Patch != nil {
		t.Error("PATCH /admins/{adminId} (username change) must not exist")
	}
	login := doc.Paths.Find("/auth/admin/login").Post.RequestBody.Value.Content.Get("application/json").Schema.Value
	if login.Properties["userId"] == nil {
		t.Error("admin login must accept userId")
	}
	for _, banned := range []string{"email", "mobileNumber"} {
		if login.Properties[banned] != nil {
			t.Errorf("admin login must not accept %s", banned)
		}
	}
	create := doc.Paths.Find("/admins").Post.RequestBody.Value.Content.Get("application/json").Schema.Value
	for _, banned := range []string{"email", "username", "mobileNumber"} {
		if create.Properties[banned] != nil {
			t.Errorf("create admin must not take %s", banned)
		}
	}
}
