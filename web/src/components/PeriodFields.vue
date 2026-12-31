<script setup lang="ts">
import { session } from '../session'

const start = defineModel<string>('start', { required: true })
const end = defineModel<string>('end', { required: true })
</script>

<template>
  <fieldset>
    <legend>Période de production (facultatif)</legend>
    <p class="soft">Les heures où une panne compte le plus. Heures de {{ session?.timezone }}.</p>
    <div class="field"><label>Début <input v-model="start" type="datetime-local" /></label></div>
    <div class="field"><label>Fin <input v-model="end" type="datetime-local" :min="start" /></label></div>
    <button v-if="start || end" type="button" class="link" @click="((start = ''), (end = ''))">Retirer la période</button>
  </fieldset>
</template>

<style scoped>
fieldset {
  min-width: 0;
  margin: 0 0 14px;
  padding: 0;
  border: 0;
}
</style>
