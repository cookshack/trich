#!/usr/bin/env node

// M6-T1 native Code session creation op checks.
// Covers fixture + mock opencode v2 HTTP create session semantics:
// defaults/explicit title+agent, focus/history, deterministic ids, adoption
// without duplicate views, validation/role/base_seq/no-adapter errors,
// canonical state/frame stability, restore-save refs, Basic/Bearer auth
// forwarding, adapter failure handling, and secret non-leak.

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

class StdioSession {
  constructor(args, env) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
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

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

async function openService(work, adapterArgs, opts = {}) {
  const role = opts.role || 'edit'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...adapterArgs,
    '--context-id', opts.contextId || 'ctx-code-session',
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

function sessionViews(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return []
  return view.views.filter(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId)
}

function findView(view, sessionId) {
  return sessionViews(view, sessionId)[ 0 ] || null
}

function findSessionDomain(view, sessionId) {
  return view.domain.sessions.find(s => s.id === sessionId) || null
}

async function closeService(svc) {
  await svc.s.close().catch(() => {})
  if (svc.s.exited == null) {
    svc.s.child.kill('SIGKILL')
    await svc.s.exitPromise.catch(() => {})
  }
}

async function testFixtureCreate(tempRoot) {
  const work = Path.join(tempRoot, 'fixture-work')
  const fixture = Path.join(tempRoot, 'fixture.events.jsonl')
  const restoreFile = Path.join(tempRoot, 'fixture-restore.json')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [ { type: 'server.connected', data: {} } ])
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    role: 'command', contextId: 'ctx-fixture', restoreFile,
  })

  try {
    const state0 = await svc.request('state')

    check(state0.ok === true && state0.seq === 0 && state0.view.views.length === 0,
      'fixture initial state mismatch: ' + JSON.stringify(state0).slice(0, 300))

    const r1 = await svc.request('code-session', { base_seq: state0.seq })

    check(r1.ok === true && r1.seq === state0.seq + 1 && r1.created === true,
      'fixture default create failed: ' + JSON.stringify(r1).slice(0, 400))
    check(r1.session_id === 'ses_created_1' && r1.title === 'New session' &&
      r1.agent === 'planner' && r1.adapter === 'fake-opencode' && r1.action === 'session.create',
      'fixture default create fields mismatch: ' + JSON.stringify(r1).slice(0, 400))
    check(r1.focus === r1.view_id && r1.view.active_view === r1.view_id &&
      r1.view.layout.focus === r1.view_id && r1.view.layout.active_pane === 'pane-0',
      'fixture default create focus mismatch')
    const v1 = findView(r1.view, 'ses_created_1')

    check(v1 && sessionViews(r1.view, 'ses_created_1').length === 1,
      'fixture default create view missing/duplicate')
    check(v1.surface === 'code-session' && v1.external.lane === 'main' &&
      v1.external.lane_kind === 'main' && v1.external.title === 'New session' &&
      v1.external.agent === 'planner' && v1.external.status === 'idle' &&
      v1.external.adapter === 'fake-opencode',
      'fixture default create external mismatch: ' + JSON.stringify(v1.external).slice(0, 400))
    check(v1.title === 'Code: New session', 'fixture default view title mismatch: ' + v1.title)
    const pane1 = r1.view.layout.root

    check(pane1.view === r1.view_id &&
      r1.view.layout.tabs.length === 1 &&
      r1.view.layout.tabs[0].id === 'tab-0' &&
      r1.view.layout.tabs[0].view === r1.view_id &&
      r1.view.layout.active_tab_index === 0 &&
      r1.view.layout.tab_bar_hidden === true &&
      pane1.history.includes(r1.view_id), 'fixture default single-area/history mismatch')
    const dom1 = findSessionDomain(r1.view, 'ses_created_1')

    check(dom1 && dom1.lane === 'main' && dom1.lane_kind === 'main' &&
      dom1.title === 'New session' && dom1.agent === 'planner' && dom1.view === r1.view_id,
      'fixture default domain session mismatch: ' + JSON.stringify(dom1))

    const state1 = await svc.request('state')

    check(state1.state === state0.state && state1.frame === state0.frame,
      'fixture create changed canonical .state/.frame')
    check(state1.view.seq === 1 && state1.view.views.length === 1,
      'fixture state view seq/views mismatch')

    const r2 = await svc.request('code-session', {
      title: 'Fix parser', agent: 'explore', base_seq: state1.seq,
    })

    check(r2.ok === true && r2.seq === 2 && r2.created === true &&
      r2.session_id === 'ses_created_2' && r2.title === 'Fix parser' &&
      r2.agent === 'explore' && r2.view_id !== r1.view_id &&
      r2.focus === r2.view_id,
      'fixture explicit create failed: ' + JSON.stringify(r2).slice(0, 400))
    const v2 = findView(r2.view, 'ses_created_2')

    check(v2 && v2.title === 'Code: Fix parser' && v2.external.title === 'Fix parser' &&
      v2.external.agent === 'explore' && v2.external.lane === 'main' &&
      r2.view.views.length === 2 &&
      sessionViews(r2.view, 'ses_created_1').length === 1 &&
      sessionViews(r2.view, 'ses_created_2').length === 1,
      'fixture second create view/domain mismatch')
    check(r2.view.domain.sessions.length === 2 &&
      findSessionDomain(r2.view, 'ses_created_2').title === 'Fix parser' &&
      findSessionDomain(r2.view, 'ses_created_2').agent === 'explore',
      'fixture second domain session missing')
    const pane2 = r2.view.layout.root

    check(r2.view.layout.tabs.length === 1 &&
      r2.view.layout.tabs[0].id === 'tab-0' &&
      r2.view.layout.active_tab_index === 0 &&
      r2.view.layout.tab_bar_hidden === true &&
      r2.view.layout.tabs[0].view === r2.view_id &&
      r2.view.layout.root.view === r2.view_id &&
      pane2.view === r2.view_id &&
      pane2.history.includes(r2.view_id) &&
      r2.view.views.some(v => v.id === r1.view_id),
      'fixture second single-area/history mismatch: ' + JSON.stringify(r2.view.layout).slice(0, 400))

    const listBefore = await svc.request('state')
    const listed = await svc.request('code-session', {
      action: 'list', base_seq: listBefore.seq,
    })

    check(listed.ok === true && listed.action === 'list' &&
      listed.seq === listBefore.seq && Array.isArray(listed.sessions),
      'code-session list failed: ' + JSON.stringify(listed).slice(0, 400))
    check(listed.sessions.some(x => x.id === 'ses_created_1' &&
        x.closed !== true && x.view === r1.view_id) &&
      listed.sessions.some(x => x.id === 'ses_created_2' &&
        x.closed !== true && x.view === r2.view_id) &&
      listed.sessions.every(x => typeof x.title === 'string' && x.title.length > 0),
      'code-session list rows mismatch: ' + JSON.stringify(listed.sessions).slice(0, 600))
    const listedSub = await svc.request('code-session', {
      action: 'list', show_subagents: true, limit: 1,
    })

    check(listedSub.ok === true && listedSub.sessions.length === 1 &&
      listedSub.total >= 2 && listedSub.dropped === true,
      'code-session list limit/subagents mismatch: ' +
      JSON.stringify(listedSub).slice(0, 400))
    const listedBad = await svc.request('code-session', {
      action: 'list', limit: 0,
    })

    check(listedBad.ok === false && listedBad.code === 'invalid_request',
      'code-session list accepted invalid limit')

    const prompt = await svc.request('code-prompt', {
      text: 'hello new session', base_seq: r2.seq,
    })

    check(prompt.ok === true && prompt.seq === r2.seq + 1 &&
      prompt.session_id === 'ses_created_2' && prompt.delivery === 'queue' &&
      prompt.adapter === 'fake-opencode' && prompt.action === 'session.prompt',
      'fixture prompt on focused created view failed: ' + JSON.stringify(prompt).slice(0, 400))

    const state2 = await svc.request('state')

    check(state2.state === state0.state && state2.frame === state0.frame,
      'fixture prompt/create changed canonical .state/.frame')

    const saved = await svc.request('restore-save')

    check(saved.ok === true && saved.version === 1 && Fs.existsSync(restoreFile),
      'fixture restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    check((Fs.statSync(restoreFile).mode & 0o777) === 0o600,
      'fixture restore file mode not 0600')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const restore = JSON.parse(restoreText)
    const restSessions = restore.domain && restore.domain.sessions

    check(Array.isArray(restSessions) &&
      restSessions.some(s => s.id === 'ses_created_1' && s.title === 'New session' &&
        s.lane === 'main' && s.view === r1.view_id) &&
      restSessions.some(s => s.id === 'ses_created_2' && s.title === 'Fix parser' &&
        s.agent === 'explore' && s.lane === 'main' && s.view === r2.view_id),
      'fixture restore-save missing created session refs: ' + restoreText.slice(0, 500))
    check(Array.isArray(restore.refs && restore.refs.containers) &&
      restore.refs.containers.some(c => c.session === 'ses_created_2' &&
        c.adapter === 'fake-opencode'),
      'fixture restore-save missing created container ref')
    check(restore.layout && restore.layout.focus === r2.view_id &&
      restore.layout.tabs.length === 1 &&
      restore.layout.tabs[0].id === 'tab-0' &&
      restore.layout.active_tab_index === 0 &&
      restore.layout.tab_bar_hidden === true &&
      JSON.stringify(restore.layout.root).includes(r2.view_id),
      'fixture restore-save missing created layout focus')
    console.log('code-session-check: PASS fixture create defaults/title/agent/2nd/focus/prompt/restore/state-frame')
  }
  finally {
    await closeService(svc)
  }
}

async function testFixtureAdoptExisting(tempRoot) {
  const work = Path.join(tempRoot, 'adopt-work')
  const fixture = Path.join(tempRoot, 'adopt.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: {
      sessionID: 'ses_created_1', title: 'Preexisting', agent: 'build',
    } },
  ])
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    contextId: 'ctx-adopt',
  })

  try {
    const before = await svc.request('view')
    const preView = findView(before.view, 'ses_created_1')

    check(before.seq === 1 && preView && preView.external.title === 'Preexisting' &&
      before.view.views.length === 1,
      'fixture adopt preexisting view mismatch: ' + JSON.stringify(before).slice(0, 300))
    const r = await svc.request('code-session', {
      title: 'Adopted title', agent: 'build', base_seq: before.seq,
    })

    check(r.ok === true && r.seq === before.seq + 1 && r.created === false &&
      r.session_id === 'ses_created_1' && r.view_id === preView.id &&
      r.focus === preView.id,
      'fixture adopt existing create mismatch: ' + JSON.stringify(r).slice(0, 400))
    check(sessionViews(r.view, 'ses_created_1').length === 1 &&
      r.view.views.length === 1 && r.view.domain.sessions.length === 1 &&
      findView(r.view, 'ses_created_1').external.title === 'Adopted title' &&
      findView(r.view, 'ses_created_1').title === 'Code: Adopted title',
      'fixture adopt created duplicate or title mismatch: ' + JSON.stringify(r.view.views).slice(0, 500))
    console.log('code-session-check: PASS fixture adopt existing session (no duplicate view)')
  }
  finally {
    await closeService(svc)
  }
}

async function testFixtureDelete(tempRoot) {
  const work = Path.join(tempRoot, 'delete-work')
  const fixture = Path.join(tempRoot, 'delete.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: {
      sessionID: 'ses_main', title: 'Main', agent: 'build',
    } },
    { type: 'session.created', data: {
      sessionID: 'ses_child', parentID: 'ses_main', title: 'Child', agent: 'explore',
    } },
    { type: 'session.inbox.enqueued', data: {
      sessionID: 'ses_main', inboxID: 'in_1',
      item: { type: 'user', payload: { text: 'First question alpha' } },
    } },
    { type: 'session.inbox.delivered', data: {
      sessionID: 'ses_main', inboxID: 'in_1',
    } },
    { type: 'session.text.ended', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_1', ordinal: 0,
      text: 'Latest answer omega',
    } },
  ])
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    contextId: 'ctx-delete',
  })

  try {
    const opened = await svc.request('builtin', { surface: 'code-sessions' })

    check(opened.ok === true && opened.surface === 'code-sessions',
      'code-sessions builtin open failed: ' + JSON.stringify(opened).slice(0, 300))
    const before = await svc.request('view')
    const mainSession = before.view.domain.sessions.find(s => s.id === 'ses_main')

    check(mainSession && mainSession.first_message === 'First question alpha' &&
      mainSession.last_message === 'Latest answer omega',
      'domain session first/last message mismatch: ' + JSON.stringify(mainSession))
    for (const [ label, fields ] of [
      [ 'missing id', { action: 'delete' } ],
      [ 'numeric id', { action: 'delete', session: 7 } ],
      [ 'control id', { action: 'delete', session: 'bad\nid' } ],
    ]) {
      const r = await svc.request('code-session', { ...fields, base_seq: before.seq })

      check(r.ok === false && r.code === 'invalid_request' && r.seq === before.seq,
        label + ' delete rejection mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    const unknown = await svc.request('code-session', {
      action: 'delete', session: 'ses_missing', base_seq: before.seq,
    })

    check(unknown.ok === false && unknown.code === 'session_not_found' &&
      unknown.no_mutation === true && unknown.seq === before.seq,
      'delete unknown mismatch: ' + JSON.stringify(unknown).slice(0, 300))
    const del = await svc.request('code-session', {
      action: 'delete', session: 'ses_child', base_seq: before.seq,
    })

    check(del.ok === true && del.action === 'delete' && del.deleted === true &&
      del.session_id === 'ses_child' && del.seq === before.seq + 1 &&
      Array.isArray(del.deleted_view_ids) && del.deleted_view_ids.length === 1 &&
      del.view.domain.sessions.length === 1 &&
      del.view.domain.sessions[ 0 ].id === 'ses_main',
      'delete child mismatch: ' + JSON.stringify(del).slice(0, 500))
    const reattach = await svc.request('code-session', {
      action: 'attach', session: 'ses_child', base_seq: del.seq,
    })

    check(reattach.ok === false && reattach.code === 'session_not_found' &&
      reattach.seq === del.seq,
      'deleted session reattached: ' + JSON.stringify(reattach).slice(0, 300))
    const delMain = await svc.request('code-session', {
      action: 'delete', session: 'ses_main', base_seq: del.seq,
    })

    check(delMain.ok === true && delMain.deleted === true &&
      delMain.view.domain.sessions.length === 0 &&
      delMain.seq === del.seq + 1,
      'delete main mismatch: ' + JSON.stringify(delMain).slice(0, 400))
    console.log('code-session-check: PASS fixture delete/validation/views/no-reattach')
  }
  finally {
    await closeService(svc)
  }
}

async function testValidationAndErrors(tempRoot) {
  const work = Path.join(tempRoot, 'errors-work')
  const fixture = Path.join(tempRoot, 'errors.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [ { type: 'server.connected', data: {} } ])
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    contextId: 'ctx-errors',
  })

  try {
    const state0 = await svc.request('state')

    for (const [ label, fields ] of [
      [ 'empty title', { title: '' } ],
      [ 'whitespace title', { title: '   ' } ],
      [ 'numeric title', { title: 123 } ],
      [ 'oversized title', { title: 'x'.repeat(300) } ],
      [ 'control title', { title: 'bad\ntitle' } ],
      [ 'empty agent', { agent: '' } ],
      [ 'numeric agent', { agent: 7 } ],
      [ 'oversized agent', { agent: 'a'.repeat(100) } ],
      [ 'unknown action', { action: 'bogus' } ],
      [ 'parent unsupported', { parent: 'ses_parent' } ],
    ]) {
      const r = await svc.request('code-session', { ...fields, base_seq: state0.seq })

      check(r.ok === false && r.code === 'invalid_request' && r.seq === state0.seq,
        label + ' invalid rejection mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    const afterInvalid = await svc.request('state')

    check(afterInvalid.seq === 0 && afterInvalid.state === state0.state &&
      afterInvalid.frame === state0.frame && afterInvalid.view.views.length === 0 &&
      afterInvalid.view.domain.sessions.length === 0,
      'invalid code-session mutated state/views')
    const r = await svc.request('code-session', {})

    check(r.ok === true && r.session_id === 'ses_created_1',
      'invalid requests consumed adapter call: ' + JSON.stringify(r).slice(0, 300))
    const stale = await svc.request('code-session', {
      title: 'Stale', base_seq: 0,
    })

    check(stale.ok === false && stale.code === 'conflict' && stale.base_seq === 0 &&
      stale.current_seq === 1 && stale.seq === 1,
      'stale base_seq conflict mismatch: ' + JSON.stringify(stale).slice(0, 300))
    const badSeq = await svc.request('code-session', { base_seq: -1 })

    check(badSeq.ok === false && badSeq.code === 'invalid_base_seq' && badSeq.seq === 1,
      'invalid base_seq mismatch: ' + JSON.stringify(badSeq).slice(0, 300))
    const viewAfterStale = await svc.request('view')

    check(viewAfterStale.seq === 1 && viewAfterStale.view.views.length === 1 &&
      viewAfterStale.view.domain.sessions.length === 1,
      'stale/invalid base_seq mutated views')
    const r2 = await svc.request('code-session', { base_seq: 1 })

    check(r2.ok === true && r2.seq === 2 && r2.session_id === 'ses_created_2',
      'stale request consumed adapter call: ' + JSON.stringify(r2).slice(0, 300))
    console.log('code-session-check: PASS validation/oversized/stale base_seq no mutation')
  }
  finally {
    await closeService(svc)
  }
}

async function testUnavailableAndReadOnly(tempRoot) {
  const work = Path.join(tempRoot, 'unavailable-work')
  const fixture = Path.join(tempRoot, 'unavailable.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [ { type: 'server.connected', data: {} } ])

  const missingSupervisor = Path.join(tempRoot, 'does-not-exist-supervisor')
  const noAdapter = await openService(work, [
    '--opencode-supervisor', missingSupervisor,
  ], { contextId: 'ctx-no-adapter' })

  try {
    const before = await noAdapter.request('state')
    const r = await noAdapter.request('code-session', { base_seq: before.seq })

    check(r.ok === false && r.code === 'supervisor_unavailable' &&
      r.seq === before.seq && r.op === 'code-session',
      'supervisor unavailable mismatch: ' + JSON.stringify(r).slice(0, 300))
    const after = await noAdapter.request('state')

    check(after.state === before.state && after.frame === before.frame &&
      after.seq === before.seq && after.view.views.length === 0,
      'supervisor unavailable mutated state')
  }
  finally {
    await closeService(noAdapter)
  }

  const readonly = await openService(work, [ '--opencode-fixture', fixture ], {
    role: 'read-only', contextId: 'ctx-ro-create',
  })

  try {
    const before = await readonly.request('view')
    const r = await readonly.request('code-session', { base_seq: before.seq })

    check(r.ok === false && r.code === 'capability_denied' &&
      r.role === 'read-only' && r.op === 'code-session' && r.seq === before.seq,
      'read-only code-session denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    const after = await readonly.request('view')

    check(after.seq === before.seq && after.view.views.length === 0 &&
      after.view.domain.sessions.length === 0,
      'read-only code-session mutated views')
    console.log('code-session-check: PASS unavailable supervisor + read-only denied')
  }
  finally {
    await closeService(readonly)
  }
}

/* ------------------------------------------------------------------------- */
/* Mock opencode v2 HTTP server                                               */

function startMockOpenCode(opts) {
  const sockets = new Set()
  const creates = []
  const prompts = []
  const requestAuths = []
  let sseRes = null
  let sseConnected = false
  let createMode = 'ok'
  let seq = 0
  const server = Http.createServer((req, res) => {
    const auth = req.headers.authorization || ''
    const url = new URL(req.url, 'http://127.0.0.1')
    let raw = ''

    req.on('data', chunk => { raw += chunk })
    req.on('end', () => {
      requestAuths.push({ method: req.method, path: url.pathname, auth })
      if (!opts.allowedAuths.includes(auth)) {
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
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') &&
          (p.endsWith('/message') || p.endsWith('/permission') ||
           p.endsWith('/form') || p.endsWith('/question'))) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'POST' && p === '/api/session') {
        let body = null

        try { body = raw ? JSON.parse(raw) : null } catch {}
        creates.push({ auth, body, raw, mode: createMode })
        if (createMode === '401') {
          res.writeHead(401, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ _tag: 'UnauthorizedError', message: 'Authentication required' }))
          return
        }
        if (createMode === '500') {
          res.writeHead(500, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'internal failure' }))
          return
        }
        if (createMode === 'malformed-json') {
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end('not json')
          return
        }
        if (createMode === 'malformed-missing-id') {
          res.writeHead(200, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ data: { title: 'No id' } }))
          return
        }
        seq++
        const id = 'ses_mock_created_' + seq
        const data = { id }

        if (createMode === 'title-override')
          data.title = 'Server Title'
        else if (createMode != 'titleless')
          data.title = body && typeof body.title === 'string' ? body.title : ''
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data }))
        return
      }
      if (req.method === 'POST' && p.startsWith('/api/session/') &&
          p.endsWith('/prompt')) {
        let body = null

        try { body = raw ? JSON.parse(raw) : null } catch {}
        prompts.push({ path: p, auth, body })
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: { id: 'msg_mock_' + prompts.length } }))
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
    creates,
    prompts,
    requestAuths,
    get sseConnected() { return sseConnected },
    setCreateMode(mode) { createMode = mode },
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

function secretLeaked(text, secrets) {
  return secrets.some(sec => sec && text.includes(sec))
}

async function testMockHttp(tempRoot) {
  const work = Path.join(tempRoot, 'mock-work')
  const restoreFile = Path.join(tempRoot, 'mock-restore.json')
  const password = 'code-session-mock-secret-xyz'
  const authB64 = Buffer.from('opencode:' + password).toString('base64')
  const basicAuth = 'Basic ' + authB64
  const bearerSecret = 'code-session-bearer-secret'
  const bearerAuth = 'Bearer ' + bearerSecret

  Fs.mkdirSync(work, { recursive: true })
  const mock = startMockOpenCode({ allowedAuths: [ basicAuth, bearerAuth ] })
  const port = await mock.ready
  const svc = await openService(work, [
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'CODE_SESSION_MOCK_AUTH',
  ], {
    role: 'command', contextId: 'ctx-http', restoreFile,
    env: { CODE_SESSION_MOCK_AUTH: 'opencode:' + password },
  })
  const secrets = [ password, authB64, bearerSecret, basicAuth, bearerAuth ]

  try {
    await waitUntil(() => mock.sseConnected, 'mock SSE connected', 3000, 10)
    const state0 = await svc.request('state')

    check(state0.ok === true && state0.view.views.length === 0 &&
      state0.view.domain.sessions.length === 0,
      'mock initial state not empty: ' + JSON.stringify(state0).slice(0, 300))

    const r = await svc.request('code-session', {
      title: 'HTTP Created', agent: 'explore', base_seq: state0.seq,
    })

    check(r.ok === true && r.seq === state0.seq + 1 && r.created === true &&
      r.session_id === 'ses_mock_created_1' && r.title === 'HTTP Created' &&
      r.agent === 'explore' && r.adapter === 'http-opencode' &&
      r.action === 'session.create' && r.focus === r.view_id,
      'mock create response mismatch: ' + JSON.stringify(r).slice(0, 400))
    const created = mock.creates[ 0 ]

    check(created && created.mode === 'ok' && created.body &&
      created.body.location && created.body.location.directory === Fs.realpathSync(work) &&
      created.body.title === 'HTTP Created' && created.body.agent === 'explore' &&
      created.auth === basicAuth,
      'mock create request body/auth mismatch: ' + JSON.stringify(created))
    const v = findView(r.view, 'ses_mock_created_1')

    check(v && v.title === 'Code: HTTP Created' && v.external.title === 'HTTP Created' &&
      v.external.agent === 'explore' && v.external.lane === 'main' &&
      v.external.adapter === 'http-opencode' && r.view.views.length === 1 &&
      findSessionDomain(r.view, 'ses_mock_created_1') !== null,
      'mock created view mismatch: ' + JSON.stringify(v).slice(0, 400))
    const state1 = await svc.request('state')

    check(state1.state === state0.state && state1.frame === state0.frame,
      'mock create changed canonical .state/.frame')

    // SSE session.created for the same id must not duplicate the view.
    const seqBeforeSse = state1.seq

    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_mock_created_1', title: 'HTTP Created', agent: 'explore',
    } })
    mock.broadcast({ type: 'session.execution.started', data: {
      sessionID: 'ses_mock_created_1',
    } })
    const viewAfterSse = await waitUntil(async () => {
      const rv = await svc.request('view')

      return rv.seq === seqBeforeSse + 1 && findView(rv.view, 'ses_mock_created_1') &&
        findView(rv.view, 'ses_mock_created_1').external.status === 'busy' ? rv.view : null
    }, 'mock SSE session.created dedupe', 3000, 10)

    check(sessionViews(viewAfterSse, 'ses_mock_created_1').length === 1 &&
      viewAfterSse.views.length === 1 &&
      viewAfterSse.domain.sessions.length === 1,
      'mock SSE session.created duplicated view')

    const prompt = await svc.request('code-prompt', {
      text: 'http prompt', base_seq: viewAfterSse.seq,
    })

    check(prompt.ok === true && prompt.seq === viewAfterSse.seq + 1 &&
      prompt.session_id === 'ses_mock_created_1' && prompt.delivery === 'steer' &&
      prompt.submission_id === 'msg_mock_1' && prompt.adapter === 'http-opencode',
      'mock prompt on focused created view failed: ' + JSON.stringify(prompt).slice(0, 400))
    const promptReq = mock.prompts[ 0 ]

    check(promptReq && promptReq.path === '/api/session/ses_mock_created_1/prompt' &&
      promptReq.auth === basicAuth && promptReq.body &&
      promptReq.body.text === 'http prompt' && promptReq.body.delivery === 'steer',
      'mock prompt request mismatch: ' + JSON.stringify(promptReq))

    // Title best-effort: server title wins; missing server title falls back.
    mock.setCreateMode('title-override')
    let cur = await svc.request('view')
    const rTitle = await svc.request('code-session', {
      title: 'Requested Title', base_seq: cur.seq,
    })

    check(rTitle.ok === true && rTitle.session_id === 'ses_mock_created_2' &&
      rTitle.title === 'Server Title' && rTitle.seq === cur.seq + 1 &&
      findView(rTitle.view, 'ses_mock_created_2').title === 'Code: Server Title',
      'mock server title parse mismatch: ' + JSON.stringify(rTitle).slice(0, 400))
    mock.setCreateMode('titleless')
    cur = await svc.request('view')
    const rFallback = await svc.request('code-session', {
      title: 'Fallback Title', base_seq: cur.seq,
    })

    check(rFallback.ok === true && rFallback.session_id === 'ses_mock_created_3' &&
      rFallback.title === 'Fallback Title',
      'mock title fallback mismatch: ' + JSON.stringify(rFallback).slice(0, 400))
    mock.setCreateMode('ok')

    // Adapter failures: adapter_error, no seq/view/state mutation, no secret leak.
    for (const mode of [ '401', '500', 'malformed-json', 'malformed-missing-id' ]) {
      const before = await svc.request('state')
      const beforeSeq = before.seq
      const beforeViews = before.view.views.length
      const beforeSessions = before.view.domain.sessions.length
      const beforeCreates = mock.creates.length

      mock.setCreateMode(mode)
      const failed = await svc.request('code-session', {
        title: 'Should fail', base_seq: beforeSeq,
      })

      check(failed.ok === false && failed.code === 'adapter_error' &&
        failed.adapter === 'http-opencode' && failed.op === 'code-session' &&
        failed.seq === beforeSeq && typeof failed.error === 'string' &&
        failed.error.length > 0,
        'mock ' + mode + ' adapter_error mismatch: ' + JSON.stringify(failed).slice(0, 400))
      check(mock.creates.length === beforeCreates + 1 &&
        mock.creates[ mock.creates.length - 1 ].auth === basicAuth,
        'mock ' + mode + ' request not sent with auth')
      const after = await svc.request('state')

      check(after.seq === beforeSeq && after.state === before.state &&
        after.frame === before.frame && after.view.views.length === beforeViews &&
        after.view.domain.sessions.length === beforeSessions,
        'mock ' + mode + ' mutated state/view/seq')
      check(!secretLeaked(JSON.stringify(failed), secrets),
        'mock ' + mode + ' leaked secret in error response')
      mock.setCreateMode('ok')
    }

    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreFile),
      'mock restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    check((Fs.statSync(restoreFile).mode & 0o777) === 0o600,
      'mock restore file mode not 0600')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const restore = JSON.parse(restoreText)

    check(restore.domain.sessions.some(s => s.id === 'ses_mock_created_1' &&
      s.title === 'HTTP Created' && s.view === r.view_id) &&
      restore.domain.sessions.some(s => s.id === 'ses_mock_created_2' &&
        s.title === 'Server Title') &&
      restore.refs && restore.refs.containers.some(c => c.session === 'ses_mock_created_1' &&
        c.adapter === 'http-opencode'),
      'mock restore-save missing created HTTP session refs')
    check(!secretLeaked(restoreText, secrets),
      'mock restore-save leaked auth secret')
    check(!secretLeaked(svc.s.stderr, secrets),
      'mock service stderr leaked auth secret')
    console.log('code-session-check: PASS mock HTTP create/auth/prompt/SSE dedupe/failures/restore/secret non-leak')
  }
  finally {
    await closeService(svc)
  }

  // Bearer token forwarding check.
  const mockBearer = startMockOpenCode({ allowedAuths: [ bearerAuth ] })

  try {
    const bearerPort = await mockBearer.ready
    const bearerSvc = await openService(work, [
      '--opencode-url', 'http://127.0.0.1:' + bearerPort,
      '--opencode-token-env', 'CODE_SESSION_BEARER_AUTH',
    ], {
      contextId: 'ctx-http-bearer',
      env: { CODE_SESSION_BEARER_AUTH: bearerSecret },
    })

    try {
      await waitUntil(() => mockBearer.sseConnected, 'mock bearer SSE connected', 3000, 10)
      const before = await bearerSvc.request('view')
      const r = await bearerSvc.request('code-session', { base_seq: before.seq })

      check(r.ok === true && r.session_id === 'ses_mock_created_1' &&
        r.adapter === 'http-opencode',
        'bearer create failed: ' + JSON.stringify(r).slice(0, 300))
      check(mockBearer.creates.length === 1 &&
        mockBearer.creates[ 0 ].auth === bearerAuth,
        'bearer auth header not forwarded: ' + JSON.stringify(mockBearer.creates))
      check(!secretLeaked(bearerSvc.s.stderr, [ bearerSecret, bearerAuth ]),
        'bearer secret leaked into service stderr')
      console.log('code-session-check: PASS bearer auth forwarding')
    }
    finally {
      await closeService(bearerSvc)
    }
  }
  finally {
    await mockBearer.close()
  }
  await mock.close()
}

async function testPerDirCodeSessions(tempRoot) {
  const work = Path.join(tempRoot, 'perdir-work')
  const sub = Path.join(work, 'sub')
  const fixture = Path.join(tempRoot, 'perdir.events.jsonl')
  const restoreFile = Path.join(tempRoot, 'perdir-restore.json')

  Fs.mkdirSync(sub, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'a\n', 'utf8')
  Fs.writeFileSync(Path.join(sub, 'b.txt'), 'b\n', 'utf8')
  writeFixture(fixture, [ { type: 'server.connected', data: {} } ])
  const realWork = Fs.realpathSync(work)
  const realSub = Fs.realpathSync(sub)
  let svc = await openService(work, [ '--opencode-fixture', fixture ], {
    role: 'command', contextId: 'ctx-perdir', restoreFile,
  })

  try {
    const opened = await svc.request('open-file', {
      path: 'a.txt', line: 1, col: 1, base: 'workspace',
    })

    check(opened.ok === true, 'perdir open file failed')
    const b1 = await svc.request('builtin', { surface: 'code-sessions', action: 'open' })

    check(b1.ok === true && b1.created === true && b1.reused === false &&
      b1.dir === realWork && b1.title === 'Code Sessions: ' + realWork &&
      b1.view_id, 'perdir first open mismatch: ' + JSON.stringify(b1).slice(0, 500))
    const entry1 = b1.view.views.find(v => v.id === b1.view_id)

    check(entry1 && entry1.current_dir === realWork && entry1.builtin &&
      entry1.builtin.dir === realWork &&
      entry1.title === 'Code Sessions: ' + realWork,
      'perdir first view entry mismatch: ' + JSON.stringify(entry1).slice(0, 500))
    const b1again = await svc.request('builtin', {
      surface: 'code-sessions', action: 'open', base_seq: b1.seq,
    })

    check(b1again.ok === true && b1again.created === false &&
      b1again.reused === true && b1again.view_id === b1.view_id &&
      b1again.dir === realWork && b1again.seq === b1.seq + 1,
      'perdir same-dir reuse mismatch: ' + JSON.stringify(b1again).slice(0, 500))
    const openedSub = await svc.request('open-file', {
      path: 'sub/b.txt', line: 1, col: 1, base: 'workspace',
    })

    check(openedSub.ok === true, 'perdir open sub file failed')
    const b2 = await svc.request('builtin', { surface: 'code-sessions' })

    check(b2.ok === true && b2.created === true && b2.reused === false &&
      b2.dir === realSub && b2.view_id !== b1.view_id &&
      b2.title === 'Code Sessions: ' + realSub &&
      b2.view.views.some(v => v.id === b1.view_id) &&
      b2.view.views.some(v => v.id === b2.view_id),
      'perdir second-dir open mismatch: ' + JSON.stringify(b2).slice(0, 600))
    const b1fromSub = await svc.request('builtin', {
      surface: 'code-sessions', action: 'open', dir: realWork, base_seq: b2.seq,
    })

    check(b1fromSub.ok === true && b1fromSub.created === false &&
      b1fromSub.reused === true && b1fromSub.view_id === b1.view_id &&
      b1fromSub.dir === realWork,
      'perdir explicit-dir reuse mismatch: ' + JSON.stringify(b1fromSub).slice(0, 500))
    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreFile), 'perdir restore-save failed')
    const restoreJson = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))
    const restoredBuiltins = restoreJson.views.filter(v =>
      v.builtin && v.builtin.surface === 'code-sessions')

    check(restoredBuiltins.length === 2 &&
      restoredBuiltins.some(v => v.builtin.dir === realWork) &&
      restoredBuiltins.some(v => v.builtin.dir === realSub),
      'perdir restore dirs missing: ' + JSON.stringify(restoredBuiltins).slice(0, 600))
    await closeService(svc)
    svc = null
    svc = await openService(work, [ '--opencode-fixture', fixture ], {
      role: 'command', contextId: 'ctx-perdir', restoreFile,
    })
    const after = await svc.request('view')

    check(after.ok === true &&
      after.view.views.filter(v => v.builtin &&
        v.builtin.surface === 'code-sessions').length === 2 &&
      after.view.views.some(v => v.id === b1.view_id &&
        v.current_dir === realWork && v.builtin.dir === realWork) &&
      after.view.views.some(v => v.id === b2.view_id &&
        v.current_dir === realSub && v.builtin.dir === realSub),
      'perdir restored views mismatch: ' +
      JSON.stringify(after.view.views.filter(v => v.builtin)).slice(0, 600))
    const reopened = await svc.request('builtin', {
      surface: 'code-sessions', action: 'open', dir: realWork,
    })

    check(reopened.ok === true && reopened.created === false &&
      reopened.reused === true && reopened.view_id === b1.view_id,
      'perdir restored reuse mismatch: ' + JSON.stringify(reopened).slice(0, 500))
    await closeService(svc)
    console.log('code-session-check: PASS per-dir Code Sessions open/reuse/second-dir/restore')
  }
  finally {
    await closeService(svc)
  }
}

async function main() {
  const tempRoot = Fs.mkdtempSync(Path.join(Os.tmpdir(), 'trich-code-session-'))

  try {
    await testFixtureCreate(tempRoot)
    await testPerDirCodeSessions(tempRoot)
    await testFixtureAdoptExisting(tempRoot)
    await testFixtureDelete(tempRoot)
    await testValidationAndErrors(tempRoot)
    await testUnavailableAndReadOnly(tempRoot)
    await testMockHttp(tempRoot)
    console.log('code-session-check: PASS all M6-T1 code-session create checks')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('code-session-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
