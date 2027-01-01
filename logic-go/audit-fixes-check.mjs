#!/usr/bin/env node

// M8-T14 Go adapter/restore audit fixes:
// - strict URL policy (no userinfo/query/fragment) for direct + manifest URLs
// - workspace-scoped HTTP discovery requiring matching location.directory
// - bounded live tool metadata + permission resources/save sanitization
// - restore duplicate/alias collision rejection and attention focus ambiguity

import { spawn, spawnSync } from './test-spawn.mjs'
import { deepStrictEqual } from 'node:assert'
import Fs from 'node:fs'
import Http from 'node:http'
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

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

function findExternalView(view, sessionId, adapterId) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId &&
    (adapterId === undefined || v.external.adapter_id === adapterId)) || null
}

function tempRoot(label) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  return Fs.mkdtempSync(Path.join(base, 'trich-audit-' + label + '-'))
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
      })
    })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[i]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i -= 1
        w.resolve(line)
        continue
      }
      if (this.fatal) {
        this.waiters.splice(i, 1)
        i -= 1
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[0])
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
    '--context-id', opts.contextId || 'ctx-audit',
    '--role', role,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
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
  return { s, request, hello, args, close: () => s.close(), kill: () => s.kill() }
}

async function closeService(svc, label) {
  if (svc.s.exited == null)
    svc.s.child.stdin.end()
  const timer = setTimeout(() => {
    if (svc.s.exited == null)
      svc.s.child.kill('SIGKILL')
  }, 3000)
  const r = await svc.s.exitPromise

  clearTimeout(timer)
  check(r.code === 0 && r.signal == null,
    label + ' exit code=' + r.code + ' signal=' + r.signal +
    ' stderr=' + svc.s.stderr.trim())
  check(svc.s.stderr.trim() === '',
    label + ' unexpected stderr: ' + svc.s.stderr.trim())
}

function makeWork(root, name) {
  const dir = Path.join(root, name)

  Fs.mkdirSync(dir, { recursive: true })
  Fs.writeFileSync(Path.join(dir, 'alpha.go'), 'package alpha\n', 'utf8')
  return dir
}

function testDirectAndManifestURLs(root) {
  const work = makeWork(root, 'url-work')
  const sentinel = 'AUDIT_URL_SECRET_SENTINEL'
  const cases = [
    [ 'userinfo', 'http://user:' + sentinel + '@127.0.0.1:1', 'credentials' ],
    [ 'query', 'http://127.0.0.1:1/?token=' + sentinel, 'query' ],
    [ 'fragment', 'http://127.0.0.1:1/#' + sentinel, 'fragment' ],
  ]

  for (const [ name, url, want ] of cases) {
    const r = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--context-id', 'ctx-url', '--role', 'command',
      '--opencode-url', url,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(r.status === 2, 'direct URL ' + name + ' exit want 2 got ' + r.status)
    check((r.stderr || '').toLowerCase().includes(want),
      'direct URL ' + name + ' stderr missing ' + want + ': ' + (r.stderr || ''))
    assertNoSecrets((r.stdout || '') + (r.stderr || ''), [ sentinel ],
      'direct URL ' + name)
  }
  for (const [ name, url, want ] of cases) {
    const manifest = Path.join(root, 'manifest-' + name + '.json')
    const fixture = Path.join(root, 'empty-' + name + '.jsonl')

    writeFixture(fixture, [ { type: 'server.connected', data: {} } ])
    Fs.writeFileSync(manifest,
      JSON.stringify({ adapters: [ { id: 'a', url } ] }), 'utf8')
    const r = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--context-id', 'ctx-url', '--role', 'command',
      '--opencode-adapters', manifest,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(r.status === 2, 'manifest URL ' + name + ' exit want 2 got ' + r.status)
    check((r.stderr || '').toLowerCase().includes(want),
      'manifest URL ' + name + ' stderr missing ' + want + ': ' + (r.stderr || ''))
    assertNoSecrets((r.stdout || '') + (r.stderr || ''), [ sentinel ],
      'manifest URL ' + name)
  }
  console.log('audit-fixes-check: PASS strict direct/manifest URL validation/no leak')
}

function startDiscoveryMock(sessions) {
  const sockets = new Set()
  const requests = []
  const server = Http.createServer((req, res) => {
    const u = new URL(req.url, 'http://127.0.0.1')
    const p = u.pathname

    requests.push({ method: req.method, path: p })
    req.resume()
    req.on('end', () => {
      const json = obj => {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify(obj))
      }

      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        sockets.add(res)
        res.on('close', () => sockets.delete(res))
        return
      }
      if (req.method === 'GET' && p === '/api/session')
        return json({ data: sessions })
      const mSession = p.match(/^\/api\/session\/([^/]+)$/)

      if (req.method === 'GET' && mSession)
        return json({ data: sessions.find(s => s.id === decodeURIComponent(mSession[1])) || {} })
      if (req.method === 'GET' && /^\/api\/session\/[^/]+\/(message|permission|form|question)$/.test(p))
        return json({ data: [] })
      json({ error: 'not found' })
    })
  })
  server.on('connection', sock => {
    sockets.add(sock)
    sock.on('close', () => sockets.delete(sock))
  })
  return new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => resolve({
      base: 'http://127.0.0.1:' + server.address().port,
      requests,
      async close() {
        for (const s of sockets) {
          try { s.destroy() } catch {}
        }
        await new Promise(done => server.close(done))
      },
    }))
  })
}

async function testDiscoveryLocationScope(root) {
  const work = makeWork(root, 'discover-work')
  const other = makeWork(root, 'discover-other')
  const token = 'AUDIT_DISCOVERY_TOKEN_SENTINEL'
  const realWork = Fs.realpathSync(work)
  const realOther = Fs.realpathSync(other)
  const mock = await startDiscoveryMock([
    { id: 'ses_match', title: 'Match', agent: 'build', location: { directory: realWork }, time: { created: 2 } },
    { id: 'ses_other', title: 'Other', agent: 'build', location: { directory: realOther }, time: { created: 1 } },
    { id: 'ses_missing', title: 'Missing', agent: 'build', time: { created: 3 } },
    { id: 'ses_empty', title: 'Empty', agent: 'build', location: { directory: '' }, time: { created: 4 } },
  ])
  let svc

  try {
    svc = await openService(work, [
      '--opencode-url', mock.base,
      '--opencode-token-env', 'AUDIT_DISCOVERY_AUTH',
    ], {
      contextId: 'ctx-discovery',
      env: { AUDIT_DISCOVERY_AUTH: 'opencode:' + token },
    })
    await waitUntil(() => mock.requests.some(r => r.method === 'GET' && r.path === '/api/event'),
      'discovery mock SSE connection')
    await sleep(150)
    const initial = await svc.request('view')
    const view = initial.view
    const sessions = view.domain.sessions.map(s => s.id)

    // Stored sessions are never auto-imported at startup; only explicit
    // list/attach or restore reattach can create Code views.
    expectEqual(sessions, [],
      'startup must not auto-import sessions by location')
    check(findExternalView(view, 'ses_match') == null &&
      findExternalView(view, 'ses_other') == null &&
      findExternalView(view, 'ses_missing') == null &&
      findExternalView(view, 'ses_empty') == null,
      'startup auto-imported Code views: ' + JSON.stringify(sessions))
    check(!mock.requests.some(r => r.method === 'GET' && r.path === '/api/session'),
      'startup issued automatic session discovery request')
    const st = await svc.request('state')
    const all = JSON.stringify(view) + st.state + st.frame + svc.s.stderr

    assertNoSecrets(all, [ token, mock.base ], 'discovery view/state/frame')
    await closeService(svc, 'discovery')
    svc = null
    console.log('audit-fixes-check: PASS no auto-import by location/automatic discovery request/no leak')
  }
  finally {
    if (svc) {
      svc.kill()
      await svc.s.exitPromise.catch(() => {})
    }
    await mock.close()
  }
}

async function testLiveMetadataSanitization(root) {
  const work = makeWork(root, 'meta-work')
  const fixture = Path.join(root, 'meta.events.jsonl')
  const restoreFile = Path.join(root, 'meta-restore.json')
  const secrets = [
    'TOOL_SECRET_TOKEN', 'TOOL_SECRET_VAL', 'TOOL_SECRET_PASS',
    'TOOL_SECRET_BEARER', 'TOOL_SECRET_URL', 'TOOL_SECRET_NESTED',
    'TOOL_SECRET_PATH', 'TOOL_SECRET_PROGRESS', 'TOOL_SECRET_SUCCESS',
    'TOOL_SECRET_FAIL', 'TOOL_SECRET_AUTH', 'TOOL_SECRET_ABS',
    'PERM_SECRET_URL', 'PERM_SECRET_PATH', 'PERM_SECRET_TOKEN',
    'PERM_SECRET_BEARER', 'PERM_SECRET_SAVE', 'PERM_SECRET_META',
    'PERM_SECRET_VAL',
  ]

  writeFixture(fixture, [
    { type: 'session.created', data: { sessionID: 'ses_meta', title: 'Meta', agent: 'build' } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_meta', assistantMessageID: 'm1', id: 'call1', name: 'edit',
      input: { filePath: 'alpha.go', line: 3 },
      metadata: {
        filePath: 'alpha.go', line: 3,
        token: 'TOOL_SECRET_TOKEN', secret: 'TOOL_SECRET_VAL',
        password: 'TOOL_SECRET_PASS', auth: 'Bearer TOOL_SECRET_BEARER',
        url: 'https://user:TOOL_SECRET_URL@example.invalid/x',
        nested: { ok: 'keep', token: 'TOOL_SECRET_NESTED' },
        absPath: '/home/alice/TOOL_SECRET_PATH/file.go',
      },
    } },
    { type: 'session.tool.progress', data: {
      sessionID: 'ses_meta', assistantMessageID: 'm1', id: 'call1', name: 'edit',
      metadata: { phase: 'running', percent: 50, token: 'TOOL_SECRET_PROGRESS' },
    } },
    { type: 'session.tool.success', data: {
      sessionID: 'ses_meta', assistantMessageID: 'm1', id: 'call1', name: 'edit',
      content: [ { type: 'text', text: 'done' } ],
      metadata: { filePath: 'alpha.go', line: 3, bytes: 42, secret: 'TOOL_SECRET_SUCCESS' },
    } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_meta', assistantMessageID: 'm1', id: 'call2', name: 'bash',
      input: { command: 'true' }, metadata: { token: 'TOOL_SECRET_FAIL' },
    } },
    { type: 'session.tool.failed', data: {
      sessionID: 'ses_meta', assistantMessageID: 'm1', id: 'call2', name: 'bash',
      error: { message: 'failed' },
      metadata: { authorization: 'Bearer TOOL_SECRET_AUTH', filePath: '/tmp/TOOL_SECRET_ABS' },
    } },
    { type: 'permission.asked', data: {
      id: 'perm_meta', sessionID: 'ses_meta', action: 'bash',
      resources: [
        'alpha.go', 'https://user:PERM_SECRET_URL@example.invalid/x',
        '/etc/PERM_SECRET_PATH', 'go test ./...', 'token=PERM_SECRET_TOKEN',
      ],
      save: [ 'always', 'Bearer PERM_SECRET_BEARER', '/tmp/PERM_SECRET_SAVE' ],
      metadata: {
        callID: 'call1', token: 'PERM_SECRET_META', secret: 'PERM_SECRET_VAL',
      },
    } },
  ])
  let svc

  try {
    svc = await openService(work, [ '--opencode-fixture', fixture ], {
      contextId: 'ctx-meta', restoreFile,
    })
    const initial = await svc.request('view')
    const view = initial.view
    const ext = findExternalView(view, 'ses_meta').external

    check(ext, 'metadata session view missing')
    const call1 = ext.parts.find(p => p.id === 'call1')
    const call2 = ext.parts.find(p => p.id === 'call2')

    expectEqual(call1.metadata, { filePath: 'alpha.go', line: 3, bytes: 42 },
      'sanitized tool success metadata')
    check(call2 && call2.metadata === undefined,
      'secret/abs-path tool failure metadata survived: ' + JSON.stringify(call2))
    expectEqual(ext.permissions[0].resources, [ 'alpha.go', 'go test ./...' ],
      'sanitized permission resources')
    expectEqual(ext.permissions[0].save, [ 'always' ], 'sanitized permission save')
    expectEqual(ext.permissions[0].metadata, { callID: 'call1' },
      'sanitized permission metadata')
    const st = await svc.request('state')
    const payload = JSON.stringify(view) + st.state + st.frame + svc.s.stderr

    assertNoSecrets(payload, secrets, 'live metadata view/state/frame')
    const saved = await svc.request('restore-save')

    check(saved.ok === true, 'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    const savedText = Fs.readFileSync(restoreFile, 'utf8')
    const savedJson = JSON.parse(savedText)
    const savedExt = savedJson.views.find(v => v.external && v.external.session_id === 'ses_meta').external

    assertNoSecrets(savedText, secrets, 'restore after metadata ingest')
    expectEqual(savedExt.permissions[0].resources, [ 'alpha.go', 'go test ./...' ],
      'restore saved permission resources')
    expectEqual(savedExt.permissions[0].save, [ 'always' ], 'restore saved permission save')
    await closeService(svc, 'metadata')
    svc = null

    // Malicious restore load: resources/save/metadata sanitized on load too.
    const badFile = Path.join(root, 'meta-restore-bad.json')
    const bad = JSON.parse(savedText)

    bad.views.find(v => v.external && v.external.session_id === 'ses_meta')
      .external.permissions[0].resources = [
        'alpha.go', 'https://user:LOAD_SECRET_URL@example.invalid/x', '/tmp/LOAD_SECRET_PATH',
      ]
    bad.views.find(v => v.external && v.external.session_id === 'ses_meta')
      .external.permissions[0].save = [ 'always', 'token=LOAD_SECRET_TOKEN' ]
    Fs.writeFileSync(badFile, JSON.stringify(bad), 'utf8')
    const loadSecrets = [ 'LOAD_SECRET_URL', 'LOAD_SECRET_PATH', 'LOAD_SECRET_TOKEN' ]

    svc = await openService(work, [ '--opencode-fixture', fixture ], {
      contextId: 'ctx-meta', restoreFile: badFile,
      reattachDelayMs: 20, reattachTimeoutMs: 500,
    })
    const rv = await svc.request('view')
    const rext = findExternalView(rv.view, 'ses_meta').external
    const loadPayload = JSON.stringify(rv.view) + svc.s.stderr

    assertNoSecrets(loadPayload, loadSecrets, 'restored malicious resources/save')
    expectEqual(rext.permissions[0].resources, [ 'alpha.go' ], 'restored resources sanitized')
    expectEqual(rext.permissions[0].save, [ 'always' ], 'restored save sanitized')
    await closeService(svc, 'metadata-load')
    svc = null
    console.log('audit-fixes-check: PASS live/restore tool metadata + permission resources/save sanitized')
  }
  finally {
    if (svc) {
      svc.kill()
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function testRestoreAliasCollisions(root) {
  const work = makeWork(root, 'alias-work')
  const fixtureA = Path.join(root, 'alias-a.jsonl')
  const fixtureB = Path.join(root, 'alias-b.jsonl')
  const manifest = Path.join(root, 'alias-manifest.json')
  const restoreTemplate = Path.join(root, 'alias-template.json')

  writeFixture(fixtureA, [
    { type: 'session.created', data: { sessionID: 'ses_dup', title: 'Dup Alpha', agent: 'build' } },
  ])
  writeFixture(fixtureB, [
    { type: 'session.created', data: { sessionID: 'ses_other', title: 'Other Beta', agent: 'plan' } },
  ])
  Fs.writeFileSync(manifest, JSON.stringify({ adapters: [
    { id: 'alpha', name: 'Adapter Alpha', fixture: fixtureA },
    { id: 'beta', name: 'Adapter Beta', fixture: fixtureB },
  ] }), 'utf8')
  let svc

  try {
    svc = await openService(work, [ '--opencode-adapters', manifest ], {
      contextId: 'ctx-alias', restoreFile: restoreTemplate,
    })
    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreTemplate),
      'alias template restore-save failed')
    await closeService(svc, 'alias-template')
    svc = null
    const template = JSON.parse(Fs.readFileSync(restoreTemplate, 'utf8'))
    const alphaView = template.views.find(v => v.external &&
      v.external.session_id === 'ses_dup')

    check(alphaView && alphaView.external.adapter_id === 'alpha',
      'alias template missing alpha view')
    // Same session expressed once by explicit ID and once by display name.
    const dup = JSON.parse(JSON.stringify(template))
    const clone = JSON.parse(JSON.stringify(alphaView))

    clone.id = 'view-9'
    clone.title = 'Code: Dup Alpha duplicate'
    clone.external.adapter_id = ''
    clone.external.adapter = 'Adapter Alpha'
    dup.views.push(clone)
    const rootNode = dup.layout.root

    if (Array.isArray(dup.layout.tabs)) {
      dup.layout.tabs.push({
        id: 'tab-9', view: 'view-9', title: clone.title, kind: clone.kind,
        active_pane: 'pane-9', focus: 'view-9',
        root: { kind: 'pane', id: 'pane-9', view: 'view-9' },
      })
    } else {
      check(rootNode && rootNode.kind === 'pane' && Array.isArray(rootNode.tabs),
        'alias template layout root not pane')
      rootNode.tabs.push({ view: 'view-9', title: clone.title, kind: clone.kind })
    }
    const dupPath = Path.join(root, 'alias-dup.json')

    Fs.writeFileSync(dupPath, JSON.stringify(dup), 'utf8')
    const dupRun = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--context-id', 'ctx-alias', '--role', 'command',
      '--opencode-adapters', manifest, '--restore-file', dupPath,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(dupRun.status === 2 &&
      (dupRun.stderr || '').toLowerCase().includes('duplicate restore session id'),
      'ID/display-name duplicate restore not rejected: status=' + dupRun.status +
      ' stderr=' + (dupRun.stderr || '').trim())

    // Display-name-only refs resolve deterministically for non-colliding names.
    const display = JSON.parse(JSON.stringify(template))

    for (const v of display.views) {
      if (!v.external)
        continue
      v.external.adapter = v.external.adapter_id === 'alpha' ? 'Adapter Alpha'
        : v.external.adapter_id === 'beta' ? 'Adapter Beta' : v.external.adapter
      v.external.adapter_id = ''
    }
    const displayPath = Path.join(root, 'alias-display.json')

    Fs.writeFileSync(displayPath, JSON.stringify(display), 'utf8')
    svc = await openService(work, [ '--opencode-adapters', manifest ], {
      contextId: 'ctx-alias', restoreFile: displayPath,
      reattachDelayMs: 10, reattachTimeoutMs: 500,
    })
    const dv = await svc.request('view')
    const dvA = findExternalView(dv.view, 'ses_dup')
    const dvB = findExternalView(dv.view, 'ses_other')

    check(dvA && dvA.external.adapter_id === 'alpha' &&
      dvB && dvB.external.adapter_id === 'beta',
      'display-name restore refs did not resolve to adapter IDs')
    await closeService(svc, 'alias-display')
    svc = null

    // ID/display-name alias collision is rejected, never routed to either.
    const manifestAmb = Path.join(root, 'alias-ambiguous.json')

    Fs.writeFileSync(manifestAmb, JSON.stringify({ adapters: [
      { id: 'alpha', name: 'beta', fixture: fixtureA },
      { id: 'beta', name: 'Beta Other', fixture: fixtureB },
    ] }), 'utf8')
    const amb = JSON.parse(JSON.stringify(template))
    const ambView = amb.views.find(v => v.external && v.external.session_id === 'ses_dup')

    ambView.external.adapter_id = ''
    ambView.external.adapter = 'beta'
    const ambPath = Path.join(root, 'alias-ambiguous-restore.json')

    Fs.writeFileSync(ambPath, JSON.stringify(amb), 'utf8')
    const ambRun = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--context-id', 'ctx-alias', '--role', 'command',
      '--opencode-adapters', manifestAmb, '--restore-file', ambPath,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(ambRun.status === 2 &&
      (ambRun.stderr || '').toLowerCase().includes('ambiguous restore adapter reference'),
      'ambiguous adapter ref not rejected: status=' + ambRun.status +
      ' stderr=' + (ambRun.stderr || '').trim())
    console.log('audit-fixes-check: PASS restore duplicate/alias collision rejection + display-name resolution')
  }
  finally {
    if (svc) {
      svc.kill()
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function testAttentionCollision(root) {
  const work = makeWork(root, 'attention-work')
  const fixtureA = Path.join(root, 'att-a.jsonl')
  const fixtureB = Path.join(root, 'att-b.jsonl')
  const manifest = Path.join(root, 'att-manifest.json')

  writeFixture(fixtureA, [
    { type: 'session.created', data: { sessionID: 'ses_att_a', title: 'Att A', agent: 'build' } },
    { type: 'permission.asked', data: {
      id: 'perm_dup', sessionID: 'ses_att_a', action: 'edit', resources: [ 'a.txt' ],
    } },
    { type: 'form.created', data: {
      sessionID: 'ses_att_a', form: { id: 'form_dup', title: 'A form', fields: [] },
    } },
  ])
  writeFixture(fixtureB, [
    { type: 'session.created', data: { sessionID: 'ses_att_b', title: 'Att B', agent: 'plan' } },
    { type: 'permission.asked', data: {
      id: 'perm_dup', sessionID: 'ses_att_b', action: 'bash', resources: [ 'b.txt' ],
    } },
    { type: 'form.created', data: {
      sessionID: 'ses_att_b', form: { id: 'form_dup', title: 'B form', fields: [] },
    } },
  ])
  Fs.writeFileSync(manifest, JSON.stringify({ adapters: [
    { id: 'alpha', name: 'Att Alpha', fixture: fixtureA },
    { id: 'beta', name: 'Att Beta', fixture: fixtureB },
  ] }), 'utf8')
  let svc

  try {
    svc = await openService(work, [ '--opencode-adapters', manifest ], {
      contextId: 'ctx-attention',
    })
    let cur = await svc.request('view')

    check(cur.view.domain.attention.length === 4,
      'attention collision fixture total mismatch: ' +
      JSON.stringify(cur.view.domain.attention))
    const seq0 = cur.seq
    const focusBefore = cur.view.layout.focus
    let r = await svc.request('attention', {
      action: 'focus', attention_id: 'perm_dup', base_seq: seq0,
    })

    check(r.ok === false && r.code === 'attention_ambiguous' && r.seq === seq0 &&
      r.matches === 2,
      'raw colliding attention id not refused: ' + JSON.stringify(r).slice(0, 400))
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'form_dup', base_seq: seq0,
    })
    check(r.ok === false && r.code === 'attention_ambiguous' && r.seq === seq0,
      'raw colliding form id not refused: ' + JSON.stringify(r).slice(0, 400))
    const unchanged = await svc.request('view')

    check(unchanged.view.layout.focus === focusBefore && unchanged.seq === seq0,
      'ambiguous attention focus moved focus/seq')
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'alpha|perm_dup', base_seq: seq0,
    })
    check(r.ok === true && r.attention.id === 'perm_dup' &&
      r.attention.adapter_id === 'alpha' && r.view_id === findExternalView(cur.view, 'ses_att_a').id,
      'adapter-qualified attention focus mismatch: ' + JSON.stringify(r).slice(0, 400))
    cur = await svc.request('view')
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'perm_dup', adapter_id: 'beta', base_seq: cur.seq,
    })
    check(r.ok === true && r.attention.id === 'perm_dup' &&
      r.attention.adapter_id === 'beta' && r.view_id === findExternalView(cur.view, 'ses_att_b').id,
      'adapter selector attention focus mismatch: ' + JSON.stringify(r).slice(0, 400))
    cur = await svc.request('view')
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'beta|permission:perm_dup', base_seq: cur.seq,
    })
    check(r.ok === true && r.attention.adapter_id === 'beta' &&
      r.attention.id === 'perm_dup',
      'adapter|row_id attention focus mismatch: ' + JSON.stringify(r).slice(0, 400))
    cur = await svc.request('view')
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'perm_dup', adapter: 'alpha', adapter_id: 'beta',
      base_seq: cur.seq,
    })
    check(r.ok === false && r.code === 'invalid_request',
      'disagreeing attention adapter selectors not refused: ' + JSON.stringify(r).slice(0, 300))
    await closeService(svc, 'attention')
    svc = null
    console.log('audit-fixes-check: PASS attention focus collision structured error + qualified resolution')
  }
  finally {
    if (svc) {
      svc.kill()
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const root = tempRoot('main')

  try {
    testDirectAndManifestURLs(root)
    await testDiscoveryLocationScope(root)
    await testLiveMetadataSanitization(root)
    await testRestoreAliasCollisions(root)
    await testAttentionCollision(root)
    console.log('audit-fixes-check: PASS all M8-T14 audit fix checks')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('audit-fixes-check: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
