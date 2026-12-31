import { ref } from 'vue'

/** Whether the server now gives another interface than the one running here. */
export const outdated = ref(false)

/** Vite puts a content hash in this name: it changes with the interface. */
const script = /\/assets\/index-[\w-]+\.js/

/** Whether this page of the server starts another interface. Anything else, such
 * as the sign-in page of a wifi network, says nothing. */
export function differs(page: string, running: string): boolean {
  const served = script.exec(page)?.[0]
  return served !== undefined && script.test(running) && !running.endsWith(served)
}

/** An installed application may stay open for days, on an old interface. */
export async function checkUpdate(): Promise<void> {
  if (outdated.value) return
  const running = document.querySelector<HTMLScriptElement>('script[type=module][src]')?.src ?? ''
  try {
    const res = await fetch('/', { cache: 'no-store', signal: AbortSignal.timeout(15_000) })
    if (res.ok) outdated.value = differs(await res.text(), running)
  } catch {
    // Unreachable: checked again when the connection is back.
  }
}
