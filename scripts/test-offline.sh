#!/usr/bin/env bash
# Installs the archive like on site, on a network without any way out, and
# signs in with each role by IP address over HTTP. Uses its own Docker project
# and its own volume, removed at the end.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
archive=$root/dist/futuroplan-$1.tar.gz
image=futuroplan:$1
work=$(mktemp -d)
export COMPOSE_PROJECT_NAME=futuroplan-offline-test COMPOSE_FILE=compose.yaml:offline.yaml FUTUROPLAN_PORT=18080

step() { printf '\n== %s\n' "$*"; }
fail() { echo "FAILED: $*" >&2; exit 1; }
remote=$work/online/futuroplan
# The online instance is another project, with the settings of its own .env.
on_line() (cd "$remote" && unset COMPOSE_FILE && FUTUROPLAN_PORT=18081 COMPOSE_PROJECT_NAME=futuroplan-offline-online "$@")
cleanup() { [ ! -d "$remote" ] || on_line docker compose down --volumes --timeout 2 >/dev/null 2>&1 || true; (cd "$work/futuroplan" && docker compose down --volumes --timeout 2 >/dev/null 2>&1) || true; rm -rf "$work"; }
trap cleanup EXIT

tar -C "$work" -xzf "$archive"
cd "$work/futuroplan"
# Published ports still work, but replies to outgoing connections never come back.
cat >offline.yaml <<'Y'
networks:
  default:
    driver_opts:
      com.docker.network.bridge.enable_ip_masquerade: "false"
services:
  futuroplan:
    dns: 192.0.2.1
Y

step "Install without the image in the cache"
docker image rm --force "$image" >/dev/null
# Docker itself could reach the Internet here: pull_policy must forbid it.
docker compose config | grep -q 'pull_policy: never' || fail "the image could be downloaded"
./install.sh | tee install.log
code=$(sed -n 's/^Code pour créer.* : //p' install.log)
[ -n "$code" ] || fail "no setup code"

step "No way out"
if docker compose exec -T futuroplan timeout 4 bash -c 'exec 3<>/dev/tcp/1.1.1.1/443' 2>/dev/null; then fail "the container reaches the Internet"; fi
if docker compose exec -T futuroplan timeout 4 getent hosts deb.debian.org >/dev/null; then fail "public names are resolved"; fi
echo ok

step "Lost setup code"
new=$(./futuroplan.sh setup-code --new)
[ -n "$new" ] && [ "$new" != "$code" ] || fail "code not renewed"
echo ok

step "Sign in with each role, in Chromium and WebKit"
ip=$(hostname -I | awk '{print $1}')
url=http://$ip:$FUTUROPLAN_PORT
(cd "$root/web" && FUTUROPLAN_E2E_URL=$url FUTUROPLAN_E2E_CODE=$new npx --no-install playwright test --trace off)
if ./futuroplan.sh setup-code --new 2>/dev/null; then fail "a setup code is given although an administrator exists"; fi

check_roles() {
	for u in admin edith victor; do
		curl -fsS -m 5 -o /dev/null -H 'Content-Type: application/json' -d "{\"username\":\"$u\",\"password\":\"mot de passe e2e\"}" "$url/api/session" || fail "$u cannot sign in"
	done
	echo ok
}
step "Brutal stop, then start: accounts are still there"
docker compose kill --signal KILL 2>/dev/null
docker compose up --detach --wait 2>/dev/null
check_roles

step "Same archive installed again: accounts are still there"
./install.sh >install2.log
if grep -q '^Code pour' install2.log; then fail "setup offered again"; fi
check_roles

step "Privileges"
docker compose exec -T futuroplan sh -c 'id -u; grep CapEff /proc/self/status; cat /proc/sys/net/ipv4/ping_group_range'
[ "$(docker compose exec -T futuroplan sh -c 'grep CapEff /proc/self/status' | awk '{print $2}')" = 0000000000000000 ] || fail "the container has privileges"
if docker compose logs 2>&1 | grep -E "$code|$new|mot de passe e2e"; then fail "a secret is in the logs"; fi

step "Online instance, from the same archive"
mkdir "$work/online"
tar -C "$work/online" -xzf "$archive"
if on_line ./install.sh --en-ligne http://plan.example.org >/dev/null 2>&1; then fail "an address without HTTPS is accepted"; fi
on_line ./install.sh --en-ligne https://plan.example.org | tee install3.log
key=$(sed -n 's/.*Clé de liaison : //p' install3.log)
[ ${#key} = 32 ] || fail "no link key"
if on_line ./futuroplan.sh reset-password admin >/dev/null 2>&1; then fail "a password is changed online"; fi
if on_line ./futuroplan.sh setup-code >/dev/null 2>&1; then fail "a setup code is given online"; fi
on_line ./futuroplan.sh link-key --new >/dev/null
[ "$(on_line ./futuroplan.sh link-key)" != "$key" ] || fail "key not renewed"
on_line ./install.sh >install4.log # an update needs no option
key=$(sed -n 's/.*Clé de liaison : //p' install4.log)
[ "$(on_line docker compose port futuroplan 8080)" = 0.0.0.0:18081 ] || fail "a reverse proxy on another machine cannot reach the online instance"
if FUTUROPLAN_BIND=127.0.0.1:8080 on_line ./install.sh >/dev/null 2>&1; then fail "a listening address with a port is accepted"; fi
FUTUROPLAN_BIND=127.0.0.1 on_line ./install.sh >/dev/null # proxy on the same machine
on_line ./install.sh >install5.log # the address is kept
[ "$(on_line docker compose port futuroplan 8080)" = 127.0.0.1:18081 ] || fail "the listening address is not kept"
grep -qF "Clé de liaison : $key" install5.log || fail "the link key is lost with the listening address"
FUTUROPLAN_BIND=0.0.0.0 on_line ./install.sh >/dev/null
echo ok

step "Link between the two containers"
docker network connect futuroplan-offline-online_default futuroplan-offline-test-futuroplan-1
as() { curl -sS -m 20 -b "$work/cookies" -c "$work/cookies" -H 'Content-Type: application/json' "$@"; }
as -o /dev/null -d '{"username":"admin","password":"mot de passe e2e"}' "$url/api/session"
as -f -X PUT -d "{\"url\":\"http://futuroplan-offline-online-futuroplan-1:8080\",\"key\":\"$key\"}" "$url/api/online"
echo
for _ in $(seq 60); do
	# As the reverse proxy would send it.
	login=$(curl -s -m 5 -i -H 'Host: plan.example.org' -H 'Origin: https://plan.example.org' -H 'X-Forwarded-Proto: https' -H 'Content-Type: application/json' \
		-d '{"username":"edith","password":"mot de passe e2e"}' "http://$ip:18081/api/session" || true)
	if grep -q '"username":"edith"' <<<"$login"; then break; fi
	sleep 1
done
grep -qi '^set-cookie: .*secure' <<<"$login" || fail "cannot sign in online, or the cookie is not reserved to HTTPS"
if on_line docker compose logs 2>&1 | grep -E "$key|mot de passe e2e"; then fail "a secret is in the logs"; fi
echo ok
printf '\nOffline installation: all checks passed\n'
