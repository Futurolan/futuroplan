# Installer l'instance en ligne

Facultatif. L'instance en ligne montre une copie de l'instance locale hors du réseau de la LAN, transmet les modifications et envoie les notifications. L'instance locale fonctionne entièrement sans elle.

Il faut un serveur Linux 64 bits avec Docker et Docker Compose, un reverse proxy qui gère le HTTPS, et un nom de domaine qui pointe vers lui. Le serveur doit pouvoir joindre Internet en HTTPS (services de notifications de Google, Apple, Mozilla et Microsoft).

## 1. Installer

```bash
tar xzf futuroplan-*.tar.gz && cd futuroplan
```

```bash
./install.sh --en-ligne https://futuroplan.exemple.fr
```

Le script affiche la **clé de liaison**. Pour la revoir : `./futuroplan.sh link-key`.

L'application écoute sur le port 8080 de toutes les adresses IPv4 du serveur (`0.0.0.0`). Pour changer, même après coup, sans perdre les données ni la clé :

- **Port déjà pris** : `FUTUROPLAN_PORT=8181 ./install.sh`
- **Reverse proxy sur ce même serveur** : `FUTUROPLAN_BIND=127.0.0.1 ./install.sh`. Le port n'est alors plus joignable de l'extérieur, c'est le plus sûr.
- **Une seule adresse du serveur** : `FUTUROPLAN_BIND=192.0.2.10 ./install.sh`

Ces réglages sont gardés dans `.env`.

### Réserver le port au reverse proxy

Avec `0.0.0.0`, le port est ouvert en HTTP à tout le réseau du serveur, **et à Internet si le serveur a une adresse IP publique**. Docker passe en général avant `ufw`, qui ne le bloque donc pas. Si un pare-feu protège déjà le serveur en amont, y fermer ce port suffit.

Sinon, avec un Docker classique (pas « rootless »), la règle se met dans la chaîne `DOCKER-USER`. À lancer en root, en remplaçant `eth0` par l'interface réseau du serveur et `IP_DU_PROXY` par l'adresse du reverse proxy :

```bash
iptables -I DOCKER-USER -i eth0 -p tcp -m conntrack --ctorigdstport 8080 --ctdir ORIGINAL ! -s IP_DU_PROXY -j DROP
```

Elle disparaît au redémarrage du serveur si elle n'est pas enregistrée, par exemple avec le paquet `iptables-persistent`.

`FUTUROPLAN_TRUSTED_PROXIES`, dans `.env`, liste les adresses dont les en-têtes `X-Forwarded-*` sont acceptés. Par défaut, toutes les adresses privées. Si le proxy a une adresse publique, l'y ajouter.

## 2. Configurer le reverse proxy

Dans les exemples, `127.0.0.1` convient à un proxy installé sur le même serveur. S'il est sur une autre machine, mettre à la place l'adresse IP du serveur de FuturoPLAN.

Il doit garder l'en-tête `Host` et transmettre `X-Forwarded-For` et `X-Forwarded-Proto`. Sinon, la connexion est refusée (« Requête refusée : elle vient d'un autre site »).

**nginx**

```nginx
server {
    listen 443 ssl;
    server_name futuroplan.exemple.fr;
    # ssl_certificate et ssl_certificate_key, comme pour les autres sites

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_read_timeout 60s;
    }
}
```

**Caddy**

```
futuroplan.exemple.fr {
    reverse_proxy 127.0.0.1:8080
}
```

**Traefik, ou un autre proxy qui tourne dans Docker** : il ne voit pas `127.0.0.1` du serveur. Créer `compose.proxy.yaml` à côté de `compose.online.yaml`, avec le réseau du proxy (ici `proxy`) :

```yaml
services:
  futuroplan:
    networks: [default, proxy]
    labels:
      traefik.enable: "true"
      traefik.docker.network: proxy
      traefik.http.routers.futuroplan.rule: Host(`futuroplan.exemple.fr`)
      traefik.http.routers.futuroplan.entrypoints: websecure
      traefik.http.routers.futuroplan.tls.certresolver: letsencrypt
      traefik.http.services.futuroplan.loadbalancer.server.port: 8080
networks:
  proxy:
    external: true
```

Adapter `websecure` et `letsencrypt` aux noms utilisés sur ce serveur. Puis, dans `.env`, remplacer la première ligne de réglage par `COMPOSE_FILE=compose.online.yaml:compose.proxy.yaml` et relancer `./install.sh`.

## 3. Relier l'instance locale

Sur l'instance locale, avec un compte administrateur : **Menu, Instance en ligne**. Saisir l'adresse `https://…` et la clé. Les comptes, les plans et les équipements arrivent tout seuls. Aucun port n'est à ouvrir côté événement : c'est l'instance locale qui appelle.

## 4. Installer l'application et activer les notifications

Chacun ouvre l'adresse en ligne sur son téléphone ou son ordinateur, avec son compte habituel, puis **Menu, Installer l'application**. Ensuite, depuis la nouvelle icône : **Menu, Notifications**. Sur iPhone, les notifications ne fonctionnent que dans l'application installée. Ailleurs, l'installation est facultative.

## Ensuite

- **Mettre à jour** : l'instance en ligne d'abord, l'instance locale ensuite. Extraire l'archive au même endroit et relancer `./install.sh`, sans option.
- **Clé divulguée** : `./futuroplan.sh link-key --new`, puis saisir la nouvelle sur l'instance locale.
- **Comptes** : ils se gèrent sur l'instance locale. Comme cette adresse est publique, choisir des mots de passe solides.
- **Données** : volume Docker `futuroplan-online_data`. S'il est perdu, l'instance locale renvoie tout, mais chacun doit réactiver ses notifications et la clé change.
