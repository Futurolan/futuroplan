import { computed, ref } from 'vue'

/** Chromium only: lets the page open the installation dialog itself. */
interface InstallPrompt extends Event {
  prompt(): Promise<{ outcome: 'accepted' | 'dismissed' }>
}

const prompt = ref<InstallPrompt | null>(null)
/** Whether a button can start the installation. Otherwise, it is in the menu of the browser. */
export const canPrompt = computed(() => prompt.value !== null)
/** Whether it was installed since this page was opened. */
export const installed = ref(false)

/** To be called at startup: the browser announces it only once. */
export function watchInstall(): void {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault() // offered in the menu, not over the plan
    prompt.value = e as InstallPrompt
  })
  window.addEventListener('appinstalled', () => {
    prompt.value = null
    installed.value = true
  })
}

/** To be called from a tap. */
export async function install(): Promise<void> {
  const p = prompt.value
  prompt.value = null // it only works once
  await p?.prompt()
}

/** Whether the application runs in its own window, from its icon. */
export const standalone = (): boolean => matchMedia('(display-mode: standalone)').matches

export type Browser = 'ios' | 'mac-safari' | 'android' | 'firefox-desktop' | 'desktop'

/** Which steps to explain. An iPad presents itself as a Mac, with a touch screen. */
export function browserOf(agent = navigator.userAgent, touchPoints = navigator.maxTouchPoints): Browser {
  if (/iPhone|iPad/.test(agent) || (agent.includes('Macintosh') && touchPoints > 1)) return 'ios'
  if (agent.includes('Android')) return 'android'
  if (agent.includes('Firefox/')) return 'firefox-desktop'
  if (agent.includes('Macintosh') && !/Chrome|Edg/.test(agent)) return 'mac-safari'
  return 'desktop'
}
