#!/usr/bin/env node

// M5-T1 Dir acceptance check: live filesystem watcher over stdio + socket,
// workspace-confined dir create/mkdir/rename/delete/copy/mark/clear-marks/
// reveal, structured denials, stale base_seq no-op, read-only denial, canonical
// state/frame unchanged, path attempts outside --work, no token/secret leak, clean shutdown.

import { spawn, spawnSync } from './test-spawn.mjs'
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
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-check-' + name + '-'))
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)
  check(v && v.listing, 'missing listing view ' + viewID + ': ' + JSON.stringify(response).slice(0, 300))
  return v.listing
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
    this.onLine = streams.onLine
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
    this.onLine = streams.onLine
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
    super({ stdout: child.stdout, onLine: null })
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
    const holder = { stdout: { setEncoding() {}, on() {} }, onLine: null }

    super(holder)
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

function writeWork(work) {
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'), 'package parser\n\nfunc parse() {}\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'notes\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'util.go'), 'package util\n', 'utf8')
}

function helloReq(role = 'edit', id = 'h') {
  return { v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role }
}

function testFlagValidation() {
  for (const bad of [ '-1', 'abc', '12.5' ]) {
    const r = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--dir-watch-interval', bad,
    ], { encoding: 'utf8' })

    check(r.status === 2, '--dir-watch-interval ' + bad + ' want exit 2 got ' + r.status)
  }
  const r = spawnSync(binary, [
    '--protocol', 'stdio', '--protocol-version', '0',
    '--dir-watch-interval', '10',
  ], { encoding: 'utf8' })

  check(r.status === 2, 'v0 --dir-watch-interval want exit 2 got ' + r.status)
  const help = spawnSync(binary, [ '--help' ], { encoding: 'utf8' })

  check(help.status === 0 && help.stdout.includes('--dir-watch-interval'),
        'usage does not mention --dir-watch-interval')
  console.log('dir-check: PASS flag validation/usage')
}

async function testStdioWatcher(root) {
  const work = Path.join(root, 'work')

  writeWork(work)
  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '50',
  ])

  try {
    const hello = await svc.request(helloReq('command', 'h'))

    check(hello.ok === true && Array.isArray(hello.capabilities) &&
          hello.capabilities.includes('dir-watch'),
          'hello capability dir-watch missing: ' + JSON.stringify(hello.capabilities))
    let r = await svc.request({ v: 1, id: 'st0', op: 'lifecycle', action: 'status' })

    check(r.ok === true && r.dir_watch && r.dir_watch.enabled === true &&
          r.dir_watch.interval_ms === 50 && r.dir_watch.watched === 0,
          'status dir_watch mismatch: ' + JSON.stringify(r.dir_watch))
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', path: '.' })
    check(r.ok === true && r.view_id, 'open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const dirViewID = r.view_id
    let seq = r.seq
    let listing = viewListing(r, dirViewID)
    let revision = listing.revision

    check(listing.invalidation.mode === 'refresh' &&
          listing.invalidation.revision === listing.revision,
          'initial invalidation mismatch: ' + JSON.stringify(listing.invalidation))
    {
      const expect = (name, isDir) => {
        const le = listing.entries.find(e => e.name === name)
        const st = Fs.statSync(Path.join(work, name))

        check(le && le.mode === st.mode && le.uid === st.uid && le.gid === st.gid &&
              typeof le.user === 'string' && le.user.length > 0 &&
              typeof le.group === 'string' && le.group.length > 0 &&
              le.mtime > 0 && le.size === st.size &&
              ((le.mode & 0o170000) === 0o040000) === isDir,
              'listing metadata mismatch for ' + name + ': ' + JSON.stringify(le))
      }

      expect('sub', true)
      expect('parser.go', false)
    }
    r = await svc.request({ v: 1, id: 'st1', op: 'lifecycle', action: 'status' })
    check(r.dir_watch.watched === 1, 'status watched want 1 got ' + JSON.stringify(r.dir_watch))

    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true && r.subscriber, 'subscribe failed: ' + JSON.stringify(r))

    // External create -> one dir-watch update with audit, revision, watch mode.
    Fs.writeFileSync(Path.join(work, 'watched.txt'), 'one\n', 'utf8')
    let ev = await svc.waitEvent(e => e.seq === seq + 1 &&
      e.audit && e.audit.source === 'dir-watch' && e.audit.actor === 'watcher',
      'dir-watch create event')
    listing = viewListing(ev, dirViewID)
    check(listing.entries.some(e => e.name === 'watched.txt') &&
          listing.revision > revision &&
          listing.invalidation.mode === 'watch' &&
          listing.invalidation.revision === listing.revision,
          'watch create listing mismatch: ' + JSON.stringify(listing))
    seq = ev.seq
    revision = listing.revision

    // No change -> no seq bump/event.
    const eventCount = svc.events.length
    await sleep(220)
    r = await svc.request({ v: 1, id: 'v-nc', op: 'view' })
    check(r.seq === seq && svc.events.length === eventCount,
          'no-change tick emitted event/seq: seq=' + r.seq + ' events=' + svc.events.length)

    // Modify content/size -> watch update.
    Fs.writeFileSync(Path.join(work, 'watched.txt'), 'one-two-three\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'dir-watch modify event')
    listing = viewListing(ev, dirViewID)
    const sizeNow = Fs.statSync(Path.join(work, 'watched.txt')).size

    check(listing.entries.find(e => e.name === 'watched.txt').size === sizeNow &&
          listing.revision > revision, 'watch modify size mismatch')
    seq = ev.seq
    revision = listing.revision

    // Rename external -> old gone/new present.
    Fs.renameSync(Path.join(work, 'watched.txt'), Path.join(work, 'renamed.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'dir-watch rename event')
    listing = viewListing(ev, dirViewID)
    check(listing.entries.some(e => e.name === 'renamed.txt') &&
          listing.entries.every(e => e.name !== 'watched.txt'),
          'watch rename mismatch')
    seq = ev.seq
    revision = listing.revision

    // Delete external -> gone.
    Fs.rmSync(Path.join(work, 'renamed.txt'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'dir-watch delete event')
    listing = viewListing(ev, dirViewID)
    check(listing.entries.every(e => e.name !== 'renamed.txt'), 'watch delete mismatch')
    seq = ev.seq
    revision = listing.revision

    // Preserve sort/filter/marks/selection; select parser.go by path first.
    r = await svc.request({ v: 1, id: 'sort', op: 'dir', action: 'sort', value: 'size', base_seq: seq })
    check(r.ok === true, 'sort failed'); seq = r.seq
    r = await svc.request({ v: 1, id: 'filter', op: 'dir', action: 'filter', value: 'go', base_seq: seq })
    check(r.ok === true, 'filter failed'); seq = r.seq
    r = await svc.request({ v: 1, id: 'mark', op: 'dir', action: 'mark', path: 'parser.go', base_seq: seq })
    check(r.ok === true && r.marks.includes('parser.go'), 'mark parser.go failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    listing = viewListing(r, dirViewID)
    const rows = r.view.views.find(v => v.id === dirViewID).rows
    const parserIdx = rows.findIndex(row => row.kind === 'file' && row.cells[ 0 ].text === 'parser.go')

    check(parserIdx >= 0, 'parser.go row missing')
    r = await svc.request({ v: 1, id: 'select', op: 'dir', action: 'select', index: parserIdx, base_seq: seq })
    check(r.ok === true, 'select parser.go failed'); seq = r.seq

    Fs.writeFileSync(Path.join(work, 'zznew.go'), 'package zz\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'dir-watch preserve event')
    listing = viewListing(ev, dirViewID)
    check(listing.sort === 'size-asc' && listing.filter === 'go' &&
          listing.marks.includes('parser.go') &&
          listing.selection && listing.selection.path === 'parser.go' &&
          listing.entries.some(e => e.name === 'zznew.go'),
          'watch did not preserve state: ' + JSON.stringify(listing))
    seq = ev.seq

    // Selection removed externally -> cursor clamps to valid range.
    r = await svc.request({ v: 1, id: 'sort2', op: 'dir', action: 'sort', value: 'name', base_seq: seq })
    seq = r.seq
    r = await svc.request({ v: 1, id: 'filter2', op: 'dir', action: 'filter', value: '', base_seq: seq })
    seq = r.seq
    r = await svc.request({ v: 1, id: 'view2', op: 'view' })
    const rows2 = r.view.views.find(v => v.id === dirViewID).rows
    const zzIdx = rows2.findIndex(row => row.kind === 'file' && row.cells[ 0 ].text === 'zznew.go')

    check(zzIdx >= 0, 'zznew.go row missing')
    r = await svc.request({ v: 1, id: 'sel2', op: 'dir', action: 'select', index: zzIdx, base_seq: seq })
    seq = r.seq
    Fs.rmSync(Path.join(work, 'zznew.go'))
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'dir-watch clamp event')
    listing = viewListing(ev, dirViewID)
    const newRows = ev.view.views.find(v => v.id === dirViewID).rows

    check(listing.entries.every(e => e.name !== 'zznew.go') &&
          listing.cursor >= 0 && listing.cursor < newRows.length &&
          (!listing.selection || listing.selection.path !== 'zznew.go'),
          'watch cursor clamp mismatch: ' + JSON.stringify(listing))
    seq = ev.seq
    revision = listing.revision

    // Nested change in the displayed directory is detected.
    Fs.writeFileSync(Path.join(work, 'sub', 'nested.txt'), 'nested\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'dir-watch nested event')
    listing = viewListing(ev, dirViewID)
    check(listing.entries.some(e => e.name === 'sub' && e.kind === 'dir'),
          'nested change lost sub entry')
    seq = ev.seq

    // Graceful on deleted watched directory.
    Fs.mkdirSync(Path.join(work, 'ephemeral'))
    Fs.writeFileSync(Path.join(work, 'ephemeral', 'x.txt'), 'x\n', 'utf8')
    r = await svc.request({ v: 1, id: 'odel', op: 'open-dir', path: 'ephemeral', base_seq: seq })
    check(r.ok === true && r.view_id, 'open-dir ephemeral failed: ' + JSON.stringify(r).slice(0, 300))
    const ephID = r.view_id

    seq = r.seq
    Fs.rmSync(Path.join(work, 'ephemeral'), { recursive: true })
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' &&
      e.view.views.some(v => v.id === ephID && v.listing && v.listing.entries.length === 0),
      'dir-watch deleted watched dir event')
    seq = ev.seq
    r = await svc.request({ v: 1, id: 'alive', op: 'view' })
    check(r.ok === true && r.seq === seq, 'service unhealthy after watched dir delete')

    svc.endStdin()
    const exit = await svc.waitExit()
    check(exit.code === 0, 'stdio watcher exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-check: PASS stdio live watcher create/modify/rename/delete/preserve/clamp/nested/deleted-dir/audit/quiet/shutdown')
}

async function testStdioWatchDisabled(root) {
  const work = Path.join(root, 'work')

  writeWork(work)
  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '0',
  ])

  try {
    let r = await svc.request(helloReq('command'))
    check(r.ok === true, 'hello failed')
    r = await svc.request({ v: 1, id: 'st', op: 'lifecycle', action: 'status' })
    check(r.dir_watch && r.dir_watch.enabled === false && r.dir_watch.interval_ms === 0 &&
          r.dir_watch.watched === 0,
          'disabled dir_watch status mismatch: ' + JSON.stringify(r.dir_watch))
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', path: '.' })
    const dirViewID = r.view_id
    let seq = r.seq
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    const before = svc.events.length

    Fs.writeFileSync(Path.join(work, 'nowatch.txt'), 'x\n', 'utf8')
    await sleep(250)
    r = await svc.request({ v: 1, id: 'v0', op: 'view' })
    check(r.seq === seq && svc.events.length === before &&
          viewListing(r, dirViewID).entries.every(e => e.name !== 'nowatch.txt'),
          'disabled watcher emitted/refreshed unexpectedly')
    r = await svc.request({ v: 1, id: 'rf', op: 'dir', action: 'refresh', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          viewListing(r, dirViewID).entries.some(e => e.name === 'nowatch.txt') &&
          viewListing(r, dirViewID).invalidation.mode === 'refresh',
          'explicit refresh failed/disabled mismatch')
    svc.endStdin()
    const exit = await svc.waitExit()
    check(exit.code === 0, 'disabled service exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-check: PASS watcher disabled (interval 0) + explicit refresh')
}

async function testStdioOps(root) {
  const work = Path.join(root, 'work')
  const outside = Path.join(root, 'outside')

  writeWork(work)
  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-SECRET\n', 'utf8')
  Fs.symlinkSync(outside, Path.join(work, 'escape-link'))
  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '0',
  ])

  try {
    let r = await svc.request(helloReq('command'))

    check(r.ok === true, 'hello failed')
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', path: '.' })
    const dirViewID = r.view_id
    let seq = r.seq
    r = await svc.request({ v: 1, id: 's0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame

    const expectErr = async (id, fields, code, absentPath) => {
      const beforeSeq = seq
      const res = await svc.request({ v: 1, id, op: 'dir', ...fields })

      check(res.ok === false && res.code === code,
            id + ' want code ' + code + ' got ' + JSON.stringify(res).slice(0, 300))
      check(res.seq === beforeSeq, id + ' error bumped seq')
      if (absentPath)
        check(!Fs.existsSync(absentPath), id + ' created/quoted path ' + absentPath)
    }

    // create
    r = await svc.request({ v: 1, id: 'create', op: 'dir', action: 'create', name: 'created.txt', content: 'hello\n', base_seq: seq })
    check(r.ok === true && r.target === 'created.txt' && r.seq === seq + 1 &&
          Fs.readFileSync(Path.join(work, 'created.txt'), 'utf8') === 'hello\n' &&
          viewListing(r, dirViewID).entries.some(e => e.name === 'created.txt') &&
          viewListing(r, dirViewID).selection.path === 'created.txt',
          'create failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    await expectErr('create-exists', { action: 'create', name: 'created.txt', base_seq: seq },
                    'already_exists', null)
    r = await svc.request({ v: 1, id: 'create2', op: 'dir', action: 'create', path: 'empty.txt', base_seq: seq })
    check(r.ok === true && r.target === 'empty.txt' &&
          Fs.readFileSync(Path.join(work, 'empty.txt'), 'utf8') === '',
          'create default empty failed')
    seq = r.seq

    // mkdir
    r = await svc.request({ v: 1, id: 'mkdir', op: 'dir', action: 'mkdir', name: 'newdir', base_seq: seq })
    check(r.ok === true && r.target === 'newdir' && Fs.statSync(Path.join(work, 'newdir')).isDirectory() &&
          viewListing(r, dirViewID).selection.path === 'newdir',
          'mkdir failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    await expectErr('mkdir-exists', { action: 'mkdir', name: 'newdir', base_seq: seq },
                    'already_exists', null)

    // rename
    r = await svc.request({ v: 1, id: 'rename', op: 'dir', action: 'rename', from: 'created.txt', to: 'renamed.txt', base_seq: seq })
    check(r.ok === true && r.target === 'renamed.txt' &&
          !Fs.existsSync(Path.join(work, 'created.txt')) &&
          Fs.readFileSync(Path.join(work, 'renamed.txt'), 'utf8') === 'hello\n' &&
          viewListing(r, dirViewID).selection.path === 'renamed.txt',
          'rename failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    await expectErr('rename-missing', { action: 'rename', from: 'missing.txt', to: 'x.txt', base_seq: seq },
                    'not_found', Path.join(work, 'x.txt'))
    await expectErr('rename-exists', { action: 'rename', from: 'renamed.txt', to: 'notes.txt', base_seq: seq },
                    'already_exists', null)
    await expectErr('rename-no-to', { action: 'rename', from: 'renamed.txt', base_seq: seq },
                    'invalid_request', null)

    // copy file bytes/mode
    Fs.chmodSync(Path.join(work, 'renamed.txt'), 0o640)
    r = await svc.request({ v: 1, id: 'copy', op: 'dir', action: 'copy', from: 'renamed.txt', to: 'copy.txt', base_seq: seq })
    const copyMode = Fs.statSync(Path.join(work, 'copy.txt')).mode & 0o777

    check(r.ok === true && r.target === 'copy.txt' &&
          Fs.readFileSync(Path.join(work, 'copy.txt'), 'utf8') === 'hello\n' &&
          copyMode === 0o640 &&
          viewListing(r, dirViewID).selection.path === 'copy.txt',
          'copy file failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    await expectErr('copy-exists', { action: 'copy', from: 'renamed.txt', to: 'copy.txt', base_seq: seq },
                    'already_exists', null)
    await expectErr('copy-missing', { action: 'copy', from: 'nope.txt', to: 'nope2.txt', base_seq: seq },
                    'not_found', Path.join(work, 'nope2.txt'))
    await expectErr('copy-dir-norec', { action: 'copy', from: 'newdir', to: 'newdir2', base_seq: seq },
                    'invalid_request', Path.join(work, 'newdir2'))

    // recursive directory copy
    r = await svc.request({ v: 1, id: 'mkinner', op: 'dir', action: 'create', path: 'newdir/inner.txt', content: 'inner\n', base_seq: seq })
    check(r.ok === true && r.target === 'newdir/inner.txt', 'create nested failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'copydir', op: 'dir', action: 'copy', from: 'newdir', to: 'newdir2', recursive: true, base_seq: seq })
    check(r.ok === true && r.target === 'newdir2' &&
          Fs.readFileSync(Path.join(work, 'newdir2', 'inner.txt'), 'utf8') === 'inner\n',
          'copy recursive failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // delete
    r = await svc.request({ v: 1, id: 'del', op: 'dir', action: 'delete', path: 'copy.txt', base_seq: seq })
    check(r.ok === true && r.target === 'copy.txt' && !Fs.existsSync(Path.join(work, 'copy.txt')), 'delete failed')
    seq = r.seq
    await expectErr('del-missing', { action: 'delete', path: 'copy.txt', base_seq: seq }, 'not_found', null)
    await expectErr('del-nonempty', { action: 'delete', path: 'newdir', base_seq: seq }, 'not_empty', null)
    r = await svc.request({ v: 1, id: 'delrec', op: 'dir', action: 'delete', path: 'newdir', recursive: true, base_seq: seq })
    check(r.ok === true && !Fs.existsSync(Path.join(work, 'newdir')), 'recursive delete failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'delrec2', op: 'dir', action: 'delete', path: 'newdir2', recursive: true, base_seq: seq })
    check(r.ok === true && !Fs.existsSync(Path.join(work, 'newdir2')), 'recursive dir copy delete failed')
    seq = r.seq

    // Path attempts: base targets and control bytes stay invalid; ordinary
    // outside-workspace paths (traversal, absolute, symlink target) are sent
    // to the OS and report OS truth.
    await expectErr('del-root', { action: 'delete', path: '.', base_seq: seq }, 'invalid_path', null)
    await expectErr('del-root2', { action: 'delete', path: '..', base_seq: seq }, 'not_empty', null)
    await expectErr('create-ctrl', { action: 'create', name: 'bad\nname', base_seq: seq }, 'invalid_path', null)
    await expectErr('create-nul', { action: 'create', name: 'bad\u0000name', base_seq: seq }, 'invalid_path', null)
    await expectErr('mkdir-root', { action: 'mkdir', path: '.', base_seq: seq }, 'invalid_path', null)
    await expectErr('create-missing-parent', { action: 'create', path: '../no-such-dir/x.txt', base_seq: seq },
                    'not_found', Path.join(root, 'no-such-dir', 'x.txt'))

    r = await svc.request({ v: 1, id: 'create-trav', op: 'dir', action: 'create',
                            path: '../escape.txt', content: 'outer\n', base_seq: seq })
    check(r.ok === true && Fs.readFileSync(Path.join(root, 'escape.txt'), 'utf8') === 'outer\n',
          'create-trav failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'create-abs', op: 'dir', action: 'create',
                            path: Path.join(outside, 'abs.txt'), content: 'abs\n', base_seq: seq })
    check(r.ok === true && Fs.readFileSync(Path.join(outside, 'abs.txt'), 'utf8') === 'abs\n',
          'create-abs failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // Symlink directory target outside the workspace (escape-link -> outside).
    Fs.writeFileSync(Path.join(outside, 'remove-me.txt'), 'remove\n', 'utf8')
    Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-SECRET\n', 'utf8')
    r = await svc.request({ v: 1, id: 'sym-create', op: 'dir', action: 'create',
                            name: 'escape-link/pwn.txt', content: 'pwn\n', base_seq: seq })
    check(r.ok === true && Fs.readFileSync(Path.join(outside, 'pwn.txt'), 'utf8') === 'pwn\n',
          'sym-create failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sym-mkdir', op: 'dir', action: 'mkdir',
                            name: 'escape-link/pwn-dir', base_seq: seq })
    check(r.ok === true && Fs.statSync(Path.join(outside, 'pwn-dir')).isDirectory(),
          'sym-mkdir failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sym-copy', op: 'dir', action: 'copy',
                            from: 'escape-link/secret.txt', to: 'stolen.txt', base_seq: seq })
    check(r.ok === true && Fs.readFileSync(Path.join(work, 'stolen.txt'), 'utf8') === 'OUTSIDE-SECRET\n',
          'sym-copy failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sym-rename', op: 'dir', action: 'rename',
                            from: 'escape-link/remove-me.txt', to: 'escape-link/moved-out.txt', base_seq: seq })
    check(r.ok === true && !Fs.existsSync(Path.join(outside, 'remove-me.txt')) &&
          Fs.readFileSync(Path.join(outside, 'moved-out.txt'), 'utf8') === 'remove\n',
          'sym-rename failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sym-delete', op: 'dir', action: 'delete',
                            path: 'escape-link/moved-out.txt', base_seq: seq })
    check(r.ok === true && !Fs.existsSync(Path.join(outside, 'moved-out.txt')),
          'sym-delete failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sym-link-delete', op: 'dir', action: 'delete',
                            path: 'escape-link', base_seq: seq })
    check(r.ok === true && !Fs.existsSync(Path.join(work, 'escape-link')) &&
          Fs.existsSync(outside),
          'sym-link-delete failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // mark/clear-marks, sorted unique paths, survive refresh.
    r = await svc.request({ v: 1, id: 'mark1', op: 'dir', action: 'mark', path: 'renamed.txt', base_seq: seq })
    check(r.ok === true && r.marks.join(',') === 'renamed.txt' && r.target === 'renamed.txt', 'mark1 failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'mark2', op: 'dir', action: 'mark', path: 'parser.go', base_seq: seq })
    check(r.ok === true && r.marks.join(',') === 'parser.go,renamed.txt', 'mark2 not sorted: ' + JSON.stringify(r.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'mark3', op: 'dir', action: 'mark', path: 'parser.go', base_seq: seq })
    check(r.ok === true && r.marks.join(',') === 'renamed.txt', 'mark toggle off failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'refresh', op: 'dir', action: 'refresh', base_seq: seq })
    check(r.ok === true && viewListing(r, dirViewID).marks.join(',') === 'renamed.txt' &&
          viewListing(r, dirViewID).invalidation.mode === 'refresh',
          'marks did not survive refresh')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'clear', op: 'dir', action: 'clear-marks', base_seq: seq })
    check(r.ok === true && r.marks.length === 0 && viewListing(r, dirViewID).marks.length === 0,
          'clear-marks failed')
    seq = r.seq

    // Stale base_seq no-op.
    const staleBase = seq - 1
    r = await svc.request({ v: 1, id: 'stale', op: 'dir', action: 'create', name: 'stale.txt', base_seq: staleBase })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq &&
          r.current_seq === seq && r.base_seq === staleBase &&
          !Fs.existsSync(Path.join(work, 'stale.txt')),
          'stale base_seq mismatch: ' + JSON.stringify(r).slice(0, 300))

    // Canonical state/frame unchanged by all Dir file/mark ops above.
    r = await svc.request({ v: 1, id: 's1', op: 'state' })
    check(r.state === state0 && r.frame === frame0 && r.seq === seq,
          'canonical state/frame changed by Dir ops')

    // reveal from file (default path = focused editable document) and from dir.
    r = await svc.request({ v: 1, id: 'of', op: 'open-file', path: 'sub/util.go', base_seq: seq })
    check(r.ok === true, 'open-file failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 's2', op: 'state' })
    const state1 = r.state
    const frame1 = r.frame

    r = await svc.request({ v: 1, id: 'rev-file', op: 'dir', action: 'reveal', view: dirViewID, base_seq: seq })
    check(r.ok === true && r.action === 'reveal' && r.path === 'sub' &&
          r.target === 'sub/util.go' && r.view_id === dirViewID &&
          viewListing(r, dirViewID).path === 'sub' &&
          viewListing(r, dirViewID).selection &&
          viewListing(r, dirViewID).selection.path === 'sub/util.go',
          'reveal from file failed: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'back', op: 'dir', action: 'back', view: dirViewID, base_seq: seq })
    check(r.ok === true && r.path === '.', 'reveal push history/back failed: ' + JSON.stringify(r).slice(0, 250))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'rev-dir', op: 'dir', action: 'reveal', view: dirViewID, path: 'sub', base_seq: seq })
    check(r.ok === true && r.path === 'sub' && r.target === 'sub' &&
          viewListing(r, dirViewID).path === 'sub' &&
          viewListing(r, dirViewID).selection &&
          viewListing(r, dirViewID).selection.kind !== 'parent' &&
          viewListing(r, dirViewID).selection.path === 'sub/util.go',
          'reveal from dir failed: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    await expectErr('reveal-missing', { action: 'reveal', view: dirViewID, path: 'nope', base_seq: seq },
                    'not_found', null)
    r = await svc.request({ v: 1, id: 'reveal-outside', op: 'dir', action: 'reveal',
                            view: dirViewID, path: '../outside', base_seq: seq })
    check(r.ok === true && r.path === '../outside' && r.target === '../outside',
          'reveal outside path failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 's3', op: 'state' })
    check(r.state === state1 && r.frame === frame1,
          'canonical state/frame changed by reveal')

    svc.endStdin()
    const exit = await svc.waitExit()
    check(exit.code === 0, 'stdio ops exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }

  // Read-only role denial on dir ops (no file created, no seq bump).
  const ro = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'read-only', '--dir-watch-interval', '0',
  ])

  try {
    let r = await ro.request(helloReq('read-only'))

    check(r.ok === true && r.context.role === 'read-only', 'read-only hello failed')
    const before = r.seq
    r = await ro.request({ v: 1, id: 'ro-dir', op: 'dir', action: 'create', name: 'ro.txt' })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === before &&
          !Fs.existsSync(Path.join(work, 'ro.txt')),
          'read-only dir denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await ro.request({ v: 1, id: 'ro-open', op: 'open-dir', path: '.' })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === before,
          'read-only open-dir denial mismatch')
    ro.endStdin()
    const exit = await ro.waitExit()
    check(exit.code === 0, 'read-only exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    ro.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-check: PASS stdio file ops create/mkdir/rename/copy/delete/marks/denials/stale/read-only/reveal/contracts')
}

async function testRestoreMarksAndWatch(root) {
  const work = Path.join(root, 'work')
  const restoreFile = Path.join(root, 'restore.json')

  writeWork(work)
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command',
    '--dir-watch-interval', '50', '--restore-file', restoreFile,
  ]
  let svc = new StdioClient(args)

  try {
    let r = await svc.request(helloReq('command'))

    check(r.ok === true, 'restore hello failed')
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', path: '.' })
    const dirViewID = r.view_id
    let seq = r.seq
    r = await svc.request({ v: 1, id: 'm1', op: 'dir', action: 'mark', path: 'parser.go', base_seq: seq })
    check(r.ok === true && r.marks.includes('parser.go'), 'mark before save failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'm2', op: 'dir', action: 'mark', path: 'notes.txt', base_seq: seq })
    seq = r.seq
    r = await svc.request({ v: 1, id: 'rs', op: 'restore-save' })
    check(r.ok === true && Fs.existsSync(restoreFile), 'restore-save failed: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true, 'quit failed')
    const exit = await svc.waitExit()
    check(exit.code === 0, 'restore first service exit want 0 got ' + JSON.stringify(exit))
    svc = new StdioClient(args)
    r = await svc.request(helloReq('command'))
    check(r.ok === true, 'restore second hello failed')
    r = await svc.request({ v: 1, id: 'v', op: 'view' })
    const listing = viewListing(r, dirViewID)

    check(listing.marks.join(',') === 'notes.txt,parser.go',
          'marks not restored: ' + JSON.stringify(listing.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'restore subscribe failed')
    Fs.writeFileSync(Path.join(work, 'after-restore.txt'), 'restored watch\n', 'utf8')
    const ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher',
      'restored dir watcher event')
    const rl = viewListing(ev, dirViewID)

    check(rl.entries.some(e => e.name === 'after-restore.txt') &&
          rl.marks.join(',') === 'notes.txt,parser.go' &&
          rl.invalidation.mode === 'watch',
          'restored watcher refresh mismatch: ' + JSON.stringify(rl))
    r = await svc.request({ v: 1, id: 'q2', op: 'quit' })
    const exit2 = await svc.waitExit()
    check(exit2.code === 0, 'restore second service exit want 0 got ' + JSON.stringify(exit2))
  }
  catch (err) {
    if (svc) svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-check: PASS marks survive restore + watcher re-establishes')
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
  const exitInfo = {
    info: null,
    promise: null,
  }
  exitInfo.promise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitInfo.info = { code, signal }
      resolve(exitInfo.info)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  return { runtime, work, child, socketPath, tokenPath, token, stderr: () => stderr, exitInfo }
}

async function connectSocket(ctx, role, id) {
  const c = new SocketClient(ctx.socketPath)

  await c.connect()
  const res = await c.request({
    v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role, token: ctx.token,
  })

  check(res.ok === true, 'socket hello ' + role + ' failed: ' + JSON.stringify(res).slice(0, 300))
  return { c, res }
}

async function testSocket(root) {
  const ctx = await startSocketService(root, 'socket', [ '--dir-watch-interval', '50' ])
  const clients = []
  let exitInfo = null

  try {
    const edit = await connectSocket(ctx, 'edit', 'h-edit')
    const ro = await connectSocket(ctx, 'read-only', 'h-ro')
    const cmd = await connectSocket(ctx, 'command', 'h-cmd')
    clients.push(edit.c, ro.c, cmd.c)
    check(edit.res.capabilities.includes('dir-watch') &&
          ro.res.capabilities.includes('dir-watch'), 'socket hello missing dir-watch')
    let seq = edit.res.seq
    // Remove the hidden-bar startup Dir view record while keeping a live
    // editable view (last-tab close now keeps the live tab; close-buffer
    // removes the Dir view once another live view exists).
    {
      const sv = await edit.c.request({ v: 1, id: 'startup-view', op: 'view' })
      const startup = sv && sv.view && sv.view.views &&
        sv.view.views.find(e => e.kind === 'listing' && e.listing)
      if (startup) {
        const seed = await edit.c.request({ v: 1, id: 'startup-seed', op: 'open-file', path: 'parser.go' })
        check(seed.ok === true, 'startup seed open failed: ' + JSON.stringify(seed).slice(0, 200))
        if (seed.seq > seq) seq = seed.seq
        const cl = await edit.c.request({
          v: 1, id: 'startup-close', op: 'close-buffer', view: startup.id,
        })
        check(cl.ok === true, 'startup close failed: ' + JSON.stringify(cl).slice(0, 200))
        seq = cl.seq
      }
    }
    let r = await cmd.c.request({ v: 1, id: 'st', op: 'lifecycle', action: 'status' })

    check(r.ok === true && r.dir_watch && r.dir_watch.enabled === true &&
          r.dir_watch.interval_ms === 50 && r.dir_watch.watched === 0,
          'socket status dir_watch mismatch: ' + JSON.stringify(r.dir_watch))
    r = await edit.c.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.', base_seq: seq })
    check(r.ok === true, 'socket open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const dirViewID = r.view_id

    seq = r.seq
    r = await cmd.c.request({ v: 1, id: 'st2', op: 'lifecycle', action: 'status' })
    check(r.dir_watch.watched === 1, 'socket watched count mismatch')
    r = await edit.c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'socket subscribe failed')

    // Watcher event over socket.
    Fs.writeFileSync(Path.join(ctx.work, 'sock-new.txt'), 'socket watch\n', 'utf8')
    const ev = await edit.c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher', 'socket dir-watch event')
    const listing = viewListing(ev, dirViewID)

    check(listing.entries.some(e => e.name === 'sock-new.txt') &&
          listing.invalidation.mode === 'watch', 'socket watch listing mismatch')
    seq = ev.seq

    // Read-only client denied dir op (no file, no seq bump).
    r = await ro.c.request({ v: 1, id: 'ro-dir', op: 'dir', action: 'create', name: 'ro2.txt', base_seq: seq })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq &&
          !Fs.existsSync(Path.join(ctx.work, 'ro2.txt')),
          'socket read-only dir denial mismatch: ' + JSON.stringify(r).slice(0, 300))

    // Edit client file ops + stale base_seq no-op + canonical state/frame.
    r = await edit.c.request({ v: 1, id: 's0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame

    r = await edit.c.request({ v: 1, id: 'create', op: 'dir', action: 'create', name: 'sock-file.txt', content: 'sock\n', base_seq: seq })
    check(r.ok === true && r.target === 'sock-file.txt' && r.seq === seq + 1, 'socket create failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await edit.c.request({ v: 1, id: 'mark', op: 'dir', action: 'mark', path: 'sock-file.txt', base_seq: seq })
    check(r.ok === true && r.marks.includes('sock-file.txt'), 'socket mark failed')
    seq = r.seq
    r = await edit.c.request({ v: 1, id: 'rename', op: 'dir', action: 'rename', from: 'sock-file.txt', to: 'sock-renamed.txt', base_seq: seq })
    check(r.ok === true && r.target === 'sock-renamed.txt', 'socket rename failed')
    seq = r.seq
    const stale = seq - 1
    r = await edit.c.request({ v: 1, id: 'stale', op: 'dir', action: 'delete', path: 'sock-renamed.txt', base_seq: stale })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq &&
          Fs.existsSync(Path.join(ctx.work, 'sock-renamed.txt')),
          'socket stale base_seq mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await edit.c.request({ v: 1, id: 's1', op: 'state' })
    check(r.state === state0 && r.frame === frame0, 'socket canonical state/frame changed by Dir ops')

    // Secret file content is never leaked by Dir responses/events.
    Fs.writeFileSync(Path.join(ctx.work, 'secret.txt'), 'TOPSECRET-DIR-CHECK\n', 'utf8')
    const secretEv = await edit.c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'socket secret file watch event')
    const allText = [
      ...edit.c.allRaw, ...ro.c.allRaw, ...cmd.c.allRaw, ctx.stderr(),
    ].join('\n')

    check(!allText.includes('TOPSECRET-DIR-CHECK'), 'secret file content leaked in output')
    check(!allText.includes(ctx.token), 'capability token leaked in output')
    check(secretEv.seq === seq + 1, 'secret watch seq mismatch')
    seq = secretEv.seq

    // Clean command shutdown removes socket.
    r = await cmd.c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    exitInfo = await raceTimeout(ctx.exitInfo.promise, 5000, () => fail('timeout waiting for socket shutdown'))
    check(exitInfo.code === 0, 'socket exit want 0 got ' + JSON.stringify(exitInfo))
    check(!Fs.existsSync(ctx.socketPath), 'socket not removed on clean quit')
    const allText2 = [ ...edit.c.allRaw, ...ro.c.allRaw, ...cmd.c.allRaw, ctx.stderr() ].join('\n')

    check(!allText2.includes(ctx.token), 'capability token leaked after shutdown')
  }
  catch (err) {
    for (const c of clients)
      c.destroy()
    if (!exitInfo)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-check: PASS socket hello/status/watcher/ops/denials/stale/state-frame/token-secret/clean-quit')
}

async function testSocketSigterm(root) {
  const ctx = await startSocketService(root, 'sigterm', [ '--dir-watch-interval', '50' ])
  const c = new SocketClient(ctx.socketPath)

  try {
    await c.connect()
    const res = await c.request({
      v: 1, id: 'h', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: 'edit', token: ctx.token,
    })

    check(res.ok === true, 'sigterm hello failed')
    let r = await c.request({ v: 1, id: 'od', op: 'open-dir', path: '.' })

    check(r.ok === true, 'sigterm open-dir failed')
    ctx.child.kill('SIGTERM')
    const exit = await raceTimeout(ctx.exitInfo.promise, 5000, () => fail('timeout waiting for SIGTERM shutdown'))

    check(exit.code === 0, 'SIGTERM exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath), 'socket not removed on SIGTERM')
    check(!Fs.existsSync(ctx.tokenPath), 'token not removed on SIGTERM')
    c.destroy()
  }
  catch (err) {
    c.destroy()
    if (!ctx.exitInfo.info)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-check: PASS socket SIGTERM clean shutdown/cleanup')
}

async function main() {
  const root = tempRoot('all')

  try {
    testFlagValidation()
    await testStdioWatcher(root)
    await testStdioWatchDisabled(root)
    await testStdioOps(root)
    await testRestoreMarksAndWatch(root)
    await testSocket(root)
    await testSocketSigterm(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('dir-check: PASS all M5-T1 Dir watcher/file-ops/acceptance checks')
}

main().catch(err => {
  console.error('dir-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
