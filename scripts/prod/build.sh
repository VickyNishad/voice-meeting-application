#!/usr/bin/env bash
# PROD build. See docs/deployment/DEPLOYMENT.md. Validates .env.prod before doing anything.
TARGET_ENV=prod exec bash "$(dirname "${BASH_SOURCE[0]}")/../lib/build.sh" "$@"
