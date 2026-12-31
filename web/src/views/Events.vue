<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { confirm } from '../confirm'
import { formatDate, toLocalInput } from '../format'
import { canLocally } from '../session'
import { change, currentEvent, refresh, state, viewEvent, type LanEvent } from '../state'
import PeriodFields from '../components/PeriodFields.vue'
import { useTask } from '../useTask'

const router = useRouter()
const task = useTask()
const undoable = ref(0)
function act(fn: () => Promise<unknown>) {
  undoable.value = 0
  return task.run(fn)
}

const adding = ref(false)
const blank = () => ({ name: '', from: 0, plans: true, positions: false, links: true, productionStart: '', productionEnd: '' })
const draft = ref(blank())
async function create() {
  const ok = await act(async () => {
    const d = draft.value
    await change('POST', '/events', { ...d, plans: d.from !== 0 && d.plans, positions: d.from !== 0 && d.plans && d.positions, links: d.from !== 0 && d.links })
    return `${d.name} créé.`
  })
  if (!ok) return
  adding.value = false
  draft.value = blank()
}

const editing = ref(0)
const fields = ref({ name: '', productionStart: '', productionEnd: '' })
function edit(e: LanEvent) {
  editing.value = e.id
  fields.value = { name: e.name, productionStart: toLocalInput(e.productionStart), productionEnd: toLocalInput(e.productionEnd) }
}
function save(e: LanEvent) {
  return act(async () => {
    await change('PATCH', `/events/${e.id}`, fields.value)
    editing.value = 0
  })
}
async function consult(e: LanEvent) {
  await viewEvent(e)
  await router.push('/')
}
async function activate(e: LanEvent) {
  const ok = await confirm({ title: `Activer ${e.name} ?`, text: 'C’est lui qui sera supervisé. Tout le monde verra ses plans et ses équipements à la place de ceux de l’événement actuel.', yes: 'Activer' })
  if (ok) await act(() => change('POST', `/events/${e.id}/activate`))
}
async function remove(e: LanEvent) {
  const ok = await confirm({
    title: `Supprimer ${e.name} ?`,
    text: `Ses ${e.plans} plans et ${e.placed} positions seront supprimés. L'inventaire reste. Tu pourras annuler pendant 30 jours.`,
    yes: 'Supprimer',
    danger: true,
  })
  if (!ok) return
  await act(async () => {
    undoable.value = (await change('DELETE', `/events/${e.id}`)).operation
    return `${e.name} supprimé.`
  })
}
function undo() {
  const id = undoable.value
  return act(async () => {
    await api('POST', `/operations/${id}/undo`)
    await refresh()
    return 'Annulé.'
  })
}
</script>

<template>
  <h1>Événements</h1>
  <p class="soft">L'événement actif est celui que tout le monde voit par défaut. Consulter un autre événement ne change l'affichage que pour toi.</p>
  <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
  <div v-if="task.done.value" class="message success" role="status">
    {{ task.done.value }} <button v-if="undoable" type="button" class="link" @click="undo">Annuler cette action</button>
  </div>

  <button v-if="canLocally('administrator') && !adding" type="button" class="button primary add" @click="adding = true">Créer un événement</button>
  <form v-else-if="adding" class="card" @submit.prevent="create">
    <h2>Nouvel événement</h2>
    <div class="field"><label for="e-name">Nom</label><input id="e-name" v-model="draft.name" placeholder="LAN 2030" maxlength="60" autocomplete="off" required /></div>
    <PeriodFields v-model:start="draft.productionStart" v-model:end="draft.productionEnd" />
    <div v-if="state?.events.length" class="field">
      <label for="e-from">Partir d'un événement précédent</label>
      <select id="e-from" v-model="draft.from">
        <option :value="0">Non, événement vide</option>
        <option v-for="e in state.events" :key="e.id" :value="e.id">{{ e.name }}</option>
      </select>
    </div>
    <template v-if="draft.from">
      <label class="check"><input v-model="draft.plans" type="checkbox" /> Reprendre ses plans</label>
      <label v-if="draft.plans" class="check"><input v-model="draft.positions" type="checkbox" /> Et les positions des équipements</label>
      <label class="check"><input v-model="draft.links" type="checkbox" /> Reprendre les liens entre équipements</label>
    </template>
    <div class="actions">
      <button class="button primary" :disabled="task.busy.value">Créer</button>
      <button type="button" class="button" @click="adding = false">Annuler</button>
    </div>
  </form>

  <section v-for="e in state?.events" :key="e.id" class="card" :aria-label="e.name">
    <form v-if="editing === e.id" @submit.prevent="save(e)">
      <div class="field"><label :for="`e-${e.id}`">Nom</label><input :id="`e-${e.id}`" v-model="fields.name" maxlength="60" required /></div>
      <PeriodFields v-model:start="fields.productionStart" v-model:end="fields.productionEnd" />
      <div class="actions"><button class="button primary">Enregistrer</button><button type="button" class="button" @click="editing = 0">Annuler</button></div>
    </form>
    <template v-else>
      <h2>{{ e.name }}<template v-if="e.active"> · actif</template></h2>
      <p class="soft">{{ e.plans }} plan{{ e.plans > 1 ? 's' : '' }}, {{ e.placed }} équipement{{ e.placed > 1 ? 's' : '' }} placé{{ e.placed > 1 ? 's' : '' }}</p>
      <p v-if="e.productionStart && e.productionEnd" class="soft">Production du {{ formatDate(e.productionStart) }} au {{ formatDate(e.productionEnd) }}</p>
      <div class="wrap">
        <button type="button" class="button small" @click="consult(e)">{{ e.id === currentEvent?.id ? 'Voir le plan' : 'Consulter' }}</button>
        <template v-if="canLocally('administrator')">
          <button v-if="!e.active" type="button" class="button small" @click="activate(e)">Activer</button>
          <button type="button" class="button small" @click="edit(e)">Modifier</button>
          <button v-if="!e.active" type="button" class="button small danger" @click="remove(e)">Supprimer</button>
        </template>
      </div>
    </template>
  </section>
</template>

<style scoped>
.add {
  margin-bottom: 14px;
}
</style>
