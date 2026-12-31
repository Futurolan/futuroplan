import { expect, test } from 'vitest'
import { keyBytes } from './push'

test('the key of the server is read without its padding', () => {
  expect([...keyBytes('-_8')]).toEqual([251, 255])
  expect(keyBytes('BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8').length).toBe(65)
})
