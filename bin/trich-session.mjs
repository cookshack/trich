#!/usr/bin/env node

// Command-role session control CLI for a live trich context.
// Standard library only. Speaks trich-context protocol v1 over the per-context
// Unix socket with hello role command. Capability tokens are checked and read
// only in memory; token values are never printed, logged, or passed in argv.

import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'

const HERE = Path.dirname(Fs.realpathSync(fileURLToPath(import.meta.url)))
const ROOT = Path.resolve(HERE, '..')
const DEFAULT_RUNTIME = Path.join(ROOT, 'out', 'session')
const O_NOFOLLOW = Fs.constants.O_NOFOLLOW || 0
const MAX_TOKEN_BYTES = 4096
const MAX_LINE_BYTES = 4 * 1024 * 1024
const DEFAULT_TIMEOUT_MS = 5000

class CliError extends Error
{
  constructor(message, exitCode = 2, codeName = 'cli_error')
  {
    super(message)
    this.exitCode = exitCode
    this.codeName = codeName
  }
}

class UsageError extends Error
{}

class TransportError extends Error
{}

function usage
()
{
  return `usage: trich-session [options] <status|save|save-restore|quit>

Control a live trich context over its Unix socket using command role.

options:
  --runtime DIR        runtime layout DIR/context.sock + DIR/token
                       (default: ${DEFAULT_RUNTIME})
  --socket PATH        connect directly to a Unix socket (needs --token-file
                       or --token-env)
  --token-file PATH    capability token file (regular, owned, mode 0600)
  --token-env VAR      read capability token from environment variable VAR
  --json               print one stable JSON object
  --timeout MS         overall operation timeout in ms (default: ${DEFAULT_TIMEOUT_MS})
  --help, -h           show this help

commands:
  status               lifecycle status (context, role, subscribers, restore)
  save, save-restore   write the session restore file (restore-save)
  quit                 request clean shutdown and wait for socket cleanup

--runtime cannot be combined with --socket, --token-file, or --token-env.
Tokens are read only in memory and never printed, logged, or passed in argv.
Exit codes: 0 ok, 2 usage/auth/startup, 3 service rejected, 5 transport.
`
}

function parseTimeout
(text)
{
  if (/^[0-9]+$/.test(text) == false)
    throw new UsageError('--timeout must be a positive integer')
  const n = Number(text)

  if (Number.isSafeInteger(n) == false || n < 1)
    throw new UsageError('--timeout must be >= 1')
  return n
}

function parseArgs
(argv)
{
  const opts = {
    runtime: null,
    socket: null,
    tokenFile: null,
    tokenEnv: null,
    json: 0,
    timeoutMs: DEFAULT_TIMEOUT_MS,
    help: 0,
    cmd: null,
  }

  const take = (i, name, inline) => {
    if (inline != null)
      return [ inline, i ]
    if (i + 1 >= argv.length)
      throw new UsageError('missing value for ' + name)
    return [ argv[ i + 1 ], i + 1 ]
  }

  for (let i = 0; i < argv.length; i++) {
    const raw = argv[ i ]
    let name = raw
    let inline = null

    if (raw.startsWith('--')) {
      const eq = raw.indexOf('=')

      if (eq >= 0) {
        name = raw.slice(0, eq)
        inline = raw.slice(eq + 1)
      }
    }
    if (name == '--help' || name == '-h') {
      opts.help = 1
      continue
    }
    if (name == '--json') {
      if (inline != null)
        throw new UsageError('--json takes no value')
      opts.json = 1
      continue
    }
    if (name == '--runtime' || name == '--socket' || name == '--token-file' ||
        name == '--token-env') {
      const [ v, ni ] = take(i, name, inline)

      i = ni
      if (v == '')
        throw new UsageError(name + ' requires a non-empty value')
      if (name == '--runtime')
        opts.runtime = v
      else if (name == '--socket')
        opts.socket = v
      else if (name == '--token-file')
        opts.tokenFile = v
      else
        opts.tokenEnv = v
      continue
    }
    if (name == '--timeout') {
      const [ v, ni ] = take(i, name, inline)

      i = ni
      opts.timeoutMs = parseTimeout(v)
      continue
    }
    if (raw.startsWith('-') && raw != '-')
      throw new UsageError('unknown option: ' + raw)
    if (opts.cmd != null)
      throw new UsageError('unexpected argument: ' + raw)
    opts.cmd = raw
  }
  if (opts.help)
    return opts
  if (opts.cmd == null)
    throw new UsageError('missing command (want status|save|save-restore|quit)')
  if ([ 'status', 'save', 'save-restore', 'quit' ].includes(opts.cmd) == false)
    throw new UsageError('unknown command: ' + opts.cmd +
                         ' (want status|save|save-restore|quit)')

  const runtime = opts.runtime != null
  const socket = opts.socket != null
  const tokenFile = opts.tokenFile != null
  const tokenEnv = opts.tokenEnv != null

  if (runtime && (socket || tokenFile || tokenEnv))
    throw new UsageError('--runtime cannot be combined with --socket, ' +
                         '--token-file, or --token-env')
  if (tokenFile && tokenEnv)
    throw new UsageError('choose one of --token-file or --token-env')
  if (socket) {
    if (tokenFile == false && tokenEnv == false)
      throw new UsageError('--socket needs --token-file or --token-env')
  }
  else if (runtime == false && tokenFile)
    throw new UsageError('--token-file needs --socket')
  return opts
}

function lstatOrNull
(path)
{
  try {
    return Fs.lstatSync(path)
  }
  catch (err) {
    if (err.code == 'ENOENT' || err.code == 'ENOTDIR')
      return null
    throw err
  }
}

function validateRuntimeDir
(path)
{
  let st

  try {
    st = lstatOrNull(path)
  }
  catch (err) {
    throw new CliError('cannot inspect runtime directory: ' + err.message,
                       2, 'runtime_invalid')
  }
  if (st == null)
    throw new CliError('runtime directory not found: ' + path,
                       2, 'runtime_invalid')
  if (st.isSymbolicLink())
    throw new CliError('runtime path is a symlink: ' + path,
                       2, 'runtime_invalid')
  if (st.isDirectory() == false)
    throw new CliError('runtime path is not a directory: ' + path,
                       2, 'runtime_invalid')
  if (st.uid != Process.geteuid())
    throw new CliError('runtime directory is not owned by current user: ' + path,
                       2, 'runtime_invalid')
}

function validateSocketPath
(path)
{
  let st

  try {
    st = lstatOrNull(path)
  }
  catch (err) {
    throw new CliError('cannot inspect socket: ' + err.message,
                       2, 'socket_invalid')
  }
  if (st == null)
    throw new CliError('socket not found: ' + path, 2, 'socket_invalid')
  if (st.isSymbolicLink())
    throw new CliError('socket path is a symlink: ' + path,
                       2, 'socket_invalid')
  if (st.isSocket() == false)
    throw new CliError('socket path is not a Unix socket: ' + path,
                       2, 'socket_invalid')
  if (st.uid != Process.geteuid())
    throw new CliError('socket is not owned by current user: ' + path,
                       2, 'socket_invalid')
}

function checkTokenStat
(st, path)
{
  if (st == null)
    throw new CliError('token file not found: ' + path, 2, 'token_invalid')
  if (st.isSymbolicLink())
    throw new CliError('token file is a symlink: ' + path, 2, 'token_invalid')
  if (st.isFile() == false)
    throw new CliError('token file is not a regular file: ' + path,
                       2, 'token_invalid')
  if (st.uid != Process.geteuid())
    throw new CliError('token file is not owned by current user: ' + path,
                       2, 'token_invalid')
  if ((st.mode & 0o077) != 0)
    throw new CliError('token file permissions must not allow group/other access ' +
                       '(want 0600): ' + path, 2, 'token_invalid')
}

function readTokenFile
(path)
{
  let st

  try {
    st = lstatOrNull(path)
  }
  catch (err) {
    throw new CliError('cannot inspect token file: ' + err.message,
                       2, 'token_invalid')
  }
  checkTokenStat(st, path)
  let fd = null

  try {
    fd = Fs.openSync(path, Fs.constants.O_RDONLY | O_NOFOLLOW)
    const fst = Fs.fstatSync(fd)

    checkTokenStat(fst, path)
    if (fst.size > MAX_TOKEN_BYTES)
      throw new CliError('token file is too large: ' + path,
                         2, 'token_invalid')
    const buf = Buffer.alloc(fst.size)
    let total = 0

    while (total < fst.size) {
      const n = Fs.readSync(fd, buf, total, fst.size - total, null)

      if (n <= 0)
        break
      total += n
    }
    const tok = buf.subarray(0, total).toString('utf8').trim()

    if (tok == '')
      throw new CliError('token file is empty: ' + path, 2, 'token_invalid')
    if (/[\r\n\0]/.test(tok))
      throw new CliError('token file contains an invalid token: ' + path,
                         2, 'token_invalid')
    return tok
  }
  catch (err) {
    if (err instanceof CliError)
      throw err
    if (err.code == 'ELOOP')
      throw new CliError('token file is a symlink: ' + path,
                         2, 'token_invalid')
    throw new CliError('cannot read token file: ' +
                       String(err.code || err.message), 2, 'token_invalid')
  }
  finally {
    if (fd != null) {
      try {
        Fs.closeSync(fd)
      }
      catch {
      }
    }
  }
}

function readTokenEnv
(name)
{
  const raw = Process.env[ name ]

  if (raw == null || raw.trim() == '')
    throw new CliError('token environment variable is unset or empty: ' + name,
                       2, 'token_env_invalid')
  const tok = raw.trim()

  if (/[\r\n\0]/.test(tok))
    throw new CliError('token environment variable contains an invalid token: ' +
                       name, 2, 'token_env_invalid')
  return tok
}

function resolveLayout
(runtimePath)
{
  const runtime = Path.resolve(Process.cwd(), runtimePath)

  validateRuntimeDir(runtime)
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  validateSocketPath(socketPath)
  const token = readTokenFile(tokenPath)

  return {
    runtimeMode: 1,
    runtime,
    socketPath,
    tokenPath,
    token,
  }
}

function resolveEndpoint
(opts)
{
  if (opts.runtime != null)
    return resolveLayout(opts.runtime)
  if (opts.socket != null) {
    const socketPath = Path.resolve(Process.cwd(), opts.socket)
    let tokenPath = null
    let token

    validateSocketPath(socketPath)
    if (opts.tokenFile != null) {
      tokenPath = Path.resolve(Process.cwd(), opts.tokenFile)
      token = readTokenFile(tokenPath)
    }
    else
      token = readTokenEnv(opts.tokenEnv)
    return {
      runtimeMode: 0,
      runtime: null,
      socketPath,
      tokenPath,
      token,
    }
  }
  if (opts.tokenEnv != null) {
    const runtime = Path.resolve(Process.cwd(), DEFAULT_RUNTIME)
    const socketPath = Path.join(runtime, 'context.sock')

    validateRuntimeDir(runtime)
    validateSocketPath(socketPath)
    const token = readTokenEnv(opts.tokenEnv)

    return {
      runtimeMode: 0,
      runtime: null,
      socketPath,
      tokenPath: null,
      token,
    }
  }
  return resolveLayout(DEFAULT_RUNTIME)
}

let secretToken = ''

function redact
(value)
{
  let text = String(value)

  if (secretToken.length > 0)
    text = text.split(secretToken).join('[redacted]')
  return text
}

function redactValue
(value)
{
  if (typeof value == 'string')
    return redact(value)
  if (Array.isArray(value))
    return value.map(redactValue)
  if (value != null && typeof value == 'object') {
    const out = {}

    for (const key of Object.keys(value))
      out[ key ] = redactValue(value[ key ])
    return out
  }
  return value
}

class SocketClient
{
  constructor(socketPath, timeoutMs)
  {
    this.socketPath = socketPath
    this.timeoutMs = timeoutMs
    this.deadline = Date.now() + timeoutMs
    this.socket = null
    this.buffer = ''
    this.pending = new Map()
    this.closeWaiters = []
    this.closed = 0
    this.fatal = null
    this.counter = 0
  }

  remaining()
  {
    return this.deadline - Date.now()
  }

  connect()
  {
    const rem = this.remaining()

    if (rem <= 0)
      return Promise.reject(new CliError('timed out connecting to socket: ' +
                                         this.socketPath, 2, 'connect_failed'))
    return new Promise((resolve, reject) => {
      let settled = 0
      let timer = null
      const socket = Net.createConnection({ path: this.socketPath })

      this.socket = socket
      const finish = (err) => {
        if (settled)
          return
        settled = 1
        if (timer != null)
          clearTimeout(timer)
        if (err != null) {
          socket.destroy()
          reject(err)
          return
        }
        resolve()
      }

      timer = setTimeout(() => {
        finish(new CliError('timed out connecting to socket: ' + this.socketPath,
                            2, 'connect_failed'))
      }, rem)
      socket.setEncoding('utf8')
      socket.once('connect', () => finish(null))
      socket.on('error', err => {
        if (settled == 0) {
          finish(new CliError('cannot connect to socket ' + this.socketPath +
                              ': ' + err.message, 2, 'connect_failed'))
          return
        }
        this.fatal = new TransportError('socket error: ' + err.message)
        this.abortPending(this.fatal)
      })
      socket.on('data', chunk => this.onData(chunk))
      socket.on('close', () => {
        this.closed = 1
        const err = this.fatal ||
          new TransportError('service socket closed before response')

        this.abortPending(err)
        for (const fn of this.closeWaiters.splice(0))
          fn()
      })
    })
  }

  onData
  (chunk)
  {
    if (this.fatal != null)
      return
    this.buffer += chunk
    if (this.buffer.length > MAX_LINE_BYTES) {
      this.fatal = new TransportError('service response line too large')
      this.abortPending(this.fatal)
      this.destroy()
      return
    }
    for (;;) {
      const nl = this.buffer.indexOf('\n')

      if (nl < 0)
        break
      const raw = this.buffer.slice(0, nl)

      this.buffer = this.buffer.slice(nl + 1)
      if (raw.trim() == '')
        continue
      let value

      try {
        value = JSON.parse(raw)
      }
      catch {
        this.fatal = new TransportError('non-JSON response from service: ' +
                                        raw.slice(0, 200))
        this.abortPending(this.fatal)
        this.destroy()
        return
      }
      this.dispatch(value)
    }
  }

  dispatch
  (value)
  {
    if (value == null || typeof value != 'object')
      return
    if (value.type != 'response')
      return
    const key = JSON.stringify(value.id)
    let entry = this.pending.get(key)

    if (entry == null && value.id == null && this.pending.size > 0) {
      const firstKey = this.pending.keys().next().value

      entry = this.pending.get(firstKey)
    }
    if (entry == null)
      return
    this.pending.delete(entry.key)
    clearTimeout(entry.timer)
    entry.resolve(value)
  }

  abortPending
  (err)
  {
    for (const entry of this.pending.values()) {
      clearTimeout(entry.timer)
      entry.reject(err)
    }
    this.pending.clear()
  }

  request
  (req)
  {
    if (this.fatal != null)
      return Promise.reject(this.fatal)
    if (this.closed)
      return Promise.reject(new TransportError('service socket closed'))
    const rem = this.remaining()

    if (rem <= 0) {
      return Promise.reject(new TransportError('timeout after ' + this.timeoutMs +
                                               'ms waiting for service response'))
    }
    const id = req.id != null ? req.id : 'bs' + (++this.counter)
    const payload = { v: 1, ...req, id }
    const key = JSON.stringify(id)

    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        if (this.pending.has(key) == false)
          return
        this.pending.delete(key)
        reject(new TransportError('timeout after ' + this.timeoutMs +
                                  'ms waiting for service response id=' + key))
      }, rem)
      const entry = { key, resolve, reject, timer }

      this.pending.set(key, entry)
      try {
        this.socket.write(JSON.stringify(payload) + '\n')
      }
      catch (err) {
        clearTimeout(timer)
        this.pending.delete(key)
        reject(new TransportError('cannot write to service socket: ' +
                                  err.message))
      }
    })
  }

  waitClose
  ()
  {
    if (this.closed)
      return Promise.resolve()
    const rem = this.remaining()

    if (rem <= 0) {
      return Promise.reject(new TransportError('timeout after ' + this.timeoutMs +
                                               'ms waiting for service socket to close'))
    }
    return new Promise((resolve, reject) => {
      let done = 0
      const timer = setTimeout(() => {
        if (done)
          return
        done = 1
        const idx = this.closeWaiters.indexOf(cb)

        if (idx >= 0)
          this.closeWaiters.splice(idx, 1)
        reject(new TransportError('timeout after ' + this.timeoutMs +
                                  'ms waiting for service socket to close'))
      }, rem)
      const cb = () => {
        if (done)
          return
        done = 1
        clearTimeout(timer)
        resolve()
      }

      this.closeWaiters.push(cb)
    })
  }

  destroy
  ()
  {
    if (this.socket != null) {
      try {
        this.socket.destroy()
      }
      catch {
      }
    }
  }
}

function sleep
(ms)
{
  return new Promise(resolve => setTimeout(resolve, ms))
}

async function waitForPathsGone
(client, paths)
{
  const pending = paths.filter(p => p != null)

  if (pending.length == 0)
    return
  for (;;) {
    let any = 0

    for (let i = pending.length - 1; i >= 0; i--) {
      let st

      try {
        st = lstatOrNull(pending[ i ])
      }
      catch (err) {
        throw new TransportError('cannot inspect cleanup path ' + pending[ i ] +
                                 ': ' + err.message)
      }
      if (st == null)
        pending.splice(i, 1)
      else
        any = 1
    }
    if (any == 0)
      return
    const rem = client.remaining()

    if (rem <= 0) {
      throw new TransportError('timeout after ' + client.timeoutMs +
                               'ms waiting for cleanup of ' + pending.join(', '))
    }
    await sleep(Math.min(10, rem))
  }
}

function serviceRejection
(r, what)
{
  const code = r != null && typeof r.code == 'string'
    ? r.code
    : 'service_rejected'
  const message = r != null && typeof r.error == 'string'
    ? r.error
    : 'service rejected ' + what

  return new CliError(message, 3, code)
}

function normalizeSave
(r)
{
  return redactValue({
    ok: true,
    restore_file: typeof r.restore_file == 'string' ? r.restore_file : null,
    bytes: Number.isInteger(r.bytes) ? r.bytes : null,
    buffers: Number.isInteger(r.buffers) ? r.buffers : null,
    views: Number.isInteger(r.views) ? r.views : null,
    focus: typeof r.focus == 'string' ? r.focus : null,
  })
}

function normalizeStatus
(r)
{
  return redactValue({
    ok: true,
    lifecycle: typeof r.lifecycle == 'string' ? r.lifecycle : null,
    context_id: typeof r.context_id == 'string' ? r.context_id : null,
    role: typeof r.role == 'string' ? r.role : null,
    subscribers: Number.isInteger(r.subscribers) ? r.subscribers : 0,
    restore_file: typeof r.restore_file == 'string' ? r.restore_file : null,
    restore_loaded: typeof r.restore_loaded == 'boolean' ? r.restore_loaded : null,
    reattach_pending: Array.isArray(r.reattach_pending)
      ? r.reattach_pending.slice()
      : [],
  })
}

function renderFields
(obj, fields)
{
  const lines = []

  for (const key of fields) {
    let value = obj[ key ]

    if (value == null)
      value = '-'
    else if (Array.isArray(value))
      value = value.length == 0 ? 'none' : value.join(',')
    else if (typeof value == 'boolean')
      value = value ? 'true' : 'false'
    lines.push(key + ': ' + String(value))
  }
  return lines.join('\n') + '\n'
}

async function main
()
{
  const argv = Process.argv.slice(2)
  let opts

  try {
    opts = parseArgs(argv)
  }
  catch (err) {
    if (err instanceof UsageError) {
      if (argv.includes('--json'))
        Process.stdout.write(JSON.stringify({
          ok: false,
          code: 'usage_error',
          error: err.message,
        }) + '\n')
      Process.stderr.write('trich-session: usage_error: ' + err.message + '\n')
      Process.exitCode = 2
      return
    }
    throw err
  }
  if (opts.help) {
    Process.stdout.write(usage())
    return
  }

  let client = null

  try {
    const endpoint = resolveEndpoint(opts)

    secretToken = endpoint.token
    client = new SocketClient(endpoint.socketPath, opts.timeoutMs)
    await client.connect()
    const hello = await client.request({
      id: 'hello',
      op: 'hello',
      protocol: 'trich-context',
      protocol_version: 1,
      role: 'command',
      token: endpoint.token,
    })

    if (hello == null || hello.ok !== true) {
      const code = hello != null && typeof hello.code == 'string'
        ? hello.code
        : 'hello_failed'
      const message = hello != null && typeof hello.error == 'string'
        ? hello.error
        : 'service rejected hello'

      throw new CliError(message, 2, code)
    }

    let result
    let human

    if (opts.cmd == 'status') {
      const r = await client.request({
        id: 'status',
        op: 'lifecycle',
        action: 'status',
      })

      if (r == null || r.ok !== true)
        throw serviceRejection(r, 'status')
      result = normalizeStatus(r)
      human = renderFields(result, [
        'ok', 'lifecycle', 'context_id', 'role', 'subscribers',
        'restore_file', 'restore_loaded', 'reattach_pending',
      ])
    }
    else if (opts.cmd == 'save' || opts.cmd == 'save-restore') {
      const r = await client.request({ id: 'save', op: 'restore-save' })

      if (r == null || r.ok !== true)
        throw serviceRejection(r, 'save')
      result = normalizeSave(r)
      human = renderFields(result, [
        'ok', 'restore_file', 'bytes', 'buffers', 'views', 'focus',
      ])
    }
    else if (opts.cmd == 'quit') {
      const r = await client.request({
        id: 'quit',
        op: 'lifecycle',
        action: 'quit',
      })

      if (r == null || r.ok !== true)
        throw serviceRejection(r, 'quit')
      await client.waitClose()
      const cleanup = [ endpoint.socketPath ]

      if (endpoint.runtimeMode && endpoint.tokenPath != null)
        cleanup.push(endpoint.tokenPath)
      await waitForPathsGone(client, cleanup)
      result = redactValue({
        ok: true,
        lifecycle: typeof r.lifecycle == 'string' ? r.lifecycle : 'quitting',
        quitting: r.quitting === true,
      })
      human = renderFields(result, [ 'ok', 'lifecycle', 'quitting' ])
    }
    if (opts.json)
      Process.stdout.write(JSON.stringify(result) + '\n')
    else
      Process.stdout.write(human)
  }
  catch (err) {
    let exitCode = 2
    let code = 'cli_error'
    let message = String(err && err.message || err)

    if (err instanceof CliError) {
      exitCode = err.exitCode
      code = err.codeName
    }
    else if (err instanceof TransportError) {
      exitCode = 5
      code = 'transport_error'
    }
    else {
      exitCode = 5
      code = 'transport_error'
    }
    code = redact(code)
    message = redact(message)
    if (opts.json)
      Process.stdout.write(JSON.stringify({
        ok: false,
        code,
        error: message,
      }) + '\n')
    Process.stderr.write('trich-session: ' + code + ': ' + message + '\n')
    Process.exitCode = exitCode
  }
  finally {
    if (client != null)
      client.destroy()
  }
}

await main()
