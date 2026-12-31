<script setup lang="ts">
import { ref } from 'vue'
import PasswordField from '../components/PasswordField.vue'
import { session, signIn } from '../session'
import { useTask } from '../useTask'

const username = ref('')
const password = ref('')
const { busy, error, run } = useTask()
</script>

<template>
  <main class="page narrow">
    <h1>FuturoPLAN</h1>
    <p v-if="session?.mirror && !session.mirror.linked" class="message warning" role="status">
      Cette instance en ligne n'a encore rien reçu. Un administrateur doit la relier depuis l'instance locale : Menu, Instance en ligne.
    </p>
    <form v-else @submit.prevent="run(() => signIn(username, password))">
      <div class="field">
        <label for="username">Identifiant</label>
        <input id="username" v-model="username" autocomplete="username" autocapitalize="none" spellcheck="false" required />
      </div>
      <PasswordField v-model="password" label="Mot de passe" autocomplete="current-password" />
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <button class="button primary" :disabled="busy">Se connecter</button>
    </form>
  </main>
</template>
