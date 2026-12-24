#!/usr/bin/env node

// Self-contained mount candidate/selection helper mirroring the frozen legacy
// Electron Bred mount contract (js/main-code-mounts.mjs). Does not read
// auth/config file contents or execute user init.mjs code.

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
const EXTRAS_OPTION = 'code.mounts.extra'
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

function lexJs
(text)
{
  const tokens = []
  const n = text.length
  let i = 0
  let line = 1

  const isIdStart = ch => /[A-Za-z_$]/.test(ch)
  const isIdPart = ch => /[A-Za-z0-9_$]/.test(ch)

  function regexCanStart
  ()
  {
    const prev = tokens[ tokens.length - 1 ]

    if (prev == null)
      return true
    if (prev.type == 'punct')
      return '([{,;:=!?&|+-*%^~<>'.includes(prev.value)
    if (prev.type == 'name')
      return [ 'return', 'case', 'throw', 'else', 'do', 'typeof', 'instanceof',
               'in', 'of', 'new', 'delete', 'void', 'yield', 'await' ].includes(prev.value)
    return false
  }

  while (i < n) {
    const ch = text[ i ]
    const startLine = line

    if (ch == '\n') {
      line += 1
      i += 1
      continue
    }
    if ([ ' ', '\t', '\r', '\f', '\v', '\ufeff' ].includes(ch)) {
      i += 1
      continue
    }
    if (ch == '/' && text[ i + 1 ] == '/') {
      i += 2
      while (i < n && text[ i ] != '\n')
        i += 1
      continue
    }
    if (ch == '/' && text[ i + 1 ] == '*') {
      i += 2
      while (i < n && (text[ i ] != '*' || text[ i + 1 ] != '/')) {
        if (text[ i ] == '\n')
          line += 1
        i += 1
      }
      i += 2
      continue
    }
    if (ch == '\'' || ch == '"') {
      const res = readQuoted(text, i, ch, line)

      tokens.push({ type: 'string', value: res.value, ok: res.ok, line: startLine })
      i = res.next
      line = res.line
      continue
    }
    if (ch == '`') {
      let j = i + 1
      let ln = line

      while (j < n) {
        if (text[ j ] == '\\') {
          if (text[ j + 1 ] == '\n')
            ln += 1
          j += 2
          continue
        }
        if (text[ j ] == '\n')
          ln += 1
        if (text[ j ] == '`') {
          j += 1
          break
        }
        j += 1
      }
      tokens.push({ type: 'unknown', value: 'template', line: startLine })
      i = j
      line = ln
      continue
    }
    if (isIdStart(ch)) {
      let j = i + 1

      while (j < n && isIdPart(text[ j ]))
        j += 1
      tokens.push({ type: 'name', value: text.slice(i, j), line: startLine })
      i = j
      continue
    }
    if (ch >= '0' && ch <= '9') {
      let j = i + 1

      while (j < n && /[0-9A-Fa-fxXoObBeE._]/.test(text[ j ]))
        j += 1
      const raw = text.slice(i, j)
      const num = Number(raw)

      tokens.push({ type: 'number', value: Number.isNaN(num) ? 0 : num, line: startLine })
      i = j
      continue
    }
    if (ch == '/' && regexCanStart()) {
      let j = i + 1
      let inClass = 0

      while (j < n) {
        if (text[ j ] == '\\') {
          j += 2
          continue
        }
        if (text[ j ] == '\n')
          break
        if (text[ j ] == '[')
          inClass = 1
        else if (text[ j ] == ']')
          inClass = 0
        else if (text[ j ] == '/' && inClass == 0) {
          j += 1
          break
        }
        j += 1
      }
      while (j < n && /[A-Za-z]/.test(text[ j ]))
        j += 1
      tokens.push({ type: 'unknown', value: 'regex', line: startLine })
      i = j
      continue
    }
    tokens.push({ type: 'punct', value: ch, line: startLine })
    i += 1
  }
  return tokens
}

function readQuoted
(text, start, quote, startLine)
{
  let i, line, out

  i = start + 1
  line = startLine
  out = ''
  while (i < text.length) {
    const ch = text[ i ]

    if (ch == quote)
      return { ok: true, value: out, next: i + 1, line }
    if (ch == '\n' || ch == '\r')
      return { ok: false, value: out, next: i, line }
    if (ch == '\\') {
      const esc = text[ i + 1 ]

      if (esc == undefined)
        return { ok: false, value: out, next: i + 1, line }
      if (esc == '\n') {
        line += 1
        i += 2
        continue
      }
      if (esc == '\r') {
        i += (text[ i + 2 ] == '\n') ? 3 : 2
        line += 1
        continue
      }
      if (esc == 'n')
        out += '\n'
      else if (esc == 'r')
        out += '\r'
      else if (esc == 't')
        out += '\t'
      else if (esc == 'b')
        out += '\b'
      else if (esc == 'f')
        out += '\f'
      else if (esc == 'v')
        out += '\v'
      else if (esc == '0')
        out += '\0'
      else if (esc == '\\')
        out += '\\'
      else if (esc == '\'')
        out += '\''
      else if (esc == '"')
        out += '"'
      else if (esc == '`')
        out += '`'
      else if (esc == 'x') {
        const hex = text.slice(i + 2, i + 4)

        if (/^[0-9a-fA-F]{2}$/.test(hex)) {
          out += String.fromCharCode(parseInt(hex, 16))
          i += 2
        }
        else {
          out += 'x'
        }
      }
      else if (esc == 'u') {
        if (text[ i + 2 ] == '{') {
          const end = text.indexOf('}', i + 3)

          if (end > 0) {
            const hex = text.slice(i + 3, end)
            const cp = parseInt(hex, 16)

            if (/^[0-9a-fA-F]+$/.test(hex) && cp <= 0x10ffff) {
              out += String.fromCodePoint(cp)
              i = end - 1
            }
          }
        }
        else {
          const hex = text.slice(i + 2, i + 6)

          if (/^[0-9a-fA-F]{4}$/.test(hex)) {
            out += String.fromCharCode(parseInt(hex, 16))
            i += 4
          }
          else {
            out += 'u'
          }
        }
      }
      else {
        out += esc
      }
      i += 2
      continue
    }
    out += ch
    i += 1
  }
  return { ok: false, value: out, next: i, line }
}

function isPunct
(tok, value)
{
  return tok != null && tok.type == 'punct' && tok.value == value
}

function isName
(tok, value)
{
  return tok != null && tok.type == 'name' && tok.value == value
}

function matchingIndex
(tokens, start, end)
{
  const pairs = { '(': ')', '[': ']', '{': '}' }
  const stack = []
  let i

  i = start
  while (i < end) {
    const t = tokens[ i ]

    if (t.type == 'punct' && pairs[ t.value ] != null) {
      stack.push(pairs[ t.value ])
      i += 1
      continue
    }
    if (t.type == 'punct' && (t.value == ')' || t.value == ']' || t.value == '}')) {
      if (stack.length == 0 || stack[ stack.length - 1 ] != t.value)
        return -1
      stack.pop()
      if (stack.length == 0)
        return i
    }
    i += 1
  }
  return -1
}

function skipDelimited
(tokens, start, end)
{
  const close = matchingIndex(tokens, start, end)

  return close < 0 ? end : close + 1
}

function endsStatementToken
(tok)
{
  if (tok == null)
    return true
  if (tok.type == 'punct')
    return [ '.', '(', '[', '{', ',', ':', '?', '=', '+', '-', '*', '/', '%',
             '&', '|', '^', '!', '~', '<', '>' ].includes(tok.value) == false
  if (tok.type == 'name')
    return [ 'new', 'typeof', 'void', 'delete', 'await', 'yield', 'in', 'of',
             'instanceof', 'as', 'from', 'else', 'do', 'export', 'default',
             'async', 'function', 'class', 'const', 'let', 'var', 'import',
             'return', 'throw', 'case' ].includes(tok.value) == false
  return true
}

function beginsContinuation
(tok)
{
  if (tok == null)
    return false
  if (tok.type == 'punct')
    return [ '.', '(', '[', ',', ':', '?', '=', '+', '-', '*', '/', '%',
             '&', '|', '^', '<', '>' ].includes(tok.value)
  if (tok.type == 'name')
    return [ 'in', 'of', 'instanceof', 'as', 'else', 'catch', 'finally' ].includes(tok.value)
  return false
}

function statementEnd
(tokens, start, end)
{
  let parens, brackets, braces, i

  parens = 0
  brackets = 0
  braces = 0
  i = start
  while (i < end) {
    const t = tokens[ i ]

    if (t.type == 'punct') {
      if (t.value == '(')
        parens += 1
      else if (t.value == ')') {
        if (parens == 0)
          return i
        parens -= 1
      }
      else if (t.value == '[')
        brackets += 1
      else if (t.value == ']') {
        if (brackets == 0)
          return i
        brackets -= 1
      }
      else if (t.value == '{')
        braces += 1
      else if (t.value == '}') {
        if (braces == 0)
          return i
        braces -= 1
      }
      if (parens == 0 && brackets == 0 && braces == 0 && t.value == ';')
        return i + 1
    }
    if (parens == 0 && brackets == 0 && braces == 0 && i + 1 < end) {
      const next = tokens[ i + 1 ]

      if (next.line > t.line && endsStatementToken(t) && beginsContinuation(next) == false)
        return i + 1
    }
    i += 1
  }
  return end
}

function containsEarlyExit
(tokens, start, end)
{
  for (let i = start; i < end; i++) {
    const t = tokens[ i ]

    if (t.type == 'name' && (t.value == 'return' || t.value == 'throw'))
      return true
  }
  return false
}

function skipStatement
(tokens, start, end)
{
  const t = tokens[ start ]

  if (t == null)
    return { next: start, early: false }
  if (isPunct(t, ';'))
    return { next: start + 1, early: false }
  if (isName(t, 'if')) {
    let j, r1, r2, early, next

    j = start + 1
    if (isPunct(tokens[ j ], '('))
      j = skipDelimited(tokens, j, end)
    r1 = skipStatement(tokens, j, end)
    next = r1.next
    early = r1.early
    if (isName(tokens[ next ], 'else')) {
      r2 = skipStatement(tokens, next + 1, end)
      next = r2.next
      early = early || r2.early
    }
    return { next, early }
  }
  if (isName(t, 'for') || isName(t, 'while') || isName(t, 'with')) {
    let j, r

    j = start + 1
    if (isName(t, 'for') && isName(tokens[ j ], 'await'))
      j += 1
    if (isPunct(tokens[ j ], '('))
      j = skipDelimited(tokens, j, end)
    r = skipStatement(tokens, j, end)
    return { next: r.next, early: r.early }
  }
  if (isName(t, 'do')) {
    let r, j

    r = skipStatement(tokens, start + 1, end)
    j = r.next
    if (isName(tokens[ j ], 'while')) {
      j += 1
      if (isPunct(tokens[ j ], '('))
        j = skipDelimited(tokens, j, end)
    }
    if (isPunct(tokens[ j ], ';'))
      j += 1
    return { next: j, early: r.early }
  }
  if (isName(t, 'switch')) {
    let j, close, stop, early

    j = start + 1
    if (isPunct(tokens[ j ], '('))
      j = skipDelimited(tokens, j, end)
    if (isPunct(tokens[ j ], '{')) {
      close = matchingIndex(tokens, j, end)
      stop = close < 0 ? end : close
      early = containsEarlyExit(tokens, j, stop)
      return { next: close < 0 ? end : close + 1, early }
    }
    return { next: j, early: false }
  }
  if (isName(t, 'try')) {
    let j, early, close, stop

    j = start + 1
    early = false
    if (isPunct(tokens[ j ], '{')) {
      close = matchingIndex(tokens, j, end)
      stop = close < 0 ? end : close
      early = early || containsEarlyExit(tokens, j, stop)
      j = close < 0 ? end : close + 1
    }
    if (isName(tokens[ j ], 'catch')) {
      j += 1
      if (isPunct(tokens[ j ], '('))
        j = skipDelimited(tokens, j, end)
      if (isPunct(tokens[ j ], '{')) {
        close = matchingIndex(tokens, j, end)
        stop = close < 0 ? end : close
        early = early || containsEarlyExit(tokens, j, stop)
        j = close < 0 ? end : close + 1
      }
    }
    if (isName(tokens[ j ], 'finally')) {
      j += 1
      if (isPunct(tokens[ j ], '{')) {
        close = matchingIndex(tokens, j, end)
        stop = close < 0 ? end : close
        early = early || containsEarlyExit(tokens, j, stop)
        j = close < 0 ? end : close + 1
      }
    }
    return { next: j, early }
  }
  if (isName(t, 'function') || isName(t, 'class')
      || (isName(t, 'async') && isName(tokens[ start + 1 ], 'function')))
    return { next: statementEnd(tokens, start, end), early: false }
  if (isPunct(t, '{')) {
    const close = matchingIndex(tokens, start, end)
    const stop = close < 0 ? end : close

    return { next: close < 0 ? end : close + 1,
             early: containsEarlyExit(tokens, start, stop) }
  }
  if (isName(t, 'return') || isName(t, 'throw'))
    return { next: statementEnd(tokens, start, end), early: true }
  if (isName(t, 'break') || isName(t, 'continue'))
    return { next: statementEnd(tokens, start, end), early: false }
  return { next: statementEnd(tokens, start, end), early: false }
}

function matchExtraCall
(tokens, start, end)
{
  const t = tokens[ start ]
  const j = start + 3
  let method

  if (t == null || t.type != 'name' || t.value != 'Opt')
    return null
  if (isPunct(tokens[ start + 1 ], '.') == false)
    return null
  if (tokens[ start + 2 ]?.type != 'name')
    return null
  method = tokens[ start + 2 ].value
  if (method != 'set' && method != 'declare')
    return null
  if (isPunct(tokens[ j ], '(') == false)
    return null
  if (tokens[ j + 1 ]?.type != 'string' || tokens[ j + 1 ].ok != true)
    return null
  if (tokens[ j + 1 ].value != EXTRAS_OPTION)
    return null
  if (isPunct(tokens[ j + 2 ], ',') == false)
    return null
  if (method == 'set')
    return { start, valueIndex: j + 3, line: t.line, method }
  if (tokens[ j + 3 ]?.type != 'string' || tokens[ j + 3 ].ok != true)
    return null
  if (tokens[ j + 3 ].value != 'array')
    return null
  if (isPunct(tokens[ j + 4 ], ',') == false)
    return null
  return { start, valueIndex: j + 5, line: t.line, method }
}

function findAllExtraCalls
(tokens)
{
  const out = []

  for (let i = 0; i < tokens.length; i++) {
    const hit = matchExtraCall(tokens, i, tokens.length)

    if (hit != null)
      out.push(hit)
  }
  return out
}

function tryDirectCall
(tokens, start, end)
{
  const hit = matchExtraCall(tokens, start, end)

  if (hit == null)
    return null
  let stmtEnd, parsed, p

  stmtEnd = statementEnd(tokens, start, end)
  try {
    parsed = parseLiteral(tokens, hit.valueIndex)
    p = parsed.next
    if (isPunct(tokens[ p ], ','))
      p += 1
    if (isPunct(tokens[ p ], ')') == false)
      return { hit, stmtEnd, error: new Error('value must be a literal array') }
    let q = p + 1

    while (q < stmtEnd && isPunct(tokens[ q ], ';'))
      q += 1
    if (q < stmtEnd)
      return { hit, stmtEnd, ignored: true }
    if (Array.isArray(parsed.value) == false)
      return { hit, stmtEnd, error: new Error('value must be a literal array') }
    return { hit, stmtEnd, value: parsed.value }
  }
  catch (err) {
    return { hit, stmtEnd, error: err }
  }
}

function walkInitScope
(tokens, start, end, mode, state)
{
  let i, unconditional

  i = start
  unconditional = true
  while (i < end) {
    while (i < end && isPunct(tokens[ i ], ';'))
      i += 1
    if (i >= end)
      break
    const t = tokens[ i ]

    if (mode == 'module' && isName(t, 'export')) {
      let j, isDefault, generator, fnName, k, close

      j = i + 1
      isDefault = false
      if (isName(tokens[ j ], 'default')) {
        isDefault = true
        j += 1
      }
      if (isName(tokens[ j ], 'async'))
        j += 1
      if (isName(tokens[ j ], 'function')) {
        k = j + 1
        generator = false
        if (isPunct(tokens[ k ], '*')) {
          generator = true
          k += 1
        }
        fnName = tokens[ k ]?.type == 'name' ? tokens[ k ].value : null
        if (fnName != null)
          k += 1
        if (isPunct(tokens[ k ], '(')) {
          k = skipDelimited(tokens, k, end)
          if (isPunct(tokens[ k ], '{')) {
            close = matchingIndex(tokens, k, end)
            if (isDefault == false && generator == false && fnName == 'init')
              walkInitScope(tokens, k + 1, close < 0 ? end : close, 'init', state)
            i = close < 0 ? end : close + 1
            continue
          }
        }
      }
    }
    if (mode == 'module' && isName(t, 'import')) {
      i = statementEnd(tokens, i, end)
      continue
    }
    if (isName(t, 'Opt')) {
      const call = tryDirectCall(tokens, i, end)

      if (call != null) {
        if (unconditional && call.ignored != true)
          state.candidates.push(call)
        i = call.stmtEnd
        continue
      }
    }
    const r = skipStatement(tokens, i, end)

    if (r.next <= i) {
      i += 1
      continue
    }
    if (r.early)
      unconditional = false
    i = r.next
  }
}

function parseLiteral
(tokens, start)
{
  let pos

  pos = start
  function lineAt
  (idx)
  {
    return (tokens[ idx ] || tokens[ tokens.length - 1 ] || { line: 1 }).line
  }
  function fail
  (msg)
  {
    throw new Error('line ' + lineAt(pos) + ': ' + msg)
  }
  function value
  ()
  {
    const tok = tokens[ pos ]

    if (tok == null)
      fail('unexpected end of file')
    if (tok.type == 'string' && tok.ok) {
      pos += 1
      return tok.value
    }
    if (tok.type == 'number') {
      pos += 1
      return tok.value
    }
    if (tok.type == 'name') {
      if (tok.value == 'true') {
        pos += 1
        return true
      }
      if (tok.value == 'false') {
        pos += 1
        return false
      }
      if (tok.value == 'null') {
        pos += 1
        return null
      }
      fail('non-literal value')
    }
    if (tok.type == 'punct' && tok.value == '-') {
      pos += 1
      const nt = tokens[ pos ]

      if (nt && nt.type == 'number') {
        pos += 1
        return -nt.value
      }
      fail('non-literal unary value')
    }
    if (tok.type == 'punct' && tok.value == '[')
      return array()
    if (tok.type == 'punct' && tok.value == '{')
      return object()
    fail('non-literal value')
  }
  function array
  ()
  {
    const out = []

    pos += 1
    if (tokens[ pos ]?.type == 'punct' && tokens[ pos ].value == ']') {
      pos += 1
      return out
    }
    while (pos < tokens.length) {
      out.push(value())
      const sep = tokens[ pos ]

      if (sep?.type == 'punct' && sep.value == ',') {
        pos += 1
        if (tokens[ pos ]?.type == 'punct' && tokens[ pos ].value == ']') {
          pos += 1
          return out
        }
        continue
      }
      if (sep?.type == 'punct' && sep.value == ']') {
        pos += 1
        return out
      }
      fail('expected , or ]')
    }
    fail('unterminated array')
  }
  function object
  ()
  {
    const out = {}

    pos += 1
    if (tokens[ pos ]?.type == 'punct' && tokens[ pos ].value == '}') {
      pos += 1
      return out
    }
    while (pos < tokens.length) {
      const keyTok = tokens[ pos ]
      let key

      if (keyTok?.type == 'string' && keyTok.ok)
        key = keyTok.value
      else if (keyTok?.type == 'name')
        key = keyTok.value
      else
        fail('expected object key')
      pos += 1
      if (tokens[ pos ]?.type != 'punct' || tokens[ pos ].value != ':')
        fail('expected : in object')
      pos += 1
      Object.defineProperty(out, key, { value: value(), enumerable: true, writable: true, configurable: true })
      const sep = tokens[ pos ]

      if (sep?.type == 'punct' && sep.value == ',') {
        pos += 1
        if (tokens[ pos ]?.type == 'punct' && tokens[ pos ].value == '}') {
          pos += 1
          return out
        }
        continue
      }
      if (sep?.type == 'punct' && sep.value == '}') {
        pos += 1
        return out
      }
      fail('expected , or }')
    }
    fail('unterminated object')
  }
  const result = value()

  return { value: result, next: pos }
}

export
function extractInitExtrasDetailed
(text, source)
{
  const prefix = source ? source + ': ' : ''
  const tokens = lexJs(String(text))
  const state = { candidates: [] }
  const warnings = []

  walkInitScope(tokens, 0, tokens.length, 'module', state)
  const accepted = new Set(state.candidates.map(c => c.hit.start))

  for (const raw of findAllExtraCalls(tokens)) {
    if (accepted.has(raw.start) == false)
      warnings.push(prefix + EXTRAS_OPTION + ' at line ' + raw.line +
                    ' is not a direct unconditional assignment and was ignored')
  }
  if (state.candidates.length == 0)
    return { extras: [], warnings }
  const values = []

  for (const c of state.candidates) {
    if (c.error != null) {
      const line = tokens[ c.hit.valueIndex ]?.line || c.hit.line

      throw new Error(prefix + EXTRAS_OPTION + ' at line ' + line + ': ' + c.error.message)
    }
    values.push(c.value)
  }
  if (values.length > 1) {
    const first = JSON.stringify(values[ 0 ])
    const conflict = values.some(v => JSON.stringify(v) != first)

    if (conflict) {
      const lines = state.candidates.map(c => c.hit.line).join(', ')

      warnings.push(prefix + EXTRAS_OPTION + ' has multiple conflicting assignments at lines ' +
                    lines + ' and was ignored')
      return { extras: [], warnings }
    }
  }
  return { extras: values[ 0 ], warnings }
}

export
function extractInitExtras
(text, source)
{
  return extractInitExtrasDetailed(text, source).extras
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
  --work DIR          working directory (required; absolute or ~/)
  --home DIR          home directory (default: $HOME)
  --data-dir DIR      private data dir (default: Electron code-data path)
  --auth-path PATH    auth mount path; never read (default: ~/.local/share/opencode/auth.json)
  --worktree-dir DIR  worktree dir mounted rw at the same path
  --selected VALUE    JSON array, null, or file containing JSON
  --extra-json JSON   extra entries JSON array (repeatable)
  --extra-file FILE   JSON file with extra entries (repeatable)
  --extra-init FILE   extract unconditional top-level/exported init literal
                      Opt.set/Opt.declare('code.mounts.extra', [...]) (repeatable)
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
    if (arg == '--work' || arg == '--working-dir') {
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
    if (arg == '--extra-init' || arg == '--init-file' || arg == '--init') {
      opts.extraSources.push({ kind: 'init', value: need(i, arg) })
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
      else {
        const label = '--extra-init'
        const path = resolveInputPath(src.value, label, home)
        const text = readInputFile(path, label, authPath)

        source = label + ' ' + path
        try {
          const result = extractInitExtrasDetailed(text, source)

          for (const warning of result.warnings)
            Process.stderr.write('trich-mounts: warning: ' + warning + '\n')
          entries = result.extras
        }
        catch (err) {
          throw new CliError(err?.message || String(err), 2)
        }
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
  const electronRoot = Process.env.TRICH_ELECTRON_ROOT
                         ? Path.resolve(Process.env.TRICH_ELECTRON_ROOT)
                         : Path.join(Os.homedir(), 'src', 'bred')
  const versionFile = Path.join(electronRoot, 'ext/code/lib/opencode/version.json')
  const packageFile = Path.join(electronRoot, 'ext/code/package.json')
  let version

  try {
    const data = JSON.parse(Fs.readFileSync(versionFile, 'utf8'))

    if (typeof data.version == 'string' && data.version.length > 0)
      version = data.version
  }
  catch {
  }
  if (version == null) {
    try {
      const pkg = JSON.parse(Fs.readFileSync(packageFile, 'utf8'))
      const dep = pkg.dependencies && pkg.dependencies['@opencode/client']

      if (typeof dep == 'string' && dep.length > 0)
        version = dep
    }
    catch {
    }
  }
  if (version == null)
    throw new CliError('missing --data-dir and cannot resolve OpenCode version from ' +
                       versionFile + ' or ' + packageFile, 2)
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
    throw new CliError('missing --work DIR', 2)
  const workingDir = validateMountPath(opts.work, '--work', home)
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
