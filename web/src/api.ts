export type Role = 'viewer' | 'editor' | 'administrator'

export interface User {
  id: number
  username: string
  role: Role
  disabled: boolean
  createdAt: string
  lastLoginAt: string | null
}

export interface Notices {
  recovery: { at: string; backupAt: string | null; damaged: string } | null
  backupFailed: boolean
  diskLow: boolean
}

export interface Session {
  user: User | null
  setupRequired: boolean
  timezone: string
  notices: Notices | null
  /** Only on the online instance, which shows a copy of the local one. */
  mirror: { /** False until the first data arrive. */ linked: boolean } | null
  /** Address of the online instance, on the local one, empty without a link. */
  onlineUrl: string
}

export interface System {
  version: string
  now: string
  lastBackup: string | null
  diskFree: number
}

/** Error whose message can be shown as is. Status 0 means that the server did not answer. */
export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

const lost = 'Serveur injoignable.'
let hint = ' Vérifie que le téléphone est bien resté sur le wifi.'
/** What to check when the server does not answer. */
export function setUnreachableHint(text: string): void {
  hint = text
}

let onSignedOut: () => void = () => undefined
/** Called when the server answers that the session is over. */
export function setSignedOutHandler(fn: () => void): void {
  onSignedOut = fn
}

const timeout = 15_000
/** For a file: 100 MB on a slow wifi. */
const uploadTimeout = 10 * 60_000

/** Calls the server. A Blob is sent as is, anything else in JSON. */
export async function api<T = undefined>(method: string, path: string, body?: unknown): Promise<T> {
  const file = body instanceof Blob
  const abort = new AbortController()
  const timer = setTimeout(() => abort.abort(), file ? uploadTimeout : timeout)
  let status: number
  let text: string
  try {
    const res = await fetch('/api' + path, {
      method,
      signal: abort.signal,
      headers: body === undefined ? {} : { 'Content-Type': file ? 'application/octet-stream' : 'application/json' },
      ...(body === undefined ? {} : { body: file ? body : JSON.stringify(body) }),
    })
    status = res.status
    text = await res.text()
  } catch {
    throw new ApiError(0, lost + hint)
  } finally {
    clearTimeout(timer)
  }

  let data: unknown
  try {
    data = text === '' ? undefined : JSON.parse(text)
  } catch {
    // Not our server: a proxy, or the sign-in page of a wifi network.
    throw new ApiError(0, lost + hint)
  }
  if (status >= 200 && status < 300) return data as T
  if (status === 401 && path !== '/session') onSignedOut()
  const message = (data as { error?: unknown } | undefined)?.error
  throw new ApiError(status, typeof message === 'string' ? message : `Erreur du serveur (${status}).`)
}
