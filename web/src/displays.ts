export interface DisplaySettings {
  theme: 'auto' | 'light' | 'dark'
  /** Shown in turn, all of them when empty. */
  plans: number[]
  seconds: number
  links: boolean
  ips: boolean
  /** Shows every device, even if some overlap. */
  separate: boolean
}

export interface Display {
  id: number
  name: string
  settings: DisplaySettings
  online: boolean
  createdAt: string
  createdBy: string
}

/** Answer to a screen: a code to type, or what to show. */
export interface Screen {
  version: string
  timezone: string
  display: { name: string; settings: DisplaySettings } | null
  code: string
  seconds: number
  /** The code can also be typed on the online instance. */
  linked: boolean
}

export const defaults = (): DisplaySettings => ({ theme: 'auto', plans: [], seconds: 20, links: true, ips: false, separate: false })

/**
 * Plans a screen shows, in order. Those chosen for another event are gone: all
 * are then shown rather than nothing.
 */
export function rotation<T extends { id: number; versionId: number }>(plans: T[], chosen: number[]): T[] {
  const ready = plans.filter((p) => p.versionId)
  const kept = ready.filter((p) => chosen.includes(p.id))
  return kept.length ? kept : ready
}

/** The outages that were not there before, by device and date. */
export function newOutages<T extends { device: { id: number }; since: string }>(before: Set<string>, now: T[]): T[] {
  return now.filter((o) => !before.has(outageKey(o)))
}
export const outageKey = (o: { device: { id: number }; since: string }) => `${o.device.id} ${o.since}`
