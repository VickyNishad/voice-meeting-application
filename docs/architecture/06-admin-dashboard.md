# Admin Dashboard (Phase 4)

Flutter Web app in `admin-dashboard/` for Super Admins and Admins. It uses **only the backend APIs
that exist today** (see `backend/internal/server/router.go`). Meetings, recordings and dashboard
metrics are shown as disabled navigation entries until their APIs exist (Phases 6–7).

## Structure

| Layer | Location | Notes |
|---|---|---|
| HTTP client | `lib/core/network/api_client.dart` | Unwraps the response envelope; attaches the access token; on 401 performs **one** refresh shared by concurrent requests, retries once, otherwise ends the session |
| Tokens | `lib/core/auth/token_store.dart` | In-memory only (see decision D-1) |
| Models | `lib/core/models/models.dart` | Hand-written from `backend/internal/dto` |
| Repositories | `lib/features/accounts/accounts_repository.dart` | One class per API area; no UI logic |
| Session | `lib/features/auth/session_controller.dart` | Riverpod `Notifier`; login, refresh, password change, logout |
| Routing | `lib/app/router/app_router.dart` | Pure `redirectFor` rules (unit-tested) + GoRouter |
| Shell | `lib/features/shell/app_shell.dart` | Drawer (mobile) / rail (tablet) / extended rail (desktop); role-based items |
| Pages | `lib/features/*` | Overview, Admins, Users, Retention, Audit log, Notifications, Profile, auth pages |

## Features (mapped to APIs)

| Area | Super Admin | Admin | API |
|---|---|---|---|
| Sign in / out, session refresh | ✅ | ✅ | `/auth/admin/login`, `/refresh`, `/logout` |
| Forced password change (temporary password) | ✅ | ✅ | `/auth/admin/change-password` (all other routes redirect) |
| Forgot / reset password, accept invitation, verify email | ✅ | ✅ | public token endpoints; tokens read from the URL fragment |
| Overview | counts of active/pending Admins, active Users | retention gate status, active Users, unread notifications | list endpoints (`pageSize=1`) |
| Admins: list/filter, create (temporary password), invite, resend, activate/deactivate, reset password, change username | ✅ | — | `/admins…` |
| Admin retention policy (reason required, audited, Admin notified) | ✅ | — | `/admins/{id}/retention-policy` |
| Users: list/search/filter | ✅ all tenants | ✅ own | `GET /users` |
| Users: create, edit profile, generate access link | — | ✅ | `POST /users`, `PATCH /users/{id}`, `POST …/access-link` |
| Users: deactivate/reactivate, reset password, view access link | ✅ | ✅ | `…/deactivate`, `…/reactivate`, `…/reset-password`, `GET …/access-link` |
| Users: permanent delete (typed User ID + reason) | ✅ | — | `DELETE /users/{id}` |
| Own retention policy with gate guidance | — | ✅ | `/retention-policy` |
| Audit log (action, date range, paging) | ✅ platform | ✅ own tenant | `/audit-logs` |
| Admin notifications (read/unread) | — | ✅ | `/admin-notifications…` |
| Own profile; email change with password + verification | ✅ | ✅ | `/me`, `/me/profile`, `/me/email-change` |

The UI hides actions a role cannot perform, **but the backend is the authority**; hiding is only
UX. Role rules mirror `docs/architecture/03-auth-and-authorization.md` §4.

## Decisions and their rationale

- **D-1 — Tokens in memory only (pending product decision).** Storing a refresh token in
  `localStorage`/`sessionStorage` exposes it to any XSS. Consequence: a page reload requires
  signing in again. A persistent session should use an `HttpOnly; Secure; SameSite` refresh cookie
  issued by the backend — this needs a backend change and is raised as a decision.
- **D-2 — Path URLs** (`usePathUrlStrategy`). Backend emails use `/reset-password#token=…`,
  `/accept-invitation#token=…`, `/verify-email#token=…`; the token stays in the fragment (never
  sent to servers or logged). The web server must serve `index.html` for every path (deployment
  requirement, Phase 9).
- **D-3 — Secrets shown once.** Temporary passwords and new access links are shown in a
  non-dismissible dialog with a copy button and never stored.
- **D-4 — Destructive actions** require confirmation; permanent deletion additionally requires the
  typed User ID and a reason, and its wording states that complete meeting recordings are kept.
- **D-5 — No invented legal text.** Retention guidance explains the technical gate only; consent
  wording and limits remain legal items (docs/risks.md L-1, L-2).

## Extension points for later phases

- Navigation entries `/meetings` and `/recordings` exist (disabled). Adding them means adding
  repositories + pages and enabling the `NavItem`; the shell and router need no structural change.
- Recording playback/download will use short-lived signed URLs from the backend; the dashboard
  never builds storage URLs.

## Tests

`flutter test` (34 tests): API client auth/refresh behaviour, redirect rules (including
open-redirect protection and fragment tokens), and widget flows against a fake HTTP backend that
returns real envelope shapes (login errors, forced password change, role-based navigation, user
creation with field errors, deletion safeguards, retention validation, session expiry).
Mutation-checked: removing the role gate fails both the redirect and navigation tests.

**Verified against the real backend:** `tool/run-live-test.sh` drives the real repositories and models
through the full Super Admin → Admin → User flow on a throwaway local database (passes).

**Not yet verified:** the dashboard UI in a real browser against a live backend, accessibility audit
with a screen reader, and visual review on real devices.
