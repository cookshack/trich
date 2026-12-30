#!/usr/bin/env node

// M6-T7 restore state completeness check.
// Covers additive attention cursor persistence/fallback, restored pane scroll
// clamping, listing filter/marks/worktree validation and pruning, empty
// question fields [] roundtrip, sanitized permission metadata roundtrip,
// explicit attention-focused row selection persistence across restore/reattach,
// malformed/escape rejection, no secret/token leaks, and unchanged canonical
// .state/.frame. Stdlib Node only; accepts the service binary path.

import { spawn, spawnSync } from './test-spawn.mjs'
import { deepStrictEqual } from 'node:assert/strict'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] ||
  Path.join(logicDir, '.build', 'trich-service'))
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const contextId = 'ctx-restore-state'

const SAFE_METADATA = { path: 'alpha.go', line: 3, label: 'Edit alpha' }
const FIXTURE_EVENTS = [
  { type: 'session.created', data: { sessionID: 'ses_main', title: 'Restore State Main', agent: 'build' } },
  {
    type: 'permission.asked',
    data: {
      id: 'perm_1', sessionID: 'ses_main', action: 'edit',
      resources: [ 'alpha.go' ],
      metadata: {
        path: 'alpha.go', line: 3, label: 'Edit alpha',
        callID: 'call_meta',
        token: 'SECRET_PERM_TOKEN', secret: 'SECRET_PERM_VALUE',
        password: 'SECRET_PASS',
        url: 'https://user:SECRET_URL_PASS@example.invalid/x',
      },
    },
  },
  {
    type: 'permission.asked',
    data: {
      id: 'perm_2', sessionID: 'ses_main', action: 'bash',
      resources: [ 'go test ./...' ], metadata: { callID: 'call_bash' },
    },
  },
  {
    type: 'permission.asked',
    data: {
      id: 'perm_3', sessionID: 'ses_main', action: 'write',
      resources: [ 'beta.txt' ],
    },
  },
  {
    type: 'form.created',
    data: {
      sessionID: 'ses_main',
      form: { id: 'form_empty', title: 'Empty form', fields: [] },
    },
  },
  {
    type: 'form.created',
    data: {
      sessionID: 'ses_main',
      form: {
        id: 'form_full', title: 'Choose scope',
        fields: [ {
          key: 'scope', title: 'Scope', description: 'Which?', type: 'select',
          options: [ { value: 'all', label: 'All' } ],
        } ],
      },
    },
  },
]

const SECRET_VALUES = [
  'SECRET_PERM_TOKEN', 'SECRET_PERM_VALUE', 'SECRET_PASS', 'SECRET_URL_PASS',
  'LOAD_SECRET_TOKEN', 'LOAD_SECRET_VAL', 'LOAD_SECRET_PASS',
  'LOAD_SECRET_URL', 'LOAD_SECRET_NESTED',
]

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function expectEqual(actual, expected, label) {
  try {
    deepStrictEqual(actual, expected)
  }
  catch (err) {
    fail(label + ': ' + err.message)
  }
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

function clone(v) {
  return JSON.parse(JSON.stringify(v))
}

class ServiceProc {
  constructor(args, label) {
    this.label = label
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
    if (this.exitInfo)
      return this.exitInfo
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
    this.waiters = []
    this.buffer = ''
    this.allRaw = ''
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
      this.allRaw += chunk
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
    this.socket.on('close', () => {
      this.closed = true
      this.wake()
    })
    this.closePromise = new Promise(resolve => {
      this.socket.on('close', resolve)
    })
  }

  async connect() {
    await this.connectPromise
    return this
  }

  wake() {
    for (const w of this.waiters.slice()) {
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(this.waiters.indexOf(w), 1)
        clearTimeout(w.timer)
        w.resolve(line)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(this.waiters.indexOf(w), 1)
        clearTimeout(w.timer)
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
      const w = { pred, rejectFatal: true, resolve, reject }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc))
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
      'response id=' + obj.id, timeoutMs)
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

async function connectHello(socketPath, token) {
  const client = new SocketClient(socketPath)

  await client.connect()
  const hello = await client.request({
    v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role: 'command', token,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  let counter = 0

  const rq = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await client.request({ v: 1, id, op, ...fields })
  }
  return { client, rq, hello }
}

async function startService(opts) {
  const runtimeDir = opts.runtimeDir
  const socketPath = Path.join(runtimeDir, 'context.sock')
  const tokenPath = Path.join(runtimeDir, 'token')

  Fs.mkdirSync(runtimeDir, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtimeDir, 0o700)
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtimeDir,
    '--work', opts.work,
    '--context-id', opts.contextId || contextId,
    '--role', 'command',
    '--subscribe-queue', '16', '--response-queue', '64',
    '--dir-watch-interval', '0',
    '--opencode-fixture', opts.fixture,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  const svc = new ServiceProc(args, opts.label || 'ctx')

  try {
    await waitUntil(() => {
      if (svc.exitInfo)
        fail('service exited early code=' + svc.exitInfo.code +
          ' stderr=' + svc.stderr.trim())
      return Fs.existsSync(socketPath) && Fs.existsSync(tokenPath)
    }, opts.label + ' socket/token', 5000, 5)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw err
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  const hello = await connectHello(socketPath, token)

  return {
    svc, client: hello.client, rq: hello.rq, hello: hello.hello,
    token, socketPath, tokenPath, runtimeDir,
  }
}

async function stopService(handle, label, secrets) {
  const q = await handle.rq('quit')

  check(q.ok === true && q.quitting === true, label + ' quit failed: ' +
    JSON.stringify(q).slice(0, 200))
  const exit = await handle.svc.waitExit()

  check(exit.code === 0, label + ' exit want 0 got ' + JSON.stringify(exit) +
    ' stderr=' + handle.svc.stderr.trim())
  check(!Fs.existsSync(handle.socketPath) && !Fs.existsSync(handle.tokenPath),
    label + ' socket/token not cleaned on quit')
  for (const secret of secrets) {
    check(!handle.svc.stderr.includes(secret) && !handle.svc.stdout.includes(secret),
      label + ' log leaked secret/token')
  }
  await handle.client.close()
}

async function killService(handle) {
  if (!handle)
    return
  try { await handle.client.close() } catch {}
  if (handle.svc.exitInfo == null) {
    handle.svc.kill('SIGKILL')
    await handle.svc.waitExit().catch(() => {})
  }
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

function findSessionView(view, sessionId) {
  return view.views.find(v => v.kind === 'external-stream' &&
    v.external && v.external.session_id === sessionId)
}

function findEditableView(view, name) {
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
    v.buffer.name === name)
}

function findListingView(view) {
  return view.views.find(v => v.kind === 'listing' && v.listing &&
    v.listing.marks && v.listing.marks.length > 0) ||
    view.views.find(v => v.kind === 'listing')
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  let alpha = ''

  for (let i = 1; i <= 60; i++)
    alpha += 'line-' + i + '\n'
  Fs.writeFileSync(Path.join(work, 'alpha.go'), alpha, 'utf8')
  Fs.writeFileSync(Path.join(work, 'beta.txt'), 'beta\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'notes\n', 'utf8')
}

function snapshotTree(root) {
  const out = {}

  function walk(rel) {
    const dir = rel ? Path.join(root, rel) : root

    for (const name of Fs.readdirSync(dir).sort()) {
      const relPath = rel ? rel + '/' + name : name
      const full = Path.join(root, relPath)
      const st = Fs.lstatSync(full)

      if (st.isDirectory()) {
        out[ relPath ] = { kind: 'dir' }
        walk(relPath)
      }
      else if (st.isSymbolicLink()) {
        out[ relPath ] = { kind: 'symlink', target: Fs.readlinkSync(full) }
      }
      else {
        out[ relPath ] = { kind: 'file', content: Fs.readFileSync(full, 'utf8') }
      }
    }
  }
  walk('')
  return out
}

function assertNoSecrets(text, secrets, label) {
  for (const secret of secrets) {
    if (!secret)
      continue
    check(!text.includes(secret), label + ' leaked secret/token')
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-restore-state-'))
  const root = Path.join(tempRoot, 'main')
  const work = Path.join(root, 'work')
  const outside = Path.join(root, 'outside')
  const saveRuntime = Path.join(root, 'runtime-save')
  const restorePath = Path.join(root, 'restore.json')
  const fixture = Path.join(root, 'fixture.events.jsonl')
  const secrets = [ ...SECRET_VALUES ]
  let handles = []

  try {
    writeWork(work)
    Fs.mkdirSync(outside, { recursive: true })
    Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-STATE-SECRET\n', 'utf8')
    Fs.symlinkSync(outside, Path.join(work, 'escape-link'))
    Fs.writeFileSync(fixture, FIXTURE_EVENTS.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')

    // -----------------------------------------------------------------------
    // Build/save state: attention cursor, pane scroll, listing filter/marks,
    // empty question fields, sanitized permission metadata.
    const saveSvc = await startService({
      runtimeDir: saveRuntime, work, fixture, restoreFile: restorePath,
      label: 'save',
    })

    handles.push(saveSvc)
    secrets.push(saveSvc.token)
    let seq = saveSvc.hello.seq
    const req = async (op, fields = {}) => {
      const r = await saveSvc.rq(op, { ...fields, base_seq: seq })

      if (r.ok !== true)
        fail('setup ' + op + ' failed: ' + JSON.stringify(r).slice(0, 500))
      if (r.seq !== undefined)
        seq = r.seq
      return r
    }

    let r = await saveSvc.rq('view')
    const initialView = r.view
    const ext0 = findSessionView(initialView, 'ses_main')
    const extViewId = ext0.id

    check(ext0.id === 'view-1' && ext0.external.reattach === undefined,
      'fixture external view mismatch: ' + JSON.stringify(ext0).slice(0, 300))
    expectEqual(ext0.external.permissions.map(p => p.id),
      [ 'perm_1', 'perm_2', 'perm_3' ], 'live permission order')
    expectEqual(ext0.external.questions.map(q => q.id),
      [ 'form_empty', 'form_full' ], 'live question order')
    expectEqual(ext0.external.questions[ 0 ].fields, [], 'live empty fields []')

    r = await req('attention', { action: 'list' })
    check(r.ok === true && r.total === 5 &&
      r.attention.map(a => a.id).join(',') === 'perm_1,perm_2,perm_3,form_empty,form_full',
      'attention list mismatch: ' + JSON.stringify(r).slice(0, 400))

    r = await req('attention', { action: 'focus', index: 2 })
    check(r.ok === true && r.index === 2 && r.attention.id === 'perm_3' &&
      r.view_id === extViewId,
      'attention focus setup failed: ' + JSON.stringify(r).slice(0, 400))

    r = await req('open-file', { base: 'workspace', path: 'alpha.go', line: 1, col: 1 })
    const editableId = r.view_id

    check(typeof editableId === 'string', 'editable view id missing')
    r = await req('open-dir', { base: 'workspace', path: '.' })
    const dirViewId = r.view_id

    check(typeof dirViewId === 'string', 'listing view id missing')
    for (const path of [ 'notes.txt', 'alpha.go', 'beta.txt' ]) {
      r = await req('dir', { action: 'mark', path })
      check(r.ok === true, 'mark ' + path + ' failed')
    }
    r = await req('dir', { action: 'filter', value: 'x'.repeat(300) })
    const liveListing = findListingView(r.view).listing

    check(liveListing.filter.length === 256 &&
      liveListing.marks.join(',') === 'alpha.go,beta.txt,notes.txt',
      'live listing filter/marks mismatch: ' + JSON.stringify(liveListing))
    r = await req('focus', { path: 'alpha.go' })
    r = await req('view-scroll', { view: editableId, y: 10 })
    check(r.ok === true && r.scroll.y === 10, 'setup view-scroll failed: ' +
      JSON.stringify(r).slice(0, 300))

    const stateBeforeRes = await saveSvc.rq('state')
    const stateBefore = {
      state: stateBeforeRes.state, frame: stateBeforeRes.frame,
    }

    checkContract(root, stateBefore.state, stateBefore.frame, 'baseline')
    const saveRes = await saveSvc.rq('restore-save')

    check(saveRes.ok === true && saveRes.restore_file === restorePath &&
      saveRes.version === 1 && saveRes.schema === 'trich-restore' &&
      saveRes.seq === seq,
      'restore-save failed: ' + JSON.stringify(saveRes).slice(0, 300))

    const savedBytes = Fs.readFileSync(restorePath)
    const savedText = savedBytes.toString('utf8')
    const saved = JSON.parse(savedText)

    check((Fs.statSync(restorePath).mode & 0o777) === 0o600,
      'restore file mode want 0600')
    assertNoSecrets(savedText, secrets, 'saved restore file')
    check(!savedText.includes('"token"') && !savedText.includes('"secret"') &&
      !savedText.includes('"password"') && !savedText.includes('"callID"'),
      'saved restore file contains sensitive metadata keys')
    check(saved.schema === 'trich-restore' && saved.version === 1 &&
      saved.context_id === contextId && saved.attention_index === 2 &&
      saved.attention_id === 'view-1|permission:perm_3',
      'saved attention cursor/schema mismatch: ' + JSON.stringify({
        schema: saved.schema, version: saved.version,
        ai: saved.attention_index, aid: saved.attention_id,
      }))
    const savedExt = saved.views.find(v => v.id === extViewId)

    check(savedExt && savedExt.external, 'saved external view missing')
    expectEqual(savedExt.external.permissions, [
      {
        id: 'perm_1', action: 'edit', resources: [ 'alpha.go' ],
        call_id: 'call_meta', metadata: SAFE_METADATA,
      },
      {
        id: 'perm_2', action: 'bash', resources: [ 'go test ./...' ],
        call_id: 'call_bash',
      },
      { id: 'perm_3', action: 'write', resources: [ 'beta.txt' ] },
    ], 'saved sanitized permissions metadata')
    expectEqual(savedExt.external.questions[ 0 ].fields, [],
      'saved empty question fields []')
    check(JSON.stringify(savedExt.external.questions[ 0 ].fields) === '[]',
      'saved empty question fields serialised as null')
    check(savedExt.external.questions[ 1 ].fields.length === 1 &&
      savedExt.external.questions[ 1 ].fields[ 0 ].key === 'scope',
      'saved non-empty question fields mismatch')
    const savedListing = saved.views.find(v => v.kind === 'listing' &&
      v.listing && v.listing.marks && v.listing.marks.includes('alpha.go')).listing

    check(savedListing.filter === 'x'.repeat(256) &&
      savedListing.marks.join(',') === 'alpha.go,beta.txt,notes.txt',
      'saved listing filter/marks mismatch: ' + JSON.stringify(savedListing))
    check(savedListing.worktree_id === 'workspace-0',
      'saved listing worktree mismatch')
    const savedPane = saved.layout.root

    check(savedPane.kind === 'pane' && savedPane.scroll.y === 10,
      'saved pane scroll mismatch: ' + JSON.stringify(savedPane.scroll))

    const saveRes2 = await saveSvc.rq('restore-save')

    check(saveRes2.ok === true &&
      Buffer.compare(savedBytes, Fs.readFileSync(restorePath)) === 0,
      'restore file not deterministic across back-to-back saves')
    await stopService(saveSvc, 'save', secrets)
    handles = handles.filter(h => h !== saveSvc)
    checkContract(root, stateBefore.state, stateBefore.frame, 'baseline-final')

    // Expected clamped scroll for the alpha.go pane in the restored layout.
    const expectedLines = Fs.readFileSync(Path.join(work, 'alpha.go'), 'utf8').split('\n').length
    let expectedRows = saved.size.rows - 1

    if (expectedRows < 1)
      expectedRows = 1
    // No tab-bar row is reserved (single implicit tab/no bar): panes use the
    // full content rows, and each pane reserves one top modeline row inside its
    // pane rect; the service clamp now uses content rows below that modeline row.
    if (expectedRows > 1)
      expectedRows--
    const expectedScroll = Math.max(0, expectedLines - expectedRows)

    check(expectedScroll > 10, 'fixture scroll clamp range too small: ' +
      JSON.stringify({ expectedLines, expectedRows, expectedScroll }))

    // Helpers for restore runs.
    async function withRestore(name, restoreFile, opts, fn) {
      const runtimeDir = Path.join(root, 'runtime-' + name)
      const handle = await startService({
        runtimeDir, work, fixture, restoreFile,
        reattachDelayMs: opts.reattachDelayMs !== undefined ? opts.reattachDelayMs : 5000,
        reattachTimeoutMs: opts.reattachTimeoutMs !== undefined ? opts.reattachTimeoutMs : 6000,
        label: name,
      })

      handles.push(handle)
      secrets.push(handle.token)
      try {
        const cur = await handle.rq('view')

        check(cur.ok === true, name + ' first view failed')
        const curSeq = cur.seq
        const call = async (op, fields = {}) => {
          const rr = await handle.rq(op, { ...fields, base_seq: curSeq })

          return rr
        }
        const res = await fn({ handle, view: cur.view, seq: curSeq, call, stateBefore })

        await stopService(handle, name, secrets)
        handles = handles.filter(h => h !== handle)
        return res
      }
      finally {
        await killService(handle)
        handles = handles.filter(h => h !== handle)
      }
    }

    function checkCommonRestored(name, view, call, stateBefore) {
      const ext = findSessionView(view, 'ses_main')
      const alpha = findEditableView(view, 'alpha.go')
      const listing = findListingView(view)

      check(ext && alpha && listing, name + ' restored view set missing')
      expectEqual(ext.external.questions[ 0 ].fields, [],
        name + ' restored empty question fields []')
      expectEqual(ext.external.questions[ 1 ].fields.map(f => f.key), [ 'scope' ],
        name + ' restored question field keys')
      expectEqual(ext.external.permissions[ 0 ].metadata, SAFE_METADATA,
        name + ' restored permission metadata roundtrip')
      check(ext.external.permissions[ 1 ].metadata === undefined &&
        ext.external.permissions[ 2 ].metadata === undefined,
        name + ' callID-only/empty metadata should be omitted')
      check(ext.external.pending_permission &&
        ext.external.pending_permission.id === 'perm_1',
        name + ' restored pending permission id mismatch')
      expectEqual(ext.external.pending_permission.metadata, SAFE_METADATA,
        name + ' restored pending permission metadata mismatch')
      check(ext.external.pending_question &&
        ext.external.pending_question.id === 'form_empty',
        name + ' restored pending question mismatch')
      check(listing.listing.filter === 'x'.repeat(256) &&
        listing.listing.marks.join(',') === 'alpha.go,beta.txt,notes.txt',
        name + ' restored listing filter/marks mismatch: ' +
        JSON.stringify(listing.listing))
      // Attention focus explicitly selects permission:perm_3 (row 2), so
      // restore preserves that explicit row selection.
      check(ext.rows.length > 2 && ext.rows[ 2 ].id === 'permission:perm_3' &&
        ext.cursor.kind === 'row' && ext.cursor.row === 2 &&
        ext.cursor.row_id === 'permission:perm_3' &&
        ext.selection.kind === 'row' && ext.selection.row === 2 &&
        ext.selection.row_id === 'permission:perm_3',
        name + ' restored external focused row selection mismatch: ' +
        JSON.stringify({ cursor: ext.cursor, selection: ext.selection,
          row2: ext.rows[ 2 ] && ext.rows[ 2 ].id }))
      return { ext, alpha, listing }
    }

    // -----------------------------------------------------------------------
    // 1. Base restore: attention cursor preserved, valid scroll preserved,
    // metadata/fields roundtrip, listing normalization, state/frame identical.
    await withRestore('base', restorePath, { reattachDelayMs: 5000 }, async ctx => {
      const { handle, view, call } = ctx
      const { ext, alpha } = checkCommonRestored('base', view, call, ctx.stateBefore)

      check(alpha.lines.length === expectedLines, 'restored alpha line count mismatch')
      const pane = view.layout.root

      check(pane.kind === 'pane' && pane.scroll.y === 10 &&
        alpha.scroll.y === 10,
        'restored valid pane scroll changed: ' + JSON.stringify(pane.scroll))
      check(view.active_view === alpha.id &&
        view.layout.focus === alpha.id,
        'restored focus mismatch')
      const st = await handle.rq('state')

      check(st.state === ctx.stateBefore.state && st.frame === ctx.stateBefore.frame,
        'restored canonical state/frame changed')
      checkContract(root, st.state, st.frame, 'restored-base')
      for (const [ label, payload ] of [
        [ 'restored view', JSON.stringify(view) ],
        [ 'restored state', st.state ],
        [ 'restored frame', st.frame ],
      ])
        assertNoSecrets(payload, secrets, label)
      // Re-save normalized restored state: deterministic roundtrip bytes.
      const resave = await handle.rq('restore-save')

      check(resave.ok === true, 'restored restore-save failed')
      check(Buffer.compare(savedBytes, Fs.readFileSync(restorePath)) === 0,
        'restored re-save is not byte-identical to normalized source')
      const savedAfter = JSON.parse(Fs.readFileSync(restorePath, 'utf8'))

      check(savedAfter.attention_index === 2 &&
        savedAfter.attention_id === 'view-1|permission:perm_3',
        'restored re-save dropped attention cursor')
      // Attention cursor preserved: next moves from index 2 to 3.
      const next = await call('attention', { action: 'next' })

      check(next.ok === true && next.index === 3 && next.attention.id === 'form_empty',
        'restored attention cursor not preserved: ' + JSON.stringify(next).slice(0, 300))
      check(next.view_id === ext.id, 'attention next view mismatch')
      const st2 = await handle.rq('state')

      check(st2.state === ctx.stateBefore.state && st2.frame === ctx.stateBefore.frame,
        'attention cursor op changed canonical state/frame')
      console.log('restore-state-check: PASS attention cursor preserve + valid scroll + metadata/fields/list trade')
    })

    // -----------------------------------------------------------------------
    // 2. Scroll clamp: stale huge restored scroll clamps deterministically.
    {
      const c = clone(saved)

      c.layout.root.scroll.y = 999999
      const p = Path.join(root, 'restore-huge-scroll.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('scroll-clamp', p, {}, async ctx => {
        const { handle, view } = ctx
        const alpha = findEditableView(view, 'alpha.go')
        const pane = view.layout.root

        check(alpha && pane.kind === 'pane' &&
          pane.scroll.y === expectedScroll && alpha.scroll.y === expectedScroll,
          'stale huge scroll not clamped: want ' + expectedScroll + ' got ' +
          JSON.stringify({ pane: pane.scroll, alpha: alpha.scroll,
            lines: alpha.lines.length, rows: pane.viewport.rows }))
        check(alpha.viewport.first_line === expectedScroll,
          'restored pane viewport first_line mismatch: ' + JSON.stringify(alpha.viewport))
        const st = await handle.rq('state')

        check(st.state === ctx.stateBefore.state && st.frame === ctx.stateBefore.frame,
          'scroll clamp changed canonical state/frame')
        const resave = await handle.rq('restore-save')

        check(resave.ok === true, 'scroll clamp restore-save failed')
        const after = JSON.parse(Fs.readFileSync(p, 'utf8'))

        check(after.layout.root.scroll.y === expectedScroll,
          'clamped scroll was re-saved stale: ' + JSON.stringify(after.layout.root.scroll))
        console.log('restore-state-check: PASS restored pane scroll clamp deterministic (' +
          'y=' + expectedScroll + ')')
      })
    }

    // -----------------------------------------------------------------------
    // 3a. Attention fallback when saved entry disappears.
    {
      const c = clone(saved)
      const ext = c.views.find(v => v.id === extViewId)

      ext.external.permissions = ext.external.permissions.filter(p => p.id !== 'perm_3')
      const p = Path.join(root, 'restore-att-missing.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('att-missing', p, {}, async ctx => {
        const prev = await ctx.call('attention', { action: 'prev' })

        check(prev.ok === true && prev.index === 1 && prev.attention.id === 'perm_2',
          'attention fallback clamp when entry disappeared mismatch: ' +
          JSON.stringify(prev).slice(0, 300))
        console.log('restore-state-check: PASS attention fallback clamp when entry disappears')
      })
    }

    // -----------------------------------------------------------------------
    // 3b. Stale huge attention index clamps, and saved attention id wins over
    // an out-of-range index.
    {
      const c = clone(saved)

      c.attention_index = 999
      delete c.attention_id
      const p = Path.join(root, 'restore-att-huge.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('att-huge', p, {}, async ctx => {
        const prev = await ctx.call('attention', { action: 'prev' })

        check(prev.ok === true && prev.index === 3 && prev.attention.id === 'form_empty',
          'attention huge index clamp mismatch: ' + JSON.stringify(prev).slice(0, 300))
        console.log('restore-state-check: PASS attention huge index deterministic clamp')
      })
    }
    {
      const c = clone(saved)

      c.attention_index = 999
      c.attention_id = 'view-1|permission:perm_1'
      const p = Path.join(root, 'restore-att-id.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('att-id', p, {}, async ctx => {
        const next = await ctx.call('attention', { action: 'next' })

        check(next.ok === true && next.index === 1 && next.attention.id === 'perm_2',
          'attention saved id match mismatch: ' + JSON.stringify(next).slice(0, 300))
        console.log('restore-state-check: PASS attention saved id resolves index deterministically')
      })
    }
    // 3c. Older restore without attention fields keeps existing default (-1).
    {
      const c = clone(saved)

      delete c.attention_index
      delete c.attention_id
      const p = Path.join(root, 'restore-att-absent.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('att-absent', p, {}, async ctx => {
        const next = await ctx.call('attention', { action: 'next' })

        check(next.ok === true && next.index === 0 && next.attention.id === 'perm_1',
          'attention absent compat mismatch: ' + JSON.stringify(next).slice(0, 300))
        console.log('restore-state-check: PASS attention absent schema-v1 compat')
      })
    }

    // -----------------------------------------------------------------------
    // 4. Listing prune/normalize: unsorted duplicate marks dedupe+sort; bounded
    // filter truncates; worktree alias normalizes; empty fields null loads as [].
    {
      const c = clone(saved)
      const listing = c.views.find(v => v.kind === 'listing' &&
        v.listing && v.listing.marks && v.listing.marks.length > 0).listing

      listing.marks = [ 'notes.txt', 'alpha.go', 'notes.txt', 'beta.txt' ]
      listing.filter = 'b'.repeat(400)
      const ext = c.views.find(v => v.id === extViewId)

      ext.external.questions[ 0 ].fields = null
      const p = Path.join(root, 'restore-prune.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('prune', p, {}, async ctx => {
        const listingView = findListingView(ctx.view).listing
        const extR = findSessionView(ctx.view, 'ses_main')

        check(listingView.marks.join(',') === 'alpha.go,beta.txt,notes.txt',
          'restored marks not sorted/unique: ' + JSON.stringify(listingView.marks))
        check(listingView.filter === 'b'.repeat(256) &&
          listingView.filter.length === 256,
          'restored filter not bounded/truncated: len=' + listingView.filter.length)
        expectEqual(extR.external.questions[ 0 ].fields, [],
          'null question fields did not normalize to []')
        const after = await ctx.handle.rq('restore-save')

        check(after.ok === true, 'prune restore-save failed')
        const savedAfter = JSON.parse(Fs.readFileSync(p, 'utf8'))
        const q = savedAfter.views.find(v => v.id === extViewId).external.questions[ 0 ]

        expectEqual(q.fields, [], 're-saved null question fields not []')
        console.log('restore-state-check: PASS listing filter/marks/worktree normalize + fields null->[]')
      })
    }

    // -----------------------------------------------------------------------
    // 5. Restored permission metadata from a malicious file is sanitized on
    // load too (no secrets survive restore/save/view/state/logs).
    {
      const c = clone(saved)
      const ext = c.views.find(v => v.id === extViewId)

      ext.external.permissions[ 0 ].metadata = {
        path: 'alpha.go', token: 'LOAD_SECRET_TOKEN',
        secret: 'LOAD_SECRET_VAL', password: 'LOAD_SECRET_PASS',
        url: 'https://user:LOAD_SECRET_URL@example.invalid/x',
        nested: { ok: 'keep', token: 'LOAD_SECRET_NESTED' },
      }
      const p = Path.join(root, 'restore-meta-secret.json')

      Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
      await withRestore('meta-secret', p, {}, async ctx => {
        const extR = findSessionView(ctx.view, 'ses_main')
        const meta = extR.external.permissions[ 0 ].metadata

        expectEqual(meta, { path: 'alpha.go', nested: { ok: 'keep' } },
          'restored metadata load sanitize mismatch')
        const st = await ctx.handle.rq('state')
        const payload = JSON.stringify(ctx.view) + st.state + st.frame

        assertNoSecrets(payload, secrets, 'restored malicious metadata view/state')
        const resave = await ctx.handle.rq('restore-save')

        check(resave.ok === true, 'metadata sanitize restore-save failed')
        const resavedText = Fs.readFileSync(p, 'utf8')

        assertNoSecrets(resavedText, secrets, 'resaved malicious metadata restore')
        console.log('restore-state-check: PASS permission metadata load sanitize/no secrets')
      })
    }

    // -----------------------------------------------------------------------
    // 6. Invalid per-entry restore files are salvaged safely (exit 0 with safe
    // diagnostics, no workspace mutation and no secret leakage).
    {
      const badDir = Path.join(root, 'bad')

      Fs.mkdirSync(badDir, { recursive: true })
      const cases = []

      function add(name, mutate) {
        const c = clone(saved)

        mutate(c)
        const p = Path.join(badDir, name + '.json')

        Fs.writeFileSync(p, JSON.stringify(c, null, 2), 'utf8')
        cases.push({ name, path: p })
      }
      function listingOf(c) {
        const listings = c.views.filter(v => v.kind === 'listing')

        return (listings.find(v => v.listing && v.listing.marks &&
        v.listing.marks.length > 0) || listings[ listings.length - 1 ]).listing
      }
      add('bad-mark-trav', c => { listingOf(c).marks = [ '../escape.txt' ] })
      add('bad-mark-abs', c => { listingOf(c).marks = [ '/etc/passwd' ] })
      add('bad-mark-nul', c => { listingOf(c).marks = [ 'bad\u0000mark' ] })
      add('bad-mark-symlink', c => { listingOf(c).marks = [ 'escape-link/secret.txt' ] })
      add('bad-mark-symlink-root', c => { listingOf(c).marks = [ 'escape-link' ] })
      add('bad-mark-dot', c => { listingOf(c).marks = [ '.' ] })
      add('bad-listing-path-trav', c => { listingOf(c).path = '../outside' })
      add('bad-listing-path-control', c => { listingOf(c).path = 'bad\npath' })
      add('bad-listing-history-escape', c => { listingOf(c).history = [ '../outside' ] })
      add('bad-listing-filter-nul', c => { listingOf(c).filter = 'bad\u0000filter' })
      add('bad-listing-filter-control', c => { listingOf(c).filter = 'bad\nfilter' })
      add('bad-listing-worktree', c => { listingOf(c).worktree_id = 'workspace-999' })
      add('bad-listing-worktree-escape', c => { listingOf(c).worktree_id = '../wt' })
      add('bad-attention-index', c => { c.attention_index = -2 })
      add('bad-attention-id-control', c => { c.attention_id = 'view-1|permission:\u0001' })
      add('bad-attention-id-url', c => {
        c.attention_id = 'https://user:LOAD_SECRET_URL@example.invalid/x'
      })
      const workSnap = JSON.stringify(snapshotTree(work))
      const outSnap = JSON.stringify(snapshotTree(outside))

      for (const tc of cases) {
        const cp = spawnSync(binary, [
          '--protocol', 'stdio', '--protocol-version', '1',
          '--work', work, '--restore-file', tc.path,
          '--context-id', contextId,
        ], { input: '', encoding: 'utf8', timeout: 4000 })

        check(cp.status === 0,
          'salvage restore ' + tc.name + ' exit want 0 got ' + cp.status +
          ' stderr=' + (cp.stderr || '').trim().slice(0, 300))
        check((cp.stderr || '').includes('trich-slice: restore: salvaged'),
          'salvage restore ' + tc.name + ' missing safe salvage diagnostic: ' +
          (cp.stderr || '').trim())
        assertNoSecrets((cp.stderr || '') + (cp.stdout || ''), secrets,
          'salvage restore ' + tc.name + ' output')
        check(JSON.stringify(snapshotTree(work)) === workSnap &&
          JSON.stringify(snapshotTree(outside)) === outSnap,
          'salvage restore ' + tc.name + ' mutated workspace/outside')
      }
      console.log('restore-state-check: PASS malformed/escape restore salvage (' +
        cases.length + ' cases)')
    }

    // -----------------------------------------------------------------------
    // 7. Restored explicit attention-focused row selection remains
    // deterministic across async reattach; canonical state/frame unchanged.
    {
      await withRestore('reattach', restorePath, {
        reattachDelayMs: 30, reattachTimeoutMs: 1000,
      }, async ctx => {
        const { handle, view } = ctx
        const ext0 = findSessionView(view, 'ses_main')
        const focusedRowID = 'permission:perm_3'

        check(ext0.external.reattach === 'pending' &&
          ext0.rows.length > 2 && ext0.rows[ 2 ].id === focusedRowID &&
          ext0.cursor.row === 2 && ext0.cursor.row_id === focusedRowID &&
          ext0.selection.row_id === focusedRowID,
          'restored pending focused row mismatch: ' + JSON.stringify({
            reattach: ext0.external.reattach, cursor: ext0.cursor,
            selection: ext0.selection, focusedRowID,
            row2: ext0.rows[ 2 ] && ext0.rows[ 2 ].id,
          }))
        const attached = await waitUntil(async () => {
          const rv = await handle.rq('view')

          if (!rv.ok)
            return null
          const ext = findSessionView(rv.view, 'ses_main')

          if (ext && ext.external.reattach === 'attached')
            return { view: rv.view, seq: rv.seq }
          return null
        }, 'reattach attached', 3000, 10)
        const extA = findSessionView(attached.view, 'ses_main')

        check(extA.rows.length > 2 && extA.rows[ 2 ].id === focusedRowID &&
          extA.cursor.kind === 'row' && extA.cursor.row === 2 &&
          extA.cursor.row_id === focusedRowID &&
          extA.selection.kind === 'row' && extA.selection.row === 2 &&
          extA.selection.row_id === focusedRowID,
          'restored reattach focused row selection changed: ' + JSON.stringify({
            cursor: extA.cursor, selection: extA.selection, focusedRowID,
            row2: extA.rows[ 2 ] && extA.rows[ 2 ].id,
          }))
        const st = await handle.rq('state')

        check(st.state === ctx.stateBefore.state && st.frame === ctx.stateBefore.frame,
          'reattach changed canonical state/frame')
        const next = await handle.rq('attention', {
          action: 'next', base_seq: attached.seq,
        })

        check(next.ok === true && next.index === 3 && next.attention.id === 'form_empty',
          'reattach lost restored attention cursor: ' + JSON.stringify(next).slice(0, 300))
        assertNoSecrets(JSON.stringify(attached.view) + st.state + st.frame,
          secrets, 'reattach restored view/state')
        console.log('restore-state-check: PASS restored external focused row deterministic across reattach')
      })
    }

    console.log('restore-state-check: PASS all M6-T7 restore state completeness checks')
  }
  finally {
    for (const h of handles)
      await killService(h)
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('restore-state-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
