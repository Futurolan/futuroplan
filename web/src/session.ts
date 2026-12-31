import { computed, ref } from 'vue'
import { api, ApiError, setSignedOutHandler, setUnreachableHint, type Role, type Session } from './api'

/** State received from the server, null until the first answer. */
export const session = ref<Session | null>(null)
/** Why the session could not be loaded, empty if it was. */
export const loadError = ref('')

export const user = computed(() => session.value?.user ?? null)
/** Whether this is the online instance: some actions only exist on the local one. */
export const isMirror = computed(() => Boolean(session.value?.mirror))

const ranks: Record<Role, number> = { viewer: 1, editor: 2, administrator: 3 }

export const roleNames: Record<Role, string> = {
  viewer: 'Lecture seule',
  editor: 'Éditeur',
  administrator: 'Administrateur',
}
export const roles = Object.keys(ranks) as Role[]

/** Whether the signed-in user has at least this role. The server checks it again. */
export function can(min: Role): boolean {
  return user.value !== null && ranks[user.value.role] >= ranks[min]
}

/** The same, for what is only done on the local instance. */
export function canLocally(min: Role): boolean {
  return !isMirror.value && can(min)
}

export async function loadSession(): Promise<void> {
  try {
    session.value = await api<Session>('GET', '/session')
    if (isMirror.value) setUnreachableHint(" Vérifie l'accès à Internet de cet appareil.")
    loadError.value = ''
  } catch (e) {
    loadError.value = errorMessage(e)
  }
}

export async function signIn(username: string, password: string): Promise<void> {
  session.value = await api<Session>('POST', '/session', { username, password })
}

export async function setUp(code: string, username: string, password: string): Promise<void> {
  session.value = await api<Session>('POST', '/setup', { code, username, password })
}

export async function signOut(): Promise<void> {
  await api('DELETE', '/session')
  forget()
}

function forget(): void {
  if (session.value) session.value = { ...session.value, user: null, notices: null }
}
setSignedOutHandler(forget)

export function errorMessage(e: unknown): string {
  if (e instanceof ApiError || (e instanceof Error && e.name === 'Shown')) return e.message
  console.error(e)
  return 'Erreur inattendue. Recharge la page.'
}
