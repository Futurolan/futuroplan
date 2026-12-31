<script setup lang="ts">
import { computed, ref } from 'vue'
import { api } from '../api'
import EventLine from '../components/EventLine.vue'
import { currentEvent, change, refresh, state } from '../state'
import { useTask } from '../useTask'

interface Mapping {
  columns: Record<string, string>
  types: Record<string, { type: string; roleId: number }>
  roles: Record<string, number>
  prefixes: Record<string, string>
}
interface Line {
  line: number
  name: string
  action: 'add' | 'update' | 'same' | 'error'
  question: '' | 'replaced' | 'renamed'
  accepted: boolean
  changes: { field: string; before: string; after: string }[]
  messages: string[]
}
interface Preview {
  header: string[]
  mapping: Mapping
  lines: Line[]
  missing: string[]
  check: string
}

const fieldNames: Record<string, string> = { name: 'Nom', type: 'Type', role: 'Rôle', vendor: 'Marque', model: 'Modèle', mac: 'Adresse MAC', ip: 'Adresse IP' }

const text = ref('')
const fileName = ref('')
const preview = ref<Preview | null>(null)
const accepted = ref<number[]>([])
/** Also change the address of the devices already placed. */
const eventIps = ref(true)
const task = useTask()
const operation = ref(0)

async function load(mapping: Mapping | null) {
  await task.run(async () => {
    preview.value = await api<Preview>('POST', '/import/preview', { text: text.value, mapping, accepted: accepted.value })
  })
}
async function choose(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  text.value = new TextDecoder('utf-8').decode(await file.arrayBuffer())
  if (text.value.includes('\ufffd')) {
    task.error.value = "Le fichier n'est pas en UTF-8. Depuis Google Sheets : Fichier, Télécharger, CSV."
    return
  }
  fileName.value = file.name
  accepted.value = []
  preview.value = null
  operation.value = 0
  await load(null)
}
const reload = () => load(preview.value?.mapping ?? null)

function answer(l: Line, yes: boolean) {
  accepted.value = yes ? [...accepted.value, l.line] : accepted.value.filter((n) => n !== l.line)
  return reload()
}
const count = (a: Line['action']) => preview.value?.lines.filter((l) => l.action === a && (l.question === '' || l.accepted)).length ?? 0
const questions = computed(() => preview.value?.lines.filter((l) => l.question !== '') ?? [])
const errors = computed(() => preview.value?.lines.filter((l) => l.action === 'error') ?? [])
const warned = computed(() => preview.value?.lines.filter((l) => l.action !== 'error' && l.messages.length > 0) ?? [])
const details = computed(() => preview.value?.lines.filter((l) => (l.action === 'add' || l.action === 'update') && l.question === '') ?? [])
const nothing = computed(() => count('add') + count('update') === 0 && !(eventIps.value && currentEvent.value))

function apply() {
  return task.run(async () => {
    const answer = await change('POST', '/import', {
      text: text.value,
      mapping: preview.value?.mapping,
      accepted: accepted.value,
      eventIps: eventIps.value && currentEvent.value !== null,
      check: preview.value?.check,
    })
    const message = `${count('add')} ajoutés, ${count('update')} modifiés.`
    operation.value = answer.operation
    preview.value = null
    return answer.operation ? `Import terminé : ${message}` : "Rien à changer : l'inventaire est déjà à jour."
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
  <h1>Importer un CSV</h1>
  <EventLine />
  <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
  <div v-if="task.done.value" class="message success" role="status">
    {{ task.done.value }}
    <button v-if="operation" type="button" class="link" @click="undo">Annuler l'import</button>
  </div>
  <section class="card">
    <p>Dans Google Sheets : Fichier, Télécharger, Valeurs séparées par des virgules (.csv). Rien n'est enregistré avant ta validation.</p>
    <label class="field">
      <strong>{{ fileName || 'Fichier CSV' }}</strong>
      <input type="file" accept=".csv,text/csv" @change="choose" />
    </label>
    <RouterLink to="/equipements" class="link">Voir les équipements</RouterLink>
  </section>

  <template v-if="preview">
    <section class="card">
      <h2>Colonnes</h2>
      <div class="columns">
        <div v-for="(label, f) in fieldNames" :key="f" class="field">
          <label :for="`c-${f}`">{{ label }}</label>
          <select :id="`c-${f}`" v-model="preview.mapping.columns[f]" @change="reload">
            <option value="">{{ f === 'name' ? 'À choisir' : 'Absente du fichier' }}</option>
            <option v-for="h in preview.header.filter(Boolean)" :key="h">{{ h }}</option>
          </select>
        </div>
      </div>
      <template v-if="Object.keys(preview.mapping.types).length">
        <h2>Valeurs de la colonne Type</h2>
        <div v-for="(kind, value) in preview.mapping.types" :key="value" class="value">
          <span>{{ value }}</span>
          <select v-model="kind.type" :aria-label="`Type pour ${value}`" @change="reload">
            <option value="">À choisir</option>
            <option v-for="t in state?.types" :key="t.key" :value="t.key">{{ t.name }}</option>
          </select>
          <select v-model="kind.roleId" :aria-label="`Rôle pour ${value}`" @change="reload">
            <option :value="0">Aucun rôle</option>
            <option v-for="r in state?.roles" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>
        </div>
      </template>
      <template v-if="Object.keys(preview.mapping.roles).length">
        <h2>Valeurs de la colonne Rôle</h2>
        <div v-for="(_, value) in preview.mapping.roles" :key="value" class="value two">
          <span>{{ value }}</span>
          <select v-model="preview.mapping.roles[value]" :aria-label="`Rôle pour ${value}`" @change="reload">
            <option :value="0">Aucun rôle</option>
            <option v-for="r in state?.roles" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>
        </div>
      </template>
      <template v-if="Object.keys(preview.mapping.prefixes).length">
        <h2>Type absent, déduit du début du nom</h2>
        <div v-for="(_, prefix) in preview.mapping.prefixes" :key="prefix" class="value two">
          <span>{{ prefix || '(sans lettres)' }}…</span>
          <select v-model="preview.mapping.prefixes[prefix]" :aria-label="`Type pour ${prefix}`" @change="reload">
            <option value="">À choisir</option>
            <option v-for="t in state?.types" :key="t.key" :value="t.key">{{ t.name }}</option>
          </select>
        </div>
      </template>
    </section>

    <section class="card" aria-label="Aperçu">
      <h2>Aperçu</h2>
      <p class="summary"><strong>{{ count('add') }}</strong> à ajouter, <strong>{{ count('update') }}</strong> à modifier, <strong>{{ count('same') }}</strong> inchangés, <strong>{{ errors.length }}</strong> en erreur</p>

      <details v-if="errors.length" open>
        <summary>{{ errors.length }} lignes ignorées</summary>
        <p v-for="l in errors.slice(0, 100)" :key="l.line">Ligne {{ l.line }}, {{ l.name || 'sans nom' }} : {{ l.messages.join(' ') }}</p>
      </details>
      <template v-if="questions.length">
        <h3>À confirmer</h3>
        <label v-for="l in questions" :key="l.line" class="check">
          <input type="checkbox" :checked="l.accepted" @change="answer(l, ($event.target as HTMLInputElement).checked)" />
          <span v-if="l.question === 'renamed'">{{ l.changes.find((c) => c.field === 'name')?.before }} s'appelle maintenant {{ l.name }} (même MAC)</span>
          <span v-else>{{ l.name }} est un nouveau matériel (MAC {{ l.changes.find((c) => c.field === 'mac')?.after }})</span>
        </label>
        <p class="soft">Une ligne non cochée est ignorée.</p>
      </template>
      <details v-if="warned.length">
        <summary>{{ warned.length }} remarques</summary>
        <p v-for="l in warned.slice(0, 100)" :key="l.line">{{ l.name }} : {{ l.messages.join(' ') }}</p>
      </details>
      <details v-if="details.length">
        <summary>Détail des {{ details.length }} ajouts et modifications</summary>
        <div v-for="l in details.slice(0, 500)" :key="l.line" class="detail">
          <strong>{{ l.name }}</strong> <small>{{ l.action === 'add' ? 'ajout' : 'modification' }}</small>
          <small v-for="c in l.changes.filter((c) => c.field !== 'name')" :key="c.field" class="change">
            {{ fieldNames[c.field] }} : <template v-if="l.action === 'update'">{{ c.before || 'vide' }} → </template>{{ c.after }}
          </small>
        </div>
      </details>
      <details v-if="preview.missing.length">
        <summary>{{ preview.missing.length }} équipements absents du fichier</summary>
        <p>{{ preview.missing.join(', ') }}. Ils ne sont pas modifiés.</p>
      </details>

      <label v-if="currentEvent" class="check"><input v-model="eventIps" type="checkbox" /> Appliquer aussi les IP du fichier aux équipements déjà placés dans {{ currentEvent.name }}</label>
      <button type="button" class="button primary" :disabled="task.busy.value || nothing" @click="apply">Importer</button>
    </section>
  </template>
</template>

<style scoped>
.value {
  display: grid;
  grid-template-columns: 1fr 1fr;
  align-items: center;
  gap: 6px 10px;
  padding: 8px 0;
  border-bottom: 1px solid var(--border-soft);
}
.value > span {
  grid-column: 1 / -1;
  font-weight: 600;
  overflow-wrap: anywhere;
}
.value.two > span {
  grid-column: auto;
}
.value + h2 {
  margin-top: 16px;
}
summary {
  min-height: 44px;
  padding: 10px 0;
  font-weight: 600;
  cursor: pointer;
}
details p,
.detail {
  margin: 0 0 8px;
  overflow-wrap: anywhere;
}
.change {
  display: block;
}
h3 {
  margin: 8px 0 0;
  font-size: 1rem;
}
</style>
