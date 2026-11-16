#!/usr/bin/env bash
# Shared UAT/PROD deployment helpers. Sourced by scripts/{uat,prod}/{build,deploy}.sh,
# which set TARGET_ENV=uat|prod before sourcing. Never prints secret values and
# never runs destructive commands (no `down -v`, no volume or database removal).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
: "${TARGET_ENV:?TARGET_ENV must be set by the calling script}"
case "$TARGET_ENV" in uat | prod) ;; *) echo "TARGET_ENV must be uat or prod" >&2; exit 2 ;; esac
ENV_FILE="${ENV_FILE:-$REPO_ROOT/.env.$TARGET_ENV}"
COMPOSE_FILE="$REPO_ROOT/deploy/$TARGET_ENV/docker-compose.yml"

die() { echo "ERROR: $*" >&2; exit 1; }

env_value() { # env_value KEY -> value from ENV_FILE (quotes stripped), never echoed by callers
  sed -nE "s/^[[:space:]]*(export[[:space:]]+)?$1[[:space:]]*=[[:space:]]*(.*)$/\2/p" "$ENV_FILE" | tail -1 | sed -E "s/^['\"]//; s/['\"]$//"
}

# Validates that ENV_FILE is a complete configuration for TARGET_ENV.
validate_env_file() {
  [ -f "$ENV_FILE" ] || die "$ENV_FILE not found (copy .env.$TARGET_ENV.example and fill it in on the $TARGET_ENV host)"
  local problems=()
  [ "$(env_value APP_ENV)" = "$TARGET_ENV" ] || problems+=("APP_ENV must be $TARGET_ENV in $ENV_FILE")
  [ "$(env_value STORAGE_PROVIDER)" = "s3" ] || problems+=("STORAGE_PROVIDER must be s3 in $TARGET_ENV")
  [ -z "$(env_value LOCAL_RECORDING_PATH)" ] || problems+=("LOCAL_RECORDING_PATH must not be set in $TARGET_ENV")
  case "$(env_value S3_PREFIX)" in "$TARGET_ENV" | "$TARGET_ENV"/*) ;; *) problems+=("S3_PREFIX must start with $TARGET_ENV/") ;; esac
  [ -n "$(env_value DATABASE_EXPECTED_NAME)" ] || problems+=("DATABASE_EXPECTED_NAME is required")
  if grep -qE '^[^#]*CHANGE_ME' "$ENV_FILE"; then problems+=("$ENV_FILE still contains CHANGE_ME placeholders"); fi
  if [ "${#problems[@]}" -gt 0 ]; then
    printf 'Refusing to continue: %s is not a valid %s configuration:\n' "$ENV_FILE" "$TARGET_ENV" >&2
    printf '  - %s\n' "${problems[@]}" >&2
    exit 1
  fi
  local db; db="$(env_value DATABASE_URL | sed -E 's#^[a-z]+://[^@]*@([^/:?]+)[^/]*/([^?]+).*#host=\1 db=\2#')"
  echo "Environment: $TARGET_ENV | database $db | storage s3://$(env_value S3_BUCKET)/$(env_value S3_PREFIX)"
}

# Validates the Flutter config file for TARGET_ENV (no placeholders, https).
validate_flutter_config() { # validate_flutter_config <app-dir>
  local f="$REPO_ROOT/$1/config/$TARGET_ENV.json"
  [ -f "$f" ] || die "$f not found"
  grep -q "\"APP_ENV\": *\"$TARGET_ENV\"" "$f" || die "$f must set APP_ENV=$TARGET_ENV"
  if grep -qE '\.invalid|CHANGE_ME' "$f"; then die "$f still has a placeholder API_BASE_URL; set the real $TARGET_ENV API URL"; fi
  grep -q '"API_BASE_URL": *"https://' "$f" || die "$f: API_BASE_URL must use https"
  if grep -qE '"API_BASE_URL": *"https?://(localhost|127\.|10\.|192\.168\.)' "$f"; then die "$f points to a local/DEV host"; fi
}

compose() { docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"; }

confirm_typed() { # confirm_typed "<expected text>" "<prompt>"
  local answer
  read -r -p "$2 Type '$1' to continue: " answer
  [ "$answer" = "$1" ] || die "confirmation did not match; nothing was changed"
}
