<script setup lang="ts">
import { computed, ref } from 'vue'
import { api } from '../api'
import { change, refresh } from '../state'
import { useTask } from '../useTask'

interface Preview {
  header: string[]
  columns: Record<string, string>
  lines: { line: number; text: string; action: 'add' | 'update' | 'same' | 'error'; message: string }[]
  check: string
}
const names: Record<string, string> = { a: 'Équipement', portA: 'Son port', b: 'Relié à', portB: 'Port de l’autre' }

const text = ref('')
const fileName = ref('')
const preview = ref<Preview | null>(null)
const operation = ref(0)
const task = useTask()

async function load(columns: Preview['columns'] | null) {
  await task.run(async () => {
    preview.value = await api<Preview>('POST', '/links/import/preview', { text: text.value, columns })
  })
}
async function choose(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  text.value = new TextDecoder('utf-8').decode(await file.arrayBuffer())
  input.value = '' // the same file may be chosen again once corrected
  preview.value = null
  operation.value = 0
  if (text.value.includes('\ufffd')) {
    task.error.value = "Le fichier n'est pas en UTF-8. Depuis Google Sheets : Fichier, Télécharger, CSV."
    return
  }
  fileName.value = file.name
  await load(null)
}
const lines = (a: Preview['lines'][number]['action']) => preview.value?.lines.filter((l) => l.action === a) ?? []
const added = computed(() => lines('add'))
const updated = computed(() => lines('update'))
const errors = computed(() => lines('error'))

function apply() {
  return task.run(async () => {
    const message = `Import terminé : ${added.value.length} liens ajoutés, ${updated.value.length} complétés.`
    operation.value = (await change('POST', '/links/import', { text: text.value, columns: preview.value?.columns, check: preview.value?.check })).operation
    preview.value = null
    return message
  })
}
function undo() {
  return task.run(async () => {
    const { skipped } = await api<{ skipped: number }>('POST', `/operations/${operation.value}/undo`)
    operation.value = 0
    await refresh()
    return skipped ? `Import annulé, sauf ${skipped} éléments modifiés depuis.` : 'Import annulé.'
  })
}
</script>

<template>
  <section class="card" aria-labelledby="t-import">
    <h2 id="t-import">Importer des liens</h2>
    <p>Un fichier CSV avec une ligne par câble : l'équipement, celui auquel il est relié, et leurs ports si tu les connais. Rien n'est enregistré avant ta validation, et aucun lien existant n'est supprimé.</p>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div v-if="task.done.value" class="message success" role="status">
      {{ task.done.value }} <button v-if="operation" type="button" class="link" @click="undo">Annuler l'import</button>
    </div>
    <label class="field">
      <strong>{{ fileName || 'Fichier CSV des liens' }}</strong>
      <input type="file" accept=".csv,text/csv" @change="choose" />
    </label>
    <template v-if="preview">
      <div class="columns">
        <div v-for="(label, f) in names" :key="f" class="field">
          <label :for="`l-${f}`">{{ label }}</label>
          <select :id="`l-${f}`" v-model="preview.columns[f]" @change="load(preview.columns)">
            <option value="">{{ f === 'a' || f === 'b' ? 'À choisir' : 'Absent du fichier' }}</option>
            <option v-for="h in preview.header.filter(Boolean)" :key="h">{{ h }}</option>
          </select>
        </div>
      </div>
      <p><strong>{{ added.length }}</strong> à ajouter, <strong>{{ updated.length }}</strong> à compléter, <strong>{{ lines('same').length }}</strong> inchangés, <strong>{{ errors.length }}</strong> en erreur</p>
      <details v-if="errors.length" open>
        <summary>{{ errors.length }} lignes ignorées</summary>
        <p v-for="l in errors.slice(0, 100)" :key="l.line">Ligne {{ l.line }}, {{ l.text }} : {{ l.message }}</p>
      </details>
      <details v-if="added.length">
        <summary>Détail des ajouts</summary>
        <p v-for="l in added.slice(0, 500)" :key="l.line">{{ l.text }}</p>
      </details>
      <button type="button" class="button primary" :disabled="task.busy.value || added.length + updated.length === 0" @click="apply">Importer</button>
    </template>
  </section>
</template>

<style scoped>
summary {
  min-height: 44px;
  padding: 10px 0;
  font-weight: 600;
  cursor: pointer;
}
details p {
  margin: 0 0 6px;
  overflow-wrap: anywhere;
}
</style>
