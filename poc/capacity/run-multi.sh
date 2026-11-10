#!/usr/bin/env bash
# Multi-generator capacity run inside the Docker network.
# Generator 1 runs the Host, K speakers and 10 modified clients; generators
# 2..G add plain listening Users to the same rooms. Measurement windows are
# aligned with -window-start.
# Usage: capacity/run-multi.sh <total-users> <generators> <speakers> <tag> [extra flags...]
set -u
TOTAL=$1; G=$2; SPEAKERS=$3; TAG=$4; shift 4
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
RAW="$ROOT/docs/poc/raw"; mkdir -p "$RAW"
POC=$(cygpath -m "$ROOT/poc" 2>/dev/null || echo "$ROOT/poc")
ENVF=$(cygpath -m "$ROOT/.env" 2>/dev/null || echo "$ROOT/.env")
PER=$(( TOTAL / G ))
TS=$(date +%s); L="cap-l-$TS"; T="cap-t-$TS"
START=$(( TS + 45 ))

# Build once (linux/amd64) so every generator starts quickly.
MSYS_NO_PATHCONV=1 docker run --rm -v "$POC:/poc" -v gomodcache:/go/pkg/mod -v gobuildcache:/root/.cache/go-build \
  -w /poc -e CGO_ENABLED=0 golang:1.26 go build -o /poc/bin/capacity ./capacity || exit 1

STATS="$RAW/stats-$TAG.csv"; : > "$STATS"
( while true; do
    docker stats --no-stream --format "{{.Name}};{{.CPUPerc}};{{.MemUsage}};{{.NetIO}}" \
      $(docker ps --format '{{.Names}}' | grep -E '^(voicemeeting-livekit-bench-1|capgen)') 2>/dev/null \
      | sed "s/^/$(date +%s);/" >> "$STATS"
  done ) &
SAMPLER=$!
trap 'kill $SAMPLER 2>/dev/null; docker rm -f $(docker ps -aq --filter name=capgen) >/dev/null 2>&1' EXIT

common=(-env-file /env/.env -ws-url ws://livekit-bench:7880 -http-url http://livekit-bench:7880 -container ""
        -listen-room "$L" -talk-room "$T" -window 30s -parallel 25 -window-start "$START")
run() { # name, args...
  local name=$1; shift
  MSYS_NO_PATHCONV=1 docker run --rm --name "$name" --network voicemeeting_default \
    -v "$POC:/poc" -v "$ENVF:/env/.env:ro" -w /poc golang:1.26 /poc/bin/capacity "${common[@]}" "$@" 2>/dev/null
}
run capgen1 -users "$PER" -speakers "$SPEAKERS" -evil 10 -prom-url http://livekit-bench:6789/metrics "$@" \
  > "$RAW/capacity-$TAG-gen1.txt" &
P1=$!
sleep 8   # rooms created by generator 1
PIDS=()
for i in $(seq 2 "$G"); do
  run "capgen$i" -no-host -users "$PER" -speakers 0 -evil 0 -id-prefix "g$i-" "$@" > "$RAW/capacity-$TAG-gen$i.txt" &
  PIDS+=($!)
done
wait $P1 "${PIDS[@]}"
for i in $(seq 1 "$G"); do
  echo "--- generator $i"; grep -E 'users_joined|join_seconds|host_audio|ptt_at_host|isolation|generator_cpu|WARNING|window_start' "$RAW/capacity-$TAG-gen$i.txt"
done
echo "--- SFU (Prometheus, generator 1 window)"; grep -E 'packet_total|packet_bytes' "$RAW/capacity-$TAG-gen1.txt"
