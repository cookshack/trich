#!/usr/bin/env node

// Todo 064 reproducible top/monitor performance evidence.
//
// Measures (separate metrics, headless Weston, deterministic fixture procfs):
//   1. idle        monitor idle CPU/RSS at default top.intervalMs=1000 (host +
//                  context service with one live processes view, no input);
//   2. update      top update/frame cost for `c` command-mode toggles (service
//                  RTT + render/commit/frame callback from host latency JSONL);
//   3. editor_rtt  editor typing latency while a live top pane runs alongside
//                  in the same context (split vertical, editable focused);
//   4. load        default-interval sampling under 3 parallel nice-10 CPU/mem
//                  jobs, measured through the stdio service lifecycle status.
//
// Usage: node bench/top-bench.mjs [--runs N] [--json PATH] [--verbose]
//        [--keep-temp] [--host PATH] [--service PATH] [--proc-count N]
//
// Results are aggregate counts/timings only: no process rows, cmdlines,
// comm/PIDs, tokens, typed fixture text, absolute paths or secrets are written
// to the artifact. The harness records machine/date/loadavg/git provenance in
// meta following bench/README.md conventions.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const toolUrl = Url.fileURLToPath(import.meta.url)
const benchDir = Path.dirname(toolUrl)
const repoRoot = Path.dirname(benchDir)
const defaultHost = Path.join(repoRoot, 'host-wayland', 'trich-host')
const defaultService = Path.join(repoRoot, 'logic-go', 'trich-service')
const generator = Path.join(repoRoot, 'logic-go', 'fixtures', 'procfs', 'generate-large.mjs')
const schema = 'trich-top-bench/v1'
const idleWindowMs = 3200
const loadWindowMs = 3200
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const activeGroups = new Set()
let tempRoot = ''
let keepTemp = 0

function round(v, digits = 3) {
  if (typeof v != 'number' || !Number.isFinite(v))
    return null
  const s = 10 ** digits
  return Math.round(v * s) / s
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function rmTree(path) {
  try {
    Fs.rmSync(path, { recursive: true, force: true })
  }
  catch {
  }
}

function killGroup(child, sig = 'SIGKILL') {
  if (!child || !child.pid)
    return
  try {
    Process.kill(-child.pid, sig)
  }
  catch {
  }
  try {
    child.kill(sig)
  }
  catch {
  }
  activeGroups.delete(child.pid)
}

function waitExit(child, timeoutMs = 2000) {
  return new Promise(resolve => {
    if (!child || child.exitCode != null || child.signalCode != null) {
      resolve({ code: child ? child.exitCode : null, signal: child ? child.signalCode : null })
      return
    }
    let done = 0
    const timer = setTimeout(() => {
      if (done)
        return
      done = 1
      killGroup(child, 'SIGKILL')
      resolve({ code: null, signal: 'SIGKILL', timedOut: 1 })
    }, timeoutMs)
    child.once('exit', (code, signal) => {
      if (done)
        return
      done = 1
      clearTimeout(timer)
      activeGroups.delete(child.pid)
      resolve({ code, signal, timedOut: 0 })
    })
  })
}

function cleanup() {
  for (const pid of activeGroups) {
    try {
      Process.kill(-pid, 'SIGKILL')
    }
    catch {
    }
    try {
      Process.kill(pid, 'SIGKILL')
    }
    catch {
    }
  }
  activeGroups.clear()
  if (tempRoot && !keepTemp) {
    rmTree(tempRoot)
    tempRoot = ''
  }
}

Process.on('exit', cleanup)
for (const sig of ['SIGINT', 'SIGTERM']) {
  Process.on(sig, () => {
    cleanup()
    Process.exit(128)
  })
}

function sanitizeText(value) {
  if (typeof value != 'string')
    return ''
  return value
    .replace(/\/[^\s"']+/g, '<path>')
    .replace(/\b(token|secret|password|credential)\b/gi, '<redacted>')
    .slice(0, 200)
}

function usage() {
  return `usage: top-bench.mjs [options]

Options:
  --runs N        measured repetitions per scenario (default 2; fixture 120 procs)
  --json PATH     write JSON results (schema ${schema})
  --proc-count N  fixture process count (default 120)
  --host PATH     trich-host binary (default repo-relative host-wayland/trich-host)
  --service PATH  trich-service wrapper (default repo-relative logic-go/trich-service)
  --keep-temp     keep the temporary fixture/log directory
  --verbose       print progress diagnostics
  --help          this message`
}

function parseArgs(argv) {
  const opts = {
    runs: 2,
    json: null,
    procCount: 120,
    host: defaultHost,
    service: defaultService,
    keepTemp: 0,
    verbose: 0,
    help: 0
  }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a == '--help' || a == '-h') {
      opts.help = 1
      continue
    }
    if (a == '--runs') {
      opts.runs = Number(argv[++i])
      if (!Number.isInteger(opts.runs) || opts.runs < 1 || opts.runs > 10)
        throw new Error('--runs must be an integer 1..10')
      continue
    }
    if (a == '--json') {
      opts.json = argv[++i]
      if (!opts.json)
        throw new Error('--json needs a path')
      continue
    }
    if (a == '--proc-count') {
      opts.procCount = Number(argv[++i])
      if (!Number.isInteger(opts.procCount) || opts.procCount < 8 || opts.procCount > 1024)
        throw new Error('--proc-count must be an integer 8..1024')
      continue
    }
    if (a == '--host') {
      opts.host = Path.resolve(argv[++i] || '')
      continue
    }
    if (a == '--service') {
      opts.service = Path.resolve(argv[++i] || '')
      continue
    }
    if (a == '--keep-temp') {
      opts.keepTemp = 1
      continue
    }
    if (a == '--verbose') {
      opts.verbose = 1
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  return opts
}

function readProcTicks(pid) {
  try {
    const raw = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const close = raw.lastIndexOf(')')
    const rest = raw.slice(close + 2).trim().split(/\s+/)
    const u = Number(rest[11])
    const s = Number(rest[12])
    if (!Number.isFinite(u) || !Number.isFinite(s))
      return null
    return u + s
  }
  catch {
    return null
  }
}

function readProcRss(pid) {
  try {
    const raw = Fs.readFileSync('/proc/' + pid + '/status', 'utf8')
    const m = raw.match(/^VmRSS:\s+(\d+)\s+kB/m)
    const h = raw.match(/^VmHWM:\s+(\d+)\s+kB/m)
    return {
      rss: m ? Number(m[1]) * 1024 : null,
      hwm: h ? Number(h[1]) * 1024 : null
    }
  }
  catch {
    return { rss: null, hwm: null }
  }
}

function readCpuStat() {
  try {
    const line = Fs.readFileSync('/proc/stat', 'utf8').split('\n')[0].trim().split(/\s+/)
    if (line[0] != 'cpu' || line.length < 9)
      return null
    const nums = line.slice(1).map(Number)
    const idle = nums[3] + (nums[4] || 0)
    const total = nums.reduce((a, b) => a + b, 0)
    return { total, idle, busy: total - idle }
  }
  catch {
    return null
  }
}

function stats(values) {
  const xs = values.filter(v => typeof v == 'number' && Number.isFinite(v)).sort((a, b) => a - b)
  const n = xs.length
  if (n == 0)
    return { n: 0, min: null, p50: null, p95: null, max: null }
  const at = p => xs[Math.min(n - 1, Math.max(0, Math.ceil(p * n) - 1))]
  return {
    n,
    min: round(xs[0]),
    p50: round(at(0.5)),
    p95: round(at(0.95)),
    max: round(xs[n - 1])
  }
}

function readTail(path, maxBytes = 262144) {
  try {
    const fd = Fs.openSync(path, 'r')
    const st = Fs.fstatSync(fd)
    const size = Math.min(st.size, maxBytes)
    const buf = Buffer.alloc(size)
    Fs.readSync(fd, buf, 0, size, Math.max(0, st.size - size))
    Fs.closeSync(fd)
    return buf.toString('utf8')
  }
  catch {
    return ''
  }
}

async function waitFor(fn, timeoutMs, intervalMs = 20) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const v = fn()
    if (v)
      return v
    await sleep(intervalMs)
  }
  return null
}

function git(args) {
  return spawnSync('git', ['-C', repoRoot, ...args], { encoding: 'utf8' })
}

function cpuModel() {
  try {
    const lines = Fs.readFileSync('/proc/cpuinfo', 'utf8').split('\n')
    for (const l of lines) {
      if (l.startsWith('model name')) {
        const idx = l.indexOf(':')
        if (idx >= 0)
          return l.slice(idx + 1).trim()
      }
    }
  }
  catch {
  }
  return null
}

function makeFixture(opts) {
  const root = Path.join(tempRoot, 'fixture')
  const work = Path.join(root, 'work')
  const proc = Path.join(root, 'proc')
  const home = Path.join(root, 'home')
  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(proc, { recursive: true })
  Fs.mkdirSync(home, { recursive: true })
  const lines = []
  for (let i = 0; i < 60; i++)
    lines.push('func topBenchLine' + i + '() int { return ' + i + ' }')
  Fs.writeFileSync(Path.join(work, 'small.go'), lines.join('\n') + '\n')
  const gen = spawnSync(Process.execPath, [generator, proc, String(opts.procCount)], {
    cwd: repoRoot,
    encoding: 'utf8',
    timeout: 30000
  })
  if (gen.status != 0)
    throw new Error('procfs fixture generator failed: ' + sanitizeText(gen.stderr || ''))
  return { root, work, proc, home }
}

async function startWeston(runtime) {
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  const log = Path.join(runtime, 'weston.log')
  const child = spawn('setsid', [
    'weston',
    '--backend=headless-backend.so',
    '--socket=wayland-test',
    '--use-pixman',
    '--no-config',
    '--idle-time=0',
    '--width=1024',
    '--height=640',
    '--scale=1',
    '--log=' + log
  ], {
    env: { ...Process.env, XDG_RUNTIME_DIR: runtime },
    stdio: 'ignore'
  })
  activeGroups.add(child.pid)
  const sock = Path.join(runtime, 'wayland-test')
  const ready = await waitFor(() => Fs.existsSync(sock), 8000, 25)
  if (!ready) {
    killGroup(child, 'SIGTERM')
    throw new Error('weston socket did not appear')
  }
  return { child, runtime, log, sock }
}

async function startSocketService(dir, fixture, opts, label) {
  const runtime = Path.join(dir, 'runtime')
  const sock = Path.join(runtime, 'context.sock')
  const token = Path.join(runtime, 'token')
  const hostToken = Path.join(runtime, 'host-token')
  const out = Path.join(dir, 'service.out')
  const err = Path.join(dir, 'service.err')
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  const fdOut = Fs.openSync(out, 'w')
  const fdErr = Fs.openSync(err, 'w')
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--context-id', 'top-bench-' + label,
    '--role', 'command',
    '--subscribe-queue', '8',
    '--response-queue', '64',
    '--dir-watch-interval', '0',
    '--proc-root', fixture.proc
  ]
  const child = spawn(opts.service, args, {
    cwd: fixture.work,
    env: Process.env,
    stdio: ['ignore', fdOut, fdErr]
  })
  activeGroups.add(child.pid)
  const ready = await waitFor(() => Fs.existsSync(sock) && Fs.existsSync(token) &&
                          Fs.existsSync(hostToken), 8000, 20)
  Fs.closeSync(fdOut)
  Fs.closeSync(fdErr)
  if (!ready) {
    const tail = readTail(err, 4096)
    killGroup(child, 'SIGTERM')
    throw new Error('service socket/auth files did not appear: ' + sanitizeText(tail))
  }
  return { child, runtime, sock, token, hostToken, out, err }
}

async function startHost(dir, fixture, weston, service, setupLines, benchLines, opts, extra = {}) {
  const setup = Path.join(dir, 'setup.txt')
  const bench = Path.join(dir, 'bench.txt')
  const out = Path.join(dir, 'host.out')
  const err = Path.join(dir, 'host.err')
  const samples = Path.join(dir, 'latency.jsonl')
  Fs.writeFileSync(setup, setupLines.join('\n') + (setupLines.length ? '\n' : ''))
  const args = [
    '--socket', service.sock,
    '--token-file', service.token,
    '--host-token-file', service.hostToken,
    '--role', 'edit',
    '--width', '1024',
    '--height', '640',
    '--windowed-view',
    '--quiet-log',
    '--script', setup
  ]
  if (setupLines.length == 0)
    args.splice(args.indexOf('--script'), 2)
  if (benchLines && benchLines.length) {
    Fs.writeFileSync(bench, benchLines.join('\n') + '\n')
    args.push('--latency-samples', samples, '--latency-bench', bench)
  }
  if (extra.exitAfterReady)
    args.push('--exit-after-ready')
  const fdOut = Fs.openSync(out, 'w')
  const fdErr = Fs.openSync(err, 'w')
  const env = {
    ...Process.env,
    XDG_RUNTIME_DIR: weston.runtime,
    WAYLAND_DISPLAY: 'wayland-test',
    HOME: fixture.home,
    XDG_CONFIG_HOME: Path.join(fixture.home, '.config'),
    XCURSOR_SIZE: '',
    XCURSOR_THEME: '',
    DBUS_SESSION_BUS_ADDRESS: '',
    XDG_CURRENT_DESKTOP: ''
  }
  const child = spawn(opts.host, args, { cwd: fixture.work, env, stdio: ['ignore', fdOut, fdErr] })
  activeGroups.add(child.pid)
  Fs.closeSync(fdOut)
  Fs.closeSync(fdErr)
  return { child, out, err, samples, setup, bench }
}

function parseSamples(path) {
  const lines = Fs.readFileSync(path, 'utf8').split('\n').filter(l => l.trim())
  const inputs = []
  const frames = []
  let meta = null
  for (const line of lines) {
    let obj
    try {
      obj = JSON.parse(line)
    }
    catch {
      continue
    }
    if (obj.kind == 'input')
      inputs.push(obj)
    else if (obj.kind == 'frame')
      frames.push(obj)
    else if (obj.kind == 'latency_meta')
      meta = obj
  }
  return { inputs, frames, meta }
}

function sampleProcPair(pids, windowMs) {
  return new Promise(resolve => {
    const startTicks = pids.map(p => readProcTicks(p))
    const start = Date.now()
    const peaks = pids.map(() => ({ rss: 0, hwm: 0 }))
    const timer = setInterval(() => {
      for (let i = 0; i < pids.length; i++) {
        const r = readProcRss(pids[i])
        if (r.rss != null && r.rss > peaks[i].rss)
          peaks[i].rss = r.rss
        if (r.hwm != null && r.hwm > peaks[i].hwm)
          peaks[i].hwm = r.hwm
      }
    }, 100)
    const finish = () => {
      clearInterval(timer)
      const wall = Date.now() - start
      const endTicks = pids.map(p => readProcTicks(p))
      resolve(pids.map((pid, i) => {
        const d = startTicks[i] != null && endTicks[i] != null
          ? (endTicks[i] - startTicks[i]) * 10 : null
        const finalRss = readProcRss(pid)
        return {
          cpu_ms: d,
          cpu_pct: d == null || wall <= 0 ? null : round(d / wall * 100, 2),
          wall_ms: wall,
          rss_peak_bytes: peaks[i].hwm || peaks[i].rss || finalRss.rss,
          rss_last_bytes: finalRss.rss
        }
      }))
    }
    setTimeout(finish, windowMs)
  })
}

async function measureIdle(fixture, weston, opts, runDir) {
  const service = await startSocketService(runDir, fixture, opts, 'idle')
  const host = await startHost(runDir, fixture, weston, service,
    ['command run top'], null, opts)
  try {
    const ready = await waitFor(() => {
      const out = readTail(host.out)
      return out.includes('host_processes action=open') ||
        out.includes('active_kind=processes') ||
        out.includes('service_event event=processes-update') ? 1 : 0
    }, 10000, 30)
    if (!ready)
      throw new Error('idle host did not reach top surface: ' + sanitizeText(readTail(host.err, 2048)))
    await sleep(300)
    const beforeLogs = (readTail(host.out, 1048576).match(/service_event event=processes-update/g) || []).length
    const [svc, hst] = await sampleProcPair([service.child.pid, host.child.pid], idleWindowMs)
    const afterLogs = (readTail(host.out, 1048576).match(/service_event event=processes-update/g) || []).length
    return {
      interval_ms: 1000,
      wall_ms: svc.wall_ms,
      service: { cpu_ms: svc.cpu_ms, cpu_pct: svc.cpu_pct, rss_bytes: svc.rss_last_bytes,
                 rss_peak_bytes: svc.rss_peak_bytes },
      host: { cpu_ms: hst.cpu_ms, cpu_pct: hst.cpu_pct, rss_bytes: hst.rss_last_bytes,
              rss_peak_bytes: hst.rss_peak_bytes },
      update_logs: Math.max(0, afterLogs - beforeLogs),
      top_view_observed: ready ? 1 : 0
    }
  }
  finally {
    killGroup(host.child, 'SIGTERM')
    await waitExit(host.child, 1500)
    killGroup(service.child, 'SIGTERM')
    await waitExit(service.child, 1500)
  }
}

async function measureUpdate(fixture, weston, opts, runDir) {
  const service = await startSocketService(runDir, fixture, opts, 'update')
  const bench = [
    '400 keyseq c',
    '400 keyseq c',
    '400 keyseq c',
    '400 keyseq c',
    '400 keyseq c',
    '400 keyseq c',
    '400 keyseq c',
    '250 finish'
  ]
  const host = await startHost(runDir, fixture, weston, service,
    ['command run top'], bench, opts)
  try {
    const exit = await waitExit(host.child, 12000)
    if (exit.timedOut)
      throw new Error('update host timed out: ' + sanitizeText(readTail(host.err, 2048)))
    const parsed = parseSamples(host.samples)
    const rows = parsed.inputs.filter(x => x.kind_name == 'key' || x.event == 'key')
    const svcRtt = rows.map(x => x.svc_rtt_ms)
    const svcTotal = rows.map(x => x.svc_total_ms)
    const render = rows.map(x => x.render_ms)
    const commit = rows.map(x => x.commit_ms)
    const toCommit = rows.map(x => x.input_to_commit_ms)
    const toFrame = rows.map(x => x.input_to_frame_ms)
    const frameRender = parsed.frames.map(x => x.render_ms)
    const frameFlush = parsed.frames.map(x => x.flush_ms)
    if (rows.length < 7 || svcTotal.filter(v => v != null).length < 6)
      throw new Error('update scenario recorded too few key samples: ' + rows.length +
                      ' frames=' + parsed.frames.length)
    return {
      inputs: rows.length,
      frames: parsed.frames.length,
      dropped_inputs: parsed.meta ? parsed.meta.dropped_inputs : null,
      dropped_frames: parsed.meta ? parsed.meta.dropped_frames : null,
      external_events: parsed.meta ? parsed.meta.external_events : null,
      service_rtt_ms: stats(svcRtt),
      service_total_ms: stats(svcTotal),
      render_ms: stats(render),
      commit_ms: stats(commit),
      input_to_commit_ms: stats(toCommit),
      input_to_frame_ms: stats(toFrame),
      frame_render_ms: stats(frameRender),
      frame_flush_ms: stats(frameFlush)
    }
  }
  finally {
    killGroup(host.child, 'SIGTERM')
    await waitExit(host.child, 1000)
    killGroup(service.child, 'SIGTERM')
    await waitExit(service.child, 1500)
  }
}

async function measureEditorRtt(fixture, weston, opts, runDir) {
  const service = await startSocketService(runDir, fixture, opts, 'editor')
  const text = 'abcdefghijklmnopqrstuvwx'
  const bench = []
  for (let i = 0; i < text.length; i++)
    bench.push((i == 0 ? 500 : 25) + ' text ' + text[i])
  bench.push('400 finish')
  const host = await startHost(runDir, fixture, weston, service,
    ['open-file small.go 1 1', 'top split vertical', 'focus small.go'], bench, opts)
  try {
    const exit = await waitExit(host.child, 12000)
    if (exit.timedOut)
      throw new Error('editor_rtt host timed out: ' + sanitizeText(readTail(host.err, 2048)))
    const parsed = parseSamples(host.samples)
    const rows = parsed.inputs.filter(x => x.event == 'text' && x.surface == 'editable')
    const svcRtt = rows.map(x => x.svc_rtt_ms)
    const svcTotal = rows.map(x => x.svc_total_ms)
    const render = rows.map(x => x.render_ms)
    const commit = rows.map(x => x.commit_ms)
    const toCommit = rows.map(x => x.input_to_commit_ms)
    const toFrame = rows.map(x => x.input_to_frame_ms)
    const frames = parsed.frames
    if (rows.length < 16 || svcTotal.filter(v => v != null).length < 16)
      throw new Error('editor_rtt recorded too few editable samples: ' + rows.length)
    const hostOut = readTail(host.out, 1048576)
    return {
      inputs: rows.length,
      all_inputs: parsed.inputs.length,
      frames: frames.length,
      top_view_observed: (/active_kind=processes|host_processes action=open|service_event event=processes-update/.test(hostOut)) ? 1 : 0,
      dropped_inputs: parsed.meta ? parsed.meta.dropped_inputs : null,
      dropped_frames: parsed.meta ? parsed.meta.dropped_frames : null,
      external_events: parsed.meta ? parsed.meta.external_events : null,
      service_rtt_ms: stats(svcRtt),
      service_total_ms: stats(svcTotal),
      render_ms: stats(render),
      commit_ms: stats(commit),
      input_to_commit_ms: stats(toCommit),
      input_to_frame_ms: stats(toFrame),
      frame_render_ms: stats(frames.map(x => x.render_ms)),
      frame_flush_ms: stats(frames.map(x => x.flush_ms))
    }
  }
  finally {
    killGroup(host.child, 'SIGTERM')
    await waitExit(host.child, 1000)
    killGroup(service.child, 'SIGTERM')
    await waitExit(service.child, 1500)
  }
}

class StdioClient {
  constructor(args, cwd) {
    this.buffer = ''
    this.lines = []
    this.waiters = []
    this.stderr = ''
    this.nextID = 0
    this.proc = spawn(args[0], args.slice(1), { cwd, stdio: ['pipe', 'pipe', 'pipe'] })
    activeGroups.add(this.proc.pid)
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        activeGroups.delete(this.proc.pid)
        resolve({ code, signal })
        for (const w of this.waiters.splice(0))
          w.reject(new Error('stdio service closed code=' + code))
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
        if (!raw.trim())
          continue
        let value
        try {
          value = JSON.parse(raw)
        }
        catch {
          continue
        }
        let matched = 0
        for (let i = 0; i < this.waiters.length; i++) {
          const w = this.waiters[i]
          if (w.pred(value)) {
            this.waiters.splice(i, 1)
            clearTimeout(w.timer)
            w.resolve(value)
            matched = 1
            break
          }
        }
        if (!matched)
          this.lines.push({ raw, value })
      }
    })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', chunk => {
      if (this.stderr.length < 8192)
        this.stderr += chunk
    })
  }

  request(op, fields = {}) {
    const id = 'b' + (++this.nextID)
    const obj = { v: 1, id, op, ...fields }
    return new Promise((resolve, reject) => {
      const w = {
        pred: v => v && v.type == 'response' && v.id == id,
        resolve,
        reject,
        timer: null
      }
      w.timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)
        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('stdio request timeout: ' + op + ' stderr=' +
                         sanitizeText(this.stderr)))
      }, 5000)
      this.waiters.push(w)
      this.proc.stdin.write(JSON.stringify(obj) + '\n')
    })
  }

  async close() {
    try {
      this.proc.stdin.end()
    }
    catch {
    }
    const r = await Promise.race([
      this.exitPromise,
      sleep(2000).then(() => null)
    ])
    if (!r) {
      killGroup(this.proc, 'SIGKILL')
      await this.exitPromise
    }
  }
}

async function measureLoad(fixture, weston, opts, runDir) {
  const bin = Path.join(repoRoot, 'logic-go', '.build', 'trich-service')
  const real = Fs.existsSync(bin) ? bin : opts.service
  const client = new StdioClient([
    real, '--protocol', 'stdio', '--protocol-version', '1', '--role', 'command',
    '--proc-root', fixture.proc, '--dir-watch-interval', '0'
  ], fixture.work)
  const jobs = []
  let peakRss = 0
  try {
    const hello = await client.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'command',
      capabilities: ['processes']
    })
    if (hello.ok !== true)
      throw new Error('hello failed: ' + JSON.stringify(hello).slice(0, 160))
    const top = await client.request('top', {})
    if (top.ok !== true)
      throw new Error('top failed: ' + JSON.stringify(top).slice(0, 160))
    await sleep(300)
    const lc0 = await client.request('lifecycle', { action: 'status' })
    const cpuStart = readProcTicks(client.proc.pid)
    const rssStart = readProcRss(client.proc.pid)
    peakRss = rssStart.hwm || rssStart.rss || 0
    const loadStart = Os.loadavg()
    const cpu0 = readCpuStat()
    const jobSource = 'const end=Date.now()+' + loadWindowMs +
      ';let n=0;const a=[];while(Date.now()<end){for(let i=0;i<1000000;i++)n+=i;' +
      'if(a.length<256)a.push(Buffer.alloc(128*1024));}'
    for (let i = 0; i < 3; i++) {
      const child = spawn('nice', ['-n', '10', Process.execPath, '-e', jobSource], {
        cwd: fixture.root,
        env: { ...Process.env, BENCH_JOB: String(i) },
        detached: true,
        stdio: 'ignore'
      })
      activeGroups.add(child.pid)
      jobs.push(child)
    }
    const sampleTimer = setInterval(() => {
      const r = readProcRss(client.proc.pid)
      if (r.hwm != null && r.hwm > peakRss)
        peakRss = r.hwm
      if (r.rss != null && r.rss > peakRss)
        peakRss = r.rss
    }, 50)
    const c0 = readProcTicks(client.proc.pid)
    await sleep(loadWindowMs)
    const c1 = readProcTicks(client.proc.pid)
    clearInterval(sampleTimer)
    const wallMs = loadWindowMs
    const cpuDelta = cpuStart != null && c1 != null ? (c1 - cpuStart) * 10 : null
    const loadEnd = Os.loadavg()
    const cpu1 = readCpuStat()
    for (const j of jobs)
      killGroup(j, 'SIGKILL')
    await Promise.all(jobs.map(j => waitExit(j, 1000)))
    const lc1 = await client.request('lifecycle', { action: 'status' })
    const endRss = readProcRss(client.proc.pid)
    let hostBusyPct = null
    if (cpu0 && cpu1 && cpu1.total > cpu0.total)
      hostBusyPct = round((cpu1.busy - cpu0.busy) / (cpu1.total - cpu0.total) * 100, 1)
    const p0 = lc0.processes || {}
    const p1 = lc1.processes || {}
    const samplesDelta = typeof p1.samples == 'number' && typeof p0.samples == 'number'
      ? p1.samples - p0.samples : null
    return {
      jobs: 3,
      nice: 10,
      duration_ms: wallMs,
      service: {
        cpu_ms: cpuDelta,
        cpu_pct: cpuDelta == null ? null : round(cpuDelta / wallMs * 100, 2),
        rss_peak_bytes: peakRss,
        rss_last_bytes: endRss.rss
      },
      processes: {
        interval_ms: p1.interval_ms,
        samples_before: p0.samples,
        samples_after: p1.samples,
        samples_delta: samplesDelta,
        skipped_backoff: p1.skipped_backoff,
        samples_coalesced: p1.samples_coalesced,
        last_duration_ms: p1.last_duration_ms,
        running: p1.running ? 1 : 0,
        manual_tick: p1.manual_tick ? 1 : 0,
        mode: p1.mode || null
      },
      loadavg_before: loadStart.map(v => round(v, 2)),
      loadavg_after: loadEnd.map(v => round(v, 2)),
      host_busy_pct: hostBusyPct
    }
  }
  finally {
    for (const j of jobs)
      killGroup(j, 'SIGKILL')
    await client.close()
  }
}

function readMeta(opts) {
  const head = git(['rev-parse', 'HEAD'])
  const status = git(['status', '--porcelain'])
  const meta = {
    timestamp: new Date().toISOString(),
    hostname: Os.hostname(),
    platform: Process.platform,
    release: Os.release(),
    arch: Process.arch,
    cpus: Os.cpus().length,
    cpuModel: cpuModel(),
    memTotalBytes: Os.totalmem(),
    loadavgAtStart: null,
    loadavgAtEnd: null,
    node: Process.version,
    gitHead: head.status == 0 ? head.stdout.trim() : null,
    gitStatus: status.status == 0 ? (status.stdout.trim() ? 'dirty' : 'clean') : null,
    display: null,
    headlessWeston: 1,
    geometry: { width: 1024, height: 640, scale: 1 },
    harnessArgs: ['run', '--runs', String(opts.runs), '--proc-count', String(opts.procCount),
                  '--json', '<json>'],
    proc_count: opts.procCount,
    runs: opts.runs,
    test_interval_ms: 1000
  }
  return meta
}

async function main() {
  let opts
  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('top-bench: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  if (!Fs.existsSync(opts.host))
    throw new Error('host binary not found (build host-wayland first)')
  if (!Fs.existsSync(opts.service))
    throw new Error('service wrapper not found (build logic-go first)')
  if (!Fs.existsSync(generator))
    throw new Error('procfs fixture generator missing')
  keepTemp = opts.keepTemp
  tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'top-bench-'))
  const fixture = makeFixture(opts)
  const weston = await startWeston(Path.join(tempRoot, 'weston-runtime'))
  const loadAvgStart = Os.loadavg()
  const started = performance.now()
  const runs = { idle: [], update: [], editor_rtt: [], load: [] }

  for (let r = 0; r < opts.runs; r++) {
    const runTag = 'r' + r
    const idleDir = Path.join(tempRoot, 'idle-' + runTag)
    const updateDir = Path.join(tempRoot, 'update-' + runTag)
    const editorDir = Path.join(tempRoot, 'editor-' + runTag)
    const loadDir = Path.join(tempRoot, 'load-' + runTag)
    for (const d of [idleDir, updateDir, editorDir, loadDir])
      Fs.mkdirSync(d, { recursive: true })
    if (opts.verbose)
      console.error('top-bench: run ' + (r + 1) + '/' + opts.runs)
    runs.idle.push(await measureIdle(fixture, weston, opts, idleDir))
    runs.update.push(await measureUpdate(fixture, weston, opts, updateDir))
    runs.editor_rtt.push(await measureEditorRtt(fixture, weston, opts, editorDir))
    runs.load.push(await measureLoad(fixture, weston, opts, loadDir))
  }
  killGroup(weston.child, 'SIGTERM')
  await waitExit(weston.child, 1000)
  const elapsed = performance.now() - started
  const meta = readMeta(opts)
  meta.loadavgAtStart = loadAvgStart
  meta.loadavgAtEnd = Os.loadavg()
  meta.elapsed_ms = round(elapsed, 1)
  meta.fixtureCleaned = opts.keepTemp ? 0 : 1
  const result = {
    schema,
    meta,
    ok: 1,
    runs,
    summary: {
      idle: {
        service_cpu_pct: stats(runs.idle.map(x => x.service.cpu_pct)),
        service_rss_bytes: stats(runs.idle.map(x => x.service.rss_bytes)),
        service_rss_peak_bytes: stats(runs.idle.map(x => x.service.rss_peak_bytes)),
        host_cpu_pct: stats(runs.idle.map(x => x.host.cpu_pct)),
        host_rss_bytes: stats(runs.idle.map(x => x.host.rss_bytes)),
        host_rss_peak_bytes: stats(runs.idle.map(x => x.host.rss_peak_bytes)),
        update_logs: stats(runs.idle.map(x => x.update_logs))
      },
      update: {
        service_total_ms: stats(runs.update.map(x => x.service_total_ms.p50)),
        render_ms: stats(runs.update.map(x => x.render_ms.p50)),
        commit_ms: stats(runs.update.map(x => x.commit_ms.p50)),
        input_to_commit_ms: stats(runs.update.map(x => x.input_to_commit_ms.p50)),
        input_to_frame_ms: stats(runs.update.map(x => x.input_to_frame_ms.p50)),
        frame_render_ms: stats(runs.update.map(x => x.frame_render_ms.p50)),
        dropped_inputs: runs.update.map(x => x.dropped_inputs),
        dropped_frames: runs.update.map(x => x.dropped_frames)
      },
      editor_rtt: {
        service_total_ms: stats(runs.editor_rtt.map(x => x.service_total_ms.p50)),
        render_ms: stats(runs.editor_rtt.map(x => x.render_ms.p50)),
        commit_ms: stats(runs.editor_rtt.map(x => x.commit_ms.p50)),
        input_to_commit_ms: stats(runs.editor_rtt.map(x => x.input_to_commit_ms.p50)),
        input_to_frame_ms: stats(runs.editor_rtt.map(x => x.input_to_frame_ms.p50)),
        dropped_inputs: runs.editor_rtt.map(x => x.dropped_inputs),
        dropped_frames: runs.editor_rtt.map(x => x.dropped_frames),
        top_view_observed: runs.editor_rtt.map(x => x.top_view_observed)
      },
      load: {
        service_cpu_pct: stats(runs.load.map(x => x.service.cpu_pct)),
        service_rss_peak_bytes: stats(runs.load.map(x => x.service.rss_peak_bytes)),
        samples_delta: stats(runs.load.map(x => x.processes.samples_delta)),
        last_duration_ms: stats(runs.load.map(x => x.processes.last_duration_ms)),
        skipped_backoff: runs.load.map(x => x.processes.skipped_backoff),
        samples_coalesced: runs.load.map(x => x.processes.samples_coalesced),
        host_busy_pct: stats(runs.load.map(x => x.host_busy_pct)),
        loadavg_after: runs.load.map(x => x.loadavg_after)
      }
    }
  }
  console.log('top-bench: idle service cpu=' + result.summary.idle.service_cpu_pct.p50 +
              '% rss=' + round((result.summary.idle.service_rss_bytes.p50 || 0) / 1048576, 2) +
              ' MiB host cpu=' + result.summary.idle.host_cpu_pct.p50 + '%')
  console.log('top-bench: update svc=' + result.summary.update.service_total_ms.p50 +
              'ms render=' + result.summary.update.render_ms.p50 +
              'ms commit=' + result.summary.update.commit_ms.p50 + 'ms')
  console.log('top-bench: editor_rtt svc=' + result.summary.editor_rtt.service_total_ms.p50 +
              'ms frame=' + result.summary.editor_rtt.input_to_frame_ms.p50 + 'ms')
  console.log('top-bench: load samples=' + result.summary.load.samples_delta.p50 +
              ' last_scan=' + result.summary.load.last_duration_ms.p50 +
              'ms service cpu=' + result.summary.load.service_cpu_pct.p50 + '%')
  if (opts.json) {
    Fs.mkdirSync(Path.dirname(Path.resolve(opts.json)), { recursive: true })
    Fs.writeFileSync(opts.json, JSON.stringify(result, null, 2) + '\n')
    console.log('json: ' + opts.json)
  }
  if (!opts.keepTemp) {
    rmTree(tempRoot)
    tempRoot = ''
  }
  else
    console.log('temp kept: ' + tempRoot)
  return 0
}

main().then(code => {
  Process.exitCode = code
}).catch(e => {
  console.error('top-bench: ' + sanitizeText(e && (e.stack || e.message) || String(e)))
  cleanup()
  Process.exit(1)
})
