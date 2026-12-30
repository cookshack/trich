#!/usr/bin/env node

// Native profile init config extractor. Loads a profile's declarative
// init.json (schema trich-init-input/v1) without evaluating JS and emits a
// deterministic trich-init/v1 JSON config. Read-only: never creates profile
// dirs/db or writes files, never reads secrets/auth files.

import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'

export const SCHEMA = 'trich-init/v1'
export const INPUT_SCHEMA = 'trich-init-input/v1'
export const PROFILE_DEFAULT = 'Main'
export const DECLARATIVE_INIT_FILE = 'init.json'
export const GLOBAL_INIT_WARNING_CODE = 'global_init_invalid'

const PROFILE_NAME_PATTERN = /^[A-Z][a-z]+$/
const OPTION_NAME_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/
const NAMED_KEY_PATTERN = /^(?:F(?:[1-9]|1[0-9]|2[0-4])|SPC|SPACE|RET|ENTER|TAB|ESC|DEL|BS|BACKSPACE|UP|DOWN|LEFT|RIGHT|HOME|END|PAGEUP|PAGEDOWN|INSERT|INS)$/
const MAX_NAME_LENGTH = 128
const MAX_KEY_LENGTH = 128
const MAX_PATH_LENGTH = 4096
const MAX_KEY_TOKENS = 16
const MAX_INIT_INPUT_BYTES = 1024 * 1024
const MAX_SECTION_ENTRIES = 1024
const MAX_OPTION_DEPTH = 64
const MAX_BINDING_SURFACES = 16
const BINDING_SURFACES = new Set([
  'about', 'ascii', 'buffers', 'calendar', 'code', 'code-sessions', 'core',
  'describe', 'describe-bindings', 'describe-command', 'describe-key', 'dir',
  'docker', 'docker-details', 'editable', 'global', 'man', 'markdown',
  'messages', 'options', 'output', 'processes', 'samples', 'search',
  'test-buf', 'vc'
])

export class InitError extends Error
{
  constructor(code, message, exitCode = 2)
  {
    super(message)
    this.name = 'InitError'
    this.code = code
    this.exitCode = exitCode
  }
}

function hasControl
(value) {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)

    if (code < 0x20 || code == 0x7f)
      return true
  }
  return false
}

function compareStrings
(a, b) {
  if (a < b)
    return -1
  if (a > b)
    return 1
  return 0
}

export function validateProfileName
(name) {
  if (typeof name != 'string' || PROFILE_NAME_PATTERN.test(name) == 0)
    throw new InitError('invalid_profile', 'profile name must match ^[A-Z][a-z]+$', 2)
  return name
}

function homeDir
(env = Process.env) {
  if (typeof env.HOME == 'string' && env.HOME.length > 0)
    return env.HOME
  return Os.homedir()
}

export function profileRoot
(options = {}) {
  const env = options.env || Process.env
  const home = options.home || homeDir(env)
  let xdg = options.xdgConfigHome

  if (xdg === undefined)
    xdg = env.XDG_CONFIG_HOME
  let base

  if (typeof xdg == 'string' && xdg.length > 0)
    base = xdg
  else
    base = Path.join(home, '.config')
  return Path.join(base, 'trich', 'profile')
}

export function profilePath
(name, options = {}) {
  validateProfileName(name)
  return Path.join(profileRoot(options), name)
}

// Optional global declarative init file shared by every profile:
// ${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json. It is read-only
// and layered below profile options/init; absent is silent.
export function globalInitPath
(options = {}) {
  const env = options.env || Process.env
  const home = options.home || homeDir(env)
  let xdg = options.xdgConfigHome

  if (xdg === undefined)
    xdg = env.XDG_CONFIG_HOME
  let base

  if (typeof xdg == 'string' && xdg.length > 0)
    base = xdg
  else
    base = Path.join(home, '.config')
  return Path.join(base, 'trich', DECLARATIVE_INIT_FILE)
}

export function resolveProfileDir
(options = {}) {
  const name = validateProfileName(options.name === undefined ? PROFILE_DEFAULT : options.name)
  const env = options.env || Process.env
  let dir = options.dir

  if (dir === undefined && typeof env.TRICH_NATIVE_PROFILE_DIR == 'string' && env.TRICH_NATIVE_PROFILE_DIR.length > 0)
    dir = env.TRICH_NATIVE_PROFILE_DIR
  if (dir === undefined) {
    const defaultDir = profilePath(name, { env, home: options.home, xdgConfigHome: options.xdgConfigHome })

    if (hasControl(defaultDir))
      throw new InitError('invalid_profile_dir', 'invalid profile directory', 2)
    return defaultDir
  }
  if (typeof dir != 'string' || dir.length == 0 || hasControl(dir))
    throw new InitError('invalid_profile_dir', 'invalid profile directory', 2)
  return Path.resolve(dir)
}

function resolveInitFile
(profileDir, initOverride) {
  if (initOverride !== undefined) {
    if (typeof initOverride != 'string' || initOverride.length == 0 || hasControl(initOverride))
      throw new InitError('invalid_init_path', 'invalid init file path', 2)
    return Path.resolve(initOverride)
  }
  return Path.resolve(Path.join(profileDir, DECLARATIVE_INIT_FILE))
}

function inspectProfileDir
(dir) {
  let stat

  try {
    stat = Fs.lstatSync(dir)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return 'missing'
    throw new InitError('invalid_profile_dir', 'cannot inspect profile directory', 2)
  }
  if (stat.isSymbolicLink())
    throw new InitError('invalid_profile_dir', 'profile directory must not be a symlink', 2)
  if (stat.isDirectory() == 0)
    throw new InitError('invalid_profile_dir', 'profile directory must be a directory', 2)
  if (typeof Process.getuid == 'function' && stat.uid != Process.getuid())
    throw new InitError('invalid_profile_dir', 'profile directory is not owned by the current user', 2)
  if ((stat.mode & 0o022) != 0)
    throw new InitError('invalid_profile_dir', 'profile directory is group/other writable', 2)
  return 'dir'
}

function inspectInitFile
(file) {
  let stat

  try {
    stat = Fs.lstatSync(file)
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return { missing: true }
    throw new InitError('invalid_init_file', 'cannot inspect init file', 2)
  }
  if (stat.isSymbolicLink())
    throw new InitError('init_symlink', 'init file must not be a symlink', 2)
  if (stat.isFile() == 0)
    throw new InitError('init_not_regular', 'init file must be a regular file', 2)
  if (typeof Process.getuid == 'function' && stat.uid != Process.getuid())
    throw new InitError('init_not_owned', 'init file is not owned by the current user', 2)
  if ((stat.mode & 0o022) != 0)
    throw new InitError('init_unsafe_permissions', 'init file is group/other writable', 2)
  return { missing: false }
}

function normalizeLexical
(absPath) {
  const out = []
  const segs = absPath.split('/')

  for (const seg of segs) {
    if (seg.length == 0 || seg == '.')
      continue
    if (seg == '..') {
      if (out.length > 0)
        out.pop()
      continue
    }
    out.push(seg)
  }
  if (out.length == 0)
    return '/'
  return '/' + out.join('/')
}

function expandPath
(raw, home, kind) {
  const code = kind == 'root' ? 'invalid_root' : 'invalid_path'

  if (typeof raw != 'string' || raw.length == 0 || raw.length > MAX_PATH_LENGTH || hasControl(raw))
    throw new InitError(code, 'invalid path', 2)
  const dirIntent = raw.endsWith('/') || raw == '~' || raw == ':' || raw == 'home:'
  const homeClean = home.endsWith('/') ? home.slice(0, -1) : home
  let expanded

  if (raw == '~' || raw == ':' || raw == 'home:')
    expanded = homeClean
  else if (raw.startsWith('~/'))
    expanded = homeClean + '/' + raw.slice(2)
  else if (raw.startsWith('~'))
    throw new InitError(code, 'invalid path', 2)
  else if (raw.startsWith('home:'))
    expanded = homeClean + '/' + raw.slice(5)
  else if (raw.startsWith(':'))
    expanded = homeClean + '/' + raw.slice(1)
  else if (raw.startsWith('/'))
    expanded = raw
  else
    throw new InitError(code, 'invalid path', 2)
  if (expanded.startsWith('/') == 0)
    throw new InitError(code, 'invalid path', 2)
  const lexical = normalizeLexical(expanded)

  if (lexical == '/')
    throw new InitError(code, 'invalid path', 2)
  return { raw, lexical, dirIntent }
}

function resolveTarget
(raw, home, kind) {
  const code = kind == 'root' ? 'invalid_root' : 'invalid_path'
  const expanded = expandPath(raw, home, kind)
  let resolved = expanded.lexical
  let missing = false
  let isDir = false

  try {
    resolved = Fs.realpathSync(expanded.lexical)
    isDir = Fs.statSync(resolved).isDirectory()
  }
  catch (err) {
    if (err && (err.code == 'ENOENT' || err.code == 'ENOTDIR'))
      missing = true
    else
      throw new InitError(code, 'cannot inspect path', 2)
  }
  if (resolved == '/')
    throw new InitError(code, 'invalid path', 2)
  return { raw, resolved, isDir, dirIntent: expanded.dirIntent, missing }
}

function deriveRoot
(target, kind) {
  if (kind == 'root') {
    if (target.missing == 0 && target.isDir == 0)
      throw new InitError('invalid_root', 'root path must be a directory', 2)
    return target.resolved
  }
  if (target.isDir || target.dirIntent)
    return target.resolved
  const parent = Path.posix.dirname(target.resolved)

  if (parent == '/')
    throw new InitError('invalid_path', 'path root would be filesystem root', 2)
  return parent
}

function validateCommandName
(name) {
  if (typeof name != 'string' || name.length == 0 || name.length > MAX_NAME_LENGTH || name.trim() != name || hasControl(name))
    throw new InitError('invalid_command', 'invalid command name', 2)
  return name
}

function validatePlaceName
(name) {
  if (typeof name != 'string' || name.length == 0 || name.length > MAX_NAME_LENGTH || name.trim() != name || hasControl(name))
    throw new InitError('invalid_place', 'invalid place name', 2)
  return name
}

function validateOptionName
(name) {
  if (typeof name != 'string' || name.length == 0 || name.length > MAX_NAME_LENGTH || OPTION_NAME_PATTERN.test(name) == 0)
    throw new InitError('invalid_option_name', 'invalid option name', 2)
  return name
}

function validateKeyToken
(token) {
  let rest = token

  while (rest.length > 2 && (rest.startsWith('C-') || rest.startsWith('A-')))
    rest = rest.slice(2)
  if (NAMED_KEY_PATTERN.test(rest))
    return
  if (rest.length == 1) {
    const code = rest.charCodeAt(0)

    if (code >= 0x21 && code <= 0x7e)
      return
  }
  throw new InitError('invalid_key', 'invalid key sequence', 2)
}

function validateKey
(key) {
  if (typeof key != 'string' || key.length == 0 || key.length > MAX_KEY_LENGTH || hasControl(key))
    throw new InitError('invalid_key', 'invalid key sequence', 2)
  for (let i = 0; i < key.length; i++) {
    const code = key.charCodeAt(i)

    if (code < 0x20 || code > 0x7e)
      throw new InitError('invalid_key', 'invalid key sequence', 2)
  }
  const trimmed = key.trim()

  if (trimmed.length == 0)
    throw new InitError('invalid_key', 'invalid key sequence', 2)
  const tokens = trimmed.split(/ +/)

  if (tokens.length == 0 || tokens.length > MAX_KEY_TOKENS)
    throw new InitError('invalid_key', 'invalid key sequence', 2)
  for (const token of tokens)
    validateKeyToken(token)
  return tokens.join(' ')
}

function validateBindingSurfaces
(surfaces) {
  if (Array.isArray(surfaces) == 0 || surfaces.length == 0 || surfaces.length > MAX_BINDING_SURFACES)
    throw new InitError('invalid_surfaces', 'invalid binding surfaces', 2)
  const out = new Set()

  for (const surface of surfaces) {
    if (typeof surface != 'string' || BINDING_SURFACES.has(surface) == false)
      throw new InitError('invalid_surfaces', 'invalid binding surfaces', 2)
    out.add(surface)
  }
  return [ ...out ].sort(compareStrings)
}

function cloneJsonValue
(value, stack, depth = 0, maxDepth = 0) {
  if (value === null)
    return null
  const type = typeof value

  if (type == 'string' || type == 'boolean')
    return value
  if (type == 'number') {
    if (Number.isFinite(value) == 0)
      throw new InitError('invalid_option_value', 'option value must be a finite number', 2)
    if (value === 0)
      return 0
    return value
  }
  if (type != 'object')
    throw new InitError('invalid_option_value', 'option value is not JSON-serializable', 2)
  if (maxDepth > 0 && depth > maxDepth)
    throw new InitError('invalid_option_value', 'option value exceeds nesting limit', 2)
  if (stack.has(value))
    throw new InitError('invalid_option_value', 'option value contains a cycle', 2)
  stack.add(value)
  try {
    if (Array.isArray(value)) {
      const out = []

      for (let i = 0; i < value.length; i++) {
        if (Object.hasOwn(value, i) == 0)
          throw new InitError('invalid_option_value', 'option value is not JSON-serializable', 2)
        out.push(cloneJsonValue(value[i], stack, depth + 1, maxDepth))
      }
      return out
    }
    const proto = Object.getPrototypeOf(value)

    if (proto !== Object.prototype && proto !== null)
      throw new InitError('invalid_option_value', 'option value is not JSON-serializable', 2)
    if (Object.getOwnPropertySymbols(value).length > 0)
      throw new InitError('invalid_option_value', 'option value is not JSON-serializable', 2)
    const out = {}

    for (const key of Object.keys(value)) {
      Object.defineProperty(out, key, {
        value: cloneJsonValue(value[key], stack, depth + 1, maxDepth),
        enumerable: true,
        writable: true,
        configurable: true
      })
    }
    return out
  }
  finally {
    stack.delete(value)
  }
}

function cloneOption
(value, maxDepth = 0) {
  try {
    return cloneJsonValue(value, new Set(), 0, maxDepth)
  }
  catch (err) {
    if (err instanceof InitError)
      throw err
    throw new InitError('invalid_option_value', 'option value is not JSON-serializable', 2)
  }
}

function createCollector
(home) {
  const options = new Map()
  const commands = new Map()
  const commandRoots = new Map()
  const commandMissing = new Map()
  const bindings = new Map()
  const places = new Map()
  const placeRoots = new Map()
  const placeMissing = new Map()
  const explicitRoots = new Map()

  function addOption
  (name, value) {
    validateOptionName(name)
    options.set(name, cloneOption(value, MAX_OPTION_DEPTH))
  }

  function addBinding
  (key, command, surfaces = null) {
    const normKey = validateKey(key)

    validateCommandName(command)
    const entry = { command }
    if (surfaces != null)
      entry.surfaces = surfaces
    bindings.set(normKey, entry)
  }

  function registerGo
  (key, name, rawPath) {
    const normKey = validateKey(key)

    validateCommandName(name)
    const target = resolveTarget(rawPath, home, 'path')
    const root = deriveRoot(target, 'path')
    const command = {
      name,
      kind: 'go',
      key: normKey,
      description: 'Open ' + rawPath,
      path: rawPath,
      resolved_path: target.resolved,
      place: false
    }

    commands.set(name, command)
    commandRoots.set(name, root)
    commandMissing.set(name, target.missing)
    bindings.set(normKey, { command: name })
  }

  function registerPlace
  (name, rawPath, keyProvided, key) {
    validatePlaceName(name)
    let normKey = null
    let commandName = null

    if (keyProvided) {
      normKey = validateKey(key)
      commandName = validateCommandName('go ' + name.toLowerCase())
    }
    const target = resolveTarget(rawPath, home, 'path')
    const root = deriveRoot(target, 'path')

    if (keyProvided) {
      const command = {
        name: commandName,
        kind: 'go',
        key: normKey,
        description: 'Open ' + rawPath,
        path: rawPath,
        resolved_path: target.resolved,
        place: true
      }

      commands.set(commandName, command)
      commandRoots.set(commandName, root)
      commandMissing.set(commandName, target.missing)
      bindings.set(normKey, { command: commandName })
    }
    places.set(name, { name, path: rawPath, resolved_path: target.resolved })
    placeRoots.set(name, root)
    placeMissing.set(name, target.missing)
  }

  function addRoot
  (rawPath) {
    const target = resolveTarget(rawPath, home, 'root')
    const root = deriveRoot(target, 'root')
    const wasMissing = explicitRoots.get(root)

    explicitRoots.set(root, target.missing || wasMissing === true)
  }

  function addOpenCommand
  (name, rawPath) {
    validateCommandName(name)
    const target = resolveTarget(rawPath, home, 'path')
    const root = deriveRoot(target, 'path')
    const command = {
      name,
      kind: 'go',
      key: null,
      description: 'Open ' + rawPath,
      path: rawPath,
      resolved_path: target.resolved,
      place: false
    }

    commands.set(name, command)
    commandRoots.set(name, root)
    commandMissing.set(name, target.missing)
  }

  function finalize
  (meta) {
    const optsObj = {}

    for (const key of [ ...options.keys() ].sort(compareStrings))
      optsObj[key] = options.get(key)
    const commandList = [ ...commands.values() ].sort((a, b) => compareStrings(a.name, b.name))
    const bindingList = [ ...bindings.entries() ].map(([ key, binding ]) => {
      const entry = { key, command: binding.command }

      if (binding.surfaces != null)
        entry.surfaces = binding.surfaces.slice()
      return entry
    }).sort((a, b) => compareStrings(a.key, b.key))
    const placeList = [ ...places.values() ].sort((a, b) => compareStrings(a.name, b.name))
    const rootSet = new Set(explicitRoots.keys())
    let pathMissing = false

    for (const [ root, missing ] of explicitRoots) {
      if (missing)
        pathMissing = true
    }
    for (const [ name, root ] of commandRoots) {
      if (commands.has(name)) {
        rootSet.add(root)
        if (commandMissing.get(name) === true)
          pathMissing = true
      }
    }
    for (const [ name, root ] of placeRoots) {
      if (places.has(name)) {
        rootSet.add(root)
        if (placeMissing.get(name) === true)
          pathMissing = true
      }
    }
    const warnings = pathMissing ? [ { code: 'path_missing' } ] : []
    const roots = [ ...rootSet ].sort(compareStrings)

    return {
      schema: SCHEMA,
      profile: meta.profile,
      init_file: meta.initFile,
      options: optsObj,
      commands: commandList,
      bindings: bindingList,
      places: placeList,
      roots,
      warnings
    }
  }

  return { addOption, addBinding, registerGo, registerPlace, addOpenCommand, addRoot, finalize }
}

function isPlainObject
(value) {
  if (value === null || typeof value != 'object' || Array.isArray(value))
    return false
  const proto = Object.getPrototypeOf(value)

  return proto === Object.prototype || proto === null
}

function readDeclarativeSection
(raw, field, required, optional = []) {
  const value = raw[field]

  if (value === undefined)
    return []
  if (Array.isArray(value) == 0)
    throw new InitError('invalid_init_config', 'init config ' + field + ' must be an array', 2)
  if (value.length > MAX_SECTION_ENTRIES)
    throw new InitError('init_config_too_large', 'init config has too many entries', 2)
  const allowed = new Set([ ...required, ...optional ])
  const out = []

  for (const item of value) {
    if (isPlainObject(item) == false)
      throw new InitError('invalid_init_config', 'init config ' + field + ' entries must be objects', 2)
    for (const key of Object.keys(item)) {
      if (allowed.has(key) == false)
        throw new InitError('invalid_init_field', 'unknown field in init config entry', 2)
    }
    for (const key of required) {
      if (Object.hasOwn(item, key) == false)
        throw new InitError('invalid_init_field', 'missing field in init config entry', 2)
    }
    out.push(item)
  }
  return out
}

function readDeclarativeSource
(file) {
  const nofollow = Fs.constants.O_NOFOLLOW || 0
  let fd

  try {
    fd = Fs.openSync(file, Fs.constants.O_RDONLY | nofollow)
  }
  catch (err) {
    if (err && err.code == 'ELOOP')
      throw new InitError('init_symlink', 'init file must not be a symlink', 2)
    throw new InitError('invalid_init_file', 'cannot inspect init file', 2)
  }
  try {
    const stat = Fs.fstatSync(fd)

    if (stat.isSymbolicLink())
      throw new InitError('init_symlink', 'init file must not be a symlink', 2)
    if (stat.isFile() == 0)
      throw new InitError('init_not_regular', 'init file must be a regular file', 2)
    if (typeof Process.getuid == 'function' && stat.uid != Process.getuid())
      throw new InitError('init_not_owned', 'init file is not owned by the current user', 2)
    if ((stat.mode & 0o022) != 0)
      throw new InitError('init_unsafe_permissions', 'init file is group/other writable', 2)
    if (stat.size > MAX_INIT_INPUT_BYTES)
      throw new InitError('init_file_too_large', 'init file exceeds size limit', 2)
    let buffer

    try {
      buffer = Fs.readFileSync(fd)
    }
    catch {
      throw new InitError('invalid_init_file', 'cannot read init file', 2)
    }
    if (buffer.length > MAX_INIT_INPUT_BYTES)
      throw new InitError('init_file_too_large', 'init file exceeds size limit', 2)
    try {
      return JSON.parse(buffer.toString('utf8'))
    }
    catch {
      throw new InitError('invalid_init_json', 'init file is not valid JSON', 2)
    }
  }
  finally {
    try {
      Fs.closeSync(fd)
    }
    catch {
      // Ignore close failures after the read result/error is decided.
    }
  }
}

function evaluateDeclarative
(raw, profile, initFile, home) {
  if (isPlainObject(raw) == false)
    throw new InitError('invalid_init_config', 'init config must be a JSON object', 2)
  if (raw.schema !== INPUT_SCHEMA)
    throw new InitError('invalid_init_schema', 'init config schema must be ' + INPUT_SCHEMA, 2)
  const allowedTop = new Set([ 'schema', 'options', 'go', 'bindings', 'places', 'commands', 'roots' ])

  for (const key of Object.keys(raw)) {
    if (allowedTop.has(key) == false)
      throw new InitError('invalid_init_field', 'unknown field in init config', 2)
  }
  const rawOptions = raw.options === undefined ? {} : raw.options

  if (isPlainObject(rawOptions) == false)
    throw new InitError('invalid_init_config', 'init config options must be an object', 2)
  const optionKeys = Object.keys(rawOptions).sort(compareStrings)

  if (optionKeys.length > MAX_SECTION_ENTRIES)
    throw new InitError('init_config_too_large', 'init config has too many entries', 2)
  const goEntries = readDeclarativeSection(raw, 'go', [ 'key', 'name', 'path' ])
  const bindingEntries = readDeclarativeSection(raw, 'bindings', [ 'key', 'command' ], [ 'surfaces' ])
  const placeEntries = readDeclarativeSection(raw, 'places', [ 'name', 'path' ], [ 'key' ])
  const commandEntries = readDeclarativeSection(raw, 'commands', [ 'name', 'path' ])
  const rawRoots = raw.roots === undefined ? [] : raw.roots

  if (Array.isArray(rawRoots) == 0)
    throw new InitError('invalid_init_config', 'init config roots must be an array', 2)
  if (rawRoots.length > MAX_SECTION_ENTRIES)
    throw new InitError('init_config_too_large', 'init config has too many entries', 2)
  const collector = createCollector(home)

  for (const key of optionKeys) {
    validateOptionName(key)
    collector.addOption(key, rawOptions[key])
  }
  for (const entry of goEntries)
    collector.registerGo(entry.key, entry.name, entry.path)
  for (const entry of placeEntries) {
    if (Object.hasOwn(entry, 'key'))
      collector.registerPlace(entry.name, entry.path, true, entry.key)
    else
      collector.registerPlace(entry.name, entry.path, false, undefined)
  }
  for (const entry of commandEntries)
    collector.addOpenCommand(entry.name, entry.path)
  for (const entry of bindingEntries) {
    const surfaces = Object.hasOwn(entry, 'surfaces')
      ? validateBindingSurfaces(entry.surfaces) : null

    collector.addBinding(entry.key, entry.command, surfaces)
  }
  for (const rawPath of rawRoots)
    collector.addRoot(rawPath)
  return collector.finalize({ profile, initFile })
}

function loadDeclarativeConfig
(profile, initFile, home) {
  const parsed = readDeclarativeSource(initFile)

  return evaluateDeclarative(parsed, profile, initFile, home)
}

function initModeText
(stat) {
  return (stat.mode & 0o777).toString(8).padStart(3, '0')
}

// Load and validate the optional global declarative init file. Mirrors the
// Go launcher's evaluateGlobalInit rules: missing is silent/absent; unsafe
// directory/file (wrong type/owner, unsafe permissions, dangling/bad
// symlink) or invalid declarative content yields a safe warning and is
// ignored by callers. A symlink is allowed when its resolved target passes
// the regular/owner/mode checks; profile init stays non-symlink-only.
export function evaluateGlobalInit
(options = {}) {
  const profile = options.profile === undefined ? PROFILE_DEFAULT : options.profile
  const env = options.env || Process.env
  const home = options.home || homeDir(env)
  const path = globalInitPath({ env, home, xdgConfigHome: options.xdgConfigHome })
  const dir = Path.dirname(path)
  const out = {
    path,
    state: 'absent',
    present: false,
    safe: true,
    mode: null,
    code: null,
    issue: null,
    reason: null,
    warning: null,
    config: null
  }
  const fail = (state, issue, reason) => {
    out.state = state
    out.safe = state == 'absent'
    out.issue = issue
    out.reason = reason == null || reason == '' ? null : reason
    out.warning = GLOBAL_INIT_WARNING_CODE
    return out
  }
  const dirUnsafeReason = (stat) => {
    if (stat.isSymbolicLink())
      return 'directory ' + dir + ' is a symlink (expected a real directory)'
    if (stat.isDirectory() == false)
      return 'directory ' + dir + ' is not a directory'
    if (currentUid != null && stat.uid != currentUid)
      return 'directory ' + dir + ' is not owned by current user (uid ' + stat.uid + ', expected ' + currentUid + ')'
    return 'directory ' + dir + ' mode ' + initModeText(stat) + ' is accessible to group/other (expected 700)'
  }
  const fileUnsafeReason = (label, stat) => {
    if (stat.isSymbolicLink())
      return label + ' is a symlink'
    if (stat.isFile() == false)
      return stat.isDirectory()
             ? label + ' is a directory (expected a regular file)'
             : label + ' is not a regular file'
    if (currentUid != null && stat.uid != currentUid)
      return label + ' is not owned by current user (uid ' + stat.uid + ', expected ' + currentUid + ')'
    return label + ' mode ' + initModeText(stat) + ' is group/other writable (expected no group/other write)'
  }
  const symlinkUnsafeReason = (err) => {
    let target = '<unreadable>'

    try {
      target = Fs.readlinkSync(path)
    }
    catch (_) {}
    const code = err == null ? '' : err.code

    if (code == 'ELOOP')
      return 'global init config symlink is a loop (link -> ' + target + ')'
    if (code == 'ENOTDIR')
      return 'global init config symlink target path is not a directory (link -> ' + target + ')'
    if (code == 'ENOENT')
      return 'global init config symlink target is missing (link -> ' + target + ')'
    return 'global init config symlink cannot be resolved (link -> ' + target + ')'
  }
  const lstat = (target) => {
    try {
      return { stat: Fs.lstatSync(target), err: null }
    }
    catch (err) {
      return { stat: null, err }
    }
  }
  const currentUid = typeof Process.getuid == 'function' ? Process.getuid() : null
  const dirRes = lstat(dir)

  if (dirRes.err != null) {
    if (dirRes.err.code == 'ENOENT') {
      const fileRes = lstat(path)

      if (fileRes.err == null) {
        out.present = true
        out.mode = initModeText(fileRes.stat)
        return fail('unsafe', 'global init directory is unsafe',
                    'directory ' + dir + ' is missing (init.json exists at ' + path + ')')
      }
      if (fileRes.err.code == 'ENOENT')
        return out
      return fail('unavailable', 'cannot inspect global init config')
    }
    return fail('unavailable', 'cannot inspect global init directory')
  }
  const dirStat = dirRes.stat
  const validDir = dirStat.isSymbolicLink() == false
                   && dirStat.isDirectory()
                   && (dirStat.mode & 0o077) == 0
                   && (currentUid == null || dirStat.uid == currentUid)
  const fileRes = lstat(path)

  if (fileRes.err == null) {
    out.present = true
    out.mode = initModeText(fileRes.stat)
  }
  if (validDir == false)
    return fail('unsafe', 'global init directory is unsafe', dirUnsafeReason(dirStat))
  if (fileRes.err != null) {
    if (fileRes.err.code == 'ENOENT')
      return out
    return fail('unavailable', 'cannot inspect global init config')
  }
  let sourcePath = path
  let fileStat = fileRes.stat

  if (fileStat.isSymbolicLink()) {
    try {
      sourcePath = Fs.realpathSync(path)
    }
    catch (err) {
      if (err && [ 'ENOENT', 'ENOTDIR', 'ELOOP' ].includes(err.code))
        return fail('unsafe', 'global init config is unsafe', symlinkUnsafeReason(err))
      return fail('unavailable', 'cannot inspect global init config')
    }
    try {
      fileStat = Fs.lstatSync(sourcePath)
    }
    catch (err) {
      if (err && (err.code == 'ENOENT' || err.code == 'ENOTDIR'))
        return fail('unsafe', 'global init config is unsafe',
                    'global init config symlink target ' + sourcePath + ' is missing')
      return fail('unavailable', 'cannot inspect global init config')
    }
    out.mode = initModeText(fileStat)
  }
  const validFile = fileStat.isSymbolicLink() == false
                    && fileStat.isFile()
                    && (fileStat.mode & 0o022) == 0
                    && (currentUid == null || fileStat.uid == currentUid)

  if (validFile == false) {
    const label = sourcePath == path
                  ? 'global init config'
                  : 'global init config symlink target ' + sourcePath

    return fail('unsafe', 'global init config is unsafe', fileUnsafeReason(label, fileStat))
  }
  try {
    const config = loadDeclarativeConfig(profile, sourcePath, home)

    config.init_file = path
    out.config = config
  }
  catch (err) {
    out.present = true
    let reason = null

    if (err instanceof InitError) {
      out.code = err.code
      reason = err.message
    }
    return fail('invalid', 'global init config is invalid', reason)
  }
  out.state = 'ok'
  out.safe = true
  return out
}

export function stableStringify
(value) {
  if (value === null || typeof value != 'object')
    return JSON.stringify(value)
  if (Array.isArray(value))
    return '[' + value.map(item => stableStringify(item)).join(',') + ']'
  const keys = Object.keys(value).sort(compareStrings)

  return '{' + keys.map(key => JSON.stringify(key) + ':' + stableStringify(value[key])).join(',') + '}'
}

function emptyResult
(profile, initFile, warningCodes) {
  const warnings = [ ...warningCodes ].sort(compareStrings).map(code => ({ code }))

  return {
    schema: SCHEMA,
    profile,
    init_file: initFile,
    options: {},
    commands: [],
    bindings: [],
    places: [],
    roots: [],
    warnings
  }
}

export async function loadInitConfig
(options = {}) {
  const profile = validateProfileName(options.profile === undefined ? PROFILE_DEFAULT : options.profile)
  const env = options.env || Process.env
  const home = options.home || homeDir(env)
  const profileDir = resolveProfileDir({
    name: profile,
    dir: options.profileDir,
    env,
    home,
    xdgConfigHome: options.xdgConfigHome
  })

  if (options.initFile !== undefined) {
    const initFile = resolveInitFile(profileDir, options.initFile)

    if (inspectInitFile(initFile).missing)
      return emptyResult(profile, initFile, [ 'init_missing' ])
    return loadDeclarativeConfig(profile, initFile, home)
  }
  const declarativeFile = Path.resolve(Path.join(profileDir, DECLARATIVE_INIT_FILE))
  const dirState = inspectProfileDir(profileDir)

  if (dirState == 'missing')
    return emptyResult(profile, declarativeFile, [ 'init_missing' ])
  if (inspectInitFile(declarativeFile).missing)
    return emptyResult(profile, declarativeFile, [ 'init_missing' ])
  return loadDeclarativeConfig(profile, declarativeFile, home)
}

function formatHuman
(config) {
  const lines = [
    'profile: ' + config.profile,
    'init: ' + config.init_file,
    'options: ' + Object.keys(config.options).length,
    'commands: ' + config.commands.length,
    'bindings: ' + config.bindings.length,
    'places: ' + config.places.length,
    'roots: ' + config.roots.length
  ]

  for (const warning of config.warnings)
    lines.push('warning: ' + warning.code)
  return lines.join('\n') + '\n'
}

export function usageText
() {
  return [
    'usage: trich-init [options]',
    '',
    'Validate a native profile init config (init.json) and emit a deterministic',
    'config (read-only). Input schema: ' + INPUT_SCHEMA + '; stable JSON output schema: ' + SCHEMA,
    '',
    'options:',
    '  --profile NAME      profile name matching ^[A-Z][a-z]+$ (default: Main)',
    '  --profile-dir DIR   explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR)',
    '  --init FILE         explicit init.json source path',
    '                      (default: <profile-dir>/init.json)',
    '  --json              print stable JSON on stdout (keys recursively sorted)',
    '  --quiet             suppress the human summary (does not suppress --json)',
    '  --check             validate/generate without writing (normal mode is also read-only)',
    '  -h, --help          show this help',
    '',
    'paths:',
    '  default profile dir: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>',
    '  env: TRICH_NATIVE_PROFILE_DIR overrides the profile dir; CLI --profile-dir wins',
    '  missing init: exit 0 with empty config and warning init_missing',
    '  init file: regular, non-symlink, current-user owned, not group/other writable',
    '  profile dir (default init path): non-symlink, current-user owned, not group/other writable',
    '  --init FILE resolves relative to cwd; tool never writes the profile store or reads secrets/auth',
    '',
    'declarative init.json (parsed as JSON with no JS evaluation):',
    '  schema "trich-init-input/v1" (required, exact match; unknown fields rejected)',
    '  fields (all optional except schema):',
    '    options:  { "<option name>": <JSON value>, ... }  option value; last JSON key wins',
    '              finite JSON only, bounded nesting depth; option name ^[A-Za-z0-9][A-Za-z0-9._-]*$',
    '    go:       [ { "key": "...", "name": "...", "path": "..." }, ... ]',
    '    bindings: [ { "key": "...", "command": "...", "surfaces": ["processes"]? }, ... ]',
    '              (optional non-empty surfaces scope to named host surfaces;',
    '               omitted scope is global, valid names: about, ascii, buffers,',
    '               calendar, code, code-sessions, core, describe, describe-bindings,',
    '               describe-command, describe-key, dir, docker, docker-details,',
    '               editable, global, man, markdown, messages, options, output,',
    '               processes, samples, search, test-buf, vc)',
    '    places:   [ { "name": "...", "path": "...", "key": "..."? }, ... ]',
    '              with key also registers "go <lower name>" command + binding',
    '    commands: [ { "name": "...", "path": "..." }, ... ]',
    '              declarative open-path command',
    '    roots:    [ "/path", ... ]  (explicit root entries)',
    '  fixed processing order: options, go, places, commands, bindings, roots',
    '  bounds: file <= 1 MiB, each section <= 1024 entries, option depth <= 64;',
    '          names/keys/paths/places validated before output',
    '  derived fields (resolved_path, warnings, effective roots) are rejected as unknown',
    '',
    'paths (go/place/root):',
    '  must start with /, ~/~/, :, or home:; ~user rejected; relative paths rejected',
    '  :foo and home:foo expand to $HOME/foo; ~ is $HOME; duplicate / and .. collapsed',
    '  existing paths use realpath; nonexistent paths stay lexical and add warning path_missing',
    '  roots: path itself when existing dir or raw ends with /; otherwise its parent dir;',
    '         plus explicit roots. / is rejected. roots sorted unique.',
    '',
    'json output:',
    '  fields: schema, profile, init_file, options, commands, bindings, places, roots, warnings',
    '  command: {name, kind:"go", key|null, description, path, resolved_path, place}',
    '  binding: {key, command}; place: {name, path, resolved_path}; warning: {code}',
    '  arrays sorted: commands/places by name, bindings by key, roots/warnings by value',
    '  options object keys sorted; option value object keys sorted recursively',
    '  warnings codes: init_missing, path_missing',
    '',
    'human output: profile/init/options/commands/bindings/places/roots counts + warnings',
    '',
    'exit: 0 ok/warnings, 1 init load/runtime failure, 2 invalid args/profile/syntax/validation',
    ''
  ].join('\n')
}

function parseCli
(argv) {
  const opts = {
    profile: PROFILE_DEFAULT,
    profileDir: undefined,
    initFile: undefined,
    json: false,
    quiet: false,
    check: false,
    help: false
  }
  const positional = []
  let endOptions = false

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]

    if (endOptions == 0 && arg == '--') {
      endOptions = true
      continue
    }
    if (endOptions || arg.startsWith('-') == 0) {
      positional.push(arg)
      continue
    }
    if (arg == '--json') {
      opts.json = true
      continue
    }
    if (arg == '--quiet') {
      opts.quiet = true
      continue
    }
    if (arg == '--check') {
      opts.check = true
      continue
    }
    if (arg == '--help' || arg == '-h') {
      opts.help = true
      continue
    }
    const optionValue = (name) => {
      if (arg == name) {
        if (i + 1 >= argv.length)
          throw new InitError('invalid_arguments', 'missing value for ' + name, 2)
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
      continue
    }
    value = optionValue('--profile-dir')
    if (value !== undefined) {
      opts.profileDir = value
      continue
    }
    value = optionValue('--init')
    if (value !== undefined) {
      opts.initFile = value
      continue
    }
    throw new InitError('invalid_arguments', 'unknown option', 2)
  }
  return { opts, positional }
}

export async function cliMain
(argv = Process.argv.slice(2)) {
  let jsonMode = argv.includes('--json')
  let parsed

  try {
    parsed = parseCli(argv)
    jsonMode = parsed.opts.json
    if (parsed.opts.help || (parsed.positional.length == 1 && parsed.positional[0] == 'help')) {
      Process.stdout.write(usageText())
      return 0
    }
    if (parsed.positional.length > 0)
      throw new InitError('invalid_arguments', 'unexpected argument', 2)
    const config = await loadInitConfig({
      profile: parsed.opts.profile,
      profileDir: parsed.opts.profileDir,
      initFile: parsed.opts.initFile
    })

    if (parsed.opts.json)
      Process.stdout.write(stableStringify(config) + '\n')
    else if (parsed.opts.quiet == 0)
      Process.stdout.write(formatHuman(config))
    return 0
  }
  catch (err) {
    const error = err instanceof InitError ? err : new InitError('runtime_error', 'runtime error', 1)
    const code = error.exitCode === undefined ? 1 : error.exitCode

    if (jsonMode) {
      Process.stderr.write(stableStringify({
        schema: SCHEMA,
        error: { code: error.code, message: error.message }
      }) + '\n')
    }
    else {
      Process.stderr.write('trich-init: error: ' + error.code + ': ' + error.message + '\n')
      if (code == 2)
        Process.stderr.write('trich-init: try --help\n')
    }
    return code
  }
}

if (Process.argv[1] && Path.resolve(Process.argv[1]) == fileURLToPath(import.meta.url)) {
  const code = await cliMain()

  Process.exit(code)
}
