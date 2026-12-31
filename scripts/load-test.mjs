// Load and brutal stops on the whole application: 1000 simulated devices and 30
// pages. See scripts/load-test.sh, that prepares everything.
//
// Each page speaks to the server exactly like web/src/state.ts: it listens to
// /api/live, and reads again the data or the states when their revision
// changed. Only the drawing is missing: a real browser is opened beside.
import { execFileSync } from 'node:child_process'
import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { performance } from 'node:perf_hooks'
import { setTimeout as sleep } from 'node:timers/promises'

const base = process.env.DEMO_URL
const pages = Number(process.env.LOAD_PAGES ?? 30)
const calm = Number(process.env.LOAD_SECONDS ?? 60)
const kills = Number(process.env.LOAD_KILLS ?? 8)
const report = process.env.LOAD_REPORT
const password = 'demonstration'
const limit = 40_000 // from the specification

const run = (command, ...args) => execFileSync(command, args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
const compose = (...args) => run('docker', 'compose', '-f', process.env.DEMO_COMPOSE, ...args)
const sim = (...args) => run('./scripts/sim.sh', ...args)
const log = (...args) => console.log(new Date().toISOString().slice(11, 19), ...args)
const results = {}
const problems = []
function problem(text) {
  problems.push(text)
  log('PROBLÈME :', text)
}

// ---- Measures

let samples = {} // durations in milliseconds, by kind
let failures = 0
const add = (kind, ms) => (samples[kind] ??= []).push(ms)
function summary(list) {
  const s = [...list].sort((a, b) => a - b)
  const at = (q) => Math.round(s[Math.min(s.length - 1, Math.floor(q * s.length))] * 10) / 10
  return s.length ? { n: s.length, p50: at(0.5), p95: at(0.95), p99: at(0.99), max: at(1) } : { n: 0 }
}

// This program must not be what is slow.
let lag = 0
let ticked = performance.now()
setInterval(() => {
  const now = performance.now()
  lag = Math.max(lag, now - ticked - 100)
  ticked = now
}, 100).unref()

const containerId = () => compose('ps', '--all', '--quiet', 'futuroplan').trim()
/** Directory of the control group: what the kernel counted for the container. */
function group() {
  const pid = run('docker', 'inspect', '--format', '{{.State.Pid}}', containerId()).trim()
  return `/sys/fs/cgroup${readFileSync(`/proc/${pid}/cgroup`, 'utf8').trim().split('::')[1]}`
}
function usage() {
  const dir = group()
  const stat = Object.fromEntries(readFileSync(`${dir}/cpu.stat`, 'utf8').trim().split('\n').map((l) => l.split(' ')))
  const memory = Object.fromEntries(readFileSync(`${dir}/memory.stat`, 'utf8').trim().split('\n').map((l) => l.split(' ')))
  return { at: performance.now(), cpu: Number(stat.usage_usec), periods: Number(stat.nr_periods), throttled: Number(stat.nr_throttled), anon: Number(memory.anon), peak: Number(readFileSync(`${dir}/memory.peak`, 'utf8')) }
}
/** Runs a phase and measures the application meanwhile. */
async function phase(name, work) {
  log(`--- ${name}`)
  samples = {}
  failures = 0
  lag = 0
  const before = usage()
  let busiest = 0
  let last = before
  const watch = setInterval(() => {
    const now = usage()
    busiest = Math.max(busiest, (now.cpu - last.cpu) / 1000 / (now.at - last.at))
    last = now
  }, 1000)
  try {
    await work()
  } finally {
    clearInterval(watch)
  }
  const after = usage()
  const mib = (n) => Math.round(n / 1048576)
  results[name] = {
    seconds: Math.round((after.at - before.at) / 1000),
    cpuCores: Math.round((after.cpu - before.cpu) / 10 / (after.at - before.at)) / 100,
    cpuBusiestSecond: Math.round(busiest * 100) / 100,
    throttledPercent: after.periods > before.periods ? Math.round((100 * (after.throttled - before.throttled)) / (after.periods - before.periods)) : 0,
    memoryMiB: mib(after.anon),
    memoryPeakWithCacheMiB: mib(after.peak),
    failures,
    testLagMs: Math.round(lag),
    ms: Object.fromEntries(Object.entries(samples).map(([k, v]) => [k, summary(v)])),
  }
  log(JSON.stringify(results[name]))
}

// ---- Pages

async function request(cookie, method, path, body, kind) {
  const start = performance.now()
  const res = await fetch(`${base}/api${path}`, {
    method,
    headers: { cookie, ...(body ? { 'Content-Type': 'application/json' } : {}) },
    ...(body ? { body: JSON.stringify(body) } : {}),
    signal: AbortSignal.timeout(20_000),
  })
  const answer = await res.arrayBuffer()
  if (kind) add(kind, performance.now() - start)
  if (!res.ok) throw Object.assign(new Error(`${method} ${path}: ${res.status} ${Buffer.from(answer)}`), { status: res.status })
  return { res, json: () => (answer.byteLength ? JSON.parse(Buffer.from(answer)) : null) }
}
/** Each page has its own account: the attempts are limited for each one. */
async function createAccounts(cookie) {
  const { length } = (await request(cookie, 'GET', '/users')).json()
  for (let i = length - 2; i < pages; i++) await request(cookie, 'POST', '/users', { username: `page${i}`, password, role: 'viewer' })
}
async function signIn(username) {
  const { res } = await request('', 'POST', '/session', { username, password }, 'connexion')
  return res.headers.getSetCookie()[0].split(';')[0]
}

let expected = new Map() // name of a device → states it may have while the test acts on it
let judging = false // what a page shows is compared with the simulated network
let names = new Map()
const wrong = new Set()

class Page {
  constructor(cookie) {
    this.cookie = cookie
    this.heardAt = 0
    this.online = false
    this.refresh = this.single(async () => {
      this.state = (await request(this.cookie, 'GET', '/state', null, 'données')).json()
    })
    this.refreshStatus = this.single(async () => {
      this.status = (await request(this.cookie, 'GET', '/status', null, 'états')).json()
      this.statusAt = performance.now()
      this.judge()
    })
  }
  single(read) {
    let loading = null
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
          } while (again)
        } catch {
          failures++
        } finally {
          loading = null
        }
      })()
      return loading
    }
  }
  /** Never an outage that does not exist. */
  judge() {
    if (!judging) return
    for (const [id, d] of Object.entries(this.status.devices)) {
      const name = names.get(Number(id))
      if ((d.state === 'down' || d.state === 'unreachable') && !expected.get(name)?.includes(d.state)) {
        const text = `${name} affiché « ${d.state} » à tort`
        if (!wrong.has(text)) problem(text)
        wrong.add(text)
      }
    }
  }
  async listen() {
    while (!this.closed) {
      this.stream = new AbortController()
      try {
        this.heardAt = performance.now()
        const res = await fetch(`${base}/api/live`, { headers: { cookie: this.cookie }, signal: this.stream.signal })
        if (!res.ok) throw new Error(`live: ${res.status}`)
        let rest = ''
        for await (const part of res.body.pipeThrough(new TextDecoderStream())) {
          this.heardAt = performance.now()
          rest += part
          const messages = rest.split('\n\n')
          rest = messages.pop()
          for (const m of messages) {
            const [data, states] = m.replace('data: ', '').split(' ').map(Number)
            this.online = true
            if (this.state?.revision !== data) void this.refresh()
            if (this.status?.revision !== states) void this.refreshStatus()
          }
        }
      } catch {
        // like a browser: again, a little later
      }
      this.online = false
      if (!this.closed) await sleep(3000)
    }
  }
  open() {
    void this.refresh()
    void this.refreshStatus()
    void this.listen()
    this.timer = setInterval(() => {
      if (performance.now() - this.heardAt > 25_000) this.stream.abort()
      if (!this.state || !this.status) {
        void this.refresh()
        void this.refreshStatus()
      }
    }, 5000)
  }
  /** Someone looks at the map, then at devices, one after the other. */
  async browse() {
    while (!this.closed) {
      await sleep(4000 + Math.random() * 8000)
      try {
        const d = this.state.devices[Math.floor(Math.random() * this.state.devices.length)]
        const v = this.state.plans[Math.floor(Math.random() * this.state.plans.length)].versions.find((v) => v.published)
        await request(this.cookie, 'GET', `/devices/${d.id}/monitoring`, null, 'fiche')
        const z = v.maxZoom
        await Promise.all([0, 1, 2, 3].map((i) => request(this.cookie, 'GET', `/tiles/${v.files}/light/${z}/${i >> 1}/${i & 1}`, null, 'tuile')))
        if (Math.random() < 0.3) await request(this.cookie, 'GET', '/outages', null, 'pannes')
      } catch {
        failures++
      }
    }
  }
}

// ---- Writers: people placing devices

const written = new Map() // id → { last, maybe }: confirmed position, and one without an answer
let writing = false
let writes = 0
async function writer(cookie, ids, event, pause) {
  while (true) {
    if (!writing) {
      await sleep(100)
      continue
    }
    const id = ids[Math.floor(Math.random() * ids.length)]
    const w = written.get(id)
    const to = { planId: w.last.planId, x: Math.round(Math.random() * 100000) / 100, y: Math.round(Math.random() * 70000) / 100 }
    try {
      w.maybe = to
      await request(cookie, 'PUT', `/devices/${id}/place`, { eventId: event, from: w.last, to }, 'placement')
      w.last = to
      w.maybe = null
      writes++
    } catch (e) {
      failures++
      if (e.status) problem(e.message)
      // No answer: it is known after reading again.
      while (w.maybe) await settle(cookie).catch(() => sleep(200))
    }
    await sleep(pause * (0.5 + Math.random()))
  }
}
/** Compares the positions with what was confirmed. */
let settling = null
function settle(cookie) {
  return (settling ??= (async () => {
    const unsure = [...written.values()].filter((w) => w.maybe)
    const { devices } = (await request(cookie, 'GET', '/state')).json()
    let lost = 0
    const same = (p, d) => p && d.deployment?.planId === p.planId && d.deployment.x === p.x && d.deployment.y === p.y
    for (const d of devices) {
      const w = written.get(d.id)
      if (!w || (w.maybe && !unsure.includes(w))) continue
      if (w.maybe && same(w.maybe, d)) w.last = w.maybe
      else if (!same(w.last, d)) {
        lost++
        w.last = { planId: d.deployment.planId, x: d.deployment.x, y: d.deployment.y }
      }
      w.maybe = null
    }
    if (lost) problem(`${lost} placement(s) confirmé(s) puis perdu(s)`)
    return lost
  })().finally(() => (settling = null)))
}

// ---- Outages

const byName = () => (byName.map ??= new Map([...names].map(([id, n]) => [n, id])))
const idOf = (name) => byName().get(name)
/** Time until every page shows what is asked. */
async function shown(list, name, state, from, timeout = 60_000) {
  const id = idOf(name)
  const seen = new Map()
  while (seen.size < list.length) {
    for (const p of list) if (!seen.has(p) && p.status?.devices[id]?.state === state) seen.set(p, performance.now() - from)
    if (performance.now() - from > timeout) {
      problem(`${name} : « ${state} » vu par ${seen.size} pages sur ${list.length} après ${timeout / 1000} s`)
      return Infinity
    }
    await sleep(50)
  }
  return Math.max(...seen.values())
}
const allUp = (list) => () => list.every((p) => p.status && Object.values(p.status.devices).length === names.size && Object.values(p.status.devices).every((d) => d.state === 'up'))
async function until(what, done, timeout) {
  const start = performance.now()
  while (!done()) {
    if (performance.now() - start > timeout) {
      problem(`${what} : pas atteint en ${timeout / 1000} s`)
      return false
    }
    await sleep(50)
  }
  return true
}

/** What each device must be shown as when these are off: those behind them cannot be reached. */
function lostWith(off) {
  const links = sim('links').trim().split('\n').map((l) => l.split(/\s+→ /))
  const cut = new Set(off)
  for (let size = 0; size < cut.size; ) {
    size = cut.size
    for (const [d, up] of links) if (up?.split(', ').every((u) => cut.has(u))) cut.add(d)
  }
  return new Map([...cut].map((d) => [d, [off.includes(d) ? 'down' : 'unreachable']]))
}

function applicationPid() {
  const id = containerId()
  const pid = run('docker', 'inspect', '--format', '{{.State.Pid}}', id).trim()
  if (!/^futuroplan\0serve/.test(readFileSync(`/proc/${pid}/cmdline`, 'utf8')) || !readFileSync(`/proc/${pid}/cgroup`, 'utf8').includes(id)) throw new Error('not the application of the test')
  return pid
}
/** Kills the process as the kernel would: no chance to finish anything. */
function killApplication() {
  const pid = applicationPid()
  const docker = `${process.env.XDG_RUNTIME_DIR}/docker.pid`
  // Rootless Docker: its processes belong to other users than ours.
  if (existsSync(docker)) run('nsenter', '-U', '--preserve-credentials', '-t', readFileSync(docker, 'utf8').trim(), 'kill', '-9', pid)
  else run('kill', '-9', pid)
}
async function answering(from) {
  while (true) {
    try {
      if ((await fetch(`${base}/api/health`, { signal: AbortSignal.timeout(500) })).ok) return performance.now() - from
    } catch {
      // not yet
    }
    if (performance.now() - from > 90_000) throw new Error('the application does not come back')
    await sleep(25)
  }
}

// ---- The test

const admin = await signIn('admin')
const { devices, events } = (await request(admin, 'GET', '/state')).json()
const event = events.find((e) => e.active).id
names = new Map(devices.map((d) => [d.id, d.name]))
for (const d of devices) if (d.deployment?.planId) written.set(d.id, { last: { planId: d.deployment.planId, x: d.deployment.x, y: d.deployment.y }, maybe: null })
log(`${devices.length} équipements, ${written.size} placés, ${pages} pages`)

await createAccounts(admin)
const list = []
const opening = performance.now()
await phase('ouverture des pages ensemble', async () => {
  // Everybody signs in at the same time.
  const cookies = await Promise.all(Array.from({ length: pages }, (_, i) => signIn(`page${i}`)))
  for (const c of cookies) list.push(new Page(c))
  for (const p of list) p.open()
  await until('toutes les pages affichées', () => list.every((p) => p.state && p.status), 60_000)
  results.openedMs = Math.round(performance.now() - opening)
  await until('tout en ligne', allUp(list), 120_000)
})
judging = true
for (const p of list) void p.browse()
const ids = [...written.keys()]
const share = Math.ceil(ids.length / 3)
const pause = Number(process.env.LOAD_PAUSE ?? 3000)
for (let i = 0; i < 3; i++) void writer(admin, ids.slice(i * share, (i + 1) * share), event, pause)

await phase('consultation', () => sleep(calm * 1000))
await phase('montage : 3 personnes placent', async () => {
  writing = true
  writes = 0
  await sleep(calm * 1000)
  results.writes = writes
})

const delays = []
await phase('pannes pendant le montage', async () => {
  const tried = ['BORNE-007', 'TV-503', 'sw-4100x-poe-512', 'sw-5200tx-srv-452', 'BORNE-620']
  expected = lostWith(tried)
  await Promise.all(
    tried.map(async (name) => {
      await sleep(Math.random() * 10_000)
      const from = performance.now()
      sim('down', name)
      const down = await shown(list, name, 'down', from)
      const back = performance.now()
      sim('up', name)
      const up = await shown(list, name, 'up', back)
      delays.push({ name, down: Math.round(down / 100) / 10, up: Math.round(up / 100) / 10 })
      log(JSON.stringify(delays.at(-1)))
      if (down > limit) problem(`${name} : panne visible après ${down} ms`)
    }),
  )
  await until('retour à la normale', allUp(list), 60_000)
  expected = new Map()
})
results.delays = delays

// The worst burst: half of the network goes away and comes back.
await phase('perte de 16 distributions à la fois', async () => {
  const lost = Array.from({ length: 16 }, (_, i) => `sw-6400sr-distri-${String(i + 1).padStart(3, '0')}`)
  expected = lostWith(lost)
  const from = performance.now()
  sim('down', 'sw-6400sr-distri-0*')
  const right = (p) => [...expected].every(([name, [state]]) => p.status.devices[idOf(name)].state === state)
  await until('toutes les pages justes', () => list.every(right), 90_000)
  const { alerts } = list[0].status
  results.massDown = { seconds: Math.round((performance.now() - from) / 100) / 10, lost: expected.size, alerts: alerts.length, behind: alerts.reduce((n, a) => n + a.behind.length, 0) }
  if (alerts.length !== lost.length) problem(`${alerts.length} alertes pour ${lost.length} pannes`)
  const back = performance.now()
  sim('up', 'sw-6400sr-distri-0*')
  await until('tout revenu', allUp(list), 90_000)
  results.massDown.up = Math.round((performance.now() - back) / 100) / 10
  log(JSON.stringify(results.massDown))
  expected = new Map()
})

// ---- Brutal stops

const stops = []
async function afterStop(from, how) {
  const health = await answering(from)
  await until('tout revu en ligne sauf la panne', () => list.every((p) => p.online && p.statusAt > from && Object.values(p.status.devices).filter((d) => d.state === 'up').length === names.size - 1 && p.status.devices[idOf('BORNE-007')].state === 'down'), 90_000)
  const ready = performance.now() - from
  const since = list[0].status.devices[idOf('BORNE-007')].since
  const { recovery } = (await request(admin, 'GET', '/session')).json().notices
  if (recovery) problem(`base reprise sur une copie après « ${how} »`)
  stops.push({ how, answers: Math.round(health / 10) / 100, allKnown: Math.round(ready / 100) / 10, since })
  log(JSON.stringify(stops.at(-1)))
}
{
  log('--- coupures brutales')
  writing = true
  // An outage is going on: it must stay the same one.
  expected = new Map([['BORNE-007', ['down']]])
  sim('down', 'BORNE-007')
  await shown(list, 'BORNE-007', 'down', performance.now())
  await sleep(2000)
  const since = list[0].status.devices[idOf('BORNE-007')].since
  for (let i = 0; i < kills; i++) {
    // Docker waits longer and longer before starting again a container that
    // stops within 10 seconds.
    await sleep(7000 + Math.random() * 3000)
    const from = performance.now()
    killApplication()
    let how = 'processus tué'
    if (i % 4 === 3) {
      // Again while it starts, at any moment.
      while (true) {
        try {
          await sleep(20)
          applicationPid()
          await sleep(Math.random() * 600)
          killApplication()
          break
        } catch {
          // Docker has not started it again yet
        }
      }
      how = 'tué, puis tué encore au démarrage'
    }
    await afterStop(from, how)
  }
  for (let i = 0; i < 3; i++) {
    await sleep(1000)
    const from = performance.now()
    // The whole computer goes off, then starts again.
    compose('kill', '--signal', 'KILL', 'futuroplan', 'entrance')
    compose('up', '--detach')
    await afterStop(from, 'tous les conteneurs tués')
  }
  const kept = stops.every((s) => s.since.slice(0, 19) === since.slice(0, 19))
  if (!kept) problem('la panne en cours a changé de date')
  writing = false
  await sleep(3000)
  results.lost = await settle(admin)
  // One outage, not one per stop.
  const outages = (await request(admin, 'GET', '/outages')).json().filter((o) => o.name === 'BORNE-007' && Date.parse(o.start) >= Date.parse(since) - 1000)
  results.sameOutage = outages.length
  if (outages.length !== 1) problem(`${outages.length} pannes dans l’historique au lieu d’une`)
}
results.stops = stops
results.problems = problems
for (const p of list) p.closed = true
sim('reset')
if (report) writeFileSync(report, JSON.stringify(results, null, 2))
console.log(JSON.stringify(results, null, 2))
process.exit(problems.length ? 1 : 0)
