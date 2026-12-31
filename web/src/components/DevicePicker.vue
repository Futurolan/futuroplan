<script lang="ts">
import { ref } from 'vue'

/** Kept from one placement to the next. */
const kind = ref('')
const digits = ref(true)
</script>

<script setup lang="ts">
import { computed, nextTick, watch } from 'vue'
import { groupByKind, matchesKind, search } from '../devices'
import { shown } from '../placement'
import { devices, state, type Device } from '../state'
import DeviceForm from './DeviceForm.vue'
import DeviceMark from './DeviceMark.vue'

const props = defineProps<{ selected?: number | null; /** Search field focused at once. */ focus?: boolean }>()
const emit = defineEmits<{ pick: [device: Device] }>()

const query = ref('')
const input = ref<HTMLInputElement>()
const creating = ref(false)

const free = computed(() => devices.value.filter((d) => !d.archived && !shown(d).deployment?.planId))
const types = computed(() => state.value?.types.filter((t) => free.value.some((d) => d.type === t.key)) ?? [])
const roles = computed(() => state.value?.roles.filter((r) => free.value.some((d) => d.roleId === r.id)) ?? [])
const filtered = computed(() => {
  const known = types.value.some((t) => `t${t.key}` === kind.value) || roles.value.some((r) => `r${r.id}` === kind.value)
  return search(known ? free.value.filter((d) => matchesKind(d, kind.value)) : free.value, query.value)
})
const groups = computed(() => (state.value ? groupByKind(filtered.value, state.value) : []))

function choose(d: Device) {
  query.value = ''
  emit('pick', d)
}
function created(id: number) {
  creating.value = false
  const d = devices.value.find((x) => x.id === id)
  if (d) choose(d)
}
async function toggleKeyboard() {
  digits.value = !digits.value
  // The phone only changes its keyboard when the field gets the focus again.
  input.value?.blur()
  await nextTick()
  input.value?.focus()
}
watch(input, (el) => props.focus && el?.focus())
</script>

<template>
  <DeviceForm v-if="creating" :name="query" @saved="created" @cancel="creating = false" />
  <template v-else>
    <div class="tools">
      <input
        ref="input"
        v-model="query"
        type="search"
        :inputmode="digits ? 'numeric' : 'text'"
        :placeholder="digits ? 'Numéro' : 'Nom ou numéro'"
        aria-label="Filtrer par numéro ou par nom"
        autocapitalize="none"
        autocomplete="off"
        spellcheck="false"
      />
      <button type="button" class="button small keyboard" :aria-label="digits ? 'Clavier avec les lettres' : 'Pavé numérique'" @click="toggleKeyboard">
        {{ digits ? 'ABC' : '123' }}
      </button>
    </div>
    <div class="field">
      <select v-model="kind" aria-label="Type ou rôle">
        <option value="">Tous les types et rôles</option>
        <optgroup label="Types">
          <option v-for="t in types" :key="t.key" :value="`t${t.key}`">{{ t.name }}</option>
        </optgroup>
        <optgroup v-if="roles.length" label="Rôles">
          <option v-for="r in roles" :key="r.id" :value="`r${r.id}`">{{ r.name }}</option>
        </optgroup>
      </select>
    </div>

    <section v-for="g in groups" :key="g.key">
      <h3>{{ g.name }} <span class="soft">{{ g.devices.length }}</span></h3>
      <ul class="plain">
        <li v-for="d in g.devices" :key="d.id">
          <button type="button" class="row" :class="{ chosen: d.id === selected }" :aria-pressed="d.id === selected" @click="choose(d)">
            <DeviceMark :device="d" /><span>{{ d.name }}<small v-if="d.model">{{ d.model }}</small></span>
          </button>
        </li>
      </ul>
    </section>
    <p v-if="devices.length && free.length === 0" class="soft">Tout le stock est placé.</p>
    <p v-if="filtered.length === 0 && query">Aucun équipement à placer ne correspond à « {{ query }} ».</p>
    <button type="button" class="link" @click="creating = true">Créer un équipement absent de la liste</button>
  </template>
</template>

<style scoped>
.tools {
  position: sticky;
  z-index: 1;
  top: -4px;
  display: flex;
  gap: 8px;
  padding: 4px 0 8px;
  background: var(--surface);
}
.keyboard {
  min-width: 60px;
}
h3 {
  margin: 8px 0 4px;
  font-size: 0.9375rem;
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-height: 48px;
  padding: 4px 6px;
  border: 0;
  border-bottom: 1px solid var(--border-soft);
  background: none;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
  overflow-wrap: anywhere;
}
.row.chosen {
  background: var(--bg);
  box-shadow: inset 4px 0 0 var(--accent);
  font-weight: 600;
}
.row small {
  display: block;
}
</style>
