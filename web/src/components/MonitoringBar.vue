<script setup lang="ts">
import { computed } from 'vue'
import { status, problem } from '../status'

const storing = computed(() => status.value?.storing !== false)
</script>

<!-- What is wrong with the monitoring itself, on every page. -->
<template>
  <p v-if="problem" class="message error" role="alert"><strong>{{ problem }}</strong></p>
  <p v-if="!storing" class="message error" role="alert">
    L'historique des états ne s'enregistre plus. Vérifie l'espace disque du serveur. Les états affichés restent à jour.
  </p>
</template>

<style scoped>
.message {
  margin: 0;
  border-radius: 0;
  font-size: 0.9375rem;
}
</style>
