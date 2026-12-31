import { expect, test, type Page } from '@playwright/test'
import { accounts, checkLayout, menu, nav, signIn } from './common'

// The addresses of the fictional inventory are local: they really answer to
// ping. The other states are imitated here, and really caused on the simulated
// fleet (make test-states).
interface Status {
  revision: number
  devices: Record<string, { state: string; since: string | null; seen: boolean; reason?: string; overdue?: boolean }>
}
async function names(page: Page): Promise<Record<string, string>> {
  const { devices } = (await (await page.request.get('/api/state')).json()) as { devices: { id: number; name: string }[] }
  return Object.fromEntries(devices.map((d) => [d.name, String(d.id)]))
}
async function imitate(page: Page, change: (s: Status, id: Record<string, string>) => void): Promise<void> {
  const id = await names(page)
  await page.route('**/api/status', async (route) => {
    const answer = await route.fetch()
    const s = (await answer.json()) as Status
    change(s, id)
    await route.fulfill({ response: answer, json: s })
  })
  await page.reload()
}
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString()

test('devices that answer are online, and set aside in one tap', async ({ page }) => {
  await signIn(page, accounts.editor)
  await nav(page, 'Suivi').click()
  await expect(page.getByRole('link', { name: /^\d+ en ligne/ })).not.toHaveText(/^\s*0 /, { timeout: 15_000 })
  await nav(page, 'Équipements').click()
  await page.getByLabel('Rechercher').fill('5200 5')
  await page.getByRole('button', { name: /sw-5200tx-005/ }).click()
  const sheet = page.locator('.sheet')
  await expect(sheet.getByText(/^en ligne depuis/i)).toBeVisible({ timeout: 15_000 })
  await expect(sheet.getByText(/réponse au dernier ping en/)).toBeVisible()
  await sheet.getByRole('button', { name: 'Maintenance', exact: true }).click()
  await expect(sheet.getByText(/^en maintenance depuis/i)).toBeVisible()
  await sheet.getByRole('button', { name: 'Fin de maintenance' }).click()
  await expect(sheet.getByText(/^en ligne depuis/i)).toBeVisible()
  await sheet.getByRole('button', { name: 'Supervision' }).click()
  await sheet.getByLabel(/^Un contrôle toutes les/).fill('30')
  await checkLayout(page)
  await sheet.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(sheet.getByRole('button', { name: 'Supervision (spécifique)' })).toBeVisible()
  await sheet.getByRole('button', { name: 'Supervision' }).click()
  await sheet.getByLabel(/^Un contrôle toutes les/).fill('')
  await sheet.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(sheet.getByRole('button', { name: 'Supervision', exact: true })).toBeVisible()
  await sheet.getByRole('button', { name: 'Historique' }).click()
  await expect(sheet.getByText('en maintenance', { exact: false }).first()).toBeVisible()
})

test('the filters and the search of the devices are cleared in one tap', async ({ page }, info) => {
  await signIn(page, accounts.viewer)
  await page.goto('/equipements?state=down')
  const reset = page.getByRole('button', { name: 'Réinitialiser les filtres et la recherche' })
  const count = page.getByText(/^\d+ équipements?$/)
  await expect(page.getByLabel('État')).toHaveValue('down')
  await reset.click()
  await expect(reset).toHaveCount(0)
  await expect(page).toHaveURL(/\/equipements$/)
  const all = await count.textContent()

  await page.getByLabel('Rechercher').fill('5200 5')
  await expect(count).not.toHaveText(all ?? '')
  await page.getByLabel('Situation').selectOption('placed')
  await page.getByLabel('Type', { exact: true }).selectOption('switch')
  await page.getByLabel('Modèle').selectOption('5200TX')
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-filtres.png` })
  await reset.click()
  await expect(reset).toHaveCount(0)
  await expect(count).toHaveText(all ?? '')
  await expect(page.getByLabel('Rechercher')).toHaveValue('')
  await expect(page.getByLabel('Situation')).toHaveValue('all')
  await expect(page.getByLabel('Modèle')).toHaveValue('')
})

test('going live shows first what does not answer, and can be undone', async ({ page }, info) => {
  await signIn(page, accounts.editor)
  await imitate(page, (s, id) => {
    for (const n of ['sw-5200tx-003', 'sw-5200tx-004']) s.devices[id[n] ?? ''] = { state: 'pending', since: null, seen: false, overdue: true }
    s.devices[id['sw-5200tx-005'] ?? ''] = { state: 'pending', since: null, seen: false }
  })
  await nav(page, 'Suivi').click()
  await expect(page.getByText('En montage', { exact: true })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'À vérifier (2)' })).toBeVisible()
  await expect(page.getByText(/^1 autre équipement en attente/)).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Avancement' })).toBeVisible()
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-suivi-montage.png`, fullPage: true })
  await page.getByRole('button', { name: 'Passer en exploitation' }).click()
  await expect(page.getByText('3 équipements placés ne répondent pas.')).toBeVisible()
  await page.getByRole('button', { name: 'Passer en exploitation' }).click()
  await expect(page.getByText('En exploitation', { exact: true })).toBeVisible()
  await page.getByRole('status').getByRole('button', { name: 'Annuler' }).click()
  await expect(page.getByText('En montage', { exact: true })).toBeVisible()
})

test('each state is visible on the map and in the lists, in both themes', async ({ page }, info) => {
  test.setTimeout(60_000)
  await signIn(page, accounts.editor)
  await imitate(page, (s, id) => {
    const set = (n: string, state: string, seen = true, reason?: string) => (s.devices[id[n] ?? ''] = { state, seen, since: state === 'pending' ? null : ago(12), ...(reason ? { reason } : {}) })
    set('sw-5200tx-014', 'down')
    set('sw-5200tx-015', 'pending', false)
    set('sw-5200tx-016', 'unknown', true, 'Le serveur n’a pas de route vers cette adresse.')
    set('sw-5200tx-017', 'maintenance')
    set('BORNE-003', 'down')
  })
  for (const theme of ['Sombre', 'Clair']) {
    await menu(page, 'Mon compte')
    await page.getByLabel(theme).check()
    await expect(page.getByRole('link', { name: /^Suivi.*2.*en panne/ })).toBeVisible()
    await nav(page, 'Plan').click()
    await expect(page.getByRole('button', { name: /Halls 1 et 2 34 équipements ?, 1 en panne/ })).toBeVisible()
    await page.getByRole('button', { name: /Halls 1 et 2/ }).click()
    await page.getByRole('button', { name: 'Affichage et filtres' }).click()
    await page.getByRole('button', { name: 'Voir tout le plan' }).click()
    await checkLayout(page)
    await page.getByRole('button', { name: 'Fermer' }).click()
    await page.waitForTimeout(600)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-etats-loin.png` })
    await page.getByRole('button', { name: 'Rechercher' }).click()
    await page.getByLabel('Nom, numéro ou IP').fill('5200 14')
    await page.locator('.sheet').getByRole('button', { name: /sw-5200tx-014/ }).click()
    await expect(page.locator('.sheet').getByText(/^en panne depuis 12 min/i)).toBeVisible()
    await expect(page.locator('.marker.selected.down')).toHaveText('14')
    await checkLayout(page)
    await page.waitForTimeout(600)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-etats-fiche.png` })
    await page.getByRole('button', { name: 'Fermer' }).click()
    for (const s of ['down', 'pending', 'unknown', 'maintenance', 'up']) await expect(page.locator(`.map .marker.${s}`).first()).toBeVisible()
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-etats.png` })
    await nav(page, 'Suivi').click()
    await expect(page.getByRole('heading', { name: 'Vus, puis perdus (2)' })).toBeVisible()
    await checkLayout(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-suivi.png`, fullPage: true })
  }
  // From the counter to the list.
  await page.getByRole('navigation', { name: 'Répartition des équipements' }).getByRole('link', { name: /2\s+en panne/ }).first().click()
  await expect(page.getByLabel('État')).toHaveValue('down')
  await expect(page.locator('.row')).toHaveCount(2)
  await checkLayout(page)
})

test('without news from the server, the states do not pass for current', async ({ page, context, browser, baseURL }) => {
  const other = await browser.newPage(baseURL ? { baseURL } : {})
  await signIn(other, accounts.editor)
  await signIn(page, accounts.viewer)
  await expect(page.locator('.map .marker.up').first()).toBeVisible()
  await expect(page.locator('.app.stale')).toHaveCount(0)
  await context.setOffline(true)
  // The stream already open is not cut by the browser: something must be read.
  const id = Number((await names(other))['BORNE-004'])
  await other.request.post('/api/devices/bulk', { data: { action: 'maintenance', ids: [id] } })
  await expect(page.getByText('Connexion au serveur perdue.')).toBeVisible()
  await expect(page.locator('.app.stale')).toHaveCount(1)
  await context.setOffline(false)
  await other.request.post('/api/devices/bulk', { data: { action: 'service', ids: [id] } })
  await expect(page.locator('.app.stale')).toHaveCount(0, { timeout: 15_000 })
  await other.close()
})
