<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import DisplayFields from '../components/DisplayFields.vue'
import { confirm } from '../confirm'
import { defaults, type Display } from '../displays'
import { formatDate } from '../format'
import { errorMessage, isMirror } from '../session'
import { change, plans, state } from '../state'
import { useTask } from '../useTask'

const list = ref<Display[] | null>(null)
const failure = ref('')
async function read() {
  try {
    list.value = await api<Display[]>('GET', '/displays')
    failure.value = ''
  } catch (e) {
    failure.value = errorMessage(e)
  }
}
onMounted(read)
watch(() => state.value?.revision, read)
// Whether a screen is on does not change the data.
const timer = setInterval(read, 10_000)
onBeforeUnmount(() => clearInterval(timer))

const address = location.origin + '/tv'
const task = useTask()
const adding = ref(false)
const blank = () => ({ code: '', name: '', settings: defaults() })
const draft = ref(blank())
async function add() {
  const ok = await task.run(async () => {
    await change('POST', '/displays', draft.value)
    await read()
    return `${draft.value.name} est associée.`
  })
  if (!ok) return
  adding.value = false
  draft.value = blank()
}

const editing = ref(0)
const fields = ref({ name: '', settings: defaults() })
function edit(d: Display) {
  editing.value = d.id
  fields.value = { name: d.name, settings: { ...d.settings, plans: d.settings.plans.filter((id) => plans.value.some((p) => p.id === id)) } }
}
function save() {
  return task.run(async () => {
    await change('PATCH', `/displays/${editing.value}`, fields.value)
    await read()
    editing.value = 0
    return 'Réglages enregistrés. La TV les applique aussitôt.'
  })
}
async function remove(d: Display) {
  const ok = await confirm({ title: `Dissocier ${d.name} ?`, text: 'Elle n’affichera plus rien et montrera un nouveau code.', yes: 'Dissocier', danger: true })
  if (!ok) return
  await task.run(async () => {
    await change('DELETE', `/displays/${d.id}`)
    await read()
    return `${d.name} est dissociée.`
  })
}
function summary(d: Display): string {
  const s = d.settings
  const names = plans.value.filter((p) => s.plans.includes(p.id)).map((p) => p.name)
  const what = names.length === 1 ? names[0] : `${names.length ? names.join(', ') : 'tous les plans'}, ${s.seconds} s chacun`
  return [what, s.links ? 'avec les liens' : 'sans les liens', ...(s.separate ? ['sans regroupement'] : []), s.ips ? 'IP visibles' : 'IP masquées'].join(' · ')
}
</script>

<template>
  <h1>TV d'affichage</h1>
  <p v-if="failure || task.error.value" class="message error" role="alert">{{ task.error.value || failure }}</p>
  <p v-if="task.done.value" class="message success" role="status">{{ task.done.value }}</p>

  <button v-if="!adding" type="button" class="button primary add" @click="adding = true">Associer une TV</button>
  <form v-else class="card" @submit.prevent="add">
    <h2>Associer une TV</h2>
    <p v-if="isMirror">Dans le navigateur de la TV, ouvre l'adresse de l'instance locale suivie de <strong>/tv</strong>, par exemple <span class="address">http://192.168.1.10:8080/tv</span>. Elle affiche un code à 6 chiffres.</p>
    <p v-else>Dans le navigateur de la TV, ouvre <strong class="address">{{ address }}</strong>. Elle affiche un code à 6 chiffres.</p>
    <div class="columns">
      <div class="field"><label for="d-code">Code</label><input id="d-code" v-model="draft.code" inputmode="numeric" autocomplete="off" maxlength="7" required /></div>
      <div class="field"><label for="d-name">Nom de la TV</label><input id="d-name" v-model="draft.name" placeholder="Régie" maxlength="60" autocomplete="off" required /></div>
    </div>
    <DisplayFields v-model="draft.settings" name="new" />
    <div class="actions">
      <button class="button primary" :disabled="task.busy.value">Associer</button>
      <button type="button" class="button" @click="adding = false">Annuler</button>
    </div>
  </form>

  <section v-for="d in list" :key="d.id" class="card" :aria-label="d.name">
    <form v-if="editing === d.id" @submit.prevent="save">
      <div class="field"><label :for="`d-${d.id}`">Nom</label><input :id="`d-${d.id}`" v-model="fields.name" maxlength="60" required /></div>
      <DisplayFields v-model="fields.settings" :name="`f${d.id}`" />
      <div class="actions"><button class="button primary" :disabled="task.busy.value">Enregistrer</button><button type="button" class="button" @click="editing = 0">Annuler</button></div>
    </form>
    <template v-else>
      <h2>{{ d.name }}</h2>
      <p>
        <strong v-if="failure" class="off">? État inconnu</strong>
        <strong v-else :class="d.online ? 'on' : 'off'">{{ d.online ? '● Connectée' : '○ Hors ligne' }}</strong>
        <small>{{ summary(d) }}</small>
        <small>Associée par {{ d.createdBy }}, {{ formatDate(d.createdAt) }}</small>
      </p>
      <div class="wrap">
        <button type="button" class="button small" @click="edit(d)">Régler</button>
        <button type="button" class="button small danger" @click="remove(d)">Dissocier</button>
      </div>
    </template>
  </section>
  <p v-if="list?.length === 0" class="soft">Aucune TV associée pour le moment.</p>
  <p class="soft">Une TV associée montre les plans et les pannes, sans compte ni mot de passe. Elle ne peut rien modifier.</p>
</template>

<style scoped>
.add {
  margin-bottom: 14px;
}
.address {
  overflow-wrap: anywhere;
}
small {
  display: block;
}
.on {
  color: var(--up);
}
.off {
  color: var(--text-soft);
}
</style>
