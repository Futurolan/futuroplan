import type { Rate, Status } from './status'

/** Beyond this, the figures no longer describe the present. */
const life = 95_000

/** Traffic of a link, null when nothing recent is known. */
export function rateOf(s: Status | null, link: number, at: number): Rate | null {
  if (!s?.traffic || s.frozenSince || at - Date.parse(s.traffic.at) > life) return null
  return s.traffic.links[link] ?? null
}

/** Part of the capacity in use, in the busiest direction, null when unknown. */
export function loadOf(r: Rate | null): number | null {
  return r && r.speed > 0 ? Math.min(1, Math.max(r.ab, r.ba) / (r.speed * 1e6)) : null
}

export type Level = 'low' | 'mid' | 'high'
/** How loaded a link is, null when it is not measured. From the rounded figure, the one people read. */
export function levelOf(load: number | null): Level | null {
  if (load === null) return null
  const p = Math.round(load * 100)
  return p >= 80 ? 'high' : p >= 60 ? 'mid' : 'low'
}

/** Width of the line of a link on the plan, in pixels. The thinnest is not measured: the colour is not alone to tell it. */
export function widthOf(load: number | null): number {
  const level = levelOf(load)
  if (load === null || level === null) return 2
  if (level === 'low') return load < 0.25 ? 3 : 4.5
  return level === 'mid' ? 6 : 8
}

const short = new Intl.NumberFormat('fr-FR', { maximumSignificantDigits: 2 })
const whole = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 0 })
/** "1,2 Gb/s", from bits per second. */
export function formatRate(bits: number): string {
  if (bits < 500) return '0 kb/s'
  // Rounded first: 999 999 b/s is 1 Mb/s, not 1 000 kb/s.
  const [unit, by] = bits < 999_500 ? ['kb/s', 1e3] : bits < 999_500_000 ? ['Mb/s', 1e6] : ['Gb/s', 1e9]
  const v = bits / by
  return `${(v < 10 ? short : whole).format(v)} ${unit}`
}

export const percent = (load: number) => `${load > 0 && load < 0.01 ? '< 1' : Math.round(load * 100)} %`

export interface Sample {
  at: string
  ab: number
  ba: number
  peakAB: number
  peakBA: number
}

/** Top of the vertical axis: a round number just above the highest value. */
export function ceiling(highest: number): number {
  const v = Math.max(highest, 1000)
  const power = 10 ** Math.floor(Math.log10(v))
  return ([1, 2, 5, 10].find((n) => n * power >= v) ?? 10) * power
}

/** Separates the samples where some are missing: a line must not hide a hole. */
export function pieces<T extends { at: string }>(list: T[], step: number): T[][] {
  const out: T[][] = []
  let last = -Infinity
  for (const s of list) {
    const at = Date.parse(s.at)
    if (at - last > step * 1500) out.push([])
    out[out.length - 1]?.push(s)
    last = at
  }
  return out
}
