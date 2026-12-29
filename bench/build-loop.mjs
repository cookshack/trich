#!/usr/bin/env node

// Reproducible rebuild-loop gate (D12 / todo 009).
//
// Runs in a temp snapshot of trich (never touches worktree mtimes) using
// the same default commands the launcher runs:
//   host:    make -C host-wayland   (after changing one host module source)
//   service: make -C logic-go build (with warm GOCACHE after changing a
//                                   non-test Go source; default anchor is the
//                                   package-isolated HTTP/SSE adapter)
//   no-op:   make -C host-wayland   (must not run a compiler/linker)
// Warmup 1, then median of 3 measured runs. Clean host and clean syntax builds
// are reported separately and not gated (D22).
//
// Default gates: host module incremental <= 2000 ms wall and <= 4000 ms CPU;
// Go service incremental <= 2000 ms wall and <= 4000 ms CPU (override with
// env/flag for slow shared hosts; see --help). Exits nonzero on violation.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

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

const toolUrl = Url.fileURLToPath(import.meta.url)
const benchDir = Path.dirname(toolUrl)
const repoRootDir = Path.dirname(benchDir)
const repoDir = repoRootDir
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const schema = 'trich-build-loop/v1'
const defaultGoSource = 'internal/opencodehttp/opencode_http.go'

let tempRoot = ''
let keepTempGlobal = 0

function cleanup
() {
  if (tempRoot && Fs.existsSync(tempRoot) && keepTempGlobal == 0) {
    try {
      Fs.rmSync(tempRoot, { recursive: true, force: true })
    }
    catch {
    }
  }
}

Process.on('exit', cleanup)

function usage
() {
  return `usage: build-loop.mjs [options]

Options:
  --json PATH              write JSON metadata + measurements
  --module NAME            representative host module (default host_input.c)
  --runs N                 measured iterations after 1 warmup (default 3)
  --max-wall-ms N          host incremental wall gate (default 2000; env TRICH_BUILD_LOOP_MAX_WALL_MS)
  --max-cpu-ms N           host incremental CPU gate (default 4000; env TRICH_BUILD_LOOP_MAX_CPU_MS)
  --go-max-wall-ms N       Go incremental wall gate (default 2000; env TRICH_BUILD_LOOP_GO_MAX_WALL_MS)
  --go-max-cpu-ms N        Go incremental CPU gate (default 4000; env TRICH_BUILD_LOOP_GO_MAX_CPU_MS)
  --go-source NAME         gated non-test Go source (D12 anchor) to change
                           relative to logic-go (default
                           internal/opencodehttp/opencode_http.go, the
                           package-isolated HTTP/SSE adapter)
  --go-root-source NAME    root service source measured informationally on
                           every run alongside the anchor (default views.go;
                           root-package splitting is deferred, see todo 057)
  --no-clean               skip the informational clean host/syntax builds
  --keep-temp              keep the temp snapshot for inspection
  --verbose                print make output on failure/measurement
  --help                   this message

The host and Go runs append a small comment to the temp copy (a real content
change, not an mtime-only touch; Go's content-addressed build cache would
otherwise hide a full package rebuild). Clean builds are reported separately
and are never part of the gate.`
}

function parsePositive
(name, raw, fallback) {
  const value = raw == null ? fallback : Number(raw)

  if (Number.isFinite(value) == false || value <= 0)
    throw new Error(name + ' must be a positive number')
  return value
}

function parseArgs
(argv) {
  const env = Process.env
  const opts = {
    json: null,
    module: 'host_input.c',
    runs: 3,
    maxWallMs: parsePositive('TRICH_BUILD_LOOP_MAX_WALL_MS', env.TRICH_BUILD_LOOP_MAX_WALL_MS, 2000),
    maxCpuMs: parsePositive('TRICH_BUILD_LOOP_MAX_CPU_MS', env.TRICH_BUILD_LOOP_MAX_CPU_MS, 4000),
    goMaxWallMs: parsePositive('TRICH_BUILD_LOOP_GO_MAX_WALL_MS', env.TRICH_BUILD_LOOP_GO_MAX_WALL_MS, 2000),
    goMaxCpuMs: parsePositive('TRICH_BUILD_LOOP_GO_MAX_CPU_MS', env.TRICH_BUILD_LOOP_GO_MAX_CPU_MS, 4000),
    goSource: defaultGoSource,
    goRootSource: 'views.go',
    clean: 1,
    keepTemp: 0,
    verbose: 0
  }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    if (a == '--help' || a == '-h') {
      opts.help = 1
      continue
    }
    if (a == '--json') {
      opts.json = argv[++i]
      if (!opts.json)
        throw new Error('--json needs a path')
      continue
    }
    if (a == '--module') {
      opts.module = argv[++i]
      if (!opts.module)
        throw new Error('--module needs a name')
      continue
    }
    if (a == '--go-source') {
      opts.goSource = argv[++i]
      if (!opts.goSource)
        throw new Error('--go-source needs a name')
      continue
    }
    if (a == '--go-root-source') {
      opts.goRootSource = argv[++i]
      if (!opts.goRootSource)
        throw new Error('--go-root-source needs a name')
      continue
    }
    if (a == '--runs') {
      opts.runs = Number(argv[++i])
      if (Number.isInteger(opts.runs) == false || opts.runs < 1)
        throw new Error('--runs must be a positive integer')
      continue
    }
    if (a == '--max-wall-ms') {
      opts.maxWallMs = parsePositive('--max-wall-ms', argv[++i], null)
      continue
    }
    if (a == '--max-cpu-ms') {
      opts.maxCpuMs = parsePositive('--max-cpu-ms', argv[++i], null)
      continue
    }
    if (a == '--go-max-wall-ms') {
      opts.goMaxWallMs = parsePositive('--go-max-wall-ms', argv[++i], null)
      continue
    }
    if (a == '--go-max-cpu-ms') {
      opts.goMaxCpuMs = parsePositive('--go-max-cpu-ms', argv[++i], null)
      continue
    }
    if (a == '--no-clean') {
      opts.clean = 0
      continue
    }
    if (a == '--keep-temp') {
      opts.keepTemp = 1
      continue
    }
    if (a == '--verbose') {
      opts.verbose = 1
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  return opts
}

function round
(value, digits = 1) {
  if (typeof value != 'number' || Number.isFinite(value) == false)
    return null
  const scale = 10 ** digits

  return Math.round(value * scale) / scale
}

function cpDir
(src, dst) {
  const res = spawnSync('cp', [ '-a', src, dst ], { encoding: 'utf8' })

  if (res.status != 0)
    throw new Error('cp failed for ' + src + ': ' + (res.stderr || '').trim())
}

function statSnapshot
(dir) {
  const out = {}

  const walked = (p) => {
    let st

    try {
      st = Fs.statSync(p)
    }
    catch {
      return
    }
    if (st.isDirectory()) {
      for (const name of Fs.readdirSync(p))
        walked(Path.join(p, name))
      return
    }
    out[Path.relative(dir, p)] = { mtimeMs: st.mtimeMs, size: st.size }
  }
  walked(dir)
  return out
}

function snapshotEqual
(a, b) {
  const ka = Object.keys(a).sort()
  const kb = Object.keys(b).sort()

  if (ka.length != kb.length)
    return false
  for (let i = 0; i < ka.length; i++) {
    if (ka[i] != kb[i])
      return false
    if (a[ka[i]].mtimeMs != b[kb[i]].mtimeMs || a[ka[i]].size != b[kb[i]].size)
      return false
  }
  return true
}

function runTimed
(label, cmd, args, cwd, timeoutMs = 180000) {
  const timeFile = Path.join(tempRoot, 'time-' + label + '-' + Date.now() + '-' + Math.random().toString(16).slice(2))

  const res = spawnSync('/usr/bin/time', [
    '-f', '%e %U %S %M',
    '-o', timeFile,
    cmd,
    ...args
  ], {
    cwd,
    env: Process.env,
    encoding: 'utf8',
    maxBuffer: 32 * 1024 * 1024,
    timeout: timeoutMs
  })
  let wallMs = null
  let cpuMs = null
  let rssBytes = null

  try {
    const text = Fs.readFileSync(timeFile, 'utf8').trim().split('\n').pop()
    const parts = text.trim().split(/\s+/).map(Number)

    if (parts.length >= 4 && parts.every(Number.isFinite)) {
      wallMs = parts[0] * 1000
      cpuMs = (parts[1] + parts[2]) * 1000
      rssBytes = parts[3] * 1024
    }
  }
  catch {
  }
  try {
    Fs.unlinkSync(timeFile)
  }
  catch {
  }
  return {
    ok: res.status == 0 && res.error == null,
    status: res.status,
    signal: res.signal,
    error: res.error ? String(res.error.message || res.error) : null,
    wall_ms: round(wallMs),
    cpu_ms: round(cpuMs),
    rss_bytes: rssBytes,
    stdout: res.stdout || '',
    stderr: res.stderr || ''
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

function sanitizeOutput
(text) {
  if (!text)
    return ''
  let out = text.split(tempRoot).join('<tmp>').split(repoDir).join('<repo>')

  // Preserve the `go` executable name while removing absolute toolchain paths.
  out = out.replace(/(^|[^-A-Za-z0-9._/])(-I)?(?:\/[^\s"']+)+\/go(?=\s|$)/g, '$1$2go')
  out = out.replace(/(^|[^-A-Za-z0-9._/])(-I)?\/(home|root|tmp|usr|opt|var|etc|nix|private|mnt|worktrees)(\/[^\s"':)]*)?/g,
    (m, prefix, flag, dir, rest) => prefix + (flag || '') + '<' + dir + '>' + (rest || ''))
  return out.trim()
}

function captureFirstCompile
(stdout) {
  for (const line of stdout.split('\n')) {
    const t = line.trim()

    if (/^(cc|gcc|clang)\b/.test(t) && / -c /.test(t))
      return sanitizeOutput(t)
  }
  return null
}

function captureCommand
(stdout, pattern) {
  for (const line of stdout.split('\n')) {
    const t = line.trim()

    if (pattern.test(t))
      return sanitizeOutput(t)
  }
  return null
}

function fileVersion
(cmd, args) {
  const res = spawnSync(cmd, args, { encoding: 'utf8' })

  return ((res.stdout || res.stderr || '').trim().split('\n')[0] || null)
}

function gitValue
(args) {
  const res = spawnSync('git', [ '-C', repoDir, ...args ], { encoding: 'utf8' })

  return res.status == 0 ? res.stdout.trim() : null
}

function goSourceLabel
(source) {
  if (source == defaultGoSource)
    return 'package-isolated HTTP/SSE adapter (internal/opencodehttp/opencode_http.go)'
  if (source == 'views.go')
    return 'root service package (views.go)'
  return 'custom Go source (' + source + ')'
}

function readMeta
(opts) {
  const cpus = Os.cpus()
  const head = gitValue([ 'rev-parse', 'HEAD' ])

  return {
    timestamp: new Date().toISOString(),
    hostname: Os.hostname(),
    platform: Process.platform,
    release: Os.release(),
    arch: Process.arch,
    cpus: cpus.length,
    cpuModel: (cpus[0] || {}).model || null,
    memTotalBytes: Os.totalmem(),
    loadavgAtStart: Os.loadavg(),
    loadavgAtEnd: null,
    node: Process.version,
    gitHead: head,
    commit: head,
    gitStatus: gitValue([ 'status', '--porcelain' ]) ? 'dirty' : 'clean',
    compiler: fileVersion('cc', [ '--version' ]),
    go: fileVersion('go', [ 'version' ]) || fileVersion('/home/matt/tools/m2/go/bin/go', [ 'version' ]),
    flags: {
      host: 'Makefile defaults (CFLAGS ?= -O1; CORE_CFLAGS ?= -O1; CFLAGS += -std=c11 -Wall -Wextra; no overrides)',
      go: 'GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 (Makefile defaults)'
    },
    representative_module: opts.module,
    go_source: opts.goSource,
    go_anchor: goSourceLabel(opts.goSource),
    go_anchor_role: 'gated-d12-anchor',
    go_anchor_is_default: opts.goSource == defaultGoSource ? 1 : 0,
    go_root_source: opts.goRootSource,
    go_root: goSourceLabel(opts.goRootSource),
    go_root_role: 'informational-root-service-not-gated',
    go_anchor_decision: opts.goSource == defaultGoSource
      ? 'default Go anchor is the package-isolated HTTP/SSE adapter; root-service package split deferred (todo 057); anchor and root timings both reported'
      : 'explicit non-default Go anchor selected via --go-source; default remains the package-isolated HTTP/SSE adapter; root-service package split deferred (todo 057); anchor and root timings both reported',
    method: 'content-change-in-temp-snapshot',
    temp_snapshot: 1
  }
}

function checkSnapshotNoop
(hostDir, opts) {
  const bin = Path.join(hostDir, 'trich-host')
  const before = statSnapshot(hostDir)
  const r = runTimed('noop', 'make', [ '-C', hostDir ], repoDir, 120000)
  const after = statSnapshot(hostDir)
  const compiledLine = /^(?:make\[?\d*\]?: )?(cc|gcc|clang|ld|ar)\b/m.test(r.stdout)
  const mtimeSame = before[ 'trich-host' ] && after[ 'trich-host' ] &&
    before[ 'trich-host' ].mtimeMs == after[ 'trich-host' ].mtimeMs
  const treeSame = snapshotEqual(before, after)
  const ok = r.ok && !compiledLine && mtimeSame && treeSame
  const reasons = []

  if (!r.ok)
    reasons.push('make exited ' + r.status)
  if (compiledLine)
    reasons.push('compiler/linker ran on no-op make')
  if (!mtimeSame)
    reasons.push('trich-host mtime changed')
  if (!treeSame)
    reasons.push('build tree changed')
  return {
    ok: ok ? 1 : 0,
    reasons,
    wall_ms: r.wall_ms,
    cpu_ms: r.cpu_ms,
    rss_bytes: r.rss_bytes,
    output: sanitizeOutput((r.stdout + '\n' + r.stderr).trim()).slice(0, 1000),
    binary_mtime_unchanged: mtimeSame ? 1 : 0,
    tree_unchanged: treeSame ? 1 : 0
  }
}

function writeComment
(path, tag, line) {
  const content = Fs.readFileSync(path, 'utf8')
  const base = content.replace(/\n(?:\/\* build-loop probe [^\n]*\*\/|\/\/ build-loop probe [^\n]*)\n?$/, '')
  const marker = line ? '\n// build-loop probe ' + tag + '\n' : '\n/* build-loop probe ' + tag + ' */\n'

  Fs.writeFileSync(path, base + marker)
}

function measureGoSection
(logicDir, repoDir, source, opts, errors, tag, label) {
  const sourcePath = Path.join(logicDir, source)

  if (!Fs.existsSync(sourcePath))
    throw new Error('go source not found: ' + source)
  // Remove the previous binary so this section's warm build really runs the
  // default Go build command (and prints it for command capture) instead of
  // being a no-op when another section already built the temp snapshot.
  Fs.rmSync(Path.join(logicDir, '.build'), { recursive: true, force: true })
  const warm = runTimed(tag + '-warm', 'make', [ '-C', logicDir, 'build' ], repoDir)
  let command = null
  const runs = []

  if (!warm.ok) {
    errors.push(label + ' warm build failed')
    if (opts.verbose)
      console.error(warm.stdout + warm.stderr)
  }
  if (warm.ok) {
    command = captureCommand(warm.stdout, /\bgo build\b/)
    writeComment(sourcePath, tag + '-warmup-' + Date.now(), 1)
    const incWarm = runTimed(tag + '-inc-warm', 'make', [ '-C', logicDir, 'build' ], repoDir)

    if (incWarm.ok == false) {
      errors.push(label + ' incremental warmup failed')
      if (opts.verbose)
        console.error(incWarm.stdout + incWarm.stderr)
    }
    if (command == null)
      command = captureCommand(incWarm.stdout, /\bgo build\b/)
    for (let i = 0; i < opts.runs; i++) {
      writeComment(sourcePath, tag + '-run-' + i + '-' + Date.now(), 1)
      const r = runTimed(tag + '-inc-' + i, 'make', [ '-C', logicDir, 'build' ], repoDir)

      if (!r.ok) {
        errors.push(label + ' incremental run ' + i + ' failed')
        if (opts.verbose)
          console.error(r.stdout + r.stderr)
      }
      runs.push({
        wall_ms: r.wall_ms,
        cpu_ms: r.cpu_ms,
        rss_bytes: r.rss_bytes,
        ok: r.ok ? 1 : 0,
        stderr_tail: r.ok ? undefined : sanitizeOutput(r.stderr).slice(-500)
      })
    }
  }
  return {
    source,
    warm_build: {
      ok: warm.ok ? 1 : 0,
      wall_ms: warm.wall_ms,
      cpu_ms: warm.cpu_ms,
      rss_bytes: warm.rss_bytes
    },
    runs,
    command: command ||
      'cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 go build -o .build/trich-service ./cmd/trich-service'
  }
}

function main
() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('build-loop: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  keepTempGlobal = opts.keepTemp
  tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'bl-'))
  const snapshotRepo = Path.join(tempRoot, 'repo')
  const snapshotNative = snapshotRepo
  const hostDir = Path.join(snapshotNative, 'host-wayland')
  const sliceDir = Path.join(snapshotNative, 'slice')
  const syntaxDir = Path.join(snapshotNative, 'syntax')
  const logicDir = Path.join(snapshotNative, 'logic-go')

  Fs.mkdirSync(snapshotNative, { recursive: true })
  Fs.copyFileSync(Path.join(repoDir, 'package.json'), Path.join(snapshotRepo, 'package.json'))
  for (const name of [ 'host-wayland', 'slice', 'syntax', 'logic-go' ])
    cpDir(Path.join(repoRootDir, name), Path.join(snapshotNative, name))
  Fs.rmSync(Path.join(hostDir, 'build'), { recursive: true, force: true })
  Fs.rmSync(Path.join(hostDir, 'trich-host'), { force: true })
  Fs.rmSync(Path.join(logicDir, '.build'), { recursive: true, force: true })

  const meta = readMeta(opts)
  const errors = []
  const modulePath = Path.join(hostDir, opts.module)

  if (!Fs.existsSync(modulePath))
    throw new Error('representative host module not found: ' + opts.module)

  // Warm the syntax archive if it was not present in the snapshot (not part of
  // the host gate; clean syntax build is reported separately below).
  let syntaxSeeded = Fs.existsSync(Path.join(syntaxDir, 'build', 'libtrich_syntax.a')) ? 1 : 0

  // Clean host warm build (excluded from incremental measurements).
  const hostWarm = runTimed('host-warm', 'make', [ '-C', hostDir ], repoDir)

  if (!hostWarm.ok) {
    errors.push('host warm build failed')
    if (opts.verbose)
      console.error(hostWarm.stdout + hostWarm.stderr)
  }
  // Warm incremental iteration (also excluded per D12 protocol).
  const hostRuns = []
  let hostCompileCommand = null

  if (hostWarm.ok) {
    writeComment(modulePath, 'warmup-' + Date.now(), 0)
    const warm = runTimed('host-inc-warm', 'make', [ '-C', hostDir ], repoDir)

    if (warm.ok == false)
      errors.push('host incremental warmup failed')
    if (hostCompileCommand == null)
      hostCompileCommand = captureFirstCompile(warm.stdout)
    for (let i = 0; i < opts.runs; i++) {
      writeComment(modulePath, 'run-' + i + '-' + Date.now(), 0)
      const r = runTimed('host-inc-' + i, 'make', [ '-C', hostDir ], repoDir)

      if (!r.ok) {
        errors.push('host incremental run ' + i + ' failed')
        if (opts.verbose)
          console.error(r.stdout + r.stderr)
      }
      if (hostCompileCommand == null)
        hostCompileCommand = captureFirstCompile(r.stdout)
      hostRuns.push({
        wall_ms: r.wall_ms,
        cpu_ms: r.cpu_ms,
        rss_bytes: r.rss_bytes,
        ok: r.ok ? 1 : 0,
        stderr_tail: r.ok ? undefined : sanitizeOutput(r.stderr).slice(-500)
      })
    }
  }
  const hostMedianWall = median(hostRuns.map(r => r.wall_ms))
  const hostMedianCpu = median(hostRuns.map(r => r.cpu_ms))
  const hostGateOk = hostWarm.ok && hostRuns.every(r => r.ok) &&
    hostMedianWall != null && hostMedianCpu != null &&
    hostMedianWall <= opts.maxWallMs && hostMedianCpu <= opts.maxCpuMs
  const hostGate = {
    max_wall_ms: opts.maxWallMs,
    max_cpu_ms: opts.maxCpuMs,
    median_wall_ms: round(hostMedianWall),
    median_cpu_ms: round(hostMedianCpu),
    pass: hostGateOk ? 1 : 0
  }
  if (!hostGateOk)
    errors.push('host incremental gate failed (wall=' + round(hostMedianWall) +
                'ms cpu=' + round(hostMedianCpu) + 'ms max=' + opts.maxWallMs +
                '/' + opts.maxCpuMs + ')')

  const noop = hostWarm.ok ? checkSnapshotNoop(hostDir, opts) : { ok: 0, reasons: [ 'warm build failed' ] }

  if (noop.ok != 1)
    errors.push('no-op host make check failed: ' + (noop.reasons || []).join(', '))

  // Go service incremental with warm GOCACHE. The gated D12 anchor is
  // measured first, then the root service package source is always measured
  // informationally so the anchor cannot move silently.
  const go = measureGoSection(logicDir, repoDir, opts.goSource, opts, errors, 'go', 'Go service')
  const goRuns = go.runs
  const goWarm = go.warm_build
  const goCommand = go.command
  const goMedianWall = median(goRuns.map(r => r.wall_ms))
  const goMedianCpu = median(goRuns.map(r => r.cpu_ms))
  const goGateOk = goWarm.ok == 1 && goRuns.every(r => r.ok) &&
    goMedianWall != null && goMedianCpu != null &&
    goMedianWall <= opts.goMaxWallMs && goMedianCpu <= opts.goMaxCpuMs
  const goGate = {
    max_wall_ms: opts.goMaxWallMs,
    max_cpu_ms: opts.goMaxCpuMs,
    median_wall_ms: round(goMedianWall),
    median_cpu_ms: round(goMedianCpu),
    pass: goGateOk ? 1 : 0
  }
  if (!goGateOk)
    errors.push('Go incremental gate failed (wall=' + round(goMedianWall) +
                'ms cpu=' + round(goMedianCpu) + 'ms max=' + opts.goMaxWallMs +
                '/' + opts.goMaxCpuMs + ')')

  const sameGoRoot = opts.goRootSource == opts.goSource
  const goRoot = sameGoRoot
    ? {
        source: opts.goRootSource,
        same_as_anchor: 1,
        warm_build: goWarm,
        runs: goRuns,
        command: goCommand
      }
    : {
        ...measureGoSection(logicDir, repoDir, opts.goRootSource, opts, errors,
                            'go-root', 'Go root service'),
        same_as_anchor: 0
      }
  const goRootMedianWall = median(goRoot.runs.map(r => r.wall_ms))
  const goRootMedianCpu = median(goRoot.runs.map(r => r.cpu_ms))
  const goRootBuildOk = goRoot.warm_build.ok == 1 && goRoot.runs.every(r => r.ok)
  const goRootWithinGate = goRootBuildOk &&
    goRootMedianWall != null && goRootMedianCpu != null &&
    goRootMedianWall <= opts.goMaxWallMs && goRootMedianCpu <= opts.goMaxCpuMs
  const goRootGateRef = {
    max_wall_ms: opts.goMaxWallMs,
    max_cpu_ms: opts.goMaxCpuMs,
    within_gate: goRootWithinGate ? 1 : 0
  }

  // Informational clean builds (larger, not gated; D22 allows clean cached
  // parser/syntax builds to exceed the 2 s incremental budget).
  const cleanHost = { skipped: 1 }
  const cleanSyntax = { skipped: 1 }

  if (opts.clean && hostWarm.ok) {
    Fs.rmSync(Path.join(hostDir, 'build'), { recursive: true, force: true })
    Fs.rmSync(Path.join(hostDir, 'trich-host'), { force: true })
    const r = runTimed('host-clean', 'make', [ '-C', hostDir ], repoDir)

    cleanHost.skipped = 0
    cleanHost.ok = r.ok ? 1 : 0
    cleanHost.wall_ms = r.wall_ms
    cleanHost.cpu_ms = r.cpu_ms
    cleanHost.rss_bytes = r.rss_bytes
    if (!r.ok)
      errors.push('clean host build failed')
  }
  if (opts.clean) {
    Fs.rmSync(Path.join(syntaxDir, 'build'), { recursive: true, force: true })
    const r = runTimed('syntax-clean', 'make', [ '-C', syntaxDir, '-j1', 'build/libtrich_syntax.a' ], repoDir, 300000)

    cleanSyntax.skipped = 0
    cleanSyntax.ok = r.ok ? 1 : 0
    cleanSyntax.wall_ms = r.wall_ms
    cleanSyntax.cpu_ms = r.cpu_ms
    cleanSyntax.rss_bytes = r.rss_bytes
    if (!r.ok)
      errors.push('clean syntax build failed')
  }

  meta.loadavgAtEnd = Os.loadavg()
  const overallOk = hostGateOk && noop.ok == 1 && goGateOk && goRootBuildOk &&
    cleanHost.ok !== 0 && cleanSyntax.ok !== 0
  const result = {
    schema,
    meta,
    config: {
      runs: opts.runs,
      warmup: 1,
      module: opts.module,
      go_source: opts.goSource,
      go_root_source: opts.goRootSource,
      clean_builds: opts.clean ? 1 : 0,
      syntax_archive_seeded: syntaxSeeded
    },
    commands: {
      host: 'make -C host-wayland',
      go: 'make -C logic-go build',
      host_compile: hostCompileCommand,
      go_build: goCommand,
      go_root_build: goRoot.command
    },
    gates: {
      host_incremental: hostGate,
      go_incremental: goGate
    },
    host: {
      warm_build: { ok: hostWarm.ok ? 1 : 0, wall_ms: hostWarm.wall_ms, cpu_ms: hostWarm.cpu_ms, rss_bytes: hostWarm.rss_bytes },
      runs: hostRuns,
      median_wall_ms: round(hostMedianWall),
      median_cpu_ms: round(hostMedianCpu)
    },
    noop_host: noop,
    go: {
      source: opts.goSource,
      role: 'gated-d12-anchor',
      warm_build: goWarm,
      runs: goRuns,
      median_wall_ms: round(goMedianWall),
      median_cpu_ms: round(goMedianCpu)
    },
    go_root: {
      source: opts.goRootSource,
      role: 'informational-root-service-not-gated',
      same_as_anchor: goRoot.same_as_anchor,
      warm_build: goRoot.warm_build,
      runs: goRoot.runs,
      median_wall_ms: round(goRootMedianWall),
      median_cpu_ms: round(goRootMedianCpu),
      d12_reference: goRootGateRef
    },
    clean_builds: {
      host: cleanHost,
      syntax: cleanSyntax
    },
    ok: overallOk ? 1 : 0,
    errors
  }

  console.log('build-loop: host incremental module=' + opts.module)
  console.log('  median wall_ms=' + round(hostMedianWall, 0) + ' cpu_ms=' + round(hostMedianCpu, 0) +
              ' gate=' + (hostGateOk ? 'PASS' : 'FAIL') +
              ' (max ' + opts.maxWallMs + '/' + opts.maxCpuMs + ')')
  console.log('  runs ' + hostRuns.map(r => 'wall=' + round(r.wall_ms, 0) + 'cpu=' + round(r.cpu_ms, 0)).join(' '))
  console.log('build-loop: no-op host make ' + (noop.ok ? 'PASS' : 'FAIL') +
              (noop.output ? ' (' + noop.output + ')' : ''))
  console.log('build-loop: Go service incremental anchor source=' + opts.goSource)
  console.log('  role=gated-d12-anchor median wall_ms=' + round(goMedianWall, 0) + ' cpu_ms=' + round(goMedianCpu, 0) +
              ' gate=' + (goGateOk ? 'PASS' : 'FAIL') +
              ' (max ' + opts.goMaxWallMs + '/' + opts.goMaxCpuMs + ')')
  console.log('  runs ' + goRuns.map(r => 'wall=' + round(r.wall_ms, 0) + 'cpu=' + round(r.cpu_ms, 0)).join(' '))
  console.log('build-loop: Go root service incremental source=' + opts.goRootSource +
              ' (informational, not gated' + (goRoot.same_as_anchor ? ', same as anchor' : '') + ')')
  console.log('  median wall_ms=' + round(goRootMedianWall, 0) + ' cpu_ms=' + round(goRootMedianCpu, 0) +
              ' d12_reference=' + (goRootWithinGate ? 'within' : 'above') +
              ' (max ' + opts.goMaxWallMs + '/' + opts.goMaxCpuMs + ')')
  console.log('  runs ' + goRoot.runs.map(r => 'wall=' + round(r.wall_ms, 0) + 'cpu=' + round(r.cpu_ms, 0)).join(' '))
  if (opts.clean) {
    console.log('build-loop: clean host build (informational) wall_ms=' + round(cleanHost.wall_ms, 0) +
                ' cpu_ms=' + round(cleanHost.cpu_ms, 0))
    console.log('build-loop: clean syntax build (informational) wall_ms=' + round(cleanSyntax.wall_ms, 0) +
                ' cpu_ms=' + round(cleanSyntax.cpu_ms, 0))
  }
  console.log('build-loop: ' + (overallOk ? 'PASS' : 'FAIL') + (errors.length ? ' - ' + errors.join('; ') : ''))
  if (opts.json) {
    Fs.mkdirSync(Path.dirname(Path.resolve(opts.json)), { recursive: true })
    Fs.writeFileSync(opts.json, JSON.stringify(result, null, 2) + '\n')
    console.log('build-loop: json=' + opts.json)
  }
  if (opts.keepTemp) {
    console.log('build-loop: temp=' + tempRoot)
    tempRoot = ''
    keepTempGlobal = 0
  }
  return overallOk ? 0 : 1
}

let code

try {
  code = main()
}
catch (e) {
  console.error('build-loop: ' + (e && e.stack || e))
  code = 1
}
Process.exitCode = code
