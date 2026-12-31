<script setup lang="ts">
import { computed } from 'vue'
import { inUse } from '../devices'
import { alerts, currentEvent, devices, plans, statusOf, type Device } from '../state'
import { count, duration, now, status } from '../status'
import DeviceMark from './DeviceMark.vue'
import ProgressRow from './ProgressRow.vue'
import StateSummary from './StateSummary.vue'

/** Beside the plan, on a wide screen: what the page « Suivi » says first. */
defineEmits<{ show: [device: Device] }>()
const live = computed(() => currentEvent.value?.mode === 'live')
const latest = computed(() => [...alerts.value].sort((a, b) => b.since.localeCompare(a.since)))
const planName = (d: Device) => plans.value.find((p) => p.id === d.deployment?.planId)?.name ?? 'non placé'
const rows = computed(() =>
  plans.value
    .map((p) => {
      const c = devices.value.filter((d) => inUse(d) && d.deployment?.planId === p.id).map(statusOf)
      const n = count(c)
      return { id: p.id, name: p.name, total: c.length, up: n.up, down: n.down }
    })
    .filter((r) => r.total > 0),
)
</script>

<template>
  <aside aria-label="Suivi">
    <!-- The panel is there before the states: the plan must not change its size. -->
    <template v-if="status">
      <StateSummary />
      <template v-if="live">
        <h2>Pannes en cours</h2>
        <ul v-if="latest.length" class="plain outages">
          <li v-for="o in latest" :key="o.device.id">
            <button type="button" @click="$emit('show', o.device)">
              <DeviceMark :device="o.device" />
              <span class="text"><strong>{{ o.device.name }}</strong><small>{{ planName(o.device) }}<template v-if="o.behind.length">, {{ o.behind.length }} injoignable{{ o.behind.length > 1 ? 's' : '' }} derrière</template></small></span>
              <b>{{ duration(o.since, now) }}</b>
            </button>
          </li>
        </ul>
        <p v-else class="soft">Aucune panne en cours.</p>
      </template>
      <template v-if="rows.length">
        <h2>Avancement</h2>
        <ul class="plain"><ProgressRow v-for="r in rows" :key="r.id" v-bind="r" /></ul>
      </template>
    </template>
  </aside>
</template>

<style scoped>
aside {
  flex: none;
  width: 350px;
  padding: 16px 18px;
  overflow-y: auto;
  border-left: 1px solid var(--border-soft);
  background: var(--surface);
}
h2 {
  margin: 20px 0 4px;
}
.outages li + li {
  border-top: 1px solid var(--border-soft);
}
button {
  display: flex;
  align-items: center;
  gap: 14px;
  width: 100%;
  min-height: 60px;
  padding: 8px 0;
  border: 0;
  background: none;
  color: var(--text);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.text {
  flex: 1;
  min-width: 0;
  line-height: 1.25;
  overflow-wrap: anywhere;
}
small {
  display: block;
}
button > b {
  color: var(--down);
  white-space: nowrap;
}
.stale .outages {
  opacity: 0.55;
}
</style>
