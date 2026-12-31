<script setup lang="ts">
import { ref, useId } from 'vue'

defineProps<{ label: string; autocomplete: 'current-password' | 'new-password'; hint?: string }>()
const model = defineModel<string>({ required: true })
const visible = ref(false)
const id = useId()
</script>

<template>
  <div class="field">
    <label :for="id">{{ label }}</label>
    <div class="row">
      <input
        :id="id"
        v-model="model"
        :type="visible ? 'text' : 'password'"
        :autocomplete="autocomplete"
        :aria-describedby="hint ? id + '-hint' : undefined"
        autocapitalize="none"
        spellcheck="false"
        maxlength="200"
        required
      />
      <button type="button" class="button" :aria-pressed="visible" @click="visible = !visible">
        {{ visible ? 'Masquer' : 'Afficher' }}
      </button>
    </div>
    <small v-if="hint" :id="id + '-hint'">{{ hint }}</small>
  </div>
</template>

<style scoped>
.row {
  display: flex;
  gap: 8px;
}
input {
  flex: 1;
  min-width: 0;
}
</style>
