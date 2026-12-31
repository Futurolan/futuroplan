import { inUse } from './devices'
import type { Device, End, Link, State } from './state'

/** A cable seen from one of its devices. */
export interface Neighbour {
  link: Link
  /** The other device. */
  id: number
  /** Port on the side of the device. */
  port: string
  /** Port on the other side. */
  far: string
}

export function neighbours(links: Link[], id: number): Neighbour[] {
  return links.flatMap((link) => {
    if (link.a.deviceId === id) return [{ link, id: link.b.deviceId, port: link.a.port, far: link.b.port }]
    if (link.b.deviceId === id) return [{ link, id: link.a.deviceId, port: link.b.port, far: link.a.port }]
    return []
  })
}

/** Number of cables of each device. */
export function degrees(links: Link[]): Map<number, number> {
  const out = new Map<number, number>()
  for (const l of links) for (const e of [l.a, l.b]) out.set(e.deviceId, (out.get(e.deviceId) ?? 0) + 1)
  return out
}

/** Devices in use without any known path to the server. */
export function withoutPath(s: Pick<State, 'devices' | 'links'>): Device[] {
  const used = s.devices.filter(inUse)
  const near = new Map<number, number[]>()
  const add = (a: number, b: number) => near.set(a, [...(near.get(a) ?? []), b])
  for (const l of s.links) {
    add(l.a.deviceId, l.b.deviceId)
    add(l.b.deviceId, l.a.deviceId)
  }
  const reached = new Set(s.devices.filter((d) => d.deployment?.root).map((d) => d.id))
  // A set goes on with what is added during the loop.
  for (const id of reached) for (const n of near.get(id) ?? []) reached.add(n)
  return used.filter((d) => !reached.has(d.id))
}

export interface Line {
  /** Both devices. */
  key: string
  ids: [number, number]
  from: { x: number; y: number }
  to: { x: number; y: number }
  /** An end does not answer. */
  cut: boolean
  /** Concerns the selected device. */
  picked: boolean
  /** Part of the capacity in use, of the busiest cable. Null when unknown. */
  load: number | null
}

/** Links of a device to those of another plan. */
export interface Reference {
  key: string
  x: number
  y: number
  /** Order among those of the same device. */
  rank: number
  text: string
  ids: number[]
}

interface Drawing {
  devices: Device[]
  links: Link[]
  plans: { id: number; name: string }[]
  planId: number
  selected: number | null
  /** All the links, or only those of the selected device. */
  all: boolean
  silent: (d: Device) => boolean
  load?: (l: Link) => number | null
}

/** What to draw on a plan: one line for each pair of devices, and the references. */
export function drawLinks(o: Drawing): { lines: Line[]; references: Reference[] } {
  const byId = new Map(o.devices.map((d) => [d.id, d]))
  const lines = new Map<string, Line>()
  const away = new Map<string, { from: Device; plan: string; ids: Set<number> }>()
  const isHere = (d: Device) => d.deployment?.planId === o.planId
  for (const l of o.links) {
    const picked = l.a.deviceId === o.selected || l.b.deviceId === o.selected
    if (!o.all && !picked) continue
    const a = byId.get(l.a.deviceId)
    const b = byId.get(l.b.deviceId)
    if (!a?.deployment?.planId || !b?.deployment?.planId) continue
    if (isHere(a) && isHere(b)) {
      const key = `${a.id}-${b.id}`
      const load = o.load?.(l) ?? null
      const other = lines.get(key)?.load ?? null
      const at = (d: { x: number; y: number }) => ({ x: d.x, y: d.y })
      lines.set(key, { key, ids: [a.id, b.id], from: at(a.deployment), to: at(b.deployment), cut: o.silent(a) || o.silent(b), picked, load: load === null || other === null ? (load ?? other) : Math.max(load, other) })
      continue
    }
    for (const [from, to] of [[a, b], [b, a]] as const) {
      if (!isHere(from) || isHere(to)) continue
      const key = `${from.id}>${to.deployment?.planId}`
      const plan = o.plans.find((p) => p.id === to.deployment?.planId)?.name ?? '?'
      const found = away.get(key) ?? { from, plan, ids: new Set() }
      found.ids.add(to.id)
      away.set(key, found)
    }
  }
  const ranks = new Map<number, number>()
  const references = [...away].map(([key, r]) => {
    const rank = ranks.get(r.from.id) ?? 0
    ranks.set(r.from.id, rank + 1)
    const ids = [...r.ids]
    const text = `${ids.length === 1 ? (byId.get(ids[0] ?? 0)?.name ?? '') : `${ids.length} liens`} · ${r.plan}`
    return { key, x: r.from.deployment?.x ?? 0, y: r.from.deployment?.y ?? 0, rank, text, ids }
  })
  return { lines: [...lines.values()], references }
}

export const portText = (e: Pick<End, 'port'>) => e.port || 'port inconnu'

const storage = 'futuroplan.links'
/** Whether this device shows the links: hidden by default on a phone. */
export function linksShown(wide: boolean): boolean {
  try {
    const v = localStorage.getItem(storage)
    if (v !== null) return v === '1'
  } catch {
    // Storage disabled: the choice lasts until the page is closed.
  }
  return wide
}
export function rememberLinks(shown: boolean): void {
  try {
    localStorage.setItem(storage, shown ? '1' : '0')
  } catch {
    // See linksShown().
  }
}

/** How the links of a device open: on the search, or with a link to make. */
export type LinkIntent = { search: true } | { to: Device } | null
