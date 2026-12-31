<script lang="ts">
import { ref } from 'vue'

// Kept when leaving the page and coming back.
const by = ref<'plan' | 'kind'>('plan')
const planFilter = ref(0)
const kindFilter = ref('')
</script>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { api } from '../api'
import DeviceMark from '../components/DeviceMark.vue'
import EventLine from '../components/EventLine.vue'
import StateText from '../components/StateText.vue'
import { allKinds, byName, inUse, kindKey, matchesKind } from '../devices'
import { formatDate } from '../format'
import { can } from '../session'
import { alerts, change, currentEvent, devices, plans, refresh, state, statusOf, type Device } from '../state'
import { clockGap, count, duration, status, stateNames, type DeviceState } from '../status'
import { useTask } from '../useTask'

const live = computed(() => currentEvent.value?.mode === 'live')
/** The others are spares: nothing is expected from them. */
const used = computed(() => devices.value.filter(inUse))
const withState = computed(() => used.value.map((d) => ({ d, s: statusOf(d) })))
const counts = computed(() => count(withState.value.map((x) => x.s)))
const order: DeviceState[] = ['up', 'down', 'unreachable', 'pending', 'unknown', 'maintenance']
const tiles = computed(() => order.filter((s) => counts.value[s] > 0 || s === 'up' || s === 'down'))

const down = computed(() =>
  withState.value
    .filter((x) => x.s?.state === 'down')
    .sort((a, b) => (b.s?.since ?? '').localeCompare(a.s?.since ?? '') || byName(a.d, b.d))
    .map((x) => x.d),
)
/** What each outage makes unreachable. */
const behind = computed(() => {
  const byId = new Map(devices.value.map((d) => [d.id, d]))
  return new Map(alerts.value.map((o) => [o.device.id, o.behind.flatMap((id) => byId.get(id) ?? []).sort(byName)]))
})
/** On a plan, thus installed, but never seen, although what they are linked to is up. */
const silent = computed(() => withState.value.filter((x) => x.s?.overdue).map((x) => x.d))
/** Silent too, but what they are linked to is not there yet, or has just started. */
const waiting = computed(() => withState.value.filter((x) => x.d.deployment?.planId && x.s?.state === 'pending' && !x.s.overdue).length)
const silentShown = computed(() =>
  silent.value.filter((d) => (!planFilter.value || d.deployment?.planId === planFilter.value) && matchesKind(d, kindFilter.value)).sort(byName),
)
const silentKinds = computed(() => (state.value ? allKinds(state.value).filter((k) => silent.value.some((d) => matchesKind(d, k.key))) : []))
// A filter whose last device was solved must not hide the others.
watch([silent, plans], () => {
  if (planFilter.value && !silent.value.some((d) => d.deployment?.planId === planFilter.value)) planFilter.value = 0
  if (kindFilter.value && !silent.value.some((d) => matchesKind(d, kindFilter.value))) kindFilter.value = ''
})

interface Row {
  key: string
  name: string
  total: number
  spare: number
  up: number
  down: number
}
function row(key: string, name: string, list: Device[], spare = 0): Row {
  const c = count(list.map(statusOf))
  return { key, name, total: list.length, spare, up: c.up, down: c.down }
}
const rows = computed<Row[]>(() => {
  const s = state.value
  if (!s) return []
  const all = used.value.filter((d) => d.deployment?.planId)
  const spares = devices.value.filter((d) => !d.deployment?.planId && !d.archived)
  const list =
    by.value === 'plan'
      ? plans.value.map((p) => row(`p${p.id}`, p.name, all.filter((d) => d.deployment?.planId === p.id)))
      : allKinds(s).map((k) => row(k.key, k.name, all.filter((d) => kindKey(d) === k.key), spares.filter((d) => kindKey(d) === k.key).length))
  return list.filter((r) => r.total > 0)
})
const share = (n: number, total: number) => `${total ? Math.round((n / total) * 100) : 0}%`

// History
interface Outage {
  id: number
  deviceId: number
  name: string
  start: string
  end: string | null
  then: DeviceState | 'gone' | ''
}
const outages = ref<Outage[]>([])
const limit = ref(20)
const loading = useTask()
watch(
  () => [state.value?.eventId, down.value.map((d) => d.id).join()],
  () =>
    loading.run(async () => {
      const event = state.value?.eventId
      if (event) outages.value = await api<Outage[]>('GET', `/outages?event=${event}`)
    }),
  { immediate: true },
)
const past = computed(() => {
  const current = new Set(down.value.map((d) => d.id))
  return outages.value.filter((o) => o.end !== null || !current.has(o.deviceId))
})
function ending(o: Outage): string {
  if (!o.end) return 'fin inconnue'
  const length = duration(o.start, Date.parse(o.end))
  if (o.then === 'maintenance') return `mis en maintenance après ${length}`
  if (o.then === 'gone' || o.then === 'pending') return `retiré ou remplacé après ${length}`
  return `durée ${length}`
}

// Mode
const task = useTask()
const undoable = ref(0)
const checking = ref(false)
const notAnswering = computed(() => withState.value.filter((x) => x.d.deployment?.planId && x.s?.state !== 'up' && x.s?.state !== 'maintenance').map((x) => x.d).sort(byName))
function setMode(mode: 'setup' | 'live') {
  undoable.value = 0
  return task.run(async () => {
    const { operation } = await change('PUT', `/events/${currentEvent.value?.id}/mode`, { mode })
    checking.value = false
    undoable.value = operation
    return mode === 'live' ? 'Événement en exploitation.' : 'Retour en montage.'
  })
}
function undo() {
  const id = undoable.value
  undoable.value = 0
  return task.run(async () => {
    await api('POST', `/operations/${id}/undo`)
    await refresh()
    return 'Annulé.'
  })
}
const planName = (d: Device) => plans.value.find((p) => p.id === d.deployment?.planId)?.name ?? 'non placé'
/** On its plan, or in the list when it has none. */
const link = (d: Device) => (d.deployment?.planId ? { path: '/', query: { device: d.id } } : { path: '/equipements', query: { device: d.id } })
const sections = computed(() => (live.value ? ['down', 'past', 'progress'] : ['progress', 'silent', 'down', 'past']))
</script>

<template>
  <h1>Suivi</h1>
  <EventLine />
  <p v-if="!currentEvent">Aucun événement pour le moment.</p>
  <p v-else-if="!currentEvent.active" class="message warning">Seul l'événement actif est supervisé. L'historique de celui-ci reste consultable.</p>
  <template v-else>
    <p v-if="Math.abs(clockGap) > 60_000" class="message warning">
      L'heure de cet appareil et celle du serveur diffèrent de {{ Math.round(Math.abs(clockGap) / 60_000) }} min. Les durées suivent l'heure du serveur.
    </p>
    <section class="card mode" aria-label="Mode">
      <div>
        <strong>{{ live ? 'En exploitation' : 'En montage' }}</strong>
        <p class="soft">{{ live ? 'Tout équipement placé doit répondre.' : 'Un équipement jamais vu est en attente, pas en panne.' }}</p>
      </div>
      <button v-if="can('editor') && !checking" type="button" class="button small" :disabled="task.busy.value" @click="live ? setMode('setup') : (checking = true)">
        {{ live ? 'Revenir en montage' : 'Passer en exploitation' }}
      </button>
      <div v-if="checking && !live" class="check-list">
        <template v-if="notAnswering.length">
          <p><strong>{{ notAnswering.length }} équipement{{ notAnswering.length > 1 ? 's placés ne répondent' : ' placé ne répond' }} pas.</strong> En exploitation, ils seront affichés en panne.</p>
          <ul class="plain scroll">
            <li v-for="d in notAnswering" :key="d.id"><RouterLink class="item" :to="link(d)"><DeviceMark :device="d" /><span>{{ d.name }}<small>{{ planName(d) }}</small></span></RouterLink></li>
          </ul>
        </template>
        <p v-else>Tous les équipements placés répondent.</p>
        <div class="actions">
          <button type="button" class="button primary" :disabled="task.busy.value" @click="setMode('live')">Passer en exploitation</button>
          <button type="button" class="button" @click="checking = false">Annuler</button>
        </div>
      </div>
    </section>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div v-if="task.done.value" class="message success" role="status">
      {{ task.done.value }} <button v-if="undoable" type="button" class="link" @click="undo">Annuler</button>
    </div>

    <nav v-if="status" class="tiles" aria-label="Équipements par état">
      <RouterLink v-for="s in tiles" :key="s" :to="{ path: '/equipements', query: { state: s } }" class="tile" :class="s">
        <b>{{ counts[s] }}</b> {{ s === 'unreachable' && counts[s] > 1 ? 'injoignables' : stateNames[s] }}
      </RouterLink>
    </nav>
  </template>

  <template v-for="s in sections" :key="s">
    <section v-if="s === 'down' && currentEvent?.active && (live || down.length)" aria-labelledby="t-down">
      <h2 id="t-down">{{ live ? 'Pannes en cours' : 'Vus, puis perdus' }} ({{ down.length }})</h2>
      <ul v-if="down.length" class="plain card list">
        <li v-for="d in down" :key="d.id">
          <RouterLink class="item" :to="link(d)">
            <DeviceMark :device="d" /><span>{{ d.name }}<small>{{ planName(d) }}</small><StateText class="small" :device="d" /></span>
          </RouterLink>
          <details v-if="behind.get(d.id)?.length">
            <summary>{{ behind.get(d.id)?.length }} injoignable{{ (behind.get(d.id)?.length ?? 0) > 1 ? 's' : '' }} derrière</summary>
            <ul class="plain">
              <li v-for="b in behind.get(d.id)" :key="b.id"><RouterLink class="item" :to="link(b)"><DeviceMark :device="b" /><span>{{ b.name }}<small>{{ planName(b) }}</small></span></RouterLink></li>
            </ul>
          </details>
        </li>
      </ul>
      <p v-else class="card">Aucune panne en cours.</p>
    </section>

    <section v-else-if="s === 'silent' && currentEvent?.active && (silent.length || waiting)" aria-labelledby="t-silent">
      <h2 id="t-silent">À vérifier ({{ silentShown.length }})</h2>
      <p v-if="silent.length" class="soft">Placés sur un plan, mais toujours muets alors que leur amont répond, ou sans lien connu.</p>
      <p v-if="waiting" class="soft">{{ waiting }} autre{{ waiting > 1 ? 's' : '' }} équipement{{ waiting > 1 ? 's' : '' }} en attente : ce à quoi {{ waiting > 1 ? 'ils sont reliés' : 'il est relié' }} ne répond pas encore, ou vient de démarrer.</p>
      <div v-if="silent.length" class="columns filters">
        <select v-model="planFilter" aria-label="Plan">
          <option :value="0">Tous les plans</option>
          <option v-for="p in plans.filter((p) => silent.some((d) => d.deployment?.planId === p.id))" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
        <select v-model="kindFilter" aria-label="Type ou rôle">
          <option value="">Tous les rôles</option>
          <option v-for="k in silentKinds" :key="k.key" :value="k.key">{{ k.name }}</option>
        </select>
      </div>
      <ul v-if="silent.length" class="plain card list scroll">
        <li v-for="d in silentShown" :key="d.id">
          <RouterLink class="item" :to="link(d)"><DeviceMark :device="d" /><span>{{ d.name }}<small>{{ planName(d) }}</small></span></RouterLink>
        </li>
      </ul>
    </section>

    <section v-else-if="s === 'progress' && currentEvent?.active && rows.length" aria-labelledby="t-progress">
      <h2 id="t-progress">Avancement</h2>
      <div class="switch" role="group" aria-label="Regrouper">
        <button type="button" class="button small" :aria-pressed="by === 'plan'" @click="by = 'plan'">Par plan</button>
        <button type="button" class="button small" :aria-pressed="by === 'kind'" @click="by = 'kind'">Par rôle</button>
      </div>
      <ul class="plain card list">
        <li v-for="r in rows" :key="r.key" class="progress">
          <div class="names"><strong>{{ r.name }}</strong><span v-if="r.down" class="lost">{{ r.down }} en panne</span></div>
          <div class="bar" aria-hidden="true"><span class="up" :style="{ width: share(r.up, r.total) }"></span></div>
          <small>
            {{ r.total }} posé{{ r.total > 1 ? 's' : '' }} · {{ r.up }} en ligne<template v-if="r.spare"> · {{ r.spare }} en spare</template>
          </small>
        </li>
      </ul>
    </section>

    <section v-else-if="s === 'past' && past.length" aria-labelledby="t-past">
      <h2 id="t-past">Pannes passées</h2>
      <ul class="plain card list">
        <li v-for="o in past.slice(0, limit)" :key="o.id" class="past">
          {{ o.name }}<small>{{ formatDate(o.start) }}, {{ ending(o) }}</small>
        </li>
      </ul>
      <button v-if="past.length > limit" type="button" class="button" @click="limit += 50">Afficher la suite</button>
    </section>
  </template>
  <p v-if="loading.error.value" class="message error" role="alert">{{ loading.error.value }}</p>
</template>

<style scoped>
section {
  margin-bottom: 18px;
}
.mode {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.mode > div:first-child {
  flex: 1 1 200px;
}
.mode p {
  margin: 0;
}
.check-list {
  flex: 1 1 100%;
  display: grid;
  gap: 10px;
}
.tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(100px, 1fr));
  gap: 8px;
  margin-bottom: 18px;
}
.tile {
  min-height: 60px;
  padding: 6px 10px;
  border: 1px solid var(--border-soft);
  border-left: 5px solid var(--idle);
  border-radius: 8px;
  background: var(--surface);
  color: var(--text);
  font-size: 0.875rem;
  text-decoration: none;
}
.tile b {
  display: block;
  font-size: 1.375rem;
  line-height: 1.2;
}
.tile.up {
  border-left-color: var(--up);
}
.tile.down {
  border-left-color: var(--down);
}
.tile.unreachable {
  border-left-color: var(--cut);
}
summary {
  min-height: 44px;
  padding: 10px 2px;
  color: var(--cut);
  font-weight: 600;
  cursor: pointer;
}
details .item {
  padding-left: 14px;
}
.tile.pending {
  border-left-style: dashed;
}
.list {
  padding: 0 12px;
}
.list > li + li {
  border-top: 1px solid var(--border-soft);
}
.scroll {
  max-height: 46vh;
  overflow-y: auto;
}
.item {
  display: flex;
  align-items: center;
  gap: 14px;
  min-height: 56px;
  padding: 8px 2px;
  color: var(--text);
  text-decoration: none;
  overflow-wrap: anywhere;
}
.item small,
.item .small,
.past small {
  display: block;
}
.small {
  font-size: 0.875rem;
}
.filters {
  gap: 8px;
  margin: 8px 0;
}
.switch {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}
.switch [aria-pressed='true'] {
  border-color: var(--accent);
  color: var(--accent);
}
.progress,
.past {
  padding: 10px 0;
}
.names {
  display: flex;
  justify-content: space-between;
  gap: 10px;
}
.lost {
  color: var(--down);
  font-weight: 600;
}
.bar {
  position: relative;
  height: 10px;
  margin: 6px 0;
  overflow: hidden;
  border: 1px solid var(--border);
  border-radius: 5px;
  background: var(--bg);
}
.bar span {
  position: absolute;
  inset: 0 auto 0 0;
}
.bar .up {
  background: var(--up);
}
h2 + .soft {
  margin: 0;
}
</style>
