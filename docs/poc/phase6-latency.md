# Phase 6 — end-to-end PTT latency and enforcement (real LiveKit, hosted database)

Date: 2026-11-08 · Test: `backend/tests/integration/livekit_e2e_test.go`
(`go test -tags "integration livekit" -run TestE2E`) · Raw: [phase6-e2e-ptt.txt](raw/phase6-e2e-ptt.txt)

## Setup (what this does and does not represent)

- Backend: the production `app.New` wiring (real LiveKit client, in-room guard, Redis lease index,
  workers), served over real HTTP **on this Windows machine**.
- Database: **Neon PostgreSQL ap-southeast-1** (throwaway `vmtest_*` database), ~90 ms per query
  round trip from this machine.
- SFU: local LiveKit `v1.13.11` (Docker). Clients: Go SDK bots (Host + 1 User), **not Flutter**.
- Each run: 15 press/release cycles through the API, a Host mute of a client that keeps sending,
  a replay of the refreshed LiveKit token captured during a grant, and meeting end.

## Results after the Phase 6 optimisations (4 consecutive passing runs)

| Metric | p50 range | p95 range | max |
|---|---|---|---|
| PTT start API (HTTP + DB + grant) | 480–549 ms | 721–906 ms | 1140 ms |
| **Press → first audio at the Host** | **580–644 ms** | 812–990 ms | 1167 ms |
| PTT stop API | 537–631 ms | 950–1134 ms | 1439 ms |
| Release → last packet at the Host | 204–205 ms | 206–232 ms | 874–928 ms (one cycle per run; not analysed) |
| Host mute API | 1.9–3.3 s | — | — |
| Mute request → last packet at the Host (client keeps sending) | 0.75–1.23 s | — | — |
| Join API | 1.2–1.4 s | — | — |
| Replayed refreshed token: packets reaching the Host | **0 in all 4 runs** | | |

### Progression (same test, earlier code)

| Change | Press → first audio p50 | Replay packets |
|---|---|---|
| First implementation | 953 ms | 0 (1 run) |
| PTT reads merged into one query (9 → 5 round trips) | 608–1065 ms (network variance) | 43, 32 |
| Mute revoke inside the transaction | mute → silence 1.65 → 0.77 s | — |
| Guard fast path before any DB query + owned-room check | 580–644 ms | **0, 0, 0, 0** |

For comparison, the local-database PoC measured ~50 ms press → first audio: **the remaining
latency is dominated by database round trips to a remote region** (risk T-21).

## Findings

1. Server-side enforcement holds against a real SFU: publishing without a grant is refused; a
   client that ignores mute is silenced server-side; a replayed refreshed token gets no audio
   through with the guard's fast path.
2. **~0.6 s press-to-audio is too slow for comfortable PTT** and is caused by the backend's
   distance from the database, not by LiveKit (grant ≈ 4 ms, publish ≈ 50 ms).
3. **Bug found and fixed:** the guard fast path initially acted on any TALK room; a second backend
   sharing the same LiveKit (the Compose container) revoked this deployment's legitimate speaker.
   The fast path now only acts on rooms registered by this deployment.
4. Test reliability on the hosted database: of the last 9 E2E runs after the fix, the failures
   were 1 run during a container rebuild, 1 without captured detail, and 1 setup timeout (30 s
   fixture context exceeded during a Neon latency spike). No functional assertion failed in runs
   that completed setup.

## Not measured (open, no claim)

- **Backend deployed in ap-southeast-1 next to Neon** (requested; not possible from this
  environment — no cloud deployment access). Expected to remove most of the ~0.5 s, to be measured.
- Flutter clients on Android/iOS/Web (G-PTT-1); 300 Users with 48 simultaneous grants (G-PTT-2);
  network impairment; LiveKit-signed webhooks end-to-end (T-23).
