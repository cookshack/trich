#!/usr/bin/env node

// Lossless, idempotent migration from legacy SQLite profile.db/global.db to
// the dependency-free versioned JSON store (profile.json/global.json).
//
// Native Go `trich-profile migrate` is the production conversion path (via
// the existing cgo libsqlite3 wrapper); this Node tool remains the parity
// oracle / standalone fallback and requires node:sqlite when invoked directly.
// It:
//   - validates legacy dir/file ownership, non-symlink type, modes and refuses
//     SQLite sidecars (busy/incomplete store) or corrupt/invalid schemas;
//   - preserves every opt/state key/value, all meta keys, window geometry,
//     profile scope/name and captures any non-core SQLite tables (urls,
//     visits, prompts and unknown tables) under "legacy"."tables" so hidden
//     data is never silently dropped;
//   - writes the new store under the cross-process lock with temp+fsync+rename
//     and 0600 mode, then renames the legacy database to <name>.db.bak
//     (never overwritten) and fsyncs the directory;
//   - is idempotent: a valid existing JSON store is never rewritten, and
//     rerunning reports already_migrated.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'
import {
  GLOBAL_STORE_FILENAME,
  LEGACY_BACKUP_SUFFIX,
  LEGACY_GLOBAL_FILENAME,
  LEGACY_PROFILE_FILENAME,
  PROFILE_DEFAULT,
  PROFILE_STORE_FILENAME,
  ProfileError,
  SCHEMA_VERSION,
  STORE_SCHEMA,
  atomicWriteStoreDocument,
  fsyncStoreDir,
  globalLegacyPath,
  globalPath,
  profileRoot,
  readStoreDocument,
  resolveProfileDir,
  serializeStoreDocument,
  storeFileMode,
  validateProfileName,
  validateStoreDocument,
  validateWindowState,
  withStoreLock,
} from './trich-profile-store.mjs'

const PROFILE_SIDECARS = [ 'profile.db-wal', 'profile.db-shm', 'profile.db-journal' ]
const GLOBAL_SIDECARS = [ 'global.db-wal', 'global.db-shm', 'global.db-journal' ]
const BUSY_TIMEOUT_MS = 1000

function loadSqliteDatabase
() {
  let mod = null

  try {
    if (typeof Process.getBuiltinModule == 'function')
      mod = Process.getBuiltinModule('node:sqlite')
  }
  catch {
    mod = null
  }
  if (mod == null || typeof mod.DatabaseSync != 'function')
    throw new ProfileError('node:sqlite is unavailable; migration requires Node >= 22.5', 1)
  return mod.DatabaseSync
}

function modeText
(stat) {
  return (stat.mode & 0o777).toString(8).padStart(3, '0')
}

function validateLegacyDir
(dir, scope) {
  const label = scope == 'global' ? 'global option store directory' : 'profile directory'
  let st

  try {
    st = Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return false
    throw new ProfileError('cannot inspect ' + label, 1)
  }
  if (st.isSymbolicLink())
    throw new ProfileError(label + ' must not be a symlink', 1)
  if (st.isDirectory() == 0)
    throw new ProfileError(label + ' must be a directory', 1)
  if (typeof Process.getuid == 'function' && st.uid != Process.getuid())
    throw new ProfileError(label + ' is not owned by the current user', 1)
  if ((st.mode & 0o022) != 0) {
    if (scope == 'global')
      throw new ProfileError(label + ' permissions are unsafe (expected 0700)', 1)
    throw new ProfileError(label + ' is group/other writable (refusing unsafe permissions)', 1)
  }
  if (scope == 'global' && (st.mode & 0o077) != 0)
    throw new ProfileError(label + ' permissions are unsafe (expected 0700)', 1)
  return true
}

function validateLegacyFile
(path, scope, label) {
  let st

  try {
    st = Fs.lstatSync(path)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return null
    throw new ProfileError('cannot inspect legacy ' + label, 1)
  }
  if (st.isSymbolicLink())
    throw new ProfileError('legacy ' + label + ' must not be a symlink', 1)
  if (st.isFile() == 0)
    throw new ProfileError('legacy ' + label + ' must be a regular file', 1)
  if (typeof Process.getuid == 'function' && st.uid != Process.getuid())
    throw new ProfileError('legacy ' + label + ' is not owned by the current user', 1)
  if (scope == 'global') {
    if ((st.mode & 0o077) != 0)
      throw new ProfileError('legacy ' + label + ' permissions are unsafe (expected 0600)', 1)
  }
  else if ((st.mode & 0o022) != 0) {
    throw new ProfileError('legacy ' + label + ' is group/other writable (refusing unsafe permissions)', 1)
  }
  return st
}

function assertNoSidecars
(dir, scope) {
  const names = scope == 'global' ? GLOBAL_SIDECARS : PROFILE_SIDECARS
  const label = scope == 'global' ? 'global option store' : 'profile database'

  for (const name of names) {
    const sidecar = Path.join(dir, name)
    let st = null

    try {
      st = Fs.lstatSync(sidecar)
    }
    catch (err) {
      if (err && err.code == 'ENOENT')
        continue
      throw new ProfileError('cannot inspect legacy ' + label + ' sidecar files', 1)
    }
    if (st != null)
      throw new ProfileError('legacy ' + label + ' is busy or incomplete (SQLite sidecar files present)', 1)
  }
}

function isBusyError
(err) {
  if (err == null)
    return false
  const code = err.errcode == null ? err.code : err.errcode
  const message = String(err.message || '')

  if (code == 5 || code == 6 || code == 'SQLITE_BUSY' || code == 'SQLITE_LOCKED')
    return true
  return message.includes('database is locked') || message.includes('database is busy')
}

function decodeLegacyJson
(text, scope) {
  if (typeof text != 'string')
    throw new ProfileError('legacy ' + (scope == 'global' ? 'global option store' : 'profile database')
                                 + ' contains invalid stored JSON', 1)
  try {
    return JSON.parse(text)
  }
  catch {
    throw new ProfileError('legacy ' + (scope == 'global' ? 'global option store' : 'profile database')
                                 + ' contains invalid stored JSON', 1)
  }
}

function sqliteValueToJson
(value) {
  if (typeof value == 'bigint') {
    if (value >= BigInt(Number.MIN_SAFE_INTEGER) && value <= BigInt(Number.MAX_SAFE_INTEGER))
      return Number(value)
    return value.toString()
  }
  if (value instanceof Uint8Array)
    return { base64: Buffer.from(value).toString('base64') }
  if (value === null || typeof value != 'object')
    return value
  if (Array.isArray(value))
    return value.map(sqliteValueToJson)
  const out = {}

  for (const key of Object.keys(value))
    out[key] = sqliteValueToJson(value[key])
  return out
}

function quoteIdent
(name) {
  return '"' + String(name).replace(/"/g, '""') + '"'
}

function readLegacyDatabase
(path, scope, profileName) {
  const DatabaseSync = loadSqliteDatabase()
  const label = scope == 'global' ? 'global option store' : 'profile database'
  let db = null

  try {
    try {
      db = new DatabaseSync(path, { readOnly: true })
    }
    catch (err) {
      if (isBusyError(err))
        throw new ProfileError('legacy ' + label + ' is busy; close other writers and retry', 1)
      throw new ProfileError('legacy ' + label + ' is corrupt or unreadable', 1)
    }
    try {
      db.exec('PRAGMA busy_timeout = ' + BUSY_TIMEOUT_MS)
      db.exec('PRAGMA query_only = ON')
    }
    catch (err) {
      if (isBusyError(err))
        throw new ProfileError('legacy ' + label + ' is busy; close other writers and retry', 1)
      throw new ProfileError('legacy ' + label + ' is corrupt or unreadable', 1)
    }
    let integrity

    try {
      integrity = db.prepare('PRAGMA integrity_check').get()
    }
    catch (err) {
      if (isBusyError(err))
        throw new ProfileError('legacy ' + label + ' is busy; close other writers and retry', 1)
      throw new ProfileError('legacy ' + label + ' is corrupt or unreadable', 1)
    }
    if (integrity == null || integrity.integrity_check !== 'ok')
      throw new ProfileError('legacy ' + label + ' failed integrity check', 1)
    let tableRows

    try {
      tableRows = db.prepare("SELECT name, sql FROM sqlite_master WHERE type = 'table' ORDER BY name").all()
    }
    catch {
      throw new ProfileError('legacy ' + label + ' schema is unreadable', 1)
    }
    const tables = new Set(tableRows.map(row => row.name))
    const required = scope == 'global' ? [ 'meta', 'opt' ] : [ 'meta', 'opt' ]

    for (const name of required)
      if (tables.has(name) == 0)
        throw new ProfileError('legacy ' + label + ' schema is missing required tables', 1)
    const meta = {}

    try {
      for (const row of db.prepare('SELECT key, value FROM meta').all()) {
        if (typeof row.key != 'string' || typeof row.value != 'string'
            || row.key.length == 0 || row.key.length > 256 || row.key.includes('\0'))
          throw new ProfileError('legacy ' + label + ' contains invalid metadata', 1)
        meta[row.key] = row.value
      }
    }
    catch (err) {
      if (err instanceof ProfileError)
        throw err
      throw new ProfileError('legacy ' + label + ' metadata is unreadable', 1)
    }
    if (String(meta.schema_version || '') != String(SCHEMA_VERSION))
      throw new ProfileError('legacy ' + label + ' has unsupported schema version', 1)
    if (scope == 'global') {
      if (meta.scope !== 'global')
        throw new ProfileError('legacy global option store has invalid scope metadata', 1)
    }
    else if (Object.hasOwn(meta, 'profile_name') && meta.profile_name !== profileName) {
      throw new ProfileError('legacy profile database belongs to a different profile', 1)
    }
    const readValueMap = (table) => {
      const out = {}

      if (tables.has(table) == 0)
        return out
      let rows

      try {
        rows = db.prepare('SELECT key, value FROM ' + table + ' ORDER BY key').all()
      }
      catch {
        throw new ProfileError('legacy ' + label + ' ' + table + ' table is unreadable', 1)
      }
      for (const row of rows) {
        if (typeof row.key != 'string' || row.key.length == 0 || row.key.length > 256
            || row.key.includes('\0'))
          throw new ProfileError('legacy ' + label + ' contains invalid keys', 1)
        out[row.key] = decodeLegacyJson(row.value, scope)
      }
      return out
    }
    const opt = readValueMap('opt')
    const state = scope == 'profile' ? readValueMap('state') : undefined
    let window = null

    if (scope == 'profile' && tables.has('window')) {
      let row

      try {
        row = db.prepare('SELECT width, height, maximized, fullscreen, bounds FROM window WHERE id = 1').get()
      }
      catch {
        throw new ProfileError('legacy profile database window table is unreadable', 1)
      }
      if (row !== undefined) {
        const input = {
          width: Number(row.width),
          height: Number(row.height),
          maximized: Number(row.maximized) == 1,
          fullscreen: Number(row.fullscreen) == 1,
        }

        if (row.bounds !== null && row.bounds !== undefined)
          input.bounds = decodeLegacyJson(row.bounds, scope)
        try {
          window = validateWindowState(input)
        }
        catch {
          throw new ProfileError('legacy profile database window state is invalid', 1)
        }
      }
    }
    const core = new Set([ 'meta', 'opt', 'state', 'window' ])
    const extraTables = {}

    for (const row of tableRows) {
      const name = row.name

      if (typeof name != 'string' || name.startsWith('sqlite_') || core.has(name))
        continue
      if (name.length == 0 || name.length > 128 || /[\u0000-\u001f\u007f]/.test(name))
        throw new ProfileError('legacy ' + label + ' contains unsupported table names', 1)
      let columns = []
      let rows = []

      try {
        columns = db.prepare('PRAGMA table_info(' + quoteIdent(name) + ')').all()
          .map(col => col.name).filter(col => typeof col == 'string')
        rows = db.prepare('SELECT * FROM ' + quoteIdent(name)).all().map(sqliteValueToJson)
      }
      catch {
        throw new ProfileError('legacy ' + label + ' contains unreadable tables', 1)
      }
      extraTables[name] = {
        sql: typeof row.sql == 'string' ? row.sql : '',
        columns,
        rows,
      }
    }
    // Preserve unexpected extra columns on core tables instead of dropping them.
    const coreExtra = {}
    const coreColumns = {
      meta: [ 'key', 'value' ],
      opt: [ 'key', 'value' ],
      state: [ 'key', 'value' ],
      window: [ 'id', 'width', 'height', 'maximized', 'fullscreen', 'bounds' ],
    }

    for (const table of [ 'meta', 'opt', 'state', 'window' ]) {
      if (tables.has(table) == 0)
        continue
      let names = []

      try {
        names = db.prepare('PRAGMA table_info(' + quoteIdent(table) + ')').all()
          .map(col => col.name).filter(col => typeof col == 'string')
      }
      catch {
        throw new ProfileError('legacy ' + label + ' table metadata is unreadable', 1)
      }
      const unknown = names.filter(name => coreColumns[table].includes(name) == 0)

      if (unknown.length > 0) {
        let rows = []

        try {
          rows = db.prepare('SELECT * FROM ' + quoteIdent(table)).all().map(sqliteValueToJson)
        }
        catch {
          throw new ProfileError('legacy ' + label + ' extra table columns are unreadable', 1)
        }
        coreExtra[table] = { columns: names, rows }
      }
    }
    const legacy = {}

    if (Object.keys(extraTables).length > 0) {
      legacy.source = 'sqlite'
      legacy.tables = extraTables
    }
    if (Object.keys(coreExtra).length > 0) {
      legacy.source = 'sqlite'
      legacy.core_extra = coreExtra
    }
    return { meta, opt, state, window, legacy }
  }
  catch (err) {
    if (err instanceof ProfileError)
      throw err
    if (isBusyError(err))
      throw new ProfileError('legacy ' + label + ' is busy; close other writers and retry', 1)
    throw new ProfileError('legacy ' + label + ' is corrupt or unreadable', 1)
  }
  finally {
    if (db != null) {
      try {
        db.close()
      }
      catch {
      }
    }
  }
}

function migrationBackupName
(legacyPath) {
  return legacyPath + LEGACY_BACKUP_SUFFIX
}

function lstatMaybe
(path) {
  try {
    return Fs.lstatSync(path)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return null
    throw new ProfileError('cannot inspect legacy store', 1)
  }
}

function migrateStore
({ scope, profileName, storePath, legacyPath, label }) {
  const dir = Path.dirname(storePath)
  let dirStat = null

  try {
    dirStat = Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return { status: 'absent', scope, ...(scope === 'profile' ? { profile: profileName } : {}), path: storePath, legacy: legacyPath }
    throw new ProfileError('cannot inspect legacy store directory', 1)
  }
  if (dirStat == null)
    return { status: 'absent', scope, ...(scope === 'profile' ? { profile: profileName } : {}), path: storePath, legacy: legacyPath }
  const legacyRaw = lstatMaybe(legacyPath)
  const storeRaw = lstatMaybe(storePath)

  if (legacyRaw == null && storeRaw == null)
    return { status: 'absent', scope, ...(scope === 'profile' ? { profile: profileName } : {}), path: storePath, legacy: legacyPath }
  if (validateLegacyDir(dir, scope) == false)
    return { status: 'absent', scope, ...(scope === 'profile' ? { profile: profileName } : {}), path: storePath, legacy: legacyPath }
  // A valid existing JSON store wins and is never rewritten (idempotent).
  const existing = readStoreDocument(storePath, scope, profileName)

  if (existing != null) {
    return {
      status: 'already_migrated',
      scope,
      ...(scope === 'profile' ? { profile: profileName } : {}),
      path: storePath,
      legacy: legacyPath,
      backup: Fs.existsSync(migrationBackupName(legacyPath)) ? migrationBackupName(legacyPath) : null,
      counts: {
        opt: Object.keys(existing.opt).length,
        state: existing.scope == 'profile' ? Object.keys(existing.state).length : 0,
        window: existing.scope == 'profile' && existing.window != null,
      },
    }
  }
  const legacyStat = validateLegacyFile(legacyPath, scope, label)

  if (legacyStat == null)
    return { status: 'absent', scope, ...(scope === 'profile' ? { profile: profileName } : {}), path: storePath, legacy: legacyPath }
  let result

  result = withStoreLock(storePath, () => {
    const insideExisting = readStoreDocument(storePath, scope, profileName)

    if (insideExisting != null) {
      return {
        status: 'already_migrated',
        scope,
        ...(scope === 'profile' ? { profile: profileName } : {}),
        path: storePath,
        legacy: legacyPath,
        backup: Fs.existsSync(migrationBackupName(legacyPath)) ? migrationBackupName(legacyPath) : null,
        counts: {
          opt: Object.keys(insideExisting.opt).length,
          state: insideExisting.scope == 'profile' ? Object.keys(insideExisting.state).length : 0,
          window: insideExisting.scope == 'profile' && insideExisting.window != null,
        },
      }
    }
    validateLegacyFile(legacyPath, scope, label)
    assertNoSidecars(dir, scope)
    const raw = readLegacyDatabase(legacyPath, scope, profileName)
    const meta = { ...raw.meta, schema_version: String(SCHEMA_VERSION) }
    let doc

    if (scope == 'global') {
      meta.scope = 'global'
      doc = {
        schema: STORE_SCHEMA,
        scope: 'global',
        meta,
        opt: raw.opt,
      }
      if (raw.legacy != null && Object.keys(raw.legacy).length > 0)
        doc.legacy = raw.legacy
    }
    else {
      meta.profile_name = profileName
      doc = {
        schema: STORE_SCHEMA,
        scope: 'profile',
        profile: profileName,
        meta,
        opt: raw.opt,
        state: raw.state || {},
        window: raw.window,
      }
      if (raw.legacy != null && Object.keys(raw.legacy).length > 0)
        doc.legacy = raw.legacy
    }
    try {
      serializeStoreDocument(doc, { scope, profile: profileName })
    }
    catch (err) {
      if (err instanceof ProfileError)
        throw new ProfileError('legacy ' + label + ' contains data outside store bounds', 1)
      throw new ProfileError('legacy ' + label + ' could not be converted safely', 1)
    }
    const backupPath = migrationBackupName(legacyPath)
    let backupExists = false

    try {
      Fs.lstatSync(backupPath)
      backupExists = true
    }
    catch {
    }
    if (backupExists)
      throw new ProfileError('legacy backup path already exists; refusing to overwrite', 1)
    // Final safety check before atomic switch.
    assertNoSidecars(dir, scope)
    atomicWriteStoreDocument(storePath, doc, scope, profileName)
    try {
      Fs.renameSync(legacyPath, backupPath)
      fsyncStoreDir(dir)
    }
    catch {
      try {
        Fs.unlinkSync(storePath)
        fsyncStoreDir(dir)
      }
      catch {
      }
      throw new ProfileError('cannot back up legacy ' + label + '; migration rolled back', 1)
    }
    return {
      status: 'migrated',
      scope,
      ...(scope === 'profile' ? { profile: profileName } : {}),
      path: storePath,
      legacy: legacyPath,
      backup: backupPath,
      counts: {
        opt: Object.keys(doc.opt).length,
        state: scope == 'profile' ? Object.keys(doc.state).length : 0,
        window: scope == 'profile' ? doc.window != null : false,
        legacy_tables: raw.legacy != null && raw.legacy.tables != null
                       ? Object.keys(raw.legacy.tables).length : 0,
      },
    }
  })
  return result
}

export function migrateProfileStore
(options = {}) {
  const name = validateProfileName(options.name === undefined ? PROFILE_DEFAULT : options.name)
  const dir = options.dir !== undefined
    ? resolveProfileDir({ ...options, name, dir: options.dir })
    : resolveProfileDir({ ...options, name })
  return migrateStore({
    scope: 'profile',
    profileName: name,
    storePath: Path.join(dir, PROFILE_STORE_FILENAME),
    legacyPath: Path.join(dir, LEGACY_PROFILE_FILENAME),
    label: 'profile database',
  })
}

export function migrateProfileDir
(dir, name = PROFILE_DEFAULT) {
  const profile = validateProfileName(name)
  const resolved = resolveProfileDir({ name: profile, dir })

  return migrateStore({
    scope: 'profile',
    profileName: profile,
    storePath: Path.join(resolved, PROFILE_STORE_FILENAME),
    legacyPath: Path.join(resolved, LEGACY_PROFILE_FILENAME),
    label: 'profile database',
  })
}

export function migrateGlobalStore
(options = {}) {
  const storePath = globalPath(options)
  const legacyPath = globalLegacyPath(options)

  return migrateStore({
    scope: 'global',
    profileName: undefined,
    storePath,
    legacyPath,
    label: 'global option store',
  })
}

function migrateAll
(options = {}) {
  const results = []
  const root = profileRoot(options)
  let names = []

  try {
    names = Fs.readdirSync(root)
  }
  catch (err) {
    if (!err || err.code != 'ENOENT')
      throw new ProfileError('cannot read profile root', 1)
  }
  names = names.filter(name => /^[A-Z][a-z]+$/.test(name)).sort()
  for (const name of names) {
    let st = null

    try {
      st = Fs.lstatSync(Path.join(root, name))
    }
    catch (err) {
      if (err && err.code == 'ENOENT')
        continue
      throw new ProfileError('cannot inspect profile directory', 1)
    }
    if (st == null || st.isSymbolicLink() || st.isDirectory() == 0)
      continue
    const dir = Path.join(root, name)

    results.push(migrateProfileDir(dir, name))
  }
  results.push(migrateGlobalStore(options))
  return results
}

function formatLine
(result) {
  if (result.scope == 'global') {
    if (result.status == 'migrated')
      return 'migrated global store -> ' + result.path + ' (backup ' + result.backup + ')'
    if (result.status == 'already_migrated')
      return 'global store already migrated: ' + result.path
    return 'global store absent (no global.db found)'
  }
  if (result.status == 'migrated')
    return 'migrated profile ' + result.profile + ' -> ' + result.path + ' (backup ' + result.backup + ')'
  if (result.status == 'already_migrated')
    return 'profile ' + result.profile + ' already migrated: ' + result.path
  return 'profile ' + result.profile + ' absent (no legacy profile.db found)'
}

export function runMigrationCLI
(options = {}) {
  const common = {
    env: options.env,
    home: options.home,
    xdgConfigHome: options.xdgConfigHome,
  }
  let results

  if (options.mode == 'global')
    results = [ migrateGlobalStore(common) ]
  else if (options.mode == 'profile')
    results = [ migrateProfileStore({ ...common, name: options.name }) ]
  else if (options.mode == 'profile-dir')
    results = [ migrateProfileDir(options.dir, options.name) ]
  else
    results = migrateAll(common)
  const lines = results.map(formatLine)

  if (options.json) {
    const summary = { ok: true, results }
    return { json: summary, lines, exitCode: 0 }
  }
  return { json: null, lines, exitCode: 0 }
}

function migrateUsage
() {
  return [
    'usage: trich-profile-migrate [--json] [--global | --profile NAME | --profile-dir DIR]',
    '',
    'Losslessly migrate legacy SQLite profile.db/global.db to profile.json/global.json.',
    'Default migrates all profiles under the profile root plus the global store.',
    'Legacy database files are renamed to *.db.bak; reruns are idempotent.',
    ''
  ].join('\n')
}

async function cliMain
(argv = Process.argv.slice(2)) {
  try {
    const opts = { mode: 'all', json: false, name: undefined, dir: undefined }
    let global = false
    let profile = false
    for (let i = 0; i < argv.length; i++) {
      const arg = argv[i]
      if (arg == '--json') {
        opts.json = true
        continue
      }
      if (arg == '--global') {
        global = true
        continue
      }
      if (arg == '--all') {
        continue
      }
      if (arg == '--help' || arg == '-h') {
        Process.stdout.write(migrateUsage())
        return 0
      }
      const valueOf = (name) => {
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
      let value = valueOf('--profile')
      if (value !== undefined) {
        profile = true
        opts.name = value
        continue
      }
      value = valueOf('--profile-dir')
      if (value !== undefined) {
        profile = true
        opts.dir = value
        continue
      }
      throw new ProfileError('unknown option (try --help)', 2)
    }
    if (global && profile)
      throw new ProfileError('--global cannot be combined with --profile or --profile-dir', 2)
    if (global)
      opts.mode = 'global'
    else if (profile)
      opts.mode = opts.dir !== undefined ? 'profile-dir' : 'profile'
    if (opts.mode == 'profile' && opts.name === undefined)
      opts.name = 'Main'
    const result = runMigrationCLI(opts)

    if (opts.json)
      Process.stdout.write(JSON.stringify(result.json) + '\n')
    else
      for (const line of result.lines)
        Process.stdout.write(line + '\n')
    return result.exitCode
  }
  catch (err) {
    if (err instanceof ProfileError) {
      Process.stderr.write('trich-profile-migrate: ' + err.message + '\n')
      return err.code == 2 ? 2 : 1
    }
    Process.stderr.write('trich-profile-migrate: runtime error\n')
    return 1
  }
}

if (Process.argv[1] && Path.resolve(Process.argv[1]) == fileURLToPath(import.meta.url)) {
  const code = await cliMain()

  Process.exit(code)
}
