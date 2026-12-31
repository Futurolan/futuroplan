import { beforeEach, expect, it, vi } from 'vitest'
import { ApiError } from './api'
import { toLocalInput } from './format'
import { failed, place, shown, unsaved } from './placement'
import { state, type Device, type Place, type State } from './state'

interface Sent {
  body: { from: Place | null; to: Place }
  answer: (error?: Error) => void
}
let sent: Sent[] = []
let stored: Place | null = null

vi.mock('./api', async (original) => ({
  ...(await original<typeof import('./api')>()),
  api: (method: string, _path: string, body: Sent['body']) => {
    if (method === 'GET') return Promise.resolve(world())
    return new Promise((resolve, reject) => {
      sent.push({
        body,
        answer: (error) => {
          if (error) return reject(error)
          stored = body.to
          resolve({ operation: sent.length })
        },
      })
    })
  },
}))

function world(): State {
  const device = { id: 7, name: 'sw-1', ip: '', deployment: stored && { ...stored, ip: '', placedAt: null, placedBy: '' } }
  return { revision: 1, eventId: 1, events: [{ id: 1, active: true }], devices: [device], plans: [], types: [], roles: [] } as unknown as State
}
const device = () => state.value?.devices[0] as Device
const at = (x: number): Place => ({ planId: 1, x, y: 0 })

beforeEach(() => {
  sent = []
  stored = null
  unsaved.value = {}
  state.value = world()
})

it('sends quick adjustments one after the other, each from the previous place', async () => {
  place(device(), at(1))
  place(device(), at(2))
  place(device(), at(3))
  expect(shown(device()).deployment?.x).toBe(3)
  for (let i = 0; i < 3; i++) {
    await vi.waitFor(() => expect(sent).toHaveLength(i + 1))
    expect(shown(device()).deployment?.x).toBe(3)
    sent[i]?.answer()
  }
  await vi.waitFor(() => expect(unsaved.value).toEqual({}))
  expect(sent.map((s) => [s.body.from?.x, s.body.to.x])).toEqual([
    [undefined, 1],
    [1, 2],
    [2, 3],
  ])
  expect(device().deployment?.x).toBe(3)
})

it('goes on from the known place after a failure, and keeps only the last one', async () => {
  place(device(), at(1))
  place(device(), at(2))
  await vi.waitFor(() => expect(sent).toHaveLength(1))
  sent[0]?.answer(new ApiError(0, 'Serveur injoignable.'))
  await vi.waitFor(() => expect(sent).toHaveLength(2))
  expect(sent[1]?.body).toMatchObject({ from: null, to: { x: 2 } })
  expect(failed.value).toEqual([])
  sent[1]?.answer(new ApiError(0, 'Serveur injoignable.'))
  await vi.waitFor(() => expect(failed.value).toHaveLength(1))
  expect(failed.value[0]?.to.x).toBe(2)
})

it('shows a date in the time zone of the application', () => {
  expect(toLocalInput('2028-03-25T09:00:00Z', 'Europe/Paris')).toBe('2028-03-25T10:00')
  expect(toLocalInput('2028-03-26T22:30:00Z', 'Europe/Paris')).toBe('2028-03-27T00:30')
  expect(toLocalInput(null)).toBe('')
})
