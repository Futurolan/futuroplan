#!/usr/bin/env bash
# Runs the application on a copy of the installation of this computer, as if its
# devices were there. The installation itself is only read.
# trial.sh start <version> | stop | <command of the simulator>
set -euo pipefail
cd "$(dirname "$0")/.."
export TRIAL_PORT=${TRIAL_PORT:-8091} TRIAL_SOURCE=${TRIAL_SOURCE:-futuroplan_data}
compose=(docker compose -f deploy/compose.trial.yaml)
case "${1-}" in
start)
	export TRIAL_VERSION=${2:?version}
	if ! docker volume inspect "$TRIAL_SOURCE" >/dev/null 2>&1; then
		echo "Aucune installation à copier sur ce PC (volume $TRIAL_SOURCE)." >&2
		exit 1
	fi
	"${compose[@]}" run --rm --no-TTY prepare
	"${compose[@]}" up --detach --wait
	echo
	echo "Simulation prête, avec les comptes habituels :"
	for ip in $(hostname -I); do
		case $ip in *:* | 172.* | 198.1[89].*) ;; *) echo "  http://$ip:$TRIAL_PORT" ;; esac
	done
	echo "Commandes de panne : ./scripts/trial.sh"
	echo "Tout arrêter et effacer la copie : make trial-stop"
	;;
stop) "${compose[@]}" --profile prepare down --volumes --timeout 5 ;;
*) "${compose[@]}" exec -T simulator /simulator "$@" ;;
esac
