#!/usr/bin/env node

// Deterministic stdio JSON-RPC mock LSP fixture (test-only, no runtime
// dependency of the service). Modes: ok, empty, unsupported, hang, crash, deny
// selected by --mode or MOCK_LSP_MODE. Optional --hang-stage/-crash-stage
// init|request and --pid-file PATH (for orphan-process checks).

import { spawn } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath, pathToFileURL } from 'node:url'

function parseArgs(argv) {
  const out = {
    mode: Process.env.MOCK_LSP_MODE || 'ok',
    hangStage: Process.env.MOCK_LSP_HANG_STAGE || 'init',
    crashStage: Process.env.MOCK_LSP_CRASH_STAGE || 'init',
    pidFile: Process.env.MOCK_LSP_PID_FILE || '',
    childPidFile: Process.env.MOCK_LSP_CHILD_PID_FILE || '',
    envOut: Process.env.MOCK_LSP_ENV_OUT || '',
    stderrText: Process.env.MOCK_LSP_STDERR_TEXT || '',
  }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    if (a === '--mode' && i + 1 < argv.length)
      out.mode = argv[++i]
    else if (a === '--hang-stage' && i + 1 < argv.length)
      out.hangStage = argv[++i]
    else if (a === '--crash-stage' && i + 1 < argv.length)
      out.crashStage = argv[++i]
    else if (a === '--pid-file' && i + 1 < argv.length)
      out.pidFile = argv[++i]
    else if (a === '--child-pid-file' && i + 1 < argv.length)
      out.childPidFile = argv[++i]
    else if (a === '--env-out' && i + 1 < argv.length)
      out.envOut = argv[++i]
    else if (a === '--stderr-text' && i + 1 < argv.length)
      out.stderrText = argv[++i]
    else if (a.startsWith('--mode='))
      out.mode = a.slice('--mode='.length)
    else if (a.startsWith('--hang-stage='))
      out.hangStage = a.slice('--hang-stage='.length)
    else if (a.startsWith('--crash-stage='))
      out.crashStage = a.slice('--crash-stage='.length)
    else if (a.startsWith('--pid-file='))
      out.pidFile = a.slice('--pid-file='.length)
    else if (a.startsWith('--child-pid-file='))
      out.childPidFile = a.slice('--child-pid-file='.length)
    else if (a.startsWith('--env-out='))
      out.envOut = a.slice('--env-out='.length)
    else if (a.startsWith('--stderr-text='))
      out.stderrText = a.slice('--stderr-text='.length)
  }
  return out
}

const opts = parseArgs(Process.argv.slice(2))
if (opts.pidFile) {
  try {
    Fs.mkdirSync(Path.dirname(opts.pidFile), { recursive: true })
    Fs.writeFileSync(opts.pidFile, String(Process.pid), { mode: 0o600 })
  }
  catch {}
}

if (opts.childPidFile) {
  try {
    // Child stays in the mock's process group so service process-group kill
    // cleanup can be verified (no orphan grandchildren).
    const child = spawn(Process.execPath, [ '-e', 'setInterval(()=>{}, 1000)' ], { stdio: 'ignore' })

    Fs.mkdirSync(Path.dirname(opts.childPidFile), { recursive: true })
    Fs.writeFileSync(opts.childPidFile, String(child.pid), { mode: 0o600 })
  }
  catch {}
}

if (opts.stderrText)
  Process.stderr.write(opts.stderrText + '\n')

if (opts.envOut) {
  try {
    Fs.mkdirSync(Path.dirname(opts.envOut), { recursive: true })
    Fs.writeFileSync(opts.envOut, JSON.stringify({
      hasSecretToken: Boolean(Process.env.LSP_SECRET_SENTINEL || Process.env.TRICH_TOKEN),
      hasSecretPassword: Boolean(Process.env.LSP_PASSWORD_SENTINEL),
      safe: Process.env.MOCK_SAFE_ENV || null,
      args: Process.argv.slice(2),
    }), { mode: 0o600 })
  }
  catch {}
}

const docs = new Map()
const roots = []
let queryCount = 0
let hangTripped = false

function send(obj) {
  const body = Buffer.from(JSON.stringify(obj), 'utf8')
  const header = Buffer.from(`Content-Length: ${body.length}\r\n\r\n`, 'utf8')

  Process.stdout.write(Buffer.concat([ header, body ]))
}

function sendResult(id, result) {
  send({ jsonrpc: '2.0', id, result })
}

function sendError(id, code, message) {
  send({ jsonrpc: '2.0', id, error: { code, message } })
}

function uriToPath(uri) {
  try {
    return fileURLToPath(uri)
  }
  catch {
    return null
  }
}

function extOf(p) {
  const i = p.lastIndexOf('.')

  return i >= 0 ? p.slice(i).toLowerCase() : ''
}

function isSupportedExt(ext) {
  return [ '.c', '.h', '.cc', '.cpp', '.hpp', '.go', '.js', '.jsx', '.mjs', '.cjs', '.ts', '.tsx', '.py' ].includes(ext)
}

function skipDirName(name) {
  return [ '.git', 'node_modules', 'vendor', 'third_party', 'dist', 'build', 'target', '.cache', '__pycache__', '.venv', 'venv' ].includes(name)
}

function collectDiskFiles(dir, out, seen, depth) {
  if (out.length >= 1000 || depth > 12)
    return
  let entries

  try {
    entries = Fs.readdirSync(dir, { withFileTypes: true })
  }
  catch {
    return
  }
  entries.sort((a, b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0)
  for (const de of entries) {
    if (out.length >= 1000)
      return
    const full = Path.join(dir, de.name)

    if (de.isSymbolicLink())
      continue
    if (de.isDirectory()) {
      if (!skipDirName(de.name))
        collectDiskFiles(full, out, seen, depth + 1)
    }
    else if (de.isFile() && isSupportedExt(extOf(de.name)) && !seen.has(full))
      out.push(full)
  }
}

function sourceList() {
  const out = []
  const seenPaths = new Set()
  const docEntries = [ ...docs.entries() ].sort((a, b) => a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)

  for (const [ uri, doc ] of docEntries) {
    const p = uriToPath(uri)

    if (p && isSupportedExt(extOf(p))) {
      seenPaths.add(p)
      out.push({ uri, path: p, text: doc.text, ext: extOf(p) })
    }
  }
  const disk = []

  for (const r of roots)
    collectDiskFiles(r, disk, seenPaths, 0)
  disk.sort((a, b) => a < b ? -1 : a > b ? 1 : 0)
  for (const p of disk) {
    if (seenPaths.has(p))
      continue
    let text

    try {
      const st = Fs.statSync(p)

      if (!st.isFile() || st.size > 4 * 1024 * 1024)
        continue
      text = Fs.readFileSync(p, 'utf8')
    }
    catch {
      continue
    }
    if (text.includes('\u0000'))
      continue
    out.push({ uri: pathToFileURL(p).href, path: p, text, ext: extOf(p) })
  }
  return out
}

function lineTextAt(text, line) {
  const lines = text.split('\n')

  if (line < 0 || line >= lines.length)
    return ''
  return lines[line].replace(/\r$/, '')
}

function identChar(c) {
  return c !== undefined && /[A-Za-z0-9_$]/.test(c)
}

function wordAt(text, line, character) {
  const ln = lineTextAt(text, line)

  if (!ln)
    return ''
  let i = Math.max(0, Math.min(character, ln.length - 1))

  if (!identChar(ln[i])) {
    if (identChar(ln[i + 1]))
      i++
    else if (identChar(ln[i - 1]))
      i--
    else
      return ''
  }
  let s = i

  while (s > 0 && identChar(ln[s - 1]))
    s--
  let e = i

  while (e + 1 < ln.length && identChar(ln[e + 1]))
    e++
  return ln.slice(s, e + 1)
}

function escapeRe(s) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function defLineInfo(line, word, ext) {
  const trimmed = line.trim()

  if (!trimmed || !new RegExp(`(^|[^A-Za-z0-9_])${escapeRe(word)}([^A-Za-z0-9_]|$)`).test(trimmed))
    return null
  const idx = trimmed.search(new RegExp(`(^|[^A-Za-z0-9_])${escapeRe(word)}([^A-Za-z0-9_]|$)`))

  if (idx < 0)
    return null
  // Compute the 0-based character of the word in the original line (JS UTF-16 units).
  const pre = line.slice(0, line.indexOf(trimmed) + idx + (idx > 0 && !/[A-Za-z0-9_]/.test(trimmed[idx]) ? 1 : 0))
  const character = pre.endsWith(word) ? pre.length - word.length : line.indexOf(trimmed) + idx
  const offset = line.indexOf(word, Math.max(0, line.indexOf(trimmed) + idx))
  const charPos = offset >= 0 ? offset : character
  const kindMap = extKind(ext)

  if (kindMap === 'c') {
    if (/^#\s*define\s+/.test(trimmed)) {
      const m = /^#\s*define\s+([A-Za-z_]\w*)/.exec(trimmed)

      if (m && m[1] === word)
        return { line, char: charPos, kind: 'macro', role: 'definition' }
      return null
    }
    const fn = new RegExp(`^\\s*[A-Za-z_][\\w\\s\\*]*\\b${escapeRe(word)}\\s*\\(`)
    const struct = new RegExp(`^\\s*(?:struct|union|enum|typedef)\\b[^;]*\\b${escapeRe(word)}\\b`)
    const varDef = new RegExp(`^\\s*(?:static\\s+)?[A-Za-z_][\\w\\s\\*]*\\b${escapeRe(word)}\\s*(?:=|\\[)`)

    if (fn.test(line)) {
      if (/^\s*(?:if|for|while|switch|return|else)\b/.test(line))
        return null
      return { line, char: charPos, kind: 'function', role: /\{\s*$/.test(trimmed) || trimmed.includes('{') ? 'definition' : 'declaration' }
    }
    if (struct.test(line))
      return { line, char: charPos, kind: 'type', role: 'definition' }
    if (varDef.test(line))
      return { line, char: charPos, kind: 'variable', role: 'definition' }
    return null
  }
  if (kindMap === 'go') {
    if (new RegExp(`^\\s*func\\s+(?:\\([^)]*\\)\\s*)?${escapeRe(word)}\\s*\\(`).test(line))
      return { line, char: charPos, kind: 'function', role: 'definition' }
    if (new RegExp(`^\\s*type\\s+${escapeRe(word)}\\b`).test(line))
      return { line, char: charPos, kind: 'type', role: 'definition' }
    if (new RegExp(`^\\s*(?:var|const)\\s+${escapeRe(word)}\\b`).test(line))
      return { line, char: charPos, kind: trimmed.startsWith('const') ? 'constant' : 'variable', role: 'definition' }
    return null
  }
  if (kindMap === 'js') {
    if (new RegExp(`^\\s*(?:export\\s+)?(?:async\\s+)?function\\s+${escapeRe(word)}\\b`).test(line))
      return { line, char: charPos, kind: 'function', role: 'definition' }
    if (new RegExp(`^\\s*(?:export\\s+)?(?:const|let|var)\\s+${escapeRe(word)}\\s*=`).test(line))
      return { line, char: charPos, kind: 'variable', role: 'definition' }
    if (new RegExp(`^\\s*(?:export\\s+)?class\\s+${escapeRe(word)}\\b`).test(line))
      return { line, char: charPos, kind: 'class', role: 'definition' }
    if (new RegExp(`^\\s*(?:export\\s+)?(?:type|interface)\\s+${escapeRe(word)}\\b`).test(line))
      return { line, char: charPos, kind: 'type', role: 'definition' }
    return null
  }
  if (kindMap === 'py') {
    if (new RegExp(`^\\s*def\\s+${escapeRe(word)}\\s*\\(`).test(line))
      return { line, char: charPos, kind: 'function', role: 'definition' }
    if (new RegExp(`^\\s*class\\s+${escapeRe(word)}\\b`).test(line))
      return { line, char: charPos, kind: 'class', role: 'definition' }
    if (new RegExp(`^${escapeRe(word)}\\s*=`).test(line))
      return { line, char: charPos, kind: 'variable', role: 'definition' }
    return null
  }
  return null
}

function extKind(ext) {
  if (ext === '.c' || ext === '.h' || ext === '.cc' || ext === '.cpp' || ext === '.hpp')
    return 'c'
  if (ext === '.go')
    return 'go'
  if (ext === '.js' || ext === '.jsx' || ext === '.mjs' || ext === '.cjs' || ext === '.ts' || ext === '.tsx')
    return 'js'
  if (ext === '.py')
    return 'py'
  return ''
}

function findDefinition(word) {
  let best = null

  for (const src of sourceList()) {
    const lines = src.text.split('\n')

    for (let i = 0; i < lines.length; i++) {
      const info = defLineInfo(lines[i].replace(/\r$/, ''), word, src.ext)

      if (!info)
        continue
      const loc = {
        uri: src.uri,
        range: {
          start: { line: i, character: info.char },
          end: { line: i, character: info.char + word.length },
        },
      }

      if (info.role === 'definition')
        return loc
      if (!best)
        best = loc
    }
  }
  return best
}

function allOccurrences(word, includeDeclaration) {
  const re = new RegExp(`(^|[^A-Za-z0-9_])(${escapeRe(word)})([^A-Za-z0-9_]|$)`, 'g')
  const out = []

  for (const src of sourceList()) {
    const lines = src.text.split('\n')

    for (let i = 0; i < lines.length && out.length < 200; i++) {
      const line = lines[i].replace(/\r$/, '')
      const info = defLineInfo(line, word, src.ext)

      if (info && !includeDeclaration && (info.role === 'definition' || info.role === 'declaration'))
        continue
      re.lastIndex = 0
      let m

      while ((m = re.exec(line)) !== null && out.length < 200) {
        const startChar = m.index + m[1].length

        out.push({
          uri: src.uri,
          range: {
            start: { line: i, character: startChar },
            end: { line: i, character: startChar + word.length },
          },
        })
      }
    }
  }
  return out
}

const kindNumber = {
  function: 12, method: 6, class: 5, type: 26, struct: 23,
  variable: 13, constant: 14, macro: 14,
}

function scanDefinitions(source, queryLower) {
  const out = []
  const lines = source.text.split('\n')
  const kind = extKind(source.ext)

  for (let i = 0; i < lines.length && out.length < 100; i++) {
    const line = lines[i].replace(/\r$/, '')
    let names = []

    if (kind === 'c') {
      let m = /^\s*#\s*define\s+([A-Za-z_]\w*)/.exec(line)

      if (m)
        names = [ [ m[1], 'macro', 'definition' ] ]
      else if (!/^\s*(?:if|for|while|switch|return|else|case)\b/.test(line)) {
        m = /^\s*(?:static\s+|extern\s+|const\s+)?[A-Za-z_][\w\s\*]*\b([A-Za-z_]\w*)\s*\(/.exec(line)
        if (m && !/^#/.test(line))
          names = [ [ m[1], 'function', line.trim().endsWith(';') && !line.includes('{') ? 'declaration' : 'definition' ] ]
        if (names.length === 0) {
          m = /^\s*(?:struct|union|enum|typedef)\b[^;]*\b([A-Za-z_]\w*)\b/.exec(line)
          if (m)
            names = [ [ m[1], 'type', 'definition' ] ]
        }
      }
    }
    else if (kind === 'go') {
      let m = /^\s*func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)\s*\(/.exec(line)

      if (m)
        names = [ [ m[1], 'function', 'definition' ] ]
      else if ((m = /^\s*type\s+([A-Za-z_]\w*)\b/.exec(line)))
        names = [ [ m[1], 'type', 'definition' ] ]
      else if ((m = /^\s*(?:var|const)\s+([A-Za-z_]\w*)\b/.exec(line)))
        names = [ [ m[1], line.trim().startsWith('const') ? 'constant' : 'variable', 'definition' ] ]
    }
    else if (kind === 'js') {
      let m = /^\s*(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$]\w*)/.exec(line)

      if (m)
        names = [ [ m[1], 'function', 'definition' ] ]
      else if ((m = /^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$]\w*)\s*=/.exec(line)))
        names = [ [ m[1], 'variable', 'definition' ] ]
      else if ((m = /^\s*(?:export\s+)?class\s+([A-Za-z_$]\w*)/.exec(line)))
        names = [ [ m[1], 'class', 'definition' ] ]
      else if ((m = /^\s*(?:export\s+)?(?:type|interface)\s+([A-Za-z_$]\w*)/.exec(line)))
        names = [ [ m[1], 'type', 'definition' ] ]
    }
    else if (kind === 'py') {
      let m = /^\s*def\s+([A-Za-z_]\w*)\s*\(/.exec(line)

      if (m)
        names = [ [ m[1], 'function', 'definition' ] ]
      else if ((m = /^\s*class\s+([A-Za-z_]\w*)/.exec(line)))
        names = [ [ m[1], 'class', 'definition' ] ]
    }
    for (const [ name, k, role ] of names) {
      if (queryLower && !name.toLowerCase().includes(queryLower))
        continue
      const char = line.indexOf(name)

      if (char < 0)
        continue
      out.push({
        name,
        kind: kindNumber[k] || 12,
        containerName: '',
        location: {
          uri: source.uri,
          range: {
            start: { line: i, character: char },
            end: { line: i, character: char + name.length },
          },
        },
      })
    }
  }
  return out
}

function handleQuery(id, method, params) {
  queryCount++
  if (opts.mode === 'hang') {
    if (opts.hangStage === 'request' && !hangTripped) {
      hangTripped = true
      return
    }
  }
  if (opts.mode === 'crash') {
    if (opts.crashStage === 'request') {
      Process.exit(2)
    }
  }
  if (opts.mode === 'deny') {
    sendError(id, -32603, 'denied')
    return
  }
  if (opts.mode === 'unsupported') {
    sendError(id, -32601, 'method not found')
    return
  }
  if (opts.mode === 'empty') {
    if (method === 'workspace/symbol' || method === 'textDocument/references')
      sendResult(id, [])
    else
      sendResult(id, null)
    return
  }
  if (method === 'textDocument/definition') {
    const uri = params?.textDocument?.uri
    const line = params?.position?.line ?? 0
    const character = params?.position?.character ?? 0
    const text = uri && docs.has(uri) ? docs.get(uri).text : (uri && uriToPath(uri) ? safeRead(uriToPath(uri)) : '')

    if (!text) {
      sendResult(id, null)
      return
    }
    const word = wordAt(text, line, character)

    if (!word) {
      sendResult(id, null)
      return
    }
    const loc = findDefinition(word)

    sendResult(id, loc || null)
    return
  }
  if (method === 'textDocument/references') {
    const uri = params?.textDocument?.uri
    const line = params?.position?.line ?? 0
    const character = params?.position?.character ?? 0
    const includeDeclaration = params?.context?.includeDeclaration === true
    const text = uri && docs.has(uri) ? docs.get(uri).text : (uri && uriToPath(uri) ? safeRead(uriToPath(uri)) : '')

    if (!text) {
      sendResult(id, [])
      return
    }
    const word = wordAt(text, line, character)

    if (!word) {
      sendResult(id, [])
      return
    }
    sendResult(id, allOccurrences(word, includeDeclaration))
    return
  }
  if (method === 'workspace/symbol') {
    const query = String(params?.query || '').toLowerCase()
    const out = []

    if (query) {
      for (const src of sourceList()) {
        const defs = scanDefinitions(src, query)

        for (const d of defs) {
          if (out.length >= 100)
            break
          out.push(d)
        }
        if (out.length >= 100)
          break
      }
    }
    sendResult(id, out)
    return
  }
  sendError(id, -32601, 'method not found')
}

function safeRead(p) {
  try {
    const st = Fs.statSync(p)

    if (!st.isFile() || st.size > 4 * 1024 * 1024)
      return ''
    const text = Fs.readFileSync(p, 'utf8')

    return text.includes('\u0000') ? '' : text
  }
  catch {
    return ''
  }
}

function handleMessage(msg) {
  if (!msg || typeof msg !== 'object')
    return
  const method = msg.method

  if (method === 'exit') {
    Process.exit(0)
  }
  if (method === 'shutdown') {
    if (msg.id !== undefined)
      sendResult(msg.id, null)
    return
  }
  if (method === 'initialize') {
    if (opts.mode === 'crash' && opts.crashStage === 'init')
      Process.exit(2)
    if (opts.mode === 'hang' && opts.hangStage === 'init')
      return
    if (opts.mode === 'deny') {
      sendError(msg.id, -32603, 'denied')
      return
    }
    if (typeof msg.params?.rootUri === 'string') {
      const p = uriToPath(msg.params.rootUri)

      if (p)
        roots.push(p)
    }
    if (Array.isArray(msg.params?.workspaceFolders)) {
      for (const f of msg.params.workspaceFolders) {
        if (typeof f?.uri === 'string') {
          const p = uriToPath(f.uri)

          if (p && !roots.includes(p))
            roots.push(p)
        }
      }
    }
    if (roots.length === 0)
      roots.push(Process.cwd())
    if (opts.mode === 'unsupported') {
      sendResult(msg.id, { capabilities: {} })
      return
    }
    sendResult(msg.id, {
      capabilities: {
        positionEncoding: 'utf-16',
        definitionProvider: true,
        referencesProvider: true,
        workspaceSymbolProvider: true,
        textDocumentSync: 1,
      },
    })
    return
  }
  if (method === 'textDocument/didOpen') {
    const td = msg.params?.textDocument

    if (td && typeof td.uri === 'string' && typeof td.text === 'string') {
      docs.set(td.uri, {
        text: td.text,
        version: td.version ?? 1,
        languageId: td.languageId || '',
      })
    }
    return
  }
  if (method === 'textDocument/didChange') {
    const uri = msg.params?.textDocument?.uri

    if (typeof uri === 'string' && Array.isArray(msg.params?.contentChanges)) {
      const prev = docs.get(uri) || { text: '', version: 0, languageId: '' }
      const change = msg.params.contentChanges[msg.params.contentChanges.length - 1]

      if (change && typeof change.text === 'string') {
        docs.set(uri, {
          text: change.text,
          version: msg.params?.textDocument?.version ?? prev.version + 1,
          languageId: prev.languageId,
        })
      }
    }
    return
  }
  if (typeof msg.id === 'undefined') {
    // Notification (initialized, $/cancelRequest, ...): ignore.
    return
  }
  handleQuery(msg.id, method, msg.params)
}

let buf = Buffer.alloc(0)
let expected = -1
const HEADER_LIMIT = 64 * 1024
const BODY_LIMIT = 8 * 1024 * 1024

Process.stdin.on('data', chunk => {
  buf = Buffer.concat([ buf, chunk ])
  for (;;) {
    if (expected < 0) {
      let sep = buf.indexOf('\r\n\r\n')
      let sepLen = 4

      if (sep < 0) {
        sep = buf.indexOf('\n\n')
        sepLen = 2
      }
      if (sep < 0) {
        if (buf.length > HEADER_LIMIT)
          Process.exit(2)
        return
      }
      if (sep > HEADER_LIMIT)
        Process.exit(2)
      const header = buf.subarray(0, sep).toString('utf8')

      buf = buf.subarray(sep + sepLen)
      const m = /content-length:\s*(\d+)/i.exec(header)

      if (!m)
        Process.exit(2)
      expected = Number(m[1])
      if (expected < 0 || expected > BODY_LIMIT)
        Process.exit(2)
    }
    if (buf.length < expected)
      return
    const body = buf.subarray(0, expected).toString('utf8')

    buf = buf.subarray(expected)
    expected = -1
    let msg

    try {
      msg = JSON.parse(body)
    }
    catch {
      continue
    }
    handleMessage(msg)
  }
})

Process.stdin.on('end', () => {
  Process.exit(0)
})
