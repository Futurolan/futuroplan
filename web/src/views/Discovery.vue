<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import DeviceMark from '../components/DeviceMark.vue'
import { portText } from '../links'
import { can } from '../session'
import { fieldNames, type Discovery } from '../snmp'
import { activeEvent, devices, moment, refresh, state, type Device } from '../state'
import { useTask } from '../useTask'

const router = useRouter()
const found = ref<Discovery | null>(null)
/** What the person changed: everything new is selected, but not what someone deleted. */
const flipped = ref(new Set<string>())
const loading = useTask()
const task = useTask()
const undoable = ref(0)

async function read() {
  found.value = await api<Discovery>('GET', '/discovery')
}
const load = () => loading.run(read)
// Without an active event nothing is supervised: there is nothing to ask for.
watch(() => activeEvent.value?.id, (id) => id && load(), { immediate: true })
const timer = setInterval(() => activeEvent.value && document.visibilityState === 'visible' && !task.busy.value && load(), 10_000)
onBeforeUnmount(() => clearInterval(timer))

const byId = computed(() => new Map(devices.value.map((d) => [d.id, d])))
const name = (id: number) => byId.value.get(id)?.name ?? 'équipement inconnu'
const elsewhere = computed(() => found.value !== null && found.value.eventId !== 0 && found.value.eventId !== state.value?.eventId)

interface Item {
  key: string
  kind: 'links' | 'fields'
  title: string
  detail: string
  /** Not selected at first. */
  off?: boolean
}
const groups = computed((): { title: string; hint: string; items: Item[] }[] => {
  const f = found.value
  if (!f) return []
  const link = (l: Discovery['links'][number]) => ({
    key: l.key,
    kind: 'links' as const,
    title: `${name(l.a.deviceId)} – ${name(l.b.deviceId)}`,
    detail: `${portText(l.a)} → ${portText(l.b)}`,
  })
  return [
    { title: 'Nouveaux liens', hint: 'Vus par LLDP, absents de l’application.', items: f.links.filter((l) => l.linkId === 0).map(link) },
    { title: 'Ports à compléter', hint: 'Un lien saisi sans ses ports, que LLDP connaît. Ce qui a été saisi ne change pas.', items: f.links.filter((l) => l.linkId !== 0).map(link) },
    {
      title: 'Inventaire à compléter',
      hint: 'Seuls les champs vides sont remplis.',
      items: f.fields.map((v) => ({ key: v.key, kind: 'fields' as const, title: name(v.deviceId), detail: `${fieldNames[v.field]} : ${v.value}` })),
    },
    {
      title: 'Liens supprimés',
      hint: 'Quelqu’un les a supprimés, mais LLDP voit toujours le câble. Ils ne reviennent que si tu les acceptes.',
      items: (f.refused ?? []).map((l) => ({ ...link(l), off: true })),
    },
  ].filter((g) => g.items.length > 0)
})
const selected = (i: Item) => flipped.value.has(i.key) === (i.off ?? false)
const chosen = computed(() => groups.value.flatMap((g) => g.items).filter(selected))
function toggle(items: Item[], on: boolean) {
  const next = new Set(flipped.value)
  for (const i of items) {
    if (on === (i.off ?? false)) next.add(i.key)
    else next.delete(i.key)
  }
  flipped.value = next
}
const count = (items: Item[]) => items.filter(selected).length

function accept() {
  undoable.value = 0
  const keys = (kind: 'links' | 'fields') => chosen.value.filter((i) => i.kind === kind).map((i) => i.key)
  return task.run(async () => {
    const a = await api<{ operation: number; skipped: number }>('POST', '/discovery/accept', { links: keys('links'), fields: keys('fields') })
    undoable.value = a.operation
    await Promise.all([refresh(), read()])
    return a.skipped ? `Enregistré, sauf ${a.skipped} qui n’étai${a.skipped > 1 ? 'ent' : 't'} plus d'actualité.` : 'Enregistré.'
  })
}
function remove(id: number) {
  undoable.value = 0
  return task.run(async () => {
    undoable.value = (await api<{ operation: number }>('DELETE', `/links/${id}`)).operation
    await Promise.all([refresh(), read()])
    return 'Lien supprimé.'
  })
}
function undo() {
  const id = undoable.value
  undoable.value = 0
  return task.run(async () => {
    await api('POST', `/operations/${id}/undo`)
    await Promise.all([refresh(), read()])
    return 'Annulé.'
  })
}
function scan() {
  return task.run(async () => {
    await api('POST', '/discovery/scan', {})
    return 'Lecture demandée. Le résultat arrive dans la minute.'
  })
}
const open = (d: Device | undefined) => d && router.push(d.deployment?.planId ? { path: '/', query: { device: d.id } } : { path: '/equipements', query: { device: d.id } })
const plural = (n: number, one: string, many = one + 's') => `${n} ${n > 1 ? many : one}`
</script>

<template>
  <h1>Découverte</h1>
  <p class="soft">Ce que les équipements disent d'eux-mêmes (SNMP) et de leurs voisins (LLDP). Les liens vus par LLDP se créent tout seuls. Ce que quelqu'un a saisi n'est jamais modifié sans accord.</p>
  <p v-if="loading.error.value" class="message error" role="alert">{{ loading.error.value }}</p>
  <p v-if="state && !activeEvent">Aucun événement actif pour le moment.</p>
  <template v-else-if="found">
    <section class="card" aria-labelledby="t-read">
      <h2 id="t-read">Lecture</h2>
      <p v-if="found.asked === 0" class="message warning">
        Aucun équipement n'est interrogé. {{ can('administrator') ? 'Règle' : 'Un administrateur doit régler' }} la communauté SNMP dans la page Système de l'instance locale.
      </p>
      <template v-else>
        <p>
          <strong>{{ plural(found.read, 'équipement lu', 'équipements lus') }}</strong> sur {{ found.asked }}<template v-if="found.waiting">, {{ found.waiting }} en attente ou sans réponse au ping</template>.
          <small v-if="found.oldest" class="block">Lecture la plus ancienne : {{ moment(found.oldest) }}. Chacun est relu toutes les 5 minutes.</small>
        </p>
        <p v-if="elsewhere" class="message warning">Tu regardes un autre événement. La découverte concerne toujours l'événement actif.</p>
        <details v-if="found.failing.length">
          <summary>{{ plural(found.failing.length, 'équipement ne répond', 'équipements ne répondent') }} pas en SNMP</summary>
          <ul class="plain scroll">
            <li v-for="f in found.failing" :key="f.deviceId"><button type="button" class="link item" @click="open(byId.get(f.deviceId))"><span>{{ name(f.deviceId) }}<small>{{ f.error }}</small></span></button></li>
          </ul>
        </details>
        <details v-if="found.noLldp.length">
          <summary>{{ plural(found.noLldp.length, 'équipement', 'équipements') }} sans LLDP</summary>
          <p class="soft">Leurs voisins ne peuvent pas être vus depuis eux. Sur un switch Cisco, LLDP s'active avec « lldp run ».</p>
          <ul class="plain scroll">
            <li v-for="id in found.noLldp" :key="id"><button type="button" class="link item" @click="open(byId.get(id))">{{ name(id) }}</button></li>
          </ul>
        </details>
        <button type="button" class="button" :disabled="task.busy.value" @click="scan">Relire maintenant</button>
      </template>
    </section>

    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div v-if="task.done.value" class="message success" role="status">
      {{ task.done.value }} <button v-if="undoable" type="button" class="link" @click="undo">Annuler</button>
    </div>

    <section v-for="g in groups" :key="g.title" class="card" :aria-label="g.title">
      <h2>{{ g.title }} ({{ g.items.length }})</h2>
      <p class="soft">{{ g.hint }}</p>
      <label class="check"><input type="checkbox" :checked="count(g.items) === g.items.length" :indeterminate="count(g.items) > 0 && count(g.items) < g.items.length" @change="toggle(g.items, ($event.target as HTMLInputElement).checked)" /> Tout sélectionner</label>
      <ul class="plain scroll">
        <li v-for="i in g.items" :key="i.key">
          <label class="check item"><input type="checkbox" :checked="selected(i)" @change="toggle([i], ($event.target as HTMLInputElement).checked)" /><span>{{ i.title }}<small>{{ i.detail }}</small></span></label>
        </li>
      </ul>
    </section>
    <div v-if="groups.length" class="accept"><button v-if="chosen.length" type="button" class="button primary" :disabled="task.busy.value" @click="accept">Accepter la sélection ({{ chosen.length }})</button></div>
    <p v-else-if="found.read > 0 && !found.lost?.length && !found.differences.length" class="message success">Les liens et l'inventaire correspondent à ce que les équipements annoncent.</p>

    <section v-if="found.lost?.length" class="card" aria-label="Liens à vérifier">
      <h2>Liens à vérifier ({{ found.lost.length }})</h2>
      <p class="soft">LLDP ne les confirme pas. Ils sont gardés, pour ne pas perdre un câblage à cause d'une panne. Supprime ceux dont le câble n'est plus là.</p>
      <ul class="plain scroll">
        <li v-for="l in found.lost" :key="l.linkId" class="lost">
          <button type="button" class="link item" @click="open(byId.get(l.deviceId))"><DeviceMark v-if="byId.get(l.deviceId)" :device="byId.get(l.deviceId)!" /><span><small>{{ l.message }}</small></span></button>
          <button type="button" class="button small" :disabled="task.busy.value" :aria-label="`Supprimer ce lien : ${l.message}`" @click="remove(l.linkId)">Supprimer</button>
        </li>
      </ul>
    </section>
    <section v-if="found.differences.length" class="card" aria-label="À vérifier sur place">
      <h2>À vérifier sur place ({{ found.differences.length }})</h2>
      <p class="soft">L'application ne corrige pas ce qui a été saisi.</p>
      <ul class="plain scroll">
        <li v-for="d in found.differences" :key="d.deviceId + d.message">
          <button type="button" class="link item" @click="open(byId.get(d.deviceId))"><DeviceMark v-if="byId.get(d.deviceId)" :device="byId.get(d.deviceId)!" /><span>{{ name(d.deviceId) }}<small>{{ d.message }}</small></span></button>
        </li>
      </ul>
    </section>
    <section v-if="found.strangers.length" class="card" aria-label="Voisins non placés ou inconnus">
      <h2>Voisins non placés ou inconnus ({{ found.strangers.length }})</h2>
      <ul class="plain scroll">
        <li v-for="(s, i) in found.strangers" :key="i">
          <button type="button" class="link item" @click="open(byId.get(s.knownId || s.deviceId))">
            <span>{{ s.name || s.mac || 'Sans nom' }}<small>sur {{ name(s.deviceId) }}, {{ portText(s) }}<template v-if="s.knownId"> · dans l'inventaire, mais non placé</template><template v-else-if="s.description"> · {{ s.description }}</template></small></span>
          </button>
        </li>
      </ul>
    </section>
  </template>
</template>

<style scoped>
.lost {
  display: flex;
  align-items: center;
  gap: 8px;
}
.lost .button {
  flex: none;
}
.item {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-height: 48px;
  margin: 0;
  color: var(--text);
  font-weight: 400;
  text-align: left;
  overflow-wrap: anywhere;
}
.item small,
.block {
  display: block;
}
.item > span {
  min-width: 0;
}
.item > input {
  flex: none;
}
li + li {
  border-top: 1px solid var(--border-soft);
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
/* Always within reach of the thumb, above the navigation bar. */
.accept {
  position: sticky;
  bottom: calc(64px + env(safe-area-inset-bottom));
  z-index: 1;
  margin-bottom: 12px;
}
.accept .button {
  width: 100%;
}
</style>
