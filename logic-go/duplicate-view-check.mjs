#!/usr/bin/env node

// Focused split-duplication / duplicate-view targeting matrix (todo 055).
// Uses the same view ID split into two (and briefly three) panes and asserts
// pane resolution and isolation for:
//   - focus (active-tab showing preference, explicit pane+view occurrence,
//     missing explicit occurrence structured error/no mutation)
//   - tab select/next/prev/close (active-pane containment fallback, explicit
//     pane, non-active pane fallback, no view/buffer loss or wrong-pane
//     mutation)
//   - per-pane history back/forward (explicit pane and active-pane default)
//   - view-scroll (explicit pane, active pane showing, first showing pane,
//     active-pane containment fallback, no scatter to hidden duplicate)
//   - pane close/max collapse focus with duplicated views (no view/buffer
//     loss)
//   - attention focus across duplicated external Code views
//   - restore-save/reload preserving duplicated layout/tabs/focus/history/
//     scroll and post-restore duplicate targeting
// Node stdlib only; accepts the service binary path.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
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

async function waitUntil(fn, desc, timeoutMs = 5000, intervalMs = 10) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    const value = await fn()

    if (value)
      return value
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

async function openService(work, extraArgs, opts = {}) {
  const role = opts.role || 'edit'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...(extraArgs || []),
    '--context-id', opts.contextId || 'ctx-dup',
    '--role', role,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const s = new StdioSession(args, opts.env)
  let counter = 0
  const rawRequest = async (op, fields = {}) => {
    if (typeof op !== 'string')
      return await s.request(op)
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await rawRequest('hello', {
    protocol: 'trich-context', protocol_version: 1, role,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  const svc = { s, request: rawRequest, seq: null, ctx: opts.contextId || 'ctx-dup' }
  const initial = await rawRequest('view')

  check(initial.ok === true, 'initial view failed: ' + JSON.stringify(initial).slice(0, 300))
  svc.seq = initial.seq
  return svc
}

async function closeService(svc) {
  try {
    await svc.s.close()
  }
  catch (err) {
    if (svc.s.exited == null)
      svc.s.child.kill('SIGKILL')
    await svc.s.exitPromise.catch(() => {})
    throw err
  }
}

async function op(svc, name, fields = {}) {
  const r = await svc.request(name, fields)

  check(r.ok === true, name + ' failed: ' + JSON.stringify(r).slice(0, 500))
  svc.seq = r.seq
  return r
}

function writeLines(path, prefix) {
  const lines = []

  for (let i = 0; i < 40; i++)
    lines.push(prefix + ' line ' + i)
  Fs.writeFileSync(path, lines.join('\n') + '\n', 'utf8')
}

function writeWork(work, names) {
  Fs.mkdirSync(work, { recursive: true })
  for (const name of names)
    writeLines(Path.join(work, name), name.replace(/\.txt$/, ''))
}

function findPane(view, id) {
  const walk = node => {
    if (!node)
      return null
    if (node.kind === 'pane')
      return node.id === id ? node : null
    for (const child of node.children || []) {
      const found = walk(child)

      if (found)
        return found
    }
    return null
  }

  return walk(view.layout && view.layout.root)
}

function findPaneInLayout(layout, id) {
  if (!layout)
    return null
  const roots = []
  if (layout.root)
    roots.push(layout.root)
  for (const t of layout.tabs || [])
    if (t && t.root)
      roots.push(t.root)
  const walk = node => {
    if (!node)
      return null
    if (node.kind === 'pane')
      return node.id === id ? node : null
    for (const child of node.children || []) {
      const found = walk(child)

      if (found)
        return found
    }
    return null
  }
  for (const root of roots) {
    const found = walk(root)
    if (found)
      return found
  }
  return null
}

function paneState(pane) {
  return {
    view: pane.view || '',
    scroll: pane.scroll ? { x: pane.scroll.x, y: pane.scroll.y } : null,
    history: (pane.history || []).slice(),
    history_index: pane.history_index,
  }
}

function assertPaneState(pane, want, label) {
  const got = paneState(pane)

  check(JSON.stringify(got) === JSON.stringify(want),
    label + ' mismatch: want ' + JSON.stringify(want) + ' got ' + JSON.stringify(got))
}

function assertPaneUnchanged(view, id, before, label) {
  const pane = findPane(view, id)

  check(pane != null, label + ': pane ' + id + ' missing')
  assertPaneState(pane, before, label + ' pane ' + id)
}

function editableView(view, name) {
  return view.views.find(v => v.kind === 'editable' && v.buffer && v.buffer.name === name)
}

function externalView(view, sessionID) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionID)
}

function assertAllViewsPresent(view, ids, names, label) {
  for (const id of ids)
    check(view.views.some(v => v.id === id), label + ': view ' + id + ' was lost')
  for (const name of names)
    check(editableView(view, name) != null, label + ': buffer ' + name + ' was lost')
}

async function testEditableFocusTabTargeting(root) {
  const work = Path.join(root, 'targeting-work')

  writeWork(work, [ 'alpha.txt', 'beta.txt', 'gamma.txt' ])
  const svc = await openService(work, [], {
    contextId: 'ctx-dup-targeting', role: 'command',
  })

  try {
    let r = await op(svc, 'open-file', { path: 'alpha.txt' })
    const aID = r.view_id

    r = await op(svc, 'open-file', { path: 'beta.txt' })
    const bID = r.view_id

    check(r.view.layout.tabs.length === 2 && r.view.layout.active_tab_index === 1 &&
      r.view.layout.tabs[0].view === aID && r.view.layout.tabs[1].view === bID &&
      r.view.layout.root.view === bID && r.view.layout.root.tabs === undefined,
      'open-file area tab setup mismatch: ' + JSON.stringify(r.view.layout))

    // Split alpha into the active beta area tab: pane-0/beta stays untouched,
    // fresh pane gets duplicated alpha and becomes active; other tab layout
    // is unchanged.
    r = await op(svc, 'pane', {
      action: 'split', orientation: 'vertical', view: aID,
    })
    check(r.pane !== r.view.layout.tabs[1].active_pane && r.focus === aID &&
      r.view.layout.active_pane === r.pane,
      'split alpha focus/pane mismatch: ' + JSON.stringify(r).slice(0, 400))
    const betaBeforeSplit = findPane(r.view, 'pane-1')
    const alphaTabBefore = r.view.layout.tabs[0]

    check(betaBeforeSplit && betaBeforeSplit.view === bID &&
      r.view.layout.root.kind === 'split' &&
      r.view.layout.root.orientation === 'vertical' &&
      r.view.layout.root.children[0].view === bID &&
      r.view.layout.root.children[1].view === aID &&
      r.view.layout.root.children[0].tabs === undefined &&
      alphaTabBefore.view === aID,
      'split duplication layout mismatch: ' + JSON.stringify(r.view.layout))
    const p0Base = paneState(r.view.layout.root.children[0])
    const p1Base = paneState(r.view.layout.root.children[1])
    const splitPaneID = r.pane

    // Active split pane shows alpha, so focus by view stays there.
    r = await op(svc, 'focus', { view: aID })
    check(r.pane === splitPaneID && r.focus === aID &&
      r.view.layout.active_pane === splitPaneID,
      'focus active-pane showing duplicate mismatch: ' + JSON.stringify(r).slice(0, 400))
    assertPaneUnchanged(r.view, 'pane-1', p0Base, 'focus showing')
    assertPaneUnchanged(r.view, splitPaneID, p1Base, 'focus showing')

    // Focus source pane (beta): focus alpha must prefer split pane showing it.
    r = await op(svc, 'pane', { action: 'focus', pane: 'pane-1' })
    check(r.view.layout.active_pane === 'pane-1' && r.focus === bID,
      'pane focus pane-1 mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await op(svc, 'focus', { view: aID })
    check(r.pane === splitPaneID && r.focus === aID &&
      r.view.layout.active_pane === splitPaneID,
      'focus duplicate did not prefer actively showing pane: ' +
      JSON.stringify(r).slice(0, 400))
    assertPaneUnchanged(r.view, 'pane-1', p0Base, 'focus showing preference')
    assertPaneUnchanged(r.view, splitPaneID, p1Base, 'focus showing preference')

    // Explicit pane+view replaces that pane's view in place.
    r = await op(svc, 'focus', { pane: 'pane-1', view: aID })
    check(r.pane === 'pane-1' && r.focus === aID &&
      r.view.layout.active_pane === 'pane-1' &&
      findPane(r.view, 'pane-1').view === aID,
      'explicit pane+view focus mismatch: ' + JSON.stringify(r).slice(0, 400))
    assertPaneUnchanged(r.view, splitPaneID, p1Base, 'explicit pane+view')

    // Missing view in explicit pane is a structured error with no mutation.
    const seqBeforeError = svc.seq
    const err = await svc.request('focus', { pane: 'pane-1', view: 'view-999' })

    check(err.ok === false && err.code === 'view_not_found' && err.seq === seqBeforeError,
      'explicit pane+missing view error mismatch: ' + JSON.stringify(err).slice(0, 300))
    r = await op(svc, 'view')
    assertPaneUnchanged(r.view, splitPaneID, p1Base, 'explicit pane error no mutation')

    // Area tab next/prev/select cycle complete tab layouts.
    r = await op(svc, 'tab', { action: 'next' })
    check(r.ok === true && r.view.layout.active_tab_index === 0 &&
      r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.id === 'pane-0' && r.focus === aID,
      'tab next layout swap mismatch: ' + JSON.stringify(r.view.layout))
    r = await op(svc, 'tab', { action: 'prev' })
    check(r.ok === true && r.view.layout.active_tab_index === 1 &&
      r.view.layout.root.kind === 'split' && r.focus === aID,
      'tab prev layout swap mismatch: ' + JSON.stringify(r.view.layout))
    const activeTabID = r.view.layout.active_tab
    r = await op(svc, 'tab', { action: 'select', tab_index: 0 })
    check(r.view.layout.active_tab_index === 0 && r.view.layout.focus === aID &&
      r.view.layout.tabs.length === 2,
      'tab select index 0 mismatch')
    r = await op(svc, 'tab', { action: 'select', tab_id: activeTabID })
    check(r.view.layout.active_tab_index === 1 && r.view.layout.active_tab === activeTabID &&
      r.view.layout.root.kind === 'split',
      'tab select tab_id mismatch: ' + JSON.stringify(r.view.layout))
    r = await op(svc, 'tab', { action: 'select', view: aID })
    check(r.ok === true && r.view.layout.active_tab_index === 1 &&
      r.view.layout.tabs[1].id === activeTabID,
      'tab select by view mismatch: ' + JSON.stringify(r.view.layout))

    // Add tab duplicates the active split layout with fresh pane ids; source
    // tab panes stay untouched; all layouts independent.
    const sourceRootBefore = JSON.stringify(r.view.layout.root)
    r = await op(svc, 'tab', { action: 'add' })
    check(r.ok === true && r.view.layout.tabs.length === 3 &&
      r.view.layout.active_tab_index === 2 && r.view.layout.root.kind === 'split' &&
      r.view.layout.root.children[1].view === aID,
      'add tab duplicate split layout mismatch: ' + JSON.stringify(r.view.layout))
    const clonedIDs = r.view.layout.root.children.map(c => c.id)
    check(clonedIDs[0] !== 'pane-1' && clonedIDs[1] !== splitPaneID &&
      !clonedIDs.includes('pane-1') && !clonedIDs.includes(splitPaneID),
      'add tab did not assign fresh pane ids: ' + clonedIDs.join(','))
    r = await op(svc, 'tab', { action: 'select', tab_id: activeTabID })
    check(JSON.stringify(r.view.layout.root) === sourceRootBefore,
      'add tab mutated source tab layout')

    // Close background alpha tab by tab_index: active split tab stays; alpha
    // view still displayed by split tab, so ring preserves it.
    const beforeCloseActive = r.view.layout.active_tab_index
    r = await op(svc, 'tab', { action: 'close', tab_index: 0 })
    check(r.ok === true && r.changed === true && r.view.layout.tabs.length === 2 &&
      r.view.layout.active_tab_index === beforeCloseActive - 1,
      'close background tab mismatch: ' + JSON.stringify(r.view.layout))
    check(findPane(r.view, splitPaneID) != null,
      'close background tab mutated active split tab')

    // Close active tab: deterministic neighbor becomes active; views survive.
    r = await op(svc, 'tab', { action: 'close' })
    check(r.ok === true && r.view.layout.tabs.length === 1 &&
      r.view.layout.active_tab_index === 0 &&
      r.view.layout.root.kind === 'split',
      'close active tab mismatch: ' + JSON.stringify(r.view.layout))
    assertAllViewsPresent(r.view, [ aID, bID ], [ 'alpha.txt', 'beta.txt' ],
      'tab close active')

    // Last remaining functional area tab closes into hidden-bar/tabless live
    // state: the tab/split panes/views stay exactly live beneath the hidden
    // bar (always one implicit tab), bar visible false/no reserved row.
    const lastClose = await op(svc, 'tab', { action: 'close' })
    check(lastClose.ok === true && lastClose.changed === true &&
      lastClose.tabs === 1 && lastClose.active_tab_index === 0 &&
      lastClose.tab_bar_hidden === true &&
      lastClose.closed_tab_id && lastClose.focus === aID &&
      (lastClose.view.layout.tabs || []).length === 1 &&
      lastClose.view.layout.active_tab !== undefined &&
      lastClose.view.layout.active_tab_index === 0 &&
      lastClose.view.layout.tab_bar_hidden === true &&
      lastClose.view.layout.root.kind === 'split' &&
      lastClose.view.layout.root.rect.y === 0 &&
      lastClose.view.layout.root.children.length === 2 &&
      lastClose.view.layout.root.children[1].view === aID,
      'close last area tab hidden-live response mismatch: ' +
      JSON.stringify(lastClose).slice(0, 400))
    assertAllViewsPresent(lastClose.view, [ aID, bID ],
      [ 'alpha.txt', 'beta.txt' ], 'close last tab')
    const hiddenPrev = await svc.request('tab', { action: 'prev' })
    const hiddenAfter = await op(svc, 'view')
    check(hiddenPrev.ok === false && hiddenPrev.reason === 'tab_bar_hidden' &&
      hiddenPrev.no_mutation === true &&
      hiddenAfter.view.layout.tab_bar_hidden === true &&
      (hiddenAfter.view.layout.tabs || []).length === 1,
      'hidden-bar prev no-op mismatch: ' + JSON.stringify(hiddenPrev).slice(0, 400))
    console.log('duplicate-view-check: PASS focus/tab select-next-prev-close targeting')
  }
  finally {
    await closeService(svc)
  }
}

async function testHistoryScrollCloseMaxAndRestore(root) {
  const work = Path.join(root, 'matrix-work')
  const restorePath = Path.join(root, 'duplicate-restore.json')
  const contextID = 'ctx-dup-matrix'
  const names = [ 'alpha.txt', 'beta.txt' ]

  writeWork(work, names)
  let svc = await openService(work, [], {
    contextId: contextID, role: 'command', restoreFile: restorePath,
  })

  try {
    let r = await op(svc, 'open-file', { path: 'alpha.txt' })
    const aID = r.view_id

    r = await op(svc, 'open-file', { path: 'beta.txt' })
    const bID = r.view_id
    // Return to alpha tab and split beta into it: active tab root split has
    // pane-0 alpha + duplicated beta; beta tab remains independent.
    r = await op(svc, 'tab', { action: 'select', tab_index: 0 })
    r = await op(svc, 'pane', {
      action: 'split', orientation: 'vertical', view: bID,
    })
    const splitBetaID = r.pane

    check(r.focus === bID && r.view.layout.root.kind === 'split' &&
      r.view.layout.root.children[0].view === aID &&
      r.view.layout.root.children[1].view === bID,
      'history/scroll split failed: ' + JSON.stringify(r.view.layout))

    // Independent per-pane history: pane-0 alpha->beta->back alpha->forward beta.
    r = await op(svc, 'focus', { pane: 'pane-0', view: bID })
    check(r.view.layout.focus === bID && findPane(r.view, 'pane-0').view === bID,
      'explicit focus pane-0 beta failed')
    r = await op(svc, 'history', { action: 'back', pane: 'pane-0' })
    check(r.ok === true && r.focus === aID && findPane(r.view, 'pane-0').view === aID,
      'history pane-0 back mismatch: ' + JSON.stringify(r).slice(0, 300))
    const splitBefore = paneState(findPane(r.view, splitBetaID))
    r = await op(svc, 'history', { action: 'forward', pane: 'pane-0' })
    check(r.ok === true && r.focus === bID && findPane(r.view, 'pane-0').view === bID,
      'history pane-0 forward mismatch: ' + JSON.stringify(r).slice(0, 300))
    assertPaneUnchanged(r.view, splitBetaID, splitBefore, 'history pane-0 forward')

    // view-scroll with view target prefers the active pane showing beta
    // (pane-0 after history forward); explicit pane targets the split copy.
    r = await op(svc, 'view-scroll', { view: bID, y: 7 })
    check(r.ok === true && r.pane === 'pane-0' && r.scroll.y === 7 &&
      findPane(r.view, 'pane-0').scroll.y === 7 &&
      findPane(r.view, splitBetaID).scroll.y === 0,
      'view-scroll duplicate view mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await op(svc, 'view-scroll', { pane: splitBetaID, y: 7 })
    check(r.ok === true && r.pane === splitBetaID &&
      findPane(r.view, splitBetaID).scroll.y === 7,
      'view-scroll explicit split pane mismatch: ' + JSON.stringify(r.view.layout))
    r = await op(svc, 'view-scroll', { pane: 'pane-0', y: 3 })
    check(r.ok === true && r.pane === 'pane-0' &&
      findPane(r.view, 'pane-0').scroll.y === 3 &&
      findPane(r.view, splitBetaID).scroll.y === 7,
      'view-scroll explicit pane mismatch: ' + JSON.stringify(r.view.layout))

    // Set pane-0 back to alpha via explicit pane focus for pre-restore shape.
    r = await op(svc, 'focus', { pane: 'pane-0', view: aID })
    check(r.focus === aID && findPane(r.view, 'pane-0').view === aID,
      'pre-restore focus pane-0 alpha failed')
    const expectedP0 = {
      view: aID, scroll: { x: 0, y: 3 },
      history: [ aID, bID, aID ], history_index: 2,
    }
    const expectedP1 = {
      view: bID, scroll: { x: 0, y: 7 },
      history: [ bID ], history_index: 0,
    }
    assertPaneState(findPane(r.view, 'pane-0'), expectedP0, 'pre-restore pane-0')
    assertPaneState(findPane(r.view, splitBetaID), expectedP1, 'pre-restore split pane')
    check(r.view.layout.active_pane === 'pane-0' && r.view.layout.focus === aID &&
      r.view.layout.active_tab_index === 0 && r.view.layout.tabs.length === 2,
      'pre-restore layout mismatch: ' + JSON.stringify(r.view.layout))

    // Save restore with area tabs, active split layout, per-pane history/scroll.
    r = await op(svc, 'restore-save')
    check(r.ok === true && Fs.existsSync(restorePath),
      'restore-save failed: ' + JSON.stringify(r).slice(0, 300))
    const saved = JSON.parse(Fs.readFileSync(restorePath, 'utf8'))

    check(saved.layout.tabs.length === 2 && saved.layout.active_tab_index === 0 &&
      saved.layout.root.kind === 'split' &&
      saved.layout.tabs[0].root.kind === 'split' &&
      saved.layout.tabs[1].root.kind === 'pane',
      'saved restore area tab layout mismatch: ' + JSON.stringify(saved.layout).slice(0, 500))
    assertPaneState(findPaneInLayout(saved.layout, 'pane-0'), expectedP0,
      'saved restore pane-0')
    assertPaneState(findPaneInLayout(saved.layout, splitBetaID), expectedP1,
      'saved restore split pane')
    check(findPaneInLayout(saved.layout, 'pane-1').view === bID,
      'saved restore other tab pane mismatch')
    await closeService(svc)
    svc = null

    // Reload and verify area tabs/layouts/focus/history/scroll survive.
    svc = await openService(work, [], {
      contextId: contextID, role: 'command', restoreFile: restorePath,
    })
    r = await op(svc, 'view')
    check(r.view.layout.tabs.length === 2 && r.view.layout.active_tab_index === 0 &&
      r.view.layout.active_pane === 'pane-0' && r.view.layout.focus === aID,
      'restored layout state mismatch: ' + JSON.stringify(r.view.layout).slice(0, 400))
    assertPaneState(findPane(r.view, 'pane-0'), expectedP0, 'restored pane-0')
    assertPaneState(findPane(r.view, splitBetaID), expectedP1, 'restored split pane')
    assertAllViewsPresent(r.view, [ aID, bID ], names, 'restore round-trip')

    // Post-restore focus alpha succeeds; pane close via duplicated beta selects
    // active-tab pane showing beta, collapses to pane-0 and focuses alpha.
    r = await op(svc, 'focus', { view: aID })
    check(r.pane === 'pane-0' && r.focus === aID,
      'post-restore focus alpha mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await op(svc, 'pane', { action: 'close', view: bID })
    check(r.ok === true && r.closed_pane === splitBetaID && r.pane === 'pane-0' &&
      r.focus === aID && r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.view === aID &&
      r.view.layout.tabs.length === 2,
      'pane close duplicate view mismatch: ' + JSON.stringify(r).slice(0, 400))
    assertAllViewsPresent(r.view, [ aID, bID ], names, 'pane close duplicate')

    // Split beta into the active tab again, then max via beta: target is the
    // active showing pane (new split), closes pane-0, preserves beta tab.
    r = await op(svc, 'pane', {
      action: 'split', orientation: 'horizontal', view: bID,
    })
    const maxTarget = r.pane
    const otherTabBefore = JSON.stringify(r.view.layout.tabs[1].root)
    r = await op(svc, 'pane', { action: 'max', view: bID })
    check(r.ok === true && r.pane === maxTarget && r.focus === bID &&
      (r.closed_panes || []).join(',') === 'pane-0' &&
      r.view.layout.root.kind === 'pane' &&
      r.view.layout.root.id === maxTarget &&
      r.view.layout.root.view === bID &&
      JSON.stringify(r.view.layout.tabs[1].root) === otherTabBefore,
      'pane max duplicate active view mismatch: ' +
      JSON.stringify(r).slice(0, 500))
    assertAllViewsPresent(r.view, [ aID, bID ], names, 'pane max duplicate')
    console.log('duplicate-view-check: PASS history/scroll/restore/pane-close-max targeting')
  }
  finally {
    if (svc)
      await closeService(svc)
  }
}

function writeFixture(path, events) {
  Fs.writeFileSync(path,
    events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

async function testAttentionDuplicateTargeting(root) {
  const work = Path.join(root, 'attention-work')
  const fixture = Path.join(root, 'attention.events.jsonl')

  writeWork(work, [ 'alpha.txt' ])
  writeFixture(fixture, [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: { sessionID: 'ses_main', title: 'Main', agent: 'build' } },
    { type: 'permission.asked', data: { id: 'perm_main_1', sessionID: 'ses_main', action: 'edit', resources: [ 'alpha.txt' ] } },
    { type: 'session.created', data: { sessionID: 'ses_sub', parentID: 'ses_main', title: 'Sub', agent: 'explore' } },
    { type: 'permission.asked', data: { id: 'perm_sub_1', sessionID: 'ses_sub', action: 'bash', resources: [ 'ls' ] } },
  ])
  const svc = await openService(work, [ '--opencode-fixture', fixture ], {
    contextId: 'ctx-dup-attention', role: 'edit',
  })

  try {
    const loaded = await waitUntil(async () => {
      const r = await svc.request('view')

      if (r.ok !== true)
        return null
      const main = externalView(r.view, 'ses_main')
      const sub = externalView(r.view, 'ses_sub')
      const attention = (r.view.domain && r.view.domain.attention) || []

      if (!main || !sub)
        return null
      if (!attention.some(a => a.id === 'perm_main_1') ||
        !attention.some(a => a.id === 'perm_sub_1'))
        return null
      return { r, main, sub }
    }, 'fixture main/sub views and attention entries')

    svc.seq = loaded.r.seq
    const mainID = loaded.main.id
    const subID = loaded.sub.id

    check(loaded.r.view.layout.tabs.length === 2 &&
      loaded.r.view.layout.tabs[0].view === mainID &&
      loaded.r.view.layout.tabs[1].view === subID,
      'fixture should create main/sub area tabs: ' +
      JSON.stringify(loaded.r.view.layout))

    // Split sub into the active main tab: pane-0 keeps main, new pane shows sub
    // and becomes active; sub tab layout remains untouched.
    let r = await op(svc, 'pane', {
      action: 'split', orientation: 'vertical', session: 'ses_sub',
    })
    const subPane = r.pane
    const subTabBefore = JSON.stringify(r.view.layout.tabs[1].root)

    check(r.focus === subID && r.view.layout.root.kind === 'split' &&
      r.view.layout.root.children[0].view === mainID &&
      r.view.layout.root.children[1].view === subID,
      'attention split sub failed: ' + JSON.stringify(r.view.layout))
    check(JSON.stringify(r.view.layout.tabs[1].root) === subTabBefore,
      'attention split sub mutated sub tab layout')

    // Attention sub: active split pane shows sub -> stays there (active-tab
    // preference over the duplicate sub tab).
    const p0BeforeAtt = paneState(findPane(r.view, 'pane-0'))
    r = await op(svc, 'attention', { action: 'focus', attention_id: 'perm_sub_1' })
    check(r.focus === subID && r.view.layout.active_pane === subPane,
      'attention sub did not use active showing pane: ' +
      JSON.stringify(r).slice(0, 400))
    assertPaneUnchanged(r.view, 'pane-0', p0BeforeAtt, 'attention sub')

    // Focus pane-0 (main), then attention main stays in active tab pane-0.
    r = await op(svc, 'pane', { action: 'focus', pane: 'pane-0' })
    check(r.focus === mainID && r.view.layout.active_pane === 'pane-0',
      'attention focus pane-0 failed')
    r = await op(svc, 'attention', { action: 'focus', attention_id: 'perm_main_1' })
    check(r.focus === mainID && r.view.layout.active_pane === 'pane-0',
      'attention main active-tab preference mismatch: ' +
      JSON.stringify(r).slice(0, 400))
    assertPaneUnchanged(r.view, subPane, paneState(findPane(r.view, subPane)),
      'attention main unchanged')

    // Select the sub area tab then attention main: switches to the main tab,
    // picks pane-0 showing main (not the other tab duplicate).
    r = await op(svc, 'tab', { action: 'select', tab_index: 1 })
    check(r.focus === subID && r.view.layout.active_tab_index === 1 &&
      r.view.layout.root.id === 'pane-1',
      'attention select sub tab failed: ' + JSON.stringify(r.view.layout))
    const subTabPaneBefore = paneState(findPane(r.view, 'pane-1'))
    r = await op(svc, 'focus', { view: mainID })
    check(r.pane === 'pane-0' && r.focus === mainID &&
      r.view.layout.active_tab_index === 0 &&
      r.view.layout.active_pane === 'pane-0',
      'focus main from sub tab mismatch: ' + JSON.stringify(r).slice(0, 400))
    r = await op(svc, 'attention', { action: 'focus', attention_id: 'perm_sub_1' })
    check(r.focus === subID && r.view.layout.active_tab_index === 0 &&
      r.view.layout.active_pane === subPane,
      'attention sub duplicate preference mismatch: ' +
      JSON.stringify(r).slice(0, 400))
    r = await op(svc, 'tab', { action: 'select', tab_index: 1 })
    assertPaneUnchanged(r.view, 'pane-1', subTabPaneBefore, 'attention sub tab intact')
    console.log('duplicate-view-check: PASS attention duplicate-view targeting')
  }
  finally {
    await closeService(svc)
  }
}

async function main() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  const root = Fs.mkdtempSync(Path.join(base, 'trich-duplicate-view-'))

  try {
    await testEditableFocusTabTargeting(root)
    await testHistoryScrollCloseMaxAndRestore(root)
    await testAttentionDuplicateTargeting(root)
    console.log('duplicate-view-check: PASS all duplicate-view targeting matrix checks')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('duplicate-view-check: FAIL ' + (err && err.stack ? err.stack : err))
  process.exit(1)
})
