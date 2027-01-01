#!/usr/bin/env node

// Shared native option schema/defaults/validation for trich-profile,
// trich-profile-config, and the trich launcher. This is deliberately a
// plain module with no store or host dependencies so profile tooling and the
// launcher fast path can share one source of truth without importing SQLite or
// trich-profile-config.
//
// Types mirror the host Options overlay: bool, int, float, str, array, struct.
// A str option may also carry an `enum` list. `default` is a real default from
// current Trich/native behavior; `dynamic: true` marks defaults computed by the
// host/launcher (font size from --size/display/saved zoom, host theme default,
// mounts list fallback) and those are never merged statically over explicit
// CLI/derived behavior. Unknown option names remain allowed.

import Path from 'node:path'
import Process from 'node:process'

export const OPTION_SCHEMA_VERSION = 'trich-option-schema/v1'
export const OPTION_VALUE_WARNING_CODE = 'option_value_invalid'
export const OPTION_META_MAX_KEYS = 128
export const OPTION_META_MAX_LAYER_STRING = 4096
export const OPTION_SOURCES = [ 'default', 'global', 'global_init', 'profile', 'init' ]
export const OPTION_LAYERS = [ 'global', 'profile', 'init' ]
export const OPTION_LAYERS_WITH_GLOBAL_INIT = [ 'global', 'global_init', 'profile', 'init' ]

// Keep known defaults verified against the Electron Bred option declarations
// and current native behavior. Do not guess a default when none is known.
export const OPTIONS_SCHEMA = Object.freeze({
  'code.agent': {
    type: 'str',
    default: 'planner',
    source: 'ext/code/code.mjs',
  },
  'code.model.agent': {
    type: 'str',
    default: 'deepseek-v4.1-flash:1214',
    source: 'ext/code/code.mjs',
  },
  'code.mounts.extra': {
    type: 'array',
    default: [],
    dynamic: true,
    mounts: true,
    source: 'ext/code/code.mjs (launcher mount validation stays authoritative)',
  },
  'code.provider.agent': {
    type: 'str',
    default: 'ollama',
    source: 'ext/code/code.mjs',
  },
  'code.thinking': {
    type: 'str',
    enum: [ 'mid', 'full', 'zen' ],
    default: 'mid',
    source: 'ext/code/code.mjs (Bred buffer thinking default mid)',
  },
  'code.variant.agent': {
    type: 'str',
    default: '',
    source: 'ext/code/code.mjs',
  },
  'core.fontSize': {
    type: 'int',
    min: 6,
    max: 128,
    dynamic: true,
    source: 'host --size / display / saved zoom derivation',
  },
  'core.highlight.occurrences.enabled': {
    type: 'bool',
    default: true,
    source: 'ext/core/core.mjs',
  },
  'core.highlight.occurrences.wholeWords': {
    type: 'bool',
    default: false,
    source: 'ext/core/core.mjs',
  },
  'core.highlight.occurrences.wordAroundCursor': {
    type: 'bool',
    default: true,
    source: 'ext/core/core.mjs',
  },
  'core.theme.mode': {
    type: 'str',
    enum: [ 'dark', 'light' ],
    dynamic: true,
    source: 'host theme default (dark) / --theme flag',
  },
  'core.theme.palette': {
    type: 'str',
    enum: [ 'solarized', 'modern', 'gruvbox', 'catppuccin', 'nord', 'tokyo',
            'kanagawa', 'everforest' ],
    dynamic: true,
    source: 'host palette family default (solarized) / --theme flag',
  },
  'core.throwOnWarn.enabled': {
    type: 'bool',
    default: false,
    source: 'js/opt.mjs',
  },
  'core.vc.github.pr.dirs': {
    type: 'struct',
    valueType: 'str',
    default: {},
    source: 'js/vc-options.mjs (owner/repo -> directory string)',
  },
  'minimap.enabled': {
    type: 'bool',
    default: true,
    source: 'ext/minimap/minimap.mjs',
  },
  'minimap.text.type': {
    type: 'str',
    enum: [ 'blocks', 'characters' ],
    default: 'blocks',
    source: 'ext/minimap/minimap.mjs',
  },
  'query.model.local': {
    type: 'str',
    default: 'mistral',
    source: 'ext/query/query.mjs',
  },
  'query.search.url.prefix': {
    type: 'str',
    default: 'https://google.com/search?q=',
    source: 'ext/query/query.mjs',
  },
  'ruler.col': {
    type: 'int',
    default: 100,
    source: 'ext/ruler/ruler.mjs',
  },
  'ruler.enabled': {
    type: 'bool',
    default: true,
    source: 'ext/ruler/ruler.mjs',
  },
  'symbols.cache.enabled': {
    type: 'bool',
    default: true,
    source: 'logic-go/lsp_config.go parseLSPConfig',
  },
  'symbols.lsp': {
    type: 'struct',
    source: 'logic-go/lsp_config.go',
  },
  'symbols.lsp.enabled': {
    type: 'bool',
    default: false,
    dynamic: true,
    source: 'logic-go/lsp_config.go',
  },
  'symbols.providers': {
    type: 'array',
    default: [ 'lsp', 'index', 'tags', 'fallback' ],
    source: 'logic-go/lsp_config.go lspParseProviderOrder',
  },
  'top.commandMode': {
    type: 'str',
    enum: [ 'full', 'comm' ],
    default: 'full',
    source: 'built-in top displayed command mode (redacted cmdline stays bounded; PROCESSES.md §6.2)',
  },
  'top.hiddenColumns': {
    type: 'array',
    items: [ 'pid', 'user', 'pr', 'ni', 'virt_bytes', 'rss_bytes',
             'shr_bytes', 'state', 'cpu_pct', 'mem_pct', 'time', 'comm',
             'profile', 'context', 'kind', 'ref' ],
    default: [],
    source: 'built-in top column visibility defaults (processesColumns keys)',
  },
  'top.intervalMs': {
    type: 'int',
    min: 100,
    max: 60000,
    default: 1000,
    source: 'built-in top sampler default interval (explicit --proc-tick-ms wins)',
  },
  'top.showMemLines': {
    type: 'bool',
    default: true,
    source: 'built-in top summary MiB Mem/MiB Swap lines default',
  },
  'top.showPerCpu': {
    type: 'bool',
    default: true,
    source: 'built-in top summary per-CPU %Cpu lines default',
  },
  'top.sort.direction': {
    type: 'str',
    enum: [ 'asc', 'desc' ],
    dynamic: true,
    source: 'built-in top sort direction default derived from top.sort.field',
  },
  'top.sort.field': {
    type: 'str',
    enum: [ 'cpu_pct', 'mem_pct', 'rss_bytes', 'pid', 'ppid', 'time',
             'comm', 'state', 'user', 'pr', 'ni', 'virt_bytes', 'shr_bytes',
             'threads', 'profile', 'context', 'kind', 'ref' ],
    default: 'cpu_pct',
    source: 'built-in top default sort key (processes sort keys)',
  },
  'top.units': {
    type: 'str',
    enum: [ 'human', 'bytes' ],
    default: 'human',
    source: 'built-in top memory/size cell units (host renderer)',
  },
  'ui.chromeIconStroke': {
    type: 'float',
    default: 2,
    dynamic: true,
    source: 'host-wayland/host_tuning.c chrome icon stroke logical px',
  },
  'ui.closeXRadius': {
    type: 'float',
    default: 5.5,
    dynamic: true,
    source: 'host-wayland/host_tuning.c close-x radius logical px',
  },
  'ui.confirmButtonScale': {
    type: 'float',
    default: 1.2,
    dynamic: true,
    source: 'host-wayland/host_tuning.c inline confirm button scale',
  },
  'ui.confirmMessageScale': {
    type: 'float',
    default: 1.2,
    dynamic: true,
    source: 'host-wayland/host_tuning.c inline confirm message scale',
  },
  'ui.scrollbarScale': {
    type: 'float',
    default: 1,
    dynamic: true,
    source: 'host-wayland/host_tuning.c scrollbar logical-px scale',
  },
})

export function compareStrings
(a, b) {
  if (a < b)
    return -1
  if (a > b)
    return 1
  return 0
}

export function cloneJson
(value) {
  if (value === null || typeof value != 'object')
    return value
  if (Array.isArray(value))
    return value.map(cloneJson)
  const out = {}

  for (const key of Object.keys(value))
    out[key] = cloneJson(value[key])
  return out
}

export function optionSchema
(name) {
  return Object.hasOwn(OPTIONS_SCHEMA, name) ? OPTIONS_SCHEMA[ name ] : null
}

export function isKnownOption
(name) {
  return optionSchema(name) != null
}

export function sortOptionKeys
(keys) {
  return [ ...keys ].sort(compareStrings)
}

export function inferOptionType
(value) {
  if (value === null || value === undefined)
    return 'null'
  if (typeof value == 'boolean')
    return 'bool'
  if (typeof value == 'number')
    return Number.isFinite(value) && Number.isInteger(value) ? 'int' : 'float'
  if (typeof value == 'string')
    return 'str'
  if (Array.isArray(value))
    return 'array'
  if (typeof value == 'object')
    return 'struct'
  return 'null'
}

export function isSensitiveOptionName
(name) {
  if (typeof name != 'string')
    return false
  const segments = name.toLowerCase().split(/[._\-/:]+/)

  for (const seg of segments) {
    if (seg == 'key' || seg == 'keys' || seg == 'secret' || seg == 'token'
        || seg == 'password' || seg == 'passwd' || seg == 'auth'
        || seg == 'authorization' || seg.includes('secret')
        || seg.includes('token') || seg.includes('password')
        || seg.includes('passwd') || seg.includes('credential')
        || seg.includes('apikey'))
      return true
  }
  return false
}

function expandHome
(raw) {
  const home = typeof Process.env.HOME == 'string' && Process.env.HOME.length > 0
               ? Process.env.HOME : '/home/matt'

  if (raw == '~')
    return home
  if (raw.startsWith('~/'))
    return home.replace(/\/+$/, '') + '/' + raw.slice(2)
  return raw
}

function validMountPath
(raw) {
  if (typeof raw != 'string' || raw.length == 0)
    return false
  if (/[\u0000-\u001f\u007f]/.test(raw) || raw.includes(':'))
    return false
  const expanded = expandHome(raw)

  if (expanded.startsWith('/') == 0)
    return false
  if (/[\u0000-\u001f\u007f]/.test(expanded) || expanded.includes(':'))
    return false
  if (expanded.split('/').includes('..'))
    return false
  let resolved

  try {
    resolved = Path.resolve(expanded)
  }
  catch {
    return false
  }
  if (resolved == '/' || resolved.length == 0)
    return false
  return true
}

function validMountFlag
(value) {
  return typeof value == 'boolean' || value === 0 || value === 1
}

function validMountList
(value) {
  if (Array.isArray(value) == 0)
    return false
  for (const entry of value) {
    if (typeof entry == 'string') {
      if (validMountPath(entry) == 0)
        return false
      continue
    }
    if (entry == null || typeof entry != 'object' || Array.isArray(entry)
        || typeof entry.path != 'string')
      return false
    if (validMountPath(entry.path) == 0)
      return false
    if (Object.hasOwn(entry, 'ro') && validMountFlag(entry.ro) == 0)
      return false
    if (Object.hasOwn(entry, 'value') && validMountFlag(entry.value) == 0)
      return false
  }
  return true
}

function expectedText
(schema) {
  if (schema.type == 'str' && Array.isArray(schema.enum))
    return 'one of ' + schema.enum.join('|')
  if (schema.type == 'int' && schema.min != null && schema.max != null)
    return 'int in range ' + String(schema.min) + '..' + String(schema.max)
  if (schema.mounts)
    return 'array of mount paths or {path,ro?,value?} entries'
  if (schema.type == 'array' && Array.isArray(schema.items))
    return 'array of one of ' + schema.items.join('|')
  if (schema.type == 'struct' && schema.valueType == 'str')
    return 'object of strings'
  return schema.type
}

// Validate a value without ever returning or echoing the value itself.
export function validateOptionValue
(name, value) {
  const schema = optionSchema(name)

  if (schema == null)
    return { ok: 1 }
  let ok = true

  if (schema.type == 'bool')
    ok = typeof value == 'boolean'
  else if (schema.type == 'int') {
    ok = typeof value == 'number' && Number.isFinite(value)
         && Number.isInteger(value)
    if (ok && schema.min != null && value < schema.min)
      ok = false
    if (ok && schema.max != null && value > schema.max)
      ok = false
  }
  else if (schema.type == 'float')
    ok = typeof value == 'number' && Number.isFinite(value)
  else if (schema.type == 'str') {
    ok = typeof value == 'string'
    if (ok && Array.isArray(schema.enum))
      ok = schema.enum.includes(value)
  }
  else if (schema.type == 'array') {
    if (schema.mounts)
      ok = validMountList(value)
    else {
      ok = Array.isArray(value)
      if (ok && Array.isArray(schema.items))
        ok = value.every(item => typeof item == 'string'
                                 && schema.items.includes(item))
    }
  }
  else if (schema.type == 'struct') {
    ok = value != null && typeof value == 'object' && Array.isArray(value) == 0
    if (ok && schema.valueType == 'str')
      for (const key of Object.keys(value))
        if (typeof value[key] != 'string') {
          ok = false
          break
        }
  }
  if (ok)
    return { ok: 1 }
  return {
    ok: 0,
    code: OPTION_VALUE_WARNING_CODE,
    message: 'invalid value for option ' + name + ' (expected '
             + expectedText(schema) + ')',
  }
}

export function staticDefault
(name) {
  const schema = optionSchema(name)

  if (schema == null || schema.dynamic == true || Object.hasOwn(schema, 'default') == 0)
    return { has: false }
  return { has: true, value: cloneJson(schema.default) }
}

function validateLayer
(layer, warnings) {
  const out = {}
  const source = layer != null && typeof layer == 'object'
                 && Array.isArray(layer) == 0 ? layer : {}

  for (const key of sortOptionKeys(Object.keys(source))) {
    const value = source[ key ]
    const check = validateOptionValue(key, value)

    if (check.ok == 0) {
      warnings.add(check.code)
      continue
    }
    out[ key ] = cloneJson(value)
  }
  return out
}

function layerSafeValue
(value, sensitive) {
  if (sensitive)
    return true
  let text

  try {
    text = JSON.stringify(value)
  }
  catch {
    return true
  }
  if (typeof text != 'string' || text.length > OPTION_META_MAX_LAYER_STRING)
    return true
  return cloneJson(value)
}

function buildOptionMeta
(effective, layers, candidateKeys) {
  const meta = {}

  for (const key of sortOptionKeys(candidateKeys).slice(0, OPTION_META_MAX_KEYS)) {
    const schema = optionSchema(key)
    const sensitive = isSensitiveOptionName(key)
    const globalHas = Object.hasOwn(layers.global, key)
    const globalInitHas = layers.global_init != null
                          && Object.hasOwn(layers.global_init, key)
    const profileHas = Object.hasOwn(layers.profile, key)
    const initHas = Object.hasOwn(layers.init, key)
    let source = 'default'

    if (initHas)
      source = 'init'
    else if (profileHas)
      source = 'profile'
    else if (globalInitHas)
      source = 'global_init'
    else if (globalHas)
      source = 'global'
    else if (Object.hasOwn(effective, key) || schema != null)
      source = 'default'
    else
      continue
    const effectiveValue = Object.hasOwn(effective, key)
                            ? effective[ key ] : undefined
    const entry = {
      type: schema != null ? schema.type : inferOptionType(effectiveValue),
      source,
      shadowed: false,
      sensitive,
      layers: {},
    }

    if (!sensitive && entry.type == 'null' && globalHas)
      entry.type = inferOptionType(layers.global[ key ])
    else if (!sensitive && entry.type == 'null' && globalInitHas)
      entry.type = inferOptionType(layers.global_init[ key ])
    else if (!sensitive && entry.type == 'null' && profileHas)
      entry.type = inferOptionType(layers.profile[ key ])
    else if (!sensitive && entry.type == 'null' && initHas)
      entry.type = inferOptionType(layers.init[ key ])
    if (schema != null) {
      if (Object.hasOwn(schema, 'default'))
        entry.default = cloneJson(schema.default)
      if (schema.dynamic == true)
        entry.dynamic = true
      if (Array.isArray(schema.enum))
        entry.enum = [ ...schema.enum ]
      if (Array.isArray(schema.items))
        entry.items = [ ...schema.items ]
      if (schema.min != null)
        entry.min = schema.min
      if (schema.max != null)
        entry.max = schema.max
      if (schema.valueType == 'str')
        entry.value_type = 'str'
    }
    if (globalHas)
      entry.layers.global = layerSafeValue(layers.global[ key ], sensitive)
    if (globalInitHas)
      entry.layers.global_init = layerSafeValue(layers.global_init[ key ], sensitive)
    if (profileHas)
      entry.layers.profile = layerSafeValue(layers.profile[ key ], sensitive)
    if (initHas)
      entry.layers.init = layerSafeValue(layers.init[ key ], sensitive)
    const shadowed = (source == 'init' && (profileHas || globalInitHas || globalHas))
                     || (source == 'profile' && (globalInitHas || globalHas))
                     || (source == 'global_init' && globalHas)

    entry.shadowed = shadowed
    meta[ key ] = entry
  }
  return meta
}

// Merge layers with the committed schema: defaults < global < profile < init.
// Invalid known layer values are skipped with the generic
// option_value_invalid warning code and never echoed. Unknown keys are
// preserved. Static defaults materialize into options; dynamic defaults are
// only described in option_meta and never override CLI/derived behavior.
export function mergeOptionLayers
(input = {}) {
  return mergeOptionLayersCore(input, false)
}

// Merge with the global declarative init layer below profile options and
// profile init: defaults < global < global_init < profile < init.
export function mergeOptionLayersWithGlobalInit
(input = {}) {
  return mergeOptionLayersCore(input, true)
}

function mergeOptionLayersCore
(input, withGlobalInit) {
  const warnings = new Set()
  const layers = {
    global: validateLayer(input.global, warnings),
    profile: validateLayer(input.profile, warnings),
    init: validateLayer(input.init, warnings),
  }

  if (withGlobalInit)
    layers.global_init = validateLayer(input.global_init, warnings)
  const effective = {}
  const candidateKeys = new Set()

  for (const key of sortOptionKeys(Object.keys(OPTIONS_SCHEMA))) {
    candidateKeys.add(key)
    const def = staticDefault(key)

    if (def.has)
      effective[ key ] = def.value
  }
  const order = withGlobalInit ? OPTION_LAYERS_WITH_GLOBAL_INIT : OPTION_LAYERS

  for (const name of order) {
    for (const key of Object.keys(layers[ name ])) {
      candidateKeys.add(key)
      effective[ key ] = cloneJson(layers[ name ][ key ])
    }
  }
  for (const key of Object.keys(effective))
    candidateKeys.add(key)
  const options = {}

  for (const key of sortOptionKeys(Object.keys(effective)))
    options[ key ] = effective[ key ]
  // init.json options are persisted into the profile opt table so a repeated
  // run would otherwise show the same init value as a profile layer. Keep option_meta deterministic by hiding
  // profile entries for keys the init layer owns; removing init reveals the
  // persisted profile value again.
  const metaLayers = {
    global: layers.global,
    profile: { ...layers.profile },
    init: layers.init,
  }

  if (withGlobalInit)
    metaLayers.global_init = layers.global_init
  for (const key of Object.keys(layers.init))
    delete metaLayers.profile[ key ]
  const option_meta = buildOptionMeta(options, metaLayers, candidateKeys)

  return {
    options,
    option_meta,
    layers,
    warnings: [ ...warnings ].sort(compareStrings),
  }
}

export function sanitizeOptionMeta
(rawMeta, options) {
  const out = {}

  if (rawMeta == null || typeof rawMeta != 'object' || Array.isArray(rawMeta))
    return out
  const keys = sortOptionKeys(Object.keys(rawMeta)).slice(0, OPTION_META_MAX_KEYS)

  for (const key of keys) {
    const raw = rawMeta[ key ]

    if (typeof key != 'string' || key.length == 0 || key.length > 128
        || /[\u0000-\u001f\u007f]/.test(key)
        || raw == null || typeof raw != 'object' || Array.isArray(raw))
      continue
    const schema = optionSchema(key)
    const sensitive = raw.sensitive === true || isSensitiveOptionName(key)
    const types = [ 'bool', 'int', 'float', 'str', 'array', 'struct', 'null' ]
    const rawType = types.includes(raw.type) ? raw.type
                    : inferOptionType(options ? options[ key ] : undefined)
    const source = OPTION_SOURCES.includes(raw.source) ? raw.source : 'default'
    const entry = {
      type: rawType,
      source,
      shadowed: raw.shadowed === true,
      sensitive,
      layers: {},
    }

    if (raw.default !== undefined) {
      const cloned = cloneJson(raw.default)

      if (cloned !== undefined && sensitive == 0)
        entry.default = cloned
    }
    if (raw.dynamic === true)
      entry.dynamic = true
    if (Array.isArray(raw.enum)) {
      const values = raw.enum.filter(v => typeof v == 'string').slice(0, 32)

      if (values.length)
        entry.enum = values
    }
    if (Array.isArray(raw.items)) {
      const values = raw.items.filter(v => typeof v == 'string').slice(0, 32)

      if (values.length)
        entry.items = values
    }
    if (typeof raw.min == 'number' && Number.isFinite(raw.min))
      entry.min = raw.min
    if (typeof raw.max == 'number' && Number.isFinite(raw.max))
      entry.max = raw.max
    if ((schema != null && schema.valueType == 'str')
        || raw.value_type === 'str')
      entry.value_type = 'str'
    if (raw.layers != null && typeof raw.layers == 'object'
        && Array.isArray(raw.layers) == 0) {
      for (const name of OPTION_LAYERS_WITH_GLOBAL_INIT) {
        if (Object.hasOwn(raw.layers, name) == 0)
          continue
        const value = raw.layers[ name ]

        if (sensitive)
          entry.layers[ name ] = true
        else if (schema != null || value !== undefined)
          entry.layers[ name ] = layerSafeValue(value, false)
      }
    }
    out[ key ] = entry
  }
  return out
}
