#!/usr/bin/env node

// M3-T6 unified surface/layout checks: generic editable/external-stream/listing
// surfaces, Code fixture events + subagent lane + prompt/permission state,
// pane/tab/focus/history/scroll, Code->file@line->edit/search/save->return,
// read-only rejection on external/listing views, Dir listing + navigation +
// external-change refresh, Code semantic ops through the adapter, role/cap
// denials over the socket, multi-client consistency, detach survival, and
// explicit cleanup.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const fixture = Path.join(logicDir, 'fixtures', 'opencode-session.events.jsonl')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

class StdioSession {
  constructor(args) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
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
        catch (err) {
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
    const line = await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs)
    return line
  }

  async waitEvent(pred, desc, timeoutMs = 5000) {
    return await this.waitFor(v => v && v.type === 'event' && pred(v), desc || 'event', timeoutMs)
  }

  async close() {
    this.child.stdin.end()
    const r = await this.exitPromise
    check(r.code === 0, 'stdio session exit code=' + r.code + ' signal=' + r.signal + ' stderr=' + this.stderr.trim())
    check(this.stderr.trim() === '', 'unexpected stdio stderr: ' + this.stderr.trim())
    return r
  }
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.fatal = null
    this.closeInfo = null
    this.closePromise = null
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
        catch (err) {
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
    this.closePromise = new Promise(resolve => {
      this.socket.on('close', () => {
        this.closed = true
        this.closeInfo = { at: Date.now() }
        this.wake()
        resolve(this.closeInfo)
      })
    })
  }

  async connect() {
    await this.connectPromise
    return this
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ it ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(it)
        continue
      }
      if (w.closedPred && w.closedPred()) {
        this.waiters.splice(i, 1)
        i--
        w.resolve(null)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        rejectFatal: opts.rejectFatal === true,
        closedPred: opts.closedPred || null,
        resolve: it => { clearTimeout(timer); resolve(it) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc + '; closed=' + this.closed +
                         ' buffered=' + this.lines.slice(0, 3).map(l => JSON.stringify(l).slice(0, 160)).join(' | ')))
      }, timeoutMs)
      this.waiters.push(w)
    })
  }

  send(obj) {
    this.socket.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })
    return item
  }

  async waitEvent(pred, desc, timeoutMs = 5000) {
    return await this.waitFor(v => v && v.type === 'event' && pred(v),
      desc || 'event', timeoutMs, { rejectFatal: true })
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

async function waitForFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs
  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function writeWork(work) {
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'one\ntwo\nthree\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'util.go'), 'package sub\n', 'utf8')
}

async function withStdio(work, extraArgs, fn) {
  const s = new StdioSession([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--dir-watch-interval', '0',
    '--opencode-fixture', fixture,
    ...extraArgs,
  ])
  let seq = 0
  let reqTotal = 0
  const request = async (op, fields = {}, opts = {}) => {
    const id = opts.id || ('r' + (++reqTotal))
    const req = { v: 1, id, op, ...fields }
    if (opts.source) {
      req.source = opts.source
      req.actor = opts.actor || opts.source
    }
    const res = await s.request(req)
    if (res.ok === true && typeof res.seq === 'number' && op !== 'view' && op !== 'state' &&
        op !== 'subscribe' && op !== 'hello' && op !== 'lifecycle')
      seq = res.seq
    else if (op === 'view' || op === 'state')
      seq = res.seq
    return res
  }
  try {
    const hello = await request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'edit',
    }, { source: 'test' })
    check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello))
    seq = hello.seq
    await fn({ s, request, getSeq: () => seq, setSeq: n => { seq = n } })
    await s.close()
  }
  catch (err) {
    if (s.exited == null)
      s.child.kill('SIGKILL')
    throw err
  }
}

async function testStdioUnified(tempRoot) {
  const work = Path.join(tempRoot, 'unified-work')
  writeWork(work)
  await withStdio(work, [ '--context-id', 'ctx-unified' ], async ({ request, getSeq }) => {
    const hello = await request('hello', { protocol: 'trich-context', protocol_version: 1, role: 'edit' })
    check(hello.ok === true, 'cached hello should still succeed')
    check(hello.capabilities.includes('layout') && hello.capabilities.includes('surfaces') &&
          hello.capabilities.includes('external-stream') && hello.capabilities.includes('listing') &&
          hello.capabilities.includes('semantic-ops') && hello.capabilities.includes('opencode-adapter'),
          'hello missing surface capabilities: ' + JSON.stringify(hello.capabilities))
    check(Array.isArray(hello.denied_capabilities) &&
          hello.denied_capabilities.includes('shell') &&
          hello.denied_capabilities.includes('lsp') &&
          hello.denied_capabilities.includes('clipboard'),
          'denied capabilities missing')
    check(hello.view_schema === 1 && Array.isArray(hello.surface_kinds) &&
          hello.surface_kinds.includes('editable') &&
          hello.surface_kinds.includes('external-stream') &&
          hello.surface_kinds.includes('listing'),
          'surface kinds/schema missing in hello')

    let r = await request('view', {})
    check(r.ok === true && r.view.view_schema === 1, 'view schema missing')
    let v = r.view
    const mainView = v.views.find(x => x.kind === 'external-stream' && x.external &&
                                      x.external.session_id === 'ses_main')
    const subView = v.views.find(x => x.kind === 'external-stream' && x.external &&
                                     x.external.session_id === 'ses_sub')
    check(mainView && subView, 'Code main/subagent views missing: ' + JSON.stringify(v.views.map(x => [ x.id, x.kind, x.surface ])))
    check(mainView.surface === 'code-session' && mainView.external.lane === 'main' &&
          mainView.external.lane_kind === 'main' && mainView.external.parent_session_id === '' &&
          mainView.external.status === 'busy' && mainView.external.agent === 'build' &&
          mainView.external.title === 'Fix parser',
          'main Code identity/status mismatch: ' + JSON.stringify(mainView.external))
    check(mainView.external.prompt.active === true &&
          mainView.external.prompt.last === 'Fix the parser bug' &&
          mainView.external.prompt.blocked === 'permission',
          'main prompt state mismatch: ' + JSON.stringify(mainView.external.prompt))
    check(mainView.external.pending_permission &&
          mainView.external.pending_permission.id === 'perm_1' &&
          mainView.external.pending_permission.action === 'edit' &&
          mainView.external.pending_permission.resources.includes('parser.go'),
          'permission request state missing')
    check(mainView.external.pending_question &&
          mainView.external.pending_question.id === 'form_1' &&
          mainView.external.pending_question.title === 'Choose scope' &&
          mainView.external.pending_question.fields.some(f => f.key === 'scope' &&
            f.header === 'Scope' && f.question === 'Which files?' &&
            f.options.some(o => o.value === 'changed' && o.label === 'Changed')),
          'question request state missing: ' + JSON.stringify(mainView.external.pending_question))
    check(mainView.external.parts.some(p => p.type === 'user' && p.text === 'Fix the parser bug') &&
          mainView.external.parts.some(p => p.type === 'text' && p.text === 'I will inspect the parser.') &&
          mainView.external.parts.some(p => p.type === 'reasoning' && p.text === 'check line 3') &&
          mainView.external.parts.some(p => p.type === 'tool' && p.tool === 'read' &&
                                           p.status === 'completed' && p.output === 'line 3: bad token') &&
          mainView.external.parts.some(p => p.type === 'tool' && p.tool === 'subagent' &&
                                           p.status === 'running'),
          'main parts/tool output mismatch: ' + JSON.stringify(mainView.external.parts))
    check(subView.surface === 'code-subagent' && subView.external.lane === 'subagent' &&
          subView.external.lane_kind === 'call' && subView.external.parent_session_id === 'ses_main' &&
          subView.external.agent === 'explore' && subView.external.status === 'done' &&
          subView.external.parts.some(p => p.type === 'text' && p.text === 'Found 2 tests'),
          'subagent view mismatch: ' + JSON.stringify(subView.external))
    check(Array.isArray(mainView.rows) && mainView.rows.length === mainView.lines.length &&
          mainView.rows.every(row => row.id && row.kind && Array.isArray(row.cells) && row.hit) &&
          mainView.lines.some(l => l.includes('read filePath=parser.go ✔')) &&
          mainView.lines.some(l => l.includes('Permission: edit parser.go [id=perm_1]')) &&
          mainView.lines.some(l => l.includes('Question: Choose scope [id=form_1]')),
          'external generic rows/lines/actions missing')
    check(mainView.actions.some(a => a.op === 'code-prompt') &&
          mainView.actions.some(a => a.op === 'code-steer') &&
          mainView.actions.some(a => a.op === 'code-interrupt') &&
          mainView.actions.some(a => a.op === 'code-permission') &&
          mainView.actions.some(a => a.op === 'code-question'),
          'external actions missing')
    check(v.layout && v.layout.active_pane === v.layout.root.id &&
          v.layout.focus === mainView.id &&
          v.layout.root.kind === 'pane' && v.layout.root.rect.cols === 80 &&
          v.layout.root.rect.y === 0 && v.layout.root.rect.rows === 23 &&
          v.layout.tabs.length === 1 && v.layout.tabs[0].id === 'tab-0' &&
          v.layout.tabs[0].view === mainView.id &&
          v.layout.active_tab === v.layout.tabs[0].id &&
          v.layout.active_tab_index === 0 &&
          v.layout.tab_bar_hidden === true &&
          v.layout.root.view === mainView.id &&
          v.layout.root.tabs === undefined &&
          v.layout.root.viewport.rows === 23 &&
          v.layout.root.viewport.modeline_rows === 1 &&
          v.layout.root.viewport.content_rows === 22,
          'initial layout mismatch: ' + JSON.stringify(v.layout))
    check(v.domain && v.domain.context.id === 'ctx-unified' &&
          v.domain.workspace.kind === 'workspace' &&
          v.domain.worktree.kind === 'worktree' &&
          v.domain.sessions.length === 2 &&
          v.domain.sessions.some(x => x.id === 'ses_main' && x.view === mainView.id) &&
          v.domain.sessions.some(x => x.id === 'ses_sub' && x.parent_id === 'ses_main' &&
                                     x.lane === 'subagent' && x.view === subView.id) &&
          v.domain.attention.some(x => x.kind === 'permission' && x.id === 'perm_1' &&
                                     x.session === 'ses_main' && x.view === mainView.id) &&
          v.domain.attention.some(x => x.kind === 'question' && x.id === 'form_1' &&
                                     x.session === 'ses_main' && x.view === mainView.id),
          'domain objects mismatch: ' + JSON.stringify(v.domain))

    const beforeState = await request('state', {})
    const seqBeforeReject = beforeState.seq

    // External-stream views are read-only to text mutation/undo/save.
    for (const [ label, op, fields ] of [
      [ 'type', 'apply', { event: [ 'type', 'X' ] } ],
      [ 'key', 'apply', { event: [ 'key', 'C-x C-s' ] } ],
      [ 'undo', 'apply', { event: [ 'command', 'undo' ] } ],
      [ 'save', 'save', {} ],
    ]) {
      const res = await request(op, { ...fields, base_seq: seqBeforeReject })
      check(res.ok === false && res.code === 'read_only_view' &&
            res.view_id === mainView.id && res.kind === 'external-stream' &&
            res.seq === seqBeforeReject,
            'external ' + label + ' not rejected cleanly: ' + JSON.stringify(res).slice(0, 300))
    }
    const afterReject = await request('state', {})
    check(afterReject.seq === seqBeforeReject &&
          afterReject.state === beforeState.state &&
          afterReject.frame === beforeState.frame &&
          Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').startsWith('package parser\n'),
          'rejected external mutations changed state/file')

    // Focus/tab selection across main Code and subagent lane.
    let seq = getSeq()
    r = await request('focus', { session: 'ses_sub', base_seq: seq })
    check(r.ok === true && r.view.layout.focus === subView.id &&
          r.view.views.find(x => x.id === subView.id).external.status === 'done',
          'focus subagent failed: ' + JSON.stringify(r).slice(0, 250))
    seq = r.seq
    r = await request('tab', { action: 'next', base_seq: seq })
    check(r.ok === false && r.code === 'unsupported' && r.reason === 'tabs_removed' &&
          r.no_mutation === true && r.seq === seq,
          'removed tab next mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await request('focus', { session: 'ses_main', base_seq: seq })
    check(r.ok === true && r.view.layout.focus === mainView.id, 'focus main failed')
    seq = r.seq

    // Jump from Code to a file at line/col; edit/search/save in the same context.
    r = await request('open-file', { path: 'parser.go', line: 4, col: 2, base_seq: seq })
    check(r.ok === true && r.view_id, 'open-file failed: ' + JSON.stringify(r).slice(0, 300))
    const fileViewID = r.view_id
    seq = r.seq
    v = r.view
    const fileView = v.views.find(x => x.id === fileViewID)
    check(fileView && fileView.kind === 'editable' && fileView.surface === 'document' &&
          fileView.editable === true && fileView.buffer.name === 'parser.go' &&
          fileView.point.line === 3 && fileView.point.col === 1 &&
          fileView.cursor.kind === 'point' &&
          v.layout.focus === fileViewID && v.layout.active_pane === v.layout.root.id &&
          v.layout.root.view === fileViewID &&
          v.layout.tabs.length === 1 &&
          v.layout.active_tab === v.layout.tabs[0].id &&
          v.layout.active_tab_index === 0 &&
          v.layout.tab_bar_hidden === true &&
          v.layout.tabs[0].view === fileViewID &&
          v.layout.root.rect.y === 0,
          'editable open-file view/point mismatch: ' + JSON.stringify(fileView && fileView.point) + ' focus=' + v.layout.focus)
    check(fileView.rows === undefined, 'editable view should use document payload not listing rows')

    r = await request('apply', { event: [ 'type', '/* edited */\n' ], base_seq: seq })
    check(r.ok === true && r.view.views.find(x => x.id === fileViewID).modified === true &&
          r.view.buffer.text.includes('/* edited */'),
          'edit in editable view failed')
    seq = r.seq
    r = await request('apply', { event: [ 'key', 'C-s' ], base_seq: seq })
    check(r.ok === true && r.view.prompt.active === true && r.view.prompt.kind === 'search', 'search start failed')
    seq = r.seq
    r = await request('apply', { event: [ 'type', 'bad' ], base_seq: seq })
    check(r.ok === true && r.view.prompt.text === 'bad', 'search type failed')
    seq = r.seq
    r = await request('apply', { event: [ 'key', 'Enter' ], base_seq: seq })
    check(r.ok === true && r.view.prompt.active === false, 'search accept failed')
    seq = r.seq
    r = await request('save', { base_seq: seq })
    check(r.ok === true && r.view.echo === 'Saved' &&
          r.view.views.find(x => x.id === fileViewID).modified === false,
          'save editable file failed')
    seq = r.seq
    const savedText = Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8')
    check(savedText.includes('/* edited */') && savedText.includes('"bad"'),
          'saved workspace file mismatch: ' + savedText)
    const stateRes = await request('state', {})
    const contractDir = Path.join(tempRoot, 'contract')
    Fs.mkdirSync(contractDir, { recursive: true })
    Fs.writeFileSync(Path.join(contractDir, 'unified.state'), stateRes.state, 'utf8')
    Fs.writeFileSync(Path.join(contractDir, 'unified.frame'), stateRes.frame, 'utf8')
    const cc = spawnSync(Process.execPath, [
      contractScript, 'check',
      Path.join(contractDir, 'unified.state'), Path.join(contractDir, 'unified.frame'),
    ], { encoding: 'utf8' })
    check(cc.status === 0, 'canonical state/frame contract broke: ' + (cc.stderr || cc.stdout || '').trim())
    seq = stateRes.seq

    // Split the active area tab: editable file stays in its pane, Code main
    // view is duplicated into a fresh pane in the same tab.
    const beforeSplitPane = v.layout.root.id
    r = await request('pane', { action: 'split', orientation: 'vertical', view: mainView.id, base_seq: seq })
    check(r.ok === true && r.pane !== beforeSplitPane && r.view.layout.focus === mainView.id,
          'pane split failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    v = r.view
    const codePaneID = r.pane
    check(v.layout.root.kind === 'split' && v.layout.root.orientation === 'vertical' &&
          v.layout.root.children.length === 2 &&
          v.layout.root.children[ 0 ].kind === 'pane' &&
          v.layout.root.children[ 0 ].id === beforeSplitPane &&
          v.layout.root.children[ 0 ].view === fileViewID &&
          v.layout.root.children[ 0 ].tabs === undefined &&
          v.layout.root.children[ 0 ].active_tab === undefined &&
          v.layout.root.children[ 1 ].id === codePaneID &&
          v.layout.root.children[ 1 ].view === mainView.id &&
          v.layout.root.children[ 1 ].tabs === undefined &&
          v.layout.root.children[ 0 ].rect.x === 0 &&
          v.layout.root.children[ 1 ].rect.x === 40 &&
          v.layout.root.children[ 0 ].rect.cols + v.layout.root.children[ 1 ].rect.cols === 80 &&
          v.layout.root.children[ 0 ].rect.y === 0 &&
          v.layout.active_pane === codePaneID,
          'split layout tree/rects mismatch: ' + JSON.stringify(v.layout.root))

    // Return to Code in the split; external rejection still applies there.
    r = await request('focus', { view: mainView.id, base_seq: seq })
    check(r.ok === true && r.view.layout.active_pane === codePaneID &&
          r.view.layout.focus === mainView.id &&
          r.view.views.find(x => x.id === mainView.id).kind === 'external-stream',
          'return focus to Code failed')
    seq = r.seq
    r = await request('save', { base_seq: seq })
    check(r.ok === false && r.code === 'read_only_view' && r.seq === seq,
          'save on external Code view should still be rejected after return')

    // History back/forward is per pane within the tab (pane-3 Code/file swap).
    r = await request('focus', { pane: codePaneID, view: fileViewID, base_seq: seq })
    check(r.ok === true && r.view.layout.focus === fileViewID &&
          r.view.layout.active_pane === codePaneID,
          'explicit pane focus file failed: ' + JSON.stringify(r).slice(0, 250))
    seq = r.seq
    r = await request('history', { action: 'back', pane: codePaneID, base_seq: seq })
    check(r.ok === true && r.view.layout.focus === mainView.id,
          'history back failed: ' + JSON.stringify(r).slice(0, 250))
    seq = r.seq
    r = await request('history', { action: 'forward', pane: codePaneID, base_seq: seq })
    check(r.ok === true && r.view.layout.focus === fileViewID, 'history forward failed')
    seq = r.seq
    r = await request('focus', { pane: codePaneID, view: mainView.id, base_seq: seq })
    check(r.ok === true && r.view.layout.active_pane === codePaneID &&
          r.view.layout.focus === mainView.id, 'focus Code before scroll failed')
    seq = r.seq

    // Scroll viewport: shrink the context so the Code transcript overflows.
    r = await request('apply', { event: [ 'resize', 80, 8 ], base_seq: seq })
    check(r.ok === true, 'resize while external focused should be allowed (window-global)')
    seq = r.seq
    r = await request('view-scroll', { view: mainView.id, dy: 2, base_seq: seq })
    const codePane = r.view.layout.root.children.find(p => p.id === codePaneID) ||
                     r.view.layout.root.children[ 0 ]
    const sourcePane = r.view.layout.root.children.find(p => p.id === beforeSplitPane)
    const mainSurface = r.view.views.find(x => x.id === mainView.id)
    check(r.ok === true && codePane &&
          r.scroll.y > 0 &&
          r.pane === codePaneID &&
          codePane.scroll.y === r.scroll.y &&
          codePane.viewport.first_line === r.scroll.y &&
          sourcePane.scroll.y === 0 &&
          mainSurface && mainSurface.scroll.y === r.scroll.y &&
          mainSurface.viewport.first_line === r.scroll.y,
          'view-scroll on Code view failed: ' + JSON.stringify(r.scroll) +
          ' surface=' + JSON.stringify(mainSurface && mainSurface.scroll) +
          ' layout=' + JSON.stringify(codePane))
    seq = r.seq
    r = await request('view-scroll', { view: mainView.id, y: 0, base_seq: seq })
    check(r.ok === true && r.scroll.y === 0, 'view-scroll reset failed')
    seq = r.seq
    r = await request('apply', { event: [ 'resize', 80, 24 ], base_seq: seq })
    check(r.ok === true, 'resize restore failed')
    seq = r.seq

    // Code semantic ops go through the opencode adapter and update view state.
    r = await request('code-steer', { session: 'ses_main', text: 'focus on tests', base_seq: seq })
    check(r.ok === true && r.adapter === 'fake-opencode' &&
          r.action === 'session.prompt' && r.delivery === 'steer' &&
          typeof r.submission_id === 'string' &&
          r.view.views.find(x => x.id === mainView.id).external.prompt.queued.some(q => q.text === 'focus on tests'),
          'code-steer failed: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await request('code-prompt', { session: 'ses_sub', text: 'Summarize findings', base_seq: seq })
    check(r.ok === true && r.action === 'session.prompt' && r.delivery === 'queue' &&
          r.view.views.find(x => x.id === subView.id).external.prompt.last === 'Summarize findings' &&
          r.view.views.find(x => x.id === subView.id).external.prompt.active === true,
          'code-prompt failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await request('code-interrupt', { session: 'ses_sub', base_seq: seq })
    check(r.ok === true && r.action === 'session.interrupt' && r.interrupted === true &&
          r.view.views.find(x => x.id === subView.id).external.status === 'stopped' &&
          r.view.views.find(x => x.id === subView.id).external.prompt.active === false,
          'code-interrupt failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await request('code-permission', { session: 'ses_main', request_id: 'perm_1',
                                           decision: 'once', base_seq: seq })
    const afterPerm = r.view.views.find(x => x.id === mainView.id)
    check(r.ok === true && r.action === 'permission.reply' && r.request_id === 'perm_1' &&
          r.decision === 'once' &&
          afterPerm.external.pending_permission === undefined &&
          afterPerm.external.permissions.length === 0 &&
          afterPerm.external.pending_question &&
          afterPerm.external.pending_question.id === 'form_1' &&
          r.view.domain.attention.length === 1 &&
          r.view.domain.attention[ 0 ].kind === 'question' &&
          afterPerm.lines.every(l => !l.includes('Permission: edit')) &&
          afterPerm.lines.some(l => l.includes('Question: Choose scope')),
          'code-permission answer failed: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq
    r = await request('code-question', {
      session: 'ses_main', form_id: 'form_1', answer: { scope: 'changed' },
      base_seq: seq,
    })
    const afterQuestion = r.view.views.find(x => x.id === mainView.id)
    check(r.ok === true && r.action === 'session.form.reply' &&
          r.request_id === 'form_1' && r.answer && r.answer.scope === 'changed' &&
          afterQuestion.external.pending_question === undefined &&
          afterQuestion.external.questions.length === 0 &&
          r.view.domain.attention.length === 0 &&
          afterQuestion.lines.every(l => !l.includes('Question: Choose scope')),
          'code-question answer failed: ' + JSON.stringify(r).slice(0, 350))
    seq = r.seq

    // Structured errors for bad session/request/role-like inputs do not mutate.
    for (const [ label, op, fields, code ] of [
      [ 'unknown session', 'code-prompt', { session: 'ses_missing', text: 'x' }, 'session_not_found' ],
      [ 'unknown permission', 'code-permission', { session: 'ses_main', request_id: 'perm_404', decision: 'once' }, 'permission_not_found' ],
      [ 'bad decision', 'code-permission', { session: 'ses_main', decision: 'maybe' }, 'invalid_request' ],
      [ 'unknown question', 'code-question', { session: 'ses_main', form_id: 'form_404', answer: {} }, 'question_not_found' ],
      [ 'empty prompt', 'code-prompt', { session: 'ses_main', text: '' }, 'invalid_request' ],
      [ 'unknown view focus', 'focus', { view: 'view-404' }, 'view_not_found' ],
    ]) {
      const res = await request(op, { ...fields, base_seq: seq })
      check(res.ok === false && res.code === code && res.seq === seq,
            label + ' error mismatch: ' + JSON.stringify(res).slice(0, 250))
    }

    // ---- Dir listing view (minimal acceptance) ----
    r = await request('open-dir', { path: '.', base_seq: seq })
    check(r.ok === true && r.view_id, 'open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const dirViewID = r.view_id
    seq = r.seq
    v = r.view
    const dirView = v.views.find(x => x.id === dirViewID)
    check(dirView && dirView.kind === 'listing' && dirView.surface === 'dir' &&
          dirView.editable === false && dirView.listing &&
          dirView.listing.kind === 'dir' && dirView.listing.path === '.' &&
          dirView.listing.worktree === 'workspace-0' &&
          dirView.listing.sort === 'time-desc' && Array.isArray(dirView.listing.columns) &&
          dirView.listing.columns.map(c => c.key).join(',') === 'name,kind,size' &&
          dirView.listing.entries.some(e => e.name === 'parser.go' && e.kind === 'file') &&
          dirView.listing.entries.some(e => e.name === 'sub' && e.kind === 'dir') &&
          dirView.listing.entries.some(e => e.name === 'notes.txt' && e.kind === 'file') &&
          dirView.rows.length === dirView.listing.entries.length &&
          dirView.rows.every(row => row.cells && row.cells.length === 3 && row.hit &&
                                    Array.isArray(row.actions) && row.actions.length > 0) &&
          v.layout.focus === dirViewID && v.domain.files.length >= 1,
          'Dir listing mismatch: ' + JSON.stringify(dirView && dirView.listing))
    // Dir is read-only to text mutation/save too.
    r = await request('apply', { event: [ 'type', 'X' ], base_seq: seq })
    check(r.ok === false && r.code === 'read_only_view' && r.kind === 'listing' && r.seq === seq,
          'Dir listing text edit not rejected')
    r = await request('save', { base_seq: seq })
    check(r.ok === false && r.code === 'read_only_view' && r.seq === seq, 'Dir listing save not rejected')

    // Move/select and filter/sort.
    const fileRowIdx = dirView.rows.findIndex(row => row.kind === 'file' &&
                                                      row.cells[ 0 ].text === 'parser.go')
    check(fileRowIdx >= 0, 'parser.go row missing')
    r = await request('dir', { action: 'select', index: fileRowIdx, base_seq: seq })
    check(r.ok === true && r.view.views.find(x => x.id === dirViewID).listing.cursor === fileRowIdx &&
          r.view.views.find(x => x.id === dirViewID).listing.selection &&
          r.view.views.find(x => x.id === dirViewID).listing.selection.path === 'parser.go' &&
          r.view.views.find(x => x.id === dirViewID).listing.selection.kind === 'file',
          'dir select/move failed: ' + JSON.stringify(r).slice(0, 280))
    seq = r.seq
    const dirRowCount = dirView.rows.length
    const afterDown = Math.max(0, fileRowIdx - 1)
    r = await request('dir', { action: 'move', delta: -1, base_seq: seq })
    check(r.ok === true && r.view.views.find(x => x.id === dirViewID).listing.cursor === afterDown,
          'dir move delta failed')
    seq = r.seq
    r = await request('dir', { action: 'move', delta: 1, base_seq: seq })
    check(r.ok === true && r.view.views.find(x => x.id === dirViewID).listing.cursor ===
          Math.min(dirRowCount - 1, afterDown + 1),
          'dir move restore failed')
    seq = r.seq
    r = await request('dir', { action: 'filter', value: 'parser', base_seq: seq })
    check(r.ok === true &&
          r.view.views.find(x => x.id === dirViewID).listing.entries.length === 1 &&
          r.view.views.find(x => x.id === dirViewID).listing.entries[ 0 ].name === 'parser.go',
          'dir filter failed')
    seq = r.seq
    r = await request('dir', { action: 'filter', value: '', base_seq: seq })
    check(r.ok === true && r.view.views.find(x => x.id === dirViewID).listing.entries.length >= 3,
          'dir filter clear failed')
    seq = r.seq
    r = await request('dir', { action: 'sort', value: 'size', base_seq: seq })
    check(r.ok === true && r.view.views.find(x => x.id === dirViewID).listing.sort === 'size-asc',
          'dir sort failed')
    seq = r.seq
    r = await request('dir', { action: 'sort', value: 'name', base_seq: seq })
    seq = r.seq
    const parserRowIdx = r.view.views.find(x => x.id === dirViewID).rows
      .findIndex(row => row.kind === 'file' && row.cells[ 0 ].text === 'parser.go')

    check(parserRowIdx >= 0, 'parser.go row missing after name sort')

    // Navigate into subdir, up, back.
    v = (await request('view', {})).view
    const dirRowsNow = v.views.find(x => x.id === dirViewID).rows
    const subRowIdx = dirRowsNow.findIndex(row => row.kind === 'dir' && row.cells[ 0 ].text === 'sub')
    check(subRowIdx >= 0, 'sub directory row missing')
    r = await request('dir', { action: 'select', index: subRowIdx, base_seq: seq })
    seq = r.seq
    r = await request('dir', { action: 'enter', base_seq: seq })
    check(r.ok === true && r.path === 'sub' &&
          r.view.views.find(x => x.id === dirViewID).listing.path === 'sub' &&
          r.view.views.find(x => x.id === dirViewID).listing.entries.some(e => e.name === 'util.go') &&
          r.view.views.find(x => x.id === dirViewID).rows.every(row => row.kind !== 'parent') &&
          r.view.views.find(x => x.id === dirViewID).rows.some(row => row.cells[ 0 ].text === 'util.go'),
          'dir enter failed: ' + JSON.stringify(r).slice(0, 280))
    seq = r.seq
    r = await request('dir', { action: 'up', base_seq: seq })
    check(r.ok === true && r.path === '.' &&
          r.view.views.find(x => x.id === dirViewID).listing.path === '.',
          'dir up failed')
    seq = r.seq
    r = await request('dir', { action: 'back', base_seq: seq })
    check(r.ok === true && r.path === 'sub', 'dir back failed: ' + JSON.stringify(r).slice(0, 250))
    seq = r.seq
    r = await request('dir', { action: 'up', base_seq: seq })
    check(r.ok === true && r.path === '.', 'dir up to root failed')
    seq = r.seq

    // Open a file from Dir in the same pane (focus switches to editable view).
    r = await request('dir', { action: 'select', index: parserRowIdx, base_seq: seq })
    seq = r.seq
    r = await request('dir', { action: 'open', open_in: 'current', base_seq: seq })
    check(r.ok === true && r.view_id, 'dir open file failed: ' + JSON.stringify(r).slice(0, 280))
    const dirOpenedFileView = r.view.views.find(x => x.id === r.view_id)
    check(dirOpenedFileView && dirOpenedFileView.kind === 'editable' &&
          dirOpenedFileView.buffer.name === 'parser.go' &&
          r.view.layout.focus === r.view_id &&
          r.view.views.find(x => x.id === dirViewID) !== undefined,
          'dir open in current pane mismatch')
    seq = r.seq

    // Focus Dir again and open a file in a split pane.
    r = await request('focus', { view: dirViewID, base_seq: seq })
    check(r.ok === true && r.view.layout.focus === dirViewID, 'focus Dir failed')
    seq = r.seq
    r = await request('dir', { action: 'select', index: parserRowIdx, base_seq: seq })
    seq = r.seq
    r = await request('dir', { action: 'open', open_in: 'split', orientation: 'horizontal', base_seq: seq })
    const hasHorizontalSplit = node => node && (node.kind === 'split' &&
      (node.orientation === 'horizontal' ||
       (node.children || []).some(hasHorizontalSplit)))
    check(r.ok === true && hasHorizontalSplit(r.view.layout.root) &&
          r.view.views.find(x => x.id === r.view_id).kind === 'editable' &&
          r.view.layout.focus === r.view_id,
          'dir open split failed: ' + JSON.stringify(r).slice(0, 280))
    seq = r.seq

    // External filesystem changes are reflected on dir refresh (create/delete/change).
    Fs.writeFileSync(Path.join(work, 'newfile.txt'), 'brand new\n', 'utf8')
    Fs.rmSync(Path.join(work, 'notes.txt'))
    Fs.appendFileSync(Path.join(work, 'parser.go'), '// appended\n', 'utf8')
    const parserSizeBefore = dirView.listing.entries.find(e => e.name === 'parser.go').size
    const parserSizeAfter = Fs.statSync(Path.join(work, 'parser.go')).size
    check(parserSizeAfter !== parserSizeBefore, 'fixture parser size should change')
    r = await request('focus', { view: dirViewID, base_seq: seq })
    check(r.ok === true, 'focus Dir for refresh failed')
    seq = r.seq
    const beforeRefreshSeq = seq
    r = await request('dir', { action: 'refresh', base_seq: seq })
    const refreshed = r.view.views.find(x => x.id === dirViewID).listing
    check(r.ok === true && r.seq === beforeRefreshSeq + 1 &&
          refreshed.entries.some(e => e.name === 'newfile.txt') &&
          refreshed.entries.every(e => e.name !== 'notes.txt') &&
          refreshed.entries.find(e => e.name === 'parser.go').size === parserSizeAfter &&
          refreshed.invalidation.mode === 'refresh' &&
          refreshed.revision > dirView.listing.revision &&
          r.view.views.find(x => x.id === dirViewID).rows.some(row => row.cells[0].text === 'newfile.txt'),
          'dir refresh did not reflect external changes: ' + JSON.stringify(refreshed))
    seq = r.seq

    // Restore parser.go size for later checks and clean external file.
    Fs.rmSync(Path.join(work, 'newfile.txt'))
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n\nfunc parse() {\n\t/* edited */\n\treturn "bad"\n}\n// appended\n', 'utf8')

    console.log('unified-check: PASS stdio surfaces/layout/Code+file/Dir/refresh semantics (seq=' + seq + ')')
  })
}

async function testSocketUnified(tempRoot) {
  const root = Path.join(tempRoot, 'socket')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  writeWork(work)
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const proc = spawn(binary, [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', 'ctx-unified-socket', '--role', 'command',
    '--opencode-fixture', fixture, '--dir-watch-interval', '0',
    '--subscribe-queue', '8', '--response-queue', '32',
  ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stderr = ''
  proc.stderr.setEncoding('utf8')
  proc.stderr.on('data', c => { stderr += c })
  const exitPromise = new Promise(resolve => proc.on('close', (code, signal) => resolve({ code, signal })))
  const clients = []
  const connect = async (role, id) => {
    const c = new SocketClient(socketPath)
    await c.connect()
    clients.push(c)
    const token = Fs.readFileSync(tokenPath, 'utf8').trim()
    const hello = await c.request({
      v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role, token, source: 'window', actor: 'window',
    })
    check(hello.ok === true, 'socket hello ' + role + ' failed: ' + JSON.stringify(hello))
    return { c, hello, token }
  }
  try {
    await waitForFile(socketPath)
    const token = Fs.readFileSync(tokenPath, 'utf8').trim()
    const A = await connect('edit', 'h-edit')
    const B = await connect('edit', 'h-win')
    const C = await connect('read-only', 'h-ro')
    let seq = A.hello.seq
    let r = await A.c.request({ v: 1, id: 'vw0', op: 'view' })
    check(r.ok === true && r.seq === seq && r.view.views.length === 3,
          'socket initial view mismatch')
    const mainView = r.view.views.find(x => x.kind === 'external-stream' &&
                                            x.external.session_id === 'ses_main')
    r = await A.c.request({ v: 1, id: 'sub-a', op: 'subscribe', since_seq: seq })
    check(r.ok === true && r.subscriber === 'sub-0', 'subscribe A failed')

    // Window B mutates (open-file) -> both clients observe the same seq/view.
    r = await B.c.request({
      v: 1, id: 'win-open', op: 'open-file', path: 'parser.go', line: 2, col: 1,
      base_seq: seq, source: 'window', actor: 'window',
    })
    check(r.ok === true && r.seq === seq + 1 && r.view.layout.focus === r.view_id,
          'socket open-file failed: ' + JSON.stringify(r).slice(0, 280))
    const newSeq = r.seq
    const fileView = r.view_id
    const ev = await A.c.waitEvent(e => e.subscriber === 'sub-0' && e.seq === newSeq,
                                   'update for open-file')
    check(ev.view.layout.focus === fileView && ev.view.views.some(x => x.id === fileView) &&
          ev.view.seq === newSeq && ev.audit && ev.audit.source === 'window',
          'subscriber update inconsistent: ' + JSON.stringify(ev).slice(0, 280))
    r = await A.c.request({ v: 1, id: 'vw1', op: 'view' })
    check(r.ok === true && r.seq === newSeq && r.view.layout.focus === fileView &&
          r.view.views.length === 4,
          'client A and B not consistent after B mutation')

    // Read-only role: all surface/layout/code/dir mutations fail capability_denied.
    r = await C.c.request({ v: 1, id: 'ro-sub', op: 'subscribe', since_seq: newSeq })
    check(r.ok === true && r.subscriber === 'sub-1', 'read-only subscribe failed')
    for (const [ op, fields ] of [
      [ 'focus', { session: 'ses_main' } ],
      [ 'tab', { action: 'select', view: mainView.id } ],
      [ 'pane', { action: 'split', orientation: 'vertical', view: mainView.id } ],
      [ 'view-scroll', { view: mainView.id, dy: 1 } ],
      [ 'open-file', { path: 'parser.go', line: 1 } ],
      [ 'open-dir', { path: '.' } ],
      [ 'dir', { action: 'refresh' } ],
      [ 'code-prompt', { session: 'ses_main', text: 'x' } ],
      [ 'code-steer', { session: 'ses_main', text: 'x' } ],
      [ 'code-interrupt', { session: 'ses_main' } ],
      [ 'code-permission', { session: 'ses_main', decision: 'reject' } ],
    ]) {
      const res = await C.c.request({ v: 1, id: 'ro-' + op, op, ...fields, base_seq: newSeq })
      check(res.ok === false && res.code === 'capability_denied' &&
            res.role === 'read-only' && res.seq === newSeq,
            'read-only ' + op + ' not denied: ' + JSON.stringify(res).slice(0, 220))
    }
    r = await C.c.request({
      v: 1, id: 'ro-type', op: 'apply', event: [ 'type', 'X' ], base_seq: newSeq,
    })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === newSeq,
          'read-only apply type not denied')
    r = await A.c.request({
      v: 1, id: 'ed-shell', op: 'apply', event: [ 'inject', 'shell', 's1', 'id\n' ],
      base_seq: newSeq,
    })
    check(r.ok === false && r.code === 'capability_denied' && r.capability === 'shell' &&
          r.seq === newSeq, 'shell capability not default-denied for edit role')
    r = await C.c.request({ v: 1, id: 'ro-view', op: 'view' })
    check(r.ok === true && r.seq === newSeq && r.view.layout.focus === fileView,
          'read-only denials mutated context')

    // Edit role code semantic op forwarded + broadcast.
    r = await A.c.request({
      v: 1, id: 'ed-perm', op: 'code-permission', session: 'ses_main',
      request_id: 'perm_1', decision: 'reject', base_seq: newSeq,
      source: 'agent', actor: 'agent:ses_unified',
    })
    check(r.ok === true && r.action === 'permission.reply' && r.seq === newSeq + 1,
          'edit role code-permission failed: ' + JSON.stringify(r).slice(0, 260))
    const permSeq = r.seq
    const ev2 = await A.c.waitEvent(e => e.subscriber === 'sub-0' && e.seq === permSeq,
                                    'update for permission')
    check(ev2.view.views.find(x => x.id === mainView.id).external.permissions.length === 0,
          'permission answer update missing')
    const roEv = await C.c.waitEvent(e => e.subscriber === 'sub-1' && e.seq === permSeq,
                                     'ro update for permission')
    check(roEv.view.seq === permSeq, 'read-only subscriber inconsistent seq')
    seq = permSeq

    // Detach all windows/clients: context survives; a new client sees same state.
    for (const c of clients.splice(0))
      await c.close()
    await sleep(40)
    check(proc.exitCode == null, 'service exited on client detach')
    const D = await connect('read-only', 'h-again')
    r = await D.c.request({ v: 1, id: 'again', op: 'view' })
    check(r.ok === true && r.seq === seq && r.view.layout.focus === fileView &&
          r.view.views.length === 4 && r.view.domain.workspace.kind === 'workspace',
          'reattach view mismatch after detach')
    // Command role sees adapter stats and cleanly quits.
    const E = await connect('command', 'h-cmd')
    r = await E.c.request({ v: 1, id: 'life', op: 'lifecycle', action: 'status' })
    check(r.ok === true && r.lifecycle === 'running' && r.adapter === 'fake-opencode' &&
          r.adapter_calls >= 1, 'lifecycle adapter status mismatch: ' + JSON.stringify(r))
    const adapterCalls = r.adapter_calls
    r = await E.c.request({ v: 1, id: 'quit', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'quit failed')
    const exit = await exitPromise
    check(exit.code === 0, 'socket service exit code=' + exit.code + ' stderr=' + stderr.trim())
    check(!Fs.existsSync(socketPath) && !Fs.existsSync(tokenPath), 'socket/token not cleaned up')
    const allLogs = stderr
    check(!allLogs.includes(token), 'token leaked in service stderr')
    console.log('unified-check: PASS socket roles/multi-client/detach/quit (seq=' + seq +
                ', adapter_calls=' + adapterCalls + ')')
  }
  catch (err) {
    if (proc.exitCode == null) {
      proc.kill('SIGKILL')
      await exitPromise.catch(() => {})
    }
    throw err
  }
  finally {
    for (const c of clients)
      await c.close().catch(() => {})
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  if (!Fs.existsSync(fixture))
    fail('missing fixture ' + fixture)
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-unified-check-'))
  const t0 = nowMs()
  try {
    await testStdioUnified(tempRoot)
    await testSocketUnified(tempRoot)
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
  console.log('unified-check: PASS all M3-T6 unified surface/layout/Code/Dir checks in ' +
              (nowMs() - t0) + 'ms')
}

try {
  await main()
}
catch (err) {
  console.error('unified-check: FAIL ' + String(err?.stack || err))
  Process.exit(1)
}
