#!/usr/bin/env node

// M6-T11 live HTTP/SSE opencode adapter edge checks.
// Uses a stdlib Node mock HTTP/SSE server and the real Go service binary:
// auth 401 failure + SSE retry backoff, 500/malformed/null JSON responses,
// partial/multiline/chunked SSE events (including split UTF-8 and malformed
// event recovery), reconnect after stream drop, duplicate session.created
// de-dupe, history ordering/errors, form/question GET/POST 404, multi-field
// question answer payload shape, structured adapter_error with no
// seq/view/state mutation on failed ops, and token/password non-leak in
// errors/logs/state/restore.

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

function canon(v) {
  if (Array.isArray(v))
    return v.map(canon)
  if (v && typeof v === 'object') {
    const out = {}

    for (const k of Object.keys(v).sort())
      out[ k ] = canon(v[ k ])
    return out
  }
  return v
}

function sameJson(a, b) {
  return JSON.stringify(canon(a)) === JSON.stringify(canon(b))
}

function secretLeaked(text, secrets) {
  return secrets.some(sec => sec && text.includes(sec))
}

class StdioSession {
  constructor(args, env) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.allRaw = []
    this.child = spawn(binary, args, {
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
        this.allRaw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.abort(new Error('non-JSON line: ' + raw.slice(0, 200)))
          return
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
    this.child.stdin.end()
    const r = await this.exitPromise

    check(r.code === 0, 'stdio session exit code=' + r.code + ' signal=' + r.signal +
      ' stderr=' + this.stderr.trim())
    check(this.stderr.trim() === '', 'unexpected stdio stderr: ' + this.stderr.trim())
    return r
  }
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

async function openService(work, adapterArgs, opts = {}) {
  const role = opts.role || 'command'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...adapterArgs,
    '--context-id', opts.contextId || 'ctx-http-edge',
    '--role', role,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const s = new StdioSession(args, opts.env)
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
  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('code-session'),
    'hello missing code-session capability')
  return { s, request, hello }
}

function findView(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId) || null
}

function sessionViews(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return []
  return view.views.filter(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId)
}

async function closeService(svc) {
  await svc.s.close().catch(() => {})
  if (svc.s.exited == null) {
    svc.s.child.kill('SIGKILL')
    await svc.s.exitPromise.catch(() => {})
  }
}

/* ------------------------------------------------------------------------- */
/* Wrong-auth mock: every request returns 401, SSE retried with backoff       */

function startRejectMock() {
  const sockets = new Set()
  const eventTimes = []
  const requests = []
  const server = Http.createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1')

    req.resume()
    req.on('end', () => {
      const at = Date.now()

      requests.push({ at, method: req.method, path: url.pathname,
        auth: req.headers.authorization || '' })
      if (req.method === 'GET' && url.pathname === '/api/event')
        eventTimes.push(at)
      res.writeHead(401, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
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
    eventTimes,
    requests,
    async close() {
      for (const s of sockets)
        s.destroy()
      await new Promise(resolve => server.close(resolve))
    },
  }
}

async function testAuthFailureAndBackoff(tempRoot) {
  const work = Path.join(tempRoot, 'auth-work')
  const password = 'edge-wrong-auth-secret-404'
  const authB64 = Buffer.from('opencode:' + password).toString('base64')
  const authHeader = 'Basic ' + authB64
  const rawPair = 'opencode:' + password

  Fs.mkdirSync(work, { recursive: true })
  const mock = startRejectMock()
  const port = await mock.ready
  const svc = await openService(work, [
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'EDGE_WRONG_AUTH',
  ], {
    contextId: 'ctx-m6t11-auth',
    env: { EDGE_WRONG_AUTH: rawPair },
  })
  const secrets = [ password, authB64, authHeader, rawPair ]
  let closed = false

  try {
    await waitUntil(() => mock.eventTimes.length >= 3, '401 SSE retries', 6000, 20)
    const times = mock.eventTimes.slice(0, 3)

    check(times[ 1 ] - times[ 0 ] >= 250,
      'SSE first retry backoff too short: ' + (times[ 1 ] - times[ 0 ]) + 'ms')
    check(times[ 2 ] - times[ 1 ] >= 600,
      'SSE second retry backoff too short: ' + (times[ 2 ] - times[ 1 ]) + 'ms')
    check(mock.requests.some(r => r.method === 'GET' && r.path === '/api/event' &&
      r.auth === authHeader), 'SSE did not send expected auth header')

    const state = await svc.request('state')

    check(state.ok === true && state.view.views.length === 0 &&
      state.view.domain.sessions.length === 0,
      'wrong-auth discovery should not create views: ' + JSON.stringify(state.view).slice(0, 300))
    const failed = await svc.request('code-session', {
      title: 'No auth', base_seq: state.seq,
    })

    check(failed.ok === false && failed.code === 'adapter_error' &&
      failed.adapter === 'http-opencode' && failed.op === 'code-session' &&
      failed.seq === state.seq && typeof failed.error === 'string' &&
      failed.error.includes('HTTP 401'),
      'wrong-auth code-session failure mismatch: ' + JSON.stringify(failed).slice(0, 400))
    const after = await svc.request('state')

    check(after.seq === state.seq && after.state === state.state &&
      after.frame === state.frame &&
      JSON.stringify(after.view) === JSON.stringify(state.view) &&
      sessionViews(after.view, 'ses_created_edge').length === 0,
      'wrong-auth code-session failure mutated state')
    check(!secretLeaked(JSON.stringify(failed), secrets),
      'wrong-auth adapter_error leaked secret')
    check(!secretLeaked(svc.s.stderr, secrets) &&
      !secretLeaked(svc.s.allRaw.join('\n'), secrets),
      'wrong-auth service logs/responses leaked secret')
    await svc.s.close()
    closed = true
    console.log('opencode-http-edge-check: PASS auth 401 failure + SSE retry/backoff')
  }
  finally {
    if (!closed)
      await closeService(svc)
    await mock.close()
  }
}

/* ------------------------------------------------------------------------- */
/* Edge mock HTTP/SSE server                                                  */

function startEdgeMock(opts) {
  const expectedAuth = opts.auth
  const work = opts.work
  const password = opts.password
  const authB64 = Buffer.from('opencode:' + password).toString('base64')
  const sessions = opts.sessions
  const histories = opts.histories || {}
  const sockets = new Set()
  const requests = []
  const modes = {
    create: 'ok', prompt: 'ok', interrupt: 'ok',
    permission: 'ok', form: 'ok', question: 'ok',
  }
  let sseRes = null
  let sseStreamCount = 0
  let sseFailuresLeft = opts.sseFailuresLeft || 0
  const server = Http.createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1')
    let raw = ''

    req.setEncoding('utf8')
    req.on('data', d => { raw += d })
    req.on('end', () => {
      let body = null

      try { body = raw ? JSON.parse(raw) : null } catch {}
      const rec = {
        at: Date.now(), method: req.method, path: url.pathname,
        query: url.search, auth: req.headers.authorization || '', body, raw,
      }

      requests.push(rec)
      if (rec.auth !== expectedAuth) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
        return
      }
      const p = url.pathname
      const parts = p.split('/').filter(Boolean)

      if (req.method === 'GET' && p === '/api/event') {
        if (sseFailuresLeft > 0) {
          sseFailuresLeft--
          res.writeHead(500, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'temporary SSE upstream failure' }))
          return
        }
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        sseRes = res
        sseStreamCount++
        res.on('close', () => {
          if (sseRes === res)
            sseRes = null
        })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: sessions }))
        return
      }
      if (req.method === 'POST' && p === '/api/session') {
        const mode = modes.create

        if (mode === '401') {
          res.writeHead(401, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
          return
        }
        if (mode === '500') {
          res.writeHead(500, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'create failed' }))
          return
        }
        if (mode === 'echo-secret') {
          res.writeHead(500, { 'content-type': 'application/json' })
          res.end(JSON.stringify({
            error: 'echo failure', password, auth: expectedAuth, encoded: authB64,
          }))
          return
        }
        if (mode === 'malformed') {
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end('not valid json')
          return
        }
        if (mode === 'null') {
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end('null')
          return
        }
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: {
          id: 'ses_created_edge',
          title: body && typeof body.title === 'string' ? body.title : '',
        } }))
        return
      }
      if (parts[ 0 ] === 'api' && parts[ 1 ] === 'session' && parts.length === 3 &&
          req.method === 'GET') {
        const sid = parts[ 2 ]
        const s = sessions.find(x => x.id === sid)

        if (s) {
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: s }))
        }
        else {
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'session not found' }))
        }
        return
      }
      if (parts[ 0 ] === 'api' && parts[ 1 ] === 'session' && parts.length === 4 &&
          req.method === 'GET') {
        const sid = parts[ 2 ]
        const leaf = parts[ 3 ]

        if (leaf === 'message') {
          if (sid === 'ses_hist_err') {
            res.writeHead(500, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'history failed' }))
            return
          }
          if (sid === 'ses_hist_bad') {
            res.writeHead(200, { 'content-type': 'application/json' })
            res.end('not-json-history')
            return
          }
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: histories[ sid ] || [] }))
          return
        }
        if (leaf === 'permission') {
          if (sid === 'ses_hist_err') {
            res.writeHead(200, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ data: [
              { id: 'perm_after_err', action: 'edit', resources: [ 'parser.go' ],
                metadata: { callID: 'call_err' } },
            ] }))
            return
          }
          if (sid === 'ses_hist_bad') {
            res.writeHead(404, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'permission not found' }))
            return
          }
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: [] }))
          return
        }
        if (leaf === 'form') {
          if (sid === 'ses_hist_err') {
            res.writeHead(200, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ data: [
              { id: 'form_after_err', title: 'After err', fields: [] },
            ] }))
            return
          }
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: leaf + ' not found' }))
          return
        }
        if (leaf === 'question') {
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: leaf + ' not found' }))
          return
        }
      }
      if (parts[ 0 ] === 'api' && parts[ 1 ] === 'session' && parts.length === 4 &&
          req.method === 'POST') {
        const sid = parts[ 2 ]
        const leaf = parts[ 3 ]

        if (leaf === 'prompt') {
          const mode = modes.prompt

          if (mode === '500') {
            res.writeHead(500, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'prompt failed' }))
            return
          }
          if (mode === 'malformed') {
            res.writeHead(200, { 'content-type': 'application/json' })
            res.end('not-json-prompt')
            return
          }
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: { id: 'msg_edge_1', sessionID: sid } }))
          return
        }
        if (leaf === 'interrupt') {
          if (modes.interrupt === '500') {
            res.writeHead(500, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'interrupt failed' }))
            return
          }
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: { interrupted: true } }))
          return
        }
      }
      if (parts[ 0 ] === 'api' && parts[ 1 ] === 'session' && parts.length === 6 &&
          req.method === 'POST' && parts[ 5 ] === 'reply') {
        const sid = parts[ 2 ]
        const kind = parts[ 3 ]
        const id = parts[ 4 ]

        if (kind === 'permission') {
          if (modes.permission === '404') {
            res.writeHead(404, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'permission reply 404', id }))
            return
          }
          if (modes.permission === '500') {
            res.writeHead(500, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'permission reply failed' }))
            return
          }
          res.writeHead(204)
          res.end()
          return
        }
        if (kind === 'form') {
          if (modes.form === '404') {
            res.writeHead(404, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'form reply 404', session: sid, id }))
            return
          }
          if (modes.form === '500') {
            res.writeHead(500, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'form reply failed' }))
            return
          }
          res.writeHead(204)
          res.end()
          return
        }
        if (kind === 'question') {
          if (modes.question === '404') {
            res.writeHead(404, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'question reply 404', session: sid, id }))
            return
          }
          if (modes.question === '500') {
            res.writeHead(500, { 'content-type': 'application/json' })
            res.end(JSON.stringify({ error: 'question reply failed' }))
            return
          }
          res.writeHead(204)
          res.end()
          return
        }
      }
      if (parts[ 0 ] === 'api' && parts[ 1 ] === 'session' && parts.length === 5 &&
          req.method === 'DELETE' && parts[ 3 ] === 'form') {
        res.writeHead(204)
        res.end()
        return
      }
      res.writeHead(404, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ error: 'not found', path: p, method: req.method }))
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
    requests,
    get sseConnected() { return sseRes != null },
    get sseStreamCount() { return sseStreamCount },
    setMode(kind, mode) {
      check(Object.prototype.hasOwnProperty.call(modes, kind), 'unknown mock mode kind: ' + kind)
      modes[ kind ] = mode
    },
    broadcast(ev) {
      check(sseRes != null, 'mock SSE not connected')
      sseRes.write('data: ' + JSON.stringify(ev) + '\n\n')
    },
    writeRaw(chunk) {
      check(sseRes != null, 'mock SSE not connected')
      sseRes.write(chunk)
    },
    async sendPartialMultiline(ev) {
      const res = sseRes

      check(res != null, 'mock SSE not connected')
      const pretty = JSON.stringify(ev, null, 2)
      const lines = [
        ': heartbeat',
        'event: ignored-by-parser',
        'id: 99',
        ...pretty.split('\n').map(l => 'data: ' + l),
      ]
      const block = lines.join('\r\n') + '\r\n\r\n'
      const buf = Buffer.from(block, 'utf8')
      let off = 0
      let i = 0

      while (off < buf.length) {
        const n = 3 + ((i * 7 + 5) % 19)
        const chunk = buf.subarray(off, off + n)

        res.write(chunk)
        off += n
        i++
        await sleep(4)
      }
    },
    dropSse() {
      check(sseRes != null, 'mock SSE not connected')
      const res = sseRes

      sseRes = null
      try { res.destroy() } catch {}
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

/* ------------------------------------------------------------------------- */
/* Main edge scenario: discovery/history/SSE/forms/questions/errors/secret    */

async function testEdgeAdapter(tempRoot) {
  const root = Path.join(tempRoot, 'edge')
  const work = Path.join(root, 'work')
  const restoreFile = Path.join(root, 'restore.json')
  const password = 'edge-http-secret-pw-7913'
  const rawPair = 'opencode:' + password
  const authB64 = Buffer.from(rawPair).toString('base64')
  const authHeader = 'Basic ' + authB64
  const secrets = [ password, authB64, authHeader, rawPair ]

  Fs.mkdirSync(work, { recursive: true })
  const realWork = Fs.realpathSync(work)
  const sessions = [
    { id: 'ses_edge', title: 'Edge Main', agent: 'build',
      location: { directory: realWork }, time: { created: 100 } },
    { id: 'ses_hist_err', title: 'Edge Hist Err', agent: 'explore',
      location: { directory: realWork }, time: { created: 200 } },
    { id: 'ses_hist_bad', title: 'Edge Hist Bad', agent: 'build',
      location: { directory: realWork }, time: { created: 300 } },
    // Duplicate session list entry: discovery must not replay it twice.
    { id: 'ses_edge', title: 'Edge Main Duplicate', agent: 'build',
      location: { directory: realWork }, time: { created: 100 } },
  ]
  const histories = {
    ses_edge: [
      { id: 'msg_c', type: 'user', sessionID: 'ses_edge', time: { created: 3000 },
        payload: { text: 'hist third' } },
      { id: 'msg_a', type: 'synthetic', sessionID: 'ses_edge', time: { created: 1000 },
        text: 'hist first', description: 'first' },
      { id: 'msg_b', type: 'user', sessionID: 'ses_edge', time: { created: 2000 },
        payload: { text: 'hist second' } },
      { id: 'msg_tie_b', type: 'synthetic', sessionID: 'ses_edge',
        time: { created: 4000 }, text: 'tie b', description: 'b' },
      { id: 'msg_tie_a', type: 'synthetic', sessionID: 'ses_edge',
        time: { created: 4000 }, text: 'tie a', description: 'a' },
      null,
      'junk-history-entry',
    ],
  }
  const mock = startEdgeMock({
    auth: authHeader, password, work, sessions, histories, sseFailuresLeft: 1,
  })
  const port = await mock.ready
  const svc = await openService(work, [
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'EDGE_MOCK_AUTH',
  ], {
    role: 'command', contextId: 'ctx-m6t11-edge', restoreFile,
    env: { EDGE_MOCK_AUTH: rawPair },
  })
  let closed = false

  try {
    // Explicit attach: history ordering + history error tolerance + per-session
    // permission/form/question loads continuing after history failures.
    let attachState = await svc.request('state')
    for (const sid of [ 'ses_edge', 'ses_hist_err', 'ses_hist_bad' ]) {
      const att = await svc.request('code-session', {
        action: 'attach', session: sid, base_seq: attachState.seq,
      })

      check(att.ok === true && att.attached === true && att.session_id === sid,
        'explicit attach ' + sid + ' failed: ' + JSON.stringify(att).slice(0, 400))
      attachState = await svc.request('state')
    }
    let view = await waitUntil(async () => {
      const r = await svc.request('view')
      const edge = findView(r.view, 'ses_edge')
      const histErr = findView(r.view, 'ses_hist_err')
      const histBad = findView(r.view, 'ses_hist_bad')

      if (!edge || !histErr || !histBad)
        return null
      const ids = (edge.external.parts || []).map(p => p.id)

      if (!ids.includes('msg_c'))
        return null
      if (!histErr.external.pending_question ||
          histErr.external.pending_question.id !== 'form_after_err')
        return null
      if (!histErr.external.pending_permission ||
          histErr.external.pending_permission.id !== 'perm_after_err')
        return null
      return r.view
    }, 'explicit attach + history ordering/errors', 6000, 20)

    check(view.views.filter(v => v.kind === 'external-stream').length === 3 &&
      view.domain.sessions.length === 3 &&
      sessionViews(view, 'ses_edge').length === 1,
      'discovery duplicate/error session views mismatch: ' +
      JSON.stringify({ views: view.views.filter(v => v.kind === 'external-stream').map(v => v.external.session_id),
        sessions: view.domain.sessions.map(s => s.id) }))
    const edge = findView(view, 'ses_edge')

    check(edge.external.title === 'Edge Main' && edge.title === 'Code: Edge Main',
      'duplicate discovery entry overwrote title: ' + JSON.stringify(edge.external).slice(0, 300))
    check(edge.external.parts.map(p => p.id).join(',') ===
      'msg_a,msg_b,msg_c,msg_tie_a,msg_tie_b',
      'history part ordering mismatch: ' + JSON.stringify(edge.external.parts.map(p => p.id)))
    check(edge.external.parts.map(p => p.type + ':' + p.text).join('|') ===
      'synthetic:hist first|user:hist second|user:hist third|synthetic:tie a|synthetic:tie b',
      'history part content ordering mismatch: ' +
      JSON.stringify(edge.external.parts.map(p => p.type + ':' + p.text)))
    const histEdgeReqs = mock.requests.filter(r => r.method === 'GET' &&
      r.path === '/api/session/ses_edge/message')

    check(histEdgeReqs.length === 1,
      'duplicate discovery entry replayed history ' + histEdgeReqs.length + ' times')
    check(mock.requests.filter(r => r.method === 'GET' &&
      r.path === '/api/session/ses_hist_err/form').length >= 1 &&
      mock.requests.filter(r => r.method === 'GET' &&
      r.path === '/api/session/ses_hist_err/question').length >= 1,
      'loads after history error did not run')
    check(findView(view, 'ses_hist_err').external.parts.length === 0 &&
      findView(view, 'ses_hist_bad').external.parts.length === 0,
      'history error session unexpectedly got parts')

    await waitUntil(() => mock.sseConnected && mock.sseStreamCount >= 1,
      'SSE connected after 500 retry', 5000, 10)
    const sseReqs = mock.requests.filter(r => r.method === 'GET' && r.path === '/api/event')

    check(sseReqs.length >= 2 && sseReqs[ 1 ].at - sseReqs[ 0 ].at >= 250,
      'SSE 500 retry/backoff not observed: ' + JSON.stringify(sseReqs.map(r => r.at)))

    // Duplicate session.created on SSE must not duplicate or bump seq.
    const beforeDup = await svc.request('view')

    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_edge', title: 'Edge Main', agent: 'build',
    } })
    await sleep(300)
    const afterDup = await svc.request('view')

    check(afterDup.seq === beforeDup.seq &&
      sessionViews(afterDup.view, 'ses_edge').length === 1 &&
      afterDup.view.views.filter(v => v.kind === 'external-stream').length === 3 &&
      afterDup.view.domain.sessions.length === 3,
      'duplicate session.created was not de-duped: ' +
      JSON.stringify({ before: beforeDup.seq, after: afterDup.seq }))

    // Partial/multiline/chunked SSE, split UTF-8, and malformed event recovery.
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_edge', assistantMessageID: 'msg_sse', ordinal: 0,
    } })
    await mock.sendPartialMultiline({
      type: 'session.text.ended',
      data: {
        sessionID: 'ses_edge', assistantMessageID: 'msg_sse', ordinal: 0,
        text: 'multi\nline ✓',
      },
    })
    mock.writeRaw('data: {not valid json\n\n')
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_edge', assistantMessageID: 'msg_after', ordinal: 0,
    } })
    mock.broadcast({ type: 'session.text.delta', data: {
      sessionID: 'ses_edge', assistantMessageID: 'msg_after', ordinal: 0,
      delta: 'still alive',
    } })
    await waitUntil(async () => {
      const r = await svc.request('view')
      const e = findView(r.view, 'ses_edge')

      if (!e)
        return false
      const p1 = e.external.parts.find(p => p.id === 'msg_sse:text:0')
      const p2 = e.external.parts.find(p => p.id === 'msg_after:text:0')

      return p1 && p1.text === 'multi\nline ✓' &&
        p2 && p2.text === 'still alive'
    }, 'partial/multiline/chunked SSE + malformed recovery', 6000, 20)

    // Reconnect after abrupt stream drop and deliver subsequent events.
    const streamsBeforeDrop = mock.sseStreamCount

    mock.dropSse()
    await waitUntil(() => mock.sseStreamCount >= streamsBeforeDrop + 1 &&
      mock.sseConnected, 'SSE reconnect after drop', 6000, 20)
    const sseAfterDrop = mock.requests.filter(r => r.method === 'GET' && r.path === '/api/event')

    check(sseAfterDrop.length >= 3,
      'SSE reconnect did not issue a new /api/event request')
    mock.broadcast({ type: 'session.text.delta', data: {
      sessionID: 'ses_edge', assistantMessageID: 'msg_after', ordinal: 0,
      delta: ' reconnected',
    } })
    await waitUntil(async () => {
      const r = await svc.request('view')
      const e = findView(r.view, 'ses_edge')
      const p = e && e.external.parts.find(x => x.id === 'msg_after:text:0')

      return p && p.text === 'still alive reconnected'
    }, 'event after SSE reconnect', 6000, 20)
    console.log('opencode-http-edge-check: PASS 500/backoff/partial-multiline SSE/duplicate de-dupe/reconnect/history')

    // Form: discovery GET 404 tolerated above; answer POST 404 -> structured
    // adapter_error with no mutation; success clears pending.
    mock.broadcast({ type: 'form.created', data: {
      sessionID: 'ses_edge',
      form: {
        id: 'frm_edge', title: 'Edge form',
        fields: [
          { key: 'scope', title: 'Scope', description: 'Which?', type: 'multiselect',
            options: [ { value: 'a', label: 'A' }, { value: 'b', label: 'B' } ] },
          { key: 'note', title: 'Note', description: 'Details?', type: 'string' },
        ],
      },
    } })
    await waitUntil(async () => {
      const r = await svc.request('view')
      const e = findView(r.view, 'ses_edge')

      return e && e.external.pending_question &&
        e.external.pending_question.id === 'frm_edge' &&
        e.external.pending_question.fields.length === 2
    }, 'form pending', 4000, 10)
    const formAnswer = { scope: [ 'a', 'b' ], note: 'hi' }

    mock.setMode('form', '404')
    const beforeFormFail = await svc.request('state')
    let r = await svc.request('code-question', {
      session: 'ses_edge', form_id: 'frm_edge', answer: formAnswer,
      base_seq: beforeFormFail.seq,
    })

    check(r.ok === false && r.code === 'adapter_error' &&
      r.adapter === 'http-opencode' && r.op === 'code-question' &&
      r.session_id === 'ses_edge' && r.seq === beforeFormFail.seq &&
      typeof r.error === 'string' && r.error.includes('HTTP 404'),
      'form 404 adapter_error mismatch: ' + JSON.stringify(r).slice(0, 400))
    let afterFail = await svc.request('state')

    check(afterFail.seq === beforeFormFail.seq &&
      afterFail.state === beforeFormFail.state &&
      afterFail.frame === beforeFormFail.frame &&
      JSON.stringify(afterFail.view) === JSON.stringify(beforeFormFail.view) &&
      findView(afterFail.view, 'ses_edge').external.pending_question.id === 'frm_edge',
      'form 404 failure mutated seq/view/state')
    let formReqs = mock.requests.filter(x => x.method === 'POST' &&
      x.path === '/api/session/ses_edge/form/frm_edge/reply')

    check(formReqs.length === 1 && formReqs[ 0 ].auth === authHeader &&
      sameJson(formReqs[ 0 ].body, { answer: formAnswer }),
      'form reply request payload mismatch: ' + JSON.stringify(formReqs[ 0 ]))
    mock.setMode('form', 'ok')
    let cur = await svc.request('view')
    r = await svc.request('code-question', {
      session: 'ses_edge', form_id: 'frm_edge', answer: formAnswer,
      base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'session.form.reply' &&
      r.request_id === 'frm_edge' && sameJson(r.answer, formAnswer) &&
      r.seq === cur.seq + 1,
      'form reply success mismatch: ' + JSON.stringify(r).slice(0, 400))
    cur = await svc.request('view')
    check(!findView(cur.view, 'ses_edge').external.pending_question,
      'form reply success did not clear pending question')

    // Question v2: multi-field array answer payload shape; 404 no mutation;
    // success clears pending.
    mock.broadcast({ type: 'question.v2.asked', data: {
      sessionID: 'ses_edge', id: 'q_edge',
      questions: [
        { header: 'Targets', question: 'Which targets?', custom: true, multiple: true,
          options: [ { label: 'Unit', description: 'u' }, { label: 'E2E', description: 'e' } ] },
        { header: 'Note', question: 'Add a note?', custom: true },
        { header: 'Extra', question: 'Optional extras?' },
      ],
    } })
    await waitUntil(async () => {
      const rv = await svc.request('view')
      const e = findView(rv.view, 'ses_edge')
      const q = e && e.external.pending_question

      return q && q.id === 'q_edge' && q.fields.length === 3
    }, 'multi-field question pending', 4000, 10)
    cur = await svc.request('view')
    const qv = findView(cur.view, 'ses_edge').external.pending_question

    check(qv.fields.map(f => f.key).join(',') === 'Targets,Note,Extra' &&
      qv.fields[ 0 ].multiple === true && qv.fields[ 0 ].options.length === 2 &&
      qv.fields[ 0 ].options[ 0 ].label === 'Unit',
      'question v2 fields mismatch: ' + JSON.stringify(qv).slice(0, 400))
    const qAnswer = { Targets: [ 'Unit', 'E2E' ], Note: 'ship it' }
    const expectedQPayload = { answers: [ [ 'Unit', 'E2E' ], [ 'ship it' ], [] ] }

    mock.setMode('question', '404')
    const beforeQFail = await svc.request('state')
    r = await svc.request('code-question', {
      session: 'ses_edge', form_id: 'q_edge', answer: qAnswer,
      base_seq: beforeQFail.seq,
    })
    check(r.ok === false && r.code === 'adapter_error' &&
      r.adapter === 'http-opencode' && r.op === 'code-question' &&
      r.session_id === 'ses_edge' && r.seq === beforeQFail.seq &&
      typeof r.error === 'string' && r.error.includes('HTTP 404'),
      'question 404 adapter_error mismatch: ' + JSON.stringify(r).slice(0, 400))
    afterFail = await svc.request('state')
    check(afterFail.seq === beforeQFail.seq &&
      afterFail.state === beforeQFail.state &&
      afterFail.frame === beforeQFail.frame &&
      JSON.stringify(afterFail.view) === JSON.stringify(beforeQFail.view) &&
      findView(afterFail.view, 'ses_edge').external.pending_question.id === 'q_edge',
      'question 404 failure mutated seq/view/state')
    let qReqs = mock.requests.filter(x => x.method === 'POST' &&
      x.path === '/api/session/ses_edge/question/q_edge/reply')

    check(qReqs.length === 1 && qReqs[ 0 ].auth === authHeader &&
      sameJson(qReqs[ 0 ].body, expectedQPayload),
      'question multi-field answers payload mismatch: ' + JSON.stringify(qReqs[ 0 ]))
    mock.setMode('question', 'ok')
    cur = await svc.request('view')
    r = await svc.request('code-question', {
      session: 'ses_edge', form_id: 'q_edge', answer: qAnswer,
      base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'question.reply' &&
      r.request_id === 'q_edge' && sameJson(r.answer, qAnswer) &&
      r.seq === cur.seq + 1,
      'question reply success mismatch: ' + JSON.stringify(r).slice(0, 400))
    cur = await svc.request('view')
    check(!findView(cur.view, 'ses_edge').external.pending_question,
      'question reply success did not clear pending question')
    qReqs = mock.requests.filter(x => x.method === 'POST' &&
      x.path === '/api/session/ses_edge/question/q_edge/reply')
    check(qReqs.length === 2 && sameJson(qReqs[ 1 ].body, expectedQPayload),
      'question retry payload mismatch: ' + JSON.stringify(qReqs[ 1 ]))

    // Permission reply failure keeps pending permission/state unchanged.
    mock.broadcast({ type: 'permission.v2.asked', data: {
      id: 'perm_edge', sessionID: 'ses_edge', action: 'edit',
      resources: [ 'parser.go' ], metadata: { callID: 'call_edge' },
    } })
    await waitUntil(async () => {
      const rv = await svc.request('view')
      const e = findView(rv.view, 'ses_edge')

      return e && e.external.pending_permission &&
        e.external.pending_permission.id === 'perm_edge'
    }, 'pending permission', 4000, 10)
    mock.setMode('permission', '500')
    const beforePermFail = await svc.request('state')
    r = await svc.request('code-permission', {
      session: 'ses_edge', request_id: 'perm_edge', decision: 'once',
      base_seq: beforePermFail.seq,
    })
    check(r.ok === false && r.code === 'adapter_error' &&
      r.adapter === 'http-opencode' && r.op === 'code-permission' &&
      r.session_id === 'ses_edge' && r.seq === beforePermFail.seq &&
      typeof r.error === 'string' && r.error.includes('HTTP 500'),
      'permission 500 adapter_error mismatch: ' + JSON.stringify(r).slice(0, 400))
    afterFail = await svc.request('state')
    check(afterFail.seq === beforePermFail.seq &&
      afterFail.state === beforePermFail.state &&
      afterFail.frame === beforePermFail.frame &&
      JSON.stringify(afterFail.view) === JSON.stringify(beforePermFail.view) &&
      findView(afterFail.view, 'ses_edge').external.pending_permission.id === 'perm_edge',
      'permission failure mutated seq/view/state')
    const permReqs = mock.requests.filter(x => x.method === 'POST' &&
      x.path === '/api/session/ses_edge/permission/perm_edge/reply')

    check(permReqs.length === 1 && sameJson(permReqs[ 0 ].body, { decision: 'once' }),
      'permission reply payload mismatch: ' + JSON.stringify(permReqs[ 0 ]))
    mock.setMode('permission', 'ok')
    cur = await svc.request('view')
    r = await svc.request('code-permission', {
      session: 'ses_edge', request_id: 'perm_edge', decision: 'once',
      base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'permission.reply' &&
      r.request_id === 'perm_edge' && r.decision === 'once' &&
      r.seq === cur.seq + 1,
      'permission reply success mismatch: ' + JSON.stringify(r).slice(0, 400))
    cur = await svc.request('view')
    check(!findView(cur.view, 'ses_edge').external.pending_permission,
      'permission reply success did not clear pending permission')

    // 500 / malformed / null / 401 / echoing-secret responses on create:
    // structured adapter_error, no mutation, no secret leak.
    for (const [ mode, label ] of [
      [ '500', '500' ],
      [ 'malformed', 'malformed JSON' ],
      [ 'null', 'null JSON' ],
      [ '401', '401' ],
      [ 'echo-secret', 'echoing secret' ],
    ]) {
      mock.setMode('create', mode)
      const before = await svc.request('state')
      const failed = await svc.request('code-session', {
        title: 'Should fail ' + label, base_seq: before.seq,
      })

      check(failed.ok === false && failed.code === 'adapter_error' &&
        failed.adapter === 'http-opencode' && failed.op === 'code-session' &&
        failed.seq === before.seq && typeof failed.error === 'string' &&
        failed.error.length > 0,
        'create ' + label + ' error mismatch: ' + JSON.stringify(failed).slice(0, 400))
      if (mode === '500' || mode === '401' || mode === 'echo-secret')
        check(failed.error.includes('HTTP ' + (mode === 'echo-secret' ? '500' : mode)),
          'create ' + label + ' HTTP status missing from error: ' + failed.error)
      if (mode === 'malformed' || mode === 'null')
        check(/invalid JSON/i.test(failed.error),
          'create ' + label + ' invalid JSON error missing: ' + failed.error)
      const after = await svc.request('state')

      check(after.seq === before.seq && after.state === before.state &&
        after.frame === before.frame &&
        JSON.stringify(after.view) === JSON.stringify(before.view) &&
        sessionViews(after.view, 'ses_created_edge').length === 0,
        'create ' + label + ' failure mutated seq/view/state')
      check(!secretLeaked(JSON.stringify(failed), secrets),
        'create ' + label + ' adapter_error leaked secret: ' + failed.error)
    }
    const createReqs = mock.requests.filter(x => x.method === 'POST' && x.path === '/api/session')

    check(createReqs.length >= 5 &&
      createReqs.every(x => x.auth === authHeader),
      'create requests missing expected auth header')

    // Prompt 500 / malformed JSON failures keep view/state/seq unchanged.
    for (const [ mode, label ] of [
      [ '500', '500' ],
      [ 'malformed', 'malformed JSON' ],
    ]) {
      mock.setMode('prompt', mode)
      const before = await svc.request('state')
      const failed = await svc.request('code-prompt', {
        session: 'ses_edge', text: 'fail prompt ' + label, base_seq: before.seq,
      })

      check(failed.ok === false && failed.code === 'adapter_error' &&
        failed.adapter === 'http-opencode' && failed.op === 'code-prompt' &&
        failed.session_id === 'ses_edge' && failed.seq === before.seq &&
        typeof failed.error === 'string' && failed.error.length > 0,
        'prompt ' + label + ' error mismatch: ' + JSON.stringify(failed).slice(0, 400))
      const after = await svc.request('state')

      check(after.seq === before.seq && after.state === before.state &&
        after.frame === before.frame &&
        JSON.stringify(after.view) === JSON.stringify(before.view) &&
        findView(after.view, 'ses_edge').external.prompt.active === false,
        'prompt ' + label + ' failure mutated seq/view/state')
    }
    mock.setMode('prompt', 'ok')
    cur = await svc.request('view')
    let ok = await svc.request('code-prompt', {
      session: 'ses_edge', text: 'edge prompt ok', base_seq: cur.seq,
    })

    check(ok.ok === true && ok.action === 'session.prompt' &&
      ok.submission_id === 'msg_edge_1' && ok.delivery === 'queue' &&
      ok.seq === cur.seq + 1,
      'prompt success mismatch: ' + JSON.stringify(ok).slice(0, 400))
    let edgeNow = findView(ok.view, 'ses_edge')

    check(edgeNow.external.prompt.last === 'edge prompt ok' &&
      edgeNow.external.prompt.last_id === 'msg_edge_1' &&
      edgeNow.external.prompt.active === true &&
      edgeNow.external.status === 'busy',
      'prompt success view state mismatch: ' + JSON.stringify(edgeNow.external.prompt))
    const promptReqs = mock.requests.filter(x => x.method === 'POST' &&
      x.path === '/api/session/ses_edge/prompt')

    check(promptReqs.some(x => x.body && x.body.text === 'edge prompt ok' &&
      x.body.delivery === 'queue' && x.auth === authHeader),
      'prompt request payload/auth mismatch')

    // Interrupt 500 failure no mutation.
    mock.setMode('interrupt', '500')
    const beforeInt = await svc.request('state')
    const failedInt = await svc.request('code-interrupt', {
      session: 'ses_edge', base_seq: beforeInt.seq,
    })

    check(failedInt.ok === false && failedInt.code === 'adapter_error' &&
      failedInt.adapter === 'http-opencode' && failedInt.op === 'code-interrupt' &&
      failedInt.seq === beforeInt.seq && failedInt.error.includes('HTTP 500'),
      'interrupt 500 adapter_error mismatch: ' + JSON.stringify(failedInt).slice(0, 400))
    const afterInt = await svc.request('state')

    check(afterInt.seq === beforeInt.seq && afterInt.state === beforeInt.state &&
      afterInt.frame === beforeInt.frame &&
      JSON.stringify(afterInt.view) === JSON.stringify(beforeInt.view) &&
      findView(afterInt.view, 'ses_edge').external.prompt.active === true &&
      findView(afterInt.view, 'ses_edge').external.status === 'busy',
      'interrupt failure mutated seq/view/state')

    // Successful create after failures; verify request shape/auth and restore.
    mock.setMode('create', 'ok')
    cur = await svc.request('view')
    const created = await svc.request('code-session', {
      title: 'Edge Created', agent: 'explore', base_seq: cur.seq,
    })

    check(created.ok === true && created.created === true &&
      created.session_id === 'ses_created_edge' && created.title === 'Edge Created' &&
      created.agent === 'explore' && created.adapter === 'http-opencode' &&
      created.action === 'session.create' && created.seq === cur.seq + 1 &&
      created.focus === created.view_id,
      'create success mismatch: ' + JSON.stringify(created).slice(0, 400))
    const createdView = findView(created.view, 'ses_created_edge')

    check(createdView && createdView.title === 'Code: Edge Created' &&
      createdView.external.title === 'Edge Created' &&
      createdView.external.agent === 'explore' &&
      created.view.views.filter(v => v.kind === 'external-stream').length === 4,
      'create success view mismatch')
    const lastCreate = mock.requests.filter(x => x.method === 'POST' &&
      x.path === '/api/session').slice(-1)[ 0 ]

    check(lastCreate && lastCreate.auth === authHeader &&
      lastCreate.body && lastCreate.body.location &&
      lastCreate.body.location.directory === realWork &&
      lastCreate.body.title === 'Edge Created' &&
      lastCreate.body.agent === 'explore',
      'create success request mismatch: ' + JSON.stringify(lastCreate))

    // Restore save + final secret non-leak across responses/logs/state/restore.
    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreFile),
      'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    check((Fs.statSync(restoreFile).mode & 0o777) === 0o600,
      'restore file mode not 0600')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const restore = JSON.parse(restoreText)

    check(restore.domain && Array.isArray(restore.domain.sessions) &&
      restore.domain.sessions.some(s => s.id === 'ses_edge' && s.title === 'Edge Main') &&
      restore.domain.sessions.some(s => s.id === 'ses_hist_err') &&
      restore.domain.sessions.some(s => s.id === 'ses_hist_bad') &&
      restore.domain.sessions.some(s => s.id === 'ses_created_edge' &&
        s.title === 'Edge Created') &&
      restore.refs && Array.isArray(restore.refs.containers) &&
      restore.refs.containers.some(c => c.session === 'ses_created_edge' &&
        c.adapter === 'http-opencode'),
      'restore-save missing edge session refs: ' + restoreText.slice(0, 500))
    const finalState = await svc.request('state')

    check(!secretLeaked(svc.s.allRaw.join('\n'), secrets),
      'secret leaked into service responses')
    check(!secretLeaked(svc.s.stderr, secrets),
      'secret leaked into service stderr')
    check(!secretLeaked(finalState.state, secrets) &&
      !secretLeaked(finalState.frame, secrets) &&
      !secretLeaked(JSON.stringify(finalState.view), secrets),
      'secret leaked into state/frame/view')
    check(!secretLeaked(restoreText, secrets),
      'secret leaked into restore file')
    await svc.s.close()
    closed = true
    console.log('opencode-http-edge-check: PASS 500/malformed JSON/optional GET 404/multi-field answers/adapter_error no-mutation/secret non-leak')
  }
  finally {
    if (!closed)
      await closeService(svc)
    await mock.close()
  }
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-opencode-http-edge-'))

  try {
    await testAuthFailureAndBackoff(tempRoot)
    await testEdgeAdapter(tempRoot)
    console.log('opencode-http-edge-check: PASS all M6-T11 live HTTP/SSE adapter edge checks')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('opencode-http-edge-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
