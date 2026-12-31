import { expect, it } from 'vitest'
import { group, groupHTML, groupTitle, markerHTML, type Marker } from './markers'

const marker = (id: number, x: number, y = 0): Marker => ({ id, x, y, icon: 'access', label: String(id), name: `sw-${id}`, detail: '', large: false, unsaved: false, state: 'up' })
const never = () => false

it('groups what would overlap, without losing a marker', () => {
  const markers = [marker(1, 0), marker(2, 10), marker(3, 200)]
  expect(group(markers, 1, 'groups', never).map((g) => g.markers.map((m) => m.id))).toEqual([[1, 2], [3]])
  // Closer: everyone alone.
  expect(group(markers, 10, 'groups', never)).toHaveLength(3)
  const many = Array.from({ length: 500 }, (_, i) => marker(i, (i * 37) % 900, (i * 91) % 600))
  for (const scale of [0.1, 0.5, 2]) {
    const ids = group(many, scale, 'icons', never).flatMap((g) => g.markers.map((m) => m.id))
    expect(new Set(ids).size).toBe(500)
    expect(ids).toHaveLength(500)
  }
})

it('never hides the selected marker in a group', () => {
  const groups = group([marker(1, 0), marker(2, 1), marker(3, 2)], 1, 'groups', (m) => m.id === 2)
  expect(groups.map((g) => g.markers.map((m) => m.id))).toEqual([[1, 3], [2]])
})

it('escapes names', () => {
  const html = markerHTML({ ...marker(1, 0), label: '<img src=x>', detail: '"&' })
  expect(html).not.toContain('<img')
  expect(html).toContain('&#60;img')
  expect(html).toContain('&#34;&#38;')
})

it('shows each state by a symbol or an outline, not only a colour', () => {
  const html = (state: Marker['state']) => markerHTML({ ...marker(1, 0), state })
  expect(html('up')).not.toContain('<i>')
  for (const s of ['down', 'unreachable', 'unknown', 'maintenance'] as const) expect(html(s)).toMatch(new RegExp(`marker ${s}".*<i><svg`))
  // Dashed, like a device of an event that is not monitored.
  expect(html('pending')).toBe(html(null))
})

it('gives a group its most serious state and the number of outages', () => {
  const g = (states: Marker['state'][]) => ({ x: 0, y: 0, markers: states.map((state, i) => ({ ...marker(i, 0), state })) })
  expect(groupHTML(g(['up', 'up', 'maintenance']))).toContain('group up')
  expect(groupHTML(g(['up', 'pending']))).toContain('group pending')
  const html = groupHTML(g(['up', 'down', 'unknown', 'down']))
  expect(html).toContain('group down')
  expect(html).toMatch(/<b>4<\/b><i class="count">.*2<\/i>/)
  expect(groupTitle(g(['up', 'down', 'down']))).toBe('3 équipements, dont 2 en panne')
  expect(groupHTML(g(['up', 'unreachable']))).toMatch(/group unreachable.*<i><svg/)
  expect(groupTitle(g(['up', 'down', 'unreachable', 'unreachable']))).toBe('4 équipements, dont 1 en panne et 2 injoignables')
  expect(groupTitle(g(['down']))).toBe('sw-0, en panne')
})
