#!/usr/bin/env node

// M5-T8 deterministic fake-runtime check for container-launch.mjs.
//
// Puts fake `docker` and `podman` Node shims on a temp PATH. The shims record
// argv/env-file values and start a tiny local HTTP /api/info responder on the
// published host port, so start/auth-wait/summary/stop/cleanup paths run
// end-to-end without Docker or Podman. Asserts loopback-only publish,
// workspace-only + isolated state mounts, no host auth mounts, secrets never in
// argv/summary/log, 0600/0700 file modes, stop/remove + --keep cleanup, missing
// runtime refusal, invalid env-file refusal, sanitized refs, timeout cleanup,
// and no leaked helper processes or temp dirs.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { authHeaderFromPassword, freePort } from '../m4/opencode-launch.mjs'
import { startOpenCodeContainer } from './container-launch.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const launcher = Path.join(here, 'container-launch.mjs')
const providerSentinel = 'sk-sentinel-provider-7f3a9c2e'

function check(cond, message) {
  if (!cond)
    throw new Error(message)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

async function waitUntil(fn, description, timeoutMs = 3000, intervalMs = 25) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    let v

    try {
      v = await fn()
    }
    catch {
      v = false
    }
    if (v)
      return v
    if (Date.now() >= deadline)
      throw new Error('timed out waiting for ' + description)
    await sleep(intervalMs)
  }
}

function fileMode(path) {
  return Fs.statSync(path).mode & 0o777
}

function readRecords(fakeState) {
  const file = Path.join(fakeState, 'record.jsonl')

  if (Fs.existsSync(file) == false)
    return []
  return Fs.readFileSync(file, 'utf8').split('\n')
    .map(l => l.trim()).filter(Boolean).map(l => JSON.parse(l))
}

function argValues(argv, names) {
  const out = []

  for (let i = 0; i < argv.length; i++)
    if (names.includes(argv[ i ]))
      out.push(argv[ i + 1 ])
  return out
}

function runtimeNames(records, runtime, command) {
  return records.filter(r => r.runtime == runtime && r.argv[ 0 ] == command)
}

const fakeHelperSource = `'use strict'
const Http = require('node:http')
const port = Number(process.argv[2])
const password = process.env.FAKE_OPENCODE_PASSWORD || ''
const expected = 'Basic ' + Buffer.from('opencode:' + password).toString('base64')
const server = Http.createServer((req, res) => {
  if (req.url == '/api/info') {
    if (req.headers.authorization != expected) {
      res.writeHead(401, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ error: 'unauthorized' }))
      return
    }
    res.writeHead(200, { 'content-type': 'application/json' })
    res.end(JSON.stringify({ version: 'opencode v2.4.4-fake' }))
    return
  }
  res.writeHead(404)
  res.end()
})
server.on('error', () => process.exit(1))
server.listen(port, '127.0.0.1')
const timer = setTimeout(() => process.exit(0), 30000)
timer.unref()
function bye() {
  try { server.close() } catch {}
  process.exit(0)
}
process.on('SIGTERM', bye)
process.on('SIGINT', bye)
`

const fakeShimSource = `#!/usr/bin/env node
'use strict'
const Fs = require('node:fs')
const Path = require('node:path')
const Crypto = require('node:crypto')
const { spawn } = require('node:child_process')

const fakeState = process.env.FAKE_RUNTIME_STATE
if (!fakeState) {
  process.stderr.write('fake-runtime: FAKE_RUNTIME_STATE missing\\n')
  process.exit(90)
}
const runtimeName = Path.basename(process.argv[1])
const argv = process.argv.slice(2)
const recordFile = Path.join(fakeState, 'record.jsonl')
const pidsDir = Path.join(fakeState, 'pids')
const helpersFile = Path.join(fakeState, 'helpers.jsonl')
const helperPath = Path.join(fakeState, 'fake-opencode-helper.cjs')
Fs.mkdirSync(pidsDir, { recursive: true })

function record(extra) {
  Fs.appendFileSync(recordFile,
    JSON.stringify({ runtime: runtimeName, argv, ...extra }) + '\\n')
}

function readPidFile(ref) {
  try {
    const pid = Number(Fs.readFileSync(Path.join(pidsDir, ref + '.pid'), 'utf8').trim())
    return Number.isInteger(pid) && pid > 1 ? pid : null
  }
  catch {
    return null
  }
}

function removePidFiles(ref, pid) {
  let names = []
  try { names = Fs.readdirSync(pidsDir) } catch { return }
  for (const name of names) {
    const file = Path.join(pidsDir, name)
    let content = ''
    try { content = Fs.readFileSync(file, 'utf8').trim() } catch {}
    if (name == ref + '.pid' || (pid && content == String(pid)))
      try { Fs.rmSync(file, { force: true }) } catch {}
  }
}

if (argv[ 0 ] == 'run') {
  const env = {}
  const envFiles = []
  for (let i = 1; i < argv.length; i++) {
    const a = argv[ i ]
    if (a == '--env' || a == '-e') {
      const kv = argv[ ++i ] || ''
      const idx = kv.indexOf('=')
      if (idx > 0)
        env[ kv.slice(0, idx) ] = kv.slice(idx + 1)
    }
    else if (a == '--env-file') {
      const file = argv[ ++i ]
      let mode = null
      let text = ''
      try {
        const st = Fs.statSync(file)
        mode = (st.mode & 0o777).toString(8)
        text = Fs.readFileSync(file, 'utf8')
      }
      catch {
      }
      envFiles.push({ path: file, mode })
      for (const raw of text.split(/\\r?\\n/)) {
        const line = raw.trim()
        if (!line || line.startsWith('#'))
          continue
        const idx = line.indexOf('=')
        if (idx > 0)
          env[ line.slice(0, idx) ] = line.slice(idx + 1)
      }
    }
  }
  const name = (() => {
    const idx = argv.indexOf('--name')
    return idx >= 0 ? argv[ idx + 1 ] : 'unnamed'
  })()
  const pubIdx = argv.indexOf('--publish')
  const publish = pubIdx >= 0 ? argv[ pubIdx + 1 ] : ''
  const m = /^127\\.0\\.0\\.1:(\\d+):(\\d+)$/.exec(publish)
  const hostPort = m ? Number(m[ 1 ]) : 0
  const id = Crypto.randomBytes(6).toString('hex')
  let pid = null
  if (!process.env.FAKE_RUNTIME_NO_SERVER && m) {
    const child = spawn(process.execPath,
      [ helperPath, String(hostPort) ], {
        env: { ...process.env,
          FAKE_OPENCODE_PASSWORD: env.OPENCODE_PASSWORD || '',
          FAKE_CONTAINER_NAME: name },
        detached: true,
        stdio: 'ignore',
      })
    child.unref()
    pid = child.pid
    Fs.writeFileSync(Path.join(pidsDir, name + '.pid'), String(pid))
    Fs.writeFileSync(Path.join(pidsDir, id + '.pid'), String(pid))
    Fs.appendFileSync(helpersFile,
      JSON.stringify({ name, id, pid }) + '\\n')
  }
  record({ env, envFiles, name, container_id: id, publish, host_port: hostPort,
    helper_pid: pid })
  process.stdout.write(id + '\\n')
  process.exit(0)
}

if (argv[ 0 ] == 'logs') {
  record({})
  process.stdout.write('[fake-opencode] serve listening on 0.0.0.0:4096\\n')
  process.exit(0)
}

if (argv[ 0 ] == 'stop' || argv[ 0 ] == 'kill') {
  const ref = argv[ argv.length - 1 ]
  const pid = readPidFile(ref)
  record({})
  if (pid) {
    try {
      process.kill(pid, argv[ 0 ] == 'kill' ? 'SIGKILL' : 'SIGTERM')
    }
    catch {
    }
    removePidFiles(ref, pid)
  }
  process.exit(0)
}

if (argv[ 0 ] == 'rm') {
  const ref = argv[ argv.length - 1 ]
  const pid = readPidFile(ref)
  record({})
  if (pid) {
    try { process.kill(pid, 'SIGKILL') } catch {}
    removePidFiles(ref, pid)
  }
  process.exit(0)
}

if (argv.length == 0 || argv[ 0 ] == '--version') {
  record({})
  process.stdout.write('fake ' + runtimeName + ' 1.0\\n')
  process.exit(0)
}
record({})
process.stderr.write('fake-runtime: unsupported command: ' + argv[ 0 ] + '\\n')
process.exit(1)
`

function parseErrorLine(text) {
  const lines = (text || '').trim().split('\n').filter(Boolean)

  check(lines.length > 0, 'expected a structured error line on stderr')
  try {
    return JSON.parse(lines[ lines.length - 1 ])
  }
  catch (err) {
    throw new Error('stderr is not a JSON error line: ' +
      (lines[ lines.length - 1 ] || '').slice(0, 300))
  }
}

function setEnvValue(name, value) {
  if (value == null)
    delete Process.env[ name ]
  else
    Process.env[ name ] = value
}

function pidAlive(pid) {
  try {
    const stat = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const m = /\)\s+(\S)/.exec(stat)

    if (m && m[ 1 ] == 'Z')
      return false
  }
  catch {
  }
  try {
    process.kill(pid, 0)
    return true
  }
  catch (err) {
    return err.code != 'ESRCH'
  }
}

function checkRunArgv(rec, summary, work, stateDir, opts) {
  const argv = rec.argv
  const joined = argv.join(' ')

  check(argv.includes(opts.password) == false, 'password leaked into argv')
  check(joined.includes(providerSentinel) == false,
    'provider sentinel leaked into argv')
  check(argv.includes('--name'), 'run argv missing --name')
  check(argValues(argv, [ '--name' ])[ 0 ] == summary.container_name,
    'container name mismatch')
  check(/^trich-opencode-/.test(summary.container_name),
    'container name not unique-prefixed')
  const publish = argValues(argv, [ '--publish', '-p' ])

  check(publish.length == 1, 'expected exactly one publish arg')
  check(publish[ 0 ] == '127.0.0.1:' + summary.port + ':4096',
    'publish is not loopback-only 127.0.0.1:HOSTPORT:4096: ' + publish[ 0 ])
  check(joined.includes('0.0.0.0:' + summary.port) == false,
    'host port published on non-loopback address')
  const memory = argValues(argv, [ '--memory' ])
  const wantMemory = opts.memory || '8g'

  check(memory.length == 1 && memory[ 0 ] == wantMemory,
    'run argv memory cap expected ' + wantMemory + ': ' + JSON.stringify(memory))
  const swap = argValues(argv, [ '--memory-swap' ])
  const wantSwap = opts.swap || '8g'

  check(swap.length == 1 && swap[ 0 ] == wantSwap,
    'run argv memory-swap cap expected ' + wantSwap + ': ' + JSON.stringify(swap))
  const pids = argValues(argv, [ '--pids-limit' ])
  const wantPids = opts.pids || '4096'

  check(pids.length == 1 && pids[ 0 ] == wantPids,
    'run argv pids limit expected ' + wantPids + ': ' + JSON.stringify(pids))
  const volumes = argValues(argv, [ '--volume', '-v' ])
  const containerHome = Path.join(stateDir, 'container', 'home')

  check(volumes.length == 2, 'expected exactly workspace + isolated state mounts')
  check(volumes[ 0 ] == Path.resolve(work) + ':/work:rw',
    'workspace mount is not the only rw workspace bind at /work')
  check(volumes[ 1 ] == containerHome + ':/home/opencode:rw',
    'isolated container HOME mount mismatch')
  for (const v of volumes) {
    const src = v.split(':')[ 0 ]

    check(v.includes('auth.json') == false, 'host auth file mounted')
    check(v.includes('/.local/share/opencode') == false,
      'host opencode data dir mounted')
    check(v.includes('/.config/opencode') == false,
      'host opencode config dir mounted')
    if (Process.env.HOME && Process.env.HOME != '/')
      check(src.startsWith(Process.env.HOME + Path.sep) == false,
        'host HOME path mounted into container: ' + src)
    check(src == Path.resolve(work) || src.startsWith(stateDir + Path.sep),
      'unexpected host mount source: ' + src)
    check(src != stateDir, 'private state dir itself mounted into container')
  }
  const envs = argValues(argv, [ '--env', '-e' ])

  for (const e of envs) {
    check(e.includes('OPENCODE_PASSWORD') == false,
      'password env passed via --env instead of --env-file')
    check(e.includes(providerSentinel) == false,
      'provider sentinel passed via --env')
    const kv = e.split('=')
    const key = kv[ 0 ]
    const val = kv.slice(1).join('=')

    if (key == 'HOME')
      check(val == '/home/opencode', 'container HOME not isolated')
    if (key.startsWith('XDG_'))
      check(val.startsWith('/home/opencode/'),
        'container XDG dir not isolated: ' + key)
  }
  check(envs.includes('HOME=/home/opencode'), 'missing isolated container HOME')
  check(envs.includes('XDG_CONFIG_HOME=/home/opencode/.config'),
    'missing isolated XDG_CONFIG_HOME')
  check(envs.includes('XDG_DATA_HOME=/home/opencode/.local/share'),
    'missing isolated XDG_DATA_HOME')
  check(envs.includes('XDG_CACHE_HOME=/home/opencode/.cache'),
    'missing isolated XDG_CACHE_HOME')
  check(envs.includes('XDG_STATE_HOME=/home/opencode/.local/state'),
    'missing isolated XDG_STATE_HOME')
  const envFiles = argValues(argv, [ '--env-file' ])

  check(envFiles.includes(summary.password_env_file),
    'generated 0600 password env-file not passed via --env-file')
  if (opts.providerEnv)
    check(envFiles.includes(Path.resolve(opts.providerEnv)),
      'provider env-file not passed via --env-file')
  check(argValues(argv, [ '--workdir', '-w' ])[ 0 ] == '/work',
    'container workdir not /work')
  const labels = argValues(argv, [ '--label' ])

  check(labels.includes('trich.managed=true') &&
        labels.includes('trich.component=opencode') &&
        labels.some(l => l.startsWith('trich.instance=')),
        'missing trich container labels')
  const imageIdx = argv.indexOf(summary.image)

  check(imageIdx > 0, 'image missing from run argv')
  check(argv.includes('--entrypoint') == false,
    'default image entrypoint path must not override --entrypoint')
  check(argv.includes('--init') == false,
    'default image entrypoint path keeps image tini PID 1 and must not pass --init (double init)')
  check(argValues(argv, [ '--init', '--entrypoint' ]).length == 0,
    'unexpected reaping/entrypoint flag on default image path')
  check(argv.slice(imageIdx + 1).join(' ') ==
        'serve --hostname 0.0.0.0 --port 4096',
        'container command mismatch: ' + argv.slice(imageIdx + 1).join(' '))
  check(argv.includes('--privileged') == false, 'unexpected privileged flag')
  const envFilesRec = rec.envFiles || []

  check(envFilesRec.some(e => e.path == summary.password_env_file && e.mode == '600'),
    'password env-file mode seen by runtime is not 0600')
  if (opts.providerEnv)
    check(envFilesRec.some(e => e.path == Path.resolve(opts.providerEnv) && e.mode == '600'),
      'provider env-file mode seen by runtime is not 0600')
  check(rec.env.OPENCODE_PASSWORD == opts.password,
    'password was not delivered to fake runtime via env-file env')
  if (opts.providerEnv)
    check(rec.env.FAKE_PROVIDER_KEY == providerSentinel,
      'provider env sentinel not delivered via env-file')
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const root = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m5-container-check-'))
  const binDir = Path.join(root, 'bin')
  const fakeState = Path.join(root, 'fake-state')
  const work = Path.join(root, 'work')
  const emptyBin = Path.join(root, 'empty-bin')
  const providerEnv = Path.join(root, 'provider.env')
  const oldPath = Process.env.PATH
  const oldFakeState = Process.env.FAKE_RUNTIME_STATE
  const oldNoServer = Process.env.FAKE_RUNTIME_NO_SERVER
  const oldContainerMemory = Process.env.TRICH_CODE_MEMORY
  const oldContainerSwap = Process.env.TRICH_CODE_SWAP
  const oldContainerPids = Process.env.TRICH_CODE_PIDS
  const tmpBefore = Fs.readdirSync(tmpBase)
    .filter(n => n.startsWith('m5-container-')).sort()

  try {
    for (const d of [ binDir, fakeState, work, emptyBin ])
      Fs.mkdirSync(d, { recursive: true })
    Fs.mkdirSync(Path.join(fakeState, 'pids'), { recursive: true })
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n\nfunc parse() {}\n', 'utf8')
    const helperPath = Path.join(fakeState, 'fake-opencode-helper.cjs')

    Fs.writeFileSync(helperPath, fakeHelperSource, { mode: 0o600 })
    for (const name of [ 'docker', 'podman' ]) {
      const shim = Path.join(binDir, name)

      Fs.writeFileSync(shim, fakeShimSource, { mode: 0o755 })
      Fs.chmodSync(shim, 0o755)
    }
    Fs.writeFileSync(providerEnv,
      'FAKE_PROVIDER_KEY=' + providerSentinel + '\n', { mode: 0o600 })
    Fs.chmodSync(providerEnv, 0o600)
    const testPath = binDir + ':' + (oldPath || '')
    const cliEnv = {
      ...Process.env,
      PATH: testPath,
      FAKE_RUNTIME_STATE: fakeState,
    }

    delete cliEnv.FAKE_RUNTIME_NO_SERVER
    Process.env.PATH = testPath
    Process.env.FAKE_RUNTIME_STATE = fakeState

    // 1. CLI docker start -> auth wait -> summary -> stop/remove cleanup.
    const state1 = Path.join(root, 'state1')
    const startCli = spawnSync(Process.execPath, [
      launcher, '--work', work, '--state-dir', state1,
      '--runtime', 'auto', '--image', 'test/opencode:fake',
      '--env-file', providerEnv, '--permission-ask',
    ], { encoding: 'utf8', env: cliEnv, timeout: 15000 })

    check(startCli.error == null, 'cli start spawn error: ' +
      (startCli.error && startCli.error.message))
    check(startCli.status == 0, 'cli start failed rc=' + startCli.status +
      ' stderr=' + (startCli.stderr || '').slice(0, 600))
    let summary

    try {
      summary = JSON.parse((startCli.stdout || '').trim().split('\n').pop())
    }
    catch (err) {
      throw new Error('cli summary is not one JSON line: ' + err.message)
    }
    check(summary.schema == 'trich-m5-container-launch' &&
          summary.schema_version == 1 &&
          summary.version == 'opencode v2.4.4-fake',
          'summary schema/version mismatch')
    check(summary.runtime == 'docker', 'auto runtime did not select docker')
    check(summary.image == 'test/opencode:fake', 'image not configurable')
    check(summary.host == '127.0.0.1', 'summary host not 127.0.0.1')
    check(Number.isInteger(summary.port) && summary.port > 0 &&
          summary.port != 4096 && summary.port != 65535,
          'summary host port not an ephemeral port')
    check(summary.container_port == 4096, 'container port not 4096')
    check(summary.url == 'http://127.0.0.1:' + summary.port,
      'summary url not loopback')
    check(summary.opencode_version == 'opencode v2.4.4-fake',
      'auth-wait did not get fake /api/info version')
    check(summary.permission_ask == true, 'permission_ask not recorded')
    check(fileMode(state1) == 0o700, 'state dir not 0700')
    const password = Fs.readFileSync(summary.password_file, 'utf8').trim()

    check(password.length >= 16, 'random password too short')
    check(fileMode(summary.password_file) == 0o600,
      'password file not 0600')
    check(fileMode(summary.password_env_file) == 0o600,
      'password env-file not 0600')
    check(Fs.readFileSync(summary.password_env_file, 'utf8') ==
          'OPENCODE_PASSWORD=' + password + '\n',
          'password env-file content mismatch')
    const containerHome1 = Path.join(state1, 'container', 'home')

    check(fileMode(containerHome1) == 0o700,
      'isolated container HOME not 0700')
    const configPath = Path.join(containerHome1, '.config', 'opencode',
      'opencode.json')

    check(Fs.existsSync(configPath) && fileMode(configPath) == 0o600,
      'permission-ask isolated config missing or not 0600')
    check(JSON.parse(Fs.readFileSync(configPath, 'utf8')).permission == 'ask',
      'permission-ask config wrong')
    check(fileMode(summary.log_file) == 0o600, 'container log file not 0600')
    const logText1 = Fs.readFileSync(summary.log_file, 'utf8')

    check(logText1.length > 0, 'container log file empty')
    for (const text of [ startCli.stdout, startCli.stderr, JSON.stringify(summary),
      logText1 ]) {
      check(text.includes(password) == false,
        'password leaked into cli output/summary/log')
      check(text.includes(providerSentinel) == false,
        'provider sentinel leaked into cli output/summary/log')
    }
    const unauth = await fetch(summary.url + '/api/info')

    check(unauth.status == 401, 'fake container did not require Basic auth')
    const authRes = await fetch(summary.url + '/api/info', {
      headers: { authorization: authHeaderFromPassword(password) },
    })
    const authJson = await authRes.json()

    check(authRes.status == 200 && authJson.version == 'opencode v2.4.4-fake',
      'fake /api/info did not accept Basic auth')
    let records = readRecords(fakeState)
    const run1 = runtimeNames(records, 'docker', 'run')
      .find(r => r.name == summary.container_name)

    check(run1 != null, 'fake runtime did not record docker run')
    checkRunArgv(run1, summary, work, state1,
      { password: password, providerEnv })
    check(run1.envFiles.every(e => e.mode == '600'),
      'runtime saw an env-file that was not 0600')
    check(runtimeNames(records, 'docker', 'logs').length > 0,
      'runtime logs call not recorded')
    check(Number.isInteger(run1.helper_pid) && run1.helper_pid > 1,
      'fake /api/info helper pid not recorded')
    check(pidAlive(run1.helper_pid), 'fake /api/info helper not running')
    const stopCli = spawnSync(Process.execPath, [
      launcher, '--stop', summary.container_id,
    ], { encoding: 'utf8', env: cliEnv, timeout: 15000 })

    check(stopCli.status == 0, 'cli stop failed rc=' + stopCli.status +
      ' stderr=' + (stopCli.stderr || '').slice(0, 600))
    const stopJson = JSON.parse((stopCli.stdout || '').trim())

    check(stopJson.stopped == true && stopJson.removed == true,
      'cli stop did not stop+remove container')
    check((stopCli.stdout || '').includes(password) == false,
      'password leaked into stop summary')
    records = readRecords(fakeState)
    const ref1 = summary.container_id
    const stopRec = runtimeNames(records, 'docker', 'stop')
      .find(r => r.argv.includes(ref1))

    check(stopRec != null, 'docker stop call not recorded')
    const rmRec = runtimeNames(records, 'docker', 'rm')
      .find(r => r.argv.includes(ref1) && r.argv.includes('-f'))

    check(rmRec != null, 'docker rm -f clean-up call not recorded')
    await waitUntil(() => pidAlive(run1.helper_pid) == false,
      'helper exit after cli stop', 2000)
    let responded = false

    try {
      const res = await fetch(summary.url + '/api/info')

      responded = true
      void res
    }
    catch {
    }
    check(responded == false, 'fake container still answering after stop')

    // 2. Programmatic podman start with --keep: stop leaves container, explicit
    // remove cleans it up.
    const state2 = Path.join(root, 'state2')
    const port2 = await freePort()
    const srv2 = await startOpenCodeContainer({
      work, stateDir: state2, runtime: 'podman', image: 'opencode:podman-test',
      port: port2, keep: true, timeoutMs: 5000,
    })

    check(srv2.runtime == 'podman', 'explicit podman not selected')
    check(srv2.port == port2, 'explicit --port not honored')
    check(srv2.base == 'http://127.0.0.1:' + port2, 'podman base url wrong')
    check(Object.prototype.hasOwnProperty.call(srv2, 'password') == false &&
          Object.prototype.hasOwnProperty.call(srv2, 'auth') == false,
          'returned handle exposes password/auth secret')
    const password2 = Fs.readFileSync(srv2.passwordFile, 'utf8').trim()

    records = readRecords(fakeState)
    const run2 = runtimeNames(records, 'podman', 'run')
      .find(r => r.name == srv2.name)

    check(run2 != null, 'fake runtime did not record podman run')
    checkRunArgv(run2, {
      container_name: srv2.name, port: port2, image: 'opencode:podman-test',
      password_env_file: srv2.passwordEnvFile,
    }, work, state2, { password: password2 })
    check(Fs.existsSync(Path.join(state2, 'container', 'home', '.config',
      'opencode', 'opencode.json')) == false,
      'permission-ask config written when not requested')
    const stop2 = await srv2.stop()

    check(stop2.stopped == true && stop2.removed == false,
      '--keep stop should stop without removing')
    records = readRecords(fakeState)
    check(runtimeNames(records, 'podman', 'stop')
      .some(r => r.argv.includes(srv2.container_id)),
      'podman stop call not recorded')
    check(runtimeNames(records, 'podman', 'rm')
      .some(r => r.argv.includes(srv2.container_id)) == false,
      '--keep stop unexpectedly called rm')
    await waitUntil(() => pidAlive(run2.helper_pid) == false,
      'helper exit after keep stop', 2000)
    const rm2 = await srv2.remove()

    check(rm2.removed == true, 'explicit remove failed')
    records = readRecords(fakeState)
    check(runtimeNames(records, 'podman', 'rm')
      .some(r => r.argv.includes(srv2.container_id) && r.argv.includes('-f')),
      'podman rm -f call not recorded')

    // 3. CLI podman start --keep -> --kill --keep -> --stop removes.
    const state3 = Path.join(root, 'state3')
    const port3 = await freePort()
    const cli3 = spawnSync(Process.execPath, [
      launcher, '--work', work, '--state-dir', state3,
      '--runtime', 'podman', '--image', 'opencode', '--port', String(port3),
      '--keep',
    ], { encoding: 'utf8', env: cliEnv, timeout: 15000 })

    check(cli3.status == 0, 'cli podman keep start failed: ' +
      (cli3.stderr || '').slice(0, 500))
    const summary3 = JSON.parse((cli3.stdout || '').trim().split('\n').pop())

    check(summary3.runtime == 'podman' && summary3.port == port3 &&
          summary3.keep == true && summary3.provider_env_file_configured == false,
          'cli podman keep summary mismatch')
    const kill3 = spawnSync(Process.execPath, [
      launcher, '--kill', summary3.container_id, '--runtime', 'podman', '--keep',
    ], { encoding: 'utf8', env: cliEnv, timeout: 15000 })

    check(kill3.status == 0, 'cli kill failed: ' +
      (kill3.stderr || '').slice(0, 500))
    const killJson = JSON.parse((kill3.stdout || '').trim())

    check(killJson.signal == 'SIGKILL' && killJson.stopped == true &&
          killJson.removed == false,
          'cli kill keep result mismatch')
    records = readRecords(fakeState)
    check(runtimeNames(records, 'podman', 'kill')
      .some(r => r.argv.includes(summary3.container_id)),
      'podman kill call not recorded')
    const stop3 = spawnSync(Process.execPath, [
      launcher, '--stop', summary3.container_id, '--runtime', 'podman',
    ], { encoding: 'utf8', env: cliEnv, timeout: 15000 })

    check(stop3.status == 0, 'cli stop cleanup failed: ' +
      (stop3.stderr || '').slice(0, 500))
    check(JSON.parse((stop3.stdout || '').trim()).removed == true,
      'cli stop after kill did not remove')

    // 3b. Container memory/swap/PIDs env overrides for container-launch.mjs:
    // swap defaults to custom memory, explicit swap/pids work, empty values
    // fall back to the documented defaults.
    const limitCases = [
      [ 'default', undefined, undefined, undefined, '8g', '8g', '4096' ],
      [ 'custom-memory', '6g', undefined, undefined, '6g', '6g', '4096' ],
      [ 'custom-swap', '3g', '1g', undefined, '3g', '1g', '4096' ],
      [ 'custom-pids', '5g', undefined, '2048', '5g', '5g', '2048' ],
      [ 'empty-values', '', '', '', '8g', '8g', '4096' ],
    ]

    for (const entry of limitCases) {
      const [ label, memoryEnv, swapEnv, pidsEnv, wantMemory, wantSwap, wantPids ] = entry
      const stateL = Path.join(root, 'state-limits-' + label)
      const portL = await freePort()

      setEnvValue('TRICH_CODE_MEMORY', memoryEnv)
      setEnvValue('TRICH_CODE_SWAP', swapEnv)
      setEnvValue('TRICH_CODE_PIDS', pidsEnv)
      const srvL = await startOpenCodeContainer({
        work, stateDir: stateL, runtime: 'docker', image: 'opencode:limits-test',
        port: portL, timeoutMs: 5000,
      })
      records = readRecords(fakeState)
      const runL = runtimeNames(records, 'docker', 'run')
        .find(r => r.name == srvL.name)

      check(runL != null, 'limit case ' + label + ' did not record docker run')
      const passwordL = Fs.readFileSync(srvL.passwordFile, 'utf8').trim()

      checkRunArgv(runL, {
        container_name: srvL.name, port: portL, image: 'opencode:limits-test',
        password_env_file: srvL.passwordEnvFile,
      }, work, stateL, { password: passwordL, memory: wantMemory,
                         swap: wantSwap, pids: wantPids })
      const stopL = await srvL.stop()

      check(stopL.stopped == true && stopL.removed == true,
        'limit case ' + label + ' stop failed')
      await waitUntil(() => pidAlive(runL.helper_pid) == false,
        'limit helper exit ' + label, 2000)
    }
    setEnvValue('TRICH_CODE_MEMORY', oldContainerMemory)
    setEnvValue('TRICH_CODE_SWAP', oldContainerSwap)
    setEnvValue('TRICH_CODE_PIDS', oldContainerPids)

    // 4. Invalid provider env-file mode/path refused before any runtime spawn.
    const badEnv = Path.join(root, 'bad-provider.env')

    Fs.writeFileSync(badEnv, 'FAKE_PROVIDER_KEY=not-a-secret\n', { mode: 0o644 })
    Fs.chmodSync(badEnv, 0o644)
    const state4 = Path.join(root, 'state4')
    const recCountBefore = readRecords(fakeState).length

    const badModeCli = spawnSync(Process.execPath, [
      launcher, '--work', work, '--state-dir', state4,
      '--runtime', 'docker', '--env-file', badEnv,
    ], { encoding: 'utf8', env: cliEnv, timeout: 10000 })
    const badModeErr = parseErrorLine(badModeCli.stderr)

    check(badModeCli.status == 2 &&
          badModeErr.error.code == 'invalid_env_file',
          'invalid provider env-file mode not refused: ' +
          (badModeCli.stderr || '').slice(0, 400))
    check(Fs.existsSync(state4) == false,
      'state dir created despite invalid env-file mode')
    check(readRecords(fakeState).length == recCountBefore,
      'runtime invoked despite invalid env-file mode')
    let missingErr = null

    try {
      await startOpenCodeContainer({
        work, stateDir: state4, runtime: 'docker',
        envFile: Path.join(root, 'absent.env'),
      })
    }
    catch (err) {
      missingErr = err
    }
    check(missingErr != null && missingErr.code == 'invalid_env_file',
      'missing provider env-file not refused with invalid_env_file')
    check(Fs.existsSync(state4) == false,
      'state dir created despite missing env-file')
    check(readRecords(fakeState).length == recCountBefore,
      'runtime invoked despite missing env-file')

    // 5. Timeout failure cleans up container and keeps 0600 logs.
    const state5 = Path.join(root, 'state5')

    Process.env.FAKE_RUNTIME_NO_SERVER = '1'
    let timeoutErr = null

    try {
      await startOpenCodeContainer({
        work, stateDir: state5, runtime: 'docker', timeoutMs: 450,
      })
    }
    catch (err) {
      timeoutErr = err
    }
    finally {
      if (oldNoServer == null)
        delete Process.env.FAKE_RUNTIME_NO_SERVER
      else
        Process.env.FAKE_RUNTIME_NO_SERVER = oldNoServer
    }
    check(timeoutErr != null && timeoutErr.code == 'auth_wait_failed',
      'auth timeout did not raise structured auth_wait_failed: ' +
      (timeoutErr && timeoutErr.message))
    const password5 = Fs.readFileSync(Path.join(state5, 'password'), 'utf8').trim()

    check(timeoutErr.message.includes(password5) == false,
      'password leaked into timeout error')
    check(fileMode(Path.join(state5, 'opencode.log')) == 0o600,
      'failure log file not 0600')
    records = readRecords(fakeState)
    const run5Idx = records.map((r, i) => ({ r, i }))
      .filter(x => x.r.runtime == 'docker' && x.r.argv[ 0 ] == 'run')
      .pop().i
    const run5 = records[ run5Idx ]

    check(runtimeNames(records.slice(run5Idx + 1), 'docker', 'kill')
      .some(r => r.argv.includes(run5.container_id)),
      'timeout failure did not kill container')
    check(runtimeNames(records.slice(run5Idx + 1), 'docker', 'rm')
      .some(r => r.argv.includes(run5.container_id) && r.argv.includes('-f')),
      'timeout failure did not remove container')

    // 6. Missing runtime refusal with stripped PATH; no state dir created.
    const state6 = Path.join(root, 'state6')
    const noRuntime = spawnSync(Process.execPath, [
      launcher, '--work', work, '--state-dir', state6, '--runtime', 'auto',
    ], {
      encoding: 'utf8',
      env: { ...cliEnv, PATH: emptyBin },
      timeout: 10000,
    })
    const noRuntimeErr = parseErrorLine(noRuntime.stderr)

    check(noRuntime.status == 2 &&
          noRuntimeErr.error.code == 'runtime_unavailable',
          'missing runtime not refused with runtime_unavailable')
    check(/docker/.test(noRuntimeErr.error.message) &&
          /podman/.test(noRuntimeErr.error.message),
          'missing runtime error does not name docker/podman')
    check(Fs.existsSync(state6) == false,
      'state dir created despite missing runtime')

    // 7. Unsafe container ref refused/sanitized before spawning runtime.
    const recCountRef = readRecords(fakeState).length
    const badRef = spawnSync(Process.execPath, [
      launcher, '--stop', '../evil;touch /tmp/trich-m5-bad-ref',
    ], { encoding: 'utf8', env: cliEnv, timeout: 10000 })
    const badRefErr = parseErrorLine(badRef.stderr)

    check(badRef.status == 2 && badRefErr.error.code == 'invalid_ref',
      'unsafe --stop ref not refused')
    check(readRecords(fakeState).length == recCountRef,
      'unsafe --stop ref invoked runtime')

    // 8. No leaked helper processes or pid files; no launcher temp dirs.
    const helperFile = Path.join(fakeState, 'helpers.jsonl')

    check(Fs.existsSync(helperFile), 'no fake helper records to audit')
    const helperPids = Fs.readFileSync(helperFile, 'utf8')
      .split('\n').filter(Boolean).map(l => JSON.parse(l).pid)

    check(helperPids.length >= 3, 'expected multiple helper starts recorded')
    for (const pid of helperPids)
      await waitUntil(() => pidAlive(pid) == false,
        'helper pid ' + pid + ' exit', 2000)
    check(Fs.readdirSync(Path.join(fakeState, 'pids')).length == 0,
      'fake runtime pid files leaked')
    const tmpAfter = Fs.readdirSync(tmpBase)
      .filter(n => n.startsWith('m5-container-')).sort()

    check(JSON.stringify(tmpAfter) == JSON.stringify(tmpBefore),
      'launcher leaked a default temp dir under ' + tmpBase)
  }
  finally {
    Process.env.PATH = oldPath
    if (oldFakeState == null)
      delete Process.env.FAKE_RUNTIME_STATE
    else
      Process.env.FAKE_RUNTIME_STATE = oldFakeState
    if (oldNoServer == null)
      delete Process.env.FAKE_RUNTIME_NO_SERVER
    else
      Process.env.FAKE_RUNTIME_NO_SERVER = oldNoServer
    setEnvValue('TRICH_CODE_MEMORY', oldContainerMemory)
    setEnvValue('TRICH_CODE_SWAP', oldContainerSwap)
    setEnvValue('TRICH_CODE_PIDS', oldContainerPids)
    const helperFile = Path.join(fakeState, 'helpers.jsonl')

    if (Fs.existsSync(helperFile)) {
      for (const line of Fs.readFileSync(helperFile, 'utf8').split('\n')) {
        if (line.trim() == '')
          continue
        const pid = JSON.parse(line).pid

        if (pid)
          try { process.kill(pid, 'SIGKILL') } catch {}
      }
    }
    try { Fs.rmSync(root, { recursive: true, force: true }) } catch {}
  }
  check(Fs.existsSync(root) == false, 'temp check root not cleaned')
  console.log('m5-container-launch-check: PASS (docker+podman fake runtime, ' +
    'auth/summary/stop/keep/cleanup/refusals, secrets not in argv/' +
    'summary/log; ' + (Date.now() - started) + 'ms)')
}

const started = Date.now()

main().catch(err => {
  console.error('m5-container-launch-check: FAIL ' +
    String(err && (err.stack || err.message) || err))
  Process.exit(1)
})
