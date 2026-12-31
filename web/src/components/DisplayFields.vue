<script setup lang="ts">
import { computed } from 'vue'
import type { DisplaySettings } from '../displays'
import { plans } from '../state'

/** What a screen shows. */
const settings = defineModel<DisplaySettings>({ required: true })
defineProps<{ /** Tells the fields of two screens apart. */ name: string }>()

const grouped = computed({ get: () => !settings.value.separate, set: (v) => (settings.value.separate = !v) })

function toggle(id: number) {
  const now = settings.value.plans
  settings.value.plans = now.includes(id) ? now.filter((p) => p !== id) : [...now, id]
}
</script>

<template>
  <fieldset v-if="plans.length > 1" class="group">
    <legend>Plans</legend>
    <label v-for="p in plans" :key="p.id" class="check"><input type="checkbox" :checked="settings.plans.includes(p.id)" @change="toggle(p.id)" /> {{ p.name }}</label>
    <p class="soft">Aucun coché : tous les plans, à tour de rôle. Un seul : plan fixe.</p>
  </fieldset>
  <div class="columns">
    <div class="field">
      <label :for="`${name}-seconds`">Secondes par plan</label>
      <input :id="`${name}-seconds`" v-model.number="settings.seconds" type="number" inputmode="numeric" min="5" max="600" required />
    </div>
    <div class="field">
      <label :for="`${name}-theme`">Thème</label>
      <select :id="`${name}-theme`" v-model="settings.theme">
        <option value="auto">Automatique</option>
        <option value="light">Clair</option>
        <option value="dark">Sombre</option>
      </select>
    </div>
  </div>
  <label class="check"><input v-model="settings.links" type="checkbox" /> Montrer les liens</label>
  <label class="check"><input v-model="grouped" type="checkbox" /><span>Regrouper les équipements proches<small>Sinon, tous sont affichés, même s'ils se chevauchent.</small></span></label>
  <label class="check"><input v-model="settings.ips" type="checkbox" /><span>Montrer les adresses IP<small>À éviter si le public voit l'écran.</small></span></label>
</template>

<style scoped>
.group {
  margin: 0 0 12px;
  padding: 0;
  border: 0;
}
.group p {
  margin: 0;
}
small {
  display: block;
}
</style>
