#!/usr/bin/env node

// Self-contained mount candidate/selection helper mirroring the frozen legacy
// Electron Bred mount contract (js/main-code-mounts.mjs). Does not read
// auth/config file contents or execute user code.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { TextDecoder } from 'node:util'
import { fileURLToPath } from 'node:url'

const SELF = Fs.realpathSync(fileURLToPath(import.meta.url))
const HERE = Path.dirname(SELF)
const SCHEMA = 'trich-mounts/v1'
const MAX_INPUT_BYTES = 1024 * 1024
const MAX_EXTRA_ENTRIES = 256
const MAX_MOUNT_PATH_BYTES = 4096
const O_NOFOLLOW = Fs.constants.O_NOFOLLOW || 0
const O_CLOEXEC = Fs.constants.O_CLOEXEC || 0

class CliError extends Error
{
  constructor(message, code = 2)
  {
    super(message)
    this.code = code
  }
}

export
function containerHome
()
{
  return '/home/matt'
}

export
function containerAuthPath
()
{
  return containerHome() + '/.local/share/opencode/auth.json'
}

function resolveHome
(home)
{
  return home || Process.env.HOME || containerHome()
}

function normal
(dir)
{
  if (dir.at(-1) == '/')
    return dir.slice(0, -1)
  return dir
}

function expandTilde
(path, home)
{
  if (path == '~')
    return home
  if (path.startsWith('~/'))
    return home + path.slice(1)
  return path
}

export
function normalizePath
(path, home)
{
  return normal(expandTilde(String(path), resolveHome(home)))
}

function labelFor
(home, src)
{
  if (src.startsWith(home + '/'))
    return '~' + src.slice(home.length)
  return src
}

function refName
(home, src)
{
  let rel

  rel = src
  if (src.startsWith(home + '/'))
    rel = src.slice(home.length + 1)
  return rel.split('/').join('-')
}

function argFor
(m)
{
  return m.src + ':' + (m.dest || m.src) + (m.ro ? ':ro' : '')
}

export
function builtin
(home)
{
  home = resolveHome(home)
  return [ { src: home + '/fresh/main', ro: 0, value: 1 },
           { src: home + '/src/review', ro: 0, value: 1 },
           { src: home + '/src/review2', ro: 0, value: 1 },
           { src: home + '/src/trich', ro: 0, value: 1 },
           { src: home + '/src/uoc', ro: 0, value: 1 },
           { src: home + '/src/bin', ro: 0, value: 1 },
           { src: home + '/src/conventions', ro: 0, value: 1 },
           { src: home + '/sessions', ro: 0, value: 1 },
           { src: home + '/alts/main/openvas/plugins', ro: 1, value: 1 },
           { src: home + '/alts/main/gvm/cert-data', ro: 1, value: 1 },
           { src: home + '/alts/main/gvm/scap-data', ro: 1, value: 1 },
           { src: home + '/alts/main/gvm/data-objects/gvmd/22.04', ro: 1, value: 1 },
           { src: home + '/src/opencode', ro: 1, value: 1 } ]
}

export
function entry
(spec, home)
{
  let path, src, ro, value

  home = resolveHome(home)
  if (typeof spec == 'string')
    path = spec
  else if (spec && (typeof spec.path == 'string'))
    path = spec.path
  if (path == null)
    return 0
  if (path == '~')
    src = home
  else if (path.startsWith('~/'))
    src = home + path.slice(1)
  else
    src = path
  ro = (spec && spec.ro) ? 1 : 0
  value = (spec && (spec.value == null)) ? 1 : (spec.value ? 1 : 0)
  return { src: normal(src), ro, value }
}

export
function extras
(home, added)
{
  let seen, out

  home = resolveHome(home)
  out = []
  seen = new Set()
  builtin(home).forEach(m => {
                          let e

                          e = { src: normal(m.src),
                                ro: m.ro || 0,
                                value: (m.value == null) ? 1 : (m.value || 0) }
                          seen.add(e.src)
                          out.push(e)
                        })
  ;(added || []).forEach(m => {
                           let e

                           e = entry(m, home)
                           if (e && (seen.has(e.src) == 0)) {
                             seen.add(e.src)
                             out.push(e)
                           }
                         })
  return out
}

export
function worktreeRoot
(home, slug)
{
  return normal(resolveHome(home)) + '/worktrees/' + slug
}

function infra
(home, dataDir, authPath, exists, worktreeDir, workingDir)
{
  let list, configFile

  list = [ { src: home + '/.gitignore', dest: containerHome() + '/.gitignore', ro: 1 },
           { src: dataDir, dest: containerHome() + '/.local/share/opencode' },
           { src: authPath, dest: containerAuthPath(), ro: 1 } ]
  if (worktreeDir)
    list.push({ src: worktreeDir })
  configFile = home + '/.config/opencode/opencode.json'
  if (exists(configFile))
    list.push({ src: configFile, dest: containerHome() + '/.config/opencode/opencode.json', ro: 1 })
  if (workingDir && exists(workingDir + '/agents'))
    list.push({ src: workingDir + '/agents', dest: containerHome() + '/.config/opencode/agent', ro: 1 })
  return list
}

export
function candidateList
(workingDir, home, exists, added)
{
  home = resolveHome(home)
  exists = exists || Fs.existsSync
  workingDir = normal(workingDir)
  return extras(home, added)
    .filter(m => exists(m.src))
    .filter(m => (m.src == workingDir) ? 0 : 1)
    .map(m => ({ path: m.src,
                 label: labelFor(home, m.src),
                 ro: m.ro,
                 value: m.value }))
}

// The renderer's Util.mountPaths rule: candidates whose start value is not 0.
export
function defaultSelection
(candidates)
{
  return candidates.filter(c => c.value == null || c.value).map(c => c.path)
}

function picked
(selected, m)
{
  if (selected == null)
    return m.value
  return selected.includes(m.src)
}

export
function references
(selected, workingDir, home, exists, added)
{
  let refs

  home = resolveHome(home)
  exists = exists || Fs.existsSync
  workingDir = normal(workingDir)
  refs = {}
  extras(home, added)
    .filter(m => exists(m.src))
    .filter(m => (m.src == workingDir) ? 0 : 1)
    .filter(m => picked(selected, m))
    .forEach(m => {
               refs[refName(home, m.src)] = { path: m.src,
                                              description: m.ro
                                                ? 'Read-only directory mounted into the agent container for this session.'
                                                : 'Writable directory mounted into the agent container for this session.' }
             })
  return refs
}

export
function mountList
(workingDir, dataDir, authPath, selected, home, exists, worktreeDir, added)
{
  let list

  home = resolveHome(home)
  exists = exists || Fs.existsSync
  workingDir = normal(workingDir)
  list = [ { src: workingDir } ]
  list.push(...extras(home, added)
    .filter(m => exists(m.src))
    .filter(m => (m.src == workingDir) ? 0 : 1)
    .filter(m => picked(selected, m)))
  list.push(...infra(home, dataDir, authPath, exists, worktreeDir, workingDir))
  return list.map(m => {
                   let dest, ro

                   dest = m.dest || m.src
                   ro = m.ro ? 1 : 0
                   return { src: m.src,
                            dest,
                            ro,
                            arg: argFor(m) }
                 })
}

export
function argList
(workingDir, dataDir, authPath, selected, home, exists, worktreeDir, added)
{
  return mountList(workingDir, dataDir, authPath, selected, home, exists, worktreeDir, added)
    .flatMap(m => [ '-v', m.arg ])
}

function usage
()
{
  return `usage: trich-mounts <candidates|references|mounts|args> [options]

Per-buffer mount candidates and selections mirroring Electron Bred.

commands:
  candidates          candidate dirs plus default selection (default)
  references          opencode references for --selected
  mounts              structured mounts plus docker -v args
  args                docker -v arg tokens only

options:
  --cwd DIR           working directory (required; absolute or ~/)
  --home DIR          home directory (default: $HOME)
  --data-dir DIR      private data dir (default: Electron code-data path)
  --auth-path PATH    auth mount path; never read (default: ~/.local/share/opencode/auth.json)
  --worktree-dir DIR  worktree dir mounted rw at the same path
  --selected VALUE    JSON array, null, or file containing JSON
  --extra-json JSON   extra entries JSON array (repeatable)
  --extra-file FILE   JSON file with extra entries (repeatable)
  --extra VALUE       JSON array or JSON file (repeatable; alias)
  --json              stable JSON output (schema ${SCHEMA})
  --help, -h          show this help

TRICH_MOUNTS_EXTRA (JSON) supplies extras when no extra flag is given.
Input files must be regular, owned, non-symlink, non-hardlinked files.
Auth/config file contents are never read; errors exit 2.
`
}

function parseArgs
(argv)
{
  const opts = {
    command: null,
    json: 0,
    help: 0,
    work: null,
    home: null,
    dataDir: null,
    authPath: null,
    worktreeDir: null,
    selectedSpec: null,
    extraSources: [],
  }
  const commands = [ 'candidates', 'references', 'mounts', 'args' ]
  const need = (i, arg) => {
    if (i + 1 >= argv.length)
      throw new CliError('missing value for ' + arg, 2)
    return argv[ i + 1 ]
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[ i ]

    if (arg == '--help' || arg == '-h') {
      opts.help = 1
      continue
    }
    if (arg == '--json') {
      opts.json = 1
      continue
    }
    if (arg == '--cwd') {
      opts.work = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--home') {
      opts.home = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--data-dir') {
      opts.dataDir = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--auth-path') {
      opts.authPath = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--worktree-dir') {
      opts.worktreeDir = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--selected') {
      opts.selectedSpec = { kind: 'auto', value: need(i, arg) }
      i += 1
      continue
    }
    if (arg == '--selected-file') {
      opts.selectedSpec = { kind: 'file', value: need(i, arg) }
      i += 1
      continue
    }
    if (arg == '--extra-json' || arg == '--extras-json') {
      opts.extraSources.push({ kind: 'json', value: need(i, arg) })
      i += 1
      continue
    }
    if (arg == '--extra-file' || arg == '--extras-file') {
      opts.extraSources.push({ kind: 'file', value: need(i, arg) })
      i += 1
      continue
    }
    if (arg == '--extra' || arg == '--extras') {
      opts.extraSources.push({ kind: 'auto', value: need(i, arg) })
      i += 1
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    if (opts.command != null)
      throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
    if (arg == 'help') {
      opts.help = 1
      continue
    }
    if (commands.includes(arg) == false)
      throw new CliError('unknown command: ' + arg + ' (see --help)', 2)
    opts.command = arg
  }
  if (opts.command == null)
    opts.command = 'candidates'
  return opts
}

function currentUid
()
{
  return Process.geteuid ? Process.geteuid() : Process.getuid()
}

function modeOct
(mode)
{
  return '0o' + (mode & 0o7777).toString(8).padStart(4, '0')
}

function unsafeMode
(mode)
{
  return (mode & 0o022) != 0 || (mode & 0o7000) != 0
}

function authIdentity
(path)
{
  if (path == null)
    return null
  try {
    const st = Fs.statSync(path)

    return { dev: st.dev, ino: st.ino }
  }
  catch {
  }
  try {
    const st = Fs.lstatSync(path)

    return { dev: st.dev, ino: st.ino }
  }
  catch {
    return null
  }
}

function hasUnsafeChars
(text)
{
  return /[\u0000-\u001f\u007f]/.test(text)
}

function validateMountPath
(raw, label, home)
{
  let p

  if (typeof raw != 'string' || raw.length == 0)
    throw new CliError(label + ': path must be a non-empty string', 2)
  if (raw.length > MAX_MOUNT_PATH_BYTES)
    throw new CliError(label + ': path is too long', 2)
  p = expandTilde(raw, home)
  if (hasUnsafeChars(p))
    throw new CliError(label + ': path contains control characters', 2)
  if (p.includes(':'))
    throw new CliError(label + ": path contains ':' which is unsafe in docker -v mount arguments", 2)
  if (p.startsWith('/') == false)
    throw new CliError(label + ': path must be absolute or start with ~/', 2)
  if (p.split('/').includes('..'))
    throw new CliError(label + ': path must not contain ".." segments', 2)
  p = normal(p)
  if (p.length == 0 || p == '/')
    throw new CliError(label + ': path cannot be the filesystem root', 2)
  return p
}

function resolveInputPath
(raw, label, home)
{
  let p

  if (typeof raw != 'string' || raw.length == 0)
    throw new CliError(label + ': path must be a non-empty string', 2)
  p = expandTilde(raw, home)
  if (hasUnsafeChars(p))
    throw new CliError(label + ': path contains control characters', 2)
  return Path.resolve(Process.cwd(), p)
}

function readInputFile
(path, label, forbiddenAuth)
{
  let fd, pre, fst, buf, total

  if (forbiddenAuth != null && Path.resolve(path) == Path.resolve(forbiddenAuth))
    throw new CliError(label + ': refusing to read auth path', 2)
  try {
    pre = Fs.lstatSync(path)
  }
  catch (err) {
    throw new CliError(label + ': cannot read ' + path + ' (' + String(err.code || 'error') + ')', 2)
  }
  if (pre.isSymbolicLink())
    throw new CliError(label + ': refusing symlink input: ' + path, 2)
  if (pre.isFile() == false)
    throw new CliError(label + ': not a regular file: ' + path, 2)
  if (pre.uid != currentUid())
    throw new CliError(label + ': not owned by current user: ' + path, 2)
  if (unsafeMode(pre.mode))
    throw new CliError(label + ': unsafe file mode ' + modeOct(pre.mode) + ': ' + path, 2)
  if (pre.size > MAX_INPUT_BYTES)
    throw new CliError(label + ': file too large (> ' + MAX_INPUT_BYTES + ' bytes): ' + path, 2)
  {
    const aid = authIdentity(forbiddenAuth)

    if (aid != null && pre.dev == aid.dev && pre.ino == aid.ino)
      throw new CliError(label + ': refusing to read auth path', 2)
  }
  try {
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
  }
  catch (err) {
    if (err.code == 'ELOOP')
      throw new CliError(label + ': refusing symlink input: ' + path, 2)
    throw new CliError(label + ': cannot read ' + path + ' (' + String(err.code || 'error') + ')', 2)
  }
  try {
    fst = Fs.fstatSync(fd)
    if ((fst.mode & Fs.constants.S_IFMT) != Fs.constants.S_IFREG || fst.isFile() == false)
      throw new CliError(label + ': not a regular file: ' + path, 2)
    if (pre.dev != fst.dev || pre.ino != fst.ino)
      throw new CliError(label + ': file changed during validation: ' + path, 2)
    if (fst.uid != currentUid())
      throw new CliError(label + ': not owned by current user: ' + path, 2)
    if (unsafeMode(fst.mode))
      throw new CliError(label + ': unsafe file mode ' + modeOct(fst.mode) + ': ' + path, 2)
    if (fst.nlink > 1)
      throw new CliError(label + ': refusing hardlinked input file: ' + path, 2)
    if (fst.size > MAX_INPUT_BYTES)
      throw new CliError(label + ': file too large (> ' + MAX_INPUT_BYTES + ' bytes): ' + path, 2)
    if (forbiddenAuth != null) {
      const aid = authIdentity(forbiddenAuth)

      if (Path.resolve(path) == Path.resolve(forbiddenAuth)
          || (aid != null && fst.dev == aid.dev && fst.ino == aid.ino))
        throw new CliError(label + ': refusing to read auth path', 2)
    }
    buf = Buffer.alloc(MAX_INPUT_BYTES + 1)
    total = 0
    while (total <= MAX_INPUT_BYTES) {
      const n = Fs.readSync(fd, buf, total, buf.length - total, null)

      if (n <= 0)
        break
      total += n
    }
    if (total > MAX_INPUT_BYTES)
      throw new CliError(label + ': file too large (> ' + MAX_INPUT_BYTES + ' bytes): ' + path, 2)
    const data = buf.subarray(0, total)

    if (data.includes(0))
      throw new CliError(label + ': refusing binary input: ' + path, 2)
    try {
      return new TextDecoder('utf-8', { fatal: true }).decode(data)
    }
    catch {
      throw new CliError(label + ': file is not valid UTF-8: ' + path, 2)
    }
  }
  finally {
    Fs.closeSync(fd)
  }
}

function parseJson
(text, source, allowNull)
{
  let parsed

  try {
    parsed = JSON.parse(text)
  }
  catch {
    throw new CliError('invalid JSON in ' + source, 2)
  }
  if (parsed == null) {
    if (allowNull)
      return null
    throw new CliError(source + ' must be a JSON array', 2)
  }
  if (Array.isArray(parsed) == false)
    throw new CliError(source + ' must be a JSON array', 2)
  return parsed
}

function normalizeMountFlag
(value, label)
{
  if (typeof value == 'boolean')
    return value ? 1 : 0
  if (typeof value == 'number' && (value == 0 || value == 1))
    return value == 0 ? 0 : 1
  throw new CliError(label + ': expected 0/1 or boolean', 2)
}

function validateExtras
(entries, source, home)
{
  if (Array.isArray(entries) == false)
    throw new CliError(source + ' must be a JSON array', 2)
  if (entries.length > MAX_EXTRA_ENTRIES)
    throw new CliError(source + ': too many entries (max ' + MAX_EXTRA_ENTRIES + ')', 2)
  const out = []

  for (let i = 0; i < entries.length; i++) {
    const item = entries[ i ]
    const label = source + '[' + i + ']'

    if (typeof item == 'string') {
      out.push(validateMountPath(item, label, home))
      continue
    }
    if (item && typeof item == 'object' && Array.isArray(item) == false
        && typeof item.path == 'string') {
      const copy = { path: validateMountPath(item.path, label + '.path', home) }

      if (Object.prototype.hasOwnProperty.call(item, 'ro'))
        copy.ro = normalizeMountFlag(item.ro, label + '.ro')
      if (Object.prototype.hasOwnProperty.call(item, 'value'))
        copy.value = normalizeMountFlag(item.value, label + '.value')
      out.push(copy)
      continue
    }
    throw new CliError(label + ': expected path string or object with string path', 2)
  }
  return out
}

function loadExtras
(opts, home, authPath)
{
  const all = []

  if (opts.extraSources.length > 0) {
    for (const src of opts.extraSources) {
      let entries, source

      if (src.kind == 'json') {
        source = '--extra-json'
        entries = parseJson(src.value, source, false)
      }
      else if (src.kind == 'auto' && src.value.trim().startsWith('[')) {
        source = '--extra'
        entries = parseJson(src.value, source, false)
      }
      else if (src.kind == 'file' || src.kind == 'auto') {
        const label = src.kind == 'file' ? '--extra-file' : '--extra'
        const path = resolveInputPath(src.value, label, home)
        const text = readInputFile(path, label, authPath)

        source = label + ' ' + path
        entries = parseJson(text, source, false)
      }
      all.push(...validateExtras(entries, source, home))
    }
  }
  else if ((Process.env.TRICH_MOUNTS_EXTRA || '').trim().length > 0) {
    const entries = parseJson(Process.env.TRICH_MOUNTS_EXTRA, 'TRICH_MOUNTS_EXTRA', false)

    all.push(...validateExtras(entries, 'TRICH_MOUNTS_EXTRA', home))
  }
  return all
}

function loadSelected
(spec, home, authPath)
{
  if (spec == null)
    return null
  let parsed, source

  if (spec.kind == 'file') {
    const path = resolveInputPath(spec.value, '--selected-file', home)
    const text = readInputFile(path, '--selected-file', authPath)

    source = '--selected-file ' + path
    parsed = parseJson(text, source, true)
  }
  else if (spec.value.trim() == 'null') {
    return null
  }
  else if (spec.value.trim().startsWith('[')) {
    source = '--selected'
    parsed = parseJson(spec.value, source, false)
  }
  else {
    const path = resolveInputPath(spec.value, '--selected', home)
    const text = readInputFile(path, '--selected', authPath)

    source = '--selected ' + path
    parsed = parseJson(text, source, true)
  }
  if (parsed == null)
    return null
  const out = []

  for (let i = 0; i < parsed.length; i++) {
    if (typeof parsed[ i ] != 'string')
      throw new CliError('--selected[' + i + ']: path must be a string', 2)
    out.push(validateMountPath(parsed[ i ], '--selected[' + i + ']', home))
  }
  return out
}

function defaultDataDir
(workingDir, home)
{
  const versionFile = Path.resolve(HERE, '..', 'docker', 'opencode', 'opencode-version.json')
  let version

  try {
    const data = JSON.parse(Fs.readFileSync(versionFile, 'utf8'))

    if (typeof data.version == 'string' && data.version.length > 0)
      version = data.version
  }
  catch {
  }
  if (version == null)
    throw new CliError('missing --data-dir and cannot resolve OpenCode version from ' +
                       versionFile, 2)
  return validateMountPath(home + '/.local/state/trich/code-data-' + version + workingDir,
                           '--data-dir default', home)
}

function compute
(opts)
{
  const baseHome = Process.env.HOME || containerHome()
  const homeLabel = opts.home != null ? '--home' : 'HOME'
  const homeRaw = opts.home != null ? opts.home : baseHome
  const home = validateMountPath(homeRaw, homeLabel, baseHome)

  if (opts.work == null)
    throw new CliError('missing --cwd DIR', 2)
  const workingDir = validateMountPath(opts.work, '--cwd', home)
  const authPath = opts.authPath != null
                     ? validateMountPath(opts.authPath, '--auth-path', home)
                     : validateMountPath(home + '/.local/share/opencode/auth.json',
                                         '--auth-path default', home)
  const worktreeDir = opts.worktreeDir != null
                        ? validateMountPath(opts.worktreeDir, '--worktree-dir', home)
                        : null
  const added = loadExtras(opts, home, authPath)
  const selected = loadSelected(opts.selectedSpec, home, authPath)

  if (opts.command == 'candidates') {
    const candidates = candidateList(workingDir, home, Fs.existsSync, added)

    return { schema: SCHEMA,
             command: 'candidates',
             home,
             workingDir,
             candidates,
             defaultSelection: defaultSelection(candidates) }
  }
  if (opts.command == 'references') {
    const refs = references(selected, workingDir, home, Fs.existsSync, added)

    return { schema: SCHEMA,
             command: 'references',
             home,
             workingDir,
             selected,
             references: refs }
  }
  const dataDir = opts.dataDir != null
                    ? validateMountPath(opts.dataDir, '--data-dir', home)
                    : defaultDataDir(workingDir, home)
  const mounts = mountList(workingDir, dataDir, authPath, selected, home,
                           Fs.existsSync, worktreeDir, added)
  const args = mounts.flatMap(m => [ '-v', m.arg ])

  return { schema: SCHEMA,
           command: opts.command,
           home,
           workingDir,
           dataDir,
           authPath,
           worktreeDir,
           selected,
           mounts,
           args }
}

function clean
(value)
{
  return String(value).replace(/[\u0000-\u001f\u007f]/g, ' ')
}

function renderCandidates
(result)
{
  const lines = []

  for (const c of result.candidates)
    lines.push('candidate ' + clean(c.path) + ' label=' + clean(c.label)
               + ' ro=' + String(c.ro) + ' value=' + String(c.value))
  for (const p of result.defaultSelection)
    lines.push('default ' + clean(p))
  return lines.length ? lines.join('\n') + '\n' : ''
}

function renderReferences
(result)
{
  const lines = []
  const names = Object.keys(result.references)

  for (const name of names) {
    const ref = result.references[ name ]

    lines.push('reference ' + clean(name) + ' ' + clean(ref.path)
               + ' ' + (ref.description.startsWith('Read-only') ? 'read-only' : 'writable'))
  }
  return lines.length ? lines.join('\n') + '\n' : 'no references\n'
}

function renderMounts
(result)
{
  const lines = []

  for (const m of result.mounts)
    lines.push('mount ' + clean(m.src) + ' -> ' + clean(m.dest) + ' ro=' + String(m.ro))
  return lines.join('\n') + '\n'
}

function renderArgs
(result)
{
  return result.args.map(line => clean(line) + '\n').join('')
}

function render
(result, json)
{
  if (json)
    return JSON.stringify(result, null, 2) + '\n'
  if (result.command == 'candidates')
    return renderCandidates(result)
  if (result.command == 'references')
    return renderReferences(result)
  if (result.command == 'mounts')
    return renderMounts(result)
  return renderArgs(result)
}

function main
()
{
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (err) {
    Process.stderr.write('trich-mounts: ' + (err?.message || String(err)) + '\n')
    Process.exitCode = err instanceof CliError ? err.code : 2
    return
  }
  if (opts.help) {
    Process.stdout.write(usage())
    return
  }
  try {
    const result = compute(opts)

    Process.stdout.write(render(result, opts.json))
  }
  catch (err) {
    Process.stderr.write('trich-mounts: ' + (err?.message || String(err)) + '\n')
    Process.exitCode = err instanceof CliError ? err.code : 1
  }
}

if (Process.argv[ 1 ] != null) {
  let invoked = false

  try {
    invoked = Fs.realpathSync(Process.argv[ 1 ]) == SELF
  }
  catch {
    invoked = Path.resolve(Process.argv[ 1 ]) == SELF
  }
  if (invoked)
    main()
}
