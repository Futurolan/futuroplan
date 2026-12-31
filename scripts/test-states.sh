#!/usr/bin/env bash
# Real outages on the simulated fleet, checked on the map in a browser.
set -euo pipefail
cd "$(dirname "$0")/.."
# Its own application and its own fleet: a demonstration may be running.
export SIM_COMPOSE=deploy/compose.states.yaml DEMO_COMPOSE=deploy/compose.states.yaml
export DEMO_PORT=8097 DEMO_VERSION=$1
trap './scripts/demo.sh stop >/dev/null 2>&1 || true' EXIT
./scripts/demo.sh start "$1"
(cd web && DEMO_URL=http://127.0.0.1:$DEMO_PORT npx --no-install playwright test --config playwright.sim.config.ts --trace off)
