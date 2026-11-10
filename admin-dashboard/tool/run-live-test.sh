#!/usr/bin/env bash
# Runs test/live against a real backend on a throwaway database:
# create DB → migrate → bootstrap Super Admin → start API on :58090 →
# flutter test test/live → stop API → drop DB. Never touches the dev database.
#
# .env is loaded only into the backend's subshells: exporting it into the
# Flutter tool's environment made `flutter test` hang on Windows (observed;
# cause not isolated).
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DB="vmlive_$(date +%s)"
SA_USER="live-sa"
# Test mailboxes are plus-addresses of the sender account (mail reaches its owner, no bounces).
MAIL_BASE=$(set -a; . "$ROOT/.env"; set +a; echo "${SMTP_FROM:?SMTP_FROM not set}")
plus() { echo "${MAIL_BASE%@*}+$1@${MAIL_BASE#*@}"; }
SA_PASS="$(head -c 18 /dev/urandom | base64 | tr -d '/+=')Aa1!"

# Throwaway database on the test server (TEST_DATABASE_URL — the hosted Neon server; the
# application database itself is never touched). Mail goes through the configured SMTP server
# (Gmail); test accounts use plus-addresses of LIVE_MAIL_BASE so mail reaches its owner.
test_base() { (set -a; . "$ROOT/.env"; set +a; echo "${TEST_DATABASE_URL:?TEST_DATABASE_URL not set}"); }
with_db() { local b; b=$(test_base); local q="${b#*\?}" p="${b%%\?*}"; echo "${p%/*}/$1?$q"; }
backend_env() {
  set -a; . "$ROOT/.env"; set +a
  export DATABASE_URL="$(with_db "$DB")" API_HTTP_ADDR=":58090"
}
psql_admin() { MSYS_NO_PATHCONV=1 docker run --rm postgres:17 psql "$(test_base)" -qc "$1" >/dev/null; }

cleanup() {
  if [ -n "${API_PID:-}" ]; then kill "$API_PID" 2>/dev/null || true; fi
  taskkill //F //IM api-live.exe >/dev/null 2>&1 || true
  psql_admin "DROP DATABASE IF EXISTS $DB WITH (FORCE)" || true
}
trap cleanup EXIT

psql_admin "CREATE DATABASE $DB"
(
  backend_env
  cd "$ROOT/backend"
  go run ./cmd/migrate up >/dev/null
  BOOTSTRAP_SUPER_ADMIN_PASSWORD="$SA_PASS" go run ./cmd/bootstrap --username "$SA_USER" \
    --display-name "Live SA" --email "$(plus "live-sa-$DB")" >/dev/null
  go build -o bin/api-live.exe ./cmd/api
)
( backend_env; exec "$ROOT/backend/bin/api-live.exe" > "$ROOT/backend/bin/api-live.log" 2>&1 ) &
API_PID=$!
for _ in $(seq 1 30); do curl -sf http://localhost:58090/readyz >/dev/null && break; sleep 1; done

cd "$ROOT/admin-dashboard"
LIVE_MAIL_BASE="$MAIL_BASE" LIVE_API_BASE_URL=http://localhost:58090 LIVE_SA_USERNAME="$SA_USER" LIVE_SA_PASSWORD="$SA_PASS" \
  flutter test test/live/live_backend_test.dart --reporter expanded
