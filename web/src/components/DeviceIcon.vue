<script setup lang="ts">
import { iconSVG } from '../icons'

defineProps<{ name: string }>()
</script>

<template>
  <!-- eslint-disable-next-line vue/no-v-html -- constant drawings -->
  <span class="holder" v-html="iconSVG(name)"></span>
</template>

<style scoped>
.holder {
  display: inline-flex;
}
</style>
