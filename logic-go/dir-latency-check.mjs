#!/usr/bin/env node

// Dir listing responsiveness + navigation acceptance check: default sort is
// Electron-compatible time-desc (intermingled dirs/files, mtime desc, name
// tie-break),
// n/p-equivalent move deltas advance/clamp the selection, active pane scroll
// follows the selected row, open-dir/move/select stay fast on a large nested
// tree while the async watcher scans off the serialized service loop, and the
// watcher still detects nested subtree changes.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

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

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-latency-' + name + '-'))
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing view ' + viewID + ': ' +
    JSON.stringify(response).slice(0, 300))
  return v.listing
}

function rootPane(response) {
  const n = response.view.layout.root

  check(n && n.kind === 'pane', 'expected single pane: ' + JSON.stringify(n).slice(0, 200))
  return n
}

class Client {
  constructor(work, extra = []) {
    this.child = spawn(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--role', 'command', ...extra,
    ], { stdio: [ 'pipe', 'pipe', 'pipe' ] })
    this.lines = []
    this.events = []
    this.rawById = new Map()
    this.buffer = ''
    this.waiters = []
    this.seq = 1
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
        const v = JSON.parse(raw)

        if (v.type === 'event')
          this.events.push(v)
        if (v.type === 'response')
          this.rawById.set(String(v.id), Buffer.byteLength(raw, 'utf8') + 1)
        this.lines.push(v)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.stderr = ''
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

  waitFor(pred, desc, timeoutMs = 5000) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { pred, resolve }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc))
      }, timeoutMs)

      const wrapped = {
        pred,
        resolve: v => { clearTimeout(timer); resolve(v) },
      }

      w.timer = timer
      this.waiters.push(wrapped)
    })
  }

  async request(op, extra = {}, timeoutMs = 5000) {
    const id = String(++this.seq)

    this.child.stdin.write(JSON.stringify({ v: 1, id, op, ...extra }) + '\n')
    return this.waitFor(v => v.type === 'response' && v.id === id, op, timeoutMs)
  }

  rawBytesFor(id) {
    return this.rawById.get(String(id)) || 0
  }

  async waitEvent(pred, desc, timeoutMs = 5000) {
    const idx = this.events.findIndex(pred)

    if (idx >= 0)
      return this.events.splice(idx, 1)[ 0 ]
    return new Promise((resolve, reject) => {
      const start = this.events.length
      const deadline = Date.now() + timeoutMs
      const poll = () => {
        for (let i = start; i < this.events.length; i++)
          if (pred(this.events[ i ]))
            return resolve(this.events[ i ])
        if (Date.now() >= deadline)
          return reject(new Error('timeout waiting for ' + desc))
        setTimeout(poll, 10)
      }

      poll()
    })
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

async function hello(c, extra = {}) {
  const r = await c.request('hello', {
    protocol: 'trich-context', protocol_version: 1, role: 'command', ...extra,
  })

  check(r.ok === true, 'hello failed: ' + JSON.stringify(r).slice(0, 300))
}

function viewSurface(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v, 'missing view ' + viewID + ': ' + JSON.stringify(response).slice(0, 300))
  return v
}

const WINDOWED_HELLO = {
  capabilities: [ 'view-window-v1', 'view-only-events' ],
  view_schema: 2,
}

function procCpuMs(pid) {
  const stat = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
  const rp = stat.lastIndexOf(')')
  const fields = stat.slice(rp + 2).split(' ')

  // Linux clock ticks are 100 Hz in this environment.
  return (Number(fields[ 11 ]) + Number(fields[ 12 ])) * 10
}

function percentile(values, p) {
  const sorted = [ ...values ].sort((a, b) => a - b)

  check(sorted.length > 0, 'no latency samples')
  return sorted[ Math.min(sorted.length - 1, Math.floor(sorted.length * p)) ]
}

async function lifecycleStatus(c, label) {
  const r = await c.request('lifecycle', { action: 'status' })

  check(r.ok === true && r.dir_watch && r.dir_watch.stats,
    label + ': missing dir_watch stats: ' + JSON.stringify(r).slice(0, 300))
  return r.dir_watch
}

async function waitForBaselineScan(c, label, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    const status = await lifecycleStatus(c, label)

    if (status.stats.full_scans >= 1)
      return status
    if (Date.now() >= deadline)
      fail(label + ': timeout waiting for baseline full scan: ' +
        JSON.stringify(status.stats))
    await sleep(25)
  }
}

async function testSortMoveScroll(root) {
  const work = Path.join(root, 'nav-work')

  Fs.mkdirSync(work, { recursive: true })
  for (let i = 0; i < 60; i++) {
    const p = Path.join(work, 'f' + String(i).padStart(2, '0') + '.txt')

    Fs.writeFileSync(p, 'x\n', 'utf8')
    Fs.utimesSync(p, 1700000000 + i, 1700000000 + i)
  }
  Fs.mkdirSync(Path.join(work, 'zdir'))
  Fs.utimesSync(Path.join(work, 'zdir'), 1699999000, 1699999000)

  const c = new Client(work, [ '--dir-watch-interval', '0' ])

  try {
    await hello(c)
    let r = await c.request('open-dir', { path: '.' })

    check(r.ok === true, 'open-dir failed')
    const id = r.view_id
    let listing = viewListing(r, id)

    check(listing.sort === 'time-desc',
      'default sort want time-desc got ' + listing.sort)
    check(listing.entries[ 0 ].name === 'f59.txt' &&
      listing.entries[ 1 ].name === 'f58.txt' &&
      listing.entries[ 2 ].name === 'f57.txt',
      'default time-desc order mismatch: ' +
      listing.entries.slice(0, 4).map(e => e.name).join(','))
    check(listing.entries[ listing.entries.length - 1 ].name === 'zdir' &&
      listing.entries[ listing.entries.length - 1 ].kind === 'dir',
      'oldest dir not intermingled at time-desc tail: ' +
      listing.entries.slice(-3).map(e => e.name).join(','))
    check(listing.cursor === 0 && listing.selection &&
      listing.selection.path === 'f59.txt', 'initial cursor/selection mismatch')

    // n/p equivalent move: +1/-1 step and clamp at bounds.
    r = await c.request('dir', { view: id, action: 'move', delta: 1 })
    check(r.ok === true && viewListing(r, id).cursor === 1 &&
      viewListing(r, id).selection.path === 'f58.txt',
      'n move mismatch: ' + JSON.stringify(viewListing(r, id)).slice(0, 300))
    r = await c.request('dir', { view: id, action: 'move', delta: -1 })
    check(r.ok === true && viewListing(r, id).cursor === 0,
      'p move mismatch')
    r = await c.request('dir', { view: id, action: 'move', delta: -5 })
    check(r.ok === true && viewListing(r, id).cursor === 0, 'move clamp low mismatch')

    // Selecting/moving to a row below the viewport reveals it via pane scroll.
    r = await c.request('dir', { view: id, action: 'select', index: 45 })
    check(r.ok === true, 'select 45 failed')
    let pane = rootPane(r)

    listing = viewListing(r, id)
    check(pane.viewport.modeline_rows === 0 &&
      pane.viewport.content_rows === pane.viewport.rows,
      'Dir top-line-as-modeline viewport geometry mismatch: ' +
      JSON.stringify(pane.viewport))
    const contentRows = pane.viewport.content_rows ||
      Math.max(0, pane.viewport.rows - (pane.viewport.modeline_rows || 0))
    const rows = Math.max(1, contentRows - 1) // Dir pinned path header row only

    check(pane.viewport.first_line > 0 &&
      listing.cursor >= pane.viewport.first_line &&
      listing.cursor < pane.viewport.first_line + rows &&
      pane.scroll.y === pane.viewport.first_line,
      'selection not revealed in pane scroll: cursor=' + listing.cursor +
      ' pane=' + JSON.stringify(pane.viewport) + ' scroll=' + JSON.stringify(pane.scroll))
    r = await c.request('dir', { view: id, action: 'move', delta: 1 })
    pane = rootPane(r)
    listing = viewListing(r, id)
    check(listing.cursor === 46 &&
      listing.cursor >= pane.viewport.first_line &&
      listing.cursor < pane.viewport.first_line + rows,
      'move did not keep selection visible: ' + JSON.stringify(pane.viewport))
    // Final listing entry remains reachable at bottom clamp using the
    // rows-minus-header Dir content viewport.
    const lastIndex = listing.entries.length - 1
    const wantBottom = Math.max(0, listing.entries.length - rows)
    r = await c.request('dir', { view: id, action: 'select', index: lastIndex })
    pane = rootPane(r)
    listing = viewListing(r, id)
    check(r.ok === true && listing.cursor === lastIndex &&
      pane.scroll.y === wantBottom && pane.viewport.first_line === wantBottom &&
      listing.cursor >= pane.viewport.first_line &&
      listing.cursor < pane.viewport.first_line + rows,
      'Dir final entry not reachable at bottom clamp: cursor=' + listing.cursor +
      ' want=' + wantBottom + ' pane=' + JSON.stringify(pane.viewport) +
      ' scroll=' + JSON.stringify(pane.scroll))
    await c.quit()
  }
  catch (err) {
    c.kill()
    throw err
  }
  console.log('dir-latency-check: PASS default time-desc, n/p move, clamp, pane scroll reveal')
}

async function testLargeTreeResponsiveWatcher(root) {
  const work = Path.join(root, 'big-work')

  Fs.mkdirSync(work, { recursive: true })
  const tpl = Path.join(work, '.fixture-template')
  Fs.writeFileSync(tpl, 'x\n', 'utf8')
  for (let i = 0; i < 60; i++) {
    for (let j = 0; j < 10; j++) {
      const dir = Path.join(work, 'd' + String(i).padStart(2, '0'), 'sub' + j)

      Fs.mkdirSync(dir, { recursive: true })
      for (let k = 0; k < 20; k++)
        Fs.linkSync(tpl, Path.join(dir, 'f' + k + '.txt'))
    }
  }
  Fs.unlinkSync(tpl)
  // Default watcher interval (300ms) deliberately used.
  const c = new Client(work)

  try {
    await hello(c)
    let t0 = performance.now()
    let r = await c.request('open-dir', { path: '.' })

    const openMs = performance.now() - t0

    check(r.ok === true, 'large open-dir failed')
    const id = r.view_id

    check(openMs < 120, 'large open-dir blocked service loop: ' + openMs.toFixed(1) + 'ms')
    t0 = performance.now()
    r = await c.request('dir', { view: id, action: 'move', delta: 1 })
    const moveMs = performance.now() - t0

    check(r.ok === true && viewListing(r, id).cursor === 1, 'large move failed')
    check(moveMs < 120, 'large dir move blocked service loop: ' + moveMs.toFixed(1) + 'ms')
    r = await c.request('dir', { view: id, action: 'reveal', path: 'd30/sub5/f10.txt' })
    check(r.ok === true && viewListing(r, id).path === 'd30/sub5' &&
      viewListing(r, id).selection &&
      viewListing(r, id).selection.path === 'd30/sub5/f10.txt',
      'large reveal failed: ' + JSON.stringify(r).slice(0, 300))

    // Let the async baseline settle, then verify a nested change is observed.
    await waitForBaselineScan(c, 'large-tree-baseline')
    const seq = (await c.request('view')).seq
    const sub = await c.request('subscribe', { since_seq: seq })

    check(sub.ok === true, 'large tree subscribe failed')
    Fs.writeFileSync(Path.join(work, 'd30', 'sub5', 'nested-new.txt'), 'n\n', 'utf8')
    const ev = await c.waitEvent(e => e.seq > seq && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher',
      'large tree nested watcher event', 5000)

    check(ev && ev.seq > seq, 'large nested watcher event missing')
    check(ev.view.views.some(v => v.id === id && v.listing &&
      v.listing.entries.some(e => e.name === 'nested-new.txt')),
      'large nested watcher event missing new entry')
    await c.quit()
  }
  catch (err) {
    c.kill()
    throw err
  }
  // The same medium tree displayed at its root exercises throttled full
  // subtree scans: a nested change must still be observed within 5s.
  let c2

  try {
    c2 = new Client(work)
    await hello(c2)
    let r = await c2.request('open-dir', { path: '.' })

    check(r.ok === true, 'medium root open-dir failed')
    const rootID = r.view_id

    await waitForBaselineScan(c2, 'medium-root-baseline')
    const seq = (await c2.request('view')).seq
    const sub = await c2.request('subscribe', { since_seq: seq })

    check(sub.ok === true, 'medium root subscribe failed')
    const before = await lifecycleStatus(c2, 'medium-root-before')
    const tNested = performance.now()

    Fs.writeFileSync(Path.join(work, 'd30', 'sub7', 'nested-medium.txt'), 'nm\n', 'utf8')
    const ev = await c2.waitEvent(e => e.seq > seq && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher',
      'medium root nested watcher event', 5000)
    const nestedMs = performance.now() - tNested
    const after = await lifecycleStatus(c2, 'medium-root-after')

    check(nestedMs < 5000, 'medium nested event exceeded 5s: ' + nestedMs.toFixed(1) + 'ms')
    check(after.stats.full_scans > before.stats.full_scans,
      'medium nested event was not detected by a full subtree scan')
    check(ev.view.views.some(v => v.id === rootID && v.listing &&
      v.listing.entries.some(e => e.name === 'd30' && e.kind === 'dir')),
      'medium root nested event listing mismatch')
    await c2.quit()
  }
  catch (err) {
    if (c2)
      c2.kill()
    throw err
  }
  console.log('dir-latency-check: PASS large tree open/move/reveal immediate + nested watcher event' +
    ' + throttled medium nested event')
}

async function testHugeTreeThrottled(root) {
  const work = Path.join(root, 'huge-work')

  Fs.mkdirSync(work, { recursive: true })
  const tpl = Path.join(work, '.fixture-template')
  Fs.writeFileSync(tpl, 'x\n', 'utf8')
  for (let i = 0; i < 40; i++) {
    for (let j = 0; j < 10; j++) {
      const dir = Path.join(work, 'h' + String(i).padStart(2, '0'), 's' + j)

      Fs.mkdirSync(dir, { recursive: true })
      for (let k = 0; k < 100; k++)
        Fs.linkSync(tpl, Path.join(dir, 'f' + k + '.txt'))
    }
  }
  Fs.unlinkSync(tpl)
  Fs.writeFileSync(Path.join(work, 'rootfile.txt'), 'root\n', 'utf8')
  const c = new Client(work)

  try {
    await hello(c)
    let t0 = performance.now()
    let r = await c.request('open-dir', { path: '.' })
    const openMs = performance.now() - t0

    check(r.ok === true, 'huge open-dir failed')
    const id = r.view_id

    check(openMs < 120, 'huge open-dir blocked service loop: ' + openMs.toFixed(1) + 'ms')
    // Requests issued while the initial async baseline scan is in flight stay
    // responsive as well.
    const initialLatency = []

    for (let i = 0; i < 20; i++) {
      const req0 = performance.now()

      r = await c.request('dir', { view: id, action: 'move', delta: (i % 2 == 0 ? 1 : -1) })
      check(r.ok === true, 'huge initial move failed')
      initialLatency.push(performance.now() - req0)
      await sleep(5)
    }
    check(percentile(initialLatency, 0.5) < 100 &&
      Math.max(...initialLatency) < 250,
      'huge baseline scan blocked requests: max=' +
      Math.max(...initialLatency).toFixed(1) + 'ms')

    const base = await waitForBaselineScan(c, 'huge-baseline')
    const fullScansBase = base.stats.full_scans
    const seq = (await c.request('view')).seq
    const sub = await c.request('subscribe', { since_seq: seq })

    check(sub.ok === true, 'huge subscribe failed')
    const count = 120
    const latency = []
    const cpu0 = procCpuMs(c.child.pid)
    const window0 = performance.now()

    for (let i = 0; i < count; i++) {
      const req0 = performance.now()

      if (i % 10 == 9)
        r = await c.request('dir', { view: id, action: 'reveal', path: 'rootfile.txt' })
      else if (i % 5 == 4)
        r = await c.request('dir', { view: id, action: 'select', index: (i % 35) + 1 })
      else
        r = await c.request('dir', { view: id, action: 'move', delta: (i % 2 == 0 ? 1 : -1) })
      check(r.ok === true, 'huge dir request failed: ' + JSON.stringify(r).slice(0, 200))
      latency.push(performance.now() - req0)
      if (i + 1 < count)
        await sleep(8)
    }
    const elapsed = performance.now() - window0
    const cpuMs = procCpuMs(c.child.pid) - cpu0
    const end = await lifecycleStatus(c, 'huge-end')
    const p50 = percentile(latency, 0.5)
    const max = Math.max(...latency)
    const scans = end.stats.full_scans - fullScansBase

    check(p50 < 100, 'huge move/select median latency too high: ' + p50.toFixed(1) + 'ms')
    check(max < 250, 'huge move/select max latency too high: ' + max.toFixed(1) + 'ms')
    check(scans <= 1, 'full subtree scans ran back-to-back while throttled: ' + scans +
      ' scans over ' + elapsed.toFixed(0) + 'ms')
    check(cpuMs / elapsed < 0.75, 'watcher saturated CPU during huge-tree requests: ' +
      (100 * cpuMs / elapsed).toFixed(1) + '%')
    check(end.stats.quick_checks > base.stats.quick_checks,
      'immediate directory checks did not run while full scan throttled')

    // A top-level change must refresh within a few ticks using the cheap
    // immediate check, not wait for the next expensive full subtree scan.
    const beforeTop = await lifecycleStatus(c, 'huge-top-before')
    const seqTop = (await c.request('view')).seq
    const topStart = performance.now()

    Fs.writeFileSync(Path.join(work, 'i-top-new.txt'), 'top\n', 'utf8')
    const ev = await c.waitEvent(e => e.seq > seqTop && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === id && v.listing &&
        v.listing.entries.some(x => x.name === 'i-top-new.txt')),
      'huge top-level watcher event', 2500)
    const topMs = performance.now() - topStart
    const afterTop = await lifecycleStatus(c, 'huge-top-after')

    check(topMs < 1500, 'huge top-level change took ' + topMs.toFixed(1) + 'ms')
    check(afterTop.stats.full_scans === beforeTop.stats.full_scans,
      'huge top-level change waited for full subtree scan: ' +
      beforeTop.stats.full_scans + ' -> ' + afterTop.stats.full_scans)
    check(ev.view.views.some(v => v.id === id && v.listing &&
      v.listing.entries.some(x => x.name === 'i-top-new.txt')),
      'huge top-level watcher event missing entry')
    await c.quit()
  }
  catch (err) {
    c.kill()
    throw err
  }
  console.log('dir-latency-check: PASS huge tree responsive requests, throttled full scans,' +
    ' top-level immediate detection')
}

async function testWindowedListingBounds(root) {
  const work = Path.join(root, 'big5k')
  const fileCount = 5000

  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  const tpl = Path.join(work, '.fixture-template')
  Fs.writeFileSync(tpl, 'x\n', 'utf8')
  for (let i = 0; i < fileCount; i++) {
    const p = Path.join(work, 'f' + String(i).padStart(5, '0') + '.txt')

    Fs.linkSync(tpl, p)
    Fs.utimesSync(p, 1700000000 + i, 1700000000 + i)
  }
  Fs.unlinkSync(tpl)
  Fs.writeFileSync(Path.join(work, 'sub', 'inner1.txt'), 'i\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'inner2.txt'), 'i\n', 'utf8')
  Fs.writeFileSync(Path.join(work, '.hidden'), 'h\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'backup~'), 'b\n', 'utf8')
  const expectedVisible = fileCount + 1 // 5000 files + sub (hidden/backup filtered off)
  // Legacy v1 client (watcher disabled for clean payload comparison).
  const legacy = new Client(work, [ '--dir-watch-interval', '0' ])
  // Windowed v2 client with the dir watcher active.
  const win = new Client(work, [ '--dir-watch-interval', '300' ])

  try {
    await hello(legacy)
    await hello(win, WINDOWED_HELLO)
    let t0 = performance.now()
    let r = await legacy.request('open-dir', { path: '.' })

    check(r.ok === true, 'legacy 5k open-dir failed')
    const legacyID = r.view_id

    r = await legacy.request('dir', { view: legacyID, action: 'sort', value: 'name-asc' })
    check(r.ok === true, 'legacy 5k sort failed')
    let ll = viewListing(r, legacyID)

    check(ll.entries.length === expectedVisible,
      'legacy listing entries not full: ' + ll.entries.length + ' want ' + expectedVisible)
    const legacyNames = ll.entries.map(e => e.name)
    const legacyPaths = ll.entries.map(e => e.path)
    // Name-asc intermingles sub at the end; reset the cursor to entry 0 before
    // measuring a single +1 move.
    r = await legacy.request('dir', { view: legacyID, action: 'select', index: 0 })
    check(r.ok === true && viewListing(r, legacyID).cursor === 0, 'legacy 5k select failed')
    t0 = performance.now()
    r = await legacy.request('dir', { view: legacyID, action: 'move', delta: 1 })
    const legacyMoveMs = performance.now() - t0

    check(r.ok === true && viewListing(r, legacyID).cursor === 1, 'legacy 5k move failed')
    const legacyMoveRaw = legacy.rawBytesFor(r.id)
    const legacyMoveView = JSON.stringify(r.view).length

    check(legacyMoveView > 500 * 1024,
      'legacy 5k move payload unexpectedly small: ' + legacyMoveView)

    t0 = performance.now()
    r = await win.request('open-dir', { path: '.' })
    const winOpenMs = performance.now() - t0

    check(r.ok === true, 'windowed 5k open-dir failed')
    const winID = r.view_id

    await waitForBaselineScan(win, 'big5k-baseline')
    r = await win.request('dir', { view: winID, action: 'sort', value: 'name-asc' })
    check(r.ok === true, 'windowed 5k sort failed')
    check(r.view.view_schema === 2, 'windowed 5k view_schema mismatch')
    let wl = viewListing(r, winID)
    let ws = viewSurface(r, winID)

    check(wl.entries_total === expectedVisible,
      'windowed entries_total mismatch: ' + wl.entries_total)
    check(wl.entries.length > 0 && wl.entries.length < 80,
      'windowed listing entries not bounded: ' + wl.entries.length)
    check(wl.entries.length < expectedVisible,
      'windowed listing entries cover full listing: ' + wl.entries.length)
    check(ws.window && ws.window.line_count >= expectedVisible,
      'windowed listing window missing line_count: ' + JSON.stringify(ws.window).slice(0, 200))
    check(wl.selection && wl.selection.name && wl.selection.path && wl.selection.id,
      'windowed selection metadata/name missing: ' + JSON.stringify(wl.selection))
    const entriesStart = wl.entries_start || 0
    for (let i = 0; i < wl.entries.length; i++) {
      const e = wl.entries[ i ]

      check(e.name === legacyNames[entriesStart + i] &&
        e.path === legacyPaths[entriesStart + i],
        'windowed entries not aligned with legacy order at ' + (entriesStart + i))
    }
    for (let i = 0; i < ws.rows.length; i++) {
      const row = ws.rows[ i ]

      check(row.cells && row.cells[ 0 ] && row.cells[ 0 ].text === wl.entries[ i ].name,
        'windowed rows/entries misaligned at ' + i)
      check(row.row === entriesStart + i,
        'windowed row index mismatch at ' + i + ': ' + row.row)
    }

    const moveLat = []
    const moveViewBytes = []
    const moveRawBytes = []

    for (let i = 0; i < 20; i++) {
      const delta = i % 2 == 0 ? 1 : -1
      const before = viewListing(r, winID).cursor

      t0 = performance.now()
      r = await win.request('dir', { view: winID, action: 'move', delta })
      moveLat.push(performance.now() - t0)
      check(r.ok === true, 'windowed 5k move failed')
      wl = viewListing(r, winID)
      check(wl.cursor === Math.max(0, Math.min(expectedVisible - 1, before + delta)),
        'windowed move cursor mismatch')
      check(wl.entries.length < 80, 'windowed move entries unbounded: ' + wl.entries.length)
      moveViewBytes.push(JSON.stringify(r.view).length)
      moveRawBytes.push(win.rawBytesFor(r.id))
    }
    const maxViewBytes = Math.max(...moveViewBytes)
    const maxRawBytes = Math.max(...moveRawBytes)

    check(maxViewBytes < 64 * 1024,
      'windowed 5k move view payload too large: ' + maxViewBytes)
    check(maxRawBytes < 96 * 1024,
      'windowed 5k move response payload too large: ' + maxRawBytes)

    // Large jump select, then scroll the viewport away so the selected entry
    // is temporarily outside the bounded window; selection metadata/name must
    // stay available and reveal/scroll must refresh the window.
    r = await win.request('dir', { view: winID, action: 'select', index: 2500 })
    check(r.ok === true, 'windowed 5k select failed')
    wl = viewListing(r, winID)
    check(wl.cursor === 2500 && wl.selection &&
      wl.selection.name === 'f02500.txt' &&
      wl.selection.path === 'f02500.txt',
      'windowed 5k select metadata mismatch: ' + JSON.stringify(wl.selection))
    r = await win.request('view-scroll', { view: winID, y: 0 })
    check(r.ok === true, 'windowed 5k scroll away failed')
    wl = viewListing(r, winID)
    check(wl.cursor === 2500 && wl.selection &&
      wl.selection.name === 'f02500.txt' &&
      wl.selection.path === 'f02500.txt',
      'offscreen selection metadata/name lost: ' + JSON.stringify(wl.selection))
    check(wl.entries.every(e => e.name !== 'f02500.txt'),
      'offscreen selected entry unexpectedly inside window')
    check(wl.entries.length < 80, 'offscreen window entries unbounded')
    r = await win.request('dir', { view: winID, action: 'reveal', path: 'f02500.txt' })
    check(r.ok === true, 'windowed 5k reveal failed')
    wl = viewListing(r, winID)
    check(wl.cursor === 2500 && wl.selection.path === 'f02500.txt' &&
      wl.entries.some(e => e.name === 'f02500.txt'),
      'reveal did not bring selected entry into window')
    check(wl.entries.length < 80, 'revealed window entries unbounded')

    // Row open file + dir navigation (enter/up/back/refresh) with the watcher
    // active on the 5k-entry directory.
    r = await win.request('dir', { view: winID, action: 'select', index: 0 })
    t0 = performance.now()
    r = await win.request('dir', { view: winID, action: 'open', replace: true })
    const winFileOpenMs = performance.now() - t0

    check(r.ok === true && r.opened_path === 'f00000.txt',
      'windowed 5k open file failed: ' + JSON.stringify(r).slice(0, 240))
    check(JSON.stringify(r.view).length < 96 * 1024,
      'windowed open file payload too large: ' + JSON.stringify(r.view).length)
    r = await win.request('open-dir', { path: '.', replace: true })
    check(r.ok === true, 'windowed reopen dir failed')

    t0 = performance.now()
    r = await win.request('dir', { view: winID, action: 'reveal', path: 'sub' })
    const winEnterDirMs = performance.now() - t0

    check(r.ok === true && viewListing(r, winID).path === 'sub', 'windowed enter sub failed')
    t0 = performance.now()
    r = await win.request('dir', { view: winID, action: 'up' })
    const winUpMs = performance.now() - t0

    check(r.ok === true && viewListing(r, winID).path === '.', 'windowed up failed')
    check(viewListing(r, winID).entries_total === expectedVisible,
      'windowed up entries_total mismatch')
    check(viewListing(r, winID).entries.length < 80, 'windowed up entries unbounded')
    t0 = performance.now()
    r = await win.request('dir', { view: winID, action: 'back' })
    const winBackMs = performance.now() - t0

    check(r.ok === true && viewListing(r, winID).path === 'sub', 'windowed back failed')
    r = await win.request('dir', { view: winID, action: 'up' })
    check(r.ok === true, 'windowed second up failed')
    t0 = performance.now()
    r = await win.request('dir', { view: winID, action: 'refresh' })
    const winRefreshMs = performance.now() - t0

    check(r.ok === true && viewListing(r, winID).path === '.', 'windowed refresh failed')
    wl = viewListing(r, winID)
    check(wl.entries_total === expectedVisible && wl.entries.length < 80,
      'windowed refresh entries mismatch: ' + wl.entries_total + '/' + wl.entries.length)

    // Watcher-active update on the 5k dir preserves sort/filter/marks and
    // selection while updating metadata/totals and keeping payloads bounded.
    r = await win.request('dir', { view: winID, action: 'reveal', path: 'f00000.txt' })
    check(r.ok === true && viewListing(r, winID).selection.path === 'f00000.txt',
      'windowed watcher selection setup failed')
    r = await win.request('dir', { view: winID, action: 'mark', path: 'f00000.txt' })
    check(r.ok === true && viewListing(r, winID).marks.includes('f00000.txt'),
      'windowed watcher mark setup failed')
    const seqWatch = (await win.request('view')).seq
    const sub = await win.request('subscribe', { since_seq: seqWatch })

    check(sub.ok === true, 'windowed 5k subscribe failed')
    const watchStart = performance.now()

    Fs.writeFileSync(Path.join(work, 'a-watch-new.txt'), 'w\n', 'utf8')
    const watchEv = await win.waitEvent(e => e.seq > seqWatch && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === winID && v.listing &&
        v.listing.entries_total === expectedVisible + 1),
      'windowed 5k watcher event', 5000)
    const watchMs = performance.now() - watchStart
    const watchView = watchEv.view.views.find(v => v.id === winID)
    const watchBytes = JSON.stringify(watchEv.view).length

    check(watchView.listing.sort === 'name-asc' &&
      watchView.listing.filter === '' &&
      watchView.listing.marks.includes('f00000.txt') &&
      watchView.listing.selection &&
      watchView.listing.selection.path === 'f00000.txt' &&
      watchView.listing.selection.name === 'f00000.txt',
      'watcher update lost sort/filter/marks/selection: ' +
      JSON.stringify(watchView.listing).slice(0, 400))
    check(watchView.listing.entries.length < 80,
      'watcher windowed entries unbounded: ' + watchView.listing.entries.length)
    check(watchBytes < 128 * 1024,
      'watcher windowed event payload too large: ' + watchBytes)
    check(watchMs < 4000, 'watcher update too slow: ' + watchMs.toFixed(1) + 'ms')

    const moveP50 = percentile(moveLat, 0.5)
    const moveMax = Math.max(...moveLat)

    check(moveP50 < 100, 'windowed 5k move median too slow: ' + moveP50.toFixed(1) + 'ms')
    check(moveMax < 250, 'windowed 5k move max too slow: ' + moveMax.toFixed(1) + 'ms')
    // Navigation fs work is measured and reported; guard against catastrophic
    // blocking while the 5k inline read+stat stays within interactive range.
    for (const [ label, ms ] of [
      [ 'open', winOpenMs ], [ 'open-file', winFileOpenMs ],
      [ 'up', winUpMs ], [ 'back', winBackMs ], [ 'refresh', winRefreshMs ],
    ]) {
      check(ms < 500, 'windowed 5k nav ' + label + ' blocked service loop: ' +
        ms.toFixed(1) + 'ms')
    }
    await win.quit()
    await legacy.quit()
    console.log('dir-latency-check: PASS 5k windowed listing bounds/selection/actions/watcher' +
      ' (entries=' + wl.entries_total + ' window_entries=' + wl.entries.length +
      ' move_view_bytes p50=' + percentile(moveViewBytes, 0.5) + '/' + maxViewBytes +
      ' raw=' + maxRawBytes + ' legacy_view=' + legacyMoveView +
      ' legacy_raw=' + legacyMoveRaw + ' watcher_event_bytes=' + watchBytes + ')')
    console.log('dir-latency-check: metrics 5k ms open=' + winOpenMs.toFixed(1) +
      ' move_p50=' + moveP50.toFixed(1) + ' move_max=' + moveMax.toFixed(1) +
      ' legacy_move=' + legacyMoveMs.toFixed(1) +
      ' open_file=' + winFileOpenMs.toFixed(1) +
      ' enter_dir=' + winEnterDirMs.toFixed(1) +
      ' up=' + winUpMs.toFixed(1) + ' back=' + winBackMs.toFixed(1) +
      ' refresh=' + winRefreshMs.toFixed(1) + ' watch=' + watchMs.toFixed(1))
  }
  catch (err) {
    legacy.kill()
    win.kill()
    throw err
  }
}

async function testCacheInvalidationAndRestore(root) {
  const work = Path.join(root, 'cache-work')

  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'aaaa\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'b.txt'), 'bb\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'nested.txt'), 'nested\n', 'utf8')
  Fs.writeFileSync(Path.join(work, '.hidden'), 'h\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'backup~'), 'b\n', 'utf8')
  Fs.utimesSync(Path.join(work, 'a.txt'), 1700000100, 1700000100)
  Fs.utimesSync(Path.join(work, 'b.txt'), 1700000050, 1700000050)
  const restorePath = Path.join(root, 'cache-restore.json')
  const c = new Client(work, [ '--dir-watch-interval', '0',
    '--restore-file', restorePath ])

  try {
    await hello(c, WINDOWED_HELLO)
    let r = await c.request('open-dir', { path: '.' })

    check(r.ok === true, 'cache open-dir failed')
    const id = r.view_id

    r = await c.request('dir', { view: id, action: 'sort', value: 'name-asc' })
    let l = viewListing(r, id)

    check(l.entries.map(e => e.name).join(',') === 'a.txt,b.txt,sub',
      'initial sorted entries mismatch: ' + l.entries.map(e => e.name).join(','))
    r = await c.request('dir', { view: id, action: 'reveal', path: 'a.txt' })
    check(r.ok === true && viewListing(r, id).selection.path === 'a.txt',
      'reveal a.txt failed')
    r = await c.request('dir', { view: id, action: 'mark', path: 'a.txt' })
    l = viewListing(r, id)
    check(l.marks.includes('a.txt') && l.selection.path === 'a.txt',
      'mark a.txt lost selection')
    // Sort/filter/selection/marks invalidate or preserve as appropriate.
    r = await c.request('dir', { view: id, action: 'filter', value: 'b.txt' })
    l = viewListing(r, id)
    check(l.entries.map(e => e.name).join(',') === 'b.txt' &&
      l.entries_total === 1, 'filter invalidation mismatch: ' +
      JSON.stringify(l.entries.map(e => e.name)) + ' total=' + l.entries_total)
    check(l.marks.includes('a.txt'), 'filter lost mark')
    r = await c.request('dir', { view: id, action: 'filter', value: '' })
    l = viewListing(r, id)
    check(l.entries.map(e => e.name).join(',') === 'a.txt,b.txt,sub' &&
      l.entries_total === 3, 'filter clear mismatch')
    // Visibility toggles refresh entries and additive counts.
    r = await c.request('dir', { view: id, action: 'show-hidden' })
    l = viewListing(r, id)
    check(l.show_hidden === true && l.entries.some(e => e.name === '.hidden') &&
      l.entries_hidden >= 1 && l.entries_total === 4,
      'show-hidden invalidation mismatch: ' + JSON.stringify(l).slice(0, 300))
    r = await c.request('dir', { view: id, action: 'show-backups' })
    l = viewListing(r, id)
    check(l.show_backups === true && l.entries.some(e => e.name === 'backup~') &&
      l.entries_backup >= 1 && l.entries_total === 5,
      'show-backups invalidation mismatch')
    r = await c.request('dir', { view: id, action: 'show-hidden' })
    check(r.ok === true && viewListing(r, id).show_hidden === false &&
      !viewListing(r, id).entries.some(e => e.name === '.hidden'),
      'hide hidden mismatch')
    r = await c.request('dir', { view: id, action: 'show-backups' })
    l = viewListing(r, id)
    check(l.show_backups === false && l.sort === 'name-asc' &&
      l.marks.includes('a.txt') &&
      l.entries.map(e => e.name).join(',') === 'a.txt,b.txt,sub',
      'visibility toggle lost sort/marks/entries: ' + JSON.stringify(l).slice(0, 300))
    // External create + refresh invalidates entries/totals, preserves sort/marks.
    Fs.writeFileSync(Path.join(work, 'c.txt'), 'ccc\n', 'utf8')
    r = await c.request('dir', { view: id, action: 'mark', path: 'c.txt' })
    check(r.ok === true, 'mark new c.txt failed')
    r = await c.request('dir', { view: id, action: 'reveal', path: 'a.txt' })
    check(r.ok === true, 'reveal before refresh failed')
    r = await c.request('dir', { view: id, action: 'refresh' })
    l = viewListing(r, id)
    check(l.entries.map(e => e.name).join(',') === 'a.txt,b.txt,c.txt,sub' &&
      l.entries_total === 4 && l.sort === 'name-asc' &&
      l.marks.includes('a.txt') && l.marks.includes('c.txt') &&
      l.selection && l.selection.path === 'a.txt',
      'refresh invalidation mismatch: ' + JSON.stringify(l).slice(0, 400))
    // Metadata change refreshes entry metadata (mode/size).
    Fs.writeFileSync(Path.join(work, 'b.txt'), 'bbbbbbbb\n', 'utf8')
    r = await c.request('dir', { view: id, action: 'chmod', path: 'b.txt', mode: '0600' })
    check(r.ok === true, 'chmod b.txt failed')
    l = viewListing(r, id)
    const bEntry = l.entries.find(e => e.name === 'b.txt')

    check(bEntry && (bEntry.mode & 0o777) === 0o600,
      'chmod metadata refresh mismatch: ' + JSON.stringify(bEntry))
    r = await c.request('dir', { view: id, action: 'refresh' })
    l = viewListing(r, id)
    check(l.entries.find(e => e.name === 'b.txt').size === 9,
      'refresh did not update b.txt size metadata')
    // Selection/marks/sort/filter/visibility survive restore (windowed v2).
    r = await c.request('dir', { view: id, action: 'reveal', path: 'a.txt' })
    check(r.ok === true, 'pre-restore reveal failed')
    r = await c.request('restore-save')
    check(r.ok === true, 'cache restore-save failed')
    const restoreText = Fs.readFileSync(restorePath, 'utf8')

    check(!restoreText.includes(work), 'restore file leaked absolute work path')
    await c.quit()
    const c2 = new Client(work, [ '--dir-watch-interval', '0',
      '--restore-file', restorePath ])

    try {
      await hello(c2, WINDOWED_HELLO)
      r = await c2.request('view')
      check(r.ok === true && r.view.view_schema === 2, 'restored view failed')
      const rv = r.view.views.find(v => v.kind === 'listing' && v.listing &&
        v.listing.path === '.')
      check(rv && rv.listing.sort === 'name-asc' &&
        rv.listing.marks.includes('a.txt') &&
        rv.listing.marks.includes('c.txt') &&
        rv.listing.selection &&
        rv.listing.selection.path === 'a.txt',
        'restored listing lost sort/marks/selection: ' +
        JSON.stringify(rv && rv.listing).slice(0, 400))
      check(rv.listing.header && rv.listing.header.path === work &&
        Array.isArray(rv.listing.header.segments) &&
        rv.listing.header.segments.length > 1 &&
        rv.listing.header.segments[0].path === '/' &&
        rv.listing.header.segments[rv.listing.header.segments.length - 1].path === work &&
        rv.listing.path === '.',
        'restored windowed view absolute header mismatch: ' +
        JSON.stringify(rv.listing.header))
      await c2.quit()
    }
    catch (err) {
      c2.kill()
      throw err
    }
  }
  catch (err) {
    c.kill()
    throw err
  }
  // Watcher-driven cache invalidation on a small dir: top-level create and
  // nested metadata change update entries while sort/marks/selection persist.
  const cw = new Client(work, [ '--dir-watch-interval', '100' ])

  try {
    await hello(cw, WINDOWED_HELLO)
    let r = await cw.request('open-dir', { path: '.' })

    check(r.ok === true, 'watcher cache open-dir failed')
    const id = r.view_id

    await waitForBaselineScan(cw, 'cache-watcher-baseline')
    r = await cw.request('dir', { view: id, action: 'sort', value: 'name-asc' })
    r = await cw.request('dir', { view: id, action: 'reveal', path: 'a.txt' })
    check(r.ok === true, 'watcher cache reveal failed')
    r = await cw.request('dir', { view: id, action: 'mark', path: 'a.txt' })
    check(r.ok === true && viewListing(r, id).marks.includes('a.txt'),
      'watcher cache mark failed')
    const seq = (await cw.request('view')).seq
    const sub = await cw.request('subscribe', { since_seq: seq })

    check(sub.ok === true, 'watcher cache subscribe failed')
    Fs.writeFileSync(Path.join(work, 'd.txt'), 'dddd\n', 'utf8')
    const ev = await cw.waitEvent(e => e.seq > seq && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === id && v.listing &&
        v.listing.entries.some(x => x.name === 'd.txt')),
      'watcher cache top-level event', 5000)
    let vl = ev.view.views.find(v => v.id === id).listing

    check(vl.sort === 'name-asc' && vl.marks.includes('a.txt') &&
      vl.selection && vl.selection.path === 'a.txt' &&
      vl.selection.name === 'a.txt' &&
      vl.entries_total >= 5,
      'watcher top-level event lost sort/marks/selection: ' +
      JSON.stringify(vl).slice(0, 400))
    check(vl.entries.length < 80, 'watcher small dir entries unbounded')
    // Nested change triggers watcher refresh; revision advances and metadata
    // is visible without losing sort/marks/selection.
    const revBefore = vl.revision
    const seq2 = ev.seq
    Fs.writeFileSync(Path.join(work, 'sub', 'nested.txt'),
      'nested-changed-larger\n', 'utf8')
    const ev2 = await cw.waitEvent(e => e.seq > seq2 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === id && v.listing &&
        v.listing.revision > revBefore),
      'watcher cache nested event', 5000)
    vl = ev2.view.views.find(v => v.id === id).listing
    check(vl.sort === 'name-asc' && vl.marks.includes('a.txt') &&
      vl.selection && vl.selection.path === 'a.txt' &&
      vl.sub_dir === undefined, 'watcher nested event state mismatch')
    const ev2HeaderView = ev2.view.views.find(v => v.id === id)
    check(ev2HeaderView && ev2HeaderView.listing && ev2HeaderView.listing.header &&
      ev2HeaderView.listing.header.path === work &&
      ev2HeaderView.listing.header.segments[0].path === '/',
      'watcher event absolute header mismatch: ' +
      JSON.stringify(ev2HeaderView && ev2HeaderView.listing && ev2HeaderView.listing.header))
    await cw.quit()
  }
  catch (err) {
    cw.kill()
    throw err
  }
  console.log('dir-latency-check: PASS cache invalidation sort/filter/visibility/marks/refresh/' +
    'metadata/restore/watcher + selection/off-window metadata')
}

async function main() {
  const root = tempRoot('all')

  try {
    await testSortMoveScroll(root)
    await testLargeTreeResponsiveWatcher(root)
    await testHugeTreeThrottled(root)
    await testWindowedListingBounds(root)
    await testCacheInvalidationAndRestore(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('dir-latency-check: PASS all Dir latency/navigation checks')
}

main().catch(err => {
  console.error('dir-latency-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
