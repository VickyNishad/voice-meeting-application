#!/usr/bin/env bash
# Builds all UAT/PROD artifacts. Called by scripts/{uat,prod}/build.sh (TARGET_ENV set).
#   - backend Docker image (voicemeeting-backend:$TARGET_ENV) + configuration check
#   - Admin Dashboard web   -> admin-dashboard/build/web-$TARGET_ENV
#   - User App web          -> user-app/build/web-$TARGET_ENV
#   - User App Android      -> release APK (requires the release signing setup, see docs)
# iOS must be built on macOS:  flutter build ipa --dart-define-from-file=config/$TARGET_ENV.json
source "$(dirname "${BASH_SOURCE[0]}")/deploy-common.sh"

validate_env_file
validate_flutter_config admin-dashboard
validate_flutter_config user-app

echo "== backend image"
compose build backend
compose run --rm --no-deps --entrypoint /app/api backend --check-config

echo "== admin dashboard (web)"
(cd "$REPO_ROOT/admin-dashboard" && flutter pub get &&
  flutter build web --release --dart-define-from-file="config/$TARGET_ENV.json" -o "build/web-$TARGET_ENV")

echo "== user app (web + android)"
(cd "$REPO_ROOT/user-app" && flutter pub get &&
  flutter build web --release --dart-define-from-file="config/$TARGET_ENV.json" -o "build/web-$TARGET_ENV" &&
  flutter build apk --release --dart-define-from-file="config/$TARGET_ENV.json")

echo "Built $TARGET_ENV artifacts. Nothing was deployed."
