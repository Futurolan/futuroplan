#!/usr/bin/env bash
# Development: Vite on 0.0.0.0:8080 (hot reload), which forwards /api to the
# backend on 127.0.0.1:8081. The backend restarts when a Go or SQL file changes.
set -euo pipefail
cd "$(dirname "$0")/.."

export FUTUROPLAN_ADDR=127.0.0.1:8081
export FUTUROPLAN_DATA="${FUTUROPLAN_DATA:-$PWD/data/dev}"
mkdir -p "$FUTUROPLAN_DATA" .tools
bin=.tools/futuroplan-dev
backend=
vite=
cleanup() { [ -n "$backend" ] && kill "$backend" 2>/dev/null; [ -n "$vite" ] && kill "$vite" 2>/dev/null; wait; }
trap cleanup EXIT
trap 'exit 0' INT TERM

(cd web && exec node node_modules/vite/bin/vite.js --host 0.0.0.0 --port 8080 --strictPort) &
vite=$!

stamp() { find cmd internal migrations web/embed.go go.mod \( -name '*.go' -o -name '*.sql' -o -name go.mod \) -printf '%p %T@\n' | sort | cksum; }
last=
while kill -0 "$vite" 2>/dev/null; do
	now=$(stamp)
	if [ "$now" != "$last" ]; then
		last=$now
		if go build -o "$bin" ./cmd/futuroplan; then
			if [ -n "$backend" ]; then kill "$backend" 2>/dev/null || true; wait "$backend" || true; fi
			"$bin" &
			backend=$!
		fi
	fi
	sleep 1
done
