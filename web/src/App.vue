<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import AppNav from './components/AppNav.vue'
import ConfirmDialog from './components/ConfirmDialog.vue'
import MonitoringBar from './components/MonitoringBar.vue'
import NoticeBar from './components/NoticeBar.vue'
import UpdateBar from './components/UpdateBar.vue'
import { isMirror, loadError, loadSession, session, user } from './session'
import { activeEvent, clock, currentEvent, freshAt, moment, online, state, viewEvent } from './state'
import { frozenSince } from './status'
import { checkUpdate } from './update'
import SetUp from './views/SetUp.vue'
import SignIn from './views/SignIn.vue'

// Coming back to the application refreshes the rights and the notices.
function refresh() {
  if (document.visibilityState !== 'visible') return
  void loadSession()
  void checkUpdate()
}
onMounted(() => document.addEventListener('visibilitychange', refresh))
onUnmounted(() => document.removeEventListener('visibilitychange', refresh))
</script>

<template>
  <div v-if="loadError" class="message error offline" role="alert">
    <span>{{ loadError }}</span>
    <button type="button" class="button" @click="loadSession">Réessayer</button>
  </div>
  <template v-if="session">
    <SetUp v-if="session.setupRequired && !user" />
    <SignIn v-else-if="!user" />
    <div v-else class="app" :class="{ full: $route.meta.full, stale: !online || frozenSince }">
      <AppNav />
      <UpdateBar />
      <NoticeBar />
      <!-- What is shown must never pass for current when it is not. -->
      <div v-if="!online" class="message error lost" role="alert">
        <strong>Connexion au serveur perdue.</strong>
        <template v-if="state"> Affichage de {{ clock(freshAt) }}, peut-être dépassé.</template>
        <template v-if="isMirror">Vérifie l'accès à Internet de cet appareil.</template>
        <template v-else>Vérifie que le téléphone est resté sur le wifi : sans Internet, il peut basculer seul sur la 4G.</template>
      </div>
      <div v-else-if="frozenSince" class="message error lost" role="alert">
        <strong>Données figées depuis {{ moment(frozenSince) }}.</strong>
        L'instance locale n'envoie plus rien. Sur place, utilise son adresse IP : elle peut continuer à surveiller le réseau.
      </div>
      <MonitoringBar v-else />
      <div v-if="currentEvent && activeEvent && !currentEvent.active" class="message warning lost other" role="status">
        <span>Tu consultes <strong>{{ currentEvent.name }}</strong>, qui n'est pas l'événement actif.</span>
        <button type="button" class="button small" @click="viewEvent(activeEvent)">Revenir à {{ activeEvent.name }}</button>
      </div>
      <main :class="{ page: !$route.meta.full }"><RouterView /></main>
      <ConfirmDialog />
    </div>
  </template>
</template>

<style scoped>
.lost {
  margin: 0;
  border-radius: 0;
  font-size: 0.9375rem;
}
.other {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 12px;
}
.offline {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin: 12px;
}
</style>
