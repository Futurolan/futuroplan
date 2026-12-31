// Fills an empty installation with the simulated fleet, through the API: event,
// plans, inventory (read from the standard input), links (in DEMO_LINKS) and
// positions.
import { readFile } from 'node:fs/promises'
import { text } from 'node:stream/consumers'

const base = process.argv[2]
const inventory = await text(process.stdin)
let cookie = ''

async function call(method, path, body) {
  const file = body instanceof Uint8Array
  const res = await fetch(base + '/api' + path, {
    method,
    headers: { cookie, ...(body && !file ? { 'Content-Type': 'application/json' } : {}) },
    ...(body ? { body: file ? body : JSON.stringify(body) } : {}),
  })
  const answer = await res.text()
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${answer}`)
  const set = res.headers.getSetCookie()[0]
  if (set) cookie = set.split(';')[0]
  return answer ? JSON.parse(answer) : null
}

const password = 'demonstration'
await call('POST', '/setup', { code: process.env.DEMO_CODE, username: 'admin', password })
await call('POST', '/users', { username: 'lecture', password, role: 'viewer' })
await call('POST', '/events', { name: 'LAN de démonstration' })

const pdf = await readFile(new URL('../testdata/plans/halls-v1.pdf', import.meta.url))
const upload = await call('POST', '/uploads', new Uint8Array(pdf))
for (const [i, name] of ['Halls 1 et 2', 'Mezzanine'].entries()) {
  await call('POST', '/plans', { upload: upload.token, fileName: 'halls-v1.pdf', page: i + 1, name })
}

const { mapping, check } = await call('POST', '/import/preview', { text: inventory })
await call('POST', '/import', { text: inventory, mapping, check, eventIps: true })

// Those of three access points are left out, to be found on the page Découverte.
const typed = process.env.DEMO_LINKS.split('\n').filter((l) => !/^BORNE-12[125],/.test(l)).join('\n')
const cables = await call('POST', '/links/import/preview', { text: typed })
await call('POST', '/links/import', { text: typed, columns: cables.columns, check: cables.check })

// Positions that look like a real hall: access switches on the tables, access
// points above them, the rest along the walls.
const { devices, plans, events } = await call('GET', '/state')
const event = events.find((e) => e.active).id
const [halls, mezzanine] = plans.map((p) => p.id)
const counters = {}
const tables = (i, perRow) => {
  const column = i % perRow
  const half = perRow / 2
  return { x: (column < half ? 100 : 640) + (column % half) * (432 / half), y: 95 + Math.floor(i / perRow) * 29 }
}
function place(name) {
  // The second half of the load test, beside the first one.
  const [, series, number] = /^(.*?)-?(\d+)$/.exec(name)
  if (Number(number) > 500) {
    const at = position(series, `${series} bis`)
    return at && { ...at, x: at.x + 14, y: at.y + 11 }
  }
  return position(series, series)
}
function position(series, counter) {
  const i = (counters[counter] = (counters[counter] ?? -1) + 1)
  switch (series) {
    case 'sw-5200tx':
      return i < 240 ? { planId: halls, ...tables(i, 12) } : { planId: mezzanine, ...tables(i - 240, 8) }
    case 'BORNE': {
      const at = i < 100 ? tables(i, 10) : tables(i - 100, 6)
      return { planId: i < 100 ? halls : mezzanine, x: at.x + 30, y: at.y + (i < 100 ? Math.floor(i / 10) * 29 : Math.floor((i - 100) / 6) * 14) + 14 }
    }
    case 'sw-4100x-poe':
      return { planId: halls, x: i % 2 ? 1100 : 60, y: 110 + Math.floor(i / 2) * 58 }
    case 'sw-2000-poe':
      return { planId: mezzanine, x: i % 2 ? 1100 : 60, y: 110 + Math.floor(i / 2) * 58 }
    case 'sw-6400sr-distri':
      return { planId: halls, x: 566, y: 120 + i * 36 }
    case 'TV':
      return { planId: halls, x: 90 + i * 36, y: 740 }
    case 'sw-6400qr':
    case 'sw-5200tx-srv':
    case 'EventWLC':
    case 'fw-nord':
    case 'fw-sud':
      return { planId: halls, x: { 'fw-nord': 600, 'fw-sud': 645, 'sw-6400qr': 700, 'sw-5200tx-srv': 800, EventWLC: 1000 }[series] + i * 45, y: 790 }
  }
  return null // a spare, not monitored
}
for (const d of devices) {
  const to = place(d.name)
  if (to) await call('PUT', `/devices/${d.id}/place`, { eventId: event, from: null, to })
}
// The server is connected to one of the switches of the servers.
await call('PUT', `/devices/${devices.find((d) => d.name.startsWith('sw-5200tx-srv')).id}/root`, { root: true })
await call('PUT', `/events/${event}/mode`, { mode: 'live' })
// The simulated devices accept this one.
await call('PUT', '/settings/snmp', { community: 'public' })
