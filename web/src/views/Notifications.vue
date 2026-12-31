<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from '../api'
import InstallSteps from '../components/InstallSteps.vue'
import { accepted, subscribe, support, unsubscribe, type Preferences, type Push } from '../push'
import { can, isMirror, session } from '../session'
import { currentEvent, moment, plans, state } from '../state'
import { useTask } from '../useTask'

const push = ref<Push | null>(null)
const able = ref(support())
/** Both the server and this browser agree. */
const active = ref(false)
const loading = useTask()
function show(p: Push) {
  push.value = p
  able.value = support()
}
onMounted(() => {
  if (!isMirror.value) return
  void loading.run(async () => {
    show(await api<Push>('GET', '/push'))
    active.value = Boolean(push.value?.subscribed) && (await accepted())
  })
})

const device = useTask()
function enable() {
  return device.run(async () => {
    try {
      show(await subscribe(push.value?.key ?? ''))
      active.value = true
    } finally {
      able.value = support()
    }
    return 'Notifications activées sur cet appareil.'
  })
}
function disable() {
  return device.run(async () => {
    show(await unsubscribe())
    active.value = false
    return 'Notifications désactivées sur cet appareil.'
  })
}
function test() {
  return device.run(async () => {
    await api('POST', '/push/test')
    return 'Notification envoyée. Elle arrive en quelques secondes.'
  })
}

const saving = useTask()
function save(change: Partial<Preferences>) {
  const p = push.value
  if (!p) return
  return saving.run(async () => {
    show(await api<Push>('PUT', '/push/preferences', { ...p.preferences, ...change }))
  })
}
/** Adds a value to a list, or removes it. */
const toggled = <T,>(list: T[], value: T) => (list.includes(value) ? list.filter((x) => x !== value) : [...list, value])
const mutedUntil = computed(() => {
  const until = push.value?.preferences.mutedUntil
  return until && Date.parse(until) > Date.now() ? until : ''
})
const mute = (hours: number) => save({ mutedUntil: hours ? new Date(Date.now() + hours * 3600_000).toISOString() : null })
</script>

<template>
  <h1>Notifications</h1>

  <template v-if="!isMirror">
    <p>Les notifications des pannes viennent de l'instance en ligne : elles arrivent même hors du réseau de la LAN.</p>
    <section class="card">
      <template v-if="session?.onlineUrl">
        <p>Ouvre-la sur ton téléphone, avec le même compte qu'ici, puis active les notifications.</p>
        <a class="button primary as-link" :href="`${session.onlineUrl}/notifications`">Ouvrir l'instance en ligne</a>
      </template>
      <template v-else>
        <p>Aucune instance en ligne n'est reliée pour le moment.</p>
        <RouterLink v-if="can('administrator')" class="button primary as-link" to="/en-ligne">Relier l'instance en ligne</RouterLink>
        <p v-else class="last">Un administrateur doit d'abord la relier.</p>
      </template>
    </section>
  </template>

  <template v-else>
    <p v-if="loading.error.value" class="message error" role="alert">{{ loading.error.value }}</p>
    <section v-if="push" class="card" aria-labelledby="t-device">
      <h2 id="t-device">Cet appareil</h2>
      <template v-if="able === 'home-screen'">
        <p>Sur iPhone et iPad, les notifications demandent d'installer l'application :</p>
        <InstallSteps />
        <p>Reviens ensuite sur cette page, dans l'application installée.</p>
      </template>
      <p v-else-if="able === 'none'">Ce navigateur ne reçoit pas de notifications. Essaie avec Chrome, Firefox, Edge ou Safari, à jour et hors navigation privée.</p>
      <p v-else-if="able === 'refused'" class="message warning">
        Les notifications de ce site sont bloquées dans ce navigateur. Autorise-les dans les réglages du site, puis recharge cette page.
      </p>
      <template v-else>
        <p>{{ active ? 'Les notifications sont activées.' : 'Les notifications ne sont pas activées.' }}</p>
        <div class="wrap">
          <button v-if="!active" type="button" class="button primary" :disabled="device.busy.value" @click="enable">Activer les notifications</button>
          <template v-else>
            <button type="button" class="button" :disabled="device.busy.value" @click="test">Envoyer un essai</button>
            <button type="button" class="button" :disabled="device.busy.value" @click="disable">Désactiver</button>
          </template>
        </div>
      </template>
      <p v-if="device.error.value" class="message error result" role="alert">{{ device.error.value }}</p>
      <p v-if="device.done.value" class="message success result" role="status">{{ device.done.value }}</p>
    </section>

    <template v-if="push">
      <p class="soft">Les réglages suivants valent pour tous les appareils de ton compte.</p>
      <p v-if="saving.error.value" class="message error" role="alert">{{ saving.error.value }}</p>
      <section class="card" aria-labelledby="t-mute">
        <h2 id="t-mute">Pause</h2>
        <template v-if="mutedUntil">
          <p class="message warning">Aucune notification jusqu'à {{ moment(mutedUntil) }}, même en production.</p>
          <button type="button" class="button" :disabled="saving.busy.value" @click="mute(0)">Reprendre maintenant</button>
        </template>
        <div v-else class="wrap">
          <button v-for="h in [1, 3, 8]" :key="h" type="button" class="button small" :disabled="saving.busy.value" @click="mute(h)">Pendant {{ h }} h</button>
        </div>
      </section>
      <fieldset class="card" :disabled="saving.busy.value">
        <legend>Types d'équipements</legend>
        <label v-for="t in state?.types" :key="t.key" class="check">
          <input type="checkbox" :checked="!push.preferences.mutedTypes.includes(t.key)" @change="save({ mutedTypes: toggled(push.preferences.mutedTypes, t.key) })" /> {{ t.name }}
        </label>
      </fieldset>
      <fieldset v-if="plans.length" class="card" :disabled="saving.busy.value">
        <legend>Plans de {{ currentEvent?.name }}</legend>
        <label v-for="p in plans" :key="p.id" class="check">
          <input type="checkbox" :checked="!push.preferences.mutedPlans.includes(p.id)" @change="save({ mutedPlans: toggled(push.preferences.mutedPlans, p.id) })" /> {{ p.name }}
        </label>
      </fieldset>
    </template>

    <section class="card soft">
      <h2>Quand es-tu prévenu ?</h2>
      <ul>
        <li>Seulement en exploitation. Au montage, les pannes se voient sur le plan.</li>
        <li>Une seule notification par panne, avec le nombre d'équipements qu'elle coupe, puis une au retour.</li>
        <li>Pendant la production, elle est marquée « PRODUCTION » et rappelée après 10 minutes si la panne dure.</li>
        <li>Si le site ne donne plus de nouvelles depuis 3 minutes.</li>
      </ul>
    </section>
  </template>
</template>

<style scoped>
ul {
  margin: 0;
  padding-left: 22px;
}
li {
  margin-bottom: 6px;
}
.as-link {
  display: inline-flex;
  align-items: center;
  text-decoration: none;
}
.result {
  margin-top: 12px;
}
.last {
  margin: 0;
}
</style>
