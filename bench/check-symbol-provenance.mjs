#!/usr/bin/env node

// Validate the committed symbol benchmark artifact's provenance and audit it
// for absolute paths/tokens/typed fixture text (todo 070). Mirrors the
// provenance conventions used by check-perf-provenance/check-build-provenance:
// clean tree at a full commit reachable from main (or HEAD before merge),
// start/end loadavg, valid timestamp, measured harness/symbol code matching
// the recorded commit, sanitized harness args, required metric schema,
// budget gate freshness, and path/token-free result JSON.
//
// usage: check-symbol-provenance.mjs [--result PATH] [--repo DIR] [--help]

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const defaultRoot = Path.dirname(scriptDir)
const defaultResult = Path.join(scriptDir, 'results', 'symbol-bench.json')
const measuredCode = [
  'bench/symbol-bench.mjs',
  'logic-go/fixtures/symbols/perf/gen.mjs',
  'logic-go/lsp_config.go',
  'logic-go/symbol_index.go',
  'logic-go/symbol_index_service.go',
  'logic-go/symbols.go',
]
const forbiddenPath = /\/home\/|\/root\/|\/tmp\/|\/usr\/|\/opt\/|\/var\/|\/etc\/|\/nix\/|\/private\/|\/mnt\/|\/worktrees|file:\/\//i
const forbiddenToken = /\b(token|secret|password|credential)\b/i
const typedNeedles = [ 'ZqNoLeak9', 'cockpit-edit-marker', 'stream delta ', 'streamed text complete' ]

let failures = 0
function pass(msg) { console.log('PASS ' + msg) }
function fail(msg) { failures += 1; console.error('FAIL ' + msg) }
function check(ok, msg) { if (ok) pass(msg); else fail(msg) }
function usage() {
  return `usage: check-symbol-provenance.mjs [--result PATH] [--repo DIR] [--help]

Validates provenance, schema/budget gates and path/token-free content of the
committed symbol benchmark result (default bench/results/symbol-bench.json).`
}
function parseArgs(argv) {
  const opts = { result: defaultResult, repo: defaultRoot }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a === '--help' || a === '-h') {
      opts.help = true
      continue
    }
    if (a === '--result' || a === '--repo') {
      const v = argv[++i]
      if (!v)
        throw new Error(a + ' needs a path')
      opts[a.slice(2)] = Path.resolve(v)
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  return opts
}
function walkStrings(value, fn, path = '') {
  if (typeof value === 'string')
    fn(value, path)
  else if (Array.isArray(value)) {
    for (let i = 0; i < value.length; i++)
      walkStrings(value[i], fn, path + '[' + i + ']')
  }
  else if (value != null && typeof value === 'object') {
    for (const key of Object.keys(value)) {
      fn(key, path + '<key>')
      walkStrings(value[key], fn, path + '.' + key)
    }
  }
}
function git(repo, args) {
  return spawnSync('git', [ '-C', repo, ...args ], { encoding: 'utf8' })
}
function validLoadavg(v) {
  return Array.isArray(v) && v.length > 0 &&
    v.every(x => typeof x === 'number' && Number.isFinite(x) && x >= 0)
}
function num(v) {
  return typeof v === 'number' && Number.isFinite(v) && v >= 0
}
function summaryOk(s) {
  return s && typeof s === 'object' && Number.isInteger(s.n) && s.n >= 1 &&
    num(s.p50_ms) && num(s.p95_ms) && num(s.max_ms) &&
    s.p50_ms <= s.p95_ms && s.p95_ms <= s.max_ms
}

function main() {
  let opts
  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('symbol provenance: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  let result
  try {
    result = JSON.parse(Fs.readFileSync(opts.result, 'utf8'))
  }
  catch (err) {
    console.error('FAIL cannot parse result JSON: ' + (err && err.message ? err.message : String(err)))
    return 1
  }
  check(result.schema === 'trich-symbol-bench/v1', 'schema is trich-symbol-bench/v1')
  const meta = result.meta || {}
  const head = meta.gitHead
  const fullCommit = /^[0-9a-f]{40}$/.test(String(head || ''))
  check(fullCommit, 'meta.gitHead is a full commit hash (' + head + ')')
  check(meta.gitStatus === 'clean', 'meta.gitStatus is clean')
  check(validLoadavg(meta.loadavgAtStart) && validLoadavg(meta.loadavgAtEnd),
        'meta loadavg start/end recorded')
  check(Number.isFinite(Date.parse(meta.timestamp)), 'meta.timestamp is valid')
  check(Array.isArray(meta.harnessArgs) && meta.harnessArgs.includes('<json>'),
        'meta.harnessArgs sanitizes output path (<json>)')
  check(meta.platform === 'linux', 'meta.platform is linux')
  if (fullCommit) {
    const exists = git(opts.repo, [ 'cat-file', '-e', head + '^{commit}' ])
    const mainReach = git(opts.repo, [ 'merge-base', '--is-ancestor', head, 'main' ])
    const headReach = git(opts.repo, [ 'merge-base', '--is-ancestor', head, 'HEAD' ])
    const codeDiff = git(opts.repo, [ 'diff', '--quiet', head, '--', ...measuredCode ])
    check(exists.status === 0, 'gitHead commit exists in repo')
    if (mainReach.status === 0)
      pass('gitHead reachable from main (' + head + ')')
    else if (headReach.status === 0)
      pass('gitHead reachable from HEAD (pre-merge; main after integration) (' + head + ')')
    else
      fail('gitHead reachable from main/HEAD (' + head + ')')
    check(codeDiff.status === 0, 'measured harness/symbol code matches gitHead')
  }
  check(result.fixture && result.fixture.totalSourceFiles === 1000 &&
        result.fixture.root0SourceFiles === 750 && result.fixture.root1SourceFiles === 250 &&
        result.fixture.tagsEntries >= 50000 && result.fixture.deterministic === true,
        'deterministic multi-root fixture metadata (1000 source files + 50k tag entries)')
  const m = result.metrics || {}
  const idx = m.index || {}
  check(num(idx.cold_build_ms) && idx.cold_build_ms > 0 && idx.cold_build_ms <= 5000,
        'index cold_build_ms measured within 5000 ms budget')
  check(idx.warm && summaryOk(idx.warm.definition) && summaryOk(idx.warm.references) &&
        summaryOk(idx.warm.workspace_symbol), 'warm definition/references/workspace summaries present')
  check(summaryOk(idx.incremental), 'incremental update summary present')
  check(idx.cache && num(idx.cache.file_bytes) && idx.cache.file_bytes > 0 &&
        num(idx.cache.warm_start_ms) && idx.cache.warm_start_ms > 0 &&
        idx.cache.warm_start_ms <= 500 && idx.cache.warm_cache_used === true &&
        idx.cache.dir_mode_owner_only === true && idx.cache.file_mode_owner_only === true,
        'cache warm-start/owner-only metrics within budget')
  check(idx.idle && num(idx.idle.rss_kb) && num(idx.idle.cpu_pct) &&
        idx.idle.cpu_pct <= 2, 'idle RSS/CPU recorded within idle CPU gate')
  check(idx.active && num(idx.active.rss_kb) && num(idx.active.cpu_pct) &&
        idx.active.rss_kb <= 256 * 1024, 'active RSS/CPU recorded within memory gate')
  const tags = m.tags || {}
  check(num(tags.tags_file_bytes) && tags.tags_file_bytes > 0 &&
        tags.tags_entries >= 50000 && num(tags.cold_load_ms) && tags.cold_load_ms <= 500,
        'tags cold load measured within 500 ms budget')
  check(summaryOk(tags.warm) && num(tags.invalidation_ms) && tags.invalidation_ms <= 150 &&
        tags.invalidation_line_ok === true, 'tags warm/invalidation metrics present within budget')
  const startup = m.startup || {}
  check(startup.unconfigured && startup.configured_unused &&
        num(startup.unconfigured.spawn_hello_ms) && num(startup.unconfigured.first_view_ms) &&
        num(startup.configured_unused.spawn_hello_ms) && num(startup.configured_unused.first_view_ms) &&
        startup.configured_unused_cache_dir_created === false &&
        startup.configured_unused_index_untouched === true,
        'startup control/configured-unused metrics recorded with no cache/index work')
  const delta = (startup.configured_unused || {}).spawn_hello_ms -
    (startup.unconfigured || {}).spawn_hello_ms
  check(delta <= 25, 'startup configured-unused delta <= 25 ms')
  const gates = m.gates || {}
  const requiredGates = [
    'cold_index_ms_under_5000', 'warm_definition_p50_under_10',
    'warm_definition_p95_under_50', 'warm_definition_max_under_250',
    'references_p50_under_50', 'references_p95_under_250', 'references_max_under_1000',
    'workspace_p50_under_50', 'workspace_p95_under_250', 'workspace_max_under1000',
    'incremental_p95_under_50', 'cache_warm_under_500', 'cache_owner_only',
    'tags_cold_under_500', 'tags_warm_p50_under_10', 'tags_warm_p95_under_20',
    'tags_warm_max_under_100', 'tags_invalidation_ok', 'tags_invalidation_under_150',
    'idle_cpu_under_2pct',
    'active_rss_under_256mib', 'startup_cache_untouched', 'startup_delta_under_25ms',
  ]
  check(requiredGates.every(k => typeof gates[k] === 'boolean'), 'budget gates object complete')
  check(requiredGates.every(k => gates[k] === true), 'all budget gates pass in artifact')
  const badPaths = []
  const badTokens = []
  const badTyped = []
  walkStrings(result, (value, at) => {
    if (forbiddenPath.test(value))
      badPaths.push(at + '=' + value.slice(0, 120))
    if (forbiddenToken.test(value))
      badTokens.push(at)
    for (const needle of typedNeedles)
      if (value.includes(needle))
        badTyped.push(at + ':' + needle)
  })
  check(badPaths.length === 0, 'result is absolute-path free' +
        (badPaths.length ? ' (' + badPaths.join(', ') + ')' : ''))
  check(badTokens.length === 0, 'result is token/secret-word free' +
        (badTokens.length ? ' (' + badTokens.join(', ') + ')' : ''))
  check(badTyped.length === 0, 'result is typed-fixture-text free')
  if (failures > 0) {
    console.error('symbol provenance check: FAIL (' + failures + ' check(s))')
    return 1
  }
  console.log('symbol provenance check: PASS')
  return 0
}

let code
try { code = main() } catch (e) { console.error('symbol provenance: ' + (e && (e.stack || e.message) || e)); code = 1 }
Process.exitCode = code
