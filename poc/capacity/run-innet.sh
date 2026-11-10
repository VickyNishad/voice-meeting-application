#!/usr/bin/env bash
# Runs the capacity benchmark with the load generator inside the Docker network
# (bypasses Docker Desktop port forwarding) and samples container stats.
# Usage: capacity/run-innet.sh <users> <speakers> <tag> [extra capacity flags...]
set -u
USERS=$1; SPEAKERS=$2; TAG=$3; shift 3
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
RAW="$ROOT/docs/poc/raw"
mkdir -p "$RAW"
STATS="$RAW/stats-$TAG.csv"
: > "$STATS"
( while true; do
    docker stats --no-stream --format "{{.Name}};{{.CPUPerc}};{{.MemUsage}};{{.NetIO}}" \
      voicemeeting-livekit-bench-1 capgen 2>/dev/null | sed "s/^/$(date +%s);/" >> "$STATS"
  done ) &
SAMPLER=$!
trap 'kill $SAMPLER 2>/dev/null' EXIT
MSYS_NO_PATHCONV=1 docker run --rm --name capgen --network voicemeeting_default \
  -v "$(cygpath -m "$ROOT/poc" 2>/dev/null || echo "$ROOT/poc"):/poc" \
  -v "$(cygpath -m "$ROOT/.env" 2>/dev/null || echo "$ROOT/.env"):/env/.env:ro" \
  -v gomodcache:/go/pkg/mod -v gobuildcache:/root/.cache/go-build -w /poc golang:1.26 \
  go run ./capacity -env-file /env/.env -ws-url ws://livekit-bench:7880 -http-url http://livekit-bench:7880 \
  -prom-url http://livekit-bench:6789/metrics -container "" \
  -users "$USERS" -speakers "$SPEAKERS" -evil 10 -window 30s -parallel 25 "$@" 2>/dev/null \
  | tee "$RAW/capacity-$TAG.txt"
