#!/usr/bin/env node

// Native profile/global store CLI. One versioned JSON document per profile and
// per user (profile.json/global.json), readable/writable by Node and by the
// stdlib-only Go launcher store (logic-go/profile_store.go). Legacy SQLite
// profile.db/global.db files are migrated explicitly with `migrate` (see
// trich-profile-migrate.mjs); normal open refuses to shadow an un-migrated
// legacy database.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'
import { validateOptionValue } from './trich-option-schema.mjs'
import {
  GLOBAL_STORE_FILENAME,
  LEGACY_BACKUP_SUFFIX,
  LEGACY_GLOBAL_FILENAME,
  LEGACY_PROFILE_FILENAME,
  PROFILE_DEFAULT,
  PROFILE_STORE_FILENAME,
  ProfileError,
  SCHEMA_VERSION,
  STORE_MAX_BYTES,
  STORE_SCHEMA,
  STORE_META_VERSION,
  atomicWriteStoreDocument,
  ensureStore,
  ensureStoreDir,
  globalLegacyPath,
  globalPath,
  initialStoreDocument,
  inspectLegacyFile,
  mutateStoreDocument,
  parseJson,
  profilePath,
  profileRoot,
  readStoreDocument,
  resolveProfileDir,
  serializeJson,
  serializeStoreDocument,
  stableStringify,
  validateProfileName,
  validateStoreDocument,
  validateStoreKey,
  validateStoreValue,
  validateWindowState,
  withStoreLock,
} from './trich-profile-store.mjs'

export {
  GLOBAL_STORE_FILENAME,
  LEGACY_BACKUP_SUFFIX,
  LEGACY_GLOBAL_FILENAME,
  LEGACY_PROFILE_FILENAME,
  PROFILE_DEFAULT,
  PROFILE_STORE_FILENAME,
  ProfileError,
  SCHEMA_VERSION,
  STORE_MAX_BYTES,
  STORE_SCHEMA,
  STORE_META_VERSION,
  atomicWriteStoreDocument,
  ensureStore,
  ensureStoreDir,
  globalLegacyPath,
  globalPath,
  inspectLegacyFile,
  mutateStoreDocument,
  parseJson,
  profilePath,
  profileRoot,
  readStoreDocument,
  resolveProfileDir,
  serializeJson,
  serializeStoreDocument,
  stableStringify,
  validateProfileName,
  validateStoreDocument,
  validateStoreKey,
  validateStoreValue,
  validateWindowState,
  withStoreLock,
}

export const GLOBAL_WARNING_CODE = 'global_store_invalid'

const O_NOFOLLOW = Fs.constants.O_NOFOLLOW || 0
const O_EXCL = Fs.constants.O_EXCL || 0
const O_CREAT = Fs.constants.O_CREAT || 0
const O_RDWR = Fs.constants.O_RDWR || 0
const INIT_FILENAME = 'init.mjs'
const DECLARATIVE_INIT_FILENAME = 'init.json'
const MANAGED_PROFILE_FILES = new Set([
  'profile.json',
  'profile.db',
  'profile.db.bak',
  'profile.db-wal',
  'profile.db-shm',
  'profile.db-journal',
  'init.mjs',
  'init.json',
  'opencode-mounts-extra.json'
])
const DB_SIDECAR_FILES = [ 'profile.db-wal', 'profile.db-shm', 'profile.db-journal' ]

function validateKey
(key) {
  return validateStoreKey(key)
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

function validateOwnership
(stat, label, expectDir) {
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
  if ((stat.mode & 0o022) != 0)
    throw new ProfileError(label + ' is group/other writable (refusing unsafe permissions)', 1)
}

function inspectEntryKind
(path, kind, label) {
  const stat = lstatOrNull(path, label)

  if (stat == null)
    return { exists: false, present: false, safe: false, mode: null }
  const mode = modeText(stat)
  let typeOk = false

  if (kind == 'dir')
    typeOk = stat.isSymbolicLink() == 0 && stat.isDirectory()
  else
    typeOk = stat.isSymbolicLink() == 0 && stat.isFile()
  if (typeOk == false)
    return { exists: true, present: false, safe: false, mode }
  let sameOwner = true

  if (typeof Process.getuid == 'function')
    sameOwner = stat.uid == Process.getuid()
  return {
    exists: true,
    present: true,
    safe: sameOwner && ((stat.mode & 0o022) == 0),
    mode
  }
}

function describeProfile
(root, name) {
  const dirPath = Path.join(root, name)
  const dir = inspectEntryKind(dirPath, 'dir', 'profile directory')
  let db = { exists: false, present: false, safe: false, mode: null }
  let init = { exists: false, present: false, safe: false, mode: null }

  if (dir.present) {
    db = inspectEntryKind(Path.join(dirPath, PROFILE_STORE_FILENAME), 'file', 'profile store')
    const legacyInit = inspectEntryKind(Path.join(dirPath, INIT_FILENAME), 'file', 'profile init file')
    const declarativeInit = inspectEntryKind(Path.join(dirPath, DECLARATIVE_INIT_FILENAME),
                                             'file', 'profile init file')

    init = declarativeInit.exists ? declarativeInit : legacyInit
    if (declarativeInit.exists && legacyInit.exists && legacyInit.safe == false)
      init = { ...init, safe: false }
  }
  const safe = dir.present && dir.safe &&
    (db.exists == false || db.safe) &&
    (init.exists == false || init.safe)

  return {
    name,
    dir: dir.present,
    db: db.present,
    init: init.present,
    dir_safe: dir.safe,
    db_safe: db.safe,
    init_safe: init.safe,
    dir_mode: dir.mode,
    db_mode: db.mode,
    init_mode: init.mode,
    safe
  }
}

function inspectProfileRoot
(requireExists) {
  const root = profileRoot()
  const resolved = Path.resolve(root)

  if (Path.parse(resolved).root == resolved)
    throw new ProfileError('refusing unsafe profile root', 1)
  const stat = lstatOrNull(root, 'profile root')

  if (stat == null) {
    if (requireExists)
      throw new ProfileError('profile root not found', 1)
    return { root, stat: null }
  }
  validateOwnership(stat, 'profile root', true)
  return { root, stat }
}

function inspectProfileTarget
(root, name) {
  validateProfileName(name)
  const target = Path.join(root, name)

  if (Path.dirname(target) != root ||
      Path.resolve(target) == Path.resolve(root) ||
      Path.dirname(Path.resolve(target)) != Path.resolve(root))
    throw new ProfileError('invalid profile path', 1)
  const stat = lstatOrNull(target, 'profile directory')

  if (stat == null)
    throw new ProfileError('profile not found', 1)
  validateOwnership(stat, 'profile directory', true)
  return { target, stat }
}

function listProfileEntries
(root) {
  const info = inspectProfileRoot(false)

  if (info.stat == null)
    return []
  let names
  try {
    names = Fs.readdirSync(info.root)
  }
  catch {
    throw new ProfileError('cannot read profile root', 1)
  }
  const profiles = []

  for (const name of names.sort(compareStrings)) {
    if (/^[A-Z][a-z]+$/.test(name) == false)
      continue
    const stat = lstatOrNull(Path.join(info.root, name), 'profile directory')

    if (stat == null)
      continue
    profiles.push(describeProfile(info.root, name))
  }
  return profiles
}

function confirmRequired
(opts) {
  if (opts.yes == false)
    throw new ProfileError('refusing to delete profile without --yes', 2)
}

function preflightDeleteFiles
(dir) {
  let names
  try {
    names = Fs.readdirSync(dir)
  }
  catch {
    throw new ProfileError('cannot read profile directory', 1)
  }
  names.sort(compareStrings)
  const files = []

  for (const name of names) {
    if (MANAGED_PROFILE_FILES.has(name) == false)
      throw new ProfileError('refusing to delete profile with unexpected entry', 1)
    const path = Path.join(dir, name)
    const stat = lstatOrNull(path, 'profile file')

    if (stat == null)
      continue
    if (stat.isSymbolicLink())
      throw new ProfileError('refusing to delete profile containing symlink', 1)
    validateOwnership(stat, 'profile file', false)
    files.push({ path, dev: stat.dev, ino: stat.ino })
  }
  return files
}

function deleteProfile
(name, opts) {
  validateProfileName(name)
  confirmRequired(opts)
  const info = inspectProfileRoot(true)
  const target = inspectProfileTarget(info.root, name)
  const files = preflightDeleteFiles(target.target)

  for (const file of files) {
    const stat = lstatOrNull(file.path, 'profile file')

    if (stat == null)
      throw new ProfileError('profile file changed during delete', 1)
    if (stat.isSymbolicLink() || stat.isFile() == false)
      throw new ProfileError('refusing to delete unsafe profile file', 1)
    validateOwnership(stat, 'profile file', false)
    if (stat.dev != file.dev || stat.ino != file.ino)
      throw new ProfileError('profile file changed during delete', 1)
    try {
      Fs.unlinkSync(file.path)
    }
    catch {
      throw new ProfileError('cannot delete profile file', 1)
    }
  }
  const dirStat = lstatOrNull(target.target, 'profile directory')

  if (dirStat == null)
    throw new ProfileError('profile directory changed during delete', 1)
  if (dirStat.isSymbolicLink() || dirStat.isDirectory() == false ||
      dirStat.dev != target.stat.dev || dirStat.ino != target.stat.ino)
    throw new ProfileError('refusing to delete unsafe profile directory', 1)
  validateOwnership(dirStat, 'profile directory', true)
  try {
    Fs.rmdirSync(target.target)
  }
  catch {
    throw new ProfileError('cannot delete profile directory', 1)
  }
}

function copyRegularFileSecure
(srcPath, destPath, label) {
  let srcFd
  let destFd

  try {
    try {
      srcFd = Fs.openSync(srcPath, Fs.constants.O_RDONLY | O_NOFOLLOW)
    }
    catch {
      throw new ProfileError('cannot open ' + label + ' securely', 1)
    }
    const srcStat = Fs.fstatSync(srcFd)

    validateOwnership(srcStat, label, false)
    try {
      destFd = Fs.openSync(destPath, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
    }
    catch {
      throw new ProfileError('cannot create copied ' + label + ' securely', 1)
    }
    Fs.fchmodSync(destFd, 0o600)
    const buffer = Buffer.allocUnsafe(64 * 1024)

    for (;;) {
      const count = Fs.readSync(srcFd, buffer, 0, buffer.length, null)

      if (count == 0)
        break
      let offset = 0

      while (offset < count) {
        const written = Fs.writeSync(destFd, buffer, offset, count - offset)

        if (written <= 0)
          throw new ProfileError('cannot write copied ' + label, 1)
        offset += written
      }
    }
    Fs.fsyncSync(destFd)
    validateOwnership(Fs.fstatSync(destFd), label, false)
  }
  catch (err) {
    if (err instanceof ProfileError)
      throw err
    throw new ProfileError('cannot copy ' + label, 1)
  }
  finally {
    if (destFd !== undefined) {
      try {
        Fs.closeSync(destFd)
      }
      catch {
        // Ignore close failures during failed-copy cleanup.
      }
    }
    if (srcFd !== undefined) {
      try {
        Fs.closeSync(srcFd)
      }
      catch {
        // Ignore close failures during failed-copy cleanup.
      }
    }
  }
}

function tightenFileMode
(path, label) {
  let fd

  try {
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW)
    const stat = Fs.fstatSync(fd)

    validateOwnership(stat, label, false)
    Fs.fchmodSync(fd, 0o600)
  }
  catch (err) {
    if (err instanceof ProfileError)
      throw err
    throw new ProfileError('cannot secure copied ' + label, 1)
  }
  finally {
    if (fd !== undefined) {
      try {
        Fs.closeSync(fd)
      }
      catch {
        // Ignore close failures.
      }
    }
  }
}

function writeCopiedProfileStore
(doc, destPath, destName) {
  const copied = JSON.parse(JSON.stringify(doc))

  copied.profile = destName
  copied.meta = { ...(copied.meta || {}), profile_name: destName }
  const text = serializeStoreDocument(copied, { scope: 'profile', profile: destName })
  const buf = Buffer.from(text, 'utf8')
  let fd

  try {
    try {
      fd = Fs.openSync(destPath, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
    }
    catch {
      throw new ProfileError('cannot create copied profile store securely', 1)
    }
    Fs.fchmodSync(fd, 0o600)
    let offset = 0

    while (offset < buf.length) {
      const written = Fs.writeSync(fd, buf, offset, buf.length - offset)

      if (written <= 0)
        throw new ProfileError('cannot write copied profile store', 1)
      offset += written
    }
    Fs.fsyncSync(fd)
    validateOwnership(Fs.fstatSync(fd), 'profile store', false)
  }
  catch (err) {
    if (err instanceof ProfileError)
      throw err
    throw new ProfileError('cannot copy profile store', 1)
  }
  finally {
    if (fd !== undefined) {
      try {
        Fs.closeSync(fd)
      }
      catch {
      }
    }
  }
}

function cleanupPartialCopy
(destDir, created) {
  for (const name of created.slice().reverse()) {
    const path = Path.join(destDir, name)
    let stat

    try {
      stat = Fs.lstatSync(path)
    }
    catch {
      continue
    }
    if (stat.isSymbolicLink() || stat.isFile() == false)
      continue
    try {
      validateOwnership(stat, 'profile file', false)
      Fs.unlinkSync(path)
    }
    catch {
      // Best effort cleanup of files this command just created.
    }
  }
  const dirStat = lstatOrNull(destDir, 'profile directory')

  if (dirStat == null || dirStat.isSymbolicLink() || dirStat.isDirectory() == false)
    return
  try {
    validateOwnership(dirStat, 'profile directory', true)
    Fs.rmdirSync(destDir)
  }
  catch {
    // Best effort cleanup of the directory this command just created.
  }
}

function copyProfile
(source, dest, opts) {
  validateProfileName(source)
  validateProfileName(dest)
  if (source == dest)
    throw new ProfileError('source and destination profiles must differ', 2)
  const info = inspectProfileRoot(true)
  const src = inspectProfileTarget(info.root, source)
  const destDir = Path.join(info.root, dest)

  if (Path.dirname(destDir) != info.root ||
      Path.resolve(destDir) == Path.resolve(info.root))
    throw new ProfileError('invalid profile path', 1)
  if (lstatOrNull(destDir, 'profile directory') != null)
    throw new ProfileError('destination profile already exists', 1)
  const srcStore = Path.join(src.target, PROFILE_STORE_FILENAME)
  const srcStoreStat = lstatOrNull(srcStore, 'profile store')

  if (srcStoreStat == null) {
    const legacy = lstatOrNull(Path.join(src.target, LEGACY_PROFILE_FILENAME), 'legacy profile database')
    if (legacy != null)
      throw new ProfileError('legacy profile database found; run trich-profile migrate first', 1)
    throw new ProfileError('source profile store not found', 1)
  }
  validateOwnership(srcStoreStat, 'profile store', false)
  if (lstatOrNull(Path.join(src.target, LEGACY_PROFILE_FILENAME), 'legacy profile database') != null)
    throw new ProfileError('source profile has an un-migrated legacy database; run trich-profile migrate first', 1)
  for (const sidecar of DB_SIDECAR_FILES) {
    if (lstatOrNull(Path.join(src.target, sidecar), 'profile database') != null)
      throw new ProfileError('source profile database has sidecar files; refusing to copy', 1)
  }
  const srcDoc = readStoreDocument(srcStore, 'profile', source)

  if (srcDoc == null)
    throw new ProfileError('source profile store not found', 1)
  const srcInitFiles = []

  for (const filename of [ INIT_FILENAME, DECLARATIVE_INIT_FILENAME ]) {
    const srcInit = Path.join(src.target, filename)
    const srcInitStat = lstatOrNull(srcInit, 'profile init file')

    if (srcInitStat != null) {
      validateOwnership(srcInitStat, 'profile init file', false)
      srcInitFiles.push({ filename, src: srcInit })
    }
  }
  const hasInit = srcInitFiles.length > 0
  try {
    Fs.mkdirSync(destDir, { mode: 0o700 })
    Fs.chmodSync(destDir, 0o700)
  }
  catch (err) {
    if (err && err.code == 'EEXIST')
      throw new ProfileError('destination profile already exists', 1)
    throw new ProfileError('cannot create destination profile directory', 1)
  }
  const created = []

  try {
    const destDirStat = lstatOrNull(destDir, 'profile directory')

    if (destDirStat == null)
      throw new ProfileError('cannot inspect destination profile directory', 1)
    validateOwnership(destDirStat, 'profile directory', true)
    const destStore = Path.join(destDir, PROFILE_STORE_FILENAME)

    created.push(PROFILE_STORE_FILENAME)
    writeCopiedProfileStore(srcDoc, destStore, dest)
    tightenFileMode(destStore, 'profile store')
    for (const initFile of srcInitFiles) {
      const destInit = Path.join(destDir, initFile.filename)

      created.push(initFile.filename)
      copyRegularFileSecure(initFile.src, destInit, 'profile init file')
      tightenFileMode(destInit, 'profile init file')
    }
    return {
      ok: true,
      from: source,
      to: dest,
      dir: destDir,
      db: true,
      init: hasInit
    }
  }
  catch (err) {
    cleanupPartialCopy(destDir, created)
    throw err
  }
}

function validateGlobalEntry
(stat, label, expectDir) {
  if (stat.isSymbolicLink())
    throw new ProfileError(label + ' must not be a symlink', 1)
  if (expectDir) {
    if (stat.isDirectory() == 0)
      throw new ProfileError(label + ' must be a directory', 1)
    if ((stat.mode & 0o077) != 0)
      throw new ProfileError(label + ' permissions are unsafe (expected 0700)', 1)
  }
  else {
    if (stat.isFile() == 0)
      throw new ProfileError(label + ' must be a regular file', 1)
    if ((stat.mode & 0o077) != 0)
      throw new ProfileError(label + ' permissions are unsafe (expected 0600)', 1)
  }
  if (typeof Process.getuid == 'function' && stat.uid != Process.getuid())
    throw new ProfileError(label + ' is not owned by the current user', 1)
}

function inspectGlobalPath
(options = {}) {
  const path = globalPath(options)
  const dir = Path.dirname(path)
  const legacyPath = globalLegacyPath(options)
  const base = { path, dir, legacyPath, present: false, safe: true, state: 'absent',
                 mode: null, stat: null, issue: null }
  let dirStat

  try {
    dirStat = Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT') {
      let fileStat

      try {
        fileStat = Fs.lstatSync(path)
      }
      catch (fileErr) {
        if (fileErr && fileErr.code == 'ENOENT')
          return base
        return { ...base, safe: false, state: 'unavailable',
                 issue: 'cannot inspect global option store' }
      }
      return { ...base, present: true, safe: false, state: 'unavailable',
               mode: modeText(fileStat), stat: fileStat,
               issue: 'cannot inspect global option store directory' }
    }
    return { ...base, safe: false, state: 'unavailable',
             issue: 'cannot inspect global option store directory' }
  }
  try {
    validateGlobalEntry(dirStat, 'global option store directory', true)
  }
  catch {
    let fileStat = null

    try {
      fileStat = Fs.lstatSync(path)
    }
    catch {
    }
    if (fileStat == null) {
      try {
        fileStat = Fs.lstatSync(legacyPath)
      }
      catch {
      }
    }
    return { ...base, present: fileStat != null, safe: false, state: 'unsafe',
             mode: fileStat == null ? null : modeText(fileStat),
             stat: fileStat,
             issue: 'global option store directory is unsafe' }
  }
  let fileStat

  try {
    fileStat = Fs.lstatSync(path)
  }
  catch (err) {
    if (err && err.code == 'ENOENT') {
      let legacyStat = null

      try {
        legacyStat = Fs.lstatSync(legacyPath)
      }
      catch {
      }
      if (legacyStat != null) {
        return { ...base, present: true, safe: false, state: 'legacy',
                 mode: modeText(legacyStat), stat: legacyStat,
                 issue: 'legacy global option database requires migration' }
      }
      return base
    }
    return { ...base, safe: false, state: 'unavailable',
             issue: 'cannot inspect global option store' }
  }
  const mode = modeText(fileStat)

  try {
    validateGlobalEntry(fileStat, 'global option store', false)
  }
  catch {
    return { ...base, present: true, safe: false, state: 'unsafe',
             mode, stat: fileStat, issue: 'global option store is unsafe' }
  }
  return { ...base, present: true, safe: true, state: 'ok', mode,
           stat: fileStat }
}

function readGlobalState
(options = {}, withValues = false) {
  const info = inspectGlobalPath(options)
  const absent = {
    path: info.path,
    ok: 1,
    state: 'absent',
    present: false,
    safe: true,
    mode: null,
    count: 0,
    options: {},
    issue: null,
    warning: null,
  }

  if (info.state == 'absent')
    return absent
  const bad = (state) => ({
    path: info.path,
    ok: 0,
    state,
    present: info.present,
    safe: state == 'unsafe' ? false : info.safe,
    mode: info.mode,
    count: 0,
    options: {},
    issue: info.issue || 'global option store is corrupt or invalid',
    warning: GLOBAL_WARNING_CODE,
  })

  if (info.state != 'ok')
    return bad(info.state)
  try {
    const doc = readStoreDocument(info.path, 'global', undefined)

    if (doc == null)
      return bad('corrupt')
    let after = null

    try {
      after = Fs.lstatSync(info.path)
      validateGlobalEntry(after, 'global option store', false)
    }
    catch {
      return bad('unsafe')
    }
    if (after.dev != info.stat.dev || after.ino != info.stat.ino)
      return bad('unsafe')
    return {
      path: info.path,
      ok: 1,
      state: 'ok',
      present: true,
      safe: true,
      mode: info.mode,
      count: Object.keys(doc.opt).length,
      options: withValues ? doc.opt : {},
      issue: null,
      warning: null,
    }
  }
  catch (err) {
    const text = err instanceof ProfileError ? err.message : ''
    if (text.includes('symlink') || text.includes('writable') || text.includes('unsafe')
        || text.includes('owned'))
      return bad('unsafe')
    return bad('corrupt')
  }
}

export function inspectGlobalStore
(options = {}) {
  const res = readGlobalState(options, false)

  return {
    path: res.path,
    present: res.present,
    safe: res.safe,
    state: res.state,
    mode: res.mode,
    count: res.count,
    warning: res.warning,
    issue: res.issue,
  }
}

export function readGlobalOptions
(options = {}) {
  return readGlobalState(options, true)
}

export function inspectProfileStore
(options = {}) {
  const name = validateProfileName(options.name === undefined ? PROFILE_DEFAULT : options.name)
  const dir = resolveProfileDir({ ...options, name })
  const path = Path.join(dir, PROFILE_STORE_FILENAME)
  const legacyPath = Path.join(dir, LEGACY_PROFILE_FILENAME)
  const base = {
    profile: name,
    dir,
    path,
    present: false,
    safe: true,
    state: 'absent',
    mode: null,
    issue: null,
    doc: null,
  }
  let dirStat

  try {
    dirStat = Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT') {
      const legacy = lstatOrNull(legacyPath, 'legacy profile database')
      if (legacy != null)
        return { ...base, present: true, safe: false, state: 'legacy',
                 mode: modeText(legacy), issue: 'legacy profile database requires migration' }
      return base
    }
    return { ...base, safe: false, state: 'unavailable',
             issue: 'cannot inspect profile directory' }
  }
  try {
    validateOwnership(dirStat, 'profile directory', true)
  }
  catch (err) {
    return { ...base, safe: false, state: 'unsafe',
             issue: err instanceof ProfileError ? err.message : 'profile directory is unsafe' }
  }
  let fileStat

  try {
    fileStat = Fs.lstatSync(path)
  }
  catch (err) {
    if (err && err.code == 'ENOENT') {
      const legacy = lstatOrNull(legacyPath, 'legacy profile database')
      if (legacy != null)
        return { ...base, present: true, safe: false, state: 'legacy',
                 mode: modeText(legacy), issue: 'legacy profile database requires migration' }
      return base
    }
    return { ...base, safe: false, state: 'unavailable',
             issue: 'cannot inspect profile store' }
  }
  const mode = modeText(fileStat)

  try {
    validateOwnership(fileStat, 'profile store', false)
  }
  catch (err) {
    return { ...base, present: true, safe: false, state: 'unsafe', mode,
             issue: err instanceof ProfileError ? err.message : 'profile store is unsafe' }
  }
  try {
    const doc = readStoreDocument(path, 'profile', name)

    if (doc == null)
      return base
    return { ...base, present: true, safe: true, state: 'ok', mode, doc }
  }
  catch (err) {
    const text = err instanceof ProfileError ? err.message : ''
    if (text.includes('symlink') || text.includes('writable') || text.includes('unsafe')
        || text.includes('owned'))
      return { ...base, present: true, safe: false, state: 'unsafe', mode, issue: text }
    return { ...base, present: true, safe: false, state: 'corrupt', mode,
             issue: text || 'profile store is corrupt or invalid' }
  }
}

export function readProfileSnapshot
(options = {}) {
  const name = validateProfileName(options.name === undefined ? PROFILE_DEFAULT : options.name)
  const dir = resolveProfileDir({ ...options, name })
  let dirStat

  try {
    dirStat = Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return null
    throw new ProfileError('cannot inspect profile directory', 1)
  }
  validateOwnership(dirStat, 'profile directory', true)
  const path = Path.join(dir, PROFILE_STORE_FILENAME)
  const doc = readStoreDocument(path, 'profile', name)

  if (doc == null) {
    const legacy = lstatOrNull(Path.join(dir, LEGACY_PROFILE_FILENAME), 'legacy profile database')
    if (legacy != null)
      throw new ProfileError('legacy profile database found; run trich-profile migrate first', 1)
    return null
  }
  return doc
}

export function openGlobal
(options = {}) {
  const create = options.create === true
  const path = globalPath(options)

  if (create == 0) {
    const info = inspectGlobalPath(options)

    if (info.state == 'absent')
      return null
    if (info.state == 'legacy')
      throw new ProfileError('legacy global option database found; run trich-profile migrate --global first', 1)
    if (info.state != 'ok')
      throw new ProfileError('global option store is unavailable or unsafe (' + GLOBAL_WARNING_CODE + ')', 1)
  }
  else {
    ensureStoreDir(Path.dirname(path), 'global')
    ensureStore(path, 'global', undefined)
  }
  let initial = null

  try {
    initial = readStoreDocument(path, 'global', undefined)
  }
  catch (err) {
    if (err instanceof ProfileError && create == 0 &&
        (err.message.includes('symlink') || err.message.includes('writable')
         || err.message.includes('unsafe') || err.message.includes('owned')))
      throw new ProfileError('global option store is unavailable or unsafe (' + GLOBAL_WARNING_CODE + ')', 1)
    throw new ProfileError('global option store is corrupt or invalid (' + GLOBAL_WARNING_CODE + ')', 1)
  }
  if (initial == null)
    throw new ProfileError('global option store is corrupt or invalid (' + GLOBAL_WARNING_CODE + ')', 1)
  let closed = false

  function assertOpen
  () {
    if (closed)
      throw new ProfileError('global option store is closed', 1)
  }

  function current
  () {
    const doc = readStoreDocument(path, 'global', undefined)

    if (doc == null)
      throw new ProfileError('global option store is corrupt or invalid (' + GLOBAL_WARNING_CODE + ')', 1)
    return doc
  }

  return {
    scope: 'global',
    dir: Path.dirname(path),
    path,

    getOpt(key) {
      assertOpen()
      validateKey(key)
      return current().opt[key]
    },
    setOpt(key, value) {
      assertOpen()
      validateStoreValue(key, value)
      const text = serializeJson(value)

      mutateStoreDocument(path, 'global', undefined, (doc) => {
        doc.opt[key] = JSON.parse(text)
        return { changed: true, doc }
      })
      return value
    },
    deleteOpt(key) {
      assertOpen()
      validateKey(key)
      return mutateStoreDocument(path, 'global', undefined, (doc) => {
        if (Object.hasOwn(doc.opt, key) == 0)
          return { changed: false, doc, result: false }
        delete doc.opt[key]
        return { changed: true, doc, result: true }
      })
    },
    listOpt() {
      assertOpen()
      const doc = current()
      const out = {}

      for (const key of Object.keys(doc.opt).sort(compareStrings))
        out[key] = doc.opt[key]
      return out
    },

    close() {
      if (closed)
        return
      closed = true
    },
  }
}

export function openProfile
(options = {}) {
  const name = validateProfileName(options.name === undefined ? PROFILE_DEFAULT : options.name)
  const dir = resolveProfileDir({ ...options, name })
  const path = Path.join(dir, PROFILE_STORE_FILENAME)

  ensureStore(path, 'profile', name)
  const initial = readStoreDocument(path, 'profile', name)

  if (initial == null)
    throw new ProfileError('profile store is corrupt or invalid', 1)
  let closed = false

  function assertOpen
  () {
    if (closed)
      throw new ProfileError('profile store is closed', 1)
  }

  function current
  () {
    const doc = readStoreDocument(path, 'profile', name)

    if (doc == null)
      throw new ProfileError('profile store not found', 1)
    return doc
  }

  function setValue(table, key, value) {
    const text = serializeJson(value)

    mutateStoreDocument(path, 'profile', name, (doc) => {
      doc[table][key] = JSON.parse(text)
      return { changed: true, doc }
    })
    return value
  }

  function deleteValue(table, key) {
    return mutateStoreDocument(path, 'profile', name, (doc) => {
      if (Object.hasOwn(doc[table], key) == 0)
        return { changed: false, doc, result: false }
      delete doc[table][key]
      return { changed: true, doc, result: true }
    })
  }

  function listValue(table) {
    const doc = current()
    const out = {}

    for (const key of Object.keys(doc[table]).sort(compareStrings))
      out[key] = doc[table][key]
    return out
  }

  return {
    name,
    dir,
    path,

    getOpt(key) {
      assertOpen()
      validateKey(key)
      return current().opt[key]
    },
    setOpt(key, value) {
      assertOpen()
      validateStoreValue(key, value)
      return setValue('opt', key, value)
    },
    deleteOpt(key) {
      assertOpen()
      validateKey(key)
      return deleteValue('opt', key)
    },
    listOpt() {
      assertOpen()
      return listValue('opt')
    },

    getState(key) {
      assertOpen()
      validateKey(key)
      return current().state[key]
    },
    setState(key, value) {
      assertOpen()
      validateStoreValue(key, value)
      return setValue('state', key, value)
    },
    deleteState(key) {
      assertOpen()
      validateKey(key)
      return deleteValue('state', key)
    },
    listState() {
      assertOpen()
      return listValue('state')
    },
    setMany(changes) {
      assertOpen()
      if (changes == null || typeof changes != 'object' || Array.isArray(changes))
        throw new ProfileError('invalid batch changes', 1)
      const operations = []

      for (const table of [ 'opt', 'state' ]) {
        const list = changes[table]

        if (list === undefined)
          continue
        if (Array.isArray(list) == 0)
          throw new ProfileError('invalid batch changes', 1)
        for (const item of list) {
          if (item == null || typeof item != 'object' || Array.isArray(item))
            throw new ProfileError('invalid batch changes', 1)
          validateStoreValue(item.key, item.value)
          operations.push({ table, key: item.key, text: serializeJson(item.value) })
        }
      }
      if (operations.length == 0)
        return 0
      mutateStoreDocument(path, 'profile', name, (doc) => {
        for (const operation of operations)
          doc[operation.table][operation.key] = JSON.parse(operation.text)
        return { changed: true, doc }
      })
      return operations.length
    },

    getWindow() {
      assertOpen()
      const window = current().window

      return window == null ? null : window
    },
    setWindow(state) {
      assertOpen()
      const normalized = validateWindowState(state)

      mutateStoreDocument(path, 'profile', name, (doc) => {
        doc.window = normalized
        return { changed: true, doc }
      })
      return normalized
    },
    clearWindow() {
      assertOpen()
      return mutateStoreDocument(path, 'profile', name, (doc) => {
        if (doc.window == null)
          return { changed: false, doc, result: false }
        doc.window = null
        return { changed: true, doc, result: true }
      })
    },

    getMeta(key) {
      assertOpen()
      validateKey(key)
      return current().meta[key]
    },
    setMeta(key, value) {
      assertOpen()
      validateKey(key)
      if (typeof value != 'string')
        throw new ProfileError('meta value must be a string', 2)
      mutateStoreDocument(path, 'profile', name, (doc) => {
        doc.meta[key] = value
        return { changed: true, doc }
      })
      return value
    },

    close() {
      if (closed)
        return
      closed = true
    }
  }
}

function usageText
() {
  return [
    'usage: trich-profile [options] <command> [args]',
    '',
    'Native profile/global store (versioned JSON; see PROFILE-STORE.md) for',
    'window state, options and state, readable by Node and the Go launcher.',
    '',
    'options:',
    '  --profile NAME      profile name matching ^[A-Z][a-z]+$ (default: Main)',
    '  --profile-dir DIR   explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR)',
    '  --global            use the user-level global opt store (opt commands and path only)',
    '  --json              print stable machine-readable JSON',
    '  --string            for set: store the argument as a JSON string',
    '  --root              for path: print the profile root instead of one profile',
    '  --yes, --force, --confirm, -y  confirm deleting a profile (never prompts)',
    '  -h, --help          show this help',
    '',
    'commands:',
    '  path                                  print the profile directory',
    '  path --root                           print the profile root (creates nothing)',
    '  --global path                         print the global opt store path (creates nothing)',
    '  profiles                              list profiles under the profile root, sorted',
    '  list | list profiles | profile list   aliases for profiles',
    '  get <opt|state> <key>                 print a value as JSON',
    '  set <opt|state> <key> <json>          store a JSON value (or use --string)',
    '  delete <opt|state> <key>              delete a key',
    '  list <opt|state>                      list keys and values, sorted',
    '  opt|state <get|set|delete|list> ...   shorthand for the store commands',
    '  --global opt <get|set|delete|list> .. user-level global opt store commands',
    '  migrate                               migrate all legacy profile.db/global.db stores',
    '  migrate --profile NAME | --profile-dir DIR  migrate one legacy profile store',
    '  migrate --global (or --global migrate) migrate legacy global.db -> global.json',
    '  delete-profile <name> --yes           delete a profile dir and managed files',
    '  remove <name> --yes                   alias for delete-profile',
    '  delete <name> --yes | delete --profile <name> --yes',
    '  profile delete|remove <name> --yes    alias for delete-profile',
    '  copy <source> <dest>                  copy profile.json and optional init.json/init.mjs',
    '  clone <source> <dest>                 alias for copy',
    '  copy --profile <source> <dest>        copy named profile to dest',
    '  profile copy|clone <source> <dest>    alias for copy',
    '  window                                print window state (or none)',
    '  window set <json>                     set width/height/maximized/fullscreen/bounds',
    '  window set --width N --height N [--maximized 0|1] [--fullscreen 0|1]',
    '  window clear                          clear saved window state',
    '  help                                  show this help',
    '',
    'default dir: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>',
    'profile root: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile',
    'profile store: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>/profile.json',
    'global store: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json',
    '  (legacy SQLite profile.db/global.db require explicit migrate; backup kept as *.db.bak)',
    '  --global is opt-only and cannot be combined with --profile, --profile-dir,',
    '  --root, or profile management commands; missing global reads do not create it;',
    '  opt get/set/delete/list precedence: defaults < global < profile < init config',
    '  (set creates the global store safely; never store secrets in opt stores)',
    '  option schema (trich-option-schema.mjs): known native options are type/range/enum',
    '  checked on opt set with structured option_value_invalid errors and no value',
    '  echo; unknown option names remain allowed for forward compatibility',
    'env: TRICH_NATIVE_PROFILE_DIR overrides the profile directory (store commands only)',
    '',
    'profile listing: valid names only (^[A-Z][a-z]+$), sorted by name; JSON has',
    '  root and profiles[] with dir/db/init presence, *_mode octal, *_safe and safe',
    '  flags. Listing only reads metadata; it never prints stored values or secrets.',
    '',
    'safety rules:',
    '  management commands always stay under the profile root (--profile-dir is rejected)',
    '  profile dirs/files must be current-user owned, non-symlink, and not group/other',
    '  writable; symlinked roots, directories, stores or init files are refused',
    '  delete requires explicit --yes/--force (no prompt), refuses unexpected entries,',
    '  and removes only owned regular managed files: profile.json, legacy profile.db/SQLite',
    '  sidecars/backup, init.json/init.mjs, opencode-mounts-extra.json; it never follows',
    '  symlinks or recurses',
    '  copy refuses to overwrite any existing destination and writes dir 0700,',
    '  profile.json 0600 and init config files 0600; copied store profile_name is updated',
    '  global store parent dir must be 0700 and global.json 0600, current-user owned,',
    '  non-symlink, with a valid schema_version/scope=global meta; invalid/unsafe',
    '  reads warn generically without values; profiles never list or delete it',
    '  writes use an explicit lock file and atomic temp+fsync+rename; no partial writes',
    '',
    'exit: 0 ok, 1 runtime/refused/safety error or missing profile, 2 invalid arguments/profile',
    ''
  ].join('\n')
}

function parsePositiveFlag
(raw, label) {
  if (typeof raw != 'string' || /^[0-9]+$/.test(raw) == 0)
    throw new ProfileError('invalid --' + label, 2)
  const value = Number(raw)

  if (Number.isSafeInteger(value) == 0 || value <= 0)
    throw new ProfileError('invalid --' + label, 2)
  return value
}

function parseBoolFlag
(raw, label) {
  if (raw == '0')
    return false
  if (raw == '1')
    return true
  throw new ProfileError('invalid --' + label + ' (expected 0 or 1)', 2)
}

function parseCli
(argv) {
  const opts = {
    profile: PROFILE_DEFAULT,
    profileExplicit: false,
    profileDir: undefined,
    global: false,
    json: false,
    string: false,
    help: false,
    yes: false,
    root: false,
    width: undefined,
    height: undefined,
    maximized: undefined,
    fullscreen: undefined
  }
  const positional = []
  let endOptions = false

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]

    if (endOptions == 0 && arg == '--') {
      endOptions = true
      continue
    }
    if (endOptions || (arg.startsWith('--') == 0 && arg != '-h' && arg != '-y')) {
      positional.push(arg)
      continue
    }
    if (arg == '--json') {
      opts.json = true
      continue
    }
    if (arg == '--string') {
      opts.string = true
      continue
    }
    if (arg == '--global') {
      opts.global = true
      continue
    }
    if (arg == '--root') {
      opts.root = true
      continue
    }
    if (arg == '--yes' || arg == '--force' || arg == '--confirm' || arg == '-y') {
      opts.yes = true
      continue
    }
    if (arg == '--help' || arg == '-h') {
      opts.help = true
      continue
    }
    const optionValue = (name) => {
      if (arg == name) {
        if (i + 1 >= argv.length)
          throw new ProfileError('missing value for ' + name, 2)
        i++
        return argv[i]
      }
      if (arg.startsWith(name + '='))
        return arg.slice(name.length + 1)
      return undefined
    }
    let value

    value = optionValue('--profile')
    if (value !== undefined) {
      opts.profile = value
      opts.profileExplicit = true
      continue
    }
    value = optionValue('--profile-dir')
    if (value !== undefined) {
      opts.profileDir = value
      opts.profileExplicit = true
      continue
    }
    value = optionValue('--width')
    if (value !== undefined) {
      opts.width = parsePositiveFlag(value, 'width')
      continue
    }
    value = optionValue('--height')
    if (value !== undefined) {
      opts.height = parsePositiveFlag(value, 'height')
      continue
    }
    value = optionValue('--maximized')
    if (value !== undefined) {
      opts.maximized = parseBoolFlag(value, 'maximized')
      continue
    }
    value = optionValue('--fullscreen')
    if (value !== undefined) {
      opts.fullscreen = parseBoolFlag(value, 'fullscreen')
      continue
    }
    throw new ProfileError('unknown option', 2)
  }
  return { opts, positional }
}

function normalizeType
(raw, opts) {
  if (raw != 'opt' && raw != 'state')
    throw new ProfileError('store type must be opt or state', 2)
  if (opts && opts.global && raw != 'opt')
    throw new ProfileError('--global only supports the opt store', 2)
  return raw
}

function rejectManagementFlags
(opts) {
  if (opts.global)
    throw new ProfileError('--global is only valid with opt get/set/delete/list and path', 2)
  if (opts.profileDir !== undefined)
    throw new ProfileError('--profile-dir is only valid with store commands', 2)
  if (opts.string)
    throw new ProfileError('--string is only valid with set', 2)
  if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
    throw new ProfileError('window flags are only valid with window set', 2)
  if (opts.root)
    throw new ProfileError('--root is only valid with path', 2)
}

function rejectMigrateFlags
(opts) {
  if (opts.string)
    throw new ProfileError('--string is only valid with set', 2)
  if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
    throw new ProfileError('window flags are only valid with window set', 2)
  if (opts.root)
    throw new ProfileError('--root is only valid with path', 2)
  if (opts.yes)
    throw new ProfileError('--yes is only valid with profile management deletes', 2)
}

function planDeleteProfile
(opts, name) {
  rejectManagementFlags(opts)
  validateProfileName(name)
  confirmRequired(opts)
  return { kind: 'profile-delete', opts, name }
}

function planCopyProfile
(opts, args) {
  rejectManagementFlags(opts)
  let source
  let dest

  if (args.length == 2) {
    source = args[0]
    dest = args[1]
  }
  else if (args.length == 1) {
    source = opts.profile
    dest = args[0]
  }
  else {
    throw new ProfileError('usage: copy <source> <dest>', 2)
  }
  validateProfileName(source)
  validateProfileName(dest)
  return { kind: 'profile-copy', opts, source, dest }
}

function planCommand
(parsed) {
  const { opts, positional } = parsed
  const args = positional.slice()

  if (args.length == 0)
    throw new ProfileError('missing command (try --help)', 2)
  let command = args.shift()

  if (command == 'help') {
    if (args.length > 0)
      throw new ProfileError('too many arguments', 2)
    return { kind: 'help' }
  }
  if (opts.global && (opts.profileExplicit || opts.profileDir !== undefined))
    throw new ProfileError('--global cannot be combined with --profile or --profile-dir', 2)
  validateProfileName(opts.profile)
  if (opts.profileDir !== undefined && (opts.profileDir.length == 0 || opts.profileDir.includes('\0')))
    throw new ProfileError('invalid profile directory', 2)
  if (opts.global && command == 'migrate') {
    if (args.length > 0)
      throw new ProfileError('usage: migrate --global', 2)
    rejectMigrateFlags(opts)
    return { kind: 'migrate-global', opts }
  }
  if (command == 'migrate') {
    if (args.length > 0)
      throw new ProfileError('usage: migrate [--global | --profile NAME | --profile-dir DIR]', 2)
    if (opts.json == false)
      opts.json = opts.json
    if (opts.global) {
      rejectMigrateFlags(opts)
      return { kind: 'migrate-global', opts }
    }
    if (opts.profileExplicit) {
      rejectMigrateFlags(opts)
      if (opts.profileDir !== undefined)
        return { kind: 'migrate-profile-dir', opts, dir: opts.profileDir, name: opts.profile }
      return { kind: 'migrate-profile', opts, name: opts.profile }
    }
    rejectMigrateFlags(opts)
    return { kind: 'migrate-all', opts }
  }
  if (command == 'opt' || command == 'state') {
    if (args.length == 0)
      throw new ProfileError('missing store command (get/set/delete/list)', 2)
    const type = command
    const sub = args.shift()

    if (sub != 'get' && sub != 'set' && sub != 'delete' && sub != 'list')
      throw new ProfileError('invalid store command (expected get/set/delete/list)', 2)
    command = sub
    args.unshift(type)
  }
  if (command == 'profiles' || command == 'list-profiles') {
    if (args.length > 0)
      throw new ProfileError('usage: profiles', 2)
    rejectManagementFlags(opts)
    return { kind: 'profiles', opts }
  }
  if (command == 'profile') {
    if (args.length == 0)
      throw new ProfileError('missing profile command (list/delete/remove/copy/clone)', 2)
    const sub = args.shift()

    if (sub == 'list' || sub == 'profiles') {
      if (args.length > 0)
        throw new ProfileError('usage: profile list', 2)
      rejectManagementFlags(opts)
      return { kind: 'profiles', opts }
    }
    if (sub == 'delete' || sub == 'remove') {
      let name

      if (args.length == 1)
        name = args[0]
      else if (args.length == 0)
        name = opts.profile
      else
        throw new ProfileError('usage: profile delete <name> --yes', 2)
      return planDeleteProfile(opts, name)
    }
    if (sub == 'copy' || sub == 'clone')
      return planCopyProfile(opts, args)
    throw new ProfileError('invalid profile command (expected list/delete/remove/copy/clone)', 2)
  }
  if (command == 'delete-profile' || command == 'remove-profile') {
    let name

    if (args.length == 1)
      name = args[0]
    else if (args.length == 0)
      name = opts.profile
    else
      throw new ProfileError('usage: delete-profile <name> --yes', 2)
    return planDeleteProfile(opts, name)
  }
  if (command == 'remove') {
    if (args.length > 0 && (args[0] == 'profile' || args[0] == 'profiles'))
      args.shift()
    let name

    if (args.length == 1)
      name = args[0]
    else if (args.length == 0)
      name = opts.profile
    else
      throw new ProfileError('usage: remove <name> --yes', 2)
    return planDeleteProfile(opts, name)
  }
  if (command == 'copy' || command == 'clone' || command == 'copy-profile' || command == 'clone-profile')
    return planCopyProfile(opts, args)
  if (command == 'path') {
    if (args.length > 0)
      throw new ProfileError('too many arguments', 2)
    if (opts.string)
      throw new ProfileError('--string is only valid with set', 2)
    if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
      throw new ProfileError('window flags are only valid with window set', 2)
    if (opts.global) {
      if (opts.root)
        throw new ProfileError('--global cannot be combined with --root', 2)
      return { kind: 'path-global', opts }
    }
    if (opts.root)
      return { kind: 'path-root', opts }
    return { kind: 'path', opts }
  }
  if (command == 'get') {
    if (args.length != 2)
      throw new ProfileError('usage: get <opt|state> <key>', 2)
    if (opts.string)
      throw new ProfileError('--string is only valid with set', 2)
    if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
      throw new ProfileError('window flags are only valid with window set', 2)
    return { kind: 'get', opts, type: normalizeType(args[0], opts), key: validateKey(args[1]) }
  }
  if (command == 'set') {
    if (args.length != 3)
      throw new ProfileError('usage: set <opt|state> <key> <value>', 2)
    if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
      throw new ProfileError('window flags are only valid with window set', 2)
    const type = normalizeType(args[0], opts)
    const key = validateKey(args[1])
    const valueText = args[2]
    const value = opts.string ? valueText : parseJson(valueText)

    validateStoreValue(key, value)
    if (type == 'opt') {
      const check = validateOptionValue(key, value)

      if (check.ok == 0)
        throw new ProfileError(check.code + ': ' + check.message, 2)
    }
    return { kind: 'set', opts, type, key, value }
  }
  if (command == 'delete') {
    if (args.length > 0 && (args[0] == 'profile' || args[0] == 'profiles')) {
      args.shift()
      let name

      if (args.length == 1)
        name = args[0]
      else if (args.length == 0)
        name = opts.profile
      else
        throw new ProfileError('usage: delete profile <name> --yes', 2)
      return planDeleteProfile(opts, name)
    }
    if (args.length == 2) {
      if (opts.string)
        throw new ProfileError('--string is only valid with set', 2)
      if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
        throw new ProfileError('window flags are only valid with window set', 2)
      return { kind: 'delete', opts, type: normalizeType(args[0], opts), key: validateKey(args[1]) }
    }
    if (args.length == 1 || args.length == 0)
      return planDeleteProfile(opts, args.length == 1 ? args[0] : opts.profile)
    throw new ProfileError('usage: delete <opt|state> <key>', 2)
  }
  if (command == 'list') {
    if (args.length == 0 || (args.length == 1 && (args[0] == 'profiles' || args[0] == 'profile'))) {
      rejectManagementFlags(opts)
      return { kind: 'profiles', opts }
    }
    if (args.length != 1)
      throw new ProfileError('usage: list <opt|state>', 2)
    if (opts.string)
      throw new ProfileError('--string is only valid with set', 2)
    if (opts.width !== undefined || opts.height !== undefined || opts.maximized !== undefined || opts.fullscreen !== undefined)
      throw new ProfileError('window flags are only valid with window set', 2)
    return { kind: 'list', opts, type: normalizeType(args[0], opts) }
  }
  if (command == 'window') {
    if (opts.global)
      throw new ProfileError('--global only supports opt get/set/delete/list and path', 2)
    if (opts.string)
      throw new ProfileError('--string is only valid with set', 2)
    const hasFlags = opts.width !== undefined || opts.height !== undefined ||
      opts.maximized !== undefined || opts.fullscreen !== undefined

    if (args.length == 0) {
      if (hasFlags)
        throw new ProfileError('window flags are only valid with window set', 2)
      return { kind: 'window-get', opts }
    }
    const sub = args.shift()

    if (sub == 'get') {
      if (args.length > 0 || hasFlags)
        throw new ProfileError('usage: window', 2)
      return { kind: 'window-get', opts }
    }
    if (sub == 'clear') {
      if (args.length > 0 || hasFlags)
        throw new ProfileError('usage: window clear', 2)
      return { kind: 'window-clear', opts }
    }
    if (sub != 'set')
      throw new ProfileError('invalid window command (expected set/clear)', 2)
    if (args.length > 1)
      throw new ProfileError('usage: window set <json> | window set --width N --height N', 2)
    let state

    if (args.length == 1) {
      if (hasFlags)
        throw new ProfileError('use either window JSON or window flags, not both', 2)
      state = validateWindowState(parseJson(args[0]))
    }
    else {
      if (opts.width === undefined || opts.height === undefined)
        throw new ProfileError('window set requires <json> or both --width and --height', 2)
      state = validateWindowState({
        width: opts.width,
        height: opts.height,
        maximized: opts.maximized === undefined ? false : opts.maximized,
        fullscreen: opts.fullscreen === undefined ? false : opts.fullscreen
      })
    }
    return { kind: 'window-set', opts, state }
  }
  throw new ProfileError('unknown command (try --help)', 2)
}

function emit
(text) {
  Process.stdout.write(text + '\n')
}

function executeGlobalCommand
(plan) {
  const opts = plan.opts
  const store = openGlobal({ create: plan.kind == 'set' })

  try {
    if (plan.kind == 'get') {
      if (store == null) {
        Process.stderr.write('trich-profile: key not found\n')
        return 1
      }
      const value = store.getOpt(plan.key)

      if (value === undefined) {
        Process.stderr.write('trich-profile: key not found\n')
        return 1
      }
      if (opts.json)
        emit(stableStringify({ scope: 'global', type: plan.type, key: plan.key, value }))
      else
        emit(stableStringify(value))
      return 0
    }
    if (plan.kind == 'set') {
      store.setOpt(plan.key, plan.value)
      if (opts.json)
        emit(stableStringify({ ok: true, scope: 'global', type: plan.type, key: plan.key, value: plan.value }))
      else
        emit('ok')
      return 0
    }
    if (plan.kind == 'delete') {
      const deleted = store == null ? false : store.deleteOpt(plan.key)

      if (opts.json)
        emit(stableStringify({ ok: true, scope: 'global', type: plan.type, key: plan.key, deleted }))
      else
        emit(deleted ? 'deleted' : 'absent')
      return 0
    }
    if (plan.kind == 'list') {
      const values = store == null ? {} : store.listOpt()

      if (opts.json)
        emit(stableStringify({ scope: 'global', type: plan.type, values }))
      else {
        for (const key of Object.keys(values).sort())
          emit(key + '\t' + stableStringify(values[key]))
      }
      return 0
    }
    throw new ProfileError('unsupported command', 2)
  }
  finally {
    if (store != null)
      store.close()
  }
}

async function executeMigrate
(plan) {
  const { runMigrationCLI } = await import('./trich-profile-migrate.mjs')
  const opts = plan.opts
  let result

  if (plan.kind == 'migrate-global')
    result = runMigrationCLI({ mode: 'global', json: opts.json })
  else if (plan.kind == 'migrate-profile')
    result = runMigrationCLI({ mode: 'profile', name: plan.name, json: opts.json })
  else if (plan.kind == 'migrate-profile-dir')
    result = runMigrationCLI({ mode: 'profile-dir', dir: plan.dir, name: plan.name, json: opts.json })
  else
    result = runMigrationCLI({ mode: 'all', json: opts.json })
  if (opts.json)
    emit(stableStringify(result.json))
  else {
    for (const line of result.lines)
      emit(line)
  }
  return result.exitCode === undefined ? 0 : result.exitCode
}

async function executeCommand
(plan) {
  if (plan.kind == 'help')
    return 0
  if (plan.kind == 'migrate-global' || plan.kind == 'migrate-profile'
      || plan.kind == 'migrate-profile-dir' || plan.kind == 'migrate-all')
    return await executeMigrate(plan)
  if (plan.kind == 'path-root') {
    const root = profileRoot()

    if (plan.opts.json)
      emit(stableStringify({ root }))
    else
      emit(root)
    return 0
  }
  if (plan.kind == 'path-global') {
    const path = globalPath()

    if (plan.opts.json)
      emit(stableStringify({ scope: 'global', path }))
    else
      emit(path)
    return 0
  }
  if (plan.opts.global)
    return executeGlobalCommand(plan)
  if (plan.kind == 'profiles') {
    const root = profileRoot()
    const profiles = listProfileEntries(root)

    if (plan.opts.json) {
      emit(stableStringify({ root, profiles }))
    }
    else {
      for (const profile of profiles) {
        const dirMode = profile.dir_mode === null ? '-' : profile.dir_mode
        const dbMode = profile.db_mode === null ? '-' : profile.db_mode
        const initMode = profile.init_mode === null ? '-' : profile.init_mode

        emit(profile.name + '\tdir=' + (profile.dir ? '1' : '0') +
          '\tdb=' + (profile.db ? '1' : '0') +
          '\tinit=' + (profile.init ? '1' : '0') +
          '\tsafe=' + (profile.safe ? '1' : '0') +
          '\tdir_mode=' + dirMode +
          '\tdb_mode=' + dbMode +
          '\tinit_mode=' + initMode)
      }
    }
    return 0
  }
  if (plan.kind == 'profile-delete') {
    deleteProfile(plan.name, plan.opts)
    if (plan.opts.json)
      emit(stableStringify({ ok: true, profile: plan.name, deleted: true }))
    else
      emit('deleted ' + plan.name)
    return 0
  }
  if (plan.kind == 'profile-copy') {
    const result = copyProfile(plan.source, plan.dest, plan.opts)

    if (plan.opts.json)
      emit(stableStringify(result))
    else
      emit('copied ' + plan.source + ' -> ' + plan.dest)
    return 0
  }
  const store = openProfile({
    name: plan.opts.profile,
    dir: plan.opts.profileDir
  })

  try {
    if (plan.kind == 'path') {
      if (plan.opts.json)
        emit(stableStringify({ profile: store.name, dir: store.dir, db: store.path }))
      else
        emit(store.dir)
      return 0
    }
    if (plan.kind == 'get') {
      const value = plan.type == 'opt' ? store.getOpt(plan.key) : store.getState(plan.key)

      if (value === undefined) {
        Process.stderr.write('trich-profile: key not found\n')
        return 1
      }
      if (plan.opts.json)
        emit(stableStringify({ profile: store.name, type: plan.type, key: plan.key, value }))
      else
        emit(stableStringify(value))
      return 0
    }
    if (plan.kind == 'set') {
      if (plan.type == 'opt')
        store.setOpt(plan.key, plan.value)
      else
        store.setState(plan.key, plan.value)
      if (plan.opts.json)
        emit(stableStringify({ ok: true, profile: store.name, type: plan.type, key: plan.key, value: plan.value }))
      else
        emit('ok')
      return 0
    }
    if (plan.kind == 'delete') {
      const deleted = plan.type == 'opt' ? store.deleteOpt(plan.key) : store.deleteState(plan.key)

      if (plan.opts.json)
        emit(stableStringify({ ok: true, profile: store.name, type: plan.type, key: plan.key, deleted }))
      else
        emit(deleted ? 'deleted' : 'absent')
      return 0
    }
    if (plan.kind == 'list') {
      const values = plan.type == 'opt' ? store.listOpt() : store.listState()

      if (plan.opts.json)
        emit(stableStringify({ profile: store.name, type: plan.type, values }))
      else {
        for (const key of Object.keys(values).sort())
          emit(key + '\t' + stableStringify(values[key]))
      }
      return 0
    }
    if (plan.kind == 'window-get') {
      const windowState = store.getWindow()

      if (plan.opts.json)
        emit(stableStringify({ profile: store.name, window: windowState }))
      else
        emit(windowState === null ? 'none' : stableStringify(windowState))
      return 0
    }
    if (plan.kind == 'window-set') {
      const windowState = store.setWindow(plan.state)

      if (plan.opts.json)
        emit(stableStringify({ ok: true, profile: store.name, window: windowState }))
      else
        emit('ok')
      return 0
    }
    if (plan.kind == 'window-clear') {
      const cleared = store.clearWindow()

      if (plan.opts.json)
        emit(stableStringify({ ok: true, profile: store.name, cleared }))
      else
        emit('ok')
      return 0
    }
    throw new ProfileError('unsupported command', 2)
  }
  finally {
    store.close()
  }
}

export async function cliMain
(argv = Process.argv.slice(2)) {
  try {
    const parsed = parseCli(argv)

    if (parsed.opts.help) {
      Process.stdout.write(usageText())
      return 0
    }
    const plan = planCommand(parsed)

    return await executeCommand(plan)
  }
  catch (err) {
    if (err instanceof ProfileError) {
      Process.stderr.write('trich-profile: ' + err.message + '\n')
      if (err.code == 2)
        Process.stderr.write('trich-profile: try --help\n')
      return err.code
    }
    Process.stderr.write('trich-profile: runtime error\n')
    return 1
  }
}

if (Process.argv[1] && Path.resolve(Process.argv[1]) == fileURLToPath(import.meta.url)) {
  const code = await cliMain()

  Process.exit(code)
}
