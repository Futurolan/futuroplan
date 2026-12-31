<script setup lang="ts">
import { useId } from 'vue'
import type { Rules } from '../state'

/** Check rules. With defaults, an empty field means the default value. */
const props = defineProps<{ defaults?: Rules }>()
const rules = defineModel<Rules>({ required: true })
const id = useId()

const fields = [
  { key: 'interval', label: 'Un contrôle toutes les', unit: 'secondes', min: 2, max: 300 },
  { key: 'failures', label: 'En panne après', unit: 'échecs de suite', min: 1, max: 20 },
  { key: 'successes', label: 'De retour après', unit: 'réponses de suite', min: 1, max: 20 },
] as const

function set(key: keyof Rules, text: string) {
  rules.value = { ...rules.value, [key]: Number(text) }
}
</script>

<template>
  <div v-for="f in fields" :key="f.key" class="field">
    <label :for="id + f.key">{{ f.label }} ({{ f.unit }})</label>
    <input
      :id="id + f.key"
      type="number"
      inputmode="numeric"
      :min="f.min"
      :max="f.max"
      :value="rules[f.key] || ''"
      :placeholder="props.defaults ? `${props.defaults[f.key]}, par défaut` : ''"
      :required="!props.defaults"
      @input="set(f.key, ($event.target as HTMLInputElement).value)"
    />
    <small v-if="props.defaults">
      {{ rules[f.key] ? 'valeur spécifique' : 'valeur par défaut' }}
    </small>
  </div>
</template>
