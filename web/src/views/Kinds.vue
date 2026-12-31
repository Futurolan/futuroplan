<script setup lang="ts">
import { ref } from 'vue'
import DeviceIcon from '../components/DeviceIcon.vue'
import { confirm } from '../confirm'
import { icons } from '../icons'
import { change, state } from '../state'
import { useTask } from '../useTask'

const task = useTask()
/** Role or type being changed: r3, tswitch, or new. */
const editing = ref('')
const name = ref('')
const icon = ref('generic')

function edit(key: string, currentName: string, currentIcon: string) {
  editing.value = key
  name.value = currentName
  icon.value = currentIcon
  task.error.value = ''
}
async function save() {
  const key = editing.value
  const ok = await task.run(() => {
    if (key.startsWith('t')) return change('PUT', `/device-types/${key.slice(1)}`, { icon: icon.value })
    const body = { name: name.value, icon: icon.value }
    return key === 'new' ? change('POST', '/device-roles', body) : change('PUT', `/device-roles/${key.slice(1)}`, body)
  })
  if (ok) editing.value = ''
}
async function remove() {
  if (!(await confirm({ title: `Supprimer le rôle ${name.value} ?`, text: "C'est possible seulement si aucun équipement ne l'utilise.", yes: 'Supprimer', danger: true }))) return
  if (await task.run(() => change('DELETE', `/device-roles/${editing.value.slice(1)}`))) editing.value = ''
}
</script>

<template>
  <h1>Rôles et icônes</h1>
  <p>L'icône d'un équipement est celle de son rôle ou, sans rôle, celle de son type.</p>
  <form v-if="editing" class="card" @submit.prevent="save">
    <h2>{{ editing === 'new' ? 'Nouveau rôle' : name }}</h2>
    <div v-if="!editing.startsWith('t')" class="field"><label for="k-name">Nom</label><input id="k-name" v-model="name" maxlength="60" autocomplete="off" required /></div>
    <fieldset>
      <legend>Icône</legend>
      <div class="wrap">
        <label v-for="(i, key) in icons" :key="key" class="icon" :class="{ chosen: icon === key }" :title="i.label">
          <input v-model="icon" type="radio" name="icon" :value="key" :aria-label="i.label" /><DeviceIcon :name="String(key)" />
        </label>
      </div>
    </fieldset>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div class="wrap">
      <button class="button primary" :disabled="task.busy.value">Enregistrer</button>
      <button type="button" class="button" @click="editing = ''">Annuler</button>
      <button v-if="editing.startsWith('r')" type="button" class="button danger" @click="remove">Supprimer</button>
    </div>
  </form>
  <section class="card">
    <h2>Rôles</h2>
    <button v-for="r in state?.roles" :key="r.id" type="button" class="link item" @click="edit(`r${r.id}`, r.name, r.icon)"><DeviceIcon :name="r.icon" />{{ r.name }}</button>
    <button type="button" class="button small" @click="edit('new', '', 'generic')">Ajouter un rôle</button>
  </section>
  <section class="card">
    <h2>Types</h2>
    <button v-for="t in state?.types" :key="t.key" type="button" class="link item" @click="edit(`t${t.key}`, t.name, t.icon)"><DeviceIcon :name="t.icon" />{{ t.name }}</button>
  </section>
</template>

<style scoped>
fieldset {
  margin: 0 0 12px;
  padding: 0;
  border: 0;
}
.icon {
  position: relative;
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--bg);
  cursor: pointer;
}
.icon.chosen {
  border: 3px solid var(--accent);
}
.icon input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  opacity: 0;
  cursor: pointer;
}
.icon:focus-within {
  outline: 3px solid var(--accent);
  outline-offset: 2px;
}
.icon :deep(.device-icon) {
  width: 26px;
  height: 26px;
}
.item {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  color: var(--text);
  font-weight: 400;
}
</style>
