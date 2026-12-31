# Installer FuturoPLAN

Il faut un serveur Linux 64 bits (x86-64) avec Docker et Docker Compose. Aucun accès à Internet n'est nécessaire.

L'archive `futuroplan-<version>.tar.gz` est jointe à chaque [version publiée sur GitHub](https://github.com/Futurolan/futuroplan/releases). Si le serveur a accès à Internet, un `compose.yaml` et un `.env` suffisent : voir la [notice Docker Compose](https://github.com/Futurolan/futuroplan/blob/main/deploy/image/LISEZMOI.md).

1. Copier l'archive sur le serveur, puis : `tar xzf futuroplan-*.tar.gz && cd futuroplan`
2. Lancer `./install.sh`. Il affiche les adresses d'accès et un code.
3. Ouvrir l'adresse dans un navigateur et créer le premier administrateur avec ce code.

Port 80 déjà pris : `FUTUROPLAN_PORT=8080 ./install.sh`, ou modifier `.env` puis relancer `./install.sh`.

**Accès à distance et notifications** : installer une seconde instance chez un hébergeur, avec la même archive. Voir `EN-LIGNE.md`. C'est facultatif.

**SNMP** : dans Menu, « Système », saisir la communauté des équipements, en lecture seule. Le serveur doit être autorisé sur chacun d'eux (UDP 161), et LLDP activé pour découvrir les liens (« lldp run » sur Cisco).

**Mettre à jour** : extraire la nouvelle archive au même endroit et relancer `./install.sh`. Les réglages et les données sont conservés, et la base est copiée avant toute modification de son format.

**Code ou mot de passe perdu** : `./futuroplan.sh setup-code --new` tant qu'aucun administrateur n'existe, `./futuroplan.sh reset-password <identifiant>` ensuite.

**Données** : elles sont dans le volume Docker `futuroplan_data`. Ne jamais lancer `docker compose down --volumes`, qui les efface définitivement.
