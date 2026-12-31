<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import type { Neighbour } from '../links'
import { clock, moment } from '../state'
import { ceiling, formatRate, pieces, type Sample } from '../traffic'
import { useTask } from '../useTask'

/** The traffic of a link over the last hours, seen from one of its devices. */
const props = defineProps<{ neighbour: Neighbour; deviceId: number }>()

interface Answer {
  from: string
  to: string
  step: number
  points: Sample[]
}
const period = ref<'day' | 'week'>('day')
const answer = ref<Answer | null>(null)
const task = useTask()
watch(
  () => [props.neighbour.link.id, period.value],
  () =>
    task.run(async () => {
      answer.value = await api<Answer>('GET', `/links/${props.neighbour.link.id}/traffic?period=${period.value}`)
    }),
  { immediate: true },
)

const points = computed(() => {
  const near = props.neighbour.link.a.deviceId === props.deviceId
  return (answer.value?.points ?? []).map((s) => ({
    at: s.at,
    out: near ? s.ab : s.ba,
    in: near ? s.ba : s.ab,
    peakOut: near ? s.peakAB : s.peakBA,
    peakIn: near ? s.peakBA : s.peakAB,
  }))
})

const box = ref<HTMLElement>()
const width = ref(320)
const observer = new ResizeObserver(([e]) => e && (width.value = Math.max(200, e.contentRect.width)))
onMounted(() => box.value && observer.observe(box.value))
onBeforeUnmount(() => observer.disconnect())
const height = 150
const top = 18
const bottom = height - 20

const most = computed(() => ceiling(Math.max(0, ...points.value.flatMap((p) => [p.out, p.in]))))
const x = (at: string) => {
  const a = answer.value
  if (!a) return 0
  return ((Date.parse(at) - Date.parse(a.from)) / (Date.parse(a.to) - Date.parse(a.from))) * width.value
}
const y = (v: number) => bottom - (v / most.value) * (bottom - top)
const path = (key: 'out' | 'in') =>
  pieces(points.value, answer.value?.step ?? 300)
    // A sample alone is still drawn, as a dot.
    .map((list) => 'M' + list.map((p) => `${x(p.at).toFixed(1)} ${y(p[key]).toFixed(1)}`).join('L') + (list.length === 1 ? 'h.01' : ''))
    .join('')
const ticks = computed(() => {
  const a = answer.value
  if (!a) return []
  const [from, to] = [Date.parse(a.from), Date.parse(a.to)]
  return [0, 1, 2].map((i) => {
    const at = new Date(from + ((to - from) * i) / 2).toISOString()
    return { at, x: (width.value * i) / 2, anchor: (['start', 'middle', 'end'] as const)[i], text: i === 2 ? 'maintenant' : period.value === 'day' ? clock(at) : moment(at) }
  })
})

const chosen = ref<number | null>(null)
watch(points, () => (chosen.value = null))
const pointed = computed(() => (chosen.value === null ? null : (points.value[chosen.value] ?? null)))
function point(e: PointerEvent) {
  const at = e.clientX - (e.currentTarget as Element).getBoundingClientRect().left
  let best = -1
  points.value.forEach((p, i) => {
    const b = points.value[best]
    if (!b || Math.abs(x(p.at) - at) < Math.abs(x(b.at) - at)) best = i
  })
  chosen.value = best < 0 ? null : best
}
function step(by: number) {
  const last = points.value.length - 1
  chosen.value = Math.min(last, Math.max(0, (chosen.value ?? last + 1) + by))
}
</script>

<template>
  <div class="history">
    <div class="periods" role="group" aria-label="Période">
      <button v-for="p in [{ key: 'day', text: '24 heures' }, { key: 'week', text: '7 jours' }] as const" :key="p.key" type="button" class="button" :aria-pressed="period === p.key" @click="period = p.key">{{ p.text }}</button>
    </div>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div ref="box">
      <p v-if="answer && points.length === 0" class="soft">Aucune mesure sur cette période. La première arrive au bout de 5 minutes.</p>
      <template v-else-if="answer">
        <p class="legend">
          <span><svg viewBox="0 0 20 4" aria-hidden="true"><path class="out" d="M0 2H20" /></svg>envoyé</span>
          <span><svg viewBox="0 0 20 4" aria-hidden="true"><path class="in" d="M0 2H20" /></svg>reçu</span>
        </p>
        <svg
          class="chart"
          :viewBox="`0 0 ${width} ${height}`"
          :height="height"
          tabindex="0"
          role="img"
          :aria-label="`Trafic, au plus ${formatRate(most)}. Les valeurs sont dans le tableau.`"
          @pointermove="point"
          @pointerdown="point"
          @pointerleave="($event as PointerEvent).pointerType === 'mouse' && (chosen = null)"
          @keydown.left.prevent="step(-1)"
          @keydown.right.prevent="step(1)"
        >
          <path v-for="v in [0, most / 2, most]" :key="v" class="grid" :d="`M0 ${y(v)}H${width}`" />
          <text v-for="v in [most / 2, most]" :key="v" x="0" :y="y(v) - 4">{{ formatRate(v) }}</text>
          <text v-for="t in ticks" :key="t.at" :x="t.x" :y="height - 4" :text-anchor="t.anchor">{{ t.text }}</text>
          <path class="in" :d="path('in')" />
          <path class="out" :d="path('out')" />
          <template v-if="pointed">
            <path class="cross" :d="`M${x(pointed.at)} ${top}V${bottom}`" />
            <circle class="in" :cx="x(pointed.at)" :cy="y(pointed.in)" r="4" />
            <circle class="out" :cx="x(pointed.at)" :cy="y(pointed.out)" r="4" />
          </template>
        </svg>
        <p class="values" aria-live="polite">
          <template v-if="pointed">
            {{ moment(pointed.at) }} : envoyé <strong>{{ formatRate(pointed.out) }}</strong>, reçu <strong>{{ formatRate(pointed.in) }}</strong>
            <small>pointes à {{ formatRate(pointed.peakOut) }} et {{ formatRate(pointed.peakIn) }}</small>
          </template>
          <span v-else class="soft">Touche la courbe pour lire une valeur.</span>
        </p>
        <details>
          <summary>Tableau</summary>
          <div class="scroll">
            <table>
              <thead><tr><th>Heure</th><th>Envoyé</th><th>Reçu</th></tr></thead>
              <tbody>
                <tr v-for="p in [...points].reverse()" :key="p.at"><td>{{ moment(p.at) }}</td><td>{{ formatRate(p.out) }}</td><td>{{ formatRate(p.in) }}</td></tr>
              </tbody>
            </table>
          </div>
        </details>
      </template>
    </div>
  </div>
</template>

<style scoped>
.history {
  margin: 0 0 12px;
}
.periods {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}
.periods [aria-pressed='true'] {
  border-color: var(--accent);
  color: var(--accent);
}
.legend {
  display: flex;
  gap: 16px;
  margin: 0;
  font-size: 0.875rem;
}
.legend svg {
  width: 20px;
  height: 4px;
  margin-right: 6px;
  vertical-align: middle;
}
.chart {
  display: block;
  width: 100%;
  /* The page still scrolls under the finger. */
  touch-action: pan-y;
}
path {
  fill: none;
  stroke-width: 2;
  stroke-linejoin: round;
  stroke-linecap: round;
}
path.out {
  stroke: var(--sent);
}
path.in {
  stroke: var(--received);
}
circle {
  stroke: var(--bg);
  stroke-width: 2;
}
circle.out {
  fill: var(--sent);
}
circle.in {
  fill: var(--received);
}
.grid {
  stroke: var(--border-soft);
  stroke-width: 1;
}
.cross {
  stroke: var(--text-soft);
  stroke-width: 1;
}
text {
  fill: var(--text-soft);
  font-size: 12px;
}
.values {
  min-height: 3em;
  margin: 4px 0;
}
.values small {
  display: block;
}
summary {
  min-height: 44px;
  padding: 10px 0;
  cursor: pointer;
}
.scroll {
  max-height: 40vh;
  overflow-y: auto;
}
table {
  width: 100%;
  border-collapse: collapse;
  font-variant-numeric: tabular-nums;
}
th,
td {
  padding: 4px 8px 4px 0;
  border-bottom: 1px solid var(--border-soft);
  text-align: left;
}
</style>
