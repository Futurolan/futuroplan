import { expect, it } from 'vitest'
import { newOutages, outageKey, rotation } from './displays'

it('turns between the chosen plans that exist', () => {
  const plans = [{ id: 1, versionId: 1 }, { id: 2, versionId: 2 }, { id: 3, versionId: 0 }]
  const ids = (chosen: number[]) => rotation(plans, chosen).map((p) => p.id)
  expect(ids([])).toEqual([1, 2])
  expect(ids([2, 3])).toEqual([2])
  expect(ids([99])).toEqual([1, 2]) // those of a past event
})

it('finds the new outages, even of a device that failed before', () => {
  const o = (id: number, since: string) => ({ device: { id }, since })
  const before = new Set([o(1, 'a'), o(2, 'a')].map(outageKey))
  expect(newOutages(before, [o(1, 'a'), o(2, 'b'), o(3, 'b')]).map((x) => x.device.id)).toEqual([2, 3])
})
