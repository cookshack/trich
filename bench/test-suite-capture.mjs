#!/usr/bin/env node

// Reproducible test-suite timing capture (todo 043).
//
// Runs the real host feature runner once, the host top-level scripts, the real
// logic-go/test.sh, m5/perf.mjs, and m5/check.mjs sequentially, then writes
// path-free provenance-bearing JSON artifacts:
//
//   <out-dir>/host-tests-current.json   trich-host-tests/v1 + capture meta
//   <out-dir>/test-suite-current.json   trich-test-suite/v1
//   <out-dir>/m5-perf-current.json      m5/perf.mjs result + capture meta
//
// Not part of make check or hooks. Build host-wayland and logic-go first (the
// README documents the exact pre-build and capture commands). Run from a clean
// checkout when recording a committed baseline so meta.gitStatus is clean.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { discoverLogic } from './test-tier-config.mjs'

if ((Process.env.TRICH_HEAVY_LOCK_HELD || '') != '1' &&
    Process.argv.includes('--help') == false && Process.argv.includes('-h') == false) {
  const script = Url.fileURLToPath(import.meta.url)
  const helper = Path.resolve(Path.dirname(script), '../bin/with-heavy-lock')
  const res = spawnSync(helper, [ Process.execPath, script, ...Process.argv.slice(2) ],
    { stdio: 'inherit' })

  if (res.error)
    throw res.error
  Process.exit(res.status == null ? 1 : res.status)
}

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(here, '..')
const repoDir = repoRoot
const hostDir = Path.join(repoRoot, 'host-wayland')
const logicDir = Path.join(repoRoot, 'logic-go')
const expectedLogicStages = discoverLogic().length
const topLevelScripts = [
  'test-clipboard.sh',
  'test-saveas.sh',
  'test-editops-legacy.sh',
  'test-editops-windowed.sh',
  'test-keys.sh'
]
const defaultOutDir = '/tmp/opencode/perf-capture'
const schema = 'trich-test-suite/v1'

function usage
() {
  return `usage: test-suite-capture.mjs [options]

Options:
  --out-dir DIR     directory for captured JSON artifacts (default ${defaultOutDir})
  --mode MODE       routine (default) runs m5/check.mjs once with per-stage
                    timing JSON wired into its nested host/logic runs, then
                    derives host feature/top-level, logic-go stage and m5 stage
                    timings without re-running full host/logic suites.
                    isolated re-runs host features, top-level scripts,
                    logic-go/test.sh, m5/perf.mjs and m5/check.mjs separately
                    (legacy comprehensive capture, ~2x wall).
  --host-jobs N     bounded host runner jobs (1-3; default: inherited
                    HOST_TEST_JOBS/TRICH_HOST_TEST_JOBS, else m5/check nested
                    host default 3)
  --help            this message

Runs under the shared heavy lock (with-heavy-lock), records wall times,
loadavg start/end, clean git provenance, failure excerpts, and path-free
timing schema. Routine mode avoids the duplicated full host + logic-go run.`
}

function parseArgs
(argv) {
  const opts = { outDir: defaultOutDir, mode: 'routine', hostJobs: null }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    if (a == '--help' || a == '-h') {
      opts.help = 1
      continue
    }
    if (a == '--out-dir') {
      const v = argv[++i]

      if (!v)
        throw new Error('--out-dir needs a path')
      opts.outDir = Path.resolve(v)
      continue
    }
    if (a.startsWith('--out-dir=')) {
      opts.outDir = Path.resolve(a.slice('--out-dir='.length))
      continue
    }
    if (a == '--mode') {
      const v = argv[++i]

      if (!v)
        throw new Error('--mode needs routine or isolated')
      opts.mode = v
      continue
    }
    if (a.startsWith('--mode=')) {
      opts.mode = a.slice('--mode='.length)
      continue
    }
    if (a == '--host-jobs') {
      const v = argv[++i]

      if (!v)
        throw new Error('--host-jobs needs 1, 2 or 3')
      opts.hostJobs = Number(v)
      continue
    }
    if (a.startsWith('--host-jobs=')) {
      opts.hostJobs = Number(a.slice('--host-jobs='.length))
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  if (opts.mode != 'routine' && opts.mode != 'isolated')
    throw new Error('--mode must be routine or isolated')
  if (opts.hostJobs != null &&
      (!Number.isInteger(opts.hostJobs) || opts.hostJobs < 1 || opts.hostJobs > 3))
    throw new Error('--host-jobs must be an integer 1..3')
  return opts
}

function sanitizeText
(text) {
  if (typeof text != 'string')
    return ''
  let out = text.split(repoDir).join('<repo>')

  out = out.replace(/file:\/\/\/(?:home|root|tmp|private|var)\/[^\s'"):]+/g, 'file://<path>')
  out = out.replace(/(^|[\s'"=(:])\/(?:home|root)\/[^\s'"):]+/g, '$1<home>')
  out = out.replace(/(^|[\s'"=(:])\/tmp\/[^\s'"):]+/g, '$1<tmp>')
  return out.trim()
}

function excerpt
(text, limit = 2000) {
  const clean = sanitizeText(text)

  return clean.length > limit ? clean.slice(-limit) : clean
}

function runCmd
(label, cmd, args, opts = {}) {
  const started = Date.now()
  const r = spawnSync(cmd, args, {
    cwd: opts.cwd || repoDir,
    env: { ...Process.env, ...(opts.env || {}) },
    encoding: 'utf8',
    timeout: opts.timeout || 1800000,
    maxBuffer: 64 * 1024 * 1024
  })
  const wall = Date.now() - started
  let rc = r.status

  if (r.error)
    rc = r.error.code == 'ETIMEDOUT' ? 124 : 1
  const output = (r.stdout || '') + (r.stderr || '')

  console.log('capture: ' + label + ' rc=' + rc + ' wall_ms=' + wall +
    (opts.echo == false ? '' : ''))
  return {
    label,
    rc: rc == null ? 1 : rc,
    wall_ms: wall,
    stdout: r.stdout || '',
    stderr: r.stderr || '',
    output,
    error: r.error ? String(r.error.message || r.error) : null
  }
}

function gitValue
(args) {
  const r = spawnSync('git', [ '-C', repoDir, ...args ], { encoding: 'utf8' })

  return r.status == 0 ? r.stdout.trim() : null
}

function cmdVersion
(cmd, args) {
  const r = spawnSync(cmd, args, { encoding: 'utf8' })

  return ((r.stdout || r.stderr || '').trim().split('\n')[0] || null)
}

function cpuAffinity
() {
  try {
    const m = Fs.readFileSync('/proc/self/status', 'utf8').match(/^Cpus_allowed_list:\s*(.+)$/m)

    return m ? m[ 1 ].trim() : null
  }
  catch {
    return null
  }
}

function machineMeta
() {
  const cpus = Os.cpus()

  return {
    timestamp: new Date().toISOString(),
    hostname: Os.hostname(),
    platform: Process.platform,
    release: Os.release(),
    arch: Process.arch,
    cpus: cpus.length,
    cpuModel: (cpus[0] || {}).model || null,
    memTotalBytes: Os.totalmem(),
    node: Process.version,
    go: cmdVersion('go', [ 'version' ]),
    cc: cmdVersion('cc', [ '--version' ]),
    weston: cmdVersion('weston', [ '--version' ]),
    cpuAffinity: cpuAffinity(),
    perfAffinity: String(Process.env.TRICH_M5_PERF_AFFINITY || '').trim() || null,
    gitHead: gitValue([ 'rev-parse', 'HEAD' ]),
    gitStatus: gitValue([ 'status', '--porcelain' ]) ? 'dirty' : 'clean'
  }
}

function readJson
(file) {
  return JSON.parse(Fs.readFileSync(file, 'utf8'))
}

function writeJson
(file, data) {
  Fs.mkdirSync(Path.dirname(file), { recursive: true })
  Fs.writeFileSync(file, JSON.stringify(data, null, 2) + '\n')
}

function parseM5CheckStages
(text) {
  const stages = []

  for (const line of text.split('\n')) {
    const m = line.match(/^m5-check: (PASS|FAIL|SKIP) stage (\S+)(?: wall_ms=(\d+))?/)

    if (!m)
      continue
    const out = { name: m[2], status: m[1].toLowerCase() }

    if (m[3] != null)
      out.wall_ms = Number(m[3])
    stages.push(out)
  }
  return stages
}

function summarizeM5Perf
(raw) {
  if (!raw || !raw.modes)
    return { pass: false }
  const modeSummary = (mode) => {
    const m = raw.modes[mode]

    if (!m)
      return null
    const out = {}

    for (const [ key, val ] of Object.entries(m)) {
      if (val && typeof val == 'object' && typeof val.median == 'number') {
        out[key] = { median: val.median }
        if (typeof val.max == 'number')
          out[key].max = val.max
      }
    }
    return out
  }
  const out = { pass: raw.pass === true }

  for (const mode of [ 'cold', 'warm', 'restore' ]) {
    const s = modeSummary(mode)

    if (s)
      out[mode] = s
  }
  out.result = 'bench/results/m5-perf-current.json'
  return out
}

function mainIsolated
(opts) {
  const outDir = opts.outDir
  const hostJsonPath = Path.join(outDir, 'host-tests-current.json')
  const suiteJsonPath = Path.join(outDir, 'test-suite-current.json')
  const m5JsonPath = Path.join(outDir, 'm5-perf-current.json')
  const metaBase = machineMeta()
  const failures = []
  const loadavgSamples = []
  const started = Date.now()
  const captureStartLoadavg = Os.loadavg()

  Fs.mkdirSync(outDir, { recursive: true })

  // 1. Host feature scripts: one real runner invocation, JSON written directly.
  const hostStart = Os.loadavg()
  const hostRun = runCmd('host-feature-scripts', pathOf(hostDir, 'tests/run.sh'),
    [ '--json', hostJsonPath ], { cwd: repoDir, timeout: 1800000 })
  const hostEnd = Os.loadavg()

  loadavgSamples.push({ when: 'host features start', value: hostStart })
  loadavgSamples.push({ when: 'host features end', value: hostEnd })
  let hostFeatureWallSum = 0
  let hostResult = null

  try {
    hostResult = readJson(hostJsonPath)
  }
  catch (e) {
    failures.push({
      check: 'host-feature-scripts',
      message: 'runner JSON missing/unreadable: ' + e.message,
      excerpt: excerpt(hostRun.output)
    })
  }
  if (hostResult) {
    for (const s of hostResult.scripts || []) {
      if (typeof s.wall_ms == 'number' && s.status != 'not_run')
        hostFeatureWallSum += s.wall_ms
    }
    const failedScripts = (hostResult.scripts || [])
      .filter(s => s.status != 'pass')
      .map(s => s.name + ':' + s.status)

    hostResult.meta = {
      ...metaBase,
      timestamp: new Date().toISOString(),
      loadavgAtStart: hostStart,
      loadavgAtEnd: hostEnd,
      command: 'host-wayland/tests/run.sh --json <out>/host-tests-current.json',
      build: 'make -C host-wayland (pre-built)',
      capture: 'bench/test-suite-capture.mjs'
    }
    writeJson(hostJsonPath, hostResult)
    if (hostRun.rc != 0 || failedScripts.length > 0) {
      failures.push({
        check: 'host-feature-scripts',
        rc: hostRun.rc,
        scripts: failedScripts,
        wall_ms: hostRun.wall_ms,
        excerpt: excerpt(hostRun.stderr + '\n' + hostRun.output)
      })
    }
  }

  // 2. Host top-level scripts (not in the feature runner JSON).
  const topStart = Os.loadavg()
  const topRuns = []
  let topWallSum = 0

  for (const name of topLevelScripts) {
    const r = runCmd('host-top-' + name, 'timeout',
      [ '--kill-after=5', '120', './' + name ], { cwd: hostDir, timeout: 150000 })

    topRuns.push(r)
    topWallSum += r.wall_ms
    if (r.rc != 0) {
      failures.push({
        check: 'host-top-level',
        script: name,
        rc: r.rc,
        wall_ms: r.wall_ms,
        excerpt: excerpt(r.output)
      })
    }
  }
  const topEnd = Os.loadavg()

  loadavgSamples.push({ when: 'host top-level start', value: topStart })
  loadavgSamples.push({ when: 'host top-level end', value: topEnd })

  // 3. Real logic-go/test.sh (no temporary modified copy).
  const logicStart = Os.loadavg()
  const logicRun = runCmd('logic-go-test', './logic-go/test.sh', [],
    { cwd: repoDir, timeout: 1800000 })
  const logicEnd = Os.loadavg()

  loadavgSamples.push({ when: 'logic-go start', value: logicStart })
  loadavgSamples.push({ when: 'logic-go end', value: logicEnd })
  if (logicRun.rc != 0) {
    failures.push({
      check: 'logic-go-test',
      rc: logicRun.rc,
      wall_ms: logicRun.wall_ms,
      excerpt: excerpt(logicRun.output)
    })
  }

  // 4. m5/perf.mjs (writes out/m5/perf.json; copy with meta).
  const m5PerfStart = Os.loadavg()
  const m5PerfRun = runCmd('m5-perf', Process.execPath,
    [ Path.join(repoRoot, 'm5', 'perf.mjs') ], { cwd: repoDir, timeout: 300000 })
  const m5PerfEnd = Os.loadavg()

  loadavgSamples.push({ when: 'm5/perf start', value: m5PerfStart })
  loadavgSamples.push({ when: 'm5/perf end', value: m5PerfEnd })
  let m5PerfRaw = null

  try {
    m5PerfRaw = readJson(Path.join(repoDir, 'out', 'm5', 'perf.json'))
  }
  catch (e) {
    failures.push({
      check: 'm5-perf',
      message: 'm5/perf output missing/unreadable: ' + e.message,
      excerpt: excerpt(m5PerfRun.output)
    })
  }
  if (m5PerfRaw) {
    m5PerfRaw.meta = {
      ...metaBase,
      timestamp: new Date().toISOString(),
      loadavgAtStart: m5PerfStart,
      loadavgAtEnd: m5PerfEnd,
      command: 'node m5/perf.mjs',
      capture: 'bench/test-suite-capture.mjs (copies out/m5/perf.json)'
    }
    writeJson(m5JsonPath, m5PerfRaw)
    if (m5PerfRun.rc != 0 || m5PerfRaw.pass !== true) {
      failures.push({
        check: 'm5-perf',
        rc: m5PerfRun.rc,
        wall_ms: m5PerfRun.wall_ms,
        excerpt: excerpt(m5PerfRun.output)
      })
    }
  }

  // 5. Full m5/check.mjs.
  const m5CheckStart = Os.loadavg()
  const m5CheckRun = runCmd('m5-check', Process.execPath,
    [ Path.join(repoRoot, 'm5', 'check.mjs') ], { cwd: repoDir, timeout: 1800000 })
  const m5CheckEnd = Os.loadavg()

  loadavgSamples.push({ when: 'm5/check start', value: m5CheckStart })
  loadavgSamples.push({ when: 'm5/check end', value: m5CheckEnd })
  const m5CheckStages = parseM5CheckStages(m5CheckRun.output)
  const m5CheckFailures = m5CheckStages.filter(s => s.status == 'fail').map(s => s.name)

  if (m5CheckRun.rc != 0) {
    failures.push({
      check: 'm5-check',
      rc: m5CheckRun.rc,
      wall_ms: m5CheckRun.wall_ms,
      stages: m5CheckFailures,
      excerpt: excerpt(m5CheckRun.output)
    })
  }

  const topByNameIsolated = new Map(topLevelScripts.map((name, i) => [ name, topRuns[i] ]))
  const topIsolatedWall = (name) => {
    const r = topByNameIsolated.get(name)
    return r ? r.wall_ms : 0
  }
  const metrics = {
    host_feature_scripts_wall_ms: hostFeatureWallSum,
    host_top_clipboard_wall_ms: topIsolatedWall('test-clipboard.sh'),
    host_top_saveas_wall_ms: topIsolatedWall('test-saveas.sh'),
    host_top_editops_wall_ms: topIsolatedWall('test-editops-legacy.sh') +
      topIsolatedWall('test-editops-windowed.sh'),
    host_top_keys_wall_ms: topIsolatedWall('test-keys.sh'),
    host_toplevel_scripts_wall_ms: topWallSum,
    host_full_check_equivalent_wall_ms: hostFeatureWallSum + topWallSum,
    logic_go_test_wall_ms: logicRun.wall_ms,
    m5_perf_wall_ms: m5PerfRun.wall_ms,
    m5_check_wall_ms: m5CheckRun.wall_ms
  }
  const result = {
    schema,
    timestamp: new Date().toISOString(),
    meta: {
      ...metaBase,
      timestamp: new Date().toISOString(),
      loadavgAtStart: captureStartLoadavg,
      loadavgAtEnd: m5CheckEnd,
      loadavgSamples,
      elapsed_ms: Date.now() - started,
      host_feature_runner_total_wall_ms: hostRun.wall_ms,
      build: 'make -C host-wayland && make -C logic-go build (pre-built)'
    },
    ok: failures.length == 0 ? 1 : 0,
    failures,
    metrics,
    commands: {
      capture: 'node bench/test-suite-capture.mjs --out-dir <out>',
      host: 'host-wayland/tests/run.sh --json <out>/host-tests-current.json',
      host_toplevel: 'timeout --kill-after=5 120 ./test-clipboard.sh ./test-saveas.sh ./test-editops-legacy.sh ./test-editops-windowed.sh ./test-keys.sh (each separately in host-wayland)',
      logic_go: './logic-go/test.sh',
      m5_perf: 'node m5/perf.mjs',
      m5_check: 'node m5/check.mjs'
    },
    m5_perf: summarizeM5Perf(m5PerfRaw),
    m5_check_stages: m5CheckStages,
    m5_check_stage_failures: m5CheckFailures,
    host_tests_result: 'bench/results/host-tests-current.json',
    notes: 'Real single-invocation runner and real logic-go/test.sh (no temporary modified copies). Headless container, sequential capture.'
  }

  writeJson(suiteJsonPath, result)
  console.log('capture: wrote ' + hostJsonPath)
  console.log('capture: wrote ' + suiteJsonPath)
  console.log('capture: wrote ' + m5JsonPath)
  console.log('capture: ' + (result.ok ? 'PASS' : 'FAIL') + ' failures=' + failures.length +
    ' metrics=' + JSON.stringify(metrics))
  return result.ok ? 0 : 1
}

function buildFailure
(failures, entry) {
  failures.push(entry)
}

function loadStageList
(stages, nameKey = 'name') {
  const out = []

  for (const s of Array.isArray(stages) ? stages : []) {
    if (!s || typeof s != 'object')
      continue
    const name = s[nameKey] || s.name || s.id

    if (typeof name != 'string' || !name.length)
      continue
    const item = { name, status: s.status || (s.pass === true ? 'pass' : (s.pass === 'skip' ? 'skip' : 'fail')) }

    if (typeof s.id == 'string')
      item.id = s.id
    if (typeof s.wall_ms == 'number')
      item.wall_ms = s.wall_ms
    out.push(item)
  }
  return out
}

function slowestStages
(stages, limit = 10) {
  return stages
    .filter(s => typeof s.wall_ms == 'number')
    .slice()
    .sort((a, b) => b.wall_ms - a.wall_ms || a.name.localeCompare(b.name))
    .slice(0, limit)
    .map(s => ({ name: s.name, wall_ms: s.wall_ms }))
}

function mainRoutine
(opts) {
  const outDir = opts.outDir
  const hostJsonPath = Path.join(outDir, 'host-tests-current.json')
  const suiteJsonPath = Path.join(outDir, 'test-suite-current.json')
  const m5JsonPath = Path.join(outDir, 'm5-perf-current.json')
  const metaBase = machineMeta()
  const failures = []
  const loadavgSamples = []
  const started = Date.now()
  const captureStartLoadavg = Os.loadavg()
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempDir = Fs.mkdtempSync(Path.join(tmpBase, 'trich-capture-routine-'))
  const hostTmp = Path.join(tempDir, 'host-tests.json')
  const logicTmp = Path.join(tempDir, 'logic-go-timing.json')
  const m5Tmp = Path.join(tempDir, 'm5-check-timing.json')

  Fs.mkdirSync(outDir, { recursive: true })
  try {
    const env = {
      HOST_TEST_JSON: hostTmp,
      TRICH_LOGIC_TEST_JSON: logicTmp
    }

    if (opts.hostJobs != null)
      env.HOST_TEST_JOBS = String(opts.hostJobs)
    const hostJobs = opts.hostJobs != null
      ? opts.hostJobs
      : (Process.env.HOST_TEST_JOBS || Process.env.TRICH_HOST_TEST_JOBS || '3')
    const m5Start = Os.loadavg()
    const m5CheckRun = runCmd('m5-check-routine', Process.execPath,
      [ Path.join(repoRoot, 'm5', 'check.mjs'), '--json', m5Tmp ],
      { cwd: repoDir, timeout: 1800000, env })
    const m5End = Os.loadavg()

    loadavgSamples.push({ when: 'routine m5/check start', value: m5Start })
    loadavgSamples.push({ when: 'routine m5/check end', value: m5End })
    const m5CheckStages = parseM5CheckStages(m5CheckRun.output)
    const m5CheckFailures = m5CheckStages.filter(s => s.status == 'fail').map(s => s.name)

    if (m5CheckRun.rc != 0) {
      buildFailure(failures, {
        check: 'm5-check',
        rc: m5CheckRun.rc,
        wall_ms: m5CheckRun.wall_ms,
        stages: m5CheckFailures,
        excerpt: excerpt(m5CheckRun.output)
      })
    }

    // Host feature + top-level runner JSON emitted by the nested make check.
    let hostResult = null
    const topLevelScriptsOut = []

    try {
      hostResult = readJson(hostTmp)
    }
    catch (e) {
      buildFailure(failures, {
        check: 'host-tests-json',
        message: 'runner JSON missing/unreadable: ' + e.message,
        excerpt: excerpt(m5CheckRun.output)
      })
    }
    let hostFeatureWallSum = 0
    let topWallSum = 0

    if (hostResult) {
      const scripts = Array.isArray(hostResult.scripts) ? hostResult.scripts : []
      const failedScripts = scripts.filter(s => s.status != 'pass').map(s => s.name + ':' + s.status)
      const topEntries = scripts.filter(s => s.kind == 'toplevel')

      for (const s of scripts) {
        if (typeof s.wall_ms != 'number' || s.status == 'not_run')
          continue
        if (s.kind == 'toplevel')
          topWallSum += s.wall_ms
        else
          hostFeatureWallSum += s.wall_ms
      }
      for (const s of topEntries) {
        topLevelScriptsOut.push({
          name: s.name,
          status: s.status,
          wall_ms: s.wall_ms,
          exit_code: s.exit_code == null ? null : s.exit_code
        })
      }
      const expectedTop = typeof hostResult.toplevel_selected == 'number'
        ? hostResult.toplevel_selected
        : topLevelScripts.length
      if (topLevelScriptsOut.length != expectedTop)
        buildFailure(failures, {
          check: 'host-top-level-timings',
          message: 'expected ' + expectedTop + ' top-level script timings, got ' + topLevelScriptsOut.length
        })
      hostResult.meta = {
        ...metaBase,
        timestamp: new Date().toISOString(),
        capture_mode: opts.mode,
        host_jobs: hostJobs,
        loadavgAtStart: m5Start,
        loadavgAtEnd: m5End,
        command: 'make -C host-wayland check (runner --with-toplevel --json <out>)',
        capture: 'bench/test-suite-capture.mjs --mode routine (nested in m5/check)'
      }
      writeJson(hostJsonPath, hostResult)
      if (failedScripts.length > 0) {
        buildFailure(failures, {
          check: 'host-feature-and-toplevel-scripts',
          scripts: failedScripts,
          excerpt: excerpt(m5CheckRun.output)
        })
      }
    }

    // Logic-go per-stage timing JSON emitted by nested test.sh.
    let logicTiming = null
    const logicGoStages = []
    let logicGoWallMs = 0

    try {
      logicTiming = readJson(logicTmp)
      logicGoWallMs = typeof logicTiming.total_wall_ms == 'number' ? logicTiming.total_wall_ms : 0
      for (const s of loadStageList(logicTiming.stages)) {
        logicGoStages.push({
          id: s.id || null,
          name: s.name,
          status: s.status,
          wall_ms: typeof s.wall_ms == 'number' ? s.wall_ms : 0
        })
      }
      if (logicGoStages.length != expectedLogicStages)
        buildFailure(failures, {
          check: 'logic-go-stage-timings',
          message: 'expected ' + expectedLogicStages + ' logic-go stages, got ' + logicGoStages.length
        })
      const failedLogic = logicGoStages.filter(s => s.status != 'pass').map(s => s.name)

      if (failedLogic.length > 0) {
        buildFailure(failures, {
          check: 'logic-go-test',
          stages: failedLogic,
          excerpt: excerpt(m5CheckRun.output)
        })
      }
    }
    catch (e) {
      buildFailure(failures, {
        check: 'logic-go-timing-json',
        message: 'logic-go timing JSON missing/unreadable: ' + e.message,
        excerpt: excerpt(m5CheckRun.output)
      })
    }
    if (!logicGoWallMs) {
      const logicStage = m5CheckStages.find(s => s.name == 'logic-go-test')

      if (logicStage && typeof logicStage.wall_ms == 'number')
        logicGoWallMs = logicStage.wall_ms
    }

    // m5/perf.mjs artifact copied by the nested m5/check stage.
    let m5PerfRaw = null
    const m5PerfStage = m5CheckStages.find(s => s.name == 'm5-perf')

    try {
      m5PerfRaw = readJson(Path.join(repoDir, 'out', 'm5', 'perf.json'))
    }
    catch (e) {
      buildFailure(failures, {
        check: 'm5-perf',
        message: 'm5/perf output missing/unreadable: ' + e.message,
        excerpt: excerpt(m5CheckRun.output)
      })
    }
    if (m5PerfRaw) {
      m5PerfRaw.meta = {
        ...metaBase,
        timestamp: new Date().toISOString(),
        capture_mode: opts.mode,
        host_jobs: hostJobs,
        loadavgAtStart: m5Start,
        loadavgAtEnd: m5End,
        command: 'node m5/check.mjs (m5-perf stage) -> out/m5/perf.json',
        capture: 'bench/test-suite-capture.mjs --mode routine'
      }
      writeJson(m5JsonPath, m5PerfRaw)
      if (!m5PerfStage || m5PerfStage.status != 'pass' || m5PerfRaw.pass !== true) {
        buildFailure(failures, {
          check: 'm5-perf',
          status: m5PerfStage ? m5PerfStage.status : 'missing',
          excerpt: excerpt(m5CheckRun.output)
        })
      }
    }

    const topByName = new Map(topLevelScriptsOut.map(s => [ s.name, s.wall_ms ]))
    const topWall = (name) => topByName.has(name) ? topByName.get(name) : 0
    const metrics = {
      host_feature_scripts_wall_ms: hostFeatureWallSum,
      host_top_clipboard_wall_ms: topWall('test-clipboard.sh'),
      host_top_saveas_wall_ms: topWall('test-saveas.sh'),
      host_top_editops_wall_ms: topWall('test-editops-legacy.sh') +
        topWall('test-editops-windowed.sh') + topWall('test-editops.sh'),
      host_top_keys_wall_ms: topWall('test-keys.sh'),
      host_toplevel_scripts_wall_ms: topWallSum,
      host_full_check_equivalent_wall_ms: hostFeatureWallSum + topWallSum,
      logic_go_test_wall_ms: logicGoWallMs,
      m5_perf_wall_ms: m5PerfStage && typeof m5PerfStage.wall_ms == 'number' ? m5PerfStage.wall_ms : 0,
      m5_check_wall_ms: m5CheckRun.wall_ms
    }
    const m5StageTimings = m5CheckStages.map(s => ({
      name: s.name,
      status: s.status,
      wall_ms: typeof s.wall_ms == 'number' ? s.wall_ms : 0
    }))
    const slowestM5 = slowestStages(m5StageTimings)
    const slowestHost = hostResult && Array.isArray(hostResult.slowest)
      ? hostResult.slowest.slice(0, 10)
      : []
    const slowestTop = topLevelScriptsOut.slice()
      .sort((a, b) => b.wall_ms - a.wall_ms || a.name.localeCompare(b.name))
      .map(s => ({ name: s.name, wall_ms: s.wall_ms }))
    const slowestLogic = slowestStages(logicGoStages, 10)
    const result = {
      schema,
      timestamp: new Date().toISOString(),
      meta: {
        ...metaBase,
        timestamp: new Date().toISOString(),
        capture_mode: opts.mode,
        host_jobs: hostJobs,
        loadavgAtStart: captureStartLoadavg,
        loadavgAtEnd: m5End,
        loadavgSamples,
        elapsed_ms: Date.now() - started,
        host_feature_runner_total_wall_ms: hostResult ? hostResult.total_wall_ms : 0,
        build: 'make -C host-wayland && make -C logic-go build (pre-built)',
        notes: 'Single outer heavy lock; routine mode runs m5/check once with nested timing JSON.'
      },
      ok: failures.length == 0 ? 1 : 0,
      failures,
      metrics,
      commands: {
        capture: 'node bench/test-suite-capture.mjs --out-dir <out> [--mode routine|isolated] [--host-jobs N]',
        host: 'make -C host-wayland check (runner --with-toplevel --json <out>; inside m5/check)',
        host_toplevel: 'included in runner --with-toplevel (test-clipboard/saveas/editops-legacy/editops-windowed/keys.sh)',
        logic_go: 'HOST_TEST_JSON/TRICH_LOGIC_TEST_JSON nested in m5/check (logic-go/test.sh --json)',
        m5_perf: 'node m5/perf.mjs (m5-perf stage inside m5/check)',
        m5_check: 'node m5/check.mjs --json <tmp>'
      },
      timing_schema: {
        host_tests: 'trich-host-tests/v1 (per-script wall_ms/kind; runner --with-toplevel)',
        logic_go: 'trich-logic-go-test/v1 (' + expectedLogicStages + ' stages id/name/status/wall_ms)',
        m5_check: 'trich-m5-check/v1 output lines include stage wall_ms'
      },
      m5_perf: summarizeM5Perf(m5PerfRaw),
      m5_check_stages: m5StageTimings,
      m5_check_stage_failures: m5CheckFailures,
      top_level_scripts: topLevelScriptsOut,
      logic_go_stages: logicGoStages,
      logic_go_stage_count: logicGoStages.length,
      slowest: {
        host_features: slowestHost,
        top_level_scripts: slowestTop,
        logic_go_stages: slowestLogic,
        m5_check_stages: slowestM5
      },
      host_tests_result: 'bench/results/host-tests-current.json',
      notes: 'Routine capture: one outer heavy lock, one m5/check run with nested host runner and logic-go timing JSON; isolated suite metrics remain available with --mode isolated.'
    }

    writeJson(suiteJsonPath, result)
    console.log('capture: wrote ' + hostJsonPath)
    console.log('capture: wrote ' + suiteJsonPath)
    console.log('capture: wrote ' + m5JsonPath)
    console.log('capture: ' + (result.ok ? 'PASS' : 'FAIL') + ' failures=' + failures.length +
      ' metrics=' + JSON.stringify(metrics))
    return result.ok ? 0 : 1
  }
  finally {
    try { Fs.rmSync(tempDir, { recursive: true, force: true }) } catch {}
  }
}

function main
() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('capture: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  if (opts.mode == 'isolated')
    return mainIsolated(opts)
  return mainRoutine(opts)
}

function pathOf
(dir, rel) {
  return Path.join(dir, rel)
}

let code

try {
  code = main()
}
catch (e) {
  console.error('capture: ' + (e && (e.stack || e.message) || e))
  code = 1
}
Process.exitCode = code
