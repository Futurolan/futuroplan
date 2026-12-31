import { ref, watch, type Ref } from 'vue'

/** A choice kept on this device: `initial` until somebody changes it. */
export function remembered(name: string, initial: boolean): Ref<boolean> {
  const key = `futuroplan.${name}`
  let start = initial
  try {
    const v = localStorage.getItem(key)
    if (v !== null) start = v === '1'
  } catch {
    // Storage disabled: the choice lasts until the page is closed.
  }
  const choice = ref(start)
  watch(choice, (v) => {
    try {
      localStorage.setItem(key, v ? '1' : '0')
    } catch {
      // See above.
    }
  })
  return choice
}
