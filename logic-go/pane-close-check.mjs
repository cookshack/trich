#!/usr/bin/env node

// M7-T9 service pane close/max acceptance check (stdio + socket v1 service,
// canonical v0 scenario parity). Covers split layouts, close active/other/
// named panes with parent-split collapse and deterministic sibling focus/active
// tab fallback, last-pane rejection no mutation/seq, max (named target,
// active preserve, single-pane no-op), unknown/stale/read-only errors, detached
// editable/Dir/Code view preservation and reopen, restore-save/reload of
// existing and post-close layouts, canonical state/frame contract/parity, and
// token non-leak. Node stdlib only; accepts the service binary path.
//
// Terms: Electron Bred frame = vertical split/side-by-side column; pane =
// horizontal split/stacked row. The service wire schema stays kind:"pane" leaf
// and kind:"split" orientation "vertical"|"horizontal" compatible.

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
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const sliceDir = Path.join(repoRoot, 'slice')
const fixture = Path.join(logicDir, 'fixtures', 'opencode-session.events.jsonl')

const ALPHA_TEXT = 'alpha-one\nalpha-two\n'
const BETA_TEXT = 'beta-one\n'
const GAMMA_TEXT = 'gamma-one\n'
const DELTA_TEXT = 'delta-one\n'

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

function raceTimeout(promise, ms, onTimeout) {
  let timer
  const deadline = new Promise((resolve, reject) => {
    timer = setTimeout(() => {
      if (typeof onTimeout == 'function') {
        try {
          onTimeout()
        }
        catch (err) {
          reject(err)
        }
      }
      else {
        resolve(onTimeout)
      }
    }, ms)
  })
  return Promise.race([ promise, deadline ]).finally(() => clearTimeout(timer))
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

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-pane-close-' + name + '-'))
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'alpha.txt'), ALPHA_TEXT, 'utf8')
  Fs.writeFileSync(Path.join(work, 'beta.txt'), BETA_TEXT, 'utf8')
  Fs.writeFileSync(Path.join(work, 'gamma.txt'), GAMMA_TEXT, 'utf8')
  Fs.writeFileSync(Path.join(work, 'delta.txt'), DELTA_TEXT, 'utf8')
}

function assertFilesUnchanged(work, label) {
  check(Fs.readFileSync(Path.join(work, 'alpha.txt'), 'utf8') === ALPHA_TEXT,
    label + ': alpha.txt bytes changed')
  check(Fs.readFileSync(Path.join(work, 'beta.txt'), 'utf8') === BETA_TEXT,
    label + ': beta.txt bytes changed')
  check(Fs.readFileSync(Path.join(work, 'gamma.txt'), 'utf8') === GAMMA_TEXT,
    label + ': gamma.txt bytes changed')
  check(Fs.readFileSync(Path.join(work, 'delta.txt'), 'utf8') === DELTA_TEXT,
    label + ': delta.txt bytes changed')
}

function editableView(view, name) {
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
    v.buffer.name === name)
}

function sessionView(view, sessionID) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionID)
}

function paneTabs(pane) {
  return pane && pane.view ? [ pane.view ] : []
}

function collectPaneNodes(node, out = []) {
  if (!node)
    return out
  if (node.kind === 'pane') {
    out.push(node)
    return out
  }
  for (const child of node.children || [])
    collectPaneNodes(child, out)
  return out
}

function layoutPanes(view) {
  return collectPaneNodes(view.layout && view.layout.root)
}

function layoutPane(view, id) {
  return layoutPanes(view).find(p => p.id === id)
}

// Verify there are no dangling layout refs in the area-tab model: panes show
// one view (no per-pane tab fields), history/focus reference real views, the
// layout exposes area-level tabs/active pointers, active_pane exists, and
// non-empty focus is shown by the active pane.
function assertLayoutValid(view, label) {
  check(view && view.layout && view.layout.root, label + ': missing layout root')
  const viewIds = new Set(view.views.map(v => v.id))
  const panes = layoutPanes(view)

  check(panes.length >= 1, label + ': layout has no panes')
  const ids = new Set()

  for (const p of panes) {
    check(typeof p.id === 'string' && p.id !== '', label + ': pane missing id')
    check(ids.has(p.id) === false, label + ': duplicate pane id ' + p.id)
    ids.add(p.id)
    check(!Object.prototype.hasOwnProperty.call(p, 'tabs') &&
      !Object.prototype.hasOwnProperty.call(p, 'active_tab') &&
      !Object.prototype.hasOwnProperty.call(p, 'active_tab_index'),
      label + ': pane ' + p.id + ' still exposes per-pane tab fields')
    if (p.view) {
      check(typeof p.view === 'string' && viewIds.has(p.view),
        label + ': pane ' + p.id + ' view ' + p.view + ' is missing from views')
    }
    for (const h of p.history || []) {
      check(viewIds.has(h),
        label + ': pane ' + p.id + ' history ref ' + h + ' is missing from views')
    }
  }
  const tabs = view.layout.tabs || []

  if (tabs.length > 0) {
    const tabIds = new Set()

    check(Number.isInteger(view.layout.active_tab_index) &&
      view.layout.active_tab_index >= 0 &&
      view.layout.active_tab_index < tabs.length,
      label + ': active_tab_index ' + JSON.stringify(view.layout.active_tab_index) +
      ' out of range for ' + tabs.length + ' area tabs')
    const activeTab = tabs[view.layout.active_tab_index]

    check(activeTab && activeTab.id === view.layout.active_tab,
      label + ': active_tab ' + JSON.stringify(view.layout.active_tab) +
      ' does not match active_tab_index')
    for (const t of tabs) {
      check(typeof t.id === 'string' && t.id !== '', label + ': area tab missing id')
      check(!tabIds.has(t.id), label + ': duplicate area tab id ' + t.id)
      tabIds.add(t.id)
      if (t.view)
        check(viewIds.has(t.view), label + ': area tab view ' + t.view + ' missing')
    }
  } else {
    check(!view.layout.active_tab && view.layout.active_tab_index === undefined,
      label + ': 0-tab area has active_tab metadata')
  }
  check(!!view.layout.active_pane && ids.has(view.layout.active_pane),
    label + ': active_pane dangling ' + JSON.stringify(view.layout.active_pane))
  const active = panes.find(p => p.id === view.layout.active_pane)
  const focus = view.layout.focus || ''

  if (focus !== '') {
    check(viewIds.has(focus), label + ': focus dangling ' + focus)
    check(active && active.view === focus,
      label + ': focus ' + focus + ' is not the active pane view (' +
      (active && active.view) + ')')
  }
  // Every split must have binary children and valid orientation.
  ;(function walk(n) {
    if (!n || n.kind === 'pane')
      return
    check(n.kind === 'split', label + ': invalid layout node kind ' + n.kind)
    check(n.orientation === 'vertical' || n.orientation === 'horizontal',
      label + ': invalid split orientation ' + n.orientation)
    check(Array.isArray(n.children) && n.children.length === 2,
      label + ': split must have 2 children')
    for (const c of n.children)
      walk(c)
  })(view.layout.root)
  return panes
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

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.events = []
    this.waiters = []
    this.allRaw = []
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
        this.allRaw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON socket line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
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
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(item)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(w => pred(w.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred: l => pred(l.value),
        rejectFatal: opts.rejectFatal === true,
        resolve: item => { clearTimeout(timer); resolve(item) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.socket.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })

    return item.value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(
      v => v && v.type === 'event' && pred(v),
      description || 'event', timeoutMs, { rejectFatal: true })

    return item.value
  }

  destroy() {
    this.socket.destroy()
  }
}

function helloFields(role = 'edit', extra = {}) {
  return { protocol: 'trich-context', protocol_version: 1, role, ...extra }
}

async function openStdio(work, opts = {}) {
  const role = opts.role || 'edit'
  const contextID = opts.contextID || 'ctx-pane-close'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', contextID,
    '--role', role,
    '--dir-watch-interval', '0',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.fixture)
    args.push('--opencode-fixture', opts.fixture)
  const s = new StdioSession(args)
  let counter = 0
  const request = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await request('hello', helloFields(role))

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { s, request, hello }
}

function contractCheck(tempDir, label, stateResp) {
  const statePath = Path.join(tempDir, label + '.state')
  const framePath = Path.join(tempDir, label + '.frame')

  Fs.writeFileSync(statePath, stateResp.state, 'utf8')
  Fs.writeFileSync(framePath, stateResp.frame, 'utf8')
  const r = spawnSync(Process.execPath, [ contractScript, 'check', statePath, framePath ], {
    cwd: repoRoot, encoding: 'utf8',
  })

  check(r.status === 0, label + ' canonical contract failed: ' +
    (r.stderr || r.stdout || '').trim())
}

async function testCloseErrorsAndTargets(root) {
  const work = Path.join(root, 'close-work')

  writeWork(work)
  const svc = await openStdio(work, { contextID: 'ctx-pane-close-targets' })

  try {
    let seq = svc.hello.seq
    let r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })

    check(r.ok === true && r.seq === seq + 1, 'open alpha failed: ' +
      JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const alphaID = r.view_id

    r = await svc.request('open-file', {
      base: 'workspace', path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    check(r.ok === true, 'open beta split failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const betaID = r.view_id

    r = await svc.request('open-file', {
      base: 'workspace', path: 'gamma.txt', open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    check(r.ok === true, 'open gamma split failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const gammaID = r.view_id
    let panes = assertLayoutValid(r.view, 'setup three panes')

    check(panes.length === 3 &&
      r.view.layout.root.kind === 'split' &&
      r.view.layout.root.orientation === 'vertical' &&
      r.view.layout.root.children[ 1 ].kind === 'split' &&
      r.view.layout.root.children[ 1 ].orientation === 'horizontal' &&
      r.view.layout.active_pane === 'pane-2' &&
      r.view.layout.focus === gammaID,
      'setup nested split layout mismatch: ' + JSON.stringify(r.view.layout))

    const stateBeforeErrors = await svc.request('state')
    const viewBeforeErrors = await svc.request('view')
    const seqBeforeErrors = seq

    const errorCases = [
      [ 'bogus-action', { action: 'bogus' }, 'invalid_request' ],
      [ 'close-unknown-pane', { action: 'close', pane: 'pane-999' }, 'pane_not_found' ],
      [ 'close-bad-pane-type', { action: 'close', pane: 123 }, 'invalid_request' ],
      [ 'close-missing-view', { action: 'close', view: 'view-999' }, 'view_not_found' ],
      [ 'close-missing-session', { action: 'close', session: 'ses_missing' }, 'session_not_found' ],
      [ 'max-unknown-pane', { action: 'max', pane: 'pane-999' }, 'pane_not_found' ],
      [ 'max-bad-pane-type', { action: 'max', pane: 123 }, 'invalid_request' ],
    ]

    for (const [ label, fields, wantCode ] of errorCases) {
      r = await svc.request('pane', { ...fields, base_seq: seq })
      check(r.ok === false && r.code === wantCode && r.seq === seq,
        label + ' error mismatch: want ' + wantCode + ' got ' +
        JSON.stringify(r).slice(0, 300))
    }
    r = await svc.request('pane', { action: 'close', base_seq: seq - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq &&
      r.current_seq === seq && r.base_seq === seq - 1,
      'stale close mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('pane', { action: 'max', base_seq: seq - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq &&
      r.current_seq === seq && r.base_seq === seq - 1,
      'stale max mismatch: ' + JSON.stringify(r).slice(0, 300))

    let st = await svc.request('state')
    let vw = await svc.request('view')

    check(st.seq === seq && st.state === stateBeforeErrors.state &&
      st.frame === stateBeforeErrors.frame,
      'pane error cases mutated canonical state/frame/seq')
    check(JSON.stringify(vw.view.layout) === JSON.stringify(viewBeforeErrors.view.layout) &&
      vw.seq === seq, 'pane error cases mutated layout')
    check(seqBeforeErrors === seq, 'pane error cases bumped seq')

    // Close a non-active named pane via path target: parent root split collapses
    // to its horizontal sibling split; active pane/focus and canonical
    // state/frame stay unchanged; alpha buffer/file are preserved.
    const stateBeforeNonActive = await svc.request('state')

    r = await svc.request('pane', { action: 'close', path: 'alpha.txt', base_seq: seq })
    check(r.ok === true && r.action === 'close' && r.seq === seq + 1 &&
      r.closed_pane === 'pane-0' && r.closed_panes.join(',') === 'pane-0' &&
      r.pane === 'pane-2' && r.focus === gammaID && r.changed === true,
      'close non-active via path mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    panes = assertLayoutValid(r.view, 'close non-active')
    check(r.view.layout.root.kind === 'split' &&
      r.view.layout.root.orientation === 'horizontal' &&
      panes.map(p => p.id).join(',') === 'pane-1,pane-2' &&
      r.view.layout.active_pane === 'pane-2' &&
      r.view.layout.focus === gammaID,
      'close non-active collapse mismatch: ' + JSON.stringify(r.view.layout))
    check(editableView(r.view, 'alpha.txt') &&
      editableView(r.view, 'alpha.txt').id === alphaID &&
      editableView(r.view, 'alpha.txt').buffer.text === ALPHA_TEXT,
      'closed pane editable view/buffer was deleted')
    check(panes.every(p => paneTabs(p).includes(alphaID) === false),
      'closed pane tab remained in layout')
    st = await svc.request('state')
    check(st.state === stateBeforeNonActive.state &&
      st.frame === stateBeforeNonActive.frame,
      'closing non-active pane changed canonical state/frame')
    contractCheck(root, 'close-nonactive', st)
    assertFilesUnchanged(work, 'close non-active')

    // Close the active pane via view target: parent horizontal split collapses
    // to sibling pane-1 and focus follows its active tab (beta).
    r = await svc.request('pane', { action: 'close', view: gammaID, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.closed_pane === 'pane-2' &&
      r.closed_panes.join(',') === 'pane-2' && r.pane === 'pane-1' &&
      r.focus === betaID,
      'close active via view mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    assertLayoutValid(r.view, 'close active')
    check(r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.id === 'pane-1' &&
      paneTabs(r.view.layout.root).join(',') === betaID &&
      r.view.layout.root.view === betaID &&
      r.view.layout.active_pane === 'pane-1' &&
      r.view.layout.focus === betaID,
      'close active collapse/focus mismatch: ' + JSON.stringify(r.view.layout))
    check(editableView(r.view, 'gamma.txt') &&
      editableView(r.view, 'gamma.txt').buffer.text === GAMMA_TEXT,
      'closed active pane editable view/buffer was deleted')
    st = await svc.request('state')
    contractCheck(root, 'close-active', st)
    check(st.state.includes('alpha.txt') && st.state.includes('beta.txt') &&
      st.state.includes('gamma.txt'), 'closing pane dropped a buffer from state')
    assertFilesUnchanged(work, 'close active')

    // A detached (already closed) view is not in a pane: close/max reject it
    // with pane_not_found without mutation/seq.
    const stateBeforeDetached = await svc.request('state')
    const viewBeforeDetached = await svc.request('view')

    r = await svc.request('pane', { action: 'close', view: gammaID, base_seq: seq })
    check(r.ok === false && r.code === 'pane_not_found' && r.seq === seq,
      'detached view close error mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('pane', { action: 'max', view: gammaID, base_seq: seq })
    check(r.ok === false && r.code === 'pane_not_found' && r.seq === seq,
      'detached view max error mismatch: ' + JSON.stringify(r).slice(0, 300))
    st = await svc.request('state')
    const vwDetached = await svc.request('view')

    check(st.seq === seq && st.state === stateBeforeDetached.state &&
      st.frame === stateBeforeDetached.frame &&
      JSON.stringify(vwDetached.view.layout) ===
      JSON.stringify(viewBeforeDetached.view.layout),
      'detached view target errors mutated state/layout/seq')

    // Closed editable view can be reopened through the existing focus path.
    r = await svc.request('focus', { view: alphaID, base_seq: seq })
    check(r.ok === true && r.focus === alphaID && r.pane === 'pane-1' &&
      r.seq === seq + 1, 'reopen closed alpha view failed: ' +
      JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'reopen closed alpha')
    check(layoutPane(r.view, 'pane-1').view === alphaID &&
      r.view.layout.root.id === 'pane-1' &&
      r.view.layout.tabs.length === 1 &&
      r.view.layout.tabs[0].view === alphaID,
      'reopened alpha tab mismatch: ' + JSON.stringify(r.view.layout))
    check(editableView(r.view, 'alpha.txt').buffer.text === ALPHA_TEXT,
      'reopened alpha buffer text changed')

    // Last-pane close is a structured error with no mutation/seq bump.
    const stateBeforeLast = await svc.request('state')
    const viewBeforeLast = await svc.request('view')

    r = await svc.request('pane', { action: 'close', base_seq: seq })
    check(r.ok === false && r.code === 'last_pane' && r.seq === seq &&
      r.pane === 'pane-1', 'last pane close error mismatch: ' +
      JSON.stringify(r).slice(0, 300))
    r = await svc.request('pane', { action: 'close', pane: 'pane-1', base_seq: seq })
    check(r.ok === false && r.code === 'last_pane' && r.seq === seq,
      'named last pane close error mismatch: ' + JSON.stringify(r).slice(0, 300))
    st = await svc.request('state')
    vw = await svc.request('view')
    check(st.seq === seq && st.state === stateBeforeLast.state &&
      st.frame === stateBeforeLast.frame,
      'last pane close mutated canonical state/frame/seq')
    check(JSON.stringify(vw.view.layout) === JSON.stringify(viewBeforeLast.view.layout),
      'last pane close mutated layout')
    assertFilesUnchanged(work, 'last pane close')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS close errors/targets/collapse/focus/last_pane/reopen')
}

async function testNestedActiveClose(root) {
  const work = Path.join(root, 'nested-work')

  writeWork(work)
  const svc = await openStdio(work, { contextID: 'ctx-pane-close-nested' })

  try {
    let seq = svc.hello.seq
    let r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })

    seq = r.seq
    const alphaID = r.view_id
    r = await svc.request('open-file', {
      base: 'workspace', path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    seq = r.seq
    r = await svc.request('open-file', {
      base: 'workspace', path: 'gamma.txt', open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    seq = r.seq
    check(r.ok === true, 'nested setup failed: ' + JSON.stringify(r).slice(0, 300))
    const gammaID = r.view_id

    // Close active leaf pane-2: collapse only the nested horizontal split to
    // its sibling pane-1; the outer vertical split remains [pane-0, pane-1].
    r = await svc.request('pane', { action: 'close', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.closed_pane === 'pane-2' &&
      r.pane === 'pane-1' && r.focus !== gammaID,
      'nested active close mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    let panes = assertLayoutValid(r.view, 'nested close')

    check(r.view.layout.root.kind === 'split' &&
      r.view.layout.root.orientation === 'vertical' &&
      r.view.layout.root.children.every(c => c.kind === 'pane') &&
      panes.map(p => p.id).join(',') === 'pane-0,pane-1' &&
      r.view.layout.active_pane === 'pane-1' &&
      r.view.layout.focus === layoutPane(r.view, 'pane-1').view,
      'nested active close collapse mismatch: ' + JSON.stringify(r.view.layout))

    // Close the next active pane-1: outer vertical split collapses to pane-0.
    r = await svc.request('pane', { action: 'close', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.closed_pane === 'pane-1' &&
      r.pane === 'pane-0' && r.focus === alphaID,
      'second active close mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    assertLayoutValid(r.view, 'second close')
    check(r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.id === 'pane-0' &&
      r.view.layout.active_pane === 'pane-0' &&
      r.view.layout.focus === alphaID &&
      r.view.layout.root.view === alphaID,
      'second active close focus mismatch: ' + JSON.stringify(r.view.layout))

    // Single-pane max is a no-op success: no mutation, no seq bump/publish.
    const stateBefore = await svc.request('state')
    const viewBefore = await svc.request('view')

    r = await svc.request('pane', { action: 'max', base_seq: seq })
    check(r.ok === true && r.action === 'max' && r.changed === false &&
      r.pane === 'pane-0' && r.focus === alphaID && r.seq === seq &&
      Array.isArray(r.closed_panes) && r.closed_panes.length === 0,
      'single-pane max no-op mismatch: ' + JSON.stringify(r).slice(0, 300))
    let st = await svc.request('state')
    let vw = await svc.request('view')

    check(st.state === stateBefore.state && st.frame === stateBefore.frame &&
      st.seq === seq &&
      JSON.stringify(vw.view.layout) === JSON.stringify(viewBefore.view.layout),
      'single-pane max no-op mutated state/layout/seq')
    contractCheck(root, 'max-noop', st)
    assertFilesUnchanged(work, 'max no-op')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS nested active collapse + single-pane max no-op')
}

async function testEmptyNeighborFallback(root) {
  const work = Path.join(root, 'empty-neighbor-work')

  writeWork(work)
  const svc = await openStdio(work, { contextID: 'ctx-pane-close-empty' })

  try {
    let seq = svc.hello.seq
    // Split an empty pane (no view target) -> two empty panes, active pane-1.
    let r = await svc.request('pane', {
      action: 'split', orientation: 'vertical', base_seq: seq,
    })

    check(r.ok === true && r.pane === 'pane-1' && r.focus === '' &&
      r.seq === seq + 1 && layoutPanes(r.view).length === 2,
      'empty split setup mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'empty split setup')

    r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })
    check(r.ok === true, 'empty neighbor open alpha failed')
    seq = r.seq
    const alphaID = r.view_id
    assertLayoutValid(r.view, 'empty neighbor setup')
    check(r.view.layout.active_pane === 'pane-1' &&
      r.view.layout.focus === alphaID &&
      paneTabs(layoutPane(r.view, 'pane-0')).length === 0,
      'empty neighbor setup layout mismatch: ' + JSON.stringify(r.view.layout))

    // Closing active pane-1 collapses to the empty sibling pane-0: focus falls
    // back deterministically to "" (no dangling active_tab/focus), alpha stays
    // detached and can be reopened.
    r = await svc.request('pane', { action: 'close', base_seq: seq })
    check(r.ok === true && r.closed_pane === 'pane-1' && r.pane === 'pane-0' &&
      r.focus === '' && r.seq === seq + 1,
      'empty neighbor close mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'empty neighbor close')
    const rootPane = r.view.layout.root

    check(rootPane.kind === 'pane' && rootPane.id === 'pane-0' &&
      paneTabs(rootPane).length === 0 && !rootPane.view &&
      r.view.layout.active_pane === 'pane-0' && r.view.layout.focus === '',
      'empty neighbor fallback layout mismatch: ' + JSON.stringify(rootPane))
    check(editableView(r.view, 'alpha.txt') &&
      editableView(r.view, 'alpha.txt').id === alphaID &&
      editableView(r.view, 'alpha.txt').buffer.text === ALPHA_TEXT,
      'empty neighbor close deleted alpha view/buffer')
    assertFilesUnchanged(work, 'empty neighbor close')

    r = await svc.request('focus', { view: alphaID, base_seq: seq })
    check(r.ok === true && r.focus === alphaID && r.pane === 'pane-0' &&
      r.seq === seq + 1, 'empty neighbor reopen alpha failed: ' +
      JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'empty neighbor reopen')
    check(paneTabs(layoutPane(r.view, 'pane-0')).join(',') === alphaID &&
      layoutPane(r.view, 'pane-0').view === alphaID,
      'empty neighbor reopened alpha tab mismatch')
    const st = await svc.request('state')

    contractCheck(root, 'empty-neighbor', st)
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS empty-neighbor active_tab/focus fallback + reopen')
}

async function testMax(root) {
  const work = Path.join(root, 'max-work')

  writeWork(work)
  // Named target: keep non-active pane-0 (alpha + its history) while closing
  // the other split panes; other area tabs stay untouched.
  let svc = await openStdio(work, { contextID: 'ctx-pane-close-max-named' })

  try {
    let seq = svc.hello.seq
    let r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })

    seq = r.seq
    const alphaID = r.view_id
    r = await svc.request('open-file', {
      base: 'workspace', path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    seq = r.seq
    r = await svc.request('open-file', {
      base: 'workspace', path: 'gamma.txt', open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    seq = r.seq
    const gammaID = r.view_id
    r = await svc.request('open-file', { base: 'workspace', path: 'delta.txt', base_seq: seq })
    seq = r.seq
    const deltaID = r.view_id
    // open-file replaces the active pane (gamma) with delta in the single
    // implicit area; gamma stays live detached in views/ring.
    check(r.ok === true && layoutPanes(r.view).length === 3 &&
      r.view.layout.active_pane === 'pane-2' &&
      r.view.layout.focus === deltaID && r.view.layout.tabs.length === 1 &&
      r.view.layout.tabs[0].view === deltaID &&
      editableView(r.view, 'gamma.txt') != null,
      'max setup mismatch: ' + JSON.stringify(r.view.layout))

    r = await svc.request('pane', {
      action: 'max', pane: 'pane-0', base_seq: seq,
    })
    check(r.ok === true && r.action === 'max' && r.changed === true &&
      r.seq === seq + 1 && r.pane === 'pane-0' && r.focus === alphaID &&
      r.closed_panes.join(',') === 'pane-1,pane-2',
      'named max mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    assertLayoutValid(r.view, 'named max')
    const rootPane = r.view.layout.root

    check(rootPane.kind === 'pane' && rootPane.id === 'pane-0' &&
      rootPane.view === alphaID &&
      (rootPane.history || []).join(',') === alphaID &&
      rootPane.history_index === 0 &&
      r.view.layout.active_pane === 'pane-0' &&
      r.view.layout.focus === alphaID &&
      r.view.layout.tabs.length === 1 &&
      r.view.layout.tabs[0].id === 'tab-0' &&
      r.view.layout.tabs[0].view === alphaID &&
      r.view.layout.tab_bar_hidden === true,
      'named max kept target view/history/focus mismatch: ' +
      JSON.stringify(r.view.layout))
    check(layoutPanes(r.view).length === 1,
      'named max left extra panes')
    check(editableView(r.view, 'beta.txt') &&
      editableView(r.view, 'gamma.txt') &&
      editableView(r.view, 'delta.txt') &&
      editableView(r.view, 'beta.txt').buffer.text === BETA_TEXT &&
      editableView(r.view, 'gamma.txt').buffer.text === GAMMA_TEXT &&
      editableView(r.view, 'delta.txt').buffer.text === DELTA_TEXT,
      'named max deleted closed-pane views/buffers or other tab')
    const st = await svc.request('state')

    contractCheck(root, 'max-named', st)
    assertFilesUnchanged(work, 'named max')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  // Active target: max with no target keeps the active pane/view/focus.
  svc = await openStdio(work, { contextID: 'ctx-pane-close-max-active' })
  try {
    let seq = svc.hello.seq
    let r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })

    seq = r.seq
    r = await svc.request('open-file', {
      base: 'workspace', path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    seq = r.seq
    const betaID = r.view_id
    r = await svc.request('open-file', {
      base: 'workspace', path: 'gamma.txt', open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    seq = r.seq
    const gammaID = r.view_id

    check(r.view.layout.active_pane === 'pane-2' &&
      r.view.layout.focus === gammaID &&
      layoutPane(r.view, 'pane-2').view === gammaID &&
      layoutPanes(r.view).length === 3,
      'max active setup mismatch: ' + JSON.stringify(r.view.layout))

    r = await svc.request('pane', { action: 'max', base_seq: seq })
    check(r.ok === true && r.changed === true && r.seq === seq + 1 &&
      r.pane === 'pane-2' && r.focus === gammaID &&
      r.closed_panes.join(',') === 'pane-0,pane-1',
      'active max mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    assertLayoutValid(r.view, 'active max')
    const rootPane = r.view.layout.root

    check(rootPane.kind === 'pane' && rootPane.id === 'pane-2' &&
      rootPane.view === gammaID &&
      (rootPane.history || []).join(',') === gammaID &&
      rootPane.history_index === 0 &&
      r.view.layout.active_pane === 'pane-2' &&
      r.view.layout.focus === gammaID &&
      r.view.layout.tabs.length === 1 &&
      r.view.layout.tabs[0].view === gammaID,
      'active max did not preserve target view/focus: ' +
      JSON.stringify(r.view.layout))
    check(editableView(r.view, 'alpha.txt') &&
      editableView(r.view, 'beta.txt') &&
      editableView(r.view, 'alpha.txt').buffer.text === ALPHA_TEXT &&
      editableView(r.view, 'beta.txt').buffer.text === BETA_TEXT,
      'active max deleted other-pane view/buffer')
    assertFilesUnchanged(work, 'active max')
    const st = await svc.request('state')

    contractCheck(root, 'max-active', st)
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS max named/active target preservation + deterministic closed order')
}

async function testDirAndCodeReopen(root) {
  const work = Path.join(root, 'reopen-work')

  writeWork(work)
  // Dir listing in a closed pane remains valid and reopens through open-dir.
  let svc = await openStdio(work, { contextID: 'ctx-pane-close-dir' })

  try {
    let seq = svc.hello.seq
    let r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })

    seq = r.seq
    const alphaID = r.view_id
    r = await svc.request('open-dir', {
      base: 'workspace', path: '.', open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    check(r.ok === true, 'open-dir split failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const listingID = r.view_id

    assertLayoutValid(r.view, 'dir setup')
    check(layoutPanes(r.view).length === 2 &&
      r.view.layout.active_pane === 'pane-1' &&
      r.view.layout.focus === listingID,
      'dir split layout mismatch: ' + JSON.stringify(r.view.layout))

    r = await svc.request('pane', { action: 'close', base_seq: seq })
    check(r.ok === true && r.closed_pane === 'pane-1' && r.pane === 'pane-0' &&
      r.focus === alphaID && r.seq === seq + 1,
      'close dir pane failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'after dir close')
    let listingView = r.view.views.find(v => v.id === listingID)

    check(listingView && listingView.kind === 'listing' && listingView.listing &&
      listingView.listing.path === '.',
      'closed Dir view deleted or invalid: ' + JSON.stringify(listingView).slice(0, 300))

    // Reopen the detached listing via existing open-dir current path: it
    // replaces the active pane in place (no new tab/bar); alpha stays live
    // detached in views/ring.
    r = await svc.request('open-dir', { base: 'workspace', path: '.', base_seq: seq })
    check(r.ok === true && r.view_id === listingID && r.seq === seq + 1,
      'reopen closed Dir view failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'reopen dir')
    const reopenedPane = r.view.layout.active_pane

    check(r.view.layout.tabs.length === 1 &&
      r.view.layout.active_tab_index === 0 &&
      r.view.layout.tab_bar_hidden === true &&
      r.view.layout.root.id === reopenedPane &&
      r.view.layout.root.view === listingID &&
      r.view.layout.tabs[0].view === listingID &&
      r.view.layout.focus === listingID &&
      editableView(r.view, 'alpha.txt') != null,
      'reopened Dir single-area mismatch: ' + JSON.stringify(r.view.layout))

    // Split it out again and close via dir target field.
    r = await svc.request('open-dir', {
      base: 'workspace', path: '.', open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    check(r.ok === true && r.seq === seq + 1,
      'split reopened Dir view failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'dir split again')
    const splitListingPane = r.view.layout.active_pane

    check(layoutPanes(r.view).length === 2 &&
      splitListingPane !== reopenedPane &&
      r.view.layout.focus === listingID &&
      r.view.layout.root.orientation === 'horizontal',
      'second dir split layout mismatch: ' + JSON.stringify(r.view.layout))

    r = await svc.request('pane', { action: 'close', dir: '.', base_seq: seq })
    check(r.ok === true && r.closed_pane === splitListingPane &&
      r.pane === reopenedPane && r.focus === listingID && r.seq === seq + 1,
      'close via dir target failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'close dir target')
    check(r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.id === reopenedPane &&
      r.view.layout.root.view === listingID &&
      r.view.layout.tabs.length === 1 &&
      r.view.layout.tabs[0].view === listingID,
      'close dir target source pane mismatch: ' +
      JSON.stringify(r.view.layout))
    listingView = r.view.views.find(v => v.id === listingID)
    check(listingView && listingView.listing,
      'closed dir-target listing view was deleted')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }

  // External Code session state survives pane close and reopens via focus.
  svc = await openStdio(work, {
    contextID: 'ctx-pane-close-code', fixture,
  })

  try {
    let seq = svc.hello.seq
    let r = await svc.request('view')

    check(r.ok === true, 'code initial view failed')
    const main0 = sessionView(r.view, 'ses_main')

    check(main0 && main0.external, 'fixture ses_main view missing')
    const mainID = main0.id
    const permissionsBefore = JSON.stringify(main0.external.permissions)

    r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })
    check(r.ok === true, 'code setup open alpha failed')
    seq = r.seq
    const alphaID = r.view_id
    const alphaPane = r.view.layout.active_pane
    r = await svc.request('pane', {
      action: 'split', orientation: 'vertical', session: 'ses_main', base_seq: seq,
    })
    const codeSplitPane = r.pane
    check(r.ok === true && codeSplitPane !== alphaPane && r.focus === mainID &&
      r.seq === seq + 1, 'split code session failed: ' +
      JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'code split')

    r = await svc.request('pane', {
      action: 'close', session: 'ses_main', base_seq: seq,
    })
    check(r.ok === true && r.closed_pane === codeSplitPane && r.pane === alphaPane &&
      r.focus === alphaID && r.seq === seq + 1,
      'close code session pane failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'after code close')
    // The fixture main Code view was already detached when open-file replaced
    // the active pane; removed tab close is a structured unsupported no-op and
    // must not mutate the live layout/seq.
    const tabResp = await svc.request('tab', { action: 'close', view: mainID, base_seq: seq })
    check(tabResp.ok === false && tabResp.code === 'unsupported' &&
      tabResp.reason === 'tabs_removed' && tabResp.no_mutation === true &&
      tabResp.seq === seq,
      'removed code tab close mismatch: ' + JSON.stringify(tabResp).slice(0, 300))
    r = await svc.request('view')
    check(r.ok === true && r.seq === seq, 'post-tab view failed: ' + JSON.stringify(r).slice(0, 200))
    assertLayoutValid(r.view, 'after code tab close')
    let codeView = r.view.views.find(v => v.id === mainID)

    check(codeView && codeView.kind === 'external-stream' && codeView.external &&
      codeView.external.session_id === 'ses_main' &&
      JSON.stringify(codeView.external.permissions) === permissionsBefore,
      'closed Code view external state deleted/changed: ' +
      JSON.stringify(codeView).slice(0, 300))
    check(r.view.domain.sessions.some(s => s.id === 'ses_main' && s.view === mainID),
      'closed Code session missing from domain.sessions')
    check(layoutPanes(r.view).every(p => paneTabs(p).includes(mainID) === false),
      'closed Code tab remained in layout')

    r = await svc.request('focus', { session: 'ses_main', base_seq: seq })
    check(r.ok === true && r.focus === mainID && r.pane === alphaPane &&
      r.seq === seq + 1, 'reopen closed Code session failed: ' +
      JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'reopen code')
    codeView = r.view.views.find(v => v.id === mainID)
    check(codeView && codeView.external &&
      JSON.stringify(codeView.external.permissions) === permissionsBefore &&
      layoutPane(r.view, alphaPane).view === mainID &&
      r.view.layout.root.view === mainID &&
      editableView(r.view, 'alpha.txt') &&
      editableView(r.view, 'alpha.txt').buffer.text === ALPHA_TEXT,
      'reopened Code view state/tab mismatch')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS Dir/Code view external state preserved + reopen after close')
}

async function testReadOnly(root) {
  const work = Path.join(root, 'readonly-work')

  writeWork(work)
  const svc = await openStdio(work, {
    contextID: 'ctx-pane-close-ro', role: 'read-only',
  })

  try {
    const seq = svc.hello.seq
    const before = await svc.request('view')

    let r = await svc.request('pane', { action: 'close', base_seq: seq })

    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
      'read-only close denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await svc.request('pane', { action: 'max', base_seq: seq })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
      'read-only max denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    const after = await svc.request('view')

    check(after.seq === seq && JSON.stringify(after.view.layout) ===
      JSON.stringify(before.view.layout),
      'read-only pane denial mutated layout/seq')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS read-only pane close/max denial no mutation/seq')
}

async function testRestoreAfterClose(root) {
  const work = Path.join(root, 'restore-work')
  const postPath = Path.join(root, 'restore-post-close.json')
  const existingPath = Path.join(root, 'restore-existing.json')
  const contextID = 'ctx-pane-close-restore'

  writeWork(work)
  const svc = await openStdio(work, {
    contextID, restoreFile: postPath, role: 'command',
  })
  let gammaID = ''
  let betaID = ''
  let postCloseSavedLayout = ''

  try {
    let seq = svc.hello.seq
    let r = await svc.request('open-file', { base: 'workspace', path: 'alpha.txt', base_seq: seq })

    seq = r.seq
    r = await svc.request('open-file', {
      base: 'workspace', path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    seq = r.seq
    betaID = r.view_id
    r = await svc.request('open-file', {
      base: 'workspace', path: 'gamma.txt', open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    seq = r.seq
    gammaID = r.view_id
    check(r.ok === true, 'restore setup failed')
    assertLayoutValid(r.view, 'restore setup')

    // Save the existing 3-pane layout before close.
    r = await svc.request('restore-save')
    check(r.ok === true, 'pre-close restore-save failed: ' +
      JSON.stringify(r).slice(0, 300))
    Fs.copyFileSync(postPath, existingPath)
    let saved = JSON.parse(Fs.readFileSync(existingPath, 'utf8'))

    check(saved.layout.root.kind === 'split' &&
      saved.layout.root.orientation === 'vertical' &&
      saved.layout.root.children.length === 2 &&
      saved.layout.root.children[ 1 ].kind === 'split' &&
      saved.layout.active_pane === 'pane-2' &&
      saved.layout.focus === gammaID,
      'pre-close restore layout mismatch: ' + JSON.stringify(saved.layout))

    // Close active pane-2, save post-close layout.
    r = await svc.request('pane', { action: 'close', base_seq: seq })
    check(r.ok === true && r.closed_pane === 'pane-2' && r.pane === 'pane-1' &&
      r.focus === betaID && r.seq === seq + 1,
      'restore close active failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const st = await svc.request('state')

    contractCheck(root, 'restore-after-close', st)
    r = await svc.request('restore-save')
    check(r.ok === true, 'post-close restore-save failed: ' +
      JSON.stringify(r).slice(0, 300))
    saved = JSON.parse(Fs.readFileSync(postPath, 'utf8'))
    postCloseSavedLayout = JSON.stringify(saved.layout)
    check(saved.schema === 'trich-restore' && saved.version === 1 &&
      saved.context_id === contextID, 'post-close restore schema mismatch')
    check(saved.layout.root.kind === 'split' &&
      saved.layout.root.orientation === 'vertical' &&
      saved.layout.root.children.length === 2 &&
      saved.layout.root.children[ 0 ].kind === 'pane' &&
      saved.layout.root.children[ 1 ].kind === 'pane' &&
      saved.layout.root.children.map(c => c.id).join(',') === 'pane-0,pane-1' &&
      saved.layout.active_pane === 'pane-1' &&
      saved.layout.focus === betaID,
      'post-close restore layout mismatch: ' + JSON.stringify(saved.layout))
    const savedTabs = saved.layout.root.children.flatMap(c =>
      (c.tabs || []).map(t => t.view))

    check(savedTabs.includes(gammaID) === false,
      'post-close restore layout still references closed gamma tab')
    const savedGamma = saved.views.find(v => v.id === gammaID)

    check(savedGamma && savedGamma.kind === 'editable' &&
      savedGamma.buffer === 'gamma.txt',
      'post-close restore dropped closed view metadata')
    const savedGammaBuf = saved.buffers.find(b => b.name === 'gamma.txt')

    check(savedGammaBuf && savedGammaBuf.text === GAMMA_TEXT,
      'post-close restore dropped closed buffer text')
    assertFilesUnchanged(work, 'restore save')
    await svc.s.close()
  }
  catch (err) {
    svc.s.child.kill('SIGKILL')
    throw err
  }

  // Existing pre-close layout still validates/loads.
  let restored = await openStdio(work, {
    contextID, restoreFile: existingPath, role: 'command',
  })

  try {
    let r = await restored.request('view')

    check(r.ok === true, 'existing layout restore view failed')
    const panes = assertLayoutValid(r.view, 'restore existing')

    check(panes.length === 3 &&
      r.view.layout.root.kind === 'split' &&
      r.view.layout.active_pane === 'pane-2' &&
      r.view.layout.focus === gammaID &&
      editableView(r.view, 'alpha.txt') &&
      editableView(r.view, 'beta.txt') &&
      editableView(r.view, 'gamma.txt'),
      'existing layout restore mismatch: ' + JSON.stringify(r.view.layout))
    await restored.s.close()
  }
  catch (err) {
    restored.s.child.kill('SIGKILL')
    throw err
  }

  // Post-close layout validates/loads, preserves detached views/buffers, and
  // the closed editable view can be reopened after restore.
  restored = await openStdio(work, {
    contextID, restoreFile: postPath, role: 'command',
  })
  try {
    let r = await restored.request('view')

    check(r.ok === true, 'post-close restore view failed')
    let panes = assertLayoutValid(r.view, 'restore post-close')

    check(panes.length === 2 &&
      r.view.layout.root.kind === 'split' &&
      r.view.layout.root.orientation === 'vertical' &&
      r.view.layout.active_pane === 'pane-1' &&
      r.view.layout.focus === betaID &&
      panes.some(p => paneTabs(p).includes(gammaID) === false),
      'post-close restore layout mismatch: ' + JSON.stringify(r.view.layout))
    const gammaAfter = editableView(r.view, 'gamma.txt')

    check(gammaAfter && gammaAfter.id === gammaID &&
      gammaAfter.buffer.text === GAMMA_TEXT,
      'post-close restore lost closed editable view/buffer')
    let seq = r.seq
    r = await restored.request('restore-save')
    check(r.ok === true, 'post-close resave failed')
    const resaved = JSON.parse(Fs.readFileSync(postPath, 'utf8'))

    check(JSON.stringify(resaved.layout) === postCloseSavedLayout,
      'post-close resave layout unstable')
    r = await restored.request('focus', { view: gammaID, base_seq: seq })
    check(r.ok === true && r.focus === gammaID && r.pane === 'pane-1' &&
      r.seq === seq + 1, 'reopen restored closed gamma failed: ' +
      JSON.stringify(r).slice(0, 300))
    seq = r.seq
    assertLayoutValid(r.view, 'reopen restored gamma')
    check(paneTabs(layoutPane(r.view, 'pane-1')).includes(gammaID) &&
      layoutPane(r.view, 'pane-1').view === gammaID,
      'reopened restored gamma tab mismatch: ' +
      JSON.stringify(layoutPane(r.view, 'pane-1')))
    const st = await restored.request('state')

    contractCheck(root, 'restore-post-close-reloaded', st)
    assertFilesUnchanged(work, 'restore reload')
    await restored.s.close()
  }
  catch (err) {
    restored.s.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS restore-save/reload of existing and post-close layouts + reopen')
}

async function startSocketService(root, name, work, opts = {}) {
  const base = Path.join(root, name)
  const runtime = Path.join(base, 'runtime')
  const contextID = opts.contextID || ('ctx-' + name)

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  const args = [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', contextID, '--role', 'command',
    '--dir-watch-interval', '0',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.fixture)
    args.push('--opencode-fixture', opts.fixture)
  const child = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stdout = ''
  let stderr = ''

  child.stdout.setEncoding('utf8')
  child.stderr.setEncoding('utf8')
  child.stdout.on('data', c => { stdout += c })
  child.stderr.on('data', c => { stderr += c })
  const exitState = { info: null, promise: null }

  exitState.promise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitState.info = { code, signal }
      resolve(exitState.info)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const pidPath = Path.join(runtime, 'service.pid')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return {
    runtime, work, child, socketPath, tokenPath, pidPath, token,
    stdout: () => stdout, stderr: () => stderr, exitState,
  }
}

async function connectSocket(socketPath, token, role, id = 'h') {
  const c = new SocketClient(socketPath)

  await c.connect()
  const hello = await c.request({
    v: 1, id, op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role, token,
  })

  check(hello.ok === true, 'socket hello failed: ' +
    JSON.stringify(hello).slice(0, 300))
  return { c, hello }
}

async function testSocket(root) {
  const work = Path.join(root, 'socket-work')
  const restoreFile = Path.join(root, 'socket-restore.json')

  writeWork(work)
  const ctx = await startSocketService(root, 'socket-pane-close', work, {
    contextID: 'ctx-pane-close-socket', restoreFile,
  })
  const { c, hello } = await connectSocket(ctx.socketPath, ctx.token, 'command')
  const { c: ro } = await connectSocket(ctx.socketPath, ctx.token, 'read-only', 'h-ro')
  let killed = false

  try {
    let seq = hello.seq
    let r = await c.request({
      v: 1, id: 'open-alpha', op: 'open-file', path: 'alpha.txt', base_seq: seq,
    })

    check(r.ok === true, 'socket open alpha failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const alphaID = r.view_id
    r = await c.request({
      v: 1, id: 'split-beta', op: 'open-file', path: 'beta.txt',
      open_in: 'split', orientation: 'vertical', base_seq: seq,
    })
    check(r.ok === true, 'socket split beta failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const betaID = r.view_id
    r = await c.request({
      v: 1, id: 'split-gamma', op: 'open-file', path: 'gamma.txt',
      open_in: 'split', orientation: 'horizontal', base_seq: seq,
    })
    check(r.ok === true && layoutPanes(r.view).length === 3,
      'socket split gamma failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    r = await c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true && !!r.subscriber, 'socket subscribe failed')

    r = await c.request({ v: 1, id: 'close-active', op: 'pane', action: 'close', base_seq: seq })
    check(r.ok === true && r.action === 'close' && r.seq === seq + 1 &&
      r.closed_pane === 'pane-2' && r.pane === 'pane-1' && r.focus === betaID,
      'socket close active failed: ' + JSON.stringify(r).slice(0, 400))
    const closeSeq = r.seq

    seq = closeSeq
    assertLayoutValid(r.view, 'socket close')
    check(r.view.layout.root.kind === 'split' &&
      r.view.layout.root.orientation === 'vertical' &&
      layoutPanes(r.view).map(p => p.id).join(',') === 'pane-0,pane-1',
      'socket close collapse mismatch: ' + JSON.stringify(r.view.layout))
    const ev = await c.waitEvent(e => e.seq === closeSeq && e.event === 'update' &&
      e.view.layout.root.kind === 'split' &&
      layoutPanes(e.view).map(p => p.id).join(',') === 'pane-0,pane-1',
      'socket close update event', 3000)

    check(ev.view.layout.focus === betaID && ev.view.layout.active_pane === 'pane-1',
      'socket close event focus mismatch: ' + JSON.stringify(ev.view.layout))

    // Read-only socket denial and stale conflict leave seq/layout unchanged.
    const roHello = await ro.request({ v: 1, id: 'st', op: 'state' })

    check(roHello.ok === true && roHello.seq === seq, 'read-only state failed')
    r = await ro.request({
      v: 1, id: 'ro-close', op: 'pane', action: 'close', base_seq: seq,
    })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
      'socket read-only close denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await ro.request({
      v: 1, id: 'ro-max', op: 'pane', action: 'max', base_seq: seq,
    })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
      'socket read-only max denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await c.request({
      v: 1, id: 'stale-max', op: 'pane', action: 'max', base_seq: seq - 1,
    })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq &&
      r.current_seq === seq && r.base_seq === seq - 1,
      'socket stale max conflict mismatch: ' + JSON.stringify(r).slice(0, 300))

    r = await c.request({ v: 1, id: 'max', op: 'pane', action: 'max', base_seq: seq })
    check(r.ok === true && r.changed === true && r.seq === seq + 1 &&
      r.pane === 'pane-1' && r.focus === betaID &&
      r.closed_panes.join(',') === 'pane-0',
      'socket max failed: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    assertLayoutValid(r.view, 'socket max')
    check(r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.id === 'pane-1' &&
      paneTabs(r.view.layout.root).join(',') === betaID &&
      r.view.layout.focus === betaID &&
      editableView(r.view, 'alpha.txt') &&
      editableView(r.view, 'gamma.txt'),
      'socket max preservation mismatch: ' + JSON.stringify(r.view.layout))

    r = await c.request({ v: 1, id: 'save', op: 'restore-save' })
    check(r.ok === true && Fs.existsSync(restoreFile), 'socket restore-save failed')
    const stateResp = await c.request({ v: 1, id: 'state', op: 'state' })

    check(stateResp.ok === true, 'socket state failed')
    contractCheck(root, 'socket', stateResp)
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')
    const allText = [
      ...c.allRaw, ...ro.allRaw, ctx.stdout(), ctx.stderr(),
      JSON.stringify(stateResp.view), stateResp.state, stateResp.frame, restoreText,
    ].join('\n')

    check(allText.includes(ctx.token) === false,
      'capability token leaked in pane socket output/restore/state/logs')
    assertFilesUnchanged(work, 'socket pane ops')

    r = await c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    const exit = await raceTimeout(ctx.exitState.promise, 5000, () => fail('timeout waiting for socket quit'))

    check(exit.code === 0, 'socket quit exit want 0 got ' + JSON.stringify(exit) +
      ' stderr=' + ctx.stderr().trim())
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath) &&
      !Fs.existsSync(ctx.pidPath), 'socket runtime files not cleaned on quit')
    const afterText = [
      ...c.allRaw, ...ro.allRaw, ctx.stdout(), ctx.stderr(), restoreText,
    ].join('\n')

    check(afterText.includes(ctx.token) === false,
      'capability token leaked after socket quit')
    killed = true
    c.destroy()
    ro.destroy()
  }
  catch (err) {
    c.destroy()
    ro.destroy()
    if (!killed && ctx.exitState.info == null)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('pane-close-check: PASS socket pane close/max, read-only/stale, event, token non-leak')
}

function compileBaseline(tmp) {
  const provided = Process.env.TRICH_C_BIN
  if (provided && Fs.existsSync(provided))
    return provided
  const cc = Process.env.CC || 'cc'
  const cbin = Path.join(tmp, 'trich-slice-c')
  const sources = [ 'trich_slice.c', 'sexpr.c', 'scenario.c', 'protocol.c', 'cli.c' ]
    .map(name => Path.join(sliceDir, name))
  const r = spawnSync(cc, [
    '-O0', '-std=c11', '-Wall', '-Wextra', '-D_POSIX_C_SOURCE=200809L',
    '-o', cbin, ...sources,
  ], { cwd: repoRoot, encoding: 'utf8' })

  if (r.error)
    fail('compile C baseline failed to start: ' + r.error.message)
  check(r.status === 0, 'compile C baseline failed: ' + (r.stderr || r.stdout || ''))
  return cbin
}

function compareDirs(label, leftRoot, rightRoot, rel = '') {
  const leftDir = rel ? Path.join(leftRoot, rel) : leftRoot
  const rightDir = rel ? Path.join(rightRoot, rel) : rightRoot
  const left = Fs.readdirSync(leftDir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))
  const right = Fs.readdirSync(rightDir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))

  check(left.length === right.length && left.every((e, i) => e.name === right[ i ].name),
    label + ' workspace entries differ at ' + (rel || '.'))
  for (const e of left) {
    const child = rel ? Path.join(rel, e.name) : e.name
    const lPath = Path.join(leftRoot, child)
    const rPath = Path.join(rightRoot, child)

    if (e.isDirectory())
      compareDirs(label, leftRoot, rightRoot, child)
    else {
      check(Buffer.compare(Fs.readFileSync(lPath), Fs.readFileSync(rPath)) === 0,
        label + ' workspace file differs: ' + child)
    }
  }
}

function compareScenario(tmp, cbin, name, scenarioPath) {
  const cwork = Path.join(tmp, 'parity-' + name + '-cwork')
  const gwork = Path.join(tmp, 'parity-' + name + '-gwork')

  Fs.mkdirSync(cwork, { recursive: true })
  Fs.mkdirSync(gwork, { recursive: true })
  const cPrefix = Path.join(tmp, 'parity-' + name + '-c')
  const gPrefix = Path.join(tmp, 'parity-' + name + '-g')
  const run = (bin, work, prefix) => spawnSync(bin, [
    'run', scenarioPath, '--work', work,
    '--state', prefix + '.state', '--frame', prefix + '.frame', '--trace', prefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })
  const c = run(cbin, cwork, cPrefix)
  const g = run(binary, gwork, gPrefix)

  check(c.status === 0, name + ': C baseline failed: ' + (c.stderr || c.stdout || ''))
  check(g.status === c.status, name + ': exit status differs: C=' + c.status + ' Go=' + g.status)
  check(c.stdout === g.stdout && c.stderr === g.stderr,
    name + ': stdout/stderr differs from C baseline')
  for (const ext of [ 'state', 'frame', 'trace' ]) {
    const cb = Fs.readFileSync(cPrefix + '.' + ext)
    const gb = Fs.readFileSync(gPrefix + '.' + ext)

    check(Buffer.compare(cb, gb) === 0, name + ': .' + ext + ' differs from C baseline')
  }
  compareDirs(name, cwork, gwork)
  const contract = spawnSync(Process.execPath, [
    contractScript, 'check',
    gPrefix + '.state', gPrefix + '.frame', gPrefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })

  check(contract.status === 0, name + ': contract check failed: ' +
    (contract.stderr || contract.stdout || '').trim())
}

function testCanonicalParity(root) {
  const tmp = Path.join(root, 'parity')

  Fs.mkdirSync(tmp, { recursive: true })
  const cbin = compileBaseline(tmp)
  const scenarios = [
    [ 'open-edit-save', Path.join(repoRoot, 'scenarios', 'open-edit-save.scn') ],
    [ 'search-forward', Path.join(repoRoot, 'host-wayland', 'search-forward.scn') ],
    [ 'events-all', Path.join(repoRoot, 'scenarios', 'examples', 'events-all.scn') ],
    [ 'multi-buffer', Path.join(repoRoot, 'scenarios', 'examples', 'multi-buffer.scn') ],
  ]

  for (const [ name, scenarioPath ] of scenarios)
    compareScenario(tmp, cbin, name, scenarioPath)
  console.log('pane-close-check: PASS canonical state/frame/trace parity on ' +
    scenarios.length + ' existing fixtures')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  const root = tempRoot('main')

  try {
    await testCloseErrorsAndTargets(root)
    await testNestedActiveClose(root)
    await testEmptyNeighborFallback(root)
    await testMax(root)
    await testDirAndCodeReopen(root)
    await testReadOnly(root)
    await testRestoreAfterClose(root)
    await testSocket(root)
    testCanonicalParity(root)
    console.log('pane-close-check: PASS all M7-T9 pane close/max checks')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('pane-close-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
