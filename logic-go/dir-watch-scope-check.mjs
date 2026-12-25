#!/usr/bin/env node

// M6-T8 Dir watcher scope acceptance check: only pane-attached Dir views are
// scanned/counted; closed tabs stop watching and are ignored; reopen/reveal/
// split resume watching; nested bursts still coalesce one seq bump per tick;
// marks/selection survive; status matches live attached listings; disabled
// interval 0 stays quiet; clean stdio quit and socket SIGTERM; no token leak.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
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

function raceTimeout(promise, ms, onTimeout) {
  let timer
  const deadline = new Promise((resolve, reject) => {
    timer = setTimeout(() => {
      if (typeof onTimeout == 'function') {
        try {
          onTimeout()
        }
        catch (err) {
          reject(err)
        }
      }
      else {
        resolve(onTimeout)
      }
    }, ms)
  })
  return Promise.race([ promise, deadline ]).finally(() => clearTimeout(timer))
}

async function waitForFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-watch-scope-' + name + '-'))
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing view ' + viewID + ': ' + JSON.stringify(response).slice(0, 300))
  return v.listing
}

function viewSurface(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v, 'missing view ' + viewID + ': ' + JSON.stringify(response).slice(0, 300))
  return v
}

function writeWork(work) {
  Fs.mkdirSync(Path.join(work, 'live', 'sub'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'closed'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'live', 'keep.txt'), 'keep\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'live', 'sub', 'child.txt'), 'child\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'closed', 'x.txt'), 'closed\n', 'utf8')
}

function helloReq(role = 'edit', id = 'h', extra = {}) {
  return { v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role, ...extra }
}

class LineClient {
  constructor(streams) {
    this.lines = []
    this.events = []
    this.allRaw = []
    this.waiters = []
    this.buffer = ''
    this.fatal = null
    this.closed = false
    streams.stdout.setEncoding('utf8')
    streams.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.allRaw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(item)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(w => pred(w.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred: l => pred(l.value),
        rejectFatal: opts.rejectFatal === true,
        resolve: item => { clearTimeout(timer); resolve(item) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.sendRaw(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })

    return item.value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(
      v => v && v.type === 'event' && pred(v),
      description || 'event', timeoutMs, { rejectFatal: true })

    return item.value
  }
}

class StdioClient extends LineClient {
  constructor(args) {
    const child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })

    super({ stdout: child.stdout })
    this.child = child
    this.stderr = ''
    child.stderr.setEncoding('utf8')
    child.stderr.on('data', c => { this.stderr += c })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      child.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  sendRaw(text) {
    if (this.child.stdin.destroyed)
      throw new Error('stdio already closed')
    this.child.stdin.write(text)
  }

  endStdin() {
    this.child.stdin.end()
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer

    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('stdio: timeout waiting for exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return r
  }
}

class SocketClient extends LineClient {
  constructor(socketPath) {
    const socket = Net.createConnection({ path: socketPath })
    const holder = { setEncoding() {}, on() {} }

    super({ stdout: holder })
    this.socket = socket
    this.buffer = ''
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.allRaw.push(raw)
        const value = JSON.parse(raw)
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
    this.socket.on('close', () => { this.closed = true; this.wake() })
    this.socket.on('error', () => { this.wake() })
    this.connectPromise = new Promise((resolve, reject) => {
      socket.once('connect', resolve)
      socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
  }

  async connect() {
    await this.connectPromise
    return this
  }

  sendRaw(text) {
    this.socket.write(text)
  }

  destroy() {
    this.socket.destroy()
  }
}

async function status(client, id) {
  const r = await client.request({ v: 1, id, op: 'lifecycle', action: 'status' })

  check(r.ok === true && r.dir_watch, id + ': lifecycle status missing dir_watch: ' + JSON.stringify(r).slice(0, 300))
  return r
}

async function testStdioScope(root) {
  const work = Path.join(root, 'scope-work')
  const interval = 50

  writeWork(work)
  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', String(interval),
  ])

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'scope hello failed: ' + JSON.stringify(r).slice(0, 300))
    r = await status(svc, 'st0')
    check(r.dir_watch.enabled === true && r.dir_watch.interval_ms === interval &&
          r.dir_watch.watched === 0,
          'initial scope status mismatch: ' + JSON.stringify(r.dir_watch))

    // Open the live Dir listing and mark/select an entry.
    r = await svc.request({ v: 1, id: 'od-live', op: 'open-dir', base: 'workspace', path: 'live' })
    check(r.ok === true && r.view_id, 'open live failed: ' + JSON.stringify(r).slice(0, 300))
    const liveID = r.view_id
    let seq = r.seq

    r = await status(svc, 'st1')
    check(r.dir_watch.watched === 1, 'watched want 1 got ' + JSON.stringify(r.dir_watch))
    r = await svc.request({ v: 1, id: 'mark', op: 'dir', view: liveID, action: 'mark', path: 'keep.txt', base_seq: seq })
    check(r.ok === true && r.marks.includes('live/keep.txt'), 'mark keep failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const keepIdx = viewSurface(r, liveID).rows
      .findIndex(row => row.kind === 'file' && row.cells[ 0 ].text === 'keep.txt')

    check(keepIdx >= 0, 'keep row missing')
    r = await svc.request({ v: 1, id: 'sel', op: 'dir', view: liveID, action: 'select', index: keepIdx, base_seq: seq })
    check(r.ok === true, 'select keep failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sub0', op: 'subscribe', since_seq: seq })
    check(r.ok === true && r.subscriber, 'subscribe failed: ' + JSON.stringify(r).slice(0, 300))

    // Open a second Dir view in a disjoint subtree in a split pane, then
    // detach it by closing that pane.
    r = await svc.request({ v: 1, id: 'od-closed', op: 'open-dir', base: 'workspace', path: 'closed', open_in: 'split' })
    check(r.ok === true && r.view_id, 'open closed failed: ' + JSON.stringify(r).slice(0, 300))
    const closedID = r.view_id

    seq = r.seq
    r = await status(svc, 'st2')
    check(r.dir_watch.watched === 2, 'watched want 2 got ' + JSON.stringify(r.dir_watch))
    r = await svc.request({ v: 1, id: 'close-closed', op: 'pane', action: 'close', view: closedID })
    check(r.ok === true, 'close closed pane failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await status(svc, 'st3')
    check(r.dir_watch.watched === 1, 'closed tab still counted watched: ' + JSON.stringify(r.dir_watch))

    // External changes in the closed Dir view emit no updates and no seq bump.
    const closedEvents = svc.events.length

    Fs.writeFileSync(Path.join(work, 'closed', 'ignored.txt'), 'ignored while closed\n', 'utf8')
    await sleep(interval * 4 + 60)
    r = await svc.request({ v: 1, id: 'view-closed-quiet', op: 'view' })
    // An already-sequenced event from before the close can still flush after
    // closedEvents is sampled; ignore those. Any watcher update for the
    // ignored file bumps seq and fails here (and the listing check below).
    const quietExtra = svc.events.slice(closedEvents)
    check(r.ok === true && r.seq === seq && quietExtra.every(e => e.seq <= seq),
          'closed Dir view still watched/updated: seq=' + r.seq + ' want=' + seq +
          ' events=' + svc.events.length + ' want=' + closedEvents +
          ' extra=' + JSON.stringify(quietExtra.map(e => ({ seq: e.seq, audit: e.audit }))))
    check(viewListing(r, closedID).entries.every(e => e.name !== 'ignored.txt'),
          'closed Dir listing refreshed while closed')

    // Reopen re-attaches and resumes watching (catch-up watcher refresh).
    r = await svc.request({ v: 1, id: 'reopen-closed', op: 'open-dir', base: 'workspace', path: 'closed', open_in: 'split' })
    check(r.ok === true && r.view_id === closedID, 'reopen closed view mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await status(svc, 'st4')
    check(r.dir_watch.watched === 2, 'reopened tab not counted watched: ' + JSON.stringify(r.dir_watch))
    let ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === closedID && v.listing &&
        v.listing.entries.some(x => x.name === 'ignored.txt')),
      'reopen catch-up dir-watch event', 2500)

    check(viewListing(ev, closedID).invalidation.mode === 'watch',
          'reopen catch-up invalidation mismatch: ' + JSON.stringify(viewListing(ev, closedID)))
    seq = ev.seq

    // Open a nested Dir view alongside the parent in a split pane; rapid
    // nested burst coalesces.
    r = await svc.request({ v: 1, id: 'od-sub', op: 'open-dir', base: 'workspace', path: 'live/sub', open_in: 'split' })
    check(r.ok === true && r.view_id, 'open live/sub failed: ' + JSON.stringify(r).slice(0, 300))
    const subID = r.view_id

    seq = r.seq
    r = await status(svc, 'st5')
    check(r.dir_watch.watched === 3, 'watched want 3 got ' + JSON.stringify(r.dir_watch))
    for (let i = 0; i < 10; i++)
      Fs.writeFileSync(Path.join(work, 'live', 'sub', 'burst-' + i + '.txt'), 'b' + i + '\n', 'utf8')
    Fs.writeFileSync(Path.join(work, 'live', 'sub', 'child.txt'), 'child-longer-content\n', 'utf8')
    Fs.mkdirSync(Path.join(work, 'live', 'sub', 'deep'))
    Fs.writeFileSync(Path.join(work, 'live', 'sub', 'deep', 'deep.txt'), 'deep\n', 'utf8')
    Fs.renameSync(Path.join(work, 'live', 'sub', 'burst-9.txt'), Path.join(work, 'live', 'sub', 'burst-renamed.txt'))
    Fs.rmSync(Path.join(work, 'live', 'sub', 'burst-8.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === subID && v.listing &&
        v.listing.entries.some(x => x.name === 'burst-0.txt') &&
        v.listing.entries.some(x => x.name === 'burst-renamed.txt') &&
        v.listing.entries.every(x => x.name !== 'burst-9.txt' && x.name !== 'burst-8.txt')),
      'nested burst coalesced dir-watch event', 2500)
    const subListing = viewListing(ev, subID)
    const parentListing = viewListing(ev, liveID)

    check(subListing.invalidation.mode === 'watch' &&
          subListing.invalidation.revision === subListing.revision &&
          subListing.entries.some(x => x.name === 'deep' && x.kind === 'dir') &&
          parentListing.marks.includes('live/keep.txt') &&
          parentListing.selection && parentListing.selection.path === 'live/keep.txt',
          'burst listing/preserve mismatch: sub=' + JSON.stringify(subListing).slice(0, 300) +
          ' parent=' + JSON.stringify(parentListing).slice(0, 300))
    seq = ev.seq
    const afterBurst = svc.events.length

    await sleep(interval * 2 + 60)
    r = await svc.request({ v: 1, id: 'after-burst', op: 'view' })
    check(r.seq === seq && svc.events.length === afterBurst,
          'nested burst emitted extra seq bump/event: seq=' + r.seq + ' want=' + seq +
          ' events=' + svc.events.length + ' want=' + afterBurst)

    // Closing panes decrements status to match the attached listings only.
    r = await svc.request({ v: 1, id: 'close-sub', op: 'pane', action: 'close', view: subID })
    check(r.ok === true, 'close sub pane failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'close-closed2', op: 'pane', action: 'close', view: closedID })
    check(r.ok === true, 'close closed pane again failed')
    seq = r.seq
    r = await status(svc, 'st6')
    check(r.dir_watch.watched === 1, 'watched want 1 after closes got ' + JSON.stringify(r.dir_watch))

    // Reveal navigates the open Dir view and re-arms watching on the new path.
    r = await svc.request({
      v: 1, id: 'reveal-live', op: 'dir', view: liveID,
      action: 'reveal', path: 'live/sub/child.txt', base_seq: seq,
    })
    check(r.ok === true && r.path === 'live/sub' && r.view_id === liveID &&
          viewListing(r, liveID).path === 'live/sub' &&
          viewListing(r, liveID).selection &&
          viewListing(r, liveID).selection.path === 'live/sub/child.txt',
          'reveal live failed: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    Fs.writeFileSync(Path.join(work, 'live', 'sub', 'revealed.txt'), 'revealed\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' &&
      e.view.views.some(v => v.id === liveID && v.listing && v.listing.path === 'live/sub' &&
        v.listing.entries.some(x => x.name === 'revealed.txt')),
      'revealed path dir-watch event', 2500)
    seq = ev.seq

    // Split keeps the listing attached in both panes; closing the duplicate
    // split pane leaves the other pane's live view attached and watching.
    const paneBefore = r.view.layout.root.id

    check(r.view.layout.root.kind === 'pane', 'expected single pane before split')
    r = await svc.request({ v: 1, id: 'split-live', op: 'pane', action: 'split', view: liveID, orientation: 'vertical' })
    const splitPane = r.pane
    check(r.ok === true && splitPane && splitPane !== paneBefore,
          'split live failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await status(svc, 'st7')
    check(r.dir_watch.watched === 1, 'split duplicate view watched count mismatch: ' + JSON.stringify(r.dir_watch))
    Fs.writeFileSync(Path.join(work, 'live', 'sub', 'split.txt'), 'split\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' &&
      e.view.views.some(v => v.id === liveID && v.listing &&
        v.listing.entries.some(x => x.name === 'split.txt')),
      'split-attached dir-watch event', 2500)
    seq = ev.seq

    r = await svc.request({ v: 1, id: 'close-split-pane', op: 'pane', action: 'close', view: liveID, base_seq: seq })
    check(r.ok === true && r.closed_pane === splitPane && r.pane === paneBefore,
          'close split duplicate pane failed: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await status(svc, 'st8')
    check(r.dir_watch.watched === 1, 'view still attached in other pane should stay watched: ' + JSON.stringify(r.dir_watch))
    Fs.writeFileSync(Path.join(work, 'live', 'sub', 'still-attached.txt'), 'still\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' &&
      e.view.views.some(v => v.id === liveID && v.listing &&
        v.listing.entries.some(x => x.name === 'still-attached.txt')),
      'remaining-pane dir-watch event', 2500)
    seq = ev.seq

    r = await svc.request({ v: 1, id: 'focus-old', op: 'pane', action: 'focus', pane: paneBefore })
    check(r.ok === true, 'focus old pane failed')
    seq = r.seq
    // Removed tab close is a structured unsupported no-op; the no-bar live
    // Dir view/watcher stays attached and responsive.
    r = await svc.request({ v: 1, id: 'close-last', op: 'tab', action: 'close', view: liveID })
    check(r.ok === false && r.code === 'unsupported' && r.reason === 'tabs_removed' &&
          r.no_mutation === true && r.seq === seq,
          'removed tab close mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request({ v: 1, id: 'view-after-tab', op: 'view' })
    check(r.ok === true && r.view.layout.tab_bar_hidden === true &&
          r.view.layout.tabs.length === 1 && r.seq === seq,
          'no-bar live layout mismatch: ' + JSON.stringify(r.view.layout).slice(0, 300))
    r = await status(svc, 'st9')
    check(r.dir_watch.watched === 1, 'live Dir view stopped watching: ' + JSON.stringify(r.dir_watch))

    Fs.writeFileSync(Path.join(work, 'live', 'sub', 'after-close.txt'), 'after\n', 'utf8')
    const hiddenEv = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' &&
      e.view.views.some(v => v.id === liveID && v.listing &&
        v.listing.entries.some(x => x.name === 'after-close.txt')),
      'hidden-bar live Dir watch event', 2500)
    check(hiddenEv.view.layout.tab_bar_hidden === true &&
          hiddenEv.view.layout.tabs.length === 1,
          'hidden-bar live event lost tab_bar_hidden/live tab')
    seq = hiddenEv.seq

    r = await svc.request({ v: 1, id: 'quit', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'quit failed: ' + JSON.stringify(r).slice(0, 300))
    const exit = await svc.waitExit()

    check(exit.code === 0, 'scope stdio exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-scope-check: PASS stdio closed/reopen/reveal/split/status/coalesce/preserve/quit')
}

async function testDisabled(root) {
  const work = Path.join(root, 'disabled-work')

  writeWork(work)
  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '0',
  ])

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'disabled hello failed')
    r = await status(svc, 'st0')
    check(r.dir_watch.enabled === false && r.dir_watch.interval_ms === 0 &&
          r.dir_watch.watched === 0,
          'disabled status mismatch: ' + JSON.stringify(r.dir_watch))
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: 'live' })
    check(r.ok === true && r.view_id, 'disabled open-dir failed')
    const liveID = r.view_id
    let seq = r.seq

    r = await status(svc, 'st1')
    check(r.dir_watch.watched === 0, 'disabled watched want 0 got ' + JSON.stringify(r.dir_watch))
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'disabled subscribe failed')
    const before = svc.events.length

    Fs.writeFileSync(Path.join(work, 'live', 'nowatch.txt'), 'x\n', 'utf8')
    await sleep(180)
    r = await svc.request({ v: 1, id: 'v0', op: 'view' })
    check(r.seq === seq && svc.events.length === before &&
          viewListing(r, liveID).entries.every(e => e.name !== 'nowatch.txt'),
          'interval 0 watcher emitted/refreshed unexpectedly')
    r = await svc.request({ v: 1, id: 'refresh', op: 'dir', view: liveID, action: 'refresh', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          viewListing(r, liveID).entries.some(e => e.name === 'nowatch.txt') &&
          viewListing(r, liveID).invalidation.mode === 'refresh',
          'interval 0 explicit refresh mismatch')
    r = await svc.request({ v: 1, id: 'quit', op: 'quit' })
    check(r.ok === true, 'disabled quit failed')
    const exit = await svc.waitExit()

    check(exit.code === 0, 'disabled exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-scope-check: PASS interval 0 disabled quiet/refresh/quit')
}

async function startSocketService(root, name, args = []) {
  const base = Path.join(root, name)
  const runtime = Path.join(base, 'runtime')
  const work = Path.join(base, 'work')
  const contextID = 'ctx-' + name

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  writeWork(work)
  const child = spawn(binary, [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', contextID, '--role', 'command', ...args,
  ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stderr = ''

  child.stderr.setEncoding('utf8')
  child.stderr.on('data', c => { stderr += c })
  const exitInfo = { info: null, promise: null }

  exitInfo.promise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitInfo.info = { code, signal }
      resolve(exitInfo.info)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const pidPath = Path.join(runtime, 'service.pid')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return {
    runtime, work, child, socketPath, tokenPath, pidPath, token,
    stderr: () => stderr, exitInfo,
  }
}

async function testSocket(root) {
  const interval = 50
  const ctx = await startSocketService(root, 'scope-socket', [ '--dir-watch-interval', String(interval) ])
  const c = new SocketClient(ctx.socketPath)
  let killed = false

  try {
    await c.connect()
    let r = await c.request({
      v: 1, id: 'h', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: 'command', token: ctx.token,
    })

    check(r.ok === true, 'socket hello failed: ' + JSON.stringify(r).slice(0, 300))
    check(Array.isArray(r.capabilities) && r.capabilities.includes('dir-watch'),
          'socket hello missing dir-watch capability')
    let startupSeedID = ''
    {
      const sv = await c.request({ v: 1, id: 'startup-view', op: 'view' })
      const startup = sv && sv.view && sv.view.views &&
        sv.view.views.find(e => e.kind === 'listing' && e.listing)
      if (startup) {
        const seed = await c.request({ v: 1, id: 'startup-seed', op: 'open-file', path: 'live/keep.txt' })
        check(seed.ok === true, 'startup seed open failed: ' + JSON.stringify(seed).slice(0, 200))
        startupSeedID = seed.view_id || ''
        const cl = await c.request({
          v: 1, id: 'startup-close', op: 'close-buffer', view: startup.id,
        })
        check(cl.ok === true, 'startup close failed: ' + JSON.stringify(cl).slice(0, 200))
      }
    }
    r = await status(c, 'st0')
    check(r.dir_watch.enabled === true && r.dir_watch.interval_ms === interval &&
          r.dir_watch.watched === 0,
          'socket initial dir_watch mismatch: ' + JSON.stringify(r.dir_watch))
    r = await c.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: 'live' })
    check(r.ok === true && r.view_id, 'socket open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const liveID = r.view_id
    let seq = r.seq
    if (startupSeedID) {
      r = await c.request({ v: 1, id: 'startup-seed-close', op: 'close-buffer', view: startupSeedID })
      check(r.ok === true, 'socket startup seed close failed: ' + JSON.stringify(r).slice(0, 200))
      seq = r.seq
    }

    r = await status(c, 'st1')
    check(r.dir_watch.watched === 1, 'socket watched want 1 got ' + JSON.stringify(r.dir_watch))
    r = await c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'socket subscribe failed')
    Fs.writeFileSync(Path.join(ctx.work, 'live', 'sock.txt'), 'SOCKET-DIR-WATCH-SECRET\n', 'utf8')
    const ev = await c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === liveID && v.listing &&
        v.listing.entries.some(x => x.name === 'sock.txt')),
      'socket dir-watch event', 2500)

    check(viewListing(ev, liveID).invalidation.mode === 'watch',
          'socket watch invalidation mismatch')
    seq = ev.seq

    // Removed tab close is a structured unsupported no-op; the no-bar live
    // Dir view/watcher stays attached and responsive.
    r = await c.request({ v: 1, id: 'close', op: 'tab', action: 'close', view: liveID })
    check(r.ok === false && r.code === 'unsupported' && r.reason === 'tabs_removed' &&
          r.no_mutation === true && r.seq === seq,
          'socket removed tab close mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await status(c, 'st2')
    check(r.dir_watch.watched === 1, 'socket live Dir view stopped watching: ' + JSON.stringify(r.dir_watch))

    Fs.writeFileSync(Path.join(ctx.work, 'live', 'ignored.txt'), 'IGNORED-SOCKET-SECRET\n', 'utf8')
    const hiddenEv = await c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === liveID && v.listing &&
        v.listing.entries.some(x => x.name === 'ignored.txt')),
      'socket hidden-bar Dir watch event', 2500)
    check(hiddenEv.view.layout.tab_bar_hidden === true &&
          hiddenEv.view.layout.tabs.length === 1,
          'socket no-bar live event lost hidden state')
    seq = hiddenEv.seq

    r = await c.request({ v: 1, id: 'reopen', op: 'open-dir', base: 'workspace', path: 'live' })
    check(r.ok === true && r.view_id === liveID, 'socket reopen failed')
    r = await status(c, 'st3')
    check(r.dir_watch.watched === 1, 'socket reopen not watched: ' + JSON.stringify(r.dir_watch))

    const textBefore = [ ...c.allRaw, ctx.stderr() ].join('\n')

    check(textBefore.includes(ctx.token) === false, 'capability token leaked in socket output')
    check(textBefore.includes('SOCKET-DIR-WATCH-SECRET') === false &&
          textBefore.includes('IGNORED-SOCKET-SECRET') === false,
          'file content leaked in socket output')
    killed = true
    ctx.child.kill('SIGTERM')
    const exit = await raceTimeout(ctx.exitInfo.promise, 5000, () => fail('timeout waiting for socket SIGTERM shutdown'))

    check(exit.code === 0, 'socket SIGTERM exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath), 'socket not removed on SIGTERM')
    check(!Fs.existsSync(ctx.tokenPath), 'token not removed on SIGTERM')
    check(!Fs.existsSync(ctx.pidPath), 'pid file not removed on SIGTERM')
    const allText = [ ...c.allRaw, ctx.stderr() ].join('\n')

    check(allText.includes(ctx.token) === false, 'capability token leaked after shutdown')
    c.destroy()
  }
  catch (err) {
    c.destroy()
    if (!killed && !ctx.exitInfo.info)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-scope-check: PASS socket scope/status/token-nonleak/SIGTERM cleanup')
}

async function main() {
  const root = tempRoot('all')

  try {
    await testStdioScope(root)
    await testDisabled(root)
    await testSocket(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('dir-watch-scope-check: PASS all M6-T8 Dir watcher scope checks')
}

main().catch(err => {
  console.error('dir-watch-scope-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
