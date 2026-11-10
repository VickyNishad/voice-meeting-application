# E2 — Per-track recorder at 300 Users + 48 speakers: results

> **Status (product owner, 2026-11-08): NOT a valid 300-User capacity pass.** All runs used one
> saturated machine (SFU, generators and recorder together). A re-run with generator machines
> separate from the recorder/backend workload is required and has **not been done** — this
> environment has a single machine and no cloud access. Required for the re-run: generator
> CPU, memory, network, dropped events, speaker delivery and recorder gaps.

Date: 2026-11-08 · Code: `poc/recorder-bench/`, `poc/capacity/run-recorder.sh` · Raw:
`raw/capacity-R{1..4}-{summary,recorder,gen*}.txt`, `raw/stats-R*.csv`

## Question

Can one hidden recorder participant capture every track of a full meeting (Host + 48 simultaneous
speakers, 300 Users connected) without losing packets, and what does it cost?

## Method

- Same load as the capacity benchmark ([capacity-benchmark.md](capacity-benchmark.md), split rooms,
  `livekit-bench` with UDP port range): 1 Host generator + 4 User generators (300 Users, 48
  continuously publishing speakers, 8 modified clients), aligned 30 s window.
- **Speakers publish permanently** (as in C1–C3), not per-press grants: this is the recorder's
  maximum ingest. Per-press grants at this scale are gate G-PTT-2 (not measured here).
- One extra container runs the recorder: joins LISTEN and TALK as `hidden` + `recorder`,
  subscribes to every track, writes each track to its own Ogg file on container-local disk, and
  measures per-track packet rate, RTP sequence gaps, inter-arrival gaps, CPU (getrusage), RSS and
  bytes written during the window.
- Everything runs on one 14-core Windows machine (Docker Desktop).

## Results

| Run | Host audio to Users (min per generator) | Speakers at Host (median / runs ≥95 %) | Recorder: Host / User tracks (pkt/s, expected 50) | RTP sequence gaps | Max inter-arrival | Recorder CPU | RSS | Disk |
|---|---|---|---|---|---|---|---|---|
| R1 | ≥ 0.999 | 0.999 / 48 of 48 | 50.0 / 49.7–50.0 (48 tracks) | **0** | 241 ms | 30.2 % | 34.9 MiB | 367 KiB/s |
| R2 | ≥ 0.999 | 0.975 / 48 of 48 | 50.0 / 48.5–49.0 | **0** | 823 ms | 31.5 % | 34.6 MiB | 359 KiB/s |
| R3 | ≥ 1.000 | 0.955 / **29 of 48** | 50.0 / 47.3–48.1 | **0** | 1634 ms | 31.3 % | 35.2 MiB | 351 KiB/s |
| R4 (SFU restarted, 90 s cool-down) | ≥ 1.000 | 0.947 / **24 of 48** | 50.0 / 46.3–48.5 | **0** | 2197 ms | 28.4 % | 35.0 MiB | 350 KiB/s |

SFU (`livekit-bench`) during the windows: CPU avg 133–163 % of one core, memory ≤ 906 MiB,
~30 Mb/s out. Write errors: 0 in all runs.

## Findings

1. **The recorder captures everything the SFU forwards.** In every run it recorded the Host and
   all 48 speaker tracks with **zero RTP sequence gaps**, and its per-speaker rate matched the
   Host's view of the same speakers (e.g. R3: Host median 0.955 ≈ recorder 47.7/50).
2. **Recorder cost per meeting (local):** ~30 % of one core, ~35 MiB, ~0.35 MiB/s of Ogg (≈ 21 MiB
   per minute of 48-speaker audio; real PTT is intermittent, so typical volume is lower).
3. **Speaker delivery fell below the 95 % gate in R3/R4**, but the evidence points to the
   **load generators**, not the SFU or the recorder: speakers *sent* fewer packets (sequence
   numbers are continuous, i.e. packets were never produced, not lost), publisher stalls of up to
   2.2 s were observed, and restarting the SFU (R4) did not restore it. With the recorder added the
   machine runs ~10 of 14 cores (5 generators at 115–175 % each + SFU + recorder). R1 (first run)
   met all gates. This is recorded as risk T-20; **G4 is not re-confirmed with the recorder
   present on this hardware.**

## Not shown (no claim)

- Production-sized hardware with generators on separate machines (needed to confirm G4 with a
  recorder present).
- Per-press grants for 48 speakers under this load (G-PTT-2).
- Assembly cost (ffmpeg mixing of PTT and COMPLETE files) at this scale; storage upload (S3).
- Multiple concurrent meetings (E8); long meetings (clock drift).

## Reproduce

```bash
docker compose --profile bench up -d livekit-bench
cd poc && capacity/run-recorder.sh 300 4 48 R1
```
