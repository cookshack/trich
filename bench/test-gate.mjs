#!/usr/bin/env node

// Unified fast/full test-gate orchestrator (todo 091).
//
//   node bench/test-gate.mjs --fast [--json PATH]
//   node bench/test-gate.mjs --full [--json PATH]
//   node bench/test-gate.mjs --fast --list
//   node bench/test-gate.mjs --full --list
//
// Fast worker gate: documented subset (manifest host fast scripts, logic-go
// --fast 27/60, m5 --tier fast 4/11) scheduled concurrently under a fast-gate
// lock + shared heavy lock; full gate: all host scripts (including top-level),
// all 60 logic-go stages, and m5/check --skip-logic --skip-host (its two skipped
// stages are replaced by the orchestrator full logic/host stages, no silent
// skips) under one exclusive outer heavy lock. Every stage reports wall/CPU/
// peak RSS/status; child timing JSON summaries are embedded path-free and
// coverage counts are verified against test-tiers.json. Timing targets are
// reported informationally (no tight pass/fail wall-clock gate; opt-in
// regression comparison is perf-gate.mjs).

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import {
  discoverHost, discoverLogic, discoverM5, repoRootDir, readManifest,
  validateCoverage,
} from './test-tier-config.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const scriptPath = Url.fileURLToPath(import.meta.url)
const repoRoot = repoRootDir
const manifest = readManifest()
const helper = Path.join(repoRoot, 'bin', 'with-heavy-lock')
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const PAGE_SIZE = 4096
const TICK_MS = 10

function usage() {
  return `usage: test-gate.mjs (--fast | --full) [options]

Modes:
  --fast                 documented worker subset (manifest fast host scripts,
                         logic-go/test.sh --fast, m5/check.mjs --tier fast)
  --full                 every existing test/assertion (all host feature +
                         top-level scripts, all 60 logic-go stages, full m5
                         stages with logic/host replaced by orchestrator stages)

Options:
  --json PATH            write trich-test-gate/v1 timing/status/coverage JSON
  --out-dir DIR          artifact/log directory (default: temp under /tmp/opencode)
  --jobs N               total CPU slot budget (default 8; env TRICH_TEST_GATE_SLOTS)
  --host-jobs N          host runner jobs (fast default 5, full default 4; env HOST_TEST_JOBS/TRICH_HOST_TEST_JOBS)
  --logic-jobs N         logic-go jobs (default 3; env TRICH_LOGIC_TEST_JOBS)
  TRICH_M5_PERF_AFFINITY=CPULIST  optional Linux taskset pin for m5-perf only
  --stage-timeout SEC    safety timeout per orchestrator stage (default 1800; env TRICH_TEST_GATE_STAGE_TIMEOUT)
  --list                 print selected/skipped plan without locking or running
  --no-lock              explicit debug/isolated lock bypass (env TRICH_TEST_GATE_NO_LOCK=1)
  --keep-logs            keep temp log directory on success
  --verbose              echo child runner output live
  -h, --help             this message

Lock policy:
  full: single outer exclusive with-heavy-lock; nested runners inherit
        TRICH_HEAVY_LOCK_HELD=1 (no deadlock).
  fast: fast-gate lock (exclusive trich-fast-gate.lock serializes fast gates
        across worktrees) then shared with-heavy-lock --shared on the common
        heavy lock
        (excludes/waits for full exclusive runs; no OOM/distortion).
  lock_wait_ms is reported separately from stage/test time.
  Env overrides: TRICH_FAST_LOCK, TRICH_HEAVY_LOCK, TRICH_TEST_GATE_NO_LOCK,
  TRICH_TEST_GATE_SLOTS, TRICH_TEST_GATE_STAGE_TIMEOUT.`
}

function parseArgs(argv) {
  const opts = {
    mode: null, json: null, outDir: null, keepLogs: false, verbose: false,
    list: false, help: false, noLock: Process.env.TRICH_TEST_GATE_NO_LOCK == '1',
    slots: null, hostJobs: null, logicJobs: null, stageTimeoutS: null,
  }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    const next = (name) => {
      const v = argv[++i]
      if (v == null)
        throw new Error(a + ' needs a value')
      return v
    }
    if (a == '--help' || a == '-h') {
      opts.help = true
      continue
    }
    if (a == '--fast' || a == '--full') {
      const m = a.slice(2)
      if (opts.mode && opts.mode != m)
        throw new Error('--fast and --full are mutually exclusive')
      opts.mode = m
      continue
    }
    if (a == '--json') {
      opts.json = Path.resolve(next())
      continue
    }
    if (a.startsWith('--json=')) {
      opts.json = Path.resolve(a.slice('--json='.length))
      continue
    }
    if (a == '--out-dir') {
      opts.outDir = Path.resolve(next())
      continue
    }
    if (a.startsWith('--out-dir=')) {
      opts.outDir = Path.resolve(a.slice('--out-dir='.length))
      continue
    }
    if (a == '--jobs') {
      opts.slots = Number(next())
      continue
    }
    if (a.startsWith('--jobs=')) {
      opts.slots = Number(a.slice('--jobs='.length))
      continue
    }
    if (a == '--host-jobs') {
      opts.hostJobs = Number(next())
      continue
    }
    if (a.startsWith('--host-jobs=')) {
      opts.hostJobs = Number(a.slice('--host-jobs='.length))
      continue
    }
    if (a == '--logic-jobs') {
      opts.logicJobs = Number(next())
      continue
    }
    if (a.startsWith('--logic-jobs=')) {
      opts.logicJobs = Number(a.slice('--logic-jobs='.length))
      continue
    }
    if (a == '--stage-timeout') {
      opts.stageTimeoutS = Number(next())
      continue
    }
    if (a.startsWith('--stage-timeout=')) {
      opts.stageTimeoutS = Number(a.slice('--stage-timeout='.length))
      continue
    }
    if (a == '--list') {
      opts.list = true
      continue
    }
    if (a == '--no-lock') {
      opts.noLock = true
      continue
    }
    if (a == '--keep-logs') {
      opts.keepLogs = true
      continue
    }
    if (a == '--verbose') {
      opts.verbose = true
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  if (opts.help)
    return opts
  if (!opts.mode)
    throw new Error('explicit --fast or --full is required')
  const cpus = Math.max(1, typeof Os.availableParallelism == 'function' ? Os.availableParallelism() : Os.cpus().length)
  if (opts.slots == null) {
    const raw = opts.mode == 'fast'
      ? (Process.env.TRICH_TEST_GATE_SLOTS || String(Math.min(8, cpus)))
      : (Process.env.TRICH_TEST_GATE_SLOTS || String(Math.min(8, cpus)))
    opts.slots = Number(raw)
  }
  if (!Number.isInteger(opts.slots) || opts.slots < 1 || opts.slots > 32)
    throw new Error('--jobs/TRICH_TEST_GATE_SLOTS must be integer 1..32')
  const envHost = Process.env.HOST_TEST_JOBS || Process.env.TRICH_HOST_TEST_JOBS
  if (opts.hostJobs == null)
    opts.hostJobs = envHost ? Number(envHost) : (opts.mode == 'fast' ? 5 : 4)
  if (opts.logicJobs == null)
    opts.logicJobs = Process.env.TRICH_LOGIC_TEST_JOBS ? Number(Process.env.TRICH_LOGIC_TEST_JOBS) : 3
  if (!Number.isInteger(opts.hostJobs) || opts.hostJobs < 1 || opts.hostJobs > 8)
    throw new Error('--host-jobs must be integer 1..8')
  if (!Number.isInteger(opts.logicJobs) || opts.logicJobs < 1 || opts.logicJobs > 8)
    throw new Error('--logic-jobs must be integer 1..8')
  if (opts.stageTimeoutS == null)
    opts.stageTimeoutS = Number(Process.env.TRICH_TEST_GATE_STAGE_TIMEOUT || 1800)
  if (!Number.isFinite(opts.stageTimeoutS) || opts.stageTimeoutS <= 0)
    throw new Error('--stage-timeout must be positive seconds')
  return opts
}

function gitCommonDir() {
  const r = spawnSync('git', [ '-C', repoRoot, 'rev-parse', '--git-common-dir' ], { encoding: 'utf8' })
  if (r.status != 0)
    return Path.join(repoRoot, '.git')
  const p = (r.stdout || '').trim()
  return Path.isAbsolute(p) ? p : Path.resolve(repoRoot, p)
}

function acquireOuterLock(opts) {
  if (opts.noLock || (Process.env.TRICH_HEAVY_LOCK_HELD || '') == '1')
    return
  const outerStart = Process.env.TRICH_TEST_GATE_OUTER_START_MS || String(Date.now())
  let res
  if (opts.mode == 'fast') {
    const fastLock = Process.env.TRICH_FAST_LOCK ||
      Path.join(gitCommonDir(), 'trich-fast-gate.lock')
    Fs.mkdirSync(Path.dirname(fastLock), { recursive: true })
    res = spawnSync('flock', [ fastLock, helper, '--shared',
      Process.execPath, scriptPath, ...Process.argv.slice(2) ], {
      stdio: 'inherit',
      env: {
        ...Process.env,
        TRICH_TEST_GATE_OUTER_START_MS: outerStart,
        TRICH_TEST_GATE_LOCK_POLICY: 'fast:fast-gate-exclusive+heavy-shared',
      },
    })
  }
  else {
    res = spawnSync(helper, [ Process.execPath, scriptPath, ...Process.argv.slice(2) ], {
      stdio: 'inherit',
      env: {
        ...Process.env,
        TRICH_TEST_GATE_OUTER_START_MS: outerStart,
        TRICH_TEST_GATE_LOCK_POLICY: 'full:heavy-exclusive',
      },
    })
  }
  if (res.error) {
    console.error('test-gate: FAIL lock wrapper: ' + res.error.message)
    Process.exit(1)
  }
  Process.exit(res.status == null ? 1 : res.status)
}

function selectionPlan(mode) {
  const cov = validateCoverage(manifest, {
    host: discoverHost(repoRoot), logic: discoverLogic(repoRoot), m5: discoverM5(repoRoot),
  })
  const o = manifest.orchestrator[mode]
  const selected = {
    orchestrator: [ ...o.stages ],
    'logic-go': mode == 'fast' ? [ ...manifest.logic_go.fast_stages ] : manifest.logic_go.stages.map(s => s.seq),
    'host-wayland': mode == 'fast' ? [ ...manifest.host.fast_scripts ]
      : [ ...manifest.host.feature_scripts, ...manifest.host.toplevel_scripts ],
    m5: mode == 'fast' ? [ ...manifest.m5.fast_stages ]
      : manifest.m5.stages.map(s => s.name).filter(n => !o.m5_skips.includes(n)),
  }
  const skippedDetails = []
  for (const comp of [ 'logic-go', 'host-wayland', 'm5' ]) {
    for (const item of cov.skipped[mode][comp]) {
      let reason = 'documented fast subset'
      if (mode == 'full') {
        reason = comp == 'm5'
          ? 'replaced by orchestrator ' + (cov.full_replaced_m5_skips[item] || 'stage') + ' full stage'
          : 'full mode does not skip'
      }
      skippedDetails.push({ component: comp, item, reason })
    }
  }
  const skipped = {
    'logic-go': cov.skipped[mode]['logic-go'],
    'host-wayland': cov.skipped[mode]['host-wayland'],
    m5: cov.skipped[mode].m5,
  }
  return { cov, selected, skipped, skippedDetails }
}

function loadavgSample(when) {
  return { when, value: Os.loadavg().map(v => Math.round(v * 100) / 100) }
}

function sanitizeText(text) {
  if (typeof text != 'string')
    return ''
  let out = text.split(repoRoot).join('<repo>')
  out = out.replace(/file:\/\/\/(?:home|root|tmp|private|var)\/[^\s'"):]+/g, 'file://<path>')
  out = out.replace(/(^|[\s'"=(:])\/(?:home|root)\/[^\s'"):]+/g, '$1<home>')
  out = out.replace(/(^|[\s'"=(:])\/tmp\/[^\s'"):]+/g, '$1<tmp>')
  return out.trim()
}

function excerpt(text, limit = 4000) {
  const clean = sanitizeText(text)
  return clean.length > limit ? clean.slice(-limit) : clean
}

function readProcTable() {
  const table = new Map()
  let entries
  try {
    entries = Fs.readdirSync('/proc')
  }
  catch {
    return table
  }
  for (const name of entries) {
    if (!/^[0-9]+$/.test(name))
      continue
    let raw
    try {
      raw = Fs.readFileSync('/proc/' + name + '/stat', 'utf8')
    }
    catch {
      continue
    }
    const close = raw.lastIndexOf(')')
    if (close < 0)
      continue
    const rest = raw.slice(close + 2).trim().split(/\s+/)
    if (rest.length < 22)
      continue
    const ppid = Number(rest[1])
    const pgrp = Number(rest[2])
    const ticks = Number(rest[11]) + Number(rest[12])
    const rss = Number(rest[21]) * PAGE_SIZE
    if (!Number.isFinite(ticks) || !Number.isFinite(rss))
      continue
    table.set(Number(name), { ppid, pgrp, ticks, rss })
  }
  return table
}

function trackedPids(table, rootPid) {
  const children = new Map()
  for (const [ pid, p ] of table) {
    if (!children.has(p.ppid))
      children.set(p.ppid, [])
    children.get(p.ppid).push(pid)
  }
  const set = new Set()
  const queue = [ rootPid ]
  if (table.has(rootPid))
    set.add(rootPid)
  for (const [ pid, p ] of table) {
    if (p.pgrp === rootPid)
      set.add(pid)
  }
  while (queue.length) {
    const pid = queue.shift()
    for (const child of children.get(pid) || []) {
      if (!set.has(child)) {
        set.add(child)
        queue.push(child)
      }
    }
  }
  return set
}

function killGroup(pid, signal) {
  try {
    Process.kill(-pid, signal)
  }
  catch {
    try { Process.kill(pid, signal) } catch {}
  }
}

function runTracked(stage, env, logPath, opts) {
  return new Promise(resolve => {
    const started = Date.now()
    const fd = Fs.openSync(logPath, 'w')
    const child = spawn(stage.cmd, stage.args, {
      cwd: repoRoot,
      env,
      detached: true,
      stdio: [ 'ignore', 'pipe', 'pipe' ],
    })
    const rootPid = child.pid
    if (stage._pidHook)
      stage._pidHook(rootPid)
    const cpuByPid = new Map()
    let peakRss = 0
    let tail = ''
    let timedOut = false
    let killTimer = null
    let timeoutTimer = null
    let settled = false

    const sample = () => {
      if (!rootPid)
        return
      const table = readProcTable()
      const set = trackedPids(table, rootPid)
      let rss = 0
      for (const pid of set) {
        const p = table.get(pid)
        if (!p)
          continue
        cpuByPid.set(pid, p.ticks)
        rss += p.rss
      }
      if (rss > peakRss)
        peakRss = rss
    }
    const sampler = setInterval(sample, 100)

    const append = (buf, stream) => {
      const s = buf.toString('utf8')
      Fs.writeSync(fd, s)
      tail = (tail + s).slice(-40000)
      if (opts.verbose) {
        if (stream == 'out')
          Process.stdout.write(s)
        else
          Process.stderr.write(s)
      }
    }
    child.stdout.on('data', b => append(b, 'out'))
    child.stderr.on('data', b => append(b, 'err'))

    timeoutTimer = setTimeout(() => {
      timedOut = true
      killGroup(rootPid, 'SIGTERM')
      killTimer = setTimeout(() => killGroup(rootPid, 'SIGKILL'), 5000)
    }, Math.round(opts.stageTimeoutS * 1000))

    const finish = (code, signal, spawnError) => {
      if (settled)
        return
      settled = true
      sample()
      clearInterval(sampler)
      clearTimeout(timeoutTimer)
      if (killTimer)
        clearTimeout(killTimer)
      try { Fs.closeSync(fd) } catch {}
      const wall = Date.now() - started
      let cpuMs = 0
      for (const ticks of cpuByPid.values())
        cpuMs += ticks * TICK_MS
      let status = 'fail'
      if (timedOut)
        status = 'timeout'
      else if (!spawnError && code === 0 && !signal)
        status = 'pass'
      const out = {
        status,
        exit_code: code == null ? null : code,
        signal: signal || null,
        wall_ms: wall,
        cpu_ms: Math.round(cpuMs),
        peak_rss_bytes: Math.round(peakRss),
        timed_out: timedOut,
        tail,
        error: spawnError ? String(spawnError.message || spawnError) : null,
      }
      if (stage.onDone)
        stage.onDone(out)
      resolve(out)
    }
    child.on('error', err => finish(null, null, err))
    child.on('close', (code, signal) => finish(code, signal, null))
  })
}

function baseEnv() {
  const env = { ...Process.env, TRICH_HEAVY_LOCK_HELD: '1' }
  const goBinDir = '/home/matt/tools/m2/go/bin'
  if (Fs.existsSync(Path.join(goBinDir, 'go')) &&
      !(env.PATH || '').split(':').includes(goBinDir))
    env.PATH = goBinDir + ':' + (env.PATH || '')
  return env
}

function readJsonSafe(file) {
  try {
    return JSON.parse(Fs.readFileSync(file, 'utf8'))
  }
  catch {
    return null
  }
}

function logicSummary(data) {
  if (!data)
    return null
  return {
    schema: data.schema || null,
    mode: data.mode || null,
    jobs: data.jobs != null ? data.jobs : null,
    selected_count: data.selected_count != null ? data.selected_count : null,
    total_wall_ms: data.total_wall_ms != null ? data.total_wall_ms : null,
    counts: data.counts || null,
    stages: Array.isArray(data.stages) ? data.stages.map(s => ({
      id: s.id || s.name, name: s.name || s.id, status: s.status, wall_ms: s.wall_ms,
    })) : [],
    slowest: Array.isArray(data.slowest) ? data.slowest.map(s => ({
      id: s.id || s.name, name: s.name, wall_ms: s.wall_ms, status: s.status,
    })) : [],
  }
}

function hostSummary(data) {
  if (!data)
    return null
  return {
    schema: data.schema || null,
    fast: data.fast,
    with_toplevel: data.with_toplevel,
    jobs: data.jobs != null ? data.jobs : null,
    selected: data.selected != null ? data.selected : null,
    feature_selected: data.feature_selected != null ? data.feature_selected : null,
    toplevel_selected: data.toplevel_selected != null ? data.toplevel_selected : null,
    skipped: data.skipped != null ? data.skipped : null,
    total_wall_ms: data.total_wall_ms != null ? data.total_wall_ms : null,
    scripts: Array.isArray(data.scripts) ? data.scripts.map(s => ({
      name: s.name, kind: s.kind || 'feature', status: s.status, wall_ms: s.wall_ms,
      exit_code: s.exit_code == null ? null : s.exit_code,
    })) : [],
    slowest: Array.isArray(data.slowest) ? data.slowest : [],
  }
}

function m5Summary(data) {
  if (!data)
    return null
  return {
    schema: data.schema || null,
    tier: data.tier || data.mode || null,
    selected_count: data.selected_count != null ? data.selected_count : null,
    skipped_stages: Array.isArray(data.skipped_stages) ? data.skipped_stages : [],
    total_wall_ms: data.total_wall_ms != null ? data.total_wall_ms : null,
    counts: data.counts || null,
    stages: Array.isArray(data.stages) ? data.stages.map(s => ({
      name: s.name, status: s.status, wall_ms: s.wall_ms,
    })) : [],
    slowest: Array.isArray(data.slowest) ? data.slowest : [],
  }
}

function stageDefinitions(opts, tempRoot, plan) {
  const timeouts = opts.stageTimeoutS
  const hostArgs = [ Path.join(repoRoot, 'host-wayland', 'tests', 'run.sh') ]
  if (opts.mode == 'fast') {
    hostArgs.push('--fast')
    if (manifest.host.fast_with_toplevel)
      hostArgs.push('--with-toplevel')
  }
  else {
    hostArgs.push('--with-toplevel')
  }
  hostArgs.push('--jobs', String(opts.hostJobs), '--timeout', '120',
    '--json', Path.join(tempRoot, 'host.json'))
  const logicJson = Path.join(tempRoot, 'logic.json')
  const m5Json = Path.join(tempRoot, 'm5.json')
  const logicArgs = [ Path.join(repoRoot, 'logic-go', 'test.sh') ]
  if (opts.mode == 'fast')
    logicArgs.push('--fast')
  logicArgs.push('--jobs', String(opts.logicJobs), '--json', logicJson)
  const quietFile = opts.mode == 'full' ? Path.join(tempRoot, 'm5-quiet.ready') : null
  const m5Args = [ Path.join(repoRoot, 'm5', 'check.mjs') ]
  if (opts.mode == 'fast')
    m5Args.push('--tier', 'fast')
  else
    m5Args.push('--skip-logic', '--skip-host', '--defer-quiet-file', quietFile)
  m5Args.push('--json', m5Json)
  // Full m5 runs its non-timing stages after logic-go frees slots while
  // host-wayland is still waiting on its slow scripts, then waits for the
  // quiet-gate marker before the timing-sensitive budget stages. Weight 3
  // keeps it from starting before logic-go on the default 8-slot pool;
  // estimate 15000 sorts it after logic-go and before host.
  const m5Weight = opts.mode == 'fast' ? 1 : Math.min(3, opts.slots)
  const m5Estimate = opts.mode == 'fast' ? 2500 : 15000
  return {
    logicJson, hostJson: Path.join(tempRoot, 'host.json'), m5Json, quietFile,
    stages: [
      {
        name: 'logic-go', weight: opts.logicJobs,
        estimate_ms: opts.mode == 'fast' ? 9000 : 25000,
        cmd: 'bash', args: logicArgs,
        display: 'bash logic-go/test.sh ' +
          (opts.mode == 'fast' ? '--fast ' : '') + '--jobs ' + opts.logicJobs,
        timeout_ms: timeouts * 1000,
      },
      {
        name: 'host-wayland', weight: opts.hostJobs,
        estimate_ms: opts.mode == 'fast' ? 14000 : 180000,
        cmd: 'bash', args: hostArgs,
        display: 'bash host-wayland/tests/run.sh ' +
          (opts.mode == 'fast' ? '--fast ' : '--with-toplevel ') +
          '--jobs ' + opts.hostJobs,
        timeout_ms: timeouts * 1000,
      },
      {
        name: 'm5', weight: m5Weight,
        estimate_ms: m5Estimate,
        cmd: Process.execPath, args: m5Args,
        display: 'node m5/check.mjs ' +
          (opts.mode == 'fast' ? '--tier fast' : '--skip-logic --skip-host'),
        timeout_ms: timeouts * 1000,
      },
    ],
  }
}

async function runScheduler(opts, tempRoot, stages, base, logDir, quietFile) {
  const pending = stages.slice().sort((a, b) =>
    b.estimate_ms - a.estimate_ms || a.name.localeCompare(b.name))
  const active = new Map()
  const results = []
  let freeSlots = opts.slots
  let firstFailure = null
  let stopping = false

  const start = (stage) => {
    freeSlots -= stage.weight
    const logPath = Path.join(logDir, stage.name + '.log')
    const entry = { pid: null, promise: null }
    stage._pidHook = (pid) => { entry.pid = pid }
    const promise = runTracked(stage, base.env, logPath, opts).then(res => {
      freeSlots += stage.weight
      base.loadSamples.push(loadavgSample('after ' + stage.name))
      const rec = {
        name: stage.name, tier: opts.mode, status: res.status,
        exit_code: res.exit_code, wall_ms: res.wall_ms, cpu_ms: res.cpu_ms,
        peak_rss_bytes: res.peak_rss_bytes, timed_out: res.timed_out,
        command: sanitizeText(stage.display), log_file: null,
        _tail: res.tail, _error: res.error, _logPath: logPath, _logDir: logDir,
      }
      results.push(rec)
      active.delete(stage.name)
      if (quietFile &&
          (stage.name == 'host-wayland' || stage.name == 'logic-go') &&
          results.some(r => r.name == 'host-wayland') &&
          results.some(r => r.name == 'logic-go') &&
          !Fs.existsSync(quietFile)) {
        Fs.writeFileSync(quietFile, 'ready\n')
      }
      if (res.status != 'pass' && !firstFailure) {
        firstFailure = rec
        stopping = true
        for (const [ name, a ] of active) {
          if (name != stage.name && a.pid) {
            killGroup(a.pid, 'SIGTERM')
            setTimeout(() => killGroup(a.pid, 'SIGKILL'), 3000)
          }
        }
      }
    })
    entry.promise = promise
    active.set(stage.name, entry)
  }

  while (pending.length || active.size) {
    if (!stopping) {
      let started = true
      while (started && pending.length) {
        started = false
        for (let i = 0; i < pending.length; i++) {
          const st = pending[i]
          const weight = Math.min(st.weight, opts.slots)
          if (weight <= freeSlots) {
            pending.splice(i, 1)
            start(st)
            started = true
            break
          }
        }
      }
    }
    if (active.size == 0) {
      if (pending.length && stopping)
        break
      if (pending.length && freeSlots >= 1)
        continue
      break
    }
    await Promise.race([ ...active.values() ].map(a => a.promise))
    if (stopping) {
      // Give killed siblings a beat to settle, then wait for their promises.
      await Promise.allSettled([ ...active.values() ].map(a => a.promise))
      break
    }
  }
  for (const st of pending) {
    results.push({
      name: st.name, tier: opts.mode, status: 'cancelled',
      exit_code: null, wall_ms: 0, cpu_ms: 0, peak_rss_bytes: 0,
      timed_out: false, command: sanitizeText(st.display), log_file: null,
      _tail: '', _error: 'cancelled after earlier stage failure', _logPath: null,
    })
  }
  return { results, firstFailure }
}

function verifyComponentCoverage(opts, plan, components) {
  const errors = []
  const verified = {}
  const host = components.host_wayland
  const logic = components.logic_go
  const m5 = components.m5
  const expectHost = plan.selected['host-wayland'].slice().sort()
  if (!host) {
    errors.push('host-wayland child timing JSON missing')
  }
  else {
    const names = (host.scripts || []).map(s => s.name).sort()
    if (host.selected != names.length)
      errors.push('host selected=' + host.selected + ' rows=' + names.length)
    if (names.length != expectHost.length ||
        names.some((n, i) => n != expectHost[i]))
      errors.push('host selected scripts differ from manifest ' + opts.mode + ' selection')
    if (host.fast !== (opts.mode == 'fast'))
      errors.push('host fast flag mismatch')
    if (opts.mode == 'full' && host.with_toplevel !== true)
      errors.push('full host gate did not include top-level scripts')
    verified.host_selected = names.length
    for (const s of host.scripts || []) {
      if (s.status != 'pass')
        errors.push('host script ' + s.name + ' status=' + s.status)
    }
  }
  const expectLogic = plan.selected['logic-go'].slice().sort((a, b) => a - b)
  if (!logic) {
    errors.push('logic-go child timing JSON missing')
  }
  else {
    const rows = logic.stages || []
    if (rows.length != expectLogic.length)
      errors.push('logic-go rows=' + rows.length + ' expected=' + expectLogic.length)
    if (logic.mode != opts.mode)
      errors.push('logic-go mode=' + logic.mode + ' expected=' + opts.mode)
    if (logic.counts && logic.counts.total != rows.length)
      errors.push('logic-go counts.total mismatch')
    if (logic.counts && logic.counts.unrun != manifest.logic_go.counts.total - rows.length)
      errors.push('logic-go counts.unrun mismatch')
    verified.logic_selected = rows.length
    for (const s of rows)
      if (s.status != 'pass')
        errors.push('logic-go stage ' + (s.id || s.name) + ' status=' + s.status)
  }
  const expectM5 = plan.selected.m5.slice().sort()
  const expectM5Skip = plan.skipped.m5.slice().sort()
  if (!m5) {
    errors.push('m5 child timing JSON missing')
  }
  else {
    if (m5.tier != opts.mode)
      errors.push('m5 tier=' + m5.tier + ' expected=' + opts.mode)
    const stages = m5.stages || []
    const selected = stages.filter(s => s.status != 'skip').map(s => s.name).sort()
    const skipped = stages.filter(s => s.status == 'skip').map(s => s.name).sort()
    if (selected.length != expectM5.length || selected.some((n, i) => n != expectM5[i]))
      errors.push('m5 selected stages differ from manifest ' + opts.mode + ' selection')
    if (skipped.length != expectM5Skip.length || skipped.some((n, i) => n != expectM5Skip[i]))
      errors.push('m5 skipped stages differ from manifest expectations')
    if (m5.selected_count != selected.length)
      errors.push('m5 selected_count mismatch')
    verified.m5_selected = selected.length
    verified.m5_skipped = skipped.length
    for (const s of stages)
      if (s.status != 'pass' && s.status != 'skip')
        errors.push('m5 stage ' + s.name + ' status=' + s.status)
  }
  return { errors, verified }
}

function writeJson(file, data) {
  Fs.mkdirSync(Path.dirname(file), { recursive: true })
  Fs.writeFileSync(file, JSON.stringify(data, null, 2) + '\n')
}

function gitInfo() {
  const head = spawnSync('git', [ '-C', repoRoot, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })
  const status = spawnSync('git', [ '-C', repoRoot, 'status', '--porcelain' ], { encoding: 'utf8' })
  return {
    gitHead: head.status == 0 ? head.stdout.trim() : null,
    gitStatus: status.status == 0 && status.stdout.trim() ? 'dirty' : 'clean',
  }
}

function cpuAffinity() {
  try {
    const m = Fs.readFileSync('/proc/self/status', 'utf8').match(/^Cpus_allowed_list:\s*(.+)$/m)
    return m ? m[1].trim() : null
  }
  catch {
    return null
  }
}

async function main() {
  let opts
  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (err) {
    console.error('test-gate: ' + err.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  if (opts.list) {
    if (!opts.mode) {
      for (const mode of [ 'fast', 'full' ]) {
        const p = selectionPlan(mode)
        console.log(mode + ': selected=' + p.selected.orchestrator.join(',') +
          ' host=' + p.selected['host-wayland'].length + '/' + manifest.host.counts.full +
          ' logic=' + p.selected['logic-go'].length + '/' + manifest.logic_go.counts.total +
          ' m5=' + p.selected.m5.length + '/' + manifest.m5.counts.total +
          ' skipped=' + p.skippedDetails.length)
      }
      return 0
    }
    const p = selectionPlan(opts.mode)
    console.log(JSON.stringify({
      mode: opts.mode,
      coverage_ok: p.cov.ok,
      coverage_errors: p.cov.errors,
      counts: p.cov.counts,
      selected: p.selected,
      skipped: p.skipped,
      skipped_details: p.skippedDetails,
    }, null, 2))
    return p.cov.ok ? 0 : 1
  }

  acquireOuterLock(opts)

  const started = Date.now()
  const outerStart = Process.env.TRICH_TEST_GATE_OUTER_START_MS
  const lockWaitMs = outerStart ? Math.max(0, started - Number(outerStart)) : 0
  const lockPolicy = opts.noLock ? 'none:explicit-debug'
    : (Process.env.TRICH_TEST_GATE_LOCK_POLICY ||
       ((Process.env.TRICH_HEAVY_LOCK_HELD || '') == '1' ? 'inherited:heavy-lock-held' : 'unknown'))
  const loadSamples = [ loadavgSample('start') ]
  const plan = selectionPlan(opts.mode)
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-test-gate-'))
  const logDir = Path.join(tempRoot, 'logs')
  Fs.mkdirSync(logDir, { recursive: true })
  const base = { env: baseEnv(), loadSamples }
  const failures = []
  const stageResults = []
  const components = {}
  let coverage = plan.cov

  const jsonOut = {
    schema: 'trich-test-gate/v1',
    timestamp: new Date().toISOString(),
    mode: opts.mode,
    tier: opts.mode,
    ok: 0,
    failed_stage: null,
    meta: {
      timestamp: new Date().toISOString(),
      ...gitInfo(),
      hostname: Os.hostname(),
      platform: Process.platform,
      release: Os.release(),
      arch: Process.arch,
      cpus: Os.cpus().length,
      cpuAffinity: cpuAffinity(),
      node: Process.version,
      loadavgAtStart: loadSamples[0].value,
      loadavgAtEnd: null,
      loadavgSamples: loadSamples,
      capture_mode: 'test-gate',
      lock_policy: lockPolicy,
      lock_wait_ms: lockWaitMs,
      elapsed_ms: 0,
      slots: opts.slots,
      jobs: { host: opts.hostJobs, logic: opts.logicJobs },
      perfAffinity: String(Process.env.TRICH_M5_PERF_AFFINITY || '').trim() || null,
      budgets: {
        fast_target_wall_ms: manifest.tiers.fast.target_wall_ms,
        fast_stretch_wall_ms: manifest.tiers.fast.stretch_wall_ms,
        full_target_wall_ms: manifest.tiers.full.target_wall_ms,
        full_stretch_wall_ms: manifest.tiers.full.stretch_wall_ms,
      },
    },
    selected: plan.selected,
    skipped: plan.skipped,
    skipped_details: plan.skippedDetails,
    coverage: {
      schema: plan.cov.schema,
      ok: plan.cov.ok,
      errors: plan.cov.errors,
      counts: plan.cov.counts,
      verified_counts: {},
      full_replaced_m5_skips: plan.cov.full_replaced_m5_skips,
      parity_ok: false,
    },
    stages: [],
    components: {},
    failures,
    slowest: [],
  }

  const finalize = (exitCode) => {
    const elapsed = Date.now() - started
    const endLoad = loadavgSample('end')
    loadSamples.push(endLoad)
    jsonOut.meta.elapsed_ms = elapsed
    jsonOut.meta.loadavgAtEnd = endLoad.value
    jsonOut.meta.loadavgSamples = loadSamples
    jsonOut.meta.budget_met = opts.mode == 'fast'
      ? elapsed <= manifest.tiers.fast.target_wall_ms
      : elapsed <= manifest.tiers.full.target_wall_ms
    jsonOut.stages = stageResults.map(r => {
      const { _tail, _error, _logPath, _logDir, ...rest } = r
      if (_logPath && opts.keepLogs)
        rest.log_file = Path.relative(repoRoot, _logPath)
      return rest
    })
    jsonOut.slowest = jsonOut.stages.slice()
      .sort((a, b) => b.wall_ms - a.wall_ms || a.name.localeCompare(b.name))
      .slice(0, 5)
      .map(s => ({ name: s.name, wall_ms: s.wall_ms, status: s.status }))
    jsonOut.failures = failures
    jsonOut.components = components
    jsonOut.ok = exitCode == 0 ? 1 : 0
    jsonOut.failed_stage = firstFailed ? firstFailed.name : null
    if (opts.json)
      writeJson(opts.json, jsonOut)
  }

  let firstFailed = null
  let exitCode = 0
  try {
    if (!plan.cov.ok) {
      for (const e of plan.cov.errors) {
        failures.push({ stage: 'coverage', status: 'fail', message: e })
        console.error('test-gate: FAIL coverage: ' + e)
      }
      firstFailed = failures[0]
      exitCode = 1
    }
    else {
      // Build prerequisite (cached fast; real compile/build sanity).
      const buildStart = Date.now()
      const buildLog = Path.join(logDir, 'build.log')
      const buildStage = {
        name: 'build', weight: 1, estimate_ms: 2000,
        cmd: 'bash',
        args: [ '-c', 'make -C logic-go build && make -C host-wayland' ],
        display: 'make -C logic-go build && make -C host-wayland',
        timeout_ms: opts.stageTimeoutS * 1000,
      }
      const buildRes = await runTracked(buildStage, base.env, buildLog, opts)
      loadSamples.push(loadavgSample('after build'))
      const buildRec = {
        name: 'build', tier: opts.mode, status: buildRes.status,
        exit_code: buildRes.exit_code, wall_ms: buildRes.wall_ms,
        cpu_ms: buildRes.cpu_ms, peak_rss_bytes: buildRes.peak_rss_bytes,
        timed_out: buildRes.timed_out, command: sanitizeText(buildStage.display),
        log_file: null, _tail: buildRes.tail, _error: buildRes.error,
        _logPath: buildLog,
      }
      stageResults.push(buildRec)
      console.log('test-gate: ' + buildRec.status.toUpperCase() + ' build wall_ms=' +
        buildRec.wall_ms + ' cpu_ms=' + buildRec.cpu_ms)
      if (buildRes.status != 'pass') {
        firstFailed = buildRec
        failures.push({
          stage: 'build', status: buildRes.status,
          exit_code: buildRes.exit_code, wall_ms: buildRes.wall_ms,
          message: excerpt(buildRes.tail || buildRes.error || 'build failed'),
        })
        exitCode = 1
      }
      else {
        const defs = stageDefinitions(opts, tempRoot, plan)
        for (const st of defs.stages)
          console.log('test-gate: QUEUE ' + st.name + ' weight=' + st.weight +
            ' estimate_ms=' + st.estimate_ms)
        const sched = await runScheduler(opts, tempRoot, defs.stages, base, logDir, defs.quietFile)
        for (const rec of sched.results) {
          stageResults.push(rec)
          const symbol = rec.status == 'pass' ? 'PASS' : rec.status.toUpperCase()
          const line = 'test-gate: ' + symbol + ' ' + rec.name + ' wall_ms=' + rec.wall_ms +
            ' cpu_ms=' + rec.cpu_ms + ' peak_rss_mib=' +
            (rec.peak_rss_bytes / (1024 * 1024)).toFixed(1)
          if (rec.status == 'pass')
            console.log(line)
          else
            console.error(line)
        }
        const logicData = readJsonSafe(defs.logicJson)
        const hostData = readJsonSafe(defs.hostJson)
        const m5Data = readJsonSafe(defs.m5Json)
        components.logic_go = logicSummary(logicData)
        components.host_wayland = hostSummary(hostData)
        components.m5 = m5Summary(m5Data)

        if (sched.firstFailure) {
          firstFailed = sched.firstFailure
          failures.push({
            stage: sched.firstFailure.name,
            status: sched.firstFailure.status,
            exit_code: sched.firstFailure.exit_code,
            wall_ms: sched.firstFailure.wall_ms,
            message: excerpt(sched.firstFailure._tail || sched.firstFailure._error || 'stage failed'),
          })
          console.error('test-gate: FAIL first failing stage=' + sched.firstFailure.name +
            ' (sibling stages stopped)')
          console.error(excerpt(sched.firstFailure._tail || '', 4000))
          exitCode = 1
        }
        else {
          const verify = verifyComponentCoverage(opts, plan, components)
          jsonOut.coverage.verified_counts = verify.verified
          jsonOut.coverage.parity_ok = verify.errors.length == 0
          if (verify.errors.length) {
            for (const e of verify.errors) {
              failures.push({ stage: 'coverage', status: 'fail', message: e })
              console.error('test-gate: FAIL coverage: ' + e)
            }
            firstFailed = failures[0]
            exitCode = 1
          }
        }
      }
    }
  }
  catch (err) {
    failures.push({ stage: 'orchestrator', status: 'fail', message: excerpt(String(err && (err.stack || err.message) || err), 4000) })
    firstFailed = failures[0]
    console.error('test-gate: FAIL ' + String(err && (err.stack || err.message) || err))
    exitCode = 1
  }

  finalize(exitCode)
  const elapsed = jsonOut.meta.elapsed_ms
  const skipLabel = plan.skippedDetails.length ? ' (documented skips: ' + plan.skippedDetails.length + ')' : ''
  if (exitCode == 0) {
    const target = opts.mode == 'fast' ? manifest.tiers.fast.target_wall_ms
      : manifest.tiers.full.target_wall_ms
    console.log('test-gate: PASS mode=' + opts.mode + ' elapsed_ms=' + elapsed +
      ' (target ' + (elapsed <= target ? 'met' : 'over') + ' ' + target + 'ms=' + 'informational' +
      ') lock_wait_ms=' + lockWaitMs + skipLabel + ' coverage=' +
      jsonOut.coverage.verified_counts.host_selected + ' host + ' +
      jsonOut.coverage.verified_counts.logic_selected + ' logic + ' +
      jsonOut.coverage.verified_counts.m5_selected + ' m5 stages')
  }
  else {
    console.error('test-gate: FAIL mode=' + opts.mode + ' elapsed_ms=' + elapsed +
      ' failed_stage=' + (firstFailed ? firstFailed.name : 'unknown'))
  }
  try {
    if (!opts.keepLogs && exitCode == 0)
      Fs.rmSync(tempRoot, { recursive: true, force: true })
    else
      console.error('test-gate: logs kept in ' + tempRoot)
  }
  catch {}
  return exitCode
}

main().then(code => {
  Process.exitCode = code
}).catch(err => {
  console.error('test-gate: FAIL ' + (err && (err.stack || err.message) || err))
  Process.exitCode = 1
})
