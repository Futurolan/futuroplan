#!/usr/bin/env bash
# Commandes de maintenance de FuturoPLAN.
set -euo pipefail
cd "$(dirname "$0")"
case "${1-} ${2-}" in
"link-key --new")
	docker compose exec -T futuroplan futuroplan "$@"
	exec docker compose restart
	;;
esac
case "${1-}" in
setup-code | reset-password | link-key | version) exec docker compose exec -T futuroplan futuroplan "$@" ;;
start) exec docker compose up --detach --wait ;;
stop) exec docker compose stop ;;
status) exec docker compose ps ;;
logs) exec docker compose logs --tail 200 --follow ;;
esac
cat <<'AIDE'
Utilisation : ./futuroplan.sh <commande>

  setup-code                    affiche le code de création du premier administrateur
  setup-code --new              le remplace, tant qu'aucun administrateur n'existe
  reset-password <identifiant>  donne un nouveau mot de passe à un compte
  link-key                      affiche la clé de liaison (instance en ligne seulement)
  link-key --new                la remplace, puis redémarre
  start, stop, status, logs     démarre, arrête, état, journal
  version                       version installée
AIDE
