import { iconSVG } from './icons'
import { stateNames, worst, type DeviceState } from './status'

export interface Marker {
  id: number
  x: number
  y: number
  icon: string
  label: string
  name: string
  /** Model, shown when the icon and the number are not enough. */
  detail: string
  /** Core and distribution are a little larger. */
  large: boolean
  /** Placed on this phone but not stored by the server. */
  unsaved: boolean
  /** Null when it is not monitored. */
  state: DeviceState | null
  /** Has just answered for the first time. */
  fresh?: boolean
}

export type Detail = 'groups' | 'icons' | 'labels'

/** What the markers show, from the number of zoom steps under the native size of the plan. */
export function detailAt(zoom: number): Detail {
  if (zoom >= 3) return 'labels'
  return zoom >= 1.75 ? 'icons' : 'groups'
}

/** Distance in pixels under which two markers become a group. */
const overlap: Record<Detail, [number, number]> = { groups: [40, 40], icons: [24, 24], labels: [44, 24] }

export interface Group {
  x: number
  y: number
  markers: Marker[]
}

/**
 * Groups the markers that would overlap. scale is the number of pixels per
 * unit. Those of alone always stay visible.
 */
export function group(markers: Marker[], scale: number, detail: Detail, alone: (m: Marker) => boolean): Group[] {
  const [w, h] = overlap[detail]
  const cells = new Map<string, Group[]>()
  const out: Group[] = []
  for (const m of markers) {
    const px = m.x * scale
    const py = m.y * scale
    if (alone(m)) {
      out.push({ x: m.x, y: m.y, markers: [m] })
      continue
    }
    const cx = Math.floor(px / w)
    const cy = Math.floor(py / h)
    let found: Group | undefined
    for (let i = cx - 1; i <= cx + 1 && !found; i++) {
      for (let j = cy - 1; j <= cy + 1 && !found; j++) {
        found = cells.get(`${i},${j}`)?.find((g) => Math.abs(g.x * scale - px) < w && Math.abs(g.y * scale - py) < h)
      }
    }
    if (found) {
      found.markers.push(m)
      continue
    }
    const g = { x: m.x, y: m.y, markers: [m] }
    out.push(g)
    const key = `${cx},${cy}`
    cells.set(key, [...(cells.get(key) ?? []), g])
  }
  return out
}

export function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}

/** One symbol per state: the colour alone is never enough. */
const badges: Partial<Record<DeviceState, string>> = {
  down: '<path d="m5 5 6 6m0-6-6 6"/>',
  unreachable: '<path d="M4.5 8h7"/>',
  unknown: '<path d="M5.8 6.2a2.3 2.3 0 1 1 3.4 2c-.8.5-1.2.9-1.2 1.8M8 12.4v.1"/>',
  maintenance: '<path d="M11.6 4.6a3 3 0 0 0-3.9 3.7l-3.3 3.3 1 1 3.3-3.3a3 3 0 0 0 3.7-3.9L10.7 7 9.3 6.7 9 5.3z"/>',
}
const badgeSVG = (s: DeviceState) => (badges[s] ? `<i><svg viewBox="0 0 16 16" aria-hidden="true">${badges[s]}</svg></i>` : '')

/** Class of a state. Without monitoring, a device looks like one that waits. */
const look = (s: DeviceState | null) => s ?? 'pending'

export function markerHTML(
  m: Pick<Marker, 'icon' | 'label' | 'detail' | 'large' | 'unsaved' | 'state' | 'fresh'>,
  options: { icon?: boolean; selected?: boolean; moving?: boolean } = {},
): string {
  const classes = ['marker', look(m.state), m.large && 'large', m.unsaved && 'unsaved', m.fresh && 'fresh', options.selected && 'selected', options.moving && 'moving']
  const label = options.icon ? '' : `<b>${escapeHTML(m.label)}</b>`
  const detail = !options.icon && m.detail ? `<small>${escapeHTML(m.detail)}</small>` : ''
  const badge = m.unsaved ? '<i>!</i>' : m.state ? badgeSVG(m.state) : ''
  return `<span class="${classes.filter(Boolean).join(' ')}"><span class="face">${iconSVG(m.icon)}</span>${label}${detail}${badge}</span>`
}

const having = (g: Group, s: DeviceState) => g.markers.filter((m) => m.state === s).length

/** A group takes the most serious state of its devices, and counts the outages. */
export function groupHTML(g: Group): string {
  const classes = ['marker', 'group', look(worst(g.markers.map((m) => m.state))), g.markers.some((m) => m.unsaved) && 'unsaved', g.markers.some((m) => m.fresh) && 'fresh']
  const down = having(g, 'down')
  const badge = !down && having(g, 'unreachable') ? badgeSVG('unreachable') : down ? badgeSVG('down').replace('<i>', '<i class="count">').replace('</i>', `${down}</i>`) : ''
  return `<span class="${classes.filter(Boolean).join(' ')}"><b>${g.markers.length}</b>${badge}</span>`
}

/** What a screen reader says, and what a mouse shows. */
export function groupTitle(g: Group): string {
  const [m] = g.markers
  if (g.markers.length === 1 && m) return m.state ? `${m.name}, ${stateNames[m.state]}` : m.name
  const parts = (['down', 'unreachable'] as const).flatMap((s) => (having(g, s) ? [`${having(g, s)} ${s === 'down' ? 'en panne' : 'injoignables'}`] : []))
  return `${g.markers.length} équipements${parts.length ? `, dont ${parts.join(' et ')}` : ''}`
}
