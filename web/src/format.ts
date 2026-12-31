import { session } from './session'

/** Formats a date in the time zone set by the administrator, never the device's. */
export function formatDate(iso: string, timeZone = session.value?.timezone ?? 'Europe/Paris'): string {
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone,
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(iso))
}

/** The same date as a value for a datetime-local field. */
export function toLocalInput(iso: string | null, timeZone = session.value?.timezone ?? 'Europe/Paris'): string {
  if (!iso) return ''
  const parts = new Intl.DateTimeFormat('en-GB', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(new Date(iso))
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')}T${get('hour')}:${get('minute')}`
}

export function timeZones(current: string): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] }
  const list = intl.supportedValuesOf?.('timeZone') ?? ['Europe/Paris', 'UTC']
  return list.includes(current) ? list : [current, ...list]
}
