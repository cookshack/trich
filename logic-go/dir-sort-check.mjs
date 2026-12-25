#!/usr/bin/env node

// M7-T6 Dir listing sort by time/direction acceptance check (stdio + socket
// v1 service, canonical v0 scenario parity). Covers name/size/time legacy and
// explicit asc/desc ordering with Bred-compatible intermingled dirs/files,
// legacy size -> size-asc (name -> name-asc, time -> time-desc) canonical
// listing.sort, name-ascending tie breaks, toggle behavior, invalid/stale/
// read-only/confine no mutation/seq, restore-save/reload preservation and
// validation of all sort values, watcher refresh preserving sort/selection/
// marks, canonical state/frame unchanged, canonical scenario parity vs C
// baseline, and token non-leak. Node stdlib only.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const sliceDir = Path.join(repoRoot, 'slice')

const ALL_SORTS = [
  'name', 'name-asc', 'name-desc',
  'size', 'size-asc', 'size-desc',
  'time', 'time-asc', 'time-desc',
]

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
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-sort-' + name + '-'))
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing view ' + viewID + ': ' +
    JSON.stringify(response).slice(0, 300))
  return v.listing
}

function names(entries) {
  return entries.map(e => e.name).join(',')
}

function setTime(path, sec) {
  Fs.utimesSync(path, sec, sec)
}

const SORT_WORK = {
  dirs: [
    { name: 'dirA', mtime: 1700000300 },
    { name: 'dirB', mtime: 1700000100 },
    { name: 'dirC', mtime: 1700000200 },
  ],
  files: [
    { name: 'tiny.txt', size: 1, mtime: 1700000400 },
    { name: 'a.txt', size: 10, mtime: 1700000400 },
    { name: 'b.txt', size: 30, mtime: 1700000100 },
    { name: 'c.txt', size: 20, mtime: 1700000300 },
    { name: 'tie-a.txt', size: 15, mtime: 1700000200 },
    { name: 'tie-b.txt', size: 15, mtime: 1700000200 },
    { name: 'big.txt', size: 9000, mtime: 1700000100 },
  ],
}

const SORT_DIR_SIZES = {}

function writeSortedWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  for (const d of SORT_WORK.dirs)
    Fs.mkdirSync(Path.join(work, d.name), { recursive: true })
  for (const f of SORT_WORK.files) {
    let text = ''

    for (let i = 0; i < f.size; i++)
      text += String.fromCharCode(97 + (i % 26))
    Fs.writeFileSync(Path.join(work, f.name), text, 'utf8')
  }
  for (const d of SORT_WORK.dirs) {
    setTime(Path.join(work, d.name), d.mtime)
    SORT_DIR_SIZES[d.name] = Fs.statSync(Path.join(work, d.name)).size
  }
  for (const f of SORT_WORK.files)
    setTime(Path.join(work, f.name), f.mtime)
}

// Electron Bred normalizes legacy values to explicit field-direction sort
// modes (size -> size-asc, name -> name-asc, time -> time-desc) and stores
// that canonical value as listing.sort.
function canonicalSortValue(sortValue) {
  const map = {
    'name': 'name-asc',
    'size': 'size-asc',
    'time': 'time-desc',
  }

  return map[sortValue] || sortValue
}

function compareSortNames(a, b) {
  return a < b ? -1 : a > b ? 1 : 0
}

// Expected ordering: directories and files are one intermingled list keyed by
// the requested field/direction (no kind grouping); equal size/mtime keys
// break ties by name ascending, then path. Directory size is the filesystem
// stat size (owner fixture semantics: dir 096/ size 4 between a size 2 and b
// size 18).
function expectedSortNames(sortValue) {
  const canon = canonicalSortValue(sortValue)
  const [ field, dir ] = canon.split('-')
  const desc = dir === 'desc'
  const items = []

  for (const d of SORT_WORK.dirs) {
    items.push({
      name: d.name,
      path: d.name,
      kind: 'dir',
      size: SORT_DIR_SIZES[d.name],
      mtime: d.mtime * 1e9,
    })
  }
  for (const f of SORT_WORK.files) {
    items.push({
      name: f.name,
      path: f.name,
      kind: 'file',
      size: f.size,
      mtime: f.mtime * 1e9,
    })
  }
  items.sort((a, b) => {
    if (field === 'size' && a.size !== b.size)
      return desc ? b.size - a.size : a.size - b.size
    if (field === 'time' && a.mtime !== b.mtime)
      return desc ? b.mtime - a.mtime : a.mtime - b.mtime
    if (field === 'name' && a.name !== b.name) {
      const c = compareSortNames(a.name, b.name)

      return desc ? -c : c
    }
    const n = compareSortNames(a.name, b.name)

    if (n !== 0)
      return n
    return compareSortNames(a.path, b.path)
  })
  return items.map(it => it.name)
}

function assertOrdering(listing, sortValue, label) {
  const canon = canonicalSortValue(sortValue)
  const expectNames = expectedSortNames(canon)
  const entries = listing.entries

  check(entries.length === expectNames.length,
    label + ': entry count want ' + expectNames.length + ' got ' + entries.length +
    ' (' + names(entries) + ')')
  check(names(entries) === expectNames.join(','),
    label + ': order want ' + expectNames.join(',') + ' got ' + names(entries))
  if (canon.startsWith('size-')) {
    // Intermingling is observable: at least one file precedes a dir and at
    // least one file follows a dir (fixture has tiny/big files around dir
    // stat size).
    check(entries.some((e, i) => e.kind === 'file' &&
      entries.slice(i + 1).some(x => x.kind === 'dir')),
      label + ': no file before directory in size sort: ' + names(entries))
    check(entries.some((e, i) => e.kind === 'dir' &&
      entries.slice(i + 1).some(x => x.kind === 'file')),
      label + ': no file after directory in size sort: ' + names(entries))
  }
  // Entries expose deterministic numeric mtimes (Unix nanoseconds) and no
  // host absolute paths.
  for (const e of entries) {
    check(Number.isInteger(e.mtime) && e.mtime > 0,
      label + ': entry mtime missing/invalid: ' + JSON.stringify(e))
    check(e.path.startsWith('/') === false && e.path.includes('/../') === false,
      label + ': entry path not workspace-relative: ' + JSON.stringify(e))
  }
  check(listing.sort === canon,
    label + ': listing.sort want ' + canon + ' got ' + listing.sort)
}

function assertRowsMatchEntries(response, viewID, listing, label) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && Array.isArray(v.rows), label + ': missing view rows')
  const rows = v.rows

  check(rows.length === listing.entries.length,
    label + ': rows/entries count mismatch ' + rows.length + '/' + listing.entries.length)
  for (let i = 0; i < rows.length; i++) {
    check(rows[ i ].kind === listing.entries[ i ].kind &&
      rows[ i ].cells[ 0 ].text === listing.entries[ i ].name,
      label + ': row ' + i + ' mismatch: ' + JSON.stringify(rows[ i ]).slice(0, 200))
  }
}

class StdioSession {
  constructor(args, opts = {}) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.allRaw = []
    this.fatal = null
    this.exited = null
    this.allowSalvage = opts.allowSalvage === true
    this.child = spawn(binary, args, {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
      env: opts.env || Process.env,
    })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exited = { code, signal }
        resolve(this.exited)
        for (const w of this.waiters.splice(0))
          w.reject(new Error('session closed code=' + code + ' signal=' + signal +
            ' stderr=' + this.stderr.trim()))
      })
    })
    this.child.stdin.on('error', () => {})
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
        this.allRaw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.abort(new Error('non-JSON line: ' + raw.slice(0, 200)))
          return
        }
        this.lines.push(value)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
    this.child.on('error', err => this.abort(err))
  }

  abort(err) {
    if (this.fatal == null)
      this.fatal = err
    for (const w of this.waiters.splice(0))
      w.reject(err)
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(line)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { pred, resolve: v => { clearTimeout(timer); resolve(v) },
                  reject: e => { clearTimeout(timer); reject(e) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc +
          ' buffered=' + this.lines.slice(0, 4).map(l => JSON.stringify(l).slice(0, 180)).join(' | ') +
          ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    return await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs)
  }

  async close() {
    this.child.stdin.end()
    const r = await this.exitPromise

    check(r.code === 0, 'stdio session exit code=' + r.code + ' signal=' + r.signal +
      ' stderr=' + this.stderr.trim())
    if (this.allowSalvage) {
      const unexpected = this.stderr.split(/\r?\n/)
        .filter(l => l.trim() !== '' && !l.includes('trich-slice: restore: salvaged'))

      check(unexpected.length === 0, 'unexpected stdio stderr: ' + this.stderr.trim())
    }
    else {
      check(this.stderr.trim() === '', 'unexpected stdio stderr: ' + this.stderr.trim())
    }
    return r
  }
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.events = []
    this.waiters = []
    this.allRaw = []
    this.buffer = ''
    this.fatal = null
    this.closed = false
    this.socket = Net.createConnection({ path: socketPath })
    this.connectPromise = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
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
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON socket line: ' + raw.slice(0, 200))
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
    this.socket.on('error', err => {
      if (this.fatal == null)
        this.fatal = err
      this.wake()
    })
    this.socket.on('close', () => {
      this.closed = true
      this.wake()
    })
  }

  async connect() {
    await this.connectPromise
    return this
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
    this.socket.write(JSON.stringify(obj) + '\n')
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

  destroy() {
    this.socket.destroy()
  }
}

async function openStdio(work, opts = {}) {
  const role = opts.role || 'command'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', opts.contextID || 'ctx-dir-sort',
    '--role', role,
    '--dir-watch-interval', '0',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const s = new StdioSession(args, { allowSalvage: opts.allowSalvage === true })
  let counter = 0
  const request = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await request('hello', {
    protocol: 'trich-context', protocol_version: 1, role,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { s, request, hello }
}

function contractCheck(tempDir, label, stateResp) {
  const statePath = Path.join(tempDir, label + '.state')
  const framePath = Path.join(tempDir, label + '.frame')

  Fs.writeFileSync(statePath, stateResp.state, 'utf8')
  Fs.writeFileSync(framePath, stateResp.frame, 'utf8')
  const r = spawnSync(Process.execPath, [
    contractScript, 'check', statePath, framePath,
  ], { cwd: repoRoot, encoding: 'utf8' })

  check(r.status === 0, label + ' canonical contract failed: ' +
    (r.stderr || r.stdout || '').trim())
}

async function testStdioSort(root) {
  const work = Path.join(root, 'sort-work')

  writeSortedWork(work)
  const svc = await openStdio(work, { contextID: 'ctx-dir-sort-stdio' })

  try {
    let r = await svc.request('state')
    const state0 = r.state
    const frame0 = r.frame

    contractCheck(root, 'sort-baseline', r)
    r = await svc.request('open-dir', { base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'open-dir failed: ' +
      JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let seq = r.seq
    let listing = viewListing(r, dirID)

    check(listing.sort === 'time-desc', 'default sort want time-desc got ' + listing.sort)
    assertOrdering(listing, 'time-desc', 'default time-desc')
    assertRowsMatchEntries(r, dirID, listing, 'default time-desc')

    // Every legacy and explicit sort value, with entries/rows ordering.
    for (const value of ALL_SORTS) {
      r = await svc.request('dir', {
        view: dirID, action: 'sort', value, base_seq: seq,
      })
      check(r.ok === true && r.seq === seq + 1, 'sort ' + value + ' failed: ' +
        JSON.stringify(r).slice(0, 300))
      seq = r.seq
      listing = viewListing(r, dirID)
      assertOrdering(listing, value, 'sort ' + value)
      assertRowsMatchEntries(r, dirID, listing, 'sort ' + value)
    }

    // Legacy aliases map to Bred's canonical field-direction values and
    // ordering (size -> size-asc, name -> name-asc, time -> time-desc).
    const getNames = async (value) => {
      const res = await svc.request('dir', {
        view: dirID, action: 'sort', value, base_seq: seq,
      })

      check(res.ok === true, 'alias sort ' + value + ' failed')
      seq = res.seq
      return names(viewListing(res, dirID).entries)
    }

    check(await getNames('size') === await getNames('size-asc'),
      'legacy size != size-asc')
    check(await getNames('name') === await getNames('name-asc'),
      'legacy name != name-asc')
    check(await getNames('time') === await getNames('time-desc'),
      'legacy time != time-desc')

    // Toggle: same field flips current direction; switching fields adopts the
    // requested/default direction and stores the canonical explicit value.
    // Bred sortBy('size') from a new field starts ascending (size-asc).
    r = await svc.request('dir', {
      view: dirID, action: 'sort', value: 'name', base_seq: seq,
    })
    check(r.ok === true && viewListing(r, dirID).sort === 'name-asc',
      'reset name failed')
    seq = r.seq
    const toggleSteps = [
      [ 'name', true, 'name-desc' ],
      [ 'name', true, 'name-asc' ],
      [ 'size', true, 'size-asc' ],
      [ 'size', true, 'size-desc' ],
      [ 'time', true, 'time-desc' ],
      [ 'time', true, 'time-asc' ],
      [ 'time-desc', true, 'time-desc' ],
      [ 'time-desc', true, 'time-asc' ],
    ]

    for (const [ value, toggle, want ] of toggleSteps) {
      r = await svc.request('dir', {
        view: dirID, action: 'sort', value, toggle, base_seq: seq,
      })
      check(r.ok === true && r.seq === seq + 1, 'toggle ' + value + ' failed: ' +
        JSON.stringify(r).slice(0, 300))
      seq = r.seq
      listing = viewListing(r, dirID)
      check(listing.sort === want,
        'toggle ' + value + ' want ' + want + ' got ' + listing.sort)
      assertOrdering(listing, want, 'toggle ' + value)
    }

    // Invalid sort/toggle values: structured error, no mutation, no seq bump.
    const beforeBadView = await svc.request('view')
    const badBefore = viewListing(beforeBadView, dirID)
    const sortBefore = badBefore.sort
    const revBefore = badBefore.revision
    const badCases = [
      [ 'bogus', { value: 'bogus' } ],
      [ 'numeric', { value: 7 } ],
      [ 'missing', {} ],
      [ 'bad-toggle-type', { value: 'name', toggle: 'yes' } ],
      [ 'bad-toggle-with-bogus', { value: 'bogus', toggle: true } ],
    ]

    for (const [ label, fields ] of badCases) {
      r = await svc.request('dir', {
        view: dirID, action: 'sort', ...fields, base_seq: seq,
      })
      check(r.ok === false && r.code === 'invalid_request' && r.seq === seq,
        'invalid sort ' + label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    r = await svc.request('view')
    check(r.seq === seq, 'invalid sort bumped seq')
    listing = viewListing(r, dirID)
    check(listing.sort === sortBefore && listing.revision === revBefore,
      'invalid sort mutated listing: ' + JSON.stringify({
        sort: listing.sort, revision: listing.revision,
      }))

    // Stale base_seq: conflict, no mutation, no seq bump.
    const stale = seq - 1

    r = await svc.request('dir', {
      view: dirID, action: 'sort', value: 'name-desc', base_seq: stale,
    })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq &&
      r.current_seq === seq && r.base_seq === stale,
      'stale sort mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('view')
    check(r.seq === seq && viewListing(r, dirID).sort === sortBefore &&
      viewListing(r, dirID).revision === revBefore,
      'stale sort mutated listing')

    // Canonical v0 state/frame unchanged by all Dir listing sort ops.
    r = await svc.request('state')
    check(r.state === state0 && r.frame === frame0 && r.seq === seq,
      'dir sort ops changed canonical state/frame')
    contractCheck(root, 'sort-after', r)

    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-sort-check: PASS name/size/time asc+desc, intermingled dirs/files, legacy size=size-asc, tie-break, toggle, invalid/stale, canonical unchanged')
}

async function testReadOnly(root) {
  const work = Path.join(root, 'sort-work')
  const svc = await openStdio(work, {
    role: 'read-only', contextID: 'ctx-dir-sort-ro',
  })

  try {
    let r = await svc.request('state')
    const seq = r.seq

    r = await svc.request('dir', {
      action: 'sort', value: 'time-asc', base_seq: seq,
    })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
      'read-only sort denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('dir', {
      action: 'sort', value: 'name', toggle: true, base_seq: seq,
    })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
      'read-only toggle denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('state')
    check(r.seq === seq, 'read-only sort denial bumped seq')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-sort-check: PASS read-only sort denial no mutation/seq')
}

async function testConfine(root) {
  const base = Path.join(root, 'confine')
  const work = Path.join(base, 'work')
  const outside = Path.join(base, 'outside')

  Fs.mkdirSync(Path.join(work, 'live'), { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'live', 'one.txt'), 'one\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'live', 'two.txt'), 'two-two\n', 'utf8')
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'outside\n', 'utf8')
  const svc = await openStdio(work, { contextID: 'ctx-dir-sort-confine' })

  try {
    let r = await svc.request('open-dir', { base: 'workspace', path: 'live' })
    const dirID = r.view_id
    let seq = r.seq

    r = await svc.request('dir', {
      view: dirID, action: 'sort', value: 'time-asc', base_seq: seq,
    })
    check(r.ok === true, 'confine setup sort failed')
    seq = r.seq
    const rev = viewListing(r, dirID).revision

    // Swap the listed directory for a symlink to an outside directory, then
    // request a sort: path attempts follow OS semantics and read outside entries.
    Fs.rmSync(Path.join(work, 'live'), { recursive: true })
    Fs.symlinkSync(outside, Path.join(work, 'live'), 'dir')
    r = await svc.request('dir', {
      view: dirID, action: 'sort', value: 'name-desc', base_seq: seq,
    })
    check(r.ok === true && r.seq === seq + 1,
      'symlinked dir sort failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const listing = viewListing(r, dirID)

    check(listing.sort === 'name-desc' && listing.revision !== rev &&
      listing.entries.length === 2 && listing.entries[0].name === 'two.txt',
      'symlinked dir sort listing mismatch: ' + JSON.stringify(listing).slice(0, 300))
    r = await svc.request('dir', {
      view: dirID, action: 'refresh', base_seq: seq,
    })
    check(r.ok === true && r.seq === seq + 1,
      'symlinked dir refresh failed: ' + JSON.stringify(r).slice(0, 300))
    check(viewListing(r, dirID).entries.some(e => e.name === 'secret.txt'),
      'symlinked dir refresh did not read outside directory')
    check(Fs.existsSync(Path.join(outside, 'secret.txt')),
      'symlinked dir sort mutated outside directory')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-sort-check: PASS symlinked-dir sort follows OS target')
}

async function loadRestoreSort(work, contextID, restoreFile, expectedSort, label, allowSalvage = false) {
  const svc = await openStdio(work, { contextID, restoreFile, allowSalvage })
  let r = await svc.request('view')

  check(r.ok === true, label + ': restored view failed')
  const listingView = r.view.views.find(v => v.kind === 'listing')

  check(listingView && listingView.listing,
    label + ': restored listing view missing')
  assertOrdering(listingView.listing, expectedSort, label)
  // Restoring/re-saving normalizes legacy aliases to the canonical
  // field-direction value deterministically.
  r = await svc.request('restore-save')
  check(r.ok === true, label + ': restore-save after load failed')
  const savedListing = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))
    .views.find(v => v.kind === 'listing').listing
  const canonical = canonicalSortValue(expectedSort)

  check(savedListing.sort === canonical,
    label + ': re-saved sort want ' + canonical + ' got ' + savedListing.sort)
  await svc.s.close()
}

async function testRestore(root) {
  const work = Path.join(root, 'restore-work')
  const restoreFile = Path.join(root, 'restore-sort.json')
  const contextID = 'ctx-dir-sort-restore'

  writeSortedWork(work)
  let svc = await openStdio(work, { contextID, restoreFile })

  try {
    let r = await svc.request('open-dir', { base: 'workspace', path: '.' })
    const dirID = r.view_id
    let seq = r.seq

    r = await svc.request('dir', {
      view: dirID, action: 'sort', value: 'time-asc', base_seq: seq,
    })
    check(r.ok === true, 'restore setup time-asc failed')
    seq = r.seq
    r = await svc.request('dir', {
      view: dirID, action: 'mark', path: 'a.txt', base_seq: seq,
    })
    check(r.ok === true, 'restore setup mark failed')
    seq = r.seq
    r = await svc.request('restore-save')
    check(r.ok === true && Fs.existsSync(restoreFile), 'restore-save failed: ' +
      JSON.stringify(r).slice(0, 300))
    const savedText = Fs.readFileSync(restoreFile, 'utf8')
    const saved = JSON.parse(savedText)
    const savedListing = saved.views.find(v => v.kind === 'listing').listing

    check(savedListing.sort === 'time-asc' && savedListing.marks.join(',') === 'a.txt',
      'restore-save sort/marks mismatch: ' + JSON.stringify(savedListing))
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  svc = null

  // Reload preserves the saved time-asc sort and marks.
  {
    const r = await openStdio(work, { contextID, restoreFile })
    const viewResp = await r.request('view')
    const listingView = viewResp.view.views.find(v => v.kind === 'listing')

    check(listingView && listingView.listing,
      'restored listing view missing')
    assertOrdering(listingView.listing, 'time-asc', 'restore reload time-asc')
    check(listingView.listing.marks.join(',') === 'a.txt',
      'restore reload marks lost: ' + JSON.stringify(listingView.listing.marks))
    // Change saved sort to time-desc and verify roundtrip too.
    const dirID = listingView.id
    let r2 = await r.request('dir', {
      view: dirID, action: 'sort', value: 'time-desc', base_seq: viewResp.seq,
    })

    check(r2.ok === true, 'restore reload time-desc sort failed')
    r2 = await r.request('restore-save')
    check(r2.ok === true, 'restore reload save failed')
    await r.s.close()
  }
  {
    const r = await openStdio(work, { contextID, restoreFile })
    const viewResp = await r.request('view')
    const listingView = viewResp.view.views.find(v => v.kind === 'listing')

    assertOrdering(listingView.listing, 'time-desc', 'restore reload time-desc')
    await r.s.close()
  }

  // Every accepted sort value loads/preserves; unknown is rejected; old files
  // with omitted sort restore with the Electron-compatible time-desc default.
  const base = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))

  for (const value of ALL_SORTS) {
    const clone = JSON.parse(JSON.stringify(base))

    clone.views.find(v => v.kind === 'listing').listing.sort = value
    const p = Path.join(root, 'restore-' + value + '.json')

    Fs.writeFileSync(p, JSON.stringify(clone, null, 2), 'utf8')
    await loadRestoreSort(work, contextID, p, value, 'restore sort ' + value)
  }
  {
    const clone = JSON.parse(JSON.stringify(base))

    delete clone.views.find(v => v.kind === 'listing').listing.sort
    const p = Path.join(root, 'restore-old-absent-sort.json')

    Fs.writeFileSync(p, JSON.stringify(clone, null, 2), 'utf8')
    await loadRestoreSort(work, contextID, p, 'time-desc', 'restore absent sort default')
  }
  {
    const clone = JSON.parse(JSON.stringify(base))

    clone.views.find(v => v.kind === 'listing').listing.sort = 'bogus'
    const p = Path.join(root, 'restore-bad-sort.json')

    Fs.writeFileSync(p, JSON.stringify(clone, null, 2), 'utf8')
    const cp = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--restore-file', p,
      '--context-id', contextID, '--role', 'command',
    ], { input: '', encoding: 'utf8', timeout: 4000 })

    check(cp.status === 0, 'bad restore sort salvage exit want 0 got ' + cp.status +
      ' stderr=' + (cp.stderr || '').slice(0, 300))
    check((cp.stderr || '').toLowerCase().includes('salvaged') &&
      (cp.stderr || '').includes('listing_sort_default'),
      'bad restore sort missing safe salvage diagnostic: ' + (cp.stderr || '').slice(0, 300))
    await loadRestoreSort(work, contextID, p, 'time-desc', 'restore bad sort salvage default', true)
  }
  console.log('dir-sort-check: PASS restore-save/reload preserves sort+marks and validates ' +
    ALL_SORTS.length + ' values + legacy/omitted/bad')
}

async function startSocketService(root, name, work, restoreFile) {
  const base = Path.join(root, name)
  const runtime = Path.join(base, 'runtime')
  const contextID = 'ctx-' + name

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  writeSortedWork(work)
  const args = [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', contextID, '--role', 'command',
    '--dir-watch-interval', '50',
  ]

  if (restoreFile)
    args.push('--restore-file', restoreFile)
  const child = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stdout = ''
  let stderr = ''

  child.stdout.setEncoding('utf8')
  child.stderr.setEncoding('utf8')
  child.stdout.on('data', c => { stdout += c })
  child.stderr.on('data', c => { stderr += c })
  const exitState = { info: null, promise: null }

  exitState.promise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitState.info = { code, signal }
      resolve(exitState.info)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const pidPath = Path.join(runtime, 'service.pid')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return {
    runtime, work, child, socketPath, tokenPath, pidPath, token,
    stdout: () => stdout, stderr: () => stderr, exitState,
  }
}

async function testWatcherPreserve(root) {
  const work = Path.join(root, 'watch-work')
  const restoreFile = Path.join(root, 'watch-restore.json')
  const ctx = await startSocketService(root, 'sort-watch', work, restoreFile)
  const c = new SocketClient(ctx.socketPath)
  const ro = new SocketClient(ctx.socketPath)
  let killed = false
  const secretText = 'DIR_SORT_SECRET_FILE_CONTENT'

  try {
    await c.connect()
    let r = await c.request({
      v: 1, id: 'h', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: 'command', token: ctx.token,
    })

    check(r.ok === true, 'socket hello failed: ' + JSON.stringify(r).slice(0, 300))
    r = await c.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'socket open-dir failed: ' +
      JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let seq = r.seq

    r = await c.request({
      v: 1, id: 'sort', op: 'dir', view: dirID,
      action: 'sort', value: 'time-desc', base_seq: seq,
    })
    check(r.ok === true, 'socket sort failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    let listing = viewListing(r, dirID)

    assertOrdering(listing, 'time-desc', 'watch setup time-desc')
    r = await c.request({
      v: 1, id: 'mark', op: 'dir', view: dirID,
      action: 'mark', path: 'a.txt', base_seq: seq,
    })
    check(r.ok === true && r.marks.join(',') === 'a.txt', 'socket mark failed')
    seq = r.seq
    const selIndex = expectedSortNames('time-desc').indexOf('c.txt')

    check(selIndex >= 0, 'c.txt missing from time-desc expectation')
    r = await c.request({
      v: 1, id: 'sel', op: 'dir', view: dirID,
      action: 'select', index: selIndex, base_seq: seq,
    })
    check(r.ok === true && viewListing(r, dirID).selection &&
      viewListing(r, dirID).selection.path === 'c.txt',
      'socket select c.txt failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'socket subscribe failed')

    // Read-only client cannot mutate the sort of an existing listing.
    await ro.connect()
    let roHello = await ro.request({
      v: 1, id: 'h-ro', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: 'read-only', token: ctx.token,
    })

    check(roHello.ok === true, 'socket read-only hello failed')
    let roSort = await ro.request({
      v: 1, id: 'ro-sort', op: 'dir', view: dirID,
      action: 'sort', value: 'name-asc', base_seq: seq,
    })

    check(roSort.ok === false && roSort.code === 'capability_denied' &&
      roSort.seq === seq,
      'socket read-only sort denial mismatch: ' + JSON.stringify(roSort).slice(0, 300))

    // External file creation (atomic rename with final mtime) triggers a watch
    // refresh that preserves sort, marks and selection by path.
    const tmpNew = Path.join(root, 'watch-new.tmp')

    Fs.writeFileSync(tmpNew, secretText + '\n', 'utf8')
    setTime(tmpNew, 1700000500)
    Fs.renameSync(tmpNew, Path.join(work, 'new.txt'))
    const ev = await c.waitEvent(e => e.seq > seq && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher' &&
      e.view.views.some(v => v.id === dirID && v.listing &&
        v.listing.entries.some(x => x.name === 'new.txt')),
      'edge sort watcher preserve event', 3000)
    const watched = viewListing(ev, dirID)

    check(watched.invalidation.mode === 'watch',
      'watch invalidation mode mismatch: ' + JSON.stringify(watched.invalidation))
    check(watched.sort === 'time-desc',
      'watch did not preserve sort: ' + watched.sort)
    check(watched.marks.join(',') === 'a.txt',
      'watch did not preserve marks: ' + JSON.stringify(watched.marks))
    check(watched.selection && watched.selection.path === 'c.txt',
      'watch did not preserve selection: ' + JSON.stringify(watched.selection))
    check(names(watched.entries) ===
      'new.txt,' + expectedSortNames('time-desc').join(','),
      'watch time-desc order mismatch: ' + names(watched.entries))
    check(ev.view.views.find(v => v.id === dirID).rows.findIndex(row =>
      row.kind === 'file' && row.cells[ 0 ].text === 'new.txt') >= 0,
      'watch event rows missing new.txt')
    seq = ev.seq

    // Token/secret non-leak across responses, events, logs, view/state/frame,
    // and restore-save.
    r = await c.request({ v: 1, id: 'rs', op: 'restore-save' })

    check(r.ok === true && Fs.existsSync(restoreFile), 'watch restore-save failed')
    const stateResp = await c.request({ v: 1, id: 'st', op: 'state' })

    check(stateResp.ok === true, 'watch state failed')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const allText = [
      ...c.allRaw, ...ro.allRaw, ctx.stdout(), ctx.stderr(),
      JSON.stringify(stateResp.view), stateResp.state, stateResp.frame, restoreText,
    ].join('\n')

    check(allText.includes(ctx.token) === false, 'capability token leaked in watcher output')
    check(allText.includes(secretText) === false, 'file content leaked in watcher output')
    check(JSON.parse(restoreText).views.find(v => v.kind === 'listing').listing.sort === 'time-desc',
      'watch restore-save sort mismatch')

    // Clean quit removes runtime files.
    r = await c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    const exit = await raceTimeout(ctx.exitState.promise, 5000, () => fail('timeout waiting for socket quit'))

    check(exit.code === 0, 'socket quit exit want 0 got ' + JSON.stringify(exit) +
      ' stderr=' + ctx.stderr().trim())
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath) &&
      !Fs.existsSync(ctx.pidPath), 'socket runtime files not cleaned on quit')
    const afterText = [
      ...c.allRaw, ...ro.allRaw, ctx.stdout(), ctx.stderr(), restoreText,
    ].join('\n')

    check(afterText.includes(ctx.token) === false, 'capability token leaked after quit')
    killed = true
    c.destroy()
    ro.destroy()
  }
  catch (err) {
    c.destroy()
    ro.destroy()
    if (!killed && ctx.exitState.info == null)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-sort-check: PASS watcher refresh preserves time-desc sort/marks/selection, read-only denial, token/secret non-leak')
}

function compileBaseline(tmp) {
  const provided = Process.env.TRICH_C_BIN
  if (provided && Fs.existsSync(provided))
    return provided
  const cc = Process.env.CC || 'cc'
  const cbin = Path.join(tmp, 'trich-slice-c')
  const sources = [ 'trich_slice.c', 'sexpr.c', 'scenario.c', 'protocol.c', 'cli.c' ]
    .map(name => Path.join(sliceDir, name))
  const r = spawnSync(cc, [
    '-O0', '-std=c11', '-Wall', '-Wextra', '-D_POSIX_C_SOURCE=200809L',
    '-o', cbin, ...sources,
  ], { cwd: repoRoot, encoding: 'utf8' })

  if (r.error)
    fail('compile C baseline failed to start: ' + r.error.message)
  check(r.status === 0, 'compile C baseline failed: ' + (r.stderr || r.stdout || ''))
  return cbin
}

function compareDirs(label, leftRoot, rightRoot, rel = '') {
  const leftDir = rel ? Path.join(leftRoot, rel) : leftRoot
  const rightDir = rel ? Path.join(rightRoot, rel) : rightRoot
  const left = Fs.readdirSync(leftDir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))
  const right = Fs.readdirSync(rightDir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))

  check(left.length === right.length && left.every((e, i) => e.name === right[ i ].name),
    label + ' workspace entries differ at ' + (rel || '.'))
  for (const e of left) {
    const child = rel ? Path.join(rel, e.name) : e.name
    const lPath = Path.join(leftRoot, child)
    const rPath = Path.join(rightRoot, child)

    if (e.isDirectory())
      compareDirs(label, leftRoot, rightRoot, child)
    else {
      const lb = Fs.readFileSync(lPath)
      const rb = Fs.readFileSync(rPath)

      check(Buffer.compare(lb, rb) === 0, label + ' workspace file differs: ' + child)
    }
  }
}

function compareScenario(tmp, cbin, name, scenarioPath) {
  const cwork = Path.join(tmp, 'parity-' + name + '-cwork')
  const gwork = Path.join(tmp, 'parity-' + name + '-gwork')

  Fs.mkdirSync(cwork, { recursive: true })
  Fs.mkdirSync(gwork, { recursive: true })
  const cPrefix = Path.join(tmp, 'parity-' + name + '-c')
  const gPrefix = Path.join(tmp, 'parity-' + name + '-g')
  const run = (bin, work, prefix) => spawnSync(bin, [
    'run', scenarioPath, '--work', work,
    '--state', prefix + '.state', '--frame', prefix + '.frame', '--trace', prefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })
  const c = run(cbin, cwork, cPrefix)
  const g = run(binary, gwork, gPrefix)

  check(c.status === 0, name + ': C baseline failed: ' + (c.stderr || c.stdout || ''))
  check(g.status === c.status, name + ': exit status differs: C=' + c.status + ' Go=' + g.status)
  check(c.stdout === g.stdout && c.stderr === g.stderr,
    name + ': stdout/stderr differs from C baseline')
  for (const ext of [ 'state', 'frame', 'trace' ]) {
    const cb = Fs.readFileSync(cPrefix + '.' + ext)
    const gb = Fs.readFileSync(gPrefix + '.' + ext)

    check(Buffer.compare(cb, gb) === 0, name + ': .' + ext + ' differs from C baseline')
  }
  compareDirs(name, cwork, gwork)
  const contract = spawnSync(Process.execPath, [
    contractScript, 'check',
    gPrefix + '.state', gPrefix + '.frame', gPrefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })

  check(contract.status === 0, name + ': contract check failed: ' +
    (contract.stderr || contract.stdout || '').trim())
}

function testCanonicalParity(root) {
  const tmp = Path.join(root, 'parity')

  Fs.mkdirSync(tmp, { recursive: true })
  const cbin = compileBaseline(tmp)
  const scenarios = [
    [ 'open-edit-save', Path.join(repoRoot, 'scenarios', 'open-edit-save.scn') ],
    [ 'search-forward', Path.join(repoRoot, 'host-wayland', 'search-forward.scn') ],
    [ 'events-all', Path.join(repoRoot, 'scenarios', 'examples', 'events-all.scn') ],
  ]

  for (const [ name, scenarioPath ] of scenarios)
    compareScenario(tmp, cbin, name, scenarioPath)
  console.log('dir-sort-check: PASS canonical scenario state/frame/trace parity on ' +
    scenarios.length + ' existing fixtures')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const tempDir = tempRoot('main')

  try {
    await testStdioSort(tempDir)
    await testReadOnly(tempDir)
    await testConfine(tempDir)
    await testRestore(tempDir)
    await testWatcherPreserve(tempDir)
    testCanonicalParity(tempDir)
    console.log('dir-sort-check: PASS all M7-T6 Dir sort time/direction checks')
  }
  finally {
    Fs.rmSync(tempDir, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('dir-sort-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
