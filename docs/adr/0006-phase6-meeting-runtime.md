# ADR-0006: Phase 6 meeting runtime, PTT integration and dashboard sessions

- Status: Accepted for Phase 6 implementation (product owner approval of Phase 6, 2026-11-08).
  **Not production-ready** — see "Readiness" below.
- Date: 2026-11-08
- Related: ADR-0003 (split rooms), ADR-0005 (server-enforced PTT), risks T-16, T-19, T-21

## Decisions made during implementation

| # | Decision | Reason / evidence |
|---|---|---|
| 1 | **Rooms are created inside the meeting-start transaction**; if LiveKit fails the start fails with 503 and no meeting exists. | No meeting without rooms; tested (`TestMeetings_StartRollsBackWhenLiveKitIsDown`). |
| 2 | **LiveKit identity per participant session** (`user:<participantId>`); Host `host:<adminId>`; guard `guard:<meetingId>`. A re-join while a session is open reuses it. | An old or replayed token's identity never matches a newer session; reconciler/guard remove unknown identities. |
| 3 | **Admission is a PostgreSQL advisory lock per meeting + count of open sessions** (not the Redis slot set in the Phase 2 design). | Strongly consistent with the sessions table, no drift reconciler needed, and does not contend with the row locks PTT holds during grants. Mutation test: without the lock 8 Users entered a 3-seat meeting. |
| 4 | **Host mute / global mute revoke at the SFU inside the mute transaction**, after the mute row is written (its trigger already waited for any in-flight grant). Commit failure leaves the User revoked but not muted (fail closed). | E2E: mute → silence went from 1.65 s to 0.77–1.1 s on Neon. |
| 5 | **In-room lease guard runs in the backend process** (hidden participant per room, no media subscription) until it is merged into the recorder in Phase 7. | Recorder does not exist yet; the guard is required now (ADR-0005 §4). |
| 6 | **Lease index in Redis** (identity → TTL), written before every grant, refreshed on renew, removed when a lease ends. The guard revokes an unindexed TALK publisher immediately (one local lookup) and then verifies in the database; a stale index restores a legitimate grant. Redis failure ⇒ no grant. | E2E against real LiveKit with Neon: replayed refreshed token 43 → **0** packets once the fast path ran before any database query. |
| 7 | **Webhooks** (`participant_joined`, `track_published`, `participant_left`) are signature-verified and feed the same enforcement path; **reconciler** every 15 s (configurable). | Defence in depth; webhooks are not trusted alone. |
| 8 | **Single-query PTT state reads** (start: 9 → 5 database round trips; stop: 8 → 5). Same checks, same transaction, same locks. | Every query is a full database round trip (~90 ms to Neon from this machine). |
| 9 | **API refuses to start against an outdated schema** (`database.RequireCurrentSchema`). | The containerised API previously started on schema 12 and failed only in background workers. |
| 10 | **Dashboard sessions:** refresh token only in `vm_admin_refresh` (HttpOnly, Secure, SameSite=Strict, path `/api/v1/auth/admin`), never in a body; refresh requires an allowed `Origin` and `X-CSRF-Protection: 1`; rotation + reuse detection unchanged; logout and failed refresh clear the cookie; CORS: explicit origins only, credentials allowed, wildcards rejected at startup. Access token stays in memory. | Product decision 2026-11-08. Mobile Users keep body tokens (native secure storage). |
| 11 | **Hosted database only** (Neon) for the application, the integration tests (throwaway `vmtest_*` databases on the same server) and the dashboard live test; **Gmail SMTP only**; Mailpit and local PostgreSQL are opt-in Compose profiles. | Product owner instructions 2026-11-08. Tests are slower (full suite ~8–15 min) and leave databases behind only if a run is killed. |
| 12 | **Standby recorders need distinct identities.** A second participant with the same identity evicts the first (observed in the failover PoC). | PoC E6.8. |

## Readiness (no feature below is production-ready)

| Area | Implemented | Tested | Production-ready |
|---|---|---|---|
| Meeting start/end, current, list, get | ✅ | ✅ integration (fake SFU) + E2E (real SFU) | ❌ |
| Join (split rooms, tokens without User publish), leave, capacity | ✅ | ✅ integration + E2E | ❌ (300-User load not re-run, see E2 below) |
| Server-enforced PTT start/renew/stop | ✅ | ✅ integration + E2E (15 cycles × 4 runs) | ❌ (ADR-0005 §8 R4–R6 open) |
| Lease expiry + revoke-outbox workers | ✅ | ✅ integration (worker revokes abandoned press) | ❌ |
| Host / global mute (server-enforced) | ✅ | ✅ integration + E2E | ❌ |
| In-room guard + lease index | ✅ | ✅ integration + E2E (replay → 0 packets) | ❌ (one SFU node, local network) |
| Webhooks | ✅ | ✅ integration with a fake verifier | ❌ real LiveKit-signed delivery not verified end-to-end |
| Reconciler | ✅ | ✅ integration (fake SFU) | ❌ |
| Dashboard cookie sessions + CSRF | ✅ backend + dashboard | ✅ backend security tests, dashboard unit/widget tests | ❌ not verified in a real browser (T-19 open) |
| Complete recording / PTT recording files | ❌ (Phase 7) | — | — |
