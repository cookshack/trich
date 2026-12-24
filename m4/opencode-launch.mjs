#!/usr/bin/env node

// M4-T1 real opencode server orchestration helper.
//
// Starts a private, isolated `opencode serve` process for M4 real-server
// validation (no Docker/Podman required). The server runs with:
//   - private HOME / XDG directories under --state-dir (0700)
//   - OPENCODE_PASSWORD from a random secret written to a 0600 file; the
//     password itself is never printed or passed on the command line
//   - a workspace directory passed to --work (used when sessions are created)
//   - optional permission config (--permission-ask sets {"permission":"ask"})
//
// Auth is HTTP Basic (opencode:<password>) as observed on opencode v2.4.4.
// The helper exposes startOpenCodeServer() for real-smoke.mjs and a small CLI:
//   node opencode-launch.mjs --work DIR --state-dir DIR [--port N] [--keep]
// Prints one JSON summary line (url, host, port, pid, password_file, version,
// not the password). Stop with: node opencode-launch.mjs --stop PID
// (sends SIGTERM to the process group; use --kill for SIGKILL).

import { spawn, spawnSync } from 'node:child_process'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

export function authHeaderFromPassword(password) {
  return 'Basic ' + Buffer.from('opencode:' + password).toString('base64')
}

export function authEnvValue(password) {
  return 'opencode:' + password
}

export function freePort() {
  return new Promise((resolve, reject) => {
    const s = Net.createServer()

    s.once('error', reject)
    s.listen(0, '127.0.0.1', () => {
      const p = s.address().port

      s.close(() => resolve(p))
    })
  })
}

export async function apiRequest(base, auth, method, path, body) {
  const headers = { authorization: auth }

  if (body !== undefined)
    headers['content-type'] = 'application/json'
  const res = await fetch(base + path, {
    method, headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  let json = null

  try {
    json = text ? JSON.parse(text) : null
  }
  catch {
  }
  return { status: res.status, json, text }
}

export async function waitForServer(base, auth, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    try {
      const r = await apiRequest(base, auth, 'GET', '/api/info')

      if (r.status == 200 && r.json && r.json.version)
        return r.json
    }
    catch {
    }
    if (Date.now() >= deadline)
      throw new Error('timed out waiting for opencode server at ' + base)
    await new Promise(r => setTimeout(r, 100))
  }
}

export async function startOpenCodeServer(opts = {}) {
  const stateDir = Path.resolve(opts.stateDir ||
    Path.join('/tmp/opencode', 'm4-opencode-' + Process.pid + '-' + Date.now()))
  const home = Path.join(stateDir, 'home')
  const work = Path.resolve(opts.work || Path.join(stateDir, 'work'))
  const logPath = Path.join(stateDir, 'opencode.log')
  const passwordFile = Path.join(stateDir, 'password')

  Fs.mkdirSync(home, { recursive: true, mode: 0o700 })
  Fs.chmodSync(home, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  const configDir = Path.join(home, '.config', 'opencode')

  Fs.mkdirSync(configDir, { recursive: true, mode: 0o700 })
  if (opts.permissionAsk)
    Fs.writeFileSync(Path.join(configDir, 'opencode.json'),
      JSON.stringify({ permission: 'ask' }) + '\n', { mode: 0o600 })

  const password = opts.password || Crypto.randomBytes(18).toString('base64url')
  const auth = authHeaderFromPassword(password)

  Fs.writeFileSync(passwordFile, password + '\n', { mode: 0o600 })
  Fs.chmodSync(passwordFile, 0o600)

  const port = opts.port || await freePort()
  const hostname = opts.hostname || '127.0.0.1'
  const bin = opts.bin || Process.env.OPENCODE_BIN || 'opencode'
  const env = {
    ...Process.env,
    HOME: home,
    XDG_DATA_HOME: Path.join(home, '.local', 'share'),
    XDG_CONFIG_HOME: Path.join(home, '.config'),
    XDG_CACHE_HOME: Path.join(home, '.cache'),
    XDG_STATE_HOME: Path.join(home, '.local', 'state'),
    OPENCODE_PASSWORD: password,
  }

  const logFd = Fs.openSync(logPath, 'w+', 0o600)
  const child = spawn(bin, [
    'serve', '--hostname', hostname, '--port', String(port),
  ], {
    cwd: work,
    env,
    detached: true,
    stdio: [ 'ignore', logFd, logFd ],
  })

  Fs.closeSync(logFd)
  let exited = null
  const exitPromise = new Promise(resolve => {
    child.once('exit', (code, signal) => {
      exited = { code, signal }
      resolve(exited)
    })
  })
  const base = 'http://' + hostname + ':' + port
  let info

  try {
    info = await waitForServer(base, auth, opts.timeoutMs || 15000)
  }
  catch (err) {
    try {
      Process.kill(-child.pid, 'SIGKILL')
    }
    catch {
      try { child.kill('SIGKILL') } catch {}
    }
    let logs = ''

    try { logs = Fs.readFileSync(logPath, 'utf8').slice(-500) } catch {}
    throw new Error(err.message + (logs ? ' log=' + logs.replace(/\s+/g, ' ').trim() : ''))
  }

  async function stop(signal = 'SIGTERM') {
    if (exited)
      return exited
    try {
      Process.kill(-child.pid, signal)
    }
    catch {
      try { child.kill(signal) } catch {}
    }
    const timer = setTimeout(() => {
      if (exited == null) {
        try { Process.kill(-child.pid, 'SIGKILL') } catch {}
      }
    }, 2000)
    const r = await exitPromise

    clearTimeout(timer)
    return r
  }

  return {
    child, pid: child.pid, port, hostname, base, work, stateDir, home,
    logPath, passwordFile, password, auth, info,
    stop,
    async waitExit(timeoutMs = 5000) {
      if (exited)
        return exited
      return await Promise.race([
        exitPromise,
        new Promise(resolve => setTimeout(() => resolve(null), timeoutMs)),
      ])
    },
  }
}

/* CLI --------------------------------------------------------------------- */

function parseCli(argv) {
  const opts = {}

  for (let i = 0; i < argv.length; i++) {
    const a = argv[ i ]

    if (a == '--help' || a == '-h')
      opts.help = true
    else if (a == '--stop' || a == '--kill') {
      opts.stop = a
      opts.pid = Number(argv[ ++i ])
    }
    else if (a == '--keep')
      opts.keep = true
    else if (a == '--permission-ask')
      opts.permissionAsk = true
    else if (a == '--work' || a == '--state-dir' || a == '--port' ||
             a == '--hostname' || a == '--bin') {
      const key = {
        '--work': 'work', '--state-dir': 'stateDir', '--port': 'port',
        '--hostname': 'hostname', '--bin': 'bin',
      }[ a ]

      opts[ key ] = a == '--port' ? Number(argv[ ++i ]) : argv[ ++i ]
    }
    else
      throw new Error('unknown option: ' + a)
  }
  return opts
}

async function cliMain() {
  const opts = parseCli(Process.argv.slice(2))

  if (opts.help) {
    Process.stdout.write(
      'usage: opencode-launch.mjs --work DIR --state-dir DIR [--port N] [--permission-ask]\n' +
      '       opencode-launch.mjs --stop PID | --kill PID\n')
    return
  }
  if (opts.stop) {
    if (!Number.isInteger(opts.pid) || opts.pid <= 1)
      throw new Error('--stop needs a pid')
    try {
      Process.kill(-opts.pid, opts.stop == '--kill' ? 'SIGKILL' : 'SIGTERM')
    }
    catch {
      Process.kill(opts.pid, opts.stop == '--kill' ? 'SIGKILL' : 'SIGTERM')
    }
    Process.stdout.write(JSON.stringify({ stopped: opts.pid }) + '\n')
    return
  }
  if (!opts.work || !opts.stateDir)
    throw new Error('--work and --state-dir are required')
  const srv = await startOpenCodeServer(opts)

  // The server is spawned detached so the CLI can return its summary and leave
  // the server alive for a context service or a manual host run. Stop it with
  // `opencode-launch.mjs --stop PID`; the password lives only in password_file.
  srv.child.unref()
  Process.stdout.write(JSON.stringify({
    url: srv.base, host: srv.hostname, port: srv.port, pid: srv.pid,
    work: srv.work, state_dir: srv.stateDir, password_file: srv.passwordFile,
    version: srv.info.version,
  }) + '\n')
}

if (Process.argv[ 1 ] && Url.pathToFileURL(Process.argv[ 1 ]).href == import.meta.url) {
  cliMain().catch(err => {
    Process.stderr.write('opencode-launch: ' + String(err && err.message || err) + '\n')
    Process.exit(2)
  })
}
