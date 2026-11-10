# Standby recorder failover PoC — results

Date: 2026-11-08 · Code: `poc/recording-failures/` (cases `failhot`, `failwarm`) · Raw:
[run 1](raw/e6-failover-run1.txt), [run 2](raw/e6-failover-run2.txt) (all E6 cases re-run as well)

## Question

Can a standby recorder keep PTT recordings complete when the primary recorder dies mid-press, and
how is completeness proven rather than assumed?

## Method

- Same harness as E6 (server-enforced PTT, split rooms, recorders as separate processes killed with
  SIGKILL, per-packet index with RTP sequence numbers, 100 ms heartbeats).
- **Completeness rule (tightened):** a segment is `COMPLETE` only if, inside the lease, there is
  **no RTP sequence gap** in the de-duplicated capture **and** no recorder outage > 300 ms
  (heartbeats). Otherwise `PARTIAL` with the cause; never `COMPLETE` by coverage alone.
- **Hot standby (E6.8):** primary and standby both join both rooms and capture everything; primary
  killed 1.5 s into a press; segment assembled from the union, de-duplicated by (track, sequence).
- **Warm standby (E6.9):** only the primary captures; a supervisor polls the primary's heartbeats
  and starts a replacement when none arrived for 500 ms.
- 2 runs, identical outcomes.

## Results

| Case | Status | Duplicates removed | Missing (seq gaps) | Recorder gap | Notes |
|---|---|---|---|---|---|
| E6.8 hot standby, primary killed | **COMPLETE** | 73 | **0** | 100–110 ms | completeness proven by sequence continuity |
| E6.9 warm standby | **PARTIAL** | 0 | 37–39 (~0.8 s) | 780–810 ms | detection 420–430 ms after kill; replacement joined 780–790 ms after detection |
| E6.6 crash + manual restart (reference) | PARTIAL | 0 | 91–93 | 1.8 s | |

All other E6 cases (reconnect, network drop, Host mute, global mute, meeting end, duplicates)
re-ran with the stricter rule and produced the same statuses as before; 0 foreign packets and
0 packets outside a lease in every case.

## Hot standby reliability (product owner chose HOT, 2026-11-08; WARM stays the fallback)

20 consecutive runs of E6.8 ([raw](raw/hotstandby-reliability.txt)): **20 / 20 COMPLETE**,
missing sequence numbers **0** in every run, duplicates removed **73** in every run (the overlap
captured by both recorders), recorder gap 100 ms (17 runs), 110 ms (2), 120 ms (1); 0 foreign
packets, 0 packets outside the lease.

Limits of this result (still open before the PoC can pass):

- One speaker, one meeting, primary killed at a **fixed** point (1.5 s into a 3.5 s press); kill
  timing is not varied (e.g. at grant, at release, during reconnect).
- Both recorders on one machine against a local SFU; not on separate hosts.
- **Resource consumption of the pair was not measured in this run**; the 2× figure below is still
  derived from E2. It needs the E2 re-run environment ([infrastructure estimates](../setup/infrastructure-estimates.md), A).
- Dual-capture cost is structural: both recorders ingest and write everything (2× ingest, 2×
  storage writes before de-duplication).

## Findings

1. **Hot standby gives gap-free recordings across a primary crash** in this test; warm standby
   loses the detection + join time (~0.8 s here) and is correctly reported `PARTIAL`.
2. **Standby recorders must use distinct LiveKit identities.** The first attempt used the same
   identity for both; LiveKit evicted the primary when the standby joined, so the "hot" run was
   really a single recorder (detected because 0 duplicates were found).
3. **Cost:** hot standby doubles recorder ingest and storage writes (both capture everything). From
   E2 (one recorder, 48 speakers) that is ≈ 2 × 30 % of a core and 2 × 0.35 MiB/s per meeting —
   *derived, not measured with two recorders at 300 Users.*
4. A `PARTIAL` status is always explainable (sequence gaps and recorder gaps are recorded).

## Not shown (no high-availability claim)

- Failover at 300 Users / 48 speakers; recorders on different hosts; SFU node failure; network
  partition between recorder and SFU (heartbeat freezes would be detected the same way, untested);
  deduplication/merge of real Ogg files (the PoC verifies via the packet index); storage upload.
- **High availability is not claimed.**
