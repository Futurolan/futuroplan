import { ref } from 'vue'
import { errorMessage } from './session'

/**
 * Runs one action at a time and keeps what the form must show about it. An
 * action may return the message to show once done.
 */
export function useTask() {
  const busy = ref(false)
  const error = ref('')
  const done = ref('')
  async function run(action: () => Promise<unknown>): Promise<boolean> {
    if (busy.value) return false
    busy.value = true
    error.value = done.value = ''
    try {
      const message = await action()
      if (typeof message === 'string') done.value = message
      return true
    } catch (e) {
      error.value = errorMessage(e)
      return false
    } finally {
      busy.value = false
    }
  }
  return { busy, error, done, run }
}
