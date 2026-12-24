#!/usr/bin/env node

// Measure profile-init startup on the daily bin/trich path
// (todo 086). Works for both the retired Node launcher (clean baseline commit
// exported with --root/--source-commit) and the Go launcher + declarative init
// config, with isolated temp runtime/work/profile dirs and headless Weston.
// Fixtures are generated at run time from synthetic temp paths; results record
// only variant/basename/bytes/sha256/counts, warning codes and numeric timings
// (never fixture contents, absolute paths or tokens).
//
// Usage:
//   node bench/init-config-startup.mjs --runs 5 --warmup 1 \
//     --json bench/results/init-config-startup-after.json
//   node bench/init-config-startup.mjs --runs 5 --warmup 1 \
//     --root /tmp/base-6a9050315 --source-commit <40-hex> \
//     --launcher-label baseline-6a9050315 \
//     --json bench/results/init-config-startup-before.json
//   --keep-temp        keep generated fixture/temp tree for inspection
//   --raw-dir DIR      save raw bench.mjs launcher JSON per variant there
//   --skip-components  skip isolated persistence/startup/parity components
//   --components-runs N (default 5)

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptPath = Url.fileURLToPath(import.meta.url)
const benchDir = Path.dirname(scriptPath)
const harnessRoot = Path.dirname(benchDir)
const benchMjs = Path.join(benchDir, 'bench.mjs')
const variants = [ 'absent', 'owner-legacy', 'owner-declarative', 'large-declarative' ]

function usage
() {
  return `usage: node bench/init-config-startup.mjs [options]

Options:
  --runs N             measured launcher runs per scenario (default 5)
  --warmup N           launcher warmup runs per scenario (default 1)
  --components-runs N  isolated component samples (default 5)
  --json PATH          write result JSON
  --raw-dir DIR        keep raw bench.mjs launcher JSON per variant
  --keep-temp          keep generated temp dirs (debug)
  --skip-components    skip isolated startup/persistence/parity components
  --root DIR           measured checkout root (baseline/after); default repo root
  --source-commit HASH for --root export provenance: full main-reachable commit
                       whose tracked trich tree must match DIR exactly
  --launcher PATH      launcher binary for bench.mjs (default root/bin/trich)
  --launcher-label TXT provenance label passed to bench.mjs
  --verbose            progress on stderr
`
}

function parseArgs
(argv) {
  const opts = {
    runs: 5, warmup: 1, componentsRuns: 5, keepTemp: 0, skipComponents: 0,
    json: null, rawDir: null, verbose: 0, root: null, sourceCommit: null,
    launcher: null, launcherLabel: null, help: 0,
  }

  const need = (i, name) => {
    if (i + 1 >= argv.length)
      throw new Error('missing value for ' + name)
    return argv[ i + 1 ]
  }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[ i ]

    if (a == '--runs') { opts.runs = Number(need(i, a)); i++; continue }
    if (a == '--warmup') { opts.warmup = Number(need(i, a)); i++; continue }
    if (a == '--components-runs') { opts.componentsRuns = Number(need(i, a)); i++; continue }
    if (a == '--json') { opts.json = need(i, a); i++; continue }
    if (a == '--raw-dir') { opts.rawDir = need(i, a); i++; continue }
    if (a == '--root') { opts.root = need(i, a); i++; continue }
    if (a == '--source-commit') { opts.sourceCommit = need(i, a); i++; continue }
    if (a == '--launcher') { opts.launcher = need(i, a); i++; continue }
    if (a == '--launcher-label') { opts.launcherLabel = need(i, a); i++; continue }
    if (a == '--keep-temp') { opts.keepTemp = 1; continue }
    if (a == '--skip-components') { opts.skipComponents = 1; continue }
    if (a == '--verbose') { opts.verbose = 1; continue }
    if (a == '--help' || a == '-h') { opts.help = 1; continue }
    throw new Error('unknown option: ' + a)
  }
  if (!Number.isInteger(opts.runs) || opts.runs <= 0)
    throw new Error('--runs must be a positive integer')
  if (!Number.isInteger(opts.warmup) || opts.warmup < 0)
    throw new Error('--warmup must be >= 0')
  if (!Number.isInteger(opts.componentsRuns) || opts.componentsRuns <= 0)
    throw new Error('--components-runs must be a positive integer')
  if (opts.sourceCommit != null && /^[0-9a-f]{40}$/.test(opts.sourceCommit) == false)
    throw new Error('--source-commit must be a full 40-hex commit hash')
  return opts
}

function round
(value, digits = 2) {
  const scale = 10 ** digits
  return Math.round(value * scale) / scale
}

function stats
(values) {
  const nums = values.filter(v => typeof v == 'number' && Number.isFinite(v)).sort((a, b) => a - b)

  if (nums.length == 0)
    return null
  const mid = Math.floor(nums.length / 2)
  const median = nums.length % 2 == 0 ? (nums[ mid - 1 ] + nums[ mid ]) / 2 : nums[ mid]
  return { min: round(nums[ 0 ]), median: round(median), max: round(nums[ nums.length - 1 ]), n: nums.length }
}

function sha256
(data) {
  return Crypto.createHash('sha256').update(data).digest('hex')
}

function git
(repo, args) {
  return spawnSync('git', [ '-C', repo, ...args ], { encoding: 'utf8' })
}

function machineMeta
() {
  let cpuModel = null

  try {
    const m = Fs.readFileSync('/proc/cpuinfo', 'utf8').match(/^model name\s*:\s*(.+)$/m)

    if (m)
      cpuModel = m[ 1 ].trim()
  }
  catch {
  }
  return {
    timestamp: new Date().toISOString(),
    hostname: Os.hostname(),
    platform: Os.platform(),
    release: Os.release(),
    arch: Os.arch(),
    cpus: Os.cpus().length,
    cpuModel,
    memTotalBytes: Os.totalmem(),
    node: Process.version,
    loadavgStart: Os.loadavg().map(v => round(v)),
  }
}

function verifySourceTree
(repo, root, commit) {
  const full = /^[0-9a-f]{40}$/.test(commit)
  const exists = git(repo, [ 'cat-file', '-e', commit + '^{commit}' ])
  const mainReach = git(repo, [ 'merge-base', '--is-ancestor', commit, 'main' ])
  const treeDiff = git(repo, [ '--work-tree=' + root, 'diff', '--quiet', commit, '--', '.' ])

  if (!full || exists.status != 0 || mainReach.status != 0 || treeDiff.status != 0) {
    throw new Error('source tree provenance verification failed (exists=' + exists.status +
      ' main=' + mainReach.status + ' diff=' + treeDiff.status + ')')
  }
}

function sourceProvenance
(opts, rootDir) {
  if (opts.sourceCommit != null) {
    verifySourceTree(harnessRoot, rootDir, opts.sourceCommit)
    const hh = git(harnessRoot, [ 'rev-parse', 'HEAD' ])
    const hs = git(harnessRoot, [ 'status', '--porcelain' ])
    return {
      gitHead: opts.sourceCommit,
      gitStatus: 'clean',
      sourceTree: 'git-archive-verified',
      harnessHead: hh.status == 0 ? hh.stdout.trim() : null,
      harnessStatus: hs.status == 0 ? ((hs.stdout || '').trim().length ? 'dirty' : 'clean') : null,
    }
  }
  const head = git(rootDir, [ 'rev-parse', 'HEAD' ])
  const status = git(rootDir, [ 'status', '--porcelain' ])

  return {
    gitHead: head.status == 0 ? head.stdout.trim() : null,
    gitStatus: status.status == 0 ? ((status.stdout || '').trim().length ? 'dirty' : 'clean') : null,
  }
}

function makeFixtureTree
(base, counts) {
  const dirs = []
  const files = []

  const mk = rel => {
    const p = Path.join(base, rel)

    Fs.mkdirSync(p, { recursive: true, mode: 0o700 })
    dirs.push(p)
    return p
  }
  const mkFile = rel => {
    const p = Path.join(base, rel)

    Fs.mkdirSync(Path.dirname(p), { recursive: true, mode: 0o700 })
    Fs.writeFileSync(p, 'fixture\n')
    files.push(p)
    return p
  }
  for (let i = 0; i < counts.dirs; i++)
    mk('p/d' + i)
  for (let i = 0; i < counts.files; i++)
    mkFile('p/f' + i + '.txt')
  mk('p/root')
  return { dirs, files, root: Path.join(base, 'p/root') }
}

function keyFor
(i) {
  // Unique valid key sequence: C-c <letter> <letter> (676 combinations).
  const letters = 'abcdefghijklmnopqrstuvwxyz'

  return 'C-c ' + letters[ Math.floor(i / 26) % 26 ] + ' ' + letters[ i % 26 ]
}

const builtinNames = [
  'compile', 'code', 'query replace', 'search files', 'search files recursively',
  'goto line', 'add tab', 'top of pane', 'bottom of pane', 'new line and indent',
  'complete', 'about', 'describe command', 'open file', 'save', 'save as',
  'close buffer', 'safe quit', 'dir refresh', 'dir parent', 'pane split',
  'pane close', 'pane max', 'theme dark', 'theme light', 'attention next',
]

function ownerShapeData
(base) {
  // Actual owner-shape counts corrected in todo 086: 22 literal go, 9 literal
  // bind, 10 literal keyed place, no options/commands/roots/loops/imports.
  const tree = makeFixtureTree(base, { dirs: 32, files: 16 })
  const all = tree.dirs.concat(tree.files)
  const pathAt = i => all[ i % all.length ]
  const withSlash = p => tree.dirs.includes(p) ? p + '/' : p
  const go = []

  for (let i = 0; i < 22; i++)
    go.push({ key: keyFor(i), name: 'go fixture ' + i, path: withSlash(pathAt(i)) })
  const bindings = []

  for (let i = 0; i < 9; i++)
    bindings.push({ key: keyFor(30 + i), command: builtinNames[ i ] })
  const places = []

  for (let i = 0; i < 10; i++) {
    const p = pathAt(i + 3)

    places.push({ name: 'place' + i, path: withSlash(p), key: keyFor(50 + i) })
  }
  return { go, bindings, places, counts: { go: 22, bind: 9, place: 10, keyed_place: 10,
                                           options: 0, commands: 0, roots: 0 } }
}

function largeData
(base) {
  const counts = { dirs: 80, files: 80, go: 240, bind: 260, place: 110,
                   keyed_place: 109, options: 40, commands: 20, roots: 8 }
  const tree = makeFixtureTree(base, counts)
  const all = tree.dirs.concat(tree.files)
  const pathAt = i => all[ i % all.length ]
  const withSlash = p => tree.dirs.includes(p) ? p + '/' : p
  const known = [
    [ 'core.fontSize', 17 ],
    [ 'core.theme.mode', 'dark' ],
    [ 'ruler.col', 80 ],
    [ 'minimap.enabled', false ],
  ]
  const options = {}

  for (let i = 0; i < counts.options; i++) {
    if (i < known.length)
      options[ known[ i ][ 0 ] ] = known[ i ][ 1 ]
    else
      options[ 'perf.fixture.opt' + i ] = { index: i, enabled: i % 2 == 0 }
  }
  const go = []

  for (let i = 0; i < counts.go; i++)
    go.push({ key: keyFor(i), name: 'go fixture ' + i, path: withSlash(pathAt(i)) })
  const bindings = []

  for (let i = 0; i < counts.bind; i++) {
    const name = i < builtinNames.length ? builtinNames[ i ] : 'fixture command ' + i

    bindings.push({ key: keyFor(counts.go + i), command: name })
  }
  const places = []

  for (let i = 0; i < counts.place; i++) {
    const entry = { name: 'place' + i, path: withSlash(pathAt(i + 3)) }

    if (i < counts.keyed_place)
      entry.key = keyFor(counts.go + counts.bind + i)
    places.push(entry)
  }
  const commands = []

  for (let i = 0; i < counts.commands; i++)
    commands.push({ name: 'fixture open ' + i, path: withSlash(pathAt(i + 1)) })
  const roots = []

  for (let i = 0; i < counts.roots; i++)
    roots.push(tree.dirs[ i % tree.dirs.length ] + '/')
  const dataCounts = {
    go: counts.go, bind: counts.bind, place: counts.place,
    keyed_place: counts.keyed_place, options: counts.options,
    commands: counts.commands, roots: counts.roots,
    fixture_dirs: counts.dirs, fixture_files: counts.files,
  }
  return { options, go, bindings, places, commands, roots, counts: dataCounts }
}

function writeFixtureFile
(base, basename, content) {
  const file = Path.join(base, basename)
  const data = Buffer.from(content, 'utf8')

  Fs.writeFileSync(file, data, { mode: 0o600 })
  Fs.chmodSync(file, 0o600)
  return { file, basename, bytes: data.length, sha256: sha256(data) }
}

function buildOwnerFixtures
(tempRoot) {
  const ownerBase = Path.join(tempRoot, 'fixtures-owner')

  Fs.mkdirSync(ownerBase, { recursive: true, mode: 0o700 })
  const data = ownerShapeData(Path.join(ownerBase, 'tree'))
  const q = s => JSON.stringify(s)
  const lines = [
    '// Generated owner-shape startup benchmark fixture (synthetic temp paths).',
    'export function init(api) {',
    '  const { go, bind, place } = api',
  ]

  for (const e of data.go)
    lines.push('  go(' + q(e.key) + ', ' + q(e.name) + ', ' + q(e.path) + ')')
  for (const e of data.bindings)
    lines.push('  bind(' + q(e.key) + ', ' + q(e.command) + ')')
  for (const e of data.places)
    lines.push('  place(' + q(e.name) + ', ' + q(e.path) + ', ' + q(e.key) + ')')
  lines.push('}')
  const legacy = writeFixtureFile(ownerBase, 'owner-legacy.mjs', lines.join('\n') + '\n')
  const declJson = JSON.stringify({
    schema: 'trich-init-input/v1',
    go: data.go,
    bindings: data.bindings,
    places: data.places,
  }, null, 2) + '\n'
  const declarative = writeFixtureFile(ownerBase, 'owner-declarative.json', declJson)

  legacy.kind = 'init.mjs'
  declarative.kind = 'init.json'
  legacy.counts = data.counts
  declarative.counts = data.counts
  return { legacy, declarative }
}

function buildLargeFixture
(tempRoot) {
  const base = Path.join(tempRoot, 'fixtures-large')

  Fs.mkdirSync(base, { recursive: true, mode: 0o700 })
  const data = largeData(Path.join(base, 'tree'))
  const declJson = JSON.stringify({
    schema: 'trich-init-input/v1',
    options: data.options,
    go: data.go,
    bindings: data.bindings,
    places: data.places,
    commands: data.commands,
    roots: data.roots,
  }, null, 2) + '\n'
  const declarative = writeFixtureFile(base, 'large-declarative.json', declJson)

  declarative.kind = 'init.json'
  declarative.counts = data.counts
  return declarative
}

function fixtureMeta
(f)
{
  return { variant: f.variant, kind: f.kind, basename: f.basename,
           bytes: f.bytes, sha256: f.sha256, counts: f.counts }
}

function benchEnv
(opts, rootDir) {
  const env = { ...Process.env }

  if (Path.resolve(rootDir) != Path.resolve(harnessRoot))
    env.TRICH_BENCH_ROOT = rootDir
  if (opts.sourceCommit != null)
    env.TRICH_BENCH_SOURCE_COMMIT = opts.sourceCommit
  return env
}

function pickLauncherSection
(section) {
  return {
    status: section.status,
    summary: section.summary,
    hostReady: section.hostReady,
    stageSummary: section.stageSummary,
    warnings: section.warnings,
    profileConfigSummary: section.profileConfigSummary,
    profileStoreSummary: section.profileStoreSummary,
    config: section.config,
    hostLoad: section.hostLoad,
  }
}

function runVariant
(variant, fixture, opts, rootDir, tempRoot) {
  const rawDir = opts.rawDir

  if (rawDir)
    Fs.mkdirSync(rawDir, { recursive: true })
  const rawFile = rawDir ? Path.join(rawDir, 'launcher-' + variant + '.json')
    : Path.join(tempRoot, 'launcher-' + variant + '.json')
  const label = opts.launcherLabel || 'current'
  const args = [ benchMjs, 'launcher', '--runs', String(opts.runs), '--warmup', String(opts.warmup),
                 '--launcher-label', label, '--json', rawFile ]

  if (opts.launcher)
    args.push('--launcher', opts.launcher)
  if (fixture)
    args.push('--profile-init', fixture.file, '--profile-init-label', variant)
  if (opts.verbose)
    console.error('init-config-startup: launcher variant ' + variant + ' ...')
  const r = spawnSync(Process.execPath, args, {
    cwd: rootDir,
    encoding: 'utf8',
    env: benchEnv(opts, rootDir),
    timeout: 600000,
    maxBuffer: 64 * 1024 * 1024,
  })
  if (r.status != 0)
    throw new Error('launcher bench failed for ' + variant + ': ' +
      ((r.stderr || '') + (r.stdout || '')).trim().slice(-4000))
  const raw = JSON.parse(Fs.readFileSync(rawFile, 'utf8'))

  return {
    status: raw.status,
    meta: {
      launcherVariant: raw.meta && raw.meta.launcherVariant,
      profileInitVariant: raw.meta && raw.meta.profileInitVariant,
      gitHead: raw.meta && raw.meta.gitHead,
      gitStatus: raw.meta && raw.meta.gitStatus,
    },
    config: raw.config,
    sections: {
      launcher_cold: pickLauncherSection(raw.sections.launcher_cold),
      launcher_warm: pickLauncherSection(raw.sections.launcher_warm),
      launcher_restore: pickLauncherSection(raw.sections.launcher_restore),
      direct_host: {
        status: raw.sections.direct_host.status,
        summary: raw.sections.direct_host.summary,
      },
    },
  }
}

function stageDelta
(record, name) {
  if (!record || !record.stages || !record.stages[ name ])
    return null
  return record.stages[ name ].delta
}

function persistenceSample
(variant, fixture, opts, rootDir, tempRoot, sample) {
  const rawFile = Path.join(tempRoot, 'persist-' + variant + '-' + sample + '.json')
  const label = opts.launcherLabel || 'current'
  const args = [ benchMjs, 'startup', '--target', 'launcher-cold',
                 '--runs', '2', '--warmup', '0', '--hold-host',
                 '--launcher-label', label, '--json', rawFile ]

  if (opts.launcher)
    args.push('--launcher', opts.launcher)
  if (fixture)
    args.push('--profile-init', fixture.file, '--profile-init-label', variant)
  const r = spawnSync(Process.execPath, args, {
    cwd: rootDir,
    encoding: 'utf8',
    env: benchEnv(opts, rootDir),
    timeout: 300000,
    maxBuffer: 64 * 1024 * 1024,
  })
  if (r.status != 0)
    throw new Error('persistence bench failed for ' + variant + ': ' +
      ((r.stderr || '') + (r.stdout || '')).trim().slice(-3000))
  const raw = JSON.parse(Fs.readFileSync(rawFile, 'utf8'))

  if (!Array.isArray(raw.runs) || raw.runs.length != 2 || raw.runs.some(x => x.ok != 1))
    throw new Error('persistence bench for ' + variant + ' did not produce 2 ok runs')
  return {
    sample,
    first: raw.runs[ 0 ],
    second: raw.runs[ 1 ],
    warnings: raw.warnings || null,
  }
}

function summarizePersistence
(rows) {
  const field = (fn) => stats(rows.map(fn))
  const firstWarn = [ ...new Set(rows.flatMap(r => r.first.warningCodes || [])) ].sort()
  const secondWarn = [ ...new Set(rows.flatMap(r => r.second.warningCodes || [])) ].sort()
  const firstCfg = rows[ 0 ].first.profileConfig || { present: 0 }
  const secondCfg = rows[ 0 ].second.profileConfig || { present: 0 }

  return {
    samples: rows.length,
    cli_ready_first_ms: field(r => stageDelta(r.first, 'cli_ready')),
    cli_ready_second_ms: field(r => stageDelta(r.second, 'cli_ready')),
    profile_state_first_ms: field(r => stageDelta(r.first, 'profile_state')),
    profile_state_second_ms: field(r => stageDelta(r.second, 'profile_state')),
    profile_state_delta_ms: field(r => stageDelta(r.first, 'profile_state') - stageDelta(r.second, 'profile_state')),
    profile_config_first_ms: field(r => stageDelta(r.first, 'profile_config')),
    profile_config_second_ms: field(r => stageDelta(r.second, 'profile_config')),
    profile_config_delta_ms: field(r => stageDelta(r.first, 'profile_config') - stageDelta(r.second, 'profile_config')),
    profile_config_write_first_ms: field(r => stageDelta(r.first, 'profile_config_write')),
    profile_config_write_second_ms: field(r => stageDelta(r.second, 'profile_config_write')),
    profile_store_changed_first: rows.map(r => r.first.profileStoreChanged ? 1 : 0),
    profile_store_changed_second: rows.map(r => r.second.profileStoreChanged ? 1 : 0),
    zero_write_second_all: rows.every(r => r.second.profileStoreChanged == false),
    profile_store_bytes_first: field(r => r.first.profileStoreBytes),
    profile_store_bytes_second: field(r => r.second.profileStoreBytes),
    profile_config_bytes_first: field(r => r.first.profileConfig && r.first.profileConfig.bytes),
    profile_config_bytes_second: field(r => r.second.profileConfig && r.second.profileConfig.bytes),
    profile_config_present_first: rows.map(r => r.first.profileConfig && r.first.profileConfig.present ? 1 : 0),
    profile_config_present_second: rows.map(r => r.second.profileConfig && r.second.profileConfig.present ? 1 : 0),
    profile_config_counts: firstCfg.present ? {
      options: firstCfg.options || 0,
      option_meta: firstCfg.option_meta || 0,
      commands: firstCfg.commands || 0,
      bindings: firstCfg.bindings || 0,
      places: firstCfg.places || 0,
      roots: firstCfg.roots || 0,
    } : null,
    profile_config_schema: firstCfg.schema || null,
    profile_config_profile: firstCfg.profile || null,
    profile_config_init_file_basename: firstCfg.init_file_basename || null,
    profile_config_warnings: [ ...new Set([
      ...rows.flatMap(r => (r.first.profileConfig && r.first.profileConfig.warnings) || []),
      ...rows.flatMap(r => (r.second.profileConfig && r.second.profileConfig.warnings) || []),
    ]) ].sort(),
    warning_codes_first: firstWarn,
    warning_codes_second: secondWarn,
    host_ready_first_ms: stats(rows.map(r => r.first.hostReadyMs)),
    host_ready_second_ms: stats(rows.map(r => r.second.hostReadyMs)),
    second_config_same_as_first: rows.every(r =>
      r.first.profileConfig && r.second.profileConfig &&
      r.first.profileConfig.sha256 == r.second.profileConfig.sha256),
  }
}

function measureLauncherStartup
(opts, rootDir, tempRoot) {
  const launcher = opts.launcher || Path.join(rootDir, 'bin', 'trich')
  const baseEnv = {
    ...Process.env,
    HOME: Path.join(tempRoot, 'component-home'),
    XDG_CONFIG_HOME: Path.join(tempRoot, 'component-xdg'),
  }

  Fs.mkdirSync(baseEnv.HOME, { recursive: true, mode: 0o700 })
  Fs.mkdirSync(baseEnv.XDG_CONFIG_HOME, { recursive: true, mode: 0o700 })
  delete baseEnv.TRICH_NATIVE_PROFILE_DIR
  const times = []

  for (let i = 0; i < opts.componentsRuns; i++) {
    const t0 = Process.hrtime.bigint()
    const r = spawnSync(launcher, [ '--help' ], {
      cwd: rootDir,
      env: baseEnv,
      stdio: 'ignore',
      timeout: 10000,
    })

    if (r.status != 0 && r.status != 2)
      throw new Error('launcher --help timed out or failed for startup component')
    times.push(Number(Process.hrtime.bigint() - t0) / 1e6)
  }
  const binary = Path.join(rootDir, 'logic-go', '.build', 'trich')
  const directTimes = []

  if (Fs.existsSync(binary)) {
    for (let i = 0; i < opts.componentsRuns; i++) {
      const t0 = Process.hrtime.bigint()
      const r = spawnSync(binary, [ '--version' ], {
        cwd: rootDir,
        env: baseEnv,
        stdio: 'ignore',
        timeout: 5000,
      })

      if (r.status != 0)
        throw new Error('direct Go launcher --version failed for startup component')
      directTimes.push(Number(Process.hrtime.bigint() - t0) / 1e6)
    }
  }
  return {
    launcher_help_ms: stats(times),
    launcher_binary_version_ms: directTimes.length ? stats(directTimes) : null,
    launcher_binary_present: directTimes.length ? 1 : 0,
  }
}

function effectiveSummary
(cfg) {
  const fields = [ 'options', 'commands', 'bindings', 'places', 'roots', 'warnings' ]
  const out = {}

  for (const f of fields)
    out[ f ] = cfg[ f ]
  return out
}

async function parityCheck
(fixtures, tempRoot, rootDir) {
  const initModPath = Path.join(rootDir, 'bin', 'trich-init.mjs')
  const initMod = await import(Url.pathToFileURL(initModPath).href + '?v=' + Date.now())
  const stable = initMod.stableStringify
  const makeDir = name => {
    const d = Path.join(tempRoot, 'parity-' + name)

    Fs.mkdirSync(d, { recursive: true, mode: 0o700 })
    Fs.chmodSync(d, 0o700)
    return d
  }
  const install = (dir, fixture) => {
    const dst = Path.join(dir, fixture.kind)
    const data = Fs.readFileSync(fixture.file)

    Fs.writeFileSync(dst, data, { mode: 0o600 })
    Fs.chmodSync(dst, 0o600)
  }
  const legacyDir = makeDir('legacy')
  const declDir = makeDir('declarative')

  install(legacyDir, fixtures.legacy)
  install(declDir, fixtures.declarative)
  const home = Path.join(tempRoot, 'parity-home')

  Fs.mkdirSync(home, { recursive: true, mode: 0o700 })
  const legacy = await initMod.loadInitConfig({ profile: 'Main', profileDir: legacyDir, home })
  const decl = await initMod.loadInitConfig({ profile: 'Main', profileDir: declDir, home })
  const legacyEff = effectiveSummary(legacy)
  const declEff = effectiveSummary(decl)
  const fieldsEqual = {}
  let allFields = true

  for (const f of Object.keys(legacyEff)) {
    const eq = stable(legacyEff[ f ]) == stable(declEff[ f ])

    fieldsEqual[ f ] = eq
    if (!eq)
      allFields = false
  }

  // Exercise the legacy -> declarative conversion CLI as well and verify the
  // converted file evaluates to the same effective config.
  const cli = Path.join(rootDir, 'bin', 'trich-init.mjs')
  const convDir = makeDir('converted')
  const convOut = Path.join(convDir, 'init.json')
  const conv = spawnSync(Process.execPath,
    [ cli, '--init', fixtures.legacy.file, '--to-declarative', convOut ],
    { cwd: rootDir, encoding: 'utf8', timeout: 30000 })
  let converterOk = conv.status == 0 && Fs.existsSync(convOut)
  let converterEqual = false
  let convertedWarnings = []

  if (converterOk) {
    try {
      const converted = await initMod.loadInitConfig({ profile: 'Main', profileDir: convDir, home })
      const convEff = effectiveSummary(converted)

      converterEqual = stable(legacyEff) == stable(convEff)
      convertedWarnings = (converted.warnings || []).map(w => w.code).sort()
    }
    catch {
      converterOk = false
    }
  }
  const count = list => Array.isArray(list) ? list.length : 0
  return {
    effective_equal: allFields,
    fields_equal: fieldsEqual,
    converter_ok: converterOk ? 1 : 0,
    converter_equal: converterEqual ? 1 : 0,
    converted_warnings: convertedWarnings,
    legacy_counts: {
      options: count(legacy.options),
      commands: count(legacy.commands),
      bindings: count(legacy.bindings),
      places: count(legacy.places),
      roots: count(legacy.roots),
      warnings: (legacy.warnings || []).map(w => w.code).sort(),
    },
    declarative_counts: {
      options: count(decl.options),
      commands: count(decl.commands),
      bindings: count(decl.bindings),
      places: count(decl.places),
      roots: count(decl.roots),
      warnings: (decl.warnings || []).map(w => w.code).sort(),
    },
  }
}

function runComponents
(fixturesByVariant, opts, rootDir, tempRoot) {
  const launcherStartup = measureLauncherStartup(opts, rootDir, tempRoot)
  const persistence = {}

  for (const variant of variants) {
    const fixture = variant == 'absent' ? null : fixturesByVariant[ variant ]
    const rows = []

    for (let i = 0; i < opts.componentsRuns; i++) {
      if (opts.verbose)
        console.error('init-config-startup: persistence component ' + variant + ' ' + (i + 1) + '/' + opts.componentsRuns)
      rows.push(persistenceSample(variant, fixture, opts, rootDir, tempRoot, i))
    }
    persistence[ variant ] = summarizePersistence(rows)
  }
  return { runs: opts.componentsRuns, launcher_startup: launcherStartup, persistence }
}

function sanitizeCommand
(opts, rootDir) {
  const parts = [ 'node', 'bench/init-config-startup.mjs',
                  '--runs', String(opts.runs), '--warmup', String(opts.warmup),
                  '--components-runs', String(opts.componentsRuns) ]
  if (opts.skipComponents)
    parts.push('--skip-components')
  if (Path.resolve(rootDir) != Path.resolve(harnessRoot))
    parts.push('--root', '<source-root>')
  if (opts.sourceCommit != null)
    parts.push('--source-commit', opts.sourceCommit)
  if (opts.launcher)
    parts.push('--launcher', Path.basename(opts.launcher))
  if (opts.launcherLabel)
    parts.push('--launcher-label', opts.launcherLabel)
  return parts.join(' ')
}

function printSummary
(output) {
  const ms = s => s == null ? '-' : (round(s.median, 1) + '/' + round(s.max, 1))

  console.log('== end-to-end launcher (median/max ms): cold / warm / restore ==')
  for (const variant of variants) {
    const v = output.variants[ variant ]

    if (!v || v.status != 'ok') {
      console.log(variant + ': ' + (v && v.status))
      continue
    }
    const row = scenario => {
      const s = v.sections[ scenario ]

      return s.summary == null ? '-' : ms(s.summary.markerMs)
    }
    const stage = scenario => {
      const ss = v.sections[ scenario ].stageSummary || {}
      const pick = name => ss[ name ] ? round(ss[ name ].delta.median, 2) : '-'

      return 'cli=' + pick('cli_ready') + ' pstate=' + pick('profile_state') +
        ' pcfg=' + pick('profile_config') + ' pwrite=' + pick('profile_config_write')
    }
    const warn = v.sections.launcher_cold.warnings

    console.log(variant + ': cold=' + row('launcher_cold') + ' warm=' + row('launcher_warm') +
      ' restore=' + row('launcher_restore') + ' warnings=' + JSON.stringify(warn && warn.codes))
    console.log('  cold    ' + stage('launcher_cold'))
    console.log('  warm    ' + stage('launcher_warm'))
    console.log('  restore ' + stage('launcher_restore'))
  }
  if (output.components) {
    const c = output.components

    console.log('== launcher startup component (median ms) ==')
    console.log('launcher --help=' + (c.launcher_startup.launcher_help_ms
      ? round(c.launcher_startup.launcher_help_ms.median, 2) : '-') +
      ' binary --version=' + (c.launcher_startup.launcher_binary_version_ms
        ? round(c.launcher_startup.launcher_binary_version_ms.median, 2) : '-'))
    console.log('== isolated first vs second cold launch persistence (median ms) ==')
    for (const variant of variants) {
      const p = c.persistence[ variant ]

      console.log(variant + ': pcfg1=' + (p.profile_config_first_ms && round(p.profile_config_first_ms.median, 2)) +
        ' pcfg2=' + (p.profile_config_second_ms && round(p.profile_config_second_ms.median, 2)) +
        ' delta=' + (p.profile_config_delta_ms && round(p.profile_config_delta_ms.median, 2)) +
        ' store_changed=' + JSON.stringify(p.profile_store_changed_first) + '/' +
        JSON.stringify(p.profile_store_changed_second) +
        ' bytes=' + (p.profile_config_bytes_first && p.profile_config_bytes_first.median) +
        ' warnings=' + JSON.stringify(p.profile_config_warnings))
    }
    console.log('parity=' + JSON.stringify(output.parity && {
      effective_equal: output.parity.effective_equal,
      converter_ok: output.parity.converter_ok,
      converter_equal: output.parity.converter_equal,
    }))
  }
}

async function main
() {
  const opts = parseArgs(Process.argv.slice(2))

  if (opts.help) {
    console.log(usage())
    return
  }
  const rootDir = opts.root ? Path.resolve(opts.root) : harnessRoot
  const metaStart = machineMeta()
  const provenance = sourceProvenance(opts, rootDir)
  const tempRoot = Fs.mkdtempSync(Path.join(Os.tmpdir(), 'trich-init-config-startup-'))
  let output
  try {
    const owner = buildOwnerFixtures(tempRoot)
    const large = buildLargeFixture(tempRoot)
    owner.legacy.variant = 'owner-legacy'
    owner.declarative.variant = 'owner-declarative'
    large.variant = 'large-declarative'
    const fixturesByVariant = {
      'owner-legacy': owner.legacy,
      'owner-declarative': owner.declarative,
      'large-declarative': large,
    }
    const built = {}

    for (const variant of variants) {
      const fixture = variant == 'absent' ? null : fixturesByVariant[ variant ]

      built[ variant ] = runVariant(variant, fixture, opts, rootDir, tempRoot)
    }
    let components = null
    let parity = null

    if (!opts.skipComponents) {
      components = runComponents(fixturesByVariant, opts, rootDir, tempRoot)
      parity = await parityCheck(owner, tempRoot, rootDir)
    }
    const metaEnd = Os.loadavg().map(v => round(v))

    output = {
      schema: 'trich-init-config-startup/v2',
      meta: {
        ...metaStart,
        loadavgEnd: metaEnd,
        ...provenance,
        launcherVariant: opts.launcherLabel || 'current',
        launcherPath: opts.launcher
          ? Path.basename(opts.launcher)
          : 'bin/trich',
        command: sanitizeCommand(opts, rootDir),
        fixture_note: 'owner-shape legacy .mjs has actual owner counts (22 go/9 bind/10 keyed place, no options/commands/roots/loops/imports; synthetic temp paths); equivalent declarative init.json yields identical effective config; large 10x adds 240 go/260 bind/110 place/20 commands/40 options/8 roots',
        environment_note: 'headless Weston; isolated temp runtime/work/profile dirs; prebuilt host/service binaries; no personal profile or init files read',
      },
      fixtures: {
        'owner-legacy': fixtureMeta(owner.legacy),
        'owner-declarative': fixtureMeta(owner.declarative),
        'large-declarative': fixtureMeta(large),
      },
      parity,
      variants: built,
      components: components == null ? null : {
        runs: components.runs,
        env_note: 'isolated temp HOME/XDG/profile/runtime dirs; launcher --help measured over fresh wrapper+binary spawns; persistence measured with bench.mjs startup launcher-cold --runs 2 --warmup 0 on fresh profiles (run 1 first launch, run 2 steady state)',
        launcher_startup: components.launcher_startup,
        persistence: components.persistence,
      },
    }
    if (opts.json) {
      Fs.mkdirSync(Path.dirname(Path.resolve(opts.json)), { recursive: true })
      Fs.writeFileSync(opts.json, JSON.stringify(output, null, 2) + '\n')
    }
    printSummary(output)
    if (opts.keepTemp)
      console.error('kept temp fixtures: <temp-root> (debug only)')
  }
  finally {
    if (!opts.keepTemp)
      Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('init-config-startup: ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
