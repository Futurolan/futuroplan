<script setup lang="ts">
import { computed, ref } from 'vue'
import { api } from '../api'
import EventLine from '../components/EventLine.vue'
import { confirm } from '../confirm'
import { formatDate } from '../format'
import { can } from '../session'
import { addBlankPlan, blankName, change, currentEvent, isBlank, plans, refresh, state, versionOf, viewEvent, type Plan, type PlanVersion } from '../state'
import { useTask } from '../useTask'

interface Upload {
  token: string
  kind: 'pdf' | 'image'
  pages: { number: number; width: number; height: number }[]
}

const task = useTask()
const undoable = ref(0)
function act(fn: () => Promise<unknown>) {
  undoable.value = 0
  return task.run(fn)
}

// A file is sent first, then its pages are chosen.
const target = ref<Plan | null>(null)
const upload = ref<Upload | null>(null)
const fileName = ref('')
const names = ref<Record<number, string>>({})
const sending = ref(false)
/** Event that receives the new plans. */
const eventId = ref(0)

async function send(e: Event, plan: Plan | null) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  target.value = plan
  upload.value = null
  sending.value = true
  eventId.value = currentEvent.value?.id ?? 0
  await act(async () => {
    const u = await api<Upload>('POST', '/uploads', file)
    fileName.value = file.name
    const [only] = u.pages
    if (plan && u.pages.length === 1 && only) {
      await replace(plan, u, only.number)
      return
    }
    names.value = plan ? {} : Object.fromEntries(u.pages.map((p) => [p.number, u.pages.length === 1 ? file.name.replace(/\.\w+$/, '') : '']))
    upload.value = u
  })
  sending.value = false
  input.value = '' // the same file can be chosen again
}
async function replace(plan: Plan, u: Upload, page: number) {
  await change('POST', `/plans/${plan.id}/versions`, { upload: u.token, fileName: fileName.value, page })
  upload.value = null
}
function choosePage(page: number) {
  const plan = target.value
  const u = upload.value
  return plan && u ? act(() => replace(plan, u, page)) : undefined
}
const kept = computed(() => upload.value?.pages.filter((p) => names.value[p.number]?.trim()) ?? [])
function create() {
  return act(async () => {
    for (const p of kept.value) {
      await change('POST', '/plans', { upload: upload.value?.token, fileName: fileName.value, page: p.number, name: names.value[p.number] }, eventId.value)
      names.value[p.number] = ''
    }
    upload.value = null
    const chosen = state.value?.events.find((e) => e.id === eventId.value)
    if (!chosen || chosen.id === currentEvent.value?.id) return
    await viewEvent(chosen)
    return `Plan ajouté à ${chosen.name}, affiché ci-dessous.`
  })
}

const blank = ref<string | null>(null)
function createBlank() {
  return act(async () => {
    const chosen = blank.value ?? ''
    await addBlankPlan(chosen)
    blank.value = null
    return `Plan ${chosen.trim()} ajouté.`
  })
}

// Existing plans
const editing = ref(0)
const name = ref('')
function rename(p: Plan) {
  return act(async () => {
    await change('PATCH', `/plans/${p.id}`, { name: name.value, crop: p.crop })
    editing.value = 0
  })
}
function move(i: number, by: number) {
  const ids = plans.value.map((p) => p.id)
  const [id] = ids.splice(i, 1)
  if (id !== undefined) ids.splice(i + by, 0, id)
  return act(() => change('PUT', '/plans/order', { ids }))
}
async function restore(p: Plan, v: PlanVersion) {
  if (!(await confirm({ title: `Revenir à ${v.fileName} ?`, text: 'Les positions des équipements ne changent pas.', yes: 'Revenir à ce plan' }))) return
  await act(async () => {
    undoable.value = (await change('POST', `/plans/${p.id}/versions/${v.id}/publish`)).operation
    return `${p.name} : ${v.fileName} est affiché.`
  })
}
function discard(p: Plan, v: PlanVersion) {
  return act(() => change('DELETE', `/plans/${p.id}/versions/${v.id}`))
}
async function remove(p: Plan) {
  const ok = await confirm({
    title: `Supprimer le plan ${p.name} ?`,
    text: 'Les équipements placés dessus redeviennent des spares. Tu pourras annuler pendant 30 jours.',
    yes: 'Supprimer',
    danger: true,
  })
  if (!ok) return
  await act(async () => {
    undoable.value = (await change('DELETE', `/plans/${p.id}`)).operation
    return `Plan ${p.name} supprimé.`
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
const waiting = (p: Plan) => p.versions.filter((v) => !v.published)
const older = (p: Plan) => p.versions.filter((v) => v.published && v.id !== p.versionId)
</script>

<template>
  <h1>Plans</h1>
  <EventLine />
  <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
  <div v-if="task.done.value" class="message success" role="status">
    {{ task.done.value }} <button v-if="undoable" type="button" class="link" @click="undo">Annuler cette action</button>
  </div>
  <p v-if="sending" class="message warning" role="status">Envoi du fichier…</p>
  <p v-if="!currentEvent">Crée d'abord un événement.</p>

  <section v-if="upload" class="card">
    <h2>{{ target ? `Page à utiliser pour ${target.name}` : 'Pages à garder' }}</h2>
    <div v-if="!target" class="field">
      <label for="plan-event">Événement</label>
      <select id="plan-event" v-model="eventId">
        <option v-for="e in state?.events" :key="e.id" :value="e.id">{{ e.name }}{{ e.active ? ' (actif)' : '' }}</option>
      </select>
    </div>
    <p v-if="!target">Donne un nom aux pages à garder, laisse les autres vides.</p>
    <div v-for="p in upload.pages" :key="p.number" class="pages">
      <!-- With its size, so that the button below does not move when it arrives. -->
      <img :width="p.width" :height="p.height" :src="`/api/uploads/${upload.token}/pages/${p.number}`" :alt="`Page ${p.number}`" />
      <button v-if="target" type="button" class="button" @click="choosePage(p.number)">Utiliser la page {{ p.number }}</button>
      <div v-else class="field">
        <label :for="`page-${p.number}`">Nom du plan, page {{ p.number }}</label>
        <input :id="`page-${p.number}`" v-model="names[p.number]" placeholder="Halls 1 et 2" maxlength="60" autocomplete="off" />
      </div>
    </div>
    <div class="actions">
      <button v-if="!target" type="button" class="button primary" :disabled="kept.length === 0 || task.busy.value" @click="create">Créer {{ kept.length > 1 ? `${kept.length} plans` : 'le plan' }}</button>
      <button type="button" class="button" @click="upload = null">Annuler</button>
    </div>
  </section>

  <section v-for="(p, i) in plans" :key="p.id" class="card" :aria-label="p.name">
    <form v-if="editing === p.id" @submit.prevent="rename(p)">
      <div class="field"><label :for="`name-${p.id}`">Nom</label><input :id="`name-${p.id}`" v-model="name" maxlength="60" required /></div>
      <div class="actions"><button class="button primary">Enregistrer</button><button type="button" class="button" @click="editing = 0">Annuler</button></div>
    </form>
    <template v-else>
      <h2>{{ p.name }}</h2>
      <p v-if="isBlank(versionOf(p))" class="soft">Sans fond de carte, créé le {{ formatDate(versionOf(p)?.createdAt ?? '') }} par {{ versionOf(p)?.createdBy }}</p>
      <p v-else-if="p.versionId" class="soft">{{ versionOf(p)?.fileName }}, importé le {{ formatDate(versionOf(p)?.createdAt ?? '') }} par {{ versionOf(p)?.createdBy }}</p>
    </template>

    <div v-for="v in waiting(p)" :key="v.id" class="message" :class="v.status === 'failed' ? 'error' : 'warning'">
      <p v-if="v.status === 'converting'" role="status">{{ v.fileName }} : conversion en cours. {{ v.step }}</p>
      <p v-else-if="v.status === 'failed'">{{ v.fileName }} : la conversion a échoué.</p>
      <p v-else><strong>{{ v.fileName }}</strong> est prêt. L'ancien plan reste affiché jusqu'à ta validation.</p>
      <div class="wrap">
        <RouterLink v-if="v.status === 'ready'" class="button small as-link" :to="{ path: '/', query: { plan: p.id, version: v.id } }">Voir l'aperçu</RouterLink>
        <button type="button" class="button small" @click="discard(p, v)">Abandonner</button>
      </div>
    </div>

    <div class="wrap">
      <label v-if="p.versionId" class="button small file">{{ isBlank(versionOf(p)) ? 'Mettre un fond de carte' : 'Remplacer le plan' }}<input type="file" accept=".pdf,.png,.jpg,.jpeg" @change="send($event, p)" /></label>
      <RouterLink v-if="p.versionId" class="button small as-link" :to="{ path: '/', query: { plan: p.id, frame: '' } }">Choisir la zone affichée</RouterLink>
      <button type="button" class="button small" @click="((editing = p.id), (name = p.name))">Renommer</button>
      <button v-if="i > 0" type="button" class="button small" :aria-label="`Monter ${p.name}`" @click="move(i, -1)">Monter</button>
      <button v-if="i < plans.length - 1" type="button" class="button small" :aria-label="`Descendre ${p.name}`" @click="move(i, 1)">Descendre</button>
      <button v-if="can('administrator')" type="button" class="button small danger" @click="remove(p)">Supprimer</button>
    </div>

    <details v-if="older(p).length">
      <summary>{{ older(p).length }} version{{ older(p).length > 1 ? 's' : '' }} précédente{{ older(p).length > 1 ? 's' : '' }}</summary>
      <div v-for="v in older(p)" :key="v.id" class="version">
        <span>{{ v.fileName }}<small>{{ formatDate(v.createdAt) }}, {{ v.createdBy }}</small></span>
        <button type="button" class="button small" @click="restore(p, v)">Revenir à ce plan</button>
      </div>
    </details>
  </section>

  <form v-if="blank !== null" class="card" @submit.prevent="createBlank">
    <h2>Nouveau plan vide</h2>
    <div class="field"><label for="blank-name">Nom</label><input id="blank-name" v-model="blank" maxlength="60" autocomplete="off" required /></div>
    <p class="soft">Une page blanche au format A3, pour placer des équipements sans fond de carte. Tu pourras y mettre un fond plus tard.</p>
    <div class="actions"><button class="button primary" :disabled="task.busy.value">Ajouter</button><button type="button" class="button" @click="blank = null">Annuler</button></div>
  </form>
  <div v-else-if="currentEvent && !upload" class="wrap">
    <label class="button primary file">Importer un plan<input type="file" accept=".pdf,.png,.jpg,.jpeg" @change="send($event, null)" /></label>
    <button type="button" class="button" @click="blank = blankName">Ajouter un plan vide</button>
  </div>
  <p class="soft hint">PDF, PNG ou JPEG, 100 Mo au plus. Un plan de remplacement doit garder la même origine et la même échelle.</p>
</template>

<style scoped>
.file {
  position: relative;
  display: inline-flex;
  align-items: center;
  overflow: hidden;
}
.file input {
  position: absolute;
  inset: 0;
  height: 100%;
  opacity: 0;
  cursor: pointer;
}
.file:focus-within {
  outline: 3px solid var(--accent);
  outline-offset: 2px;
}
.hint {
  margin-top: 10px;
}
.pages {
  margin-bottom: 16px;
}
.pages img {
  display: block;
  width: 100%;
  height: auto;
  margin-bottom: 8px;
  border: 1px solid var(--border-soft);
  border-radius: 6px;
  /* Plans are drawn on white, whatever the theme. */
  background: var(--paper);
}
.version {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 0;
  border-top: 1px solid var(--border-soft);
  overflow-wrap: anywhere;
}
.version small {
  display: block;
}
summary {
  min-height: 44px;
  padding: 10px 0;
  cursor: pointer;
}
.as-link {
  display: inline-flex;
  align-items: center;
  text-decoration: none;
}
</style>
