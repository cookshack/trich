#!/usr/bin/env node

// Validate committed forward performance artifact provenance and audit every
// committed result JSON (todo 082). Forward artifacts
// (latency-current, build-loop-current, host-tests-current, test-suite-current,
// m5-perf-current) must record a clean tree at a full commit reachable from
// main, start/end loadavg, a valid timestamp, and measured harness code still
// matching that commit. Every JSON under results/ is also checked for absolute
// paths (including /usr compiler include flags), token/secret text and typed
// fixture text. Exit 0 on success, 1 on any failed check.
//
// usage: check-perf-provenance.mjs [--results-dir DIR] [--repo DIR] [--help]

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const defaultRoot = Path.dirname(scriptDir)
const defaultResults = Path.join(scriptDir, 'results')
const forwardArtifacts = [
  'latency-current.json',
  'build-loop-current.json',
  'host-tests-current.json',
  'test-suite-current.json',
  'm5-perf-current.json',
  'test-gate-fast-current.json',
  'test-gate-full-current.json',
]
const measuredHarnessCode = [
  'bench/latency.mjs',
  'bench/test-suite-capture.mjs',
  'bench/build-loop.mjs',
  'bench/test-gate.mjs',
  'bench/test-coverage.mjs',
  'bench/test-tier-config.mjs',
  'bench/test-tiers.json',
  'bin/with-heavy-lock',
  'host-wayland/Makefile',
  'logic-go/Makefile',
  'host-wayland/tests/run.sh',
  'host-wayland/test-headless.sh',
  'logic-go/test.sh',
  'm4/check.mjs',
  'm4/combined-host.sh',
  'm5/check.mjs',
  'm5/perf.mjs',
  'm5/workflow-host.sh',
  'oracle/run.mjs',
]
const forbiddenPath = /\/home\/|\/root\/|\/tmp\/|\/usr\/|\/opt\/|\/var\/|\/etc\/|\/nix\/|\/private\/|\/mnt\/|\/worktrees|file:\/\//i
const forbiddenToken = /\b(token|secret|password|credential)\b/i
// Test stage labels can legitimately describe token/secret/credential
// coverage (e.g. "agent CLI socket demo (... token/role, conflict)"); they are
// schema-controlled timing labels, not persisted secrets/tokens.
const tokenLabelPath = /^(?:\.(?:slowest\.)?(?:logic_go_stages|m5_check_stages|top_level_scripts)\[\d+\]\.name|\.components\.(?:logic_go\.(?:stages|slowest)|host_wayland\.(?:scripts|slowest)|m5\.(?:stages|slowest))\[\d+\]\.name)$/
const typedNeedles = [ 'ZqNoLeak9', 'cockpit-edit-marker', 'stream delta ', 'streamed text complete' ]

let failures = 0

function usage
() {
  return `usage: check-perf-provenance.mjs [--results-dir DIR] [--repo DIR] [--help]

Validates provenance of the committed forward perf artifacts and audits every
result JSON for absolute paths, tokens and typed fixture text.`
}

function pass
(message) {
  console.log('PASS ' + message)
}

function fail
(message) {
  failures += 1
  console.error('FAIL ' + message)
}

function check
(ok, message) {
  if (ok)
    pass(message)
  else
    fail(message)
}

function parseArgs
(argv) {
  const opts = { resultsDir: defaultResults, repoDir: defaultRoot }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    if (a == '--help' || a == '-h') {
      opts.help = 1
      continue
    }
    if (a == '--results-dir') {
      const v = argv[++i]

      if (!v)
        throw new Error('--results-dir needs a path')
      opts.resultsDir = Path.resolve(v)
      continue
    }
    if (a == '--repo') {
      const v = argv[++i]

      if (!v)
        throw new Error('--repo needs a path')
      opts.repoDir = Path.resolve(v)
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  return opts
}

function walkStrings
(value, fn, path = '') {
  if (typeof value == 'string')
    fn(value, path)
  else if (Array.isArray(value)) {
    for (let i = 0; i < value.length; i++)
      walkStrings(value[ i ], fn, path + '[' + i + ']')
  }
  else if (value != null && typeof value == 'object') {
    for (const key of Object.keys(value)) {
      fn(key, path + '<key>')
      walkStrings(value[ key ], fn, path + '.' + key)
    }
  }
}

function git
(repoDir, args) {
  return spawnSync('git', [ '-C', repoDir, ...args ], { encoding: 'utf8' })
}

function validLoadavg
(value) {
  return Array.isArray(value) && value.length > 0 &&
    value.every(v => typeof v == 'number' && Number.isFinite(v) && v >= 0)
}

function main
() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('perf provenance: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }

  const { resultsDir, repoDir } = opts

  for (const file of forwardArtifacts) {
    const filePath = Path.join(resultsDir, file)
    let result

    try {
      result = JSON.parse(Fs.readFileSync(filePath, 'utf8'))
    }
    catch (err) {
      fail(file + ': cannot parse JSON: ' + (err && err.message ? err.message : String(err)))
      continue
    }

    const meta = result.meta || {}
    const head = meta.gitHead
    const fullCommit = /^[0-9a-f]{40}$/.test(String(head || ''))

    check(fullCommit, file + ': meta.gitHead is a full commit hash (' + head + ')')
    check(meta.gitStatus == 'clean', file + ': meta.gitStatus is clean')
    check(validLoadavg(meta.loadavgAtStart) && validLoadavg(meta.loadavgAtEnd),
          file + ': loadavg start/end recorded')
    check(Number.isFinite(Date.parse(meta.timestamp)),
          file + ': meta.timestamp is a valid timestamp')

    if (fullCommit) {
      const exists = git(repoDir, [ 'cat-file', '-e', head + '^{commit}' ])
      const mainReach = git(repoDir, [ 'merge-base', '--is-ancestor', head, 'main' ])
      const headReach = git(repoDir, [ 'merge-base', '--is-ancestor', head, 'HEAD' ])
      const codeDiff = git(repoDir, [ 'diff', '--quiet', head, '--', ...measuredHarnessCode ])

      check(exists.status == 0, file + ': gitHead commit exists in this repo')
      if (mainReach.status == 0)
        pass(file + ': gitHead is reachable from main (' + head + ')')
      else if (headReach.status == 0)
        pass(file + ': gitHead is reachable from HEAD (pre-merge; main after integration) (' + head + ')')
      else
        fail(file + ': gitHead is reachable from main (' + head + ')')
      check(codeDiff.status == 0,
            file + ': measured harness code matches gitHead')
    }

    if (file == 'test-gate-fast-current.json' || file == 'test-gate-full-current.json') {
      const wantMode = file == 'test-gate-fast-current.json' ? 'fast' : 'full'
      const stages = Array.isArray(result.stages) ? result.stages : []
      const cov = result.coverage || {}
      const verified = cov.verified_counts || {}

      check(result.schema == 'trich-test-gate/v1',
            file + ': schema is trich-test-gate/v1')
      check(result.mode == wantMode && (result.tier == null || result.tier == wantMode),
            file + ': mode is ' + wantMode)
      check(result.ok === 1 || result.ok === true,
            file + ': ok is 1')
      check(Array.isArray(result.failures) && result.failures.length == 0,
            file + ': failures array is empty')
      check(stages.length == 4 && stages.every(s => s && s.status == 'pass' &&
            typeof s.wall_ms == 'number' && typeof s.cpu_ms == 'number'),
            file + ': 4 orchestrator stages all PASS with wall/cpu timing')
      check(cov.schema == 'trich-test-coverage/v1' && (cov.ok === 1 || cov.ok === true) &&
            cov.parity_ok === true, file + ': coverage parity PASS')
      check(result.meta && typeof result.meta.elapsed_ms == 'number' &&
            typeof result.meta.lock_wait_ms == 'number',
            file + ': elapsed_ms and lock_wait_ms recorded')
      if (wantMode == 'fast')
        check(verified.host_selected == 100 && verified.logic_selected == 27 &&
              verified.m5_selected == 4 && verified.m5_skipped == 7,
              file + ': fast selected counts (host 100 / logic 27 / m5 4, 7 documented skips)')
      else
        check(verified.host_selected == 108 && verified.logic_selected == 60 &&
              verified.m5_selected == 9 && verified.m5_skipped == 2,
              file + ': full selected counts (host 108 / logic 60 / m5 9, 2 replaced skips)')
    }

    if (file == 'latency-current.json') {
      const scenarios = Array.isArray(result.scenarios) ? result.scenarios : []
      const geometry = meta.geometry || {}

      check(result.schema == 'trich-interactive-latency-digest/v1',
            file + ': schema is trich-interactive-latency-digest/v1')
      check(meta.headlessWeston == 1 && meta.display == null,
            file + ': headless Weston capture recorded')
      const passFlag = v => v === true || v === 1

      check(meta.repeat == 2 && scenarios.length == 23 &&
            scenarios.every(s => Array.isArray(s.runs) && s.runs.length == 2 &&
              passFlag(s.ok) && s.runs.every(r => passFlag(r.ok))),
            file + ': 23 scenarios x2 all PASS')
      check(geometry.width == 2000 && geometry.height == 1200 && geometry.scale == 2,
            file + ': default 2000x1200@2 geometry recorded')
      check(Array.isArray(meta.harnessArgs) &&
            meta.harnessArgs.includes('<json>') &&
            meta.harnessArgs.includes('--digest'),
            file + ': harnessArgs keeps sanitized output path (<json>)')
    }
  }

  let resultFiles = []

  try {
    resultFiles = Fs.readdirSync(resultsDir).filter(f => f.endsWith('.json')).sort()
  }
  catch (err) {
    fail('results dir unreadable: ' + (err && err.message ? err.message : String(err)))
  }

  for (const file of resultFiles) {
    let result

    try {
      result = JSON.parse(Fs.readFileSync(Path.join(resultsDir, file), 'utf8'))
    }
    catch (err) {
      fail(file + ': cannot parse JSON for path/token audit: ' +
           (err && err.message ? err.message : String(err)))
      continue
    }
    const badPaths = []
    const badTokens = []
    const badTyped = []

    walkStrings(result, (value, at) => {
      if (forbiddenPath.test(value))
        badPaths.push(at + '=' + value.slice(0, 120))
      if (forbiddenToken.test(value) && tokenLabelPath.test(at) == false)
        badTokens.push(at)
      for (const needle of typedNeedles)
        if (value.includes(needle))
          badTyped.push(at + ':' + needle)
    })
    check(badPaths.length == 0,
          file + ': no absolute paths' +
          (badPaths.length ? ' (' + badPaths.join(', ') + ')' : ''))
    check(badTokens.length == 0,
          file + ': no token/secret text' +
          (badTokens.length ? ' (' + badTokens.join(', ') + ')' : ''))
    check(badTyped.length == 0,
          file + ': no typed fixture text' +
          (badTyped.length ? ' (' + badTyped.join(', ') + ')' : ''))
  }

  if (failures > 0) {
    console.error('perf provenance check: FAIL (' + failures + ' check(s))')
    return 1
  }
  console.log('perf provenance check: PASS')
  return 0
}

let code

try {
  code = main()
}
catch (e) {
  console.error('perf provenance: ' + (e && (e.stack || e.message) || e))
  code = 1
}
Process.exitCode = code
