# Server-enforced PTT — PoC results

Date: 2026-11-08 · Code: `poc/ptt-grant/` · Decision: [ADR-0005](../adr/0005-server-enforced-ptt.md)
Raw output: [run 1](raw/ptt-grant-run1.txt), [run 2](raw/ptt-grant-run2.txt)

## Question

Can LiveKit enforce "Users publish only while the server has granted a press": with Users joining
the TALK room without publish permission and the backend granting/revoking it per press? What
latency does it add, and can a modified client get around it?

## Method

- LiveKit `v1.13.11`, local Docker, single-port UDP (functional test, not a capacity test).
- Users join with `canPublish=false, canSubscribe=false, canPublishData=false,
  canPublishSources=[microphone]`. "Grant"/"revoke" = `RoomService.UpdateParticipant`.
- The Host (or hidden recorder) timestamps every received RTP packet per publisher.
- The bot calls `UpdateParticipant` directly — **the client→backend HTTP hop and backend
  validation are not included** (backend validation is a short PostgreSQL transaction; measured
  separately in Phase 6).
- Modified-client behaviours: publishing without a grant, ignoring release, re-publishing after
  revoke, and replaying a token captured from its own SDK memory.

## Results (two runs; checks identical, latencies within a few ms)

| ID | Check | Result |
|---|---|---|
| P1 | Initial permission is publish=false; publishing without a grant refused; Host receives 0 packets | PASS |
| P2 | 30 honest press/release cycles all granted, published and heard | PASS |
| P3 | Client ignores release: server revoke stops its audio (0 packets > 1 s after revoke); re-publish refused 10/10 | PASS |
| P4 | 40 rapid cycles (150 ms pressed / 80 ms released): final server and client state publish=false; publishing impossible afterwards; 0/80 API errors | PASS |
| P5 | 20 simultaneous presses: all heard; nothing heard > 1 s after simultaneous release | PASS |
| P6a | Rejoin with a backend join token after disconnect mid-grant: starts without publish permission | PASS |
| **P6b** | **Replay of the refreshed token captured during a grant** | **FAIL (vulnerability confirmed)** — connected with `canPublish=true`, published; Host received 96 packets until revoked |
| P6c | Join-time reconciliation (revoke on join) stops a replayed grant | PASS |
| P7 | Replay against the in-room lease guard (recorder revokes on `participant_connected`/`track_published` without a lease), 5 replays | PASS — 0 packets reached the recorder |

### Latency (run 1 / run 2)

| Metric | Run 1 | Run 2 |
|---|---|---|
| Grant API (`UpdateParticipant`) | p50 4.2, p95 6.7, max 7.6 ms | p50 3.9, p95 6.4 ms |
| Grant → client observes permission | p50 0.0, p95 1.7 ms | — |
| Publish call after permission | p50 1.7, p95 3.0 ms | — |
| **Press → first packet at Host** | **p50 50.6, p95 90.4 ms** | **p50 49.8, p95 52.7, max 88 ms** |
| Revoke API | p50 4.2, p95 6.2 ms | p50 4.1, p95 7.3 ms |
| Release (client unpublish + revoke) → last packet at Host | p50 184 ms (trailing silence frames) | — |
| Revoke → last packet, client ignores release | max 186 ms | max 187 ms |
| Grant API, 20 simultaneous | p50 28.8, p95 43.0 ms | p50 28.4, p95 40.7 ms |
| Press → first packet, 20 simultaneous | p50 259, p95 266 ms | p50 247, p95 259 ms |

## Findings

1. **LiveKit enforces the grant at the SFU.** Without a grant, publishing is refused and no media
   flows; after a revoke, media stops within ~190 ms even if the client keeps sending, and
   re-publishing is refused.
2. **Server enforcement adds little latency locally.** The grant call costs ~4 ms; press →
   first audio (~50 ms p50) is dominated by track publication, the same cost as in the earlier
   recording PoC (45–93 ms) without enforcement. A pre-authorised lease would not remove that cost
   and is not adopted (ADR-0005 §7).
3. **The refreshed-token replay is a real bypass without a guard.** On a permission change LiveKit
   sends the client a refreshed token with the new grant and a 10-minute validity, independent of
   the join token's TTL (a 2-minute join token was refreshed to 10 minutes immediately). A modified
   client can keep it and reconnect later with publish permission. Mitigations in ADR-0005 §4:
   in-room lease guard (validated, P7), webhook reconciliation and a periodic reconciler.
4. **20 simultaneous presses took ~250 ms to first audio** although each grant call took ≤ 43 ms.
   Not decomposed: all 20 bots run in one process (earlier capacity work showed single-process
   harness limits). Gate G-PTT-2 re-measures at 48 speakers with separate generators.

## Limitations

- Go SDK bots, not Flutter; no real network; one LiveKit node; the backend HTTP hop is excluded.
- P7's guard runs in the same process with ~1 ms latency to the SFU; with real recorder↔SFU
  latency a replayed client might get a few packets through before the revoke (G-PTT-4). The
  recorder discards audio outside granted leases, so it would not be recorded, but the Host could
  briefly hear it.
- Not tested yet: 300 participants with 48 simultaneous grants; network impairment; Flutter
  reconnect behaviour.

## Reproduce

```bash
docker compose up -d livekit redis
cd poc
go run ./ptt-grant --env-file ../.env              # P1–P7
go run ./ptt-grant --env-file ../.env -only p6,p7  # replay and guard
```
