#!/usr/bin/env bash
# 300-User recorder benchmark: run-split.sh load + one hidden recorder container.
# Usage: capacity/run-recorder.sh <total-users> <user-generators> <total-speakers> <tag>
set -u
TOTAL=$1; G=$2; SPK=$3; TAG=$4
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
RAW="$ROOT/docs/poc/raw"; mkdir -p "$RAW"
POC=$(cygpath -m "$ROOT/poc" 2>/dev/null || echo "$ROOT/poc")
ENVF=$(cygpath -m "$ROOT/.env" 2>/dev/null || echo "$ROOT/.env")
MSYS_NO_PATHCONV=1 docker run --rm -v "$POC:/poc" -v gomodcache:/go/pkg/mod -v gobuildcache:/root/.cache/go-build \
  -w /poc -e CGO_ENABLED=0 golang:1.26 go build -o /poc/bin/recorder-bench ./recorder-bench || exit 1

# run-split.sh derives room names and the window start from its own clock; read
# them back from the host generator's container arguments.
"$ROOT/poc/capacity/run-split.sh" "$TOTAL" "$G" "$SPK" "$TAG" > "$RAW/capacity-$TAG-summary.txt" 2>&1 &
SPLIT=$!
ARGS=""
for _ in $(seq 1 120); do
  ARGS=$(docker inspect capgen1 --format '{{range .Args}}{{.}} {{end}}' 2>/dev/null) && [ -n "$ARGS" ] && break
  sleep 1
done
L=$(echo "$ARGS" | grep -o 'cap-l-[0-9]*' | head -1)
T=$(echo "$ARGS" | grep -o 'cap-t-[0-9]*' | head -1)
START=$(echo "$ARGS" | grep -o -- '-window-start [0-9]*' | awk '{print $2}')
echo "rooms=$L,$T window_start=$START"
sleep 6 # rooms are created by the host generator
MSYS_NO_PATHCONV=1 docker run --rm --name caprec --network voicemeeting_default -v "$POC:/poc" -v "$ENVF:/env/.env:ro" \
  golang:1.26 /poc/bin/recorder-bench -listen-room "$L" -talk-room "$T" -window-start "$START" -window 30s \
  > "$RAW/capacity-$TAG-recorder.txt" 2>/dev/null &
REC=$!
wait $SPLIT
wait $REC
cat "$RAW/capacity-$TAG-summary.txt"
echo "--- recorder"
cat "$RAW/capacity-$TAG-recorder.txt"
