import { api } from './api'
import { browserOf, standalone } from './install'
import { isMirror } from './session'

export interface Preferences {
  mutedTypes: string[]
  mutedPlans: number[]
  mutedUntil: string | null
}
export interface Push {
  key: string
  subscribed: boolean
  preferences: Preferences
}

/** What this browser allows. Safari on iPhone only does it from the home screen. */
export type Support = 'ready' | 'refused' | 'home-screen' | 'none'

export function support(): Support {
  if (!('serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window)) {
    return browserOf() === 'ios' && !standalone() ? 'home-screen' : 'none'
  }
  return Notification.permission === 'denied' ? 'refused' : 'ready'
}

/** The key as the browsers want it: bytes, from unpadded base64url. */
export function keyBytes(text: string): Uint8Array<ArrayBuffer> {
  const raw = atob(text.replace(/-/g, '+').replace(/_/g, '/'))
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

/** Prepares the online instance to receive, and to open the right page. */
export function startPush(open: (url: string) => void): void {
  if (!isMirror.value || !('serviceWorker' in navigator)) return
  navigator.serviceWorker.addEventListener('message', (m: MessageEvent<{ url?: unknown }>) => {
    const { url } = m.data
    if (typeof url === 'string' && url.startsWith('/')) open(url)
  })
  navigator.serviceWorker.register('/sw.js').catch((e: unknown) => console.warn('service worker', e))
}

/** Whether this browser itself still accepts the notifications. */
export async function accepted(): Promise<boolean> {
  if (support() !== 'ready' || Notification.permission !== 'granted') return false
  const worker = await navigator.serviceWorker.getRegistration('/')
  return Boolean(await worker?.pushManager.getSubscription())
}

/** To be called from a tap: the browser asks for the permission. */
export async function subscribe(key: string): Promise<Push> {
  if ((await Notification.requestPermission()) !== 'granted') throw new PushError('Le navigateur n’a pas donné l’autorisation.')
  const worker = await navigator.serviceWorker.register('/sw.js').then(() => navigator.serviceWorker.ready)
  // One made with another key would be refused.
  await (await worker.pushManager.getSubscription())?.unsubscribe()
  let made: PushSubscription
  try {
    made = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(key) })
  } catch (e) {
    console.warn('push', e)
    throw new PushError('Le service de notifications de ce navigateur ne répond pas. Vérifie l’accès à Internet, puis réessaie.')
  }
  return api<Push>('PUT', '/push/subscription', made.toJSON())
}

export async function unsubscribe(): Promise<Push> {
  const answer = await api<Push>('DELETE', '/push/subscription')
  const worker = await navigator.serviceWorker.getRegistration('/')
  await (await worker?.pushManager.getSubscription())?.unsubscribe()
  return answer
}

/** Error whose message can be shown as is. */
class PushError extends Error {
  override name = 'Shown'
}
