import { beforeEach, expect, test } from 'vitest'
import { nextTick } from 'vue'
import { remembered } from './remembered'

beforeEach(() => localStorage.clear())

test('starts with the default, then with the last choice of the device', async () => {
  const shown = remembered('test', true)
  expect(shown.value).toBe(true)
  expect(localStorage.getItem('futuroplan.test')).toBeNull()
  shown.value = false
  await nextTick()
  expect(remembered('test', true).value).toBe(false)
  shown.value = true
  await nextTick()
  expect(remembered('test', false).value).toBe(true)
})
