<script setup lang="ts">
import { ref } from 'vue'
import { api } from '../api'
import PasswordField from '../components/PasswordField.vue'
import { isMirror, roleNames, signOut, user } from '../session'
import { theme, type Theme } from '../theme'
import { useTask } from '../useTask'

const themes: { value: Theme; label: string }[] = [
  { value: 'auto', label: 'Automatique' },
  { value: 'light', label: 'Clair' },
  { value: 'dark', label: 'Sombre' },
]

const current = ref('')
const password = ref('')
const change = useTask()
function save() {
  return change.run(async () => {
    await api('PUT', '/me/password', { current: current.value, password: password.value })
    current.value = password.value = ''
    return 'Mot de passe changé. Tes autres appareils devront se reconnecter.'
  })
}
const leaving = useTask()
</script>

<template>
  <h1>Mon compte</h1>
  <section v-if="user" class="card">
    <h2>{{ user.username }}</h2>
    <p>{{ roleNames[user.role] }}</p>
    <p v-if="leaving.error.value" class="message error" role="alert">{{ leaving.error.value }}</p>
    <button type="button" class="button" :disabled="leaving.busy.value" @click="leaving.run(signOut)">Se déconnecter</button>
  </section>

  <fieldset class="card">
    <legend>Thème de cet appareil</legend>
    <div class="themes">
      <label v-for="t in themes" :key="t.value" :class="{ chosen: theme === t.value }">
        <input v-model="theme" type="radio" name="theme" :value="t.value" />{{ t.label }}
      </label>
    </div>
  </fieldset>

  <p v-if="isMirror" class="soft">Les comptes viennent de l'instance locale : c'est là que tu peux changer ton mot de passe.</p>
  <form v-else class="card" @submit.prevent="save">
    <h2>Changer de mot de passe</h2>
    <PasswordField v-model="current" label="Mot de passe actuel" autocomplete="current-password" />
    <PasswordField v-model="password" label="Nouveau mot de passe" autocomplete="new-password" hint="Au moins 8 caractères." />
    <p v-if="change.error.value" class="message error" role="alert">{{ change.error.value }}</p>
    <p v-if="change.done.value" class="message success" role="status">{{ change.done.value }}</p>
    <button class="button primary" :disabled="change.busy.value">Changer</button>
  </form>
</template>

<style scoped>
.themes {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.themes label {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 44px;
  padding: 0 12px;
  border: 1px solid var(--border);
  border-radius: 12px;
  cursor: pointer;
}
.themes .chosen {
  border-color: var(--accent);
  box-shadow: inset 0 0 0 1px var(--accent);
  font-weight: 600;
}
.themes input {
  accent-color: var(--accent);
}
</style>
