<script setup lang="ts">
import { computed } from 'vue'
import { formatDate } from '../format'
import { cause, statusOf, type Device } from '../state'
import { duration, now, stateNames } from '../status'

/** The state of a device in words: "En panne depuis 12 min". */
const props = defineProps<{ device: Pick<Device, 'id' | 'deployment'>; /** With the date. */ full?: boolean }>()
const s = computed(() => statusOf(props.device))
const text = computed(() => {
  const v = s.value
  if (!v) return ''
  if (v.reason) return `${stateNames[v.state]}. ${v.reason}`
  if (v.state === 'pending') return 'en attente : n’a encore jamais répondu'
  const behind = v.state === 'unreachable' ? cause(props.device.id) : undefined
  const never = v.state === 'down' && !v.seen ? ', n’a jamais répondu' : ''
  return stateNames[v.state] + (behind ? ` derrière ${behind.name}` : '') + (v.since ? ` depuis ${duration(v.since, now.value)}` : '') + never
})
</script>

<template>
  <span v-if="s" class="state" :class="s.state">{{ text }}<small v-if="full && s.since && !s.reason"> ({{ formatDate(s.since) }})</small></span>
</template>

<style scoped>
.state::first-letter {
  text-transform: uppercase;
}
.state {
  display: inline-block;
}
.state small {
  font-weight: 400;
}
.down {
  color: var(--down);
  font-weight: 600;
}
.unreachable {
  color: var(--cut);
  font-weight: 600;
}
.up {
  color: var(--up);
  font-weight: 600;
}
</style>
