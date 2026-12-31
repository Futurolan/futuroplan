# FuturoPLAN

Application web de supervision réseau centrée sur la visualisation, pour les LAN Parties annuelles de l'association FuturoLAN. Des centaines de switches, bornes wifi et TV sont placés sur les plans des halls, avec leur état en temps réel. Utilisée surtout au téléphone, par l'équipe réseau, sur le terrain.

La spécification complète est dans `docs/SPEC.md`. **La lire avant de commencer une phase ou une fonctionnalité.** En cas de contradiction entre elle et le code, le signaler au lieu de trancher en silence.

**Contexte privé** (échéance, planning, inventaire, infrastructure) : `data/contexte-prive.md`, dans le dossier principal du projet, hors du dépôt. Le lire s'il existe, ne jamais le recopier dans un fichier suivi par Git : le dépôt est destiné à être public. En cas de retard, réduire le périmètre, pas la fiabilité.

## Priorités, dans l'ordre

1. L'état up/down affiché est juste et à jour.
2. L'interface est rapide et utilisable d'une main sur un téléphone.
3. Le déploiement et la maintenance restent simples.
4. Le reste : liens, trafic, LLDP.

## Stack

- **Backend** : Go, un seul binaire (API, collecteur et frontend embarqué)
- **Base** : SQLite embarquée dans le binaire, pilote en Go pur, mode WAL, requêtes SQL explicites, migrations versionnées, pas d'ORM
- **Frontend** : Vue 3 + TypeScript strict + Vite, PWA
- **Carte** : Leaflet en `CRS.Simple`
- **Temps réel** : Server-Sent Events (SSE)
- **Plans PDF** : Poppler puis libvips (tuiles), appelés en sous-processus
- **Déploiement** : Docker Compose

Prendre les versions stables à l'initialisation et les figer. Ne pas changer un élément de la stack ni ajouter une dépendance importante sans l'accord de l'utilisateur.

## Structure

```
cmd/futuroplan/      point d'entrée
cmd/simulator/       parc réseau simulé pour le développement
internal/api/        handlers HTTP, SSE, authentification, rôles
internal/collector/  ping, SNMP, LLDP, ordonnancement
internal/state/      calcul d'état et dépendances (logique pure, sans I/O)
internal/alerts/     regroupement et notifications push
internal/mirror/     liaison avec l'instance en ligne
internal/inventory/  règles de l'inventaire, import CSV (logique pure, sans I/O)
internal/plans/      conversion des PDF en tuiles
internal/store/      accès SQLite et copies internes
migrations/
deploy/              Compose, installation hors ligne, parc simulé
deploy/image/        installation depuis l'image publiée par GitHub
scripts/
testdata/plans/      plans fictifs et leur générateur
testdata/snmp/       relevés SNMP anonymisés, par constructeur
web/                 frontend
docs/SPEC.md
```

## Commandes

Dans le `Makefile` (`make help`), à garder à jour ici :

- `make dev` : backend et frontend avec rechargement, sur le port 8080
- `make sim` : lance le parc simulé. `./scripts/sim.sh` liste les commandes de panne
- `make trial` : copie l'installation de ce PC et simule la présence de ses équipements, sur le port 8091. `./scripts/trial.sh` liste les commandes de panne, `make trial-stop` efface la copie
- `make test` : tests backend (`go test -race`) et frontend. `make -j2 test` les lance en parallèle
- `make lint` : linters et vérification des types
- `make build` : image Docker
- `make e2e` : tests dans Chromium et WebKit, au format téléphone
- `make demo` : application déjà remplie sur le parc simulé, sur le port 8090. Arrêt et effacement : `make demo-stop`
- `make test-states` : vraies pannes sur le parc simulé, vérifiées sur la carte dans un navigateur
- `make test-sim` : vrais pings sur le parc simulé, scénario par scénario
- `make test-load` : 1 000 équipements simulés, 30 pages et coupures brutales, sur une installation à part limitée à 2 cœurs et 4 Go. Environ 6 minutes
- `make archive` : archive d'installation hors ligne, dans `dist/`
- `make test-offline` : installe l'archive sans Internet et la teste
- `make test-compose` : installe l'image avec `compose.yaml` et `.env` seulement, comme depuis GitHub, et la teste

Publier une version : voir `README.md`. Une release GitHub `v1.0.0` déclenche `.github/workflows/release.yml`.

Avant de déclarer une tâche terminée : `make lint` et `make test` passent. Pour un changement d'interface, vérifier aussi le rendu à 375 px de large.

## Poste de développement

PC dédié sous Debian 13, KDE Plasma (6 cœurs, **8 Go de RAM**), Docker rootless. Voir `docs/INSTALLATION-POSTE-DEV.md`.

- Économiser la mémoire : un seul worker Playwright, pas de tests navigateur pendant une construction d'image, services arrêtés quand ils ne servent plus.
- Le réseau local est bloqué par le pare-feu, c'est voulu. Utiliser le simulateur, ne pas chercher à contourner. Ne jamais utiliser `sudo` ni demander le mot de passe : si un paquet système manque, donner la commande à l'utilisateur, qui la lance lui-même.
- L'application écoute sur `0.0.0.0:8080`, pour être essayée depuis un téléphone.
- Tests navigateur sur Chromium et WebKit, au format téléphone.
- Travailler sur une branche et ouvrir une pull request par étape. Ne jamais pousser sur `main` ni fusionner soi-même.

## Règles impératives

- **Fonctionne sans aucun accès Internet**, de l'installation au redémarrage : ni CDN, ni police, ni carte en ligne, ni DNS requis, ni téléchargement sur place. Seule exception : la liaison avec l'instance en ligne, facultative. L'application sert surtout au montage, quand Internet n'est pas encore là.
- **Accès par adresse IP en HTTP toujours possible** sur l'instance locale, avec toutes les fonctions sauf la PWA et le push, qui viennent de l'instance en ligne. Ne jamais rendre une fonction dépendante d'une API réservée au HTTPS sans solution de repli.
- **Seule l'instance locale écrit** : celle en ligne lui transmet les modifications. Toute nouvelle route doit être classée dans `internal/api/mirror.go` (servie, transmise ou refusée en ligne), et toute nouvelle colonne dans `internal/store/replica.go` (recopiée ou non). Jamais de secret recopié.
- **Heures stockées en UTC**, affichées dans le fuseau réglé par l'administrateur (`Europe/Paris` par défaut), jamais dans celui du navigateur ou du serveur. Un changement d'heure peut avoir lieu pendant un événement.
- **Positions stockées en unités absolues depuis l'origine du plan**, jamais en pourcentage de sa taille. Remplacer un plan ne doit perdre ni décaler aucun équipement.
- **Un équipement est identifié par son nom complet** (`sw-poe-001`), jamais par son seul numéro, qui n'est pas unique.
- **Informations réelles hors du dépôt** : inventaire (noms, modèles, quantités, IP, adresses MAC), plans et dates des événements vont dans `data/`, ignoré par Git. Les tests utilisent des données fictives.
- **Réseau en lecture seule** : jamais de SNMP SET ni de modification de la configuration d'un équipement.
- **Rôles vérifiés côté serveur** sur chaque route. Masquer un bouton ne suffit pas.
- **Secrets SNMP** chiffrés en base, jamais renvoyés par l'API, jamais dans les logs, les tests ou le dépôt.
- **Ne jamais afficher un état périmé comme actuel** : si la collecte ou la connexion SSE s'arrête, l'interface le montre clairement.
- **Un équipement lent ou muet ne retarde pas les autres** : timeout sur chaque requête, concurrence bornée.
- **État jamais transmis par la couleur seule** : ajouter une forme ou une icône.
- **Thèmes clair et sombre** sur chaque écran, plan compris. Couleurs définies par variables CSS, jamais en dur dans un composant.
- **Aucune sauvegarde externe n'existe** : les données ne doivent survivre que grâce à l'application. Écritures durables, copies internes automatiques, reprise automatique, annulation des actions en masse (voir `docs/SPEC.md`, section 7).
- **La supervision ne dépend pas de la base** : l'état courant vit en mémoire. Si une écriture échoue (disque plein par exemple), la collecte et l'affichage continuent, et l'interface signale le problème.
- **Migrations** : copie automatique de la base avant chaque migration. Ne jamais modifier une migration déjà livrée, en créer une nouvelle.

## Conventions

- Code, noms et commits en anglais. Interface, documentation et échanges avec l'utilisateur en français.
- Mobile d'abord : écrire les styles pour 375 px, puis élargir. Zones tactiles d'au moins 44 px, aucune fonction accessible uniquement au survol.
- Privilégier les MIB standards. Isoler les cas propres à un constructeur dans un fichier dédié du collecteur, avec un test basé sur un relevé réel.
- Ne pas inventer d'OID : le vérifier dans la MIB ou dans un relevé. Sinon, demander un relevé à l'utilisateur.
- `internal/state` est testé de façon exhaustive : c'est le cœur de l'application.

## Travailler avec l'utilisateur

- Il connaît bien le réseau et PHP, mais ne maintient pas ce code : c'est le rôle de Claude. Expliquer les choix en termes simples, sans supposer qu'il connaît Go ou Vue.
- Avancer phase par phase (voir `docs/SPEC.md`), avec un résultat démontrable à la fin de chacune.
- Ne pas développer ce qui figure dans « Hors périmètre » sans demande explicite.
- Consigner toute décision structurante dans la section « Décisions » de `docs/SPEC.md`.
- Tenir `CHANGELOG.md` à jour, en français, dans le même commit que chaque changement visible pour l'utilisateur, l'installation ou le développement.
