<script setup lang="ts">
import { computed, ref } from 'vue'
import { change, state } from '../state'
import { useTask } from '../useTask'

const emit = defineEmits<{ saved: [count: number]; cancel: [] }>()
const fields = ref({ name: '', type: 'switch', roleId: 0, vendor: '', model: '', first: 1, last: 10, digits: 3 })
const { busy, error, run } = useTask()

const example = computed(() => {
  const { name, first, last, digits } = fields.value
  const full = (n: number) => name.trim() + String(n || 0).padStart(digits || 1, '0')
  return `${full(first)} à ${full(last)}`
})
async function save() {
  let count = 0
  const ok = await run(async () => {
    const made = await change<{ ids: number[] }>('POST', '/devices/series', fields.value)
    count = made.ids.length
  })
  if (ok) emit('saved', count)
}
</script>

<template>
  <form @submit.prevent="save">
    <div class="field">
      <label for="s-name">Début du nom</label>
      <input id="s-name" v-model="fields.name" placeholder="TV-" autocapitalize="none" autocomplete="off" spellcheck="false" maxlength="70" required />
      <small v-if="fields.name">{{ example }}</small>
    </div>
    <div class="three">
      <div class="field"><label for="s-first">Du n°</label><input id="s-first" v-model.number="fields.first" type="number" min="0" required /></div>
      <div class="field"><label for="s-last">Au n°</label><input id="s-last" v-model.number="fields.last" type="number" min="0" required /></div>
      <div class="field"><label for="s-digits">Chiffres</label><input id="s-digits" v-model.number="fields.digits" type="number" min="1" max="6" required /></div>
    </div>
    <div class="columns">
      <div class="field">
        <label for="s-type">Type</label>
        <select id="s-type" v-model="fields.type"><option v-for="t in state?.types" :key="t.key" :value="t.key">{{ t.name }}</option></select>
      </div>
      <div class="field">
        <label for="s-role">Rôle</label>
        <select id="s-role" v-model="fields.roleId">
          <option :value="0">Aucun</option>
          <option v-for="r in state?.roles" :key="r.id" :value="r.id">{{ r.name }}</option>
        </select>
      </div>
      <div class="field"><label for="s-vendor">Marque</label><input id="s-vendor" v-model="fields.vendor" autocomplete="off" /></div>
      <div class="field"><label for="s-model">Modèle</label><input id="s-model" v-model="fields.model" autocomplete="off" /></div>
    </div>
    <p class="soft">Les adresses IP ne sont jamais déduites du numéro : ajoute-les ensuite, par import ou sur chaque fiche.</p>
    <p v-if="error" class="message error" role="alert">{{ error }}</p>
    <div class="actions">
      <button class="button primary" :disabled="busy">Créer la série</button>
      <button type="button" class="button" @click="$emit('cancel')">Annuler</button>
    </div>
  </form>
</template>

<style scoped>
.three {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr;
  gap: 0 10px;
}
</style>
