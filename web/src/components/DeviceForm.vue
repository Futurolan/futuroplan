<script setup lang="ts">
import { ref, useId } from 'vue'
import { change, state, type Device, type Fields } from '../state'
import { useTask } from '../useTask'

/** Creates a device, or changes the one given. */
const props = defineProps<{ device?: Device; name?: string }>()
const emit = defineEmits<{ saved: [id: number, name: string]; cancel: [] }>()

const id = useId()
const d = props.device
const fields = ref<Fields>({
  name: d?.name ?? props.name ?? '',
  type: d?.type ?? 'switch',
  roleId: d?.roleId ?? 0,
  vendor: d?.vendor ?? '',
  model: d?.model ?? '',
  mac: d?.mac ?? '',
  ip: d?.ip ?? '',
})
/** Until then, its usual address counts. */
const placed = Boolean(d?.deployment?.planId)
const eventIp = ref(d?.deployment?.ip ?? '')
const { busy, error, run } = useTask()

async function save() {
  let saved = d?.id ?? 0
  const ok = await run(async () => {
    if (d) {
      await change('PATCH', `/devices/${d.id}`, { ...fields.value, eventIp: placed ? eventIp.value : null })
    } else {
      const { ids } = await change<{ ids: number[] }>('POST', '/devices', fields.value)
      saved = ids[0] ?? 0
    }
  })
  if (ok) emit('saved', saved, fields.value.name)
}
</script>

<template>
  <form @submit.prevent="save">
    <div class="field">
      <label :for="id + 'name'">Nom complet</label>
      <input :id="id + 'name'" v-model="fields.name" autocapitalize="none" autocomplete="off" spellcheck="false" maxlength="80" required />
    </div>
    <div class="columns">
      <div class="field">
        <label :for="id + 'type'">Type</label>
        <select :id="id + 'type'" v-model="fields.type">
          <option v-for="t in state?.types" :key="t.key" :value="t.key">{{ t.name }}</option>
        </select>
      </div>
      <div class="field">
        <label :for="id + 'role'">Rôle</label>
        <select :id="id + 'role'" v-model="fields.roleId">
          <option :value="0">Aucun</option>
          <option v-for="r in state?.roles" :key="r.id" :value="r.id">{{ r.name }}</option>
        </select>
      </div>
      <div class="field">
        <label :for="id + 'vendor'">Marque</label>
        <input :id="id + 'vendor'" v-model="fields.vendor" autocomplete="off" maxlength="80" />
      </div>
      <div class="field">
        <label :for="id + 'model'">Modèle</label>
        <input :id="id + 'model'" v-model="fields.model" autocomplete="off" maxlength="80" />
      </div>
      <div class="field">
        <label :for="id + 'ip'">IP habituelle</label>
        <input :id="id + 'ip'" v-model="fields.ip" autocomplete="off" autocapitalize="none" spellcheck="false" />
      </div>
      <div v-if="placed" class="field">
        <label :for="id + 'eventip'">IP dans l'événement</label>
        <input :id="id + 'eventip'" v-model="eventIp" autocomplete="off" autocapitalize="none" spellcheck="false" />
      </div>
      <div class="field">
        <label :for="id + 'mac'">Adresse MAC</label>
        <input :id="id + 'mac'" v-model="fields.mac" autocomplete="off" autocapitalize="none" spellcheck="false" />
      </div>
    </div>
    <p v-if="placed" class="soft">Changer l'IP habituelle ne change pas celle de l'événement en cours.</p>
    <p v-if="error" class="message error" role="alert">{{ error }}</p>
    <div class="actions">
      <button class="button primary" :disabled="busy">{{ d ? 'Enregistrer' : 'Créer' }}</button>
      <button type="button" class="button" @click="$emit('cancel')">Annuler</button>
    </div>
  </form>
</template>
