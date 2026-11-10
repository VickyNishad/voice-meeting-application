# Business rules register

Source of truth for product rules, derived from the Master Development Prompt and ADRs. Each rule
has a stable ID for traceability to tests. "Enforced at" lists the layers that enforce it.

Status: ✅ enforced and tested · 🧱 schema enforced/tested, service pending · 🔬 PoC evidence only · 📝 specified, pending implementation · ⏳ partially pending

## Accounts

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-ACC-01 | Roles are exactly SUPER_ADMIN, ADMIN, USER; Admin = Host | DB check, auth | 🧱 |
| BR-ACC-02 | Admin username and email are unique (case-insensitive) | DB unique (citext) | 🧱 |
| BR-ACC-03 | No public registration of Admins or Users; first Super Admin only via `cmd/bootstrap` (refuses if one exists) | API (no endpoint), bootstrap | ✅ (route parity test; manual bootstrap check) |
| BR-ACC-04 | An Admin's role never changes | DB trigger | 🧱 |
| BR-ACC-05 | Every User belongs to exactly one regular ADMIN, never a Super Admin; ownership never changes | DB FK + triggers | 🧱 |
| BR-ACC-06 | User ID is generated (`USR100001`…, letters and digits; ADR-0007), globally unique, stable; login also accepts the old `USR-100001` form | DB sequence + trigger | 🧱 |
| BR-ACC-07 | Mobile number unique per Admin, not globally | DB `UNIQUE(admin_id, mobile_number)` | 🧱 |
| BR-ACC-08 | New Users are ACTIVE immediately and must change the temporary password at first login | DB default, auth gate | ✅ (`TestAPI_TemporaryPasswordGate…`, harness `readyUser`) |
| BR-ACC-09 | Deactivation blocks login, joining and the access link, and preserves all data | service, auth | ✅ login/refresh/token; ⏳ join (Phase 6) |
| BR-ACC-10 | Reactivation restores the same User ID, password and access link | service | ✅ (`TestAPI_DeactivationBlocksAndReactivationRestores`) |
| BR-ACC-11 | Only Super Admin permanently deletes Users; audited anonymisation (`Deleted User`), credentials/link/sessions/devices/notifications removed, User ID never reused, history kept (ADR-0002 §4) | service, DB checks | ✅ (`TestAPI_PermanentDeletion…`) |
| BR-ACC-12 | Users cannot edit their profile or reset their own password | route groups + service roles | ✅ (`TestAPI_UsersCannotUseAdminEndpoints`) |
| BR-ACC-13 | Only the owning Admin updates User profiles (not Super Admin); display name and mobile mandatory; email optional | service | ✅ (`TestAPI_ProfileUpdateOwningAdminOnly`) |
| BR-ACC-14 | Mobile numbers (Users and Admins) must be Indian mobiles (10 digits starting 6–9), stored as `+91…` (ADR-0007) | service + DB check | ✅ (`TestNormalizeIndianMobile`, `TestUsers_MobileMustBeIndian`, `TestMigration15_…`) |
| BR-ACC-15 | Admin profile: display name and email mandatory; mobile (Indian, ADR-0007) and organization optional; username/status managed by Super Admin; role immutable (ADR-0004) | service + DB checks | ✅ (`TestAPI_AdminProfileSelfService`, `TestAPI_SuperAdminManagesUsernamesNotProfiles`) |
| BR-ACC-16 | Admin email changes take effect only after verification of the new address; current address is notified | service | ✅ (`TestAPI_AdminEmailChangeRequiresVerification`, `TestAPI_EmailChangeLosesRaceToAnotherAccount`) |

## Authentication

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-AUTH-01 | User ID + password login works without context | service | ✅ |
| BR-AUTH-02 | Users sign in with User ID + password only; mobile login removed (2026-11-08). The access link is an entry point, never a credential | handler rejects MOBILE / linkCode; no mobile lookup exists | ✅ (`TestAPI_UserLoginIsUserIDOnly`, `login_page_test.dart`) |
| BR-AUTH-03 | Access links are entry points, never credentials; contain no passwords or LiveKit tokens | URL contains only a 128-bit code; password always required | ✅ |
| BR-AUTH-04 | One permanent access link per User | DB unique | 🧱 |
| BR-AUTH-05 | Login failures do not reveal whether an account, mobile number or link exists | service (dummy hash, uniform error) | ✅ (`TestAPI_LoginFailuresAreIndistinguishable…`) |
| BR-AUTH-06 | Reset/invitation tokens are single-use, expiring and stored only as hashes | DB, service | ✅ (`TestAPI_InvitationFlow`, `TestAPI_EmailPasswordReset`) |
| BR-AUTH-07 | All password resets and logins (success and failure) are audited; brute force is rate limited | service, Redis | ✅ (`TestAPI_LoginRateLimit`, audit assertions) |
| BR-AUTH-08 | Passwords (all roles) are exactly 6 letters or digits when set, changed or reset; temporary passwords are generated to match; existing longer passwords keep working until changed (ADR-0007) | service | ✅ (`TestPasswordPolicy`, `TestAPI_TemporaryPasswordGate…`) |

## Tenant isolation

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-TEN-01 | Admin A can never access Admin B's Users, meetings, recordings, notifications or audit logs | service scope + DB composite FKs | ✅ Users, access links, retention, audit logs (`TestAPI_TenantIsolationAdminAvsAdminB`, mutation-tested); ⏳ meetings/recordings |
| BR-TEN-02 | Cross-tenant references cannot be stored | DB composite FKs | ✅ (`TestTenantIsolation_CompositeForeignKeys`) |
| BR-TEN-03 | Out-of-scope resources return 404 | service | ✅ |
| BR-TEN-04 | Frontend-supplied role / admin / user IDs are never trusted | Principal from verified token only; `adminId` filter honoured only for Super Admin | ✅ (`TestAPI_StrictRequestHandling`, `?adminId=` test) |

## Retention (ADR-0001 §2, §7)

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-RET-01 | Each Admin explicitly configures `retention_days`; there is no default | DB (no default), API | 🧱 |
| BR-RET-02 | **A valid, ACTIVE retention policy is mandatory before an Admin can start a meeting** | DB trigger (`meetings_retention_policy_active`) + service limit check | 🧱 (`TestMeetings_RequireRetentionPolicy`) |
| BR-RET-03 | Missing/inactive policy → `409 RETENTION_POLICY_REQUIRED`; policy outside current limits → `409 RETENTION_POLICY_INVALID` | meeting service (Phase 6), API contract; `GET /retention-policy` reports `configured`/`valid` | 🧱 (state ✅ `TestAPI_RetentionLimitsMakeExistingPolicyInvalid`; 409 in Phase 6) |
| BR-RET-04 | Super Admin cannot bypass the gate (cannot start meetings, cannot own policies) | DB triggers, API roles | 🧱 (`TestMeetings_SuperAdminCannotBypass…`) |
| BR-RET-05 | The gate is atomic with respect to concurrent policy changes | DB `FOR SHARE` in trigger | ✅ (`TestMeetings_RetentionGateIsAtomicUnderConcurrentPolicyChange`) |
| BR-RET-06 | A policy is validated before it becomes active (technical range always; legal limits when configured) | DB check + domain `retention.CheckDays` | 🧱 / ✅ unit |
| BR-RET-07 | Policy updates never change the expiry of existing recordings | DB: immutable versions, immutable `expires_at` | ✅ (`TestRecordings_ExpiryDerivedFromMeetingPolicyAndImmutable`) |
| BR-RET-08 | A meeting's recordings all follow the policy version in force when the meeting started | DB trigger | ✅ |
| BR-RET-09 | One retention duration applies equally to complete and PTT recordings | DB (single policy per meeting) | 🧱 |
| BR-RET-10 | The owning Admin configures its policy; Super Admin may view and change any Admin's policy with a mandatory reason, audited (old/new/reason/actor/time), Admin notified in-app and by email (ADR-0002 §1) | service + DB check | ✅ (`TestAPI_RetentionPolicyByAdminAndSuperAdmin`, `TestRetention_SuperAdminChangeRequiresReason`) |
| BR-RET-11 | Expired recordings are deleted automatically and the deletion is audited; auto-delete cannot be disabled | worker | 📝 |
| BR-RET-12 | No legal min/max until legal review; limits are configurable (`RETENTION_MIN_DAYS`/`MAX_DAYS`) | config + domain | ✅ unit |
| BR-RET-13 | Admin Dashboard shows a clear message and guides the Admin to configure the policy when it is missing or invalid | Admin Dashboard | 📝 (Phase 4) |

## Meetings and audio

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-MTG-01 | Instant meetings only | API | 📝 |
| BR-MTG-02 | One active (LIVE/ENDING) meeting per Admin; many Admins concurrently | DB partial unique index | ✅ (`TestMeetings_OneActiveMeetingPerAdminUnderConcurrency`) |
| BR-MTG-03 | Capacity 300 Users + 1 Host; 301st gets `MEETING_FULL`; no waitlist; freed slots reusable | Redis atomic admission + LiveKit limit | 📝 |
| BR-MTG-04 | Meeting status only moves forward (LIVE → ENDING → ENDED) | DB trigger | ✅ |
| BR-MTG-05 | Users join only their owning Admin's LIVE meeting | service + DB composite FK | 🧱 / 📝 |
| BR-MTG-06 | Users hear the Host only; never other Users — **server-enforced, no client trust** | LiveKit grants (split rooms, ADR-0003 Proposed) | 🔬 PoC evidence: single room ❌, split rooms ✅ (E9); not implemented; capacity unmeasured |
| BR-MTG-07 | PTT is press-and-hold only; mute on release, background, disconnect, error, meeting end | User App | 📝 |
| BR-MTG-08 | Host mute (individual/global) is server-enforced, survives reconnect, and cannot be overridden | LiveKit `UpdateParticipant` + `meeting_user_mutes` | 🔬 PoC evidence ✅ (E9 V4); 🧱 schema; implementation Phase 6 |
| BR-MTG-09 | Host participant removal is out of scope | — | n/a |
| BR-MTG-10 | ~~A configurable recording-consent notice is shown before joining~~ **Changed 2026-11-10 (product decision):** joining is fully automatic and never gated; the configurable recording notice is shown informationally on the PTT screen. Consent is handled separately from joining — see BR-REC-08 | API + User App | 📝 |
| BR-MTG-11 | Users join their own Admin's LIVE meeting automatically (no join button): SSE meeting events with polling fallback; automatic rejoin after network loss; no duplicate joins | API (SSE, tenant-scoped) + User App | 📝 |

## Recordings

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-REC-01 | One COMPLETE recording per meeting | DB partial unique | ✅ |
| BR-REC-02 | One PTT recording per PTT segment, containing Host + that User only | DB unique + pipeline (PoC) | 🧱 / 📝 |
| BR-REC-03 | PTT recordings accessible to that User, the owning Admin and Super Admin | service | 📝 |
| BR-REC-04 | Users never access COMPLETE recordings or other Users' recordings | service + API | 📝 |
| BR-REC-05 | Users cannot delete server-side recordings; Admin/Super Admin can with confirmation and audit | API roles, DB check | 🧱 / 📝 |
| BR-REC-06 | Deleted recordings cannot be restored | DB trigger | ✅ |
| BR-REC-07 | Storage paths are never exposed; downloads use time-limited URLs | API | 📝 |
| BR-REC-08 | A User's participation (PTT segments, their voice in complete recordings) must not be recorded until the legally approved consent requirement is satisfied. The mechanism is not defined yet (legal blocker L-1); the recording pipeline (Phase 7) must enforce it and must not invent one. Joining a meeting does not imply consent | Recording pipeline | ⏳ blocked on legal |

## Notifications

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-NOT-01 | Push only to ACTIVE Users of the meeting's owning Admin | worker + DB composite FK | 🧱 / 📝 |
| BR-NOT-02 | In-app history kept 30 days; read/unread tracked separately from push delivery | worker, DB | 🧱 / 📝 |
| BR-NOT-03 | Tapping Meeting Started validates login, status, ownership, meeting status, capacity, then joins directly — never silently in the background | User App + API | 📝 |

## Audit

| ID | Rule | Enforced at | Status |
|---|---|---|---|
| BR-AUD-01 | Audit logs are append-only | DB triggers | ✅ (`TestAuditLogs_AppendOnly`) |
| BR-AUD-02 | Audit logs never contain passwords, tokens or reset links | service review + tests | 📝 |
