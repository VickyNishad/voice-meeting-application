# Capacity benchmark — split-room design (ADR-0003 gates G1, G2-at-scale, G4, G6)

> **Status (product owner, 2026-11-08): NOT a valid 300-User capacity pass.** All runs used one
> saturated machine (SFU, generators and recorder together). A re-run with generator machines
> separate from the recorder/backend workload is required and has **not been done** — this
> environment has a single machine and no cloud access. Required for the re-run: generator
> CPU, memory, network, dropped events, speaker delivery and recorder gaps.

Date: 2026-11-07 · Code: `poc/capacity/` · Raw output: `docs/poc/raw/`

**Bottom line:** on this development machine, one LiveKit node served **300 Users + 1 Host** in the
split-room design with **≥ 99.9 % Host audio delivery to every User**, **48 simultaneous PTT
speakers received by the Host at ≥ 95.5 %**, and **zero audio leakage to modified clients**, in
three consecutive runs — **but only after replacing LiveKit's single-port UDP mode with a UDP port
range**. With single-port mode, Host audio delivery degraded to 58–89 % at 300 Users. This is
evidence for G1/G4/G6 on local hardware; it is **not** production capacity approval (see
Limitations).

## Setup

| Item | Value |
|---|---|
| SFU | LiveKit `v1.13.11`, single node, Docker Desktop (WSL2), 14 vCPU / 8 GB shared by everything |
| Clients | Go bots (`server-sdk-go v2.19.0`), each User = 2 room connections (LISTEN + TALK), default 2 peer connections per room |
| Audio | Opus 32 kb/s, 20 ms frames (50 packets/s per stream); Host tone in LISTEN; speakers' tones in TALK |
| Measurement | 30 s steady-state window after 5 s warm-up; RTP packets received per stream vs. 50 pkt/s; LiveKit Prometheus counters (SFU truth); `docker stats` sampling |
| Pass thresholds | Host delivery ≥ 95 % for every User; PTT at Host ≥ 95 % for every speaker; 0 packets to modified clients |

Modified clients: 10 Users (2 per generator) subscribing to everything they can see in both rooms.

## Results

| Run | Users | Speakers | Generators | LiveKit UDP | Host→Users delivery | PTT at Host | Leak | SFU in/out pkt/s | LiveKit CPU avg/max | Mem max | Net out |
|---|---|---|---|---|---|---|---|---|---|---|---|
| A1 | 100 | 10 | 1 (Windows host) | single port (via Docker port proxy) | 100/100 @ 1.000 | 10/10 | 0 | — | 74 % / 93 % | 248 MiB | 8.6 Mb/s |
| A2 | 200 | 10 | 1 (Windows host) | single port (proxy) | 200/200 @ 1.000 | 10/10 | 0 | — | 167 % / 182 % | 465 MiB | 16.6 Mb/s |
| A3 | 300 | 10 | 1 (Windows host) | single port (proxy) | **0/300 @ 0.772** | 10/10 | 0 | — | 195 % / 200 % | 663 MiB | 19.3 Mb/s |
| B1 | 300 | 10 | 1 (in Docker net) | single port | **0/300 @ 0.887** | 10/10 | 0 | 550 / 15,437 | — | — | — |
| B2 | 300 | 10 | 3 | single port | 300/300 @ 0.989 | 10/10 | 0 | 550 / 16,061 | 170 % / 177 % | 743 MiB | 26.0 Mb/s |
| B3 | 300 | 10 | 3, single-PC mode | single port | **0/293 @ 0.741**, 7 join failures | **0/10 @ 0.771** | 0 | 468 / 15,226 | 186 % / 317 % | 993 MiB | 17.2 Mb/s |
| B4 | 300 | 50 | 3 (Host + speakers in gen 1) | single port | **0/300 @ 0.683** | **0/50 @ 0.602** | 0 | 1,722 / 16,681 | 172 % / 191 % | 814 MiB | 18.4 Mb/s |
| B5 | 300 | 48 | 1 Host + 4 User gens | single port | **0/300 @ 0.582** | 48/48 @ 0.998 | 0 | 2,448 / 17,383 | 132 % / 148 % | 820 MiB | 17.4 Mb/s |
| **C1** | **300** | **48** | 1 Host + 4 User gens | **port range** | **300/300 @ 1.000** | **48/48 @ 1.000** | **0** | 2,456 / 17,409 | 156 % / 189 % | 826 MiB | 27.4 Mb/s |
| **C2** | 300 | 48 | same | port range | **300/300 @ 1.000** | **48/48 @ 0.961 (min 0.955)** | **0** | 2,450 / 17,391 | 142 % / 155 % | 1,008 MiB | 27.1 Mb/s |
| **C3** | 300 | 48 | same | port range | **300/300 @ 0.999** | **48/48 @ 0.999** | **0** | 2,482 / 17,394 | 154 % / 225 % | 886 MiB | 27.0 Mb/s |

Expected SFU rates for 300 Users + 48 speakers: in = 50 (Host) + 48 × 50 = 2,450 pkt/s;
out = 300 × 50 (Host to Users) + 48 × 50 (speakers to Host) = 17,400 pkt/s. C1–C3 match within 1.5 %.

Join performance (C runs): 75 Users per generator joined both rooms in 3.5–4.4 s with 25 concurrent
joins; p95 per-User join (two rooms) ≈ 2.0–2.3 s; 0 join failures.

## Diagnosis of the failures (each step changed one variable)

1. **A3 (77 %)** and **B1 (89 %)**: a single load-generator process receiving 300 streams over
   600 connections fell behind. Prometheus proved the SFU forwarded 99.6 % (B1), and splitting
   the Users over three generators (B2) restored ~99 %. → harness limit, not SFU.
2. **B4 (68 %)**: the Host and 50 publishers shared one busy generator; the SFU *received* only
   1,722 of 2,550 expected packets/s. → publisher-side harness limit; fixed by isolating the Host
   (B5: PTT 99.8 %).
3. **B5 (58 %)**: SFU in/out counters were at the expected values, yet **every** User in **four
   independent processes** lost the same 42 %, so loss occurred after LiveKit counted the packets
   as sent. In single-port mode all ~17,400 pkt/s leave one UDP socket in bursts (300 copies per
   20 ms Host frame); LiveKit warns at startup that the kernel UDP buffer (425,984 bytes) is below
   its recommended 5,000,000. **Changing only** `udp_port` → `port_range_start/end` (one socket
   per connection) produced C1–C3 at ~100 %. → **SFU host network tuning is required**: either a
   UDP port range, or raised `net.core.rmem_max/wmem_max` (+ LiveKit buffer settings) if single-port
   mode is kept. Raising the Docker VM kernel limits was not attempted here (requires a privileged
   host-level change; not authorised in this environment).
4. **B3 single-PC mode**: worse on every metric (join timeouts, SFU buffer warnings). Not used.

## Gate status (ADR-0003)

| Gate | Evidence | Status |
|---|---|---|
| G1 capacity 300 + 1 | C1–C3 pass (local hardware) | ✅ local; ⏳ production-sized Linux host, real network |
| G2 isolation at scale | 0 leaked packets in every run (10 modified clients among 300) | ✅ |
| G4 Host delivery + simultaneous PTT | 300/300 ≥ 99.9 %; 48 concurrent speakers ≥ 95.5 % | ✅ local |
| G6 resources | per 300-User meeting: **~1.4–1.6 CPU cores avg (peak 2.25), ~0.8–1.0 GiB RAM, ~27 Mb/s out + ~5 Mb/s in** at the SFU | ✅ measured locally; cost in currency not computed (instance type/pricing not chosen) |
| G3, G5 | Flutter two-room, reconnect, background | ⏳ Phase 5/6 |

## Limitations (read before using these numbers)

- **Same machine for SFU and load generators** (generators used ~1.2–1.9 cores each): numbers are
  for this host only; CPU contention may inflate SFU CPU and mask or cause loss.
- **One meeting only.** Multiple concurrent meetings (E8) not yet measured.
- **No real network:** container bridge, ~0 RTT, no loss/jitter, no TURN/TCP fallback, no NAT.
- **Bots, not Flutter apps;** no mobile CPU/battery data; synthetic constant tones (Opus DTX/VBR
  behaviour of speech not exercised).
- `docker stats` sampled every ~2 s (3–15 samples/window); short CPU spikes may be missed.
- Bandwidth figures include SRTP/UDP/IP overhead as seen by the container.
- One run (C2) showed lower PTT reception at the Host (95.5–96.1 %) while the SFU forwarded the
  expected rate — the Host bot's receive path is the likely cause, but this was not proven.

## Production implications

- Configure LiveKit with a **UDP port range** (or tuned kernel buffers if single-port is required by
  the network design) — Phase 9 deployment checklist.
- Re-run C-series on a Linux host sized like production, with generators on separate machines, and
  with several concurrent meetings, before production approval.

## Reproduce

```bash
docker compose --profile bench up -d livekit-bench      # port-range config, Prometheus on :6789
poc/capacity/run-split.sh 300 4 50 my-run               # 1 Host gen + 4 User gens, 48 speakers
```
