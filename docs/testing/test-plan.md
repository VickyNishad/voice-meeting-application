# Test plan

Updated: 2026-11-08 (ADR-0005, Phase 4 dashboard, E1/E2/E6).

## 1. Levels

| Level | Location | Runs against | Command |
|---|---|---|---|
| Unit | `backend/internal/**/_test.go`, `backend/api` | nothing external | `go test ./...` |
| Race | same | nothing external | `go test -race ./...` (Linux container on Windows) |
| Contract | `backend/api/openapi_test.go` | spec + real router | part of `go test ./...` |
| Schema integration | `backend/tests/integration/schema_test.go` | real PostgreSQL (throwaway DB) | `go test -tags=integration ./tests/integration/...` |
| API integration | `backend/tests/integration/api_test.go` | production wiring + real PostgreSQL + Redis | same |
| PoC experiments | `poc/audio-routing`, `poc/capacity`, `poc/recording`, `poc/ptt-grant`, `poc/egress-latency`, `poc/recorder-bench`, `poc/recording-failures` | real LiveKit (+ ffmpeg) | see `poc/README.md` |
| Flutter unit/widget | `admin-dashboard/test` (34), `user-app/test` (14) | fake HTTP backend (real envelope shapes) | `flutter test` |
| Dashboard live contract | `admin-dashboard/test/live` | real backend on a throwaway DB | `bash admin-dashboard/tool/run-live-test.sh` |
| E2E / device / load | — | — | **not yet built** (Phases 5–8) |

Integration tests create a fresh `vmtest_*` database, apply all migrations, isolate Redis keys with
a random prefix, and drop the database afterwards.

## 2. Critical security tests (Master Prompt §22)

| Requirement | Status | Evidence |
|---|---|---|
| Admin A cannot access Admin B's Users | ✅ | `TestAPI_TenantIsolationAdminAvsAdminB` (9 endpoints → 404; list/filter; audit log) — mutation-tested |
| Admin A cannot access Admin B's meetings | 🧱 schema only | `TestTenantIsolation_CompositeForeignKeys`; API in Phase 6 |
| Admin A cannot access Admin B's recordings | 🧱 schema only | composite FKs; API in Phase 7 |
| User A cannot access User B's recordings | ⏳ | Phase 7 |
| Deactivated Users cannot log in / join | ✅ login, refresh, token; ⏳ join | `TestAPI_DeactivationBlocksAndReactivationRestores` |
| User cannot bypass Host mute | ✅ at SFU level (PoC); ✅ backend (DB-enforced) | E9 V4; `TestPTT_ValidationDeniesGrant`, `TestPTT_TerminatingEventsCloseAndRevoke`, `TestPTT_MuteRacingGrantIsSerialised` |
| User cannot publish without a server-granted press (ADR-0005) | ✅ SFU (PoC P1, P3, P4); ✅ backend core; ⏳ HTTP + Flutter (Phase 6) | `poc/ptt-grant`; `TestPTT_*` (20 integration tests incl. subtests); `TestOpenAPI_PTTIsServerEnforced` |
| Refreshed LiveKit token cannot be replayed to publish | ❌ without guard (P6, confirmed bypass); ✅ with in-room lease guard (P7, local); ✅ guard logic (`TestPTT_GuardRevokesPublishWithoutLease`) | risk T-16; race margin with real latency open (G-PTT-4) |
| PTT fails closed (DB, Redis, LiveKit grant failure/timeout) | ✅ | `TestPTT_RedisFailureFailsClosed`, `TestPTT_DatabaseFailureFailsClosed`, `TestPTT_GrantFailureNeverLeavesPermission` |
| User cannot publish audio to another User | ✅ split-room design (PoC, 3 Users and 300 Users with 10 modified clients); ❌ single-room design | E9 V1 (fails) / V3 (passes); capacity C1–C3 (0 leaked packets) |
| PTT recording isolation (Host + that User only) | ✅ small scale (exact packet attribution) | `poc/recording` — `docs/poc/recording-results.md` |
| 300 Users + 1 Host, simultaneous PTT | ✅ local hardware, requires UDP port range | `docs/poc/capacity-benchmark.md` C1–C3 |
| User cannot access complete meeting recordings | ⏳ | Phase 7 |
| Users cannot call Admin endpoints | ✅ | `TestAPI_UsersCannotUseAdminEndpoints` |
| Temporary password blocks all other actions | ✅ | `TestAPI_TemporaryPasswordGateAndPasswordChangeRevokesSessions` |
| Revoked sessions stop working immediately | ✅ | same + `TestAPI_AdminLifecycleBySuperAdmin` |
| Refresh-token theft detection | ✅ | `TestAPI_RefreshRotationAndReuseDetection` |
| Login brute-force protection | ✅ | `TestAPI_LoginRateLimit` |
| No account enumeration via login | ✅ | `TestAPI_LoginFailuresAreIndistinguishableAndAudited` |
| Mobile login never resolves across tenants | ✅ | `TestAPI_MobileLoginResolvesOnlyWithinLinkAdmin` |
| Secrets never in audit/logs | ✅ partial | audit metadata scan in login test; manual log review |
| Client cannot spoof IP via X-Forwarded-For | ✅ | `TestClientInfo_ForwardedForOnlyFromTrustedProxies` |
| alg=none / forged / expired JWT rejected | ✅ | `TestTokens_Rejections` |

## 3. Business-rule coverage (Phase 3 decisions)

| Rule | Test |
|---|---|
| Retention gate (DB, atomic, no Super Admin bypass) | `TestMeetings_*` (schema) |
| Super Admin retention change: reason, audit old/new/reason/actor, Admin notified in-app + email | `TestAPI_RetentionPolicyByAdminAndSuperAdmin` |
| New limits make existing policy invalid | `TestAPI_RetentionLimitsMakeExistingPolicyInvalid` |
| Expiry never recalculated | `TestRecordings_ExpiryDerivedFromMeetingPolicyAndImmutable` |
| Profile update owner-only; email optional/clearable; mandatory fields | `TestAPI_ProfileUpdateOwningAdminOnly` |
| Indian mobile + admin-wise uniqueness | `TestAPI_UserCreationIndianMobileAndAdminWiseMobileUniqueness`, `TestUsers_MobileMustBeIndian`, `TestNormalizeIndianMobile` |
| Permanent deletion (anonymise, revoke, delete PTT incl. object, keep complete, no ID reuse, audit) | `TestAPI_PermanentDeletionAnonymisesAndDeletesPTTRecordingsOnly` |
| Invitation and email reset flows (single-use, expiry, sessions revoked) | `TestAPI_InvitationFlow`, `TestAPI_EmailPasswordReset` |
| Admin profile self-service; role/status/username/email not editable via profile (ADR-0004) | `TestAPI_AdminProfileSelfService`, `TestAdmins_ProfileConstraints` |
| Admin email change only after verification; old address notified; race with another account → 409 | `TestAPI_AdminEmailChangeRequiresVerification`, `TestAPI_EmailChangeLosesRaceToAnotherAccount` |
| Super Admin manages usernames (audited old/new), not profiles | `TestAPI_SuperAdminManagesUsernamesNotProfiles` |
| PTT idempotency (duplicate start/stop, concurrent duplicates grant once, stale/cancelled sequences never grant) | `TestPTT_IdempotencyAndOrdering`, `TestPTT_ConcurrentDuplicateStartsGrantOnce` |
| PTT abandoned-press recovery (lease expiry), renewal, rapid presses, simultaneous Users, rate limit | `TestPTT_AbandonedPressExpiresAndRenewExtends`, `TestPTT_RapidRepeatedPressesEndRevoked`, `TestPTT_SimultaneousUsers`, `TestPTT_StartRateLimited` |
| PTT revoke retries; delayed revoke never cuts off a newer press; lost release superseded | `TestPTT_StopRevokeFailureIsRetried`, `TestPTT_OutboxDoesNotRevokeNewerLease`, `TestPTT_NewPressSupersedesLostRelease` |
| Authoritative PTT timestamps (granted_at ≤ ended_at, immutable after end) | `TestPTT_StartGrantsStopRevokesWithAuthoritativeTimes`, `TestPTT_DatabaseRefusesInvalidOpenSegments` |

## 4. Test-quality checks performed

- **Mutation test:** removing the tenant filter from `UserRepo.Get` made
  `TestAPI_TenantIsolationAdminAvsAdminB` fail on exactly the affected endpoints.
- **Contract drift test:** removing a documented path made
  `TestOpenAPI_EveryServedRouteIsDocumented` fail.
- E9 repeated 3× with identical outcomes.

## 5. Not yet covered (planned)

Meetings/admission race tests (300 slots), LiveKit token minting, webhook verification, recording
pipeline (E1–E8), notifications delivery, Flutter integration/device tests, PTT HTTP handlers + LiveKit
adapter + worker loops (Phase 6), PTT latency gates G-PTT-1…4, PTT interaction and
background/reconnect tests, load/capacity tests, end-to-end browser tests.

## 6. Admin Dashboard (Phase 4)

| Behaviour | Test |
|---|---|
| Access token attached; public endpoints unauthenticated; empty query params dropped | `api_client_auth_test.dart` |
| 401 → single shared refresh → retry; failed refresh ends the session; 403 never refreshes | `api_client_auth_test.dart` |
| Signed-out redirect keeps the target; temporary password forces change-password; no open redirect after login; role-gated routes | `router_redirect_test.dart` (mutation-checked) |
| Email-link token read from the URL fragment | `router_redirect_test.dart` |
| Login error shows backend message + request reference | `dashboard_flows_test.dart` |
| Role-based navigation (Super Admin vs Admin), Super Admin cannot create Users | `dashboard_flows_test.dart` (mutation-checked) |
| Retention gate guidance (missing / invalid / active); Super Admin change requires reason; limits enforced in the form | `dashboard_flows_test.dart` |
| Create User: backend field errors shown on the field; access link shown once | `dashboard_flows_test.dart` |
| Permanent delete needs typed User ID + reason; sends exactly those | `dashboard_flows_test.dart` |
| Session expiry returns to login with an explanation | `dashboard_flows_test.dart` |
| Real backend: SA→Admin→forced password change→retention→Users→SA retention change→notification→profile→audit→delete | `test/live/live_backend_test.dart` |

## 7. Phase 6 — meetings, server-enforced PTT, dashboard cookie sessions

Database for all integration tests: TEST_DATABASE_URL (hosted Neon; throwaway `vmtest_*` databases, product decision 2026-11-08).

| Behaviour | Test | Level |
|---|---|---|
| Start requires retention policy; Super Admin cannot start; both rooms created; one active meeting | `TestMeetings_StartRequiresRetentionAndCreatesBothRooms` | API + fake SFU |
| LiveKit failure at start → 503, no meeting | `TestMeetings_StartRollsBackWhenLiveKitIsDown` | API + fake SFU |
| User tokens never carry publish; TALK no subscribe; Host grants; per-session identity; re-join reuses session | `TestMeetings_TokensNeverCarryUserPublishPermission` (mutation-checked) | API (decoded JWTs) |
| Tenant isolation (404) and role separation for every meeting/PTT endpoint | `TestMeetings_TenantIsolationAndRoles` | API |
| PTT through the API: grant, idempotent retry, renew, stop revokes, validation, grant fails if not in TALK room | `TestMeetings_ServerEnforcedPTTThroughTheAPI` | API + fake SFU |
| Host mute revokes and blocks (survives re-join); unmute grants nothing; global mute revokes all | `TestMeetings_HostAndGlobalMuteRevokeAndBlock` | API + fake SFU |
| Meeting end closes sessions, leases and rooms | `TestMeetings_EndClosesSessionsLeasesAndRooms` | API + fake SFU |
| Deactivation removes the User from both rooms; lease ACCOUNT_DEACTIVATED | `TestMeetings_DeactivationDisconnectsFromLiveKit` | API + fake SFU |
| Forged webhook rejected; unknown identity removed; publisher without lease revoked + audited; reconciler; participant_left closes session | `TestMeetings_WebhooksAndReconcilerRemoveStaleAccess` | API + fake SFU |
| Capacity under 8 concurrent joins (max 3) | `TestMeetings_CapacityIsEnforcedUnderConcurrency` (mutation-checked) | API |
| Lease-expiry worker revokes an abandoned press | `TestMeetings_LeaseExpiryWorkerRevokesAbandonedPress` | app.Run + fake SFU |
| Lease index: indexed before grant, removed on stop, fast revoke, stale index restores grant, Redis down → no grant | `TestPTT_LeaseIndexFastPathAndRecovery`, `TestPTT_LeaseIndexUnavailableFailsClosed` | service + Redis |
| Real SFU: publish without grant refused; 15 PTT cycles; Host mute stops a client that keeps sending; refreshed-token replay vs guard; end deletes rooms; latency | `TestE2E_RealLiveKitMeetingAndServerEnforcedPTT` (`-tags "integration livekit"`) | real HTTP + real LiveKit + Neon |
| Admin refresh cookie: hardened attributes, never in body, CSRF header + Origin required, rotation, reuse revokes + clears, logout clears, password change reissues, CORS | `TestAdminCookie_*` (5, CSRF mutation-checked) | API |
| Dashboard restores the session from the cookie; refresh sends CSRF header, no body, withCredentials | `session_restore_test.dart` | Flutter widget |
| API refuses an outdated schema; latest embedded version pinned | `RequireCurrentSchema`, `TestLatestVersionMatchesEmbeddedMigrations` | unit |

Not covered yet: real LiveKit-signed webhook delivery (T-23), browser-level cookie behaviour (T-19),
Flutter User App against these APIs, 300-User load with per-press grants (G-PTT-2), separate
generator machines (E2 re-run), backend deployed next to the database (T-21).
