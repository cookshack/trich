#!/usr/bin/env node

// Validate the committed launcher/init benchmark artifacts' provenance.
// Historical todo 029/056 Node-launcher artifacts (launcher-029-before/after)
// keep their clean reachable commit, chronological order, variant, path/token
// and measured-NaN-era checks; their recorded commits must contain the retired
// Node launcher (later 083/084/085 changes are documented and expected).
// New todo 086 init-config-startup-before/after artifacts must record clean
// reachable source commits (baseline via verified git-archive tree, after on
// the clean Go-launcher commit), matching measured harness code, corrected
// fixture shapes, parity/conversion, legacy warning behavior and zero-write
// steady state, and be path/token/typed-text free. Exit 0 on success, 1 on
// any failed check.
//
// usage: check-launcher-provenance.mjs [--results-dir DIR] [--repo DIR] [--help]

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const defaultRoot = Path.dirname(scriptDir)
const defaultResults = Path.join(scriptDir, 'results')
const historicalResults = [
  { file: 'launcher-029-before.json',
    variant: 'baseline-5df10771c',
    launcherPath: 'trich' },
  { file: 'launcher-029-after.json',
    variant: 'current',
    launcherPath: 'bin/trich' },
]
const historicalMeasuredCode = [
  'bench/bench.mjs',
  'bin/trich',
  'bin/trich-profile.mjs',
  'bin/trich-profile-config.mjs',
  'bin/trich-init.mjs',
  'bin/trich-session',
  'bin/trich-session.mjs',
]
const initResults = [
  { file: 'init-config-startup-before.json', role: 'before' },
  { file: 'init-config-startup-after.json', role: 'after' },
]
const initHarnessCode = [
  'bench/bench.mjs',
  'bench/init-config-startup.mjs',
]
const forbiddenPath = /\/home\/|\/root\/|\/tmp\/|\/usr\/|\/opt\/|\/var\/|\/etc\/|\/nix\/|\/private\/|\/mnt\/|worktrees|file:\/\//i
const forbiddenToken = /\b(token|secret|password|credential)\b/i
const tokenLabelPath = /^\.(?:slowest\.)?(?:logic_go_stages|m5_check_stages|top_level_scripts)\[\d+\]\.name$/
const typedNeedles = [ 'ZqNoLeak9', 'cockpit-edit-marker', 'stream delta ', 'streamed text complete' ]
const BASE_COMMIT = '6a905031511e6d8a8d689bea8635ee126bf83186'

let failures = 0

function usage
() {
  return `usage: check-launcher-provenance.mjs [--results-dir DIR] [--repo DIR] [--help]

Validates historical launcher-029 artifacts and new todo 086 init-config
before/after artifacts (clean reachable provenance, measured harness code,
fixture shape/parity/warnings/zero-write, path/token/typed audit).`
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
    const a = argv[ i ]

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

function git
(repoDir, args) {
  return spawnSync('git', [ '-C', repoDir, ...args ], { encoding: 'utf8' })
}

function readTextAtCommit
(repoDir, head, file) {
  const r = git(repoDir, [ 'show', head + ':' + file ])

  return r.status == 0 ? r.stdout : null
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

function isFullCommit
(value) {
  return /^[0-9a-f]{40}$/.test(String(value || ''))
}

function commitExists
(repoDir, head) {
  return git(repoDir, [ 'cat-file', '-e', head + '^{commit}' ]).status == 0
}

function mainReachable
(repoDir, head) {
  return git(repoDir, [ 'merge-base', '--is-ancestor', head, 'main' ]).status == 0
}

function loadResult
(resultsDir, file) {
  try {
    return JSON.parse(Fs.readFileSync(Path.join(resultsDir, file), 'utf8'))
  }
  catch (err) {
    fail(file + ': cannot parse JSON: ' + (err && err.message ? err.message : String(err)))
    return null
  }
}

function auditPathTokenTyped
(file, result) {
  const badPaths = []
  const badTokens = []
  const badTyped = []

  walkStrings(result, (value, at) => {
    if (forbiddenPath.test(value))
      badPaths.push(at + '=' + value.slice(0, 100))
    if (forbiddenToken.test(value) && tokenLabelPath.test(at) == false)
      badTokens.push(at)
    for (const needle of typedNeedles)
      if (value.includes(needle))
        badTyped.push(at + ':' + needle)
  })
  const text = JSON.stringify(result)

  check(badPaths.length == 0,
        file + ': no absolute worktree/tool paths' +
        (badPaths.length ? ' (' + badPaths.slice(0, 4).join(', ') + ')' : ''))
  check(badTokens.length == 0,
        file + ': no token/secret text' +
        (badTokens.length ? ' (' + badTokens.slice(0, 4).join(', ') + ')' : ''))
  check(badTyped.length == 0,
        file + ': no typed fixture text' +
        (badTyped.length ? ' (' + badTyped.slice(0, 4).join(', ') + ')' : ''))
  check(forbiddenPath.test(text) == false, file + ': serialized JSON is path-free')
}

function checkHistorical
(opts, parsed)
{
  const { resultsDir, repoDir } = opts

  for (const spec of historicalResults) {
    const result = loadResult(resultsDir, spec.file)

    if (result == null)
      continue
    parsed.push({ spec, result })
    check(result.tool == 'trich-bench' && result.command == 'launcher',
          spec.file + ': launcher benchmark result')
    check(result.status == 'ok', spec.file + ': status ok')
    check(result.meta != null, spec.file + ': has meta')

    const head = result.meta && result.meta.gitHead
    const fullCommit = isFullCommit(head)

    check(fullCommit, spec.file + ': meta.gitHead is a full commit hash (' + head + ')')
    check(result.meta && result.meta.gitStatus == 'clean',
          spec.file + ': meta.gitStatus is clean')
    if (fullCommit) {
      check(commitExists(repoDir, head), spec.file + ': gitHead commit exists in this repo')
      check(mainReachable(repoDir, head),
            spec.file + ': gitHead is reachable from main')
      const launcherAtHead = readTextAtCommit(repoDir, head, 'bin/trich')

      check(launcherAtHead != null &&
            launcherAtHead.startsWith('#!/usr/bin/env node') &&
            /native cockpit launcher/.test(launcherAtHead),
            spec.file + ': recorded commit contains the historical Node launcher')
      const predatesRetirement = git(repoDir, [ 'merge-base', '--is-ancestor', head, BASE_COMMIT ])

      check(predatesRetirement.status == 0,
            spec.file + ': recorded commit predates Node launcher retirement (6a9050315)')
    }
    check(result.meta && result.meta.launcherVariant == spec.variant,
          spec.file + ': meta.launcherVariant is ' + spec.variant)
    check(result.config && result.config.runs == 5 && result.config.warmup == 1,
          spec.file + ': 5 runs after 1 warmup')
    check(result.config && result.config.launcher &&
          result.config.launcher.variant == spec.variant &&
          result.config.launcher.path == spec.launcherPath,
          spec.file + ': config.launcher is ' + spec.variant + ' at ' + spec.launcherPath)

    for (const sectionName of [ 'direct_host', 'launcher_cold', 'launcher_warm', 'launcher_restore' ]) {
      const section = result.sections && result.sections[ sectionName ]

      check(section != null && section.status == 'ok' &&
            Array.isArray(section.runs) && section.runs.length == 5,
            spec.file + ': ' + sectionName + ' has 5 ok runs')
      if (section == null)
        continue
      if (sectionName != 'direct_host') {
        check(section.config && section.config.launcher &&
              section.config.launcher.variant == spec.variant &&
              section.config.launcher.path == spec.launcherPath,
              spec.file + ': ' + sectionName + ' config.launcher matches')
      }
      check(section.config && section.config.keptTemp == null,
            spec.file + ': ' + sectionName + ' kept no temp dir')
    }
    check(result.sections && result.sections.direct_host &&
          result.sections.direct_host.config &&
          result.sections.direct_host.config.binary == 'host-wayland/trich-host',
          spec.file + ': direct host binary is repo-relative')
    auditPathTokenTyped(spec.file, result)
  }

  if (parsed.length == historicalResults.length) {
    const before = parsed[ 0 ].result
    const after = parsed[ 1 ].result
    const beforeTs = Date.parse(before.meta && before.meta.timestamp)
    const afterTs = Date.parse(after.meta && after.meta.timestamp)

    check(Number.isFinite(beforeTs) && Number.isFinite(afterTs) && beforeTs < afterTs,
          'launcher-029 before timestamp precedes after timestamp')
    check(before.meta && after.meta && before.meta.gitHead == after.meta.gitHead,
          'launcher-029 artifacts record the same merged commit')
  }

  // Current tree must carry the 085 Node-free POSIX wrapper, not the retired
  // Node launcher measured by the historical 029 artifacts.
  let currentLauncher = null

  try {
    currentLauncher = Fs.readFileSync(Path.join(repoDir, 'bin/trich'), 'utf8')
  }
  catch {
  }
  check(currentLauncher != null &&
        currentLauncher.startsWith('#!/bin/sh') &&
        currentLauncher.includes('exec "$bin" "$@"'),
        'current tree trich is the 085 thin POSIX wrapper (historical 029 artifacts predate it)')
  const currentDrift = git(repoDir, [ 'diff', '--quiet', BASE_COMMIT, '--', ...historicalMeasuredCode ])

  // This check is informational on old branches where 085 is not an ancestor;
  // when BASE_COMMIT exists and is an ancestor of HEAD the current tree is
  // expected to differ from the historical Node launcher commit.
  void currentDrift
}

function checkInitArtifact
(opts, spec, result, parsedInit)
{
  const { file, role } = spec
  const meta = result.meta || {}

  check(result.schema == 'trich-init-config-startup/v2',
        file + ': schema is trich-init-config-startup/v2')
  check(meta.timestamp != null && Number.isFinite(Date.parse(meta.timestamp)),
        file + ': meta.timestamp is a valid timestamp')
  check(Array.isArray(meta.loadavgStart) && meta.loadavgStart.length > 0 &&
        Array.isArray(meta.loadavgEnd) && meta.loadavgEnd.length > 0,
        file + ': loadavg start/end recorded')
  check(typeof meta.command == 'string' && meta.command.includes('init-config-startup.mjs'),
        file + ': sanitized reproduction command recorded')

  const head = meta.gitHead
  const fullCommit = isFullCommit(head)

  check(fullCommit, file + ': meta.gitHead is a full commit hash (' + head + ')')
  check(meta.gitStatus == 'clean', file + ': meta.gitStatus is clean')
  if (fullCommit) {
    check(commitExists(opts.repoDir, head), file + ': gitHead commit exists in this repo')
    if (mainReachable(opts.repoDir, head))
      pass(file + ': gitHead is reachable from main')
    else if (git(opts.repoDir, [ 'merge-base', '--is-ancestor', head, 'HEAD' ]).status == 0)
      pass(file + ': gitHead is reachable from HEAD (pre-merge; main after integration)')
    else
      fail(file + ': gitHead is reachable from main')
    const launcherAtHead = readTextAtCommit(opts.repoDir, head, 'bin/trich')

    if (role == 'before') {
      check(launcherAtHead != null && launcherAtHead.startsWith('#!/usr/bin/env node'),
            file + ': baseline gitHead contains the Node launcher')
      check(meta.sourceTree == 'git-archive-verified',
            file + ': baseline tree recorded as git-archive-verified')
    }
    else {
      check(launcherAtHead != null && launcherAtHead.startsWith('#!/bin/sh') &&
            launcherAtHead.includes('exec "$bin" "$@"'),
            file + ': after gitHead contains the 085 POSIX/Go launcher wrapper')
    }
  }

  const harnessHead = meta.harnessHead || meta.gitHead
  const harnessFull = isFullCommit(harnessHead)

  if (meta.harnessHead != null) {
    check(harnessFull, file + ': meta.harnessHead is a full commit hash (' + harnessHead + ')')
    check(commitExists(opts.repoDir, harnessHead),
          file + ': harnessHead commit exists in this repo')
    if (mainReachable(opts.repoDir, harnessHead))
      pass(file + ': harnessHead is reachable from main')
    else if (git(opts.repoDir, [ 'merge-base', '--is-ancestor', harnessHead, 'HEAD' ]).status == 0)
      pass(file + ': harnessHead is reachable from HEAD (pre-merge; main after integration)')
    else
      fail(file + ': harnessHead is reachable from main')
    check(meta.harnessStatus == 'clean', file + ': meta.harnessStatus is clean')
  }
  if (harnessFull) {
    const codeDiff = git(opts.repoDir, [ 'diff', '--quiet', harnessHead, '--', ...initHarnessCode ])

    check(codeDiff.status == 0,
          file + ': measured init harness code matches recorded harness commit')
  }

  const fixtures = result.fixtures || {}
  const owner = fixtures[ 'owner-legacy' ] || {}
  const decl = fixtures[ 'owner-declarative' ] || {}
  const large = fixtures[ 'large-declarative' ] || {}

  check(owner.kind == 'init.mjs' && owner.basename == 'owner-legacy.mjs' &&
        owner.bytes > 0 && /^[0-9a-f]{64}$/.test(owner.sha256 || ''),
        file + ': owner-legacy fixture metadata recorded')
  check(decl.kind == 'init.json' && decl.basename == 'owner-declarative.json' &&
        decl.bytes > 0 && /^[0-9a-f]{64}$/.test(decl.sha256 || ''),
        file + ': owner-declarative fixture metadata recorded')
  check(large.kind == 'init.json' && large.basename == 'large-declarative.json' &&
        large.bytes > 0 && /^[0-9a-f]{64}$/.test(large.sha256 || ''),
        file + ': large-declarative fixture metadata recorded')
  const ownerCounts = owner.counts || {}

  check(ownerCounts.go == 22 && ownerCounts.bind == 9 && ownerCounts.place == 10 &&
        ownerCounts.keyed_place == 10 && ownerCounts.options == 0 &&
        ownerCounts.commands == 0 && ownerCounts.roots == 0,
        file + ': owner-shape counts are 22 go / 9 bind / 10 keyed place with no options/commands/roots')
  const declCounts = decl.counts || {}

  check(declCounts.go == 22 && declCounts.bind == 9 && declCounts.place == 10 &&
        declCounts.keyed_place == 10 && declCounts.options == 0 &&
        declCounts.commands == 0 && declCounts.roots == 0,
        file + ': owner-declarative counts match owner shape')
  const largeCounts = large.counts || {}

  check(largeCounts.go == 240 && largeCounts.bind == 260 && largeCounts.place == 110 &&
        largeCounts.commands == 20 && largeCounts.options == 40 &&
        largeCounts.roots == 8,
        file + ': large fixture counts are 240/260/110/20 + 40 options/8 roots')

  const variantNames = [ 'absent', 'owner-legacy', 'owner-declarative', 'large-declarative' ]
  const variants = result.variants || {}

  for (const name of variantNames) {
    const v = variants[ name ]

    check(v != null && v.status == 'ok', file + ': variant ' + name + ' status ok')
    if (v == null)
      continue
    check(v.meta && v.meta.launcherVariant == meta.launcherVariant,
          file + ': variant ' + name + ' records launcher label')
    for (const sectionName of [ 'launcher_cold', 'launcher_warm', 'launcher_restore' ]) {
      const s = v.sections && v.sections[ sectionName ]

      check(s != null && s.status == 'ok' && s.summary &&
            s.summary.markerMs != null &&
            typeof s.summary.markerMs.median == 'number' && s.summary.markerMs.median > 0,
            file + ': ' + name + ' ' + sectionName + ' ok with marker timing')
      if (s == null || s.stageSummary == null)
        continue
      for (const stage of [ 'cli_ready', 'profile_state', 'profile_config', 'profile_config_write' ])
        check(s.stageSummary[ stage ] != null &&
              typeof s.stageSummary[ stage ].delta.median == 'number',
              file + ': ' + name + ' ' + sectionName + ' records stage ' + stage)
    }
    check(v.sections && v.sections.direct_host && v.sections.direct_host.status == 'ok',
          file + ': ' + name + ' direct_host section ok')
    check(v.config && v.config.profileInit != null,
          file + ': ' + name + ' records profileInit config')
  }

  const warnings = name => (variants[ name ] && variants[ name ].sections &&
    variants[ name ].sections.launcher_cold &&
    variants[ name ].sections.launcher_cold.warnings &&
    variants[ name ].sections.launcher_cold.warnings.codes) || []

  check(warnings('owner-legacy').includes('legacy_init_mjs_deprecated'),
        file + ': owner-legacy records legacy init.mjs deprecation warning')
  check(warnings('absent').includes('legacy_init_mjs') == false &&
        warnings('owner-declarative').includes('legacy_init_mjs') == false,
        file + ': absent/declarative do not emit legacy init.mjs warning')
  if (role == 'after')
    check(warnings('owner-legacy').includes('legacy_init_mjs'),
          file + ': after Go launcher records legacy_init_mjs placeholder warning')

  const parity = result.parity || {}

  check(parity.effective_equal == true &&
        parity.fields_equal != null &&
        Object.values(parity.fields_equal).every(v => v === true),
        file + ': owner legacy .mjs and declarative init.json effective configs equal')
  check(parity.converter_ok == 1 && parity.converter_equal == 1,
        file + ': legacy -> declarative converter round-trip equal')
  check(parity.legacy_counts && parity.declarative_counts &&
        parity.legacy_counts.commands == 32 && parity.legacy_counts.bindings == 41 &&
        parity.legacy_counts.places == 10 &&
        parity.declarative_counts.commands == 32 && parity.declarative_counts.bindings == 41 &&
        parity.declarative_counts.places == 10,
        file + ': parity effective counts match 22 go + 9 bind + 10 keyed place')

  const components = result.components || {}

  check(components.runs > 0, file + ': components recorded')
  const startup = components.launcher_startup || {}
  const help = startup.launcher_help_ms

  check(help != null && typeof help.median == 'number' && help.median > 0,
        file + ': launcher --help startup component recorded')
  if (role == 'after') {
    check(startup.launcher_binary_present == 1 &&
          startup.launcher_binary_version_ms != null &&
          typeof startup.launcher_binary_version_ms.median == 'number',
          file + ': after Go binary --version component recorded')
  }
  const persistence = components.persistence || {}

  for (const name of variantNames) {
    const p = persistence[ name ]

    check(p != null && p.samples == components.runs,
          file + ': persistence component ' + name + ' samples recorded')
    if (p == null)
      continue
    check(p.zero_write_second_all == true &&
          Array.isArray(p.profile_store_changed_second) &&
          p.profile_store_changed_second.every(v => v == 0),
          file + ': ' + name + ' steady-state second launch performs zero store writes')
    check(p.profile_config_first_ms != null && p.profile_config_first_ms.median > 0 &&
          p.profile_config_second_ms != null && p.profile_config_second_ms.median > 0,
          file + ': ' + name + ' first/second profile_config timings recorded')
    check(p.profile_config_bytes_first != null && p.profile_config_bytes_first.median > 0,
          file + ': ' + name + ' profile-config payload bytes recorded')
  }
  const pAbsent = persistence.absent || {}
  const pLegacy = persistence[ 'owner-legacy' ] || {}
  const pDecl = persistence[ 'owner-declarative' ] || {}
  const pLarge = persistence[ 'large-declarative' ] || {}

  check((pAbsent.profile_store_changed_first || []).every(v => v == 0) &&
        (pAbsent.profile_config_warnings || []).includes('init_missing') &&
        (pAbsent.profile_config_counts || {}).commands == 0,
        file + ': absent fixture has init_missing, zero commands and no first-launch writes')
  if (role == 'after')
    check((pLegacy.profile_config_warnings || []).includes('legacy_init_mjs'),
          file + ': owner-legacy profile config carries legacy_init_mjs warning')
  check((pDecl.profile_store_changed_first || []).every(v => v == 1) &&
        (pDecl.profile_config_counts || {}).commands == 32 &&
        (pDecl.profile_config_counts || {}).bindings == 41 &&
        (pDecl.profile_config_counts || {}).places == 10,
        file + ': owner-declarative first launch persists and carries owner-shape effective config')
  check((pLarge.profile_store_changed_first || []).every(v => v == 1) &&
        (pLarge.profile_config_bytes_first || {}).median > 100000 &&
        (pLarge.profile_config_counts || {}).places == 110,
        file + ': large fixture first launch persists large payload')
  if (role == 'after') {
    check((pLegacy.profile_store_changed_first || []).every(v => v == 0) &&
          (pLegacy.profile_config_counts || {}).commands == 0,
          file + ': after Go launcher does not evaluate/write legacy init.mjs')
  }
  else {
    check((pLegacy.profile_store_changed_first || []).every(v => v == 1) &&
          (pLegacy.profile_config_counts || {}).commands == 32,
          file + ': baseline Node launcher evaluates/persists legacy init.mjs')
  }

  auditPathTokenTyped(file, result)
  parsedInit.push({ spec, result })
}

function main
() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('launcher provenance: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }

  const parsedHistorical = []

  checkHistorical(opts, parsedHistorical)

  const parsedInit = []

  for (const spec of initResults) {
    const result = loadResult(opts.resultsDir, spec.file)

    if (result != null)
      checkInitArtifact(opts, spec, result, parsedInit)
  }
  if (parsedInit.length == initResults.length) {
    const before = parsedInit[ 0 ].result.meta
    const after = parsedInit[ 1 ].result.meta

    check(before.gitHead != after.gitHead,
          'init-config before/after record distinct source commits')
    check(before.timestamp != null && after.timestamp != null &&
          Date.parse(before.timestamp) <= Date.parse(after.timestamp),
          'init-config before timestamp precedes/equals after timestamp')
    if (isFullCommit(before.gitHead) && isFullCommit(after.gitHead)) {
      const anc = git(opts.repoDir, [ 'merge-base', '--is-ancestor', before.gitHead, after.gitHead ])

      check(anc.status == 0, 'init-config baseline commit is an ancestor of after commit')
      check(before.gitHead == BASE_COMMIT,
            'init-config baseline gitHead is the 085 parent 6a9050315')
    }
    check(before.launcherVariant != after.launcherVariant,
          'init-config before/after launcher labels differ')
  }

  if (failures > 0) {
    console.error('launcher provenance check: FAIL (' + failures + ' check(s))')
    return 1
  }
  console.log('launcher provenance check: PASS')
  return 0
}

let code

try {
  code = main()
}
catch (e) {
  console.error('launcher provenance: ' + (e && (e.stack || e.message) || e))
  code = 1
}
Process.exitCode = code
