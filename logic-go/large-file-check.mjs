#!/usr/bin/env node

// M7-T15 service/core large-file foundation check. Deterministic, Node stdlib
// only, accepts the service binary path (and optional --baseline BIN,
// --stress / TRICH_LARGE_STRESS=1 for the 10 MiB / 200k-line run). Covers the
// per-buffer line index, undo byte budget, shared snapshot JSON encoding, and
// canonical v0 parity:
//
// - 1 MiB / 20k-line (and stress 10 MiB / 200k-line) open, view, middle
//   set-point/edit/save byte-exact, scroll clamp, undo/redo, state/frame sync;
// - 1 MiB single-line UTF-8 view/point/edit/save;
// - many panes/tabs + repeated snapshots + two subscribers sharing event
//   snapshot bytes;
// - repeated edits: bounded undo count/RSS instead of retaining full snapshots
//   per edit;
// - invalid UTF-8/control/CRLF/tab consistency with legacy point/line/column
//   and byte-exact edit/save/undo;
// - canonical state/frame/trace parity vs the C baseline on existing fixtures;
// - socket token non-leak through responses/events/restore/logs.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const sliceDir = Path.join(repoRoot, 'slice')

let binaryArg = null
let baselineArg = null
let stress = Process.env.TRICH_LARGE_STRESS === '1'

for (let i = 2; i < Process.argv.length; i++) {
  const arg = Process.argv[ i ]

  if (arg === '--stress') {
    stress = true
    continue
  }
  if (arg === '--no-stress') {
    stress = false
    continue
  }
  if (arg === '--baseline') {
    baselineArg = Process.argv[ ++i ]
    continue
  }
  if (arg.startsWith('--')) {
    fail('unknown option: ' + arg)
  }
  if (binaryArg == null) {
    binaryArg = arg
    continue
  }
  if (baselineArg == null) {
    baselineArg = arg
    continue
  }
  fail('unexpected argument: ' + arg)
}

if (!baselineArg && Process.env.TRICH_LARGE_BASELINE)
  baselineArg = Process.env.TRICH_LARGE_BASELINE

const binary = Path.resolve(binaryArg || Path.join(logicDir, '.build', 'trich-service'))
const baseline = baselineArg ? Path.resolve(baselineArg) : null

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

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function msSince(t0) {
  return Math.round((nowMs() - t0) * 100) / 100
}

function rssKb(pid) {
  try {
    const status = Fs.readFileSync('/proc/' + pid + '/status', 'utf8')
    const m = status.match(/^VmRSS:\s+(\d+)\s+kB/m)

    return m ? Number(m[ 1 ]) : 0
  }
  catch {
    return 0
  }
}

function mb(kb) {
  return Math.round(kb / 10.24) / 100
}

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-large-file-' + name + '-'))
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

/* ------------------------------------------------------------------------- */
/* Protocol sessions */

class StdioSession {
  constructor(bin, work, contextID, extra = []) {
    this.lines = []
    this.waiters = []
    this.parts = []
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.counter = 0
    const args = [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--context-id', contextID,
      '--dir-watch-interval', '0', ...extra,
    ]

    this.child = spawn(bin, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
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
      let start = 0

      for (;;) {
        const nl = chunk.indexOf('\n', start)

        if (nl < 0) {
          if (start < chunk.length)
            this.parts.push(chunk.slice(start))
          break
        }
        this.parts.push(chunk.slice(start, nl))
        const raw = this.parts.join('')

        this.parts = []
        start = nl + 1
        if (raw.trim() === '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.abort(new Error('non-JSON line: ' + raw.slice(0, 200)))
          return
        }
        this.lines.push({ raw, value })
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => {
      if (this.stderr.length < 8192)
        this.stderr += chunk
    })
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

  waitFor(pred, description, timeoutMs = 30000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        resolve: v => { clearTimeout(timer); resolve(v) },
        reject: e => { clearTimeout(timer); reject(e) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description +
          ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
  }

  async request(op, fields = {}, timeoutMs = 30000) {
    const id = 'r' + (++this.counter)

    this.send({ v: 1, id, op, ...fields })
    const line = await this.waitFor(item => item.value &&
      item.value.type === 'response' && item.value.id === id,
    'response ' + op + ' id=' + id, timeoutMs)

    return line.value
  }

  async hello(role = 'edit') {
    const r = await this.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role,
    })

    check(r.ok === true, 'hello failed: ' + JSON.stringify(r).slice(0, 300))
    return r
  }

  waitEvent(pred, description, timeoutMs = 60000) {
    return this.waitFor(item => item.value && item.value.type === 'event' &&
      pred(item.value), description, timeoutMs)
  }

  async close() {
    this.child.stdin.end()
    const exit = await raceTimeout(this.exitPromise, 5000, () => fail('timeout closing stdio session'))

    check(exit.code === 0, 'stdio service exit want 0 got ' +
      JSON.stringify(exit) + ' stderr=' + this.stderr.trim())
  }
}

class SocketClient {
  constructor(socketPath) {
    this.socketPath = socketPath
    this.lines = []
    this.allRaw = []
    this.waiters = []
    this.parts = []
    this.fatal = null
    this.closed = false
    this.counter = 0
    this.socket = Net.createConnection({ path: socketPath })
    this.connectPromise = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      let start = 0

      for (;;) {
        const nl = chunk.indexOf('\n', start)

        if (nl < 0) {
          if (start < chunk.length)
            this.parts.push(chunk.slice(start))
          break
        }
        this.parts.push(chunk.slice(start, nl))
        const raw = this.parts.join('')

        this.parts = []
        start = nl + 1
        if (raw.trim() === '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON socket line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        this.allRaw.push(raw)
        this.lines.push({ raw, value })
        this.wake()
      }
    })
    this.socket.on('close', () => {
      this.closed = true
      for (const w of this.waiters.splice(0))
        w.reject(new Error('socket closed'))
    })
    this.socket.on('error', err => {
      if (this.fatal == null)
        this.fatal = err
      for (const w of this.waiters.splice(0))
        w.reject(err)
    })
  }

  async connect() {
    await this.connectPromise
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

  waitFor(pred, description, timeoutMs = 15000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        resolve: v => { clearTimeout(timer); resolve(v) },
        reject: e => { clearTimeout(timer); reject(e) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for socket ' + description))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  async request(op, fields = {}) {
    const id = 's' + (++this.counter)

    this.socket.write(JSON.stringify({ v: 1, id, op, ...fields }) + '\n')
    const line = await this.waitFor(item => item.value &&
      item.value.type === 'response' && item.value.id === id,
    'response ' + op + ' id=' + id)
    return line.value
  }

  waitEvent(pred, description, timeoutMs = 15000) {
    return this.waitFor(item => item.value && item.value.type === 'event' &&
      pred(item.value), description, timeoutMs)
  }

  destroy() {
    this.socket.destroy()
  }
}

/* ------------------------------------------------------------------------- */
/* Fixture generation and canonical reference helpers */

function makeLargeText(lineCount, targetBytes) {
  const lineLen = Math.ceil(targetBytes / lineCount)
  const bodyLen = lineLen - 1
  const pattern = '0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_'
  const parts = []

  for (let i = 0; i < lineCount; i++) {
    const prefix = 'l' + i.toString(36).padStart(6, '0') + ' '
    const body = pattern.repeat(Math.ceil(bodyLen / pattern.length)).slice(0, bodyLen)
    const line = prefix + body.slice(prefix.length)

    parts.push(line.slice(0, bodyLen), '\n')
  }
  return parts.join('')
}

function editableView(view, name) {
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
    v.buffer.name === name)
}

function collectPaneNodes(node, out = []) {
  if (!node)
    return out
  if (node.kind === 'pane') {
    out.push(node)
    return out
  }
  for (const child of node.children || [])
    collectPaneNodes(child, out)
  return out
}

function contractCheck(dir, label, stateResp) {
  const statePath = Path.join(dir, label + '.state')
  const framePath = Path.join(dir, label + '.frame')

  Fs.writeFileSync(statePath, stateResp.state, 'utf8')
  Fs.writeFileSync(framePath, stateResp.frame, 'utf8')
  const r = spawnSync(Process.execPath, [
    contractScript, 'check', statePath, framePath,
  ], { cwd: repoRoot, encoding: 'utf8' })

  check(r.status === 0, label + ': canonical contract failed: ' +
    (r.stderr || r.stdout || '').trim())
}

function utf8CpNext(buf, length, pos) {
  if (pos >= length)
    return length
  pos++
  while (pos < length && (buf[ pos ] & 0xc0) === 0x80)
    pos++
  return pos
}

function referencePointLineCol(buf, point) {
  const length = buf.length

  if (point < 0)
    point = 0
  if (point > length)
    point = length
  let line = 0
  let lineStart = 0

  for (let p = 0; p < point; p++) {
    if (buf[ p ] === 0x0a) {
      line++
      lineStart = p + 1
    }
  }
  let p = lineStart
  let col = 0

  while (p < point && p < length) {
    p = utf8CpNext(buf, length, p)
    col++
  }
  return { line, col }
}

function referenceLineCount(buf) {
  let newlines = 0

  for (let i = 0; i < buf.length; i++)
    if (buf[ i ] === 0x0a)
      newlines++
  return newlines + 1
}

/* ------------------------------------------------------------------------- */
/* Large-file sequence: open/view/edit/save/scroll/undo/redo/state */

async function runLargeSequence(opts) {
  const { bin, root, name, lineCount, targetBytes, label } = opts
  const dir = Path.join(root, name)
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  const original = makeLargeText(lineCount, targetBytes)
  const file = 'large.txt'

  Fs.writeFileSync(Path.join(work, file), original, 'utf8')
  const originalBytes = Buffer.byteLength(original)
  const s = new StdioSession(bin, work, 'ctx-' + name)

  try {
    await s.hello('edit')
    const metrics = { label, bytes: originalBytes, lines: lineCount }

    let t0 = nowMs()
    let r = await s.request('open', { path: file, base_seq: 0 }, 120000)

    metrics.open_ms = msSince(t0)
    check(r.ok === true, label + ' open failed: ' + JSON.stringify(r).slice(0, 300))
    let seq = r.seq
    let v = r.view

    // makeLargeText ends with a trailing newline, so canonical split line
    // count is lineCount+1 (the final empty line after the last '\n').
    const expectedLines = lineCount + 1

    check(v.buffer && v.buffer.text === original, label + ': open buffer text mismatch')
    check(v.point.offset === 0 && v.point.line === 0 && v.point.col === 0,
      label + ': open point mismatch ' + JSON.stringify(v.point))
    check(v.views.find(x => x.kind === 'editable').line_count === expectedLines,
      label + ': surface line_count mismatch want ' + expectedLines)
    check(v.rows.length === v.size.rows, label + ': view rows length mismatch')
    metrics.rss_open_kb = rssKb(s.child.pid)

    t0 = nowMs()
    r = await s.request('view', {}, 120000)
    metrics.view_ms = msSince(t0)
    check(r.ok === true && r.view.buffer.text === original,
      label + ': view op mismatch')

    const lineLen = Math.ceil(targetBytes / lineCount)
    const midLine = Math.floor(lineCount / 2)
    const midOffset = midLine * lineLen + 5
    const expectedMid = referencePointLineCol(Buffer.from(original, 'utf8'), midOffset)

    check(expectedMid.line === midLine && expectedMid.col === 5,
      label + ': bad reference middle point')

    t0 = nowMs()
    r = await s.request('apply', {
      event: [ 'command', 'set-point', midOffset ], base_seq: seq,
    }, 120000)
    metrics.setpoint_ms = msSince(t0)
    check(r.ok === true, label + ': set-point failed')
    seq = r.seq
    check(r.view.point.offset === midOffset &&
      r.view.point.line === expectedMid.line &&
      r.view.point.col === expectedMid.col,
    label + ': middle point mismatch ' + JSON.stringify(r.view.point))
    check(r.view.cursor.y === Math.min(expectedMid.line, r.view.viewport.buffer_rows - 1),
      label + ': cursor y mismatch')

    const insert = 'MID\nEDIT'
    const expectedAfter = original.slice(0, midOffset) + insert + original.slice(midOffset)
    const expectedAfterBytes = Buffer.from(expectedAfter, 'utf8')

    t0 = nowMs()
    r = await s.request('apply', { event: [ 'type', insert ], base_seq: seq }, 120000)
    metrics.edit_ms = msSince(t0)
    check(r.ok === true, label + ': edit failed')
    seq = r.seq
    check(r.view.buffer.text === expectedAfter, label + ': edited buffer text mismatch')
    check(r.view.point.offset === midOffset + insert.length &&
      r.view.point.line === midLine + 1 && r.view.point.col === 4,
    label + ': edited point mismatch ' + JSON.stringify(r.view.point))
    const surf = r.view.views.find(x => x.kind === 'editable')
    const editedLines = expectedLines + 1

    check(surf.line_count === editedLines,
      label + ': edited surface line_count mismatch want ' + editedLines)
    check(surf.buffer.text === expectedAfter,
      label + ': surface buffer text mismatch')

    t0 = nowMs()
    r = await s.request('save', { base_seq: seq }, 120000)
    metrics.save_ms = msSince(t0)
    check(r.ok === true, label + ': save failed')
    seq = r.seq
    check(Buffer.compare(Fs.readFileSync(Path.join(work, file)), expectedAfterBytes) === 0,
      label + ': saved bytes not exact')

    const viewID = editableView(r.view, file).id

    t0 = nowMs()
    r = await s.request('view-scroll', { view: viewID, dy: 500, base_seq: seq }, 120000)
    metrics.scroll_ms = msSince(t0)
    check(r.ok === true, label + ': view-scroll failed')
    seq = r.seq
    const pane = collectPaneNodes(r.view.layout.root)
      .find(p => p.view === viewID)

    check(pane.viewport.modeline_rows === 1 &&
      pane.viewport.content_rows === Math.max(0, pane.viewport.rows - 1),
      label + ': pane content/modeline geometry mismatch ' + JSON.stringify(pane.viewport))
    const paneRows = pane.viewport.content_rows || Math.max(1, pane.viewport.rows - 1)

    check(r.scroll.y === Math.min(500, Math.max(0, editedLines - paneRows)),
      label + ': scroll y mismatch ' + JSON.stringify(r.scroll))
    check(pane.viewport.first_line === r.scroll.y,
      label + ': scroll layout viewport mismatch')

    r = await s.request('view-scroll', { view: viewID, dy: 100000000, base_seq: seq }, 120000)
    check(r.ok === true && r.scroll.y === Math.max(0, editedLines - paneRows),
      label + ': scroll bottom clamp mismatch')
    seq = r.seq

    t0 = nowMs()
    r = await s.request('apply', { event: [ 'key', 'C-/' ], base_seq: seq }, 120000)
    metrics.undo_ms = msSince(t0)
    check(r.ok === true, label + ': undo failed')
    seq = r.seq
    check(r.view.buffer.text === original, label + ': undo text mismatch')
    check(r.view.point.offset === midOffset &&
      r.view.point.line === midLine && r.view.point.col === 5,
    label + ': undo point mismatch')
    check(r.view.modified === false, label + ': undo modified mismatch')

    t0 = nowMs()
    r = await s.request('apply', { event: [ 'key', 'C-x C-r' ], base_seq: seq }, 120000)
    metrics.redo_ms = msSince(t0)
    check(r.ok === true, label + ': redo failed')
    seq = r.seq
    check(r.view.buffer.text === expectedAfter, label + ': redo text mismatch')
    // The edit was saved before undo, so the redo snapshot carries modified=0.
    check(r.view.modified === false, label + ': redo modified mismatch')

    t0 = nowMs()
    r = await s.request('state', {}, 120000)
    metrics.state_ms = msSince(t0)
    check(r.ok === true, label + ': state failed')
    check(r.state.includes('(buffer "large.txt"') && r.frame.includes('(frame'),
      label + ': state/frame missing buffer')
    contractCheck(dir, name + '-state', r)
    metrics.rss_end_kb = rssKb(s.child.pid)
    metrics.total_ms = Math.round(metrics.open_ms + metrics.view_ms +
      metrics.setpoint_ms + metrics.edit_ms + metrics.save_ms +
      metrics.scroll_ms + metrics.undo_ms + metrics.redo_ms +
      metrics.state_ms)

    return metrics
  }
  finally {
    try {
      await s.close()
    }
    catch {
      s.child.kill('SIGKILL')
    }
  }
}

/* ------------------------------------------------------------------------- */
/* Single 1 MiB UTF-8 line */

async function runSingleLine(root) {
  const dir = Path.join(root, 'single-line')
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  const content = 'é'.repeat(524288)
  const originalBytes = Buffer.from(content, 'utf8')

  check(originalBytes.length === 1024 * 1024, 'single-line fixture size mismatch')
  Fs.writeFileSync(Path.join(work, 'one.txt'), originalBytes)
  const s = new StdioSession(binary, work, 'ctx-single-line')

  try {
    await s.hello('edit')
    let r = await s.request('open', { path: 'one.txt', base_seq: 0 }, 120000)

    check(r.ok === true, 'single-line open failed')
    let seq = r.seq
    let v = r.view

    check(v.buffer.text === content, 'single-line text mismatch')
    check(v.views.find(x => x.kind === 'editable').line_count === 1,
      'single-line line_count mismatch')
    check(v.views.find(x => x.kind === 'editable').lines.length === 1,
      'single-line surface lines mismatch')

    const midByte = 512 * 1024
    r = await s.request('apply', {
      event: [ 'command', 'set-point', midByte ], base_seq: seq,
    }, 120000)
    check(r.ok === true, 'single-line set-point failed')
    seq = r.seq
    check(r.view.point.offset === midByte && r.view.point.line === 0 &&
      r.view.point.col === midByte / 2,
    'single-line middle point mismatch ' + JSON.stringify(r.view.point))
    check(r.view.cursor.x === Math.min(midByte / 2, r.view.size.cols - 1) &&
      r.view.cursor.y === 0, 'single-line cursor mismatch')

    r = await s.request('apply', {
      event: [ 'command', 'set-point', originalBytes.length ], base_seq: seq,
    }, 120000)
    check(r.ok === true && r.view.point.line === 0 &&
      r.view.point.col === 524288, 'single-line end point mismatch')
    seq = r.seq

    const expected = content.slice(0, 262144) + 'Z' + content.slice(262144)
    const expectedBytes = Buffer.from(expected, 'utf8')

    r = await s.request('apply', {
      event: [ 'command', 'set-point', 524288 ], base_seq: seq,
    }, 120000)
    seq = r.seq
    r = await s.request('apply', {
      event: [ 'type', 'Z' ], base_seq: seq,
    }, 120000)
    check(r.ok === true && r.view.buffer.text === expected &&
      r.view.point.col === 262145, 'single-line edit mismatch')
    seq = r.seq
    r = await s.request('save', { base_seq: seq }, 120000)
    check(r.ok === true, 'single-line save failed')
    seq = r.seq
    check(Buffer.compare(Fs.readFileSync(Path.join(work, 'one.txt')), expectedBytes) === 0,
      'single-line saved bytes not exact')

    r = await s.request('state', {}, 120000)
    check(r.ok === true, 'single-line state failed')
    contractCheck(dir, 'single-line', r)
    await s.close()
  }
  catch (err) {
    s.child.kill('SIGKILL')
    throw err
  }
  console.log('large-file-check: PASS 1MiB single-line UTF-8 view/point/edit/save')
}

/* ------------------------------------------------------------------------- */
/* Many panes/tabs, repeated snapshots, two subscribers sharing event bytes */

async function runManyPanesSnapshots(root) {
  const dir = Path.join(root, 'many')
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  const files = []

  for (let i = 0; i < 4; i++) {
    const name = 'f' + i + '.txt'
    const text = makeLargeText(2000, 100 * 1024)

    Fs.writeFileSync(Path.join(work, name), text, 'utf8')
    files.push({ name, text, lines: 2001 })
  }

  const s = new StdioSession(binary, work, 'ctx-many')

  try {
    await s.hello('edit')
    let r = await s.request('open-file', { path: files[ 0 ].name }, 30000)

    check(r.ok === true, 'many open f0 failed')
    let seq = r.seq
    const v0 = r.view_id
    const v1 = editableView(r.view, files[ 0 ].name).id

    r = await s.request('open-file', { path: files[ 1 ].name, base_seq: seq }, 30000)
    check(r.ok === true, 'many open f1 failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const v2 = r.view_id

    r = await s.request('open-file', {
      path: files[ 2 ].name, open_in: 'split', orientation: 'vertical', base_seq: seq,
    }, 30000)
    check(r.ok === true, 'many open f2 split failed')
    seq = r.seq
    const v3 = r.view_id

    r = await s.request('open-file', {
      path: files[ 3 ].name, open_in: 'split', orientation: 'horizontal', base_seq: seq,
    }, 30000)
    check(r.ok === true, 'many open f3 split failed')
    seq = r.seq
    const v4 = r.view_id

    const panes = collectPaneNodes(r.view.layout.root)

    check(panes.length === 3, 'many panes count mismatch: ' + panes.length)
    check(v1 && v2 && v3 && v4, 'many view ids missing')
    check(v0 && r.view.views.filter(x => x.kind === 'editable').length === 4,
      'many editable view count mismatch')
    for (const f of files) {
      const ev = editableView(r.view, f.name)

      check(ev && ev.line_count === f.lines && ev.buffer.text === f.text,
        'many file view mismatch: ' + f.name)
    }

    const sub0 = await s.request('subscribe', {})

    check(sub0.ok === true && sub0.subscriber === 'sub-0', 'sub0 failed')
    const ev0 = await s.waitEvent(e => e.seq === seq && e.subscriber === 'sub-0',
      'initial event sub-0', 60000)
    const sub1 = await s.request('subscribe', {})

    check(sub1.ok === true && sub1.subscriber === 'sub-1', 'sub1 failed')
    const ev1 = await s.waitEvent(e => e.seq === seq && e.subscriber === 'sub-1',
      'initial event sub-1', 60000)

    check(ev0.value.state === ev1.value.state &&
      ev0.value.frame === ev1.value.frame &&
      JSON.stringify(ev0.value.view) === JSON.stringify(ev1.value.view),
    'subscriber initial event snapshot mismatch')
    check(ev0.raw === ev1.raw.replace('"subscriber":"sub-1"', '"subscriber":"sub-0"'),
    'subscriber events did not share identical template bytes')

    // Edit f0 and check both subscribers get identical snapshot fields, with
    // raw event lines differing only in the subscriber id.
    const f0View = editableView(r.view, files[ 0 ].name).id

    r = await s.request('focus', { view: f0View, base_seq: seq }, 30000)
    check(r.ok === true, 'many focus failed')
    seq = r.seq
    r = await s.request('apply', {
      event: [ 'command', 'set-point', 5 ], base_seq: seq,
    }, 30000)
    check(r.ok === true, 'many set-point failed')
    seq = r.seq
    r = await s.request('apply', { event: [ 'type', 'Q' ], base_seq: seq }, 30000)
    check(r.ok === true, 'many edit failed')
    seq = r.seq
    const editedSeq = seq
    const editEv0 = await s.waitEvent(e => e.seq === editedSeq &&
      e.subscriber === 'sub-0', 'edit event sub-0', 30000)
    const editEv1 = await s.waitEvent(e => e.seq === editedSeq &&
      e.subscriber === 'sub-1', 'edit event sub-1', 30000)

    check(editEv0.value.state === editEv1.value.state &&
      editEv0.value.frame === editEv1.value.frame &&
      JSON.stringify(editEv0.value.view) === JSON.stringify(editEv1.value.view),
    'edit subscriber event snapshot mismatch')
    check(editEv0.raw === editEv1.raw.replace('"subscriber":"sub-1"', '"subscriber":"sub-0"'),
    'edit subscriber event raw bytes differ beyond subscriber id')
    check(editEv0.value.view.buffer.text ===
      files[ 0 ].text.slice(0, 5) + 'Q' + files[ 0 ].text.slice(5),
    'edit event view text mismatch')

    // Repeated snapshots after the edit (state + view) stay correct and
    // exercise line-index lookups for all 4 views/3 panes.
    const t0 = nowMs()
    let lastState = null

    for (let i = 0; i < 8; i++) {
      const v = await s.request('view', {}, 30000)

      check(v.ok === true && v.view.views.length === 4, 'many repeated view failed')
      lastState = await s.request('state', {}, 30000)
      check(lastState.ok === true && lastState.seq === editedSeq,
        'many repeated state failed')
    }
    const repeatedMs = msSince(t0)

    contractCheck(dir, 'many', lastState)
    await s.close()
    console.log('large-file-check: PASS many panes/tabs + repeated snapshots ' +
      '(8x view+state in ' + repeatedMs + 'ms, shared subscriber event bytes)')
  }
  catch (err) {
    s.child.kill('SIGKILL')
    throw err
  }
}

/* ------------------------------------------------------------------------- */
/* Repeated edits: undo budget / bounded RSS / small-file undo semantics */

async function runRepeatedEdits(opts) {
  const { bin, root, name, lineCount, targetBytes, edits, expectBounded, label } = opts
  const dir = Path.join(root, name)
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  const original = makeLargeText(lineCount, targetBytes)

  Fs.writeFileSync(Path.join(work, 'repeat.txt'), original, 'utf8')
  const s = new StdioSession(bin, work, 'ctx-' + name)

  try {
    await s.hello('edit')
    let r = await s.request('open', { path: 'repeat.txt', base_seq: 0 }, 120000)

    check(r.ok === true, 'repeat open failed')
    let seq = r.seq
    const rssBefore = rssKb(s.child.pid)
    let rssPeak = rssBefore
    const t0 = nowMs()

    for (let i = 0; i < edits; i++) {
      r = await s.request('apply', { event: [ 'type', 'x' ], base_seq: seq }, 120000)
      check(r.ok === true, 'repeat edit ' + i + ' failed')
      seq = r.seq
      if ((i + 1) % 4 === 0) {
        const rss = rssKb(s.child.pid)

        if (rss > rssPeak)
          rssPeak = rss
      }
    }
    const editMs = msSince(t0)
    const rssAfterEdits = rssKb(s.child.pid)
    const editedText = original.slice(0, edits) + original.slice(edits)
    // Typing 'x' edits at point 0 repeatedly prepends: after edits, text is
    // 'x'.repeat(edits) + original. (Point moves forward each time, so each
    // insertion lands after prior insertions.)
    const expectedEdited = 'x'.repeat(edits) + original

    r = await s.request('view', {}, 120000)
    check(r.ok === true && r.view.buffer.text === expectedEdited,
      label + ': repeated edit text mismatch')

    let prevText = r.view.buffer.text
    let effectiveUndos = 0
    let noUndo = false

    for (let i = 0; i < edits + 4; i++) {
      r = await s.request('apply', { event: [ 'key', 'C-/' ], base_seq: seq }, 120000)
      check(r.ok === true, label + ': undo ' + i + ' failed')
      seq = r.seq
      if (i === 0 && prevText !== editedText)
        prevText = editedText
      if (r.view.buffer.text !== prevText) {
        effectiveUndos++
        prevText = r.view.buffer.text
      }
      else {
        noUndo = true
        break
      }
    }

    check(effectiveUndos >= 1, label + ': no undo available')
    if (expectBounded) {
      check(effectiveUndos < edits - 4, label + ': undo depth was not byte-bounded' +
        ' effective=' + effectiveUndos + ' edits=' + edits)
      check(effectiveUndos <= 20, label + ': undo byte budget retained too many snapshots: ' +
        effectiveUndos)
      check(noUndo, label + ': undo loop did not reach no-undo')
      const growthKb = rssAfterEdits - rssBefore

      check(growthKb < 192 * 1024, label + ': RSS growth over edit loop not bounded: ' +
        mb(growthKb) + 'MiB')
    }

    // Redo after the final effective undo must restore the last edited state.
    const beforeRedo = r.view.buffer.text

    r = await s.request('apply', { event: [ 'key', 'C-x C-r' ], base_seq: seq }, 120000)
    check(r.ok === true, label + ': redo after undo failed')
    seq = r.seq
    check(r.view.buffer.text !== beforeRedo,
      label + ': redo after undo did not restore text')

    const rssFinal = rssKb(s.child.pid)

    await s.close()
    return {
      label,
      edits,
      effectiveUndos,
      rssBeforeKb: rssBefore,
      rssPeakKb: rssPeak,
      rssAfterEditsKb: rssAfterEdits,
      rssFinalKb: rssFinal,
      editMs,
      totalMs: msSince(t0),
    }
  }
  catch (err) {
    s.child.kill('SIGKILL')
    throw err
  }
}

async function runSmallUndoRedo(root) {
  const dir = Path.join(root, 'small-undo')
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'abc\ndef\n', 'utf8')
  const s = new StdioSession(binary, work, 'ctx-small-undo')

  try {
    await s.hello('edit')
    let r = await s.request('open', { path: 'a.txt', base_seq: 0 })

    check(r.ok === true, 'small open failed')
    let seq = r.seq
    const states = [ r.view.buffer.text ]

    for (const ch of [ '1', '2', '3', '4', '5' ]) {
      r = await s.request('apply', { event: [ 'type', ch ], base_seq: seq })

      check(r.ok === true, 'small edit failed')
      seq = r.seq
      states.push(r.view.buffer.text)
    }
    for (let i = states.length - 2; i >= 0; i--) {
      r = await s.request('apply', { event: [ 'key', 'C-/' ], base_seq: seq })
      check(r.ok === true && r.view.buffer.text === states[ i ],
        'small undo state mismatch at ' + i)
      seq = r.seq
    }
    check(r.view.modified === false, 'small undo modified mismatch')
    for (let i = 1; i < states.length; i++) {
      r = await s.request('apply', { event: [ 'key', 'C-x C-r' ], base_seq: seq })
      check(r.ok === true && r.view.buffer.text === states[ i ],
        'small redo state mismatch at ' + i)
      seq = r.seq
    }
    check(r.view.modified === true, 'small redo modified mismatch')
    await s.close()
  }
  catch (err) {
    s.child.kill('SIGKILL')
    throw err
  }
  console.log('large-file-check: PASS small-file undo/redo semantics preserved')
}

/* ------------------------------------------------------------------------- */
/* Invalid UTF-8 / controls / CRLF / tabs consistency */

async function runInvalidUTF8Controls(root) {
  const dir = Path.join(root, 'edge')
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  const bytes = Buffer.concat([
    Buffer.from('first\tCRLF\r\n', 'latin1'),
    Buffer.from([ 0x80, 0x81, 0xff ]),
    Buffer.from('end\n', 'latin1'),
    Buffer.from('tab\tctrl\x01\x7f\n', 'latin1'),
    Buffer.from('caf\u00e9\n', 'utf8'),
    Buffer.from([ 0xc3, 0x28, 0x0a ]),
    Buffer.from('no-trailing', 'latin1'),
  ])

  Fs.writeFileSync(Path.join(work, 'edge.bin'), bytes)
  const s = new StdioSession(binary, work, 'ctx-edge')

  try {
    await s.hello('edit')
    let r = await s.request('open', { path: 'edge.bin', base_seq: 0 })

    check(r.ok === true, 'edge open failed')
    let seq = r.seq
    const expectedLines = referenceLineCount(bytes)

    check(r.view.views.find(x => x.kind === 'editable').line_count === expectedLines,
      'edge line_count mismatch want ' + expectedLines)
    check(r.view.views.find(x => x.kind === 'editable').lines.length === expectedLines,
      'edge surface lines mismatch')

    const offsets = new Set([
      0, 1, 5, 6, 9, 10, 11, 14, 15, 17, 18, 22, 23, 27, 28, 29, bytes.length - 1,
      bytes.length,
    ])

    for (const offset of offsets) {
      const expected = referencePointLineCol(bytes, offset)

      r = await s.request('apply', {
        event: [ 'command', 'set-point', offset ], base_seq: seq,
      })
      check(r.ok === true, 'edge set-point ' + offset + ' failed')
      seq = r.seq
      check(r.view.point.offset === offset &&
        r.view.point.line === expected.line &&
        r.view.point.col === expected.col,
      'edge point mismatch at ' + offset + ' want ' +
        JSON.stringify(expected) + ' got ' + JSON.stringify(r.view.point))
      check(r.view.cursor.y === Math.min(expected.line, r.view.viewport.buffer_rows - 1),
        'edge cursor y mismatch at ' + offset)
    }

    // Insert over a boundary inside the invalid-byte line, save byte-exact,
    // then undo and save original bytes back.
    const insAt = 16
    const insText = 'X\t\u00e9\r\nY'
    const expectedEdited = Buffer.concat([
      bytes.subarray(0, insAt),
      Buffer.from(insText, 'utf8'),
      bytes.subarray(insAt),
    ])

    r = await s.request('apply', { event: [ 'command', 'set-point', insAt ], base_seq: seq })
    seq = r.seq
    r = await s.request('apply', { event: [ 'type', insText ], base_seq: seq })
    check(r.ok === true, 'edge edit failed')
    seq = r.seq
    const pointAfter = referencePointLineCol(expectedEdited, insAt +
      Buffer.byteLength(insText, 'utf8'))

    check(r.view.point.offset === insAt + Buffer.byteLength(insText, 'utf8') &&
      r.view.point.line === pointAfter.line &&
      r.view.point.col === pointAfter.col,
    'edge edit point mismatch ' + JSON.stringify(r.view.point) +
      ' want ' + JSON.stringify(pointAfter))
    const editedLines = referenceLineCount(expectedEdited)

    check(r.view.views.find(x => x.kind === 'editable').line_count === editedLines,
      'edge edited line_count mismatch')
    r = await s.request('save', { base_seq: seq })
    check(r.ok === true, 'edge save failed')
    seq = r.seq
    check(Buffer.compare(Fs.readFileSync(Path.join(work, 'edge.bin')), expectedEdited) === 0,
      'edge saved bytes not exact')

    r = await s.request('apply', { event: [ 'key', 'C-/' ], base_seq: seq })
    check(r.ok === true, 'edge undo failed')
    seq = r.seq
    check(r.view.views.find(x => x.kind === 'editable').line_count === expectedLines,
      'edge undo line_count mismatch')
    r = await s.request('save', { base_seq: seq })
    check(r.ok === true, 'edge undo save failed')
    seq = r.seq
    check(Buffer.compare(Fs.readFileSync(Path.join(work, 'edge.bin')), bytes) === 0,
      'edge undo saved bytes not exact')

    r = await s.request('state', {})
    check(r.ok === true, 'edge state failed')
    // Contract row-width validation assumes valid UTF-8 rows; invalid-byte
    // fixtures are checked above through legacy line/column/save semantics and
    // still have canonical state/frame present.
    check(r.state.includes('(buffer "edge.bin"') && r.frame.includes('(frame'),
      'edge canonical state/frame missing buffer')
    await s.close()
  }
  catch (err) {
    s.child.kill('SIGKILL')
    throw err
  }
  console.log('large-file-check: PASS invalid UTF-8/control/CRLF consistency')
}

/* ------------------------------------------------------------------------- */
/* Socket token non-leak */

async function startSocketService(root, work, restoreFile) {
  const base = Path.join(root, 'socket')
  const runtime = Path.join(base, 'runtime')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  const child = spawn(binary, [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', 'ctx-large-file-socket', '--role', 'command',
    '--restore-file', restoreFile, '--dir-watch-interval', '0',
  ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stdout = ''
  let stderr = ''

  child.stdout.setEncoding('utf8')
  child.stderr.setEncoding('utf8')
  child.stdout.on('data', chunk => { stdout += chunk })
  child.stderr.on('data', chunk => { stderr += chunk })
  const exitState = { info: null, promise: null }

  exitState.promise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitState.info = { code, signal }
      resolve(exitState.info)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return {
    child, runtime, socketPath, tokenPath, token, exitState,
    stdout: () => stdout, stderr: () => stderr,
  }
}

async function runSocketTokenNonLeak(root) {
  const dir = Path.join(root, 'socket-work')
  const work = Path.join(dir, 'work')

  Fs.mkdirSync(work, { recursive: true })
  const text = makeLargeText(1000, 128 * 1024)

  Fs.writeFileSync(Path.join(work, 'medium.txt'), text, 'utf8')
  const restoreFile = Path.join(root, 'socket-restore.json')
  const ctx = await startSocketService(root, work, restoreFile)
  const c = new SocketClient(ctx.socketPath)
  const ro = new SocketClient(ctx.socketPath)
  let killed = false

  try {
    await c.connect()
    await ro.connect()
    let r = await c.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'command',
      token: ctx.token,
    })

    check(r.ok === true && r.auth === 'token', 'socket hello failed')
    let seq = r.seq
    r = await ro.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'read-only',
      token: ctx.token,
    })
    check(r.ok === true, 'socket read-only hello failed')
    r = await c.request('open', { path: 'medium.txt', base_seq: seq })
    check(r.ok === true, 'socket open failed')
    seq = r.seq
    r = await c.request('subscribe', {})
    check(r.ok === true && r.subscriber === 'sub-0', 'socket subscribe failed')
    const initEv = await c.waitEvent(e => e.seq === seq && e.subscriber === 'sub-0',
      'socket initial event', 30000)

    check(initEv.value.view.buffer.text === text, 'socket event text mismatch')
    r = await c.request('apply', {
      event: [ 'command', 'set-point', 10 ], base_seq: seq,
    })
    check(r.ok === true, 'socket set-point failed')
    seq = r.seq
    r = await c.request('apply', { event: [ 'type', 'S' ], base_seq: seq })
    check(r.ok === true, 'socket edit failed')
    seq = r.seq
    const editEv = await c.waitEvent(e => e.seq === seq && e.subscriber === 'sub-0',
      'socket edit event', 30000)

    check(editEv.value.view.buffer.text === text.slice(0, 10) + 'S' + text.slice(10),
      'socket edit event text mismatch')
    const st = await c.request('state')

    check(st.ok === true, 'socket state failed')
    contractCheck(dir, 'socket', st)
    r = await c.request('restore-save')
    check(r.ok === true && Fs.existsSync(restoreFile), 'socket restore-save failed')
    check(r.restore_file === undefined || typeof r.restore_file === 'string',
      'socket restore-save unexpected field')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const allText = [
      ...c.allRaw, ...ro.allRaw, ctx.stdout(), ctx.stderr(),
      JSON.stringify(st.view), st.state, st.frame, restoreText,
      JSON.stringify(initEv.value), JSON.stringify(editEv.value),
    ].join('\n')

    check(allText.includes(ctx.token) === false,
      'socket capability token leaked into output/state/frame/view/restore')

    r = await c.request('quit')
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    const exit = await raceTimeout(ctx.exitState.promise, 5000, () => fail('timeout waiting for socket quit'))

    check(exit.code === 0, 'socket quit exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
      'socket runtime files not cleaned up')
    const afterText = [
      ...c.allRaw, ...ro.allRaw, ctx.stdout(), ctx.stderr(), restoreText,
    ].join('\n')

    check(afterText.includes(ctx.token) === false,
      'socket capability token leaked after quit')
    killed = true
    c.destroy()
    ro.destroy()
    await sCloseRestoreDelete(restoreFile)
  }
  catch (err) {
    c.destroy()
    ro.destroy()
    if (!killed && ctx.exitState.info == null)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('large-file-check: PASS socket token non-leak')
}

async function sCloseRestoreDelete(path) {
  try {
    Fs.unlinkSync(path)
  }
  catch {
    // already gone
  }
}

/* ------------------------------------------------------------------------- */
/* Canonical parity with C baseline on existing fixtures */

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
    else
      check(Buffer.compare(Fs.readFileSync(lPath), Fs.readFileSync(rPath)) === 0,
        label + ' workspace file differs: ' + child)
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
    '--state', prefix + '.state', '--frame', prefix + '.frame',
    '--trace', prefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })
  const c = run(cbin, cwork, cPrefix)
  const g = run(binary, gwork, gPrefix)

  check(c.status === 0, name + ': C baseline failed: ' + (c.stderr || c.stdout || ''))
  check(g.status === c.status, name + ': exit status differs: C=' + c.status +
    ' Go=' + g.status)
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
    [ 'multi-buffer', Path.join(repoRoot, 'scenarios', 'examples', 'multi-buffer.scn') ],
  ]

  for (const [ name, scenarioPath ] of scenarios)
    compareScenario(tmp, cbin, name, scenarioPath)
  console.log('large-file-check: PASS canonical state/frame/trace parity (' +
    scenarios.length + ' existing fixtures vs C baseline)')
}

/* ------------------------------------------------------------------------- */
/* Reporting and main */

function printMetrics(m) {
  console.log('large-file-check: METRIC ' + m.label +
    ' bytes=' + m.bytes + ' lines=' + m.lines +
    ' open=' + m.open_ms + 'ms view=' + m.view_ms + 'ms setpoint=' + m.setpoint_ms +
    'ms edit=' + m.edit_ms + 'ms save=' + m.save_ms + 'ms scroll=' + m.scroll_ms +
    'ms undo=' + m.undo_ms + 'ms redo=' + m.redo_ms + 'ms state=' + m.state_ms +
    'ms total_ops=' + m.total_ms + 'ms rss_open=' + mb(m.rss_open_kb) +
    'MiB rss_end=' + mb(m.rss_end_kb) + 'MiB')
}

function printRepeat(r) {
  console.log('large-file-check: METRIC ' + r.label +
    ' edits=' + r.edits + ' effective_undos=' + r.effectiveUndos +
    ' edit_loop=' + r.editMs + 'ms total=' + r.totalMs + 'ms' +
    ' rss_before=' + mb(r.rssBeforeKb) + 'MiB' +
    ' rss_peak=' + mb(r.rssPeakKb) + 'MiB' +
    ' rss_after_edits=' + mb(r.rssAfterEditsKb) + 'MiB' +
    ' rss_final=' + mb(r.rssFinalKb) + 'MiB')
}

function printCompare(label, newM, baseM) {
  const fields = [ 'open_ms', 'view_ms', 'setpoint_ms', 'edit_ms', 'save_ms',
    'scroll_ms', 'undo_ms', 'redo_ms', 'state_ms' ]

  console.log('large-file-check: COMPARE ' + label +
    ' ' + fields.map(f => f.replace('_ms', '') + '=' +
      newM[ f ] + 'ms/' + baseM[ f ] + 'ms').join(' ') +
    ' total=' + newM.total_ms + 'ms/' + baseM.total_ms + 'ms' +
    ' rss_end=' + mb(newM.rss_end_kb) + 'MiB/' + mb(baseM.rss_end_kb) + 'MiB')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  if (baseline)
    check(Fs.existsSync(baseline), 'missing baseline binary ' + baseline)

  const root = tempRoot('main')
  let ok = false

  try {
    testCanonicalParity(root)
    // Independent fixtures each own a unique root subdirectory; overlap them
    // so the 1MiB sequence does not serialize small edge/socket checks.
    const [ , oneMiB ] = await Promise.all([
      runSmallUndoRedo(root),
      runLargeSequence({
        bin: binary, root, name: 'one-mib', label: '1MiB/20k',
        lineCount: 20000, targetBytes: 1024 * 1024,
      }),
      runInvalidUTF8Controls(root),
      runSingleLine(root),
      runManyPanesSnapshots(root),
      runSocketTokenNonLeak(root),
    ])

    printMetrics(oneMiB)

    const repeatOne = await runRepeatedEdits({
      bin: binary, root, name: 'repeat-1mib', label: '1MiB/20k edits',
      lineCount: 20000, targetBytes: 1024 * 1024, edits: 48,
      expectBounded: true,
    })

    printRepeat(repeatOne)

    let stressMetrics = null
    let repeatStress = null

    if (stress) {
      stressMetrics = await runLargeSequence({
        bin: binary, root, name: 'ten-mib', label: '10MiB/200k',
        lineCount: 200000, targetBytes: 10 * 1024 * 1024,
      })
      printMetrics(stressMetrics)
      repeatStress = await runRepeatedEdits({
        bin: binary, root, name: 'repeat-10mib', label: '10MiB/200k edits',
        lineCount: 200000, targetBytes: 10 * 1024 * 1024, edits: 6,
        expectBounded: true,
      })
      printRepeat(repeatStress)
    }
    else {
      console.log('large-file-check: SKIP stress 10MiB/200k ' +
        '(set TRICH_LARGE_STRESS=1 or pass --stress)')
    }

    if (baseline) {
      const baseRoot = tempRoot('baseline')

      try {
        const baseOne = await runLargeSequence({
          bin: baseline, root: baseRoot, name: 'base-one-mib', label: 'baseline-1MiB/20k',
          lineCount: 20000, targetBytes: 1024 * 1024,
        })

        printMetrics(baseOne)
        printCompare('1MiB/20k', oneMiB, baseOne)
        const baseRepeat = await runRepeatedEdits({
          bin: baseline, root: baseRoot, name: 'base-repeat-1mib',
          label: 'baseline-1MiB/20k edits', lineCount: 20000,
          targetBytes: 1024 * 1024, edits: 48, expectBounded: false,
        })

        printRepeat(baseRepeat)
        if (stress && stressMetrics && repeatStress) {
          const baseStress = await runLargeSequence({
            bin: baseline, root: baseRoot, name: 'base-ten-mib',
            label: 'baseline-10MiB/200k', lineCount: 200000,
            targetBytes: 10 * 1024 * 1024,
          })

          printMetrics(baseStress)
          printCompare('10MiB/200k', stressMetrics, baseStress)
          const baseRepeatStress = await runRepeatedEdits({
            bin: baseline, root: baseRoot, name: 'base-repeat-10mib',
            label: 'baseline-10MiB/200k edits', lineCount: 200000,
            targetBytes: 10 * 1024 * 1024, edits: 6, expectBounded: false,
          })

          printRepeat(baseRepeatStress)
        }
      }
      finally {
        Fs.rmSync(baseRoot, { recursive: true, force: true })
      }
    }

    console.log('large-file-check: PASS all M7-T15 large-file foundation checks' +
      (stress ? ' (with 10MiB/200k stress)' : ''))
    ok = true
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  check(ok, 'large-file-check failed')
}

main().catch(err => {
  console.error('large-file-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
