import type { End } from './state'

/** What a device says by SNMP. */
export interface Port {
  name: string
  alias: string
  enabled: boolean
  up: boolean
  /** In Mb/s, 0 when unknown. */
  speed: number
}
export interface Reading {
  at: string
  name: string
  description: string
  startedAt: string
  vendor: string
  model: string
  serial: string
  mac: string
  ports: Port[]
  lldp: boolean
}
/** Null for a device that is only checked by ping. */
export type SNMP = { error?: string; reading: Reading | null } | null

export const speedText = (mbps: number) => (mbps === 0 ? '' : mbps < 1000 ? `${mbps} Mb/s` : `${(mbps / 1000).toLocaleString('fr-FR')} Gb/s`)

/** What the readings show, compared with the inventory and the links. */
export interface Discovery {
  eventId: number
  asked: number
  read: number
  waiting: number
  failing: { deviceId: number; error: string }[]
  noLldp: number[]
  oldest: string | null
  links: { key: string; linkId: number; a: End; b: End }[]
  /** Deleted by someone, and still seen. This and lost are missing from an older instance. */
  refused?: { key: string; linkId: number; a: End; b: End }[]
  /** Links that LLDP does not confirm. */
  lost?: { linkId: number; deviceId: number; message: string; moved: boolean }[]
  fields: { key: string; deviceId: number; field: 'mac' | 'vendor' | 'model'; value: string }[]
  strangers: { deviceId: number; port: string; name: string; mac: string; description: string; knownId: number }[]
  differences: { deviceId: number; message: string }[]
}
export const fieldNames = { mac: 'Adresse MAC', vendor: 'Constructeur', model: 'Modèle' }
