import { expect, test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { accounts, checkLayout, menu, password } from './common'

test('create the first administrator, then one account of each role', async ({ page }) => {
  const code = process.env['FUTUROPLAN_E2E_CODE'] ?? readFileSync('test-results/data/setup-code', 'utf8').trim()
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Premier démarrage' })).toBeVisible()
  await checkLayout(page)
  await page.getByLabel("Code d'installation").fill('AAAA-AAAA')
  await page.getByLabel('Identifiant').fill(accounts.administrator)
  await page.getByLabel('Mot de passe', { exact: true }).fill(password)
  await page.getByRole('button', { name: 'Créer le compte' }).click()
  await expect(page.getByRole('alert')).toHaveText("Code d'installation incorrect.")
  await page.getByLabel("Code d'installation").fill(code.toLowerCase())
  await page.getByRole('button', { name: 'Créer le compte' }).click()
  await expect(page.getByRole('heading', { name: 'Aucun événement' })).toBeVisible()

  await menu(page, 'Utilisateurs')
  for (const [name, role] of [[accounts.editor, 'Éditeur'], [accounts.viewer, 'Lecture seule']] as const) {
    await page.getByRole('button', { name: 'Ajouter un utilisateur' }).click()
    await page.getByLabel('Identifiant').fill(name)
    await page.getByLabel('Mot de passe', { exact: true }).fill(password)
    await page.getByLabel('Rôle').selectOption({ label: role })
    await page.getByRole('button', { name: 'Créer', exact: true }).click()
    await expect(page.getByText(`Compte ${name} créé.`)).toBeVisible()
  }
})
