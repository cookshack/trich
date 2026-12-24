#!/usr/bin/env node

// M5-T8 containerized opencode launch adapter (M5-T5 prep).
//
// Starts an isolated opencode agent container through Docker or Podman. The
// container receives:
//   - the workspace directory bind-mounted read-write at /work only
//   - a private container HOME/XDG tree under --state-dir/container/home
//     (0700), never the host $HOME, host XDG dirs, or host opencode auth/config
//   - a random OPENCODE_PASSWORD written to 0600 files under --state-dir and
//     passed to the runtime with --env-file, never on argv/stdout/logs/summary
//   - an optional provider env file (--env-file PATH, mode 0600) validated by
//     stat only and passed through as another runtime --env-file (values are
//     never read or printed by this launcher)
//   - only the loopback publish 127.0.0.1:<ephemeral-host-port>:4096
//   - unique container name + trich labels, and logs in a 0600 file under
//     --state-dir
//
// Auth is HTTP Basic (opencode:<password>) as observed on opencode v2.4.4.
// The default image is `opencode` (owner-provided; must have opencode on its
// entrypoint/PATH accepting `serve --hostname 0.0.0.0 --port 4096`).
//
// CLI:
//   node container-launch.mjs --work DIR --state-dir DIR [--runtime auto|docker|podman]
//       [--image IMAGE] [--port N] [--env-file PATH] [--permission-ask] [--keep]
//   node container-launch.mjs --stop NAME [--runtime auto|docker|podman] [--keep]
//   node container-launch.mjs --kill NAME [--runtime auto|docker|podman] [--keep]
//
// Prints one JSON summary line (never passwords or secret values). Stop with
// `--stop NAME` or `--kill NAME` (NAME is the container name or id from the
// summary; validated before use and passed in an argv array, never a shell).

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import {
  authHeaderFromPassword, freePort, waitForServer,
} from '../m4/opencode-launch.mjs'

export const DEFAULT_IMAGE = 'opencode'
export const CONTAINER_PORT = 4096
const DEFAULT_CONTAINER_MEMORY = '8g'
const DEFAULT_CONTAINER_PIDS = '4096'
export const CONTAINER_HOME = '/home/opencode'
export const WORK_DIR = '/work'

export class ContainerLaunchError extends Error {
  constructor(code, message, details = {}) {
    super(message)
    this.name = 'ContainerLaunchError'
    this.code = code
    this.details = details
  }
}

function fail(code, message, details) {
  throw new ContainerLaunchError(code, message, details)
}

function findOnPath(name, env = Process.env) {
  const dirs = (env.PATH || '').split(':').filter(Boolean)

  for (const dir of dirs) {
    const candidate = Path.join(dir, name)

    try {
      const st = Fs.statSync(candidate)

      if (st.isFile() && (st.mode & 0o111) != 0)
        return candidate
    }
    catch {
    }
  }
  return null
}

export function detectRuntime(requested = 'auto', env = Process.env) {
  const want = requested || 'auto'

  if (want == 'auto') {
    for (const name of [ 'docker', 'podman' ]) {
      const path = findOnPath(name, env)

      if (path)
        return { runtime: name, path }
    }
    return fail('runtime_unavailable',
      'no container runtime available: neither docker nor podman found on PATH ' +
      '(install/provide docker or podman, or pass --runtime docker|podman)',
      { requested: want, searched: [ 'docker', 'podman' ] })
  }
  if (want != 'docker' && want != 'podman')
    return fail('invalid_runtime',
      'unsupported container runtime: ' + want + ' (use auto, docker, or podman)',
      { requested: want })
  const path = findOnPath(want, env)

  if (path)
    return { runtime: want, path }
  return fail('runtime_unavailable',
    'container runtime "' + want + '" not found on PATH ' +
    '(install/provide ' + want + ' or pass --runtime auto|docker|podman)',
    { requested: want, searched: [ want ] })
}

function isPathInside(parent, child) {
  const rel = Path.relative(parent, child)

  if (rel == '')
    return true
  return rel != '..' && (rel.split(Path.sep)[ 0 ] != '..') &&
    Path.isAbsolute(rel) == false
}

export function sanitizeRef(ref) {
  if (typeof ref != 'string' ||
      !/^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/.test(ref))
    return fail('invalid_ref',
      'invalid container reference (expected name/id of [A-Za-z0-9_.-]): ' +
      JSON.stringify(ref).slice(0, 80),
      { ref_length: typeof ref == 'string' ? ref.length : null })
  return ref
}

function validateProviderEnvFile(file) {
  const resolved = Path.resolve(file)
  let st

  try {
    st = Fs.lstatSync(resolved)
  }
  catch {
    return fail('invalid_env_file',
      'provider env file not found: ' + resolved, { path: resolved })
  }
  if (st.isSymbolicLink() || st.isFile() == false)
    return fail('invalid_env_file',
      'provider env file must be a regular file (not a symlink or directory): ' +
      resolved, { path: resolved })
  const mode = st.mode & 0o777

  if (mode != 0o600)
    return fail('invalid_env_file',
      'provider env file must be mode 0600 (got 0' + mode.toString(8) + '): ' +
      resolved, { path: resolved, mode: '0' + mode.toString(8) })
  return resolved
}

function writePrivateFile(path, text) {
  Fs.writeFileSync(path, text, { mode: 0o600 })
  Fs.chmodSync(path, 0o600)
}

function appendLog(logPath, text) {
  if (text == '' || text == null)
    return
  Fs.appendFileSync(logPath, text, { mode: 0o600 })
  Fs.chmodSync(logPath, 0o600)
}

function runtimeCapture(runtimePath, args, opts = {}) {
  const r = spawnSync(runtimePath, args, {
    encoding: 'utf8',
    env: opts.env || Process.env,
    timeout: opts.timeoutMs || 30000,
    maxBuffer: 4 * 1024 * 1024,
    stdio: [ 'ignore', 'pipe', 'pipe' ],
  })

  if (r.error)
    return fail('runtime_exec_failed',
      'failed to execute container runtime ' + runtimePath + ': ' + r.error.message,
      { runtime: opts.runtime || null, command: args[ 0 ] || null })
  return {
    status: r.status,
    signal: r.signal || null,
    stdout: r.stdout || '',
    stderr: r.stderr || '',
  }
}

function fetchLogs(runtimePath, ref, logPath, runtime, env) {
  const r = runtimeCapture(runtimePath, [ 'logs', '--tail', '200', ref ],
    { timeoutMs: 5000, runtime, env })
  const text = (r.stdout || '') + (r.stderr || '')

  if (text != '')
    appendLog(logPath, text)
  return r
}

function stopRuntimeContainer(runtimePath, ref, opts = {}) {
  const { signal = 'SIGTERM', keep = false, runtime = null, env = null } = opts
  let stopResult
  let removeResult = null

  if (signal == 'SIGKILL')
    stopResult = runtimeCapture(runtimePath, [ 'kill', ref ],
      { timeoutMs: 10000, runtime, env })
  else
    stopResult = runtimeCapture(runtimePath, [ 'stop', '-t', '2', ref ],
      { timeoutMs: 15000, runtime, env })
  if (keep == false)
    removeResult = runtimeCapture(runtimePath, [ 'rm', '-f', ref ],
      { timeoutMs: 15000, runtime, env })
  return {
    signal,
    stopped: stopResult.status == 0,
    removed: keep == false && removeResult != null && removeResult.status == 0,
    stop_status: stopResult.status,
    remove_status: removeResult ? removeResult.status : null,
  }
}

export async function startOpenCodeContainer(opts = {}) {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const stateDir = Path.resolve(opts.stateDir ||
    Path.join(tmpBase, 'm5-container-' + Process.pid + '-' + Date.now()))
  const work = Path.resolve(opts.work || Path.join(stateDir, 'work'))

  if (isPathInside(work, stateDir) || isPathInside(stateDir, work))
    return fail('invalid_paths',
      '--work and --state-dir must not overlap (state-dir holds private ' +
      'password/log/config files and must not be bind-mounted into the container)',
      { work, stateDir })
  const runtimeEnv = opts.env || Process.env
  const detected = detectRuntime(opts.runtime || 'auto', runtimeEnv)
  const runtimePath = opts.runtimePath || detected.path
  const runtime = detected.runtime
  const providerEnvFile = opts.envFile ? validateProviderEnvFile(opts.envFile) : null
  const image = opts.image || DEFAULT_IMAGE

  if (typeof image != 'string' || image.trim() == '')
    return fail('invalid_image', 'container image must be a non-empty string')
  let requestedPort = null

  if (opts.port != null) {
    requestedPort = Number(opts.port)
    if (Number.isInteger(requestedPort) == false ||
        requestedPort < 1 || requestedPort > 65535)
      return fail('invalid_port', '--port must be an integer in 1..65535',
        { port: opts.port })
  }

  try {
    Fs.mkdirSync(stateDir, { recursive: true, mode: 0o700 })
    Fs.chmodSync(stateDir, 0o700)
  }
  catch (err) {
    return fail('state_dir_failed',
      'cannot create private state directory ' + stateDir + ': ' + err.message,
      { stateDir })
  }
  try {
    Fs.mkdirSync(work, { recursive: true })
    if (Fs.statSync(work).isDirectory() == false)
      return fail('invalid_work', '--work is not a directory: ' + work, { work })
  }
  catch (err) {
    if (err instanceof ContainerLaunchError)
      throw err
    return fail('invalid_work', 'cannot create workspace ' + work + ': ' + err.message,
      { work })
  }

  const containerDir = Path.join(stateDir, 'container')
  const containerHome = Path.join(containerDir, 'home')
  const configBase = Path.join(containerHome, '.config')
  const configDir = Path.join(configBase, 'opencode')
  const dataDir = Path.join(containerHome, '.local', 'share')
  const cacheDir = Path.join(containerHome, '.cache')
  const xdgStateDir = Path.join(containerHome, '.local', 'state')
  const logPath = Path.join(stateDir, 'opencode.log')
  const passwordFile = Path.join(stateDir, 'password')
  const passwordEnvFile = Path.join(stateDir, 'password.env')

  for (const d of [ containerDir, containerHome, configBase, configDir,
    dataDir, cacheDir, xdgStateDir ]) {
    Fs.mkdirSync(d, { recursive: true, mode: 0o700 })
    Fs.chmodSync(d, 0o700)
  }
  if (opts.permissionAsk)
    writePrivateFile(Path.join(configDir, 'opencode.json'),
      JSON.stringify({ permission: 'ask' }) + '\n')
  Fs.writeFileSync(logPath, '', { mode: 0o600 })
  Fs.chmodSync(logPath, 0o600)

  const suppliedPassword = opts.password

  if (suppliedPassword != null &&
      (typeof suppliedPassword != 'string' || suppliedPassword.length < 1 ||
       /[\r\n]/.test(suppliedPassword)))
    return fail('invalid_password',
      'password must be a non-empty single-line string')
  const password = suppliedPassword ||
    Crypto.randomBytes(18).toString('base64url')
  const auth = authHeaderFromPassword(password)

  writePrivateFile(passwordFile, password + '\n')
  writePrivateFile(passwordEnvFile, 'OPENCODE_PASSWORD=' + password + '\n')

  const port = requestedPort || await freePort()
  const hostname = '127.0.0.1'
  const base = 'http://' + hostname + ':' + port
  const instanceId = Crypto.randomBytes(8).toString('hex')
  const name = 'trich-opencode-' + Process.pid + '-' + instanceId
  const labels = {
    'trich.managed': 'true',
    'trich.component': 'opencode',
    'trich.instance': instanceId,
  }
  const mounts = [
    work + ':' + WORK_DIR + ':rw',
    containerHome + ':' + CONTAINER_HOME + ':rw',
  ]
  const containerMemory = opts.memory || Process.env.TRICH_CODE_MEMORY ||
    DEFAULT_CONTAINER_MEMORY
  const containerSwap = opts.swap || Process.env.TRICH_CODE_SWAP || containerMemory
  const containerPids = String(opts.pids || Process.env.TRICH_CODE_PIDS ||
    DEFAULT_CONTAINER_PIDS)
  // Keep the image ENTRYPOINT (opencode-bred uses tini as PID 1), so do not
  // pass --entrypoint or --init here; any future entrypoint override must
  // request runtime init to preserve PID 1 reaping.
  const runArgs = [
    'run', '--detach',
    '--name', name,
    '--label', 'trich.managed=' + labels[ 'trich.managed' ],
    '--label', 'trich.component=' + labels[ 'trich.component' ],
    '--label', 'trich.instance=' + labels[ 'trich.instance' ],
    '--memory', containerMemory,
    '--memory-swap', containerSwap,
    '--pids-limit', containerPids,
    '--publish', hostname + ':' + port + ':' + String(CONTAINER_PORT),
    '--volume', mounts[ 0 ],
    '--volume', mounts[ 1 ],
    '--workdir', WORK_DIR,
    '--env', 'HOME=' + CONTAINER_HOME,
    '--env', 'XDG_CONFIG_HOME=' + CONTAINER_HOME + '/.config',
    '--env', 'XDG_DATA_HOME=' + CONTAINER_HOME + '/.local/share',
    '--env', 'XDG_CACHE_HOME=' + CONTAINER_HOME + '/.cache',
    '--env', 'XDG_STATE_HOME=' + CONTAINER_HOME + '/.local/state',
    '--env-file', passwordEnvFile,
  ]

  if (providerEnvFile)
    runArgs.push('--env-file', providerEnvFile)
  runArgs.push(image, 'serve', '--hostname', '0.0.0.0',
    '--port', String(CONTAINER_PORT))

  appendLog(logPath,
    '[container-launch] runtime=' + runtime + ' image=' + image +
    ' name=' + name + ' publish=' + hostname + ':' + port + ':' +
    String(CONTAINER_PORT) + '\n')
  const runResult = runtimeCapture(runtimePath, runArgs,
    { timeoutMs: opts.runTimeoutMs || 30000, runtime, env: runtimeEnv })

  if (runResult.stdout != '')
    appendLog(logPath, runResult.stdout)
  if (runResult.stderr != '')
    appendLog(logPath, runResult.stderr)
  if (runResult.status != 0) {
    runtimeCapture(runtimePath, [ 'rm', '-f', name ],
      { timeoutMs: 10000, runtime, env: runtimeEnv })
    let logs = ''

    try { logs = Fs.readFileSync(logPath, 'utf8').slice(-500) } catch {}
    return fail('container_start_failed',
      'container runtime failed to start container (exit ' +
      String(runResult.status) + ')' +
      (logs ? ' log=' + logs.replace(/\s+/g, ' ').trim() : ''),
      { runtime, image, name, exit_status: runResult.status })
  }
  let ref = runResult.stdout.trim().split(/\r?\n/)[ 0 ].trim()

  if (/^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/.test(ref) == false)
    ref = name
  try {
    ref = sanitizeRef(ref)
  }
  catch {
    ref = name
  }
  let info

  try {
    info = await waitForServer(base, auth, opts.timeoutMs || 15000)
  }
  catch (err) {
    try { fetchLogs(runtimePath, ref, logPath, runtime, runtimeEnv) } catch {}
    try {
      runtimeCapture(runtimePath, [ 'kill', ref ],
        { timeoutMs: 10000, runtime, env: runtimeEnv })
    }
    catch {}
    try {
      runtimeCapture(runtimePath, [ 'rm', '-f', ref ],
        { timeoutMs: 15000, runtime, env: runtimeEnv })
    }
    catch {}
    let logs = ''

    try { logs = Fs.readFileSync(logPath, 'utf8').slice(-500) } catch {}
    return fail('auth_wait_failed',
      err.message + (logs ? ' log=' + logs.replace(/\s+/g, ' ').trim() : ''),
      { runtime, name, ref, base })
  }
  try { fetchLogs(runtimePath, ref, logPath, runtime, runtimeEnv) } catch {}
  const keep = Boolean(opts.keep)

  async function stop(signalOrOpts = 'SIGTERM') {
    let signal = signalOrOpts

    if (signalOrOpts && typeof signalOrOpts == 'object')
      signal = signalOrOpts.signal ||
        (signalOrOpts.kill ? 'SIGKILL' : 'SIGTERM')
    try { fetchLogs(runtimePath, ref, logPath, runtime, runtimeEnv) } catch {}
    const r = stopRuntimeContainer(runtimePath, ref,
      { signal, keep, runtime, env: runtimeEnv })

    return { name, container_id: ref, runtime, ...r }
  }

  async function remove() {
    const r = runtimeCapture(runtimePath, [ 'rm', '-f', ref ],
      { timeoutMs: 15000, runtime, env: runtimeEnv })

    return { name, container_id: ref, runtime, removed: r.status == 0 }
  }

  return {
    runtime,
    runtime_path: runtimePath,
    image,
    name,
    container_id: ref,
    labels,
    mounts,
    container_port: CONTAINER_PORT,
    hostname,
    port,
    base,
    work,
    stateDir,
    containerDir,
    containerHome,
    configDir,
    logPath,
    log_file: logPath,
    passwordFile,
    passwordEnvFile,
    providerEnvFile,
    permissionAsk: Boolean(opts.permissionAsk),
    keep,
    info,
    stop,
    remove,
  }
}

/* CLI --------------------------------------------------------------------- */

function parseCli(argv) {
  const opts = { runtime: 'auto' }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[ i ]

    if (a == '--help' || a == '-h')
      opts.help = true
    else if (a == '--stop' || a == '--kill') {
      opts.stop = a
      opts.ref = argv[ ++i ]
    }
    else if (a == '--keep')
      opts.keep = true
    else if (a == '--permission-ask')
      opts.permissionAsk = true
    else if (a == '--work' || a == '--state-dir' || a == '--port' ||
             a == '--runtime' || a == '--image' || a == '--env-file') {
      const key = {
        '--work': 'work', '--state-dir': 'stateDir', '--port': 'port',
        '--runtime': 'runtime', '--image': 'image', '--env-file': 'envFile',
      }[ a ]
      const value = argv[ ++i ]

      if (value == null)
        throw new ContainerLaunchError('invalid_option',
          a + ' requires a value')
      opts[ key ] = a == '--port' ? Number(value) : value
    }
    else
      throw new ContainerLaunchError('invalid_option',
        'unknown option: ' + a)
  }
  return opts
}

function usage() {
  Process.stdout.write(
    'usage: container-launch.mjs --work DIR --state-dir DIR ' +
    '[--runtime auto|docker|podman]\n' +
    '       [--image IMAGE] [--port N] [--env-file PATH] ' +
    '[--permission-ask] [--keep]\n' +
    '       container-launch.mjs --stop NAME | --kill NAME ' +
    '[--runtime auto|docker|podman] [--keep]\n')
}

async function cliMain() {
  const opts = parseCli(Process.argv.slice(2))

  if (opts.help) {
    usage()
    return
  }
  if (opts.stop) {
    const ref = sanitizeRef(opts.ref)
    const detected = detectRuntime(opts.runtime || 'auto')
    const r = stopRuntimeContainer(detected.path, ref,
      { signal: opts.stop == '--kill' ? 'SIGKILL' : 'SIGTERM',
        keep: Boolean(opts.keep), runtime: detected.runtime })

    Process.stdout.write(JSON.stringify({
      runtime: detected.runtime,
      container_id: ref,
      stopped: r.stopped,
      removed: r.removed,
      signal: r.signal,
    }) + '\n')
    return
  }
  if (opts.work == null || opts.stateDir == null)
    throw new ContainerLaunchError('invalid_option',
      '--work and --state-dir are required')
  if (opts.runtime != 'auto' && opts.runtime != 'docker' &&
      opts.runtime != 'podman')
    throw new ContainerLaunchError('invalid_runtime',
      'unsupported container runtime: ' + opts.runtime +
      ' (use auto, docker, or podman)')
  const srv = await startOpenCodeContainer(opts)

  Process.stdout.write(JSON.stringify({
    schema: 'trich-m5-container-launch',
    schema_version: 1,
    runtime: srv.runtime,
    image: srv.image,
    container_id: srv.container_id,
    container_name: srv.name,
    host: srv.hostname,
    port: srv.port,
    container_port: srv.container_port,
    url: srv.base,
    work: srv.work,
    state_dir: srv.stateDir,
    log_file: srv.logPath,
    password_file: srv.passwordFile,
    password_env_file: srv.passwordEnvFile,
    provider_env_file_configured: Boolean(srv.providerEnvFile),
    permission_ask: srv.permissionAsk,
    keep: srv.keep,
    version: srv.info.version,
    opencode_version: srv.info.version,
  }) + '\n')
}

if (Process.argv[ 1 ] && Url.pathToFileURL(Process.argv[ 1 ]).href == import.meta.url) {
  cliMain().catch(err => {
    const code = err && err.code || 'error'
    const details = err && err.details || {}
    const out = {
      error: {
        code,
        message: String(err && err.message || err),
        details,
      },
    }

    Process.stderr.write(JSON.stringify(out) + '\n')
    Process.exit(2)
  })
}
