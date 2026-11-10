# ADR-0001: Initial product decisions

- Status: Accepted (item 2 provisional pending legal review; item 7 added 2026-11-07)
- Date: 2026-11-07
- Deciders: Product owner

## 1. Mobile-number login requires Admin context — Superseded 2026-11-08

> **Amendment 2026-11-08 (product owner):** mobile-number login is removed entirely (User App and
> backend). Users sign in with User ID + password only. The permanent link remains an entry point
> only — never an authentication credential; a saved session on the device lets the link skip the
> login screen. The text below is kept for history.

- User ID + Password login works independently of any context.
- Mobile Number + Password login requires a verified Admin/User context established through the
  User's permanent access link.
- The permanent link is an entry point only — never an authentication credential.
- Device context may be remembered securely on the device.
- If Admin context is unavailable, the app asks the User to log in with their User ID.
- Mobile numbers are **never** resolved globally across Admin accounts.

Consequence: the mobile-login endpoint takes a link code (or remembered context) and resolves the
User strictly within `(admin_id, mobile_number)`. Failure responses must not reveal whether a
mobile number exists.

## 2. Recording retention — Provisionally accepted

- Each Admin must explicitly configure `retention_days`. No hidden defaults.
- Automatic deletion is always enabled.
- No minimum/maximum limits until legal review; enforcement must stay configurable so limits can be
  added later without code changes to callers.
- The policy must be validated before it becomes active.
- Until configuration is complete, recordings are neither silently deleted nor treated as unlimited.

The open question raised here (meetings started before retention is configured) was resolved on
2026-11-07 — see §7.

## 3. Host participant removal — Out of scope

No removal or rejoin-blocking in the initial release. The participant/session model keeps
`leave_reason` so removal can be added later without schema redesign.

## 4. Domain and APK URLs — Accepted

`PUBLIC_BASE_URL` and `APK_DOWNLOAD_URL` are configuration placeholders. No production domain or URL
is hardcoded anywhere.

## 5. Recording consent — Accepted

A configurable placeholder consent notice (`RECORDING_CONSENT_NOTICE`) is shown before joining a
meeting. No legal wording is invented; approved text is supplied after legal review.

## 6. Repository — Accepted

Project root `D:\VoiceMeeting` (confirmed). Git initialized; architecture documentation lives in
`docs/`.

## 7. Retention policy is mandatory before starting a meeting — Accepted (2026-11-07)

Closes the gap left by §2: no recording can exist without an active retention policy.

**Decision**

- An Admin must configure `retention_days` before starting their first meeting.
- The backend rejects meeting creation when the policy is **missing** or **inactive**
  (`409 RETENTION_POLICY_REQUIRED`) or **invalid** against the currently configured limits
  (`409 RETENTION_POLICY_INVALID`).
- The Admin Dashboard shows a clear message and guides the Admin to the retention settings
  (driven by `RETENTION_POLICY_REQUIRED` / `RETENTION_POLICY_INVALID`, and pre-emptively by
  `retentionPolicyConfigured` in dashboard metrics and `GET /retention-policy`).
- Super Admin cannot bypass the requirement. Super Admin cannot start meetings and cannot own a
  policy. Super Admin may view and change any Admin's policy (audited, reason required, Admin
  notified) — see ADR-0002 §1, which supersedes the earlier read-only interpretation.
- Updating a policy never changes the retention expiry of existing recordings.

**Implementation**

- Policies are immutable versions (`recording_retention_policies`); a change supersedes the ACTIVE
  version and inserts a new one in one transaction. At most one ACTIVE version per Admin (partial
  unique index). Versions cannot be edited or deleted (triggers).
- `meetings.retention_policy_id` is `NOT NULL` with a composite FK `(admin_id, retention_policy_id)`,
  so a meeting can only reference its own Admin's policy.
- The trigger `meetings_before_insert` takes `FOR SHARE` on the policy row and requires
  `status = 'ACTIVE'`, plus an ACTIVE `ADMIN` owner. A meeting insert racing a policy change waits
  for it and is then evaluated against the committed state — it cannot slip through on a
  superseded version. Because the gate lives in the database, no code path (including Super Admin
  paths or future background jobs) can bypass it.
- The service layer additionally validates the policy value against configured limits
  (`RETENTION_MIN_DAYS` / `RETENTION_MAX_DAYS`, unset by default) inside the same transaction.
- `recordings.retention_policy_id`, `retention_days` and `expires_at` are derived by trigger from the
  meeting's policy version at insert time (`expires_at = created_at + retention_days`) and are
  immutable afterwards.

**Consequence worth noting:** a meeting that started under policy version N keeps producing
recordings that expire under version N even if the Admin changes the policy mid-meeting. This
follows directly from "do not silently change retention of existing recordings" applied at
meeting granularity and keeps one meeting's recordings consistent with each other.

**Verification:** `tests/integration/schema_test.go` — `TestMeetings_RequireRetentionPolicy`,
`TestMeetings_CannotUseAnotherAdminsPolicy`,
`TestMeetings_SuperAdminCannotBypassAndInactiveAdminCannotStart`,
`TestMeetings_RetentionGateIsAtomicUnderConcurrentPolicyChange`,
`TestRecordings_ExpiryDerivedFromMeetingPolicyAndImmutable`; contract checks in
`api/openapi_test.go`. Service-level and UI tests follow in Phases 3–4.
