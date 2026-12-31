<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ApiError, api } from '../api'
import { readChangelog, type Release } from '../changelog'
import RichLine from '../components/RichLine.vue'
import { useTask } from '../useTask'

const repository = 'https://github.com/Futurolan/futuroplan'
const version = ref('')
/** A build made between two releases has no page on GitHub. */
const released = computed(() => /^\d+\.\d+\.\d+(-[\w.]+)?$/.test(version.value))
const releases = ref<Release[]>([])
const loading = useTask()
onMounted(() =>
  loading.run(async () => {
    version.value = (await api<{ version: string }>('GET', '/about')).version
  }),
)
const reading = useTask()
onMounted(() =>
  reading.run(async () => {
    // Part of the application: read without Internet, and always the one of this version.
    const file = await import('../../../CHANGELOG.md?raw').catch(() => {
      throw new ApiError(0, 'Le journal des modifications ne peut pas être lu. Recharge la page.')
    })
    releases.value = readChangelog(file.default)
  }),
)
</script>

<template>
  <h1>À propos</h1>
  <section class="card">
    <h2>FuturoPLAN</h2>
    <p class="soft">Supervision réseau sur plan, pour les LAN Parties de l'association FuturoLAN.</p>
    <p v-if="loading.error.value" class="message error" role="alert">{{ loading.error.value }}</p>
    <dl v-if="version">
      <dt>Version installée</dt>
      <dd>{{ version }}<small v-if="!released"> (version d'essai, non publiée)</small></dd>
      <template v-if="released">
        <dt>Image Docker</dt>
        <dd class="long">ghcr.io/futurolan/futuroplan:{{ version }}</dd>
      </template>
    </dl>
    <p class="links">
      <a :href="released ? `${repository}/releases/tag/v${version}` : repository" target="_blank" rel="noopener noreferrer">{{ released ? 'Cette version sur GitHub' : 'FuturoPLAN sur GitHub' }}</a>
      <a href="/licences.txt" target="_blank">Licences des composants</a>
      <a href="/licence-police.txt" target="_blank">Licence de la police Saira</a>
    </p>
    <p class="soft last">Les noms et logos des fabricants sont des marques de leurs propriétaires, sans lien avec FuturoPLAN.</p>
  </section>

  <h2>Journal des modifications</h2>
  <p v-if="reading.error.value" class="message error" role="alert">{{ reading.error.value }}</p>
  <section v-for="(r, i) in releases" :key="r.title" class="card">
    <h3>{{ r.title }}</h3>
    <component :is="c.title ? 'details' : 'div'" v-for="(c, j) in r.chapters" :key="c.title" :open="c.title && i === 0 && j === 0 ? true : undefined">
      <summary v-if="c.title">{{ c.title }}</summary>
      <template v-for="(b, k) in c.blocks" :key="k">
        <ul v-if="b.kind === 'list'">
          <li v-for="(item, l) in b.items" :key="l"><RichLine :spans="item" /></li>
        </ul>
        <h4 v-else-if="b.kind === 'title'"><RichLine :spans="b.spans" /></h4>
        <p v-else><RichLine :spans="b.spans" /></p>
      </template>
    </component>
  </section>
</template>

<style scoped>
dl {
  margin: 0;
}
dt {
  color: var(--text-soft);
  font-size: 0.875rem;
}
dd {
  margin: 0 0 10px;
}
.long {
  overflow-wrap: anywhere;
}
.links {
  display: flex;
  flex-wrap: wrap;
  gap: 0 20px;
}
.links a {
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  color: var(--accent);
}
.card p.last {
  margin-bottom: 0;
  font-size: 0.875rem;
}
h3,
h4 {
  margin: 0 0 8px;
  font-size: 1rem;
}
h4 {
  font-size: 0.9375rem;
}
details {
  border-top: 1px solid var(--border-soft);
}
summary {
  min-height: 44px;
  padding: 10px 0;
  font-weight: 600;
  cursor: pointer;
}
ul {
  margin: 0 0 12px;
  padding-left: 20px;
}
li {
  margin-bottom: 6px;
  overflow-wrap: anywhere;
}
</style>
