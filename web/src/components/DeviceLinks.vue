<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api } from '../api'
import { byName } from '../devices'
import { neighbours, portText, type LinkIntent, type Neighbour } from '../links'
import { can } from '../session'
import { change, devices, refresh, state, type Device } from '../state'
import { useTask } from '../useTask'
import DeviceMark from './DeviceMark.vue'
import NeighbourPicker from './NeighbourPicker.vue'
import { formatRate, levelOf, loadOf, percent, rateOf } from '../traffic'
import { now, status } from '../status'
import { speedText } from '../snmp'
import StateText from './StateText.vue'
import TrafficHistory from './TrafficHistory.vue'

/** What a device is linked to. */
const props = defineProps<{ device: Device; /** The other device can be touched on the plan. */ onMap?: boolean; intent?: LinkIntent; /** It no longer answers by SNMP. */ snmpLost?: boolean }>()
const emit = defineEmits<{ open: [device: Device]; choose: [] }>()

const list = computed(() =>
  neighbours(state.value?.links ?? [], props.device.id)
    .flatMap((n) => {
      const device = devices.value.find((d) => d.id === n.id)
      return device ? [{ ...n, device }] : []
    })
    .sort((a, b) => a.port.localeCompare(b.port, 'fr', { numeric: true }) || byName(a.device, b.device)),
)

// Traffic
/** Link whose history is open. */
const opened = ref(0)
const measured = computed(() => status.value?.traffic !== undefined)
function traffic(n: Neighbour) {
  const r = rateOf(status.value, n.link.id, now.value)
  if (!r) return null
  const near = n.link.a.deviceId === props.device.id
  const load = loadOf(r)
  return { sent: formatRate(near ? r.ab : r.ba), received: formatRate(near ? r.ba : r.ab), level: levelOf(load), by: props.snmpLost && r.by && r.by !== props.device.id ? devices.value.find((d) => d.id === r.by)?.name : undefined, text: load === null ? '' : `${percent(load)} de ${speedText(r.speed)}` }
}

const mode = ref<'' | 'pick' | 'ports'>('')
const other = ref<Device | null>(null)
/** The link being changed, null for a new one. */
const editing = ref<Neighbour | null>(null)
const ports = ref({ near: '', far: '' })
const task = useTask()
const undoable = ref(0)

function choose() {
  task.done.value = task.error.value = ''
  if (props.onMap) emit('choose')
  else mode.value = 'pick'
}
// Several devices can be touched faster than they are stored.
let queue: Promise<unknown> = Promise.resolve()
watch(
  () => props.intent,
  (i) => {
    if (!i) return
    if ('search' in i) return (mode.value = 'pick')
    // Touched on the plan: linked at once, the ports can be added later.
    const links = [{ a: { deviceId: props.device.id, port: '' }, b: { deviceId: i.to.id, port: '' } }]
    queue = queue.then(() => run(() => change('POST', '/links', { links }), `Relié à ${i.to.name}.`))
  },
  { immediate: true },
)
function start(d: Device) {
  other.value = d
  editing.value = null
  ports.value = { near: '', far: '' }
  mode.value = 'ports'
}
function edit(n: Neighbour & { device: Device }) {
  other.value = n.device
  editing.value = n
  ports.value = { near: n.port, far: n.far }
  task.error.value = task.done.value = ''
  mode.value = 'ports'
}
async function run(action: () => Promise<{ operation: number }>, message: string) {
  undoable.value = 0
  const ok = await task.run(async () => {
    undoable.value = (await action()).operation
    return message
  })
  if (ok) mode.value = ''
}
function save() {
  const o = other.value
  if (!o) return
  const cable = { a: { deviceId: props.device.id, port: ports.value.near }, b: { deviceId: o.id, port: ports.value.far } }
  const e = editing.value
  return e ? run(() => change('PATCH', `/links/${e.link.id}`, cable), 'Ports enregistrés.') : run(() => change('POST', '/links', { links: [cable] }), `Relié à ${o.name}.`)
}
function remove(n: Neighbour & { device: Device }) {
  return run(() => change('DELETE', `/links/${n.link.id}`), `Lien avec ${n.device.name} supprimé.${n.link.origin === 'lldp' ? ' LLDP ne le recréera pas.' : ''}`)
}
/** The server has one cable: elsewhere, it is not proposed any more. */
const rootKnown = computed(() => devices.value.some((d) => d.deployment?.root))
function undo() {
  const id = undoable.value
  undoable.value = 0
  return task.run(async () => {
    await api('POST', `/operations/${id}/undo`)
    await refresh()
    return 'Annulé.'
  })
}
function setRoot(root: boolean) {
  return run(() => change('PUT', `/devices/${props.device.id}/root`, { root }), root ? 'Raccordé au serveur.' : "N'est plus raccordé au serveur.")
}
</script>

<template>
  <section class="links" aria-label="Voisins">
    <h3>Voisins <span class="soft">{{ list.length }}</span></h3>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div v-if="task.done.value" class="message success" role="status">
      {{ task.done.value }} <button v-if="undoable" type="button" class="link" @click="undo">Annuler</button>
    </div>

    <template v-if="mode === 'pick'">
      <NeighbourPicker :except="[device.id]" @pick="start" />
      <button type="button" class="button" @click="mode = ''">Annuler</button>
    </template>

    <form v-else-if="mode === 'ports' && other" @submit.prevent="save">
      <p>Lien avec <strong>{{ other.name }}</strong></p>
      <div class="columns">
        <div class="field"><label for="port-near">Port local</label><input id="port-near" v-model="ports.near" placeholder="facultatif" maxlength="40" autocapitalize="none" autocomplete="off" spellcheck="false" /></div>
        <div class="field"><label for="port-far">Port distant</label><input id="port-far" v-model="ports.far" placeholder="facultatif" maxlength="40" autocapitalize="none" autocomplete="off" spellcheck="false" /></div>
      </div>
      <div class="wrap">
        <button class="button primary" :disabled="task.busy.value">{{ editing ? 'Enregistrer' : 'Relier' }}</button>
        <button type="button" class="button" @click="mode = ''">Annuler</button>
      </div>
    </form>

    <template v-else>
      <ul class="plain">
        <li v-for="n in list" :key="n.link.id">
          <div class="row">
          <button type="button" class="link item" @click="emit('open', n.device)">
            <DeviceMark :device="n.device" />
            <span>{{ n.device.name }}<small v-if="n.port || n.far">{{ portText(n) }} → {{ portText({ port: n.far }) }}</small><span v-if="n.link.origin === 'lldp'" class="lldp" title="Lien trouvé par LLDP"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="2.5" /><path d="M7.5 16.5a6.4 6.4 0 0 1 0-9M16.5 7.5a6.4 6.4 0 0 1 0 9M4.5 19.5a10.6 10.6 0 0 1 0-15M19.5 4.5a10.6 10.6 0 0 1 0 15" /></svg>LLDP</span><StateText class="words" :device="n.device" /></span>
          </button>
          <template v-if="can('editor')">
            <button type="button" class="edit" :aria-label="`Modifier le lien avec ${n.device.name}`" @click="edit(n)">
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 20h4L19 9l-4-4L4 16zM13.5 6.5l4 4" /></svg>
            </button>
            <button type="button" class="edit remove" :aria-label="`Supprimer le lien avec ${n.device.name}`" :disabled="task.busy.value" @click="remove(n)">
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5" /></svg>
            </button>
          </template>
          </div>
          <template v-if="measured">
            <button type="button" class="link rate" :aria-expanded="opened === n.link.id" @click="opened = opened === n.link.id ? 0 : n.link.id">
              <template v-for="(t, i) in [traffic(n)]" :key="i">
                <span v-if="t"><span aria-label="envoyé">↑</span> {{ t.sent }} <span aria-label="reçu">↓</span> {{ t.received }}<small v-if="t.text" :class="{ full: t.level === 'high' }"><i class="sample" :class="t.level" aria-hidden="true"></i> {{ t.text }}{{ t.level === 'high' ? ', presque saturé' : t.level === 'mid' ? ', chargé' : '' }}</small><small v-if="t.by">mesuré par {{ t.by }}, à l'autre bout</small></span>
                <span v-else class="soft">Trafic non mesuré</span>
              </template>
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 19V5M4 19h16M7 15l4-5 3 3 5-6" /></svg>
            </button>
            <TrafficHistory v-if="opened === n.link.id" :neighbour="n" :device-id="device.id" />
          </template>
        </li>
      </ul>
      <p v-if="list.length === 0" class="soft">Aucun lien connu.</p>
      <button v-if="can('editor')" type="button" class="button small" @click="choose">Relier à…</button>
      <label v-if="can('administrator') && (device.deployment?.root || !rootKnown)" class="check root">
        <input type="checkbox" :checked="device.deployment?.root" :disabled="task.busy.value" @change="setRoot(($event.target as HTMLInputElement).checked)" />
        <span>Le serveur est raccordé ici<small>{{ device.deployment?.root ? 'Décoche pour le raccorder à un autre équipement.' : 'Point de départ du calcul des injoignables.' }}</small></span>
      </label>
      <p v-else-if="device.deployment?.root" class="soft">Le serveur est raccordé ici.</p>
    </template>
  </section>
</template>

<style scoped>
/* Found by LLDP, and never touched by anyone. */
.lldp {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--text-soft);
  font-size: 12px;
  font-weight: 600;
}
.lldp svg {
  width: 18px;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
}
.links {
  margin: 0 0 14px;
  padding-top: 8px;
  border-top: 1px solid var(--border-soft);
}
h3 {
  margin: 0 0 4px;
  font-size: 1rem;
}
.row {
  display: flex;
  align-items: center;
}
.item {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  min-height: 48px;
  color: var(--text);
  font-weight: 400;
  overflow-wrap: anywhere;
}
small,
.words {
  display: block;
  font-size: 0.875rem;
}
.edit {
  flex: none;
  width: 44px;
  height: 44px;
  padding: 11px;
  border: 0;
  background: none;
  color: var(--accent);
  cursor: pointer;
}
.rate {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  min-height: 44px;
  padding: 0 11px 0 0;
  color: var(--text);
  font-weight: 400;
}
.rate svg {
  flex: none;
  width: 22px;
  fill: none;
  stroke: var(--accent);
  stroke-width: 2;
}
.full {
  color: var(--text);
  font-weight: 700;
}
.remove {
  color: var(--danger);
}
.edit svg {
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linejoin: round;
}
.root {
  margin: 8px 0 0;
}
</style>
