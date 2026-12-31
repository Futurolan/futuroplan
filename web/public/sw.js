// Makes the online instance an application: notifications, and a page of its own
// when the server does not answer. It keeps nothing in cache: an old state must
// never pass for the current one, nor an old interface survive an update.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (e) =>
  e.waitUntil(
    (async () => {
      // The page is asked for without waiting for this worker to start.
      await self.registration.navigationPreload?.enable()
      await self.clients.claim()
    })(),
  ),
)

// Without the browser around it, an error page would leave no way to try again.
self.addEventListener('fetch', (e) => {
  if (e.request.mode === 'navigate') e.respondWith(open(e))
})

async function open(e) {
  let timer
  const late = new Promise((_, reject) => (timer = setTimeout(() => reject(new Error('timeout')), 15_000)))
  try {
    const answer = await Promise.race([(async () => (await e.preloadResponse) ?? fetch(e.request))(), late])
    // The reverse proxy answers alone, for instance during an update.
    if (![502, 503, 504].includes(answer.status)) return answer
  } catch {
    // No network, or a network that leads nowhere.
  } finally {
    clearTimeout(timer)
  }
  return new Response(unreachable, { status: 503, headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' } })
}

// Self-contained, as nothing else can be loaded. Colours of src/style.css.
const unreachable = `<!doctype html>
<html lang="fr">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>FuturoPLAN</title>
<style>
:root { color-scheme: light; --bg: #f3f3fb; --text: #1b1b3d; --accent: #3a3a94; --on-accent: #ffffff; }
:root.dark { color-scheme: dark; --bg: #17173a; --text: #eeeefb; --accent: #b4b8ff; --on-accent: #17173a; }
body { max-width: 480px; margin: 0 auto; padding: 20vh 24px 24px; background: var(--bg); color: var(--text); font: 16px/1.5 system-ui, sans-serif; }
h1 { font-size: 1.5rem; line-height: 1.25; }
button { min-height: 48px; padding: 0 20px; border: 0; border-radius: 8px; background: var(--accent); color: var(--on-accent); font: inherit; font-weight: 600; }
</style>
<h1>Serveur injoignable</h1>
<p>L'état du réseau n'est pas connu pour le moment. Vérifie l'accès à Internet de cet appareil.</p>
<p>Sur place, l'adresse IP de l'instance locale peut continuer à fonctionner.</p>
<p>FuturoPLAN s'ouvrira dès que le serveur répondra.</p>
<button type="button">Réessayer</button>
<script>
let theme = null
try { theme = localStorage.getItem('futuroplan.theme') } catch {}
const dark = theme === 'dark' || (theme !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
document.documentElement.classList.toggle('dark', dark)
const retry = () => location.reload()
document.querySelector('button').addEventListener('click', retry)
async function check() {
  try {
    if ((await fetch('/api/health', { cache: 'no-store', signal: AbortSignal.timeout(8000) })).ok) retry()
  } catch {}
}
setInterval(check, 10000)
addEventListener('online', check)
document.addEventListener('visibilitychange', () => document.visibilityState === 'visible' && check())
</script>
</html>`

// See Message in internal/alerts/message.go.
self.addEventListener('push', (e) => {
  let m = {}
  try {
    m = e.data.json()
  } catch {
    // A browser withdraws the permission when a message shows nothing.
  }
  e.waitUntil(
    self.registration.showNotification(m.title || 'FuturoPLAN', {
      body: m.body || '',
      icon: '/icon-192.png',
      badge: '/badge-96.png',
      lang: 'fr',
      data: { url: m.url || '/suivi' },
      ...(m.tag ? { tag: m.tag, renotify: true } : {}),
      requireInteraction: Boolean(m.important),
      vibrate: m.important ? [300, 100, 300, 100, 300] : [200, 100, 200],
    }),
  )
})

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const url = e.notification.data.url
  e.waitUntil(
    (async () => {
      const pages = await self.clients.matchAll({ type: 'window' })
      const page = pages.find((p) => p.visibilityState === 'visible') ?? pages[0]
      if (!page) return self.clients.openWindow(url)
      page.postMessage({ url })
      return page.focus()
    })(),
  )
})

// The browser changes its address from time to time.
self.addEventListener('pushsubscriptionchange', (e) => {
  e.waitUntil(
    (async () => {
      const options = e.oldSubscription?.options
      const next = e.newSubscription ?? (options && (await self.registration.pushManager.subscribe(options)))
      if (!next) return
      await fetch('/api/push/subscription', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(next) })
    })(),
  )
})
