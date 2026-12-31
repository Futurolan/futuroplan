<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { api } from '../api'
import PlanMap from '../components/PlanMap.vue'
import { ambiguous, iconOf, shortLabel } from '../devices'
import { newOutages, outageKey, rotation, type Screen } from '../displays'
import { formatDate } from '../format'
import { drawLinks } from '../links'
import type { Marker } from '../markers'
import { errorMessage, session } from '../session'
import { alerts, clock, currentEvent, devices, freshAt, online, outageText, plans, startScreen, state, stateError, statusOf, versionOf, type Device, type Outage } from '../state'
import { count, duration, now, problem, status } from '../status'
import { dark, theme } from '../theme'
import { loadOf, rateOf } from '../traffic'

/** The whole page of a screen on a wall. Nobody touches it. */
const screen = ref<Screen | null>(null)
const failure = ref('')
let loaded = ''

async function read() {
  try {
    const answer = await api<Screen>('GET', '/tv')
    // The server was updated: nobody will reload this page.
    if (loaded && answer.version !== loaded) return location.reload()
    loaded = answer.version
    screen.value = answer
    session.value = { user: null, setupRequired: false, timezone: answer.timezone, notices: null, mirror: null, onlineUrl: '' }
    failure.value = ''
    if (!answer.display) return
    theme.value = answer.display.settings.theme
    startScreen()
  } catch (e) {
    failure.value = errorMessage(e)
  }
}
const settings = computed(() => screen.value?.display?.settings)
// Settings changed, or the screen was revoked.
watch(() => [state.value?.revision, stateError.value], read)
let asked = 0
const timers = [
  setInterval(() => {
    if (!settings.value || ++asked % 10 === 0) void read()
  }, 3_000),
  setInterval(turn, 1_000),
]

// Sizes follow the screen, whatever its resolution.
const magnify = ref(1)
const measure = () => (magnify.value = Math.max(1, Math.min(innerHeight / 720, innerWidth / 1280) * 1.15))
onMounted(() => {
  void read()
  measure()
  addEventListener('resize', measure)
})
onUnmounted(() => {
  timers.forEach(clearInterval)
  removeEventListener('resize', measure)
})
const still = computed(() => ({ magnify: magnify.value, separate: settings.value?.separate ?? false }))

// Rotation
const shown = computed(() => rotation(plans.value, settings.value?.plans ?? []))
const planId = ref(0)
const plan = computed(() => shown.value.find((p) => p.id === planId.value) ?? shown.value[0])
const version = computed(() => versionOf(plan.value))
let since = performance.now()
/** Outages whose plan is still to be shown. */
const waiting = ref<Outage[]>([])
const focus = ref<Device | null>(null)
/** An outage stays on screen long enough to be read. */
const least = 20

function turn(): unknown {
  // The tiles of another plan could not be read.
  if (!online.value) return (since = performance.now())
  const list = shown.value
  const spent = (performance.now() - since) / 1000
  const seconds = settings.value?.seconds ?? 20
  if (list.length === 0 || spent < (focus.value ? Math.max(least, seconds) : seconds)) return
  since = performance.now()
  if (next()) return
  focus.value = null
  const i = list.findIndex((p) => p.id === plan.value?.id)
  planId.value = list[(i + 1) % list.length]?.id ?? 0
}
/** Goes to the next outage, if there is one. */
function next(): boolean {
  while (waiting.value.length) {
    const o = waiting.value.shift()
    const at = o?.device.deployment?.planId
    // Solved meanwhile, or on a plan that this screen does not show.
    if (!o || !alerts.value.some((a) => a.device.id === o.device.id) || !shown.value.some((p) => p.id === at)) continue
    planId.value = at ?? 0
    focus.value = o.device
    since = performance.now()
    return true
  }
  return false
}

const live = computed(() => currentEvent.value?.mode === 'live')
let known: Set<string> | null = null
watch(
  () => [alerts.value, status.value?.eventId, status.value?.ready, live.value] as const,
  ([list, event, ready]) => {
    if (!event || !ready || !state.value) return
    const fresh = known ? newOutages(known, list) : []
    known = new Set(list.map(outageKey))
    if (focus.value && !list.some((o) => o.device.id === focus.value?.id)) focus.value = null
    if (!live.value || fresh.length === 0) return
    waiting.value.push(...fresh)
    if (!focus.value) next()
  },
)

// What is on the plan
const counts = computed(() => count(devices.value.map(statusOf)))
const markers = computed<Marker[]>(() => {
  const s = state.value
  if (!s) return []
  const same = ambiguous(s)
  return devices.value
    .filter((d) => d.deployment?.planId === plan.value?.id)
    .map((d) => {
      const icon = iconOf(d, s)
      return {
        id: d.id,
        x: d.deployment?.x ?? 0,
        y: d.deployment?.y ?? 0,
        icon,
        label: shortLabel(d.name),
        name: d.name,
        detail: same.has(d.id) ? d.model : '',
        large: icon === 'core' || icon === 'distribution',
        unsaved: false,
        state: statusOf(d)?.state ?? null,
      }
    })
})
const lines = computed(
  () =>
    drawLinks({
      devices: devices.value,
      links: state.value?.links ?? [],
      plans: plans.value,
      planId: plan.value?.id ?? 0,
      selected: focus.value?.id ?? null,
      all: true,
      silent: (d) => ['down', 'unreachable'].includes(statusOf(d)?.state ?? ''),
      load: (l) => loadOf(rateOf(status.value, l.id, now.value)),
    }).lines,
)
const planName = (d: Device) => plans.value.find((p) => p.id === d.deployment?.planId)?.name
const code = computed(() => screen.value?.code.replace(/(...)/, '$1 ') ?? '')
const host = location.host

function fullscreen() {
  if (document.fullscreenElement) void document.exitFullscreen()
  // Missing on some screens: they have their own way.
  else void document.documentElement.requestFullscreen?.().catch(() => undefined)
}
</script>

<template>
  <div class="tv" :class="{ stale: !online }" @click="fullscreen">
    <div v-if="!screen" class="center">
      <p class="big">{{ failure || 'Connexion…' }}</p>
    </div>

    <div v-else-if="!screen.display" class="center">
      <h1>Associer cette TV</h1>
      <p class="code" role="status">{{ code }}</p>
      <p class="big">Sur ton téléphone, ouvre FuturoPLAN ({{ host }}<template v-if="screen.linked">, ou l'instance en ligne</template>), puis Menu, « TV d'affichage », « Associer une TV ».</p>
      <p v-if="failure" class="message error big">{{ failure }}</p>
    </div>

    <template v-else>
      <header>
        <div class="titles">
          <h1>{{ plan?.name ?? currentEvent?.name }}</h1>
          <p>{{ currentEvent?.name }}<template v-if="shown.length > 1"> · <span v-for="p in shown" :key="p.id" class="dot" :class="{ on: p.id === plan?.id }"></span></template></p>
        </div>
        <ul v-if="status" class="counts">
          <li class="up"><b>{{ counts.up }}</b><span>en ligne</span></li>
          <li v-if="counts.down" class="down"><b>✕ {{ counts.down }}</b><span>en panne</span></li>
          <li v-if="counts.unreachable" class="unreachable"><b>− {{ counts.unreachable }}</b><span>injoignable{{ counts.unreachable > 1 ? 's' : '' }}</span></li>
          <li v-if="counts.pending"><b>{{ counts.pending }}</b><span>en attente</span></li>
        </ul>
        <time>{{ clock(new Date(now).toISOString()) }}</time>
      </header>

      <main>
        <PlanMap
          v-if="plan && version"
          :key="`${plan.id}-${version.kind}`"
          :plan-id="plan.id"
          :version="version"
          :render="dark ? 'dark' : 'light'"
          :crop="plan.crop"
          :markers="markers"
          :selected="focus?.id ?? null"
          :picking="false"
          fitted
          :moving="null"
          :shortcut="false"
          :frame="null"
          :lines="lines"
          :references="[]"
          :still="still"
        />
        <p v-else class="big center">{{ state ? "L'événement actif n'a pas encore de plan." : 'Chargement…' }}</p>
      </main>

      <!-- Kept without the server, under its message: the plan must not change its size. -->
      <div v-if="online && problem" class="alert" role="alert"><strong>{{ problem }}</strong></div>
      <div v-else-if="live && alerts.length" class="alert" role="alert">
        <p v-for="o in alerts.slice(0, 3)" :key="o.device.id">
          <strong>✕ {{ outageText(o) }}</strong>
          <span> depuis {{ duration(o.since, now) }}<template v-if="planName(o.device)"> · {{ planName(o.device) }}</template><template v-if="o.device.deployment?.ip"> · {{ o.device.deployment.ip }}</template></span>
        </p>
        <p v-if="alerts.length > 3"><strong>et {{ alerts.length - 3 }} autre{{ alerts.length > 4 ? 's' : '' }} panne{{ alerts.length > 4 ? 's' : '' }}</strong></p>
      </div>
      <p v-if="online && status && !status.storing" class="alert minor">L'historique ne s'enregistre plus : vérifier le disque du serveur.</p>

      <div v-if="!online" class="lost" role="alert">
        <p class="title">Connexion perdue</p>
        <p class="big">Les états affichés datent du {{ formatDate(freshAt) }}. Nouvel essai en cours…</p>
      </div>
    </template>
  </div>
</template>

<style scoped>
/* Read from several metres: sizes follow the height of the screen. */
.tv {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100vh;
  overflow: hidden;
  background: var(--bg);
  font-size: clamp(16px, 2.6vmin, 60px);
  cursor: none;
}
.tv p,
.tv h1 {
  margin: 0;
}
.center {
  display: grid;
  flex: 1;
  align-content: center;
  justify-items: center;
  gap: 1em;
  padding: 1em;
  text-align: center;
}
.big {
  max-width: 34em;
  font-size: 1.3em;
}
.center h1 {
  font-size: 2em;
}
.code {
  color: var(--accent);
  font-size: min(9em, 22vw);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1.1;
  white-space: nowrap;
}
header {
  display: flex;
  align-items: center;
  gap: 1.5em;
  padding: 0.4em 0.8em;
  background: var(--chrome);
  color: var(--on-chrome);
}
.titles {
  flex: 1;
  min-width: 0;
}
header h1 {
  font-stretch: 118%;
  overflow: hidden;
  font-size: 1.6em;
  line-height: 1.2;
  text-overflow: ellipsis;
  white-space: nowrap;
}
header p {
  color: var(--chrome-soft);
}
.dot {
  display: inline-block;
  width: 0.5em;
  height: 0.5em;
  margin-right: 0.35em;
  border: 2px solid var(--chrome-soft);
  border-radius: 50%;
}
.dot.on {
  border-color: var(--on-chrome);
  background: var(--on-chrome);
}
.counts {
  display: flex;
  gap: 1.4em;
  margin: 0;
  padding: 0.3em 0.9em;
  border-radius: 0.6em;
  background: var(--surface);
  color: var(--text);
  list-style: none;
}
.counts li {
  display: flex;
  flex-direction: column;
  align-items: center;
  line-height: 1.15;
}
.counts b {
  font-size: 1.6em;
}
.counts span {
  color: var(--text-soft);
  font-size: 0.8em;
}
.counts .up b {
  color: var(--up);
}
.counts .down b {
  color: var(--down);
}
.counts .unreachable b {
  color: var(--cut);
}
.stale .counts {
  opacity: 0.55;
}
time {
  font-stretch: 118%;
  font-size: 2.4em;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1;
}
main {
  position: relative;
  flex: 1;
  min-height: 0;
}
.alert {
  padding: 0.4em 0.8em;
  background: var(--down);
  color: var(--on-down);
  font-size: 1.25em;
  line-height: 1.35;
}
.alert.minor {
  background: var(--warning-bg);
  color: var(--warning);
  font-size: 1em;
}
.lost {
  position: absolute;
  z-index: 10;
  inset: auto 0 0;
  display: grid;
  gap: 0.4em;
  padding: 1em;
  background: var(--danger-bg);
  color: var(--danger);
  text-align: center;
  justify-items: center;
}
.lost .title {
  font-size: 3.4em;
  font-weight: 700;
  line-height: 1.1;
}
@media (max-width: 700px) {
  header {
    flex-wrap: wrap;
    gap: 0.4em 1em;
  }
}
</style>
