#!/usr/bin/env node

// M8-T6 multi-adapter opencode service checks.
// Covers manifest validation, per-adapter fixture + mock HTTP routing for
// prompts/steer/interrupt/permission/question/create, subagent adapter
// inheritance, same session ids on different adapters, action/attention
// routing, failed/missing adapter isolation, restore/reattach per adapter,
// editor availability while one adapter is unreachable, legacy refs, and
// token/secret non-leak.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')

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
  constructor(args, env) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.raw = []
    this.fatal = null
    this.exited = null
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
        this.raw.push(raw)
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
          ' buffered=' + this.lines.slice(0, 4).map(l => JSON.stringify(l).slice(0, 160)).join(' | ') +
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
    check(this.stderr.trim() === '', 'unexpected stdio stderr: ' + this.stderr.trim())
    return r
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
    '--context-id', opts.contextId || 'ctx-multi-adapter',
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

async function closeService(svc) {
  if (svc.s.exited == null) {
    svc.s.child.stdin.end()
    const timer = setTimeout(() => {
      if (svc.s.exited == null)
        svc.s.child.kill('SIGKILL')
    }, 3000)
    const r = await svc.s.exitPromise

    clearTimeout(timer)
    check(r.code === 0, 'service exit code=' + r.code + ' stderr=' + svc.s.stderr.trim())
    check(svc.s.stderr.trim() === '', 'service stderr: ' + svc.s.stderr.trim())
  }
}

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

function findView(view, sessionId, adapterId) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId &&
    (adapterId === undefined || v.external.adapter_id === adapterId)) || null
}

function findViews(view, sessionId) {
  return view.views.filter(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId)
}

function adapterStatus(status, id) {
  return (status.adapters || []).find(a => a.id === id) || null
}

function assertNoSecrets(text, secrets, label) {
  for (const secret of secrets) {
    if (!secret)
      continue
    check(text.includes(secret) == false, label + ' leaked secret ' + JSON.stringify(secret))
  }
}

function checkContract(dir, state, frame, label) {
  const sp = Path.join(dir, label + '.state')
  const fp = Path.join(dir, label + '.frame')

  Fs.writeFileSync(sp, state, 'utf8')
  Fs.writeFileSync(fp, frame, 'utf8')
  const r = spawnSync(Process.execPath, [ contractScript, 'check', sp, fp ],
    { encoding: 'utf8' })

  check(r.status === 0, 'contract check failed ' + label + ': ' +
    (r.stderr || r.stdout || '').trim())
}

function fixtureEventsA() {
  return [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: { sessionID: 'ses_a', title: 'Alpha Main', agent: 'build' } },
    { type: 'session.execution.started', data: { sessionID: 'ses_a' } },
    { type: 'session.text.ended', data: { sessionID: 'ses_a', assistantMessageID: 'msg_a', ordinal: 0, text: 'alpha main text' } },
    { type: 'permission.asked', data: { id: 'perm_a', sessionID: 'ses_a', action: 'edit', resources: [ 'a.txt' ] } },
    { type: 'form.created', data: { sessionID: 'ses_a', form: { id: 'form_a', title: 'Alpha form', fields: [] } } },
    { type: 'session.tool.called', data: { sessionID: 'ses_a', assistantMessageID: 'msg_a', id: 'call_a', name: 'subagent', input: { description: 'alpha child', agent: 'general', prompt: 'do alpha' }, metadata: { sessionID: 'ses_a_sub' } } },
    { type: 'session.text.ended', data: { sessionID: 'ses_a_sub', assistantMessageID: 'msg_as', ordinal: 0, text: 'alpha child text' } },
    { type: 'session.created', data: { sessionID: 'ses_shared', title: 'Alpha Shared', agent: 'build' } },
    { type: 'session.text.ended', data: { sessionID: 'ses_shared', assistantMessageID: 'msg_shared_a', ordinal: 0, text: 'shared from alpha' } },
  ]
}

function fixtureEventsB() {
  return [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: { sessionID: 'ses_b', title: 'Beta Main', agent: 'plan' } },
    { type: 'session.execution.started', data: { sessionID: 'ses_b' } },
    { type: 'session.text.ended', data: { sessionID: 'ses_b', assistantMessageID: 'msg_b', ordinal: 0, text: 'beta main text' } },
    { type: 'permission.asked', data: { id: 'perm_b', sessionID: 'ses_b', action: 'bash', resources: [ 'echo hi' ] } },
    { type: 'question.v2.asked', data: { id: 'q_b', sessionID: 'ses_b', questions: [ { header: 'Scope', question: 'Which?', options: [ { label: 'All', value: 'all' } ] } ] } },
    { type: 'session.tool.called', data: { sessionID: 'ses_b', assistantMessageID: 'msg_b', id: 'call_b', name: 'task', input: { description: 'beta child', agent: 'explore', prompt: 'do beta' }, metadata: { sessionID: 'ses_b_sub' } } },
    { type: 'session.text.ended', data: { sessionID: 'ses_b_sub', assistantMessageID: 'msg_bs', ordinal: 0, text: 'beta child text' } },
    { type: 'session.created', data: { sessionID: 'ses_shared', title: 'Beta Shared', agent: 'plan' } },
    { type: 'session.text.ended', data: { sessionID: 'ses_shared', assistantMessageID: 'msg_shared_b', ordinal: 0, text: 'shared from beta' } },
  ]
}

async function testManifestValidation(tempRoot) {
  const work = Path.join(tempRoot, 'validate-work')
  const dir = Path.join(tempRoot, 'validate')

  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(dir, { recursive: true })
  const goodFixture = Path.join(dir, 'empty.events.jsonl')
  const sentinel = 'MANIFEST_SECRET_SENTINEL'

  writeFixture(goodFixture, [ { type: 'server.connected', data: {} } ])
  const cases = [
    [ 'duplicate', { adapters: [ { id: 'a', fixture: goodFixture }, { id: 'a', fixture: goodFixture } ] }, 'duplicate adapter id' ],
    [ 'bad-id', { adapters: [ { id: 'bad:id', fixture: goodFixture } ] }, 'invalid id' ],
    [ 'empty', { adapters: [] }, 'at least one adapter' ],
    [ 'both', { adapters: [ { id: 'a', fixture: goodFixture, url: 'http://127.0.0.1:1' } ] }, 'choose one' ],
    [ 'token-no-url', { adapters: [ { id: 'a', fixture: goodFixture, token_env: 'X' } ] }, 'token_env needs url' ],
    [ 'secret-field', { adapters: [ { id: 'a', fixture: goodFixture, token: sentinel } ] }, 'invalid adapters manifest' ],
    [ 'url-creds', { adapters: [ { id: 'a', url: 'http://user:' + sentinel + '@127.0.0.1:1' } ] }, 'must not include credentials' ],
    [ 'url-query', { adapters: [ { id: 'a', url: 'http://127.0.0.1:1/?token=' + sentinel } ] }, 'query string' ],
    [ 'url-fragment', { adapters: [ { id: 'a', url: 'http://127.0.0.1:1/#' + sentinel } ] }, 'fragment' ],
    [ 'bad-json', '{not json', 'invalid adapters manifest' ],
  ]
  for (const [ name, manifest, want ] of cases) {
    const p = Path.join(dir, name + '.json')

    Fs.writeFileSync(p, typeof manifest === 'string' ? manifest : JSON.stringify(manifest), 'utf8')
    const r = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--context-id', 'ctx-validate',
      '--opencode-adapters', p,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(r.status === 2, 'manifest ' + name + ' exit want 2 got ' + r.status +
      ' stderr=' + (r.stderr || '').trim())
    check((r.stderr || '').toLowerCase().includes(want.toLowerCase()),
      'manifest ' + name + ' missing error ' + want + ': ' + (r.stderr || '').trim())
    assertNoSecrets((r.stdout || '') + (r.stderr || ''), [ sentinel ], 'manifest ' + name)
  }
  const combine = spawnSync(binary, [
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--opencode-adapters', Path.join(dir, 'duplicate.json'),
    '--opencode-fixture', goodFixture,
  ], { input: '', encoding: 'utf8', timeout: 5000 })

  check(combine.status === 2 &&
    (combine.stderr || '').toLowerCase().includes('cannot combine --opencode-adapters'),
    'manifest combine flag error mismatch: status=' + combine.status +
    ' stderr=' + (combine.stderr || '').trim())
  console.log('multi-adapter-check: PASS manifest validation/combination errors clean')
}

async function testFixtureMultiAdapter(tempRoot) {
  const root = Path.join(tempRoot, 'fixture-multi')
  const work = Path.join(root, 'work')
  const manifest = Path.join(root, 'adapters.json')
  const manifestMissing = Path.join(root, 'adapters-missing-beta.json')
  const manifestReload = Path.join(root, 'adapters-reload.json')
  const restoreFile = Path.join(root, 'restore.json')
  const fixtureA = Path.join(root, 'a.events.jsonl')
  const fixtureB = Path.join(root, 'b.events.jsonl')
  const brokenFixture = Path.join(root, 'does-not-exist.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'one\ntwo\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
  writeFixture(fixtureA, fixtureEventsA())
  writeFixture(fixtureB, fixtureEventsB())
  const manifestObj = { adapters: [
    { id: 'alpha', name: 'Adapter Alpha', fixture: fixtureA },
    { id: 'beta', name: 'Adapter Beta', fixture: fixtureB },
    { id: 'broken', name: 'Broken Fixture', fixture: brokenFixture },
    { id: 'badhttp', name: 'Bad HTTP', url: 'http://127.0.0.1:1', token_env: 'ADA_MISSING_TOKEN_ENV_X' },
  ] }

  Fs.writeFileSync(manifest, JSON.stringify(manifestObj), 'utf8')
  Fs.writeFileSync(manifestMissing, JSON.stringify({ adapters: [
    { id: 'alpha', name: 'Adapter Alpha', fixture: fixtureA },
    { id: 'broken', name: 'Broken Fixture', fixture: brokenFixture },
  ] }), 'utf8')
  const ctx = {
    role: 'command', contextId: 'ctx-multi-fixture', restoreFile,
  }
  let svc = await openService(work, [ '--opencode-adapters', manifest ], {
    ...ctx, reattachDelayMs: 20, reattachTimeoutMs: 1500,
  })

  try {
    const initial = await svc.request('view')

    check(initial.ok === true, 'initial view failed: ' + JSON.stringify(initial).slice(0, 300))
    const view = initial.view
    const extViews = view.views.filter(v => v.kind === 'external-stream')

    check(extViews.length === 6, 'expected 6 external views got ' + extViews.length +
      ': ' + JSON.stringify(extViews.map(v => [ v.external.session_id, v.external.adapter_id ])))
    const alphaMain = findView(view, 'ses_a', 'alpha')
    const alphaChild = findView(view, 'ses_a_sub', 'alpha')
    const betaMain = findView(view, 'ses_b', 'beta')
    const betaChild = findView(view, 'ses_b_sub', 'beta')
    const sharedAlpha = findView(view, 'ses_shared', 'alpha')
    const sharedBeta = findView(view, 'ses_shared', 'beta')

    check(alphaMain && alphaChild && betaMain && betaChild && sharedAlpha && sharedBeta,
      'multi-adapter views missing')
    check(alphaMain.external.adapter === 'Adapter Alpha' &&
      alphaMain.external.adapter_id === 'alpha' &&
      betaMain.external.adapter === 'Adapter Beta' &&
      betaMain.external.adapter_id === 'beta',
      'view adapter identity mismatch')
    check(alphaChild.surface === 'code-subagent' &&
      alphaChild.external.parent_session_id === 'ses_a' &&
      alphaChild.external.adapter_id === 'alpha' &&
      betaChild.surface === 'code-subagent' &&
      betaChild.external.parent_session_id === 'ses_b' &&
      betaChild.external.adapter_id === 'beta',
      'subagent adapter inheritance mismatch')
    check(sharedAlpha.external.title === 'Alpha Shared' &&
      sharedBeta.external.title === 'Beta Shared' &&
      sharedAlpha.external.parts.some(p => p.text === 'shared from alpha') &&
      sharedAlpha.external.parts.some(p => p.text === 'shared from beta') == false &&
      sharedBeta.external.parts.some(p => p.text === 'shared from beta') &&
      sharedBeta.external.parts.some(p => p.text === 'shared from alpha') == false,
      'same session id across adapters leaked events')
    check(view.domain.sessions.length === 6 &&
      view.domain.sessions.every(s => s.adapter_id === 'alpha' || s.adapter_id === 'beta') &&
      view.domain.sessions.filter(s => s.id === 'ses_shared').length === 2,
      'domain sessions adapter_id mismatch: ' + JSON.stringify(view.domain.sessions))
    check(view.domain.attention.some(a => a.id === 'perm_a' && a.adapter_id === 'alpha' &&
      a.view === alphaMain.id) &&
      view.domain.attention.some(a => a.id === 'perm_b' && a.adapter_id === 'beta' &&
        a.view === betaMain.id) &&
      view.domain.attention.some(a => a.id === 'q_b' && a.adapter_id === 'beta') &&
      new Set(view.domain.attention.map(a => a.view + '|' + a.row_id)).size ===
        view.domain.attention.length,
      'attention per-view/adapter keys mismatch')

    let seq = initial.seq
    let status = await svc.request('lifecycle', { action: 'status' })

    check(status.ok === true && Array.isArray(status.adapters) &&
      status.adapters.length === 4 &&
      adapterStatus(status, 'alpha').status === 'ok' &&
      adapterStatus(status, 'beta').status === 'ok' &&
      adapterStatus(status, 'broken').status === 'error' &&
      adapterStatus(status, 'broken').error.includes('fixture') &&
      adapterStatus(status, 'badhttp').status === 'error' &&
      adapterStatus(status, 'badhttp').error.includes('token env'),
      'lifecycle adapter status mismatch: ' + JSON.stringify(status.adapters))
    check(alphaMain.actions.some(a => a.op === 'code-prompt' && a.adapter_id === 'alpha') &&
      betaMain.actions.some(a => a.op === 'code-prompt' && a.adapter_id === 'beta') &&
      alphaMain.rows.find(r => r.id === 'permission:perm_a').actions
        .every(a => a.adapter_id === 'alpha') &&
      betaMain.rows.find(r => r.id === 'question:q_b').actions
        .every(a => a.adapter_id === 'beta'),
      'action adapter_id metadata missing')
    const stateBefore = await svc.request('state')
    const viewKeys = async () => {
      const st = await svc.request('lifecycle', { action: 'status' })

      return {
        alpha: adapterStatus(st, 'alpha').calls,
        beta: adapterStatus(st, 'beta').calls,
      }
    }
    let calls = await viewKeys()

    check(calls.alpha === 0 && calls.beta === 0, 'initial fixture adapter calls non-zero')
    let r = await svc.request('code-prompt', {
      session: 'ses_shared', text: 'ambiguous', base_seq: seq,
    })

    check(r.ok === false && r.code === 'session_ambiguous' && r.seq === seq,
      'ambiguous session not refused: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('code-prompt', {
      session: 'ses_a', adapter_id: 'beta', text: 'wrong', base_seq: seq,
    })

    check(r.ok === false && r.code === 'session_not_found' && r.seq === seq,
      'wrong adapter session lookup fallback: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('code-prompt', {
      session: 'ses_a', adapter_id: 'nope', text: 'wrong', base_seq: seq,
    })

    check(r.ok === false && r.code === 'adapter_not_found' && r.seq === seq,
      'unknown adapter refusal mismatch: ' + JSON.stringify(r).slice(0, 300))
    calls = await viewKeys()
    check(calls.alpha === 0 && calls.beta === 0, 'refused ops consumed adapter calls')

    r = await svc.request('code-prompt', {
      session: 'ses_shared', adapter_id: 'alpha', text: 'to alpha', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'Adapter Alpha' && r.adapter_id === 'alpha' &&
      r.action === 'session.prompt' && r.delivery === 'queue' &&
      r.view.views.find(v => v.id === sharedAlpha.id).external.prompt.last === 'to alpha' &&
      r.view.views.find(v => v.id === sharedBeta.id).external.prompt.last === '',
      'alpha shared prompt routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await svc.request('code-steer', {
      session: 'ses_shared', adapter_id: 'beta', text: 'to beta', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'Adapter Beta' && r.adapter_id === 'beta' &&
      r.delivery === 'steer' &&
      r.view.views.find(v => v.id === sharedBeta.id).external.prompt.queued
        .some(q => q.text === 'to beta') &&
      r.view.views.find(v => v.id === sharedAlpha.id).external.prompt.queued.length === 0,
      'beta shared steer routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await svc.request('code-prompt', {
      session: 'ses_a_sub', text: 'child alpha', base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'alpha' && r.action === 'session.prompt',
      'alpha subagent prompt inheritance failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request('code-prompt', {
      session: 'ses_b_sub', text: 'child beta', base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'beta' && r.action === 'session.prompt',
      'beta subagent prompt inheritance failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request('code-interrupt', { session: 'ses_a', base_seq: seq })

    check(r.ok === true && r.adapter_id === 'alpha' && r.action === 'session.interrupt',
      'interrupt alpha routing failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request('code-permission', {
      session: 'ses_a', adapter_id: 'beta', request_id: 'perm_a', decision: 'once',
      base_seq: seq,
    })

    check(r.ok === false && r.code === 'session_not_found' && r.seq === seq,
      'cross-adapter permission not refused: ' + JSON.stringify(r).slice(0, 300))

    // Row activation focuses the owning view; its action metadata routes replies.
    const betaNow = (await svc.request('view')).view
    const betaPermRow = findView(betaNow, 'ses_b', 'beta').rows
      .find(row => row.id === 'permission:perm_b')
    const betaPermAction = betaPermRow.actions.find(a => a.decision === 'once')

    check(betaPermAction && betaPermAction.adapter_id === 'beta',
      'permission row action adapter_id missing')
    r = await svc.request('code-row', {
      action: 'activate', session: 'ses_b', adapter_id: 'beta',
      row_id: 'permission:perm_b', base_seq: seq,
    })

    check(r.ok === true && r.row_action === 'focus' && r.view_id === betaMain.id &&
      r.adapter_id === 'beta' && r.view.layout.focus === betaMain.id &&
      r.view.views.find(v => v.id === betaMain.id).external.permissions
        .some(p => p.id === 'perm_b'),
      'code-row focus permission routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await svc.request('code-permission', {
      session: betaPermAction.session, adapter_id: betaPermAction.adapter_id,
      request_id: betaPermAction.request_id, decision: betaPermAction.decision,
      base_seq: seq,
    })

    check(r.ok === true && r.action === 'permission.reply' && r.adapter_id === 'beta' &&
      r.request_id === 'perm_b' &&
      r.view.views.find(v => v.id === betaMain.id).external.permissions.length === 0 &&
      r.view.views.find(v => v.id === alphaMain.id).external.permissions
        .some(p => p.id === 'perm_a'),
      'permission reply routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    const betaQRow = r.view.views.find(v => v.id === betaMain.id).rows
      .find(row => row.id === 'question:q_b')
    const betaQAction = betaQRow.actions.find(a => a.op === 'code-question')

    check(betaQAction && betaQAction.adapter_id === 'beta',
      'question action adapter_id missing')
    r = await svc.request('code-question', {
      session: betaQAction.session, adapter_id: betaQAction.adapter_id,
      form_id: betaQAction.form_id, cancel: true, base_seq: seq,
    })

    check(r.ok === true && r.action === 'session.form.cancel' && r.adapter_id === 'beta' &&
      r.view.views.find(v => v.id === betaMain.id).external.questions.length === 0 &&
      r.view.views.find(v => v.id === alphaMain.id).external.questions
        .some(q => q.id === 'form_a'),
      'question cancel routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq

    calls = await viewKeys()
    // alpha: shared prompt, child prompt, interrupt = 3;
    // beta: shared steer, child prompt, permission, question = 4
    check(calls.alpha === 3 && calls.beta === 4,
      'adapter call distribution mismatch: ' + JSON.stringify(calls))

    // Attention focus routes the next focused op to that view's adapter.
    r = await svc.request('attention', {
      action: 'focus', attention_id: 'form_a', base_seq: seq,
    })

    check(r.ok === true && r.attention.adapter_id === 'alpha' &&
      r.view.layout.focus === alphaMain.id,
      'attention focus adapter metadata mismatch: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await svc.request('code-question', {
      form_id: 'form_a', cancel: true, base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'alpha' && r.action === 'session.form.cancel',
      'focused attention op routed to wrong adapter: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq

    // code-session create selection, default primary, failed/unknown refusal.
    calls = await viewKeys()
    r = await svc.request('code-session', {
      title: 'Primary Created', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'Adapter Alpha' && r.adapter_id === 'alpha' &&
      r.view.views.find(v => v.id === r.view_id).external.adapter_id === 'alpha' &&
      r.view.views.find(v => v.id === r.view_id).external.adapter === 'Adapter Alpha',
      'default primary code-session mismatch: ' + JSON.stringify(r).slice(0, 350))
    const createdAlphaSid = r.session_id

    seq = r.seq
    r = await svc.request('code-session', {
      adapter_id: 'beta', title: 'Beta Created', agent: 'plan', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'Adapter Beta' && r.adapter_id === 'beta' &&
      r.view.views.find(v => v.id === r.view_id).external.adapter_id === 'beta',
      'explicit adapter code-session mismatch: ' + JSON.stringify(r).slice(0, 350))
    const createdBetaSid = r.session_id

    seq = r.seq
    for (const [ id, code ] of [
      [ 'broken', 'adapter_unavailable' ],
      [ 'badhttp', 'adapter_unavailable' ],
      [ 'nope', 'adapter_not_found' ],
    ]) {
      const res = await svc.request('code-session', {
        adapter_id: id, title: 'Nope', base_seq: seq,
      })

      check(res.ok === false && res.code === code && res.seq === seq,
        'code-session ' + id + ' refusal mismatch: ' + JSON.stringify(res).slice(0, 300))
    }
    const callsAfterCreate = await viewKeys()

    check(callsAfterCreate.alpha === calls.alpha + 1 &&
      callsAfterCreate.beta === calls.beta + 1,
      'created session call distribution mismatch: ' +
      JSON.stringify({ before: calls, after: callsAfterCreate }))

    // Canonical contract still holds and canonical state ignores adapter metadata.
    const st = await svc.request('state')

    check(st.ok === true, 'state failed after multi-adapter ops')
    checkContract(root, st.state, st.frame, 'multi-fixture')
    check((await svc.request('state')).state === st.state,
      'state not deterministic after multi-adapter ops')

    // Restore-save preserves per-adapter refs without secrets/parts.
    const saved = await svc.request('restore-save')

    check(saved.ok === true, 'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const restoreJson = JSON.parse(restoreText)

    check(restoreJson.refs.adapter === 'alpha' &&
      restoreJson.refs.adapters.includes('alpha') &&
      restoreJson.refs.adapters.includes('beta') &&
      restoreJson.refs.containers.some(c => c.adapter === 'alpha' &&
        c.id === 'alpha:ses_shared') &&
      restoreJson.refs.containers.some(c => c.adapter === 'beta' &&
        c.id === 'beta:ses_shared') &&
      restoreJson.refs.containers.some(c => c.adapter === 'beta' &&
        c.session === createdBetaSid),
      'restore refs multi-adapter mismatch: ' +
      JSON.stringify(restoreJson.refs).slice(0, 600))
    const savedSharedA = restoreJson.views.find(v => v.id === sharedAlpha.id)
    const savedSharedB = restoreJson.views.find(v => v.id === sharedBeta.id)

    check(savedSharedA.external.adapter === 'alpha' &&
      savedSharedA.external.adapter_id === 'alpha' &&
      savedSharedA.external.container_ref === 'alpha:ses_shared' &&
      savedSharedB.external.adapter === 'beta' &&
      savedSharedB.external.adapter_id === 'beta' &&
      savedSharedB.external.container_ref === 'beta:ses_shared' &&
      savedSharedA.external.parts === undefined &&
      savedSharedB.external.parts === undefined &&
      restoreJson.domain.sessions.some(s => s.id === 'ses_shared' &&
        s.adapter_id === 'alpha') &&
      restoreJson.domain.sessions.some(s => s.id === 'ses_shared' &&
        s.adapter_id === 'beta'),
      'restore view adapter refs mismatch: ' +
      JSON.stringify({ a: savedSharedA && savedSharedA.external, b: savedSharedB && savedSharedB.external }).slice(0, 500))
    check(!restoreText.includes('http://') && !restoreText.includes('token_env'),
      'restore leaked URL/token metadata')

    // Reload both adapters: each reattaches independently, shared ids stay distinct.
    const savedFile = Path.join(root, 'restore-both.json')

    Fs.copyFileSync(restoreFile, savedFile)
    Fs.writeFileSync(manifestReload, JSON.stringify({ adapters: [
      { id: 'alpha', name: 'Adapter Alpha', fixture: fixtureA, sessions: [ createdAlphaSid ] },
      { id: 'beta', name: 'Adapter Beta', fixture: fixtureB, sessions: [ createdBetaSid ] },
      { id: 'broken', name: 'Broken Fixture', fixture: brokenFixture },
      { id: 'badhttp', name: 'Bad HTTP', url: 'http://127.0.0.1:1', token_env: 'ADA_MISSING_TOKEN_ENV_X' },
    ] }), 'utf8')
    await closeService(svc)
    svc = null
    const reload = await openService(work, [ '--opencode-adapters', manifestReload ], {
      ...ctx, restoreFile: savedFile, reattachDelayMs: 30, reattachTimeoutMs: 1500,
    })

    try {
      const first = await reload.request('view')

      check(first.ok === true, 'reload first view failed')
      const firstSharedA = findView(first.view, 'ses_shared', 'alpha')
      const firstSharedB = findView(first.view, 'ses_shared', 'beta')

      check(firstSharedA && firstSharedA.external.reattach === 'pending' &&
        firstSharedB && firstSharedB.external.reattach === 'pending' &&
        firstSharedA.external.parts.length === 0 &&
        firstSharedB.external.parts.length === 0,
        'restore first frame not pending per adapter')
      const attached = await waitUntil(async () => {
        const rv = await reload.request('view')

        if (!rv.ok)
          return null
        const a = findView(rv.view, 'ses_shared', 'alpha')
        const b = findView(rv.view, 'ses_shared', 'beta')
        const ac = findView(rv.view, 'ses_a_sub', 'alpha')
        const bc = findView(rv.view, 'ses_b_sub', 'beta')

        if (a && b && ac && bc &&
          a.external.reattach === 'attached' && b.external.reattach === 'attached' &&
          ac.external.reattach === 'attached' && bc.external.reattach === 'attached' &&
          a.external.parts.some(p => p.text === 'shared from alpha') &&
          a.external.parts.some(p => p.text === 'shared from beta') == false &&
          b.external.parts.some(p => p.text === 'shared from beta') &&
          b.external.parts.some(p => p.text === 'shared from alpha') == false)
          return rv.view
        return null
      }, 'both fixture adapters reattached independently', 4000, 10)

      check(findView(attached, createdAlphaSid, 'alpha') &&
        findView(attached, createdAlphaSid, 'alpha').external.reattach === 'attached' &&
        findView(attached, createdBetaSid, 'beta') &&
        findView(attached, createdBetaSid, 'beta').external.reattach === 'attached',
        'created views adapter binding lost across restore: ' +
        JSON.stringify({ createdAlphaSid, createdBetaSid,
          views: attached.views.filter(v => v.kind === 'external-stream')
            .map(v => [ v.external.session_id, v.external.adapter_id,
              v.external.reattach, v.external.error ]) }).slice(0, 900))
      const promptA = await reload.request('code-prompt', {
        session: 'ses_shared', adapter_id: 'alpha', text: 'after reload alpha',
      })
      const promptB = await reload.request('code-prompt', {
        session: 'ses_shared', adapter_id: 'beta', text: 'after reload beta',
      })

      check(promptA.ok === true && promptA.adapter_id === 'alpha' &&
        promptB.ok === true && promptB.adapter_id === 'beta',
        'post-restore prompt routing mismatch')
    }
    finally {
      await closeService(reload)
    }

    // Reload with beta missing: alpha attaches, beta views error without blocking editor.
    Fs.writeFileSync(manifestMissing, JSON.stringify({ adapters: [
      { id: 'alpha', name: 'Adapter Alpha', fixture: fixtureA, sessions: [ createdAlphaSid ] },
      { id: 'broken', name: 'Broken Fixture', fixture: brokenFixture },
    ] }), 'utf8')
    const missingReload = await openService(work, [
      '--opencode-adapters', manifestMissing,
    ], {
      ...ctx, restoreFile: savedFile, reattachDelayMs: 30, reattachTimeoutMs: 1000,
    })

    try {
      const first = await missingReload.request('view')
      const open = await missingReload.request('open-file', {
        path: 'notes.txt', line: 1, col: 1,
      })

      check(open.ok === true, 'editor blocked by missing adapter on restore')
      const settled = await waitUntil(async () => {
        const rv = await missingReload.request('view')

        if (!rv.ok)
          return null
        const a = findView(rv.view, 'ses_shared', 'alpha')
        const b = findView(rv.view, 'ses_shared', 'beta')
        const alphaAll = rv.view.views.filter(v => v.kind === 'external-stream' &&
          v.external.adapter_id === 'alpha')
        const betaAll = rv.view.views.filter(v => v.kind === 'external-stream' &&
          v.external.adapter_id === 'beta')

        if (a && b && a.external.reattach === 'attached' &&
          alphaAll.length === 4 && alphaAll.every(v => v.external.reattach === 'attached') &&
          betaAll.length === 4 && betaAll.every(v => v.external.reattach === 'error'))
          return rv.view
        return null
      }, 'alpha attached while missing beta errors', 4000, 10)
      const betaErr = findView(settled, 'ses_shared', 'beta')

      check(betaErr.external.error.includes('not configured to reattach') &&
        settled.domain.attention.some(a => a.kind === 'error' &&
          a.adapter_id === 'beta' && a.session === 'ses_shared') &&
        settled.domain.attention.filter(a => a.kind === 'error').length === 4,
        'missing adapter error attention mismatch: ' +
        JSON.stringify(settled.domain.attention).slice(0, 500))
      const promptA = await missingReload.request('code-prompt', {
        session: 'ses_shared', adapter_id: 'alpha', text: 'alpha still works',
      })

      check(promptA.ok === true && promptA.adapter_id === 'alpha',
        'alpha unusable while beta missing')
      const promptB = await missingReload.request('code-prompt', {
        session: 'ses_shared', adapter_id: 'beta', text: 'should fail',
      })

      check(promptB.ok === false && promptB.code === 'adapter_not_found',
        'missing beta op did not fail cleanly: ' + JSON.stringify(promptB).slice(0, 300))
      const savedMissing = await missingReload.request('restore-save')

      check(savedMissing.ok === true, 'restore-save with missing adapter failed')
      const missingJson = JSON.parse(Fs.readFileSync(savedFile, 'utf8'))

      check(missingJson.refs.containers.some(c => c.adapter === 'beta' &&
        c.id === 'beta:ses_shared') &&
        missingJson.views.some(v => v.id === sharedBeta.id &&
          v.external.adapter_id === 'beta' &&
          v.external.container_ref === 'beta:ses_shared') &&
        missingJson.domain.sessions.some(s => s.id === 'ses_shared' &&
          s.adapter_id === 'beta'),
        'restore-save lost missing adapter refs')
      assertNoSecrets(JSON.stringify(missingJson), [ 'http://', 'token_env' ], 'missing restore')
      console.log('multi-adapter-check: PASS two fixture adapters + failed/missing isolation + restore/reattach')
    }
    finally {
      await closeService(missingReload)
    }
  }
  finally {
    if (svc)
      await closeService(svc).catch(() => { if (svc) svc.kill() })
  }
}

/* ------------------------------------------------------------------------- */
/* Mock opencode v2 HTTP/SSE server per adapter                              */

function startMockHTTP(opts) {
  const expectedAuth = 'Basic ' + Buffer.from(opts.authRaw).toString('base64')
  const calls = []
  const streams = new Set()
  let seq = 0
  let createdAt = 0
  const server = Http.createServer((req, res) => {
    if ((req.headers.authorization || '') !== expectedAuth) {
      res.writeHead(401, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ message: 'unauthorized' }))
      return
    }
    const u = new URL(req.url, 'http://127.0.0.1')
    const p = u.pathname
    let body = ''

    req.on('data', d => { body += d })
    req.on('end', () => {
      const record = { method: req.method, path: p, body: body ? JSON.parse(body) : null }

      calls.push(record)
      const json = (obj, code = 200) => {
        res.writeHead(code, { 'content-type': 'application/json' })
        res.end(JSON.stringify(obj))
      }

      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        streams.add(res)
        res.on('close', () => streams.delete(res))
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        const session = { id: opts.sessionId, title: opts.title, agent: 'build' }

        if (opts.work)
          session.location = { directory: opts.work }
        json({ data: [ session ] })
        return
      }
      if (req.method === 'POST' && p === '/api/session') {
        createdAt++
        json({ data: { id: opts.id + '_created_' + createdAt, title: record.body.title } })
        return
      }
      const mMsg = p.match(/^\/api\/session\/([^/]+)\/message$/)
      if (req.method === 'GET' && mMsg) {
        json({ data: [] })
        return
      }
      const mPerm = p.match(/^\/api\/session\/([^/]+)\/permission$/)
      if (req.method === 'GET' && mPerm) {
        const perms = opts.sessionId === mPerm[1] ? opts.permissions || [] : []

        json({ data: perms })
        return
      }
      const mForm = p.match(/^\/api\/session\/([^/]+)\/form$/)
      if (req.method === 'GET' && mForm) {
        const forms = opts.sessionId === mForm[1] ? opts.forms || [] : []

        json({ data: forms })
        return
      }
      const mQ = p.match(/^\/api\/session\/([^/]+)\/question$/)
      if (req.method === 'GET' && mQ) {
        const qs = opts.sessionId === mQ[1] ? opts.questions || [] : []

        json({ data: qs })
        return
      }
      const mSession = p.match(/^\/api\/session\/([^/]+)$/)
      if (req.method === 'GET' && mSession) {
        const session = { id: mSession[1], title: opts.title, agent: 'build' }

        if (opts.work)
          session.location = { directory: opts.work }
        json({ data: session })
        return
      }
      const mPrompt = p.match(/^\/api\/session\/([^/]+)\/prompt$/)
      if (req.method === 'POST' && mPrompt) {
        seq++
        json({ data: { id: opts.id + '_msg_' + seq } })
        return
      }
      const mInt = p.match(/^\/api\/session\/([^/]+)\/interrupt$/)
      if (req.method === 'POST' && mInt) {
        json({ data: { interrupted: true } })
        return
      }
      if (req.method === 'POST' && /^\/api\/session\/[^/]+\/permission\/[^/]+\/reply$/.test(p)) {
        json({ data: {} })
        return
      }
      if (req.method === 'POST' && /^\/api\/session\/[^/]+\/question\/[^/]+\/(reply|reject)$/.test(p)) {
        json({ data: {} })
        return
      }
      if (req.method === 'POST' && /^\/api\/session\/[^/]+\/form\/[^/]+\/reply$/.test(p)) {
        json({ data: {} })
        return
      }
      if (req.method === 'DELETE' && /^\/api\/session\/[^/]+\/form\/[^/]+$/.test(p)) {
        json({ data: {} })
        return
      }
      json({ error: 'not found' }, 404)
    })
  })
  return new Promise(resolve => {
    server.listen(0, '127.0.0.1', () => {
      const port = server.address().port

      resolve({
        base: 'http://127.0.0.1:' + port,
        calls,
        close: () => new Promise(done => {
          for (const s of streams)
            s.end()
          server.close(() => done())
        }),
        resetCalls: () => { calls.length = 0 },
      })
    })
  })
}

function closedPortURL() {
  return new Promise(resolve => {
    const s = Http.createServer()

    s.listen(0, '127.0.0.1', () => {
      const port = s.address().port

      s.close(() => resolve('http://127.0.0.1:' + port))
    })
  })
}

async function testHTTPMultiAdapter(tempRoot) {
  const root = Path.join(tempRoot, 'http-multi')
  const work = Path.join(root, 'work')
  const manifest = Path.join(root, 'adapters.json')
  const manifestDown = Path.join(root, 'adapters-down.json')
  const restoreFile = Path.join(root, 'restore.json')
  const authA = 'alpha_user:HTTP_A_TOKEN_SENTINEL'
  const authB = 'beta_user:HTTP_B_TOKEN_SENTINEL'
  const secrets = [ 'HTTP_A_TOKEN_SENTINEL', 'HTTP_B_TOKEN_SENTINEL',
    'alpha_user', 'beta_user' ]

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'notes\n', 'utf8')
  const workReal = Fs.realpathSync(work)
  const serverA = await startMockHTTP({
    id: 'a', title: 'HTTP Alpha Session', sessionId: 'ses_http_shared',
    work: workReal, authRaw: authA,
    permissions: [ { id: 'perm_http_a', action: 'edit', resources: [ 'notes.txt' ] } ],
    forms: [ { id: 'form_http_a', title: 'HTTP A form', fields: [] } ],
  })
  const serverB = await startMockHTTP({
    id: 'b', title: 'HTTP Beta Session', sessionId: 'ses_http_shared',
    work: workReal, authRaw: authB,
    questions: [ { id: 'q_http_b', questions: [ { header: 'Scope', question: 'Which?', options: [ { label: 'All', value: 'all' } ] } ] } ],
  })
  Fs.writeFileSync(manifest, JSON.stringify({ adapters: [
    { id: 'http_a', name: 'HTTP Alpha', url: serverA.base, token_env: 'ADA_HTTP_A_AUTH' },
    { id: 'http_b', name: 'HTTP Beta', url: serverB.base, token_env: 'ADA_HTTP_B_AUTH' },
  ] }), 'utf8')
  const env = { ADA_HTTP_A_AUTH: authA, ADA_HTTP_B_AUTH: authB }
  let svc = await openService(work, [ '--opencode-adapters', manifest ], {
    role: 'command', contextId: 'ctx-multi-http', restoreFile, env,
    reattachTimeoutMs: 2000,
  })

  try {
    const beforeAttach = await svc.request('state')

    check(beforeAttach.ok === true, 'HTTP initial state failed')
    const attachA = await svc.request('code-session', {
      action: 'attach', session: 'ses_http_shared', adapter_id: 'http_a',
      base_seq: beforeAttach.seq,
    })

    check(attachA.ok === true && attachA.attached === true &&
      attachA.adapter_id === 'http_a',
      'HTTP A explicit attach failed: ' + JSON.stringify(attachA).slice(0, 400))
    const attachB = await svc.request('code-session', {
      action: 'attach', session: 'ses_http_shared', adapter_id: 'http_b',
      base_seq: attachA.seq,
    })

    check(attachB.ok === true && attachB.attached === true &&
      attachB.adapter_id === 'http_b',
      'HTTP B explicit attach failed: ' + JSON.stringify(attachB).slice(0, 400))
    const initial = await waitUntil(async () => {
      const rv = await svc.request('view')

      if (!rv.ok)
        return null
      const a = findView(rv.view, 'ses_http_shared', 'http_a')
      const b = findView(rv.view, 'ses_http_shared', 'http_b')

      if (a && b && a.external.pending_permission &&
        a.external.questions.some(q => q.id === 'form_http_a') &&
        b.external.pending_question)
        return rv
      return null
    }, 'two HTTP adapters attached sessions', 4000, 15)
    const view = initial.view
    const viewA = findView(view, 'ses_http_shared', 'http_a')
    const viewB = findView(view, 'ses_http_shared', 'http_b')

    check(viewA.external.adapter === 'HTTP Alpha' &&
      viewB.external.adapter === 'HTTP Beta' &&
      findViews(view, 'ses_http_shared').length === 2,
      'HTTP adapter view identity mismatch')
    let seq = initial.seq
    let r = await svc.request('code-prompt', {
      session: 'ses_http_shared', text: 'ambiguous http', base_seq: seq,
    })

    check(r.ok === false && r.code === 'session_ambiguous' && r.seq === seq,
      'ambiguous HTTP session not refused: ' + JSON.stringify(r).slice(0, 400))
    serverA.resetCalls()
    serverB.resetCalls()
    r = await svc.request('code-prompt', {
      session: 'ses_http_shared', adapter_id: 'http_a', text: 'prompt A',
      base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'HTTP Alpha' && r.adapter_id === 'http_a' &&
      r.action === 'session.prompt' && r.delivery === 'queue',
      'HTTP A prompt mismatch: ' + JSON.stringify(r).slice(0, 350))
    check(serverA.calls.some(c => c.path === '/api/session/ses_http_shared/prompt' &&
      c.body.text === 'prompt A' && c.body.delivery === 'queue'),
    'HTTP A server did not receive prompt: ' + JSON.stringify(serverA.calls))
    check(serverB.calls.length === 0, 'HTTP A prompt leaked to HTTP B')
    seq = r.seq
    r = await svc.request('code-steer', {
      session: 'ses_http_shared', adapter_id: 'http_b', text: 'steer B',
      base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'http_b' && r.delivery === 'steer' &&
      serverB.calls.some(c => c.path === '/api/session/ses_http_shared/prompt' &&
        c.body.text === 'steer B' && c.body.delivery === 'steer') &&
      serverA.calls.some(c => c.path.endsWith('/prompt')) == true &&
      serverA.calls.filter(c => c.path.endsWith('/prompt')).length === 1,
      'HTTP B steer routing mismatch')
    seq = r.seq
    const callsABefore = serverA.calls.length
    const callsBBefore = serverB.calls.length
    r = await svc.request('code-interrupt', {
      session: 'ses_http_shared', adapter_id: 'http_a', base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'http_a' &&
      r.action === 'session.interrupt' &&
      serverA.calls.some(c => c.path === '/api/session/ses_http_shared/interrupt') &&
      serverB.calls.length === callsBBefore,
      'HTTP A interrupt routing mismatch')
    seq = r.seq
    const callsAAfterInt = serverA.calls.length
    r = await svc.request('code-permission', {
      session: 'ses_http_shared', adapter_id: 'http_a',
      request_id: 'perm_http_a', decision: 'once', base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'http_a' &&
      r.action === 'permission.reply' &&
      serverA.calls.some(c => c.path.endsWith('/permission/perm_http_a/reply')) &&
      serverB.calls.length === callsBBefore &&
      r.view.views.find(v => v.id === viewA.id).external.permissions.length === 0,
      'HTTP A permission routing mismatch')
    seq = r.seq
    const callsABeforeQ = serverA.calls.length
    const callsBBeforeQ = serverB.calls.length
    r = await svc.request('code-question', {
      session: 'ses_http_shared', adapter_id: 'http_b',
      form_id: 'q_http_b', answer: { Scope: 'all' }, base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'http_b' &&
      r.action === 'question.reply' &&
      serverB.calls.some(c => c.path.endsWith('/question/q_http_b/reply')) &&
      serverA.calls.length === callsABeforeQ &&
      serverB.calls.length > callsBBeforeQ &&
      r.view.views.find(v => v.id === viewB.id).external.questions.length === 0,
      'HTTP B question routing mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    // Form on A (not question) hits form reply endpoint.
    r = await svc.request('code-question', {
      session: 'ses_http_shared', adapter_id: 'http_a',
      form_id: 'form_http_a', answer: { scope: 'all' }, base_seq: seq,
    })

    check(r.ok === true && r.adapter_id === 'http_a' &&
      r.action === 'session.form.reply' &&
      serverA.calls.some(c => c.path.endsWith('/form/form_http_a/reply')) &&
      r.view.views.find(v => v.id === viewA.id).external.questions.length === 0,
      'HTTP A form routing mismatch')
    seq = r.seq
    const callsABeforeCreate = serverA.calls.length
    const callsBBeforeCreate = serverB.calls.length
    r = await svc.request('code-session', {
      title: 'HTTP A Created', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'HTTP Alpha' && r.adapter_id === 'http_a' &&
      r.session_id === 'a_created_1' &&
      r.view.views.find(v => v.id === r.view_id).external.adapter_id === 'http_a' &&
      serverA.calls.some(c => c.method === 'POST' && c.path === '/api/session') &&
      serverB.calls.length === callsBBeforeCreate,
      'HTTP A create routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    const createdA = r.session_id

    seq = r.seq
    r = await svc.request('code-session', {
      adapter_id: 'http_b', title: 'HTTP B Created', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'HTTP Beta' && r.adapter_id === 'http_b' &&
      r.session_id === 'b_created_1' &&
      r.view.views.find(v => v.id === r.view_id).external.adapter_id === 'http_b' &&
      serverB.calls.some(c => c.method === 'POST' && c.path === '/api/session') &&
      serverA.calls.length === callsABeforeCreate + 1,
      'HTTP B create routing mismatch: ' + JSON.stringify(r).slice(0, 350))
    const createdB = r.session_id

    seq = r.seq
    const callsA = serverA.calls.length
    const callsB = serverB.calls.length
    r = await svc.request('code-prompt', {
      session: 'ses_http_shared', adapter_id: 'unknown', text: 'nope', base_seq: seq,
    })

    check(r.ok === false && r.code === 'adapter_not_found' && r.seq === seq &&
      serverA.calls.length === callsA && serverB.calls.length === callsB,
      'unknown HTTP adapter not refused cleanly')
    const st = await svc.request('lifecycle', { action: 'status' })

    check(adapterStatus(st, 'http_a').status === 'ok' &&
      adapterStatus(st, 'http_b').status === 'ok' &&
      adapterStatus(st, 'http_a').calls > 0 &&
      adapterStatus(st, 'http_b').calls > 0,
      'HTTP adapter status/calls mismatch: ' + JSON.stringify(st.adapters))
    const saved = await svc.request('restore-save')

    check(saved.ok === true, 'HTTP restore-save failed')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const rj = JSON.parse(restoreText)

    check(rj.refs.adapters.includes('http_a') && rj.refs.adapters.includes('http_b') &&
      rj.refs.containers.some(c => c.adapter === 'http_a' &&
        c.id === 'http_a:ses_http_shared') &&
      rj.refs.containers.some(c => c.adapter === 'http_b' &&
        c.id === 'http_b:ses_http_shared') &&
      rj.refs.containers.some(c => c.adapter === 'http_a' && c.session === createdA) &&
      rj.refs.containers.some(c => c.adapter === 'http_b' && c.session === createdB),
      'HTTP restore refs mismatch: ' + JSON.stringify(rj.refs).slice(0, 500))
    assertNoSecrets(restoreText, [ ...secrets, serverA.base, serverB.base ], 'HTTP restore')
    assertNoSecrets(svc.s.raw.join('\n'), [ ...secrets, serverA.base, serverB.base ], 'HTTP responses')
    assertNoSecrets(svc.s.stderr, [ ...secrets, serverA.base, serverB.base ], 'HTTP stderr')
    await closeService(svc)
    svc = null

    // Reload with http_a reachable and http_b unreachable: independent settle,
    // editor available immediately, no cross-adapter fallback.
    const downURL = await closedPortURL()

    Fs.writeFileSync(manifestDown, JSON.stringify({ adapters: [
      { id: 'http_a', name: 'HTTP Alpha', url: serverA.base, token_env: 'ADA_HTTP_A_AUTH' },
      { id: 'http_b', name: 'HTTP Beta', url: downURL, token_env: 'ADA_HTTP_B_AUTH' },
    ] }), 'utf8')
    const savedHTTP = Path.join(root, 'restore-reload.json')

    Fs.copyFileSync(restoreFile, savedHTTP)
    serverA.resetCalls()
    serverB.resetCalls()
    const reload = await openService(work, [ '--opencode-adapters', manifestDown ], {
      role: 'command', contextId: 'ctx-multi-http', restoreFile: savedHTTP, env,
      reattachTimeoutMs: 250, reattachDelayMs: 0,
    })

    try {
      const first = await reload.request('view')
      const open = await reload.request('open-file', {
        path: 'notes.txt', line: 1, col: 1,
      })

      check(open.ok === true, 'HTTP unreachable reload blocked editor')
      const settled = await waitUntil(async () => {
        const rv = await reload.request('view')

        if (!rv.ok)
          return null
        const aViews = rv.view.views.filter(v => v.kind === 'external-stream' &&
          v.external.adapter_id === 'http_a')
        const bViews = rv.view.views.filter(v => v.kind === 'external-stream' &&
          v.external.adapter_id === 'http_b')

        if (aViews.length === 2 && bViews.length === 2 &&
          aViews.every(v => v.external.reattach === 'attached') &&
          bViews.every(v => v.external.reattach === 'error'))
          return rv.view
        return null
      }, 'HTTP A attached while HTTP B unreachable errors', 5000, 20)
      const bErr = findView(settled, 'ses_http_shared', 'http_b')

      check(bErr.external.error.includes('timed out') &&
        settled.domain.attention.some(a => a.kind === 'error' &&
          a.adapter_id === 'http_b') &&
        settled.domain.attention.filter(a => a.kind === 'error' &&
          a.adapter_id === 'http_a').length === 0 &&
        settled.domain.attention.filter(a => a.kind === 'error' &&
          a.adapter_id === 'http_b').length === 2,
        'HTTP unreachable attention mismatch: ' +
        JSON.stringify(settled.domain.attention).slice(0, 400))
      const beforePrompt = serverA.calls.length
      const okPrompt = await reload.request('code-prompt', {
        session: 'ses_http_shared', adapter_id: 'http_a', text: 'still works',
      })

      check(okPrompt.ok === true && okPrompt.adapter_id === 'http_a' &&
        serverA.calls.length > beforePrompt,
        'HTTP A unusable while HTTP B down')
      const beforeBad = serverA.calls.length
      const badPrompt = await reload.request('code-prompt', {
        session: 'ses_http_shared', adapter_id: 'http_b', text: 'must fail',
      })

      check(badPrompt.ok === false && badPrompt.code === 'adapter_error' &&
        serverA.calls.length === beforeBad,
        'unreachable HTTP B prompt crossed to A or succeeded: ' +
        JSON.stringify(badPrompt).slice(0, 300))
      const saved = await reload.request('restore-save')

      check(saved.ok === true, 'restore-save after partial HTTP reattach failed')
      const rj2 = JSON.parse(Fs.readFileSync(savedHTTP, 'utf8'))

      check(rj2.refs.containers.some(c => c.adapter === 'http_b' &&
        c.id === 'http_b:ses_http_shared') &&
        rj2.views.some(v => v.external.adapter_id === 'http_b' &&
          v.external.container_ref === 'http_b:ses_http_shared'),
        'restore-save lost unreachable HTTP adapter refs')
      assertNoSecrets(Fs.readFileSync(savedHTTP, 'utf8'),
        [ ...secrets, serverA.base, downURL ], 'HTTP partial restore')
      assertNoSecrets(reload.s.raw.join('\n') + reload.s.stderr,
        secrets, 'HTTP partial response')
      console.log('multi-adapter-check: PASS two mock HTTP adapters + independent reattach/unreachable isolation + secret non-leak')
    }
    finally {
      await closeService(reload)
    }
  }
  finally {
    if (svc)
      await closeService(svc).catch(() => { if (svc) svc.kill() })
    await serverA.close()
    await serverB.close()
  }
}

async function main() {
  if (Fs.existsSync(binary) == false)
    fail('missing binary ' + binary + '; run make in trich first')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-multi-adapter-'))

  try {
    await testManifestValidation(tempRoot)
    await testFixtureMultiAdapter(tempRoot)
    await testHTTPMultiAdapter(tempRoot)
    console.log('multi-adapter-check: PASS all M8-T6 multi-adapter foundation checks')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('multi-adapter-check: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
