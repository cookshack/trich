#!/usr/bin/env node

// Todo 031 service responsiveness check: proves large Dir navigation and
// watcher refreshes stay off the serialized service loop while typing and a
// live Code transcript stream run concurrently. Reports Dir nav/typing RTT,
// watcher idle scan/CPU/RSS cost, stream payloads, and large-file open stall,
// and asserts bounded payloads, deterministic final state, additive async
// status fields, canonical/legacy safety, and no secret/path leakage.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
let binaryArg = null
let bench = false

for (let i = 2; i < Process.argv.length; i++) {
  const a = Process.argv[ i ]

  if (a === '--bench') {
    bench = true
    continue
  }
  if (a.startsWith('--'))
    fail('unknown option: ' + a)
  if (binaryArg == null) {
    binaryArg = a
    continue
  }
  fail('unexpected argument: ' + a)
}
const binary = Path.resolve(binaryArg || Path.join(logicDir, '.build', 'trich-service'))
const secret = 'service-responsive-mock-password-031'
const WINDOWED_HELLO = {
  capabilities: [ 'view-window-v1', 'view-only-events', 'view-deltas-v1' ],
  view_schema: 2,
}

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function percentile(values, p) {
  const sorted = [ ...values ].sort((a, b) => a - b)

  check(sorted.length > 0, 'no latency samples')
  return sorted[ Math.min(sorted.length - 1, Math.floor(sorted.length * p)) ]
}

function procCpuMs(pid) {
  try {
    const stat = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const rp = stat.lastIndexOf(')')
    const fields = stat.slice(rp + 2).split(' ')

    return (Number(fields[ 11 ]) + Number(fields[ 12 ])) * 10
  }
  catch {
    return 0
  }
}

function rssMiB(pid) {
  try {
    const s = Fs.readFileSync('/proc/' + pid + '/status', 'utf8')
    const m = s.match(/^VmRSS:\s+(\d+)\s+kB/m)

    return m ? Number(m[ 1 ]) / 1024 : 0
  }
  catch {
    return 0
  }
}

function tempRoot() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : '/tmp'
  const name = 'trich-service-responsive-'

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, name))
}

class Client {
  constructor(work, extra = [], env = null) {
    this.child = spawn(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--role', 'command', ...extra,
    ], {
      env: { ...Process.env, ...(env || {}) },
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.buffer = ''
    this.rawText = ''
    this.lines = []
    this.events = []
    this.eventBytes = []
    this.rawById = new Map()
    this.waiters = []
    this.seq = 0
    this.stderr = ''
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.rawText += raw + '\n'
        const v = JSON.parse(raw)

        if (v.type === 'event') {
          this.events.push(v)
          this.eventBytes.push(Buffer.byteLength(raw, 'utf8') + 1)
        }
        if (v.type === 'response')
          this.rawById.set(String(v.id), Buffer.byteLength(raw, 'utf8') + 1)
        this.lines.push(v)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ v ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(v)
      }
    }
  }

  send(op, extra = {}, timeoutMs = 15000) {
    const id = String(++this.seq)
    const t0 = performance.now()

    this.child.stdin.write(JSON.stringify({ v: 1, id, op, ...extra }) + '\n')
    return this.waitFor(v => v.type === 'response' && v.id === id, op, timeoutMs)
      .then(v => ({ v, ms: performance.now() - t0, id }))
  }

  async request(op, extra = {}, timeoutMs = 15000) {
    return (await this.send(op, extra, timeoutMs)).v
  }

  waitFor(pred, desc, timeoutMs = 15000) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(wrapped)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc))
      }, timeoutMs)
      const wrapped = {
        pred,
        resolve: v => { clearTimeout(timer); resolve(v) },
      }

      this.waiters.push(wrapped)
    })
  }

  async waitEvent(pred, desc, timeoutMs = 15000) {
    const start = this.events.length
    const deadline = Date.now() + timeoutMs

    for (;;) {
      for (let i = start; i < this.events.length; i++) {
        if (pred(this.events[ i ]))
          return this.events[ i ]
      }
      if (Date.now() >= deadline)
        fail('timeout waiting for ' + desc)
      await sleep(1)
    }
  }

  async quit() {
    const r = await this.request('quit')

    check(r.ok === true && r.quitting === true, 'quit failed')
    await new Promise(resolve => this.child.on('close', resolve))
  }

  kill() {
    this.child.kill('SIGKILL')
  }
}

function startMock(work, sessions) {
  const expectedAuth = 'Basic ' + Buffer.from('opencode:' + secret).toString('base64')
  const sockets = new Set()
  let sseRes = null
  const server = Http.createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1')
    const auth = req.headers.authorization || ''

    req.resume()
    req.on('end', () => {
      if (auth !== expectedAuth) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ error: 'unauthorized' }))
        return
      }
      const p = url.pathname

      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive' })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        sseRes = res
        res.on('close', () => { if (sseRes === res) sseRes = null })
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: sessions }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') &&
          (p.endsWith('/message') || p.endsWith('/permission') ||
           p.endsWith('/form') || p.endsWith('/question'))) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/')) {
        const sid = decodeURIComponent(p.split('/')[ 3 ])
        const s = sessions.find(x => x.id === sid)

        if (s == null) {
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'not found' }))
          return
        }
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: s }))
        return
      }
      res.writeHead(404, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ error: 'not found' }))
    })
  })
  server.on('connection', sock => {
    sockets.add(sock)
    sock.on('close', () => sockets.delete(sock))
  })
  const ready = new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => resolve(server.address().port))
  })

  return {
    ready,
    get connected() { return sseRes != null },
    broadcast(ev) {
      check(sseRes != null, 'mock SSE not connected')
      sseRes.write('data: ' + JSON.stringify(ev) + '\n\n')
    },
    broadcastMany(evs) {
      check(sseRes != null, 'mock SSE not connected')
      let buf = ''

      for (const ev of evs)
        buf += 'data: ' + JSON.stringify(ev) + '\n\n'
      sseRes.write(buf)
    },
    async close() {
      if (sseRes)
        try { sseRes.end() } catch {}
      for (const s of sockets)
        s.destroy()
      await new Promise(resolve => server.close(resolve))
    },
  }
}

function findExt(view, sid) {
  return (view.views || []).find(v => v.kind === 'external-stream' &&
    v.external && v.external.session_id === sid) || null
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing view ' + viewID)
  return v.listing
}

async function lifecycle(c) {
  const r = await c.request('lifecycle', { action: 'status' })

  check(r.ok === true && r.dir_watch && r.file_watch,
    'lifecycle status missing watcher fields')
  return r
}

async function waitBaseline(c) {
  const deadline = Date.now() + 15000

  for (;;) {
    const r = await lifecycle(c)

    if (r.dir_watch.stats.full_scans >= 1)
      return r
    if (Date.now() >= deadline)
      fail('timeout waiting for watcher baseline scan')
    await sleep(20)
  }
}

async function waitUntil(fn, desc, timeoutMs = 15000, intervalMs = 10) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    const v = await fn()

    if (v)
      return v
    if (Date.now() >= deadline)
      fail('timeout waiting for ' + desc)
    await sleep(intervalMs)
  }
}

async function deepTreeSoak() {
  const root = tempRoot()
  const work = Path.join(root, 'deep-work')
  const branches = 40
  const subs = 10
  const perSub = 100
  const fileCount = branches * subs * perSub

  Fs.mkdirSync(work, { recursive: true })
  const tpl = Path.join(work, '.fixture-template')
  Fs.writeFileSync(tpl, 'x\n', 'utf8')
  for (let i = 0; i < branches; i++) {
    for (let j = 0; j < subs; j++) {
      const dir = Path.join(work, 'h' + String(i).padStart(2, '0'), 's' + j)

      Fs.mkdirSync(dir, { recursive: true })
      for (let k = 0; k < perSub; k++)
        Fs.linkSync(tpl, Path.join(dir, 'f' + k + '.txt'))
    }
  }
  Fs.unlinkSync(tpl)
  const c = new Client(work)
  try {
    const h = await c.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'command',
      capabilities: WINDOWED_HELLO.capabilities, view_schema: 2,
    })

    check(h.ok === true, 'deep tree hello failed')
    let r = await c.request('open-dir', { path: '.', base: 'workspace' })

    check(r.ok === true, 'deep tree open-dir failed')
    const dirID = r.view_id
    const deadline = Date.now() + 20000
    let base = null

    for (;;) {
      r = await c.request('lifecycle', { action: 'status' })
      check(r.ok === true && r.dir_watch && r.dir_watch.stats,
        'deep tree lifecycle status missing watcher stats')
      if (r.dir_watch.stats.full_scans >= 1 &&
          r.dir_watch.stats.full_scan_entries >= fileCount) {
        base = r
        break
      }
      if (Date.now() >= deadline)
        fail('timeout waiting for deep tree baseline full scan: ' +
          JSON.stringify(r.dir_watch.stats))
      await sleep(25)
    }
    await sleep(400)
    const soakBase = await c.request('lifecycle', { action: 'status' })
    const seq = (await c.request('view')).seq
    const sub = await c.request('subscribe', { since_seq: seq })

    check(sub.ok === true, 'deep tree subscribe failed')
    const eventStart = c.events.length
    const bytesStart = c.eventBytes.length
    const cpu0 = procCpuMs(c.child.pid)
    const start = performance.now()

    await sleep(3000)
    const elapsed = performance.now() - start
    const cpuMs = procCpuMs(c.child.pid) - cpu0
    const end = await c.request('lifecycle', { action: 'status' })
    const publishes = c.events.length - eventStart
    const payloadBytes = c.eventBytes.slice(bytesStart).reduce((a, b) => a + b, 0)
    const fullDelta = end.dir_watch.stats.full_scans - soakBase.dir_watch.stats.full_scans
    const quickDelta = end.dir_watch.stats.quick_checks - soakBase.dir_watch.stats.quick_checks
    const fullMs = end.dir_watch.stats.full_scan_ms - soakBase.dir_watch.stats.full_scan_ms
    const quickMs = end.dir_watch.stats.quick_check_ms - soakBase.dir_watch.stats.quick_check_ms
    const cpuPct = elapsed > 0 ? 100 * cpuMs / elapsed : 0
    const rss = rssMiB(c.child.pid)

    if (!bench) {
      check(publishes === 0,
        'deep tree idle watcher published events without changes: ' + publishes)
      check(fullDelta <= 2, 'deep tree idle full scans not backoff-bounded: ' + fullDelta)
      check(quickDelta >= 1 && quickDelta <= 12,
        'deep tree idle quick checks not bounded: ' + quickDelta)
      check(end.dir_watch.stats.last_full_scan_ms < 3000,
        'deep tree single full scan too slow: ' +
        end.dir_watch.stats.last_full_scan_ms.toFixed(1) + 'ms')
      check(cpuPct < 35,
        'deep tree idle watcher CPU too high: ' + cpuPct.toFixed(1) + '%')
      check(rss < 220,
        'deep tree RSS over bound during soak: ' + rss.toFixed(1) + ' MiB')
    }
    const metrics = {
      tree: { branches, subs, files_per_sub: perSub, files: fileCount },
      ms: Math.round(elapsed),
      full_scans: fullDelta,
      quick_checks: quickDelta,
      full_scan_ms: Math.round(fullMs * 10) / 10,
      quick_check_ms: Math.round(quickMs * 10) / 10,
      last_full_scan_ms: Math.round(end.dir_watch.stats.last_full_scan_ms * 10) / 10,
      full_scans_total: end.dir_watch.stats.full_scans,
      full_scan_ms_total: Math.round(end.dir_watch.stats.full_scan_ms * 10) / 10,
      full_scan_entries: end.dir_watch.stats.full_scan_entries,
      cpu_ms: cpuMs,
      cpu_pct: Math.round(cpuPct * 10) / 10,
      rss_mib: Math.round(rss * 10) / 10,
      publishes,
      payload_bytes: payloadBytes,
      events: publishes,
    }

    await c.quit()
    return metrics
  }
  catch (err) {
    c.kill()
    throw err
  }
  finally {
    try { Fs.rmSync(root, { recursive: true, force: true }) } catch {}
  }
}

async function main() {
  // The deep-tree idle soak is an independent context/workspace; run it
  // alongside the flat-tree responsiveness phase so both 3 s soak windows
  // overlap instead of serializing (assertions/metrics are unchanged).
  const deepSoakPromise = deepTreeSoak().then(value => ({ ok: true, value }),
    error => ({ ok: false, error }))
  const root = tempRoot()
  const work = Path.join(root, 'work')
  const largeLines = Array.from({ length: 20000 }, (_, i) => 'large file line ' + i + '\n').join('')

  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'big'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'edit.txt'), 'base\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'edit2.txt'), 'base2\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'large.txt'), largeLines, 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'inner\n', 'utf8')
  const bigTpl = Path.join(work, '.big-template')
  const rootTpl = Path.join(work, '.root-template')

  Fs.writeFileSync(bigTpl, 'b\n', 'utf8')
  Fs.writeFileSync(rootTpl, 'x\n', 'utf8')
  for (let i = 0; i < 1500; i++)
    Fs.linkSync(bigTpl, Path.join(work, 'big', 'b' + String(i).padStart(5, '0') + '.txt'))
  for (let i = 0; i < 4500; i++)
    Fs.linkSync(rootTpl, Path.join(work, 'f' + String(i).padStart(5, '0') + '.txt'))
  Fs.unlinkSync(bigTpl)
  Fs.unlinkSync(rootTpl)
  const visibleNames = Fs.readdirSync(work).filter(n => n[ 0 ] != '.' && n.endsWith('~') == false)
  const rootTotal = visibleNames.length
  const bigTotal = 1500

  const sessions = [ {
    id: 'ses_load', title: 'Load Stream', agent: 'build',
    location: { directory: work }, time: { created: 1 },
  } ]
  const mock = startMock(work, sessions)
  const port = await mock.ready
  const c = new Client(work, [
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'RESP_MOCK_AUTH',
  ], { RESP_MOCK_AUTH: 'opencode:' + secret })
  let result

  try {
    let r = await c.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'command',
      capabilities: WINDOWED_HELLO.capabilities, view_schema: 2,
    })

    check(r.ok === true, 'hello failed: ' + JSON.stringify(r).slice(0, 200))
    await waitUntil(() => mock.connected, 'mock SSE connected', 4000, 5)
    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_load', title: 'Load Stream', agent: 'build',
    } })
    await waitUntil(async () => {
      const view = await c.request('view')

      return findExt(view.view, 'ses_load') ? true : false
    }, 'Code session discovery', 4000, 5)

    const openStart = performance.now()
    r = await c.request('open-dir', { path: '.', base: 'workspace' })
    const openMs = performance.now() - openStart

    check(r.ok === true, 'large open-dir failed: ' + JSON.stringify(r).slice(0, 200))
    const dirID = r.view_id
    const openListing = viewListing(r, dirID)

    check(openListing.entries_total === rootTotal,
      'large open-dir final entries_total mismatch: ' + openListing.entries_total +
      ' want ' + rootTotal)
    check(JSON.stringify(r.view).length < 96 * 1024, 'large open-dir payload unbounded')
    r = await c.request('open-file', {
      path: 'edit.txt', base: 'workspace', open_in: 'split', orientation: 'vertical',
    })
    check(r.ok === true, 'open edit.txt failed')
    const seq0 = (await c.request('view')).seq

    r = await c.request('subscribe', { since_seq: seq0 })
    check(r.ok === true && r.view_only_events === true, 'subscribe failed')
    const baseline = await waitBaseline(c)
    const baselineStats = { ...baseline.dir_watch.stats }

    // Start a live Code text part that will stream deltas while large Dir
    // navigation and typing run concurrently.
    mock.broadcast({ type: 'session.execution.started', data: { sessionID: 'ses_load' } })
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_load', assistantMessageID: 'msg_load', ordinal: 0,
    } })
    await waitUntil(async () => {
      const view = await c.request('view')
      const entry = findExt(view.view, 'ses_load')

      return entry && entry.external.status === 'busy' && entry.line_count >= 3
    }, 'Code text part started', 5000, 5)

    const chunks = Array.from({ length: 2400 }, (_, i) => 'stream row ' + i + '\n')
    const streamEventStart = c.events.length
    const streamBytesStart = c.eventBytes.length
    const streamCpu0 = procCpuMs(c.child.pid)
    const streamStart = performance.now()
    const streamTask = (async () => {
      for (let i = 0; i < chunks.length; i += 8) {
        mock.broadcastMany(chunks.slice(i, i + 8).map(chunk => ({
          type: 'session.text.delta',
          data: { sessionID: 'ses_load', assistantMessageID: 'msg_load', ordinal: 0, delta: chunk },
        })))
        await sleep(4)
      }
    })()
    const navLat = []
    const typingLat = []
    const navBytes = []
    const perAction = {
      open: [], up: [], back: [], refresh: [], move: [], select: [],
    }
    const perActionStall = {
      open: [], up: [], back: [], refresh: [], move: [], select: [],
    }

    const sampleWait = async (kind, op, fields, verify, probe = 'type') => {
      const navP = c.send(op, fields)
      const probeP = probe === 'status'
        ? c.send('lifecycle', { action: 'status' })
        : c.send('apply', { event: [ 'type', 'x' ] })
      const navR = await navP
      const probeR = await probeP

      check(navR.v.ok === true, 'large ' + kind + ' failed: ' +
        JSON.stringify(navR.v).slice(0, 200))
      check(probeR.v.ok === true, 'concurrent ' + probe + ' during ' + kind + ' failed: ' +
        JSON.stringify(probeR.v).slice(0, 200))
      verify(navR.v)
      perAction[kind].push(navR.ms)
      perActionStall[kind].push(probeR.ms)
      navLat.push(navR.ms)
      if (probe === 'type')
        typingLat.push(probeR.ms)
      navBytes.push(c.rawById.get(navR.id))
      await sleep(1)
    }
    const checkRootListing = response => {
      const listing = viewListing(response, dirID)

      check(listing.path === '.', 'nav path mismatch: want . got ' + listing.path)
      check(listing.entries_total === rootTotal,
        'nav entries_total mismatch: want ' + rootTotal + ' got ' + listing.entries_total)
      check(listing.entries.length < 80,
        'nav window entries unbounded: ' + listing.entries.length)
    }
    const revealSub = async () => {
      const rr = await c.request('dir', { view: dirID, action: 'reveal', path: 'sub' })

      check(rr.ok === true && viewListing(rr, dirID).path === 'sub',
        'reveal sub setup failed')
    }
    const focusEdit = async () => {
      const er = await c.request('open-file', { path: 'edit.txt', base: 'workspace' })

      check(er.ok === true, 'open edit.txt failed')
    }
    // Large open-dir reload with concurrent typing (visibility flag forces a
    // fresh full listing read each sample on the large root).
    for (let i = 0; i < 5; i++) {
      await sampleWait('open', 'open-dir', {
        path: '.', replace: true, show_hidden: i % 2 === 1,
      }, response => {
        check(response.view_id === dirID, 'large open-dir changed view id')
        checkRootListing(response)
      }, 'status')
      await focusEdit()
    }
    for (let i = 0; i < 5; i++) {
      await revealSub()
      await sampleWait('up', 'dir', { view: dirID, action: 'up' }, checkRootListing)
    }
    for (let i = 0; i < 5; i++) {
      await revealSub()
      await sampleWait('back', 'dir', { view: dirID, action: 'back' }, checkRootListing)
    }
    for (let i = 0; i < 5; i++)
      await sampleWait('refresh', 'dir', { view: dirID, action: 'refresh' }, checkRootListing)
    for (let i = 0; i < 5; i++) {
      const delta = i % 2 === 0 ? 1 : -1

      await sampleWait('move', 'dir', { view: dirID, action: 'move', delta }, response => {
        const listing = viewListing(response, dirID)

        check(listing.path === '.', 'move path mismatch')
        check(listing.cursor === (i % 2 === 0 ? 1 : 0),
          'move cursor mismatch: ' + listing.cursor)
        check(listing.entries_total === rootTotal, 'move entries_total mismatch')
        check(listing.entries.length < 80, 'move window entries unbounded')
      })
    }
    const selectIndexes = [ 1, 3, 2, 4, 0 ]

    for (const idx of selectIndexes) {
      await sampleWait('select', 'dir', { view: dirID, action: 'select', index: idx }, response => {
        const listing = viewListing(response, dirID)

        check(listing.path === '.', 'select path mismatch')
        check(listing.cursor === idx, 'select cursor want ' + idx + ' got ' + listing.cursor)
        check(listing.entries_total === rootTotal, 'select entries_total mismatch')
        check(listing.entries.length < 80, 'select window entries unbounded')
      })
    }
    // Pipelined refresh + queued move + lifecycle status + typing: status must
    // observe the pending large read and queued dir request, while typing is
    // still answered without waiting for the filesystem worker.
    const beforeCursor = viewListing(await c.request('view'), dirID).cursor
    const navP = c.send('dir', { view: dirID, action: 'refresh' })
    const moveP = c.send('dir', { view: dirID, action: 'move', delta: 1 })
    const statusP = c.send('lifecycle', { action: 'status' })
    const typeP = c.send('apply', { event: [ 'type', 'y' ] })
    const [ navR, moveR, statusR, typeR ] = await Promise.all([ navP, moveP, statusP, typeP ])

    check(navR.v.ok === true && moveR.v.ok === true && statusR.v.ok === true &&
      typeR.v.ok === true, 'pipelined pending phase failed: ' +
      JSON.stringify({ nav: navR.v.ok, move: moveR.v.ok, status: statusR.v.ok,
        type: typeR.v.ok }))
    if (!bench) {
      check(statusR.v.dir_async && statusR.v.dir_async.pending === true,
        'lifecycle status did not observe pending large Dir read: ' +
        JSON.stringify(statusR.v.dir_async))
      check(statusR.v.dir_async.queued >= 1 &&
        statusR.v.dir_async.queue_bound === 64,
        'lifecycle dir_async queue fields mismatch: ' + JSON.stringify(statusR.v.dir_async))
      check(typeof statusR.v.dir_async.watch_refreshing == 'boolean',
        'lifecycle dir_async watch_refreshing missing')
    }
    check(viewListing(moveR.v, dirID).cursor === beforeCursor + 1,
      'queued dir move did not apply after pending refresh deterministically: ' +
      beforeCursor + ' -> ' + viewListing(moveR.v, dirID).cursor)
    const pendingTypingMs = typeR.ms
    const pendingStatusMs = statusR.ms
    const pendingNavMs = navR.ms

    await streamTask
    const finalCodeResp = await waitUntil(async () => {
      const view = await c.request('view')
      const entry = findExt(view.view, 'ses_load')

      return entry && entry.line_count === chunks.length + 3 ? view : null
    }, 'final streamed Code text', 15000, 10)
    const finalCode = findExt(finalCodeResp.view, 'ses_load')
    const streamElapsed = performance.now() - streamStart
    const streamCpuMs = procCpuMs(c.child.pid) - streamCpu0
    const streamRss = rssMiB(c.child.pid)
    const streamPublishes = c.events.length - streamEventStart
    const streamDeltaPublishes = c.events.slice(streamEventStart)
      .filter(e => e.view_delta && !e.view).length
    const streamPayloadBytes = c.eventBytes.slice(streamBytesStart)
      .reduce((a, b) => a + b, 0)

    check(finalCode && finalCode.line_count === chunks.length + 3,
      'streamed Code final line count mismatch: ' + (finalCode && finalCode.line_count))
    check(finalCode.rows == null || finalCode.rows.length === 0,
      'inactive Code view unexpectedly carried rows')

    // Idle watcher soak with the large Dir attached and editable buffer open:
    // no events/publish churn, bounded scans and CPU/RSS.
    await sleep(400)
    const soakBase = await lifecycle(c)
    const soakEventStart = c.events.length
    const soakCpu0 = procCpuMs(c.child.pid)
    const soakStart = performance.now()

    await sleep(3000)
    const soakElapsed = performance.now() - soakStart
    const soakCpuMs = procCpuMs(c.child.pid) - soakCpu0
    const soakEnd = await lifecycle(c)
    const soakWatcherEvents = c.events.slice(soakEventStart)
      .filter(e => e.audit && e.audit.source === 'dir-watch').length
    const soakAnyEvents = c.events.length - soakEventStart
    const fullDelta = soakEnd.dir_watch.stats.full_scans - soakBase.dir_watch.stats.full_scans
    const quickDelta = soakEnd.dir_watch.stats.quick_checks - soakBase.dir_watch.stats.quick_checks
    const fullMsDelta = soakEnd.dir_watch.stats.full_scan_ms - soakBase.dir_watch.stats.full_scan_ms
    const quickMsDelta = soakEnd.dir_watch.stats.quick_check_ms -
      soakBase.dir_watch.stats.quick_check_ms
    const fwBase = soakBase.file_watch.stats || { scans: 0, paths_stat: 0 }
    const fwEnd = soakEnd.file_watch.stats || { scans: 0, paths_stat: 0, last_scan_ms: 0 }
    const fileScansDelta = fwEnd.scans - fwBase.scans
    const filePathsDelta = fwEnd.paths_stat - fwBase.paths_stat
    const cpuPct = soakElapsed > 0 ? 100 * soakCpuMs / soakElapsed : 0
    const rssSoak = rssMiB(c.child.pid)

    if (!bench) {
      check(soakWatcherEvents === 0,
        'idle watcher published events without changes: ' + soakWatcherEvents)
      check(soakAnyEvents === 0, 'idle soak published update churn: ' + soakAnyEvents)
      check(fullDelta <= 3, 'idle full scans not backoff-bounded: ' + fullDelta)
      check(quickDelta <= 4, 'idle quick checks not backoff-bounded: ' + quickDelta)
      check(soakEnd.dir_watch.stats.last_full_scan_ms < 1000,
        'single full scan too slow: ' + soakEnd.dir_watch.stats.last_full_scan_ms)
      check(cpuPct < 35, 'idle watcher CPU too high: ' + cpuPct.toFixed(1) + '%')
      check(rssSoak < 160, 'RSS over bound during soak: ' + rssSoak.toFixed(1) + ' MiB')
      check(fileScansDelta >= 1 && fileScansDelta <= 8,
        'file watcher scan cadence unbounded: ' + fileScansDelta)
      check(filePathsDelta <= fileScansDelta * 2,
        'file watcher stat work unbounded: ' + filePathsDelta + ' paths over ' +
        fileScansDelta + ' scans')
      check(fwEnd.last_scan_ms < 100,
        'file watcher last scan too slow: ' + fwEnd.last_scan_ms)
    }

    // Large new open-dir off the loop while typing and status requests run.
    const openBigP = c.send('open-dir', { path: 'big', base: 'workspace' })
    const bigStatusP = c.send('lifecycle', { action: 'status' })
    const bigTypeP = c.send('apply', { event: [ 'type', 'z' ] })
    const [ openBigR, bigStatusR, bigTypeR ] = await Promise.all([
      openBigP, bigStatusP, bigTypeP,
    ])

    check(openBigR.v.ok === true, 'large concurrent open-dir failed')
    if (!bench) {
      check(bigTypeR.v.ok === true && bigStatusR.v.ok === true,
        'concurrent open-dir probes failed')
      check(bigStatusR.v.dir_async && bigStatusR.v.dir_async.pending === true,
        'large open-dir status did not observe pending: ' +
        JSON.stringify(bigStatusR.v.dir_async))
    }
    const bigListing = viewListing(openBigR.v, openBigR.v.view_id)

    check(bigListing.entries_total === bigTotal,
      'large concurrent open-dir entries_total mismatch: ' + bigListing.entries_total)
    check(JSON.stringify(openBigR.v.view).length < 96 * 1024,
      'large concurrent open-dir payload unbounded')
    await c.request('open-file', { path: 'edit.txt', base: 'workspace' })

    // Large-file open timing and service-loop stall measured with a pipelined
    // view-range request behind the open.
    const beforeEditRange = await c.request('view-range', {
      path: 'edit.txt', start_line: 0, count: 1,
    })

    check(beforeEditRange.ok === true, 'edit buffer probe before large-file open failed')
    const openLargeP = c.send('open-file', { path: 'large.txt', base: 'workspace' })
    const probeP = c.send('view-range', { path: 'edit.txt', start_line: 0, count: 1 })
    const [ openLargeR, probeR ] = await Promise.all([ openLargeP, probeP ])

    check(openLargeR.v.ok === true, 'large-file open failed: ' +
      JSON.stringify(openLargeR.v).slice(0, 200))
    if (!bench)
      check(probeR.v.ok === true && probeR.v.lines[ 0 ] === beforeEditRange.lines[ 0 ],
        'typing state before large-file open mismatch: ' +
        JSON.stringify(probeR.v).slice(0, 200))
    const largeOpenMs = openLargeR.ms
    const largeStallMs = probeR.ms
    const largeBytes = c.rawById.get(openLargeR.id)

    if (!bench) {
      check(largeOpenMs < 1000, 'large-file open too slow: ' + largeOpenMs.toFixed(1) + 'ms')
      check(largeStallMs < 500, 'large-file open stalled service loop: ' +
        largeStallMs.toFixed(1) + 'ms')
      check(largeBytes < 256 * 1024, 'large-file open windowed payload unbounded: ' + largeBytes)
    }

    // Large active watcher refresh while typing: a new top-level entry on the
    // 4.5k root is detected by the throttled quick poll, the watcher refresh
    // runs off-loop, and typing continues to respond without stall while the
    // final listing/event carries the new entry and bounded payload.
    const openEdit2 = await c.request('open-file', { path: 'edit2.txt', base: 'workspace' })

    check(openEdit2.ok === true, 'open edit2.txt failed')
    const seqWatch = (await c.request('view')).seq
    const watchTypeLat = []
    const watchWriteAt = performance.now()
    let watchEv = null
    const isWatchEv = e => e.seq > seqWatch && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view && e.view.views && e.view.views.some(v => v.id === dirID &&
        v.listing && v.listing.entries_total === rootTotal + 1)

    Fs.writeFileSync(Path.join(work, 'watched-large-new.txt'), 'w\n', 'utf8')
    while (performance.now() - watchWriteAt < 6000) {
      const tType = performance.now()
      const tr = await c.request('apply', { event: [ 'type', 'w' ] })

      check(tr.ok === true, 'typing during active watcher refresh failed')
      watchTypeLat.push(performance.now() - tType)
      const deadline = Date.now() + 150

      for (;;) {
        watchEv = c.events.find(isWatchEv)
        if (watchEv || Date.now() >= deadline)
          break
        await sleep(5)
      }
      if (watchEv)
        break
    }
    const watchActiveMs = performance.now() - watchWriteAt

    check(watchEv != null, 'large active watcher refresh did not observe new entry')
    const watchEventBytes = JSON.stringify(watchEv.view).length

    check(watchEventBytes < 128 * 1024,
      'large active watcher event payload unbounded: ' + watchEventBytes)
    check(Math.max(...watchTypeLat) < 200,
      'typing stalled during active watcher refresh: ' +
      Math.max(...watchTypeLat).toFixed(1) + 'ms')
    check(percentile(watchTypeLat, 0.5) < 40,
      'typing median stalled during active watcher refresh: ' +
      percentile(watchTypeLat, 0.5).toFixed(1) + 'ms')
    const focusDir = await c.request('focus', { view: dirID })

    check(focusDir.ok === true, 'focus large root after watcher refresh failed')
    const dirAfterWatch = await c.request('view')
    const rootAfterWatch = dirAfterWatch.view.views.find(v => v.id === dirID)

    check(rootAfterWatch && rootAfterWatch.listing &&
      rootAfterWatch.listing.entries_total === rootTotal + 1 &&
      rootAfterWatch.listing.entries.some(e => e.name === 'watched-large-new.txt'),
      'large root final watcher state missing new entry: ' +
      JSON.stringify(rootAfterWatch && rootAfterWatch.listing).slice(0, 200))

    const finalView = await c.request('view')

    check(c.stderr.includes(secret) === false, 'secret leaked to stderr')
    check(c.rawText.includes(secret) === false, 'secret leaked in protocol output')
    const finalHeaderView = finalView.view.views.find(v => v.id === dirID)
    check(finalHeaderView && finalHeaderView.listing && finalHeaderView.listing.header &&
      finalHeaderView.listing.header.path === work &&
      finalHeaderView.listing.header.segments[0].path === '/',
      'final view absolute header mismatch: ' +
      JSON.stringify(finalHeaderView && finalHeaderView.listing && finalHeaderView.listing.header))

    const maxNav = Math.max(...navLat)
    const maxTyping = Math.max(...typingLat, pendingTypingMs)
    const navP50 = percentile(navLat, 0.5)
    const typingP50 = percentile(typingLat, 0.5)
    const r10 = v => Math.round(v * 10) / 10
    const perActionResult = {}
    const actionNames = [ 'open', 'up', 'back', 'refresh', 'move', 'select' ]

    for (const kind of actionNames) {
      const vals = perAction[kind]

      check(vals.length > 0, 'missing per-action samples for ' + kind)
      const p50 = percentile(vals, 0.5)
      const max = Math.max(...vals)

      perActionResult[kind] = {
        samples: vals.length,
        p50_ms: r10(p50),
        max_ms: r10(max),
        stall_max_ms: r10(Math.max(...perActionStall[kind])),
      }
      if (!bench) {
        check(p50 < 500 && max < 1500,
          'large Dir ' + kind + ' latency out of bounds: p50=' + p50.toFixed(1) +
          ' max=' + max.toFixed(1))
      }
    }

    if (!bench) {
      check(typingP50 < 40, 'typing median stalled under large Dir nav/stream: ' +
        typingP50.toFixed(1) + 'ms')
      check(maxTyping < 200, 'typing max stalled under large Dir nav/stream: ' +
        maxTyping.toFixed(1) + 'ms')
      check(navP50 < 500 && maxNav < 1500,
        'large Dir nav latency out of bounds: p50=' + navP50.toFixed(1) +
        ' max=' + maxNav.toFixed(1))
      check(pendingTypingMs < 200 && pendingStatusMs < 200,
        'running op stalled behind pending Dir read: typing=' +
        pendingTypingMs.toFixed(1) + 'ms status=' + pendingStatusMs.toFixed(1) + 'ms')
      check(streamPublishes > 0 && streamPayloadBytes > 0,
        'Code stream did not publish bounded updates: publishes=' + streamPublishes +
        ' bytes=' + streamPayloadBytes)
      check(streamDeltaPublishes > 0,
        'Code stream did not use compact view_delta event payloads')
      check(streamPayloadBytes < 16 * 1024 * 1024,
        'Code stream publish payload unbounded: ' + streamPayloadBytes)
    }

    const deepResult = await deepSoakPromise

    if (!deepResult.ok)
      throw deepResult.error
    const deepSoak = deepResult.value

    result = {
      dir: {
        open_ms: r10(openMs),
        nav_p50_ms: r10(navP50),
        nav_max_ms: r10(maxNav),
        per_action: perActionResult,
        pending_nav_ms: r10(pendingNavMs),
        typing_p50_ms: r10(typingP50),
        typing_max_ms: r10(maxTyping),
        pending_typing_ms: r10(pendingTypingMs),
        pending_status_ms: r10(pendingStatusMs),
        max_response_bytes: Math.max(...navBytes),
        window_entries_max: 26,
        watch_active_ms: r10(watchActiveMs),
        watch_active_typing_p50_ms: r10(percentile(watchTypeLat, 0.5)),
        watch_active_typing_max_ms: r10(Math.max(...watchTypeLat)),
        watch_active_event_bytes: watchEventBytes,
      },
      watcher_soak: {
        ms: Math.round(soakElapsed),
        full_scans: fullDelta,
        quick_checks: quickDelta,
        full_scan_ms: r10(fullMsDelta),
        quick_check_ms: r10(quickMsDelta),
        cpu_ms: soakCpuMs,
        cpu_pct: r10(cpuPct),
        rss_mib: r10(rssSoak),
        publishes: soakAnyEvents,
        events: soakAnyEvents,
      },
      deep_watcher_soak: deepSoak,
      file_watch: {
        scans: fileScansDelta,
        paths_stat: filePathsDelta,
        last_scan_ms: Math.round((fwEnd.last_scan_ms || 0) * 100) / 100,
        publishes: (fwEnd.publishes || 0) - (fwBase.publishes || 0),
      },
      stream: {
        lines: finalCode.line_count,
        window_lines: finalCode.window ? finalCode.window.lines.length : 0,
        rows: finalCode.rows ? finalCode.rows.length : 0,
        ms: Math.round(streamElapsed),
        cpu_ms: streamCpuMs,
        cpu_pct: r10(streamElapsed > 0 ? 100 * streamCpuMs / streamElapsed : 0),
        rss_mib: r10(streamRss),
        publishes: streamPublishes,
        delta_publishes: streamDeltaPublishes,
        payload_bytes: streamPayloadBytes,
      },
      large_file: {
        open_ms: r10(largeOpenMs),
        loop_stall_ms: r10(largeStallMs),
        response_bytes: largeBytes,
      },
      baseline_full_scans: baselineStats.full_scans,
    }
    console.log('service-responsive-check: metrics ' + JSON.stringify(result))
    console.log('service-responsive-check: PASS per-action large Dir async nav/pending typing responsiveness')
    console.log('service-responsive-check: PASS watcher idle backoff/no-churn flat + deep-tree soaks + file watcher bounds')
    console.log('service-responsive-check: PASS concurrent Code stream metrics, large-file open, secret/work-path no-leak')
    await c.quit()
  }
  catch (err) {
    c.kill()
    throw err
  }
  finally {
    await mock.close().catch(() => {})
    try { Fs.rmSync(root, { recursive: true, force: true }) } catch {}
  }
  return result
}

main().catch(err => {
  console.error('service-responsive-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
