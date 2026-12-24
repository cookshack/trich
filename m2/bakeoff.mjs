#!/usr/bin/env node

// M2-T1 bake-off harness: compare an M2 logic backend against the C slice
// baseline using the v0 scenario/contract formats and the M2-T0 JSONL stdio
// protocol. Node stdlib only; no npm installs.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import { createHash } from 'node:crypto'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { parseSexpr } from '../contracts/sexpr.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.dirname(here)
const sliceBin = Path.join(repoRoot, 'slice', 'trich-slice')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const benchScript = Path.join(repoRoot, 'bench', 'bench.mjs')
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const maxBuffer = 16 * 1024 * 1024
const defaultTimeoutMs = 15000

const knownScenarios = [
  { name: 'open-edit-save',
    displayPath: 'scenarios/open-edit-save.scn',
    path: Path.join(repoRoot, 'scenarios', 'open-edit-save.scn') },
  { name: 'search-forward',
    displayPath: 'host-wayland/search-forward.scn',
    path: Path.join(repoRoot, 'host-wayland', 'search-forward.scn') },
  { name: 'events-all',
    displayPath: 'scenarios/examples/events-all.scn',
    path: Path.join(repoRoot, 'scenarios', 'examples', 'events-all.scn') },
]

const protocolSessions = [
  { name: 'open-edit-save',
    scenario: 'open-edit-save',
    fixtures: { 'a.txt': 'alpha\n' },
    errorProbeIndexes: [ 6 ],
    requests: [
      { op: 'open', path: 'a.txt' },
      { op: 'apply', event: [ 'key', 'A->' ] },
      { op: 'apply', event: [ 'type', 'beta\n' ] },
      { op: 'apply', event: [ 'key', 'C-x C-s' ] },
      { op: 'save' },
      { op: 'state' },
      { op: 'invalid-op' },
      { op: 'state' },
    ] },
  { name: 'search-forward',
    scenario: 'search-forward',
    fixtures: { 'search.txt': 'one\ntwo\nthree\nfour\n' },
    errorProbeIndexes: [],
    requests: [
      { op: 'open', path: 'search.txt' },
      { op: 'apply', event: [ 'key', 'C-s' ] },
      { op: 'apply', event: [ 'type', 'three' ] },
      { op: 'state' },
    ] },
]

let tempRoot = ''
let cleanupTemp = 1
let artifactsDir = ''
let tempStamp = ''

function round
(value, digits = 1) {
  const scale = 10 ** digits

  return Math.round(value * scale) / scale
}

function mib
(bytes) {
  return ((typeof bytes == 'number') && Number.isFinite(bytes)) ? round(bytes / 1048576, 2) : null
}

function statsOf
(values) {
  const nums = values.filter(v => (typeof v == 'number') && Number.isFinite(v)).sort((a, b) => a - b)

  if (nums.length == 0)
    return null
  let median

  const mid = Math.floor(nums.length / 2)

  if ((nums.length % 2) == 0)
    median = (nums[ mid - 1 ] + nums[ mid ]) / 2
  else
    median = nums[ mid ]
  return { min: round(nums[ 0 ], 2),
           median: round(median, 2),
           max: round(nums[ nums.length - 1 ], 2),
           n: nums.length }
}

function sha256
(buf) {
  return createHash('sha256').update(buf).digest('hex')
}

function toDisplayPath
(p) {
  if (p == null)
    return null
  const rel = Path.relative(repoRoot, p)

  if (rel.length && (rel.startsWith('..') == false) && Path.isAbsolute(rel) == false)
    return rel.split(Path.sep).join('/')
  return p
}

function usage
() {
  console.log(`Usage:
  node m2/bakeoff.mjs [options]

Compare an M2 backend against the C slice baseline (slice/trich-slice).

Options:
  --name NAME           candidate backend name (default: c-baseline for the C slice,
                        otherwise the --bin basename)
  --bin PATH            candidate executable/wrapper (default: slice/trich-slice)
  --baseline-bin PATH   baseline executable override (default: C slice)
  --build-cmd CMD       shell command to build the candidate (run from repo root)
  --clean-cmd CMD       shell command to clean before each timed build
  --build-runs N        measured build runs (default 3)
  --build-warmup N      unmeasured build runs before measurement (default 1)
  --scenario NAME|PATH  scenario to compare (repeatable; default: open-edit-save,
                        search-forward, events-all)
  --scenarios LIST      comma-separated scenario names/paths
  --runs N              measured scenario-mode runs via bench.mjs (default 5)
  --warmup N            unmeasured scenario-mode warmup runs (default 1)
  --protocol-runs N     measured protocol latency runs (default 5)
  --protocol-warmup N   unmeasured protocol latency warmup runs (default 1)
  --timeout MS          per-process timeout in ms (default ${defaultTimeoutMs})
  --sample-ms MS        bench.mjs /proc sample interval (default 10)
  --artifacts DIR       where to write mismatch diffs on failure (default /tmp/opencode/...)
  --json PATH           write structured JSON results
  --skip-protocol       skip protocol correctness and latency checks
  --skip-metrics        skip scenario/protocol performance measurement (build still measured)
  --transcript          print raw protocol response lines for correctness sessions
  --verbose             log progress to stderr
  --help                show this help

Backend contract (all M2 backends):
  BACKEND --protocol stdio [--work DIR]
  BACKEND run <scenario.scn> [--work DIR] [--state PATH] [--frame PATH] [--trace PATH]

Examples:
  make -C slice
  node m2/bakeoff.mjs --json m2/results/c-baseline.json

  node m2/bakeoff.mjs --name c \\
    --build-cmd 'make -C slice' \\
    --clean-cmd 'make -C slice clean' \\
    --json m2/results/c-baseline.json

  node m2/bakeoff.mjs --name go \\
    --bin logic-go/trich-service \\
    --build-cmd 'make -C logic-go' \\
    --json m2/results/go.json`)
}

class UsageError extends Error {}

function parseOptions
(argv, spec) {
  const opts = { _: [] }

  let i = 0

  while (i < argv.length) {
    let a = argv[ i ]

    if (a == '--') {
      opts._.push(...argv.slice(i + 1))
      break
    }
    if (a.startsWith('--')) {
      const eq = a.indexOf('=')

      let key
      let val

      if (eq >= 0) {
        key = a.slice(2, eq)
        val = a.slice(eq + 1)
      }
      else {
        key = a.slice(2)
        val = undefined
      }
      const type = spec[ key ]

      if (type == null)
        throw new UsageError('unknown option: --' + key)
      if (type == 'bool')
        opts[ key ] = 1
      else {
        if (val == null) {
          i++
          val = argv[ i ]
        }
        if (val == null)
          throw new UsageError('missing value for --' + key)
        if (type == 'list') {
          if (opts[ key ] == null)
            opts[ key ] = []
          opts[ key ].push(val)
        }
        else
          opts[ key ] = val
      }
    }
    else if (a == '-h')
      opts.help = 1
    else if (a == '-v')
      opts.verbose = 1
    else
      opts._.push(a)
    i++
  }
  return opts
}

function intOpt
(opts, key, fallback) {
  if (opts[ key ] == null)
    return fallback
  const value = Number(opts[ key ])

  if (Number.isFinite(value) == false)
    throw new UsageError('--' + key + ' must be a number')
  return Math.round(value)
}

function resolvePathInput
(input, base) {
  if (input == null)
    return null
  if (Path.isAbsolute(input))
    return input
  const fromCwd = Path.resolve(Process.cwd(), input)

  if (Fs.existsSync(fromCwd))
    return fromCwd
  if ((input.startsWith('./') || input.startsWith('../')) == 0)
    return Path.resolve(base, input)
  return fromCwd
}

function resolveBin
(input, fallback) {
  if (input == null)
    return fallback
  return resolvePathInput(input, repoRoot)
}

function isExecutable
(p) {
  try {
    Fs.accessSync(p, Fs.constants.X_OK)
    return 1
  }
  catch {
    return 0
  }
}

function selectScenarios
(opts) {
  let tokens = []

  if (opts.scenario)
    tokens.push(...opts.scenario)
  if (opts.scenarios)
    tokens.push(...opts.scenarios.split(',').filter(s => s.trim().length))
  if (tokens.length == 0)
    tokens = knownScenarios.map(s => s.name)
  const out = []
  const seen = new Set()

  for (const token of tokens) {
    const trimmed = token.trim()

    let entry = knownScenarios.find(s => s.name == trimmed)

    if (entry == null) {
      const candidatePaths = [ trimmed ]

      if (Path.isAbsolute(trimmed) == 0) {
        candidatePaths.push(Path.resolve(Process.cwd(), trimmed))
        candidatePaths.push(Path.resolve(repoRoot, trimmed))
      }
      let found = null

      for (const p of candidatePaths) {
        if (Fs.existsSync(p) && Fs.statSync(p).isFile()) {
          found = p
          break
        }
      }
      if (found == null)
        throw new UsageError('unknown scenario or missing file: ' + trimmed)
      entry = { name: Path.basename(found, '.scn'),
                path: found,
                displayPath: toDisplayPath(found) }
    }
    else if (Fs.existsSync(entry.path) == 0)
      throw new UsageError('scenario file missing: ' + entry.path)
    if (seen.has(entry.path))
      continue
    seen.add(entry.path)
    out.push(entry)
  }
  return out
}

function scenarioByName
(name) {
  const known = knownScenarios.find(s => s.name == name)

  if (known == null)
    throw new Error('unknown protocol scenario: ' + name)
  return known
}

function makeTempRoot
() {
  tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m2-bakeoff-'))
  tempStamp = String(Date.now())
  return tempRoot
}

function cleanup
() {
  if ((tempRoot.length > 0) && cleanupTemp) {
    try {
      Fs.rmSync(tempRoot, { recursive: true, force: true })
    }
    catch {
    }
  }
}

Process.on('exit', cleanup)
for (const sig of [ 'SIGINT', 'SIGTERM' ]) {
  Process.on(sig, () => {
    cleanup()
    Process.exit(128)
  })
}

function machineMeta
() {
  let cpuModel = null
  let memTotalBytes = null
  let gitHead = null
  let gitStatus = null

  try {
    const line = Fs.readFileSync('/proc/cpuinfo', 'utf8').split('\n').find(l => l.startsWith('model name'))

    if (line)
      cpuModel = line.split(':').slice(1).join(':').trim()
  }
  catch {
  }
  try {
    const m = Fs.readFileSync('/proc/meminfo', 'utf8').match(/^MemTotal:\s+(\d+) kB/m)

    if (m)
      memTotalBytes = Number(m[ 1 ]) * 1024
  }
  catch {
  }
  try {
    const h = spawnSync('git', [ '-C', repoRoot, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })

    if ((h.status == 0) && h.stdout)
      gitHead = h.stdout.trim()
    const s = spawnSync('git', [ '-C', repoRoot, 'status', '--porcelain' ], { encoding: 'utf8' })

    if (s.status == 0)
      gitStatus = (s.stdout || '').trim().length ? 'dirty' : 'clean'
  }
  catch {
  }
  return { timestamp: new Date().toISOString(),
           hostname: Os.hostname(),
           platform: Os.platform(),
           release: Os.release(),
           arch: Os.arch(),
           cpus: Os.cpus().length,
           cpuModel,
           memTotalBytes,
           loadavgAtStart: Os.loadavg().map(v => round(v, 2)),
           node: Process.version,
           gitHead,
           gitStatus,
           measurementNote: 'Sequential measurements; no concurrent benchmark invocations. ' +
                            'Scenario-mode CPU/RSS use bench.mjs /proc sampling (short C processes often finish before a CPU tick or RSS sample). ' +
                            'Build wall time includes /bin/sh spawn. Protocol latency is measured per JSONL request/response in-process.' }
}

function runShell
(cmd, timeoutMs) {
  const started = Process.hrtime.bigint()
  const r = spawnSync('/bin/sh', [ '-c', cmd ],
                      { cwd: repoRoot,
                        encoding: 'utf8',
                        timeout: timeoutMs,
                        maxBuffer })

  const wallMs = Number(Process.hrtime.bigint() - started) / 1e6

  return { wallMs: round(wallMs, 2),
           exitCode: r.status,
           signal: r.signal || null,
           error: r.error ? r.error.message : null,
           stdout: (r.stdout || '').trim(),
           stderr: (r.stderr || '').trim() }
}

function runBuildIteration
(opts) {
  const started = Process.hrtime.bigint()
  let clean = null

  if (opts.cleanCmd) {
    const c = runShell(opts.cleanCmd, opts.timeout)

    clean = { wallMs: c.wallMs, exitCode: c.exitCode, signal: c.signal, error: c.error }
    if ((c.error != null) || (c.exitCode != 0)) {
      const totalMs = Number(Process.hrtime.bigint() - started) / 1e6

      return { clean,
               build: null,
               totalMs: round(totalMs, 2),
               exitCode: (c.exitCode == null) ? 1 : c.exitCode,
               error: c.error || 'clean command failed: ' + (c.stderr || c.stdout).slice(0, 1000) }
    }
  }
  const build = runShell(opts.buildCmd, opts.timeout)
  const totalMs = Number(Process.hrtime.bigint() - started) / 1e6
  const rec = { clean,
                build: { wallMs: build.wallMs, exitCode: build.exitCode, signal: build.signal, error: build.error },
                totalMs: round(totalMs, 2),
                exitCode: (build.exitCode == null) ? 1 : build.exitCode,
                error: build.error || (((build.exitCode == null) || (build.exitCode == 0)) ? null
                  : 'build command failed: ' + (build.stderr || build.stdout).slice(0, 2000)) }

  if (opts.verbose && rec.error)
    rec.buildOutput = { stdout: build.stdout.slice(-2000), stderr: build.stderr.slice(-2000) }
  return rec
}

function measureBuild
(opts) {
  if (opts.buildCmd == null)
    return { status: 'skipped',
             reason: 'no --build-cmd given; build time not measured',
             cleanCmd: null,
             buildCmd: null }
  const warmup = opts.buildWarmup
  const runs = opts.buildRuns

  let warmupResults = []
  let measured = []

  for (let i = 0; i < warmup; i++) {
    if (opts.verbose)
      console.error('build: warmup ' + (i + 1) + '/' + warmup)
    const rec = runBuildIteration(opts)

    warmupResults.push(rec)
    if (rec.exitCode != 0)
      return { status: 'failed',
               cleanCmd: opts.cleanCmd,
               buildCmd: opts.buildCmd,
               warmup,
               runs: 0,
               warmupResults,
               measurements: [],
               summary: null,
               error: rec.error || 'warmup build failed' }
  }
  for (let i = 0; i < runs; i++) {
    if (opts.verbose)
      console.error('build: run ' + (i + 1) + '/' + runs)
    const rec = runBuildIteration(opts)

    measured.push(rec)
    if (rec.exitCode != 0) {
      cleanupTemp = 0
      return { status: 'failed',
               cleanCmd: opts.cleanCmd,
               buildCmd: opts.buildCmd,
               warmup,
               runs,
               warmupResults,
               measurements: measured,
               summary: null,
               error: rec.error || 'build failed' }
    }
  }
  const cleanValues = measured.map(r => r.clean ? r.clean.wallMs : null).filter(v => v != null)
  const buildValues = measured.map(r => r.build.wallMs)
  const totalValues = measured.map(r => r.totalMs)

  return { status: 'ok',
           cleanCmd: opts.cleanCmd,
           buildCmd: opts.buildCmd,
           warmup,
           runs,
           warmupResults,
           measurements: measured,
           summary: { cleanMs: statsOf(cleanValues),
                      buildMs: statsOf(buildValues),
                      totalMs: statsOf(totalValues) },
           note: opts.cleanCmd
             ? 'clean+build measured per run; cleanMs/buildMs are separate wall times, totalMs spans clean then build'
             : 'no --clean-cmd: build-cmd is incremental/warm after the unmeasured warmup build' }
}

function fileReadInfo
(p) {
  if (Fs.existsSync(p) == 0)
    return { exists: false, path: p, bytes: 0, sha256: null, buffer: null }
  const buffer = Fs.readFileSync(p)

  return { exists: true, path: p, bytes: buffer.length, sha256: sha256(buffer), buffer }
}

function collectWorkspace
(workDir) {
  const map = new Map()

  function walk
  (dir, rel) {
    let entries = []

    try {
      entries = Fs.readdirSync(dir, { withFileTypes: true })
    }
    catch {
      return
    }
    entries.sort((a, b) => a.name.localeCompare(b.name))
    for (const ent of entries) {
      const childRel = rel.length ? rel + '/' + ent.name : ent.name
      const childAbs = Path.join(dir, ent.name)

      if (ent.isDirectory())
        walk(childAbs, childRel)
      else if (ent.isFile()) {
        const buffer = Fs.readFileSync(childAbs)

        map.set(childRel, { bytes: buffer.length, sha256: sha256(buffer), buffer })
      }
    }
  }
  walk(workDir, '')
  return map
}

function workspacePublic
(map) {
  return Array.from(map.entries()).map(([ path, info ]) => ({ path,
                                                               bytes: info.bytes,
                                                               sha256: info.sha256 }))
}

function contractCheck
(paths, labels) {
  const missing = paths.filter(p => Fs.existsSync(p) == false)

  if (missing.length) {
    return { status: 'fail',
             exitCode: null,
             checked: labels,
             error: 'missing contract file(s): ' + missing.map(p => Path.basename(p)).join(', ') }
  }
  const r = spawnSync(Process.execPath, [ contractScript, 'check', ...paths ],
                      { cwd: repoRoot, encoding: 'utf8', timeout: defaultTimeoutMs, maxBuffer })

  if (r.error)
    return { status: 'fail', exitCode: null, checked: labels, error: r.error.message }
  if (r.status != 0)
    return { status: 'fail',
             exitCode: r.status,
             checked: labels,
             stdout: (r.stdout || '').trim(),
             stderr: (r.stderr || '').trim() }
  return { status: 'pass', exitCode: 0, checked: labels, stdout: '', stderr: '' }
}

function runDirect
(bin, scenario, runDir, timeoutMs) {
  const work = Path.join(runDir, 'work')
  const paths = { work,
                  state: Path.join(runDir, 'out.state'),
                  frame: Path.join(runDir, 'out.frame'),
                  trace: Path.join(runDir, 'out.trace') }

  Fs.mkdirSync(work, { recursive: true })
  const started = Process.hrtime.bigint()
  const r = spawnSync(bin, [ 'run', scenario.path,
                             '--work', work,
                             '--state', paths.state,
                             '--frame', paths.frame,
                             '--trace', paths.trace ],
                      { cwd: repoRoot, encoding: 'utf8', timeout: timeoutMs, maxBuffer })
  const wallMs = Number(Process.hrtime.bigint() - started) / 1e6
  const stdout = (r.stdout || '').trim()
  const stderr = (r.stderr || '').trim()
  const error = r.error ? r.error.message : null
  const timedOut = r.error && (r.error.code == 'ETIMEDOUT') ? 1 : 0
  const filesExist = [ paths.state, paths.frame, paths.trace ].every(p => Fs.existsSync(p))
  const passOutput = /^PASS(?:\s|$)/m.test(stdout)
  const exitCode = (r.status == null) ? 1 : r.status

  return { bin,
           scenario: { name: scenario.name, path: scenario.displayPath },
           runDir,
           paths,
           exitCode,
           signal: r.signal || null,
           error,
           timedOut,
           wallMs: round(wallMs, 2),
           stdout,
           stderr,
           passOutput,
           filesExist,
           ok: (error == null) && (exitCode == 0) && passOutput && filesExist }
}

function inspectDirect
(run) {
  const state = fileReadInfo(run.paths.state)
  const frame = fileReadInfo(run.paths.frame)
  const trace = fileReadInfo(run.paths.trace)
  const workspace = collectWorkspace(run.paths.work)
  const contract = contractCheck([ run.paths.state, run.paths.frame, run.paths.trace ],
                                 [ 'state', 'frame', 'trace' ])

  return { state, frame, trace, workspace, contract }
}

function outputDescription
(info, run) {
  return { path: run.scenario.path,
           status: run.ok ? 'pass' : 'fail',
           exitCode: run.exitCode,
           signal: run.signal,
           error: run.error,
           timedOut: run.timedOut,
           wallMs: run.wallMs,
           stdout: run.stdout,
           stderr: run.stderr,
           passOutput: run.passOutput,
           filesExist: run.filesExist,
           contractCheck: info.contract,
           state: { exists: info.state.exists, bytes: info.state.bytes, sha256: info.state.sha256 },
           frame: { exists: info.frame.exists, bytes: info.frame.bytes, sha256: info.frame.sha256 },
           trace: { exists: info.trace.exists, bytes: info.trace.bytes, sha256: info.trace.sha256 },
           workspace: workspacePublic(info.workspace) }
}

function firstDiffBytes
(a, b) {
  const n = Math.min(a.length, b.length)

  for (let i = 0; i < n; i++)
    if (a[ i ] != b[ i ])
      return { offset: i, line: a.subarray(0, i).toString('utf8').split('\n').length, aBytes: a.length, bBytes: b.length }
  return { offset: n, line: a.subarray(0, n).toString('utf8').split('\n').length, aBytes: a.length, bBytes: b.length }
}

function ensureArtifactsDir
(opts) {
  if (artifactsDir.length)
    return artifactsDir
  artifactsDir = opts.artifacts
    ? Path.resolve(Process.cwd(), opts.artifacts)
    : Path.join(tmpBase, 'trich-m2-bakeoff-fail-' + tempStamp + '-' + Process.pid)
  Fs.mkdirSync(artifactsDir, { recursive: true })
  return artifactsDir
}

function writeFileDiff
(opts, label, basePath, candPath) {
  const dir = ensureArtifactsDir(opts)
  const safe = label.replace(/[^A-Za-z0-9._-]+/g, '_')
  const diffPath = Path.join(dir, safe + '.diff')

  let text = ''

  if (Fs.existsSync(basePath) && Fs.existsSync(candPath)) {
    const r = spawnSync('diff', [ '-u',
                                  '--label', 'baseline/' + Path.basename(basePath),
                                  '--label', 'candidate/' + Path.basename(candPath),
                                  basePath, candPath ],
                        { encoding: 'utf8', maxBuffer })

    text = r.error ? ('diff unavailable: ' + r.error.message + '\n') : (r.stdout || '')
  }
  else {
    text = 'cannot diff: baseline exists=' + Fs.existsSync(basePath) +
           ' candidate exists=' + Fs.existsSync(candPath) + '\n'
  }
  Fs.writeFileSync(diffPath, text)
  return { diffPath: toDisplayPath(diffPath), excerpt: text.split('\n').slice(0, 30).join('\n') }
}

function compareDirectOutputs
(opts, labelPrefix, baseline, baselineInfo, candidate, candidateInfo) {
  const checks = {
    baselinePass: baseline.ok,
    candidatePass: candidate.ok,
    candidateExitZero: (candidate.exitCode == 0),
    candidatePassOutput: candidate.passOutput,
    baselineContract: (baselineInfo.contract.status == 'pass'),
    candidateContract: (candidateInfo.contract.status == 'pass'),
    stateIdentical: false,
    frameIdentical: false,
    traceIdentical: false,
    workspaceIdentical: false,
  }
  const mismatches = []

  for (const kind of [ 'state', 'frame', 'trace' ]) {
    const b = baselineInfo[ kind ]
    const c = candidateInfo[ kind ]

    if (b.exists && c.exists && b.buffer.equals(c.buffer)) {
      checks[ kind + 'Identical' ] = true
      continue
    }
    const entry = { kind,
                    label: labelPrefix + '-' + kind,
                    baselineExists: b.exists,
                    candidateExists: c.exists,
                    baselineBytes: b.bytes,
                    candidateBytes: c.bytes,
                    baselineSha256: b.sha256,
                    candidateSha256: c.sha256 }

    if (b.exists && c.exists && b.buffer && c.buffer)
      entry.firstDiff = firstDiffBytes(b.buffer, c.buffer)
    if (b.exists && c.exists)
      Object.assign(entry, writeFileDiff(opts, labelPrefix + '-' + kind, b.path, c.path))
    mismatches.push(entry)
  }
  const bMap = baselineInfo.workspace
  const cMap = candidateInfo.workspace
  const allPaths = new Set([ ...bMap.keys(), ...cMap.keys() ])

  let workspaceOk = 1

  for (const rel of Array.from(allPaths).sort()) {
    const b = bMap.get(rel)
    const c = cMap.get(rel)

    if (b && c && b.buffer.equals(c.buffer))
      continue
    workspaceOk = 0
    const entry = { kind: 'workspace',
                    path: rel,
                    baselineExists: Boolean(b),
                    candidateExists: Boolean(c),
                    baselineBytes: b ? b.bytes : null,
                    candidateBytes: c ? c.bytes : null,
                    baselineSha256: b ? b.sha256 : null,
                    candidateSha256: c ? c.sha256 : null }

    if (b && c)
      entry.firstDiff = firstDiffBytes(b.buffer, c.buffer)
    if (b && c) {
      const bPath = Path.join(baseline.paths.work, rel)
      const cPath = Path.join(candidate.paths.work, rel)

      Object.assign(entry, writeFileDiff(opts, labelPrefix + '-workspace-' + rel,
                                         bPath, cPath))
    }
    mismatches.push(entry)
  }
  checks.workspaceIdentical = workspaceOk == 1
  const status = Object.values(checks).every(v => v == true) && (mismatches.length == 0)
    ? 'pass' : 'fail'

  return { status, checks, mismatches }
}

function runProtocolOnce
(bin, workDir, requests, timeoutMs) {
  return new Promise(resolve => {
    const t0 = Process.hrtime.bigint()

    let child = null
    let resolved = 0
    let pending = ''
    let stderr = ''
    let responses = []
    let roundTripsMs = []
    let error = null
    let timedOut = 0
    let sentNs = 0n
    let index = 0
    let timer = null

    function elapsed
    () {
      return Number(Process.hrtime.bigint() - t0) / 1e6
    }

    function finish
    (code, signal) {
      if (resolved)
        return
      resolved = 1
      if (timer)
        clearTimeout(timer)
      let err = error

      if (err == null && timedOut)
        err = 'protocol timeout after ' + timeoutMs + 'ms'
      if (err == null && pending.trim().length)
        err = 'protocol output missing final newline: ' + pending.slice(0, 200)
      if (err == null && responses.length != requests.length)
        err = 'protocol response count want ' + requests.length + ', got ' + responses.length +
              (stderr.trim() ? ': ' + stderr.trim().slice(0, 400) : '')
      if (err == null && code != 0)
        err = 'protocol process exited ' + code
      const totalRoundTripMs = round(roundTripsMs.reduce((a, b) => a + b, 0), 3)

      resolve({ ok: err == null,
                error: err,
                exitCode: code,
                signal: signal || null,
                timedOut,
                wallMs: round(Number(Process.hrtime.bigint() - t0) / 1e6, 3),
                totalRoundTripMs,
                roundTripsMs,
                responses,
                stderr: stderr.trim() })
    }

    function handleLine
    (line) {
      if (index >= requests.length) {
        error = 'unexpected extra protocol response: ' + line.slice(0, 200)
        try {
          child.kill('SIGKILL')
        }
        catch {
        }
        return
      }
      roundTripsMs.push(round(Number(Process.hrtime.bigint() - sentNs) / 1e6, 3))
      responses.push(line)
      index++
      if (index < requests.length) {
        sentNs = Process.hrtime.bigint()
        try {
          child.stdin.write(JSON.stringify(requests[ index ]) + '\n')
        }
        catch {
        }
      }
      else {
        try {
          child.stdin.end()
        }
        catch {
        }
      }
    }

    try {
      child = spawn(bin, [ '--protocol', 'stdio', '--work', workDir ],
                    { cwd: repoRoot, stdio: [ 'pipe', 'pipe', 'pipe' ] })
    }
    catch (err) {
      error = 'spawn failed: ' + err.message
      finish(null, null)
      return
    }
    child.stdin.on('error', () => {})
    child.stderr.setEncoding('utf8')
    child.stderr.on('data', chunk => {
      if (stderr.length < 4096)
        stderr += chunk
    })
    child.stdout.setEncoding('utf8')
    child.stdout.on('data', chunk => {
      pending += chunk
      for (;;) {
        const nl = pending.indexOf('\n')

        if (nl < 0)
          break
        const line = pending.slice(0, nl)

        pending = pending.slice(nl + 1)
        handleLine(line)
      }
    })
    child.on('error', err => {
      error = 'spawn failed: ' + err.message
      finish(null, null)
    })
    child.on('close', (code, signal) => finish(code, signal))
    timer = setTimeout(() => {
      timedOut = 1
      try {
        child.kill('SIGKILL')
      }
      catch {
      }
    }, timeoutMs)
    sentNs = Process.hrtime.bigint()
    child.stdin.write(JSON.stringify(requests[ 0 ]) + '\n')
  })
}

function parseProtocolResponses
(responses) {
  const records = []

  for (let i = 0; i < responses.length; i++) {
    try {
      const value = JSON.parse(responses[ i ])

      if ((value == null) || (typeof value != 'object') || Array.isArray(value))
        return { records, error: 'response ' + i + ' is not a JSON object' }
      records.push(value)
    }
    catch (err) {
      return { records, error: 'response ' + i + ' is not valid JSON: ' + String(err.message || err) }
    }
  }
  return { records, error: null }
}

function statePoint
(stateText) {
  const roots = parseSexpr(stateText)
  const root = roots[ 0 ]

  if ((root == null) || (root.kind != 'list') || (root.items.length == 0))
    return { point: null, error: 'state root is not a list' }
  const head = root.items[ 0 ]

  if ((head.kind != 'atom') || (head.value != 'state'))
    return { point: null, error: 'state text is not a (state ...) root' }
  const pane = root.items.find(item => (item.kind == 'list') && (item.items.length > 0) &&
                                        (item.items[ 0 ].kind == 'atom') && (item.items[ 0 ].value == 'pane'))

  if (pane == null)
    return { point: null, error: 'state text has no pane record' }
  const field = pane.items.find(item => (item.kind == 'list') && (item.items.length > 1) &&
                                        (item.items[ 0 ].kind == 'atom') && (item.items[ 0 ].value == 'point'))

  if ((field == null) || (field.items[ 1 ].kind != 'atom'))
    return { point: null, error: 'pane has no point field' }
  const value = field.items[ 1 ].value

  if ((/^(0|-?[1-9][0-9]*)$/).test(value) == false)
    return { point: null, error: 'point is not an integer: ' + value }
  return { point: Number(value), error: null }
}

function protocolResponseCheck
(session, parsed) {
  const errorProbe = new Set(session.errorProbeIndexes)

  for (let i = 0; i < session.requests.length; i++) {
    const req = session.requests[ i ]
    const res = parsed.records[ i ]

    if (res == null)
      return { ok: 0, error: 'missing response for request ' + (i + 1) }
    if (errorProbe.has(i)) {
      if ((res.ok !== false) || (typeof res.error != 'string') || (res.error.length == 0))
        return { ok: 0, error: 'error probe ' + (i + 1) + ' did not return structured {ok:false,error}' }
    }
    else if (req.op == 'state') {
      if ((res.ok !== true) || (typeof res.state != 'string') || (typeof res.frame != 'string'))
        return { ok: 0, error: 'state response ' + (i + 1) + ' lacks string state/frame' }
    }
    else if (res.ok !== true)
      return { ok: 0, error: 'request ' + (i + 1) + ' (' + req.op + ') failed: ' + JSON.stringify(res.error) }
  }
  return { ok: 1, error: null }
}

function transcriptEntry
(session, i, raw, parsed) {
  const req = session.requests[ i ]
  const res = parsed.records[ i ]
  const entry = { index: i + 1,
                  request: req,
                  roundTripMs: raw.roundTripsMs[ i ] == null ? null : raw.roundTripsMs[ i ],
                  ok: Boolean(res && (res.ok === true)) }

  if (res && res.ok === false)
    entry.error = res.error
  if (res && typeof res.state == 'string') {
    entry.stateBytes = Buffer.byteLength(res.state, 'utf8')
    entry.frameBytes = typeof res.frame == 'string' ? Buffer.byteLength(res.frame, 'utf8') : null
  }
  if (session.errorProbeIndexes.includes(i))
    entry.errorProbe = 1
  return entry
}

async function runProtocolCorrectness
(opts, backend, tempRootDir, getBaselineDirect) {
  const sessions = {}

  let allPass = 1

  for (const session of protocolSessions) {
    if (opts.verbose)
      console.error('protocol correctness: ' + session.name)
    const scenario = scenarioByName(session.scenario)
    const baselineDirect = getBaselineDirect(scenario)
    const dir = Path.join(tempRootDir, 'protocol-correctness', session.name.replace(/[^A-Za-z0-9._-]+/g, '_'))
    const work = Path.join(dir, 'work')
    const protoStatePath = Path.join(dir, 'protocol.state')
    const protoFramePath = Path.join(dir, 'protocol.frame')

    Fs.mkdirSync(work, { recursive: true })
    for (const [ rel, content ] of Object.entries(session.fixtures))
      Fs.writeFileSync(Path.join(work, rel), content, 'utf8')
    const raw = await runProtocolOnce(backend.bin, work, session.requests, opts.timeout)
    const parsed = parseProtocolResponses(raw.responses)
    const responseCheck = (parsed.error == null)
      ? protocolResponseCheck(session, parsed)
      : { ok: 0, error: parsed.error }
    const stateIdx = session.requests.findIndex(r => r.op == 'state')
    const stateRes = (stateIdx >= 0) ? parsed.records[ stateIdx ] : null
    const stateText = (stateRes && (typeof stateRes.state == 'string') && (typeof stateRes.frame == 'string'))
      ? stateRes.state : null
    const frameText = (stateRes && (typeof stateRes.state == 'string') && (typeof stateRes.frame == 'string'))
      ? stateRes.frame : null
    const stateResponseIndexes = session.requests
      .map((r, i) => r.op == 'state' ? i : -1)
      .filter(i => i >= 0)
    const statePresent = (stateText != null) && (frameText != null)

    let stayedAlive = 1
    let stateConsistent = 1

    if (stateResponseIndexes.length >= 2) {
      const first = parsed.records[ stateResponseIndexes[ 0 ] ]
      for (const idx of stateResponseIndexes.slice(1)) {
        const cur = parsed.records[ idx ]

        if ((cur == null) || (cur.ok !== true) || (cur.state !== first.state) || (cur.frame !== first.frame)) {
          stateConsistent = 0
          stayedAlive = 0
        }
      }
    }
    if (!raw.ok)
      stayedAlive = 0
    if (statePresent) {
      Fs.writeFileSync(protoStatePath, stateText, 'utf8')
      Fs.writeFileSync(protoFramePath, frameText, 'utf8')
    }
    const protoContract = statePresent
      ? contractCheck([ protoStatePath, protoFramePath ], [ 'state', 'frame' ])
      : { status: 'fail', exitCode: null, checked: [ 'state', 'frame' ], error: 'no state/frame response' }
    const protoWorkspace = collectWorkspace(work)
    const baseStateBuf = baselineDirect.outputs.state.buffer
    const baseFrameBuf = baselineDirect.outputs.frame.buffer
    const stateIdentical = statePresent && baselineDirect.outputs.state.exists &&
                           baseStateBuf.equals(Buffer.from(stateText, 'utf8'))
    const frameIdentical = statePresent && baselineDirect.outputs.frame.exists &&
                           baseFrameBuf.equals(Buffer.from(frameText, 'utf8'))
    const workspaceChecks = {
      identical: false,
      mismatches: [],
    }
    const allRel = new Set([ ...protoWorkspace.keys(), ...baselineDirect.outputs.workspace.keys() ])

    let wsOk = 1

    for (const rel of Array.from(allRel).sort()) {
      const c = protoWorkspace.get(rel)
      const b = baselineDirect.outputs.workspace.get(rel)

      if (c && b && c.buffer.equals(b.buffer))
        continue
      wsOk = 0
      const mismatch = { kind: 'protocol-workspace', path: rel,
                         baselineExists: Boolean(b), candidateExists: Boolean(c),
                         baselineBytes: b ? b.bytes : null, candidateBytes: c ? c.bytes : null }

      if (c && b) {
        mismatch.firstDiff = firstDiffBytes(b.buffer, c.buffer)
        Object.assign(mismatch, writeFileDiff(opts, 'protocol-' + session.name + '-workspace-' + rel,
                                              Path.join(baselineDirect.run.paths.work, rel),
                                              Path.join(work, rel)))
      }
      workspaceChecks.mismatches.push(mismatch)
    }
    workspaceChecks.identical = wsOk == 1
    const basePointInfo = baselineDirect.outputs.state.exists
      ? statePoint(baselineDirect.outputs.state.buffer.toString('utf8'))
      : { point: null, error: 'baseline state missing' }
    const protoPointInfo = statePresent ? statePoint(stateText) : { point: null, error: 'protocol state missing' }
    const pointEqual = statePresent && (basePointInfo.error == null) && (protoPointInfo.error == null) &&
                       (protoPointInfo.point == basePointInfo.point)
    const checks = {
      processOk: raw.ok,
      responsesParsed: parsed.error == null,
      allResponsesValid: responseCheck.ok == 1,
      baselineDirectPass: baselineDirect.run.ok,
      baselineDirectContract: baselineDirect.outputs.contract.status == 'pass',
      statePresent,
      stayedAlive: stayedAlive == 1,
      stateConsistent: stateConsistent == 1,
      stateIdentical,
      frameIdentical,
      workspaceIdentical: workspaceChecks.identical,
      pointEqual,
      contractCheck: protoContract.status == 'pass',
    }
    const mismatches = [ ...workspaceChecks.mismatches ]

    if (raw.ok == 0) {
      mismatches.push({ kind: 'protocol-process', error: raw.error,
                        exitCode: raw.exitCode, stderr: raw.stderr })
    }
    if (responseCheck.ok == 0)
      mismatches.push({ kind: 'protocol-responses', error: responseCheck.error })
    if (statePresent == 0)
      mismatches.push({ kind: 'protocol-state', error: 'no state response with string state/frame' })
    if (stateIdentical == 0 && statePresent) {
      const entry = { kind: 'protocol-state', baselineBytes: baselineDirect.outputs.state.bytes,
                      candidateBytes: Buffer.byteLength(stateText, 'utf8') }

      if (baselineDirect.outputs.state.exists) {
        entry.firstDiff = firstDiffBytes(baselineDirect.outputs.state.buffer, Buffer.from(stateText, 'utf8'))
        Object.assign(entry, writeFileDiff(opts, 'protocol-' + session.name + '-state',
                                           baselineDirect.run.paths.state, protoStatePath))
      }
      mismatches.push(entry)
    }
    if (frameIdentical == 0 && statePresent) {
      const entry = { kind: 'protocol-frame', baselineBytes: baselineDirect.outputs.frame.bytes,
                      candidateBytes: Buffer.byteLength(frameText, 'utf8') }

      if (baselineDirect.outputs.frame.exists) {
        entry.firstDiff = firstDiffBytes(baselineDirect.outputs.frame.buffer, Buffer.from(frameText, 'utf8'))
        Object.assign(entry, writeFileDiff(opts, 'protocol-' + session.name + '-frame',
                                           baselineDirect.run.paths.frame, protoFramePath))
      }
      mismatches.push(entry)
    }
    if (pointEqual == 0)
      mismatches.push({ kind: 'protocol-point', baselinePoint: basePointInfo.point,
                        candidatePoint: protoPointInfo.point,
                        baselineError: basePointInfo.error, candidateError: protoPointInfo.error })
    if (stayedAlive == 0 || stateConsistent == 0)
      mismatches.push({ kind: 'protocol-alive', error: 'process did not stay alive or state changed after error probe' })
    if (protoContract.status != 'pass')
      mismatches.push({ kind: 'protocol-contract', contractCheck: protoContract })
    const transcript = session.requests.map((req, i) => transcriptEntry(session, i, raw, parsed))
    const status = checks.processOk && checks.responsesParsed && checks.allResponsesValid &&
      checks.baselineDirectPass && checks.baselineDirectContract &&
      checks.statePresent && checks.stayedAlive && checks.stateConsistent && checks.stateIdentical &&
      checks.frameIdentical && checks.workspaceIdentical && checks.pointEqual && checks.contractCheck
      ? 'pass' : 'fail'

    if (status != 'pass')
      allPass = 0
    sessions[ session.name ] = {
      name: session.name,
      scenario: scenario.displayPath,
      status,
      baselineDirect: {
        scenario: scenario.displayPath,
        state: { exists: baselineDirect.outputs.state.exists,
                 bytes: baselineDirect.outputs.state.bytes,
                 sha256: baselineDirect.outputs.state.sha256 },
        frame: { exists: baselineDirect.outputs.frame.exists,
                 bytes: baselineDirect.outputs.frame.bytes,
                 sha256: baselineDirect.outputs.frame.sha256 },
        point: basePointInfo.point,
        workspace: workspacePublic(baselineDirect.outputs.workspace),
        contractCheck: baselineDirect.outputs.contract,
      },
      candidate: {
        processOk: raw.ok,
        error: raw.error,
        exitCode: raw.exitCode,
        wallMs: raw.wallMs,
        totalRoundTripMs: raw.totalRoundTripMs,
        state: statePresent ? { bytes: Buffer.byteLength(stateText, 'utf8'),
                                sha256: sha256(Buffer.from(stateText, 'utf8')) } : { exists: false },
        frame: statePresent ? { bytes: Buffer.byteLength(frameText, 'utf8'),
                                sha256: sha256(Buffer.from(frameText, 'utf8')) } : { exists: false },
        point: protoPointInfo.point,
        workspace: workspacePublic(protoWorkspace),
        contractCheck: protoContract,
        stdoutBytes: raw.responses.reduce((a, line) => a + Buffer.byteLength(line, 'utf8') + 1, 0),
        stderr: raw.stderr,
      },
      checks,
      transcript,
      mismatches,
    }
    if (opts.verbose || opts.transcript)
      printProtocolTranscript(session.name, transcript, raw, opts.transcript)
  }
  return { status: allPass ? 'pass' : 'fail', sessions }
}

function printProtocolTranscript
(name, transcript, raw, showRaw) {
  console.log('    protocol ' + name + ' transcript:')
  for (const entry of transcript) {
    let line = '      ' + String(entry.index).padStart(2) + ' ' + JSON.stringify(entry.request) +
               ' -> ' + (entry.ok ? 'ok' : 'FAIL')

    if (entry.error)
      line += ' error=' + JSON.stringify(entry.error)
    if (entry.stateBytes != null)
      line += ' state=' + entry.stateBytes + 'B frame=' + entry.frameBytes + 'B'
    if (entry.roundTripMs != null)
      line += ' (' + entry.roundTripMs + ' ms)'
    console.log(line)
    if (showRaw && raw.responses[ entry.index - 1 ] != null)
      console.log('         raw: ' + raw.responses[ entry.index - 1 ].slice(0, 240))
  }
}

async function measureScenarioMetrics
(opts, scenarios, roles, tempRootDir) {
  const out = {}

  let ok = 1

  for (const scenario of scenarios) {
    const key = scenario.name

    out[ key ] = {}
    for (const role of roles) {
      const dir = Path.join(tempRootDir, 'metrics-scenario',
                            key.replace(/[^A-Za-z0-9._-]+/g, '_'),
                            role.key)
      const work = Path.join(dir, 'work')
      const benchJson = Path.join(dir, 'bench.json')

      Fs.mkdirSync(work, { recursive: true })
      if (opts.verbose)
        console.error('metrics scenario: ' + key + ' [' + role.key + ':' + role.name + ']')
      const args = [ benchScript, 'run',
                     '--name', role.name + '-' + key,
                     '--runs', String(opts.runs),
                     '--warmup', String(opts.warmup),
                     '--timeout', String(opts.timeout),
                     '--sample-ms', String(opts.sampleMs),
                     '--json', benchJson,
                     '--',
                     role.bin, 'run', scenario.path,
                     '--work', work,
                     '--state', Path.join(dir, 'out.state'),
                     '--frame', Path.join(dir, 'out.frame'),
                     '--trace', Path.join(dir, 'out.trace') ]
      const r = spawnSync(Process.execPath, args,
                          { cwd: repoRoot, encoding: 'utf8', timeout: opts.timeout * ((opts.runs + opts.warmup) + 2),
                            maxBuffer })

      let bench = null
      let error = r.error ? r.error.message : null

      if (error == null && Fs.existsSync(benchJson)) {
        try {
          bench = JSON.parse(Fs.readFileSync(benchJson, 'utf8'))
        }
        catch (err) {
          error = 'bench.json invalid: ' + err.message
        }
      }
      else if (error == null)
        error = 'bench.mjs did not write ' + benchJson + ': ' + ((r.stderr || r.stdout || '').trim().slice(0, 500))
      if (bench == null) {
        ok = 0
        out[ key ][ role.key ] = { backendName: role.name, status: 'failed', error }
        continue
      }
      if ((bench.status != 'ok') || (bench.summary == null) || (bench.summary.ok == 0)) {
        ok = 0
        out[ key ][ role.key ] = { backendName: role.name,
                                   status: bench.status || 'failed',
                                   error: bench.reason || (bench.runs && bench.runs[ 0 ] && bench.runs[ 0 ].error) ||
                                          'bench run failed',
                                   summary: bench.summary || null,
                                   runs: (bench.runs || []).map(compactBenchRun),
                                   method: 'bench/bench.mjs run' }
        continue
      }
      const rssBytes = bench.summary.peakRssBytes

      out[ key ][ role.key ] = {
        backendName: role.name,
        status: bench.status,
        method: 'bench/bench.mjs run',
        config: { runs: opts.runs,
                  warmup: opts.warmup,
                  sampleMs: opts.sampleMs,
                  bin: toDisplayPath(role.bin),
                  scenario: scenario.displayPath },
        summary: {
          wallMs: bench.summary.wallMs,
          cpuMs: bench.summary.cpuMs,
          peakRssBytes: rssBytes,
          peakRssMiB: rssBytes
            ? { min: mib(rssBytes.min), median: mib(rssBytes.median), max: mib(rssBytes.max), n: rssBytes.n }
            : null,
        },
        runs: (bench.runs || []).map(compactBenchRun),
        note: 'scenario-mode process tree sampled by bench.mjs; short processes can show 0 CPU/RSS when they finish between samples',
      }
    }
  }
  return { status: ok ? 'ok' : 'failed', scenarios: out }
}

function compactBenchRun
(run) {
  return { ok: run.ok,
           exitCode: run.exitCode,
           wallMs: run.wallMs,
           cpuMs: run.cpuMs,
           cpuPct: run.cpuPct,
           peakRssBytes: run.peakRssBytes,
           peakRssMiB: run.peakRssMiB,
           error: run.error || null }
}

async function measureProtocolMetrics
(opts, roles, tempRootDir) {
  const sessions = {}

  let ok = 1

  for (const session of protocolSessions) {
    sessions[ session.name ] = {}
    for (const role of roles) {
      if (opts.verbose)
        console.error('metrics protocol: ' + session.name + ' [' + role.key + ':' + role.name + ']')
      const baseDir = Path.join(tempRootDir, 'metrics-protocol',
                                session.name.replace(/[^A-Za-z0-9._-]+/g, '_'),
                                role.key)
      const warmup = opts.protocolWarmup
      const runs = opts.protocolRuns
      const warmupResults = []
      const measured = []

      let failed = null

      for (let i = 0; i < warmup + runs; i++) {
        const isWarmup = i < warmup
        const runDir = Path.join(baseDir, 'run-' + i)
        const work = Path.join(runDir, 'work')

        Fs.mkdirSync(work, { recursive: true })
        for (const [ rel, content ] of Object.entries(session.fixtures))
          Fs.writeFileSync(Path.join(work, rel), content, 'utf8')
        const raw = await runProtocolOnce(role.bin, work, session.requests, opts.timeout)
        const parsed = parseProtocolResponses(raw.responses)
        const check = (parsed.error == null)
          ? protocolResponseCheck(session, parsed)
          : { ok: 0, error: parsed.error }
        const valid = raw.ok && (check.ok == 1)
        const rec = { warmup: isWarmup ? 1 : 0,
                      ok: valid ? 1 : 0,
                      error: valid ? null : (raw.error || check.error),
                      wallMs: raw.wallMs,
                      totalRoundTripMs: raw.totalRoundTripMs,
                      maxRoundTripMs: raw.roundTripsMs.length
                        ? round(Math.max(...raw.roundTripsMs), 3) : null,
                      meanRoundTripMs: raw.roundTripsMs.length
                        ? round(raw.roundTripsMs.reduce((a, b) => a + b, 0) / raw.roundTripsMs.length, 3)
                        : null,
                      spawnToFirstResponseMs: raw.roundTripsMs.length ? raw.roundTripsMs[ 0 ] : null,
                      roundTripsMs: raw.roundTripsMs,
                      exitCode: raw.exitCode }

        if (isWarmup)
          warmupResults.push(rec)
        else
          measured.push(rec)
        if (valid == 0) {
          failed = rec.error || 'protocol metric run failed'
          break
        }
      }
      if (failed != null) {
        ok = 0
        sessions[ session.name ][ role.key ] = {
          backendName: role.name,
          status: 'failed',
          error: failed,
          warmupResults,
          runs: measured,
        }
        continue
      }
      const allRoundTrips = measured.flatMap(r => r.roundTripsMs)
      const perRequest = session.requests.map((req, idx) => ({
        index: idx + 1,
        request: req,
        errorProbe: session.errorProbeIndexes.includes(idx) ? 1 : 0,
        roundTripMs: statsOf(measured.map(r => r.roundTripsMs[ idx ]).filter(v => typeof v == 'number')),
      }))

      sessions[ session.name ][ role.key ] = {
        backendName: role.name,
        status: 'ok',
        method: 'direct spawn of BACKEND --protocol stdio; one JSONL request/response round trip measured per request',
        config: { runs,
                  warmup,
                  bin: toDisplayPath(role.bin) },
        summary: {
          wallMs: statsOf(measured.map(r => r.wallMs)),
          totalRoundTripMs: statsOf(measured.map(r => r.totalRoundTripMs)),
          meanRoundTripMs: statsOf(measured.map(r => r.meanRoundTripMs)),
          maxRoundTripMs: statsOf(measured.map(r => r.maxRoundTripMs)),
          spawnToFirstResponseMs: statsOf(measured.map(r => r.spawnToFirstResponseMs)),
          requestRoundTripMs: statsOf(allRoundTrips),
          startupOverheadMs: statsOf(measured.map(r =>
            round(r.wallMs - r.totalRoundTripMs, 3))),
        },
        warmupRuns: warmupResults.length,
        runs: measured,
        perRequest,
        note: 'roundTripMs is write request -> complete response line; spawnToFirstResponseMs includes process startup',
      }
    }
  }
  return { status: ok ? 'ok' : 'failed', sessions }
}

function addFailedCheck
(result, message) {
  result.failedChecks.push(message)
}

function printTable
(rows, columns) {
  const widths = columns.map(c => Math.max(c.label.length, ...rows.map(r => String(r[ c.key ] == null ? '-' : r[ c.key ]).length)))

  console.log(columns.map((c, i) => c.label.padEnd(widths[ i ])).join('  ').trimEnd())
  console.log(columns.map((c, i) => '-'.repeat(widths[ i ])).join('  '))
  for (const row of rows)
    console.log(columns.map((c, i) => {
      const value = row[ c.key ] == null ? '-' : String(row[ c.key ])

      return (c.right ? value.padStart(widths[ i ]) : value.padEnd(widths[ i ]))
    }).join('  ').trimEnd())
}

function printResult
(result, jsonPath) {
  const cfg = result.config

  console.log('M2 bake-off: candidate=' + cfg.backend.name + ' (' + cfg.backend.displayBin + ') ' +
              'baseline=' + cfg.baseline.name + ' (' + cfg.baseline.displayBin + ')')
  console.log('  status: ' + result.summary.status +
              '  host loadavg: ' + result.meta.loadavgAtStart.join('/') +
              ' -> ' + result.meta.loadavgAtEnd.join('/') +
              '  git: ' + (result.meta.gitHead || '-').slice(0, 12) + ' (' + (result.meta.gitStatus || '-') + ')')

  const build = result.metrics.build

  if (build) {
    console.log('\nBuild metrics:')
    if (build.status == 'skipped')
      console.log('  skipped: ' + build.reason)
    else if (build.status == 'failed')
      console.log('  FAILED: ' + build.error)
    else {
      const rows = [ { metric: 'clean',
                       median: build.summary.cleanMs ? build.summary.cleanMs.median + ' ms' : '-',
                       min: build.summary.cleanMs ? build.summary.cleanMs.min + ' ms' : '-',
                       max: build.summary.cleanMs ? build.summary.cleanMs.max + ' ms' : '-' },
                     { metric: 'build',
                       median: build.summary.buildMs.median + ' ms',
                       min: build.summary.buildMs.min + ' ms',
                       max: build.summary.buildMs.max + ' ms' },
                     { metric: 'clean+build',
                       median: build.summary.totalMs.median + ' ms',
                       min: build.summary.totalMs.min + ' ms',
                       max: build.summary.totalMs.max + ' ms' } ]

      console.log('  clean-cmd: ' + (build.cleanCmd || '-') + '  build-cmd: ' + build.buildCmd)
      printTable(rows, [ { key: 'metric', label: 'metric' },
                         { key: 'median', label: 'median', right: 1 },
                         { key: 'min', label: 'min', right: 1 },
                         { key: 'max', label: 'max', right: 1 } ])
      console.log('  runs: ' + build.runs + ' measured (+' + build.warmup + ' warmup), nice sequential')
    }
  }
  if (result.correctness.scenarios) {
    console.log('\nScenario correctness vs C baseline:')
    const rows = Object.values(result.correctness.scenarios).map(s => ({
      scenario: s.name,
      status: s.status.toUpperCase(),
      pass: s.checks.candidatePass && s.checks.candidateExitZero && s.checks.candidatePassOutput ? 'yes' : 'no',
      workspace: s.checks.workspaceIdentical ? 'yes' : 'no',
      state: s.checks.stateIdentical ? 'yes' : 'no',
      frame: s.checks.frameIdentical ? 'yes' : 'no',
      trace: s.checks.traceIdentical ? 'yes' : 'no',
      baseContract: s.checks.baselineContract ? 'pass' : 'fail',
      candContract: s.checks.candidateContract ? 'pass' : 'fail',
    }))

    printTable(rows, [ { key: 'scenario', label: 'scenario' },
                       { key: 'status', label: 'status' },
                       { key: 'pass', label: 'PASS' },
                       { key: 'workspace', label: 'workspace' },
                       { key: 'state', label: 'state' },
                       { key: 'frame', label: 'frame' },
                       { key: 'trace', label: 'trace' },
                       { key: 'baseContract', label: 'C contract' },
                       { key: 'candContract', label: 'cand contract' } ])
    for (const s of Object.values(result.correctness.scenarios)) {
      if (s.mismatches.length == 0)
        continue
      for (const m of s.mismatches) {
        const where = m.path || m.label || m.kind

        console.log('  MISMATCH ' + s.name + ': ' + where +
                    (m.diffPath ? ' diff=' + m.diffPath : '') +
                    (m.firstDiff ? ' firstDiff@byte=' + m.firstDiff.offset + ' line=' + m.firstDiff.line : ''))
      }
    }
  }
  if (result.correctness.protocol && (result.correctness.protocol.status != 'skipped')) {
    console.log('\nProtocol correctness (candidate JSONL stdio vs C direct scenario):')
    const sessions = Object.values(result.correctness.protocol.sessions)

    for (const s of sessions) {
      console.log('  ' + s.name + ': ' + s.status.toUpperCase() +
                  '  process=' + (s.checks.processOk ? 'ok' : 'FAIL') +
                  '  responses=' + (s.checks.allResponsesValid ? 'ok' : 'FAIL') +
                  '  workspace=' + (s.checks.workspaceIdentical ? 'yes' : 'no') +
                  '  state=' + (s.checks.stateIdentical ? 'yes' : 'no') +
                  '  frame=' + (s.checks.frameIdentical ? 'yes' : 'no') +
                  '  point=' + s.candidate.point + ' (C ' + s.baselineDirect.point + ')' +
                  '  invalid-op=' + (s.transcript.some(t => t.errorProbe)
                    ? (s.checks.stayedAlive && s.checks.stateConsistent ? 'ok' : 'FAIL') : 'n/a') +
                  '  contract=' + (s.checks.contractCheck ? 'pass' : 'fail'))
      const probe = s.transcript.find(t => t.errorProbe)

      if (probe && probe.error)
        console.log('    invalid-op response: {"ok":false,"error":' + JSON.stringify(probe.error) + '}')
      if (s.mismatches.length)
        for (const m of s.mismatches)
          console.log('    MISMATCH ' + m.kind + (m.path ? ' ' + m.path : '') +
                      (m.diffPath ? ' diff=' + m.diffPath : '') +
                      (m.error ? ' error=' + m.error : ''))
    }
  }
  if (result.metrics.scenario && (result.metrics.scenario.status != 'skipped')) {
    console.log('\nScenario metrics (median; bench.mjs process sampling):')
    const rows = []

    for (const [ scenario, byRole ] of Object.entries(result.metrics.scenario.scenarios))
      for (const [ role, m ] of Object.entries(byRole)) {
        const summary = m.summary || {}

        rows.push({ scenario,
                    role,
                    backend: m.backendName || role,
                    status: m.status,
                    wall: summary.wallMs ? summary.wallMs.median + ' ms' : '-',
                    cpu: summary.cpuMs ? summary.cpuMs.median + ' ms' : '-',
                    rss: summary.peakRssMiB ? summary.peakRssMiB.median + ' MiB' : '-' })
      }
    printTable(rows, [ { key: 'scenario', label: 'scenario' },
                       { key: 'role', label: 'role' },
                       { key: 'backend', label: 'backend' },
                       { key: 'status', label: 'status' },
                       { key: 'wall', label: 'wall', right: 1 },
                       { key: 'cpu', label: 'CPU', right: 1 },
                       { key: 'rss', label: 'peak RSS', right: 1 } ])
    console.log('  note: short processes can read 0 CPU/RSS when they finish between /proc samples')
  }
  if (result.metrics.protocol && (result.metrics.protocol.status != 'skipped')) {
    console.log('\nProtocol metrics (median; direct JSONL round-trips):')
    const rows = []

    for (const [ session, byRole ] of Object.entries(result.metrics.protocol.sessions))
      for (const [ role, m ] of Object.entries(byRole)) {
        const summary = m.summary || {}

        rows.push({ session,
                    role,
                    backend: m.backendName || role,
                    status: m.status,
                    wall: summary.wallMs ? summary.wallMs.median + ' ms' : '-',
                    first: summary.spawnToFirstResponseMs ? summary.spawnToFirstResponseMs.median + ' ms' : '-',
                    roundTrip: summary.meanRoundTripMs ? summary.meanRoundTripMs.median + ' ms' : '-',
                    maxRoundTrip: summary.maxRoundTripMs ? summary.maxRoundTripMs.median + ' ms' : '-' })
      }
    printTable(rows, [ { key: 'session', label: 'session' },
                       { key: 'role', label: 'role' },
                       { key: 'backend', label: 'backend' },
                       { key: 'status', label: 'status' },
                       { key: 'wall', label: 'session wall', right: 1 },
                       { key: 'first', label: 'first response', right: 1 },
                       { key: 'roundTrip', label: 'mean round-trip', right: 1 },
                       { key: 'maxRoundTrip', label: 'max round-trip', right: 1 } ])
  }
  if (result.failedChecks.length) {
    console.log('\nFailed checks:')
    for (const msg of result.failedChecks)
      console.log('  - ' + msg)
  }
  if (artifactState())
    console.log('\nMismatch artifacts: ' + toDisplayPath(artifactState()))
  if ((result.summary.status != 'pass') && tempRoot.length)
    console.log('Temporary run directory kept: ' + tempRoot)
  if (jsonPath)
    console.log('\nwrote ' + jsonPath)
  console.log('\nRESULT: ' + result.summary.status.toUpperCase())
}

function artifactState
() {
  return artifactsDir.length ? artifactsDir : null
}

async function main
() {
  const argv = Process.argv.slice(2)

  if ((argv.length == 0) || [ '-h', '--help', 'help' ].includes(argv[ 0 ])) {
    usage()
    return 0
  }
  const opts = parseOptions(argv, {
    name: 'value',
    bin: 'value',
    'baseline-bin': 'value',
    'build-cmd': 'value',
    'clean-cmd': 'value',
    'build-runs': 'value',
    'build-warmup': 'value',
    scenario: 'list',
    scenarios: 'value',
    json: 'value',
    runs: 'value',
    warmup: 'value',
    'protocol-runs': 'value',
    'protocol-warmup': 'value',
    timeout: 'value',
    'sample-ms': 'value',
    artifacts: 'value',
    'skip-protocol': 'bool',
    'skip-metrics': 'bool',
    transcript: 'bool',
    verbose: 'bool',
  })

  if (opts.help) {
    usage()
    return 0
  }
  const scenarios = selectScenarios(opts)
  const candidateBin = resolveBin(opts.bin, sliceBin)
  const baselineBin = resolveBin(opts['baseline-bin'], sliceBin)
  const candidateName = opts.name || ((opts.bin == null) ? 'c-baseline' : Path.basename(candidateBin))
  const scenarioRuns = intOpt(opts, 'runs', 5)
  const scenarioWarmup = intOpt(opts, 'warmup', 1)
  const protocolRuns = intOpt(opts, 'protocol-runs', 5)
  const protocolWarmup = intOpt(opts, 'protocol-warmup', 1)
  const buildRuns = intOpt(opts, 'build-runs', 3)
  const buildWarmup = intOpt(opts, 'build-warmup', 1)
  const timeout = intOpt(opts, 'timeout', defaultTimeoutMs)
  const sampleMs = intOpt(opts, 'sample-ms', 10)

  for (const [ key, value ] of [ [ 'runs', scenarioRuns ], [ 'warmup', scenarioWarmup ],
                                  [ 'protocol-runs', protocolRuns ], [ 'protocol-warmup', protocolWarmup ],
                                  [ 'build-runs', buildRuns ], [ 'build-warmup', buildWarmup ],
                                  [ 'timeout', timeout ], [ 'sample-ms', sampleMs ] ]) {
    if (value < 0)
      throw new UsageError('--' + key + ' must be >= 0')
  }
  if (scenarioRuns < 1)
    throw new UsageError('--runs must be >= 1')
  if (protocolRuns < 1)
    throw new UsageError('--protocol-runs must be >= 1')
  if (buildRuns < 1)
    throw new UsageError('--build-runs must be >= 1')
  if (timeout < 1)
    throw new UsageError('--timeout must be >= 1')
  if (sampleMs < 1)
    throw new UsageError('--sample-ms must be >= 1')
  if (opts._.length)
    throw new UsageError('unexpected argument: ' + opts._[ 0 ])
  opts.name = candidateName
  opts.timeout = timeout
  opts.runs = scenarioRuns
  opts.warmup = scenarioWarmup
  opts.protocolRuns = protocolRuns
  opts.protocolWarmup = protocolWarmup
  opts.buildRuns = buildRuns
  opts.buildWarmup = buildWarmup
  opts.sampleMs = sampleMs
  opts.buildCmd = opts['build-cmd'] || null
  opts.cleanCmd = opts['clean-cmd'] || null
  opts.skipProtocol = opts['skip-protocol'] ? 1 : 0
  opts.skipMetrics = opts['skip-metrics'] ? 1 : 0
  opts.transcript = opts.transcript ? 1 : 0
  opts.verbose = opts.verbose ? 1 : 0

  const startNs = Process.hrtime.bigint()
  const meta = machineMeta()
  const config = {
    backend: { name: candidateName,
               bin: candidateBin,
               displayBin: toDisplayPath(candidateBin) },
    baseline: { name: 'c-baseline',
                bin: baselineBin,
                displayBin: toDisplayPath(baselineBin) },
    scenarios: scenarios.map(s => ({ name: s.name, path: s.displayPath })),
    build: { cleanCmd: opts['clean-cmd'] || null,
             buildCmd: opts['build-cmd'] || null,
             runs: buildRuns,
             warmup: buildWarmup },
    measurement: { scenarioRuns,
                   scenarioWarmup,
                   protocolRuns,
                   protocolWarmup,
                   timeoutMs: timeout,
                   sampleMs,
                   skipProtocol: opts['skip-protocol'] ? 1 : 0,
                   skipMetrics: opts['skip-metrics'] ? 1 : 0 },
  }
  const result = {
    tool: 'trich-m2-bakeoff',
    version: 1,
    meta,
    config,
    metrics: { build: null, scenario: null, protocol: null },
    correctness: { status: 'fail', scenarios: null, protocol: null },
    failedChecks: [],
    summary: { status: 'fail' },
  }
  let jsonPath = null

  if (opts.json)
    jsonPath = Path.resolve(Process.cwd(), opts.json)
  try {
    makeTempRoot()
    result.metrics.build = measureBuild({ ...opts,
                                          buildCmd: opts['build-cmd'] || null,
                                          cleanCmd: opts['clean-cmd'] || null,
                                          buildRuns,
                                          buildWarmup,
                                          timeout,
                                          verbose: opts.verbose ? 1 : 0 })
    if (result.metrics.build.status == 'failed')
      addFailedCheck(result, 'build: ' + result.metrics.build.error)
    if (isExecutable(baselineBin) == 0)
      addFailedCheck(result, 'baseline backend not executable: ' + baselineBin +
                             ' (run make -C slice or build it before invoking)')
    if (isExecutable(candidateBin) == 0)
      addFailedCheck(result, 'candidate backend not executable: ' + candidateBin +
                             ' (build it with --build-cmd or make)')
    if (result.failedChecks.length)
      throw new Error('backend setup failed')

    const baselineCache = new Map()

    function getBaselineDirect
    (scenario) {
      if (baselineCache.has(scenario.name))
        return baselineCache.get(scenario.name)
      if (opts.verbose)
        console.error('baseline direct: ' + scenario.name)
      const dir = Path.join(tempRoot, 'baseline-direct', scenario.name.replace(/[^A-Za-z0-9._-]+/g, '_'))

      Fs.mkdirSync(dir, { recursive: true })
      const run = runDirect(baselineBin, scenario, dir, timeout)
      const outputs = inspectDirect(run)
      const entry = { scenario, run, outputs }

      baselineCache.set(scenario.name, entry)
      return entry
    }

    const scenarioResults = {}

    for (const scenario of scenarios) {
      if (opts.verbose)
        console.error('scenario correctness: ' + scenario.name)
      const baseDir = Path.join(tempRoot, 'scenarios', scenario.name.replace(/[^A-Za-z0-9._-]+/g, '_'), 'baseline')
      const candDir = Path.join(tempRoot, 'scenarios', scenario.name.replace(/[^A-Za-z0-9._-]+/g, '_'), 'candidate')
      const baselineRun = runDirect(baselineBin, scenario, baseDir, timeout)
      const baselineOut = inspectDirect(baselineRun)

      baselineCache.set(scenario.name, { scenario, run: baselineRun, outputs: baselineOut })
      const candidateRun = runDirect(candidateBin, scenario, candDir, timeout)
      const candidateOut = inspectDirect(candidateRun)
      const cmp = compareDirectOutputs(opts, scenario.name, baselineRun, baselineOut, candidateRun, candidateOut)

      scenarioResults[ scenario.name ] = {
        name: scenario.name,
        path: scenario.displayPath,
        status: cmp.status,
        baseline: outputDescription(baselineOut, baselineRun),
        candidate: outputDescription(candidateOut, candidateRun),
        checks: cmp.checks,
        mismatches: cmp.mismatches,
      }
      if (cmp.status != 'pass')
        addFailedCheck(result, 'scenario ' + scenario.name + ': ' + summarizeMismatch(cmp))
    }
    result.correctness.scenarios = scenarioResults
    if (opts['skip-protocol'] == null) {
      result.correctness.protocol = await runProtocolCorrectness(opts, { name: candidateName, bin: candidateBin },
                                                                 tempRoot, getBaselineDirect)
      for (const s of Object.values(result.correctness.protocol.sessions))
        if (s.status != 'pass')
          addFailedCheck(result, 'protocol ' + s.name + ': ' + summarizeProtocolMismatch(s))
    }
    else
      result.correctness.protocol = { status: 'skipped', reason: '--skip-protocol', sessions: {} }
    result.correctness.status = Object.values(scenarioResults).every(s => s.status == 'pass') &&
      ((opts['skip-protocol'] != null) || (result.correctness.protocol.status == 'pass'))
      ? 'pass' : 'fail'

    if (opts['skip-metrics'] == null) {
      const roles = [ { key: 'baseline', name: config.baseline.name, bin: baselineBin },
                      { key: 'candidate', name: candidateName, bin: candidateBin } ]
      result.metrics.scenario = await measureScenarioMetrics(opts, scenarios, roles, tempRoot)
      if (result.metrics.scenario.status != 'ok')
        addFailedCheck(result, 'scenario metrics: one or more measurement runs failed')
      if (opts['skip-protocol'] == null) {
        result.metrics.protocol = await measureProtocolMetrics(opts, roles, tempRoot)
        if (result.metrics.protocol.status != 'ok')
          addFailedCheck(result, 'protocol metrics: one or more measurement runs failed')
      }
      else
        result.metrics.protocol = { status: 'skipped', reason: '--skip-protocol', sessions: {} }
    }
    else {
      result.metrics.scenario = { status: 'skipped', reason: '--skip-metrics', scenarios: {} }
      result.metrics.protocol = { status: 'skipped', reason: '--skip-metrics', sessions: {} }
    }
  }
  catch (err) {
    if (result.failedChecks.length == 0)
      addFailedCheck(result, String(err && err.message ? err.message : err))
    if (opts.verbose)
      console.error(err && err.stack ? err.stack : String(err))
  }
  result.meta.loadavgAtEnd = Os.loadavg().map(v => round(v, 2))
  result.meta.durationMs = round(Number(Process.hrtime.bigint() - startNs) / 1e6, 1)
  const buildOk = (result.metrics.build == null) || (result.metrics.build.status != 'failed')
  const metricsOk = ((result.metrics.scenario == null) || (result.metrics.scenario.status == 'ok' || result.metrics.scenario.status == 'skipped')) &&
    ((result.metrics.protocol == null) || (result.metrics.protocol.status == 'ok' || result.metrics.protocol.status == 'skipped'))
  const correctnessOk = (result.correctness.status == 'pass') && (result.failedChecks.length == 0)

  result.summary = {
    status: (correctnessOk && buildOk && metricsOk && (result.failedChecks.length == 0)) ? 'pass' : 'fail',
    correctness: result.correctness.status,
    build: result.metrics.build ? result.metrics.build.status : 'skipped',
    scenarioMetrics: result.metrics.scenario ? result.metrics.scenario.status : 'skipped',
    protocolMetrics: result.metrics.protocol ? result.metrics.protocol.status : 'skipped',
    failedCheckCount: result.failedChecks.length,
  }
  if (result.summary.status != 'pass')
    cleanupTemp = 0
  if (artifactsDir.length)
    result.meta.artifactsDir = toDisplayPath(artifactsDir)
  if ((result.summary.status != 'pass') && tempRoot.length)
    result.meta.tempRoot = tempRoot
  if (jsonPath) {
    Fs.mkdirSync(Path.dirname(jsonPath), { recursive: true })
    Fs.writeFileSync(jsonPath, JSON.stringify(result, null, 2) + '\n')
  }
  printResult(result, jsonPath ? toDisplayPath(jsonPath) : null)
  return result.summary.status == 'pass' ? 0 : 1
}

function summarizeMismatch
(cmp) {
  const failed = Object.entries(cmp.checks)
    .filter(([ , v ]) => v != true)
    .map(([ k ]) => k)

  if (failed.length)
    return failed.join(', ')
  return cmp.mismatches.map(m => m.kind + (m.path ? ':' + m.path : '')).join('; ')
}

function summarizeProtocolMismatch
(session) {
  const failed = Object.entries(session.checks)
    .filter(([ , v ]) => v != true)
    .map(([ k ]) => k)

  return failed.length ? failed.join(', ') : 'see mismatches'
}

try {
  Process.exit(await main())
}
catch (err) {
  if (err instanceof UsageError) {
    console.error('bakeoff: ' + err.message)
    console.error('run with --help for usage')
    Process.exit(2)
  }
  console.error('bakeoff: ' + (err && err.stack ? err.stack : String(err)))
  cleanup()
  Process.exit(1)
}
