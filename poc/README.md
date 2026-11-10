# Proofs of concept (not production code)

One Go module (`voicemeetingplatform/poc`, Go ≥ 1.26.8 — fetched automatically) with shared bot
code in `internal/lkbot`. Run every command from this directory.

| Experiment | Command | Results |
|---|---|---|
| E9 audio routing vs. modified clients | `go run ./audio-routing --env-file ../.env` | [docs/poc/e9-audio-routing-results.md](../docs/poc/e9-audio-routing-results.md) |
| Capacity (split rooms, 300 + 1) | `capacity/run-split.sh 300 4 50 <tag>` (needs `docker compose --profile bench up -d livekit-bench`) | [docs/poc/capacity-benchmark.md](../docs/poc/capacity-benchmark.md) |
| Recording (per-track recorder, E2–E5 small scale) | `go run ./recording --env-file ../.env -mode republish` | [docs/poc/recording-results.md](../docs/poc/recording-results.md) |
| Server-enforced PTT (grant/revoke latency, modified clients, token replay) | `go run ./ptt-grant --env-file ../.env` | [docs/poc/ptt-grant-results.md](../docs/poc/ptt-grant-results.md) |
| E1 Egress start/stop latency | `bash ../docs/poc/raw/run-e1.sh` (needs `--profile recording` egress) | [docs/poc/e1-egress-latency-results.md](../docs/poc/e1-egress-latency-results.md) |
| E2 recorder at 300 Users + 48 speakers | `capacity/run-recorder.sh 300 4 48 <tag>` (needs `--profile bench`) | [docs/poc/recorder-benchmark.md](../docs/poc/recorder-benchmark.md) |
| E6 recording failure cases | `go run ./recording-failures --env-file ../.env` | [docs/poc/e6-recording-failures-results.md](../docs/poc/e6-recording-failures-results.md) |

## Test media (generated, not committed)

```bash
mkdir -p testdata
for f in 440 660 880 990 1170 1630 2370; do
  docker run --rm -v "$PWD/testdata:/out" linuxserver/ffmpeg:latest -hide_banner -loglevel error -y \
    -f lavfi -i "sine=frequency=$f:duration=60" -ac 1 -ar 48000 -c:a libopus -b:a 32k \
    -frame_duration 20 -page_duration 20000 /out/tone_$f.ogg
done
docker run --rm -v "$PWD/testdata:/out" linuxserver/ffmpeg:latest -hide_banner -loglevel error -y \
  -f lavfi -i "sine=frequency=440:duration=900" -ac 1 -ar 48000 -c:a libopus -b:a 32k \
  -frame_duration 20 -page_duration 20000 /out/host_440_long.ogg
```

Git Bash on Windows: prefix `docker run` with `MSYS_NO_PATHCONV=1` and use `D:/…` paths for `-v`.
Outputs go to `out/` and `bin/` (gitignored).

### E1 noise source (Egress latency)

```bash
docker run --rm -v "$PWD/testdata:/out" linuxserver/ffmpeg:latest -hide_banner -loglevel error -y \
  -f lavfi -i "anoisesrc=d=180:c=white:a=0.3:seed=7" -ac 1 -ar 48000 -c:a libopus -b:a 32k \
  -frame_duration 20 -page_duration 20000 /out/noise.ogg
```
