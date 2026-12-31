<script setup lang="ts">
import InstallSteps from '../components/InstallSteps.vue'
import { canPrompt, install, installed, standalone } from '../install'
import { useTask } from '../useTask'

const { busy, error, run } = useTask()
</script>

<template>
  <h1>Installer l'application</h1>
  <p>FuturoPLAN s'ouvre alors depuis sa propre icône, dans sa propre fenêtre, sur un téléphone comme sur un ordinateur.</p>
  <section class="card">
    <p v-if="installed || standalone()" class="message success last" role="status">FuturoPLAN est installé. Ouvre-le depuis son icône.</p>
    <template v-else-if="canPrompt || busy">
      <button type="button" class="button primary" :disabled="busy" @click="run(install)">Installer</button>
    </template>
    <template v-else>
      <InstallSteps />
      <p class="soft hint">Déjà installé sur cet appareil ? Ouvre-le depuis son icône.</p>
    </template>
    <p v-if="error" class="message error" role="alert">{{ error }}</p>
  </section>
  <section class="card soft">
    <h2>À savoir</h2>
    <ul>
      <li>L'application a besoin d'Internet : elle ne garde aucun état en mémoire, pour ne jamais montrer une ancienne situation.</li>
      <li>Rien à réinstaller lors des mises à jour : un bandeau les signale si l'application est ouverte.</li>
      <li>Les notifications s'activent ensuite dans Menu, puis Notifications.</li>
    </ul>
  </section>
</template>

<style scoped>
ul {
  margin: 0;
  padding-left: 22px;
}
li {
  margin-bottom: 6px;
}
.last {
  margin: 0;
}
.hint {
  margin: 12px 0 0;
}
</style>
