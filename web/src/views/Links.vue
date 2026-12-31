<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import DeviceMark from '../components/DeviceMark.vue'
import EventLine from '../components/EventLine.vue'
import LinksImport from '../components/LinksImport.vue'
import { byName, inUse, search } from '../devices'
import { withoutPath } from '../links'
import { can, canLocally } from '../session'
import { change, currentEvent, devices, refresh, state, type Device } from '../state'
import { useTask } from '../useTask'

const router = useRouter()
const links = computed(() => state.value?.links ?? [])
const roots = computed(() => devices.value.filter((d) => d.deployment?.root).sort(byName))
const lost = computed(() => (state.value && roots.value.length ? withoutPath(state.value).sort(byName) : []))

const query = ref('')
const limit = ref(50)
watch(query, () => (limit.value = 50))
const rows = computed(() => {
  const byId = new Map(devices.value.map((d) => [d.id, d]))
  const found = new Set(search(devices.value, query.value).map((d) => d.id))
  return links.value
    .flatMap((l) => {
      const a = byId.get(l.a.deviceId)
      const b = byId.get(l.b.deviceId)
      return a && b && (found.has(a.id) || found.has(b.id)) ? [{ id: l.id, a, b, portA: l.a.port, portB: l.b.port }] : []
    })
    .sort((x, y) => byName(x.a, y.a) || byName(x.b, y.b))
})
const open = (d: Device) => router.push(d.deployment?.planId ? { path: '/', query: { device: d.id } } : { path: '/equipements', query: { device: d.id } })

const task = useTask()
const undoable = ref(0)
function remove(id: number, name: string) {
  undoable.value = 0
  return task.run(async () => {
    undoable.value = (await change('DELETE', `/links/${id}`)).operation
    return `Lien supprimé : ${name}.`
  })
}
function undo() {
  const id = undoable.value
  undoable.value = 0
  return task.run(async () => {
    await api('POST', `/operations/${id}/undo`)
    await refresh()
    return 'Annulé.'
  })
}
</script>

<template>
  <h1>Liens</h1>
  <EventLine />
  <p v-if="!currentEvent">Aucun événement pour le moment.</p>
  <template v-else>
    <section class="card" aria-labelledby="t-roots">
      <h2 id="t-roots">Raccordement du serveur</h2>
      <p v-if="roots.length === 0" class="message warning">
        Aucun équipement n'est indiqué comme raccordé au serveur. Tant que c'est le cas, une panne d'un switch affiche tout ce qui est derrière en panne, au lieu d'injoignable.
      </p>
      <ul v-else class="plain">
        <li v-for="d in roots" :key="d.id"><button type="button" class="link item" @click="open(d)"><DeviceMark :device="d" />{{ d.name }}</button></li>
      </ul>
      <p v-for="d in roots.filter((r) => !inUse(r))" :key="d.id" class="message warning">
        {{ d.name }} n'est pas placé sur un plan, donc pas surveillé. S'il tombe en panne, ce qui est relié à lui s'affiche en panne, sans dire que la cause est là.
      </p>
      <p class="soft">{{ !can('administrator') ? 'Un administrateur le choisit dans la fiche de l’équipement.' : roots.length ? 'Pour le changer, ouvre cette fiche et décoche « Le serveur est raccordé ici ».' : 'Se choisit dans la fiche de l’équipement : « Le serveur est raccordé ici ».' }}</p>
      <details v-if="lost.length">
        <summary>{{ lost.length }} équipement{{ lost.length > 1 ? 's' : '' }} sans chemin connu vers le serveur</summary>
        <p class="soft">Chacun compte comme une panne à part entière s'il ne répond plus.</p>
        <ul class="plain scroll">
          <li v-for="d in lost" :key="d.id"><button type="button" class="link item" @click="open(d)"><DeviceMark :device="d" />{{ d.name }}</button></li>
        </ul>
      </details>
    </section>

    <LinksImport v-if="canLocally('editor')" />

    <h2>{{ links.length }} lien{{ links.length > 1 ? 's' : '' }}</h2>
    <p class="soft">Pour en ajouter un : fiche d'un équipement, « Relier à… ». Pour plusieurs d'un coup : page Équipements, « Sélectionner ».</p>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div v-if="task.done.value" class="message success" role="status">
      {{ task.done.value }} <button v-if="undoable" type="button" class="link" @click="undo">Annuler</button>
    </div>
    <template v-if="links.length">
      <div class="field"><input v-model="query" type="search" placeholder="Nom ou numéro" aria-label="Chercher un lien" autocapitalize="none" autocomplete="off" spellcheck="false" /></div>
      <ul class="plain card list">
        <li v-for="l in rows.slice(0, limit)" :key="l.id">
          <div class="ends">
            <button v-for="e in [{ d: l.a, port: l.portA }, { d: l.b, port: l.portB }]" :key="e.d.id" type="button" class="link item" @click="open(e.d)">
              <DeviceMark :device="e.d" /><span>{{ e.d.name }}<small v-if="e.port">{{ e.port }}</small></span>
            </button>
          </div>
          <button v-if="can('editor')" type="button" class="remove" :aria-label="`Supprimer le lien ${l.a.name} – ${l.b.name}`" :disabled="task.busy.value" @click="remove(l.id, `${l.a.name} – ${l.b.name}`)">
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5" /></svg>
          </button>
        </li>
      </ul>
      <p v-if="rows.length === 0">Aucun lien ne correspond.</p>
      <button v-if="rows.length > limit" type="button" class="button" @click="limit += 100">Afficher la suite</button>
    </template>
  </template>
</template>

<style scoped>
.item {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  color: var(--text);
  font-weight: 400;
  overflow-wrap: anywhere;
}
.item small {
  display: block;
}
.list {
  padding: 0 0 0 12px;
}
.list > li {
  display: flex;
  align-items: center;
  padding: 4px 0;
}
.list > li + li {
  border-top: 1px solid var(--border-soft);
}
.ends {
  flex: 1;
  min-width: 0;
}
@media (min-width: 600px) {
  .ends {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
}
.remove {
  flex: none;
  width: 44px;
  height: 44px;
  padding: 11px;
  border: 0;
  background: none;
  color: var(--danger);
  cursor: pointer;
}
.remove svg {
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.scroll {
  max-height: 46vh;
  overflow-y: auto;
}
summary {
  min-height: 44px;
  padding: 10px 0;
  font-weight: 600;
  cursor: pointer;
}
</style>
