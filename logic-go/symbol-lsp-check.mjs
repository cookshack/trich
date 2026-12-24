#!/usr/bin/env node

// Todo 069 opt-in LSP provider check: configured host-authorized mock LSP
// fixture (stdio JSON-RPC) definition/references/workspace-symbol/didOpen/
// didChange, resolver order LSP > index > tags/fallback with provenance,
// default-deny agent/container roles + host-token socket authorize, path
// attempt policy, env/stderr/secret non-leak, crash/timeout/cancel/restart/
// idle-stop/process-group cleanup, real server smoke documentation pointer,
// and startup/query/fallback performance metrics.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const nodeBin = Process.execPath
const mockPath = Path.join(logicDir, 'fixtures', 'mock-lsp', 'server.mjs')

function fail(message) {
  throw new Error(message)
}
function check(cond, message) {
  if (!cond)
    fail(message)
}
function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}
function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}
function median(values) {
  const arr = values.slice().sort((a, b) => a - b)
  const mid = Math.floor(arr.length / 2)

  return arr.length % 2 ? arr[mid] : (arr[mid - 1] + arr[mid]) / 2
}

class ServiceClient {
  constructor(args, env) {
    this.waiters = new Map()
    this.buffer = Buffer.alloc(0)
    this.nextId = 0
    this.stderr = ''
    this.stdoutText = ''
    this.closed = false
    this.exitInfo = null
    this.proc = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ], env: { ...Process.env, ...(env || {}) } })
    this.proc.stdout.on('data', chunk => {
      const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)
      const text = buf.toString('utf8')

      this.stdoutText += text
      this.buffer = Buffer.concat([ this.buffer, buf ])
      for (;;) {
        const nl = this.buffer.indexOf(10)

        if (nl < 0)
          break
        const line = this.buffer.subarray(0, nl).toString('utf8')

        this.buffer = this.buffer.subarray(nl + 1)
        let value

        try {
          value = JSON.parse(line)
        }
        catch {
          fail('service emitted non-JSON line: ' + line.slice(0, 200))
        }
        if (value && value.type === 'response' && this.waiters.has(value.id)) {
          const resolve = this.waiters.get(value.id)

          this.waiters.delete(value.id)
          resolve(value)
        }
      }
    })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', c => { this.stderr += c })
    this.proc.stdin.on('error', () => {})
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.closed = true
        this.exitInfo = { code, signal }
        for (const [ id, resolve ] of this.waiters) {
          this.waiters.delete(id)
          resolve({ v: 1, type: 'response', id, ok: false, code: 'closed', error: 'service closed' })
        }
        resolve(this.exitInfo)
      })
    })
  }

  request(obj, timeoutMs = 10000) {
    const id = obj.id === undefined ? 'r' + (++this.nextId) : obj.id

    obj.id = id
    if (this.closed)
      fail('request on closed service: ' + obj.op)
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.waiters.delete(id)
        reject(new Error('timeout waiting for response id=' + id + ' op=' + obj.op))
      }, timeoutMs)

      this.waiters.set(id, res => {
        clearTimeout(timer)
        resolve(res)
      })
      this.proc.stdin.write(JSON.stringify(obj) + '\n')
    })
  }

  send(obj) {
    const id = obj.id === undefined ? 'r' + (++this.nextId) : obj.id

    obj.id = id
    this.proc.stdin.write(JSON.stringify(obj) + '\n')
    return id
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer
    const info = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('timeout waiting for service exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return info
  }

  kill() {
    if (!this.exitInfo)
      this.proc.kill('SIGKILL')
  }
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.fatal = null
    this.closePromise = null
    this.socket = Net.createConnection({ path: socketPath })
    this.connectPromise = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (!raw.trim())
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        this.lines.push({ raw, value })
        this.wake()
      }
    })
    this.socket.on('error', err => {
      if (this.fatal == null)
        this.fatal = err
      this.wake()
    })
    this.closePromise = new Promise(resolve => {
      this.socket.on('close', () => {
        this.closed = true
        this.wake()
        resolve()
      })
    })
  }

  async connect() {
    await this.connectPromise
    return this
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[i]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(item)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 8000, opts = {}) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        rejectFatal: opts.rejectFatal === true,
        resolve: item => { clearTimeout(timer); resolve(item) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('socket timeout waiting for ' + description +
                         '; closed=' + this.closed))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.socket.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 8000) {
    this.send(obj)
    const item = await this.waitFor(
      line => line.value && line.value.type === 'response' && line.value.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })

    return item.value
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

function tempRoot() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-symbol-lsp-check-'))
}

function writeFile(path, text) {
  Fs.mkdirSync(Path.dirname(path), { recursive: true })
  Fs.writeFileSync(path, text, 'utf8')
}

function readPid(path) {
  try {
    const pid = Number(Fs.readFileSync(path, 'utf8').trim())

    return Number.isFinite(pid) && pid > 0 ? pid : 0
  }
  catch {
    return 0
  }
}

function pidAlive(pid) {
  if (!pid || pid <= 0)
    return false
  try {
    const stat = Fs.readFileSync(`/proc/${pid}/stat`, 'utf8')
    const close = stat.lastIndexOf(')')
    const state = close >= 0 ? stat.slice(close + 2).split(' ')[0] : ''

    if (state === 'Z' || state === 'X')
      return false
  }
  catch {
    return false
  }
  try {
    Process.kill(pid, 0)
    return true
  }
  catch {
    return false
  }
}

async function waitPidGone(path, timeoutMs = 2500) {
  const deadline = Date.now() + timeoutMs
  let pid = readPid(path)

  while (Date.now() < deadline) {
    pid = readPid(path)
    if (!pid || !pidAlive(pid))
      return true
    await sleep(25)
  }
  return !pid || !pidAlive(pid)
}

function helloReq(token, role = 'command', extra = {}) {
  return {
    v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role, token, ...extra,
  }
}

function lspServer(id, mode, argsExtra, timeouts = {}) {
  return {
    id,
    languages: [ 'c', 'go', 'js', 'typescript', 'python' ],
    command: nodeBin,
    args: [ mockPath, '--mode', mode, ...(argsExtra || []) ],
    roots: [ 'root-0' ],
    init_timeout_ms: timeouts.init === undefined ? 3000 : timeouts.init,
    request_timeout_ms: timeouts.request === undefined ? 3000 : timeouts.request,
    idle_stop_ms: timeouts.idle === undefined ? 60000 : timeouts.idle,
    ...(timeouts.maxRss ? { max_rss_bytes: timeouts.maxRss } : {}),
    ...(timeouts.env ? { env: timeouts.env } : {}),
  }
}

function lspProfile(servers, extra = {}) {
  return {
    schema: 'trich-init/v1', profile: 'LSP', options: {
      'symbols.lsp': { enabled: true, servers },
      ...extra,
    }, commands: [], bindings: [], places: [], roots: [], warnings: [],
  }
}

function writeProfile(root, name, obj) {
  const p = Path.join(root, name)

  writeFile(p, JSON.stringify(obj))
  return p
}

function setupWork(root, name) {
  const work = Path.join(root, name)

  writeFile(Path.join(work, 'src', 'lsp_target.c'), 'int lsp_target(int x) {\n  return x;\n}\n')
  writeFile(Path.join(work, 'src', 'main.c'), 'int lsp_target(int);\nint main(void) {\n  return lsp_target(1);\n}\n')
  return work
}

function startService(root, work, profilePath, role, contextID, env) {
  const runtime = Path.join(root, 'runtime-' + contextID)
  const tokenPath = Path.join(runtime, 'token')
  const token = 'tok-lsp-' + contextID + '-' + Process.pid + '-' + Date.now()
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', role,
    '--context-id', contextID, '--dir-watch-interval', '0', '--file-watch-interval', '0',
    '--token-file', tokenPath,
  ]

  if (profilePath)
    args.push('--profile-config', profilePath)
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.writeFileSync(tokenPath, token + '\n', { mode: 0o600 })
  const client = new ServiceClient(args, env)

  return { client, token }
}

function provider(r, id) {
  return (r.providers || []).find(p => p.id === id)
}
function providerState(r, id) {
  const p = provider(r, id)

  return p ? p.state + '/' + p.reason : 'missing'
}
function candsOf(r) {
  check(Array.isArray(r.candidates), 'response missing candidates: ' + JSON.stringify(r).slice(0, 200))
  return r.candidates
}
function noAbs(r, roots, label) {
  const text = JSON.stringify(r)

  for (const root of roots)
    check(!text.includes(root), label + ': leaked absolute root path')
}

async function quitCleanly(client, label) {
  const q = await client.request({ id: 'quit-' + label, op: 'quit' })

  check(q.ok === true, label + ': quit failed')
  const ex = await client.waitExit()

  check(ex.code === 0, label + ': exit code ' + JSON.stringify(ex))
}

async function startSocketService(root, name, profilePath, work, env) {
  const dir = Path.join(root, 'sock-' + name)
  const runtime = Path.join(dir, 'runtime')
  const socketPath = Path.join(runtime, 'context.sock')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  const args = [
    '--service', 'socket', '--runtime-dir', runtime,
    '--work', work, '--context-id', 'ctx-' + name, '--role', 'command',
    '--dir-watch-interval', '0', '--file-watch-interval', '0',
    '--profile-config', profilePath,
  ]
  const proc = new ServiceClientSocket(args, env)
  const deadline = Date.now() + 6000

  while (!Fs.existsSync(socketPath)) {
    if (Date.now() > deadline)
      fail('socket service did not create socket: ' + proc.stderr.slice(0, 300))
    await sleep(15)
  }
  const token = Fs.readFileSync(Path.join(runtime, 'token'), 'utf8').trim()
  const hostTokenPath = Path.join(runtime, 'host-token')
  const hostToken = Fs.readFileSync(hostTokenPath, 'utf8').trim()

  return { proc, runtime, socketPath, token, hostToken }
}

class ServiceClientSocket {
  constructor(args, env) {
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ], env: { ...Process.env, ...(env || {}) } })
    this.proc.stdout.setEncoding('utf8')
    this.proc.stderr.setEncoding('utf8')
    this.proc.stdout.on('data', c => { this.stdout += c })
    this.proc.stderr.on('data', c => { this.stderr += c })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  async waitExit(timeoutMs = 6000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer
    const info = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('socket service exit timeout')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return info
  }

  kill(sig = 'SIGTERM') {
    if (!this.exitInfo)
      this.proc.kill(sig)
  }
}

async function main() {
  const root = tempRoot()
  const activeClients = []
  let unconfiguredHelloMs = 0
  let unconfiguredQueryMs = 0
  let lspHelloMs = 0
  let firstSpawnQueryMs = 0
  let warmP50 = 0
  let warmMax = 0
  const fallbackTimes = {}

  try {
    check(Fs.existsSync(mockPath), 'mock LSP fixture missing: ' + mockPath)

    // 1. Unconfigured baseline: no spawn, zero LSP work, existing resolver.
    {
      const work = setupWork(root, 'work-unconfigured')
      const profile = writeProfile(root, 'profile-none.json', {
        schema: 'trich-init/v1', profile: 'None', options: {}, commands: [], bindings: [], places: [], roots: [], warnings: [],
      })
      const started = startService(root, work, profile, 'command', 'lsp-none')
      const c = started.client

      activeClients.push(c)
      const t0 = nowMs()
      const h = await c.request(helloReq(started.token))

      unconfiguredHelloMs = nowMs() - t0
      check(h.ok === true, 'unconfigured hello failed')
      check(Array.isArray(h.capabilities) && h.capabilities.includes('symbol-navigation') &&
            !h.capabilities.includes('symbol-lsp'),
            'unconfigured capabilities must advertise symbol-navigation only: ' + JSON.stringify(h.capabilities))
      check(Array.isArray(h.denied_capabilities) && h.denied_capabilities.includes('lsp'),
            'denied_capabilities changed')
      const seq0 = (await c.request({ id: 'seq0', op: 'state' })).seq

      await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
      const q0 = nowMs()
      const r = await c.request({ id: 'none-def', op: 'definition', base: 'workspace', timeout_ms: 3000 })

      unconfiguredQueryMs = nowMs() - q0
      check(r.ok === true && r.status === 'ok' && candsOf(r).length > 0 &&
            providerState(r, 'lsp') === 'unavailable/not_configured' &&
            providerState(r, 'index') === 'used/ok',
            'unconfigured definition fallback: ' + JSON.stringify(r).slice(0, 300))
      const seq1 = (await c.request({ id: 'seq1', op: 'state' })).seq

      check(seq0 + 1 === seq1, 'symbol query bumped seq')
      noAbs(r, [ root ], 'unconfigured definition')
      check(!c.stdoutText.includes(started.token) && !c.stderr.includes(started.token),
            'capability token leaked')
      await quitCleanly(c, 'unconfigured')
      c.closed = true
      console.log(`symbol-lsp-check: PASS symbols-lsp-unconfigured hello_ms=${unconfiguredHelloMs} query_ms=${unconfiguredQueryMs}`)
    }

    // 2. Configured host-window mock ok: definition/references/workspace/
    // didOpen+didChange/unsaved/path attempts + warm latency.
    {
      const work = setupWork(root, 'work-ok')
      const outside = Path.join(root, 'outside')
      const pidFile = Path.join(root, 'ok-lsp.pid')
      const childPidFile = Path.join(root, 'ok-lsp-child.pid')
      const profile = writeProfile(root, 'profile-ok.json', lspProfile([
        lspServer('mock', 'ok', [ '--pid-file', pidFile, '--child-pid-file', childPidFile ]),
      ]))
      const started = startService(root, work, profile, 'command', 'lsp-ok')
      const c = started.client

      activeClients.push(c)
      const th = nowMs()
      const h = await c.request(helloReq(started.token))

      lspHelloMs = nowMs() - th
      check(h.ok === true && h.capabilities.includes('symbol-navigation') && h.capabilities.includes('symbol-lsp'),
            'configured host hello missing symbol-lsp: ' + JSON.stringify(h.capabilities))
      check(!Fs.existsSync(pidFile), 'LSP spawned before first symbol query (lazy lifecycle)')
      await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
      const tf = nowMs()
      const def = await c.request({ id: 'ok-def', op: 'definition', base: 'workspace', timeout_ms: 4000 })

      firstSpawnQueryMs = nowMs() - tf
      check(def.ok === true && def.status === 'ok' && candsOf(def).length > 0 &&
            candsOf(def)[0].provider === 'lsp' && candsOf(def)[0].provider_detail === 'lsp:mock' &&
            candsOf(def)[0].path === 'src/lsp_target.c' && candsOf(def)[0].line === 1 &&
            candsOf(def)[0].col === 5 && candsOf(def)[0].kind === 'function' &&
            candsOf(def)[0].role === 'definition' &&
            providerState(def, 'lsp') === 'used/ok' &&
            providerState(def, 'index') === 'skipped/higher_tier',
            'LSP definition failed: ' + JSON.stringify(def).slice(0, 400))
      noAbs(def, [ root ], 'lsp definition')

      // Explicit symbol definition/ref/workspace via mock LSP.
      const explicit = await c.request({
        id: 'ok-def-sym', op: 'definition', base: 'workspace', symbol: 'lsp_target', path: 'src/main.c', timeout_ms: 4000,
      })
      check(explicit.ok === true && explicit.status === 'ok' &&
            candsOf(explicit).some(x => x.provider === 'lsp' && x.role === 'definition' &&
                                        x.path === 'src/lsp_target.c'),
            'LSP explicit definition failed: ' + JSON.stringify(explicit).slice(0, 400))
      const refs = await c.request({ id: 'ok-refs', op: 'references', base: 'workspace', timeout_ms: 4000 })
      check(refs.ok === true && refs.status === 'ok' && candsOf(refs).length === 1 &&
            candsOf(refs)[0].provider === 'lsp' && candsOf(refs)[0].role === 'reference' &&
            candsOf(refs)[0].path === 'src/main.c' && candsOf(refs)[0].line === 3 &&
            providerState(refs, 'lsp') === 'used/ok' &&
            providerState(refs, 'index') === 'skipped/higher_tier' &&
            providerState(refs, 'tags') === 'skipped/unsupported',
            'LSP references failed: ' + JSON.stringify(refs).slice(0, 400))
      const refsDecl = await c.request({
        id: 'ok-refs-decl', op: 'references', base: 'workspace', path: 'src/main.c', line: 3, col: 12,
        include_declaration: true, timeout_ms: 4000,
      })
      check(refsDecl.ok === true &&
            candsOf(refsDecl).some(x => (x.role === 'definition' || x.role === 'declaration') &&
                                         x.path === 'src/lsp_target.c'),
            'LSP references include_declaration failed')
      const ws = await c.request({ id: 'ok-ws', op: 'workspace-symbol', query: 'lsp_target', timeout_ms: 4000 })
      check(ws.ok === true && ws.status === 'ok' && candsOf(ws).length >= 2 &&
            candsOf(ws)[0].provider === 'lsp' && candsOf(ws)[0].name === 'lsp_target' &&
            Array.isArray(candsOf(ws)[0].also_from) && candsOf(ws)[0].also_from.includes('index') &&
            providerState(ws, 'lsp') === 'used/ok' && providerState(ws, 'index') === 'used/ok' &&
            !Object.prototype.hasOwnProperty.call(ws, 'query'),
            'LSP workspace-symbol merge failed: ' + JSON.stringify(ws).slice(0, 400))
      noAbs(ws, [ root ], 'lsp workspace-symbol')

      // Unsaved buffer overlay: didOpen/didChange carries unsaved text.
      await c.request({ op: 'open-file', base: 'workspace', path: 'src/lsp_target.c', line: 1, col: 1 })
      await c.request({ op: 'apply', event: [ 'command', 'set-point', '0' ] })
      const ins = await c.request({ op: 'apply', event: [ 'type', '// unsaved line\n' ] })

      check(ins.ok === true, 'unsaved insert failed')
      const unsaved = await c.request({
        id: 'ok-unsaved', op: 'definition', base: 'workspace', symbol: 'lsp_target', path: 'src/main.c', timeout_ms: 4000,
      })
      check(unsaved.ok === true &&
            candsOf(unsaved).some(x => x.provider === 'lsp' && x.path === 'src/lsp_target.c' &&
                                        x.line === 2 && x.buffer === true),
            'LSP didChange unsaved overlay failed: ' + JSON.stringify(unsaved).slice(0, 400))
      check(Fs.readFileSync(Path.join(work, 'src', 'lsp_target.c'), 'utf8').startsWith('int lsp_target'),
            'unsaved LSP query modified disk')
      await c.request({ id: 'ok-rev', op: 'revert-buffer' })
      const reverted = await c.request({
        id: 'ok-rev-def', op: 'definition', base: 'workspace', symbol: 'lsp_target', path: 'src/main.c', timeout_ms: 4000,
      })
      check(reverted.ok === true &&
            candsOf(reverted).some(x => x.provider === 'lsp' && x.path === 'src/lsp_target.c' && x.line === 1),
            'LSP revert failed: ' + JSON.stringify(reverted).slice(0, 300))
      await c.request({ id: 'ok-close', op: 'close-buffer' })

      // Outside-root / symlink / absolute path attempts follow 075 (no app
      // confinement rejection; candidate/mapping attempts OS paths safely).
      writeFile(Path.join(outside, 'lsp_out.c'), 'int lsp_out(int y) {\n  return y;\n}\n')
      writeFile(Path.join(outside, 'caller.c'), 'int lsp_out(int);\nint use(void) {\n  return lsp_out(2);\n}\n')
      if (!Fs.existsSync(Path.join(work, 'linkout')))
        Fs.symlinkSync(outside, Path.join(work, 'linkout'))
      await c.request({ op: 'open-file', base: 'workspace', path: '../outside/caller.c', line: 3, col: 12 })
      await c.request({ op: 'open-file', base: 'workspace', path: '../outside/lsp_out.c', line: 1, col: 1 })
      await c.request({ op: 'open-file', base: 'workspace', path: '../outside/caller.c', line: 3, col: 12 })
      const outDef = await c.request({ id: 'ok-out', op: 'definition', base: 'workspace', timeout_ms: 4000 })

      check(outDef.ok === true && providerState(outDef, 'lsp') === 'used/ok' &&
            candsOf(outDef).some(x => x.provider === 'lsp' && x.path === '../outside/lsp_out.c'),
            'outside-root LSP attempt failed: ' + JSON.stringify(outDef).slice(0, 400))
      noAbs(outDef, [ root ], 'outside relative attempt')
      // Symlink attempt.
      await c.request({ op: 'open-file', base: 'workspace', path: 'linkout/caller.c', line: 3, col: 12 })
      await c.request({ op: 'open-file', base: 'workspace', path: 'linkout/lsp_out.c', line: 1, col: 1 })
      await c.request({ op: 'open-file', base: 'workspace', path: 'linkout/caller.c', line: 3, col: 12 })
      const linkDef = await c.request({ id: 'ok-link', op: 'definition', base: 'workspace', timeout_ms: 4000 })

      check(linkDef.ok === true && providerState(linkDef, 'lsp') === 'used/ok' &&
            candsOf(linkDef).some(x => x.provider === 'lsp' &&
                                        (x.path === 'linkout/lsp_out.c' || x.path === '../outside/lsp_out.c')),
            'symlink LSP attempt failed: ' + JSON.stringify(linkDef).slice(0, 400))
      // Absolute attempted path echoed only when explicitly absolute.
      const absCaller = Path.join(outside, 'caller.c')
      const absOut = Path.join(outside, 'lsp_out.c')
      await c.request({ op: 'open-file', base: 'workspace', path: absCaller, line: 3, col: 12 })
      await c.request({ op: 'open-file', base: 'workspace', path: absOut, line: 1, col: 1 })
      await c.request({ op: 'open-file', base: 'workspace', path: absCaller, line: 3, col: 12 })
      const absDef = await c.request({ id: 'ok-abs', op: 'definition', base: 'workspace', timeout_ms: 4000 })

      check(absDef.ok === true && providerState(absDef, 'lsp') === 'used/ok' &&
            candsOf(absDef).some(x => x.provider === 'lsp' &&
                                      (x.path === absOut || x.path === '../outside/lsp_out.c')),
            'absolute LSP attempt failed: ' + JSON.stringify(absDef).slice(0, 400))
      noAbs(absDef, [ root ], 'absolute outside attempt')
      await c.request({ op: 'close-buffer' })
      await c.request({ op: 'close-buffer' })
      await c.request({ op: 'close-buffer' })

      // Warm query latency.
      const warmTimes = []

      await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
      for (let i = 0; i < 12; i++) {
        const t = nowMs()
        const w = await c.request({ id: 'warm-' + i, op: 'definition', base: 'workspace', timeout_ms: 4000 })

        check(w.ok === true && w.status === 'ok' && candsOf(w)[0].provider === 'lsp',
              'warm LSP query failed')
        warmTimes.push(nowMs() - t)
      }
      warmP50 = median(warmTimes)
      warmMax = Math.max(...warmTimes)
      check(warmP50 <= 300 && warmMax <= 1500,
            `warm LSP query too slow p50=${warmP50} max=${warmMax}`)
      const pid = readPid(pidFile)
      const childPid = readPid(childPidFile)

      check(pid > 0 && childPid > 0, 'mock LSP pid/child pid files missing')
      // Idle stop is 60s here; explicit quit must gracefully stop + group kill.
      await quitCleanly(c, 'ok')
      c.closed = true
      check(await waitPidGone(pidFile, 3000), 'mock LSP process orphaned after quit')
      check(!pidAlive(pid), 'mock LSP pid still alive after quit')
      check(!pidAlive(childPid), 'mock LSP child still alive after group kill')
      console.log(`symbol-lsp-check: PASS symbols-lsp-lsp-primary hello_ms=${lspHelloMs} first_spawn_query_ms=${firstSpawnQueryMs} warm_p50_ms=${warmP50} warm_max_ms=${warmMax}`)
    }

    // 3. Fallback modes, timeout/crash/deny/unsupported/empty, missing command,
    // whole-query timeout, cancel, restart/backoff, RSS cap, idle stop.
    {
      const cases = [
        { name: 'empty', mode: 'empty', status: 'ok', state: 'empty/no_result', kill: false },
        { name: 'unsupported', mode: 'unsupported', status: 'ok', state: 'unsupported/language', kill: false },
        { name: 'deny', mode: 'deny', status: 'partial', state: 'failed/provider_error', kill: true },
        { name: 'crash-init', mode: 'crash', args: [ '--crash-stage', 'init' ], status: 'partial', state: 'failed/provider_error', kill: true },
        { name: 'crash-request', mode: 'crash', args: [ '--crash-stage', 'request' ], status: 'partial', state: 'failed/provider_error', kill: true },
        { name: 'hang-init', mode: 'hang', args: [ '--hang-stage', 'init' ], status: 'partial', state: 'timed_out/provider_timeout', kill: true },
        { name: 'hang-request', mode: 'hang', args: [ '--hang-stage', 'request' ], status: 'partial', state: 'timed_out/provider_timeout', kill: true },
      ]

      for (const tc of cases) {
        const work = setupWork(root, 'work-' + tc.name)
        const pidFile = Path.join(root, tc.name + '.pid')
        const childPidFile = Path.join(root, tc.name + '-child.pid')
        const modeTimeouts = tc.name === 'hang-init' ? { init: 600, request: 3000 }
          : tc.name === 'hang-request' ? { init: 3000, request: 400 }
          : { init: 3000, request: 3000 }
        const profile = writeProfile(root, 'profile-' + tc.name + '.json', lspProfile([
          lspServer('mock', tc.mode, [ ...(tc.args || []), '--pid-file', pidFile, '--child-pid-file', childPidFile ], modeTimeouts),
        ]))
        const started = startService(root, work, profile, 'command', 'lsp-' + tc.name)
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, tc.name + ' hello failed')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const seq0 = (await c.request({ id: 'seq0', op: 'state' })).seq
        const t = nowMs()
        const r = await c.request({ id: 'q', op: 'definition', base: 'workspace', timeout_ms: 3000 })

        fallbackTimes[tc.name] = nowMs() - t
        check(r.ok === true && r.status === tc.status && r.opened === undefined &&
              providerState(r, 'lsp') === tc.state &&
              providerState(r, 'index') === 'used/ok' &&
              candsOf(r).some(x => x.provider === 'index' && x.path === 'src/lsp_target.c'),
              tc.name + ' fallback mismatch: ' + JSON.stringify(r).slice(0, 400))
        const seq1 = (await c.request({ id: 'seq1', op: 'state' })).seq

        check(seq0 === seq1, tc.name + ' fallback timed-out/crashed query bumped seq')
        check(fallbackTimes[tc.name] <= 3000, tc.name + ' fallback exceeded budget: ' + fallbackTimes[tc.name])
        if (tc.kill) {
          check(await waitPidGone(pidFile, 2500), tc.name + ' mock process still alive after fallback')
          check(await waitPidGone(childPidFile, 2500), tc.name + ' mock child still alive after group kill')
        }
        await quitCleanly(c, tc.name)
        c.closed = true
        check(await waitPidGone(pidFile, 2500), tc.name + ' mock process left after quit')
        check(await waitPidGone(childPidFile, 2500), tc.name + ' mock child left after quit')
        console.log(`symbol-lsp-check: PASS symbols-lsp-fallback-${tc.name} wall_ms=${Math.round(fallbackTimes[tc.name])}`)
      }

      // Missing explicit server command: spawn fails immediately -> fallback.
      {
        const work = setupWork(root, 'work-missing')
        const profile = writeProfile(root, 'profile-missing.json', lspProfile([
          lspServer('missing', 'ok', []),
        ]))
        // Override command to an explicit nonexistent absolute path.
        const obj = JSON.parse(Fs.readFileSync(profile, 'utf8'))

        obj.options['symbols.lsp'].servers[0].command = '/nonexistent/trich-lsp-server-069'
        obj.options['symbols.lsp'].servers[0].args = []
        writeFile(profile, JSON.stringify(obj))
        const started = startService(root, work, profile, 'command', 'lsp-missing')
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, 'missing cmd hello')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const t = nowMs()
        const r = await c.request({ id: 'miss', op: 'definition', base: 'workspace', timeout_ms: 3000 })

        fallbackTimes.missing = nowMs() - t
        check(r.ok === true && r.status === 'partial' &&
              providerState(r, 'lsp') === 'failed/provider_error' &&
              providerState(r, 'index') === 'used/ok',
              'missing command fallback mismatch: ' + JSON.stringify(r).slice(0, 300))
        check(fallbackTimes.missing <= 1500, 'missing command fallback too slow')
        await quitCleanly(c, 'missing')
        c.closed = true
      }

      // Whole-query deadline: LSP hang -> timed_out, no open/seq, process killed.
      {
        const work = setupWork(root, 'work-whole-timeout')
        const pidFile = Path.join(root, 'whole-timeout.pid')
        const profile = writeProfile(root, 'profile-whole-timeout.json', lspProfile([
          lspServer('mock', 'hang', [ '--hang-stage', 'request', '--pid-file', pidFile ], { init: 3000, request: 5000 }),
        ]))
        const started = startService(root, work, profile, 'command', 'lsp-whole-timeout')
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, 'whole timeout hello')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const seq0 = (await c.request({ id: 's0', op: 'state' })).seq
        const t = nowMs()
        const r = await c.request({ id: 'wt', op: 'definition', base: 'workspace', open: true, timeout_ms: 120 })

        const wall = nowMs() - t

        check(r.ok === true && r.status === 'timed_out' && r.timed_out === true &&
              r.opened === false && r.selected === null && candsOf(r).length === 0 &&
              providerState(r, 'lsp') === 'timed_out/provider_timeout',
              'whole-query timeout mismatch: ' + JSON.stringify(r).slice(0, 400))
        const seq1 = (await c.request({ id: 's1', op: 'state' })).seq

        check(seq0 === seq1, 'whole-query timeout bumped seq')
        check(wall <= 1500, 'whole-query timeout exceeded budget: ' + wall)
        check(await waitPidGone(pidFile, 2500), 'timeout mock process still alive')
        await quitCleanly(c, 'whole-timeout')
        c.closed = true
        fallbackTimes['query-timeout'] = wall
        console.log(`symbol-lsp-check: PASS symbols-lsp-timeout wall_ms=${Math.round(wall)}`)
      }

      // Cancel hanging request: one cancelled response, no fallback/seq bump.
      {
        const work = setupWork(root, 'work-cancel')
        const pidFile = Path.join(root, 'cancel.pid')
        const childPidFile = Path.join(root, 'cancel-child.pid')
        const profile = writeProfile(root, 'profile-cancel.json', lspProfile([
          lspServer('mock', 'hang', [ '--hang-stage', 'request', '--pid-file', pidFile, '--child-pid-file', childPidFile ], { init: 3000, request: 5000 }),
        ]))
        const started = startService(root, work, profile, 'command', 'lsp-cancel')
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, 'cancel hello')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const seq0 = (await c.request({ id: 's0', op: 'state' })).seq
        const t = nowMs()
        const pending = c.request({ id: 'cancel-me', op: 'definition', base: 'workspace', open: true, timeout_ms: 5000 })

        await sleep(120)
        const cancel = await c.request({ id: 'cancel', op: 'symbol-cancel', request_id: 'cancel-me' })

        check(cancel.ok === true && cancel.cancelled === true && cancel.cancelled_count === 1,
              'cancel ack failed: ' + JSON.stringify(cancel))
        const r = await pending
        const wall = nowMs() - t

        check(r.ok === true && r.status === 'cancelled' && r.cancelled === true &&
              r.opened === false && r.selected === null && candsOf(r).length === 0 &&
              providerState(r, 'lsp') === 'cancelled/query_cancelled',
              'cancelled LSP response mismatch: ' + JSON.stringify(r).slice(0, 400))
        const seq1 = (await c.request({ id: 's1', op: 'state' })).seq

        check(seq0 === seq1, 'cancelled LSP query bumped seq')
        check(wall <= 2500, 'cancel took too long: ' + wall)
        await quitCleanly(c, 'cancel')
        c.closed = true
        check(await waitPidGone(pidFile, 2500), 'cancel mock process orphaned')
        check(await waitPidGone(childPidFile, 2500), 'cancel mock child orphaned')
        fallbackTimes.cancel = wall
        console.log(`symbol-lsp-check: PASS symbols-lsp-cancel wall_ms=${Math.round(wall)}`)
      }

      // Restart/backoff cap: crash-request Node restarts bounded (<=2/min).
      {
        const work = setupWork(root, 'work-restart')
        const pidFile = Path.join(root, 'restart.pid')
        const profile = writeProfile(root, 'profile-restart.json', lspProfile([
          lspServer('mock', 'crash', [ '--crash-stage', 'request', '--pid-file', pidFile ], { init: 3000, request: 3000 }),
        ]))
        const started = startService(root, work, profile, 'command', 'lsp-restart')
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, 'restart hello')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const seen = new Set()

        for (let i = 0; i < 6; i++) {
          const r = await c.request({ id: 'rs-' + i, op: 'definition', base: 'workspace', timeout_ms: 3000 })

          check(r.ok === true && providerState(r, 'index') === 'used/ok',
                'restart fallback failed: ' + JSON.stringify(r).slice(0, 300))
          const pid = readPid(pidFile)

          if (pid > 0)
            seen.add(pid)
          await sleep(300)
        }
        check(seen.size >= 1 && seen.size <= 3,
              'restart cap exceeded (distinct pids=' + seen.size + '): ' + [ ...seen ].join(','))
        await quitCleanly(c, 'restart')
        c.closed = true
        check(await waitPidGone(pidFile, 2500), 'restart mock process orphaned')
        console.log(`symbol-lsp-check: PASS symbols-lsp-restart-backoff spawns=${seen.size}`)
      }

      // RSS cap: tiny max_rss_bytes kills server and falls back.
      {
        const work = setupWork(root, 'work-rss')
        const pidFile = Path.join(root, 'rss.pid')
        const profile = writeProfile(root, 'profile-rss.json', lspProfile([
          lspServer('mock', 'ok', [ '--pid-file', pidFile ], { init: 4000, request: 4000, maxRss: 1 }),
        ]))
        const started = startService(root, work, profile, 'command', 'lsp-rss')
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, 'rss hello')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const r = await c.request({ id: 'rss', op: 'definition', base: 'workspace', timeout_ms: 3000 })

        check(r.ok === true && r.status === 'partial' &&
              providerState(r, 'lsp') === 'failed/provider_error' &&
              providerState(r, 'index') === 'used/ok',
              'RSS cap fallback mismatch: ' + JSON.stringify(r).slice(0, 300))
        check(await waitPidGone(pidFile, 2500), 'RSS-capped mock process still alive')
        await quitCleanly(c, 'rss')
        c.closed = true
        console.log('symbol-lsp-check: PASS symbols-lsp-rss-cap')
      }

      // Idle stop policy: idle_stop_ms=1000 stops process, next query respawns.
      {
        const work = setupWork(root, 'work-idle')
        const pidFile = Path.join(root, 'idle.pid')
        const profile = writeProfile(root, 'profile-idle.json', lspProfile([
          lspServer('mock', 'ok', [ '--pid-file', pidFile ], { init: 3000, request: 3000, idle: 1000 }),
        ]))
        const started = startService(root, work, profile, 'command', 'lsp-idle')
        const c = started.client

        activeClients.push(c)
        check((await c.request(helloReq(started.token))).ok === true, 'idle hello')
        await c.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 3, col: 12 })
        const r1 = await c.request({ id: 'idle1', op: 'definition', base: 'workspace', timeout_ms: 3000 })

        check(r1.ok === true && providerState(r1, 'lsp') === 'used/ok', 'idle first query failed')
        const pid1 = readPid(pidFile)

        check(pid1 > 0, 'idle pid missing')
        check(await waitPidGone(pidFile, 3500), 'idle stop did not stop server within 3.5s')
        check(!pidAlive(pid1), 'idle stopped pid alive')
        // Re-query spawns a fresh process and answers.
        const r2 = await c.request({ id: 'idle2', op: 'definition', base: 'workspace', timeout_ms: 3000 })

        check(r2.ok === true && providerState(r2, 'lsp') === 'used/ok', 'idle re-query failed')
        const pid2 = readPid(pidFile)

        check(pid2 > 0, 'idle respawn missing pid')
        await quitCleanly(c, 'idle')
        c.closed = true
        check(await waitPidGone(pidFile, 2500), 'idle mock process left after quit')
        console.log('symbol-lsp-check: PASS symbols-lsp-idle-stop')
      }
    }

    // 4. Security: socket agent default-deny (no spawn), configured host-window
    // with host_token allowed, env/stderr/secret/path non-leak, SIGTERM cleanup.
    {
      const work = setupWork(root, 'work-socket')
      const pidFile = Path.join(root, 'sock.pid')
      const childPidFile = Path.join(root, 'sock-child.pid')
      const envOut = Path.join(root, 'sock-env.json')
      const secret = 'LSP_SECRET_SENTINEL_069'
      const passSecret = 'LSP_PASS_SENTINEL_069'
      const stderrSecret = 'LSP_SERVER_STDERR_SENTINEL_069'
      const server = lspServer('mock', 'ok', [
        '--pid-file', pidFile, '--child-pid-file', childPidFile,
        '--env-out', envOut, '--stderr-text', stderrSecret,
      ], {
        init: 5000, request: 3000,
        env: { MOCK_SAFE_ENV: 'safe-value' },
      })

      // Secret-like config env is dropped too.
      server.env.LSP_SECRET_SENTINEL = secret
      const profile = writeProfile(root, 'profile-socket.json', lspProfile([ server ]))
      const started = await startSocketService(root, 'lsp', profile, work, {
        LSP_SECRET_SENTINEL: secret,
        LSP_PASSWORD_SENTINEL: passSecret,
        TRICH_TOKEN_SENTINEL: secret,
      })
      const { proc, socketPath, token, hostToken } = started

      try {
        // Agent/container socket client: capability token only, no host_token.
        const agent = new SocketClient(socketPath)

        await agent.connect()
        const ah = await agent.request(helloReq(token, 'edit'), 8000)

        check(ah.ok === true, 'agent hello failed: ' + JSON.stringify(ah))
        check(Array.isArray(ah.capabilities) && ah.capabilities.includes('symbol-navigation') &&
              !ah.capabilities.includes('symbol-lsp'),
              'agent socket advertised symbol-lsp: ' + JSON.stringify(ah.capabilities))
        const ar = await agent.request({
          id: 'agent-def', op: 'definition', base: 'workspace', symbol: 'lsp_target', path: 'src/main.c', timeout_ms: 2500,
        }, 8000)

        check(ar.ok === true && providerState(ar, 'lsp') === 'denied/not_host_authorized' &&
              providerState(ar, 'index') === 'used/ok' &&
              candsOf(ar).length > 0 && candsOf(ar).every(c => c.provider === 'index'),
              'agent socket LSP denial mismatch: ' + JSON.stringify(ar).slice(0, 400))
        check(!Fs.existsSync(pidFile), 'agent/container query spawned LSP server')
        await agent.close()
        console.log('symbol-lsp-check: PASS symbols-lsp-security-agent-deny')

        // Host-window socket client with host_token: authorized, spawns mock.
        const host = new SocketClient(socketPath)

        await host.connect()
        const hh = await host.request(helloReq(token, 'command', { host_token: hostToken }), 8000)

        check(hh.ok === true && hh.capabilities.includes('symbol-lsp'),
              'host socket hello missing symbol-lsp: ' + JSON.stringify(hh.capabilities))
        const hr = await host.request({
          id: 'host-def', op: 'definition', base: 'workspace', symbol: 'lsp_target', path: 'src/main.c', timeout_ms: 3000,
        }, 8000)

        check(hr.ok === true && providerState(hr, 'lsp') === 'used/ok' &&
              candsOf(hr).some(x => x.provider === 'lsp' && x.role === 'definition' &&
                                    x.path === 'src/lsp_target.c'),
              'host socket LSP allowed mismatch: ' + JSON.stringify(hr).slice(0, 400))
        const pid = readPid(pidFile)
        const childPid = readPid(childPidFile)

        check(pid > 0 && childPid > 0, 'host socket LSP pid/child missing')
        // Server env filtered of secret/token/password; explicit safe env passed.
        const envData = JSON.parse(Fs.readFileSync(envOut, 'utf8'))

        check(envData.hasSecretToken === false && envData.hasSecretPassword === false &&
              envData.safe === 'safe-value',
              'server environment leaked secret or dropped safe env: ' + JSON.stringify(envData))
        // Responses/service logs never leak secrets/tokens/argv/stderr/paths.
        for (const text of [ JSON.stringify(ah), JSON.stringify(ar), JSON.stringify(hh), JSON.stringify(hr) ]) {
          for (const bad of [ secret, passSecret, stderrSecret, token, hostToken, PIDPath(work), mockPath ])
            check(!text.includes(bad), 'response leaked sensitive value: ' + bad)
        }
        for (const text of [ proc.stdout, proc.stderr ]) {
          for (const bad of [ secret, passSecret, stderrSecret, token, hostToken, '--stderr-text', mockPath ])
            check(!text.includes(bad), 'service logs leaked sensitive value: ' + bad)
        }
        await host.close()
        console.log('symbol-lsp-check: PASS symbols-lsp-security-host-token-env')
        // Shutdown signal cleanup: SIGTERM kills server process group.
        proc.kill('SIGTERM')
        const ex = await proc.waitExit(8000)

        check(ex.code === 0, 'socket service SIGTERM exit code=' + JSON.stringify(ex))
        check(await waitPidGone(pidFile, 3000), 'mock LSP orphaned after SIGTERM')
        check(!pidAlive(pid), 'mock LSP pid alive after SIGTERM')
        check(!pidAlive(childPid), 'mock LSP child alive after SIGTERM group kill')
        console.log('symbol-lsp-check: PASS symbols-lsp-shutdown-signal')
      }
      finally {
        proc.kill('SIGKILL')
      }
    }

    // Perf/fallback summary numbers.
    check(unconfiguredHelloMs <= 1000, 'unconfigured hello too slow: ' + unconfiguredHelloMs)
    check(unconfiguredQueryMs <= 1000, 'unconfigured query too slow: ' + unconfiguredQueryMs)
    check(lspHelloMs <= 1000, 'configured lazy hello too slow: ' + lspHelloMs)
    check(firstSpawnQueryMs <= 2500, 'first LSP spawn query too slow: ' + firstSpawnQueryMs)
    console.log(`symbol-lsp-check: PASS symbols-perf unconfigured_hello_ms=${Math.round(unconfiguredHelloMs)} ` +
      `unconfigured_query_ms=${Math.round(unconfiguredQueryMs)} lazy_lsp_hello_ms=${Math.round(lspHelloMs)} ` +
      `spawn_query_ms=${Math.round(firstSpawnQueryMs)} warm_p50_ms=${warmP50} warm_max_ms=${warmMax} ` +
      `fallback_empty_ms=${Math.round(fallbackTimes.empty)} fallback_crash_init_ms=${Math.round(fallbackTimes['crash-init'])} ` +
      `fallback_hang_init_ms=${Math.round(fallbackTimes['hang-init'])} fallback_hang_request_ms=${Math.round(fallbackTimes['hang-request'])} ` +
      `fallback_missing_cmd_ms=${Math.round(fallbackTimes.missing)} timeout_query_ms=${Math.round(fallbackTimes['query-timeout'])} ` +
      `cancel_ms=${Math.round(fallbackTimes.cancel)}`)
    console.log('symbol-lsp-check: PASS all opt-in LSP provider checks')
  }
  finally {
    for (const c of activeClients) {
      try { c.kill() } catch {}
    }
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

function PIDPath(work) {
  return Path.dirname(work)
}

main().catch(err => {
  console.error('symbol-lsp-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
