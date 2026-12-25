#!/usr/bin/env node

// M6-T18 Dir watcher stale-marks acceptance check: pane-attached watcher
// refreshes prune marks whose paths vanished out of band (exact file/dir and
// descendants), normalize remaining marks workspace-relative/sorted/unique,
// preserve valid marks and selection through unrelated ticks, never remap
// out-of-band renames (delete+create prunes the stale mark), avoid seq bumps
// on quiet ticks, keep closed views unwatched but normalize marks on reopen,
// keep valid marks through restore, stay disabled at interval 0, and keep the
// socket token/secret out of output with clean shutdown.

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
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-watch-marks-' + name + '-'))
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

function sortedMarks(value) {
  return [ ...value ].sort().join(',')
}

function checkNormalizedMarks(marks, label) {
  check(Array.isArray(marks), label + ': marks not an array: ' + JSON.stringify(marks))
  check(marks.join(',') === sortedMarks(marks), label + ': marks not sorted: ' + JSON.stringify(marks))
  check(new Set(marks).size === marks.length, label + ': marks not unique: ' + JSON.stringify(marks))
  for (const m of marks)
    check(m !== '.' && m.startsWith('/') == false && m.includes('/../') == false &&
          m.startsWith('../') == false, label + ': mark not workspace-relative: ' + m)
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

async function markPath(client, id, viewID, path, seq) {
  const r = await client.request({
    v: 1, id, op: 'dir', view: viewID, action: 'mark', path, base_seq: seq,
  })

  check(r.ok === true && r.seq === seq + 1,
        id + ' mark failed: ' + JSON.stringify(r).slice(0, 300))
  checkNormalizedMarks(r.marks, id)
  return r
}

async function testStdioWatcherMarks(root) {
  const work = Path.join(root, 'marks-work')
  const interval = 50

  Fs.mkdirSync(Path.join(work, 'live', 'dir'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'live', 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'live', 'keep.txt'), 'WATCH-MARKS-SECRET\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'live', 'del.txt'), 'del\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'live', 'dir', 'child.txt'), 'child\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'live', 'sub', 'deep.txt'), 'deep\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'live', 'rename-old.txt'), 'old\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'unrelated.txt'), 'unrelated\n', 'utf8')

  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', String(interval),
  ])

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'marks hello failed: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'open-dir root failed: ' + JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let seq = r.seq
    r = await status(svc, 'st0')
    check(r.dir_watch.enabled === true && r.dir_watch.interval_ms === interval &&
          r.dir_watch.watched === 1,
          'initial status mismatch: ' + JSON.stringify(r.dir_watch))

    for (const [ id, path ] of [
      [ 'm-keep', 'live/keep.txt' ],
      [ 'm-del', 'live/del.txt' ],
      [ 'm-dir', 'live/dir' ],
      [ 'm-child', 'live/dir/child.txt' ],
      [ 'm-deep', 'live/sub/deep.txt' ],
      [ 'm-rename', 'live/rename-old.txt' ],
    ]) {
      r = await markPath(svc, id, dirID, path, seq)
      seq = r.seq
    }
    const allMarks = 'live/del.txt,live/dir,live/dir/child.txt,live/keep.txt,live/rename-old.txt,live/sub/deep.txt'

    check(r.marks.join(',') === allMarks, 'initial marks mismatch: ' + JSON.stringify(r.marks))

    // Select a valid row that survives the unrelated watcher refreshes.
    let rows = viewSurface(r, dirID).rows
    const unrelIdx = rows.findIndex(row => row.kind === 'file' && row.cells[ 0 ].text === 'unrelated.txt')

    check(unrelIdx >= 0, 'unrelated.txt row missing')
    r = await svc.request({ v: 1, id: 'sel-unrel', op: 'dir', view: dirID, action: 'select', index: unrelIdx, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1, 'select unrelated failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true && r.subscriber, 'subscribe failed: ' + JSON.stringify(r).slice(0, 300))

    // Unrelated change: valid marks and selection survive, one watch update.
    Fs.writeFileSync(Path.join(work, 'live', 'unrelated.txt'), 'changed\n', 'utf8')
    let ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher',
      'unrelated watcher event', 2500)
    let listing = viewListing(ev, dirID)

    check(listing.marks.join(',') === allMarks &&
          listing.selection && listing.selection.path === 'unrelated.txt' &&
          listing.invalidation.mode === 'watch' &&
          listing.invalidation.revision === listing.revision,
          'unrelated change lost marks/selection: ' + JSON.stringify(listing).slice(0, 400))
    seq = ev.seq

    // Quiet tick: no mutation, no seq bump, no extra event.
    const quietEvents = svc.events.length

    await sleep(interval * 2 + 80)
    r = await svc.request({ v: 1, id: 'quiet', op: 'view' })
    check(r.seq === seq && svc.events.length === quietEvents &&
          viewListing(r, dirID).marks.join(',') === allMarks,
          'quiet tick bumped seq/events or changed marks: seq=' + r.seq +
          ' want=' + seq + ' events=' + svc.events.length + ' want=' + quietEvents)

    // Out-of-band delete of an exact file mark prunes only that mark.
    Fs.rmSync(Path.join(work, 'live', 'del.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'delete file watcher event', 2500)
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'live/dir,live/dir/child.txt,live/keep.txt,live/rename-old.txt,live/sub/deep.txt' &&
          listing.selection && listing.selection.path === 'unrelated.txt',
          'exact file delete mark mismatch: ' + JSON.stringify(listing.marks))
    checkNormalizedMarks(listing.marks, 'after file delete')
    seq = ev.seq

    // Out-of-band recursive delete of a marked directory prunes exact and
    // descendant-prefixed marks while preserving other valid marks.
    Fs.rmSync(Path.join(work, 'live', 'dir'), { recursive: true })
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'delete dir watcher event', 2500)
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'live/keep.txt,live/rename-old.txt,live/sub/deep.txt',
          'descendant delete marks mismatch: ' + JSON.stringify(listing.marks))
    checkNormalizedMarks(listing.marks, 'after dir delete')
    seq = ev.seq

    // Out-of-band rename is delete+create: stale old mark pruned, new path is
    // never auto-marked (deterministic non-remap watcher policy).
    Fs.renameSync(Path.join(work, 'live', 'rename-old.txt'), Path.join(work, 'live', 'rename-new.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'rename watcher event', 2500)
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'live/keep.txt,live/sub/deep.txt' &&
          listing.marks.includes('live/rename-new.txt') == false &&
          Fs.existsSync(Path.join(work, 'live', 'rename-new.txt')),
          'out-of-band rename remapped/missed marks: ' + JSON.stringify(listing.marks))
    seq = ev.seq

    // Unrelated changes after pruning still preserve the remaining marks.
    Fs.writeFileSync(Path.join(work, 'live', 'after.txt'), 'after\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'post-prune unrelated event', 2500)
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'live/keep.txt,live/sub/deep.txt',
          'valid marks lost after prune: ' + JSON.stringify(listing.marks))
    seq = ev.seq

    // Selection removed out of band clamps deterministically within rows.
    Fs.writeFileSync(Path.join(work, 'zzz.txt'), 'zzz\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'create zzz watcher event', 2500)
    seq = ev.seq
    r = await svc.request({ v: 1, id: 'view-zzz', op: 'view' })
    rows = viewSurface(r, dirID).rows
    const zzzIdx = rows.findIndex(row => row.kind === 'file' && row.cells[ 0 ].text === 'zzz.txt')

    check(zzzIdx >= 0, 'zzz.txt row missing')
    r = await svc.request({ v: 1, id: 'sel-zzz', op: 'dir', view: dirID, action: 'select', index: zzzIdx, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1, 'select zzz failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    Fs.rmSync(Path.join(work, 'zzz.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'delete selected watcher event', 2500)
    listing = viewListing(ev, dirID)
    const newRows = viewSurface(ev, dirID).rows

    check(listing.entries.every(e => e.name !== 'zzz.txt') &&
          listing.cursor >= 0 && listing.cursor < newRows.length &&
          listing.cursor === Math.min(zzzIdx, newRows.length - 1) &&
          (!listing.selection || listing.selection.path !== 'zzz.txt') &&
          listing.marks.join(',') === 'live/keep.txt,live/sub/deep.txt',
          'selection/clamp mismatch: ' + JSON.stringify(listing).slice(0, 400))
    seq = ev.seq

    const finalQuiet = svc.events.length

    await sleep(interval * 2 + 80)
    r = await svc.request({ v: 1, id: 'quiet2', op: 'view' })
    check(r.seq === seq && svc.events.length === finalQuiet,
          'final quiet tick emitted seq/events')

    const allText = [ ...svc.allRaw, svc.stderr ].join('\n')

    check(allText.includes('WATCH-MARKS-SECRET') == false, 'watcher leaked file content')

    r = await svc.request({ v: 1, id: 'quit', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'stdio quit failed: ' + JSON.stringify(r).slice(0, 300))
    const exit = await svc.waitExit()

    check(exit.code === 0, 'stdio marks quit exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-marks-check: PASS stdio prune file/dir/descendant/rename-nonremap/preserve/quiet/selection-clamp/quit')
}

async function testClosedReopen(root) {
  const work = Path.join(root, 'closed-work')
  const interval = 50

  Fs.mkdirSync(Path.join(work, 'open'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'closed', 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'open', 'o.txt'), 'open\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'closed', 'c.txt'), 'closed\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'closed', 'sub', 'c2.txt'), 'child\n', 'utf8')

  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', String(interval),
  ])

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'closed hello failed')
    r = await svc.request({ v: 1, id: 'od-open', op: 'open-dir', base: 'workspace', path: 'open' })
    check(r.ok === true && r.view_id, 'open-dir open failed')
    const openID = r.view_id
    let seq = r.seq

    r = await svc.request({ v: 1, id: 'od-closed', op: 'open-dir', base: 'workspace', path: 'closed', open_in: 'split' })
    check(r.ok === true && r.view_id, 'open-dir closed failed')
    const closedID = r.view_id
    seq = r.seq
    r = await status(svc, 'st0')
    check(r.dir_watch.watched === 2, 'watched want 2 got ' + JSON.stringify(r.dir_watch))

    r = await markPath(svc, 'mc1', closedID, 'c.txt', seq)
    seq = r.seq
    r = await markPath(svc, 'mc2', closedID, 'sub/c2.txt', seq)
    seq = r.seq
    check(r.marks.join(',') === 'closed/c.txt,closed/sub/c2.txt',
          'closed view initial marks mismatch: ' + JSON.stringify(r.marks))

    r = await svc.request({ v: 1, id: 'close-closed', op: 'pane', action: 'close', view: closedID })
    check(r.ok === true, 'close closed pane failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await status(svc, 'st1')
    check(r.dir_watch.watched === 1, 'closed tab still counted watched: ' + JSON.stringify(r.dir_watch))

    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'closed subscribe failed')
    const quietEvents = svc.events.length

    // While closed: delete a marked subtree and create an entry; the closed
    // view is not watched, refreshed, counted, or mark-normalized.
    Fs.rmSync(Path.join(work, 'closed', 'sub'), { recursive: true })
    Fs.writeFileSync(Path.join(work, 'closed', 'new.txt'), 'new while closed\n', 'utf8')
    await sleep(interval * 4 + 80)
    r = await svc.request({ v: 1, id: 'view-quiet', op: 'view' })
    check(r.seq === seq && svc.events.length === quietEvents,
          'closed view was watched/updated: seq=' + r.seq + ' want=' + seq +
          ' events=' + svc.events.length + ' want=' + quietEvents)
    const closedBefore = viewListing(r, closedID)

    check(closedBefore.entries.every(e => e.name !== 'new.txt') &&
          closedBefore.marks.join(',') === 'closed/c.txt,closed/sub/c2.txt',
          'closed view changed while detached: ' + JSON.stringify(closedBefore).slice(0, 400))

    // Reopen normalizes/prunes marks immediately (descendant mark gone, valid
    // mark kept), and the catch-up watcher tick refreshes entries once.
    r = await svc.request({ v: 1, id: 'reopen', op: 'open-dir', base: 'workspace', path: 'closed', open_in: 'split' })
    check(r.ok === true && r.view_id === closedID, 'reopen closed failed: ' + JSON.stringify(r).slice(0, 300))
    const reopened = viewListing(r, closedID)

    check(reopened.marks.join(',') === 'closed/c.txt',
          'marks not normalized on reopen: ' + JSON.stringify(reopened.marks))
    checkNormalizedMarks(reopened.marks, 'reopen')
    seq = r.seq
    r = await status(svc, 'st2')
    check(r.dir_watch.watched === 2, 'reopened view not watched: ' + JSON.stringify(r.dir_watch))

    const ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === closedID && v.listing &&
        v.listing.entries.some(x => x.name === 'new.txt')),
      'reopen catch-up watcher event', 2500)
    const caught = viewListing(ev, closedID)

    check(caught.marks.join(',') === 'closed/c.txt' &&
          caught.invalidation.mode === 'watch' &&
          viewListing(ev, openID).marks.length === 0,
          'reopen catch-up listing mismatch: ' + JSON.stringify(caught).slice(0, 400))
    seq = ev.seq

    r = await svc.request({ v: 1, id: 'quit', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'closed quit failed')
    const exit = await svc.waitExit()

    check(exit.code === 0, 'closed exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-marks-check: PASS closed view unwatched/unupdated, marks normalized on reopen')
}

async function testRestoreMarks(root) {
  const work = Path.join(root, 'restore-work')
  const restoreFile = Path.join(root, 'restore-marks.json')
  const interval = 50

  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'keep.txt'), 'keep\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'inner\n', 'utf8')
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command',
    '--dir-watch-interval', String(interval), '--restore-file', restoreFile,
  ]
  let svc = new StdioClient(args)

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'restore first hello failed')
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'restore open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    r = await markPath(svc, 'm1', dirID, 'keep.txt', seq)
    seq = r.seq
    r = await markPath(svc, 'm2', dirID, 'sub/inner.txt', seq)
    seq = r.seq
    r = await svc.request({ v: 1, id: 'save', op: 'restore-save' })
    check(r.ok === true && Fs.existsSync(restoreFile), 'restore-save failed: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request({ v: 1, id: 'q1', op: 'quit' })
    check(r.ok === true, 'restore first quit failed')
    let exit = await svc.waitExit()

    check(exit.code === 0, 'restore first exit want 0 got ' + JSON.stringify(exit))

    svc = new StdioClient(args)
    r = await svc.request(helloReq('command', 'h'))
    check(r.ok === true, 'restore second hello failed')
    r = await svc.request({ v: 1, id: 'v', op: 'view' })
    const restored = viewListing(r, dirID)

    check(restored.marks.join(',') === 'keep.txt,sub/inner.txt',
          'valid marks not kept through restore: ' + JSON.stringify(restored.marks))
    checkNormalizedMarks(restored.marks, 'restore')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'restore subscribe failed')

    Fs.writeFileSync(Path.join(work, 'after.txt'), 'after restore\n', 'utf8')
    let ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher',
      'restored watcher event', 2500)
    let listing = viewListing(ev, dirID)

    check(listing.entries.some(e => e.name === 'after.txt') &&
          listing.marks.join(',') === 'keep.txt,sub/inner.txt' &&
          listing.invalidation.mode === 'watch',
          'restored watcher refresh mismatch: ' + JSON.stringify(listing).slice(0, 400))
    seq = ev.seq

    Fs.rmSync(Path.join(work, 'sub', 'inner.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'restored prune event', 2500)
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'keep.txt',
          'restored stale mark not pruned: ' + JSON.stringify(listing.marks))
    seq = ev.seq
    r = await svc.request({ v: 1, id: 'q2', op: 'quit' })
    check(r.ok === true, 'restore second quit failed')
    exit = await svc.waitExit()
    check(exit.code === 0, 'restore second exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    if (svc)
      svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-marks-check: PASS restore keeps valid marks + watcher prunes stale one')
}

async function testDisabled(root) {
  const work = Path.join(root, 'disabled-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'keep.txt'), 'keep\n', 'utf8')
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
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'disabled open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    r = await markPath(svc, 'm1', dirID, 'keep.txt', seq)
    seq = r.seq
    check(r.marks.join(',') === 'keep.txt', 'disabled mark failed: ' + JSON.stringify(r.marks))
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'disabled subscribe failed')
    const before = svc.events.length

    Fs.rmSync(Path.join(work, 'keep.txt'))
    await sleep(220)
    r = await svc.request({ v: 1, id: 'quiet', op: 'view' })
    const listing = viewListing(r, dirID)

    check(r.seq === seq && svc.events.length === before &&
          listing.entries.some(e => e.name === 'keep.txt') &&
          listing.marks.join(',') === 'keep.txt',
          'interval 0 watcher emitted/refreshed/pruned unexpectedly: ' +
          JSON.stringify({ seq: r.seq, want: seq, events: svc.events.length, before, marks: listing.marks }))
    r = await svc.request({ v: 1, id: 'refresh', op: 'dir', view: dirID, action: 'refresh', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          viewListing(r, dirID).entries.every(e => e.name !== 'keep.txt') &&
          viewListing(r, dirID).invalidation.mode === 'refresh',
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
  console.log('dir-watch-marks-check: PASS interval 0 disabled quiet')
}

async function startSocketService(root, name, args = []) {
  const base = Path.join(root, name)
  const runtime = Path.join(base, 'runtime')
  const work = Path.join(base, 'work')
  const contextID = 'ctx-' + name

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'keep.txt'), 'SOCKET-WATCH-MARKS-SECRET\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'del.txt'), 'del\n', 'utf8')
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
  const ctx = await startSocketService(root, 'marks-socket', [ '--dir-watch-interval', String(interval) ])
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
    {
      const sv = await c.request({ v: 1, id: 'startup-view', op: 'view' })
      const startup = sv && sv.view && sv.view.views &&
        sv.view.views.find(e => e.kind === 'listing' && e.listing)
      if (startup) {
        const seed = await c.request({ v: 1, id: 'startup-seed', op: 'open-file', path: 'del.txt' })
        check(seed.ok === true, 'startup seed open failed: ' + JSON.stringify(seed).slice(0, 200))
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
    r = await c.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'socket open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let seq = r.seq

    r = await markPath(c, 'mk', dirID, 'keep.txt', seq)
    seq = r.seq
    r = await markPath(c, 'md', dirID, 'del.txt', seq)
    seq = r.seq
    check(r.marks.join(',') === 'del.txt,keep.txt', 'socket marks mismatch: ' + JSON.stringify(r.marks))
    r = await c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'socket subscribe failed')

    Fs.rmSync(Path.join(ctx.work, 'del.txt'))
    const ev = await c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === dirID && v.listing &&
        v.listing.entries.every(x => x.name !== 'del.txt')),
      'socket dir-watch prune event', 2500)
    const listing = viewListing(ev, dirID)

    check(listing.marks.join(',') === 'keep.txt' &&
          listing.invalidation.mode === 'watch',
          'socket watch prune listing mismatch: ' + JSON.stringify(listing).slice(0, 400))
    seq = ev.seq

    const allText = [ ...c.allRaw, ctx.stderr() ].join('\n')

    check(allText.includes(ctx.token) == false, 'capability token leaked in socket output')
    check(allText.includes('SOCKET-WATCH-MARKS-SECRET') == false,
          'file content leaked in socket output')

    r = await c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'socket quit failed: ' + JSON.stringify(r).slice(0, 300))
    killed = true
    const exit = await raceTimeout(ctx.exitInfo.promise, 5000, () => fail('timeout waiting for socket clean quit'))

    check(exit.code === 0, 'socket clean quit exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath), 'socket not removed on clean quit')
    check(!Fs.existsSync(ctx.tokenPath), 'token not removed on clean quit')
    check(!Fs.existsSync(ctx.pidPath), 'pid file not removed on clean quit')
    const allText2 = [ ...c.allRaw, ctx.stderr() ].join('\n')

    check(allText2.includes(ctx.token) == false, 'capability token leaked after shutdown')
    check(allText2.includes('SOCKET-WATCH-MARKS-SECRET') == false,
          'file content leaked after shutdown')
    c.destroy()
  }
  catch (err) {
    c.destroy()
    if (!killed && !ctx.exitInfo.info)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-watch-marks-check: PASS socket prune/token+secret non-leak/clean quit')
}

async function main() {
  const root = tempRoot('all')

  try {
    await testStdioWatcherMarks(root)
    await testClosedReopen(root)
    await testRestoreMarks(root)
    await testDisabled(root)
    await testSocket(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('dir-watch-marks-check: PASS all M6-T18 Dir watcher stale-marks checks')
}

main().catch(err => {
  console.error('dir-watch-marks-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
