<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import BrandLogo from '../components/BrandLogo.vue'
import BottomSheet from '../components/BottomSheet.vue'
import DeviceDetails from '../components/DeviceDetails.vue'
import DeviceForm from '../components/DeviceForm.vue'
import DeviceMark from '../components/DeviceMark.vue'
import EventLine from '../components/EventLine.vue'
import NeighbourPicker from '../components/NeighbourPicker.vue'
import SeriesForm from '../components/SeriesForm.vue'
import { confirm } from '../confirm'
import { ambiguous, byName, isOutside, search } from '../devices'
import { shown } from '../placement'
import { can, canLocally } from '../session'
import { currentEvent, change, devices, plans, refresh, state, statusOf, versionOf, type Device } from '../state'
import { stateNames, states, type DeviceState } from '../status'
import { useTask } from '../useTask'

const router = useRouter()
const route = useRoute()
const query = ref('')
const type = ref('')
const role = ref(0)
const model = ref('')
const where = ref('all')
/** Filter by state, which the monitoring page may ask for. */
const asked = String(route.query['state'] ?? '') as DeviceState
const condition = ref<DeviceState | ''>(states.includes(asked) ? asked : '')
const limit = ref(100)

const all = computed(() => devices.value.map(shown).sort(byName))
const same = computed(() => (state.value ? ambiguous(state.value) : new Set<number>()))
const isOut = (d: Device) => {
  const v = versionOf(plans.value.find((p) => p.id === d.deployment?.planId))
  return v !== undefined && d.deployment !== null && isOutside(d.deployment, v)
}
const tests: Record<string, { label: string; test: (d: Device) => boolean }> = {
  all: { label: 'Tous', test: (d) => !d.archived },
  todo: { label: 'Non placés', test: (d) => !d.deployment?.planId && !d.archived },
  placed: { label: 'Placés', test: (d) => Boolean(d.deployment?.planId) },
  outside: { label: 'Hors du plan, à replacer', test: isOut },
  same: { label: 'Identiques sur le plan', test: (d) => same.value.has(d.id) },
  archived: { label: 'Archivés', test: (d) => d.archived },
}
/** The situations that would only show an empty list are left out. */
const situations = computed(() =>
  Object.entries(tests)
    .filter(([key, t]) => key === where.value || !['same', 'outside', 'archived'].includes(key) || all.value.some(t.test))
    .map(([key, t]) => ({ key, label: t.label })),
)
const models = computed(() => [...new Set(devices.value.map((d) => d.model))].filter(Boolean).sort())
const list = computed(() =>
  search(
    all.value.filter(
      (d) =>
        tests[where.value]?.test(d) &&
        (!condition.value || statusOf(d)?.state === condition.value) &&
        (!type.value || d.type === type.value) &&
        (!role.value || d.roleId === role.value) &&
        (!model.value || d.model === model.value),
    ),
    query.value,
  ),
)
watch([query, type, role, model, where, condition], () => (limit.value = 100))
const filtering = computed(() => Boolean(query.value.trim() || type.value || role.value || model.value || condition.value) || where.value !== 'all')
function reset() {
  query.value = type.value = model.value = condition.value = ''
  role.value = 0
  where.value = 'all'
  // Otherwise the state asked by the monitoring page would come back on reload.
  if (route.query['state']) void router.replace({ query: { ...route.query, state: undefined } })
}

const openId = ref<number | null>(Number(route.query['device'] ?? 0) || null)
const open = computed(() => devices.value.find((d) => d.id === openId.value))
const adding = ref<'' | 'one' | 'series'>('')
const task = useTask()
/** What the last action can undo. */
const undoable = ref(0)

function status(d: Device): string {
  if (d.archived) return 'archivé'
  const p = plans.value.find((x) => x.id === d.deployment?.planId)
  return p ? p.name : 'non placé'
}

// Selection
const selecting = ref(false)
const chosen = ref(new Set<number>())
watch(selecting, () => (chosen.value = new Set()))
function toggle(id: number) {
  const next = new Set(chosen.value)
  if (!next.delete(id)) next.add(id)
  chosen.value = next
}
const targets = computed(() => list.value.filter((d) => chosen.value.has(d.id)).map((d) => d.id))
const newRole = ref(0)
const warnings: Record<string, string> = {
  withdraw: 'Ils redeviennent des spares : ils ne sont plus supervisés. Leurs liens sont gardés.',
  archive: "Ils quitteront l'événement actif et ses plans. Leur historique est gardé.",
  delete: "Ils disparaîtront de l'inventaire. Un équipement qui a déjà servi ne peut être qu'archivé.",
}
async function bulk(action: string, label: string) {
  const ids = targets.value
  const text = warnings[action]
  if (text && !(await confirm({ title: `${label} : ${ids.length} équipement${ids.length > 1 ? 's' : ''} ?`, text: `${text} Tu pourras annuler.`, yes: label, danger: action === 'delete' }))) return
  await act(async () => {
    const { operation } = await change('POST', '/devices/bulk', { action, ids, roleId: newRole.value })
    undoable.value = operation
    selecting.value = false
    return operation ? `${label} : c'est fait.` : 'Rien à changer.'
  })
}
/** Choosing the device to link those selected to. */
const linking = ref(false)
function linkTo(d: Device) {
  const ids = targets.value.filter((id) => id !== d.id)
  linking.value = false
  return act(async () => {
    const { operation } = await change('POST', '/links', { links: ids.map((id) => ({ a: { deviceId: id, port: '' }, b: { deviceId: d.id, port: '' } })) })
    undoable.value = operation
    selecting.value = false
    return operation ? `Reliés à ${d.name}.` : `Déjà reliés à ${d.name}.`
  })
}
async function act(fn: () => Promise<string>) {
  undoable.value = 0
  await task.run(fn)
}
function undo() {
  const id = undoable.value
  return act(async () => {
    const { skipped } = await api<{ skipped: number }>('POST', `/operations/${id}/undo`)
    await refresh()
    return skipped ? `Annulé, sauf ${skipped} éléments modifiés depuis.` : 'Annulé.'
  })
}
function added(message: string) {
  adding.value = ''
  task.done.value = message
  undoable.value = 0
}
</script>

<template>
  <h1>Équipements</h1>
  <EventLine />
  <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
  <div v-if="task.done.value" class="message success" role="status">
    {{ task.done.value }}
    <button v-if="undoable" type="button" class="link" @click="undo">Annuler cette action</button>
  </div>

  <template v-if="can('editor')">
    <div v-if="adding === ''" class="wrap add">
      <button type="button" class="button small" @click="adding = 'one'">Ajouter</button>
      <button type="button" class="button small" @click="adding = 'series'">Ajouter une série</button>
      <RouterLink v-if="canLocally('editor')" class="button small as-link" to="/import">Importer un CSV</RouterLink>
    </div>
    <section v-else class="card">
      <h2>{{ adding === 'one' ? 'Nouvel équipement' : 'Nouvelle série' }}</h2>
      <DeviceForm v-if="adding === 'one'" @saved="(_, name) => added(`${name} créé.`)" @cancel="adding = ''" />
      <SeriesForm v-else @saved="(n) => added(`${n} équipements créés.`)" @cancel="adding = ''" />
    </section>
  </template>

  <div class="field"><input v-model="query" type="search" placeholder="Nom, numéro ou IP" aria-label="Rechercher" autocapitalize="none" autocomplete="off" spellcheck="false" /></div>
  <div class="columns filters">
    <select v-model="where" aria-label="Situation">
      <option v-for="w in situations" :key="w.key" :value="w.key">{{ w.label }}</option>
    </select>
    <select v-model="condition" aria-label="État">
      <option value="">Tous les états</option>
      <option v-for="s in states" :key="s" :value="s">{{ stateNames[s] }}</option>
    </select>
    <select v-model="type" aria-label="Type">
      <option value="">Tous les types</option>
      <option v-for="t in state?.types" :key="t.key" :value="t.key">{{ t.name }}</option>
    </select>
    <select v-model="role" aria-label="Rôle">
      <option :value="0">Tous les rôles</option>
      <option v-for="r in state?.roles" :key="r.id" :value="r.id">{{ r.name }}</option>
    </select>
    <select v-model="model" aria-label="Modèle">
      <option value="">Tous les modèles</option>
      <option v-for="m in models" :key="m">{{ m }}</option>
    </select>
    <button v-if="filtering" type="button" class="button small" aria-label="Réinitialiser les filtres et la recherche" @click="reset">Réinitialiser</button>
  </div>
  <p v-if="same.size && where !== 'same'" class="message warning">
    {{ same.size }} équipements placés ont la même icône et le même numéro qu'un autre : leur modèle est ajouté sur le plan pour les distinguer.
    <button type="button" class="link" @click="where = 'same'">Les voir</button>
  </p>

  <div class="head">
    <span class="soft">{{ list.length }} équipement{{ list.length > 1 ? 's' : '' }}</span>
    <button v-if="can('editor') && list.length" type="button" class="link" @click="selecting = !selecting">{{ selecting ? 'Fin de la sélection' : 'Sélectionner' }}</button>
  </div>
  <button v-if="selecting" type="button" class="button small" @click="chosen = new Set(list.map((d) => d.id))">Tout sélectionner ({{ list.length }})</button>

  <ul class="plain">
    <li v-for="d in list.slice(0, limit)" :key="d.id">
      <component :is="selecting ? 'label' : 'button'" :type="selecting ? undefined : 'button'" class="row" @click="selecting || (openId = d.id)">
        <input v-if="selecting" type="checkbox" :checked="chosen.has(d.id)" @change="toggle(d.id)" />
        <DeviceMark :device="d" />
        <span class="text"><strong>{{ d.name }}</strong><small>{{ [d.model, d.deployment?.ip || d.ip].filter(Boolean).join(' · ') }}</small></span>
        <small class="status"><BrandLogo class="brand" :vendor="d.vendor" />{{ status(d) }}</small>
      </component>
    </li>
  </ul>
  <button v-if="list.length > limit" type="button" class="button" @click="limit += 200">Afficher la suite</button>
  <p v-if="devices.length === 0" class="soft">L'inventaire est vide. Importe le CSV exporté du Google Sheet pour le remplir.</p>

  <div v-if="selecting && targets.length" class="selection card">
    <strong>{{ targets.length }} sélectionné{{ targets.length > 1 ? 's' : '' }}</strong>
    <div class="wrap">
      <button v-if="currentEvent" type="button" class="button small" @click="bulk('withdraw', 'Retirer du plan')">Retirer du plan</button>
      <button v-if="currentEvent" type="button" class="button small" @click="bulk('maintenance', 'Mettre en maintenance')">Maintenance</button>
      <button v-if="currentEvent" type="button" class="button small" @click="bulk('service', 'Fin de maintenance')">Fin de maintenance</button>
      <button v-if="currentEvent" type="button" class="button small" @click="linking = true">Relier à…</button>
      <button v-if="where === 'archived'" type="button" class="button small" @click="bulk('restore', 'Désarchiver')">Désarchiver</button>
      <button v-else type="button" class="button small" @click="bulk('archive', 'Archiver')">Archiver</button>
      <button type="button" class="button small danger" @click="bulk('delete', 'Supprimer')">Supprimer</button>
    </div>
    <div class="actions">
      <select v-model="newRole" aria-label="Nouveau rôle">
        <option :value="0">Aucun rôle</option>
        <option v-for="r in state?.roles" :key="r.id" :value="r.id">{{ r.name }}</option>
      </select>
      <button type="button" class="button small" @click="bulk('role', 'Changer le rôle')">Changer le rôle</button>
    </div>
  </div>

  <BottomSheet v-if="linking" :title="`Relier ${targets.length} équipement${targets.length > 1 ? 's' : ''} à…`" tall @close="linking = false">
    <NeighbourPicker :except="targets" @pick="linkTo" />
  </BottomSheet>
  <BottomSheet v-else-if="open" :title="open.name" @close="openId = null">
    <DeviceDetails :key="open.id" :device="open" @move="(d) => router.push({ path: '/', query: { device: d.id, move: '' } })" @replaced="(id) => (openId = id)" @open="(d) => (openId = d.id)" />
  </BottomSheet>
</template>

<style scoped>
.add {
  margin-bottom: 14px;
}
.filters {
  gap: 8px;
  margin-bottom: 12px;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 44px;
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-height: 56px;
  padding: 6px 2px;
  border: 0;
  border-bottom: 1px solid var(--border-soft);
  background: none;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.text {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.text small {
  display: block;
}
.brand {
  display: block;
  margin: 0 0 4px auto;
  font-size: 0.75rem;
}
.status {
  max-width: 30%;
  text-align: right;
}
.selection {
  position: sticky;
  bottom: calc(68px + env(safe-area-inset-bottom));
  display: grid;
  gap: 8px;
  margin-top: 12px;
  box-shadow: 0 2px 10px rgb(0 0 0 / 25%);
}
.as-link {
  display: inline-flex;
  align-items: center;
  text-decoration: none;
}
</style>
