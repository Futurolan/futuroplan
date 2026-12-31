import { expect, it } from 'vitest'
import type { Status } from './status'
import { ceiling, formatRate, levelOf, loadOf, pieces, rateOf, widthOf } from './traffic'

const at = '2028-03-25T10:00:00Z'
const now = Date.parse(at)
const rate = { ab: 50e6, ba: 900e6, speed: 1000 }
const status = { traffic: { at, links: { 7: rate } } } as unknown as Status

it('never shows an old rate as current', () => {
  expect(rateOf(status, 7, now + 60_000)).toEqual(rate)
  expect(rateOf(status, 8, now)).toBeNull()
  expect(rateOf(status, 7, now + 120_000)).toBeNull()
  expect(rateOf({ ...status, frozenSince: at }, 7, now)).toBeNull()
  expect(rateOf(null, 7, now)).toBeNull()
})

it('uses the busiest direction', () => {
  expect(loadOf(rate)).toBeCloseTo(0.9)
  expect(loadOf({ ...rate, speed: 0 })).toBeNull()
  expect([null, 0, 0.59, 0.6, 0.794, 0.8, 1].map(levelOf)).toEqual([null, 'low', 'low', 'mid', 'mid', 'high', 'high'])
  // The colour must match the figure written beside it.
  expect(levelOf(0.796)).toBe('high')
  expect(widthOf(null)).toBe(2)
  expect(widthOf(0)).toBeGreaterThan(widthOf(null))
  expect(widthOf(0.9)).toBeGreaterThan(widthOf(0.3))
})

it('writes the rates', () => {
  const text = (n: number) => formatRate(n).replace(/\s/g, ' ')
  expect([0, 1200, 999_999, 45_300_000, 1.24e9, 38e9].map(text)).toEqual(['0 kb/s', '1,2 kb/s', '1 Mb/s', '45 Mb/s', '1,2 Gb/s', '38 Gb/s'])
})

it('prepares the chart', () => {
  expect([0, 1000, 1100, 45e6, 9e9].map(ceiling)).toEqual([1000, 1000, 2000, 50e6, 10e9])
  const s = [0, 300, 600, 1500].map((n) => ({ at: new Date(now + n * 1000).toISOString() }))
  expect(pieces(s, 300).map((p) => p.length)).toEqual([3, 1])
})
