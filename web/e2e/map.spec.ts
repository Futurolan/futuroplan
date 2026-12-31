import { expect, test, type Locator, type Page } from '@playwright/test'
import { accounts, checkLayout, menu, nav, signIn } from './common'

const plans = '../testdata/plans/'

/** Fictional inventory: 40 access switches, 10 PoE, 12 access points. */
function csv(): string {
  const lines = ['Nom;Type;Marque;Modèle;Adresse MAC;IP']
  const series = (n: number, prefix: string, rest: (i: number) => string) => {
    for (let i = 1; i <= n; i++) lines.push(prefix + String(i).padStart(3, '0') + ';' + rest(i))
  }
  series(40, 'sw-5200tx-', (i) => `Access Switch;Arista;5200TX;;127.99.3.${i}`)
  series(10, 'sw-4100x-poe-', (i) => `PoE Access Switch;Cisco;4100X;;127.99.6.${i}`)
  series(12, 'BORNE-', (i) => `Borne wifi;Aruba;AP-305;02:00:00:00:00:${String(i).padStart(2, '0')};127.99.10.${i}`)
  return lines.join('\r\n')
}

interface Placed {
  name: string
  deployment: { planId: number; x: number; y: number } | null
}
async function positions(page: Page): Promise<Record<string, string>> {
  const { devices } = (await (await page.request.get('/api/state')).json()) as { devices: Placed[] }
  return Object.fromEntries(devices.filter((d) => d.deployment?.planId).map((d) => [d.name, `${d.deployment?.planId}:${d.deployment?.x},${d.deployment?.y}`]))
}

/** Waits for the tiles, which fade in, so that screenshots show the plan. */
async function drawn(page: Page): Promise<void> {
  await expect(page.locator('.leaflet-tile-loaded').first()).toBeVisible()
  await expect.poll(() => page.locator('.leaflet-tile').evaluateAll((tiles) => tiles.every((t) => getComputedStyle(t).opacity === '1'))).toBe(true)
}

/** Moves the plan with a finger, like someone aiming with the crosshair. */
async function drag(page: Page, dx: number, dy: number): Promise<void> {
  const box = await page.locator('.map').boundingBox()
  if (!box) throw new Error('no map')
  const x = box.x + box.width / 2
  const y = box.y + 120
  await page.mouse.move(x, y)
  await page.mouse.down()
  await page.mouse.move(x + dx / 2, y + dy / 2)
  await page.mouse.move(x + dx, y + dy)
  // Without inertia: the finger stops before leaving the screen.
  await page.waitForTimeout(80)
  await page.mouse.up()
}

/** Drags an element with the pointer, from a little beside its centre. */
async function dragElement(page: Page, element: Locator, dx: number, dy: number, key?: string): Promise<void> {
  // Once a move is stored, the marker is drawn again: for an instant, it has no place.
  let box = await element.boundingBox()
  await expect.poll(async () => (box ??= await element.boundingBox()) !== null).toBe(true)
  if (!box) throw new Error('nothing to drag')
  const x = box.x + box.width / 2 + 5
  const y = box.y + box.height / 2 + 3
  await page.mouse.move(x, y)
  if (key) await page.keyboard.down(key)
  await page.mouse.down()
  await page.mouse.move(x + dx / 2, y + dy / 2)
  await page.mouse.move(x + dx, y + dy)
  await page.waitForTimeout(80) // without inertia, which would throw the plan away
  await page.mouse.up()
  if (key) await page.keyboard.up(key)
}

/** Progress of a type or a role, as told in the monitoring page. */
async function kindLine(page: Page, name: string): Promise<string> {
  await nav(page, 'Suivi').click()
  await page.getByRole('button', { name: 'Par rôle' }).click()
  return page.locator('.progress').filter({ has: page.locator('strong').getByText(name, { exact: true }) }).locator('small').innerText()
}

const point = (position = '') => position.split(/[:,]/).slice(1).map(Number)

test.describe.configure({ mode: 'serial' })

// The end of phase 1, as written in the specification.
test('50 devices are placed by phone on 2 plans, then a plan is replaced and none moves', async ({ page, browser, baseURL }, info) => {
  test.setTimeout(240_000)
  const event = `LAN ${info.project.name} ${info.retry}`
  await signIn(page, accounts.administrator)
  await menu(page, 'Événements')
  await page.getByRole('button', { name: 'Créer un événement' }).click()
  await page.getByLabel('Nom').fill(event)
  await page.getByRole('button', { name: 'Créer', exact: true }).click()
  await expect(page.getByText(`${event} créé.`)).toBeVisible()
  const activate = page.getByRole('region', { name: event }).getByRole('button', { name: 'Activer' })
  if (await activate.isVisible()) {
    await activate.click()
    await page.getByRole('dialog').getByRole('button', { name: 'Activer' }).click()
  }
  await expect(page.getByRole('heading', { name: `${event} · actif` })).toBeVisible()

  await menu(page, 'Importer un CSV')
  await page.locator('input[type=file]').setInputFiles({ name: 'inventaire.csv', mimeType: 'text/csv', buffer: Buffer.from(csv()) })
  await expect(page.getByRole('region', { name: 'Aperçu' })).toContainText('0 en erreur')
  await checkLayout(page)
  await page.getByRole('button', { name: 'Importer', exact: true }).click()
  // The inventory is common to the events: the second browser finds it up to date.
  const imported = info.project.name === 'chromium' && info.retry === 0 ? 'Import terminé' : "l'inventaire est déjà à jour"
  await expect(page.getByText(imported)).toBeVisible()

  await menu(page, 'Plans')
  await page.locator('input[type=file]').setInputFiles(plans + 'halls-v1.pdf')
  await page.getByLabel('Nom du plan, page 1').fill('Halls 1 et 2')
  await page.getByLabel('Nom du plan, page 2').fill('Mezzanine')
  await checkLayout(page)
  await page.getByRole('button', { name: 'Créer 2 plans' }).click()
  await expect(page.getByRole('button', { name: 'Remplacer le plan' }).or(page.getByText('Remplacer le plan'))).toHaveCount(2, { timeout: 60_000 })

  // Another person watches.
  const other = await browser.newPage({ ...(baseURL ? { baseURL } : {}), viewport: { width: 375, height: 720 } })
  await signIn(other, accounts.viewer)
  await expect(other.getByRole('button', { name: /Halls 1 et 2/ })).toBeVisible()

  await nav(page, 'Plan').click()
  await expect(page.locator('.leaflet-tile-loaded').first()).toBeVisible()
  await page.getByRole('button', { name: /^Placer/ }).click()
  await expect(page.getByRole('heading', { name: 'À placer' })).toBeVisible()
  // The number alone: 1 gives every final number 1, and only them.
  await page.getByLabel('Filtrer par numéro ou par nom').fill('1')
  await expect(page.locator('.sheet .row')).toHaveText([/sw-5200tx-001/, /sw-4100x-poe-001/, /BORNE-001/])
  // Whatever the model: an access point is an access point.
  await page.getByLabel('Type ou rôle').selectOption('Borne wifi')
  await expect(page.locator('.sheet .row')).toHaveText([/BORNE-001/])
  await page.getByLabel('Type ou rôle').selectOption('Tous les types et rôles')
  await page.locator('.sheet').getByRole('button', { name: 'sw-5200tx-001' }).click()
  await checkLayout(page)

  const bar = page.locator('.bar .device strong')
  const place = async (name: string, dx: number, dy: number) => {
    await expect(bar).toHaveText(name)
    await drag(page, dx, dy)
    await page.getByRole('button', { name: 'Placer ici' }).click()
  }
  // The next of the series is already selected.
  for (let i = 1; i <= 30; i++) await place(`sw-5200tx-${String(i).padStart(3, '0')}`, i % 6 === 0 ? 60 : -12, i % 6 === 0 ? -14 : 0)
  await expect(bar).toHaveText('sw-5200tx-031')
  await expect(page.getByRole('button', { name: /Halls 1 et 2 30/ })).toBeVisible()
  await expect(other.getByRole('button', { name: /Halls 1 et 2 30/ })).toBeVisible()

  await page.getByRole('button', { name: /Mezzanine/ }).click()
  await page.getByRole('button', { name: 'Choisir un autre' }).click()
  await page.locator('.sheet').getByRole('button', { name: 'sw-4100x-poe-001' }).click()
  for (let i = 1; i <= 10; i++) await place(`sw-4100x-poe-${String(i).padStart(3, '0')}`, i % 5 === 0 ? 48 : -12, i % 5 === 0 ? -14 : 0)
  // End of the series: the list comes back.
  await page.locator('.sheet').getByRole('button', { name: 'BORNE-001' }).click()
  for (let i = 1; i <= 10; i++) await place(`BORNE-${String(i).padStart(3, '0')}`, i % 5 === 0 ? 48 : -12, i % 5 === 0 ? -14 : 0)
  await expect(page.getByRole('button', { name: /Mezzanine 20/ })).toBeVisible()
  await page.getByRole('button', { name: 'Terminer' }).click()

  const before = await positions(page)
  expect(Object.keys(before)).toHaveLength(50)
  // Each one exactly where the finger brought it: the plan never moves by itself.
  const placed = (i: number) => (before[`sw-5200tx-${String(i).padStart(3, '0')}`] ?? '').split(/[:,]/).slice(1).map(Number) as [number, number]
  const step = placed(2)[0] - placed(1)[0]
  expect(step).toBeGreaterThan(0)
  for (let i = 2; i <= 30; i++) {
    const [dx, dy] = [placed(i)[0] - placed(i - 1)[0], placed(i)[1] - placed(i - 1)[1]]
    expect(dx, `horizontal move ${i}`).toBeCloseTo(i % 6 === 0 ? -5 * step : step, 0)
    expect(dy, `vertical move ${i}`).toBeCloseTo(i % 6 === 0 ? (14 / 12) * step : 0, 0)
  }

  await menu(page, 'Plans')
  await page.getByRole('region', { name: 'Halls 1 et 2' }).locator('input[type=file]').setInputFiles(plans + 'halls-v2.pdf')
  await page.getByRole('link', { name: "Voir l'aperçu" }).click({ timeout: 60_000 })
  await expect(page.getByText('Aperçu de halls-v2.pdf')).toBeVisible()
  await expect(page.getByText('Le format de page diffère')).toBeVisible()
  await expect(page.getByText('30 équipements')).toBeVisible()
  await checkLayout(page)
  await drawn(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-apercu.png` })
  await page.getByRole('button', { name: 'Remplacer le plan' }).click()
  await expect(page.getByText('nouveau plan affiché')).toBeVisible()
  expect(await positions(page)).toEqual(before)

  // Back to the previous version, in one action.
  await menu(page, 'Plans')
  await page.getByText('1 version précédente').click()
  await page.getByRole('button', { name: 'Revenir à ce plan' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Revenir à ce plan' }).click()
  await expect(page.getByText('halls-v1.pdf est affiché.')).toBeVisible()
  expect(await positions(page)).toEqual(before)
  await other.close()
})

test('the map shows, finds and moves a device, in both themes', async ({ page }, info) => {
  await signIn(page, accounts.editor)
  for (const theme of ['Sombre', 'Clair']) {
    await menu(page, 'Mon compte')
    await page.getByLabel(theme).check()
    await nav(page, 'Équipements').click()
    for (const maker of ['Arista', 'Aruba', 'Cisco']) await expect(page.getByRole('img', { name: maker }).first()).toBeVisible()
    await checkLayout(page)
    await page.getByRole('img', { name: 'Cisco' }).first().scrollIntoViewIfNeeded()
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-marques.png` })
    await nav(page, 'Plan').click()
    await page.getByRole('button', { name: /Halls 1 et 2/ }).click()
    await expect(page.locator(`.leaflet-tile-loaded[src*="/${theme === 'Sombre' ? 'dark' : 'light'}/"]`).first()).toBeVisible()
    await checkLayout(page)
    await drawn(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-plan.png` })
    await page.getByRole('button', { name: 'Rechercher' }).click()
    await page.getByLabel('Nom, numéro ou IP').fill('5200 14')
    await page.locator('.sheet').getByRole('button', { name: /sw-5200tx-014/ }).click()
    await expect(page.getByRole('heading', { name: 'sw-5200tx-014' })).toBeVisible()
    await expect(page.locator('.sheet .logo')).toBeVisible()
    await expect(page.locator('.marker.selected')).toHaveText('14')
    await page.waitForTimeout(500)
    await checkLayout(page)
    await drawn(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-fiche.png` })
    await page.getByRole('button', { name: 'Fermer' }).click()
  }

  // Showing a device zoomed in: one tap shows the whole plan again.
  const whole = page.getByRole('button', { name: 'Voir tout le plan' })
  await expect(whole).toBeVisible()
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-plan-zoome.png` })
  await whole.click()
  await expect(whole).toHaveCount(0)
  await drawn(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-plan-entier.png` })

  const before = await positions(page)
  await page.getByRole('button', { name: 'Rechercher' }).click()
  await page.getByLabel('Nom, numéro ou IP').fill('127.99.3.14')
  await page.locator('.sheet').getByRole('button', { name: /sw-5200tx-014/ }).click()
  await page.getByRole('button', { name: 'Déplacer' }).click()
  await expect(page.getByText('Fais-le glisser')).toBeVisible()
  await checkLayout(page)
  await drawn(page)
  await expect(whole).toBeVisible()
  await page.screenshot({ path: `test-results/screens/${info.project.name}-deplacement.png` })
  // Stored as soon as it is released, without any question.
  await dragElement(page, page.locator('.marker.moving'), 40, 30)
  await expect.poll(async () => (await positions(page))['sw-5200tx-014']).not.toBe(before['sw-5200tx-014'])
  const [x0 = 0, y0 = 0] = point(before['sw-5200tx-014'])
  const [x1 = 0, y1 = 0] = point((await positions(page))['sw-5200tx-014'])
  expect((x1 - x0) / (y1 - y0)).toBeCloseTo(40 / 30, 1)
  await page.getByRole('button', { name: 'Terminer' }).click()

  await menu(page, 'Dernières actions')
  await page.getByRole('button', { name: 'Annuler : sw-5200tx-014 déplacé' }).first().click()
  await page.getByRole('dialog').getByRole('button', { name: "Annuler l'action" }).click()
  await expect(page.getByText('Annulé.', { exact: true })).toBeVisible()
  expect(await positions(page)).toEqual(before)
})

test('a device removed from the plan is a spare: neither monitored nor missing', async ({ page }, info) => {
  await signIn(page, accounts.editor)
  const before = await positions(page)
  const spares = Number(/(\d+) en spare/.exec(await kindLine(page, 'Accès'))?.[1] ?? 0)
  await nav(page, 'Équipements').click()
  await page.getByLabel('Rechercher').fill('5200-014')
  await page.locator('.row').getByText('sw-5200tx-014').click()
  await page.locator('.sheet').getByRole('button', { name: 'Retirer du plan' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Retirer du plan' }).click()
  await expect(page.locator('.sheet').getByText('non placé')).toBeVisible()
  await expect(page.locator('.sheet').getByRole('button', { name: 'Placer' })).toBeVisible()
  await expect(page.locator('.sheet').getByRole('button', { name: 'Maintenance' })).toHaveCount(0)
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-spare-fiche.png` })
  await page.getByRole('button', { name: 'Fermer' }).click()
  await page.getByLabel('Situation').selectOption('Non placés')
  await expect(page.locator('.row')).toHaveCount(1)
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-spare-liste.png` })
  expect(await kindLine(page, 'Accès')).toContain(`${spares + 1} en spare`)
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-spare-suivi.png`, fullPage: true })

  await menu(page, 'Dernières actions')
  await page.getByRole('button', { name: 'Annuler : sw-5200tx-014 retiré du plan' }).first().click()
  await page.getByRole('dialog').getByRole('button', { name: "Annuler l'action" }).click()
  await expect(page.getByText('Annulé.', { exact: true })).toBeVisible()
  expect(await positions(page)).toEqual(before)
})

test('the shown area is chosen by its corners and survives a new plan', async ({ page }, info) => {
  test.setTimeout(90_000)
  await signIn(page, accounts.editor)
  const before = await positions(page)
  await menu(page, 'Plans')
  const plan = page.getByRole('region', { name: 'Halls 1 et 2' })
  await plan.getByRole('link', { name: 'Choisir la zone affichée' }).click()
  await expect(page.locator('.handle')).toHaveCount(4)
  await checkLayout(page)
  await drawn(page)
  await dragElement(page, page.getByTitle('Coin en bas à droite'), -50, -20)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-zone.png` })
  await page.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText('Zone enregistrée')).toBeVisible()
  await expect(page.locator('.plan-mask')).toHaveCount(1)
  const crop = async () => {
    const st = (await (await page.request.get('/api/state')).json()) as { plans: { name: string; crop: { x0: number; x1: number } | null }[] }
    return st.plans.find((p) => p.name === 'Halls 1 et 2')?.crop
  }
  const chosen = await crop()
  expect(chosen?.x1).toBeGreaterThan(chosen?.x0 ?? 0)

  await menu(page, 'Plans')
  await plan.locator('input[type=file]').setInputFiles(plans + 'halls-v2.pdf')
  await page.getByRole('link', { name: "Voir l'aperçu" }).click({ timeout: 60_000 })
  await expect(page.getByText('la zone affichée ne change pas')).toBeVisible()
  await page.getByRole('button', { name: 'Remplacer le plan' }).click()
  await expect(page.getByText('nouveau plan affiché')).toBeVisible()
  expect(await crop()).toEqual(chosen)
  expect(await positions(page)).toEqual(before)

  await page.getByRole('button', { name: 'Affichage et filtres' }).click()
  await page.getByRole('button', { name: 'Choisir la zone affichée' }).click()
  await page.getByRole('button', { name: 'Tout afficher' }).click()
  await expect(page.locator('.plan-mask')).toHaveCount(0)
  expect(await positions(page)).toEqual(before)
})

test('another event is prepared and consulted without changing what the others see', async ({ page, browser, baseURL }, info) => {
  test.setTimeout(90_000)
  await signIn(page, accounts.administrator)
  const before = await positions(page)
  const name = `Suivante ${info.project.name} ${info.retry}`
  await page.getByRole('link', { name: /^Événement .*, changer/ }).click()
  await page.getByRole('button', { name: 'Créer un événement' }).click()
  await page.getByLabel('Nom').fill(name)
  await page.getByLabel('Début').fill('2028-03-25T10:00')
  await page.getByLabel('Fin').fill('2028-03-27T16:00')
  await checkLayout(page)
  await page.getByRole('button', { name: 'Créer', exact: true }).click()
  await expect(page.getByRole('region', { name })).toContainText('Production du 25/03/2028 10:00 au 27/03/2028 16:00')
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-evenements.png`, fullPage: true })

  // The plan is given to the other event while it is imported.
  await menu(page, 'Plans')
  await page.locator('label', { hasText: 'Importer un plan' }).locator('input').setInputFiles(plans + 'halls-v1.pdf')
  await page.getByRole('main').getByLabel('Événement').selectOption(name)
  await page.getByLabel('Nom du plan, page 1').fill('Hall C')
  await page.getByRole('button', { name: 'Créer le plan' }).click()
  await expect(page.getByText(`Tu consultes ${name}`)).toBeVisible()
  await expect(page.getByRole('region', { name: 'Hall C' }).getByText('Remplacer le plan')).toBeVisible({ timeout: 60_000 })
  await nav(page, 'Plan').click()
  await page.getByRole('button', { name: /^Placer/ }).click()
  await page.locator('.sheet').getByRole('button', { name: 'BORNE-001' }).click()
  await page.getByRole('button', { name: 'Placer ici' }).click()
  await expect(page.getByRole('button', { name: /Hall C 1/ })).toBeVisible()
  await checkLayout(page)
  await drawn(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-autre-evenement.png` })

  // The active event did not change, for anyone.
  expect(await positions(page)).toEqual(before)
  const other = await browser.newPage({ ...(baseURL ? { baseURL } : {}), viewport: { width: 375, height: 720 } })
  await signIn(other, accounts.viewer)
  await expect(other.getByRole('button', { name: /Halls 1 et 2/ })).toBeVisible()
  await other.getByRole('link', { name: /^Événement .*, changer/ }).click()
  await expect(other.getByRole('button', { name: 'Activer' })).toHaveCount(0)
  await other.getByRole('region', { name }).getByRole('button', { name: 'Consulter' }).click()
  await expect(other.getByRole('button', { name: /Hall C 1/ })).toBeVisible()
  await other.close()

  await page.getByRole('button', { name: /^Revenir à/ }).click()
  await expect(page.getByRole('button', { name: /Halls 1 et 2/ })).toBeVisible()
  await expect(page.getByText('Tu consultes')).toBeHidden()
})

test('a placement made without network is kept, shown as such, then sent', async ({ page, context }) => {
  await signIn(page, accounts.editor)
  await page.getByRole('button', { name: /^Placer/ }).click()
  await page.locator('.sheet').getByRole('button', { name: 'BORNE-011' }).click()
  await context.setOffline(true)
  await page.getByRole('button', { name: 'Placer ici' }).click()
  await expect(page.getByText('BORNE-011 : placement non enregistré.')).toBeVisible()
  await context.setOffline(false)
  // Even after a reload.
  await page.reload()
  await expect(page.getByText('BORNE-011 : placement non enregistré.')).toBeVisible()
  expect((await positions(page))['BORNE-011']).toBeUndefined()
  await page.getByRole('button', { name: 'Renvoyer' }).click()
  await expect(page.getByText('placement non enregistré')).toBeHidden()
  await expect.poll(async () => (await positions(page))['BORNE-011']).toBeDefined()
})

test('a failed device is replaced by phone, and the new one keeps its address', async ({ page }) => {
  await signIn(page, accounts.editor)
  const before = await positions(page)
  await nav(page, 'Équipements').click()
  await page.getByLabel('Rechercher').fill('5200 2')
  await page.getByRole('button', { name: /sw-5200tx-002/ }).click()
  await page.getByRole('button', { name: 'Remplacer' }).click()
  await page.getByLabel('Chercher le nouvel équipement').fill('35')
  await page.getByRole('button', { name: 'sw-5200tx-035' }).click()
  await expect(page.getByText('garde sa propre adresse : 127.99.3.35')).toBeVisible()
  await checkLayout(page)
  await page.getByRole('button', { name: 'Remplacer' }).click()
  await expect(page.getByRole('heading', { name: 'sw-5200tx-035' })).toBeVisible()
  const after = await positions(page)
  expect(after['sw-5200tx-035']).toBe(before['sw-5200tx-002'])
  expect(after['sw-5200tx-002']).toBeUndefined()
  await page.getByRole('button', { name: 'Historique' }).click()
  await expect(page.getByText('sw-5200tx-002 remplacé par sw-5200tx-035').first()).toBeVisible()
})

test.describe('on a computer', () => {
  test.use({ viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false })

  test('a click places the selected device and goes on with the series', async ({ page }, info) => {
    await signIn(page, accounts.editor)
    await page.getByRole('button', { name: /^Placer/ }).click()
    await page.locator('.sheet').getByRole('button', { name: 'sw-5200tx-036' }).click()
    const before = Object.keys(await positions(page)).length
    const at = async (x: number, y: number) => {
      const box = await page.locator('.map').boundingBox()
      await page.mouse.click((box?.x ?? 0) + x, (box?.y ?? 0) + y)
    }
    await at(425, 300)
    await expect(page.locator('.bar .device strong')).toHaveText('sw-5200tx-037')
    await at(525, 300)
    await expect(page.locator('.bar .device strong')).toHaveText('sw-5200tx-038')
    await expect.poll(async () => Object.keys(await positions(page)).length).toBe(before + 2)
    await drawn(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-ordinateur.png` })
    await page.keyboard.press('Control+z')
    await expect(page.getByText('Annulé : sw-5200tx-037')).toBeVisible()
    expect(Object.keys(await positions(page))).toHaveLength(before + 1)
  })

  test('Ctrl and a drag move a device while others are being placed', async ({ page }) => {
    await signIn(page, accounts.editor)
    await page.getByRole('button', { name: /^Placer/ }).click()
    await page.locator('.sheet').getByRole('button', { name: 'sw-5200tx-038' }).click()
    const box = await page.locator('.map').boundingBox()
    await page.mouse.click((box?.x ?? 0) + 725, (box?.y ?? 0) + 200)
    const bar = page.locator('.bar .device strong')
    await expect(bar).toHaveText('sw-5200tx-039')
    await expect.poll(async () => (await positions(page))['sw-5200tx-038']).toBeDefined()
    const before = await positions(page)
    // Close enough to tell the devices apart.
    await page.mouse.move((box?.x ?? 0) + 725, (box?.y ?? 0) + 200)
    for (let i = 0; i < 6; i++) await page.mouse.wheel(0, -200)
    const marker = page.getByRole('button', { name: /^sw-5200tx-038,/ }).locator('.marker')
    await expect(marker).toBeVisible()
    await page.waitForTimeout(600)

    await dragElement(page, marker, 60, 40, 'Control')
    await expect(page.getByText('sw-5200tx-038 déplacé.')).toBeVisible()
    await expect.poll(async () => (await positions(page))['sw-5200tx-038']).not.toBe(before['sw-5200tx-038'])
    await expect(marker).not.toHaveClass(/unsaved/) // drawn again once stored
    // A click moves nothing, places nothing, and the next one is still waiting.
    await dragElement(page, marker, 0, 0, 'Control')
    await expect(bar).toHaveText('sw-5200tx-039')
    expect(Object.keys(await positions(page))).toHaveLength(Object.keys(before).length)
    await page.keyboard.press('Control+z')
    await expect.poll(() => positions(page)).toEqual(before)
    await expect(bar).toHaveText('sw-5200tx-039')
    await page.mouse.click((box?.x ?? 0) + 525, (box?.y ?? 0) + 500)
    await expect.poll(async () => (await positions(page))['sw-5200tx-039']).toBeDefined()
  })

  test('Shift and a click link devices while others are being placed', async ({ page }, info) => {
    await signIn(page, accounts.editor)
    await page.getByRole('button', { name: /^Placer/ }).click()
    const waiting = page.locator('.sheet').getByRole('button', { name: /^sw-4100x-poe-|^BORNE-|^sw-5200tx-/ })
    const [first = '', second = ''] = (await waiting.allTextContents()).map((t) => /(?:sw-4100x-poe|BORNE|sw-5200tx)-\d{3}/.exec(t)?.[0] ?? '')
    await waiting.first().click()
    const box = await page.locator('.map').boundingBox()
    const at = (x: number, y: number) => page.mouse.click((box?.x ?? 0) + x, (box?.y ?? 0) + y)
    const before = Object.keys(await positions(page)).length
    const links = async () => ((await (await page.request.get('/api/state')).json()) as { links: unknown[] }).links.length
    const linked = await links()
    await at(710, 240)
    await expect(page.locator('.bar .device strong')).toHaveText(second)
    await at(740, 270)
    await expect.poll(async () => Object.keys(await positions(page)).length).toBe(before + 2)
    const marker = (name: string) => page.locator(`.map .marker-point[aria-label^="${name}"] .marker`)
    // Close enough to tell the devices apart.
    await page.mouse.move((box?.x ?? 0) + 725, (box?.y ?? 0) + 255)
    for (let i = 0; i < 6; i++) await page.mouse.wheel(0, -200)
    await page.waitForTimeout(600)
    // The zoomed plan stays inside its frame.
    await expect(page.locator('.map')).toHaveCSS('overflow', 'hidden')
    // To the last one placed.
    const waitingFor = await page.locator('.bar .device strong').textContent()
    await marker(first).click({ modifiers: ['Shift'] })
    await expect(page.getByText(`${second} relié à ${first}.`)).toBeVisible()
    await expect.poll(links).toBe(linked + 1)
    await expect(page.locator('.bar').getByRole('button', { name: `Annuler : lien avec ${first}` })).toBeVisible()
    await page.waitForTimeout(400)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-lier-en-placant.png` })
    // A target just missed neither places nor links anything, and the next one still waits.
    await page.keyboard.down('Shift')
    await at(445, 250)
    await page.keyboard.up('Shift')
    await expect(page.locator('.bar .device strong')).toHaveText(waitingFor ?? '')
    expect(Object.keys(await positions(page))).toHaveLength(before + 2)
    await page.keyboard.press('Control+z')
    await expect(page.getByText(`${second} n'est plus relié à ${first}.`)).toBeVisible()
    await expect.poll(links).toBe(linked)
    // From another one, clicked first.
    await marker(first).click()
    await expect(marker(first)).toHaveClass(/selected/)
    await marker(second).click({ modifiers: ['Shift'] })
    await expect(page.getByText(`${first} relié à ${second}.`)).toBeVisible()
    // Everything is undone in order: the link, then both placements.
    for (let i = 0; i < 3; i++) {
      await page.locator('.bar').getByRole('button', { name: /^Annuler : / }).click()
      await page.waitForTimeout(500)
    }
    await expect.poll(links).toBe(linked)
    await expect.poll(async () => Object.keys(await positions(page)).length).toBe(before)
  })

  test('the summary beside the plan can be hidden, and stays so', async ({ page }, info) => {
    await signIn(page, accounts.viewer)
    const side = page.getByRole('complementary', { name: 'Suivi' })
    const width = async () => (await page.locator('.map').boundingBox())?.width ?? 0
    await expect(side).toBeVisible()
    const narrow = await width()
    await page.getByRole('button', { name: 'Masquer le suivi' }).click()
    await expect(side).toHaveCount(0)
    expect(await width()).toBeGreaterThan(narrow + 300)
    await expect(page.getByRole('button', { name: 'Voir tout le plan' })).toHaveCount(0)
    await checkLayout(page)
    await drawn(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-suivi-masque.png` })
    await page.reload()
    await expect(page.getByRole('button', { name: 'Afficher le suivi' })).toBeVisible()
    await expect(side).toHaveCount(0)
    await page.getByRole('button', { name: 'Afficher le suivi' }).click()
    await expect(side).toBeVisible()
    await expect.poll(width).toBe(narrow)
    await expect(page.getByRole('button', { name: 'Voir tout le plan' })).toHaveCount(0)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-suivi-affiche.png` })
  })

  test('the message of a move goes away by itself', async ({ page }) => {
    await page.clock.install()
    await signIn(page, accounts.editor)
    await page.getByRole('button', { name: 'Rechercher' }).click()
    await page.getByLabel('Nom, numéro ou IP').fill('5200 14')
    await page.locator('.sheet').getByRole('button', { name: /sw-5200tx-014/ }).click()
    const before = (await positions(page))['sw-5200tx-014']
    await dragElement(page, page.locator('.marker.selected'), 60, 20, 'Control')
    const message = page.getByText('sw-5200tx-014 déplacé.')
    await expect(message).toBeVisible()
    await page.clock.runFor(10_000)
    await expect(message).toBeVisible()
    await page.clock.runFor(6_000)
    await expect(message).toHaveCount(0)
    // It can still be undone.
    await page.keyboard.press('Control+z')
    await expect.poll(async () => (await positions(page))['sw-5200tx-014']).toBe(before)
  })

  test('Ctrl and a drag move a device at once', async ({ page }) => {
    await signIn(page, accounts.editor)
    await page.getByRole('button', { name: 'Rechercher' }).click()
    await page.getByLabel('Nom, numéro ou IP').fill('5200 14')
    await page.locator('.sheet').getByRole('button', { name: /sw-5200tx-014/ }).click()
    await expect(page.locator('.marker.selected')).toBeVisible()
    const before = (await positions(page))['sw-5200tx-014']
    const now = async () => (await positions(page))['sw-5200tx-014']
    // Without the key, the plan moves and not the device.
    await dragElement(page, page.locator('.marker.selected'), 60, 20)
    expect(await now()).toBe(before)
    await dragElement(page, page.locator('.marker.selected'), 60, 20, 'Control')
    await expect(page.getByText('sw-5200tx-014 déplacé.')).toBeVisible()
    await expect.poll(now).not.toBe(before)
    await page.keyboard.press('Control+z')
    // Shown once the marker is back on screen too.
    await expect(page.getByText('Annulé : sw-5200tx-014')).toBeVisible()
    expect(await now()).toBe(before)
    // Ctrl and a click: the device can then be adjusted several times.
    await dragElement(page, page.locator('.marker.selected'), 0, 0, 'Control')
    await expect(page.locator('.marker.moving')).toBeVisible()
    await dragElement(page, page.locator('.marker.moving'), 30, 0)
    await dragElement(page, page.locator('.marker.moving'), 30, 0)
    await dragElement(page, page.locator('.marker.moving'), 0, 30)
    await expect.poll(async () => page.getByText('non enregistré').count()).toBe(0)
    const [x0 = 0, y0 = 0] = point(before)
    await expect.poll(async () => { const [x = 0, y = 0] = point(await now()); return Math.round(((x - x0) / (y - y0)) * 10) / 10 }).toBe(2)
  })
})
