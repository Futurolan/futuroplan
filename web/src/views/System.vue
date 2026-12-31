<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, type System } from '../api'
import { formatDate, timeZones } from '../format'
import RulesFields from '../components/RulesFields.vue'
import { loadSession, session } from '../session'
import { change, state } from '../state'
import { clockGap } from '../status'
import { useTask } from '../useTask'

const system = ref<System | null>(null)
const loading = useTask()
onMounted(() =>
  loading.run(async () => {
    system.value = await api<System>('GET', '/system')
  }),
)

const zone = ref(session.value?.timezone ?? 'Europe/Paris')
const zones = computed(() => timeZones(zone.value))
const saving = useTask()
function save() {
  return saving.run(async () => {
    await api('PUT', '/settings/timezone', { timezone: zone.value })
    await loadSession()
    return 'Fuseau horaire enregistré.'
  })
}
const rules = ref({ interval: 10, failures: 3, successes: 2 })
watch(() => state.value !== null, () => state.value && (rules.value = { ...state.value.rules }), { immediate: true })
const checking = useTask()
function saveRules() {
  return checking.run(async () => {
    await change('PUT', '/settings/monitoring', rules.value)
    return 'Réglages enregistrés.'
  })
}
const patience = ref(5)
watch(() => state.value !== null, () => state.value && (patience.value = state.value.patience), { immediate: true })
const waiting = useTask()
function savePatience() {
  return waiting.run(async () => {
    await change('PUT', '/settings/patience', { minutes: patience.value })
    return 'Délai enregistré.'
  })
}
const community = ref('')
const reading = useTask()
function saveCommunity(value: string) {
  return reading.run(async () => {
    await change('PUT', '/settings/snmp', { community: value })
    community.value = ''
    return value ? 'Communauté enregistrée. La lecture commence.' : 'Communauté effacée.'
  })
}
/** Longest time between an outage and its display. */
const delay = computed(() => rules.value.interval * rules.value.failures + 2)
const percent = new Intl.NumberFormat('fr-FR', { style: 'percent' })
</script>

<template>
  <h1>Système</h1>
  <p v-if="loading.error.value" class="message error" role="alert">{{ loading.error.value }}</p>
  <section v-if="system" class="card">
    <h2>État du serveur</h2>
    <dl>
      <dt>Heure du serveur</dt>
      <dd>
        {{ formatDate(system.now) }}
        <small v-if="Math.abs(clockGap) > 60_000">(écart de {{ Math.round(Math.abs(clockGap) / 60_000) }} min avec cet appareil)</small>
      </dd>
      <dt>Dernière copie de sécurité</dt>
      <dd>{{ system.lastBackup ? formatDate(system.lastBackup) : 'aucune pour le moment' }}</dd>
      <dt>Disque libre</dt>
      <dd>{{ percent.format(system.diskFree) }}</dd>
      <dt>Version</dt>
      <dd>{{ system.version }}</dd>
    </dl>
    <p class="soft">Une copie est faite toutes les 15 minutes si des données ont changé.</p>
  </section>
  <form class="card" @submit.prevent="saveRules">
    <h2>Supervision</h2>
    <p class="soft">Valeurs par défaut des contrôles. Un éditeur peut les changer pour un équipement, depuis sa fiche.</p>
    <RulesFields v-model="rules" />
    <p v-if="delay" class="soft">Avec ces réglages, une panne est affichée en {{ delay }} secondes au plus.</p>
    <p v-if="checking.error.value" class="message error" role="alert">{{ checking.error.value }}</p>
    <p v-if="checking.done.value" class="message success" role="status">{{ checking.done.value }}</p>
    <button class="button primary" :disabled="checking.busy.value">Enregistrer</button>
  </form>
  <form class="card" @submit.prevent="saveCommunity(community)">
    <h2>SNMP</h2>
    <p class="soft">L'application lit les switches et les firewalls, en SNMP v2c : ports, trafic et voisins LLDP. Elle ne modifie jamais leur configuration. Une autre communauté peut être donnée à un équipement depuis sa fiche.</p>
    <p v-if="state?.snmp?.lost" class="message warning">Une communauté enregistrée ne peut plus être lue. Saisis-la de nouveau, ici ou dans la fiche des équipements qui ont la leur.</p>
    <div class="field">
      <label for="community">Communauté par défaut, en lecture seule</label>
      <input id="community" v-model="community" type="password" maxlength="100" autocomplete="new-password" :placeholder="state?.snmp?.default ? 'déjà enregistrée' : 'aucune'" />
      <small>Elle est chiffrée, n'est plus jamais affichée et ne part jamais vers l'instance en ligne.</small>
    </div>
    <p v-if="reading.error.value" class="message error" role="alert">{{ reading.error.value }}</p>
    <p v-if="reading.done.value" class="message success" role="status">{{ reading.done.value }}</p>
    <div class="wrap">
      <button class="button primary" :disabled="reading.busy.value || !community">Enregistrer</button>
      <button v-if="state?.snmp?.default" type="button" class="button" :disabled="reading.busy.value" @click="saveCommunity('')">Effacer</button>
    </div>
  </form>
  <form class="card" @submit.prevent="savePatience">
    <h2>Délai après l'arrivée de l'amont</h2>
    <div class="field">
      <label for="patience">Minutes laissées à un équipement pour démarrer</label>
      <input id="patience" v-model.number="patience" type="number" inputmode="numeric" min="1" max="60" required />
    </div>
    <p class="soft">Compté à partir du moment où l'équipement auquel il est relié répond. Au montage, un équipement resté muet passe alors dans « À vérifier ». Après une coupure, il passe d'injoignable à en panne.</p>
    <p v-if="waiting.error.value" class="message error" role="alert">{{ waiting.error.value }}</p>
    <p v-if="waiting.done.value" class="message success" role="status">{{ waiting.done.value }}</p>
    <button class="button primary" :disabled="waiting.busy.value">Enregistrer</button>
  </form>
  <form class="card" @submit.prevent="save">
    <h2>Fuseau horaire</h2>
    <div class="field">
      <label for="zone">Toutes les heures sont affichées dans ce fuseau</label>
      <select id="zone" v-model="zone">
        <option v-for="z in zones" :key="z">{{ z }}</option>
      </select>
    </div>
    <p v-if="saving.error.value" class="message error" role="alert">{{ saving.error.value }}</p>
    <p v-if="saving.done.value" class="message success" role="status">{{ saving.done.value }}</p>
    <button class="button primary" :disabled="saving.busy.value">Enregistrer</button>
  </form>
</template>

<style scoped>
dl {
  margin: 0;
}
dt {
  color: var(--text-soft);
  font-size: 0.875rem;
}
dd {
  margin: 0 0 10px;
}
</style>
