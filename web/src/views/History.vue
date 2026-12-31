<script setup lang="ts">
import { ref, watch } from 'vue'
import { api } from '../api'
import { confirm } from '../confirm'
import { formatDate } from '../format'
import type { Operation } from '../operations'
import { refresh, state } from '../state'
import { useTask } from '../useTask'

const list = ref<Operation[]>([])
const loading = useTask()
const task = useTask()
const load = () =>
  loading.run(async () => {
    list.value = await api<Operation[]>('GET', '/operations')
  })
watch(() => state.value?.revision, load, { immediate: true })

async function undo(o: Operation) {
  if (!(await confirm({ title: 'Annuler cette action ?', text: `${o.label}. Ce qui a été modifié depuis reste tel quel.`, yes: "Annuler l'action" }))) return
  await task.run(async () => {
    const { skipped } = await api<{ skipped: number }>('POST', `/operations/${o.id}/undo`)
    await refresh()
    return skipped ? `Annulé, sauf ${skipped} éléments modifiés depuis.` : 'Annulé.'
  })
}
</script>

<template>
  <h1>Dernières actions</h1>
  <p v-if="loading.error.value || task.error.value" class="message error" role="alert">{{ loading.error.value || task.error.value }}</p>
  <p v-if="task.done.value" class="message success" role="status">{{ task.done.value }}</p>
  <ul class="plain card">
    <li v-for="o in list" :key="o.id">
      <span>{{ o.label }}<small>{{ formatDate(o.at) }}, {{ o.username }}{{ o.undone ? ' · annulé' : '' }}</small></span>
      <button v-if="o.canUndo" type="button" class="button small" :aria-label="`Annuler : ${o.label}`" @click="undo(o)">Annuler</button>
    </li>
    <li v-if="list.length === 0">Aucune action pour le moment.</li>
  </ul>
</template>

<style scoped>
.card {
  padding: 0 12px;
}
li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-height: 56px;
  padding: 6px 0;
  border-bottom: 1px solid var(--border-soft);
  overflow-wrap: anywhere;
}
li:last-child {
  border: 0;
}
small {
  display: block;
}
</style>
