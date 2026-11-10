# ADR-0005: Server-enforced Push-to-Talk

- Status: **Architecture accepted** (product decision 2026-11-07). **Implementation and performance
  validation pending Phase 6. Not production-ready** (see §8).
- Date: 2026-11-08
- Deciders: Product owner
- Related: [ADR-0003 split rooms](0003-audio-isolation-split-rooms.md), risk T-14,
  [PTT grant PoC results](../poc/ptt-grant-results.md)

## Context

In the split-room design (ADR-0003), Users publish in the TALK room. The recording PoC showed that a
modified client with publish permission can transmit continuously ("open mic"), and that client-side
mute is not a security boundary (the Go SDK sent audio while muted). The product owner decided that
**a User must never hold permanent publish permission**: publishing is granted by the server per
press and revoked on release.

## Decision

### 1. Permission model

- User TALK-room join tokens carry `canPublish=false`, `canSubscribe=false`,
  `canPublishData=false`, `canPublishSources=[microphone]`. Publish permission is **never** in a
  token minted by the backend.
- A press is a **lease**: one `ptt_events` row. Publish permission is granted with
  `RoomService.UpdateParticipant(canPublish=true, sources=[microphone])` only after the lease row is
  validated, and revoked with `UpdateParticipant(canPublish=false)` when the lease ends.
- Host mute/global mute, meeting end, deactivation and disconnect end the lease (see §3).

### 2. Protocol

```
press   → app keeps mic unpublished; POST /meetings/{id}/ptt/start {clientSeq}
          backend: auth (Redis deny-list; fails closed) → rate limit (Redis; fails closed)
                   → PostgreSQL tx: insert open ptt_events row; trigger validates under row locks:
                     meeting LIVE, own open participant session, user ACTIVE, not muted, not global-muted
                   → LiveKit grant (timeout 2 s) → granted_at = authoritative start → commit
          200 {pttId, grantedAt, leaseExpiresAt, renewAfterMs}  → app publishes the mic track
hold    → every renewAfterMs: POST …/ptt/renew {clientSeq}; PTT_NOT_ACTIVE ⇒ stop transmitting
release → app unpublishes/mutes locally FIRST, then POST …/ptt/stop {clientSeq}
          backend: lock participant → end segment (ended_at = authoritative end) → LiveKit revoke
```

- **Idempotency:** `clientSeq` is monotonic per participant session. A repeated start returns the
  same lease (no second grant); concurrent duplicates are serialised by unique indexes and grant
  once. A start for an ended or older `clientSeq` never grants. A stop is idempotent; a stop whose
  start never arrived records a `CANCELLED` row so a delayed start can never be granted. A new
  press while one is open (lost release) supersedes it (`SUPERSEDED`).
- **Grant timeout:** if the grant fails or times out the segment is closed `GRANT_FAILED`, a revoke
  is issued (a timed-out call may still have been applied), and 503 `PTT_GRANT_FAILED` is returned.
  The app's own request timeout leaves the microphone muted and sends `stop`.
- **Fail closed:** database, Redis or LiveKit failure never results in a grant.

### 3. Termination and ordering (database-enforced)

Migration `000012` makes PostgreSQL the last line of defence, as for the retention gate:

- `ptt_events_before_insert` refuses an open segment unless all start conditions hold; it takes
  `FOR SHARE` on the meeting, participant and user rows.
- Host mute (`meeting_user_mutes` insert), global mute, meeting end, participant leave/disconnect
  and user deactivation each take a **conflicting** lock and close open segments in the same
  transaction (`HOST_MUTED`, `GLOBAL_MUTED`, `MEETING_ENDED`, `DISCONNECTED`,
  `ACCOUNT_DEACTIVATED`).
- The start transaction holds its locks **across the LiveKit grant call**, so a concurrent mute
  waits for it and then closes the new segment: the revoke always follows the grant. Locks are
  held at most for the grant timeout. (Tested: `TestPTT_MuteRacingGrantIsSerialised`.)
- Closed segments with `revoked_at IS NULL` are the **revoke outbox**. The backend revokes them
  (synchronously where it ended the segment itself, otherwise by a worker) and confirms with
  `revoked_at`. A delayed revoke is skipped if a newer granted lease exists, so it cannot cut off a
  legitimate press.
- Ended segments are immutable (trigger).

### 4. Safety nets

| Threat / failure | Mechanism |
|---|---|
| Abandoned press (app killed, network lost, release lost) | Lease TTL (default 10 s) renewed by the app every TTL/3; reaper ends expired leases `LEASE_EXPIRED` and revokes. |
| Revoke call fails | Outbox retry; end time is still recorded. |
| Commit fails after LiveKit applied the grant | Immediate best-effort revoke; in-room guard. |
| **Refreshed-token replay** — LiveKit pushes the client a refreshed token reflecting the current grant (`canPublish=true`, 10 min validity). A modified client can capture it during a press and later reconnect with publish permission. **Confirmed in PoC P6.** | **In-room lease guard:** the hidden recorder participant in each TALK room calls `EnforcePublishLease` on `participant_connected` and `track_published`; any User without an open granted lease is revoked. PoC P7: 0 packets over 5 replays. Plus `participant_joined` webhook reconciliation and a periodic `ListParticipants` reconciler. Recording uses only audio inside granted leases. |
| Backend restart mid-grant | Transaction rolls back; guard/reconciler revoke any orphaned permission. |

### 5. Authoritative timestamps

`granted_at` (LiveKit grant confirmed) and `ended_at` (server-side end) are the authoritative PTT
boundaries for recording and audit. `started_at` is when validation began; `revoked_at` when the
revoke was confirmed. Client times are not stored as boundaries.

### 6. Configuration (provisional defaults — to be tuned from Flutter measurements)

| Setting | Default | Notes |
|---|---|---|
| Lease TTL | 10 s | Renew every TTL/3. Worst-case open mic after a vanished client ≈ TTL + reaper interval. |
| Grant / revoke timeout | 2 s | Bounds lock hold time. |
| Start rate limit | 30 per 10 s per User | Redis; fails closed. |
| Reaper / outbox interval | 1 s | Worker (Phase 6 wiring). |

These are engineering defaults, not product limits; there is **no maximum talk duration**.

### 7. Performance evidence and open gates

Measured against local LiveKit v1.13.11 (PoC `poc/ptt-grant`, 2 runs, details in
[ptt-grant-results.md](../poc/ptt-grant-results.md)):

| Metric | Result |
|---|---|
| Grant API (`UpdateParticipant`), single User | p50 3.9–4.2 ms, p95 ≤ 6.7 ms |
| Press → first packet at Host (bot calls LiveKit directly) | p50 50 ms, p95 53–90 ms |
| Grant API, 20 simultaneous presses | p50 ~28 ms, p95 ≤ 43 ms |
| Press → first packet, 20 simultaneous | p50 ~250 ms (not yet decomposed; single harness process) |
| Revoke API | p50 ~4 ms |
| Revoke → last packet at Host (client ignores release) | ≤ 187 ms |
| Rapid PTT (40 cycles, 150 ms / 80 ms) | final state revoked; 0 API errors |

Server enforcement adds roughly one grant call (~4 ms local) plus the client→backend round-trip to
the 45–93 ms publish time already measured without it. A pre-authorised lease is therefore **not
adopted**: it would not remove the dominant publish negotiation cost and would weaken the model.

Open gates (no claim made until measured):
- G-PTT-1: press→first-audio with the Flutter app over real networks (Android, iOS, Web),
  including the backend HTTP hop.
- G-PTT-2: grant/revoke latency with 300 participants and 48 simultaneous presses on the
  benchmark host; decompose the ~250 ms observed with 20 simultaneous presses.
- G-PTT-3: Flutter SDK behaviour when permission is revoked mid-publish and on reconnect.
- G-PTT-4: in-room guard race margin with realistic recorder↔SFU latency.

## Consequences

- One additional API round-trip per press; every press is authorised and audited by row.
- The client-reported `POST /meetings/{id}/ptt-events` endpoint is removed from the contract.
- `ptt_events` dedup key is now `(participant_id, client_seq)`; new columns `granted_at`,
  `lease_expires_at`, `revoked_at`; new end reasons `LEASE_EXPIRED`, `GRANT_FAILED`, `CANCELLED`,
  `ACCOUNT_DEACTIVATED`, `SUPERSEDED`. `meetings.livekit_talk_room_name` added (ADR-0003).
- Implemented now: migration, repository, `PTTService` (start/renew/stop, reaper, outbox,
  guard) with integration tests against PostgreSQL + Redis and a fake LiveKit client. **Not yet
  implemented:** the LiveKit `UpdateParticipant` adapter, HTTP handlers/routes, worker loops and the
  recorder-side guard — they depend on the Phase 6 meeting/join service.

## Alternatives considered

- **Permanent publish + Host mute only** — rejected by product decision (open-mic risk).
- **Client mute as boundary** — rejected; not a security control (recording PoC).
- **Pre-authorised short lease (grant before press)** — not needed by current evidence (§7);
  revisit only if Flutter measurements show the round-trip is the dominant delay.

## 8. Production-readiness criteria (product owner, 2026-11-08)

The PTT feature must **not** be marked production-ready until every item is done and evidenced:

| # | Criterion | Status |
|---|---|---|
| R1 | LiveKit grant/revoke integration (`UpdateParticipant` adapter) implemented | ✅ implemented; ✅ E2E against real LiveKit (Phase 6) |
| R2 | HTTP routes and background lease-expiry / revoke-retry workers implemented | ✅ implemented and integration-tested (worker revokes an abandoned press) |
| R3 | Recorder-side authorization guard active | ✅ active in the backend (hidden participant + Redis lease index); replay → 0 packets in E2E; ⏳ merge into recorder (Phase 7) |
| R4 | Press-to-audio latency measured on Android, iOS and Web | ⏳ (G-PTT-1) — Go-client E2E only (see docs/poc/phase6-latency.md) |
| R5 | 48 simultaneous grants benchmarked under a 300-User load | ⏳ (G-PTT-2) |
| R6 | Revoke, reconnect and real-network timing behaviour tested | ⏳ (G-PTT-3, G-PTT-4) |

The lease TTL (10 s), grant timeout (2 s) and start rate limit (30 per 10 s) are **configurable,
provisional engineering defaults**, not product limits.
