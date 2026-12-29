#!/usr/bin/env node

// M8 opencode session discovery scope, explicit attach and diagnostics checks:
// - --opencode-import-limit N bounds automatic fresh discovery/import
//   deterministically (main-first/time) and 0 disables discovery/import;
// - restored session IDs still reattach regardless of the import limit;
// - code-session action:"attach" fetches metadata/history/permissions/forms/
//   questions, creates/focuses one view idempotently, and reports
//   seq/audit/publish and structured errors with no mutation;
// - fixture attach supports known events/extraSessions and adapter selectors;
// - lifecycle status / adapters expose sanitized discovery/SSE diagnostics and
//   never leak tokens, auth headers, URL userinfo or raw secrets.

import { spawn, spawnSync } from './test-spawn.mjs'
import { deepStrictEqual } from 'node:assert'
import Fs from 'node:fs'
import Http from 'node:http'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] ||
  Path.join(logicDir, '.build', 'trich-service'))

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
      fail('timed out waiting for ' + desc)
    await sleep(intervalMs)
  }
}

function assertNoSecrets(text, secrets, label) {
  for (const secret of secrets) {
    if (secret && text.includes(secret))
      fail(label + ' leaked ' + secret)
  }
}

function tempRoot(label) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  return Fs.mkdtempSync(Path.join(base, 'trich-scope-' + label + '-'))
}

function makeWork(root, label) {
  const work = Path.join(root, label)

  Fs.mkdirSync(work, { recursive: true })
  return work
}

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

function findExternalViews(view, sessionId, adapterId) {
  if (!view || !Array.isArray(view.views))
    return []
  return view.views.filter(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId &&
    (adapterId === undefined || v.external.adapter_id === adapterId))
}

function findExternalView(view, sessionId, adapterId) {
  return findExternalViews(view, sessionId, adapterId)[ 0 ] || null
}

class StdioSession {
  constructor(args, env) {
    this.stdout = ''
    this.stderr = ''
    this.lines = []
    this.waiters = []
    this.fatal = null
    this.exited = null
    this.buf = ''
    this.child = spawn(binary, args, {
      env: env ? { ...Process.env, ...env } : Process.env,
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.child.stdin.on('error', () => {})
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => {
      this.buf += chunk
      let idx

      while ((idx = this.buf.indexOf('\n')) >= 0) {
        const raw = this.buf.slice(0, idx).trim()

        this.buf = this.buf.slice(idx + 1)
        if (raw.length == 0)
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        this.lines.push(value)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
    this.child.on('error', err => {
      this.fatal = err
      this.wake()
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
        continue
      }
      if (this.fatal) {
        this.waiters.splice(i, 1)
        i--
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
      const w = { pred, resolve: v => { clearTimeout(timer); resolve(v) },
        reject: e => { clearTimeout(timer); reject(e) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc +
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
    return await this.exitPromise
  }

  kill() {
    if (this.exited == null)
      this.child.kill('SIGKILL')
  }
}

async function openService(work, adapterArgs, opts = {}) {
  const role = opts.role || 'command'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...adapterArgs,
    '--context-id', opts.contextId || 'ctx-scope',
    '--role', role,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const s = new StdioSession(args, opts.env)
  let counter = 0
  const request = async (op, fields = {}, timeoutMs) => {
    if (typeof op !== 'string')
      return await s.request(op, timeoutMs)
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields }, timeoutMs)
  }
  const hello = await request('hello', {
    protocol: 'trich-context', protocol_version: 1, role,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { s, request, hello, args }
}

async function closeService(svc) {
  if (!svc || !svc.s)
    return
  if (svc.s.exited == null) {
    try {
      await svc.s.close()
    }
    catch {
      svc.s.kill()
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

function startMock(opts = {}) {
  const sockets = new Set()
  const requests = []
  let sseRes = null
  let sseConnected = false
  let sseConnections = 0
  let sessions = (opts.sessions || []).slice()
  const histories = opts.histories || {}
  const permissions = opts.permissions || {}
  const forms = opts.forms || {}
  const questions = opts.questions || {}
  const metadataFailIds = new Set(opts.metadataFailIds || [])
  let authExpected = opts.auth || ''
  let discoveryMode = opts.discoveryMode || 'ok'
  let sseMode = opts.sseMode || 'ok'
  let leakError = opts.leakError === true
  let base = ''

  const server = Http.createServer((req, res) => {
    const u = new URL(req.url, 'http://127.0.0.1')
    const p = u.pathname
    const auth = req.headers.authorization || ''

    requests.push({
      method: req.method, path: p, query: u.search, auth, at: Date.now(),
    })
    req.resume()
    req.on('end', () => {
      const json = (obj, status = 200) => {
        res.writeHead(status, { 'content-type': 'application/json' })
        res.end(JSON.stringify(obj))
      }
      const leakBody = (status, tag) => {
        const body = {
          _tag: tag,
          message: 'Authentication required',
          auth,
          target: base,
          url: 'http://leak-user:URLPASS_LEAK@127.0.0.1/api',
          header: 'Authorization: Bearer LEAK_BEARER',
        }

        json(body, status)
      }
      if (authExpected && auth !== authExpected) {
        if (leakError)
          return leakBody(401, 'UnauthorizedError')
        return json({ _tag: 'UnauthorizedError', message: 'Authentication required' }, 401)
      }
      if (req.method === 'GET' && p === '/api/event') {
        if (sseMode == '401')
          return leakError ? leakBody(401, 'SseUnauthorized') :
            json({ error: 'unauthorized' }, 401)
        if (sseMode == '500')
          return json({ error: 'internal SSE failure' }, 500)
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        sseRes = res
        sseConnected = true
        sseConnections++
        res.on('close', () => {
          if (sseRes === res) {
            sseRes = null
            sseConnected = false
          }
        })
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        if (discoveryMode == '401')
          return leakError ? leakBody(401, 'DiscoveryUnauthorized') :
            json({ error: 'unauthorized' }, 401)
        if (discoveryMode == '500')
          return json({ error: 'discovery failed' }, 500)
        return json({ data: sessions })
      }
      const mSession = p.match(/^\/api\/session\/([^/]+)$/)

      if (req.method === 'GET' && mSession) {
        const sid = decodeURIComponent(mSession[ 1 ])

        if (metadataFailIds.has(sid))
          return leakError ? leakBody(500, 'MetadataFailure') :
            json({ error: 'metadata failed' }, 500)
        const session = sessions.find(s => s.id === sid)

        if (!session)
          return json({ error: 'session not found' }, 404)
        return json({ data: session })
      }
      const mSub = p.match(/^\/api\/session\/([^/]+)\/(message|permission|form|question)$/)

      if (req.method === 'GET' && mSub) {
        const sid = decodeURIComponent(mSub[ 1 ])
        const kind = mSub[ 2 ]

        if (!sessions.some(s => s.id === sid))
          return json({ error: 'session not found' }, 404)
        if (kind == 'message')
          return json({ data: histories[ sid ] || [] })
        if (kind == 'permission')
          return json({ data: permissions[ sid ] || [] })
        if (kind == 'form')
          return json({ data: forms[ sid ] || [] })
        if (kind == 'question')
          return json({ data: questions[ sid ] || [] })
      }
      json({ error: 'not found', method: req.method, path: p }, 404)
    })
  })
  server.on('connection', sock => {
    sockets.add(sock)
    sock.on('close', () => sockets.delete(sock))
  })
  return new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => {
      base = 'http://127.0.0.1:' + server.address().port
      resolve({
        get base() { return base },
        requests,
        get sseConnected() { return sseConnected },
        get sseConnections() { return sseConnections },
        setSessions(list) { sessions = list.slice() },
        setAuth(value) { authExpected = value || '' },
        setDiscoveryMode(mode) { discoveryMode = mode },
        setSSEMode(mode) { sseMode = mode },
        setLeakError(v) { leakError = v === true },
        failMetadata(id) { metadataFailIds.add(id) },
        clearMetadataFail(id) { metadataFailIds.delete(id) },
        async close() {
          for (const s of sockets) {
            try { s.destroy() } catch {}
          }
          await new Promise(done => server.close(done))
        },
      })
    })
  })
}

async function closedPortBase() {
  const srv = Net.createServer()

  await new Promise((resolve, reject) => {
    srv.once('error', reject)
    srv.listen(0, '127.0.0.1', resolve)
  })
  const port = srv.address().port

  await new Promise(resolve => srv.close(resolve))
  return 'http://127.0.0.1:' + port
}

async function adapterDiag(svc) {
  const st = await svc.request('lifecycle', { action: 'status' })

  if (!st || st.ok !== true)
    return null
  const fromList = Array.isArray(st.adapters) && st.adapters.length > 0 ?
    st.adapters[ 0 ] : null
  const d = st.adapter_diagnostics || fromList

  if (!d)
    return null
  return { st, d }
}

async function waitDiag(svc, pred, desc, timeoutMs = 5000) {
  return await waitUntil(async () => {
    const got = await adapterDiag(svc)

    if (got && pred(got.d, got.st))
      return got
    return null
  }, desc, timeoutMs, 15)
}

function sessionList(sessions, work) {
  const real = Fs.realpathSync(work)

  return sessions.map(s => ({ ...s, location: { directory: real } }))
}

/* ------------------------------------------------------------------------- */
/* 1. Bounded discovery/import limit                                          */

async function testImportLimit(tempRoot) {
  const work = makeWork(tempRoot, 'limit-work')
  const sessions = sessionList([
    { id: 'ses_a', title: 'A', agent: 'build', time: { created: 30 } },
    { id: 'ses_b', title: 'B', agent: 'build', time: { created: 10 } },
    { id: 'ses_c', title: 'C', agent: 'build', time: { created: 20 } },
    { id: 'ses_child1', title: 'Child 1', agent: 'explore', parentID: 'ses_b',
      time: { created: 1 } },
    { id: 'ses_child2', title: 'Child 2', agent: 'explore', parentID: 'ses_a',
      time: { created: 2 } },
  ], work)
  const histories = {
    ses_a: [ { id: 'msg_a1', type: 'user', sessionID: 'ses_a',
      time: { created: 100 }, payload: { text: 'old history A' } } ],
  }
  const mock = await startMock({ sessions, histories })
  const svc = await openService(work, [
    '--opencode-url', mock.base, '--opencode-import-limit', '3',
  ], { contextId: 'ctx-limit' })

  try {
    const got = await waitDiag(svc, d =>
      d.sessions_imported === 3 && d.sessions_discovered === 5 &&
      d.sessions_skipped === 2 && d.import_limit === 3,
    'import limit diagnostics')
    const view = (await svc.request('view')).view
    const ids = view.domain.sessions.map(s => s.id)

    expectEqual(ids, [ 'ses_b', 'ses_c', 'ses_a' ],
      'import limit deterministic main-first/time order')
    check(view.views.filter(v => v.kind === 'external-stream').length === 3 &&
      findExternalView(view, 'ses_child1') == null &&
      findExternalView(view, 'ses_child2') == null,
      'import limit imported wrong count: ' + JSON.stringify(ids))
    check(mock.requests.some(r => r.method === 'GET' && r.path === '/api/session' &&
      r.query.includes('limit=3')),
      'discovery did not request bounded limit query')
    check(got.st.adapter_diagnostics.state === 'ok' &&
      got.st.adapter_sessions_imported === 3 &&
      Array.isArray(got.st.adapters) && got.st.adapters.length === 1,
      'lifecycle status diagnostics mismatch: ' + JSON.stringify(got.st).slice(0, 500))
    await closeService(svc)
    console.log('opencode-session-scope-check: PASS import limit N exact/deterministic/diagnostics')
  }
  finally {
    await closeService(svc)
    await mock.close()
  }
}

async function testImportLimitZeroAndAttach(tempRoot) {
  const work = makeWork(tempRoot, 'zero-work')
  const sessions = sessionList([
    { id: 'ses_a', title: 'Alpha', agent: 'build', time: { created: 10 } },
    { id: 'ses_fail', title: 'Fail', agent: 'build', time: { created: 20 } },
    { id: 'ses_extra', title: 'Extra', agent: 'explore', time: { created: 30 } },
  ], work)
  const histories = {
    ses_a: [
      { id: 'msg_u2', type: 'user', sessionID: 'ses_a', time: { created: 200 },
        payload: { text: 'second' } },
      { id: 'msg_u1', type: 'user', sessionID: 'ses_a', time: { created: 100 },
        payload: { text: 'first' } },
    ],
  }
  const permissions = {
    ses_a: [ { id: 'perm_a', action: 'edit', resources: [ 'notes.txt' ] } ],
  }
  const forms = {
    ses_a: [ { id: 'form_a', title: 'Form A', fields: [] } ],
  }
  const questions = {
    ses_a: [ { id: 'q_a', questions: [ { header: 'Pick', question: 'Which?',
      options: [ { label: 'One', value: 'one' } ] } ] } ],
  }
  const mock = await startMock({ sessions, histories, permissions, forms, questions })
  const svc = await openService(work, [
    '--opencode-url', mock.base, '--opencode-import-limit', '0',
  ], { contextId: 'ctx-zero' })
  const reqStart = mock.requests.length

  try {
    await waitUntil(() => mock.sseConnected, 'limit 0 SSE connected', 3000, 10)
    await sleep(120)
    const state0 = await svc.request('state')

    check(state0.ok === true && state0.view.views.length === 0 &&
      state0.view.domain.sessions.length === 0,
      'limit 0 imported sessions: ' + JSON.stringify(state0.view).slice(0, 400))
    check(mock.requests.slice(reqStart).every(r => r.path !== '/api/session'),
      'limit 0 issued automatic discovery request')
    const got = await waitDiag(svc, d => d.import_limit === 0 &&
      d.sessions_imported === 0 && d.sessions_discovered === 0 &&
      d.sessions_skipped === 0, 'limit 0 diagnostics')
    const before = await svc.request('state')
    const attached = await svc.request('code-session', {
      action: 'attach', session: 'ses_a', base_seq: before.seq,
      source: 'agent', actor: 'scope-attach',
    })

    check(attached.ok === true && attached.seq === before.seq + 1 &&
      attached.created === true && attached.attached === true &&
      attached.session_id === 'ses_a' && attached.view_id === attached.focus &&
      attached.view.active_view === attached.view_id &&
      attached.view.layout.focus === attached.view_id &&
      attached.adapter === 'http-opencode' && attached.action === 'session.attach',
      'limit 0 explicit attach mismatch: ' + JSON.stringify(attached).slice(0, 600))
    check(attached.audit && attached.audit.source === 'agent' &&
      attached.audit.actor === 'scope-attach',
      'attach audit metadata missing: ' + JSON.stringify(attached.audit))
    const v = findExternalView(attached.view, 'ses_a')

    check(v && findExternalViews(attached.view, 'ses_a').length === 1,
      'attached view missing/duplicate')
    const partTexts = v.external.parts.map(p => p.text)

    check(partTexts.join('|') === 'first|second',
      'attach history order mismatch: ' + JSON.stringify(partTexts))
    check(v.external.pending_permission &&
      v.external.pending_permission.id === 'perm_a' &&
      v.external.questions.some(q => q.id === 'form_a') &&
      v.external.questions.some(q => q.id === 'q_a'),
      'attach did not load permission/form/question state: ' +
        JSON.stringify(v.external).slice(0, 600))
    const reqsAttach = mock.requests.slice(-8).map(r => r.path)

    check(reqsAttach.includes('/api/session/ses_a') &&
      reqsAttach.includes('/api/session/ses_a/message') &&
      reqsAttach.includes('/api/session/ses_a/permission') &&
      reqsAttach.includes('/api/session/ses_a/form') &&
      reqsAttach.includes('/api/session/ses_a/question'),
      'attach did not fetch all session resources: ' + JSON.stringify(reqsAttach))
    const afterAttach = await svc.request('state')

    check(afterAttach.state === before.state && afterAttach.frame === before.frame,
      'attach changed canonical .state/.frame')
    // Idempotent second attach: one view, seq/audit normal snapshot, no duplicate parts.
    const s2 = await svc.request('state')
    const again = await svc.request('code-session', {
      action: 'attach', session_id: 'ses_a', base_seq: s2.seq,
      source: 'window', actor: 'window',
    })

    check(again.ok === true && again.seq === s2.seq + 1 &&
      again.created === false && again.view_id === attached.view_id &&
      again.focus === attached.view_id &&
      findExternalViews(again.view, 'ses_a').length === 1 &&
      again.view.views.length === 1 &&
      findExternalView(again.view, 'ses_a').external.parts.length ===
        v.external.parts.length,
      'idempotent attach mismatch: ' + JSON.stringify(again).slice(0, 600))
    // Unknown session: structured session_not_found, no mutation/seq bump.
    const s3 = await svc.request('state')
    const missing = await svc.request('code-session', {
      action: 'attach', session: 'ses_missing', base_seq: s3.seq,
    })
    const afterMissing = await svc.request('state')

    check(missing.ok === false && missing.code === 'session_not_found' &&
      missing.seq === s3.seq && afterMissing.seq === s3.seq &&
      JSON.stringify(afterMissing.view) === JSON.stringify(s3.view) &&
      afterMissing.state === s3.state && afterMissing.frame === s3.frame,
      'unknown attach mutated or wrong error: ' + JSON.stringify(missing).slice(0, 400))
    // Adapter error: no mutation/seq bump.
    mock.failMetadata('ses_fail')
    const s4 = await svc.request('state')
    const failed = await svc.request('code-session', {
      action: 'attach', session: 'ses_fail', base_seq: s4.seq,
    })
    const afterFailed = await svc.request('state')

    check(failed.ok === false && failed.code === 'adapter_error' &&
      failed.seq === s4.seq && afterFailed.seq === s4.seq &&
      JSON.stringify(afterFailed.view) === JSON.stringify(s4.view),
      'adapter_error attach mutated or wrong error: ' + JSON.stringify(failed).slice(0, 400))
    mock.clearMetadataFail('ses_fail')
    // Stale base_seq: conflict, no mutation/seq bump.
    const s5 = await svc.request('state')
    const stale = await svc.request('code-session', {
      action: 'attach', session: 'ses_extra', base_seq: Math.max(0, s5.seq - 1),
    })
    const afterStale = await svc.request('state')

    check(stale.ok === false && stale.code === 'conflict' &&
      stale.seq === s5.seq && afterStale.seq === s5.seq &&
      JSON.stringify(afterStale.view) === JSON.stringify(s5.view) &&
      findExternalView(afterStale.view, 'ses_extra') == null,
      'stale attach mutated or wrong error: ' + JSON.stringify(stale).slice(0, 400))
    // Focus existing imported/attached view after focusing another view.
    const s6 = await svc.request('state')
    const extra = await svc.request('code-session', {
      action: 'attach', session: 'ses_extra', base_seq: s6.seq,
    })

    check(extra.ok === true && extra.created === true &&
      extra.focus === extra.view_id && extra.view_id !== attached.view_id,
      'second session attach did not create/focus: ' + JSON.stringify(extra).slice(0, 400))
    const f = await svc.request('focus', { view: attached.view_id, base_seq: extra.seq })

    check(f.ok === true && f.focus === attached.view_id, 'focus helper failed')
    const refocus = await svc.request('code-session', {
      action: 'attach', session: 'ses_a', base_seq: f.seq,
    })

    check(refocus.ok === true && refocus.created === false &&
      refocus.focus === attached.view_id &&
      refocus.view_id === attached.view_id &&
      findExternalViews(refocus.view, 'ses_a').length === 1 &&
      refocus.seq === f.seq + 1,
      'attach did not focus existing idempotently: ' + JSON.stringify(refocus).slice(0, 500))
    check(got.d.import_limit === 0 &&
      findExternalView(afterAttach.view, 'ses_extra') == null,
      'limit 0 diagnostics/import state mismatch')
    await closeService(svc)
    console.log('opencode-session-scope-check: PASS limit 0 disables import + explicit attach/idempotent/focus/seq/audit/errors')
  }
  finally {
    await closeService(svc)
    await mock.close()
  }
}

/* ------------------------------------------------------------------------- */
/* 2. Restore ignores import limit                                           */

async function testRestoreBeyondLimit(tempRoot) {
  const work = makeWork(tempRoot, 'restore-work')
  const restoreFile = Path.join(tempRoot, 'restore.json')
  const sessions = sessionList([
    { id: 'ses_restore', title: 'Restore Me', agent: 'build', time: { created: 10 } },
  ], work)
  const histories = {
    ses_restore: [ { id: 'msg_restore', type: 'user', sessionID: 'ses_restore',
      time: { created: 50 }, payload: { text: 'restored history' } } ],
  }
  const mock = await startMock({ sessions, histories })
  let svc = await openService(work, [
    '--opencode-url', mock.base, '--opencode-import-limit', '10',
    '--restore-file', restoreFile,
  ], { contextId: 'ctx-restore-a' })

  try {
    await waitUntil(async () => {
      const r = await svc.request('view')

      return r.ok && findExternalView(r.view, 'ses_restore') != null &&
        findExternalView(r.view, 'ses_restore').external.parts.length > 0
    }, 'initial restore session import', 4000, 15)
    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreFile),
      'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    await closeService(svc)
    svc = null
    // Add another session that auto discovery would import if limit 0 did not disable it.
    mock.setSessions(sessionList([
      { id: 'ses_restore', title: 'Restore Me', agent: 'build', time: { created: 10 } },
      { id: 'ses_other', title: 'Other', agent: 'build', time: { created: 5 } },
    ], work))
    svc = await openService(work, [
      '--opencode-url', mock.base, '--opencode-import-limit', '0',
      '--restore-file', restoreFile,
    ], { contextId: 'ctx-restore-a' })
    const view = await waitUntil(async () => {
      const r = await svc.request('view')

      if (!r.ok)
        return null
      const v = findExternalView(r.view, 'ses_restore')

      if (v && v.external.reattach === 'attached' &&
        v.external.parts.some(p => p.text === 'restored history'))
        return r.view
      return null
    }, 'restored session attach with import limit 0', 5000, 15)

    check(findExternalViews(view, 'ses_restore').length === 1 &&
      findExternalView(view, 'ses_other') == null,
      'restore/limit 0 view mismatch: ' +
        JSON.stringify(view.domain.sessions).slice(0, 400))
    const got = await adapterDiag(svc)

    check(got && got.d.import_limit === 0 && got.d.sessions_imported === 0,
      'restore diagnostics import_limit mismatch: ' + JSON.stringify(got && got.d))
    await closeService(svc)
    console.log('opencode-session-scope-check: PASS restored sessions still attach with import limit 0')
  }
  finally {
    await closeService(svc)
    await mock.close()
  }
}

/* ------------------------------------------------------------------------- */
/* 3. Fixture attach + manifest selector + fixture diagnostics               */

async function testFixtureAttach(tempRoot) {
  const work = makeWork(tempRoot, 'fixture-work')
  const fixture = Path.join(tempRoot, 'fixture.events.jsonl')
  const emptyFixture = Path.join(tempRoot, 'empty.events.jsonl')
  const manifest = Path.join(tempRoot, 'adapters.json')

  writeFixture(fixture, [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: {
      sessionID: 'ses_fix_known', title: 'Fix Known', agent: 'build',
    } },
    { type: 'session.synthetic', data: {
      sessionID: 'ses_fix_known', id: 'fix_p1', text: 'fixture hello',
      description: 'fixture hello',
    } },
  ])
  writeFixture(emptyFixture, [ { type: 'server.connected', data: {} } ])
  let svc = await openService(work, [ '--opencode-fixture', fixture ],
    { contextId: 'ctx-fixture-known' })

  try {
    const before = await svc.request('view')
    const existing = findExternalView(before.view, 'ses_fix_known')

    check(existing && existing.external.parts.length === 1,
      'fixture initial known session missing')
    const attached = await svc.request('code-session', {
      action: 'attach', session: 'ses_fix_known', base_seq: before.seq,
    })

    check(attached.ok === true && attached.created === false &&
      attached.view_id === existing.id && attached.focus === existing.id &&
      attached.session_id === 'ses_fix_known' &&
      attached.action === 'session.attach' &&
      findExternalViews(attached.view, 'ses_fix_known').length === 1 &&
      findExternalView(attached.view, 'ses_fix_known').external.parts.length === 1 &&
      attached.seq === before.seq + 1,
      'fixture known attach mismatch: ' + JSON.stringify(attached).slice(0, 500))
    await closeService(svc)
    svc = null

    Fs.writeFileSync(manifest, JSON.stringify({ adapters: [
      { id: 'fix_a', name: 'Fix A', fixture: emptyFixture },
      { id: 'fix_b', name: 'Fix B', fixture: emptyFixture, sessions: [ 'ses_fix_extra' ] },
    ] }), 'utf8')
    svc = await openService(work, [
      '--opencode-adapters', manifest, '--opencode-import-limit', '4',
    ], { contextId: 'ctx-fixture-manifest' })
    const st0 = await svc.request('state')
    const wrong = await svc.request('code-session', {
      action: 'attach', session: 'ses_fix_extra', base_seq: st0.seq,
    })
    const st1 = await svc.request('state')

    check(wrong.ok === false && wrong.code === 'session_not_found' &&
      wrong.seq === st0.seq && st1.seq === st0.seq &&
      JSON.stringify(st1.view) === JSON.stringify(st0.view),
      'fixture attach wrong/default adapter mismatch: ' + JSON.stringify(wrong).slice(0, 400))
    const extra = await svc.request('code-session', {
      action: 'attach', adapter_id: 'fix_b', session: 'ses_fix_extra',
      base_seq: st1.seq,
    })

    check(extra.ok === true && extra.created === true && extra.attached === true &&
      extra.adapter_id === 'fix_b' && extra.focus === extra.view_id &&
      extra.view_id !== undefined && extra.seq === st1.seq + 1 &&
      findExternalViews(extra.view, 'ses_fix_extra', 'fix_b').length === 1 &&
      findExternalView(extra.view, 'ses_fix_extra', 'fix_b').external.adapter === 'Fix B',
      'fixture manifest attach/selector mismatch: ' + JSON.stringify(extra).slice(0, 500))
    const again = await svc.request('code-session', {
      action: 'attach', adapter_id: 'fix_b', session: 'ses_fix_extra',
      base_seq: extra.seq,
    })

    check(again.ok === true && again.created === false &&
      again.view_id === extra.view_id &&
      findExternalViews(again.view, 'ses_fix_extra', 'fix_b').length === 1 &&
      again.seq === extra.seq + 1,
      'fixture manifest attach idempotence mismatch: ' + JSON.stringify(again).slice(0, 400))
    const status = await svc.request('lifecycle', { action: 'status' })

    check(status.ok === true && Array.isArray(status.adapters) &&
      status.adapters.length === 2 &&
      status.adapters.every(a => typeof a.state === 'string' &&
        typeof a.last_error === 'string' &&
        typeof a.sessions_discovered === 'number' &&
        typeof a.sessions_imported === 'number' &&
        typeof a.sessions_skipped === 'number' &&
        typeof a.import_limit === 'number' &&
        typeof a.sse_state === 'string' &&
        typeof a.sse_reconnects === 'number') &&
      status.adapters.find(a => a.id === 'fix_b').import_limit === 4 &&
      status.adapters.find(a => a.id === 'fix_b').state === 'ok',
      'fixture manifest lifecycle diagnostics mismatch: ' +
        JSON.stringify(status.adapters).slice(0, 600))
    await closeService(svc)
    console.log('opencode-session-scope-check: PASS fixture known/extraSessions attach + selector + diagnostics')
  }
  finally {
    await closeService(svc)
  }
}

/* ------------------------------------------------------------------------- */
/* 4. Manifest HTTP import limit passthrough                                */

async function runManifestImportLimit(tempRoot) {
  const work = makeWork(tempRoot, 'manifest-limit-work')
  const manifest = Path.join(tempRoot, 'http-adapters.json')
  const sessions = sessionList([
    { id: 'ses_m1', title: 'M1', agent: 'build', time: { created: 1 } },
    { id: 'ses_m2', title: 'M2', agent: 'build', time: { created: 2 } },
    { id: 'ses_m3', title: 'M3', agent: 'build', time: { created: 3 } },
  ], work)
  const mock = await startMock({ sessions })

  Fs.writeFileSync(manifest, JSON.stringify({ adapters: [
    { id: 'http_m', name: 'HTTP M', url: mock.base },
  ] }), 'utf8')
  const svc = await openService(work, [
    '--opencode-adapters', manifest, '--opencode-import-limit', '1',
  ], { contextId: 'ctx-manifest-limit' })

  try {
    const view = await waitUntil(async () => {
      const r = await svc.request('view')

      return r.ok && r.view.domain.sessions.length === 1 &&
        r.view.domain.sessions[ 0 ].id === 'ses_m1' ? r.view : null
    }, 'manifest HTTP limit 1 import', 4000, 15)
    const got = await waitDiag(svc, d => d.import_limit === 1 &&
      d.sessions_discovered === 3 && d.sessions_imported === 1 &&
      d.sessions_skipped === 2, 'manifest HTTP diagnostics')

    check(findExternalViews(view, 'ses_m1', 'http_m').length === 1 &&
      findExternalView(view, 'ses_m2') == null &&
      got.st.adapters[ 0 ].import_limit === 1,
      'manifest HTTP import limit passthrough mismatch: ' +
        JSON.stringify({ sessions: view.domain.sessions, d: got.d }).slice(0, 500))
    await closeService(svc)
    console.log('opencode-session-scope-check: PASS manifest HTTP import limit passthrough')
  }
  finally {
    await closeService(svc)
    await mock.close()
  }
}

/* ------------------------------------------------------------------------- */
/* 5. Read-only / no adapter attach errors                                   */

async function testAttachGates(tempRoot) {
  const work = makeWork(tempRoot, 'gates-work')
  const mock = await startMock({ sessions: [] })
  let svc = await openService(work, [
    '--opencode-url', mock.base, '--opencode-import-limit', '0',
  ], { role: 'read-only', contextId: 'ctx-readonly' })

  try {
    const before = await svc.request('state')
    const r = await svc.request('code-session', {
      action: 'attach', session: 'ses_gate', base_seq: before.seq,
    })
    const after = await svc.request('state')

    check(r.ok === false && r.seq === before.seq && after.seq === before.seq &&
      JSON.stringify(after.view) === JSON.stringify(before.view),
      'read-only attach not denied/no mutation: ' + JSON.stringify(r).slice(0, 400))
    await closeService(svc)
    svc = null

    const noWork = makeWork(tempRoot, 'no-adapter-work')

    svc = await openService(noWork, [], { contextId: 'ctx-no-adapter' })
    const n0 = await svc.request('state')
    const nr = await svc.request('code-session', {
      action: 'attach', session: 'ses_none', base_seq: n0.seq,
    })
    const n1 = await svc.request('state')

    check(nr.ok === false && nr.code === 'code_unavailable' &&
      nr.seq === n0.seq && n1.seq === n0.seq &&
      JSON.stringify(n1.view) === JSON.stringify(n0.view),
      'no-adapter attach mismatch: ' + JSON.stringify(nr).slice(0, 400))
    await closeService(svc)
    console.log('opencode-session-scope-check: PASS attach read-only/no-adapter gates')
  }
  finally {
    await closeService(svc)
    await mock.close()
  }
}

/* ------------------------------------------------------------------------- */
/* 6. Discovery/SSE error diagnostics + redaction                            */

async function testDiagnosticsRedaction(tempRoot) {
  const work = makeWork(tempRoot, 'diag-work')
  const password = 'scope-diag-secret-pass-9921'
  const rawPair = 'opencode:' + password
  const authB64 = Buffer.from(rawPair).toString('base64')
  const authHeader = 'Basic ' + authB64
  const secrets = [
    password, authB64, authHeader, rawPair,
    'URLPASS_LEAK', 'LEAK_BEARER',
  ]
  const restoreFile = Path.join(tempRoot, 'diag-restore.json')
  const sessions = sessionList([
    { id: 'ses_diag', title: 'Diag', agent: 'build', time: { created: 1 } },
  ], work)
  let mock = await startMock({
    sessions,
    discoveryMode: '401',
    leakError: true,
    sseMode: 'ok',
  })
  let svc = await openService(work, [
    '--opencode-url', mock.base,
    '--opencode-token-env', 'SCOPE_DIAG_AUTH',
    '--opencode-import-limit', '100',
    '--restore-file', restoreFile,
  ], {
    contextId: 'ctx-diag-401',
    env: { SCOPE_DIAG_AUTH: rawPair },
  })

  try {
    const got = await waitDiag(svc, d => d.state === 'error' &&
      String(d.last_error).includes('HTTP 401') &&
      String(d.last_error).includes('[redacted]') &&
      d.sse_state === 'connected',
    '401 discovery diagnostics', 5000)
    const statusText = JSON.stringify(got.st) + JSON.stringify(got.d)

    assertNoSecrets(statusText, secrets.concat([ mock.base ]),
      '401 diagnostics/status')
    check(got.d.sse_state === 'connected' &&
      got.d.import_limit === 100 &&
      got.d.sessions_imported === 0,
      '401 diagnostics fields mismatch: ' + JSON.stringify(got.d))
    assertNoSecrets(svc.s.stderr, secrets.concat([ mock.base ]), '401 stderr')
    const saved = await svc.request('restore-save')

    check(saved.ok === true, '401 restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')

    assertNoSecrets(restoreText, secrets.concat([ mock.base ]), '401 restore')
    await closeService(svc)
    svc = null
    await mock.close()
    mock = null

    // Network failure: sanitized last_error and no URL/token leak.
    const deadBase = await closedPortBase()
    const netWork = makeWork(tempRoot, 'net-work')
    const netSecrets = [ password, authB64, authHeader, rawPair ]

    svc = await openService(netWork, [
      '--opencode-url', deadBase,
      '--opencode-token-env', 'SCOPE_NET_AUTH',
      '--opencode-import-limit', '100',
    ], {
      contextId: 'ctx-diag-net',
      env: { SCOPE_NET_AUTH: rawPair },
    })
    const net = await waitDiag(svc, d => d.state === 'error' &&
      String(d.last_error).includes('request failed') &&
      String(d.last_error).includes('[redacted]'),
    'network failure diagnostics', 5000)
    const netText = JSON.stringify(net.st) + JSON.stringify(net.d)

    assertNoSecrets(netText, netSecrets.concat([ deadBase ]), 'network diagnostics')
    assertNoSecrets(svc.s.stderr, netSecrets.concat([ deadBase ]), 'network stderr')
    await closeService(svc)
    svc = null

    // SSE failure with successful discovery: degraded state + reconnect count.
    const sseWork = makeWork(tempRoot, 'sse-work')
    const sseMock = await startMock({ sessions: [], sseMode: '500' })

    try {
      svc = await openService(sseWork, [
        '--opencode-url', sseMock.base,
        '--opencode-token-env', 'SCOPE_SSE_AUTH',
        '--opencode-import-limit', '100',
      ], {
        contextId: 'ctx-diag-sse',
        env: { SCOPE_SSE_AUTH: rawPair },
      })
      const sse = await waitDiag(svc, d => d.state === 'degraded' &&
        d.sse_state === 'reconnecting' && d.sse_reconnects >= 1 &&
        String(d.last_error).includes('SSE HTTP 500'),
      'SSE failure diagnostics', 5000)
      const sseText = JSON.stringify(sse.st) + JSON.stringify(sse.d)

      assertNoSecrets(sseText, netSecrets.concat([ sseMock.base ]),
        'SSE diagnostics')
      assertNoSecrets(svc.s.stderr, netSecrets.concat([ sseMock.base ]),
        'SSE stderr')
      check(sse.d.import_limit === 100 && sse.d.sessions_discovered === 0 &&
        sse.d.sessions_imported === 0,
        'SSE diagnostics discovery counts mismatch')
      await closeService(svc)
      svc = null
    }
    finally {
      await sseMock.close()
    }
    console.log('opencode-session-scope-check: PASS discovery/network/SSE diagnostics redacted')
  }
  finally {
    await closeService(svc)
    if (mock)
      await mock.close()
  }
}

function testImportLimitValidation() {
  for (const bad of [ '-1', 'abc', '1001' ]) {
    const r = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--opencode-import-limit', bad,
    ], { encoding: 'utf8' })

    check(r.status === 2 &&
      String(r.stderr).includes('--opencode-import-limit') &&
      String(r.stderr).includes('between 0 and 1000'),
      'invalid --opencode-import-limit ' + bad + ' not rejected: ' +
        'status=' + r.status + ' stderr=' + r.stderr)
  }
  console.log('opencode-session-scope-check: PASS import limit validation')
}

async function main() {
  const root = tempRoot('main')

  try {
    testImportLimitValidation()
    await testImportLimit(root)
    await testImportLimitZeroAndAttach(root)
    await testRestoreBeyondLimit(root)
    await testFixtureAttach(root)
    await runManifestImportLimit(root)
    await testAttachGates(root)
    await testDiagnosticsRedaction(root)
    console.log('opencode-session-scope-check: PASS all discovery scope/attach/diagnostics checks')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('opencode-session-scope-check: FAIL ' +
    (err && err.stack ? err.stack : err))
  Process.exit(1)
})
