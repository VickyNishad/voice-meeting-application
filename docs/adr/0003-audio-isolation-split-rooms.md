# ADR-0003: Server-enforced audio isolation with split listen/talk rooms

- Status: **Accepted as Phase 6 target architecture (conditional)** — 2026-11-07. Not approved for
  production until every validation gate below passes. If a gate fails, evaluate alternatives and
  update this ADR rather than forcing the design.
- Date: 2026-11-07
- Evidence: [E9 results](../poc/e9-audio-routing-results.md)

## Context

Requirement: Users hear the Host only and never each other; client-side subscription restrictions
must not be trusted (ADR-0002 §6). E9 showed:

- Single room + publisher-side permissions (V1): **not server-enforced** — a modified client can open
  its own audio to other modified clients.
- Single room + `canSubscribe=false` + server `UpdateSubscriptions` (V2): **does not deliver media**.
- Split rooms (V3): **all isolation checks pass with server-issued grants only.**

## Proposed decision

Each meeting uses two LiveKit rooms:

| Room | Host grants | User grants | Recorder |
|---|---|---|---|
| **LISTEN** (`m-<id>-l`) | publish microphone, no subscribe | no publish, subscribe | subscribe (hidden) |
| **TALK** (`m-<id>-t`) | no publish, subscribe | **no publish at join**; microphone publish granted per PTT press (ADR-0005), **no subscribe** | subscribe (hidden); also the PTT lease guard |

- Users join both rooms with two backend-minted tokens (one join call returns both).
- Users hold publish permission only inside a server-granted PTT lease ([ADR-0005](0005-server-enforced-ptt.md)); Host mute / global mute end open leases and revoke via `UpdateParticipant(canPublish=false)` (E9 V4).
- `canPublishSources=[microphone]` everywhere (E9 V5).
- The recorder (Phase 7) joins both rooms: Host audio from LISTEN, User audio from TALK — which
  also gives the PTT recording pipeline per-track inputs directly.
- Admission control counts Users once per meeting (Redis), not per room.

## Consequences

- Positive: isolation is defined entirely by server grants; no client trust; simple mental model;
  recorder gets clean per-track inputs.
- Negative / to measure: two WebRTC sessions per User (connection, CPU, battery, bandwidth
  overhead); two rooms per meeting at the SFU (300 subscribers in LISTEN, 300 publishers in TALK);
  client complexity (keeping two rooms in sync on reconnect); Host and Users must handle partial
  connectivity (one room up, one down) — the app must treat that as "disconnected" and mute.
- Schema impact (Phase 6): `meetings` stores two room names (`livekit_listen_room`,
  `livekit_talk_room`) instead of one. Not applied yet.

## Alternatives still open

- Per-User rooms with server-side Host fan-out: stronger isolation per User but ~300 forwarders per
  meeting; not needed given V3 results unless V3 capacity fails.
- A custom SFU-side subscription policy (LiveKit server modification/plugin): not evaluated;
  increases maintenance burden.

## Production validation gates (product owner, 2026-11-07)

| # | Gate | Status |
|---|---|---|
| G1 | Capacity benchmark with 300 Users + 1 Host | ⚠️ local single-machine runs only — **not a valid pass** (product owner 2026-11-08); ⏳ re-run with separate generator machines — [benchmark](../poc/capacity-benchmark.md) |
| G2 | E9: unauthorized User audio cannot be received by a modified/custom client | ✅ 3 Users (E9) and 300 Users with 10 modified clients (0 packets leaked) |
| G3 | Flutter two-room validation on Android, iOS and Web | ⏳ Phase 5/6 |
| G4 | Reliable Host audio delivery and simultaneous multi-user PTT | ⚠️ local single-machine only, not a valid pass: 300/300 Users ≥ 99.9 %, 48 concurrent speakers ≥ 95.5 % (permanent publish permission). ⏳ re-measure with per-press grants (ADR-0005 G-PTT-2) |
| G5 | Disconnect, reconnect and background behaviour | ⏳ Phase 5/6 |
| G6 | Measured CPU, memory, bandwidth and infrastructure cost | ✅ resources measured locally (~1.5 cores, ~0.9 GiB, ~27 Mb/s out per 300-User meeting); currency cost pending instance choice |

If the benchmark or security tests fail: evaluate per-User rooms or an SFU-level policy and update
this ADR.
