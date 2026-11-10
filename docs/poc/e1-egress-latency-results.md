# E1 — LiveKit Egress start/stop latency: results

Date: 2026-11-08 · Code: `poc/egress-latency/` · Raw: [e1-egress-latency.txt](raw/e1-egress-latency.txt),
[e1-egress-stats.csv](raw/e1-egress-stats.csv)

## Question

How long after a start request does a LiveKit Egress job begin recording, how much audio is lost
at the start and end, and what does that mean for the recording design?

## Method

- LiveKit `v1.13.11` + Egress `v1.15.0` (local Docker, single node). Egress output written to
  the Egress container's volume (`data/egress/`).
- The Host publishes **white noise** (every Opus packet unique). A hidden reference subscriber
  records the arrival time of every packet (payload MD5).
- 3 s after audio starts, `StartTrackEgress` (Ogg file) or `StartRoomCompositeEgress`
  (`audio_only`, Ogg) is called at time *r*; 6 s after the job is ACTIVE, `StopEgress` at *s*.
- Both Egress types **transcode** (Track Egress output is stereo at ~130 kb/s, not the original
  packets), so packet hashes cannot be matched. Instead, 50 ms windows near the start and end of
  each output file are located in the decoded source by normalised cross-correlation (all matches
  0.90–0.92), and the source position is mapped to arrival time via the reference subscriber.
  Resolution: one 20 ms packet.
- 10 Track Egress and 5 RoomComposite trials, analysed after all trials completed.

## Results

| Metric | Track Egress (n=10) | RoomComposite audio-only (n=5) |
|---|---|---|
| Start API call | p50 527 ms, max 532 ms | p50 527 ms, max 540 ms |
| Start request → `EGRESS_ACTIVE` | p50 764 ms, max 777 ms | p50 856 ms, max 860 ms |
| **Audio lost after the start request** | **p50 683 ms, max 701 ms** | **p50 683 ms, max 684 ms** |
| Audio lost before the stop request | ≤ 13 ms | ≤ 14 ms |
| Stop request → `EGRESS_COMPLETE` | p50 57 ms, max 69 ms | p50 53 ms, max 72 ms |
| Output duration deficit (*s − r* − file duration) | 672–707 ms | 674–692 ms |
| Egress container (sampled across all trials) | CPU avg 4.7 %, max 14.3 % of one core; memory ≤ 119 MiB | (same samples) |

The start loss (~683 ms) and the duration deficit agree, and stop loss is near zero, so the
start-up delay is the only significant loss.

## Findings

1. **An Egress job started on PTT press would lose ~0.7 s of speech** (both types). Starting
   Egress per press is therefore unsuitable for PTT recordings without a pre-started job. This
   confirms the design's leading approach: a continuously running per-track recorder
   (see [recording results](recording-results.md) and the 300-User recorder benchmark).
2. **Stopping is precise** (≤ 14 ms lost, COMPLETE within ~70 ms).
3. **A COMPLETE (whole-meeting) recording via RoomComposite is viable** if started with the
   meeting (before anyone speaks): the ~0.7 s start-up only affects the first moment of the
   meeting. Its cost at scale was **not** measured here (one publisher; CPU samples are coarse and
   the Chrome-based mixer was barely loaded).

## Limitations / not measured

- Single publisher, local machine, no concurrent Egress jobs, no S3 upload (local file only).
- RoomComposite CPU with 48 simultaneous speakers and multiple meetings (E7/E8) not measured.
- Correctness bug found and fixed in my analysis: the first correlation search stepped 4 samples
  at a time and missed white-noise matches on half the trials; every offset is now searched. All
  15 trials located after the fix. (An earlier hypothesis that files were read stale through the
  Docker bind mount was wrong.)

## Reproduce

```bash
docker compose --profile recording up -d livekit redis egress
bash docs/poc/raw/run-e1.sh            # writes docs/poc/raw/e1-egress-latency.txt
```
Test signal: `testdata/noise.ogg` (see `poc/README.md`).
