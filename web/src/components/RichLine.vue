<script setup lang="ts">
import type { Span } from '../changelog'

defineProps<{ spans: Span[] }>()
</script>

<template>
  <component :is="s.code ? 'code' : 'span'" v-for="(s, i) in spans" :key="i" :class="{ bold: s.bold }">{{ s.text }}</component>
</template>

<style scoped>
code {
  overflow-wrap: anywhere;
}
.bold {
  font-weight: 700;
}
</style>
