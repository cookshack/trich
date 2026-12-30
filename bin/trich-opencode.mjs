#!/usr/bin/env node

// M8-T1 Trich-style Docker/Podman opencode supervisor for trich.
//
// Starts or reuses one trich-code container per native context/runtime,
// then launches trich attached to its loopback opencode HTTP server.
// The container outlives the host window; `stop` owns cleanup. Secrets
// (OPENCODE_PASSWORD and the derived Basic auth / TRICH_OPENCODE_AUTH) are
// never placed on argv, in server.json, in status/JSON output, in logs or in
// error messages.

import { spawn, spawnSync } from 'node:child_process'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'

const HERE = Path.dirname(Fs.realpathSync(fileURLToPath(import.meta.url)))
const ROOT = Path.resolve(HERE, '..')
// Code container metadata (passwords, per-buffer data/auth placeholders) lives
// in per-user state outside any buffer cwd so mounting $HOME or the checkout
// never nests live container secrets inside the workspace.
const DEFAULT_RUNTIME = Path.join(Process.env.XDG_STATE_HOME || Path.join(Process.env.HOME || '/home/matt', '.local', 'state'),
                                 'trich', 'opencode')
const DEFAULT_NATIVE_BIN = Path.join(HERE, 'trich')
const DEFAULT_IMAGE = 'trich-code'
const LEGACY_DEFAULT_IMAGE = 'opencode-bred'

// Pre-rename metadata/containers may still record the old image name. Treat it
// as an alias for the default image so existing buffers remain reusable/stoppable
// and fresh starts migrate to trich-code.
function normalizeImageName(image) {
  return image == LEGACY_DEFAULT_IMAGE ? DEFAULT_IMAGE : image
}

function imagesEquivalent(a, b) {
  return normalizeImageName(a) == normalizeImageName(b)
}
const CONTAINER_PORT = 4096
const DEFAULT_CONTAINER_MEMORY = '8g'
const DEFAULT_CONTAINER_PIDS = '4096'
const CONTAINER_HOME = '/home/matt'
const CONTAINER_DATA_DIR = CONTAINER_HOME + '/.local/share/opencode'
const CONTAINER_AUTH_PATH = CONTAINER_DATA_DIR + '/auth.json'
const AUTH_ENV = 'TRICH_OPENCODE_AUTH'
const O_NOFOLLOW = Fs.constants.O_NOFOLLOW || 0
const O_CLOEXEC = Fs.constants.O_CLOEXEC || 0
const DEFAULT_LINES = 80
const DEFAULT_HEALTH_TIMEOUT_MS = 15000
const STATUS_HEALTH_TIMEOUT_MS = 3000
const MAX_METADATA_BYTES = 64 * 1024
const MAX_EXTRA_ENTRIES = 256
const MAX_EXTRA_PATH_BYTES = 4096
const SCHEMA_STATUS = 'trich-opencode-status/v1'
const SCHEMA_STATUS_ALL = 'trich-opencode-status-all/v1'
const SCHEMA_STOP = 'trich-opencode-stop/v1'
const SCHEMA_STOP_ALL = 'trich-opencode-stop-all/v1'
const SCHEMA_ENSURE = 'trich-opencode-ensure/v1'
const SCHEMA_CANDIDATES = 'trich-opencode-candidates/v1'
const SCHEMA_PRUNE = 'trich-opencode-prune/v1'
const SCHEMA_ERROR = 'trich-opencode-error/v1'
const BUFFER_ID_RE = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/
const UNSAFE_PATH_RE = /[\u0000-\u001f\u007f:]/

class CliError extends Error {
  constructor(message, code = 1, jsonCode = null) {
    super(message)
    this.name = 'CliError'
    this.code = code
    this.jsonCode = jsonCode || (code == 2 ? 'refused' : 'error')
  }
}

const secretValues = new Set()

function registerSecret(value) {
  if (typeof value == 'string' && value.length > 0)
    secretValues.add(value)
}

function redact(text) {
  let out = String(text == null ? '' : text)

  if (secretValues.size == 0 && out.indexOf('OPENCODE_PASSWORD=') < 0)
    return out
  const ordered = Array.from(secretValues).sort((a, b) => b.length - a.length)

  for (const secret of ordered)
    if (secret.length > 0)
      out = out.split(secret).join('[redacted]')
  out = out.replace(/(OPENCODE_PASSWORD=)[^\s'"]+/g, '$1[redacted]')
  return out
}

function usage() {
  return `usage: trich-opencode <command> [options]
       trich-opencode buffer <subcommand> [options]

One ${DEFAULT_IMAGE} container per native runtime/context in legacy mode, or one
per Code buffer (--buffer-id/--workspace-id) with per-buffer mount selection.

commands:
  run [options] [--] [trich args...]
        start/reuse the container, then run trich attached to it
        (legacy runtime mode without ids; per-buffer with --buffer-id/--workspace-id)
  ensure [options] [--json]      (aliases: start, up)
        per-buffer: start/reuse container and print a non-secret JSON summary
  resume [options] [--json]
        per-buffer: reuse running container, or restart from saved server.json
        spec (fresh password, exact saved work/mounts/ro/data/worktree/image/
        runtime/entrypoint/port); no work/mounts flags needed
  restart [options] [--json]
        per-buffer: stop/remove the container and start a fresh one from the
        saved server.json spec (used after a host network change; data/session
        store preserved)
  candidates --cwd DIR [--extra JSON|--extra-json FILE] [--home DIR] [--json]
        read-only list of Trich-style mount candidates and defaultSelection
  prune [--runtime DIR] [--context-id ID] [--json]
        remove stale owned per-buffer containers/metadata and orphan dirs;
        never touches foreign/mismatched containers or live healthy containers
  status [--runtime DIR] [--json] [--all]
        inspect recorded container/labels/health (read-only); legacy runtime
        status without ids, per-buffer with --buffer-id/--workspace-id, all
        buffers with --all (or with no legacy metadata when buffers exist)
  stop [--runtime DIR] [--json] [--all]
        verify labels/identity, stop/remove the container, clean metadata
        and password (keeps opencode.log); legacy runtime, one buffer with
        --buffer-id/--workspace-id, or all buffers with --all
  stop-all [--runtime DIR] [--json]
        stop/remove all owned per-buffer (and legacy) containers in runtime
  logs [--runtime DIR] [--buffer-id ID|--workspace-id ID] [-n N]
        print the last N lines of opencode.log (default 80)

buffer <subcommand> is an alias for ensure/start/up/resume/stop/status/logs/
candidates/prune (e.g. trich-opencode buffer ensure ...).

container options:
  --runtime DIR           runtime dir (default: ${DEFAULT_RUNTIME})
  --cwd DIR               buffer current dir (default: current directory)
  --context-id ID         native context id (default: ctx)
  --port N                fixed loopback host port (default: ephemeral)
  --runtime-kind KIND     auto|docker|podman (default: auto)
  --image NAME            container image (default: ${DEFAULT_IMAGE})
  --native-bin PATH       trich executable (default: bin/trich)
  --opencode-bin PATH     container entrypoint override (default: image entrypoint;
                          runtime --init keeps PID 1 reaping)
  --buffer-id ID          Code buffer id for per-buffer mode
  --workspace-id ID       Code workspace/session id (defaults to --buffer-id)
  --worktree-dir DIR      per-buffer worktree root (default: <home>/worktrees/<workspace-id>;
        existing user-owned 0700/0750/0755/0775 ok, new roots 0700)
  --data-dir DIR          private opencode data dir (default: <metadata>/data)
  --auth-path FILE        host auth.json mounted read-only (default: <home>/.local/share/opencode/auth.json)
  --home DIR              host home for ~ expansion and .gitignore/config/agents (default: $HOME)
  --extra JSON            code.mounts.extra JSON array: string or {path,ro,value}
  --extra-json FILE       file containing that JSON array
  --selected JSON|FILE    explicit subset of known candidate dirs (builtins plus
        --extra); cannot add paths or flip ro; defaults to candidates with value 1
  --json                  JSON output for ensure/status/stop/resume/prune/candidates (ensure always prints JSON)
  --                      end of trich-opencode options; rest goes to trich
  -h, --help              show this help

Per-buffer metadata lives under RUNTIME/opencode/buffers/<buffer-id>/ (0700,
server.json/password/log 0600). server.json persists the full non-secret spec
(buffer/workspace/context, work/worktree/data/auth/home, image/runtime_kind/
opencode_bin, explicit port, selected mounts/ro, hash/canonical). ensure/resume
JSON includes password_file (path only; read 0600 in memory). Only selected
extra directories are mounted (same-path workspace rw, selected extras with
ro, private data dir, read-only auth.json/.gitignore/config/agents, worktree
root rw). OPENCODE_PASSWORD and TRICH_OPENCODE_AUTH never appear on argv,
status/ensure/resume outputs, server.json, logs or errors. Containers outlive
the host; use stop/stop-all/prune for cleanup.
`
}

function lstatSafe(path) {
  try {
    return Fs.lstatSync(path)
  }
  catch (err) {
    if (err.code == 'ENOENT' || err.code == 'ENOTDIR')
      return null
    throw err
  }
}

function modeOct(st) {
  return '0' + (st.mode & 0o777).toString(8).padStart(3, '0')
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function pidAlive(pid) {
  if (Number.isInteger(pid) == false || pid <= 0)
    return false
  try {
    Process.kill(pid, 0)
    try {
      const stat = Fs.readFileSync('/proc/' + String(pid) + '/stat', 'utf8')
      const close = stat.lastIndexOf(')')
      const state = close >= 0 ? stat.slice(close + 2, close + 3) : ''

      if (state == 'Z' || state == 'X')
        return false
    }
    catch {
    }
    return true
  }
  catch (err) {
    return err.code == 'EPERM'
  }
}

function readBufferLock(lockPath) {
  const st = lstatSafe(lockPath)

  if (st == null)
    return null
  if (st.isSymbolicLink() || st.isFile() == false)
    throw new CliError('refusing buffer lock path (not a regular file): ' + lockPath, 2)
  if (st.uid != Process.geteuid())
    throw new CliError('buffer lock is not owned by current user: ' + lockPath, 2)
  let raw

  try {
    raw = Fs.readFileSync(lockPath, 'utf8')
  }
  catch (err) {
    if (err.code == 'ENOENT')
      return null
    throw new CliError('cannot read buffer lock ' + lockPath + ': ' + err.message, 1)
  }
  let info = null

  try {
    const parsed = JSON.parse(raw)

    if (parsed && typeof parsed == 'object' && Number.isInteger(parsed.pid))
      info = parsed
  }
  catch {
    info = null
  }
  return { st, info, raw }
}

async function acquireBufferLock(runtime, bufferId) {
  validateRuntimePath(runtime, true)
  ensurePrivateDir(Path.join(runtime, 'opencode'), 'opencode metadata dir')
  const locksDir = Path.join(runtime, 'opencode', 'locks')

  ensurePrivateDir(locksDir, 'buffer lock dir')
  const lockPath = Path.join(locksDir, bufferId + '.lock')
  const token = Crypto.randomBytes(16).toString('hex')
  const timeoutRaw = Process.env.TRICH_OPENCODE_LOCK_TIMEOUT_MS
  let timeoutMs = 30000

  if (timeoutRaw != null && /^[0-9]+$/.test(timeoutRaw) && Number(timeoutRaw) > 0)
    timeoutMs = Number(timeoutRaw)
  const deadline = Date.now() + timeoutMs

  for (;;) {
    let fd = null

    try {
      fd = Fs.openSync(lockPath,
        Fs.constants.O_WRONLY | Fs.constants.O_CREAT | Fs.constants.O_EXCL
          | O_NOFOLLOW | O_CLOEXEC,
        0o600)
    }
    catch (err) {
      if (err.code != 'EEXIST')
        throw new CliError('cannot create buffer lock ' + lockPath + ': ' + err.message, 1)
    }
    if (fd != null) {
      try {
        Fs.writeFileSync(fd, JSON.stringify({
          pid: Process.pid,
          token,
          buffer_id: bufferId,
          created: Date.now(),
        }) + '\n')
        Fs.fchmodSync(fd, 0o600)
      }
      finally {
        Fs.closeSync(fd)
      }
      return { path: lockPath, token }
    }
    const cur = readBufferLock(lockPath)

    if (cur == null)
      continue
    let stale = false

    if (cur.info != null && cur.info.pid > 0) {
      if (pidAlive(cur.info.pid) == false)
        stale = true
    }
    else if (Date.now() - cur.st.mtimeMs > 1000) {
      stale = true
    }
    if (stale) {
      const again = lstatSafe(lockPath)

      if (again != null && again.isFile() && again.dev == cur.st.dev && again.ino == cur.st.ino) {
        try {
          Fs.unlinkSync(lockPath)
        }
        catch {
        }
      }
      continue
    }
    if (Date.now() > deadline) {
      const holder = cur.info && cur.info.pid ? ' (pid ' + String(cur.info.pid) + ')' : ''

      throw new CliError('timed out waiting for buffer lock ' + lockPath + holder, 1)
    }
    await sleep(50)
  }
}

function releaseBufferLock(lock) {
  if (lock == null)
    return
  try {
    const cur = readBufferLock(lock.path)

    if (cur == null || cur.info == null)
      return
    if (cur.info.token == lock.token && cur.info.pid == Process.pid)
      Fs.unlinkSync(lock.path)
  }
  catch {
  }
}

async function withBufferLock(runtime, bufferId, fn) {
  const lock = await acquireBufferLock(runtime, bufferId)

  try {
    return await fn()
  }
  finally {
    releaseBufferLock(lock)
  }
}

function isPathInside(parent, child) {
  const rel = Path.relative(parent, child)

  if (rel == '')
    return true
  return rel.split(Path.sep)[ 0 ] != '..' && Path.isAbsolute(rel) == false
}

function sha256(text) {
  return Crypto.createHash('sha256').update(text).digest('hex')
}

function runtimeHash(runtime) {
  return sha256('trich-opencode-runtime:' + runtime).slice(0, 16)
}

function sanitizeContext(context) {
  const s = String(context).replace(/[^A-Za-z0-9_.-]/g, '-').replace(/^[^A-Za-z0-9]+/, '')
  const cut = s.slice(0, 20)

  return cut.length > 0 ? cut : 'ctx'
}

const CODE_CONTAINER_PREFIX = 'trich-code-'

// Short, stable, Bred-like container name: trich-code-<owner digits>-<buffer>.
// The owner token derives from runtime/context, so the same runtime+context
// reuses the same legacy name and the same buffer suffix stays stable across
// restarts; labels still carry the full context/buffer/workspace identity.
function containerOwnerToken(runtime, context) {
  const digest = sha256('trich-opencode-name:' + runtime + '\0' + context)
  const n = parseInt(digest.slice(0, 8), 16) % 10000000
  return String(n).padStart(7, '0')
}

function expectedContainerName(runtime, context) {
  return CODE_CONTAINER_PREFIX + containerOwnerToken(runtime, context)
}

function validateIdentity(value, label) {
  if (typeof value != 'string' || BUFFER_ID_RE.test(value) == false)
    throw new CliError(label + ' must match [A-Za-z0-9][A-Za-z0-9_.-]{0,63} (got '
                       + JSON.stringify(value) + ')', 2)
  return value
}

function bufferNameToken(bufferId) {
  // Generated ids (`buf-1`, `buf-2`, ...) become the compact numeric tail used
  // by Bred (`bred-code-<pid>-<id>`); explicit non-numeric ids keep a bounded
  // sanitized label, with a short digest suffix if truncation was needed.
  const m = /^buf-([0-9]{1,16})$/.exec(bufferId)
  if (m)
    return m[1]
  const safe = String(bufferId).replace(/[^A-Za-z0-9_.-]/g, '-')
    .replace(/^[^A-Za-z0-9]+/, '') || 'buf'
  if (safe.length <= 12) {
    if (/^[0-9]+$/.test(safe))
      return 'id-' + safe
    return safe
  }
  const tail = sha256('trich-opencode-name-buffer:' + bufferId).slice(0, 4)
  return safe.slice(0, 7) + '-' + tail
}

function expectedBufferContainerName(runtime, context, bufferId) {
  const buf = validateIdentity(bufferId, '--buffer-id')

  return CODE_CONTAINER_PREFIX + containerOwnerToken(runtime, context) + '-'
    + bufferNameToken(buf)
}

// Pre-compact names written by older launches (`trich-opencode-<context>-<digest>`
// and `trich-opencode-<context>-<buffer>-<digest>`). Existing metadata/containers
// under these names remain valid for reuse/stop/migration; new containers always
// use the compact `trich-code-...` names.
function legacyContainerName(runtime, context) {
  const ctx = sanitizeContext(context)
  const digest = sha256('trich-opencode-name:' + runtime + '\0' + context).slice(0, 12)

  return 'trich-opencode-' + ctx + '-' + digest
}

function legacyBufferContainerName(runtime, context, bufferId) {
  const ctx = sanitizeContext(context)
  const buf = validateIdentity(bufferId, '--buffer-id')
  const digest = sha256('trich-opencode-name:' + runtime + '\0' + context
                        + '\0buffer\0' + bufferId).slice(0, 12)

  return 'trich-opencode-' + ctx + '-' + buf + '-' + digest
}

function expectedContainerNames(runtime, context) {
  return [ expectedContainerName(runtime, context),
           legacyContainerName(runtime, context) ]
}

function expectedBufferContainerNames(runtime, context, bufferId) {
  return [ expectedBufferContainerName(runtime, context, bufferId),
           legacyBufferContainerName(runtime, context, bufferId) ]
}

function isExpectedContainerName(name, runtime, context) {
  return expectedContainerNames(runtime, context).includes(name)
}

function isExpectedBufferContainerName(name, runtime, context, bufferId) {
  return expectedBufferContainerNames(runtime, context, bufferId).includes(name)
}

function bufferIdentityStart(opts) {
  if (opts.bufferId == null && opts.workspaceId == null)
    return null
  const bufferId = opts.bufferId != null ? opts.bufferId : opts.workspaceId
  const workspaceId = opts.workspaceId != null ? opts.workspaceId : opts.bufferId

  validateIdentity(bufferId, '--buffer-id')
  validateIdentity(workspaceId, '--workspace-id')
  return { bufferId, workspaceId, explicitWorkspace: opts.workspaceId != null }
}

function bufferIdentityLookup(opts) {
  if (opts.bufferId == null && opts.workspaceId == null)
    return null
  const bufferId = opts.bufferId != null ? opts.bufferId : opts.workspaceId

  validateIdentity(bufferId, '--buffer-id')
  if (opts.workspaceId != null)
    validateIdentity(opts.workspaceId, '--workspace-id')
  return {
    bufferId,
    workspaceId: opts.workspaceId,
    explicitWorkspace: opts.workspaceId != null,
  }
}

// Lookup commands accept --workspace-id alone. Prefer a buffer directory with
// that exact id; otherwise find the unique buffer metadata whose workspace_id
// matches (start with both ids keys metadata by buffer_id, not workspace_id).
function resolveBufferIdentityLookup(runtime, opts) {
  const ident = bufferIdentityLookup(opts)

  if (ident == null || opts.bufferId != null || ident.explicitWorkspace == false)
    return ident
  const buffersDir = Path.join(runtime, 'opencode', 'buffers')
  const exact = Path.join(buffersDir, ident.bufferId)

  if (lstatSafe(exact) != null)
    return ident
  const matches = []
  const st = lstatSafe(buffersDir)

  if (st != null && st.isSymbolicLink() == false && st.isDirectory()) {
    let names = []

    try {
      names = Fs.readdirSync(buffersDir)
    }
    catch {
      names = []
    }
    for (const name of names) {
      if (BUFFER_ID_RE.test(name) == false)
        continue
      try {
        const meta = loadBufferMeta(Path.join(buffersDir, name), runtime, name)

        if (meta != null && meta.workspace_id == ident.workspaceId)
          matches.push(name)
      }
      catch {
      }
    }
  }
  if (matches.length == 1)
    return { bufferId: matches[0], workspaceId: ident.workspaceId, explicitWorkspace: true }
  if (matches.length > 1)
    throw new CliError('--workspace-id ' + ident.workspaceId
                       + ' matches multiple buffers (' + matches.sort().join(', ')
                       + '); pass --buffer-id', 2)
  return ident
}

function containerHome() {
  return CONTAINER_HOME
}

function containerAuthPath() {
  return CONTAINER_AUTH_PATH
}

function normalDir(dir) {
  let s = String(dir)

  while (s.length > 1 && s.endsWith('/'))
    s = s.slice(0, -1)
  return s
}

function expandHomePath(p, home) {
  if (p == '~')
    return home
  if (p.startsWith('~/'))
    return Path.join(home, p.slice(2))
  return p
}

function hasUnsafePathChars(text) {
  return /[\u0000-\u001f\u007f]/.test(text)
}

function validatePathSyntax(raw, label, home) {
  if (typeof raw != 'string' || raw.length == 0)
    throw new CliError(label + ': path must be a non-empty string', 2)
  if (hasUnsafePathChars(raw))
    throw new CliError(label + ': path contains control characters', 2)
  if (raw.includes(':'))
    throw new CliError(label + ": path contains ':' which is unsafe in docker -v mount arguments", 2)
  const rawExpanded = expandHomePath(raw, home)

  if (hasUnsafePathChars(rawExpanded))
    throw new CliError(label + ': path contains control characters', 2)
  if (rawExpanded.includes(':'))
    throw new CliError(label + ": path contains ':' which is unsafe in docker -v mount arguments", 2)
  if (rawExpanded.split('/').includes('..'))
    throw new CliError(label + ': path must not contain ".." segments: ' + rawExpanded, 2)
  const expanded = rawExpanded.startsWith('/') ? rawExpanded
    : Path.resolve(Process.cwd(), rawExpanded)
  const p = normalDir(Path.resolve(expanded))

  if (hasUnsafePathChars(p))
    throw new CliError(label + ': path contains control characters', 2)
  if (p.includes(':'))
    throw new CliError(label + ": path contains ':' which is unsafe in docker -v mount arguments", 2)

  if (p.length == 0 || p == '/')
    throw new CliError(label + ': path cannot be the filesystem root', 2)
  return p
}

function assertNoSymlinkComponents(p, label) {
  const abs = Path.resolve(p)
  const root = Path.parse(abs).root
  const parts = abs.slice(root.length).split(Path.sep).filter(Boolean)
  let cur = root
  let st = null

  for (let i = 0; i < parts.length; i++) {
    cur = Path.join(cur, parts[ i ])
    try {
      st = Fs.lstatSync(cur)
    }
    catch (err) {
      if (err.code == 'ENOENT')
        return null
      if (err.code == 'ENOTDIR')
        throw new CliError(label + ': path component is not a directory: ' + cur, 2)
      throw new CliError(label + ': cannot inspect ' + cur + ' (' + String(err.code || 'error') + ')', 2)
    }
    if (st.isSymbolicLink())
      throw new CliError(label + ': refusing symlink path component: ' + cur, 2)
    if (i < parts.length - 1 && st.isDirectory() == false)
      throw new CliError(label + ': path component is not a directory: ' + cur, 2)
  }
  return st
}

function canonicalizeHostPath(raw, label, home, opts = {}) {
  const p = validatePathSyntax(raw, label, home)
  const st = assertNoSymlinkComponents(p, label)

  if (st == null) {
    if (opts.mustExist)
      throw new CliError(label + ': path does not exist: ' + p, 2)
    return { path: p, st: null }
  }
  if (st.isSymbolicLink())
    throw new CliError(label + ': refusing symlink path: ' + p, 2)
  if (opts.kind == 'dir' && st.isDirectory() == false)
    throw new CliError(label + ': not a directory: ' + p, 2)
  if (opts.kind == 'file' && st.isFile() == false)
    throw new CliError(label + ': not a regular file: ' + p, 2)
  let real

  try {
    real = Fs.realpathSync(p)
  }
  catch (err) {
    throw new CliError(label + ': cannot resolve path ' + p + ' (' + String(err.code || 'error') + ')', 2)
  }
  return { path: normalDir(real), st }
}

function canonicalizeIfExists(raw, label, home, kind) {
  const r = canonicalizeHostPath(raw, label, home, {})

  if (r.st == null)
    return null
  if (kind == 'dir' && r.st.isDirectory() == false)
    return null
  if (kind == 'file' && r.st.isFile() == false)
    return null
  return r.path
}

function normalizeMountPath(p, home) {
  const baseHome = home || Process.env.HOME || CONTAINER_HOME

  return canonicalizeHostPath(p, 'mount path', baseHome, { kind: 'dir' }).path
}

function isExistingDir(p) {
  try {
    return Fs.statSync(p).isDirectory()
  }
  catch {
    return false
  }
}

function isExistingFile(p) {
  try {
    return Fs.statSync(p).isFile()
  }
  catch {
    return false
  }
}

// Mirrors js/main-code-mounts.mjs builtin candidates (same paths and ro flags).
function builtinMounts(home) {
  const h = normalDir(home)

  return [
    { src: h + '/fresh/main' },
    { src: h + '/src/review' },
    { src: h + '/src/review2' },
    { src: h + '/src/trich' },
    { src: h + '/src/uoc' },
    { src: h + '/src/bin' },
    { src: h + '/src/conventions' },
    { src: h + '/sessions' },
    { src: h + '/alts/main/openvas/plugins', ro: 1 },
    { src: h + '/alts/main/gvm/cert-data', ro: 1 },
    { src: h + '/alts/main/gvm/scap-data', ro: 1 },
    { src: h + '/alts/main/gvm/data-objects/gvmd/22.04', ro: 1 },
    { src: h + '/src/opencode', ro: 1 },
  ]
}

function normalizeExtraEntry(spec, home) {
  let path = null
  let ro = 0
  let value = 1

  if (typeof spec == 'string')
    path = spec
  else if (spec && typeof spec == 'object' && Array.isArray(spec) == false
           && typeof spec.path == 'string')
    path = spec.path
  else
    return null
  if (path.length == 0)
    return null
  if (spec && typeof spec == 'object') {
    if (spec.ro != null && typeof spec.ro != 'boolean' && spec.ro !== 0 && spec.ro !== 1)
      return null
    if (spec.value != null && typeof spec.value != 'boolean'
        && spec.value !== 0 && spec.value !== 1)
      return null
    ro = spec.ro ? 1 : 0
    value = spec.value == null ? 1 : (spec.value ? 1 : 0)
  }
  const baseHome = home || Process.env.HOME || CONTAINER_HOME

  validatePathSyntax(path, 'extra mount path', baseHome)
  let canon

  try {
    canon = canonicalizeHostPath(path, 'extra mount path', baseHome, { kind: 'dir' })
  }
  catch (err) {
    // Disabled candidates are offered only as unchecked options and are never
    // mounted; ignore stale/non-mountable entries (e.g. a symlink path left in
    // the profile) instead of blocking every Code buffer launch. Enabled
    // candidates (value 1) and explicit selections keep the strict refusal.
    if (value == 0 && err instanceof CliError && err.code == 2)
      return null
    throw err
  }

  return { src: canon.path, ro, value }
}

function extrasList(home, added) {
  const out = []
  const seen = new Set()

  for (const m of builtinMounts(home)) {
    const canon = canonicalizeHostPath(m.src, 'builtin candidate', home, {})
    const src = canon.path

    if (seen.has(src))
      continue
    seen.add(src)
    out.push({ src, ro: m.ro ? 1 : 0, value: m.value == null ? 1 : (m.value ? 1 : 0) })
  }
  for (const spec of added || []) {
    const e = normalizeExtraEntry(spec, home)

    if (e == null || seen.has(e.src))
      continue
    seen.add(e.src)
    out.push(e)
  }
  return out
}

function candidateList(workingDir, home, exists, added) {
  const work = normalDir(Path.resolve(workingDir))
  const homeDir = normalDir(Path.resolve(home || Process.env.HOME || CONTAINER_HOME))
  const check = exists || isExistingDir

  return extrasList(homeDir, added)
    .filter(m => check(m.src))
    .filter(m => m.src != work)
    .map(m => {
      let label = m.src

      if (label.startsWith(homeDir + '/'))
        label = '~' + label.slice(homeDir.length)
      return { path: m.src, label, ro: m.ro, value: m.value }
    })
}

function selectExtraMounts(o) {
  const home = normalDir(Path.resolve(o.home))
  const workRaw = Path.resolve(o.work)
  const work = isExistingDir(workRaw) ? normalDir(Fs.realpathSync(workRaw)) : normalDir(workRaw)
  const existing = extrasList(home, o.added)
    .filter(m => isExistingDir(m.src))
    .filter(m => m.src != work)
  let ordered

  if (o.selected != null) {
    const wanted = new Map()

    for (const p of o.selected) {
      const canon = canonicalizeHostPath(p, '--selected', home, { kind: 'dir' })
      const src = canon.path

      if (src == work)
        throw new CliError('--selected refuses the workspace directory: ' + src, 2, 'refused')
      const known = existing.find(m => m.src == src)

      if (known == null) {
        let overlap = isPathInside(src, work) || isPathInside(work, src)

        if (overlap == false) {
          for (const m of existing) {
            if (isPathInside(src, m.src) || isPathInside(m.src, src)) {
              overlap = true
              break
            }
          }
        }
        throw new CliError('--selected path ' + (overlap ? 'overlaps' : 'is not')
                           + ' a known Trich candidate: ' + p + ' (resolved ' + src
                           + '); only builtins and code.mounts.extra candidates may be selected',
                           2, 'refused')
      }
      wanted.set(src, known)
    }
    ordered = existing.filter(m => wanted.has(m.src))
  }
  else {
    ordered = existing.filter(m => m.value == 1)
  }
  // Like original Bred, selected dirs may overlap the buffer cwd or each
  // other; Docker bind mounts layer deterministically in argument order.
  const deduped = []
  const seen = new Set()

  for (const m of ordered) {
    if (seen.has(m.src))
      continue
    seen.add(m.src)
    deduped.push({ src: m.src, ro: m.ro ? 1 : 0 })
  }
  const sorted = deduped.slice().sort((a, b) => (a.src < b.src ? -1 : a.src > b.src ? 1 : 0))

  return {
    ordered: deduped.map(m => ({ path: m.src, ro: m.ro })),
    selected: sorted.map(m => ({ path: m.src, ro: m.ro })),
  }
}

function mountsCanon(list) {
  const arr = (list || []).map(m => ({ path: m.path, ro: m.ro ? 1 : 0 }))

  arr.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0))
  return JSON.stringify(arr)
}

function validateContainerDestPath(dest, label) {
  if (typeof dest != 'string' || dest.length == 0)
    throw new CliError(label + ': mount destination must be a non-empty string', 2)
  if (/[\u0000-\u001f\u007f:]/.test(dest))
    throw new CliError(label + ': mount destination contains unsafe characters: ' + dest, 2)
  if (dest.startsWith('/') == false)
    throw new CliError(label + ': mount destination must be absolute: ' + dest, 2)
  if (dest.split('/').includes('..'))
    throw new CliError(label + ': mount destination must not contain "..": ' + dest, 2)
  const p = normalDir(Path.posix.normalize(dest))

  if (p == '/')
    throw new CliError(label + ': mount destination cannot be the filesystem root', 2)
  return p
}

function validateMountEntries(entries) {
  const out = []
  const seenSrc = new Set()
  const coreLabels = new Set([ 'workspace', 'selected', 'worktree', 'data', 'auth' ])

  for (const e of entries) {
    const label = e.label || 'mount'
    const dest = validateContainerDestPath(e.dest || e.src, label)

    if (typeof e.src != 'string' || e.src.length == 0)
      throw new CliError(label + ': mount source must be a non-empty string', 2)
    const src = validatePathSyntax(e.src, label, '/')
    const st = assertNoSymlinkComponents(src, label)

    if (st != null) {
      if (e.kind == 'dir' && st.isDirectory() == false)
        throw new CliError((e.label || 'mount') + ': not a directory: ' + src, 2)
      if (e.kind == 'file' && st.isFile() == false)
        throw new CliError((e.label || 'mount') + ': not a regular file: ' + src, 2)
    }
    if (seenSrc.has(src))
      throw new CliError('duplicate mount source ' + src + '; refusing duplicate mounts', 2)
    seenSrc.add(src)
    out.push({
      src,
      dest,
      ro: e.ro ? 1 : 0,
      label: e.label || 'mount',
      kind: e.kind || null,
    })
  }
  for (let i = 0; i < out.length; i++) {
    const a = out[ i ]

    for (let j = i + 1; j < out.length; j++) {
      const b = out[ j ]

      // A buffer cwd can be $HOME, /, or any ancestor of state/selected dirs;
      // nested bind mounts are intentional and applied in mount order. Only
      // exact duplicate destinations (different sources at the same target)
      // are unresolvable.
      if (a.dest == b.dest)
        throw new CliError('duplicate mount destination ' + a.dest
                           + '; refusing container-breaking mounts', 2)
    }
  }
  return out
}

function mountArgFor(m) {
  if (m == null || typeof m != 'object')
    throw new CliError('mount entry must be an object', 2)
  const src = validatePathSyntax(m.src, 'mount source', '/')
  const st = assertNoSymlinkComponents(src, 'mount source')

  if (st != null && st.isDirectory() == false && st.isFile() == false)
    throw new CliError('mount source is not a regular file or directory: ' + src, 2)
  const dest = validateContainerDestPath(m.dest || m.src, 'mount destination')

  return src + ':' + dest + (m.ro ? ':ro' : '')
}

function buildBufferMountList(o) {
  const baseHome = o.home != null ? o.home : (Process.env.HOME || CONTAINER_HOME)
  const home = canonicalizeHostPath(baseHome, '--home', Process.env.HOME || CONTAINER_HOME,
                                    { kind: 'dir' }).path
  const workInfo = canonicalizeHostPath(o.work, '--cwd', home,
                                        { mustExist: true, kind: 'dir' })
  const work = workInfo.path
  const dataInfo = canonicalizeHostPath(o.dataDir, '--data-dir', home, { kind: 'dir' })
  const dataDir = dataInfo.path
  const authInfo = canonicalizeHostPath(o.authPath, '--auth-path', home, { kind: 'file' })
  const authPath = authInfo.path
  const list = [ { src: work, dest: work, label: 'workspace', kind: 'dir' } ]
  const selectedSeen = new Set()

  for (const m of o.selectedMounts || []) {
    const info = canonicalizeHostPath(m.path, 'selected mount', home,
                                      { mustExist: true, kind: 'dir' })

    if (selectedSeen.has(info.path))
      continue
    selectedSeen.add(info.path)
    list.push({ src: info.path, dest: info.path, ro: m.ro ? 1 : 0,
                label: 'selected', kind: 'dir' })
  }
  const gitignore = canonicalizeIfExists(Path.join(home, '.gitignore'),
                                         '.gitignore mount', home, 'file')

  if (gitignore != null)
    list.push({ src: gitignore, dest: CONTAINER_HOME + '/.gitignore', ro: 1,
                label: 'gitignore', kind: 'file' })
  list.push({ src: dataDir, dest: CONTAINER_DATA_DIR, label: 'data', kind: 'dir' })
  list.push({ src: authPath, dest: CONTAINER_AUTH_PATH, ro: 1, label: 'auth', kind: 'file' })
  if (o.worktreeDir) {
    const wtInfo = canonicalizeHostPath(o.worktreeDir, '--worktree-dir', home, { kind: 'dir' })

    list.push({ src: wtInfo.path, dest: wtInfo.path, label: 'worktree', kind: 'dir' })
  }
  const configFile = canonicalizeIfExists(Path.join(home, '.config', 'opencode', 'opencode.json'),
                                          'config mount', home, 'file')

  if (configFile != null)
    list.push({ src: configFile, dest: CONTAINER_HOME + '/.config/opencode/opencode.json',
                ro: 1, label: 'config', kind: 'file' })
  const agents = canonicalizeIfExists(Path.join(work, 'agents'), 'agents mount', home, 'dir')

  if (agents != null)
    list.push({ src: agents, dest: CONTAINER_HOME + '/.config/opencode/agent', ro: 1,
                label: 'agents', kind: 'dir' })
  return validateMountEntries(list).map(m => ({
    src: m.src,
    dest: m.dest,
    ro: m.ro,
  }))
}

function buildBufferMountArgs(o) {
  const args = []

  for (const m of buildBufferMountList(o))
    args.push('-v', mountArgFor(m))
  return args
}

function containerLimitArgs() {
  const memory = Process.env.TRICH_CODE_MEMORY || DEFAULT_CONTAINER_MEMORY
  const swap = Process.env.TRICH_CODE_SWAP || memory

  return [ '--memory', memory, '--memory-swap', swap,
           '--pids-limit', Process.env.TRICH_CODE_PIDS || DEFAULT_CONTAINER_PIDS ]
}

function refNameFor(home, src) {
  let rel = src

  if (src.startsWith(home + '/'))
    rel = src.slice(home.length + 1)
  return rel.split('/').join('-')
}

function buildBufferConfig(o) {
  const home = normalDir(Path.resolve(o.home))
  const work = normalDir(Path.resolve(o.work))
  const refs = {
    workspace: {
      path: work,
      description: 'Writable workspace directory mounted into the agent container for this session.',
    },
    worktrees: {
      path: o.worktreeDir,
      description: 'Writable worktree root mounted into the agent container for this session.',
    },
  }

  for (const m of o.selectedMounts || []) {
    const key = refNameFor(home, m.path)

    if (Object.prototype.hasOwnProperty.call(refs, key) == false) {
      refs[ key ] = {
        path: m.path,
        description: m.ro
          ? 'Read-only directory mounted into the agent container for this session.'
          : 'Writable directory mounted into the agent container for this session.',
      }
    }
  }
  return {
    websearch: { provider: 'exa' },
    references: refs,
    permission: {
      external_directory: 'allow',
      websearch: 'allow',
      read: { [ CONTAINER_AUTH_PATH ]: 'deny' },
      edit: { [ CONTAINER_AUTH_PATH ]: 'deny' },
      bash: {
        'docker *': 'deny',
        'podman *': 'deny',
        'docker-compose *': 'deny',
        'nerdctl *': 'deny',
      },
    },
    providers: {
      goat: { settings: { headerTimeout: 60000, chunkTimeout: 60000 } },
      ollama: { settings: { headerTimeout: 60000 } },
      openrouter: { settings: { headerTimeout: 60000 } },
      deepinfra: { settings: { headerTimeout: 60000 } },
      synthetic: { settings: { headerTimeout: 60000 } },
    },
  }
}

function buildBufferRunArgs(o) {
  const args = [
    'run', '-d', '--rm', '--name', o.name,
    '-p', '127.0.0.1:' + (o.port == null ? '' : String(o.port)) + ':' + String(CONTAINER_PORT),
    '--label', 'trich.code=1',
    '--label', 'trich.pid=' + String(Process.pid),
    '--label', 'trich.opencode=1',
    '--label', 'trich.component=opencode',
    '--label', 'trich.runtime=' + o.rhash,
    '--label', 'trich.context=' + o.context,
    '--label', 'trich.work=' + o.work,
    '--label', 'trich.buffer=' + o.bufferId,
    '--label', 'trich.workspace=' + o.workspaceId,
    ...containerLimitArgs(),
  ]

  args.push(...buildBufferMountArgs({
    work: o.work,
    dataDir: o.dataDir,
    authPath: o.authPath,
    worktreeDir: o.worktreeDir,
    home: o.home,
    selectedMounts: o.selectedMounts,
  }))
  args.push(
    '-e', 'BRED_WORKTREE_ROOT=' + o.worktreeDir,
    '-e', 'BRED_WORKSPACE=' + o.workspaceId,
    '-e', 'TRICH_BUFFER_ID=' + o.bufferId,
    '-e', 'EXA_API_KEY',
    '-e', 'OPENCODE_WEBSEARCH_PROVIDER=' + (Process.env.OPENCODE_WEBSEARCH_PROVIDER || 'exa'),
    '-e', 'OPENCODE_ENABLE_EXA=' + (Process.env.OPENCODE_ENABLE_EXA || 'true'),
    '-e', 'OPENCODE_LOG_LEVEL=' + (Process.env.OPENCODE_LOG_LEVEL || 'DEBUG'),
    '-e', 'OPENCODE_PASSWORD',
    '-e', 'OPENCODE_CONFIG_CONTENT=' + JSON.stringify(o.config),
  )
  if (o.tz.length > 0)
    args.push('-e', 'TZ=' + o.tz)
  if (o.opencodeBin) {
    // --entrypoint replaces the image ENTRYPOINT (tini), so request runtime
    // init as PID 1 to preserve orphan reaping/signal forwarding.
    args.push('--init', '--entrypoint', o.opencodeBin)
  }
  args.push(o.image, 'serve', '--hostname=0.0.0.0', '--port=' + String(CONTAINER_PORT))
  return args
}

function validateRuntimePath(runtime, create) {
  let st = lstatSafe(runtime)

  if (st == null) {
    if (create == false)
      return null
    try {
      Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
      Fs.chmodSync(runtime, 0o700)
      st = Fs.lstatSync(runtime)
    }
    catch (err) {
      throw new CliError('cannot create runtime directory ' + runtime + ': ' + err.message, 1)
    }
  }
  if (st.isSymbolicLink() || st.isDirectory() == false)
    throw new CliError('runtime path is not a directory (symlinks refused): ' + runtime, 2)
  if (st.uid != Process.geteuid())
    throw new CliError('runtime directory is not owned by current user: ' + runtime, 2)
  if ((st.mode & 0o777) != 0o700)
    throw new CliError('runtime directory permissions must be 0700 (got ' + modeOct(st)
                       + '): ' + runtime + ' (chmod 700 ' + runtime + ')', 2)
  return st
}

function ensurePrivateDir(dir, label) {
  let st = lstatSafe(dir)

  if (st == null) {
    try {
      Fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
      Fs.chmodSync(dir, 0o700)
      st = Fs.lstatSync(dir)
    }
    catch (err) {
      throw new CliError('cannot create ' + label + ' ' + dir + ': ' + err.message, 1)
    }
  }
  if (st.isSymbolicLink() || st.isDirectory() == false)
    throw new CliError(label + ' is not a directory (symlinks refused): ' + dir, 2)
  if (st.uid != Process.geteuid())
    throw new CliError(label + ' is not owned by current user: ' + dir, 2)
  if ((st.mode & 0o777) != 0o700)
    throw new CliError(label + ' permissions must be 0700 (got ' + modeOct(st)
                       + '): ' + dir, 2)
  return st
}

// Trich/Electron creates worktree roots with ordinary user-owned modes
// (0755/0775); launcher-created roots still default to 0700.
const WORKTREE_SAFE_MODES = new Set([ 0o700, 0o750, 0o755, 0o775 ])

function ensureWorktreeRoot(dir, label) {
  const parsed = assertNoSymlinkComponents(Path.resolve(dir), label)
  let st = parsed != null ? parsed : lstatSafe(dir)

  if (st == null) {
    try {
      Fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
      Fs.chmodSync(dir, 0o700)
      st = Fs.lstatSync(dir)
    }
    catch (err) {
      throw new CliError('cannot create ' + label + ' ' + dir + ': ' + err.message, 1)
    }
  }
  if (st.isSymbolicLink() || st.isDirectory() == false)
    throw new CliError(label + ' is not a directory (symlinks refused): ' + dir, 2)
  if (st.uid != Process.geteuid())
    throw new CliError(label + ' is not owned by current user: ' + dir, 2)
  const mode = st.mode & 0o7777

  if (WORKTREE_SAFE_MODES.has(mode) == false)
    throw new CliError(label + ' permissions must be one of 0700/0750/0755/0775 '
                       + '(got ' + modeOct(st) + '): ' + dir, 2)
  return st
}

function requirePrivateFile(path, label) {
  const st = lstatSafe(path)

  if (st == null)
    return null
  if (st.isSymbolicLink() || st.isFile() == false)
    throw new CliError('refusing non-regular ' + label + ' path: ' + path, 2)
  if (st.uid != Process.geteuid())
    throw new CliError(label + ' is not owned by current user: ' + path, 2)
  if ((st.mode & 0o077) != 0)
    throw new CliError(label + ' permissions must not allow group/other access (got '
                       + modeOct(st) + '): ' + path, 2)
  return st
}

function readPrivateFile(path, label, maxBytes = 1024 * 1024) {
  const st = requirePrivateFile(path, label)

  if (st == null)
    return null
  if (st.size > maxBytes)
    throw new CliError(label + ' is too large: ' + path, 2)
  let fd

  try {
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW)
  }
  catch (err) {
    throw new CliError('cannot open ' + label + ' ' + path + ': ' + err.message, 2)
  }
  try {
    const fst = Fs.fstatSync(fd)

    if (fst.isFile() == false || fst.uid != Process.geteuid())
      throw new CliError('refusing ' + label + ' changed during read: ' + path, 2)
    return Fs.readFileSync(fd, 'utf8')
  }
  finally {
    Fs.closeSync(fd)
  }
}

function writePrivateFile(path, content, label) {
  const st = lstatSafe(path)

  if (st != null) {
    if (st.isSymbolicLink() || st.isFile() == false)
      throw new CliError('refusing non-regular ' + label + ' path: ' + path, 2)
    if (st.uid != Process.geteuid())
      throw new CliError(label + ' is not owned by current user: ' + path, 2)
    if ((st.mode & 0o077) != 0)
      throw new CliError(label + ' permissions must not allow group/other access: ' + path, 2)
    Fs.unlinkSync(path)
  }
  let fd

  try {
    fd = Fs.openSync(path,
      Fs.constants.O_WRONLY | Fs.constants.O_CREAT | Fs.constants.O_EXCL | O_NOFOLLOW,
      0o600)
  }
  catch (err) {
    throw new CliError('cannot create ' + label + ' ' + path + ': ' + err.message, 1)
  }
  try {
    Fs.writeFileSync(fd, content)
    Fs.fchmodSync(fd, 0o600)
  }
  finally {
    Fs.closeSync(fd)
  }
}

function removePrivateFile(path, label) {
  const st = lstatSafe(path)

  if (st == null)
    return false
  if (st.isSymbolicLink() || st.isFile() == false)
    throw new CliError('refusing to remove non-regular ' + label + ' path: ' + path, 2)
  if (st.uid != Process.geteuid())
    throw new CliError('refusing to remove ' + label + ' not owned by current user: ' + path, 2)
  Fs.unlinkSync(path)
  return true
}

function ensureLogFile(metadataDir) {
  const logPath = Path.join(metadataDir, 'opencode.log')
  const st = requirePrivateFile(logPath, 'opencode log')

  if (st == null) {
    let fd

    try {
      fd = Fs.openSync(logPath,
        Fs.constants.O_WRONLY | Fs.constants.O_CREAT | Fs.constants.O_EXCL | O_NOFOLLOW,
        0o600)
    }
    catch (err) {
      throw new CliError('cannot create opencode log ' + logPath + ': ' + err.message, 1)
    }
    Fs.fchmodSync(fd, 0o600)
    Fs.closeSync(fd)
  }
  return logPath
}

function appendLog(logPath, text) {
  const clean = redact(text)

  if (clean.length == 0)
    return
  const st = requirePrivateFile(logPath, 'opencode log')
  let fd

  if (st == null) {
    fd = Fs.openSync(logPath,
      Fs.constants.O_WRONLY | Fs.constants.O_CREAT | Fs.constants.O_EXCL | O_NOFOLLOW
        | Fs.constants.O_APPEND,
      0o600)
  }
  else {
    fd = Fs.openSync(logPath,
      Fs.constants.O_WRONLY | Fs.constants.O_CREAT | Fs.constants.O_APPEND | O_NOFOLLOW,
      0o600)
  }
  try {
    Fs.writeFileSync(fd, clean)
    Fs.fchmodSync(fd, 0o600)
  }
  finally {
    Fs.closeSync(fd)
  }
}

function findOnPath(name, env = Process.env) {
  const dirs = (env.PATH || '').split(':').filter(Boolean)

  for (const dir of dirs) {
    const candidate = Path.join(dir, name)

    try {
      const st = Fs.statSync(candidate)

      if (st.isFile() && (st.mode & 0o111) != 0)
        return candidate
    }
    catch {
    }
  }
  return null
}

function validateRuntimeKind(kind) {
  if (kind != 'auto' && kind != 'docker' && kind != 'podman')
    throw new CliError('invalid --runtime-kind: ' + kind + ' (use auto, docker, or podman)', 2)
  return kind
}

function detectRuntime(kind) {
  validateRuntimeKind(kind)
  if (kind == 'auto') {
    for (const name of [ 'docker', 'podman' ]) {
      const path = findOnPath(name)

      if (path)
        return { kind: name, path }
    }
    throw new CliError('no container runtime available: neither docker nor podman found on PATH '
                       + '(install/provide docker or podman, or pass --runtime-kind docker|podman)', 1)
  }
  const path = findOnPath(kind)

  if (path == null)
    throw new CliError('container runtime "' + kind + '" not found on PATH '
                       + '(install/provide ' + kind + ' or pass --runtime-kind auto|docker|podman)', 1)
  return { kind, path }
}

function findRecordedRuntime(kind) {
  if (kind != 'docker' && kind != 'podman')
    throw new CliError('invalid recorded container runtime: ' + kind, 2)
  const path = findOnPath(kind)

  if (path == null)
    throw new CliError('recorded container runtime "' + kind + '" not found on PATH; '
                       + 'cannot inspect or verify the container', 1)
  return { kind, path }
}

function runRuntime(runtimePath, args, opts = {}) {
  const options = {
    encoding: 'utf8',
    env: opts.env || Process.env,
    maxBuffer: 8 * 1024 * 1024,
    stdio: [ 'ignore', 'pipe', 'pipe' ],
  }

  if (opts.timeoutMs != null && opts.timeoutMs > 0)
    options.timeout = opts.timeoutMs
  const r = spawnSync(runtimePath, args, options)

  if (r.error) {
    return {
      ok: false,
      status: null,
      signal: null,
      stdout: r.stdout || '',
      stderr: r.stderr || '',
      error: r.error.code == 'ETIMEDOUT'
        ? 'timed out' + (opts.timeoutMs ? ' after ' + opts.timeoutMs + 'ms' : '')
        : r.error.message,
    }
  }
  return {
    ok: r.status == 0,
    status: r.status == null ? 1 : r.status,
    signal: r.signal || null,
    stdout: r.stdout || '',
    stderr: r.stderr || '',
    error: null,
  }
}

function runtimeTail(r, limit = 500) {
  const raw = r ? ((r.stderr || '') + (r.stdout || '')) : ''
  const compact = redact(raw).replace(/\s+/g, ' ').trim()

  return compact.length > limit ? compact.slice(-limit) : compact
}

function inspectContainer(rt, name) {
  const res = runRuntime(rt.path,
    [ 'inspect', '--format={{json .}}', name ], { timeoutMs: 5000 })

  if (res.error != null)
    throw new CliError('container inspect failed: ' + redact(res.error), 1)
  if (res.status != 0)
    return { exists: false, running: false, status: '', labelsKnown: false, labels: {}, pid: null }
  let parsed = null

  try {
    const obj = JSON.parse(res.stdout.trim())

    parsed = Array.isArray(obj) ? (obj.length === 1 ? obj[ 0 ] : null) : obj
  }
  catch {
    parsed = null
  }
  if (parsed == null || typeof parsed != 'object' || Array.isArray(parsed))
    return { exists: true, running: false, status: '', labelsKnown: false, labels: {}, pid: null }
  const state = parsed.State != null && typeof parsed.State == 'object' ? parsed.State : null
  const config = parsed.Config != null && typeof parsed.Config == 'object' ? parsed.Config : null
  const status = state != null && typeof state.Status == 'string' ? state.Status.trim() : ''
  const rawLabels = config != null ? config.Labels : undefined
  let labels = {}
  let labelsKnown = false

  if (rawLabels === null || rawLabels === undefined) {
    labels = {}
    labelsKnown = true
  }
  else if (typeof rawLabels == 'object' && Array.isArray(rawLabels) == false) {
    for (const k of Object.keys(rawLabels))
      labels[ k ] = rawLabels[ k ] == null ? '' : String(rawLabels[ k ])
    labelsKnown = true
  }
  let pid = null
  const rawPid = state != null ? state.Pid : null
  let pidText = null

  if (typeof rawPid == 'number')
    pidText = String(rawPid)
  else if (typeof rawPid == 'string')
    pidText = rawPid.trim()
  if (pidText != null && /^[0-9]+$/.test(pidText)) {
    const n = Number(pidText)

    if (Number.isSafeInteger(n) && n > 0)
      pid = n
  }
  return { exists: true, running: status == 'running', status, labelsKnown, labels, pid }
}

function labelsOwned(labels, rhash, context, work) {
  return Boolean(labels) &&
    labels[ 'trich.opencode' ] == '1' &&
    labels[ 'trich.runtime' ] == rhash &&
    labels[ 'trich.context' ] == context &&
    labels[ 'trich.work' ] == work
}

function labelsOwnedBuffer(labels, rhash, context, work, bufferId, workspaceId) {
  return labelsOwned(labels, rhash, context, work) &&
    labels[ 'trich.buffer' ] == bufferId &&
    labels[ 'trich.workspace' ] == workspaceId
}

function containerNameValid(name) {
  return typeof name == 'string' &&
    /^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/.test(name)
}

function parseLoopbackPort(output) {
  const lines = String(output || '').split(/\r?\n/).map(l => l.trim()).filter(l => l.length > 0)

  if (lines.length == 0)
    return { ok: false, why: 'empty port output' }
  let found = null

  for (const line of lines) {
    const m = /^127\.0\.0\.1:([0-9]+)$/.exec(line)

    if (m == null)
      return { ok: false, why: 'non-loopback or unparsable port binding: ' + redact(line) }
    const port = Number(m[ 1 ])

    if (Number.isInteger(port) == false || port < 1 || port > 65535)
      return { ok: false, why: 'invalid published port: ' + m[ 1 ] }
    if (found != null && found != port)
      return { ok: false, why: 'multiple published ports returned: ' + redact(lines.join(', ')) }
    found = port
  }
  return { ok: true, port: found }
}

async function discoverPort(rt, name, opts = {}) {
  const attempts = opts.attempts || 50
  let last = null

  for (let i = 0; i < attempts; i++) {
    const r = runRuntime(rt.path, [ 'port', name, String(CONTAINER_PORT) ], { timeoutMs: 5000 })

    if (r.error != null)
      throw new CliError('container port discovery failed: ' + redact(r.error), 1)
    if (r.status == 0 && r.stdout.trim().length > 0) {
      const parsed = parseLoopbackPort(r.stdout)

      if (parsed.ok == false)
        throw new CliError('refusing non-loopback container port for ' + name + ': ' + parsed.why, 2)
      return parsed.port
    }
    last = r
    if (i + 1 < attempts)
      await sleep(100)
  }
  throw new CliError('could not discover loopback port ' + CONTAINER_PORT + ' for container '
                     + name + ': ' + (runtimeTail(last) || 'no output'), 1)
}

function basicAuth(password) {
  return 'Basic ' + Buffer.from('opencode:' + password).toString('base64')
}

function healthTimeoutMs(defaultMs, envName) {
  const raw = Process.env[ envName ]

  if (raw != null && /^[0-9]+$/.test(raw)) {
    const n = Number(raw)

    if (Number.isSafeInteger(n) && n > 0)
      return n
  }
  return defaultMs
}

async function checkHealth(url, password, timeoutMs, rt, name, logPath) {
  const deadline = Date.now() + timeoutMs
  let lastErr = ''
  let attempts = 0

  while (Date.now() <= deadline) {
    if (attempts > 0 && rt && name && attempts % 10 == 0) {
      const info = inspectContainer(rt, name)

      if (info.exists == false)
        return { ok: false, why: 'container exited during health check' }
      if (info.running == false)
        return { ok: false, why: 'container not running during health check (state: '
                             + (info.status || 'unknown') + ')' }
    }
    attempts += 1
    try {
      const res = await fetch(url + '/api/info', {
        headers: { authorization: basicAuth(password) },
        signal: AbortSignal.timeout(2000),
      })
      const text = await res.text().catch(() => '')

      if (res.status == 200) {
        let info = null

        try { info = JSON.parse(text) } catch {}
        const rawVersion = info && typeof info.version == 'string' ? info.version
          : info && typeof info.opencode_version == 'string' ? info.opencode_version : ''
        const version = /^[A-Za-z0-9._+-]{0,64}$/.test(rawVersion) ? rawVersion : ''

        return { ok: true, version, info }
      }
      lastErr = 'HTTP ' + res.status
    }
    catch (err) {
      lastErr = err && err.name == 'TimeoutError' ? 'timeout'
        : err && err.message ? err.message : String(err)
    }
    if (Date.now() >= deadline)
      break
    await sleep(100)
  }
  return {
    ok: false,
    why: 'timed out after ' + String(timeoutMs) + 'ms waiting for ' + url + '/api/info'
         + (lastErr ? ' (last error: ' + redact(lastErr) + ')' : ''),
  }
}

function hostAuthPath(homeOpt) {
  const home = homeOpt != null ? homeOpt : (Process.env.HOME || '')

  if (home.length == 0)
    return ''
  return Path.join(home, '.local', 'share', 'opencode', 'auth.json')
}

function readHostAuthKeys(fileOpt) {
  const file = fileOpt !== undefined ? fileOpt : hostAuthPath()

  if (file.length == 0)
    return []
  let text

  try {
    text = Fs.readFileSync(file, 'utf8')
  }
  catch {
    return []
  }
  let json

  try {
    json = JSON.parse(text)
  }
  catch {
    return []
  }
  if (json == null || typeof json != 'object' || Array.isArray(json))
    return []
  const out = []
  const skipKeys = new Set([ 'type', 'id', 'integrationID', 'label', 'providerID' ])
  const registerValue = node => {
    if (typeof node == 'string') {
      if (node.length > 0)
        registerSecret(node)
      return
    }
    if (Array.isArray(node)) {
      for (const item of node)
        registerValue(item)
      return
    }
    if (node && typeof node == 'object') {
      for (const key of Object.keys(node)) {
        if (skipKeys.has(key))
          continue
        registerValue(node[ key ])
      }
    }
  }

  for (const id of Object.keys(json)) {
    const value = json[ id ]

    registerValue(value)
    if (value && value.type == 'api' && typeof value.key == 'string' && value.key.length > 0) {
      registerSecret(value.key)
      out.push({ integrationID: id, key: value.key })
    }
  }
  return out
}

function registerAuthSecretsForPath(authPath) {
  if (typeof authPath != 'string' || authPath.length == 0)
    return
  try {
    readHostAuthKeys(authPath)
  }
  catch {
  }
}

async function seedCredentials(url, password, logPath, keysOpt) {
  const keys = keysOpt !== undefined ? keysOpt : readHostAuthKeys()
  const auth = basicAuth(password)

  for (const entry of keys) {
    const id = 'cred_legacy_' + entry.integrationID.replace(/[^a-zA-Z0-9._-]/g, '_')
    const headers = { 'content-type': 'application/json', authorization: auth }
    const body = JSON.stringify({
      id,
      integrationID: entry.integrationID,
      label: 'API key',
      value: { type: 'key', key: entry.key },
    })

    try {
      let res = await fetch(url + '/api/credential', {
        method: 'POST',
        headers,
        signal: AbortSignal.timeout(10000),
        body,
      })

      await res.text().catch(() => '')
      if (res.status == 409) {
        const del = await fetch(url + '/api/credential/' + encodeURIComponent(id), {
          method: 'DELETE',
          headers,
          signal: AbortSignal.timeout(10000),
        })

        await del.text().catch(() => '')
        res = await fetch(url + '/api/credential', {
          method: 'POST',
          headers,
          signal: AbortSignal.timeout(10000),
          body,
        })
        await res.text().catch(() => '')
      }
      if (res.ok == false) {
        const msg = 'trich-opencode: credential seed failed for ' + entry.integrationID
                    + ': HTTP ' + String(res.status) + '\n'

        appendLogSafe(logPath, '[trich-opencode] ' + msg.slice('trich-opencode: '.length))
        Process.stderr.write(msg)
      }
      else {
        appendLogSafe(logPath, '[trich-opencode] credential seeded for ' + entry.integrationID + '\n')
      }
    }
    catch {
      const msg = 'trich-opencode: credential seed failed for ' + entry.integrationID + '\n'

      appendLogSafe(logPath, '[trich-opencode] ' + msg.slice('trich-opencode: '.length))
      Process.stderr.write(msg)
    }
  }
}

function appendLogSafe(logPath, text) {
  if (logPath == null)
    return
  try {
    appendLog(logPath, text)
  }
  catch {
  }
}

function touchFile(path) {
  let fd

  try {
    fd = Fs.openSync(path, 'a')
  }
  catch {
    return
  }
  Fs.closeSync(fd)
}

function imageInputPaths() {
  return [
    Path.join(ROOT, 'docker', 'opencode'),
    Path.join(ROOT, 'bin', 'trich-subsession.mjs'),
    Path.join(ROOT, 'bin', 'trich-subsession-lib.mjs'),
    Path.join(ROOT, '.dockerignore'),
  ]
}

function pathNewerThan(path, stampMs) {
  let st

  try {
    st = Fs.statSync(path)
  }
  catch {
    return false
  }
  if (st.mtimeMs > stampMs)
    return true
  if (st.isDirectory() == false)
    return false
  const stack = [ path ]

  while (stack.length > 0) {
    const dir = stack.pop()
    let entries

    try {
      entries = Fs.readdirSync(dir, { withFileTypes: true })
    }
    catch {
      continue
    }
    for (const entry of entries) {
      const p = Path.join(dir, entry.name)

      try {
        const est = Fs.statSync(p)

        if (est.mtimeMs > stampMs)
          return true
        if (entry.isDirectory())
          stack.push(p)
      }
      catch {
      }
    }
  }
  return false
}

function imageInputsNewerThan(stampPath) {
  let stampMs = 0

  try {
    stampMs = Fs.statSync(stampPath).mtimeMs
  }
  catch {
    return true
  }
  for (const input of imageInputPaths()) {
    if (Fs.existsSync(input) == false)
      return true
    if (pathNewerThan(input, stampMs))
      return true
  }
  return false
}

function ensureImageDirect(kind, rtPath, image, buildOutput) {
  const stampPath = Path.join(ROOT, '.oc-stamp')
  const targetImage = normalizeImageName(image)
  const dockerfile = Path.join(ROOT, 'docker', 'opencode', 'Dockerfile')
  let needs = false
  const inspect = runRuntime(rtPath, [ 'image', 'inspect', targetImage ], { timeoutMs: 30000 })

  if (inspect.status != 0)
    needs = true
  else if (Fs.existsSync(stampPath) == false)
    needs = true
  else if (imageInputsNewerThan(stampPath))
    needs = true
  if (needs == false)
    return { ok: true, output: '' }
  const build = runRuntime(rtPath,
    [ 'build', '--progress=plain', '-f', dockerfile, '-t', targetImage, ROOT ],
    { timeoutMs: null })

  buildOutput.push(((build.stdout || '') + (build.stderr || '')))
  if (build.status != 0) {
    const text = redact((build.stderr || '') + (build.stdout || '')).trim()
    const tail = text.length > 800 ? text.slice(-800) : text

    throw new CliError('image ensure failed: ' + kind + ' build -t ' + targetImage
                       + ' -f ' + dockerfile + ' ' + ROOT + ' (exit ' + String(build.status) + ')'
                       + (tail ? ': ' + tail : '')
                       + '; build with: bin/oc-ensure (or ' + kind + ' build -f docker/opencode/Dockerfile -t '
                       + targetImage + ' .)', 1)
  }
  touchFile(stampPath)
  return { ok: true, output: '' }
}

function ensureImage(rt, image, output) {
  const targetImage = normalizeImageName(image)

  if (targetImage != DEFAULT_IMAGE)
    return
  const ensureScript = Path.join(ROOT, 'bin', 'oc-ensure')

  if (rt.kind == 'docker' && Fs.existsSync(ensureScript)) {
    const r = spawnSync(ensureScript, [], {
      cwd: ROOT,
      env: { ...Process.env, TRICH_ROOT: ROOT },
      encoding: 'utf8',
      maxBuffer: 16 * 1024 * 1024,
    })

    if (r.error) {
      throw new CliError('image ensure failed via bin/oc-ensure: ' + redact(r.error.message)
                         + '; build with: bin/oc-ensure (or docker build -f docker/opencode/Dockerfile -t '
                         + targetImage + ' .)', 1)
    }
    if (r.stdout)
      output.push(r.stdout)
    if (r.stderr)
      output.push(r.stderr)
    if (r.status != 0) {
      const text = redact((r.stderr || '') + (r.stdout || '')).trim()
      const tail = text.length > 800 ? text.slice(-800) : text

      throw new CliError('image ensure failed via bin/oc-ensure (exit ' + String(r.status) + ')'
                         + (tail ? ': ' + tail : '')
                         + '; build with: bin/oc-ensure (or docker build -f docker/opencode/Dockerfile -t '
                         + targetImage + ' .)', 1)
    }
    return
  }
  const directOutput = []

  ensureImageDirect(rt.kind, rt.path, targetImage, directOutput)
  for (const part of directOutput)
    output.push(part)
}

function resolveTz(env = Process.env) {
  const fromEnv = (env.TZ || '').trim()

  if (fromEnv.length > 0)
    return fromEnv
  try {
    const target = Fs.readlinkSync('/etc/localtime')
    const mark = '/zoneinfo/'

    if (target.includes(mark))
      return target.slice(target.indexOf(mark) + mark.length)
  }
  catch {
  }
  try {
    return Fs.readFileSync('/etc/timezone', 'utf8').trim()
  }
  catch {
    return ''
  }
}

function buildConfig(work, worktreeDir) {
  return {
    websearch: { provider: 'exa' },
    references: {
      workspace: {
        path: work,
        description: 'Writable workspace directory mounted into the agent container for this session.',
      },
      worktrees: {
        path: worktreeDir,
        description: 'Writable worktree root mounted into the agent container for this session.',
      },
    },
    permission: {
      external_directory: 'allow',
      websearch: 'allow',
      read: { [ CONTAINER_AUTH_PATH ]: 'deny' },
      edit: { [ CONTAINER_AUTH_PATH ]: 'deny' },
      bash: {
        'docker *': 'deny',
        'podman *': 'deny',
        'docker-compose *': 'deny',
        'nerdctl *': 'deny',
      },
    },
    providers: {
      goat: { settings: { headerTimeout: 60000, chunkTimeout: 60000 } },
      ollama: { settings: { headerTimeout: 60000 } },
      openrouter: { settings: { headerTimeout: 60000 } },
      deepinfra: { settings: { headerTimeout: 60000 } },
      synthetic: { settings: { headerTimeout: 60000 } },
    },
  }
}

function buildRunArgs(o) {
  const args = [
    'run', '-d', '--rm', '--name', o.name,
    '-p', '127.0.0.1:' + (o.port == null ? '' : String(o.port)) + ':' + String(CONTAINER_PORT),
    '--label', 'trich.code=1',
    '--label', 'trich.pid=' + String(Process.pid),
    '--label', 'trich.opencode=1',
    '--label', 'trich.component=opencode',
    '--label', 'trich.runtime=' + o.rhash,
    '--label', 'trich.context=' + o.context,
    '--label', 'trich.work=' + o.work,
    ...containerLimitArgs(),
  ]
  const mountEntries = validateMountEntries([
    { src: o.work, dest: o.work, label: 'workspace', kind: 'dir' },
    { src: o.worktreeDir, dest: o.worktreeDir, label: 'worktree', kind: 'dir' },
    { src: o.dataDir, dest: CONTAINER_DATA_DIR, label: 'data', kind: 'dir' },
    { src: o.authSource, dest: CONTAINER_AUTH_PATH, ro: 1, label: 'auth', kind: 'file' },
    ...(o.extraMounts || []),
  ])

  for (const m of mountEntries)
    args.push('-v', mountArgFor(m))
  args.push(
    '-e', 'BRED_WORKTREE_ROOT=' + o.worktreeDir,
    '-e', 'BRED_WORKSPACE=' + o.context,
    '-e', 'EXA_API_KEY',
    '-e', 'OPENCODE_WEBSEARCH_PROVIDER=' + (Process.env.OPENCODE_WEBSEARCH_PROVIDER || 'exa'),
    '-e', 'OPENCODE_ENABLE_EXA=' + (Process.env.OPENCODE_ENABLE_EXA || 'true'),
    '-e', 'OPENCODE_LOG_LEVEL=' + (Process.env.OPENCODE_LOG_LEVEL || 'DEBUG'),
    '-e', 'OPENCODE_PASSWORD',
    '-e', 'OPENCODE_CONFIG_CONTENT=' + JSON.stringify(o.config),
  )
  if (o.tz.length > 0)
    args.push('-e', 'TZ=' + o.tz)
  if (o.opencodeBin) {
    // --entrypoint replaces the image ENTRYPOINT (tini), so request runtime
    // init as PID 1 to preserve orphan reaping/signal forwarding.
    args.push('--init', '--entrypoint', o.opencodeBin)
  }
  args.push(o.image, 'serve', '--hostname=0.0.0.0', '--port=' + String(CONTAINER_PORT))
  return args
}

function cleanupFailedRunContainer(rt, name, runOutput, verifyLabels) {
  if (sanitizeContainerId(runOutput).length == 0)
    return
  try {
    const info = inspectContainer(rt, name)

    if (info.exists && info.labelsKnown && verifyLabels(info.labels))
      runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
  }
  catch {
  }
}

function fetchContainerLogs(rt, name, logPath) {
  const r = runRuntime(rt.path, [ 'logs', '--tail', '200', name ], { timeoutMs: 5000 })

  if (r.status != 0)
    return
  const text = redact((r.stdout || '') + (r.stderr || ''))

  if (text.length > 0)
    appendLogSafe(logPath, text.endsWith('\n') ? text : text + '\n')
}

function cleanStaleMetadataFiles(metadataDir) {
  const cleaned = []
  const files = [
    [ Path.join(metadataDir, 'server.json'), 'server metadata' ],
    [ Path.join(metadataDir, 'password'), 'password' ],
    [ Path.join(metadataDir, 'password.env'), 'password env' ],
    [ Path.join(metadataDir, 'auth-placeholder.json'), 'auth placeholder' ],
  ]

  for (const [ path, label ] of files) {
    if (removePrivateFile(path, label))
      cleaned.push(Path.basename(path))
  }
  return cleaned
}

function loadServerMeta(metadataDir, runtime) {
  const path = Path.join(metadataDir, 'server.json')
  const st = requirePrivateFile(path, 'server metadata')

  if (st == null)
    return null
  const raw = readPrivateFile(path, 'server metadata', MAX_METADATA_BYTES)
  let meta

  try {
    meta = JSON.parse(raw)
  }
  catch {
    throw new CliError('invalid server metadata JSON: ' + path
                       + '; refusing to guess (use: trich-opencode stop-all --runtime '
                       + runtime + ' or prune)', 2)
  }
  if (meta == null || typeof meta != 'object' || Array.isArray(meta))
    throw new CliError('invalid server metadata object: ' + path, 2)
  const fields = [ 'url', 'container', 'runtime', 'work', 'context', 'image', 'version' ]

  for (const f of fields)
    if (typeof meta[ f ] != 'string')
      throw new CliError('invalid server metadata field ' + f + ': ' + path, 2)
  if (Number.isInteger(meta.port) == false || meta.port < 1 || meta.port > 65535)
    throw new CliError('invalid server metadata port: ' + path, 2)
  if (Number.isInteger(meta.pid) == false || meta.pid < 0)
    throw new CliError('invalid server metadata pid: ' + path, 2)
  if (meta.runtime != 'docker' && meta.runtime != 'podman')
    throw new CliError('invalid server metadata runtime: ' + path, 2)
  if (containerNameValid(meta.container) == false)
    throw new CliError('invalid server metadata container name: ' + path, 2)
  if (Path.isAbsolute(meta.work) == false)
    throw new CliError('invalid server metadata work path: ' + path, 2)
  const m = /^http:\/\/127\.0\.0\.1:([0-9]+)$/.exec(meta.url)

  if (m == null || Number(m[ 1 ]) != meta.port)
    throw new CliError('server metadata URL must be loopback-only and match port: ' + path, 2)
  return meta
}

function readPassword(metadataDir) {
  const path = Path.join(metadataDir, 'password')
  const raw = readPrivateFile(path, 'password', 4096)

  if (raw == null)
    return null
  const password = raw.trim()

  if (password.length == 0)
    return null
  registerSecret(password)
  registerSecret('opencode:' + password)
  registerSecret(basicAuth(password))
  return password
}

function writeServerMeta(metadataDir, meta) {
  const path = Path.join(metadataDir, 'server.json')
  const content = JSON.stringify({
    url: meta.url,
    port: meta.port,
    pid: meta.pid,
    container: meta.container,
    runtime: meta.runtime,
    work: meta.work,
    context: meta.context,
    image: meta.image,
    version: meta.version,
  }, null, 2) + '\n'

  writePrivateFile(path, content, 'server metadata')
}

function validateMetaString(value, label, path, allowEmpty) {
  if (typeof value != 'string')
    throw new CliError('invalid server metadata field ' + label + ': ' + path, 2)
  if (allowEmpty == false && value.length == 0)
    throw new CliError('invalid server metadata field ' + label + ' (empty): ' + path, 2)
  if (/[\u0000-\u001f\u007f]/.test(value))
    throw new CliError('invalid/unsafe server metadata field ' + label + ': ' + path, 2)
  return value
}

function validateMetaPath(value, label, path, optional) {
  if (value == null || value == '') {
    if (optional)
      return ''
    throw new CliError('invalid server metadata field ' + label + ' (missing): ' + path, 2)
  }
  if (typeof value != 'string')
    throw new CliError('invalid server metadata field ' + label + ': ' + path, 2)
  if (Path.isAbsolute(value) == false || value == '/'
      || UNSAFE_PATH_RE.test(value) || value.split('/').includes('..'))
    throw new CliError('invalid/unsafe server metadata ' + label + ' path: ' + path, 2)
  return normalDir(Path.resolve(value))
}

function loadBufferMeta(metadataDir, runtime, expectedBufferId) {
  const path = Path.join(metadataDir, 'server.json')
  const st = requirePrivateFile(path, 'server metadata')

  if (st == null)
    return null
  const raw = readPrivateFile(path, 'server metadata', MAX_METADATA_BYTES)
  let meta

  try {
    meta = JSON.parse(raw)
  }
  catch {
    throw new CliError('invalid server metadata JSON: ' + path
                       + '; refusing to guess (use: trich-opencode stop-all --runtime '
                       + runtime + ' or prune)', 2)
  }
  if (meta == null || typeof meta != 'object' || Array.isArray(meta))
    throw new CliError('invalid server metadata object: ' + path, 2)
  for (const key of Object.keys(meta))
    if (/^(password|passwd|authorization|token|secret|opencode_password)$/i.test(key))
      throw new CliError('refusing server metadata with secret-like field ' + key + ': ' + path, 2)
  const fields = [ 'url', 'container', 'runtime', 'work', 'image', 'version' ]

  for (const f of fields)
    if (typeof meta[ f ] != 'string')
      throw new CliError('invalid server metadata field ' + f + ': ' + path, 2)
  if (Object.prototype.hasOwnProperty.call(meta, 'context')
      && typeof meta.context != 'string')
    throw new CliError('invalid server metadata field context: ' + path, 2)
  if (Object.prototype.hasOwnProperty.call(meta, 'context_id')
      && typeof meta.context_id != 'string')
    throw new CliError('invalid server metadata field context_id: ' + path, 2)
  const context = typeof meta.context == 'string' ? meta.context
    : typeof meta.context_id == 'string' ? meta.context_id : ''

  validateMetaString(context, 'context', path, false)
  validateMetaString(meta.image, 'image', path, false)
  validateMetaString(meta.version, 'version', path, true)
  validateMetaString(meta.runtime, 'runtime', path, false)
  if (meta.runtime != 'docker' && meta.runtime != 'podman')
    throw new CliError('invalid server metadata runtime: ' + path, 2)
  const work = validateMetaPath(meta.work, 'work', path, false)
  if (Number.isInteger(meta.port) == false || meta.port < 1 || meta.port > 65535)
    throw new CliError('invalid server metadata port: ' + path, 2)
  if (Number.isInteger(meta.pid) == false || meta.pid < 0)
    throw new CliError('invalid server metadata pid: ' + path, 2)
  if (containerNameValid(meta.container) == false)
    throw new CliError('invalid server metadata container name: ' + path, 2)
  const m = /^http:\/\/127\.0\.0\.1:([0-9]+)$/.exec(meta.url)

  if (m == null || Number(m[ 1 ]) != meta.port)
    throw new CliError('server metadata URL must be loopback-only and match port: ' + path, 2)
  for (const k of [ 'buffer_id', 'buffer', 'workspace_id', 'workspace' ])
    if (Object.prototype.hasOwnProperty.call(meta, k) && typeof meta[ k ] != 'string')
      throw new CliError('invalid server metadata field ' + k + ': ' + path, 2)
  let bufferId = typeof meta.buffer_id == 'string' ? meta.buffer_id
    : typeof meta.buffer == 'string' ? meta.buffer : (expectedBufferId || '')

  if (bufferId.length == 0 && expectedBufferId != null)
    bufferId = expectedBufferId
  if (BUFFER_ID_RE.test(bufferId) == false)
    throw new CliError('invalid server metadata buffer id: ' + path, 2)
  let workspaceId = typeof meta.workspace_id == 'string' ? meta.workspace_id
    : typeof meta.workspace == 'string' ? meta.workspace : bufferId

  if (BUFFER_ID_RE.test(workspaceId) == false)
    throw new CliError('invalid server metadata workspace id: ' + path, 2)
  if (expectedBufferId != null && bufferId != expectedBufferId)
    throw new CliError('server metadata buffer_id "' + bufferId
                       + '" does not match buffer dir "' + expectedBufferId + '": ' + path, 2)
  let runtimeKind = meta.runtime

  if (Object.prototype.hasOwnProperty.call(meta, 'runtime_kind')) {
    runtimeKind = meta.runtime_kind
    if (runtimeKind != 'docker' && runtimeKind != 'podman')
      throw new CliError('invalid server metadata runtime_kind: ' + path, 2)
    if (runtimeKind != meta.runtime)
      throw new CliError('server metadata runtime_kind disagrees with runtime: ' + path, 2)
  }
  let explicitPort = null
  const explicitPortPresent = Object.prototype.hasOwnProperty.call(meta, 'explicit_port')

  if (explicitPortPresent && meta.explicit_port != null) {
    if (Number.isInteger(meta.explicit_port) == false
        || meta.explicit_port < 1 || meta.explicit_port > 65535)
      throw new CliError('invalid server metadata explicit_port: ' + path, 2)
    explicitPort = meta.explicit_port
  }
  let opencodeBin = ''
  const opencodeBinPresent = Object.prototype.hasOwnProperty.call(meta, 'opencode_bin')
    || Object.prototype.hasOwnProperty.call(meta, 'entrypoint')

  if (Object.prototype.hasOwnProperty.call(meta, 'opencode_bin'))
    opencodeBin = validateMetaString(meta.opencode_bin, 'opencode_bin', path, true)
  if (Object.prototype.hasOwnProperty.call(meta, 'entrypoint')) {
    const entrypoint = validateMetaString(meta.entrypoint, 'entrypoint', path, true)

    if (Object.prototype.hasOwnProperty.call(meta, 'opencode_bin')
        && entrypoint != opencodeBin)
      throw new CliError('server metadata opencode_bin/entrypoint disagree: ' + path, 2)
    opencodeBin = entrypoint
  }
  let worktree = ''
  const worktreeDirPresent = Object.prototype.hasOwnProperty.call(meta, 'worktree_dir')
  const worktreePresent = Object.prototype.hasOwnProperty.call(meta, 'worktree')

  if (worktreeDirPresent)
    worktree = validateMetaPath(meta.worktree_dir, 'worktree_dir', path, true)
  if (worktreePresent) {
    const wt = validateMetaPath(meta.worktree, 'worktree', path, true)

    if (worktree.length > 0 && wt.length > 0 && worktree != wt)
      throw new CliError('server metadata worktree/worktree_dir disagree: ' + path, 2)
    if (worktree.length == 0)
      worktree = wt
  }
  const dataDirPresent = Object.prototype.hasOwnProperty.call(meta, 'data_dir')
  const authPathPresent = Object.prototype.hasOwnProperty.call(meta, 'auth_path')
  const homePresent = Object.prototype.hasOwnProperty.call(meta, 'home')
  const dataDir = validateMetaPath(meta.data_dir, 'data_dir', path, true)
  const authPath = validateMetaPath(meta.auth_path, 'auth_path', path, true)
  const home = validateMetaPath(meta.home, 'home', path, true)
  let containerId = ''

  if (meta.container_id != null) {
    if (typeof meta.container_id != 'string'
        || /^[A-Za-z0-9_.:-]{0,128}$/.test(meta.container_id) == false)
      throw new CliError('invalid server metadata container_id: ' + path, 2)
    containerId = meta.container_id
  }
  const mounts = []
  const mountsPresent = Object.prototype.hasOwnProperty.call(meta, 'mounts')

  if (meta.mounts != null) {
    if (Array.isArray(meta.mounts) == false)
      throw new CliError('invalid server metadata mounts: ' + path, 2)
    const seen = new Set()

    for (const entry of meta.mounts) {
      if (entry == null || typeof entry != 'object' || Array.isArray(entry)
          || typeof entry.path != 'string' || entry.path.length == 0
          || Path.isAbsolute(entry.path) == false || entry.path == '/'
          || UNSAFE_PATH_RE.test(entry.path) || entry.path.split('/').includes('..'))
        throw new CliError('invalid/unsafe server metadata mount entry: ' + path, 2)
      if (entry.ro != null && entry.ro !== true && entry.ro !== false
          && entry.ro !== 0 && entry.ro !== 1)
        throw new CliError('invalid server metadata mount ro: ' + path, 2)
      if (seen.has(entry.path))
        throw new CliError('duplicate server metadata mount path: ' + path, 2)
      seen.add(entry.path)
      mounts.push({ path: entry.path, ro: entry.ro ? 1 : 0 })
    }
  }
  mounts.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0))
  const canonical = mountsCanon(mounts)

  if (Object.prototype.hasOwnProperty.call(meta, 'selected_mounts')) {
    if (Array.isArray(meta.selected_mounts) == false)
      throw new CliError('invalid server metadata selected_mounts: ' + path, 2)
    for (const p of meta.selected_mounts)
      if (typeof p != 'string' || p.length == 0)
        throw new CliError('invalid server metadata selected_mounts entry: ' + path, 2)
    const selected = meta.selected_mounts.slice().sort()
    const paths = mounts.map(x => x.path).sort()

    if (JSON.stringify(selected) != JSON.stringify(paths))
      throw new CliError('server metadata selected_mounts disagrees with mounts: ' + path, 2)
  }
  if (Object.prototype.hasOwnProperty.call(meta, 'mounts_canonical')) {
    if (typeof meta.mounts_canonical != 'string' || meta.mounts_canonical != canonical)
      throw new CliError('server metadata mounts_canonical mismatch: ' + path, 2)
  }
  if (Object.prototype.hasOwnProperty.call(meta, 'mounts_hash')) {
    if (typeof meta.mounts_hash != 'string'
        || /^[0-9a-f]{64}$/.test(meta.mounts_hash) == false
        || meta.mounts_hash != sha256(canonical))
      throw new CliError('server metadata mounts_hash mismatch: ' + path, 2)
  }
  return {
    url: meta.url,
    port: meta.port,
    pid: meta.pid,
    container: meta.container,
    container_id: containerId,
    runtime: meta.runtime,
    runtime_kind: runtimeKind,
    runtime_kind_present: Object.prototype.hasOwnProperty.call(meta, 'runtime_kind'),
    work,
    context,
    image: meta.image,
    version: meta.version,
    buffer_id: bufferId,
    workspace_id: workspaceId,
    worktree,
    worktree_present: worktreePresent || worktreeDirPresent,
    data_dir: dataDir,
    data_dir_present: dataDirPresent,
    auth_path: authPath,
    auth_path_present: authPathPresent,
    home,
    home_present: homePresent,
    opencode_bin: opencodeBin,
    entrypoint: opencodeBin,
    opencode_bin_present: opencodeBinPresent,
    explicit_port: explicitPort,
    explicit_port_present: explicitPortPresent,
    mounts,
    mounts_present: mountsPresent,
    mounts_canonical: canonical,
    mounts_hash: sha256(canonical),
  }
}

function writeBufferMeta(metadataDir, meta) {
  const path = Path.join(metadataDir, 'server.json')
  const mounts = (meta.mounts || []).map(m => ({ path: m.path, ro: m.ro ? 1 : 0 }))

  mounts.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0))
  const canonical = mountsCanon(mounts)
  const opencodeBin = meta.opencode_bin != null ? meta.opencode_bin
    : meta.entrypoint != null ? meta.entrypoint : ''
  const explicitPort = Number.isInteger(meta.explicit_port) ? meta.explicit_port : null
  const runtimeKind = meta.runtime_kind || meta.runtime
  const content = JSON.stringify({
    schema: 'trich-opencode-buffer/v1',
    url: meta.url,
    port: meta.port,
    pid: meta.pid,
    container: meta.container,
    container_id: meta.container_id || '',
    runtime: meta.runtime,
    runtime_kind: runtimeKind,
    context: meta.context,
    context_id: meta.context,
    work: meta.work,
    worktree: meta.worktree,
    worktree_dir: meta.worktree,
    data_dir: meta.data_dir,
    auth_path: meta.auth_path,
    home: meta.home,
    buffer_id: meta.buffer_id,
    buffer: meta.buffer_id,
    workspace_id: meta.workspace_id,
    workspace: meta.workspace_id,
    image: meta.image,
    opencode_bin: opencodeBin,
    entrypoint: opencodeBin,
    explicit_port: explicitPort,
    version: meta.version,
    mounts,
    selected_mounts: mounts.map(m => m.path),
    mounts_canonical: canonical,
    mounts_hash: sha256(canonical),
  }, null, 2) + '\n'

  writePrivateFile(path, content, 'server metadata')
}

function logLine(logPath, text) {
  appendLogSafe(logPath, '[trich-opencode] ' + redact(text).replace(/\s+$/, '') + '\n')
}

function parseJsonArrayText(raw, label) {
  let value

  try {
    value = JSON.parse(raw)
  }
  catch (err) {
    throw new CliError('invalid JSON for ' + label + ': ' + err.message, 2)
  }
  if (Array.isArray(value) == false)
    throw new CliError(label + ' must be a JSON array', 2)
  return value
}

function readJsonArrayFile(file, label) {
  if (typeof file != 'string' || file.length == 0)
    throw new CliError(label + ' file path must be a non-empty string', 2)
  if (hasUnsafePathChars(file) || file.includes(':'))
    throw new CliError(label + ' file path contains unsafe characters', 2)
  const p = Path.resolve(Process.cwd(), file)

  if (hasUnsafePathChars(p) || p.includes(':'))
    throw new CliError(label + ' file path contains unsafe characters', 2)
  let st

  try {
    st = assertNoSymlinkComponents(p, label + ' file path')
  }
  catch (err) {
    if (err instanceof CliError)
      throw err
    throw new CliError(label + ' file path invalid: ' + p + ' (' + err.message + ')', 2)
  }
  if (st == null)
    throw new CliError(label + ' file not readable: ' + p, 2)
  if (st.isSymbolicLink() || st.isFile() == false)
    throw new CliError(label + ' is not a regular file: ' + p, 2)
  if (st.uid != Process.geteuid())
    throw new CliError(label + ' is not owned by current user: ' + p, 2)
  if ((st.mode & 0o022) != 0 || (st.mode & 0o7000) != 0)
    throw new CliError(label + ' unsafe file mode ' + modeOct(st) + ': ' + p, 2)
  if (st.size > 1024 * 1024)
    throw new CliError(label + ' is too large: ' + p, 2)
  let fd = null
  let raw

  try {
    fd = Fs.openSync(p, Fs.constants.O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
    const fst = Fs.fstatSync(fd)

    if (fst.isFile() == false || fst.uid != Process.geteuid())
      throw new CliError(label + ' changed during validation: ' + p, 2)
    if (st.dev != fst.dev || st.ino != fst.ino)
      throw new CliError(label + ' file changed during validation: ' + p, 2)
    if ((fst.mode & 0o022) != 0 || (fst.mode & 0o7000) != 0 || fst.nlink > 1
        || fst.size > 1024 * 1024)
      throw new CliError(label + ' changed or unsafe during validation: ' + p, 2)
    const buf = Buffer.alloc(Number(fst.size))
    let got = 0

    while (got < buf.length) {
      const n = Fs.readSync(fd, buf, got, buf.length - got, null)

      if (n <= 0)
        break
      got += n
    }
    if (got != buf.length)
      throw new CliError(label + ' short read: ' + p, 2)
    if (buf.includes(0))
      throw new CliError(label + ' is binary: ' + p, 2)
    try {
      raw = new TextDecoder('utf-8', { fatal: true }).decode(buf)
    }
    catch {
      throw new CliError(label + ' is not valid UTF-8: ' + p, 2)
    }
  }
  catch (err) {
    if (err instanceof CliError)
      throw err
    throw new CliError('cannot read ' + label + ' file ' + p + ': ' + err.message, 2)
  }
  finally {
    if (fd != null)
      Fs.closeSync(fd)
  }
  return parseJsonArrayText(raw, label + ' (' + p + ')')
}

function validateExtraPathShape(raw, label) {
  if (typeof raw != 'string' || raw.length == 0)
    throw new CliError(label + ': path must be a non-empty string', 2)
  if (raw.length > MAX_EXTRA_PATH_BYTES)
    throw new CliError(label + ': path is too long', 2)
  if (hasUnsafePathChars(raw))
    throw new CliError(label + ': path contains control characters', 2)
  if (raw.includes(':'))
    throw new CliError(label + ": path contains ':' which is unsafe in docker -v mount arguments", 2)
  if (raw.split('/').includes('..'))
    throw new CliError(label + ': path must not contain ".." segments', 2)
  if (raw.startsWith('/') == false && raw.startsWith('~/') == false && raw != '~')
    throw new CliError(label + ': path must be absolute or start with ~/', 2)
  if (normalDir(raw) == '/')
    throw new CliError(label + ': path cannot be the filesystem root', 2)
}

function normalizeExtraFlag(value, label) {
  if (typeof value == 'boolean')
    return value ? 1 : 0
  if (typeof value == 'number' && (value === 0 || value === 1))
    return value === 0 ? 0 : 1
  throw new CliError(label + ': expected 0/1 or boolean', 2)
}

function parseExtraEntries(arr, label, opts) {
  if (arr.length > MAX_EXTRA_ENTRIES)
    throw new CliError(label + ': too many entries (max ' + MAX_EXTRA_ENTRIES + ')', 2)
  for (let i = 0; i < arr.length; i++) {
    const entry = arr[i]
    const entryLabel = label + '[' + String(i) + ']'

    if (typeof entry == 'string') {
      if (entry.length == 0)
        throw new CliError(label + ' entries must be non-empty', 2)
      validateExtraPathShape(entry, entryLabel)
      opts.added.push(entry)
      continue
    }
    if (entry == null || typeof entry != 'object' || Array.isArray(entry)
        || typeof entry.path != 'string' || entry.path.length == 0)
      throw new CliError(label + ' entries must be strings or objects with a non-empty string path', 2)
    validateExtraPathShape(entry.path, entryLabel + '.path')
    const copy = { path: entry.path }

    if (Object.prototype.hasOwnProperty.call(entry, 'ro'))
      copy.ro = normalizeExtraFlag(entry.ro, entryLabel + '.ro')
    if (Object.prototype.hasOwnProperty.call(entry, 'value'))
      copy.value = normalizeExtraFlag(entry.value, entryLabel + '.value')
    opts.added.push(copy)
  }
}

function parseExtraOption(raw, opts, label) {
  const arr = parseJsonArrayText(raw, label)

  parseExtraEntries(arr, label, opts)
}

function parseExtraFileOption(file, opts, label) {
  const arr = readJsonArrayFile(file, label)

  parseExtraEntries(arr, label, opts)
}

function parseSelectedOption(raw, opts) {
  const trimmed = String(raw).trim()
  let arr

  if (trimmed.startsWith('['))
    arr = parseJsonArrayText(trimmed, '--selected')
  else
    arr = readJsonArrayFile(raw, '--selected')
  if (arr.length > MAX_EXTRA_ENTRIES)
    throw new CliError('--selected: too many entries (max ' + MAX_EXTRA_ENTRIES + ')', 2)
  for (let i = 0; i < arr.length; i++) {
    const p = arr[i]

    if (typeof p != 'string' || p.length == 0)
      throw new CliError('--selected entries must be non-empty path strings', 2)
    validateExtraPathShape(p, '--selected[' + String(i) + ']')
  }
  opts.selected = (opts.selected || []).concat(arr)
  opts.selectedProvided = 1
}

function parseContainerArgs(argv, mode) {
  const isRun = mode == 'run'
  const opts = {
    runtime: null,
    work: null,
    contextId: 'ctx',
    port: null,
    runtimeKind: 'auto',
    image: DEFAULT_IMAGE,
    nativeBin: DEFAULT_NATIVE_BIN,
    opencodeBin: null,
    json: 0,
    bufferId: null,
    workspaceId: null,
    worktreeDir: null,
    dataDir: null,
    authPath: null,
    home: null,
    added: [],
    selected: null,
    selectedProvided: 0,
    extraProvided: 0,
    workProvided: 0,
    contextProvided: 0,
    portProvided: 0,
    runtimeKindProvided: 0,
    imageProvided: 0,
    opencodeBinProvided: 0,
    worktreeProvided: 0,
    dataProvided: 0,
    authProvided: 0,
    homeProvided: 0,
    forwarded: [],
  }
  const need = (i, arg) => {
    if (i + 1 >= argv.length)
      throw new CliError('missing value for ' + arg, 2)
    return argv[ i + 1 ]
  }
  const owned = new Set([ '--runtime', '--runtime-dir', '--cwd', '--opencode-url',
    '--opencode-token-env', '--buffer-id', '--workspace-id', '--worktree-dir',
    '--data-dir', '--auth-path', '--home', '--extra', '--extra-json', '--selected' ])
  let i = 0

  while (i < argv.length) {
    const arg = argv[i]

    if (arg == '--') {
      if (isRun == false)
        throw new CliError('unexpected argument: -- (see --help)', 2)
      opts.forwarded.push(...argv.slice(i + 1))
      break
    }
    if (arg == '--runtime' || arg == '--runtime-dir') {
      opts.runtime = need(i, arg)
      i += 2
      continue
    }
    if (arg == '--cwd') {
      opts.work = need(i, arg)
      opts.workProvided = 1
      i += 2
      continue
    }
    if (arg == '--context-id') {
      opts.contextId = need(i, arg)
      opts.contextProvided = 1
      i += 2
      continue
    }
    if (arg == '--port') {
      const raw = need(i, arg)

      if (/^[0-9]+$/.test(raw) == false || Number(raw) < 1 || Number(raw) > 65535)
        throw new CliError('--port must be an integer in 1..65535 (got ' + raw + ')', 2)
      opts.port = Number(raw)
      opts.portProvided = 1
      i += 2
      continue
    }
    if (arg == '--runtime-kind') {
      opts.runtimeKind = validateRuntimeKind(need(i, arg))
      opts.runtimeKindProvided = 1
      i += 2
      continue
    }
    if (arg == '--image') {
      opts.image = need(i, arg)
      if (opts.image.trim().length == 0)
        throw new CliError('--image must be non-empty', 2)
      opts.imageProvided = 1
      i += 2
      continue
    }
    if (arg == '--native-bin') {
      opts.nativeBin = need(i, arg)
      i += 2
      continue
    }
    if (arg == '--opencode-bin') {
      opts.opencodeBin = need(i, arg)
      if (opts.opencodeBin.trim().length == 0)
        throw new CliError('--opencode-bin must be non-empty', 2)
      opts.opencodeBinProvided = 1
      i += 2
      continue
    }
    if (arg == '--buffer-id') {
      opts.bufferId = validateIdentity(need(i, arg), '--buffer-id')
      i += 2
      continue
    }
    if (arg == '--workspace-id') {
      opts.workspaceId = validateIdentity(need(i, arg), '--workspace-id')
      i += 2
      continue
    }
    if (arg == '--worktree-dir') {
      opts.worktreeDir = need(i, arg)
      if (opts.worktreeDir.trim().length == 0)
        throw new CliError('--worktree-dir must be non-empty', 2)
      opts.worktreeProvided = 1
      i += 2
      continue
    }
    if (arg == '--data-dir') {
      opts.dataDir = need(i, arg)
      if (opts.dataDir.trim().length == 0)
        throw new CliError('--data-dir must be non-empty', 2)
      opts.dataProvided = 1
      i += 2
      continue
    }
    if (arg == '--auth-path') {
      opts.authPath = need(i, arg)
      if (opts.authPath.trim().length == 0)
        throw new CliError('--auth-path must be non-empty', 2)
      opts.authProvided = 1
      i += 2
      continue
    }
    if (arg == '--home') {
      opts.home = need(i, arg)
      if (opts.home.trim().length == 0)
        throw new CliError('--home must be non-empty', 2)
      opts.homeProvided = 1
      i += 2
      continue
    }
    if (arg == '--extra') {
      parseExtraOption(need(i, arg), opts, '--extra')
      opts.extraProvided = 1
      i += 2
      continue
    }
    if (arg == '--extra-json') {
      parseExtraFileOption(need(i, arg), opts, '--extra-json')
      opts.extraProvided = 1
      i += 2
      continue
    }
    if (arg == '--selected') {
      parseSelectedOption(need(i, arg), opts)
      i += 2
      continue
    }
    if (arg == '--json' && isRun == false) {
      opts.json = 1
      i += 1
      continue
    }
    if (arg == '--help' || arg == '-h')
      throw new CliError('HELP', 0)
    if (isRun) {
      const name = arg.split('=')[ 0 ]

      if (owned.has(name))
        throw new CliError('trich-opencode owns ' + name + '; pass trich options after --', 2)
      opts.forwarded.push(arg)
      i += 1
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
  }
  if (opts.contextId == null || opts.contextId.length == 0
      || /[\u0000-\u001f\u007f]/.test(opts.contextId))
    throw new CliError('--context-id must be a non-empty string without control characters', 2)
  opts.image = normalizeImageName(opts.image)
  return opts
}

function parseLookupArgs(argv, command) {
  const opts = {
    runtime: null,
    json: 0,
    lines: null,
    help: 0,
    all: false,
    bufferId: null,
    workspaceId: null,
  }
  const allowJson = command == 'status' || command == 'stop' || command == 'stop-all'
  const allowAll = command == 'status' || command == 'stop'
  const allowLines = command == 'logs'
  const allowBuffer = command != 'stop-all'
  const need = (i, arg) => {
    if (i + 1 >= argv.length)
      throw new CliError('missing value for ' + arg, 2)
    return argv[ i + 1 ]
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]

    if (arg == '--help' || arg == '-h') {
      opts.help = 1
      continue
    }
    if (arg == '--json') {
      if (allowJson == false)
        throw new CliError('--json is not valid for this command', 2)
      opts.json = 1
      continue
    }
    if (arg == '--all') {
      if (allowAll == false)
        throw new CliError('--all is not valid for this command', 2)
      opts.all = true
      continue
    }
    if (arg == '--runtime') {
      opts.runtime = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--buffer-id') {
      if (allowBuffer == false)
        throw new CliError('--buffer-id is not valid for this command', 2)
      opts.bufferId = validateIdentity(need(i, arg), '--buffer-id')
      i += 1
      continue
    }
    if (arg == '--workspace-id') {
      if (allowBuffer == false)
        throw new CliError('--workspace-id is not valid for this command', 2)
      opts.workspaceId = validateIdentity(need(i, arg), '--workspace-id')
      i += 1
      continue
    }
    if (arg == '-n' || arg == '--lines') {
      if (allowLines == false)
        throw new CliError(arg + ' is only valid with logs', 2)
      const raw = need(i, arg)

      if (/^[0-9]+$/.test(raw) == false)
        throw new CliError('invalid line count: ' + raw + ' (want a non-negative integer)', 2)
      opts.lines = Number(raw)
      i += 1
      continue
    }
    if (arg.startsWith('-n') && arg.length > 2 && allowLines) {
      const raw = arg.slice(2)

      if (/^[0-9]+$/.test(raw) == false)
        throw new CliError('invalid line count: ' + raw + ' (want a non-negative integer)', 2)
      opts.lines = Number(raw)
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
  }
  if (opts.all && (opts.bufferId != null || opts.workspaceId != null))
    throw new CliError('--all cannot be combined with --buffer-id/--workspace-id', 2)
  return opts
}

function parseCandidatesArgs(argv) {
  const opts = {
    work: null,
    home: null,
    added: [],
    json: 0,
    help: 0,
  }
  const need = (i, arg) => {
    if (i + 1 >= argv.length)
      throw new CliError('missing value for ' + arg, 2)
    return argv[ i + 1 ]
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]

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
      if (opts.home.trim().length == 0)
        throw new CliError('--home must be non-empty', 2)
      i += 1
      continue
    }
    if (arg == '--extra') {
      parseExtraOption(need(i, arg), opts, '--extra')
      i += 1
      continue
    }
    if (arg == '--extra-json') {
      parseExtraFileOption(need(i, arg), opts, '--extra-json')
      i += 1
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
  }
  if (opts.help == 0 && opts.work == null)
    throw new CliError('missing --cwd DIR for candidates', 2)
  return opts
}

function parsePruneArgs(argv) {
  const opts = {
    runtime: null,
    contextId: 'ctx',
    contextProvided: 0,
    json: 0,
    help: 0,
  }
  const need = (i, arg) => {
    if (i + 1 >= argv.length)
      throw new CliError('missing value for ' + arg, 2)
    return argv[ i + 1 ]
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]

    if (arg == '--help' || arg == '-h') {
      opts.help = 1
      continue
    }
    if (arg == '--json') {
      opts.json = 1
      continue
    }
    if (arg == '--runtime' || arg == '--runtime-dir') {
      opts.runtime = need(i, arg)
      i += 1
      continue
    }
    if (arg == '--context-id') {
      opts.contextId = need(i, arg)
      opts.contextProvided = 1
      i += 1
      continue
    }
    if (arg.startsWith('-'))
      throw new CliError('unknown option: ' + arg + ' (see --help)', 2)
    throw new CliError('unexpected argument: ' + arg + ' (see --help)', 2)
  }
  if (opts.contextId == null || opts.contextId.length == 0
      || /[\u0000-\u001f\u007f]/.test(opts.contextId))
    throw new CliError('--context-id must be a non-empty string without control characters', 2)
  return opts
}

function resolveRuntimeArg(value) {
  return Path.resolve(Process.cwd(), value != null ? value : DEFAULT_RUNTIME)
}

function validateWork(value, homeOpt) {
  const baseHome = homeOpt || Process.env.HOME || CONTAINER_HOME
  const raw = value != null ? value : Process.cwd()
  let info

  try {
    info = canonicalizeHostPath(raw, '--cwd', baseHome, { mustExist: true, kind: 'dir' })
  }
  catch (err) {
    if (err instanceof CliError)
      throw err
    throw new CliError('--cwd is not accessible: ' + raw + ' (' + err.message + ')', 2)
  }
  return info.path
}

function extraMountsFor(work, homeOpt) {
  const homeRaw = homeOpt != null ? homeOpt : (Process.env.HOME || '')
  const out = []

  if (homeRaw.length == 0)
    return out
  const baseHome = Process.env.HOME || CONTAINER_HOME
  const home = canonicalizeHostPath(homeRaw, 'HOME', baseHome, { kind: 'dir' }).path
  const gitignore = canonicalizeIfExists(Path.join(home, '.gitignore'),
                                         '.gitignore mount', home, 'file')

  if (gitignore != null)
    out.push({ src: gitignore, dest: CONTAINER_HOME + '/.gitignore', ro: 1,
               label: 'gitignore', kind: 'file' })
  const cfg = canonicalizeIfExists(Path.join(home, '.config', 'opencode', 'opencode.json'),
                                   'config mount', home, 'file')

  if (cfg != null)
    out.push({ src: cfg, dest: CONTAINER_HOME + '/.config/opencode/opencode.json', ro: 1,
               label: 'config', kind: 'file' })
  const agents = canonicalizeIfExists(Path.join(work, 'agents'), 'agents mount', home, 'dir')

  if (agents != null)
    out.push({ src: agents, dest: CONTAINER_HOME + '/.config/opencode/agent', ro: 1,
               label: 'agents', kind: 'dir' })
  return out
}

function prepareAuthSource(metadataDir) {
  const baseHome = Process.env.HOME || CONTAINER_HOME
  const host = hostAuthPath(baseHome)

  if (host.length > 0) {
    const info = canonicalizeHostPath(host, 'auth source', baseHome, {})

    if (info.st != null && info.st.isFile())
      return info.path
    if (info.st == null) {
      try {
        Fs.mkdirSync(Path.dirname(info.path), { recursive: true, mode: 0o700 })
        writePrivateFile(info.path, '{}\n', 'host auth file')
        const st = Fs.statSync(info.path)

        if (st.isFile())
          return info.path
      }
      catch {
      }
    }
  }
  const placeholder = Path.join(metadataDir, 'auth-placeholder.json')

  writePrivateFile(placeholder, '{}\n', 'auth placeholder')
  return placeholder
}

function metaMismatch(option, runningValue, requestedValue, runtime) {
  throw new CliError('live opencode container for runtime ' + runtime + ' has different '
                     + option + ': running=' + runningValue + ' requested=' + requestedValue
                     + '; refusing to reuse/replace; run: trich-opencode stop --runtime '
                     + runtime + ' (or use another --runtime)', 2)
}

async function launchNative(o) {
  const nativeBin = Path.resolve(Process.cwd(), o.nativeBin)
  let st

  try {
    st = Fs.statSync(nativeBin)
  }
  catch (err) {
    throw new CliError('native launcher not found: ' + nativeBin + ' (' + err.message + ')', 1)
  }
  if (st.isFile() == false || (st.mode & 0o111) == 0)
    throw new CliError('native launcher is not executable: ' + nativeBin, 1)
  const args = [
    '--runtime', o.runtime,
    '--cwd', o.work,
    '--opencode-url', o.url,
    '--opencode-token-env', AUTH_ENV,
    ...o.forwarded,
  ]
  const env = { ...Process.env, [ AUTH_ENV ]: 'opencode:' + o.password }

  delete env.OPENCODE_PASSWORD

  return await new Promise(resolve => {
    let settled = false
    let child

    try {
      child = spawn(nativeBin, args, { cwd: Process.cwd(), env, stdio: 'inherit' })
    }
    catch (err) {
      Process.stderr.write('trich-opencode: cannot run native launcher: '
                           + redact(err.message) + '\n')
      resolve(1)
      return
    }
    const handlers = {}
    const finish = code => {
      if (settled)
        return
      settled = true
      for (const sig of Object.keys(handlers))
        Process.removeListener(sig, handlers[ sig ])
      resolve(code)
    }
    for (const sig of [ 'SIGINT', 'SIGTERM', 'SIGHUP' ]) {
      handlers[ sig ] = () => {
        try { child.kill(sig) } catch {}
      }
      Process.on(sig, handlers[ sig ])
    }
    child.once('error', err => {
      Process.stderr.write('trich-opencode: cannot run native launcher: '
                           + redact(err.message) + '\n')
      finish(1)
    })
    child.once('exit', (code, signal) => {
      if (signal) {
        const num = Os.constants.signals[ signal ] || 0

        finish(num ? 128 + num : 1)
        return
      }
      finish(code == null ? 1 : code)
    })
  })
}

function registerHostAuthSecrets() {
  readHostAuthKeys()
  if (Process.env.EXA_API_KEY)
    registerSecret(Process.env.EXA_API_KEY)
}

async function runCmd(opts) {
  if (opts.bufferId != null || opts.workspaceId != null)
    return await runBufferCmd(opts)
  if (opts.selectedProvided || opts.added.length > 0 || opts.worktreeDir != null
      || opts.dataDir != null || opts.authPath != null || opts.home != null)
    throw new CliError('--buffer-id or --workspace-id is required for per-buffer options '
                       + '(--worktree-dir, --data-dir, --auth-path, --home, --extra, --selected)', 2)
  const runtime = resolveRuntimeArg(opts.runtime)
  const work = validateWork(opts.work)
  const context = opts.contextId
  const image = opts.image

  registerHostAuthSecrets()

  validateRuntimeKind(opts.runtimeKind)
  const runtimeExists = lstatSafe(runtime) != null

  if (runtimeExists)
    validateRuntimePath(runtime, false)
  const metadataDir = Path.join(runtime, 'opencode')
  let metadataExists = false

  if (runtimeExists) {
    const mdSt = lstatSafe(metadataDir)

    if (mdSt != null) {
      ensurePrivateDir(metadataDir, 'opencode metadata dir')
      metadataExists = true
    }
  }
  const logPath = metadataExists ? ensureLogFile(metadataDir) : null
  let meta = null

  if (metadataExists)
    meta = loadServerMeta(metadataDir, runtime)
  let rt = null

  if (meta != null) {
    const expected = expectedContainerName(runtime, meta.context)

    if (!isExpectedContainerName(meta.container, runtime, meta.context))
      throw new CliError('server metadata container "' + meta.container
                         + '" does not match runtime/context container "' + expected
                         + '"; refusing to reuse or stop', 2)
    const checkMismatches = () => {
      if (opts.runtimeKind != 'auto' && opts.runtimeKind != meta.runtime)
        metaMismatch('runtime', meta.runtime, opts.runtimeKind, runtime)
      if (meta.context != context)
        metaMismatch('context', meta.context, context, runtime)
      if (meta.work != work)
        metaMismatch('work', meta.work, work, runtime)
      if (!imagesEquivalent(meta.image, image))
        metaMismatch('image', meta.image, image, runtime)
      if (opts.port != null && meta.port != opts.port)
        metaMismatch('port', String(meta.port), String(opts.port), runtime)
    }
    let mismatchChecked = false

    if (pidAlive(meta.pid)) {
      checkMismatches()
      mismatchChecked = true
    }
    rt = findRecordedRuntime(meta.runtime)
    const info = inspectContainer(rt, meta.container)

    if (info.exists && info.running == false) {
      if (info.labelsKnown == false)
        throw new CliError('cannot verify labels of existing container ' + meta.container
                           + '; refusing to touch it', 2)
      if (labelsOwned(info.labels, runtimeHash(runtime), meta.context, meta.work) == false)
        throw new CliError('container ' + meta.container
                           + ' exists but is not owned by this runtime/context (foreign); '
                           + 'refusing to reuse or stop it', 2)
      const rm = runRuntime(rt.path, [ 'rm', '-f', meta.container ], { timeoutMs: 15000 })

      if (rm.status != 0) {
        const after = inspectContainer(rt, meta.container)

        if (after.exists)
          throw new CliError('failed to remove stale owned container ' + meta.container
                             + ': ' + runtimeTail(rm), 1)
      }
      cleanStaleMetadataFiles(metadataDir)
      logLine(logPath, 'stale container/state cleaned for ' + expected)
      meta = null
      rt = null
    }
    else if (info.exists) {
      if (mismatchChecked == false)
        checkMismatches()
      if (info.labelsKnown == false)
        throw new CliError('cannot verify labels of container ' + meta.container
                           + '; refusing to reuse it', 2)
      if (labelsOwned(info.labels, runtimeHash(runtime), meta.context, meta.work) == false)
        throw new CliError('container ' + meta.container
                           + ' exists but is not owned by this runtime/context (foreign); '
                           + 'refusing to reuse or stop it', 2)
      const port = await discoverPort(rt, meta.container)
      const url = 'http://127.0.0.1:' + String(port)
      const password = readPassword(metadataDir)

      if (password == null)
        throw new CliError('live container ' + meta.container
                           + ' has no valid password metadata; refusing to reuse it '
                           + '(run: trich-opencode stop --runtime ' + runtime + ')', 2)
      const timeout = healthTimeoutMs(DEFAULT_HEALTH_TIMEOUT_MS,
        'TRICH_OPENCODE_HEALTH_TIMEOUT_MS')
      const health = await checkHealth(url, password, timeout, rt, meta.container, logPath)

      if (health.ok == false)
        throw new CliError('live container ' + meta.container + ' failed health check: '
                           + health.why + '; refusing to reuse it (run: trich-opencode stop '
                           + '--runtime ' + runtime + ')', 2)
      if (port != meta.port || url != meta.url) {
        meta.port = port
        meta.url = url
      }
      if (health.version.length > 0)
        meta.version = health.version
      if (info.pid != null)
        meta.pid = info.pid
      writeServerMeta(metadataDir, meta)
      if (logPath != null) {
        logLine(logPath, 'reusing container=' + meta.container + ' runtime=' + rt.kind
                + ' url=' + url + ' version=' + meta.version)
        fetchContainerLogs(rt, meta.container, logPath)
      }
      await seedCredentials(url, password, logPath)
      Process.stderr.write('trich-opencode: reusing container=' + meta.container
                           + ' runtime=' + rt.kind + ' url=' + url
                           + ' log=' + (logPath || '') + '\n')
      return await launchNative({
        nativeBin: opts.nativeBin,
        runtime,
        work,
        url,
        password,
        forwarded: opts.forwarded,
      })
    }
    else {
      cleanStaleMetadataFiles(metadataDir)
      logLine(logPath, 'stale metadata cleaned (container ' + meta.container + ' gone)')
      meta = null
      rt = null
    }
  }

  if (meta == null) {
    if (rt == null)
      rt = detectRuntime(opts.runtimeKind)
    for (const expected of expectedContainerNames(runtime, context)) {
      const info = inspectContainer(rt, expected)

      if (!info.exists)
        continue
      if (info.labelsKnown == false)
        throw new CliError('cannot verify labels of existing container ' + expected
                           + '; refusing to stop/replace it', 2)
      if (labelsOwned(info.labels, runtimeHash(runtime), context, work) == false)
        throw new CliError('container ' + expected
                           + ' exists but is not owned by this runtime/context (foreign); '
                           + 'refusing to stop or replace it', 2)
      const rm = runRuntime(rt.path, [ 'rm', '-f', expected ], { timeoutMs: 15000 })

      if (rm.status != 0) {
        const after = inspectContainer(rt, expected)

        if (after.exists)
          throw new CliError('failed to remove stale owned container ' + expected
                             + ': ' + runtimeTail(rm), 1)
      }
    }
  }

  const ensureOutput = []

  ensureImage(rt, image, ensureOutput)

  validateRuntimePath(runtime, true)
  ensurePrivateDir(metadataDir, 'opencode metadata dir')
  const finalLogPath = ensureLogFile(metadataDir)
  const dataDir = Path.join(runtime, 'opencode-data')

  ensurePrivateDir(dataDir, 'private opencode data dir')
  const home = Process.env.HOME || CONTAINER_HOME
  const slug = 'opencode-' + sanitizeContext(context) + '-' + runtimeHash(runtime).slice(0, 8)
  const worktreeDir = Path.join(home, 'worktrees', slug)

  ensureWorktreeRoot(worktreeDir, 'worktree root')
  for (const part of ensureOutput) {
    const text = redact(part)

    if (text.trim().length > 0)
      logLine(finalLogPath, text.trim())
  }
  // Remove any stale password/placeholder from a previous interrupted start.
  cleanStaleMetadataFiles(metadataDir)
  const authSource = prepareAuthSource(metadataDir)
  const password = Crypto.randomBytes(24).toString('base64url')

  registerSecret(password)
  registerSecret('opencode:' + password)
  registerSecret(basicAuth(password))
  writePrivateFile(Path.join(metadataDir, 'password'), password, 'password')
  const name = expectedContainerName(runtime, context)
  const rhash = runtimeHash(runtime)
  const config = buildConfig(work, worktreeDir)
  const args = buildRunArgs({
    name,
    port: opts.port,
    rhash,
    context,
    work,
    worktreeDir,
    dataDir,
    authSource,
    extraMounts: extraMountsFor(work),
    config,
    tz: resolveTz(),
    opencodeBin: opts.opencodeBin,
    image,
  })
  const runEnv = { ...Process.env, OPENCODE_PASSWORD: password }
  const log = text => logLine(finalLogPath, text)

  log('starting container=' + name + ' runtime=' + rt.kind + ' image=' + image
      + ' work=' + work + ' context=' + context + ' data=' + dataDir)
  const run = runRuntime(rt.path, args, { timeoutMs: 30000, env: runEnv })
  let createdByThisRun = false

  if (run.stdout)
    log('docker run output: ' + run.stdout.trim())
  if (run.stderr)
    log('docker run stderr: ' + run.stderr.trim())
  if (run.status != 0) {
    log('container start failed: ' + runtimeTail(run))
    // A failed run may have lost a name conflict against an existing/owned
    // container; only remove one whose run returned a created container id
    // and whose labels still identify this runtime/context.
    cleanupFailedRunContainer(rt, name, run.stdout,
                              labels => labelsOwned(labels, rhash, context, work))
    cleanStaleMetadataFiles(metadataDir)
    throw new CliError('container runtime failed to start ' + name + ' ('
                       + rt.kind + ' run exit ' + String(run.status) + '): '
                       + (runtimeTail(run) || 'no output'), 1)
  }
  createdByThisRun = true
  let port

  try {
    port = await discoverPort(rt, name)
  }
  catch (err) {
    log('port discovery failed: ' + (err && err.message ? err.message : String(err)))
    if (createdByThisRun) {
      try {
        const info = inspectContainer(rt, name)

        if (info.exists && info.labelsKnown && labelsOwned(info.labels, rhash, context, work))
          runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
      }
      catch {
      }
    }
    cleanStaleMetadataFiles(metadataDir)
    try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
    throw err
  }
  const url = 'http://127.0.0.1:' + String(port)
  const timeout = healthTimeoutMs(DEFAULT_HEALTH_TIMEOUT_MS, 'TRICH_OPENCODE_HEALTH_TIMEOUT_MS')

  log('waiting for ' + url + '/api/info')
  const health = await checkHealth(url, password, timeout, rt, name, finalLogPath)

  if (health.ok == false) {
    log('health check failed: ' + health.why)
    try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
    if (createdByThisRun) {
      try {
        const info = inspectContainer(rt, name)

        if (info.exists && info.labelsKnown && labelsOwned(info.labels, rhash, context, work)) {
          runRuntime(rt.path, [ 'stop', '-t', '2', name ], { timeoutMs: 15000 })
          runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
        }
      }
      catch {
      }
    }
    cleanStaleMetadataFiles(metadataDir)
    throw new CliError('opencode container ' + name + ' failed health check: ' + health.why, 1)
  }
  const pid = (await inspectContainer(rt, name)).pid || Process.pid

  meta = {
    url,
    port,
    pid,
    container: name,
    runtime: rt.kind,
    work,
    context,
    image,
    version: health.version || '',
  }
  writeServerMeta(metadataDir, meta)
  log('container ready container=' + name + ' runtime=' + rt.kind + ' url=' + url
      + ' version=' + meta.version)
  await seedCredentials(url, password, finalLogPath)
  try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
  Process.stderr.write('trich-opencode: started container=' + name
                       + ' runtime=' + rt.kind + ' url=' + url
                       + ' log=' + finalLogPath + '\n')
  return await launchNative({
    nativeBin: opts.nativeBin,
    runtime,
    work,
    url,
    password,
    forwarded: opts.forwarded,
  })
}

function resolveHomeDir(opts) {
  const baseHome = Process.env.HOME || CONTAINER_HOME
  const raw = opts.home != null ? opts.home : baseHome
  const label = opts.home != null ? '--home' : 'HOME'
  const p = validatePathSyntax(raw, label, baseHome)
  const st = assertNoSymlinkComponents(p, label)

  if (st == null) {
    if (opts.home != null)
      throw new CliError('--home is not accessible: ' + p, 2)
    return p
  }
  if (st.isDirectory() == false) {
    if (opts.home != null)
      throw new CliError('--home is not a directory: ' + p, 2)
    return p
  }
  let real

  try {
    real = Fs.realpathSync(p)
  }
  catch {
    return p
  }
  return normalDir(real)
}

function authRequestFor(opts, home, metadataDir) {
  if (opts.authPath != null) {
    let info

    try {
      info = canonicalizeHostPath(opts.authPath, '--auth-path', home,
                                  { mustExist: true, kind: 'file' })
    }
    catch (err) {
      if (err instanceof CliError)
        throw err
      throw new CliError('--auth-path is not accessible: ' + opts.authPath
                         + ' (' + err.message + ')', 2)
    }
    return { path: info.path, placeholder: 0 }
  }
  const host = hostAuthPath(home)

  if (host.length > 0) {
    const info = canonicalizeHostPath(host, '--auth-path default', home, { kind: 'file' })

    if (info.st != null)
      return { path: info.path, placeholder: 0 }
  }
  const placeholder = canonicalizeHostPath(
    Path.join(metadataDir, 'auth-placeholder.json'),
    'auth placeholder path', home, {}).path

  return { path: placeholder, placeholder: 1 }
}

function prepareBufferSpec(opts) {
  const identity = bufferIdentityStart(opts)
  const runtime = resolveRuntimeArg(opts.runtime)
  const context = opts.contextId
  const home = resolveHomeDir(opts)
  const work = validateWork(opts.work, home)
  const metadataDir = Path.join(runtime, 'opencode', 'buffers', identity.bufferId)
  const dataRaw = opts.dataDir != null
    ? opts.dataDir
    : Path.join(metadataDir, 'data')
  const dataDir = canonicalizeHostPath(dataRaw, opts.dataDir != null ? '--data-dir' : '--data-dir default',
                                       home, { kind: 'dir' }).path
  const wtRaw = opts.worktreeDir != null
    ? opts.worktreeDir
    : Path.join(home, 'worktrees', identity.workspaceId)
  const worktreeDir = canonicalizeHostPath(wtRaw,
    opts.worktreeDir != null ? '--worktree-dir' : '--worktree-dir default',
    home, { kind: 'dir' }).path
  const authReq = authRequestFor(opts, home, metadataDir)
  const selection = selectExtraMounts({
    home,
    added: opts.added,
    selected: opts.selectedProvided ? opts.selected : null,
    work,
  })
  const config = buildBufferConfig({
    work,
    worktreeDir,
    home,
    selectedMounts: selection.ordered,
  })
  const name = expectedBufferContainerName(runtime, context, identity.bufferId)

  return {
    runtime,
    context,
    image: opts.image,
    work,
    home,
    bufferId: identity.bufferId,
    workspaceId: identity.workspaceId,
    metadataDir,
    dataDir,
    worktreeDir,
    authReq,
    selection,
    config,
    name,
  }
}

function metaMismatchBuffer(option, runningValue, requestedValue, runtime, bufferId) {
  throw new CliError('live opencode container for buffer ' + bufferId + ' has different '
                     + option + ': running=' + runningValue + ' requested=' + requestedValue
                     + '; refusing to reuse/replace; run: trich-opencode stop --runtime '
                     + runtime + ' --buffer-id ' + bufferId
                     + ' (or use another --runtime/--buffer-id)', 2)
}

function sanitizeContainerId(output) {
  const raw = String(output || '').trim().split(/\r?\n/)[ 0 ].trim()

  return /^[A-Za-z0-9_.:-]{1,128}$/.test(raw) ? raw : ''
}

async function ensureBufferCore(opts, spec) {
  const runtime = spec.runtime
  const context = spec.context
  const image = spec.image
  const work = spec.work
  const home = spec.home
  const bufferId = spec.bufferId
  const workspaceId = spec.workspaceId
  const metadataDir = spec.metadataDir
  const dataDir = spec.dataDir
  const worktreeDir = spec.worktreeDir
  const rhash = runtimeHash(runtime)
  const name = spec.name
  const runtimeExists = lstatSafe(runtime) != null

  if (runtimeExists)
    validateRuntimePath(runtime, false)
  readHostAuthKeys(spec.authReq.path)
  let meta = null

  if (lstatSafe(metadataDir) != null) {
    ensurePrivateDir(metadataDir, 'buffer metadata dir')
    meta = loadBufferMeta(metadataDir, runtime, bufferId)
  }
  let rt = null

  if (meta != null) {
    const expectedMeta = expectedBufferContainerName(runtime, meta.context, meta.buffer_id)

    if (!isExpectedBufferContainerName(meta.container, runtime, meta.context,
                                       meta.buffer_id))
      throw new CliError('server metadata container "' + meta.container
                         + '" does not match runtime/context/buffer container "'
                         + expectedMeta + '"; refusing to reuse or stop', 2)
    const checkMismatches = () => {
      if (meta.buffer_id != bufferId)
        metaMismatchBuffer('buffer', meta.buffer_id, bufferId, runtime, bufferId)
      if (meta.workspace_id != workspaceId)
        metaMismatchBuffer('workspace', meta.workspace_id, workspaceId, runtime, bufferId)
      if (opts.runtimeKind != 'auto' && opts.runtimeKind != meta.runtime)
        metaMismatchBuffer('runtime', meta.runtime, opts.runtimeKind, runtime, bufferId)
      if (meta.context != context)
        metaMismatchBuffer('context', meta.context, context, runtime, bufferId)
      if (meta.work != work)
        metaMismatchBuffer('work', meta.work, work, runtime, bufferId)
      if (meta.worktree != worktreeDir)
        metaMismatchBuffer('worktree', meta.worktree, worktreeDir, runtime, bufferId)
      if (meta.data_dir != dataDir)
        metaMismatchBuffer('data-dir', meta.data_dir, dataDir, runtime, bufferId)
      if (meta.auth_path != spec.authReq.path)
        metaMismatchBuffer('auth-path', meta.auth_path, spec.authReq.path, runtime, bufferId)
      if (meta.home != home)
        metaMismatchBuffer('home', meta.home, home, runtime, bufferId)
      if (!imagesEquivalent(meta.image, image))
        metaMismatchBuffer('image', meta.image, image, runtime, bufferId)
      if (meta.opencode_bin_present && (meta.opencode_bin || '') != (opts.opencodeBin || ''))
        metaMismatchBuffer('opencode-bin', meta.opencode_bin || '', opts.opencodeBin || '',
                           runtime, bufferId)
      if (opts.port != null && meta.port != opts.port)
        metaMismatchBuffer('port', String(meta.port), String(opts.port), runtime, bufferId)
      if (mountsCanon(meta.mounts) != mountsCanon(spec.selection.selected))
        metaMismatchBuffer('mounts', mountsCanon(meta.mounts),
                           mountsCanon(spec.selection.selected), runtime, bufferId)
    }
    let mismatchChecked = false

    // Keep live mismatches side-effect free: a live metadata pid means the
    // recorded container is running, so refuse before touching the runtime.
    if (pidAlive(meta.pid)) {
      checkMismatches()
      mismatchChecked = true
    }
    rt = findRecordedRuntime(meta.runtime)
    const info = inspectContainer(rt, meta.container)

    if (info.exists && info.running) {
      if (mismatchChecked == false)
        checkMismatches()
      if (info.labelsKnown == false)
        throw new CliError('cannot verify labels of container ' + meta.container
                           + '; refusing to reuse it', 2)
      if (labelsOwnedBuffer(info.labels, rhash, meta.context, meta.work,
                            meta.buffer_id, meta.workspace_id) == false)
        throw new CliError('container ' + meta.container
                           + ' exists but is not owned by this runtime/context/buffer (foreign); '
                           + 'refusing to reuse or stop it', 2)
      const port = await discoverPort(rt, meta.container)
      const url = 'http://127.0.0.1:' + String(port)
      const password = readPassword(metadataDir)

      if (password == null)
        throw new CliError('live container ' + meta.container
                           + ' has no valid password metadata; refusing to reuse it '
                           + '(run: trich-opencode stop --runtime ' + runtime
                           + ' --buffer-id ' + bufferId + ')', 2)
      const timeout = healthTimeoutMs(DEFAULT_HEALTH_TIMEOUT_MS,
        'TRICH_OPENCODE_HEALTH_TIMEOUT_MS')
      const health = await checkHealth(url, password, timeout, rt, meta.container, logPathSafe(metadataDir))

      if (health.ok == false)
        throw new CliError('live container ' + meta.container + ' failed health check: '
                           + health.why + '; refusing to reuse it (run: trich-opencode stop '
                           + '--runtime ' + runtime + ' --buffer-id ' + bufferId + ')', 2)
      if (port != meta.port || url != meta.url) {
        meta.port = port
        meta.url = url
      }
      if (health.version.length > 0)
        meta.version = health.version
      if (info.pid != null)
        meta.pid = info.pid
      if (meta.explicit_port == null && opts.port != null && opts.port == meta.port)
        meta.explicit_port = opts.port
      if (meta.runtime_kind_present == false)
        meta.runtime_kind = meta.runtime
      const logPath = ensureLogFile(metadataDir)

      writeBufferMeta(metadataDir, meta)
      logLine(logPath, 'reusing container=' + meta.container + ' buffer=' + bufferId
              + ' workspace=' + workspaceId + ' runtime=' + rt.kind + ' url=' + url
              + ' version=' + meta.version)
      fetchContainerLogs(rt, meta.container, logPath)
      const keys = readHostAuthKeys(spec.authReq.path)

      await seedCredentials(url, password, logPath, keys)
      Process.stderr.write('trich-opencode: reusing container=' + meta.container
                           + ' buffer=' + bufferId + ' runtime=' + rt.kind + ' url=' + url
                           + ' log=' + logPath + '\n')
      return {
        meta,
        rt,
        runtime,
        password,
        url,
        port,
        logPath,
        metadataDir,
        spec,
        action: 'reused',
      }
    }
    if (info.exists) {
      if (info.labelsKnown == false)
        throw new CliError('cannot verify labels of existing container ' + meta.container
                           + '; refusing to touch it', 2)
      if (labelsOwnedBuffer(info.labels, rhash, meta.context, meta.work,
                            meta.buffer_id, meta.workspace_id) == false)
        throw new CliError('container ' + meta.container
                           + ' exists but is not owned by this runtime/context/buffer (foreign); '
                           + 'refusing to reuse or stop it', 2)
      const rm = runRuntime(rt.path, [ 'rm', '-f', meta.container ], { timeoutMs: 15000 })

      if (rm.status != 0) {
        const after = inspectContainer(rt, meta.container)

        if (after.exists)
          throw new CliError('failed to remove stale owned container ' + meta.container
                             + ': ' + runtimeTail(rm), 1)
      }
      cleanStaleMetadataFiles(metadataDir)
      const logPath = ensureLogFile(metadataDir)

      logLine(logPath, 'stale container/state cleaned for ' + name + ' buffer=' + bufferId)
      meta = null
      rt = null
    }
    else {
      cleanStaleMetadataFiles(metadataDir)
      const logPath = ensureLogFile(metadataDir)

      logLine(logPath, 'stale metadata cleaned (container ' + meta.container + ' gone)')
      meta = null
      rt = null
    }
  }

  if (meta == null) {
    if (rt == null)
      rt = detectRuntime(opts.runtimeKind)
    for (const candidate of expectedBufferContainerNames(runtime, context, bufferId)) {
      const info = inspectContainer(rt, candidate)

      if (!info.exists)
        continue
      if (info.labelsKnown == false)
        throw new CliError('cannot verify labels of existing container ' + candidate
                           + '; refusing to stop/replace it', 2)
      if (labelsOwnedBuffer(info.labels, rhash, context, work, bufferId, workspaceId) == false)
        throw new CliError('container ' + candidate
                           + ' exists but is not owned by this runtime/context/buffer (foreign); '
                           + 'refusing to stop or replace it', 2)
      const rm = runRuntime(rt.path, [ 'rm', '-f', candidate ], { timeoutMs: 15000 })

      if (rm.status != 0) {
        const after = inspectContainer(rt, candidate)

        if (after.exists)
          throw new CliError('failed to remove stale owned container ' + candidate
                             + ': ' + runtimeTail(rm), 1)
      }
    }
  }

  const ensureOutput = []

  ensureImage(rt, image, ensureOutput)
  validateRuntimePath(runtime, true)
  ensurePrivateDir(Path.join(runtime, 'opencode'), 'opencode metadata dir')
  ensurePrivateDir(Path.join(runtime, 'opencode', 'buffers'), 'buffer metadata root')
  ensurePrivateDir(metadataDir, 'buffer metadata dir')
  ensurePrivateDir(dataDir, 'private opencode data dir')
  ensureWorktreeRoot(worktreeDir, 'worktree root')
  const finalLogPath = ensureLogFile(metadataDir)

  for (const part of ensureOutput) {
    const text = redact(part)

    if (text.trim().length > 0)
      logLine(finalLogPath, text.trim())
  }
  cleanStaleMetadataFiles(metadataDir)
  const authSource = spec.authReq.path

  if (spec.authReq.placeholder)
    writePrivateFile(authSource, '{}\n', 'auth placeholder')
  const password = Crypto.randomBytes(24).toString('base64url')

  registerSecret(password)
  registerSecret('opencode:' + password)
  registerSecret(basicAuth(password))
  writePrivateFile(Path.join(metadataDir, 'password'), password, 'password')
  const config = buildBufferConfig({
    work,
    worktreeDir,
    home,
    selectedMounts: spec.selection.ordered,
  })
  const args = buildBufferRunArgs({
    name,
    port: opts.port,
    rhash,
    context,
    work,
    worktreeDir,
    dataDir,
    authPath: authSource,
    home,
    bufferId,
    workspaceId,
    selectedMounts: spec.selection.ordered,
    config,
    tz: resolveTz(),
    opencodeBin: opts.opencodeBin,
    image,
  })
  const runEnv = { ...Process.env, OPENCODE_PASSWORD: password }
  const log = text => logLine(finalLogPath, text)

  log('starting container=' + name + ' runtime=' + rt.kind + ' image=' + image
      + ' work=' + work + ' buffer=' + bufferId + ' workspace=' + workspaceId
      + ' context=' + context + ' data=' + dataDir)
  const run = runRuntime(rt.path, args, { timeoutMs: 30000, env: runEnv })
  let createdByThisRun = false

  if (run.stdout)
    log('docker run output: ' + run.stdout.trim())
  if (run.stderr)
    log('docker run stderr: ' + run.stderr.trim())
  if (run.status != 0) {
    log('container start failed: ' + runtimeTail(run))
    // A failed run may have lost a name conflict against an already-owned
    // container; only remove one whose run returned a created container id
    // and whose labels still identify this runtime/context/buffer.
    cleanupFailedRunContainer(rt, name, run.stdout,
      labels => labelsOwnedBuffer(labels, rhash, context, work, bufferId, workspaceId))
    cleanStaleMetadataFiles(metadataDir)
    throw new CliError('container runtime failed to start ' + name + ' ('
                       + rt.kind + ' run exit ' + String(run.status) + '): '
                       + (runtimeTail(run) || 'no output'), 1)
  }
  createdByThisRun = true
  const containerId = sanitizeContainerId(run.stdout)
  let port

  try {
    port = await discoverPort(rt, name)
  }
  catch (err) {
    log('port discovery failed: ' + (err && err.message ? err.message : String(err)))
    if (createdByThisRun) {
      try {
        const info = inspectContainer(rt, name)

        if (info.exists && info.labelsKnown
            && labelsOwnedBuffer(info.labels, rhash, context, work, bufferId, workspaceId))
          runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
      }
      catch {
      }
    }
    cleanStaleMetadataFiles(metadataDir)
    try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
    throw err
  }
  const url = 'http://127.0.0.1:' + String(port)
  const timeout = healthTimeoutMs(DEFAULT_HEALTH_TIMEOUT_MS, 'TRICH_OPENCODE_HEALTH_TIMEOUT_MS')

  log('waiting for ' + url + '/api/info')
  const health = await checkHealth(url, password, timeout, rt, name, finalLogPath)

  if (health.ok == false) {
    log('health check failed: ' + health.why)
    try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
    if (createdByThisRun) {
      try {
        const info = inspectContainer(rt, name)

        if (info.exists && info.labelsKnown
            && labelsOwnedBuffer(info.labels, rhash, context, work, bufferId, workspaceId)) {
          runRuntime(rt.path, [ 'stop', '-t', '2', name ], { timeoutMs: 15000 })
          runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
        }
      }
      catch {
      }
    }
    cleanStaleMetadataFiles(metadataDir)
    throw new CliError('opencode container ' + name + ' failed health check: ' + health.why, 1)
  }
  const pid = (await inspectContainer(rt, name)).pid || Process.pid

  meta = {
    url,
    port,
    pid,
    container: name,
    container_id: containerId,
    runtime: rt.kind,
    runtime_kind: rt.kind,
    work,
    context,
    image,
    version: health.version || '',
    buffer_id: bufferId,
    workspace_id: workspaceId,
    worktree: worktreeDir,
    data_dir: dataDir,
    auth_path: authSource,
    home,
    opencode_bin: opts.opencodeBin || '',
    entrypoint: opts.opencodeBin || '',
    explicit_port: opts.port != null ? opts.port : null,
    mounts: spec.selection.selected,
  }
  writeBufferMeta(metadataDir, meta)
  log('container ready container=' + name + ' buffer=' + bufferId + ' runtime=' + rt.kind
      + ' url=' + url + ' version=' + meta.version)
  const keys = readHostAuthKeys(authSource)

  await seedCredentials(url, password, finalLogPath, keys)
  try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
  Process.stderr.write('trich-opencode: started container=' + name + ' buffer=' + bufferId
                       + ' runtime=' + rt.kind + ' url=' + url
                       + ' log=' + finalLogPath + '\n')
  return {
    meta,
    rt,
    runtime,
    password,
    url,
    port,
    logPath: finalLogPath,
    metadataDir,
    spec,
    action: 'started',
  }
}

async function ensureBufferInternal(opts) {
  registerHostAuthSecrets()
  validateRuntimeKind(opts.runtimeKind)
  const spec = prepareBufferSpec(opts)

  return await withBufferLock(spec.runtime, spec.bufferId,
                              () => ensureBufferCore(opts, spec))
}

function logPathSafe(metadataDir) {
  try {
    return ensureLogFile(metadataDir)
  }
  catch {
    return null
  }
}

function bufferEnsureSummary(result) {
  const meta = result.meta

  return {
    schema: SCHEMA_ENSURE,
    action: result.action,
    url: meta.url,
    port: meta.port,
    container: meta.container,
    container_name: meta.container,
    container_id: meta.container_id || '',
    buffer_id: meta.buffer_id,
    workspace_id: meta.workspace_id,
    context: meta.context,
    runtime: meta.runtime,
    image: meta.image,
    work: meta.work,
    worktree: meta.worktree,
    worktree_dir: meta.worktree,
    data_dir: meta.data_dir,
    auth_path: meta.auth_path,
    home: meta.home,
    runtime_kind: meta.runtime_kind || meta.runtime,
    opencode_bin: meta.opencode_bin || '',
    explicit_port: Number.isInteger(meta.explicit_port) ? meta.explicit_port : null,
    metadata: Path.join(result.metadataDir, 'server.json'),
    metadata_dir: result.metadataDir,
    password_file: Path.join(result.metadataDir, 'password'),
    log: result.logPath,
    log_path: result.logPath,
    version: meta.version,
    mounts: (meta.mounts || []).map(m => ({ path: m.path, ro: m.ro ? 1 : 0 })),
    selected_mounts: (meta.mounts || []).map(m => m.path),
    mounts_hash: meta.mounts_hash || sha256(mountsCanon(meta.mounts || [])),
    running: true,
    healthy: true,
  }
}

async function runBufferCmd(opts) {
  const result = await ensureBufferInternal(opts)

  return await launchNative({
    nativeBin: opts.nativeBin,
    runtime: result.runtime,
    work: result.meta.work,
    url: result.meta.url,
    password: result.password,
    forwarded: opts.forwarded,
  })
}

async function ensureCmd(opts) {
  if (opts.bufferId == null && opts.workspaceId == null)
    throw new CliError('--buffer-id or --workspace-id is required for ensure/start/up', 2)
  const result = await ensureBufferInternal(opts)

  printJson(bufferEnsureSummary(result))
  return 0
}

function statusBase(runtime) {
  const metadataDir = Path.join(runtime, 'opencode')

  return {
    schema: SCHEMA_STATUS,
    state: 'stopped',
    running: false,
    healthy: false,
    runtime_dir: runtime,
    metadata_dir: metadataDir,
    log: Path.join(metadataDir, 'opencode.log'),
    container: null,
    runtime: null,
    url: null,
    port: null,
    pid: null,
    work: null,
    context: null,
    image: null,
    version: null,
    reason: null,
  }
}

function printJson(obj) {
  Process.stdout.write(redact(JSON.stringify(obj, null, 2)) + '\n')
}

function humanStatus(out) {
  let line = out.state == 'stopped' ? 'not running' : out.state

  if (out.buffer_id != null)
    line += ' buffer=' + out.buffer_id
  if (out.workspace_id != null)
    line += ' workspace=' + out.workspace_id
  if (out.container != null)
    line += ' container=' + out.container
  if (out.runtime != null)
    line += ' runtime=' + out.runtime
  if (out.url != null)
    line += ' url=' + out.url
  if (out.port != null)
    line += ' port=' + String(out.port)
  if (out.pid != null)
    line += ' pid=' + String(out.pid)
  if (out.work != null)
    line += ' work=' + out.work
  if (out.context != null)
    line += ' context=' + out.context
  if (out.image != null)
    line += ' image=' + out.image
  if (out.version != null)
    line += ' version=' + out.version
  line += ' runtime-dir=' + out.runtime_dir + ' log=' + out.log
  if (out.reason != null)
    line += ' reason=' + redact(out.reason)
  Process.stdout.write(redact(line) + '\n')
}

function bufferStatusBase(runtime, bufferId) {
  const metadataDir = Path.join(runtime, 'opencode', 'buffers', bufferId)

  return {
    schema: SCHEMA_STATUS,
    state: 'stopped',
    running: false,
    healthy: false,
    runtime_dir: runtime,
    metadata_dir: metadataDir,
    password_file: Path.join(metadataDir, 'password'),
    log: Path.join(metadataDir, 'opencode.log'),
    buffer_id: bufferId,
    workspace_id: null,
    container: null,
    container_id: null,
    runtime: null,
    url: null,
    port: null,
    pid: null,
    work: null,
    context: null,
    worktree: null,
    data_dir: null,
    image: null,
    version: null,
    mounts: [],
    reason: null,
  }
}

function emitStatusOut(out, json) {
  if (json)
    printJson(out)
  else
    humanStatus(out)
}

async function computeBufferStatus(runtime, bufferId, expectedWorkspaceId, explicitWorkspace) {
  const out = bufferStatusBase(runtime, bufferId)
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null) {
    out.reason = 'runtime missing: ' + runtime
    return { out, code: 1 }
  }
  const metadataDir = out.metadata_dir
  const mdSt = lstatSafe(metadataDir)

  if (mdSt == null) {
    out.reason = 'buffer metadata missing: ' + metadataDir
    return { out, code: 1 }
  }
  ensurePrivateDir(metadataDir, 'buffer metadata dir')
  const meta = loadBufferMeta(metadataDir, runtime, bufferId)

  if (meta == null) {
    out.reason = 'server metadata missing: ' + Path.join(metadataDir, 'server.json')
    return { out, code: 1 }
  }
  registerHostAuthSecrets()
  registerAuthSecretsForPath(meta.auth_path)
  out.workspace_id = meta.workspace_id
  out.container = meta.container
  out.container_id = meta.container_id || null
  out.runtime = meta.runtime
  out.url = meta.url
  out.port = meta.port
  out.pid = meta.pid
  out.work = meta.work
  out.context = meta.context
  out.worktree = meta.worktree
  out.data_dir = meta.data_dir
  out.image = meta.image
  out.version = meta.version
  out.mounts = (meta.mounts || []).map(m => ({ path: m.path, ro: m.ro ? 1 : 0 }))
  if (meta.buffer_id != bufferId
      || (explicitWorkspace && meta.workspace_id != expectedWorkspaceId)) {
    out.state = 'mismatch'
    out.reason = 'metadata identity does not match requested buffer/workspace'
    return { out, code: 2 }
  }
  let rt

  try {
    rt = findRecordedRuntime(meta.runtime)
  }
  catch (err) {
    out.state = 'unhealthy'
    out.reason = err.message
    return { out, code: 2 }
  }
  const info = inspectContainer(rt, meta.container)

  if (info.exists == false) {
    out.state = 'stale'
    out.reason = 'recorded container is not present'
    return { out, code: 2 }
  }
  if (info.running == false) {
    out.state = 'stale'
    out.reason = 'recorded container is not running (state: ' + (info.status || 'unknown') + ')'
    return { out, code: 2 }
  }
  if (info.labelsKnown == false
      || labelsOwnedBuffer(info.labels, runtimeHash(runtime), meta.context, meta.work,
                          meta.buffer_id, meta.workspace_id) == false) {
    out.state = 'mismatch'
    out.reason = 'container labels do not identify this runtime/context/buffer'
    return { out, code: 2 }
  }
  const password = readPassword(metadataDir)

  if (password == null) {
    out.state = 'unhealthy'
    out.reason = 'password metadata missing or invalid'
    return { out, code: 2 }
  }
  const health = await checkHealth(meta.url, password, STATUS_HEALTH_TIMEOUT_MS, null, null, null)

  if (health.ok == false) {
    out.state = 'unhealthy'
    out.reason = health.why
    return { out, code: 2 }
  }
  if (health.version.length > 0)
    out.version = health.version
  out.state = 'running'
  out.running = true
  out.healthy = true
  return { out, code: 0 }
}

async function statusBufferCmd(runtime, opts) {
  const ident = resolveBufferIdentityLookup(runtime, opts)
  const result = await computeBufferStatus(runtime, ident.bufferId,
    ident.workspaceId, ident.explicitWorkspace)

  emitStatusOut(result.out, opts.json)
  return result.code
}

function listBufferIds(runtime) {
  const buffersDir = Path.join(runtime, 'opencode', 'buffers')
  const st = lstatSafe(buffersDir)

  if (st == null)
    return []
  if (st.isSymbolicLink() || st.isDirectory() == false)
    throw new CliError('buffer metadata root is not a directory (symlinks refused): '
                       + buffersDir, 2)
  const names = []

  for (const entry of Fs.readdirSync(buffersDir, { withFileTypes: true })) {
    if (entry.isDirectory() && BUFFER_ID_RE.test(entry.name))
      names.push(entry.name)
  }
  names.sort()
  return names
}

function hasBufferDirs(runtime) {
  if (lstatSafe(runtime) == null)
    return false
  try {
    return listBufferIds(runtime).length > 0
  }
  catch {
    return false
  }
}

async function statusListCmd(runtime, opts) {
  registerHostAuthSecrets()
  const out = {
    schema: SCHEMA_STATUS_ALL,
    runtime_dir: runtime,
    metadata_dir: Path.join(runtime, 'opencode'),
    buffers: [],
    reason: null,
  }
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null) {
    out.reason = 'runtime missing: ' + runtime
    if (opts.json)
      printJson(out)
    else
      Process.stdout.write('not running runtime-dir=' + runtime + ' reason='
                           + redact(out.reason) + '\n')
    return 1
  }
  const buffersDir = Path.join(runtime, 'opencode', 'buffers')

  if (lstatSafe(buffersDir) != null)
    ensurePrivateDir(buffersDir, 'buffer metadata root')
  const ids = listBufferIds(runtime)

  for (const id of ids) {
    const result = await computeBufferStatus(runtime, id, null, false)

    out.buffers.push(result.out)
  }
  if (opts.json) {
    printJson(out)
  }
  else if (out.buffers.length == 0) {
    Process.stdout.write('no buffers runtime-dir=' + runtime + '\n')
  }
  else {
    for (const b of out.buffers)
      humanStatus(b)
  }
  return 0
}

async function statusCmd(opts) {
  const runtime = resolveRuntimeArg(opts.runtime)

  registerHostAuthSecrets()
  if (opts.all)
    return await statusListCmd(runtime, opts)
  if (opts.bufferId != null || opts.workspaceId != null)
    return await statusBufferCmd(runtime, opts)
  if (lstatSafe(runtime) != null
      && lstatSafe(Path.join(runtime, 'opencode', 'server.json')) == null
      && hasBufferDirs(runtime))
    return await statusListCmd(runtime, opts)
  const out = statusBase(runtime)
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null) {
    out.reason = 'runtime missing: ' + runtime
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 1
  }
  const metadataDir = out.metadata_dir
  const mdSt = lstatSafe(metadataDir)

  if (mdSt == null) {
    out.reason = 'opencode metadata missing: ' + metadataDir
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 1
  }
  ensurePrivateDir(metadataDir, 'opencode metadata dir')
  const meta = loadServerMeta(metadataDir, runtime)

  if (meta == null) {
    out.reason = 'server metadata missing: ' + Path.join(metadataDir, 'server.json')
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 1
  }
  out.container = meta.container
  out.runtime = meta.runtime
  out.url = meta.url
  out.port = meta.port
  out.pid = meta.pid
  out.work = meta.work
  out.context = meta.context
  out.image = meta.image
  out.version = meta.version
  let rt

  try {
    rt = findRecordedRuntime(meta.runtime)
  }
  catch (err) {
    out.state = 'unhealthy'
    out.reason = err.message
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 2
  }
  const info = inspectContainer(rt, meta.container)

  if (info.exists == false) {
    out.state = 'stale'
    out.reason = 'recorded container is not present'
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 2
  }
  if (info.running == false) {
    out.state = 'stale'
    out.reason = 'recorded container is not running (state: ' + (info.status || 'unknown') + ')'
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 2
  }
  if (info.labelsKnown == false
      || labelsOwned(info.labels, runtimeHash(runtime), meta.context, meta.work) == false) {
    out.state = 'mismatch'
    out.reason = 'container labels do not identify this runtime/context'
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 2
  }
  const password = readPassword(metadataDir)

  if (password == null) {
    out.state = 'unhealthy'
    out.reason = 'password metadata missing or invalid'
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 2
  }
  const health = await checkHealth(meta.url, password, STATUS_HEALTH_TIMEOUT_MS, null, null, null)

  if (health.ok == false) {
    out.state = 'unhealthy'
    out.reason = health.why
    if (opts.json)
      printJson(out)
    else
      humanStatus(out)
    return 2
  }
  if (health.version.length > 0)
    out.version = health.version
  out.state = 'running'
  out.running = true
  out.healthy = true
  if (opts.json)
    printJson(out)
  else
    humanStatus(out)
  return 0
}

function stopBase(runtime) {
  return {
    schema: SCHEMA_STOP,
    stopped: false,
    not_running: true,
    runtime_dir: runtime,
    metadata_dir: Path.join(runtime, 'opencode'),
    log: Path.join(runtime, 'opencode', 'opencode.log'),
    container: null,
    runtime: null,
    cleaned: [],
  }
}

function humanStop(out) {
  let line

  if (out.stopped)
    line = 'stopped container=' + out.container + ' runtime=' + out.runtime
  else
    line = 'not running'
  if (out.buffer_id != null)
    line += ' buffer=' + out.buffer_id
  line += ' runtime-dir=' + out.runtime_dir
  if (out.cleaned.length > 0)
    line += ' cleaned=' + out.cleaned.join(',')
  line += ' log=' + out.log
  Process.stdout.write(redact(line) + '\n')
}

function emitStopOut(out, json) {
  if (json)
    printJson(out)
  else
    humanStop(out)
}

function isCorruptMetadataError(err) {
  if (err instanceof CliError == false || err.code != 2)
    return false
  const m = String(err.message || '')

  if (/permission|symlink|owned|non-regular|not a directory|changed during|too large|cannot open|cannot read/i.test(m))
    return false
  return /^invalid\/unsafe server metadata|^invalid server metadata|^server metadata |^refusing server metadata with secret-like|^duplicate server metadata/.test(m)
}

function availableRuntimes(kindHint) {
  const out = []
  const kinds = kindHint ? [ kindHint ] : [ 'docker', 'podman' ]

  for (const kind of kinds) {
    if (kind != 'docker' && kind != 'podman')
      continue
    const path = findOnPath(kind)

    if (path != null)
      out.push({ kind, path })
  }
  return out
}

function safeLabelContext(context) {
  return typeof context == 'string' && context.length > 0 && hasUnsafePathChars(context) == false
}

function safeLabelPath(work) {
  return typeof work == 'string' && work.startsWith('/') && work != '/'
    && hasUnsafePathChars(work) == false && work.includes(':') == false
    && work.split('/').includes('..') == false
}

function scannedNameMatches(runtime, name, context, bufferId) {
  if (name.startsWith('trich-code-')) {
    if (bufferId == null)
      return name == expectedContainerName(runtime, context)
    return name == expectedBufferContainerName(runtime, context, bufferId)
  }
  // Legacy long `trich-opencode-...` names remain scannable for cleanup of
  // containers created before the compact naming scheme.
  if (name.startsWith('trich-opencode-') == false)
    return true
  if (bufferId == null) {
    if (name == expectedContainerName(runtime, context))
      return true
    return name.startsWith('trich-opencode-' + sanitizeContext(context) + '-')
  }
  if (name == expectedBufferContainerName(runtime, context, bufferId))
    return true
  return name.startsWith('trich-opencode-' + sanitizeContext(context) + '-' + bufferId + '-')
}

function verifyScannedLegacyLabels(runtime, name, labels) {
  const rhash = runtimeHash(runtime)

  if (containerNameValid(name) == false)
    return null
  if (labels == null || labels[ 'trich.opencode' ] != '1'
      || labels[ 'trich.component' ] != 'opencode'
      || labels[ 'trich.runtime' ] != rhash)
    return null
  if (typeof labels[ 'trich.buffer' ] == 'string' && labels[ 'trich.buffer' ].length > 0)
    return null
  const context = labels[ 'trich.context' ]
  const work = labels[ 'trich.work' ]

  if (safeLabelContext(context) == false || safeLabelPath(work) == false)
    return null
  if (scannedNameMatches(runtime, name, context, null) == false)
    return null
  if (labelsOwned(labels, rhash, context, work) == false)
    return null
  return { context, work }
}

function verifyScannedBufferLabels(runtime, name, bufferId, labels) {
  const rhash = runtimeHash(runtime)

  if (containerNameValid(name) == false)
    return null
  if (labels == null || labels[ 'trich.buffer' ] != bufferId)
    return null
  if (labels[ 'trich.opencode' ] != '1' || labels[ 'trich.component' ] != 'opencode'
      || labels[ 'trich.runtime' ] != rhash)
    return null
  const context = labels[ 'trich.context' ]
  const workspace = labels[ 'trich.workspace' ]
  const work = labels[ 'trich.work' ]

  if (safeLabelContext(context) == false || safeLabelPath(work) == false
      || typeof workspace != 'string' || BUFFER_ID_RE.test(workspace) == false)
    return null
  if (scannedNameMatches(runtime, name, context, bufferId) == false)
    return null
  if (labelsOwnedBuffer(labels, rhash, context, work, bufferId, workspace) == false)
    return null
  return { context, workspace, work }
}

function scanOwnedRuntimeContainers(runtime, opts = {}) {
  const mode = opts.mode || (opts.bufferId != null ? 'buffer' : 'legacy')
  const owned = []
  const skipped = []
  const seen = new Set()

  for (const rt of availableRuntimes(opts.kindHint)) {
    const names = listRuntimeContainers(rt, runtimeHash(runtime))

    for (const name of names) {
      const key = rt.kind + ':' + name

      if (seen.has(key))
        continue
      seen.add(key)
      const info = inspectContainer(rt, name)

      if (info.exists == false)
        continue
      if (info.labelsKnown == false) {
        skipped.push({ container: name, runtime: rt.kind, reason: 'labels_unverifiable' })
        continue
      }
      const labels = info.labels
      const hasBuffer = typeof labels[ 'trich.buffer' ] == 'string'
        && labels[ 'trich.buffer' ].length > 0
      let kind = null
      let ident = null

      if (mode == 'buffer') {
        if (labels[ 'trich.buffer' ] != opts.bufferId)
          continue
        kind = 'buffer'
        ident = verifyScannedBufferLabels(runtime, name, opts.bufferId, labels)
      }
      else if (mode == 'legacy') {
        if (hasBuffer)
          continue
        kind = 'legacy'
        ident = verifyScannedLegacyLabels(runtime, name, labels)
      }
      else {
        kind = hasBuffer ? 'buffer' : 'legacy'
        ident = hasBuffer
          ? verifyScannedBufferLabels(runtime, name, labels[ 'trich.buffer' ], labels)
          : verifyScannedLegacyLabels(runtime, name, labels)
      }
      if (ident == null) {
        skipped.push({ container: name, runtime: rt.kind, reason: 'foreign_or_mismatched_labels',
                       buffer_id: hasBuffer ? labels[ 'trich.buffer' ] : null })
        continue
      }
      if (opts.contextId != null && ident.context != opts.contextId) {
        skipped.push({ container: name, runtime: rt.kind, reason: 'context_mismatch' })
        continue
      }
      if (opts.workspaceId != null && ident.workspace !== undefined
          && ident.workspace != opts.workspaceId) {
        skipped.push({ container: name, runtime: rt.kind, reason: 'workspace_mismatch' })
        continue
      }
      owned.push({
        rt,
        name,
        info,
        labels,
        kind,
        ident,
        buffer_id: kind == 'buffer' ? labels[ 'trich.buffer' ] : null,
        workspace_id: kind == 'buffer' ? ident.workspace : null,
        context: ident.context,
      })
    }
  }
  return { owned, skipped }
}

async function stopScannedContainer(rt, name, verifyLabels) {
  const info = inspectContainer(rt, name)

  if (info.exists == false)
    return false
  if (info.labelsKnown == false)
    throw new CliError('refusing to stop container ' + name
                       + ': cannot verify labels/identity', 2)
  if (verifyLabels(info.labels) == false)
    throw new CliError('refusing to stop container ' + name
                       + ': labels do not identify it as owned by this runtime/context/identity '
                       + '(foreign or mismatched)', 2)
  if (info.running) {
    const stop = runRuntime(rt.path, [ 'stop', '-t', '2', name ], { timeoutMs: 15000 })

    if (stop.status != 0) {
      const after = inspectContainer(rt, name)

      if (after.exists && after.running)
        throw new CliError('failed to stop container ' + name + ': '
                           + (runtimeTail(stop) || 'no output'), 1)
    }
  }
  const rm = runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })

  if (rm.status != 0) {
    const after = inspectContainer(rt, name)

    if (after.exists)
      throw new CliError('failed to remove container ' + name + ': '
                         + (runtimeTail(rm) || 'no output'), 1)
  }
  return true
}

function cleanupOrphanMetadataDir(metadataDir) {
  const st = lstatSafe(metadataDir)

  if (st == null)
    return { cleaned: [], removedDir: false }
  if (st.isSymbolicLink() || st.isDirectory() == false)
    throw new CliError('refusing to clean non-directory metadata path: ' + metadataDir, 2)
  const cleaned = cleanStaleMetadataFiles(metadataDir)
  let removedDir = false

  try {
    const entries = Fs.readdirSync(metadataDir)

    if (entries.length == 0) {
      Fs.rmdirSync(metadataDir)
      removedDir = true
    }
  }
  catch {
  }
  return { cleaned, removedDir }
}

function scannedVerify(runtime, entry) {
  if (entry.kind == 'buffer') {
    const bufferId = entry.buffer_id

    return labels => verifyScannedBufferLabels(runtime, entry.name, bufferId, labels) != null
  }
  return labels => verifyScannedLegacyLabels(runtime, entry.name, labels) != null
}

async function stopLegacyCmd(runtime) {
  const out = stopBase(runtime)
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null)
    return out
  const metadataDir = out.metadata_dir
  const mdSt = lstatSafe(metadataDir)
  let meta = null

  if (mdSt != null) {
    ensurePrivateDir(metadataDir, 'opencode metadata dir')
    meta = loadServerMeta(metadataDir, runtime)
  }
  if (meta == null) {
    const scan = scanOwnedRuntimeContainers(runtime, { mode: 'legacy' })

    if (scan.skipped.some(s => s.reason != 'context_mismatch')
        && scan.owned.length == 0)
      throw new CliError('refusing to stop legacy container: labels do not identify '
                         + 'an owned container for runtime/context', 2)
    const stopped = []

    for (const entry of scan.owned) {
      if (await stopScannedContainer(entry.rt, entry.name, scannedVerify(runtime, entry)))
        stopped.push(entry)
    }
    if (stopped.length > 0) {
      out.container = stopped[ 0 ].name
      out.runtime = stopped[ 0 ].rt.kind
      out.stopped = true
      out.not_running = false
    }
    if (mdSt != null)
      out.cleaned = cleanupOrphanMetadataDir(metadataDir).cleaned
    if (stopped.length > 0 && lstatSafe(out.log) != null) {
      try { logLine(out.log, 'stopped orphan container=' + out.container) } catch {}
    }
    return out
  }
  const expected = expectedContainerName(runtime, meta.context)

  if (!isExpectedContainerName(meta.container, runtime, meta.context))
    throw new CliError('refusing to stop container "' + meta.container
                       + '": metadata container does not match runtime/context container "'
                       + expected + '"', 2)
  const rt = findRecordedRuntime(meta.runtime)
  const info = inspectContainer(rt, meta.container)

  if (info.exists == false) {
    out.cleaned = cleanStaleMetadataFiles(metadataDir)
    return out
  }
  if (info.labelsKnown == false)
    throw new CliError('refusing to stop container ' + meta.container
                       + ': cannot verify labels/identity', 2)
  if (labelsOwned(info.labels, runtimeHash(runtime), meta.context, meta.work) == false)
    throw new CliError('refusing to stop container ' + meta.container
                       + ': labels do not identify it as owned by this runtime/context '
                       + '(foreign container)', 2)
  const logPath = Path.join(metadataDir, 'opencode.log')

  registerHostAuthSecrets()
  registerAuthSecretsForPath(meta.auth_path)
  try { readPassword(metadataDir) } catch {}
  if (lstatSafe(logPath) != null) {
    requirePrivateFile(logPath, 'opencode log')
    fetchContainerLogs(rt, meta.container, logPath)
  }
  if (info.running) {
    const stop = runRuntime(rt.path, [ 'stop', '-t', '2', meta.container ], { timeoutMs: 15000 })

    if (stop.status != 0) {
      const after = inspectContainer(rt, meta.container)

      if (after.exists && after.running)
        throw new CliError('failed to stop container ' + meta.container + ': '
                           + (runtimeTail(stop) || 'no output'), 1)
    }
  }
  const rm = runRuntime(rt.path, [ 'rm', '-f', meta.container ], { timeoutMs: 15000 })

  if (rm.status != 0) {
    const after = inspectContainer(rt, meta.container)

    if (after.exists)
      throw new CliError('failed to remove container ' + meta.container + ': '
                         + (runtimeTail(rm) || 'no output'), 1)
  }
  out.container = meta.container
  out.runtime = meta.runtime
  out.stopped = true
  out.not_running = false
  out.cleaned = cleanStaleMetadataFiles(metadataDir)
  if (lstatSafe(logPath) != null) {
    try { logLine(logPath, 'stopped container=' + meta.container) } catch {}
  }
  return out
}

function bufferStopBase(runtime, bufferId) {
  const metadataDir = Path.join(runtime, 'opencode', 'buffers', bufferId)

  return {
    schema: SCHEMA_STOP,
    stopped: false,
    not_running: true,
    runtime_dir: runtime,
    metadata_dir: metadataDir,
    password_file: Path.join(metadataDir, 'password'),
    log: Path.join(metadataDir, 'opencode.log'),
    buffer_id: bufferId,
    workspace_id: null,
    container: null,
    runtime: null,
    cleaned: [],
  }
}

async function stopOneBufferLocked(runtime, bufferId, requestedWorkspaceId, explicitWorkspace) {
  const out = bufferStopBase(runtime, bufferId)
  const metadataDir = out.metadata_dir
  const mdSt = lstatSafe(metadataDir)
  let meta = null

  if (mdSt != null) {
    ensurePrivateDir(metadataDir, 'buffer metadata dir')
    if (lstatSafe(Path.join(metadataDir, 'server.json')) != null)
      meta = loadBufferMeta(metadataDir, runtime, bufferId)
  }
  if (meta == null) {
    const scan = scanOwnedRuntimeContainers(runtime, {
      mode: 'buffer',
      bufferId,
      workspaceId: explicitWorkspace ? requestedWorkspaceId : null,
    })

    if (scan.skipped.some(s => s.reason == 'workspace_mismatch') && scan.owned.length == 0)
      throw new CliError('refusing to stop buffer ' + bufferId
                         + ': container workspace labels do not match requested --workspace-id "'
                         + requestedWorkspaceId + '"', 2)
    if (scan.skipped.length > 0 && scan.owned.length == 0)
      throw new CliError('refusing to stop buffer ' + bufferId
                         + ': container labels do not identify it as owned by this '
                         + 'runtime/context/buffer (foreign container)', 2)
    const stopped = []

    for (const entry of scan.owned) {
      if (await stopScannedContainer(entry.rt, entry.name, scannedVerify(runtime, entry)))
        stopped.push(entry)
    }
    if (stopped.length > 0) {
      out.container = stopped[ 0 ].name
      out.runtime = stopped[ 0 ].rt.kind
      out.stopped = true
      out.not_running = false
    }
    if (mdSt != null)
      out.cleaned = cleanupOrphanMetadataDir(metadataDir).cleaned
    if (stopped.length > 0 && lstatSafe(out.log) != null) {
      try { logLine(out.log, 'stopped orphan container=' + out.container
                           + ' buffer=' + bufferId) } catch {}
    }
    return out
  }
  if (meta.buffer_id != bufferId)
    throw new CliError('refusing to stop buffer ' + bufferId + ': metadata buffer_id "'
                       + meta.buffer_id + '" does not match', 2)
  if (meta.workspace_id.length > 0)
    out.workspace_id = meta.workspace_id
  if (explicitWorkspace && meta.workspace_id != requestedWorkspaceId)
    throw new CliError('refusing to stop container ' + meta.container
                       + ': metadata workspace_id "' + meta.workspace_id
                       + '" does not match requested --workspace-id "'
                       + requestedWorkspaceId + '"', 2)
  const expected = expectedBufferContainerName(runtime, meta.context, meta.buffer_id)

  if (!isExpectedBufferContainerName(meta.container, runtime, meta.context,
                                     meta.buffer_id))
    throw new CliError('refusing to stop container "' + meta.container
                       + '": metadata container does not match runtime/context/buffer container "'
                       + expected + '"', 2)
  const rt = findRecordedRuntime(meta.runtime)
  const info = inspectContainer(rt, meta.container)

  if (info.exists == false) {
    out.cleaned = cleanStaleMetadataFiles(metadataDir)
    return out
  }
  if (info.labelsKnown == false)
    throw new CliError('refusing to stop container ' + meta.container
                       + ': cannot verify labels/identity', 2)
  if (labelsOwnedBuffer(info.labels, runtimeHash(runtime), meta.context, meta.work,
                        meta.buffer_id, meta.workspace_id) == false)
    throw new CliError('refusing to stop container ' + meta.container
                       + ': labels do not identify it as owned by this runtime/context/buffer '
                       + '(foreign container)', 2)
  const logPath = Path.join(metadataDir, 'opencode.log')

  registerHostAuthSecrets()
  registerAuthSecretsForPath(meta.auth_path)
  try { readPassword(metadataDir) } catch {}
  if (lstatSafe(logPath) != null) {
    requirePrivateFile(logPath, 'opencode log')
    fetchContainerLogs(rt, meta.container, logPath)
  }
  if (info.running) {
    const stop = runRuntime(rt.path, [ 'stop', '-t', '2', meta.container ], { timeoutMs: 15000 })

    if (stop.status != 0) {
      const after = inspectContainer(rt, meta.container)

      if (after.exists && after.running)
        throw new CliError('failed to stop container ' + meta.container + ': '
                           + (runtimeTail(stop) || 'no output'), 1)
    }
  }
  const rm = runRuntime(rt.path, [ 'rm', '-f', meta.container ], { timeoutMs: 15000 })

  if (rm.status != 0) {
    const after = inspectContainer(rt, meta.container)

    if (after.exists)
      throw new CliError('failed to remove container ' + meta.container + ': '
                         + (runtimeTail(rm) || 'no output'), 1)
  }
  out.container = meta.container
  out.runtime = meta.runtime
  out.stopped = true
  out.not_running = false
  out.cleaned = cleanStaleMetadataFiles(metadataDir)
  if (lstatSafe(logPath) != null) {
    try { logLine(logPath, 'stopped container=' + meta.container + ' buffer=' + bufferId) } catch {}
  }
  return out
}

async function stopOneBuffer(runtime, bufferId, requestedWorkspaceId, explicitWorkspace) {
  const out = bufferStopBase(runtime, bufferId)
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null)
    return out

  return await withBufferLock(runtime, bufferId,
    () => stopOneBufferLocked(runtime, bufferId, requestedWorkspaceId, explicitWorkspace))
}

async function stopBufferCmd(runtime, opts) {
  const ident = resolveBufferIdentityLookup(runtime, opts)
  const out = await stopOneBuffer(runtime, ident.bufferId,
    ident.workspaceId, ident.explicitWorkspace)

  emitStopOut(out, opts.json)
  return 0
}

async function stopOrphanBufferAll(runtime, bufferId, metadataDir) {
  const scan = scanOwnedRuntimeContainers(runtime, { mode: 'buffer', bufferId })
  const res = bufferStopBase(runtime, bufferId)

  if (scan.skipped.length > 0 && scan.owned.length == 0) {
    return { res, skipped: scan.skipped, error: 'refusing to touch unowned/mismatched container for ' + bufferId
      + ': ' + scan.skipped.map(s => s.container + ' (' + s.reason + ')').join(', ') }
  }
  const stopped = []

  for (const entry of scan.owned) {
    if (await stopScannedContainer(entry.rt, entry.name, scannedVerify(runtime, entry)))
      stopped.push(entry)
  }
  if (stopped.length > 0) {
    res.container = stopped[ 0 ].name
    res.runtime = stopped[ 0 ].rt.kind
    res.stopped = true
    res.not_running = false
    if (lstatSafe(res.log) != null) {
      try { logLine(res.log, 'stopped orphan container=' + res.container
                           + ' buffer=' + bufferId) } catch {}
    }
  }
  const cleanup = cleanupOrphanMetadataDir(metadataDir)

  res.cleaned = cleanup.cleaned
  return { res, skipped: scan.skipped, error: null }
}

async function stopAllCmd(opts) {
  const runtime = resolveRuntimeArg(opts.runtime)

  if (opts.bufferId != null || opts.workspaceId != null)
    throw new CliError('--buffer-id/--workspace-id cannot be combined with --all/stop-all', 2)
  const out = {
    schema: SCHEMA_STOP_ALL,
    runtime_dir: runtime,
    metadata_dir: Path.join(runtime, 'opencode'),
    results: [],
    stopped: [],
    not_running: [],
    cleaned: [],
    skipped: [],
    errors: [],
  }
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null) {
    if (opts.json)
      printJson(out)
    else
      Process.stdout.write('not running runtime-dir=' + runtime + '\n')
    return 0
  }
  registerHostAuthSecrets()
  const opencodeDir = Path.join(runtime, 'opencode')

  if (lstatSafe(opencodeDir) != null) {
    ensurePrivateDir(opencodeDir, 'opencode metadata dir')
    const serverPath = Path.join(opencodeDir, 'server.json')

    if (lstatSafe(serverPath) != null) {
      try {
        const res = await stopLegacyCmd(runtime)

        out.results.push({ ...res, buffer_id: null, workspace_id: null })
        if (res.stopped)
          out.stopped.push(res.container)
        else
          out.not_running.push('legacy')
        for (const name of res.cleaned)
          out.cleaned.push('legacy:' + name)
      }
      catch (err) {
        if (isCorruptMetadataError(err)) {
          try {
            const scan = scanOwnedRuntimeContainers(runtime, { mode: 'legacy' })

            if (scan.skipped.length > 0 && scan.owned.length == 0) {
              for (const s of scan.skipped)
                out.skipped.push({ ...s, buffer_id: null })
              out.errors.push(redact('refusing to touch unowned/mismatched legacy container: '
                                     + scan.skipped.map(s => s.container + ' (' + s.reason + ')').join(', ')))
            }
            else {
              const res = stopBase(runtime)

              for (const entry of scan.owned) {
                if (await stopScannedContainer(entry.rt, entry.name, scannedVerify(runtime, entry))) {
                  res.container = entry.name
                  res.runtime = entry.rt.kind
                  res.stopped = true
                  res.not_running = false
                  out.stopped.push(entry.name)
                }
              }
              const cleanup = cleanupOrphanMetadataDir(opencodeDir)

              res.cleaned = cleanup.cleaned
              for (const name of cleanup.cleaned)
                out.cleaned.push('legacy:' + name)
              out.results.push({ ...res, buffer_id: null, workspace_id: null })
              if (res.stopped == false)
                out.not_running.push('legacy')
              for (const s of scan.skipped)
                out.skipped.push({ ...s, buffer_id: null })
            }
          }
          catch (err2) {
            out.errors.push(redact(err2 && err2.message ? err2.message : String(err2)))
          }
        }
        else {
          out.errors.push(redact(err && err.message ? err.message : String(err)))
        }
      }
    }
    else {
      try {
        const scan = scanOwnedRuntimeContainers(runtime, { mode: 'legacy' })

        for (const s of scan.skipped)
          out.skipped.push({ ...s, buffer_id: null })
        for (const entry of scan.owned) {
          if (await stopScannedContainer(entry.rt, entry.name, scannedVerify(runtime, entry))) {
            out.stopped.push(entry.name)
            const res = stopBase(runtime)

            res.container = entry.name
            res.runtime = entry.rt.kind
            res.stopped = true
            res.not_running = false
            out.results.push({ ...res, buffer_id: null, workspace_id: null })
          }
        }
        const cleanup = cleanupOrphanMetadataDir(opencodeDir)

        for (const name of cleanup.cleaned)
          out.cleaned.push('legacy:' + name)
      }
      catch (err) {
        out.errors.push(redact(err && err.message ? err.message : String(err)))
      }
    }
    const buffersDir = Path.join(opencodeDir, 'buffers')

    if (lstatSafe(buffersDir) != null) {
      ensurePrivateDir(buffersDir, 'buffer metadata root')
      const ids = listBufferIds(runtime)

      for (const id of ids) {
        try {
          const res = await stopOneBuffer(runtime, id, null, false)

          out.results.push(res)
          if (res.stopped)
            out.stopped.push(res.container)
          else
            out.not_running.push(id)
          for (const name of res.cleaned)
            out.cleaned.push(id + ':' + name)
        }
        catch (err) {
          if (isCorruptMetadataError(err)) {
            try {
              const metadataDir = Path.join(buffersDir, id)
              const orphan = await withBufferLock(runtime, id,
                () => stopOrphanBufferAll(runtime, id, metadataDir))

              for (const s of orphan.skipped)
                out.skipped.push({ ...s, buffer_id: id })
              if (orphan.error != null)
                out.errors.push(redact(orphan.error))
              else {
                out.results.push(orphan.res)
                if (orphan.res.stopped)
                  out.stopped.push(orphan.res.container)
                else
                  out.not_running.push(id)
                for (const name of orphan.res.cleaned)
                  out.cleaned.push(id + ':' + name)
              }
            }
            catch (err2) {
              out.errors.push(redact(err2 && err2.message ? err2.message : String(err2)))
            }
          }
          else {
            out.errors.push(redact(err && err.message ? err.message : String(err)))
          }
        }
      }
    }
  }
  // Stop owned orphan containers whose metadata directory is missing entirely.
  try {
    const scan = scanOwnedRuntimeContainers(runtime, { mode: 'any' })

    for (const s of scan.skipped)
      out.skipped.push(s)
    for (const entry of scan.owned) {
      try {
        const stopEntry = () => stopScannedContainer(entry.rt, entry.name,
                                                     scannedVerify(runtime, entry))
        const stopped = entry.kind == 'buffer' && entry.buffer_id != null
          && BUFFER_ID_RE.test(entry.buffer_id)
          ? await withBufferLock(runtime, entry.buffer_id, stopEntry)
          : await stopEntry()

        if (stopped) {
          out.stopped.push(entry.name)
          const res = bufferStopBase(runtime, entry.buffer_id || '')

          res.container = entry.name
          res.runtime = entry.rt.kind
          res.stopped = true
          res.not_running = false
          if (entry.kind == 'buffer' && entry.buffer_id) {
            out.results.push(res)
          }
        }
      }
      catch (err) {
        out.errors.push(redact(err && err.message ? err.message : String(err)))
      }
    }
  }
  catch (err) {
    out.errors.push(redact(err && err.message ? err.message : String(err)))
  }
  if (opts.json) {
    printJson(out)
  }
  else {
    if (out.stopped.length == 0 && out.not_running.length == 0 && out.errors.length == 0
        && out.skipped.length == 0)
      Process.stdout.write('not running runtime-dir=' + runtime + '\n')
    for (const name of out.stopped)
      Process.stdout.write(redact('stopped container=' + name + ' runtime-dir=' + runtime) + '\n')
    for (const id of out.not_running)
      Process.stdout.write(redact('not running buffer=' + id + ' runtime-dir=' + runtime) + '\n')
    for (const s of out.skipped)
      Process.stdout.write(redact('skipped container=' + s.container + ' reason=' + s.reason) + '\n')
  }
  if (out.errors.length > 0) {
    Process.stderr.write('trich-opencode: stop-all failed: ' + redact(out.errors.join('; ')) + '\n')
    return 2
  }
  return 0
}

async function stopCmd(opts) {
  const runtime = resolveRuntimeArg(opts.runtime)

  if (opts.all)
    return await stopAllCmd({ runtime, json: opts.json })
  if (opts.bufferId != null || opts.workspaceId != null)
    return await stopBufferCmd(runtime, opts)
  const out = await stopLegacyCmd(runtime)

  emitStopOut(out, opts.json)
  return 0
}

function tailFile(path, lineCount) {
  const st = requirePrivateFile(path, 'opencode log')

  if (st == null)
    return null
  let fd

  try {
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW)
  }
  catch (err) {
    throw new CliError('cannot open opencode log ' + path + ': ' + err.message, 1)
  }
  try {
    const fst = Fs.fstatSync(fd)

    if (fst.isFile() == false || fst.uid != Process.geteuid())
      throw new CliError('refusing opencode log changed during read: ' + path, 2)
    if (lineCount == 0)
      return ''
    const maxRead = 512 * 1024
    const start = Math.max(0, fst.size - maxRead)
    const buf = Buffer.alloc(fst.size - start)

    Fs.readSync(fd, buf, 0, buf.length, start)
    let text = buf.toString('utf8')

    if (start > 0) {
      const nl = text.indexOf('\n')

      if (nl >= 0)
        text = text.slice(nl + 1)
    }
    const lines = text.split(/\r?\n/)

    if (lines.length > 0 && lines[ lines.length - 1 ] == '')
      lines.pop()
    return lines.slice(-lineCount).join('\n') + (lines.length > 0 ? '\n' : '')
  }
  finally {
    Fs.closeSync(fd)
  }
}

function logsCmd(opts) {
  const runtime = resolveRuntimeArg(opts.runtime)
  const lines = opts.lines != null ? opts.lines : DEFAULT_LINES
  const ident = resolveBufferIdentityLookup(runtime, opts)

  registerHostAuthSecrets()
  if (ident != null) {
    const metadataDir = Path.join(runtime, 'opencode', 'buffers', ident.bufferId)

    try {
      const meta = loadBufferMeta(metadataDir, runtime, ident.bufferId)

      if (meta != null)
        registerAuthSecretsForPath(meta.auth_path)
    }
    catch {
    }
  }
  const logPath = ident == null
    ? Path.join(runtime, 'opencode', 'opencode.log')
    : Path.join(runtime, 'opencode', 'buffers', ident.bufferId, 'opencode.log')
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null)
    throw new CliError('opencode log missing (runtime missing: ' + runtime + '): '
                       + logPath, 1)
  const text = tailFile(logPath, lines)

  if (text == null)
    throw new CliError('opencode log missing: ' + logPath, 1)
  Process.stdout.write(redact(text))
  return 0
}

function resumeMismatch(option, savedValue, requestedValue, runtime, bufferId) {
  throw new CliError('resume spec mismatch for buffer ' + bufferId + ' option ' + option
                     + ': saved=' + savedValue + ' requested=' + requestedValue
                     + '; refusing to mutate container/metadata', 2, 'refused')
}

function requireResumeSpec(meta, metadataDir) {
  const missing = []

  if ((meta.work || '').length == 0)
    missing.push('work')
  if (meta.worktree_present == false || (meta.worktree || '').length == 0)
    missing.push('worktree_dir')
  if (meta.data_dir_present == false || (meta.data_dir || '').length == 0)
    missing.push('data_dir')
  if (meta.auth_path_present == false || (meta.auth_path || '').length == 0)
    missing.push('auth_path')
  if (meta.home_present == false || (meta.home || '').length == 0)
    missing.push('home')
  if ((meta.image || '').length == 0)
    missing.push('image')
  if (meta.mounts_present == false)
    missing.push('mounts')
  if (missing.length > 0)
    throw new CliError('saved server spec is incomplete (missing ' + missing.join(', ')
                       + '): ' + Path.join(metadataDir, 'server.json'), 1, 'not_found')
}

function emitResumeError(opts, err) {
  const exitCode = typeof err.code == 'number' ? err.code : 1
  const payload = {
    schema: SCHEMA_ERROR,
    ok: false,
    command: 'resume',
    code: err.jsonCode || 'error',
    exit_code: exitCode,
    message: redact(err.message),
  }

  Process.stderr.write(JSON.stringify(payload) + '\n')
  if (opts && opts.json)
    printJson(payload)
  return exitCode
}

function prepareResumeStart(meta, metadataDir) {
  let work

  try {
    work = validateWork(meta.work, meta.home)
  }
  catch {
    throw new CliError('saved work directory is not accessible: ' + meta.work, 1, 'not_found')
  }
  if (work != meta.work)
    throw new CliError('saved work path resolves differently: saved=' + meta.work
                       + ' resolved=' + work + '; refusing to start', 2, 'refused')
  for (const m of meta.mounts || []) {
    let info

    try {
      info = canonicalizeHostPath(m.path, 'saved selected mount', meta.home,
                                  { mustExist: true, kind: 'dir' })
    }
    catch (err) {
      if (err instanceof CliError)
        throw new CliError('saved selected mount path is not accessible/unsafe: ' + m.path
                           + ' (' + err.message + '); refusing to start', 2, 'refused')
      throw err
    }
    if (info.path != m.path)
      throw new CliError('saved selected mount path resolves differently: saved=' + m.path
                         + ' resolved=' + info.path + '; refusing to start', 2, 'refused')
  }
  for (const [ label, saved, kind ] of [
    [ 'saved worktree root', meta.worktree, 'dir' ],
    [ 'saved data dir', meta.data_dir, 'dir' ],
  ]) {
    if ((saved || '').length == 0)
      continue
    let info

    try {
      info = canonicalizeHostPath(saved, label, meta.home, { kind })
    }
    catch (err) {
      if (err instanceof CliError)
        throw new CliError(label + ' is not accessible/unsafe: ' + saved
                           + ' (' + err.message + '); refusing to start', 2, 'refused')
      throw err
    }
    if (info.path != saved)
      throw new CliError(label + ' path resolves differently: saved=' + saved
                         + ' resolved=' + info.path + '; refusing to start', 2, 'refused')
  }
  const placeholder = canonicalizeHostPath(Path.join(metadataDir, 'auth-placeholder.json'),
                                           'auth placeholder', meta.home, {}).path

  if (meta.auth_path != placeholder) {
    let info

    try {
      info = canonicalizeHostPath(meta.auth_path, 'saved auth path', meta.home,
                                  { mustExist: true, kind: 'file' })
    }
    catch {
      throw new CliError('saved auth path is not accessible (refusing to modify host auth): '
                         + meta.auth_path, 2, 'refused')
    }
    if (info.path != meta.auth_path)
      throw new CliError('saved auth path resolves differently: saved=' + meta.auth_path
                         + ' resolved=' + info.path + '; refusing to start', 2, 'refused')
  }
  return placeholder
}

async function startBufferFromResumeSpec(meta, rt, runtime, metadataDir, placeholder) {
  registerHostAuthSecrets()
  registerAuthSecretsForPath(meta.auth_path)
  const rhash = runtimeHash(runtime)
  const image = normalizeImageName(meta.image)
  const ensureOutput = []

  ensureImage(rt, image, ensureOutput)
  ensurePrivateDir(runtime, 'runtime dir')
  ensurePrivateDir(Path.join(runtime, 'opencode'), 'opencode metadata dir')
  ensurePrivateDir(Path.join(runtime, 'opencode', 'buffers'), 'buffer metadata root')
  ensurePrivateDir(metadataDir, 'buffer metadata dir')
  ensurePrivateDir(meta.data_dir, 'private opencode data dir')
  ensureWorktreeRoot(meta.worktree, 'worktree root')
  if (meta.auth_path == placeholder && lstatSafe(placeholder) == null)
    writePrivateFile(placeholder, '{}\n', 'auth placeholder')
  const finalLogPath = ensureLogFile(metadataDir)

  for (const part of ensureOutput) {
    const text = redact(part)

    if (text.trim().length > 0)
      logLine(finalLogPath, text.trim())
  }
  const password = Crypto.randomBytes(24).toString('base64url')

  registerSecret(password)
  registerSecret('opencode:' + password)
  registerSecret(basicAuth(password))
  writePrivateFile(Path.join(metadataDir, 'password'), password, 'password')
  const name = expectedBufferContainerName(runtime, meta.context, meta.buffer_id)
  const config = buildBufferConfig({
    work: meta.work,
    worktreeDir: meta.worktree,
    home: meta.home,
    selectedMounts: meta.mounts,
  })
  const args = buildBufferRunArgs({
    name,
    port: meta.explicit_port,
    rhash,
    context: meta.context,
    work: meta.work,
    worktreeDir: meta.worktree,
    dataDir: meta.data_dir,
    authPath: meta.auth_path,
    home: meta.home,
    bufferId: meta.buffer_id,
    workspaceId: meta.workspace_id,
    selectedMounts: meta.mounts,
    config,
    tz: resolveTz(),
    opencodeBin: meta.opencode_bin ? meta.opencode_bin : null,
    image,
  })
  const runEnv = { ...Process.env, OPENCODE_PASSWORD: password }
  const log = text => logLine(finalLogPath, text)

  log('resuming container=' + name + ' runtime=' + rt.kind + ' image=' + image
      + ' work=' + meta.work + ' buffer=' + meta.buffer_id
      + ' workspace=' + meta.workspace_id + ' context=' + meta.context
      + ' data=' + meta.data_dir + ' mounts=' + String((meta.mounts || []).length))
  const run = runRuntime(rt.path, args, { timeoutMs: 30000, env: runEnv })
  let createdByThisRun = false

  if (run.stdout)
    log('docker run output: ' + run.stdout.trim())
  if (run.stderr)
    log('docker run stderr: ' + run.stderr.trim())
  if (run.status != 0) {
    log('container start failed: ' + runtimeTail(run))
    cleanupFailedRunContainer(rt, name, run.stdout,
      labels => labelsOwnedBuffer(labels, rhash, meta.context, meta.work,
                                  meta.buffer_id, meta.workspace_id))
    throw new CliError('container runtime failed to start ' + name + ' ('
                       + rt.kind + ' run exit ' + String(run.status) + '): '
                       + (runtimeTail(run) || 'no output'), 1, 'start_failed')
  }
  createdByThisRun = true
  const containerId = sanitizeContainerId(run.stdout)
  let port

  try {
    port = await discoverPort(rt, name)
  }
  catch (err) {
    log('port discovery failed: ' + (err && err.message ? err.message : String(err)))
    if (createdByThisRun) {
      try {
        const info = inspectContainer(rt, name)

        if (info.exists && info.labelsKnown
            && labelsOwnedBuffer(info.labels, rhash, meta.context, meta.work,
                                 meta.buffer_id, meta.workspace_id))
          runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
      }
      catch {
      }
    }
    throw err
  }
  const url = 'http://127.0.0.1:' + String(port)
  const timeout = healthTimeoutMs(DEFAULT_HEALTH_TIMEOUT_MS, 'TRICH_OPENCODE_HEALTH_TIMEOUT_MS')

  log('waiting for ' + url + '/api/info')
  const health = await checkHealth(url, password, timeout, rt, name, finalLogPath)

  if (health.ok == false) {
    log('health check failed: ' + health.why)
    try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
    if (createdByThisRun) {
      try {
        const info = inspectContainer(rt, name)

        if (info.exists && info.labelsKnown
            && labelsOwnedBuffer(info.labels, rhash, meta.context, meta.work,
                                 meta.buffer_id, meta.workspace_id)) {
          runRuntime(rt.path, [ 'stop', '-t', '2', name ], { timeoutMs: 15000 })
          runRuntime(rt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })
        }
      }
      catch {
      }
    }
    throw new CliError('opencode container ' + name + ' failed health check: '
                       + health.why, 1, 'start_failed')
  }
  const pid = (await inspectContainer(rt, name)).pid || Process.pid
  const canonical = mountsCanon(meta.mounts)

  const next = {
    url,
    port,
    pid,
    container: name,
    container_id: containerId,
    runtime: rt.kind,
    runtime_kind: rt.kind,
    context: meta.context,
    work: meta.work,
    worktree: meta.worktree,
    data_dir: meta.data_dir,
    auth_path: meta.auth_path,
    home: meta.home,
    buffer_id: meta.buffer_id,
    workspace_id: meta.workspace_id,
    image,
    opencode_bin: meta.opencode_bin || '',
    entrypoint: meta.opencode_bin || '',
    explicit_port: Number.isInteger(meta.explicit_port) ? meta.explicit_port : null,
    version: health.version || '',
    mounts: meta.mounts,
    mounts_present: true,
    mounts_canonical: canonical,
    mounts_hash: sha256(canonical),
  }

  writeBufferMeta(metadataDir, next)
  log('container ready container=' + name + ' buffer=' + meta.buffer_id
      + ' runtime=' + rt.kind + ' url=' + url + ' version=' + next.version)
  const keys = readHostAuthKeys(meta.auth_path)

  await seedCredentials(url, password, finalLogPath, keys)
  try { fetchContainerLogs(rt, name, finalLogPath) } catch {}
  Process.stderr.write('trich-opencode: started container=' + name + ' buffer='
                       + meta.buffer_id + ' runtime=' + rt.kind + ' url=' + url
                       + ' log=' + finalLogPath + '\n')
  return {
    meta: next,
    rt,
    runtime,
    password,
    url,
    port,
    logPath: finalLogPath,
    metadataDir,
    action: 'started',
  }
}

async function resumeCmdInner(opts) {
  if (opts.bufferId == null && opts.workspaceId == null)
    throw new CliError('--buffer-id or --workspace-id is required for resume', 2, 'refused')
  const runtime = resolveRuntimeArg(opts.runtime)
  const rtSt = lstatSafe(runtime)

  if (rtSt == null)
    throw new CliError('buffer metadata not found for runtime ' + runtime, 1, 'not_found')
  validateRuntimePath(runtime, false)
  const ident = resolveBufferIdentityLookup(runtime, opts)

  return await withBufferLock(runtime, ident.bufferId,
                              () => resumeCmdLocked(opts, runtime, ident))
}

async function resumeCmdLocked(opts, runtime, ident) {
  const buffersDir = Path.join(runtime, 'opencode', 'buffers')

  for (const [ dir, label ] of [
    [ Path.join(runtime, 'opencode'), 'opencode metadata dir' ],
    [ buffersDir, 'buffer metadata root' ],
  ]) {
    if (lstatSafe(dir) == null)
      throw new CliError('buffer metadata not found: ' + dir, 1, 'not_found')
    ensurePrivateDir(dir, label)
  }
  const metadataDir = Path.join(buffersDir, ident.bufferId)

  if (lstatSafe(metadataDir) == null)
    throw new CliError('buffer metadata not found for ' + ident.bufferId + ': ' + metadataDir,
                       1, 'not_found')
  ensurePrivateDir(metadataDir, 'buffer metadata dir')
  const meta = loadBufferMeta(metadataDir, runtime, ident.bufferId)

  if (meta == null)
    throw new CliError('server metadata not found: ' + Path.join(metadataDir, 'server.json'),
                       1, 'not_found')
  registerHostAuthSecrets()
  registerAuthSecretsForPath(meta.auth_path)
  requireResumeSpec(meta, metadataDir)
  if (ident.explicitWorkspace && meta.workspace_id != ident.workspaceId)
    resumeMismatch('workspace', meta.workspace_id, ident.workspaceId, runtime, meta.buffer_id)
  if (opts.contextProvided && opts.contextId != meta.context)
    resumeMismatch('context', meta.context, opts.contextId, runtime, meta.buffer_id)
  if (opts.workProvided) {
    const work = validateWork(opts.work, meta.home)

    if (work != meta.work)
      resumeMismatch('work', meta.work, work, runtime, meta.buffer_id)
  }
  if (opts.homeProvided) {
    const home = resolveHomeDir(opts)

    if (home != meta.home)
      resumeMismatch('home', meta.home, home, runtime, meta.buffer_id)
  }
  if (opts.imageProvided && !imagesEquivalent(meta.image, opts.image))
    resumeMismatch('image', meta.image, opts.image, runtime, meta.buffer_id)
  if (opts.runtimeKindProvided && opts.runtimeKind != 'auto'
      && opts.runtimeKind != meta.runtime)
    resumeMismatch('runtime-kind', meta.runtime, opts.runtimeKind, runtime, meta.buffer_id)
  if (opts.portProvided) {
    const savedPort = Number.isInteger(meta.explicit_port) ? String(meta.explicit_port)
      : 'ephemeral'

    if (Number.isInteger(meta.explicit_port) == false
        || opts.port != meta.explicit_port)
      resumeMismatch('port', savedPort, String(opts.port), runtime, meta.buffer_id)
  }
  if (opts.worktreeProvided) {
    const wt = canonicalizeHostPath(opts.worktreeDir, '--worktree-dir', meta.home,
                                    { kind: 'dir' }).path

    if (wt != meta.worktree)
      resumeMismatch('worktree-dir', meta.worktree, wt, runtime, meta.buffer_id)
  }
  if (opts.dataProvided) {
    const dd = canonicalizeHostPath(opts.dataDir, '--data-dir', meta.home,
                                    { kind: 'dir' }).path

    if (dd != meta.data_dir)
      resumeMismatch('data-dir', meta.data_dir, dd, runtime, meta.buffer_id)
  }
  if (opts.authProvided) {
    const ap = canonicalizeHostPath(opts.authPath, '--auth-path', meta.home,
                                    { kind: 'file' }).path

    if (ap != meta.auth_path)
      resumeMismatch('auth-path', meta.auth_path, ap, runtime, meta.buffer_id)
  }
  if (opts.opencodeBinProvided && (opts.opencodeBin || '') != (meta.opencode_bin || ''))
    resumeMismatch('opencode-bin', meta.opencode_bin || '', opts.opencodeBin || '',
                   runtime, meta.buffer_id)
  if (opts.extraProvided || opts.selectedProvided) {
    let selection

    try {
      selection = selectExtraMounts({
        home: meta.home,
        work: meta.work,
        added: opts.added,
        selected: opts.selectedProvided ? opts.selected : null,
      })
    }
    catch (err) {
      if (err instanceof CliError && err.code == 2)
        resumeMismatch('mounts', mountsCanon(meta.mounts),
                       'invalid selection: ' + err.message, runtime, meta.buffer_id)
      throw err
    }
    if (mountsCanon(selection.selected) != mountsCanon(meta.mounts))
      resumeMismatch('mounts', mountsCanon(meta.mounts),
                     mountsCanon(selection.selected), runtime, meta.buffer_id)
  }
  const expected = expectedBufferContainerName(runtime, meta.context, meta.buffer_id)

  if (!isExpectedBufferContainerName(meta.container, runtime, meta.context,
                                     meta.buffer_id))
    throw new CliError('server metadata container "' + meta.container
                       + '" does not match expected container "' + expected
                       + '"; refusing to reuse or start', 2, 'refused')
  const rhash = runtimeHash(runtime)
  const rt = findRecordedRuntime(meta.runtime)
  const info = inspectContainer(rt, meta.container)

  if (info.exists) {
    if (info.labelsKnown == false)
      throw new CliError('cannot verify labels of existing container ' + meta.container
                         + '; refusing to resume it', 2, 'refused')
    if (labelsOwnedBuffer(info.labels, rhash, meta.context, meta.work,
                          meta.buffer_id, meta.workspace_id) == false)
      throw new CliError('container ' + meta.container
                         + ' exists but is not owned by this runtime/context/buffer '
                         + '(foreign or mismatched labels); refusing to resume it',
                         2, 'refused')
    if (info.running && opts.restart !== 1) {
      const port = await discoverPort(rt, meta.container)
      const url = 'http://127.0.0.1:' + String(port)
      const password = readPassword(metadataDir)

      if (password == null)
        throw new CliError('live container ' + meta.container
                           + ' has no valid password metadata; refusing to reuse it',
                           2, 'refused')
      const timeout = healthTimeoutMs(DEFAULT_HEALTH_TIMEOUT_MS,
        'TRICH_OPENCODE_HEALTH_TIMEOUT_MS')
      const health = await checkHealth(url, password, timeout, rt, meta.container, null)

      if (health.ok == false)
        throw new CliError('live container ' + meta.container + ' failed health check: '
                           + health.why + '; refusing to reuse it', 2, 'refused')
      if (port != meta.port || url != meta.url) {
        meta.port = port
        meta.url = url
      }
      if (health.version.length > 0)
        meta.version = health.version
      if (info.pid != null)
        meta.pid = info.pid
      if (meta.runtime_kind_present == false)
        meta.runtime_kind = meta.runtime
      writeBufferMeta(metadataDir, meta)
      const logPath = ensureLogFile(metadataDir)

      logLine(logPath, 'reusing container=' + meta.container + ' buffer=' + meta.buffer_id
              + ' workspace=' + meta.workspace_id + ' runtime=' + rt.kind + ' url=' + url
              + ' version=' + meta.version)
      fetchContainerLogs(rt, meta.container, logPath)
      const keys = readHostAuthKeys(meta.auth_path)

      await seedCredentials(url, password, logPath, keys)
      Process.stderr.write('trich-opencode: reusing container=' + meta.container
                           + ' buffer=' + meta.buffer_id + ' runtime=' + rt.kind
                           + ' url=' + url + ' log=' + logPath + '\n')
      return {
        meta,
        rt,
        runtime,
        password,
        url,
        port,
        logPath,
        metadataDir,
        action: 'reused',
      }
    }
    const placeholder = prepareResumeStart(meta, metadataDir)
    if (info.running) {
      const stop = runRuntime(rt.path, [ 'stop', '-t', '2', meta.container ], { timeoutMs: 15000 })

      if (stop.status != 0) {
        const after = inspectContainer(rt, meta.container)

        if (after.exists && after.running)
          throw new CliError('failed to stop container ' + meta.container + ': '
                             + (runtimeTail(stop) || 'no output'), 1, 'refused')
      }
    }
    const rm = runRuntime(rt.path, [ 'rm', '-f', meta.container ], { timeoutMs: 15000 })

    if (rm.status != 0) {
      const after = inspectContainer(rt, meta.container)

      if (after.exists)
        throw new CliError('failed to remove ' + (opts.restart === 1 ? '' : 'stale ')
                           + 'owned container ' + meta.container
                           + ': ' + runtimeTail(rm), 1, 'refused')
    }
    ensureLogFile(metadataDir)
    logLine(Path.join(metadataDir, 'opencode.log'),
            (opts.restart === 1 ? 'restarting container=' : 'stale container cleaned for ')
            + expected + ' buffer=' + meta.buffer_id)
    return await startBufferFromResumeSpec(meta, rt, runtime, metadataDir, placeholder)
  }
  const placeholder = prepareResumeStart(meta, metadataDir)

  return await startBufferFromResumeSpec(meta, rt, runtime, metadataDir, placeholder)
}

async function resumeCmd(opts) {
  try {
    const result = await resumeCmdInner(opts)

    printJson(bufferEnsureSummary(result))
    return 0
  }
  catch (err) {
    if (err instanceof CliError)
      return emitResumeError(opts, err)
    throw err
  }
}

async function restartCmd(opts) {
  return await resumeCmd({ ...opts, restart: 1 })
}

function candidatesCmd(opts) {
  const work = validateWork(opts.work)
  const home = resolveHomeDir(opts)
  const full = candidateList(work, home, Fs.existsSync, opts.added)
  const candidates = full.map(c => ({ path: c.path, label: c.label, ro: c.ro, value: c.value }))
  const defaultSelection = full
    .filter(c => c.value == null || c.value)
    .map(c => c.path)
  const out = {
    schema: SCHEMA_CANDIDATES,
    command: 'candidates',
    work,
    home,
    candidates,
    defaultSelection,
  }

  if (opts.json) {
    printJson(out)
  }
  else {
    const lines = []

    for (const c of candidates)
      lines.push('candidate ' + c.path + ' label=' + c.label + ' ro=' + String(c.ro)
                 + ' value=' + String(c.value))
    for (const p of defaultSelection)
      lines.push('default ' + p)
    Process.stdout.write((lines.length > 0 ? lines.join('\n') + '\n' : 'no candidates\n'))
  }
  return 0
}

function tryDetectRuntime(kind) {
  try {
    return detectRuntime(kind)
  }
  catch {
    return null
  }
}

function listRuntimeContainers(rt, rhash) {
  const r = runRuntime(rt.path,
    [ 'ps', '-a', '--filter', 'label=trich.opencode=1',
      '--filter', 'label=trich.runtime=' + rhash,
      '--format', '{{.Names}}' ], { timeoutMs: 5000 })

  if (r.error != null || r.status != 0)
    return []
  const names = []
  const seen = new Set()

  for (const raw of String(r.stdout || '').split(/\r?\n/)) {
    const name = raw.trim()

    if (containerNameValid(name) && seen.has(name) == false) {
      seen.add(name)
      names.push(name)
    }
  }
  names.sort()
  return names
}

function removeDirTree(dir) {
  const st = lstatSafe(dir)

  if (st == null)
    return false
  if (st.isSymbolicLink() || st.isDirectory() == false)
    throw new CliError('refusing to remove non-directory orphan path: ' + dir, 2)
  if (st.uid != Process.geteuid())
    throw new CliError('refusing to remove orphan dir not owned by current user: ' + dir, 2)
  Fs.rmSync(dir, { recursive: true })
  return true
}

function cleanupStaleBufferMeta(metadataDir) {
  const cleaned = cleanStaleMetadataFiles(metadataDir)
  let removedDir = false

  try {
    const entries = Fs.readdirSync(metadataDir)

    if (entries.length == 0) {
      Fs.rmdirSync(metadataDir)
      removedDir = true
    }
  }
  catch {
  }
  return { cleaned, removedDir }
}

async function pruneOrphanDir(state, id, metadataDir) {
  const { out, rhash, opts } = state
  const matches = []

  if (state.autoRt != null) {
    if (state.listedContainers == null)
      state.listedContainers = listRuntimeContainers(state.autoRt, rhash)
    for (const name of state.listedContainers) {
      const info = inspectContainer(state.autoRt, name)

      if (info.exists == false)
        continue
      if (info.labelsKnown == false) {
        out.skipped.push({ buffer_id: id, container: name, reason: 'labels_unverifiable' })
        return
      }
      if (info.labels[ 'trich.buffer' ] == id)
        matches.push({ info, name })
    }
  }
  if (matches.length == 0 && opts.contextProvided) {
    out.skipped.push({ buffer_id: id, reason: 'context_unknown' })
    return
  }
  for (const { info, name } of matches) {
    const l = info.labels
    const owned = l[ 'trich.opencode' ] == '1' && l[ 'trich.component' ] == 'opencode'
      && l[ 'trich.runtime' ] == rhash && l[ 'trich.buffer' ] == id
      && typeof l[ 'trich.workspace' ] == 'string' && l[ 'trich.workspace' ].length > 0
      && typeof l[ 'trich.context' ] == 'string'

    if (owned == false) {
      out.skipped.push({ buffer_id: id, container: name,
                         reason: 'foreign_or_mismatched_labels' })
      return
    }
    if (opts.contextProvided && l[ 'trich.context' ] != opts.contextId) {
      out.skipped.push({ buffer_id: id, container: name, reason: 'context_mismatch' })
      return
    }
    if (info.running) {
      out.skipped.push({ buffer_id: id, container: name, reason: 'live_orphan_container' })
      return
    }
    const rm = runRuntime(state.autoRt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })

    if (rm.status != 0) {
      const after = inspectContainer(state.autoRt, name)

      if (after.exists) {
        out.errors.push(redact('failed to remove orphan container ' + name + ': '
                               + runtimeTail(rm)))
        return
      }
    }
    out.removed.push({ kind: 'container', buffer_id: id, container: name })
  }
  let removed = false

  try {
    removed = removeDirTree(metadataDir)
  }
  catch (err) {
    out.errors.push(redact(err.message))
    return
  }
  if (removed)
    out.removed.push({ kind: 'dir', buffer_id: id, path: metadataDir })
}

async function pruneBufferDir(state, id, metadataDir) {
  const { runtime, rhash, opts, out } = state
  const serverPath = Path.join(metadataDir, 'server.json')

  if (lstatSafe(serverPath) == null) {
    await pruneOrphanDir(state, id, metadataDir)
    return
  }
  let meta

  try {
    meta = loadBufferMeta(metadataDir, runtime, id)
  }
  catch (err) {
    out.errors.push(redact(err.message))
    return
  }
  if (meta == null) {
    await pruneOrphanDir(state, id, metadataDir)
    return
  }
  state.processed.add(meta.container)
  if (opts.contextProvided && meta.context != opts.contextId) {
    out.skipped.push({ buffer_id: id, container: meta.container, reason: 'context_mismatch' })
    return
  }
  const expected = expectedBufferContainerName(runtime, meta.context, meta.buffer_id)

  if (meta.buffer_id != id || !isExpectedBufferContainerName(meta.container, runtime,
                                                             meta.context,
                                                             meta.buffer_id)) {
    out.skipped.push({ buffer_id: id, container: meta.container,
                       reason: 'metadata_mismatch' })
    return
  }
  let rt

  try {
    rt = findRecordedRuntime(meta.runtime)
  }
  catch (err) {
    out.errors.push(redact(err.message))
    return
  }
  const info = inspectContainer(rt, meta.container)

  state.processed.add(meta.container)
  if (info.exists == false) {
    const res = cleanupStaleBufferMeta(metadataDir)

    out.removed.push({ kind: 'metadata', buffer_id: id, container: meta.container,
                       cleaned: res.cleaned })
    if (res.removedDir)
      out.removed.push({ kind: 'dir', buffer_id: id, path: metadataDir })
    return
  }
  if (info.labelsKnown == false) {
    out.skipped.push({ buffer_id: id, container: meta.container,
                       reason: 'labels_unverifiable' })
    return
  }
  if (labelsOwnedBuffer(info.labels, rhash, meta.context, meta.work,
                        meta.buffer_id, meta.workspace_id) == false) {
    out.skipped.push({ buffer_id: id, container: meta.container,
                       reason: 'foreign_or_mismatched_labels' })
    return
  }
  let live = false

  if (info.running) {
    let password = null

    try {
      password = readPassword(metadataDir)
    }
    catch {
      password = null
    }
    if (password != null) {
      const health = await checkHealth(meta.url, password, STATUS_HEALTH_TIMEOUT_MS,
                                       null, null, null)

      live = health.ok
    }
    if (live) {
      state.kept.add(meta.container)
      out.skipped.push({ buffer_id: id, container: meta.container, reason: 'live' })
      return
    }
  }
  let removedContainer = false

  if (info.running) {
    const stop = runRuntime(rt.path, [ 'stop', '-t', '2', meta.container ],
                            { timeoutMs: 15000 })

    if (stop.status != 0) {
      const after = inspectContainer(rt, meta.container)

      if (after.exists && after.running) {
        out.errors.push(redact('failed to stop stale container ' + meta.container + ': '
                               + runtimeTail(stop)))
        return
      }
    }
  }
  const rm = runRuntime(rt.path, [ 'rm', '-f', meta.container ], { timeoutMs: 15000 })

  if (rm.status != 0) {
    const after = inspectContainer(rt, meta.container)

    if (after.exists) {
      out.errors.push(redact('failed to remove stale container ' + meta.container + ': '
                             + runtimeTail(rm)))
      return
    }
  }
  else {
    removedContainer = true
  }
  if (removedContainer)
    out.removed.push({ kind: 'container', buffer_id: id, container: meta.container })
  const res = cleanupStaleBufferMeta(metadataDir)

  out.removed.push({ kind: 'metadata', buffer_id: id, container: meta.container,
                     cleaned: res.cleaned })
  if (res.removedDir)
    out.removed.push({ kind: 'dir', buffer_id: id, path: metadataDir })
}

function emitPruneOut(out, json) {
  if (json) {
    printJson(out)
    return
  }
  if (out.removed.length == 0 && out.skipped.length == 0 && out.errors.length == 0) {
    Process.stdout.write('nothing to prune runtime-dir=' + out.runtime_dir + '\n')
    return
  }
  for (const item of out.removed) {
    let line = 'removed ' + item.kind

    if (item.buffer_id != null)
      line += ' buffer=' + item.buffer_id
    if (item.container != null)
      line += ' container=' + item.container
    if (item.path != null)
      line += ' path=' + item.path
    if (Array.isArray(item.cleaned) && item.cleaned.length > 0)
      line += ' cleaned=' + item.cleaned.join(',')
    Process.stdout.write(redact(line) + '\n')
  }
  for (const item of out.skipped) {
    Process.stdout.write(redact('skipped buffer=' + (item.buffer_id || '')
                                + (item.container ? ' container=' + item.container : '')
                                + ' reason=' + item.reason) + '\n')
  }
  for (const err of out.errors)
    Process.stderr.write('trich-opencode: prune error: ' + redact(err) + '\n')
}

async function pruneCmd(opts) {
  const runtime = resolveRuntimeArg(opts.runtime)
  const out = {
    schema: SCHEMA_PRUNE,
    runtime_dir: runtime,
    metadata_dir: Path.join(runtime, 'opencode'),
    context_id: opts.contextProvided ? opts.contextId : null,
    removed: [],
    skipped: [],
    errors: [],
  }
  const rtSt = validateRuntimePath(runtime, false)

  if (rtSt == null) {
    emitPruneOut(out, opts.json)
    return 0
  }
  const opencodeDir = Path.join(runtime, 'opencode')

  if (lstatSafe(opencodeDir) == null) {
    emitPruneOut(out, opts.json)
    return 0
  }
  ensurePrivateDir(opencodeDir, 'opencode metadata dir')
  const buffersDir = Path.join(opencodeDir, 'buffers')

  if (lstatSafe(buffersDir) == null) {
    emitPruneOut(out, opts.json)
    return 0
  }
  ensurePrivateDir(buffersDir, 'buffer metadata root')
  const rhash = runtimeHash(runtime)
  const state = {
    runtime,
    rhash,
    opts,
    out,
    processed: new Set(),
    kept: new Set(),
    autoRt: tryDetectRuntime('auto'),
    listedContainers: null,
  }
  const ids = listBufferIds(runtime)

  for (const id of ids) {
    try {
      await pruneBufferDir(state, id, Path.join(buffersDir, id))
    }
    catch (err) {
      out.errors.push(redact(err && err.message ? err.message : String(err)))
    }
  }
  if (state.autoRt != null) {
    if (state.listedContainers == null)
      state.listedContainers = listRuntimeContainers(state.autoRt, rhash)
    for (const name of state.listedContainers) {
      if (state.processed.has(name))
        continue
      const info = inspectContainer(state.autoRt, name)

      if (info.exists == false)
        continue
      if (info.labelsKnown == false) {
        out.skipped.push({ container: name, reason: 'labels_unverifiable' })
        continue
      }
      const l = info.labels
      const owned = l[ 'trich.opencode' ] == '1' && l[ 'trich.component' ] == 'opencode'
        && l[ 'trich.runtime' ] == rhash && typeof l[ 'trich.buffer' ] == 'string'
        && l[ 'trich.buffer' ].length > 0 && typeof l[ 'trich.workspace' ] == 'string'
        && l[ 'trich.workspace' ].length > 0

      if (owned == false) {
        out.skipped.push({ container: name, reason: 'foreign_or_mismatched_labels' })
        continue
      }
      if (opts.contextProvided && l[ 'trich.context' ] != opts.contextId) {
        out.skipped.push({ container: name, reason: 'context_mismatch' })
        continue
      }
      if (info.running) {
        out.skipped.push({ container: name, reason: 'live_orphan_container' })
        continue
      }
      const rm = runRuntime(state.autoRt.path, [ 'rm', '-f', name ], { timeoutMs: 15000 })

      if (rm.status != 0) {
        const after = inspectContainer(state.autoRt, name)

        if (after.exists) {
          out.errors.push(redact('failed to remove orphan container ' + name + ': '
                                 + runtimeTail(rm)))
          continue
        }
      }
      out.removed.push({ kind: 'container', container: name, buffer_id: l[ 'trich.buffer' ] })
    }
  }
  emitPruneOut(out, opts.json)
  if (out.errors.length > 0)
    return 2
  return 0
}

function parseOrHelp(parseFn, args) {
  try {
    return { opts: parseFn(args) }
  }
  catch (err) {
    if (err instanceof CliError && err.message == 'HELP') {
      Process.stdout.write(usage())
      return { help: true }
    }
    throw err
  }
}

async function main(argv) {
  const args = argv.slice()
  let command = null

  if (args.length == 0)
    throw new CliError('missing command (run, ensure, resume, candidates, prune, status, stop, stop-all, logs, buffer; see --help)', 2)
  if (args[0] == '--help' || args[0] == '-h') {
    Process.stdout.write(usage())
    return 0
  }
  if (args[0] == 'buffer') {
    args.shift()
    if (args.length == 0)
      throw new CliError('missing buffer subcommand (ensure, start, up, resume, candidates, prune, status, stop, logs; see --help)', 2)
    if (args[0] == '--help' || args[0] == '-h') {
      Process.stdout.write(usage())
      return 0
    }
    if ([ 'ensure', 'start', 'up', 'resume', 'restart', 'candidates', 'prune',
          'status', 'stop', 'logs' ].includes(args[0]) == false)
      throw new CliError('unknown buffer subcommand: ' + args[0] + ' (see --help)', 2)
    command = args.shift()
  }
  else if ([ 'run', 'ensure', 'start', 'up', 'resume', 'restart', 'candidates', 'prune',
             'status', 'stop', 'stop-all', 'logs' ].includes(args[0])) {
    command = args.shift()
  }
  else {
    throw new CliError('unknown command: ' + args[0] + ' (see --help)', 2)
  }
  if (command == 'run') {
    const parsed = parseOrHelp(a => parseContainerArgs(a, 'run'), args)

    if (parsed.help)
      return 0
    return await runCmd(parsed.opts)
  }
  if (command == 'ensure' || command == 'start' || command == 'up') {
    const parsed = parseOrHelp(a => parseContainerArgs(a, 'ensure'), args)

    if (parsed.help)
      return 0
    return await ensureCmd(parsed.opts)
  }
  if (command == 'resume') {
    const parsed = parseOrHelp(a => parseContainerArgs(a, 'resume'), args)

    if (parsed.help)
      return 0
    return await resumeCmd(parsed.opts)
  }
  if (command == 'restart') {
    const parsed = parseOrHelp(a => parseContainerArgs(a, 'restart'), args)

    if (parsed.help)
      return 0
    return await restartCmd(parsed.opts)
  }
  if (command == 'candidates') {
    const parsed = parseOrHelp(parseCandidatesArgs, args)

    if (parsed.help)
      return 0
    return candidatesCmd(parsed.opts)
  }
  if (command == 'prune') {
    const parsed = parseOrHelp(parsePruneArgs, args)

    if (parsed.help)
      return 0
    return await pruneCmd(parsed.opts)
  }
  if (command == 'status') {
    const opts = parseLookupArgs(args, 'status')

    if (opts.help) {
      Process.stdout.write(usage())
      return 0
    }
    return await statusCmd(opts)
  }
  if (command == 'stop') {
    const opts = parseLookupArgs(args, 'stop')

    if (opts.help) {
      Process.stdout.write(usage())
      return 0
    }
    return await stopCmd(opts)
  }
  if (command == 'stop-all') {
    const opts = parseLookupArgs(args, 'stop-all')

    if (opts.help) {
      Process.stdout.write(usage())
      return 0
    }
    return await stopAllCmd(opts)
  }
  const opts = parseLookupArgs(args, 'logs')

  if (opts.help) {
    Process.stdout.write(usage())
    return 0
  }
  return logsCmd(opts)
}

export {
  CliError,
  DEFAULT_IMAGE,
  DEFAULT_RUNTIME,
  CONTAINER_PORT,
  containerHome,
  containerAuthPath,
  builtinMounts,
  normalizeExtraEntry,
  extrasList,
  candidateList,
  selectExtraMounts,
  mountsCanon,
  buildBufferMountList,
  buildBufferMountArgs,
  buildBufferConfig,
  buildBufferRunArgs,
  expectedContainerName,
  expectedBufferContainerName,
  legacyContainerName,
  legacyBufferContainerName,
  expectedContainerNames,
  expectedBufferContainerNames,
  validateIdentity,
  parseContainerArgs,
  parseLookupArgs,
  ensureBufferInternal as ensureBuffer,
  ensureCmd,
  resumeCmd,
  candidatesCmd,
  pruneCmd,
  parseCandidatesArgs,
  parsePruneArgs,
  stopOneBuffer as stopBuffer,
  stopAllCmd as stopAll,
  computeBufferStatus as statusBuffer,
  statusListCmd as statusAll,
  logsCmd,
  bufferEnsureSummary,
}

const INVOKED = Process.argv[1] ? Path.resolve(Process.argv[1]) : ''
let IS_MAIN = false

try {
  IS_MAIN = INVOKED.length > 0 && Fs.realpathSync(INVOKED) == HERE_FOR_MAIN()
}
catch {
  IS_MAIN = false
}

function HERE_FOR_MAIN() {
  return Fs.realpathSync(fileURLToPath(import.meta.url))
}

if (IS_MAIN) {
  Promise.resolve(main(Process.argv.slice(2))).then(code => {
    Process.exitCode = typeof code == 'number' ? code : 0
  }).catch(err => {
    if (err instanceof CliError) {
      Process.stderr.write('trich-opencode: ' + redact(err.message) + '\n')
      Process.exitCode = err.code || 1
      return
    }
    Process.stderr.write('trich-opencode: ' + redact(err && err.message ? err.message : String(err)) + '\n')
    Process.exitCode = 1
  })
}
