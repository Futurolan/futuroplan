<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { alerts, outages } from '../state'

const links = [
  { to: '/', label: 'Plan', icon: 'M9 4 3 6.5v13.5l6-2.5 6 2.5 6-2.5V4l-6 2.5zM9 4v13.5M15 6.5V20' },
  { to: '/suivi', label: 'Suivi', icon: 'M3 12h4l3-7 4 14 3-7h4' },
  { to: '/equipements', label: 'Équipements', icon: 'M3 5h18v5H3zM3 14h18v5H3zM7 7.5h.01M7 16.5h.01' },
  { to: '/menu', label: 'Menu', icon: 'M4 6h16M4 12h16M4 18h16' },
]
const route = useRoute()
// One outage counts once, whatever it makes unreachable.
const total = computed(() => alerts.value.length || outages.value.length)
// The other pages are reached from the menu.
const current = (to: string) => route.path === to || (to === '/menu' && !links.some((l) => l.to === route.path))
</script>

<template>
  <nav aria-label="Navigation principale">
    <strong class="name" aria-hidden="true">FuturoPLAN</strong>
    <RouterLink v-for="l in links" :key="l.to" :to="l.to" :class="{ current: current(l.to) }">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="l.icon" /></svg>
      {{ l.label }}
      <!-- The total of the event, whatever the page. -->
      <span v-if="l.to === '/suivi' && total" class="badge"><span class="spoken">, </span>{{ total }}<span class="spoken"> en panne</span></span>
    </RouterLink>
  </nav>
</template>

<style scoped>
/* At the bottom, within reach of the thumb. */
nav {
  position: fixed;
  z-index: 30;
  inset: auto 0 0;
  display: flex;
  justify-content: center;
  gap: 2px;
  height: var(--nav-bottom);
  padding: 6px 6px calc(6px + env(safe-area-inset-bottom));
  background: var(--chrome);
}
a {
  position: relative;
  flex: 1 1 0;
  max-width: 140px;
  min-height: 54px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  border-radius: 12px;
  color: var(--on-chrome);
  font-size: 0.8125rem;
  line-height: 1.2;
  text-decoration: none;
}
a.current {
  background: var(--on-chrome);
  color: var(--chrome);
  font-weight: 700;
}
a:focus-visible {
  outline-color: var(--on-chrome);
  outline-offset: -5px;
}
a.current:focus-visible {
  outline-color: var(--chrome);
}
.name {
  display: none;
}
.badge {
  position: absolute;
  top: 2px;
  left: calc(50% + 6px);
  min-width: 20px;
  padding: 0 5px;
  border-radius: 10px;
  background: var(--down);
  color: var(--on-down);
  font-size: 0.8125rem;
  font-weight: 700;
  line-height: 20px;
  text-align: center;
}
svg {
  width: 24px;
  height: 24px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
}
/* At the top on a computer. */
@media (min-width: 900px) {
  nav {
    position: sticky;
    top: 0;
    flex: none;
    align-items: center;
    justify-content: flex-start;
    gap: 6px;
    height: var(--nav-top);
    padding: 0 18px;
  }
  .name {
    display: block;
    margin-right: 14px;
    color: var(--on-chrome);
    font-size: 1.375rem;
    font-stretch: 118%;
  }
  a {
    flex: none;
    flex-direction: row;
    gap: 8px;
    max-width: none;
    min-height: 44px;
    padding: 0 14px;
    font-size: 1rem;
  }
  .badge {
    position: static;
  }
}
</style>
