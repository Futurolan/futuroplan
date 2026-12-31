<script setup lang="ts">
import { currentEvent } from '../state'
</script>

<!-- Which event the page is about, and the way to another one. -->
<template>
  <p v-if="currentEvent" class="line under-title">
    <span>Événement : <strong>{{ currentEvent.name }}</strong></span>
    <RouterLink to="/evenements" class="link">Changer</RouterLink>
  </p>
</template>

<style scoped>
.line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0 14px;
}
span {
  overflow-wrap: anywhere;
}
.link {
  min-width: 44px;
  color: var(--on-chrome);
}
</style>
