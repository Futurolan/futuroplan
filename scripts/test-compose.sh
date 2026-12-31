#!/usr/bin/env bash
# Installs the image like a user of GitHub does, with compose.yaml and .env only,
# as a local then as an online instance. The image comes from this computer:
# nothing is downloaded or published. Uses its own Docker projects and volumes.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$1
tag=ghcr.io/futurolan/futuroplan:$version
work=$(mktemp -d)
step() { printf '\n== %s\n' "$*"; }
fail() { echo "FAILED: $*" >&2; exit 1; }
known=$(docker image ls --quiet "$tag")
cleanup() {
	for d in local online; do (cd "$work/$d" 2>/dev/null && docker compose down --volumes --timeout 2 >/dev/null 2>&1) || true; done
	[ -n "$known" ] || docker image rm "$tag" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT
docker tag "futuroplan:$version" "$tag"

# prepare <directory> <port> <public address>
prepare() {
	mkdir "$work/$1"
	cp deploy/image/compose.yaml "$work/$1/"
	sed "s|^FUTUROPLAN_VERSION=.*|FUTUROPLAN_VERSION=$version|; s|^FUTUROPLAN_PORT=.*|FUTUROPLAN_PORT=$2|; s|^FUTUROPLAN_ONLINE_URL=.*|FUTUROPLAN_ONLINE_URL=$3|; s|^COMPOSE_PROJECT_NAME=.*|COMPOSE_PROJECT_NAME=futuroplan-compose-$1|" deploy/image/env.example >"$work/$1/.env"
}
prepare local 18082 ""
prepare online 18083 https://plan.example.org
app() { docker compose exec -T futuroplan futuroplan "$@"; }

step "Local instance"
cd "$work/local"
docker compose up --detach --wait --wait-timeout 120 --quiet-pull
[ "$(app version)" = "$version" ] || fail "wrong version"
code=$(app setup-code)
curl -fsS -m 5 -H 'Content-Type: application/json' -c "$work/cookies" -d "{\"code\":\"$code\",\"username\":\"admin\",\"password\":\"mot de passe e2e\"}" http://127.0.0.1:18082/api/setup >/dev/null
curl -fsS -m 5 -b "$work/cookies" http://127.0.0.1:18082/api/about | grep -qF "\"$version\"" || fail "the page does not know its version"
[ "$(docker compose exec -T futuroplan printenv FUTUROPLAN_TRUSTED_PROXIES)" = "" ] || fail "the local instance trusts a proxy"
docker compose exec -T futuroplan sh -c 'ls /usr/share/doc/futuroplan/licenses | grep -q gosnmp' || fail "licences missing"
curl -fsS -m 5 -D - http://127.0.0.1:18082/licences.txt | grep -q '^Content-Type: text/plain' || fail "the licences of the interface cannot be read"

step "Data are kept when the container is made again"
docker compose down 2>/dev/null
docker compose up --detach --wait --wait-timeout 120 2>/dev/null
if app setup-code >/dev/null 2>&1; then fail "the accounts are lost"; fi

step "Online instance"
cd "$work/online"
docker compose up --detach --wait --wait-timeout 120
[ "$(app link-key | wc -c)" = 33 ] || fail "no link key"
curl -fsS -m 5 http://127.0.0.1:18083/api/session | grep -q '"mirror":{' || fail "not an online instance"
docker compose exec -T futuroplan printenv FUTUROPLAN_TRUSTED_PROXIES | grep -qF 192.168.0.0/16 || fail "a reverse proxy would be refused"
printf '\nCompose installation: all checks passed\n'
