<script setup lang="ts" generic="T extends string | number">
import { computed } from 'vue'

/** A short button over the list of the browser, which a phone shows in full. */
const props = defineProps<{ label: string; /** The choice that filters nothing. */ none: T; options: { value: T; label: string }[] }>()
const model = defineModel<T>({ required: true })
const text = computed(() => (model.value === props.none ? props.label : (props.options.find((o) => o.value === model.value)?.label ?? props.label)))
</script>

<template>
  <span class="chip" :class="{ on: model !== none }">
    <span aria-hidden="true">{{ text }}</span>
    <svg viewBox="0 0 12 12" aria-hidden="true"><path d="m2.5 4.5 3.5 3.5 3.5-3.5" /></svg>
    <select v-model="model" :aria-label="label">
      <option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option>
    </select>
  </span>
</template>

<style scoped>
.chip {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
  min-height: 44px;
  padding: 0 12px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--surface);
  font-size: 0.9375rem;
}
.chip > span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.chip.on {
  border-color: var(--accent);
  background: var(--accent);
  color: var(--on-accent);
  font-weight: 600;
}
.chip:focus-within {
  outline: 3px solid var(--accent);
  outline-offset: 2px;
}
svg {
  flex: none;
  width: 12px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.8;
}
select {
  position: absolute;
  inset: 0;
  min-width: 44px;
  height: 100%;
  opacity: 0;
  cursor: pointer;
}
</style>
