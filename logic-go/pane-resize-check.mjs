#!/usr/bin/env node

// Native split resize acceptance check (todo 022): layout ratios/default
// parity, deterministic split path/pane-edge addressing, ratio/delta bounds
// and clamp, edit/read-only/no-mutation/conflict/error validation, close/split/
// max interactions, restore old/new roundtrip + invalid restore ratio
// rejection, canonical .state/.frame unchanged by resize, and token non-leak.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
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

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-pane-resize-' + name + '-'))
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  for (const name of [ 'alpha.txt', 'beta.txt', 'gamma.txt', 'delta.txt' ])
    Fs.writeFileSync(Path.join(work, name), name + '-one\n' + name + '-two\n', 'utf8')
}

class StdioService {
  constructor(args) {
    this.proc = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
    this.buffer = ''
    this.stderr = ''
    this.lines = []
    this.waiters = []
    this.exitInfo = null
    this.proc.stdout.setEncoding('utf8')
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.proc.stdout.on('data', d => {
      this.buffer += d
      for (;;) {
        const i = this.buffer.indexOf('\n')

        if (i < 0)
          break
        const raw = this.buffer.slice(0, i).trim()

        this.buffer = this.buffer.slice(i + 1)
        if (!raw)
          continue
        let val

        try {
          val = JSON.parse(raw)
        }
        catch {
          continue
        }
        this.lines.push(val)
        for (const w of this.waiters.slice()) {
          if (w.pred(val)) {
            this.waiters.splice(this.waiters.indexOf(w), 1)
            clearTimeout(w.timer)
            w.resolve(val)
          }
        }
      }
    })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  send(obj) {
    this.proc.stdin.write(JSON.stringify(obj) + '\n')
  }

  request(obj, timeoutMs = 5000) {
    return new Promise((resolve, reject) => {
      const w = {
        pred: v => v && v.type === 'response' && v.id === obj.id,
        resolve,
      }

      w.timer = setTimeout(() => {
        const idx = this.waiters.indexOf(w)

        if (idx >= 0)
          this.waiters.splice(idx, 1)
        reject(new Error('timeout waiting response id=' + obj.id +
          ' stderr=' + this.stderr.slice(-300)))
      }, timeoutMs)
      this.waiters.push(w)
      this.send(obj)
    })
  }

  async close() {
    if (this.exitInfo)
      return this.exitInfo
    this.proc.stdin.end()
    const timer = setTimeout(() => {
      if (!this.exitInfo)
        this.proc.kill('SIGKILL')
    }, 3000)
    const r = await this.exitPromise

    clearTimeout(timer)
    return r
  }
}

let idCounter = 0

async function openService(work, opts = {}) {
  const contextID = opts.contextID || 'ctx-pane-resize'
  const role = opts.role || 'command'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', contextID,
    '--role', role,
    '--dir-watch-interval', '0',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const svc = new StdioService(args)
  const helloRole = opts.helloRole || role
  const hello = await svc.request({
    v: 1, id: 'hello-' + (++idCounter), op: 'hello',
    protocol: 'trich-context', protocol_version: 1, role: helloRole,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  svc.hello = hello
  svc.seq = hello.seq
  svc.contextID = contextID
  svc.requestOp = async (op, fields = {}) => {
    const id = 'r' + (++idCounter)
    const res = await svc.request({ v: 1, id, op, ...fields })

    if (res.ok === true && typeof res.seq === 'number')
      svc.seq = res.seq
    return res
  }
  return svc
}

async function waitStartFail(work, opts, label) {
  const contextID = opts.contextID || 'ctx-pane-resize'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', contextID,
    '--role', opts.role || 'command',
    '--dir-watch-interval', '0',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const svc = new StdioService(args)
  const r = await svc.close()

  check(r.code != 0, label + ': invalid restore ratio was accepted')
  check(/restore/i.test(svc.stderr), label + ': missing restore error in stderr: ' + svc.stderr.slice(0, 200))
}

function findPane(view, id) {
  const out = []

  ;(function walk(n) {
    if (!n)
      return
    if (n.kind === 'pane') {
      if (!id || n.id === id)
        out.push(n)
      return
    }
    for (const c of n.children || [])
      walk(c)
  })(view.layout && view.layout.root)
  return id ? out[0] : out
}

function contractCheck(dir, label, res) {
  const statePath = Path.join(dir, label + '.state')
  const framePath = Path.join(dir, label + '.frame')

  Fs.writeFileSync(statePath, res.state, 'utf8')
  Fs.writeFileSync(framePath, res.frame, 'utf8')
  const r = spawnSync(Process.execPath, [ contractScript, 'check', statePath, framePath ], {
    cwd: repoRoot, encoding: 'utf8',
  })

  check(r.status === 0, label + ' canonical contract failed: ' +
    (r.stderr || r.stdout || '').trim())
}

async function testVerticalAndValidation(root) {
  const dir = Path.join(root, 'vertical')
  const work = Path.join(dir, 'work')

  writeWork(work)
  const svc = await openService(work, { contextID: 'ctx-pane-resize-vertical' })

  try {
    let r = await svc.requestOp('open-file', { path: 'alpha.txt', base_seq: svc.seq })

    check(r.ok === true, 'open alpha failed')
    r = await svc.requestOp('open-file', {
      path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: svc.seq,
    })
    check(r.ok === true, 'vertical split failed: ' + JSON.stringify(r).slice(0, 200))
    const rootNode = r.view.layout.root

    check(rootNode.kind === 'split' && rootNode.orientation === 'vertical' &&
      !Object.prototype.hasOwnProperty.call(rootNode, 'ratio'),
      'default split must omit ratio: ' + JSON.stringify(rootNode).slice(0, 200))
    check(rootNode.children[ 0 ].rect.cols === 40 &&
      rootNode.children[ 1 ].rect.cols === 40 &&
      rootNode.children[ 1 ].rect.x === 40,
      'default vertical split geometry changed: ' + JSON.stringify(rootNode.children.map(c => c.rect)))
    check(findPane(r.view, 'pane-0') && findPane(r.view, 'pane-1'), 'default panes missing')

    const stateBefore = await svc.requestOp('state')
    const seqBefore = svc.seq
    const layoutBefore = JSON.stringify((await svc.requestOp('view')).view.layout)

    // Invalid requests: all structured errors, no mutation/seq bump.
    const bad = [
      [ 'missing-ratio-delta', { action: 'resize', split: 'root' }, 'invalid_request' ],
      [ 'both-ratio-delta', { action: 'resize', split: 'root', ratio: 0.4, delta: 0.1 }, 'invalid_request' ],
      [ 'ratio-string', { action: 'resize', split: 'root', ratio: '0.4' }, 'invalid_request' ],
      [ 'delta-string', { action: 'resize', split: 'root', delta: '0.1' }, 'invalid_request' ],
      [ 'ratio-zero', { action: 'resize', split: 'root', ratio: 0 }, 'invalid_request' ],
      [ 'ratio-one', { action: 'resize', split: 'root', ratio: 1 }, 'invalid_request' ],
      [ 'ratio-negative', { action: 'resize', split: 'root', ratio: -0.2 }, 'invalid_request' ],
      [ 'ratio-over', { action: 'resize', split: 'root', ratio: 1.2 }, 'invalid_request' ],
      [ 'delta-over', { action: 'resize', split: 'root', delta: 2 }, 'invalid_request' ],
      [ 'split-unknown', { action: 'resize', split: 'root.9', ratio: 0.4 }, 'split_not_found' ],
      [ 'split-bogus', { action: 'resize', split: 'nope', ratio: 0.4 }, 'split_not_found' ],
      [ 'split-leaf', { action: 'resize', split: 'root.0', ratio: 0.4 }, 'split_not_found' ],
      [ 'split-type', { action: 'resize', split: 5, ratio: 0.4 }, 'invalid_request' ],
      [ 'pane-unknown', { action: 'resize', pane: 'pane-999', ratio: 0.4 }, 'pane_not_found' ],
      [ 'pane-type', { action: 'resize', pane: 5, ratio: 0.4 }, 'invalid_request' ],
      [ 'orientation-mismatch', { action: 'resize', pane: 'pane-0', orientation: 'horizontal', ratio: 0.4 }, 'invalid_request' ],
      [ 'edge-invalid', { action: 'resize', pane: 'pane-0', edge: 'sideways', ratio: 0.4 }, 'invalid_request' ],
      [ 'edge-mismatch', { action: 'resize', pane: 'pane-0', edge: 'right', ratio: 0.4 }, 'invalid_request' ],
    ]

    for (const [ label, fields, wantCode ] of bad) {
      const res = await svc.requestOp('pane', { ...fields, base_seq: svc.seq })

      check(res.ok === false && res.code === wantCode && res.seq === seqBefore,
        label + ': want ' + wantCode + ' no seq bump got ' +
        JSON.stringify(res).slice(0, 260))
    }
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.4, base_seq: seqBefore - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === seqBefore &&
      r.current_seq === seqBefore && r.base_seq === seqBefore - 1,
      'stale resize conflict mismatch: ' + JSON.stringify(r).slice(0, 260))
    const stateAfterBad = await svc.requestOp('state')
    const layoutAfterBad = JSON.stringify((await svc.requestOp('view')).view.layout)

    check(stateAfterBad.state === stateBefore.state &&
      stateAfterBad.frame === stateBefore.frame &&
      stateAfterBad.seq === seqBefore, 'resize errors mutated canonical state/frame/seq')
    check(layoutAfterBad === layoutBefore, 'resize errors mutated layout')

    // Ratio resize updates layout geometry, bumps seq, leaves canonical state/frame unchanged.
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.25, base_seq: svc.seq })
    check(r.ok === true && r.action === 'resize' && r.split === 'root' &&
      r.orientation === 'vertical' && r.ratio === 0.25 &&
      r.previous_ratio === 0.5 && r.changed === true && r.seq === seqBefore + 1,
      'vertical ratio resize response mismatch: ' + JSON.stringify({ global: r.seq, root: r.split, ratio: r.ratio, prev: r.previous_ratio, changed: r.changed, ok: r.ok }).slice(0, 300))
    const rv = r.view.layout.root

    check(rv.ratio === 0.25 && rv.children[ 0 ].rect.cols === 20 &&
      rv.children[ 1 ].rect.cols === 60 && rv.children[ 1 ].rect.x === 20,
      'vertical ratio geometry mismatch: ' + JSON.stringify(rv.children.map(c => c.rect)))
    const stateAfter = await svc.requestOp('state')

    check(stateAfter.state === stateBefore.state && stateAfter.frame === stateBefore.frame,
      'resize changed canonical .state/.frame')

    // Same ratio is a no-op: no seq bump/publish.
    const sameSeq = svc.seq
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.25 })
    check(r.ok === true && r.changed === false && r.seq === sameSeq &&
      r.no_mutation === true, 'same ratio resize should no-op: ' + JSON.stringify(r).slice(0, 200))

    // Delta resize and clamping high/low.
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', delta: 0.05 })
    check(r.ok === true && r.changed === true && Math.abs(r.ratio - 0.3) < 1e-6,
      'delta resize mismatch: ' + JSON.stringify(r.ratio))
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.99 })
    check(r.ok === true && r.ratio === 0.9 && r.view.layout.root.ratio === 0.9,
      'ratio high clamp mismatch: ' + JSON.stringify(r.ratio))
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.01 })
    check(r.ok === true && r.ratio === 0.1 && r.view.layout.root.ratio === 0.1,
      'ratio low clamp mismatch: ' + JSON.stringify(r.ratio))

    // Pane adjacency addressing (pane + orientation/edge) targets the parent split.
    r = await svc.requestOp('pane', {
      action: 'resize', pane: 'pane-0', orientation: 'vertical', edge: 'left', ratio: 0.35,
    })
    check(r.ok === true && r.split === 'root' && r.orientation === 'vertical' &&
      r.ratio === 0.35 && r.view.layout.root.ratio === 0.35,
      'pane adjacency resize mismatch: ' + JSON.stringify(r).slice(0, 240))
    r = await svc.requestOp('pane', {
      action: 'resize', pane: 'pane-1', edge: 'right', ratio: 0.35,
    })
    check(r.ok === true && r.changed === false, 'pane adjacency same ratio should no-op')

    // Tiny window clamps so neither side is zero/sub-2.
    r = await svc.requestOp('apply', { event: [ 'resize', 12, 8 ] })
    check(r.ok === true, 'resize window tiny failed')
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.9 })
    let child = r.view.layout.root.children

    check(r.ok === true && r.ratio === 0.9 && child[ 0 ].rect.cols === 10 &&
      child[ 1 ].rect.cols === 2,
      'tiny vertical min clamp mismatch: ' + JSON.stringify(child.map(c => c.rect)))
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.1 })
    child = r.view.layout.root.children
    check(r.ok === true && child[ 0 ].rect.cols === 2 && child[ 1 ].rect.cols === 10,
      'tiny vertical low clamp mismatch: ' + JSON.stringify(child.map(c => c.rect)))

    let st = await svc.requestOp('state')

    contractCheck(dir, 'resize', st)
    console.log('pane-resize-check: PASS vertical ratio/delta/address/clamp/validation/no-canonical-change')
  }
  finally {
    await svc.close()
  }
}

async function testHorizontalAndTiny(root) {
  const dir = Path.join(root, 'horizontal')
  const work = Path.join(dir, 'work')

  writeWork(work)
  const svc = await openService(work, { contextID: 'ctx-pane-resize-horizontal' })

  try {
    let r = await svc.requestOp('apply', { event: [ 'resize', 60, 14 ] })

    check(r.ok === true, 'set window size failed')
    r = await svc.requestOp('open-file', { path: 'alpha.txt', base_seq: svc.seq })
    check(r.ok === true, 'open alpha failed')
    r = await svc.requestOp('open-file', {
      path: 'beta.txt', open_in: 'split', orientation: 'horizontal', base_seq: svc.seq,
    })
    check(r.ok === true, 'horizontal split failed: ' + JSON.stringify(r).slice(0, 200))
    let rootNode = r.view.layout.root

    check(rootNode.orientation === 'horizontal' &&
      rootNode.children[ 0 ].rect.y === 1 &&
      rootNode.children[ 0 ].rect.rows === 6 &&
      rootNode.children[ 1 ].rect.rows === 6 &&
      rootNode.children[ 1 ].rect.y === 7,
      'default horizontal geometry mismatch: ' + JSON.stringify(rootNode.children.map(c => c.rect)))

    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.3 })
    rootNode = r.view.layout.root
    check(r.ok === true && r.orientation === 'horizontal' && r.ratio === 0.3 &&
      rootNode.ratio === 0.3 &&
      rootNode.children[ 0 ].rect.rows === 4 &&
      rootNode.children[ 1 ].rect.rows === 8 &&
      rootNode.children[ 1 ].rect.y === 5,
      'horizontal ratio geometry mismatch: ' + JSON.stringify({ ratio: r.ratio, rects: rootNode.children.map(c => c.rect) }))

    // content rows = 3 minus the 1-row area tab bar = 2 at 3x4 window: min
    // 1 cell per side for horizontal splits.
    r = await svc.requestOp('apply', { event: [ 'resize', 3, 4 ] })
    check(r.ok === true, 'resize tiny failed')
    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.9 })
    rootNode = r.view.layout.root
    check(r.ok === true && rootNode.children[ 0 ].rect.rows === 1 &&
      rootNode.children[ 1 ].rect.rows === 1,
      'tiny horizontal clamp mismatch: ' + JSON.stringify(rootNode.children.map(c => c.rect)))

    console.log('pane-resize-check: PASS horizontal ratio geometry/clamp')
  }
  finally {
    await svc.close()
  }
}

async function testNestedCloseAndRestore(root) {
  const dir = Path.join(root, 'restore')
  const work = Path.join(dir, 'work')
  const restorePath = Path.join(dir, 'restore.json')
  const contextID = 'ctx-pane-resize-restore'

  writeWork(work)
  let svc = await openService(work, { contextID, restoreFile: restorePath })

  try {
    let r = await svc.requestOp('open-file', { path: 'alpha.txt', base_seq: svc.seq })

    check(r.ok === true, 'open alpha failed')
    r = await svc.requestOp('open-file', {
      path: 'beta.txt', open_in: 'split', orientation: 'vertical', base_seq: svc.seq,
    })
    check(r.ok === true, 'vertical split failed')
    r = await svc.requestOp('open-file', {
      path: 'gamma.txt', open_in: 'split', orientation: 'horizontal', base_seq: svc.seq,
    })
    check(r.ok === true, 'nested horizontal split failed: ' + JSON.stringify(r).slice(0, 260))
    let layout = r.view.layout

    check(layout.root.orientation === 'vertical' &&
      layout.root.children[ 1 ].kind === 'split' &&
      layout.root.children[ 1 ].orientation === 'horizontal',
      'nested split layout mismatch')

    r = await svc.requestOp('pane', { action: 'resize', split: 'root', ratio: 0.4 })
    check(r.ok === true, 'resize root failed')
    r = await svc.requestOp('pane', { action: 'resize', split: 'root.1', ratio: 0.3 })
    check(r.ok === true && r.split === 'root.1' && r.orientation === 'horizontal',
      'resize inner split failed: ' + JSON.stringify(r).slice(0, 240))
    layout = r.view.layout
    check(layout.root.ratio === 0.4 && layout.root.children[ 1 ].ratio === 0.3 &&
      layout.root.children[ 0 ].rect.cols === 32 &&
      layout.root.children[ 1 ].rect.cols === 48 &&
      layout.root.children[ 1 ].children[ 0 ].rect.rows === 7 &&
      layout.root.children[ 1 ].children[ 1 ].rect.rows === 15,
      'nested ratio geometry mismatch: ' + JSON.stringify(layout.root).slice(0, 320))

    r = await svc.requestOp('restore-save')
    check(r.ok === true, 'restore-save failed: ' + JSON.stringify(r).slice(0, 200))
    const saved = JSON.parse(Fs.readFileSync(restorePath, 'utf8'))

    check(saved.layout.root.kind === 'split' && saved.layout.root.ratio === 0.4 &&
      saved.layout.root.children[ 1 ].ratio === 0.3,
      'restore file did not persist ratios: ' +
      JSON.stringify({ root: saved.layout.root.ratio, inner: saved.layout.root.children[ 1 ].ratio }))
    check(saved.layout.root.children[ 0 ].rect.cols === 32,
      'restore file rect mismatch')

    // Close pane-0: root collapses to sibling inner split preserving ratio 0.3.
    r = await svc.requestOp('pane', { action: 'close', pane: 'pane-0', base_seq: svc.seq })
    check(r.ok === true && r.changed === true && r.closed_pane === 'pane-0',
      'close pane-0 failed: ' + JSON.stringify(r).slice(0, 220))
    layout = r.view.layout
    check(layout.root.kind === 'split' && layout.root.orientation === 'horizontal' &&
      layout.root.ratio === 0.3 &&
      layout.root.children[ 0 ].rect.rows === 7 &&
      layout.root.children[ 1 ].rect.rows === 15,
      'close sibling split ratio not preserved: ' + JSON.stringify(layout.root).slice(0, 280))

    // New split starts at default 0.5; existing root ratio stays 0.3.
    r = await svc.requestOp('pane', { action: 'split', orientation: 'vertical' })
    check(r.ok === true, 'split after close failed')
    layout = r.view.layout
    const newSplit = layout.root.children.find(c => c.kind === 'split')

    check(layout.root.orientation === 'horizontal' && layout.root.ratio === 0.3 &&
      newSplit && newSplit.orientation === 'vertical' &&
      !Object.prototype.hasOwnProperty.call(newSplit, 'ratio'),
      'new split ratio default mismatch: ' + JSON.stringify(layout.root).slice(0, 300))

    // Max resets to a single leaf with no stale ratio.
    r = await svc.requestOp('pane', { action: 'max', pane: 'pane-1' })
    check(r.ok === true && r.view.layout.root.kind === 'pane' &&
      !Object.prototype.hasOwnProperty.call(r.view.layout.root, 'ratio'),
      'max layout mismatch')
  }
  finally {
    await svc.close()
  }

  // New restore loads saved ratios/rects and can resize again.
  svc = await openService(work, { contextID, restoreFile: restorePath })
  try {
    let r = await svc.requestOp('view')
    const layout = r.view.layout

    check(layout.root.ratio === 0.4 && layout.root.children[ 1 ].ratio === 0.3 &&
      layout.root.children[ 0 ].rect.cols === 32 &&
      layout.root.children[ 1 ].children[ 0 ].rect.rows === 7,
      'restored ratio layout mismatch: ' + JSON.stringify(layout.root).slice(0, 320))
    const st = await svc.requestOp('state')

    contractCheck(dir, 'restored', st)
    r = await svc.requestOp('pane', { action: 'resize', split: 'root.1', ratio: 0.5 })
    const innerAfter = r.view.layout.root.children[ 1 ]

    check(r.ok === true &&
      !Object.prototype.hasOwnProperty.call(innerAfter, 'ratio') &&
      innerAfter.children[ 0 ].rect.rows === 11 &&
      innerAfter.children[ 1 ].rect.rows === 11,
      'resize after restore to default failed: ' + JSON.stringify(r).slice(0, 240))
  }
  finally {
    await svc.close()
  }

  // Old restore without ratio fields defaults to 50/50 geometry.
  const old = JSON.parse(Fs.readFileSync(restorePath, 'utf8'))

  delete old.layout.root.ratio
  delete old.layout.root.children[ 1 ].ratio
  const oldPath = Path.join(dir, 'restore-old.json')

  Fs.writeFileSync(oldPath, JSON.stringify(old, null, 2), 'utf8')
  svc = await openService(work, { contextID, restoreFile: oldPath })
  try {
    const r = await svc.requestOp('view')
    const layout = r.view.layout

    check(!Object.prototype.hasOwnProperty.call(layout.root, 'ratio') &&
      !Object.prototype.hasOwnProperty.call(layout.root.children[ 1 ], 'ratio') &&
      layout.root.children[ 0 ].rect.cols === 40 &&
      layout.root.children[ 1 ].rect.cols === 40 &&
      layout.root.children[ 1 ].children[ 0 ].rect.rows === 11 &&
      layout.root.children[ 1 ].children[ 1 ].rect.rows === 11,
      'old restore without ratios did not default 50/50: ' + JSON.stringify(layout.root).slice(0, 320))
  }
  finally {
    await svc.close()
  }

  // Invalid restore ratios are rejected at load with no service start.
  for (const [ label, ratio ] of [ [ 'low', 0.01 ], [ 'high', 1.2 ], [ 'zero', 0 ] ]) {
    const bad = JSON.parse(Fs.readFileSync(restorePath, 'utf8'))

    bad.layout.root.ratio = ratio
    const badPath = Path.join(dir, 'restore-bad-' + label + '.json')

    Fs.writeFileSync(badPath, JSON.stringify(bad, null, 2), 'utf8')
    await waitStartFail(work, { contextID, restoreFile: badPath },
      'invalid restore ratio ' + label)
  }

  // Read-only role denies resize with no mutation/seq bump.
  svc = await openService(work, {
    contextID, restoreFile: restorePath, role: 'read-only',
  })
  try {
    const before = await svc.requestOp('view')
    const seqBefore = svc.seq
    const r = await svc.requestOp('pane', {
      action: 'resize', split: 'root', ratio: 0.25, base_seq: seqBefore,
    })

    check(r.ok === false && r.code === 'capability_denied' && r.seq === seqBefore,
      'read-only resize should be capability_denied: ' + JSON.stringify(r).slice(0, 260))
    const after = await svc.requestOp('view')

    check(after.seq === seqBefore &&
      JSON.stringify(after.view.layout) === JSON.stringify(before.view.layout),
      'read-only resize mutated layout/seq')
  }
  finally {
    await svc.close()
  }

  console.log('pane-resize-check: PASS close/split/max/restore old/new/read-only')
}

const root = tempRoot('all')

try {
  await testVerticalAndValidation(root)
  await testHorizontalAndTiny(root)
  await testNestedCloseAndRestore(root)
  console.log('pane-resize-check: PASS all')
}
finally {
  Fs.rmSync(root, { recursive: true, force: true })
}
