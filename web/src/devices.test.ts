import { describe, expect, it } from 'vitest'
import { ambiguous, byName, finalNumber, groupByKind, isOutside, matchesKind, nextInSeries, search, shortLabel } from './devices'
import type { State } from './state'

const names = ['sw-5200tx-001', 'sw-5200tx-002', 'sw-5200tx-010', 'sw-5200tx-101', 'sw-4100x-poe-001', 'BORNE-001', 'coeur']
const list = names.map((name, i) => ({ name, ip: `10.99.0.${i + 1}` }))
const find = (query: string) => search(list, query).map((d) => d.name)

describe('search', () => {
  it('finds final numbers only', () => {
    expect(find('1')).toEqual(['sw-5200tx-001', 'sw-4100x-poe-001', 'BORNE-001'])
    expect(find('001')).toEqual(find('1'))
    expect(find('101')).toEqual(['sw-5200tx-101'])
  })
  it('combines fragments and a number', () => {
    expect(find('4100 1')).toEqual(['sw-4100x-poe-001'])
    expect(find('5200-001')).toEqual(['sw-5200tx-001'])
    expect(find('borne 1')).toEqual(['BORNE-001'])
  })
  it('falls back to a model number', () => {
    expect(find('4100')).toEqual(['sw-4100x-poe-001'])
  })
  it('finds addresses and names without a number', () => {
    expect(find('10.99.0.4')).toEqual(['sw-5200tx-101'])
    expect(find('coe')).toEqual(['coeur'])
    expect(find('')).toHaveLength(names.length)
    expect(find('absent')).toEqual([])
  })
})

it('moves on to the next of the same series', () => {
  expect(nextInSeries('sw-5200tx-002', list)?.name).toBe('sw-5200tx-010')
  expect(nextInSeries('sw-5200tx-101', list)).toBeUndefined()
  expect(nextInSeries('coeur', list)).toBeUndefined()
})

it('sorts by number and shortens names', () => {
  expect([{ name: 'a-10' }, { name: 'a-9' }].sort(byName).map((d) => d.name)).toEqual(['a-9', 'a-10'])
  expect(finalNumber('a-000')).toBe('0')
  expect(shortLabel('sw-5200tx-010')).toBe('10')
  expect(shortLabel('un-nom-vraiment-long')).toBe('un-nom-vrai…')
})

it('tells devices with the same icon and number apart', () => {
  const device = (id: number, name: string, type: string, placed = true) => ({ id, name, type, roleId: 0, deployment: { planId: placed ? 1 : 0 } })
  const state = {
    roles: [],
    types: [
      { key: 'switch', name: 'Switch', icon: 'access' },
      { key: 'ap', name: 'Borne wifi', icon: 'ap' },
    ],
    devices: [device(1, 'a-001', 'switch'), device(2, 'b-1', 'switch'), device(3, 'c-001', 'ap'), device(4, 'd-001', 'ap', false)],
  } as unknown as State
  expect([...ambiguous(state)]).toEqual([1, 2])
})

it('knows what is outside a plan', () => {
  const plan = { width: 100, height: 50 }
  expect(isOutside({ planId: 1, x: 100, y: 50 }, plan)).toBe(false)
  expect(isOutside({ planId: 1, x: 10, y: 50.01 }, plan)).toBe(true)
  expect(isOutside({ planId: 1, x: -1, y: 5 }, plan)).toBe(true)
})

it('groups and filters by role, or by type without a role', () => {
  const kinds = {
    roles: [{ id: 3, name: 'Accès', icon: 'access' }],
    types: [
      { key: 'switch', name: 'Switch', icon: 'access' },
      { key: 'ap', name: 'Borne wifi', icon: 'ap' },
    ],
  }
  const list = [
    { name: 'BORNE-002', type: 'ap', roleId: 0 },
    { name: 'sw-1', type: 'switch', roleId: 3 },
    { name: 'BORNE-001', type: 'ap', roleId: 0 },
    { name: 'sw-2', type: 'switch', roleId: 0 },
  ]
  expect(groupByKind(list, kinds).map((g) => [g.name, ...g.devices.map((d) => d.name)])).toEqual([
    ['Accès', 'sw-1'],
    ['Switch', 'sw-2'],
    ['Borne wifi', 'BORNE-001', 'BORNE-002'],
  ])
  expect(list.filter((d) => matchesKind(d, 'tswitch')).map((d) => d.name)).toEqual(['sw-1', 'sw-2'])
  expect(list.filter((d) => matchesKind(d, 'r3')).map((d) => d.name)).toEqual(['sw-1'])
})
