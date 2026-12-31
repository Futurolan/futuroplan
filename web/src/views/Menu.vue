<script setup lang="ts">
import { computed } from 'vue'
import type { Role } from '../api'
import { standalone } from '../install'
import { can, canLocally, isMirror, roleNames, user } from '../session'
import { currentEvent } from '../state'

const links: { to: string; label: string; hint: string; role: Role; /** Only on the local instance. */ local?: boolean; /** Only on the online one, not installed yet. */ install?: boolean }[] = [
  { to: '/notifications', label: 'Notifications', hint: 'être prévenu des pannes sur ce téléphone', role: 'viewer' },
  { to: '/installer', label: "Installer l'application", hint: 'une icône et une fenêtre à part, sur cet appareil', role: 'viewer', install: true },
  { to: '/evenements', label: 'Événements', hint: 'changer d’événement, en créer un autre', role: 'viewer' },
  { to: '/plans', label: 'Plans', hint: 'importer, remplacer, revenir en arrière', role: 'editor', local: true },
  { to: '/import', label: 'Importer un CSV', hint: "mettre l'inventaire à jour", role: 'editor', local: true },
  { to: '/liens', label: 'Liens', hint: 'câblage, import, points sans chemin connu', role: 'viewer' },
  { to: '/decouverte', label: 'Découverte', hint: 'voisins et modèles annoncés par les équipements', role: 'editor' },
  { to: '/ecrans', label: "TV d'affichage", hint: 'associer une TV, choisir ce qu’elle montre', role: 'editor' },
  { to: '/historique', label: 'Dernières actions', hint: 'voir qui a fait quoi, annuler', role: 'editor' },
  { to: '/icones', label: 'Rôles et icônes', hint: 'ce que montrent les marqueurs', role: 'administrator', local: true },
  { to: '/utilisateurs', label: 'Utilisateurs', hint: 'comptes et droits', role: 'administrator', local: true },
  { to: '/en-ligne', label: 'Instance en ligne', hint: 'accès à distance, alertes sur les téléphones', role: 'administrator', local: true },
  { to: '/systeme', label: 'Système', hint: 'supervision, SNMP, sauvegardes, disque, fuseau horaire', role: 'administrator', local: true },
  { to: '/compte', label: 'Mon compte', hint: 'thème, mot de passe, déconnexion', role: 'viewer' },
  { to: '/a-propos', label: 'À propos', hint: 'version installée, nouveautés', role: 'viewer' },
]
const mine = computed(() => links.filter((l) => (l.install ? isMirror.value && !standalone() : l.local ? canLocally(l.role) : can(l.role))))
</script>

<template>
  <template v-if="user">
    <h1>Bonjour {{ user.username }}</h1>
    <p class="soft">{{ roleNames[user.role] }}<template v-if="currentEvent"> · {{ currentEvent.name }}</template></p>
    <ul class="plain card">
      <li v-for="l in mine" :key="l.to">
        <RouterLink :to="l.to">{{ l.label }}<small>{{ l.hint }}</small></RouterLink>
      </li>
    </ul>
    <p v-if="isMirror" class="soft">Tu es sur l'instance en ligne. Les plans, les imports, les comptes et les réglages se gèrent sur l'instance locale.</p>
  </template>
</template>

<style scoped>
.card {
  padding: 0 12px;
}
li + li {
  border-top: 1px solid var(--border-soft);
}
a {
  display: block;
  min-height: 56px;
  padding: 8px 0;
  color: var(--text);
  font-weight: 600;
  text-decoration: none;
}
small {
  display: block;
  font-weight: 400;
}
</style>
