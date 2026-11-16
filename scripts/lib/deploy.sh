#!/usr/bin/env bash
# Deploys the backend stack for UAT/PROD on the target host. Called by
# scripts/{uat,prod}/deploy.sh (TARGET_ENV set). Usage:
#   deploy.sh                 build + start/update backend and Redis
#   deploy.sh --migrate       additionally apply migrations first (explicit, confirmed)
# Never destructive: no `down`, no volume removal, no database reset.
source "$(dirname "${BASH_SOURCE[0]}")/deploy-common.sh"

MIGRATE=0
for a in "$@"; do
  case "$a" in
  --migrate) MIGRATE=1 ;;
  *) die "unknown option $a (supported: --migrate)" ;;
  esac
done

validate_env_file
if [ "$TARGET_ENV" = "prod" ]; then
  confirm_typed "deploy prod" "You are about to deploy to PRODUCTION."
fi

compose build backend
# Full configuration validation inside the image (no connections are made).
compose run --rm --no-deps --entrypoint /app/api backend --check-config

if [ "$MIGRATE" = 1 ]; then
  db="$(env_value DATABASE_EXPECTED_NAME)"
  compose --profile migrate run --rm migrate version
  confirm_typed "$db" "Apply pending migrations to the $TARGET_ENV database '$db'?"
  compose --profile migrate run --rm migrate --confirm-database "$db" up
else
  # The API refuses to start on an outdated schema; show the version for clarity.
  compose --profile migrate run --rm migrate version
fi

compose up -d redis backend
echo "Waiting for the backend to become healthy..."
for _ in $(seq 1 40); do
  state="$(docker inspect -f '{{.State.Health.Status}}' "voicemeeting-$TARGET_ENV-backend-1" 2>/dev/null || true)"
  [ "$state" = "healthy" ] && { echo "$TARGET_ENV backend is healthy."; exit 0; }
  sleep 3
done
die "backend did not become healthy; inspect: docker compose -f deploy/$TARGET_ENV/docker-compose.yml --env-file .env.$TARGET_ENV logs backend"
