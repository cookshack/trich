#!/usr/bin/env node

// M6-T4 Code external-stream row cursor/selection + activation checks.
// Covers fixture main+subagent row navigation/selection, deterministic clamp,
// exact-line diff-row open-file activation, permission/question/tool-error
// focus fallback, no_row_action, unknown row/session, read-only/stale base_seq
// no mutation, live SSE updates preserving selection by row_id or clamping,
// canonical .state/.frame stability, no duplicate views/actions, and token
// non-leak.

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

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

async function openService(work, adapterArgs, opts = {}) {
  const role = opts.role || 'edit'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...adapterArgs,
    '--context-id', opts.contextId || 'ctx-code-row',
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
  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('code-row'),
    'hello missing code-row capability')
  return { s, request, hello }
}

function findView(view, sessionId) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId) || null
}

function findRow(view, sessionId, rowId) {
  const v = findView(view, sessionId)

  check(v != null, 'view missing for ' + sessionId)
  const row = v.rows.find(r => r.id === rowId)

  check(row != null, 'row missing for ' + sessionId + '/' + rowId)
  return { view: v, row, index: v.rows.indexOf(row) }
}

async function closeService(svc) {
  await svc.s.close().catch(() => {})
  if (svc.s.exited == null) {
    svc.s.child.kill('SIGKILL')
    await svc.s.exitPromise.catch(() => {})
  }
}

const MULTI_HUNK_DIFF = [
  '@@ -3,2 +5,3 @@',
  '-oldA',
  '+newA',
  '+newB',
  ' ctx',
  '@@ -20 +25 @@',
  '-oldC',
  '+newC',
].join('\n')

function fixtureEvents() {
  return [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: {
      sessionID: 'ses_main', title: 'Fix parser', agent: 'build',
    } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_diff',
      name: 'edit', input: { filePath: 'parser.go' },
    } },
    { type: 'session.tool.success', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_diff',
      name: 'edit', content: [ { type: 'text', text: 'Updated parser.go' } ],
      metadata: { filePath: 'parser.go', diff: MULTI_HUNK_DIFF },
    } },
    { type: 'permission.asked', data: {
      id: 'perm_main', sessionID: 'ses_main', action: 'edit',
      resources: [ 'parser.go' ],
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

async function testFixtureRows(tempRoot) {
  const work = Path.join(tempRoot, 'fixture-work')
  const fixture = Path.join(tempRoot, 'fixture.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n', 'utf8')
  writeFixture(fixture, fixtureEvents())
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    contextId: 'ctx-code-row-fixture',
  })

  try {
    let r = await svc.request('view')
    let view = r.view
    let seq = r.seq
    const mainView = findView(view, 'ses_main')
    const subView = findView(view, 'ses_sub')

    check(mainView && subView, 'fixture main/sub views missing')
    check(mainView.rows.length === 13 && subView.rows.length === 5,
      'fixture row counts mismatch: main=' + mainView.rows.length +
      ' sub=' + subView.rows.length + ' rows=' +
      JSON.stringify(mainView.rows.map(x => x.id)))
    check(mainView.rows[ 0 ].id === 'part:call_diff' &&
      mainView.rows[ 1 ].id === 'part:call_diff:diff:0' &&
      mainView.rows[ 8 ].id === 'part:call_diff:diff:7' &&
      mainView.rows[ 9 ].id === 'part:call_diff:out' &&
      mainView.rows[ 10 ].id === 'permission:perm_main' &&
      mainView.rows[ 11 ].id === 'question:form_main' &&
      mainView.rows[ 12 ].id === 'status',
      'fixture main row ids mismatch')
    const subErrIndex = subView.rows.findIndex(x => x.id === 'part:call_sub_err:tool-error')

    check(subErrIndex >= 0, 'fixture sub tool-error row missing')
    check(mainView.cursor.kind === 'row' && mainView.cursor.row === 0 &&
      mainView.cursor.row_id === 'part:call_diff' &&
      mainView.selection.kind === 'row' && mainView.selection.row === 0 &&
      mainView.selection.row_id === 'part:call_diff' &&
      Array.isArray(mainView.selection.items) &&
      mainView.selection.items[ 0 ] === 'part:call_diff',
      'fixture initial cursor/selection mismatch: ' +
      JSON.stringify({ cursor: mainView.cursor, selection: mainView.selection }))
    check(new Set(mainView.rows.map(x => x.id)).size === mainView.rows.length,
      'duplicate main row ids')

    const baseState = await svc.request('state')
    const baseKeys = Object.keys(view).sort().join(',')

    // Default action is move; delta clamps deterministically.
    r = await svc.request({ v: 1, id: 'row-move-default', op: 'code-row',
      base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.action === 'move' &&
      r.view_id === mainView.id && r.session === 'ses_main' &&
      r.row === 1 && r.row_id === 'part:call_diff:diff:0' &&
      r.view.layout.focus === mainView.id,
      'default move mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-move-delta', op: 'code-row',
      action: 'move', delta: 2, session: 'ses_main', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.row === 3 &&
      r.row_id === 'part:call_diff:diff:2',
      'move delta mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-move-up', op: 'code-row',
      action: 'move', delta: -1, base_seq: seq })
    check(r.ok === true && r.row === 2 && r.row_id === 'part:call_diff:diff:1',
      'move delta -1 mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-move-low-clamp', op: 'code-row',
      action: 'move', delta: -100, base_seq: seq })
    check(r.ok === true && r.row === 0 && r.row_id === 'part:call_diff',
      'move lower clamp mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-move-high-clamp', op: 'code-row',
      action: 'move', delta: 100, base_seq: seq })
    check(r.ok === true && r.row === mainView.rows.length - 1 &&
      r.row_id === 'status', 'move upper clamp mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-move-index', op: 'code-row',
      action: 'move', index: 4, base_seq: seq })
    check(r.ok === true && r.row === 4 && r.row_id === 'part:call_diff:diff:3',
      'move index mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq

    // Select by row_id/index, clamp out-of-range index.
    r = await svc.request({ v: 1, id: 'row-select-id', op: 'code-row',
      action: 'select', row_id: 'part:call_diff:diff:7', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.action === 'select' &&
      r.row === 8 && r.row_id === 'part:call_diff:diff:7',
      'select row_id mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    const selectedView = findView(r.view, 'ses_main')

    check(selectedView.cursor.kind === 'row' && selectedView.cursor.row === 8 &&
      selectedView.cursor.row_id === 'part:call_diff:diff:7' &&
      selectedView.selection.kind === 'row' && selectedView.selection.row === 8 &&
      selectedView.selection.row_id === 'part:call_diff:diff:7',
      'selection surface cursor mismatch: ' +
      JSON.stringify({ cursor: selectedView.cursor, selection: selectedView.selection }))
    r = await svc.request({ v: 1, id: 'row-select-index', op: 'code-row',
      action: 'select', index: 10, base_seq: seq })
    check(r.ok === true && r.row === 10 && r.row_id === 'permission:perm_main',
      'select index mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-select-clamp', op: 'code-row',
      action: 'select', index: 999, base_seq: seq })
    check(r.ok === true && r.row === mainView.rows.length - 1 &&
      r.row_id === 'status', 'select clamp mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq

    // Focused Code view resolution: focus subagent, op without session/view uses it.
    r = await svc.request({ v: 1, id: 'row-focus-sub', op: 'focus',
      session: 'ses_sub', base_seq: seq })
    check(r.ok === true && r.focus === subView.id, 'focus sub failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-sub-move', op: 'code-row',
      action: 'select', index: subErrIndex, base_seq: seq })
    check(r.ok === true && r.view_id === subView.id && r.session === 'ses_sub' &&
      r.row === subErrIndex && r.row_id === 'part:call_sub_err:tool-error',
      'focused sub select mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    // Explicit session/view overrides focus for main.
    r = await svc.request({ v: 1, id: 'row-main-via-view', op: 'code-row',
      action: 'select', view: mainView.id, index: 8, base_seq: seq })
    check(r.ok === true && r.view_id === mainView.id && r.session === 'ses_main' &&
      r.row === 8 && r.row_id === 'part:call_diff:diff:7' &&
      r.focus === subView.id, 'view target select mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq

    // Selection/move/focus Code ops keep canonical .state/.frame unchanged.
    const preOpenState = await svc.request('state')

    check(preOpenState.state === baseState.state &&
      preOpenState.frame === baseState.frame,
      'selection/focus Code ops changed canonical .state/.frame')

    // Activate diff row opens exact computed new-file line (25 -> 0-based 24).
    r = await svc.request({ v: 1, id: 'row-activate-diff', op: 'code-row',
      action: 'activate', session: 'ses_main', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.action === 'activate' &&
      r.row_action === 'open-file' && r.path === 'parser.go' &&
      r.line === 25 && r.col === 1 && r.row === 8 &&
      r.row_id === 'part:call_diff:diff:7' && r.view_id === mainView.id &&
      r.session === 'ses_main' && r.point && r.point.line === 24 &&
      r.point.col === 0 && r.opened_view_id &&
      r.focus === r.opened_view_id &&
      r.view.layout.focus === r.opened_view_id,
      'activate diff open-file mismatch: ' + JSON.stringify(r).slice(0, 600))
    seq = r.seq
    const parserEditable = r.view.views.filter(v => v.kind === 'editable' &&
      v.buffer && v.buffer.name === 'parser.go')

    check(parserEditable.length === 1 &&
      parserEditable[ 0 ].id === r.opened_view_id &&
      parserEditable[ 0 ].point.line === 24 &&
      parserEditable[ 0 ].buffer.text.split('\n')[ 24 ] === 'line 25',
      'activated file view/point mismatch: ' +
      JSON.stringify(parserEditable).slice(0, 500))
    // Opening the same diff row again must reuse the editable view (no duplicate).
    r = await svc.request({ v: 1, id: 'row-activate-diff-again', op: 'code-row',
      action: 'activate', session: 'ses_main', row_id: 'part:call_diff:diff:7',
      base_seq: seq })
    const parserEditable2 = r.view.views.filter(v => v.kind === 'editable' &&
      v.buffer && v.buffer.name === 'parser.go')

    check(r.ok === true && r.seq === seq + 1 &&
      parserEditable2.length === 1 && parserEditable2[ 0 ].id === r.opened_view_id &&
      r.view.views.filter(v => v.kind === 'external-stream').length === 2,
      'duplicate view on re-activate: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    const mainAfterOpen = findView(r.view, 'ses_main')

    check(mainAfterOpen.rows.length === mainView.rows.length &&
      new Set(mainAfterOpen.rows.map(x => x.id)).size === mainAfterOpen.rows.length &&
      mainAfterOpen.actions.length === mainView.actions.length,
      'duplicate rows/actions after activate')
    // Explicit row_id activate without prior select works.
    r = await svc.request({ v: 1, id: 'row-activate-iddiff', op: 'code-row',
      action: 'activate', session: 'ses_main',
      row_id: 'part:call_diff:diff:3', base_seq: seq })
    check(r.ok === true && r.row === 4 && r.path === 'parser.go' &&
      r.line === 6 && r.point.line === 5 &&
      r.view.layout.focus === parserEditable[ 0 ].id,
      'activate row_id diff line mismatch: ' + JSON.stringify(r).slice(0, 500))
    seq = r.seq

    // Permission/question rows focus owning view without adapter calls.
    for (const [ id, rowId, rowIndex ] of [
      [ 'row-activate-perm', 'permission:perm_main', 10 ],
      [ 'row-activate-question', 'question:form_main', 11 ],
    ]) {
      r = await svc.request({ v: 1, id, op: 'code-row',
        action: 'select', session: 'ses_main', row_id: rowId, base_seq: seq })
      check(r.ok === true && r.row === rowIndex && r.row_id === rowId,
        id + ' select mismatch')
      seq = r.seq
      r = await svc.request({ v: 1, id: id + '-act', op: 'code-row',
        action: 'activate', session: 'ses_main', base_seq: seq })
      check(r.ok === true && r.seq === seq + 1 && r.action === 'activate' &&
        r.row_action === 'focus' && r.view_id === mainView.id &&
        r.session === 'ses_main' && r.row === rowIndex && r.row_id === rowId &&
        r.focus === mainView.id && r.view.layout.focus === mainView.id,
        id + ' activate focus mismatch: ' + JSON.stringify(r).slice(0, 500))
      const mv = findView(r.view, 'ses_main')

      check(mv.external.permissions.length === 1 &&
        mv.external.questions.length === 1 &&
        mv.rows.some(x => x.id === rowId),
        id + ' adapter action unexpectedly applied')
      seq = r.seq
    }

    // Tool-error focus action on subagent focuses sub view.
    r = await svc.request({ v: 1, id: 'row-activate-sub-err', op: 'code-row',
      action: 'select', session: 'ses_sub', row_id: 'part:call_sub_err:tool-error',
      base_seq: seq })
    check(r.ok === true && r.row === subErrIndex, 'sub tool-error select mismatch')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'row-activate-sub-focus', op: 'code-row',
      action: 'activate', session: 'ses_sub', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.row_action === 'focus' &&
      r.focus === subView.id && r.view.layout.focus === subView.id &&
      r.view_id === subView.id && r.row_id === 'part:call_sub_err:tool-error',
      'tool-error focus activation mismatch: ' + JSON.stringify(r).slice(0, 500))
    seq = r.seq

    // Row with no action -> structured no_row_action, no seq/view/canonical mutation.
    r = await svc.request({ v: 1, id: 'row-select-status', op: 'code-row',
      action: 'select', session: 'ses_main', row_id: 'status', base_seq: seq })
    check(r.ok === true && r.row === mainView.rows.length - 1, 'status select mismatch')
    seq = r.seq
    const beforeNoAction = await svc.request('view')
    const beforeNoActionState = await svc.request('state')

    r = await svc.request({ v: 1, id: 'row-activate-noaction', op: 'code-row',
      action: 'activate', session: 'ses_main', base_seq: seq })
    check(r.ok === false && r.code === 'no_row_action' && r.seq === seq &&
      r.row_id === 'status' && r.view == null,
      'no_row_action mismatch: ' + JSON.stringify(r).slice(0, 500))
    const afterNoAction = await svc.request('view')
    const afterNoActionState = await svc.request('state')

    check(afterNoAction.seq === seq &&
      findView(afterNoAction.view, 'ses_main').selection.row_id === 'status' &&
      afterNoActionState.state === beforeNoActionState.state &&
      afterNoActionState.frame === beforeNoActionState.frame,
      'no_row_action mutated state')

    // Unknown row/session/action and invalid index errors do not mutate.
    for (const [ id, fields, code ] of [
      [ 'row-bad-id', { action: 'select', session: 'ses_main', row_id: 'missing-row' }, 'row_not_found' ],
      [ 'row-bad-act-id', { action: 'activate', session: 'ses_main', row_id: 'missing-row' }, 'row_not_found' ],
      [ 'row-bad-session', { action: 'move', session: 'ses_missing' }, 'session_not_found' ],
      [ 'row-bad-view', { action: 'move', view: 'view-999' }, 'view_not_found' ],
      [ 'row-bad-action', { action: 'bogus' }, 'invalid_request' ],
      [ 'row-bad-index', { action: 'select', index: -1 }, 'invalid_request' ],
      [ 'row-bad-delta', { action: 'move', delta: 'x' }, 'invalid_request' ],
      [ 'row-select-empty', { action: 'select' }, 'invalid_request' ],
    ]) {
      const before = await svc.request('view')
      const er = await svc.request({ v: 1, id, op: 'code-row',
        ...fields, base_seq: before.seq })

      check(er.ok === false && er.code === code && er.seq === before.seq &&
        er.view == null, id + ' error mismatch: ' + JSON.stringify(er).slice(0, 300))
      const after = await svc.request('view')

      check(after.seq === before.seq &&
        findView(after.view, 'ses_main').selection.row_id === 'status' &&
        after.view.layout.focus === before.view.layout.focus,
        id + ' mutated state on error')
    }

    // Stale base_seq conflict no mutation.
    const beforeStale = await svc.request('view')
    const staleBase = beforeStale.seq - 1
    const sr = await svc.request({ v: 1, id: 'row-stale', op: 'code-row',
      action: 'move', delta: 1, base_seq: staleBase })

    check(sr.ok === false && sr.code === 'conflict' &&
      sr.seq === beforeStale.seq && sr.current_seq === beforeStale.seq &&
      sr.base_seq === staleBase && sr.view &&
      findView(sr.view, 'ses_main').selection.row_id === 'status',
      'stale base_seq mismatch: ' + JSON.stringify(sr).slice(0, 400))
    const beforeBadSeq = await svc.request('view')
    const bs = await svc.request({ v: 1, id: 'row-bad-seq', op: 'code-row',
      action: 'move', base_seq: -1 })

    check(bs.ok === false && bs.code === 'invalid_base_seq' &&
      bs.seq === beforeBadSeq.seq, 'invalid base_seq mismatch')

    // View JSON key set remains stable (additive/backward-compatible).
    const finalState = await svc.request('state')

    check(Object.keys(finalState.view).sort().join(',') === baseKeys,
      'view JSON keys changed (must stay additive)')
    console.log('code-row-check: PASS fixture rows/move/select/activate/clamp/errors/focus/state')
  }
  finally {
    await closeService(svc)
  }
}

async function testReadOnly(tempRoot) {
  const work = Path.join(tempRoot, 'ro-work')
  const fixture = Path.join(tempRoot, 'ro.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, fixtureEvents())
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    role: 'read-only', contextId: 'ctx-code-row-ro',
  })

  try {
    const before = await svc.request('view')
    const beforeState = await svc.request('state')
    const mainView = findView(before.view, 'ses_main')

    check(mainView.selection.kind === 'row' && mainView.selection.row_id === 'part:call_diff',
      'read-only view selection missing')
    for (const [ id, fields ] of [
      [ 'ro-move', { action: 'move', delta: 1 } ],
      [ 'ro-select', { action: 'select', index: 4 } ],
      [ 'ro-activate', { action: 'activate' } ],
    ]) {
      const r = await svc.request({ v: 1, id, op: 'code-row',
        session: 'ses_main', ...fields, base_seq: before.seq })

      check(r.ok === false && r.code === 'capability_denied' &&
        r.role === 'read-only' && r.op === 'code-row' && r.seq === before.seq,
        id + ' read-only denial mismatch: ' + JSON.stringify(r).slice(0, 400))
    }
    const after = await svc.request('view')
    const afterState = await svc.request('state')

    check(after.seq === before.seq &&
      findView(after.view, 'ses_main').selection.row_id === 'part:call_diff' &&
      afterState.state === beforeState.state &&
      afterState.frame === beforeState.frame,
      'read-only code-row mutated state')
    console.log('code-row-check: PASS read-only denied (selection readable, no mutation)')
  }
  finally {
    await closeService(svc)
  }
}

/* ------------------------------------------------------------------------- */
/* Mock opencode v2 HTTP/SSE adapter for live-stream selection updates        */

function startMockOpenCode(expectedAuth, work, sessions) {
  const sockets = new Set()
  let sseRes = null
  let sseConnected = false
  const server = Http.createServer((req, res) => {
    const auth = req.headers.authorization || ''
    const url = new URL(req.url, 'http://127.0.0.1')

    req.resume()
    req.on('end', () => {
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
      if (req.method === 'GET' && p === '/api/session/ses_live') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: sessions[ 0 ] }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') &&
          (p.endsWith('/message') || p.endsWith('/permission') ||
           p.endsWith('/form') || p.endsWith('/question'))) {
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

async function testLiveSelection(tempRoot) {
  const work = Path.join(tempRoot, 'live-work')
  const password = 'code-row-mock-secret'
  const expectedAuth = 'Basic ' + Buffer.from('opencode:' + password).toString('base64')

  Fs.mkdirSync(work, { recursive: true })
  const sessions = [
    { id: 'ses_live', title: 'Live Main', agent: 'build',
      location: { directory: work }, time: { created: 1 } },
  ]
  const mock = startMockOpenCode(expectedAuth, work, sessions)
  const port = await mock.ready
  const svc = await openService(work, [
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'CODE_ROW_MOCK_AUTH',
  ], {
    contextId: 'ctx-code-row-live',
    env: { CODE_ROW_MOCK_AUTH: 'opencode:' + password },
  })

  try {
    await waitUntil(() => mock.sseConnected, 'mock SSE connected', 3000, 10)
    mock.broadcast({
      type: 'session.created',
      data: { sessionID: 'ses_live', title: 'Live Main', agent: 'build' },
    })
    await waitUntil(async () => {
      const r = await svc.request('view')

      return findView(r.view, 'ses_live') ? true : false
    }, 'mock session view discovered', 3000, 10)

    // Give the live view a stable content row before status.
    mock.broadcast({
      type: 'session.inbox.enqueued',
      data: { sessionID: 'ses_live', inboxID: 'inbox_live',
              item: { type: 'user', payload: { text: 'hello live' } } },
    })
    mock.broadcast({
      type: 'session.inbox.delivered',
      data: { sessionID: 'ses_live', inboxID: 'inbox_live' },
    })
    const viewBase = await waitUntil(async () => {
      const rv = await svc.request('view')
      const v = findView(rv.view, 'ses_live')

      return v.rows.length === 3 &&
        v.rows[ 0 ].id === 'part:inbox_live' ? rv : null
    }, 'live content row', 4000, 10)
    let r = viewBase
    let liveView = findView(r.view, 'ses_live')
    let seq = r.seq

    check(liveView.rows.map(x => x.id).join(',') === 'part:inbox_live,part:inbox_live:meta,status',
      'live initial rows mismatch: ' + JSON.stringify(liveView.rows.map(x => x.id)))
    // Select last row (status).
    r = await svc.request({ v: 1, id: 'live-select-status', op: 'code-row',
      action: 'select', session: 'ses_live', row_id: 'status', base_seq: seq })
    check(r.ok === true && r.row === 2 && r.row_id === 'status',
      'live status select mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq

    // Live permission row appears before status: selection follows row_id.
    mock.broadcast({
      type: 'permission.v2.asked',
      data: { id: 'perm_live', sessionID: 'ses_live', action: 'edit',
              resources: [ 'parser.go' ] },
    })
    const viewWithPerm = await waitUntil(async () => {
      const rv = await svc.request('view')
      const v = findView(rv.view, 'ses_live')

      return v.rows.length === 4 &&
        v.rows.some(x => x.id === 'permission:perm_live') ? rv : null
    }, 'live permission row', 4000, 10)
    liveView = findView(viewWithPerm.view, 'ses_live')
    check(liveView.rows.map(x => x.id).join(',') === 'part:inbox_live,part:inbox_live:meta,permission:perm_live,status',
      'live permission row order mismatch: ' + JSON.stringify(liveView.rows.map(x => x.id)))
    check(liveView.cursor.row === 3 && liveView.cursor.row_id === 'status' &&
      liveView.selection.row === 3 && liveView.selection.row_id === 'status',
      'live selection not preserved by row_id: ' +
      JSON.stringify({ cursor: liveView.cursor, selection: liveView.selection }))

    // Live permission removal before status: selection still follows row_id.
    mock.broadcast({
      type: 'permission.replied',
      data: { sessionID: 'ses_live', id: 'perm_live', requestID: 'perm_live',
              decision: 'once' },
    })
    const viewNoPerm = await waitUntil(async () => {
      const rv = await svc.request('view')
      const v = findView(rv.view, 'ses_live')

      return v.rows.length === 3 ? rv : null
    }, 'live permission removed', 4000, 10)
    liveView = findView(viewNoPerm.view, 'ses_live')
    seq = viewNoPerm.seq
    check(liveView.rows.map(x => x.id).join(',') === 'part:inbox_live,part:inbox_live:meta,status' &&
      liveView.selection.row === 2 &&
      liveView.selection.row_id === 'status' &&
      liveView.cursor.row === 2 && liveView.cursor.row_id === 'status',
      'live selection after removal mismatch: ' +
      JSON.stringify({ cursor: liveView.cursor, selection: liveView.selection }))

    // Select permission row, then live-remove it: selection clamps deterministically.
    mock.broadcast({
      type: 'permission.v2.asked',
      data: { id: 'perm_clamp', sessionID: 'ses_live', action: 'bash',
              resources: [ 'go test' ] },
    })
    const viewClamp = await waitUntil(async () => {
      const rv = await svc.request('view')
      const v = findView(rv.view, 'ses_live')

      return v.rows.length === 4 &&
        v.rows.some(x => x.id === 'permission:perm_clamp') ? rv : null
    }, 'live permission for clamp', 4000, 10)

    seq = viewClamp.seq
    r = await svc.request({ v: 1, id: 'live-select-perm', op: 'code-row',
      action: 'select', session: 'ses_live', row_id: 'permission:perm_clamp',
      base_seq: seq })
    check(r.ok === true && r.row === 2 && r.row_id === 'permission:perm_clamp',
      'live perm select mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    mock.broadcast({
      type: 'permission.replied',
      data: { sessionID: 'ses_live', id: 'perm_clamp', requestID: 'perm_clamp',
              decision: 'reject' },
    })
    const viewClamped = await waitUntil(async () => {
      const rv = await svc.request('view')
      const v = findView(rv.view, 'ses_live')

      return v.rows.length === 3 ? rv : null
    }, 'live permission removed for clamp', 4000, 10)
    liveView = findView(viewClamped.view, 'ses_live')
    check(liveView.rows.map(x => x.id).join(',') === 'part:inbox_live,part:inbox_live:meta,status' &&
      liveView.selection.kind === 'row' &&
      liveView.selection.row === 2 &&
      liveView.selection.row_id === 'status' &&
      liveView.cursor.row === 2 && liveView.cursor.row_id === 'status',
      'live selection clamp mismatch: ' +
      JSON.stringify({ cursor: liveView.cursor, selection: liveView.selection,
                       rows: liveView.rows.map(x => x.id) }))

    // Live move/activate still work on the live session; no token leak.
    seq = viewClamped.seq
    r = await svc.request({ v: 1, id: 'live-move', op: 'code-row',
      action: 'move', delta: -1, session: 'ses_live', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
      r.row === 1 && r.row_id === 'part:inbox_live:meta',
      'live move mismatch: ' + JSON.stringify(r).slice(0, 400))
    const state = await svc.request('state')
    const raw = svc.s.allRaw.join('\n')

    check(svc.s.stderr.includes(password) === false &&
      raw.includes(password) === false &&
      state.state.includes(password) === false &&
      state.frame.includes(password) === false &&
      JSON.stringify(state.view).includes(password) === false,
      'mock secret leaked into service output/state')
    console.log('code-row-check: PASS live stream selection preserve/clamp + token non-leak')
  }
  finally {
    await svc.s.close().catch(() => {})
    if (svc.s.exited == null) {
      svc.s.child.kill('SIGKILL')
      await svc.s.exitPromise.catch(() => {})
    }
    await mock.close()
  }
}

async function main() {
  const tempRoot = Fs.mkdtempSync(Path.join(Os.tmpdir(), 'trich-code-row-'))

  try {
    await testFixtureRows(tempRoot)
    await testReadOnly(tempRoot)
    await testLiveSelection(tempRoot)
    console.log('code-row-check: PASS all M6-T4 Code row selection/activation checks')
  }
  finally {
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('code-row-check: FAIL ' + (err && err.stack || err))
  Process.exit(1)
})
