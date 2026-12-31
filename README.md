# FuturoPLAN

Supervision réseau sur plan, pour les LAN Parties de l'association FuturoLAN : les équipements sont placés sur les plans des halls, avec leur état en temps réel. Pensée pour le téléphone, sur le terrain, et sans aucun accès à Internet.

- **Installer** : avec un fichier `compose.yaml` et un fichier `.env`, voir [deploy/image/LISEZMOI.md](deploy/image/LISEZMOI.md). Sur un serveur sans Internet, avec une archive, voir [deploy/LISEZMOI.md](deploy/LISEZMOI.md).
- **Développer** : `make help` liste les commandes. Il faut Go, Node.js et Docker.
- **Comprendre** : la spécification est dans [docs/SPEC.md](docs/SPEC.md).

## Instance en ligne

Facultative, pour consulter hors du réseau de la LAN et recevoir les notifications. Elle s'installe avec la même archive, derrière un reverse proxy : voir [deploy/EN-LIGNE.md](deploy/EN-LIGNE.md). C'est la variable `FUTUROPLAN_ONLINE_URL` qui fait d'une instance une instance en ligne.

## Publier une version

1. Dans `CHANGELOG.md`, donner au contenu de « Non publié » un titre comme `## 1.0.0 (15 janvier 2027)`, puis fusionner dans `main`.
2. Sur GitHub, « Releases », « Draft a new release » : créer le tag `v1.0.0` sur `main` et publier.
3. GitHub construit l'image, la teste, la publie sous `ghcr.io/futurolan/futuroplan:1.0.0`, puis joint à la version `compose.yaml`, `env.example` et l'archive hors ligne. En cas d'échec, rien n'est publié : relancer depuis l'onglet « Actions ».

Une version marquée « pre-release » ne devient pas `latest`.

## Licence

Code sous [licence MIT](LICENSE). Les noms et logos des fabricants, dans `web/src/assets/brands`, sont des marques de leurs propriétaires. Ils servent seulement à reconnaître un équipement, sans lien avec FuturoPLAN ni accord de leur part, et ne sont pas couverts par cette licence.

## Parc simulé

`make sim` lance 500 équipements fictifs qui répondent au ping et en SNMP, avec leurs voisins LLDP et leur trafic, sur un réseau Docker isolé. `./scripts/sim.sh` liste les commandes, par exemple :

```bash
./scripts/sim.sh down sw-6400sr-distri-001
./scripts/sim.sh traffic sw-5200tx-010 90   # ses liens sont presque saturés
./scripts/sim.sh snmp sw-5200tx-010 off     # il ne répond plus qu'au ping
```

`make demo` lance en plus l'application, déjà remplie avec ce parc, sur le port 8090. Une panne provoquée par la commande ci-dessus apparaît sur le plan en une trentaine de secondes. `make demo-stop` arrête et efface tout. L'installation habituelle n'est pas touchée.

`make test-load` charge une installation à part, limitée à 2 cœurs et 4 Go : 1 000 équipements simulés, 30 pages ouvertes, des placements, des pannes, puis des arrêts brutaux. Il vérifie qu'aucune fausse panne n'apparaît et qu'aucun placement confirmé n'est perdu, et écrit ses mesures dans `.tools/load-test.json`. Il faut environ 6 minutes, avec le PC au repos.

## TV d'affichage

Ouvrir `http://<adresse>/tv` dans le navigateur de la TV, puis saisir le code affiché depuis un téléphone : Menu, « TV d'affichage ». Un clic sur la TV passe en plein écran. Désactiver la mise en veille de la TV ou du mini-PC : l'application ne peut pas toujours l'empêcher.

## Simuler ses propres équipements

`make trial` copie l'installation de ce PC et la lance sur le port 8091, avec les mêmes comptes. Tous les équipements de l'événement actif y répondent au ping, quelle que soit leur adresse, sans que rien ne sorte de ce PC. L'installation n'est que lue, et dans la copie le nom des événements commence par « SIMULATION ».

```bash
./scripts/trial.sh down all            # rien n'est encore branché
./scripts/trial.sh up all              # tout arrive d'un coup
./scripts/trial.sh down 'BORNE-*'       # toute une série
./scripts/trial.sh traffic 'sw-*' 90   # leurs liens sont presque saturés, 0 pour l'habitude
./scripts/trial.sh snmp all off        # plus que le ping, « on » pour rétablir
./scripts/trial.sh cable BORNE-001 sw-4100x-poe-009   # rebranché sur un autre switch
./scripts/trial.sh reset               # tout revient à la normale
./scripts/trial.sh links               # à quoi chaque équipement est relié
```

- Le câblage est supposé d'après les types et les rôles : un switch d'accès dépend d'un switch de distribution, une borne d'un switch PoE. Éteindre un switch rend muet ce qui est derrière lui.
- Ils répondent aussi en SNMP et LLDP. Les communautés de l'installation ne sont pas copiées : la copie a la sienne, déjà réglée. Les liens simulés se créent seuls en moins d'une minute, uniquement dans la copie.
- La copie n'est jamais reliée à l'instance en ligne et n'envoie aucune notification.
- Ce qui est ajouté ou modifié dans la copie y est simulé aussitôt, mais n'est pas reporté dans l'installation.
- La copie part de la dernière copie interne de l'installation, faite au plus tard 15 minutes après un changement.
- `make trial-stop` arrête tout et efface la copie. `make trial` en refait alors une nouvelle.
