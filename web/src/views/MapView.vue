<script lang="ts">
import { ref } from 'vue'
import { remembered } from '../remembered'
import type { DeviceState } from '../status'

// Kept when leaving the page and coming back.
const planId = ref(0)
const original = ref(false)
const hidden = ref(new Set<string>())
const hiddenStates = ref(new Set<DeviceState>())
/** Hidden by default on a phone. */
const showLinks = remembered('links', matchMedia('(min-width: 900px)').matches)
/** The summary beside the plan, on a wide screen. */
const showSide = remembered('side', true)
</script>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import BottomSheet from '../components/BottomSheet.vue'
import DeviceDetails from '../components/DeviceDetails.vue'
import DeviceIcon from '../components/DeviceIcon.vue'
import DeviceMark from '../components/DeviceMark.vue'
import DevicePicker from '../components/DevicePicker.vue'
import PlanMap from '../components/PlanMap.vue'
import PlanSide from '../components/PlanSide.vue'
import StateText from '../components/StateText.vue'
import WholePlanButton from '../components/WholePlanButton.vue'
import { allKinds, ambiguous, byName, iconOf, isOutside, kindKey, nextInSeries, placeOf, search, shortLabel } from '../devices'
import { drawLinks, neighbours, type LinkIntent } from '../links'
import type { Marker } from '../markers'
import { abandon, failed, lastDone, link as addLink, place, resend, shown, undoLast, unsaved } from '../placement'
import { can, canLocally, errorMessage } from '../session'
import { addBlankPlan, alerts, blankName, currentEvent, change, devices, isBlank, outages, outageText, plans, state, stateError, statusOf, versionOf, type Crop, type Device } from '../state'
import { arrivals, count, now, stateNames, states, status } from '../status'
import { loadOf, rateOf } from '../traffic'
import { dark } from '../theme'

const route = useRoute()
const router = useRouter()
const map = ref<InstanceType<typeof PlanMap>>()
const query = matchMedia('(min-width: 900px)')
const wide = ref(query.matches)
/** Wide enough for the plan, a panel and the summary. */
const widest = matchMedia('(min-width: 1200px)')
const roomy = ref(widest.matches)
const onRoom = (e: MediaQueryListEvent) => (roomy.value = e.matches)
const onWidth = (e: MediaQueryListEvent) => (wide.value = e.matches)

const plan = computed(() => plans.value.find((p) => p.id === planId.value) ?? plans.value[0])
/** Version looked at before it replaces the current one. */
const preview = computed(() => {
  const id = Number(route.query['version'] ?? 0)
  return id && id !== plan.value?.versionId ? versionOf(plan.value, id) : undefined
})
const version = computed(() => preview.value ?? versionOf(plan.value))
const pending = computed(() => (version.value ? undefined : plan.value?.versions[0]))

const all = computed(() => devices.value.map(shown))
const here = computed(() => all.value.filter((d) => d.deployment?.planId === plan.value?.id))
const counts = computed(() => {
  const out: Record<number, number> = {}
  for (const d of all.value) if (d.deployment?.planId) out[d.deployment.planId] = (out[d.deployment.planId] ?? 0) + 1
  return out
})
/** Outages of each plan. The total of the event is in the navigation bar. */
const failing = computed(() => {
  const out: Record<number, number> = {}
  for (const d of outages.value) if (d.deployment?.planId) out[d.deployment.planId] = (out[d.deployment.planId] ?? 0) + 1
  return out
})
/** During the setup, devices come and go: only the markers tell it. */
const alerting = computed(() => (currentEvent.value?.mode === 'live' ? alerts.value : []))
const sideFits = computed(() => roomy.value && currentEvent.value?.active === true && !preview.value && !frame.value)
const beside = computed(() => sideFits.value && showSide.value)
/** The plan takes the freed space, unless somebody zoomed in. */
async function toggleSide(): Promise<void> {
  const whole = map.value?.whole
  showSide.value = !showSide.value
  await nextTick()
  if (whole) map.value?.refit()
}
const arrived = computed(() => {
  const ids = arrivals.value.ids
  if (ids.size === 0) return ''
  const [first] = ids
  return ids.size === 1 ? `${devices.value.find((d) => d.id === first)?.name ?? '1 équipement'} est en ligne.` : `${ids.size} équipements en ligne.`
})
const outside = computed(() => {
  const v = version.value
  return v ? here.value.filter((d) => d.deployment && isOutside(d.deployment, v)) : []
})

// Selection and panels
type Panel = '' | 'details' | 'list' | 'pick' | 'search' | 'options'
const panel = ref<Panel>('')
const selectedId = ref<number | null>(null)
const selected = computed(() => devices.value.find((d) => d.id === selectedId.value))
const listed = ref<{ title: string; ids: number[] }>({ title: '', ids: [] })
const listedDevices = computed(() => all.value.filter((d) => listed.value.ids.includes(d.id)).sort(byName))

/** The next device touched is linked to the selected one. */
const linking = ref(false)
const intent = ref<LinkIntent>(null)

function close() {
  panel.value = ''
  selectedId.value = null
  linking.value = false
}
function startLinking() {
  linking.value = true
  notice.value = ''
  panel.value = ''
}
/** Goes back to the device, which makes the link or opens the search. */
async function openWith(i: LinkIntent) {
  linking.value = false
  notice.value = ''
  intent.value = i
  panel.value = 'details'
  await nextTick()
  intent.value = null
}
function linkTo(d: Device) {
  const from = selected.value
  if (!from || d.id === from.id) return
  if (neighbours(state.value?.links ?? [], from.id).some((n) => n.id === d.id)) {
    notice.value = `${d.name} est déjà relié à ${from.name}.`
    panel.value = linking.value ? '' : 'details'
    return
  }
  void openWith({ to: d })
}
function select(ids: number[], link = false) {
  if (frame.value) return
  const [id] = ids
  // The shortcut: Shift and a click on the other device. Several can follow.
  if (link && selected.value && !placing.value && !linking.value) {
    const d = devices.value.find((x) => x.id === id)
    if (ids.length === 1 && d) linkTo(d)
    if (ids.length < 2) return
    linking.value = true
  }
  if (linking.value) {
    const d = devices.value.find((x) => x.id === id)
    if (ids.length === 1 && d) linkTo(d)
    else if (ids.length > 1) {
      listed.value = { title: 'Relier à quel équipement ?', ids: ids.filter((x) => x !== selectedId.value) }
      panel.value = 'list'
    }
    return
  }
  if (link && anchor.value) {
    if (ids.length > 1) notice.value = 'Plusieurs équipements sont au même endroit : choisis le bon après « Terminer ».'
    else if (id !== undefined) void linkWhilePlacing(anchor.value, id)
    return
  }
  if (placing.value) {
    // While moving devices, a tap chooses the next one to move. While placing
    // some, it chooses the one to link the others to.
    const d = devices.value.find((x) => x.id === id)
    if (ids.length !== 1 || !d) return
    if (moving.value !== null) placing.value = d
    else if (wide.value) anchorId.value = d.id
    return
  }
  if (id === undefined) return close()
  if (ids.length > 1) {
    selectedId.value = null
    listed.value = { title: `${ids.length} équipements au même endroit`, ids }
    panel.value = 'list'
    return
  }
  selectedId.value = id
  panel.value = 'details'
}
/** Opens a device, on its plan if it has one. */
async function show(d: Device) {
  linking.value = false
  selectedId.value = d.id
  panel.value = 'details'
  const p = placeOf(shown(d))
  if (!p) return
  planId.value = p.planId
  await nextTick()
  map.value?.show(p.x, p.y)
}
watch(
  () => [route.query['device'], route.query['plan'], state.value !== null],
  () => {
    if (!state.value) return
    const p = Number(route.query['plan'] ?? 0)
    if (p) planId.value = p
    if (route.query['frame'] !== undefined) {
      void router.replace({ query: {} })
      if (canLocally('editor')) void nextTick(startFrame) // once the plan is drawn
      return
    }
    const d = devices.value.find((x) => x.id === Number(route.query['device'] ?? 0))
    if (!d) return
    const move = route.query['move'] !== undefined && can('editor')
    void router.replace({ query: {} })
    void show(d).then(() => move && startWith(d))
  },
  { immediate: true, flush: 'post' },
)

// Markers
const kinds = computed(() => {
  const s = state.value
  if (!s) return []
  return allKinds(s)
    .map((k) => ({ ...k, count: here.value.filter((d) => kindKey(d) === k.key).length }))
    .filter((k) => k.count > 0 || hidden.value.has(k.key))
})
function toggleKind(key: string) {
  const next = new Set(hidden.value)
  if (!next.delete(key)) next.add(key)
  hidden.value = next
}
const stateCounts = computed(() => count(here.value.map(statusOf)))
const shownStates = computed(() => states.filter((s) => stateCounts.value[s] > 0 || hiddenStates.value.has(s)))
function toggleState(s: DeviceState) {
  const next = new Set(hiddenStates.value)
  if (!next.delete(s)) next.add(s)
  hiddenStates.value = next
}
const markers = computed<Marker[]>(() => {
  const s = state.value
  if (!s) return []
  const same = ambiguous(s)
  return here.value
    .filter((d) => {
      const s = statusOf(d)?.state
      return (!hidden.value.has(kindKey(d)) && !(s && hiddenStates.value.has(s))) || d.id === selectedId.value || d.id === placing.value?.id
    })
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
        unsaved: unsaved.value[d.id] !== undefined,
        state: statusOf(d)?.state ?? null,
        fresh: arrivals.value.ids.has(d.id),
      }
    })
})

const drawing = computed(() =>
  drawLinks({
    devices: all.value,
    links: state.value?.links ?? [],
    plans: plans.value,
    planId: plan.value?.id ?? 0,
    selected: selectedId.value ?? anchor.value?.id ?? null,
    all: showLinks.value,
    silent: (d) => {
      const s = statusOf(d)?.state
      return s === 'down' || s === 'unreachable'
    },
    load: (l) => loadOf(rateOf(status.value, l.id, now.value)),
  }),
)
/** From a link to another plan. */
function follow(ids: number[]) {
  const [id] = ids
  const d = devices.value.find((x) => x.id === id)
  if (ids.length > 1) {
    selectedId.value = null
    listed.value = { title: 'Reliés, sur un autre plan', ids }
    panel.value = 'list'
  } else if (d) void show(d)
}

// Placement
const placing = ref<Device | null>(null)
const notice = ref('')
/** The device being moved, when it is on this plan: it is dragged. */
const moving = computed(() => {
  const id = placing.value?.id
  return id !== undefined && here.value.some((d) => d.id === id) ? id : null
})
const placingActive = computed(() => placing.value !== null || panel.value === 'pick')
/**
 * While placing on a computer, the device that Shift and a click link to others:
 * the last one placed, or another one clicked since.
 */
const anchorId = ref<number | null>(null)
const anchor = computed(() => {
  if (!wide.value || !placingActive.value) return undefined
  const d = all.value.find((x) => x.id === (moving.value ?? anchorId.value))
  return d && placeOf(d) ? d : undefined
})
async function linkWhilePlacing(from: Device, id: number) {
  const to = devices.value.find((d) => d.id === id)
  if (!to || to.id === from.id) return
  if (neighbours(state.value?.links ?? [], from.id).some((n) => n.id === to.id)) {
    notice.value = `${to.name} est déjà relié à ${from.name}.`
    return
  }
  try {
    await addLink(from, to)
    announce(`${from.name} relié à ${to.name}.`, true)
  } catch (e) {
    notice.value = errorMessage(e)
  }
}
const left = computed(() => all.value.filter((d) => !d.deployment?.planId && !d.archived))

/** The last message is about a move that can be undone. */
const undoable = ref(false)
let fading: ReturnType<typeof setTimeout> | undefined
watch(
  notice,
  () => {
    undoable.value = false
    clearTimeout(fading)
  },
  { flush: 'sync' },
)
/** Something done, said for 15 seconds. What went wrong stays until it is read. */
function announce(text: string, canUndo = false) {
  notice.value = text
  undoable.value = canUndo
  clearTimeout(fading)
  if (text) fading = setTimeout(() => (notice.value = ''), 15_000)
}

function openPicker() {
  selectedId.value = null
  placing.value = null
  anchorId.value = null
  notice.value = ''
  panel.value = 'pick'
}
function startWith(d: Device) {
  linking.value = false
  placing.value = d
  notice.value = ''
  selectedId.value = null
  const p = placeOf(shown(d))
  if (p && p.planId === plan.value?.id && !wide.value) map.value?.aim(p.x, p.y)
  // On a computer, the list stays open beside the plan.
  panel.value = wide.value && !placeOf(shown(d)) ? 'pick' : ''
}
function stopPlacing() {
  placing.value = null
  anchorId.value = null
  panel.value = ''
  notice.value = ''
}
async function commit(x: number, y: number) {
  const d = devices.value.find((e) => e.id === placing.value?.id)
  const v = version.value
  const p = plan.value
  if (!d || !v || !p) return
  if (isOutside({ planId: 0, x, y }, v)) {
    notice.value = 'Cette position est hors du plan.'
    return
  }
  notice.value = ''
  // Already placed, on another plan: it can now be adjusted here.
  const moved = placeOf(shown(d)) !== null
  place(d, { planId: p.id, x, y })
  if (moved) return
  anchorId.value = d.id
  const next = nextInSeries(d.name, left.value)
  placing.value = next ?? null
  if (!next) panel.value = 'pick'
}
/** A device was dragged. It is stored at once: Ctrl+Z or the button undoes it. */
function drop(id: number, x: number, y: number) {
  const d = devices.value.find((e) => e.id === id)
  const v = version.value
  const p = plan.value
  if (!d || !v || !p) return
  if (isOutside({ planId: 0, x, y }, v)) {
    notice.value = 'Cette position est hors du plan.'
    return
  }
  notice.value = ''
  place(d, { planId: p.id, x, y })
  if (placing.value?.id === id) return
  announce(`${d.name} déplacé.`, true)
}
function grab(id: number) {
  const d = devices.value.find((e) => e.id === id)
  // The device being placed must not be lost.
  if (!d || (placingActive.value && moving.value === null)) return
  close()
  placing.value = d
}
function placeHere() {
  const c = map.value?.center()
  if (c) void commit(c.x, c.y)
}
async function undo() {
  try {
    announce(await undoLast())
  } catch (e) {
    notice.value = errorMessage(e)
  }
}
function onKey(e: KeyboardEvent) {
  const typing = (e.target as HTMLElement | null)?.closest('input, select, textarea, dialog')
  if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'z' && lastDone.value && (!typing || placing.value)) {
    e.preventDefault()
    void undo()
  } else if (e.key === 'Escape' && !typing) {
    if (frame.value) frame.value = null
    else if (placingActive.value) stopPlacing()
    else close()
  }
}
const picking = computed(() => placing.value !== null && moving.value === null && wide.value)

// Search
const words = ref('')
const found = computed(() => (words.value.trim() ? search(all.value.filter((d) => !d.archived), words.value).sort(byName).slice(0, 40) : []))

// Useful area
const frame = ref<Crop | null>(null)
const hiddenByFrame = computed(() => {
  const f = frame.value
  return f ? here.value.filter(({ deployment: d }) => d && (d.x < f.x0 || d.x > f.x1 || d.y < f.y0 || d.y > f.y1)).length : 0
})
function startFrame() {
  const v = version.value
  if (!v) return
  close()
  stopPlacing()
  frame.value = plan.value?.crop ?? { x0: v.width * 0.1, y0: v.height * 0.1, x1: v.width * 0.9, y1: v.height * 0.9 }
}
async function saveFrame(crop: Crop | null) {
  const p = plan.value
  if (!p) return
  try {
    await change('PATCH', `/plans/${p.id}`, { name: p.name, crop })
    frame.value = null
    notice.value = crop ? 'Zone enregistrée. Aucun équipement n’a bougé.' : 'Tout le plan est affiché.'
    await nextTick()
    map.value?.fit()
  } catch (e) {
    notice.value = errorMessage(e)
  }
}

const adding = ref(false)
async function useBlank() {
  adding.value = true
  try {
    await addBlankPlan(blankName)
    notice.value = ''
  } catch (e) {
    notice.value = errorMessage(e)
  } finally {
    adding.value = false
  }
}

// Replacement of the plan
async function publish() {
  const p = plan.value
  const v = preview.value
  if (!p || !v) return
  try {
    await change('POST', `/plans/${p.id}/versions/${v.id}/publish`)
    await router.replace({ path: '/', query: {} })
    notice.value = `${p.name} : nouveau plan affiché chez tout le monde.`
  } catch (e) {
    notice.value = errorMessage(e)
  }
}
// Another plan or another event: what was being done there is over.
watch(
  () => plan.value?.id,
  () => (frame.value = null),
  { flush: 'sync' }, // before a frame asked for with the new plan
)
watch(
  () => state.value?.eventId,
  (now, before) => {
    if (!before || now === before) return
    close()
    stopPlacing()
  },
)
const resized = computed(() => {
  const v = versionOf(plan.value)
  return v !== undefined && preview.value !== undefined && (Math.abs(v.width - preview.value.width) > 1 || Math.abs(v.height - preview.value.height) > 1)
})

onMounted(() => {
  document.addEventListener('keydown', onKey)
  query.addEventListener('change', onWidth)
  widest.addEventListener('change', onRoom)
})
onBeforeUnmount(() => {
  clearTimeout(fading)
  document.removeEventListener('keydown', onKey)
  query.removeEventListener('change', onWidth)
  widest.removeEventListener('change', onRoom)
})
</script>

<template>
  <div v-if="!state" class="page"><p>{{ stateError || 'Chargement…' }}</p></div>
  <div v-else-if="!currentEvent" class="page">
    <h1>Aucun événement</h1>
    <p v-if="canLocally('administrator')">Commence par créer l'événement, par exemple « LAN 2030 ».</p>
    <p v-else>Un administrateur doit d'abord créer l'événement.</p>
    <RouterLink v-if="canLocally('administrator')" class="button primary as-link" to="/evenements">Créer un événement</RouterLink>
  </div>
  <div v-else-if="!plan" class="page">
    <h1>{{ currentEvent.name }}</h1>
    <p>Cet événement n'a pas encore de plan.</p>
    <p v-if="notice" class="message error" role="alert">{{ notice }}</p>
    <div class="wrap">
      <RouterLink v-if="canLocally('editor')" class="button primary as-link" to="/plans">Importer un plan</RouterLink>
      <button v-if="canLocally('editor')" type="button" class="button" :disabled="adding" @click="useBlank">Utiliser un plan vide</button>
      <RouterLink class="button as-link" to="/evenements">Changer d'événement</RouterLink>
    </div>
  </div>
  <div v-else class="screen">
    <h1 class="spoken">{{ currentEvent.name }}, plan {{ plan.name }}</h1>
    <nav v-if="!preview" class="head" aria-label="Plans">
      <RouterLink class="event" to="/evenements" :aria-label="`Événement ${currentEvent.name}, changer`">{{ currentEvent.name }}</RouterLink>
      <div class="tabs">
        <button v-for="p in plans" :key="p.id" type="button" :aria-current="p.id === plan.id" @click="planId = p.id">
          <span class="name">{{ p.name }}</span>
          <small class="placed">{{ counts[p.id] ?? 0 }} équipement{{ (counts[p.id] ?? 0) > 1 ? 's' : '' }}</small>
          <span v-if="failing[p.id]" class="failing"><span class="spoken">, </span><span aria-hidden="true">✕ </span>{{ failing[p.id] }}<span class="spoken"> en panne</span></span>
        </button>
      </div>
      <button v-if="sideFits" type="button" class="side" :aria-expanded="showSide" @click="toggleSide">
        <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="2.5" /><path d="M15 4v16" /><path :d="showSide ? 'm8 9 3 3-3 3' : 'm11 9-3 3 3 3'" /></svg>
        {{ showSide ? 'Masquer' : 'Afficher' }} le suivi
      </button>
    </nav>
    <p v-else class="head title">Aperçu de {{ preview.fileName }}</p>

    <div class="room">
      <div class="stage">
        <PlanMap
          v-if="version"
          ref="map"
          :key="`${plan.id}-${version.kind}-${preview?.id ?? ''}`"
          :plan-id="plan.id"
          :version="version"
          :render="original ? 'original' : dark ? 'dark' : 'light'"
          :crop="plan.crop"
          :markers="markers"
          :selected="selectedId ?? anchor?.id ?? null"
          :picking="picking"
          :fitted="preview !== undefined"
          :moving="moving"
          :shortcut="can('editor') && !preview && !frame"
          :frame="frame"
          :lines="drawing.lines"
          :references="frame || placingActive || linking ? [] : drawing.references"
          @follow="follow"
          @select="select"
          @pick="commit"
          @move="drop"
          @grab="grab"
          @frame="(f) => (frame = f)"
        />
        <div v-else class="page">
          <p v-if="pending?.status === 'failed'" class="message error">La conversion de {{ pending.fileName }} a échoué.</p>
          <p v-else role="status">Conversion du plan en cours… {{ pending?.step }}</p>
          <RouterLink v-if="canLocally('editor')" to="/plans" class="button as-link">Voir les plans</RouterLink>
        </div>

        <div class="top" :class="{ shifted: wide && panel !== '' }">
          <div v-if="failed.length" class="message warning floating" role="alert">
            <strong>{{ failed.length === 1 ? `${failed[0]?.name} : placement non enregistré.` : `${failed.length} placements non enregistrés.` }}</strong>
            {{ failed[0]?.error }}
            <div class="wrap">
              <button type="button" class="button small" @click="resend">Renvoyer</button>
              <button type="button" class="button small" @click="abandon">Abandonner</button>
            </div>
          </div>
          <button v-else-if="outside.length && !placingActive && !linking" type="button" class="message warning floating" @click="((listed = { title: 'Hors du plan, à replacer', ids: outside.map((d) => d.id) }), (panel = 'list'))">
            {{ outside.length }} hors du plan : à replacer
          </button>
          <button v-if="alerting.length && !beside && !placingActive && !linking && !preview && !frame && panel === ''" type="button" class="message error floating" @click="((listed = { title: 'Pannes en cours', ids: alerting.map((o) => o.device.id) }), (panel = 'list'))">
            <template v-if="alerting.length === 1 && alerting[0]">{{ outageText(alerting[0]) }}</template>
            <template v-else>{{ alerting.length }} pannes : {{ alerting.slice(0, 2).map(outageText).join(' ; ') }}{{ alerting.length > 2 ? '…' : '' }}</template>
          </button>
          <div v-if="arrived" class="message success floating" role="status">{{ arrived }}</div>
          <div v-if="notice" class="message success floating" role="status" @click="notice = ''">
            {{ notice }} <button v-if="undoable && lastDone" type="button" class="link" @click.stop="undo">Annuler</button>
          </div>
        </div>

        <svg v-if="placing && moving === null && !wide" class="crosshair" viewBox="0 0 60 60" aria-hidden="true">
          <path class="halo" d="M30 2v20M30 38v20M2 30h20M38 30h20" />
          <path d="M30 2v20M30 38v20M2 30h20M38 30h20" />
          <circle cx="30" cy="30" r="2.5" />
        </svg>

        <div v-if="preview" class="bar">
          <p v-if="isBlank(versionOf(plan)) && counts[plan.id]" class="message warning">Les équipements ont été posés sur un plan vide : ils ne tombent sans doute pas au bon endroit. Tu pourras les déplacer ensuite.</p>
          <p v-else-if="resized && !isBlank(versionOf(plan))" class="message warning">Le format de page diffère du plan actuel. Vérifie que c'est le bon fichier.</p>
          <p>
            <strong>{{ counts[plan.id] ?? 0 }} équipements</strong> gardent leur position<template v-if="plan.crop">, et la zone affichée ne change pas</template><template v-if="outside.length">, dont {{ outside.length }} hors du nouveau plan</template>.
            Vérifie qu'ils tombent au bon endroit.
          </p>
          <div class="actions">
            <button type="button" class="button primary" @click="publish">Remplacer le plan</button>
            <RouterLink class="button as-link" to="/plans">Retour</RouterLink>
          </div>
        </div>

        <div v-else-if="frame" class="bar" :class="{ beside: wide }">
          <p><strong>Zone affichée</strong></p>
          <p class="soft">Fais glisser les quatre coins. Le reste du plan sera masqué pour tout le monde, sans déplacer d'équipement.</p>
          <p v-if="hiddenByFrame" class="message warning">{{ hiddenByFrame }} équipement{{ hiddenByFrame > 1 ? 's' : '' }} hors de cette zone.</p>
          <div class="wrap">
            <button type="button" class="button primary" @click="saveFrame(frame)">Enregistrer</button>
            <button v-if="plan.crop" type="button" class="button" @click="saveFrame(null)">Tout afficher</button>
            <button type="button" class="button" @click="frame = null">Annuler</button>
          </div>
        </div>

        <div v-else-if="placing" class="bar" :class="{ beside: wide }">
          <WholePlanButton v-if="map && !map.whole" @click="map.fit()" />
          <p class="device"><DeviceMark :device="placing" /> <strong>{{ placing.name }}</strong></p>
          <p class="soft">
            <template v-if="moving !== null">Fais-le glisser. {{ wide ? 'Clique sur' : 'Touche' }} un autre équipement pour le déplacer aussi.<template v-if="wide"> Sans passer par ici : Ctrl + glisser.</template></template>
            <template v-else>{{ wide ? 'Clique sur le plan pour le poser. Ctrl + glisser déplace un équipement déjà posé.' : 'Déplace le plan pour amener le viseur au bon endroit.' }}</template>
          </p>
          <p v-if="anchor" class="soft">Maj + clic sur un autre équipement le relie à <strong>{{ anchor.name }}</strong>.<template v-if="moving === null"> Clique d'abord sur un équipement pour partir de lui.</template></p>
          <button v-if="!wide && moving === null" type="button" class="button primary big" @click="placeHere">Placer ici</button>
          <div class="wrap">
            <button v-if="!wide && moving === null" type="button" class="button small" @click="openPicker">Choisir un autre</button>
            <button v-if="lastDone" type="button" class="button small" @click="undo">Annuler : {{ lastDone.name }}</button>
            <button type="button" class="button small" @click="stopPlacing">Terminer</button>
          </div>
        </div>

        <div v-else-if="linking && selected && panel === ''" class="bar" :class="{ beside: wide }">
          <WholePlanButton v-if="map && !map.whole" @click="map.fit()" />
          <p class="device"><DeviceMark :device="selected" /> <strong>Relier {{ selected.name }}</strong></p>
          <p class="soft">{{ wide ? 'Clique sur' : 'Touche' }} l'autre équipement sur le plan. Il peut être sur un autre plan.<template v-if="wide"> Plus rapide : sélectionne un équipement, puis Maj + clic sur l'autre.</template></p>
          <div class="wrap">
            <button type="button" class="button small" @click="openWith({ search: true })">Chercher par nom</button>
            <button type="button" class="button small" @click="openWith(null)">Annuler</button>
          </div>
        </div>

        <div v-else-if="(panel === '' || (wide && panel === 'details')) && version" class="tools">
          <WholePlanButton v-if="map && !map.whole" @click="map.fit()" />
          <button type="button" class="button round" aria-label="Rechercher" @click="panel = 'search'">
            <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
          </button>
          <button type="button" class="button round" :class="{ on: hidden.size > 0 || hiddenStates.size > 0 }" aria-label="Affichage et filtres" @click="panel = 'options'">
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6h16M7 12h10M10 18h4" /></svg>
          </button>
          <button type="button" class="button round" :class="{ on: showLinks }" :aria-pressed="showLinks" aria-label="Liens entre équipements" :title="showLinks ? 'Masquer les liens' : 'Afficher les liens'" @click="showLinks = !showLinks">
            <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="6" cy="18" r="3" /><circle cx="18" cy="6" r="3" /><path d="m8.2 15.8 7.6-7.6" /><path v-if="!showLinks" d="m4 4 16 16" /></svg>
          </button>
          <button v-if="can('editor')" type="button" class="button primary" @click="openPicker"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>Placer</button>
        </div>
      </div>
      <PlanSide v-if="beside" @show="show" />
    </div>

    <BottomSheet v-if="panel === 'details' && selected" :title="selected.name" @close="close">
      <DeviceDetails :key="selected.id" :device="selected" on-map :intent="intent" @move="startWith" @open="show" @link="startLinking" @replaced="(id) => (selectedId = id)" />
    </BottomSheet>
    <BottomSheet v-else-if="panel === 'list'" :title="listed.title" @close="linking ? (panel = '') : close()">
      <ul class="plain">
        <li v-for="d in listedDevices" :key="d.id"><button type="button" class="link item" @click="linking ? linkTo(d) : show(d)"><DeviceMark :device="d" /><span>{{ d.name }}<StateText class="words" :device="d" /></span></button></li>
      </ul>
    </BottomSheet>
    <BottomSheet v-else-if="panel === 'pick'" title="À placer" tall @close="stopPlacing">
      <DevicePicker :selected="placing?.id ?? null" :focus="wide" @pick="startWith" />
    </BottomSheet>
    <BottomSheet v-else-if="panel === 'search'" title="Rechercher" tall @close="close">
      <div class="field"><input v-model="words" type="search" placeholder="Nom, numéro ou IP" aria-label="Nom, numéro ou IP" autocapitalize="none" autocomplete="off" /></div>
      <ul class="plain">
        <li v-for="d in found" :key="d.id">
          <button type="button" class="link item" @click="show(d)">
            <DeviceMark :device="d" /><span>{{ d.name }}<small>{{ plans.find((p) => p.id === d.deployment?.planId)?.name ?? 'non placé' }}</small></span>
          </button>
        </li>
      </ul>
      <p v-if="words.trim() && found.length === 0">Aucun équipement trouvé.</p>
    </BottomSheet>
    <BottomSheet v-else-if="panel === 'options'" title="Affichage" @close="close">
      <template v-if="shownStates.length">
        <h3>États affichés</h3>
        <label v-for="s in shownStates" :key="s" class="check">
          <input type="checkbox" :checked="!hiddenStates.has(s)" @change="toggleState(s)" /> {{ stateNames[s] }} ({{ stateCounts[s] }})
        </label>
      </template>
      <h3>Équipements affichés</h3>
      <label v-for="k in kinds" :key="k.key" class="check">
        <input type="checkbox" :checked="!hidden.has(k.key)" @change="toggleKind(k.key)" /><DeviceIcon :name="k.icon" /> {{ k.name }} ({{ k.count }})
      </label>
      <p v-if="kinds.length === 0" class="soft">Aucun équipement sur ce plan.</p>
      <template v-if="showLinks">
        <h3>Liens</h3>
        <ul class="plain legend">
          <li><i class="sample"></i> trafic non mesuré</li>
          <li><i class="sample low"></i> moins de 60 %</li>
          <li><i class="sample mid"></i> de 60 à 79 %</li>
          <li><i class="sample high"></i> 80 % et plus</li>
          <li><i class="sample cut"></i> coupé : un des deux équipements ne répond pas</li>
        </ul>
      </template>
      <h3>Plan</h3>
      <label class="check"><input v-model="original" type="checkbox" /> Couleurs d'origine</label>
      <div class="wrap">
        <button type="button" class="button small" @click="map?.fit()">Voir tout le plan</button>
        <button v-if="canLocally('editor')" type="button" class="button small" @click="startFrame">Choisir la zone affichée</button>
      </div>
    </BottomSheet>
  </div>
</template>

<style scoped>
.legend li {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 6px 0;
}
.screen {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.stage {
  position: relative;
  flex: 1;
  min-height: 0;
}
.room {
  display: flex;
  flex: 1;
  min-height: 0;
}
.head {
  flex: none;
  margin: 0;
  background: var(--chrome);
  color: var(--on-chrome);
}
/* 44 px to touch, of which the plans cover the last ones. */
.event {
  display: inline-flex;
  align-items: flex-start;
  max-width: 100%;
  height: 44px;
  padding: 8px 12px 0;
  overflow: hidden;
  color: var(--chrome-soft);
  font-size: 0.875rem;
  line-height: 1.3;
  text-decoration: none;
  white-space: nowrap;
}
.head.title {
  padding: 12px 16px;
  font-weight: 600;
}
.tabs {
  position: relative; /* holds the hidden words of the buttons */
  display: flex;
  gap: 6px;
  margin-top: -14px;
  padding: 0 12px 10px;
  overflow-x: auto;
}
/* The name above, the number of devices below, the outages beside both. */
.tabs button {
  position: relative;
  display: grid;
  flex: none;
  grid-template-columns: auto auto;
  align-content: center;
  align-items: center;
  column-gap: 8px;
  max-width: 260px;
  min-width: 44px;
  min-height: 46px;
  padding: 3px 14px;
  border: 0;
  border-radius: 12px;
  background: none;
  color: var(--on-chrome);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.tabs button[aria-current='true'] {
  background: var(--on-chrome);
  color: var(--chrome);
}
.tabs button:focus-visible {
  outline-color: var(--on-chrome);
  outline-offset: -4px;
}
.tabs button[aria-current='true']:focus-visible {
  outline-color: var(--chrome);
}
.name {
  font-weight: 600;
  line-height: 1.2;
}
.placed {
  grid-row: 2;
  grid-column: 1;
  color: inherit;
  font-size: 0.75rem;
  line-height: 1.2;
}
.failing {
  grid-row: 1 / 3;
  grid-column: 2;
  padding: 1px 6px;
  border-radius: 9px;
  background: var(--down);
  color: var(--on-down);
  font-size: 0.8125rem;
  font-weight: 700;
}
/* Above the panel that it shows and hides. */
.side {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 8px;
  min-height: 44px;
  margin: 0 12px 0 auto;
  padding: 0 12px;
  border: 0;
  border-radius: 12px;
  background: none;
  color: var(--accent);
  font: inherit;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}
.side svg {
  width: 22px;
  height: 22px;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}
/* On a computer, the navigation is already above, in the same colour. */
@media (min-width: 900px) {
  .head {
    border-bottom: 1px solid var(--border-soft);
    background: var(--surface);
    color: var(--text);
  }
  nav.head {
    display: flex;
    align-items: center;
  }
  .event {
    flex: none;
    align-items: center;
    max-width: 260px;
    padding: 0 6px 0 18px;
    color: var(--accent);
  }
  .tabs {
    min-width: 0;
    margin: 0;
    padding: 8px 12px;
  }
  .tabs button {
    color: var(--text);
  }
  .tabs button[aria-current='true'] {
    background: var(--accent);
    color: var(--on-accent);
  }
  .tabs button:focus-visible {
    outline-color: var(--accent);
  }
  .tabs button[aria-current='true']:focus-visible {
    outline-color: var(--on-accent);
  }
}
.words {
  display: block;
  font-size: 0.875rem;
}
.top {
  position: absolute;
  z-index: 5;
  top: 8px;
  left: 8px;
  right: 8px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  pointer-events: none;
}
/* Beside the open panel and the zoom buttons, never behind them. */
.top.shifted {
  right: 64px;
  left: 404px;
}
.floating {
  max-width: 520px;
  min-height: 44px;
  margin: 0;
  box-shadow: 0 2px 10px rgb(0 0 0 / 25%);
  pointer-events: auto;
}
button.floating.error {
  background: var(--down);
  color: var(--on-down);
}
button.floating {
  border: 0;
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.tools {
  position: absolute;
  z-index: 5;
  right: 12px;
  bottom: 12px;
  display: flex;
  gap: 10px;
}
.tools .button {
  min-height: 48px;
  box-shadow: 0 2px 10px rgb(0 0 0 / 25%);
}
.tools .primary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding-left: 12px;
}
.tools svg {
  width: 24px;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
}
.round {
  width: 48px;
  padding: 11px;
}
.round.on {
  border-color: var(--accent);
  color: var(--accent);
}
.round svg {
  display: block;
}
.crosshair {
  position: absolute;
  z-index: 4;
  top: 50%;
  left: 50%;
  width: 60px;
  height: 60px;
  margin: -30px 0 0 -30px;
  fill: var(--accent);
  stroke: var(--accent);
  stroke-width: 2.5;
  pointer-events: none;
}
.crosshair .halo {
  stroke: var(--plan);
  stroke-width: 6;
}
.bar {
  position: absolute;
  z-index: 5;
  right: 0;
  bottom: 0;
  left: 0;
  padding: 10px 12px;
  border-top: 1px solid var(--border-soft);
  background: var(--surface);
}
.bar p {
  margin: 0 0 8px;
}
.bar .whole {
  right: 12px;
}
.bar.beside .whole {
  right: 0;
}
.bar.beside {
  right: 12px;
  bottom: 12px;
  left: auto;
  max-width: 360px;
  border: 1px solid var(--border-soft);
  border-radius: 18px;
}
.device {
  display: flex;
  align-items: center;
  gap: 12px;
}
.big {
  width: 100%;
  min-height: 52px;
  margin-bottom: 8px;
}
.item {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-height: 48px;
  color: var(--text);
  font-weight: 400;
}
.item small {
  display: block;
}
h3 {
  margin: 10px 0 4px;
  font-size: 0.9375rem;
}
.as-link {
  display: inline-flex;
  align-items: center;
  text-decoration: none;
}
</style>
