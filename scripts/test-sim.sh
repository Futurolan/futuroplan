#!/usr/bin/env bash
# Real pings through the virtual network, for each scenario.
set -euo pipefail
cd "$(dirname "$0")/.."
# Its own fleet: a demonstration may be running.
export SIM_COMPOSE=deploy/compose.states.yaml
docker compose -f "$SIM_COMPOSE" up --detach simulator
sim=./scripts/sim.sh
trap '$sim stop >/dev/null 2>&1 || true' EXIT

expect() { # <description> <number of answers>
	local out
	out=$($sim check 2>/dev/null)
	[ "$(tail -1 <<<"$out")" = "$2 réponses sur 500" ] || { echo "FAILED: $1"; tail -5 <<<"$out"; exit 1; }
	echo "ok: $1, $2 answers"
}

$sim reset >/dev/null
expect "everything works" 500
$sim down BORNE-007 >/dev/null
expect "isolated failure" 499
$sim reset >/dev/null
$sim loss BORNE-007 100 >/dev/null
expect "packet loss" 499
$sim reset >/dev/null
behind=$($sim down sw-6400sr-distri-003 | sed -n 's/.* \([0-9]*\) muets.*/\1/p')
[ "$behind" -ge 20 ]
expect "distribution switch lost, with $behind devices behind" $((499 - behind))
$sim reboot sw-6400sr-distri-003 15 >/dev/null
expect "distribution switch restarting" $((499 - behind))
# The check above must end before the switch is back.
$sim status | grep -q redémarre || { echo "FAILED: the check took too long to be reliable"; exit 1; }
for _ in $(seq 20); do $sim status | grep -q redémarre || break; sleep 1; done
expect "distribution switch back" 500
