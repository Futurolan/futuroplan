<script setup lang="ts">
import { watch } from 'vue'
import { user } from '../session'
import { online } from '../state'
import { checkUpdate, outdated } from '../update'

// An update restarts the server: the connection is lost, then comes back.
watch([online, () => user.value?.id], ([connected]) => connected && void checkUpdate(), { immediate: true })
const reload = () => location.reload()
</script>

<template>
  <div v-if="outdated" class="message warning" role="status">
    <span>Une nouvelle version de FuturoPLAN est disponible.</span>
    <button type="button" class="button small" @click="reload">Mettre à jour</button>
  </div>
</template>

<style scoped>
.message {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 12px;
  margin: 0;
  border-radius: 0;
  font-size: 0.9375rem;
}
</style>
