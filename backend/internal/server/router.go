// Package server assembles the HTTP router and server.
package server

import (
	"github.com/google/uuid"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"voicemeetingplatform/backend/internal/apperror"
	"voicemeetingplatform/backend/internal/auth"
	"voicemeetingplatform/backend/internal/handler"
	"voicemeetingplatform/backend/internal/httpx"
	"voicemeetingplatform/backend/internal/middleware"
)

// Deps are the handlers and settings the router needs.
type Deps struct {
	Log                *slog.Logger
	CORSAllowedOrigins []string
	TrustedProxies     []netip.Prefix
	Health             *handler.HealthHandler
	// API and Auth are optional so infrastructure-only routers (tests) can be built.
	API  *handler.API
	Auth middleware.Authenticator
	// Meetings is optional (nil in tests that do not need LiveKit).
	Meetings *handler.Meetings
	// Recordings is optional (nil in infrastructure-only tests).
	Recordings *handler.Recordings
	// Events is optional (nil in tests that do not need the meeting event stream).
	Events *handler.MeetingEvents
}

// maxRequestBody caps JSON request bodies. Upload endpoints (none yet) must
// set their own explicit limits.
const maxRequestBody = 1 << 20 // 1 MiB

// NewRouter builds the root HTTP handler.
//
// Authorization is layered: RequireAuth (valid, non-revoked token) →
// RequirePasswordChanged → RequireKind (Admin vs User route groups) → role and
// tenant checks inside services, which are authoritative.
func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.ClientInfo(d.TrustedProxies))
	r.Use(middleware.Recoverer(d.Log))
	r.Use(middleware.AccessLog(d.Log))
	r.Use(middleware.SecurityHeaders)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: d.CORSAllowedOrigins,
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		AllowedHeaders: []string{"Authorization", "Content-Type", middleware.RequestIDHeader, "X-CSRF-Protection"},
		ExposedHeaders: []string{middleware.RequestIDHeader},
		// Credentials are needed for the dashboard's HttpOnly refresh cookie. Origins
		// are an explicit allowlist (wildcards are rejected by config validation).
		AllowCredentials: true,
		MaxAge:           600,
	}))
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			req.Body = http.MaxBytesReader(w, req.Body, maxRequestBody)
			next.ServeHTTP(w, req)
		})
	})

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		httpx.Error(w, req, d.Log, apperror.New(apperror.CodeNotFound, "Resource not found"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		httpx.Error(w, req, d.Log, apperror.New(apperror.CodeMethodNotAllowed, "Method not allowed"))
	})

	r.Get("/livez", d.Health.Live)
	r.Get("/readyz", d.Health.Ready)

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", d.Health.Ready)
		if d.API != nil && d.Auth != nil {
			mountAPI(api, d.API, d.Auth, d.Meetings, d.Recordings, d.Events)
		}
	})
	return r
}

func mountAPI(api chi.Router, h *handler.API, authn middleware.Authenticator, mh *handler.Meetings, rh *handler.Recordings,
	eh *handler.MeetingEvents) {
	// ---- public -------------------------------------------------------------------
	api.Post("/auth/admin/login", h.AdminLogin)
	api.Post("/auth/admin/refresh", h.AdminRefresh)
	api.Post("/auth/admin/invitations/accept", h.AcceptInvitation)
	api.Post("/auth/admin/password-reset/request", h.RequestPasswordReset)
	api.Post("/auth/admin/password-reset/confirm", h.ConfirmPasswordReset)
	api.Post("/auth/admin/email-change/confirm", h.ConfirmEmailChange)
	api.Post("/auth/user/login", h.UserLogin)
	api.Post("/auth/user/refresh", h.UserRefresh)
	api.Get("/links/{linkCode}", h.ResolveLink)
	if mh != nil {
		// Authenticated by the LiveKit webhook signature, not by a user session.
		api.Post("/webhooks/livekit", mh.Webhook)
	}
	if rh != nil {
		// Authenticated by a short-lived signed URL issued by /download-url (an
		// <audio> element cannot send an Authorization header).
		api.Get("/recordings/{recordingId}/content", h.WithID("recordingId", rh.Content))
	}
	if eh != nil {
		// Authenticated by a single-use ticket from POST /meetings/events/ticket
		// (EventSource cannot send an Authorization header).
		api.Get("/meetings/events", eh.Events)
	}

	// ---- authenticated ---------------------------------------------------------------
	api.Group(func(a chi.Router) {
		a.Use(middleware.RequireAuth(authn))

		// Allowed while a temporary password is still in use.
		a.Get("/me", h.Me)
		a.With(middleware.RequireKind(auth.KindAdmin)).Post("/auth/admin/logout", h.Logout)
		a.With(middleware.RequireKind(auth.KindAdmin)).Post("/auth/admin/change-password", h.ChangePassword)
		a.With(middleware.RequireKind(auth.KindUser)).Post("/auth/user/logout", h.Logout)
		a.With(middleware.RequireKind(auth.KindUser)).Post("/auth/user/change-password", h.ChangePassword)

		// Everything else requires a changed password.
		a.Group(func(full chi.Router) {
			full.Use(middleware.RequirePasswordChanged)

			// Admin-table principals (Super Admin and Admin).
			full.Group(func(ad chi.Router) {
				ad.Use(middleware.RequireKind(auth.KindAdmin))

				ad.Get("/admins", h.ListAdmins)
				ad.Post("/admins", h.CreateAdmin)
				ad.Get("/admins/{adminId}", h.WithID("adminId", h.GetAdmin))
				ad.Patch("/me/profile", h.UpdateOwnAdminProfile)
				ad.Post("/me/email-change", h.RequestEmailChange)
				ad.Post("/admins/{adminId}/deactivate", h.WithID("adminId", h.SetAdminActive(false)))
				ad.Post("/admins/{adminId}/activate", h.WithID("adminId", h.SetAdminActive(true)))
				ad.Post("/admins/{adminId}/reset-password", h.WithID("adminId", h.ResetAdminPassword))
				ad.Get("/admins/{adminId}/retention-policy", h.WithID("adminId", h.GetAdminRetention))
				ad.Put("/admins/{adminId}/retention-policy", h.WithID("adminId", h.SetAdminRetention))

				ad.Get("/users", h.ListUsers)
				ad.Post("/users", h.CreateUser)
				ad.Get("/users/{userId}", h.WithID("userId", h.GetUser))
				ad.Patch("/users/{userId}", h.WithID("userId", h.UpdateUser))
				ad.Delete("/users/{userId}", h.WithID("userId", h.DeleteUser))
				ad.Post("/users/{userId}/deactivate", h.WithID("userId", h.SetUserActive(false)))
				ad.Post("/users/{userId}/reactivate", h.WithID("userId", h.SetUserActive(true)))
				ad.Post("/users/{userId}/reset-password", h.WithID("userId", h.ResetUserPassword))
				ad.Get("/users/{userId}/access-link", h.WithID("userId", h.GetAccessLink))
				ad.Post("/users/{userId}/access-link", h.WithID("userId", h.EnsureAccessLink))

				ad.Get("/retention-policy", h.GetOwnRetention)
				ad.Put("/retention-policy", h.SetOwnRetention)

				ad.Get("/audit-logs", h.AuditLogs)
				ad.Get("/admin-notifications", h.AdminNotifications)
				ad.Post("/admin-notifications/{notificationId}/read", h.MarkAdminNotificationRead())
				ad.Post("/admin-notifications/{notificationId}/unread", h.MarkAdminNotificationUnread())
			})
			if mh != nil {
				mountMeetings(full, mh)
			}
			if rh != nil {
				mountRecordings(full, h, rh)
			}
			if eh != nil {
				full.With(middleware.RequireKind(auth.KindUser)).Post("/meetings/events/ticket", eh.IssueTicket)
			}
		})
	})
}

// mountMeetings registers Phase 6 routes. Role checks are repeated in the
// services; RequireKind here keeps Users and Admins on their own endpoints.
func mountMeetings(r chi.Router, mh *handler.Meetings) {
	id := func(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
		return mh.API.WithID("meetingId", fn)
	}
	r.Get("/meetings/current", mh.Current)

	r.Group(func(ad chi.Router) {
		ad.Use(middleware.RequireKind(auth.KindAdmin))
		ad.Get("/meetings", mh.List)
		ad.Post("/meetings", mh.Start)
		ad.Get("/meetings/{meetingId}", id(mh.Get))
		ad.Post("/meetings/{meetingId}/end", id(mh.End))
		ad.Post("/meetings/{meetingId}/host-token", id(mh.HostToken))
		ad.Get("/meetings/{meetingId}/participants", id(mh.Participants))
		ad.Post("/meetings/{meetingId}/participants/{userId}/mute", mh.SetUserMute(true))
		ad.Post("/meetings/{meetingId}/participants/{userId}/unmute", mh.SetUserMute(false))
		ad.Post("/meetings/{meetingId}/mute-all", id(mh.SetGlobalMute(true)))
		ad.Post("/meetings/{meetingId}/unmute-all", id(mh.SetGlobalMute(false)))
	})

	r.Group(func(u chi.Router) {
		u.Use(middleware.RequireKind(auth.KindUser))
		u.Post("/meetings/{meetingId}/join", id(mh.Join))
		u.Post("/meetings/{meetingId}/leave", id(mh.Leave))
		u.Post("/meetings/{meetingId}/ptt/start", id(mh.PTTStart))
		u.Post("/meetings/{meetingId}/ptt/renew", id(mh.PTTRenew))
		u.Post("/meetings/{meetingId}/ptt/stop", id(mh.PTTStop))
	})
}

// mountRecordings registers the recording library routes. Visibility (own
// tenant, own PTT for Users) is enforced in RecordingService; Users can never
// delete server recordings.
func mountRecordings(r chi.Router, h *handler.API, rh *handler.Recordings) {
	id := func(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
		return h.WithID("recordingId", fn)
	}
	r.Get("/recordings", rh.List)
	r.Get("/recordings/{recordingId}", id(rh.Get))
	r.Post("/recordings/{recordingId}/download-url", id(rh.DownloadURL))
	r.With(middleware.RequireKind(auth.KindAdmin)).Delete("/recordings/{recordingId}", id(rh.Delete))
}
