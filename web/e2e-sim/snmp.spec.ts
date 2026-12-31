import { expect, test, type Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { checkLayout } from '../e2e/common'

const sim = (...args: string[]) => execFileSync('../scripts/sim.sh', args, { encoding: 'utf8' })
const shot = (page: Page, name: string, fullPage = false) => page.screenshot({ path: `../.tools/shots/snmp-${name}.png`, fullPage })
const theme = (page: Page, name: 'light' | 'dark') => page.evaluate((t) => (document.documentElement.dataset['theme'] = t), name)

test.describe.configure({ mode: 'serial' })
test.beforeEach(async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Identifiant').fill('admin')
  await page.getByLabel('Mot de passe', { exact: true }).fill('demonstration')
  await page.getByRole('button', { name: 'Se connecter' }).click()
  await expect(page.locator('.map .marker').first()).toBeVisible()
})
test.afterAll(() => {
  sim('reset')
})

const known = async (page: Page) => (await (await page.request.get('/api/state')).json()) as { devices: { id: number; name: string; mac: string }[]; links: { origin: string; a: { port: string }; b: { port: string } }[] }

const found = async (page: Page) => (await known(page)).links.filter((l) => l.origin === 'lldp').length
const scan = async (page: Page) => expect((await page.request.post('/api/discovery/scan', { data: {} })).status()).toBe(200)

test('the cables seen by LLDP become links on their own, and people keep the last word', async ({ page }) => {
  test.setTimeout(240_000)
  sim('reset')
  sim('snmp', 'sw-5200tx-200', 'off')
  // Without waiting for the next reading, up to 5 minutes later.
  await scan(page)
  await page.goto('/decouverte')
  await expect(page.getByText(/^343 équipements lus/)).toBeVisible({ timeout: 90_000 })
  await expect.poll(() => found(page), { timeout: 60_000 }).toBe(3)
  await expect(page.getByText(/ne répond pas en SNMP/)).toBeVisible({ timeout: 30_000 })
  await expect(page.getByRole('region', { name: 'Nouveaux liens' })).toHaveCount(0)

  // Only what someone typed waits for an answer.
  await expect(page.getByRole('region', { name: 'Ports à compléter' })).toBeVisible()
  await page.getByRole('button', { name: /^Accepter la sélection/ }).click()
  await expect(page.getByText('Enregistré.')).toBeVisible()
  const after = await known(page)
  expect(after.links.filter((l) => l.a.port && l.b.port).length).toBeGreaterThan(400)
  expect(after.devices.find((d) => d.name === 'sw-5200tx-001')?.mac).not.toBe('')
  expect(await found(page)).toBe(3)

  // The sheet tells where the link comes from. Deleted, it stays away.
  const id = after.devices.find((d) => d.name === 'BORNE-121')?.id
  await page.goto(`/?device=${id}`)
  const sheet = page.locator('.sheet')
  await expect(sheet.getByText('LLDP', { exact: true })).toBeVisible()
  await checkLayout(page)
  for (const t of ['light', 'dark'] as const) {
    await theme(page, t)
    await sheet.getByText('LLDP', { exact: true }).scrollIntoViewIfNeeded()
    await shot(page, `lien-lldp-${t}`)
  }
  await sheet.getByRole('button', { name: /^Supprimer le lien avec/ }).click()
  await expect(sheet.getByText(/LLDP ne le recréera pas/)).toBeVisible()
  await scan(page)
  await page.waitForTimeout(20_000)
  expect(await found(page)).toBe(2)

  // Another one is plugged elsewhere: the new link comes, the old one is told.
  sim('cable', 'BORNE-122', 'sw-4100x-poe-009')
  await scan(page)
  await expect.poll(() => found(page), { timeout: 60_000 }).toBe(3)
  await page.goto('/decouverte')
  const lost = page.getByRole('region', { name: 'Liens à vérifier' })
  await expect(lost.getByText(/LLDP/).first()).toBeVisible({ timeout: 60_000 })
  const deleted = page.getByRole('region', { name: 'Liens supprimés' })
  await expect(deleted.getByLabel(/BORNE-121/)).not.toBeChecked()
  await checkLayout(page)
  for (const t of ['light', 'dark'] as const) {
    await theme(page, t)
    await shot(page, `decouverte-${t}`, true)
  }
  await lost.getByRole('button', { name: /^Supprimer ce lien/ }).first().click()
  await expect(page.getByText('Lien supprimé.')).toBeVisible()
  await expect(lost).toHaveCount(0)
  await deleted.getByLabel(/BORNE-121/).check()
  await page.getByRole('button', { name: /^Accepter la sélection/ }).click()
  await expect(page.getByText('Enregistré.')).toBeVisible()
  await expect(deleted).toHaveCount(0)
  expect(await found(page)).toBe(3)

  // Changed by hand, it is no longer marked.
  await page.goto(`/?device=${id}`)
  await sheet.getByRole('button', { name: /^Modifier le lien avec/ }).click()
  await sheet.getByLabel('Port local').fill('eth9')
  await sheet.getByRole('button', { name: 'Enregistrer' }).click()
  await expect.poll(() => found(page)).toBe(2)
  await expect(sheet.getByText('LLDP', { exact: true })).toHaveCount(0)
})

test('a loaded link stands out, on the plan and in the sheet', async ({ page }) => {
  sim('traffic', 'sw-5200tx-010', '90')
  await page.addInitScript(() => localStorage.setItem('futuroplan.links', '1')) // hidden at first on a phone
  const id = (await known(page)).devices.find((d) => d.name === 'sw-5200tx-010')?.id
  await page.goto(`/?device=${id}`)
  const sheet = page.locator('.sheet')
  await expect(sheet.getByText(/90 % de .*presque saturé/).first()).toBeVisible({ timeout: 100_000 })
  await expect(page.locator('.map .wire.high').first()).toBeAttached()
  await expect(page.locator('.map .load').first()).toHaveText('90 %')
  // Followed and quiet: neither like a loaded link, nor like one that nobody reads.
  await expect(page.locator('.map .wire.low').first()).toBeAttached()
  await checkLayout(page)
  for (const t of ['light', 'dark'] as const) {
    await theme(page, t)
    await shot(page, `charge-${t}`)
  }
  await sheet.getByRole('button', { name: /presque saturé/ }).first().click()
  await expect(sheet.getByRole('button', { name: '24 heures' })).toBeVisible()
  await sheet.getByText(/ports? actifs? sur/).click()
  await expect(sheet.getByText(/^SIM\d+$/)).toBeVisible()
  await checkLayout(page)
  await shot(page, 'fiche')
})

test('without SNMP answers, nothing old is shown as current', async ({ page }) => {
  test.setTimeout(240_000)
  const id = (await known(page)).devices.find((d) => d.name === 'sw-5200tx-010')?.id
  // One end is enough: the other one goes on, and the sheet tells it.
  sim('snmp', 'sw-5200tx-010', 'off')
  expect((await page.request.post('/api/discovery/scan', { data: {} })).status()).toBe(200)
  await page.goto(`/?device=${id}`)
  await expect(page.locator('.sheet').getByText(/^mesuré par sw-6400sr-distri-\d+, à l'autre bout$/)).toBeVisible({ timeout: 100_000 })
  await expect(page.locator('.map .wire.high').first()).toBeAttached()
  await shot(page, 'autre-bout')
  // Then those that see the other end of its links.
  sim('snmp', 'sw-64*', 'off')
  expect((await page.request.post('/api/discovery/scan', { data: {} })).status()).toBe(200)
  await page.goto(`/?device=${id}`)
  const sheet = page.locator('.sheet')
  await expect(sheet.getByText(/^Pas de réponse en SNMP.*Dernière lecture/)).toBeVisible({ timeout: 60_000 })
  await expect(sheet.getByText('Trafic non mesuré').first()).toBeVisible({ timeout: 100_000 })
  await expect(page.locator('.map .wire.picked:is(.low, .mid, .high)')).toHaveCount(0, { timeout: 120_000 })
  await expect(sheet.getByText(/^en ligne depuis/i).first()).toBeVisible()
  await sheet.getByRole('button', { name: 'Supervision' }).click()
  await sheet.getByRole('button', { name: 'Tester' }).click()
  await expect(sheet.getByRole('alert')).toContainText('Pas de réponse en SNMP', { timeout: 15_000 })
  sim('snmp', 'all', 'on')
  await sheet.getByRole('button', { name: 'Tester' }).click()
  await expect(sheet.getByText('Il répond : sw-5200tx-010.lan.example.')).toBeVisible()
  await checkLayout(page)
  await shot(page, 'communaute')
})
