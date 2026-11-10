#!/usr/bin/env bash
# E1 full run: egress latency + egress container resource samples.
cd "$(dirname "$0")/../../../poc" || exit 1
RAW=../docs/poc/raw
: > $RAW/e1-egress-stats.csv
( while true; do docker stats --no-stream --format "{{.Name}};{{.CPUPerc}};{{.MemUsage}}" voicemeeting-egress-1 | sed "s/^/$(date +%s);/" >> $RAW/e1-egress-stats.csv; done ) &
S=$!
go run ./egress-latency --env-file ../.env -trials 10 -composite-trials 5 2>/dev/null | grep -v "^20[0-9][0-9]/" > $RAW/e1-egress-latency.txt
kill $S
