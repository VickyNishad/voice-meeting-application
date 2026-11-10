# Authentication, authorization and tenant isolation (Phase 2 design)

Status: **Implemented in Phase 3** (except meeting/recording rows, Phases 6–7). Contract:
`backend/api/openapi.yaml` (`x-roles` per operation; route parity enforced by test).

## 1. Tokens and sessions

| Item | Design |
|---|---|
| Password hashing | argon2id (parameters tuned and benchmarked in Phase 3; target ≥ 64 MiB, ≥ 2 iterations) |
| Access token | JWT (HS256 or EdDSA), **15 min** TTL. Claims: `sub`, `typ` (`ADMIN`/`USER`), `role`, `tid` (tenant Admin ID), `sid` (session ID), `pwc` (password change required) |
| Refresh token | 256-bit random, opaque, stored as SHA-256 hash in `sessions`. Rotated on every refresh; the old token is marked `ROTATED` and linked via `replaced_by_id`. TTL: Admin 7 days, User 30 days (configurable) |
| Reuse detection | Presenting an already-rotated refresh token revokes the whole `family_id` (`REUSE_DETECTED`) and is audited |
| Revocation | Logout, password change/reset and account deactivation revoke sessions in PostgreSQL and add the session ID to a Redis deny-list until the access token's natural expiry, so revocation takes effect within one request rather than after 15 minutes |
| Per-request check | Each authenticated request verifies the JWT and the Redis session deny-list (fails closed if Redis is unavailable). Deactivation, deletion, password change/reset and logout revoke sessions in PostgreSQL **and** deny-list them, so no extra per-request account lookup is needed |
| Temporary passwords | Flag `must_change_password`; while set, every endpoint except change-password and logout returns `403 PASSWORD_CHANGE_REQUIRED` |
| Brute force | Redis fixed-window limits (atomic Lua) per IP and per identifier on all login/reset endpoints; failed attempts audited (`*.login` with outcome FAILURE) for monitoring |
| Secrets | JWT signing key, LiveKit secret, DB/Redis passwords only from environment / secret manager |

## 2. Flows

### 2.1 Admin login

> **Updated 2026-11-08 (product decision):** regular Admins sign in with a system-generated
> **User ID + password only**. Email and mobile number are never used for Admin authentication or
> recovery, and regular Admins have no email. The Super Admin's authentication is unchanged.

```
client → POST /auth/admin/login {userId, password}      (regular Admin, userId = ADM100001…)
client → POST /auth/admin/login {username, password}    (Super Admin only)
API: exactly one identifier (else 422) → rate-limit(ip, identifier)
     → userId: load ADMIN by public_admin_id │ username: load SUPER_ADMIN by username
       (an Admin's username, an email or a mobile number never matches)
     → constant-time verify (dummy hash when not found) → status must be ACTIVE
     → create session (family) → audit admin.login → {tokens, admin, mustChangePassword}
failure → 401 UNAUTHENTICATED (same response for unknown account / wrong password / inactive)
```

### 2.2 Admin creation

- Super Admin only → `POST /admins {displayName, temporaryPassword}` → the database assigns the
  unique, immutable User ID (`admins.public_admin_id`, `ADM-` + sequence; migration 000014) →
  status ACTIVE, `must_change_password=true` → audit `admin.create`. The response carries `userId`;
  the dashboard shows the User ID and the temporary password once. No email, mobile number or
  username is taken.
- Email invitations for Admins were removed (2026-11-08). The invitation mechanism remains only for
  bootstrapping the first Super Admin (`cmd/bootstrap`).

### 2.3 Admin password recovery

- **Regular Admins:** only the Super Admin resets the password: `POST /admins/{id}/reset-password`
  → server generates a temporary password returned once, sets `must_change_password`, revokes
  sessions.
- **Super Admin (unchanged):** `POST /auth/admin/password-reset/request {email}` always returns
  202; if the ACTIVE **Super Admin** matches, a single-use expiring token hash is stored and an email
  is sent (regular Admins never match). `.../confirm {token, newPassword}` sets the password, marks
  the token used and revokes all sessions.
- All variants audited (`admin.password_reset.*`). Tokens and passwords are never logged.

### 2.4 User login (ADR-0001 §1, amended 2026-11-08)

> **Updated 2026-11-08:** Users sign in with **User ID + password only**. Mobile-number login was
> removed from the User App and the backend (`method: MOBILE`, `mobileNumber` and `linkCode` are
> rejected with 422). No email, OTP, registration, self-service recovery, social or guest login.

```
{method: USER_ID, userId, password}
  → resolve users.public_user_id (globally unique) → verify → status ACTIVE
```

- All failure paths (unknown User ID, wrong password, DEACTIVATED, DELETED) return the same `401`
  after a constant-time password check, so account existence does not leak.
- The User App login screen has exactly three controls: User ID, Password, Login.
- **Access link** (`/link/<code>`): still an entry point only, never a credential. With a saved
  session (refresh token in the platform keystore on Android/iOS) the app goes straight to the
  meeting flow; without one it shows the same User ID + password screen. The web build never
  persists tokens, so on web a link opened in a new tab always shows the login screen.
- After login the app checks the owning Admin's meeting: if LIVE, the recording notice opens
  automatically (BR-MTG-10) and accepting joins; otherwise a waiting screen polls for a meeting.

### 2.5 User password recovery

No self-service. Owning Admin (or Super Admin) → `POST /users/{id}/reset-password` → one-time
temporary password returned to the Admin, `must_change_password=true`, sessions revoked, row in
`user_password_resets`, audit `user.password_reset`.

### 2.6 Deactivation / reactivation

Deactivation sets status, revokes sessions, removes the User from a live meeting (LiveKit
`RemoveParticipant`, slot released) and creates an `ACCOUNT_DEACTIVATED` notification.
Reactivation restores status only: same User ID, password and access link.

## 3. Principal and tenant scope

Every authenticated request resolves a `Principal`:

```go
type Principal struct {
    Kind    Kind      // Admin | User
    Role    Role      // SUPER_ADMIN | ADMIN | USER
    ID      uuid.UUID
    Tenant  uuid.UUID // owning Admin: self for ADMIN, users.admin_id for USER, nil for SUPER_ADMIN
}
```

Rules:

1. Role, tenant and IDs come **only** from the verified token + database, never from request bodies
   or query parameters. A client-supplied `adminId` is a *filter* honoured only for Super Admin.
2. Tenant-scoped repository methods take an explicit `Scope` (`TenantScope(adminID)` or
   `PlatformScope()` — the latter constructible only from a SUPER_ADMIN principal). There is no
   unscoped query method for tenant data.
3. Resources outside the caller's scope return **404**, not 403, so existence is not disclosed.
4. Business rules apply to every role. Super Admin's platform scope widens visibility, not the
   rules (e.g. the retention gate, ADR-0001 §7).
5. Background jobs act with `SYSTEM` identity and still operate per tenant (e.g. notification
   fan-out selects recipients by the meeting's `admin_id` only).
6. Defence in depth: composite foreign keys make cross-tenant rows impossible in PostgreSQL
   (see `02-data-model.md`).

## 4. Authorization matrix

Legend: ✅ allowed · 🏠 own tenant only · 👤 own records only · ❌ denied · 👁 read-only

| Action | Super Admin | Admin | User |
|---|---|---|---|
| Create / invite Admin | ✅ | ❌ | ❌ |
| Change an Admin's username | ✅ | ❌ | ❌ |
| Update own profile (display name, mobile, organization) | ✅ own | ✅ own | ❌ |
| Change own email (verified) | ✅ own | ✅ own | ❌ |
| Activate / deactivate Admin, reset Admin password | ✅ | ❌ | ❌ |
| List / view Admins | ✅ | ❌ | ❌ |
| Create User | ❌ | 🏠 | ❌ |
| List / view Users | ✅ | 🏠 | ❌ |
| Update User profile | ❌ (ADR-0002 §3) | 🏠 | ❌ |
| Deactivate / reactivate User | ✅ | 🏠 | ❌ |
| Reset User password | ✅ | 🏠 | ❌ |
| Permanently delete (anonymise) User — deletes their PTT recordings, keeps complete recordings | ✅ (confirmation + reason + audit) | ❌ | ❌ |
| View access link | ✅ | 🏠 | ❌ |
| Generate access link | ❌ | 🏠 | ❌ |
| View own profile | ✅ | ✅ | ✅ (read-only) |
| Configure retention policy | ✅ any Admin (reason required, audited, Admin notified — ADR-0002 §1) | 🏠 | ❌ |
| View retention policy | ✅ any Admin | 🏠 | ❌ |
| Own a retention policy / start meetings | ❌ | 🏠 | ❌ |
| Admin in-app notifications | ❌ | 👤 | ❌ |
| Resend Admin invitation | ✅ | ❌ | ❌ |
| Start meeting | ❌ | 🏠 (requires ACTIVE valid retention policy) | ❌ |
| End meeting, host token | ❌ | 🏠 | ❌ |
| View meetings / history | ✅ | 🏠 | current meeting of owning Admin |
| Join meeting | ❌ | ❌ | owning Admin's LIVE meeting, if ACTIVE and capacity allows |
| Mute / unmute User, global mute | ❌ | 🏠 (own LIVE meeting) | ❌ |
| Push-to-Talk start / renew / stop (server grants publish per press — ADR-0005) | ❌ | ❌ | 👤 own open session in a LIVE meeting of the owning Admin; denied if individually or globally muted, not ACTIVE, or not joined |
| Hold LiveKit publish permission | ❌ | Host only (LISTEN room) | only inside a granted PTT lease; never in a join token |
| Revoke a User's publish permission (mute, global mute, end) | ❌ | 🏠 (own LIVE meeting) | ❌ (system: lease expiry, guard, reconciler) |
| List / play / download COMPLETE recordings | ✅ | 🏠 | ❌ |
| List / play / download PTT recordings | ✅ | 🏠 | 👤 |
| Delete server-side recordings | ✅ (confirmation + audit) | 🏠 (confirmation + audit) | ❌ |
| Notifications history, read/unread | ❌ | ❌ | 👤 |
| Register push device | ❌ | ❌ | 👤 |
| View audit logs | ✅ | 🏠 | ❌ |
| Dashboard metrics | ✅ (platform) | 🏠 | ❌ |

Super Admin performs only the explicitly listed actions; it never acts *as* an Admin (e.g. it
cannot start a meeting, create Users or generate access links for an Admin).

## 5. Security tests

See [`docs/testing/test-plan.md`](../testing/test-plan.md) §2 for the status and evidence of every
critical security test.
