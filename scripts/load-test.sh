#!/usr/bin/env bash
# The whole application under load, limited to a small server, then stopped
# brutally again and again. Its own installation: nothing else is touched.
# load-test.sh <version> | stop
set -euo pipefail
cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME=futuroplan-charge DEMO_COMPOSE=deploy/compose.states.yaml SIM_COMPOSE=deploy/compose.states.yaml
export SIM_NET=2 SIM_HALVES=2 SIM_TAG=${SIM_TAG:-dev} DEMO_PORT=${LOAD_PORT:-8098} DEMO_VERSION=${1:-none}
# The small server of the specification.
export APP_CPUS=${APP_CPUS:-2} APP_MEMORY=${APP_MEMORY:-4g} APP_RESTART=unless-stopped
[ "${1-}" != stop ] || exec docker compose -f "$DEMO_COMPOSE" --profile check down --volumes --timeout 5
[ -n "${LOAD_KEEP-}" ] || trap '"$0" stop >/dev/null 2>&1 || true' EXIT
./scripts/demo.sh start "$1" >/dev/null
mkdir -p .tools
export LOAD_REPORT=${LOAD_REPORT:-.tools/load-test.json}
DEMO_URL=http://127.0.0.1:$DEMO_PORT node scripts/load-test.mjs
