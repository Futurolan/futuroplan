<script setup lang="ts">
defineEmits<{ click: [] }>()
</script>

<!-- Just above the controls it is put in, within reach of the thumb. -->
<template>
  <button type="button" class="button whole" aria-label="Voir tout le plan" title="Voir tout le plan" @click="$emit('click')">
    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5" /><rect x="8.5" y="8.5" width="7" height="7" rx="1" /></svg>
  </button>
</template>

<style scoped>
.whole {
  position: absolute;
  right: 0;
  bottom: calc(100% + 10px);
  width: 48px;
  min-height: 48px;
  padding: 11px;
  box-shadow: 0 2px 10px rgb(0 0 0 / 25%);
}
.whole svg {
  display: block;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}
</style>
