#!/usr/bin/env node

// Deterministic build/check helper for the trich service and host.
// Builds with the container's Go/make toolchain, or reports read-only freshness
// and the service build_key. Never reads token/auth files.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'

const HERE = Path.dirname(Fs.realpathSync(fileURLToPath(import.meta.url)))
const DEFAULT_REPO_ROOT = Path.resolve(HERE, '..')
const BAKED_GO = '/home/matt/tools/m2/go/bin/go'
const SCHEMA = 'trich-build/v1'
const VERSION_TIMEOUT_MS = 2000
const MAX_CAPTURE = 8 * 1024 * 1024
const MAX_TAIL = 4000

class CliError extends Error
{
  constructor(message, code = 1)
  {
    super(message)
    this.name = 'CliError'
    this.code = code
  }
}

function usage
() {
  return `usage: trich-build [--service] [--host] [--all] [--check] [--json] [--quiet]

Build or check the trich Go service and Wayland host.

Targets (default: both):
  --service       logic-go/.build/trich-service via make -C logic-go build
  --host          host-wayland/trich-host via make -C host-wayland (incremental)
  --all           both service and host

Modes:
  (default)       build selected targets and print path/build_key per target
  --check         read-only: report exists/executable/fresh/stale and the
                  service build_key from --version; never builds or writes
  --json          stable JSON schema ${SCHEMA}
  --quiet         suppress normal stdout (errors still go to stderr; --json
                  output is still printed)

Freshness follows the launcher preflight: service = go.mod, Makefile, optional
go.sum and all non-test *.go recursively (test files are excluded); host = host-wayland/Makefile plus its derived
inputs (HOST_SOURCES, HOST_HEADERS, CLIENT_SOURCE, CORE_OBJS -> ../slice/*.c,
CORE_HEADERS, SYNTAX_HEADERS, SYNTAX_DEPS, SYNTAX_LIB and XDG_SHELL_XML/
VIEWPORTER_XML, honoring WAYLAND_PROTOCOLS_DIR). The binary must be executable,
not older than any derived input, and every derived input must be present and
readable; missing/unreadable inputs report stale with the path. The service
build_key is the binary's --version build_key (Makefile semantics: hash of
toolchain, go.mod and non-test Go sources).

Toolchain: GO if set (must be executable), else ${BAKED_GO}, else go on PATH.
Builds need make; the host also needs a C compiler and pkg-config. Builds use
GOPROXY=off GOTOOLCHAIN=local. TRICH_BUILD_ROOT overrides the trich root.

Exit codes: 0 fresh/build ok, 1 stale/missing or build failed, 2 invalid args
or missing build tooling.
`
}

function parseArgs
(argv) {
  if (argv.includes('--help') || argv.includes('-h'))
    return { help: 1 }
  const opts = { service: 0, host: 0, all: 0, check: 0, json: 0, quiet: 0 }

  for (const arg of argv) {
    if (arg == '--service') {
      opts.service = 1
      continue
    }
    if (arg == '--host') {
      opts.host = 1
      continue
    }
    if (arg == '--all') {
      opts.all = 1
      continue
    }
    if (arg == '--check') {
      opts.check = 1
      continue
    }
    if (arg == '--json') {
      opts.json = 1
      continue
    }
    if (arg == '--quiet') {
      opts.quiet = 1
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
  }
  if (opts.all || (opts.service == 0 && opts.host == 0)) {
    opts.service = 1
    opts.host = 1
  }
  return opts
}

function executableFile
(path) {
  try {
    const st = Fs.statSync(path)

    if (st.isFile() == 0)
      return 0
    Fs.accessSync(path, Fs.constants.X_OK)
    return 1
  }
  catch {
    return 0
  }
}

function statPath
(path) {
  try {
    const st = Fs.statSync(path, { bigint: true })

    return {
      exists: 1,
      isFile: st.isFile() ? 1 : 0,
      mtimeNs: st.mtimeNs,
      mtimeMs: Number(st.mtimeMs),
    }
  }
  catch {
    return null
  }
}

function mtimeIso
(st) {
  if (st == null)
    return null
  return new Date(st.mtimeMs).toISOString()
}

function findOnPath
(name) {
  if (name.includes('/'))
    return executableFile(name) ? name : null
  for (const dir of (Process.env.PATH || '').split(Path.delimiter)) {
    const candidate = Path.resolve(dir.length ? dir : '.', name)

    if (executableFile(candidate))
      return candidate
  }
  return null
}

function resolveGo
() {
  const goEnv = Process.env.GO || ''

  if (goEnv.length > 0) {
    if (executableFile(goEnv))
      return { ok: 1, path: goEnv }
    return { ok: 0, why: 'GO=' + goEnv + ' is not an executable Go toolchain' }
  }
  if (executableFile(BAKED_GO))
    return { ok: 1, path: BAKED_GO }
  const onPath = findOnPath('go')

  if (onPath != null)
    return { ok: 1, path: onPath }
  return {
    ok: 0,
    why: 'no Go toolchain found (set GO=/path/to/go or run in the dev container '
         + 'with ' + BAKED_GO + ')',
  }
}

function resolveHostTools
() {
  const makeBin = findOnPath('make')
  const ccEnv = Process.env.CC || ''
  let cc = null

  if (ccEnv.length > 0 && ccEnv.includes(' ') == 0 && executableFile(ccEnv))
    cc = ccEnv
  if (cc == null)
    cc = findOnPath('cc') || findOnPath('gcc') || findOnPath('clang')
  const pkgConfig = findOnPath('pkg-config')
  const missing = []

  if (makeBin == null)
    missing.push('make')
  if (cc == null)
    missing.push('C compiler (cc)')
  if (pkgConfig == null)
    missing.push('pkg-config')
  if (missing.length > 0)
    return { ok: 0, why: missing.join(', ') + ' not found on PATH' }
  return { ok: 1, make: makeBin, cc, pkgConfig }
}

function buildRoot
() {
  const override = Process.env.TRICH_BUILD_ROOT || ''

  if (override.length > 0)
    return Path.resolve(override)
  return DEFAULT_REPO_ROOT
}

function pathsFor
(root) {
  const serviceDir = Path.join(root, 'logic-go')
  const hostDir = Path.join(root, 'host-wayland')
  const sliceDir = Path.resolve(hostDir, '..', 'slice')

  return {
    root,
    serviceDir,
    serviceBin: Path.join(serviceDir, '.build', 'trich-service'),
    serviceMakefile: Path.join(serviceDir, 'Makefile'),
    hostDir,
    hostBin: Path.join(hostDir, 'trich-host'),
    hostMakefile: Path.join(hostDir, 'Makefile'),
    sliceDir,
  }
}

function serviceInputs
(paths) {
  const inputs = [ Path.join(paths.serviceDir, 'go.mod'), paths.serviceMakefile ]
  const walk = (rel) => {
    const dir = rel.length ? Path.join(paths.serviceDir, rel) : paths.serviceDir
    const entries = Fs.readdirSync(dir, { withFileTypes: true })

    entries.sort((a, b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0)
    for (const ent of entries) {
      const child = rel.length ? Path.join(rel, ent.name) : ent.name

      if (ent.isDirectory()) {
        if (rel.length == 0 && ent.name == '.build')
          continue
        if (ent.name == '.git')
          continue
        walk(child)
        continue
      }
      if (ent.name.endsWith('.go') && ent.name.endsWith('_test.go') == false)
        inputs.push(Path.join(paths.serviceDir, child))
    }
  }

  try {
    walk('')
    if (Fs.existsSync(Path.join(paths.serviceDir, 'go.sum')))
      inputs.push(Path.join(paths.serviceDir, 'go.sum'))
  }
  catch (err) {
    return {
      inputs,
      syntaxLib: null,
      syntaxDeps: [],
      error: 'cannot read service sources in ' + paths.serviceDir + ': '
             + String(err.code || err.message),
    }
  }
  return { inputs, syntaxLib: null, syntaxDeps: [], error: null }
}

function makefileLogicalLines
(text) {
  const out = []
  let cur = ''

  for (const raw of text.split('\n')) {
    const line = raw.replace(/\r$/, '')

    if (line.endsWith('\\')) {
      cur += line.slice(0, -1) + ' '
      continue
    }
    cur += line
    out.push(cur)
    cur = ''
  }
  if (cur.length > 0)
    out.push(cur)
  return out
}

function parseMakeVariables
(text) {
  const vars = new Map()

  for (const line of makefileLogicalLines(text)) {
    if (line.startsWith('\t'))
      continue
    const trimmed = line.trim()

    if (trimmed.length == 0 || trimmed.startsWith('#'))
      continue
    const m = /^([A-Za-z_][A-Za-z0-9_]*)\s*(\?=|:=|\+=|=)\s*(.*)$/.exec(trimmed)

    if (m == null)
      continue
    const name = m[ 1 ]
    const op = m[ 2 ]
    const value = m[ 3 ]

    if (op == '+=')
      vars.set(name, (vars.get(name) || '') + ' ' + value)
    else if (op == '?=') {
      if (vars.has(name) == 0 && Process.env[ name ] === undefined)
        vars.set(name, value)
    }
    else
      vars.set(name, value)
  }
  return vars
}

function cachedStat
(path, cache) {
  if (cache != null && cache.stats.has(path))
    return cache.stats.get(path)
  let st = null
  let error = null

  try {
    st = Fs.statSync(path, { bigint: true })
  }
  catch (err) {
    error = err
  }
  const result = { st, error }

  if (cache != null)
    cache.stats.set(path, result)
  return result
}

function readDirCached
(dir, cache) {
  if (cache != null && cache.dirs.has(dir))
    return cache.dirs.get(dir)
  let names = null

  try {
    names = Fs.readdirSync(dir).sort()
  }
  catch {
    names = null
  }
  if (cache != null)
    cache.dirs.set(dir, names)
  return names
}

function expandMakeWildcard
(pattern, cwd, cache) {
  const full = Path.isAbsolute(pattern) ? pattern : Path.resolve(cwd, pattern)
  const parts = full.split('/').filter(part => part.length > 0)
  const bases = full.startsWith('/') ? [ '/' ] : [ '.' ]

  function walk
  (dirs, index) {
    const out = []

    if (index >= parts.length)
      return dirs
    const part = parts[ index ]

    if (part.includes('*') == 0 && part.includes('?') == 0) {
      for (const dir of dirs)
        out.push(Path.join(dir, part))
      return walk(out, index + 1)
    }
    const escaped = part.replace(/[.+^${}()|[\]\\]/g, '\\$&')
    const regex = new RegExp('^' + escaped.replace(/\*/g, '.*').replace(/\?/g, '.') + '$')

    for (const dir of dirs) {
      const names = readDirCached(dir, cache)

      if (names == null)
        continue
      for (const name of names) {
        if (regex.test(name))
          out.push(Path.join(dir, name))
      }
    }
    return walk(out, index + 1)
  }

  if (parts.length == 0)
    return [ full ]

  return walk(bases, 0).filter(path => {
    const result = cachedStat(path, cache)

    return result.error == null && result.st.isFile()
  })
}

function expandMakeValue
(text, vars, cache, cwd, depth = 0) {
  if (depth > 16)
    throw new Error('host build Makefile variable expansion too deep')
  let out = ''

  for (let i = 0; i < text.length;) {
    if (text[ i ] == '$' && text[ i + 1 ] == '$') {
      out += '$'
      i += 2
      continue
    }
    if (text[ i ] != '$' || (text[ i + 1 ] != '(' && text[ i + 1 ] != '{')) {
      out += text[ i ]
      i += 1
      continue
    }
    const open = text[ i + 1 ]
    const close = open == '(' ? ')' : '}'
    let level = 1
    let j = i + 2

    while (j < text.length && level > 0) {
      if (text[ j ] == open)
        level += 1
      else if (text[ j ] == close)
        level -= 1
      j += 1
    }
    if (level != 0)
      throw new Error('unterminated Makefile variable reference')
    const inner = text.slice(i + 2, j - 1)

    if (inner.startsWith('wildcard ')) {
      const pattern = expandMakeValue(inner.slice('wildcard '.length).trim(),
                                      vars, cache, cwd, depth + 1)

      out += expandMakeWildcard(pattern, cwd, cache).join(' ')
    }
    else {
      const name = expandMakeValue(inner, vars, cache, cwd, depth + 1).trim()
      const value = vars.get(name)

      if (value === undefined)
        throw new Error('undefined host build Makefile variable: ' + name)
      out += expandMakeValue(value, vars, cache, cwd, depth + 1)
    }
    i = j
  }
  return out
}

function hostMakefileDeps
(paths, cache) {
  const makefile = paths.hostMakefile
  let text

  try {
    text = Fs.readFileSync(makefile, 'utf8')
  }
  catch (err) {
    throw new Error('cannot read host build Makefile ' + makefile + ': '
                    + String(err.code || err.message))
  }
  const vars = parseMakeVariables(text)

  if (Process.env.WAYLAND_PROTOCOLS_DIR !== undefined)
    vars.set('WAYLAND_PROTOCOLS_DIR', Process.env.WAYLAND_PROTOCOLS_DIR)
  const resolve = path => (Path.isAbsolute(path) ? path
                                                 : Path.resolve(paths.hostDir, path))
  const words = name => {
    const value = vars.get(name)

    if (value === undefined)
      throw new Error('host build Makefile ' + makefile + ' missing variable: ' + name)
    const expanded = expandMakeValue(value, vars, cache, paths.hostDir).trim()

    return expanded.length == 0 ? [] : expanded.split(/\s+/)
  }
  const pathsFrom = name => words(name).map(resolve)
  const buildDir = words('BUILD_DIR')[ 0 ] || 'build'
  const coreDir = words('CORE_DIR')[ 0 ] || '../slice'
  const coreSources = words('CORE_OBJS').map(obj => {
    let rel = obj

    if (rel.startsWith(buildDir + '/'))
      rel = rel.slice(buildDir.length + 1)
    if (rel.endsWith('.o'))
      rel = rel.slice(0, -2)
    return resolve(Path.join(coreDir, rel + '.c'))
  })

  return {
    hostSources: pathsFrom('HOST_SOURCES'),
    hostHeaders: pathsFrom('HOST_HEADERS'),
    clientSources: pathsFrom('CLIENT_SOURCE'),
    coreSources,
    coreHeaders: pathsFrom('CORE_HEADERS'),
    syntaxHeaders: pathsFrom('SYNTAX_HEADERS'),
    syntaxDeps: pathsFrom('SYNTAX_DEPS'),
    syntaxLib: pathsFrom('SYNTAX_LIB')[ 0 ] || null,
    protocolXmls: pathsFrom('XDG_SHELL_XML').concat(pathsFrom('VIEWPORTER_XML')),
  }
}

function uniquePaths
(paths) {
  const seen = new Set()
  const out = []

  for (const path of paths) {
    if (seen.has(path))
      continue
    seen.add(path)
    out.push(path)
  }
  return out
}

function hostInputs
(paths) {
  const cache = { stats: new Map(), dirs: new Map() }
  const makefile = paths.hostMakefile
  let deps

  try {
    deps = hostMakefileDeps(paths, cache)
  }
  catch (err) {
    const message = err && err.message ? err.message : String(err)
    const why = message.includes(makefile) ? message
                                           : 'host build Makefile ' + makefile + ': ' + message

    return { inputs: [ makefile ], syntaxLib: null, syntaxDeps: [], error: why }
  }
  const inputs = uniquePaths([
    makefile,
    ...deps.hostSources,
    ...deps.hostHeaders,
    ...deps.clientSources,
    ...deps.coreSources,
    ...deps.coreHeaders,
    ...deps.syntaxHeaders,
    ...deps.syntaxDeps,
    ...deps.protocolXmls,
    ...(deps.syntaxLib == null ? [] : [ deps.syntaxLib ]),
  ])
  let error = null

  if (deps.syntaxLib == null)
    error = 'host build Makefile ' + makefile + ' missing variable: SYNTAX_LIB'
  return { inputs, syntaxLib: deps.syntaxLib, syntaxDeps: deps.syntaxDeps, error }
}

function newestSource
(sources) {
  let best = null

  for (const source of sources) {
    if (best == null || source.mtimeNs > best.mtimeNs)
      best = source
  }
  return best
}

function serviceBuildKey
(paths) {
  const r = spawnSync(paths.serviceBin, [ '--version' ], {
    cwd: paths.serviceDir,
    encoding: 'utf8',
    timeout: VERSION_TIMEOUT_MS,
    killSignal: 'SIGKILL',
    maxBuffer: 64 * 1024,
    env: { LC_ALL: 'C', LANG: 'C' },
  })

  if (r.error != null || r.status != 0)
    return null
  const out = (r.stdout || '') + '\n' + (r.stderr || '')
  const m = /(?:^|\s)build_key=([^\s]+)/.exec(out)

  return m == null ? null : m[ 1 ]
}

function statusWord
(info) {
  if (info.fresh)
    return 'fresh'
  if (info.exists == 0)
    return 'missing'
  if (info.executable == 0)
    return 'not-executable'
  return 'stale'
}

function inspectTarget
(kind, paths) {
  const binPath = kind == 'service' ? paths.serviceBin : paths.hostBin
  const collected = kind == 'service' ? serviceInputs(paths) : hostInputs(paths)
  const binSt = statPath(binPath)
  const executable = binSt != null && binSt.isFile && executableFile(binPath) ? 1 : 0
  const inputStats = []
  const byPath = new Map()
  const seen = new Set()
  let inputError = collected.error

  for (const path of collected.inputs) {
    if (seen.has(path))
      continue
    seen.add(path)
    const st = statPath(path)

    if (st == null || st.isFile == 0) {
      if (inputError == null) {
        if (st == null)
          inputError = (kind == 'service' ? 'missing or unreadable service build input: '
                                          : 'missing or unreadable build input: ') + path
        else
          inputError = 'build input is not a regular file: ' + path
      }
      continue
    }
    const entry = { path, mtimeNs: st.mtimeNs, mtimeMs: st.mtimeMs }

    inputStats.push(entry)
    byPath.set(path, entry)
  }
  const newSrc = newestSource(inputStats)
  let exists = 0
  let fresh = 0
  let stale = 0
  let why = 'missing'
  let binaryMtime = null

  if (binSt != null) {
    exists = 1
    binaryMtime = mtimeIso(binSt)
  }
  if (exists == 0)
    why = 'missing: ' + binPath
  else if (executable == 0)
    why = 'not executable: ' + binPath
  else if (inputError != null) {
    stale = 1
    why = inputError
  }
  else if (newSrc != null && newSrc.mtimeNs > binSt.mtimeNs) {
    stale = 1
    why = 'source newer than binary: ' + newSrc.path
  }
  else if (kind == 'host' && collected.syntaxLib != null) {
    const libStat = byPath.get(collected.syntaxLib)
    let staleDep = null

    if (libStat != null) {
      for (const path of collected.syntaxDeps) {
        const depStat = byPath.get(path)

        if (depStat != null && depStat.mtimeNs > libStat.mtimeNs
            && (staleDep == null || depStat.mtimeNs > staleDep.mtimeNs))
          staleDep = depStat
      }
    }
    if (staleDep != null) {
      stale = 1
      why = 'syntax source newer than syntax archive: ' + staleDep.path
    }
    else {
      fresh = 1
      why = 'fresh'
    }
  }
  else {
    fresh = 1
    why = 'fresh'
  }
  const info = {
    path: binPath,
    exists: exists == 1,
    executable: executable == 1,
    fresh: fresh == 1,
    stale: stale == 1,
    why,
    newest_source: newSrc == null ? null : newSrc.path,
    binary_mtime: binaryMtime,
    build_key: null,
  }

  if (kind == 'service' && executable)
    info.build_key = serviceBuildKey(paths)
  return info
}

function redact
(text) {
  let out = String(text || '')

  out = out.replace(/\b(token|secret|password|passwd|authorization|api[_-]?key)\b(\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)/gi,
                    '$1$2[redacted]')
  out = out.replace(/\bBearer\s+[A-Za-z0-9._~+\/=-]+/gi, 'Bearer [redacted]')
  out = out.replace(/([a-z][a-z0-9+.-]*:\/\/)[^\/\s:@]+:[^\/\s@]+@/gi, '$1[redacted]@')
  return out
}

function tailOutput
(r) {
  const parts = []

  if (r.stdout && r.stdout.trim().length > 0)
    parts.push(r.stdout.trimEnd())
  if (r.stderr && r.stderr.trim().length > 0)
    parts.push(r.stderr.trimEnd())
  let text = redact(parts.join('\n'))

  if (text.length > MAX_TAIL)
    text = '...\n' + text.slice(text.length - MAX_TAIL)
  return text
}

function runCommand
(argv, options) {
  const r = spawnSync(argv[ 0 ], argv.slice(1), {
    cwd: options.cwd,
    env: options.env,
    encoding: 'utf8',
    maxBuffer: MAX_CAPTURE,
  })
  const status = r.status != null ? r.status : 1
  let detail = ''

  if (r.error != null)
    detail = r.error.message
  else
    detail = tailOutput(r)
  return { ok: r.error == null && r.status == 0 ? 1 : 0, status, detail }
}

function makefileNewer
(binPath, makefilePath) {
  const binSt = statPath(binPath)
  const makeSt = statPath(makefilePath)

  if (binSt == null || makeSt == null)
    return 0
  return makeSt.mtimeNs > binSt.mtimeNs ? 1 : 0
}

function buildEnvironment
(kind, goPath) {
  const env = {
    ...Process.env,
    GOPROXY: 'off',
    GOTOOLCHAIN: 'local',
    GOSUMDB: 'off',
  }

  if (kind == 'service') {
    env.GO = goPath
    env.CGO_ENABLED = '0'
  }
  return env
}

function buildService
(paths) {
  const go = resolveGo()

  if (go.ok == 0)
    throw new CliError('service build requires Go: ' + go.why
                       + '; build in the dev container (make -C logic-go build) '
                       + 'or set GO=/path/to/go', 2)
  const makeBin = findOnPath('make')

  if (makeBin == null)
    throw new CliError('service build requires make (not found on PATH); '
                       + 'run make -C logic-go build in the dev container', 2)
  const argv = [ makeBin, '-C', paths.serviceDir ]

  if (makefileNewer(paths.serviceBin, paths.serviceMakefile))
    argv.push('-B')
  argv.push('build')
  const r = runCommand(argv, { cwd: paths.serviceDir, env: buildEnvironment('service', go.path) })

  if (r.ok == 0)
    throw new CliError('service build failed (' + argv.join(' ') + ' exit '
                       + String(r.status) + ')'
                       + (r.detail.length ? ':\n' + r.detail : ''), r.status || 1)
  const info = inspectTarget('service', paths)

  if (info.fresh == 0)
    throw new CliError('service build finished but binary is not fresh: ' + info.why, 1)
  return info
}

function buildHost
(paths) {
  const tools = resolveHostTools()

  if (tools.ok == 0)
    throw new CliError('host build requires ' + tools.why
                       + '; build in the dev container (make -C host-wayland)', 2)
  const argv = [ tools.make, '-C', paths.hostDir ]

  if (makefileNewer(paths.hostBin, paths.hostMakefile))
    argv.push('-B')
  const r = runCommand(argv, { cwd: paths.hostDir, env: buildEnvironment('host', '') })

  if (r.ok == 0)
    throw new CliError('host build failed (' + argv.join(' ') + ' exit '
                       + String(r.status) + ')'
                       + (r.detail.length ? ':\n' + r.detail : ''), r.status || 1)
  const info = inspectTarget('host', paths)

  if (info.fresh == 0)
    throw new CliError('host build finished but binary is not fresh: ' + info.why, 1)
  return info
}

function humanLine
(kind, action, info) {
  let line = kind + ': ' + action + ' path=' + info.path

  if (action == 'fresh' || action == 'stale' || action == 'missing'
      || action == 'not-executable') {
    line += ' exists=' + (info.exists ? '1' : '0')
            + ' executable=' + (info.executable ? '1' : '0')
            + ' why=' + JSON.stringify(info.why)
            + ' newest_source=' + (info.newest_source == null ? '-' : info.newest_source)
            + ' binary_mtime=' + (info.binary_mtime == null ? '-' : info.binary_mtime)
  }
  if (info.build_key != null)
    line += ' build_key=' + info.build_key
  return line
}

function printJson
(obj) {
  Process.stdout.write(JSON.stringify(obj, null, 2) + '\n')
}

function checkMode
(opts, paths) {
  const service = opts.service ? inspectTarget('service', paths) : null
  const host = opts.host ? inspectTarget('host', paths) : null
  const ok = (service == null || service.fresh) && (host == null || host.fresh)

  if (opts.json)
    printJson({ schema: SCHEMA, mode: 'check', ok: ok == 1, service, host })
  else if (opts.quiet == 0) {
    if (service != null)
      Process.stdout.write(humanLine('service', statusWord(service), service) + '\n')
    if (host != null)
      Process.stdout.write(humanLine('host', statusWord(host), host) + '\n')
  }
  return ok == 1 ? 0 : 1
}

function buildMode
(opts, paths) {
  const service = opts.service ? inspectTarget('service', paths) : null
  const host = opts.host ? inspectTarget('host', paths) : null
  let resultService = service
  let resultHost = host
  let code = 0

  if (opts.service) {
    try {
      resultService = buildService(paths)

      if (opts.json == 0 && opts.quiet == 0)
        Process.stdout.write(humanLine('service', 'ok', resultService) + '\n')
    }
    catch (err) {
      if (err instanceof CliError == 0)
        throw err
      Process.stderr.write('trich-build: ' + redact(err.message) + '\n')
      code = code == 0 ? (err.code || 1) : code
      resultService = inspectTarget('service', paths)
    }
  }
  if (opts.host) {
    try {
      resultHost = buildHost(paths)

      if (opts.json == 0 && opts.quiet == 0)
        Process.stdout.write(humanLine('host', 'ok', resultHost) + '\n')
    }
    catch (err) {
      if (err instanceof CliError == 0)
        throw err
      Process.stderr.write('trich-build: ' + redact(err.message) + '\n')
      code = code == 0 ? (err.code || 1) : code
      resultHost = inspectTarget('host', paths)
    }
  }
  const ok = code == 0
  const finalService = opts.service ? resultService : null
  const finalHost = opts.host ? resultHost : null

  if (opts.json)
    printJson({ schema: SCHEMA, mode: 'build', ok, service: finalService, host: finalHost })
  return code
}

function main
() {
  const opts = parseArgs(Process.argv.slice(2))

  if (opts.help) {
    Process.stdout.write(usage())
    return 0
  }
  const paths = pathsFor(buildRoot())

  if (opts.check)
    return checkMode(opts, paths)
  return buildMode(opts, paths)
}

try {
  Process.exitCode = main()
}
catch (err) {
  if (err instanceof CliError == 0)
    throw err
  Process.stderr.write('trich-build: ' + redact(err.message) + '\n')
  Process.exitCode = err.code || 1
}
