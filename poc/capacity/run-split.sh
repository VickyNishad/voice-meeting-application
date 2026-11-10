#!/usr/bin/env bash
# Like run-multi.sh, but the Host runs alone in generator 1 and Users/speakers/
# modified clients are spread over generators 2..G+1, so no single generator is
# both the Host publisher and a heavy receiver.
# Usage: capacity/run-split.sh <total-users> <user-generators> <total-speakers> <tag> [extra flags...]
set -u
TOTAL=$1; G=$2; SPK=$3; TAG=$4; shift 4
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
RAW="$ROOT/docs/poc/raw"; mkdir -p "$RAW"
POC=$(cygpath -m "$ROOT/poc" 2>/dev/null || echo "$ROOT/poc")
ENVF=$(cygpath -m "$ROOT/.env" 2>/dev/null || echo "$ROOT/.env")
PER=$(( TOTAL / G )); SPER=$(( SPK / G )); EPER=$(( 10 / G )); [ "$EPER" -lt 1 ] && EPER=1
TS=$(date +%s); L="cap-l-$TS"; T="cap-t-$TS"; START=$(( TS + 45 ))

MSYS_NO_PATHCONV=1 docker run --rm -v "$POC:/poc" -v gomodcache:/go/pkg/mod -v gobuildcache:/root/.cache/go-build \
  -w /poc -e CGO_ENABLED=0 golang:1.26 go build -o /poc/bin/capacity ./capacity || exit 1

STATS="$RAW/stats-$TAG.csv"; : > "$STATS"
( while true; do
    docker stats --no-stream --format "{{.Name}};{{.CPUPerc}};{{.MemUsage}};{{.NetIO}}" voicemeeting-livekit-bench-1 2>/dev/null \
      | sed "s/^/$(date +%s);/" >> "$STATS"
  done ) &
SAMPLER=$!
trap 'kill $SAMPLER 2>/dev/null; docker rm -f $(docker ps -aq --filter name=capgen) >/dev/null 2>&1' EXIT

common=(-env-file /env/.env -ws-url ws://livekit-bench:7880 -http-url http://livekit-bench:7880 -container ""
        -listen-room "$L" -talk-room "$T" -window 30s -parallel 25 -window-start "$START")
run() { local name=$1; shift
  MSYS_NO_PATHCONV=1 docker run --rm --name "$name" --network voicemeeting_default \
    -v "$POC:/poc" -v "$ENVF:/env/.env:ro" -w /poc golang:1.26 /poc/bin/capacity "${common[@]}" "$@" 2>/dev/null; }

run capgen1 -users 0 -speakers 0 -evil 0 -prom-url http://livekit-bench:6789/metrics "$@" > "$RAW/capacity-$TAG-gen1.txt" &
P1=$!; sleep 8; PIDS=()
for i in $(seq 2 $(( G + 1 ))); do
  run "capgen$i" -no-host -users "$PER" -speakers "$SPER" -evil "$EPER" -id-prefix "g$i-" "$@" > "$RAW/capacity-$TAG-gen$i.txt" &
  PIDS+=($!)
done
wait $P1 "${PIDS[@]}"

echo "--- host generator"; grep -E 'ptt_at_host_all|window_start|WARNING|generator_cpu' "$RAW/capacity-$TAG-gen1.txt"
for i in $(seq 2 $(( G + 1 ))); do
  echo "--- generator $i"; grep -E 'users_joined|host_audio|isolation|generator_cpu|WARNING' "$RAW/capacity-$TAG-gen$i.txt"
done
echo "--- SFU"; grep -E 'packet_total' "$RAW/capacity-$TAG-gen1.txt"
S=$(grep window_start "$RAW/capacity-$TAG-gen1.txt" | awk '{print $2}')
"$ROOT/poc/capacity/window-stats.sh" "$STATS" voicemeeting-livekit-bench-1 "$S" 30
