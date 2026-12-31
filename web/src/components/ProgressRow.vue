<script setup lang="ts">
defineProps<{ name: string; total: number; up: number; down: number; spare?: number }>()
</script>

<!-- How many of the devices of a plan or a role are online. -->
<template>
  <li class="progress">
    <div class="names"><strong>{{ name }}</strong><span v-if="down" class="lost">{{ down }} en panne</span></div>
    <div class="bar" aria-hidden="true"><span :style="{ width: `${total ? (up / total) * 100 : 0}%` }"></span></div>
    <small>{{ total }} posé{{ total > 1 ? 's' : '' }} · {{ up }} en ligne<template v-if="spare"> · {{ spare }} en spare</template></small>
  </li>
</template>

<style scoped>
.progress {
  padding: 10px 0;
}
.names {
  display: flex;
  justify-content: space-between;
  gap: 10px;
}
.lost {
  color: var(--down);
  font-weight: 600;
}
.bar {
  height: 10px;
  margin: 6px 0;
  overflow: hidden;
  border-radius: 5px;
  background: var(--border-soft);
}
.bar span {
  display: block;
  height: 100%;
  background: var(--up);
}
</style>
