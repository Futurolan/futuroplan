<script setup lang="ts">
import { computed } from 'vue'
import { brandOf, logoOf } from '../brands'
import { dark } from '../theme'

/** Nothing for a maker without a logo. */
const props = defineProps<{ vendor: string; /** The name is already written beside. */ decorative?: boolean }>()
const src = computed(() => {
  const brand = brandOf(props.vendor)
  return brand && logoOf(brand, dark.value)
})
</script>

<template>
  <img v-if="src" class="logo" :src="src" :alt="decorative ? '' : vendor" />
</template>

<style scoped>
/* The same room for all, wide or square. */
.logo {
  flex: none;
  width: 5.2em;
  height: 1.7em;
  object-fit: contain;
  object-position: right;
}
</style>
