# E6 — Recording failure cases (server-enforced PTT): results

Date: 2026-11-08 · Code: `poc/recording-failures/` · Raw: [run 1](raw/e6-recording-failures.txt),
[run 2](raw/e6-recording-failures-run2.txt)

## Question

When something goes wrong during a PTT press, does the per-track recorder produce the correct file
or an explicit failure status, and **never** a file containing the wrong User?

## Method

- LiveKit `v1.13.11` local; split rooms; Host publishes 440 Hz, Users A/B/C publish 1170/1630/2370 Hz.
- Users join TALK **without publish permission**; the harness acts as the backend and grants/revokes
  with `UpdateParticipant` (ADR-0005). The PTT segment is the server lease `[granted_at, ended_at]`.
- The recorder runs as a **separate process** (so it can be `SIGKILL`ed). It writes one Ogg file
  per track plus an unbuffered per-packet index (arrival time, room, identity, track, RTP sequence,
  payload MD5) and a heartbeat every 100 ms.
- Per lease: packets of that User's TALK track inside the lease are the segment; each is attributed
  by MD5 to its source file. Status: `COMPLETE` (≥ 85 % coverage), `PARTIAL` (with cause:
  recorder gap > 500 ms, or audio stopped early), `FAILED` (no audio), `INVALID` (any foreign
  packet). Additional checks: packets outside **every** lease of that User (+ 400 ms in-flight
  tail) must be 0; every Ogg file the recorder wrote must be readable by ffprobe.
- 7 cases, run twice; identical outcomes.

## Results (run 1; run 2 identical in status, counts within ±1 packet)

| Case | Lease end reason | Status | Own / foreign packets | Coverage | Outside any lease | Ogg files |
|---|---|---|---|---|---|---|
| E6.1 reconnect mid-PTT (A drops, rejoins, presses again) | DISCONNECTED, then RELEASED | COMPLETE, COMPLETE | 98/0, 98/0 | 98 %, 98 % | 0 | 3 readable |
| E6.2 network drop (client process killed, no release/renewal) | LEASE_EXPIRED (3 s TTL) | **PARTIAL** — audio stopped before the lease ended | 98/0 | 39 % | 0 | 2 readable |
| E6.3 Host mute during PTT, client keeps sending | HOST_MUTED | COMPLETE | 98/0 | 98 % | 0 | 2 readable |
| E6.4 global mute with A and B speaking | GLOBAL_MUTED ×2 | COMPLETE ×2 | 98/0 each | 98 % | 0 | 3 readable |
| E6.5 meeting ends during PTT (rooms deleted) | MEETING_ENDED | COMPLETE | 98/0 | 98 % | 0 | 2 readable |
| E6.6 recorder SIGKILL + restart mid-PTT | RELEASED | **PARTIAL** — recorder unavailable 1.75 s | 169/0 | 65 % | 0 | 4 readable (incl. the killed generation's file) |
| E6.7 duplicate grant + duplicate stop | RELEASED | COMPLETE | 98/0 | 98 % | 0 | 2 readable; 1 lease, 1 track |

Every segment ended with ~11 trailing packets arriving after `ended_at` (the ~200 ms tail seen in
earlier tests); they are excluded by the lease boundary.

## Findings

1. **No case produced a file with another User's or the Host's audio** (0 foreign packets in all
   segments, both runs), including reconnects (new track, same identity) and two simultaneous
   speakers under global mute.
2. **No audio outside a server lease** reached the recorder in any case (permission enforcement +
   400 ms tail).
3. **Failures are detectable and explicit:** lost clients show as `PARTIAL` (coverage) with the
   lease ending by expiry; a recorder crash shows as `PARTIAL` with the measured gap (heartbeats).
   The killed recorder's Ogg files remained readable (pion's Ogg writer flushes pages per packet).
4. **Meeting end during PTT** finalises files correctly (writers close when the SFU disconnects
   the recorder).
5. **Duplicates** (retried grant / stop) create no extra lease and no extra track.

## Design consequences (for the recording ADR)

- Segment boundaries = lease times; status per segment must be stored (`COMPLETE` / `PARTIAL` with
  cause / `FAILED`); a recorder must emit heartbeats (or equivalent) so gaps are provable.
- A crashed recorder loses audio for its downtime — high availability (e.g. a standby recorder or
  supervised restart) is needed if `PARTIAL` is not acceptable. Product decision pending.

## Limitations

- One recorder, one meeting, local network; network drop simulated by killing the client process
  (not packet loss/jitter); lease expiry simulated by the harness (TTL 3 s) rather than the
  backend worker; Go SDK clients, not Flutter.
- Not tested: SFU node failure, recorder disk full, storage upload failure, partial uploads, clock
  drift in long meetings.
