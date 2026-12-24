// Frozen oracle adapter for trich-mounts-check.sh.
//
// Default mode loads recorded expectations from
// fixtures/trich-mounts-oracle.json and launches no legacy JS.
// --legacy-oracle compares the frozen expectations with the legacy
// js/main-code-mounts.mjs module; --update-oracle re-records the fixture.

import Assert from 'node:assert/strict'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { pathToFileURL } from 'node:url'

const FROZEN_FUNCTIONS = [
  'containerHome',
  'containerAuthPath',
  'worktreeRoot',
  'candidateList',
  'references',
  'argList',
]

const TOKEN_KEYS = [
  'FX', 'OUT', 'ROOT', 'TMP', 'H2', 'W2', 'WT', 'H', 'W', 'D', 'A',
]

function tokensFromEnv
(env)
{
  const tokens = {}

  for (const key of TOKEN_KEYS) {
    if (env[ key ] && env[ key ] !== '/')
      tokens[ key ] = env[ key ]
  }
  return tokens
}

function orderedTokens
(tokens)
{
  return Object.entries(tokens).sort((a, b) => b[1].length - a[1].length)
}

function applyTokens
(value, ordered)
{
  let out = value

  for (const [ key, tokenValue ] of ordered)
    out = out.split(tokenValue).join('{{' + key + '}}')
  return out
}

function restoreTokens
(value, ordered)
{
  let out = value

  for (const [ key, tokenValue ] of ordered)
    out = out.split('{{' + key + '}}').join(tokenValue)
  return out
}

function mapStrings
(value, fn)
{
  if (typeof value == 'string')
    return fn(value)
  if (Array.isArray(value))
    return value.map(item => mapStrings(item, fn))
  if (value && typeof value == 'object') {
    const out = {}

    for (const key of Object.keys(value))
      out[ fn(key) ] = mapStrings(value[ key ], fn)
    return out
  }
  return value
}

function normalizeValue
(value, ordered)
{
  return mapStrings(value, s => applyTokens(s, ordered))
}

function restoreValue
(value, ordered)
{
  return mapStrings(value, s => restoreTokens(s, ordered))
}

function canonical
(value, ordered)
{
  if (value === undefined)
    return { t: 'undefined' }
  if (typeof value == 'function')
    return { t: 'function', name: value.name || 'anonymous', src: String(value) }
  if (typeof value == 'string')
    return { t: 'string', v: applyTokens(value, ordered) }
  if (value === null || typeof value != 'object')
    return { t: typeof value, v: value }
  if (Array.isArray(value))
    return { t: 'array', v: value.map(item => canonical(item, ordered)) }
  return {
    t: 'object',
    v: Object.keys(value).sort().map(key =>
      [ key, canonical(value[ key ], ordered) ]),
  }
}

function callKey
(name, args, ordered)
{
  return name + ':' + JSON.stringify(canonical(args, ordered))
}

function readFixture
(fixturePath)
{
  if (!Fs.existsSync(fixturePath))
    return {
      schema: 'trich-mounts-oracle/v1',
      recorded: null,
      legacy_file: 'js/main-code-mounts.mjs',
      legacy_commit: null,
      expectations: {},
    }
  return JSON.parse(Fs.readFileSync(fixturePath, 'utf8'))
}

export
async function loadOracle
({ mode = 'frozen', legacyPath, fixturePath, tokens, env = Process.env })
{
  if (!fixturePath)
    throw new Error('loadOracle needs fixturePath')
  const ordered = orderedTokens(tokens || tokensFromEnv(env))
  const fixture = readFixture(fixturePath)
  let legacy = null

  if (mode == 'legacy' || mode == 'update') {
    if (!legacyPath || !Fs.existsSync(legacyPath))
      throw new Error('legacy oracle module missing: ' + String(legacyPath))
    legacy = await import(pathToFileURL(legacyPath).href)
  }

  if (![ 'frozen', 'legacy', 'update' ].includes(mode))
    throw new Error('unknown oracle mode: ' + mode)
  if (!fixture.expectations || typeof fixture.expectations != 'object')
    throw new Error('invalid oracle fixture ' + fixturePath)

  const dirty = { value: false }

  if (mode == 'update') {
    fixture.schema = 'trich-mounts-oracle/v1'
    fixture.recorded = new Date().toISOString().slice(0, 10)
    fixture.legacy_file = 'js/main-code-mounts.mjs'
    Process.on('exit', () => {
      if (!dirty.value)
        return
      Fs.mkdirSync(Path.dirname(fixturePath), { recursive: true })
      Fs.writeFileSync(fixturePath, JSON.stringify(fixture, null, 2) + '\n')
    })
  }

  const oracle = {}

  for (const name of FROZEN_FUNCTIONS) {
    oracle[ name ] = (...args) => {
      const key = callKey(name, args, ordered)
      const stored = fixture.expectations[ key ]

      if (mode == 'update') {
        if (typeof legacy[ name ] != 'function')
          throw new Error('legacy oracle missing function ' + name)
        const result = legacy[ name ](...args)

        fixture.expectations[ key ] = normalizeValue(result, ordered)
        dirty.value = true
        return result
      }

      if (mode == 'legacy') {
        if (typeof legacy[ name ] != 'function')
          throw new Error('legacy oracle missing function ' + name)
        const live = legacy[ name ](...args)
        const liveNormalized = normalizeValue(live, ordered)

        if (stored === undefined)
          throw new Error('missing frozen oracle expectation for ' + name +
            ' (run trich-mounts-check.sh --update-oracle)')
        Assert.deepStrictEqual(liveNormalized, stored,
          'legacy oracle differs from frozen fixture: ' + name)
        return live
      }

      if (stored === undefined)
        throw new Error('missing frozen oracle expectation for ' + name +
          ' (run trich-mounts-check.sh --update-oracle with the legacy checkout)')
      return restoreValue(stored, ordered)
    }
  }
  return oracle
}
