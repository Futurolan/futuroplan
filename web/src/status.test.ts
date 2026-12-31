import { expect, it } from 'vitest'
import { count, duration, firstAnswers, statusIn, trouble, worst, type DeviceStatus, type Status } from './status'

const at = Date.parse('2028-03-25T12:00:00Z')
const d = (state: DeviceStatus['state'], seen = true, minutes = 5, reason = ''): DeviceStatus => ({ state, seen, since: new Date(at - minutes * 60_000).toISOString(), ...(reason ? { reason } : {}) })
const all = (...devices: DeviceStatus[]): Status => ({ revision: 1, eventId: 1, ready: true, storing: true, now: at, alerts: [], devices: Object.fromEntries(devices.map((x, i) => [i + 1, x])) })

it('announces the first answers only', () => {
  const before = all(d('pending', false), d('down', false), d('down'), d('up'), d('pending', false))
  const after = all(d('up'), d('up'), d('up'), d('up'), d('pending', false))
  expect(firstAnswers(before, after)).toEqual([1, 2])
  // Opening the page or changing the event announces nothing.
  expect(firstAnswers(null, after)).toEqual([])
  expect(firstAnswers({ ...before, eventId: 2 }, after)).toEqual([])
})

it('never invents a state', () => {
  const deployment = { planId: 1, x: 0, y: 0, ip: '', placedAt: null, placedBy: '', maintenanceAt: null, maintenanceBy: '', root: false }
  const device = { id: 1, deployment }
  expect(statusIn({ eventId: 1 }, all(d('up')), device)?.state).toBe('up')
  expect(statusIn({ eventId: 2 }, all(d('up')), device)).toBeNull()
  expect(statusIn({ eventId: 1 }, all(d('up')), { id: 1, deployment: null })).toBeNull()
  const spare = { ...deployment, planId: 0 }
  expect(statusIn({ eventId: 1 }, all(), { id: 1, deployment: spare })).toBeNull()
  expect(statusIn({ eventId: 1 }, all(d('up')), { id: 1, deployment: { ...spare, root: true } })).toBeNull()
  expect(statusIn({ eventId: 1 }, null, device)?.state).toBe('unknown')
  expect(statusIn({ eventId: 1 }, { ...all(), ready: false }, device)?.state).toBe('unknown')
  expect(statusIn({ eventId: 1 }, all(), device)?.state).toBe('pending')
})

it('counts and finds the most serious state', () => {
  expect(count([d('up'), d('up'), d('down'), null])).toEqual({ up: 2, down: 1, unreachable: 0, unknown: 0, pending: 0, maintenance: 0 })
  expect(worst(['up', 'unknown', 'pending'])).toBe('unknown')
  expect(worst([null, null])).toBeNull()
})

it('tells when the monitoring itself fails', () => {
  expect(trouble(all(d('up'), d('down')), at)).toBe('')
  expect(trouble(all(d('unknown', true, 5, 'Pas de route.'), d('unknown', true, 5)), at)).toContain('Pas de route.')
  expect(trouble(all(d('unknown', true, 0)), at)).toBe('') // just restarted
  expect(trouble(all(d('unknown', true, 5)), at)).toContain('interrompue')
  expect(trouble(all(d('down'), d('down'), d('down'), d('pending', false), d('maintenance')), at)).toContain('Plus aucun équipement')
  expect(trouble(all(d('down'), d('down')), at)).toBe('')
  // The server knows which devices it is connected to.
  expect(trouble({ ...all(d('down'), d('up')), alerts: [{ deviceId: 0, since: '', behind: [1] }] }, at)).toContain('aveugle')
  expect(trouble(all({ state: 'unknown', since: null, seen: false, reason: 'Sans adresse IP' }), at)).toBe('')
})

it('writes short durations', () => {
  const ago = (minutes: number) => duration(new Date(at - minutes * 60_000).toISOString(), at)
  expect([ago(0), ago(12), ago(185), ago(60 * 50)]).toEqual(["moins d'une minute", '12 min', '3 h 05', '2 j 2 h'])
})
