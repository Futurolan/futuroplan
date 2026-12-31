<script setup lang="ts">
import { ref } from 'vue'
import PasswordField from '../components/PasswordField.vue'
import { loadSession, setUp } from '../session'
import { useTask } from '../useTask'

const code = ref('')
const username = ref('')
const password = ref('')
const { busy, error, run } = useTask()

async function submit() {
  // Someone else may have created the administrator meanwhile.
  if (!(await run(() => setUp(code.value, username.value, password.value)))) await loadSession()
}
</script>

<template>
  <main class="page narrow">
    <h1>Premier démarrage</h1>
    <p>Crée le compte administrateur avec le code affiché à la fin de l'installation.</p>
    <form @submit.prevent="submit">
      <div class="field">
        <label for="code">Code d'installation</label>
        <input id="code" v-model="code" class="code" placeholder="XXXX-XXXX" autocomplete="off" autocapitalize="characters" spellcheck="false" required />
        <small>Code perdu ? Sur le serveur, dans le dossier d'installation : <code>./futuroplan.sh setup-code --new</code></small>
      </div>
      <div class="field">
        <label for="username">Identifiant</label>
        <input id="username" v-model="username" autocomplete="username" autocapitalize="none" spellcheck="false" maxlength="32" required />
      </div>
      <PasswordField v-model="password" label="Mot de passe" autocomplete="new-password" hint="Au moins 8 caractères, propre à FuturoPLAN." />
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <button class="button primary" :disabled="busy">Créer le compte</button>
    </form>
  </main>
</template>

<style scoped>
.code {
  font-family: ui-monospace, monospace;
  letter-spacing: 0.1em;
}
</style>
