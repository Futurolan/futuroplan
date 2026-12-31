<script setup lang="ts">
defineProps<{ title: string; tall?: boolean }>()
defineEmits<{ close: [] }>()
</script>

<template>
  <section class="sheet" :class="{ tall }" :aria-label="title">
    <header>
      <h2>{{ title }}</h2>
      <button type="button" class="close" aria-label="Fermer" @click="$emit('close')">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" /></svg>
      </button>
    </header>
    <div class="content"><slot /></div>
  </section>
</template>

<style scoped>
/* Within reach of the thumb, above the navigation bar. */
.sheet {
  position: fixed;
  z-index: 20;
  inset: auto 0 calc(60px + env(safe-area-inset-bottom));
  display: flex;
  flex-direction: column;
  max-width: 640px;
  max-height: 62vh;
  margin: 0 auto;
  border: 1px solid var(--border-soft);
  border-bottom: 0;
  border-radius: 14px 14px 0 0;
  background: var(--surface);
  box-shadow: 0 -4px 24px rgb(0 0 0 / 25%);
}
.sheet.tall {
  top: 8px;
  max-height: none;
}
header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 4px 0 14px;
}
h2 {
  margin: 0;
}
.close {
  width: 44px;
  height: 44px;
  padding: 10px;
  border: 0;
  background: none;
  color: var(--text);
  cursor: pointer;
}
.close svg {
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
}
.content {
  flex: 1;
  min-height: 0;
  padding: 4px 14px 14px;
  overflow-y: auto;
  overscroll-behavior: contain;
}
/* On a computer: beside the plan, which stays usable. */
@media (min-width: 900px) {
  .sheet,
  .sheet.tall {
    inset: 56px auto calc(72px + env(safe-area-inset-bottom)) 12px;
    width: 380px;
    max-height: none;
    border-bottom: 1px solid var(--border-soft);
    border-radius: 14px;
  }
  .sheet:not(.tall) {
    top: auto;
    max-height: 80vh;
  }
}
</style>
