import { chromium, expect, test, type Page } from '@playwright/test'
import { accounts, checkLayout, nav, signIn } from './common'

const online = 'http://localhost:8098'
const external = Boolean(process.env['FUTUROPLAN_E2E_URL'])

test('the online instance is an application that never shows an old page', async ({ playwright, browserName }, info) => {
  test.skip(external, 'there is a single instance')
  const shot = (p: Page, name: string) => p.screenshot({ path: `test-results/screens/${info.project.name}-${name}.png` })
  // The light version of Chromium does not install applications.
  const browser = await (browserName === 'chromium' ? chromium.launch({ channel: 'chromium' }) : playwright[browserName].launch())
  const context = await browser.newContext({ ...info.project.use, baseURL: online })
  const page = await context.newPage()
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'FuturoPLAN' })).toBeVisible()
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready
    if (!navigator.serviceWorker.controller) await new Promise((r) => navigator.serviceWorker.addEventListener('controllerchange', r))
  })
  if (browserName === 'chromium') {
    const cdp = await context.newCDPSession(page)
    const { installabilityErrors } = await cdp.send('Page.getInstallabilityErrors')
    // A test runs in a private window, where nothing can be installed.
    expect(installabilityErrors.map((e) => e.errorId).filter((e) => e !== 'in-incognito')).toEqual([])
  }

  // Without network: a page of the application, without any state.
  await context.setOffline(true)
  await page.goto('/suivi')
  await expect(page.getByRole('heading', { name: 'Serveur injoignable' })).toBeVisible()
  await checkLayout(page)
  await shot(page, 'injoignable')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.reload()
  await expect(page.locator('html.dark')).toHaveCount(1)
  await shot(page, 'injoignable-sombre')
  expect(await page.evaluate(() => caches.keys())).toEqual([])
  // It opens by itself when the server answers again.
  await context.setOffline(false)
  await expect(page.getByRole('heading', { name: 'FuturoPLAN' })).toBeVisible({ timeout: 25_000 })
  await browser.close()
})

test('an application left open says that it was updated', async ({ page }) => {
  await signIn(page, accounts.viewer)
  const bar = page.getByText('Une nouvelle version de FuturoPLAN est disponible.')
  await nav(page, 'Suivi').click()
  await expect(bar).toHaveCount(0)
  // Another interface on the server, as after an update.
  let updated = false
  await page.route('**/', async (route) => {
    if (route.request().isNavigationRequest()) return route.fallback()
    const answer = await route.fetch()
    updated = true
    await route.fulfill({ response: answer, body: (await answer.text()).replace(/index-[\w-]+\.js/, 'index-Other.js') })
  })
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(bar).toBeVisible()
  expect(updated).toBe(true)
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${test.info().project.name}-mise-a-jour.png` })
  await page.unroute('**/')
  await page.getByRole('button', { name: 'Mettre à jour' }).click()
  await expect(nav(page, 'Menu')).toBeVisible()
  await expect(bar).toHaveCount(0)
  // On site, over HTTP, the installation is not offered.
  await nav(page, 'Menu').click()
  await expect(page.getByRole('main').getByRole('link', { name: 'Notifications' })).toBeVisible()
  await expect(page.getByRole('link', { name: "Installer l'application" })).toHaveCount(0)
})
