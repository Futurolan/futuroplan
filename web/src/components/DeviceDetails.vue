<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { api } from '../api'
import { confirm } from '../confirm'
import { byName, inUse, isOutside, kindName, placeOf, search } from '../devices'
import { formatDate } from '../format'
import { neighbours, type LinkIntent } from '../links'
import type { Operation } from '../operations'
import { shown, unsaved } from '../placement'
import { can, canLocally } from '../session'
import type { SNMP } from '../snmp'
import { currentEvent, change, devices, plans, state, statusOf, versionOf, type Device, type Rules } from '../state'
import { stateNames, type DeviceState } from '../status'
import { useTask } from '../useTask'
import BrandLogo from './BrandLogo.vue'
import CommunityForm from './CommunityForm.vue'
import DeviceForm from './DeviceForm.vue'
import DeviceLinks from './DeviceLinks.vue'
import DeviceMark from './DeviceMark.vue'
import RulesFields from './RulesFields.vue'
import SnmpCard from './SnmpCard.vue'
import StateText from './StateText.vue'

const props = defineProps<{ device: Device; /** Already on the plan: no link to it. */ onMap?: boolean; intent?: LinkIntent }>()
const emit = defineEmits<{ move: [device: Device]; replaced: [id: number]; open: [device: Device]; link: [] }>()

const mode = ref<'view' | 'edit' | 'replace' | 'history' | 'rules'>('view')
const device = computed(() => shown(props.device))
const plan = computed(() => plans.value.find((p) => p.id === device.value.deployment?.planId))
const outside = computed(() => {
  const v = versionOf(plan.value)
  const p = placeOf(device.value)
  return v !== undefined && p !== null && isOutside(p, v)
})
const task = useTask()

async function remove() {
  const ok = await confirm({ title: `Retirer ${props.device.name} du plan ?`, text: 'Il redevient un spare : il n’est plus supervisé. Ses liens sont gardés.', yes: 'Retirer du plan' })
  if (!ok) return
  await task.run(async () => {
    await change('PUT', `/devices/${props.device.id}/place`, { eventId: currentEvent.value?.id, from: placeOf(props.device), to: null })
    return 'Retiré du plan.'
  })
}

// Monitoring
interface Details {
  checkedAt: string | null
  latency: number | null
  snmp?: SNMP
  changes: { at: string; state: DeviceState | 'gone' }[]
}
const monitoring = ref<Details | null>(null)
const status = computed(() => statusOf(device.value))
async function readMonitoring() {
  if (!status.value) return
  try {
    monitoring.value = await api<Details>('GET', `/devices/${props.device.id}/monitoring?event=${state.value?.eventId ?? 0}`)
  } catch {
    // The page already tells when the server is lost.
  }
}
watch(() => [status.value?.state, status.value?.since], readMonitoring, { immediate: true })
const timer = setInterval(readMonitoring, 5_000)
onBeforeUnmount(() => clearInterval(timer))
const seconds = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 1 })
const lastCheck = computed(() => {
  const m = monitoring.value
  if (!m?.checkedAt) return ''
  return m.latency === null ? 'pas de réponse au dernier ping' : `réponse au dernier ping en ${seconds.format(m.latency)} ms`
})
const changeNames: Record<string, string> = { ...stateNames, gone: 'retiré du plan' }

function setAside(aside: boolean) {
  return task.run(async () => {
    await change('POST', '/devices/bulk', { action: aside ? 'maintenance' : 'service', ids: [props.device.id] })
  })
}

const rules = ref<Rules>({ interval: 0, failures: 0, successes: 0 })
function openRules() {
  rules.value = { ...props.device.rules }
  task.error.value = ''
  mode.value = 'rules'
}
async function saveRules() {
  const ok = await task.run(async () => {
    await change('PUT', `/devices/${props.device.id}/rules`, rules.value)
    return 'Réglages enregistrés.'
  })
  if (ok) mode.value = 'view'
}
const ownRules = computed(() => props.device.ownCommunity || Object.values(props.device.rules).some((v) => v !== 0))

const history = ref<Operation[]>([])
/** What people did and what happened, together. */
const story = computed(() =>
  [
    ...history.value.map((o) => ({ key: `o${o.id}`, at: o.at, label: o.label, who: `, ${o.username}${o.undone ? ' · annulé' : ''}`, state: '' })),
    ...(monitoring.value?.changes ?? []).map((c, i) => ({ key: `s${i}`, at: c.at, label: changeNames[c.state] ?? c.state, who: '', state: c.state })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at)),
)
async function openHistory() {
  mode.value = 'history'
  await task.run(async () => {
    history.value = await api<Operation[]>('GET', `/devices/${props.device.id}/history`)
  })
}

// Replacement
const query = ref('')
const chosen = ref<Device | null>(null)
const ip = ref('')
const archive = ref(false)
const candidates = computed(() =>
  search(devices.value.filter((d) => !d.archived && d.id !== props.device.id && !placeOf(shown(d))), query.value)
    // The same model first: it is the usual replacement.
    .sort((a, b) => Number(b.model === props.device.model) - Number(a.model === props.device.model) || byName(a, b)),
)
const knownIp = computed(() => chosen.value?.ip || chosen.value?.deployment?.ip || '')
const linked = computed(() => neighbours(state.value?.links ?? [], props.device.id).length > 0)
function openReplace() {
  mode.value = 'replace'
  chosen.value = null
  query.value = ip.value = ''
  archive.value = false
  task.error.value = ''
}
async function replace() {
  const next = chosen.value
  if (!next) return
  const ok = await task.run(async () => {
    await change('POST', `/devices/${props.device.id}/replace`, {
      deviceId: next.id,
      archive: archive.value,
      ip: ip.value,
    })
    return `Remplacé par ${next.name}.`
  })
  if (!ok) return
  mode.value = 'view'
  emit('replaced', next.id)
}
</script>

<template>
  <DeviceForm v-if="mode === 'edit'" :device="props.device" @saved="mode = 'view'" @cancel="mode = 'view'" />

  <template v-else-if="mode === 'history'">
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <ul class="plain">
      <li v-for="o in story" :key="o.key" class="line" :class="o.state">
        {{ o.label }}<small>{{ formatDate(o.at) }}{{ o.who }}</small>
      </li>
    </ul>
    <button type="button" class="button" @click="mode = 'view'">Retour</button>
  </template>

  <template v-else-if="mode === 'rules' && state">
  <form @submit.prevent="saveRules">
    <p class="soft">Laisse un champ vide pour garder la valeur par défaut.</p>
    <RulesFields v-model="rules" :defaults="state.rules" />
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div class="actions">
      <button class="button primary" :disabled="task.busy.value">Enregistrer</button>
      <button type="button" class="button" @click="mode = 'view'">Annuler</button>
    </div>
  </form>
  <CommunityForm v-if="canLocally('editor')" :device="props.device" />
  </template>

  <form v-else-if="mode === 'replace'" @submit.prevent="replace">
    <template v-if="!chosen">
      <div class="field">
        <input v-model="query" type="search" placeholder="Numéro ou nom du nouvel équipement" aria-label="Chercher le nouvel équipement" autocapitalize="none" autocomplete="off" />
      </div>
      <ul class="plain">
        <li v-for="d in candidates.slice(0, 30)" :key="d.id">
          <button type="button" class="link candidate" @click="chosen = d"><DeviceMark :device="d" />{{ d.name }}</button>
        </li>
      </ul>
      <p v-if="candidates.length === 0">Aucun équipement libre ne correspond.</p>
    </template>
    <template v-else>
      <p><strong>{{ chosen.name }}</strong> prend la place de {{ props.device.name }} et garde sa propre adresse<template v-if="knownIp"> : {{ knownIp }}</template>.</p>
      <div v-if="!knownIp" class="field">
        <label for="new-ip">Adresse IP de {{ chosen.name }}</label>
        <input id="new-ip" v-model="ip" autocomplete="off" required />
      </div>
      <p v-if="linked" class="soft">Ses liens passent au nouveau.<template v-if="chosen.model !== props.device.model"> Le modèle diffère : vérifie les ports ensuite.</template></p>
      <label v-if="currentEvent?.active" class="check"><input v-model="archive" type="checkbox" /> {{ props.device.name }} est hors service : l'archiver</label>
    </template>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div class="actions">
      <button v-if="chosen" class="button primary" :disabled="task.busy.value">Remplacer</button>
      <button type="button" class="button" @click="mode = 'view'">Annuler</button>
    </div>
  </form>

  <template v-else>
    <p class="kind"><DeviceMark :device="device" /> <span v-if="state">{{ kindName(device, state) }}</span><BrandLogo class="brand" :vendor="device.vendor" decorative /></p>
    <p v-if="status" class="status">
      <StateText :device="device" full />
      <small v-if="status.state === 'maintenance' && device.deployment?.maintenanceBy">par {{ device.deployment.maintenanceBy }}</small>
      <small v-if="lastCheck">{{ lastCheck }}</small>
    </p>
    <p v-if="unsaved[device.id]" class="message warning">Position non enregistrée sur le serveur.</p>
    <p v-else-if="outside" class="message warning">Cet équipement est hors du plan actuel : à replacer.</p>
    <p v-if="device.archived" class="message warning">Archivé.</p>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <p v-if="task.done.value" class="message success" role="status">{{ task.done.value }}</p>
    <dl>
      <dt>Modèle</dt>
      <dd>{{ [device.vendor, device.model].filter(Boolean).join(' ') || 'inconnu' }}</dd>
      <dt>Adresse IP</dt>
      <dd>
        {{ (device.deployment ? device.deployment.ip : device.ip) || 'inconnue' }}
        <small v-if="device.deployment?.planId && device.ip && device.ip !== device.deployment.ip">(habituelle : {{ device.ip }})</small>
      </dd>
      <template v-if="device.mac"><dt>Adresse MAC</dt><dd>{{ device.mac }}</dd></template>
      <dt>Position</dt>
      <dd v-if="plan">
        {{ plan.name }}
        <small v-if="device.deployment?.placedAt">par {{ device.deployment.placedBy }}, {{ formatDate(device.deployment.placedAt) }}</small>
      </dd>
      <dd v-else>non placé</dd>
    </dl>
    <DeviceLinks v-if="currentEvent && (device.deployment || !device.archived)" :device="device" :on-map="onMap" :intent="intent" :snmp-lost="Boolean(monitoring?.snmp?.error)" @open="(d) => emit('open', d)" @choose="emit('link')" />
    <SnmpCard v-if="monitoring?.snmp && status" :snmp="monitoring.snmp" :device="device" />
    <div class="wrap">
      <RouterLink v-if="plan && !onMap" class="button as-link" :to="{ path: '/', query: { device: device.id } }">Voir sur le plan</RouterLink>
      <template v-if="can('editor')">
        <button v-if="currentEvent && plans.length && !device.archived" type="button" class="button" @click="emit('move', props.device)">{{ plan ? 'Déplacer' : 'Placer' }}</button>
        <button v-if="inUse(props.device)" type="button" class="button" @click="openReplace">Remplacer</button>
        <button v-if="inUse(props.device)" type="button" class="button" :disabled="task.busy.value" @click="setAside(!device.deployment?.maintenanceAt)">
          {{ device.deployment?.maintenanceAt ? 'Fin de maintenance' : 'Maintenance' }}
        </button>
        <button type="button" class="button" @click="mode = 'edit'">Modifier</button>
        <button type="button" class="button" @click="openRules">Supervision{{ ownRules ? ' (spécifique)' : '' }}</button>
        <button v-if="plan && !unsaved[device.id]" type="button" class="button" :disabled="task.busy.value" @click="remove">Retirer du plan</button>
      </template>
      <button type="button" class="button" @click="openHistory">Historique</button>
    </div>
  </template>
</template>

<style scoped>
.kind {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 8px 0;
}
.brand {
  margin-left: auto;
}
.status {
  margin: 0 0 10px;
}
.status small {
  display: block;
}
.line.down {
  border-left: 4px solid var(--down);
  padding-left: 8px;
}
.line.up {
  border-left: 4px solid var(--up);
  padding-left: 8px;
}
.line.down,
.line.up {
  margin-top: 4px;
}
.line::first-letter {
  text-transform: uppercase;
}
dl {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 4px 14px;
  margin: 0 0 12px;
}
dt {
  color: var(--text-soft);
}
dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.line {
  padding: 8px 0;
  border-bottom: 1px solid var(--border-soft);
}
.line small {
  display: block;
}
.line:last-child {
  margin-bottom: 12px;
}
.candidate {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  color: var(--text);
  font-weight: 400;
}
.as-link {
  color: var(--text);
  text-decoration: none;
}
</style>
