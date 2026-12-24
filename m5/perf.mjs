#!/usr/bin/env node

// M5-T4 standalone cold/warm/restore performance regression (5 runs each).
//
// Uses the existing Go context service helpers (logic-go/warm-launch.mjs) and
// the agent-cli socket session library, loads the deterministic M5 cockpit
// fixture (main + subagent lane, multi-hunk edit diff, tool errors, pending
// permission + form question), and reports cold/warm/restore separately per
// D9/D12. Writes a deterministic summary (plus per-run samples) to
// out/m5/perf.json and exits nonzero when a budget is exceeded.
//
// Budgets (M5-T4 card / D12):
//   cold   first frame <= 100 ms median, usable agent context <= 2000 ms,
//          open/edit/save <= 500 ms
//   warm   first frame <= 15 ms median and <= 25 ms max, usable agent context
//          <= 2000 ms, open/edit/save <= 500 ms
//   restore first frame <= 100 ms median, full agent reattach <= 2000 ms,
//          usable agent context <= 2000 ms, open/edit/save <= 500 ms

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { ContextSession } from '../agent-cli/context-session.mjs'
import {
  defaultBinary, getBuildKey, launchContext, openPoolConnection, poolRequest,
  poolSocketPath,
} from '../logic-go/warm-launch.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(here, '..')
const logicDir = Path.join(repoRoot, 'logic-go')
const binary = Path.resolve(Process.env.TRICH_M5_BIN || defaultBinary)
const fixture = Path.join(here, 'fixtures', 'm5-cockpit.events.jsonl')
const outPath = Path.join(repoRoot, 'out', 'm5', 'perf.json')

function check(cond, message) {
  if (!cond)
    throw new Error(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint()) / 1e6
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function median(values) {
  const sorted = [ ...values ].sort((a, b) => a - b)
  const mid = Math.floor(sorted.length / 2)

  return sorted.length % 2 ? sorted[ mid ] : (sorted[ mid - 1 ] + sorted[ mid ]) / 2
}

function round(n) {
  return +n.toFixed(3)
}

async function waitUntil(fn, description, timeoutMs = 6000, intervalMs = 10) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    let v

    try {
      v = await fn()
    }
    catch {
      v = false
    }
    if (v)
      return v
    if (Date.now() >= deadline)
      throw new Error('timed out waiting for ' + description)
    await sleep(intervalMs)
  }
}

function findSessionView(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
                              v.external.session_id === sessionId) || null
}

function findEditable(view, name) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
                              v.buffer.name === name) || null
}

function checkFixtureView(view, label) {
  const main = findSessionView(view, 'ses_main')
  const sub = findSessionView(view, 'ses_sub')

  check(main && sub, label + ' missing Code main/subagent views')
  const patch = main.external.parts.find(p => p.id == 'call_patch')
  const err = main.external.parts.find(p => p.id == 'call_error')

  check(patch && patch.status == 'completed' && Array.isArray(patch.diff) &&
        patch.diff.length == 11 && patch.diff.some(d => d.kind == 'add') &&
        patch.diff.some(d => d.kind == 'del'),
        label + ' missing multi-hunk edit diff part')
  check(err && err.status == 'error' && err.error,
        label + ' missing tool error part')
  check(main.external.pending_permission &&
        main.external.pending_permission.id == 'perm_1' &&
        main.external.pending_question &&
        main.external.pending_question.id == 'form_1',
        label + ' missing pending permission/form question')
  check(sub.external.parts.some(p => p.id == 'call_sub_err' &&
        p.status == 'error'), label + ' missing subagent tool error')
}

async function readView(c, label) {
  const r = await c.request({ v: 1, op: 'view' })

  check(r.ok === true, label + ' view failed: ' + JSON.stringify(r).slice(0, 300))
  return r
}

class ServiceProc {
  constructor(args, env) {
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, args, { env, stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.proc.stdout.setEncoding('utf8')
    this.proc.stderr.setEncoding('utf8')
    this.proc.stdout.on('data', d => { this.stdout += d })
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }
  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.proc.kill(signal)
  }
  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    const t = setTimeout(() => {
      if (this.exitInfo == null)
        this.proc.kill('SIGKILL')
    }, timeoutMs)
    const r = await this.exitPromise

    clearTimeout(t)
    return r
  }
}

async function startService(opts) {
  const args = [
    '--service', 'socket', '--runtime-dir', opts.runtimeDir,
    '--work', opts.work, '--context-id', opts.contextId || 'ctx-m5',
    '--role', 'command', '--subscribe-queue', '16', '--response-queue', '64',
  ]

  if (opts.fixture)
    args.push('--opencode-fixture', opts.fixture)
  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  const svc = new ServiceProc(args, { ...Process.env, ...(opts.env || {}) })
  const socketPath = Path.join(opts.runtimeDir, 'context.sock')
  const tokenPath = Path.join(opts.runtimeDir, 'token')

  try {
    await waitUntil(() => Fs.existsSync(socketPath) && Fs.existsSync(tokenPath),
      'service socket/token', 6000, 10)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw new Error(err.message + ' stderr=' + svc.stderr.trim().slice(0, 500))
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  const c = new ContextSession({ socket: socketPath, token, role: 'command', timeoutMs: 10000 })

  await c.ready()
  const hello = await c.request({
    v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role: 'command', token,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { svc, c, socketPath, tokenPath, token }
}

async function quitService(handle) {
  const q = await handle.c.request({ v: 1, op: 'quit' })

  check(q.ok === true, 'quit failed: ' + JSON.stringify(q).slice(0, 200))
  await handle.c.close()
  const ex = await handle.svc.waitExit()

  check(ex.code === 0, 'service quit exit ' + JSON.stringify(ex))
}

class PoolProc {
  constructor(poolDir, size) {
    this.poolDir = poolDir
    this.poolSock = poolSocketPath(poolDir)
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, [
      '--service', 'pool', '--pool-dir', poolDir, '--pool-size', String(size),
    ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.proc.stdout.setEncoding('utf8')
    this.proc.stderr.setEncoding('utf8')
    this.proc.stdout.on('data', d => { this.stdout += d })
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }
  async waitReady(size, timeoutMs = 5000) {
    await waitUntil(() => Fs.existsSync(this.poolSock), 'warm pool socket', timeoutMs, 10)
    return await waitUntil(async () => {
      if (this.exitInfo != null)
        throw new Error('warm pool exited early code=' + this.exitInfo.code +
          ' stderr=' + this.stderr.trim())
      const st = await poolRequest(this.poolSock, { op: 'status' }, 2000)

      return st.ok === true && st.idle >= size && st.spawning == 0 ? st : false
    }, 'warm pool idle=' + size, timeoutMs, 10)
  }
  async stop() {
    if (this.exitInfo)
      return this.exitInfo
    try {
      await poolRequest(this.poolSock, { op: 'shutdown', reason: 'm5-perf-done' }, 1000)
    }
    catch {
      try { this.proc.kill('SIGTERM') } catch {}
    }
    const t = setTimeout(() => {
      if (this.exitInfo == null)
        this.proc.kill('SIGKILL')
    }, 3000)
    const r = await this.exitPromise

    clearTimeout(t)
    return r
  }
}

function waitPidGone(pid, timeoutMs = 4000) {
  return waitUntil(() => {
    try {
      Process.kill(pid, 0)
      return false
    }
    catch {
      return true
    }
  }, 'context pid ' + pid + ' exit', timeoutMs, 5)
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n\n' +
    'func format() {\n\treturn "old"\n}\n', 'utf8')
}

async function measureColdOrWarm(tempRoot, mode, runs, pool) {
  const samples = []
  const root = Path.join(tempRoot, 'metrics-' + mode)
  const total = mode == 'warm' ? runs + 1 : runs

  Fs.mkdirSync(root, { recursive: true })
  for (let i = 0; i < total; i++) {
    if (mode == 'warm') {
      const st = await pool.waitReady(8, 6000)

      check(st.idle >= 8, 'warm pool not replenished before run ' + i)
    }
    const dir = Path.join(root, 'run' + i)
    const runtime = Path.join(dir, 'runtime')
    const work = Path.join(dir, 'work')

    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    writeWork(work)
    const contextId = 'ctx-m5-perf-' + mode + '-' + i
    let t0
    let launched

    if (mode == 'warm') {
      const conn = await openPoolConnection(pool.poolSock, 3000)

      t0 = nowMs()
      try {
        const resp = await conn.request({
          v: 1, op: 'activate', build_key: getBuildKey(binary), wait_ms: 100,
          runtime_dir: runtime, context_id: contextId, role: 'command',
          subscribe_queue: 16, response_queue: 64, work,
          opencode_fixture: fixture,
        }, 2500)

        check(resp.ok === true && resp.mode === 'warm',
          'warm run ' + i + ' activation failed: ' + JSON.stringify(resp))
        launched = { ...resp, ok: true, mode: 'warm' }
      }
      finally {
        conn.close()
      }
    }
    else {
      t0 = nowMs()
      launched = await launchContext({
        binary, poolDir: Path.join(tempRoot, 'no-pool-' + mode),
        runtimeDir: runtime, work, contextId, role: 'command',
        fixture, queueBound: 16, responseQueue: 64,
      })
      check(launched.ok === true && launched.mode === 'cold',
        'cold run ' + i + ' launch failed/used warm: ' + JSON.stringify(launched))
    }
    await waitUntil(() => Fs.existsSync(launched.token_file), mode + ' token file', 3000, 5)
    const token = Fs.readFileSync(launched.token_file, 'utf8').trim()
    const c = new ContextSession({ socket: launched.socket, token, role: 'command', timeoutMs: 10000 })
    let quit = false

    try {
      await c.ready()
      const hello = await c.request({
        v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token,
      })

      check(hello.ok === true, mode + ' hello failed')
      const v = await readView(c, mode)

      checkFixtureView(v.view, mode + ' first frame')
      const firstFrameMs = nowMs() - t0
      const steer = await c.request({
        v: 1, op: 'code-steer', session: 'ses_main',
        text: 'metric steer', base_seq: v.seq,
      })

      check(steer.ok === true &&
        findSessionView(steer.view, 'ses_main').external.prompt.queued.some(p => p.text == 'metric steer'),
        mode + ' usable agent context steer failed: ' + JSON.stringify(steer).slice(0, 300))
      const usableAgentContextMs = nowMs() - t0
      const tFile = nowMs()
      const open = await c.request({
        v: 1, op: 'open-file', path: 'parser.go', line: 2, col: 1, base_seq: steer.seq,
      })

      check(open.ok === true, mode + ' open-file failed')
      const edit = await c.request({
        v: 1, op: 'apply', event: [ 'type', '// m5 perf\n' ], base_seq: open.seq,
      })

      check(edit.ok === true, mode + ' edit failed')
      const save = await c.request({ v: 1, op: 'save', base_seq: edit.seq })

      check(save.ok === true, mode + ' save failed')
      const openEditFileMs = nowMs() - tFile

      check(Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').includes('// m5 perf'),
        mode + ' edit/save did not write workspace file')
      const q = await c.request({ v: 1, op: 'quit' })

      check(q.ok === true, mode + ' quit failed')
      quit = true
      await c.close()
      await waitPidGone(launched.pid)
      if (mode != 'warm' || i > 0) {
        samples.push({
          first_frame_ms: round(firstFrameMs),
          usable_agent_context_ms: round(usableAgentContextMs),
          open_edit_file_ms: round(openEditFileMs),
        })
      }
    }
    finally {
      if (!quit) {
        try { await c.request({ v: 1, op: 'quit' }) } catch {}
      }
      await c.close().catch(() => {})
      if (!quit) {
        try { Process.kill(launched.pid, 'SIGKILL') } catch {}
      }
    }
  }
  return samples
}

async function buildBaseRestore(tempRoot) {
  const root = Path.join(tempRoot, 'restore-base')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  writeWork(work)
  const savedPath = Path.join(root, 'restore.json')
  const svc = await startService({
    runtimeDir: runtime, work, contextId: 'ctx-m5-restore-base',
    fixture, restoreFile: savedPath,
  })

  try {
    const v = await readView(svc.c, 'restore-base')

    checkFixtureView(v.view, 'restore-base')
    const open = await svc.c.request({
      v: 1, op: 'open-file', path: 'parser.go', line: 2, col: 1, base_seq: v.seq,
    })

    check(open.ok === true, 'restore base open-file failed')
    const edit = await svc.c.request({
      v: 1, op: 'apply', event: [ 'type', '// m5 restore base\n' ], base_seq: open.seq,
    })

    check(edit.ok === true, 'restore base edit failed')
    const save = await svc.c.request({ v: 1, op: 'save', base_seq: edit.seq })

    check(save.ok === true, 'restore base save failed')
    const rs = await svc.c.request({ v: 1, op: 'restore-save', base_seq: save.seq })

    check(rs.ok === true, 'restore base restore-save failed: ' + JSON.stringify(rs).slice(0, 300))
    check(Fs.existsSync(savedPath) && (Fs.statSync(savedPath).mode & 0o777) === 0o600,
      'restore base file missing or wrong mode')
    await quitService(svc)
    return savedPath
  }
  catch (err) {
    if (svc.svc.exitInfo == null) {
      svc.svc.kill('SIGKILL')
      await svc.svc.waitExit().catch(() => {})
    }
    throw err
  }
}

async function measureRestore(tempRoot, runs, baseRestorePath) {
  const samples = []
  const root = Path.join(tempRoot, 'metrics-restore')

  Fs.mkdirSync(root, { recursive: true })
  for (let i = 0; i < runs; i++) {
    const dir = Path.join(root, 'run' + i)
    const runtime = Path.join(dir, 'runtime')
    const work = Path.join(dir, 'work')
    const restorePath = Path.join(dir, 'restore.json')

    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n// m5 restore base\n\nfunc parse() {\n\treturn "bad"\n}\n\n' +
      'func format() {\n\treturn "old"\n}\n', 'utf8')
    Fs.copyFileSync(baseRestorePath, restorePath)
    const contextId = 'ctx-m5-restore-base'
    const t0 = nowMs()
    const launched = await launchContext({
      binary,
      poolDir: Path.join(tempRoot, 'no-pool-restore'),
      runtimeDir: runtime, work, contextId, role: 'command',
      fixture, queueBound: 16, responseQueue: 64,
      restoreFile: restorePath, reattachDelayMs: 150, reattachTimeoutMs: 2500,
    })

    check(launched.ok === true && launched.mode === 'cold',
      'restore metric launch failed/used warm: ' + JSON.stringify(launched))
    await waitUntil(() => Fs.existsSync(launched.token_file), 'restore token file', 3000, 5)
    const token = Fs.readFileSync(launched.token_file, 'utf8').trim()
    const c = new ContextSession({ socket: launched.socket, token, role: 'command', timeoutMs: 10000 })
    let quit = false

    try {
      await c.ready()
      const hello = await c.request({
        v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token,
      })

      check(hello.ok === true, 'restore hello failed')
      const first = await readView(c, 'restore first frame')
      const fm = findSessionView(first.view, 'ses_main')
      const fs = findSessionView(first.view, 'ses_sub')
      const fe = findEditable(first.view, 'parser.go')

      check(fe && fe.buffer.text.includes('// m5 restore base'),
        'restore first frame missing restored parser.go buffer')
      check(fm && fm.external.reattach === 'pending' &&
            fs && fs.external.reattach === 'pending',
            'restore first frame did not leave Code views pending')
      const firstFrameMs = nowMs() - t0

      const sub = await c.request({ v: 1, op: 'subscribe', since_seq: first.seq })

      check(sub.ok === true, 'restore subscribe failed')
      await waitUntil(async () => {
        const rv = await readView(c, 'restore wait')
        const m = findSessionView(rv.view, 'ses_main')
        const s = findSessionView(rv.view, 'ses_sub')

        if (!m || !s || m.external.reattach !== 'attached' ||
            s.external.reattach !== 'attached')
          return false
        const patch = m.external.parts.find(p => p.type === 'tool' &&
          p.id === 'call_patch' && p.status === 'completed')
        const err = m.external.parts.find(p => p.type === 'tool' &&
          p.id === 'call_error' && p.status === 'error')
        const subErr = s.external.parts.find(p => p.type === 'tool' &&
          p.id === 'call_sub_err' && p.status === 'error')
        return patch && Array.isArray(patch.diff) && patch.diff.length === 11 &&
          err && err.error && s.external.status === 'done' &&
          subErr && subErr.error &&
          s.external.parts.some(p => p.type === 'text' && p.text === 'Found 2 tests')
      }, 'restore async reattach + multi-hunk diff/tool-error/subagent state', 4000, 5)
      const fullReattachMs = nowMs() - t0
      const cur = await readView(c, 'restore post-reattach')
      const steer = await c.request({
        v: 1, op: 'code-steer', session: 'ses_main',
        text: 'restore metric steer', base_seq: cur.seq,
      })

      check(steer.ok === true, 'restore usable agent steer failed: ' + JSON.stringify(steer).slice(0, 300))
      const usableAgentContextMs = nowMs() - t0
      const tFile = nowMs()
      const open = await c.request({
        v: 1, op: 'open-file', path: 'parser.go', line: 2, col: 1, base_seq: steer.seq,
      })

      check(open.ok === true, 'restore open-file failed')
      const edit = await c.request({
        v: 1, op: 'apply', event: [ 'type', '// m5 restore perf\n' ], base_seq: open.seq,
      })

      check(edit.ok === true, 'restore edit failed')
      const save = await c.request({ v: 1, op: 'save', base_seq: edit.seq })

      check(save.ok === true, 'restore save failed')
      const openEditFileMs = nowMs() - tFile

      check(Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').includes('// m5 restore perf'),
        'restore edit/save did not write workspace file')
      const q = await c.request({ v: 1, op: 'quit' })

      check(q.ok === true, 'restore quit failed')
      quit = true
      await c.close()
      await waitPidGone(launched.pid)
      samples.push({
        first_frame_ms: round(firstFrameMs),
        full_reattach_ms: round(fullReattachMs),
        usable_agent_context_ms: round(usableAgentContextMs),
        open_edit_file_ms: round(openEditFileMs),
      })
    }
    finally {
      if (!quit) {
        try { await c.request({ v: 1, op: 'quit' }) } catch {}
      }
      await c.close().catch(() => {})
      if (!quit) {
        try { Process.kill(launched.pid, 'SIGKILL') } catch {}
      }
    }
  }
  return samples
}

function summarize(samples, keys) {
  const out = { runs: samples.length }

  for (const k of keys) {
    const vals = samples.map(s => s[ k ])

    out[ k ] = {
      median: round(median(vals)), min: round(Math.min(...vals)),
      max: round(Math.max(...vals)), runs: vals,
    }
  }
  return out
}

function enforceBudgets(modes) {
  const checks = []
  const add = (mode, metric, stat, limit) => {
    const v = modes[ mode ][ metric ][ stat ]

    checks.push({
      mode, metric, stat, value: v, limit,
      pass: v <= limit,
    })
  }

  add('cold', 'first_frame_ms', 'median', 100)
  add('cold', 'usable_agent_context_ms', 'median', 2000)
  add('cold', 'open_edit_file_ms', 'median', 500)
  add('warm', 'first_frame_ms', 'median', 15)
  add('warm', 'first_frame_ms', 'max', 25)
  add('warm', 'usable_agent_context_ms', 'median', 2000)
  add('warm', 'open_edit_file_ms', 'median', 500)
  add('restore', 'first_frame_ms', 'median', 100)
  add('restore', 'full_reattach_ms', 'median', 2000)
  add('restore', 'usable_agent_context_ms', 'median', 2000)
  add('restore', 'open_edit_file_ms', 'median', 500)
  return checks
}

function ensureBinary() {
  if (Fs.existsSync(binary))
    return
  const env = { ...Process.env }
  const goBinDir = '/home/matt/tools/m2/go/bin'

  if (Fs.existsSync(Path.join(goBinDir, 'go')) &&
      !(env.PATH || '').split(':').includes(goBinDir))
    env.PATH = goBinDir + ':' + (env.PATH || '')
  const r = spawnSync('make', [ '-C', logicDir, 'build' ], { encoding: 'utf8', env })

  if (r.status != 0)
    throw new Error('logic-go build failed: ' + (r.stderr || r.stdout || '').slice(0, 500))
}

async function main() {
  ensureBinary()
  check(Fs.existsSync(fixture), 'missing M5 fixture: ' + fixture)
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m5-perf-'))
  const runs = 5
  const poolDir = Path.join(tempRoot, 'warm-pool')
  const key = getBuildKey(binary)
  const pool = new PoolProc(poolDir, 8)
  const result = {
    fixture: 'm5/fixtures/m5-cockpit.events.jsonl',
    definitions: {
      first_frame_ms: 'launch/activation origin -> socket connect + hello + first view (M5 fixture main+subagent, diff, tool errors, permission/question)',
      usable_agent_context_ms: 'same origin -> Code main view visible/attached and a code-steer accepted',
      open_edit_file_ms: 'from usable agent context -> open-file + edit + save completed and workspace written',
      full_reattach_ms: 'restore origin -> async Code main/subagent reattached with multi-hunk diff/tool-error/subagent history restored',
    },
    budgets: {
      cold: { first_frame_ms_median: 100, usable_agent_context_ms_median: 2000, open_edit_file_ms_median: 500 },
      warm: { first_frame_ms_median: 15, first_frame_ms_max: 25, usable_agent_context_ms_median: 2000, open_edit_file_ms_median: 500 },
      restore: { first_frame_ms_median: 100, full_reattach_ms_median: 2000, usable_agent_context_ms_median: 2000, open_edit_file_ms_median: 500 },
    },
    runs: runs,
    modes: {},
    budget_checks: [],
    pass: false,
  }
  let baseRestore = null

  try {
    const st = await pool.waitReady(8, 8000)

    check(st.build_key === key, 'warm pool build key mismatch')
    const cold = await measureColdOrWarm(tempRoot, 'cold', runs, null)
    const warm = await measureColdOrWarm(tempRoot, 'warm', runs, pool)

    baseRestore = await buildBaseRestore(tempRoot)
    const restore = await measureRestore(tempRoot, runs, baseRestore)

    result.modes.cold = summarize(cold, [ 'first_frame_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ])
    result.modes.warm = summarize(warm, [ 'first_frame_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ])
    result.modes.restore = summarize(restore, [ 'first_frame_ms', 'full_reattach_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ])
    result.budget_checks = enforceBudgets(result.modes)
    result.pass = result.budget_checks.every(c => c.pass)
    Fs.mkdirSync(Path.dirname(outPath), { recursive: true })
    Fs.writeFileSync(outPath, JSON.stringify(result, null, 2) + '\n', 'utf8')
    console.log('m5-perf: wrote ' + outPath)
    for (const mode of [ 'cold', 'warm', 'restore' ]) {
      const m = result.modes[ mode ]
      const summary = { first_frame_ms: m.first_frame_ms.median,
        usable_agent_context_ms: m.usable_agent_context_ms.median,
        open_edit_file_ms: m.open_edit_file_ms.median }

      if (m.full_reattach_ms)
        summary.full_reattach_ms = m.full_reattach_ms.median
      console.log('m5-perf: ' + mode + ' ' + JSON.stringify(summary) +
        ' (first_frame max=' + m.first_frame_ms.max + ')')
    }
    const failed = result.budget_checks.filter(c => !c.pass)

    if (failed.length > 0) {
      for (const c of failed)
        console.error('m5-perf: BUDGET FAIL ' + c.mode + ' ' + c.metric + ' ' +
          c.stat + '=' + c.value + ' > ' + c.limit)
      throw new Error(failed.length + ' budget check(s) failed')
    }
    console.log('m5-perf: PASS all cold/warm/restore budgets (5 runs each, D9/D12 separate)')
  }
  finally {
    await pool.stop().catch(() => {})
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('m5-perf: FAIL ' + String(err && (err.stack || err.message) || err))
  Process.exit(1)
})
