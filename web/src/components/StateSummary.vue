<script setup lang="ts">
import { computed } from 'vue'
import { currentEvent, devices, statusOf } from '../state'
import { inUse } from '../devices'
import { count, stateNames, type DeviceState } from '../status'

/** The state of the event at a glance: the outages in large, then every state. */
const live = computed(() => currentEvent.value?.mode === 'live')
const counts = computed(() => count(devices.value.filter(inUse).map(statusOf)))
const order: DeviceState[] = ['up', 'down', 'unreachable', 'pending', 'unknown', 'maintenance']
const shown = computed(() => order.filter((s) => counts.value[s] > 0 || s === 'up' || s === 'down'))
const present = computed(() => order.filter((s) => counts.value[s] > 0))
const headline = computed(() => {
  const n = counts.value.down
  if (!live.value) return { n: counts.value.up, text: 'en ligne', tone: 'up' }
  return n ? { n, text: n > 1 ? 'pannes en cours' : 'panne en cours', tone: 'down' } : { n: 0, text: 'panne en cours', tone: 'up' }
})
</script>

<template>
  <div class="summary">
    <p class="headline" :class="headline.tone"><b>{{ headline.n }}</b>{{ headline.text }}</p>
    <div class="split" aria-hidden="true"><i v-for="s in present" :key="s" :class="s" :style="{ flexGrow: counts[s] }"></i></div>
    <nav class="states" aria-label="Répartition des équipements">
      <RouterLink v-for="s in shown" :key="s" :to="{ path: '/equipements', query: { state: s } }" :class="s">
        <b>{{ counts[s] }}</b> {{ s === 'unreachable' && counts[s] > 1 ? 'injoignables' : stateNames[s] }}
      </RouterLink>
    </nav>
  </div>
</template>

<style scoped>
.headline {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 0;
  font-size: 1.25rem;
  font-weight: 600;
  line-height: 1.1;
}
.headline b {
  font-size: 4rem;
  font-stretch: 120%;
  font-variant-numeric: tabular-nums;
  line-height: 0.95;
}
.split {
  display: flex;
  gap: 3px;
  height: 16px;
  margin: 12px 0 4px;
}
/* Even one device among hundreds is seen. */
.split i {
  flex: 0 1 0;
  min-width: 12px;
  border-radius: 4px;
  background: var(--tone);
}
.split .pending,
.split .unknown,
.split .maintenance {
  border: 2px solid var(--tone);
  background: none;
}
.states {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0 14px;
}
.states a {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-width: 44px;
  min-height: 44px;
  color: var(--tone);
  font-size: 0.9375rem;
  font-weight: 600;
  text-decoration: none;
}
.states b {
  font-size: 1.125rem;
}
.up {
  --tone: var(--up);
}
.down {
  --tone: var(--down);
}
.unreachable {
  --tone: var(--cut);
}
.pending,
.unknown,
.maintenance {
  --tone: var(--idle);
}
.headline {
  color: var(--tone);
}
.stale .summary {
  opacity: 0.55;
}
</style>
