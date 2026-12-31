import { expect, test, type Page } from '@playwright/test'
import { accounts, checkLayout, menu, nav, signIn } from './common'

// After the other files: it uses their plans and their devices.
interface Known {
  id: number
  name: string
  deployment: { planId: number } | null
}
async function known(page: Page): Promise<{ devices: Known[]; links: { id: number }[]; events: { id: number; active: boolean }[] }> {
  return (await (await page.request.get('/api/state')).json()) as { devices: Known[]; links: { id: number }[]; events: { id: number; active: boolean }[] }
}
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString()

/** Opens a device from the search of the map. */
async function open(page: Page, words: string, name: string): Promise<void> {
  await page.getByRole('button', { name: 'Rechercher' }).click()
  await page.getByLabel('Nom, numéro ou IP').fill(words)
  await page.locator('.sheet').getByRole('button', { name }).click()
}

/** Makes the server tell that a switch is down, with what is behind it. */
async function breakSwitch(page: Page, path: string, name: string, behind: string[]): Promise<void> {
  await page.route(path, async (route) => {
    const answer = await route.fetch()
    const s = (await answer.json()) as { devices: Record<string, unknown>; alerts: unknown[] }
    const { devices } = (await (await page.request.get(path.includes('/tv/') ? '/api/tv/state' : '/api/state')).json()) as { devices: Known[] }
    const id = (n: string) => devices.find((d) => d.name === n)?.id ?? 0
    s.devices[id(name)] = { state: 'down', since: ago(3), seen: true }
    for (const n of behind) s.devices[id(n)] = { state: 'unreachable', since: ago(3), seen: true }
    s.alerts = [{ deviceId: id(name), since: ago(3), behind: behind.map(id) }]
    await route.fulfill({ response: answer, json: s })
  })
}

test.describe.configure({ mode: 'serial' })

test('link devices from the map, change the ports, undo', async ({ page }, info) => {
  await signIn(page, accounts.administrator)
  await open(page, '5200 1', 'sw-5200tx-001')
  const links = page.getByRole('region', { name: 'Voisins' })
  await expect(links.getByText('Aucun lien connu.')).toBeVisible()
  await links.getByLabel(/Le serveur est raccordé ici/).check()
  await expect(links.getByText('Raccordé au serveur.')).toBeVisible()
  await links.getByRole('button', { name: 'Relier à…' }).click()
  await page.getByRole('button', { name: 'Chercher par nom' }).click()
  await links.getByLabel("Chercher l'autre équipement").fill('5200 3')
  await links.getByRole('button', { name: /sw-5200tx-003/ }).click()
  await links.getByLabel('Port local').fill('Gi1/0/3')
  await checkLayout(page)
  await links.getByRole('button', { name: 'Relier', exact: true }).click()
  await expect(links.getByText('Relié à sw-5200tx-003.')).toBeVisible()
  await expect(links.getByText('Gi1/0/3 → port inconnu')).toBeVisible()
  await links.getByRole('button', { name: 'Modifier le lien avec sw-5200tx-003' }).click()
  await links.getByLabel('Port distant').fill('Et48')
  await links.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(links.getByText('Gi1/0/3 → Et48')).toBeVisible()
  await links.getByRole('button', { name: 'Supprimer le lien avec sw-5200tx-003' }).click()
  await expect(links.getByText('Aucun lien connu.')).toBeVisible()
  await links.getByRole('button', { name: 'Annuler' }).click()
  await expect(links.getByText('Gi1/0/3 → Et48')).toBeVisible()
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-liens-fiche.png` })
  // The other device is touched on the plan: linked at once.
  await links.getByRole('button', { name: 'Relier à…' }).click()
  await expect(page.getByText('Relier sw-5200tx-001')).toBeVisible()
  await expect(page.locator('.sheet')).toHaveCount(0)
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-liens-toucher.png` })
  const touch = (name: string) => page.locator(`.map .marker-point[aria-label^="${name}"] .marker`).click()
  await touch('sw-5200tx-003')
  await expect(page.getByText('sw-5200tx-003 est déjà relié à sw-5200tx-001.')).toBeVisible()
  await touch('sw-5200tx-035')
  await expect(links.getByText('Relié à sw-5200tx-035.')).toBeVisible()
  await expect(links.getByRole('button', { name: 'Modifier le lien avec sw-5200tx-035' })).toBeVisible()
  await page.screenshot({ path: `test-results/screens/${info.project.name}-liens-touche.png` })
  await links.getByRole('button', { name: 'Annuler' }).click()
  await expect(links.getByRole('button', { name: 'Modifier le lien avec sw-5200tx-035' })).toHaveCount(0)
  // It may be on another plan.
  await links.getByRole('button', { name: 'Relier à…' }).click()
  await page.getByRole('button', { name: /^Mezzanine/ }).click()
  await expect(page.getByText('Relier sw-5200tx-001')).toBeVisible()
  const group = page.locator('.map .marker-point[aria-label*=" équipements"] > *')
  const single = page.locator('.map .marker-point:not([aria-label*=" équipements"]) .marker')
  await expect(group.or(single).first()).toBeVisible()
  // A group comes apart when it is touched.
  for (let i = 0; i < 6 && (await single.count()) === 0; i++) {
    await group.first().click()
    await page.waitForTimeout(400)
  }
  await single.first().click()
  await expect(links.getByText(/^Relié à /)).toBeVisible()
  await links.getByRole('button', { name: 'Annuler' }).click()
  await page.getByRole('button', { name: /^Halls 1 et 2/ }).click()
  // On a computer: Shift and a click, for several in a row, even if the mouse trembles.
  await expect(links.getByText('Annulé.')).toBeVisible()
  await page.getByRole('button', { name: 'Fermer' }).click()
  await open(page, '5200 1', 'sw-5200tx-001')
  await page.keyboard.down('Shift')
  await touch('sw-5200tx-035')
  const spot = await page.locator('.map .marker-point[aria-label^="sw-5200tx-036"] .marker').boundingBox()
  if (!spot) throw new Error('not on the screen')
  await page.mouse.move(spot.x + 10, spot.y + 10)
  await page.mouse.down()
  await page.mouse.move(spot.x + 13, spot.y + 12)
  await page.mouse.up()
  await page.mouse.click(40, 130) // nothing there: a target just missed
  await page.keyboard.up('Shift')
  for (const n of ['035', '036']) await expect(links.getByRole('button', { name: `Modifier le lien avec sw-5200tx-${n}` })).toBeVisible()
  await expect(page.locator('.sheet').getByRole('heading', { level: 2 })).toHaveText('sw-5200tx-001')
  for (const n of ['035', '036']) await links.getByRole('button', { name: `Supprimer le lien avec sw-5200tx-${n}` }).click()
  await expect(links.getByRole('button', { name: /^Modifier le lien/ })).toHaveCount(1)
  // Giving up goes back to the device.
  await links.getByRole('button', { name: 'Relier à…' }).click()
  await page.getByRole('button', { name: 'Annuler', exact: true }).click()
  await expect(page.locator('.sheet').getByRole('heading', { level: 2 })).toHaveText('sw-5200tx-001')
  // The neighbour is one tap away.
  await links.getByRole('button', { name: /sw-5200tx-003/ }).first().click()
  await expect(page.locator('.sheet').getByRole('heading', { level: 2 })).toHaveText('sw-5200tx-003')
  // The server is connected once: not proposed any more.
  await expect(links.getByRole('button', { name: 'Relier à…' })).toBeVisible()
  await expect(links.getByText(/Le serveur est raccordé ici/)).toHaveCount(0)
})

test('import links, link several devices at once, and find them on the map', async ({ page }, info) => {
  await signIn(page, accounts.editor)
  await menu(page, 'Liens')
  const lines = ['Nom,Relié à,Port distant']
  for (let i = 4; i <= 18; i++) lines.push(`sw-5200tx-0${String(i).padStart(2, '0')},sw-5200tx-001,Gi1/0/${i}`)
  await page.getByLabel(/CSV des liens/).setInputFiles({ name: 'liens.csv', mimeType: 'text/csv', buffer: Buffer.from(lines.join('\n') + '\ninconnu,BORNE-001,\n') })
  await expect(page.getByText(/^15 à ajouter/)).toBeVisible()
  await expect(page.getByText(/inconnu n'est pas dans l'inventaire/)).toBeVisible()
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-liens-import.png`, fullPage: true })
  await page.getByRole('button', { name: 'Importer', exact: true }).click()
  await expect(page.getByText('Import terminé : 15 liens ajoutés, 0 complétés.')).toBeVisible()
  await expect(page.getByRole('heading', { name: '16 liens' })).toBeVisible()

  await nav(page, 'Équipements').click()
  await page.getByLabel('Rechercher').fill('BORNE')
  await page.getByLabel('Situation').selectOption({ label: 'Placés' })
  await page.getByRole('button', { name: 'Sélectionner' }).click()
  await page.getByRole('button', { name: /^Tout sélectionner/ }).click()
  await page.getByRole('button', { name: 'Relier à…' }).click()
  await page.getByLabel("Chercher l'autre équipement").fill('5200 4')
  await page.locator('.sheet').getByRole('button', { name: /sw-5200tx-004/ }).click()
  await expect(page.getByText('Reliés à sw-5200tx-004.')).toBeVisible()

  await menu(page, 'Liens')
  await page.getByText(/sans chemin connu vers le serveur/).click()
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-liens.png` })

  // Hidden by default on a phone, except those of the selected device.
  await nav(page, 'Plan').click()
  await page.getByRole('button', { name: /Halls 1 et 2/ }).click()
  await expect(page.locator('.map .wire')).toHaveCount(0)
  const toggle = page.getByRole('button', { name: 'Liens entre équipements' })
  await expect(toggle).toHaveAttribute('aria-pressed', 'false')
  await toggle.click()
  await expect(page.locator('.map .wire').first()).toBeAttached()
  await toggle.click()
  await expect(page.locator('.map .wire')).toHaveCount(0)
  await toggle.click()
  await page.getByRole('button', { name: 'Affichage et filtres' }).click()
  await page.getByRole('button', { name: 'Voir tout le plan' }).click()
  await page.getByRole('button', { name: 'Fermer' }).click()
  await expect.poll(() => page.locator('.map .wire').count()).toBeGreaterThan(10)
  await page.waitForTimeout(600)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-liens-plan.png` })
  await page.reload()
  await expect(page.locator('.map .wire').first()).toBeAttached() // remembered
})

test('one outage for a lost switch, and all that is behind it', async ({ page }, info) => {
  await signIn(page, accounts.editor)
  const { events } = await known(page)
  const event = events.find((e) => e.active)?.id
  await page.request.put(`/api/events/${event}/mode`, { data: { mode: 'live' } })
  const behind = Array.from({ length: 10 }, (_, i) => `sw-5200tx-0${String(i + 4).padStart(2, '0')}`)
  await breakSwitch(page, '**/api/status', 'sw-5200tx-001', behind)
  for (const theme of ['Sombre', 'Clair']) {
    await page.goto('/compte')
    await page.getByLabel(theme).check()
    await nav(page, 'Plan').click()
    await expect(page.getByRole('link', { name: /^Suivi ?, 1 en panne/ })).toBeVisible()
    await expect(page.getByText('sw-5200tx-001 en panne, 10 injoignables')).toBeVisible()
    await page.getByRole('button', { name: /Halls 1 et 2/ }).click()
    await page.waitForTimeout(600)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-injoignables.png` })
    await open(page, '5200 5', 'sw-5200tx-005')
    await expect(page.locator('.sheet').getByText(/^injoignable derrière sw-5200tx-001 depuis 3 min/i)).toBeVisible()
    await page.waitForTimeout(600)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-injoignable-fiche.png` })
    await nav(page, 'Suivi').click()
    await expect(page.getByRole('heading', { name: 'Pannes en cours (1)' })).toBeVisible()
    await page.getByText('10 injoignables derrière').click()
    await checkLayout(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-injoignables-suivi.png`, fullPage: true })
  }
})

test('a TV is associated by code, shows the outage, and is revoked', async ({ page, browser, baseURL }, info) => {
  const context = await browser.newContext({ ...(baseURL ? { baseURL } : {}), viewport: { width: 1920, height: 1080 }, isMobile: false, hasTouch: false })
  const tv = await context.newPage()
  await tv.goto('/tv')
  const shown = tv.getByText(/^\d{3} \d{3}$/)
  await expect(shown).toBeVisible()
  await tv.screenshot({ path: `test-results/screens/${info.project.name}-tv-code.png` })

  await signIn(page, accounts.editor)
  await menu(page, "TV d'affichage")
  await page.getByRole('button', { name: 'Associer une TV' }).click()
  await page.getByLabel('Code').fill('000')
  await page.getByLabel('Nom de la TV').fill(`Régie ${info.project.name}`)
  await page.getByRole('button', { name: 'Associer', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Code inconnu ou expiré')
  await page.getByLabel('Code').fill((await shown.textContent()) ?? '')
  await page.getByLabel('Thème').selectOption('dark')
  await page.getByLabel('Secondes par plan').fill('5')
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-ecrans.png`, fullPage: true })
  await page.getByRole('button', { name: 'Associer', exact: true }).click()
  await expect(page.getByText(/est associée\.$/)).toBeVisible()

  // It turns between the plans, without any address.
  await expect(tv.getByRole('heading', { name: 'Halls 1 et 2' })).toBeVisible()
  await expect(tv.locator('.map .marker').first()).toBeVisible()
  expect(await (await tv.request.get('/api/tv/state')).text()).not.toContain('127.99.')
  await tv.waitForTimeout(600)
  await tv.screenshot({ path: `test-results/screens/${info.project.name}-tv.png` })
  await expect(tv.getByRole('heading', { name: 'Halls 1 et 2' })).toHaveCount(0, { timeout: 15_000 })
  expect((await tv.request.get('/api/state')).status()).toBe(401)
  await expect(page.getByText('● Connectée')).toBeVisible({ timeout: 15_000 })

  // A new outage brings its plan back.
  const behind = Array.from({ length: 10 }, (_, i) => `sw-5200tx-0${String(i + 4).padStart(2, '0')}`)
  await breakSwitch(tv, '**/api/tv/status', 'sw-5200tx-001', behind)
  const id = (await known(page)).devices.find((d) => d.name === 'BORNE-004')?.id
  await page.request.post('/api/devices/bulk', { data: { action: 'maintenance', ids: [id] } }) // something to read
  await expect(tv.getByRole('alert')).toContainText('sw-5200tx-001 en panne, 10 injoignables')
  await expect(tv.getByRole('heading', { name: 'Halls 1 et 2' })).toBeVisible()
  await expect(tv.locator('.marker.selected.down')).toBeVisible()
  await tv.waitForTimeout(600)
  await tv.screenshot({ path: `test-results/screens/${info.project.name}-tv-panne.png` })
  await page.request.post('/api/devices/bulk', { data: { action: 'service', ids: [id] } })

  // Without the server, nobody can take the states for current.
  await context.setOffline(true)
  await page.request.post('/api/devices/bulk', { data: { action: 'maintenance', ids: [id] } })
  await expect(tv.getByText('Connexion perdue')).toBeVisible({ timeout: 15_000 })
  await tv.screenshot({ path: `test-results/screens/${info.project.name}-tv-perdue.png` })
  await context.setOffline(false)
  await page.request.post('/api/devices/bulk', { data: { action: 'service', ids: [id] } })
  await expect(tv.getByText('Connexion perdue')).toHaveCount(0, { timeout: 15_000 })

  // The settings apply at once, and the association survives a restart.
  await page.getByRole('button', { name: 'Régler' }).click()
  await page.getByLabel('Thème').selectOption('light')
  await page.getByLabel(/Montrer les adresses IP/).check()
  await expect(tv.locator('.map .marker.group')).not.toHaveCount(0)
  await page.getByLabel(/Regrouper les équipements proches/).uncheck()
  await page.screenshot({ path: `test-results/screens/${info.project.name}-tv-reglages.png`, fullPage: true })
  await page.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(tv.locator('.map .marker').first()).toBeVisible()
  await expect(tv.locator('.map .marker.group')).toHaveCount(0)
  await expect(page.getByText(/sans regroupement/)).toBeVisible()
  await expect(tv.locator('html')).toHaveAttribute('data-theme', 'light')
  await tv.reload()
  await expect(tv.getByRole('alert')).toContainText('127.99.3.1')
  await tv.waitForTimeout(1200)
  await tv.screenshot({ path: `test-results/screens/${info.project.name}-tv-clair.png` })
  await page.getByRole('button', { name: 'Dissocier' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Dissocier' }).click()
  await expect(tv.getByText(/^\d{3} \d{3}$/)).toBeVisible({ timeout: 15_000 })
  await context.close()

  // Leaves the event as it was for the other browser.
  const { events, links } = await known(page)
  for (const l of links) await page.request.delete(`/api/links/${l.id}`)
  await page.request.put(`/api/events/${events.find((e) => e.active)?.id}/mode`, { data: { mode: 'setup' } })
})
