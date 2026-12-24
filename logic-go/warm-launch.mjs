#!/usr/bin/env node

// M3-T4 warm context launcher / pool client.
//
// Sends an activation request to an already-running version-keyed warm standby
// pool (logic-go warm.go) and returns the activated per-context service
// summary; bypasses stale/mismatched/empty/failed pools and always falls back
// to a cold `--service socket` spawn. No capability tokens or secrets are
// passed through the pool: the activated worker generates its own token file
// (or reads an explicit --token-file path) after activation.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const defaultBinary = Path.join(logicDir, '.build', 'trich-service')

function goodBuildKey(key) {
  return typeof key === 'string' && key != '' && key != 'dev' && key != 'dev-unkeyed'
}

function defaultPoolDir() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  return Path.join(base, 'trich-warm-' + (Process.getuid ? Process.getuid() : 0))
}

function poolSocketPath(poolDir) {
  return Path.join(poolDir || defaultPoolDir(), 'pool.sock')
}

function getBuildKey(binary = defaultBinary) {
  const r = spawnSync(binary, [ '--version' ], { encoding: 'utf8' })

  if (r.status != 0)
    throw new Error('cannot read build_key from ' + binary + ': ' + (r.stderr || '').trim())
  const m = /build_key=(\S+)/.exec(r.stdout || '')

  if (!m)
    throw new Error('no build_key in --version output: ' + (r.stdout || '').trim())
  return m[ 1 ]
}

function resolvePath(p) {
  if (p == null || p == '')
    return p
  return Path.resolve(p)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

// One-shot JSONL request/response over a Unix socket. Returns a promise for
// the parsed response object; closes the connection after one response line.
function poolRequest(socketPath, obj, timeoutMs = 3000) {
  return new Promise((resolve, reject) => {
    const sock = Net.createConnection({ path: socketPath })
    let buf = ''
    let settled = false
    const timer = setTimeout(() => {
      if (settled)
        return
      settled = true
      sock.destroy()
      reject(new Error('pool request timeout'))
    }, timeoutMs)

    sock.setEncoding('utf8')
    sock.once('connect', () => {
      sock.write(JSON.stringify(obj) + '\n')
    })
    sock.on('data', chunk => {
      buf += chunk
      const nl = buf.indexOf('\n')

      if (nl < 0 || settled)
        return
      settled = true
      clearTimeout(timer)
      const line = buf.slice(0, nl)

      sock.destroy()
      try {
        resolve(JSON.parse(line))
      }
      catch (err) {
        reject(new Error('invalid pool response: ' + line.slice(0, 160)))
      }
    })
    sock.once('error', err => {
      if (settled)
        return
      settled = true
      clearTimeout(timer)
      reject(err)
    })
  })
}

// A persistent pool control connection so a caller/benchmark can exclude
// connect/setup from the measured activation boundary.
function openPoolConnection(socketPath, timeoutMs = 3000) {
  return new Promise((resolve, reject) => {
    const sock = Net.createConnection({ path: socketPath })
    let buf = ''
    const waiters = []
    let closed = false

    const onLine = line => {
      const w = waiters.shift()

      if (w)
        w.resolve(JSON.parse(line))
    }

    sock.setEncoding('utf8')
    sock.on('data', chunk => {
      buf += chunk
      for (;;) {
        const nl = buf.indexOf('\n')

        if (nl < 0)
          break
        const line = buf.slice(0, nl)

        buf = buf.slice(nl + 1)
        if (line.trim())
          onLine(line)
      }
    })
    sock.on('error', err => {
      for (const w of waiters.splice(0))
        w.reject(err)
    })
    sock.on('close', () => {
      closed = true
      for (const w of waiters.splice(0))
        w.reject(new Error('pool connection closed'))
    })
    const timer = setTimeout(() => {
      sock.destroy()
      reject(new Error('pool connect timeout'))
    }, timeoutMs)

    sock.once('connect', () => {
      clearTimeout(timer)
      resolve({
        socket: sock,
        request(obj, reqTimeoutMs = 3000) {
          return new Promise((res, rej) => {
            if (closed) {
              rej(new Error('pool connection closed'))
              return
            }
            const w = {
              resolve: v => { clearTimeout(t); res(v) },
              reject: err => { clearTimeout(t); rej(err) },
            }
            const t = setTimeout(() => {
              const i = waiters.indexOf(w)

              if (i >= 0)
                waiters.splice(i, 1)
              rej(new Error('pool request timeout'))
            }, reqTimeoutMs)

            waiters.push(w)
            sock.write(JSON.stringify(obj) + '\n')
          })
        },
        close() {
          if (!closed)
            sock.destroy()
        },
      })
    })
    sock.once('error', err => {
      clearTimeout(timer)
      reject(err)
    })
  })
}

function contextRequest(options, buildKey, extra = {}) {
  const req = {
    v: 1,
    op: 'activate',
    build_key: buildKey,
    wait_ms: options.waitMs == null ? 30 : options.waitMs,
    runtime_dir: resolvePath(options.runtimeDir),
    context_id: options.contextId || 'ctx',
    role: options.role || 'edit',
    subscribe_queue: options.queueBound == null ? 4 : options.queueBound,
    response_queue: options.responseQueue == null ? 64 : options.responseQueue,
    opencode_reattach_delay: options.reattachDelayMs == null ? 0 : options.reattachDelayMs,
    opencode_reattach_timeout: options.reattachTimeoutMs == null ? 2000 : options.reattachTimeoutMs,
    ...extra,
  }

  if (options.socket)
    req.socket = resolvePath(options.socket)
  if (options.work)
    req.work = resolvePath(options.work)
  if (options.tokenFile)
    req.token_file = resolvePath(options.tokenFile)
  if (options.restoreFile)
    req.restore_file = resolvePath(options.restoreFile)
  if (options.fixture)
    req.opencode_fixture = resolvePath(options.fixture)
  if (options.opencodeUrl)
    req.opencode_url = options.opencodeUrl
  return req
}

function coldArgs(options) {
  const args = [ '--service', 'socket' ]
  const add = ( flag, value ) => {
    if (value != null && value != '') {
      args.push(flag, String(value))
    }
  }

  add('--runtime-dir', resolvePath(options.runtimeDir))
  add('--socket', resolvePath(options.socket))
  add('--context-id', options.contextId || 'ctx')
  add('--role', options.role || 'edit')
  add('--subscribe-queue', options.queueBound == null ? 4 : options.queueBound)
  add('--response-queue', options.responseQueue == null ? 64 : options.responseQueue)
  add('--token-file', resolvePath(options.tokenFile))
  add('--token-env', options.tokenEnv)
  add('--restore-file', resolvePath(options.restoreFile))
  if (options.restoreFile) {
    add('--opencode-reattach-delay', options.reattachDelayMs == null ? 0 : options.reattachDelayMs)
    add('--opencode-reattach-timeout', options.reattachTimeoutMs == null ? 2000 : options.reattachTimeoutMs)
  }
  add('--opencode-fixture', resolvePath(options.fixture))
  add('--opencode-url', options.opencodeUrl)
  add('--opencode-token-env', options.opencodeTokenEnv)
  return args
}

function connectable(socketPath) {
  return new Promise(resolve => {
    const s = Net.createConnection({ path: socketPath })

    let done = false
    const finish = ok => {
      if (done)
        return
      done = true
      s.destroy()
      resolve(ok)
    }

    s.once('connect', () => finish(true))
    s.once('error', () => finish(false))
  })
}

// Wait until the socket is acceptably listening or the child exits. Uses
// immediate retry (no 1 ms timer floor) for the short startup window.
async function waitColdReady(child, socketPath, stderrRef, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (child.exitInfo != null) {
      const e = child.exitInfo

      throw new Error('cold service exited code=' + e.code + ' signal=' + e.signal +
                      ' before ready' + (stderrRef.text.trim() ? ': ' + stderrRef.text.trim() : ''))
    }
    if (await connectable(socketPath))
      return
    if (Date.now() > deadline)
      throw new Error('timed out waiting for cold socket ' + socketPath +
                      (stderrRef.text.trim() ? ': ' + stderrRef.text.trim() : ''))
    await new Promise(resolve => setImmediate(resolve))
  }
}

async function launchCold(options) {
  if (!options.runtimeDir)
    throw new Error('launch requires runtimeDir (needed for warm/cold socket path)')
  const binary = options.binary || defaultBinary
  const runtimeDir = resolvePath(options.runtimeDir)
  const socketPath = resolvePath(options.socket || Path.join(runtimeDir, 'context.sock'))
  const tokenPath = options.tokenFile ? resolvePath(options.tokenFile)
    : (options.tokenEnv ? null : Path.join(runtimeDir, 'token'))
  const args = coldArgs(options)
  const childCwd = options.work ? resolvePath(options.work) : Process.cwd()
  if (options.work && !Fs.existsSync(childCwd))
    Fs.mkdirSync(childCwd, { recursive: true })

  // The cold service logs its startup info line to stderr. Redirect it to a
  // private temp file that we unlink once ready, so neither the launcher exit
  // nor a closed pipe can SIGPIPE the detached context service; keep the file
  // readable long enough to report early startup failures.
  if (!Fs.existsSync(runtimeDir))
    Fs.mkdirSync(runtimeDir, { recursive: true, mode: 0o700 })
  const logPath = Path.join(runtimeDir,
    '.cold-launch-' + Process.pid + '-' + Date.now() + '-' + Math.random().toString(36).slice(2))
  const logFd = Fs.openSync(logPath, 'w+', 0o600)
  const child = spawn(binary, args, {
    cwd: childCwd,
    detached: true,
    stdio: [ 'ignore', 'ignore', logFd ],
    env: Process.env,
  })

  Fs.closeSync(logFd)
  const stderrRef = {
    get text() {
      try {
        return Fs.readFileSync(logPath, 'utf8')
      }
      catch {
        return ''
      }
    },
  }
  const childRef = { exitInfo: null }

  child.once('exit', (code, signal) => {
    childRef.exitInfo = { code, signal }
  })
  try {
    await waitColdReady(childRef, socketPath, stderrRef, options.readyTimeoutMs || 5000)
  }
  catch (err) {
    try {
      child.kill('SIGKILL')
    }
    catch {
    }
    try {
      Fs.unlinkSync(logPath)
    }
    catch {
    }
    throw err
  }
  try {
    Fs.unlinkSync(logPath)
  }
  catch {
  }
  child.unref()
  return {
    ok: true,
    mode: 'cold',
    build_key: options.buildKey || null,
    pid: child.pid,
    socket: socketPath,
    runtime_dir: runtimeDir,
    token_file: tokenPath,
    context_id: options.contextId || 'ctx',
    role: options.role || 'edit',
    fallback_reason: options.fallbackReason || null,
  }
}

// Try a real warm activation from an existing pool; returns {ok:true, ...} or
// {ok:false, reason}. Never throws for pool absence/mismatch/empty/failure.
async function tryWarm(options) {
  const binary = options.binary || defaultBinary
  const key = options.buildKey || getBuildKey(binary)

  if (!goodBuildKey(key))
    return { ok: false, reason: 'dev_build_bypass', build_key: key }
  if (options.tokenEnv || options.opencodeTokenEnv)
    return { ok: false, reason: 'token_env_unsupported', build_key: key }
  if (!options.runtimeDir)
    return { ok: false, reason: 'runtime_dir_required', build_key: key }
  const poolDir = options.poolDir || defaultPoolDir()
  const sockPath = poolSocketPath(poolDir)

  let conn

  try {
    conn = await openPoolConnection(sockPath, 1000)
  }
  catch (err) {
    return { ok: false, reason: 'pool_unavailable', detail: String(err && err.message || err), build_key: key }
  }
  let resp

  try {
    resp = await conn.request(contextRequest(options, key), 2500)
  }
  catch (err) {
    conn.close()
    return { ok: false, reason: 'pool_request_failed', detail: String(err && err.message || err), build_key: key }
  }
  conn.close()
  if (resp && resp.ok)
    return { ...resp, ok: true, mode: 'warm' }
  const code = (resp && resp.code) || 'activate_failed'

  if (code == 'version_mismatch') {
    // Best-effort cleanup of the stale-version pool (its idle standbys are
    // version-mismatched; active contexts are independent and untouched).
    try {
      await poolRequest(sockPath, { op: 'shutdown', reason: 'version_mismatch' }, 1000)
    }
    catch {
    }
    const deadline = Date.now() + 1500

    while (Fs.existsSync(sockPath) && Date.now() < deadline)
      await sleep(5)
  }
  return { ok: false, reason: code, detail: resp && resp.error || null,
           pool_build_key: resp && resp.pool_build_key || null, build_key: key }
}

async function launchContext(options) {
  if (!options.runtimeDir)
    throw new Error('launch requires --runtime-dir')
  const warm = await tryWarm(options)

  if (warm.ok)
    return warm
  return await launchCold({ ...options, fallbackReason: warm.reason })
}

function usage() {
  return `usage: warm-launch.mjs [options]\n` +
    `  --bin PATH                  trich-service binary (default: .build/trich-service)\n` +
    `  --pool-dir DIR              warm pool dir (default: /tmp/opencode/trich-warm-<uid>)\n` +
    `  --runtime-dir DIR           per-context runtime dir (required)\n` +
    `  --socket PATH               socket path (default: RUNTIME/context.sock)\n` +
    `  --context-id ID --role ROLE\n` +
    `  --token-file PATH | --token-env VAR\n` +
    `  --subscribe-queue N --response-queue N\n` +
    `  --restore-file PATH\n` +
    `  --opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]\n` +
    `  --opencode-reattach-delay MS --opencode-reattach-timeout MS\n` +
    `  --no-warm                   skip warm pool and use cold spawn\n` +
    `Prints one JSON summary line (mode warm|cold, socket, runtime_dir, token_file, pid).\n`
}

function parseCli(argv) {
  const opts = {}
  const valueOpts = new Map([
    [ '--bin', 'binary' ],
    [ '--pool-dir', 'poolDir' ],
    [ '--runtime-dir', 'runtimeDir' ],
    [ '--socket', 'socket' ],
    [ '--context-id', 'contextId' ],
    [ '--role', 'role' ],
    [ '--token-file', 'tokenFile' ],
    [ '--token-env', 'tokenEnv' ],
    [ '--subscribe-queue', 'queueBound' ],
    [ '--response-queue', 'responseQueue' ],
    [ '--restore-file', 'restoreFile' ],
    [ '--opencode-fixture', 'fixture' ],
    [ '--opencode-url', 'opencodeUrl' ],
    [ '--opencode-token-env', 'opencodeTokenEnv' ],
    [ '--opencode-reattach-delay', 'reattachDelayMs' ],
    [ '--opencode-reattach-timeout', 'reattachTimeoutMs' ],
  ])

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[ i ]

    if (arg == '--help' || arg == '-h') {
      Process.stdout.write(usage())
      Process.exit(0)
    }
    if (arg == '--no-warm') {
      opts.noWarm = true
      continue
    }
    const field = valueOpts.get(arg)

    if (!field)
      throw new Error('unknown option: ' + arg)
    if (i + 1 >= argv.length)
      throw new Error('missing value for ' + arg)
    const raw = argv[ ++i ]
    const intFields = new Set([ 'queueBound', 'responseQueue', 'reattachDelayMs', 'reattachTimeoutMs' ])

    if (intFields.has(field)) {
      const n = Number(raw)

      if (!Number.isInteger(n) || n < 0)
        throw new Error(arg + ' needs a non-negative integer')
      opts[ field ] = n
    }
    else {
      opts[ field ] = raw
    }
  }
  if (!opts.work)
    opts.work = Process.cwd()
  return opts
}

async function main() {
  const opts = parseCli(Process.argv.slice(2))

  try {
    let result

    if (opts.noWarm) {
      const key = getBuildKey(opts.binary || defaultBinary)

      result = await launchCold({ ...opts, buildKey: key, fallbackReason: 'no_warm' })
    }
    else {
      result = await launchContext(opts)
    }
    Process.stdout.write(JSON.stringify(result) + '\n')
  }
  catch (err) {
    Process.stderr.write('warm-launch: ' + String(err && err.message || err) + '\n')
    Process.exit(2)
  }
}

export {
  coldArgs,
  contextRequest,
  defaultBinary,
  defaultPoolDir,
  getBuildKey,
  goodBuildKey,
  launchCold,
  launchContext,
  openPoolConnection,
  poolRequest,
  poolSocketPath,
  resolvePath,
  tryWarm,
}

const isMain = Process.argv[ 1 ] && Path.resolve(Process.argv[ 1 ]) == Path.resolve(Url.fileURLToPath(import.meta.url))

if (isMain) {
  try {
    await main()
  }
  catch (err) {
    Process.stderr.write('warm-launch: ' + String(err && err.stack || err) + '\n')
    Process.exit(1)
  }
}
