# Journal des modifications

Ce qui change dans FuturoPLAN, du plus récent au plus ancien. Le détail technique est dans l'historique Git.

## 1.0.0 (31 décembre 2026)

### Nouveau design « Indigo » (31 décembre 2026)

#### Ajouté

- **Résumé des pannes en tête du Suivi** : le nombre de pannes en grand, puis une barre et le détail par état. Chaque état ouvre la liste des équipements concernés.
- **Suivi à côté du plan**, sur un écran d'ordinateur assez large : résumé, pannes en cours et avancement. Un clic sur une panne montre l'équipement sur le plan. Le bouton « Masquer le suivi », en haut à droite, laisse toute la place au plan. Le choix est gardé sur l'appareil.

#### Modifié

- **Couleurs et police** : l'indigo du logo de FuturoLAN remplace le bleu et le gris, en thème clair et sombre, plan compris. La police Saira est intégrée à l'application et ne demande pas Internet. Les couleurs des états et des liens gardent leur sens.
- **Navigation** : en haut sur un ordinateur, toujours en bas sur un téléphone.
- **Menu** : une icône par page, et trois groupes, « Pendant l'événement », « Préparation » et « Réglages ».
- **Équipements** : les filtres sont des boutons courts, remplis quand ils sont utilisés.
- **Écrans TV** : bandeau indigo, avec les compteurs et l'heure mieux détachés.
- **Icône de l'application** en indigo. Une application déjà installée sur un téléphone peut garder l'ancienne quelque temps.

### Installation depuis GitHub et page « À propos » (31 décembre 2026)

#### Ajouté

- **« À propos » dans le menu**, pour tous les comptes et sur les deux instances : version installée et journal des modifications. La page fonctionne sans Internet.
- **Installation avec un `compose.yaml` et un `.env` seulement** : à chaque version publiée sur GitHub, l'image est construite, testée et mise à disposition sur `ghcr.io/futurolan/futuroplan`. Le même fichier sert à l'instance locale et à celle en ligne. La notice est dans `deploy/image/LISEZMOI.md`.
- **Archive hors ligne jointe à chaque version**, pour un serveur sans Internet. Les installations faites avec l'archive continuent de fonctionner sans rien changer.
- **Licence MIT** : le code peut être réutilisé librement. Les logos restent la propriété de leurs marques.
- Pour le développement : `make test-compose`.

#### Modifié

- **Spécification** : ce qui décrit les équipements et les événements réels de l'équipe est retiré.

### Petits détails (30 décembre 2026)

#### Ajouté

- **Logo de la marque** dans la liste des équipements et en haut de leur fiche, pour 37 marques : Alcatel-Lucent, Allied Telesis, Arista, Aruba, Avaya, Axis, Cambium, Check Point, Cisco, D-Link, Dahua, Dell, DrayTek, Extreme Networks, F5, Fortinet, Hikvision, HP, HPE, Huawei, Juniper, Linksys, Meraki, MikroTik, Netgear, Nokia, OPNsense, Palo Alto, pfSense, Reolink, SonicWall, Sophos, TP-Link, Ubiquiti, WatchGuard, ZTE et Zyxel. Il suit la marque saisie, quelle que soit son écriture (« D-Link » ou « Dlink »). Les autres marques gardent l'affichage d'avant.
- **Bouton « Réinitialiser »** dans la page « Équipements », à la suite des filtres. Il apparaît dès qu'un filtre est choisi ou qu'une recherche est faite, et efface le tout.
- **Écrans TV** : le réglage « Regrouper les équipements proches » se désactive pour chaque TV. Tous les équipements sont alors affichés, même s'ils se chevauchent.

#### Modifié

- **Bouton « Placer »** de la carte : il n'affiche plus le nombre d'équipements restants.
- **Relier pendant l'ajout**, sur ordinateur : Maj + clic sur un équipement le relie au dernier posé, sans passer par « Terminer ». Pour partir d'un autre équipement déjà posé, clique d'abord dessus. « Annuler » et Ctrl + Z annulent aussi ces liens.
- **Message « … déplacé. Annuler »** : il disparaît au bout de 15 secondes. Ctrl + Z reste possible ensuite.
- **Bouton « Annuler »** pendant l'ajout : il donne le nom complet de ce qu'il annule, au lieu du seul numéro.
- **Édition d'un lien** : les champs s'appellent « Port local » et « Port distant ».
- **Compteurs des écrans TV** : les mentions sont centrées sous leur chiffre, et le total ne s'affiche plus à côté de « en ligne ».

#### Corrigé

- Pendant l'ajout sur ordinateur, un plan zoomé ne recouvre plus le bandeau des plans.
- **Équipements regroupés** : leur nombre est centré dans le cercle, y compris quand celui-ci est en pointillé.

### TV depuis l'instance en ligne (30 décembre 2026)

#### Ajouté

- **« TV d'affichage » dans le menu de l'instance en ligne** : associer une TV avec son code, la régler et la dissocier depuis un smartphone, même hors du wifi de l'événement. Il faut être éditeur ou administrateur, comme en local. Les TV restent branchées sur l'instance locale, et rien n'est modifié si elle est injoignable.

#### Modifié

- **« TV d'affichage »** : si la liste ne peut plus être lue, l'état des TV devient « inconnu » au lieu de rester sur « Connectée ».
- **Essais de code** : la limite s'applique à chaque compte. Les erreurs d'une personne ne bloquent plus ses collègues.

Les deux instances sont à mettre à jour, celle en ligne d'abord.

### Tout le stock pour chaque événement (29 décembre 2026)

#### Modifié

- **Plus d'équipements « prévus »** : tout l'inventaire peut être placé dans n'importe quel événement, sans l'y ajouter d'abord. Un équipement non placé est un spare : ni manquant, ni en alerte.
- **Supervision** : seuls les équipements placés sur les plans de l'événement actif sont supervisés, y compris pour l'équipement où le serveur est raccordé. S'il n'est pas placé, la page « Liens » le signale.
- **« Placer »** : une seule liste, groupée par type ou par rôle.
- **Suivi** : l'avancement compte les équipements posés et en ligne, et les spares par rôle.
- **Import CSV** : la case de fin d'import applique les IP du fichier aux équipements déjà placés.
- **Nouvel événement** : il peut reprendre les plans, les positions et les liens d'un autre.
- **Écrans TV** : seuls les équipements en service sont comptés.

#### Supprimé

- La case « Ajouter à » l'événement à la création, « Ajouter à l'événement » dans la sélection et « Reprendre la sélection ». Dans la sélection, « Retirer du plan » remplace « Retirer ».

#### Corrigé

- Annuler un placement fonctionne même si l'équipement a été relié entre-temps. Le lien est gardé.

La base ne change pas de format : plans, positions et liens existants sont conservés.

### Retouches d'affichage (29 décembre 2026)

#### Ajouté

- **Bouton « Voir tout le plan »** sur la carte, en bas à droite, au-dessus des autres. Il apparaît dès qu'une partie du plan sort de l'écran, y compris pendant un placement ou la création d'un lien.

#### Modifié

- **Onglets des plans** : le nombre d'équipements placés est écrit en toutes lettres (« 34 équipements »), en petit sous le nom du plan. Avant, un simple chiffre suivait le nom et semblait en faire partie.

### Plans vides (29 décembre 2026)

#### Ajouté

- **Un événement s'utilise sans importer de plan** : un nouvel événement reçoit un « Plan vide », une page blanche au format A3 où placer les équipements. Il disparaît tout seul à l'import du premier plan, sauf s'il a servi.
- **« Ajouter un plan vide »** dans la page « Plans », avec le nom de son choix, même si l'événement a déjà des plans.
- **« Utiliser un plan vide »** sur la carte d'un événement qui n'a aucun plan.
- **« Mettre un fond de carte »** sur un plan vide : PDF ou image, sans déplacer les équipements déjà placés.

Les événements et plans existants ne changent pas. L'instance en ligne affiche les plans vides sans avoir à être mise à jour.

### Application à installer (29 décembre 2026)

#### Ajouté

- **« Installer l'application »** dans le menu de l'instance en ligne : un bouton quand le navigateur le permet (Chrome, Edge), sinon les étapes à suivre, par exemple sur iPhone. FuturoPLAN a alors son icône et sa propre fenêtre, sur téléphone et sur ordinateur.
- **Page « Serveur injoignable »** quand l'instance en ligne ne répond pas à l'ouverture. Elle ne montre aucun état, et l'application s'ouvre d'elle-même dès que le serveur répond.
- **« Une nouvelle version de FuturoPLAN est disponible »** : un bandeau, avec un bouton, sur les pages restées ouvertes pendant une mise à jour. Aussi sur l'instance locale.

L'instance locale, en HTTP, ne s'installe pas : les navigateurs réservent cette fonction au HTTPS.

### Essai de charge (29 décembre 2026)

#### Ajouté

- **`make test-load`** : 1 000 équipements simulés et 30 pages ouvertes, sur une installation à part limitée à 2 cœurs et 4 Go. Des personnes placent des équipements pendant que des pannes surviennent, puis l'application est tuée à répétition. L'essai échoue si une fausse panne apparaît, si un placement confirmé est perdu ou si une panne met plus de 40 secondes à s'afficher.

#### Modifié

- Planning : plus de gel avant l'événement. Les réglages continueront pendant l'installation sur place.

L'application elle-même n'a pas changé. Mesures du 29 décembre, sur le PC de développement : pannes affichées en 25 à 32 secondes, 23 arrêts brutaux repris sans perte.

### Phase 5 : SNMP, LLDP et trafic (28 décembre 2026)

Testée sur le parc simulé. Il reste à la valider sur du vrai matériel.

#### Ajouté

- **Lecture SNMP** des switches et des firewalls, en v2c et en lecture seule. La communauté par défaut se saisit dans « Système », et un équipement peut avoir la sienne, dans « Supervision » sur sa fiche, avec un bouton « Tester ». Elles sont chiffrées, jamais réaffichées et jamais envoyées à l'instance en ligne.
- **Fiche d'un équipement** : nom annoncé, modèle, numéro de série, durée depuis le démarrage, état et débit de chaque port. S'il ne répond plus en SNMP, un avertissement le dit, sans changer son état.
- **Trafic des liens**, relevé toutes les 30 secondes : débit dans les deux sens et part de la capacité sur la fiche, avec une courbe sur 24 heures ou 7 jours.
- **Charge sur le plan** : un lien non mesuré est bleu et fin. Mesuré en SNMP, il est vert, orange à partir de 60 % et rouge à partir de 80 %. Il s'épaissit avec son trafic et affiche son pourcentage dès 60 %. La légende est dans « Affichage ».
- **Mesure par l'autre bout** : si un switch ne répond plus en SNMP, celui d'en face continue de mesurer le lien, et la fiche l'indique.
- **Liens créés automatiquement par LLDP**, signalés par une icône « LLDP » dans la fiche de l'équipement. Ils se modifient avec le crayon et deviennent alors des liens saisis à la main. Une saisie n'est jamais changée, et un lien supprimé ne revient pas tout seul. Un lien que LLDP ne voit plus est gardé, et signalé dans « Découverte ».
- **Page « Découverte »** : les liens à vérifier ou supprimés, les ports manquants des liens saisis, et les adresses MAC, marques et modèles absents de l'inventaire. Tout s'accepte à l'unité ou en masse, et s'annule. Ce qui a été saisi n'est jamais remplacé : les différences sont signalées, comme les voisins inconnus. Elle fonctionne aussi depuis l'instance en ligne, une fois celle-ci à jour.
- **Parc simulé** : les équipements répondent en SNMP et LLDP. `traffic` charge les liens d'un équipement, `snmp` coupe ses réponses SNMP, `cable` le rebranche ailleurs.
- **Simulation de ses propres équipements** (`make trial`, port 8091) : ils répondent aussi en SNMP et LLDP, sans rien à régler. La copie n'est jamais reliée à l'instance en ligne.

#### Modifié

- L'instance locale peut être plus récente que celle en ligne tant que les données recopiées ne changent pas. C'est le cas ici.

#### Corrigé

- Tests sur GitHub : la machine de GitHub refusait les pings sans privilège, ce qui faisait échouer la partie « backend ».

### Phase 4 : instance en ligne et notifications (28 décembre 2026)

#### Ajouté

- **Instance en ligne**, facultative : une seconde installation chez un hébergeur, en HTTPS, qui montre une copie de l'instance locale. Les plans, équipements, liens, états et comptes y arrivent tout seuls. L'instance locale appelle celle en ligne, donc aucun port n'est à ouvrir côté événement, et elle continue de fonctionner sans Internet.
- **Page « Instance en ligne »** (administrateur) : adresse, clé de liaison, état des envois.
- **Modifier depuis l'instance en ligne** : placer, déplacer, créer, remplacer ou supprimer un équipement ou un lien, mettre en maintenance, changer de mode, annuler. L'instance locale vérifie le compte et enregistre. Si elle est injoignable, rien n'est modifié et un message le dit.
- **« Données figées depuis 14:32 »** quand l'instance locale ne donne plus de nouvelles depuis 35 secondes. Les états sont alors estompés.
- **Notifications** sur téléphone et ordinateur, à activer dans Menu, « Notifications » de l'instance en ligne : une par panne avec le nombre d'équipements coupés, une au retour, un résumé au-delà de 3 pannes simultanées. Seulement en exploitation.
- **Pendant la production**, la notification est marquée « PRODUCTION », reste à l'écran, et un rappel part après 10 minutes si la panne dure.
- **Site muet** : une notification prévient après 3 minutes sans nouvelles de l'instance locale.
- Réglages par compte : types d'équipements, plans, pause de 1, 3 ou 8 heures.
- L'instance en ligne s'installe comme une application sur le téléphone. Sur iPhone, c'est nécessaire pour les notifications.
- Installation : `./install.sh --en-ligne https://…` et la notice `EN-LIGNE.md` (nginx, Caddy, Traefik). Elle écoute sur toutes les adresses du serveur, pour un reverse proxy placé sur une autre machine. `FUTUROPLAN_BIND` permet de restreindre.

#### Modifié

- Les comptes, réglages, événements, plans, imports et TV ne se gèrent que sur l'instance locale.

### Retours sur la phase 3 (28 décembre 2026)

#### Modifié

- **Relier en touchant le plan** : dans la fiche d'un équipement, « Relier à… », puis un appui sur l'autre équipement, et le lien est fait. Il s'annule aussitôt si besoin, et les ports s'ajoutent ensuite avec le crayon. La recherche par nom reste disponible, et on peut changer de plan entre les deux.
- **Raccourci sur ordinateur** : un équipement sélectionné, puis Maj + clic sur un autre les relie. Le premier reste sélectionné, pour en relier plusieurs à la suite.
- **Bouton des liens sur le plan** : il les affiche ou les masque, à la place de la case dans « Affichage ». Ceux de l'équipement ouvert restent visibles.
- **Supprimer un lien** : un bouton à côté du crayon, dans la fiche. « Annuler » le rend.
- **Raccordement du serveur** : un seul équipement. Une fois indiqué, les autres fiches ne le proposent plus. Pour le changer, le décocher dans sa fiche, accessible depuis la page « Liens ».

### Phase 3 : liens et TV (28 décembre 2026)

#### Ajouté

- **Liens entre équipements** : la fiche montre les voisins et leurs ports, et « Relier à… » en ajoute. Plusieurs équipements se relient d'un coup depuis la liste, et la nouvelle page « Liens » importe un CSV. Tout s'annule.
- **Liens sur le plan**, à afficher dans « Affichage ». Le choix est gardé par appareil, et ils sont masqués par défaut sur téléphone. Ceux de l'équipement ouvert sont toujours visibles. Un lien vers un autre plan est un renvoi à toucher.
- **Injoignable** : un nouvel état, orange avec un tiret, pour ce qui se trouve derrière un équipement en panne. Il faut que l'administrateur ait coché « Le serveur est raccordé ici » dans la fiche des switches concernés.
- **Une seule alerte par panne** : « sw-… en panne, 34 injoignables ». Le compteur du bas compte les pannes, pas leurs conséquences.
- **« Supervision aveugle »** quand plus rien de ce qui est raccordé au serveur ne répond.
- **TV d'affichage** : une TV ouvre l'adresse `/tv`, affiche un code à saisir depuis un téléphone, puis montre les plans à tour de rôle, les pannes et l'heure. Une nouvelle panne amène son plan à l'écran. Thème, plans, durée, liens et adresses IP se règlent par TV, et une TV se dissocie à tout moment.
- **Délai après l'arrivée de l'amont**, réglable dans « Système » (5 min par défaut).
- Dupliquer un événement peut reprendre ses liens.

#### Corrigé

- À l'import d'un plan, le bouton « Créer le plan » bougeait à l'arrivée des aperçus, et un appui pouvait se perdre.

#### Modifié

- **« À vérifier »** ne liste plus que les équipements muets alors que leur amont répond, ou sans lien connu. Les autres sont comptés à part.
- Remplacer un équipement donne ses liens au nouveau.
- Pour le développement : la simulation (`make trial`) suit les liens saisis. `make test-sim` et `make test-states` ont leur propre parc et ne demandent plus d'arrêter la démonstration.

### Simulation de ses propres équipements (28 décembre 2026)

#### Ajouté

- Pour le développement : **`make trial`** copie l'installation de ce PC et la lance sur le port 8091, comme si tous les équipements de l'événement actif étaient présents et répondaient au ping. L'installation n'est que lue. Dans la copie, le nom des événements commence par « SIMULATION ».
- **Pannes à la demande** avec `./scripts/trial.sh` : éteindre, rallumer, redémarrer, perdre des paquets. Un équipement ajouté ou modifié dans la copie est simulé aussitôt.
- Les commandes du simulateur acceptent une série, comme `'TV-*'`, et `links` montre à quoi chaque équipement est relié.

### Phase 2 : les états (28 décembre 2026)

#### Ajouté

- **État en temps réel** : chaque équipement de l'événement actif est contrôlé par ping toutes les 10 s. Une panne apparaît sur le plan en une trentaine de secondes, et la fiche donne la durée, la dernière réponse et la raison d'un doute.
- **Marqueurs** : vert en ligne, rouge avec ✕ en panne, pointillé en attente, gris avec ? inconnu, gris avec une clé en maintenance. Un groupe prend l'état le plus grave et compte ses pannes. Un équipement qui répond pour la première fois est mis en évidence.
- **Écran « Suivi »** : pannes en cours et passées, équipements posés mais muets, avancement par plan ou par rôle. Le nombre de pannes reste visible dans la barre du bas, quel que soit l'écran.
- **Montage et exploitation** : en montage, un équipement jamais vu est en attente. En exploitation, il est en panne s'il est placé. Le passage montre d'abord ce qui ne répond pas, et s'annule.
- **Maintenance** : depuis la fiche ou en masse, pour mettre un équipement de côté sans le compter en panne.
- **Réglages du contrôle** : fréquence, nombre d'échecs et de succès, par défaut (administrateur) et par équipement.
- **Historique** des changements d'état de chaque équipement, et liste des pannes de l'événement.
- **Filtre par état** sur le plan et dans la liste.
- **Données périmées signalées** : si la connexion ou la supervision s'arrête, un bandeau le dit et les états sont estompés.
- Pour le développement : `make demo` et `make test-states`.

#### Modifié

- Un équipement qui a un historique dans un événement ne se supprime plus. Il s'archive.

### Retours sur la phase 1 (27 décembre 2026)

#### Ajouté

- **Plusieurs événements** : chacun peut consulter ou préparer un autre événement sans l'activer pour tout le monde. Le nom de l'événement affiché est sur le plan et mène à la liste. Un bandeau prévient quand ce n'est pas l'événement actif.
- **Période de production** facultative sur un événement, avec début et fin. Elle servira aux notifications.
- **Choix de l'événement** à l'import d'un plan.
- **Zone affichée d'un plan** : elle se choisit en faisant glisser ses quatre coins. Elle remplace « Cadrer sur la vue actuelle ». Les coordonnées ne changent pas, même après un remplacement du plan.
- **Caméras IP** : nouveau type d'équipement, avec son icône, reconnu à l'import CSV.
- **Ctrl + glisser** déplace un équipement directement, même pendant l'ajout d'autres équipements, et Ctrl + clic active le mode déplacement.

#### Modifié

- **Déplacement par glissement**, à la souris ou au doigt, enregistré au relâchement et annulable. Il n'y a plus de confirmation.
- **Liste des équipements à placer** groupée et filtrée par type ou par rôle au lieu du modèle.
- **Inventaire** : « À placer » et « Hors de l'événement » deviennent un seul filtre, « Non placés ». Les filtres qui ne donneraient rien ne sont plus proposés.
- Le bouton « Placer » précise ce que compte son chiffre : « reste 62 ».

#### Supprimé

- Remplacement « Même nom, nouveau matériel », sans usage.

### Phase 1 : la carte (27 décembre 2026)

#### Ajouté

- **Événements** : création, activation, et duplication de celui d'une année pour préparer la suivante.
- **Plans** : import d'un PDF (choix des pages), d'un PNG ou d'un JPEG, converti en arrière-plan en version claire, sombre et couleurs d'origine. Les traits restent visibles même quand tout le plan tient sur l'écran d'un téléphone. Un cadre peut masquer la légende et les marges.
- **Remplacement d'un plan** : aperçu avec les équipements en place avant validation, retour à la version précédente en une action. Aucune position n'est modifiée. Un équipement tombé hors du nouveau plan est signalé « à replacer ».
- **Inventaire permanent** : ajout à l'unité ou en série, modification, modification en masse, mise hors service, historique de chaque équipement.
- **Import CSV** depuis un tableur : correspondance des colonnes, des types et des rôles, aperçu de chaque changement avant validation, copie de la base avant l'import.
- **Recherche** par numéro, nom ou IP : `1` trouve tous les numéros 1 et jamais le 101, ajouter un bout du nom précise le modèle.
- **Placement au téléphone** : choix dans la liste, viseur au centre de l'écran, puis passage automatique au suivant de la série. Sur ordinateur, un clic sur le plan suffit.
- **Placement pendant une coupure** : gardé sur le téléphone, montré comme non enregistré, puis renvoyé.
- **Remplacement d'un équipement** : le nouveau prend la position et garde sa propre IP.
- **Changements en direct** : ce que l'un place apparaît chez les autres. Si la connexion est perdue, un bandeau le dit.
- **Dernières actions** : qui a fait quoi, avec annulation pendant 30 jours, y compris pour un import, une suppression ou un changement de plan.
- **Rôles et icônes** modifiables.

#### Modifié

- L'accueil est remplacé par le plan. La navigation du bas mène au plan, aux équipements et au menu.
- L'image Docker contient Poppler et libvips pour convertir les plans : l'archive d'installation est plus lourde.

#### À savoir

- Les équipements sont tous affichés en attente, avec un contour pointillé : leur état sera mesuré en phase 2.

### Phase 0 : socle (27 décembre 2026)

#### Ajouté

- **Connexion et rôles** : comptes locaux avec trois rôles (lecture seule, éditeur, administrateur), vérifiés par le serveur sur chaque route. Mots de passe hachés en argon2id, essais limités, session de 30 jours prolongée à l'usage.
- **Premier administrateur** : création protégée par un code à usage unique, affiché à l'installation. `./futuroplan.sh setup-code --new` le remplace tant qu'aucun administrateur n'existe.
- **Mot de passe perdu** : `./futuroplan.sh reset-password <identifiant>`.
- **Écrans** : premier démarrage, connexion, accueil, utilisateurs, système et compte, pensés pour le téléphone, en thème clair, sombre ou automatique.
- **Heures** affichées dans le fuseau réglé par l'administrateur, `Europe/Paris` par défaut.
- **Base de données** SQLite, avec copie toutes les 15 minutes si des données ont changé et avant chaque migration. Une base endommagée est remplacée au démarrage par la dernière copie saine, et l'interface le signale.
- **Avertissements** dans l'interface quand le disque a moins de 10 % libre ou qu'une copie de sécurité échoue.
- **Accès par IP en HTTP**. Le cookie de session est `Secure` en HTTPS seulement, y compris derrière un proxy déclaré.
- **Installation hors ligne** : une archive unique, installée et mise à jour par `./install.sh`, sans aucun téléchargement.
- **Parc simulé** pour le développement : 500 équipements fictifs qui répondent au ping, avec panne isolée, perte d'une distribution, pertes de paquets et redémarrage.
- **Vérifications** : tests du backend et de l'interface, tests dans Chromium et WebKit, installation testée sans Internet, contrôles automatiques pour GitHub (pas encore exécutés).

#### Documentation

- Décisions de la phase 0 ajoutées à `docs/SPEC.md`.
- Commandes de développement mises à jour dans `CLAUDE.md`, et création de `README.md`.
