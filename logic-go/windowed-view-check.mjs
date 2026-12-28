#!/usr/bin/env node

// M7-T16 negotiated windowed view v2 check (stdlib Node only).
// Usage: node windowed-view-check.mjs [service-binary] [--stress]
//   TRICH_WINDOWED_STRESS=1 enables the optional 10MiB/200k-line stress pass.
//
// Covers: v2 vs legacy v1 hello negotiation; 256KiB window/line caps on
// 1MiB/20k-line file; long-line UTF-8-safe display truncation with byte-exact
// edit/save; scroll/focus/tab/pane windows; explicit view-range; view-only
// events omitting state/frame while explicit state/frame stays byte-identical
// to legacy and canonical scenario output; semantic Code/Dir/attention/conflict/
// read-only/restore behavior; token non-leak; socket bounds and slow subscriber;
// payload byte/latency/RSS metrics.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
let binaryArg = null
let stress = Process.env.TRICH_WINDOWED_STRESS === '1'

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
  if (arg.startsWith('--'))
    fail('unknown option: ' + arg)
  if (binaryArg == null) {
    binaryArg = arg
    continue
  }
  fail('unexpected argument: ' + arg)
}

const binary = Path.resolve(binaryArg || Path.join(logicDir, '.build', 'trich-service'))
const WINDOW_MAX_BYTES = 256 * 1024
const WINDOW_MAX_LINE_BYTES = 4096
const WINDOW_MAX_LINES = 256
const EVENT_RAW_LIMIT = 512 * 1024

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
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
  return Fs.mkdtempSync(Path.join(base, 'trich-windowed-' + name + '-'))
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

async function waitForFile(path, timeoutMs = 6000) {
  const deadline = Date.now() + timeoutMs

  while (!Fs.existsSync(path)) {
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function makeLines(count, lineLen) {
  const lines = []

  for (let i = 0; i < count; i++) {
    const head = 'line-' + String(i).padStart(6, '0') + ' '
    const body = 'abcdefghij'.repeat(Math.ceil(lineLen / 10)).slice(0, Math.max(0, lineLen - head.length))

    lines.push((head + body).slice(0, lineLen))
  }
  return lines.join('\n') + '\n'
}

function openFileForLine(text, lineIndex) {
  // 0-based line start byte offset for ASCII/UTF-8 line files.
  let pos = 0

  for (let i = 0; i < lineIndex; i++) {
    const nl = text.indexOf('\n', pos)

    if (nl < 0)
      return text.length
    pos = nl + 1
  }
  return pos
}

class StdioClient {
  constructor(args, label = 'stdio') {
    this.label = label
    this.args = args
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.seq = 0
    this.proc = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exited = { code, signal }
        resolve(this.exited)
        for (const w of this.waiters.splice(0))
          w.reject(new Error(label + ' closed code=' + code + ' signal=' + signal +
                             ' stderr=' + this.stderr.trim().slice(0, 300)))
      })
    })
    this.proc.stdin.on('error', () => {})
    this.proc.stdout.setEncoding('utf8')
    this.proc.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.abort(new Error(label + ' non-JSON line: ' + raw.slice(0, 160)))
          return
        }
        this.lines.push({ raw, value })
        this.wake()
      }
    })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', chunk => {
      if (this.stderr.length < 16384)
        this.stderr += chunk
    })
    this.proc.on('error', err => this.abort(err))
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

  send(obj) {
    const out = { ...obj }

    if (out.id == null)
      out.id = 'r' + (++this.seq)
    this.proc.stdin.write(JSON.stringify(out) + '\n')
    return out.id
  }

  requestLine(obj, timeoutMs = 10000) {
    const id = this.send(obj)
    const pred = line => line.value && line.value.type === 'response' && line.value.id === id

    return this.waitFor(pred, 'response ' + id, timeoutMs)
  }

  async request(obj, timeoutMs = 10000) {
    const line = await this.requestLine(obj, timeoutMs)

    return line.value
  }

  waitFor(pred, description, timeoutMs = 10000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ line ] = this.lines.splice(idx, 1)

      return Promise.resolve(line)
    }
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error(this.label + ' timeout waiting for ' + description))
      }, timeoutMs)
      const w = {
        pred,
        resolve: line => { clearTimeout(timer); resolve(line) },
        reject: err => { clearTimeout(timer); reject(err) },
      }

      this.waiters.push(w)
    })
  }

  async waitEvent(pred, description, timeoutMs = 10000) {
    const line = await this.waitFor(line => line.value && line.value.type === 'event' &&
                                     pred(line.value),
                                     description || 'event', timeoutMs)

    return line
  }

  async close() {
    if (this.exited == null)
      this.proc.stdin.end()
    const timer = setTimeout(() => {
      if (this.exited == null)
        this.proc.kill('SIGKILL')
    }, 5000)
    const r = await this.exitPromise

    clearTimeout(timer)
    check(r.code === 0, this.label + ' exit code=' + r.code + ' signal=' + r.signal +
                       ' stderr=' + this.stderr.trim().slice(0, 400))
  }
}

class SocketClient {
  constructor(socketPath, token, options = {}) {
    this.socketPath = socketPath
    this.token = token
    this.label = options.label || 'socket'
    this.role = options.role || 'edit'
    this.capabilities = options.capabilities || []
    this.seq = 0
    this.pending = new Map()
    this.events = []
    this.eventWaiters = []
    this.buffer = ''
    this.stderr = ''
    this.closed = false
    this.socket = null
  }

  connect() {
    return new Promise((resolve, reject) => {
      const s = Net.createConnection(this.socketPath)
      let settled = false

      this.socket = s
      const timer = setTimeout(() => {
        if (!settled) {
          settled = true
          reject(new Error(this.label + ' connect timeout'))
        }
      }, 5000)

      s.on('connect', async () => {
        try {
          const hello = await this.request({
            v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
            role: this.role, token: this.token,
            ...(this.capabilities.length ? { capabilities: this.capabilities } : {}),
          })

          check(hello.ok === true, this.label + ' hello failed: ' + JSON.stringify(hello).slice(0, 300))
          if (!settled) {
            settled = true
            clearTimeout(timer)
            resolve(hello)
          }
        }
        catch (err) {
          if (!settled) {
            settled = true
            clearTimeout(timer)
            reject(err)
          }
        }
      })
      s.on('error', err => {
        if (!settled) {
          settled = true
          clearTimeout(timer)
          reject(err)
        }
        this.closed = true
      })
      s.on('close', () => {
        this.closed = true
        for (const [, p] of this.pending)
          p.reject(new Error(this.label + ' closed while waiting for ' + p.id))
        this.pending.clear()
        for (const w of this.eventWaiters.splice(0))
          w.reject(new Error(this.label + ' closed waiting for event'))
      })
      s.on('data', chunk => {
        this.buffer += chunk.toString('utf8')
        for (;;) {
          const nl = this.buffer.indexOf('\n')

          if (nl < 0)
            break
          const raw = this.buffer.slice(0, nl)

          this.buffer = this.buffer.slice(nl + 1)
          this.onLine(raw)
        }
      })
      s.setEncoding('utf8')
    })
  }

  onLine(raw) {
    if (this.token && raw.includes(this.token))
      fail(this.label + ' token leaked in response/event line')
    let value

    try {
      value = JSON.parse(raw)
    }
    catch {
      fail(this.label + ' non-JSON service line: ' + raw.slice(0, 160))
    }
    if (value.type === 'response') {
      const p = this.pending.get(value.id)

      if (p) {
        this.pending.delete(value.id)
        p.resolve({ raw, value })
      }
      return
    }
    if (value.type === 'event') {
      for (let i = 0; i < this.eventWaiters.length; i++) {
        const w = this.eventWaiters[ i ]

        if (w.pred(value)) {
          this.eventWaiters.splice(i, 1)
          clearTimeout(w.timer)
          w.resolve({ raw, value })
          return
        }
      }
      this.events.push({ raw, value })
    }
  }

  send(obj) {
    const out = { ...obj }

    if (out.id == null)
      out.id = 's' + (++this.seq)
    if (this.closed)
      throw new Error(this.label + ' write on closed socket')
    this.socket.write(JSON.stringify(out) + '\n')
    return out.id
  }

  requestLine(obj, timeoutMs = 10000) {
    const id = this.send(obj)

    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id)
        reject(new Error(this.label + ' timeout waiting for response ' + id))
      }, timeoutMs)

      this.pending.set(id, {
        id,
        resolve: line => { clearTimeout(timer); resolve(line) },
        reject: err => { clearTimeout(timer); reject(err) },
      })
    })
  }

  async request(obj, timeoutMs = 10000) {
    const line = await this.requestLine(obj, timeoutMs)

    return line.value
  }

  waitEvent(pred, description, timeoutMs = 10000) {
    const idx = this.events.findIndex(e => pred(e.value))

    if (idx >= 0) {
      const [ line ] = this.events.splice(idx, 1)

      return Promise.resolve(line)
    }
    return new Promise((resolve, reject) => {
      const w = { pred, resolve, reject, timer: null }

      w.timer = setTimeout(() => {
        const i = this.eventWaiters.indexOf(w)

        if (i >= 0)
          this.eventWaiters.splice(i, 1)
        reject(new Error(this.label + ' timeout waiting for ' + description))
      }, timeoutMs)
      this.eventWaiters.push(w)
    })
  }

  close() {
    if (this.socket && !this.closed)
      this.socket.destroy()
    this.closed = true
  }
}

class SocketService {
  constructor(args, label = 'svc') {
    this.label = label
    this.socketPath = args[ args.indexOf('--socket') + 1 ]
    this.tokenPath = Path.join(args[ args.indexOf('--runtime-dir') + 1 ], 'token')
    this.stderr = ''
    this.proc = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.proc.stdout.on('data', () => {})
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => resolve({ code, signal }))
    })
  }

  async start() {
    await waitForFile(this.socketPath)
    await waitForFile(this.tokenPath)
    this.token = Fs.readFileSync(this.tokenPath, 'utf8').trim()
    return this
  }

  async stop() {
    if (this.proc.exitCode == null)
      this.proc.kill('SIGTERM')
    const timer = setTimeout(() => {
      if (this.proc.exitCode == null)
        this.proc.kill('SIGKILL')
    }, 3000)
    const r = await this.exitPromise

    clearTimeout(timer)
    return r
  }
}

async function helloSession(client, extra = {}) {
  const h = await client.request({
    v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role: extra.role || 'edit', ...extra,
  })

  check(h.ok === true, 'hello failed: ' + JSON.stringify(h).slice(0, 300))
  return h
}

function checkEntryWindows(view, context) {
  check(view && view.view_schema === 2, context + ': expected view_schema 2')
  for (const e of view.views || []) {
    if (e.viewport) {
      const isDir = e.kind === 'listing' && e.listing
      const wantModeline = isDir ? 0 : 1
      const wantContent = isDir ? e.viewport.rows
                                : Math.max(0, e.viewport.rows - 1)

      check(e.viewport.modeline_rows === wantModeline &&
        e.viewport.content_rows === wantContent,
        context + ': bad pane content/modeline geometry ' + JSON.stringify(e.viewport))
    }
    if (e.window) {
      const w = e.window

      check(typeof w.start_line === 'number' && w.start_line >= 0, context + ': bad window start_line')
      check(Array.isArray(w.lines), context + ': window lines not array')
      check(w.lines.length <= WINDOW_MAX_LINES, context + ': window lines exceed max_lines ' + w.lines.length)
      check(typeof w.line_count === 'number' && w.line_count >= 1, context + ': bad window line_count')
      check(typeof w.content_revision === 'number' && w.content_revision >= 1,
            context + ': bad content_revision')
      check(w.limits && w.limits.max_lines === WINDOW_MAX_LINES &&
            w.limits.max_line_bytes === WINDOW_MAX_LINE_BYTES &&
            w.limits.max_bytes === WINDOW_MAX_BYTES,
            context + ': window limits mismatch')
      let total = 0

      for (const line of w.lines) {
        const bytes = Buffer.byteLength(line, 'utf8')

        check(bytes <= WINDOW_MAX_LINE_BYTES, context + ': window line too long ' + bytes)
        total += bytes
      }
      check(total <= WINDOW_MAX_BYTES, context + ': window bytes exceed budget')
      check(e.lines == null, context + ': active window entry still carries full lines[]')
    }
    if (e.buffer)
      check(!Object.hasOwn(e.buffer, 'text'), context + ': entry buffer still carries text')
  }
  if (view.buffer)
    check(!Object.hasOwn(view.buffer, 'text'), context + ': top-level buffer still carries text')
}

function activeEntriesByPane(view) {
  // Return entries that have a window, and ensure inactive entries lack one.
  const activeIds = new Set()

  const walk = node => {
    if (!node)
      return
    if (node.kind === 'pane') {
      if (node.view)
        activeIds.add(node.view)
      return
    }
    for (const c of node.children || [])
      walk(c)
  }

  walk(view.layout && view.layout.root)
  if (view.active_view)
    activeIds.add(view.active_view)
  return activeIds
}

function assertWindowContract(view, context) {
  checkEntryWindows(view, context)
  check(Array.isArray(view.views) && view.views.length > 0, context + ': no views')
  const activeIds = activeEntriesByPane(view)

  for (const e of view.views) {
    const active = activeIds.has(e.id)

    check(typeof e.line_count === 'number' && e.line_count >= 1, context + ': entry missing line_count')
    if (active)
      check(e.window != null, context + ': active entry ' + e.id + ' missing window')
    else {
      check(e.window == null, context + ': inactive entry ' + e.id + ' has window')
      check(e.lines == null, context + ': inactive entry ' + e.id + ' has lines')
    }
  }
}

function sourceLinesForFile(text) {
  if (text === '')
    return [ '' ]
  return text.split('\n')
}

const VIEW_POINT_TAB_WIDTH = 8

function joinByteLines(lines, trailingNewline) {
  const parts = []

  for (let i = 0; i < lines.length; i++) {
    parts.push(lines[ i ])
    if (i < lines.length - 1 || trailingNewline)
      parts.push(Buffer.from('\n'))
  }
  return Buffer.concat(parts)
}

function splitByteLines(buf) {
  const out = []
  let start = 0

  for (let i = 0; i < buf.length; i++) {
    if (buf[ i ] === 0x0a) {
      out.push({ start, end: i, bytes: buf.subarray(start, i) })
      start = i + 1
    }
  }
  out.push({ start, end: buf.length, bytes: buf.subarray(start, buf.length) })
  return out
}

function utf8StepBytes(buf, pos) {
  if (pos >= buf.length)
    return buf.length
  pos++
  while (pos < buf.length && (buf[ pos ] & 0xc0) === 0x80)
    pos++
  return pos
}

function refViewPointLine(lineBytes, wantCol) {
  let pos = 0
  let col = 0
  let insideTab = false

  while (pos < lineBytes.length && col < wantCol) {
    if (lineBytes[ pos ] === 0x09) {
      const adv = VIEW_POINT_TAB_WIDTH - (col % VIEW_POINT_TAB_WIDTH)

      if (col + adv > wantCol) {
        insideTab = true
        break
      }
      col += adv
      pos++
    }
    else {
      pos = utf8StepBytes(lineBytes, pos)
      col++
    }
  }
  let effCol

  if (insideTab)
    effCol = wantCol
  else if (col < wantCol)
    effCol = col
  else
    effCol = wantCol
  return { offset: pos, col: effCol }
}

function refLineWidth(lineBytes) {
  let pos = 0
  let col = 0

  while (pos < lineBytes.length) {
    if (lineBytes[ pos ] === 0x09) {
      col += VIEW_POINT_TAB_WIDTH - (col % VIEW_POINT_TAB_WIDTH)
      pos++
    }
    else {
      pos = utf8StepBytes(lineBytes, pos)
      col++
    }
  }
  return col
}

function refViewPoint(fileBuf, line, col) {
  const lines = splitByteLines(fileBuf)
  const lineCount = lines.length

  if (line >= lineCount) {
    const last = lineCount - 1

    return {
      line: last,
      col: refLineWidth(lines[ last ].bytes),
      offset: fileBuf.length,
      line_start: lines[ last ].start,
      line_end: fileBuf.length,
      line_count: lineCount,
    }
  }
  const mapped = refViewPointLine(lines[ line ].bytes, col)

  return {
    line,
    col: mapped.col,
    offset: lines[ line ].start + mapped.offset,
    line_start: lines[ line ].start,
    line_end: lines[ line ].end,
    line_count: lineCount,
  }
}

function checkViewPointResponse(r, expected, context) {
  check(r.ok === true, context + ': view-point failed: ' + JSON.stringify(r).slice(0, 220))
  for (const key of [ 'line', 'col', 'offset', 'line_start', 'line_end', 'line_count' ]) {
    check(r[ key ] === expected[ key ], context + ': view-point ' + key +
          ' want ' + expected[ key ] + ' got ' + r[ key ] + ' response=' +
          JSON.stringify(r).slice(0, 220))
  }
}

async function testNegotiationAndLegacy(tempRoot) {
  const work = Path.join(tempRoot, 'neg-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\nbeta\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'b.txt'), 'bee\n', 'utf8')

  const legacy = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ], 'legacy')
  const hLegacy = await helloSession(legacy)

  check(hLegacy.view_schema === 1, 'legacy hello view_schema want 1 got ' + hLegacy.view_schema)
  check(Array.isArray(hLegacy.capabilities) && hLegacy.capabilities.includes('view-window-v1') &&
        hLegacy.capabilities.includes('view-only-events') && hLegacy.capabilities.includes('view-range') &&
        hLegacy.capabilities.includes('view-point'),
        'legacy hello missing advertised view capabilities')
  check(!Object.hasOwn(hLegacy, 'negotiated_capabilities'), 'legacy hello must not negotiate caps')
  let r = await legacy.request({ v: 1, op: 'open', path: 'a.txt' })

  check(r.ok === true, 'legacy open failed: ' + JSON.stringify(r).slice(0, 200))
  r = await legacy.request({ v: 1, op: 'view' })
  check(r.view.view_schema === 1, 'legacy view schema want 1')
  const legacyEntry = r.view.views.find(e => e.id === r.view.active_view)
  const legacySeq = r.seq

  check(Array.isArray(legacyEntry.lines) && legacyEntry.lines.length >= 3, 'legacy entry lines missing')
  check(!Object.hasOwn(legacyEntry, 'window'), 'legacy entry must not have window')
  check(r.view.buffer && r.view.buffer.text === 'alpha\nbeta\n', 'legacy buffer.text changed')
  check(!Object.hasOwn(legacyEntry, 'content_revision') && !Object.hasOwn(legacyEntry, 'dirty_from_line'),
        'legacy v1 entry grew windowed metadata fields')
  r = await legacy.request({ v: 1, op: 'view-point', line: 1, col: 1 })
  check(r.ok === true && r.seq === legacySeq && r.view_id === legacyEntry.id &&
        r.line === 1 && r.col === 1 && r.offset === 7 &&
        r.line_start === 6 && r.line_end === 10 && r.line_count === 3 &&
        r.content_revision >= 1,
        'legacy v1 view-point failed: ' + JSON.stringify(r).slice(0, 220))
  await legacy.close()

  const v2 = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ], 'v2')

  const hV2 = await helloSession(v2, { capabilities: [ 'view-window-v1', 'view-only-events' ] })

  check(hV2.view_schema === 2, 'v2 hello view_schema want 2 got ' + hV2.view_schema)
  check(Array.isArray(hV2.negotiated_capabilities) &&
        hV2.negotiated_capabilities.includes('view-window-v1') &&
        hV2.negotiated_capabilities.includes('view-only-events'),
        'v2 hello negotiated_capabilities missing')

  r = await v2.request({ v: 1, op: 'open', path: 'a.txt' })

  check(r.ok === true, 'v2 open failed')
  r = await v2.request({ v: 1, op: 'open', path: 'b.txt' })
  check(r.ok === true, 'v2 second open failed')
  const vr = await v2.request({ v: 1, op: 'view' })

  assertWindowContract(vr.view, 'initial v2')
  const active = vr.view.views.find(e => e.id === vr.view.active_view)
  const inactive = vr.view.views.find(e => e.id !== vr.view.active_view && e.kind === 'editable')

  check(active && active.window && active.window.lines.length >= 2, 'v2 active window missing lines')
  check(active.buffer && !Object.hasOwn(active.buffer, 'text'), 'v2 active buffer text not omitted')
  check(inactive && inactive.line_count >= 1 && !inactive.window &&
        inactive.buffer && !Object.hasOwn(inactive.buffer, 'text'),
        'v2 inactive tab metadata/line_count contract failed')
  check(vr.view.view_schema === 2, 'v2 view schema not 2')

  // view_schema:2 request form also negotiates.
  const v2b = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ], 'v2b')
  const hV2b = await helloSession(v2b, { view_schema: 2 })

  check(hV2b.view_schema === 2, 'view_schema:2 hello did not negotiate v2')
  await v2b.close()
  await v2.close()
  console.log('windowed-view-check: PASS negotiation (legacy v1 default + view-window-v1/view_schema:2)')
}

async function measureSession(label, args, workFile, expectedLines) {
  const client = new StdioClient(args, label)
  const metrics = { label, open_bytes: 0, view_bytes: 0, edit_bytes: 0, scroll_bytes: 0,
                    save_bytes: 0, open_ms: 0, view_ms: 0, edit_ms: 0, scroll_ms: 0,
                    save_ms: 0, rss_start_kb: 0, rss_end_kb: 0 }

  try {
    await helloSession(client)
    metrics.rss_start_kb = rssKb(client.proc.pid)
    let t0 = nowMs()
    let line = await client.requestLine({ v: 1, op: 'open', path: workFile })

    metrics.open_ms = msSince(t0)
    metrics.open_bytes = line.raw.length
    check(line.value.ok === true, label + ' open failed')
    if (line.value.view.view_schema === 2)
      assertWindowContract(line.value.view, label + ' open')
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'view' })

    metrics.view_ms = msSince(t0)
    metrics.view_bytes = line.raw.length
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'view-scroll', y: 5000 })

    metrics.scroll_ms = msSince(t0)
    metrics.scroll_bytes = line.raw.length
    check(line.value.ok === true, label + ' scroll failed')
    if (line.value.view.view_schema === 2)
      assertWindowContract(line.value.view, label + ' scroll')
    const offset = openFileForLine(expectedLines, 5000)

    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'apply', event: [ 'command', 'set-point', offset ] })

    check(line.value.ok === true, label + ' set-point failed')
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'apply', event: [ 'type', 'Z' ] })

    metrics.edit_ms = msSince(t0)
    metrics.edit_bytes = line.raw.length
    check(line.value.ok === true, label + ' edit failed')
    if (line.value.view.view_schema === 2)
      assertWindowContract(line.value.view, label + ' edit')
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'save' })

    metrics.save_ms = msSince(t0)
    metrics.save_bytes = line.raw.length
    check(line.value.ok === true, label + ' save failed')
    metrics.rss_end_kb = rssKb(client.proc.pid)
  }
  finally {
    await client.close().catch(() => {})
  }
  return metrics
}

async function testLargeFileWindows(tempRoot) {
  const lines = makeLines(20000, 56)
  const work = Path.join(tempRoot, 'big-work')
  const workLegacy = Path.join(tempRoot, 'big-legacy-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(workLegacy, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'big.txt'), lines, 'utf8')
  Fs.writeFileSync(Path.join(workLegacy, 'big.txt'), lines, 'utf8')
  check(Fs.statSync(Path.join(work, 'big.txt')).size > 1024 * 1024, 'big fixture < 1MiB')

  const v2 = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ], 'v2-big')

  await helloSession(v2, { capabilities: [ 'view-window-v1', 'view-only-events' ] })
  const sub = await v2.request({ v: 1, op: 'subscribe' })

  check(sub.ok === true, 'v2 subscribe failed')
  const subId = sub.subscriber

  let line = await v2.requestLine({ v: 1, op: 'open', path: 'big.txt' })

  check(line.value.ok === true, 'v2 open big failed')
  assertWindowContract(line.value.view, 'big open')
  check(line.raw.length < EVENT_RAW_LIMIT, 'v2 open response too large: ' + line.raw.length)
  await v2.waitEvent(e => e.event === 'update' && e.subscriber === subId && e.seq === line.value.seq,
                     'initial view-only event')
  let vr = (await v2.request({ v: 1, op: 'view' })).view
  const entry = vr.views.find(e => e.id === vr.active_view)

  check(entry.window.start_line === 0, 'initial window start_line not 0')
  check(entry.window.line_count === 20001, 'big line_count want 20001 got ' + entry.window.line_count)
  check(entry.window.lines[ 0 ].startsWith('line-000000 '), 'window line content mismatch')
  const firstRev = entry.window.content_revision

  // 1MiB/20k-line view-point click mapping performance + bounded response.
  const vpSeqBefore = vr.seq
  const vpT0 = nowMs()
  let vpCalls = 0
  let vpMaxBytes = 0

  for (let round = 0; round < 2; round++) {
    for (const lineIdx of [ 0, 2500, 5000, 10000, 15000, 19999 ]) {
      for (const col of [ 0, 10, 56, 70 ]) {
        const vpLine = await v2.requestLine({ v: 1, op: 'view-point', line: lineIdx, col })

        vpCalls++
        vpMaxBytes = Math.max(vpMaxBytes, vpLine.raw.length)
        check(vpLine.value.ok === true, '1MiB view-point failed: ' +
              JSON.stringify(vpLine.value).slice(0, 200))
        const lineStart = openFileForLine(lines, lineIdx)
        const effectiveCol = Math.min(col, 56)

        check(vpLine.value.line === lineIdx && vpLine.value.col === effectiveCol &&
              vpLine.value.offset === lineStart + effectiveCol &&
              vpLine.value.line_start === lineStart && vpLine.value.line_end === lineStart + 56 &&
              vpLine.value.line_count === 20001 &&
              vpLine.value.content_revision === firstRev &&
              vpLine.value.seq === vpSeqBefore,
              '1MiB view-point mismatch line=' + lineIdx + ' col=' + col + ': ' +
              JSON.stringify(vpLine.value).slice(0, 220))
      }
    }
  }
  const viewPointMs = msSince(vpT0)

  check(viewPointMs < 5000, '1MiB view-point too slow: ' + viewPointMs + 'ms for ' + vpCalls)
  check(vpMaxBytes < 1024, 'view-point response too large: ' + vpMaxBytes)
  console.log('windowed-view-check: metrics 1MiB view-point calls=' + vpCalls +
              ' total_ms=' + viewPointMs + ' avg_ms=' +
              Math.round((viewPointMs / vpCalls) * 1000) / 1000 + ' max_bytes=' + vpMaxBytes)

  let r = await v2.request({ v: 1, op: 'view-scroll', y: 5000 })

  check(r.ok === true, 'v2 scroll failed')
  assertWindowContract(r.view, 'big scroll')
  let act = r.view.views.find(e => e.id === r.view.active_view)

  check(act.window.start_line === 5000 - 4, 'scroll window start_line want 4996 got ' + act.window.start_line)
  check(act.window.lines[ 0 ].startsWith('line-004996 '), 'scroll window line mismatch')
  check(act.window.content_revision === firstRev, 'scroll changed content_revision from ' +
        firstRev + ' to ' + act.window.content_revision)
  check(!Object.hasOwn(act.window, 'dirty_from_line'), 'scroll set dirty_from_line')

  // View-only subscriber event omits state/frame and stays bounded.
  const scrollEv = await v2.waitEvent(e => e.event === 'update' && e.subscriber === subId && e.seq === r.seq,
                                      'scroll view-only event')

  check(!Object.hasOwn(scrollEv.value, 'state') && !Object.hasOwn(scrollEv.value, 'frame'),
        'view-only event still carries state/frame')
  check(scrollEv.raw.length < EVENT_RAW_LIMIT, 'view-only event too large: ' + scrollEv.raw.length)

  // Edit at line 5000 and save byte-exact.
  const offset = openFileForLine(lines, 5000)

  r = await v2.request({ v: 1, op: 'apply', event: [ 'command', 'set-point', offset ] })
  check(r.ok === true, 'v2 set-point failed')
  act = r.view.views.find(e => e.id === r.view.active_view)
  check(act.window.content_revision === firstRev, 'set-point changed content_revision')
  check(!Object.hasOwn(act.window, 'dirty_from_line'), 'set-point set dirty_from_line')
  r = await v2.request({ v: 1, op: 'apply', event: [ 'type', 'Z' ], source: 'test', actor: 'window' })
  check(r.ok === true, 'v2 edit failed')
  assertWindowContract(r.view, 'big edit')
  act = r.view.views.find(e => e.id === r.view.active_view)
  const editRev = act.window.content_revision

  check(act.modified === true, 'edited buffer not modified')
  check(editRev === firstRev + 1, 'content_revision want exactly ' + (firstRev + 1) +
        ' after edit got ' + editRev)
  check(act.window.lines.some(l => l.startsWith('Zline-005000 ')),
        'edited window did not refresh around line 5000')
  check(act.window.dirty_from_line === 5000, 'dirty_from_line hint missing/wrong: ' +
        JSON.stringify(act.window.dirty_from_line))
  const editEv = await v2.waitEvent(e => e.event === 'update' && e.subscriber === subId && e.seq === r.seq,
                                    'edit view-only event')

  check(editEv.value.audit && editEv.value.audit.source === 'test' &&
        editEv.value.audit.actor === 'window', 'view-only event audit missing')
  check(!Object.hasOwn(editEv.value, 'state') && !Object.hasOwn(editEv.value, 'frame'),
        'edit view-only event carries state/frame')
  check(editEv.raw.length < EVENT_RAW_LIMIT, 'edit event too large: ' + editEv.raw.length)

  // Non-content ops after edit keep revision and dirty_from_line stable.
  for (const [ label, body ] of [
    [ 'post-edit set-point', { v: 1, op: 'apply', event: [ 'command', 'set-point', 0 ] } ],
    [ 'post-edit C-f', { v: 1, op: 'apply', event: [ 'key', 'C-f' ] } ],
    [ 'post-edit set-mark', { v: 1, op: 'apply', event: [ 'command', 'set-mark' ] } ],
    [ 'post-edit scroll', { v: 1, op: 'view-scroll', y: 0 } ],
  ]) {
    r = await v2.request(body)
    check(r.ok === true, label + ' failed')
    act = r.view.views.find(e => e.id === r.view.active_view)
    check(act.window.content_revision === editRev, label + ' changed content_revision')
    check(act.window.dirty_from_line === 5000, label + ' changed dirty_from_line: ' +
          JSON.stringify(act.window.dirty_from_line))
  }
  const rejectSeq = r.seq

  r = await v2.request({ v: 1, op: 'apply', event: [ 'command', 'set-point', '-1' ] })
  check(r.ok === false && r.seq === rejectSeq, 'rejected post-edit event changed seq')
  r = await v2.request({ v: 1, op: 'apply', event: [ 'type', '' ] })
  check(r.ok === true, 'no-op empty type failed')
  act = r.view.views.find(e => e.id === r.view.active_view)
  check(act.window.content_revision === editRev, 'no-op event changed content_revision')
  check(act.window.dirty_from_line === 5000, 'no-op event changed dirty_from_line')
  r = await v2.request({ v: 1, op: 'save' })
  check(r.ok === true, 'v2 save failed')
  act = r.view.views.find(e => e.id === r.view.active_view)
  check(act.window.content_revision === editRev, 'save with unchanged content changed content_revision')
  check(!Object.hasOwn(act.window, 'dirty_from_line'), 'save did not clear dirty_from_line')
  const expected = lines.slice(0, offset) + 'Z' + lines.slice(offset)

  check(Fs.readFileSync(Path.join(work, 'big.txt'), 'utf8') === expected,
        'saved big file not byte-exact after windowed edit')

  // Explicit view-range bounded nonvisible lines.
  r = await v2.request({ v: 1, op: 'view-range', start_line: 12000, count: 10 })
  check(r.ok === true, 'view-range failed')
  check(r.start_line === 12000 && r.lines.length === 10 && r.lines[ 0 ].startsWith('line-012000 '),
        'view-range content mismatch')
  check(r.line_count === 20001 && r.limits && r.limits.max_bytes === WINDOW_MAX_BYTES,
        'view-range metadata mismatch')
  r = await v2.request({ v: 1, op: 'view-range', start_line: 12000, count: 1000 })
  check(r.ok === true && r.lines.length === WINDOW_MAX_LINES && r.truncated_window === true,
        'view-range line cap not applied deterministically')
  r = await v2.request({ v: 1, op: 'view-range', start_line: 999999, count: 5 })
  check(r.ok === true && r.lines.length === 0 && r.start_line === 999999,
        'view-range beyond end not empty/bounded')
  r = await v2.request({ v: 1, op: 'view-range', start_line: -1 })
  check(r.ok === false && r.code === 'invalid_request', 'view-range negative not rejected')

  // Tabs/panes/focus: inactive tabs metadata-only, active panes windows.
  Fs.writeFileSync(Path.join(work, 'small.txt'), 'small-1\nsmall-2\n', 'utf8')
  r = await v2.request({ v: 1, op: 'open-file', path: 'small.txt', line: 1, col: 1, open_in: 'split', orientation: 'vertical' })
  check(r.ok === true, 'open-file split failed')
  assertWindowContract(r.view, 'split')
  const panes = r.view.layout.root.kind === 'split' ? r.view.layout.root.children : [ r.view.layout.root ]

  check(panes.length >= 2, 'split did not produce two panes')
  Fs.writeFileSync(Path.join(work, 'third.txt'), 'third\n', 'utf8')
  r = await v2.request({ v: 1, op: 'open-file', path: 'third.txt', line: 1, col: 1, open_in: 'current' })
  check(r.ok === true, 'open-file current third failed')
  assertWindowContract(r.view, 'third tab')
  const inactiveEditable = r.view.views.find(e => e.kind === 'editable' && e.id !== r.view.active_view && !e.window)

  check(inactiveEditable && inactiveEditable.lines == null && inactiveEditable.line_count >= 1,
        'inactive tab not metadata/line_count only')
  const activeBeforeTab = r.view.active_view
  r = await v2.request({ v: 1, op: 'tab', action: 'select', view: activeBeforeTab })
  check(r.ok === false && r.code === 'unsupported' && r.reason === 'tabs_removed' &&
        r.no_mutation === true, 'removed tab op mismatch')
  r = await v2.request({ v: 1, op: 'focus', view: activeBeforeTab })
  check(r.ok === true, 'focus active view failed')
  assertWindowContract(r.view, 'focus active')
  r = await v2.request({ v: 1, op: 'pane', action: 'focus', pane: panes[ 0 ].id })
  check(r.ok === true, 'pane focus failed')
  assertWindowContract(r.view, 'pane focus')
  r = await v2.request({ v: 1, op: 'focus', path: 'big.txt' })
  check(r.ok === true, 'focus big failed')
  assertWindowContract(r.view, 'focus big')

  const v2rss = rssKb(v2.proc.pid)

  await v2.close()

  // Legacy comparison measurements on identical file.
  const legacyMetrics = await measureSession('legacy',
    [ '--protocol', 'stdio', '--protocol-version', '1', '--work', workLegacy ], 'big.txt', lines)
  const measureWork = Path.join(tempRoot, 'big-v2-measure-work')

  Fs.mkdirSync(measureWork, { recursive: true })
  Fs.writeFileSync(Path.join(measureWork, 'big.txt'), lines, 'utf8')
  const v2Real = await measureSessionWithCaps('v2',
    [ '--protocol', 'stdio', '--protocol-version', '1', '--work', measureWork ],
    'big.txt', lines)

  check(legacyMetrics.open_bytes > v2Real.open_bytes * 2,
        'v2 open payload not dramatically smaller than legacy (' +
        v2Real.open_bytes + ' vs ' + legacyMetrics.open_bytes + ')')
  check(v2Real.open_bytes < EVENT_RAW_LIMIT && v2Real.view_bytes < EVENT_RAW_LIMIT &&
        v2Real.edit_bytes < EVENT_RAW_LIMIT && v2Real.scroll_bytes < EVENT_RAW_LIMIT &&
        v2Real.save_bytes < EVENT_RAW_LIMIT, 'v2 measured response exceeds bound')
  check(legacyMetrics.open_bytes > 1024 * 1024, 'legacy measurement did not include full file')
  console.log('windowed-view-check: PASS 1MiB/20k windows/scroll/edit/save/range/tabs/panes (v2 rss=' +
              mb(v2rss) + ' MiB)')
  console.log('windowed-view-check: metrics 1MiB legacy open_bytes=' + legacyMetrics.open_bytes +
              ' view_bytes=' + legacyMetrics.view_bytes +
              ' edit_bytes=' + legacyMetrics.edit_bytes +
              ' open_ms=' + legacyMetrics.open_ms + ' view_ms=' + legacyMetrics.view_ms +
              ' edit_ms=' + legacyMetrics.edit_ms + ' rss=' + mb(legacyMetrics.rss_end_kb) + 'MiB')
  console.log('windowed-view-check: metrics 1MiB v2 open_bytes=' + v2Real.open_bytes +
              ' view_bytes=' + v2Real.view_bytes +
              ' edit_bytes=' + v2Real.edit_bytes +
              ' open_ms=' + v2Real.open_ms + ' view_ms=' + v2Real.view_ms +
              ' edit_ms=' + v2Real.edit_ms + ' rss=' + mb(v2Real.rss_end_kb) + 'MiB')
  return { legacy: legacyMetrics, v2: v2Real }
}

async function measureSessionWithCaps(label, args, workFile, expectedLines) {
  const client = new StdioClient(args, label)
  const metrics = { label, open_bytes: 0, view_bytes: 0, edit_bytes: 0, scroll_bytes: 0,
                    save_bytes: 0, open_ms: 0, view_ms: 0, edit_ms: 0, scroll_ms: 0,
                    save_ms: 0, rss_start_kb: 0, rss_end_kb: 0 }

  try {
    await helloSession(client, { capabilities: [ 'view-window-v1', 'view-only-events' ] })
    metrics.rss_start_kb = rssKb(client.proc.pid)
    let t0 = nowMs()
    let line = await client.requestLine({ v: 1, op: 'open', path: workFile })

    metrics.open_ms = msSince(t0)
    metrics.open_bytes = line.raw.length
    check(line.value.ok === true && line.value.view.view_schema === 2, label + ' open failed')
    assertWindowContract(line.value.view, label + ' open')
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'view' })
    metrics.view_ms = msSince(t0)
    metrics.view_bytes = line.raw.length
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'view-scroll', y: 5000 })
    metrics.scroll_ms = msSince(t0)
    metrics.scroll_bytes = line.raw.length
    check(line.value.ok === true, label + ' scroll failed')
    const offset = openFileForLine(expectedLines, 5000)

    await client.request({ v: 1, op: 'apply', event: [ 'command', 'set-point', offset ] })
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'apply', event: [ 'type', 'Z' ] })
    metrics.edit_ms = msSince(t0)
    metrics.edit_bytes = line.raw.length
    check(line.value.ok === true, label + ' edit failed')
    assertWindowContract(line.value.view, label + ' edit')
    t0 = nowMs()
    line = await client.requestLine({ v: 1, op: 'save' })
    metrics.save_ms = msSince(t0)
    metrics.save_bytes = line.raw.length
    check(line.value.ok === true, label + ' save failed')
    metrics.rss_end_kb = rssKb(client.proc.pid)
  }
  finally {
    await client.close().catch(() => {})
  }
  return metrics
}

async function testLongLineAndByteSafety(tempRoot) {
  const work = Path.join(tempRoot, 'long-work')
  const unit = 'é漢🙂'
  const prefix = 'START-'
  const units = Math.ceil((1024 * 1024 - Buffer.byteLength(prefix, 'utf8')) /
    Buffer.byteLength(unit, 'utf8'))
  const long = prefix + unit.repeat(units)
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'long.txt'), long, 'utf8')

  const client = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ], 'long')

  await helloSession(client, { capabilities: [ 'view-window-v1' ] })
  let r = await client.request({ v: 1, op: 'open', path: 'long.txt' })

  check(r.ok === true, 'long open failed')
  assertWindowContract(r.view, 'long open')
  const act = r.view.views.find(e => e.id === r.view.active_view)

  check(act.window.line_count === 1, 'long line_count wrong')
  const displayed = act.window.lines[ 0 ]

  check(Buffer.byteLength(displayed, 'utf8') <= WINDOW_MAX_LINE_BYTES,
        'long display line exceeds cap')
  check(displayed.endsWith('…'), 'long display line missing UTF-8 ellipsis')
  check(!displayed.includes('\uFFFD'), 'truncation split a UTF-8 sequence')
  check(Buffer.from(displayed, 'utf8').toString('utf8') === displayed, 'display line not valid UTF-8')
  check(act.window.truncated === true && act.window.truncated_lines === 1,
        'long line truncation flags missing')
  const rawResponse = JSON.stringify(r)

  check(rawResponse.length < EVENT_RAW_LIMIT, 'long-line view response too large')

  // Full text remains editable/saveable byte-exact.
  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'Q' ] })
  check(r.ok === true, 'long edit failed')
  r = await client.request({ v: 1, op: 'save' })
  check(r.ok === true, 'long save failed')
  const expected = 'Q' + long

  check(Fs.readFileSync(Path.join(work, 'long.txt'), 'utf8') === expected,
        'long file not byte-exact after edit/save')

  // Invalid UTF-8 / NUL bytes: view remains bounded/valid JSON and save is byte-exact.
  const weird = Buffer.from([ 0x41, 0xff, 0x42, 0x00, 0x43, 0x0a, 0x80, 0x44, 0x0a ])

  Fs.writeFileSync(Path.join(work, 'weird.bin'), weird)
  r = await client.request({ v: 1, op: 'open', path: 'weird.bin' })

  check(r.ok === true, 'weird open failed')
  assertWindowContract(r.view, 'weird open')
  const wact = r.view.views.find(e => e.id === r.view.active_view)

  check(wact.window.lines.length >= 1, 'weird window empty')
  check(JSON.stringify(r).length < EVENT_RAW_LIMIT, 'weird view not bounded')
  r = await client.request({ v: 1, op: 'save' })
  check(r.ok === true, 'weird save failed')
  check(Fs.readFileSync(Path.join(work, 'weird.bin')).equals(weird),
        'invalid UTF-8/NUL file not saved byte-exact')
  await client.close()
  console.log('windowed-view-check: PASS long-line UTF-8 truncation + byte-exact edit/save + invalid bytes')
}

async function testViewPointOp(tempRoot) {
  const work = Path.join(tempRoot, 'vp-work')

  Fs.mkdirSync(work, { recursive: true })
  const vpLines = [
    Buffer.from('abc'),
    Buffer.from('\tx'),
    Buffer.from('a\tb'),
    Buffer.from('1234567\tx'),
    Buffer.from('12345678\tx'),
    Buffer.from('a漢🙂b'),
    Buffer.from([ 0x41, 0xff, 0x42 ]),
    Buffer.from([ 0x80, 0x44 ]),
    Buffer.from('ab\r'),
    Buffer.from(''),
    Buffer.from('cd\r'),
    Buffer.from('x'.repeat(20000) + '\t' + 'y'.repeat(10)),
    Buffer.from('last'),
  ]
  const vpBuf = joinByteLines(vpLines, true)
  const vpParts = splitByteLines(vpBuf)

  Fs.writeFileSync(Path.join(work, 'vp.txt'), vpBuf)
  Fs.writeFileSync(Path.join(work, 'noeol.txt'), Buffer.from('abc\ndef'))

  const client = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ],
    'view-point')
  const h = await helloSession(client, { capabilities: [ 'view-window-v1', 'view-only-events' ] })

  check(Array.isArray(h.capabilities) && h.capabilities.includes('view-point') &&
        h.capabilities.includes('view-range') && h.capabilities.includes('view-window-v1'),
        'hello capabilities missing view-point/range/window: ' + JSON.stringify(h.capabilities))
  let r = await client.request({ v: 1, op: 'open', path: 'vp.txt' })

  check(r.ok === true, 'view-point open failed: ' + JSON.stringify(r).slice(0, 200))
  let vr = await client.request({ v: 1, op: 'view' })
  const vpViewId = vr.view.active_view
  const vpEntry = vr.view.views.find(e => e.id === vpViewId)
  const vpRev = vpEntry.window.content_revision
  const seqBase = vr.seq
  const sub = await client.request({ v: 1, op: 'subscribe', since_seq: seqBase })

  check(sub.ok === true, 'view-point subscribe failed')

  async function requestPoint(body, label) {
    const resp = await client.request({ v: 1, op: 'view-point', ...body })

    check(resp.seq === seqBase, label + ': view-point changed seq ' + resp.seq + ' != ' + seqBase)
    if (resp.ok === true) {
      check(resp.view_id === vpViewId, label + ': wrong view_id ' + resp.view_id)
      check(resp.content_revision === vpRev, label + ': content_revision changed to ' +
            resp.content_revision + ' from ' + vpRev)
      check(!Object.hasOwn(resp, 'view') && !Object.hasOwn(resp, 'buffer') &&
            !Object.hasOwn(resp, 'text'), label + ': view-point leaked full view/text')
    }
    return resp
  }

  // Default target (focused editable), default col 0.
  r = await requestPoint({ line: 0 }, 'default col')
  checkViewPointResponse(r, refViewPoint(vpBuf, 0, 0), 'default target/col')
  // Explicit target forms mirror view-range (path/view); session is Code-only.
  r = await requestPoint({ path: 'vp.txt', line: 1, col: 8 }, 'path target')
  checkViewPointResponse(r, refViewPoint(vpBuf, 1, 8), 'path target')
  r = await requestPoint({ view: vpViewId, line: 2, col: 8 }, 'view target')
  checkViewPointResponse(r, refViewPoint(vpBuf, 2, 8), 'view target')

  // Broad per-line/column grid across ASCII, tabs, CJK/emoji, invalid UTF-8,
  // CRLF, empty line, long line, last line, and trailing empty line.
  const gridCols = [ 0, 1, 2, 3, 4, 7, 8, 9, 15, 16, 17, 20, 100 ]

  for (let line = 0; line < vpParts.length; line++) {
    for (const col of gridCols) {
      r = await requestPoint({ line, col }, 'grid line=' + line + ' col=' + col)
      checkViewPointResponse(r, refViewPoint(vpBuf, line, col),
        'grid line=' + line + ' col=' + col)
    }
  }
  for (const col of [ 0, 19999, 20000, 20007, 20008, 20018, 30000 ]) {
    r = await requestPoint({ line: 11, col }, 'long line col=' + col)
    checkViewPointResponse(r, refViewPoint(vpBuf, 11, col), 'long line col=' + col)
  }

  // Explicit host offset_for_text fixtures (TAB_WIDTH=8 tab stops, click
  // inside tab stays before tab unless col reaches tab end).
  const explicitTabs = [
    [ 1, [ [ 0, 0, 0 ], [ 1, 0, 1 ], [ 7, 0, 7 ], [ 8, 1, 8 ], [ 9, 2, 9 ], [ 15, 2, 9 ] ] ],
    [ 2, [ [ 0, 0, 0 ], [ 1, 1, 1 ], [ 7, 1, 7 ], [ 8, 2, 8 ], [ 9, 3, 9 ] ] ],
    [ 3, [ [ 7, 7, 7 ], [ 8, 8, 8 ], [ 9, 9, 9 ], [ 15, 9, 9 ] ] ],
    [ 4, [ [ 7, 7, 7 ], [ 8, 8, 8 ], [ 15, 8, 15 ], [ 16, 9, 16 ], [ 17, 10, 17 ] ] ],
    [ 5, [ [ 1, 1, 1 ], [ 2, 4, 2 ], [ 3, 8, 3 ], [ 4, 9, 4 ], [ 5, 9, 4 ] ] ],
    [ 6, [ [ 1, 1, 1 ], [ 2, 2, 2 ], [ 3, 3, 3 ], [ 4, 3, 3 ] ] ],
    [ 7, [ [ 1, 1, 1 ], [ 2, 2, 2 ], [ 3, 2, 2 ] ] ],
    [ 8, [ [ 2, 2, 2 ], [ 3, 3, 3 ], [ 4, 3, 3 ] ] ],
  ]

  for (const [ line, checks ] of explicitTabs) {
    const start = vpParts[ line ].start

    for (const [ col, relOffset, effCol ] of checks) {
      r = await client.request({ v: 1, op: 'view-point', line, col })

      check(r.ok === true && r.offset - r.line_start === relOffset && r.col === effCol,
        'explicit tab/utf8 line=' + line + ' col=' + col + ' want rel=' + relOffset +
        ' col=' + effCol + ' got ' + JSON.stringify(r).slice(0, 220))
      check(r.line_start === start, 'explicit line_start mismatch line=' + line)
    }
  }

  // Past EOF clamps to len(text) (offset_for_text) and reports the last line.
  for (const line of [ vpParts.length, vpParts.length + 5 ]) {
    for (const col of [ 0, 7 ]) {
      r = await requestPoint({ line, col }, 'past EOF line=' + line)
      checkViewPointResponse(r, refViewPoint(vpBuf, line, col), 'past EOF line=' + line)
      check(r.offset === vpBuf.length, 'past EOF offset not len(text)')
    }
  }

  // No subscriber event was published by any view-point call.
  check(!client.lines.some(l => l.value && l.value.type === 'event'),
        'view-point published a subscriber event')

  // Invalid/missing/negative/overflow/absurd parameters are structured errors
  // with no seq change and no mutation.
  const badRequests = [
    [ { col: 0 }, 'missing line' ],
    [ { line: -1 }, 'negative line' ],
    [ { line: '0' }, 'string line' ],
    [ { line: 1.5 }, 'fractional line' ],
    [ { line: true }, 'bool line' ],
    [ { line: 1073741825 }, 'absurd line' ],
    [ { line: 999999999999999999999 }, 'overflow line' ],
    [ { line: 0, col: -1 }, 'negative col' ],
    [ { line: 0, col: 'x' }, 'string col' ],
    [ { line: 0, col: 1073741825 }, 'absurd col' ],
    [ { line: 0, col: 999999999999999999999 }, 'overflow col' ],
  ]

  for (const [ body, label ] of badRequests) {
    r = await requestPoint(body, label)
    check(r.ok === false && r.code === 'invalid_request' && r.seq === seqBase,
      label + ': expected invalid_request no seq change, got ' + JSON.stringify(r).slice(0, 200))
  }
  r = await requestPoint({ view: 'view-9999', line: 0, col: 0 }, 'unknown view')
  check(r.ok === false && r.code === 'view_not_found' && r.seq === seqBase,
        'unknown view target not view_not_found: ' + JSON.stringify(r).slice(0, 200))

  vr = await client.request({ v: 1, op: 'view' })
  check(vr.seq === seqBase && vr.view.buffer.point === 0 &&
        vr.view.buffer.modified === false, 'view-point mutated state/seq/point: ' +
        JSON.stringify({ seq: vr.seq, point: vr.view.buffer.point,
                         modified: vr.view.buffer.modified }))

  // Past EOF on a last line with no trailing newline reports that line's width.
  r = await client.request({ v: 1, op: 'open', path: 'noeol.txt' })
  check(r.ok === true, 'noeol open failed')
  const noeolViewId = r.view.active_view
  const noeolBuf = Buffer.from('abc\ndef')
  const noeolSeq = r.seq
  r = await client.request({ v: 1, op: 'view-point', line: 99, col: 0 })
  check(r.ok === true && r.view_id === noeolViewId && r.seq === noeolSeq,
        'noeol past-EOF view-point failed: ' + JSON.stringify(r).slice(0, 220))
  checkViewPointResponse(r, refViewPoint(noeolBuf, 99, 0), 'noeol past EOF')
  check(r.offset === 7 && r.line_start === 4 && r.line_end === 7 && r.line_count === 2 &&
        r.line === 1 && r.col === 3, 'noeol past-EOF clamp mismatch: ' +
        JSON.stringify(r).slice(0, 220))

  // Non-editable targets return read_only_view with metadata and no mutation;
  // explicit editable target still resolves while a listing is focused.
  r = await client.request({ v: 1, op: 'open-dir', path: '.' })
  check(r.ok === true, 'view-point open-dir failed')
  const dirEntry = r.view.views.find(e => e.kind === 'listing')
  const dirSeq = r.seq

  check(dirEntry != null, 'view-point listing entry missing')
  r = await client.request({ v: 1, op: 'view-point', dir: '.', line: 0, col: 0 })
  check(r.ok === false && r.code === 'read_only_view' && r.seq === dirSeq &&
        r.view_id === dirEntry.id && r.kind === 'listing' && r.editable === false &&
        r.op === 'view-point', 'listing view-point not read_only_view metadata: ' +
        JSON.stringify(r).slice(0, 220))
  r = await client.request({ v: 1, op: 'view-point', path: 'vp.txt', line: 1, col: 8 })
  check(r.ok === true && r.seq === dirSeq &&
        r.offset === vpParts[ 1 ].start + 1,
        'explicit editable view-point while listing focused failed: ' +
        JSON.stringify(r).slice(0, 220))

  await client.close()
  console.log('windowed-view-check: PASS view-point offsets/targets/errors/read-only/seq-no-publish')
}

function paneIdsOf(node, out = []) {
  if (!node)
    return out
  if (node.kind === 'pane') {
    out.push(node.id)
    return out
  }
  for (const child of node.children || [])
    paneIdsOf(child, out)
  return out
}

async function testRevisionAndDirtySemantics(tempRoot) {
  const work = Path.join(tempRoot, 'rev-work')
  const lines = makeLines(30, 24)

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'edit.txt'), lines, 'utf8')
  Fs.writeFileSync(Path.join(work, 'second.txt'), 'second-1\nsecond-2\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'replace.txt'), 'foo bar foo\nbaz foo\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'multiline.txt'), 'l0\nl1\nl2\nl3\n', 'utf8')

  const client = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ],
    'revision')
  const h = await helloSession(client, { capabilities: [ 'view-window-v1', 'view-only-events' ] })

  check(h.view_schema === 2, 'revision hello not v2')
  let r = await client.request({ v: 1, op: 'open', path: 'edit.txt' })

  check(r.ok === true, 'revision open failed: ' + JSON.stringify(r).slice(0, 200))
  let vr = await client.request({ v: 1, op: 'view' })
  const editId = vr.view.active_view
  const viewNow = async () => (await client.request({ v: 1, op: 'view' })).view
  const entryOf = (view, id) => view.views.find(e => e.id === id)
  const revOf = (view, id) => {
    const e = entryOf(view, id)

    check(e != null, 'view entry missing: ' + id)
    return e.window ? e.window.content_revision : e.content_revision
  }
  const expectNoDirty = (view, id, label) => {
    const e = entryOf(view, id)

    check(e != null, label + ': entry missing')
    check(!(e.window && Object.hasOwn(e.window, 'dirty_from_line')),
          label + ': unexpected dirty_from_line ' +
          JSON.stringify(e.window && e.window.dirty_from_line))
  }
  const rev0 = revOf(vr.view, editId)

  async function expectNonContent(label, body, ok = true, code = null) {
    const beforeRev = revOf(await viewNow(), editId)
    const resp = await client.request({ v: 1, ...body })

    if (ok)
      check(resp.ok === true, label + ': expected ok got ' + JSON.stringify(resp).slice(0, 220))
    else {
      check(resp.ok === false, label + ': expected failure got ' + JSON.stringify(resp).slice(0, 220))
      if (code)
        check(resp.code === code, label + ': expected code ' + code + ' got ' + resp.code)
    }
    const after = await viewNow()

    check(revOf(after, editId) === beforeRev, label + ': editable revision changed from ' +
          beforeRev + ' to ' + revOf(after, editId))
    expectNoDirty(after, editId, label)
    return resp
  }

  // Non-content editor ops must not advance editable content_revision.
  const editOffset = openFileForLine(lines, 3)

  await expectNonContent('set-point', { op: 'apply', event: [ 'command', 'set-point', editOffset ] })
  await expectNonContent('key C-f', { op: 'apply', event: [ 'key', 'C-f' ] })
  await expectNonContent('key A->', { op: 'apply', event: [ 'key', 'A->' ] })
  await expectNonContent('view-scroll', { op: 'view-scroll', y: 5 })
  await expectNonContent('set-mark', { op: 'apply', event: [ 'command', 'set-mark' ] })
  await expectNonContent('echo', { op: 'apply', event: [ 'command', 'echo', 'hello' ] })
  await expectNonContent('no-op empty type', { op: 'apply', event: [ 'type', '' ] })
  await expectNonContent('rejected unknown command', { op: 'apply', event: [ 'command', 'frobnicate' ] },
                         false, 'event_failed')
  await expectNonContent('rejected negative set-point',
                         { op: 'apply', event: [ 'command', 'set-point', '-1' ] },
                         false, 'event_failed')
  await expectNonContent('save with unchanged content', { op: 'save' })

  vr = await client.request({ v: 1, op: 'view' })
  const conflictSeq = vr.seq

  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'X' ], base_seq: conflictSeq - 1 })
  check(r.ok === false && r.code === 'conflict' && r.seq === conflictSeq,
        'conflict did not reject cleanly')
  vr = await viewNow()
  check(revOf(vr, editId) === rev0, 'rejected conflict changed editable revision')
  expectNoDirty(vr, editId, 'rejected conflict')

  // Switching buffers/tabs/focus/panes/history must not advance revisions.
  r = await client.request({ v: 1, op: 'open', path: 'second.txt' })
  check(r.ok === true, 'open second failed')
  vr = await viewNow()
  const secondId = vr.active_view

  check(secondId !== editId, 'second did not become active')
  check(revOf(vr, editId) === rev0, 'open switching buffer changed edit revision')
  expectNoDirty(vr, editId, 'open switching buffer')

  r = await client.request({ v: 1, op: 'focus', path: 'edit.txt' })
  check(r.ok === true, 'focus edit failed')
  vr = await viewNow()
  check(vr.active_view === editId && revOf(vr, editId) === rev0, 'focus edit changed revision')
  expectNoDirty(vr, editId, 'focus edit')

  // Removed tab next/prev are structured unsupported no-ops and never touch
  // revisions or layout.
  for (const action of [ 'next', 'prev' ]) {
    r = await client.request({ v: 1, op: 'tab', action })
    check(r.ok === false && r.code === 'unsupported' && r.reason === 'tabs_removed' &&
          r.no_mutation === true, 'removed tab ' + action + ' mismatch')
    vr = await viewNow()
    check(revOf(vr, editId) === rev0, 'removed tab ' + action + ' changed revision')
  }

  r = await client.request({ v: 1, op: 'pane', action: 'split', orientation: 'vertical' })
  check(r.ok === true, 'pane split failed')
  vr = r.view
  check(revOf(vr, editId) === rev0, 'pane split changed revision')
  const panes = paneIdsOf(vr.layout.root)

  check(panes.length >= 2, 'pane split did not produce two panes')
  for (const pid of panes) {
    r = await client.request({ v: 1, op: 'pane', action: 'focus', pane: pid })

    check(r.ok === true, 'pane focus failed: ' + pid)
    vr = await viewNow()
    check(revOf(vr, editId) === rev0, 'pane focus changed revision')
    expectNoDirty(vr, editId, 'pane focus')
  }
  r = await client.request({ v: 1, op: 'focus', path: 'edit.txt' })
  check(r.ok === true, 'focus edit failed')
  vr = await viewNow()
  check(vr.active_view === editId && revOf(vr, editId) === rev0, 'focus changed revision')
  r = await client.request({ v: 1, op: 'history', action: 'back' })
  check(r.ok === true, 'history back failed: ' + JSON.stringify(r).slice(0, 200))
  vr = await viewNow()
  check(revOf(vr, editId) === rev0, 'history back changed revision')
  r = await client.request({ v: 1, op: 'history', action: 'forward' })
  check(r.ok === true, 'history forward failed: ' + JSON.stringify(r).slice(0, 200))
  vr = await viewNow()
  check(revOf(vr, editId) === rev0, 'history forward changed revision')

  // Ensure edit is focused before mutating its text.
  r = await client.request({ v: 1, op: 'focus', path: 'edit.txt' })
  check(r.ok === true, 'focus edit before edit failed')
  r = await client.request({ v: 1, op: 'apply', event: [ 'command', 'set-point', editOffset ] })
  check(r.ok === true, 'set-point before edit failed')
  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'Q' ] })
  check(r.ok === true, 'content edit failed: ' + JSON.stringify(r).slice(0, 200))
  vr = r.view
  let e = entryOf(vr, editId)

  check(e.modified === true, 'edit did not mark buffer modified')
  const editRev1 = e.window.content_revision

  check(editRev1 === rev0 + 1, 'content edit revision want ' + (rev0 + 1) +
        ' got ' + editRev1)
  check(e.window.dirty_from_line === 3, 'content edit dirty_from_line want 3 got ' +
        JSON.stringify(e.window.dirty_from_line))

  // dirty_from_line stays stable across cursor movement/scroll/mark and
  // focus away/back after an edit.
  for (const [ label, event ] of [
    [ 'post-edit set-point', [ 'command', 'set-point', 0 ] ],
    [ 'post-edit C-f', [ 'key', 'C-f' ] ],
    [ 'post-edit mark', [ 'command', 'set-mark' ] ],
  ]) {
    r = await client.request({ v: 1, op: 'apply', event })

    check(r.ok === true, label + ' failed')
    vr = r.view
    e = entryOf(vr, editId)
    check(e.window.content_revision === editRev1, label + ' changed revision')
    check(e.window.dirty_from_line === 3, label + ' changed dirty_from_line: ' +
          JSON.stringify(e.window.dirty_from_line))
  }
  r = await client.request({ v: 1, op: 'view-scroll', y: 2 })
  check(r.ok === true, 'post-edit scroll failed')
  vr = r.view
  e = entryOf(vr, editId)
  check(e.window.content_revision === editRev1 && e.window.dirty_from_line === 3,
        'post-edit scroll changed revision/dirty')
  r = await client.request({ v: 1, op: 'focus', path: 'second.txt' })
  check(r.ok === true, 'post-edit focus second failed')
  vr = r.view
  check(revOf(vr, editId) === editRev1, 'post-edit focus away changed revision')
  e = entryOf(vr, editId)
  if (e.window)
    check(e.window.dirty_from_line === 3, 'post-edit focus away changed dirty')
  r = await client.request({ v: 1, op: 'focus', path: 'edit.txt' })
  check(r.ok === true, 'post-edit focus edit failed')
  vr = r.view
  e = entryOf(vr, editId)
  check(e.window.content_revision === editRev1 && e.window.dirty_from_line === 3,
        'post-edit focus return changed revision/dirty')

  // Undo back to unmodified advances revision once and clears dirty_from_line.
  r = await client.request({ v: 1, op: 'apply', event: [ 'command', 'undo' ] })
  check(r.ok === true, 'undo failed')
  vr = r.view
  e = entryOf(vr, editId)
  check(e.modified === false, 'undo back to original did not clear modified')
  check(e.window.content_revision === editRev1 + 1, 'undo revision want ' +
        (editRev1 + 1) + ' got ' + e.window.content_revision)
  check(!Object.hasOwn(e.window, 'dirty_from_line'),
        'undo back to unmodified did not clear dirty_from_line')

  // Redo restores edited text: advances revision once and sets dirty line.
  r = await client.request({ v: 1, op: 'apply', event: [ 'command', 'redo' ] })
  check(r.ok === true, 'redo failed')
  vr = r.view
  e = entryOf(vr, editId)
  check(e.modified === true, 'redo did not mark modified')
  check(e.window.content_revision === editRev1 + 2, 'redo revision want ' +
        (editRev1 + 2) + ' got ' + e.window.content_revision)
  check(e.window.dirty_from_line === 3, 'redo dirty_from_line want 3 got ' +
        JSON.stringify(e.window.dirty_from_line))

  // Save with unchanged content keeps revision and clears dirty_from_line.
  r = await client.request({ v: 1, op: 'save' })
  check(r.ok === true, 'save after redo failed')
  vr = r.view
  e = entryOf(vr, editId)
  check(e.modified === false, 'save did not clear modified')
  check(e.window.content_revision === editRev1 + 2, 'save changed revision from ' +
        (editRev1 + 2) + ' to ' + e.window.content_revision)
  check(!Object.hasOwn(e.window, 'dirty_from_line'), 'save did not clear dirty_from_line')
  const expectedEdit = lines.slice(0, editOffset) + 'Q' + lines.slice(editOffset)

  check(Fs.readFileSync(Path.join(work, 'edit.txt'), 'utf8') === expectedEdit,
        'saved edited file mismatch')

  // Query-replace prompt steps do not mutate text/revision; replacing a match
  // advances revision once and records the 0-based match start line.
  r = await client.request({ v: 1, op: 'open', path: 'replace.txt' })
  check(r.ok === true, 'open replace.txt failed')
  vr = (await client.request({ v: 1, op: 'view' })).view
  const replaceId = vr.active_view
  const qrRev = revOf(vr, replaceId)

  for (const event of [ [ 'key', 'A-%' ], [ 'type', 'foo' ], [ 'key', 'Enter' ],
                        [ 'type', 'X' ], [ 'key', 'Enter' ] ]) {
    r = await client.request({ v: 1, op: 'apply', event })

    check(r.ok === true, 'query-replace prompt event failed: ' + JSON.stringify(event))
    vr = await viewNow()
    check(revOf(vr, replaceId) === qrRev,
          'query-replace prompt step changed revision: ' + JSON.stringify(event))
  }
  r = await client.request({ v: 1, op: 'apply', event: [ 'key', 'y' ] })
  check(r.ok === true, 'query-replace replace y failed')
  vr = r.view
  e = entryOf(vr, replaceId)
  check(e.window.content_revision === qrRev + 1, 'query-replace replace revision want ' +
        (qrRev + 1) + ' got ' + e.window.content_revision)
  check(e.window.dirty_from_line === 0, 'query-replace dirty_from_line want 0 got ' +
        JSON.stringify(e.window.dirty_from_line))
  check(e.window.lines[ 0 ] === 'X bar foo', 'query-replace replaced line mismatch: ' +
        JSON.stringify(e.window.lines[ 0 ]))
  r = await client.request({ v: 1, op: 'apply', event: [ 'key', 'c' ] })
  check(r.ok === true, 'query-replace cancel failed')
  vr = r.view
  check(revOf(vr, replaceId) === qrRev + 1, 'query-replace cancel changed revision')

  // Multi-line insert: dirty_from_line is the 0-based edit start line, not
  // the post-edit point line.
  r = await client.request({ v: 1, op: 'open', path: 'multiline.txt' })
  check(r.ok === true, 'open multiline.txt failed')
  vr = (await client.request({ v: 1, op: 'view' })).view
  const mlId = vr.active_view
  const mlRev = revOf(vr, mlId)
  const mlOffset = openFileForLine('l0\nl1\nl2\nl3\n', 1)

  r = await client.request({ v: 1, op: 'apply', event: [ 'command', 'set-point', mlOffset ] })
  check(r.ok === true, 'multiline set-point failed')
  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'A\nB' ] })
  check(r.ok === true, 'multiline insert failed')
  vr = r.view
  e = entryOf(vr, mlId)
  check(e.window.content_revision === mlRev + 1, 'multiline insert revision mismatch')
  check(e.window.dirty_from_line === 1, 'multiline insert dirty_from_line want edit start line 1 got ' +
        JSON.stringify(e.window.dirty_from_line))
  check(vr.point && vr.point.line === 2, 'multiline insert point line expected 2 got ' +
        JSON.stringify(vr.point))

  await client.close()
  console.log('windowed-view-check: PASS revision/dirty semantics (non-content stable, edit/undo/redo/query-replace +1, dirty start line)')
}

async function testViewOnlyEventsAndCanonicalParity(tempRoot) {
  const workV1 = Path.join(tempRoot, 'events-v1')
  const workV2 = Path.join(tempRoot, 'events-v2')
  const directDir = Path.join(tempRoot, 'events-direct')

  for (const d of [ workV1, workV2 ]) {
    Fs.mkdirSync(d, { recursive: true })
    Fs.writeFileSync(Path.join(d, 'a.txt'), 'alpha\n', 'utf8')
  }
  Fs.mkdirSync(directDir, { recursive: true })

  // Direct v0 scenario canonical state/frame for parity.
  const scenario = Path.join(repoRoot, 'scenarios', 'open-edit-save.scn')
  const directWork = Path.join(directDir, 'work')
  const statePath = Path.join(directDir, 'out.state')
  const framePath = Path.join(directDir, 'out.frame')
  const tracePath = Path.join(directDir, 'out.trace')

  Fs.mkdirSync(directWork, { recursive: true })
  const dr = spawnSync(binary, [ 'run', scenario, '--work', directWork,
                                 '--state', statePath, '--frame', framePath, '--trace', tracePath ],
                       { encoding: 'utf8' })

  check(dr.status === 0, 'direct scenario failed: ' + (dr.stderr || '').trim())
  const directState = Fs.readFileSync(statePath, 'utf8')
  const directFrame = Fs.readFileSync(framePath, 'utf8')

  const legacy = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', workV1 ], 'events-v1')
  const v2 = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', workV2 ], 'events-v2')

  await helloSession(legacy)
  await helloSession(v2, { capabilities: [ 'view-window-v1', 'view-only-events' ] })
  const sv1 = await legacy.request({ v: 1, op: 'subscribe' })
  const sv2 = await v2.request({ v: 1, op: 'subscribe' })

  check(sv1.ok && sv2.ok, 'subscribe failed')
  const e1init = await legacy.waitEvent(e => e.event === 'update' && e.subscriber === sv1.subscriber)
  const e2init = await v2.waitEvent(e => e.event === 'update' && e.subscriber === sv2.subscriber)

  check(Object.hasOwn(e1init.value, 'state') && Object.hasOwn(e1init.value, 'frame'),
        'legacy event missing state/frame')
  check(!Object.hasOwn(e2init.value, 'state') && !Object.hasOwn(e2init.value, 'frame'),
        'view-only initial event carries state/frame')
  check(e2init.value.view.view_schema === 2, 'view-only event view not windowed')
  check(e1init.value.view.view_schema === 1, 'legacy event view schema changed')

  const events = [
    [ 'open', 'a.txt' ],
    [ 'key', 'A->' ],
    [ 'type', 'beta\n' ],
    [ 'key', 'C-x C-s' ],
  ]

  let v1 = null
  let v2r = null

  for (const ev of events) {
    // Legacy uses open op for first event for parity with scenario.
    if (ev[0] === 'open') {
      v1 = await legacy.request({ v: 1, op: 'open', path: ev[1], source: 'test', actor: 'parity' })
      v2r = await v2.request({ v: 1, op: 'open', path: ev[1], source: 'test', actor: 'parity' })
    }
    else {
      v1 = await legacy.request({ v: 1, op: 'apply', event: ev, source: 'test', actor: 'parity' })
      v2r = await v2.request({ v: 1, op: 'apply', event: ev, source: 'test', actor: 'parity' })
    }
    check(v1.ok && v2r.ok, 'parity op failed: ' + JSON.stringify(ev))
    const ev1 = await legacy.waitEvent(e => e.event === 'update' && e.subscriber === sv1.subscriber &&
                                        e.seq === v1.seq)
    const ev2 = await v2.waitEvent(e => e.event === 'update' && e.subscriber === sv2.subscriber &&
                                      e.seq === v2r.seq)

    check(ev1.value.audit && ev2.value.audit &&
          ev1.value.audit.source === ev2.value.audit.source &&
          ev1.value.audit.actor === ev2.value.audit.actor,
          'event audit mismatch between legacy and v2')
    check(!Object.hasOwn(ev2.value, 'state') && !Object.hasOwn(ev2.value, 'frame'),
          'v2 view-only event carried state/frame after ' + ev[0])
    check(ev2.value.view.view_schema === 2, 'v2 event view schema wrong')
    assertWindowContract(ev2.value.view, 'v2 event ' + ev[0])
    check(ev2.raw.length <= ev1.raw.length + 1024, 'v2 event unexpectedly larger than legacy')
  }

  const st1 = await legacy.request({ v: 1, op: 'state' })
  const st2 = await v2.request({ v: 1, op: 'state' })

  check(st1.ok && st2.ok, 'state op failed')
  check(st2.state === st1.state && st2.frame === st1.frame,
        'v2 explicit state/frame not byte-identical to legacy')
  check(st2.state === directState && st2.frame === directFrame,
        'service canonical state/frame differs from direct scenario')
  check(st2.view.view_schema === 2, 'v2 state response view schema wrong')
  assertWindowContract(st2.view, 'v2 state opaque')

  // v2 subscriptions also omit state/frame in socket/event responses; explicit
  // frame op is reserved (not implemented) while state returns canonical frame.
  await legacy.close()
  await v2.close()
  console.log('windowed-view-check: PASS view-only events omit state/frame; explicit state/frame canonical parity')
}

async function testSemanticOps(tempRoot) {
  const work = Path.join(tempRoot, 'sem-work')
  const restore = Path.join(tempRoot, 'restore.json')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'one\ntwo\nthree\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'parser.go'), 'package p\n\nfunc x() {}\n', 'utf8')
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'sub', 'u.go'), 'package sub\n', 'utf8')

  const fixture = Path.join(logicDir, 'fixtures', 'opencode-session.events.jsonl')
  const args = [ '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
                 '--role', 'command', '--restore-file', restore, '--opencode-fixture', fixture ]
  const client = new StdioClient(args, 'semantic')

  const h = await helloSession(client, { role: 'command', capabilities: [ 'view-window-v1', 'view-only-events' ] })

  check(h.view_schema === 2, 'semantic hello not v2')
  let r = await client.request({ v: 1, op: 'view' })

  assertWindowContract(r.view, 'semantic initial view')
  const ext = r.view.views.find(e => e.kind === 'external-stream')

  check(ext && ext.external && ext.external.session_id, 'Code fixture view missing')
  check(ext.actions && ext.actions.length > 0, 'Code actions missing')
  check(Array.isArray(ext.external.parts) && ext.external.parts.length === 0,
        'windowed Code external parts not bounded')
  check(ext.line_count > 0, 'Code external line_count missing')
  check(r.view.domain && Array.isArray(r.view.domain.attention) && r.view.domain.attention.length > 0,
        'Code attention missing')
  r = await client.request({ v: 1, op: 'attention', action: 'list' })
  check(r.ok === true && r.total >= 1 && Array.isArray(r.attention), 'attention list failed')
  r = await client.request({ v: 1, op: 'attention', action: 'next' })
  check(r.ok === true && r.view.view_schema === 2, 'attention next failed')
  assertWindowContract(r.view, 'attention next')
  r = await client.request({ v: 1, op: 'code-row', session: ext.external.session_id, action: 'move', delta: 1 })
  check(r.ok === true, 'code-row move failed: ' + JSON.stringify(r).slice(0, 200))
  assertWindowContract(r.view, 'code-row')
  r = await client.request({ v: 1, op: 'code-prompt', session: ext.external.session_id, text: 'windowed hello' })
  check(r.ok === true, 'code-prompt failed: ' + JSON.stringify(r).slice(0, 200))
  assertWindowContract(r.view, 'code-prompt')

  // Read-only view rejection for focused Code/Dir via apply.
  r = await client.request({ v: 1, op: 'focus', session: ext.external.session_id })
  check(r.ok === true, 'focus Code failed')
  const beforeSeq = r.seq

  r = await client.request({ v: 1, op: 'view-point', session: ext.external.session_id, line: 0, col: 0 })
  check(r.ok === false && r.code === 'read_only_view' && r.seq === beforeSeq &&
        r.view_id === ext.id && r.kind === 'external-stream' &&
        r.editable === false && r.op === 'view-point',
        'Code view-point not read_only_view metadata: ' + JSON.stringify(r).slice(0, 220))
  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'X' ] })
  check(r.ok === false && r.code === 'read_only_view' && r.seq === beforeSeq,
        'Code read-only rejection failed: ' + JSON.stringify(r).slice(0, 200))
  r = await client.request({ v: 1, op: 'save' })
  check(r.ok === false && r.code === 'read_only_view', 'Code save read-only rejection failed')

  // Dir listing + window + marks/actions.
  r = await client.request({ v: 1, op: 'open-dir', path: '.' })
  check(r.ok === true, 'open-dir failed')
  assertWindowContract(r.view, 'open-dir')
  const dirEntry = r.view.views.find(e => e.kind === 'listing' && e.listing && e.listing.path === '.')
  check(dirEntry && dirEntry.window && dirEntry.listing.entries.length >= 2,
        'Dir active window/listing missing')
  check(dirEntry.viewport && dirEntry.viewport.modeline_rows === 0 &&
        dirEntry.viewport.content_rows === dirEntry.viewport.rows,
        'Dir windowed modeline/content geometry mismatch: ' +
        JSON.stringify(dirEntry.viewport))
  check(dirEntry.listing.marks && Array.isArray(dirEntry.listing.marks), 'Dir marks missing')
  check(dirEntry.actions && dirEntry.actions.length > 0, 'Dir actions missing')
  r = await client.request({ v: 1, op: 'dir', action: 'move', delta: 1 })
  check(r.ok === true, 'Dir move failed')
  r = await client.request({ v: 1, op: 'dir', action: 'mark', path: 'parser.go' })
  check(r.ok === true, 'Dir mark failed')
  r = await client.request({ v: 1, op: 'view' })
  const dirAfter = r.view.views.find(e => e.id === dirEntry.id)
  check(dirAfter.listing.marks.includes('parser.go'), 'Dir mark not in windowed view')
  assertWindowContract(r.view, 'dir mark')

  // Conflict response for negotiated windowed/view-only omits canonical
  // state/frame (bounded) and carries only the current windowed view, no mutation.
  r = await client.request({ v: 1, op: 'open-file', path: 'notes.txt' })
  check(r.ok === true, 'open-file notes failed')
  const seq = r.seq

  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'X' ], base_seq: seq - 1 })
  check(r.ok === false && r.code === 'conflict' && r.current_seq === seq && r.seq === seq,
        'conflict shape failed')
  check(!Object.hasOwn(r, 'state') && !Object.hasOwn(r, 'frame') &&
        r.state_omitted === true && r.frame_omitted === true && r.view.view_schema === 2,
        'windowed conflict should omit canonical state/frame: ' + JSON.stringify(r).slice(0, 220))
  assertWindowContract(r.view, 'conflict')
  r = await client.request({ v: 1, op: 'view' })
  check(r.view.buffer.modified === false && r.seq === seq, 'conflict mutated state')

  // Edit, scroll, split, restore-save, restart with restore-file.
  r = await client.request({ v: 1, op: 'apply', event: [ 'key', 'A->' ] })
  r = await client.request({ v: 1, op: 'apply', event: [ 'type', 'FOUR\n' ] })
  check(r.ok === true, 'notes edit failed')
  r = await client.request({ v: 1, op: 'view-scroll', y: 1 })
  check(r.ok === true, 'notes scroll failed')
  r = await client.request({ v: 1, op: 'restore-save' })
  check(r.ok === true && r.schema === 'trich-restore' && r.version === 1 && r.bytes > 0,
        'restore-save failed: ' + JSON.stringify(r).slice(0, 200))
  const restoreText = Fs.readFileSync(restore, 'utf8')

  check(restoreText.includes('notes.txt') && restoreText.includes('FOUR'), 'restore file missing state')
  r = await client.request({ v: 1, op: 'save' })
  check(r.ok === true, 'notes save failed')
  await client.close()

  const restored = new StdioClient(args, 'restored')

  await helloSession(restored, { role: 'command', capabilities: [ 'view-window-v1', 'view-only-events' ] })
  r = await restored.request({ v: 1, op: 'view' })

  assertWindowContract(r.view, 'restored view')
  const notesEntry = r.view.views.find(e => e.kind === 'editable' && e.buffer && e.buffer.name === 'notes.txt')

  check(notesEntry && notesEntry.window && notesEntry.window.lines.some(l => l.includes('FOUR')),
        'restored windowed buffer missing edited text')
  check(notesEntry.window.start_line >= 0, 'restored scroll/window missing')
  check(r.view.layout.root != null, 'restored layout missing')
  r = await restored.request({ v: 1, op: 'state' })

  check(r.ok === true && r.state.includes('notes.txt') && r.frame.includes('notes.txt'),
        'restored state/frame missing notes')
  await restored.close()
  console.log('windowed-view-check: PASS semantic ops Code/Dir/attention/conflict/read-only/restore with windows')
}

async function testSocketBoundsAndSlowClient(tempRoot) {
  const work = Path.join(tempRoot, 'socket-work')
  const runtime = Path.join(tempRoot, 'socket-runtime')
  const restore = Path.join(tempRoot, 'socket-restore.json')

  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  const lines = makeLines(20000, 56)

  Fs.writeFileSync(Path.join(work, 'big.txt'), lines, 'utf8')
  Fs.writeFileSync(Path.join(work, 'small.txt'), 'small\n', 'utf8')

  const sock = Path.join(runtime, 'context.sock')
  const svc = new SocketService([
    '--service', 'socket', '--runtime-dir', runtime, '--socket', sock,
    '--work', work, '--role', 'command', '--context-id', 'ctx-windowed',
    '--subscribe-queue', '4', '--response-queue', '16',
    '--restore-file', restore,
  ], 'socket-svc')

  await svc.start()
  const token = svc.token

  check(token && token.length >= 16, 'socket token missing')

  const fast = new SocketClient(sock, token, { label: 'fast', role: 'command',
                                              capabilities: [ 'view-window-v1', 'view-only-events' ] })

  await fast.connect()
  let r = await fast.request({ v: 1, op: 'open', path: 'big.txt' })
  check(r.ok === true, 'socket fast open failed')
  assertWindowContract(r.view, 'socket fast open')

  // Large-file windowed conflict must stay bounded: no canonical state/frame
  // materialization, only the negotiated windowed view + conflict metadata.
  const bigConflictSeq = r.seq
  r = await fast.request({ v: 1, id: 'big-conflict', op: 'apply',
                           event: [ 'type', 'X' ], base_seq: bigConflictSeq - 1 })
  check(r.ok === false && r.code === 'conflict' && r.seq === bigConflictSeq &&
        r.current_seq === bigConflictSeq && r.base_seq === bigConflictSeq - 1 &&
        !Object.hasOwn(r, 'state') && !Object.hasOwn(r, 'frame') &&
        r.state_omitted === true && r.frame_omitted === true &&
        r.view.view_schema === 2 && JSON.stringify(r).length < 64 * 1024,
        'windowed large-file conflict not bounded: bytes=' +
        JSON.stringify(r).length + ' ' + JSON.stringify(r).slice(0, 200))
  r = await fast.request({ v: 1, op: 'view' })
  check(r.ok === true && r.seq === bigConflictSeq, 'conflict changed seq')

  const ro = new SocketClient(sock, token, { label: 'ro', role: 'read-only',
                                             capabilities: [ 'view-window-v1', 'view-only-events' ] })
  const roHello = await ro.connect()

  check(roHello.view_schema === 2, 'read-only hello not v2')
  r = await ro.request({ v: 1, op: 'view' })
  assertWindowContract(r.view, 'ro initial view')
  r = await ro.request({ v: 1, op: 'state' })
  check(r.ok === true && typeof r.state === 'string', 'ro state failed')
  r = await ro.request({ v: 1, op: 'view-range', start_line: 0, count: 2 })
  check(r.ok === true && r.lines.length === 2, 'ro view-range failed')
  const roSeq = r.seq

  r = await ro.request({ v: 1, op: 'view-point', line: 0, col: 10 })
  check(r.ok === true && r.seq === roSeq && r.offset === 10 &&
        r.line === 0 && r.col === 10 && r.line_count === 20001 &&
        typeof r.content_revision === 'number' && r.content_revision >= 1 &&
        JSON.stringify(r).length < 1024 && !JSON.stringify(r).includes(token),
        'ro token view-point failed/bumped seq/leaked token: ' +
        JSON.stringify(r).slice(0, 220))
  r = await ro.request({ v: 1, op: 'open', path: 'small.txt' })
  check(r.ok === false && r.code === 'capability_denied' && r.seq === roSeq,
        'ro open not denied')
  r = await ro.request({ v: 1, op: 'apply', event: [ 'type', 'X' ] })
  check(r.ok === false && r.code === 'capability_denied', 'ro apply not denied')

  const sub = await fast.request({ v: 1, op: 'subscribe' })

  check(sub.ok === true, 'socket fast subscribe failed')
  const subId = sub.subscriber

  // Paused/non-reading subscriber: while it stalls, mutations on the fast
  // connection must keep flowing and stay bounded.
  const slow = new SocketClient(sock, token, { label: 'slow', role: 'read-only',
                                              capabilities: [ 'view-window-v1', 'view-only-events' ] })

  await slow.connect()
  const slowSub = await slow.request({ v: 1, op: 'subscribe' })

  check(slowSub.ok === true, 'socket slow subscribe failed')
  slow.socket.pause()
  const t0 = nowMs()
  let lastSeq = 0

  for (let i = 0; i < 24; i++) {
    const rr = await fast.request({ v: 1, op: 'apply', event: [ 'type', 'x' ] }, 8000)

    check(rr.ok === true && rr.view.view_schema === 2, 'fast edit failed under slow subscriber')
    assertWindowContract(rr.view, 'fast edit ' + i)
    check(JSON.stringify(rr).length < EVENT_RAW_LIMIT, 'fast edit response exceeds bound')
    if (i === 0 || i === 23) {
      const ev = await fast.waitEvent(e => e.event === 'update' && e.subscriber === subId &&
                                           e.seq === rr.seq, 'fast update event')

      check(!Object.hasOwn(ev.value, 'state') && !Object.hasOwn(ev.value, 'frame'),
            'socket view-only event carries state/frame')
      check(ev.raw.length < EVENT_RAW_LIMIT, 'socket view-only event exceeds bound ' + ev.raw.length)
      lastSeq = rr.seq
    }
    else {
      // Drain queued event to keep fast connection's subscriptions up to date.
      await fast.waitEvent(e => e.event === 'update' && e.subscriber === subId && e.seq === rr.seq)
    }
  }
  const elapsed = msSince(t0)

  check(elapsed < 8000, 'slow subscriber blocked editor loop: ' + elapsed + 'ms')
  check(lastSeq > 0, 'slow subscriber test did not advance seq')

  // Response queue overflow on a non-reading connection disconnects only it.
  const slowReq = new SocketClient(sock, token, { label: 'slow-req', role: 'read-only',
                                                 capabilities: [ 'view-window-v1' ] })

  await slowReq.connect()
  slowReq.socket.pause()
  for (let i = 0; i < 80; i++)
    slowReq.socket.write(JSON.stringify({ v: 1, id: 'q' + i, op: 'view' }) + '\n')
  await sleep(250)
  r = await fast.request({ v: 1, op: 'view' }, 5000)
  check(r.ok === true && r.view.view_schema === 2, 'editor loop stalled after slow response queue')

  // Restore-save with socket token configured; token must not leak.
  r = await fast.request({ v: 1, op: 'restore-save' })
  check(r.ok === true, 'socket restore-save failed')
  const restoreText = Fs.readFileSync(restore, 'utf8')

  check(!restoreText.includes(token), 'token leaked into restore file')
  check(!svc.stderr.includes(token), 'token leaked into service stderr')
  check(!Fs.readFileSync(Path.join(runtime, 'token'), 'utf8').includes('service'), 'sanity')

  fast.close()
  ro.close()
  slow.close()
  slowReq.close()
  const stop = await svc.stop()

  check(stop.code === 0 || stop.code === null, 'socket service stop exit ' + JSON.stringify(stop))
  check(!svc.stderr.includes(token), 'token leaked into service stderr after stop')
  console.log('windowed-view-check: PASS socket roles/view-range/token/view-only bounds + slow subscriber (' +
              elapsed + 'ms for 24 edits)')
}

async function testStress(tempRoot) {
  const lines = makeLines(200000, 52)
  const work = Path.join(tempRoot, 'stress-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'huge.txt'), lines, 'utf8')
  const size = Fs.statSync(Path.join(work, 'huge.txt')).size

  check(size > 10 * 1024 * 1024, 'stress fixture < 10MiB: ' + size)
  const client = new StdioClient([ '--protocol', 'stdio', '--protocol-version', '1', '--work', work ], 'stress')

  await helloSession(client, { capabilities: [ 'view-window-v1', 'view-only-events' ] })
  await client.request({ v: 1, op: 'subscribe' })
  const t0 = nowMs()
  const open = await client.requestLine({ v: 1, op: 'open', path: 'huge.txt' })
  const openMs = msSince(t0)

  check(open.value.ok === true, 'stress open failed')
  assertWindowContract(open.value.view, 'stress open')
  check(open.raw.length < EVENT_RAW_LIMIT, 'stress open response too large: ' + open.raw.length)
  const rss = rssKb(client.proc.pid)
  const t1 = nowMs()
  let r = await client.request({ v: 1, op: 'view' })

  const viewMs = msSince(t1)

  check(r.ok === true && r.view.view_schema === 2, 'stress view failed')
  assertWindowContract(r.view, 'stress view')
  const t2 = nowMs()

  r = await client.request({ v: 1, op: 'view-scroll', y: 100000 })
  const scrollMs = msSince(t2)

  check(r.ok === true, 'stress scroll failed')
  assertWindowContract(r.view, 'stress scroll')
  const act = r.view.views.find(e => e.id === r.view.active_view)

  check(act.window.start_line === 100000 - 4 && act.window.line_count === 200001,
        'stress window start/line_count wrong')
  await client.close()
  console.log('windowed-view-check: PASS 10MiB/200k stress open_bytes=' + open.raw.length +
              ' open_ms=' + openMs + ' view_ms=' + viewMs + ' scroll_ms=' + scrollMs +
              ' rss=' + mb(rss) + 'MiB')
}

async function main() {
  check(Fs.existsSync(binary), 'service binary missing: ' + binary)
  const root = tempRoot('main')

  try {
    await testNegotiationAndLegacy(root)
    await testLargeFileWindows(root)
    await testLongLineAndByteSafety(root)
    await testViewPointOp(root)
    await testRevisionAndDirtySemantics(root)
    await testViewOnlyEventsAndCanonicalParity(root)
    await testSemanticOps(root)
    await testSocketBoundsAndSlowClient(root)
    if (stress)
      await testStress(root)
    else
      console.log('windowed-view-check: SKIP 10MiB stress (use --stress or TRICH_WINDOWED_STRESS=1)')
    console.log('windowed-view-check: PASS all M7-T16 windowed view v2 checks')
  }
  finally {
    try {
      Fs.rmSync(root, { recursive: true, force: true })
    }
    catch {}
  }
}

main().catch(err => {
  console.error('windowed-view-check: FAIL ' + (err && err.message ? err.message : String(err)))
  if (err && err.stack)
    console.error(err.stack)
  Process.exit(1)
})
