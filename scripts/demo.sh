#!/usr/bin/env bash
# Runs the application on the simulated fleet, already filled in.
# demo.sh start <version> | stop
set -euo pipefail
cd "$(dirname "$0")/.."
export DEMO_VERSION=${2:-${DEMO_VERSION:-none}} DEMO_PORT=${DEMO_PORT:-8090}
compose=(docker compose -f "${DEMO_COMPOSE:-deploy/compose.demo.yaml}")
case "${1-}" in
start)
	"${compose[@]}" up --detach --wait
	code=$("${compose[@]}" exec -T futuroplan futuroplan setup-code 2>/dev/null) || code=
	[ -z "$code" ] || DEMO_CODE=$code DEMO_LINKS=$(./scripts/sim.sh csv-links) node scripts/demo.mjs "http://127.0.0.1:$DEMO_PORT" < <(./scripts/sim.sh csv)
	echo
	echo "Démonstration prête, avec le compte « admin » et le mot de passe « demonstration » :"
	for ip in $(hostname -I); do
		case $ip in *:* | 172.*) ;; *) echo "  http://$ip:$DEMO_PORT" ;; esac
	done
	echo "Simuler une panne : ./scripts/sim.sh down BORNE-007 (puis « up BORNE-007 »)"
	echo "Tout arrêter et effacer la démonstration : make demo-stop"
	;;
stop)
	"${compose[@]}" down --volumes --timeout 5
	./scripts/sim.sh stop
	;;
*)
	echo "demo.sh start <version> | stop" >&2
	exit 1
	;;
esac
