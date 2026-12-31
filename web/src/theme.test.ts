import { expect, test } from 'vitest'
import { nextTick } from 'vue'
import { applyTheme, theme } from './theme'

test('the chosen theme is applied and remembered', async () => {
  const root = document.createElement('html')
  applyTheme(root)
  expect(root.hasAttribute('data-theme')).toBe(false)

  theme.value = 'dark'
  await nextTick()
  expect(root.dataset['theme']).toBe('dark')
  expect(localStorage.getItem('futuroplan.theme')).toBe('dark')

  theme.value = 'auto'
  await nextTick()
  expect(root.hasAttribute('data-theme')).toBe(false)
})
