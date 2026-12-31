<script setup lang="ts">
import { computed } from 'vue'
import type { Role } from '../api'
import { standalone } from '../install'
import { can, canLocally, isMirror, roleNames, user } from '../session'
import { currentEvent } from '../state'

const groups = ["Pendant l'événement", 'Préparation', 'Réglages']
const links: { to: string; label: string; hint: string; role: Role; /** Rank in the names below. */ group: number; icon: string; /** Only on the local instance. */ local?: boolean; /** Only on the online one, not installed yet. */ install?: boolean }[] = [
  { to: '/notifications', label: 'Notifications', hint: 'être prévenu des pannes sur ce téléphone', role: 'viewer', group: 0, icon: 'M6 16v-5a6 6 0 0 1 12 0v5l1.5 2h-15zM10 21h4' },
  { to: '/installer', label: "Installer l'application", hint: 'une icône et une fenêtre à part, sur cet appareil', role: 'viewer', install: true, group: 0, icon: 'M7 3h10v18H7zM11 18h2' },
  { to: '/evenements', label: 'Événements', hint: 'changer d’événement, en créer un autre', role: 'viewer', group: 1, icon: 'M4 6h16v14H4zM4 10h16M8 3v5M16 3v5' },
  { to: '/plans', label: 'Plans', hint: 'importer, remplacer, revenir en arrière', role: 'editor', local: true, group: 1, icon: 'M9 4 3 6.5v13.5l6-2.5 6 2.5 6-2.5V4l-6 2.5zM9 4v13.5M15 6.5V20' },
  { to: '/import', label: 'Importer un CSV', hint: "mettre l'inventaire à jour", role: 'editor', local: true, group: 1, icon: 'M6 3h9l4 4v14H6zM12 10v7M9 14l3 3 3-3' },
  { to: '/liens', label: 'Liens', hint: 'câblage, import, points sans chemin connu', role: 'viewer', group: 1, icon: 'M7.3 11 16.7 7M7.3 13l9.4 4M5 9.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5zM19 3.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5zM19 15.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z' },
  { to: '/decouverte', label: 'Découverte', hint: 'voisins et modèles annoncés par les équipements', role: 'editor', group: 1, icon: 'M12 3a9 9 0 1 0 9 9M12 8a4 4 0 1 0 4 4M12 12l7-7' },
  { to: '/ecrans', label: "TV d'affichage", hint: 'associer une TV, choisir ce qu’elle montre', role: 'editor', group: 0, icon: 'M3 5h18v12H3zM8 21h8' },
  { to: '/historique', label: 'Dernières actions', hint: 'voir qui a fait quoi, annuler', role: 'editor', group: 0, icon: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7v5l3 2' },
  { to: '/icones', label: 'Rôles et icônes', hint: 'ce que montrent les marqueurs', role: 'administrator', local: true, group: 1, icon: 'M4 4h7v7H4zM13 13h7v7h-7zM16.5 4l3.5 7h-7zM7.5 13a3.5 3.5 0 1 0 0 7 3.5 3.5 0 0 0 0-7z' },
  { to: '/utilisateurs', label: 'Utilisateurs', hint: 'comptes et droits', role: 'administrator', local: true, group: 2, icon: 'M9 4a3.5 3.5 0 1 0 0 7 3.5 3.5 0 0 0 0-7zM2.5 20c0-4 3-6 6.5-6s6.5 2 6.5 6M16 4.5a3.5 3.5 0 0 1 0 6.5M18 14.5c2.2.8 3.5 2.6 3.5 5.5' },
  { to: '/en-ligne', label: 'Instance en ligne', hint: 'accès à distance, alertes sur les téléphones', role: 'administrator', local: true, group: 2, icon: 'M7 18a4.5 4.5 0 0 1-.5-9 6 6 0 0 1 11.5 1.5A3.8 3.8 0 0 1 17.5 18z' },
  { to: '/systeme', label: 'Système', hint: 'supervision, SNMP, sauvegardes, disque, fuseau horaire', role: 'administrator', local: true, group: 2, icon: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 5v4M9 15v4' },
  { to: '/compte', label: 'Mon compte', hint: 'thème, mot de passe, déconnexion', role: 'viewer', group: 2, icon: 'M12 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM4 21c0-4 4-6 8-6s8 2 8 6' },
  { to: '/a-propos', label: 'À propos', hint: 'version installée, nouveautés', role: 'viewer', group: 2, icon: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 11v5M12 8h.01' },
]
const mine = computed(() => links.filter((l) => (l.install ? isMirror.value && !standalone() : l.local ? canLocally(l.role) : can(l.role))))
</script>

<template>
  <template v-if="user">
    <h1>Bonjour {{ user.username }}</h1>
    <p class="under-title">{{ roleNames[user.role] }}<template v-if="currentEvent"> · {{ currentEvent.name }}</template></p>
    <template v-for="(name, g) in groups" :key="name">
      <h2>{{ name }}</h2>
      <ul class="plain">
        <li v-for="l in mine.filter((x) => x.group === g)" :key="l.to">
          <RouterLink :to="l.to">
            <span class="icon"><svg viewBox="0 0 24 24" aria-hidden="true"><path :d="l.icon" /></svg></span>
            <span class="text">{{ l.label }}<small>{{ l.hint }}</small></span>
            <svg class="go" viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7" /></svg>
          </RouterLink>
        </li>
      </ul>
    </template>
    <p v-if="isMirror" class="soft">Tu es sur l'instance en ligne. Les plans, les imports, les comptes et les réglages se gèrent sur l'instance locale.</p>
  </template>
</template>

<style scoped>
ul {
  margin-bottom: 22px;
}
h2 {
  margin-bottom: 2px;
}
li + li {
  border-top: 1px solid var(--border-soft);
}
a {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 60px;
  padding: 8px 0;
  color: var(--text);
  font-weight: 600;
  line-height: 1.25;
  text-decoration: none;
}
.text {
  flex: 1;
  min-width: 0;
}
small {
  display: block;
  font-weight: 400;
}
.icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 42px;
  height: 42px;
  border-radius: 12px;
  background: var(--accent);
  color: var(--on-accent);
}
svg {
  width: 24px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.go {
  flex: none;
  width: 18px;
  color: var(--text-soft);
}
</style>
