#!/usr/bin/env node

// Validate the committed build-loop benchmark artifacts' provenance (todo 057):
// each JSON result must record a clean tree at a full commit reachable from
// main (or from HEAD on an unmerged feature branch, so pre-merge checks work),
// report both the explicit default adapter anchor and the informational root
// service package timing, keep the D12 gate values unchanged and passing, be
// path/token/typed-text free, and have been produced by the committed measured
// bench/build code. Exit 0 on success, 1 on any failed check.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const rootDir = Path.dirname(scriptDir)
const resultsDir = Path.join(scriptDir, 'results')
const results = [
  'build-loop-current.json',
  'build-loop-032.json',
]
const measuredCode = [
  'bench/build-loop.mjs',
  'host-wayland/Makefile',
  'logic-go/Makefile',
]
const expectedAnchor = 'internal/opencodehttp/opencode_http.go'
const expectedRoot = 'views.go'
const forbiddenPath = /\/home\/|\/root\/|\/tmp\/|\/usr\/|\/opt\/|\/var\/|\/etc\/|\/nix\/|\/private\/|\/mnt\/|\/worktrees|file:\/\//i
const forbiddenToken = /\b(token|secret|password|credential)\b/i
const typedNeedles = [ 'ZqNoLeak9', 'cockpit-edit-marker', 'stream delta ', 'streamed text complete' ]

let failures = 0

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

function git
(args) {
  return spawnSync('git', [ '-C', rootDir, ...args ], { encoding: 'utf8' })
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

function median
(values) {
  const xs = values.filter(v => typeof v == 'number' && Number.isFinite(v)).sort((a, b) => a - b)

  if (xs.length == 0)
    return null
  if (xs.length % 2)
    return xs[(xs.length - 1) / 2]
  return (xs[xs.length / 2 - 1] + xs[xs.length / 2]) / 2
}

function checkSection
(file, name, section, gated)
{
  check(section != null && typeof section == 'object',
        file + ': ' + name + ' section present')
  if (section == null || typeof section != 'object')
    return

  check(section.warm_build != null && section.warm_build.ok == 1,
        file + ': ' + name + ' warm build ok')
  check(Array.isArray(section.runs) && section.runs.length == 3 &&
        section.runs.every(r => r && r.ok == 1 &&
          typeof r.wall_ms == 'number' && typeof r.cpu_ms == 'number'),
        file + ': ' + name + ' has 3 ok timed runs')
  if (Array.isArray(section.runs)) {
    const wall = median(section.runs.map(r => r.wall_ms))
    const cpu = median(section.runs.map(r => r.cpu_ms))

    check(section.median_wall_ms === wall && section.median_cpu_ms === cpu,
          file + ': ' + name + ' medians match run medians')
  }
  if (gated) {
    check(section.source == expectedAnchor,
          file + ': gated Go anchor is default adapter source (' + section.source + ')')
    check(section.role == 'gated-d12-anchor',
          file + ': gated Go section role is gated-d12-anchor')
  }
}

const parsed = []

for (const file of results) {
  const filePath = Path.join(resultsDir, file)
  let result

  try {
    result = JSON.parse(Fs.readFileSync(filePath, 'utf8'))
  }
  catch (err) {
    fail(file + ': cannot parse JSON: ' + (err && err.message ? err.message : String(err)))
    continue
  }
  parsed.push({ file, result })
  check(result.schema == 'trich-build-loop/v1', file + ': schema is trich-build-loop/v1')
  check(result.ok == 1 && Array.isArray(result.errors) && result.errors.length == 0,
        file + ': result ok with no errors')
  check(result.meta != null, file + ': has meta')

  const meta = result.meta || {}
  const head = meta.gitHead || meta.commit
  const fullCommit = /^[0-9a-f]{40}$/.test(head || '')

  check(fullCommit, file + ': meta.gitHead is a full commit hash (' + head + ')')
  check(meta.gitStatus == 'clean', file + ': meta.gitStatus is clean')
  if (fullCommit) {
    const exists = git([ 'cat-file', '-e', head + '^{commit}' ])
    const mainReach = git([ 'merge-base', '--is-ancestor', head, 'main' ])
    const headReach = git([ 'merge-base', '--is-ancestor', head, 'HEAD' ])
    const codeDiff = git([ 'diff', '--quiet', head, '--', ...measuredCode ])

    check(exists.status == 0, file + ': gitHead commit exists in this repo')
    if (mainReach.status == 0)
      check(true, file + ': gitHead is reachable from main')
    else
      check(headReach.status == 0,
            file + ': gitHead is reachable from HEAD (pre-merge; main after integration)')
    check(codeDiff.status == 0,
          file + ': measured bench/build code matches gitHead')
  }
  check(Number.isFinite(Date.parse(meta.timestamp)),
        file + ': meta.timestamp is a valid timestamp')
  check(Array.isArray(meta.loadavgAtStart) && Array.isArray(meta.loadavgAtEnd),
        file + ': loadavg start/end recorded')
  check(meta.go_source == expectedAnchor,
        file + ': meta.go_source is default adapter anchor (' + meta.go_source + ')')
  check(/package-isolated HTTP\/SSE adapter/.test(String(meta.go_anchor || '')),
        file + ': meta.go_anchor names package-isolated HTTP/SSE adapter')
  check(meta.go_anchor_role == 'gated-d12-anchor',
        file + ': meta.go_anchor_role is gated-d12-anchor')
  check(meta.go_anchor_is_default == 1,
        file + ': meta.go_anchor_is_default is 1')
  check(meta.commit == head,
        file + ': meta.commit matches meta.gitHead')
  check(meta.go_root_source == expectedRoot,
        file + ': meta.go_root_source is root source (' + meta.go_root_source + ')')
  check(/root service package/.test(String(meta.go_root || '')),
        file + ': meta.go_root names root service package')
  check(meta.go_root_role == 'informational-root-service-not-gated',
        file + ': meta.go_root_role is informational/not gated')
  check(/deferred/.test(String(meta.go_anchor_decision || '')) &&
        /adapter/.test(String(meta.go_anchor_decision || '')),
        file + ': meta.go_anchor_decision records adapter anchor + deferred root split')

  const config = result.config || {}

  check(config.runs == 3 && config.warmup == 1,
        file + ': 3 measured runs after 1 warmup')
  check(config.go_source == expectedAnchor &&
        config.go_root_source == expectedRoot &&
        config.clean_builds == 1,
        file + ': config records anchor/root sources and clean builds')

  const commands = result.commands || {}

  check(commands.host == 'make -C host-wayland' &&
        commands.go == 'make -C logic-go build',
        file + ': default host/Go build commands recorded')
  const realGoBuild = /go build -ldflags "-X trich\.BuildKey=v1-[0-9a-f]{24}" -o \.build\/trich-service \.\/cmd\/trich-service/

  check(typeof commands.go_build == 'string' && realGoBuild.test(commands.go_build),
        file + ': sanitized go build command recorded')
  check(typeof commands.go_root_build == 'string' && realGoBuild.test(commands.go_root_build),
        file + ': sanitized go root build command recorded')
  check(typeof commands.host_compile == 'string' && / -c /.test(commands.host_compile),
        file + ': sanitized host compile command recorded')

  const gates = result.gates || {}
  const hostGate = gates.host_incremental || {}
  const goGate = gates.go_incremental || {}

  check(hostGate.max_wall_ms == 2000 && hostGate.max_cpu_ms == 4000 &&
        goGate.max_wall_ms == 2000 && goGate.max_cpu_ms == 4000,
        file + ': D12 gate values unchanged (2000/4000 ms)')
  check(hostGate.pass == 1 && goGate.pass == 1,
        file + ': host and Go D12 gates pass')
  for (const [ name, gate ] of [ [ 'host_incremental', hostGate ], [ 'go_incremental', goGate ] ]) {
    check(typeof gate.median_wall_ms == 'number' && typeof gate.median_cpu_ms == 'number' &&
          gate.median_wall_ms <= gate.max_wall_ms && gate.median_cpu_ms <= gate.max_cpu_ms,
          file + ': ' + name + ' medians within gates')
  }

  checkSection(file, 'host', result.host, false)
  checkSection(file, 'go', result.go, true)
  check(result.go_root != null && result.go_root.source == expectedRoot &&
        result.go_root.role == 'informational-root-service-not-gated' &&
        result.go_root.same_as_anchor == 0,
        file + ': go_root section reports views.go informationally')
  checkSection(file, 'go_root', result.go_root, false)
  if (result.go_root && result.go_root.d12_reference) {
    const ref = result.go_root.d12_reference
    const within = result.go_root.median_wall_ms <= ref.max_wall_ms &&
      result.go_root.median_cpu_ms <= ref.max_cpu_ms

    check(ref.max_wall_ms == 2000 && ref.max_cpu_ms == 4000 &&
          ref.within_gate == (within ? 1 : 0),
          file + ': go_root D12 reference values consistent')
  }
  else
    fail(file + ': go_root has d12_reference')

  check(result.noop_host != null && result.noop_host.ok == 1 &&
        Array.isArray(result.noop_host.reasons) && result.noop_host.reasons.length == 0,
        file + ': no-op host make passed')
  check(result.clean_builds && result.clean_builds.host &&
        result.clean_builds.syntax &&
        result.clean_builds.host.ok == 1 && result.clean_builds.syntax.ok == 1,
        file + ': informational clean host/syntax builds ok')

  const text = JSON.stringify(result)
  const badPaths = []
  const badTokens = []

  walkStrings(result, (value, at) => {
    if (forbiddenPath.test(value))
      badPaths.push(at)
    if (forbiddenToken.test(value))
      badTokens.push(at)
  })
  check(badPaths.length == 0,
        file + ': no absolute worktree/toolchain paths' +
        (badPaths.length ? ' (' + badPaths.join(', ') + ')' : ''))
  check(badTokens.length == 0,
        file + ': no token/secret text' +
        (badTokens.length ? ' (' + badTokens.join(', ') + ')' : ''))
  check(typedNeedles.every(n => text.includes(n) == false),
        file + ': no typed fixture text')
  check(forbiddenPath.test(text) == false, file + ': serialized JSON is path-free')
}

if (failures > 0) {
  console.error('build provenance check: FAIL (' + failures + ' check(s))')
  Process.exitCode = 1
}
else
  console.log('build provenance check: PASS')
