import { computed, ref, watchEffect } from 'vue'

export type Theme = 'auto' | 'light' | 'dark'

const key = 'futuroplan.theme'

function read(): Theme {
  try {
    const v = localStorage.getItem(key)
    if (v === 'light' || v === 'dark') return v
  } catch {
    // Storage disabled: the choice lasts until the page is closed.
  }
  return 'auto'
}

/** Theme chosen on this device. */
export const theme = ref<Theme>(read())

const system = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null
const systemDark = ref(system?.matches ?? false)
system?.addEventListener('change', (e) => (systemDark.value = e.matches))

/** Theme really shown, for what CSS cannot choose: the render of the plan. */
export const dark = computed(() => theme.value === 'dark' || (theme.value === 'auto' && systemDark.value))

export function applyTheme(root: HTMLElement = document.documentElement, remember = true): void {
  watchEffect(() => {
    if (theme.value === 'auto') root.removeAttribute('data-theme')
    else root.dataset['theme'] = theme.value
    if (!remember) return
    try {
      localStorage.setItem(key, theme.value)
    } catch {
      // See read().
    }
  })
}
