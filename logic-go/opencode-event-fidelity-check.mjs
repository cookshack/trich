#!/usr/bin/env node

// M6-T16/M6-T24/M7-T7 opencode adapter event fidelity check.
// Covers info-only session.updated/session.renamed lookup + title/id
// precedence and duplicate stability, question.v2 and form.created option value
// preservation (explicit/missing/empty fallback to label) with
// label/description/custom/multiple, duplicate form.created no-op, form and
// question answer payload shape, reattach attached timing at __reattach.done
// replay completion (plus error/timeout paths), live+restored permission safe
// metadata sanitizer roundtrip/duplicate callID behavior/secret non-leak,
// mock HTTP/SSE delayed discovery, ordered history completion, degraded
// per-session SSE fallback, timeout/partial-discovery errors with late live
// recovery only for the reachable session, read-only denial/no mutation, and
// canonical .state/.frame stability. Stdlib
// Node only; accepts the service binary path.

import { spawn, spawnSync } from './test-spawn.mjs'
import { deepStrictEqual } from 'node:assert/strict'
import Fs from 'node:fs'
import Http from 'node:http'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] ||
  Path.join(logicDir, '.build', 'trich-service'))
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const contextId = 'ctx-event-fidelity'

const SECRET_VALUES = [
  'FID_SECRET_TOKEN', 'FID_SECRET_VAL', 'FID_SECRET_PASS', 'FID_SECRET_URL',
  'FID_SECRET_BEARER', 'FID_SECRET_NESTED', 'FID_SECRET_CALL',
]

const FIXTURE_EVENTS = [
  {
    type: 'session.created',
    data: { sessionID: 'ses_main', title: 'Main Draft', agent: 'build' },
    created: 100,
  },
  {
    type: 'session.created',
    data: { sessionID: 'ses_other', title: 'Other Draft', agent: 'plan' },
    created: 101,
  },
  // info-only update (no top-level sessionID/title): must update existing
  // ses_main, not create an empty-session view.
  {
    type: 'session.updated',
    data: { info: { id: 'ses_main', title: 'Main Info' } },
    created: 102,
  },
  // exact duplicate must be stable.
  {
    type: 'session.updated',
    data: { info: { id: 'ses_main', title: 'Main Info' } },
    created: 103,
  },
  // info-only rename.
  {
    type: 'session.renamed',
    data: { info: { id: 'ses_main', title: 'Main Renamed' } },
    created: 104,
  },
  // top-level sessionID/title win over info.id/info.title.
  {
    type: 'session.updated',
    data: {
      sessionID: 'ses_main', title: 'Main Top',
      info: { id: 'ses_other', title: 'Ignored Title' },
    },
    created: 105,
  },
  {
    type: 'session.updated',
    data: { sessionID: 'ses_other', title: 'Other Top' },
    created: 106,
  },
  { type: 'session.execution.started', data: { sessionID: 'ses_main' }, created: 110 },
  {
    type: 'session.text.ended',
    data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', ordinal: 0,
      text: 'Main fidelity text',
    },
    created: 111,
  },
  {
    type: 'session.tool.called',
    data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_fidelity',
      name: 'read', input: { filePath: 'alpha.go', line: 3 },
      metadata: { callID: 'call_shared' },
    },
    created: 112,
  },
  {
    type: 'session.tool.success',
    data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_fidelity',
      name: 'read', content: [ { type: 'text', text: 'alpha ok' } ],
      metadata: { filePath: 'alpha.go', line: 3 },
    },
    created: 113,
  },
  {
    type: 'session.text.ended',
    data: {
      sessionID: 'ses_other', assistantMessageID: 'msg_other', ordinal: 0,
      text: 'Other fidelity text',
    },
    created: 114,
  },
  {
    type: 'permission.v2.asked',
    data: {
      id: 'perm_1', sessionID: 'ses_main', action: 'edit',
      resources: [ 'alpha.go' ], save: [ 'always' ],
      metadata: {
        path: 'alpha.go', line: 3, label: 'Edit alpha',
        callID: 'call_shared',
        token: 'FID_SECRET_TOKEN', secret: 'FID_SECRET_VAL',
        password: 'FID_SECRET_PASS',
        url: 'https://user:FID_SECRET_URL@example.invalid/x',
        bearer: 'Bearer FID_SECRET_BEARER',
        nested: { ok: 'keep', token: 'FID_SECRET_NESTED' },
      },
    },
    created: 120,
  },
  // Same callID on a second permission id: both stay pending (keyed by id);
  // metadata.callID duplicates top-level call_id and is stripped on restore.
  {
    type: 'permission.v2.asked',
    data: {
      id: 'perm_2', sessionID: 'ses_main', action: 'bash',
      resources: [ 'go test ./...' ], metadata: { callID: 'call_shared' },
    },
    created: 121,
  },
  // Unsafe URL-like callID must not leak through call_id or metadata.
  {
    type: 'permission.v2.asked',
    data: {
      id: 'perm_badcall', sessionID: 'ses_main', action: 'read',
      resources: [ 'beta.txt' ],
      metadata: {
        callID: 'https://user:FID_SECRET_CALL@example.invalid/x',
        path: 'beta.txt',
      },
    },
    created: 122,
  },
  {
    type: 'question.v2.asked',
    data: {
      id: 'q_fidelity', sessionID: 'ses_main',
      questions: [
        {
          header: 'Choice', question: 'Pick one or more?',
          custom: true, multiple: true,
          options: [
            { value: 'v1', label: 'One', description: 'First option' },
            { label: 'Two', description: 'Fallback value' },
          ],
        },
        { header: 'Note', question: 'Add a note?', custom: true },
      ],
    },
    created: 130,
  },
  {
    type: 'form.created',
    data: {
      sessionID: 'ses_main',
      form: {
        id: 'form_fidelity', sessionID: 'ses_main', title: 'Choose scope',
        fields: [
          {
            key: 'scope', title: 'Scope', description: 'Which scope?',
            type: 'multiselect', custom: true,
            options: [
              { value: 'all', label: 'All', description: 'Both' },
              { value: 'one', label: 'One' },
              { label: 'Fallback', description: 'Missing value' },
              { value: '', label: 'Empty', description: 'Empty value' },
            ],
          },
          { key: 'comment', title: 'Comment', description: 'Note', type: 'string' },
        ],
      },
    },
    created: 131,
  },
  // Duplicate form id must be a no-op and keep the first translation intact.
  {
    type: 'form.created',
    data: {
      sessionID: 'ses_main',
      form: {
        id: 'form_fidelity', sessionID: 'ses_main', title: 'Duplicate ignored',
        fields: [
          {
            key: 'scope', title: 'Changed', description: 'Changed',
            type: 'string', options: [
              { value: 'changed', label: 'Changed' },
            ],
          },
        ],
      },
    },
    created: 132,
  },
]

const EXPECTED_QUESTION = {
  id: 'q_fidelity',
  title: 'Choice',
  fields: [
    {
      key: 'Choice', header: 'Choice', question: 'Pick one or more?',
      custom: true, multiple: true,
      options: [
        { value: 'v1', label: 'One', description: 'First option' },
        { value: 'Two', label: 'Two', description: 'Fallback value' },
      ],
    },
    {
      key: 'Note', header: 'Note', question: 'Add a note?', custom: true,
    },
  ],
  session_id: 'ses_main',
}

const EXPECTED_FORM = {
  id: 'form_fidelity',
  title: 'Choose scope',
  fields: [
    {
      key: 'scope', header: 'Scope', question: 'Which scope?',
      custom: true, multiple: true,
      options: [
        { value: 'all', label: 'All', description: 'Both' },
        { value: 'one', label: 'One' },
        { value: 'Fallback', label: 'Fallback', description: 'Missing value' },
        { value: 'Empty', label: 'Empty', description: 'Empty value' },
      ],
    },
    {
      key: 'comment', header: 'Comment', question: 'Note',
    },
  ],
  session_id: 'ses_main',
}

const EXPECTED_PERMISSIONS = [
  {
    id: 'perm_1', action: 'edit', resources: [ 'alpha.go' ],
    save: [ 'always' ], call_id: 'call_shared',
    metadata: {
      path: 'alpha.go', line: 3, label: 'Edit alpha',
      callID: 'call_shared', nested: { ok: 'keep' },
    },
  },
  {
    id: 'perm_2', action: 'bash', resources: [ 'go test ./...' ],
    call_id: 'call_shared', metadata: { callID: 'call_shared' },
  },
  {
    id: 'perm_badcall', action: 'read', resources: [ 'beta.txt' ],
    metadata: { path: 'beta.txt' },
  },
]

const SAFE_RESTORED_PERMISSIONS = [
  {
    id: 'perm_1', action: 'edit', resources: [ 'alpha.go' ],
    save: [ 'always' ], call_id: 'call_shared',
    metadata: {
      path: 'alpha.go', line: 3, label: 'Edit alpha', nested: { ok: 'keep' },
    },
  },
  {
    id: 'perm_2', action: 'bash', resources: [ 'go test ./...' ],
    call_id: 'call_shared',
  },
  {
    id: 'perm_badcall', action: 'read', resources: [ 'beta.txt' ],
    metadata: { path: 'beta.txt' },
  },
]

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function expectEqual(actual, expected, label) {
  try {
    deepStrictEqual(actual, expected)
  }
  catch (err) {
    fail(label + ': ' + err.message)
  }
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

function clone(v) {
  return JSON.parse(JSON.stringify(v))
}

function assertNoSecrets(text, secrets, label) {
  for (const secret of secrets) {
    if (!secret)
      continue
    check(!text.includes(secret), label + ' leaked secret/token ' + secret)
  }
}

function findView(view, sessionId) {
  check(view && Array.isArray(view.views), 'view.views missing')
  const found = view.views.find(v => v.kind === 'external-stream' &&
    v.external && v.external.session_id === sessionId)

  check(found, 'missing external view for ' + sessionId)
  return found
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'alpha.go'), 'package alpha\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'beta.txt'), 'beta\n', 'utf8')
}

function snapshotTree(root) {
  const out = {}

  function walk(rel) {
    const dir = rel ? Path.join(root, rel) : root

    for (const name of Fs.readdirSync(dir).sort()) {
      const relPath = rel ? rel + '/' + name : name
      const full = Path.join(root, relPath)
      const st = Fs.lstatSync(full)

      if (st.isDirectory()) {
        out[ relPath ] = { kind: 'dir' }
        walk(relPath)
      }
      else {
        out[ relPath ] = {
          kind: 'file', mode: st.mode & 0o777,
          content: Fs.readFileSync(full, 'utf8'),
        }
      }
    }
  }
  walk('')
  return out
}

class ServiceProc {
  constructor(args, env) {
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    const spawnEnv = env ? { ...Process.env, ...env } : Process.env
    this.proc = spawn(binary, args, { env: spawnEnv, stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.proc.stdout.setEncoding('utf8')
    this.proc.stderr.setEncoding('utf8')
    this.proc.stdout.on('data', d => { this.stdout += d })
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.proc.kill(signal)
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    const timer = setTimeout(() => {
      if (this.exitInfo == null)
        this.proc.kill('SIGKILL')
    }, timeoutMs)
    const r = await this.exitPromise

    clearTimeout(timer)
    return r
  }
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.events = []
    this.waiters = []
    this.buffer = ''
    this.fatal = null
    this.closed = false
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
        if (raw.trim() == '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON socket line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        if (value && value.type === 'event')
          this.events.push(value)
        else
          this.lines.push(value)
        this.wake()
      }
    })
    this.socket.on('error', err => {
      if (this.fatal == null)
        this.fatal = err
      this.wake()
    })
    this.socket.on('close', () => {
      this.closed = true
      this.wake()
    })
    this.closePromise = new Promise(resolve => {
      this.socket.on('close', resolve)
    })
  }

  async connect() {
    await this.connectPromise
    return this
  }

  wake() {
    for (const w of this.waiters.slice()) {
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(this.waiters.indexOf(w), 1)
        clearTimeout(w.timer)
        w.resolve(line)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(this.waiters.indexOf(w), 1)
        clearTimeout(w.timer)
        w.reject(this.fatal)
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
      const w = { pred, rejectFatal: true, resolve, reject }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc + '; closed=' + this.closed))
      }, timeoutMs)

      w.timer = timer
      this.waiters.push(w)
    })
  }

  send(obj) {
    this.socket.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    return await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs)
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

function makeRequester(client) {
  let counter = 0

  return async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await client.request({ v: 1, id, op, ...fields })
  }
}

async function startService(opts) {
  Fs.mkdirSync(opts.runtimeDir, { recursive: true, mode: 0o700 })
  Fs.chmodSync(opts.runtimeDir, 0o700)
  const role = opts.role || 'command'
  const args = [
    '--service', 'socket', '--runtime-dir', opts.runtimeDir,
    '--work', opts.work, '--context-id', contextId, '--role', role,
    '--subscribe-queue', '64', '--response-queue', '64',
    '--dir-watch-interval', '0',
  ]

  if (opts.opencodeUrl)
    args.push('--opencode-url', opts.opencodeUrl)
  else
    args.push('--opencode-fixture', opts.fixture)
  if (opts.opencodeTokenEnv)
    args.push('--opencode-token-env', opts.opencodeTokenEnv)
  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  const svc = new ServiceProc(args, opts.env)
  const socketPath = Path.join(opts.runtimeDir, 'context.sock')
  const tokenPath = Path.join(opts.runtimeDir, 'token')

  try {
    await waitUntil(() => {
      if (svc.exitInfo)
        fail('service exited early code=' + svc.exitInfo.code +
          ' stderr=' + svc.stderr.trim())
      return Fs.existsSync(socketPath) && Fs.existsSync(tokenPath)
    }, 'service socket/token', 5000, 5)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw err
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  const client = new SocketClient(socketPath)

  try {
    await client.connect()
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw err
  }
  const rq = makeRequester(client)
  const hello = await rq('hello', {
    protocol: 'trich-context', protocol_version: 1, role, token,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return {
    svc, client, rq, hello, token, socketPath, tokenPath,
    runtimeDir: opts.runtimeDir, work: opts.work, restoreFile: opts.restoreFile,
  }
}

async function quitService(handle, label, secrets) {
  const q = await handle.rq('quit')

  check(q.ok === true && q.quitting === true, label + ' quit failed: ' +
    JSON.stringify(q).slice(0, 200))
  const exit = await handle.svc.waitExit()

  check(exit.code === 0, label + ' quit exit code=' + exit.code +
    ' stderr=' + handle.svc.stderr.trim())
  check(!Fs.existsSync(handle.socketPath) && !Fs.existsSync(handle.tokenPath),
    label + ' socket/token not cleaned on quit')
  assertNoSecrets(handle.svc.stdout + handle.svc.stderr,
    [ handle.token, ...secrets ], label + ' logs')
  await handle.client.close()
}

async function terminateService(handle, label, secrets) {
  handle.svc.kill('SIGTERM')
  const exit = await handle.svc.waitExit()

  check(exit.code === 0, label + ' SIGTERM exit code=' + exit.code +
    ' stderr=' + handle.svc.stderr.trim())
  check(!Fs.existsSync(handle.socketPath) && !Fs.existsSync(handle.tokenPath),
    label + ' socket/token not cleaned on SIGTERM')
  assertNoSecrets(handle.svc.stdout + handle.svc.stderr,
    [ handle.token, ...secrets ], label + ' logs')
  await handle.client.close()
}

async function killService(handle) {
  if (!handle)
    return
  try { await handle.client.close() } catch {}
  if (handle.svc.exitInfo == null) {
    handle.svc.kill('SIGKILL')
    await handle.svc.waitExit().catch(() => {})
  }
}

function makeGate() {
  let release
  const promise = new Promise(resolve => { release = resolve })

  return { promise, release }
}

function startFidelityMock(opts = {}) {
  const expectedAuth = opts.auth || ''
  const sessions = opts.sessions || {}
  const histories = opts.histories || {}
  const records = []
  const sockets = new Set()
  const gates = { session: null, history: null, loads: null }
  let sseRes = null
  let sseConnected = false
  let promptFailureBody = null

  function statusFor(kind, sid) {
    const v = opts[ kind + 'Status' ]

    if (typeof v === 'function')
      return v(sid) || 0
    return v || 0
  }

  const server = Http.createServer((req, res) => {
    const u = new URL(req.url, 'http://127.0.0.1')
    let raw = ''

    req.setEncoding('utf8')
    req.on('data', d => { raw += d })
    req.on('end', () => {
      handle().catch(err => {
        try {
          if (!res.headersSent)
            res.writeHead(500, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: String(err && err.message || err) }))
        }
        catch {}
      })
    })

    async function handle() {
      let body = null

      try { body = raw ? JSON.parse(raw) : null } catch {}
      const rec = {
        at: Date.now(), method: req.method, path: u.pathname,
        query: u.search, auth: req.headers.authorization || '', body,
      }

      if (opts.responseDelayMs && u.pathname !== '/api/event') {
        const delay = typeof opts.responseDelayMs === 'function'
          ? opts.responseDelayMs(u.pathname)
          : opts.responseDelayMs
        if (delay > 0)
          await new Promise(resolve => setTimeout(resolve, delay))
      }
      records.push(rec)
      if (expectedAuth && rec.auth !== expectedAuth) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({
          _tag: 'UnauthorizedError', message: 'Authentication required',
        }))
        return
      }
      const p = u.pathname
      const parts = p.split('/').filter(Boolean)

      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        sseRes = res
        sseConnected = true
        res.on('close', () => {
          if (sseRes === res) {
            sseRes = null
            sseConnected = false
          }
        })
        res.write('data: ' + JSON.stringify({
          type: 'server.connected', data: {},
        }) + '\n\n')
        return
      }
      if (parts[ 0 ] !== 'api' || parts[ 1 ] !== 'session') {
        res.writeHead(404, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ error: 'not found', path: p }))
        return
      }
      if (parts.length === 2 && req.method === 'GET') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: Object.values(sessions) }))
        return
      }
      if (parts.length === 3 && req.method === 'GET') {
        const sid = decodeURIComponent(parts[ 2 ])

        if (gates.session)
          await gates.session
        const status = statusFor('session', sid)

        if (status >= 400) {
          res.writeHead(status, { 'content-type': 'application/json' })
          res.end(JSON.stringify({
            error: 'session discovery failed', session: sid,
            secret: opts.echoSecret || '',
          }))
          return
        }
        const s = sessions[ sid ]

        if (!s) {
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'session not found' }))
          return
        }
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: s }))
        return
      }
      if (parts.length === 4 && req.method === 'GET') {
        const sid = decodeURIComponent(parts[ 2 ])
        const leaf = parts[ 3 ]

        if (leaf === 'message') {
          if (gates.history)
            await gates.history
          const status = statusFor('history', sid)

          if (status >= 400) {
            res.writeHead(status, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'history failed', session: sid }))
            return
          }
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: histories[ sid ] || [] }))
          return
        }
        if (leaf === 'permission' || leaf === 'form' || leaf === 'question') {
          if (gates.loads)
            await gates.loads
          const status = statusFor('loads', sid)

          if (status >= 400) {
            res.writeHead(status, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: leaf + ' failed', session: sid }))
            return
          }
          const key = leaf === 'permission' ? 'permissions'
            : leaf === 'form' ? 'forms' : 'questions'
          const extra = (opts[ key ] && opts[ key ][ sid ]) || []

          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: extra }))
          return
        }
      }
      if (parts.length === 4 && req.method === 'POST' && parts[ 3 ] === 'prompt') {
        if (promptFailureBody != null) {
          res.writeHead(500, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: promptFailureBody }))
          return
        }
        const sid = decodeURIComponent(parts[ 2 ])

        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: { id: 'mock_msg_1', sessionID: sid } }))
        return
      }
      res.writeHead(404, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ error: 'not found', path: p }))
    }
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
    records,
    get sseConnected() { return sseConnected },
    setGate(name, promise) {
      check(Object.prototype.hasOwnProperty.call(gates, name),
        'unknown mock gate: ' + name)
      gates[ name ] = promise
    },
    setPromptFailureBody(text) { promptFailureBody = text },
    broadcast(ev) {
      check(sseRes != null, 'mock SSE not connected')
      sseRes.write('data: ' + JSON.stringify(ev) + '\n\n')
    },
    async close() {
      if (sseRes) {
        try { sseRes.destroy() } catch {}
        sseRes = null
      }
      for (const s of sockets)
        s.destroy()
      await new Promise(resolve => server.close(resolve))
    },
  }
}

const MOCK_HISTORY_MAIN = [
  { id: 'm_c', type: 'synthetic', sessionID: 'ses_main',
    time: { created: 3000 }, text: 'mock third', description: 'third' },
  { id: 'm_a', type: 'synthetic', sessionID: 'ses_main',
    time: { created: 1000 }, text: 'mock first', description: 'first' },
  { id: 'm_b', type: 'user', sessionID: 'ses_main',
    time: { created: 2000 }, payload: { text: 'mock second' } },
  { id: 'm_tie_b', type: 'synthetic', sessionID: 'ses_main',
    time: { created: 4000 }, text: 'tie b', description: 'b' },
  { id: 'm_tie_a', type: 'synthetic', sessionID: 'ses_main',
    time: { created: 4000 }, text: 'tie a', description: 'a' },
]

const MOCK_HISTORY_OTHER = [
  { id: 'm_other', type: 'synthetic', sessionID: 'ses_other',
    time: { created: 1500 }, text: 'mock other', description: 'other' },
]

function mockAuthSecrets(password) {
  const rawPair = 'opencode:' + password
  const authB64 = Buffer.from(rawPair).toString('base64')
  const authHeader = 'Basic ' + authB64

  return { rawPair, authB64, authHeader,
    secrets: [ password, rawPair, authB64, authHeader ] }
}

async function testMockHTTPReattach(root, work, restoreFile, baseline, secrets, savedBytes) {
  const caseRoot = Path.join(root, 'mock-http-reattach')
  const runtime = Path.join(caseRoot, 'runtime')
  const password = 'FID_MOCK_HTTP_PASS_7331'
  const auth = mockAuthSecrets(password)
  const mock = startFidelityMock({
    auth: auth.authHeader,
    sessions: {
      ses_main: { id: 'ses_main', title: 'Main Top', agent: 'build' },
      ses_other: { id: 'ses_other', title: 'Other Top', agent: 'plan' },
    },
    histories: { ses_main: MOCK_HISTORY_MAIN, ses_other: MOCK_HISTORY_OTHER },
  })
  const port = await mock.ready
  const sessionGate = makeGate()
  const loadsGate = makeGate()

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  mock.setGate('session', sessionGate.promise)
  mock.setGate('loads', loadsGate.promise)
  let svc

  try {
    svc = await startService({
      work, runtimeDir: runtime, role: 'command',
      opencodeUrl: 'http://127.0.0.1:' + port,
      opencodeTokenEnv: 'FID_MOCK_AUTH',
      env: { FID_MOCK_AUTH: auth.rawPair },
      restoreFile, reattachDelayMs: 30, reattachTimeoutMs: 3000,
    })
    secrets.push(svc.token, ...auth.secrets)
    const first = await svc.rq('view')

    check(findView(first.view, 'ses_main').external.reattach === 'pending' &&
      findView(first.view, 'ses_other').external.reattach === 'pending' &&
      findView(first.view, 'ses_main').external.parts.length === 0 &&
      findView(first.view, 'ses_other').external.parts.length === 0,
      'mock HTTP first frame should be pending without parts')

    await waitUntil(() => mock.records.some(r => r.method === 'GET' &&
      r.path === '/api/session/ses_main'), 'delayed discovery request', 3000, 5)
    await sleep(60)
    const held = await svc.rq('view')

    check(findView(held.view, 'ses_main').external.reattach === 'pending' &&
      findView(held.view, 'ses_other').external.reattach === 'pending',
      'mock HTTP view attached during delayed discovery')
    check(!mock.records.some(r => r.path === '/api/event'),
      'mock HTTP SSE started before discovery replay completed')

    sessionGate.release()
    await waitUntil(() => mock.records.some(r => r.method === 'GET' &&
      r.path === '/api/session/ses_main/permission'), 'held replay loads', 3000, 5)
    const replayView = await waitUntil(async () => {
      const rv = await svc.rq('view')

      return findView(rv.view, 'ses_main').external.parts.length >= 5 ? rv.view : null
    }, 'ordered history parts while pending', 3000, 5)
    const replayMain = findView(replayView, 'ses_main')

    check(replayMain.external.reattach === 'pending' &&
      findView(replayView, 'ses_other').external.reattach === 'pending',
      'mock HTTP view attached before history/permissions replay completed')
    expectEqual(replayMain.external.parts.map(p => p.id), [
      'm_a', 'm_b', 'm_c', 'm_tie_a', 'm_tie_b',
    ], 'mock HTTP history ordering')
    expectEqual(replayMain.external.parts.map(p => p.text), [
      'mock first', 'mock second', 'mock third', 'tie a', 'tie b',
    ], 'mock HTTP history text ordering')
    check(!mock.records.some(r => r.path === '/api/event'),
      'mock HTTP SSE started before replay loads returned')

    loadsGate.release()
    const attached = await waitUntil(async () => {
      const rv = await svc.rq('view')

      if (findView(rv.view, 'ses_main').external.reattach === 'attached' &&
          findView(rv.view, 'ses_other').external.reattach === 'attached')
        return rv.view
      return null
    }, 'mock HTTP replay attach', 4000, 10)
    const attachedMain = findView(attached, 'ses_main')
    const attachedOther = findView(attached, 'ses_other')

    expectEqual(attachedMain.external.parts.map(p => p.id), [
      'm_a', 'm_b', 'm_c', 'm_tie_a', 'm_tie_b',
    ], 'mock HTTP attached history ordering')
    check(attachedOther.external.parts.length === 1 &&
      attachedOther.external.parts[ 0 ].text === 'mock other',
      'mock HTTP other session history missing: ' +
      JSON.stringify(attachedOther.external.parts))
    for (const sid of [ 'ses_main', 'ses_other' ]) {
      const hist = mock.records.filter(r => r.method === 'GET' &&
        r.path === '/api/session/' + sid + '/message')

      check(hist.length === 1 &&
        hist[ 0 ].query.includes('limit=200') &&
        hist[ 0 ].query.includes('order=asc'),
        'mock HTTP history request order/limit mismatch: ' +
        JSON.stringify(hist.map(r => r.query)))
      const sess = mock.records.filter(r => r.method === 'GET' &&
        r.path === '/api/session/' + sid)

      check(sess.length === 1,
        'mock HTTP session discovery duplicate for ' + sid + ': ' + sess.length)
    }
    check(mock.records.every(r => r.auth === auth.authHeader),
      'mock HTTP request missing expected auth header')
    await waitUntil(() => mock.sseConnected, 'mock HTTP SSE after attach', 3000, 10)

    mock.setPromptFailureBody('denied password=' + password +
      ' auth=' + auth.authHeader + ' b64=' + auth.authB64)
    const cur = await svc.rq('view')
    const beforeFail = await svc.rq('state')
    const failed = await svc.rq('code-prompt', {
      session: 'ses_main', text: 'mock redaction', base_seq: cur.seq,
    })

    check(failed.ok === false && failed.code === 'adapter_error' &&
      typeof failed.error === 'string' &&
      failed.error.includes('HTTP 500') &&
      failed.error.includes('[redacted]'),
      'mock HTTP secret redaction mismatch: ' +
      JSON.stringify(failed).slice(0, 400))
    assertNoSecrets(JSON.stringify(failed), auth.secrets,
      'mock HTTP redacted adapter error')
    const afterFail = await svc.rq('state')

    check(afterFail.seq === beforeFail.seq &&
      afterFail.state === beforeFail.state &&
      afterFail.frame === beforeFail.frame,
      'mock HTTP failed prompt mutated canonical state/frame/seq')
    const state = await svc.rq('state')

    expectEqual(state.state, baseline.state,
      'mock HTTP reattach changed canonical .state')
    expectEqual(state.frame, baseline.frame,
      'mock HTTP reattach changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'mock HTTP reattach mutated restore file')
    assertNoSecrets(JSON.stringify(attached) + state.state + state.frame,
      secrets, 'mock HTTP reattach view/state/frame')
    const h = svc

    svc = null
    await quitService(h, 'mock-http-reattach', secrets)
    console.log('opencode-event-fidelity-check: PASS mock HTTP delayed discovery + ordered history replay settle')
  }
  finally {
    await killService(svc)
    await mock.close()
  }
}

async function testMockHTTPProgressResetsTimeout(root, work, restoreFile, baseline, secrets, savedBytes) {
  const caseRoot = Path.join(root, 'mock-http-progress-timeout')
  const runtime = Path.join(caseRoot, 'runtime')
  const password = 'FID_MOCK_PROGRESS_PASS_5521'
  const auth = mockAuthSecrets(password)
  const mock = startFidelityMock({
    auth: auth.authHeader,
    sessions: {
      ses_main: { id: 'ses_main', title: 'Main Top', agent: 'build' },
      ses_other: { id: 'ses_other', title: 'Other Top', agent: 'plan' },
    },
    histories: { ses_main: MOCK_HISTORY_MAIN, ses_other: MOCK_HISTORY_OTHER },
    responseDelayMs: 55,
  })
  const port = await mock.ready

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  let svc

  try {
    // Each request finishes well under the 220ms timeout, but replaying both
    // sessions serially takes well over it. Progress resets the inactivity
    // watchdog so restored views stay pending and never show a false
    // "container unreachable" timeout error.
    svc = await startService({
      work, runtimeDir: runtime, role: 'command',
      opencodeUrl: 'http://127.0.0.1:' + port,
      opencodeTokenEnv: 'FID_MOCK_AUTH',
      env: { FID_MOCK_AUTH: auth.rawPair },
      restoreFile, reattachDelayMs: 0, reattachTimeoutMs: 220,
    })
    secrets.push(svc.token, ...auth.secrets)
    const first = await svc.rq('view')

    check(findView(first.view, 'ses_main').external.reattach === 'pending' &&
      findView(first.view, 'ses_other').external.reattach === 'pending',
      'progress-timeout first frame should be pending')
    let sawError = false
    const attached = await waitUntil(async () => {
      const rv = await svc.rq('view')
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      if (m.external.reattach === 'error' || o.external.reattach === 'error')
        sawError = true
      if (m.external.reattach === 'attached' && o.external.reattach === 'attached')
        return rv.view
      return null
    }, 'mock HTTP progress-reset attach', 4000, 10)
    const attachedMain = findView(attached, 'ses_main')
    const attachedOther = findView(attached, 'ses_other')

    check(!sawError, 'progress-timeout showed false reattach error during replay')
    check(attachedMain.external.error === undefined ||
      attachedMain.external.error === '',
      'progress-timeout main error after attach')
    check(attachedOther.external.error === undefined ||
      attachedOther.external.error === '',
      'progress-timeout other error after attach')
    check(attachedMain.external.parts.some(p => p.text === 'mock first') &&
      attachedOther.external.parts.some(p => p.text === 'mock other'),
      'progress-timeout replay missing settled history parts')
    const state = await svc.rq('state')

    expectEqual(state.state, baseline.state,
      'progress-timeout changed canonical .state')
    expectEqual(state.frame, baseline.frame,
      'progress-timeout changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'progress-timeout mutated restore file')
    assertNoSecrets(JSON.stringify(attached) + state.state + state.frame,
      secrets, 'progress-timeout view/state/frame')
    const h = svc

    svc = null
    await quitService(h, 'mock-http-progress-timeout', secrets)
    console.log('opencode-event-fidelity-check: PASS reattach timeout resets on replay progress')
  }
  finally {
    await killService(svc)
    await mock.close()
  }
}

async function testMockHTTPDegraded(root, work, restoreFile, baseline, secrets, savedBytes) {
  const caseRoot = Path.join(root, 'mock-http-degraded')
  const runtime = Path.join(caseRoot, 'runtime')
  const password = 'FID_MOCK_DEGRADED_PASS_9187'
  const auth = mockAuthSecrets(password)
  const mock = startFidelityMock({
    auth: auth.authHeader,
    sessions: {
      ses_main: { id: 'ses_main', title: 'Main Top', agent: 'build' },
      ses_other: { id: 'ses_other', title: 'Other Top', agent: 'plan' },
    },
    sessionStatus: 500,
    echoSecret: password,
  })
  const port = await mock.ready

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  let svc

  try {
    svc = await startService({
      work, runtimeDir: runtime, role: 'command',
      opencodeUrl: 'http://127.0.0.1:' + port,
      opencodeTokenEnv: 'FID_MOCK_AUTH',
      env: { FID_MOCK_AUTH: auth.rawPair },
      restoreFile, reattachDelayMs: 20, reattachTimeoutMs: 2000,
    })
    secrets.push(svc.token, ...auth.secrets)
    const first = await svc.rq('view')

    check(findView(first.view, 'ses_main').external.reattach === 'pending' &&
      findView(first.view, 'ses_other').external.reattach === 'pending',
      'degraded SSE fallback first frame should be pending')
    await waitUntil(() => mock.sseConnected &&
      mock.records.filter(r => r.method === 'GET' &&
        r.path.startsWith('/api/session/ses_')).length >= 2,
      'degraded SSE connect after failed discovery', 3000, 10)

    // Unrelated live events must not settle pending restored views.
    mock.broadcast({ type: 'server.connected', data: {} })
    mock.broadcast({ type: 'live.unrelated', data: { sessionID: 'ses_unrelated' } })
    await sleep(150)
    const unrelated = await svc.rq('view')

    check(findView(unrelated.view, 'ses_main').external.reattach === 'pending' &&
      findView(unrelated.view, 'ses_other').external.reattach === 'pending',
      'degraded SSE fallback attached on unrelated live event: ' +
      JSON.stringify({
        main: findView(unrelated.view, 'ses_main').external.reattach,
        other: findView(unrelated.view, 'ses_other').external.reattach,
      }))

    // A live event for one restored session settles only that session.
    mock.broadcast({ type: 'session.text.ended', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_live_main',
      ordinal: 0, text: 'live main',
    } })
    await waitUntil(async () => {
      const rv = await svc.rq('view')
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      return m.external.reattach === 'attached' &&
        m.external.parts.some(p => p.text === 'live main') &&
        o.external.reattach === 'pending'
    }, 'degraded single restored session settle', 3000, 10)

    mock.broadcast({ type: 'session.text.ended', data: {
      sessionID: 'ses_other', assistantMessageID: 'msg_live_other',
      ordinal: 0, text: 'live other',
    } })
    const done = await waitUntil(async () => {
      const rv = await svc.rq('view')
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      if (m.external.reattach === 'attached' &&
          o.external.reattach === 'attached' &&
          o.external.parts.some(p => p.text === 'live other'))
        return rv.view
      return null
    }, 'degraded remaining restored session settle', 3000, 10)
    const state = await svc.rq('state')

    expectEqual(state.state, baseline.state,
      'degraded SSE reattach changed canonical .state')
    expectEqual(state.frame, baseline.frame,
      'degraded SSE reattach changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'degraded SSE reattach mutated restore file')
    assertNoSecrets(JSON.stringify(done) + state.state + state.frame,
      secrets, 'degraded SSE reattach view/state/frame')
    const h = svc

    svc = null
    await quitService(h, 'mock-http-degraded', secrets)
    console.log('opencode-event-fidelity-check: PASS degraded SSE fallback waits for per-session live event')
  }
  finally {
    await killService(svc)
    await mock.close()
  }
}

async function testMockHTTPTimeoutError(root, work, restoreFile, baseline, secrets, savedBytes) {
  const caseRoot = Path.join(root, 'mock-http-timeout')
  const runtime = Path.join(caseRoot, 'runtime')
  const password = 'FID_MOCK_TIMEOUT_PASS_5524'
  const auth = mockAuthSecrets(password)
  const mock = startFidelityMock({
    auth: auth.authHeader,
    sessions: {
      ses_main: { id: 'ses_main', title: 'Main Top', agent: 'build' },
      ses_other: { id: 'ses_other', title: 'Other Top', agent: 'plan' },
    },
    sessionStatus: 500,
    echoSecret: password,
  })
  const port = await mock.ready

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  let svc

  try {
    svc = await startService({
      work, runtimeDir: runtime, role: 'command',
      opencodeUrl: 'http://127.0.0.1:' + port,
      opencodeTokenEnv: 'FID_MOCK_AUTH',
      env: { FID_MOCK_AUTH: auth.rawPair },
      restoreFile, reattachDelayMs: 10, reattachTimeoutMs: 300,
    })
    secrets.push(svc.token, ...auth.secrets)
    const first = await svc.rq('view')

    check(findView(first.view, 'ses_main').external.reattach === 'pending' &&
      findView(first.view, 'ses_other').external.reattach === 'pending',
      'timeout-first frame should be pending')
    await waitUntil(() => mock.sseConnected, 'timeout mock SSE connect', 3000, 10)
    mock.broadcast({ type: 'server.connected', data: {} })
    mock.broadcast({ type: 'live.unrelated', data: { sessionID: 'ses_unrelated' } })
    const timedOut = await waitUntil(async () => {
      const rv = await svc.rq('view')
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      if (m.external.reattach === 'error' && o.external.reattach === 'error')
        return rv.view
      return null
    }, 'mock HTTP failed discovery timeout settle', 3000, 10)
    const timeoutMain = findView(timedOut, 'ses_main')
    const timeoutOther = findView(timedOut, 'ses_other')

    check(timeoutMain.external.reattach === 'error' &&
      timeoutOther.external.reattach === 'error' &&
      timeoutMain.external.error.includes('timed out') &&
      timeoutOther.external.error.includes('timed out') &&
      timeoutMain.external.status === 'error' &&
      timeoutOther.external.status === 'error',
      'mock HTTP timeout error state mismatch: ' +
      JSON.stringify({
        main: timeoutMain.external, other: timeoutOther.external,
      }).slice(0, 400))

    // A late live event after timeout proves that session is reachable: it
    // recovers the errored view while keeping the historical error part above
    // the new transcript message; the session with no live event stays error.
    mock.broadcast({ type: 'session.text.ended', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_late',
      ordinal: 0, text: 'late main',
    } })
    await sleep(150)
    const recovered = await svc.rq('view')
    const recoveredMain = findView(recovered.view, 'ses_main')
    const recoveredOther = findView(recovered.view, 'ses_other')

    check(recoveredMain.external.reattach === 'attached' &&
      !recoveredMain.external.error &&
      recoveredMain.external.parts.some(p => p.type === 'error' &&
        p.text.includes('timed out')) &&
      recoveredOther.external.reattach === 'error' &&
      recoveredOther.external.error.includes('timed out'),
      'late live event recovery mismatch: ' +
      JSON.stringify({
        main: recoveredMain.external.reattach,
        mainError: recoveredMain.external.error,
        other: recoveredOther.external.reattach,
      }))
    const state = await svc.rq('state')

    expectEqual(state.state, baseline.state,
      'mock HTTP timeout changed canonical .state')
    expectEqual(state.frame, baseline.frame,
      'mock HTTP timeout changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'mock HTTP timeout mutated restore file')
    assertNoSecrets(JSON.stringify(recovered) + state.state + state.frame,
      secrets, 'mock HTTP timeout view/state/frame')
    const h = svc

    svc = null
    await quitService(h, 'mock-http-timeout', secrets)
    console.log('opencode-event-fidelity-check: PASS mock HTTP failed discovery timeout recovers on live event')
  }
  finally {
    await killService(svc)
    await mock.close()
  }

  // Partial discovery failure: one restored session replays/attaches, the
  // missing session settles to error and is never marked attached.
  const partialRoot = Path.join(root, 'mock-http-partial')
  const partialRuntime = Path.join(partialRoot, 'runtime')
  const partialPassword = 'FID_MOCK_PARTIAL_PASS_4412'
  const partialAuth = mockAuthSecrets(partialPassword)
  const partialMock = startFidelityMock({
    auth: partialAuth.authHeader,
    sessions: {
      ses_main: { id: 'ses_main', title: 'Main Top', agent: 'build' },
    },
    histories: {
      ses_main: [ {
        id: 'm_partial', type: 'synthetic', sessionID: 'ses_main',
        time: { created: 10 }, text: 'partial main', description: 'partial',
      } ],
    },
    sessionStatus: sid => sid === 'ses_other' ? 404 : 0,
  })
  const partialPort = await partialMock.ready

  Fs.mkdirSync(partialRuntime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(partialRuntime, 0o700)
  let partialSvc

  try {
    partialSvc = await startService({
      work, runtimeDir: partialRuntime, role: 'command',
      opencodeUrl: 'http://127.0.0.1:' + partialPort,
      opencodeTokenEnv: 'FID_MOCK_AUTH',
      env: { FID_MOCK_AUTH: partialAuth.rawPair },
      restoreFile, reattachDelayMs: 10, reattachTimeoutMs: 1500,
    })
    secrets.push(partialSvc.token, ...partialAuth.secrets)
    const settled = await waitUntil(async () => {
      const rv = await partialSvc.rq('view')
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      if (m.external.reattach === 'attached' && o.external.reattach === 'error')
        return rv.view
      return null
    }, 'mock HTTP partial discovery settle', 3000, 10)
    const settledMain = findView(settled, 'ses_main')
    const settledOther = findView(settled, 'ses_other')

    check(settledMain.external.parts.some(p => p.text === 'partial main'),
      'partial discovery main history missing')
    check(settledOther.external.reattach === 'error' &&
      settledOther.external.status === 'error' &&
      settledOther.external.error.includes('not available on reattach'),
      'partial discovery missing session state mismatch: ' +
      JSON.stringify(settledOther.external).slice(0, 400))
    const state = await partialSvc.rq('state')

    expectEqual(state.state, baseline.state,
      'partial discovery error changed canonical .state')
    expectEqual(state.frame, baseline.frame,
      'partial discovery error changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'partial discovery error mutated restore file')
    assertNoSecrets(JSON.stringify(settled) + state.state + state.frame,
      secrets, 'partial discovery view/state/frame')
    const hp = partialSvc

    partialSvc = null
    await quitService(hp, 'mock-http-partial', secrets)
    console.log('opencode-event-fidelity-check: PASS mock HTTP partial discovery error never attaches absent view')
  }
  finally {
    await killService(partialSvc)
    await partialMock.close()
  }
}

function checkContract(dir, state, frame, label) {
  const statePath = Path.join(dir, label + '.state')
  const framePath = Path.join(dir, label + '.frame')

  Fs.writeFileSync(statePath, state, 'utf8')
  Fs.writeFileSync(framePath, frame, 'utf8')
  const cc = spawnSync(Process.execPath, [
    contractScript, 'check', statePath, framePath,
  ], { encoding: 'utf8' })

  check(cc.status === 0,
    'contract check failed for ' + label + ': ' + (cc.stderr || cc.stdout || '').trim())
}

async function testReadOnly(tempRoot, work, fixture, baseline, secrets) {
  const root = Path.join(tempRoot, 'read-only')
  const runtimeDir = Path.join(root, 'runtime')
  const restoreFile = Path.join(root, 'restore.json')
  let svc

  Fs.mkdirSync(root, { recursive: true })
  const beforeTree = snapshotTree(work)

  svc = await startService({
    work, runtimeDir, role: 'read-only', fixture, restoreFile,
  })
  try {
    const first = await svc.rq('view')

    check(first.ok === true, 'read-only view failed')
    expectEqual(first.view, baseline.view, 'read-only initial view mismatch')
    const state0 = await svc.rq('state')

    expectEqual(state0.state, baseline.state, 'read-only canonical state mismatch')
    expectEqual(state0.frame, baseline.frame, 'read-only canonical frame mismatch')
    const attempts = [
      [ 'code-question', { session: 'ses_main', form_id: 'q_fidelity', answer: { Choice: [ 'v1' ], Note: 'no' } } ],
      [ 'code-permission', { session: 'ses_main', request_id: 'perm_1', decision: 'once' } ],
      [ 'code-prompt', { session: 'ses_main', text: 'denied' } ],
      [ 'restore-save', {} ],
      [ 'apply', { event: [ 'type', 'NO' ] } ],
    ]

    for (const [ op, fields ] of attempts) {
      const r = await svc.rq(op, fields)

      check(r.ok === false && r.code === 'capability_denied' &&
        r.role === 'read-only' && r.op === op && r.seq === baseline.seq,
        'read-only ' + op + ' ' + JSON.stringify(fields) + ' denial mismatch: ' +
        JSON.stringify(r).slice(0, 300))
    }
    const afterView = await svc.rq('view')

    expectEqual(afterView.view, baseline.view, 'read-only view mutated after denials')
    check(afterView.seq === baseline.seq, 'read-only seq moved after denials')
    const afterState = await svc.rq('state')

    expectEqual(afterState.state, baseline.state, 'read-only state mutated after denials')
    expectEqual(afterState.frame, baseline.frame, 'read-only frame mutated after denials')
    check(!Fs.existsSync(restoreFile), 'read-only service wrote restore file')
    expectEqual(snapshotTree(work), beforeTree, 'read-only service mutated workspace')
    const payload = JSON.stringify(afterView.view) + afterState.state + afterState.frame

    assertNoSecrets(payload, secrets, 'read-only view/state/frame')
    const h = svc

    svc = null
    await terminateService(h, 'read-only', secrets)
    console.log('opencode-event-fidelity-check: PASS read-only denial/no mutation')
  }
  finally {
    await killService(svc)
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  if (!Fs.existsSync(contractScript))
    fail('missing contract script ' + contractScript)
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-event-fidelity-'))
  const root = Path.join(tempRoot, 'main')
  const work = Path.join(root, 'work')
  const runtimeMain = Path.join(root, 'runtime-main')
  const restoreFile = Path.join(root, 'restore.json')
  const fixture = Path.join(root, 'fixture.events.jsonl')
  const fixtureAbsent = Path.join(root, 'fixture-absent.events.jsonl')
  const secrets = [ ...SECRET_VALUES ]
  let mainSvc
  let reloadSvc
  let errSvc
  let timeoutSvc

  try {
    Fs.mkdirSync(root, { recursive: true })
    writeWork(work)
    const beforeWork = snapshotTree(work)
    Fs.writeFileSync(fixture,
      FIXTURE_EVENTS.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
    Fs.writeFileSync(fixtureAbsent,
      JSON.stringify({
        type: 'session.created',
        data: { sessionID: 'ses_absent', title: 'Absent', agent: 'build' },
      }) + '\n', 'utf8')

    // -----------------------------------------------------------------------
    // 1. Fixture translation: info-only updates, option values, form, live
    // permission metadata sanitization, answer payloads, canonical state/frame.
    mainSvc = await startService({
      work, runtimeDir: runtimeMain, role: 'command', fixture, restoreFile,
    })
    secrets.push(mainSvc.token)
    const initial = await mainSvc.rq('view')

    check(initial.ok === true, 'initial view failed')
    const initialView = initial.view
    const baselineSeq = initial.seq

    expectEqual(initialView.views.map(v => ({
      id: v.id, kind: v.kind, surface: v.surface, title: v.title,
    })), [
      { id: 'view-0', kind: 'listing', surface: 'dir', title: 'Dir ' + Path.resolve(work) },
      { id: 'view-1', kind: 'external-stream', surface: 'code-session', title: 'Code: Main Top' },
      { id: 'view-2', kind: 'external-stream', surface: 'code-session', title: 'Code: Other Top' },
    ], 'views identity/order (no empty-session view)')
    check(!initialView.views.some(v => v.kind === 'external-stream' &&
      v.external && v.external.session_id === ''),
      'info-only update created an empty-session view')
    const main0 = findView(initialView, 'ses_main')
    const other0 = findView(initialView, 'ses_other')

    check(main0.external.title === 'Main Top' &&
      main0.external.agent === 'build' && main0.external.status === 'busy' &&
      main0.external.reattach === undefined,
      'info-only session.updated/renamed precedence mismatch: ' +
      JSON.stringify(main0.external).slice(0, 400))
    check(other0.external.title === 'Other Top' && other0.external.agent === 'plan' &&
      other0.external.status === 'idle',
      'top-level session.updated mismatch: ' +
      JSON.stringify(other0.external).slice(0, 400))
    expectEqual(main0.external.permissions, EXPECTED_PERMISSIONS,
      'live permission safe metadata/duplicate callID/unsafe callID')
    expectEqual(main0.external.pending_permission, EXPECTED_PERMISSIONS[ 0 ],
      'live pending permission metadata')
    expectEqual(main0.external.questions, [ EXPECTED_QUESTION, EXPECTED_FORM ],
      'question option value/fallback + form translation')
    expectEqual(main0.external.pending_question, EXPECTED_QUESTION,
      'live pending question fields/options')
    expectEqual(main0.external.parts.map(p => [ p.id, p.type ]), [
      [ 'msg_main:text:0', 'text' ],
      [ 'call_fidelity', 'tool' ],
    ], 'main parts order')
    expectEqual(other0.external.parts.map(p => [ p.id, p.type ]), [
      [ 'msg_other:text:0', 'text' ],
    ], 'other parts order')
    check(main0.external.parts[ 0 ].text === 'Main fidelity text' &&
      main0.external.parts[ 1 ].tool === 'read' &&
      main0.external.parts[ 1 ].status === 'completed' &&
      main0.external.parts[ 1 ].path === 'alpha.go' &&
      main0.external.parts[ 1 ].line === 3 &&
      main0.external.parts[ 1 ].output === 'alpha ok',
      'main parts content mismatch: ' +
      JSON.stringify(main0.external.parts).slice(0, 500))
    check(main0.actions.some(a => a.op === 'code-question' && a.form_id === 'q_fidelity'),
      'question action missing')

    const baselineState = await mainSvc.rq('state')

    check(baselineState.ok === true, 'baseline state failed')
    const baseline = {
      seq: baselineSeq, view: initialView,
      state: baselineState.state, frame: baselineState.frame,
    }

    checkContract(root, baseline.state, baseline.frame, 'baseline')
    assertNoSecrets(JSON.stringify(initialView) + baseline.state + baseline.frame,
      secrets, 'initial view/state/frame')
    await testReadOnly(tempRoot, work, fixture, baseline, secrets)

    // Save restore before answering: safe metadata roundtrip + option values.
    const saveRes = await mainSvc.rq('restore-save')

    check(saveRes.ok === true && saveRes.restore_file === restoreFile &&
      saveRes.schema === 'trich-restore' && saveRes.version === 1 &&
      saveRes.context_id === contextId && saveRes.seq === baselineSeq,
      'restore-save response mismatch: ' + JSON.stringify(saveRes).slice(0, 300))
    check(Fs.existsSync(restoreFile) &&
      (Fs.statSync(restoreFile).mode & 0o777) === 0o600,
      'restore file missing/wrong mode')
    const savedBytes = Fs.readFileSync(restoreFile)
    const savedText = savedBytes.toString('utf8')

    assertNoSecrets(savedText, secrets, 'restore file')
    check(!savedText.includes(mainSvc.token), 'capability token leaked into restore file')
    check(!savedText.includes('"token"') && !savedText.includes('"secret"') &&
      !savedText.includes('"password"') && !savedText.includes('"callID"') &&
      !savedText.includes('"url"') && !savedText.includes('"bearer"'),
      'restore file contains sensitive metadata keys')
    const saved = JSON.parse(savedText)
    const savedMain = saved.views.find(v => v.id === 'view-1')
    const savedOther = saved.views.find(v => v.id === 'view-2')

    check(savedMain && savedOther && saved.views.length === 3,
      'restore saved views mismatch')
    expectEqual(savedMain.external.permissions, SAFE_RESTORED_PERMISSIONS,
      'saved sanitized permission metadata/duplicate callID')
    expectEqual(savedMain.external.questions, [ EXPECTED_QUESTION, EXPECTED_FORM ],
      'saved question option values/fallback + form')
    check(savedOther.external.permissions === undefined &&
      savedOther.external.questions === undefined,
      'other view unexpectedly saved permissions/questions')
    const saveRes2 = await mainSvc.rq('restore-save')

    check(saveRes2.ok === true &&
      Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'restore file not deterministic across back-to-back saves')

    // Answer payload shape: code-question takes an object keyed by field key
    // (question header fallback ordinal; form field key); multi-select values
    // are arrays. The fixture adapter echoes the object; the HTTP adapter maps
    // question answers into ordered `answers: [[...], ...]` arrays for
    // /question/<id>/reply (form answers keep the object) and rejects on cancel.
    const answerView = await mainSvc.rq('view')

    check(answerView.ok === true && answerView.seq === baselineSeq,
      'view before answer changed seq')
    expectEqual(answerView.view.views
      .find(v => v.external && v.external.session_id === 'ses_main')
      .external.questions.map(q => q.fields.map(f => f.key)), [
      [ 'Choice', 'Note' ],
      [ 'scope', 'comment' ],
    ], 'question/form answer field keys')
    const beforeAnswerView = clone(answerView.view)
    let bad = await mainSvc.rq('code-question', {
      session: 'ses_main', form_id: 'form_missing',
      answer: { scope: [ 'all' ] }, base_seq: baselineSeq,
    })

    check(bad.ok === false && bad.code === 'question_not_found' &&
      bad.seq === baselineSeq,
      'unknown question error mismatch: ' + JSON.stringify(bad).slice(0, 300))
    bad = await mainSvc.rq('code-question', {
      session: 'ses_main', form_id: 'q_fidelity',
      answer: 'not-an-object', base_seq: baselineSeq,
    })
    check(bad.ok === false && bad.code === 'invalid_request' &&
      bad.seq === baselineSeq,
      'invalid answer error mismatch: ' + JSON.stringify(bad).slice(0, 300))
    const afterBadView = await mainSvc.rq('view')

    check(afterBadView.ok === true && afterBadView.seq === baselineSeq,
      'question error mutated seq')
    expectEqual(afterBadView.view, beforeAnswerView,
      'question error mutated view')
    let r = await mainSvc.rq('code-question', {
      session: 'ses_main', form_id: 'q_fidelity',
      answer: { Choice: [ 'v1', 'Two' ], Note: 'hello' }, base_seq: baselineSeq,
    })

    check(r.ok === true && r.adapter === 'fake-opencode' &&
      r.action === 'session.form.reply' && r.session_id === 'ses_main' &&
      r.request_id === 'q_fidelity',
      'question answer op response mismatch: ' + JSON.stringify(r).slice(0, 300))
    expectEqual(r.answer, { Choice: [ 'v1', 'Two' ], Note: 'hello' },
      'question multi-field answer payload echo (explicit+fallback values)')
    expectEqual(findView(r.view, 'ses_main').external.questions, [ EXPECTED_FORM ],
      'question removed after answer')
    r = await mainSvc.rq('code-question', {
      session: 'ses_main', form_id: 'form_fidelity',
      answer: { scope: [ 'all', 'Fallback', 'Empty' ], comment: 'ok' },
      base_seq: r.seq,
    })
    check(r.ok === true && r.action === 'session.form.reply' &&
      r.request_id === 'form_fidelity',
      'form answer op response mismatch: ' + JSON.stringify(r).slice(0, 300))
    expectEqual(r.answer, { scope: [ 'all', 'Fallback', 'Empty' ], comment: 'ok' },
      'form multi-field answer payload echo (explicit+fallback values)')
    expectEqual(findView(r.view, 'ses_main').external.questions, [],
      'form removed after answer')
    r = await mainSvc.rq('code-permission', {
      session: 'ses_main', request_id: 'perm_2', decision: 'once', base_seq: r.seq,
    })
    check(r.ok === true && r.action === 'permission.reply' &&
      r.request_id === 'perm_2' && r.decision === 'once',
      'permission reply op response mismatch: ' + JSON.stringify(r).slice(0, 300))
    expectEqual(findView(r.view, 'ses_main').external.permissions,
      [ EXPECTED_PERMISSIONS[ 0 ], EXPECTED_PERMISSIONS[ 2 ] ],
      'remaining permissions after duplicate-callID reply')
    const stateAfterOps = await mainSvc.rq('state')

    expectEqual(stateAfterOps.state, baseline.state,
      'translation/answer ops changed canonical .state')
    expectEqual(stateAfterOps.frame, baseline.frame,
      'translation/answer ops changed canonical .frame')
    expectEqual(snapshotTree(work), beforeWork, 'translation ops mutated workspace')
    const hMain = mainSvc

    mainSvc = null
    await quitService(hMain, 'main', secrets)
    console.log('opencode-event-fidelity-check: PASS info-only update/option value/permission metadata/answer payload')
    console.log('opencode-event-fidelity-check: PASS form/question option normalization + duplicate form no-op')
    console.log('opencode-event-fidelity-check: PASS question/form multi-field answer shape + error no mutation')
    console.log('opencode-event-fidelity-check: PASS live+restore permission metadata sanitizer/no secrets')

    // -----------------------------------------------------------------------
    // 2. Reattach timing: first frame pending, pending during replay events,
    // deterministic attached transition only at __reattach.done completion.
    const runtimeReload = Path.join(root, 'runtime-reload')

    reloadSvc = await startService({
      work, runtimeDir: runtimeReload, role: 'command', fixture, restoreFile,
      reattachDelayMs: 500, reattachTimeoutMs: 3000,
    })
    secrets.push(reloadSvc.token)
    const firstReload = await reloadSvc.rq('view')

    check(firstReload.ok === true && firstReload.seq === baselineSeq,
      'restored first frame seq mismatch: ' + JSON.stringify({
        ok: firstReload.ok, seq: firstReload.seq, savedSeq: baselineSeq,
      }))
    const firstMain = findView(firstReload.view, 'ses_main')
    const firstOther = findView(firstReload.view, 'ses_other')

    check(firstMain.external.reattach === 'pending' &&
      firstOther.external.reattach === 'pending' &&
      firstMain.external.parts.length === 0 &&
      firstOther.external.parts.length === 0,
      'restored first frame should be pending with no parts: ' +
      JSON.stringify({
        main: firstMain.external.reattach, other: firstOther.external.reattach,
        mainParts: firstMain.external.parts.length,
        otherParts: firstOther.external.parts.length,
      }))
    expectEqual(firstMain.external.questions, [ EXPECTED_QUESTION, EXPECTED_FORM ],
      'restored first frame questions/option values')
    expectEqual(firstMain.external.permissions, SAFE_RESTORED_PERMISSIONS,
      'restored first frame sanitized permissions')
    const reloadState0 = await reloadSvc.rq('state')

    expectEqual(reloadState0.state, baseline.state, 'restored canonical .state')
    expectEqual(reloadState0.frame, baseline.frame, 'restored canonical .frame')
    assertNoSecrets(JSON.stringify(firstReload.view) + reloadState0.state +
      reloadState0.frame, secrets, 'restored first frame')

    const sub = await reloadSvc.rq('subscribe', { since_seq: firstReload.seq })

    check(sub.ok === true, 'reload subscribe failed')
    const attachedEvent = await waitUntil(() => {
      for (const ev of reloadSvc.client.events) {
        if (!ev || ev.type !== 'event' || !ev.view)
          continue
        const m = findView(ev.view, 'ses_main')
        const o = findView(ev.view, 'ses_other')

        if (m.external.reattach === 'attached' && o.external.reattach === 'attached')
          return ev
      }
      return null
    }, 'reattach attached settle event', 4000, 10)
    const eventIndex = reloadSvc.client.events.indexOf(attachedEvent)
    const viewEvents = reloadSvc.client.events.slice(0, eventIndex + 1)
      .filter(e => e && e.type === 'event' && e.view)

    check(viewEvents.length >= 2, 'expected pending replay events before attached')
    const preEvents = viewEvents.slice(0, -1)

    for (const ev of preEvents) {
      const m = findView(ev.view, 'ses_main')
      const o = findView(ev.view, 'ses_other')

      check(m.external.reattach === 'pending' && o.external.reattach === 'pending',
        'restored view attached before replay settled: ' + JSON.stringify({
          seq: ev.seq, main: m.external.reattach, other: o.external.reattach,
        }))
    }
    check(preEvents.some(ev => {
      const m = findView(ev.view, 'ses_main')

      return m.external.parts.length > 0
    }), 'no pending snapshot carried a replayed part before settle')

    const attachedMain = findView(attachedEvent.view, 'ses_main')
    const attachedOther = findView(attachedEvent.view, 'ses_other')

    check(attachedMain.external.parts.length === 2 &&
      attachedOther.external.parts.length === 1,
      'attached snapshot missing settled replay parts: ' +
      JSON.stringify({
        main: attachedMain.external.parts.length,
        other: attachedOther.external.parts.length,
      }))
    check(attachedMain.external.parts[ 0 ].text === 'Main fidelity text' &&
      attachedMain.external.parts[ 1 ].id === 'call_fidelity' &&
      attachedMain.external.parts[ 1 ].status === 'completed' &&
      attachedMain.external.parts[ 1 ].output === 'alpha ok' &&
      attachedOther.external.parts[ 0 ].text === 'Other fidelity text',
      'attached snapshot replay state mismatch: ' +
      JSON.stringify(attachedEvent.view.views.map(v => v.external && v.external.parts)))
    check(attachedMain.external.title === 'Main Top' &&
      attachedOther.external.title === 'Other Top' &&
      attachedMain.title === 'Code: Main Top' &&
      attachedOther.title === 'Code: Other Top',
      'attached snapshot title mismatch')
    expectEqual(attachedMain.external.permissions, SAFE_RESTORED_PERMISSIONS,
      'attached snapshot restored permission metadata')
    expectEqual(attachedMain.external.questions, [ EXPECTED_QUESTION, EXPECTED_FORM ],
      'attached snapshot questions')
    check(attachedEvent.seq > firstReload.seq, 'reattach events did not advance seq')
    const later = await reloadSvc.rq('view')

    check(findView(later.view, 'ses_main').external.reattach === 'attached' &&
      findView(later.view, 'ses_other').external.reattach === 'attached',
      'reattach did not remain attached')
    const reloadState1 = await reloadSvc.rq('state')

    expectEqual(reloadState1.state, baseline.state, 'reattach changed canonical .state')
    expectEqual(reloadState1.frame, baseline.frame, 'reattach changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'reload mutated restore file')
    expectEqual(snapshotTree(work), beforeWork, 'restore/reload mutated workspace')
    assertNoSecrets(JSON.stringify(later.view) + reloadState1.state + reloadState1.frame,
      secrets, 'reattached view/state/frame')
    const hReload = reloadSvc

    reloadSvc = null
    await quitService(hReload, 'reload', secrets)
    console.log('opencode-event-fidelity-check: PASS reattach pending during replay then attached at settle')

    // -----------------------------------------------------------------------
    // 3. Reattach error path (fixture known session absent) and HTTP timeout
    // path both settle to reattach error, never attached.
    const runtimeErr = Path.join(root, 'runtime-error')

    errSvc = await startService({
      work, runtimeDir: runtimeErr, role: 'command', fixture: fixtureAbsent,
      restoreFile, reattachDelayMs: 150, reattachTimeoutMs: 1000,
    })
    secrets.push(errSvc.token)
    const firstErr = await errSvc.rq('view')

    check(findView(firstErr.view, 'ses_main').external.reattach === 'pending' &&
      findView(firstErr.view, 'ses_other').external.reattach === 'pending',
      'error-path first frame should be pending')
    const errView = await waitUntil(async () => {
      const rv = await errSvc.rq('view')

      if (!rv.ok)
        return null
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      if (m.external.reattach === 'error' && o.external.reattach === 'error')
        return rv.view
      return null
    }, 'reattach error settle', 3000, 10)
    const errMain = findView(errView, 'ses_main')
    const errOther = findView(errView, 'ses_other')

    check(errMain.external.reattach === 'error' &&
      errOther.external.reattach === 'error' &&
      errMain.external.error.includes('not available on reattach') &&
      errOther.external.error.includes('not available on reattach') &&
      errMain.external.status === 'error' && errOther.external.status === 'error',
      'reattach error state mismatch: ' + JSON.stringify({
        main: errMain.external, other: errOther.external,
      }).slice(0, 400))
    check(errView.domain.attention.filter(a => a.kind === 'error').length === 2,
      'reattach error attention missing')
    const errState = await errSvc.rq('state')

    expectEqual(errState.state, baseline.state, 'reattach error changed canonical .state')
    expectEqual(errState.frame, baseline.frame, 'reattach error changed canonical .frame')
    const hErr = errSvc

    errSvc = null
    await quitService(hErr, 'error', secrets)

    const runtimeTimeout = Path.join(root, 'runtime-timeout')

    timeoutSvc = await startService({
      work, runtimeDir: runtimeTimeout, role: 'command',
      opencodeUrl: 'http://127.0.0.1:1', restoreFile,
      reattachDelayMs: 30, reattachTimeoutMs: 400,
    })
    secrets.push(timeoutSvc.token)
    const firstTimeout = await timeoutSvc.rq('view')

    check(findView(firstTimeout.view, 'ses_main').external.reattach === 'pending' &&
      findView(firstTimeout.view, 'ses_other').external.reattach === 'pending',
      'timeout-path first frame should be pending')
    const timeoutView = await waitUntil(async () => {
      const rv = await timeoutSvc.rq('view')

      if (!rv.ok)
        return null
      const m = findView(rv.view, 'ses_main')
      const o = findView(rv.view, 'ses_other')

      if (m.external.reattach === 'error' && o.external.reattach === 'error')
        return rv.view
      return null
    }, 'HTTP reattach timeout settle', 3000, 10)
    const timeoutMain = findView(timeoutView, 'ses_main')
    const timeoutOther = findView(timeoutView, 'ses_other')

    check(timeoutMain.external.reattach === 'error' &&
      timeoutOther.external.reattach === 'error' &&
      timeoutMain.external.error.includes('timed out') &&
      timeoutOther.external.error.includes('timed out') &&
      timeoutMain.external.status === 'error' &&
      timeoutOther.external.status === 'error',
      'HTTP reattach timeout state mismatch: ' + JSON.stringify({
        main: timeoutMain.external, other: timeoutOther.external,
      }).slice(0, 400))
    const timeoutState = await timeoutSvc.rq('state')

    expectEqual(timeoutState.state, baseline.state,
      'HTTP reattach timeout changed canonical .state')
    expectEqual(timeoutState.frame, baseline.frame,
      'HTTP reattach timeout changed canonical .frame')
    const hTimeout = timeoutSvc

    timeoutSvc = null
    await quitService(hTimeout, 'timeout', secrets)
    console.log('opencode-event-fidelity-check: PASS reattach error/timeout paths settle without attached')

    // -----------------------------------------------------------------------
    // 4. M7-T7 mock HTTP/SSE adapter-level reattach boundary: delayed
    // discovery, ordered history completion, degraded SSE-only fallback,
    // timeout/partial-discovery error (never attached), secret redaction,
    // canonical state/frame and restore-file stability.
    await testMockHTTPReattach(root, work, restoreFile, baseline, secrets, savedBytes)
    await testMockHTTPProgressResetsTimeout(root, work, restoreFile, baseline, secrets, savedBytes)
    await testMockHTTPDegraded(root, work, restoreFile, baseline, secrets, savedBytes)
    await testMockHTTPTimeoutError(root, work, restoreFile, baseline, secrets, savedBytes)
    console.log('opencode-event-fidelity-check: PASS canonical .state/.frame stability + no mutation')
    console.log('opencode-event-fidelity-check: PASS all M6-T16/M7-T7 opencode event fidelity checks')
  }
  finally {
    await killService(timeoutSvc)
    await killService(errSvc)
    await killService(reloadSvc)
    await killService(mainSvc)
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('opencode-event-fidelity-check: FAIL ' +
    (err && err.stack ? err.stack : err))
  Process.exit(1)
})
