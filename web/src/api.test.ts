import { afterEach, expect, test, vi } from 'vitest'
import { api, ApiError, setSignedOutHandler } from './api'

afterEach(() => vi.unstubAllGlobals())

function answer(status: number, body: string) {
  vi.stubGlobal('fetch', () => Promise.resolve(new Response(status === 204 ? null : body, { status })))
}

test('returns the data', async () => {
  answer(200, '{"a":1}')
  expect(await api('GET', '/x')).toEqual({ a: 1 })
  answer(204, '')
  expect(await api('DELETE', '/x')).toBeUndefined()
})

test('shows the message of the server', async () => {
  answer(409, '{"error":"Déjà pris."}')
  await expect(api('POST', '/x', {})).rejects.toMatchObject({ status: 409, message: 'Déjà pris.' })
})

test('no network and captive portals are reported as an unreachable server', async () => {
  vi.stubGlobal('fetch', () => Promise.reject(new TypeError('network')))
  await expect(api('GET', '/x')).rejects.toMatchObject({ status: 0 })
  answer(200, '<html>Wifi login</html>')
  await expect(api('GET', '/x')).rejects.toBeInstanceOf(ApiError)
})

test('an expired session signs out, a wrong password does not', async () => {
  const out = vi.fn()
  setSignedOutHandler(out)
  answer(401, '{"error":"x"}')
  await expect(api('POST', '/session', {})).rejects.toThrow()
  expect(out).not.toHaveBeenCalled()
  await expect(api('GET', '/users')).rejects.toThrow()
  expect(out).toHaveBeenCalledOnce()
})
