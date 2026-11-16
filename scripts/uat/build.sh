#!/usr/bin/env bash
# UAT build. See docs/deployment/DEPLOYMENT.md. Validates .env.uat before doing anything.
TARGET_ENV=uat exec bash "$(dirname "${BASH_SOURCE[0]}")/../lib/build.sh" "$@"
