<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { question } from '../confirm'

const dialog = ref<HTMLDialogElement>()
watch(question, async (q) => {
  await nextTick()
  if (q) dialog.value?.showModal()
})
</script>

<template>
  <dialog v-if="question" ref="dialog" aria-labelledby="question" @cancel.prevent="question.answer(false)">
    <h2 id="question">{{ question.title }}</h2>
    <p>{{ question.text }}</p>
    <div class="actions">
      <button type="button" class="button" :class="question.danger ? 'danger' : 'primary'" @click="question.answer(true)">{{ question.yes }}</button>
      <button type="button" class="button" @click="question.answer(false)">Annuler</button>
    </div>
  </dialog>
</template>

<style scoped>
dialog {
  width: min(420px, calc(100vw - 24px));
  padding: 16px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--surface);
  color: var(--text);
}
dialog::backdrop {
  background: rgb(0 0 0 / 50%);
}
p {
  margin: 0 0 16px;
}
</style>
