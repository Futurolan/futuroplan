<script setup lang="ts">
import { api } from '../api'
import { formatDate } from '../format'
import { canLocally, isMirror, loadSession, session } from '../session'
import { useTask } from '../useTask'

const { busy, error, run } = useTask()

function acknowledge() {
  return run(async () => {
    await api('DELETE', '/system/recovery')
    await loadSession()
  })
}
</script>

<template>
  <div v-if="session?.notices" class="notices" role="status">
    <div v-if="session.notices.recovery && !isMirror" class="message warning">
      <p v-if="session.notices.recovery.backupAt">
        La base était endommagée le {{ formatDate(session.notices.recovery.at) }}. L'application a repris la copie du
        {{ formatDate(session.notices.recovery.backupAt) }} : les changements faits entre les deux sont perdus.
      </p>
      <p v-else>
        La base était endommagée le {{ formatDate(session.notices.recovery.at) }}, sans copie utilisable. L'application est
        repartie d'une base vide.
      </p>
      <p>Le fichier abîmé est conservé dans {{ session.notices.recovery.damaged }}.</p>
      <p v-if="error" role="alert">{{ error }}</p>
      <button v-if="canLocally('administrator')" type="button" class="button" :disabled="busy" @click="acknowledge">J'ai compris</button>
    </div>
    <p v-if="session.notices.diskLow" class="message error">
      Disque presque plein : moins de 10 % libre. Les prochains changements risquent de ne pas être enregistrés.
    </p>
    <p v-if="session.notices.backupFailed" class="message error">
      La dernière copie de sécurité de la base a échoué. Vérifie l'espace disque du serveur.
    </p>
  </div>
</template>

<style scoped>
.notices {
  max-width: 640px;
  margin: 0 auto;
  padding: 0 12px;
}
.message {
  margin: 12px 0 0;
}
.message p {
  margin: 0 0 8px;
}
</style>
