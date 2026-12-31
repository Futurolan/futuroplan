import { expect, it } from 'vitest'
import { degrees, drawLinks, neighbours, withoutPath } from './links'
import type { Device, Link } from './state'

const device = (id: number, planId: number, root = false): Device => ({
  id, name: `sw-${id}`, type: 'switch', roleId: 0, vendor: '', model: '', mac: '', ip: '', archived: false,
  rules: { interval: 0, failures: 0, successes: 0 },
  deployment: { planId, x: id, y: 0, ip: '', placedAt: null, placedBy: '', maintenanceAt: null, maintenanceBy: '', root },
})
const link = (id: number, a: number, b: number, pa = '', pb = ''): Link => ({ id, a: { deviceId: a, port: pa }, b: { deviceId: b, port: pb }, origin: 'manual' })
const plans = [{ id: 1, name: 'Hall A' }, { id: 2, name: 'Hall B' }]
const base = { plans, planId: 1, selected: null, all: true, silent: () => false }

it('sees a cable from both sides', () => {
  const links = [link(1, 1, 2, 'Et1', 'Et2'), link(2, 2, 3)]
  expect(neighbours(links, 2).map((n) => [n.id, n.port, n.far])).toEqual([[1, 'Et2', 'Et1'], [3, '', '']])
  expect(degrees(links).get(2)).toBe(2)
})

it('finds the devices without a path to the server, loops included, but not the spares', () => {
  const devices = [device(1, 0, true), device(2, 1), device(3, 1), device(4, 1), device(5, 1), { ...device(6, 1), deployment: null }, device(7, 0)]
  const links = [link(1, 1, 2), link(2, 2, 3), link(3, 1, 3), link(4, 4, 5)]
  expect(withoutPath({ devices, links }).map((d) => d.id)).toEqual([4, 5])
})

it('draws one line for each pair, and references to the other plans', () => {
  const devices = [device(1, 1), device(2, 1), device(3, 2), device(4, 2), device(5, 0)]
  const links = [link(1, 1, 2, 'a'), link(2, 1, 2, 'b'), link(3, 1, 3), link(4, 1, 4), link(5, 2, 3), link(6, 1, 5), link(7, 3, 4)]
  const { lines, references } = drawLinks({ ...base, devices, links, silent: (d) => d.id === 2, load: (l) => (l.id === 1 ? 0.9 : l.id === 2 ? 0.1 : null) })
  expect(lines).toEqual([{ key: '1-2', ids: [1, 2], from: { x: 1, y: 0 }, to: { x: 2, y: 0 }, cut: true, picked: false, load: 0.9 }])
  expect(references.map((r) => [r.text, r.ids])).toEqual([['2 liens · Hall B', [3, 4]], ['sw-3 · Hall B', [3]]])
})

it('only draws the links of the selected device when they are hidden', () => {
  const devices = [device(1, 1), device(2, 1), device(3, 1)]
  const links = [link(1, 1, 2), link(2, 2, 3)]
  expect(drawLinks({ ...base, devices, links, all: false }).lines).toEqual([])
  expect(drawLinks({ ...base, devices, links, all: false, selected: 1 }).lines.map((l) => [l.key, l.picked])).toEqual([['1-2', true]])
})
