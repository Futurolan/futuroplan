import { expect, test } from '@playwright/test'
import { accounts, checkLayout, menu, nav, signIn } from './common'

// Last by its name: the event of map.spec.ts stays the active one.
test('an event is usable without any plan file', async ({ page }, info) => {
  const event = `Sans plan ${info.project.name} ${info.retry}`
  const device = `sw-vide-${info.project.name}-${info.retry}`
  await signIn(page, accounts.administrator)
  await menu(page, 'Événements')
  await page.getByRole('button', { name: 'Créer un événement' }).click()
  await page.getByLabel('Nom').fill(event)
  await page.getByRole('button', { name: 'Créer', exact: true }).click()
  await page.getByRole('region', { name: event }).getByRole('button', { name: /Consulter|Voir le plan/ }).click()

  const tab = (name: string) => page.getByRole('navigation', { name: 'Plans' }).getByRole('button', { name })
  await expect(tab('Plan vide')).toBeVisible()
  await expect(page.locator('.leaflet-tile-loaded').first()).toBeVisible()
  const state = (await (await page.request.get('/api/state')).json()) as { events: { id: number; name: string }[] }
  const id = state.events.find((e) => e.name === event)?.id
  expect((await page.request.post(`/api/devices?event=${id}`, { data: { name: device, type: 'switch', engage: true } })).status()).toBe(201)
  await page.getByRole('button', { name: /^Placer/ }).click()
  await page.locator('.sheet').getByRole('button', { name: device }).click()
  await page.getByRole('button', { name: 'Placer ici' }).click()
  await expect(tab('Plan vide 1')).toBeVisible()
  await page.locator('.sheet').getByRole('button', { name: 'Fermer' }).click()
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme })
    await page.waitForTimeout(800)
    await checkLayout(page)
    await page.screenshot({ path: `test-results/screens/${info.project.name}-vide-${scheme}.png` })
  }

  // A second one, beside the first.
  await menu(page, 'Plans')
  await expect(page.getByText('Sans fond de carte')).toHaveCount(1)
  await page.getByRole('button', { name: 'Ajouter un plan vide' }).click()
  await page.getByLabel('Nom').fill('Régie')
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-vide-ajout.png`, fullPage: true })
  await page.getByRole('button', { name: 'Ajouter', exact: true }).click()
  await expect(page.getByText('Plan Régie ajouté.')).toBeVisible()
  await expect(page.getByText('Sans fond de carte')).toHaveCount(2)
  await checkLayout(page)
  await page.screenshot({ path: `test-results/screens/${info.project.name}-vide-plans.png`, fullPage: true })

  // Without any plan left, the map offers both ways.
  for (const name of ['Régie', 'Plan vide']) {
    await page.getByRole('region', { name }).getByRole('button', { name: 'Supprimer' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Supprimer' }).click()
    await expect(page.getByText(`Plan ${name} supprimé.`)).toBeVisible()
  }
  await nav(page, 'Plan').click()
  await expect(page.getByText("n'a pas encore de plan")).toBeVisible()
  await checkLayout(page)
  await page.getByRole('button', { name: 'Utiliser un plan vide' }).click()
  await expect(tab('Plan vide')).toBeVisible()
})
