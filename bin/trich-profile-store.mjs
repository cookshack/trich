#!/usr/bin/env node

// Dependency-free versioned JSON file store shared by the native profile/global
// tools and (with the matching Go implementation in logic-go/profile_store.go)
// the Node-free launcher. One small JSON document per store:
//
//   <profile-dir>/profile.json   scope=profile (opt/state/window/meta/legacy)
//   <trich>/global.json    scope=global  (opt/meta/legacy)
//
// Reads validate ownership, regular/non-symlink type, permissions, size and
// strict schema/version bounds. Writes are serialized with an explicit
// cross-process lock file (O_CREAT|O_EXCL with pid staleness check, matching
// the Go implementation) and use temp-file + fsync + atomic rename + directory
// fsync. Permission modes are created 0600 inside 0700 directories.

import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'

export const PROFILE_DEFAULT = 'Main'
export const SCHEMA_VERSION = 1
export const STORE_SCHEMA = 'trich-profile-store/v1'
export const STORE_META_VERSION = '1'
export const PROFILE_STORE_FILENAME = 'profile.json'
export const GLOBAL_STORE_FILENAME = 'global.json'
export const LEGACY_PROFILE_FILENAME = 'profile.db'
export const LEGACY_GLOBAL_FILENAME = 'global.db'
export const LEGACY_BACKUP_SUFFIX = '.bak'
export const STORE_LOCK_SUFFIX = '.lock'
export const STORE_MAX_BYTES = 4 * 1024 * 1024
export const STORE_MAX_KEY = 256
export const STORE_MAX_DEPTH = 32
export const STORE_MAX_NODES = 100000
export const STORE_MAX_MAP_KEYS = 4096
export const STORE_MAX_STRING = 1024 * 1024
export const STORE_LOCK_TIMEOUT_MS = 10000

const O_NOFOLLOW = Fs.constants.O_NOFOLLOW || 0
const O_CLOEXEC = Fs.constants.O_CLOEXEC || 0
const O_EXCL = Fs.constants.O_EXCL || 0
const O_CREAT = Fs.constants.O_CREAT || 0
const O_RDWR = Fs.constants.O_RDWR || 0
const O_RDONLY = Fs.constants.O_RDONLY || 0
const O_WRONLY = Fs.constants.O_WRONLY || 0

export class ProfileError extends Error
{
  constructor(message, code = 1)
  {
    super(message)
    this.name = 'ProfileError'
    this.code = code
  }
}

export function validateProfileName
(name) {
  if (typeof name != 'string' || /^[A-Z][a-z]+$/.test(name) == 0)
    throw new ProfileError('invalid profile name (expected ^[A-Z][a-z]+$)', 2)
  return name
}

export function serializeJson
(value) {
  let text

  try {
    text = JSON.stringify(value)
  }
  catch {
    throw new ProfileError('value is not JSON-serializable', 2)
  }
  if (text === undefined)
    throw new ProfileError('value is not JSON-serializable', 2)
  return text
}

export function parseJson
(text) {
  if (typeof text != 'string')
    throw new ProfileError('JSON input must be text', 2)
  try {
    return JSON.parse(text)
  }
  catch {
    throw new ProfileError('invalid JSON value', 2)
  }
}

export function stableStringify
(value) {
  if (value === null || typeof value != 'object')
    return JSON.stringify(value)
  if (Array.isArray(value))
    return '[' + value.map(item => stableStringify(item)).join(',') + ']'
  const keys = Object.keys(value).sort()

  return '{' + keys.map(key => JSON.stringify(key) + ':' + stableStringify(value[key])).join(',') + '}'
}

const WINDOW_FIELDS = new Set([ 'width', 'height', 'maximized', 'fullscreen', 'bounds', 'assist', 'assist_width' ])
const WINDOW_ASSIST_MAX_WIDTH = 1000
const BOUNDS_FIELDS = new Set([ 'x', 'y', 'width', 'height' ])

function validatePositiveInteger
(value, label) {
  if (typeof value != 'number' || Number.isSafeInteger(value) == 0 || value <= 0)
    throw new ProfileError('invalid window ' + label, 2)
  return value
}

function validateInteger
(value, label) {
  if (typeof value != 'number' || Number.isSafeInteger(value) == 0)
    throw new ProfileError('invalid window ' + label, 2)
  return value
}

export function validateWindowState
(input) {
  if (input === null || typeof input != 'object' || Array.isArray(input))
    throw new ProfileError('window state must be a JSON object', 2)
  for (const key of Object.keys(input)) {
    if (WINDOW_FIELDS.has(key) == 0)
      throw new ProfileError('unknown window field', 2)
  }
  for (const key of [ 'width', 'height', 'maximized', 'fullscreen' ]) {
    if (Object.hasOwn(input, key) == 0)
      throw new ProfileError('missing window ' + key, 2)
  }
  const width = validatePositiveInteger(input.width, 'width')
  const height = validatePositiveInteger(input.height, 'height')
  if (typeof input.maximized != 'boolean')
    throw new ProfileError('invalid window maximized', 2)
  if (typeof input.fullscreen != 'boolean')
    throw new ProfileError('invalid window fullscreen', 2)
  const normalized = {
    width,
    height,
    maximized: input.maximized,
    fullscreen: input.fullscreen
  }

  if (Object.hasOwn(input, 'assist') && input.assist !== undefined) {
    if (typeof input.assist !== 'boolean')
      throw new ProfileError('invalid window assist', 2)
    normalized.assist = input.assist
  }
  if (Object.hasOwn(input, 'assist_width') && input.assist_width !== undefined) {
    const width = input.assist_width
    if (typeof width !== 'number' || Number.isSafeInteger(width) == 0 ||
        width < 0 || width > WINDOW_ASSIST_MAX_WIDTH)
      throw new ProfileError('invalid window assist width', 2)
    normalized.assist_width = width
  }

  if (Object.hasOwn(input, 'bounds') && input.bounds !== undefined) {
    const bounds = input.bounds

    if (bounds === null || typeof bounds != 'object' || Array.isArray(bounds))
      throw new ProfileError('invalid window bounds', 2)
    for (const key of Object.keys(bounds)) {
      if (BOUNDS_FIELDS.has(key) == 0)
        throw new ProfileError('unknown window bounds field', 2)
    }
    for (const key of [ 'x', 'y', 'width', 'height' ]) {
      if (Object.hasOwn(bounds, key) == 0)
        throw new ProfileError('missing window bounds ' + key, 2)
    }
    normalized.bounds = {
      x: validateInteger(bounds.x, 'bounds x'),
      y: validateInteger(bounds.y, 'bounds y'),
      width: validatePositiveInteger(bounds.width, 'bounds width'),
      height: validatePositiveInteger(bounds.height, 'bounds height')
    }
  }
  return normalized
}

function trichNativeRoot
(options = {}) {
  const env = options.env || Process.env
  const home = options.home || env.HOME || Os.homedir()
  let xdg = options.xdgConfigHome

  if (xdg === undefined)
    xdg = env.XDG_CONFIG_HOME
  let base

  if (typeof xdg == 'string' && xdg.length > 0)
    base = xdg
  else
    base = Path.join(home, '.config')
  return Path.join(base, 'trich')
}

export function profileRoot
(options = {}) {
  return Path.join(trichNativeRoot(options), 'profile')
}

export function profilePath
(name, options = {}) {
  validateProfileName(name)
  return Path.join(profileRoot(options), name)
}

export function globalPath
(options = {}) {
  return Path.join(trichNativeRoot(options), GLOBAL_STORE_FILENAME)
}

export function globalLegacyPath
(options = {}) {
  return Path.join(trichNativeRoot(options), LEGACY_GLOBAL_FILENAME)
}

export function resolveProfileDir
(options = {}) {
  const name = validateProfileName(options.name === undefined ? PROFILE_DEFAULT : options.name)
  const env = options.env || Process.env
  let dir = options.dir

  if (dir === undefined && typeof env.TRICH_NATIVE_PROFILE_DIR == 'string' && env.TRICH_NATIVE_PROFILE_DIR.length > 0)
    dir = env.TRICH_NATIVE_PROFILE_DIR
  if (dir === undefined)
    return profilePath(name, { env, home: options.home, xdgConfigHome: options.xdgConfigHome })
  if (typeof dir != 'string' || dir.length == 0 || dir.includes('\0'))
    throw new ProfileError('invalid profile directory', 2)
  return Path.resolve(dir)
}

function compareStrings
(a, b) {
  if (a < b)
    return -1
  if (a > b)
    return 1
  return 0
}

function modeText
(stat) {
  return (stat.mode & 0o777).toString(8).padStart(3, '0')
}

function lstatOrNull
(path, label) {
  try {
    return Fs.lstatSync(path)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return null
    throw new ProfileError('cannot inspect ' + label, 1)
  }
}

function validateStoreOwnership
(stat, label, expectDir, scope) {
  if (stat.isSymbolicLink())
    throw new ProfileError(label + ' must not be a symlink', 1)
  if (expectDir) {
    if (stat.isDirectory() == 0)
      throw new ProfileError(label + ' must be a directory', 1)
  }
  else if (stat.isFile() == 0) {
    throw new ProfileError(label + ' must be a regular file', 1)
  }
  if (typeof Process.getuid == 'function' && stat.uid != Process.getuid())
    throw new ProfileError(label + ' is not owned by the current user', 1)
  if (scope == 'global') {
    if ((stat.mode & 0o022) != 0) {
      if (expectDir)
        throw new ProfileError(label + ' permissions are unsafe (expected 0700)', 1)
      throw new ProfileError(label + ' permissions are unsafe (expected 0600)', 1)
    }
    if ((stat.mode & 0o077) != 0) {
      if (expectDir)
        throw new ProfileError(label + ' permissions are unsafe (expected 0700)', 1)
      throw new ProfileError(label + ' permissions are unsafe (expected 0600)', 1)
    }
  }
  else if ((stat.mode & 0o022) != 0) {
    throw new ProfileError(label + ' is group/other writable (refusing unsafe permissions)', 1)
  }
}

function storeLabels
(scope) {
  if (scope == 'global') {
    return {
      file: 'global option store',
      dir: 'global option store directory',
      corrupt: 'global option store is corrupt or invalid',
      missing: 'global option store not found',
      migration: 'legacy global option database requires migration; run trich-profile migrate --global first',
    }
  }
  return {
    file: 'profile store',
    dir: 'profile directory',
    corrupt: 'profile store is corrupt or invalid',
    missing: 'profile store not found',
    migration: 'legacy profile database requires migration; run trich-profile migrate first',
  }
}

function isPlainObject
(value) {
  return value !== null && typeof value == 'object' && Array.isArray(value) == 0
}

function validateKeyString
(key, errCode = 1) {
  if (typeof key != 'string' || key.length == 0 || key.length > STORE_MAX_KEY || key.includes('\0'))
    throw new ProfileError('invalid store key', errCode)
  return key
}

export function validateStoreKey
(key) {
  return validateKeyString(key, 2)
}

export function validateStoreValue
(key, value) {
  validateKeyString(key, 2)
  serializeJson(value)
  const state = { nodes: 0 }

  validateJsonBounds(value, state, 0, 2)
  return value
}

function boundsError
(code) {
  return new ProfileError(code == 2 ? 'value exceeds store bounds' : 'store contains oversized or invalid data', code)
}

function validateJsonBounds
(value, state, depth, errCode) {
  if (depth > STORE_MAX_DEPTH)
    throw boundsError(errCode)
  state.nodes += 1
  if (state.nodes > STORE_MAX_NODES)
    throw boundsError(errCode)
  if (value === null || value === undefined)
    return
  const type = typeof value

  if (type == 'string') {
    if (value.length > STORE_MAX_STRING)
      throw boundsError(errCode)
    return
  }
  if (type == 'boolean' || type == 'number')
    return
  if (type != 'object')
    throw boundsError(errCode)
  if (Array.isArray(value)) {
    if (value.length > STORE_MAX_NODES)
      throw boundsError(errCode)
    for (const item of value)
      validateJsonBounds(item, state, depth + 1, errCode)
    return
  }
  const keys = Object.keys(value)

  if (keys.length > STORE_MAX_MAP_KEYS)
    throw boundsError(errCode)
  for (const key of keys) {
    if (typeof key != 'string' || key.length == 0 || key.length > STORE_MAX_KEY || key.includes('\0'))
      throw boundsError(errCode)
    validateJsonBounds(value[key], state, depth + 1, errCode)
  }
}

function validateMetaMap
(meta, scope, profile, labels) {
  if (isPlainObject(meta) == 0)
    throw new ProfileError(labels.corrupt, 1)
  const out = {}

  for (const key of Object.keys(meta)) {
    const value = meta[key]

    if (typeof key != 'string' || key.length == 0 || key.length > STORE_MAX_KEY
        || key.includes('\0'))
      throw new ProfileError(labels.corrupt, 1)
    if (typeof value != 'string' || value.length > STORE_MAX_STRING)
      throw new ProfileError(labels.corrupt, 1)
    out[key] = value
  }
  if (out.schema_version !== String(SCHEMA_VERSION))
    throw new ProfileError(labels.corrupt, 1)
  if (scope == 'global') {
    if (out.scope !== 'global')
      throw new ProfileError(labels.corrupt, 1)
  }
  else if (out.profile_name !== profile)
    throw new ProfileError(labels.corrupt, 1)
  return out
}

function validateValueMap
(raw, labels) {
  if (isPlainObject(raw) == 0)
    throw new ProfileError(labels.corrupt, 1)
  const out = {}
  const state = { nodes: 0 }
  const keys = Object.keys(raw)

  if (keys.length > STORE_MAX_MAP_KEYS)
    throw new ProfileError(labels.corrupt, 1)
  for (const key of keys) {
    if (typeof key != 'string' || key.length == 0 || key.length > STORE_MAX_KEY
        || key.includes('\0'))
      throw new ProfileError(labels.corrupt, 1)
    validateJsonBounds(raw[key], state, 0, 1)
    out[key] = raw[key]
  }
  return out
}

export function validateStoreDocument
(doc, options = {}) {
  const scope = options.scope == 'global' ? 'global' : 'profile'
  const profile = options.profile
  const labels = storeLabels(scope)

  if (isPlainObject(doc) == 0)
    throw new ProfileError(labels.corrupt, 1)
  const allowed = scope == 'global'
    ? new Set([ 'schema', 'scope', 'meta', 'opt', 'legacy' ])
    : new Set([ 'schema', 'scope', 'profile', 'meta', 'opt', 'state', 'window', 'legacy' ])

  for (const key of Object.keys(doc))
    if (allowed.has(key) == 0)
      throw new ProfileError(labels.corrupt, 1)
  if (doc.schema !== STORE_SCHEMA || doc.scope !== scope)
    throw new ProfileError(labels.corrupt, 1)
  const out = {
    schema: STORE_SCHEMA,
    scope,
    meta: validateMetaMap(doc.meta, scope, profile, labels),
    opt: validateValueMap(doc.opt, labels),
  }

  if (scope == 'profile') {
    if (profile === undefined || typeof doc.profile != 'string' || doc.profile !== profile)
      throw new ProfileError(labels.corrupt, 1)
    out.profile = profile
    out.state = doc.state === undefined ? {} : validateValueMap(doc.state, labels)
    let window = null

    if (doc.window !== undefined && doc.window !== null) {
      try {
        window = validateWindowState(doc.window)
      }
      catch {
        throw new ProfileError(labels.corrupt, 1)
      }
    }
    out.window = window
  }
  if (doc.legacy !== undefined) {
    if (isPlainObject(doc.legacy) == 0)
      throw new ProfileError(labels.corrupt, 1)
    const state = { nodes: 0 }
    validateJsonBounds(doc.legacy, state, 0, 1)
    out.legacy = doc.legacy
  }
  return out
}

export function serializeStoreDocument
(doc, options = {}) {
  const normalized = validateStoreDocument(doc, options)
  const ordered = {
    schema: normalized.schema,
    scope: normalized.scope,
  }

  if (normalized.scope == 'profile')
    ordered.profile = normalized.profile
  ordered.meta = normalized.meta
  ordered.opt = normalized.opt
  if (normalized.scope == 'profile') {
    ordered.state = normalized.state
    ordered.window = normalized.window
  }
  if (normalized.legacy !== undefined)
    ordered.legacy = normalized.legacy
  const text = stableStringify(ordered)

  if (Buffer.byteLength(text) > STORE_MAX_BYTES)
    throw new ProfileError(storeLabels(normalized.scope).file + ' is too large', 1)
  return text
}

export function initialStoreDocument
(scope, profile) {
  if (scope == 'global') {
    return {
      schema: STORE_SCHEMA,
      scope: 'global',
      meta: { schema_version: String(SCHEMA_VERSION), scope: 'global' },
      opt: {},
    }
  }
  return {
    schema: STORE_SCHEMA,
    scope: 'profile',
    profile,
    meta: { schema_version: String(SCHEMA_VERSION), profile_name: profile },
    opt: {},
    state: {},
    window: null,
  }
}

function readAllLimit
(fd, limit) {
  const chunks = []
  let total = 0
  const buffer = Buffer.allocUnsafe(64 * 1024)

  for (;;) {
    const want = Math.min(buffer.length, limit - total + 1)

    if (want <= 0)
      throw new ProfileError('store is too large', 1)
    const count = Fs.readSync(fd, buffer, 0, want, null)

    if (count == 0)
      break
    total += count
    if (total > limit)
      throw new ProfileError('store is too large', 1)
    chunks.push(Buffer.from(buffer.subarray(0, count)))
  }
  return Buffer.concat(chunks, total)
}

export function readStoreDocument
(path, scope, profile) {
  const labels = storeLabels(scope)
  const label = labels.file
  const st = lstatOrNull(path, label)

  if (st == null)
    return null
  validateStoreOwnership(st, label, false, scope)
  if (st.size > STORE_MAX_BYTES)
    throw new ProfileError(label + ' is too large', 1)
  let fd

  try {
    fd = Fs.openSync(path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
  }
  catch (err) {
    if (err && (err.code == 'ELOOP' || err.code == 'ENOTDIR'))
      throw new ProfileError(label + ' must be a regular non-symlink file', 1)
    if (err && err.code == 'ENOENT')
      return null
    throw new ProfileError('cannot open ' + label, 1)
  }
  let data

  try {
    const fst = Fs.fstatSync(fd)

    validateStoreOwnership(fst, label, false, scope)
    if (fst.isFile() == 0)
      throw new ProfileError(label + ' must be a regular file', 1)
    if (fst.dev != st.dev || fst.ino != st.ino)
      throw new ProfileError(label + ' changed while opening', 1)
    if (fst.size > STORE_MAX_BYTES)
      throw new ProfileError(label + ' is too large', 1)
    data = readAllLimit(fd, STORE_MAX_BYTES)
  }
  catch (err) {
    if (err instanceof ProfileError)
      throw err
    throw new ProfileError('cannot read ' + label, 1)
  }
  finally {
    try {
      Fs.closeSync(fd)
    }
    catch {
    }
  }
  let doc

  try {
    doc = JSON.parse(data.toString('utf8'))
  }
  catch {
    throw new ProfileError(labels.corrupt, 1)
  }
  return validateStoreDocument(doc, { scope, profile })
}

function sleepMs
(ms) {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms)
}

function processAlive
(pid) {
  if (!Number.isSafeInteger(pid) || pid <= 0)
    return false
  if (pid == Process.pid)
    return true
  try {
    Process.kill(pid, 0)
    return true
  }
  catch (err) {
    if (err && err.code == 'ESRCH')
      return false
    return true
  }
}

function tryBreakStaleLock
(lockPath) {
  let st

  try {
    st = Fs.lstatSync(lockPath)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return true
    throw new ProfileError('cannot inspect store lock', 1)
  }
  if (st.isSymbolicLink())
    throw new ProfileError('store lock must not be a symlink', 1)
  if (st.isFile() == 0)
    throw new ProfileError('store lock is unsafe', 1)
  if (typeof Process.getuid == 'function' && st.uid != Process.getuid())
    throw new ProfileError('store lock is not owned by the current user', 1)
  if ((st.mode & 0o022) != 0)
    throw new ProfileError('store lock is group/other writable (refusing unsafe permissions)', 1)
  let fd

  try {
    fd = Fs.openSync(lockPath, O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return true
    throw new ProfileError('cannot open store lock', 1)
  }
  let text = ''

  try {
    const fst = Fs.fstatSync(fd)

    if (fst.dev != st.dev || fst.ino != st.ino || fst.isFile() == 0)
      return false
    text = readAllLimit(fd, 64).toString('utf8')
  }
  catch {
    return false
  }
  finally {
    try {
      Fs.closeSync(fd)
    }
    catch {
    }
  }
  let pid = 0
  const match = /^([0-9]+)\r?\n?$/.exec(text)

  if (match != null)
    pid = Number(match[1])
  if (pid > 0 && processAlive(pid))
    return false
  if (pid <= 0) {
    const age = Date.now() - Math.floor(st.mtimeMs)

    if (age < 5000)
      return false
  }
  let cur

  try {
    cur = Fs.lstatSync(lockPath)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return true
    return false
  }
  if (cur.dev != st.dev || cur.ino != st.ino)
    return false
  try {
    Fs.unlinkSync(lockPath)
  }
  catch {
    return false
  }
  return true
}

export function withStoreLock
(path, fn) {
  const lockPath = path + STORE_LOCK_SUFFIX
  const deadline = Date.now() + STORE_LOCK_TIMEOUT_MS
  let fd = null

  for (;;) {
    try {
      fd = Fs.openSync(lockPath, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
      break
    }
    catch (err) {
      if (err && err.code == 'EEXIST') {
        if (tryBreakStaleLock(lockPath))
          continue
        if (Date.now() >= deadline)
          throw new ProfileError('store is locked by another writer', 1)
        sleepMs(5)
        continue
      }
      if (err && err.code == 'ELOOP')
        throw new ProfileError('store lock must not be a symlink', 1)
      throw new ProfileError('cannot create store lock', 1)
    }
  }
  let lockStat

  try {
    lockStat = Fs.fstatSync(fd)
    validateStoreOwnership(lockStat, 'store lock', false, 'profile')
    Fs.fchmodSync(fd, 0o600)
    const line = Buffer.from(String(Process.pid) + '\n')

    let offset = 0

    while (offset < line.length) {
      const written = Fs.writeSync(fd, line, offset, line.length - offset)

      if (written <= 0)
        throw new ProfileError('cannot write store lock', 1)
      offset += written
    }
    Fs.fsyncSync(fd)
    Fs.closeSync(fd)
    fd = null
    lockStat = Fs.lstatSync(lockPath)
  }
  catch (err) {
    if (fd !== null) {
      try {
        Fs.closeSync(fd)
      }
      catch {
      }
    }
    try {
      Fs.unlinkSync(lockPath)
    }
    catch {
    }
    if (err instanceof ProfileError)
      throw err
    throw new ProfileError('cannot write store lock', 1)
  }
  try {
    return fn()
  }
  finally {
    try {
      const cur = Fs.lstatSync(lockPath)

      if (cur.isFile() && cur.dev == lockStat.dev && cur.ino == lockStat.ino)
        Fs.unlinkSync(lockPath)
    }
    catch {
    }
  }
}

function fsyncDir
(dir) {
  let fd = null

  try {
    fd = Fs.openSync(dir, O_RDONLY | (Fs.constants.O_DIRECTORY || 0) | O_CLOEXEC)
    Fs.fsyncSync(fd)
  }
  catch {
  }
  finally {
    if (fd !== null) {
      try {
        Fs.closeSync(fd)
      }
      catch {
      }
    }
  }
}

export function atomicWriteStoreDocument
(path, doc, scope, profile) {
  const labels = storeLabels(scope)
  const label = labels.file
  const text = serializeStoreDocument(doc, { scope, profile })
  const buf = Buffer.from(text, 'utf8')
  const dir = Path.dirname(path)
  const base = Path.basename(path)
  const existing = lstatOrNull(path, label)

  if (existing != null)
    validateStoreOwnership(existing, label, false, scope)
  let temp = null
  let fd = null

  try {
    for (let attempt = 0; attempt < 16; attempt++) {
      temp = Path.join(dir, '.' + base + '.tmp-' + Process.pid + '-'
                        + Crypto.randomBytes(6).toString('hex'))
      try {
        fd = Fs.openSync(temp, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        break
      }
      catch (err) {
        if (err && err.code == 'EEXIST')
          continue
        throw new ProfileError('cannot create temporary ' + label, 1)
      }
    }
    if (fd === null)
      throw new ProfileError('cannot create temporary ' + label, 1)
    let fst = Fs.fstatSync(fd)

    validateStoreOwnership(fst, label, false, scope)
    Fs.fchmodSync(fd, 0o600)
    let offset = 0

    while (offset < buf.length) {
      const written = Fs.writeSync(fd, buf, offset, buf.length - offset)

      if (written <= 0)
        throw new ProfileError('cannot write ' + label, 1)
      offset += written
    }
    Fs.fsyncSync(fd)
    fst = Fs.fstatSync(fd)
    validateStoreOwnership(fst, label, false, scope)
    Fs.closeSync(fd)
    fd = null
    Fs.renameSync(temp, path)
    temp = null
    fsyncDir(dir)
  }
  catch (err) {
    if (fd !== null) {
      try {
        Fs.closeSync(fd)
      }
      catch {
      }
    }
    if (temp !== null) {
      try {
        Fs.unlinkSync(temp)
      }
      catch {
      }
    }
    if (err instanceof ProfileError)
      throw err
    throw new ProfileError('cannot write ' + label, 1)
  }
}

export function ensureStoreDir
(dir, scope) {
  const labels = storeLabels(scope)
  const label = labels.dir
  let exists = true

  try {
    Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      exists = false
    else
      throw new ProfileError('cannot inspect ' + label, 1)
  }
  if (exists == 0) {
    try {
      Fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
      Fs.chmodSync(dir, 0o700)
    }
    catch {
      throw new ProfileError('cannot create ' + label, 1)
    }
  }
  let stat

  try {
    stat = Fs.lstatSync(dir)
  }
  catch {
    throw new ProfileError('cannot inspect ' + label, 1)
  }
  if (scope == 'global') {
    if (stat.isSymbolicLink())
      throw new ProfileError(label + ' must not be a symlink', 1)
    if (stat.isDirectory() == 0)
      throw new ProfileError(label + ' must be a directory', 1)
    if (typeof Process.getuid == 'function' && stat.uid != Process.getuid())
      throw new ProfileError(label + ' is not owned by the current user', 1)
    if ((stat.mode & 0o022) != 0)
      throw new ProfileError(label + ' permissions are unsafe (expected 0700)', 1)
    if ((stat.mode & 0o077) != 0) {
      try {
        Fs.chmodSync(dir, 0o700)
        stat = Fs.lstatSync(dir)
      }
      catch {
        throw new ProfileError('cannot tighten ' + label + ' permissions', 1)
      }
    }
    validateStoreOwnership(stat, label, true, scope)
  }
  else {
    validateStoreOwnership(stat, label, true, scope)
  }
  return stat
}

function legacyExists
(path) {
  const st = lstatOrNull(path, 'legacy store')

  return st != null
}

export function ensureStore
(path, scope, profile) {
  const labels = storeLabels(scope)
  const dir = scope == 'profile' ? Path.dirname(path) : Path.dirname(path)

  ensureStoreDir(dir, scope)
  const legacyPath = scope == 'profile'
    ? Path.join(Path.dirname(path), LEGACY_PROFILE_FILENAME)
    : Path.join(Path.dirname(path), LEGACY_GLOBAL_FILENAME)

  withStoreLock(path, () => {
    const current = readStoreDocument(path, scope, profile)

    if (current != null)
      return
    if (legacyExists(legacyPath))
      throw new ProfileError(labels.migration, 1)
    atomicWriteStoreDocument(path, initialStoreDocument(scope, profile), scope, profile)
  })
  return path
}

export function mutateStoreDocument
(path, scope, profile, mutator) {
  const labels = storeLabels(scope)
  const legacyPath = scope == 'profile'
    ? Path.join(Path.dirname(path), LEGACY_PROFILE_FILENAME)
    : Path.join(Path.dirname(path), LEGACY_GLOBAL_FILENAME)

  return withStoreLock(path, () => {
    let doc = readStoreDocument(path, scope, profile)

    if (doc == null) {
      if (legacyExists(legacyPath))
        throw new ProfileError(labels.migration, 1)
      doc = validateStoreDocument(initialStoreDocument(scope, profile), { scope, profile })
    }
    const outcome = mutator(doc)

    if (outcome == null || outcome.changed == false)
      return outcome == null ? undefined : outcome.result
    atomicWriteStoreDocument(path, outcome.doc, scope, profile)
    return outcome.result
  })
}

export function inspectLegacyFile
(path) {
  const st = lstatOrNull(path, 'legacy store')

  if (st == null)
    return { exists: false, safe: false, mode: null, stat: null }
  let safe = true

  try {
    validateStoreOwnership(st, 'legacy store', false, 'profile')
  }
  catch {
    safe = false
  }
  return { exists: true, safe, mode: modeText(st), stat: st }
}

export function fsyncStoreDir
(dir) {
  fsyncDir(dir)
}

export function storeFileMode
(path) {
  try {
    const st = Fs.lstatSync(path)

    return modeText(st)
  }
  catch {
    return null
  }
}

export function compareStoreStrings
(a, b) {
  return compareStrings(a, b)
}
