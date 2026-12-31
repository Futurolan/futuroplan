<script setup lang="ts">
import { ref } from 'vue'
import { api } from '../api'
import { change, state, type Device } from '../state'
import { useTask } from '../useTask'

/** The SNMP community of a device. The one in use never comes back from the server. */
const props = defineProps<{ device: Device }>()
const community = ref('')
const task = useTask()

function save(value: string) {
  return task.run(async () => {
    await change('PUT', `/devices/${props.device.id}/community`, { community: value })
    community.value = ''
    return value ? 'Communauté enregistrée.' : 'Il utilise de nouveau la communauté par défaut.'
  })
}
function test() {
  return task.run(async () => {
    const a = await api<{ name: string; description: string }>('POST', `/devices/${props.device.id}/snmp-test?event=${state.value?.eventId ?? 0}`, { community: community.value })
    return `Il répond : ${a.name || a.description || 'sans nom'}.`
  })
}
</script>

<template>
  <form class="community" @submit.prevent="save(community)">
    <div class="field">
      <label for="community">Communauté SNMP</label>
      <input id="community" v-model="community" type="password" maxlength="100" autocomplete="new-password" :placeholder="device.ownCommunity ? 'spécifique, déjà enregistrée' : state?.snmp?.default ? 'celle par défaut' : 'aucune'" />
      <small>En lecture seule de préférence, et en SNMP v2c. Elle n'est plus jamais affichée ensuite.</small>
    </div>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <p v-if="task.done.value" class="message success" role="status">{{ task.done.value }}</p>
    <div class="wrap">
      <button type="button" class="button" :disabled="task.busy.value" @click="test">Tester</button>
      <button class="button" :disabled="task.busy.value || !community">Utiliser cette communauté</button>
      <button v-if="device.ownCommunity" type="button" class="button" :disabled="task.busy.value" @click="save('')">Revenir à celle par défaut</button>
    </div>
  </form>
</template>

<style scoped>
.community {
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--border-soft);
}
</style>
