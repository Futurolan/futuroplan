import { expect, test } from '@playwright/test'
import { accounts, checkLayout, menu, nav, password, signIn } from './common'

const roles = [
  { user: accounts.administrator, label: 'Administrateur', admin: true },
  { user: accounts.editor, label: 'Éditeur', admin: false },
  { user: accounts.viewer, label: 'Lecture seule', admin: false },
]

for (const { user, label, admin } of roles) {
  test(`${label}: signs in, stays signed in, sees only its screens`, async ({ page }) => {
    await signIn(page, user)
    await nav(page, 'Menu').click()
    await page.reload()
    await expect(page.getByRole('heading', { name: `Bonjour ${user}` })).toBeVisible()
    await expect(page.getByText(label)).toBeVisible()
    await expect(page.getByRole('link', { name: 'Utilisateurs' })).toHaveCount(admin ? 1 : 0)
    await expect(page.getByRole('link', { name: 'Importer un CSV' })).toHaveCount(user === accounts.viewer ? 0 : 1)

    // The server decides, whatever the interface shows.
    expect((await page.request.get('/api/users')).status()).toBe(admin ? 200 : 403)
    await page.goto('/utilisateurs')
    await expect(page.getByRole('heading', { level: 1, name: 'Utilisateurs' })).toHaveCount(admin ? 1 : 0)

    await menu(page, 'Mon compte')
    await page.getByRole('button', { name: 'Se déconnecter' }).click()
    await expect(page.getByRole('button', { name: 'Se connecter' })).toBeVisible()
    expect((await page.request.get('/api/users')).status()).toBe(401)
  })
}

test('every screen fits a phone, in both themes', async ({ page }, info) => {
  const errors: string[] = []
  // In WebKit, taking a screenshot injects a style that our CSP refuses.
  let capturing = false
  page.on('console', (m) => m.type() === 'error' && !capturing && errors.push(m.text()))
  page.on('pageerror', (e) => errors.push(e.message))
  await signIn(page, accounts.administrator)
  for (const theme of ['Sombre', 'Clair']) {
    await page.goto('/compte')
    await page.getByLabel(theme).check()
    const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor)
    expect(bg).toBe(theme === 'Sombre' ? 'rgb(23, 23, 58)' : 'rgb(243, 243, 251)')
    for (const path of ['/menu', '/equipements', '/import', '/plans', '/liens', '/decouverte', '/ecrans', '/historique', '/evenements', '/icones', '/utilisateurs', '/systeme', '/compte', '/a-propos']) {
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
      if (path === '/utilisateurs') await page.getByRole('button', { name: /edith/ }).click()
      await checkLayout(page)
      capturing = true
      await page.screenshot({ path: `test-results/screens/${info.project.name}-${theme}-${path.slice(1)}.png`, fullPage: true })
      capturing = false
    }
  }
  expect(errors).toEqual([])
})

test('a wrong password is explained', async ({ page }) => {
  await page.goto('/')
  await checkLayout(page)
  await page.getByLabel('Identifiant').fill('personne')
  await page.getByLabel('Mot de passe', { exact: true }).fill('faux')
  await page.getByRole('button', { name: 'Se connecter' }).click()
  await expect(page.getByRole('alert')).toHaveText('Identifiant ou mot de passe incorrect.')
})

test('a lost connection is shown, then recovered', async ({ page, context }) => {
  await signIn(page, accounts.viewer)
  await menu(page, 'Mon compte')
  await context.setOffline(true)
  await page.getByRole('button', { name: 'Se déconnecter' }).click()
  await expect(page.getByRole('main').getByRole('alert')).toContainText('Serveur injoignable')
  await context.setOffline(false)
  await page.getByRole('button', { name: 'Se déconnecter' }).click()
  await expect(page.getByRole('button', { name: 'Se connecter' })).toBeVisible()
})

test('an administrator disables an account, which is signed out at once', async ({ page, browser, baseURL }, info) => {
  const name = `temp-${info.project.name}-${info.retry}`
  await signIn(page, accounts.administrator)
  const made = await page.request.post('/api/users', {
    headers: { Origin: baseURL ?? '' },
    data: { username: name, password, role: 'editor' },
  })
  expect(made.status()).toBe(201)

  const other = await browser.newPage(baseURL ? { baseURL } : {})
  await signIn(other, name)
  await menu(page, 'Utilisateurs')
  await page.getByRole('button', { name: new RegExp(name) }).click()
  await page.getByLabel('Compte désactivé').check()
  await page.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText('Modifications enregistrées.')).toBeVisible()
  await other.reload()
  await expect(other.getByRole('button', { name: 'Se connecter' })).toBeVisible()
  await other.close()
})
