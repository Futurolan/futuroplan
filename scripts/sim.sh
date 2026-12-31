#!/usr/bin/env bash
# Commands of the simulator. Without argument: help.
set -euo pipefail
cd "$(dirname "$0")/.."
compose=(docker compose -f "${SIM_COMPOSE:-deploy/compose.sim.yaml}")
case "${1-}" in
check) exec "${compose[@]}" run --rm --no-TTY check ;;
stop) exec "${compose[@]}" --profile check down ;;
esac
exec "${compose[@]}" exec -T simulator /simulator "$@"
