<script setup lang="ts">
import { computed, ref } from 'vue'
import { byName, search } from '../devices'
import { degrees } from '../links'
import { devices, plans, state, type Device } from '../state'
import DeviceMark from './DeviceMark.vue'

/** Chooses the device at the other end of a link. */
const props = defineProps<{ /** Those being linked. */ except: number[] }>()
const emit = defineEmits<{ pick: [device: Device] }>()

const query = ref('')
const found = computed(() => {
  const n = degrees(state.value?.links ?? [])
  return search(devices.value.filter((d) => !d.archived && !props.except.includes(d.id)), query.value)
    // Those with the most links first: usually the distribution.
    .sort((a, b) => (n.get(b.id) ?? 0) - (n.get(a.id) ?? 0) || byName(a, b))
})
const planName = (d: Device) => plans.value.find((p) => p.id === d.deployment?.planId)?.name ?? 'non placé'
</script>

<template>
  <div class="field">
    <input v-model="query" type="search" placeholder="Numéro ou nom de l'autre équipement" aria-label="Chercher l'autre équipement" autocapitalize="none" autocomplete="off" spellcheck="false" />
  </div>
  <ul class="plain">
    <li v-for="d in found.slice(0, 30)" :key="d.id">
      <button type="button" class="link item" @click="emit('pick', d)"><DeviceMark :device="d" /><span>{{ d.name }}<small>{{ planName(d) }}</small></span></button>
    </li>
  </ul>
  <p v-if="found.length === 0">Aucun équipement ne correspond.</p>
  <p v-else-if="found.length > 30" class="soft">Et {{ found.length - 30 }} autres : précise la recherche.</p>
</template>

<style scoped>
.item {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  color: var(--text);
  font-weight: 400;
}
small {
  display: block;
}
</style>
