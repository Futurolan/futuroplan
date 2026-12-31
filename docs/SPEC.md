# FuturoPLAN : spécification

## 1. Contexte

Une équipe réseau déploie, pour un événement comme une LAN Party, de quelques dizaines à plusieurs centaines d'équipements. Elle a besoin de voir d'un coup d'œil, sur le plan, ce qui fonctionne et ce qui est en panne.

FuturoPLAN est **autonome** : il collecte ses propres données et ne dépend d'aucun autre outil de supervision.

Ce fichier est public. Ce qui concerne un événement précis (inventaire, plans, dates, infrastructure) reste dans `data/`, hors du dépôt.

### Conditions d'usage

- **Les switches d'accès sont souvent posés avant les switches de distribution, voire avant l'arrivée du courant.** Un équipement posé mais muet est donc normal pendant le montage.
- **Internet est souvent absent au début du montage, au moment même où les switches sont déployés**, puis disponible sans garantie. C'est la période où l'application sert le plus.
- Un arrêt brutal est un cas normal, pas une exception.
- **Pas de certificat public sur place**, pour garder une architecture simple. Voir « Deux instances » en section 7.

### Types d'équipements

| Type | Collecte |
|---|---|
| Switches | ping, SNMP v2c, LLDP |
| Bornes wifi | ping ; liaison vue par LLDP depuis le switch |
| Contrôleurs wifi | ping |
| Firewalls / routeurs | ping, SNMP v2c |
| TV, caméras IP | ping |

L'inventaire de départ peut être incomplet : adresses MAC manquantes, types d'équipements absents, noms sans règle unique. Un équipement s'ajoute dans l'application, à l'unité ou en série. Un matériel ancien est supervisé par ping et MIB standards, sans développement propre.

Les terminaux des participants ne sont pas suivis. Le serveur doit pouvoir joindre le réseau de chaque type d'équipement.

## 2. Rôles

| Action | viewer | editor | administrator |
|---|:-:|:-:|:-:|
| Voir plans, états, liens, alertes | oui | oui | oui |
| Recevoir les notifications push | oui | oui | oui |
| Placer et déplacer un équipement | non | oui | oui |
| Créer, modifier, importer des équipements et des liens | non | oui | oui |
| Mettre un équipement en maintenance | non | oui | oui |
| Passer l'événement en montage ou en exploitation | non | oui | oui |
| Associer une TV d'affichage et choisir ce qu'elle montre | non | oui | oui |
| Ajouter, remplacer et restaurer un plan | non | oui | oui |
| Gérer les événements, supprimer un plan | non | non | oui |
| Saisir les paramètres propres à un équipement, dont sa communauté SNMP | non | oui | oui |
| Définir les paramètres par défaut (communauté SNMP, intervalles, seuils) | non | non | oui |
| Gérer utilisateurs, fuseau horaire, réglages généraux | non | non | oui |

Comptes locaux, mot de passe haché en argon2id, session par cookie. Le premier administrateur est créé au premier démarrage.

## 3. Modèle de données

- **event** : une édition de l'événement, avec son mode (montage ou exploitation) et, si besoin, une période de production (début et fin). Une seule est active et supervisée à la fois. Les autres peuvent être consultées et préparées sans l'activer.
- **plan** : un ou plusieurs halls d'un événement. Un événement a autant de plans que nécessaire, avec un nom et un ordre d'affichage.
- **plan_version** : fichier importé pour un plan, avec date et auteur, ou plan vide (page 0, sans fichier). Une seule version est active, les autres restent disponibles.
- **device** : équipement de l'inventaire permanent, indépendant des événements. Nom unique (`sw-poe-001`), type (switch, borne, TV, caméra IP...), rôle, marque, modèle, adresse MAC, IP habituelle, paramètres spécifiques facultatifs (communauté SNMP, intervalle, seuils). Seuls le nom et le type sont obligatoires : l'inventaire de départ peut être incomplet. Le numéro final sert à la recherche, pas d'identifiant. Peut être archivé.
- **deployment** : ce qu'un événement sait d'un équipement : adresse IP (l'IP habituelle au moment où il est placé), plan, position, maintenance, date de première réponse (conservée après un redémarrage : elle distingue `pending` de `down`). **Tout l'inventaire est disponible pour chaque événement**, sans sélection préalable. Un équipement est supervisé une fois placé sur un plan. Les autres sont des spares : ni supervisés, ni manquants, ni en alerte. Aucune exception, même pour l'équipement où le serveur est raccordé. Seuls les plans de l'événement actif comptent.
- **role** : liste gérée par l'administrateur (au départ : cœur, distribution, accès, accès PoE, serveurs), chacun avec son icône. Sert aux filtres et aux marqueurs.
- **link** : liaison entre deux équipements d'un événement, avec leurs ports. Origine `manual` ou `lldp`.
- **settings** : réglages globaux, dont le fuseau horaire et les paramètres par défaut des équipements : communauté SNMP v2c (chiffrée), intervalle de ping, seuils de panne et de retour.
- **state_change** : historique des changements d'état.
- **traffic_sample** : débit des liens, conservé 7 jours par défaut.
- **display** : TV d'affichage associée, avec ses plans et ses réglages. Révocable.
- **user**
- **push_subscription**, **push_preference** : appareils abonnés aux notifications et réglages de chacun. Ils n'existent que sur l'instance en ligne.

**Règle générale des paramètres** : l'administrateur définit la valeur par défaut, un editor peut la remplacer sur un équipement. L'interface montre si la valeur est « par défaut » ou « spécifique », et permet de revenir à la valeur par défaut.

Les positions sont stockées en **unités absolues depuis l'origine du plan** (coin supérieur gauche) : points PDF, ou pixels pour une image. Elles ne dépendent ni de la résolution des tuiles, ni de la taille de la page. Ainsi, un nouveau plan agrandi vers la droite ou vers le bas ne décale rien.

L'adresse MAC est unique quand elle est renseignée, et acceptée dans tous les formats courants (`aa:bb:cc:dd:ee:ff`, `aabb.ccdd.eeff`, `AA-BB-...`), puis normalisée.

L'adresse IP est toujours saisie ou importée. **Ne jamais la déduire du numéro** : la correspondance avec le dernier octet est fréquente, mais pas systématique.

Toutes les dates sont stockées en UTC et affichées dans un fuseau réglable par l'administrateur, `Europe/Paris` par défaut. Ce fuseau s'applique à tous les écrans, aux TV, aux notifications et aux exports, quel que soit celui de l'appareil. La base des fuseaux est embarquée dans l'application.

Dupliquer un événement reprend, au choix, les plans, les positions et les liens.

## 4. Supervision

### États

| État | Signification |
|---|---|
| `up` | répond au ping |
| `down` | ne répond plus, alors que son accès réseau fonctionne |
| `unreachable` | ne répond pas, et tous ses chemins connus vers le serveur passent par un équipement en panne |
| `pending` | en service dans l'événement, mais n'a encore jamais répondu |
| `unknown` | état incertain : application qui redémarre, collecte interrompue, équipement sans IP, ou ping impossible à envoyer depuis le serveur. La raison est affichée |
| `maintenance` | mis de côté volontairement, sans alerte |

### Montage et exploitation

Un événement a deux modes, changés par un editor ou un administrator :

| | Montage | Exploitation |
|---|---|---|
| Équipement jamais vu | `pending`, neutre, sans alerte | `down` s'il est placé sur un plan, `pending` sinon |
| Équipement vu puis perdu | `down` sur la carte, sans notification push | `down` avec alerte et push |
| Écran principal | avancement par plan et par rôle : posés, en ligne, et spares par rôle | pannes en cours |

- Un événement commence en mode montage. Le passage en exploitation affiche d'abord la liste des équipements placés qui ne répondent pas.
- Revenir en montage pendant le démontage évite une avalanche d'alertes.
- **Posé et en ligne sont deux étapes distinctes.** Placer un équipement sur le plan signifie qu'il est physiquement posé. L'ordre des mises en service est libre : aucun équipement n'en attend un autre pour être placé.
- Un équipement posé jamais vu a son propre aspect (contour vide), différent d'une panne et d'un équipement en ligne.
- Un équipement qui répond pour la première fois est mis en évidence quelques secondes. Quand un switch de distribution démarre et que des dizaines d'équipements arrivent d'un coup, un seul message le résume : « 34 équipements en ligne ».
- **Liste « à vérifier »** : équipements posés et toujours muets alors que leur switch amont est en ligne depuis plus de 5 minutes (durée réglable). Tant que l'amont est absent, ils restent simplement en attente. Sans lien connu, la liste montre les équipements posés et muets, filtrables par plan et par rôle.

**Période de production** : facultative, saisie par l'administrateur sur l'événement. Ce sont les heures où une panne compte le plus. Les notifications y sont traitées comme importantes (section 6). Elle ne change pas le mode toute seule.

### Règles

- Ping toutes les 10 s par défaut. Passage en `down` après 3 échecs consécutifs, retour en `up` après 2 succès. Valeurs par défaut réglables par l'administrateur, et par équipement si besoin.
- Le ping détermine l'état. Un échec SNMP donne un avertissement sur la fiche, jamais un `down`.
- Le calcul de `unreachable` parcourt le graphe des liens depuis l'équipement racine, choisi par l'administrateur (le switch où est raccordé le serveur FuturoPLAN). Il gère les boucles et les liens redondants. Sans lien connu, l'équipement est simplement `down`.
- Une panne est datée du premier ping manqué, pas du troisième. Avec les réglages par défaut, elle s'affiche 20 à 33 s après la coupure.
- La toute première réponse d'un équipement suffit pour passer en `up`.
- Un ping que le serveur n'a pas pu envoyer (pas de route, réseau du serveur coupé) ne dit rien de l'équipement : `unknown`, jamais `down`.
- Au redémarrage de l'application, tout est `unknown` jusqu'au premier contrôle, soit quelques secondes. Un seul ping manqué confirme une panne déjà en cours, qui garde sa date d'origine.
- Dans le doute, une panne attend au plus 15 s de plus avant d'être annoncée, le temps que ses voisins soient contrôlés : un switch de distribution qui tombe ne donne jamais plusieurs alertes.
- Quand l'amont revient, ce qui est derrière reste `unreachable` pendant le temps de démarrage (5 min par défaut, réglable par l'administrateur), puis devient `down` s'il ne répond toujours pas.
- Un équipement déjà en panne de son côté le reste, même si son amont tombe ensuite.
- Si la racine, placée sur un plan, ne répond plus et que rien d'autre n'a répondu depuis, l'interface affiche « supervision aveugle » et une seule alerte est émise.

### SNMP et trafic

- **Communauté par défaut** définie une fois par l'administrateur et utilisée pour tous les équipements. Un équipement peut avoir la sienne (matériel prêté par exemple), qui remplace alors la valeur par défaut.
- Changer la valeur par défaut s'applique aussitôt à tous les équipements sans communauté spécifique.
- Une communauté enregistrée n'est jamais réaffichée : l'interface indique seulement « par défaut » ou « spécifique ». Un bouton « Tester » vérifie la réponse SNMP.
- **Compléter l'inventaire** : la MAC, la marque et le modèle manquants sont proposés à partir de SNMP et de LLDP, puis validés à l'unité ou en masse. Une valeur déjà saisie n'est jamais écrasée.
- Nom, modèle, uptime et état des interfaces, avec les MIB standards et les compteurs 64 bits.
- Sont interrogés les switches et les firewalls qui répondent au ping. Un autre type d'équipement ne l'est que s'il a sa propre communauté.
- Débit relevé toutes les 30 s, uniquement sur les ports qui portent un lien connu, et d'un seul côté du câble. Sans port saisi, c'est celui où LLDP voit le voisin. Une mesure de plus de deux minutes n'est plus affichée.
- Si le côté lu ne répond plus en SNMP, l'autre prend le relais, et la fiche dit qui mesure. Un lien n'est « non mesuré » que si aucun des deux côtés ne répond.
- Sur le plan, un lien non mesuré est bleu et fin. Mesuré, il est vert sous 60 %, orange de 60 à 79 %, rouge à partir de 80 %. Son épaisseur suit aussi sa charge, et il porte son pourcentage dès 60 %. Un lien coupé reste en pointillés, sans couleur de trafic. Légende dans « Affichage ».
- Historique du trafic sur 7 jours, dans la fiche, avec les moyennes et les pointes par 5 minutes. Il a son propre fichier (`traffic.db`), hors des copies internes : le perdre est sans conséquence.
- Gérer le redémarrage d'un équipement et la remise à zéro des compteurs, sans pic de trafic fictif.

### LLDP

- Découverte des voisins, lancée à la demande puis toutes les 5 minutes, dans la page « Découverte ».
- Un lien découvert est **créé automatiquement**, avec l'origine `lldp`, montrée par une icône dans la fiche. Chaque création figure dans « Dernières actions », au nom de « LLDP », et s'annule.
- **Une saisie a priorité** : un lien créé ou modifié à la main n'est jamais changé par LLDP. Ses ports manquants sont proposés, un désaccord est signalé. Modifier un lien trouvé par LLDP le rend manuel.
- **Un lien supprimé à la main ne revient pas tout seul** (table `refused_link`, propre à l'instance locale). Il reste proposé, non coché, tant que LLDP voit le câble. Annuler une création vaut suppression. Le saisir ou l'accepter lève le refus.
- **Un lien qui n'est plus vu est conservé**, et signalé dans « Liens à vérifier » : soit l'un de ses ports mène ailleurs, soit les deux côtés répondent sans se voir. Un équipement éteint ou muet ne signale rien. Un câble changé de port entre les deux mêmes équipements met à jour le lien trouvé par LLDP.
- Un câble vu sur un port qu'une saisie attribue à un autre équipement n'est pas créé : la personne tranche.
- Un voisin est reconnu par son nom, puis par son adresse MAC. La MAC annoncée peut différer de celle de l'inventaire (châssis, port ou interface de management) : une divergence est signalée, jamais corrigée d'office.
- Un voisin non placé, ou inconnu de l'inventaire, est signalé. Ni lui ni son lien ne sont créés automatiquement.
- À vérifier sur le matériel réel : LLDP activé sur chaque équipement et accessible en SNMP.

## 5. Interface

### Vue plan (écran principal)

- Un onglet par plan, avec le nombre d'équipements en panne sur chacun. Le total de l'événement reste visible quel que soit le plan affiché.
- Rechercher un équipement ou ouvrir une alerte bascule sur le bon plan et centre la vue.
- Zoom et déplacement tactiles. Marqueurs décrits plus bas.
- Regroupement au dézoom. **Un groupe prend l'état le plus grave de ce qu'il contient** et indique le nombre de pannes.
- Un appui ouvre un panneau en bas de l'écran : nom, modèle, IP, état et ancienneté, voisins, trafic.
- Liens affichables ou masquables, choix mémorisé par appareil. **Masqués par défaut sur mobile.** Le trafic est montré par l'épaisseur ou la couleur du lien.
- Un lien vers un équipement d'un autre plan est représenté par un renvoi cliquable.
- Filtres par type, par rôle et par état.

### Marqueurs

Sur le plan, un équipement est désigné par **une icône et son numéro**, sans zéros devant (`sw-acces-024` devient l'icône accès et `24`). Le nom complet est dans le panneau, la liste et la recherche.

- L'icône dépend du **type et du rôle**. Le type seul ne suffit pas : deux switches de rôles différents portent souvent le même numéro.
- Icônes prévues : cœur, distribution, accès, accès PoE, serveurs, borne, contrôleur wifi, firewall, TV, caméra IP, et une icône générique. L'administrateur associe une icône à chaque rôle ou type, parmi cette bibliothèque.
- Si deux équipements de l'événement ont quand même la même icône et le même numéro, leur modèle est ajouté sous l'étiquette, et l'interface le signale à l'import ou à la création.
- Un équipement sans numéro final affiche son nom, raccourci si besoin.

| État | Aspect |
|---|---|
| `up` | icône sur fond vert, numéro sur fond neutre |
| `down` | étiquette entièrement rouge, pastille ✕ |
| `unreachable` | icône sur fond orange, pastille − |
| `pending` | contour en pointillés, sans couleur |
| `unknown` | gris, pastille ? |
| `maintenance` | gris, pastille clé |

- Selon le zoom : groupes de loin, icônes seules à distance moyenne, icône et numéro de près. **Une panne garde toujours son numéro**, même quand les autres ne l'affichent plus.
- La taille à l'écran est constante. Cœur et distribution un peu plus grands que l'accès.
- Icônes en SVG, intégrées à l'application, lisibles à 16 px.

### Thème clair et sombre

- Trois choix : automatique (suit l'appareil, par défaut), clair, sombre. Mémorisé par appareil, et réglable pour chaque TV.
- Le changement est immédiat, plan compris, sans perdre la position ni le zoom.
- Les couleurs d'état ont une variante par thème, avec un contraste d'au moins 4,5:1 sur le fond du plan. Chaque état garde le même symbole dans les deux thèmes.
- Tous les écrans existent dans les deux thèmes dès leur création.

### Placement sur le terrain

Les équipements portent un numéro qui n'est pas unique : `sw-poe-001` et `sw-acces-001` coexistent. Le parcours doit tenir en quelques secondes :

1. Appuyer sur « Placer » : la liste des équipements non placés s'ouvre, groupée par rôle, ou par type sans rôle.
2. Sélectionner l'équipement. **Aucune saisie n'est obligatoire.** Pour aller plus vite dans une longue liste, un filtre par type ou par rôle, conservé d'un placement à l'autre, et un pavé numérique : `1` ne garde que les équipements dont le numéro final vaut 1, quel que soit le nombre de zéros (`borne-001`, `wlc-01`), jamais `101`.
3. Déplacer le plan sous un viseur central, puis valider.
4. L'équipement suivant de la même série est présélectionné (`001`, puis `002`). On peut en choisir un autre.

- La recherche ignore les majuscules et accepte aussi des fragments : `poe 1`, `acces-001`.
- Tout équipement non archivé et non placé est proposé, quel que soit l'événement.
- Retiré du plan, un équipement redevient un spare : sa supervision s'arrête, ses liens sont gardés. Replacé, il repart à `pending`, avec son IP habituelle du moment.
- Un équipement inconnu peut être créé sur place. Il rejoint l'inventaire.
- **Déplacer** un équipement déjà placé : une fois ce mode activé depuis sa fiche, il se fait glisser, à la souris ou au doigt, avec un halo qui dépasse du doigt. La position est enregistrée au relâchement, sans confirmation, et peut être annulée. Toucher un autre équipement permet de le déplacer à son tour. Sur ordinateur, Ctrl + glisser déplace directement, y compris pendant l'ajout d'autres équipements, sans perdre celui en cours. Ctrl + clic active le mode déplacement. Pendant l'ajout, Maj + clic relie un équipement au dernier posé, ou à celui sur lequel on vient de cliquer.
- Deux personnes peuvent placer en même temps : les changements apparaissent en direct chez les autres.
- **Report depuis un plan papier** : sur ordinateur, la liste reste ouverte à côté du plan. Un clic sur le plan pose l'équipement sélectionné et passe au suivant de la série, sans autre validation. Chaque pose peut être annulée (Ctrl+Z).
- Si l'enregistrement échoue (wifi instable), le placement reste affiché comme « non enregistré » et peut être renvoyé d'un appui. Il n'est jamais perdu en silence.

### Inventaire permanent

Liste de tous les équipements de l'équipe, conservée d'un événement à l'autre.

- Ajout manuel, ajout en série (`sw-poe-001` à `048`) ou import CSV.
- Rien à préparer pour un événement : tout le stock y est disponible. Une partie reste toujours en spare, c'est normal.
- Un équipement qui a servi est archivé plutôt que supprimé, pour garder l'historique.
- Les données sont stables d'une année à l'autre : préparer un événement ne doit demander aucune ressaisie.
- Modifier l'IP habituelle ne change pas un événement en cours sans confirmation.

#### Remplacer un équipement

Action disponible depuis la fiche, y compris pendant l'événement, au téléphone.

L'équipement est remplacé par un autre de l'inventaire : il reprend la position et les liens, mais **garde sa propre adresse IP**. Les IP sont configurées en statique sur les équipements : la supervision suit donc l'IP du nouveau, et cesse d'interroger l'ancienne. Si le nouveau n'a pas d'IP connue, elle est demandée. L'ancien redevient un spare, ou peut être marqué hors service. Les ports des liens sont à vérifier si le modèle diffère.

Le remplacement est noté dans l'historique des deux équipements. Le nouvel équipement repart à `pending`.

### Mode TV

Affichage permanent, en lecture seule, sur les TV de l'équipe.

- **Association sans mot de passe** : la TV ouvre l'adresse `/tv` et affiche un code court. Un editor ou un administrator le saisit depuis son téléphone et choisit ce que la TV montre. Le code expire en quelques minutes et le nombre d'essais est limité.
- L'association survit à un redémarrage de la TV et peut être révoquée. Elle ne donne que les droits d'un viewer, sans accès aux autres écrans.
- Réglages par TV : thème, un plan fixe ou une rotation, durée de chaque plan, liens affichés ou non, équipements proches regroupés (par défaut) ou tous affichés, IP masquées ou non (**masquées par défaut**, un écran pouvant être visible du public).
- Mise en page dédiée : plein écran, textes lisibles à plusieurs mètres, plan ajusté à l'écran, bandeau des pannes en cours, heure.
- Lors d'une nouvelle panne, la rotation passe au plan concerné, puis reprend.
- Reconnexion automatique, et perte de connexion affichée en grand.
- Les navigateurs intégrés aux TV sont souvent anciens et peuvent se mettre en veille : prévoir un mini-PC ou un Raspberry Pi avec Chromium en plein écran, et tester avant l'événement.

### Autres écrans

- **Liste** : recherche par nom, numéro ou IP, filtres, « voir sur le plan ».
- **Suivi** (alertes) : mode de l'événement, compteurs par état, pannes en cours et passées, avancement par plan ou par rôle, équipements posés et muets.
- **Import CSV** : depuis un tableur, exporté en CSV. L'import alimente l'inventaire permanent et, au choix, l'IP des équipements déjà placés dans l'événement.
  - Association des colonnes à l'écran, mémorisée pour l'import suivant. Champs : `name, type, role, vendor, model, mac, ip`. Seul `name` est indispensable. Une cellule vide n'efface jamais une valeur existante. Les communautés SNMP ne passent pas par l'import. Un type absent du fichier peut être choisi pour tout l'import ou déduit du préfixe du nom (`sw-`), avec validation.
  - Association des valeurs : la colonne « Type » d'un fichier peut mélanger type et rôle (« Access Switch » devient type `switch`, rôle `accès`). Cette correspondance se règle à l'écran et est mémorisée. Le rôle reste modifiable ensuite, à l'unité ou en masse.
  - Fichiers `.csv` UTF-8, séparateur virgule ou point-virgule. Espaces superflus retirés.
  - Aperçu des ajouts, modifications et erreurs par ligne avant validation.
  - Réimport possible à tout moment : mise à jour par nom, sans toucher aux positions ni aux liens. Une ligne absente du fichier est signalée, jamais supprimée d'office.
  - Même nom avec une autre MAC : proposé comme matériel remplacé. Même MAC avec un autre nom : proposé comme renommage. Rien n'est appliqué sans validation.
  - IP ou MAC en double signalée.
- **Administration** : événements, plans, utilisateurs, communauté SNMP par défaut, réglages.

### Plans PDF

Constats sur des plans réels :

- Export de logiciel de dessin, une page A3, vectoriel, parfois avec une rotation déclarée dans le fichier.
- L'origine est garantie au sein d'un événement, pas d'un événement à l'autre : le dessin peut glisser, sans changement d'échelle.
- Sur un téléphone, plan entier affiché, deux rangées de tables sont à moins de 10 px l'une de l'autre. Le regroupement et le zoom sont indispensables.
- Le plan utilise déjà du rouge, du vert, du bleu et de l'orange (prises, arrivées réseau, zones).

Conséquences :

- Appliquer la rotation du PDF avant tout calcul. Les positions se rapportent au plan **tel qu'il est affiché**.
- Convertir à 400 ppp (environ 6 600 x 4 700 px, 1 à 2 s par plan), pour rester net au zoom maximal.
- Se fier au code de retour de Poppler et à l'image produite, pas aux messages d'erreur : des plans corrects en déclenchent, sans défaut à l'image.
- **Trois rendus du plan**, produits à l'import : clair atténué, sombre atténué, couleurs d'origine. Les deux premiers sont en gris, pour que seuls les états des équipements soient en couleur. Le rendu suit le thème, et un bouton affiche les couleurs d'origine.
- Méthode validée sur un plan réel : passer en gris (60 % du canal le plus sombre, 40 % de luminance, pour garder lisibles les textes de couleur claire), puis associer le blanc au fond et le noir à la couleur des traits. Sombre : fond `#14181f`, traits `#8b95a3`. Clair : fond `#ffffff`, traits `#8a919b`. Jamais de blanc pur en sombre. En thème sombre, l'application pose un voile indigo sur ces tuiles, pour les accorder au reste : les plans déjà importés n'ont pas à être convertis de nouveau.
- Produire les rendus à l'import plutôt qu'avec un filtre CSS : un filtre sur toute la carte ralentit le zoom sur téléphone.
- **Zone utile** : un cadre facultatif par plan pour masquer la légende et les marges, surtout sur mobile et sur TV. Il se choisit en faisant glisser ses quatre coins. Il ne modifie jamais les coordonnées, et reste au même endroit quand le plan est remplacé.
- Les vrais plans restent dans `data/`, hors du dépôt. Les tests utilisent des PDF fictifs, dont un tourné à 270°.

Import :

- Import d'un PDF, choix de l'événement et des pages à garder, conversion en tuiles en arrière-plan avec suivi. PNG et JPEG acceptés aussi.

#### Plan vide

- Un nouvel événement sans plan reçoit un « Plan vide » : une page blanche au format A3, dont seul le bord est tracé. On y place des équipements comme sur un autre plan.
- Un editor peut ajouter d'autres plans vides, à tout moment, avec le nom de son choix.
- Le plan vide de départ disparaît à l'import du premier plan, sauf s'il a servi : un équipement dessus, un autre nom, une zone affichée ou un autre plan à côté.
- Un plan vide peut recevoir un fond de carte, PDF ou image. Les positions sont conservées telles quelles, et l'aperçu prévient qu'elles ne correspondent sans doute pas au dessin.

#### Remplacement d'un plan

Le plan change jusqu'au dernier moment. C'est une opération courante, faite par un editor ou un administrator, y compris pendant l'événement.

**Au sein d'un événement, l'origine et l'échelle ne changent jamais** : tous les plans sont des itérations de la même source. Les positions sont donc conservées telles quelles, sans recalage.

1. « Remplacer le plan », choix du fichier, puis de la page.
2. La conversion se fait en arrière-plan. **L'ancien plan reste affiché jusqu'à la validation.**
3. Aperçu du nouveau plan avec les équipements en place, puis validation. L'aperçu sert à repérer un mauvais fichier. Un avertissement s'affiche si le format de page diffère du plan précédent.
4. Le nouveau plan apparaît en direct chez tout le monde.

- Les positions ne sont jamais modifiées par un remplacement. Un équipement qui tombe hors du nouveau plan est signalé « à replacer ».
- Le retour à une version précédente se fait en une action, sans toucher aux positions.
- Les placements faits par d'autres pendant l'aperçu sont conservés.

#### Reprendre les positions d'un événement précédent

D'un événement à l'autre, le dessin peut avoir glissé. Quand on duplique un événement avec ses positions puis qu'on importe le nouveau plan, un recalage est proposé : désigner un même point sur les deux plans (un angle de mur par exemple), et tous les équipements suivent. **Prévu plus tard.**

## 6. Alertes

- Dans l'interface : bandeau et compteur en temps réel.
- Notification push (Web Push) sur `down` et retour à la normale, **envoyée par l'instance en ligne**. Réglable par utilisateur : types d'équipements, plans, désactivation temporaire.
- Seulement en exploitation. En montage, une panne se voit sur la carte, sans notification.
- Regroupement : un switch de distribution en panne envoie **une** notification, « SW-12 en panne, 34 équipements injoignables », et non 35. Plus de 3 pannes au même moment donnent un seul résumé.
- **Pendant la période de production**, la notification est marquée « PRODUCTION », reste à l'écran jusqu'à ce qu'on la touche (Android et ordinateur ; l'iPhone ne le permet pas), et un rappel part si la panne dure encore après 10 minutes.
- **Site muet** : sans nouvelles de l'instance locale depuis 3 minutes, l'instance en ligne prévient tout le monde. Au retour, un seul résumé des pannes encore en cours, jamais les notifications en retard une à une.

### Contraintes du push

- HTTPS avec un certificat reconnu : c'est le cas de l'instance en ligne. L'instance locale l'indique, sans message bloquant.
- **Sur iPhone, l'application doit être ajoutée à l'écran d'accueil.** L'interface l'explique.
- Le push passe par les serveurs de Google, Apple, Mozilla ou Microsoft. **Si Internet est coupé sur place, aucune panne n'arrive sur les téléphones** : seule l'alerte « site muet » part. Les TV et l'interface locale restent alors le seul canal.

## 7. Exploitation

- Docker Compose, un seul conteneur par instance. Configuration par variables d'environnement, exemple dans `.env.example`.
- La clé de chiffrement des secrets SNMP est générée à l'installation et stockée dans un fichier à part de la base. Si elle est perdue, il suffit de ressaisir les communautés SNMP.
- Le conteneur reçoit uniquement la permission nécessaire au ping, sans mode privilégié.
- Redémarrage automatique des conteneurs après un plantage ou une coupure de courant. Au démarrage, le dernier état connu est affiché comme `unknown` jusqu'à la première vérification.
- Conseillé : n'autoriser l'accès à l'interface que depuis le réseau de management.

### Base de données et reprise

SQLite, un seul fichier, utilisé uniquement par FuturoPLAN.

- Mode WAL et `synchronous=FULL` : une coupure de courant ne corrompt pas la base et ne perd pas de modification validée, si le disque respecte les ordres d'écriture. `foreign_keys` activé, `busy_timeout` défini.
- Une seule connexion en écriture, plusieurs en lecture. Les mesures de trafic sont écrites par lots.
- Fichier sur un disque local du serveur, jamais sur un partage réseau.
- Contrôle d'intégrité à chaque démarrage.
- **Aucune sauvegarde externe n'est prévue** : l'application doit se protéger seule, sans action de l'équipe.
- Copies de sécurité internes, sur le même disque : toutes les 15 minutes si des données ont changé, avant chaque migration et avant chaque import. Faites avec la fonction de sauvegarde de SQLite, vérifiées, puis limitées en nombre et en taille. Elles couvrent un fichier endommagé, un bug ou une fausse manipulation, **pas une panne du disque**.
- Si la base est endommagée au démarrage, reprise automatique sur la dernière copie saine. Le fichier abîmé est conservé et l'interface indique l'heure de la copie utilisée.
- Une suppression en masse, un import ou un changement de plan peut être annulé depuis l'interface.
- Espace disque surveillé : alerte sous 10 % libre, et le trafic ancien est supprimé en premier. Les positions et l'inventaire ne le sont jamais.
- En cas de perte totale du disque, l'inventaire et les plans se réimportent, mais les positions, les liens et l'historique sont perdus. Le stockage de l'hyperviseur doit être redondant, et le cache d'écriture de la machine virtuelle ne doit pas ignorer les ordres de synchronisation (éviter le mode « unsafe »).

### Fonctionnement sans Internet

FuturoPLAN doit pouvoir s'installer, démarrer et fonctionner **sans aucun accès à Internet**, y compris après un redémarrage.

- Deux façons de livrer la même image. **L'archive unique** (image Docker, fichier Compose, script d'installation) ne télécharge rien sur place (`pull_policy: never`). **L'image publiée par GitHub**, avec un `compose.yaml` et un `.env`, demande Internet une fois, à l'installation et à chaque mise à jour voulue. Elle redémarre ensuite sans (`pull_policy: missing`).
- Un serveur installé sur place avant l'arrivée d'Internet demande donc l'archive, ou une image téléchargée avant de partir.
- Aucun appel sortant : ni télémétrie, ni recherche de mise à jour, ni police, ni CDN. La liaison avec l'instance en ligne est la seule exception, facultative.
- Pas de dépendance au DNS, même interne : les équipements sont interrogés par leur IP, et l'interface est accessible par IP.
- L'absence d'Internet n'est pas une erreur : ni lenteur, ni message d'alerte, ni tentative répétée.
- Horloge : la machine virtuelle se synchronise sur les serveurs NTP internes. L'application compare l'heure du serveur à celle du navigateur et signale un écart de plus d'une minute. Les délais de supervision utilisent une horloge monotone, insensible aux changements d'heure.
- Téléphones : sur un wifi sans Internet, iOS et Android peuvent basculer d'eux-mêmes sur la 4G ou la 5G, et l'application devient injoignable. L'interface l'explique quand la connexion est perdue. À tester avant l'événement.
- Un test automatique installe et utilise l'application dans un réseau sans accès extérieur.

### Deux instances

La même application, installée deux fois :

| | Instance locale | Instance en ligne |
|---|---|---|
| Où | serveur sur place | serveur chez un hébergeur |
| Accès | `http://` + adresse IP | `https://` + nom de domaine, derrière le reverse proxy |
| Rôle | surveille, enregistre, alimente les TV. **Elle fait autorité** | consultation à distance, quelques modifications, notifications |
| PWA et push | non | oui |
| Obligatoire | oui | non : la locale fonctionne entièrement sans elle |

- **La locale appelle celle en ligne, jamais l'inverse** : aucun port à ouvrir vers le réseau de l'événement. L'administrateur saisit une fois l'adresse et la clé de liaison dans « Instance en ligne ».
- La locale envoie ses changements au fil de l'eau (au plus un envoi par seconde), et un signe de vie toutes les 10 secondes. Après une coupure, elle renvoie ce qui manque, ou tout si l'autre ne sait plus où elle en est.
- **Recopié en ligne** : événements, plans (les tuiles, pas le fichier source), inventaire, positions, liens, états, historique, comptes avec leur mot de passe haché. **Jamais recopié** : secrets SNMP, TV associées, sessions, clé de liaison.
- **Données figées** : après 35 secondes sans nouvelles, l'instance en ligne affiche « Données figées depuis 14:32 » et ne présente plus aucun état comme actuel.
- **Modifier depuis l'instance en ligne** : placer, déplacer, créer, modifier, remplacer, retirer ou supprimer un équipement, ses liens, la maintenance, le mode de l'événement, les TV d'affichage, et annuler. La demande est transmise à la locale, qui vérifie à nouveau le compte et son rôle, l'applique, puis renvoie le résultat. **La locale est la seule à écrire** : rien à fusionner. Si la liaison est coupée, la modification est refusée et l'interface le dit.
- Une demande que la locale n'a pas prise en charge à temps est abandonnée, et n'est jamais appliquée plus tard.
- **Réservé à la locale** : comptes et mots de passe, réglages, événements, import de plans et de CSV.
- **TV** : elles restent branchées sur l'instance locale et n'affichent rien depuis celle en ligne. On peut les associer, les régler et les dissocier depuis les deux.
- L'installation en ligne utilise la même archive (`./install.sh --en-ligne https://…`). Elle écoute par défaut sur `0.0.0.0`, car le reverse proxy peut être sur une autre machine. `FUTUROPLAN_BIND` restreint l'adresse d'écoute : voir `deploy/EN-LIGNE.md`.
- L'instance en ligne doit être au moins aussi récente que la locale : la mettre à jour en premier. Sinon, la page « Instance en ligne » le signale.

### Accès sur place

- `http://` + adresse IP, sans dépendre d'un DNS. En HTTP, les mots de passe circulent en clair : réserver cet accès au réseau de management, avec des mots de passe propres à l'application.
- Le cookie de session porte l'attribut `Secure` en HTTPS seulement, sinon la connexion échoue par IP.

### Objectifs

- 1 000 équipements et 30 navigateurs connectés sur une machine modeste (2 cœurs, 4 Go de RAM).
- Une panne est visible moins de 40 s après la coupure, avec les réglages par défaut.
- Un plan de 500 marqueurs reste fluide sur un téléphone de milieu de gamme.

`make test-load` vérifie les deux premiers sur le parc simulé, et la reprise après des arrêts brutaux. Un arrêt brutal y tue l'application ou ses conteneurs, pas le PC : la coupure de courant réelle reste à essayer sur le serveur.

## 8. Développement sans matériel

Le simulateur reproduit un parc de 500 équipements fictifs, avec une hiérarchie cœur, distribution, accès, liens et trafic. Il permet de provoquer une panne isolée, la perte d'un switch de distribution, des pertes de paquets et un redémarrage. Il alimente les tests et les démonstrations.

Il peut aussi répondre à la place des équipements d'une installation existante (`make trial`). Il travaille alors sur une copie de l'installation, jamais sur l'original : de faux états fausseraient l'historique et les dates de première réponse. Le câblage suit les liens et les raccordements au serveur saisis dans la copie. Un équipement sans lien saisi garde un câblage supposé, d'après son type et son rôle.

Les switches, bornes, contrôleurs et firewalls simulés répondent aussi en SNMP v2c : ports nommés comme chez Cisco et Arista, compteurs de trafic qui avancent, voisins LLDP d'après le câblage. TV et caméras n'ont que le ping, et les firewalls n'ont pas LLDP. On peut couper SNMP en gardant le ping, et charger les liens d'un équipement. L'agent a son propre encodage, sans la bibliothèque de l'application : une erreur dans l'une ne peut pas être masquée par l'autre.

Les relevés SNMP réels, anonymisés, serviront de référence pour chaque constructeur. Il n'y en a pas encore : d'ici là, les réponses simulées suivent les MIB standards.

## 9. Phases

En cas de retard, abandonner dans cet ordre : trafic, LLDP, push. La phase 3 passe avant.

| Phase | Contenu | Terminé quand |
|---|---|---|
| 0. Socle | dépôt, Docker, CI, connexion, rôles, simulateur | on se connecte avec chacun des 3 rôles, par IP en HTTP, après une installation sans Internet |
| 1. Carte | événements, plans PDF, inventaire permanent, import CSV, remplacement d'équipement, placement mobile, remplacement de plan | 50 équipements choisis dans la liste sont placés au téléphone sur 2 plans, et le plan est remplacé par une nouvelle version sans qu'aucun ne bouge |
| 2. États | ping, SSE, états, modes montage et exploitation, historique, alertes dans l'interface | une panne simulée apparaît sur la carte en moins de 40 s |
| 3. Liens et TV | liens manuels, `unreachable`, liste « à vérifier » selon l'amont, masquage, regroupement des alertes, mode TV | la perte d'un switch de distribution donne une seule alerte, et une TV associée l'affiche |
| 4. Instance en ligne et push | deux instances reliées, modifications à distance, PWA, notifications | une panne sur l'instance locale donne une notification sur Android et sur iPhone, et un équipement se déplace depuis l'instance en ligne |
| 5. SNMP | infos des équipements, LLDP, trafic | validé sur le matériel réel de deux constructeurs |

**Les phases 0 à 2 forment la première version utilisable en événement.**

## 10. Hors périmètre

- Suivi des terminaux des participants
- Configuration des équipements
- Remplacement d'un outil de supervision généraliste ou intégration avec lui
- Envoi vers Discord, Slack ou autre
- Données détaillées des contrôleurs wifi (clients, canaux radio)
- Application mobile native
- Placement hors connexion : si le réseau n'est pas prêt, l'équipe note sur papier et reporte ensuite
- Recalage des positions entre deux événements

## 11. Décisions

| Sujet | Choix | Raison |
|---|---|---|
| Base de données | SQLite plutôt que PostgreSQL | une seule application y accède, peu d'écritures, un service de moins à surveiller, résiste bien aux arrêts brutaux |
| Sauvegardes | pas de sauvegarde externe, copies internes automatiques | choix de l'équipe : l'application se protège seule |
| Backend | Go plutôt que Rust | charge légère, compilation rapide, bibliothèque SNMP éprouvée |
| Backend | Go plutôt que PHP | supervision continue de centaines d'équipements en parallèle, un seul binaire à déployer |
| Temps réel | SSE plutôt que WebSocket | flux à sens unique, reconnexion automatique du navigateur |
| Plans | tuiles plutôt qu'une grande image | un grand plan sature la mémoire d'un téléphone |
| Liens LLDP | créés automatiquement, sans jamais toucher à une saisie ni recréer un lien supprimé. Un lien qui n'est plus vu est gardé et signalé | demandé par l'utilisateur, à la place des propositions à accepter. Effacer un lien pendant une panne empêcherait de regrouper les alertes |
| Montage | mode à part, « posé » distinct de « en ligne » | les switches sont posés avant la distribution et le courant |
| Positions | unités absolues depuis l'origine | même origine et même échelle pour tous les plans d'un événement : rien à recalculer lors d'un remplacement |
| Mode TV | association par code court | pas de mot de passe à saisir à la télécommande ni de compte partagé |
| Étiquette sur le plan | icône du rôle et numéro | nom complet trop long, numéro seul ambigu |
| Identifiant | nom complet, pas le numéro | les numéros se répètent d'un modèle à l'autre |
| Inventaire | import CSV depuis un tableur, pas de synchronisation directe | l'application ne doit pas dépendre d'Internet |
| Accès | IP en HTTP sur place, domaine en HTTPS sur une seconde instance chez un hébergeur | idée de l'équipe : aucun certificat à gérer pendant l'événement. Remplace le proxy HTTPS et le domaine prévus sur place |
| Deux instances | la locale est la seule à écrire. Celle en ligne lui transmet les modifications | deux bases modifiables chacune de leur côté se contrediraient après une coupure |
| Liaison | la locale appelle en HTTPS, avec des requêtes ordinaires et une attente longue pour recevoir les demandes. Envois découpés en morceaux de 700 ko | passe tous les reverse proxy avec leurs réglages par défaut, sans port à ouvrir |
| Comptes en ligne | recopiés de la locale, qui revérifie le rôle à chaque modification. Un serveur en ligne compromis pourrait modifier le plan, pas les comptes ni les réglages | choix de l'équipe : les mêmes comptes des deux côtés |
| Notifications | envoyées par l'instance en ligne, chiffrement écrit avec la bibliothèque standard de Go et vérifié avec l'exemple de la norme (RFC 8291) | c'est la seule en HTTPS, et la seule à pouvoir dire que le site ne répond plus. Aucune dépendance ajoutée |
| SNMP | v2c seulement, communauté par défaut et exceptions par équipement | presque tout le parc partage la même |
| Remplacement | le nouvel équipement garde son IP | IP statiques, configurées sur les équipements |
| Premier administrateur | code à usage unique affiché à l'installation, demandé à la création du compte. Une commande le régénère s'il est perdu, tant qu'aucun administrateur n'existe | le premier venu sur le réseau ne doit pas prendre la main |
| Copies et reprise de la base | faites en phase 0 | protéger les données avant la première saisie réelle, en phase 1 |
| HTTPS | l'attribut `Secure` du cookie suit le protocole dès la phase 0 | la même application sert en HTTP sur place et en HTTPS en ligne |
| Simulateur | ping et hiérarchie cœur, distribution, accès dès la phase 0. SNMP, LLDP et trafic en phase 5 | chaque réponse simulée arrive avec la fonction qui l'utilise |
| Réseau du simulateur | réseau Docker interne, sans accès au réseau local | le pare-feu du poste bloque le réseau local |
| Dépendances | Vue Router pour la navigation, `modernc.org/sqlite`, `golang.org/x/crypto` pour argon2id. Pas de bibliothèque de composants graphiques | rester simple à maintenir |
| Dépendances | Leaflet pour la carte. Poppler et libvips dans l'image Docker | prévus par la stack, rien d'autre ajouté en phase 1 |
| Direct | flux SSE dès la phase 1. Il annonce qu'un changement a eu lieu, et l'interface relit alors l'ensemble | plusieurs personnes placent en même temps. Rien à recoller après une coupure |
| Tuiles | WebP sans perte, à 400 points par pouce, divisés par deux tant que l'image dépasse 14 000 pixels | plus léger que PNG sur ces plans (environ 10 Mo par plan pour les trois rendus), et mémoire limitée sur le serveur |
| Vue d'ensemble | traits renforcés sur les niveaux de zoom éloignés, en thème clair et sombre | réduits, les traits fins disparaissaient |
| Remplacement d'un plan | un PDF par un PDF, une image par une image | les positions sont en points pour l'un, en pixels pour l'autre |
| Plan vide | un plan ordinaire, dont les tuiles sont produites par l'application au lieu de venir d'un fichier | la carte, les TV et l'instance en ligne l'affichent sans rien changer, même si cette dernière est plus ancienne |
| Annulation | chaque action est enregistrée avec l'avant et l'après, et annulable 30 jours. Ce qui a été modifié depuis est laissé tel quel et signalé | annuler ne doit pas effacer le travail de quelqu'un d'autre |
| Placement simultané | si l'équipement a bougé entre-temps, le placement est refusé et expliqué | ne jamais écraser en silence |
| Placement sans réponse du serveur | gardé sur le téléphone, montré comme non enregistré, renvoyé à la demande | une coupure de quelques secondes ne doit rien perdre. Ce n'est pas un mode hors connexion |
| Types et rôles | types fixes, rôles modifiables avec leur icône | le type guidera la supervision, le rôle appartient à l'équipe |
| Modes et maintenance | bascule montage ou exploitation réservée à l'événement actif, et annulable. Un équipement en maintenance continue d'être interrogé | une erreur de bascule se corrige aussitôt, et la fiche montre s'il répond avant la fin de la maintenance |
| Événement consulté | choisi par chacun, sur son appareil. Un bandeau le rappelle s'il n'est pas l'actif, et l'historique le nomme | préparer l'édition suivante ou relire la précédente sans rien changer pour l'équipe |
| Déplacement | par glissement, enregistré au relâchement, sans confirmation. Annulable | demande de l'équipe : la confirmation alourdissait le travail |
| Stock et événements | tout l'inventaire est disponible pour chaque événement. Un équipement non placé est un spare. La notion d'équipement « prévu » est retirée | habitude de l'équipe : le stock est commun, et une partie n'est jamais utilisée |
| Supervision des spares | aucune : seuls les équipements placés sur les plans de l'événement actif sont supervisés. Celui où le serveur est raccordé reste le point de départ du calcul même sans être placé, mais sa propre panne n'est alors pas reconnue : ce qui est relié à lui passe en panne, sans « supervision aveugle ». La page « Liens » le signale. Un spare présent dans le câblage ne masque jamais une panne : le calcul regarde derrière lui | un équipement rangé ou débranché n'est pas une panne |
| Design | version « Indigo », choisie par l'équipe parmi trois maquettes : indigo du logo de l'association, police Saira (licence OFL) intégrée au dépôt. Couleurs dans `web/src/style.css` seulement | une identité propre, sans toucher au sens des couleurs d'état |
| Remplacement d'un équipement | toujours par un autre de l'inventaire | « même nom, nouveau matériel » ne correspond à aucun usage. La MAC se corrige avec « Modifier » |
| Ping | intégré à l'application, sans privilège, un contrôle indépendant par équipement | pas de programme externe à lancer, et un équipement muet ne retarde aucun autre |
| États | calculés et gardés en mémoire. L'historique est écrit à part, et l'écriture est retentée si la base est indisponible | l'affichage reste juste même disque plein |
| Direct des états | le flux annonce un changement, l'interface relit alors tous les états d'un coup | même principe que pour l'inventaire. Rien à recoller après une coupure |
| Historique | les changements d'état sont conservés, sauf les passages en `unknown`. Un équipement qui en possède ne peut plus être supprimé, seulement archivé | un doute n'est pas une panne, et l'historique d'un événement doit rester complet |
| Bandeau des pannes sur le plan | seulement en exploitation | en montage, des équipements vus puis perdus sont courants |
| « À vérifier » | en phase 2, tous les équipements posés et muets. Le délai après l'arrivée de l'amont vient en phase 3 | il faut connaître les liens |
| Démonstration | `make demo` : l'application et le parc simulé, dans un réseau Docker à part et sur le port 8090 | essayer de vraies pannes sans toucher à l'installation ni au réseau local |
| Raccordement du serveur | un seul équipement, coché par l'administrateur dans sa fiche. Tant qu'il l'est, les autres fiches ne le proposent plus : il faut le décocher pour le déplacer. Propre à chaque événement, repris lors d'un remplacement ou d'une duplication des liens | sans ce point de départ, rien ne dit de quel côté est la panne |
| Équipement sans lien connu | il compte comme une panne à part entière. La page « Liens » liste ceux sans chemin connu vers le serveur | ne jamais cacher une vraie panne à cause d'un câblage incomplet |
| « À vérifier » (phase 3) | posé, jamais vu, et relié à un équipement en ligne depuis au moins 5 min (réglable). Sans lien connu, il y est aussitôt. Les autres sont seulement comptés | en montage, un switch dont l'amont n'est pas encore arrivé n'est pas un problème |
| Compteur de pannes | une panne compte une fois, quel que soit le nombre d'équipements derrière | le badge doit dire combien de problèmes traiter |
| Lien fait sur le plan | un appui sur la cible crée le lien sans confirmation ni ports. Annulable, et les ports se complètent ensuite | demande de l'équipe : aller vite sur le terrain |
| Import des liens | un CSV avec une ligne par câble, page « Liens ». Il ajoute et complète les ports, sans jamais supprimer | un fichier partiel ne doit rien effacer |
| Liens et retrait | retirer un équipement du plan garde ses liens. L'archiver les supprime, le remplacer les donne au nouveau. Annuler les rend | il est souvent replacé ailleurs peu après. Un spare étant ignoré par le calcul, ses liens ne faussent rien |
| Association d'une TV | code à 6 chiffres valable 5 min, avec un nombre d'essais limité. La TV garde ensuite un jeton d'un an, renouvelé à chaque usage, et n'a accès qu'à ses quatre adresses en lecture | une TV perdue ou volée se révoque sans changer de mot de passe |
| TV depuis l'instance en ligne | la liste et les demandes sont transmises à la locale, rien n'est recopié. Les essais de code sont limités par compte et non plus seulement par adresse | sur place, on associe une TV depuis un smartphone, souvent ouvert sur l'instance en ligne |
| IP sur une TV | masquées par le serveur, qui ne les envoie pas, sauf réglage contraire. Montrées, elles apparaissent dans le bandeau des pannes | cacher seulement à l'écran ne protège pas |
| Panne sur une TV | en exploitation, la rotation va au plan concerné pendant 20 s au moins. Une TV réglée sur un plan fixe n'en change pas | respecter ce qui a été choisi pour cette TV |
| Simulation d'une installation | sur une copie, dont la passerelle réseau est le simulateur | les vraies adresses sont interrogées sans modifier l'application, et aucun ping ne peut sortir du PC |
| Bibliothèque SNMP | gosnmp, en lecture seulement | la seule maintenue en Go pur, éprouvée |
| Communauté SNMP | envoyée à l'adresse IP saisie pour l'équipement. En v2c, elle circule en clair | limite du protocole : une communauté en lecture seule, réservée à l'adresse du serveur sur les équipements |
| Communautés et historique | leur changement n'apparaît pas dans « Dernières actions » et ne s'annule pas | rien, dans l'historique, ne doit contenir un secret |
| Découverte en ligne | les propositions s'acceptent aussi depuis l'instance en ligne, la demande étant transmise à la locale. Les communautés et le bouton « Tester » restent réservés à la locale | aucun secret ne passe par l'instance en ligne |
| Version des données recopiées | l'instance locale annonce la version des seules tables recopiées, pas celle de sa base | une mise à jour qui ne change rien à ce qui part en ligne n'oblige pas à mettre à jour l'autre instance d'abord |
| Application installée (PWA) | instance en ligne seulement, sans aucune copie de l'interface ni des états sur l'appareil. Sans réponse du serveur, une page le dit et réessaie seule | un état ancien ne doit jamais passer pour actuel, ni une ancienne version rester bloquée. Sans serveur, l'application ne sert à rien |
| Page ouverte pendant une mise à jour | un bandeau propose de recharger, sans le faire d'office | une application installée reste ouverte des jours, mais recharger seul ferait perdre une saisie en cours |
| Pas de gel avant l'événement | l'application continue d'évoluer après le début de l'installation sur place | des détails seront à régler sur le terrain, surtout une fois Internet disponible |
| Logos des marques | fichiers intégrés à l'application (`web/src/assets/brands`, avec leur origine et leur licence), dans la liste et la fiche, pas sur le plan | aucun téléchargement sur place, et un marqueur est trop petit pour rester lisible. Une marque sans logo libre garde l'affichage sans logo |
| Publication | une release GitHub construit l'image, la teste, puis publie cette même image sur `ghcr.io`, avec l'archive hors ligne en pièce jointe. Rien n'est publié si un test échoue | demande de l'équipe : déployer avec un `compose.yaml` et un `.env`. Ce qui est installé est exactement ce qui a été testé |
| Un seul `compose.yaml` depuis GitHub | l'instance en ligne se distingue par `FUTUROPLAN_ONLINE_URL` et `COMPOSE_PROJECT_NAME` dans `.env` | un fichier de moins à choisir. Les noms de volumes sont ceux de l'archive : on passe de l'une à l'autre sans perdre de données |
| Page « À propos » | version et journal des modifications intégrés à l'application, pour tous les comptes. Aucune recherche de mise à jour | elle fonctionne sans Internet et décrit toujours la version installée |

## 12. À confirmer

- [ ] Relevés SNMP du matériel réel : la phase 5 n'est terminée qu'une fois validée sur au moins deux constructeurs
- [ ] Matériel branché derrière les TV d'affichage
