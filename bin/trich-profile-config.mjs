#!/usr/bin/env node

// Native profile configuration loader. Loads an optional out-of-repo
// <profile-dir>/init.json (schema trich-init-input/v1, parsed as JSON without JS
// evaluation) or legacy <profile-dir>/init.mjs via trich-init's collector,
// merges the resulting trich-init/v1 config into the profile JSON store
// (profile.json via trich-profile.mjs), and emits the effective config.
// Persistence batches all changed options and profile-config state into one
// atomic store update (lock + temp + fsync + rename) and performs zero writes
// when nothing changed.
//
// Storage layout (profile.json, schema trich-profile-store/v1):
//   opt map: every config.options entry is stored directly under its option
//            key, e.g. opt["core.fontSize"], opt["code.mounts.extra"].
//   state map: key "trich-profile-config/v1" holds a JSON object with
//            { commands, bindings, places, roots } arrays.
//
// Missing init config is not an error: persisted store values are reloaded and
// the effective config keeps warning init_missing. Invalid init config raises a
// safe InitError before any profile store writes happen.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'
import {
  InitError,
  PROFILE_DEFAULT,
  SCHEMA,
  evaluateGlobalInit,
  loadInitConfig,
  resolveProfileDir,
  stableStringify,
  validateProfileName
} from './trich-init.mjs'
import {
  GLOBAL_WARNING_CODE,
  LEGACY_PROFILE_FILENAME,
  PROFILE_STORE_FILENAME,
  ProfileError,
  STORE_SCHEMA,
  openProfile,
  readGlobalOptions,
  readProfileSnapshot
} from './trich-profile.mjs'
import {
  mergeOptionLayersWithGlobalInit,
  sanitizeOptionMeta
} from './trich-option-schema.mjs'

export const CONFIG_STATE_KEY = 'trich-profile-config/v1'

const CONFIG_FIELDS = [ 'commands', 'bindings', 'places', 'roots' ]

export class ProfileConfigError extends Error
{
  constructor(code, message, exitCode = 1)
  {
    super(message)
    this.name = 'ProfileConfigError'
    this.code = code
    this.exitCode = exitCode
  }
}

function compareStrings
(a, b) {
  if (a < b)
    return -1
  if (a > b)
    return 1
  return 0
}

function sortOptions
(options) {
  const out = {}

  for (const key of Object.keys(options).sort(compareStrings))
    out[key] = options[key]
  return out
}

function emptyState
() {
  return {
    commands: [],
    bindings: [],
    places: [],
    roots: []
  }
}

function persistedStateFromRaw
(raw) {
  if (raw === undefined)
    return emptyState()
  if (raw === null || typeof raw != 'object' || Array.isArray(raw))
    throw new ProfileConfigError('invalid_persisted_config', 'persisted profile config is invalid', 1)
  const state = {}

  for (const field of CONFIG_FIELDS) {
    if (raw[field] === undefined)
      state[field] = []
    else if (Array.isArray(raw[field]) == 0)
      throw new ProfileConfigError('invalid_persisted_config', 'persisted profile config is invalid', 1)
    else
      state[field] = raw[field]
  }
  return state
}

function readPersistedState
(store) {
  return persistedStateFromRaw(store.getState(CONFIG_STATE_KEY))
}

function stateFromConfig
(config) {
  return {
    commands: config.commands,
    bindings: config.bindings,
    places: config.places,
    roots: config.roots
  }
}

function mergeNamedEntries
(base, overlay, keyField) {
  const merged = new Map()

  for (const list of [ base || [], overlay || [] ]) {
    for (const raw of list) {
      if (raw == null || typeof raw != 'object' || Array.isArray(raw))
        continue
      const key = raw[ keyField ]

      if (typeof key != 'string' || key.length == 0)
        continue
      merged.set(key, raw)
    }
  }
  const keys = [ ...merged.keys() ].sort(compareStrings)
  const out = []

  for (const key of keys)
    out.push(merged.get(key))
  return out
}

function mergeInitRoots
(base, overlay) {
  const set = new Set()
  const out = []

  for (const list of [ base || [], overlay || [] ]) {
    for (const raw of list) {
      if (typeof raw != 'string' || set.has(raw))
        continue
      set.add(raw)
      out.push(raw)
    }
  }
  return out.sort(compareStrings)
}

function initConfigHasContent
(config) {
  if (config == null)
    return false
  return Object.keys(config.options || {}).length > 0
         || (config.commands || []).length > 0
         || (config.bindings || []).length > 0
         || (config.places || []).length > 0
         || (config.roots || []).length > 0
}

// Profile init state overlays global init state: commands/places by name,
// bindings by normalized key, roots as a sorted union.
function mergeInitState
(globalConfig, profileState) {
  if (initConfigHasContent(globalConfig) == false)
    return profileState == null ? emptyState() : profileState
  const base = {
    commands: globalConfig.commands || [],
    bindings: globalConfig.bindings || [],
    places: globalConfig.places || [],
    roots: globalConfig.roots || []
  }

  if (profileState == null)
    return base
  return {
    commands: mergeNamedEntries(base.commands, profileState.commands, 'name'),
    bindings: mergeNamedEntries(base.bindings, profileState.bindings, 'key'),
    places: mergeNamedEntries(base.places, profileState.places, 'name'),
    roots: mergeInitRoots(base.roots, profileState.roots)
  }
}

function buildConfig
(profile, initFile, merged, state, warnings) {
  return {
    schema: SCHEMA,
    profile,
    init_file: initFile,
    options: sortOptions(merged.options),
    option_meta: sanitizeOptionMeta(merged.option_meta, merged.options),
    commands: state.commands,
    bindings: state.bindings,
    places: state.places,
    roots: state.roots,
    warnings
  }
}

function combineWarnings
(base, extraCodes) {
  const codes = new Set()
  const add = (item) => {
    if (typeof item == 'string') {
      if (item.length > 0)
        codes.add(item)
    }
    else if (item && typeof item.code == 'string')
      codes.add(item.code)
  }

  for (const warning of base || [])
    add(warning)
  for (const code of extraCodes || [])
    add(code)
  return [ ...codes ].sort(compareStrings).map(code => ({ code }))
}

function hasPersistedStore
(dir) {
  try {
    const dirStat = Fs.lstatSync(dir)

    if (dirStat.isDirectory() == 0)
      return true
  }
  catch (err) {
    if (err && err.code == 'ENOENT')
      return false
    return true
  }
  for (const name of [ PROFILE_STORE_FILENAME, LEGACY_PROFILE_FILENAME ]) {
    try {
      Fs.lstatSync(Path.join(dir, name))
      return true
    }
    catch (err) {
      if (err && err.code == 'ENOENT')
        continue
      return true
    }
  }
  return false
}

function readPersistedWithoutWrites
(profile, dir, env, home, xdgConfigHome) {
  if (hasPersistedStore(dir) == 0)
    return { options: {}, state: emptyState() }
  const doc = readProfileSnapshot({ name: profile, dir, env, home, xdgConfigHome })

  if (doc == null)
    return { options: {}, state: emptyState() }
  return {
    options: doc.opt,
    state: persistedStateFromRaw(doc.state[CONFIG_STATE_KEY])
  }
}

function resolveGlobalLayer
(options) {
  if (options.global != null && typeof options.global == 'object'
      && options.global.loaded === true) {
    const raw = options.global.options

    return {
      options: raw != null && typeof raw == 'object' && Array.isArray(raw) == 0
               ? raw : {},
      warning: options.global.warning === GLOBAL_WARNING_CODE
               ? GLOBAL_WARNING_CODE : null
    }
  }
  let res

  try {
    res = readGlobalOptions({
      env: options.env,
      home: options.home,
      xdgConfigHome: options.xdgConfigHome
    })
  }
  catch {
    return { options: {}, warning: GLOBAL_WARNING_CODE }
  }
  if (res.state == 'ok')
    return { options: res.options, warning: null }
  if (res.state == 'absent')
    return { options: {}, warning: null }
  return { options: {}, warning: GLOBAL_WARNING_CODE }
}

export async function loadProfileConfig
(options = {}) {
  const profile = validateProfileName(options.profile === undefined ? PROFILE_DEFAULT : options.profile)
  const env = options.env || Process.env
  const home = options.home
  const xdgConfigHome = options.xdgConfigHome
  const dir = resolveProfileDir({
    name: profile,
    dir: options.profileDir,
    env,
    home,
    xdgConfigHome
  })
  // Evaluate before opening/writing the store so invalid init.mjs cannot
  // modify persisted profile config.
  const evaluated = await loadInitConfig({
    profile,
    profileDir: dir,
    env,
    home,
    xdgConfigHome
  })
  const initMissing = evaluated.warnings.some(warning => warning.code == 'init_missing')
  const shouldWrite = options.write === undefined ? true : Boolean(options.write)
  const globalLayer = resolveGlobalLayer(options)
  const globalInit = evaluateGlobalInit({
    profile,
    env,
    home,
    xdgConfigHome
  })
  const globalInitConfig = globalInit.state == 'ok' ? globalInit.config : null
  const globalInitOptions = globalInitConfig == null
                             ? {} : (globalInitConfig.options || {})
  const globalInitWarnings = []

  if (globalInitConfig != null && Array.isArray(globalInitConfig.warnings))
    globalInitWarnings.push(...globalInitConfig.warnings)
  if (globalInit.warning != null)
    globalInitWarnings.push({ code: globalInit.warning })
  const warnings = combineWarnings(evaluated.warnings, [
    ...globalInitWarnings,
    ...(globalLayer.warning == null ? [] : [ globalLayer.warning ])
  ])

  if (shouldWrite == false) {
    const persisted = readPersistedWithoutWrites(profile, dir, env, home, xdgConfigHome)
    const initLayer = initMissing ? {} : evaluated.options
    const layers = mergeOptionLayersWithGlobalInit({
      global: globalLayer.options,
      global_init: globalInitOptions,
      profile: persisted.options,
      init: initLayer
    })
    const allWarnings = combineWarnings(warnings, layers.warnings)
    const profileState = initMissing ? persisted.state : stateFromConfig(evaluated)
    const state = mergeInitState(globalInitConfig, profileState)

    return buildConfig(profile, evaluated.init_file, layers, state, allWarnings)
  }

  const store = openProfile({ name: profile, dir, env, home, xdgConfigHome })

  try {
    if (initMissing) {
      const persistedOptions = store.listOpt()
      const state = readPersistedState(store)
      const layers = mergeOptionLayersWithGlobalInit({
        global: globalLayer.options,
        global_init: globalInitOptions,
        profile: persistedOptions
      })
      const allWarnings = combineWarnings(warnings, layers.warnings)

      return buildConfig(profile, evaluated.init_file, layers,
                         mergeInitState(globalInitConfig, state), allWarnings)
    }
    const persistedOptions = store.listOpt()
    const validInit = mergeOptionLayersWithGlobalInit({
      global: globalLayer.options,
      global_init: globalInitOptions,
      profile: persistedOptions,
      init: evaluated.options
    })
    const allWarnings = combineWarnings(warnings, validInit.warnings)
    const validInitOptions = validInit.layers.init

    const optionChanges = []

    for (const key of Object.keys(validInitOptions).sort(compareStrings)) {
      const value = validInitOptions[key]

      if (Object.hasOwn(persistedOptions, key)
          && stableStringify(persistedOptions[key]) == stableStringify(value))
        continue
      optionChanges.push({ key, value })
    }
    const profileState = stateFromConfig(evaluated)
    const persistedState = store.getState(CONFIG_STATE_KEY)
    const stateChanged = persistedState === undefined
      || stableStringify(persistedState) != stableStringify(profileState)
    const stateChanges = stateChanged
                         ? [ { key: CONFIG_STATE_KEY, value: profileState } ] : []

    if (optionChanges.length > 0 || stateChanges.length > 0) {
      // One batched atomic store update covers option + state writes;
      // unchanged launches skip this call entirely (zero writes). Global init
      // options/state are recomputed each launch and never persisted here.
      store.setMany({ opt: optionChanges, state: stateChanges })
    }
    const state = mergeInitState(globalInitConfig, profileState)

    return buildConfig(profile, evaluated.init_file, validInit, state, allWarnings)
  }
  finally {
    store.close()
  }
}

export function usageText
() {
  return [
    'usage: trich-profile-config [options]',
    '',
    'Load optional <profile-dir>/init.json (canonical declarative schema',
    'trich-init-input/v1, no JS evaluation) or legacy init.mjs, merge it into the',
    'profile JSON store, and print the effective trich-init/v1 config as JSON.',
    'Stable JSON schema: ' + SCHEMA,
    '',
    'options:',
    '  --profile NAME      profile name matching ^[A-Z][a-z]+$ (default: Main)',
    '  --profile-dir DIR   explicit profile directory (overrides TRICH_NATIVE_PROFILE_DIR)',
    '  --json              print stable JSON on stdout (default output is already JSON)',
    '  --no-write, --check validate/load without writing to the profile store',
    '  --write             persist init config into the profile JSON store (default)',
    '  -h, --help          show this help',
    '',
    'paths:',
    '  default profile dir: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>',
    '  env: TRICH_NATIVE_PROFILE_DIR overrides the profile dir; CLI --profile-dir wins',
    '  profile store: <profile-dir>/profile.json (created via trich-profile store rules)',
    '  global store: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json',
    '                (optional read-only layer; never created by this loader)',
    '  global init: ${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json',
    '               (optional declarative config for every profile; read-only,',
    '                never persisted into the profile store; absent is silent)',
    '  init file: <profile-dir>/init.json (preferred) or legacy init.mjs; must be',
    '             regular, non-symlink, current-user owned, not group/other writable',
    '  both present: init.json wins and legacy init.mjs is ignored (warning',
    '             legacy_init_ignored); invalid declarative config never falls back',
    '  missing init: not an error; reload persisted values with warning init_missing',
    '  invalid/unsafe/corrupt global store: generic warning global_store_invalid and',
    '             acts as no global layer (absent global needs no warning)',
    '  invalid/unsafe global init: generic warning global_init_invalid and acts as',
    '             no global init layer (unsafe dir/file, symlink, wrong owner/mode,',
    '             or invalid declarative content; absent global init needs no warning)',
    '  global init security: parent dir must be current-user owned, non-symlink,',
    '             not group/other accessible (0700); init.json must be regular,',
    '             non-symlink, current-user owned, not group/other writable',
    '',
    'storage keys (profile.json, schema ' + STORE_SCHEMA + '):',
    '  opt table: each config.options key is stored directly in the opt map, e.g.',
    '             opt["core.fontSize"], opt["code.mounts.extra"] (JSON value; init',
    '             values written to profile)',
    '  option_meta: additive sorted per-option metadata (type/default/dynamic/source/',
    '             shadowed/sensitive/layers/enum/min/max) for the host Options overlay;',
    '             static defaults merge into options, dynamic defaults are metadata-only;',
    '             sensitive layer values are redacted to presence markers',
    '  global opt table: same flat opt map, scope=global, owned 0700/0600;',
    '             global values are merged read-only and never copied into profile store',
    '  state table: key "' + CONFIG_STATE_KEY + '" stores JSON',
    '               {"bindings":[...],"commands":[...],"places":[...],"roots":[...]}',
    '  merge/override: precedence defaults < global opt < global init < profile opt',
    '                  < profile init options; profile wins over global/global init per',
    '                  key; profile init options overwrite all lower layers',
    '                  (profile init values persist to profile opt in one batched transaction/atomic update with',
    '                  profile-config state; global init',
    '                  options/state are recomputed each launch and never persisted;',
    '                  unchanged launches write nothing); unrelated',
    '                  persisted opt keys stay; deleting a profile key falls back to global init then global;',
    '                  commands/bindings/places merge global init base with profile init',
    '                  overrides by name/key (bindings may carry optional surfaces);',
    '                  roots are a sorted union; without profile init',
    '                  global init state layers below persisted profile state; warnings are the current',
    '                  evaluation warnings (plus init_missing / legacy_init_mjs /',
    '                  global_store_invalid / global_init_invalid / option_value_invalid',
    '                  for invalid known layer values; values are never printed)',
    '',
    'errors:',
    '  JSON error on stderr: {"schema":"' + SCHEMA + '","error":{"code":"...","message":"..."}}',
    '  exit: 0 ok/warnings, 1 init load/runtime or store error, 2 invalid args/profile/validation',
    ''
  ].join('\n')
}

function parseCli
(argv) {
  const opts = {
    profile: PROFILE_DEFAULT,
    profileDir: undefined,
    write: true,
    json: true,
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
    if (arg == '--no-write' || arg == '--check') {
      opts.write = false
      continue
    }
    if (arg == '--write') {
      opts.write = true
      continue
    }
    if (arg == '--help' || arg == '-h') {
      opts.help = true
      continue
    }
    const optionValue = (name) => {
      if (arg == name) {
        if (i + 1 >= argv.length)
          throw new ProfileConfigError('invalid_arguments', 'missing value for ' + name, 2)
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
    throw new ProfileConfigError('invalid_arguments', 'unknown option', 2)
  }
  return { opts, positional }
}

function safeError
(err) {
  if (err instanceof InitError) {
    return {
      code: err.code,
      message: err.message,
      exitCode: err.exitCode === undefined ? 1 : err.exitCode
    }
  }
  if (err instanceof ProfileConfigError) {
    return {
      code: err.code,
      message: err.message,
      exitCode: err.exitCode === undefined ? 1 : err.exitCode
    }
  }
  if (err instanceof ProfileError) {
    return {
      code: err.code == 2 ? 'invalid_arguments' : 'profile_error',
      message: err.message,
      exitCode: err.code == 2 ? 2 : 1
    }
  }
  return {
    code: 'runtime_error',
    message: 'runtime error',
    exitCode: 1
  }
}

export async function cliMain
(argv = Process.argv.slice(2)) {
  try {
    const parsed = parseCli(argv)

    if (parsed.opts.help || (parsed.positional.length == 1 && parsed.positional[0] == 'help')) {
      Process.stdout.write(usageText())
      return 0
    }
    if (parsed.positional.length > 0)
      throw new ProfileConfigError('invalid_arguments', 'unexpected argument', 2)
    const config = await loadProfileConfig({
      profile: parsed.opts.profile,
      profileDir: parsed.opts.profileDir,
      write: parsed.opts.write
    })

    Process.stdout.write(stableStringify(config) + '\n')
    return 0
  }
  catch (err) {
    const error = safeError(err)

    Process.stderr.write(stableStringify({
      schema: SCHEMA,
      error: { code: error.code, message: error.message }
    }) + '\n')
    return error.exitCode
  }
}

if (Process.argv[1] && Path.resolve(Process.argv[1]) == fileURLToPath(import.meta.url)) {
  const code = await cliMain()

  Process.exit(code)
}
