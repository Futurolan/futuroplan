import { computed, ref, toRaw, watch } from 'vue'
import { api, ApiError } from './api'
import { errorMessage, user } from './session'
import { change, currentEvent, refresh, state, type Device, type Place } from './state'
import { placeOf } from './devices'

/** A placement the server has not confirmed yet. */
export interface Unsaved {
  deviceId: number
  eventId: number
  name: string
  from: Place | null
  to: Place
  /** Why it is not stored, empty while it is being sent. */
  error: string
}

/** By device. Kept on the phone, so that a reload or a flat battery loses nothing. */
export const unsaved = ref<Record<number, Unsaved>>({})
export const failed = computed(() => Object.values(unsaved.value).filter((u) => u.error !== ''))

const key = () => `futuroplan.unsaved.${user.value?.id ?? 0}`

export function loadUnsaved(): void {
  unsaved.value = {}
  if (!user.value) return
  try {
    const list = JSON.parse(localStorage.getItem(key()) ?? '{}') as Record<number, Unsaved>
    for (const u of Object.values(list)) unsaved.value[u.deviceId] = { ...u, error: u.error || 'Envoi interrompu.' }
  } catch {
    // Storage disabled or damaged.
  }
}

export function startPlacements(): void {
  watch(() => user.value?.id, loadUnsaved, { immediate: true })
  watch(
    unsaved,
    (list) => {
      if (!user.value) return
      try {
        localStorage.setItem(key(), JSON.stringify(list))
      } catch {
        // The placement stays on screen until the page is closed.
      }
    },
    { deep: true },
  )
}

interface Done {
  name: string
  /** Said once it is undone. */
  undone: string
  operation: Promise<number>
}
const back = (name: string) => `Annulé : ${name} revient à sa place précédente.`
/** What this person can still undo, the last one at the end. */
const done = ref<Done[]>([])
export const lastDone = computed(() => done.value.at(-1))

/** Only the last placement of a device is shown and kept. */
const isLast = (u: Unsaved) => toRaw(unsaved.value[u.deviceId]?.to) === toRaw(u.to)

async function send(u: Unsaved): Promise<number> {
  try {
    const { operation } = await api<{ operation: number }>('PUT', `/devices/${u.deviceId}/place`, { eventId: u.eventId, from: u.from, to: u.to })
    // Shown as unsaved until the new state is there, to avoid a flicker.
    await refresh()
    // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
    if (isLast(u)) delete unsaved.value[u.deviceId]
    return operation
  } catch (e) {
    if (isLast(u)) unsaved.value[u.deviceId] = { ...u, error: errorMessage(e) }
    if (e instanceof ApiError && e.status === 409) await refresh()
    throw e
  }
}

const known = (id: number) => placeOf(state.value?.devices.find((x) => x.id === id))
/** Placements being sent, by device. */
const sending = new Map<number, { to: Place; sent: Promise<number> }>()

/**
 * Sends the placements of a device one after the other: someone adjusting a
 * position moves it again before the server has answered.
 */
function queue(u: Unsaved): Promise<number> {
  const previous = sending.get(u.deviceId)
  unsaved.value[u.deviceId] = { ...u, error: '' }
  const sent = (async () => {
    if (previous) {
      u.from = await previous.sent.then(
        () => previous.to,
        () => (u.eventId === state.value?.eventId ? known(u.deviceId) : u.from),
      )
    }
    return send(u)
  })()
  const entry = { to: u.to, sent }
  sending.set(u.deviceId, entry)
  const clear = () => {
    if (sending.get(u.deviceId) === entry) sending.delete(u.deviceId)
  }
  sent.then(clear, clear)
  return sent
}

/** Places a device. The result is visible at once, whatever the network does. */
export function place(d: Device, to: Place): void {
  const event = currentEvent.value
  if (!event) return
  const rounded = { planId: to.planId, x: Math.round(to.x * 100) / 100, y: Math.round(to.y * 100) / 100 }
  const operation = queue({ deviceId: d.id, eventId: event.id, name: d.name, from: placeOf(d), to: rounded, error: '' })
  const entry = { name: d.name, undone: back(d.name), operation }
  done.value.push(entry)
  operation.catch(() => {
    done.value = done.value.filter((e) => e.operation !== operation) // stays in the unsaved list
  })
}

/** Links two devices without leaving the placement. Undone like a placement. */
export async function link(from: Device, to: Device): Promise<void> {
  const { operation } = await change('POST', '/links', { links: [{ a: { deviceId: from.id, port: '' }, b: { deviceId: to.id, port: '' } }] })
  if (operation) done.value.push({ name: `lien avec ${to.name}`, undone: `Annulé : ${from.name} n'est plus relié à ${to.name}.`, operation: Promise.resolve(operation) })
}

/** Sends the failed placements again, from the position now known. */
export async function resend(): Promise<void> {
  for (const u of failed.value) {
    const operation = queue({ ...toRaw(u), from: u.eventId === state.value?.eventId ? known(u.deviceId) : u.from })
    done.value.push({ name: u.name, undone: back(u.name), operation })
    await operation.catch(() => {
      done.value = done.value.filter((e) => e.operation !== operation)
    })
  }
}

export function abandon(): void {
  for (const u of failed.value) {
    // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
    delete unsaved.value[u.deviceId]
  }
}

/** Cancels the last placement or link made on this device. Returns what to say. */
export async function undoLast(): Promise<string> {
  const last = done.value.at(-1)
  if (!last) return ''
  const operation = await last.operation
  if (operation !== 0) await api('POST', `/operations/${operation}/undo`)
  done.value = done.value.filter((e) => e !== last)
  await refresh()
  return last.undone
}

export function forgetDone(): void {
  done.value = []
}

/** The device as it must be shown, with its unsaved position if any. */
export function shown(d: Device): Device {
  const u = unsaved.value[d.id]
  if (!u || u.eventId !== state.value?.eventId) return d
  const base = d.deployment ?? { ip: d.ip, placedAt: null, placedBy: '', maintenanceAt: null, maintenanceBy: '', root: false }
  return { ...d, deployment: { ...base, ...u.to } }
}
