# Recording technical design and PoC plan

Status: **Design + PoC plan.** The individual PTT recording approach is **not decided**.

> **Update 2026-11-07:** first results for the leading hypothesis (per-track recorder + offline
> assembly) are in [recording-results.md](../poc/recording-results.md): exact packet-level isolation,
> correct simultaneous-speaker files, complete recording from the same captures — at 3-User scale.
> **Update 2026-11-08:** E1 (Egress loses ~0.7 s at start), E2 at 300 Users (recorder captures all
> 48 speakers with 0 gaps) and E6 (7 failure cases, never wrong-User audio) are done — see
> docs/poc. E7-at-scale, E8 and clock drift are still open; the approach is **not** final. Phase 7
production code starts only after the PoC results are reviewed and approved (Master Prompt §11).

## 1. Requirements recap

- **COMPLETE:** one per meeting; Host + all Users, including simultaneous speech; starts with the
  meeting.
- **PTT:** one file per PTT segment containing **Host + that User only**, excluding every other
  User; accessible to that User, the owning Admin and Super Admin.
- Must survive simultaneous PTT, reconnects, network loss, Host mute, global mute, meeting end
  during PTT, Egress failure, partial files and duplicate events, with accurate boundaries and no
  clipping.

## 2. Known LiveKit capabilities (to confirm in PoC)

| Egress type | Relevance |
|---|---|
| RoomComposite (audio-only) | Mixes all audio in the room → natural fit for COMPLETE. Runs headless Chrome; several CPU cores per job. |
| RoomComposite + custom template | Template can choose which tracks to render → could mix "Host + User A" only. One Chrome per job → very expensive per PTT. |
| Track Egress | Single track to file, no mixing. Cheap. Could capture each speaker's track. |
| Participant Egress | One participant's tracks. Does not include the Host for a User. |
| TrackComposite | One audio + one video track; not designed for mixing two audio tracks. |

None of the built-in types directly produce "Host + one User" cheaply. Start-up latency of Egress
jobs (likely 1–3 s) would also clip the start of a PTT segment if a job were started on press.

## 3. Candidate approaches

| # | Approach | Isolation | Boundary accuracy | Cost at scale | Main risks |
|---|---|---|---|---|---|
| 1 | Egress job per PTT segment (custom template) | good | poor (start-up latency clips speech) | very high: Chrome per concurrent speaker | latency, CPU, concurrency limits |
| 2 | **Continuous per-track capture + timestamp segmentation** | by construction | good (RTP/wall-clock) | low: one recorder per meeting + ffmpeg post-processing | clock alignment, gaps while muted, recorder failure |
| 3 | Participant-specific routing (per-User rooms, record each) | strong | good | high: 300 rooms / forwarders | complexity, Host fan-out |
| 4 | Track Egress per speaker + offline mix with Host Track Egress | by construction | good | medium: Egress per active publisher | Egress concurrency, many jobs |
| 5 | Custom recorder/mixer (in-process, server-sdk-go) | by construction | good | low | engineering effort |

**Leading hypothesis: #2 implemented as #5.** A Go recorder service joins each room as a hidden
`recorder` participant, subscribes to every audio track and writes each track separately
(Opus in Ogg) together with a timing map (RTP timestamp ↔ wall clock from RTCP sender reports).
When a PTT segment ends, a worker extracts `[start − pad, end + pad]` from the Host track and the
User's track, aligns them and mixes with ffmpeg into the PTT file. Other Users' audio is never an
input, so isolation holds by construction. COMPLETE is either a RoomComposite Egress (built-in,
independent of the recorder) or a mix of all track files (cheaper, same pipeline). Both are
measured.

## 4. PTT boundary source

> **Decided 2026-11-08 (ADR-0005):** boundaries are the server-side lease times `granted_at` /
> `ended_at`. Client events are not stored as boundaries. The recorder uses only audio inside a
> granted lease (this also discards audio from a replayed-token publisher, risk T-16). The
> candidates below are kept for history.

Candidates, compared in the PoC:

- **Recorder-observed** track mute/unmute and first/last audio packet (server-side, trustworthy).
- **Client-reported** `ptt-events` (START/END with `clientSeq`), useful for UX and as a
  cross-check; never trusted for permissions.

Boundaries stored in `ptt_events`; the authoritative source becomes an ADR.

## 5. PoC scope and method

Environment: local Docker stack (8 GB RAM is enough for functional tests and small benchmarks);
scale benchmarks on a Linux host sized like production (results recorded with hardware specs).

Load generation: `livekit-cli load-test` / custom Go bots publishing synthetic audio (tones with
embedded markers, clicks at known offsets) so isolation and clipping are **measured numerically**,
not judged by ear.

### Experiments

| ID | Experiment | Measure |
|---|---|---|
| E1 | Egress start/stop latency (RoomComposite, Track) | p50/p95 ms; speech clipped at segment start |
| E2 | Recorder per-track capture, 1 Host + N Users, N = 1, 10, 50, 300 (≤ 20 simultaneous speakers) | CPU, RAM, disk I/O, network per meeting |
| E3 | PTT file assembly | boundary error (ms) vs. markers; clipping; drift over 60 min |
| E4 | Isolation | cross-correlation of every other User's marker tone in each PTT file (must be absent) |
| E5 | Simultaneous PTT (A, B, C together + Host) | each file contains only Host + its User |
| E6 | Failure cases: reconnect mid-PTT, network drop, Host mute during PTT, global mute, meeting end during PTT, recorder crash/restart, duplicate START/END, partial files | correct file or explicit FAILED status; never a file containing the wrong User |
| E7 | COMPLETE via RoomComposite vs. via track mix | CPU, quality, sync |
| E8 | Multiple concurrent meetings (e.g. 3–5) | per-meeting cost linearity |
| E9 | Audio-routing validation (LiveKit doc §3) | a User client cannot subscribe to another User's track; behaviour of a modified client |

### Deliverables

1. PoC code under `poc/recording/` (not production code).
2. Benchmark report with raw numbers, hardware, and method.
3. ADR selecting the PTT recording approach, boundary source, COMPLETE approach, and the final
   schema for pipeline tables (`recording_jobs`, `recording_segments`).
4. Explicit cost model: CPU / RAM / storage / bandwidth per meeting and per active speaker.

**No capacity claim (e.g. "300 Users") is made from the PoC unless E2/E8 provide evidence.**

## 6. Storage and access (independent of PoC outcome)

- `Storage` interface: `Put`, `Open`, `Delete`, `SignedURL(key, ttl)`; local filesystem in
  development, S3 in production (server-side encryption, private bucket).
- Keys are opaque (`<admin_id>/<meeting_id>/<recording_id>.ogg`), never returned to clients.
- Downloads via short-lived signed URLs issued after an authorization check.
- Retention cleanup job: selects `status <> 'DELETED' AND expires_at <= now()`, deletes the object,
  then marks the row DELETED with `deletion_reason='RETENTION_EXPIRED'` and writes an audit event;
  idempotent and safe to retry.
