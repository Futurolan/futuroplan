<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { api } from '../api'
import { confirm } from '../confirm'
import { loadSession } from '../session'
import { moment } from '../state'
import { useTask } from '../useTask'

interface Info {
  url: string
  connected: boolean
  lastAt: string | null
  problem: string
  /** Plans still to be sent. */
  plans: number
}
const info = ref<Info | null>(null)
const url = ref('')
const key = ref('')
const editing = ref(false)
const loading = useTask()
const read = () =>
  loading.run(async () => {
    info.value = await api<Info>('GET', '/online')
  })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void read()
  timer = setInterval(read, 3_000)
})
onBeforeUnmount(() => clearInterval(timer))

const task = useTask()
function edit() {
  url.value = info.value?.url ?? ''
  key.value = ''
  task.done.value = ''
  editing.value = true
}
function connect() {
  return task.run(async () => {
    info.value = await api<Info>('PUT', '/online', { url: url.value, key: key.value })
    key.value = ''
    editing.value = false
    await loadSession()
    return 'Liaison établie. Le premier envoi peut durer quelques minutes, à cause des plans.'
  })
}
async function disconnect() {
  const ok = await confirm({
    title: "Retirer l'instance en ligne ?",
    text: 'Elle ne recevra plus rien et ses notifications s’arrêteront. Les données déjà envoyées y restent, marquées comme figées.',
    yes: 'Retirer',
    danger: true,
  })
  if (!ok) return
  await task.run(async () => {
    info.value = await api<Info>('DELETE', '/online')
    url.value = ''
    await loadSession()
    return 'Liaison retirée.'
  })
}
</script>

<template>
  <h1>Instance en ligne</h1>
  <p class="soft">Elle montre une copie de cette instance hors du réseau de la LAN, et envoie les notifications. Celle-ci reste la seule à surveiller le réseau et à enregistrer.</p>
  <p v-if="loading.error.value" class="message error" role="alert">{{ loading.error.value }}</p>
  <p v-if="task.done.value" class="message success" role="status">{{ task.done.value }}</p>

  <section v-if="info?.url && !editing" class="card">
    <h2>{{ info.url.replace('https://', '') }}</h2>
    <p v-if="info.problem" class="message warning" role="status">
      {{ info.problem }}<template v-if="info.lastAt"> Dernier envoi : {{ moment(info.lastAt) }}.</template> L'envoi reprendra tout seul.
    </p>
    <p v-else-if="!info.connected" role="status">Liaison en cours…</p>
    <p v-else role="status">✓ À jour<template v-if="info.lastAt">, dernier envoi à {{ moment(info.lastAt) }}</template>.</p>
    <p v-if="info.plans" role="status">{{ info.plans }} plan{{ info.plans > 1 ? 's' : '' }} en cours d'envoi.</p>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div class="wrap">
      <a class="button primary as-link" :href="info.url">Ouvrir</a>
      <button type="button" class="button" @click="edit">Modifier</button>
      <button type="button" class="button danger" :disabled="task.busy.value" @click="disconnect">Retirer</button>
    </div>
  </section>

  <form v-else-if="info" class="card" @submit.prevent="connect">
    <h2>Relier une instance en ligne</h2>
    <div class="field">
      <label for="o-url">Adresse</label>
      <input id="o-url" v-model="url" inputmode="url" placeholder="https://futuroplan.exemple.fr" autocapitalize="none" autocomplete="off" spellcheck="false" required />
    </div>
    <div class="field">
      <label for="o-key">Clé de liaison</label>
      <input id="o-key" v-model="key" autocapitalize="none" autocomplete="off" spellcheck="false" :required="!info.url" />
      <small>{{ info.url ? 'Laisse vide pour garder la clé actuelle.' : 'Affichée à l’installation de l’instance en ligne, ou par ./futuroplan.sh link-key.' }}</small>
    </div>
    <p v-if="task.error.value" class="message error" role="alert">{{ task.error.value }}</p>
    <div class="actions">
      <button class="button primary" :disabled="task.busy.value">Relier</button>
      <button v-if="info.url" type="button" class="button" @click="editing = false">Annuler</button>
    </div>
  </form>
</template>

<style scoped>
.as-link {
  display: inline-flex;
  align-items: center;
  text-decoration: none;
}
</style>
