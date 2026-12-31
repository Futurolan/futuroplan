<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Role, type User } from '../api'
import PasswordField from '../components/PasswordField.vue'
import { formatDate } from '../format'
import { loadSession, roleNames, roles, user as me } from '../session'
import { useTask } from '../useTask'

const users = ref<User[]>([])
const list = useTask()
const load = () =>
  list.run(async () => {
    users.value = await api<User[]>('GET', '/users')
  })
onMounted(load)

// Creation
const adding = ref(false)
const blank = () => ({ username: '', password: '', role: 'viewer' as Role })
const draft = ref(blank())
const creation = useTask()
async function create() {
  const ok = await creation.run(async () => {
    const u = await api<User>('POST', '/users', draft.value)
    return `Compte ${u.username} créé.`
  })
  if (!ok) return
  draft.value = blank()
  adding.value = false
  await load()
}

// Edition, one account at a time
const openId = ref<number | null>(null)
const role = ref<Role>('viewer')
const disabled = ref(false)
const password = ref('')
const edition = useTask()
const reset = useTask()
function toggle(u: User) {
  openId.value = openId.value === u.id ? null : u.id
  role.value = u.role
  disabled.value = u.disabled
  password.value = ''
  edition.error.value = edition.done.value = reset.error.value = reset.done.value = ''
}
async function save(u: User) {
  const ok = await edition.run(async () => {
    await api('PATCH', `/users/${u.id}`, { role: role.value, disabled: disabled.value })
    return 'Modifications enregistrées.'
  })
  if (!ok) return
  if (u.id === me.value?.id) await loadSession() // own rights may have changed
  await load()
}
function resetPassword(u: User) {
  return reset.run(async () => {
    await api('PUT', `/users/${u.id}/password`, { password: password.value })
    password.value = ''
    return 'Nouveau mot de passe enregistré. Les appareils connectés à ce compte devront se reconnecter.'
  })
}
</script>

<template>
  <h1>Utilisateurs</h1>
  <p v-if="creation.done.value" class="message success" role="status">{{ creation.done.value }}</p>
  <p v-if="list.error.value" class="message error" role="alert">{{ list.error.value }}</p>

  <button v-if="!adding" type="button" class="button primary" @click="adding = true">Ajouter un utilisateur</button>
  <form v-else class="card" @submit.prevent="create">
    <h2>Nouvel utilisateur</h2>
    <div class="field">
      <label for="new-username">Identifiant</label>
      <input id="new-username" v-model="draft.username" autocomplete="off" autocapitalize="none" spellcheck="false" maxlength="32" required />
    </div>
    <PasswordField v-model="draft.password" label="Mot de passe" autocomplete="new-password" hint="Au moins 8 caractères." />
    <div class="field">
      <label for="new-role">Rôle</label>
      <select id="new-role" v-model="draft.role">
        <option v-for="r in roles" :key="r" :value="r">{{ roleNames[r] }}</option>
      </select>
    </div>
    <p v-if="creation.error.value" class="message error" role="alert">{{ creation.error.value }}</p>
    <div class="actions">
      <button class="button primary" :disabled="creation.busy.value">Créer</button>
      <button type="button" class="button" @click="adding = false">Annuler</button>
    </div>
  </form>

  <ul>
    <li v-for="u in users" :key="u.id" class="card">
      <button type="button" class="summary" :aria-expanded="openId === u.id" @click="toggle(u)">
        <span class="name">{{ u.username }}<template v-if="u.id === me?.id"> (moi)</template></span>
        <span class="soft">{{ roleNames[u.role] }}<strong v-if="u.disabled"> · Désactivé</strong></span>
        <svg viewBox="0 0 24 24" aria-hidden="true" :class="{ open: openId === u.id }"><path d="m6 9 6 6 6-6" /></svg>
      </button>
      <div v-if="openId === u.id">
        <p class="soft">
          Dernière connexion : {{ u.lastLoginAt ? formatDate(u.lastLoginAt) : 'jamais' }}
        </p>
        <form @submit.prevent="save(u)">
          <div class="field">
            <label :for="`role-${u.id}`">Rôle</label>
            <select :id="`role-${u.id}`" v-model="role">
              <option v-for="r in roles" :key="r" :value="r">{{ roleNames[r] }}</option>
            </select>
          </div>
          <label class="check"><input v-model="disabled" type="checkbox" /> Compte désactivé</label>
          <p v-if="edition.error.value" class="message error" role="alert">{{ edition.error.value }}</p>
          <p v-if="edition.done.value" class="message success" role="status">{{ edition.done.value }}</p>
          <button class="button primary" :disabled="edition.busy.value">Enregistrer</button>
        </form>
        <hr />
        <form @submit.prevent="resetPassword(u)">
          <PasswordField v-model="password" label="Nouveau mot de passe" autocomplete="new-password" hint="Au moins 8 caractères." />
          <p v-if="reset.error.value" class="message error" role="alert">{{ reset.error.value }}</p>
          <p v-if="reset.done.value" class="message success" role="status">{{ reset.done.value }}</p>
          <button class="button" :disabled="reset.busy.value">Changer le mot de passe</button>
        </form>
      </div>
    </li>
  </ul>
</template>

<style scoped>
ul {
  list-style: none;
  margin: 16px 0;
  padding: 0;
}
.summary {
  display: grid;
  grid-template-columns: 1fr 24px;
  align-items: center;
  width: 100%;
  min-height: 44px;
  padding: 0;
  border: 0;
  background: none;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.name {
  font-weight: 600;
  overflow-wrap: anywhere;
}
svg {
  grid-area: 1 / 2 / 3 / 3;
  width: 24px;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
}
svg.open {
  transform: rotate(180deg);
}
hr {
  margin: 20px 0;
  border: 0;
  border-top: 1px solid var(--border-soft);
}
</style>
