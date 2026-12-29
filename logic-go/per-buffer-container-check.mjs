#!/usr/bin/env node

// S2 per-buffer opencode containers + mount selection checks.
// Deterministic fake trich-opencode supervisor + mock opencode HTTP/SSE
// servers (no Docker/Podman required). Covers code-mounts confinement/fixture,
// per-buffer create/ensure requests, distinct adapters/URLs/auth, routing,
// manifest/fixture coexistence, supervisor failure/timeout isolation, close,
// quit-leaves-containers (D18), restore resume/foreign isolation, validation,
// roles/base_seq, and secret/URL/abs-path non-leak.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] || Path.join(logicDir, '.build', 'trich-service'))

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

async function waitUntil(fn, desc, timeoutMs = 5000, intervalMs = 10) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    const v = await fn()

    if (v)
      return v
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + desc)
    await sleep(intervalMs)
  }
}

class StdioSession {
  constructor(args, env, bin) {
    this.lines = []
    this.raw = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.child = spawn(bin || binary, args, {
      env: { ...Process.env, ...(env || {}) },
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exited = { code, signal }
        resolve(this.exited)
        for (const w of this.waiters.splice(0))
          w.reject(new Error('session closed code=' + code + ' signal=' + signal +
            ' stderr=' + this.stderr.trim()))
      })
    })
    this.child.stdin.on('error', () => {})
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.raw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.abort(new Error('non-JSON line: ' + raw.slice(0, 200)))
          return
        }
        if (value && value.type === 'event') {
          this.events = this.events || []
          this.events.push(value)
          continue
        }
        this.lines.push(value)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
    this.child.on('error', err => this.abort(err))
  }

  abort(err) {
    if (this.fatal == null)
      this.fatal = err
    for (const w of this.waiters.splice(0))
      w.reject(err)
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(line)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { pred, resolve: v => { clearTimeout(timer); resolve(v) },
                  reject: e => { clearTimeout(timer); reject(e) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc +
          ' buffered=' + this.lines.slice(0, 4).map(l => JSON.stringify(l).slice(0, 180)).join(' | ') +
          ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    return await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs)
  }

  async close() {
    if (this.exited == null)
      this.child.stdin.end()
    const r = await this.exitPromise

    check(r.code === 0, 'stdio session exit code=' + r.code + ' signal=' + r.signal +
      ' stderr=' + this.stderr.trim())
    return r
  }

  kill() {
    if (this.exited == null)
      this.child.kill('SIGKILL')
  }
}

async function openService(work, extraArgs, opts = {}) {
  const role = opts.role || 'command'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...extraArgs,
    '--context-id', opts.contextId || 'ctx-containers',
    '--role', role,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  const s = new StdioSession(args, opts.env, opts.binary)
  let counter = 0
  const request = async (op, fields = {}) => {
    if (typeof op !== 'string')
      return await s.request(op)
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await request('hello', {
    protocol: 'trich-context', protocol_version: 1, role,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { s, request, hello, args }
}

async function closeService(svc, quit = true) {
  if (svc.s.exited != null)
    return
  if (quit) {
    try {
      await svc.request('lifecycle', { action: 'quit' })
    }
    catch {}
  }
  if (svc.s.exited == null)
    svc.s.child.stdin.end()
  const timer = setTimeout(() => {
    if (svc.s.exited == null)
      svc.s.child.kill('SIGKILL')
  }, 3000)
  const r = await svc.s.exitPromise

  clearTimeout(timer)
  check(r.code === 0, 'service exit code=' + r.code + ' stderr=' + svc.s.stderr.trim())
}

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

function findViewByBuffer(view, bufferId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.buffer_id === bufferId) || null
}

function findViewBySession(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId) || null
}

function assertNoSecrets(text, secrets, label) {
  for (const secret of secrets) {
    if (!secret)
      continue
    check(text.includes(secret) == false,
      label + ' leaked secret ' + JSON.stringify(secret))
  }
}

function assertNoPatterns(text, patterns, label) {
  for (const p of patterns) {
    check(text.includes(p) == false, label + ' leaked ' + JSON.stringify(p))
  }
}

function basicAuth(password) {
  return 'Basic ' + Buffer.from('opencode:' + password).toString('base64')
}

/* ------------------------------------------------------------------------- */
/* Fake trich-opencode supervisor                                             */

function writeFakeSupervisor(root) {
  const path = Path.join(root, 'fake-supervisor')
  const script = `#!/usr/bin/env node
const Fs = require('fs')
const Path = require('path')
const Crypto = require('crypto')
const Process = require('process')

function readJson(path) {
  try { return JSON.parse(Fs.readFileSync(path, 'utf8')) } catch { return {} }
}

let input = ''
Process.stdin.on('data', c => { input += c })
Process.stdin.on('end', async () => {
  let req = {}
  try { req = input.trim() ? JSON.parse(input) : {} } catch {}
  const cfgPath = Process.env.FAKE_SUP_CONFIG
  const stateDir = Process.env.FAKE_SUP_STATE_DIR
  const logPath = Process.env.FAKE_SUP_LOG
  const cfg = readJson(cfgPath)
  const argv = Process.argv.slice(2)

  try {
    if (logPath)
      Fs.appendFileSync(logPath, JSON.stringify({ argv, request: req }) + '\\n', 'utf8')
    const action = req.action || argv[ 0 ]
    const bufferId = req.buffer_id || ''
    const entry = (cfg.buffers && cfg.buffers[ bufferId ]) || {}
    if (action === 'stop') {
      if (cfg.stop_fail && cfg.stop_fail.includes(bufferId)) {
        Process.stderr.write('stop failed for ' + bufferId + ' OPENCODE_PASSWORD=stop-secret-sentinel /tmp/stop-secret-path http://127.0.0.1:9/stop\\n')
        Process.exit(1)
      }
      Process.stdout.write(JSON.stringify({
        schema: 'trich-opencode-buffer/v1', action: 'stopped', ok: true,
        stopped: true, buffer_id: bufferId,
        container: entry.container || ('fake-container-' + bufferId),
        workspace_id: req.workspace_id || req.request && req.request.workspace_id || '',
      }) + '\\n')
      return
    }
    if (action === 'status') {
      Process.stdout.write(JSON.stringify({
        schema: 'trich-opencode-buffer/v1', action: 'status', ok: true,
        buffer_id: bufferId, state: 'running', container: entry.container || ('fake-container-' + bufferId),
      }) + '\\n')
      return
    }
    if (action === 'logs') {
      Process.stdout.write('fake log line\\n')
      return
    }
    const delay = (cfg.delay_ms && cfg.delay_ms[ bufferId ]) || entry.delay_ms || 0

    if (delay > 0)
      await new Promise(resolve => setTimeout(resolve, delay))
    const failKind = cfg.fail_buffers && cfg.fail_buffers[ bufferId ]
    const failResume = cfg.fail_resume && cfg.fail_resume[ bufferId ]

    if (failKind === action || failKind === 'ensure' ||
        (action === 'resume' && failResume)) {
      const pw = entry.password || ('pw-' + bufferId)
      Process.stderr.write('supervisor failed for ' + bufferId +
        ' url=http://127.0.0.1:9/api?password=' + pw +
        ' OPENCODE_PASSWORD=' + pw + ' path=/tmp/fake-secret-path/' + bufferId +
        ' token=' + pw + '\\n')
      Process.exit(1)
    }
    const metaDir = Path.join(stateDir, 'buffers', bufferId)
    Fs.mkdirSync(metaDir, { recursive: true, mode: 0o700 })
    const pwFile = Path.join(metaDir, 'password')
    const password = entry.password || ('pw-' + bufferId)
    Fs.writeFileSync(pwFile, password, { mode: 0o600 })
    Fs.chmodSync(pwFile, 0o600)
    const container = entry.container || ('fake-container-' + bufferId)
    const resp = {
      schema: 'trich-opencode-buffer/v1',
      action: action === 'resume' ? 'resumed' : 'started',
      url: entry.url || 'http://127.0.0.1:1',
      password_file: pwFile,
      metadata_dir: metaDir,
      container,
      container_id: 'cid-' + bufferId,
      buffer_id: bufferId,
      workspace_id: req.workspace_id || '',
      work: req.work || '',
      context: req.context_id || '',
      mounts: req.mounts || [],
      mounts_hash: req.mounts_hash || '',
      image: req.image || '',
      runtime: 'docker',
      version: 'fake-1',
    }
    const foreign = (cfg.foreign && cfg.foreign[ bufferId ]) || {}
    for (const k of Object.keys(foreign))
      resp[ k ] = foreign[ k ]
    Process.stdout.write(JSON.stringify(resp) + '\\n')
  }
  catch (err) {
    Process.stderr.write('fake supervisor error: ' + (err && err.message ? err.message : String(err)) + '\\n')
    Process.exit(1)
  }
})
`

  Fs.writeFileSync(path, script, { mode: 0o755 })
  Fs.chmodSync(path, 0o755)
  return path
}

function readSupervisorLog(logPath) {
  if (Fs.existsSync(logPath) == false)
    return []
  return Fs.readFileSync(logPath, 'utf8').split('\n').filter(l => l.trim()).map(l => JSON.parse(l))
}

/* ------------------------------------------------------------------------- */
/* Mock opencode HTTP/SSE server                                             */

function startMockOpenCode(opts) {
  const sockets = new Set()
  const calls = []
  const sessions = new Map()
  const active = new Set()
  let sseRes = null
  let sseConnected = false
  let counter = 0
  const expectedAuth = basicAuth(opts.password)
  const server = Http.createServer((req, res) => {
    const auth = req.headers.authorization || ''

    if (auth !== expectedAuth) {
      res.writeHead(401, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
      return
    }
    const u = new URL(req.url, 'http://127.0.0.1')
    const p = u.pathname
    let raw = ''

    req.on('data', c => { raw += c })
    req.on('end', () => {
      let body = null

      try { body = raw ? JSON.parse(raw) : null } catch {}
      const json = (obj, code = 200) => {
        res.writeHead(code, { 'content-type': 'application/json' })
        res.end(JSON.stringify(obj))
      }

      calls.push({ method: req.method, path: p, body, auth })
      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        sseRes = res
        sseConnected = true
        res.on('close', () => {
          if (sseRes === res) {
            sseRes = null
            sseConnected = false
          }
        })
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        json({ data: Array.from(sessions.values()) })
        return
      }
      if (req.method === 'GET' && p === '/api/session/active') {
        const data = {}
        for (const sid of active)
          data[ sid ] = { type: 'running' }
        json({ data })
        return
      }
      if (req.method === 'GET' && p === '/api/model') {
        json({ location: u.searchParams.get('location[directory]') || '', data: [
          { id: 'deepseek-v4.1-flash:1214', modelID: 'deepseek-v4.1-flash:1214',
            providerID: 'ollama', name: 'DeepSeek V4.1 Flash 12/14',
            variants: [ { id: 'low' }, { id: 'high' } ], status: 'active', enabled: true },
          { id: 'gpt-5', modelID: 'gpt-5', providerID: 'openai', name: 'GPT-5',
            variants: [ { id: 'low' } ], status: 'active', enabled: true },
        ] })
        return
      }
      if (req.method === 'POST' && p === '/api/session') {
        counter++
        const sid = opts.sessionPrefix + '_' + counter

        sessions.set(sid, {
          id: sid, title: body && body.title ? body.title : '',
          agent: body && body.agent ? body.agent : 'build',
          location: body && body.location ? body.location : {},
        })
        json({ data: { id: sid, title: body && body.title ? body.title : '' } })
        return
      }
      const mSession = p.match(/^\/api\/session\/([^/]+)$/)
      if (req.method === 'GET' && mSession) {
        const s = sessions.get(decodeURIComponent(mSession[ 1 ]))

        if (!s) {
          json({ error: 'not found' }, 404)
          return
        }
        json({ data: s })
        return
      }
      if (req.method === 'GET' && /^\/api\/session\/[^/]+\/(message|permission|form|question)$/.test(p)) {
        json({ data: [] })
        return
      }
      if (req.method === 'DELETE' && mSession) {
        const sid = decodeURIComponent(mSession[ 1 ])

        if (!sessions.has(sid)) {
          json({ error: 'not found' }, 404)
          return
        }
        sessions.delete(sid)
        json({ data: { deleted: true } })
        return
      }
      if (req.method === 'POST' && /^\/api\/session\/[^/]+\/model$/.test(p)) {
        const sid = decodeURIComponent(p.split('/')[ 3 ])
        const s = sessions.get(sid)

        if (!s) {
          json({ error: 'not found' }, 404)
          return
        }
        s.model = body && body.model ? body.model : null
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'POST' && /^\/api\/session\/[^/]+\/prompt$/.test(p)) {
        counter++
        json({ data: { id: opts.name + '_msg_' + counter } })
        return
      }
      if (req.method === 'POST' && /^\/api\/session\/[^/]+\/interrupt$/.test(p)) {
        json({ data: { interrupted: true } })
        return
      }
      if (req.method === 'POST' &&
          /^\/api\/session\/[^/]+\/permission\/[^/]+\/reply$/.test(p)) {
        json({ data: {} })
        return
      }
      if (req.method === 'POST' &&
          /^\/api\/session\/[^/]+\/(question\/[^/]+\/(reply|reject)|form\/[^/]+\/reply)$/.test(p)) {
        json({ data: {} })
        return
      }
      if (req.method === 'DELETE' && /^\/api\/session\/[^/]+\/form\/[^/]+$/.test(p)) {
        json({ data: {} })
        return
      }
      json({ error: 'not found', path: p, method: req.method }, 404)
    })
  })
  server.on('connection', sock => {
    sockets.add(sock)
    sock.on('close', () => sockets.delete(sock))
  })
  const ready = new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => resolve(server.address().port))
  })
  return {
    ready,
    calls,
    sessions,
    active,
    get sseConnected() { return sseConnected },
    broadcast(ev) {
      check(sseRes != null, opts.name + ' mock SSE not connected')
      sseRes.write('data: ' + JSON.stringify(ev) + '\n\n')
    },
    resetCalls() { calls.length = 0 },
    async close() {
      if (sseRes) {
        try { sseRes.end() } catch {}
      }
      for (const s of sockets)
        s.destroy()
      await new Promise(resolve => server.close(resolve))
    },
  }
}

async function closedPortURL() {
  return await new Promise(resolve => {
    const s = Http.createServer()

    s.listen(0, '127.0.0.1', () => {
      const port = s.address().port

      s.close(() => resolve('http://127.0.0.1:' + port))
    })
  })
}

/* ------------------------------------------------------------------------- */
/* Tests                                                                     */

async function main() {
  if (Fs.existsSync(binary) == false)
    fail('missing binary ' + binary + '; run make in trich first')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const root = Fs.mkdtempSync(Path.join(tmpBase, 'trich-per-buffer-'))
  const work = Path.join(root, 'work')
  const sub = Path.join(work, 'sub')
  const outside = Path.join(root, 'outside')
  const extraA = Path.join(root, 'extras', 'a')
  const extraB = Path.join(root, 'extras', 'b')
  const extraC = Path.join(root, 'extras', 'c')
  const stateDir = Path.join(root, 'sup-state')
  const logPath = Path.join(root, 'sup.log')
  const configPath = Path.join(root, 'sup-config.json')
  const mountsFixture = Path.join(root, 'mounts.json')
  const restoreFile = Path.join(root, 'restore.json')

  for (const d of [ work, sub, outside, extraA, extraB, extraC, stateDir ])
    Fs.mkdirSync(d, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'notes\n', 'utf8')
  Fs.symlinkSync(outside, Path.join(work, 'escape-link'))
  Fs.writeFileSync(mountsFixture, JSON.stringify({
    candidates: [
      { path: extraA, label: 'extra-a', ro: 1, value: 1 },
      { path: extraB, label: 'extra-b', ro: 0, value: 1 },
      { path: extraC, label: 'extra-c', ro: 0, value: 0 },
    ],
    defaults: [ extraA, extraB ],
  }), 'utf8')

  const fakeSup = writeFakeSupervisor(root)
  const passwordAlpha = 'PBUF_ALPHA_SECRET_9f3c'
  const passwordBeta = 'PBUF_BETA_SECRET_7b2a'
  const passwordGamma = 'PBUF_GAMMA_SECRET_4d1e'
  const passwordFail = 'PBUF_FAIL_SECRET_6c8f'
  const passwordSlow = 'PBUF_SLOW_SECRET_2a7b'
  const serverAlpha = startMockOpenCode({ name: 'alpha', password: passwordAlpha, sessionPrefix: 'sesalpha' })
  const serverBeta = startMockOpenCode({ name: 'beta', password: passwordBeta, sessionPrefix: 'sesbeta' })
  const serverGamma = startMockOpenCode({ name: 'gamma', password: passwordGamma, sessionPrefix: 'sesgamma' })
  const portAlpha = await serverAlpha.ready
  const portBeta = await serverBeta.ready
  const portGamma = await serverGamma.ready
  const urlAlpha = 'http://127.0.0.1:' + portAlpha
  const urlBeta = 'http://127.0.0.1:' + portBeta
  const urlGamma = 'http://127.0.0.1:' + portGamma
  const downURL = await closedPortURL()
  const secrets = [
    passwordAlpha, passwordBeta, passwordGamma, passwordFail, passwordSlow,
    basicAuth(passwordAlpha).slice(6), basicAuth(passwordBeta).slice(6),
    basicAuth(passwordGamma).slice(6),
  ]
  const config = {
    buffers: {
      'alpha-buf': { url: urlAlpha, password: passwordAlpha, container: 'fake-container-alpha' },
      'beta-buf': { url: urlBeta, password: passwordBeta, container: 'fake-container-beta' },
      'gamma-buf': { url: urlGamma, password: passwordGamma, container: 'fake-container-gamma' },
      'fail-buf': { url: urlAlpha, password: passwordFail, container: 'fake-container-fail' },
      'slow-buf': { url: urlBeta, password: passwordSlow, container: 'fake-container-slow' },
      'buf-old': { url: urlAlpha, password: passwordAlpha, container: 'fake-container-old' },
    },
    fail_buffers: { 'fail-buf': 'ensure' },
    delay_ms: { 'slow-buf': 1500 },
  }
  const writeConfig = obj => Fs.writeFileSync(configPath, JSON.stringify(obj), 'utf8')

  writeConfig(config)
  const env = { FAKE_SUP_CONFIG: configPath, FAKE_SUP_STATE_DIR: stateDir, FAKE_SUP_LOG: logPath }
  let svc = null

  try {
    // 1) Missing supervisor: service starts, capability unavailable, structured error.
    {
      const missingSvc = await openService(work, [
        '--opencode-supervisor', Path.join(root, 'does-not-exist'),
        '--opencode-mounts-fixture', mountsFixture,
      ], { contextId: 'ctx-missing-sup', env })

      try {
        check(missingSvc.hello.capabilities.includes('code-mounts') &&
          missingSvc.hello.capabilities.includes('code-session'),
          'hello missing code-mounts/code-session')
        check(missingSvc.hello.capabilities.includes('code-containers') == false,
          'missing supervisor still advertised code-containers')
        const before = await missingSvc.request('state')
        const r = await missingSvc.request('code-session', {
          buffer_id: 'missing-buf', base_seq: before.seq,
        })

        check(r.ok === false && r.code === 'supervisor_unavailable' &&
          r.seq === before.seq,
          'missing supervisor create error mismatch: ' + JSON.stringify(r).slice(0, 300))
        const after = await missingSvc.request('state')

        check(after.seq === before.seq && after.state === before.state &&
          after.frame === before.frame && after.view.views.length === 0,
          'missing supervisor create mutated state')
        const open = await missingSvc.request('open-file', {
          path: 'notes.txt', line: 1, col: 1, base: 'workspace',
        })

        check(open.ok === true, 'missing supervisor blocked editor')
        const beforeMounts = await missingSvc.request('state')
        const mounts = await missingSvc.request('code-mounts', { work: 'sub' })

        check(mounts.ok === true && mounts.work === Fs.realpathSync(sub) &&
          Array.isArray(mounts.candidates) && mounts.candidates.length === 3 &&
          mounts.defaults.length === 2 &&
          mounts.defaults[ 0 ] === extraA && mounts.defaults[ 1 ] === extraB &&
          mounts.candidates[ 0 ].value === 1 &&
          mounts.candidates[ 1 ].value === 1 &&
          mounts.candidates[ 2 ].value === 0 &&
          mounts.create_mode === 'unavailable' && mounts.container === false &&
          mounts.seq === beforeMounts.seq,
          'code-mounts fixture mismatch without supervisor: ' + JSON.stringify(mounts).slice(0, 400))
      }
      finally {
        await closeService(missingSvc)
      }
    }

    // 1b) Default supervisor resolution from .build/../../bin; explicit
    // override; invalid/symlink refusal (temp layout mirrors the repo).
    {
      const makeLayout = (name, helperMode) => {
        const base = Path.join(root, name)
        const logicBuild = Path.join(base, 'logic-go', '.build')
        const binDir = Path.join(base, 'bin')
        const workL = Path.join(base, 'work')
        for (const d of [ logicBuild, binDir, workL ])
          Fs.mkdirSync(d, { recursive: true })
        const binL = Path.join(logicBuild, 'trich-service')
        Fs.copyFileSync(binary, binL)
        Fs.chmodSync(binL, 0o755)
        const helperL = Path.join(binDir, 'trich-opencode')
        if (helperMode === 'valid') {
          Fs.copyFileSync(fakeSup, helperL)
          Fs.chmodSync(helperL, 0o755)
        }
        else if (helperMode === 'symlink')
          Fs.symlinkSync(fakeSup, helperL)
        const cfgL = Path.join(base, 'cfg.json')
        const logL = Path.join(base, 'sup.log')
        const stateL = Path.join(base, 'state')
        Fs.mkdirSync(stateL, { recursive: true })
        Fs.writeFileSync(cfgL, JSON.stringify({
          buffers: {},
          fail_buffers: { 'layout-buf': 'ensure' },
        }), 'utf8')
        const envL = {
          FAKE_SUP_CONFIG: cfgL, FAKE_SUP_STATE_DIR: stateL, FAKE_SUP_LOG: logL,
          TRICH_OPENCODE_SUPERVISOR: '',
          PATH: Path.dirname(Process.execPath) + ':/usr/bin:/bin',
        }
        return { base, binL, workL, logL, envL }
      }
      const layout = makeLayout('sup-layout-default', 'valid')
      const layoutSvc = await openService(layout.workL, [], {
        contextId: 'ctx-layout-default', env: layout.envL, binary: layout.binL,
      })
      try {
        check(layoutSvc.hello.capabilities.includes('code-containers'),
          'default ../../bin supervisor not discovered: ' +
          JSON.stringify(layoutSvc.hello.capabilities))
        const m = await layoutSvc.request('code-mounts', {})

        check(m.ok === true && m.create_mode === 'container' &&
          m.container === true,
          'default supervisor code-mounts mismatch: ' + JSON.stringify(m).slice(0, 300))
        const beforeLayout = await layoutSvc.request('state')
        const c = await layoutSvc.request('code-session', {
          buffer_id: 'layout-buf', title: 'Layout', mounts: [],
          base_seq: beforeLayout.seq,
        })

        check(c.ok === true && c.pending === true && c.mounts_count === 0,
          'layout default supervisor create mismatch: ' + JSON.stringify(c).slice(0, 300))
        await waitUntil(async () => {
          const rv = await layoutSvc.request('view')

          if (!rv.ok)
            return null
          const v = rv.view.views.find(x => x.id === c.view_id)

          return v && v.external.reattach === 'error' ? v : null
        }, 'layout default supervisor ensure failure attention', 4000, 15)
        const layoutLog = readSupervisorLog(layout.logL)

        check(layoutLog.some(e => e.request && e.request.buffer_id === 'layout-buf' &&
          e.request.action === 'ensure' && e.request.mounts.length === 0),
          'default ../../bin supervisor helper was not invoked: ' +
          JSON.stringify(layoutLog).slice(0, 300))
      }
      finally {
        await closeService(layoutSvc)
      }

      const bad = makeLayout('sup-layout-symlink', 'symlink')
      const badSvc = await openService(bad.workL, [], {
        contextId: 'ctx-layout-symlink', env: bad.envL, binary: bad.binL,
      })
      try {
        check(badSvc.hello.capabilities.includes('code-containers') === false,
          'symlink default supervisor still advertised code-containers')
        const beforeBad = await badSvc.request('state')
        const r = await badSvc.request('code-session', {
          buffer_id: 'layout-buf', title: 'Bad', base_seq: beforeBad.seq,
        })

        check(r.ok === false && r.code === 'supervisor_unavailable' &&
          r.seq === beforeBad.seq && /symlink/i.test(r.error || ''),
          'symlink default supervisor refusal mismatch: ' + JSON.stringify(r).slice(0, 300))
        const afterBad = await badSvc.request('state')

        check(afterBad.seq === beforeBad.seq && afterBad.state === beforeBad.state &&
          afterBad.view.views.length === 0,
          'symlink default supervisor refusal mutated state')
      }
      finally {
        await closeService(badSvc)
      }

      const ov = makeLayout('sup-layout-override', 'symlink')
      const ovSvc = await openService(ov.workL, [
        '--opencode-supervisor', fakeSup,
      ], { contextId: 'ctx-layout-override', env: ov.envL, binary: ov.binL })
      try {
        check(ovSvc.hello.capabilities.includes('code-containers'),
          'explicit --opencode-supervisor did not override broken default layout')
      }
      finally {
        await closeService(ovSvc)
      }
    }

    // 2) Main per-buffer container service.
    svc = await openService(work, [
      '--opencode-supervisor', fakeSup,
      '--opencode-mounts-fixture', mountsFixture,
      '--opencode-container-timeout-ms', '300',
      '--restore-file', restoreFile,
      '--opencode-reattach-timeout', '500',
    ], { contextId: 'ctx-containers', env })

    check(svc.hello.capabilities.includes('code-containers') &&
      svc.hello.capabilities.includes('code-mounts'),
      'hello missing code-containers/code-mounts')

    // code-mounts bounds/confinement/defaults and read-only role.
    {
      const before = await svc.request('state')
      const r = await svc.request('code-mounts', {})

      check(r.ok === true && r.work === Fs.realpathSync(work) &&
        r.candidates.length === 3 && r.defaults.length === 2 &&
        r.defaults[ 0 ] === extraA && r.defaults[ 1 ] === extraB &&
        r.candidates[ 0 ].path === extraA && r.candidates[ 0 ].label === 'extra-a' &&
        r.candidates[ 0 ].ro === 1 && r.candidates[ 0 ].value === 1 &&
        r.candidates[ 1 ].path === extraB && r.candidates[ 1 ].ro === 0 &&
        r.candidates[ 1 ].value === 1 &&
        r.candidates[ 2 ].path === extraC && r.candidates[ 2 ].ro === 0 &&
        r.candidates[ 2 ].value === 0 &&
        Object.keys(r.candidates[ 0 ]).sort().join(',') === 'label,path,ro,value' &&
        r.create_mode === 'container' && r.container === true &&
        r.seq === before.seq,
        'code-mounts default work/candidates mismatch: ' + JSON.stringify(r).slice(0, 400))
      const subR = await svc.request('code-mounts', { work: 'sub' })

      check(subR.ok === true && subR.work === Fs.realpathSync(sub) && subR.seq === before.seq,
        'code-mounts subdir mismatch')
      // Per todo 075, symlinked work path attempts are not app-level
      // confinement rejections; container mount selection (D25) isolates mounts.
      const escapeWork = await svc.request('code-mounts', { work: 'escape-link' })

      check(escapeWork.ok === true && escapeWork.work === Fs.realpathSync(outside) &&
        escapeWork.seq === before.seq,
        'code-mounts 075 symlink work attempt mismatch: ' +
        JSON.stringify(escapeWork).slice(0, 300))
      // Every buffer cwd is an absolute path; relative attempts resolve from
      // the active/fixture buffer cwd and any existing directory is accepted.
      for (const goodWork of [ 'sub', '..', '../outside', '/tmp' ]) {
        const ok = await svc.request('code-mounts', { work: goodWork })

        check(ok.ok === true && ok.work.startsWith('/') && ok.seq === before.seq,
          'code-mounts absolute cwd ' + JSON.stringify(goodWork) + ' mismatch: ' +
          JSON.stringify(ok).slice(0, 300))
      }
      for (const badWork of [ 'missing-dir', 'sub/does-not-exist', 7 ]) {
        const bad = await svc.request('code-mounts', { work: badWork })

        check(bad.ok === false && bad.code === 'invalid_request' && bad.seq === before.seq,
          'code-mounts bad work ' + JSON.stringify(badWork) + ' mismatch: ' +
          JSON.stringify(bad).slice(0, 300))
      }
      const after = await svc.request('state')

      check(after.seq === before.seq && after.state === before.state &&
        after.frame === before.frame, 'code-mounts mutated state/seq')
    }

    // Validation errors do not mutate state or invoke supervisor.
    {
      const before = await svc.request('state')
      const callsBefore = readSupervisorLog(logPath).length
      const badCases = [
        [ 'bad charset', { buffer_id: '../evil' } ],
        [ 'bad empty', { buffer_id: '' } ],
        [ 'bad work missing', { buffer_id: 'v1', work: 'missing-dir' } ],
        [ 'bad mount unknown', { buffer_id: 'v4', mounts: [ '/etc' ] } ],
        [ 'bad mount escape', { buffer_id: 'v5', mounts: [ extraA + '/../../outside' ] } ],
        [ 'bad container type', { buffer_id: 'v6', container: 'yes' } ],
      ]
      for (const [ label, fields ] of badCases) {
        const r = await svc.request('code-session', { ...fields, base_seq: before.seq })

        check(r.ok === false && r.seq === before.seq,
          label + ' not refused: ' + JSON.stringify(r).slice(0, 300))
      }
      const after = await svc.request('state')

      check(after.seq === before.seq && after.state === before.state &&
        after.view.views.length === 0 &&
        readSupervisorLog(logPath).length === callsBefore,
        'invalid create mutated state or invoked supervisor')
    }

    // Create alpha (sub work + selected mounts with forged host ro flags).
    let seq = (await svc.request('state')).seq
    let r = await svc.request('code-session', {
      buffer_id: 'alpha-buf', work: 'sub', title: 'Alpha',
      mounts: [ { path: extraA, ro: 0 } ],
      base_seq: seq,
    })

    check(r.ok === true && r.pending === true && r.buffer_id === 'alpha-buf' &&
      r.adapter_id && r.adapter_id !== 'alpha-buf' && r.container === '' &&
      r.mounts_count === 1 && r.seq === seq + 1 &&
      r.view.views.length === 1 &&
      r.view.views[ 0 ].external.buffer_id === 'alpha-buf' &&
      r.view.views[ 0 ].external.adapter_id === r.adapter_id &&
      r.view.views[ 0 ].external.reattach === 'pending',
      'alpha pending create response mismatch: ' + JSON.stringify(r).slice(0, 500))
    const alphaAdapter = r.adapter_id
    const alphaViewId = r.view_id

    assertNoSecrets(JSON.stringify(r), secrets.concat([ urlAlpha, urlBeta ]), 'alpha create response')
    assertNoPatterns(JSON.stringify(r), [ urlAlpha, urlBeta, 'fake-container', 'opencode-password' ], 'alpha create response')
    seq = r.seq

    const alphaAttached = await waitUntil(async () => {
      const rv = await svc.request('view')

      if (!rv.ok)
        return null
      const v = rv.view.views.find(x => x.id === alphaViewId)

      if (v && v.external.reattach === 'attached' && v.external.session_id &&
        v.external.session_id.startsWith('pending-') == false)
        return { view: rv, v }
      return null
    }, 'alpha attached', 4000, 15)
    const alphaSid = alphaAttached.v.external.session_id

    check(alphaAttached.v.external.adapter_id === alphaAdapter &&
      alphaAttached.v.external.buffer_id === 'alpha-buf' &&
      alphaAttached.v.external.container_ref === 'fake-container-alpha' &&
      alphaAttached.v.external.title === 'Alpha' &&
      alphaAttached.v.external.adapter === 'opencode-alpha-buf',
      'alpha attached view mismatch: ' + JSON.stringify(alphaAttached.v.external).slice(0, 400))

    const alphaCreateCall = serverAlpha.calls.find(c => c.method === 'POST' && c.path === '/api/session')

    check(alphaCreateCall && alphaCreateCall.body.location.directory === Fs.realpathSync(sub) &&
      alphaCreateCall.auth === basicAuth(passwordAlpha),
      'alpha create request location/auth mismatch: ' + JSON.stringify(alphaCreateCall))
    await waitUntil(() => serverAlpha.sseConnected, 'alpha SSE connected', 3000, 10)

    // Create beta with default work "." and omitted mounts -> default
    // candidates value != 0 (extraA/extraB), excluding value:0 extraC.
    r = await svc.request('code-session', {
      buffer_id: 'beta-buf', title: 'Beta', base_seq: alphaAttached.view.seq,
    })

    check(r.ok === true && r.pending === true && r.buffer_id === 'beta-buf' &&
      r.mounts_count === 2 && r.adapter_id && r.adapter_id !== alphaAdapter,
      'beta pending default-mount create mismatch: ' + JSON.stringify(r).slice(0, 400))
    const betaAdapter = r.adapter_id
    const betaViewId = r.view_id

    seq = r.seq
    const betaAttached = await waitUntil(async () => {
      const rv = await svc.request('view')

      if (!rv.ok)
        return null
      const v = rv.view.views.find(x => x.id === betaViewId)

      if (v && v.external.reattach === 'attached' && v.external.session_id &&
        v.external.session_id.startsWith('pending-') == false)
        return { view: rv, v }
      return null
    }, 'beta attached', 4000, 15)
    const betaSid = betaAttached.v.external.session_id

    check(betaAttached.v.external.adapter_id === betaAdapter &&
      betaAttached.v.external.buffer_id === 'beta-buf' &&
      betaAttached.v.external.container_ref === 'fake-container-beta',
      'beta attached view mismatch')
    const betaCreateCall = serverBeta.calls.find(c => c.method === 'POST' && c.path === '/api/session')

    check(betaCreateCall && betaCreateCall.body.location.directory === Fs.realpathSync(sub) &&
      betaCreateCall.auth === basicAuth(passwordBeta),
      'beta create request location/auth mismatch')
    await waitUntil(() => serverBeta.sseConnected, 'beta SSE connected', 3000, 10)
    check(alphaCreateCall.auth !== betaCreateCall.auth && urlAlpha !== urlBeta,
      'alpha/beta container auth or url not distinct')

    // Supervisor requests are distinct, mount selection uses server ro metadata.
    const supLog = readSupervisorLog(logPath)
    const alphaEnsure = supLog.find(e => e.request && e.request.action === 'ensure' &&
      e.request.buffer_id === 'alpha-buf')
    const betaEnsure = supLog.find(e => e.request && e.request.action === 'ensure' &&
      e.request.buffer_id === 'beta-buf')

    check(alphaEnsure && betaEnsure, 'missing distinct ensure supervisor requests')
    check(alphaEnsure.argv.includes('--buffer-id') && alphaEnsure.argv.includes('alpha-buf') &&
      alphaEnsure.request.schema === 'trich-opencode-buffer-request/v1' &&
      alphaEnsure.request.work === Fs.realpathSync(sub) &&
      alphaEnsure.request.mounts.length === 1 &&
      alphaEnsure.request.mounts[ 0 ].path === extraA &&
      alphaEnsure.request.mounts[ 0 ].ro === 1 &&
      alphaEnsure.request.image === 'trich-code' &&
      alphaEnsure.request.runtime_kind === 'auto',
      'alpha ensure request mismatch: ' + JSON.stringify(alphaEnsure))
    check(betaEnsure.request.work === Fs.realpathSync(sub) &&
      betaEnsure.request.mounts.length === 2 &&
      betaEnsure.request.mounts[ 0 ].path === extraA &&
      betaEnsure.request.mounts[ 0 ].ro === 1 &&
      betaEnsure.request.mounts[ 1 ].path === extraB &&
      betaEnsure.request.mounts[ 1 ].ro === 0 &&
      alphaEnsure.request.mounts.length !== betaEnsure.request.mounts.length,
      'beta default ensure request mismatch: ' + JSON.stringify(betaEnsure))
    const supLogText = Fs.readFileSync(logPath, 'utf8')

    assertNoSecrets(supLogText, secrets, 'supervisor argv/stdin log')
    assertNoPatterns(supLogText, [ 'Authorization', 'Bearer ' ], 'supervisor argv/stdin log')

    // Duplicate buffer_id refusal doesn't invoke supervisor.
    const callsBeforeDup = readSupervisorLog(logPath).length
    const dup = await svc.request('code-session', {
      buffer_id: 'alpha-buf', title: 'Dup', base_seq: betaAttached.view.seq,
    })

    check(dup.ok === false && dup.code === 'invalid_request' &&
      dup.seq === betaAttached.view.seq &&
      readSupervisorLog(logPath).length === callsBeforeDup,
      'duplicate buffer_id refusal mismatch: ' + JSON.stringify(dup).slice(0, 300))

    // Routing: prompt/steer only to the owning buffer adapter.
    seq = betaAttached.view.seq
    serverAlpha.resetCalls()
    serverBeta.resetCalls()
    r = await svc.request('code-prompt', {
      session: alphaSid, text: 'alpha prompt', base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === alphaAdapter &&
      r.action === 'session.prompt' &&
      serverAlpha.calls.some(c => c.path === '/api/session/' + alphaSid + '/prompt' &&
        c.body.text === 'alpha prompt') &&
      serverBeta.calls.length === 0,
      'alpha prompt routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await svc.request('code-steer', {
      session: betaSid, text: 'beta steer', base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === betaAdapter && r.delivery === 'steer' &&
      serverBeta.calls.some(c => c.path === '/api/session/' + betaSid + '/prompt' &&
        c.body.text === 'beta steer' && c.body.delivery === 'steer') &&
      serverAlpha.calls.filter(c => c.path.endsWith('/prompt')).length === 1,
      'beta steer routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq

    // SSE events land on the right buffer views and attention metadata.
    serverAlpha.broadcast({ type: 'permission.asked', data: {
      id: 'perm-alpha', sessionID: alphaSid, action: 'edit', resources: [ 'notes.txt' ],
    } })
    serverAlpha.broadcast({ type: 'session.text.ended', data: {
      sessionID: alphaSid, assistantMessageID: 'msg-alpha', ordinal: 0, text: 'alpha text',
    } })
    serverBeta.broadcast({ type: 'question.v2.asked', data: {
      id: 'q-beta', sessionID: betaSid,
      questions: [ { header: 'Scope', question: 'Which?', options: [ { label: 'All', value: 'all' } ] } ],
    } })
    const streamed = await waitUntil(async () => {
      const rv = await svc.request('view')

      if (!rv.ok)
        return null
      const av = findViewBySession(rv.view, alphaSid)
      const bv = findViewBySession(rv.view, betaSid)

      if (av && bv && av.external.pending_permission &&
        av.external.parts.some(p => p.text === 'alpha text') &&
        bv.external.pending_question &&
        bv.external.parts.some(p => p.text === 'alpha text') == false)
        return rv
      return null
    }, 'SSE events routed per buffer adapter', 4000, 15)
    const alphaView = findViewBySession(streamed.view, alphaSid)
    const betaView = findViewBySession(streamed.view, betaSid)

    check(alphaView.external.adapter_id === alphaAdapter &&
      betaView.external.adapter_id === betaAdapter &&
      streamed.view.domain.attention.some(a => a.id === 'perm-alpha' &&
        a.adapter_id === alphaAdapter && a.view === alphaView.id) &&
      streamed.view.domain.attention.some(a => a.id === 'q-beta' &&
        a.adapter_id === betaAdapter && a.view === betaView.id),
      'attention adapter routing mismatch: ' +
      JSON.stringify(streamed.view.domain.attention).slice(0, 400))
    seq = streamed.seq
    const attnFocus = await svc.request('attention', {
      action: 'focus', attention_id: 'perm-alpha', base_seq: seq,
    })

    check(attnFocus.ok === true && attnFocus.view_id === alphaView.id &&
      attnFocus.attention.adapter_id === alphaAdapter &&
      attnFocus.focus === alphaView.id,
      'attention focus adapter routing mismatch: ' + JSON.stringify(attnFocus).slice(0, 350))
    seq = attnFocus.seq
    const actionAlpha = alphaView.rows.find(row => row.id === 'permission:perm-alpha')
      .actions.find(a => a.decision === 'once')
    const actionBeta = betaView.rows.find(row => row.id === 'question:q-beta')
      .actions.find(a => a.op === 'code-question')

    check(actionAlpha && actionAlpha.adapter_id === alphaAdapter &&
      actionBeta && actionBeta.adapter_id === betaAdapter,
      'row action adapter_id mismatch')
    serverAlpha.resetCalls()
    serverBeta.resetCalls()
    r = await svc.request('code-permission', {
      session: actionAlpha.session, adapter_id: actionAlpha.adapter_id,
      request_id: actionAlpha.request_id, decision: actionAlpha.decision,
      base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === alphaAdapter &&
      serverAlpha.calls.some(c => c.path.endsWith('/permission/perm-alpha/reply')) &&
      serverBeta.calls.length === 0 &&
      r.view.views.find(v => v.id === alphaView.id).external.permissions.length === 0 &&
      r.view.views.find(v => v.id === betaView.id).external.questions.length === 1,
      'alpha permission routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    serverAlpha.resetCalls()
    serverBeta.resetCalls()
    r = await svc.request('code-question', {
      session: actionBeta.session, adapter_id: actionBeta.adapter_id,
      form_id: actionBeta.form_id, cancel: true, base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === betaAdapter &&
      serverBeta.calls.some(c => c.path.endsWith('/question/q-beta/reject')) &&
      serverAlpha.calls.length === 0 &&
      r.view.views.find(v => v.id === betaView.id).external.questions.length === 0,
      'beta question routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq

    // code-row and attention focus route to the owning buffer.
    r = await svc.request('code-row', {
      action: 'select', session: alphaSid, row_id: 'part:msg-alpha:text:0',
      base_seq: seq,
    })

    check(r.ok === true && r.view_id === alphaView.id && r.adapter_id === alphaAdapter &&
      r.row_id === 'part:msg-alpha:text:0' &&
      r.view.views.find(v => v.id === betaView.id).external.row_id === undefined,
      'alpha code-row routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'q-beta', base_seq: seq,
    })

    check(r.ok === false && r.code === 'no_attention' && r.seq === seq,
      'answered beta question still in attention: ' + JSON.stringify(r).slice(0, 300))

    // Supervisor failure + timeout: isolated attention, editor/other buffers work.
    const failCreate = await svc.request('code-session', {
      buffer_id: 'fail-buf', title: 'Fail', mounts: [], base_seq: seq,
    })

    check(failCreate.ok === true && failCreate.pending === true &&
      failCreate.mounts_count === 0,
      'fail-buf explicit empty-mount create mismatch')
    const failViewId = failCreate.view_id

    seq = failCreate.seq
    const slowCreate = await svc.request('code-session', {
      buffer_id: 'slow-buf', title: 'Slow', base_seq: seq,
    })

    check(slowCreate.ok === true && slowCreate.pending === true,
      'slow-buf pending create mismatch')
    const slowViewId = slowCreate.view_id

    seq = slowCreate.seq
    const failedViews = await waitUntil(async () => {
      const rv = await svc.request('view')

      if (!rv.ok)
        return null
      const fv = rv.view.views.find(v => v.id === failViewId)
      const sv = rv.view.views.find(v => v.id === slowViewId)

      if (fv && sv && fv.external.reattach === 'error' &&
        sv.external.reattach === 'error')
        return rv
      return null
    }, 'supervisor failure/timeout attention', 4000, 15)
    const failView = failedViews.view.views.find(v => v.id === failViewId)
    const slowView = failedViews.view.views.find(v => v.id === slowViewId)

    check(failView.external.error && slowView.external.error &&
      failedViews.view.domain.attention.some(a => a.kind === 'error' &&
        a.view === failViewId && /supervisor/i.test(a.message)) &&
      failedViews.view.domain.attention.some(a => a.kind === 'error' &&
        a.view === slowViewId && /timed out/i.test(a.message)),
      'failure/timeout attention mismatch: ' +
      JSON.stringify(failedViews.view.domain.attention).slice(0, 500))
    const failText = JSON.stringify(failedViews) + JSON.stringify(failedViews.view.domain.attention)

    assertNoSecrets(failText, secrets.concat([ passwordFail, passwordSlow ]), 'failure attention')
    assertNoPatterns(failText, [ 'http://', 'fake-secret-path', 'CONTAINER-SECRET' ], 'failure attention')
    check(failedViews.view.views.some(v => v.id === failViewId &&
      v.external.buffer_id === 'fail-buf') &&
      failedViews.view.views.some(v => v.id === slowViewId &&
        v.external.buffer_id === 'slow-buf'),
      'failed buffer views lost buffer_id')
    const failLog = readSupervisorLog(logPath)

    check(failLog.some(e => e.request && e.request.buffer_id === 'fail-buf' &&
      e.request.action === 'ensure') &&
      failLog.some(e => e.request && e.request.buffer_id === 'slow-buf' &&
        e.request.action === 'ensure'),
      'supervisor not invoked for creation attempts')
    const editorOpen = await svc.request('open-file', {
      path: 'notes.txt', line: 1, col: 1, base: 'workspace', base_seq: failedViews.seq,
    })

    check(editorOpen.ok === true, 'editor blocked by supervisor failures')
    serverAlpha.resetCalls()
    const stillWorks = await svc.request('code-prompt', {
      session: alphaSid, adapter_id: alphaAdapter, text: 'still works',
      base_seq: editorOpen.seq,
    })

    check(stillWorks.ok === true && stillWorks.adapter_id === alphaAdapter &&
      serverAlpha.calls.some(c => c.path.endsWith('/prompt')),
      'other buffer blocked by isolated supervisor failure')

    // Lifecycle status and hello summary: no secrets/URLs/abs paths.
    const status = await svc.request('lifecycle', { action: 'status' })

    check(status.ok === true && Array.isArray(status.containers) &&
      status.containers.some(c => c.buffer_id === 'alpha-buf' &&
        c.adapter_id === alphaAdapter && c.container === 'fake-container-alpha' &&
        c.state === 'attached') &&
      Array.isArray(status.adapters) &&
      status.adapters.some(a => a.id === alphaAdapter && a.dynamic === true),
      'lifecycle container/adapter status mismatch: ' + JSON.stringify(status).slice(0, 500))
    const statusText = JSON.stringify({ containers: status.containers, adapters: status.adapters })

    assertNoSecrets(JSON.stringify(status), secrets, 'lifecycle status')
    assertNoPatterns(statusText, [ urlAlpha, urlBeta, extraA, extraB ], 'lifecycle status')

    // Restore-save: additive refs, no URL/secret/abs host paths.
    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreFile),
      'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const restoreJson = JSON.parse(restoreText)
    const savedAlpha = restoreJson.views.find(v => v.id === alphaViewId)
    const savedBeta = restoreJson.views.find(v => v.id === betaViewId)

    check(savedAlpha && savedAlpha.external.buffer_id === 'alpha-buf' &&
      savedAlpha.external.adapter_id === alphaAdapter &&
      savedAlpha.external.container_ref === 'fake-container-alpha' &&
      savedAlpha.external.buffer_work === Fs.realpathSync(sub) &&
      Array.isArray(savedAlpha.external.mount_refs) &&
      savedAlpha.external.mount_refs.length === 1,
      'restore alpha per-buffer fields mismatch: ' +
      JSON.stringify(savedAlpha && savedAlpha.external).slice(0, 500))
    check(savedBeta && savedBeta.external.buffer_id === 'beta-buf' &&
      savedBeta.external.adapter_id === betaAdapter &&
      savedBeta.external.container_ref === 'fake-container-beta' &&
      savedBeta.external.buffer_work === Fs.realpathSync(sub) &&
      Array.isArray(savedBeta.external.mount_refs) &&
      savedBeta.external.mount_refs.length === 2,
      'restore beta per-buffer fields mismatch: ' +
      JSON.stringify(savedBeta && savedBeta.external).slice(0, 500))
    check(restoreJson.domain.sessions.some(s => s.id === alphaSid &&
      s.buffer_id === 'alpha-buf' && s.adapter_id === alphaAdapter) &&
      restoreJson.refs.adapters.includes(alphaAdapter) &&
      restoreJson.refs.adapters.includes(betaAdapter) &&
      restoreJson.refs.containers.some(c => c.id === 'fake-container-alpha' &&
        c.adapter === alphaAdapter && c.session === alphaSid) &&
      restoreJson.refs.containers.some(c => c.id === 'fake-container-beta' &&
        c.adapter === betaAdapter && c.session === betaSid),
      'restore refs per-buffer mismatch: ' + JSON.stringify(restoreJson.refs).slice(0, 600))
    assertNoSecrets(restoreText, secrets, 'restore file')
    assertNoPatterns(restoreText, [ 'http://', urlAlpha, urlBeta,
      extraA, extraB, extraC, 'password', 'OPENCODE_PASSWORD' ], 'restore file')

    // Quit leaves containers: fake supervisor records no stop on quit (D18).
    const stopsBeforeQuit = readSupervisorLog(logPath).filter(e => e.request &&
      e.request.action === 'stop').length

    await closeService(svc, true)
    svc = null
    const stopsAfterQuit = readSupervisorLog(logPath).filter(e => e.request &&
      e.request.action === 'stop').length

    check(stopsBeforeQuit === stopsAfterQuit,
      'quitting service stopped containers (D18 violation): before=' +
      stopsBeforeQuit + ' after=' + stopsAfterQuit)

    // 3) Restore independently: alpha resumes/attaches, beta resume fails isolated.
    const resumeConfig = JSON.parse(JSON.stringify(config))

    resumeConfig.fail_resume = { 'beta-buf': true }
    writeConfig(resumeConfig)
    const restoreSleep = await openService(work, [
      '--opencode-supervisor', fakeSup,
      '--opencode-mounts-fixture', mountsFixture,
      '--opencode-container-timeout-ms', '500',
      '--restore-file', restoreFile,
      '--opencode-reattach-timeout', '500',
    ], { contextId: 'ctx-containers', env })

    svc = restoreSleep
    try {
      const first = await restoreSleep.request('view')

      check(first.ok === true, 'restore first view failed')
      const firstAlpha = first.view.views.find(v => v.id === alphaViewId)
      const firstBeta = first.view.views.find(v => v.id === betaViewId)

      check(firstAlpha && firstAlpha.external.reattach === 'pending' &&
        firstBeta && firstBeta.external.reattach === 'pending',
        'restore first frame not pending per buffer')
      const open = await restoreSleep.request('open-file', {
        path: 'notes.txt', line: 1, col: 1, base: 'workspace',
      })

      check(open.ok === true, 'restore blocked editor')
      const settled = await waitUntil(async () => {
        const rv = await restoreSleep.request('view')

        if (!rv.ok)
          return null
        const av = rv.view.views.find(v => v.id === alphaViewId)
        const bv = rv.view.views.find(v => v.id === betaViewId)

        if (av && bv && av.external.reattach === 'attached' &&
          bv.external.reattach === 'error')
          return rv
        return null
      }, 'restore alpha attached while beta errors', 5000, 15)
      const restoredAlpha = settled.view.views.find(v => v.id === alphaViewId)
      const restoredBeta = settled.view.views.find(v => v.id === betaViewId)

      check(restoredAlpha.external.session_id === alphaSid &&
        restoredAlpha.external.adapter_id === alphaAdapter &&
        restoredBeta.external.error &&
        settled.view.domain.attention.some(a => a.kind === 'error' &&
          a.view === betaViewId && /supervisor/i.test(a.message)),
        'restore per-buffer settle mismatch: ' +
        JSON.stringify(settled.view.domain.attention).slice(0, 400))
      const resumeLog = readSupervisorLog(logPath).filter(e => e.request &&
        e.request.action === 'resume')

      check(resumeLog.some(e => e.request.buffer_id === 'alpha-buf' &&
        e.request.mounts.length === 1 && e.request.work === Fs.realpathSync(sub)) &&
        resumeLog.some(e => e.request.buffer_id === 'beta-buf' &&
          e.request.mounts.length === 2 &&
          e.request.mounts[ 0 ].path === extraA &&
          e.request.mounts[ 1 ].path === extraB),
        'restore resume default mounts mismatch: ' + JSON.stringify(resumeLog).slice(0, 500))
      serverAlpha.resetCalls()
      const promptAfter = await restoreSleep.request('code-prompt', {
        session: alphaSid, adapter_id: alphaAdapter, text: 'after restore',
      })

      check(promptAfter.ok === true && promptAfter.adapter_id === alphaAdapter &&
        serverAlpha.calls.some(c => c.path.endsWith('/prompt')),
        'restored alpha prompt failed')

      // Close alpha only; beta error view and adapter survive.
      const alphaViewIdForClose = alphaViewId
      const beforeCloseSeq = promptAfter.seq
      const closeRes = await restoreSleep.request('code-session', {
        action: 'close', buffer_id: 'alpha-buf', base_seq: beforeCloseSeq,
      })

      check(closeRes.ok === true && closeRes.action === 'close' &&
        closeRes.buffer_id === 'alpha-buf' && closeRes.adapter_id === alphaAdapter &&
        closeRes.container === 'fake-container-alpha' && closeRes.closed === true &&
        closeRes.closed_view_ids.includes(alphaViewIdForClose) &&
        findViewByBuffer(closeRes.view, 'alpha-buf') === null &&
        findViewByBuffer(closeRes.view, 'beta-buf') !== null,
        'close alpha response mismatch: ' + JSON.stringify(closeRes).slice(0, 500))
      const stops = readSupervisorLog(logPath).filter(e => e.request &&
        e.request.action === 'stop')

      check(stops.length === 1 && stops[ 0 ].request.buffer_id === 'alpha-buf',
        'close stopped wrong container set: ' + JSON.stringify(stops))
      const closeStatus = await restoreSleep.request('lifecycle', { action: 'status' })

      check(closeStatus.containers.every(c => c.buffer_id !== 'alpha-buf') &&
        closeStatus.containers.some(c => c.buffer_id === 'beta-buf') &&
        (closeStatus.adapters || []).every(a => a.id !== alphaAdapter),
        'close did not remove alpha adapter/container status: ' +
        JSON.stringify(closeStatus).slice(0, 400))
      const savedAfterClose = await restoreSleep.request('restore-save')

      check(savedAfterClose.ok === true, 'restore-save after close failed')
      const afterCloseJson = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))

      check(afterCloseJson.views.every(v => v.id !== alphaViewId) &&
        afterCloseJson.refs.adapters.includes(alphaAdapter) == false &&
        afterCloseJson.refs.containers.every(c => c.adapter !== alphaAdapter) &&
        afterCloseJson.views.some(v => v.id === betaViewId),
        'close did not remove alpha restore refs')
      const closeUnknown = await restoreSleep.request('code-session', {
        action: 'close', buffer_id: 'nope-buf', base_seq: savedAfterClose.seq,
      })

      check(closeUnknown.ok === false && closeUnknown.code === 'container_error' &&
        closeUnknown.seq === savedAfterClose.seq,
        'close unknown buffer mismatch: ' + JSON.stringify(closeUnknown).slice(0, 300))

      // Stale base_seq and read-only role denials.
      const stale = await restoreSleep.request('code-session', {
        action: 'close', buffer_id: 'beta-buf', base_seq: savedAfterClose.seq - 1,
      })

      check(stale.ok === false && stale.code === 'conflict' &&
        stale.seq === savedAfterClose.seq,
        'close stale base_seq mismatch: ' + JSON.stringify(stale).slice(0, 300))
      const readonly = await openService(work, [
        '--opencode-supervisor', fakeSup,
        '--opencode-mounts-fixture', mountsFixture,
        '--restore-file', Path.join(root, 'restore-ro-missing.json'),
      ], { contextId: 'ctx-ro-containers', role: 'read-only', env })

      try {
        const mountsRO = await readonly.request('code-mounts', {})

        check(mountsRO.ok === true && mountsRO.candidates.length === 3 &&
          mountsRO.defaults.length === 2 &&
          mountsRO.create_mode === 'container' && mountsRO.container === true,
          'read-only code-mounts denied or mismatch')
        const beforeRO = await readonly.request('view')
        const createRO = await readonly.request('code-session', {
          buffer_id: 'ro-buf', base_seq: beforeRO.seq,
        })

        check(createRO.ok === false && createRO.code === 'capability_denied' &&
          createRO.role === 'read-only' && createRO.seq === beforeRO.seq,
          'read-only code-session create not denied: ' + JSON.stringify(createRO).slice(0, 300))
        const closeRO = await readonly.request('code-session', {
          action: 'close', buffer_id: 'beta-buf', base_seq: beforeRO.seq,
        })

        check(closeRO.ok === false && closeRO.code === 'capability_denied' &&
          closeRO.seq === beforeRO.seq,
          'read-only code-session close not denied')
      }
      finally {
        await closeService(readonly)
      }
      await closeService(restoreSleep, true)
      svc = null
    }
    finally {
      if (svc)
        await closeService(svc, false).catch(() => { if (svc) svc.kill() })
      svc = null
    }

    // 3b) Closed per-buffer session history: catalog list, All browser
    // domain rows, reopen/restart, close again, and bred-style closed delete.
    {
      const historyRestore = Path.join(root, 'history-restore.json')
      const histSvc = await openService(work, [
        '--opencode-supervisor', fakeSup,
        '--opencode-mounts-fixture', mountsFixture,
        '--restore-file', historyRestore,
      ], { contextId: 'ctx-containers-history', env })

      try {
        const start = await histSvc.request('state')
        const builtin = await histSvc.request('builtin', {
          surface: 'code-sessions', base_seq: start.seq,
        })

        check(builtin.ok === true, 'history builtin open failed')
        const domRow = builtin.view.domain.sessions.find(x => x.id === alphaSid)

        check(domRow && domRow.closed === true && domRow.view === '' &&
          domRow.title === 'Alpha' && domRow.buffer_id === 'alpha-buf' &&
          domRow.adapter_id === alphaAdapter,
          'closed alpha missing from code-sessions domain: ' +
          JSON.stringify(builtin.view.domain.sessions).slice(0, 500))
        const listed = await histSvc.request('code-session', {
          action: 'list', base_seq: builtin.seq,
        })

        check(listed.ok === true && listed.action === 'list' &&
          listed.seq === builtin.seq,
          'closed history list failed: ' + JSON.stringify(listed).slice(0, 400))
        const row = listed.sessions.find(x => x.id === alphaSid)

        check(row && row.closed === true && row.status === 'closed' &&
          row.buffer_id === 'alpha-buf' && row.adapter_id === alphaAdapter &&
          row.title === 'Alpha',
          'closed alpha list row mismatch: ' + JSON.stringify(listed.sessions).slice(0, 600))
        const catalogPath = Path.join(root, 'code-sessions-catalog.sqlite')
        const catalogText = Fs.readFileSync(catalogPath, 'utf8')

        assertNoSecrets(catalogText, secrets.concat([ urlAlpha, urlBeta, 'fake-container' ]),
          'session catalog')
        const reqStart = serverAlpha.calls.length
        const ensureBefore = readSupervisorLog(logPath).filter(e => e.request &&
          e.request.action === 'ensure' && e.request.buffer_id === 'alpha-buf').length
        const reopened = await histSvc.request('code-session', {
          action: 'attach', session: alphaSid, base_seq: listed.seq,
        })

        check(reopened.ok === true && reopened.pending === true &&
          reopened.reopened === true && reopened.attached === false &&
          reopened.session_id === alphaSid && reopened.buffer_id === 'alpha-buf' &&
          reopened.adapter_id === alphaAdapter && reopened.seq === listed.seq + 1 &&
          reopened.view.views.some(v => v.id === reopened.view_id &&
            v.external.session_id === alphaSid &&
            v.external.reattach === 'pending'),
          'closed reopen response mismatch: ' + JSON.stringify(reopened).slice(0, 500))
        const reattached = await waitUntil(async () => {
          const rv = await histSvc.request('view')

          if (!rv.ok)
            return null
          const v = rv.view.views.find(x => x.id === reopened.view_id)

          if (v && v.external.reattach === 'attached' &&
            v.external.session_id === alphaSid)
            return { view: rv, v }
          return null
        }, 'reopened alpha attached', 5000, 15)
        const ensureAfter = readSupervisorLog(logPath).filter(e => e.request &&
          e.request.action === 'ensure' && e.request.buffer_id === 'alpha-buf').length

        check(ensureAfter === ensureBefore + 1,
          'closed reopen did not ensure container: before=' + ensureBefore +
          ' after=' + ensureAfter)
        check(serverAlpha.calls.slice(reqStart).some(c => c.method === 'GET' &&
          c.path === '/api/session/' + encodeURIComponent(alphaSid)),
          'closed reopen did not fetch session from opencode')
        check(reattached.v.external.buffer_id === 'alpha-buf' &&
          reattached.v.external.adapter_id === alphaAdapter,
          'reopened view fields mismatch')
        const closedAgain = await histSvc.request('code-session', {
          action: 'close', buffer_id: 'alpha-buf', base_seq: reattached.view.seq,
        })

        check(closedAgain.ok === true && closedAgain.closed === true,
          'reopened close failed: ' + JSON.stringify(closedAgain).slice(0, 400))
        const listedAgain = await histSvc.request('code-session', {
          action: 'list', base_seq: closedAgain.seq,
        })

        check(listedAgain.sessions.some(x => x.id === alphaSid && x.closed === true),
          'reclosed alpha missing from history list')
        const stopBefore = readSupervisorLog(logPath).filter(e => e.request &&
          e.request.action === 'stop' && e.request.buffer_id === 'alpha-buf').length
        const delClosed = await histSvc.request('code-session', {
          action: 'delete', session: alphaSid, base_seq: listedAgain.seq,
        })

        check(delClosed.ok === true && delClosed.pending === true &&
          delClosed.deleted === true && delClosed.session_id === alphaSid &&
          delClosed.seq === listedAgain.seq + 1,
          'closed delete response mismatch: ' + JSON.stringify(delClosed).slice(0, 500))
        await waitUntil(() => serverAlpha.sessions.has(alphaSid) === false,
          'closed delete removed opencode session', 5000, 15)
        await waitUntil(() => readSupervisorLog(logPath).filter(e => e.request &&
            e.request.action === 'stop' && e.request.buffer_id === 'alpha-buf').length >
          stopBefore, 'closed delete stopped temp container', 5000, 15)
        const listedAfterDelete = await histSvc.request('code-session', {
          action: 'list',
        })

        check(listedAfterDelete.sessions.every(x => x.id !== alphaSid),
          'deleted closed session still listed')
        check(JSON.stringify(delClosed).includes(passwordAlpha) === false,
          'closed delete leaked password')
        // Store-backed backfill: a session present only in a per-buffer
        // opencode.db (no catalog row) appears as closed history, then
        // reopens with default mounts resolved from the buffer spec.
        const storeDbPath = Path.join(root, 'opencode', 'buffers', 'buf-old', 'data', 'opencode.db')
        Fs.mkdirSync(Path.dirname(storeDbPath), { recursive: true, mode: 0o700 })
        const { DatabaseSync } = await import('node:sqlite')
        const storeDb = new DatabaseSync(storeDbPath)
        storeDb.exec('CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)')
        storeDb.exec('CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)')
        const stmtSession = storeDb.prepare('INSERT INTO session_v2 VALUES (?, ?, ?, ?, ?, ?, ?, ?)')
        stmtSession.run('ses_store_old', 'Old store session', null, 'build', '', Fs.realpathSync(sub), 100, 200)
        stmtSession.run('ses_store_old2', 'Second same-buffer session', null, 'build', '', Fs.realpathSync(sub), 110, 210)
        const stmtMsg = storeDb.prepare('INSERT INTO session_message VALUES (?, ?, ?, ?, ?)')
        stmtMsg.run('m1', 'ses_store_old', 'user', 1, JSON.stringify({ text: 'old store prompt' }))
        stmtMsg.run('m2', 'ses_store_old2', 'user', 1, JSON.stringify({ text: 'second store prompt' }))
        storeDb.close()
        serverAlpha.sessions.set('ses_store_old', {
          id: 'ses_store_old', title: 'Old store session', agent: 'build',
          location: { directory: Fs.realpathSync(sub) },
        })
        serverAlpha.sessions.set('ses_store_old2', {
          id: 'ses_store_old2', title: 'Second same-buffer session', agent: 'build',
          location: { directory: Fs.realpathSync(sub) },
        })
        serverAlpha.active.add('ses_store_old2')
        const beforeStore = await histSvc.request('state')
        const storeBuiltin = await histSvc.request('builtin', {
          surface: 'code-sessions', base_seq: beforeStore.seq,
        })
        check(storeBuiltin.ok === true,
          'store history builtin refresh failed')
        const storeDom = storeBuiltin.view.domain.sessions.find(x => x.id === 'ses_store_old')
        check(storeDom && storeDom.closed === true && storeDom.buffer_id === 'buf-old' &&
          storeDom.first_message === 'old store prompt',
          'store-backed closed row missing from domain: ' +
          JSON.stringify(storeBuiltin.view.domain.sessions).slice(0, 600))
        const storeList = await histSvc.request('code-session', { action: 'list' })
        const storeRow = storeList.sessions.find(x => x.id === 'ses_store_old')
        check(storeRow && storeRow.closed === true && storeRow.buffer_id === 'buf-old' &&
          storeRow.work === Fs.realpathSync(sub) && storeRow.status === 'closed',
          'store-backed list row mismatch: ' + JSON.stringify(storeList.sessions).slice(0, 600))
        const storeEnsureBefore = readSupervisorLog(logPath).filter(e => e.request &&
          e.request.action === 'ensure' && e.request.buffer_id === 'buf-old').length
        const storeReopen = await histSvc.request('code-session', {
          action: 'attach', session: 'ses_store_old', base_seq: storeList.seq,
        })
        check(storeReopen.ok === true && storeReopen.pending === true &&
          storeReopen.reopened === true && storeReopen.buffer_id === 'buf-old' &&
          storeReopen.seq === storeList.seq + 1,
          'store-backed reopen response mismatch: ' + JSON.stringify(storeReopen).slice(0, 400))
        const storeAttached = await waitUntil(async () => {
          const rv = await histSvc.request('view')
          if (!rv.ok) return null
          const v = rv.view.views.find(x => x.id === storeReopen.view_id)
          return v && v.external.reattach === 'attached' &&
            v.external.session_id === 'ses_store_old' ? v : null
        }, 'store-backed session attached', 5000, 15)
        const storeEnsureAfter = readSupervisorLog(logPath).filter(e => e.request &&
          e.request.action === 'ensure' && e.request.buffer_id === 'buf-old')
        check(storeEnsureAfter.length === storeEnsureBefore + 1 &&
          storeEnsureAfter[storeEnsureAfter.length - 1].request.mounts.length === 2 &&
          storeAttached.external.buffer_id === 'buf-old',
          'store-backed reopen ensure/mounts mismatch: ' +
          JSON.stringify(storeEnsureAfter.slice(-1)).slice(0, 500))
        const dirList = await histSvc.request('code-session', {
          action: 'list', dir: Fs.realpathSync(sub),
        })
        check(dirList.ok === true && dirList.dir === Fs.realpathSync(sub) &&
          dirList.sessions.length >= 2 &&
          dirList.sessions.every(x => x.work === Fs.realpathSync(sub)) &&
          dirList.sessions.some(x => x.id === 'ses_store_old') &&
          dirList.sessions.some(x => x.id === 'ses_store_old2' &&
            x.closed === true && x.running === true),
          'per-dir session list filter mismatch: ' + JSON.stringify(dirList).slice(0, 500))
        const ensureBeforeSameBuf = readSupervisorLog(logPath).filter(e => e.request &&
          e.request.action === 'ensure' && e.request.buffer_id === 'buf-old').length
        const sameBuf = await histSvc.request('code-session', {
          action: 'attach', session: 'ses_store_old2', base_seq: dirList.seq,
        })
        check(sameBuf.ok === true && sameBuf.attached === true &&
          sameBuf.session_id === 'ses_store_old2' && sameBuf.buffer_id === 'buf-old' &&
          sameBuf.view_id && sameBuf.view_id !== storeReopen.view_id &&
          sameBuf.view.views.some(v => v.id === sameBuf.view_id &&
            v.external.session_id === 'ses_store_old2' &&
            v.external.buffer_id === 'buf-old' &&
            v.external.reattach === 'attached') &&
          sameBuf.seq === dirList.seq + 1,
          'same-buffer closed attach mismatch: ' + JSON.stringify(sameBuf).slice(0, 600))
        check(readSupervisorLog(logPath).filter(e => e.request &&
            e.request.action === 'ensure' && e.request.buffer_id === 'buf-old').length ===
          ensureBeforeSameBuf,
          'same-buffer attach restarted container unnecessarily')
        check(serverAlpha.calls.some(c => c.method === 'GET' &&
          c.path === '/api/session/ses_store_old2'),
          'same-buffer attach did not fetch session from live adapter')
        const errDir = await histSvc.request('code-session', {
          action: 'list', dir: '',
        })
        check(errDir.ok === false && errDir.code === 'invalid_request',
          'invalid list dir accepted')
        console.log('per-buffer-container-check: PASS closed session history list/browser-domain/reopen/close/delete + sqlite backfill/reopen')
      }
      finally {
        await closeService(histSvc)
      }
    }

    // 4) Foreign container_ref restore is isolated per-view attention.
    {
      const original = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))
      const foreignFile = Path.join(root, 'restore-foreign.json')

      // restoreFile currently only contains beta (alpha was closed); recreate
      // a dynamic view with a foreign container_ref.
      const target = original.views.find(v => v.kind === 'external-stream' &&
        v.external && v.external.buffer_id === 'beta-buf')

      check(!!target, 'missing beta view for foreign restore test')
      target.external.container_ref = 'foreign-container-ref'
      for (const s of original.domain.sessions) {
        if (s.buffer_id === 'beta-buf')
          s.container_ref = 'foreign-container-ref'
      }
      for (const c of original.refs.containers) {
        if (c.adapter === betaAdapter)
          c.id = 'foreign-container-ref'
      }
      Fs.writeFileSync(foreignFile, JSON.stringify(original), 'utf8')
      const foreignConfig = JSON.parse(JSON.stringify(config))

      foreignConfig.fail_resume = {}
      writeConfig(foreignConfig)
      const foreignSvc = await openService(work, [
        '--opencode-supervisor', fakeSup,
        '--opencode-mounts-fixture', mountsFixture,
        '--opencode-container-timeout-ms', '500',
        '--restore-file', foreignFile,
        '--opencode-reattach-timeout', '300',
      ], { contextId: 'ctx-containers', env })

      try {
        const first = await foreignSvc.request('view')
        const open = await foreignSvc.request('open-file', {
          path: 'notes.txt', line: 1, col: 1, base: 'workspace',
        })

        check(open.ok === true, 'foreign restore blocked editor')
        const settled = await waitUntil(async () => {
          const rv = await foreignSvc.request('view')

          if (!rv.ok)
            return null
          const bv = rv.view.views.find(v => v.id === betaViewId)

          if (bv && bv.external.reattach === 'error' &&
            bv.external.error && /identity|restore reference/i.test(bv.external.error))
            return rv.view
          return null
        }, 'foreign restore container_ref attention', 4000, 15)

        check(settled.domain.attention.some(a => a.kind === 'error' &&
          a.view === betaViewId && /identity|restore reference/i.test(a.message)),
          'foreign restore attention missing: ' +
          JSON.stringify(settled.domain.attention).slice(0, 400))
      }
      finally {
        await closeService(foreignSvc)
      }
    }

    // 5) M8-T6 static fixture adapter coexists with dynamic containers.
    {
      const coexistRoot = Path.join(root, 'coexist')
      const coexistWork = Path.join(coexistRoot, 'work')
      const staticFixture = Path.join(coexistRoot, 'static.events.jsonl')

      Fs.mkdirSync(coexistWork, { recursive: true })
      writeFixture(staticFixture, [
        { type: 'server.connected', data: {} },
        { type: 'session.created', data: {
          sessionID: 'ses_static_existing', title: 'Static Existing', agent: 'build',
        } },
      ])
      const coexistSvc = await openService(coexistWork, [
        '--opencode-fixture', staticFixture,
        '--opencode-supervisor', fakeSup,
        '--opencode-mounts-fixture', mountsFixture,
        '--opencode-container-timeout-ms', '1000',
      ], { contextId: 'ctx-coexist', env })

      try {
        check(coexistSvc.hello.capabilities.includes('code-containers') &&
          coexistSvc.hello.capabilities.includes('code-session'),
          'coexist hello capabilities mismatch')
        const coexistMounts = await coexistSvc.request('code-mounts', { work: '.' })

        check(coexistMounts.ok === true && coexistMounts.create_mode === 'static' &&
          coexistMounts.container === false,
          'static adapter code-mounts create_mode mismatch: ' +
          JSON.stringify(coexistMounts).slice(0, 300))
        const st = await coexistSvc.request('state')
        const staticCreate = await coexistSvc.request('code-session', {
          title: 'Static Created', agent: 'build', base_seq: st.seq,
        })

        check(staticCreate.ok === true && staticCreate.pending === undefined &&
          staticCreate.adapter === 'fake-opencode' &&
          staticCreate.buffer_id === undefined &&
          staticCreate.session_id,
          'static fixture create behavior changed: ' +
          JSON.stringify(staticCreate).slice(0, 400))
        serverGamma.resetCalls()
        const dyn = await coexistSvc.request('code-session', {
          buffer_id: 'gamma-buf', container: true, title: 'Gamma',
          model: 'deepseek-v4.1-flash:1214', provider: 'ollama', variant: 'high',
          base_seq: staticCreate.seq,
        })

        check(dyn.ok === true && dyn.pending === true && dyn.buffer_id === 'gamma-buf' &&
          dyn.model === 'deepseek-v4.1-flash:1214' && dyn.provider === 'ollama' &&
          dyn.variant === 'high',
          'explicit container create with model alongside fixture failed: ' +
          JSON.stringify(dyn).slice(0, 400))
        const pendingGammaSid = dyn.view.views.find(v => v.id === dyn.view_id)
          .external.session_id
        const earlyPrompt = await coexistSvc.request('code-prompt', {
          session: pendingGammaSid, text: 'early gamma prompt',
          base_seq: dyn.seq,
        })

        check(pendingGammaSid.startsWith('pending-') && earlyPrompt.ok === true &&
          earlyPrompt.pending === true && earlyPrompt.action === 'session.queue.pending',
          'early prompt while container pending was not queued: ' +
          JSON.stringify(earlyPrompt).slice(0, 400))
        const earlyView = earlyPrompt.view && earlyPrompt.view.views &&
          earlyPrompt.view.views.find(v => v.id === dyn.view_id)
        check(earlyView && earlyView.external && earlyView.external.status === 'busy' &&
          earlyView.external.prompt && earlyView.external.prompt.active === true &&
          earlyView.external.prompt.last === 'early gamma prompt' &&
          Array.isArray(earlyView.rows) &&
          earlyView.rows.some(row => row.kind === 'user' &&
            row.id === 'pending-prompt' && row.text === 'early gamma prompt') &&
          earlyView.rows.some(row => row.kind === 'user-meta' &&
            row.id === 'pending-prompt:meta' && row.pending === true),
          'early pending prompt did not mark view busy/prompt active and show pending user message immediately: ' +
          JSON.stringify(earlyView && {
            status: earlyView.external && earlyView.external.status,
            prompt: earlyView.external && earlyView.external.prompt,
            rows: earlyView.rows,
          }))
        const gammaAttached = await waitUntil(async () => {
          const rv = await coexistSvc.request('view')

          if (!rv.ok)
            return null
          const gv = rv.view.views.find(v => v.id === dyn.view_id)

          if (gv && gv.external.reattach === 'attached' && gv.external.session_id &&
            gv.external.session_id.startsWith('pending-') == false)
            return rv
          return null
        }, 'gamma attached alongside static fixture', 4000, 15)
        const gammaView = gammaAttached.view.views.find(v => v.id === dyn.view_id)
        const gammaSid = gammaView.external.session_id
        const gammaDomain = gammaAttached.view.domain.sessions.find(x => x.id === gammaSid)
        const gammaModelCall = serverGamma.calls.find(c => c.method === 'POST' &&
          c.path === '/api/session/' + gammaSid + '/model')

        check(gammaView.external.model === 'deepseek-v4.1-flash:1214' &&
          gammaView.external.provider === 'ollama' &&
          gammaView.external.variant === 'high' &&
          gammaView.external.prompt && gammaView.external.prompt.last === 'early gamma prompt' &&
          gammaAttached.view.views.filter(v => v.kind === 'external-stream' &&
            v.external.session_id === gammaSid).length === 1 &&
          gammaDomain && gammaDomain.model === 'deepseek-v4.1-flash:1214' &&
          gammaDomain.provider === 'ollama' && gammaDomain.variant === 'high',
          'container create model selection missing from view/domain: ' +
          JSON.stringify({ ext: gammaView.external, dom: gammaDomain }).slice(0, 500))
        check(serverGamma.calls.some(c => c.method === 'POST' &&
          c.path === '/api/session/' + gammaSid + '/prompt' &&
          c.body && c.body.text === 'early gamma prompt') &&
          gammaModelCall && gammaModelCall.body && gammaModelCall.body.model &&
          gammaModelCall.body.model.id === 'deepseek-v4.1-flash:1214' &&
          gammaModelCall.body.model.providerID === 'ollama' &&
          gammaModelCall.body.model.variant === 'high',
          'container create model switch request mismatch: ' +
          JSON.stringify(serverGamma.calls.filter(c => c.path.includes('/model'))).slice(0, 500))

        serverGamma.resetCalls()
        const stalePrompt = await coexistSvc.request('code-prompt', {
          session: pendingGammaSid, text: 'stale pending prompt',
        })

        check(stalePrompt.ok === true &&
          serverGamma.calls.some(c => c.method === 'POST' &&
            c.path === '/api/session/' + gammaSid + '/prompt' &&
            c.body && c.body.text === 'stale pending prompt'),
          'stale pending session target did not resolve to attached view: ' +
          JSON.stringify(stalePrompt).slice(0, 400))

        serverGamma.resetCalls()
        const gammaPrompt = await coexistSvc.request('code-prompt', {
          session: gammaSid, text: 'gamma prompt',
        })

        check(gammaPrompt.ok === true && gammaPrompt.adapter_id === dyn.adapter_id &&
          serverGamma.calls.some(c => c.path.endsWith('/prompt')),
          'gamma prompt routing failed alongside fixture')
        const staticPrompt = await coexistSvc.request('code-prompt', {
          session: 'ses_static_existing', text: 'static prompt',
        })

        check(staticPrompt.ok === true && staticPrompt.adapter === 'fake-opencode' &&
          (staticPrompt.adapter_id === undefined || staticPrompt.adapter_id === 'default'),
          'static prompt routing failed alongside container: ' +
          JSON.stringify(staticPrompt).slice(0, 300))
        const collide = await coexistSvc.request('code-session', {
          buffer_id: 'gamma-buf', container: true, title: 'Dup Gamma',
        })

        check(collide.ok === false && collide.code === 'invalid_request',
          'duplicate gamma buffer not refused')
      }
      finally {
        await closeService(coexistSvc)
      }
    }

    // Final cross-surface secret/sentinel scan over every captured line/stderr.
    const allOutput = (svc && svc.s ? svc.s.raw.join('\n') + svc.s.stderr : '')
    assertNoSecrets(allOutput, secrets, 'service output')
    console.log('per-buffer-container-check: PASS all per-buffer container + mount selection checks')
  }
  finally {
    if (svc && svc.s) {
      if (svc.s.exited == null)
        svc.s.kill()
      await svc.s.exitPromise.catch(() => {})
    }
    await serverAlpha.close().catch(() => {})
    await serverBeta.close().catch(() => {})
    await serverGamma.close().catch(() => {})
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('per-buffer-container-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
