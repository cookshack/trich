#!/usr/bin/env node

// M4-T1 combined acceptance check.
//
// Runs:
//   1. deterministic combined agent+edit dogfood under headless Weston
//      (combined-host.sh: Code main+subagent, prompt/steer/interrupt,
//      permission/question, diff/open-file actions, Code->file edit/search/
//      save/return, minimal Dir flow, external fs refresh, window close/attach,
//      restore-save + context restart with async Code/layout reattach).
//   2. deterministic mock opencode v2 HTTP/SSE adapter check: Basic auth from
//      token-env, /api discovery + history, SSE events, tool/diff rows and
//      open-file actions, prompt/steer/interrupt, permission reply `{decision}`,
//      form reply and DELETE cancel.
//   3. metrics (5 runs each, cold/warm/restore separately, D9/D12):
//      first frame, usable agent context (Code visible/attached + steer),
//      open/edit/save file from that context, restore full reattach.
// Optional --with-real also runs real-smoke.mjs against a real local opencode
// server process. No Docker/Podman is required; real-container validation gap
// is documented in m4/README.md.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { ContextSession } from '../agent-cli/context-session.mjs'
import {
  defaultBinary, getBuildKey, launchContext, openPoolConnection, poolRequest,
  poolSocketPath,
} from '../logic-go/warm-launch.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(here, '..')
const logicDir = Path.join(repoRoot, 'logic-go')
const hostDir = Path.join(repoRoot, 'host-wayland')
const binary = Path.resolve(Process.env.TRICH_M4_BIN || defaultBinary)
const fixture = Path.join(here, 'fixtures', 'combined-opencode.events.jsonl')
const hostScript = Path.join(here, 'combined-host.sh')
const realScript = Path.join(here, 'real-smoke.mjs')
const withReal = Process.argv.includes('--with-real')

function check(cond, message) {
  if (!cond)
    throw new Error(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint()) / 1e6
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function median(values) {
  const sorted = [ ...values ].sort((a, b) => a - b)
  const mid = Math.floor(sorted.length / 2)

  return sorted.length % 2 ? sorted[ mid ] : (sorted[ mid - 1 ] + sorted[ mid ]) / 2
}

function round(n) {
  return +n.toFixed(3)
}

async function waitUntil(fn, description, timeoutMs = 6000, intervalMs = 10) {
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

function findSessionView(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
                              v.external.session_id === sessionId) || null
}

function findEditable(view, name) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
                              v.buffer.name === name) || null
}

function hasEventSession(view, sessionId) {
  const v = findSessionView(view, sessionId)

  return v != null && v.external.reattach !== 'pending'
}

class ServiceProc {
  constructor(args, env, label) {
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, args, { env, stdio: [ 'ignore', 'pipe', 'pipe' ] })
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
    const t = setTimeout(() => {
      if (this.exitInfo == null)
        this.proc.kill('SIGKILL')
    }, timeoutMs)
    const r = await this.exitPromise

    clearTimeout(t)
    return r
  }
}

async function startService(opts) {
  const args = [
    '--service', 'socket', '--runtime-dir', opts.runtimeDir,
    '--work', opts.work, '--context-id', opts.contextId || 'ctx-m4',
    '--role', 'command', '--subscribe-queue', '16', '--response-queue', '64',
  ]

  if (opts.fixture)
    args.push('--opencode-fixture', opts.fixture)
  if (opts.opencodeUrl)
    args.push('--opencode-url', opts.opencodeUrl)
  if (opts.opencodeTokenEnv)
    args.push('--opencode-token-env', opts.opencodeTokenEnv)
  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  const env = { ...Process.env, ...(opts.env || {}) }
  const svc = new ServiceProc(args, env, opts.label || 'svc')
  const socketPath = Path.join(opts.runtimeDir, 'context.sock')
  const tokenPath = Path.join(opts.runtimeDir, 'token')

  try {
    await waitUntil(() => Fs.existsSync(socketPath) && Fs.existsSync(tokenPath),
      (opts.label || 'service') + ' socket/token', 6000, 10)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw new Error(err.message + ' stderr=' + svc.stderr.trim().slice(0, 500))
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  const c = new ContextSession({ socket: socketPath, token, role: 'command', timeoutMs: 10000 })

  await c.ready()
  const hello = await c.request({
    v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role: 'command', token,
  })

  check(hello.ok === true, (opts.label || 'service') + ' hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { svc, c, socketPath, tokenPath, token, hello }
}

async function readView(c) {
  const r = await c.request({ v: 1, op: 'view' })

  check(r.ok === true, 'view failed: ' + JSON.stringify(r).slice(0, 300))
  return r
}

async function quitService(handle) {
  const q = await handle.c.request({ v: 1, op: 'quit' })

  check(q.ok === true, 'quit failed: ' + JSON.stringify(q).slice(0, 200))
  await handle.c.close()
  const ex = await handle.svc.waitExit()

  check(ex.code === 0, 'service quit exit ' + JSON.stringify(ex))
}

function runDeterministicHost() {
  const r = spawnSync(hostScript, [], { encoding: 'utf8', timeout: 120000 })

  if (r.status != 0) {
    throw new Error('combined-host.sh FAILED rc=' + r.status + '\n' +
      (r.stdout || '') + (r.stderr || ''))
  }
  for (const line of (r.stdout || '').split('\n')) {
    if (line.includes('m4-combined: PASS') || line.includes('m4-combined: FAIL'))
      process.stdout.write(line + '\n')
  }
  check((r.stdout || '').includes('PASS all combined headless Weston acceptance phases'),
    'combined-host.sh did not report all phases passing')
  console.log('m4-check: PASS combined headless Weston agent+edit workflow ' +
    '(Code/subagent, prompt/steer/interrupt, permission/question, diff jump/edit/search/save/split/return, Dir, agent edit, close/reattach, restore)')
}

/* ------------------------------------------------------------------------- */
/* Mock opencode v2 HTTP/SSE adapter check                                   */

function startMockOpenCode(expectedAuth, work, sessions) {
  const records = []
  const sockets = new Set()
  let sseRes = null
  let sseConnected = false
  let promptId = 0
  const server = Http.createServer((req, res) => {
    const auth = req.headers.authorization || ''
    const url = new URL(req.url, 'http://127.0.0.1')
    let body = ''

    req.setEncoding('utf8')
    req.on('data', d => { body += d })
    req.on('end', () => {
      let parsed = null

      try { parsed = body ? JSON.parse(body) : null } catch {}
      records.push({ method: req.method, path: url.pathname,
        query: url.search, auth, body: parsed })
      if (auth !== expectedAuth) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
        return
      }
      const p = url.pathname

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
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: sessions }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') && p.endsWith('/message')) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') &&
          (p.endsWith('/permission') || p.endsWith('/form') || p.endsWith('/question'))) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') &&
          !p.slice('/api/session/'.length).includes('/')) {
        const sid = decodeURIComponent(p.slice('/api/session/'.length))
        const s = sessions.find(x => x.id === sid)

        if (s) {
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: s }))
          return
        }
      }
      if (req.method === 'POST' && p === '/api/session/ses_main/prompt') {
        promptId++
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: { id: 'mock_msg_' + promptId, sessionID: 'ses_main' } }))
        return
      }
      if (req.method === 'POST' && p === '/api/session/ses_main/interrupt') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ interrupted: true }))
        return
      }
      if (req.method === 'POST' && p === '/api/session/ses_main/permission/perm_m4/reply') {
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'POST' && p === '/api/session/ses_main/form/frm_m4/reply') {
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'DELETE' && p === '/api/session/ses_main/form/frm_m4_cancel') {
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'GET' && p === '/api/info') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ version: 'mock-v2' }))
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
    records,
    get sseConnected() { return sseConnected },
    get sseRes() { return sseRes },
    broadcast(ev) {
      check(sseRes != null, 'mock SSE not connected')
      sseRes.write('data: ' + JSON.stringify(ev) + '\n\n')
    },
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

async function runMockHttpCheck(tempRoot) {
  const root = Path.join(tempRoot, 'mock-http')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const password = 'mock-secret-pass'
  const expectedAuth = 'Basic ' + Buffer.from('opencode:' + password).toString('base64')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'), 'package parser\n', 'utf8')
  const sessions = [
    { id: 'ses_main', title: 'Mock Main', agent: 'build', location: { directory: work }, time: { created: 1 } },
    { id: 'ses_sub', parentID: 'ses_main', title: 'Mock Sub', agent: 'explore', location: { directory: work }, time: { created: 2 } },
  ]
  const mock = startMockOpenCode(expectedAuth, work, sessions)
  const port = await mock.ready
  let svc = null

  try {
    // Sanity: wrong auth gets 401 (mirrors real opencode).
    const unauth = await fetch('http://127.0.0.1:' + port + '/api/info')
    await unauth.text()
    check(unauth.status === 401, 'mock server did not reject unauthenticated request')

    svc = await startService({
      runtimeDir: runtime, work, contextId: 'ctx-m4-mock', label: 'm4-mock-svc',
      opencodeUrl: 'http://127.0.0.1:' + port,
      opencodeTokenEnv: 'M4_MOCK_AUTH',
      env: { M4_MOCK_AUTH: 'opencode:' + password },
    })
    let start = await readView(svc.c)

    check(start.ok === true, 'mock initial view failed')
    let attached = await svc.c.request({
      v: 1, id: 'attach-main', op: 'code-session', action: 'attach',
      session: 'ses_main', base_seq: start.seq,
    })

    check(attached.ok === true && attached.attached === true,
      'mock explicit attach main failed: ' + JSON.stringify(attached).slice(0, 400))
    attached = await svc.c.request({
      v: 1, id: 'attach-sub', op: 'code-session', action: 'attach',
      session: 'ses_sub', base_seq: attached.seq,
    })
    check(attached.ok === true && attached.attached === true,
      'mock explicit attach child failed: ' + JSON.stringify(attached).slice(0, 400))
    let view = await waitUntil(async () => {
      const r = await readView(svc.c)
      return findSessionView(r.view, 'ses_main') && findSessionView(r.view, 'ses_sub') ? r.view : null
    }, 'mock explicit attach main+child views')
    await waitUntil(() => mock.sseConnected, 'mock SSE connected', 3000, 10)

    const mainView = findSessionView(view, 'ses_main')
    const subView = findSessionView(view, 'ses_sub')

    check(mainView.external.lane === 'main' && mainView.external.title === 'Mock Main',
      'mock main view identity mismatch')
    check(subView.external.lane === 'subagent' &&
          subView.external.parent_session_id === 'ses_main' &&
          subView.external.title === 'Mock Sub', 'mock subagent view mismatch')

    // SSE tool diff + permission + form events.
    mock.broadcast({
      type: 'session.tool.called',
      data: {
        sessionID: 'ses_main', assistantMessageID: 'msg_m', id: 'call_m4',
        name: 'edit', input: { filePath: 'parser.go', line: 4 },
        metadata: { callID: 'call_m4' },
      },
    })
    mock.broadcast({
      type: 'session.tool.success',
      data: {
        sessionID: 'ses_main', assistantMessageID: 'msg_m', id: 'call_m4',
        name: 'edit', content: [ { type: 'text', text: 'Updated parser.go' } ],
        metadata: {
          filePath: 'parser.go',
          diff: '@@ -4,1 +4,1 @@\n-\treturn "bad"\n+\treturn "good"',
        },
      },
    })
    mock.broadcast({
      type: 'permission.v2.asked',
      data: {
        id: 'perm_m4', sessionID: 'ses_main', action: 'edit',
        resources: [ 'parser.go' ], metadata: { callID: 'call_m4' },
      },
    })
    mock.broadcast({
      type: 'form.created',
      data: {
        sessionID: 'ses_main',
        form: {
          id: 'frm_m4', title: 'Mock question',
          fields: [ { key: 'scope', title: 'Scope', description: 'Which?', type: 'string',
                     options: [ { value: 'all', label: 'All', description: 'All' } ] } ],
        },
      },
    })
    view = await waitUntil(async () => {
      const r = await readView(svc.c)
      const m = findSessionView(r.view, 'ses_main')
      const p = m.external.parts.find(x => x.type === 'tool' && x.id === 'call_m4')

      return p && p.path === 'parser.go' && p.line === 4 &&
        Array.isArray(p.diff) && p.diff.length > 0 &&
        m.external.pending_permission && m.external.pending_question
        ? r.view : null
    }, 'mock diff/permission/question view state')
    const mainNow = findSessionView(view, 'ses_main')
    const toolPart = mainNow.external.parts.find(x => x.type === 'tool' && x.id === 'call_m4')

    check(toolPart.tool === 'edit' && toolPart.status === 'completed' &&
          toolPart.output === 'Updated parser.go' &&
          toolPart.diff.some(d => d.kind === 'del') &&
          toolPart.diff.some(d => d.kind === 'add'),
          'mock tool diff metadata/rows mismatch: ' + JSON.stringify(toolPart).slice(0, 400))
    check(mainNow.rows.some(r => r.kind === 'diff-del' || r.kind === 'diff-add'),
      'mock diff rows missing')
    check(mainNow.rows.some(r => Array.isArray(r.actions) &&
          r.actions.some(a => a.op === 'open-file' && a.path === 'parser.go' && a.line === 4)),
      'mock per-row open-file action missing')
    check(mainNow.actions.some(a => a.op === 'open-file' && a.path === 'parser.go' && a.line === 4),
      'mock surface open-file action missing')
    check(mainNow.external.pending_permission.id === 'perm_m4' &&
          mainNow.external.pending_question.id === 'frm_m4',
          'mock pending permission/question mismatch')

    let cur = await readView(svc.c)
    let r = await svc.c.request({
      v: 1, op: 'code-prompt', session: 'ses_main', text: 'mock prompt',
      base_seq: cur.seq,
    })

    check(r.ok === true && r.action === 'session.prompt' &&
          r.delivery === 'queue' && r.submission_id === 'mock_msg_1',
          'mock prompt response mismatch: ' + JSON.stringify(r).slice(0, 300))
    let rec = mock.records.find(x => x.method === 'POST' &&
      x.path === '/api/session/ses_main/prompt' && x.body?.text === 'mock prompt')

    check(rec && rec.body.delivery === 'queue' && rec.body.sessionID === undefined &&
          rec.auth === expectedAuth, 'mock prompt request payload/auth mismatch')

    cur = await readView(svc.c)
    r = await svc.c.request({
      v: 1, op: 'code-steer', session: 'ses_main', text: 'mock steer',
      base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'session.prompt' && r.delivery === 'steer',
      'mock steer response mismatch')
    rec = mock.records.find(x => x.method === 'POST' &&
      x.path === '/api/session/ses_main/prompt' && x.body?.text === 'mock steer')
    check(rec && rec.body.delivery === 'steer' && rec.body.sessionID === undefined,
      'mock steer request payload mismatch')

    cur = await readView(svc.c)
    r = await svc.c.request({ v: 1, op: 'code-interrupt', session: 'ses_main', base_seq: cur.seq })
    check(r.ok === true && r.interrupted === true && r.action === 'session.interrupt',
      'mock interrupt response mismatch')
    rec = mock.records.find(x => x.method === 'POST' && x.path === '/api/session/ses_main/interrupt')
    check(rec && rec.auth === expectedAuth, 'mock interrupt request missing')

    cur = await readView(svc.c)
    r = await svc.c.request({
      v: 1, op: 'code-permission', session: 'ses_main', request_id: 'perm_m4',
      decision: 'once', base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'permission.reply' && r.decision === 'once',
      'mock permission response mismatch: ' + JSON.stringify(r).slice(0, 300))
    rec = mock.records.find(x => x.method === 'POST' &&
      x.path === '/api/session/ses_main/permission/perm_m4/reply')
    check(rec && rec.body && rec.body.decision === 'once' && rec.body.reply === undefined &&
          rec.auth === expectedAuth, 'mock permission reply payload mismatch')
    view = (await readView(svc.c)).view
    check(!findSessionView(view, 'ses_main').external.pending_permission,
      'mock permission not removed after reply')

    cur = await readView(svc.c)
    r = await svc.c.request({
      v: 1, op: 'code-question', session: 'ses_main', form_id: 'frm_m4',
      answer: { scope: 'all' }, base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'session.form.reply' &&
          r.answer && r.answer.scope === 'all', 'mock question answer response mismatch')
    rec = mock.records.find(x => x.method === 'POST' &&
      x.path === '/api/session/ses_main/form/frm_m4/reply')
    check(rec && rec.body && rec.body.answer && rec.body.answer.scope === 'all' &&
          rec.auth === expectedAuth, 'mock question answer payload mismatch')

    mock.broadcast({
      type: 'form.created',
      data: {
        sessionID: 'ses_main',
        form: { id: 'frm_m4_cancel', title: 'Cancel me',
                fields: [ { key: 'x', title: 'X', type: 'string' } ] },
      },
    })
    await waitUntil(async () => {
      const rv = await readView(svc.c)
      const m = findSessionView(rv.view, 'ses_main')
      return m.external.pending_question &&
        m.external.pending_question.id === 'frm_m4_cancel'
    }, 'mock cancel form visible')
    cur = await readView(svc.c)
    r = await svc.c.request({
      v: 1, op: 'code-question', session: 'ses_main', form_id: 'frm_m4_cancel',
      cancel: true, base_seq: cur.seq,
    })
    check(r.ok === true && r.action === 'session.form.cancel',
      'mock question cancel response mismatch: ' + JSON.stringify(r).slice(0, 300))
    rec = mock.records.find(x => x.method === 'DELETE' &&
      x.path === '/api/session/ses_main/form/frm_m4_cancel')
    check(rec && rec.auth === expectedAuth, 'mock question cancel DELETE missing')

    const badAuth = mock.records.filter(x => x.auth !== expectedAuth)

    check(badAuth.length == 1 && badAuth[ 0 ].path === '/api/info',
      'mock server saw unexpected unauthenticated requests: ' + JSON.stringify(badAuth.slice(0, 3)))
    check(svc.svc.stdout.includes(password) === false &&
          svc.svc.stderr.includes(password) === false &&
          svc.svc.stdout.includes(svc.token) === false &&
          svc.svc.stderr.includes(svc.token) === false,
          'mock token/secret leaked into service logs')
    await quitService(svc)
    svc = null
    console.log('m4-check: PASS mock opencode v2 HTTP/SSE adapter ' +
      '(Basic auth from token-env, /api discovery/history, SSE tool diff rows/open-file action, prompt/steer/interrupt, permission decision, form reply/cancel)')
  }
  finally {
    if (svc) {
      try { svc.c.close() } catch {}
      svc.svc.kill('SIGKILL')
      await svc.svc.waitExit().catch(() => {})
    }
    await mock.close()
  }
}

/* ------------------------------------------------------------------------- */
/* Metrics: cold / warm / restore separately, 5 runs each                   */

class PoolProc {
  constructor(poolDir, size) {
    this.poolDir = poolDir
    this.poolSock = poolSocketPath(poolDir)
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, [
      '--service', 'pool', '--pool-dir', poolDir, '--pool-size', String(size),
    ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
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
  async waitReady(size, timeoutMs = 5000) {
    await waitUntil(() => Fs.existsSync(this.poolSock), 'warm pool socket', timeoutMs, 10)
    return await waitUntil(async () => {
      if (this.exitInfo != null)
        throw new Error('warm pool exited early code=' + this.exitInfo.code +
          ' stderr=' + this.stderr.trim())
      const st = await poolRequest(this.poolSock, { op: 'status' }, 2000)

      return st.ok === true && st.idle >= size && st.spawning == 0 ? st : false
    }, 'warm pool idle=' + size, timeoutMs, 10)
  }
  async stop() {
    if (this.exitInfo)
      return this.exitInfo
    try {
      await poolRequest(this.poolSock, { op: 'shutdown', reason: 'm4-metrics-done' }, 1000)
    }
    catch {
      try { this.proc.kill('SIGTERM') } catch {}
    }
    const t = setTimeout(() => {
      if (this.exitInfo == null)
        this.proc.kill('SIGKILL')
    }, 3000)
    const r = await this.exitPromise

    clearTimeout(t)
    return r
  }
}

function waitPidGone(pid, timeoutMs = 4000) {
  return waitUntil(() => {
    try {
      Process.kill(pid, 0)
      return false
    }
    catch {
      return true
    }
  }, 'context pid ' + pid + ' exit', timeoutMs, 5)
}

async function measureColdOrWarm(tempRoot, mode, runs, pool) {
  const samples = []
  const root = Path.join(tempRoot, 'metrics-' + mode)
  const total = mode == 'warm' ? runs + 1 : runs

  Fs.mkdirSync(root, { recursive: true })
  for (let i = 0; i < total; i++) {
    if (mode == 'warm') {
      const st = await pool.waitReady(8, 6000)

      check(st.idle >= 8, 'warm pool not replenished before run ' + i)
    }
    const dir = Path.join(root, 'run' + i)
    const runtime = Path.join(dir, 'runtime')
    const work = Path.join(dir, 'work')

    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
    const contextId = 'ctx-m4-metric-' + mode + '-' + i
    let t0
    let launched

    if (mode == 'warm') {
      // Hold the pool control connection open before t0, matching M3-T4's
      // warm measurement boundary (activation start -> connect/hello/view).
      const conn = await openPoolConnection(pool.poolSock, 3000)

      t0 = nowMs()
      try {
        const resp = await conn.request({
          v: 1, op: 'activate', build_key: getBuildKey(binary), wait_ms: 100,
          runtime_dir: runtime, context_id: contextId, role: 'command',
          subscribe_queue: 16, response_queue: 64, work,
          opencode_fixture: fixture,
        }, 2500)

        check(resp.ok === true && resp.mode === 'warm',
          'warm run ' + i + ' activation failed: ' + JSON.stringify(resp))
        launched = { ...resp, ok: true, mode: 'warm' }
      }
      finally {
        conn.close()
      }
    }
    else {
      t0 = nowMs()
      launched = await launchContext({
        binary, poolDir: Path.join(tempRoot, 'no-pool-' + mode),
        runtimeDir: runtime, work, contextId, role: 'command',
        fixture, queueBound: 16, responseQueue: 64,
      })
      check(launched.ok === true && launched.mode === 'cold',
        'cold run ' + i + ' launch failed/used warm: ' + JSON.stringify(launched))
    }
    await waitUntil(() => Fs.existsSync(launched.token_file), mode + ' token file', 3000, 5)
    const token = Fs.readFileSync(launched.token_file, 'utf8').trim()
    const c = new ContextSession({ socket: launched.socket, token, role: 'command', timeoutMs: 10000 })
    let quit = false

    try {
      await c.ready()
      const hello = await c.request({
        v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token,
      })

      check(hello.ok === true, mode + ' hello failed')
      let v = await readView(c)

      check(findSessionView(v.view, 'ses_main') && findSessionView(v.view, 'ses_sub'),
        mode + ' first frame missing Code main/subagent views')
      const firstFrameMs = nowMs() - t0
      let cur = v.seq
      const steer = await c.request({
        v: 1, op: 'code-steer', session: 'ses_main',
        text: 'metric steer', base_seq: cur,
      })

      check(steer.ok === true && findSessionView(steer.view, 'ses_main').external.prompt.queued.some(p => p.text == 'metric steer'),
        mode + ' usable agent context steer failed: ' + JSON.stringify(steer).slice(0, 300))
      const usableAgentContextMs = nowMs() - t0
      const tFile = nowMs()
      cur = steer.seq
      const open = await c.request({
        v: 1, op: 'open-file', path: 'parser.go', line: 2, col: 1, base_seq: cur,
      })

      check(open.ok === true, mode + ' open-file failed')
      cur = open.seq
      const edit = await c.request({
        v: 1, op: 'apply', event: [ 'type', '// m4 metric\n' ], base_seq: cur,
      })

      check(edit.ok === true, mode + ' edit failed')
      cur = edit.seq
      const save = await c.request({ v: 1, op: 'save', base_seq: cur })

      check(save.ok === true, mode + ' save failed')
      const openEditFileMs = nowMs() - tFile

      check(Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').includes('// m4 metric'),
        mode + ' edit/save did not write workspace file')
      const q = await c.request({ v: 1, op: 'quit' })

      check(q.ok === true, mode + ' quit failed')
      quit = true
      await c.close()
      await waitPidGone(launched.pid)
      if (mode != 'warm' || i > 0) {
        samples.push({
          first_frame_ms: round(firstFrameMs),
          usable_agent_context_ms: round(usableAgentContextMs),
          open_edit_file_ms: round(openEditFileMs),
        })
      }
    }
    finally {
      if (!quit) {
        try { await c.request({ v: 1, op: 'quit' }) } catch {}
      }
      await c.close().catch(() => {})
      if (!quit) {
        try { Process.kill(launched.pid, 'SIGKILL') } catch {}
      }
    }
  }
  return samples
}

async function buildBaseRestore(tempRoot) {
  const root = Path.join(tempRoot, 'restore-base')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
  const savedPath = Path.join(root, 'restore.json')
  const svc = await startService({
    runtimeDir: runtime, work, contextId: 'ctx-m4-restore-base',
    fixture, restoreFile: savedPath, label: 'm4-restore-base',
  })
  try {
    const v = await readView(svc.c)

    check(findSessionView(v.view, 'ses_main') && findSessionView(v.view, 'ses_sub'),
      'restore base missing Code views')
    const open = await svc.c.request({
      v: 1, op: 'open-file', path: 'parser.go', line: 2, col: 1, base_seq: v.seq,
    })

    check(open.ok === true, 'restore base open-file failed')
    const edit = await svc.c.request({
      v: 1, op: 'apply', event: [ 'type', '// base restore\n' ], base_seq: open.seq,
    })

    check(edit.ok === true, 'restore base edit failed')
    const save = await svc.c.request({ v: 1, op: 'save', base_seq: edit.seq })

    check(save.ok === true, 'restore base save failed')
    const rs = await svc.c.request({ v: 1, op: 'restore-save', base_seq: save.seq })

    check(rs.ok === true, 'restore base restore-save failed: ' + JSON.stringify(rs).slice(0, 300))
    check(Fs.existsSync(savedPath) && (Fs.statSync(savedPath).mode & 0o777) === 0o600,
      'restore base file missing or wrong mode')
    await quitService(svc)
    return savedPath
  }
  catch (err) {
    if (svc.svc.exitInfo == null) {
      svc.svc.kill('SIGKILL')
      await svc.svc.waitExit().catch(() => {})
    }
    throw err
  }
}

async function measureRestore(tempRoot, runs, baseRestorePath) {
  const samples = []
  const root = Path.join(tempRoot, 'metrics-restore')

  Fs.mkdirSync(root, { recursive: true })
  for (let i = 0; i < runs; i++) {
    const dir = Path.join(root, 'run' + i)
    const runtime = Path.join(dir, 'runtime')
    const work = Path.join(dir, 'work')
    const restorePath = Path.join(dir, 'restore.json')

    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n// base restore\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
    Fs.copyFileSync(baseRestorePath, restorePath)
    const contextId = 'ctx-m4-restore-base'
    const t0 = nowMs()
    const launched = await launchContext({
      binary,
      poolDir: Path.join(tempRoot, 'no-pool-restore'),
      runtimeDir: runtime, work, contextId, role: 'command',
      fixture, queueBound: 16, responseQueue: 64,
      restoreFile: restorePath, reattachDelayMs: 150, reattachTimeoutMs: 2500,
    })

    check(launched.ok === true && launched.mode === 'cold',
      'restore metric launch failed/used warm: ' + JSON.stringify(launched))
    await waitUntil(() => Fs.existsSync(launched.token_file), 'restore token file', 3000, 5)
    const token = Fs.readFileSync(launched.token_file, 'utf8').trim()
    const c = new ContextSession({ socket: launched.socket, token, role: 'command', timeoutMs: 10000 })
    let quit = false

    try {
      await c.ready()
      const hello = await c.request({
        v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token,
      })

      check(hello.ok === true, 'restore hello failed')
      const first = await readView(c)
      const fm = findSessionView(first.view, 'ses_main')
      const fs = findSessionView(first.view, 'ses_sub')
      const fe = findEditable(first.view, 'parser.go')

      check(fe && fe.buffer.text.includes('// base restore'),
        'restore first frame missing restored parser.go buffer')
      check(fm && fm.external.reattach === 'pending' &&
            fs && fs.external.reattach === 'pending',
            'restore first frame did not leave Code views pending')
      const firstFrameMs = nowMs() - t0

      const sub = await c.request({ v: 1, op: 'subscribe', since_seq: first.seq })

      check(sub.ok === true, 'restore subscribe failed')
      await waitUntil(async () => {
        const rv = await readView(c)
        const m = findSessionView(rv.view, 'ses_main')
        const s = findSessionView(rv.view, 'ses_sub')
        if (!m || !s || m.external.reattach !== 'attached' ||
            s.external.reattach !== 'attached')
          return false
        const tool = m.external.parts.find(p => p.type === 'tool' &&
          p.tool === 'edit' && p.status === 'completed')
        return tool && Array.isArray(tool.diff) && tool.diff.length > 0 &&
          s.external.status === 'done' &&
          s.external.parts.some(p => p.type === 'text' && p.text === 'Found 2 tests')
      }, 'restore async reattach + diff/subagent state', 4000, 5)
      const fullReattachMs = nowMs() - t0
      let cur = await readView(c)
      const steer = await c.request({
        v: 1, op: 'code-steer', session: 'ses_main',
        text: 'restore metric steer', base_seq: cur.seq,
      })

      check(steer.ok === true, 'restore usable agent steer failed: ' + JSON.stringify(steer).slice(0, 300))
      const usableAgentContextMs = nowMs() - t0
      const tFile = nowMs()
      cur = steer.seq
      const open = await c.request({
        v: 1, op: 'open-file', path: 'parser.go', line: 2, col: 1, base_seq: cur,
      })

      check(open.ok === true, 'restore open-file failed')
      cur = open.seq
      const edit = await c.request({
        v: 1, op: 'apply', event: [ 'type', '// m4 restore metric\n' ], base_seq: cur,
      })

      check(edit.ok === true, 'restore edit failed')
      cur = edit.seq
      const save = await c.request({ v: 1, op: 'save', base_seq: cur })

      check(save.ok === true, 'restore save failed')
      const openEditFileMs = nowMs() - tFile

      check(Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').includes('// m4 restore metric'),
        'restore edit/save did not write workspace file')
      const q = await c.request({ v: 1, op: 'quit' })

      check(q.ok === true, 'restore quit failed')
      quit = true
      await c.close()
      await waitPidGone(launched.pid)
      samples.push({
        first_frame_ms: round(firstFrameMs),
        full_reattach_ms: round(fullReattachMs),
        usable_agent_context_ms: round(usableAgentContextMs),
        open_edit_file_ms: round(openEditFileMs),
      })
    }
    finally {
      if (!quit) {
        try { await c.request({ v: 1, op: 'quit' }) } catch {}
      }
      await c.close().catch(() => {})
      if (!quit) {
        try { Process.kill(launched.pid, 'SIGKILL') } catch {}
      }
    }
  }
  return samples
}

function summarize(samples, keys) {
  const out = { runs: samples.length }

  for (const k of keys) {
    const vals = samples.map(s => s[ k ])

    out[ k ] = {
      median: round(median(vals)), min: round(Math.min(...vals)),
      max: round(Math.max(...vals)), runs: vals,
    }
  }
  return out
}

async function runMetrics(tempRoot) {
  const runs = 5
  const poolDir = Path.join(tempRoot, 'warm-pool')
  const key = getBuildKey(binary)
  const pool = new PoolProc(poolDir, 8)
  const result = {
    definitions: {
      first_frame_ms: 'process spawn (cold/warm activation) or launch -> socket connect + hello + first view rendered',
      usable_agent_context_ms: 'same origin -> Code main view visible/attached and a code-steer accepted',
      open_edit_file_ms: 'from usable agent context -> open-file + edit + save completed and workspace written',
      full_reattach_ms: 'restore origin -> async Code main/subagent reattached with diff/subagent history restored',
    },
    runs,
    modes: {},
  }
  let baseRestore = null

  try {
    const st = await pool.waitReady(8, 8000)

    check(st.build_key === key, 'metrics warm pool build key mismatch')
    const cold = await measureColdOrWarm(tempRoot, 'cold', runs, null)
    const warm = await measureColdOrWarm(tempRoot, 'warm', runs, pool)

    baseRestore = await buildBaseRestore(tempRoot)
    const restore = await measureRestore(tempRoot, runs, baseRestore)

    result.modes.cold = summarize(cold, [ 'first_frame_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ])
    result.modes.warm = summarize(warm, [ 'first_frame_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ])
    result.modes.restore = summarize(restore, [ 'first_frame_ms', 'full_reattach_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ])
    for (const mode of [ 'cold', 'warm', 'restore' ]) {
      const m = result.modes[ mode ]

      check(m.first_frame_ms.median <= 100,
        mode + ' first frame median ' + m.first_frame_ms.median + 'ms exceeds 100ms')
      check(m.usable_agent_context_ms.median <= 2000,
        mode + ' usable agent context median ' + m.usable_agent_context_ms.median + 'ms exceeds 2000ms')
      check(m.open_edit_file_ms.median <= 500,
        mode + ' open/edit/save median ' + m.open_edit_file_ms.median + 'ms exceeds 500ms')
    }
    check(result.modes.restore.full_reattach_ms.median <= 2000,
      'restore full reattach median ' + result.modes.restore.full_reattach_ms.median + 'ms exceeds 2000ms')
    console.log('m4-check: metrics ' + JSON.stringify(result))
    console.log('m4-check: metrics summary cold=' +
      JSON.stringify({ first_frame_ms: result.modes.cold.first_frame_ms.median,
        usable_agent_context_ms: result.modes.cold.usable_agent_context_ms.median,
        open_edit_file_ms: result.modes.cold.open_edit_file_ms.median }) +
      ' warm=' + JSON.stringify({ first_frame_ms: result.modes.warm.first_frame_ms.median,
        usable_agent_context_ms: result.modes.warm.usable_agent_context_ms.median,
        open_edit_file_ms: result.modes.warm.open_edit_file_ms.median }) +
      ' restore=' + JSON.stringify({
        first_frame_ms: result.modes.restore.first_frame_ms.median,
        full_reattach_ms: result.modes.restore.full_reattach_ms.median,
        usable_agent_context_ms: result.modes.restore.usable_agent_context_ms.median,
        open_edit_file_ms: result.modes.restore.open_edit_file_ms.median }))
    return result
  }
  finally {
    await pool.stop().catch(() => {})
  }
}

/* ------------------------------------------------------------------------- */

async function ensureBuild() {
  const env = { ...Process.env }
  const goBinDir = '/home/matt/tools/m2/go/bin'

  if (Fs.existsSync(Path.join(goBinDir, 'go')) &&
      !(env.PATH || '').split(':').includes(goBinDir))
    env.PATH = goBinDir + ':' + (env.PATH || '')
  const r = spawnSync('make', [ '-C', logicDir, 'build' ], { encoding: 'utf8', env })

  if (r.status != 0)
    throw new Error('logic-go build failed: ' + (r.stderr || r.stdout || '').slice(0, 500))
  const h = spawnSync('make', [ '-C', hostDir ], { encoding: 'utf8', env })

  if (h.status != 0)
    throw new Error('host-wayland build failed: ' + (h.stderr || h.stdout || '').slice(0, 500))
}

async function main() {
  await ensureBuild()
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m4-check-'))
  const started = Date.now()

  try {
    runDeterministicHost()
    await runMockHttpCheck(tempRoot)
    await runMetrics(tempRoot)
    if (withReal) {
      const r = spawnSync(Process.execPath, [ realScript ], { encoding: 'utf8', timeout: 120000 })

      if (r.status != 0)
        throw new Error('real-smoke FAILED rc=' + r.status + '\n' + (r.stdout || '') + (r.stderr || ''))
      process.stdout.write((r.stdout || '').trim() + '\n')
    }
    console.log('m4-check: PASS all combined agent+edit acceptance checks in ' +
      (Date.now() - started) + 'ms')
  }
  finally {
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('m4-check: FAIL ' + String(err && (err.stack || err.message) || err))
  Process.exit(1)
})
