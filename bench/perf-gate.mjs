#!/usr/bin/env node

// Opt-in performance regression comparator (todo 028).
//
// NOT invoked by `make check` or commit hooks. Run it at milestones / by the
// lead gate against a committed baseline artifact:
//
//   node bench/perf-gate.mjs \
//     --baseline bench/results/latency-current.json \
//     --current /path/to/new-latency-digest.json \
//     --json /path/to/gate-summary.json
//
// Supported committed result schemas:
//   trich-interactive-latency/v1 and trich-interactive-latency-digest/v1
//   trich-build-loop/v1
//   trich-host-tests/v1
//   trich-test-suite/v1 (combined wall-time summary: host suite, logic-go, m5)
//   trich-test-gate/v1 (fast/full test-gate orchestrator stages + coverage counts)
//
// Structural regressions (failed scenarios/runs, dropped inputs/frames,
// sample-count mismatches, missing scenarios/metrics, errors/timeouts) always
// fail. Timing regressions fail only when both the relative percentage and an
// absolute noise floor are exceeded; every threshold/floor has a flag and env
// override for slow/shared hosts.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'

const gateSchema = 'trich-perf-gate/v1'
const latencySchemas = new Set([ 'trich-interactive-latency/v1', 'trich-interactive-latency-digest/v1' ])
const coreLatencyMetrics = [
  'queue_ms', 'svc_total_ms', 'svc_view_ms', 'svc_rtt_ms', 'render_ms',
  'input_to_commit_ms', 'input_to_frame_ms'
]

function round
(value, digits = 2) {
  if (typeof value != 'number' || Number.isFinite(value) == false)
    return null
  const scale = 10 ** digits

  return Math.round(value * scale) / scale
}

function parsePositive
(name, raw, fallback, allowZero = 0) {
  if (raw == null || raw === '')
    return fallback
  const value = Number(raw)

  if (Number.isFinite(value) == false || value < 0 || (allowZero == 0 && value <= 0))
    throw new Error(name + ' must be a ' + (allowZero ? 'non-negative' : 'positive') + ' number')
  return value
}

function usage
() {
  return `usage: perf-gate.mjs --baseline PATH --current PATH [options]

Compares compatible latency/build/test result files and exits nonzero on
structural or timing regressions. Not part of make check or commit hooks.

Options:
  --baseline PATH              committed baseline result JSON (required)
  --current PATH               new result JSON to compare (required)
  --json PATH                  write compact gate summary JSON
  --verbose                     print every latency metric/group/repeat delta
  --latency-pct N               latency regression allowance in percent (default 100 = 2x; env TRICH_PERF_LATENCY_PCT)
  --latency-floor-ms N          p50/p95 absolute noise floor ms (default 5; env TRICH_PERF_LATENCY_FLOOR_MS)
  --latency-max-floor-ms N      max absolute noise floor ms (default 50; env TRICH_PERF_LATENCY_MAX_FLOOR_MS)
  --service-pct N               service CPU regression allowance percent (default 100; env TRICH_PERF_SERVICE_PCT)
  --service-floor-ms N          service CPU absolute noise floor ms (default 5; env TRICH_PERF_SERVICE_FLOOR_MS)
  --rss-pct N                   service RSS regression allowance percent (default 100; env TRICH_PERF_RSS_PCT)
  --rss-floor-bytes N           service RSS absolute noise floor bytes (default 4194304; env TRICH_PERF_RSS_FLOOR_BYTES)
  --fps-pct N                   external frame-rate drop allowance percent (default 50; env TRICH_PERF_FPS_PCT)
  --fps-floor N                 external frame-rate absolute noise floor fps (default 0.5; env TRICH_PERF_FPS_FLOOR)
  --build-pct N                 build-loop regression allowance percent (default 100; env TRICH_PERF_BUILD_PCT)
  --build-floor-ms N            build-loop absolute noise floor ms (default 500; env TRICH_PERF_BUILD_FLOOR_MS)
  --test-pct N                  full-gate host-suite/suite regression allowance percent (default 100 = 2x; env TRICH_PERF_TEST_PCT)
  --test-floor-ms N             full-gate/suite total absolute noise floor ms (default 5000; env TRICH_PERF_TEST_FLOOR_MS)
  --test-script-pct N           per-script regression allowance percent (default 100 = 2x; env TRICH_PERF_TEST_SCRIPT_PCT)
  --test-script-floor-ms N      per-script absolute noise floor ms (default 2000; env TRICH_PERF_TEST_SCRIPT_FLOOR_MS)
  --gate-pct N                  fast/full test-gate total wall regression allowance percent (default 100; env TRICH_PERF_GATE_PCT)
  --gate-floor-ms N             test-gate total wall absolute noise floor ms (default 5000; env TRICH_PERF_GATE_FLOOR_MS)
  --gate-cpu-floor-ms N         test-gate total/stage CPU absolute noise floor ms (default 2000; env TRICH_PERF_GATE_CPU_FLOOR_MS)
  --gate-stage-pct N            test-gate per-stage wall regression allowance percent (default 100; env TRICH_PERF_GATE_STAGE_PCT)
  --gate-stage-floor-ms N       test-gate per-stage wall absolute noise floor ms (default 2000; env TRICH_PERF_GATE_STAGE_FLOOR_MS)
  --help                        this message

Regression budget is deliberately generous (gross regressions only) and every
threshold/floor is opt-in via flag or env; it is never part of make check or
commit hooks. A timing regression fails only when current > baseline *
(1 + pct/100) AND current - baseline > floor. Structural failures ignore
timing thresholds. Exit: 0 pass, 1 regression, 2 usage/input error.`
}

function parseArgs
(argv) {
  const env = Process.env
  const opts = {
    baseline: null,
    current: null,
    json: null,
    verbose: 0,
    latencyPct: parsePositive('TRICH_PERF_LATENCY_PCT', env.TRICH_PERF_LATENCY_PCT, 100),
    latencyFloorMs: parsePositive('TRICH_PERF_LATENCY_FLOOR_MS', env.TRICH_PERF_LATENCY_FLOOR_MS, 5, 1),
    latencyMaxFloorMs: parsePositive('TRICH_PERF_LATENCY_MAX_FLOOR_MS', env.TRICH_PERF_LATENCY_MAX_FLOOR_MS, 50, 1),
    servicePct: parsePositive('TRICH_PERF_SERVICE_PCT', env.TRICH_PERF_SERVICE_PCT, 100),
    serviceFloorMs: parsePositive('TRICH_PERF_SERVICE_FLOOR_MS', env.TRICH_PERF_SERVICE_FLOOR_MS, 5, 1),
    rssPct: parsePositive('TRICH_PERF_RSS_PCT', env.TRICH_PERF_RSS_PCT, 100),
    rssFloorBytes: parsePositive('TRICH_PERF_RSS_FLOOR_BYTES', env.TRICH_PERF_RSS_FLOOR_BYTES, 4 * 1024 * 1024, 1),
    fpsPct: parsePositive('TRICH_PERF_FPS_PCT', env.TRICH_PERF_FPS_PCT, 50, 1),
    fpsFloor: parsePositive('TRICH_PERF_FPS_FLOOR', env.TRICH_PERF_FPS_FLOOR, 0.5, 1),
    buildPct: parsePositive('TRICH_PERF_BUILD_PCT', env.TRICH_PERF_BUILD_PCT, 100),
    buildFloorMs: parsePositive('TRICH_PERF_BUILD_FLOOR_MS', env.TRICH_PERF_BUILD_FLOOR_MS, 500, 1),
    testPct: parsePositive('TRICH_PERF_TEST_PCT', env.TRICH_PERF_TEST_PCT, 100),
    testFloorMs: parsePositive('TRICH_PERF_TEST_FLOOR_MS', env.TRICH_PERF_TEST_FLOOR_MS, 5000, 1),
    testScriptPct: parsePositive('TRICH_PERF_TEST_SCRIPT_PCT', env.TRICH_PERF_TEST_SCRIPT_PCT, 100),
    testScriptFloorMs: parsePositive('TRICH_PERF_TEST_SCRIPT_FLOOR_MS', env.TRICH_PERF_TEST_SCRIPT_FLOOR_MS, 2000, 1),
    gatePct: parsePositive('TRICH_PERF_GATE_PCT', env.TRICH_PERF_GATE_PCT, 100),
    gateFloorMs: parsePositive('TRICH_PERF_GATE_FLOOR_MS', env.TRICH_PERF_GATE_FLOOR_MS, 5000, 1),
    gateCpuFloorMs: parsePositive('TRICH_PERF_GATE_CPU_FLOOR_MS', env.TRICH_PERF_GATE_CPU_FLOOR_MS, 2000, 1),
    gateStagePct: parsePositive('TRICH_PERF_GATE_STAGE_PCT', env.TRICH_PERF_GATE_STAGE_PCT, 100),
    gateStageFloorMs: parsePositive('TRICH_PERF_GATE_STAGE_FLOOR_MS', env.TRICH_PERF_GATE_STAGE_FLOOR_MS, 2000, 1)
  }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    if (a == '--help' || a == '-h') {
      opts.help = 1
      continue
    }
    if (a == '--verbose') {
      opts.verbose = 1
      continue
    }
    if (a == '--json') {
      opts.json = argv[++i]
      if (!opts.json)
        throw new Error('--json needs a path')
      continue
    }
    if (a == '--baseline' || a == '--current') {
      const key = a == '--baseline' ? 'baseline' : 'current'
      const v = argv[++i]

      if (!v)
        throw new Error(a + ' needs a path')
      opts[key] = Path.resolve(v)
      continue
    }
    if (a.startsWith('--')) {
      const map = {
        '--latency-pct': 'latencyPct',
        '--latency-floor-ms': 'latencyFloorMs',
        '--latency-max-floor-ms': 'latencyMaxFloorMs',
        '--service-pct': 'servicePct',
        '--service-floor-ms': 'serviceFloorMs',
        '--rss-pct': 'rssPct',
        '--rss-floor-bytes': 'rssFloorBytes',
        '--fps-pct': 'fpsPct',
        '--fps-floor': 'fpsFloor',
        '--build-pct': 'buildPct',
        '--build-floor-ms': 'buildFloorMs',
        '--test-pct': 'testPct',
        '--test-floor-ms': 'testFloorMs',
        '--test-script-pct': 'testScriptPct',
        '--test-script-floor-ms': 'testScriptFloorMs',
        '--gate-pct': 'gatePct',
        '--gate-floor-ms': 'gateFloorMs',
        '--gate-cpu-floor-ms': 'gateCpuFloorMs',
        '--gate-stage-pct': 'gateStagePct',
        '--gate-stage-floor-ms': 'gateStageFloorMs'
      }
      const key = map[a]

      if (!key)
        throw new Error('unknown option: ' + a)
      const raw = argv[++i]

      if (raw == null)
        throw new Error(a + ' needs a value')
      opts[key] = parsePositive(a, raw, null, a.includes('floor') ? 1 : 0)
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  if (opts.help)
    return opts
  if (!opts.baseline)
    throw new Error('--baseline is required')
  if (!opts.current)
    throw new Error('--current is required')
  return opts
}

function readJson
(file) {
  let raw

  try {
    raw = Fs.readFileSync(file, 'utf8')
  }
  catch (e) {
    throw new Error('cannot read ' + file + ': ' + e.message)
  }
  try {
    return JSON.parse(raw)
  }
  catch (e) {
    throw new Error('bad JSON in ' + file + ': ' + e.message)
  }
}

function kindOf
(data) {
  const schema = data && data.schema

  if (latencySchemas.has(schema))
    return 'latency'
  if (schema == 'trich-build-loop/v1')
    return 'build-loop'
  if (schema == 'trich-host-tests/v1')
    return 'host-tests'
  if (schema == 'trich-test-suite/v1')
    return 'test-suite'
  if (schema == 'trich-test-gate/v1')
    return 'test-gate'
  throw new Error('unsupported result schema: ' + schema)
}

function isOk
(value) {
  return value === 1 || value === true
}

function pctChange
(base, cur) {
  if (typeof base != 'number' || typeof cur != 'number')
    return null
  if (base == 0)
    return cur == 0 ? 0 : null
  return round(((cur - base) * 100) / base, 1)
}

function regressedHigher
(base, cur, pct, floor) {
  if (typeof base != 'number' || typeof cur != 'number')
    return 0
  if (cur <= base)
    return 0
  return cur > base * (1 + pct / 100) && cur - base > floor ? 1 : 0
}

function regressedLower
(base, cur, pct, floor) {
  if (typeof base != 'number' || typeof cur != 'number')
    return 0
  if (cur >= base)
    return 0
  return cur < base / (1 + pct / 100) && base - cur > floor ? 1 : 0
}

function deltaEntry
(scope, scenario, metric, stat, base, cur, reg, extra = {}) {
  return {
    scope,
    scenario,
    metric,
    stat,
    baseline: round(base),
    current: round(cur),
    delta: round(typeof base == 'number' && typeof cur == 'number' ? cur - base : null),
    delta_pct: pctChange(base, cur),
    regressed: reg ? 1 : 0,
    ...extra
  }
}

function metaSummary
(data) {
  const m = data.meta || {}

  return {
    schema: data.schema || null,
    timestamp: m.timestamp || null,
    gitHead: m.gitHead || m.commit || null,
    gitStatus: m.gitStatus || null,
    loadavgAtStart: m.loadavgAtStart || null,
    loadavgAtEnd: m.loadavgAtEnd || null,
    headlessWeston: m.headlessWeston != null ? m.headlessWeston : null,
    repeat: m.repeat != null ? m.repeat : null,
    geometry: m.geometry || null,
    capture_mode: m.capture_mode != null ? m.capture_mode : (m.captureMode != null ? m.captureMode : null),
    host_jobs: m.host_jobs != null ? m.host_jobs : (m.hostJobs != null ? m.hostJobs : null),
    lock_wait_ms: m.lock_wait_ms != null ? m.lock_wait_ms : (m.lockWaitMs != null ? m.lockWaitMs : null),
    elapsed_ms: m.elapsed_ms != null ? m.elapsed_ms : null
  }
}

function metricScopes
(metrics) {
  const scopes = []

  if (!isObject(metrics))
    return scopes
  if (isObject(metrics.all))
    scopes.push({ scope: 'all', metrics: metrics.all })
  if (isObject(metrics.groups))
    for (const [ key, value ] of Object.entries(metrics.groups)) {
      if (isObject(value))
        scopes.push({ scope: 'group:' + key, metrics: value })
    }
  if (isObject(metrics.repeat))
    scopes.push({ scope: 'repeat', metrics: metrics.repeat })
  return scopes
}

function schemaFailure
(failures, where, message) {
  failures.push({
    type: 'structural', code: 'schema',
    message: where + ': ' + message
  })
}

function isObject
(value) {
  return value != null && typeof value == 'object' && Array.isArray(value) == false
}

function isNumber
(value) {
  return typeof value == 'number' && Number.isFinite(value)
}

function isOkFlag
(value) {
  return value === 0 || value === 1 || value === true || value === false
}

function validateMetricSet
(metrics, where, failures) {
  if (!isObject(metrics)) {
    schemaFailure(failures, where, 'metrics must be an object')
    return
  }
  for (const [ key, value ] of Object.entries(metrics)) {
    if (isObject(value) && 'n' in value) {
      if (typeof value.n != 'number' || Number.isInteger(value.n) == false || value.n < 0) {
        schemaFailure(failures, where + '.' + key, 'n must be a non-negative integer')
        continue
      }
      for (const stat of [ 'p50_ms', 'p95_ms', 'p99_ms', 'max_ms' ]) {
        if (value.n > 0) {
          if (isNumber(value[stat]) == false)
            schemaFailure(failures, where + '.' + key + '.' + stat, 'must be numeric when n > 0')
        }
        else if (stat in value && value[stat] != null && isNumber(value[stat]) == false) {
          schemaFailure(failures, where + '.' + key + '.' + stat, 'must be a number or null')
        }
      }
    }
    else if (value != null && isNumber(value) == false && typeof value != 'boolean') {
      schemaFailure(failures, where + '.' + key, 'must be a number, boolean, null, or stats object')
    }
  }
}

function validateLatencySchema
(data, label, failures) {
  const where = label

  if (!isObject(data)) {
    schemaFailure(failures, where, 'result must be an object')
    return
  }
  if (!isObject(data.meta)) {
    schemaFailure(failures, where + '.meta', 'missing or invalid meta object')
  }
  else {
    if (isOkFlag(data.meta.headlessWeston) == false)
      schemaFailure(failures, where + '.meta.headlessWeston', 'missing or invalid headlessWeston')
    if (data.meta.repeat != null &&
        (typeof data.meta.repeat != 'number' || Number.isInteger(data.meta.repeat) == false || data.meta.repeat < 1))
      schemaFailure(failures, where + '.meta.repeat', 'repeat must be a positive integer')
    if (!isObject(data.meta.geometry) ||
        isNumber(data.meta.geometry.width) == false ||
        isNumber(data.meta.geometry.height) == false ||
        isNumber(data.meta.geometry.scale) == false)
      schemaFailure(failures, where + '.meta.geometry', 'geometry needs numeric width/height/scale')
  }
  if (Array.isArray(data.scenarios) == false || data.scenarios.length == 0) {
    schemaFailure(failures, where + '.scenarios', 'scenarios must be a non-empty array')
    return
  }
  const digest = data.schema == 'trich-interactive-latency-digest/v1'

  for (let si = 0; si < data.scenarios.length; si++) {
    const s = data.scenarios[si]
    const sw = where + '.scenarios[' + si + ']'

    if (!isObject(s)) {
      schemaFailure(failures, sw, 'scenario must be an object')
      continue
    }
    if (typeof s.name != 'string' || s.name.length == 0)
      schemaFailure(failures, sw + '.name', 'scenario name must be a non-empty string')
    const name = typeof s.name == 'string' ? s.name : 'scenarios[' + si + ']'
    const compatKeys = [ 'mode', 'syntax', 'watcher', 'load', 'code', 'injected_inputs' ]

    for (const key of compatKeys) {
      if (key in s == false) {
        schemaFailure(failures, where + '.' + name + '.' + key, 'missing compatibility field ' + key)
        continue
      }
      if (key == 'mode' || key == 'syntax') {
        if (typeof s[key] != 'string')
          schemaFailure(failures, where + '.' + name + '.' + key, 'must be a string')
      }
      else if (typeof s[key] != 'number' || Number.isFinite(s[key]) == false) {
        schemaFailure(failures, where + '.' + name + '.' + key, 'must be a number')
      }
    }
    if (isObject(s.geometry) == false ||
        isNumber(s.geometry.width) == false ||
        isNumber(s.geometry.height) == false ||
        isNumber(s.geometry.scale) == false)
      schemaFailure(failures, where + '.' + name + '.geometry', 'geometry needs numeric width/height/scale')
    if (isOkFlag(s.ok) == false)
      schemaFailure(failures, where + '.' + name + '.ok', 'ok must be 0/1 or boolean')
    if (!isObject(s.metrics) || !isObject(s.metrics.all)) {
      schemaFailure(failures, where + '.' + name + '.metrics', 'metrics.all must be an object')
    }
    else {
      for (const { scope, metrics } of metricScopes(s.metrics))
        validateMetricSet(metrics, where + '.' + name + '.metrics.' + scope, failures)
    }
    if (!isObject(s.service))
      schemaFailure(failures, where + '.' + name + '.service', 'service must be an object')
    if (Array.isArray(s.runs) == false || s.runs.length == 0) {
      schemaFailure(failures, where + '.' + name + '.runs', 'runs must be a non-empty array')
      continue
    }
    for (let ri = 0; ri < s.runs.length; ri++) {
      const r = s.runs[ri]
      const rw = where + '.' + name + '.runs[' + ri + ']'

      if (!isObject(r)) {
        schemaFailure(failures, rw, 'run must be an object')
        continue
      }
      const runKeys = [ 'run', 'inputs', 'bench_inputs', 'repeat_inputs', 'frames',
                        'external_frames', 'external_events' ]

      if (digest)
        runKeys.push('host_timed_out')
      for (const key of runKeys) {
        if (isNumber(r[key]) == false)
          schemaFailure(failures, rw + '.' + key, 'missing or non-numeric field ' + key)
      }
      if (!digest && 'host_timed_out' in r && isNumber(r.host_timed_out) == false)
        schemaFailure(failures, rw + '.host_timed_out', 'must be numeric when present')
      if (isOkFlag(r.ok) == false)
        schemaFailure(failures, rw + '.ok', 'ok must be 0/1 or boolean')
      if (Array.isArray(r.errors) == false)
        schemaFailure(failures, rw + '.errors', 'errors must be an array')
      if (digest) {
        for (const key of [ 'dropped_inputs', 'dropped_frames', 'meta_inputs', 'meta_frames' ]) {
          if (isNumber(r[key]) == false)
            schemaFailure(failures, rw + '.' + key, 'missing or non-numeric digest field ' + key)
        }
      }
      if (!isObject(r.meta)) {
        schemaFailure(failures, rw + '.meta', 'run meta must be an object')
      }
      else {
        if (r.meta.schema != 'trich-latency/v1')
          schemaFailure(failures, rw + '.meta.schema', 'expected trich-latency/v1')
        for (const key of [ 'mode', 'syntax' ]) {
          if (typeof r.meta[key] != 'string')
            schemaFailure(failures, rw + '.meta.' + key, 'must be a string')
        }
        for (const key of [ 'width', 'height', 'scale', 'buffer_width', 'buffer_height', 'watcher',
                            'load', 'inputs', 'frames', 'dropped_inputs', 'dropped_frames',
                            'external_events' ]) {
          if (isNumber(r.meta[key]) == false)
            schemaFailure(failures, rw + '.meta.' + key, 'missing or non-numeric field ' + key)
        }
      }
    }
  }
}

function validateBuildLoopSchema
(data, label, failures) {
  const where = label

  if (!isObject(data)) {
    schemaFailure(failures, where, 'result must be an object')
    return
  }
  if (!isObject(data.meta))
    schemaFailure(failures, where + '.meta', 'missing meta object')
  for (const section of [ 'host', 'go' ]) {
    const s = data[section]

    if (!isObject(s)) {
      schemaFailure(failures, where + '.' + section, 'missing build section')
      continue
    }
    if (Array.isArray(s.runs) == false || s.runs.length == 0)
      schemaFailure(failures, where + '.' + section + '.runs', 'runs must be a non-empty array')
    for (let i = 0; i < (Array.isArray(s.runs) ? s.runs.length : 0); i++) {
      const r = s.runs[i]

      if (!isObject(r) || isOkFlag(r.ok) == false || isNumber(r.wall_ms) == false || isNumber(r.cpu_ms) == false)
        schemaFailure(failures, where + '.' + section + '.runs[' + i + ']', 'run needs ok/wall_ms/cpu_ms')
    }
    if (isNumber(s.median_wall_ms) == false || isNumber(s.median_cpu_ms) == false)
      schemaFailure(failures, where + '.' + section, 'missing numeric median_wall_ms/median_cpu_ms')
  }
  if (!isObject(data.noop_host))
    schemaFailure(failures, where + '.noop_host', 'missing noop_host object')
  if (!isObject(data.clean_builds))
    schemaFailure(failures, where + '.clean_builds', 'missing clean_builds object')
  if (!isObject(data.gates))
    schemaFailure(failures, where + '.gates', 'missing gates object')
  else {
    for (const gate of [ 'host_incremental', 'go_incremental' ]) {
      const g = data.gates[gate]

      if (!isObject(g))
        schemaFailure(failures, where + '.gates.' + gate, 'missing gate object')
      else {
        for (const key of [ 'max_wall_ms', 'max_cpu_ms', 'median_wall_ms', 'median_cpu_ms' ]) {
          if (isNumber(g[key]) == false)
            schemaFailure(failures, where + '.gates.' + gate + '.' + key, 'must be numeric')
        }
        if (isOkFlag(g.pass) == false)
          schemaFailure(failures, where + '.gates.' + gate + '.pass', 'pass must be 0/1 or boolean')
      }
    }
  }
  if (!isObject(data.commands))
    schemaFailure(failures, where + '.commands', 'missing commands object')
}

function validateHostTestsSchema
(data, label, failures) {
  const where = label

  if (!isObject(data)) {
    schemaFailure(failures, where, 'result must be an object')
    return
  }
  if (Array.isArray(data.scripts) == false || data.scripts.length == 0) {
    schemaFailure(failures, where + '.scripts', 'scripts must be a non-empty array')
    return
  }
  if (isNumber(data.selected) == false)
    schemaFailure(failures, where + '.selected', 'selected must be numeric')
  if (isNumber(data.total_wall_ms) == false)
    schemaFailure(failures, where + '.total_wall_ms', 'total_wall_ms must be numeric')
  if (typeof data.fast != 'boolean')
    schemaFailure(failures, where + '.fast', 'fast must be boolean')
  for (const key of [ 'feature_selected', 'toplevel_selected' ]) {
    if (key in data && (isNumber(data[key]) == false || Number.isInteger(data[key]) == false || data[key] < 0))
      schemaFailure(failures, where + '.' + key, 'must be a non-negative integer')
  }
  if ('with_toplevel' in data && typeof data.with_toplevel != 'boolean')
    schemaFailure(failures, where + '.with_toplevel', 'with_toplevel must be boolean')
  for (let i = 0; i < data.scripts.length; i++) {
    const s = data.scripts[i]

    if (!isObject(s) || typeof s.name != 'string' || s.name.length == 0) {
      schemaFailure(failures, where + '.scripts[' + i + ']', 'script needs a non-empty name')
      continue
    }
    if (typeof s.status != 'string')
      schemaFailure(failures, where + '.scripts[' + i + '].status', 'status must be a string')
    if ('kind' in s && typeof s.kind != 'string')
      schemaFailure(failures, where + '.scripts[' + i + '].kind', 'kind must be a string when present')
    if (isNumber(s.wall_ms) == false)
      schemaFailure(failures, where + '.scripts[' + i + '].wall_ms', 'wall_ms must be numeric')
    if (s.exit_code != null && isNumber(s.exit_code) == false)
      schemaFailure(failures, where + '.scripts[' + i + '].exit_code', 'exit_code must be numeric or null')
  }
}

function validateTimingList
(list, where, failures, nameKey = 'name') {
  if (!Array.isArray(list)) {
    schemaFailure(failures, where, 'must be an array when present')
    return
  }
  for (let i = 0; i < list.length; i++) {
    const item = list[i]

    if (!isObject(item)) {
      schemaFailure(failures, where + '[' + i + ']', 'timing entry must be an object')
      continue
    }
    if (typeof item[nameKey] != 'string' || item[nameKey].length == 0)
      schemaFailure(failures, where + '[' + i + '].' + nameKey, 'timing entry needs non-empty ' + nameKey)
    if (typeof item.status != 'string')
      schemaFailure(failures, where + '[' + i + '].status', 'timing entry needs string status')
    if ('wall_ms' in item && (isNumber(item.wall_ms) == false || item.wall_ms < 0))
      schemaFailure(failures, where + '[' + i + '].wall_ms', 'wall_ms must be a non-negative number')
  }
}

function validateTestSuiteSchema
(data, label, failures) {
  const where = label

  if (!isObject(data)) {
    schemaFailure(failures, where, 'result must be an object')
    return
  }
  if (data.ok == null || isOkFlag(data.ok) == false)
    schemaFailure(failures, where + '.ok', 'missing or invalid ok flag')
  if ('failures' in data == false)
    schemaFailure(failures, where + '.failures', 'missing failures field')
  else if (Array.isArray(data.failures) == false && isObject(data.failures) == false)
    schemaFailure(failures, where + '.failures', 'failures must be an array or object')
  if (isObject(data.metrics) == false || Object.keys(data.metrics).length == 0) {
    schemaFailure(failures, where + '.metrics', 'metrics must be a non-empty object')
  }
  else {
    for (const [ key, value ] of Object.entries(data.metrics)) {
      if (isNumber(value) == false)
        schemaFailure(failures, where + '.metrics.' + key, 'must be numeric')
    }
  }
  for (const field of [ 'top_level_scripts', 'logic_go_stages', 'm5_check_stages' ]) {
    if (field in data)
      validateTimingList(data[field], where + '.' + field, failures,
        field == 'logic_go_stages' ? 'name' : 'name')
  }
  if ('logic_go_stage_count' in data && (isNumber(data.logic_go_stage_count) == false ||
      Number.isInteger(data.logic_go_stage_count) == false || data.logic_go_stage_count < 0))
    schemaFailure(failures, where + '.logic_go_stage_count', 'must be a non-negative integer')
  if (isObject(data.meta)) {
    if ('lock_wait_ms' in data.meta && data.meta.lock_wait_ms != null && isNumber(data.meta.lock_wait_ms) == false)
      schemaFailure(failures, where + '.meta.lock_wait_ms', 'must be numeric or null')
    if ('capture_mode' in data.meta && data.meta.capture_mode != null &&
        typeof data.meta.capture_mode != 'string')
      schemaFailure(failures, where + '.meta.capture_mode', 'must be a string when present')
  }
  else if ('meta' in data)
    schemaFailure(failures, where + '.meta', 'meta must be an object when present')
}

function validateTestGateSchema
(data, label, failures) {
  const where = label

  if (!isObject(data)) {
    schemaFailure(failures, where, 'result must be an object')
    return
  }
  if (data.schema != 'trich-test-gate/v1')
    schemaFailure(failures, where + '.schema', 'must be trich-test-gate/v1')
  if (data.mode != 'fast' && data.mode != 'full')
    schemaFailure(failures, where + '.mode', 'mode must be fast or full')
  if (data.mode != data.tier && data.tier != null)
    schemaFailure(failures, where + '.tier', 'tier must match mode')
  if (data.ok == null || isOkFlag(data.ok) == false)
    schemaFailure(failures, where + '.ok', 'missing or invalid ok flag')
  if (Array.isArray(data.stages) == false || data.stages.length == 0) {
    schemaFailure(failures, where + '.stages', 'stages must be a non-empty array')
  }
  else {
    for (let i = 0; i < data.stages.length; i++) {
      const st = data.stages[i]

      if (!isObject(st) || typeof st.name != 'string' || st.name.length == 0) {
        schemaFailure(failures, where + '.stages[' + i + ']', 'stage needs non-empty name')
        continue
      }
      if (typeof st.status != 'string')
        schemaFailure(failures, where + '.stages[' + i + '].status', 'status must be a string')
      if (isNumber(st.wall_ms) == false || st.wall_ms < 0)
        schemaFailure(failures, where + '.stages[' + i + '].wall_ms', 'wall_ms must be non-negative numeric')
      if (isNumber(st.cpu_ms) == false || st.cpu_ms < 0)
        schemaFailure(failures, where + '.stages[' + i + '].cpu_ms', 'cpu_ms must be non-negative numeric')
    }
  }
  if (!Array.isArray(data.failures))
    schemaFailure(failures, where + '.failures', 'failures must be an array')
  if (!isObject(data.coverage))
    schemaFailure(failures, where + '.coverage', 'coverage must be an object')
  else {
    if (!isObject(data.coverage.counts))
      schemaFailure(failures, where + '.coverage.counts', 'coverage counts must be an object')
    else {
      for (const key of [ 'host_full', 'host_fast', 'logic_full', 'logic_fast',
                          'm5_full', 'm5_fast', 'full_total', 'fast_total' ]) {
        const v = data.coverage.counts[key]

        if (isNumber(v) == false || Number.isInteger(v) == false || v < 0)
          schemaFailure(failures, where + '.coverage.counts.' + key, 'must be a non-negative integer')
      }
    }
    if ('ok' in data.coverage && isOkFlag(data.coverage.ok) == false)
      schemaFailure(failures, where + '.coverage.ok', 'coverage ok must be 0/1 or boolean')
    if ('parity_ok' in data.coverage && typeof data.coverage.parity_ok != 'boolean')
      schemaFailure(failures, where + '.coverage.parity_ok', 'parity_ok must be boolean')
  }
  for (const field of [ 'selected', 'skipped' ]) {
    if (field in data && !isObject(data[field]))
      schemaFailure(failures, where + '.' + field, 'must be an object when present')
  }
  if (!isObject(data.meta))
    schemaFailure(failures, where + '.meta', 'meta must be an object')
  else {
    if ('elapsed_ms' in data.meta && (isNumber(data.meta.elapsed_ms) == false || data.meta.elapsed_ms < 0))
      schemaFailure(failures, where + '.meta.elapsed_ms', 'elapsed_ms must be non-negative numeric')
    if ('lock_wait_ms' in data.meta && data.meta.lock_wait_ms != null && isNumber(data.meta.lock_wait_ms) == false)
      schemaFailure(failures, where + '.meta.lock_wait_ms', 'lock_wait_ms must be numeric or null')
  }
}

function suiteFailureCount
(value) {
  if (value == null)
    return 0
  if (Array.isArray(value))
    return value.reduce((n, x) => n + Math.max(1, suiteFailureCount(x)), 0)
  if (typeof value == 'object')
    return Object.values(value).reduce((n, x) => n + suiteFailureCount(x), 0)
  return value === '' ? 0 : 1
}

function checkLatency
(base, cur, opts, failures, warnings, deltas) {
  validateLatencySchema(base, 'baseline', failures)
  validateLatencySchema(cur, 'current', failures)
  const bm = base.meta || {}
  const cm = cur.meta || {}

  if (bm.headlessWeston != null && cm.headlessWeston != null && bm.headlessWeston != cm.headlessWeston)
    failures.push({
      type: 'structural', code: 'display_mismatch',
      message: 'refusing to mix headless/real-display results (baseline headlessWeston=' +
               bm.headlessWeston + ' current=' + cm.headlessWeston + ')'
    })
  if (bm.repeat != null && cm.repeat != null && bm.repeat != cm.repeat)
    failures.push({
      type: 'structural', code: 'repeat_mismatch',
      message: 'repeat count mismatch (baseline=' + bm.repeat + ' current=' + cm.repeat + ')'
    })
  if (bm.geometry && cm.geometry &&
      (bm.geometry.width != cm.geometry.width || bm.geometry.height != cm.geometry.height ||
       bm.geometry.scale != cm.geometry.scale)) {
    failures.push({
      type: 'structural', code: 'geometry_mismatch',
      message: 'geometry mismatch (baseline=' + JSON.stringify(bm.geometry) +
               ' current=' + JSON.stringify(cm.geometry) + ')'
    })
  }
  if (isOk(cur.ok) == false)
    failures.push({ type: 'structural', code: 'overall_failed', message: 'current overall ok=' + cur.ok })

  const baseScenarios = Array.isArray(base.scenarios) ? base.scenarios : []
  const curScenarios = Array.isArray(cur.scenarios) ? cur.scenarios : []
  const curByName = new Map(curScenarios.filter(isObject).map(s => [ s.name, s ]))
  const baseNames = new Set()
  let runCount = 0
  let scenarioCount = 0

  for (const bs of baseScenarios) {
    if (!isObject(bs))
      continue
    baseNames.add(bs.name)
    const cs = curByName.get(bs.name)

    if (!cs) {
      failures.push({
        type: 'structural', code: 'missing_scenario', scenario: bs.name,
        message: 'scenario missing from current result'
      })
      continue
    }
    scenarioCount++
    for (const key of [ 'mode', 'syntax', 'watcher', 'load', 'code', 'injected_inputs' ]) {
      if (key in bs == false || key in cs == false) {
        failures.push({
          type: 'structural', code: 'incompatible_scenario', scenario: bs.name,
          message: 'scenario ' + key + ' missing (baseline=' + bs[key] + ' current=' + cs[key] + ')'
        })
        continue
      }
      if (bs[key] != cs[key]) {
        failures.push({
          type: 'structural', code: 'incompatible_scenario', scenario: bs.name,
          message: 'scenario ' + key + ' mismatch (baseline=' + bs[key] + ' current=' + cs[key] + ')'
        })
      }
    }
    if (bs.geometry && cs.geometry &&
        (bs.geometry.width != cs.geometry.width || bs.geometry.height != cs.geometry.height ||
         bs.geometry.scale != cs.geometry.scale)) {
      failures.push({
        type: 'structural', code: 'incompatible_scenario', scenario: bs.name,
        message: 'scenario geometry mismatch'
      })
    }
    if (isOk(cs.ok) == false) {
      const errs = (cs.runs || []).map(r => (r.errors || []).join('; ')).filter(Boolean).join(' | ')

      failures.push({
        type: 'structural', code: 'scenario_failed', scenario: bs.name,
        message: 'scenario failed' + (errs ? ': ' + errs : '')
      })
    }
    const runs = Array.isArray(cs.runs) ? cs.runs : []

    if (runs.length == 0)
      failures.push({ type: 'structural', code: 'no_runs', scenario: bs.name, message: 'no runs recorded' })
    for (const r of runs) {
      if (!isObject(r))
        continue
      runCount++
      const tag = bs.name + ' run ' + r.run

      if (isOk(r.ok) == false)
        failures.push({
          type: 'structural', code: 'run_failed', scenario: bs.name, run: r.run,
          message: tag + ' failed: ' + ((r.errors || []).join('; ') || 'ok=' + r.ok)
        })
      if (Array.isArray(r.errors) && r.errors.length)
        failures.push({
          type: 'structural', code: 'run_errors', scenario: bs.name, run: r.run,
          message: tag + ' errors: ' + r.errors.join('; ')
        })
      if (r.host_timed_out == 1)
        failures.push({
          type: 'structural', code: 'timeout', scenario: bs.name, run: r.run,
          message: tag + ' host timed out'
        })
      const droppedIn = r.dropped_inputs != null ? r.dropped_inputs : (r.meta ? r.meta.dropped_inputs : null)
      const droppedFr = r.dropped_frames != null ? r.dropped_frames : (r.meta ? r.meta.dropped_frames : null)

      if (typeof droppedIn == 'number' && droppedIn > 0)
        failures.push({
          type: 'structural', code: 'dropped_inputs', scenario: bs.name, run: r.run,
          message: tag + ' dropped_inputs=' + droppedIn
        })
      if (typeof droppedFr == 'number' && droppedFr > 0)
        failures.push({
          type: 'structural', code: 'dropped_frames', scenario: bs.name, run: r.run,
          message: tag + ' dropped_frames=' + droppedFr
        })
      const metaIn = r.meta_inputs != null ? r.meta_inputs : (r.meta ? r.meta.inputs : null)
      const metaFr = r.meta_frames != null ? r.meta_frames : (r.meta ? r.meta.frames : null)

      if (metaIn != null && r.inputs != null && metaIn != r.inputs)
        failures.push({
          type: 'structural', code: 'count_mismatch', scenario: bs.name, run: r.run,
          message: tag + ' meta.inputs=' + metaIn + ' input lines=' + r.inputs
        })
      if (metaFr != null && r.frames != null && metaFr != r.frames)
        failures.push({
          type: 'structural', code: 'count_mismatch', scenario: bs.name, run: r.run,
          message: tag + ' meta.frames=' + metaFr + ' frame lines=' + r.frames
        })
      if (cs.injected_inputs != null && typeof r.bench_inputs == 'number' &&
          r.bench_inputs != cs.injected_inputs) {
        failures.push({
          type: 'structural', code: 'count_mismatch', scenario: bs.name, run: r.run,
          message: tag + ' bench_inputs=' + r.bench_inputs + ' injected=' + cs.injected_inputs
        })
      }
      if (typeof r.frames == 'number' && r.frames < 1)
        failures.push({
          type: 'structural', code: 'missing_frames', scenario: bs.name, run: r.run,
          message: tag + ' no frames recorded'
        })
      if (cs.code == 1) {
        if (typeof r.external_events == 'number' && r.external_events < 1)
          failures.push({
            type: 'structural', code: 'missing_external_events', scenario: bs.name, run: r.run,
            message: tag + ' no external streaming events'
          })
        if (typeof r.external_frames == 'number' && r.external_frames < 1)
          failures.push({
            type: 'structural', code: 'missing_external_frames', scenario: bs.name, run: r.run,
            message: tag + ' no external streaming frames/views'
          })
      }
      if (typeof r.input_dropped == 'number' && r.input_dropped > 0)
        failures.push({
          type: 'structural', code: 'input_dropped', scenario: bs.name, run: r.run,
          message: tag + ' host input_dropped=' + r.input_dropped
        })
      if (typeof r.input_exhausted == 'number' && r.input_exhausted > 0)
        warnings.push({
          type: 'warning', code: 'input_exhausted', scenario: bs.name, run: r.run,
          message: tag + ' host conflict retries exhausted=' + r.input_exhausted
        })
    }
    if (isObject(bs.service) || isObject(cs.service)) {
      const bsvc = isObject(bs.service) ? bs.service : {}
      const csvc = isObject(cs.service) ? cs.service : {}

      for (const key of [ 'conflicts_max', 'retries_max', 'input_conflicts_max', 'fallbacks_max', 'exhausted_max', 'input_dropped_max', 'response_errors_max' ]) {
        if (bsvc[key] != null && csvc[key] != null && csvc[key] > bsvc[key])
          warnings.push({
            type: 'warning', code: 'counter_increased', scenario: bs.name,
            message: 'service.' + key + ' ' + bsvc[key] + ' -> ' + csvc[key]
          })
      }
    }
    const curAll = cs.metrics && cs.metrics.all

    if (curAll && typeof curAll.inputs == 'number' && cs.injected_inputs != null && runs.length) {
      const expected = cs.injected_inputs * runs.length

      if (curAll.inputs != expected) {
        failures.push({
          type: 'structural', code: 'count_mismatch', scenario: bs.name,
          message: 'metrics.all.inputs=' + curAll.inputs + ' expected=' + expected +
                   ' (injected ' + cs.injected_inputs + ' x ' + runs.length + ' runs)'
        })
      }
    }
    // Every baseline metric/scope must still be present with samples; frame
    // sample counts may legitimately change with render optimizations.
    const bScopes = metricScopes(isObject(bs.metrics) ? bs.metrics : {})
    const cScopes = metricScopes(isObject(cs.metrics) ? cs.metrics : {})
    const cMap = new Map(cScopes.map(x => [ x.scope, x.metrics ]))

    for (const { scope, metrics: bmScope } of bScopes) {
      const cmScope = cMap.get(scope)

      if (!cmScope) {
        failures.push({
          type: 'structural', code: 'missing_metric_scope', scenario: bs.name,
          message: 'missing metric scope ' + scope
        })
        continue
      }
      for (const [ key, bv ] of Object.entries(bmScope)) {
        if (!isObject(bv) || bv.n == null)
          continue
        const cv = cmScope[key]

        if (cv == null || typeof cv != 'object') {
          failures.push({
            type: 'structural', code: 'missing_metric', scenario: bs.name,
            message: 'missing metric ' + scope + '.' + key
          })
          continue
        }
        if (bv.n > 0 && cv.n == 0) {
          failures.push({
            type: 'structural', code: 'missing_samples', scenario: bs.name,
            message: scope + '.' + key + ' n=' + cv.n + ' baseline n=' + bv.n
          })
          continue
        }
        for (const stat of [ 'p50_ms', 'p95_ms', 'max_ms' ]) {
          const bval = bv[stat]
          const cval = cv[stat]

          if (typeof bval != 'number' || typeof cval != 'number')
            continue
          const floor = stat == 'max_ms' ? opts.latencyMaxFloorMs : opts.latencyFloorMs
          const reg = regressedHigher(bval, cval, opts.latencyPct, floor)

          deltas.push(deltaEntry('latency', bs.name, scope + '.' + key, stat, bval, cval, reg, {
            threshold_pct: opts.latencyPct,
            floor_ms: floor
          }))
          if (reg) {
            failures.push({
              type: 'timing', code: 'latency_regression', scenario: bs.name,
              metric: scope + '.' + key, stat,
              baseline: round(bval), current: round(cval),
              delta_pct: pctChange(bval, cval), threshold_pct: opts.latencyPct,
              floor_ms: floor,
              message: bs.name + ' ' + scope + '.' + key + '.' + stat + ' ' +
                       round(bval) + ' -> ' + round(cval) + ' ms (' +
                       pctChange(bval, cval) + '%, allowed +' + opts.latencyPct + '% and floor ' + floor + ' ms)'
            })
          }
        }
      }
    }
    // Service CPU/RSS timing deltas (not per-input metrics).
    if (bs.service && cs.service) {
      const serviceChecks = [
        [ 'cpu_ms_median', 'service.cpu_ms_median', opts.servicePct, opts.serviceFloorMs, 'ms' ],
        [ 'cpu_ms_max', 'service.cpu_ms_max', opts.servicePct, opts.serviceFloorMs, 'ms' ],
        [ 'rss_peak_bytes_max', 'service.rss_peak_bytes_max', opts.rssPct, opts.rssFloorBytes, 'bytes' ],
        [ 'rss_delta_bytes_max', 'service.rss_delta_bytes_max', opts.rssPct, opts.rssFloorBytes, 'bytes' ]
      ]

      for (const [ key, label, pct, floor, unit ] of serviceChecks) {
        const bval = bs.service[key]
        const cval = cs.service[key]

        if (typeof bval != 'number' || typeof cval != 'number')
          continue
        const reg = regressedHigher(bval, cval, pct, floor)

        deltas.push(deltaEntry('latency', bs.name, label, 'value', bval, cval, reg, {
          threshold_pct: pct,
          floor: floor,
          unit
        }))
        if (reg) {
          failures.push({
            type: 'timing', code: 'service_regression', scenario: bs.name,
            metric: label, baseline: bval, current: cval,
            delta_pct: pctChange(bval, cval), threshold_pct: pct, floor,
            message: bs.name + ' ' + label + ' ' + bval + ' -> ' + cval + ' ' + unit +
                     ' (' + pctChange(bval, cval) + '%, allowed +' + pct + '% floor ' + floor + ')'
          })
        }
      }
      // External frame rate: lower is a regression (streaming presentation).
      const baseFps = isObject(bs.metrics) && isObject(bs.metrics.all) ? bs.metrics.all.frame_external_fps : null
      const curFps = isObject(cs.metrics) && isObject(cs.metrics.all) ? cs.metrics.all.frame_external_fps : null

      if (typeof baseFps == 'number' && typeof curFps == 'number') {
        const reg = regressedLower(baseFps, curFps, opts.fpsPct, opts.fpsFloor)

        deltas.push(deltaEntry('latency', bs.name, 'all.frame_external_fps', 'value', baseFps, curFps, reg, {
          threshold_pct: opts.fpsPct,
          floor: opts.fpsFloor,
          unit: 'fps'
        }))
        if (reg) {
          failures.push({
            type: 'timing', code: 'fps_regression', scenario: bs.name,
            metric: 'all.frame_external_fps', baseline: baseFps, current: curFps,
            delta_pct: pctChange(baseFps, curFps), threshold_pct: opts.fpsPct, floor: opts.fpsFloor,
            message: bs.name + ' frame_external_fps ' + baseFps + ' -> ' + curFps +
                     ' (allowed -' + opts.fpsPct + '% and floor ' + opts.fpsFloor + ' fps)'
          })
        }
      }
    }
  }
  for (const cs of curScenarios) {
    if (isObject(cs) && baseNames.has(cs.name) == false)
      warnings.push({
        type: 'warning', code: 'extra_scenario', scenario: cs.name,
        message: 'scenario present in current but not baseline (not compared)'
      })
  }
  return { scenarios: scenarioCount, runs: runCount }
}

function checkBuildLoop
(base, cur, opts, failures, warnings, deltas) {
  validateBuildLoopSchema(base, 'baseline', failures)
  validateBuildLoopSchema(cur, 'current', failures)
  const curNoop = cur.noop_host || {}

  if (isOk(curNoop.ok) == false)
    failures.push({
      type: 'structural', code: 'noop_failed',
      message: 'no-op host make failed: ' + (curNoop.reasons || []).join(', ')
    })
  if (curNoop.binary_mtime_unchanged === 0 || curNoop.tree_unchanged === 0)
    failures.push({
      type: 'structural', code: 'noop_modified_tree',
      message: 'no-op host make changed binary/tree'
    })
  for (const section of [ 'host', 'go' ]) {
    const s = cur[section] || {}
    const runs = Array.isArray(s.runs) ? s.runs : []

    if (runs.length == 0)
      failures.push({ type: 'structural', code: 'no_runs', message: section + ' incremental runs missing' })
    for (const r of runs) {
      if (!isObject(r))
        continue
      if (isOk(r.ok) == false)
        failures.push({
          type: 'structural', code: 'build_failed',
          message: section + ' incremental build failed: ' + (r.stderr_tail || 'ok=' + r.ok)
        })
    }
    if (s.warm_build && s.warm_build.ok === 0)
      failures.push({ type: 'structural', code: 'warm_build_failed', message: section + ' warm build failed' })
  }
  const clean = cur.clean_builds || {}

  for (const name of [ 'host', 'syntax' ]) {
    const c = clean[name]

    if (c && c.skipped === 0 && isOk(c.ok) == false)
      failures.push({ type: 'structural', code: 'clean_build_failed', message: 'clean ' + name + ' build failed' })
  }
  const baseGates = base.gates || {}
  const curGates = cur.gates || {}

  for (const gate of [ 'host_incremental', 'go_incremental' ]) {
    const bg = baseGates[gate]
    const cg = curGates[gate]

    if (!isObject(bg) || !isObject(cg))
      continue
    if (isOk(bg.pass) && isOk(cg.pass) == false) {
      failures.push({
        type: 'timing', code: 'build_gate_regressed',
        metric: gate, baseline: bg.median_wall_ms, current: cg.median_wall_ms,
        delta_pct: pctChange(bg.median_wall_ms, cg.median_wall_ms),
        threshold_pct: opts.buildPct, floor_ms: opts.buildFloorMs,
        message: gate + ' gate pass 1 -> 0 (' + cg.median_wall_ms + 'ms/' +
                 cg.median_cpu_ms + 'ms; limit ' + cg.max_wall_ms + '/' + cg.max_cpu_ms + 'ms)'
      })
    }
  }
  const bMetrics = buildMetrics(base)
  const cMetrics = buildMetrics(cur)

  for (const [ metric, bval ] of Object.entries(bMetrics)) {
    const cval = cMetrics[metric]

    if (typeof cval != 'number') {
      failures.push({
        type: 'structural', code: 'missing_metric',
        message: 'missing build metric ' + metric
      })
      continue
    }
    if (typeof bval != 'number')
      continue
    const reg = regressedHigher(bval, cval, opts.buildPct, opts.buildFloorMs)

    deltas.push(deltaEntry('build-loop', null, metric, 'median', bval, cval, reg, {
      threshold_pct: opts.buildPct,
      floor_ms: opts.buildFloorMs
    }))
    if (reg) {
      failures.push({
        type: 'timing', code: 'build_regression', metric,
        baseline: round(bval), current: round(cval),
        delta_pct: pctChange(bval, cval), threshold_pct: opts.buildPct,
        floor_ms: opts.buildFloorMs,
        message: metric + ' ' + round(bval) + ' -> ' + round(cval) + ' ms (' +
                 pctChange(bval, cval) + '%, allowed +' + opts.buildPct + '% and floor ' +
                 opts.buildFloorMs + ' ms)'
      })
    }
  }
  return { metrics: cMetrics }
}

function buildMetrics
(data) {
  const out = {}
  const add = (name, v) => {
    if (typeof v == 'number')
      out[name] = v
  }

  add('host.median_wall_ms', data.host && data.host.median_wall_ms)
  add('host.median_cpu_ms', data.host && data.host.median_cpu_ms)
  add('go.median_wall_ms', data.go && data.go.median_wall_ms)
  add('go.median_cpu_ms', data.go && data.go.median_cpu_ms)
  const clean = data.clean_builds || {}

  for (const name of [ 'host', 'syntax' ]) {
    const c = clean[name]

    if (c && c.skipped === 0) {
      add('clean.' + name + '.wall_ms', c.wall_ms)
      add('clean.' + name + '.cpu_ms', c.cpu_ms)
    }
  }
  return out
}

function checkHostTests
(base, cur, opts, failures, warnings, deltas) {
  validateHostTestsSchema(base, 'baseline', failures)
  validateHostTestsSchema(cur, 'current', failures)
  const scripts = Array.isArray(cur.scripts) ? cur.scripts : []

  if (scripts.length == 0)
    failures.push({ type: 'structural', code: 'no_scripts', message: 'current host-test result has no scripts' })
  if (typeof cur.selected == 'number' && cur.selected != scripts.length)
    failures.push({
      type: 'structural', code: 'count_mismatch',
      message: 'selected=' + cur.selected + ' scripts=' + scripts.length
    })
  if (cur.fast != null && base.fast != null && cur.fast != base.fast)
    failures.push({
      type: 'structural', code: 'incompatible_config',
      message: 'fast flag mismatch (baseline=' + base.fast + ' current=' + cur.fast + ')'
    })
  const baseByName = new Map((Array.isArray(base.scripts) ? base.scripts : []).filter(isObject).map(s => [ s.name, s ]))
  const curByName = new Map(scripts.filter(isObject).map(s => [ s.name, s ]))

  for (const s of scripts) {
    if (!isObject(s))
      continue
    if (s.status != 'pass')
      failures.push({
        type: 'structural', code: 'script_failed', script: s.name,
        message: s.name + ' status=' + s.status + ' exit=' + s.exit_code
      })
    if (s.status == 'timeout')
      failures.push({
        type: 'structural', code: 'timeout', script: s.name,
        message: s.name + ' timed out'
      })
  }
  for (const name of baseByName.keys()) {
    if (curByName.has(name) == false)
      failures.push({
        type: 'structural', code: 'missing_script', script: name,
        message: 'script missing from current run: ' + name
      })
  }
  if (typeof base.total_wall_ms == 'number' && typeof cur.total_wall_ms == 'number') {
    const reg = regressedHigher(base.total_wall_ms, cur.total_wall_ms, opts.testPct, opts.testFloorMs)

    deltas.push(deltaEntry('host-tests', null, 'total_wall_ms', 'median', base.total_wall_ms, cur.total_wall_ms, reg, {
      threshold_pct: opts.testPct,
      floor_ms: opts.testFloorMs
    }))
    if (reg) {
      failures.push({
        type: 'timing', code: 'test_regression', metric: 'total_wall_ms',
        baseline: base.total_wall_ms, current: cur.total_wall_ms,
        delta_pct: pctChange(base.total_wall_ms, cur.total_wall_ms),
        threshold_pct: opts.testPct, floor_ms: opts.testFloorMs,
        message: 'total_wall_ms ' + base.total_wall_ms + ' -> ' + cur.total_wall_ms + ' ms (' +
                 pctChange(base.total_wall_ms, cur.total_wall_ms) + '%, allowed +' + opts.testPct +
                 '% and floor ' + opts.testFloorMs + ' ms)'
      })
    }
  }
  for (const s of scripts) {
    if (!isObject(s))
      continue
    const b = baseByName.get(s.name)

    if (!b || typeof b.wall_ms != 'number' || typeof s.wall_ms != 'number')
      continue
    const reg = regressedHigher(b.wall_ms, s.wall_ms, opts.testScriptPct, opts.testScriptFloorMs)

    deltas.push(deltaEntry('host-tests', s.name, 'wall_ms', 'value', b.wall_ms, s.wall_ms, reg, {
      threshold_pct: opts.testScriptPct,
      floor_ms: opts.testScriptFloorMs
    }))
    if (reg) {
      failures.push({
        type: 'timing', code: 'test_script_regression', scenario: s.name, metric: 'wall_ms',
        baseline: b.wall_ms, current: s.wall_ms,
        delta_pct: pctChange(b.wall_ms, s.wall_ms),
        threshold_pct: opts.testScriptPct, floor_ms: opts.testScriptFloorMs,
        message: s.name + ' wall_ms ' + b.wall_ms + ' -> ' + s.wall_ms + ' ms (' +
                 pctChange(b.wall_ms, s.wall_ms) + '%, allowed +' + opts.testScriptPct + '% and floor ' +
                 opts.testScriptFloorMs + ' ms)'
      })
    }
  }
  return { scripts: scripts.length, selected: cur.selected != null ? cur.selected : scripts.length }
}

function checkTestSuite
(base, cur, opts, failures, deltas) {
  validateTestSuiteSchema(base, 'baseline', failures)
  validateTestSuiteSchema(cur, 'current', failures)
  if (cur.ok != null && isOk(cur.ok) == false)
    failures.push({ type: 'structural', code: 'suite_failed', message: 'current suite ok=' + cur.ok })
  if (isObject(cur) && 'failures' in cur) {
    const count = suiteFailureCount(cur.failures)

    if (count > 0) {
      failures.push({
        type: 'structural', code: 'suite_failed',
        message: 'current suite records ' + count + ' failure entr' +
                 (count == 1 ? 'y' : 'ies') + ': ' +
                 JSON.stringify(cur.failures).slice(0, 600)
      })
    }
  }
  const bMetrics = isObject(base.metrics) ? base.metrics : {}
  const cMetrics = isObject(cur.metrics) ? cur.metrics : {}
  let compared = 0

  for (const [ metric, bval ] of Object.entries(bMetrics)) {
    if (typeof bval != 'number')
      continue
    const cval = cMetrics[metric]

    if (typeof cval != 'number') {
      failures.push({
        type: 'structural', code: 'missing_metric',
        message: 'missing suite metric ' + metric
      })
      continue
    }
    compared++
    const reg = regressedHigher(bval, cval, opts.testPct, opts.testFloorMs)

    deltas.push(deltaEntry('test-suite', null, metric, 'value', bval, cval, reg, {
      threshold_pct: opts.testPct,
      floor_ms: opts.testFloorMs
    }))
    if (reg) {
      failures.push({
        type: 'timing', code: 'suite_regression', metric,
        baseline: bval, current: cval, delta_pct: pctChange(bval, cval),
        threshold_pct: opts.testPct, floor_ms: opts.testFloorMs,
        message: metric + ' ' + bval + ' -> ' + cval + ' ms (' +
                 pctChange(bval, cval) + '%, allowed +' + opts.testPct + '% and floor ' +
                 opts.testFloorMs + ' ms)'
      })
    }
  }
  return { metrics: compared }
}

function checkTestGate
(base, cur, opts, failures, warnings, deltas) {
  validateTestGateSchema(base, 'baseline', failures)
  validateTestGateSchema(cur, 'current', failures)
  if (isObject(base) && isObject(cur) && base.mode != cur.mode)
    failures.push({
      type: 'structural', code: 'incompatible_config',
      message: 'gate mode mismatch (baseline=' + base.mode + ' current=' + cur.mode + ')'
    })
  if (isObject(cur) && isOk(cur.ok) == false)
    failures.push({
      type: 'structural', code: 'gate_failed',
      message: 'current gate ok=' + cur.ok + ' failed_stage=' + (cur.failed_stage || 'unknown')
    })
  const curFailures = Array.isArray(cur.failures) ? cur.failures : []
  if (curFailures.length) {
    failures.push({
      type: 'structural', code: 'gate_failed',
      message: 'current gate records ' + curFailures.length + ' failure(s): ' +
        JSON.stringify(curFailures).slice(0, 600)
    })
  }
  const curStages = Array.isArray(cur.stages) ? cur.stages : []
  const baseStages = Array.isArray(base.stages) ? base.stages : []
  const curByName = new Map(curStages.filter(isObject).map(s => [ s.name, s ]))
  for (const s of curStages) {
    if (!isObject(s))
      continue
    if (s.status != 'pass')
      failures.push({
        type: 'structural', code: 'stage_failed', stage: s.name,
        message: 'stage ' + s.name + ' status=' + s.status + ' exit=' + s.exit_code
      })
  }
  for (const b of baseStages) {
    if (!isObject(b))
      continue
    if (!curByName.has(b.name))
      failures.push({
        type: 'structural', code: 'missing_stage', stage: b.name,
        message: 'stage missing from current gate run: ' + b.name
      })
  }

  // Coverage-count invariants: a drop in any full/fast assertion/stage count
  // or an unexpected skip fails structurally regardless of timing floors.
  const bc = isObject(base.coverage) && isObject(base.coverage.counts) ? base.coverage.counts : {}
  const cc = isObject(cur.coverage) && isObject(cur.coverage.counts) ? cur.coverage.counts : {}
  for (const key of [ 'host_full', 'host_fast', 'logic_full', 'logic_fast',
                      'm5_full', 'm5_fast', 'full_total', 'fast_total' ]) {
    if (typeof bc[key] != 'number')
      continue
    if (typeof cc[key] != 'number') {
      failures.push({
        type: 'structural', code: 'coverage_missing',
        message: 'coverage count missing: ' + key
      })
      continue
    }
    if (cc[key] < bc[key]) {
      failures.push({
        type: 'structural', code: 'coverage_dropped',
        message: 'coverage ' + key + ' dropped ' + bc[key] + ' -> ' + cc[key]
      })
    }
    else if (cc[key] > bc[key]) {
      warnings.push({
        code: 'coverage_grew',
        message: 'coverage ' + key + ' grew ' + bc[key] + ' -> ' + cc[key] +
          ' (refresh baseline artifact when convenient)'
      })
    }
  }
  const bcov = isObject(base.coverage) ? base.coverage : {}
  const ccov = isObject(cur.coverage) ? cur.coverage : {}
  if ('parity_ok' in ccov && ccov.parity_ok !== true)
    failures.push({ type: 'structural', code: 'coverage_parity_failed', message: 'current coverage parity_ok is false' })
  if (ccov.ok != null && isOkFlag(ccov.ok) == false)
    failures.push({ type: 'structural', code: 'coverage_failed', message: 'current coverage ok is false' })
  const bSel = isObject(base.selected) ? base.selected : {}
  const cSel = isObject(cur.selected) ? cur.selected : {}
  for (const comp of [ 'logic-go', 'host-wayland', 'm5', 'orchestrator' ]) {
    const bl = Array.isArray(bSel[comp]) ? bSel[comp].map(String) : null
    const cl = Array.isArray(cSel[comp]) ? cSel[comp].map(String) : null

    if (!bl || !cl)
      continue
    const curSet = new Set(cl)
    const missing = bl.filter(name => !curSet.has(name))
    if (missing.length)
      failures.push({
        type: 'structural', code: 'coverage_dropped',
        message: comp + ' selected entries missing: ' + missing.slice(0, 20).join(', ')
      })
  }
  const bSkip = isObject(base.skipped) ? base.skipped : {}
  const cSkip = isObject(cur.skipped) ? cur.skipped : {}
  for (const comp of [ 'logic-go', 'host-wayland', 'm5' ]) {
    const allowed = new Set(Array.isArray(bSkip[comp]) ? bSkip[comp].map(String) : [])
    const actual = Array.isArray(cSkip[comp]) ? cSkip[comp].map(String) : []
    const added = actual.filter(item => !allowed.has(item))
    if (added.length)
      failures.push({
        type: 'structural', code: 'unexpected_skip',
        message: comp + ' unexpected skipped entries: ' + added.slice(0, 20).join(', ')
      })
  }

  // Timing: generous gross-regression budgets for total wall/CPU and
  // per-stage wall/CPU; both percentage and absolute floor must be exceeded.
  const bMeta = isObject(base.meta) ? base.meta : {}
  const cMeta = isObject(cur.meta) ? cur.meta : {}
  if (typeof bMeta.elapsed_ms == 'number' && typeof cMeta.elapsed_ms == 'number') {
    const reg = regressedHigher(bMeta.elapsed_ms, cMeta.elapsed_ms, opts.gatePct, opts.gateFloorMs)
    deltas.push(deltaEntry('test-gate', null, 'elapsed_ms', 'value',
      bMeta.elapsed_ms, cMeta.elapsed_ms, reg, {
        threshold_pct: opts.gatePct, floor_ms: opts.gateFloorMs
      }))
    if (reg) {
      failures.push({
        type: 'timing', code: 'gate_regression', metric: 'elapsed_ms',
        baseline: bMeta.elapsed_ms, current: cMeta.elapsed_ms,
        delta_pct: pctChange(bMeta.elapsed_ms, cMeta.elapsed_ms),
        threshold_pct: opts.gatePct, floor_ms: opts.gateFloorMs,
        message: 'elapsed_ms ' + bMeta.elapsed_ms + ' -> ' + cMeta.elapsed_ms + ' ms (' +
          pctChange(bMeta.elapsed_ms, cMeta.elapsed_ms) + '%, allowed +' + opts.gatePct +
          '% and floor ' + opts.gateFloorMs + ' ms)'
      })
    }
  }
  const sumCpu = stages => stages.reduce((n, s) => n + (isObject(s) && typeof s.cpu_ms == 'number' ? s.cpu_ms : 0), 0)
  const bCpu = sumCpu(baseStages)
  const cCpu = sumCpu(curStages)

  if (bCpu > 0 || cCpu > 0) {
    const reg = regressedHigher(bCpu, cCpu, opts.gatePct, opts.gateCpuFloorMs)
    deltas.push(deltaEntry('test-gate', null, 'total_cpu_ms', 'value',
      bCpu, cCpu, reg, { threshold_pct: opts.gatePct, floor_ms: opts.gateCpuFloorMs }))
    if (reg) {
      failures.push({
        type: 'timing', code: 'gate_regression', metric: 'total_cpu_ms',
        baseline: bCpu, current: cCpu, delta_pct: pctChange(bCpu, cCpu),
        threshold_pct: opts.gatePct, floor_ms: opts.gateCpuFloorMs,
        message: 'total_cpu_ms ' + bCpu + ' -> ' + cCpu + ' ms (' +
          pctChange(bCpu, cCpu) + '%, allowed +' + opts.gatePct + '% and floor ' +
          opts.gateCpuFloorMs + ' ms)'
      })
    }
  }
  for (const b of baseStages) {
    if (!isObject(b))
      continue
    const c = curByName.get(b.name)

    if (!c)
      continue
    for (const [ metric, floor ] of [ [ 'wall_ms', opts.gateStageFloorMs ],
                                      [ 'cpu_ms', opts.gateCpuFloorMs ] ]) {
      if (typeof b[metric] != 'number' || typeof c[metric] != 'number')
        continue
      const reg = regressedHigher(b[metric], c[metric], opts.gateStagePct, floor)
      deltas.push(deltaEntry('test-gate', b.name, metric, 'value',
        b[metric], c[metric], reg, { threshold_pct: opts.gateStagePct, floor_ms: floor }))
      if (reg) {
        failures.push({
          type: 'timing', code: 'gate_stage_regression', scenario: b.name, metric,
          baseline: b[metric], current: c[metric],
          delta_pct: pctChange(b[metric], c[metric]),
          threshold_pct: opts.gateStagePct, floor_ms: floor,
          message: b.name + ' ' + metric + ' ' + b[metric] + ' -> ' + c[metric] + ' ms (' +
            pctChange(b[metric], c[metric]) + '%, allowed +' + opts.gateStagePct +
            '% and floor ' + floor + ' ms)'
        })
      }
    }
  }
  return {
    mode: cur.mode,
    stages: curStages.length,
    selected: Object.fromEntries(Object.entries(cSel).map(([ k, v ]) =>
      [ k, Array.isArray(v) ? v.length : v ])),
    coverage: cc,
  }
}

function fmt
(value, digits = 2) {
  return typeof value == 'number' ? String(round(value, digits)) : '-'
}

function fmtPct
(value) {
  if (typeof value != 'number')
    return 'n/a'
  return (value >= 0 ? '+' : '') + value + '%'
}

function printLatencyDeltas
(result, base, cur, verbose) {
  if (verbose) {
    for (const d of result.deltas) {
      console.log('perf-gate: delta ' + (d.scenario || '-') + ' ' + d.metric + '.' + d.stat +
                  ' ' + fmt(d.baseline, 3) + ' -> ' + fmt(d.current, 3) +
                  ' (' + fmtPct(d.delta_pct) + ')' + (d.regressed ? ' REGRESSED' : ''))
    }
    return
  }
  const baseScenarios = Array.isArray(base.scenarios) ? base.scenarios : []
  const curScenarios = Array.isArray(cur.scenarios) ? cur.scenarios : []
  const curByName = new Map(curScenarios.filter(isObject).map(s => [ s.name, s ]))

  console.log('perf-gate: latency deltas p50/p95/max (baseline -> current)')
  for (const bs of baseScenarios) {
    if (!isObject(bs))
      continue
    const cs = curByName.get(bs.name)

    if (!cs)
      continue
    for (const metric of coreLatencyMetrics) {
      const bm = bs.metrics && bs.metrics.all ? bs.metrics.all[metric] : null
      const cm = cs.metrics && cs.metrics.all ? cs.metrics.all[metric] : null

      if (!bm || !cm)
        continue
      const cell = (stat) => {
        if (typeof bm[stat] != 'number' || typeof cm[stat] != 'number')
          return '-'
        return fmt(bm[stat]) + '->' + fmt(cm[stat]) + '(' + fmtPct(pctChange(bm[stat], cm[stat])) + ')'
      }

      console.log('perf-gate: ' + bs.name + ' ' + metric + ' p50=' + cell('p50_ms') +
                  ' p95=' + cell('p95_ms') + ' max=' + cell('max_ms'))
    }
    const bsvc = bs.service || {}
    const csvc = cs.service || {}

    console.log('perf-gate: ' + bs.name + ' counters conflicts=' +
                (bsvc.conflicts_max != null ? bsvc.conflicts_max : '-') + '->' +
                (csvc.conflicts_max != null ? csvc.conflicts_max : '-') + ' retries=' +
                (bsvc.retries_max != null ? bsvc.retries_max : '-') + '->' +
                (csvc.retries_max != null ? csvc.retries_max : '-') + ' cpu_ms_med=' +
                fmt(bsvc.cpu_ms_median, 1) + '->' + fmt(csvc.cpu_ms_median, 1))
  }
}

function printGenericDeltas
(result, kind) {
  console.log('perf-gate: ' + kind + ' deltas (baseline -> current)')
  for (const d of result.deltas) {
    console.log('perf-gate: ' + (d.scenario ? d.scenario + ' ' : '') + d.metric +
                (d.stat != 'value' ? '.' + d.stat : '') + ' ' + fmt(d.baseline, 3) + ' -> ' +
                fmt(d.current, 3) + ' (' + fmtPct(d.delta_pct) + ')' +
                (d.regressed ? ' REGRESSED' : ''))
  }
}

function main
() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('perf-gate: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  const base = readJson(opts.baseline)
  const cur = readJson(opts.current)
  const baseKind = kindOf(base)
  const curKind = kindOf(cur)

  if (baseKind != curKind)
    throw new Error('incompatible result kinds: baseline=' + baseKind + ' current=' + curKind)
  const failures = []
  const warnings = []
  const deltas = []
  const thresholds = {
    latency_pct: opts.latencyPct,
    latency_floor_ms: opts.latencyFloorMs,
    latency_max_floor_ms: opts.latencyMaxFloorMs,
    service_pct: opts.servicePct,
    service_floor_ms: opts.serviceFloorMs,
    rss_pct: opts.rssPct,
    rss_floor_bytes: opts.rssFloorBytes,
    fps_pct: opts.fpsPct,
    fps_floor: opts.fpsFloor,
    build_pct: opts.buildPct,
    build_floor_ms: opts.buildFloorMs,
    test_pct: opts.testPct,
    test_floor_ms: opts.testFloorMs,
    test_script_pct: opts.testScriptPct,
    test_script_floor_ms: opts.testScriptFloorMs,
    gate_pct: opts.gatePct,
    gate_floor_ms: opts.gateFloorMs,
    gate_cpu_floor_ms: opts.gateCpuFloorMs,
    gate_stage_pct: opts.gateStagePct,
    gate_stage_floor_ms: opts.gateStageFloorMs
  }
  let summary = null

  if (baseKind == 'latency')
    summary = checkLatency(base, cur, opts, failures, warnings, deltas)
  else if (baseKind == 'build-loop')
    summary = checkBuildLoop(base, cur, opts, failures, warnings, deltas)
  else if (baseKind == 'host-tests')
    summary = checkHostTests(base, cur, opts, failures, warnings, deltas)
  else if (baseKind == 'test-gate')
    summary = checkTestGate(base, cur, opts, failures, warnings, deltas)
  else
    summary = checkTestSuite(base, cur, opts, failures, deltas)
  const structural = failures.filter(f => f.type == 'structural')
  const timing = failures.filter(f => f.type == 'timing')
  const ok = failures.length == 0 ? 1 : 0
  const result = {
    schema: gateSchema,
    timestamp: new Date().toISOString(),
    kind: baseKind,
    baseline: { path: opts.baseline, ...metaSummary(base) },
    current: { path: opts.current, ...metaSummary(cur) },
    thresholds,
    ok,
    structural_failures: structural,
    timing_failures: timing,
    warnings,
    summary,
    deltas
  }

  console.log('perf-gate: kind=' + baseKind + ' baseline=' + opts.baseline + ' current=' + opts.current)
  console.log('perf-gate: structural ' + (structural.length ? 'FAIL (' + structural.length + ')' : 'PASS') +
              ' timing ' + (timing.length ? 'FAIL (' + timing.length + ')' : 'PASS'))
  if (baseKind == 'latency')
    printLatencyDeltas(result, base, cur, opts.verbose)
  else
    printGenericDeltas(result, baseKind)
  for (const f of failures) {
    const label = f.type == 'structural' ? 'STRUCTURAL' : 'TIMING'

    console.log('perf-gate: FAIL ' + label + ' ' + (f.code || '') + ': ' + (f.message || JSON.stringify(f)))
  }
  for (const w of warnings)
    console.log('perf-gate: warn ' + (w.code || '') + ': ' + (w.message || JSON.stringify(w)))
  console.log('perf-gate: ' + (ok ? 'PASS' : 'FAIL') + ' failures=' + failures.length +
              ' structural=' + structural.length + ' timing=' + timing.length +
              ' warnings=' + warnings.length)
  if (opts.json) {
    Fs.mkdirSync(Path.dirname(Path.resolve(opts.json)), { recursive: true })
    Fs.writeFileSync(opts.json, JSON.stringify(result, null, 2) + '\n')
    console.log('perf-gate: json=' + opts.json)
  }
  return ok ? 0 : 1
}

let code

try {
  code = main()
}
catch (e) {
  console.error('perf-gate: ' + (e && (e.stack || e.message) || e))
  code = 2
}
Process.exitCode = code
