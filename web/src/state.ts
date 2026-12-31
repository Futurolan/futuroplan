import { computed, ref, shallowRef, watch } from 'vue'
import { api, ApiError } from './api'
import { formatDate } from './format'
import { errorMessage, session, user } from './session'
import { clearStatus, readStatus, status, statusIn, type DeviceStatus } from './status'

export interface Place {
  planId: number
  x: number
  y: number
}

export interface Fields {
  name: string
  type: string
  roleId: number
  vendor: string
  model: string
  mac: string
  ip: string
}

export interface Device extends Fields {
  id: number
  archived: boolean
  /** Part of the device in the event shown. planId is 0 when it is not placed. */
  deployment: (Place & { ip: string; placedAt: string | null; placedBy: string; maintenanceAt: string | null; maintenanceBy: string; /** The server is connected to it. */ root: boolean }) | null
  /** Its own check rules, 0 for the default value. */
  rules: Rules
  /** It has its own SNMP community, that the server never gives. */
  ownCommunity?: boolean
}

/** How a device is checked. */
export interface Rules {
  /** In seconds. */
  interval: number
  /** Silences in a row before an outage. */
  failures: number
  /** Answers in a row before the end of an outage. */
  successes: number
}

export interface PlanVersion {
  id: number
  files: string
  fileName: string
  kind: 'pdf' | 'image'
  /** 0 for a blank plan, which has no file. */
  page: number
  status: 'converting' | 'ready' | 'failed'
  step: string
  width: number
  height: number
  scale: number
  maxZoom: number
  published: boolean
  createdAt: string
  createdBy: string
}

export interface Crop {
  x0: number
  y0: number
  x1: number
  y1: number
}

export interface Plan {
  id: number
  name: string
  versionId: number
  crop: Crop | null
  versions: PlanVersion[]
}

export interface LanEvent {
  id: number
  name: string
  mode: 'setup' | 'live'
  active: boolean
  createdAt: string
  placed: number
  plans: number
  /** Both set, or none. */
  productionStart: string | null
  productionEnd: string | null
}

export interface Kind {
  name: string
  icon: string
}

export interface State {
  revision: number
  /** Event whose plans and deployments are below, 0 when there is none. */
  eventId: number
  events: LanEvent[]
  plans: Plan[]
  devices: Device[]
  types: (Kind & { key: string })[]
  roles: (Kind & { id: number })[]
  /** The default ones. */
  rules: Rules
  links: Link[]
  /** Minutes left to a device to start once what it is linked to is up. */
  patience: number
  /** Whether there is a default SNMP community, and whether some must be typed again. */
  snmp?: { default: boolean; lost: boolean }
}

export interface End {
  deviceId: number
  /** Empty when unknown. */
  port: string
}

export interface Link {
  id: number
  a: End
  b: End
  origin: 'manual' | 'lldp'
}

/** Everything the interface shows, null until the first answer. */
export const state = shallowRef<State | null>(null)
export const stateError = ref('')
/** False when the server stopped answering: what is shown may be out of date. */
export const online = ref(true)
/** Last moment when the data shown was known to be current. */
export const freshAt = ref(new Date().toISOString())

export const activeEvent = computed(() => state.value?.events.find((e) => e.active) ?? null)
/** Event on screen: the active one, unless this person looks at another. */
export const currentEvent = computed(() => state.value?.events.find((e) => e.id === state.value?.eventId) ?? null)
/** What this person chose to look at, 0 to follow the active event. */
let viewed = 0

/** Shows another event on this device only. */
export async function viewEvent(e: LanEvent): Promise<void> {
  viewed = e.active ? 0 : e.id
  await refresh()
}

function withEvent(path: string, id: number): string {
  return id ? `${path}${path.includes('?') ? '&' : '?'}event=${id}` : path
}
/** What this page reads: a screen has its own addresses. */
let base = ''
export const plans = computed(() => state.value?.plans ?? [])
export const devices = computed(() => state.value?.devices ?? [])

export function versionOf(plan: Plan | undefined, id = plan?.versionId): PlanVersion | undefined {
  return plan?.versions.find((v) => v.id === id)
}

export const isBlank = (v: PlanVersion | undefined): boolean => v?.page === 0

/** Adds an empty plan to the event on screen. */
export const addBlankPlan = (name: string) => change('POST', '/plans', { blank: true, name })
export const blankName = 'Plan vide'

/**
 * Turns a reading into one that never runs twice at the same time. Resolves once
 * data at least as recent as the call is shown.
 */
function single(read: () => Promise<void>): () => Promise<void> {
  let loading: Promise<void> | null = null
  let again = false
  return () => {
    if (loading) {
      again = true
      return loading
    }
    loading = (async () => {
      try {
        do {
          again = false
          await read()
          freshAt.value = new Date().toISOString()
          stateError.value = ''
          online.value = true
        } while (again)
      } catch (e) {
        if (e instanceof ApiError && e.status === 0) online.value = false
        stateError.value = errorMessage(e)
      } finally {
        loading = null
      }
    })()
    return loading
  }
}

/** Reads the plans, the inventory and the positions again. */
export const refresh = single(async () => {
  const asked = viewed
  const answer = await api<State>('GET', withEvent(base + '/state', asked))
  // Deleted meanwhile, or now the active one: back to following it.
  if (viewed === asked && (answer.eventId !== asked || answer.events.some((e) => e.id === asked && e.active))) viewed = 0
  state.value = answer
})
const refreshStatus = single(() => readStatus(base))

// The server sends a message at each change, and every 10 seconds otherwise.
const silence = 25_000
let source: EventSource | null = null
let heardAt = 0
let timer: ReturnType<typeof setInterval> | undefined

function listen(): void {
  source?.close()
  heardAt = performance.now()
  source = new EventSource(`/api${base}/live`)
  source.onmessage = (m) => {
    heardAt = performance.now()
    // One number for the data, one for the states: only what changed is read.
    const [data, states] = String(m.data).split(' ').map(Number)
    const same = state.value?.revision === data
    if (!same) void refresh()
    if (status.value?.revision !== states) void refreshStatus()
    else if (same) {
      online.value = true
      freshAt.value = new Date().toISOString()
    }
  }
  source.onerror = () => {
    online.value = false
  }
}

function check(): void {
  if (performance.now() - heardAt > silence || source?.readyState === EventSource.CLOSED) {
    online.value = false
    listen()
    void refresh() // also finds out that the session is over
    void refreshStatus()
  } else if (!state.value || !status.value) {
    void refresh()
    void refreshStatus()
  }
}

function follow(): void {
  online.value = true
  void refresh()
  void refreshStatus()
  listen()
  timer = setInterval(check, 5_000)
}

/** Follows the server on a screen, without anyone signed in. */
export function startScreen(): void {
  if (base) return
  base = '/tv'
  follow()
}

/** Follows the server as long as someone is signed in. */
export function startLive(): void {
  watch(
    () => user.value?.id,
    (id) => {
      clearInterval(timer)
      source?.close()
      source = null
      state.value = null
      clearStatus()
      viewed = 0
      if (id !== undefined) follow()
    },
    { immediate: true },
  )
  // A phone taken out of a pocket must not wait for the next check.
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && user.value) check()
  })
}

/** Sends a change about the event on screen, or another one, then shows its result. */
export async function change<T = { operation: number }>(method: string, path: string, body?: unknown, eventId = state.value?.eventId ?? 0): Promise<T> {
  const answer = await api<T>(method, withEvent(path, eventId), body)
  await refresh()
  return answer
}

/** Status of a device in the event on screen, null when it is not monitored. */
export function statusOf(d: Pick<Device, 'id' | 'deployment'>): DeviceStatus | null {
  return statusIn(state.value, status.value, d)
}

/** Devices that are down in the event on screen. */
export const outages = computed(() => devices.value.filter((d) => statusOf(d)?.state === 'down'))

/** An outage of the event on screen, with what it makes unreachable. */
export interface Outage {
  device: Device
  since: string
  behind: number[]
}
export const alerts = computed<Outage[]>(() => {
  if (!status.value || status.value.eventId !== state.value?.eventId) return []
  const byId = new Map(devices.value.map((d) => [d.id, d]))
  return status.value.alerts.flatMap((a) => {
    const device = byId.get(a.deviceId)
    return device ? [{ device, since: a.since, behind: a.behind }] : []
  })
})
/** "SW-12 en panne, 34 injoignables" */
export function outageText(o: Outage): string {
  const n = o.behind.length
  return `${o.device.name} en panne${n ? `, ${n} injoignable${n > 1 ? 's' : ''}` : ''}`
}
/** What makes a device unreachable. */
export function cause(id: number): Device | undefined {
  return alerts.value.find((a) => a.behind.includes(id))?.device
}

/** The time alone, with its date when it is not from the last hours. */
export function moment(iso: string): string {
  return Date.now() - Date.parse(iso) < 12 * 3600_000 ? clock(iso) : formatDate(iso)
}
export function clock(iso: string): string {
  return new Intl.DateTimeFormat('fr-FR', { timeZone: session.value?.timezone ?? 'Europe/Paris', hour: '2-digit', minute: '2-digit' }).format(new Date(iso))
}
