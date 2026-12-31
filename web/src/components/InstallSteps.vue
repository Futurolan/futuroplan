<script setup lang="ts">
import { browserOf } from '../install'

const browser = browserOf()
</script>

<template>
  <ol v-if="browser === 'ios'">
    <li>Dans Safari, touche le bouton de partage. Il est parfois rangé derrière « ••• ».</li>
    <li>Choisis « Sur l'écran d'accueil ». Si une option propose de l'ouvrir comme une app web, laisse-la activée, puis touche « Ajouter ».</li>
    <li>Ouvre FuturoPLAN depuis sa nouvelle icône et connecte-toi à nouveau.</li>
  </ol>
  <ol v-else-if="browser === 'android'">
    <li>Ouvre le menu du navigateur (⋮).</li>
    <li>Choisis « Installer l'application » ou « Ajouter à l'écran d'accueil ».</li>
    <li>Ouvre FuturoPLAN depuis sa nouvelle icône.</li>
  </ol>
  <ol v-else-if="browser === 'mac-safari'">
    <li>Dans la barre des menus, ouvre «&nbsp;Fichier&nbsp;».</li>
    <li>Choisis « Ajouter au Dock ».</li>
    <li>Ouvre FuturoPLAN depuis le Dock et connecte-toi à nouveau.</li>
  </ol>
  <p v-else-if="browser === 'firefox-desktop'">Avec Firefox sur ordinateur, l'installation n'est pas toujours possible. Ouvre cette page dans Chrome ou Edge.</p>
  <p v-else>Dans Chrome ou Edge, utilise l'icône d'installation à droite de la barre d'adresse, ou cherche « Installer » dans le menu du navigateur.</p>
</template>

<style scoped>
ol {
  margin: 0;
  padding-left: 22px;
}
li {
  margin-bottom: 6px;
}
p {
  margin: 0;
}
</style>
