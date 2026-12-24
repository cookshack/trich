#!/usr/bin/env node

// M3-T4 warm standby checks + benchmark evidence.
//
// Covers: version-keyed warm activation from standby, two-context isolation,
// version-key mismatch bypass + stale pool/standby cleanup + cold fallback,
// dev build bypass, pool empty/missing/crash/standby-failure cold fallback,
// token-env fallback, cleanup/no leaked standby/context processes, activated
// context survival across pool shutdown, token non-leak, memory/idle CPU, and
// 5+ run cold/warm/restore measurements (separately per D9) with a cold
// startup stage breakdown.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'
import {
  defaultBinary,
  getBuildKey,
  goodBuildKey,
  launchContext,
  openPoolConnection,
  poolRequest,
  poolSocketPath,
  tryWarm,
} from './warm-launch.mjs'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] || defaultBinary)
const goBin = Process.env.GO ||
  (Fs.existsSync('/home/matt/tools/m2/go/bin/go') ? '/home/matt/tools/m2/go/bin/go' : 'go')

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint()) / 1e6
}

function nowEpochMs() {
  return performance.timeOrigin + performance.now()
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

function median(values) {
  const sorted = [ ...values ].sort((a, b) => a - b)
  const mid = Math.floor(sorted.length / 2)

  return sorted.length % 2 ? sorted[ mid ] : (sorted[ mid - 1 ] + sorted[ mid ]) / 2
}

// Latency budgets are wall-clock limits and therefore scale with host CPU
// oversubscription. Keep the strict unloaded budgets when runnable work fits
// within the available CPUs, and allow proportional scheduling headroom only
// when the host is saturated (bounded so a runaway regression still fails).
function hostLoadFactor() {
  let cpus = 1

  try {
    cpus = (Os.availableParallelism ? Os.availableParallelism() : Os.cpus().length) || 1
  }
  catch {
  }
  let load1 = 0

  try {
    load1 = parseFloat(Fs.readFileSync('/proc/loadavg', 'utf8').trim().split(/\s+/)[ 0 ])
  }
  catch {
  }
  if (!(load1 > 0))
    return 1
  return Math.min(3, Math.max(1, load1 / cpus))
}

function rounded(n) {
  return +n.toFixed(3)
}

function modeOf(path) {
  return Fs.statSync(path).mode & 0o777
}

function readTrim(path) {
  return Fs.readFileSync(path, 'utf8').trim()
}

async function waitFor(pred, description, timeoutMs = 5000, intervalMs = 2) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    let v

    try {
      v = await pred()
    }
    catch {
      v = false
    }
    if (v)
      return v
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + description)
    await sleep(intervalMs)
  }
}

function procState(pid) {
  try {
    const stat = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const close = stat.lastIndexOf(')')
    const rest = stat.slice(close + 2).split(' ')

    return rest[ 0 ]
  }
  catch {
    return null
  }
}

function pidAlive(pid) {
  const state = procState(pid)

  return state != null && state != 'Z'
}

function pidGone(pid) {
  const state = procState(pid)

  // A zombie (for example a standby whose pool was SIGKILLed and whose
  // container PID 1 does not reap) is no longer a running process.
  return state == null || state == 'Z'
}

async function waitPidGone(pid, description, timeoutMs = 3000) {
  await waitFor(() => pidGone(pid), description || ('pid ' + pid + ' exit'), timeoutMs, 2)
}

function procRssBytes(pid) {
  try {
    const status = Fs.readFileSync('/proc/' + pid + '/status', 'utf8')
    const m = /^VmRSS:\s+(\d+)\s+kB/m.exec(status)

    return m ? Number(m[ 1 ]) * 1024 : 0
  }
  catch {
    return 0
  }
}

function procCpuTicks(pid) {
  try {
    const stat = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const close = stat.lastIndexOf(')')
    const rest = stat.slice(close + 2).split(' ')

    // utime and stime are fields 14/15 (1-based); rest starts at field 3.
    return Number(rest[ 11 ]) + Number(rest[ 12 ])
  }
  catch {
    return 0
  }
}

function pidsWithCmdline(substr) {
  const out = []

  for (const name of Fs.readdirSync('/proc')) {
    if (!/^\d+$/.test(name))
      continue
    const pid = Number(name)

    if (pid == Process.pid || !pidAlive(pid))
      continue
    try {
      const cmd = Fs.readFileSync('/proc/' + name + '/cmdline', 'utf8')

      if (cmd.includes(substr))
        out.push(pid)
    }
    catch {
    }
  }
  return out
}

function connectRaw(socketPath, deadlineMs = 4000) {
  return new Promise((resolve, reject) => {
    const deadline = Date.now() + deadlineMs

    const tryOnce = () => {
      const sock = Net.createConnection({ path: socketPath })

      let settled = false

      sock.once('connect', () => {
        if (settled)
          return
        settled = true
        sock.removeAllListeners()
        resolve(sock)
      })
      sock.once('error', err => {
        if (settled)
          return
        settled = true
        sock.destroy()
        if (Date.now() > deadline)
          reject(err)
        else
          setImmediate(tryOnce)
      })
    }

    tryOnce()
  })
}

class SocketClient {
  constructor(socketPath) {
    this.socketPath = socketPath
    this.lines = []
    this.events = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.fatal = null
    this.closePromise = null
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
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 160))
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
    this.closePromise = new Promise(resolve => {
      this.socket.on('close', () => {
        this.closed = true
        this.wake()
        resolve()
      })
    })
  }

  async connect() {
    await this.connectPromise
    return this
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(x => w.pred(x.value))

      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(item.value)
        continue
      }
      if (this.closed && w.closedPred) {
        this.waiters.splice(i, 1)
        i--
        w.resolve(null)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 4000, opts = {}) {
    const idx = this.lines.findIndex(x => pred(x.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item.value)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        rejectFatal: opts.rejectFatal === true,
        closedPred: opts.closedPred || null,
        resolve: v => { clearTimeout(timer); resolve(v) },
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
    if (this.closed)
      throw new Error('socket already closed')
    this.socket.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 4000) {
    this.send(obj)
    return await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })
  }

  async waitClosed(timeoutMs = 3000) {
    if (this.closed)
      return true
    const r = await this.waitFor(() => false, 'socket close', timeoutMs,
      { closedPred: () => true }).catch(() => null)

    return r == null && this.closed
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

async function connectHello(socketPath, token, role, id = 'h') {
  const c = new SocketClient(socketPath)

  await c.connect()
  const req = {
    v: 1,
    id,
    op: 'hello',
    protocol: 'trich-context',
    protocol_version: 1,
    role,
  }

  if (token !== undefined)
    req.token = token
  const res = await c.request(req)

  return { c, res }
}

class Proc {
  constructor(args, label, env = Process.env) {
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.child = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ], env })
    this.child.stdout.setEncoding('utf8')
    this.child.stderr.setEncoding('utf8')
    this.child.stdout.on('data', c => { this.stdout += c })
    this.child.stderr.on('data', c => { this.stderr += c })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.child.kill(signal)
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    const timer = setTimeout(() => {
      if (this.exitInfo == null)
        this.child.kill('SIGKILL')
    }, timeoutMs)
    const r = await this.exitPromise

    clearTimeout(timer)
    return r
  }
}

class PoolProc {
  constructor(poolDir, size, bin = binary, label = 'pool') {
    this.poolDir = poolDir
    this.poolSock = poolSocketPath(poolDir)
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    const args = [ '--service', 'pool', '--pool-dir', poolDir, '--pool-size', String(size) ]

    this.child = spawn(bin, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.child.stdout.setEncoding('utf8')
    this.child.stderr.setEncoding('utf8')
    this.child.stdout.on('data', c => { this.stdout += c })
    this.child.stderr.on('data', c => { this.stderr += c })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  status() {
    return poolRequest(this.poolSock, { op: 'status' }, 2000)
  }

  async waitReady(size, timeoutMs = 5000) {
    await waitFor(() => Fs.existsSync(this.poolSock), this.label + ' socket', timeoutMs, 2)
    return await waitFor(async () => {
      if (this.exitInfo != null)
        fail(this.label + ' exited early code=' + this.exitInfo.code +
             ' stderr=' + this.stderr.trim())
      const st = await this.status()

      return st.ok === true && st.pid === this.child.pid &&
        st.idle === size && st.spawning === 0 ? st : false
    }, this.label + ' idle=' + size, timeoutMs, 2)
  }

  async waitIdle(size, timeoutMs = 3000) {
    return await this.waitReady(size, timeoutMs)
  }

  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.child.kill(signal)
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    const timer = setTimeout(() => {
      if (this.exitInfo == null)
        this.child.kill('SIGKILL')
    }, timeoutMs)
    const r = await this.exitPromise

    clearTimeout(timer)
    return r
  }
}

function makeContextDirs(root, name, files = {}) {
  const base = Path.join(root, name)
  const runtime = Path.join(base, 'runtime')
  const work = Path.join(base, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  for (const [ file, text ] of Object.entries(files))
    Fs.writeFileSync(Path.join(work, file), text, 'utf8')
  return { base, runtime, work, socket: Path.join(runtime, 'context.sock'),
           tokenFile: Path.join(runtime, 'token'), pidFile: Path.join(runtime, 'service.pid') }
}

async function quitContext(ctx, pid, tokenOverride) {
  const token = tokenOverride || (ctx.token_file ? readTrim(ctx.token_file) : null)
  const pidFile = ctx.pidFile || (ctx.runtime_dir ? Path.join(ctx.runtime_dir, 'service.pid') : null)
  const { c, res } = await connectHello(ctx.socket, token, 'command', 'quit')

  check(res.ok === true, 'quit hello failed: ' + JSON.stringify(res))
  const q = await c.request({ v: 1, id: 'q', op: 'quit' })

  check(q.ok === true && q.quitting === true, 'quit op failed: ' + JSON.stringify(q))
  await c.close()
  await waitFor(() => !Fs.existsSync(ctx.socket) &&
                       (ctx.token_file == null || !Fs.existsSync(ctx.token_file)) &&
                       (pidFile == null || !Fs.existsSync(pidFile)),
                'context cleanup ' + ctx.socket, 3000, 2)
  if (pid != null)
    await waitPidGone(pid, 'context pid ' + pid + ' exit', 3000)
}

async function testWarmActivationAndIsolation(tempRoot, poolDir, key) {
  const pool = new PoolProc(poolDir, 3, binary, 'warm-pool')
  const active = []

  try {
    const st0 = await pool.waitReady(3)

    check(st0.build_key === key, 'pool build_key mismatch: ' + JSON.stringify(st0))
    check(st0.idle_pids.length === 3 && st0.idle_pids.every(pidAlive),
      'pool standby pids not alive: ' + JSON.stringify(st0))
    for (const pid of st0.idle_pids)
      check(pid != st0.pid, 'standby pid equals pool pid')

    // Verify standbys are idle with no context/workspace/socket/token yet:
    // their only args/cmd are the binary + --standby handshake flags.
    for (const pid of st0.idle_pids) {
      const cmd = Fs.readFileSync('/proc/' + pid + '/cmdline', 'utf8').split('\0').filter(Boolean).join(' ')

      check(cmd.includes('--standby') && cmd.includes('--expect-build-key'),
        'standby cmdline unexpected: ' + cmd)
      check(cmd.includes('--work') === false && cmd.includes('--runtime-dir') === false &&
            cmd.includes('token') === false,
            'standby cmdline has context/secret args: ' + cmd)
      const env = Fs.readFileSync('/proc/' + pid + '/environ', 'utf8').split('\0').filter(Boolean)

      check(env.every(e => e.startsWith('PATH=') || e.startsWith('HOME=') ||
                           e.startsWith('TMPDIR=') || e.startsWith('LANG=') ||
                           e.startsWith('LC_ALL=')),
            'standby environment contains unexpected/secret entries')
    }

    const dirs1 = makeContextDirs(tempRoot, 'iso-a', { 'a.txt': 'alpha\n' })

    // A stale regular service.pid file is safely overwritten by activation.
    Fs.writeFileSync(dirs1.pidFile, '999999\n', { mode: 0o600 })
    const w1 = await tryWarm({
      binary, poolDir, buildKey: key,
      runtimeDir: dirs1.runtime, work: dirs1.work,
      contextId: 'ctx-iso-a', role: 'command',
    })

    check(w1.ok === true && w1.mode === 'warm', 'warm activation A failed: ' + JSON.stringify(w1))
    check(st0.idle_pids.includes(w1.pid), 'warm activation did not use an idle standby pid')
    check(w1.pid != st0.pid, 'warm context pid equals pool pid')
    check(modeOf(dirs1.runtime) === 0o700, 'warm runtime mode')
    check(modeOf(dirs1.socket) === 0o600, 'warm socket mode')
    check(modeOf(dirs1.tokenFile) === 0o600, 'warm token mode')
    check(Fs.existsSync(dirs1.pidFile) && modeOf(dirs1.pidFile) === 0o600 &&
          readTrim(dirs1.pidFile) === String(w1.pid),
      'warm service pid file mismatch')
    const tokenA = readTrim(dirs1.tokenFile)

    check(tokenA.length >= 32, 'warm token too short')
    check(pool.stderr.includes(tokenA) === false && pool.stdout.includes(tokenA) === false,
      'warm token leaked in pool logs')
    active.push({ ctx: w1, pid: w1.pid, token: tokenA, runtime: dirs1.runtime,
                  socket: w1.socket, tokenFile: dirs1.tokenFile, pidFile: dirs1.pidFile })

    const stA = await pool.waitIdle(3)

    check(stA.activated >= 1, 'pool activated counter not incremented')
    check(stA.idle_pids.includes(w1.pid) === false, 'activated pid still listed idle')
    check(stA.idle_pids.length === 3 && stA.idle_pids.every(pidAlive),
      'pool did not refill idle standby after activation')

    // A serves a fresh isolated context and independent socket auth.
    const { c: ca, res: ha } = await connectHello(w1.socket, tokenA, 'command', 'h-a')

    check(ha.ok === true && ha.context.id === 'ctx-iso-a' && ha.seq === 0,
      'warm hello mismatch: ' + JSON.stringify(ha))
    let r = await ca.request({ v: 1, id: 'view-a0', op: 'view' })

    check(r.ok === true && r.seq === 0 && r.view.buffer === null, 'warm fresh view mismatch')
    r = await ca.request({ v: 1, id: 'open-a', op: 'open', path: 'a.txt', base_seq: 0 })
    check(r.ok === true && r.seq === 1 && r.view.buffer.text === 'alpha\n',
      'warm open A failed: ' + JSON.stringify(r).slice(0, 220))
    r = await ca.request({ v: 1, id: 'type-a', op: 'apply', event: [ 'type', 'A' ], base_seq: 1 })
    check(r.ok === true && r.seq === 2 && r.view.buffer.text.includes('A'),
      'warm edit A failed: ' + JSON.stringify(r).slice(0, 220))
    await ca.close()

    // Second context from the same standby pool: distinct everything.
    const dirs2 = makeContextDirs(tempRoot, 'iso-b', { 'b.txt': 'beta\n' })

    const w2 = await tryWarm({
      binary, poolDir, buildKey: key,
      runtimeDir: dirs2.runtime, work: dirs2.work,
      contextId: 'ctx-iso-b', role: 'command',
    })

    check(w2.ok === true && w2.mode === 'warm', 'warm activation B failed: ' + JSON.stringify(w2))
    check(w2.pid != w1.pid, 'two warm contexts shared a standby process')
    check(w2.socket != w1.socket && w2.runtime_dir != w1.runtime_dir,
      'two warm contexts shared socket/runtime dir')
    const tokenB = readTrim(dirs2.tokenFile)

    check(tokenB != tokenA && tokenB.length >= 32, 'two warm contexts shared token')
    check(pool.stderr.includes(tokenB) === false, 'token B leaked in pool logs')
    active.push({ ctx: w2, pid: w2.pid, token: tokenB, runtime: dirs2.runtime,
                  socket: w2.socket, tokenFile: dirs2.tokenFile, pidFile: dirs2.pidFile })

    const { c: cb, res: hb } = await connectHello(w2.socket, tokenB, 'command', 'h-b')

    check(hb.ok === true && hb.context.id === 'ctx-iso-b' && hb.seq === 0,
      'warm hello B mismatch')
    let rb = await cb.request({ v: 1, id: 'view-b0', op: 'view' })

    check(rb.ok === true && rb.seq === 0 && rb.view.buffer === null &&
          rb.view.domain.context.id === 'ctx-iso-b',
          'warm B not fresh/open')
    rb = await cb.request({ v: 1, id: 'open-b', op: 'open', path: 'b.txt', base_seq: 0 })
    check(rb.ok === true && rb.seq === 1 && rb.view.buffer.text === 'beta\n', 'warm open B failed')
    await cb.close()

    // A still holds its own state/seq/view; cross-context tokens fail.
    const againA = await connectHello(w1.socket, tokenA, 'command', 'h-a2')

    r = await againA.c.request({ v: 1, id: 'state-a', op: 'state' })
    check(r.ok === true && r.seq === 2 && r.state.includes('alpha') &&
          r.state.includes(tokenA) === false && r.frame.includes(tokenA) === false &&
          JSON.stringify(r.view).includes(tokenA) === false,
          'context A state/seq/isolation mismatch')
    await againA.c.close()
    {
      const bad = new SocketClient(w2.socket)

      await bad.connect()
      const res = await bad.request({
        v: 1, id: 'cross-token', op: 'hello', protocol: 'trich-context',
        protocol_version: 1, role: 'command', token: tokenA,
      })

      check(res.ok === false && res.code === 'auth_failed', 'cross-context token accepted')
      check(await bad.waitClosed(), 'cross-context auth failure did not close connection')
      await bad.close()
    }
    check(Fs.readFileSync(Path.join(dirs1.work, 'a.txt'), 'utf8') === 'alpha\n' &&
          Fs.readFileSync(Path.join(dirs2.work, 'b.txt'), 'utf8') === 'beta\n',
          'warm contexts modified workspace unexpectedly')

    await quitContext(w1, w1.pid)

    active.splice(active.findIndex(a => a.pid == w1.pid), 1)
    // B remains alive/independent after A quits.
    const checkB = await connectHello(w2.socket, tokenB, 'command', 'h-b2')

    rb = await checkB.c.request({ v: 1, id: 'view-b1', op: 'view' })
    check(rb.ok === true && rb.seq === 1 && rb.view.buffer.text === 'beta\n',
      'context B affected by A quit')
    await checkB.c.close()
    await quitContext(w2, w2.pid)
    active.splice(active.findIndex(a => a.pid == w2.pid), 1)

    // Plastic cleanup: no token leak in state/frame/view either context.
    console.log('warm-check: PASS warm activation + two-context isolation + token non-leak')
  }
  finally {
    for (const a of active) {
      try {
        await quitContext(a.ctx, a.pid)
      }
      catch {
        try {
          Process.kill(a.pid, 'SIGKILL')
        }
        catch {
        }
      }
    }
    if (pool.exitInfo == null) {
      pool.kill('SIGKILL')
      await pool.waitExit().catch(() => {})
    }
  }
}

function buildAltBinary(outPath, key) {
  const args = [ 'build' ]
  const ldflags = key == null ? null : '-X trich.BuildKey=' + key

  if (ldflags != null)
    args.push('-ldflags', ldflags)
  args.push('-o', outPath, './cmd/trich-service')
  const r = spawnSync(goBin, args, {
    cwd: logicDir,
    encoding: 'utf8',
    env: { ...Process.env, GOTOOLCHAIN: 'local', GOPROXY: 'off', CGO_ENABLED: '0' },
  })

  if (r.status != 0)
    fail('cannot build alt binary: ' + (r.stderr || '').trim())
}

async function testVersionKeyAndFallback(tempRoot, livePoolDir, key) {
  const oldBin = Path.join(tempRoot, 'trich-service-old')
  const devBin = Path.join(tempRoot, 'trich-service-dev')

  buildAltBinary(oldBin, 'v1-stale-test-old')
  buildAltBinary(devBin, null)
  const oldKey = getBuildKey(oldBin)

  check(oldKey != key && goodBuildKey(oldKey), 'old binary key not distinct: ' + oldKey)
  check(getBuildKey(devBin) === 'dev', 'unkeyed build should have dev build_key')

  // A dev/unkeyed binary must refuse to run the warm pool.
  {
    const devPoolDir = Path.join(tempRoot, 'dev-pool')
    const r = spawnSync(devBin, [ '--service', 'pool', '--pool-dir', devPoolDir, '--pool-size', '1' ],
      { encoding: 'utf8', timeout: 3000 })

    check(r.status === 2 && (r.stderr || '').includes('version-keyed build'),
      'dev pool did not refuse: rc=' + r.status + ' stderr=' + r.stderr)
  }

  // A dev launch must bypass even a valid current-version pool and cold start.
  {
    const dirs = makeContextDirs(tempRoot, 'dev-launch', { 'd.txt': 'dev\n' })
    const res = await launchContext({
      binary: devBin, poolDir: livePoolDir, runtimeDir: dirs.runtime, work: dirs.work,
      contextId: 'ctx-dev', role: 'command',
    })

    check(res.ok === true && res.mode === 'cold' && res.fallback_reason === 'dev_build_bypass',
      'dev launch did not bypass warm: ' + JSON.stringify(res))
    const token = readTrim(dirs.tokenFile)
    const { c, res: h } = await connectHello(dirs.socket, token, 'command', 'h-dev')

    check(h.ok === true, 'dev cold fallback hello failed')
    await c.close()
    await quitContext(res, res.pid)
  }

  // Old pool (old build key) vs new client: bypassed, shut down/cleaned, cold fallback.
  {
    const oldPoolDir = Path.join(tempRoot, 'old-pool')
    const oldPool = new PoolProc(oldPoolDir, 2, oldBin, 'old-pool')

    try {
      const ost = await oldPool.waitReady(2)

      check(ost.build_key === oldKey, 'old pool key mismatch')
      const oldIdle = ost.idle_pids.slice()

      check(oldIdle.every(pidAlive), 'old standbys not alive')
      const dirs = makeContextDirs(tempRoot, 'mismatch-cold', { 'm.txt': 'mis\n' })
      const res = await launchContext({
        binary, poolDir: oldPoolDir, buildKey: key,
        runtimeDir: dirs.runtime, work: dirs.work,
        contextId: 'ctx-mismatch', role: 'command',
      })

      check(res.ok === true && res.mode === 'cold' &&
            res.fallback_reason === 'version_mismatch',
            'version mismatch did not cold fallback: ' + JSON.stringify(res))
      const oexit = await oldPool.waitExit(3000)

      check(oexit.code === 0, 'old pool exit code want 0 got ' + JSON.stringify(oexit))
      for (const pid of oldIdle)
        await waitPidGone(pid, 'old standby ' + pid + ' cleanup', 3000)
      await waitFor(() => !Fs.existsSync(oldPool.poolSock) &&
                           !Fs.existsSync(Path.join(oldPoolDir, 'pool.json')),
                'old pool socket/meta cleanup', 2000, 2)
      check(Fs.existsSync(Path.join(oldPoolDir, 'pool.sock')) === false,
        'mismatched pool socket not cleaned')
      const token = readTrim(dirs.tokenFile)
      const { c, res: h } = await connectHello(dirs.socket, token, 'command', 'h-mis')

      check(h.ok === true && h.context.id === 'ctx-mismatch', 'mismatch cold hello failed')
      let v = await c.request({ v: 1, id: 'v', op: 'view' })

      v = await c.request({ v: 1, id: 'open', op: 'open', path: 'm.txt', base_seq: v.seq })
      check(v.ok === true && v.view.buffer.text === 'mis\n', 'mismatch cold context unusable')
      await c.close()
      await quitContext(res, res.pid)
      check(oldPool.stderr.includes(token) === false, 'token leaked from old pool path')
      console.log('warm-check: PASS version-key mismatch bypass + old standby cleanup + cold fallback')
    }
    finally {
      if (oldPool.exitInfo == null) {
        oldPool.kill('SIGKILL')
        await oldPool.waitExit().catch(() => {})
      }
    }
  }

  // A new-version pool takes over a live stale-version pool dir safely.
  {
    const takeoverDir = Path.join(tempRoot, 'takeover-pool')
    const oldPool = new PoolProc(takeoverDir, 1, oldBin, 'takeover-old-pool')

    try {
      const ost = await oldPool.waitReady(1)
      const oldIdle = ost.idle_pids.slice()
      const newPool = new PoolProc(takeoverDir, 1, binary, 'takeover-new-pool')

      try {
        const nst = await newPool.waitReady(1, 5000)

        check(nst.build_key === key && nst.idle_pids.length === 1,
          'takeover pool status mismatch: ' + JSON.stringify(nst))
        const oexit = await oldPool.waitExit(3000)

        check(oexit.code === 0, 'takeover old pool did not exit cleanly')
        for (const pid of oldIdle)
          await waitPidGone(pid, 'takeover old standby ' + pid, 3000)
        console.log('warm-check: PASS new-version pool takeover of stale pool')
      }
      finally {
        if (newPool.exitInfo == null) {
          newPool.kill('SIGTERM')
          await newPool.waitExit().catch(() => {})
        }
      }
    }
    finally {
      if (oldPool.exitInfo == null) {
        oldPool.kill('SIGKILL')
        await oldPool.waitExit().catch(() => {})
      }
    }
  }

  // Stale pool socket and non-socket safety.
  {
    const staleDir = Path.join(tempRoot, 'stale-pool')
    const staleSock = poolSocketPath(staleDir)

    Fs.mkdirSync(staleDir, { recursive: true, mode: 0o700 })
    Fs.chmodSync(staleDir, 0o700)
    const staleProc = spawn('node', [ '-e', `
      const net = require('net')
      const fs = require('fs')
      const p = ${JSON.stringify(staleSock)}
      try { fs.unlinkSync(p) } catch {}
      const s = net.createServer()
      s.listen(p, () => process.exit(0))
    ` ], { stdio: 'ignore' })

    await new Promise(resolve => staleProc.on('close', resolve))
    check(Fs.existsSync(staleSock), 'stale pool socket fixture missing')
    const pool = new PoolProc(staleDir, 1, binary, 'stale-pool-new')

    try {
      const st = await pool.waitReady(1)

      check(st.ok === true, 'pool did not safely replace stale socket')
    }
    finally {
      if (pool.exitInfo == null) {
        pool.kill('SIGTERM')
        await pool.waitExit().catch(() => {})
      }
    }
    const bogusDir = Path.join(tempRoot, 'nonsocket-pool')

    Fs.mkdirSync(bogusDir, { recursive: true, mode: 0o700 })
    const bogus = poolSocketPath(bogusDir)

    Fs.writeFileSync(bogus, 'not a socket\n')
    const r = spawnSync(binary, [ '--service', 'pool', '--pool-dir', bogusDir, '--pool-size', '0' ],
      { encoding: 'utf8', timeout: 3000 })

    check(r.status === 2 && (r.stderr || '').includes('refusing to remove non-socket'),
      'pool non-socket refusal failed: rc=' + r.status + ' stderr=' + r.stderr)
    check(Fs.readFileSync(bogus, 'utf8') === 'not a socket\n', 'pool non-socket path modified')
    console.log('warm-check: PASS stale pool socket / non-socket safety')
  }
}

async function testPoolEmptyFailureFallback(tempRoot, key) {
  // Empty pool (size 0) -> no_standby -> cold fallback works.
  {
    const poolDir = Path.join(tempRoot, 'empty-pool')
    const pool = new PoolProc(poolDir, 0, binary, 'empty-pool')

    try {
      await pool.waitReady(0)
      const dirs = makeContextDirs(tempRoot, 'empty-cold', { 'e.txt': 'empty\n' })
      const res = await launchContext({
        binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
        contextId: 'ctx-empty', role: 'command', waitMs: 0,
      })

      check(res.ok === true && res.mode === 'cold' && res.fallback_reason === 'no_standby',
        'empty pool did not cold fallback: ' + JSON.stringify(res))
      const token = readTrim(dirs.tokenFile)
      const { c, res: h } = await connectHello(dirs.socket, token, 'command', 'h-empty')

      check(h.ok === true, 'empty cold hello failed')
      await c.close()
      await quitContext(res, res.pid)
    }
    finally {
      if (pool.exitInfo == null) {
        pool.kill('SIGTERM')
        await pool.waitExit().catch(() => {})
      }
    }
    console.log('warm-check: PASS empty pool cold fallback')
  }

  // Missing pool -> cold fallback.
  {
    const poolDir = Path.join(tempRoot, 'missing-pool')
    const dirs = makeContextDirs(tempRoot, 'missing-cold', { 'm.txt': 'missing\n' })
    const res = await launchContext({
      binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
      contextId: 'ctx-missing', role: 'command',
    })

    check(res.ok === true && res.mode === 'cold' && res.fallback_reason === 'pool_unavailable',
      'missing pool did not cold fallback: ' + JSON.stringify(res))
    const token = readTrim(dirs.tokenFile)
    const { c, res: h } = await connectHello(dirs.socket, token, 'command', 'h-missing')

    check(h.ok === true, 'missing cold hello failed')
    await c.close()
    await quitContext(res, res.pid)
    console.log('warm-check: PASS missing pool cold fallback')
  }

  // Pool crash (SIGKILL): idle standbys exit via closed control pipe (no leak),
  // stale socket bypassed, cold fallback works, new pool safely replaces socket.
  {
    const poolDir = Path.join(tempRoot, 'crash-pool')
    const pool = new PoolProc(poolDir, 2, binary, 'crash-pool')
    const st = await pool.waitReady(2)
    const idle = st.idle_pids.slice()
    const stderrBefore = pool.stderr

    pool.kill('SIGKILL')
    await pool.waitExit()
    for (const pid of idle)
      await waitPidGone(pid, 'crashed-pool standby ' + pid + ' EOF exit', 3000)
    check(Fs.existsSync(poolSocketPath(poolDir)), 'crash-pool socket should remain stale fixture')
    const dirs = makeContextDirs(tempRoot, 'crash-cold', { 'c.txt': 'crash\n' })
    const res = await launchContext({
      binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
      contextId: 'ctx-crash', role: 'command',
    })

    check(res.ok === true && res.mode === 'cold', 'crash pool did not cold fallback: ' +
      JSON.stringify(res))
    const token = readTrim(dirs.tokenFile)

    check(stderrBefore.includes(token) === false, 'crash token leak')
    const { c, res: h } = await connectHello(dirs.socket, token, 'command', 'h-crash')

    check(h.ok === true, 'crash cold hello failed')
    await c.close()
    await quitContext(res, res.pid)
    const pool2 = new PoolProc(poolDir, 1, binary, 'crash-pool-restart')

    try {
      const st2 = await pool2.waitReady(1)

      check(st2.ok === true, 'new pool did not replace stale crash socket')
    }
    finally {
      if (pool2.exitInfo == null) {
        pool2.kill('SIGTERM')
        await pool2.waitExit().catch(() => {})
      }
    }
    console.log('warm-check: PASS pool crash standby EOF cleanup + stale socket + cold fallback')
  }

  // Standby activation failure (malformed restore) is reported, standby is
  // cleaned/replaced, and later warm activation still works.
  {
    const poolDir = Path.join(tempRoot, 'fail-pool')
    const pool = new PoolProc(poolDir, 1, binary, 'fail-pool')

    try {
      const st = await pool.waitReady(1)
      const pid0 = st.idle_pids[ 0 ]
      const dirs = makeContextDirs(tempRoot, 'fail-warm', { 'f.txt': 'fail\n' })
      const badRestore = Path.join(dirs.base, 'bad-restore.json')

      Fs.writeFileSync(badRestore, '{ not json\n', { mode: 0o600 })
      const bad = await tryWarm({
        binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
        contextId: 'ctx-fail', role: 'command', restoreFile: badRestore,
      })

      check(bad.ok === false && bad.reason === 'restore',
        'standby activation should report restore failure: ' + JSON.stringify(bad))
      await waitPidGone(pid0, 'failed standby ' + pid0 + ' exit', 3000)
      check(!Fs.existsSync(dirs.socket), 'failed standby left socket behind')
      const st2 = await pool.waitIdle(1)

      check(st2.idle_pids.length === 1 && st2.idle_pids[ 0 ] != pid0 &&
            pidAlive(st2.idle_pids[ 0 ]),
            'pool did not replace failed standby')
      const good = await tryWarm({
        binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
        contextId: 'ctx-fail-ok', role: 'command',
      })

      check(good.ok === true && good.mode === 'warm',
        'warm pool unusable after standby failure: ' + JSON.stringify(good))
      await quitContext(good, good.pid)
      check(pool.stderr.includes('stage=restore') === true,
        'standby failure diagnostics missing')
      console.log('warm-check: PASS standby activation failure cleanup + pool recovery')
    }
    finally {
      if (pool.exitInfo == null) {
        pool.kill('SIGTERM')
        await pool.waitExit().catch(() => {})
      }
    }
  }

  // token-env option is never sent through warm pool; cold fallback with env works.
  {
    const poolDir = Path.join(tempRoot, 'tokenenv-pool')
    const pool = new PoolProc(poolDir, 1, binary, 'tokenenv-pool')

    try {
      await pool.waitReady(1)
      const dirs = makeContextDirs(tempRoot, 'tokenenv-cold', { 't.txt': 'tenv\n' })
      const tokenVal = 'tok-env-warm-check-secret-0123456789abcdef'

      Process.env.TRICH_WARM_TEST_TOKEN = tokenVal
      const res = await launchContext({
        binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
        contextId: 'ctx-tenv', role: 'command', tokenEnv: 'TRICH_WARM_TEST_TOKEN',
      })

      check(res.ok === true && res.mode === 'cold' &&
            res.fallback_reason === 'token_env_unsupported',
            'token-env did not skip warm: ' + JSON.stringify(res))
      check(pool.stderr.includes(tokenVal) === false, 'token-env secret leaked to pool')
      const { c, res: h } = await connectHello(dirs.socket, tokenVal, 'command', 'h-tenv')

      check(h.ok === true, 'token-env cold hello failed')
      await c.close()
      await quitContext(res, res.pid, tokenVal)
      delete Process.env.TRICH_WARM_TEST_TOKEN
    }
    finally {
      delete Process.env.TRICH_WARM_TEST_TOKEN
      if (pool.exitInfo == null) {
        pool.kill('SIGTERM')
        await pool.waitExit().catch(() => {})
      }
    }
    console.log('warm-check: PASS token-env bypass + secret-safe cold fallback')
  }
}

async function testCleanupIndependenceAndMemory(tempRoot, key) {
  const poolDir = Path.join(tempRoot, 'cleanup-pool')
  const pool = new PoolProc(poolDir, 2, binary, 'cleanup-pool')
  let activated = null

  try {
    const st = await pool.waitReady(2)
    const idle = st.idle_pids.slice()
    const dirs = makeContextDirs(tempRoot, 'cleanup-ctx', { 'k.txt': 'keep\n' })
    const warm = await tryWarm({
      binary, poolDir, buildKey: key, runtimeDir: dirs.runtime, work: dirs.work,
      contextId: 'ctx-cleanup', role: 'command',
    })

    check(warm.ok === true && warm.mode === 'warm', 'cleanup warm activation failed')
    activated = { ctx: warm, pid: warm.pid }
    const st2 = await pool.waitIdle(2)
    const memPids = [ st2.pid, ...st2.idle_pids ]
    const rssItems = memPids.map(pid => ({ pid, bytes: procRssBytes(pid) }))
    const rssAggregate = rssItems.reduce((a, b) => a + b.bytes, 0)

    check(rssItems.every(x => x.bytes > 0), 'pool/standby RSS unreadable')
    check(rssAggregate <= 64 * 1024 * 1024,
      'pool+2 standby aggregate RSS ' + rssAggregate + ' exceeds 64 MiB')

    // Idle pool/standbys must not burn CPU.
    const cpu0 = memPids.reduce((a, pid) => a + procCpuTicks(pid), 0)
    const wall0 = nowMs()

    await sleep(200)
    const wallMs = nowMs() - wall0
    const cpu1 = memPids.reduce((a, pid) => a + procCpuTicks(pid), 0)
    const idleCpuMs = (cpu1 - cpu0) * 10
    const idleCpuPct = idleCpuMs / wallMs * 100

    check(idleCpuPct <= 5, 'idle pool CPU too high: ' + idleCpuPct.toFixed(2) + '%')

    // Activated context survives pool SIGTERM (context is independent).
    pool.kill('SIGTERM')
    const pexit = await pool.waitExit()

    check(pexit.code === 0, 'pool SIGTERM exit code want 0 got ' + JSON.stringify(pexit))
    check(!Fs.existsSync(pool.poolSock) &&
          !Fs.existsSync(Path.join(poolDir, 'pool.json')),
          'pool socket/meta not cleaned on SIGTERM')
    for (const pid of st2.idle_pids) {
      if (pid == warm.pid)
        continue
      await waitPidGone(pid, 'idle standby ' + pid + ' cleanup on pool SIGTERM', 3000)
    }
    check(pidAlive(warm.pid), 'activated context died with pool SIGTERM')

    const token = readTrim(dirs.tokenFile)
    const { c, res: h } = await connectHello(warm.socket, token, 'command', 'h-survive')

    check(h.ok === true && h.context.id === 'ctx-cleanup', 'context unusable after pool SIGTERM')
    let v = await c.request({ v: 1, id: 'v', op: 'view' })

    v = await c.request({ v: 1, id: 'open', op: 'open', path: 'k.txt', base_seq: v.seq })
    check(v.ok === true && v.view.buffer.text === 'keep\n', 'context state lost after pool SIGTERM')
    await c.close()
    await quitContext(warm, warm.pid)
    activated = null
    check(Fs.readFileSync(Path.join(dirs.work, 'k.txt'), 'utf8') === 'keep\n',
          'cleanup context modified work unexpectedly')

    // No leftover processes from this test's temp root.
    const leftovers = pidsWithCmdline(Path.join(tempRoot, 'cleanup'))

    check(leftovers.length === 0,
      'leaked processes referencing cleanup temp root: ' + leftovers.join(','))
    console.log('warm-check: PASS cleanup/no-leaks + context survives pool exit + memory/idle-CPU ' +
      JSON.stringify({ rssBytes: rssAggregate, idleCpuPct: +idleCpuPct.toFixed(3) }))
    return { rssBytes: rssAggregate, rssItems, idleCpuPct }
  }
  finally {
    if (activated) {
      try {
        await quitContext(activated.ctx, activated.pid)
      }
      catch {
        try {
          Process.kill(activated.pid, 'SIGKILL')
        }
        catch {
        }
      }
    }
    if (pool.exitInfo == null) {
      pool.kill('SIGKILL')
      await pool.waitExit().catch(() => {})
    }
  }
}

async function spawnColdContext(opts, stageFile) {
  const runtime = opts.runtime
  const socketPath = opts.socket
  const tokenPath = opts.tokenFile
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--work', opts.work,
    '--context-id', opts.contextId || 'ctx-metric',
    '--role', 'command',
    '--subscribe-queue', '4',
    '--response-queue', '64',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const env = { ...Process.env }

  if (stageFile) {
    Fs.writeFileSync(stageFile, '')
    env.TRICH_STAGE_FILE = stageFile
  }
  const t0Epoch = nowEpochMs()
  const t0 = nowMs()
  const child = spawn(binary, args, { stdio: [ 'ignore', 'ignore', 'pipe' ], env })
  const proc = {
    child,
    exitInfo: null,
    stderr: '',
    exitPromise: null,
  }

  child.stderr.setEncoding('utf8')
  child.stderr.on('data', c => { proc.stderr += c })
  proc.exitPromise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      proc.exitInfo = { code, signal }
      resolve(proc.exitInfo)
    })
  })
  const sock = await connectRaw(socketPath, 4000)
  const token = readTrim(tokenPath)
  const client = new SocketClientFromRaw(sock)
  const tSocket = nowMs()
  const tHelloEpoch = nowEpochMs()
  const helloStart = nowMs()
  const hello = await client.request({
    v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role: 'command', token,
  })
  const tHello = nowMs()
  const helloRtt = tHello - helloStart
  const viewStart = nowMs()
  const view = await client.request({ v: 1, id: 'v', op: 'view' })
  const tView = nowMs()
  const viewRtt = tView - viewStart
  const tViewEpoch = t0Epoch + (tView - t0)
  await client.request({ v: 1, id: 'q', op: 'quit' })
  client.destroy()
  const exit = await proc.exitPromise

  const stages = {}

  if (stageFile && Fs.existsSync(stageFile)) {
    for (const line of Fs.readFileSync(stageFile, 'utf8').split('\n')) {
      const parts = line.trim().split(' ')

      if (parts.length == 2)
        stages[ parts[ 0 ] ] = Number(parts[ 1 ]) / 1e6
    }
  }
  return {
    ok: !!(hello.ok && view.ok && exit.code === 0),
    first_view_ms: tView - t0,
    spawn_to_socket_ms: tSocket - t0,
    hello_rtt_ms: helloRtt,
    view_rtt_ms: viewRtt,
    spawn_to_hello_ms: tHello - t0,
    stages,
    t0Epoch,
    tViewEpoch,
    hello,
    view,
  }
}

class SocketClientFromRaw {
  constructor(sock) {
    this.sock = sock
    this.buf = ''
    this.waiters = []
    sock.setEncoding('utf8')
    sock.on('data', chunk => {
      this.buf += chunk
      for (;;) {
        const nl = this.buf.indexOf('\n')

        if (nl < 0)
          break
        const line = this.buf.slice(0, nl)

        this.buf = this.buf.slice(nl + 1)
        if (line.trim() == '')
          continue
        const w = this.waiters.shift()

        if (w)
          w(JSON.parse(line))
      }
    })
  }

  request(obj, timeoutMs = 4000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error('rpc timeout ' + obj.op)), timeoutMs)

      this.waiters.push(v => { clearTimeout(timer); resolve(v) })
      this.sock.write(JSON.stringify(obj) + '\n')
    })
  }

  destroy() {
    this.sock.destroy()
  }
}

function summarize(series) {
  const sorted = [ ...series ].sort((a, b) => a - b)

  return {
    median: rounded(median(sorted)),
    min: rounded(sorted[ 0 ]),
    max: rounded(sorted[ sorted.length - 1 ]),
    runs: series.map(rounded),
  }
}

async function measureStartups(tempRoot, key) {
  const runs = 5
  const metricsRoot = Path.join(tempRoot, 'metrics')

  Fs.mkdirSync(metricsRoot, { recursive: true })

  // --- cold clean runs (spawn -> socket connect -> hello -> first view) ---
  const cold = []
  const coldBreakdown = []

  for (let i = 0; i < runs; i++) {
    const dirs = makeContextDirs(metricsRoot, 'cold-' + i, { 'a.txt': 'alpha\n' })
    const r = await spawnColdContext({
      runtime: dirs.runtime, socket: dirs.socket, tokenFile: dirs.tokenFile,
      work: dirs.work, contextId: 'ctx-cold',
    })

    check(r.ok, 'cold metric run ' + i + ' failed')
    cold.push({
      first_view_ms: r.first_view_ms,
      spawn_to_socket_ms: r.spawn_to_socket_ms,
      hello_rtt_ms: r.hello_rtt_ms,
      view_rtt_ms: r.view_rtt_ms,
    })
  }
  for (let i = 0; i < runs; i++) {
    const dirs = makeContextDirs(metricsRoot, 'cold-b-' + i, { 'a.txt': 'alpha\n' })
    const stageFile = Path.join(dirs.base, 'stages.txt')
    const r = await spawnColdContext({
      runtime: dirs.runtime, socket: dirs.socket, tokenFile: dirs.tokenFile,
      work: dirs.work, contextId: 'ctx-cold-b',
    }, stageFile)

    check(r.ok, 'cold breakdown run ' + i + ' failed')
    const s = r.stages

    check(s.main && s.work && s.runtime_dir && s.token && s.socket && s.ready &&
          s.hello && s.view, 'cold breakdown stages missing: ' + JSON.stringify(r.stages))
    coldBreakdown.push({
      spawn_to_main_ms: s.main - r.t0Epoch,
      main_to_socket_ms: s.socket - s.main,
      spawn_to_socket_ms: s.socket - r.t0Epoch,
      socket_to_ready_ms: s.ready - s.socket,
      socket_to_hello_ms: s.hello - s.socket,
      hello_to_view_ms: s.view - s.hello,
      first_view_ms: r.tViewEpoch - r.t0Epoch,
      client_first_view_ms: r.first_view_ms,
      hello_rtt_ms: r.hello_rtt_ms,
      view_rtt_ms: r.view_rtt_ms,
    })
  }

  // --- warm runs from version-keyed standby pool (activation -> first view) ---
  const warmPoolDir = Path.join(metricsRoot, 'warm-pool')
  const warmPool = new PoolProc(warmPoolDir, 8, binary, 'metric-warm-pool')
  const warm = []

  try {
    await warmPool.waitReady(8, 8000)
    for (let i = 0; i <= runs; i++) {
      const dirs = makeContextDirs(metricsRoot, 'warm-' + i, { 'a.txt': 'alpha\n' })
      const conn = await openPoolConnection(warmPool.poolSock, 3000)
      const r = {
        v: 1,
        op: 'activate',
        build_key: key,
        wait_ms: 100,
        runtime_dir: dirs.runtime,
        work: dirs.work,
        context_id: 'ctx-warm-m',
        role: 'command',
        subscribe_queue: 4,
        response_queue: 64,
      }

      const t0 = nowMs()
      const act = await conn.request(r, 2500)
      const tAct = nowMs()

      conn.close()
      check(act.ok === true && act.mode === 'warm',
        'warm metric activate failed: ' + JSON.stringify(act))
      const sock = await connectRaw(act.socket, 2000)
      const token = readTrim(act.token_file)
      const client = new SocketClientFromRaw(sock)
      const tConnect = nowMs()
      const helloStart = nowMs()
      const hello = await client.request({
        v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token,
      })
      const tHello = nowMs()
      const viewStart = nowMs()
      const view = await client.request({ v: 1, id: 'v', op: 'view' })
      const tView = nowMs()

      check(hello.ok && view.ok, 'warm metric hello/view failed')
      await client.request({ v: 1, id: 'q', op: 'quit' })
      client.destroy()
      await waitPidGone(act.pid, 'warm metric context exit', 3000)
      if (i > 0) {
        warm.push({
          first_view_ms: tView - t0,
          activate_ms: tAct - t0,
          connect_ms: tConnect - tAct,
          hello_rtt_ms: tHello - helloStart,
          view_rtt_ms: tView - viewStart,
          post_activate_to_view_ms: tView - tAct,
        })
      }
      await warmPool.waitIdle(8, 4000)
    }
  }
  finally {
    if (warmPool.exitInfo == null) {
      warmPool.kill('SIGTERM')
      await warmPool.waitExit().catch(() => {})
    }
  }

  // --- restore runs (cold spawn + restore file -> first restored frame) ---
  const restoreRoot = Path.join(metricsRoot, 'restore')
  const setupDirs = makeContextDirs(restoreRoot, 'setup', { 'notes.txt': 'hello\n' })

  Fs.mkdirSync(setupDirs.runtime, { recursive: true, mode: 0o700 })
  const restorePath = Path.join(restoreRoot, 'restore.json')
  {
    const child = spawn(binary, [
      '--service', 'socket', '--runtime-dir', setupDirs.runtime,
      '--work', setupDirs.work, '--context-id', 'ctx-restore-metric',
      '--role', 'command', '--restore-file', restorePath,
    ], { stdio: [ 'ignore', 'ignore', 'pipe' ] })
    const exitP = new Promise(resolve => child.on('close', (code, signal) => resolve({ code, signal })))

    const sock = await connectRaw(setupDirs.socket, 4000)
    const client = new SocketClientFromRaw(sock)
    const token = readTrim(setupDirs.tokenFile)
    const h = await client.request({
      v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'command', token,
    })

    check(h.ok, 'restore setup hello failed')
    let r = await client.request({
      v: 1, id: 'o', op: 'open', path: 'notes.txt', base_seq: 0,
    })

    check(r.ok, 'restore setup open failed')
    r = await client.request({
      v: 1, id: 't', op: 'apply', event: [ 'type', 'X' ], base_seq: r.seq,
    })
    check(r.ok, 'restore setup type failed')
    r = await client.request({ v: 1, id: 'rs', op: 'restore-save' })

    check(r.ok === true && r.saved === true || r.ok === true, 'restore setup save failed: ' +
      JSON.stringify(r))
    await client.request({ v: 1, id: 'q', op: 'quit' })
    client.destroy()
    const ex = await exitP

    check(ex.code === 0, 'restore setup exit code ' + JSON.stringify(ex))
    check(Fs.existsSync(restorePath) && modeOf(restorePath) === 0o600,
      'restore file missing/mode')
    check(Fs.readFileSync(restorePath, 'utf8').includes(token) === false,
      'token leaked into restore file')
  }

  const restore = []

  for (let i = 0; i < runs; i++) {
    const dirs = makeContextDirs(restoreRoot, 'restore-' + i, { 'notes.txt': 'hello\n' })
    const r = await spawnColdContext({
      runtime: dirs.runtime, socket: dirs.socket, tokenFile: dirs.tokenFile,
      work: dirs.work, contextId: 'ctx-restore-metric', restoreFile: restorePath,
    })

    check(r.ok, 'restore metric run ' + i + ' failed')
    check(r.view.view.buffer && r.view.view.buffer.text === 'Xhello\n' &&
          r.view.view.buffer.modified === true,
          'restore metric view not restored: ' + JSON.stringify(r.view.view.buffer))
    restore.push({
      first_view_ms: r.first_view_ms,
      spawn_to_socket_ms: r.spawn_to_socket_ms,
      hello_rtt_ms: r.hello_rtt_ms,
      view_rtt_ms: r.view_rtt_ms,
    })
  }

  const coldSummary = {
    first_view_ms: summarize(cold.map(x => x.first_view_ms)),
    spawn_to_socket_ms: summarize(cold.map(x => x.spawn_to_socket_ms)),
    hello_rtt_ms: summarize(cold.map(x => x.hello_rtt_ms)),
    view_rtt_ms: summarize(cold.map(x => x.view_rtt_ms)),
  }
  const breakdownSummary = {}

  for (const k of [ 'spawn_to_main_ms', 'main_to_socket_ms', 'spawn_to_socket_ms',
                    'socket_to_ready_ms', 'socket_to_hello_ms', 'hello_to_view_ms',
                    'first_view_ms', 'client_first_view_ms', 'hello_rtt_ms', 'view_rtt_ms' ])
    breakdownSummary[ k ] = summarize(coldBreakdown.map(x => x[ k ]))
  const warmSummary = {
    first_view_ms: summarize(warm.map(x => x.first_view_ms)),
    activate_ms: summarize(warm.map(x => x.activate_ms)),
    connect_ms: summarize(warm.map(x => x.connect_ms)),
    hello_rtt_ms: summarize(warm.map(x => x.hello_rtt_ms)),
    view_rtt_ms: summarize(warm.map(x => x.view_rtt_ms)),
    post_activate_to_view_ms: summarize(warm.map(x => x.post_activate_to_view_ms)),
  }
  const restoreSummary = {
    first_view_ms: summarize(restore.map(x => x.first_view_ms)),
    spawn_to_socket_ms: summarize(restore.map(x => x.spawn_to_socket_ms)),
    hello_rtt_ms: summarize(restore.map(x => x.hello_rtt_ms)),
    view_rtt_ms: summarize(restore.map(x => x.view_rtt_ms)),
  }

  const loadFactor = hostLoadFactor()
  const warmMedianLimit = rounded(15 * loadFactor)
  const warmMaxLimit = rounded(25 * loadFactor)
  const restoreMedianLimit = rounded(100 * loadFactor)

  check(warmSummary.first_view_ms.median <= warmMedianLimit,
    'warm median first_view ' + warmSummary.first_view_ms.median + 'ms exceeds ' +
    warmMedianLimit + 'ms (load factor ' + rounded(loadFactor) + ')')
  check(warmSummary.first_view_ms.max <= warmMaxLimit,
    'warm max first_view ' + warmSummary.first_view_ms.max + 'ms exceeds ' +
    warmMaxLimit + 'ms (load factor ' + rounded(loadFactor) + ')')
  check(restoreSummary.first_view_ms.median <= restoreMedianLimit,
    'restore median first_frame ' + restoreSummary.first_view_ms.median + 'ms exceeds ' +
    restoreMedianLimit + 'ms (load factor ' + rounded(loadFactor) + ')')
  console.log('warm-check: metrics runs=' + runs + ' ' + JSON.stringify({
    definition: 'cold: spawn->socket connect+hello+first view; warm: pool activate->context socket connect+hello+first view; restore: spawn with restore-file->socket connect+hello+first restored view',
    cold: coldSummary,
    cold_breakdown: breakdownSummary,
    warm: warmSummary,
    restore: restoreSummary,
  }))
  return {
    runs,
    cold: coldSummary,
    cold_breakdown: breakdownSummary,
    warm: warmSummary,
    restore: restoreSummary,
  }
}

async function testHostLoadWarm(tempRoot, key) {
  const poolDir = Path.join(tempRoot, 'load-pool')
  const pool = new PoolProc(poolDir, 4, binary, 'load-pool')
  const jobs = []

  try {
    await pool.waitReady(4)
    const jobMs = 650
    const script = `
      const end = Date.now() + ${jobMs}
      const buffers = []
      while (Date.now() < end) {
        let x = 0
        for (let i = 0; i < 200000; i++) x += i
        if (buffers.length < 64) buffers.push(Buffer.alloc(128 * 1024))
      }
    `
    for (let i = 0; i < 3; i++) {
      const child = spawn('nice', [ '-n', '10', Process.execPath, '-e', script ], { stdio: 'ignore' })
      const done = new Promise(resolve => child.on('close', resolve))

      jobs.push({ child, done, exit: null })
      done.then(code => { jobs[ i ].exit = code })
    }
    await sleep(60)
    const samples = []

    for (let i = 0; i < 2; i++) {
      const dirs = makeContextDirs(tempRoot, 'load-ctx-' + i, { 'l.txt': 'load\n' })
      const conn = await openPoolConnection(pool.poolSock, 3000)
      const t0 = nowMs()
      const act = await conn.request({
        v: 1, op: 'activate', build_key: key, wait_ms: 100,
        runtime_dir: dirs.runtime, work: dirs.work,
        context_id: 'ctx-load-' + i, role: 'command',
        subscribe_queue: 4, response_queue: 64,
      }, 2500)

      conn.close()
      check(act.ok === true && act.mode === 'warm',
        'warm activation under host load failed: ' + JSON.stringify(act))
      const sock = await connectRaw(act.socket, 2000)
      const token = readTrim(act.token_file)
      const client = new SocketClientFromRaw(sock)
      const h = await client.request({
        v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token,
      })
      const v = await client.request({ v: 1, id: 'v', op: 'view' })
      const tView = nowMs()

      check(h.ok && v.ok, 'warm hello/view under host load failed')
      samples.push(tView - t0)
      await client.request({ v: 1, id: 'q', op: 'quit' })
      client.destroy()
      await waitPidGone(act.pid, 'load context exit', 3000)
    }
    // The synthetic jobs are niced and may wait for an available CPU slice on
    // a busy host; waiting for them is cleanup, not a latency assertion.
    const remaining = await raceTimeout(
      Promise.all(jobs.map(j => j.done)).then(() => 0), 15000, 1)

    for (const j of jobs) {
      if (j.exit == null)
        j.child.kill('SIGKILL')
    }
    check(remaining === 0, 'synthetic host-load jobs did not finish')
    const summary = summarize(samples)
    const loadFactor = hostLoadFactor()
    const loadMaxLimit = rounded(25 * loadFactor)

    check(summary.max <= loadMaxLimit,
      'warm max under 3-job host load ' + summary.max + 'ms exceeds ' +
      loadMaxLimit + 'ms (load factor ' + rounded(loadFactor) + ')')
    console.log('warm-check: PASS 3-job host-load warm activation ' +
      JSON.stringify({ jobs: 3, warm_under_load_ms: summary }))
    return { jobs: 3, warm_under_load_ms: summary }
  }
  finally {
    for (const j of jobs) {
      if (j.exit == null) {
        try {
          j.child.kill('SIGKILL')
        }
        catch {
        }
      }
    }
    if (pool.exitInfo == null) {
      pool.kill('SIGTERM')
      await pool.waitExit().catch(() => {})
    }
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const key = getBuildKey(binary)

  check(goodBuildKey(key),
    'binary build_key is ' + key + ' (dev/unkeyed); build via wrapper/Makefile for warm tests')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-warm-check-'))
  const t0 = nowMs()

  try {
    const poolDir = Path.join(tempRoot, 'iso-pool')
    const livePoolDir = Path.join(tempRoot, 'live-pool')
    const livePool = new PoolProc(livePoolDir, 2, binary, 'live-pool')
    let metrics

    try {
      await livePool.waitReady(2)
      await testWarmActivationAndIsolation(tempRoot, poolDir, key)
      await testPoolEmptyFailureFallback(tempRoot, key)
      const cleanup = await testCleanupIndependenceAndMemory(tempRoot, key)
      await testVersionKeyAndFallback(tempRoot, livePoolDir, key)
      metrics = await measureStartups(tempRoot, key)
      const hostLoad = await testHostLoadWarm(tempRoot, key)

      metrics.memory = cleanup
      metrics.host_load = hostLoad
      console.log('warm-check: metrics v2 ' + JSON.stringify({
        memory_rss_bytes: cleanup.rssBytes,
        idle_cpu_pct: cleanup.idleCpuPct,
        host_load_jobs: hostLoad.jobs,
        warm_under_load_median_ms: hostLoad.warm_under_load_ms.median,
        warm_under_load_max_ms: hostLoad.warm_under_load_ms.max,
        runs: metrics.runs,
        cold_median_ms: metrics.cold.first_view_ms.median,
        cold_max_ms: metrics.cold.first_view_ms.max,
        warm_median_ms: metrics.warm.first_view_ms.median,
        warm_max_ms: metrics.warm.first_view_ms.max,
        restore_median_ms: metrics.restore.first_view_ms.median,
        restore_max_ms: metrics.restore.first_view_ms.max,
      }))
    }
    finally {
      if (livePool.exitInfo == null) {
        livePool.kill('SIGTERM')
        await livePool.waitExit().catch(() => {})
      }
    }
    const leftovers = pidsWithCmdline(tempRoot)

    check(leftovers.length === 0,
      'leaked processes after warm-check: ' + leftovers.join(','))
    console.log('warm-check: PASS all M3-T4 warm standby/isolation/fallback/cleanup/metrics checks in ' +
      Math.round(nowMs() - t0) + 'ms')
  }
  finally {
    if (!Process.env.TRICH_KEEP_WARM)
      Fs.rmSync(tempRoot, { recursive: true, force: true })
    else
      console.log('warm-check: kept temp root ' + tempRoot)
  }
}

try {
  await main()
}
catch (err) {
  console.error('warm-check: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
