#!/usr/bin/env node

// Self-test for perf-gate.mjs (todo 028, hardened in todo 043/057/082). Not part of
// make check or hooks.
//
// Checks:
//   - every committed forward artifact passes against itself (latency digest,
//     build-loop, host-tests, test-suite, fast/full test-gate) and prints deltas
//   - committed result metadata is path/token/typed-text free with clean
//     provenance at a full commit reachable from main; a fabricated/unreachable
//     hash fails the forward provenance validator
//   - a synthetic structural failure (dropped input) fails structurally
//   - a synthetic 10x timing regression fails with a clear per-metric delta
//   - flag and env threshold overrides allow the synthetic regression
//   - missing scenario compatibility fields and malformed input/digest schema
//     fail structurally
//   - synthetic host-tests failure and test-suite timing regression/override
//     exercise the other comparator kinds
//   - test-suite failures are checked structurally, including non-empty
//     failures and missing/malformed fields
//   - build-loop D12 gate pass 1 -> 0 fails explicitly even when generic
//     timing thresholds alone would allow the median

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoDir = Path.dirname(here)
const gate = Path.join(here, 'perf-gate.mjs')
const provenanceCheck = Path.join(here, 'check-perf-provenance.mjs')
const buildProvenanceCheck = Path.join(here, 'check-build-provenance.mjs')
const launcherProvenanceCheck = Path.join(here, 'check-launcher-provenance.mjs')
const resultsDir = Path.join(here, 'results')
const latencyFile = Path.join(resultsDir, 'latency-current.json')
const buildLoopFile = Path.join(resultsDir, 'build-loop-current.json')
const hostTestsFile = Path.join(resultsDir, 'host-tests-current.json')
const testSuiteFile = Path.join(resultsDir, 'test-suite-current.json')
const m5PerfFile = Path.join(resultsDir, 'm5-perf-current.json')
const testGateFastFile = Path.join(resultsDir, 'test-gate-fast-current.json')
const testGateFullFile = Path.join(resultsDir, 'test-gate-full-current.json')
const initBeforeFile = Path.join(resultsDir, 'init-config-startup-before.json')
const initAfterFile = Path.join(resultsDir, 'init-config-startup-after.json')
const launcherBeforeFile = Path.join(resultsDir, 'launcher-029-before.json')
const launcherAfterFile = Path.join(resultsDir, 'launcher-029-after.json')
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tempDir = Fs.mkdtempSync(Path.join(tmpBase, 'perf-gate-selftest-'))
let failures = 0
let checks = 0

function cleanup
() {
  try {
    Fs.rmSync(tempDir, { recursive: true, force: true })
  }
  catch {
  }
}

Process.on('exit', cleanup)

function readJson
(file) {
  return JSON.parse(Fs.readFileSync(file, 'utf8'))
}

function writeJson
(name, data) {
  const file = Path.join(tempDir, name)

  Fs.writeFileSync(file, JSON.stringify(data, null, 2) + '\n')
  return file
}

function clone
(data) {
  return JSON.parse(JSON.stringify(data))
}

function gitRepo
(args) {
  return spawnSync('git', [ '-C', repoDir, ...args ], { encoding: 'utf8' })
}

function runGate
(args, env) {
  const r = spawnSync(Process.execPath, [ gate ].concat(args), {
    encoding: 'utf8',
    env: env || Process.env,
    maxBuffer: 64 * 1024 * 1024
  })

  if (r.error)
    throw r.error
  return { status: r.status, stdout: r.stdout || '', stderr: r.stderr || '' }
}

function check
(name, ok, detail) {
  checks++
  if (ok) {
    console.log('perf-gate-selftest: PASS ' + name)
    return
  }
  failures++
  console.log('perf-gate-selftest: FAIL ' + name + (detail ? ': ' + detail : ''))
}

const latency = readJson(latencyFile)
const selfJson = Path.join(tempDir, 'self.json')

{
  const r = runGate([ '--baseline', latencyFile, '--current', latencyFile, '--json', selfJson ])
  const sum = readJson(selfJson)

  check('latency self-baseline passes', r.status == 0 && sum.ok == 1 &&
    sum.structural_failures.length == 0 && sum.timing_failures.length == 0,
    'status=' + r.status + ' ok=' + sum.ok)
  check('latency self output includes per-metric deltas',
    /perf-gate: typing-smallfile-legacy render_ms p50=.*->/.test(r.stdout) &&
    sum.deltas.length > 0,
    'deltas=' + sum.deltas.length)
}

{
  const bad = clone(latency)

  bad.scenarios[0].runs[0].dropped_inputs = 1
  const file = writeJson('structural.json', bad)
  const json = Path.join(tempDir, 'structural-gate.json')
  const r = runGate([ '--baseline', latencyFile, '--current', file, '--json', json ])
  const sum = readJson(json)
  const hit = sum.structural_failures.find(f => f.code == 'dropped_inputs')

  check('synthetic structural failure fails structurally',
    r.status == 1 && sum.ok == 0 && hit != null && sum.timing_failures.length == 0 &&
    /FAIL STRUCTURAL dropped_inputs/.test(r.stdout),
    'status=' + r.status + ' codes=' + sum.structural_failures.map(f => f.code).join(','))
}

{
  const bad = clone(latency)
  const scen = bad.scenarios.find(s => s.name == 'typing-smallfile-legacy')

  scen.metrics.all.render_ms.p95_ms = scen.metrics.all.render_ms.p95_ms * 10
  const file = writeJson('timing.json', bad)
  const json = Path.join(tempDir, 'timing-gate.json')
  const r = runGate([ '--baseline', latencyFile, '--current', file, '--json', json ])
  const sum = readJson(json)
  const hit = sum.timing_failures.find(f => f.code == 'latency_regression' &&
    f.metric == 'all.render_ms' && f.stat == 'p95_ms')
  const delta = sum.deltas.find(d => d.scenario == 'typing-smallfile-legacy' &&
    d.metric == 'all.render_ms' && d.stat == 'p95_ms' && d.regressed == 1)

  check('synthetic large timing regression fails with delta',
    r.status == 1 && sum.ok == 0 && sum.structural_failures.length == 0 &&
    hit != null && delta != null && delta.current > delta.baseline &&
    /FAIL TIMING latency_regression/.test(r.stdout) &&
    /typing-smallfile-legacy render_ms .*p95=.*->/.test(r.stdout),
    'status=' + r.status + ' timing=' + sum.timing_failures.length)
}

{
  const file = Path.join(tempDir, 'timing.json')
  const json = Path.join(tempDir, 'override-flag-gate.json')
  const r = runGate([ '--baseline', latencyFile, '--current', file,
    '--latency-pct', '2000', '--latency-floor-ms', '0', '--json', json ])
  const sum = readJson(json)

  check('flag threshold override allows regression',
    r.status == 0 && sum.ok == 1 && sum.timing_failures.length == 0 &&
    sum.thresholds.latency_pct == 2000 && sum.thresholds.latency_floor_ms == 0,
    'status=' + r.status + ' timing=' + sum.timing_failures.length)
}

{
  const file = Path.join(tempDir, 'timing.json')
  const json = Path.join(tempDir, 'override-env-gate.json')
  const env = { ...Process.env, TRICH_PERF_LATENCY_PCT: '2000', TRICH_PERF_LATENCY_FLOOR_MS: '0' }
  const r = runGate([ '--baseline', latencyFile, '--current', file, '--json', json ], env)
  const sum = readJson(json)

  check('env threshold override allows regression',
    r.status == 0 && sum.ok == 1 && sum.timing_failures.length == 0 &&
    sum.thresholds.latency_pct == 2000 && sum.thresholds.latency_floor_ms == 0,
    'status=' + r.status + ' timing=' + sum.timing_failures.length)
}

{
  const json = Path.join(tempDir, 'build-self.json')
  const r = runGate([ '--baseline', buildLoopFile, '--current', buildLoopFile, '--json', json ])
  const sum = readJson(json)

  check('build-loop self-baseline passes',
    r.status == 0 && sum.ok == 1 && sum.kind == 'build-loop' && sum.deltas.length > 0,
    'status=' + r.status + ' deltas=' + sum.deltas.length)
}

{
  const json = Path.join(tempDir, 'host-self.json')
  const r = runGate([ '--baseline', hostTestsFile, '--current', hostTestsFile, '--json', json ])
  const sum = readJson(json)

  check('committed host-tests baseline passes against itself',
    r.status == 0 && sum.ok == 1 && sum.kind == 'host-tests' && sum.deltas.length > 0,
    'status=' + r.status + ' deltas=' + sum.deltas.length)
}

{
  const json = Path.join(tempDir, 'suite-self.json')
  const r = runGate([ '--baseline', testSuiteFile, '--current', testSuiteFile, '--json', json ])
  const sum = readJson(json)

  check('committed test-suite baseline passes against itself',
    r.status == 0 && sum.ok == 1 && sum.kind == 'test-suite' && sum.deltas.length > 0,
    'status=' + r.status + ' deltas=' + sum.deltas.length)
}

{
  for (const [ label, file ] of [ [ 'fast', testGateFastFile ], [ 'full', testGateFullFile ] ]) {
    const json = Path.join(tempDir, 'gate-' + label + '-self.json')
    const r = runGate([ '--baseline', file, '--current', file, '--json', json ])
    const sum = readJson(json)

    check('committed test-gate ' + label + ' baseline passes against itself',
      r.status == 0 && sum.ok == 1 && sum.kind == 'test-gate' &&
      sum.structural_failures.length == 0 && sum.timing_failures.length == 0 &&
      sum.deltas.length > 0,
      'status=' + r.status + ' ok=' + sum.ok + ' deltas=' + sum.deltas.length)
  }
}

{
  const top = [ 'test-clipboard.sh', 'test-saveas.sh', 'test-editops.sh', 'test-keys.sh' ]
    .map(name => ({ name, status: 'pass', wall_ms: 1000, exit_code: 0 }))
  const logic = Array.from({ length: 54 }, (_, i) => ({
    id: String(i + 1), name: 'stage ' + (i + 1), status: 'pass', wall_ms: 100
  }))
  const m5 = Array.from({ length: 11 }, (_, i) => ({
    name: i == 0 ? 'build' : 'stage-' + i, status: 'pass', wall_ms: 200
  })).concat([ { name: 'm5-workflow', status: 'skip', wall_ms: 0 } ])
  const timedSuite = {
    schema: 'trich-test-suite/v1',
    ok: 1,
    failures: [],
    metrics: { host_full_check_equivalent_wall_ms: 10000, logic_go_test_wall_ms: 5400 },
    meta: { capture_mode: 'routine', host_jobs: 2, lock_wait_ms: 0 },
    top_level_scripts: top,
    logic_go_stages: logic,
    logic_go_stage_count: 54,
    m5_check_stages: m5
  }
  const timedFile = writeJson('suite-timed.json', timedSuite)
  const json = Path.join(tempDir, 'suite-timed-gate.json')
  const r = runGate([ '--baseline', timedFile, '--current', timedFile, '--json', json ])
  const sum = readJson(json)

  check('test-suite additive timing schema self-baseline passes',
    r.status == 0 && sum.ok == 1 && sum.kind == 'test-suite' && sum.deltas.length > 0 &&
    sum.current.capture_mode == 'routine' && sum.current.host_jobs == 2,
    'status=' + r.status + ' deltas=' + sum.deltas.length)

  const timedHost = {
    schema: 'trich-host-tests/v1',
    fast: false,
    with_toplevel: true,
    selected: 69,
    feature_selected: 65,
    toplevel_selected: 4,
    skipped: 0,
    total_wall_ms: 69000,
    scripts: Array.from({ length: 65 }, (_, i) => ({
      name: String(i).padStart(3, '0') + '-feature.sh', kind: 'feature',
      status: 'pass', wall_ms: 1000, exit_code: 0
    })).concat(top.map(s => ({ ...s, kind: 'toplevel' })))
  }
  const timedHostFile = writeJson('host-timed.json', timedHost)
  const hostResult = runGate([ '--baseline', timedHostFile, '--current', timedHostFile ])

  check('host-tests additive kind/toplevel timing schema self-baseline passes',
    hostResult.status == 0 && hostResult.stdout.includes('perf-gate: PASS'),
    'status=' + hostResult.status)
}

{
  const gateBase = {
    schema: 'trich-test-gate/v1',
    timestamp: '2026-12-23T00:00:00.000Z',
    mode: 'fast',
    tier: 'fast',
    ok: 1,
    failures: [],
    meta: { elapsed_ms: 10000, lock_wait_ms: 0 },
    selected: {
      orchestrator: [ 'build', 'logic-go', 'host-wayland', 'm5' ],
      'logic-go': [ 1, 2, 3 ], 'host-wayland': [ '010-core-host.sh' ],
      m5: [ 'build', 'fixture' ]
    },
    skipped: { 'logic-go': [ 4 ], 'host-wayland': [ '020-service-client.sh' ], m5: [ 'oracle' ] },
    coverage: {
      schema: 'trich-test-coverage/v1',
      ok: 1,
      parity_ok: true,
      counts: {
        host_full: 70, host_fast: 12, logic_full: 54, logic_fast: 26,
        m5_full: 11, m5_fast: 4, full_total: 135, fast_total: 42
      }
    },
    stages: [
      { name: 'build', status: 'pass', exit_code: 0, wall_ms: 500, cpu_ms: 400 },
      { name: 'logic-go', status: 'pass', exit_code: 0, wall_ms: 7000, cpu_ms: 20000 },
      { name: 'host-wayland', status: 'pass', exit_code: 0, wall_ms: 9000, cpu_ms: 1500 },
      { name: 'm5', status: 'pass', exit_code: 0, wall_ms: 1000, cpu_ms: 500 }
    ]
  }
  const gateBaseFile = writeJson('gate-base.json', gateBase)
  const self = runGate([ '--baseline', gateBaseFile, '--current', gateBaseFile ])

  check('synthetic test-gate baseline passes against itself',
    self.status == 0 && /perf-gate: PASS/.test(self.stdout), 'status=' + self.status)

  const dropped = clone(gateBase)
  dropped.coverage.counts.host_full = 69
  dropped.coverage.counts.fast_total = 41
  dropped.selected['host-wayland'] = []
  const droppedFile = writeJson('gate-coverage-drop.json', dropped)
  const rDrop = runGate([ '--baseline', gateBaseFile, '--current', droppedFile ])
  check('test-gate coverage-count drop fails structurally',
    rDrop.status == 1 && /FAIL STRUCTURAL coverage_dropped/.test(rDrop.stdout) &&
    /host_full dropped 70 -> 69/.test(rDrop.stdout) &&
    /host-wayland selected entries missing/.test(rDrop.stdout),
    'status=' + rDrop.status)

  const extraSkip = clone(gateBase)
  extraSkip.skipped['logic-go'] = [ 4, 5 ]
  const extraSkipFile = writeJson('gate-unexpected-skip.json', extraSkip)
  const rSkip = runGate([ '--baseline', gateBaseFile, '--current', extraSkipFile ])
  check('test-gate unexpected skip fails structurally',
    rSkip.status == 1 && /FAIL STRUCTURAL unexpected_skip/.test(rSkip.stdout),
    'status=' + rSkip.status)

  const failedStage = clone(gateBase)
  failedStage.ok = 0
  failedStage.failed_stage = 'host-wayland'
  failedStage.failures = [ { stage: 'host-wayland', status: 'fail', message: 'boom' } ]
  failedStage.stages[2].status = 'fail'
  const failedStageFile = writeJson('gate-stage-fail.json', failedStage)
  const rFail = runGate([ '--baseline', gateBaseFile, '--current', failedStageFile ])
  check('test-gate failed stage/failure list fails structurally',
    rFail.status == 1 && /FAIL STRUCTURAL gate_failed/.test(rFail.stdout) &&
    /FAIL STRUCTURAL stage_failed/.test(rFail.stdout),
    'status=' + rFail.status)

  const slow = clone(gateBase)
  slow.meta.elapsed_ms = 40000
  slow.stages[2].wall_ms = 30000
  const slowFile = writeJson('gate-slow.json', slow)
  const rSlow = runGate([ '--baseline', gateBaseFile, '--current', slowFile ])
  const json = Path.join(tempDir, 'gate-slow-summary.json')
  const rSlowOverride = runGate([ '--baseline', gateBaseFile, '--current', slowFile,
    '--gate-pct', '400', '--gate-floor-ms', '0', '--gate-stage-pct', '400',
    '--gate-stage-floor-ms', '0', '--json', json ])
  const sum = readJson(json)
  check('test-gate wall regression fails and flag override allows it',
    rSlow.status == 1 && /FAIL TIMING gate_regression/.test(rSlow.stdout) &&
    /FAIL TIMING gate_stage_regression/.test(rSlow.stdout) &&
    rSlowOverride.status == 0 && sum.ok == 1 && sum.thresholds.gate_pct == 400,
    'status=' + rSlow.status + '/' + rSlowOverride.status)

  const cpuSlow = clone(gateBase)
  cpuSlow.stages[1].cpu_ms = 60000
  const cpuSlowFile = writeJson('gate-cpu-slow.json', cpuSlow)
  const rCpu = runGate([ '--baseline', gateBaseFile, '--current', cpuSlowFile ])
  const rCpuEnv = spawnSync(Process.execPath, [ gate,
    '--baseline', gateBaseFile, '--current', cpuSlowFile ], {
    encoding: 'utf8',
    env: { ...Process.env, TRICH_PERF_GATE_PCT: '400', TRICH_PERF_GATE_CPU_FLOOR_MS: '0',
           TRICH_PERF_GATE_STAGE_PCT: '400' },
    maxBuffer: 64 * 1024 * 1024
  })
  check('test-gate CPU regression fails and env override allows it',
    rCpu.status == 1 && /FAIL TIMING gate_regression/.test(rCpu.stdout) &&
    /total_cpu_ms/.test(rCpu.stdout) && rCpuEnv.status == 0,
    'status=' + rCpu.status + '/' + rCpuEnv.status)

  const badSchema = clone(gateBase)
  delete badSchema.stages[0].cpu_ms
  delete badSchema.coverage.counts.logic_full
  const badSchemaFile = writeJson('gate-bad-schema.json', badSchema)
  const rSchema = runGate([ '--baseline', gateBaseFile, '--current', badSchemaFile ])
  check('malformed test-gate schema fails structurally',
    rSchema.status == 1 && /FAIL STRUCTURAL schema/.test(rSchema.stdout),
    'status=' + rSchema.status)
}

{
  const artifacts = [
    latencyFile, buildLoopFile, hostTestsFile, testSuiteFile, m5PerfFile,
    testGateFastFile, testGateFullFile
  ]
  const allResultFiles = Fs.readdirSync(resultsDir)
    .filter(name => name.endsWith('.json'))
    .sort()
    .map(name => Path.join(resultsDir, name))
  const badPaths = []
  const badTokens = []
  const badTyped = []
  const badProvenance = []
  const forbiddenPath = /\/home\/|\/root\/|\/tmp\/|\/usr\/|\/opt\/|\/var\/|\/etc\/|\/nix\/|\/private\/|\/mnt\/|worktrees|file:\/\//i
  const forbiddenToken = /\b(token|secret|password|credential)\b/i
  const tokenLabelPath = /^(?:\.(?:slowest\.)?(?:logic_go_stages|m5_check_stages|top_level_scripts)\[\d+\]\.name|\.components\.(?:logic_go\.(?:stages|slowest)|host_wayland\.(?:scripts|slowest)|m5\.(?:stages|slowest))\[\d+\]\.name)$/
  const typedNeedles = [ 'ZqNoLeak9', 'cockpit-edit-marker', 'stream delta ', 'streamed text complete' ]
  const scanStrings = (value, fn, at = '') => {
    if (typeof value == 'string')
      fn(value, at)
    else if (Array.isArray(value)) {
      for (let i = 0; i < value.length; i++)
        scanStrings(value[ i ], fn, at + '[' + i + ']')
    }
    else if (value != null && typeof value == 'object') {
      for (const key of Object.keys(value)) {
        fn(key, at + '<key>')
        scanStrings(value[ key ], fn, at + '.' + key)
      }
    }
  }
  const hasForbiddenToken = (text) => {
    let parsed
    try { parsed = JSON.parse(text) } catch { return forbiddenToken.test(text) }
    let found = false
    scanStrings(parsed, (value, at) => {
      if (found) return
      if (forbiddenToken.test(value) && tokenLabelPath.test(at) == false)
        found = true
    })
    return found
  }

  for (const file of allResultFiles) {
    const text = Fs.readFileSync(file, 'utf8')
    const base = Path.basename(file)

    if (forbiddenPath.test(text))
      badPaths.push(base)
    if (hasForbiddenToken(text))
      badTokens.push(base)
    for (const needle of typedNeedles)
      if (text.includes(needle))
        badTyped.push(base + ': ' + needle)
  }
  for (const file of artifacts) {
    const data = JSON.parse(Fs.readFileSync(file, 'utf8'))
    const meta = data.meta || {}
    const base = Path.basename(file)
    const head = String(meta.gitHead || '')

    if (/^[0-9a-f]{40}$/.test(head) == false)
      badProvenance.push(base + ':gitHead')
    else {
      if (gitRepo([ 'cat-file', '-e', head + '^{commit}' ]).status != 0)
        badProvenance.push(base + ':gitHead-missing')
      if (gitRepo([ 'merge-base', '--is-ancestor', head, 'main' ]).status != 0 &&
          gitRepo([ 'merge-base', '--is-ancestor', head, 'HEAD' ]).status != 0)
        badProvenance.push(base + ':gitHead-unreachable')
    }
    if (meta.gitStatus != 'clean')
      badProvenance.push(base + ':gitStatus')
    if (Array.isArray(meta.loadavgAtStart) == false || Array.isArray(meta.loadavgAtEnd) == false)
      badProvenance.push(base + ':loadavg')
  }
  check('committed result JSONs are path/token/typed-text free',
    badPaths.length == 0 && badTokens.length == 0 && badTyped.length == 0,
    'paths=' + badPaths.join(',') + ' tokens=' + badTokens.join(',') +
    ' typed=' + badTyped.join(','))
  check('committed forward artifacts record clean reachable-main commit/status/load provenance',
    badProvenance.length == 0, 'bad=' + badProvenance.join(','))
}

{
  const r = spawnSync(Process.execPath, [ provenanceCheck ], {
    encoding: 'utf8',
    maxBuffer: 64 * 1024 * 1024
  })

  check('committed forward provenance validator passes',
    r.status == 0 && /perf provenance check: PASS/.test(r.stdout || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))

  const tmpResults = Path.join(tempDir, 'bad-provenance-results')

  Fs.mkdirSync(tmpResults, { recursive: true })
  for (const file of [ latencyFile, buildLoopFile, hostTestsFile, testSuiteFile, m5PerfFile,
                       testGateFastFile, testGateFullFile ])
    Fs.copyFileSync(file, Path.join(tmpResults, Path.basename(file)))
  const badLatency = clone(latency)

  badLatency.meta.gitHead = 'deadbeef'.repeat(5)
  Fs.writeFileSync(Path.join(tmpResults, 'latency-current.json'),
    JSON.stringify(badLatency, null, 2) + '\n')
  const r2 = spawnSync(Process.execPath, [ provenanceCheck, '--results-dir', tmpResults ], {
    encoding: 'utf8',
    maxBuffer: 64 * 1024 * 1024
  })

  check('fabricated/unreachable gitHead fails provenance validation',
    r2.status == 1 &&
    /FAIL latency-current\.json: gitHead commit exists/.test(r2.stderr || '') &&
    /FAIL latency-current\.json: gitHead is reachable from main/.test(r2.stderr || ''),
    'status=' + r2.status + ' stderr=' + String(r2.stderr || '').slice(-300))
}

{
  const r = spawnSync(Process.execPath, [ buildProvenanceCheck ], {
    encoding: 'utf8',
    maxBuffer: 64 * 1024 * 1024
  })

  check('committed build-loop provenance check passes',
    r.status == 0 && /build provenance check: PASS/.test(r.stdout || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const bad = clone(latency)

  delete bad.scenarios[0].syntax
  const file = writeJson('missing-compat.json', bad)
  const json = Path.join(tempDir, 'missing-compat-gate.json')
  const r = runGate([ '--baseline', latencyFile, '--current', file, '--json', json ])
  const sum = readJson(json)

  check('missing scenario compatibility field fails structurally',
    r.status == 1 && sum.ok == 0 && sum.timing_failures.length == 0 &&
    sum.structural_failures.some(f => f.code == 'schema' || f.code == 'incompatible_scenario'),
    'status=' + r.status + ' codes=' + sum.structural_failures.map(f => f.code).join(','))
}

{
  const bad = clone(latency)

  delete bad.scenarios[0].metrics.all
  bad.scenarios[0].runs[0].meta = null
  const file = writeJson('bad-digest-schema.json', bad)
  const json = Path.join(tempDir, 'bad-digest-gate.json')
  const r = runGate([ '--baseline', latencyFile, '--current', file, '--json', json ])
  const sum = readJson(json)
  const schemaHits = sum.structural_failures.filter(f => f.code == 'schema')

  check('malformed latency digest schema fails structurally',
    r.status == 1 && sum.ok == 0 && schemaHits.length >= 2 && sum.timing_failures.length == 0,
    'status=' + r.status + ' schema=' + schemaHits.length)
}

{
  const bad = clone(latency)

  delete bad.scenarios[0].metrics.all.render_ms
  const file = writeJson('bad-metric-schema.json', bad)
  const json = Path.join(tempDir, 'bad-metric-gate.json')
  const r = runGate([ '--baseline', latencyFile, '--current', file, '--json', json ])
  const sum = readJson(json)

  check('malformed latency metric stats fail structurally',
    r.status == 1 && sum.ok == 0 &&
    sum.structural_failures.some(f => f.code == 'missing_metric' || f.code == 'schema'),
    'status=' + r.status + ' codes=' + sum.structural_failures.map(f => f.code).join(','))

  const badStat = clone(latency)

  delete badStat.scenarios[0].metrics.all.render_ms.p50_ms
  badStat.scenarios[0].metrics.all.render_ms.p95_ms = 'slow'
  const statFile = writeJson('bad-metric-stat.json', badStat)
  const statJson = Path.join(tempDir, 'bad-metric-stat-gate.json')
  const r2 = runGate([ '--baseline', latencyFile, '--current', statFile, '--json', statJson ])
  const sum2 = readJson(statJson)

  check('missing/non-numeric metric stat fields fail schema validation',
    r2.status == 1 && sum2.ok == 0 &&
    sum2.structural_failures.filter(f => f.code == 'schema').length >= 2 &&
    sum2.timing_failures.length == 0,
    'status=' + r2.status + ' schema=' + sum2.structural_failures.filter(f => f.code == 'schema').length)
}

{
  const base = clone(readJson(buildLoopFile))
  const cur = clone(base)
  const gate = cur.gates.host_incremental

  base.gates.host_incremental.pass = 1
  base.gates.host_incremental.median_wall_ms = 1350
  gate.pass = 0
  gate.median_wall_ms = 2050
  cur.host.median_wall_ms = 2050
  const baseFile = writeJson('build-gate-base.json', base)
  const curFile = writeJson('build-gate-cur.json', cur)
  const json = Path.join(tempDir, 'build-gate-gate.json')
  const r = runGate([ '--baseline', baseFile, '--current', curFile, '--json', json ])
  const sum = readJson(json)
  const hit = sum.timing_failures.find(f => f.code == 'build_gate_regressed')
  const generic = sum.timing_failures.find(f => f.code == 'build_regression')

  check('build-loop D12 gate pass->fail fails explicitly',
    r.status == 1 && sum.ok == 0 && hit != null && generic == null &&
    /FAIL TIMING build_gate_regressed/.test(r.stdout),
    'status=' + r.status + ' timing=' + sum.timing_failures.map(f => f.code).join(','))
}

{
  const bad = clone(readJson(buildLoopFile))

  delete bad.gates.go_incremental.median_wall_ms
  const file = writeJson('bad-build-schema.json', bad)
  const json = Path.join(tempDir, 'bad-build-gate.json')
  const r = runGate([ '--baseline', buildLoopFile, '--current', file, '--json', json ])
  const sum = readJson(json)

  check('malformed build-loop schema fails structurally',
    r.status == 1 && sum.ok == 0 &&
    sum.structural_failures.some(f => f.code == 'schema'),
    'status=' + r.status + ' codes=' + sum.structural_failures.map(f => f.code).join(','))
}

{
  const bad = clone(readJson(hostTestsFile))

  delete bad.scripts[0].wall_ms
  const file = writeJson('bad-host-schema.json', bad)
  const json = Path.join(tempDir, 'bad-host-gate.json')
  const r = runGate([ '--baseline', hostTestsFile, '--current', file, '--json', json ])
  const sum = readJson(json)

  check('malformed host-tests schema fails structurally',
    r.status == 1 && sum.ok == 0 &&
    sum.structural_failures.some(f => f.code == 'schema'),
    'status=' + r.status + ' codes=' + sum.structural_failures.map(f => f.code).join(','))
}

{
  const htBase = {
    schema: 'trich-host-tests/v1',
    fast: false,
    selected: 1,
    total_wall_ms: 1000,
    scripts: [ { name: '010-core-host.sh', status: 'pass', wall_ms: 1000, exit_code: 0 } ]
  }
  const htBad = clone(htBase)

  htBad.scripts[0].status = 'fail'
  htBad.scripts[0].exit_code = 1
  const baseFile = writeJson('host-base.json', htBase)
  const badFile = writeJson('host-bad.json', htBad)
  const pass = runGate([ '--baseline', baseFile, '--current', baseFile ])
  const r = runGate([ '--baseline', baseFile, '--current', badFile ])
  const hit = /FAIL STRUCTURAL script_failed/.test(r.stdout)

  check('synthetic host-tests baseline passes against itself',
    pass.status == 0, 'status=' + pass.status)
  check('synthetic host-tests failure fails structurally',
    r.status == 1 && hit, 'status=' + r.status)
}

{
  const suiteBase = {
    schema: 'trich-test-suite/v1',
    ok: 1,
    failures: [],
    metrics: { host_full_check_equivalent_wall_ms: 10000, m5_check_wall_ms: 5000 }
  }
  const suiteCur = clone(suiteBase)

  suiteCur.metrics.host_full_check_equivalent_wall_ms = 30000
  const baseFile = writeJson('suite-base.json', suiteBase)
  const curFile = writeJson('suite-current.json', suiteCur)
  const r = runGate([ '--baseline', baseFile, '--current', curFile ])
  const hit = /FAIL TIMING suite_regression/.test(r.stdout)

  check('synthetic test-suite timing regression fails',
    r.status == 1 && hit, 'status=' + r.status)

  const json = Path.join(tempDir, 'suite-override.json')
  const r2 = runGate([ '--baseline', baseFile, '--current', curFile,
    '--test-pct', '300', '--test-floor-ms', '1000', '--json', json ])
  const sum = readJson(json)

  check('test-suite threshold override allows regression',
    r2.status == 0 && sum.ok == 1 && sum.timing_failures.length == 0,
    'status=' + r2.status)
}

{
  const suiteBase = {
    schema: 'trich-test-suite/v1',
    ok: 1,
    failures: [],
    metrics: { host_full_check_equivalent_wall_ms: 10000 }
  }
  const withFailures = clone(suiteBase)

  withFailures.failures = [ 'logic-go stage 4 failed' ]
  const baseFile = writeJson('suite-fail-base.json', suiteBase)
  const failFile = writeJson('suite-failures.json', withFailures)
  const r = runGate([ '--baseline', baseFile, '--current', failFile ])
  const json = Path.join(tempDir, 'suite-failures-gate.json')
  const r2 = runGate([ '--baseline', baseFile, '--current', failFile, '--json', json ])
  const sum = readJson(json)

  check('test-suite non-empty failures fail structurally',
    r.status == 1 && /FAIL STRUCTURAL suite_failed/.test(r.stdout) &&
    r2.status == 1 && sum.structural_failures.some(f => f.code == 'suite_failed'),
    'status=' + r.status)

  const missing = clone(suiteBase)

  delete missing.failures
  const missingFile = writeJson('suite-missing-failures.json', missing)
  const r3 = runGate([ '--baseline', baseFile, '--current', missingFile ])

  check('test-suite missing failures field fails schema validation',
    r3.status == 1 && /FAIL STRUCTURAL schema/.test(r3.stdout), 'status=' + r3.status)
}

{
  const suiteBase = {
    schema: 'trich-test-suite/v1',
    ok: 1,
    failures: [],
    metrics: { host_full_check_equivalent_wall_ms: 10000 }
  }
  const bad = clone(suiteBase)

  delete bad.metrics.host_full_check_equivalent_wall_ms
  bad.metrics.m5_check_wall_ms = 'fast'
  const baseFile = writeJson('suite-bad-base.json', suiteBase)
  const badFile = writeJson('suite-bad-metrics.json', bad)
  const r = runGate([ '--baseline', baseFile, '--current', badFile ])

  check('malformed test-suite schema fails structurally',
    r.status == 1 && /FAIL STRUCTURAL schema/.test(r.stdout), 'status=' + r.status)
}

{
  const htBase = {
    schema: 'trich-host-tests/v1',
    fast: false,
    selected: 1,
    total_wall_ms: 1000,
    scripts: [ { name: '010-core-host.sh', kind: 'feature', status: 'pass', wall_ms: 1000, exit_code: 0 } ]
  }
  const htSlow = clone(htBase)

  htSlow.scripts[0].wall_ms = 4000
  htSlow.total_wall_ms = 4000
  const baseFile = writeJson('script-base.json', htBase)
  const slowFile = writeJson('script-slow.json', htSlow)
  const r = runGate([ '--baseline', baseFile, '--current', slowFile ])
  const json = Path.join(tempDir, 'script-override.json')
  const r2 = runGate([ '--baseline', baseFile, '--current', slowFile,
    '--test-script-pct', '500', '--test-script-floor-ms', '0', '--json', json ])
  const sum = readJson(json)

  check('per-script regression uses separate generous budget and override',
    r.status == 1 && /FAIL TIMING test_script_regression/.test(r.stdout) &&
    r2.status == 0 && sum.ok == 1 && sum.thresholds.test_script_pct == 500 &&
    sum.thresholds.test_script_floor_ms == 0,
    'status=' + r.status + '/' + r2.status)
}

{
  const timed = readJson(Path.join(tempDir, 'suite-timed.json'))
  const bad = clone(timed)

  bad.logic_go_stages[0].wall_ms = 'slow'
  const badFile = writeJson('suite-bad-stage-wall.json', bad)
  const r = runGate([ '--baseline', Path.join(tempDir, 'suite-timed.json'), '--current', badFile ])

  check('malformed test-suite stage timing fails schema validation',
    r.status == 1 && /FAIL STRUCTURAL schema/.test(r.stdout) &&
    /logic_go_stages\[0\]\.wall_ms/.test(r.stdout),
    'status=' + r.status)
}


{
  const heads = [ latencyFile, buildLoopFile, hostTestsFile, testSuiteFile, m5PerfFile,
    testGateFastFile, testGateFullFile ]
    .map(f => (readJson(f).meta || {}).gitHead)
  const clean = [ latencyFile, buildLoopFile, hostTestsFile, testSuiteFile, m5PerfFile,
    testGateFastFile, testGateFullFile ]
    .every(f => (readJson(f).meta || {}).gitStatus == 'clean')

  check('committed forward artifacts share one clean capture commit',
    /^[0-9a-f]{40}$/.test(String(heads[ 0 ] || '')) && heads.every(h => h == heads[ 0 ]) && clean,
    'heads=' + [ ...new Set(heads) ].join(','))
}

{
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('committed launcher/init provenance validator passes',
    r.status == 0 && /launcher provenance check: PASS/.test(r.stdout || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

function copyLauncherResults(name) {
  const dir = Path.join(tempDir, name)

  Fs.mkdirSync(dir, { recursive: true })
  for (const file of [ launcherBeforeFile, launcherAfterFile, initBeforeFile, initAfterFile ])
    Fs.copyFileSync(file, Path.join(dir, Path.basename(file)))
  return dir
}

function mutateLauncherResult(dir, base, fn) {
  const file = Path.join(dir, base)
  const data = readJson(file)

  fn(data)
  Fs.writeFileSync(file, JSON.stringify(data, null, 2) + '\n')
}

{
  const dir = copyLauncherResults('bad-init-fabricated')

  mutateLauncherResult(dir, 'init-config-startup-before.json', d => {
    d.meta.gitHead = 'deadbeef'.repeat(5)
  })
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('fabricated init gitHead fails launcher/init provenance',
    r.status == 1 &&
    /FAIL init-config-startup-before\.json: gitHead commit exists in this repo/.test(r.stderr || '') &&
    /FAIL init-config-startup-before\.json: gitHead is reachable from main/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = copyLauncherResults('bad-init-dirty')

  mutateLauncherResult(dir, 'init-config-startup-after.json', d => {
    d.meta.gitStatus = 'dirty'
  })
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('dirty init gitStatus fails launcher/init provenance',
    r.status == 1 &&
    /FAIL init-config-startup-after\.json: meta\.gitStatus is clean/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = copyLauncherResults('bad-init-tree')

  mutateLauncherResult(dir, 'init-config-startup-before.json', d => {
    delete d.meta.sourceTree
  })
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('missing baseline git-archive verification fails launcher/init provenance',
    r.status == 1 &&
    /FAIL init-config-startup-before\.json: baseline tree recorded as git-archive-verified/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = copyLauncherResults('bad-init-harness')

  mutateLauncherResult(dir, 'init-config-startup-after.json', d => {
    d.meta.harnessHead = '6a905031511e6d8a8d689bea8635ee126bf83186'
    d.meta.harnessStatus = 'clean'
  })
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('stale init harnessHead fails measured-harness provenance',
    r.status == 1 &&
    /FAIL init-config-startup-after\.json: measured init harness code matches recorded harness commit/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = copyLauncherResults('bad-init-zero-write')

  mutateLauncherResult(dir, 'init-config-startup-after.json', d => {
    d.components.persistence.absent.zero_write_second_all = false
    d.components.persistence.absent.profile_store_changed_second = [ 1, 1, 1, 1, 1 ]
  })
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('nonzero steady-state write fails launcher/init provenance',
    r.status == 1 &&
    /FAIL init-config-startup-after\.json: absent steady-state second launch performs zero store writes/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = copyLauncherResults('bad-init-counts-parity')

  mutateLauncherResult(dir, 'init-config-startup-after.json', d => {
    d.fixtures[ 'owner-legacy' ].counts.bind = 8
    d.parity.effective_equal = false
  })
  const r = spawnSync(Process.execPath, [ launcherProvenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('wrong owner counts/parity fail launcher/init provenance',
    r.status == 1 &&
    /FAIL init-config-startup-after\.json: owner-shape counts/.test(r.stderr || '') &&
    /FAIL init-config-startup-after\.json: owner legacy \.mjs and declarative init\.json effective configs equal/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = Path.join(tempDir, 'bad-forward-provenance')

  Fs.mkdirSync(dir, { recursive: true })
  for (const file of [ latencyFile, buildLoopFile, hostTestsFile, testSuiteFile, m5PerfFile,
                       testGateFastFile, testGateFullFile ])
    Fs.copyFileSync(file, Path.join(dir, Path.basename(file)))
  const b = readJson(Path.join(dir, 'build-loop-current.json'))

  b.meta.gitStatus = 'dirty'
  Fs.writeFileSync(Path.join(dir, 'build-loop-current.json'), JSON.stringify(b, null, 2) + '\n')
  const m = readJson(Path.join(dir, 'm5-perf-current.json'))

  delete m.meta.loadavgAtEnd
  Fs.writeFileSync(Path.join(dir, 'm5-perf-current.json'), JSON.stringify(m, null, 2) + '\n')
  const tf = readJson(Path.join(dir, 'test-gate-fast-current.json'))

  tf.coverage.verified_counts.host_selected = 78
  Fs.writeFileSync(Path.join(dir, 'test-gate-fast-current.json'), JSON.stringify(tf, null, 2) + '\n')
  const tfull = readJson(Path.join(dir, 'test-gate-full-current.json'))

  tfull.coverage.verified_counts.host_selected = 86
  Fs.writeFileSync(Path.join(dir, 'test-gate-full-current.json'), JSON.stringify(tfull, null, 2) + '\n')
  const r = spawnSync(Process.execPath, [ provenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })

  check('forward artifact dirty status/missing loadavg/stale coverage counts fail provenance',
    r.status == 1 &&
    /FAIL build-loop-current\.json: meta\.gitStatus is clean/.test(r.stderr || '') &&
    /FAIL m5-perf-current\.json: loadavg start\/end recorded/.test(r.stderr || '') &&
    /FAIL test-gate-fast-current\.json: fast selected counts \(host 100 \/ logic 27 \/ m5 4, 7 documented skips\)/.test(r.stderr || '') &&
    /FAIL test-gate-full-current\.json: full selected counts \(host 108 \/ logic 60 \/ m5 9, 2 replaced skips\)/.test(r.stderr || ''),
    'status=' + r.status + ' stderr=' + String(r.stderr || '').slice(-300))
}

{
  const dir = Path.join(tempDir, 'bad-forward-harness')

  Fs.mkdirSync(dir, { recursive: true })
  for (const file of [ latencyFile, buildLoopFile, hostTestsFile, testSuiteFile, m5PerfFile,
                       testGateFastFile, testGateFullFile ]) {
    const d = readJson(file)

    d.meta.gitHead = '6a905031511e6d8a8d689bea8635ee126bf83186'
    d.meta.gitStatus = 'clean'
    Fs.writeFileSync(Path.join(dir, Path.basename(file)), JSON.stringify(d, null, 2) + '\n')
  }
  const r = spawnSync(Process.execPath, [ provenanceCheck, '--results-dir', dir ], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024
  })
  const hits = (String(r.stderr || '').match(/measured harness code matches gitHead/g) || []).length

  check('stale forward gitHead fails measured-harness provenance',
    r.status == 1 && hits == 7,
    'status=' + r.status + ' hits=' + hits)
}

console.log('perf-gate-selftest: ' + (failures ? 'FAIL' : 'PASS') +
  ' checks=' + checks + ' failures=' + failures)
if (failures > 0)
  Process.exitCode = 1
