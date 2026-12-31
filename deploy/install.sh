#!/usr/bin/env bash
# Installe ou met à jour FuturoPLAN, sans aucun accès à Internet.
#   ./install.sh                                         instance locale
#   ./install.sh --en-ligne https://futuroplan.exemple.fr  instance en ligne
# Une mise à jour garde les réglages : ./install.sh suffit dans les deux cas.
set -euo pipefail
cd "$(dirname "$0")"

fail() { echo "Erreur : $*" >&2; exit 1; }

online=
case "${1-}" in
"") ;;
--en-ligne)
	online=${2-}
	[[ $online =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?/?$ ]] || fail "indique l'adresse publique, par exemple : ./install.sh --en-ligne https://futuroplan.exemple.fr"
	;;
*) fail "option inconnue : $1" ;;
esac
bind=${FUTUROPLAN_BIND:-}
if [ -n "$bind" ] && ! [[ $bind =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
	fail "FUTUROPLAN_BIND attend une adresse IP de ce serveur, sans port, ou 0.0.0.0 pour toutes."
fi

command -v docker >/dev/null || fail "Docker n'est pas installé."
docker info >/dev/null 2>&1 || fail "Docker ne répond pas, ou cet utilisateur n'a pas le droit de l'utiliser."
docker compose version >/dev/null 2>&1 || fail "Docker Compose n'est pas installé."

if [ -n "$online" ]; then
	if [ -e .env ] && ! grep -q '^COMPOSE_FILE=compose.online.yaml' .env; then
		fail "une instance locale est déjà installée dans ce dossier. Extrais l'archive ailleurs pour l'instance en ligne."
	fi
	[ -e .env ] || cp .env.online.example .env
	sed -i "s|^FUTUROPLAN_ONLINE_URL=.*|FUTUROPLAN_ONLINE_URL=${online%/}|" .env
fi
# Gardés dans .env, pour que la prochaine mise à jour les reprenne.
if grep -qs '^COMPOSE_FILE=compose.online.yaml' .env; then
	if [ -n "${FUTUROPLAN_PORT:-}" ]; then sed -i "s/^FUTUROPLAN_PORT=.*/FUTUROPLAN_PORT=$FUTUROPLAN_PORT/" .env; fi
	if [ -n "$bind" ]; then sed -i "s/^FUTUROPLAN_BIND=.*/FUTUROPLAN_BIND=$bind/" .env; fi
fi
if [ ! -e .env ]; then
	cp .env.example .env
	port=${FUTUROPLAN_PORT:-}
	# Docker « rootless » ne peut pas ouvrir les ports sous 1024.
	if [ -z "$port" ] && docker info --format '{{.SecurityOptions}}' | grep -q rootless; then port=8080; fi
	if [ -n "$port" ]; then sed -i "s/^FUTUROPLAN_PORT=.*/FUTUROPLAN_PORT=$port/" .env; fi
fi

echo "Chargement de l'image..."
docker load --quiet --input image.tar.gz

echo "Démarrage..."
if ! docker compose up --detach --wait --wait-timeout 120; then
	docker compose logs --tail 20 >&2 || true
	fail "FuturoPLAN n'a pas démarré. Si le port est déjà pris, change FUTUROPLAN_PORT dans .env puis relance ./install.sh. Si FUTUROPLAN_BIND y figure, ce doit être une adresse de ce serveur, ou 0.0.0.0."
fi

if key=$(docker compose exec -T futuroplan futuroplan link-key 2>/dev/null); then
	echo
	echo "L'instance en ligne est prête : $(sed -n 's/^FUTUROPLAN_ONLINE_URL=//p' .env)"
	target=$(docker compose port futuroplan 8080)
	echo "Le reverse proxy doit envoyer cette adresse vers http://${target/#0.0.0.0:/<adresse IP de ce serveur>:} (voir EN-LIGNE.md)."
	case $target in
	0.0.0.0:*) echo "Ce port est ouvert à tout le réseau du serveur. EN-LIGNE.md explique comment le réserver au reverse proxy." ;;
	127.*) echo "Si le reverse proxy est sur une autre machine : FUTUROPLAN_BIND=0.0.0.0 ./install.sh" ;;
	esac
	echo
	echo "Sur l'instance locale : Menu, Instance en ligne. Clé de liaison : $key"
	exit
fi

port=$(docker compose port futuroplan 8080 | sed 's/.*://;q')
[ "$port" = 80 ] && suffix= || suffix=":$port"
echo
echo "FuturoPLAN est prêt. Adresses d'accès :"
for ip in $(hostname -I 2>/dev/null); do
	case $ip in
	*:* | 172.17.*) ;; # IPv6, réseau interne de Docker
	*) echo "  http://$ip$suffix" ;;
	esac
done
if code=$(docker compose exec -T futuroplan futuroplan setup-code 2>/dev/null); then
	echo
	echo "Code pour créer le premier administrateur : $code"
fi
