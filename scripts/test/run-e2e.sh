#!/usr/bin/env bash
# Runs the Playwright suite in its own network namespace, where the only interface is
# loopback. Containers that start or stop on a shared agent change the host's
# interfaces, and Chromium then drops its open requests with ERR_NETWORK_CHANGED, even
# to 127.0.0.1. Builds on one agent can also serve the application on the same port.
#
# Run from frontend/: ../scripts/test/run-e2e.sh [playwright arguments]

set -Eeuo pipefail

if ! command -v bwrap >/dev/null; then
  echo "Isolated browser tests need bubblewrap (bwrap). Without it, use: npm run test:e2e" >&2
  exit 2
fi
exec bwrap --unshare-net --die-with-parent --dev-bind / / npm run test:e2e -- "$@"
