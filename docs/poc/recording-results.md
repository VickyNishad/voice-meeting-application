# Recording PoC — results (E2–E5 small scale, E7 partial)

Date: 2026-11-07 · Code: `poc/recording/` · Design: [recording design & plan](../architecture/05-recording-design-and-poc-plan.md)

## Question

Can a hidden recorder participant in the split-room design (ADR-0003) produce, for every PTT
segment, a file containing **Host + that User only** — with accurate boundaries, no clipping, and
correct behaviour when Users speak simultaneously — plus a complete meeting recording?

## Method

- Rooms: LISTEN (Host publishes) and TALK (Users publish), LiveKit `v1.13.11` (local).
- **Recorder**: one hidden participant (`hidden`, `recorder` grants) joins both rooms, subscribes to
  every audio track and writes each track **separately** as Opus/Ogg (pion `oggwriter`), logging
  wall-clock arrival of the first/last packet.
- Participants publish distinct tones (Host 440 Hz; Users 1170 / 1630 / 2370 Hz — chosen so no tone
  is a harmonic of another; an earlier choice of 660/880/990 Hz produced false "leakage" because
  880 Hz is the 2nd harmonic of 440 Hz).
- PTT schedule (A and B overlap 4–6 s): A 2–6 s, B 4–8 s, C 9–11 s, A again 13–15 s.
- Two PTT mechanisms: **republish** (press = publish a new track, release = unpublish) and **mute**
  (publish once, press/release = unmute/mute).
- Assembly with ffmpeg: Host track cut to the segment window ± 300 ms padding, User track overlaid
  at the padding offset; complete recording = Host + every User segment at its real offset.
- Verification:
  - **Isolation (exact):** the SFU forwards Opus packets unmodified, so every captured packet is
    hashed (MD5) and attributed to a source file. A capture passes only if **0 packets** belong to
    any other participant (including the Host).
  - **Fidelity:** own-tone coverage of each capture vs. its source file analysed identically
    (Goertzel, 20 ms frames).
  - **PTT file:** Host present ≥ 95 % of frames; own tone present; onset within −20…+40 ms of the
    expected position.
  - **Complete recording:** each User's tone present in its window.
- Republish mode run 4 times (identical results: the capture is deterministic).

## Results — republish mode

| Check | Result |
|---|---|
| Isolation: packets in each User capture from other participants | **0 / 0 / 0 / 0** (A1: 196 own, B: 196 own, C: 96 own, A2: 98 own; 11 unmatched per capture = trailing silence frames) |
| Fidelity: own-tone coverage of capture vs. source | 100 % vs 100 % (all four) |
| PTT files (Host + User): Host coverage | 100 % (all four) |
| PTT files: own tone coverage within content window | 98.9–99.5 % |
| PTT files: onset error | 0–20 ms |
| Simultaneous speakers (A and B overlap 2 s) | separate, clean files for A and B |
| Complete recording: each User present in its window | 98.9–100 % |
| **Press → first packet at recorder** | **45–93 ms** (first PTT of a User ~90 ms; a later PTT ~45 ms) |
| **Release → last packet at recorder** | **~200 ms**, consisting of **silence frames** sent after unpublish |

## Results — mute mode

| Check | Result |
|---|---|
| Packets while "muted" | **Yes.** With the Go SDK's file track, audio flowed from publish time although the track was muted (e.g. 5.1 s of User C audio recorded before C ever pressed PTT). |
| Release (mute) → last packet | ~980 ms |

## Findings

1. **Per-track capture + offline assembly works** for the tested cases: isolation is exact (no
   foreign packets), Host present throughout, overlapping speakers produce separate correct
   files, and the complete recording can be built from the same captures (no Egress needed for
   it in this test).
2. **PTT end boundaries must not be taken from the last packet:** ~200 ms of trailing silence
   frames follow every release. Use the release/unpublish event (server-observed) and trim
   trailing silence.
3. **Start clipping risk ≈ 45–93 ms** in republish mode: audio spoken before the track is
   published is lost unless the app buffers microphone audio from the press (pre-roll) or keeps a
   published-but-silent track. To be measured with the Flutter SDK.
4. **Client-side mute is not a reliable boundary or privacy control** (mute mode sent audio while
   muted with the Go SDK). PTT segmentation must use server-observed events. Whether the Flutter
   SDK stops transmitting on mute must be verified (G3/G5).
5. **Server-enforced PTT is a product decision.** A modified client with microphone publish
   permission can transmit continuously ("open mic"), bypassing PTT. The Host still controls this
   (server mute works — E9 V4), but "Users can speak only while pressing" is only
   server-enforceable if the backend grants publish permission per press (an API round-trip per
   press). Not decided here — see `docs/risks.md` T-14.

## Not done yet (no claims made)

| Experiment | Status |
|---|---|
| E1 Egress start/stop latency (RoomComposite / Track Egress) | ✅ done — ~683 ms lost after start ([e1](e1-egress-latency-results.md)) |
| E2 recorder resource cost at 300 Users / 48 speakers | ✅ done locally — 0 sequence gaps, ~31 % core, ~35 MiB ([recorder-benchmark](recorder-benchmark.md)) |
| E6 failure cases | ✅ 7 cases, 0 wrong-User audio ([e6](e6-recording-failures-results.md)); SFU failure, disk full, upload failure not tested |
| E7 complete recording via RoomComposite Egress vs. track mix | track mix ✅ (small scale); Egress variant not run |
| E8 multiple concurrent meetings | not run |
| Clock drift over long meetings (alignment by arrival time; RTCP sender reports not used) | not run |

The recording pipeline schema remains deferred (ADR-0002 §6) until E1, E2-at-scale and E6 are done.
