import { expect, type Locator, type Page } from '@playwright/test'

export const password = 'mot de passe e2e'
export const accounts = { administrator: 'admin', editor: 'edith', viewer: 'victor' } as const

export async function signIn(page: Page, username: string, pass = password): Promise<void> {
  await page.goto('/')
  await page.getByLabel('Identifiant').fill(username)
  await page.getByLabel('Mot de passe', { exact: true }).fill(pass)
  await page.getByRole('button', { name: 'Se connecter' }).click()
  await expect(nav(page, 'Menu')).toBeVisible()
}

/** Link of the navigation bar. */
export function nav(page: Page, name: string): Locator {
  return page.getByRole('navigation', { name: 'Navigation principale' }).getByRole('link', { name })
}

/** Opens a page of the menu. */
export async function menu(page: Page, name: string): Promise<void> {
  await nav(page, 'Menu').click()
  await page.getByRole('main').getByRole('link', { name }).click()
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible()
}

/** Checks what every screen must respect on a phone. */
export async function checkLayout(page: Page): Promise<void> {
  const problems = await page.evaluate(() => {
    const out: string[] = []
    if (document.documentElement.scrollWidth > window.innerWidth) out.push('the page scrolls sideways')
    for (const el of document.querySelectorAll<HTMLElement>('button, a, select, input')) {
      const target = el.matches('input[type=checkbox], input[type=radio], input[type=file]') ? el.closest('label') : el
      const box = target?.getBoundingClientRect()
      if (box && box.width > 0 && (box.height < 43.5 || box.width < 43.5)) {
        out.push(`too small to touch: ${el.outerHTML.slice(0, 80)} ${box.width}x${box.height}`)
      }
    }
    return out
  })
  expect(problems).toEqual([])
}
