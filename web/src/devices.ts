import type { Device, Place, PlanVersion, State } from './state'

/** Final number of a name, without its leading zeros. Empty when there is none. */
export function finalNumber(name: string): string {
  const digits = /(\d+)$/.exec(name)?.[1]
  return digits === undefined ? '' : digits.replace(/^0+(?=\d)/, '')
}

export function prefixOf(name: string): string {
  return name.replace(/\d+$/, '').toLowerCase()
}

const compare = new Intl.Collator('fr', { numeric: true, sensitivity: 'base' }).compare
export function byName(a: { name: string }, b: { name: string }): number {
  return compare(a.name, b.name)
}

/** Short text of a marker: the number, or the start of the name. */
export function shortLabel(name: string): string {
  const n = finalNumber(name)
  if (n !== '') return n
  return name.length > 12 ? name.slice(0, 11) + '…' : name
}

export function iconOf(d: { type: string; roleId: number }, s: Pick<State, 'types' | 'roles'>): string {
  return s.roles.find((r) => r.id === d.roleId)?.icon ?? s.types.find((t) => t.key === d.type)?.icon ?? 'generic'
}

export function kindName(d: { type: string; roleId: number }, s: Pick<State, 'types' | 'roles'>): string {
  const type = s.types.find((t) => t.key === d.type)?.name ?? d.type
  const role = s.roles.find((r) => r.id === d.roleId)?.name
  return role ? `${type} · ${role}` : type
}

/**
 * Whether the event relies on a device: it is on a plan. All the others
 * are spares, which are not monitored, even next to the server.
 */
export function inUse(d: Pick<Device, 'deployment'>): boolean {
  return Boolean(d.deployment?.planId)
}

/** Placed devices that would have the same icon and the same number. */
export function ambiguous(s: State): Set<number> {
  const seen = new Map<string, number[]>()
  for (const d of s.devices) {
    if (!d.deployment?.planId) continue
    const key = iconOf(d, s) + ' ' + shortLabel(d.name).toLowerCase()
    seen.set(key, [...(seen.get(key) ?? []), d.id])
  }
  return new Set([...seen.values()].filter((ids) => ids.length > 1).flat())
}

/**
 * Search on names, numbers and addresses. The last number typed must be the
 * final number: 1 finds BORNE-001, never sw-5200tx-101. The other words are
 * fragments of the name (4100 1). Without any result, the number is a fragment
 * too (4100).
 */
export function search<T extends { name: string; ip?: string; deployment?: { ip: string } | null }>(list: T[], query: string): T[] {
  const text = query.trim().toLowerCase()
  if (text === '') return list
  if (/^[\d.]*\.[\d.]*$/.test(text) || text.includes(':')) {
    return list.filter((d) => [d.ip, d.deployment?.ip].some((ip) => ip?.includes(text)))
  }
  const words = text.split(/[\s\-_/]+/).filter(Boolean)
  const last = words.reduce((found, w, i) => (/^\d+$/.test(w) ? i : found), -1)
  const number = last < 0 ? '' : finalNumber(words[last] ?? '')
  const fragments = words.filter((_, i) => i !== last)
  const strict = list.filter((d) => {
    if (number !== '' && finalNumber(d.name) !== number) return false
    const rest = number === '' ? d.name.toLowerCase() : prefixOf(d.name)
    return fragments.every((w) => rest.includes(w))
  })
  if (strict.length > 0 || number === '' || (words[last]?.length ?? 0) < 2) return strict
  return list.filter((d) => words.every((w) => d.name.toLowerCase().includes(w)))
}

/** Next device of the same series among those left to place. */
export function nextInSeries<T extends { name: string }>(name: string, list: T[]): T | undefined {
  const n = Number(finalNumber(name))
  return list
    .filter((d) => finalNumber(d.name) !== '' && prefixOf(d.name) === prefixOf(name) && Number(finalNumber(d.name)) > n)
    .sort(byName)[0]
}

type Kinds = Pick<State, 'types' | 'roles'>

/** What a device is for people: its role, or its type when it has none. */
export function kindKey(d: { type: string; roleId: number }): string {
  return d.roleId ? `r${d.roleId}` : `t${d.type}`
}

/** All kinds, in the order chosen for the application. */
export function allKinds(s: Kinds): { key: string; name: string; icon: string }[] {
  return [
    ...s.roles.map((r) => ({ key: `r${r.id}`, name: r.name, icon: r.icon })),
    ...s.types.map((t) => ({ key: `t${t.key}`, name: t.name, icon: t.icon })),
  ]
}

/** Whether a device is of this type (t...) or has this role (r...). */
export function matchesKind(d: { type: string; roleId: number }, key: string): boolean {
  return key === '' || key === `t${d.type}` || key === `r${d.roleId}`
}

export function groupByKind<T extends { name: string; type: string; roleId: number }>(list: T[], s: Kinds): { key: string; name: string; devices: T[] }[] {
  return allKinds(s)
    .map((k) => ({ key: k.key, name: k.name, devices: list.filter((d) => kindKey(d) === k.key).sort(byName) }))
    .filter((g) => g.devices.length > 0)
}

export function placeOf(d: Device | undefined): Place | null {
  const p = d?.deployment
  return p?.planId ? { planId: p.planId, x: p.x, y: p.y } : null
}

export function isOutside(p: Place, v: Pick<PlanVersion, 'width' | 'height'>): boolean {
  return p.x < 0 || p.y < 0 || p.x > v.width || p.y > v.height
}
