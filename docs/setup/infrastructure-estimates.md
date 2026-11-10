# Infrastructure for the blocked measurements — specifications and cost estimates

Status (product owner, 2026-11-08): **both tasks stay blocked; nothing is purchased or
provisioned.** This document only prepares the decision. Prices are **estimates** from third-party
price aggregators (sources below), not from an AWS quote; confirm them in the AWS Pricing
Calculator before approving.

Assumptions:

- AWS **ap-southeast-1 (Singapore)**, because the Neon database runs on AWS in that region
  (lowest backend↔database latency; risk T-21).
- On-demand Linux prices, 730 h per month, all instances in **one availability zone** using private
  IPs (traffic between them is then not charged; cross-AZ traffic is).
- Sizing is derived from the single-machine E2 runs (`poc/raw/capacity-R*-summary.txt`): each User
  generator process (75 Users) used 1.2–1.7 cores, the SFU 1.3–1.6 cores and ≤ 0.9 GiB,
  the recorder ~0.3 core and ~35 MiB. These are **benchmark sizes, not production sizing**:
  no production capacity is claimed.

## A. E2 re-run: 300 Users + 48 speakers with separate generator machines

Purpose: generators on machines separate from the SFU/recorder/backend, so generator stalls cannot
be mistaken for SFU or recorder limits. Required outputs (from the product owner): generator CPU,
memory, network, dropped events, speaker delivery, recorder gaps; additionally G-PTT-2 (48
simultaneous per-press grants at 300 Users) and the hot-standby recorder pair under load.

| Role | Instance | vCPU / RAM | Why this size | $/h | $/month if left running |
|---|---|---|---|---|---|
| SFU + recorder pair (hot standby) | c7i.2xlarge | 8 / 16 GiB | SFU ~1.6 cores + 2 × 0.3 core recorders, ≥ 60 % headroom | 0.4116 | 300.47 |
| User generator 1 (150 Users + Host) | c7i.2xlarge | 8 / 16 GiB | ~3.5 cores measured-equivalent, ≥ 50 % headroom | 0.4116 | 300.47 |
| User generator 2 (150 Users) | c7i.2xlarge | 8 / 16 GiB | as above | 0.4116 | 300.47 |
| Backend + Redis (for G-PTT-2 grants) | c7i.large | 2 / 4 GiB | API + workers + guard; Neon stays the database | 0.1029 | 75.12 |
| Disks | gp3, 4 × 30 GB | | OS + recordings of a few runs | | 11.52 (0.096 $/GB-month) |
| Public IPv4 (SSH/control) | 4 addresses | | | 0.005 each | 14.60 |
| **Total** | | | | **≈ 1.37 $/h** | **≈ 1,003 $/month** |

**This is a benchmark campaign, not a permanent environment.** Run time, not months, is what
matters: e.g. 3 working sessions × 8 h = 24 h ≈ **$33 compute + ~$3 disks/IPv4 for the days kept**,
then everything is terminated. Internet egress is negligible (results and logs only).

## B. Backend host in ap-southeast-1 (T-21: database latency and press-to-first-audio)

Purpose: measure what the ~0.5 s of the current ~0.6 s press-to-first-audio becomes when the
backend sits next to Neon (currently ~90 ms per query round trip from this machine).

| Role | Instance | vCPU / RAM | $/month |
|---|---|---|---|
| Backend + Redis + LiveKit SFU (single host for the measurement) | c7i.large | 2 / 4 GiB | 75.12 |
| Disk | gp3 30 GB | | 2.88 |
| Public IPv4 | 1 | | 3.65 |
| Internet egress (test clients) | ~10 GB at $0.12/GB | | ~1.20 |
| **Total** | | | **≈ $83 / month**, or ≈ $0.11 / h for a measurement session |

Notes:

- LiveKit on the same host keeps the measurement about the database distance; with 2 bots it needs
  little CPU. A real deployment would size the SFU separately (see A).
- TLS (wss/https) is required in production by the configuration validator; a measurement host
  needs a DNS name and certificate, or runs with `APP_ENV=local` (then it is explicitly not a
  production-like test).
- Clients for the measurement: the existing Go bots run on the same host (pure server-side
  latency) **and** from this machine (adds the user's real network path); both should be reported.
- Neon costs are not included (existing project).

## Cheaper alternatives (not evaluated, no recommendation yet)

- Spot instances for the benchmark (A): typically much cheaper, but can be reclaimed mid-run.
- Other providers with a Singapore location: published 2026 prices conflicted across sources
  (two Hetzner price increases in 2026), so no figure is given here.

## Sources (third-party, retrieved 2026-11-08)

- c7i.large / c7i.xlarge / c7i.2xlarge ap-southeast-1 on-demand ($0.1029 / $0.2058 / $0.4116 per h):
  DoiT price pages — https://www.doit.com/compute/spot/ap-southeast-1/c7i.large ,
  https://www.doit.com/compute/spot/ap-southeast-1/c7i.xlarge ,
  https://www.doit.com/compute/spot/ap-southeast-1/c7i.2xlarge ; c7i.large also on
  https://aws-pricing.com/c7i.large.html
- gp3 $0.096/GB-month in ap-southeast-1: https://aws-pricing.com/ap-southeast-1.html
- Internet egress $0.12/GB (first 10 TB) from Singapore: https://egresscost.com/aws/ap-southeast-1
- Public IPv4 $0.005/h: AWS's published charge for public IPv4 addresses (not re-verified today).
