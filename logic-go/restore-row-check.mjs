#!/usr/bin/env node

// M6-T22 Code external row cursor/selection restore check.
// Covers additive schema-v1 row state save/reload across async reattach,
// row_id preservation, row_id-missing index clamp, huge/negative/malformed/
// escape-like restore handling, absent-field row-0 compatibility, default
// non-persistent selection, live update preserve/clamp, fixture + mock HTTP
// reattach, canonical .state/.frame stability, and no token/secret leakage.
// Stdlib Node only; accepts the service binary path.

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
const binary = Path.resolve(Process.argv[ 2 ] ||
  Path.join(logicDir, '.build', 'trich-service'))
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const contextId = 'ctx-restore-row'

const DIFF = [
  '@@ -3,2 +5,3 @@',
  '-oldA',
  '+newA',
  '+newB',
  ' ctx',
  '@@ -20 +25 @@',
  '-oldC',
  '+newC',
].join('\n')

const SECRET_VALUES = [
  'ROW_SECRET_TOKEN', 'ROW_SECRET_VAL', 'ROW_SECRET_PASS', 'ROW_SECRET_URL',
  'ROW_MOCK_PASSWORD', 'LOAD_ROW_SECRET',
]

function fixtureEvents() {
  return [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: {
      sessionID: 'ses_main', title: 'Row Restore Main', agent: 'build',
    } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_diff',
      name: 'edit', input: { filePath: 'parser.go' },
    } },
    { type: 'session.tool.success', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_diff',
      name: 'edit', content: [ { type: 'text', text: 'Updated parser.go' } ],
      metadata: { filePath: 'parser.go', diff: DIFF },
    } },
    { type: 'permission.asked', data: {
      id: 'perm_main', sessionID: 'ses_main', action: 'edit',
      resources: [ 'parser.go' ],
      metadata: {
        path: 'parser.go', line: 3, label: 'Edit parser',
        token: 'ROW_SECRET_TOKEN', secret: 'ROW_SECRET_VAL',
        password: 'ROW_SECRET_PASS',
        url: 'https://user:ROW_SECRET_URL@example.invalid/x',
      },
    } },
    { type: 'form.created', data: {
      sessionID: 'ses_main',
      form: { id: 'form_main', title: 'Choose scope', fields: [] },
    } },
    { type: 'session.created', data: {
      sessionID: 'ses_sub', parentID: 'ses_main', title: 'scan tests',
      agent: 'explore',
    } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_sub', assistantMessageID: 'msg_sub', id: 'call_sub_err',
      name: 'bash', input: { command: 'ls' },
    } },
    { type: 'session.tool.failed', data: {
      sessionID: 'ses_sub', assistantMessageID: 'msg_sub', id: 'call_sub_err',
      name: 'bash', content: [ { type: 'text', text: 'exit 1' } ],
      error: { message: 'command failed' },
    } },
    { type: 'session.execution.succeeded', data: { sessionID: 'ses_sub' } },
  ]
}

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

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

function findSessionView(view, sessionId) {
  return view.views.find(v => v.kind === 'external-stream' &&
    v.external && v.external.session_id === sessionId) || null
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'notes\n', 'utf8')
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
        out[ relPath ] = { kind: 'file', content: Fs.readFileSync(full, 'utf8') }
      }
    }
  }
  walk('')
  return out
}

function assertNoSecrets(text, secrets, label) {
  for (const secret of secrets) {
    if (!secret)
      continue
    check(!text.includes(secret), label + ' leaked secret/token ' + secret)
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

class ServiceProc {
  constructor(args, label, env) {
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, args, {
      stdio: [ 'ignore', 'pipe', 'pipe' ],
      env: { ...Process.env, ...(env || {}) },
    })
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
        reject(new Error('timeout waiting for ' + desc))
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

async function connectHello(socketPath, token) {
  const client = new SocketClient(socketPath)

  await client.connect()
  const hello = await client.request({
    v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role: 'command', token,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  let counter = 0

  const rq = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await client.request({ v: 1, id, op, ...fields })
  }
  return { client, rq, hello }
}

async function startService(opts) {
  const runtimeDir = opts.runtimeDir
  const socketPath = Path.join(runtimeDir, 'context.sock')
  const tokenPath = Path.join(runtimeDir, 'token')

  Fs.mkdirSync(runtimeDir, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtimeDir, 0o700)
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtimeDir,
    '--work', opts.work,
    '--context-id', contextId,
    '--role', 'command',
    '--subscribe-queue', '16', '--response-queue', '64',
    '--dir-watch-interval', '0',
  ]

  if (opts.opencodeUrl)
    args.push('--opencode-url', opts.opencodeUrl)
  else
    args.push('--opencode-fixture', opts.fixture)
  if (opts.tokenEnv)
    args.push('--opencode-token-env', opts.tokenEnv)
  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  const svc = new ServiceProc(args, opts.label || 'ctx', opts.env)

  try {
    await waitUntil(() => {
      if (svc.exitInfo)
        fail('service exited early code=' + svc.exitInfo.code +
          ' stderr=' + svc.stderr.trim())
      return Fs.existsSync(socketPath) && Fs.existsSync(tokenPath)
    }, (opts.label || 'ctx') + ' socket/token', 5000, 5)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw err
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  const hello = await connectHello(socketPath, token)

  return {
    svc, client: hello.client, rq: hello.rq, hello: hello.hello,
    token, socketPath, tokenPath, runtimeDir,
  }
}

async function stopService(handle, label, secrets) {
  const q = await handle.rq('quit')

  check(q.ok === true && q.quitting === true, label + ' quit failed: ' +
    JSON.stringify(q).slice(0, 200))
  const exit = await handle.svc.waitExit()

  check(exit.code === 0, label + ' exit want 0 got ' + JSON.stringify(exit) +
    ' stderr=' + handle.svc.stderr.trim())
  check(!Fs.existsSync(handle.socketPath) && !Fs.existsSync(handle.tokenPath),
    label + ' socket/token not cleaned on quit')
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

function mainExternalRow(saved, viewId) {
  const v = saved.views.find(x => x.id === viewId)

  check(v && v.external, 'missing saved external view ' + viewId)
  return v.external
}

function expectRowFieldsExt(ext, label) {
  check(ext.row === undefined && ext.row_id === undefined && ext.items === undefined,
    label + ' unexpectedly persisted row fields: ' +
    JSON.stringify({ row: ext.row, row_id: ext.row_id, items: ext.items }))
}

function expectExplicitRowFieldsExt(ext, row, rowId, label) {
  check(ext.row === row && ext.row_id === rowId &&
    Array.isArray(ext.items) && ext.items.length === 1 && ext.items[ 0 ] === rowId,
    label + ' explicit row fields mismatch: ' +
    JSON.stringify({ row: ext.row, row_id: ext.row_id, items: ext.items,
      want: { row, rowId } }))
}

function checkSelected(view, sessionId, row, rowId, label) {
  const v = findSessionView(view, sessionId)

  check(v != null, label + ' missing view ' + sessionId)
  check(v.rows.length > row, label + ' row out of range: ' +
    JSON.stringify({ row, rows: v.rows.map(r => r.id) }))
  check(v.cursor.kind === 'row' && v.cursor.row === row &&
    v.cursor.row_id === rowId &&
    v.selection.kind === 'row' && v.selection.row === row &&
    v.selection.row_id === rowId &&
    Array.isArray(v.selection.items) && v.selection.items[ 0 ] === rowId,
    label + ' selection mismatch: ' + JSON.stringify({
      cursor: v.cursor, selection: v.selection, rows: v.rows.map(r => r.id),
      want: { row, rowId },
    }))
}

async function waitAttached(handle, sessionId, label) {
  return await waitUntil(async () => {
    const rv = await handle.rq('view')

    if (!rv.ok)
      return null
    const ext = findSessionView(rv.view, sessionId)

    if (ext && ext.external.reattach === 'attached')
      return { view: rv.view, seq: rv.seq, ext }
    return null
  }, label + ' attached', 4000, 10)
}

async function withRestore(root, fixture, work, name, restoreFile, opts, fn) {
  const runtimeDir = Path.join(root, 'runtime-' + name)
  const handle = await startService({
    runtimeDir, work, contextId, fixture, restoreFile,
    reattachDelayMs: opts.reattachDelayMs !== undefined ? opts.reattachDelayMs : 250,
    reattachTimeoutMs: opts.reattachTimeoutMs !== undefined ? opts.reattachTimeoutMs : 3000,
    label: name,
  })

  try {
    const first = await handle.rq('view')

    check(first.ok === true, name + ' first view failed')
    return await fn({ handle, firstView: first.view, firstSeq: first.seq })
  }
  finally {
    if (handle.svc.exitInfo == null)
      await stopService(handle, name, SECRET_VALUES).catch(async () => {
        await killService(handle)
      })
    else
      await killService(handle)
  }
}

/* ------------------------------------------------------------------------- */
/* Mock opencode v2 HTTP/SSE adapter for live + restore row selection        */

function startMockOpenCode(password, sessions, history) {
  const expectedAuth = 'Basic ' + Buffer.from('opencode:' + password).toString('base64')
  const sockets = new Set()
  let sseRes = null
  let sseConnected = false
  const server = Http.createServer((req, res) => {
    const auth = req.headers.authorization || ''
    const url = new URL(req.url, 'http://127.0.0.1')
    const p = url.pathname

    req.resume()
    req.on('end', () => {
      if (auth !== expectedAuth) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
        return
      }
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
      if (req.method === 'GET' && p === '/api/session/' + sessions[ 0 ].id) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: sessions[ 0 ] }))
        return
      }
      if (req.method === 'GET' && p === '/api/session/' + sessions[ 0 ].id + '/message') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: history }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/' + sessions[ 0 ].id + '/') &&
          (p.endsWith('/permission') || p.endsWith('/form') || p.endsWith('/question'))) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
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
    get sseConnected() { return sseConnected },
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

/* ------------------------------------------------------------------------- */

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  if (!Fs.existsSync(contractScript))
    fail('missing contract script ' + contractScript)
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-restore-row-'))
  const root = Path.join(tempRoot, 'fixture')
  const work = Path.join(root, 'work')
  const outside = Path.join(tempRoot, 'outside')
  const restorePath = Path.join(root, 'restore.json')
  const defaultRestorePath = Path.join(root, 'restore-default.json')
  const fixture = Path.join(root, 'fixture.events.jsonl')
  const secrets = [ ...SECRET_VALUES ]

  Fs.mkdirSync(root, { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'outside\n', 'utf8')
  writeWork(work)
  writeFixture(fixture, fixtureEvents())

  try {
    // -----------------------------------------------------------------------
    // 1. Live fixture: default save omits row state; explicit select persists
    // additively as row/row_id/items with no parts/tokens/secrets/URLs.
    let saved, savedMain, savedSub, mainViewID, subViewID, baselineState, baselineFrame
    let savedToken

    {
      const svc = await startService({
        runtimeDir: Path.join(root, 'runtime-live'), work, contextId, fixture,
        restoreFile: restorePath, label: 'live',
      })

      try {
        savedToken = svc.token
        secrets.push(svc.token)
        const r0 = await svc.rq('view')

        check(r0.ok === true, 'live initial view failed')
        let seq = r0.seq
        let view = r0.view
        const main = findSessionView(view, 'ses_main')
        const sub = findSessionView(view, 'ses_sub')

        check(main && sub, 'fixture main/sub views missing')
        mainViewID = main.id
        subViewID = sub.id
        check(main.rows.length === 13 &&
          main.rows[ 0 ].id === 'part:call_diff' &&
          main.rows[ 3 ].id === 'part:call_diff:diff:2' &&
          main.rows[ 12 ].id === 'status',
          'fixture main rows mismatch: ' + JSON.stringify(main.rows.map(x => x.id)))
        checkSelected(view, 'ses_main', 0, 'part:call_diff', 'live default')
        checkSelected(view, 'ses_sub', 0, 'part:call_sub_err', 'live default sub')

        const st0 = await svc.rq('state')

        check(st0.ok === true, 'live state failed')
        baselineState = st0.state
        baselineFrame = st0.frame
        const defaultSave = await svc.rq('restore-save')

        check(defaultSave.ok === true, 'default restore-save failed')
        const defaultText = Fs.readFileSync(restorePath, 'utf8')
        const savedDefault = JSON.parse(defaultText)

        expectRowFieldsExt(mainExternalRow(savedDefault, mainViewID),
          'default save main')
        expectRowFieldsExt(mainExternalRow(savedDefault, subViewID),
          'default save sub')
        Fs.copyFileSync(restorePath, defaultRestorePath)
        Fs.chmodSync(defaultRestorePath, 0o600)

        const r1 = await svc.rq('code-row', {
          action: 'select', session: 'ses_main',
          row_id: 'part:call_diff:diff:2', base_seq: seq,
        })

        check(r1.ok === true && r1.row === 3 &&
          r1.row_id === 'part:call_diff:diff:2',
          'explicit select mismatch: ' + JSON.stringify(r1).slice(0, 400))
        seq = r1.seq
        view = r1.view
        checkSelected(view, 'ses_main', 3, 'part:call_diff:diff:2', 'after select')
        const st1 = await svc.rq('state')

        check(st1.state === baselineState && st1.frame === baselineFrame,
          'explicit selection changed canonical .state/.frame')

        const save1 = await svc.rq('restore-save')

        check(save1.ok === true, 'explicit restore-save failed')
        check((Fs.statSync(restorePath).mode & 0o777) === 0o600,
          'restore file mode want 0600')
        const bytes1 = Fs.readFileSync(restorePath)
        const text1 = bytes1.toString('utf8')

        saved = JSON.parse(text1)
        savedMain = mainExternalRow(saved, mainViewID)
        savedSub = mainExternalRow(saved, subViewID)
        expectExplicitRowFieldsExt(savedMain, 3, 'part:call_diff:diff:2',
          'saved main')
        expectRowFieldsExt(savedSub, 'saved sub')
        check(savedMain.parts === undefined,
          'restore file must not persist external parts')
        assertNoSecrets(text1, secrets, 'restore file')
        check(!text1.includes('"token"') && !text1.includes('"secret"') &&
          !text1.includes('https://') && !text1.includes('http://'),
          'restore file leaked token/secret/URL')
        const save2 = await svc.rq('restore-save')

        check(save2.ok === true &&
          Buffer.compare(bytes1, Fs.readFileSync(restorePath)) === 0,
          'restore-save with row state not deterministic')
        await stopService(svc, 'live', secrets)
      }
      finally {
        await killService(svc)
      }
      console.log('restore-row-check: PASS explicit row save additive/deterministic/no secrets')
    }

    // -----------------------------------------------------------------------
    // 2. Restore fixture: pending first frame deterministic, then settle
    // reconciles by saved row_id (replay adds rows and shifts index).
    {
      await withRestore(root, fixture, work, 'preserve', restorePath,
        { reattachDelayMs: 250, reattachTimeoutMs: 3000 }, async ctx => {
          const { handle, firstView } = ctx
          const pMain = findSessionView(firstView, 'ses_main')

          check(pMain && pMain.external.reattach === 'pending',
            'restore first frame not pending: ' +
            JSON.stringify(pMain && pMain.external.reattach))
          check(pMain.rows.length === 4 &&
            pMain.rows.map(x => x.id).join(',') ===
              'permission:perm_main,question:form_main,reattach,status',
            'pending rows mismatch: ' + JSON.stringify(pMain.rows.map(x => x.id)))
          checkSelected(firstView, 'ses_main', 3, 'status',
            'pending row state')
          const pSub = findSessionView(firstView, 'ses_sub')

          check(pSub && pSub.rows.map(x => x.id).join(',') ===
            'reattach,status',
            'pending sub rows mismatch: ' +
            JSON.stringify(pSub && pSub.rows.map(x => x.id)))
          checkSelected(firstView, 'ses_sub', 0, 'reattach',
            'pending default sub row state')
          const stP = await handle.rq('state')

          check(stP.state === baselineState && stP.frame === baselineFrame,
            'pending first frame changed canonical .state/.frame')
          checkContract(root, stP.state, stP.frame, 'restore-row-pending')
          const att = await waitAttached(handle, 'ses_main', 'preserve')

          check(att.ext.rows.length === 13,
            'attached rows mismatch: ' + JSON.stringify(att.ext.rows.map(x => x.id)))
          checkSelected(att.view, 'ses_main', 3, 'part:call_diff:diff:2',
            'preserved by row_id')
          checkSelected(att.view, 'ses_sub', 0, 'part:call_sub_err',
            'sub default after attach')
          const stA = await handle.rq('state')

          check(stA.state === baselineState && stA.frame === baselineFrame,
            'attached restore changed canonical .state/.frame')
          const resave = await handle.rq('restore-save')

          check(resave.ok === true, 'restore-save after attach failed')
          const rs = JSON.parse(Fs.readFileSync(restorePath, 'utf8'))

          expectExplicitRowFieldsExt(mainExternalRow(rs, mainViewID), 3,
            'part:call_diff:diff:2', 'resaved main after attach')
          expectRowFieldsExt(mainExternalRow(rs, subViewID),
            'resaved default sub after attach')
          const payload = JSON.stringify(att.view) + stA.state + stA.frame +
            Fs.readFileSync(restorePath, 'utf8') + handle.svc.stdout + handle.svc.stderr

          assertNoSecrets(payload, secrets, 'preserved restore')
          await stopService(handle, 'preserve', secrets)
          console.log('restore-row-check: PASS pending state + row_id preserve across async reattach')
        })
    }

    // -----------------------------------------------------------------------
    // 3. row_id missing -> deterministic clamp of saved index; saved row_id
    // not present in final rows -> clamp saved index; huge index clamps.
    {
      const cases = [
        {
          name: 'no-row-id',
          mutate: c => {
            const ext = mainExternalRow(c, mainViewID)

            delete ext.row_id
            ext.row = 6
          },
          wantRow: 6, wantID: 'part:call_diff:diff:5',
        },
        {
          name: 'missing-row-id',
          mutate: c => {
            const ext = mainExternalRow(c, mainViewID)

            ext.row_id = 'part:missing_row:diff:99'
            ext.row = 4
            ext.items = [ 'part:missing_row:diff:99' ]
          },
          wantRow: 4, wantID: 'part:call_diff:diff:3',
        },
        {
          name: 'huge-row',
          mutate: c => {
            const ext = mainExternalRow(c, mainViewID)

            delete ext.row_id
            delete ext.items
            ext.row = 999999999
          },
          wantRow: 12, wantID: 'status',
        },
      ]

      for (const tc of cases) {
        const c = clone(saved)
        const p = Path.join(root, 'restore-' + tc.name + '.json')

        tc.mutate(c)
        Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
        await withRestore(root, fixture, work, tc.name, p, {
          reattachDelayMs: 200, reattachTimeoutMs: 3000,
        }, async ctx => {
          const { handle, firstView } = ctx
          const pMain = findSessionView(firstView, 'ses_main')

          check(pMain.external.reattach === 'pending' &&
            pMain.cursor.kind === 'row' && pMain.cursor.row === 3 &&
            pMain.cursor.row_id === 'status',
            tc.name + ' pending clamp mismatch: ' +
            JSON.stringify({ cursor: pMain.cursor }))
          const att = await waitAttached(handle, 'ses_main', tc.name)

          checkSelected(att.view, 'ses_main', tc.wantRow, tc.wantID,
            tc.name + ' final clamp')
          const resave = await handle.rq('restore-save')

          check(resave.ok === true, tc.name + ' resave failed')
          const rs = JSON.parse(Fs.readFileSync(p, 'utf8'))

          expectExplicitRowFieldsExt(mainExternalRow(rs, mainViewID),
            tc.wantRow, tc.wantID, tc.name + ' resaved clamp')
          await stopService(handle, tc.name, secrets)
          console.log('restore-row-check: PASS ' + tc.name +
            ' clamp -> row ' + tc.wantRow + ' (' + tc.wantID + ')')
        })
      }
    }

    // -----------------------------------------------------------------------
    // 4. Malformed/negative/escape-like row restore inputs reject cleanly
    // (exit 2 structured restore error) without workspace mutation or leak.
    {
      const badDir = Path.join(root, 'bad')

      Fs.mkdirSync(badDir, { recursive: true })
      const badCases = []

      function add(name, mutate) {
        const c = clone(saved)

        mutate(c)
        const p = Path.join(badDir, name + '.json')

        Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
        badCases.push({ name, path: p })
      }

      add('row-negative', c => { mainExternalRow(c, mainViewID).row = -1 })
      add('row-string', c => { mainExternalRow(c, mainViewID).row = '3' })
      add('row-float', c => { mainExternalRow(c, mainViewID).row = 1.5 })
      add('row-overflow', c => {
        mainExternalRow(c, mainViewID).row = '999999999999999999999999'
      })
      add('row-id-number', c => { mainExternalRow(c, mainViewID).row_id = 7 })
      add('row-id-control', c => {
        mainExternalRow(c, mainViewID).row_id = 'part:bad\u0001'
      })
      add('row-id-url', c => {
        mainExternalRow(c, mainViewID).row_id =
          'https://user:LOAD_ROW_SECRET@example.invalid/x'
      })
      add('row-id-escape', c => {
        mainExternalRow(c, mainViewID).row_id = '../outside/secret.txt'
      })
      add('row-id-abs', c => {
        mainExternalRow(c, mainViewID).row_id = '/etc/passwd'
      })
      add('items-string', c => { mainExternalRow(c, mainViewID).items = 'x' })
      add('items-mixed', c => {
        mainExternalRow(c, mainViewID).items = [ 'ok', 5 ]
      })
      add('items-escape', c => {
        mainExternalRow(c, mainViewID).items = [ '../escape' ]
      })
      add('items-empty', c => {
        mainExternalRow(c, mainViewID).items = [ '' ]
      })
      add('items-too-many', c => {
        mainExternalRow(c, mainViewID).items =
          Array.from({ length: 33 }, (_, i) => 'part:item' + i)
      })
      {
        const p = Path.join(badDir, 'bad-json.json')

        Fs.writeFileSync(p, '{ not json\n', 'utf8')
        badCases.push({ name: 'bad-json', path: p })
      }
      const workSnap = JSON.stringify(snapshotTree(work))
      const outSnap = JSON.stringify(snapshotTree(outside))

      for (const tc of badCases) {
        const cp = spawnSync(binary, [
          '--protocol', 'stdio', '--protocol-version', '1',
          '--work', work, '--restore-file', tc.path,
          '--context-id', contextId,
        ], { input: '', encoding: 'utf8', timeout: 4000 })

        check(cp.status === 2,
          'bad restore ' + tc.name + ' exit want 2 got ' + cp.status +
          ' stderr=' + (cp.stderr || '').trim().slice(0, 300))
        check((cp.stderr || '').includes('trich-slice: restore:'),
          'bad restore ' + tc.name + ' missing structured restore error: ' +
          (cp.stderr || '').trim())
        assertNoSecrets((cp.stderr || '') + (cp.stdout || ''), secrets,
          'bad restore ' + tc.name + ' output')
        check(JSON.stringify(snapshotTree(work)) === workSnap &&
          JSON.stringify(snapshotTree(outside)) === outSnap,
          'bad restore ' + tc.name + ' mutated workspace/outside')
      }
      console.log('restore-row-check: PASS malformed/negative/escape-like row rejection (' +
        badCases.length + ' cases)')
    }

    // -----------------------------------------------------------------------
    // 5. Absent row fields preserve row-0 compat and default non-explicit
    // selection stays non-persistent across pending -> attached reattach.
    {
      const p = Path.join(root, 'restore-absent.json')

      Fs.copyFileSync(defaultRestorePath, p)
      Fs.chmodSync(p, 0o600)
      await withRestore(root, fixture, work, 'absent', p, {
        reattachDelayMs: 200, reattachTimeoutMs: 3000,
      }, async ctx => {
        const { handle, firstView } = ctx
        const pMain = findSessionView(firstView, 'ses_main')

        check(pMain.external.reattach === 'pending' &&
          pMain.rows.length === 4 &&
          pMain.cursor.row === 0 && pMain.cursor.row_id === pMain.rows[ 0 ].id &&
          pMain.selection.row_id === pMain.rows[ 0 ].id,
          'absent pending default row mismatch: ' +
          JSON.stringify({ cursor: pMain.cursor, selection: pMain.selection }))
        const att = await waitAttached(handle, 'ses_main', 'absent')

        checkSelected(att.view, 'ses_main', 0, 'part:call_diff',
          'absent attached default')
        checkSelected(att.view, 'ses_sub', 0, 'part:call_sub_err',
          'absent attached default sub')
        const st = await handle.rq('state')

        check(st.state === baselineState && st.frame === baselineFrame,
          'absent restore changed canonical .state/.frame')
        const resave = await handle.rq('restore-save')

        check(resave.ok === true, 'absent resave failed')
        const rs = JSON.parse(Fs.readFileSync(p, 'utf8'))

        expectRowFieldsExt(mainExternalRow(rs, mainViewID),
          'absent resaved main (default non-persistent)')
        expectRowFieldsExt(mainExternalRow(rs, subViewID),
          'absent resaved sub (default non-persistent)')
        await stopService(handle, 'absent', secrets)
        console.log('restore-row-check: PASS absent fields row-0 compat + default non-persistent')
      })
    }

    // -----------------------------------------------------------------------
    // 6. Mock HTTP live stream selection preserve/clamp, then restore-save/
    // reload + async HTTP/SSE replay preserves selection by row_id.
    {
      const httpRoot = Path.join(tempRoot, 'http')
      const httpWork = Path.join(httpRoot, 'work')
      const httpRestore = Path.join(httpRoot, 'restore.json')
      const password = 'ROW_MOCK_PASSWORD'
      const sessions = [ {
        id: 'ses_http', title: 'HTTP Row Main', agent: 'build',
        location: { directory: httpWork }, time: { created: 1 },
      } ]

      Fs.mkdirSync(httpWork, { recursive: true })
      Fs.writeFileSync(Path.join(httpWork, 'parser.go'),
        Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n', 'utf8')
      const liveMock = startMockOpenCode(password, sessions, [])
      const livePort = await liveMock.ready
      let liveSvc
      let httpBaseline = null
      let httpBaselineFrame = null
      let liveDiffIndex = -1

      try {
        liveSvc = await startService({
          runtimeDir: Path.join(httpRoot, 'runtime-live'), work: httpWork, contextId,
          opencodeUrl: 'http://127.0.0.1:' + livePort,
          tokenEnv: 'ROW_MOCK_AUTH',
          env: { ROW_MOCK_AUTH: 'opencode:' + password },
          restoreFile: httpRestore, label: 'http-live',
          reattachDelayMs: 0, reattachTimeoutMs: 2000,
        })
        secrets.push(liveSvc.token)
        await waitUntil(() => liveMock.sseConnected, 'mock live SSE connected', 3000, 10)
        const attachState = await liveSvc.rq('state')
        const attach = await liveSvc.rq('code-session', {
          action: 'attach', session: 'ses_http', base_seq: attachState.seq,
        })

        check(attach.ok === true && attach.attached === true &&
          attach.session_id === 'ses_http',
          'mock live explicit attach failed: ' + JSON.stringify(attach).slice(0, 400))
        await waitUntil(async () => {
          const rv = await liveSvc.rq('view')

          return findSessionView(rv.view, 'ses_http') ? rv : null
        }, 'mock live session attached view', 3000, 10)

        liveMock.broadcast({
          type: 'session.inbox.enqueued',
          data: { sessionID: 'ses_http', inboxID: 'inbox_http',
                  item: { type: 'user', payload: { text: 'hello http' } } },
        })
        liveMock.broadcast({
          type: 'session.inbox.delivered',
          data: { sessionID: 'ses_http', inboxID: 'inbox_http' },
        })
        const baseView = await waitUntil(async () => {
          const rv = await liveSvc.rq('view')
          const v = findSessionView(rv.view, 'ses_http')

          return v && v.rows.length === 3 &&
            v.rows[ 0 ].id === 'part:inbox_http' ? rv : null
        }, 'mock live content row', 4000, 10)
        let seq = baseView.seq
        let r = await liveSvc.rq('code-row', {
          action: 'select', session: 'ses_http', row_id: 'status',
          base_seq: seq,
        })

        check(r.ok === true && r.row === 2 && r.row_id === 'status',
          'http live status select mismatch: ' + JSON.stringify(r).slice(0, 400))
        seq = r.seq

        liveMock.broadcast({
          type: 'permission.v2.asked',
          data: { id: 'perm_http', sessionID: 'ses_http', action: 'edit',
                  resources: [ 'parser.go' ] },
        })
        const withPerm = await waitUntil(async () => {
          const rv = await liveSvc.rq('view')
          const v = findSessionView(rv.view, 'ses_http')

          return v && v.rows.length === 4 &&
            v.rows.some(x => x.id === 'permission:perm_http') ? rv : null
        }, 'http live permission row', 4000, 10)

        checkSelected(withPerm.view, 'ses_http', 3, 'status',
          'http live row_id preserve on append')
        liveMock.broadcast({
          type: 'permission.replied',
          data: { sessionID: 'ses_http', id: 'perm_http',
                  requestID: 'perm_http', decision: 'once' },
        })
        const withoutPerm = await waitUntil(async () => {
          const rv = await liveSvc.rq('view')
          const v = findSessionView(rv.view, 'ses_http')

          return v && v.rows.length === 3 ? rv : null
        }, 'http live permission removed', 4000, 10)

        checkSelected(withoutPerm.view, 'ses_http', 2, 'status',
          'http live row_id preserve on removal')

        liveMock.broadcast({
          type: 'permission.v2.asked',
          data: { id: 'perm_http_clamp', sessionID: 'ses_http', action: 'bash',
                  resources: [ 'go test' ] },
        })
        const clampView = await waitUntil(async () => {
          const rv = await liveSvc.rq('view')
          const v = findSessionView(rv.view, 'ses_http')

          return v && v.rows.length === 4 &&
            v.rows.some(x => x.id === 'permission:perm_http_clamp') ? rv : null
        }, 'http live permission clamp row', 4000, 10)

        seq = clampView.seq
        r = await liveSvc.rq('code-row', {
          action: 'select', session: 'ses_http',
          row_id: 'permission:perm_http_clamp', base_seq: seq,
        })
        check(r.ok === true && r.row === 2 &&
          r.row_id === 'permission:perm_http_clamp',
          'http live clamp select mismatch')
        liveMock.broadcast({
          type: 'permission.replied',
          data: { sessionID: 'ses_http', id: 'perm_http_clamp',
                  requestID: 'perm_http_clamp', decision: 'reject' },
        })
        const clamped = await waitUntil(async () => {
          const rv = await liveSvc.rq('view')
          const v = findSessionView(rv.view, 'ses_http')

          return v && v.rows.length === 3 ? rv : null
        }, 'http live permission clamp removal', 4000, 10)

        checkSelected(clamped.view, 'ses_http', 2, 'status',
          'http live explicit clamp')

        liveMock.broadcast({
          type: 'session.tool.called',
          data: { sessionID: 'ses_http', assistantMessageID: 'msg_http',
                  id: 'call_http_diff', name: 'edit',
                  input: { filePath: 'parser.go' } },
        })
        liveMock.broadcast({
          type: 'session.tool.success',
          data: { sessionID: 'ses_http', assistantMessageID: 'msg_http',
                  id: 'call_http_diff', name: 'edit',
                  content: [ { type: 'text', text: 'Updated parser.go' } ],
                  metadata: { filePath: 'parser.go', diff: DIFF } },
        })
        const diffView = await waitUntil(async () => {
          const rv = await liveSvc.rq('view')
          const v = findSessionView(rv.view, 'ses_http')

          return v && v.rows.some(x => x.id === 'part:call_http_diff:diff:2') ? rv : null
        }, 'http live diff rows', 4000, 10)
        liveDiffIndex =
          findSessionView(diffView.view, 'ses_http').rows
            .findIndex(x => x.id === 'part:call_http_diff:diff:2')

        check(liveDiffIndex >= 0, 'http live diff:2 row missing')
        seq = diffView.seq
        r = await liveSvc.rq('code-row', {
          action: 'select', session: 'ses_http',
          row_id: 'part:call_http_diff:diff:2', base_seq: seq,
        })
        check(r.ok === true && r.row === liveDiffIndex &&
          r.row_id === 'part:call_http_diff:diff:2',
          'http live diff select mismatch: ' + JSON.stringify(r).slice(0, 400))
        checkSelected(r.view, 'ses_http', liveDiffIndex,
          'part:call_http_diff:diff:2', 'http live diff selected')
        const stBase = await liveSvc.rq('state')

        check(stBase.ok === true, 'http live state failed')
        httpBaseline = stBase.state
        httpBaselineFrame = stBase.frame
        const save = await liveSvc.rq('restore-save')

        check(save.ok === true, 'http live restore-save failed')
        const savedText = Fs.readFileSync(httpRestore, 'utf8')
        const savedHttp = JSON.parse(savedText)
        const savedHttpMain = savedHttp.views.find(v => v.kind === 'external-stream')

        check(savedHttpMain && savedHttpMain.external.row === liveDiffIndex &&
          savedHttpMain.external.row_id === 'part:call_http_diff:diff:2' &&
          Array.isArray(savedHttpMain.external.items) &&
          savedHttpMain.external.items[ 0 ] === 'part:call_http_diff:diff:2',
          'http saved row fields mismatch: ' +
          JSON.stringify(savedHttpMain && savedHttpMain.external))
        check(savedHttpMain.external.parts === undefined,
          'http restore file persisted external parts')
        assertNoSecrets(savedText, secrets, 'http restore file')
        await stopService(liveSvc, 'http-live', secrets)
        liveSvc = null
      }
      finally {
        await killService(liveSvc)
        await liveMock.close()
      }

      // Restore against a mock HTTP server whose history replays the diff tool
      // row, so the saved row_id exists only after async replay and its index
      // differs from the saved index.
      const history = [ {
        id: 'msg_http_hist', sessionID: 'ses_http', type: 'assistant',
        time: { created: 2 },
        content: [ {
          type: 'tool', id: 'call_http_diff', name: 'edit',
          state: {
            status: 'completed', input: { filePath: 'parser.go' },
            metadata: { filePath: 'parser.go', diff: DIFF },
            content: [ { type: 'text', text: 'Updated parser.go' } ],
          },
        } ],
      } ]
      const restoreMock = startMockOpenCode(password, sessions, history)
      const restorePort = await restoreMock.ready
      const restoreSvc = await startService({
        runtimeDir: Path.join(httpRoot, 'runtime-restore'), work: httpWork,
        contextId, opencodeUrl: 'http://127.0.0.1:' + restorePort,
        tokenEnv: 'ROW_MOCK_AUTH',
        env: { ROW_MOCK_AUTH: 'opencode:' + password },
        restoreFile: httpRestore, label: 'http-restore',
        reattachDelayMs: 200, reattachTimeoutMs: 3000,
      })

      try {
        secrets.push(restoreSvc.token)
        const first = await restoreSvc.rq('view')

        check(first.ok === true, 'http restored first view failed')
        const pExt = findSessionView(first.view, 'ses_http')

        check(pExt && pExt.external.reattach === 'pending' &&
          pExt.rows.map(x => x.id).join(',') === 'reattach,status',
          'http restored pending rows mismatch: ' +
          JSON.stringify(pExt && pExt.rows.map(x => x.id)))
        checkSelected(first.view, 'ses_http', 1, 'status',
          'http restored pending clamp')
        const stP = await restoreSvc.rq('state')

        check(stP.state === httpBaseline && stP.frame === httpBaselineFrame,
          'http restored first frame changed canonical .state/.frame')
        const att = await waitAttached(restoreSvc, 'ses_http', 'http-restore')
        const attExt = findSessionView(att.view, 'ses_http')
        const finalDiffIndex = attExt.rows
          .findIndex(x => x.id === 'part:call_http_diff:diff:2')

        check(finalDiffIndex >= 0 && finalDiffIndex !== liveDiffIndex,
          'http restored final row index mismatch: ' +
          JSON.stringify({ finalDiffIndex, liveDiffIndex,
            rows: attExt.rows.map(x => x.id) }))
        checkSelected(att.view, 'ses_http', finalDiffIndex,
          'part:call_http_diff:diff:2', 'http restored row_id preserve')
        const stA = await restoreSvc.rq('state')

        check(stA.state === httpBaseline && stA.frame === httpBaselineFrame,
          'http restored attached changed canonical .state/.frame')
        checkContract(httpRoot, stA.state, stA.frame, 'restore-row-http')
        const resave = await restoreSvc.rq('restore-save')

        check(resave.ok === true, 'http restored re-save failed')
        const reText = Fs.readFileSync(httpRestore, 'utf8')
        const reSaved = JSON.parse(reText)
        const reMain = reSaved.views.find(v => v.kind === 'external-stream')

        check(reMain && reMain.external.row === finalDiffIndex &&
          reMain.external.row_id === 'part:call_http_diff:diff:2' &&
          Array.isArray(reMain.external.items) &&
          reMain.external.items[ 0 ] === 'part:call_http_diff:diff:2',
          'http resaved row fields mismatch: ' +
          JSON.stringify(reMain && reMain.external))
        check(reMain.external.parts === undefined,
          'http resaved restore file persisted external parts')
        assertNoSecrets(JSON.stringify(att.view) + stA.state + stA.frame + reText +
          restoreSvc.svc.stdout + restoreSvc.svc.stderr, secrets,
          'http restored restore')
        await stopService(restoreSvc, 'http-restore', secrets)
        console.log('restore-row-check: PASS mock HTTP live preserve/clamp + restore row_id replay')
      }
      finally {
        await killService(restoreSvc)
        await restoreMock.close()
      }
    }

    console.log('restore-row-check: PASS all M6-T22 Code row restore checks')
  }
  finally {
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('restore-row-check: FAIL ' + (err && err.stack || err))
  Process.exit(1)
})
