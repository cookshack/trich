#!/usr/bin/env node
// Bounded host-window Docker service contract check (todo 135).
// Uses deterministic fake docker/podman runtimes only (no real Docker):
// exact argv/no shell, filtered env, sanitization/redaction, row/output caps,
// timeout/cancel/process-group cleanup, runtime fallback/unavailable errors,
// role/host-window capability denials, deferred stop policy, no mutation and
// no secret/env/raw stderr leakage.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const dir = Path.dirname(Url.fileURLToPath(import.meta.url))
const bin = Process.argv[2] || Path.join(dir, '.build', 'trich-service')
const fixturesDir = Path.join(dir, 'fixtures', 'docker')
let fails = 0
function check(cond, msg) {
  if (!cond) {
    fails++
    console.error('docker-check: FAIL ' + msg)
  }
}
function fail(msg) {
  console.error('docker-check: FAIL ' + msg)
  Process.exit(1)
}
function wait(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}
function shQuote(s) {
  return "'" + String(s).replace(/'/g, "'\\''") + "'"
}
const tmpRoot = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : '/tmp'
const tmp = Fs.mkdtempSync(Path.join(tmpRoot, 'trich-docker-check-'))
const work = Path.join(tmp, 'work')
const runtime = Path.join(tmp, 'runtime')
const restorePath = Path.join(tmp, 'restore.json')
Fs.mkdirSync(work, { recursive: true })
Fs.mkdirSync(runtime, { recursive: true })
Fs.chmodSync(runtime, 0o700)
const children = []
Process.on('exit', () => {
  for (const c of children) {
    try { c.kill('SIGKILL') } catch {}
  }
  try { Fs.rmSync(tmp, { recursive: true, force: true }) } catch {}
})

const secretEnv = 'docker-check-secret-token-xyz'
const apiKey = 'docker-check-api-key-xyz'
const stderrSecret = 'DOCKER_STDERR_SECRET_XYZ'

const hugeFixture = Path.join(tmp, 'huge.tsv')
const rowsFixture = Path.join(tmp, 'rows.tsv')
{
  let lines = ''
  for (let i = 0; i < 20000; i++)
    lines += 'id' + String(i).padStart(5, '0') + '\tname' + String(i).padStart(5, '0') + '\timg:latest\n'
  Fs.writeFileSync(hugeFixture, lines)
  lines = ''
  for (let i = 0; i < 300; i++)
    lines += 'a' + String(i).padStart(3, '0') + '\tn' + String(i).padStart(3, '0') + '\timg\n'
  Fs.writeFileSync(rowsFixture, lines)
}

function makeFakeRuntime(binDir, name, paths) {
  Fs.mkdirSync(binDir, { recursive: true })
  const script = `#!/bin/sh
{
  printf 'CALL\\n'
  for a in "$@"; do printf 'ARGV:%s\\n' "$a"; done
} >> ${shQuote(paths.argvLog)}
printf '%s\\n' --- >> ${shQuote(paths.envLog)}
/usr/bin/env >> ${shQuote(paths.envLog)}
mode=$(/usr/bin/cat ${shQuote(paths.modeFile)} 2>/dev/null || /usr/bin/printf normal)
case "$mode" in
  huge)
    /usr/bin/cat ${shQuote(hugeFixture)}
    exit 0
    ;;
  rows)
    /usr/bin/cat ${shQuote(rowsFixture)}
    exit 0
    ;;
  fail)
    /usr/bin/printf '%s\\n' 'general failure ${stderrSecret}' >&2
    exit 2
    ;;
  daemon)
    /usr/bin/printf '%s\\n' 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?' >&2
    exit 1
    ;;
  stderr-ok)
    /usr/bin/printf '%s\\n' 'ok stderr ${stderrSecret}' >&2
    ;;
esac
for a in "$@"; do
  case "$a" in
    id=missing) exit 0 ;;
    id=slow)
      /bin/sleep 30 &
      /usr/bin/printf '%s\\n' "$!" > ${shQuote(paths.pidFile)}
      wait
      exit 0
      ;;
    id=fail) /usr/bin/printf '%s\\n' 'Error response from daemon: No such container: fail' >&2; exit 1 ;;
    id=sensitive) /usr/bin/cat ${shQuote(Path.join(fixturesDir, 'sensitive-details.tsv'))}; exit 0 ;;
  esac
done
case "$*" in
  *'{{.ID}}	{{.Names}}	{{.Image}}'*) /usr/bin/cat ${shQuote(Path.join(fixturesDir, 'list.tsv'))} ;;
  *) /usr/bin/cat ${shQuote(Path.join(fixturesDir, 'details.tsv'))} ;;
esac
`
  const p = Path.join(binDir, name)
  Fs.writeFileSync(p, script, { mode: 0o755 })
  Fs.chmodSync(p, 0o755)
  return p
}

function readArgvCalls(logPath) {
  if (!Fs.existsSync(logPath)) return []
  const calls = []
  let cur = null
  for (const line of Fs.readFileSync(logPath, 'utf8').split('\n')) {
    if (line === 'CALL') {
      if (cur) calls.push(cur)
      cur = []
    } else if (cur && line.startsWith('ARGV:')) {
      cur.push(line.slice(5))
    }
  }
  if (cur) calls.push(cur)
  return calls
}

function readEnvLog(logPath) {
  if (!Fs.existsSync(logPath)) return ''
  return Fs.readFileSync(logPath, 'utf8')
}

class Client {
  constructor(sock, role, token) {
    this.role = role
    this.token = token
    this.buf = ''
    this.next = 0
    this.pending = new Map()
    this.events = []
    this.socket = Net.createConnection(sock)
    this.ready = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => this.onData(chunk))
  }
  onData(chunk) {
    this.buf += chunk
    for (;;) {
      const nl = this.buf.indexOf('\n')
      if (nl < 0) break
      const line = this.buf.slice(0, nl)
      this.buf = this.buf.slice(nl + 1)
      if (!line.trim()) continue
      const msg = JSON.parse(line)
      if (msg.type === 'event') {
        this.events.push(msg)
        continue
      }
      const key = JSON.stringify(msg.id)
      const p = this.pending.get(key)
      if (p) {
        this.pending.delete(key)
        clearTimeout(p.timer)
        p.resolve(msg)
      }
    }
  }
  async hello(extra = {}) {
    await this.ready
    return this.requestWithId('hello', {
      op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: this.role, token: this.token, ...extra,
    })
  }
  waitId(id, ms = 10000) {
    return new Promise((resolve, reject) => {
      const key = JSON.stringify(id)
      const timer = setTimeout(() => {
        this.pending.delete(key)
        reject(new Error('timeout waiting response id=' + id + ' role=' + this.role + ' next=' + this.next + ' events=' + this.events.length))
      }, ms)
      this.pending.set(key, { resolve, timer })
    })
  }
  requestWithId(id, fields) {
    const p = this.waitId(id)
    this.socket.write(JSON.stringify({
      v: 1, id, source: 'agent', actor: 'docker-check', ...fields,
    }) + '\n')
    return p
  }
  request(fields) {
    const id = 'c' + (++this.next)
    return this.requestWithId(id, fields)
  }
  close() { this.socket.destroy() }
}

function spawnService(label, envOverrides, extraArgs = []) {
  const rt = Path.join(tmp, 'rt-' + label)
  Fs.mkdirSync(rt, { recursive: true })
  Fs.chmodSync(rt, 0o700)
  const restore = Path.join(tmp, 'restore-' + label + '.json')
  const child = spawn(bin, [
    '--service', 'socket', '--runtime-dir', rt,
    '--work', work, '--context-id', 'ctx-docker-' + label, '--role', 'command',
    '--subscribe-queue', '8', '--response-queue', '64',
    '--dir-watch-interval', '0', '--file-watch-interval', '0',
    '--restore-file', restore, ...extraArgs,
  ], {
    stdio: [ 'ignore', 'pipe', 'pipe' ],
    env: { ...Process.env, ...envOverrides },
  })
  children.push(child)
  const state = { child, rt, restore, out: '', err: '' }
  child.stdout.on('data', d => { state.out += d })
  child.stderr.on('data', d => { state.err += d })
  state.waitReady = async () => {
    const sock = Path.join(rt, 'context.sock')
    const tokenPath = Path.join(rt, 'token')
    const hostTokenPath = Path.join(rt, 'host-token')
    for (let i = 0; i < 150; i++) {
      if (Fs.existsSync(sock) && Fs.existsSync(tokenPath) && Fs.existsSync(hostTokenPath))
        return {
          sock, token: Fs.readFileSync(tokenPath, 'utf8').trim(),
          hostToken: Fs.readFileSync(hostTokenPath, 'utf8').trim(),
        }
      if (child.exitCode != null)
        fail(label + ' service exited early: ' + state.err)
      await wait(20)
    }
    fail(label + ' service socket did not appear')
  }
  return state
}

async function waitPidGone(pid, label) {
  for (let i = 0; i < 100; i++) {
    try {
      Process.kill(pid, 0)
    } catch {
      return
    }
    await wait(20)
  }
  fail(label + ' child pid ' + pid + ' still alive')
}

try {
  const fakeBin = Path.join(tmp, 'bin-main')
  const paths = {
    argvLog: Path.join(tmp, 'argv-main.log'),
    envLog: Path.join(tmp, 'env-main.log'),
    modeFile: Path.join(tmp, 'mode-main'),
    pidFile: Path.join(tmp, 'pid-main'),
  }
  Fs.writeFileSync(paths.modeFile, 'normal\n')
  makeFakeRuntime(fakeBin, 'docker', paths)
  const mainEnv = {
    PATH: fakeBin + ':' + Process.env.PATH,
    DOCKER_HOST: 'unix:///tmp/fake-docker-check.sock',
    TRICH_SECRET_TOKEN: secretEnv,
    API_KEY: apiKey,
  }
  const main = spawnService('main', mainEnv, [ '--opencode-runtime-kind', 'docker' ])
  Process.on('exit', () => {
    if (fails > 0) console.error('docker-check: main stderr=' + main.err.slice(0, 2000))
  })
  const { sock, token, hostToken } = await main.waitReady()
  const sockBad = new Client(sock, 'edit', token)

  // Capability negotiation: host-window edit/command only; read-only/agent
  // connections are denied without mutation.
  const noCap = new Client(sock, 'edit', token)
  const readOnly = new Client(sock, 'read-only', token)
  const noToken = new Client(sock, 'edit', token)
  const edit = new Client(sock, 'command', token)
  const hNoCap = await noCap.hello({ capabilities: [] })
  check(hNoCap.ok === true && hNoCap.docker_access && hNoCap.docker_access.granted === false,
        'no-cap hello docker_access should be denied')
  const hro = await readOnly.hello({ capabilities: [ 'docker' ] })
  check(hro.ok === true && hro.docker_access && hro.docker_access.granted === false,
        'read-only hello docker_access should be denied')
  const hnoTok = await noToken.hello({ capabilities: [ 'docker' ] })
  check(hnoTok.ok === true && hnoTok.docker_access && hnoTok.docker_access.granted === false,
        'socket without host token must not grant docker')
  const h = await edit.hello({ capabilities: [ 'docker' ], host_token: hostToken })
  check(h.ok === true && h.docker_access && h.docker_access.granted === true,
        'host-window command hello did not grant docker: ' + JSON.stringify(h).slice(0, 300))
  check(h.capabilities.includes('docker'), 'hello capabilities missing docker')
  check(Array.isArray(h.negotiated_capabilities) && h.negotiated_capabilities.includes('docker'),
        'negotiated_capabilities missing docker')
  check(h.docker_access.stop && h.docker_access.stop.granted === false &&
        h.docker_access.stop.policy === 'deferred' &&
        h.docker_access.stop.reason === 'owner_approval_required',
        'docker_access.stop deferred policy mismatch: ' + JSON.stringify(h.docker_access))

  {
    const r = await noCap.request({ op: 'docker', action: 'list' })
    check(r.ok === false && r.code === 'capability_denied' && r.capability === 'docker' &&
          r.reason === 'host_window_required' && r.no_mutation === true && r.seq === 0,
          'socket non-host docker capability denial mismatch: ' + JSON.stringify(r))
    const rn = await noToken.request({ op: 'docker', action: 'list' })
    check(rn.ok === false && rn.code === 'capability_denied' &&
          rn.reason === 'host_window_required' && rn.no_mutation === true,
          'socket non-host denial mismatch: ' + JSON.stringify(rn))
    const rr = await readOnly.request({ op: 'docker', action: 'list' })
    check(rr.ok === false && rr.code === 'capability_denied' && rr.role === 'read-only' &&
          rr.seq === 0, 'read-only docker denial mismatch: ' + JSON.stringify(rr))
    check(readArgvCalls(paths.argvLog).length === 0,
          'denied docker requests invoked the runtime')
  }

  // List: exact Bred argv, filtered env, bounded/sanitized rows, no mutation.
  {
    const r = await edit.request({ op: 'docker' })
    check(r.ok === true && r.action === 'list' && r.runtime_kind === 'docker' &&
          r.status === 'ok' && r.count === 3 && r.no_mutation === true &&
          r.read_only === true && r.seq === 0 && r.truncated === false,
          'list response mismatch: ' + JSON.stringify(r).slice(0, 500))
    check(Array.isArray(r.containers) && r.containers.length === 3,
          'list containers length mismatch')
    check(r.containers[0].id === 'c1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6' &&
          r.containers[0].name === 'web-frontend' &&
          r.containers[0].image === 'ghcr.io/acme/web:latest' &&
          r.containers[0].image_short === 'ghcr.io/acme/web:latest',
          'list first row mismatch: ' + JSON.stringify(r.containers[0]))
    check(r.containers[1].image_short === '0123456789ab',
          'sha256 image_short mismatch: ' + JSON.stringify(r.containers[1]))
    check(r.containers[2].name === 'cache-redis', 'list order mismatch')
    const calls = readArgvCalls(paths.argvLog)
    check(calls.length === 1 && JSON.stringify(calls[0]) ===
          JSON.stringify([ 'ps', '--no-trunc', '--format', '{{.ID}}\t{{.Names}}\t{{.Image}}' ]),
          'list argv mismatch: ' + JSON.stringify(calls))
    const envText = readEnvLog(paths.envLog)
    check(!envText.includes(secretEnv) && !envText.includes(apiKey) &&
          !envText.includes('TRICH_SECRET_TOKEN') && !envText.includes('API_KEY'),
          'runtime child env leaked secret variables')
    check(envText.includes('DOCKER_HOST=unix:///tmp/fake-docker-check.sock') &&
          envText.includes('PATH=' + fakeBin),
          'runtime child env missing allowlisted PATH/DOCKER_HOST')
  }

  // Details: exact Bred argv + redaction/truncation + not_found.
  {
    Fs.writeFileSync(paths.modeFile, 'stderr-ok\n')
    const r = await edit.request({ op: 'docker', action: 'details', container: 'sensitive' })
    check(r.ok === true && r.action === 'details' && r.count === 1 && r.container &&
          r.no_mutation === true && r.read_only === true && r.seq === 0,
          'details response mismatch: ' + JSON.stringify(r).slice(0, 500))
    const c = r.container
    check(c.id === 'badc0ffee1234d5e6f7a8b9c0d1e2f3a' && c.name === 'api-secret' &&
          c.status === 'Up 5 minutes' && c.ports === '127.0.0.1:8443->8443/tcp' &&
          c.created === '2026-12-25 10:00:00 +0000 UTC',
          'details fields mismatch: ' + JSON.stringify(c))
    check(c.command.includes('[url]') && c.command.includes('[redacted]') &&
          !c.command.includes('SUPER_SECRET_TOKEN') && !c.command.includes('HUNTER2'),
          'details command redaction mismatch: ' + c.command)
    const text = JSON.stringify(r)
    check(!text.includes('SUPER_SECRET_TOKEN') && !text.includes('HUNTER2') &&
          !text.includes('user:pass') && !text.includes(stderrSecret),
          'details response leaked secret or raw stderr')
    const calls = readArgvCalls(paths.argvLog)
    check(calls.length === 2 && JSON.stringify(calls[1]) === JSON.stringify([
      'ps', '--no-trunc', '--filter', 'id=sensitive', '--format',
      '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}\t{{.CreatedAt}}\t{{.Command}}',
    ]), 'details argv mismatch: ' + JSON.stringify(calls))

    const nf = await edit.request({ op: 'docker', action: 'details', container: 'missing' })
    check(nf.ok === false && nf.code === 'not_found' && nf.reason === 'not_found' &&
          nf.no_mutation === true && nf.seq === 0,
          'details not_found mismatch: ' + JSON.stringify(nf))
    const failNF = await edit.request({ op: 'docker', action: 'details', container: 'fail' })
    check(failNF.ok === false && failNF.code === 'not_found',
          'details no-such-container stderr mismatch: ' + JSON.stringify(failNF))

    // Alias field and strict invalid-container/injection denials (no runtime).
    const callsBeforeBad = readArgvCalls(paths.argvLog).length
    for (const bad of [ '--all', '-f', 'abc;id', 'a b', 'a/b', '$(id)', 'x'.repeat(65), '' ]) {
      for (const action of [ 'details', 'stop' ]) {
        const rb = await edit.request({ op: 'docker', action, container: bad })
        check(rb.ok === false && rb.code === 'invalid_container' &&
              rb.no_mutation === true && rb.seq === 0,
              'invalid container ' + action + ' ' + JSON.stringify(bad) + ' mismatch: ' +
              JSON.stringify(rb))
      }
    }
    check(readArgvCalls(paths.argvLog).length === callsBeforeBad,
          'invalid container refs invoked the runtime')
  }

  // Stop is structured deferred (owner approval gate), no runtime/mutation.
  {
    const r = await edit.request({ op: 'docker', action: 'stop', container: 'd4e5f6a7b8c9' })
    check(r.ok === false && r.code === 'capability_denied' &&
          r.capability === 'docker-stop' && r.policy === 'deferred' &&
          r.reason === 'owner_approval_required' && r.stop_enabled === false &&
          r.read_only === true && r.no_mutation === true && r.seq === 0,
          'deferred stop mismatch: ' + JSON.stringify(r))
    check(!readArgvCalls(paths.argvLog).some(a => a[0] === 'stop'),
          'deferred stop invoked docker stop')
  }

  // Output/row caps and truncated flags.
  {
    Fs.writeFileSync(paths.modeFile, 'huge\n')
    const r = await edit.request({ op: 'docker', action: 'list' })
    check(r.ok === true && r.truncated === true && r.output_truncated === true &&
          r.output_bytes <= r.output_limit && r.output_limit === 262144 &&
          r.containers.length <= 256 && r.seq === 0,
          'huge output cap mismatch: ' + JSON.stringify({ ...r, containers: r.containers.length }))
    Fs.writeFileSync(paths.modeFile, 'rows\n')
    const rr = await edit.request({ op: 'docker', action: 'list' })
    check(rr.ok === true && rr.rows_truncated === true && rr.count === 256 &&
          rr.truncated === true, 'row cap mismatch: ' + JSON.stringify({ ...rr, containers: rr.containers.length }))
    Fs.writeFileSync(paths.modeFile, 'fail\n')
    const rf = await edit.request({ op: 'docker', action: 'list' })
    check(rf.ok === false && rf.code === 'docker_unavailable' &&
          rf.reason === 'runtime_command_failed' && rf.no_mutation === true,
          'runtime failure mismatch: ' + JSON.stringify(rf))
    check(!JSON.stringify(rf).includes(stderrSecret),
          'runtime failure response leaked raw stderr')
    Fs.writeFileSync(paths.modeFile, 'daemon\n')
    const rd = await edit.request({ op: 'docker', action: 'list' })
    check(rd.ok === false && rd.code === 'docker_unavailable' &&
          rd.reason === 'daemon_unavailable' &&
          !JSON.stringify(rd).includes('docker.sock') &&
          !JSON.stringify(rd).includes('/var/run'),
          'daemon unavailable mismatch: ' + JSON.stringify(rd))
    Fs.writeFileSync(paths.modeFile, 'normal\n')
  }

  // Timeout + explicit cancel kill the runtime process group.
  {
    Fs.writeFileSync(paths.modeFile, 'normal\n')
    try { Fs.rmSync(paths.pidFile, { force: true }) } catch {}
    const t0 = Date.now()
    const r = await edit.request({
      op: 'docker', action: 'details', container: 'slow', timeout_ms: 150,
    })
    const ms = Date.now() - t0
    check(r.ok === true && r.status === 'timed_out' && r.timed_out === true &&
          r.cancelled === false && r.no_mutation === true && r.seq === 0,
          'timeout response mismatch: ' + JSON.stringify(r))
    check(ms < 3000, 'timeout took too long: ' + ms + 'ms')
    check(Fs.existsSync(paths.pidFile), 'timeout child pid file missing')
    const pid = Number(Fs.readFileSync(paths.pidFile, 'utf8').trim())
    await waitPidGone(pid, 'timeout')

    try { Fs.rmSync(paths.pidFile, { force: true }) } catch {}
    const orig = edit.requestWithId('slow-cancel', {
      op: 'docker', action: 'details', container: 'slow', timeout_ms: 30000,
    })
    for (let i = 0; i < 100 && !Fs.existsSync(paths.pidFile); i++)
      await wait(20)
    check(Fs.existsSync(paths.pidFile), 'cancel child pid file missing')
    const pid2 = Number(Fs.readFileSync(paths.pidFile, 'utf8').trim())
    const cr = await edit.request({ op: 'docker', action: 'cancel', request_id: 'slow-cancel' })
    check(cr.ok === true && cr.action === 'cancel' && cr.cancelled === true &&
          cr.cancelled_count === 1 && Array.isArray(cr.docker_ids) &&
          cr.docker_ids.length === 1 && cr.no_mutation === true,
          'cancel response mismatch: ' + JSON.stringify(cr))
    const or = await orig
    check(or.ok === true && or.status === 'cancelled' && or.cancelled === true &&
          or.timed_out === false && or.container === null && or.seq === 0,
          'cancelled original response mismatch: ' + JSON.stringify(or))
    await waitPidGone(pid2, 'cancel')
    const stale = await edit.request({ op: 'docker', action: 'cancel', docker_id: 'docker-999' })
    check(stale.ok === false && stale.code === 'not_found',
          'stale cancel mismatch: ' + JSON.stringify(stale))
  }

  // Runtime unavailable / auto podman fallback / explicit no-fallback.
  {
    const emptyBin = Path.join(tmp, 'bin-empty')
    Fs.mkdirSync(emptyBin, { recursive: true })
    const apart = spawnService('unavail', { PATH: emptyBin + ':/usr/bin:/bin' }, [ '--opencode-runtime-kind', 'auto' ])
    const a = await apart.waitReady()
    const ac = new Client(a.sock, 'edit', a.token)
    await ac.hello({ capabilities: [ 'docker' ], host_token: a.hostToken })
    const ar = await ac.request({ op: 'docker', action: 'list' })
    check(ar.ok === false && ar.code === 'runtime_unavailable' &&
          ar.reason === 'runtime_not_found' && ar.runtime_kind === 'auto' &&
          ar.no_mutation === true && ar.seq === 0,
          'runtime unavailable mismatch: ' + JSON.stringify(ar))
    ac.close()

    const podBin = Path.join(tmp, 'bin-podman')
    const ppaths = {
      argvLog: Path.join(tmp, 'argv-pod.log'),
      envLog: Path.join(tmp, 'env-pod.log'),
      modeFile: Path.join(tmp, 'mode-pod'),
      pidFile: Path.join(tmp, 'pid-pod'),
    }
    Fs.writeFileSync(ppaths.modeFile, 'normal\n')
    makeFakeRuntime(podBin, 'podman', ppaths)
    const pod = spawnService('podman', { PATH: podBin + ':/usr/bin:/bin' }, [ '--opencode-runtime-kind', 'auto' ])
    const p = await pod.waitReady()
    const pc = new Client(p.sock, 'edit', p.token)
    await pc.hello({ capabilities: [ 'docker' ], host_token: p.hostToken })
    const pr = await pc.request({ op: 'docker', action: 'list' })
    check(pr.ok === true && pr.runtime_kind === 'podman' && pr.count === 3,
          'auto podman fallback mismatch: ' + JSON.stringify(pr).slice(0, 300))
    check(readArgvCalls(ppaths.argvLog).length === 1,
          'podman fallback argv not invoked once')
    pc.close()

    const explicit = spawnService('docker-missing', { PATH: podBin + ':/usr/bin:/bin' }, [ '--opencode-runtime-kind', 'docker' ])
    const e = await explicit.waitReady()
    const ec = new Client(e.sock, 'edit', e.token)
    await ec.hello({ capabilities: [ 'docker' ], host_token: e.hostToken })
    const er = await ec.request({ op: 'docker', action: 'list' })
    check(er.ok === false && er.code === 'runtime_unavailable' &&
          er.runtime_kind === 'docker', 'explicit docker should not fall back: ' + JSON.stringify(er))
    check(readArgvCalls(ppaths.argvLog).length === 1,
          'explicit docker fallback invoked podman')
    ec.close()
  }

  // No restore file, no service-log token/secret/stderr leak.
  {
    check(!Fs.existsSync(restorePath) && !Fs.existsSync(main.restore),
          'docker op created/touched a restore file')
    const log = main.out + main.err
    for (const secret of [ secretEnv, apiKey, stderrSecret, token, hostToken ]) {
      check(!log.includes(secret), 'service log leaked secret ' + secret)
    }
    const samples = Path.join(fixturesDir, 'contract-samples.jsonl')
    if (Fs.existsSync(samples)) {
      for (const line of Fs.readFileSync(samples, 'utf8').split('\n')) {
        if (!line.trim()) continue
        const obj = JSON.parse(line)
        check(obj && typeof obj === 'object', 'contract sample invalid JSON object')
      }
    }
  }

  sockBad.close()
  noCap.close()
  readOnly.close()
  noToken.close()
  edit.close()
  if (fails > 0) {
    console.error('docker-check: FAIL ' + fails + ' checks')
    Process.exit(1)
  }
  console.log('docker-check: PASS list/details/cancel/stop-policy/caps/roles/fallback/env/redaction')
  Process.exit(0)
} catch (e) {
  fail(e && e.stack ? e.stack : String(e))
}
