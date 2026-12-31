import { expect, test, type Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'

const sim = (...args: string[]) => execFileSync('../scripts/sim.sh', args, { encoding: 'utf8' })
// The application under test, never the demonstration that may run beside it.
const compose = (...args: string[]) => execFileSync('docker', ['compose', '-f', `../${process.env.DEMO_COMPOSE ?? ''}`, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] })
const limit = 40_000 // from the specification: an outage is on the map in less

interface Status {
  devices: Record<string, { state: string; since: string | null }>
}
/** State of each device, by name. */
async function states(page: Page): Promise<Record<string, { state: string; since: string | null }>> {
  const { devices } = (await (await page.request.get('/api/state')).json()) as { devices: { id: number; name: string }[] }
  const status = (await (await page.request.get('/api/status')).json()) as Status
  return Object.fromEntries(devices.map((d) => [d.name, status.devices[d.id] ?? { state: 'unknown', since: null }]))
}
async function down(page: Page): Promise<string[]> {
  return Object.entries(await states(page)).filter(([, s]) => s.state === 'down').map(([n]) => n).sort()
}
const online = async (page: Page) => Object.values(await states(page)).filter((s) => s.state === 'up').length

test.describe.configure({ mode: 'serial' })

test.beforeEach(async ({ page }) => {
  sim('reset')
  await page.goto('/')
  await page.getByLabel('Identifiant').fill('admin')
  await page.getByLabel('Mot de passe', { exact: true }).fill('demonstration')
  await page.getByRole('button', { name: 'Se connecter' }).click()
  await expect(page.locator('.map .marker').first()).toBeVisible()
  await expect.poll(() => online(page), { timeout: 60_000 }).toBe(500)
  // The whole plan, with one marker for each device.
  await page.getByRole('button', { name: 'Rechercher' }).click()
  await page.getByLabel('Nom, numéro ou IP').fill('BORNE-007')
  await page.locator('.sheet').getByRole('button', { name: /BORNE-007/ }).click()
  await expect(page.locator('.marker.selected.up')).toBeVisible()
})
test.afterAll(() => {
  sim('reset')
})

test('an isolated outage is on the map in less than 40 s, then its end', async ({ page }) => {
  const start = Date.now()
  sim('down', 'BORNE-007')
  await expect(page.locator('.marker.selected.down')).toBeVisible({ timeout: limit })
  console.log(`outage shown after ${((Date.now() - start) / 1000).toFixed(1)} s`)
  await expect(page.locator('.sheet').getByText(/^en panne depuis/i)).toBeVisible()
  await expect(page.getByRole('link', { name: /^Suivi.*1.*en panne/ })).toBeVisible()
  expect(await down(page)).toEqual(['BORNE-007'])
  await page.screenshot({ path: '../.tools/e2e-sim/simulated-outage.png' })
  const back = Date.now()
  sim('up', 'BORNE-007')
  await expect(page.locator('.marker.selected.up')).toBeVisible({ timeout: limit })
  console.log(`return shown after ${((Date.now() - back) / 1000).toFixed(1)} s`)
  expect(await down(page)).toEqual([])
})

test('a lost distribution switch is one outage, that a TV shows', async ({ page, browser, baseURL }) => {
  const context = await browser.newContext({ ...(baseURL ? { baseURL } : {}), viewport: { width: 1920, height: 1080 }, isMobile: false, hasTouch: false })
  const tv = await context.newPage()
  await tv.goto('/tv')
  const code = (await tv.getByText(/^\d{3} \d{3}$/).textContent()) ?? ''
  const settings = { theme: 'dark', plans: [], seconds: 10, links: true, ips: false }
  expect((await page.request.post('/api/displays', { data: { code, name: `TV ${Date.now()}`, settings } })).status()).toBe(200)
  await expect(tv.locator('.map .marker').first()).toBeVisible()

  const behind = Number(/ (\d+) muets/.exec(sim('down', 'sw-6400sr-distri-003'))?.[1])
  expect(behind).toBeGreaterThan(20)
  const start = Date.now()
  // Never more than one alert, from the first silence to the end.
  let most = 0
  await expect
    .poll(async () => {
      const { alerts } = (await (await page.request.get('/api/status')).json()) as { alerts: { behind: number[] }[] }
      most = Math.max(most, alerts.length)
      return alerts[0]?.behind.length
    }, { timeout: limit, intervals: [300] })
    .toBe(behind)
  console.log(`one alert with ${behind} devices behind after ${((Date.now() - start) / 1000).toFixed(1)} s`)
  expect(await down(page)).toEqual(['sw-6400sr-distri-003'])
  await expect(tv.getByRole('alert')).toContainText(`sw-6400sr-distri-003 en panne, ${behind} injoignables`)
  await expect(tv.locator('.marker.selected.down')).toBeVisible()
  await tv.waitForTimeout(600)
  await tv.screenshot({ path: '../.tools/e2e-sim/simulated-tv.png' })
  await context.close()

  await page.getByRole('button', { name: 'Fermer' }).click()
  await expect(page.getByText(`sw-6400sr-distri-003 en panne, ${behind} injoignables`)).toBeVisible()
  await page.screenshot({ path: '../.tools/e2e-sim/simulated-distribution.png' })
  await page.getByRole('link', { name: /^Suivi/ }).click()
  await expect(page.getByRole('heading', { name: 'Pannes en cours (1)' })).toBeVisible()
  await page.screenshot({ path: '../.tools/e2e-sim/simulated-distribution-list.png' })
  sim('reboot', 'sw-6400sr-distri-003', '5')
  await expect
    .poll(async () => {
      const { alerts } = (await (await page.request.get('/api/status')).json()) as { alerts: unknown[] }
      most = Math.max(most, alerts.length)
      return online(page)
    }, { timeout: limit, intervals: [300] })
    .toBe(500)
  expect(most).toBe(1)
})

test('some lost packets are not outages', async ({ page }) => {
  sim('loss', 'all', '1')
  for (let i = 0; i < 9; i++) {
    await page.waitForTimeout(5000)
    expect(await down(page)).toEqual([])
  }
})

test('the application restarts during an outage: same outage, no false one', async ({ page }) => {
  sim('down', 'BORNE-007')
  await expect(page.locator('.marker.selected.down')).toBeVisible({ timeout: limit })
  const before = (await states(page))['BORNE-007']?.since
  const seen = new Set<string>()
  const id = compose('ps', '--quiet', 'futuroplan').trim()
  const startedAt = () => execFileSync('docker', ['inspect', '--format', '{{.State.StartedAt}}', id], { encoding: 'utf8' })
  const first = startedAt()
  compose('restart', '--timeout', '5', 'futuroplan')
  expect(startedAt()).not.toBe(first)
  // Everything is checked again before being shown: a few seconds.
  await expect
    .poll(async () => {
      try {
        const list = await down(page)
        for (const n of list) seen.add(n)
        return [await online(page), list.length]
      } catch {
        return [] // not started yet
      }
    }, { timeout: 20_000 })
    .toEqual([499, 1])
  expect([...seen]).toEqual(['BORNE-007'])
  // Same outage: the date is stored to the second.
  expect((await states(page))['BORNE-007']?.since?.slice(0, 19)).toBe(before?.slice(0, 19))
  // The open page follows by itself.
  await expect(page.locator('.app.stale')).toHaveCount(0, { timeout: 30_000 })
  await expect(page.locator('.marker.selected.down')).toBeVisible()
})
