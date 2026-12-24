#!/usr/bin/env node

// Read-only host inventory for trich contexts/runtimes.
// Standard library only: scans bounded runtime directories, reports state and
// metadata, and never reads or prints capability token contents.

import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'

const HERE = Path.dirname(Fs.realpathSync(fileURLToPath(import.meta.url)))
const ROOT = Path.resolve(HERE, '..')
const DEFAULT_SCAN_ROOT = Path.join(ROOT, 'out')
const SCHEMA = 'trich-contexts/v1'
const O_NOFOLLOW = Fs.constants.O_NOFOLLOW || 0
const MARKERS = [ 'context.sock', 'service.pid', 'service.argv', 'restore.json', 'service.log' ]
const ARTIFACTS = [ 'context.sock', 'service.pid', 'service.argv', 'restore.json', 'service.log', 'token' ]
const MAX_DEPTH = 3
const MAX_ENTRIES = 4096
const MAX_ARGV_BYTES = 64 * 1024
const MAX_PID_BYTES = 64
const MAX_METADATA_BYTES = 64 * 1024
const MAX_MANAGED_BYTES = 1024 * 1024
const MAX_BUFFERS = 256
const MAX_MOUNTS = 256
const MAX_MANAGED_ISSUES = 8
const SOCKET_TIMEOUT_MS = 250
const PROFILE_CONFIG_FILE = 'profile-config.json'
const MOUNTS_EXTRA_FILE = 'opencode-mounts-extra.json'
const MANAGED_FILES = [ PROFILE_CONFIG_FILE, MOUNTS_EXTRA_FILE ]
const PROFILE_CONFIG_SCHEMA = 'trich-init/v1'
const PROFILE_NAME_RE = /^[A-Z][a-z]+$/
const CONTAINER_AUTH_PATH = '/home/matt/.local/share/opencode/auth.json'
const BUFFER_ID_RE = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/
const CONTAINER_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/
const CONTAINER_ID_RE = /^[A-Za-z0-9_.:-]{1,128}$/
const BUFFER_SCHEMA_RE = /^trich-opencode-buffer\/v[0-9]+$/

class CliError extends Error
{
  constructor(message, code = 1)
  {
    super(message)
    this.code = code
  }
}

function usage
()
{
  return `usage: trich-contexts [options]

Read-only inventory of trich context/runtime directories. Never starts,
stops, or signals anything, and never reads or prints token, password, or auth
file contents. Per-runtime managed files RUNTIME/${PROFILE_CONFIG_FILE} and
RUNTIME/${MOUNTS_EXTRA_FILE} are inspected with bounded metadata-only reads:
presence/mode/owner/symlink/unsafe flags plus safe counts (profile name and
init/effective counts; mount count/valid/disabled/read-only). Option, mount
entry, and credential values are never read into output. Per-runtime opencode
metadata under RUNTIME/opencode (per-buffer buffers/<id>/server.json and legacy
server.json) is inspected with bounded safe reads; malformed entries are
reported invalid without failing the scan. Additive opencode summary fields
report sanitized mount counts and privacy flags (selected mounts, read-only
counts, auth mount ro/deny only when present in metadata, bounded container
names/ids). URLs with credentials or non-loopback hosts are omitted.

options:
  --root DIR       scan root (repeatable; default: ${DEFAULT_SCAN_ROOT})
  --runtime DIR    inspect one runtime directory instead of scanning roots
  --live           show only live runtimes
  --json           print stable JSON (schema ${SCHEMA}; additive profileConfig,
                   mountsConfig, and opencode mount/privacy summary fields)
  --help, -h       show this help

--root and --runtime are mutually exclusive. A nonexistent root is an empty
successful scan (exit 0). Exit codes: 0 scan succeeded (even empty), 1 fatal
path error, 2 invalid arguments.
`
}

function parseArgs
(argv)
{
  const opts = {
    roots: [],
    runtime: null,
    live: 0,
    json: 0,
    help: 0,
  }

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
    if (arg == '--live') {
      opts.live = 1
      continue
    }
    if (arg == '--root') {
      opts.roots.push(Path.resolve(Process.cwd(), need(i, arg)))
      i += 1
      continue
    }
    if (arg == '--runtime') {
      if (opts.runtime != null)
        throw new CliError('--runtime may only be given once', 2)
      opts.runtime = Path.resolve(Process.cwd(), need(i, arg))
      i += 1
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
  }
  if (opts.runtime != null && opts.roots.length > 0)
    throw new CliError('--root and --runtime are mutually exclusive', 2)
  if (opts.runtime == null && opts.roots.length == 0)
    opts.roots.push(DEFAULT_SCAN_ROOT)
  return opts
}

function lstatSafe
(path)
{
  try {
    return Fs.lstatSync(path)
  }
  catch (err) {
    if (err.code == 'ENOENT' || err.code == 'ENOTDIR')
      return null
    throw err
  }
}

function modeString
(st)
{
  return (st.mode & 0o7777).toString(8).padStart(4, '0')
}

function mtimeString
(st)
{
  return new Date(st.mtimeMs).toISOString()
}

function emptyMeta
(path)
{
  return {
    path,
    exists: false,
    regular: false,
    bytes: null,
    mtime: null,
    mode: null,
  }
}

function metaFromStat
(path, st)
{
  if (st == null)
    return emptyMeta(path)
  return {
    path,
    exists: true,
    regular: st.isFile(),
    bytes: st.size,
    mtime: mtimeString(st),
    mode: modeString(st),
  }
}

function tokenMetaFromStat
(path, st)
{
  if (st == null)
    return { path, exists: false, regular: false, mode: null }
  return {
    path,
    exists: true,
    regular: st.isFile(),
    mode: modeString(st),
  }
}

function baseRuntime
(runtimePath)
{
  return {
    path: runtimePath,
    state: 'invalid',
    invalidReasons: [],
    pid: null,
    pidVerified: false,
    pidNote: 'absent',
    work: null,
    contextId: null,
    restore: emptyMeta(Path.join(runtimePath, 'restore.json')),
    log: emptyMeta(Path.join(runtimePath, 'service.log')),
    token: { path: Path.join(runtimePath, 'token'), exists: false, regular: false, mode: null },
    adapter: 'none',
    opencodeUrl: null,
    opencodeTokenEnv: null,
    fixture: null,
    profileConfig: emptyManagedProfileConfig(runtimePath),
    mountsConfig: emptyManagedMountsConfig(runtimePath),
    opencode: emptyOpencode(runtimePath),
  }
}

function invalidCandidate
(path, kind)
{
  const result = baseRuntime(path)

  if (kind == 'symlink')
    result.invalidReasons.push('symlink entry not followed')
  else if (kind == 'unowned')
    result.invalidReasons.push('directory is not owned by current user')
  else
    result.invalidReasons.push('invalid runtime entry')
  return result
}

function readRegularFileBounded
(path, maxBytes)
{
  let fd = null

  try {
    const st = Fs.lstatSync(path)

    if (st.isSymbolicLink() || st.isFile() == false)
      return { ok: false, reason: 'path is not a regular file' }
    if (st.uid != Process.geteuid())
      return { ok: false, reason: 'file is not owned by current user' }
    if (st.size > maxBytes)
      return { ok: false, reason: 'file is too large (' + String(st.size) + ' bytes)' }
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW)
    const fst = Fs.fstatSync(fd)

    if (fst.isFile() == false || fst.uid != Process.geteuid())
      return { ok: false, reason: 'file changed or is not a regular owned file' }
    if (fst.size > maxBytes)
      return { ok: false, reason: 'file is too large (' + String(fst.size) + ' bytes)' }
    const buf = Buffer.alloc(fst.size)
    let total = 0

    while (total < fst.size) {
      const n = Fs.readSync(fd, buf, total, fst.size - total, null)

      if (n <= 0)
        break
      total += n
    }
    return { ok: true, text: buf.subarray(0, total).toString('utf8') }
  }
  catch (err) {
    if (err.code == 'ELOOP')
      return { ok: false, reason: 'path is a symlink' }
    return { ok: false, reason: 'cannot read file safely (' + String(err.code || err.message) + ')' }
  }
  finally {
    if (fd != null)
      Fs.closeSync(fd)
  }
}

function parseArgvText
(text)
{
  const trimmed = text.trim()

  if (trimmed.length == 0)
    return { ok: false, reason: 'empty argv file' }
  let parsed

  try {
    parsed = JSON.parse(trimmed)
  }
  catch {
    return { ok: false, reason: 'invalid JSON' }
  }
  if (Array.isArray(parsed) == false || parsed.every(x => typeof x == 'string') == false)
    return { ok: false, reason: 'expected a JSON array of strings' }
  return { ok: true, args: parsed }
}

function findArgValue
(args, flag)
{
  for (let i = 0; i + 1 < args.length; i++)
    if (args[ i ] == flag)
      return args[ i + 1 ]
  return null
}

function readProcCmdline
(pid)
{
  let fd = null

  try {
    fd = Fs.openSync('/proc/' + String(pid) + '/cmdline', Fs.constants.O_RDONLY)
    const chunks = []
    const buf = Buffer.alloc(1024)
    let total = 0

    while (total < MAX_ARGV_BYTES) {
      const n = Fs.readSync(fd, buf, 0, buf.length, null)

      if (n <= 0)
        break
      chunks.push(Buffer.from(buf.subarray(0, n)))
      total += n
    }
    if (total == 0)
      return null
    const raw = Buffer.concat(chunks).subarray(0, MAX_ARGV_BYTES).toString('utf8')

    return raw.split('\0').filter(s => s.length > 0)
  }
  catch {
    return null
  }
  finally {
    if (fd != null)
      Fs.closeSync(fd)
  }
}

function procAlive
(pid)
{
  try {
    Process.kill(pid, 0)
  }
  catch (err) {
    return err.code == 'EPERM' ? true : false
  }
  try {
    const stat = Fs.readFileSync('/proc/' + String(pid) + '/stat', 'utf8')
    const close = stat.lastIndexOf(')')

    if (close >= 0) {
      const state = stat.slice(close + 1).trim().split(/\s+/)[ 0 ]

      if (state == 'Z' || state == 'X')
        return false
    }
  }
  catch {
  }
  return true
}

function verifyServicePid
(pid, runtime, socket)
{
  if (procAlive(pid) == false)
    return { ok: false, why: 'process is not running' }
  const args = readProcCmdline(pid)

  if (args == null || args.length == 0)
    return { ok: false, why: 'process has no readable cmdline' }
  const exe = Path.basename(args[ 0 ])

  if (exe != 'trich-service')
    return { ok: false, why: 'process is not trich-service (' + exe + ')' }
  const transport = findArgValue(args, '--service') || findArgValue(args, '--protocol')

  if (transport != 'socket')
    return { ok: false, why: 'process is not a socket context service' }
  const rt = findArgValue(args, '--runtime-dir')
  const sock = findArgValue(args, '--socket')
  const matchRt = rt != null && Path.resolve(rt) == Path.resolve(runtime)
  const matchSock = sock != null && Path.resolve(sock) == Path.resolve(socket)

  if (matchRt == false && matchSock == false)
    return { ok: false, why: 'process runtime does not match ' + runtime }
  return { ok: true, args }
}

function connectable
(socket, timeoutMs)
{
  return new Promise(resolve => {
    let done = 0
    let timer
    let s

    const finish = (ok) => {
      if (done)
        return
      done = 1
      clearTimeout(timer)
      if (s != null)
        s.destroy()
      resolve(ok)
    }

    try {
      s = Net.createConnection({ path: socket })
      timer = setTimeout(() => finish(false), timeoutMs)
      s.once('connect', () => finish(true))
      s.once('error', () => finish(false))
    }
    catch {
      finish(false)
    }
  })
}

function redactUrl
(raw)
{
  if (raw == null)
    return null
  const text = String(raw)

  if (text.length == 0)
    return text
  try {
    const u = new URL(text)

    if (u.username.length > 0 || u.password.length > 0) {
      u.username = 'redacted'
      u.password = ''
      return u.href
    }
    return text
  }
  catch {
    return text.replace(/^([A-Za-z][A-Za-z0-9+.-]*:\/\/)[^/?#]*@/, '$1redacted@')
               .replace(/^(\/\/)[^/?#]*@/, '$1redacted@')
  }
}

function safeErrCode
(err)
{
  if (err != null && typeof err.code == 'string' && /^[A-Za-z0-9_]+$/.test(err.code))
    return err.code
  return 'error'
}

function addManagedIssue
(issues, message)
{
  if (issues.length < MAX_MANAGED_ISSUES)
    issues.push(message)
  else if (issues.length == MAX_MANAGED_ISSUES)
    issues.push('additional issues omitted')
}

function managedBase
(runtimePath, name)
{
  return {
    path: Path.join(runtimePath, name),
    exists: false,
    regular: false,
    bytes: null,
    mtime: null,
    mode: null,
    owned: false,
    symlink: false,
    unsafe: false,
    state: 'absent',
    issues: [],
  }
}

function emptyManagedProfileConfig
(runtimePath)
{
  return Object.assign(managedBase(runtimePath, PROFILE_CONFIG_FILE), {
    schema: null,
    profile: null,
    counts: null,
  })
}

function emptyManagedMountsConfig
(runtimePath)
{
  return Object.assign(managedBase(runtimePath, MOUNTS_EXTRA_FILE), {
    count: null,
    valid: null,
    invalid: null,
    disabled: null,
    readOnly: null,
  })
}

function inspectManagedMeta
(runtimePath, name, out)
{
  let st

  try {
    st = lstatSafe(Path.join(runtimePath, name))
  }
  catch (err) {
    out.state = 'unavailable'
    out.unsafe = true
    addManagedIssue(out.issues, name + ' is not accessible (' + safeErrCode(err) + ')')
    return { ok: false, st: null }
  }
  if (st == null)
    return { ok: false, st: null }
  out.exists = true
  out.regular = st.isFile()
  out.bytes = st.size
  out.mtime = mtimeString(st)
  out.mode = modeString(st)
  out.owned = st.uid == Process.geteuid()
  out.symlink = st.isSymbolicLink()
  if (out.symlink) {
    out.unsafe = true
    out.state = 'unsafe'
    addManagedIssue(out.issues, name + ' path is a symlink')
    return { ok: false, st }
  }
  if (out.regular == false) {
    out.unsafe = true
    out.state = 'unsafe'
    addManagedIssue(out.issues, name + ' is not a regular file')
    return { ok: false, st }
  }
  if (out.owned == false) {
    out.unsafe = true
    out.state = 'unsafe'
    addManagedIssue(out.issues, name + ' is not owned by current user')
    return { ok: false, st }
  }
  if ((st.mode & 0o077) != 0 || (st.mode & 0o7000) != 0) {
    out.unsafe = true
    out.state = 'unsafe'
    addManagedIssue(out.issues, name + ' permissions are unsafe (got ' + out.mode + ')')
    return { ok: false, st }
  }
  if (st.size > MAX_MANAGED_BYTES) {
    out.state = 'invalid'
    addManagedIssue(out.issues, name + ' is too large (' + String(st.size) + ' bytes)')
    return { ok: false, st }
  }
  return { ok: true, st }
}

function readManagedJsonText
(path, expectedSt)
{
  let fd = null

  try {
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW)
    const fst = Fs.fstatSync(fd)

    if (fst.isFile() == false || fst.uid != Process.geteuid()
        || fst.dev != expectedSt.dev || fst.ino != expectedSt.ino
        || (fst.mode & 0o077) != 0 || (fst.mode & 0o7000) != 0
        || fst.size > MAX_MANAGED_BYTES)
      return { ok: false, unsafe: true, reason: 'changed or unsafe while reading' }
    const buf = Buffer.alloc(Number(fst.size))
    let total = 0

    while (total < buf.length) {
      const n = Fs.readSync(fd, buf, total, buf.length - total, null)

      if (n <= 0)
        break
      total += n
    }
    if (total != buf.length)
      return { ok: false, unsafe: true, reason: 'short read' }
    return { ok: true, text: buf.toString('utf8') }
  }
  catch (err) {
    if (err.code == 'ELOOP')
      return { ok: false, unsafe: true, reason: 'path is a symlink' }
    return { ok: false, unsafe: false, reason: 'cannot read file safely (' + safeErrCode(err) + ')' }
  }
  finally {
    if (fd != null)
      Fs.closeSync(fd)
  }
}

function inspectProfileConfig
(runtimePath)
{
  const out = emptyManagedProfileConfig(runtimePath)
  const meta = inspectManagedMeta(runtimePath, PROFILE_CONFIG_FILE, out)

  if (meta.ok == false)
    return out
  const rd = readManagedJsonText(out.path, meta.st)

  if (rd.ok == false) {
    out.state = rd.unsafe ? 'unsafe' : 'invalid'
    if (rd.unsafe)
      out.unsafe = true
    addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ': ' + rd.reason)
    return out
  }
  let raw

  try {
    raw = JSON.parse(rd.text)
  }
  catch {
    out.state = 'corrupt'
    addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ' is not valid JSON')
    return out
  }
  if (raw == null || typeof raw != 'object' || Array.isArray(raw)) {
    out.state = 'corrupt'
    addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ': expected a JSON object')
    return out
  }
  if (raw.schema != PROFILE_CONFIG_SCHEMA) {
    out.state = 'corrupt'
    addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ': schema is invalid')
    return out
  }
  if (raw.options == null || typeof raw.options != 'object' || Array.isArray(raw.options)) {
    out.state = 'corrupt'
    addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ': options are invalid')
    return out
  }
  for (const field of [ 'commands', 'bindings', 'places', 'roots', 'warnings' ]) {
    if (Array.isArray(raw[ field ]) == false) {
      out.state = 'corrupt'
      addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ': ' + field + ' are invalid')
      return out
    }
  }
  let profile = null

  if (typeof raw.profile == 'string') {
    if (PROFILE_NAME_RE.test(raw.profile) && raw.profile.length <= 128)
      profile = raw.profile
    else {
      out.state = 'corrupt'
      addManagedIssue(out.issues, PROFILE_CONFIG_FILE + ': profile name is invalid')
      return out
    }
  }
  out.schema = PROFILE_CONFIG_SCHEMA
  out.profile = profile
  out.counts = {
    options: Object.keys(raw.options).length,
    commands: raw.commands.length,
    bindings: raw.bindings.length,
    places: raw.places.length,
    roots: raw.roots.length,
    warnings: raw.warnings.length,
  }
  out.state = 'ok'
  return out
}

function expandManagedMountPath
(raw)
{
  const home = Process.env.HOME || '/home/matt'

  if (raw == '~')
    return home
  if (raw.startsWith('~/'))
    return Path.join(home, raw.slice(2))
  return raw
}

function validManagedMountPath
(raw)
{
  if (typeof raw != 'string' || raw.length == 0 || raw.length > 4096)
    return false
  if (/[\u0000-\u001f\u007f]/.test(raw) || raw.includes(':'))
    return false
  const expanded = expandManagedMountPath(raw)

  if (expanded.startsWith('/') == false)
    return false
  if (/[\u0000-\u001f\u007f]/.test(expanded) || expanded.includes(':')
      || expanded.split('/').includes('..'))
    return false
  try {
    const resolved = Path.resolve(expanded)

    return resolved.length > 0 && resolved != '/'
  }
  catch {
    return false
  }
}

function normalizeManagedMountFlag
(value)
{
  if (typeof value == 'boolean')
    return value ? 1 : 0
  if (typeof value == 'number' && (value == 0 || value == 1))
    return value == 0 ? 0 : 1
  return null
}

function summarizeManagedMountConfig
(raw, out)
{
  if (Array.isArray(raw) == false) {
    out.state = 'invalid'
    addManagedIssue(out.issues, MOUNTS_EXTRA_FILE + ': expected a JSON array')
    return out
  }
  const max = MAX_MOUNTS
  let entries = raw

  if (raw.length > max) {
    addManagedIssue(out.issues, 'too many mount entries (max ' + String(max) + ')')
    entries = raw.slice(0, max)
  }
  let valid = 0
  let invalid = 0
  let disabled = 0
  let readOnly = 0

  for (let i = 0; i < entries.length; i++) {
    const entry = entries[ i ]
    let ok = true
    let entryRo = 0
    let entryDisabled = 0

    if (typeof entry == 'string') {
      ok = validManagedMountPath(entry)
    }
    else if (entry != null && typeof entry == 'object' && Array.isArray(entry) == false
             && typeof entry.path == 'string') {
      ok = validManagedMountPath(entry.path)
      if (ok && Object.prototype.hasOwnProperty.call(entry, 'ro')) {
        const ro = normalizeManagedMountFlag(entry.ro)

        if (ro == null)
          ok = false
        else
          entryRo = ro
      }
      if (ok && Object.prototype.hasOwnProperty.call(entry, 'value')) {
        const value = normalizeManagedMountFlag(entry.value)

        if (value == null)
          ok = false
        else
          entryDisabled = value == 0 ? 1 : 0
      }
    }
    else {
      ok = false
    }
    if (ok) {
      valid += 1
      disabled += entryDisabled
      readOnly += entryRo
    }
    else {
      invalid += 1
      addManagedIssue(out.issues, 'entry[' + String(i) + '] is invalid')
    }
  }
  if (raw.length > entries.length)
    invalid += raw.length - entries.length
  out.count = raw.length
  out.valid = valid
  out.invalid = invalid
  out.disabled = disabled
  out.readOnly = readOnly
  out.state = out.issues.length == 0 && invalid == 0 ? 'ok' : 'invalid'
  return out
}

function inspectMountsConfig
(runtimePath)
{
  const out = emptyManagedMountsConfig(runtimePath)
  const meta = inspectManagedMeta(runtimePath, MOUNTS_EXTRA_FILE, out)

  if (meta.ok == false)
    return out
  const rd = readManagedJsonText(out.path, meta.st)

  if (rd.ok == false) {
    out.state = rd.unsafe ? 'unsafe' : 'invalid'
    if (rd.unsafe)
      out.unsafe = true
    addManagedIssue(out.issues, MOUNTS_EXTRA_FILE + ': ' + rd.reason)
    return out
  }
  let raw

  try {
    raw = JSON.parse(rd.text)
  }
  catch {
    out.state = 'corrupt'
    addManagedIssue(out.issues, MOUNTS_EXTRA_FILE + ' is not valid JSON')
    return out
  }
  return summarizeManagedMountConfig(raw, out)
}

function emptyOpencode
(runtimePath)
{
  const dirPath = Path.join(runtimePath, 'opencode')

  return {
    path: dirPath,
    exists: false,
    regular: false,
    mode: null,
    owned: false,
    valid: true,
    invalidReasons: [],
    buffersDir: {
      path: Path.join(dirPath, 'buffers'),
      exists: false,
      regular: false,
      mode: null,
      owned: false,
      truncated: false,
    },
    buffers: [],
    legacy: null,
    summary: {
      buffers: 0,
      valid: 0,
      invalid: 0,
      legacy: 0,
      mounts: { selected: 0, total: 0, read_only: 0, writable: 0 },
      privacy: emptyPrivacySummary(),
    },
  }
}

function emptyPrivacy
()
{
  return {
    selected_mounts: 0,
    mounts: 0,
    read_only_mounts: 0,
    writable_mounts: 0,
    auth_path_present: false,
    auth_mount_ro: null,
    auth_mount_deny: null,
    container_name_bounded: false,
    container_id_bounded: false,
  }
}

function emptyPrivacySummary
()
{
  return {
    auth_path_present: 0,
    auth_mount_ro: 0,
    auth_mount_ro_false: 0,
    auth_mount_ro_unknown: 0,
    auth_mount_deny: 0,
    auth_mount_deny_false: 0,
    auth_mount_deny_unknown: 0,
    container_names: 0,
    container_ids: 0,
  }
}

function normalizePrivacyFlag
(value)
{
  if (value === true || value === 1)
    return true
  if (value === false || value === 0)
    return false
  return null
}

function extractAuthPrivacy
(parsed, safe, mounts)
{
  let ro = null
  let deny = null
  const take = (value, isRo) => {
    const flag = normalizePrivacyFlag(value)

    if (flag == null)
      return
    if (isRo) {
      if (ro == null)
        ro = flag
    }
    else if (deny == null) {
      deny = flag
    }
  }

  if (parsed != null && typeof parsed == 'object' && Array.isArray(parsed) == false) {
    take(parsed.auth_mount_ro, true)
    take(parsed.auth_mount_deny, false)
    take(parsed.auth_ro, true)
    take(parsed.auth_deny, false)
    const authMount = parsed.auth_mount

    if (authMount != null && typeof authMount == 'object' && Array.isArray(authMount) == false) {
      take(authMount.ro, true)
      take(authMount.deny, false)
    }
    for (const field of [ 'privacy', 'container_privacy' ]) {
      const block = parsed[ field ]

      if (block != null && typeof block == 'object' && Array.isArray(block) == false) {
        take(block.auth_mount_ro, true)
        take(block.auth_mount_deny, false)
        take(block.auth_ro, true)
        take(block.auth_deny, false)
      }
    }
    const perm = parsed.permission != null ? parsed.permission : parsed.permissions

    if (deny == null && perm != null && typeof perm == 'object' && Array.isArray(perm) == false) {
      const read = perm.read
      const edit = perm.edit

      if (read != null && edit != null && typeof read == 'object' && typeof edit == 'object'
          && Array.isArray(read) == false && Array.isArray(edit) == false) {
        const authPath = safe.auth_path != null ? safe.auth_path : CONTAINER_AUTH_PATH

        if (read[ authPath ] == 'deny' && edit[ authPath ] == 'deny')
          deny = true
        else if (Object.prototype.hasOwnProperty.call(read, authPath)
                 || Object.prototype.hasOwnProperty.call(edit, authPath))
          deny = false
      }
    }
  }
  if (ro == null && safe.auth_path != null) {
    const match = mounts.find(m => m.path == safe.auth_path)

    if (match != null)
      ro = match.ro == 1
  }
  return { ro, deny }
}

function buildPrivacy
(parsed, safe, mounts, selected)
{
  const privacy = emptyPrivacy()
  const auth = extractAuthPrivacy(parsed, safe, mounts)

  privacy.selected_mounts = selected.length
  privacy.mounts = mounts.length
  for (const m of mounts) {
    if (m.ro == 1)
      privacy.read_only_mounts += 1
    else
      privacy.writable_mounts += 1
  }
  privacy.auth_path_present = typeof safe.auth_path == 'string' && safe.auth_path.length > 0
  privacy.auth_mount_ro = auth.ro
  privacy.auth_mount_deny = auth.deny
  privacy.container_name_bounded = typeof safe.container == 'string'
                                         && safe.container.length <= 128
                                         && CONTAINER_NAME_RE.test(safe.container)
  privacy.container_id_bounded = typeof safe.container_id == 'string'
                                         && safe.container_id.length > 0
                                         && safe.container_id.length <= 128
                                         && CONTAINER_ID_RE.test(safe.container_id)
  return privacy
}

function emptyServerView
(path)
{
  return {
    path,
    exists: false,
    regular: false,
    bytes: null,
    mtime: null,
    mode: null,
    owned: false,
    valid: false,
    schema: null,
    url: null,
    port: null,
    pid: null,
    container: null,
    container_id: null,
    runtime: null,
    context: null,
    work: null,
    worktree: null,
    worktree_dir: null,
    data_dir: null,
    auth_path: null,
    home: null,
    image: null,
    version: null,
    buffer_id: null,
    workspace_id: null,
    password_file: null,
  }
}

function inspectServerFile
(path)
{
  const info = {
    path,
    exists: false,
    regular: false,
    bytes: null,
    mtime: null,
    mode: null,
    owned: false,
  }
  const reasons = []
  let st

  try {
    st = lstatSafe(path)
  }
  catch (err) {
    reasons.push('server.json is not accessible (' + String(err.code || err.message) + ')')
    return { info, parsed: null, reasons }
  }
  if (st == null) {
    reasons.push('server.json is missing')
    return { info, parsed: null, reasons }
  }
  info.exists = true
  info.regular = st.isFile()
  info.bytes = st.size
  info.mtime = mtimeString(st)
  info.mode = modeString(st)
  info.owned = st.uid == Process.geteuid()
  if (st.isSymbolicLink()) {
    reasons.push('server.json is a symlink')
    return { info, parsed: null, reasons }
  }
  if (st.isFile() == false) {
    reasons.push('server.json is not a regular file')
    return { info, parsed: null, reasons }
  }
  if (info.owned == false) {
    reasons.push('server.json is not owned by current user')
    return { info, parsed: null, reasons }
  }
  if ((st.mode & 0o077) != 0) {
    reasons.push('server.json permissions must not allow group/other access (got ' + info.mode + ')')
    return { info, parsed: null, reasons }
  }
  if (st.size > MAX_METADATA_BYTES) {
    reasons.push('server.json is too large (' + String(st.size) + ' bytes)')
    return { info, parsed: null, reasons }
  }
  const rd = readRegularFileBounded(path, MAX_METADATA_BYTES)

  if (rd.ok == false) {
    reasons.push('server.json: ' + (rd.reason || 'cannot read safely'))
    return { info, parsed: null, reasons }
  }
  let parsed

  try {
    parsed = JSON.parse(rd.text)
  }
  catch {
    reasons.push('server.json: invalid JSON')
    return { info, parsed: null, reasons }
  }
  if (parsed == null || typeof parsed != 'object' || Array.isArray(parsed)) {
    reasons.push('server.json: expected a JSON object')
    return { info, parsed: null, reasons }
  }
  return { info, parsed, reasons }
}

function validateServerFields
(parsed, kind, bufferId)
{
  const reasons = []
  const safe = {
    schema: null,
    url: null,
    port: null,
    pid: null,
    container: null,
    container_id: null,
    runtime: null,
    context: null,
    work: null,
    worktree: null,
    worktree_dir: null,
    data_dir: null,
    auth_path: null,
    home: null,
    image: null,
    version: null,
    buffer_id: null,
    workspace_id: null,
    password_file: null,
  }
  const requiredStrings = [ 'url', 'container', 'runtime', 'work', 'context', 'image', 'version' ]

  for (const f of requiredStrings)
    if (typeof parsed[ f ] != 'string')
      reasons.push('server.json: missing or invalid field ' + f)
  if (kind == 'buffer') {
    if (typeof parsed.schema != 'string' || BUFFER_SCHEMA_RE.test(parsed.schema) == false)
      reasons.push('server.json: missing or invalid schema')
    else
      safe.schema = parsed.schema
  }
  else if (typeof parsed.schema == 'string') {
    safe.schema = parsed.schema
  }
  let portOk = Number.isInteger(parsed.port) && parsed.port >= 1 && parsed.port <= 65535

  if (portOk) {
    safe.port = parsed.port
  }
  else {
    reasons.push('server.json: invalid port')
  }
  if (Number.isInteger(parsed.pid) && parsed.pid >= 0) {
    safe.pid = parsed.pid
  }
  else {
    reasons.push('server.json: invalid pid')
  }
  if (typeof parsed.url == 'string') {
    const m = /^http:\/\/127\.0\.0\.1:([0-9]+)$/.exec(parsed.url)

    if (m == null || portOk == false || Number(m[ 1 ]) != parsed.port)
      reasons.push('server.json: URL must be loopback-only and match port')
    else
      safe.url = parsed.url
  }
  for (const f of [ 'context', 'image', 'version' ])
    if (typeof parsed[ f ] == 'string')
      safe[ f ] = parsed[ f ]
  if (typeof parsed.work == 'string') {
    if (Path.isAbsolute(parsed.work))
      safe.work = parsed.work
    else
      reasons.push('server.json: work must be an absolute path')
  }
  if (typeof parsed.runtime == 'string') {
    if (parsed.runtime != 'docker' && parsed.runtime != 'podman')
      reasons.push('server.json: invalid runtime kind')
    else
      safe.runtime = parsed.runtime
  }
  if (typeof parsed.container == 'string') {
    if (CONTAINER_NAME_RE.test(parsed.container) == false)
      reasons.push('server.json: invalid container name')
    else
      safe.container = parsed.container
  }
  if (parsed.container_id != null) {
    if (typeof parsed.container_id != 'string'
        || (parsed.container_id.length > 0
            && CONTAINER_ID_RE.test(parsed.container_id) == false))
      reasons.push('server.json: invalid container_id')
    else
      safe.container_id = parsed.container_id
  }
  for (const f of [ 'worktree', 'worktree_dir', 'data_dir', 'auth_path', 'home' ]) {
    if (parsed[ f ] == null || parsed[ f ] == '')
      continue
    if (typeof parsed[ f ] != 'string' || Path.isAbsolute(parsed[ f ]) == false) {
      reasons.push('server.json: ' + f + ' must be an absolute path')
      continue
    }
    safe[ f ] = parsed[ f ]
  }
  if (parsed.password_file != null && parsed.password_file != '') {
    if (typeof parsed.password_file != 'string')
      reasons.push('server.json: password_file must be a string')
    else
      safe.password_file = parsed.password_file
  }
  if (kind == 'buffer') {
    const metaBuffer = typeof parsed.buffer_id == 'string' ? parsed.buffer_id
      : typeof parsed.buffer == 'string' ? parsed.buffer : null

    if (metaBuffer != null && metaBuffer != bufferId)
      reasons.push('server.json: buffer_id does not match buffer directory')
    if (metaBuffer != null && BUFFER_ID_RE.test(metaBuffer) == false)
      reasons.push('server.json: invalid buffer_id')
    safe.buffer_id = bufferId != null ? bufferId : metaBuffer
    const wsRaw = typeof parsed.workspace_id == 'string' ? parsed.workspace_id
      : typeof parsed.workspace == 'string' ? parsed.workspace
      : (metaBuffer != null ? metaBuffer : bufferId)

    if (typeof wsRaw != 'string' || BUFFER_ID_RE.test(wsRaw) == false)
      reasons.push('server.json: invalid workspace_id')
    else
      safe.workspace_id = wsRaw
  }
  const mounts = []

  if (parsed.mounts != null) {
    if (Array.isArray(parsed.mounts) == false) {
      reasons.push('server.json: mounts must be an array')
    }
    else {
      if (parsed.mounts.length > MAX_MOUNTS)
        reasons.push('server.json: too many mounts (' + String(parsed.mounts.length) + ')')
      for (const m of parsed.mounts.slice(0, MAX_MOUNTS)) {
        if (m == null || typeof m != 'object' || Array.isArray(m)
            || typeof m.path != 'string' || Path.isAbsolute(m.path) == false) {
          reasons.push('server.json: invalid mount entry')
          continue
        }
        if (m.ro != null && typeof m.ro != 'boolean' && m.ro != 0 && m.ro != 1) {
          reasons.push('server.json: invalid mount ro flag')
          continue
        }
        mounts.push({ path: m.path, ro: m.ro ? 1 : 0 })
      }
    }
  }
  let selected = []

  if (parsed.selected_mounts != null) {
    if (Array.isArray(parsed.selected_mounts) == false) {
      reasons.push('server.json: selected_mounts must be an array')
    }
    else {
      if (parsed.selected_mounts.length > MAX_MOUNTS)
        reasons.push('server.json: too many selected mounts')
      for (const p of parsed.selected_mounts.slice(0, MAX_MOUNTS)) {
        if (typeof p != 'string' || Path.isAbsolute(p) == false) {
          reasons.push('server.json: invalid selected mount path')
          continue
        }
        selected.push(p)
      }
    }
  }
  else {
    selected = mounts.map(m => m.path)
  }
  return { safe, mounts, selected_mounts: selected, reasons }
}

function describeServer
(path, kind, bufferId)
{
  const file = inspectServerFile(path)
  const server = emptyServerView(path)

  server.exists = file.info.exists
  server.regular = file.info.regular
  server.bytes = file.info.bytes
  server.mtime = file.info.mtime
  server.mode = file.info.mode
  server.owned = file.info.owned
  const reasons = file.reasons.slice()
  let mounts = []
  let selected = []
  let privacy = emptyPrivacy()

  if (file.parsed != null) {
    const fields = validateServerFields(file.parsed, kind, bufferId)

    for (const r of fields.reasons)
      reasons.push(r)
    Object.assign(server, fields.safe)
    mounts = fields.mounts
    selected = fields.selected_mounts
    privacy = buildPrivacy(file.parsed, fields.safe, mounts, selected)
  }
  server.valid = reasons.length == 0
  return { server, mounts, selected_mounts: selected, privacy, reasons }
}

function inspectBufferEntry
(buffersDir, name)
{
  const dirPath = Path.join(buffersDir, name)
  const entry = {
    buffer_id: name,
    workspace_id: null,
    context: null,
    path: dirPath,
    valid: false,
    server: emptyServerView(Path.join(dirPath, 'server.json')),
    mounts: [],
    selected_mounts: [],
    privacy: emptyPrivacy(),
    invalidReasons: [],
  }
  const reasons = entry.invalidReasons
  let st

  try {
    st = lstatSafe(dirPath)
  }
  catch (err) {
    reasons.push('buffer metadata directory is not accessible ('
                 + String(err.code || err.message) + ')')
    return entry
  }
  if (st == null) {
    reasons.push('buffer metadata directory is missing')
    return entry
  }
  if (st.isSymbolicLink()) {
    reasons.push('buffer metadata directory is a symlink')
    return entry
  }
  if (st.isDirectory() == false) {
    reasons.push('buffer metadata directory is not a directory')
    return entry
  }
  if (st.uid != Process.geteuid()) {
    reasons.push('buffer metadata directory is not owned by current user')
    return entry
  }
  if ((st.mode & 0o777) != 0o700) {
    reasons.push('buffer metadata directory permissions must be 0700 (got '
                 + modeString(st) + ')')
    return entry
  }
  if (BUFFER_ID_RE.test(name) == false) {
    reasons.push('buffer directory name is not a valid buffer id')
    return entry
  }
  const described = describeServer(entry.server.path, 'buffer', name)

  entry.server = described.server
  entry.mounts = described.mounts
  entry.selected_mounts = described.selected_mounts
  entry.privacy = described.privacy
  entry.workspace_id = described.server.workspace_id
  entry.context = described.server.context
  for (const r of described.reasons)
    reasons.push(r)
  entry.valid = reasons.length == 0
  return entry
}

function inspectOpencode
(runtimePath)
{
  const out = emptyOpencode(runtimePath)
  const reasons = out.invalidReasons
  let st

  try {
    st = lstatSafe(out.path)
  }
  catch (err) {
    out.valid = false
    reasons.push('opencode directory is not accessible (' + String(err.code || err.message) + ')')
    return out
  }
  if (st == null)
    return out
  out.exists = true
  out.mode = modeString(st)
  out.regular = st.isFile()
  out.owned = st.uid == Process.geteuid()
  if (st.isSymbolicLink()) {
    out.valid = false
    reasons.push('opencode directory is a symlink')
    return out
  }
  if (st.isDirectory() == false) {
    out.valid = false
    reasons.push('opencode path is not a directory')
    return out
  }
  if (out.owned == false) {
    out.valid = false
    reasons.push('opencode directory is not owned by current user')
    return out
  }
  if ((st.mode & 0o777) != 0o700) {
    out.valid = false
    reasons.push('opencode directory permissions must be 0700 (got ' + out.mode + ')')
    return out
  }
  let bst = null
  let bstError = null

  try {
    bst = lstatSafe(out.buffersDir.path)
  }
  catch (err) {
    bstError = err
  }
  if (bstError != null) {
    out.valid = false
    reasons.push('opencode/buffers is not accessible ('
                 + String(bstError.code || bstError.message) + ')')
  }
  else if (bst != null) {
    out.buffersDir.exists = true
    out.buffersDir.mode = modeString(bst)
    out.buffersDir.regular = bst.isFile()
    out.buffersDir.owned = bst.uid == Process.geteuid()
    if (bst.isSymbolicLink()) {
      out.valid = false
      reasons.push('opencode/buffers is a symlink')
    }
    else if (bst.isDirectory() == false) {
      out.valid = false
      reasons.push('opencode/buffers is not a directory')
    }
    else if (out.buffersDir.owned == false) {
      out.valid = false
      reasons.push('opencode/buffers is not owned by current user')
    }
    else if ((bst.mode & 0o777) != 0o700) {
      out.valid = false
      reasons.push('opencode/buffers permissions must be 0700 (got '
                   + out.buffersDir.mode + ')')
    }
    else {
      let names = []

      try {
        names = Fs.readdirSync(out.buffersDir.path).sort()
      }
      catch (err) {
        out.valid = false
        reasons.push('cannot read opencode/buffers ('
                     + String(err.code || err.message) + ')')
      }
      if (names.length > MAX_BUFFERS) {
        out.buffersDir.truncated = true
        names = names.slice(0, MAX_BUFFERS)
      }
      for (const name of names)
        out.buffers.push(inspectBufferEntry(out.buffersDir.path, name))
    }
  }
  const legacyPath = Path.join(out.path, 'server.json')
  let lst = null
  let lerr = null

  try {
    lst = lstatSafe(legacyPath)
  }
  catch (err) {
    lerr = err
  }
  if (lerr != null) {
    out.valid = false
    reasons.push('opencode/server.json is not accessible ('
                 + String(lerr.code || lerr.message) + ')')
  }
  else if (lst != null) {
    const described = describeServer(legacyPath, 'legacy', null)

    out.legacy = {
      path: legacyPath,
      valid: described.server.valid,
      invalidReasons: described.reasons,
      server: described.server,
      mounts: described.mounts,
      selected_mounts: described.selected_mounts,
      privacy: described.privacy,
    }
  }
  let validCount = 0
  const mountTotals = { selected: 0, total: 0, read_only: 0, writable: 0 }
  const privacyTotals = emptyPrivacySummary()

  for (const b of out.buffers) {
    if (b.valid) {
      validCount += 1
      const p = b.privacy

      mountTotals.selected += p.selected_mounts
      mountTotals.total += p.mounts
      mountTotals.read_only += p.read_only_mounts
      mountTotals.writable += p.writable_mounts
      if (p.auth_path_present)
        privacyTotals.auth_path_present += 1
      if (p.auth_mount_ro === true)
        privacyTotals.auth_mount_ro += 1
      else if (p.auth_mount_ro === false)
        privacyTotals.auth_mount_ro_false += 1
      else
        privacyTotals.auth_mount_ro_unknown += 1
      if (p.auth_mount_deny === true)
        privacyTotals.auth_mount_deny += 1
      else if (p.auth_mount_deny === false)
        privacyTotals.auth_mount_deny_false += 1
      else
        privacyTotals.auth_mount_deny_unknown += 1
      if (p.container_name_bounded)
        privacyTotals.container_names += 1
      if (p.container_id_bounded)
        privacyTotals.container_ids += 1
    }
  }
  out.summary = {
    buffers: out.buffers.length,
    valid: validCount,
    invalid: out.buffers.length - validCount,
    legacy: out.legacy == null ? 0 : 1,
    mounts: mountTotals,
    privacy: privacyTotals,
  }
  return out
}

function hasOpencodeMarker
(dir)
{
  const ocPath = Path.join(dir, 'opencode')
  let st = null

  try {
    st = lstatSafe(ocPath)
  }
  catch {
    return false
  }
  if (st == null || st.isSymbolicLink() || st.isDirectory() == false)
    return false
  if (st.uid != Process.geteuid())
    return false
  let server = null
  let buffers = null

  try {
    server = lstatSafe(Path.join(ocPath, 'server.json'))
  }
  catch {
    server = null
  }
  if (server != null)
    return true
  try {
    buffers = lstatSafe(Path.join(ocPath, 'buffers'))
  }
  catch {
    buffers = null
  }
  return buffers != null && buffers.isSymbolicLink() == false && buffers.isDirectory()
}

function markerNames
(dir)
{
  const found = []

  for (const name of MARKERS)
    if (lstatSafe(Path.join(dir, name)) != null)
      found.push(name)
  if (found.length == 0 && hasOpencodeMarker(dir))
    found.push('opencode')
  if (found.length == 0) {
    for (const name of MANAGED_FILES)
      if (lstatSafe(Path.join(dir, name)) != null) {
        found.push(name)
        break
      }
  }
  return found
}

function scanDir
(dirPath, depth, state)
{
  if (state.dirs >= MAX_ENTRIES)
    return
  state.dirs += 1
  let names

  try {
    names = Fs.readdirSync(dirPath).sort()
  }
  catch (err) {
    if (depth == 0)
      throw new CliError('cannot read scan root ' + dirPath + ': ' + err.message, 1)
    return
  }
  for (const name of names) {
    if (state.entries >= MAX_ENTRIES)
      break
    state.entries += 1
    const p = Path.join(dirPath, name)
    let st

    try {
      st = Fs.lstatSync(p)
    }
    catch {
      continue
    }
    if (st.isSymbolicLink()) {
      state.candidates.push({ path: p, kind: 'symlink' })
      continue
    }
    if (st.isDirectory() == false)
      continue
    if (st.uid != Process.geteuid()) {
      state.candidates.push({ path: p, kind: 'unowned' })
      continue
    }
    let markers

    try {
      markers = markerNames(p)
    }
    catch {
      markers = []
    }
    if (markers.length > 0) {
      state.candidates.push({ path: p, kind: 'runtime' })
      continue
    }
    if (depth < MAX_DEPTH)
      scanDir(p, depth + 1, state)
  }
}

async function inspectRuntime
(runtimePath)
{
  const st = lstatSafe(runtimePath)
  const result = baseRuntime(runtimePath)

  if (st == null)
    return null
  if (st.isSymbolicLink()) {
    result.invalidReasons.push('runtime path is a symlink')
    return result
  }
  if (st.isDirectory() == false) {
    result.invalidReasons.push('runtime path is not a directory')
    return result
  }
  if (st.uid != Process.geteuid()) {
    result.invalidReasons.push('runtime directory is not owned by current user')
    return result
  }
  const reasons = result.invalidReasons
  const entries = {}

  for (const name of ARTIFACTS) {
    const p = Path.join(runtimePath, name)
    let s = null

    try {
      s = lstatSafe(p)
    }
    catch (err) {
      reasons.push(name + ' is not accessible (' + String(err.code || err.message) + ')')
      entries[ name ] = null
      continue
    }
    entries[ name ] = s
    if (s == null)
      continue
    if (s.isSymbolicLink()) {
      reasons.push(name + ' is a symlink')
      continue
    }
    if (s.uid != Process.geteuid()) {
      reasons.push(name + ' is not owned by current user')
      continue
    }
    if (name == 'context.sock') {
      if (s.isSocket() == false)
        reasons.push('context.sock is not a socket')
    }
    else if (s.isFile() == false) {
      reasons.push(name + ' is not a regular file')
    }
  }
  result.profileConfig = inspectProfileConfig(runtimePath)
  result.mountsConfig = inspectMountsConfig(runtimePath)
  result.opencode = inspectOpencode(runtimePath)
  if (MARKERS.every(name => entries[ name ] == null) && result.opencode.exists == false
      && result.profileConfig.state == 'absent'
      && result.mountsConfig.state == 'absent')
    return null

  const defaultRestore = Path.join(runtimePath, 'restore.json')
  const sockPath = Path.join(runtimePath, 'context.sock')

  result.restore = metaFromStat(defaultRestore, entries[ 'restore.json' ])
  result.log = metaFromStat(Path.join(runtimePath, 'service.log'), entries[ 'service.log' ])
  result.token = tokenMetaFromStat(Path.join(runtimePath, 'token'), entries[ 'token' ])

  let pid = null
  let pidNote = 'absent'
  let pidVerified = false
  let pidProcArgs = null
  const pidSt = entries[ 'service.pid' ]

  if (pidSt != null && pidSt.isSymbolicLink() == false && pidSt.isFile() && pidSt.uid == Process.geteuid()) {
    const rd = readRegularFileBounded(Path.join(runtimePath, 'service.pid'), MAX_PID_BYTES)

    if (rd.ok) {
      const text = rd.text.trim()

      if (/^[0-9]+$/.test(text)) {
        const num = Number(text)

        if (Number.isSafeInteger(num) && num > 1)
          pid = num
        else
          pidNote = 'unverified: invalid service pid file'
      }
      else {
        pidNote = 'unverified: invalid service pid file'
      }
    }
    else {
      pidNote = 'unverified: ' + (rd.reason || 'cannot read service pid file')
    }
  }
  else if (pidSt != null && pidSt.isSymbolicLink()) {
    pidNote = 'unverified: service pid file is a symlink'
  }
  else if (pidSt != null && pidSt.uid != Process.geteuid()) {
    pidNote = 'unverified: service pid file is not owned by current user'
  }
  else if (pidSt != null && pidSt.isFile() == false) {
    pidNote = 'unverified: service pid path is not a regular file'
  }

  if (pid != null) {
    const v = verifyServicePid(pid, runtimePath, sockPath)

    if (v.ok) {
      pidVerified = true
      pidNote = 'verified'
      pidProcArgs = v.args
    }
    else {
      pidVerified = false
      pidNote = 'unverified: ' + v.why
    }
  }

  let args = []
  let argsKnown = false
  const argvSt = entries[ 'service.argv' ]

  if (argvSt != null && argvSt.isSymbolicLink() == false && argvSt.isFile() && argvSt.uid == Process.geteuid()) {
    const rd = readRegularFileBounded(Path.join(runtimePath, 'service.argv'), MAX_ARGV_BYTES)

    if (rd.ok) {
      const pr = parseArgvText(rd.text)

      if (pr.ok) {
        args = pr.args
        argsKnown = true
      }
      else {
        reasons.push('service.argv: ' + pr.reason)
      }
    }
    else {
      reasons.push('service.argv: ' + (rd.reason || 'cannot read safely'))
    }
  }
  else if (argvSt == null && pidVerified && pidProcArgs != null) {
    args = pidProcArgs
    argsKnown = true
  }

  if (argsKnown) {
    const work = findArgValue(args, '--work')
    const contextId = findArgValue(args, '--context-id')
    const fixture = findArgValue(args, '--opencode-fixture')
    const opencodeUrl = findArgValue(args, '--opencode-url')
    const tokenEnv = findArgValue(args, '--opencode-token-env')
    const restoreArg = findArgValue(args, '--restore-file')

    result.work = work != null ? work : null
    result.contextId = contextId != null ? contextId : null
    result.fixture = fixture != null ? fixture : null
    result.opencodeUrl = opencodeUrl != null ? redactUrl(opencodeUrl) : null
    result.opencodeTokenEnv = tokenEnv != null ? tokenEnv : null
    if (fixture != null)
      result.adapter = 'fixture'
    else if (opencodeUrl != null)
      result.adapter = 'http-opencode'
    else
      result.adapter = 'none'
    if (restoreArg != null) {
      const rp = Path.isAbsolute(restoreArg)
                 ? restoreArg
                 : Path.resolve(runtimePath, restoreArg)
      const defaultResolved = Path.resolve(defaultRestore)

      if (Path.resolve(rp) != defaultResolved) {
        let rs = null

        try {
          rs = lstatSafe(rp)
        }
        catch (err) {
          reasons.push('restore file is not accessible (' + String(err.code || err.message) + ')')
        }
        result.restore = metaFromStat(rp, rs)
        if (rs != null) {
          if (rs.isSymbolicLink())
            reasons.push('restore file is a symlink')
          else if (rs.uid != Process.geteuid())
            reasons.push('restore file is not owned by current user')
          else if (rs.isFile() == false)
            reasons.push('restore file is not a regular file')
        }
      }
    }
  }

  let live = false

  if (reasons.length == 0) {
    const sockSt = entries[ 'context.sock' ]

    if (sockSt != null && sockSt.isSocket() && sockSt.uid == Process.geteuid())
      live = await connectable(sockPath, SOCKET_TIMEOUT_MS)
  }

  if (live && pid == null && pidNote == 'absent')
    pidNote = 'unverified: service pid file missing'
  result.pid = pid
  result.pidVerified = pidVerified
  result.pidNote = pidNote
  if (reasons.length > 0)
    result.state = 'invalid'
  else if (live)
    result.state = 'live'
  else if (entries[ 'context.sock' ] != null
           || entries[ 'service.pid' ] != null
           || entries[ 'service.argv' ] != null
           || entries[ 'token' ] != null)
    result.state = 'stale'
  else
    result.state = 'stopped'
  return result
}

function comparePath
(a, b)
{
  if (a.path < b.path)
    return -1
  if (a.path > b.path)
    return 1
  return 0
}

async function runScan
(opts)
{
  const roots = opts.runtime != null ? [ opts.runtime ] : opts.roots
  const candidates = new Map()

  if (opts.runtime != null) {
    const st = lstatSafe(opts.runtime)

    if (st != null)
      candidates.set(opts.runtime, { path: opts.runtime, kind: 'runtime' })
  }
  else {
    for (const root of opts.roots) {
      const st = lstatSafe(root)

      if (st == null)
        continue
      if (st.isSymbolicLink())
        throw new CliError('scan root is a symlink: ' + root, 1)
      if (st.isDirectory() == false)
        throw new CliError('scan root is not a directory: ' + root, 1)
      let markers

      try {
        markers = markerNames(root)
      }
      catch (err) {
        throw new CliError('cannot read scan root ' + root + ': ' + err.message, 1)
      }
      if (markers.length > 0) {
        candidates.set(root, { path: root, kind: 'runtime' })
      }
      else {
        const state = { entries: 0, dirs: 0, candidates: [] }

        scanDir(root, 0, state)
        for (const c of state.candidates)
          if (candidates.has(c.path) == false)
            candidates.set(c.path, c)
      }
    }
  }

  const ordered = Array.from(candidates.values()).sort(comparePath)
  const runtimes = []

  for (const c of ordered) {
    let rt

    if (c.kind == 'runtime')
      rt = await inspectRuntime(c.path)
    else
      rt = invalidCandidate(c.path, c.kind)
    if (rt != null)
      runtimes.push(rt)
  }
  runtimes.sort(comparePath)
  const filtered = opts.live ? runtimes.filter(r => r.state == 'live') : runtimes

  return {
    schema: SCHEMA,
    mode: opts.runtime != null ? 'runtime' : 'root',
    roots,
    liveOnly: opts.live ? true : false,
    runtimes: filtered,
  }
}

function clean
(value)
{
  return String(value).replace(/[\u0000-\u001f]/g, ' ')
}

function formatMetaHuman
(meta)
{
  if (meta.exists == false)
    return clean(meta.path) + ' exists=no'
  return clean(meta.path)
         + ' exists=yes regular=' + (meta.regular ? 'yes' : 'no')
         + ' bytes=' + String(meta.bytes == null ? '-' : meta.bytes)
         + ' mtime=' + (meta.mtime == null ? '-' : meta.mtime)
         + ' mode=' + (meta.mode == null ? '-' : meta.mode)
}

function yesNo
(value)
{
  return value ? 'yes' : 'no'
}

function privacyFlagText
(value)
{
  if (value === true)
    return 'yes'
  if (value === false)
    return 'no'
  return 'unknown'
}

function formatManagedHuman
(kind, meta)
{
  let line = '  ' + kind + ': ' + clean(meta.path)
             + ' exists=' + yesNo(meta.exists)
             + ' regular=' + yesNo(meta.regular)
             + ' mode=' + (meta.mode == null ? '-' : meta.mode)
             + ' owned=' + yesNo(meta.owned)
             + ' symlink=' + yesNo(meta.symlink)
             + ' unsafe=' + yesNo(meta.unsafe)
             + ' state=' + meta.state
  if (kind == 'profile-config') {
    if (meta.profile != null)
      line += ' profile=' + clean(meta.profile)
    if (meta.counts != null)
      line += ' options=' + String(meta.counts.options)
              + ' commands=' + String(meta.counts.commands)
              + ' bindings=' + String(meta.counts.bindings)
              + ' places=' + String(meta.counts.places)
              + ' roots=' + String(meta.counts.roots)
              + ' warnings=' + String(meta.counts.warnings)
  }
  else if (meta.count != null) {
    line += ' count=' + String(meta.count)
            + ' valid=' + String(meta.valid)
            + ' invalid=' + String(meta.invalid)
            + ' disabled=' + String(meta.disabled)
            + ' read-only=' + String(meta.readOnly)
  }
  return line
}

function renderHuman
(result)
{
  const lines = []

  for (const root of result.roots)
    lines.push((result.mode == 'runtime' ? 'runtime: ' : 'root: ') + clean(root))
  if (result.runtimes.length == 0) {
    lines.push(result.liveOnly ? 'no live runtimes found' : 'no runtimes found')
    return lines.join('\n') + '\n'
  }
  for (const rt of result.runtimes) {
    lines.push('runtime ' + clean(rt.path))
    lines.push('  state: ' + rt.state)
    if (rt.invalidReasons.length > 0)
      lines.push('  invalid: ' + rt.invalidReasons.map(clean).join('; '))
    lines.push('  pid: ' + (rt.pid == null ? '-' : String(rt.pid)) + ' (' + clean(rt.pidNote) + ')')
    lines.push('  work: ' + (rt.work == null ? '-' : clean(rt.work)))
    lines.push('  context: ' + (rt.contextId == null ? '-' : clean(rt.contextId)))
    lines.push('  restore: ' + formatMetaHuman(rt.restore))
    lines.push('  log: ' + formatMetaHuman(rt.log))
    lines.push('  adapter: ' + rt.adapter)
    lines.push('  fixture: ' + (rt.fixture == null ? '-' : clean(rt.fixture)))
    lines.push('  opencode-url: ' + (rt.opencodeUrl == null ? '-' : clean(rt.opencodeUrl)))
    lines.push('  opencode-token-env: ' + (rt.opencodeTokenEnv == null ? '-' : clean(rt.opencodeTokenEnv)))
    lines.push('  token: ' + clean(rt.token.path)
               + ' exists=' + (rt.token.exists ? 'yes' : 'no')
               + ' regular=' + (rt.token.regular ? 'yes' : 'no')
               + ' mode=' + (rt.token.mode == null ? '-' : rt.token.mode))
    lines.push(formatManagedHuman('profile-config', rt.profileConfig))
    if (rt.profileConfig.issues.length > 0)
      lines.push('  profile-config issues: ' + rt.profileConfig.issues.map(clean).join('; '))
    lines.push(formatManagedHuman('mounts-config', rt.mountsConfig))
    if (rt.mountsConfig.issues.length > 0)
      lines.push('  mounts-config issues: ' + rt.mountsConfig.issues.map(clean).join('; '))
    lines.push('  opencode: ' + clean(rt.opencode.path)
               + ' exists=' + (rt.opencode.exists ? 'yes' : 'no')
               + ' mode=' + (rt.opencode.mode == null ? '-' : rt.opencode.mode)
               + ' valid=' + (rt.opencode.valid ? 'yes' : 'no'))
    if (rt.opencode.invalidReasons.length > 0)
      lines.push('  opencode invalid: ' + rt.opencode.invalidReasons.map(clean).join('; '))
    lines.push('  opencode buffers: ' + String(rt.opencode.summary.buffers)
               + ' (valid ' + String(rt.opencode.summary.valid)
               + ', invalid ' + String(rt.opencode.summary.invalid) + ')')
    const osm = rt.opencode.summary.mounts
    const osp = rt.opencode.summary.privacy

    lines.push('  opencode mounts: selected=' + String(osm.selected)
               + ' total=' + String(osm.total)
               + ' read-only=' + String(osm.read_only)
               + ' writable=' + String(osm.writable))
    lines.push('  opencode privacy: auth-path=' + String(osp.auth_path_present)
               + ' auth-ro=' + String(osp.auth_mount_ro)
               + '/' + String(osp.auth_mount_ro_unknown) + ' unknown'
               + ' auth-deny=' + String(osp.auth_mount_deny)
               + '/' + String(osp.auth_mount_deny_unknown) + ' unknown'
               + ' containers=' + String(osp.container_names)
               + ' container-ids=' + String(osp.container_ids))
    for (const b of rt.opencode.buffers) {
      const sv = b.server

      lines.push('  opencode buffer ' + clean(b.buffer_id)
                 + ' valid=' + (b.valid ? 'yes' : 'no')
                 + ' workspace=' + (b.workspace_id == null ? '-' : clean(b.workspace_id))
                 + ' context=' + (b.context == null ? '-' : clean(b.context))
                 + ' container=' + (sv.container == null ? '-' : clean(sv.container))
                 + ' runtime=' + (sv.runtime == null ? '-' : clean(sv.runtime))
                 + ' mounts=' + String(b.mounts.length)
                 + ' selected=' + String(b.selected_mounts.length)
                 + ' read-only=' + String(b.privacy.read_only_mounts)
                 + ' auth-path=' + yesNo(b.privacy.auth_path_present)
                 + ' auth-ro=' + privacyFlagText(b.privacy.auth_mount_ro)
                 + ' auth-deny=' + privacyFlagText(b.privacy.auth_mount_deny))
      if (b.invalidReasons.length > 0)
        lines.push('    invalid: ' + b.invalidReasons.map(clean).join('; '))
    }
    if (rt.opencode.legacy != null) {
      const lg = rt.opencode.legacy
      const sv = lg.server

      lines.push('  opencode legacy: ' + clean(lg.path)
                 + ' valid=' + (lg.valid ? 'yes' : 'no')
                 + ' container=' + (sv.container == null ? '-' : clean(sv.container))
                 + ' runtime=' + (sv.runtime == null ? '-' : clean(sv.runtime))
                 + ' read-only=' + String(lg.privacy.read_only_mounts)
                 + ' auth-path=' + yesNo(lg.privacy.auth_path_present)
                 + ' auth-ro=' + privacyFlagText(lg.privacy.auth_mount_ro)
                 + ' auth-deny=' + privacyFlagText(lg.privacy.auth_mount_deny))
      if (lg.invalidReasons.length > 0)
        lines.push('    invalid: ' + lg.invalidReasons.map(clean).join('; '))
    }
  }
  return lines.join('\n') + '\n'
}

async function main
()
{
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (err) {
    Process.stderr.write('trich-contexts: ' + err.message + '\n')
    Process.exitCode = err instanceof CliError ? err.code : 2
    return
  }
  if (opts.help) {
    Process.stdout.write(usage())
    return
  }
  try {
    const result = await runScan(opts)

    if (opts.json)
      Process.stdout.write(JSON.stringify(result, null, 2) + '\n')
    else
      Process.stdout.write(renderHuman(result))
  }
  catch (err) {
    Process.stderr.write('trich-contexts: ' + (err?.message || String(err)) + '\n')
    Process.exitCode = err instanceof CliError ? err.code : 1
  }
}

main()
