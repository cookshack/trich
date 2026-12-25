#!/usr/bin/env node

// Repeatable M6-T9/M6-T19 proof for agent-cli semantic commands: drives a temp
// headless stdio context service with the deterministic opencode fixture
// through open/edit/search/save, open-file, Dir listing/file ops/marks/reveal,
// focus/tab/pane/history/view-scroll, attention, Code prompt/steer/interrupt/
// permission/question/session/row, raw passthrough, errors/conflicts,
// duplicate-tab tab_index targeting, pane close/max/resize, Dir bulk
// delete-marks/copy-marks, code-mounts fixtures/supervisor errors, and
// read-only denials.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const fixturePath = Path.resolve(scriptDir, '..', 'logic-go', 'fixtures',
                                 'opencode-session.events.jsonl')
const contractPath = Path.resolve(scriptDir, '..', 'contracts', 'trich-contract.mjs')
const procFixturePath = Path.resolve(scriptDir, '..', 'logic-go', 'fixtures',
                                      'procfs', 'basic')
const procSecret = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')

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

function runContractCheck(statePath, framePath) {
  const r = spawnSync(Process.execPath, [ contractPath, 'check', statePath, framePath ],
                      { encoding: 'utf8' })

  if (r.error)
    fail('contract check spawn failed: ' + r.error.message)
  if (r.status !== 0)
    fail('contract check failed: ' + (r.stderr || r.stdout || '').trim())
}

class InteractiveCli {
  constructor(args) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.child = spawn(Process.execPath, [ cliPath, ...args ], {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exitInfo = { code, signal, stderr: this.stderr }
        for (const w of this.waiters.splice(0)) {
          clearTimeout(w.timer)
          w.reject(new Error('CLI exited before output: code=' + code +
                             ' signal=' + signal + ' stderr=' + this.stderr.trim()))
        }
        resolve(this.exitInfo)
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
        if (raw == '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          for (const w of this.waiters.splice(0)) {
            clearTimeout(w.timer)
            w.reject(new Error('non-JSON CLI output: ' + raw.slice(0, 200)))
          }
          return
        }
        this.lines.push(value)
        const w = this.waiters.shift()

        if (w) {
          clearTimeout(w.timer)
          w.resolve(value)
        }
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => {
      if (this.stderr.length < 65536)
        this.stderr += chunk
    })
    this.child.on('error', err => {
      for (const w of this.waiters.splice(0)) {
        clearTimeout(w.timer)
        w.reject(err)
      }
    })
  }

  waitLine(label) {
    return new Promise((resolve, reject) => {
      const w = {
        resolve,
        reject,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)

          if (i >= 0)
            this.waiters.splice(i, 1)
          reject(new Error('timeout waiting for response to ' + label))
        }, 15000),
      }

      this.waiters.push(w)
    })
  }

  send(cmd, label) {
    if (this.exitInfo)
      return Promise.reject(new Error('CLI already exited'))
    this.child.stdin.write(JSON.stringify(cmd) + '\n')
    return this.waitLine(label || JSON.stringify(cmd))
  }

  async endInput() {
    this.child.stdin.end()
    return this.exitPromise
  }

  async waitExit() {
    return this.exitPromise
  }
}

function writeFile(work, name, text) {
  const full = Path.join(work, name)

  Fs.mkdirSync(Path.dirname(full), { recursive: true })
  Fs.writeFileSync(full, text, 'utf8')
}

function readFile(work, name) {
  return Fs.readFileSync(Path.join(work, name), 'utf8')
}

function baseArgs(work, session, contextId, extra = []) {
  const args = [
    '--work', work,
    '--session', session,
    '--context-id', contextId,
    '--dir-watch-interval', '0',
    ...extra,
  ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  return args
}

function findSessionView(view, sessionId) {
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
                             v.external.session_id === sessionId)
}

function findView(view, viewId) {
  return view.views.find(v => v.id === viewId)
}

function findPane(view, paneId) {
  const wanted = paneId

  function walk(node) {
    if (node == null || typeof node != 'object')
      return null
    if (node.kind === 'pane' && node.id === wanted)
      return node
    if (Array.isArray(node.children)) {
      for (const child of node.children) {
        const found = walk(child)

        if (found != null)
          return found
      }
    }
    return null
  }

  return walk(view.layout.root)
}

function collectPanes(view) {
  const panes = []

  function walk(node) {
    if (node == null || typeof node != 'object')
      return
    if (node.kind === 'pane')
      panes.push(node)
    if (Array.isArray(node.children)) {
      for (const child of node.children)
        walk(child)
    }
  }

  walk(view.layout.root)
  return panes
}

function slim(res) {
  const out = {}

  for (const key of [ 'v', 'type', 'id', 'ok', 'seq', 'code', 'error', 'action',
                      'path', 'target', 'view_id', 'focus', 'pane', 'created',
                      'subscriber', 'total', 'index', 'marks', 'delivery',
                      'interrupted', 'request_id', 'decision', 'adapter',
                      'title', 'agent', 'session_id', 'session', 'row', 'row_id',
                      'row_kind', 'row_action', 'line', 'col', 'opened_view_id',
                      'ratio', 'previous_ratio', 'changed', 'reason',
                      'no_mutation', 'tab_index', 'tabs', 'split',
                      'orientation', 'work', 'closed_pane', 'closed_panes',
                      'closed_kind', 'closed_view_id', 'defaults' ]) {
    if (res && res[ key ] !== undefined)
      out[ key ] = res[ key ]
  }
  return out
}

function showTranscript(label, steps) {
  console.log('')
  console.log('=== ' + label + ' ===')
  for (const step of steps) {
    console.log('> ' + JSON.stringify(step.cmd))
    console.log('< ' + JSON.stringify(slim(step.res)))
  }
}

async function scenarioSemanticSuccess(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'semantic-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'notes.txt', 'note\n')
  writeFile(work, 'parser.go',
            Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n')
  writeFile(work, 'sub/inner.txt', 'inner\n')
  writeFile(work, '.hidden.txt', 'hidden\n')
  writeFile(work, 'backup.txt~', 'backup\n')
  writeFile(work, '.both~', 'both\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_m6t9_semantic',
                                          'ctx-m6t9', [ '--opencode-fixture', fixturePath ]))
  const steps = []
  const actor = 'agent:ses_m6t9_semantic'

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.protocol_version === 1 && r.context.id === 'ctx-m6t9' &&
        r.context.role === 'edit', 'hello mismatch')

  // Existing open/edit/search/save commands stay unchanged.
  r = await step({ op: 'open', path: 'a.txt' }, 'open a.txt')
  check(r.ok === true && r.view.buffer.name === 'a.txt' && r.view.buffer.text === 'alpha\n',
        'open mismatch')
  check(r.audit && r.audit.source === 'agent' && r.audit.actor === actor,
        'open audit mismatch: ' + JSON.stringify(r.audit))
  r = await step({ op: 'key', keys: 'A->' }, 'key A->')
  check(r.ok === true && r.view.point.offset === 6, 'key mismatch')
  r = await step({ op: 'type', text: 'beta\n' }, 'type beta')
  check(r.ok === true && r.view.buffer.text === 'alpha\nbeta\n', 'type mismatch')
  r = await step({ op: 'search', text: 'beta' }, 'search beta')
  check(r.ok === true && r.view.prompt.active === true && r.view.prompt.text === 'beta',
        'search mismatch')
  r = await step({ op: 'key', keys: 'Enter' }, 'accept search')
  check(r.ok === true && r.view.prompt.active === false, 'search accept mismatch')
  r = await step({ op: 'save' }, 'save')
  check(r.ok === true && r.view.echo === 'Saved' && readFile(work, 'a.txt') === 'alpha\nbeta\n',
        'save mismatch')

  // open-file: create, line/col, split orientation.
  r = await step({ op: 'open-file', path: 'created.txt', create: true }, 'open-file create')
  check(r.ok === true && r.created === true && r.path === 'created.txt' &&
        r.view.buffer.name === 'created.txt' && r.view.buffer.text === '' &&
        Fs.readFileSync(Path.join(work, 'created.txt'), 'utf8') === '',
        'open-file create mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'open-file', path: 'notes.txt', line: 1, col: 3 },
                 'open-file line/col')
  check(r.ok === true && r.created === false && r.path === 'notes.txt' &&
        r.view.buffer.name === 'notes.txt' && r.point && r.point.offset === 2 &&
        r.point.line === 0 && r.point.col === 2,
        'open-file line/col mismatch: ' + JSON.stringify(r.point))
  r = await step({ op: 'open-file', path: 'sub/split.txt', create: true,
                   open_in: 'split', orientation: 'horizontal' }, 'open-file split create')
  check(r.ok === true && r.created === true && r.view.layout.root.kind === 'split' &&
        r.view.layout.root.orientation === 'horizontal' &&
        r.view.layout.focus === r.view_id &&
        r.view.buffer.name === 'sub/split.txt' &&
        Fs.readFileSync(Path.join(work, 'sub', 'split.txt'), 'utf8') === '',
        'open-file split mismatch: ' + JSON.stringify(r).slice(0, 350))

  // Dir listing: filter/sort/marks/clear-marks/refresh/reveal/navigation/file ops.
  // Active split view is sub/split.txt; parent resolves to the workspace root.
  r = await step({ op: 'open-dir', path: '..' }, 'open-dir ..')
  check(r.ok === true && typeof r.view_id === 'string' && r.path === '.' &&
        r.view.layout.focus === r.view_id,
        'open-dir mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(r.audit && r.audit.actor === actor, 'open-dir audit mismatch')
  const dirViewID = r.view_id
  let listing = findView(r.view, dirViewID).listing

  check(listing && listing.kind === 'dir' && listing.path === '.' &&
        listing.entries.some(e => e.name === 'a.txt') &&
        listing.entries.some(e => e.name === 'parser.go') &&
        listing.entries.some(e => e.name === 'sub' && e.kind === 'dir'),
        'initial listing mismatch')
  check(listing.show_hidden === false && listing.show_backups === false &&
        listing.entries.every(e => e.name !== '.hidden.txt' &&
          e.name !== 'backup.txt~' && e.name !== '.both~'),
        'default hidden/backup filtering mismatch')

  // Dir visibility: show-hidden/show-backups toggles, explicit fields, marks,
  // filter/sort and entries flags.
  r = await step({ op: 'dir', action: 'show-hidden' }, 'dir show-hidden on')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && r.show_hidden === true &&
        listing.show_hidden === true && listing.show_backups === false &&
        listing.entries.some(e => e.name === '.hidden.txt' && e.hidden === true) &&
        listing.entries.every(e => e.name !== 'backup.txt~' && e.name !== '.both~'),
        'show-hidden on mismatch: ' + JSON.stringify(listing).slice(0, 350))
  r = await step({ op: 'dir', action: 'show-backups' }, 'dir show-backups on')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && r.show_backups === true &&
        listing.show_hidden === true && listing.show_backups === true &&
        listing.entries.some(e => e.name === 'backup.txt~' && e.backup === true) &&
        listing.entries.some(e => e.name === '.both~' && e.hidden === true &&
          e.backup === true),
        'show-backups on mismatch: ' + JSON.stringify(listing).slice(0, 350))
  r = await step({ op: 'dir', action: 'mark', path: '.hidden.txt' }, 'dir mark hidden')
  check(r.ok === true && r.marks.includes('.hidden.txt'),
        'hidden mark mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'show-hidden', show_hidden: false },
                 'dir set show_hidden false')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && listing.show_hidden === false &&
        listing.show_backups === true &&
        listing.marks.every(m => m !== '.hidden.txt') &&
        listing.entries.every(e => e.name !== '.hidden.txt' && e.name !== '.both~') &&
        listing.entries.some(e => e.name === 'backup.txt~'),
        'explicit show_hidden false mismatch: ' + JSON.stringify(listing).slice(0, 350))
  r = await step({ op: 'dir', action: 'filter', value: '~' }, 'dir filter backups')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && listing.entries.some(e => e.name === 'backup.txt~') &&
        listing.entries.every(e => e.name !== '.hidden.txt' && e.name !== '.both~'),
        'backup filter visibility mismatch: ' + JSON.stringify(listing).slice(0, 300))
  r = await step({ op: 'dir', action: 'filter', value: '' }, 'dir clear filter visibility')
  check(r.ok === true, 'clear visibility filter failed')
  r = await step({ op: 'dir', action: 'show-backups', show_backups: false,
                   show_hidden: false }, 'dir reset visibility')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && listing.show_hidden === false &&
        listing.show_backups === false && listing.marks.length === 0 &&
        listing.entries.every(e => e.name !== '.hidden.txt' &&
          e.name !== 'backup.txt~' && e.name !== '.both~'),
        'reset visibility mismatch: ' + JSON.stringify(listing).slice(0, 350))

  r = await step({ op: 'dir', action: 'filter', value: 'txt' }, 'dir filter txt')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && r.action === 'filter' && listing.filter === 'txt' &&
        listing.entries.every(e => e.name.includes('txt')) &&
        listing.entries.some(e => e.name === 'a.txt') &&
        listing.entries.every(e => e.name !== 'parser.go'),
        'dir filter mismatch')
  r = await step({ op: 'dir', action: 'sort', value: 'size' }, 'dir sort size')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && listing.sort === 'size-asc', 'dir sort size mismatch')
  r = await step({ op: 'dir', action: 'sort', value: 'name' }, 'dir sort name')
  check(r.ok === true && findView(r.view, dirViewID).listing.sort === 'name-asc',
        'dir sort name mismatch')
  r = await step({ op: 'dir', action: 'filter', value: '' }, 'dir filter clear')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && listing.filter === '' &&
        listing.entries.some(e => e.name === 'parser.go'),
        'dir filter clear mismatch')

  r = await step({ op: 'dir', action: 'mark', path: 'a.txt' }, 'dir mark a.txt')
  check(r.ok === true && r.target === 'a.txt' && r.marks && r.marks.join(',') === 'a.txt',
        'dir mark mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'mark', path: 'parser.go' }, 'dir mark parser.go')
  check(r.ok === true && r.marks && r.marks.join(',') === 'a.txt,parser.go',
        'dir second mark mismatch')
  r = await step({ op: 'dir', action: 'mark', path: 'parser.go' }, 'dir unmark parser.go')
  check(r.ok === true && r.marks && r.marks.join(',') === 'a.txt',
        'dir toggle mark mismatch')
  r = await step({ op: 'dir', action: 'mark', path: 'parser.go' }, 'dir remark parser.go')
  check(r.ok === true && r.marks && r.marks.join(',') === 'a.txt,parser.go',
        'dir remark mismatch')
  r = await step({ op: 'dir', action: 'refresh' }, 'dir refresh')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && r.action === 'refresh' &&
        listing.marks.join(',') === 'a.txt,parser.go' &&
        listing.invalidation.mode === 'refresh',
        'dir refresh marks mismatch')
  r = await step({ op: 'dir', action: 'clear-marks' }, 'dir clear-marks')
  check(r.ok === true && r.marks && r.marks.length === 0 &&
        findView(r.view, dirViewID).listing.marks.length === 0,
        'dir clear-marks mismatch')

  const rootView = findView(r.view, dirViewID)
  const subRow = rootView.rows.findIndex(row => row.kind === 'dir' &&
                                               row.cells &&
                                               row.cells[ 0 ].text === 'sub')

  check(subRow >= 0, 'sub dir row missing')

  r = await step({ op: 'dir', action: 'select', index: 0 }, 'dir select 0')
  check(r.ok === true && findView(r.view, dirViewID).listing.cursor === 0,
        'dir select 0 mismatch')
  r = await step({ op: 'dir', action: 'move', delta: 1 }, 'dir move +1')
  check(r.ok === true && findView(r.view, dirViewID).listing.cursor === 1,
        'dir move +1 mismatch')
  r = await step({ op: 'dir', action: 'move', delta: -1 }, 'dir move -1')
  check(r.ok === true && findView(r.view, dirViewID).listing.cursor === 0,
        'dir move -1 mismatch')
  r = await step({ op: 'dir', action: 'select', index: subRow }, 'dir select sub')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && listing.cursor === subRow &&
        listing.selection && listing.selection.path === 'sub',
        'dir select sub mismatch: ' + JSON.stringify(listing.selection))
  r = await step({ op: 'dir', action: 'enter' }, 'dir enter sub')
  check(r.ok === true && r.path === 'sub' &&
        findView(r.view, dirViewID).listing.path === 'sub' &&
        findView(r.view, dirViewID).listing.entries.some(e => e.name === 'inner.txt'),
        'dir enter mismatch')
  r = await step({ op: 'dir', action: 'up' }, 'dir up')
  check(r.ok === true && r.path === '.', 'dir up mismatch')
  r = await step({ op: 'dir', action: 'select', index: subRow }, 'dir reselect sub')
  check(r.ok === true, 'dir reselect sub failed')
  r = await step({ op: 'dir', action: 'enter' }, 'dir re-enter sub')
  check(r.ok === true && r.path === 'sub', 'dir re-enter mismatch')
  r = await step({ op: 'dir', action: 'back' }, 'dir back')
  check(r.ok === true && r.path === '.', 'dir back mismatch')

  r = await step({ op: 'dir', action: 'reveal', path: 'sub/inner.txt', view: dirViewID },
                 'dir reveal file')
  listing = findView(r.view, dirViewID).listing
  check(r.ok === true && r.action === 'reveal' && r.view_id === dirViewID &&
        r.path === 'sub' && r.target === 'sub/inner.txt' &&
        listing.path === 'sub' && listing.selection &&
        listing.selection.path === 'sub/inner.txt',
        'dir reveal mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'dir', action: 'back', view: dirViewID }, 'dir back from reveal')
  check(r.ok === true && r.path === '.', 'dir back from reveal mismatch')

  r = await step({ op: 'dir', action: 'create', name: 'made.txt', content: 'made\n' },
                 'dir create')
  check(r.ok === true && r.target === 'made.txt' &&
        readFile(work, 'made.txt') === 'made\n' &&
        findView(r.view, dirViewID).listing.selection.path === 'made.txt',
        'dir create mismatch')
  r = await step({ op: 'dir', action: 'create', path: 'empty.txt' }, 'dir create empty')
  check(r.ok === true && r.target === 'empty.txt' &&
        readFile(work, 'empty.txt') === '', 'dir create empty mismatch')
  r = await step({ op: 'dir', action: 'mkdir', name: 'newdir' }, 'dir mkdir')
  check(r.ok === true && r.target === 'newdir' &&
        Fs.statSync(Path.join(work, 'newdir')).isDirectory(), 'dir mkdir mismatch')
  r = await step({ op: 'dir', action: 'create', path: 'newdir/inner.txt', content: 'inner\n' },
                 'dir create nested')
  check(r.ok === true && r.target === 'newdir/inner.txt' &&
        readFile(work, 'newdir/inner.txt') === 'inner\n', 'dir create nested mismatch')
  r = await step({ op: 'dir', action: 'rename', from: 'made.txt', to: 'renamed.txt' },
                 'dir rename')
  check(r.ok === true && r.target === 'renamed.txt' &&
        Fs.existsSync(Path.join(work, 'made.txt')) === false &&
        readFile(work, 'renamed.txt') === 'made\n', 'dir rename mismatch')
  r = await step({ op: 'dir', action: 'copy', from: 'renamed.txt', to: 'copied.txt' },
                 'dir copy file')
  check(r.ok === true && r.target === 'copied.txt' &&
        readFile(work, 'copied.txt') === 'made\n', 'dir copy file mismatch')
  r = await step({ op: 'dir', action: 'copy', from: 'newdir', to: 'newdir2', recursive: true },
                 'dir copy recursive')
  check(r.ok === true && r.target === 'newdir2' &&
        readFile(work, 'newdir2/inner.txt') === 'inner\n', 'dir copy recursive mismatch')
  r = await step({ op: 'dir', action: 'delete', path: 'copied.txt' }, 'dir delete file')
  check(r.ok === true && r.target === 'copied.txt' &&
        Fs.existsSync(Path.join(work, 'copied.txt')) === false, 'dir delete file mismatch')
  r = await step({ op: 'dir', action: 'delete', path: 'newdir', recursive: true },
                 'dir delete dir recursive')
  check(r.ok === true && Fs.existsSync(Path.join(work, 'newdir')) === false,
        'dir delete dir recursive mismatch')
  r = await step({ op: 'dir', action: 'delete', path: 'newdir2', recursive: true },
                 'dir delete copy recursive')
  check(r.ok === true && Fs.existsSync(Path.join(work, 'newdir2')) === false,
        'dir delete copy recursive mismatch')
  r = await step({ op: 'dir', action: 'chmod', path: 'parser.go', mode: '0640' },
                 'dir chmod octal')
  check(r.ok === true && r.target === 'parser.go' && r.mode === '0640' &&
        (Fs.statSync(Path.join(work, 'parser.go')).mode & 0o777) === 0o640,
        'dir chmod octal mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'chmod', path: 'parser.go', mode: 'u+x' },
                 'dir chmod symbolic')
  check(r.ok === true && r.mode === '0740' &&
        (Fs.statSync(Path.join(work, 'parser.go')).mode & 0o777) === 0o740,
        'dir chmod symbolic mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'touch', path: 'parser.go' }, 'dir touch')
  check(r.ok === true && r.target === 'parser.go',
        'dir touch mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'link', target: 'parser.go', to: 'parser-link.go' },
                 'dir link')
  check(r.ok === true && r.target === 'parser-link.go' &&
        r.link_target === 'parser.go' &&
        Fs.lstatSync(Path.join(work, 'parser-link.go')).isSymbolicLink() &&
        readFile(work, 'parser-link.go') === readFile(work, 'parser.go'),
        'dir link mismatch: ' + JSON.stringify(r).slice(0, 300))

  // Layout/navigation: pane, tab, history, view-scroll, focus.
  r = await step({ op: 'open-file', path: 'parser.go', line: 10, col: 1 },
                 'open-file parser.go line 10')
  check(r.ok === true && r.path === 'parser.go' && r.point &&
        r.point.line === 9 && r.point.col === 0 && r.point.offset > 0,
        'open-file parser line mismatch: ' + JSON.stringify(r.point))
  const parserViewID = r.view_id
  const parserPaneID = r.view.layout.active_pane

  r = await step({ op: 'view-scroll', y: 5 }, 'view-scroll y 5')
  check(r.ok === true && r.scroll && r.scroll.y === 5 &&
        findPane(r.view, parserPaneID).scroll.y === 5,
        'view-scroll y mismatch: ' + JSON.stringify(r.scroll))
  r = await step({ op: 'view-scroll', dy: -2 }, 'view-scroll dy -2')
  check(r.ok === true && r.scroll && r.scroll.y === 3 &&
        findPane(r.view, parserPaneID).scroll.y === 3,
        'view-scroll dy mismatch: ' + JSON.stringify(r.scroll))

  const paneState = findPane(r.view, parserPaneID)

  check(r.view.layout.tabs.length >= 2 &&
        r.view.layout.active_tab_index >= 0 &&
        r.view.layout.tabs[r.view.layout.active_tab_index].view === parserViewID,
        'expected multiple area tabs with parser active')

  r = await step({ op: 'tab', action: 'next' }, 'tab next')
  check(r.ok === true && r.action === 'next' &&
        r.focus !== parserViewID, 'tab next mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'tab', action: 'prev' }, 'tab prev')
  check(r.ok === true && r.action === 'prev' && r.focus === parserViewID,
        'tab prev mismatch')
  r = await step({ op: 'tab', action: 'select', view: dirViewID },
                 'tab select dir')
  check(r.ok === true && r.action === 'select' && r.focus === dirViewID,
        'tab select mismatch')
  r = await step({ op: 'tab', action: 'select', view: parserViewID },
                 'tab select parser')
  check(r.ok === true && r.focus === parserViewID, 'tab select parser mismatch')

  r = await step({ op: 'focus', pane: parserPaneID, view: dirViewID },
                 'focus dir in parser pane')
  check(r.ok === true && r.focus === dirViewID, 'parser pane focus dir mismatch')
  r = await step({ op: 'history', action: 'back', pane: parserPaneID }, 'history back')
  check(r.ok === true && r.action === 'back' && r.focus === parserViewID,
        'history back mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'history', action: 'forward', pane: parserPaneID }, 'history forward')
  check(r.ok === true && r.action === 'forward' && r.focus === dirViewID,
        'history forward mismatch')
  r = await step({ op: 'focus', pane: parserPaneID, view: parserViewID },
                 'restore parser view in pane')
  check(r.ok === true && r.focus === parserViewID, 'restore parser view failed')

  r = await step({ op: 'pane', action: 'split', orientation: 'vertical' },
                 'pane split editable')
  check(r.ok === true && r.action === 'split' && r.pane && r.pane !== parserPaneID &&
        r.focus === parserViewID &&
        collectPanes(r.view).length === 2,
        'pane split editable mismatch: ' + JSON.stringify(r).slice(0, 300))

  const panesBefore = collectPanes(r.view)
  const otherPane = panesBefore.find(p => p.id === parserPaneID)

  check(otherPane != null, 'expected second pane before pane focus')

  r = await step({ op: 'pane', action: 'focus', pane: otherPane.id }, 'pane focus')
  check(r.ok === true && r.action === 'focus' && r.pane === otherPane.id &&
        r.view.layout.active_pane === otherPane.id,
        'pane focus mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'pane', action: 'split', orientation: 'vertical', session: 'ses_main' },
                 'pane split code')
  const mainViewID = findSessionView(r.view, 'ses_main').id
  const subViewID = findSessionView(r.view, 'ses_sub').id

  check(r.ok === true && r.action === 'split' && r.pane &&
        r.focus === mainViewID &&
        findPane(r.view, r.pane).view === mainViewID,
        'pane split mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'focus', session: 'ses_sub' }, 'focus session ses_sub')
  check(r.ok === true && r.focus === subViewID &&
        r.view.layout.focus === subViewID, 'focus session mismatch')
  r = await step({ op: 'focus', path: 'a.txt' }, 'focus path a.txt')
  check(r.ok === true && r.focus && r.view.layout.focus === r.focus &&
        findView(r.view, r.focus).kind === 'editable',
        'focus path mismatch')
  r = await step({ op: 'focus', view: dirViewID }, 'focus dir view')
  check(r.ok === true && r.focus === dirViewID, 'focus dir view mismatch')
  r = await step({ op: 'bury' }, 'bury dir view')
  check(r.ok === true && r.action === 'bury' && r.changed === true &&
        r.buried === dirViewID && r.focus !== dirViewID &&
        Array.isArray(r.ring) && r.ring[0] === r.focus &&
        r.ring[r.ring.length - 1] === dirViewID &&
        findView(r.view, r.focus) != null &&
        findView(r.view, dirViewID) != null,
        'bury dir mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'focus', view: dirViewID }, 'refocus dir after bury')
  check(r.ok === true && r.focus === dirViewID &&
        r.view.ring[0] === dirViewID,
        'refocus dir after bury mismatch')

  // Attention list/next/prev/focus with attention_id.
  const beforeAttention = await step({ op: 'view' }, 'view before attention')

  r = await step({ op: 'attention', action: 'list' }, 'attention list')
  check(r.ok === true && r.action === 'list' && r.total === 2 &&
        r.attention.some(a => a.id === 'perm_1' && a.kind === 'permission') &&
        r.attention.some(a => a.id === 'form_1' && a.kind === 'question') &&
        r.seq === beforeAttention.seq && r.view === undefined,
        'attention list mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'attention', action: 'next' }, 'attention next')
  check(r.ok === true && r.action === 'next' && r.index === 0 && r.total === 2 &&
        r.attention.id === 'perm_1' && r.attention.kind === 'permission' &&
        r.view_id === mainViewID && r.focus === mainViewID &&
        r.seq === beforeAttention.seq + 1,
        'attention next mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'attention', action: 'next' }, 'attention next 2')
  check(r.ok === true && r.index === 1 && r.attention.id === 'form_1' &&
        r.attention.kind === 'question', 'attention next 2 mismatch')
  r = await step({ op: 'attention', action: 'prev' }, 'attention prev')
  check(r.ok === true && r.action === 'prev' && r.index === 0 &&
        r.attention.id === 'perm_1', 'attention prev mismatch')
  r = await step({ op: 'attention', action: 'focus',
                   attention_id: 'question:form_1' }, 'attention focus row_id')
  check(r.ok === true && r.action === 'focus' && r.index === 1 &&
        r.attention.id === 'form_1', 'attention focus attention_id mismatch')
  r = await step({ op: 'attention', action: 'focus', index: 0 }, 'attention focus index')
  check(r.ok === true && r.index === 0 && r.attention.id === 'perm_1',
        'attention focus index mismatch')

  // Code ops: prompt/steer/interrupt/permission/question.
  r = await step({ op: 'code-prompt', session: 'ses_main', text: 'Run semantic prompt' },
                 'code-prompt')
  check(r.ok === true && r.adapter === 'fake-opencode' &&
        r.action === 'session.prompt' && r.delivery === 'queue' &&
        r.session_id === 'ses_main' && typeof r.submission_id === 'string' &&
        findSessionView(r.view, 'ses_main').external.prompt.last === 'Run semantic prompt' &&
        r.audit && r.audit.actor === actor,
        'code-prompt mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'code-steer', session: 'ses_main', text: 'Steer semantic' },
                 'code-steer')
  check(r.ok === true && r.action === 'session.prompt' && r.delivery === 'steer' &&
        findSessionView(r.view, 'ses_main').external.prompt.queued.some(
          q => q.text === 'Steer semantic'),
        'code-steer mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'code-interrupt', session: 'ses_sub' }, 'code-interrupt')
  check(r.ok === true && r.action === 'session.interrupt' && r.interrupted === true &&
        findSessionView(r.view, 'ses_sub').external.status === 'stopped' &&
        findSessionView(r.view, 'ses_sub').external.prompt.active === false,
        'code-interrupt mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'code-permission', session: 'ses_main',
                   request_id: 'perm_1', decision: 'once' }, 'code-permission')
  check(r.ok === true && r.action === 'permission.reply' &&
        r.request_id === 'perm_1' && r.decision === 'once' &&
        findSessionView(r.view, 'ses_main').external.permissions.length === 0 &&
        findSessionView(r.view, 'ses_main').external.pending_permission === undefined &&
        r.view.domain.attention.length === 1 &&
        r.view.domain.attention[ 0 ].id === 'form_1',
        'code-permission mismatch: ' + JSON.stringify(r).slice(0, 350))
  r = await step({ op: 'code-question', session: 'ses_main',
                   form_id: 'form_1', answer: { scope: 'changed' } }, 'code-question')
  check(r.ok === true && r.action === 'session.form.reply' &&
        r.request_id === 'form_1' && r.answer && r.answer.scope === 'changed' &&
        findSessionView(r.view, 'ses_main').external.questions.length === 0 &&
        findSessionView(r.view, 'ses_main').external.pending_question === undefined &&
        r.view.domain.attention.length === 0,
        'code-question mismatch: ' + JSON.stringify(r).slice(0, 350))

  // raw stays a raw passthrough; subscribe returns a response without events.
  const beforeRaw = await step({ op: 'view' }, 'view before raw')
  r = await step({ op: 'raw', request: { op: 'view' } }, 'raw view')
  check(r.ok === true && r.type === 'response' && r.view && r.seq === beforeRaw.seq &&
        r.seq === beforeRaw.view.seq, 'raw view mismatch')
  r = await step({ op: 'subscribe', since_seq: beforeRaw.seq }, 'subscribe')
  check(r.ok === true && r.subscriber && r.seq === beforeRaw.seq,
        'subscribe mismatch: ' + JSON.stringify(r).slice(0, 300))

  // Contract-check the final canonical state/frame.
  r = await step({ op: 'state' }, 'state')
  check(r.ok === true && typeof r.state === 'string' && typeof r.frame === 'string',
        'state mismatch')
  const statePath = Path.join(tempRoot, 'semantic.state')
  const framePath = Path.join(tempRoot, 'semantic.frame')

  Fs.writeFileSync(statePath, r.state, 'utf8')
  Fs.writeFileSync(framePath, r.frame, 'utf8')
  runContractCheck(statePath, framePath)

  const exit = await cli.endInput()

  check(exit.code === 0, 'semantic success exit want 0 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(cli.lines.length === steps.length,
        'output line count want ' + steps.length + ' got ' + cli.lines.length)

  showTranscript('semantic commands success (fixture Code, Dir, layout, raw)',
                 steps)
  console.log('state/frame contract check: PASS')
  return nowMs() - started
}

async function scenarioSemanticErrors(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'errors-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'exists.txt', 'old\n')
  writeFile(work, 'sub/inner.txt', 'inner\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_m6t9_errors',
                                          'ctx-m6t9-errors',
                                          [ '--opencode-fixture', fixturePath ]))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.context.role === 'edit', 'errors hello mismatch')
  r = await step({ op: 'open', path: 'a.txt' }, 'open a.txt')
  check(r.ok === true && r.view.buffer.name === 'a.txt', 'errors open mismatch')
  const lastOkSeq = r.seq

  for (const [ label, cmd ] of [
    [ 'open-file missing path', { op: 'open-file' } ],
    [ 'dir bad delta type', { op: 'dir', action: 'move', delta: 'x' } ],
    [ 'attention bad attention_id type', { op: 'attention', attention_id: 5 } ],
    [ 'code-question bad answer type', { op: 'code-question', answer: [] } ],
    [ 'focus missing target', { op: 'focus' } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'cli_error' && r.code === 'cli_invalid_command' &&
          r.seq === lastOkSeq, label + ' CLI error mismatch: ' + JSON.stringify(r))
  }

  r = await step({ op: 'open-dir', path: '.' }, 'open-dir .')
  check(r.ok === true && r.view_id, 'errors open-dir failed')
  const dirViewID = r.view_id
  let seq = r.seq

  for (const [ label, cmd, code ] of [
    [ 'dir sort invalid', { op: 'dir', action: 'sort', value: 'bogus' }, 'invalid_request' ],
    [ 'dir create exists', { op: 'dir', action: 'create', name: 'exists.txt',
                             content: 'new\n' }, 'already_exists' ],
    [ 'dir delete root', { op: 'dir', action: 'delete', path: '.' }, 'invalid_path' ],
    [ 'dir reveal missing outside', { op: 'dir', action: 'reveal', path: '../outside' },
      'not_found' ],
    [ 'dir delete nonempty', { op: 'dir', action: 'delete', path: 'sub' }, 'not_empty' ],
    [ 'attention missing id', { op: 'attention', action: 'focus',
                                attention_id: 'perm_missing' }, 'attention_not_found' ],
    [ 'code-prompt missing session', { op: 'code-prompt', session: 'ses_missing',
                                       text: 'x' }, 'session_not_found' ],
    [ 'code-prompt empty text', { op: 'code-prompt', session: 'ses_main',
                                  text: '' }, 'invalid_request' ],
    [ 'code-permission bad decision', { op: 'code-permission', session: 'ses_main',
                                        decision: 'maybe' }, 'invalid_request' ],
    [ 'code-question missing form', { op: 'code-question', session: 'ses_main',
                                      form_id: 'form_missing', answer: {} },
      'question_not_found' ],
    [ 'focus missing view', { op: 'focus', view: 'view-404' }, 'view_not_found' ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'response' && r.code === code &&
          r.seq === seq, label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
  }
  check(readFile(work, 'exists.txt') === 'old\n', 'failed create overwrote file')
  check(Fs.existsSync(Path.join(work, 'sub/inner.txt')), 'failed delete removed sub')

  // Focus editable a.txt, then a raw window edit makes the agent seq stale.
  r = await step({ op: 'focus', path: 'a.txt' }, 'focus a.txt')
  check(r.ok === true && r.view.buffer.name === 'a.txt', 'focus a.txt failed')
  seq = r.seq

  r = await step({ op: 'raw', request: {
    op: 'apply',
    event: [ 'type', 'WIN' ],
    base_seq: seq,
    source: 'window',
    actor: 'window',
  } }, 'raw window edit')
  check(r.ok === true && r.seq === seq + 1 && r.view.buffer.text === 'WINalpha\n' &&
        r.audit && r.audit.source === 'window' && r.audit.actor === 'window',
        'raw window edit mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(readFile(work, 'a.txt') === 'alpha\n', 'window edit wrote workspace')
  const newSeq = r.seq

  r = await step({ op: 'dir', action: 'create', name: 'stale.txt' }, 'stale dir create')
  check(r.ok === false && r.code === 'conflict' && r.base_seq === seq &&
        r.current_seq === newSeq && r.seq === newSeq && r.view &&
        typeof r.state === 'string' && typeof r.frame === 'string',
        'stale dir conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(Fs.existsSync(Path.join(work, 'stale.txt')) === false,
        'conflict created stale.txt')
  r = await step({ op: 'open-file', path: 'exists.txt' }, 'auto stale open-file')
  check(r.ok === false && r.code === 'conflict' && r.base_seq === seq &&
        r.current_seq === newSeq, 'auto stale open-file conflict mismatch')
  r = await step({ op: 'state' }, 're-read state')
  check(r.ok === true && r.seq === newSeq && r.view.buffer.text === 'WINalpha\n',
        're-read state mismatch')
  r = await step({ op: 'open-file', path: 'exists.txt' }, 'retry open-file')
  check(r.ok === true && r.seq === newSeq + 1 && r.view.buffer.name === 'exists.txt' &&
        r.view.buffer.text === 'old\n', 'retry open-file mismatch')
  check(readFile(work, 'a.txt') === 'alpha\n', 'errors run wrote a.txt')

  // code-session create succeeds on the current service (M6-T1).
  const beforeCodeSession = r.seq

  r = await step({ op: 'code-session', action: 'create',
                   title: 'Semantic create', agent: 'build' }, 'code-session')
  check(r.type === 'response' && r.ok === true &&
        typeof r.session_id === 'string' &&
        r.title === 'Semantic create' && r.agent === 'build' &&
        r.adapter === 'fake-opencode' && r.action === 'session.create' &&
        r.created === true &&
        r.seq === beforeCodeSession + 1 &&
        typeof r.view_id === 'string' && r.focus === r.view_id &&
        r.view && findSessionView(r.view, r.session_id) &&
        findSessionView(r.view, r.session_id).id === r.view_id &&
        r.view.layout.focus === r.view_id &&
        r.audit && r.audit.actor === 'agent:ses_m6t9_errors',
        'code-session create mismatch: ' + JSON.stringify(r).slice(0, 400))

  const exit = await cli.endInput()

  // This run includes deliberate CLI errors (exit 4 takes precedence over the
  // service-rejection exit 3); the read-only run below checks exit 3.
  check(exit.code === 4, 'semantic errors exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(readFile(work, 'exists.txt') === 'old\n', 'errors workspace changed exists.txt')
  check(Fs.existsSync(Path.join(work, 'stale.txt')) === false,
        'errors workspace has stale.txt')

  showTranscript('errors, stale conflict/re-read/retry, code-session create',
                 steps)
  return nowMs() - started
}

async function scenarioCodeRow(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'code-row-work')
  const parserText = Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n'

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'parser.go', parserText)

  const cli = new InteractiveCli(baseArgs(work, 'ses_m6t19_row',
                                          'ctx-m6t19-row', [ '--opencode-fixture', fixturePath ]))
  const steps = []
  const actor = 'agent:ses_m6t19_row'

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.capabilities.includes('code-session') &&
        r.capabilities.includes('code-row'),
        'code-row hello capabilities missing')

  r = await step({ op: 'view' }, 'view fixture rows')
  check(r.ok === true && r.seq >= 0, 'code-row initial view failed')
  let seq = r.seq
  const mainView = findSessionView(r.view, 'ses_main')

  check(mainView && mainView.rows.length === 9, 'code-row main rows missing')
  check(mainView.rows.map(row => row.id).join(',') ===
        'part:inbox_1,part:msg_1:text:0,part:msg_1:reason:0,part:call_1,' +
        'part:call_1:out,part:call_2,permission:perm_1,question:form_1,status',
        'code-row row ids mismatch: ' + JSON.stringify(mainView.rows.map(row => row.id)))
  check(mainView.selection && mainView.selection.row_id === 'part:inbox_1',
        'code-row initial selection mismatch')

  // Default move: action defaults to move, delta defaults to +1.
  r = await step({ op: 'code-row' }, 'code-row move default')
  check(r.ok === true && r.seq === seq + 1 && r.action === 'move' &&
        r.session === 'ses_main' && r.view_id === mainView.id &&
        r.row === 1 && r.row_id === 'part:msg_1:text:0' &&
        r.view && r.audit && r.audit.source === 'agent' && r.audit.actor === actor,
        'code-row default move mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq

  r = await step({ op: 'code-row', action: 'move', delta: 2 },
                 'code-row move +2')
  check(r.ok === true && r.seq === seq + 1 && r.row === 3 &&
        r.row_id === 'part:call_1',
        'code-row move +2 mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'code-row', action: 'move', delta: -1 },
                 'code-row move -1')
  check(r.ok === true && r.row === 2 && r.row_id === 'part:msg_1:reason:0',
        'code-row move -1 mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'code-row', action: 'move', delta: -100 },
                 'code-row move clamp low')
  check(r.ok === true && r.row === 0 && r.row_id === 'part:inbox_1',
        'code-row lower clamp mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  // Select by row_id/index; out-of-range index clamps deterministically.
  r = await step({ op: 'code-row', action: 'select', row_id: 'part:call_1' },
                 'code-row select row_id')
  check(r.ok === true && r.seq === seq + 1 && r.action === 'select' &&
        r.row === 3 && r.row_id === 'part:call_1',
        'code-row select row_id mismatch: ' + JSON.stringify(r).slice(0, 300))
  const selectedView = findSessionView(r.view, 'ses_main')

  check(selectedView.cursor.row === 3 && selectedView.cursor.row_id === 'part:call_1' &&
        selectedView.selection.row === 3 &&
        selectedView.selection.row_id === 'part:call_1',
        'code-row select view selection mismatch')
  seq = r.seq

  r = await step({ op: 'code-row', action: 'select', index: 6 },
                 'code-row select index')
  check(r.ok === true && r.row === 6 && r.row_id === 'permission:perm_1',
        'code-row select index mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'code-row', action: 'select', index: 999 },
                 'code-row select clamp high')
  check(r.ok === true && r.row === 8 && r.row_id === 'status',
        'code-row select clamp mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  // Activate the fixture tool row: open-file parser.go at exact line 3/col 1.
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   row_id: 'part:call_1' }, 'code-row activate open-file row')
  check(r.ok === true && r.seq === seq + 1 && r.action === 'activate' &&
        r.row_action === 'open-file' && r.path === 'parser.go' &&
        r.line === 3 && r.col === 1 && r.row === 3 &&
        r.row_id === 'part:call_1' && r.session === 'ses_main' &&
        typeof r.opened_view_id === 'string' && r.point &&
        r.point.line === 2 && r.point.col === 0 &&
        r.focus === r.opened_view_id &&
        r.view.layout.focus === r.opened_view_id &&
        r.audit && r.audit.actor === actor,
        'code-row activate open-file mismatch: ' + JSON.stringify(r).slice(0, 500))
  const openedView = findView(r.view, r.opened_view_id)

  check(openedView && openedView.kind === 'editable' &&
        openedView.buffer.name === 'parser.go' &&
        openedView.point.line === 2 && openedView.point.col === 0 &&
        openedView.buffer.text.split('\n')[ 2 ] === 'line 3',
        'code-row activated file view/point mismatch')
  seq = r.seq

  // Permission and question rows focus their owning view without adapter calls.
  for (const [ rowId, rowIndex ] of [
    [ 'permission:perm_1', 6 ],
    [ 'question:form_1', 7 ],
  ]) {
    r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                     row_id: rowId }, 'select ' + rowId)
    check(r.ok === true && r.row === rowIndex && r.row_id === rowId,
          'code-row select ' + rowId + ' mismatch: ' +
          JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await step({ op: 'code-row', action: 'activate', session: 'ses_main' },
                   'activate ' + rowId)
    check(r.ok === true && r.seq === seq + 1 && r.action === 'activate' &&
          r.row_action === 'focus' && r.view_id === mainView.id &&
          r.session === 'ses_main' && r.row === rowIndex && r.row_id === rowId &&
          r.focus === mainView.id && r.view.layout.focus === mainView.id,
          'code-row activate focus ' + rowId + ' mismatch: ' +
          JSON.stringify(r).slice(0, 400))
    const mv = findSessionView(r.view, 'ses_main')

    check(mv.external.permissions.length === 1 &&
          mv.external.questions.length === 1 &&
          mv.rows.some(row => row.id === rowId),
          'code-row activate ' + rowId + ' applied adapter action')
    seq = r.seq
  }

  // Row with no action: no_row_action, no seq/view mutation.
  r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                   row_id: 'status' }, 'select status row')
  check(r.ok === true && r.row === 8 && r.row_id === 'status',
        'code-row select status mismatch')
  seq = r.seq

  // Selection/move ops leave canonical .state/.frame unchanged.
  const stateBeforeMove = await step({ op: 'state' }, 'state before row select move')

  check(stateBeforeMove.ok === true && stateBeforeMove.seq === seq,
        'code-row state before move mismatch')
  r = await step({ op: 'code-row', action: 'move', delta: -1, session: 'ses_main' },
                 'code-row move after state')
  check(r.ok === true && r.seq === seq + 1 && r.row === 7 &&
        r.row_id === 'question:form_1',
        'code-row move after state mismatch')
  seq = r.seq
  const stateAfterMove = await step({ op: 'state' }, 'state after row select move')

  check(stateAfterMove.ok === true && stateAfterMove.seq === seq &&
        stateAfterMove.state === stateBeforeMove.state &&
        stateAfterMove.frame === stateBeforeMove.frame,
        'code-row selection changed canonical state/frame')
  r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                   row_id: 'status' }, 'reselect status row')
  check(r.ok === true && r.row === 8 && r.row_id === 'status',
        'code-row reselect status mismatch')
  seq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main' },
                 'activate status no_row_action')
  check(r.ok === false && r.type === 'response' && r.code === 'no_row_action' &&
        r.seq === seq && r.row_id === 'status' && r.view == null,
        'code-row no_row_action mismatch: ' + JSON.stringify(r).slice(0, 400))

  // Service validation errors pass through with no mutation.
  for (const [ label, cmd, code ] of [
    [ 'code-row select missing row', { op: 'code-row', action: 'select',
                                       session: 'ses_main', row_id: 'missing-row' },
      'row_not_found' ],
    [ 'code-row activate missing row', { op: 'code-row', action: 'activate',
                                         session: 'ses_main',
                                         row_id: 'missing-row' }, 'row_not_found' ],
    [ 'code-row missing session', { op: 'code-row', action: 'move',
                                    session: 'ses_missing' }, 'session_not_found' ],
    [ 'code-row missing view', { op: 'code-row', action: 'move',
                                 view: 'view-999' }, 'view_not_found' ],
    [ 'code-row bad action', { op: 'code-row', action: 'bogus' },
      'invalid_request' ],
    [ 'code-row select empty', { op: 'code-row', action: 'select',
                                 session: 'ses_main' }, 'invalid_request' ],
    [ 'code-row bad index', { op: 'code-row', action: 'select', index: -1,
                              session: 'ses_main' }, 'invalid_request' ],
    [ 'code-row empty row_id', { op: 'code-row', action: 'select',
                                 session: 'ses_main', row_id: '' },
      'invalid_request' ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'response' && r.code === code &&
          r.seq === seq, label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
  }

  // CLI shape/type errors are cli_invalid_command without seq change.
  for (const [ label, cmd ] of [
    [ 'code-row bad action type', { op: 'code-row', action: 5 } ],
    [ 'code-row bad delta type', { op: 'code-row', delta: 'x' } ],
    [ 'code-row bad index type', { op: 'code-row', index: '0' } ],
    [ 'code-row bad row_id type', { op: 'code-row', row_id: 1 } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'cli_error' &&
          r.code === 'cli_invalid_command' && r.seq === seq,
          label + ' mismatch: ' + JSON.stringify(r))
  }

  // Stale base_seq conflict, re-read, retry on code-row.
  r = await step({ op: 'open-file', path: 'parser.go', line: 3, col: 1 },
                 'open-file parser.go for stale row conflict')
  check(r.ok === true && r.seq === seq + 1 && r.point &&
        r.point.line === 2 && r.point.col === 0,
        'code-row open-file for conflict mismatch')
  seq = r.seq
  r = await step({ op: 'raw', request: {
    op: 'apply',
    event: [ 'type', 'X' ],
    base_seq: seq,
    source: 'window',
    actor: 'window',
  } }, 'raw window edit bumps seq for code-row')
  check(r.ok === true && r.seq === seq + 1 &&
        r.audit && r.audit.source === 'window' && r.audit.actor === 'window',
        'code-row window edit mismatch: ' + JSON.stringify(r).slice(0, 300))
  const staleSeq = seq
  const newSeq = r.seq

  check(readFile(work, 'parser.go') === parserText,
        'window edit wrote parser.go before save')
  r = await step({ op: 'code-row', action: 'move', delta: 1, session: 'ses_main' },
                 'stale code-row conflict')
  check(r.ok === false && r.type === 'response' && r.code === 'conflict' &&
        r.base_seq === staleSeq && r.current_seq === newSeq && r.seq === newSeq &&
        r.view && typeof r.state === 'string' && typeof r.frame === 'string' &&
        findSessionView(r.view, 'ses_main').selection.row_id === 'status',
        'stale code-row conflict mismatch: ' + JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'code-row', action: 'move', delta: -1, session: 'ses_main' },
                 'auto stale code-row conflict')
  check(r.ok === false && r.code === 'conflict' && r.base_seq === staleSeq &&
        r.current_seq === newSeq && r.seq === newSeq,
        'auto stale code-row conflict mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view' }, 're-read view after code-row conflict')
  check(r.ok === true && r.seq === newSeq && r.view.buffer &&
        r.view.buffer.name === 'parser.go' &&
        r.view.buffer.text.includes('Xline 3'),
        'code-row conflict re-read mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'code-row', action: 'move', delta: -1, session: 'ses_main' },
                 'retry code-row move')
  check(r.ok === true && r.seq === newSeq + 1 && r.row === 7 &&
        r.row_id === 'question:form_1',
        'retry code-row move mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(readFile(work, 'parser.go') === parserText,
        'code-row scenario wrote parser.go unexpectedly')

  const exit = await cli.endInput()

  check(exit.code === 4, 'code-row exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(cli.lines.length === steps.length,
        'code-row output line count want ' + steps.length + ' got ' + cli.lines.length)

  showTranscript('code-row move/select/activate, errors, stale conflict/re-read/retry',
                 steps)
  return nowMs() - started
}

async function scenarioLayoutBulkMarks(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'layout-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'b.txt', 'beta\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_todo072_layout',
                                          'ctx-todo072-layout'))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.context.role === 'edit', 'layout hello mismatch')
  r = await step({ op: 'open-file', path: 'a.txt' }, 'open a.txt')
  check(r.ok === true && typeof r.view_id === 'string', 'layout open a.txt failed')
  const aID = r.view_id
  let paneID = r.view.layout.active_pane
  let seq = r.seq

  // Add duplicates the active area tab/layout with fresh pane ids; select
  // and close area tabs by tab_index; closing the last tab keeps the live
  // tab in the hidden-bar/tabless state (no blank 0-tab area).
  r = await step({ op: 'tab', action: 'add' }, 'tab add duplicate 1')
  const firstAddedPane = r.pane
  check(r.ok === true && r.action === 'add' && r.pane !== paneID &&
        r.focus === aID && r.tabs === 2 && r.tab_index === 1 &&
        r.seq === seq + 1 && r.view.layout.tabs.length === 2 &&
        r.view.layout.active_tab_index === 1,
        'tab add duplicate 1 mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'tab', action: 'add' }, 'tab add duplicate 2')
  const secondAddedPane = r.pane
  check(r.ok === true && r.tabs === 3 && r.tab_index === 2 &&
        r.pane !== firstAddedPane && r.pane !== paneID &&
        r.view.layout.tabs.length === 3 &&
        r.view.layout.active_tab_index === 2 &&
        r.view.layout.tabs.every(t => t.view === aID) &&
        r.seq === seq + 1, 'tab add duplicate 2 mismatch')
  seq = r.seq
  let paneView = findPane(r.view, r.pane)

  check(paneView && paneView.view === aID && paneView.tabs === undefined,
        'duplicate tab layout mismatch: ' + JSON.stringify(paneView).slice(0, 300))

  r = await step({ op: 'tab', action: 'select', view: aID, tab_index: 0 },
                 'tab select tab_index 0')
  check(r.ok === true && r.action === 'select' && r.focus === aID &&
        r.seq === seq + 1 && r.view.layout.active_tab_index === 0,
        'tab select tab_index 0 mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'tab', action: 'select', view: aID, tab_index: 2 },
                 'tab select tab_index 2')
  check(r.ok === true && r.focus === aID && r.seq === seq + 1 &&
        r.view.layout.active_tab_index === 2,
        'tab select tab_index 2 mismatch')
  seq = r.seq
  r = await step({ op: 'tab', action: 'select', view: aID, tab_index: 9 },
                 'tab select bad tab_index')
  check(r.ok === false && r.type === 'response' && r.code === 'invalid_request' &&
        r.seq === seq, 'tab bad tab_index mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'tab', action: 'close', view: aID, tab_index: 2 },
                 'tab close tab_index 2')
  check(r.ok === true && r.action === 'close' && r.focus === aID &&
        r.seq === seq + 1 && r.view.layout.tabs.length === 2 &&
        r.view.layout.active_tab_index === 1 &&
        r.view.layout.active_pane === firstAddedPane,
        'tab close duplicate mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'tab', action: 'close', view: aID, tab_index: 1 },
                 'tab close remaining duplicate')
  check(r.ok === true && r.seq === seq + 1 &&
        r.view.layout.tabs.length === 1 &&
        r.view.layout.active_tab_index === 0 &&
        r.view.layout.active_pane === paneID,
        'tab close remaining duplicate mismatch')
  seq = r.seq
  r = await step({ op: 'tab', action: 'close', view: aID },
                 'tab close last tab')
  check(r.ok === true && r.action === 'close' && r.changed === true &&
        r.tabs === 1 && r.tab_index === 0 && r.active_tab_index === 0 &&
        r.tab_bar_hidden === true && r.tab === aID &&
        typeof r.tab_id === 'string' && r.tab_id === r.closed_tab_id &&
        r.focus === aID && r.seq === seq + 1 &&
        r.view.layout.tabs.length === 1 &&
        r.view.layout.tabs[0].view === aID &&
        r.view.layout.active_tab_index === 0 &&
        r.view.layout.tab_bar_hidden === true,
        'tab close last-tab hidden-bar mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'open-file', path: 'a.txt' }, 'reopen a.txt in hidden bar')
  check(r.ok === true && r.view_id === aID && r.seq === seq + 1 &&
        r.view.layout.tabs.length === 1 &&
        r.view.layout.tabs[0].view === aID &&
        r.view.layout.active_tab_index === 0 &&
        r.view.layout.tab_bar_hidden === true,
        'reopen in hidden bar mismatch: ' + JSON.stringify(r).slice(0, 300))
  paneID = r.view.layout.active_pane
  seq = r.seq

  // CLI field validation fails without sending a request or bumping seq.
  for (const [ label, cmd ] of [
    [ 'tab negative tab_index', { op: 'tab', action: 'select', view: aID,
                                  tab_index: -1 } ],
    [ 'tab non-integer tab_index', { op: 'tab', action: 'select', view: aID,
                                     tab_index: 1.5 } ],
    [ 'tab string tab_index', { op: 'tab', action: 'select', view: aID,
                                tab_index: '0' } ],
    [ 'tab unknown field', { op: 'tab', action: 'select', view: aID,
                             bogus: 1 } ],
    [ 'pane string ratio', { op: 'pane', action: 'resize', split: 'root',
                             ratio: '0.4' } ],
    [ 'pane string delta', { op: 'pane', action: 'resize', split: 'root',
                             delta: '0.1' } ],
    [ 'pane null ratio', { op: 'pane', action: 'resize', split: 'root',
                           ratio: null } ],
    [ 'pane numeric split', { op: 'pane', action: 'resize', split: 5,
                              ratio: 0.4 } ],
    [ 'pane numeric edge', { op: 'pane', action: 'resize', pane: paneID,
                             edge: 5, ratio: 0.4 } ],
    [ 'pane unknown field', { op: 'pane', action: 'split', bogus: true } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'cli_error' &&
          r.code === 'cli_invalid_command' && r.seq === seq,
          label + ' mismatch: ' + JSON.stringify(r))
  }

  // Pane split duplicates the active view into a new focused pane without
  // changing the source pane occurrence.
  r = await step({ op: 'pane', action: 'split', orientation: 'vertical' },
                 'pane split duplicate view')
  check(r.ok === true && r.action === 'split' && r.pane !== paneID &&
        r.focus === aID && r.seq === seq + 1 &&
        r.view.layout.root.kind === 'split' &&
        r.view.layout.root.orientation === 'vertical' &&
        findPane(r.view, paneID).view === aID &&
        findPane(r.view, r.pane).view === aID &&
        collectPanes(r.view).length === 2,
        'pane split duplicate view mismatch: ' + JSON.stringify(r).slice(0, 350))
  const newPaneID = r.pane

  seq = r.seq

  // Layout resize ratio, no-op, delta, edge, and structured/CLI errors.
  r = await step({ op: 'pane', action: 'resize', split: 'root', ratio: 0.35 },
                 'pane resize ratio')
  check(r.ok === true && r.action === 'resize' && r.split === 'root' &&
        r.orientation === 'vertical' && r.ratio === 0.35 &&
        r.previous_ratio === 0.5 && r.changed === true &&
        r.seq === seq + 1 && r.view.layout.root.ratio === 0.35,
        'pane resize ratio mismatch: ' + JSON.stringify(r).slice(0, 350))
  seq = r.seq
  r = await step({ op: 'pane', action: 'resize', split: 'root', ratio: 0.35 },
                 'pane resize same ratio no-op')
  check(r.ok === true && r.changed === false && r.no_mutation === true &&
        r.ratio === 0.35 && r.previous_ratio === 0.35 && r.seq === seq,
        'pane resize no-op mismatch')
  r = await step({ op: 'pane', action: 'resize', split: 'root', delta: 0.1 },
                 'pane resize delta')
  check(r.ok === true && r.changed === true && r.ratio === 0.45 &&
        r.previous_ratio === 0.35 && r.seq === seq + 1 &&
        r.view.layout.root.ratio === 0.45,
        'pane resize delta mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'pane', action: 'resize', pane: paneID,
                   orientation: 'vertical', edge: 'left', ratio: 0.3 },
                 'pane resize edge')
  check(r.ok === true && r.action === 'resize' && r.split === 'root' &&
        r.ratio === 0.3 && r.previous_ratio === 0.45 && r.changed === true &&
        r.seq === seq + 1 && r.view.layout.root.ratio === 0.3,
        'pane resize edge mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  for (const [ label, cmd, code ] of [
    [ 'pane resize missing split', { op: 'pane', action: 'resize',
                                     split: 'root.9', ratio: 0.4 },
      'split_not_found' ],
    [ 'pane resize missing pane', { op: 'pane', action: 'resize',
                                    pane: 'pane-999', ratio: 0.4 },
      'pane_not_found' ],
    [ 'pane resize both ratio delta', { op: 'pane', action: 'resize',
                                        split: 'root', ratio: 0.4, delta: 0.1 },
      'invalid_request' ],
    [ 'pane resize ratio out of range', { op: 'pane', action: 'resize',
                                          split: 'root', ratio: 1.2 },
      'invalid_request' ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'response' && r.code === code &&
          r.seq === seq, label + ' mismatch: ' +
          JSON.stringify(r).slice(0, 300))
  }
  r = await step({ op: 'view' }, 'view after resize errors')
  check(r.ok === true && r.view.layout.root.ratio === 0.3,
        'resize errors mutated ratio')

  // Pane max/close/last_pane preserve views/buffers and error without seq bump.
  r = await step({ op: 'pane', action: 'max', pane: paneID }, 'pane max pane-0')
  check(r.ok === true && r.action === 'max' && r.pane === paneID &&
        r.focus === aID && r.changed === true &&
        Array.isArray(r.closed_panes) && r.closed_panes.join(',') === newPaneID &&
        r.view.layout.root.kind === 'pane' &&
        r.view.layout.root.id === paneID &&
        findView(r.view, aID) != null,
        'pane max mismatch: ' + JSON.stringify(r).slice(0, 350))
  check(readFile(work, 'a.txt') === 'alpha\n', 'pane max wrote a.txt')
  seq = r.seq
  r = await step({ op: 'pane', action: 'max' }, 'pane max single no-op')
  check(r.ok === true && r.action === 'max' && r.changed === false &&
        Array.isArray(r.closed_panes) && r.closed_panes.length === 0 &&
        r.seq === seq, 'pane max single no-op mismatch')
  r = await step({ op: 'pane', action: 'close' }, 'pane close last pane')
  check(r.ok === false && r.type === 'response' && r.code === 'last_pane' &&
        r.seq === seq, 'pane close last_pane mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'pane', action: 'close', pane: 'pane-999' },
                 'pane close missing pane')
  check(r.ok === false && r.type === 'response' && r.code === 'pane_not_found' &&
        r.seq === seq, 'pane close missing pane mismatch')

  r = await step({ op: 'pane', action: 'split', orientation: 'horizontal' },
                 'pane split horizontal')
  check(r.ok === true && r.action === 'split' && r.pane !== paneID &&
        r.view.layout.root.kind === 'split' &&
        r.view.layout.root.orientation === 'horizontal' &&
        r.seq === seq + 1, 'pane split horizontal mismatch')
  const secondPaneID = r.pane

  seq = r.seq
  r = await step({ op: 'pane', action: 'close' }, 'pane close active split')
  check(r.ok === true && r.action === 'close' && r.changed === true &&
        r.closed_pane === secondPaneID &&
        Array.isArray(r.closed_panes) && r.closed_panes.join(',') === secondPaneID &&
        r.pane === paneID && r.focus === aID &&
        r.view.layout.root.kind === 'pane' &&
        findView(r.view, aID) != null &&
        r.seq === seq + 1,
        'pane close active split mismatch: ' + JSON.stringify(r).slice(0, 350))
  check(readFile(work, 'a.txt') === 'alpha\n', 'pane close wrote a.txt')

  const exit = await cli.endInput()

  check(exit.code === 4, 'layout exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(cli.lines.length === steps.length,
        'layout output line count want ' + steps.length + ' got ' + cli.lines.length)
  check(readFile(work, 'b.txt') === 'beta\n', 'layout changed b.txt')

  showTranscript('layout duplicate tabs tab_index, pane split/max/close/resize, errors',
                 steps)
  return nowMs() - started
}

async function scenarioDirBulkMarks(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'bulk-marks-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'copy.txt', 'copy\n')
  writeFile(work, 'z.txt', 'zed\n')
  writeFile(work, 'sub/inner.txt', 'inner\n')
  writeFile(work, 'sub/deep/x.txt', 'deep\n')
  Fs.mkdirSync(Path.join(work, 'dest'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'dest3'), { recursive: true })
  writeFile(work, 'dest3/z.txt', 'existing\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_todo072_marks',
                                          'ctx-todo072-marks'))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.context.role === 'edit', 'marks hello mismatch')
  r = await step({ op: 'open-file', path: 'a.txt' }, 'open a.txt for stale')
  check(r.ok === true && r.view.buffer && r.view.buffer.name === 'a.txt',
        'marks open a.txt failed')
  r = await step({ op: 'open-dir', path: '.' }, 'open-dir .')
  check(r.ok === true && typeof r.view_id === 'string' && r.path === '.',
        'marks open-dir failed')
  const dirViewID = r.view_id
  let seq = r.seq

  // Empty marks reject cleanly without mutation.
  for (const [ label, cmd, code ] of [
    [ 'copy-marks no marks', { op: 'dir', action: 'copy-marks', to: 'dest',
                               view: dirViewID }, 'invalid_request' ],
    [ 'delete-marks no marks', { op: 'dir', action: 'delete-marks',
                                 view: dirViewID }, 'invalid_request' ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'response' && r.code === code &&
          r.seq === seq && r.view === undefined, label + ' mismatch: ' +
          JSON.stringify(r).slice(0, 300))
  }
  check(Fs.readdirSync(Path.join(work, 'dest')).length === 0,
        'empty copy-marks wrote dest')

  // Mark one file and one directory.
  r = await step({ op: 'dir', action: 'mark', path: 'a.txt', view: dirViewID },
                 'dir mark a.txt')
  check(r.ok === true && r.target === 'a.txt' && r.marks.join(',') === 'a.txt',
        'marks mark a.txt mismatch')
  seq = r.seq
  r = await step({ op: 'dir', action: 'mark', path: 'sub', view: dirViewID },
                 'dir mark sub')
  check(r.ok === true && r.target === 'sub' &&
        r.marks.join(',') === 'a.txt,sub', 'marks mark sub mismatch')
  seq = r.seq

  // copy-marks prevalidates directories (recursive:true) and destination.
  r = await step({ op: 'dir', action: 'copy-marks', to: 'dest', view: dirViewID },
                 'copy-marks dir without recursive')
  check(r.ok === false && r.type === 'response' && r.code === 'invalid_request' &&
        r.seq === seq && r.view === undefined,
        'copy-marks dir without recursive mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  check(Fs.readdirSync(Path.join(work, 'dest')).length === 0,
        'recursive copy prevalidation partially copied')
  r = await step({ op: 'dir', action: 'copy-marks', to: 'missing-dir',
                   recursive: true, view: dirViewID },
                 'copy-marks missing destination')
  check(r.ok === false && r.type === 'response' && r.code === 'not_found' &&
        r.seq === seq, 'copy-marks missing destination mismatch')
  r = await step({ op: 'dir', action: 'copy-marks', to: 'dest',
                   recursive: true, view: dirViewID }, 'copy-marks recursive')
  check(r.ok === true && r.action === 'copy-marks' && r.target === 'dest' &&
        r.marks.join(',') === 'a.txt,sub' && r.seq === seq + 1 &&
        readFile(work, 'dest/a.txt') === 'alpha\n' &&
        readFile(work, 'dest/sub/inner.txt') === 'inner\n' &&
        readFile(work, 'dest/sub/deep/x.txt') === 'deep\n',
        'copy-marks recursive mismatch: ' + JSON.stringify(r).slice(0, 350))
  seq = r.seq

  // Destination conflict prevalidates before copying any earlier mark.
  r = await step({ op: 'dir', action: 'clear-marks', view: dirViewID },
                 'clear marks')
  check(r.ok === true && r.marks.length === 0, 'clear marks failed')
  seq = r.seq
  r = await step({ op: 'dir', action: 'mark', path: 'copy.txt', view: dirViewID },
                 'mark copy.txt')
  check(r.ok === true && r.marks.join(',') === 'copy.txt', 'mark copy.txt failed')
  seq = r.seq
  r = await step({ op: 'dir', action: 'mark', path: 'z.txt', view: dirViewID },
                 'mark z.txt')
  check(r.ok === true && r.marks.join(',') === 'copy.txt,z.txt',
        'mark z.txt failed')
  seq = r.seq
  r = await step({ op: 'dir', action: 'copy-marks', to: 'dest3', recursive: true,
                   view: dirViewID }, 'copy-marks destination conflict')
  check(r.ok === false && r.type === 'response' && r.code === 'already_exists' &&
        r.seq === seq && r.view === undefined &&
        Fs.existsSync(Path.join(work, 'dest3/copy.txt')) === false &&
        readFile(work, 'dest3/z.txt') === 'existing\n',
        'copy-marks conflict partial copy mismatch: ' +
        JSON.stringify(r).slice(0, 300))

  // CLI type validation for bulk fields fails without mutation.
  for (const [ label, cmd ] of [
    [ 'copy-marks bad to type', { op: 'dir', action: 'copy-marks', to: 5,
                                  view: dirViewID } ],
    [ 'copy-marks bad recursive type', { op: 'dir', action: 'copy-marks',
                                         to: 'dest', recursive: 'yes',
                                         view: dirViewID } ],
    [ 'delete-marks bad recursive type', { op: 'dir', action: 'delete-marks',
                                           recursive: 1, view: dirViewID } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'cli_error' &&
          r.code === 'cli_invalid_command' && r.seq === seq,
          label + ' mismatch: ' + JSON.stringify(r))
  }

  // Stale base_seq blocks copy-marks and delete-marks without copying/deleting;
  // re-read then retry succeeds, and recursive delete-marks removes marks/dirs.
  r = await step({ op: 'dir', action: 'clear-marks', view: dirViewID },
                 'clear marks before stale')
  check(r.ok === true && r.marks.length === 0, 'clear marks before stale failed')
  seq = r.seq
  r = await step({ op: 'dir', action: 'mark', path: 'copy.txt', view: dirViewID },
                 'mark copy.txt before stale')
  check(r.ok === true && r.marks.join(',') === 'copy.txt',
        'mark copy.txt before stale failed')
  seq = r.seq
  r = await step({ op: 'focus', path: 'a.txt' }, 'focus a.txt for stale')
  check(r.ok === true && r.focus && r.view &&
        findView(r.view, r.focus).kind === 'editable',
        'focus a.txt for stale failed: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'raw', request: {
    op: 'apply', event: [ 'type', 'W' ], base_seq: seq,
    source: 'window', actor: 'window',
  } }, 'raw window edit for marks stale')
  check(r.ok === true && r.seq === seq + 1, 'raw window edit for marks stale failed')
  const staleSeq = seq
  const newSeq = r.seq

  r = await step({ op: 'dir', action: 'copy-marks', to: 'dest',
                   view: dirViewID }, 'stale copy-marks conflict')
  check(r.ok === false && r.type === 'response' && r.code === 'conflict' &&
        r.base_seq === staleSeq && r.current_seq === newSeq && r.seq === newSeq &&
        Fs.existsSync(Path.join(work, 'dest/copy.txt')) === false,
        'stale copy-marks conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'delete-marks', view: dirViewID },
                 'stale delete-marks conflict')
  check(r.ok === false && r.type === 'response' && r.code === 'conflict' &&
        r.base_seq === staleSeq && r.current_seq === newSeq && r.seq === newSeq &&
        Fs.existsSync(Path.join(work, 'copy.txt')),
        'stale delete-marks conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'state' }, 're-read state after marks conflict')
  check(r.ok === true && r.seq === newSeq, 're-read marks conflict failed')
  r = await step({ op: 'dir', action: 'copy-marks', to: 'dest',
                   view: dirViewID }, 'retry copy-marks after conflict')
  check(r.ok === true && r.target === 'dest' && r.seq === newSeq + 1 &&
        readFile(work, 'dest/copy.txt') === 'copy\n',
        'retry copy-marks mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'dir', action: 'mark', path: 'sub', view: dirViewID },
                 'mark sub for delete')
  check(r.ok === true && r.marks.includes('sub'), 'mark sub for delete failed')
  seq = r.seq
  r = await step({ op: 'dir', action: 'delete-marks', view: dirViewID },
                 'delete-marks dir without recursive')
  check(r.ok === false && r.type === 'response' && r.code === 'not_empty' &&
        r.seq === seq && Fs.existsSync(Path.join(work, 'copy.txt')) &&
        Fs.existsSync(Path.join(work, 'sub/inner.txt')),
        'delete-marks dir without recursive mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'dir', action: 'delete-marks', recursive: true,
                   view: dirViewID }, 'delete-marks recursive')
  check(r.ok === true && r.action === 'delete-marks' &&
        r.target === 'copy.txt,sub' && r.marks.length === 0 &&
        r.seq === seq + 1 &&
        Fs.existsSync(Path.join(work, 'copy.txt')) === false &&
        Fs.existsSync(Path.join(work, 'sub')) === false &&
        Fs.existsSync(Path.join(work, 'a.txt')) === true,
        'delete-marks recursive mismatch: ' + JSON.stringify(r).slice(0, 350))
  check(readFile(work, 'a.txt') === 'alpha\n', 'bulk marks wrote a.txt')

  const exit = await cli.endInput()

  check(exit.code === 4, 'marks exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(cli.lines.length === steps.length,
        'marks output line count want ' + steps.length + ' got ' + cli.lines.length)
  check(readFile(work, 'dest/a.txt') === 'alpha\n', 'marks run changed dest/a.txt')

  showTranscript('dir bulk copy-marks/delete-marks, recursive/dir, conflict, errors',
                 steps)
  return nowMs() - started
}

function ensureBuiltBinary() {
  if (Fs.existsSync(builtBin))
    return builtBin
  const wrapper = Path.resolve(scriptDir, '..', 'logic-go', 'trich-service')
  const r = spawnSync(wrapper, [ '--version' ], { encoding: 'utf8', timeout: 60000 })

  if (r.error || r.status !== 0 || Fs.existsSync(builtBin) == false)
    fail('cannot build service binary for isolated code-mounts check: ' +
         (r.stderr || (r.error && r.error.message) || ''))
  return builtBin
}

function isolatedArgs(tempRoot, work, session, contextId, extra) {
  const dir = Path.join(tempRoot, 'isolated-bin')
  const bin = Path.join(dir, 'trich-service')

  Fs.mkdirSync(dir, { recursive: true })
  if (Fs.existsSync(bin) == false) {
    Fs.copyFileSync(ensureBuiltBinary(), bin)
    Fs.chmodSync(bin, 0o755)
  }
  return [
    '--work', work,
    '--bin', bin,
    '--session', session,
    '--context-id', contextId,
    '--dir-watch-interval', '0',
    ...extra,
  ]
}

async function scenarioCodeMounts(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'mounts-work')
  const sub = Path.join(work, 'sub')
  const candidateA = Path.join(tempRoot, 'candidate-a')
  const candidateB = Path.join(tempRoot, 'candidate-b')
  const fixture = Path.join(tempRoot, 'mounts-fixture.json')
  const missingSupervisor = Path.join(tempRoot, 'does-not-exist-supervisor')

  Fs.mkdirSync(sub, { recursive: true })
  Fs.mkdirSync(candidateA, { recursive: true })
  Fs.mkdirSync(candidateB, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'sub/inner.txt', 'inner\n')
  Fs.writeFileSync(fixture, JSON.stringify({
    candidates: [
      { path: candidateA, label: 'extra-a', ro: 1 },
      { path: candidateB, label: 'extra-b', ro: 0 },
    ],
    defaults: [ candidateA, candidateB ],
  }), 'utf8')

  // Fixture success: edit role, read-only response, no base_seq/seq/state change,
  // candidates/defaults returned unchanged, optional work resolution, errors.
  const cli = new InteractiveCli(baseArgs(work, 'ses_todo072_mounts',
                                          'ctx-todo072-mounts',
                                          [ '--opencode-mounts-fixture', fixture,
                                            '--opencode-supervisor',
                                            missingSupervisor ]))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.context.role === 'edit' &&
        r.capabilities.includes('code-mounts'),
        'mounts hello/capability mismatch')
  r = await step({ op: 'state' }, 'state before mounts')
  check(r.ok === true, 'mounts state before failed')
  const beforeSeq = r.seq
  const beforeState = r.state
  const beforeFrame = r.frame

  r = await step({ op: 'code-mounts' }, 'code-mounts default work')
  check(r.ok === true && r.type === 'response' && r.seq === beforeSeq &&
        r.work === Fs.realpathSync(work) &&
        Array.isArray(r.candidates) && r.candidates.length === 2 &&
        r.candidates[ 0 ].path === candidateA &&
        r.candidates[ 0 ].label === 'extra-a' && r.candidates[ 0 ].ro === 1 &&
        r.candidates[ 0 ].value === 1 &&
        Object.keys(r.candidates[ 0 ]).sort().join(',') === 'label,path,ro,value' &&
        r.candidates[ 1 ].path === candidateB &&
        r.candidates[ 1 ].label === 'extra-b' && r.candidates[ 1 ].ro === 0 &&
        r.candidates[ 1 ].value === 1 &&
        Array.isArray(r.defaults) && r.defaults.length === 2 &&
        r.defaults[ 0 ] === candidateA && r.defaults[ 1 ] === candidateB &&
        r.create_mode === 'unavailable' && r.container === false &&
        r.view === undefined,
        'code-mounts default mismatch: ' + JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'code-mounts', work: 'sub' }, 'code-mounts sub work')
  check(r.ok === true && r.seq === beforeSeq &&
        r.work === Fs.realpathSync(sub) &&
        r.candidates.length === 2 && r.defaults.length === 2 &&
        r.create_mode === 'unavailable' && r.container === false &&
        r.view === undefined,
        'code-mounts sub mismatch: ' + JSON.stringify(r).slice(0, 400))
  for (const [ label, workArg, code ] of [
    [ 'code-mounts escape work', '../outside', 'invalid_request' ],
    [ 'code-mounts missing work', 'missing-dir', 'invalid_request' ],
  ]) {
    r = await step({ op: 'code-mounts', work: workArg }, label)
    check(r.ok === false && r.type === 'response' && r.code === code &&
          r.seq === beforeSeq && r.view === undefined &&
          JSON.stringify(r).includes(tempRoot) === false,
          label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
  }
  for (const [ label, cmd ] of [
    [ 'code-mounts bad work type', { op: 'code-mounts', work: 5 } ],
    [ 'code-mounts unknown field', { op: 'code-mounts', work: '.', bogus: 1 } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'cli_error' &&
          r.code === 'cli_invalid_command' && r.seq === beforeSeq,
          label + ' mismatch: ' + JSON.stringify(r))
  }
  r = await step({ op: 'state' }, 'state after mounts')
  check(r.ok === true && r.seq === beforeSeq &&
        r.state === beforeState && r.frame === beforeFrame,
        'code-mounts mutated state/seq')
  const exit = await cli.endInput()

  check(exit.code === 4, 'mounts exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(cli.lines.length === steps.length,
        'mounts output line count want ' + steps.length + ' got ' + cli.lines.length)

  // Read-only role is allowed code-mounts: fixture success still leaves seq 0.
  const roSteps = []
  const roCli = new InteractiveCli(baseArgs(work, 'ses_todo072_mounts_ro',
                                            'ctx-todo072-mounts-ro',
                                            [ '--role', 'read-only',
                                              '--opencode-mounts-fixture', fixture,
                                              '--opencode-supervisor',
                                              missingSupervisor ]))

  async function roStep(cmd, label) {
    const res = await roCli.send(cmd, label)

    roSteps.push({ cmd, res })
    return res
  }

  r = await roStep({ op: 'hello' }, 'ro hello')
  check(r.ok === true && r.context.role === 'read-only', 'ro hello mismatch')
  r = await roStep({ op: 'code-mounts', work: 'sub' }, 'ro code-mounts fixture')
  check(r.ok === true && r.seq === 0 && r.work === Fs.realpathSync(sub) &&
        r.candidates.length === 2 && r.defaults.length === 2 &&
        r.candidates[ 0 ].value === 1 && r.create_mode === 'unavailable' &&
        r.container === false && r.view === undefined,
        'ro code-mounts fixture mismatch: ' + JSON.stringify(r).slice(0, 300))
  let roExit = await roCli.endInput()

  check(roExit.code === 0, 'ro mounts exit want 0 got ' + roExit.code +
        ' stderr=' + roExit.stderr)
  check(roExit.stderr === '', 'unexpected ro CLI stderr: ' + roExit.stderr)
  check(roCli.lines.length === roSteps.length,
        'ro mounts line count mismatch')

  // Without a fixture and with an unavailable supervisor in an isolated
  // binary location (so sibling helper discovery cannot mask it), read-only
  // still reaches the service and returns structured supervisor_unavailable.
  const unavailSteps = []
  const unavailCli = new InteractiveCli(isolatedArgs(
    tempRoot, work, 'ses_todo072_mounts_unavail', 'ctx-todo072-mounts-unavail',
    [ '--role', 'read-only', '--opencode-supervisor', missingSupervisor ]))

  async function unavailStep(cmd, label) {
    const res = await unavailCli.send(cmd, label)

    unavailSteps.push({ cmd, res })
    return res
  }

  r = await unavailStep({ op: 'hello' }, 'unavail hello')
  check(r.ok === true && r.context.role === 'read-only' &&
        r.capabilities.includes('code-mounts'),
        'unavail hello mismatch')
  r = await unavailStep({ op: 'state' }, 'unavail state before')
  check(r.ok === true && r.seq === 0, 'unavail state before mismatch')
  const unavailState = r.state
  const unavailFrame = r.frame

  r = await unavailStep({ op: 'code-mounts' }, 'code-mounts supervisor unavailable')
  check(r.ok === false && r.type === 'response' &&
        r.code === 'supervisor_unavailable' && r.seq === 0 &&
        r.view === undefined &&
        JSON.stringify(r).includes(missingSupervisor) === false &&
        String(r.error || '').includes(tempRoot) === false,
        'code-mounts supervisor_unavailable mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await unavailStep({ op: 'code-mounts', work: 'sub' },
                        'code-mounts unavailable with work')
  check(r.ok === false && r.type === 'response' &&
        r.code === 'supervisor_unavailable' && r.seq === 0,
        'code-mounts unavailable work mismatch')
  r = await unavailStep({ op: 'state' }, 'unavail state after')
  check(r.ok === true && r.seq === 0 && r.state === unavailState &&
        r.frame === unavailFrame,
        'code-mounts unavailable mutated state')
  roExit = await unavailCli.endInput()

  check(roExit.code === 3, 'unavail mounts exit want 3 got ' + roExit.code +
        ' stderr=' + roExit.stderr)
  check(roExit.stderr === '', 'unexpected unavail CLI stderr: ' + roExit.stderr)
  check(unavailCli.lines.length === unavailSteps.length,
        'unavail mounts line count mismatch')
  check(readFile(work, 'a.txt') === 'alpha\n' &&
        readFile(work, 'sub/inner.txt') === 'inner\n',
        'code-mounts changed workspace files')

  showTranscript('code-mounts fixture/errors, read-only allowed, supervisor_unavailable',
                 steps)
  showTranscript('code-mounts read-only fixture', roSteps)
  showTranscript('code-mounts supervisor unavailable (read-only)', unavailSteps)
  return nowMs() - started
}

async function scenarioReadOnly(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'readonly-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'sub/inner.txt', 'inner\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_m6t9_ro', 'ctx-m6t9-ro',
                                          [ '--role', 'read-only' ]))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.context.role === 'read-only', 'read-only hello mismatch')
  r = await step({ op: 'view' }, 'view')
  check(r.ok === true && r.seq === 0, 'read-only view mismatch')
  for (const [ label, cmd ] of [
    [ 'open-dir denied', { op: 'open-dir', path: '.' } ],
    [ 'dir create denied', { op: 'dir', action: 'create', name: 'ro.txt' } ],
    [ 'dir show-hidden denied', { op: 'dir', action: 'show-hidden' } ],
    [ 'dir show-backups denied', { op: 'dir', action: 'show-backups' } ],
    [ 'dir copy-marks denied', { op: 'dir', action: 'copy-marks', to: '.' } ],
    [ 'dir delete-marks denied', { op: 'dir', action: 'delete-marks',
                                   recursive: true } ],
    [ 'open-file denied', { op: 'open-file', path: 'ro-file.txt', create: true } ],
    [ 'code-prompt denied', { op: 'code-prompt', session: 'ses_none', text: 'x' } ],
    [ 'code-row move denied', { op: 'code-row', action: 'move', delta: 1 } ],
    [ 'code-row select denied', { op: 'code-row', action: 'select', index: 0 } ],
    [ 'code-row activate denied', { op: 'code-row', action: 'activate' } ],
    [ 'attention denied', { op: 'attention', action: 'next' } ],
    [ 'save denied', { op: 'save' } ],
    [ 'focus denied', { op: 'focus', path: 'a.txt' } ],
    [ 'bury denied', { op: 'bury' } ],
    [ 'tab select denied', { op: 'tab', action: 'select', view: 'view-0',
                             tab_index: 0 } ],
    [ 'pane split denied', { op: 'pane', action: 'split' } ],
    [ 'pane resize denied', { op: 'pane', action: 'resize', split: 'root',
                              ratio: 0.5 } ],
    [ 'pane close denied', { op: 'pane', action: 'close' } ],
    [ 'pane max denied', { op: 'pane', action: 'max' } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'response' && r.code === 'capability_denied' &&
          r.seq === 0, label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
  }
  r = await step({ op: 'view' }, 'view after denials')
  check(r.ok === true && r.seq === 0, 'read-only denials bumped seq')
  const exit = await cli.endInput()

  check(exit.code === 3, 'read-only exit want 3 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(readFile(work, 'a.txt') === 'alpha\n', 'read-only changed a.txt')
  check(Fs.existsSync(Path.join(work, 'ro.txt')) === false, 'read-only created ro.txt')
  check(Fs.existsSync(Path.join(work, 'ro-file.txt')) === false,
        'read-only created ro-file.txt')

  showTranscript('read-only role denials (no mutation/seq/workspace write)', steps)
  return nowMs() - started
}

function processRowsById(proc) {
  const out = {}

  for (const row of proc.rows || [])
    out[ row.id ] = row
  return out
}

function assertNoProcessSecrets(text, label) {
  check(text.includes(procSecret) == false, label + ' leaked environ/cmdline secret')
  check(text.includes('ENV-DECOY') == false, label + ' leaked environ decoy')
  check(text.includes('cmdline-decoy') == false, label + ' leaked cmdline decoy')
}

async function scenarioTopProcesses(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'top-processes-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_073_top', 'ctx-073-top',
    [ '--proc-root', procFixturePath, '--proc-tick-ms', '1000',
      '--proc-manual-tick' ]))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.seq === 0 && r.context.role === 'edit',
        'top hello mismatch: ' + JSON.stringify(r).slice(0, 400))
  check(Array.isArray(r.capabilities) && r.capabilities.includes('processes'),
        'hello capabilities missing processes')
  check(Array.isArray(r.surface_kinds) && r.surface_kinds.includes('processes'),
        'hello surface_kinds missing processes')
  check(r.processes_access && r.processes_access.mode === 'host' &&
        r.processes_access.granted === true, 'host stdio processes grant mismatch')
  check(Array.isArray(r.negotiated_capabilities) &&
        r.negotiated_capabilities.includes('processes'),
        'hello did not negotiate requested processes capability')
  let seq = r.seq

  r = await step({ op: 'top' }, 'top open')
  check(r.ok === true && r.type === 'response' && r.action === 'top' &&
        r.created === true && r.view_id === 'view-0' && r.focus === 'view-0' &&
        r.pane === 'pane-0' && r.seq === seq + 1,
        'top open mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  const viewId = r.view_id
  let proc = r.processes

  check(proc && proc.kind === 'processes' && proc.available === true,
        'top processes payload unavailable')
  check(proc.summary.state === 'ok' && proc.summary.stale === false &&
        proc.summary.error === '' && proc.summary.sampled_at === 0 &&
        proc.summary.sample === 0 && proc.summary.interval_ms === 1000,
        'fixture summary clock/state mismatch: ' +
        JSON.stringify(proc.summary).slice(0, 300))
  check(JSON.stringify(proc.summary.loadavg) ===
        JSON.stringify([ 0.25, 0.5, 0.75 ]), 'fixture loadavg mismatch')
  check(proc.summary.uptime_seconds === 100.5, 'fixture uptime mismatch')
  check(proc.summary.tasks.total === 3 && proc.summary.tasks.running === 1 &&
        proc.summary.tasks.sleeping === 2, 'fixture tasks mismatch')
  check(proc.summary.scan.pids_seen === 3 && proc.summary.scan.rows_kept === 3 &&
        proc.summary.scan.skipped_denied === 0 &&
        proc.summary.scan.skipped_missing === 0 &&
        proc.summary.scan.skipped_malformed === 0 &&
        proc.summary.scan.truncated === false, 'fixture scan mismatch')
  check(proc.summary.user_hz === 100 && proc.summary.page_size_bytes > 0,
        'fixture unit metadata mismatch')
  check(proc.columns.map(c => c.key).join(',') ===
        'pid,user,pr,ni,virt_bytes,rss_bytes,shr_bytes,state,cpu_pct,mem_pct,time,comm,profile,context,kind,ref',
        'columns mismatch')
  check(proc.command_mode === 'full', 'default command_mode must be full')
  check(proc.row_count === 3 && proc.filtered_count === 3 && proc.rows.length === 3 &&
        proc.row_start === 0, 'fixture row counts mismatch')
  check(JSON.stringify(proc.rows.map(x => x.id)) ===
        JSON.stringify([ '1:100', '1001:500', '1002:600' ]),
        'fixture row order mismatch')
  const pageSize = proc.summary.page_size_bytes
  const byId = processRowsById(proc)

  check(byId[ '1:100' ].comm === 'init' && byId[ '1:100' ].ppid === 0 &&
        byId[ '1:100' ].threads === 1 &&
        byId[ '1:100' ].rss_bytes === 1 * pageSize &&
        byId[ '1:100' ].cpu_pct_ready === false, 'fixture pid1 row mismatch')
  check(byId[ '1001:500' ].comm === 'proc one' &&
        byId[ '1001:500' ].ppid === 1 && byId[ '1001:500' ].threads === 2 &&
        byId[ '1001:500' ].rss_bytes === 256 * pageSize &&
        byId[ '1001:500' ].cpu_pct_ready === false, 'fixture pid1001 row mismatch')
  check(byId[ '1002:600' ].comm === 'worker' && byId[ '1002:600' ].state === 'R' &&
        byId[ '1002:600' ].rss_bytes === 128 * pageSize, 'fixture pid1002 row mismatch')
  for (const row of proc.rows) {
    check(Object.prototype.hasOwnProperty.call(row, 'cmdline') === true &&
          typeof row.cmdline === 'string' &&
          row.cmdline.includes('--password=[redacted]') &&
          !row.cmdline.includes(procSecret) && !row.cmdline.includes('cmdline-decoy') &&
          Object.prototype.hasOwnProperty.call(row, 'environ') === false,
          'process row must expose only bounded/redacted cmdline, never environ')
    check(Object.prototype.hasOwnProperty.call(row, 'cmdline_truncated') === true,
          'process row must include cmdline_truncated')
    check(row.trich && row.trich.kind === 'other', 'unknown process row must fall back to other')
  }
  check(proc.revision === 1 && proc.sort.key === 'cpu_pct' &&
        proc.sort.direction === 'desc' && proc.filter === '',
        'default sort/filter mismatch')
  const sv = r.view.views.find(v => v.kind === 'processes')

  check(sv && sv.id === viewId && sv.surface === 'top' && sv.title === 'top' &&
        sv.editable === false && sv.line_count === 3 &&
        sv.rows.length === proc.rows.length &&
        sv.rows.map(x => x.id).join(',') === proc.rows.map(x => x.id).join(',') &&
        JSON.stringify(sv.processes) === JSON.stringify(proc),
        'processes SurfaceView entry mismatch')
  check(!Object.prototype.hasOwnProperty.call(sv, 'lines') ||
        (Array.isArray(sv.lines) && sv.lines.length === 0),
        'processes view exposed lines')

  r = await step({ op: 'top', open_in: 'current' }, 'top current reuse')
  check(r.ok === true && r.action === 'top' && r.created === false &&
        r.view_id === viewId && r.focus === viewId && r.seq === seq + 1,
        'top current reuse mismatch')
  seq = r.seq

  r = await step({ op: 'top', open_in: 'split', orientation: 'horizontal' },
                 'top split horizontal')
  check(r.ok === true && r.created === false && r.view_id === viewId &&
        typeof r.pane === 'string' && r.pane !== 'pane-0' && r.seq === seq + 1,
        'top split mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'sort', key: 'comm',
                   direction: 'asc' }, 'sort comm asc')
  check(r.ok === true && r.action === 'sort' && r.changed === true &&
        r.sort.key === 'comm' && r.sort.direction === 'asc' && r.seq === seq + 1,
        'sort comm asc mismatch')
  seq = r.seq
  proc = r.view.views.find(v => v.kind === 'processes').processes
  check(proc.rows.map(x => x.comm).join(',') === 'init,proc one,worker',
        'sort comm asc order mismatch')

  r = await step({ op: 'processes', action: 'sort', key: 'comm', toggle: true },
                 'sort comm toggle')
  check(r.ok === true && r.sort.direction === 'desc' && r.seq === seq + 1,
        'sort toggle mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'filter', value: 'PROC' },
                 'filter PROC')
  check(r.ok === true && r.action === 'filter' && r.changed === true &&
        r.filter === 'PROC' && r.seq === seq + 1, 'filter mismatch')
  seq = r.seq
  proc = r.view.views.find(v => v.kind === 'processes').processes
  check(proc.row_count === 1 && proc.filtered_count === 1 &&
        proc.rows.length === 1 && proc.rows[ 0 ].id === '1001:500' &&
        proc.summary.tasks.total === 3, 'filter result mismatch')

  r = await step({ op: 'processes', action: 'filter', value: 'zzz' },
                 'filter empty result')
  check(r.ok === true && r.seq === seq + 1, 'filter zzz mismatch')
  seq = r.seq
  proc = r.view.views.find(v => v.kind === 'processes').processes
  check(proc.row_count === 0 && proc.rows.length === 0 &&
        proc.selection === null, 'empty filter result mismatch')

  r = await step({ op: 'processes', action: 'clear-filter' }, 'clear-filter')
  check(r.ok === true && r.changed === true && r.filter === '' &&
        r.seq === seq + 1, 'clear-filter mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'clear-filter' },
                 'clear-filter no-op')
  check(r.ok === true && r.changed === false && r.no_mutation === true &&
        r.seq === seq, 'clear-filter no-op mismatch')

  r = await step({ op: 'processes', action: 'sort', key: 'pid',
                   direction: 'asc' }, 'sort pid asc')
  check(r.ok === true && r.sort.key === 'pid' && r.sort.direction === 'asc' &&
        r.seq === seq + 1, 'sort pid asc mismatch')
  seq = r.seq
  proc = r.view.views.find(v => v.kind === 'processes').processes
  check(proc.rows.map(x => x.id).join(',') === '1:100,1001:500,1002:600',
        'sort pid asc order mismatch')

  r = await step({ op: 'processes', action: 'move', index: 2 }, 'move index')
  check(r.ok === true && r.action === 'move' && r.row === 2 &&
        r.row_id === '1002:600' && r.seq === seq + 1, 'move index mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'move', delta: -1 },
                 'move delta -1')
  check(r.ok === true && r.row === 1 && r.row_id === '1001:500' &&
        r.seq === seq + 1, 'move delta mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'select', row_id: '1:100' },
                 'select row_id')
  check(r.ok === true && r.action === 'select' && r.row === 0 &&
        r.row_id === '1:100' && r.seq === seq + 1, 'select row_id mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'move', to: 'bottom' },
                 'move bottom')
  check(r.ok === true && r.row === 2 && r.row_id === '1002:600' &&
        r.seq === seq + 1, 'move bottom mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'select', row: 1 },
                 'select row 1')
  check(r.ok === true && r.row === 1 && r.row_id === '1001:500' &&
        r.seq === seq + 1, 'select row mismatch')
  seq = r.seq

  // 127 per-pane modeline: pane rows 11 leave content_rows 10; the processes
  // summary/header occupies 8 rows (3 + 2 per-CPU + 2 mem + 1 column header)
  // leaving 2 table rows for 3 processes, so the bottom clamp is y=1.
  r = await step({ op: 'processes', action: 'scroll', y: 50 }, 'scroll y clamp')
  check(r.ok === true && r.action === 'scroll' && r.scroll.y === 1 &&
        typeof r.pane === 'string' && r.seq === seq + 1, 'scroll y mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'scroll', dy: 10 },
                 'scroll dy clamp')
  check(r.ok === true && r.scroll.y === 1 && r.seq === seq + 1,
        'scroll dy mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'refresh' }, 'refresh read-only')
  check(r.ok === true && r.action === 'refresh' && r.sample === 1 &&
        r.sampled_at === 0 && r.seq === seq, 'manual refresh mismatch')
  const revBeforeTick = r.revision

  r = await step({ op: 'processes', action: 'tick' }, 'tick read-only')
  check(r.ok === true && r.action === 'tick' && r.sample === 2 &&
        r.sampled_at === 1000 && r.seq === seq &&
        r.revision === revBeforeTick + 1, 'manual tick mismatch')
  proc = r.view.views.find(v => v.kind === 'processes').processes
  check(proc.summary.sample === 2 && proc.summary.sampled_at === 1000 &&
        proc.summary.state === 'ok', 'tick summary mismatch')

  r = await step({ op: 'view' }, 'view with processes')
  check(r.ok === true && r.seq === seq &&
        r.view.views.some(v => v.kind === 'processes' &&
                               v.processes.available === true),
        'view processes entry mismatch')

  r = await step({ op: 'state' }, 'canonical state')
  check(r.ok === true && r.seq === seq && typeof r.state === 'string' &&
        typeof r.frame === 'string', 'state mismatch')
  const canonical = r.state + r.frame

  check(canonical.includes('1001:500') === false &&
        canonical.includes('proc one') === false,
        'canonical state/frame leaked process data')

  r = await step({ op: 'processes', action: 'close' }, 'processes close')
  check(r.ok === true && r.action === 'close' && r.closed_view_id === viewId &&
        typeof r.fallback_view === 'string' && r.seq === seq + 1,
        'processes close mismatch')
  seq = r.seq

  r = await step({ op: 'view' }, 'view after close')
  check(r.ok === true && r.seq === seq &&
        r.view.views.some(v => v.kind === 'processes') === false,
        'processes view still present after close')

  const exit = await cli.endInput()

  check(exit.code === 0, 'top/processes success exit want 0 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected top/processes CLI stderr: ' + exit.stderr)
  const transcriptText = cli.lines.map(l => JSON.stringify(l)).join('\n')

  assertNoProcessSecrets(transcriptText, 'top/processes success transcript')
  assertNoProcessSecrets(exit.stderr, 'top/processes success stderr')
  check(readFile(work, 'a.txt') === 'alpha\n', 'top/processes changed workspace')

  showTranscript('top/processes fixture procfs (manual tick)', steps)
  return nowMs() - started
}

async function scenarioTopProcessesErrors(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'top-errors-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')

  const cli = new InteractiveCli(baseArgs(work, 'ses_073_top_err', 'ctx-073-top-err',
    [ '--proc-root', procFixturePath, '--proc-tick-ms', '1000',
      '--proc-manual-tick' ]))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.seq === 0, 'errors hello mismatch')

  for (const [ label, cmd ] of [
    [ 'processes missing action', { op: 'processes' }],
    [ 'processes bad action type', { op: 'processes', action: 5 }],
    [ 'processes unknown action (no 063 signal ops)',
      { op: 'processes', action: 'signal' } ],
    [ 'processes unknown field',
      { op: 'processes', action: 'sort', key: 'pid',
        bogus: 'SECRET_FIELD_073' } ],
    [ 'processes sort missing key', { op: 'processes', action: 'sort' }],
    [ 'processes filter wrong type',
      { op: 'processes', action: 'filter', value: [ 'x' ] } ],
    [ 'processes sort wrong direction type',
      { op: 'processes', action: 'sort', key: 'pid', direction: 5 } ],
    [ 'processes sort wrong toggle type',
      { op: 'processes', action: 'sort', key: 'pid', toggle: 'yes' } ],
    [ 'processes move wrong delta type',
      { op: 'processes', action: 'move', delta: '1' } ],
    [ 'processes move negative index',
      { op: 'processes', action: 'move', index: -1 } ],
    [ 'processes select negative row',
      { op: 'processes', action: 'select', row: -1 } ],
    [ 'processes scroll negative y',
      { op: 'processes', action: 'scroll', y: -1 } ],
    [ 'processes cmdline field rejected',
      { op: 'processes', action: 'filter', value: 'x',
        cmdline: '--password=' + procSecret } ],
    [ 'processes environ field rejected',
      { op: 'processes', action: 'sort', key: 'pid', environ: procSecret } ],
    [ 'top missing open_in type', { op: 'top', open_in: 5 } ],
    [ 'top split unknown field', { op: 'top', split: true } ],
    [ 'top secret unknown field', { op: 'top', secret: procSecret } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok === false && r.type === 'cli_error' &&
          r.code === 'cli_invalid_command' && r.seq === 0,
          label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
    check(JSON.stringify(r).includes(procSecret) === false &&
          JSON.stringify(r).includes('SECRET_FIELD_073') === false,
          label + ' echoed command field value')
  }

  r = await step({ op: 'view' }, 'view after CLI errors')
  check(r.ok === true && r.seq === 0 &&
        r.view.views.some(v => v.kind === 'processes') === false,
        'CLI errors mutated processes view')

  r = await step({ op: 'top' }, 'top open for service errors')
  check(r.ok === true && r.created === true && r.seq === 1,
        'top open for errors mismatch')
  let seq = r.seq

  r = await step({ op: 'top', open_in: 'bogus' }, 'top invalid open_in')
  check(r.ok === false && r.code === 'invalid_request' &&
        r.no_mutation === true && r.seq === seq, 'top invalid open_in mismatch')

  r = await step({ op: 'processes', action: 'sort', key: 'bogus' },
                 'sort invalid key')
  check(r.ok === false && r.code === 'invalid_request' &&
        r.no_mutation === true && r.seq === seq, 'sort invalid key mismatch')

  r = await step({ op: 'processes', action: 'sort', key: 'pid',
                   direction: 'sideways' }, 'sort invalid direction')
  check(r.ok === false && r.code === 'invalid_request' && r.seq === seq,
        'sort invalid direction mismatch')

  r = await step({ op: 'processes', action: 'filter', value: 'bad\u0001val' },
                 'filter control byte')
  check(r.ok === false && r.code === 'invalid_request' &&
        r.no_mutation === true && r.seq === seq, 'filter control mismatch')

  r = await step({ op: 'processes', action: 'filter', value: 'a'.repeat(129) },
                 'filter over 128 bytes')
  check(r.ok === false && r.code === 'invalid_request' && r.seq === seq,
        'filter over cap mismatch')

  r = await step({ op: 'processes', action: 'move', row_id: '9999:1' },
                 'move unknown row_id')
  check(r.ok === false && r.code === 'row_not_found' &&
        r.no_mutation === true && r.seq === seq, 'move row_not_found mismatch')

  r = await step({ op: 'processes', action: 'select', view: 'view-999',
                   row_id: '1:100' }, 'processes unknown view')
  check(r.ok === false && r.code === 'view_not_found' &&
        r.no_mutation === true && r.seq === seq, 'processes view_not_found mismatch')

  r = await step({ op: 'raw', request: { op: 'processes', action: 'signal',
                                         pid: 1, base_seq: seq } },
                 'raw processes signal deferred')
  // Todo 063 owner policy: destructive requests are never implemented; a
  // connection without the host-window process-actions capability is denied
  // with a structured no-mutation capability error (agent-cli is not a host
  // window). Authorized host callers get structured unsupported.
  check(r.ok === false &&
        (r.code === 'capability_denied' || r.code === 'unsupported') &&
        r.no_mutation === true && r.seq === seq,
        'destructive signal action must be structured denied/unsupported')

  // Simulated window mutation bumps seq without advancing the CLI's tracked
  // seq (raw track:false). Read-only refresh/tick must still succeed with no
  // base_seq; the next mutating sort must conflict without mutation.
  r = await step({ op: 'raw', request: { op: 'top', base_seq: seq,
                                         source: 'window', actor: 'window' } },
                 'raw window top mutation')
  check(r.ok === true && r.seq === seq + 1, 'raw window top mismatch')
  const currentSeq = r.seq

  r = await step({ op: 'processes', action: 'refresh', base_seq: seq },
                 'refresh ignores stale base_seq')
  check(r.ok === true && r.action === 'refresh' && r.seq === currentSeq,
        'refresh must not send base_seq: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'processes', action: 'tick', base_seq: seq },
                 'tick ignores stale base_seq')
  check(r.ok === true && r.action === 'tick' && r.seq === currentSeq &&
        r.sample >= 1, 'tick must not send base_seq: ' +
        JSON.stringify(r).slice(0, 300))

  // Another window mutation leaves the CLI's tracked seq stale for the next
  // mutating sort (raw track:false does not advance it).
  r = await step({ op: 'raw', request: { op: 'top', base_seq: currentSeq,
                                         source: 'window', actor: 'window' } },
                 'raw window top mutation 2')
  check(r.ok === true && r.seq === currentSeq + 1,
        'raw window top 2 mismatch')
  const staleSeq = currentSeq
  const latestSeq = r.seq

  r = await step({ op: 'processes', action: 'sort', key: 'pid' },
                 'stale mutating sort conflict')
  check(r.ok === false && r.code === 'conflict' && r.base_seq === staleSeq &&
        r.current_seq === latestSeq && r.seq === latestSeq &&
        r.view != null, 'stale sort conflict mismatch: ' +
        JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'view' }, 're-read view after conflict')
  check(r.ok === true && r.seq === latestSeq, 'view re-read mismatch')
  seq = latestSeq

  r = await step({ op: 'processes', action: 'sort', key: 'pid' },
                 'retry sort after conflict')
  check(r.ok === true && r.action === 'sort' && r.sort.key === 'pid' &&
        r.seq === seq + 1, 'retry sort mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'close' }, 'close processes')
  check(r.ok === true && r.action === 'close' && r.seq === seq + 1,
        'close processes mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'sort', key: 'pid' },
                 'processes required after close')
  check(r.ok === false && r.code === 'processes_required' &&
        r.no_mutation === true && r.seq === seq,
        'processes_required mismatch')

  const exit = await cli.endInput()

  check(exit.code === 4, 'top/processes errors exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected top/processes errors stderr: ' + exit.stderr)
  const transcriptText = cli.lines.map(l => JSON.stringify(l)).join('\n')

  assertNoProcessSecrets(transcriptText, 'top/processes errors transcript')
  assertNoProcessSecrets(exit.stderr, 'top/processes errors stderr')
  check(readFile(work, 'a.txt') === 'alpha\n', 'top/processes errors changed workspace')

  showTranscript('top/processes CLI/service errors and stale conflict', steps)
  return nowMs() - started
}

async function scenarioTopProcessesVisibility(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'top-visibility-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')

  // Read-only role is always denied process data/ops.
  {
    const cli = new InteractiveCli(baseArgs(work, 'ses_073_top_ro',
      'ctx-073-top-ro', [ '--role', 'read-only', '--proc-root', procFixturePath,
                          '--proc-tick-ms', '1000', '--proc-manual-tick' ]))
    const steps = []

    async function step(cmd, label) {
      const res = await cli.send(cmd, label)

      steps.push({ cmd, res })
      return res
    }

    let r = await step({ op: 'hello' }, 'read-only hello')

    check(r.ok === true && r.context.role === 'read-only' &&
          r.processes_access && r.processes_access.mode === 'host' &&
          r.processes_access.granted === false,
          'read-only processes grant mismatch')
    check(!r.negotiated_capabilities ||
          r.negotiated_capabilities.includes('processes') === false,
          'read-only negotiated processes capability')
    for (const [ label, cmd ] of [
      [ 'read-only top denied', { op: 'top' } ],
      [ 'read-only processes sort denied',
        { op: 'processes', action: 'sort', key: 'pid' } ],
      [ 'read-only processes refresh denied',
        { op: 'processes', action: 'refresh' } ],
    ]) {
      r = await step(cmd, label)
      check(r.ok === false && r.type === 'response' &&
            r.code === 'capability_denied' && r.role === 'read-only' &&
            (r.op === 'top' || r.op === 'processes') && r.seq === 0,
            label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    r = await step({ op: 'view' }, 'read-only view')
    check(r.ok === true && r.seq === 0 &&
          r.view.views.some(v => v.kind === 'processes') === false,
          'read-only denial created processes view')
    const exit = await cli.endInput()

    check(exit.code === 3, 'read-only top exit want 3 got ' + exit.code +
          ' stderr=' + exit.stderr)
    check(exit.stderr === '', 'unexpected read-only top stderr: ' + exit.stderr)
    const text = cli.lines.map(l => JSON.stringify(l)).join('\n')

    assertNoProcessSecrets(text, 'read-only top transcript')
    showTranscript('top/processes read-only role denials', steps)
  }

  // --processes-access=off: capability denied with mode off, no sampler/view.
  {
    const cli = new InteractiveCli(baseArgs(work, 'ses_073_top_off',
      'ctx-073-top-off', [ '--processes-access', 'off', '--proc-root',
                           procFixturePath, '--proc-tick-ms', '1000',
                           '--proc-manual-tick' ]))
    const steps = []

    async function step(cmd, label) {
      const res = await cli.send(cmd, label)

      steps.push({ cmd, res })
      return res
    }

    let r = await step({ op: 'hello' }, 'off hello')

    check(r.ok === true && r.processes_access &&
          r.processes_access.mode === 'off' &&
          r.processes_access.granted === false,
          'off mode grant mismatch')
    for (const [ label, cmd ] of [
      [ 'off top denied', { op: 'top' } ],
      [ 'off processes sort denied',
        { op: 'processes', action: 'sort', key: 'pid' } ],
    ]) {
      r = await step(cmd, label)
      check(r.ok === false && r.type === 'response' &&
            r.code === 'capability_denied' && r.capability === 'processes' &&
            r.mode === 'off' && r.no_mutation === true && r.seq === 0,
            label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    const exit = await cli.endInput()

    check(exit.code === 3, 'off mode exit want 3 got ' + exit.code +
          ' stderr=' + exit.stderr)
    check(exit.stderr === '', 'unexpected off mode stderr: ' + exit.stderr)
    const text = cli.lines.map(l => JSON.stringify(l)).join('\n')

    assertNoProcessSecrets(text, 'off mode transcript')
    showTranscript('top/processes --processes-access=off denials', steps)
  }

  return nowMs() - started
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-semantic-demo-'))

  try {
    const t1 = await scenarioSemanticSuccess(tempRoot)
    const t2 = await scenarioSemanticErrors(tempRoot)
    const t3 = await scenarioCodeRow(tempRoot)
    const t4 = await scenarioLayoutBulkMarks(tempRoot)
    const t5 = await scenarioDirBulkMarks(tempRoot)
    const t6 = await scenarioCodeMounts(tempRoot)
    const t7 = await scenarioReadOnly(tempRoot)
    const t8 = await scenarioTopProcesses(tempRoot)
    const t9 = await scenarioTopProcessesErrors(tempRoot)
    const t10 = await scenarioTopProcessesVisibility(tempRoot)

    console.log('')
    console.log('agent-cli semantic demo: PASS')
    console.log('timing: semantic=' + t1 + 'ms errors-conflict=' + t2 +
                'ms code-row=' + t3 + 'ms layout=' + t4 +
                'ms bulk-marks=' + t5 + 'ms code-mounts=' + t6 +
                'ms read-only=' + t7 + 'ms top=' + t8 +
                'ms top-errors=' + t9 + 'ms top-visibility=' + t10 + 'ms')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('agent-cli semantic demo: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
