#!/usr/bin/env node

// M3-T5 session restore + Code/agent async reattach + editor layout checks.
// Covers restore save/load schema + validation, atomic 0600 file, modified
// buffer/layout/focus/history/scroll restore, first frame before async Code
// reattach, live updates/steering/file edit/search/save, missing/unreachable
// container attention, fixture + mock HTTP reattach, multi-client roles/auth,
// 3-4 context isolation/context-id mismatch, schema version gate, token leak
// checks, canonical contract check on restored state, and repeatable metrics.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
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

function median(values) {
  const sorted = [ ...values ].sort((a, b) => a - b)
  const mid = Math.floor(sorted.length / 2)

  return sorted.length % 2 ? sorted[ mid ] : (sorted[ mid - 1 ] + sorted[ mid ]) / 2
}

async function waitForFile(path, timeoutMs = 5000, intervalMs = 1) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(intervalMs)
  }
}

class ServiceProc {
  constructor(args, label) {
    this.label = label
    this.t0 = nowMs()
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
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
    this.events = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.fatal = null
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
        if (value && value.type === 'event') {
          this.events.push(value)
          for (const w of this.waiters.slice()) {
            if (w.kind === 'event' && w.pred(value)) {
              this.waiters.splice(this.waiters.indexOf(w), 1)
              clearTimeout(w.timer)
              w.resolve(value)
            }
          }
          continue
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
        this.wake()
        resolve()
      })
    })
  }

  async connect() {
    await this.connectPromise
    return this
  }

  wake() {
    for (const w of this.waiters.slice()) {
      if (w.kind === 'response') {
        const idx = this.lines.findIndex(w.pred)

        if (idx >= 0) {
          const [ v ] = this.lines.splice(idx, 1)

          this.waiters.splice(this.waiters.indexOf(w), 1)
          clearTimeout(w.timer)
          w.resolve(v)
          continue
        }
      }
      if (this.fatal && w.rejectFatal && w.kind === 'response') {
        this.waiters.splice(this.waiters.indexOf(w), 1)
        clearTimeout(w.timer)
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { kind: 'response', pred, rejectFatal: opts.rejectFatal === true,
                  resolve, reject }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc + '; closed=' + this.closed +
          ' buffered=' + this.lines.slice(0, 3).map(l => JSON.stringify(l).slice(0, 160)).join(' | ')))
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
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })
  }

  async waitEvent(pred, desc, timeoutMs = 5000) {
    const existing = this.events.find(pred)

    if (existing)
      return existing
    return new Promise((resolve, reject) => {
      const w = { kind: 'event', pred, resolve, reject }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for event ' + desc + '; events=' +
          this.events.length + ' closed=' + this.closed))
      }, timeoutMs)

      w.timer = timer
      this.waiters.push(w)
    })
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

async function connectHello(socketPath, token, role = 'command') {
  const c = new SocketClient(socketPath)

  await c.connect()
  const res = await c.request({
    v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role, token,
  })
  return { c, res }
}

function writeBaseWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  let notes = ''

  for (let i = 1; i <= 40; i++)
    notes += 'line-' + i + '\n'
  Fs.writeFileSync(Path.join(work, 'notes.txt'), notes, 'utf8')
  Fs.writeFileSync(Path.join(work, 'parser.go'),
    'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'early.txt'), 'early-base\n', 'utf8')
  return notes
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

async function startSocketService(ctx) {
  const args = [
    '--service', 'socket',
    '--runtime-dir', ctx.runtime,
    '--work', ctx.work,
    '--context-id', ctx.contextId,
    '--role', ctx.role || 'command',
    '--subscribe-queue', '16',
    '--response-queue', '64',
    '--dir-watch-interval', '0',
  ]

  if (ctx.fixture)
    args.push('--opencode-fixture', ctx.fixture)
  if (ctx.opencodeUrl)
    args.push('--opencode-url', ctx.opencodeUrl)
  if (ctx.restoreFile)
    args.push('--restore-file', ctx.restoreFile)
  if (ctx.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(ctx.reattachDelayMs))
  if (ctx.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(ctx.reattachTimeoutMs))
  if (ctx.extraArgs)
    args.push(...ctx.extraArgs)
  const svc = new ServiceProc(args, ctx.label || 'ctx')
  const sock = Path.join(ctx.runtime, 'context.sock')
  const tok = Path.join(ctx.runtime, 'token')

  try {
    await waitForFile(sock, 5000, 1)
    await waitForFile(tok, 5000, 1)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw new Error('service failed to start (' + (ctx.label || 'ctx') + '): ' +
      err.message + ' stderr=' + svc.stderr.trim())
  }
  const token = Fs.readFileSync(tok, 'utf8').trim()
  return { svc, socketPath: sock, tokenPath: tok, token }
}

function findSessionView(view, sessionId) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
                              v.external.session_id === sessionId)
}

function findEditableView(view, name) {
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
                              v.buffer.name === name)
}

function findPaneByID(layout, id) {
  function walk(n) {
    if (!n)
      return null
    if (n.kind === 'pane')
      return n.id === id ? n : null
    for (const c of n.children || []) {
      const r = walk(c)

      if (r)
        return r
    }
    return null
  }
  return walk(layout.root)
}

function paneShape(pane) {
  return {
    kind: pane.kind, id: pane.id, rect: pane.rect, view: pane.view,
    scroll: pane.scroll, history: pane.history, history_index: pane.history_index,
  }
}

function layoutShape(node) {
  if (node.kind === 'pane')
    return paneShape(node)
  return {
    kind: node.kind, orientation: node.orientation, rect: node.rect,
    children: node.children.map(layoutShape),
  }
}

function compareRestoredLayout(before, after) {
  check(JSON.stringify(layoutShape(before.layout.root)) ===
        JSON.stringify(layoutShape(after.layout.root)),
        'restored layout tree/rects/tabs/scroll/history mismatch:\nbefore=' +
        JSON.stringify(layoutShape(before.layout.root)) +
        '\nafter=' + JSON.stringify(layoutShape(after.layout.root)))
  check(after.layout.active_pane === before.layout.active_pane &&
        after.layout.focus === before.layout.focus,
        'restored focus/active_pane mismatch')
  check(after.layout.active_tab === before.layout.active_tab &&
        after.layout.active_tab_index === before.layout.active_tab_index &&
        JSON.stringify(after.layout.tabs) === JSON.stringify(before.layout.tabs),
        'restored area tabs metadata mismatch')
  check(after.active_view === before.active_view,
        'restored active_view mismatch')
}

function compareEditableState(before, after, name) {
  const bv = findEditableView(before, name)
  const av = findEditableView(after, name)

  check(bv && av, 'restored editable view missing for ' + name)
  check(av.buffer.text === bv.buffer.text &&
        av.buffer.point === bv.buffer.point &&
        JSON.stringify(av.buffer.mark) === JSON.stringify(bv.buffer.mark) &&
        av.buffer.modified === bv.buffer.modified &&
        JSON.stringify(av.point) === JSON.stringify(bv.point) &&
        av.modified === bv.modified,
        'restored editable buffer state mismatch for ' + name + ': ' +
        JSON.stringify({ before: bv.buffer, after: av.buffer,
                         bp: bv.point, ap: av.point }))
  return av
}

function compareExternalIdentity(before, after, sessionId) {
  const bv = findSessionView(before, sessionId)
  const av = findSessionView(after, sessionId)

  check(bv && av, 'restored external view missing: ' + sessionId)
  for (const key of [ 'session_id', 'parent_session_id', 'lane', 'lane_kind',
                      'title', 'agent', 'status' ]) {
    check(av.external[ key ] === bv.external[ key ],
      'restored external ' + key + ' mismatch for ' + sessionId + ': ' +
      JSON.stringify({ before: bv.external[ key ], after: av.external[ key ] }))
  }
  check(av.title === bv.title && av.surface === bv.surface,
    'restored external title/surface mismatch for ' + sessionId)
  check(JSON.stringify(av.external.prompt) === JSON.stringify(bv.external.prompt),
    'restored prompt UI state mismatch for ' + sessionId + ': ' +
    JSON.stringify({ before: bv.external.prompt, after: av.external.prompt }))
  const permUI = p => ({
    id: p.id, action: p.action, resources: p.resources, save: p.save,
    call_id: p.call_id,
  })

  check(JSON.stringify(av.external.permissions.map(permUI)) ===
        JSON.stringify(bv.external.permissions.map(permUI)),
        'restored permissions UI state mismatch for ' + sessionId + ': ' +
        JSON.stringify({ before: bv.external.permissions, after: av.external.permissions }))
  check(JSON.stringify(av.external.questions) === JSON.stringify(bv.external.questions),
    'restored questions UI state mismatch for ' + sessionId)
  return av
}

function buildBadRestoreCases(dir, restorePath, saved) {
  const cases = []

  function add(name, content, extraArgs = []) {
    const p = Path.join(dir, name + '.json')

    Fs.writeFileSync(p, typeof content === 'string' ? content : JSON.stringify(content, null, 2), 'utf8')
    cases.push({ name, path: p, extraArgs })
  }
  add('bad-json', '{ not json\n')
  add('bad-schema', { ...saved, schema: 'other-restore' })
  add('bad-version', { ...saved, version: 2 })
  {
    const c = JSON.parse(JSON.stringify(saved))

    c.buffers[ 0 ].name = '../escape.txt'
    add('bad-buffer-escape', c)
  }
  {
    const c = JSON.parse(JSON.stringify(saved))

    c.buffers[ 0 ].modified = true
    delete c.buffers[ 0 ].text
    add('modified-missing-text', c)
  }
  {
    const c = JSON.parse(JSON.stringify(saved))

    c.layout.root.ratio = 0.01
    add('bad-layout-ratio-low', c)
  }
  {
    const c = JSON.parse(JSON.stringify(saved))

    c.layout.root.ratio = 1.2
    add('bad-layout-ratio-high', c)
  }
  {
    const c = JSON.parse(JSON.stringify(saved))

    c.layout.root.ratio = '0.5'
    add('bad-layout-ratio-type', c)
  }
  add('context-id-mismatch', saved, [ '--context-id', 'ctx-other' ])
  return cases
}

async function testRestoreSalvage(tempRoot) {
  const root = Path.join(tempRoot, 'salvage')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const restorePath = Path.join(root, 'restore.json')
  const contextId = 'ctx-restore-salvage'
  const staleText = 'line1\nSALVAGED-UNSAVED-TEXT\n'
  const outsideDir = Path.join(root, 'outside')
  const outsideSecret = 'SALVAGE-OUTSIDE-SECRET'

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(outsideDir, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'disk\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub'), 'sub\n', 'utf8')
  Fs.writeFileSync(Path.join(outsideDir, 'secret.txt'), outsideSecret, 'utf8')
  const workAbs = Path.resolve(work)
  const outsideAbs = Path.resolve(outsideDir)
  const synthetic = {
    schema: 'trich-restore', version: 1, context_id: contextId, seq: 4,
    size: { cols: 80, rows: 24 },
    current_buffer: 'notes.txt',
    buffers: [
      { name: 'notes.txt', point: 4, mark: 2, modified: true, text: staleText },
    ],
    views: [
      { id: 'view-0', kind: 'editable', surface: 'document',
        title: 'notes.txt', buffer: 'notes.txt' },
      { id: 'view-1', kind: 'listing', surface: 'dir',
        title: 'Dir ' + workAbs,
        listing: { path: workAbs, cursor: 0, sort: 'time-desc', filter: '',
          revision: 2, worktree_id: 'workspace-0' } },
      { id: 'view-2', kind: 'listing', surface: 'dir',
        title: 'Dir ' + outsideAbs,
        listing: { path: outsideAbs, cursor: 0, sort: 'time-desc', filter: '' } },
    ],
    layout: {
      active_pane: 'pane-1', focus: 'view-1',
      active_tab: 'tab-1', active_tab_index: 1,
      tabs: [
        { id: 'tab-0', view: 'view-0', title: 'notes.txt', kind: 'editable',
          active_pane: 'pane-0', focus: 'view-0',
          root: { kind: 'pane', id: 'pane-0', view: 'view-0',
            history: [ 'view-0' ], history_index: 0 } },
        { id: 'tab-1', view: 'view-1', title: 'Dir ' + workAbs, kind: 'listing',
          active_pane: 'pane-1', focus: 'view-1',
          root: { kind: 'split', orientation: 'vertical', ratio: 0.4, children: [
            { kind: 'pane', id: 'pane-1', view: 'view-1',
              history: [ 'view-1' ], history_index: 0 },
            { kind: 'pane', id: 'pane-2', view: 'view-2',
              history: [ 'view-2' ], history_index: 0 },
          ] } },
      ],
      root: { kind: 'split', orientation: 'vertical', ratio: 0.4, children: [
        { kind: 'pane', id: 'pane-1', view: 'view-1',
          history: [ 'view-1' ], history_index: 0 },
        { kind: 'pane', id: 'pane-2', view: 'view-2',
          history: [ 'view-2' ], history_index: 0 },
      ] },
    },
    ring: [ 'view-1', 'view-2', 'view-0' ],
    domain: {
      context: { id: contextId, workspace: 'workspace-0', worktree: 'workspace-0' },
      workspace: { id: 'workspace-0', kind: 'workspace', root: '.' },
      worktree: { id: 'workspace-0', kind: 'worktree', root: '.' },
      files: [
        { path: 'notes.txt', view: 'view-0', modified: true, editable: true },
        { path: '../outside/secret.txt', view: 'view-0' },
      ],
    },
  }

  Fs.writeFileSync(restorePath, JSON.stringify(synthetic, null, 2), 'utf8')
  const ctx = await startSocketService({
    runtime, work, contextId, fixture, restoreFile: restorePath,
    label: 'restore-salvage',
  })
  let c

  try {
    const readyDeadline = Date.now() + 5000

    while (!ctx.svc.stderr.includes('trich-slice: info socket=') &&
           Date.now() < readyDeadline)
      await sleep(10)
    check(ctx.svc.stderr.includes('trich-slice: restore: salvaged'),
      'salvage service missing safe salvage diagnostic: ' + ctx.svc.stderr.slice(0, 400))
    const salvageLines = ctx.svc.stderr.split('\n')
      .filter(l => l.includes('salvaged'))
    check(salvageLines.length > 0 && salvageLines.every(l =>
      !l.includes(workAbs) && !l.includes(outsideAbs) &&
      !l.includes(staleText) && !l.includes(outsideSecret)),
      'salvage log leaked path/text/secret: ' + salvageLines.join(' | ').slice(0, 400))
    const h = await connectHello(ctx.socketPath, ctx.token, 'command')

    c = h.c
    const v = await c.request({ v: 1, id: 'view', op: 'view' })

    check(v.ok === true, 'salvage view failed: ' + JSON.stringify(v).slice(0, 300))
    const editable = findEditableView(v.view, 'notes.txt')

    check(editable && editable.buffer.text === staleText &&
      editable.buffer.modified === true && editable.buffer.point === 4 &&
      editable.buffer.mark === 2,
      'salvage did not preserve valid editable buffer: ' +
      JSON.stringify(editable).slice(0, 300))
    const listing = v.view.views.find(x => x.kind === 'listing' && x.id === 'view-1')
    const outsideListing = v.view.views.find(x => x.kind === 'listing' && x.id === 'view-2')

    check(listing && listing.listing &&
      listing.listing.path === workAbs && listing.title === 'Dir ' + workAbs,
      'absolute work listing path not preserved: ' +
      JSON.stringify(listing).slice(0, 300))
    check(outsideListing && outsideListing.listing &&
      outsideListing.listing.path === outsideAbs &&
      outsideListing.title === 'Dir ' + outsideAbs,
      'absolute outside listing path not preserved: ' +
      JSON.stringify(outsideListing).slice(0, 300))
    const viewText = JSON.stringify(v.view)

    check(!viewText.includes(outsideSecret),
      'restored view leaked outside file contents')
    const st = await c.request({ v: 1, id: 'status', op: 'lifecycle', action: 'status' })

    check(st.ok === true && st.restore_loaded === true &&
      st.restore_salvage && st.restore_salvage.reasons &&
      st.restore_salvage.reasons.domain_file_dropped >= 1,
      'salvage status diagnostics mismatch: ' + JSON.stringify(st).slice(0, 400))
    const sav = await c.request({ v: 1, id: 'save', op: 'restore-save' })

    check(sav.ok === true, 'salvage restore-save failed: ' + JSON.stringify(sav).slice(0, 300))
    const saved = Fs.readFileSync(restorePath, 'utf8')
    const savedObj = JSON.parse(saved)

    check(savedObj.schema === 'trich-restore' && savedObj.version === 1 &&
      savedObj.context_id === contextId && savedObj.views.length === 3 &&
      savedObj.views.some(x => x.id === 'view-2'),
      'canonical salvage restore-save invalid: ' + saved.slice(0, 400))
    const savedListing = savedObj.views.find(x => x.kind === 'listing' && x.id === 'view-1')

    check(savedListing && savedListing.listing.path === workAbs &&
      savedListing.title === 'Dir ' + workAbs,
      'canonical salvage listing mismatch: ' + JSON.stringify(savedListing))
    check(savedObj.domain.files.length === 1 &&
      savedObj.domain.files[ 0 ].path === 'notes.txt',
      'canonical salvage domain files mismatch: ' +
      JSON.stringify(savedObj.domain.files))
    await c.request({ v: 1, id: 'quit', op: 'quit' })
    const exit = await ctx.svc.waitExit()

    check(exit.code === 0, 'salvage service quit exit ' + exit.code)
    await c.close()
    c = null
  }
  finally {
    if (c)
      await c.close().catch(() => {})
    if (ctx.svc.exitInfo == null) {
      ctx.svc.kill('SIGKILL')
      await ctx.svc.waitExit().catch(() => {})
    }
  }

  // Reload the canonical salvaged file in a fresh socket service: no further
  // salvage, buffer content/marks preserved, no exit code 2.
  const runtime2 = Path.join(root, 'runtime-2')

  Fs.mkdirSync(runtime2, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime2, 0o700)
  const ctx2 = await startSocketService({
    runtime: runtime2, work, contextId, fixture,
    restoreFile: restorePath, label: 'restore-salvage-reload',
  })
  let c2

  try {
    const stderr2 = ctx2.svc.stderr

    check(!stderr2.includes('salvaged'),
      'canonical salvaged file reload still reported salvage: ' + stderr2.slice(0, 300))
    const h2 = await connectHello(ctx2.socketPath, ctx2.token, 'command')

    c2 = h2.c
    const v2 = await c2.request({ v: 1, id: 'view2', op: 'view' })

    check(v2.ok === true && findEditableView(v2.view, 'notes.txt') &&
      findEditableView(v2.view, 'notes.txt').buffer.text === staleText &&
      findEditableView(v2.view, 'notes.txt').buffer.mark === 2,
      'canonical salvaged reload content mismatch')
    await c2.request({ v: 1, id: 'quit2', op: 'quit' })
    const exit2 = await ctx2.svc.waitExit()

    check(exit2.code === 0, 'canonical salvaged reload quit exit ' + exit2.code)
    await c2.close()
    c2 = null
  }
  finally {
    if (c2)
      await c2.close().catch(() => {})
    if (ctx2.svc.exitInfo == null) {
      ctx2.svc.kill('SIGKILL')
      await ctx2.svc.waitExit().catch(() => {})
    }
  }

  // Whole-file malformed restore remains fatal (exit 2) but --no-restore starts
  // fresh over the same untouched file for stdio and socket recovery.
  const badPath = Path.join(root, 'bad-restore.json')
  const badBody = '{ not json\n'

  Fs.writeFileSync(badPath, badBody, 'utf8')
  const fatal = spawnSync(binary, [
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--context-id', contextId, '--restore-file', badPath,
  ], { input: '', encoding: 'utf8', timeout: 4000 })

  check(fatal.status === 2 && (fatal.stderr || '').includes('trich-slice: restore:'),
    'malformed restore no longer fails cleanly: status=' + fatal.status +
    ' stderr=' + (fatal.stderr || '').slice(0, 300))
  check(!(fatal.stderr || '').includes(work) && !(fatal.stderr || '').includes(badPath),
    'malformed restore error leaked workspace/absolute path: ' +
    (fatal.stderr || '').slice(0, 300))
  const recovered = spawnSync(binary, [
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--context-id', contextId, '--restore-file', badPath, '--no-restore',
  ], { input: '', encoding: 'utf8', timeout: 4000 })

  check(recovered.status === 0 &&
    (recovered.stderr || '').includes('--no-restore'),
    '--no-restore recovery failed: status=' + recovered.status +
    ' stderr=' + (recovered.stderr || '').slice(0, 300))
  check(Fs.readFileSync(badPath, 'utf8') === badBody,
    '--no-restore modified the original restore file')
  const recoveryRuntime = Path.join(root, 'runtime-recovery')

  Fs.mkdirSync(recoveryRuntime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(recoveryRuntime, 0o700)
  const recCtx = await startSocketService({
    runtime: recoveryRuntime, work, contextId, fixture, restoreFile: badPath,
    label: 'restore-no-restore', extraArgs: [ '--no-restore' ],
  })
  let recClient

  try {
    const rh = await connectHello(recCtx.socketPath, recCtx.token, 'command')

    recClient = rh.c
    const rst = await recClient.request({ v: 1, id: 'st', op: 'lifecycle', action: 'status' })

    check(rst.ok === true && rst.restore_loaded === false &&
      rst.restore_skipped === true,
      '--no-restore socket status mismatch: ' + JSON.stringify(rst).slice(0, 300))
    check(Fs.readFileSync(badPath, 'utf8') === badBody,
      '--no-restore socket start modified the original restore file')
    await recClient.request({ v: 1, id: 'q', op: 'quit' })
    const rexit = await recCtx.svc.waitExit()

    check(rexit.code === 0, '--no-restore socket quit exit ' + rexit.code)
    await recClient.close()
    recClient = null
  }
  finally {
    if (recClient)
      await recClient.close().catch(() => {})
    if (recCtx.svc.exitInfo == null) {
      recCtx.svc.kill('SIGKILL')
      await recCtx.svc.waitExit().catch(() => {})
    }
  }
  console.log('restore-check: PASS salvage stale-listing/valid-editable + canonical reload + --no-restore recovery')
}

async function testBuildAndSave(tempRoot) {
  const root = Path.join(tempRoot, 'save')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const restorePath = Path.join(root, 'restore.json')
  const contextId = 'ctx-restore'

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  writeBaseWork(work)

  const ctx = await startSocketService({
    runtime, work, contextId, fixture, restoreFile: restorePath,
    label: 'save-build',
  })
  const { c, res } = await connectHello(ctx.socketPath, ctx.token, 'command')

  check(res.ok === true, 'hello failed: ' + JSON.stringify(res))
  check(res.capabilities.includes('restore'), 'hello missing restore capability')

  let seq = res.seq
  let r = await c.request({ v: 1, id: 'v0', op: 'view' })

  check(r.ok === true, 'initial view failed')
  const main0 = findSessionView(r.view, 'ses_main')
  const sub0 = findSessionView(r.view, 'ses_sub')

  check(main0 && sub0, 'fixture main/sub views missing')
  const mainID = main0.id
  const subID = sub0.id

  let reqN = 0

  async function req(op, fields = {}) {
    const id = 's' + (++reqN)
    const res = await c.request({ v: 1, id, op, ...fields, base_seq: seq })

    if (res.ok !== true)
      fail('setup ' + op + ' failed: ' + JSON.stringify(res).slice(0, 500))
    seq = res.seq
    return res
  }

  r = await req('open-file', { base: 'workspace', path: 'notes.txt', line: 5, col: 1 })
  const notesID = r.view_id

  await req('apply', { event: [ 'type', 'UNSAVED' ] })
  await req('apply', { event: [ 'command', 'set-mark' ] })
  await req('apply', { event: [ 'command', 'set-point', 4 ] })
  await req('apply', { event: [ 'resize', 80, 12 ] })
  // Single implicit area: split main into pane-1, build independent pane-0
  // history notes->main->notes while keeping pane-1 main active. Fixture sub
  // stays live detached in views/ring (no tabs created).
  await req('pane', { action: 'split', orientation: 'vertical', session: 'ses_main' })
  await req('focus', { pane: 'pane-0', view: mainID })
  await req('focus', { pane: 'pane-0', view: notesID })
  await req('view-scroll', { view: notesID, y: 3 })
  await req('pane', { action: 'focus', pane: 'pane-1' })

  const beforeSaveRes = await c.request({ v: 1, id: 'vpre', op: 'view' })

  check(beforeSaveRes.ok === true, 'pre-save view failed')
  const beforeSave = beforeSaveRes.view

  check(beforeSave.layout.root.kind === 'split' &&
        beforeSave.layout.root.orientation === 'vertical' &&
        beforeSave.layout.root.children.length === 2 &&
        beforeSave.layout.focus === mainID &&
        beforeSave.layout.active_pane === 'pane-1' &&
        beforeSave.layout.tabs.length === 1 &&
        beforeSave.layout.tabs[0].id === 'tab-0' &&
        beforeSave.layout.active_tab_index === 0 &&
        beforeSave.layout.tab_bar_hidden === true &&
        beforeSave.layout.tabs[0].view === mainID,
        'setup layout mismatch: ' + JSON.stringify(beforeSave.layout))
  const notesPane = findPaneByID(beforeSave.layout, 'pane-0')
  const mainPane = findPaneByID(beforeSave.layout, 'pane-1')

  check(notesPane && notesPane.view === notesID && notesPane.scroll.y === 3 &&
        notesPane.history.length >= 2 &&
        notesPane.history[ notesPane.history.length - 1 ] === notesID &&
        notesPane.history_index === notesPane.history.length - 1 &&
        notesPane.history.includes(mainID),
        'setup notes pane scroll/history mismatch: ' + JSON.stringify(notesPane))
  check(mainPane && mainPane.view === mainID &&
        mainPane.history.includes(mainID) &&
        mainPane.history[ mainPane.history_index ] === mainID,
        'setup split main pane mismatch: ' + JSON.stringify(mainPane))
  const notesBefore = findEditableView(beforeSave, 'notes.txt')

  check(notesBefore.modified === true && notesBefore.buffer.point === 4 &&
        notesBefore.buffer.mark != null && notesBefore.buffer.text.includes('UNSAVED'),
        'setup editable modified/point/mark mismatch: ' + JSON.stringify(notesBefore.buffer))

  const stateBefore = await c.request({ v: 1, id: 'state-before', op: 'state' })

  check(stateBefore.ok === true, 'state before save failed')
  checkContract(root, stateBefore.state, stateBefore.frame, 'before-restore')

  const seqBeforeSave = seq
  const saveRes = await c.request({ v: 1, id: 'save-restore', op: 'restore-save' })

  check(saveRes.ok === true && saveRes.restore_file === restorePath &&
        saveRes.seq === seqBeforeSave && saveRes.schema === 'trich-restore' &&
        saveRes.version === 1 && saveRes.buffers >= 1 && saveRes.views >= 3,
        'restore-save failed: ' + JSON.stringify(saveRes))
  check(Fs.existsSync(restorePath), 'restore file not written')
  check((Fs.statSync(restorePath).mode & 0o777) === 0o600,
    'restore file mode want 0600 got ' + (Fs.statSync(restorePath).mode & 0o777).toString(8))
  const bytes1 = Fs.readFileSync(restorePath)
  const saved = JSON.parse(bytes1.toString('utf8'))

  check(saved.schema === 'trich-restore' && saved.version === 1 &&
        saved.context_id === contextId && saved.seq === seqBeforeSave &&
        saved.size.cols === 80 && saved.size.rows === 12,
        'restore schema header mismatch: ' + JSON.stringify({
          schema: saved.schema, version: saved.version, context: saved.context_id,
          seq: saved.seq, size: saved.size }))
  check(saved.domain.context.id === contextId &&
        saved.domain.context.workspace === 'workspace-0' &&
        saved.domain.context.worktree === 'workspace-0' &&
        saved.domain.workspace.kind === 'workspace' &&
        saved.domain.workspace.root === '.' &&
        saved.domain.worktree.kind === 'worktree' &&
        saved.domain.sessions.length === 2,
        'restore context/domain refs mismatch: ' + JSON.stringify(saved.domain))
  check(saved.refs.adapter === 'fake-opencode' &&
        saved.refs.containers.length === 2 &&
        saved.refs.containers.some(x => x.id === 'fake-opencode:ses_main' &&
                                        x.session === 'ses_main') &&
        saved.refs.agents.some(x => x.session === 'ses_sub' &&
                                    x.agent === 'explore'),
        'restore container/agent refs mismatch: ' + JSON.stringify(saved.refs))
  const savedMain = saved.views.find(v => v.id === mainID)

  check(savedMain && savedMain.external &&
        savedMain.external.session_id === 'ses_main' &&
        savedMain.external.container_ref === 'fake-opencode:ses_main' &&
        savedMain.external.parts === undefined &&
        savedMain.external.prompt && savedMain.external.prompt.blocked === 'permission' &&
        savedMain.external.permissions.length === 1 &&
        savedMain.external.questions.length === 1,
        'restore external UI refs/state mismatch: ' + JSON.stringify(savedMain))
  const savedNotes = saved.buffers.find(b => b.name === 'notes.txt')

  check(savedNotes && savedNotes.modified === true && typeof savedNotes.text === 'string' &&
        savedNotes.text.includes('UNSAVED') && savedNotes.mark != null &&
        savedNotes.point === 4,
        'restore modified buffer state mismatch: ' + JSON.stringify(savedNotes))
  const baseRestorePath = Path.join(root, 'restore-base.json')

  Fs.copyFileSync(restorePath, baseRestorePath)
  Fs.chmodSync(baseRestorePath, 0o600)
  const restoreText = bytes1.toString('utf8')

  check(!restoreText.includes(ctx.token), 'capability token leaked into restore file')
  check(!restoreText.includes('"token"') && !restoreText.includes('"secret"'),
    'restore file contains token/secret key')
  const saveRes2 = await c.request({ v: 1, id: 'save-restore-2', op: 'restore-save' })

  check(saveRes2.ok === true && saveRes2.seq === seqBeforeSave,
    'second restore-save failed')
  const bytes2 = Fs.readFileSync(restorePath)

  check(Buffer.compare(bytes1, bytes2) === 0,
    'restore file is not deterministic across back-to-back saves')

  // Malformed restore files are rejected cleanly (exit 2, no workspace escape).
  const badCases = buildBadRestoreCases(root, restorePath, saved)

  for (const bc of badCases) {
    const args = [
      '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
      '--restore-file', bc.path, '--opencode-fixture', fixture,
    ]

    if (!bc.extraArgs.includes('--context-id'))
      args.push('--context-id', contextId)
    args.push(...bc.extraArgs)
    const cp = spawnSync(binary, args, { input: '', encoding: 'utf8', timeout: 5000 })

    if (bc.name === 'bad-buffer-escape') {
      // Relative leading-`..` editable buffer paths are path attempts under
      // the per-buffer cwd restore model (b292811); accept either the strict
      // pre-fix fatal error or the safe salvage path after integration.
      const salvaged = cp.status === 0 &&
        (cp.stderr || '').includes('trich-slice: restore: salvaged')
      const fatal = cp.status === 2 &&
        (cp.stderr || '').includes('trich-slice: restore:')

      check(salvaged || fatal,
        'malformed restore ' + bc.name + ' unexpected outcome status=' +
        cp.status + ' stderr=' + (cp.stderr || '').trim().slice(0, 300))
    }
    else {
      check(cp.status === 2,
        'malformed restore ' + bc.name + ' exit want 2 got ' + cp.status +
        ' stderr=' + (cp.stderr || '').trim())
      check((cp.stderr || '').includes('trich-slice: restore:'),
        'malformed restore ' + bc.name + ' missing structured restore error: ' +
        (cp.stderr || '').trim())
    }
  }
  check(!Fs.existsSync(Path.join(root, 'escape.txt')) &&
        !Fs.existsSync(Path.join(root, '..', 'escaped')), 'malformed restore escaped workspace')

  // Unconfigured restore-save is a structured error.
  const noRestoreRoot = Path.join(root, 'no-restore')
  const noRestoreRuntime = Path.join(noRestoreRoot, 'runtime')

  Fs.mkdirSync(noRestoreRuntime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(noRestoreRuntime, 0o700)
  const nr = await startSocketService({
    runtime: noRestoreRuntime, work, contextId: 'ctx-no-restore', fixture,
    label: 'no-restore',
  })
  const nrc = await connectHello(nr.socketPath, nr.token, 'command')

  r = await nrc.c.request({ v: 1, id: 'nr-save', op: 'restore-save' })

  check(r.ok === false && r.code === 'restore_unconfigured' &&
        r.seq === nrc.res.seq,
        'restore-save without --restore-file should be structured error: ' +
        JSON.stringify(r))
  r = await nrc.c.request({ v: 1, id: 'nr-quit', op: 'quit' })
  check(r.ok === true && r.quitting === true, 'no-restore quit failed')
  const nrExit = await nr.svc.waitExit()

  check(nrExit.code === 0, 'no-restore service quit exit ' + nrExit.code)
  await nrc.c.close()

  // Stop the save context cleanly; socket/token are removed and the restore
  // file remains for the restart (simulating a surviving opencode container).
  const quitRes = await c.request({ v: 1, id: 'quit', op: 'quit' })

  check(quitRes.ok === true && quitRes.quitting === true, 'setup quit failed')
  const exit = await ctx.svc.waitExit()

  check(exit.code === 0, 'save service quit exit want 0 got ' + exit.code)
  check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
    'save service socket/token not cleaned on quit')
  check(!ctx.svc.stderr.includes(ctx.token) && !ctx.svc.stdout.includes(ctx.token),
    'capability token leaked into save service logs')
  await c.close()
  return { root, runtime, work, restorePath, baseRestorePath, contextId,
           beforeSave, saved, token: ctx.token, savedState: stateBefore.state }
}

async function testRestoreReattach(tempRoot, meta) {
  const { root, runtime, work, restorePath, contextId, beforeSave } = meta
  const ctx = await startSocketService({
    runtime, work, contextId, fixture, restoreFile: restorePath,
    reattachDelayMs: 500, reattachTimeoutMs: 2000, label: 'restore-restarted',
  })
  const spawnTime = ctx.svc.t0
  let c

  try {
    const h = await connectHello(ctx.socketPath, ctx.token, 'command')

    c = h.c
    check(h.res.ok === true, 'restored hello failed: ' + JSON.stringify(h.res))
    const viewStart = nowMs()
    const r = await c.request({ v: 1, id: 'first-view', op: 'view' })
    const firstFrameMs = nowMs() - spawnTime
    const viewRttMs = nowMs() - viewStart

    check(r.ok === true, 'first restored view failed')
    check(firstFrameMs <= 100,
      'restore first usable frame ' + firstFrameMs.toFixed(2) + 'ms exceeds 100ms')
    const v1 = r.view

    compareRestoredLayout(beforeSave, v1)
    compareEditableState(beforeSave, v1, 'notes.txt')
    const main1 = compareExternalIdentity(beforeSave, v1, 'ses_main')
    const sub1 = compareExternalIdentity(beforeSave, v1, 'ses_sub')

    check(main1.external.reattach === 'pending' &&
          sub1.external.reattach === 'pending',
          'restored Code views should be pending async reattach: ' +
          JSON.stringify({ main: main1.external.reattach, sub: sub1.external.reattach }))
    check(main1.external.parts.length === 0 && sub1.external.parts.length === 0,
      'restored Code views must not duplicate streamed parts before reattach: ' +
      JSON.stringify({ main: main1.external.parts.length, sub: sub1.external.parts.length }))
    check(v1.buffer && v1.buffer.name === 'notes.txt' && v1.buffer.modified === true &&
          v1.buffer.point === 4 && v1.buffer.mark != null,
          'restored first frame editable canonical buffer mismatch: ' +
          JSON.stringify(v1.buffer))
    check(v1.layout.root.children[ 0 ].scroll.y === 3,
      'restored scroll mismatch: ' + JSON.stringify(v1.layout.root.children[ 0 ].scroll))
    const restoredMainID = findSessionView(beforeSave, 'ses_main').id
    const restoredNotesID = findEditableView(beforeSave, 'notes.txt').id
    const restoredNotesPane = findPaneByID(v1.layout, 'pane-0')
    const restoredMainPane = findPaneByID(v1.layout, 'pane-1')

    check(restoredNotesPane && restoredNotesPane.view === restoredNotesID &&
          restoredNotesPane.scroll.y === 3 &&
          restoredMainPane && restoredMainPane.view === restoredMainID &&
          v1.layout.tabs.length === 1 &&
          v1.layout.tabs[0].id === 'tab-0' &&
          v1.layout.active_tab_index === 0 &&
          v1.layout.tab_bar_hidden === true &&
          v1.layout.active_tab === beforeSave.layout.active_tab &&
          v1.layout.active_pane === 'pane-1' &&
          v1.layout.focus === restoredMainID,
      'restored split layout/focus mismatch: ' +
      JSON.stringify(v1.layout))
    check(v1.domain.sessions.length === 2 &&
          v1.domain.attention.some(a => a.kind === 'permission' && a.id === 'perm_1') &&
          v1.domain.attention.some(a => a.kind === 'question' && a.id === 'form_1'),
          'restored domain attention mismatch: ' + JSON.stringify(v1.domain.attention))

    const stateFirst = await c.request({ v: 1, id: 'state-first', op: 'state' })

    check(stateFirst.ok === true, 'state first failed')
    checkContract(root, stateFirst.state, stateFirst.frame, 'restored-first-frame')

    // Subscriber (read-only window role) receives async reattach updates.
    const subClient = await connectHello(ctx.socketPath, ctx.token, 'read-only')

    check(subClient.res.ok === true, 'read-only subscriber hello failed')
    const subReq = await subClient.c.request({
      v: 1, id: 'sub', op: 'subscribe', since_seq: stateFirst.seq,
    })

    check(subReq.ok === true, 'subscribe failed: ' + JSON.stringify(subReq))
    const subSeq = subReq.seq

    // Agent steering works before async Code reattach completes.
    const steerEarly = await c.request({
      v: 1, id: 'steer-early', op: 'code-steer', session: 'ses_main',
      text: 'early steer', base_seq: subSeq,
    })

    check(steerEarly.ok === true && steerEarly.action === 'session.prompt' &&
          steerEarly.delivery === 'steer' &&
          findSessionView(steerEarly.view, 'ses_main').external.prompt.queued
            .some(q => q.text === 'early steer'),
          'early code-steer failed: ' + JSON.stringify(steerEarly).slice(0, 400))
    const seqAfterEarly = steerEarly.seq

    // Editor open/edit/save works immediately, without waiting for reattach.
    const earlyOpen = await c.request({
      v: 1, id: 'early-open', op: 'open-file', base: 'workspace', path: 'early.txt',
      line: 1, col: 1, base_seq: seqAfterEarly,
    })

    check(earlyOpen.ok === true, 'early open-file failed: ' +
      JSON.stringify(earlyOpen).slice(0, 300))
    const seqEarlyOpen = earlyOpen.seq
    const earlyEdit = await c.request({
      v: 1, id: 'early-edit', op: 'apply', event: [ 'type', 'EARLY' ],
      base_seq: seqEarlyOpen,
    })

    check(earlyEdit.ok === true, 'early edit failed')
    const earlySave = await c.request({
      v: 1, id: 'early-save', op: 'save', base_seq: earlyEdit.seq,
    })

    check(earlySave.ok === true, 'early save failed')
    check(Fs.readFileSync(Path.join(work, 'early.txt'), 'utf8') === 'EARLYearly-base\n',
      'early editor save bytes mismatch: ' +
      JSON.stringify(Fs.readFileSync(Path.join(work, 'early.txt'), 'utf8')))

    // Wait for live reattach events; main/sub become attached with parts.
    const evMain = await subClient.c.waitEvent(e =>
      e.type === 'event' && e.view &&
      (findSessionView(e.view, 'ses_main') || {}).external?.reattach === 'attached' &&
      findSessionView(e.view, 'ses_main').external.parts.some(p => p.type === 'user' &&
        p.text === 'Fix the parser bug') &&
      findSessionView(e.view, 'ses_main').external.parts.some(p => p.type === 'tool' &&
        p.tool === 'read' && p.status === 'completed' && p.output === 'line 3: bad token'),
      'main reattach attached event', 3000)

    const codeAttachMs = nowMs() - spawnTime

    check(evMain.audit && evMain.audit.source === 'opencode' &&
          String(evMain.audit.actor).startsWith('adapter:'),
          'reattach event audit mismatch: ' + JSON.stringify(evMain.audit))
    const evSub = await subClient.c.waitEvent(e =>
      e.type === 'event' && e.view &&
      (findSessionView(e.view, 'ses_sub') || {}).external?.reattach === 'attached' &&
      findSessionView(e.view, 'ses_sub').external.status === 'done' &&
      findSessionView(e.view, 'ses_sub').external.parts.some(p => p.type === 'text' &&
        p.text === 'Found 2 tests'),
      'subagent reattach attached event', 3000)
    const fullReattachMs = nowMs() - spawnTime

    check(fullReattachMs <= 2000,
      'full Code/agent reattach ' + fullReattachMs.toFixed(2) + 'ms exceeds 2000ms')
    const attachedView = evSub.view
    const mainA = findSessionView(attachedView, 'ses_main')
    const subA = findSessionView(attachedView, 'ses_sub')

    check(mainA.title === 'Code: Fix parser' && mainA.external.status === 'busy' &&
          mainA.external.parts.some(p => p.type === 'text' &&
            p.text === 'I will inspect the parser.') &&
          mainA.external.parts.some(p => p.type === 'tool' && p.tool === 'read' &&
            p.status === 'completed' && p.output === 'line 3: bad token') &&
          mainA.external.parts.some(p => p.type === 'tool' && p.tool === 'subagent'),
          'reattached main Code view mismatch: ' +
          JSON.stringify(mainA.external.parts).slice(0, 700))
    check(subA.title.includes('Task: scan tests') &&
          subA.external.status === 'done' &&
          subA.external.parts.some(p => p.type === 'text' && p.text === 'Found 2 tests'),
          'reattached subagent view mismatch: ' + JSON.stringify(subA.external).slice(0, 400))
    check(mainA.external.pending_permission &&
          mainA.external.pending_permission.id === 'perm_1' &&
          mainA.external.pending_question &&
          mainA.external.pending_question.id === 'form_1',
          'reattached permission/question state missing')
    check(!attachedView.domain.attention.some(a => a.kind === 'error'),
      'successful reattach should not leave error attention')
    const maxEventSeq = Math.max(...subClient.c.events.map(e => e.seq))

    check(maxEventSeq > subSeq, 'reattach events did not advance seq')

    // Sync the mutation precondition after observing reattach events so an
    // in-flight attach update cannot make the focus request stale.
    const preFocus = await c.request({ v: 1, id: 'pre-focus-view', op: 'view' })

    check(preFocus.ok === true, 'pre-focus view failed')

    // Focus main Code, steer after attach (usable agent context), then open/
    // edit/search/save a file from the agent context.
    const focusMain = await c.request({
      v: 1, id: 'focus-main', op: 'focus', session: 'ses_main',
      base_seq: preFocus.seq,
    })

    check(focusMain.ok === true && focusMain.view.layout.focus === mainA.id,
      'focus Code after reattach failed: ' + JSON.stringify(focusMain).slice(0, 300))
    const steerStart = nowMs()
    const steer = await c.request({
      v: 1, id: 'steer-after', op: 'code-steer', session: 'ses_main',
      text: 'steer after attach', base_seq: focusMain.seq,
    })

    check(steer.ok === true && steer.action === 'session.prompt' &&
          findSessionView(steer.view, 'ses_main').external.prompt.queued
            .some(q => q.text === 'steer after attach'),
          'steer after attach failed: ' + JSON.stringify(steer).slice(0, 400))
    const usableAgentContextMs = nowMs() - spawnTime
    const steerMs = nowMs() - steerStart

    check(usableAgentContextMs <= 2000,
      'time to usable agent context ' + usableAgentContextMs.toFixed(2) + 'ms exceeds 2000ms')
    const fileStart = nowMs()
    const openFile = await c.request({
      v: 1, id: 'open-parser', op: 'open-file', base: 'workspace', path: 'parser.go',
      line: 2, col: 1, base_seq: steer.seq,
    })

    check(openFile.ok === true, 'open-file after attach failed: ' +
      JSON.stringify(openFile).slice(0, 300))
    const edit = await c.request({
      v: 1, id: 'edit-parser', op: 'apply',
      event: [ 'type', '// restored edit\n' ], base_seq: openFile.seq,
    })

    check(edit.ok === true, 'edit after attach failed')
    const searchStart = await c.request({
      v: 1, id: 'search-start', op: 'apply', event: [ 'key', 'C-s' ],
      base_seq: edit.seq,
    })

    check(searchStart.ok === true && searchStart.view.prompt.active === true &&
          searchStart.view.prompt.kind === 'search', 'search start failed')
    const searchText = await c.request({
      v: 1, id: 'search-text', op: 'apply', event: [ 'type', 'parse' ],
      base_seq: searchStart.seq,
    })

    check(searchText.ok === true && searchText.view.prompt.text === 'parse',
      'search text failed')
    const searchAccept = await c.request({
      v: 1, id: 'search-accept', op: 'apply', event: [ 'key', 'Enter' ],
      base_seq: searchText.seq,
    })

    check(searchAccept.ok === true && searchAccept.view.prompt.active === false,
      'search accept failed')
    const saveParser = await c.request({
      v: 1, id: 'save-parser', op: 'save', base_seq: searchAccept.seq,
    })

    check(saveParser.ok === true && saveParser.view.echo === 'Saved',
      'save parser.go failed')
    const openEditFileMs = nowMs() - fileStart
    const parserText = Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8')

    check(parserText.includes('// restored edit') && parserText.includes('func parse()'),
      'parser.go edit/save bytes mismatch: ' + parserText)
    const stateAfter = await c.request({ v: 1, id: 'st-after', op: 'state' })

    check(stateAfter.ok === true, 'state after reattach failed')
    checkContract(root, stateAfter.state, stateAfter.frame, 'after-reattach')

    // Multi-client socket roles/auth are preserved on the restored service.
    const ro = await connectHello(ctx.socketPath, ctx.token, 'read-only')

    check(ro.res.ok === true, 'read-only hello failed')
    const roView = await ro.c.request({ v: 1, id: 'ro-view', op: 'view' })

    check(roView.ok === true, 'read-only view failed')
    for (const [ op, fields ] of [
      [ 'apply', { event: [ 'type', 'X' ] } ],
      [ 'save', {} ],
      [ 'focus', { session: 'ses_main' } ],
      [ 'restore-save', {} ],
      [ 'lifecycle', { action: 'status' } ],
    ]) {
      const rr = await ro.c.request({ v: 1, id: 'ro-' + op, op, ...fields })

      check(rr.ok === false && rr.code === 'capability_denied' &&
            rr.seq === roView.seq,
            'read-only ' + op + ' not denied cleanly: ' + JSON.stringify(rr).slice(0, 250))
    }
    const editC = await connectHello(ctx.socketPath, ctx.token, 'edit')

    check(editC.res.ok === true, 'edit hello failed')
    const editSave = await editC.c.request({ v: 1, id: 'edit-rs', op: 'restore-save' })

    check(editSave.ok === false && editSave.code === 'capability_denied',
      'edit role restore-save should be denied: ' + JSON.stringify(editSave))
    const editQuit = await editC.c.request({ v: 1, id: 'edit-q', op: 'quit' })

    check(editQuit.ok === false && editQuit.code === 'capability_denied',
      'edit role quit should be denied')
    const badTok = await connectHello(ctx.socketPath, ctx.token + 'x', 'command')

    check(badTok.res.ok === false && badTok.res.code === 'auth_failed',
      'wrong token not rejected on restored service')
    await badTok.c.close()

    // Command restore-save still works and remains token-free.
    const finalSave = await c.request({ v: 1, id: 'final-save', op: 'restore-save' })

    check(finalSave.ok === true, 'restore-save on restored service failed')
    const finalText = Fs.readFileSync(restorePath, 'utf8')

    check(!finalText.includes(ctx.token), 'token leaked into restore after reattach')
    check((Fs.statSync(restorePath).mode & 0o777) === 0o600,
      'restore file mode changed from 0600')

    // Subscribe/update event observer closes; command quit cleans up.
    await ro.c.close()
    await editC.c.close()
    await subClient.c.close()
    const quit = await c.request({ v: 1, id: 'final-quit', op: 'quit' })

    check(quit.ok === true && quit.quitting === true, 'final quit failed')
    const exit = await ctx.svc.waitExit()

    check(exit.code === 0, 'restored service quit exit ' + exit.code)
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
      'restored service socket/token not cleaned on quit')
    check(!ctx.svc.stderr.includes(ctx.token) && !ctx.svc.stdout.includes(ctx.token),
      'capability token leaked into restored service logs')
    console.log('restore-check: PASS first-frame/layout/buffers/reattach/steer/edit/roles ' +
      '(first_frame=' + firstFrameMs.toFixed(2) + 'ms view_rtt=' + viewRttMs.toFixed(2) +
      'ms code_attach=' + codeAttachMs.toFixed(2) + 'ms full_reattach=' +
      fullReattachMs.toFixed(2) + 'ms usable_agent=' + usableAgentContextMs.toFixed(2) +
      'ms steer_rtt=' + steerMs.toFixed(2) + 'ms open_edit_file=' +
      openEditFileMs.toFixed(2) + 'ms)')
    return { firstFrameMs, viewRttMs, codeAttachMs, fullReattachMs,
             usableAgentContextMs, openEditFileMs }
  }
  finally {
    if (c)
      await c.close().catch(() => {})
    if (ctx.svc.exitInfo == null) {
      ctx.svc.kill('SIGKILL')
      await ctx.svc.waitExit().catch(() => {})
    }
  }
}

async function testMissingContainer(tempRoot, meta) {
  const root = Path.join(tempRoot, 'missing')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const restorePath = Path.join(root, 'restore.json')
  const otherFixture = Path.join(root, 'other.events.jsonl')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), meta.saved.buffers[ 0 ].text || '', 'utf8')
  Fs.writeFileSync(Path.join(work, 'early.txt'), 'early-base\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'parser.go'), 'package parser\n', 'utf8')
  Fs.copyFileSync(meta.baseRestorePath, restorePath)
  Fs.writeFileSync(otherFixture,
    '{"type":"session.created","data":{"sessionID":"ses_other","title":"Other","agent":"build"}}\n',
    'utf8')
  const ctx = await startSocketService({
    runtime, work, contextId: meta.contextId, fixture: otherFixture,
    restoreFile: restorePath, reattachDelayMs: 25, reattachTimeoutMs: 250,
    label: 'missing-container',
  })
  let c

  try {
    const h = await connectHello(ctx.socketPath, ctx.token, 'command')

    c = h.c
    const sub = await c.request({
      v: 1, id: 'sub', op: 'subscribe', since_seq: h.res.seq,
    })

    check(sub.ok === true, 'missing subscribe failed')
    const pendingView = await c.request({ v: 1, id: 'v', op: 'view' })

    check(findSessionView(pendingView.view, 'ses_main').external.reattach === 'pending',
      'missing-container first frame should be pending')
    const ev = await c.waitEvent(e =>
      e.type === 'event' && e.view &&
      [ 'ses_main', 'ses_sub' ].every(sid =>
        findSessionView(e.view, sid).external.reattach === 'error'),
      'missing container error event', 2500)

    for (const sid of [ 'ses_main', 'ses_sub' ]) {
      const sv = findSessionView(ev.view, sid)

      check(sv.external.status === 'error' && sv.external.reattach === 'error' &&
            sv.external.error.includes(sid) && sv.external.parts.length === 1 &&
            sv.external.parts[ 0 ].type === 'error' &&
            sv.external.parts[ 0 ].text.includes(sid) &&
            sv.external.pending_permission === undefined &&
            sv.external.pending_question === undefined &&
            !sv.actions.some(a => a.op === 'code-permission' ||
                                  a.op === 'code-question'),
            'missing container error status mismatch for ' + sid + ': ' +
            JSON.stringify(sv.external))
      check(ev.view.domain.attention.some(a => a.kind === 'error' &&
            a.session === sid && a.view === sv.id && a.message &&
            a.message.includes(sid)),
            'missing container error attention missing for ' + sid)
      check(sv.lines.some(l => l.includes('Error:') && l.includes(sid)),
            'missing container error row missing for ' + sid)
    }
    // Editor remains usable while external views are errored.
    const open = await c.request({
      v: 1, id: 'open', op: 'open-file', base: 'workspace', path: 'early.txt',
      line: 1, col: 1, base_seq: ev.seq,
    })

    check(open.ok === true, 'missing-container open-file failed')
    const edit = await c.request({
      v: 1, id: 'edit', op: 'apply', event: [ 'type', 'OK' ],
      base_seq: open.seq,
    })

    check(edit.ok === true, 'missing-container edit failed')
    const save = await c.request({
      v: 1, id: 'save', op: 'save', base_seq: edit.seq,
    })

    check(save.ok === true &&
          Fs.readFileSync(Path.join(work, 'early.txt'), 'utf8') === 'OKearly-base\n',
          'missing-container editor save failed')
    await c.request({ v: 1, id: 'q', op: 'quit' })
    const exit = await ctx.svc.waitExit()

    check(exit.code === 0, 'missing-container quit exit ' + exit.code)
    console.log('restore-check: PASS unreachable/missing container error attention without blocking editor')
  }
  finally {
    if (c)
      await c.close().catch(() => {})
    if (ctx.svc.exitInfo == null) {
      ctx.svc.kill('SIGKILL')
      await ctx.svc.waitExit().catch(() => {})
    }
  }
}

async function testHTTPUnreachable(tempRoot, meta) {
  const root = Path.join(tempRoot, 'http-down')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const restorePath = Path.join(root, 'restore.json')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), meta.saved.buffers[ 0 ].text || '', 'utf8')
  Fs.copyFileSync(meta.baseRestorePath, restorePath)
  const ctx = await startSocketService({
    runtime, work, contextId: meta.contextId,
    opencodeUrl: 'http://127.0.0.1:1', restoreFile: restorePath,
    reattachTimeoutMs: 150, label: 'http-unreachable',
  })
  let c

  try {
    const h = await connectHello(ctx.socketPath, ctx.token, 'command')

    c = h.c
    const sub = await c.request({
      v: 1, id: 'sub', op: 'subscribe', since_seq: h.res.seq,
    })

    check(sub.ok === true, 'http-down subscribe failed')
    const ev = await c.waitEvent(e =>
      e.type === 'event' && e.view &&
      [ 'ses_main', 'ses_sub' ].every(sid =>
        findSessionView(e.view, sid).external.reattach === 'error' &&
        findSessionView(e.view, sid).external.error.includes('timed out')),
      'http unreachable error event', 2500)

    check(ev.view.domain.attention.filter(a => a.kind === 'error').length === 2,
      'http unreachable error attention missing')
    const open = await c.request({
      v: 1, id: 'open', op: 'open-file', base: 'workspace', path: 'notes.txt',
      line: 1, col: 1, base_seq: ev.seq,
    })

    check(open.ok === true, 'http unreachable editor blocked')
    await c.request({ v: 1, id: 'q', op: 'quit' })
    const exit = await ctx.svc.waitExit()

    check(exit.code === 0, 'http unreachable quit exit ' + exit.code)
    console.log('restore-check: PASS unreachable HTTP opencode container error attention')
  }
  finally {
    if (c)
      await c.close().catch(() => {})
    if (ctx.svc.exitInfo == null) {
      ctx.svc.kill('SIGKILL')
      await ctx.svc.waitExit().catch(() => {})
    }
  }
}

async function testHTTPReattach(tempRoot, meta) {
  const root = Path.join(tempRoot, 'http-mock')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const restorePath = Path.join(root, 'restore.json')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'notes.txt'), meta.saved.buffers[ 0 ].text || '', 'utf8')
  Fs.copyFileSync(meta.baseRestorePath, restorePath)
  let promptBody = null
  let streamRes = null
  const server = Http.createServer((req, res) => {
    if (req.method === 'GET' && req.url === '/api/event') {
      streamRes = res
      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' })
      setTimeout(() => {
        if (res.destroyed)
          return
        const evs = [
          { type: 'session.execution.started', data: { sessionID: 'ses_main' } },
          { type: 'session.text.started', data: { sessionID: 'ses_main', assistantMessageID: 'msg_http', ordinal: 0 } },
          { type: 'session.text.delta', data: { sessionID: 'ses_main', assistantMessageID: 'msg_http', ordinal: 0, delta: 'HTTP reattached main' } },
          { type: 'session.text.started', data: { sessionID: 'ses_sub', assistantMessageID: 'msg_http_sub', ordinal: 0 } },
          { type: 'session.text.delta', data: { sessionID: 'ses_sub', assistantMessageID: 'msg_http_sub', ordinal: 0, delta: 'HTTP reattached sub' } },
          { type: 'session.execution.succeeded', data: { sessionID: 'ses_sub' } },
        ]

        for (const ev of evs)
          res.write('data: ' + JSON.stringify(ev) + '\n\n')
      }, 120)
      req.on('close', () => {})
      return
    }
    if (req.method === 'POST' && req.url === '/api/session/ses_main/prompt') {
      let body = ''

      req.on('data', d => { body += d })
      req.on('end', () => {
        promptBody = JSON.parse(body)
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ data: { id: 'http_msg_1' } }))
      })
      return
    }
    res.writeHead(404)
    res.end()
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  const port = server.address().port
  const ctx = await startSocketService({
    runtime, work, contextId: meta.contextId,
    opencodeUrl: 'http://127.0.0.1:' + port, restoreFile: restorePath,
    reattachTimeoutMs: 2000, label: 'http-mock',
  })
  let c

  try {
    const h = await connectHello(ctx.socketPath, ctx.token, 'command')

    c = h.c
    const first = await c.request({ v: 1, id: 'v', op: 'view' })

    check(findSessionView(first.view, 'ses_main').external.reattach === 'pending',
      'HTTP first frame should be pending')
    const sub = await c.request({
      v: 1, id: 'sub', op: 'subscribe', since_seq: first.seq,
    })

    check(sub.ok === true, 'http subscribe failed')
    const ev = await c.waitEvent(e =>
      e.type === 'event' && e.view &&
      findSessionView(e.view, 'ses_main').external.reattach === 'attached' &&
      findSessionView(e.view, 'ses_main').external.parts.some(p => p.text === 'HTTP reattached main') &&
      findSessionView(e.view, 'ses_sub').external.parts.some(p => p.text === 'HTTP reattached sub'),
      'HTTP reattach event', 3000)

    check(findSessionView(ev.view, 'ses_main').external.adapter === 'http-opencode' &&
          findSessionView(ev.view, 'ses_main').external.status === 'busy',
          'HTTP reattach view identity/status mismatch')
    const steer = await c.request({
      v: 1, id: 'steer', op: 'code-steer', session: 'ses_main',
      text: 'http steer', base_seq: ev.seq,
    })

    check(steer.ok === true && steer.adapter === 'http-opencode' &&
          steer.action === 'session.prompt' && steer.delivery === 'steer',
          'HTTP code-steer failed: ' + JSON.stringify(steer).slice(0, 400))
    check(promptBody && promptBody.text === 'http steer' && promptBody.delivery === 'steer',
          'HTTP prompt request payload mismatch: ' + JSON.stringify(promptBody))
    await c.request({ v: 1, id: 'q', op: 'quit' })
    const exit = await ctx.svc.waitExit()

    check(exit.code === 0, 'http mock quit exit ' + exit.code)
    console.log('restore-check: PASS HTTP/SSE reattach + steering against mock opencode server')
  }
  finally {
    if (streamRes)
      streamRes.end()
    if (c)
      await c.close().catch(() => {})
    if (ctx.svc.exitInfo == null) {
      ctx.svc.kill('SIGKILL')
      await ctx.svc.waitExit().catch(() => {})
    }
    await new Promise(resolve => server.close(resolve))
  }
}

async function testIsolation(tempRoot) {
  const root = Path.join(tempRoot, 'isolation')
  const contexts = []

  for (let i = 1; i <= 4; i++) {
    const dir = Path.join(root, 'ctx' + i)
    const runtime = Path.join(dir, 'runtime')
    const work = Path.join(dir, 'work')

    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    Fs.writeFileSync(Path.join(work, 'ctx' + i + '.txt'), 'ctx' + i + '\n', 'utf8')
    Fs.writeFileSync(Path.join(work, 'notes.txt'),
      'line1\nline2\nline3\n', 'utf8')
    contexts.push({
      i, dir, runtime, work,
      contextId: 'ctx-iso-' + i,
      restoreFile: Path.join(dir, 'restore.json'),
      fixture,
      reattachDelayMs: 40,
      reattachTimeoutMs: 2000,
      label: 'iso-' + i,
    })
  }

  try {
    for (const c of contexts) {
      const started = await startSocketService(c)

      c.svc = started.svc
      c.socketPath = started.socketPath
      c.tokenPath = started.tokenPath
      c.token = started.token
      const h = await connectHello(c.socketPath, c.token, 'command')

      c.client = h.c
      let seq = h.res.seq
      const r = await c.client.request({
        v: 1, id: 'open', op: 'open-file', base: 'workspace', path: 'ctx' + c.i + '.txt',
        line: 1, col: 1, base_seq: seq,
      })

      check(r.ok === true, 'iso ctx' + c.i + ' open failed')
      seq = r.seq
      const edit = await c.client.request({
        v: 1, id: 'edit', op: 'apply', event: [ 'type', 'X' + c.i ],
        base_seq: seq,
      })

      check(edit.ok === true, 'iso ctx' + c.i + ' edit failed')
      seq = edit.seq
      const save = await c.client.request({
        v: 1, id: 'save', op: 'save', base_seq: seq,
      })

      check(save.ok === true, 'iso ctx' + c.i + ' save failed')
      c.seq = save.seq
      c.state = (await c.client.request({ v: 1, id: 'state', op: 'state' })).state
      c.view = (await c.client.request({ v: 1, id: 'view', op: 'view' })).view
    }
    for (const c of contexts)
      check(Fs.readFileSync(Path.join(c.work, 'ctx' + c.i + '.txt'), 'utf8') ===
            'X' + c.i + 'ctx' + c.i + '\n', 'iso ctx' + c.i + ' workspace mismatch')

    const target = contexts[ 1 ]
    const savedRes = await target.client.request({
      v: 1, id: 'rs', op: 'restore-save',
    })

    check(savedRes.ok === true, 'iso ctx2 restore-save failed')
    const oldSocket = target.socketPath
    const oldToken = target.token
    const oldTokenMode = Fs.statSync(target.tokenPath).mode & 0o777

    await target.client.request({ v: 1, id: 'q', op: 'quit' })
    const exit = await target.svc.waitExit()

    check(exit.code === 0 && !Fs.existsSync(oldSocket),
      'iso ctx2 stop failed')
    await target.client.close()

    // Restart/restore only ctx2.
    const restarted = await startSocketService(target)

    target.svc = restarted.svc
    target.socketPath = restarted.socketPath
    target.tokenPath = restarted.tokenPath
    target.token = restarted.token
    const h = await connectHello(target.socketPath, target.token, 'command')

    target.client = h.c
    const first = await target.client.request({ v: 1, id: 'v1', op: 'view' })

    check(first.ok === true &&
          first.view.buffer.name === 'ctx2.txt' &&
          first.view.buffer.text === 'X2ctx2\n' &&
          findSessionView(first.view, 'ses_main').external.reattach === 'pending',
          'iso ctx2 restored first frame mismatch')
    const isoSub = await target.client.request({
      v: 1, id: 'iso-sub', op: 'subscribe', since_seq: first.seq,
    })

    check(isoSub.ok === true, 'iso ctx2 subscribe failed')
    await target.client.waitEvent(e =>
      e.type === 'event' && e.view &&
      [ 'ses_main', 'ses_sub' ].every(sid =>
        findSessionView(e.view, sid).external.reattach === 'attached'),
      'iso ctx2 reattach', 3000)

    // Other contexts untouched: same process, socket, token (incl. mode), seq,
    // state/view, and workspace bytes.
    for (const c of contexts) {
      if (c === target)
        continue
      check(c.svc.exitInfo == null, 'iso ctx' + c.i + ' exited during ctx2 restore')
      check(Fs.existsSync(c.socketPath), 'iso ctx' + c.i + ' socket disappeared')
      check(Fs.existsSync(c.tokenPath), 'iso ctx' + c.i + ' token disappeared')
      check((Fs.statSync(c.tokenPath).mode & 0o777) === 0o600,
        'iso ctx' + c.i + ' token mode changed')
      check(Fs.readFileSync(c.tokenPath, 'utf8').trim() === c.token,
        'iso ctx' + c.i + ' token value changed')
      const r = await c.client.request({ v: 1, id: 'iso-recheck', op: 'state' })

      check(r.ok === true && r.seq === c.seq && r.state === c.state,
        'iso ctx' + c.i + ' state/seq changed by ctx2 restore')
      const rv = await c.client.request({ v: 1, id: 'iso-recheck-v', op: 'view' })

      check(rv.ok === true && rv.seq === c.seq &&
            rv.view.buffer.name === c.view.buffer.name,
            'iso ctx' + c.i + ' view changed by ctx2 restore')
      check(Fs.readFileSync(Path.join(c.work, 'ctx' + c.i + '.txt'), 'utf8') ===
            'X' + c.i + 'ctx' + c.i + '\n',
            'iso ctx' + c.i + ' workspace changed by ctx2 restore')
    }
    check(oldTokenMode === 0o600, 'iso ctx2 token mode was not 0600')
    check(target.token !== oldToken, 'iso ctx2 token not regenerated on restart')

    // A restore file from ctx2 cannot be loaded for another context id.
    const cp = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', target.work, '--context-id', 'ctx-iso-1',
      '--restore-file', target.restoreFile, '--opencode-fixture', fixture,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(cp.status === 2 && (cp.stderr || '').includes('does not match context'),
      'ctx2 restore file loaded under ctx-iso-1: status=' + cp.status +
      ' stderr=' + (cp.stderr || '').trim())

    // Mixed-version gate: a future restore schema version is rejected cleanly.
    const future = JSON.parse(Fs.readFileSync(target.restoreFile, 'utf8'))

    future.version = 2
    const futurePath = Path.join(root, 'future.json')

    Fs.writeFileSync(futurePath, JSON.stringify(future), 'utf8')
    const cpv = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', target.work, '--context-id', target.contextId,
      '--restore-file', futurePath, '--opencode-fixture', fixture,
    ], { input: '', encoding: 'utf8', timeout: 5000 })

    check(cpv.status === 2 &&
          (cpv.stderr || '').toLowerCase().includes('unsupported restore version: 2'),
          'future restore schema version not rejected cleanly: ' +
          (cpv.stderr || '').trim())

    await target.client.request({ v: 1, id: 'q2', op: 'quit' })
    const exit2 = await target.svc.waitExit()

    check(exit2.code === 0, 'iso ctx2 final quit failed')
    for (const c of contexts) {
      if (c === target)
        continue
      await c.client.request({ v: 1, id: 'quit-all', op: 'quit' })
      const e = await c.svc.waitExit()

      check(e.code === 0, 'iso ctx' + c.i + ' quit failed')
      check(!Fs.existsSync(c.socketPath) && !Fs.existsSync(c.tokenPath),
        'iso ctx' + c.i + ' cleanup incomplete')
      await c.client.close()
    }
    await target.client.close()
    console.log('restore-check: PASS 4-context isolation + context-id/schema-version gates')
  }
  finally {
    for (const c of contexts) {
      if (c.client)
        await c.client.close().catch(() => {})
      if (c.svc && c.svc.exitInfo == null) {
        c.svc.kill('SIGKILL')
        await c.svc.waitExit().catch(() => {})
      }
    }
  }
}

async function measureRestoreRuns(tempRoot, meta, runs = 5) {
  const root = Path.join(tempRoot, 'metrics')
  const samples = []

  Fs.mkdirSync(root, { recursive: true })
  for (let i = 0; i < runs; i++) {
    const runRoot = Path.join(root, 'run' + i)
    const runtime = Path.join(runRoot, 'runtime')
    const work = Path.join(runRoot, 'work')
    const restorePath = Path.join(runRoot, 'restore.json')

    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    Fs.writeFileSync(Path.join(work, 'notes.txt'), meta.saved.buffers[ 0 ].text || '', 'utf8')
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
    Fs.writeFileSync(Path.join(work, 'early.txt'), 'early-base\n', 'utf8')
    Fs.copyFileSync(meta.baseRestorePath, restorePath)
    const ctx = await startSocketService({
      runtime, work, contextId: meta.contextId, fixture,
      restoreFile: restorePath, reattachDelayMs: 200, reattachTimeoutMs: 2000,
      label: 'metric-' + i,
    })
    let c

    try {
      const h = await connectHello(ctx.socketPath, ctx.token, 'command')

      c = h.c
      const tView = nowMs()
      const first = await c.request({ v: 1, id: 'v', op: 'view' })
      const firstFrameMs = nowMs() - ctx.svc.t0
      const viewRttMs = nowMs() - tView

      check(first.ok === true &&
            findSessionView(first.view, 'ses_main').external.reattach === 'pending' &&
            first.view.buffer.name === 'notes.txt',
            'metric run ' + i + ' first frame not restored/pending')
      await c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: first.seq })
      await c.waitEvent(e =>
        e.type === 'event' && e.view &&
        [ 'ses_main', 'ses_sub' ].every(sid =>
          findSessionView(e.view, sid).external.reattach === 'attached') &&
        findSessionView(e.view, 'ses_main').external.parts.some(p =>
          p.type === 'tool' && p.tool === 'read' && p.status === 'completed') &&
        findSessionView(e.view, 'ses_sub').external.status === 'done' &&
        findSessionView(e.view, 'ses_sub').external.parts.some(p =>
          p.type === 'text' && p.text === 'Found 2 tests'),
        'metric reattach event', 3000)
      const fullReattachMs = nowMs() - ctx.svc.t0
      const cur = await c.request({ v: 1, id: 'cur', op: 'view' })
      const steer = await c.request({
        v: 1, id: 'steer', op: 'code-steer', session: 'ses_main',
        text: 'metric steer', base_seq: cur.seq,
      })

      check(steer.ok === true, 'metric steer failed: ' +
        JSON.stringify(steer).slice(0, 300))
      const usableAgentContextMs = nowMs() - ctx.svc.t0
      const tFile = nowMs()
      const open = await c.request({
        v: 1, id: 'open', op: 'open-file', base: 'workspace', path: 'parser.go',
        line: 2, col: 1, base_seq: steer.seq,
      })

      check(open.ok === true, 'metric open failed')
      const edit = await c.request({
        v: 1, id: 'edit', op: 'apply', event: [ 'type', '// metric\n' ],
        base_seq: open.seq,
      })

      check(edit.ok === true, 'metric edit failed')
      const save = await c.request({
        v: 1, id: 'save', op: 'save', base_seq: edit.seq,
      })

      check(save.ok === true, 'metric save failed')
      const openEditFileMs = nowMs() - tFile

      samples.push({
        first_frame_ms: +firstFrameMs.toFixed(3),
        view_rtt_ms: +viewRttMs.toFixed(3),
        code_attach_ms: +fullReattachMs.toFixed(3),
        full_reattach_ms: +fullReattachMs.toFixed(3),
        usable_agent_context_ms: +usableAgentContextMs.toFixed(3),
        open_edit_file_ms: +openEditFileMs.toFixed(3),
      })
      await c.request({ v: 1, id: 'q', op: 'quit' })
      const exit = await ctx.svc.waitExit()

      check(exit.code === 0, 'metric run quit exit ' + exit.code)
    }
    finally {
      if (c)
        await c.close().catch(() => {})
      if (ctx.svc.exitInfo == null) {
        ctx.svc.kill('SIGKILL')
        await ctx.svc.waitExit().catch(() => {})
      }
    }
  }
  const metricKeys = [ 'first_frame_ms', 'view_rtt_ms', 'code_attach_ms',
                       'full_reattach_ms', 'usable_agent_context_ms', 'open_edit_file_ms' ]
  const medians = {}

  for (const k of metricKeys)
    medians[ k ] = +median(samples.map(s => s[ k ])).toFixed(3)
  check(medians.first_frame_ms <= 100,
    'median restore first frame ' + medians.first_frame_ms + 'ms exceeds 100ms')
  check(medians.full_reattach_ms <= 2000,
    'median full agent/container reattach ' + medians.full_reattach_ms + 'ms exceeds 2000ms')
  check(medians.usable_agent_context_ms <= 2000,
    'median usable agent context ' + medians.usable_agent_context_ms + 'ms exceeds 2000ms')
  console.log('restore-check: metrics runs=' + runs + ' ' + JSON.stringify({ medians, runs: samples }))
  return { runs: samples, medians }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-restore-check-'))
  const t0 = nowMs()

  try {
    const meta = await testBuildAndSave(tempRoot)

    await testRestoreSalvage(tempRoot)
    await testRestoreReattach(tempRoot, meta)
    await testMissingContainer(tempRoot, meta)
    await testHTTPUnreachable(tempRoot, meta)
    await testHTTPReattach(tempRoot, meta)
    await testIsolation(tempRoot)
    await measureRestoreRuns(tempRoot, meta, 5)
    console.log('restore-check: PASS all M3-T5 restore/reattach checks in ' +
      (nowMs() - t0) + 'ms')
  }
  finally {
    if (!Process.env.TRICH_KEEP_RESTORE)
      Fs.rmSync(tempRoot, { recursive: true, force: true })
    else
      console.log('restore-check: kept temp root ' + tempRoot)
  }
}

try {
  await main()
}
catch (err) {
  console.error('restore-check: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
