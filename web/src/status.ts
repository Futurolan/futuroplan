import { computed, ref, shallowRef } from 'vue'
import { api } from './api'
import { inUse } from './devices'
import type { Device, State } from './state'

/** The states that the server gives, the most serious first. */
export const states = ['down', 'unreachable', 'unknown', 'pending', 'up', 'maintenance'] as const
export type DeviceState = (typeof states)[number]

export const stateNames: Record<DeviceState, string> = {
  down: 'en panne',
  unreachable: 'injoignable',
  unknown: 'incertain',
  pending: 'en attente',
  up: 'en ligne',
  maintenance: 'en maintenance',
}

export interface DeviceStatus {
  state: DeviceState
  since: string | null
  /** False when it never answered in this event. */
  seen: boolean
  /** Why it cannot be checked. */
  reason?: string
  /** Placed, never seen, although what it is linked to has been up for a while. */
  overdue?: boolean
}

/** An outage, with all it cuts from the server. */
export interface Alert {
  /** 0 when the server itself is cut from the network. */
  deviceId: number
  since: string
  behind: number[]
}

/** Traffic of a link, in bits per second. */
export interface Rate {
  /** From the first device of the link to the second one. */
  ab: number
  ba: number
  /** Capacity in Mb/s, 0 when unknown. */
  speed: number
  /** The device that was read. Missing from an older instance. */
  by?: number
}

export interface Status {
  revision: number
  eventId: number
  ready: boolean
  storing: boolean
  now: number
  /** On the online instance, when the local one went silent. Nothing is current any more. */
  frozenSince?: string | null
  devices: Record<number, DeviceStatus>
  /** The latest first. */
  alerts: Alert[]
  /** Only what could be read, by link. */
  traffic?: { at: string; links: Record<number, Rate> }
}

/** State of the devices of the active event, null until the first answer. */
export const status = shallowRef<Status | null>(null)

/** Milliseconds to add to the clock of this device to get the one of the server. */
export const clockGap = ref(0)
/** Present time of the server, followed to within a few seconds. */
export const now = ref(Date.now())
/** Nothing lasts any longer once the data are frozen. */
const present = () => (status.value?.frozenSince ? Date.parse(status.value.frozenSince) : Date.now() + clockGap.value)
setInterval(() => (now.value = present()), 5_000)
/** Since when nothing is received from the site, empty when all is well. */
export const frozenSince = computed(() => status.value?.frozenSince ?? '')

export interface Arrivals {
  ids: Set<number>
  /** Changes at each arrival. */
  at: number
}
/** Devices that have just answered for the first time. */
export const arrivals = shallowRef<Arrivals>({ ids: new Set(), at: 0 })
/** How long they stand out. */
const freshness = 8_000
let forget: ReturnType<typeof setTimeout> | undefined

/** Devices that answer for the first time between two answers of the server. */
export function firstAnswers(before: Status | null, after: Status): number[] {
  if (!before?.ready || before.eventId !== after.eventId) return []
  return Object.entries(after.devices)
    .filter(([id, d]) => d.state === 'up' && before.devices[Number(id)]?.seen === false)
    .map(([id]) => Number(id))
}

export async function readStatus(base: string): Promise<void> {
  const answer = await api<Status>('GET', base + '/status')
  clockGap.value = answer.now - Date.now()
  const fresh = firstAnswers(status.value, answer)
  status.value = answer
  now.value = present()
  if (fresh.length === 0) return
  arrivals.value = { ids: new Set([...arrivals.value.ids, ...fresh]), at: Date.now() }
  clearTimeout(forget)
  forget = setTimeout(() => (arrivals.value = { ids: new Set(), at: 0 }), freshness)
}

export function clearStatus(): void {
  status.value = null
  arrivals.value = { ids: new Set(), at: 0 }
}

/** Status of a device in the event on screen, null when it is not monitored there: a spare, or another event. */
export function statusIn(s: Pick<State, 'eventId'> | null, all: Status | null, d: Pick<Device, 'id' | 'deployment'>): DeviceStatus | null {
  if (!s || !inUse(d)) return null
  if (!all) return { state: 'unknown', since: null, seen: true }
  if (all.eventId !== s.eventId) return null
  // Just added: the server has not taken it into account yet.
  return all.devices[d.id] ?? { state: all.ready ? 'pending' : 'unknown', since: null, seen: false }
}

export type Counts = Record<DeviceState, number>
export function count(list: (DeviceStatus | null)[]): Counts {
  const out: Counts = { down: 0, unreachable: 0, unknown: 0, pending: 0, up: 0, maintenance: 0 }
  for (const s of list) if (s) out[s.state]++
  return out
}

/** The most serious state of a group. */
export function worst(list: (DeviceState | null)[]): DeviceState | null {
  return states.find((s) => list.includes(s)) ?? null
}

/**
 * What is wrong with the monitoring itself, empty when all is well. Without
 * it, hundreds of outages would hide that the server lost its network.
 */
export function trouble(s: Status | null, at: number): string {
  if (!s?.ready) return ''
  if (s.alerts.some((a) => a.deviceId === 0)) return 'Supervision aveugle : les équipements raccordés au serveur ne répondent plus.'
  const all = Object.values(s.devices).filter((d) => d.state !== 'maintenance')
  const checked = all.filter((d) => d.state !== 'unknown')
  const failing = all.filter((d) => d.state === 'unknown' && d.since !== null)
  if (checked.length === 0 && failing.length > 0) {
    const reason = failing.find((d) => d.reason)?.reason
    if (reason) return `Supervision interrompue. ${reason}`
    // Normal for a few seconds after a restart.
    if (failing.every((d) => at - Date.parse(d.since ?? '') > 60_000)) return 'Supervision interrompue : les équipements ne sont plus contrôlés.'
  }
  const seen = checked.filter((d) => d.seen)
  if (seen.length >= 3 && seen.every((d) => d.state === 'down' || d.state === 'unreachable')) {
    return 'Plus aucun équipement ne répond : le serveur a peut-être perdu le réseau.'
  }
  return ''
}
export const problem = computed(() => trouble(status.value, now.value))

/** "depuis 12 min", then the date once it is more useful. */
export function duration(from: string, to: number): string {
  const minutes = Math.floor((to - Date.parse(from)) / 60_000)
  if (minutes < 1) return "moins d'une minute"
  if (minutes < 60) return `${minutes} min`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} h ${String(minutes % 60).padStart(2, '0')}`
  return `${Math.floor(hours / 24)} j ${hours % 24} h`
}

