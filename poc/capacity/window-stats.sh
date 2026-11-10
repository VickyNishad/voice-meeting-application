#!/usr/bin/env bash
# Summarise sampled docker stats for one container within [start, start+secs].
# Usage: window-stats.sh <stats.csv> <container> <start_unix> <secs>
CSV=$1; NAME=$2; START=$3; SECS=$4
awk -F';' -v n="$NAME" -v s="$START" -v e="$((START+SECS))" '
function bytes(x,  v){ gsub(/ /,"",x); v=x+0;
  if (x ~ /GiB$/) return v*1073741824; if (x ~ /MiB$/) return v*1048576; if (x ~ /KiB$/) return v*1024;
  if (x ~ /GB$/) return v*1e9; if (x ~ /MB$/) return v*1e6; if (x ~ /kB$/) return v*1e3; return v }
$2==n && $1>=s && $1<=e {
  c=$3; sub(/%/,"",c); c+=0; sum+=c; if (c>max) max=c; cnt++
  split($4,m,"/"); mem=bytes(m[1]); if (mem>memmax) memmax=mem
  split($5,io,"/"); rx=bytes(io[1]); tx=bytes(io[2])
  if (first=="") { first=$1; rx0=rx; tx0=tx } last=$1; rx1=rx; tx1=tx }
END { if (cnt==0) { print n": no samples in window"; exit }
  dt=last-first; if (dt<=0) dt=1
  printf "%s: cpu avg=%.0f%% max=%.0f%% (100%%=1 core, %d samples) mem max=%.0f MiB net in=%.2f Mbps out=%.2f Mbps\n",
    n, sum/cnt, max, cnt, memmax/1048576, (rx1-rx0)*8/dt/1e6, (tx1-tx0)*8/dt/1e6 }' "$CSV"
