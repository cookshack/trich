#!/usr/bin/env node

// todo 059 headless processes/top surface checks (contract PROCESSES.md).
// Usage: node processes-check.mjs [service-binary] [--update-trace]
// Covers deterministic fixture operations/traces, top placement matrix,
// sort/filter/clear-filter/move/select/scroll/refresh/tick/close, read-only
// rejection, malformed/missing/denied/vanishing procfs entries, CPU delta
// correctness, large fixture windowed bounds/caps, role/capability/redaction
// over stdio+socket (host/socket/off), background sampler lifecycle,
// restore config + transactional validation, secret non-leak, and a strace
// assertion that no /environ path is ever opened (bounded/redacted /cmdline
// is allowed).

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] && !Process.argv[ 2 ].startsWith('--')
  ? Process.argv[ 2 ]
  : Path.join(logicDir, '.build', 'trich-service'))
const updateTrace = Process.argv.includes('--update-trace')
const fixturesDir = Path.join(logicDir, 'fixtures', 'procfs')
const tracePath = Path.join(logicDir, 'fixtures', 'processes-fixture-trace.jsonl')
const SENTINEL = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const traceRecords = []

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
  return Fs.mkdtempSync(Path.join(base, 'trich-proc-' + name + '-'))
}

function copyFixture(name, destRoot) {
  const src = Path.join(fixturesDir, name)
  const dest = Path.join(destRoot, name)

  Fs.mkdirSync(destRoot, { recursive: true })
  Fs.cpSync(src, dest, { recursive: true })
  return dest
}

function chmodOwnerOnlyTree(root) {
  const st = Fs.lstatSync(root)

  if (st.isSymbolicLink())
    return
  if (st.isDirectory()) {
    Fs.chmodSync(root, 0o700)
    for (const name of Fs.readdirSync(root))
      chmodOwnerOnlyTree(Path.join(root, name))
    return
  }
  if (st.isFile())
    Fs.chmodSync(root, 0o600)
}

function copyAttributionFixture(work, name) {
  const src = Path.join(logicDir, 'fixtures', 'attribution')
  const dest = Path.join(work, name)

  Fs.cpSync(src, dest, { recursive: true })
  chmodOwnerOnlyTree(dest)
  return dest
}

function jsonNoSecrets(obj, label) {
  const text = JSON.stringify(obj)

  check(!text.includes(SENTINEL), label + ' leaked secret sentinel')
  check(!text.includes('ENV-DECOY'), label + ' leaked environ decoy')
  check(!text.includes('cmdline-decoy'), label + ' leaked cmdline decoy')
  return text
}

function trace(stage, step, fields) {
  traceRecords.push({ stage, step, ...fields })
}

function round2(x) {
  return Math.round(x * 100) / 100
}

function parseStatTokens(text) {
  const lp = text.lastIndexOf(')')

  check(lp > 0, 'fixture stat missing last )')
  const pre = text.slice(0, lp + 1)
  const rest = text.slice(lp + 1).trim().split(/\s+/)

  return { pre, rest }
}

function mutateProcTicks(root, pid, utime, stime) {
  const path = Path.join(root, String(pid), 'stat')
  const { pre, rest } = parseStatTokens(Fs.readFileSync(path, 'utf8'))

  rest[ 11 ] = String(utime)
  rest[ 12 ] = String(stime)
  Fs.writeFileSync(path, pre + ' ' + rest.join(' ') + '\n')
}

function mutateCpuStat(root, dUser, dNice, dSys, dIdle, dIowait, dIrq, dSoftirq, dSteal) {
  const path = Path.join(root, 'stat')
  const lines = Fs.readFileSync(path, 'utf8').split('\n')
  const fields = lines[ 0 ].trim().split(/\s+/)

  check(fields[ 0 ] === 'cpu' && fields.length >= 9, 'bad fixture stat cpu line')
  const deltas = [ dUser, dNice, dSys, dIdle, dIowait, dIrq, dSoftirq, dSteal ]

  for (let i = 0; i < 8; i++)
    fields[ i + 1 ] = String(Number(fields[ i + 1 ]) + deltas[ i ])
  lines[ 0 ] = fields.join(' ')
  Fs.writeFileSync(path, lines.join('\n'))
}

function stdioArgs(work, procRoot, extra = [], manual = true) {
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--proc-root', procRoot, '--proc-tick-ms', '1000',
  ]

  if (manual)
    args.push('--proc-manual-tick')
  args.push(...extra)
  return args
}

class StdioSession {
  constructor(args, label = 'stdio') {
    this.label = label
    this.args = args
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.events = []
    this.responses = []
    this.fatal = null
    this.exited = null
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
        if (raw.trim() === '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.fatal = new Error('non-JSON response: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        this.lines.push({ raw, value })
        this.responses.push(raw)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', chunk => {
      if (this.stderr.length < 16384)
        this.stderr += chunk
    })
    this.proc.on('error', err => {
      this.fatal = err
      this.wake()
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
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = { pred, resolve: item => { clearTimeout(timer); resolve(item) },
                  reject: err => { clearTimeout(timer); reject(err) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description +
                         '; buffered=' + this.lines.slice(0, 5).map(l => l.raw.slice(0, 160)).join(' || ') +
                         ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.proc.stdin.write(JSON.stringify(obj) + '\n')
  }

  async request(op, fields = {}) {
    const id = 'q' + (++StdioSession.nextID)
    const obj = { v: 1, id, op, ...fields }
    const p = this.waitFor(line => line.value && line.value.type === 'response' &&
                                  line.value.id === id, 'response ' + op)

    this.send(obj)
    return (await p).value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const line = await this.waitFor(line => line.value && line.value.type === 'event' && pred(line.value),
                                    description || 'event', timeoutMs)

    return line.value
  }

  async close(expectClean = true) {
    this.proc.stdin.end()
    let timer = null
    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error(this.label + ' exit timeout')), 5000)
      }),
    ])

    if (timer != null)
      clearTimeout(timer)
    if (expectClean) {
      check(r.code === 0, this.label + ' exit code=' + r.code + ' stderr=' + this.stderr.trim())
      check(this.buffer.trim() === '', this.label + ' trailing stdout: ' + this.buffer.slice(0, 120))
    }
    return r
  }
}
StdioSession.nextID = 0

async function helloEdit(s, role = 'edit', extra = {}) {
  const r = await s.request('hello', {
    protocol: 'trich-context', protocol_version: 1, role, capabilities: [ 'processes' ], ...extra,
  })

  check(r.ok === true, 'hello failed: ' + JSON.stringify(r))
  return r
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.waiters = []
    this.events = []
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
        if (!raw.trim())
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.fatal = new Error('non-JSON socket line')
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
    this.socket.on('error', err => { if (!this.fatal) this.fatal = err; this.wake() })
    this.socket.on('close', () => { this.closed = true; this.wake() })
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
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000, rejectFatal = false) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = { pred, rejectFatal,
                  resolve: item => { clearTimeout(timer); resolve(item) },
                  reject: err => { clearTimeout(timer); reject(err) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description + ' closed=' + this.closed +
                         ' buffered=' + this.lines.slice(0, 4).map(l => l.raw.slice(0, 140)).join(' || ')))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.socket.write(JSON.stringify(obj) + '\n')
  }

  async request(op, fields = {}) {
    const id = 's' + (++SocketClient.nextID)
    const obj = { v: 1, id, op, ...fields }
    const p = this.waitFor(line => line.value && line.value.type === 'response' &&
                                  line.value.id === id, 'socket response ' + op, 5000, true)

    this.send(obj)
    return (await p).value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(line => line.value && line.value.type === 'event' && pred(line.value),
                                    description || 'socket event', timeoutMs, true)

    return item.value
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
  }
}
SocketClient.nextID = 0

async function waitFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  while (!Fs.existsSync(path)) {
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

class SocketService {
  constructor(args, label) {
    this.label = label
    this.stderr = ''
    this.proc = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => resolve({ code, signal }))
    })
  }

  async quit() {
    try {
      this.proc.kill('SIGTERM')
    }
    catch {}
    return Promise.race([ this.exitPromise, sleep(3000).then(() => null) ])
  }
}

async function startSocket(work, runtime, procRoot, access, extra = []) {
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const args = [
    '--service', 'socket', '--work', work, '--runtime-dir', runtime,
    '--proc-root', procRoot, '--proc-tick-ms', '1000', '--proc-manual-tick',
    '--processes-access', access, ...extra,
  ]
  const svc = new SocketService(args, 'socket-' + access)

  await waitFile(socketPath)
  await waitFile(tokenPath)
  return { svc, socketPath, token: Fs.readFileSync(tokenPath, 'utf8').trim(),
           tokenPath, hostTokenPath: Path.join(runtime, 'host-token') }
}

function rowMap(proc) {
  const out = {}

  for (const r of proc.rows || [])
    out[ r.id ] = r
  return out
}

function payloadOfResponse(r) {
  const v = r.view

  check(v && Array.isArray(v.views), 'response view missing views')
  const sv = v.views.find(x => x.kind === 'processes')

  check(sv && sv.processes, 'processes SurfaceView entry missing')
  return { sv, proc: sv.processes }
}

function checkRowShape(r, proc) {
  check(r.id === r.pid + ':' + r.starttime, 'row id must be pid:starttime: ' + r.id)
  check(typeof r.pid === 'number' && typeof r.ppid === 'number', 'row pid/ppid types')
  check(typeof r.comm === 'string' && typeof r.state === 'string' && r.state.length === 1, 'row comm/state')
  check(typeof r.cpu_pct === 'number' && r.cpu_pct >= 0, 'row cpu_pct')
  check(typeof r.cpu_pct_ready === 'boolean', 'row cpu_pct_ready')
  check(typeof r.rss_bytes === 'number' && r.rss_bytes >= 0, 'row rss_bytes')
  check(typeof r.mem_pct === 'number' && r.mem_pct >= 0, 'row mem_pct')
  check(typeof r.threads === 'number' && typeof r.starttime === 'number', 'row threads/starttime')
  check(typeof r.user === 'string' && r.user.length > 0 && typeof r.uid === 'number', 'row user/uid')
  check(typeof r.pr === 'number' && typeof r.ni === 'number', 'row pr/ni')
  check(typeof r.virt_bytes === 'number' && r.virt_bytes >= 0 &&
        typeof r.shr_bytes === 'number' && r.shr_bytes >= 0, 'row virt/shr bytes')
  check(typeof r.time_ticks === 'number' && r.time_ticks >= 0, 'row time_ticks')
  check(typeof r.cmdline === 'string' && typeof r.cmdline_truncated === 'boolean',
        'row cmdline fields missing')
  check(!r.cmdline.includes(SENTINEL) && !r.cmdline.includes('ENV-DECOY') &&
        !r.cmdline.includes('cmdline-decoy') && !r.cmdline.includes('--password=BRED') &&
        !r.cmdline.includes('--password=TRICH'),
        'row leaked raw cmdline/secret: ' + r.cmdline)
  check(r.trich && typeof r.trich === 'object' && !Array.isArray(r.trich), 'row trich object missing')
  check([ 'service', 'host', 'container', 'agent', 'other' ].includes(r.trich.kind),
        'row trich.kind invalid: ' + r.trich.kind)
  for (const key of [ 'profile', 'context', 'container', 'session' ])
    if (Object.hasOwn(r.trich, key))
      check(typeof r.trich[ key ] === 'string' && r.trich[ key ].length > 0, 'row trich.' + key + ' type')
  const expectedMem = proc.summary.memory.total_bytes > 0
    ? round2(100 * r.rss_bytes / proc.summary.memory.total_bytes)
    : 0

  check(r.mem_pct === expectedMem, 'row mem_pct mismatch: ' + r.mem_pct + ' vs ' + expectedMem)
}

function checkProcessInvariants(sv, proc, paneRows) {
  check(JSON.stringify(sv.processes) === JSON.stringify(proc), 'surface processes payload mismatch')
  check(sv.kind === 'processes' && sv.surface === 'top' && sv.title === 'top' && sv.editable === false,
        'processes metadata mismatch')
  check(!Object.hasOwn(sv, 'lines') || (Array.isArray(sv.lines) && sv.lines.length === 0),
        'processes must not expose legacy lines')
  const N = proc.row_count

  check(proc.filtered_count === N, 'filtered_count != row_count')
  check(sv.line_count === N, 'surface line_count != row_count')
  check(proc.rows.length === (sv.rows || []).length, 'surface rows length mismatch')
  check(proc.row_start === proc.window.start_row, 'window.start_row mismatch')
  check(proc.window.row_count === proc.rows.length, 'window.row_count mismatch')
  check(proc.window.overscan === 4 && proc.window.max_rows === 256 && proc.window.max_bytes === 262144,
        'window caps mismatch')
  check(proc.rows.length <= 256, 'window rows exceed 256')
  if (N > proc.row_start) {
    const avail = N - proc.row_start
    const cpuLines = proc.show_per_cpu === false
      ? 1 : Math.max(1, (proc.summary.cpu.per_cpu || []).length)
    const memLines = proc.show_mem_lines === false ? 0 : 2
    const headerRows = 3 + cpuLines + memLines + 1
    const rawPaneRows = paneRows || sv.viewport.rows
    const contentRows = typeof sv.viewport.content_rows === 'number' &&
      sv.viewport.content_rows <= rawPaneRows
      ? sv.viewport.content_rows : Math.max(1, rawPaneRows - 1)
    const tableRows = Math.max(1, Math.max(1, contentRows) - headerRows)
    const limit = Math.max(0, tableRows + 8)
    const ideal = Math.min(avail, limit)
    const W = Math.min(ideal, 256)

    check(proc.rows.length <= W, 'rows exceed ideal window')
    check(proc.rows.length >= 1, 'nonempty window required when rows remain')
  }
  else if (N === 0)
    check(proc.row_start === 0 && proc.rows.length === 0, 'empty table window must be empty at 0')
  const rowIds = proc.rows.map(r => r.id)

  for (let i = 0; i < rowIds.length; i++) {
    const sr = sv.rows[ i ]

    check(sr.id === rowIds[ i ], 'surface/processes row id order mismatch at ' + i)
    check(sr.kind === 'process' && typeof sr.text === 'string' && Array.isArray(sr.cells),
          'surface process row shape')
    check(sr.row === proc.row_start + i, 'surface row index global mismatch')
    check(sr.cells.length === 16, 'row cells count')
    check(sr.cells[ 0 ].text === String(proc.rows[ i ].pid) && sr.cells[ 0 ].x === 0,
          'row pid cell x/text mismatch')
    const cmdText = proc.command_mode === 'full' && proc.rows[ i ].cmdline
      ? proc.rows[ i ].cmdline : proc.rows[ i ].comm
    check(sr.cells[ 11 ].text === cmdText, 'row command cell mode text mismatch')
  }
  for (const r of proc.rows)
    checkRowShape(r, proc)
  const selectedRow = proc.selection

  if (N === 0) {
    check(selectedRow === null, 'empty table selection must be null')
    check(proc.cursor.row === 0, 'empty table cursor row 0')
  }
  else {
    check(selectedRow && selectedRow.row === proc.cursor.row && selectedRow.row_id === proc.cursor.row_id,
          'processes cursor/selection mismatch')
    check(sv.cursor.kind === 'row' && sv.cursor.row === proc.cursor.row &&
          sv.cursor.row_id === proc.cursor.row_id, 'generic SurfaceView cursor mismatch')
    check(sv.selection.kind === 'row' && sv.selection.row === proc.cursor.row &&
          sv.selection.row_id === proc.cursor.row_id, 'generic SurfaceView selection mismatch')
  }
  const encoded = JSON.stringify(proc)

  check(Buffer.byteLength(encoded, 'utf8') <= 262144 * 2 + 8192, 'bounded processes JSON unexpectedly large')
}

async function testBasicManual(work) {
  const procRoot = Path.join(fixturesDir, 'basic')
  const s = new StdioSession(stdioArgs(work, procRoot), 'basic-manual')

  try {
    const h = await helloEdit(s)

    check(Array.isArray(h.capabilities) && h.capabilities.includes('processes'), 'capabilities missing processes')
    check(Array.isArray(h.surface_kinds) && h.surface_kinds.includes('processes'), 'surface_kinds missing processes')
    const kinds = h.surface_kinds

    check(kinds.indexOf('processes') === kinds.length - 1, 'processes should be appended to surface_kinds')
    check(h.processes_access && h.processes_access.mode === 'host' && h.processes_access.granted === true,
          'host stdio processes_access mismatch')
    check(Array.isArray(h.negotiated_capabilities) && h.negotiated_capabilities.includes('processes'),
          'processes not negotiated when requested+granted')
    trace('basic', 'hello', {
      capabilities_has_processes: true,
      surface_kinds: kinds,
      processes_access: h.processes_access,
      negotiated_capabilities: h.negotiated_capabilities,
    })

    let r = await s.request('top')

    check(r.ok === true && r.created === true && r.seq === 1, 'top initial failed: ' + JSON.stringify(r).slice(0, 300))
    check(r.view_id === 'view-0' && r.focus === 'view-0' && r.pane === 'pane-0', 'top placement ids')
    const proc = r.processes

    check(proc.kind === 'processes' && proc.available === true, 'processes payload available')
    check(proc.summary.state === 'ok' && proc.summary.stale === false && proc.summary.error === '',
          'summary state ok')
    check(proc.summary.sampled_at === 0 && proc.summary.sample === 0 && proc.summary.interval_ms === 1000,
          'summary sample clock/index')
    check(proc.summary.clock_time === '00:00:00' && proc.summary.users === 1,
          'summary procps clock/users mismatch')
    check(proc.command_mode === 'full', 'default command_mode should be full')
    check(proc.show_per_cpu === true && proc.show_mem_lines === true,
          'default summary visibility flags should be true')
    check(proc.summary.uptime_seconds === 100.5, 'uptime_seconds mismatch')
    check(JSON.stringify(proc.summary.loadavg) === JSON.stringify([ 0.25, 0.5, 0.75 ]), 'loadavg mismatch')
    check(proc.summary.memory.total_bytes === 4194304000 &&
          proc.summary.memory.free_bytes === 1048576000 &&
          proc.summary.memory.available_bytes === 2097152000 &&
          proc.summary.memory.used_bytes === 2097152000 &&
          proc.summary.memory.buffers_bytes === 104857600 &&
          proc.summary.memory.cached_bytes === 524288000 &&
          proc.summary.memory.buff_cache_bytes === 629145600, 'memory summary mismatch')
    check(proc.summary.swap.total_bytes === 104857600 && proc.summary.swap.free_bytes === 52428800 &&
          proc.summary.swap.used_bytes === 52428800, 'swap summary mismatch')
    check(proc.summary.tasks.total === 3 && proc.summary.tasks.running === 1 &&
          proc.summary.tasks.sleeping === 2 && proc.summary.tasks.stopped === 0 &&
          proc.summary.tasks.zombie === 0, 'tasks summary mismatch')
    check(proc.summary.scan.pids_seen === 3 && proc.summary.scan.rows_kept === 3 &&
          proc.summary.scan.skipped_denied === 0 && proc.summary.scan.skipped_missing === 0 &&
          proc.summary.scan.skipped_malformed === 0 && proc.summary.scan.truncated === false,
          'scan summary mismatch')
    check(proc.summary.user_hz === 100, 'user_hz mismatch')
    check(proc.summary.attribution && proc.summary.attribution.kinds.other === 3 &&
          proc.summary.attribution.kinds.total === 3 &&
          proc.summary.attribution.metadata.available === false &&
          Array.isArray(proc.summary.attribution.profiles) &&
          proc.summary.attribution.profiles.length === 0, 'basic attribution summary')
    const pageSize = proc.summary.page_size_bytes

    check(pageSize > 0, 'page_size_bytes missing')
    check(proc.summary.cpu.count === 2 && proc.summary.cpu.ready === false, 'first sample CPU summary should be not-ready')
    check(proc.summary.cpu.busy_pct === 0, 'first sample busy_pct zero')
    check(Array.isArray(proc.summary.cpu.per_cpu) && proc.summary.cpu.per_cpu.length === 2 &&
          proc.summary.cpu.per_cpu[ 0 ].index === 0 && proc.summary.cpu.per_cpu[ 1 ].index === 1 &&
          proc.summary.cpu.per_cpu.every(c => c.ready === false && c.user_pct === 0),
          'first sample per-cpu summary mismatch')
    check(proc.columns.length === 16 && proc.columns.map(c => c.key).join(',') ===
          'pid,user,pr,ni,virt_bytes,rss_bytes,shr_bytes,state,cpu_pct,mem_pct,time,comm,profile,context,kind,ref' &&
          proc.columns.map(c => c.title).join(',') ===
          'PID,USER,PR,NI,VIRT,RES,SHR,S,%CPU,%MEM,TIME+,COMMAND,PROFILE,CTX,KIND,REF',
          'columns mismatch')
    check(proc.row_count === 3 && proc.filtered_count === 3 && proc.rows.length === 3 &&
          proc.row_start === 0, 'basic row counts')
    check(JSON.stringify(proc.rows.map(x => x.id)) ===
          JSON.stringify([ '1:100', '1001:500', '1002:600' ]), 'first sample row order')
    check(proc.sort.key === 'cpu_pct' && proc.sort.direction === 'desc' && proc.filter === '',
          'default sort/filter')
    check(proc.revision === 1, 'first sample revision should be 1')
    check(proc.window.start_row === 0 && proc.window.row_count === 3 && proc.window.truncated === false,
          'basic window')
    const map = rowMap(proc)

    check(map[ '1:100' ].comm === 'init' && map[ '1:100' ].ppid === 0 && map[ '1:100' ].threads === 1 &&
          map[ '1:100' ].rss_bytes === 1 * pageSize && map[ '1:100' ].cpu_pct === 0 &&
          map[ '1:100' ].cpu_pct_ready === false && map[ '1:100' ].user === 'root' &&
          map[ '1:100' ].uid === 0 && map[ '1:100' ].pr === 20 && map[ '1:100' ].ni === 0 &&
          map[ '1:100' ].virt_bytes === 256 * pageSize && map[ '1:100' ].shr_bytes === 128 * pageSize &&
          map[ '1:100' ].time_ticks === 15 && map[ '1:100' ].cmdline === 'proc-1 --password=[redacted]',
          'pid1 row mismatch')
    check(map[ '1001:500' ].comm === 'proc one' && map[ '1001:500' ].ppid === 1 &&
          map[ '1001:500' ].rss_bytes === 256 * pageSize &&
          map[ '1001:500' ].cpu_pct_ready === false && map[ '1001:500' ].threads === 2 &&
          map[ '1001:500' ].virt_bytes === 1024 * pageSize &&
          map[ '1001:500' ].shr_bytes === 128 * pageSize &&
          map[ '1001:500' ].time_ticks === 150 &&
          map[ '1001:500' ].cmdline === 'proc-1001 --password=[redacted]',
          'pid1001 row mismatch')
    check(map[ '1002:600' ].comm === 'worker' && map[ '1002:600' ].state === 'R' &&
          map[ '1002:600' ].rss_bytes === 128 * pageSize && map[ '1002:600' ].time_ticks === 25 &&
          map[ '1002:600' ].cmdline === 'proc-1002 --password=[redacted]', 'pid1002 row mismatch')
    for (const row of proc.rows)
      check(JSON.stringify(row.trich) === JSON.stringify({ kind: 'other' }),
            'unknown pid must fall back to stable other: ' + JSON.stringify(row.trich))
    const sv = r.view.views.find(v => v.kind === 'processes')

    check(sv.line_count === 3 && sv.rows.length === 3 && sv.surface === 'top' &&
          sv.editable === false, 'SurfaceView processes entry')
    checkProcessInvariants(sv, proc, sv.viewport.rows)
    jsonNoSecrets(r, 'top response')
    const stateResp = await s.request('state')

    check(stateResp.ok === true && typeof stateResp.state === 'string' && typeof stateResp.frame === 'string',
          'state op failed')
    jsonNoSecrets(stateResp, 'state response')
    check(!stateResp.state.includes('1001:500') && !stateResp.frame.includes('proc one'),
          'canonical state/frame leaked process data')
    trace('basic', 'top', {
      created: r.created, view_id: r.view_id, focus: r.focus, pane: r.pane,
      summary: proc.summary, columns: proc.columns, command_mode: proc.command_mode,
      rows: proc.rows.map(x => [ x.id, x.pid, x.ppid, x.user, x.uid, x.pr, x.ni, x.comm,
                                 x.state, x.cpu_pct, x.cpu_pct_ready, x.virt_bytes, x.rss_bytes,
                                 x.shr_bytes, x.mem_pct, x.threads, x.time_ticks, x.starttime,
                                 x.cmdline, x.cmdline_truncated, x.trich ]),
      row_start: proc.row_start, row_count: proc.row_count, filtered_count: proc.filtered_count,
      revision: proc.revision, sort: proc.sort, filter: proc.filter,
      cursor: proc.cursor, selection: proc.selection, window: proc.window,
      surface_rows: sv.rows.map(x => [ x.row, x.id, x.text, x.cells ]),
    })

    // Sort actions.
    r = await s.request('processes', { action: 'sort', key: 'comm', direction: 'asc' })

    check(r.ok === true && r.changed === true && r.sort.key === 'comm' && r.sort.direction === 'asc',
          'sort comm asc')
    let p2 = payloadOfResponse(r).proc

    check(p2.rows.map(x => x.comm).join(',') === 'init,proc one,worker', 'comm asc order')
    const revSort = p2.revision

    check(revSort === 2, 'sort revision increment')
    r = await s.request('processes', { action: 'sort', key: 'comm', toggle: true })

    check(r.ok === true && r.changed === true && r.sort.direction === 'desc', 'sort toggle')
    p2 = payloadOfResponse(r).proc
    check(p2.rows.map(x => x.comm).join(',') === 'worker,proc one,init', 'comm desc order')
    const seqBeforeInvalid = r.seq

    r = await s.request('processes', { action: 'sort', key: 'bogus' })

    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true &&
          r.seq === seqBeforeInvalid, 'invalid sort key')
    r = await s.request('processes', { action: 'sort', key: 'pid', direction: 'sideways' })

    check(r.ok === false && r.code === 'invalid_request' && r.seq === seqBeforeInvalid,
          'invalid sort direction')
    r = await s.request('processes', { action: 'sort', key: 'pid', toggle: 'yes' })

    check(r.ok === false && r.code === 'invalid_request' && r.seq === seqBeforeInvalid,
          'non-bool toggle')
    r = await s.request('processes', { action: 'sort', key: 'pid', direction: 'asc' })

    check(r.ok === true && r.sort.key === 'pid' && r.sort.direction === 'asc', 'sort pid asc')
    p2 = payloadOfResponse(r).proc
    check(p2.rows.map(x => x.pid).join(',') === '1,1001,1002', 'pid asc order')
    trace('basic', 'sort', { order: p2.rows.map(x => x.id), sort: p2.sort, revision: p2.revision })

    // Filter / clear-filter.
    r = await s.request('processes', { action: 'filter', value: 'PROC' })

    check(r.ok === true && r.changed === true && r.filter === 'PROC', 'filter proc')
    p2 = payloadOfResponse(r).proc
    check(p2.row_count === 1 && p2.filtered_count === 1 && p2.rows.length === 1 &&
          p2.rows[ 0 ].id === '1001:500' && p2.summary.tasks.total === 3 &&
          p2.summary.scan.rows_kept === 3, 'filter applied + raw summary preserved')
    const filteredSv = payloadOfResponse(r).sv

    check(filteredSv.line_count === 1, 'filtered line_count')
    trace('basic', 'filter', { filter: p2.filter, row_count: p2.row_count,
                               rows: p2.rows.map(x => x.id), revision: p2.revision })
    r = await s.request('processes', { action: 'filter', value: '1' })

    check(r.ok === true, 'numeric filter')
    p2 = payloadOfResponse(r).proc
    check(p2.row_count === 3 && p2.rows.length === 3, 'numeric pid prefix filter matches all three')
    r = await s.request('processes', { action: 'filter', value: 'zzz' })

    p2 = payloadOfResponse(r).proc
    check(p2.row_count === 0 && p2.rows.length === 0 && p2.selection === null &&
          p2.cursor.row === 0, 'empty filter result')
    r = await s.request('processes', { action: 'filter', value: 'bad\u0001val' })

    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true, 'filter control rejected')
    r = await s.request('processes', { action: 'filter', value: 'a'.repeat(129) })

    check(r.ok === false && r.code === 'invalid_request', 'filter >128 bytes rejected')
    r = await s.request('processes', { action: 'filter' })

    check(r.ok === false && r.code === 'invalid_request', 'filter missing value rejected')
    r = await s.request('processes', { action: 'clear-filter' })

    check(r.ok === true && r.changed === true && r.filter === '', 'clear-filter')
    p2 = payloadOfResponse(r).proc
    check(p2.row_count === 3, 'clear-filter restores rows')
    const revAfterClear = p2.revision
    const seqAfterClear = r.seq

    r = await s.request('processes', { action: 'clear-filter' })

    check(r.ok === true && r.changed === false && r.no_mutation === true &&
          r.seq === seqAfterClear, 'clear-filter no-op')
    check(payloadOfResponse(r).proc.revision === revAfterClear, 'clear-filter no-op revision')

    // Move / select cursor and row_id reconciliation.
    r = await s.request('processes', { action: 'move', delta: 1 })

    check(r.ok === true && r.row === 1 && r.row_id === '1001:500', 'move delta')
    p2 = payloadOfResponse(r).proc
    check(p2.cursor.row === 1 && p2.cursor.row_id === '1001:500' &&
          p2.selection.pid === 1001 && p2.revision === revAfterClear, 'move selection/revision')
    r = await s.request('processes', { action: 'move', index: 99 })

    check(r.ok === true && r.row === 2 && r.row_id === '1002:600', 'move index clamp')
    r = await s.request('processes', { action: 'move', row_id: '1:100' })

    check(r.ok === true && r.row === 0 && r.row_id === '1:100', 'move row_id')
    const seqAtMove = r.seq

    r = await s.request('processes', { action: 'move', row_id: '9999:1' })

    check(r.ok === false && r.code === 'row_not_found' && r.no_mutation === true &&
          r.seq === seqAtMove, 'unknown move row_id')
    r = await s.request('processes', { action: 'move', index: -1 })

    check(r.ok === false && r.code === 'invalid_request' && r.seq === seqAtMove, 'negative index move')
    r = await s.request('processes', { action: 'move', to: 'bottom' })

    check(r.ok === true && r.row === 2 && r.row_id === '1002:600', 'move bottom')
    r = await s.request('processes', { action: 'select', row: 1 })

    check(r.ok === true && r.row === 1 && r.row_id === '1001:500', 'select row')
    r = await s.request('processes', { action: 'select', row_id: '1002:600' })

    check(r.ok === true && r.row === 2 && r.row_id === '1002:600', 'select row_id')
    r = await s.request('processes', { action: 'select', row_id: 'nope:1' })

    check(r.ok === false && r.code === 'row_not_found', 'select unknown row_id')
    const curView = await s.request('view')
    trace('basic', 'cursor', { row: 2, row_id: '1002:600',
                               revision: payloadOfResponse(curView).proc.revision })

    // Scroll action + view-scroll on a tiny table clamp to zero.
    r = await s.request('processes', { action: 'scroll', y: 50 })

    check(r.ok === true && r.scroll.y === 0 && r.pane === 'pane-0', 'scroll action clamp')
    r = await s.request('processes', { action: 'scroll', dy: 10 })

    check(r.ok === true && r.scroll.y === 0, 'scroll dy clamp')
    const seqPreViewScroll = r.seq
    r = await s.request('view-scroll', { y: 10 })

    check(r.ok === true && r.scroll.y === 0 && r.seq === seqPreViewScroll + 1, 'view-scroll clamp on processes')
    r = await s.request('processes', { action: 'scroll' })

    check(r.ok === false && r.code === 'invalid_request', 'scroll needs y/dy')
    trace('basic', 'scroll', { scroll: { x: 0, y: 0 } })

    // Manual refresh at same virtual clock: updates sample/sampled_at only, no revision if no payload change.
    const seqRefresh = (await s.request('view')).seq
    r = await s.request('processes', { action: 'refresh' })

    check(r.ok === true && r.action === 'refresh' && r.sample === 1 && r.sampled_at === 0 &&
          r.seq === seqRefresh, 'manual refresh same clock')
    const revRefresh = r.revision

    check(payloadOfResponse(r).proc.revision === revRefresh, 'refresh revision stable')
    trace('basic', 'refresh', { sample: r.sample, sampled_at: r.sampled_at, revision: r.revision,
                                changed: r.changed })
    r = await s.request('processes', { action: 'tick' })

    check(r.ok === true && r.action === 'tick' && r.sample === 2 && r.sampled_at === 1000 &&
          r.seq === seqRefresh, 'manual tick sample clock')
    check(payloadOfResponse(r).proc.revision === revRefresh + 1, 'tick observable change revision+1')
    trace('basic', 'tick', { sample: r.sample, sampled_at: r.sampled_at, revision: r.revision,
                              changed: r.changed,
                              rows: payloadOfResponse(r).proc.rows.map(x => [ x.id, x.cpu_pct, x.cpu_pct_ready ]) })

    // Processes-required / target errors.
    r = await s.request('processes', { view: 'view-999', action: 'sort', key: 'pid' })

    check(r.ok === false && r.code === 'view_not_found' && r.no_mutation === true, 'unknown view target')
    r = await s.request('processes', { action: 'bogus' })

    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true, 'unknown processes action')

    // Read-only rejection on focused processes view.
    const seqRO = (await s.request('view')).seq
    const stateBefore = await s.request('state')

    for (const ev of [ [ 'key', 'x' ], [ 'type', 'abc' ], [ 'command', 'undo' ],
                       [ 'command', 'redo' ], [ 'command', 'search forward' ] ]) {
      const rr = await s.request('apply', { event: ev, base_seq: seqRO })

      check(rr.ok === false && rr.code === 'read_only_view' && rr.kind === 'processes' &&
            rr.view_id === 'view-0' && rr.editable === false && rr.seq === seqRO,
            'apply event must be read_only_view: ' + JSON.stringify(ev) + ' => ' + JSON.stringify(rr))
    }
    check((await s.request('view')).seq === seqRO, 'read_only_view apply bumped seq')
    let rr = await s.request('save')

    check(rr.ok === false && rr.code === 'read_only_view' && rr.kind === 'processes' &&
          rr.editable === false, 'save on processes')
    rr = await s.request('save-as', { path: 'out.txt' })

    check(rr.ok === false && rr.code === 'read_only_view' && rr.editable === false, 'save-as on processes')
    rr = await s.request('revert-buffer')

    check(rr.ok === false && rr.code === 'read_only_view' && rr.editable === false, 'revert-buffer on processes')
    check(!Fs.existsSync(Path.join(work, 'out.txt')), 'save-as wrote a file')
    rr = await s.request('save-all')

    check(rr.ok === true && rr.seq === seqRO, 'save-all must skip processes with no seq change')
    rr = await s.request('close-buffer')

    check(rr.ok === false && rr.code === 'event_failed' && rr.reason === 'last_buffer' &&
          rr.view_id === 'view-0' && rr.no_mutation === true && rr.seq === seqRO,
          'close-buffer last processes buffer')
    rr = await s.request('close-buffer', { view: 'view-0' })

    check(rr.ok === false && rr.code === 'event_failed' && rr.reason === 'last_buffer' &&
          rr.view_id === 'view-0' && rr.no_mutation === true && rr.seq === seqRO,
          'explicit close-buffer last processes buffer')
    check((await s.request('view')).seq === seqRO, 'read-only rejections changed seq')
    const stateAfter = await s.request('state')

    check(stateAfter.state === stateBefore.state && stateAfter.frame === stateBefore.frame,
          'canonical state/frame changed by processes view/ops')

    // close destroys view and stops sampler (manual state cleared).
    r = await s.request('processes', { action: 'close' })

    check(r.ok === true && r.action === 'close' && r.closed_view_id === 'view-0' &&
          typeof r.fallback_view === 'string' && r.fallback_view !== 'view-0' &&
          r.seq === seqRO + 1, 'processes close response')
    check(!r.view.views.some(v => v.kind === 'processes'), 'closed processes view still present')
    trace('basic', 'close', { closed_view_id: 'view-0', fallback_created: r.fallback_created === true })
    r = await s.request('processes', { action: 'sort', key: 'pid' })

    check(r.ok === false && r.code === 'processes_required' && r.no_mutation === true,
          'processes after close should be processes_required')
  }
  finally {
    await s.close()
  }
}

async function testTrickyManual(work) {
  const root = copyFixture('tricky', work)
  const s = new StdioSession(stdioArgs(work, root), 'tricky-manual')

  try {
    await helloEdit(s)
    let r = await s.request('top')
    let { sv, proc } = payloadOfResponse(r)
    const map = rowMap(proc)

    check(proc.summary.state === 'ok' && proc.summary.scan.pids_seen === 8 &&
          proc.summary.scan.rows_kept === 4 && proc.summary.scan.skipped_denied === 1 &&
          proc.summary.scan.skipped_missing === 1 && proc.summary.scan.skipped_malformed === 2 &&
          proc.summary.scan.truncated === false, 'tricky scan counters')
    check(JSON.stringify(proc.rows.map(x => x.id)) ===
          JSON.stringify([ '10:700', '11:800', '12:900', '17:1000' ]), 'tricky kept rows')
    check(map[ '10:700' ].comm === 'weird (proc) name )', 'comm last-paren parse')
    check(map[ '11:800' ].comm === 'eleven' && map[ '11:800' ].rss_bytes === 16 * proc.summary.page_size_bytes,
          'statm missing fallback to stat rss')
    check(map[ '12:900' ].comm === 'twelve stat' && map[ '12:900' ].rss_bytes === 4 * proc.summary.page_size_bytes &&
          map[ '12:900' ].state === 'Z', 'missing comm uses stat comm')
    check(map[ '17:1000' ].comm === 'seventeen' && map[ '17:1000' ].rss_bytes === 2 * proc.summary.page_size_bytes &&
          map[ '17:1000' ].state === 'R', 'empty comm/stat fallback status Name')
    check(!map[ '13:13' ] && !map[ '14:14' ] && !map[ '15:15' ] && !map[ '16:16' ], 'skipped PIDs must be absent')
    check(proc.summary.tasks.total === 4 && proc.summary.tasks.running === 1 &&
          proc.summary.tasks.sleeping === 2 && proc.summary.tasks.zombie === 1, 'tricky tasks counts')
    check(proc.rows.every(x => x.cpu_pct === 0 && x.cpu_pct_ready === false), 'first sample cpu not ready')
    checkProcessInvariants(sv, proc, sv.viewport.rows)
    trace('tricky', 'top', {
      summary_scan: proc.summary.scan, tasks: proc.summary.tasks,
      rows: proc.rows.map(x => [ x.id, x.comm, x.state, x.rss_bytes, x.mem_pct, x.cpu_pct, x.cpu_pct_ready, x.trich ]),
    })

    // Mutate fixture: utime/stime delta, stat CPU aggregate delta, vanish pid 17.
    mutateProcTicks(root, 10, 25, 7)
    mutateProcTicks(root, 12, 6, 1)
    mutateCpuStat(root, 10, 0, 5, 80, 0, 0, 5, 0)
    {
      const statPath = Path.join(root, 'stat')
      const lines = Fs.readFileSync(statPath, 'utf8').split('\n')
      for (const [ idx, deltas ] of [ [ 1, [ 10, 0, 0, 80, 0, 0, 10, 0 ] ],
                                      [ 2, [ 0, 0, 5, 95, 0, 0, 0, 0 ] ] ]) {
        const fields = lines[ idx ].trim().split(/\s+/)
        for (let i = 0; i < 8; i++)
          fields[ i + 1 ] = String(Number(fields[ i + 1 ]) + deltas[ i ])
        lines[ idx ] = fields.join(' ')
      }
      Fs.writeFileSync(statPath, lines.join('\n'))
    }
    Fs.rmSync(Path.join(root, '17'), { recursive: true })

    r = await s.request('processes', { action: 'tick' })
    check(r.ok === true && r.sample === 1 && r.sampled_at === 1000 && r.seq === 1 && r.changed === true,
          'tricky tick1 metadata')
    ;({ sv, proc } = payloadOfResponse(r))
    const tickMap = rowMap(proc)

    check(proc.summary.scan.pids_seen === 7 && proc.summary.scan.rows_kept === 3 &&
          proc.summary.scan.skipped_missing === 1 && proc.summary.scan.skipped_denied === 1 &&
          proc.summary.scan.skipped_malformed === 2, 'tricky vanished scan counters')
    check(proc.summary.scan.rows_kept === 3 && proc.rows.length === 3, 'vanished pid row dropped')
    check(tickMap[ '10:700' ] && tickMap[ '10:700' ].cpu_pct === 25 &&
          tickMap[ '10:700' ].cpu_pct_ready === true &&
          tickMap[ '10:700' ].comm === 'weird (proc) name )', 'pid10 cpu delta 25% over 1s')
    check(tickMap[ '11:800' ] && tickMap[ '11:800' ].cpu_pct === 0 &&
          tickMap[ '11:800' ].cpu_pct_ready === true, 'pid11 zero delta ready')
    check(tickMap[ '12:900' ] && tickMap[ '12:900' ].cpu_pct === 5 &&
          tickMap[ '12:900' ].cpu_pct_ready === true, 'pid12 cpu delta 5%')
    check(!tickMap[ '17:1000' ], 'pid17 must vanish after directory removal')
    check(proc.summary.cpu.ready === true && proc.summary.cpu.user_pct === 10 &&
          proc.summary.cpu.nice_pct === 0 && proc.summary.cpu.system_pct === 5 &&
          proc.summary.cpu.idle_pct === 80 && proc.summary.cpu.iowait_pct === 0 &&
          proc.summary.cpu.irq_pct === 0 && proc.summary.cpu.softirq_pct === 5 &&
          proc.summary.cpu.steal_pct === 0 && proc.summary.cpu.busy_pct === 20,
          'summary CPU delta percentages: ' + JSON.stringify(proc.summary.cpu))
    check(proc.summary.cpu.per_cpu.length === 2 &&
          proc.summary.cpu.per_cpu[ 0 ].ready === true &&
          proc.summary.cpu.per_cpu[ 0 ].user_pct === 10 &&
          proc.summary.cpu.per_cpu[ 0 ].idle_pct === 80 &&
          proc.summary.cpu.per_cpu[ 0 ].softirq_pct === 10 &&
          proc.summary.cpu.per_cpu[ 1 ].ready === true &&
          proc.summary.cpu.per_cpu[ 1 ].system_pct === 5 &&
          proc.summary.cpu.per_cpu[ 1 ].idle_pct === 95 &&
          proc.summary.cpu.per_cpu[ 1 ].busy_pct === 5,
          'per-CPU delta percentages: ' + JSON.stringify(proc.summary.cpu.per_cpu))
    check(proc.summary.tasks.total === 3 && proc.summary.tasks.running === 0 &&
          proc.summary.tasks.sleeping === 2 && proc.summary.tasks.zombie === 1, 'tick1 tasks')
    trace('tricky', 'tick1', {
      rows: proc.rows.map(x => [ x.id, x.comm, x.state, x.rss_bytes, x.cpu_pct, x.cpu_pct_ready, x.trich ]),
      cpu: proc.summary.cpu, scan: proc.summary.scan, tasks: proc.summary.tasks,
      revision: proc.revision, sample: proc.summary.sample,
    })

    r = await s.request('processes', { action: 'tick' })
    ;({ proc } = payloadOfResponse(r))
    check(r.sample === 2 && r.sampled_at === 2000, 'tick2 clock')
    check(proc.rows.every(x => x.cpu_pct === 0 && x.cpu_pct_ready === true), 'tick2 zero deltas ready')
    check(proc.summary.cpu.ready === false && proc.summary.cpu.busy_pct === 0, 'tick2 no stat delta -> not ready')
    trace('tricky', 'tick2', { cpu_ready: proc.summary.cpu.ready,
                                rows: proc.rows.map(x => [ x.id, x.cpu_pct, x.cpu_pct_ready ]),
                                revision: proc.revision })

    r = await s.request('processes', { action: 'refresh' })
    ;({ proc } = payloadOfResponse(r))
    check(r.sample === 3 && r.sampled_at === 2000 && r.seq === 1, 'manual refresh same sampled_at')
    const revR1 = r.revision

    check(proc.revision === revR1, 'refresh response view revision')
    r = await s.request('processes', { action: 'refresh' })
    ;({ proc } = payloadOfResponse(r))
    check(r.sample === 4 && r.sampled_at === 2000 && r.changed === false &&
          r.revision === revR1, 'second identical refresh no-op')

    // Reappearing pid starts CPU baseline fresh (not ready).
    Fs.cpSync(Path.join(fixturesDir, 'tricky', '17'), Path.join(root, '17'), { recursive: true })
    r = await s.request('processes', { action: 'tick' })
    ;({ proc } = payloadOfResponse(r))
    check(r.sample === 5 && r.sampled_at === 3000, 'tick3 clock')
    const reappear = rowMap(proc)[ '17:1000' ]

    check(reappear && reappear.cpu_pct === 0 && reappear.cpu_pct_ready === false,
          'reappeared pid baseline reset')
    jsonNoSecrets(r, 'tricky tick3 response')
    check(!JSON.stringify(s.responses).includes(SENTINEL), 'secret sentinel leaked in any response')
    check(!s.stderr.includes(SENTINEL), 'secret sentinel leaked in stderr')
  }
  finally {
    await s.close()
  }
}

async function testTopPlacement(work) {
  // Absent -> split with existing source pane file.
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n')
  {
    const s = new StdioSession(stdioArgs(work, Path.join(fixturesDir, 'basic')), 'top-split-absent')

    try {
      await helloEdit(s)
      let r = await s.request('open-file', { path: 'a.txt' })

      check(r.ok === true && r.view_id, 'open-file setup failed')
      const srcView = r.view_id
      let v = (await s.request('view')).view
      const tabsBefore = v.layout.tabs.map(t => t.id)
      const activeTabBefore = v.layout.active_tab
      const activePaneBefore = v.layout.active_pane

      r = await s.request('top', { open_in: 'split', orientation: 'horizontal' })

      check(r.ok === true && r.created === true && r.focus === r.view_id &&
            r.pane && r.pane !== activePaneBefore, 'top absent split response')
      const layout = r.view.layout

      check(layout.root.kind === 'split' && layout.root.orientation === 'horizontal',
            'top split orientation')
      check(layout.active_tab === activeTabBefore && JSON.stringify(layout.tabs.map(t => t.id)) === JSON.stringify(tabsBefore),
            'top split must not change source tabs/active tab')
      const panes = []
      const walk = n => {
        if (!n)
          return
        if (n.kind === 'pane')
          panes.push(n)
        else
          (n.children || []).forEach(walk)
      }
      walk(layout.root)
      const procPane = panes.find(p => p.view === r.view_id)
      const srcPane = panes.find(p => p.id === activePaneBefore)

      check(procPane && procPane.id === r.pane && procPane.id === layout.active_pane,
            'new focused pane holds processes view')
      check(srcPane && srcPane.view === srcView, 'source pane unchanged')
      check(panes.filter(p => p.view === r.view_id).length === 1, 'one split occurrence')
      check(r.view.views.filter(x => x.kind === 'processes').length === 1, 'single processes view record')
      await s.request('processes', { action: 'close' })
    }
    finally {
      await s.close()
    }
  }
  // Blank -> current -> present current -> repeated split.
  {
    const s = new StdioSession(stdioArgs(work, Path.join(fixturesDir, 'basic')), 'top-current-split')

    try {
      await helloEdit(s)
      let r = await s.request('top')

      check(r.ok === true && r.created === true && r.view_id === 'view-0', 'top current initial')
      const vid = r.view_id

      r = await s.request('top', { open_in: 'current' })

      check(r.ok === true && r.created === false && r.view_id === vid && r.focus === vid &&
            r.seq === 2, 'top present current reuses view')
      let v = (await s.request('view')).view
      let count = 0
      const walk = n => {
        if (!n)
          return
        if (n.kind === 'pane') {
          if (n.view === vid)
            count++
        }
        else
          (n.children || []).forEach(walk)
      }
      walk(v.layout.root)
      check(count === 1, 'top current must not duplicate occurrence in active pane')
      check(v.views.filter(x => x.kind === 'processes').length === 1, 'singleton view record')

      r = await s.request('top', { open_in: 'split' })

      check(r.ok === true && r.created === false && r.view_id === vid, 'top present split')
      const firstSplitPane = r.pane
      v = (await s.request('view')).view
      count = 0
      walk(v.layout.root)
      check(count === 2, 'present split adds second occurrence')
      check(v.views.filter(x => x.kind === 'processes').length === 1, 'still single view record after split')

      r = await s.request('top', { open_in: 'split' })

      check(r.ok === true && r.created === false && r.view_id === vid && r.pane !== firstSplitPane,
            'repeated split adds another occurrence')
      v = (await s.request('view')).view
      count = 0
      walk(v.layout.root)
      check(count === 3, 'repeated split creates third pane occurrence')
      check(v.views.filter(x => x.kind === 'processes').length === 1, 'single record after repeated split')

      const sv = v.views.find(x => x.kind === 'processes')

      check(sv.processes.available === true && sv.processes.rows.length === 3, 'split view payload')
      const close = await s.request('processes', { action: 'close' })

      check(close.ok === true, 'close after splits')
      v = (await s.request('view')).view
      check(!v.views.some(x => x.kind === 'processes'), 'all occurrences/record removed on close')
    }
    finally {
      await s.close()
    }
  }
}

async function testLargeWindows(work) {
  const big = Path.join(work, 'large')
  const gen = spawnSync(Process.execPath, [ Path.join(fixturesDir, 'generate-large.mjs'), big, '1024' ],
                        { encoding: 'utf8' })

  check(gen.status === 0, 'generate-large failed: ' + gen.stderr)
  const s = new StdioSession(stdioArgs(work, big), 'large-windows')

  try {
    await helloEdit(s)
    let r = await s.request('top')
    let { sv, proc } = payloadOfResponse(r)

    check(proc.summary.scan.pids_seen === 1024 && proc.summary.scan.rows_kept === 1024 &&
          proc.summary.tasks.total === 1024, 'large fixture summary')
    check(proc.row_count === 1024 && proc.filtered_count === 1024 && sv.line_count === 1024,
          'large counts')
    check(sv.viewport.modeline_rows === 1 &&
          sv.viewport.content_rows === sv.viewport.rows - 1,
          'large pane content/modeline geometry mismatch: ' + JSON.stringify(sv.viewport))
    check(proc.rows.length === 22, 'large initial window rows (table 14 + overscan 8)')
    check(proc.window.start_row === 0 && proc.window.row_count === 22 &&
          proc.window.truncated === false, 'large initial window metadata')
    check(proc.rows[ 0 ].id === '1000:1500' && proc.rows[ 21 ].id === '1021:1521',
          'large initial sorted ids')
    checkProcessInvariants(sv, proc, sv.viewport.rows)
    check(!JSON.stringify(r).includes(SENTINEL), 'large sentinel leak')

    r = await s.request('processes', { action: 'scroll', y: 500 })
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.row_start === 500 && proc.window.start_row === 500 && proc.rows.length === 22 &&
          proc.rows[ 0 ].id === '1500:2000' && r.scroll.y === 500, 'large scroll y=500 window')
    checkProcessInvariants(sv, proc, sv.viewport.rows)

    r = await s.request('processes', { action: 'scroll', y: 2000 })
    ;({ sv, proc } = payloadOfResponse(r))
    check(r.scroll.y === 1010 && proc.row_start === 1010 && proc.rows.length === 14 &&
          proc.rows[ 0 ].id === '2010:2510', 'large scroll clamp to max')
    checkProcessInvariants(sv, proc, sv.viewport.rows)

    r = await s.request('processes', { action: 'scroll', y: 0 })
    ;({ proc } = payloadOfResponse(r))
    check(proc.row_start === 0 && proc.rows.length === 22, 'large scroll back to 0')

    // Window cap 256 with truncated true at a tall viewport (rows=300).
    r = await s.request('apply', { event: [ 'resize', 80, 300 ] })
    check(r.ok === true, 'resize event on processes focus failed: ' + JSON.stringify(r).slice(0, 200))
    r = await s.request('view')
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.rows.length === 256 && proc.window.row_count === 256 &&
          proc.window.truncated === true && proc.row_count === 1024,
          'row cap 256 + truncated flag at tall viewport')
    checkProcessInvariants(sv, proc, sv.viewport.rows)
    const encodedBytes = Buffer.byteLength(JSON.stringify(proc), 'utf8')

    check(encodedBytes <= 262144 + 4096, 'processes payload exceeds byte cap: ' + encodedBytes)

    r = await s.request('processes', { action: 'filter', value: 'proc-1000' })
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.row_count === 1 && proc.rows.length === 1 && proc.rows[ 0 ].comm === 'proc-1000',
          'large comm filter')
    r = await s.request('processes', { action: 'clear-filter' })
    ;({ proc } = payloadOfResponse(r))
    check(proc.row_count === 1024, 'large clear filter')
  }
  finally {
    await s.close()
  }
}

async function testReadOnlySTDIO(work) {
  const s = new StdioSession(stdioArgs(work, Path.join(fixturesDir, 'basic'), [ '--role', 'read-only' ]),
                             'read-only-stdio')

  try {
    const h = await s.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                         role: 'read-only', capabilities: [ 'processes' ] })

    check(h.ok === true, 'read-only hello failed')
    check(h.processes_access && h.processes_access.mode === 'host' && h.processes_access.granted === false,
          'read-only must not be granted processes')
    check(!h.negotiated_capabilities || !h.negotiated_capabilities.includes('processes'),
          'read-only negotiated processes')
    let r = await s.request('top')

    check(r.ok === false && r.code === 'capability_denied' && r.role === 'read-only' &&
          r.op === 'top' && r.seq === 0, 'read-only top denial')
    r = await s.request('processes', { action: 'sort', key: 'pid' })

    check(r.ok === false && r.code === 'capability_denied' && r.role === 'read-only' &&
          r.op === 'processes' && r.seq === 0, 'read-only processes denial')
    r = await s.request('view')

    check(r.ok === true && r.view.views.length === 0, 'read-only view after denial')
  }
  finally {
    await s.close()
  }
}

async function testSocketRoles(work) {
  // Host mode socket: host-token required for edit clients; per-connection redaction.
  const runtime = Path.join(work, 'rt-host')
  Fs.mkdirSync(runtime, { recursive: true })
  const { svc, socketPath, token, hostTokenPath } = await startSocket(
    work, runtime, Path.join(fixturesDir, 'basic'), 'host')

  try {
    check(Fs.existsSync(hostTokenPath), 'host-token file missing in host mode')
    check((Fs.statSync(hostTokenPath).mode & 0o777) === 0o600, 'host-token must be 0600')
    check((Fs.statSync(socketPath).mode & 0o777) === 0o600, 'socket must be 0600')
    const hostToken = Fs.readFileSync(hostTokenPath, 'utf8').trim()
    const host = await new SocketClient(socketPath).connect()
    const insecure = await new SocketClient(socketPath).connect()
    const readOnly = await new SocketClient(socketPath).connect()

    try {
      let h = await host.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                            token, host_token: hostToken, role: 'edit',
                                            capabilities: [ 'processes' ] })

      check(h.ok === true && h.processes_access.mode === 'host' &&
            h.processes_access.granted === true &&
            h.negotiated_capabilities.includes('processes'), 'host socket hello grant')
      const hi = await insecure.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                                   token, role: 'edit', capabilities: [ 'processes' ] })

      check(hi.ok === true && hi.processes_access.mode === 'host' &&
            hi.processes_access.granted === false &&
            (!hi.negotiated_capabilities || !hi.negotiated_capabilities.includes('processes')),
            'socket edit without host_token must be denied')
      const hr = await readOnly.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                                   token, host_token: hostToken, role: 'read-only',
                                                   capabilities: [ 'processes' ] })

      check(hr.ok === true && hr.processes_access.granted === false, 'read-only host_token still denied')
      let r = await insecure.request('top')

      check(r.ok === false && r.code === 'capability_denied' &&
            r.capability === 'processes' && r.mode === 'host' && r.no_mutation === true &&
            r.seq === 0, 'socket insecure top denied')
      r = await host.request('subscribe', {})
      const subId = r.subscriber

      check(r.ok === true && subId, 'host subscribe')
      await host.waitEvent(ev => ev.event === 'update', 'host initial update')
      r = await readOnly.request('subscribe', {})

      check(r.ok === true && r.subscriber, 'read-only subscribe')
      await readOnly.waitEvent(ev => ev.event === 'update', 'read-only initial update')
      // Host opens top: manual initial sample synchronous.
      r = await host.request('top')

      check(r.ok === true && r.created === true && r.processes.available === true &&
            r.processes.rows.length === 3, 'host top open')
      const hostViewId = r.view_id

      // Read-only + insecure see redacted placeholder, no counts/PIDs/revision.
      for (const [ client, label ] of [ [ readOnly, 'read-only' ], [ insecure, 'insecure-edit' ] ]) {
        const vr = await client.request('view')

        check(vr.ok === true, label + ' view failed')
        const sv = vr.view.views.find(x => x.kind === 'processes')

        check(sv && sv.processes, label + ' should see processes layout entry')
        check(sv.processes.kind === 'processes' && sv.processes.available === false &&
              sv.processes.reason === 'capability_denied', label + ' redaction reason')
        check(!Object.hasOwn(sv.processes, 'summary') && !Object.hasOwn(sv.processes, 'rows') &&
              !Object.hasOwn(sv.processes, 'columns') && !Object.hasOwn(sv.processes, 'revision') &&
              !Object.hasOwn(sv.processes, 'cursor') && !Object.hasOwn(sv.processes, 'selection') &&
              !Object.hasOwn(sv.processes, 'sort') && !Object.hasOwn(sv.processes, 'filter') &&
              !Object.hasOwn(sv.processes, 'window'), label + ' redaction leaked fields')
        check(!sv.rows || sv.rows.length === 0, label + ' redaction leaked surface rows')
        check(sv.line_count === 0 && !sv.content_revision, label + ' redaction leaked counts/revision')
        jsonNoSecrets(vr, label + ' view')
        check(!JSON.stringify(vr).includes('1001:500') && !JSON.stringify(vr).includes('proc one'),
              label + ' view leaked process data')
      }
      // Tick via host mutates ready flags so a processes-update event fires.
      r = await host.request('processes', { action: 'tick' })

      check(r.ok === true && r.seq === 1, 'host tick')
      const upd = await host.waitEvent(ev => ev.event === 'processes-update' && ev.view_id === hostViewId,
                                       'host processes-update')

      check(upd.subscriber === subId && upd.seq === 1 && upd.revision >= 2 &&
            upd.processes && upd.processes.kind === 'processes' &&
            upd.processes.rows.length === 3 && upd.sampled_at === 1000,
            'processes-update shape: ' + JSON.stringify(upd).slice(0, 300))
      check(!Object.hasOwn(upd, 'state') && !Object.hasOwn(upd, 'frame'), 'processes-update has state/frame')
      await sleep(120)
      check(!readOnly.events.some(ev => ev.event === 'processes-update'),
            'read-only subscriber received processes-update')
      check(!insecure.events.some(ev => ev.event === 'processes-update'),
            'unauthorized subscriber received processes-update')
      for (const ev of readOnly.events) {
        jsonNoSecrets(ev, 'read-only event')
        check(!JSON.stringify(ev).includes('proc one'), 'read-only event leaked process data')
      }
      // Unauthorized view-scroll denial.
      r = await insecure.request('view-scroll', { y: 1 })

      check(r.ok === false && r.code === 'capability_denied' && r.capability === 'processes' &&
            r.no_mutation === true && r.seq === 1, 'insecure view-scroll denial')
      r = await readOnly.request('view-scroll', { y: 1 })

      check(r.ok === false && r.code === 'capability_denied' && r.role === 'read-only' &&
            r.op === 'view-scroll', 'read-only view-scroll role denial')
      await host.request('quit')
    }
    finally {
      host.close()
      insecure.close()
      readOnly.close()
    }
  }
  finally {
    await svc.quit()
  }
  check(!Fs.existsSync(hostTokenPath), 'host-token file was not removed on clean exit')

  // Socket access mode: requesting capability grants edit/command (no host token needed).
  const rtSocket = Path.join(work, 'rt-socket')
  Fs.mkdirSync(rtSocket, { recursive: true })
  const sk = await startSocket(work, rtSocket, Path.join(fixturesDir, 'basic'), 'socket',
                               [ '--role', 'command' ])

  try {
    const editNoReq = await new SocketClient(sk.socketPath).connect()
    const editReq = await new SocketClient(sk.socketPath).connect()
    const cmdReq = await new SocketClient(sk.socketPath).connect()
    const roReq = await new SocketClient(sk.socketPath).connect()

    try {
      let h = await editNoReq.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                                 token: sk.token, role: 'edit' })

      check(h.ok === true && h.processes_access.mode === 'socket' &&
            h.processes_access.granted === false, 'socket mode edit without request denied')
      h = await editReq.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                           token: sk.token, role: 'edit', capabilities: [ 'processes' ] })
      check(h.ok === true && h.processes_access.granted === true &&
            h.negotiated_capabilities.includes('processes'), 'socket mode edit request grant')
      h = await cmdReq.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                          token: sk.token, role: 'command', capabilities: [ 'processes' ] })
      check(h.ok === true && h.processes_access.granted === true, 'socket mode command grant')
      h = await roReq.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                         token: sk.token, role: 'read-only', capabilities: [ 'processes' ] })
      check(h.ok === true && h.processes_access.granted === false, 'socket mode read-only denied')
      let r = await cmdReq.request('lifecycle', { action: 'status' })

      check(r.ok === true && r.processes && r.processes.running === false &&
            r.processes.interval_ms === 1000 && r.processes.samples >= 0,
            'socket lifecycle before top: ' + JSON.stringify(r.processes))
      r = await editReq.request('top')
      check(r.ok === true && r.processes.available === true && r.processes.rows.length === 3,
            'socket mode edit top rows')
      r = await cmdReq.request('lifecycle', { action: 'status' })
      check(r.processes.running === true && r.processes.samples >= 1, 'lifecycle after top')
      r = await editReq.request('processes', { action: 'close' })
      check(r.ok === true, 'socket edit close')
      r = await cmdReq.request('lifecycle', { action: 'status' })
      check(r.processes.running === false, 'lifecycle after close')
      await cmdReq.request('quit')
    }
    finally {
      editNoReq.close()
      editReq.close()
      cmdReq.close()
      roReq.close()
    }
  }
  finally {
    await sk.svc.quit()
  }
}

async function testOffModeAndRestore(work) {
  // Off mode stdio command with restore file containing processes: redacted, no sampler.
  const rt = Path.join(work, 'offrestore')
  Fs.mkdirSync(rt, { recursive: true })
  const restorePath = Path.join(rt, 'restore.json')
  const restoreConfig = {
    schema: 'trich-restore', version: 1, context_id: 'ctx', seq: 0,
    size: { cols: 80, rows: 24 },
    workspace: { id: 'workspace-0', kind: 'workspace', root: '.' },
    worktree: { id: 'workspace-0', kind: 'worktree', root: '.' },
    buffers: [],
    views: [ { id: 'view-0', kind: 'processes', surface: 'top', title: 'top',
               processes: { sort: { key: 'pid', direction: 'asc' }, filter: '', cursor: 0 } } ],
    layout: {
      active_pane: 'pane-0', focus: 'view-0',
      root: { kind: 'pane', id: 'pane-0', view: 'view-0' },
      tabs: [ { id: 'tab-0', view: 'view-0', title: 'top', kind: 'processes',
                active_pane: 'pane-0', focus: 'view-0',
                root: { kind: 'pane', id: 'pane-0', view: 'view-0' } } ],
      active_tab: 'tab-0', active_tab_index: 0,
    },
  }

  Fs.writeFileSync(restorePath, JSON.stringify(restoreConfig))
  {
    const s = new StdioSession(stdioArgs(work, Path.join(fixturesDir, 'basic'),
                                         [ '--role', 'command', '--processes-access', 'off',
                                           '--restore-file', restorePath ]), 'off-restore')

    try {
      const h = await s.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                           role: 'command', capabilities: [ 'processes' ] })

      check(h.ok === true && h.processes_access.mode === 'off' && h.processes_access.granted === false,
            'off mode hello')
      let r = await s.request('top')

      check(r.ok === false && r.code === 'capability_denied' && r.capability === 'processes' &&
            r.mode === 'off' && r.no_mutation === true && r.seq === 0, 'off mode top denial')
      r = await s.request('view')
      const sv = r.view.views.find(x => x.kind === 'processes')

      check(sv && sv.processes.kind === 'processes' && sv.processes.available === false &&
            sv.processes.reason === 'processes_disabled', 'off restore redaction')
      jsonNoSecrets(r, 'off restore view')
      check(!JSON.stringify(r).includes('proc one') && !JSON.stringify(r).includes('1001:500'),
            'off restore leaked rows')
      r = await s.request('lifecycle', { action: 'status' })

      check(r.ok === true && r.processes.running === false && r.processes.samples === 0,
            'off mode must never sample')
    }
    finally {
      await s.close()
    }
  }

  // Restore config save/load/reconciliation on basic manual.
  const rt2 = Path.join(work, 'restore2')
  const rt2work = Path.join(work, 'restore2work')
  Fs.mkdirSync(rt2, { recursive: true })
  Fs.mkdirSync(rt2work, { recursive: true })
  const rpath2 = Path.join(rt2, 'restore.json')

  {
    const s = new StdioSession(stdioArgs(rt2work, Path.join(fixturesDir, 'basic'),
                                         [ '--role', 'command', '--restore-file', rpath2 ]), 'restore-save')

    try {
      await s.request('hello', { protocol: 'trich-context', protocol_version: 1, role: 'command',
                                 capabilities: [ 'processes' ] })
      let r = await s.request('top')

      check(r.ok === true && r.created === true, 'restore-save top')
      r = await s.request('processes', { action: 'sort', key: 'mem_pct', direction: 'desc' })
      check(r.ok === true, 'restore-save sort')
      r = await s.request('processes', { action: 'filter', value: 'proc' })
      check(r.ok === true, 'restore-save filter')
      r = await s.request('processes', { action: 'move', delta: 1 })
      check(r.ok === true && r.row_id === '1001:500', 'restore-save move')
      const save = await s.request('restore-save')

      check(save.ok === true && save.views === 1 && save.bytes > 0, 'restore-save response')
      jsonNoSecrets(save, 'restore-save response')
      const saved = JSON.parse(Fs.readFileSync(rpath2, 'utf8'))
      const pv = saved.views.find(v => v.kind === 'processes')

      check(pv && pv.processes && pv.processes.sort && pv.processes.sort.key === 'mem_pct' &&
            pv.processes.sort.direction === 'desc' && pv.processes.filter === 'proc' &&
            typeof pv.processes.cursor === 'number' && pv.processes.selected_id === '1001:500',
            'restore processes config saved')
      const savedText = Fs.readFileSync(rpath2, 'utf8')

      check(!savedText.includes(SENTINEL), 'restore file sentinel leak')
      for (const key of [ 'summary', 'columns', 'revision', 'scan', 'tasks', 'sampled_at',
                          'window', 'cpu_pct', 'rss_bytes', 'comm', 'cmdline', 'cmdline_truncated',
                          'command_mode', 'user', 'virt_bytes', 'shr_bytes', 'time_ticks' ])
        check(!savedText.includes('"' + key + '"'), 'restore file persisted live process payload key ' + key)
      check(!savedText.includes('proc one') && !savedText.includes('worker'), 'restore file leaked comm')
    }
    finally {
      await s.close()
    }
  }
  {
    const s = new StdioSession(stdioArgs(rt2work, Path.join(fixturesDir, 'basic'),
                                         [ '--role', 'command', '--restore-file', rpath2 ]), 'restore-load')

    try {
      await s.request('hello', { protocol: 'trich-context', protocol_version: 1, role: 'command',
                                 capabilities: [ 'processes' ] })
      const r = await s.request('view')
      const sv = r.view.views.find(v => v.kind === 'processes')

      check(sv && sv.processes.available === true, 'restored processes view authorized')
      const proc = sv.processes

      check(proc.summary.state === 'ok' && proc.summary.sampled_at === 0 && proc.summary.sample === 0,
            'manual restore first sample deterministic')
      check(proc.sort.key === 'mem_pct' && proc.sort.direction === 'desc' && proc.filter === 'proc',
            'restored sort/filter config')
      check(proc.row_count === 1 && proc.rows[ 0 ].id === '1001:500' && proc.cursor.row === 0 &&
            proc.cursor.row_id === '1001:500', 'restored selected_id match wins over cursor')
    }
    finally {
      await s.close()
    }
  }
  // selected_id stale -> clamped saved cursor fallback.
  const stalePath = Path.join(rt2, 'restore-stale.json')
  const stale = JSON.parse(Fs.readFileSync(rpath2, 'utf8'))
  const pvStale = stale.views.find(v => v.kind === 'processes').processes

  pvStale.filter = ''
  pvStale.sort = { key: 'pid', direction: 'asc' }
  pvStale.cursor = 2
  pvStale.selected_id = '9999:1'
  Fs.writeFileSync(stalePath, JSON.stringify(stale))
  {
    const s = new StdioSession(stdioArgs(rt2work, Path.join(fixturesDir, 'basic'),
                                         [ '--role', 'command', '--restore-file', stalePath ]), 'restore-stale')

    try {
      await s.request('hello', { protocol: 'trich-context', protocol_version: 1, role: 'command' })
      const r = await s.request('view')
      const proc = r.view.views.find(v => v.kind === 'processes').processes

      check(proc.row_count === 3, 'stale restore row count')
      check(proc.cursor.row === 2 && proc.cursor.row_id === '1002:600' &&
            proc.selection && proc.selection.pid === 1002, 'stale selected_id falls back to clamped cursor')
    }
    finally {
      await s.close()
    }
  }
  // Restore salvage repairs malformed per-view processes fields; JSON-level
  // type/unknown-field corruption remains a clean exit-2 rejection.
  const baseRestore = JSON.parse(Fs.readFileSync(rpath2, 'utf8'))
  baseRestore.views = [ baseRestore.views.find(v => v.kind === 'processes') ]
  baseRestore.buffers = []
  const badCases = []
  const salvageCases = []
  const clone = () => JSON.parse(JSON.stringify(baseRestore))
  let b = clone()

  b.views.push({ id: 'view-1', kind: 'output', surface: 'shell', title: 'shell', processes: null })
  b.layout.tabs.push({ id: 'tab-1', view: 'view-1', title: 'shell', kind: 'output',
                       active_pane: 'pane-1', focus: 'view-1',
                       root: { kind: 'pane', id: 'pane-1', view: 'view-1' } })
  salvageCases.push([ 'processes-null-on-other-kind', b ])
  b = clone(); b.views[ 0 ].buffer = 'x.txt'; salvageCases.push([ 'processes-buffer', b ])
  b = clone()
  b.views.push({ id: 'view-1', kind: 'processes', surface: 'top', title: 'top',
                 processes: { sort: { key: 'pid', direction: 'asc' }, filter: '', cursor: 0 } })
  b.layout.tabs.push({ id: 'tab-1', view: 'view-1', title: 'top', kind: 'processes',
                       active_pane: 'pane-1', focus: 'view-1',
                       root: { kind: 'pane', id: 'pane-1', view: 'view-1' } })
  salvageCases.push([ 'duplicate-processes-view', b ])
  b = clone(); b.views[ 0 ].processes.sort.key = 'bogus'; salvageCases.push([ 'sort-key-unknown', b ])
  b = clone(); b.views[ 0 ].processes.sort.direction = 'sideways'; salvageCases.push([ 'sort-direction-unknown', b ])
  b = clone(); b.views[ 0 ].processes.sort = 'nope'; badCases.push([ 'sort-not-object', b ])
  b = clone(); b.views[ 0 ].processes.filter = 5; badCases.push([ 'filter-nonstring', b ])
  b = clone(); b.views[ 0 ].processes.filter = 'a'.repeat(129); salvageCases.push([ 'filter-too-long', b ])
  b = clone(); b.views[ 0 ].processes.filter = 'bad\u0001'; salvageCases.push([ 'filter-control', b ])
  b = clone(); b.views[ 0 ].processes.cursor = -1; salvageCases.push([ 'cursor-negative', b ])
  b = clone(); b.views[ 0 ].processes.cursor = 1.5; badCases.push([ 'cursor-noninteger', b ])
  b = clone(); b.views[ 0 ].processes.selected_id = 42; badCases.push([ 'selected-nonstring', b ])
  b = clone(); b.views[ 0 ].processes.selected_id = 'x'.repeat(65); salvageCases.push([ 'selected-too-long', b ])
  b = clone(); b.views[ 0 ].processes.selected_id = 'bad\u0001'; salvageCases.push([ 'selected-control', b ])
  b = clone(); b.views[ 0 ].processes = [ 1, 2 ]; badCases.push([ 'processes-nonobject', b ])
  for (const [ name, bad ] of badCases) {
    const p = Path.join(rt2, 'bad-' + name + '.json')

    Fs.writeFileSync(p, JSON.stringify(bad))
    const res = spawnSync(binary, stdioArgs(rt2work, Path.join(fixturesDir, 'basic'),
                                            [ '--restore-file', p ]), { input: '', encoding: 'utf8', timeout: 5000 })

    check(res.status === 2, 'bad restore ' + name + ' should exit 2, got ' + res.status +
          ' stderr=' + (res.stderr || '').slice(0, 200))
    check(!(res.stderr || '').includes(SENTINEL), 'bad restore echoed secret sentinel')
  }
  for (const [ name, bad ] of salvageCases) {
    const p = Path.join(rt2, 'salvage-' + name + '.json')

    Fs.writeFileSync(p, JSON.stringify(bad))
    const res = spawnSync(binary, stdioArgs(rt2work, Path.join(fixturesDir, 'basic'),
                                            [ '--restore-file', p ]), { input: '', encoding: 'utf8', timeout: 5000 })

    check(res.status === 0, 'salvage restore ' + name + ' should exit 0, got ' + res.status +
          ' stderr=' + (res.stderr || '').slice(0, 200))
    check((res.stderr || '').includes('trich-slice: restore: salvaged'),
          'salvage restore ' + name + ' missing safe salvage diagnostic: ' +
          (res.stderr || '').slice(0, 200))
    check(!(res.stderr || '').includes(SENTINEL), 'salvage restore echoed secret sentinel')
  }
}

function findPaneScroll(node, viewID) {
  if (!node || typeof node !== 'object')
    return null
  if (node.kind === 'pane' && node.view === viewID)
    return node.scroll || { x: 0, y: 0 }
  for (const child of node.children || []) {
    const found = findPaneScroll(child, viewID)

    if (found)
      return found
  }
  return null
}

function findProcessPane(node, viewID, fn) {
  if (!node || typeof node !== 'object')
    return
  if (node.kind === 'pane' && node.view === viewID)
    fn(node)
  for (const child of node.children || [])
    findProcessPane(child, viewID, fn)
}

async function testRestoreScrollLiveAndStale(work) {
  const root = Path.join(work, 'scroll-proc')
  const gen = spawnSync(Process.execPath, [ Path.join(fixturesDir, 'generate-large.mjs'), root, '60' ],
                        { encoding: 'utf8' })

  check(gen.status === 0, 'generate-large scroll root failed: ' + gen.stderr)
  const rt = Path.join(work, 'scroll-restore')
  const wd = Path.join(work, 'scroll-work')
  const restorePath = Path.join(rt, 'restore.json')

  Fs.mkdirSync(rt, { recursive: true })
  Fs.mkdirSync(wd, { recursive: true })
  let savedViewID = ''
  {
    const s = new StdioSession(stdioArgs(wd, root, [ '--role', 'command', '--restore-file', restorePath ]),
                               'restore-scroll-save')

    try {
      const hello = await s.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                               role: 'command', capabilities: [ 'processes' ] })

      check(hello.ok === true, 'scroll restore save hello')
      let r = await s.request('top')

      savedViewID = r.view_id
      check(r.ok === true && r.created === true, 'scroll restore top open')
      r = await s.request('processes', { action: 'sort', key: 'pid', direction: 'asc' })
      check(r.ok === true, 'scroll restore sort')
      r = await s.request('processes', { action: 'filter', value: 'proc-1' })
      check(r.ok === true, 'scroll restore filter')
      r = await s.request('processes', { action: 'move', index: 10 })
      check(r.ok === true && r.row_id === '1010:1510', 'scroll restore move')
      r = await s.request('processes', { action: 'scroll', y: 5 })
      check(r.ok === true && r.scroll.y === 5, 'scroll restore scroll')
      const save = await s.request('restore-save')

      check(save.ok === true && save.views === 1, 'scroll restore save: ' + JSON.stringify(save))
    }
    finally {
      await s.close()
    }
  }
  const savedText = Fs.readFileSync(restorePath, 'utf8')
  const saved = JSON.parse(savedText)
  const sv0 = saved.views.find(x => x.kind === 'processes')

  check(sv0 && sv0.processes.sort.key === 'pid' && sv0.processes.sort.direction === 'asc' &&
        sv0.processes.filter === 'proc-1' && sv0.processes.cursor === 10 &&
        sv0.processes.selected_id === '1010:1510', 'scroll restore saved config')
  const paneScroll = findPaneScroll(saved.layout.root, sv0.id)

  check(paneScroll && paneScroll.y === 5, 'scroll restore saved pane scroll')
  for (const key of [ 'summary', 'columns', 'revision', 'scan', 'tasks', 'sampled_at',
                      'sample', 'window', 'cpu_pct', 'rss_bytes', 'comm', 'row_count',
                      'cmdline', 'cmdline_truncated', 'command_mode', 'user', 'virt_bytes' ])
    check(!savedText.includes('"' + key + '"'), 'scroll restore persisted live payload key ' + key)
  check(!savedText.includes('"rows":['), 'scroll restore persisted process rows array')
  check(!savedText.includes(SENTINEL), 'scroll restore leaked sentinel')
  check(!savedText.includes('proc-1000') && !savedText.includes('1000:1500') && !savedText.includes('--password='),
        'scroll restore leaked row/comm/cmdline data')

  // Manual restore: fresh synchronous sample, config/cursor/scroll restored,
  // then vanished root -> stale retaining rows, recovery -> ok.
  {
    const s = new StdioSession(stdioArgs(wd, root, [ '--restore-file', restorePath ]),
                               'restore-scroll-load')

    try {
      await helloEdit(s)
      let r = await s.request('view')
      let { sv, proc } = payloadOfResponse(r)

      check(proc.summary.state === 'ok' && proc.summary.sample === 0 && proc.summary.sampled_at === 0,
            'scroll restore manual immediate sample')
      check(proc.row_count === 60 && proc.row_start === 5 && proc.rows.length === 22,
            'scroll restore pane scroll window: ' + proc.row_start)
      check(proc.filter === 'proc-1' && proc.sort.key === 'pid' && proc.sort.direction === 'asc',
            'scroll restore config')
      check(proc.cursor.row === 10 && proc.cursor.row_id === '1010:1510' &&
            proc.selection && proc.selection.pid === 1010, 'scroll restore cursor/selected_id')
      checkProcessInvariants(sv, proc, sv.viewport.rows)
      const ps = findPaneScroll(r.view.layout.root, sv.id)

      check(ps && ps.y === 5, 'scroll restore pane scroll y')
      check(savedViewID !== '' && sv.id === savedViewID, 'scroll restore view id')

      Fs.renameSync(root, root + '.away')
      r = await s.request('processes', { action: 'tick' })
      ;({ proc } = payloadOfResponse(r))
      check(proc.summary.state === 'stale' && proc.summary.stale === true &&
            typeof proc.summary.error === 'string' && proc.summary.error.length > 0 &&
            proc.row_count === 60 && proc.rows.length > 0, 'scroll restore vanished proc root stale')
      Fs.renameSync(root + '.away', root)
      r = await s.request('processes', { action: 'tick' })
      ;({ proc } = payloadOfResponse(r))
      check(proc.summary.state === 'ok' && proc.summary.stale === false &&
            proc.summary.error === '' && proc.row_count === 60, 'scroll restore proc root recovery')
    }
    finally {
      await s.close()
    }
  }

  // Stale selected_id + out-of-range cursor clamps; null processes defaults;
  // out-of-range pane scroll clamps to fresh row count.
  {
    const clone = JSON.parse(savedText)
    const pcfg = clone.views.find(x => x.kind === 'processes').processes

    pcfg.filter = ''
    pcfg.sort = { key: 'pid', direction: 'asc' }
    pcfg.cursor = 9999
    pcfg.selected_id = '9999:1'
    const clampPath = Path.join(rt, 'clamp.json')

    Fs.writeFileSync(clampPath, JSON.stringify(clone))
    const s = new StdioSession(stdioArgs(wd, root, [ '--restore-file', clampPath ]),
                               'restore-clamp')

    try {
      await helloEdit(s)
      const r = await s.request('view')
      const { proc } = payloadOfResponse(r)

      check(proc.row_count === 60 && proc.cursor.row === 59 &&
            proc.cursor.row_id === '1059:1559' && proc.selection &&
            proc.selection.pid === 1059, 'restore stale selected_id/cursor clamp')
    }
    finally {
      await s.close()
    }
  }
  {
    const clone = JSON.parse(savedText)
    const pv = clone.views.find(x => x.kind === 'processes')

    pv.processes = null
    findProcessPane(clone.layout.root, pv.id, p => {
      p.scroll = { x: 0, y: 999 }
    })
    const defaultPath = Path.join(rt, 'defaults.json')

    Fs.writeFileSync(defaultPath, JSON.stringify(clone))
    const s = new StdioSession(stdioArgs(wd, root, [ '--restore-file', defaultPath ]),
                               'restore-defaults')

    try {
      await helloEdit(s)
      const r = await s.request('view')
      const { proc } = payloadOfResponse(r)

      check(proc.summary.state === 'ok' && proc.sort.key === 'cpu_pct' &&
            proc.sort.direction === 'desc' && proc.filter === '' &&
            proc.cursor.row === 0 && proc.cursor.row_id === '1000:1500' &&
            proc.row_count === 60, 'restore null processes defaults')
      const ps = findPaneScroll(r.view.layout.root, pv.id)

      check(ps && ps.y === 46, 'restore pane scroll clamp to row_count - content/table rows: ' + JSON.stringify(ps))
    }
    finally {
      await s.close()
    }
  }

  // Missing proc root restore -> structured error state, config preserved.
  {
    const missingRoot = Path.join(work, 'missing-proc-root')
    const s = new StdioSession(stdioArgs(wd, missingRoot, [ '--restore-file', restorePath ]),
                               'restore-unavailable')

    try {
      await helloEdit(s)
      const r = await s.request('view')
      const { proc } = payloadOfResponse(r)

      check(proc.available === true && proc.summary.state === 'error' &&
            typeof proc.summary.error === 'string' && proc.summary.error.length > 0 &&
            proc.row_count === 0 && proc.rows.length === 0 &&
            proc.filter === 'proc-1' && proc.sort.key === 'pid', 'restore unavailable proc root error state')
    }
    finally {
      await s.close()
    }
  }

  // Live restore starts sampler immediately (live mode, no manual tick) and
  // resamples fresh rows; closing the view stops the sampler.
  {
    const s = new StdioSession(stdioArgs(wd, root, [ '--role', 'command', '--restore-file', restorePath ]),
                               'restore-live')

    try {
      const hello = await s.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                               role: 'command', capabilities: [ 'processes' ] })

      check(hello.ok === true, 'live restore hello')
      let proc = null

      for (let i = 0; i < 100; i++) {
        const r = await s.request('view')
        const payload = payloadOfResponse(r).proc

        proc = payload
        if (payload.summary.state === 'ok' && payload.rows.length > 0)
          break
        await sleep(25)
      }
      check(proc && proc.summary.state === 'ok' && proc.summary.sample >= 0 &&
            proc.row_count === 60 && proc.rows.length > 0, 'live restore resample: ' + JSON.stringify(proc && proc.summary))
      check(proc.filter === 'proc-1' && proc.sort.key === 'pid' &&
            proc.cursor.row_id === '1010:1510', 'live restore config/cursor')
      const st = await s.request('lifecycle', { action: 'status' })

      check(st.processes.running === true && st.processes.samples >= 1,
            'live restore sampler running: ' + JSON.stringify(st.processes))
      const close = await s.request('processes', { action: 'close' })

      check(close.ok === true, 'live restore close')
      const st2 = await s.request('lifecycle', { action: 'status' })

      check(st2.processes.running === false, 'live restore close stops sampler')
    }
    finally {
      await s.close()
    }
  }
}

async function testPauseToggle(work) {
  const manualRoot = copyFixture('basic', work)
  const s = new StdioSession(stdioArgs(work, manualRoot), 'pause-manual')

  try {
    await helloEdit(s)
    let r = await s.request('top')
    let { proc } = payloadOfResponse(r)

    check(proc.paused === false, 'pause should default false')
    const seq0 = r.seq
    const rev0 = proc.revision
    const sample0 = proc.summary.sample
    const at0 = proc.summary.sampled_at

    r = await s.request('processes', { action: 'toggle-pause' })
    check(r.ok === true && r.action === 'toggle-pause' && r.changed === true &&
          r.paused === true && r.seq === seq0 + 1 && r.revision === rev0 + 1,
          'manual toggle-pause on mismatch: ' + JSON.stringify(r).slice(0, 220))
    proc = payloadOfResponse(r).proc
    check(proc.paused === true && proc.row_count === 3, 'paused payload mismatch')
    const seqP = r.seq

    r = await s.request('processes', { action: 'toggle-pause', paused: true })
    check(r.ok === true && r.changed === false && r.no_mutation === true &&
          r.paused === true && r.seq === seqP, 'same paused should no-op')
    r = await s.request('processes', { action: 'toggle-pause', toggle: false })
    check(r.ok === true && r.changed === false && r.no_mutation === true &&
          r.paused === true && r.seq === seqP, 'toggle:false pause should no-op')
    r = await s.request('processes', { action: 'toggle-pause', paused: 'yes' })
    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true &&
          r.seq === seqP, 'invalid paused type should reject no-op')

    r = await s.request('processes', { action: 'tick' })
    check(r.ok === true && r.action === 'tick' && r.changed === false &&
          r.no_mutation === true && r.paused === true && r.sample === sample0 &&
          r.sampled_at === at0 && r.seq === seqP, 'paused tick should freeze: ' + JSON.stringify(r))
    r = await s.request('processes', { action: 'refresh' })
    check(r.ok === true && r.action === 'refresh' && r.paused === true &&
          r.sample === sample0 + 1 && r.sampled_at === at0 && r.seq === seqP,
          'paused explicit refresh mismatch: ' + JSON.stringify(r))
    check(payloadOfResponse(r).proc.paused === true, 'refresh while paused lost paused flag')

    r = await s.request('processes', { action: 'toggle-pause', paused: false })
    check(r.ok === true && r.changed === true && r.paused === false &&
          r.seq === seqP + 1, 'toggle-pause resume mismatch')
    r = await s.request('processes', { action: 'tick' })
    check(r.ok === true && r.paused === false && r.sample === sample0 + 2 &&
          r.sampled_at === at0 + 1000, 'resumed tick mismatch')
    await s.request('quit')
  }
  finally {
    await s.close()
  }

  const liveRoot = copyFixture('basic', Path.join(work, 'live'))
  const live = new StdioSession([
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--proc-root', liveRoot, '--proc-tick-ms', '60', '--role', 'command',
  ], 'pause-live')

  try {
    await helloEdit(live, 'command')
    let r = await live.request('top')
    const viewId = r.view_id

    check(r.ok === true, 'live pause top open')
    for (let i = 0; i < 100; i++) {
      const v = await live.request('view')
      const sv = v.view.views.find(x => x.id === viewId)

      if (sv && sv.processes && sv.processes.summary.sample >= 0 &&
          sv.processes.summary.state === 'ok')
        break
      await sleep(20)
    }
    r = await live.request('processes', { action: 'toggle-pause' })
    check(r.ok === true && r.changed === true && r.paused === true,
          'live toggle-pause on mismatch: ' + JSON.stringify(r))
    let st = await live.request('lifecycle', { action: 'status' })

    check(st.processes.paused === true && st.processes.running === true,
          'live lifecycle paused mismatch: ' + JSON.stringify(st.processes))
    await sleep(100)
    let v = await live.request('view')
    let proc = v.view.views.find(x => x.id === viewId).processes
    const frozenSample = proc.summary.sample
    const frozenAt = proc.summary.sampled_at

    check(proc.paused === true, 'live paused payload flag missing')
    await sleep(260)
    v = await live.request('view')
    proc = v.view.views.find(x => x.id === viewId).processes
    check(proc.paused === true && proc.summary.sample === frozenSample &&
          proc.summary.sampled_at === frozenAt,
          'live paused view kept sampling: sample ' + proc.summary.sample + ' vs ' + frozenSample)
    r = await live.request('processes', { action: 'refresh' })
    check(r.ok === true && r.paused === true && r.scheduled === true,
          'live refresh while paused mismatch: ' + JSON.stringify(r))
    let refreshed = false

    for (let i = 0; i < 60; i++) {
      v = await live.request('view')
      proc = v.view.views.find(x => x.id === viewId).processes
      if (proc.summary.sample > frozenSample) { refreshed = true; break }
      await sleep(20)
    }
    check(refreshed && proc.paused === true, 'live paused refresh did not apply one shot')
    const refreshedSample = proc.summary.sample

    r = await live.request('processes', { action: 'toggle-pause', paused: false })
    check(r.ok === true && r.changed === true && r.paused === false,
          'live resume mismatch: ' + JSON.stringify(r))
    let resumed = false

    for (let i = 0; i < 100; i++) {
      v = await live.request('view')
      proc = v.view.views.find(x => x.id === viewId).processes
      if (proc.summary.sample > refreshedSample) { resumed = true; break }
      await sleep(20)
    }
    check(resumed && proc.paused === false, 'live resumed sampler did not sample')
    st = await live.request('lifecycle', { action: 'status' })
    check(st.processes.paused === false && st.processes.running === true,
          'live lifecycle resume mismatch')
    await live.request('quit')
  }
  finally {
    await live.close()
  }
}

async function testLiveLifecycle(work) {
  const s = new StdioSession([
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--proc-root', Path.join(fixturesDir, 'basic'), '--proc-tick-ms', '100',
    '--role', 'command',
  ], 'live-lifecycle')

  try {
    await s.request('hello', { protocol: 'trich-context', protocol_version: 1, role: 'command',
                               capabilities: [ 'processes' ] })
    let r = await s.request('lifecycle', { action: 'status' })

    check(r.ok === true && r.processes.running === false, 'live sampler must not start before top')
    const sub = await s.request('subscribe', {})

    check(sub.ok === true && sub.subscriber, 'live subscribe')
    await s.waitEvent(ev => ev.event === 'update', 'live initial update')
    r = await s.request('top')

    check(r.ok === true && r.created === true, 'live top open')
    if (r.processes.summary.state === 'pending')
      check(r.processes.summary.sample === -1 && r.processes.rows.length === 0,
            'live pending first frame empty')
    // Wait for off-loop first sample event.
    await s.waitEvent(ev => ev.event === 'processes-update' && ev.view_id === r.view_id &&
                            ev.processes.summary && ev.processes.summary.state === 'ok',
                      'live processes-update ok')
    r = await s.request('view')
    let proc = r.view.views.find(v => v.kind === 'processes').processes

    check(proc.summary.state === 'ok' && proc.summary.sample >= 0 && proc.rows.length === 3,
          'live sample applied')
    let st = await s.request('lifecycle', { action: 'status' })

    check(st.processes.running === true && st.processes.samples >= 1,
          'live sampler running after top: ' + JSON.stringify(st.processes))
    const seqBefore = (await s.request('view')).seq

    r = await s.request('processes', { action: 'tick' })
    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true &&
          r.seq === seqBefore, 'tick must be rejected without --proc-manual-tick')
    r = await s.request('processes', { action: 'close' })

    check(r.ok === true, 'live processes close')
    st = await s.request('lifecycle', { action: 'status' })
    check(st.processes.running === false, 'live sampler stopped after close')
    await sleep(250)
    st = await s.request('lifecycle', { action: 'status' })
    check(st.processes.running === false, 'live sampler stayed stopped')
    await s.request('quit')
  }
  finally {
    const exit = await s.close()

    check(exit.code === 0, 'live quit exit')
  }
}

async function testCmdlineToggle(work) {
  const root = copyFixture('basic', work)
  // Long/truncated + secret patterns drive bounded/redacted cmdline tests.
  Fs.writeFileSync(Path.join(root, '1001', 'cmdline'),
    'proc-1001\u0000--token=SENTINEL_TOKEN_VALUE\u0000--password\u0000' +
    'SENTINEL_PASSWORD_VALUE\u0000https://user:SENTINEL_URL_PASS@example.test/path\u0000' +
    'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcDEF1234567890\u0000' +
    'x'.repeat(300))
  Fs.writeFileSync(Path.join(root, '1002', 'cmdline'),
    'proc-1002\u0000--flag\u0000value\u0000abcdef1234567890abcdef1234567890\u0000')
  Fs.rmSync(Path.join(root, '1', 'cmdline'))
  const s = new StdioSession(stdioArgs(work, root), 'cmdline-toggle')

  try {
    await helloEdit(s)
    let r = await s.request('top')
    let { sv, proc } = payloadOfResponse(r)
    const map = rowMap(proc)

    check(proc.command_mode === 'full', 'initial command_mode full')
    check(map[ '1:100' ].cmdline === '', 'missing cmdline falls back empty')
    check(map[ '1001:500' ].cmdline_truncated === true &&
          map[ '1001:500' ].cmdline.length <= 256 &&
          map[ '1001:500' ].cmdline.startsWith('proc-1001 --token=[redacted] --password [redacted]'),
          'long/redacted cmdline mismatch: ' + map[ '1001:500' ].cmdline)
    check(map[ '1002:600' ].cmdline === 'proc-1002 --flag value [redacted]' &&
          map[ '1002:600' ].cmdline_truncated === false,
          'redaction/fixture cmdline mismatch: ' + map[ '1002:600' ].cmdline)
    const text = jsonNoSecrets(r, 'cmdline top response')

    for (const leak of [ 'SENTINEL_TOKEN_VALUE', 'SENTINEL_PASSWORD_VALUE',
                         'SENTINEL_URL_PASS', 'eyJhbGci', 'abcdef1234567890' ])
      check(!text.includes(leak), 'cmdline response leaked raw value ' + leak)
    let svCell = sv.rows.find(x => x.id === '1002:600').cells[ 11 ].text

    check(svCell === 'proc-1002 --flag value [redacted]', 'full command cell mismatch: ' + svCell)
    const rev0 = proc.revision
    const seq0 = r.seq
    r = await s.request('processes', { action: 'toggle-command' })
    check(r.ok === true && r.changed === true && r.command_mode === 'comm' &&
          r.seq === seq0 + 1, 'toggle-command to comm mismatch: ' + JSON.stringify(r).slice(0, 200))
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.revision === rev0 + 1 && proc.command_mode === 'comm', 'toggle revision/mode')
    svCell = sv.rows.find(x => x.id === '1002:600').cells[ 11 ].text
    check(svCell === 'worker', 'comm mode should show short comm: ' + svCell)
    // State survives sample/config/cursor/scroll operations.
    for (const [op, req] of [
      [ 'refresh', { action: 'refresh' } ],
      [ 'tick', { action: 'tick' } ],
      [ 'sort', { action: 'sort', key: 'pid', direction: 'asc' } ],
      [ 'filter', { action: 'filter', value: 'proc' } ],
      [ 'clear', { action: 'clear-filter' } ],
      [ 'move', { action: 'move', delta: 1 } ],
      [ 'scroll', { action: 'scroll', y: 0 } ],
    ]) {
      r = await s.request('processes', req)
      check(r.ok === true, 'cmdline mode preservation ' + op + ' failed')
      if (payloadOfResponse(r).proc.command_mode !== 'comm')
        fail('command_mode lost after ' + op)
    }
    r = await s.request('processes', { action: 'toggle-command', mode: 'comm' })
    check(r.ok === true && r.changed === false && r.no_mutation === true,
          'same-mode toggle no-op')
    r = await s.request('processes', { action: 'toggle-command', mode: 'bogus' })
    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true,
          'invalid toggle mode rejected')
    r = await s.request('processes', { action: 'toggle-command', mode: 'full' })
    check(r.ok === true && r.changed === true && r.command_mode === 'full',
          'explicit full mode toggle')
    const state = await s.request('state')
    check(!(state.state || '').includes('SENTINEL') &&
          !(state.frame || '').includes('proc-1002') &&
          !JSON.stringify(state).includes('SENTINEL'),
          'canonical state leaked cmdline/process data')
    // Restore is config-only; restored views resume default full mode.
    const restorePath = Path.join(work, 'restore.json')
    const s2 = new StdioSession(stdioArgs(work, root,
      [ '--role', 'command', '--restore-file', restorePath ]), 'cmdline-restore')

    try {
      await s2.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                  role: 'command', capabilities: [ 'processes' ] })
      await s2.request('top')
      await s2.request('processes', { action: 'toggle-command', mode: 'comm' })
      const save = await s2.request('restore-save')

      check(save.ok === true, 'cmdline restore-save failed')
      const savedText = Fs.readFileSync(restorePath, 'utf8')

      for (const leak of [ 'SENTINEL', 'SENTINEL_TOKEN', 'SENTINEL_URL',
                           'proc-1001', '--token', '[redacted]', 'cmdline', 'command_mode' ])
        check(!savedText.includes(leak), 'cmdline restore leaked ' + leak)
    }
    finally {
      await s2.close()
    }
    const s3 = new StdioSession(stdioArgs(work, root,
      [ '--role', 'command', '--restore-file', restorePath ]), 'cmdline-restore-load')

    try {
      await s3.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                  role: 'command', capabilities: [ 'processes' ] })
      const v = await s3.request('view')
      const rp = v.view.views.find(x => x.kind === 'processes').processes

      check(rp.command_mode === 'full', 'restored command_mode should default full')
      check(rp.rows.every(x => x.cmdline_truncated === false ||
            x.cmdline.length <= 256), 'restored bounded cmdline')
    }
    finally {
      await s3.close()
    }
    check(!s.stderr.includes('SENTINEL'), 'cmdline stderr leaked sentinel')
  }
  finally {
    await s.close()
  }
}


async function testFollowupToggles(work) {
  const root = copyFixture('basic', work)
  const restorePath = Path.join(work, 'restore.json')
  const s = new StdioSession(stdioArgs(work, root,
    [ '--role', 'command', '--restore-file', restorePath ]), 'followup-toggles')

  try {
    await s.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                role: 'command', capabilities: [ 'processes' ] })
    let r = await s.request('top')
    let { sv, proc } = payloadOfResponse(r)

    check(proc.show_per_cpu === true && proc.show_mem_lines === true,
          'initial visibility flags mismatch')
    check(proc.command_mode === 'full', 'initial command mode full')
    const rows0 = JSON.stringify(proc.rows)
    const cols0 = JSON.stringify(proc.columns)
    // Default procps header: 7 summary rows (title, Tasks, 2 per-CPU, Mem,
    // Swap, state) + column header; hidden toggles shrink the summary block.
    const headerRowsFor = (p) => {
      const cpu = p.show_per_cpu === false
        ? 1 : Math.max(1, (p.summary.cpu.per_cpu || []).length)
      return 3 + cpu + (p.show_mem_lines === false ? 0 : 2) + 1
    }
    check(headerRowsFor(proc) === 8, 'default header rows should be 8')
    const seq0 = r.seq
    const rev0 = proc.revision

    // `1`: hide per-CPU %Cpu lines (aggregate fallback keeps process %CPU).
    r = await s.request('processes', { action: 'toggle-cpu-lines' })
    check(r.ok === true && r.changed === true && r.show_per_cpu === false &&
          r.seq === seq0 + 1, 'toggle-cpu-lines hide mismatch: ' +
          JSON.stringify(r).slice(0, 200))
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.show_per_cpu === false && proc.show_mem_lines === true &&
          proc.revision === rev0 + 1 && headerRowsFor(proc) === 7,
          '1-hidden visibility/header mismatch')
    check(JSON.stringify(proc.rows) === rows0 && JSON.stringify(proc.columns) === cols0,
          '1 toggle should not alter rows/columns')
    check(proc.columns.some(c => c.key === 'cpu_pct'), 'process %CPU column missing')
    r = await s.request('processes', { action: 'toggle-cpu-lines' })
    check(r.ok === true && r.changed === true && r.show_per_cpu === true,
          '1 restore mismatch')
    ;({ sv, proc } = payloadOfResponse(r))
    check(headerRowsFor(proc) === 8, '1 restored header rows should be 8')

    // `m`: toggle both MiB Mem and MiB Swap lines together.
    r = await s.request('processes', { action: 'toggle-mem-lines' })
    check(r.ok === true && r.changed === true && r.show_mem_lines === false,
          'toggle-mem-lines hide mismatch')
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.show_mem_lines === false && proc.show_per_cpu === true &&
          headerRowsFor(proc) === 6, 'm-hidden visibility/header mismatch')
    r = await s.request('processes', { action: 'toggle-mem-lines' })
    check(r.ok === true && r.changed === true && r.show_mem_lines === true,
          'm restore mismatch')
    ;({ sv, proc } = payloadOfResponse(r))
    check(headerRowsFor(proc) === 8, 'm restored header rows should be 8')

    // Both hidden simultaneously then state preservation across ops.
    await s.request('processes', { action: 'toggle-cpu-lines', visible: false })
    r = await s.request('processes', { action: 'toggle-mem-lines', visible: false })
    check(r.ok === true && r.changed === true, 'explicit hide both')
    ;({ sv, proc } = payloadOfResponse(r))
    check(proc.show_per_cpu === false && proc.show_mem_lines === false &&
          headerRowsFor(proc) === 5, 'both-hidden header should be 5')
    for (const [ op, req ] of [
      [ 'refresh', { action: 'refresh' } ],
      [ 'tick', { action: 'tick' } ],
      [ 'sort', { action: 'sort', key: 'mem_pct', direction: 'desc' } ],
      [ 'filter', { action: 'filter', value: 'proc' } ],
      [ 'clear', { action: 'clear-filter' } ],
      [ 'move', { action: 'move', delta: 1 } ],
      [ 'scroll', { action: 'scroll', y: 0 } ],
    ]) {
      r = await s.request('processes', req)
      check(r.ok === true, 'visibility preservation ' + op + ' failed')
      const pp = payloadOfResponse(r).proc
      check(pp.show_per_cpu === false && pp.show_mem_lines === false,
            'visibility flags lost after ' + op)
    }
    // Explicit same value no-op, toggle:false no-op, invalid visible rejected.
    r = await s.request('processes', { action: 'toggle-cpu-lines', visible: false })
    check(r.ok === true && r.changed === false && r.no_mutation === true &&
          r.show_per_cpu === false, 'explicit same visibility should no-op')
    const seqNoop = r.seq
    r = await s.request('processes', { action: 'toggle-mem-lines', toggle: false })
    check(r.ok === true && r.changed === false && r.no_mutation === true &&
          r.seq === seqNoop, 'toggle:false should no-op')
    r = await s.request('processes', { action: 'toggle-mem-lines', visible: 'no' })
    check(r.ok === false && r.code === 'invalid_request' &&
          r.no_mutation === true && r.seq === seqNoop,
          'invalid visible should reject no-op')
    r = await s.request('processes', { action: 'toggle-cpu-lines', visible: true })
    check(r.ok === true && r.changed === true && r.show_per_cpu === true,
          'explicit visible true cpu')
    r = await s.request('processes', { action: 'toggle-mem-lines', visible: true })
    check(r.ok === true && r.changed === true && r.show_mem_lines === true,
          'explicit visible true mem')

    // Safe restore: visibility config is not persisted; restored defaults true.
    await s.request('processes', { action: 'toggle-cpu-lines', visible: false })
    await s.request('processes', { action: 'toggle-mem-lines', visible: false })
    const save = await s.request('restore-save')

    check(save.ok === true, 'followup restore-save failed')
    const saved = Fs.readFileSync(restorePath, 'utf8')
    for (const leak of [ 'show_per_cpu', 'show_mem_lines', 'proc one', '1001:500' ])
      check(!saved.includes(leak), 'followup restore leaked ' + leak)
    const s2 = new StdioSession(stdioArgs(work, root,
      [ '--role', 'command', '--restore-file', restorePath ]), 'followup-restore')

    try {
      await s2.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                  role: 'command', capabilities: [ 'processes' ] })
      const v = await s2.request('view')
      const rp = v.view.views.find(x => x.kind === 'processes').processes

      check(rp.show_per_cpu === true && rp.show_mem_lines === true,
            'restored visibility flags should default true/true')
    }
    finally {
      await s2.close()
    }
  }
  finally {
    await s.close()
  }
}

async function testAttributionOverlay(work) {
  const attrRoot = copyAttributionFixture(work, 'attrib-meta')
  const procRoot = Path.join(fixturesDir, 'attribution')
  const s = new StdioSession(stdioArgs(work, procRoot, [ '--attrib-root', attrRoot ]), 'attribution')

  try {
    await helloEdit(s)
    let r = await s.request('top')

    check(r.ok === true && r.created === true, 'attribution top failed')
    const { sv, proc } = payloadOfResponse(r)

    check(proc.columns.length === 16 &&
          proc.columns.map(c => c.key).join(',') ===
          'pid,user,pr,ni,virt_bytes,rss_bytes,shr_bytes,state,cpu_pct,mem_pct,time,comm,profile,context,kind,ref',
          'attribution columns mismatch')
    check(proc.row_count === 9 && proc.filtered_count === 9, 'attribution row count')
    checkProcessInvariants(sv, proc, sv.viewport.rows)
    const map = rowMap(proc)
    const cname = 'trich-opencode-monitor-ctx-monitor-buf-1-aaaa1111'
    const want = {
      '1:100': { kind: 'other' },
      '2001:2501': { kind: 'service', profile: 'Monitor', context: 'ctx-monitor' },
      '2002:2502': { kind: 'host', profile: 'Monitor', context: 'ctx-monitor' },
      '2003:2503': { kind: 'container', profile: 'Monitor', context: 'ctx-monitor',
                     container: cname, session: 'buf-1' },
      '2004:2504': { kind: 'agent', profile: 'Monitor', context: 'ctx-monitor',
                     container: cname, session: 'buf-1' },
      '2005:2505': { kind: 'other' },
      '2006:2506': { kind: 'service', profile: 'Work', context: 'ctx-work' },
      '2007:2507': { kind: 'other' },
      '2008:2508': { kind: 'host' },
    }
    for (const [ id, exp ] of Object.entries(want)) {
      const row = map[ id ]

      check(row, 'missing attribution row ' + id)
      check(row.trich.kind === exp.kind, 'row ' + id + ' kind=' + row.trich.kind + ' want ' + exp.kind)
      for (const key of [ 'profile', 'context', 'container', 'session' ]) {
        if (exp[ key ] === undefined)
          check(!Object.hasOwn(row.trich, key), 'row ' + id + ' unexpected trich.' + key)
        else
          check(row.trich[ key ] === exp[ key ], 'row ' + id + ' trich.' + key + '=' + row.trich[ key ])
      }
      const cells = sv.rows.find(x => x.id === id).cells

      check(cells[ 12 ].text === (row.trich.profile || '') &&
            cells[ 13 ].text === (row.trich.context || '') &&
            cells[ 14 ].text === row.trich.kind &&
            cells[ 15 ].text === (row.trich.session || row.trich.container || ''),
            'row ' + id + ' attribution cells mismatch')
    }
    const attrs = proc.summary.attribution

    check(attrs.kinds.service === 2 && attrs.kinds.host === 2 && attrs.kinds.container === 1 &&
          attrs.kinds.agent === 1 && attrs.kinds.other === 3 && attrs.kinds.total === 9,
          'attribution kinds summary: ' + JSON.stringify(attrs.kinds))
    check(attrs.profiles.length === 2 && attrs.profiles[ 0 ].profile === 'Monitor' &&
          attrs.profiles[ 0 ].context === 'ctx-monitor' &&
          attrs.profiles[ 0 ].total === 4 && attrs.profiles[ 0 ].service === 1 &&
          attrs.profiles[ 0 ].host === 1 && attrs.profiles[ 0 ].container === 1 &&
          attrs.profiles[ 0 ].agent === 1 &&
          attrs.profiles[ 1 ].profile === 'Work' && attrs.profiles[ 1 ].context === 'ctx-work' &&
          attrs.profiles[ 1 ].total === 1 && attrs.profiles[ 1 ].service === 1,
          'attribution profiles summary: ' + JSON.stringify(attrs.profiles))
    check(attrs.metadata.available === true && attrs.metadata.roots === 1 &&
          attrs.metadata.runtimes === 2 && attrs.metadata.services === 2 &&
          attrs.metadata.hosts === 1 && attrs.metadata.containers === 1 &&
          attrs.metadata.unsafe_skipped === 0, 'attribution metadata summary: ' +
          JSON.stringify(attrs.metadata))
    const text = JSON.stringify(r)

    for (const leak of [ 'ATTRIB_TOKEN_SENTINEL', 'ATTRIB_HOSTTOKEN_SENTINEL',
                         'ATTRIB_PASSWORD_SENTINEL', 'ATTRIB_PATH_SENTINEL',
                         'ATTRIB_LOG_SENTINEL', '/home/person', SENTINEL, 'ENV-DECOY',
                         'cmdline-decoy', attrRoot ])
      check(!text.includes(leak), 'attribution top response leaked ' + leak)

    // Filters/sort cover additive attribution fields.
    const filterRows = async (value) => {
      const fr = await s.request('processes', { action: 'filter', value })

      check(fr.ok === true, 'attribution filter failed: ' + value)
      return payloadOfResponse(fr).proc
    }
    let fp = await filterRows('Monitor')

    check(fp.row_count === 4 && fp.rows.every(x => x.trich.profile === 'Monitor') &&
          fp.summary.attribution.kinds.total === 9, 'profile filter Monitor')
    fp = await filterRows('service')

    check(fp.row_count === 2 && fp.rows.every(x => x.trich.kind === 'service'), 'kind filter service')
    fp = await filterRows('buf-1')

    check(fp.row_count === 2 && fp.rows.every(x => x.trich.session === 'buf-1'), 'session ref filter')
    fp = await filterRows('ctx-work')

    check(fp.row_count === 1 && fp.rows[ 0 ].pid === 2006, 'context filter')
    fp = await filterRows('container')

    check(fp.row_count === 1 && fp.rows[ 0 ].pid === 2003, 'kind filter container')
    r = await s.request('processes', { action: 'clear-filter' })
    check(r.ok === true, 'attribution clear-filter')
    r = await s.request('processes', { action: 'sort', key: 'kind', direction: 'asc' })
    check(r.ok === true && r.sort.key === 'kind', 'attribution sort kind')
    fp = payloadOfResponse(r).proc
    check(fp.rows.map(x => x.trich.kind).join(',') ===
          'agent,container,host,host,other,other,other,service,service', 'sort kind order')
    r = await s.request('processes', { action: 'sort', key: 'profile', direction: 'asc' })
    check(r.ok === true && r.sort.key === 'profile', 'attribution sort profile')
    const revBeforeTick = payloadOfResponse(r).proc.revision

    r = await s.request('processes', { action: 'tick' })
    check(r.ok === true, 'attribution tick')
    // Metadata change is reflected on a later scan without errors.
    Fs.writeFileSync(Path.join(attrRoot, 'work', 'profile-config.json'),
      JSON.stringify({ schema: 'trich-init/v1', profile: 'Ops', options: {}, commands: [],
                       bindings: [], places: [], roots: [], warnings: [] }) + '\n')
    r = await s.request('processes', { action: 'tick' })
    fp = payloadOfResponse(r).proc
    check(rowMap(fp)[ '2006:2506' ].trich.profile === 'Ops', 'attribution metadata refresh')
    check(fp.revision > revBeforeTick, 'attribution change advances revision')

    // Restore file remains config-only (no attribution rows/profiles/tokens).
    const restorePath = Path.join(work, 'restore.json')
    const s2 = new StdioSession(stdioArgs(work, procRoot,
      [ '--attrib-root', attrRoot, '--role', 'command', '--restore-file', restorePath ]), 'attribution-restore')

    try {
      await s2.request('hello', { protocol: 'trich-context', protocol_version: 1,
                                  role: 'command', capabilities: [ 'processes' ] })
      let rr = await s2.request('top')

      check(rr.ok === true, 'attribution restore top')
      rr = await s2.request('processes', { action: 'sort', key: 'kind', direction: 'asc' })
      rr = await s2.request('processes', { action: 'filter', value: 'Monitor' })
      const save = await s2.request('restore-save')

      check(save.ok === true, 'attribution restore-save')
      const savedText = Fs.readFileSync(restorePath, 'utf8')
      const saved = JSON.parse(savedText)
      const pv = saved.views.find(v => v.kind === 'processes')

      check(pv && pv.processes.sort.key === 'kind' && pv.processes.filter === 'Monitor',
            'attribution restore config')
      for (const key of Object.keys(pv.processes))
        check([ 'sort', 'filter', 'cursor', 'selected_id' ].includes(key),
              'attribution restore extra key ' + key)
      for (const leak of [ '"attribution"', '"trich"', 'ATTRIB_', SENTINEL, '/home/person',
                           cname, 'buf-1' ])
        check(!savedText.includes(leak), 'attribution restore leaked ' + leak)
      const state = await s2.request('state')

      const canonical = (state.state || '') + '\n' + (state.frame || '')

      check(!canonical.includes(cname) && !canonical.includes('2001:2501') &&
            !canonical.includes('ATTRIB_') && !canonical.includes('buf-1'),
            'attribution canonical state leaked')
    }
    finally {
      await s2.close()
    }
  }
  finally {
    await s.close()
  }

  // Missing metadata root and unsafe/symlinked metadata tolerate silently and
  // keep the stable other fallback without leaking paths or tokens.
  const missingRoot = Path.join(work, 'missing-attrib-root')

  {
    const ps = new StdioSession(stdioArgs(work, procRoot,
      [ '--attrib-root', missingRoot ]), 'attribution-missing')

    try {
      await helloEdit(ps)
      const rr = await ps.request('top')
      const p = rr.processes

      check(p.summary.state === 'ok' && p.summary.attribution.metadata.available === true &&
            p.summary.attribution.metadata.missing_skipped === 1 &&
            p.rows.every(x => x.trich.kind === 'other' || x.pid === 2008),
            'missing attribution metadata fallback')
      jsonNoSecrets(rr, 'missing attribution response')
    }
    finally {
      await ps.close()
    }
  }
  {
    const unsafeRoot = copyAttributionFixture(work, 'attrib-unsafe')

    Fs.chmodSync(unsafeRoot, 0o777)
    const ps = new StdioSession(stdioArgs(work, procRoot,
      [ '--attrib-root', unsafeRoot ]), 'attribution-unsafe')

    try {
      await helloEdit(ps)
      const rr = await ps.request('top')
      const p = rr.processes

      check(p.summary.state === 'ok' &&
            p.summary.attribution.metadata.unsafe_skipped >= 1 &&
            p.rows.find(x => x.pid === 2001).trich.kind === 'other',
            'unsafe attribution root refused')
      jsonNoSecrets(rr, 'unsafe attribution response')
      check(!JSON.stringify(rr).includes(unsafeRoot), 'unsafe attribution response leaked path')
    }
    finally {
      await ps.close()
    }
  }
  {
    const root = copyAttributionFixture(work, 'attrib-symlink')
    const ext = copyAttributionFixture(work, 'attrib-external')

    Fs.rmSync(Path.join(root, 'work'), { recursive: true })
    Fs.symlinkSync(Path.join(ext, 'work'), Path.join(root, 'work'))
    Fs.rmSync(Path.join(root, 'monitor', 'opencode'), { recursive: true })
    Fs.symlinkSync(Path.join(ext, 'monitor', 'opencode'),
                   Path.join(root, 'monitor', 'opencode'))
    Fs.writeFileSync(Path.join(root, 'monitor', 'escape-target'), 'ATTRIB_TOKEN_SENTINEL\n', { mode: 0o600 })
    Fs.rmSync(Path.join(root, 'monitor', 'token'))
    Fs.symlinkSync(Path.join(root, 'monitor', 'escape-target'), Path.join(root, 'monitor', 'token'))
    Fs.chmodSync(Path.join(root, 'monitor', 'host.pid'), 0o644)
    const log = Path.join(work, 'attrib-strace.log')
    const reqs = [
      { v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'edit',
        capabilities: [ 'processes' ] },
      { v: 1, id: 't', op: 'top' },
      { v: 1, id: 'k', op: 'processes', action: 'tick' },
    ]
    const res = spawnSync('strace', [ '-f', '-y', '-e', 'trace=open,openat', '-o', log, binary,
                                      ...stdioArgs(work, procRoot, [ '--attrib-root', root ]) ], {
      input: reqs.map(x => JSON.stringify(x)).join('\n') + '\n',
      encoding: 'utf8', timeout: 10000,
    })

    if (res.error && res.error.code === 'ENOENT')
      fail('strace is required for attribution no-secret-read assertion')
    check(res.status === 0, 'attribution strace run failed: ' + (res.stderr || '').slice(0, 200))
    const rows = res.stdout.split('\n').filter(l => l.trim().startsWith('{')).map(l => JSON.parse(l))
    const top = rows.find(x => x.id === 't')

    check(top && top.ok === true, 'attribution strace top missing')
    const mp = rowMap(top.processes)

    check(mp[ '2001:2501' ].trich.kind === 'service' &&
          mp[ '2002:2502' ].trich.kind === 'other' &&
          mp[ '2003:2503' ].trich.kind === 'other' &&
          mp[ '2004:2504' ].trich.kind === 'other' &&
          mp[ '2006:2506' ].trich.kind === 'other',
          'symlink/loose metadata refusal mapping: ' +
          JSON.stringify([ mp[ '2002:2502' ].trich, mp[ '2003:2503' ].trich, mp[ '2006:2506' ].trich ]))
    const traceText = Fs.readFileSync(log, 'utf8')
    let sawMetadata = false

    for (const line of traceText.split('\n')) {
      if (!line.includes(root + '/'))
        continue
      if (/profile-config\.json|service\.argv|service\.pid|server\.json/.test(line))
        sawMetadata = true
      for (const forbidden of [ '/token', '/host-token', '/password', '/auth', 'service.log',
                                '/escape-target', '/environ', '/cmdline', '/restore' ])
        check(!line.includes(forbidden), 'attribution strace opened forbidden ' + forbidden +
              ': ' + line.slice(0, 240))
    }
    check(sawMetadata, 'attribution strace saw no whitelisted metadata opens')
    check(!traceText.includes('ATTRIB_TOKEN_SENTINEL') && !traceText.includes('ATTRIB_PATH_SENTINEL'),
          'attribution strace leaked sentinel')
  }
}

async function testAttributionStraceNoSecrets(work) {
  const root = copyAttributionFixture(work, 'attrib-secure-meta')
  const procRoot = Path.join(fixturesDir, 'attribution')
  const log = Path.join(work, 'attrib-secure.log')
  const reqs = [
    { v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'edit',
      capabilities: [ 'processes' ] },
    { v: 1, id: 't', op: 'top' },
    { v: 1, id: 'k', op: 'processes', action: 'tick' },
  ]
  const res = spawnSync('strace', [ '-f', '-y', '-e', 'trace=open,openat', '-o', log, binary,
                                    ...stdioArgs(work, procRoot, [ '--attrib-root', root ]) ], {
    input: reqs.map(x => JSON.stringify(x)).join('\n') + '\n',
    encoding: 'utf8', timeout: 10000,
  })

  if (res.error && res.error.code === 'ENOENT')
    fail('strace is required for attribution no-secret-read assertion')
  check(res.status === 0, 'attribution secure strace failed: ' + (res.stderr || '').slice(0, 200))
  const text = Fs.readFileSync(log, 'utf8')
  let metaOpens = 0

  for (const line of text.split('\n')) {
    if (!line.includes(root + '/'))
      continue
    if (/profile-config\.json|service\.argv|service\.pid|host\.pid|server\.json/.test(line))
      metaOpens++
    for (const forbidden of [ '/token', '/host-token', '/password', '/auth', 'service.log',
                              '/environ', '/cmdline', '/restore', '/escape-target' ])
      check(!line.includes(forbidden), 'attribution secure strace opened forbidden ' + forbidden +
            ': ' + line.slice(0, 240))
  }
  check(metaOpens >= 5, 'attribution secure strace missing expected whitelisted opens: ' + metaOpens)
  check(!text.includes('ATTRIB_TOKEN_SENTINEL') && !text.includes('ATTRIB_PASSWORD_SENTINEL') &&
        !text.includes('ATTRIB_PATH_SENTINEL'), 'attribution secure strace leaked sentinel')
}

async function testStraceNoEnviron(work) {
  const root = copyFixture('tricky', work)
  const log = Path.join(work, 'strace.log')
  const reqs = [
    { v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'edit',
      capabilities: [ 'processes' ] },
    { v: 1, id: 't', op: 'top' },
    { v: 1, id: 'k', op: 'processes', action: 'tick' },
  ]
  const res = spawnSync('strace', [ '-f', '-e', 'trace=open,openat', '-o', log, binary,
                                    ...stdioArgs(work, root) ], {
    input: reqs.map(x => JSON.stringify(x)).join('\n') + '\n',
    encoding: 'utf8', timeout: 10000,
  })

  if (res.error && res.error.code === 'ENOENT')
    fail('strace is required for no-environ-read assertion')
  check(res.status === 0, 'strace run failed: ' + (res.stderr || '').slice(0, 200))
  const traceText = Fs.readFileSync(log, 'utf8')

  let sawCmdline = false;
  for (const line of traceText.split('\n')) {
    check(!line.includes('/environ') && !line.includes('"environ"'),
          'sampler opened environ: ' + line.slice(0, 200))
    if (line.includes('/cmdline') || line.includes('"cmdline"'))
      sawCmdline = true
    if (line.includes(root + '/'))
      check(!line.includes('/fd/') && !line.includes('/mem'),
            'sampler read forbidden proc path: ' + line.slice(0, 200))
  }
  check(sawCmdline, 'sampler never opened bounded /cmdline path')
}

async function main() {
  const work = tempRoot('work')

  await testBasicManual(Path.join(work, 'basic-work'))
  await testTrickyManual(Path.join(work, 'tricky-work'))
  await testCmdlineToggle(Path.join(work, 'cmdline-work'))
  await testFollowupToggles(Path.join(work, 'followup-work'))
  await testTopPlacement(Path.join(work, 'place-work'))
  await testLargeWindows(Path.join(work, 'large-work'))
  await testReadOnlySTDIO(Path.join(work, 'ro-work'))
  await testSocketRoles(Path.join(work, 'socket-work'))
  await testOffModeAndRestore(Path.join(work, 'restore-work'))
  await testRestoreScrollLiveAndStale(Path.join(work, 'restore-scroll-work'))
  await testLiveLifecycle(Path.join(work, 'live-work'))
  await testPauseToggle(Path.join(work, 'pause-work'))
  await testAttributionOverlay(Path.join(work, 'attribution-work'))
  await testAttributionStraceNoSecrets(Path.join(work, 'attribution-strace-work'))
  await testStraceNoEnviron(Path.join(work, 'strace-work'))

  const traceText = traceRecords.map(r => JSON.stringify(r)).join('\n') + '\n'

  if (updateTrace) {
    Fs.writeFileSync(tracePath, traceText)
    console.log('processes-check: wrote trace ' + tracePath)
  }
  else {
    check(Fs.existsSync(tracePath), 'committed fixture trace missing: ' + tracePath)
    const committed = Fs.readFileSync(tracePath, 'utf8')

    check(traceText === committed,
          'fixture trace is not deterministic / differs from committed ' + tracePath +
          ' (run with --update-trace only when contract output intentionally changes)')
  }
  check(!traceText.includes(SENTINEL), 'trace leaked secret sentinel')
  console.log('processes-check: PASS deterministic trace, top placement, actions, read-only, ' +
              'tricky/vanishing parse, CPU deltas, large windows, role/redaction, restore, ' +
              'live lifecycle, attribution overlay/security, restore scroll/live/stale, no-environ strace')
}

main().catch(err => {
  console.error('processes-check: FAIL ' + (err && err.stack || err))
  Process.exit(1)
})
