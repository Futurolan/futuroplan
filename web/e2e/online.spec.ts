import { chromium, expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { accounts, checkLayout, menu, nav, password, signIn } from './common'

const online = 'http://localhost:8098'
test.skip(Boolean(process.env['FUTUROPLAN_E2E_URL']), 'there is a single instance')

interface State {
  devices: { id: number; name: string; deployment: { planId: number; maintenanceAt: string | null } | null }[]
}
const read = async (page: Page) => (await (await page.request.get('/api/state')).json()) as State

test('the online instance shows the local one, changes it and notifies', async ({ page, playwright, browserName }, info) => {
  test.setTimeout(90_000)
  const shot = (p: Page, name: string) => p.screenshot({ path: `test-results/screens/${info.project.name}-${name}.png`, fullPage: true })
  // The light version of Chromium never allows the notifications.
  const browser = await (browserName === 'chromium' ? chromium.launch({ channel: 'chromium' }) : playwright[browserName].launch())
  // In WebKit, the requests of a page with a service worker cannot be imitated.
  const context = await browser.newContext({ ...info.project.use, baseURL: online, serviceWorkers: browserName === 'webkit' ? 'block' : 'allow' })
  const remote = await context.newPage()
  if (info.project.name === 'chromium') {
    await remote.goto('/')
    await expect(remote.getByText("n'a encore rien reçu")).toBeVisible()
    await checkLayout(remote)
  }

  // The link, from the local instance.
  await signIn(page, accounts.administrator)
  await menu(page, 'Notifications')
  await page.getByRole('link', { name: "Relier l'instance en ligne" }).click()
  await page.getByLabel('Adresse').fill(online)
  await page.getByLabel('Clé de liaison').fill('wrong')
  await page.getByRole('button', { name: 'Relier' }).click()
  await expect(page.getByRole('alert')).toContainText('Clé de liaison refusée')
  await checkLayout(page)
  await shot(page, 'liaison')
  await page.getByLabel('Clé de liaison').fill(readFileSync('test-results/data-online/link-key', 'utf8').trim())
  await page.getByRole('button', { name: 'Relier' }).click()
  await expect(page.getByText('✓ À jour')).toBeVisible({ timeout: 15_000 })
  await checkLayout(page)
  await shot(page, 'liaison-faite')
  await menu(page, 'Notifications')
  await expect(page.getByRole('link', { name: "Ouvrir l'instance en ligne" })).toHaveAttribute('href', online + '/notifications')
  await checkLayout(page)

  // The same accounts, the same plan.
  await signIn(remote, accounts.editor, password)
  await expect(remote.locator('.map .marker').first()).toBeVisible({ timeout: 30_000 })
  await expect(remote.locator('.app.stale')).toHaveCount(0)
  await shot(remote, 'en-ligne-plan')

  // A change made there is made here.
  await nav(remote, 'Équipements').click()
  await expect(remote.getByRole('link', { name: 'Importer un CSV' })).toHaveCount(0)
  await remote.getByLabel('Rechercher').fill('5200 6')
  await remote.getByRole('button', { name: /sw-5200tx-006/ }).click()
  const sheet = remote.locator('.sheet')
  await sheet.getByRole('button', { name: 'Maintenance', exact: true }).click()
  await expect(sheet.getByText(/^en maintenance depuis/i)).toBeVisible()
  const aside = async () => Boolean((await read(page)).devices.find((d) => d.name === 'sw-5200tx-006')?.deployment?.maintenanceAt)
  expect(await aside()).toBe(true)
  await sheet.getByRole('button', { name: 'Fin de maintenance' }).click()
  await expect(sheet.getByRole('button', { name: 'Maintenance', exact: true })).toBeVisible()
  expect(await aside()).toBe(false)

  // A TV of the local instance is accepted from the phone, on the online one.
  const wall = await page.context().browser()?.newContext({ ...(info.project.use.baseURL ? { baseURL: info.project.use.baseURL } : {}), viewport: { width: 1280, height: 720 }, isMobile: false, hasTouch: false })
  if (!wall) throw new Error('no browser')
  const tv = await wall.newPage()
  await tv.goto('/tv')
  const code = tv.getByText(/^\d{3} \d{3}$/)
  await expect(tv.getByText("ou l'instance en ligne")).toBeVisible()
  await menu(remote, "TV d'affichage")
  await remote.getByRole('button', { name: 'Associer une TV' }).click()
  await expect(remote.getByText("ouvre l'adresse de l'instance locale")).toBeVisible()
  await remote.getByLabel('Code').fill((await code.textContent()) ?? '')
  await remote.getByLabel('Nom de la TV').fill(`En ligne ${info.project.name}`)
  await checkLayout(remote)
  await shot(remote, 'en-ligne-tv-associer')
  await remote.getByRole('button', { name: 'Associer', exact: true }).click()
  await expect(remote.getByText(/est associée\.$/)).toBeVisible()
  await expect(tv.locator('.map .marker').first()).toBeVisible({ timeout: 15_000 })
  await expect(remote.getByText('● Connectée')).toBeVisible({ timeout: 15_000 })
  await remote.getByRole('button', { name: 'Régler' }).click()
  await remote.getByLabel('Thème').selectOption('dark')
  await remote.getByLabel(/Regrouper les équipements proches/).uncheck()
  await checkLayout(remote)
  await remote.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(tv.locator('html')).toHaveAttribute('data-theme', 'dark')
  await checkLayout(remote)
  await expect(remote.getByText('sans regroupement')).toBeVisible()
  await shot(remote, 'en-ligne-tv')
  // Without the local instance, nothing says that the TV is on.
  await remote.route('**/api/displays', (route) => route.fulfill({ status: 503, json: { error: "L'instance locale est injoignable. Rien n'a été modifié." } }))
  await expect(remote.getByText('État inconnu')).toBeVisible({ timeout: 15_000 })
  await remote.unroute('**/api/displays')
  await expect(remote.getByText('● Connectée')).toBeVisible({ timeout: 15_000 })
  await remote.getByRole('button', { name: 'Dissocier' }).click()
  await remote.getByRole('dialog').getByRole('button', { name: 'Dissocier' }).click()
  await expect(code).toBeVisible({ timeout: 15_000 })
  await wall.close()

  // What belongs to the local instance is not offered.
  await remote.goto('/menu')
  await expect(remote.getByText("Tu es sur l'instance en ligne")).toBeVisible()
  await expect(remote.getByRole('main').getByRole('link', { name: 'Plans' })).toHaveCount(0)
  await checkLayout(remote)
  await shot(remote, 'en-ligne-menu')
  await remote.goto('/compte')
  await expect(remote.getByText("Les comptes viennent de l'instance locale")).toBeVisible()

  // The installation, by a button or by steps to follow.
  await menu(remote, "Installer l'application")
  await expect(remote.getByRole('button', { name: 'Installer' }).or(remote.getByText('Déjà installé sur cet appareil ?'))).toBeVisible()
  await checkLayout(remote)
  await shot(remote, 'installer')

  // Notifications.
  await remote.goto('/notifications')
  await expect(remote.getByRole('heading', { name: 'Cet appareil' })).toBeVisible()
  await checkLayout(remote)
  const type = remote.getByRole('group', { name: "Types d'équipements" }).getByRole('checkbox').first()
  await type.uncheck()
  await expect(type).toBeEnabled()
  await remote.getByRole('button', { name: 'Pendant 3 h' }).click()
  await expect(remote.getByText(/Aucune notification jusqu'à/)).toBeVisible()
  await shot(remote, 'notifications')
  await remote.reload()
  await expect(type).not.toBeChecked()
  await remote.getByRole('button', { name: 'Reprendre maintenant' }).click()
  await expect(remote.getByRole('button', { name: 'Pendant 3 h' })).toBeVisible()
  await type.check()
  if (info.project.name === 'chromium') await notify(remote, shot)

  // Without news from the site, nothing passes for current.
  await remote.route('**/api/status', async (route) => {
    const answer = await route.fetch()
    await route.fulfill({ response: answer, json: { ...((await answer.json()) as object), frozenSince: new Date(Date.now() - 600_000).toISOString() } })
  })
  await remote.goto('/')
  await expect(remote.getByText(/Données figées depuis \d\d:\d\d/)).toBeVisible()
  await expect(remote.locator('.app.stale')).toHaveCount(1)
  await remote.emulateMedia({ colorScheme: 'dark' })
  await shot(remote, 'donnees-figees-sombre')
  await remote.goto('/notifications')
  await expect(remote.getByRole('heading', { name: 'Cet appareil' })).toBeVisible()
  await shot(remote, 'notifications-sombre')
  await browser.close()

  await menu(page, 'Instance en ligne')
  await page.getByRole('button', { name: 'Retirer' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Retirer' }).click()
  await expect(page.getByText('Liaison retirée.')).toBeVisible()
})

// The push service of the browser is out of reach here: its two ends are
// imitated, the subscription and the arrival of a message.
async function notify(page: Page, shot: (p: Page, name: string) => Promise<unknown>): Promise<void> {
  await page.context().grantPermissions(['notifications'], { origin: online })
  await page.addInitScript(() => {
    let made = false
    const fake = {
      unsubscribe: () => Promise.resolve(!(made = false)),
      toJSON: () => ({ endpoint: 'https://fcm.googleapis.com/fcm/send/e2e', expirationTime: null, keys: { p256dh: 'BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8', auth: 'BTBZMqHH6r4Tts7J_aSIgg' } }),
    }
    PushManager.prototype.subscribe = () => Promise.resolve(((made = true), fake) as unknown as PushSubscription)
    PushManager.prototype.getSubscription = () => Promise.resolve((made ? fake : null) as unknown as PushSubscription)
  })
  await page.reload()
  await page.getByRole('button', { name: 'Activer les notifications' }).click()
  await expect(page.getByText('Notifications activées sur cet appareil.')).toBeVisible()
  await checkLayout(page)
  await shot(page, 'notifications-activees')

  const cdp = await page.context().newCDPSession(page)
  const registered = new Promise<string>((resolve) => {
    cdp.on('ServiceWorker.workerRegistrationUpdated', (e) => {
      const id = e.registrations[0]?.registrationId
      if (id) resolve(id)
    })
  })
  await cdp.send('ServiceWorker.enable')
  const message = { title: 'PRODUCTION · sw-1 en panne', body: '3 équipements injoignables.', tag: 'outage-1', url: '/suivi', important: true }
  await cdp.send('ServiceWorker.deliverPushMessage', { origin: online, registrationId: await registered, data: JSON.stringify(message) })
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const list = await (await navigator.serviceWorker.ready).getNotifications()
        return list.map((n) => [n.title, n.body, n.tag, n.requireInteraction, (n.data as { url: string }).url])
      }),
    )
    .toEqual([[message.title, message.body, message.tag, true, '/suivi']])

  await page.getByRole('button', { name: 'Désactiver' }).click()
  await expect(page.getByText('Notifications désactivées sur cet appareil.')).toBeVisible()
}
