#!/usr/bin/env node

// M5-T2 Code attention + diff UX + open-file create checks.
// Covers deterministic domain.attention order/fields (permission/question/
// tool-error/reattach error, main+subagent), attention op list/next/prev/focus
// with wrap/no_attention/read-only/stale base_seq, multi-hunk diff line
// mapping/row actions/stats, tool-error rows/actions/attention, open-file
// create new/existing/conflict/escape/dir semantics, canonical state/frame
// stability for Code ops, and fixture + mock opencode v2 HTTP/SSE paths.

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
  Fs.writeFileSync(path,
    events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

async function openService(work, adapterArgs, opts = {}) {
  const role = opts.role || 'edit'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...adapterArgs,
    '--context-id', opts.contextId || 'ctx-code-ux',
    '--role', role,
  ]

  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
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
  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('attention'),
    'hello missing attention capability')
  return { s, request, hello }
}

const MULTI_HUNK_DIFF = [
  '@@ -1,3 +1,3 @@',
  ' contextA',
  '-old1',
  '+new1',
  ' contextB',
  '@@ -10,2 +12,4 @@',
  '-old2',
  '+new2a',
  '+new2b',
  ' contextC',
].join('\n')

function customFixtureEvents() {
  return [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: { sessionID: 'ses_main', title: 'Fix parser', agent: 'build' } },
    { type: 'permission.asked', data: { id: 'perm_main_1', sessionID: 'ses_main', action: 'edit', resources: [ 'parser.go' ] } },
    { type: 'permission.asked', data: { id: 'perm_main_2', sessionID: 'ses_main', action: 'bash', resources: [ 'go test' ] } },
    { type: 'form.created', data: { sessionID: 'ses_main', form: { id: 'form_main_1', title: 'Choose scope', fields: [] } } },
    { type: 'form.created', data: { sessionID: 'ses_main', form: { id: 'form_main_2', title: 'Pick file', fields: [] } } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_err', name: 'edit',
      input: { filePath: 'parser.go' },
    } },
    { type: 'session.tool.failed', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_err', name: 'edit',
      content: [ { type: 'text', text: 'partial output' } ],
      error: { message: 'edit failed on parser' },
    } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_diff', name: 'edit',
      input: { filePath: 'parser.go' },
    } },
    { type: 'session.tool.success', data: {
      sessionID: 'ses_main', assistantMessageID: 'msg_main', id: 'call_diff', name: 'edit',
      content: [ { type: 'text', text: 'Updated parser.go' } ],
      metadata: { filePath: 'parser.go', diff: MULTI_HUNK_DIFF },
    } },
    { type: 'session.created', data: { sessionID: 'ses_sub', parentID: 'ses_main', title: 'scan tests', agent: 'explore' } },
    { type: 'session.tool.called', data: {
      sessionID: 'ses_sub', assistantMessageID: 'msg_sub', id: 'call_sub_err', name: 'bash',
      input: { command: 'ls' },
    } },
    { type: 'session.tool.failed', data: {
      sessionID: 'ses_sub', assistantMessageID: 'msg_sub', id: 'call_sub_err', name: 'bash',
      content: [ { type: 'text', text: 'exit 1' } ],
      error: { message: 'command failed' },
    } },
    { type: 'session.execution.failed', data: { sessionID: 'ses_main', error: { message: 'session failed' } } },
    { type: 'session.execution.failed', data: { sessionID: 'ses_sub', error: { message: 'sub failed' } } },
  ]
}

function findView(view, sessionId) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId)
}

function findAttentionOp(r, id) {
  check(r.ok === true, 'attention ' + id + ' failed: ' + JSON.stringify(r).slice(0, 300))
  check(r.action === id, 'attention action echo mismatch: ' + JSON.stringify(r).slice(0, 200))
  return r
}

async function testFixtureAttention(tempRoot) {
  const work = Path.join(tempRoot, 'fixture-work')
  const fixture = Path.join(tempRoot, 'fixture.events.jsonl')

  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'existing.txt'), 'old\n', 'utf8')
  writeFixture(fixture, customFixtureEvents())
  const svc = await openService(work, [ '--opencode-fixture', fixture ], { contextId: 'ctx-code-ux' })

  try {
    let r = await svc.request('view')
    let view = r.view
    let seq = r.seq
    const mainView = findView(view, 'ses_main')
    const subView = findView(view, 'ses_sub')

    check(mainView && subView, 'fixture main/sub views missing')
    check(mainView.surface === 'code-session' && subView.surface === 'code-subagent',
      'surface kinds mismatch')
    check(view.domain.attention.length === 8,
      'initial attention total mismatch: ' + JSON.stringify(view.domain.attention))

    const expected = [
      { kind: 'permission', id: 'perm_main_1', session: 'ses_main', view: mainView.id,
        action: 'edit', row_id: 'permission:perm_main_1', title: mainView.title },
      { kind: 'permission', id: 'perm_main_2', session: 'ses_main', view: mainView.id,
        action: 'bash', row_id: 'permission:perm_main_2', title: mainView.title },
      { kind: 'question', id: 'form_main_1', session: 'ses_main', view: mainView.id,
        row_id: 'question:form_main_1', title: mainView.title },
      { kind: 'question', id: 'form_main_2', session: 'ses_main', view: mainView.id,
        row_id: 'question:form_main_2', title: mainView.title },
      { kind: 'tool-error', id: 'tool:call_err', session: 'ses_main', view: mainView.id,
        action: 'open-file', message: 'edit failed on parser', title: 'edit',
        row_id: 'part:call_err' },
      { kind: 'error', id: 'reattach:ses_main', session: 'ses_main', view: mainView.id,
        action: 'reattach', message: 'session failed', row_id: 'part:error:ses_main',
        title: mainView.title },
      { kind: 'tool-error', id: 'tool:call_sub_err', session: 'ses_sub', view: subView.id,
        action: 'focus', message: 'command failed', title: 'bash',
        row_id: 'part:call_sub_err' },
      { kind: 'error', id: 'reattach:ses_sub', session: 'ses_sub', view: subView.id,
        action: 'reattach', message: 'sub failed', row_id: 'part:error:ses_sub',
        title: subView.title },
    ]

    for (let i = 0; i < expected.length; i++) {
      const a = view.domain.attention[ i ]
      const e = expected[ i ]

      for (const k of Object.keys(e))
        check(a[ k ] === e[ k ],
          'attention[' + i + '].' + k + ' mismatch: got ' + JSON.stringify(a[ k ]) +
          ' want ' + JSON.stringify(e[ k ]) + ' item=' + JSON.stringify(a))
    }

    // Canonical .state/.frame baseline; Code ops below must not change them.
    const baseState = await svc.request('state')
    const baseKeys = Object.keys(view).sort().join(',')

    // Split the subagent into its own pane so attention focus must switch panes.
    r = await svc.request({ v: 1, id: 'split-sub', op: 'pane',
      action: 'split', orientation: 'vertical', session: 'ses_sub', base_seq: seq })
    const splitSubPane = r.pane
    check(r.ok === true && r.view.layout.active_pane === splitSubPane &&
      splitSubPane !== 'pane-0' &&
      r.view.layout.focus === subView.id,
      'split subagent pane failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // list is non-mutating: no seq bump, returns items + total.
    r = await svc.request({ v: 1, id: 'att-list', op: 'attention',
      action: 'list', base_seq: seq })
    const listed = findAttentionOp(r, 'list')

    check(listed.seq === seq && listed.total === 8 &&
      listed.attention.length === 8 &&
      listed.attention[ 4 ].id === 'tool:call_err' &&
      listed.attention[ 6 ].row_id === 'part:call_sub_err',
      'attention list mismatch: ' + JSON.stringify(listed).slice(0, 500))
    check(Object.keys(r.view || {}).length === 0, 'attention list should not mutate view')

    // prev with no cursor starts at last; next wraps last -> first.
    r = await svc.request({ v: 1, id: 'att-prev-0', op: 'attention',
      action: 'prev', base_seq: seq })
    let res = findAttentionOp(r, 'prev')

    check(res.index === 7 && res.total === 8 &&
      res.attention.id === 'reattach:ses_sub' &&
      res.view_id === subView.id && res.focus === subView.id &&
      res.view.layout.active_pane === splitSubPane && res.seq === seq + 1,
      'attention prev initial/last mismatch: ' + JSON.stringify(res).slice(0, 400))
    seq = res.seq
    const afterPrev = seq
    r = await svc.request({ v: 1, id: 'att-next-wrap', op: 'attention',
      action: 'next', base_seq: seq })
    res = findAttentionOp(r, 'next')
    check(res.index === 0 && res.attention.id === 'perm_main_1' &&
      res.view_id === mainView.id && res.focus === mainView.id &&
      res.view.layout.active_pane === 'pane-0' && res.seq === afterPrev + 1,
      'attention next wrap/owning-pane mismatch: ' + JSON.stringify(res).slice(0, 400))
    seq = res.seq

    // prev wraps back to last.
    r = await svc.request({ v: 1, id: 'att-prev-wrap', op: 'attention',
      action: 'prev', base_seq: seq })
    res = findAttentionOp(r, 'prev')
    check(res.index === 7 && res.attention.id === 'reattach:ses_sub' &&
      res.view.layout.active_pane === splitSubPane, 'attention prev wrap mismatch')
    seq = res.seq

    // next advances to index 0 after cycling through cursor 7.
    r = await svc.request({ v: 1, id: 'att-next-1', op: 'attention',
      action: 'next', base_seq: seq })
    res = findAttentionOp(r, 'next')
    check(res.index === 0 && res.attention.id === 'perm_main_1', 'attention next mismatch')
    seq = res.seq

    // focus index.
    r = await svc.request({ v: 1, id: 'att-focus-idx', op: 'attention',
      action: 'focus', index: 4, base_seq: seq })
    res = findAttentionOp(r, 'focus')
    check(res.index === 4 && res.attention.kind === 'tool-error' &&
      res.attention.id === 'tool:call_err' &&
      res.attention.action === 'open-file' &&
      res.view_id === mainView.id && res.focus === mainView.id &&
      res.view.layout.active_pane === 'pane-0',
      'attention focus index mismatch: ' + JSON.stringify(res).slice(0, 400))
    seq = res.seq

    // focus id exact match (attention id and row_id both accepted). The
    // protocol request id shares the "id" key, so a target id is sent as the
    // request id itself (or via the attention_id alias below).
    r = await svc.request({ v: 1, op: 'attention',
      action: 'focus', id: 'tool:call_sub_err', base_seq: seq })
    res = findAttentionOp(r, 'focus')
    check(res.index === 6 && res.view_id === subView.id &&
      res.view.layout.active_pane === splitSubPane, 'attention focus id mismatch')
    seq = res.seq
    r = await svc.request({ v: 1, id: 'att-focus-rowid', op: 'attention',
      action: 'focus', attention_id: 'permission:perm_main_2', base_seq: seq })
    res = findAttentionOp(r, 'focus')
    check(res.index === 1 && res.attention.id === 'perm_main_2', 'attention focus row_id mismatch')
    seq = res.seq

    // focus kind first match.
    r = await svc.request({ v: 1, id: 'att-focus-kind', op: 'attention',
      action: 'focus', kind: 'question', base_seq: seq })
    res = findAttentionOp(r, 'focus')
    check(res.index === 2 && res.attention.id === 'form_main_1', 'attention focus kind mismatch')
    seq = res.seq
    r = await svc.request({ v: 1, id: 'att-focus-default', op: 'attention',
      base_seq: seq })
    res = findAttentionOp(r, 'next')
    check(res.action === 'next' && res.index === 3 &&
      res.attention.id === 'form_main_2', 'attention default next mismatch')
    seq = res.seq

    // Structured errors do not mutate seq/focus.
    for (const [ id, fields, code ] of [
      [ 'att-bad-action', { action: 'bogus' }, 'invalid_request' ],
      [ 'att-bad-index', { action: 'focus', index: -1 }, 'invalid_request' ],
      [ 'att-bad-idx-range', { action: 'focus', index: 99 }, 'attention_not_found' ],
      [ 'att-bad-id', { action: 'focus', attention_id: 'perm_missing' }, 'attention_not_found' ],
      [ 'att-bad-kind', { action: 'focus', kind: 'nope' }, 'attention_not_found' ],
    ]) {
      const before = await svc.request('view')
      const er = await svc.request({ v: 1, id, op: 'attention', ...fields, base_seq: before.seq })

      check(er.ok === false && er.code === code && er.seq === before.seq &&
        er.view == null, id + ' error mismatch: ' + JSON.stringify(er).slice(0, 300))
      const after = await svc.request('view')

      check(after.seq === before.seq && after.view.layout.focus === before.view.layout.focus,
        id + ' mutated state on error')
    }

    // Stale base_seq no-op for mutating and list attention forms.
    const beforeStale = await svc.request('view')
    const staleBase = beforeStale.seq - 1
    for (const [ id, fields ] of [
      [ 'att-stale-next', { action: 'next' } ],
      [ 'att-stale-list', { action: 'list' } ],
    ]) {
      const sr = await svc.request({ v: 1, id, op: 'attention', ...fields, base_seq: staleBase })

      check(sr.ok === false && sr.code === 'conflict' &&
        sr.seq === beforeStale.seq && sr.current_seq === beforeStale.seq &&
        sr.base_seq === staleBase && sr.view && sr.view.layout.focus === beforeStale.view.layout.focus,
        id + ' stale base_seq mismatch: ' + JSON.stringify(sr).slice(0, 300))
    }
    seq = beforeStale.seq

    // Canonical state/frame bytes unchanged by pane split + attention ops.
    const stateAfter = await svc.request('state')

    check(stateAfter.state === baseState.state && stateAfter.frame === baseState.frame,
      'Code ops changed canonical .state/.frame')
    check(Object.keys(stateAfter.view).sort().join(',') === baseKeys,
      'view JSON keys changed (must stay additive/backward-compatible)')

    // Diff UX: multi-hunk line mapping, stats, row actions, tool-error rows.
    view = stateAfter.view
    const mainNow = findView(view, 'ses_main')
    const subNow = findView(view, 'ses_sub')
    const diffPart = mainNow.external.parts.find(p => p.type === 'tool' && p.id === 'call_diff')

    check(diffPart && diffPart.path === 'parser.go' && diffPart.line === 1 &&
      diffPart.additions === 3 && diffPart.deletions === 2 && diffPart.hunks === 2,
      'diff stats/path/line mismatch: ' + JSON.stringify(diffPart).slice(0, 500))
    const wantKinds = [ 'context', 'context', 'del', 'add', 'context',
      'context', 'del', 'add', 'add', 'context' ]
    const wantLines = [ undefined, 1, 2, 2, 3, undefined, 12, 12, 13, 14 ]

    check(diffPart.diff.length === wantKinds.length,
      'diff line count mismatch: ' + JSON.stringify(diffPart.diff))
    for (let i = 0; i < wantKinds.length; i++) {
      check(diffPart.diff[ i ].kind === wantKinds[ i ] &&
        diffPart.diff[ i ].line === wantLines[ i ],
        'diff[' + i + '] mapping mismatch: ' + JSON.stringify(diffPart.diff[ i ]) +
        ' want kind=' + wantKinds[ i ] + ' line=' + wantLines[ i ])
    }
    const toolRow = mainNow.rows.find(row => row.id === 'part:call_diff')

    check(toolRow && toolRow.kind === 'tool' &&
      toolRow.text.startsWith('edit') && toolRow.text.endsWith('✔') &&
      toolRow.text.includes('(+3 -2)') &&
      toolRow.actions && toolRow.actions.some(a => a.op === 'open-file' &&
        a.path === 'parser.go' && a.line === 1),
      'tool row stats/action mismatch: ' + JSON.stringify(toolRow))
    const diffRowAction = (idx, line) => {
      const row = mainNow.rows.find(x => x.id === 'part:call_diff:diff:' + idx)

      return row && Array.isArray(row.actions) &&
        row.actions.some(a => a.op === 'open-file' && a.path === 'parser.go' && a.line === line)
    }

    check(diffRowAction(1, 1) && diffRowAction(2, 2) &&
      diffRowAction(3, 2) && diffRowAction(4, 3) &&
      diffRowAction(5, 1) && diffRowAction(6, 12) &&
      diffRowAction(7, 12) && diffRowAction(8, 13) &&
      diffRowAction(9, 14),
      'per-diff-row open-file actions/lines mismatch: ' +
      JSON.stringify(mainNow.rows.filter(r => r.id && r.id.startsWith('part:call_diff:diff:')).map(r => [ r.id, r.actions ])))
    check(mainNow.actions.some(a => a.op === 'open-file' &&
      a.path === 'parser.go' && a.line === 1),
      'surface open-file action line mismatch: ' + JSON.stringify(mainNow.actions))
    check(mainNow.actions.some(a => a.op === 'code-permission') &&
      mainNow.actions.some(a => a.op === 'code-question') &&
      mainNow.actions.some(a => a.op === 'code-prompt') &&
      mainNow.actions.some(a => a.op === 'code-steer') &&
      mainNow.actions.some(a => a.op === 'code-interrupt'),
      'external surface actions missing pending permission/question/open-file')

    const errPart = mainNow.external.parts.find(p => p.type === 'tool' && p.id === 'call_err')

    check(errPart && errPart.status === 'error' && errPart.path === 'parser.go' &&
      errPart.line === 1, 'tool error part mismatch: ' + JSON.stringify(errPart))
    const errOutRow = mainNow.rows.find(row => row.id === 'part:call_err:err')

    check(errOutRow && errOutRow.kind === 'error' &&
      errOutRow.text.includes('edit failed on parser'),
      'existing error output row missing')
    const toolErrRow = mainNow.rows.find(row => row.id === 'part:call_err:tool-error')

    check(toolErrRow && toolErrRow.kind === 'tool-error' &&
      toolErrRow.text.includes('edit error: edit failed on parser') &&
      toolErrRow.actions && toolErrRow.actions.some(a => a.op === 'open-file' &&
        a.path === 'parser.go' && a.line === 1),
      'tool-error row/actions mismatch: ' + JSON.stringify(toolErrRow))
    const subErrRow = subNow.rows.find(row => row.id === 'part:call_sub_err:tool-error')

    check(subErrRow && subErrRow.kind === 'tool-error' &&
      subErrRow.actions && subErrRow.actions.some(a => a.op === 'focus' &&
        a.session === 'ses_sub') &&
      !subErrRow.actions.some(a => a.op === 'open-file'),
      'subagent tool-error focus row mismatch: ' + JSON.stringify(subErrRow))

    const permRow = mainNow.rows.find(row => row.id === 'permission:perm_main_1')
    const qRow = mainNow.rows.find(row => row.id === 'question:form_main_1')

    check(permRow && permRow.hit && permRow.actions.length === 3 &&
      qRow && qRow.hit && qRow.actions.length >= 1,
      'permission/question row hit/actions mismatch')

    // open-file create: new file edit/save, existing file, conflicts, escapes.
    const preCreate = await svc.request('state')

    r = await svc.request({ v: 1, id: 'create-new', op: 'open-file', base: 'workspace',
      path: 'created.txt', create: true, base_seq: preCreate.seq })
    check(r.ok === true && r.created === true && r.path === 'created.txt' &&
      r.seq === preCreate.seq + 1 &&
      r.view.layout.focus === r.view_id &&
      r.view.views.find(v => v.id === r.view_id).kind === 'editable' &&
      r.view.views.find(v => v.id === r.view_id).buffer.name === 'created.txt' &&
      r.view.views.find(v => v.id === r.view_id).buffer.text === '',
      'open-file create new mismatch: ' + JSON.stringify(r).slice(0, 400))
    check(Fs.existsSync(Path.join(work, 'created.txt')) &&
      Fs.readFileSync(Path.join(work, 'created.txt'), 'utf8') === '',
      'created file missing/not empty')
    check((Fs.statSync(Path.join(work, 'created.txt')).mode & 0o777) === 0o644,
      'created file mode is not 0644')
    let cur = r.seq
    r = await svc.request({ v: 1, id: 'create-edit', op: 'apply',
      event: [ 'type', 'created body\n' ], base_seq: cur })
    check(r.ok === true, 'edit created file failed: ' + JSON.stringify(r).slice(0, 250))
    cur = r.seq
    r = await svc.request({ v: 1, id: 'create-save', op: 'save', base: 'workspace', base_seq: cur })
    check(r.ok === true && Fs.readFileSync(Path.join(work, 'created.txt'), 'utf8') === 'created body\n',
      'save created file failed: ' + JSON.stringify(r).slice(0, 250))
    cur = r.seq

    const notes = 'note\n'
    Fs.writeFileSync(Path.join(work, 'notes.txt'), notes, 'utf8')
    r = await svc.request({ v: 1, id: 'create-existing', op: 'open-file', base: 'workspace',
      path: 'notes.txt', create: true, base_seq: cur })
    check(r.ok === true && r.created === false &&
      r.view.views.find(v => v.id === r.view_id).buffer.text === notes,
      'open-file create existing mismatch: ' + JSON.stringify(r).slice(0, 350))
    check(Fs.readFileSync(Path.join(work, 'notes.txt'), 'utf8') === notes,
      'open-file create existing modified file')
    cur = r.seq

    // Stale base_seq must not create the file.
    r = await svc.request({ v: 1, id: 'create-conflict', op: 'open-file', base: 'workspace',
      path: 'conflict-new.txt', create: true, base_seq: cur - 1 })
    check(r.ok === false && r.code === 'conflict' &&
      !Fs.existsSync(Path.join(work, 'conflict-new.txt')),
      'stale create conflicted but created file: ' + JSON.stringify(r).slice(0, 250))
    r = await svc.request({ v: 1, id: 'create-bad-type', op: 'open-file', base: 'workspace',
      path: 'bad-type.txt', create: 'yes', base_seq: cur })
    check(r.ok === false && r.code === 'invalid_request' &&
      !Fs.existsSync(Path.join(work, 'bad-type.txt')),
      'non-bool create not rejected without write: ' + JSON.stringify(r).slice(0, 250))

    // Outside-workspace create attempts succeed where the OS permits; invalid,
    // directory, and missing-parent targets are still rejected with no write.
    const outsideAbs = Path.join(tempRoot, 'escape-abs.txt')
    const outsideDir = Path.join(tempRoot, 'outside-dir')
    Fs.mkdirSync(Path.join(work, 'adir'), { recursive: true })
    Fs.mkdirSync(outsideDir, { recursive: true })
    Fs.symlinkSync(outsideDir, Path.join(work, 'escape-link'))
    for (const [ id, path, wantCreated ] of [
      [ 'create-escape', '../escape.txt', Path.join(work, '..', 'escape.txt') ],
      [ 'create-abs-escape', outsideAbs, outsideAbs ],
      [ 'create-symlink-escape', 'escape-link/escaped.txt', Path.join(outsideDir, 'escaped.txt') ],
    ]) {
      const cr = await svc.request({ v: 1, id, op: 'open-file', base: 'workspace',
        path, create: true, base_seq: cur })

      check(cr.ok === true && cr.created === true && cr.seq === cur + 1 &&
        !/escapes workspace/.test(cr.error || '') &&
        Fs.existsSync(wantCreated) && Fs.readFileSync(wantCreated, 'utf8') === '',
        id + ' outside create mismatch: ' + JSON.stringify(cr).slice(0, 300))
      cur = cr.seq
    }
    for (const [ id, path, wantCode ] of [
      [ 'create-dot', '.', 'invalid_request' ],
      [ 'create-dir', 'adir', 'event_failed' ],
      [ 'create-missing-parent', 'missingdir/nope.txt', 'event_failed' ],
    ]) {
      const cr = await svc.request({ v: 1, id, op: 'open-file', base: 'workspace',
        path, create: true, base_seq: cur })

      check(cr.ok === false && cr.code === wantCode && cr.seq === cur,
        id + ' rejection mismatch: ' + JSON.stringify(cr).slice(0, 300))
    }
    check(!Fs.existsSync(Path.join(work, 'missingdir')) &&
      Fs.statSync(Path.join(work, 'adir')).isDirectory(),
      'rejected create wrote or removed files')

    // Default missing-file behavior remains compatible.
    r = await svc.request({ v: 1, id: 'open-missing-default', op: 'open-file', base: 'workspace',
      path: 'still-missing.txt', base_seq: cur })
    check(r.ok === false && r.code === 'event_failed' &&
      !Fs.existsSync(Path.join(work, 'still-missing.txt')),
      'default missing-file behavior changed: ' + JSON.stringify(r).slice(0, 250))

    // Contract check on canonical state/frame after editable create/edit/save.
    const finalState = await svc.request('state')

    const contractDir = Path.join(tempRoot, 'contract')

    Fs.mkdirSync(contractDir, { recursive: true })
    Fs.writeFileSync(Path.join(contractDir, 'code-ux.state'), finalState.state, 'utf8')
    Fs.writeFileSync(Path.join(contractDir, 'code-ux.frame'), finalState.frame, 'utf8')
    const cc = spawnSync(Process.execPath, [
      contractScript, 'check',
      Path.join(contractDir, 'code-ux.state'), Path.join(contractDir, 'code-ux.frame'),
    ], { encoding: 'utf8' })

    check(cc.status === 0, 'canonical contract broke: ' + (cc.stderr || cc.stdout || '').trim())
    console.log('code-ux-check: PASS fixture attention/diff/tool-error/open-file-create')
  }
  finally {
    await svc.s.close().catch(() => {})
    if (svc.s.exited == null) {
      svc.s.child.kill('SIGKILL')
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function testEmptyNoAttention(tempRoot) {
  const work = Path.join(tempRoot, 'empty-work')
  const fixture = Path.join(tempRoot, 'empty.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: { sessionID: 'ses_clean', title: 'Clean', agent: 'build' } },
  ])
  const svc = await openService(work, [ '--opencode-fixture', fixture ], { contextId: 'ctx-empty' })

  try {
    let r = await svc.request('view')
    let seq = r.seq

    check(Array.isArray(r.view.domain.attention) && r.view.domain.attention.length === 0,
      'empty attention domain not []: ' + JSON.stringify(r.view.domain.attention))
    r = await svc.request({ v: 1, id: 'empty-list', op: 'attention',
      action: 'list', base_seq: seq })
    check(r.ok === true && r.total === 0 &&
      Array.isArray(r.attention) && r.attention.length === 0 && r.seq === seq,
      'empty attention list mismatch: ' + JSON.stringify(r).slice(0, 300))
    for (const [ id, fields ] of [
      [ 'empty-next', { action: 'next' } ],
      [ 'empty-prev', { action: 'prev' } ],
      [ 'empty-focus', { action: 'focus' } ],
      [ 'empty-focus-idx', { action: 'focus', index: 0 } ],
    ]) {
      r = await svc.request({ v: 1, id, op: 'attention', ...fields, base_seq: seq })
      check(r.ok === false && r.code === 'no_attention' && r.seq === seq && r.total === 0,
        id + ' no_attention mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    console.log('code-ux-check: PASS empty attention list/no_attention')
  }
  finally {
    await svc.s.close().catch(() => {})
    if (svc.s.exited == null) {
      svc.s.child.kill('SIGKILL')
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function testReadOnlyDenial(tempRoot) {
  const work = Path.join(tempRoot, 'ro-work')
  const fixture = Path.join(tempRoot, 'ro.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, customFixtureEvents())
  const svc = await openService(work, [ '--opencode-fixture', fixture ],
    { role: 'read-only', contextId: 'ctx-ro' })

  try {
    const v = await svc.request('view')

    check(v.ok === true && v.view.domain.attention.length === 8,
      'read-only view missing attention')
    for (const [ id, fields ] of [
      [ 'ro-att-next', { action: 'next' } ],
      [ 'ro-att-list', { action: 'list' } ],
    ]) {
      const r = await svc.request({ v: 1, id, op: 'attention', ...fields, base_seq: v.seq })

      check(r.ok === false && r.code === 'capability_denied' &&
        r.role === 'read-only' && r.op === 'attention' && r.seq === v.seq,
        id + ' read-only denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    console.log('code-ux-check: PASS attention read-only denial (view remains readable)')
  }
  finally {
    await svc.s.close().catch(() => {})
    if (svc.s.exited == null) {
      svc.s.child.kill('SIGKILL')
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function testRestoreReattachError(tempRoot) {
  const work = Path.join(tempRoot, 'restore-work')
  const fixture = Path.join(tempRoot, 'restore.events.jsonl')
  const missing = Path.join(tempRoot, 'missing.events.jsonl')
  const restoreFile = Path.join(tempRoot, 'restore.json')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'), 'package parser\n', 'utf8')
  writeFixture(fixture, customFixtureEvents())
  writeFixture(missing, [ { type: 'server.connected', data: {} } ])

  const a = await openService(work, [ '--opencode-fixture', fixture ],
    { role: 'command', contextId: 'ctx-restore', restoreFile })

  try {
    const saved = await a.request('restore-save')

    check(saved.ok === true && saved.version === 1 && Fs.existsSync(restoreFile),
      'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
  }
  finally {
    await a.s.close().catch(() => {})
    if (a.s.exited == null) {
      a.s.child.kill('SIGKILL')
      await a.s.exitPromise.catch(() => {})
    }
  }

  const b = await openService(work, [ '--opencode-fixture', missing ],
    { role: 'edit', contextId: 'ctx-restore', restoreFile,
      reattachDelayMs: 5, reattachTimeoutMs: 1000 })

  try {
    let view = await waitUntil(async () => {
      const rv = await b.request('view')
      const ext = rv.view.views.filter(v => v.kind === 'external-stream')

      return ext.length === 2 && ext.every(v => v.external.reattach === 'error') ? rv.view : null
    }, 'restored views reattach error', 4000, 10)
    const main = findView(view, 'ses_main')
    const sub = findView(view, 'ses_sub')

    check(main.external.error.includes('not available on reattach') &&
      sub.external.error.includes('not available on reattach'),
      'reattach error message missing')
    check(view.domain.attention.length === 2 &&
      view.domain.attention[ 0 ].kind === 'error' &&
      view.domain.attention[ 0 ].id === 'reattach:ses_main' &&
      view.domain.attention[ 0 ].row_id === 'part:reattach-error:ses_main' &&
      view.domain.attention[ 0 ].view === main.id &&
      view.domain.attention[ 1 ].kind === 'error' &&
      view.domain.attention[ 1 ].id === 'reattach:ses_sub' &&
      view.domain.attention[ 1 ].row_id === 'part:reattach-error:ses_sub' &&
      view.domain.attention[ 1 ].view === sub.id,
      'restored reattach error attention order mismatch: ' +
      JSON.stringify(view.domain.attention))
    const cur = await b.request('view')
    const r = await b.request('attention', { action: 'next', base_seq: cur.seq })

    check(r.ok === true && r.index === 0 && r.total === 2 &&
      r.attention.id === 'reattach:ses_main' &&
      r.view_id === main.id && r.focus === main.id && r.seq === cur.seq + 1,
      'attention on restored reattach error mismatch: ' + JSON.stringify(r).slice(0, 350))
    console.log('code-ux-check: PASS restore reattach error attention (main+subagent, derived)')
  }
  finally {
    await b.s.close().catch(() => {})
    if (b.s.exited == null) {
      b.s.child.kill('SIGKILL')
      await b.s.exitPromise.catch(() => {})
    }
  }
}

/* ------------------------------------------------------------------------- */
/* Mock opencode v2 HTTP/SSE adapter check                                   */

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
      if (req.method === 'GET' && p === '/api/session/ses_mock') {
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

async function testMockHttpSse(tempRoot) {
  const work = Path.join(tempRoot, 'mock-work')
  const password = 'code-ux-mock-secret'
  const expectedAuth = 'Basic ' + Buffer.from('opencode:' + password).toString('base64')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n', 'utf8')
  const sessions = [
    { id: 'ses_mock', title: 'Mock Main', agent: 'build',
      location: { directory: work }, time: { created: 1 } },
  ]
  const mock = startMockOpenCode(expectedAuth, work, sessions)
  const port = await mock.ready
  const svc = await openService(work, [
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'CODE_UX_MOCK_AUTH',
  ], {
    contextId: 'ctx-mock',
    env: { CODE_UX_MOCK_AUTH: 'opencode:' + password },
  })

  try {
    await waitUntil(() => mock.sseConnected, 'mock SSE connected', 3000, 10)
    await waitUntil(async () => {
      const r = await svc.request('view')

      return findView(r.view, 'ses_mock') ? true : false
    }, 'mock session view discovered', 3000, 10)

    const mockDiff = [
      '@@ -3,2 +5,3 @@',
      '-oldA',
      '+newA',
      '+newB',
      ' ctx',
      '@@ -20 +25 @@',
      '-oldC',
      '+newC',
    ].join('\n')

    mock.broadcast({
      type: 'session.tool.called',
      data: {
        sessionID: 'ses_mock', assistantMessageID: 'msg_mock',
        id: 'call_m_err', name: 'bash', input: { command: 'false' },
      },
    })
    mock.broadcast({
      type: 'session.tool.failed',
      data: {
        sessionID: 'ses_mock', assistantMessageID: 'msg_mock',
        id: 'call_m_err', name: 'bash',
        content: [ { type: 'text', text: 'mock output' } ],
        error: { message: 'mock tool failed' },
      },
    })
    mock.broadcast({
      type: 'session.tool.called',
      data: {
        sessionID: 'ses_mock', assistantMessageID: 'msg_mock',
        id: 'call_m_diff', name: 'edit', input: { filePath: 'parser.go' },
      },
    })
    mock.broadcast({
      type: 'session.tool.success',
      data: {
        sessionID: 'ses_mock', assistantMessageID: 'msg_mock',
        id: 'call_m_diff', name: 'edit',
        content: [ { type: 'text', text: 'Updated parser.go' } ],
        metadata: { filePath: 'parser.go', diff: mockDiff },
      },
    })
    mock.broadcast({
      type: 'permission.v2.asked',
      data: {
        id: 'perm_mock', sessionID: 'ses_mock', action: 'edit',
        resources: [ 'parser.go' ],
      },
    })
    mock.broadcast({
      type: 'form.created',
      data: {
        sessionID: 'ses_mock',
        form: { id: 'form_mock', title: 'Mock question', fields: [] },
      },
    })

    const view = await waitUntil(async () => {
      const rv = await svc.request('view')
      const v = findView(rv.view, 'ses_mock')
      const p = v && v.external.parts.find(x => x.type === 'tool' && x.id === 'call_m_diff')

      return v && p && p.hunks === 2 && p.additions === 3 && p.deletions === 2 &&
        v.external.pending_permission && v.external.pending_question ? rv.view : null
    }, 'mock tool-error/diff/permission/question state', 4000, 10)
    const mockView = findView(view, 'ses_mock')
    const diffPart = mockView.external.parts.find(p => p.type === 'tool' && p.id === 'call_m_diff')
    const errPart = mockView.external.parts.find(p => p.type === 'tool' && p.id === 'call_m_err')
    const wantLines = [ undefined, 5, 5, 6, 7, undefined, 25, 25 ]

    check(diffPart.path === 'parser.go' && diffPart.line === 5 &&
      diffPart.hunks === 2 && diffPart.additions === 3 && diffPart.deletions === 2,
      'mock diff stats mismatch: ' + JSON.stringify(diffPart).slice(0, 400))
    check(diffPart.diff.length === wantLines.length &&
      diffPart.diff.every((dl, i) => dl.line === wantLines[ i ]),
      'mock diff line mapping mismatch: ' + JSON.stringify(diffPart.diff))
    check(errPart && errPart.status === 'error' && errPart.error === 'mock tool failed',
      'mock tool error part missing')
    check(mockView.rows.some(r => r.id === 'part:call_m_err:tool-error' &&
      r.kind === 'tool-error' &&
      r.actions.some(a => a.op === 'focus' && a.session === 'ses_mock')),
      'mock tool-error row/action missing')
    check(mockView.rows.some(r => r.id === 'part:call_m_diff:diff:7' &&
      r.actions.some(a => a.op === 'open-file' && a.path === 'parser.go' && a.line === 25)),
      'mock per-diff-row action line mismatch')
    check(mockView.actions.some(a => a.op === 'open-file' &&
      a.path === 'parser.go' && a.line === 5),
      'mock surface open-file line mismatch')
    check(view.domain.attention.length === 3 &&
      view.domain.attention[ 0 ].id === 'perm_mock' &&
      view.domain.attention[ 1 ].id === 'form_mock' &&
      view.domain.attention[ 2 ].kind === 'tool-error' &&
      view.domain.attention[ 2 ].id === 'tool:call_m_err' &&
      view.domain.attention[ 2 ].action === 'focus' &&
      view.domain.attention[ 2 ].row_id === 'part:call_m_err',
      'mock attention order/fields mismatch: ' + JSON.stringify(view.domain.attention))

    const cur = await svc.request('view')
    let r = await svc.request({ v: 1, id: 'mock-att-list', op: 'attention',
      action: 'list', base_seq: cur.seq })

    check(r.ok === true && r.total === 3 && r.seq === cur.seq &&
      r.attention.map(a => a.id).join(',') === 'perm_mock,form_mock,tool:call_m_err',
      'mock attention list mismatch: ' + JSON.stringify(r).slice(0, 400))
    r = await svc.request({ v: 1, id: 'mock-att-kind', op: 'attention',
      action: 'focus', kind: 'tool-error', base_seq: cur.seq })
    check(r.ok === true && r.index === 2 && r.attention.id === 'tool:call_m_err' &&
      r.focus === mockView.id && r.seq === cur.seq + 1,
      'mock attention focus kind mismatch: ' + JSON.stringify(r).slice(0, 400))

    check(svc.s.stderr.includes(password) === false &&
      svc.s.stderr.includes(svc.hello.context.id) === false,
      'mock secret leaked into service stderr')
    console.log('code-ux-check: PASS mock opencode v2 HTTP/SSE tool-error/diff/attention')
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

async function testDuplicateAttentionTargeting(tempRoot) {
  const work = Path.join(tempRoot, 'dup-attention-work')
  const fixture = Path.join(tempRoot, 'dup-attention.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n', 'utf8')
  writeFixture(fixture, customFixtureEvents())
  const svc = await openService(work, [ '--opencode-fixture', fixture ],
    { contextId: 'ctx-code-ux-dup' })

  try {
    let r = await svc.request('view')
    let view = r.view
    let seq = r.seq
    const mainView = findView(view, 'ses_main')
    const subView = findView(view, 'ses_sub')

    check(mainView && subView, 'duplicate attention setup views missing')
    // Split sub into the active main tab: pane-0 keeps main, fresh pane shows
    // the duplicated sub view and becomes active; the sub area tab stays intact.
    r = await svc.request({ v: 1, id: 'dup-split-sub', op: 'pane',
      action: 'split', orientation: 'vertical', session: 'ses_sub', base_seq: seq })
    const subPane = r.pane
    check(r.ok === true && subPane !== 'pane-0' && r.focus === subView.id,
      'duplicate attention split sub failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const paneByID = id => {
      const find = n => n && (n.kind === 'pane'
        ? (n.id === id ? n : null)
        : (n.children || []).map(find).find(Boolean))

      return find(r.view.layout.root)
    }

    check(paneByID('pane-0').view === mainView.id &&
      paneByID(subPane).view === subView.id &&
      r.view.layout.root.kind === 'split' &&
      r.view.layout.tabs.length === 1 &&
      r.view.layout.tabs[0].id === 'tab-0' &&
      r.view.layout.tab_bar_hidden === true,
      'split duplication layout mismatch: ' + JSON.stringify(r.view.layout))
    // Focus pane-0 (main) while the split pane actively shows sub.
    r = await svc.request({ v: 1, id: 'dup-focus-main', op: 'pane',
      action: 'focus', pane: 'pane-0', base_seq: seq })
    check(r.ok === true && r.view.layout.active_pane === 'pane-0' &&
      r.focus === mainView.id, 'duplicate attention focus main failed')
    seq = r.seq
    // Split main from pane-0 into a fresh pane: main is now duplicated and
    // active in both pane-0 and the new split pane.
    r = await svc.request({ v: 1, id: 'dup-split-main', op: 'pane',
      action: 'split', orientation: 'horizontal', view: mainView.id, base_seq: seq })
    const mainPane = r.pane
    check(r.ok === true && mainPane !== 'pane-0' && mainPane !== subPane,
      'duplicate attention split main failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'dup-focus-p0', op: 'pane',
      action: 'focus', pane: 'pane-0', base_seq: seq })
    check(r.ok === true && r.view.layout.active_pane === 'pane-0', 'dup focus pane-0 failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'dup-att-main-0', op: 'attention',
      action: 'focus', index: 0, base_seq: seq })
    check(r.ok === true && r.focus === mainView.id &&
      r.view.layout.active_pane === 'pane-0',
      'attention duplicate main did not prefer active pane-0: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'dup-att-sub-1', op: 'attention',
      action: 'prev', base_seq: seq })
    check(r.ok === true && r.focus === subView.id &&
      r.view.layout.active_pane === subPane,
      'attention duplicate sub did not pick showing split pane: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    // Close active main duplicate pane via view main: the active pane closes,
    // focus follows surviving sibling pane-0 main, and sub attention still
    // targets the split sub pane.
    r = await svc.request({ v: 1, id: 'dup-focus-pm', op: 'pane',
      action: 'focus', pane: mainPane, base_seq: seq })
    check(r.ok === true && r.view.layout.active_pane === mainPane, 'dup focus main pane failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'dup-close-pm', op: 'pane',
      action: 'close', view: mainView.id, base_seq: seq })
    check(r.ok === true && r.closed_pane === mainPane &&
      r.pane === 'pane-0' && r.focus === mainView.id,
      'dup close active main pane via duplicate view failed: ' +
      JSON.stringify(r).slice(0, 400))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'dup-att-sub-after', op: 'attention',
      action: 'focus', index: 7, base_seq: seq })
    check(r.ok === true && r.focus === subView.id &&
      r.view.layout.active_pane === subPane,
      'attention after collapse did not target surviving split sub pane: ' +
      JSON.stringify(r).slice(0, 400))
    console.log('code-ux-check: PASS duplicate-view attention/close targeting')
  }
  finally {
    await svc.s.close().catch(() => {})
    if (svc.s.exited == null) {
      svc.s.child.kill('SIGKILL')
      await svc.s.exitPromise.catch(() => {})
    }
  }
}

async function main() {
  const tempRoot = Fs.mkdtempSync(Path.join(Os.tmpdir(), 'trich-code-ux-'))

  try {
    await testFixtureAttention(tempRoot)
    await testDuplicateAttentionTargeting(tempRoot)
    await testEmptyNoAttention(tempRoot)
    await testReadOnlyDenial(tempRoot)
    await testRestoreReattachError(tempRoot)
    await testMockHttpSse(tempRoot)
    console.log('code-ux-check: PASS all M5-T2 attention/diff/open-file-create checks')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('code-ux-check: FAIL ' + (err && err.stack ? err.stack : err))
  process.exit(1)
})
