# VoiceMeetingPlatform — Initial Architecture Assessment

Status: **Approved** (with clarifications recorded in [ADR-0001](../adr/0001-initial-product-decisions.md))
Date: 2026-11-07
Scope: Phase 0 assessment and architecture baseline. Later phases refine this document; ADRs record changes.

---

## 1. Environment assessment (2026-11-07)

| Item | Finding |
|---|---|
| Project root | `D:\VoiceMeeting` (confirmed by product owner). Started empty; no prior code. |
| Go | 1.26.1 |
| Flutter / Dart | 3.41.5 / 3.11.3 — web ready |
| Android | SDK 36.1 present; **licenses not accepted** (`flutter doctor --android-licenses`) |
| iOS native | Not buildable on Windows — iOS is served by Flutter Web initially (approved) |
| Docker | 29.5.3, Compose v5.1.4, Docker Desktop with 14 CPU / 8 GB RAM |
| Host CLIs | psql, redis-cli, make, migrate, livekit-cli not installed — run via Docker images instead |
| Port conflicts | Another local stack (`meet-platform`) uses 5432, 7880-7881, 3478, 53000-53100; `nexus` uses 55432 / 56379. This project uses distinct ports (see local setup guide). |

Docker Desktop's 8 GB is sufficient for development and the recording PoC but **not** for capacity
testing. 300-user evidence must come from a Linux host sized like production.

## 2. Repository layout

```text
VoiceMeeting/
  backend/            Go API (cmd/api) — handler → service → repository
  admin-dashboard/    Flutter Web (feature-first, Riverpod, GoRouter)
  user-app/           Flutter Android / iOS / Web
  infra/              Redis, LiveKit, Egress, Nginx configuration
  poc/recording/      Recording PoC & benchmarks (isolated from production code)
  docs/               Architecture, ADRs, setup guides
  docker-compose.yml  Local stack
  .env.example        Configuration template (no real secrets)
```

## 3. High-level design

```text
 Admin Dashboard (Flutter Web) ─┐                   ┌─► PostgreSQL (pgx)
 User App (Android/Web/iOS-Web)─┼─HTTPS─► Nginx ─► Go API ─┼─► Redis (admission, rate limits, revocation)
                                │                   │      ├─► LiveKit RoomService / token minting
                                └─WSS/WebRTC─► LiveKit SFU ◄┘      └─► Egress (complete recording)
                                                ▲  webhooks ─► Go API
                                                └── Recorder worker (hidden participant) ─► Storage (FS / S3)
 Background worker: retention cleanup, notification fan-out/purge, egress finalization retries,
                    admission-slot reconciliation
 Push: FCM (Android), Web Push / VAPID (web; iOS only as installed PWA, iOS ≥ 16.4)
```

### Key mechanisms

- **Admission (300 + 1).** Atomic Redis Lua check-and-reserve per meeting before a LiveKit token is
  minted. LiveKit room `max_participants` is a second guard. Slots are released on LiveKit
  `participant_left` webhooks; a reconciler repairs drift after crashes.
- **Host mute.** Server-enforced via LiveKit `UpdateParticipant` (revoking microphone publish
  permission). Global mute is meeting state applied to all current and late-joining Users.
- **PTT.** Users join muted with microphone publish permission. Press unmutes, release mutes. The UI
  reflects LiveKit-confirmed track state. Background, disconnect, error and meeting-end force mute.
- **Users hear Host only.** User tokens disable auto-subscribe; clients subscribe only to the Host.
  User tracks restrict subscription to Host + recorder (SFU-enforced). **Open risk:** that restriction
  is declared by the publishing client. A tampered client could only expose its *own* audio, never
  read others'. To be validated in the PoC; fallback is per-User rooms with server-side Host fan-out.

## 4. Data model (ERD summary)

UUID primary keys, `timestamptz` timestamps, CHECK-constrained status columns.

| Table | Key columns / constraints |
|---|---|
| `admins` | `role ∈ {SUPER_ADMIN, ADMIN}`, `username` unique (case-insensitive), `email` unique, `password_hash`, `status`, `must_change_password` |
| `admin_invitations` | `admin_id`, `token_hash` unique, `expires_at`, `accepted_at` |
| `admin_password_resets` | `admin_id`, `token_hash`, `expires_at`, `used_at`, `initiated_by` |
| `users` | `admin_id` NOT NULL, `public_user_id` unique (`USR-100001`, sequence-backed), `mobile_number`, **unique (`admin_id`, `mobile_number`)**, `password_hash`, `status`, `must_change_password`, `deleted_at` |
| `user_password_resets` | `user_id`, `initiated_by_admin_id`, `created_at` |
| `user_access_links` | `user_id` unique, `admin_id`, `link_code` unique (≥128-bit random) |
| `sessions` | subject type/id, `token_hash`, `family_id` (refresh rotation / reuse detection), `expires_at`, `revoked_at` |
| `meetings` | `admin_id`, `status ∈ {LIVE, ENDING, ENDED}`, `livekit_room`, `started_at`, `ended_at`, `global_mute`; **partial unique index (`admin_id`) WHERE status IN ('LIVE','ENDING')** |
| `meeting_participants` | `meeting_id`, `user_id`, `joined_at`, `left_at`, `disconnect_reason` (one row per session) |
| `participant_mute_events` | `meeting_id`, `user_id` (NULL = global), `action`, `actor_admin_id` |
| `ptt_events` | `meeting_id`, `user_id`, `started_at`, `ended_at`, `client_seq`; unique (`meeting_id`, `user_id`, `client_seq`) |
| `recordings` | `meeting_id`, `admin_id`, `type ∈ {COMPLETE, PTT}`, `user_id` (required iff PTT), `status ∈ {PROCESSING, COMPLETED, FAILED, DELETED}`, `storage_key` (never exposed), duration, size, `expires_at` |
| `recording_segments` | `recording_id`, `ptt_event_id`, source tracks, offsets |
| `egress_jobs` | `meeting_id`, `egress_id`, status, retries, last error |
| `recording_retention_policies` | `admin_id` unique, `retention_days` (no min/max until legal review) |
| `notifications` | `user_id`, `admin_id`, `type`, `payload`, `read_at`, `created_at` |
| `notification_deliveries` | `notification_id`, `device_token_id`, channel, delivery status |
| `device_tokens` | `user_id`, `platform`, `token` unique, `last_seen_at` |
| `audit_logs` | actor type/id, `admin_scope_id`, action, target, metadata JSON, IP, `request_id`; append-only for the application DB role |

Deviation from the suggested entity list: read state lives on `notifications.read_at` because each
notification has exactly one recipient; a separate read-status table would add a 1:1 join with no
benefit. Push delivery status is tracked separately in `notification_deliveries`.

The full ERD and migrations are Phase 2 deliverables.

## 5. Backend architecture

- Router `chi`; DB `pgx/v5` + `pgxpool`; migrations `golang-migrate`; Redis `go-redis/v9`;
  logging `log/slog`; tokens `golang-jwt/v5`; password hashing argon2id (`x/crypto/argon2`);
  LiveKit `server-sdk-go/v2`; storage `aws-sdk-go-v2/s3` behind a `Storage` interface; Web Push
  `webpush-go`; FCM via HTTP v1. Integration tests use the real Docker stack / testcontainers.
- **Response contract** is centralized in `internal/httpx`; errors flow through `internal/apperror`.
- **Auth:** short-lived JWT access token (≈15 min) with role and tenant claims; opaque, hashed,
  rotating refresh tokens with reuse detection; deactivation revokes sessions immediately.
- **Tenant isolation:** every request resolves a `Principal`; tenant-scoped repository methods
  require an explicit scope argument; only Super Admin has an unrestricted scope. Every resource
  endpoint has a cross-tenant isolation test.
- **API docs:** spec-first OpenAPI 3.1 (`backend/api/openapi.yaml`) with contract tests that
  validate real responses against the spec.

## 6. Flutter architecture

Both apps: feature-first Clean Architecture (`data` / `domain` / `presentation` per feature),
Riverpod 3, GoRouter with auth-aware redirects, `dio` client that unwraps the backend envelope,
configuration via `--dart-define` (no hardcoded URLs).

User App adds `livekit_client`, `firebase_messaging` (Android), `app_links`, `permission_handler`,
`just_audio`. PTT is a domain-level state machine (`idle → requesting → live → releasing`, plus
`blocked`) unit-tested independently of widgets.

The two apps are separate projects as specified; small infrastructure code (API client, config) is
duplicated rather than shared to keep them independently buildable. Revisit with a shared Dart
package if duplication grows beyond infrastructure code. **No business logic lives in Flutter.**

## 7. API modules (`/api/v1`)

`auth/admin`, `auth/user`, `admins`, `users`, access links (`users/{id}/access-link`,
`links/{code}/resolve`), `meetings`, `meetings/{id}/participants`, `meetings/{id}/join`,
`meetings/{id}/mute`, `ptt-events`, `recordings`, `retention-policy`, `notifications`, `devices`,
`audit-logs`, `dashboard/metrics`, `webhooks/livekit`. Infrastructure probes: `/livez`, `/readyz`.

## 8. Recording PoC plan

Leading candidate (approach #2 + #5): one Go recorder per meeting joins as a hidden participant,
writes each audio track separately (Opus/OGG) with RTP + wall-clock timestamps. After each PTT ends,
the worker cuts Host track + that User's track over the PTT window (± padding) and mixes with
`ffmpeg`. Other Users are excluded by construction. Complete recording: one audio-only RoomComposite
Egress per meeting, benchmarked against deriving it from the recorder's per-track files.

Benchmarks: approach #1 (Egress per PTT) start/stop latency and CPU; approach #2 CPU/RAM/disk at
1/10/50/300 simulated participants (`lk load-test`) with simultaneous PTT; boundary accuracy using
synthetic tones/clicks; every failure case in Master Prompt §11. Output: benchmark tables and an ADR
requiring product-owner approval before Phase 7 production code.

## 9. Roadmap

Phases 1–9 as in the Master Prompt, with one change: the recording / audio-routing PoC runs in
parallel with Phase 3 so its findings can still influence the schema and LiveKit permission model.
