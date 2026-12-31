# Installer FuturoPLAN avec Docker Compose

Il faut un serveur Linux 64 bits (x86-64) avec Docker et Docker Compose. L'image est publiée par GitHub à chaque version : `ghcr.io/futurolan/futuroplan`. Internet ne sert qu'à la télécharger. Ensuite, FuturoPLAN fonctionne et redémarre sans.

**Serveur sans Internet** : prendre plutôt l'archive `futuroplan-<version>.tar.gz`, jointe à chaque [version](https://github.com/Futurolan/futuroplan/releases). Elle contient l'image, voir [LISEZMOI.md](../LISEZMOI.md).

## Installer

Dans un dossier vide :

```bash
curl -fL -o compose.yaml https://github.com/Futurolan/futuroplan/releases/latest/download/compose.yaml
```

```bash
curl -fL -o .env https://github.com/Futurolan/futuroplan/releases/latest/download/env.example
```

Adapter `.env` si besoin, puis démarrer :

```bash
docker compose up -d --wait
```

Afficher le code demandé pour créer le premier administrateur :

```bash
docker compose exec futuroplan futuroplan setup-code
```

Ouvrir ensuite `http://<adresse IP du serveur>:8080`.

## Instance en ligne

Même procédure, avec trois lignes à remplir dans `.env` avant de démarrer :

```
FUTUROPLAN_ONLINE_URL=https://futuroplan.exemple.fr
FUTUROPLAN_BIND=0.0.0.0
COMPOSE_PROJECT_NAME=futuroplan-online
```

`FUTUROPLAN_BIND=127.0.0.1` est plus sûr si le reverse proxy est sur le même serveur. Sa configuration est dans [EN-LIGNE.md](../EN-LIGNE.md), à partir du point 2. La clé de liaison s'affiche avec :

```bash
docker compose exec futuroplan futuroplan link-key
```

## Mettre à jour

L'instance en ligne d'abord, l'instance locale ensuite. Si `.env` donne une version précise, y écrire la nouvelle. Puis :

```bash
docker compose pull
```

```bash
docker compose up -d --wait
```

La base est copiée avant toute modification de son format. Revenir à une version plus ancienne n'est pas prévu.

Pendant l'événement, une version précise dans `.env` évite toute mise à jour par erreur.

## Passer de l'archive à cette méthode

Les données sont conservées : elles sont dans un volume Docker, retrouvé grâce au nom de l'installation. Il ne faut pas revenir à une version plus ancienne que celle en place (Menu, « À propos »).

1. Dans le dossier de l'installation, garder une copie de `.env` et de `compose.yaml`.
2. Remplacer les deux fichiers comme pour une installation, puis reporter ses réglages dans le nouveau `.env`, sans la ligne `COMPOSE_FILE`.
3. Vérifier `COMPOSE_PROJECT_NAME` : `futuroplan` pour l'instance locale, `futuroplan-online` pour celle en ligne.
4. `docker compose up -d --wait`

Si l'application demande de créer un administrateur, le nom de l'installation n'est pas le bon : ne rien saisir, `docker compose down` (sans `--volumes`), et corriger `COMPOSE_PROJECT_NAME`.

## Autres commandes

- **Mot de passe perdu** : `docker compose exec futuroplan futuroplan reset-password <identifiant>`
- **Code du premier administrateur perdu** : `docker compose exec futuroplan futuroplan setup-code --new`
- **Clé de liaison divulguée** : `docker compose exec futuroplan futuroplan link-key --new`, puis `docker compose restart`
- **Journal** : `docker compose logs --tail 200 --follow`

Ne jamais lancer `docker compose down --volumes`, qui efface définitivement les données.
