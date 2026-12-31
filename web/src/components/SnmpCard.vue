<script setup lang="ts">
import { computed } from 'vue'
import { speedText, type SNMP } from '../snmp'
import { moment, type Device } from '../state'
import { duration, now } from '../status'

/** What a device says by SNMP. */
const props = defineProps<{ snmp: NonNullable<SNMP>; device: Device }>()
const reading = computed(() => props.snmp.reading)
const model = computed(() => [reading.value?.vendor, reading.value?.model].filter(Boolean).join(' '))
const active = computed(() => reading.value?.ports.filter((p) => p.up).length ?? 0)
</script>

<template>
  <section aria-label="SNMP">
    <h3>SNMP</h3>
    <p v-if="snmp.error" class="message warning">{{ snmp.error }}<template v-if="reading"> Dernière lecture : {{ moment(reading.at) }}.</template></p>
    <p v-else-if="!reading" class="soft">Pas encore lu.</p>
    <template v-if="reading">
      <dl :class="{ old: snmp.error }">
        <dt>Nom annoncé</dt><dd>{{ reading.name || 'aucun' }}</dd>
        <template v-if="model && model !== [device.vendor, device.model].filter(Boolean).join(' ')"><dt>Modèle lu</dt><dd>{{ model }}</dd></template>
        <template v-if="reading.serial"><dt>N° de série</dt><dd>{{ reading.serial }}</dd></template>
        <dt>Démarré</dt><dd>depuis {{ duration(reading.startedAt, snmp.error ? Date.parse(reading.at) : now) }}</dd>
      </dl>
      <details v-if="reading.ports.length">
        <summary>{{ active }} port{{ active > 1 ? 's' : '' }} actif{{ active > 1 ? 's' : '' }} sur {{ reading.ports.length }}</summary>
        <ul class="plain scroll">
          <li v-for="p in reading.ports" :key="p.name" :class="{ soft: !p.up }">
            <span>{{ p.name }}<small v-if="p.alias">{{ p.alias }}</small></span>
            <span>{{ p.up ? `actif${p.speed ? `, ${speedText(p.speed)}` : ''}` : p.enabled ? 'inactif' : 'désactivé' }}</span>
          </li>
        </ul>
        <p class="soft">Lu à {{ moment(reading.at) }}.</p>
      </details>
    </template>
  </section>
</template>

<style scoped>
section {
  margin: 0 0 14px;
  padding-top: 8px;
  border-top: 1px solid var(--border-soft);
}
h3 {
  margin: 0 0 4px;
  font-size: 1rem;
}
dl {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 4px 14px;
  margin: 0;
}
dt {
  color: var(--text-soft);
}
dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.old {
  opacity: 0.6;
}
summary {
  min-height: 44px;
  padding: 10px 0;
  font-weight: 600;
  cursor: pointer;
}
.scroll {
  max-height: 40vh;
  overflow-y: auto;
}
li {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 0;
  border-bottom: 1px solid var(--border-soft);
}
li small {
  display: block;
}
</style>
