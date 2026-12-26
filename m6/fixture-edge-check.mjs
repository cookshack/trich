#!/usr/bin/env node

// M6-T10 edge-fixture translation check.
// Loads fixtures/m6-edge.events.jsonl through the Go service's thin opencode
// fixture adapter and verifies two concurrent main sessions, session
// rename/update, queued/steer/inbox-cancel prompt state, streamed text and
// tool delta/progress, permission.v2 + question.v2 mix, multi-field /
// multi-select / custom question fields, reply/cancel events and ops,
// restore-save/reload with async reattach, read-only denial/no mutation, and
// canonical .state/.frame stability.

import { spawn } from '../logic-go/test-spawn.mjs'
import { deepStrictEqual } from 'node:assert/strict'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(here, '..')
const fixture = Path.join(here, 'fixtures', 'm6-edge.events.jsonl')
const binary = Path.resolve(Process.argv[2] ||
  Path.join(repoRoot, 'logic-go', '.build', 'trich-service'))
const contextId = 'ctx-m6-edge'

const ALPHA_QUESTION = {
  id: 'q_alpha',
  title: 'Targets',
  fields: [
    {
      key: 'Targets',
      header: 'Targets',
      question: 'Which targets should run?',
      custom: true,
      multiple: true,
      options: [
        { value: 'Unit', label: 'Unit', description: 'Go unit tests' },
        { value: 'E2E', label: 'E2E', description: 'End-to-end tests' },
      ],
    },
    {
      key: 'Note',
      header: 'Note',
      question: 'Add a note?',
      custom: true,
    },
  ],
  session_id: 'ses_alpha',
}

const BETA_QUESTION = {
  id: 'form_beta',
  title: 'Choose scope',
  fields: [
    {
      key: 'scope',
      header: 'Scope',
      question: 'Which hunks?',
      options: [
        { value: 'all', label: 'All', description: 'Apply both' },
        { value: 'changed', label: 'Changed', description: 'Only changed' },
      ],
    },
    {
      key: 'extras',
      header: 'Extras',
      question: 'Optional extras',
      custom: true,
      multiple: true,
      options: [
        { value: 'tests', label: 'Tests' },
        { value: 'docs', label: 'Docs', description: 'Docs only' },
      ],
    },
  ],
  session_id: 'ses_beta',
}

const ALPHA_FORM_OP = {
  id: 'form_a_op',
  title: 'Apply now?',
  fields: [
    {
      key: 'apply',
      header: 'Apply',
      question: 'Apply this change?',
      options: [
        { value: 'yes', label: 'Yes', description: 'Apply' },
        { value: 'no', label: 'No' },
      ],
    },
  ],
  session_id: 'ses_alpha',
}

const BETA_FORM_OP = {
  id: 'form_b_op',
  title: 'Cancel me',
  fields: [
    {
      key: 'confirm',
      header: 'Confirm',
      question: 'Cancel this form?',
    },
  ],
  session_id: 'ses_beta',
}

const PERM_A1 = {
  id: 'perm_a1',
  action: 'edit',
  resources: [ 'alpha.go' ],
  save: [ 'always' ],
  call_id: 'call_a_read',
  metadata: { callID: 'call_a_read' },
}

const PERM_A_OP = {
  id: 'perm_a_op',
  action: 'bash',
  resources: [ 'go test ./...' ],
  call_id: 'call_a_read',
  metadata: { callID: 'call_a_read' },
}

const PERM_B1 = {
  id: 'perm_b1',
  action: 'write',
  resources: [ 'beta.txt' ],
  save: [ 'session' ],
  call_id: 'call_b_stream',
  metadata: { callID: 'call_b_stream' },
}

const ALPHA_PROMPT_INITIAL = {
  active: true,
  last: 'Alpha delivered prompt',
  last_id: 'inbox_a_delivered',
  queued: [ { inbox_id: 'inbox_a_held', text: 'Alpha held prompt' } ],
  blocked: 'permission',
}

const BETA_PROMPT_INITIAL = {
  active: true,
  last: '',
  queued: [ { inbox_id: 'inbox_b_held', text: 'Beta held prompt' } ],
  blocked: 'permission',
}

const EXPECTED_SESSIONS = [
  {
    id: 'ses_alpha', parent_id: '', lane: 'main', lane_kind: 'main',
    agent: 'build', title: 'Alpha task', status: 'busy',
    prompt_active: true, view: 'view-1',
  },
  {
    id: 'ses_beta', parent_id: '', lane: 'main', lane_kind: 'main',
    agent: 'plan', title: 'Beta task', status: 'busy',
    prompt_active: true, view: 'view-2',
  },
]

const EXPECTED_ATTENTION = [
  {
    kind: 'permission', id: 'perm_a1', session: 'ses_alpha', view: 'view-1',
    action: 'edit', title: 'Code: Alpha task', row_id: 'permission:perm_a1',
  },
  {
    kind: 'permission', id: 'perm_a_op', session: 'ses_alpha', view: 'view-1',
    action: 'bash', title: 'Code: Alpha task', row_id: 'permission:perm_a_op',
  },
  {
    kind: 'question', id: 'q_alpha', session: 'ses_alpha', view: 'view-1',
    title: 'Code: Alpha task', row_id: 'question:q_alpha',
  },
  {
    kind: 'question', id: 'form_a_op', session: 'ses_alpha', view: 'view-1',
    title: 'Code: Alpha task', row_id: 'question:form_a_op',
  },
  {
    kind: 'permission', id: 'perm_b1', session: 'ses_beta', view: 'view-2',
    action: 'write', title: 'Code: Beta task', row_id: 'permission:perm_b1',
  },
  {
    kind: 'question', id: 'form_beta', session: 'ses_beta', view: 'view-2',
    title: 'Code: Beta task', row_id: 'question:form_beta',
  },
  {
    kind: 'question', id: 'form_b_op', session: 'ses_beta', view: 'view-2',
    title: 'Code: Beta task', row_id: 'question:form_b_op',
  },
]

const ALPHA_ROWS_INITIAL = [
  'Alpha delivered prompt',
  '',
  'Alpha streamed',
  '',
  'Thinking: reason alpha',
  '',
  'Tool read [completed] filePath=alpha.go',
  '  alpha line 7 content',
  'Permission: edit alpha.go [id=perm_a1]',
  'Permission: bash go test ./... [id=perm_a_op]',
  'Question: Targets [id=q_alpha]',
  'Question: Apply now? [id=form_a_op]',
  'Queued: Alpha held prompt',
  'Status: busy',
]

const BETA_ROWS_INITIAL = [
  'Beta answer',
  '',
  'Partial stream',
  '',
  'Tool bash [running] {"command":"go test ./..."}',
  'Permission: write beta.txt [id=perm_b1]',
  'Question: Choose scope [id=form_beta]',
  'Question: Cancel me [id=form_b_op]',
  'Queued: Beta held prompt',
  'Status: busy',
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

function findView(view, sessionId) {
  check(view && Array.isArray(view.views), 'view.views missing')
  const found = view.views.find(v => v.kind === 'external-stream' &&
    v.external && v.external.session_id === sessionId)

  check(found, 'missing external view for ' + sessionId)
  return found
}

function writeWork(work) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'alpha.go'), 'package alpha\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'beta.txt'), 'beta\n', 'utf8')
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
        out[ relPath ] = { kind: 'dir', mode: st.mode & 0o777 }
        walk(relPath)
      }
      else {
        out[ relPath ] = {
          kind: 'file', mode: st.mode & 0o777,
          content: Fs.readFileSync(full, 'utf8'),
        }
      }
    }
  }
  walk('')
  return out
}

class ServiceProc {
  constructor(args) {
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
        reject(new Error('timeout waiting for ' + desc + '; closed=' + this.closed))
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

function makeRequester(client) {
  let counter = 0

  return async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await client.request({ v: 1, id, op, ...fields })
  }
}

async function startService(opts) {
  Fs.mkdirSync(opts.runtimeDir, { recursive: true, mode: 0o700 })
  Fs.chmodSync(opts.runtimeDir, 0o700)
  const role = opts.role || 'command'
  const args = [
    '--service', 'socket', '--runtime-dir', opts.runtimeDir,
    '--work', opts.work, '--context-id', contextId, '--role', role,
    '--subscribe-queue', '16', '--response-queue', '64',
    '--dir-watch-interval', '0',
    '--opencode-fixture', fixture,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  if (opts.reattachDelayMs !== undefined)
    args.push('--opencode-reattach-delay', String(opts.reattachDelayMs))
  if (opts.reattachTimeoutMs !== undefined)
    args.push('--opencode-reattach-timeout', String(opts.reattachTimeoutMs))
  const svc = new ServiceProc(args)
  const socketPath = Path.join(opts.runtimeDir, 'context.sock')
  const tokenPath = Path.join(opts.runtimeDir, 'token')

  try {
    await waitUntil(() => {
      if (svc.exitInfo)
        fail('service exited early code=' + svc.exitInfo.code +
          ' stderr=' + svc.stderr.trim())
      return Fs.existsSync(socketPath) && Fs.existsSync(tokenPath)
    }, 'service socket/token', 5000, 5)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw err
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  const client = new SocketClient(socketPath)

  try {
    await client.connect()
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw err
  }
  const rq = makeRequester(client)
  const hello = await rq('hello', {
    protocol: 'trich-context', protocol_version: 1, role, token,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('attention'),
    'hello missing attention capability')
  return {
    svc, client, rq, hello, token, socketPath, tokenPath,
    runtimeDir: opts.runtimeDir, work: opts.work, restoreFile: opts.restoreFile,
  }
}

async function quitService(handle, label) {
  const q = await handle.rq('quit')

  check(q.ok === true && q.quitting === true, label + ' quit failed: ' +
    JSON.stringify(q).slice(0, 200))
  const exit = await handle.svc.waitExit()

  check(exit.code === 0, label + ' quit exit code=' + exit.code +
    ' stderr=' + handle.svc.stderr.trim())
  check(!Fs.existsSync(handle.socketPath) && !Fs.existsSync(handle.tokenPath),
    label + ' socket/token not cleaned on quit')
  check(!handle.svc.stderr.includes(handle.token) &&
    !handle.svc.stdout.includes(handle.token), label + ' token leaked in logs')
  await handle.client.close()
}

async function terminateService(handle, label) {
  handle.svc.kill('SIGTERM')
  const exit = await handle.svc.waitExit()

  check(exit.code === 0, label + ' SIGTERM exit code=' + exit.code +
    ' stderr=' + handle.svc.stderr.trim())
  check(!Fs.existsSync(handle.socketPath) && !Fs.existsSync(handle.tokenPath),
    label + ' socket/token not cleaned on SIGTERM')
  check(!handle.svc.stderr.includes(handle.token) &&
    !handle.svc.stdout.includes(handle.token), label + ' token leaked in logs')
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

function normalizeForRestore(view, work) {
  const copy = JSON.parse(JSON.stringify(view))

  copy.seq = 0
  const workAbs = work ? Path.resolve(work) : ''
  const normPaths = value => {
    if (Array.isArray(value)) {
      for (let i = 0; i < value.length; i++)
        value[i] = normPaths(value[i])
      return value
    }
    if (value && typeof value === 'object') {
      for (const key of Object.keys(value))
        value[key] = normPaths(value[key])
      return value
    }
    if (typeof value === 'string' && workAbs && value.startsWith(workAbs + '/'))
      return value.slice(workAbs.length + 1)
    return value
  }

  normPaths(copy)
  for (const sv of copy.views) {
    if (!sv.external)
      continue
    if (sv.external.reattach === 'attached')
      delete sv.external.reattach
    for (const p of sv.external.permissions || [])
      delete p.metadata
    if (sv.external.pending_permission)
      delete sv.external.pending_permission.metadata
  }
  return copy
}

function stripPermissionMetadata(perm) {
  const copy = { ...perm }

  delete copy.metadata
  return copy
}

async function testReadOnly(tempRoot, work, baseline) {
  const root = Path.join(tempRoot, 'read-only')
  const runtimeDir = Path.join(root, 'runtime')
  const restoreFile = Path.join(root, 'restore.json')
  let svc

  Fs.mkdirSync(root, { recursive: true })
  const beforeTree = snapshotTree(work)
  svc = await startService({
    work, runtimeDir, role: 'read-only', restoreFile,
  })
  try {
    const first = await svc.rq('view')

    check(first.ok === true, 'read-only view failed')
    expectEqual(first.view, baseline.view, 'read-only initial view mismatch')
    const state0 = await svc.rq('state')

    expectEqual(state0.state, baseline.state, 'read-only canonical state mismatch')
    expectEqual(state0.frame, baseline.frame, 'read-only canonical frame mismatch')

    const attempts = [
      [ 'code-prompt', { session: 'ses_alpha', text: 'denied' } ],
      [ 'code-steer', { session: 'ses_alpha', text: 'denied' } ],
      [ 'code-interrupt', { session: 'ses_alpha' } ],
      [ 'code-permission', { session: 'ses_alpha', request_id: 'perm_a1', decision: 'once' } ],
      [ 'code-question', { session: 'ses_alpha', form_id: 'q_alpha', answer: { Note: 'x' } } ],
      [ 'attention', { action: 'list' } ],
      [ 'attention', { action: 'next' } ],
      [ 'restore-save', {} ],
      [ 'focus', { session: 'ses_beta' } ],
      [ 'apply', { event: [ 'type', 'NO' ] } ],
    ]

    for (const [ op, fields ] of attempts) {
      const r = await svc.rq(op, fields)

      check(r.ok === false && r.code === 'capability_denied' &&
        r.role === 'read-only' && r.op === op && r.seq === baseline.seq,
        'read-only ' + op + ' ' + JSON.stringify(fields) + ' denial mismatch: ' +
        JSON.stringify(r).slice(0, 300))
    }
    const afterView = await svc.rq('view')

    expectEqual(afterView.view, baseline.view, 'read-only view mutated after denials')
    check(afterView.seq === baseline.seq, 'read-only seq moved after denials')
    const afterState = await svc.rq('state')

    expectEqual(afterState.state, baseline.state, 'read-only state mutated after denials')
    expectEqual(afterState.frame, baseline.frame, 'read-only frame mutated after denials')
    check(!Fs.existsSync(restoreFile), 'read-only service wrote restore file')
    expectEqual(snapshotTree(work), beforeTree, 'read-only service mutated workspace')
    const h = svc

    svc = null
    await terminateService(h, 'read-only')
    console.log('fixture-edge-check: PASS read-only denial/no mutation')
  }
  finally {
    await killService(svc)
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  if (!Fs.existsSync(fixture))
    fail('missing fixture ' + fixture)
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m6-edge-'))
  const root = Path.join(tempRoot, 'main')
  const work = Path.join(root, 'work')
  const runtimeDir = Path.join(root, 'runtime')
  const restoreFile = Path.join(root, 'restore.json')
  let mainSvc
  let reloadSvc

  try {
    writeWork(work)
    const beforeWork = snapshotTree(work)

    mainSvc = await startService({
      work, runtimeDir, role: 'command', restoreFile,
    })
    const initial = await mainSvc.rq('view')

    check(initial.ok === true, 'initial view failed: ' + JSON.stringify(initial).slice(0, 300))
    const initialView = initial.view
    let seq = initial.seq
    const alpha0 = findView(initialView, 'ses_alpha')
    const beta0 = findView(initialView, 'ses_beta')

    expectEqual(alpha0.id, 'view-1', 'alpha view id')
    expectEqual(beta0.id, 'view-2', 'beta view id')
    expectEqual(initialView.views.map(v => ({
      id: v.id, kind: v.kind, surface: v.surface, title: v.title, editable: v.editable,
    })), [
      {
        id: 'view-0', kind: 'listing', surface: 'dir',
        title: 'Dir ' + Path.resolve(work), editable: false,
      },
      {
        id: 'view-1', kind: 'external-stream', surface: 'code-session',
        title: 'Code: Alpha task', editable: false,
      },
      {
        id: 'view-2', kind: 'external-stream', surface: 'code-session',
        title: 'Code: Beta task', editable: false,
      },
    ], 'views ordering/identity')
    expectEqual(initialView.layout.active_pane, 'pane-0', 'layout active_pane')
    expectEqual(initialView.layout.focus, 'view-0', 'layout focus')
    expectEqual(initialView.layout.tabs.map(t => t.view), [ 'view-0' ],
      'layout single implicit tab order')
    expectEqual(initialView.layout.active_tab, 'tab-0', 'layout active tab')
    expectEqual(initialView.layout.active_tab_index, 0, 'layout active tab index')
    expectEqual(initialView.layout.tab_bar_hidden, true, 'layout no tab bar')
    expectEqual(initialView.layout.root.view, 'view-0', 'layout root view')
    expectEqual(initialView.layout.root.rect.y, 0, 'layout no tab-bar row')

    expectEqual(initialView.domain.sessions, EXPECTED_SESSIONS, 'domain sessions order/fields')
    expectEqual(initialView.domain.attention, EXPECTED_ATTENTION, 'domain attention ordering')

    const alphaExt = alpha0.external
    const betaExt = beta0.external

    check(alphaExt.adapter === 'fake-opencode' && betaExt.adapter === 'fake-opencode',
      'adapter name mismatch')
    check(alphaExt.session_id === 'ses_alpha' && alphaExt.parent_session_id === '' &&
      alphaExt.lane === 'main' && alphaExt.lane_kind === 'main' &&
      alphaExt.title === 'Alpha task' && alphaExt.agent === 'build' &&
      alphaExt.status === 'busy' && alphaExt.reattach === undefined,
      'alpha identity/rename mismatch: ' + JSON.stringify(alphaExt).slice(0, 400))
    check(betaExt.session_id === 'ses_beta' && betaExt.parent_session_id === '' &&
      betaExt.lane === 'main' && betaExt.lane_kind === 'main' &&
      betaExt.title === 'Beta task' && betaExt.agent === 'plan' &&
      betaExt.status === 'busy' && betaExt.reattach === undefined,
      'beta identity/update mismatch: ' + JSON.stringify(betaExt).slice(0, 400))

    expectEqual(alpha0.title, 'Code: Alpha task', 'alpha view title')
    expectEqual(beta0.title, 'Code: Beta task', 'beta view title')
    expectEqual(alphaExt.prompt, ALPHA_PROMPT_INITIAL, 'alpha prompt/queued/inbox cancel')
    expectEqual(betaExt.prompt, BETA_PROMPT_INITIAL, 'beta prompt/queued/inbox cancel')

    expectEqual(alphaExt.permissions, [ PERM_A1, PERM_A_OP ], 'alpha permissions')
    expectEqual(alphaExt.pending_permission, PERM_A1, 'alpha pending permission')
    expectEqual(alphaExt.questions, [ ALPHA_QUESTION, ALPHA_FORM_OP ], 'alpha questions')
    expectEqual(alphaExt.pending_question, ALPHA_QUESTION, 'alpha pending question')
    expectEqual(betaExt.permissions, [ PERM_B1 ], 'beta permissions')
    expectEqual(betaExt.pending_permission, PERM_B1, 'beta pending permission')
    expectEqual(betaExt.questions, [ BETA_QUESTION, BETA_FORM_OP ], 'beta questions')
    expectEqual(betaExt.pending_question, BETA_QUESTION, 'beta pending question')

    expectEqual(alphaExt.parts.map(p => [ p.id, p.type ]), [
      [ 'inbox_a_delivered', 'user' ],
      [ 'msg_a1:text:0', 'text' ],
      [ 'msg_a1:reason:0', 'reasoning' ],
      [ 'call_a_read', 'tool' ],
    ], 'alpha parts order/ids')
    expectEqual(betaExt.parts.map(p => [ p.id, p.type ]), [
      [ 'msg_b1:text:0', 'text' ],
      [ 'msg_b_stream:text:1', 'text' ],
      [ 'call_b_stream', 'tool' ],
    ], 'beta parts order/ids')

    const alphaUser = alphaExt.parts[ 0 ]
    const alphaText = alphaExt.parts[ 1 ]
    const alphaReason = alphaExt.parts[ 2 ]
    const alphaTool = alphaExt.parts[ 3 ]
    const betaText = betaExt.parts[ 0 ]
    const betaStreamText = betaExt.parts[ 1 ]
    const betaTool = betaExt.parts[ 2 ]

    check(alphaUser.text === 'Alpha delivered prompt' &&
      alphaUser.time === 1700000000011,
      'alpha delivered user part mismatch: ' + JSON.stringify(alphaUser))
    check(alphaText.text === 'Alpha streamed' && alphaText.time === 1700000000100,
      'alpha text ended part mismatch: ' + JSON.stringify(alphaText))
    check(alphaReason.text === 'reason alpha' && alphaReason.time === 1700000000104,
      'alpha reasoning ended part mismatch: ' + JSON.stringify(alphaReason))
    check(alphaTool.tool === 'read' && alphaTool.status === 'completed' &&
      alphaTool.path === 'alpha.go' && alphaTool.line === 7 &&
      alphaTool.output === 'alpha line 7 content' &&
      alphaTool.time === 1700000000108,
      'alpha tool completed mismatch: ' + JSON.stringify(alphaTool).slice(0, 500))
    expectEqual(alphaTool.input, { filePath: 'alpha.go', line: 7 }, 'alpha tool input')
    expectEqual(alphaTool.metadata, { filePath: 'alpha.go', line: 7, bytes: 42 },
      'alpha tool final progress metadata')
    check(betaText.text === 'Beta answer' && betaStreamText.text === 'Partial stream',
      'beta text delta/ended mismatch: ' +
      JSON.stringify([ betaText, betaStreamText ]).slice(0, 400))
    check(betaTool.tool === 'bash' && betaTool.status === 'running' &&
      betaTool.input === '{"command":"go test ./..."}' &&
      betaTool.time === 1700000000207,
      'beta streaming tool delta/progress mismatch: ' +
      JSON.stringify(betaTool).slice(0, 500))
    expectEqual(betaTool.metadata, { phase: 'running', percent: 50 },
      'beta tool progress metadata')

    expectEqual(alpha0.lines, ALPHA_ROWS_INITIAL, 'alpha rendered rows')
    expectEqual(beta0.lines, BETA_ROWS_INITIAL, 'beta rendered rows')
    expectEqual(alpha0.rows.map(r => r.id), [
      'part:inbox_a_delivered', 'part:inbox_a_delivered:meta',
      'part:msg_a1:text:0', 'part:msg_a1:text:0:meta',
      'part:msg_a1:reason:0', 'part:msg_a1:reason:0:meta',
      'part:call_a_read', 'part:call_a_read:out', 'permission:perm_a1',
      'permission:perm_a_op', 'question:q_alpha', 'question:form_a_op',
      'queued:inbox_a_held', 'status',
    ], 'alpha row ids')
    expectEqual(beta0.rows.map(r => r.id), [
      'part:msg_b1:text:0', 'part:msg_b1:text:0:meta',
      'part:msg_b_stream:text:1', 'part:msg_b_stream:text:1:meta',
      'part:call_b_stream',
      'permission:perm_b1', 'question:form_beta', 'question:form_b_op',
      'queued:inbox_b_held', 'status',
    ], 'beta row ids')
    expectEqual(alpha0.actions.map(a => a.op), [
      'code-prompt', 'code-steer', 'code-interrupt', 'code-permission',
      'code-permission', 'code-question', 'open-file',
    ], 'alpha surface actions')
    expectEqual(beta0.actions.map(a => a.op), [
      'code-prompt', 'code-steer', 'code-interrupt', 'code-permission',
      'code-permission', 'code-question',
    ], 'beta surface actions')
    const openAction = alpha0.actions.find(a => a.op === 'open-file')

    check(openAction && openAction.path === 'alpha.go' && openAction.line === 7 &&
      openAction.col === 1, 'alpha open-file action mismatch: ' +
      JSON.stringify(openAction))

    const list = await mainSvc.rq('attention', { action: 'list', base_seq: seq })

    check(list.ok === true && list.action === 'list' && list.total === 7 &&
      list.seq === seq && list.view === undefined,
      'attention list mismatch: ' + JSON.stringify(list).slice(0, 300))
    expectEqual(list.attention, EXPECTED_ATTENTION, 'attention list ordering')

    const baselineState = await mainSvc.rq('state')

    check(baselineState.ok === true, 'baseline state failed')
    const baseline = {
      seq,
      view: initialView,
      state: baselineState.state,
      frame: baselineState.frame,
    }

    await testReadOnly(tempRoot, work, baseline)

    // Queued prompt + steer queue ops (adapter calls 1 and 2).
    let r = await mainSvc.rq('code-prompt', {
      session: 'ses_beta', text: 'Beta follow-up', base_seq: seq,
    })

    check(r.ok === true && r.adapter === 'fake-opencode' &&
      r.action === 'session.prompt' && r.delivery === 'steer' &&
      r.session_id === 'ses_beta' && r.submission_id === 'fake-inbox-1' &&
      r.seq === seq + 1,
      'code-prompt response mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    let betaNow = findView(r.view, 'ses_beta')

    expectEqual(betaNow.external.prompt, {
      active: true,
      last: '',
      queued: [
        { inbox_id: 'inbox_b_held', text: 'Beta held prompt' },
        { inbox_id: 'fake-inbox-1', text: 'Beta follow-up' },
      ],
      blocked: 'permission',
    }, 'beta prompt after code-prompt')
    expectEqual(findView(r.view, 'ses_alpha').external.prompt, ALPHA_PROMPT_INITIAL,
      'alpha prompt unchanged by beta code-prompt')

    r = await mainSvc.rq('code-steer', {
      session: 'ses_alpha', text: 'Alpha steer', base_seq: seq,
    })
    check(r.ok === true && r.adapter === 'fake-opencode' &&
      r.action === 'session.prompt' && r.delivery === 'steer' &&
      r.session_id === 'ses_alpha' && r.submission_id === 'fake-inbox-2' &&
      r.seq === seq + 1,
      'code-steer response mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    let alphaNow = findView(r.view, 'ses_alpha')

    expectEqual(alphaNow.external.prompt, {
      active: true,
      last: 'Alpha delivered prompt',
      last_id: 'inbox_a_delivered',
      queued: [
        { inbox_id: 'inbox_a_held', text: 'Alpha held prompt' },
        { inbox_id: 'fake-inbox-2', text: 'Alpha steer' },
      ],
      blocked: 'permission',
    }, 'alpha prompt after code-steer')
    check(alphaNow.lines.includes('Queued: Alpha held prompt') &&
      alphaNow.lines.includes('Queued: Alpha steer'),
      'alpha queued steer row missing: ' + JSON.stringify(alphaNow.lines))
    const stateAfterOps = await mainSvc.rq('state')

    expectEqual(stateAfterOps.state, baseline.state,
      'code prompt/steer changed canonical .state')
    expectEqual(stateAfterOps.frame, baseline.frame,
      'code prompt/steer changed canonical .frame')

    const preSave = await mainSvc.rq('view')

    check(preSave.ok === true && preSave.seq === seq, 'pre-save view mismatch')
    const preSaveView = preSave.view
    const saveRes = await mainSvc.rq('restore-save')

    check(saveRes.ok === true && saveRes.restore_file === restoreFile &&
      saveRes.schema === 'trich-restore' && saveRes.version === 1 &&
      saveRes.context_id === contextId && saveRes.buffers === 0 &&
      saveRes.views === 3 && saveRes.focus === 'view-0' &&
      saveRes.seq === seq,
      'restore-save response mismatch: ' + JSON.stringify(saveRes).slice(0, 400))
    check(Fs.existsSync(restoreFile) &&
      (Fs.statSync(restoreFile).mode & 0o777) === 0o600,
      'restore file missing/wrong mode')
    const savedBytes = Fs.readFileSync(restoreFile)
    const savedText = savedBytes.toString('utf8')

    check(!savedText.includes(mainSvc.token), 'capability token leaked into restore file')
    check(!savedText.includes('"token"') && !savedText.includes('"secret"'),
      'restore file contains token/secret key')
    const saved = JSON.parse(savedText)

    check(saved.schema === 'trich-restore' && saved.version === 1 &&
      saved.context_id === contextId && saved.seq === seq &&
      saved.size.cols === 80 && saved.size.rows === 24 &&
      saved.buffers.length === 0 && saved.views.length === 3,
      'restore file header mismatch: ' + JSON.stringify({
        schema: saved.schema, version: saved.version, context: saved.context_id,
        seq: saved.seq, size: saved.size,
      }))
    expectEqual(saved.domain.sessions, [
      {
        id: 'ses_alpha', lane: 'main', lane_kind: 'main', agent: 'build',
        title: 'Alpha task', status: 'busy', view: 'view-1',
        container_ref: 'fake-opencode:ses_alpha',
      },
      {
        id: 'ses_beta', lane: 'main', lane_kind: 'main', agent: 'plan',
        title: 'Beta task', status: 'busy', view: 'view-2',
        container_ref: 'fake-opencode:ses_beta',
      },
    ], 'restore domain sessions')
    check(saved.refs.adapter === 'fake-opencode' &&
      saved.refs.containers.length === 2 &&
      saved.refs.containers.some(x => x.id === 'fake-opencode:ses_alpha' &&
        x.session === 'ses_alpha') &&
      saved.refs.containers.some(x => x.id === 'fake-opencode:ses_beta' &&
        x.session === 'ses_beta'),
      'restore refs mismatch: ' + JSON.stringify(saved.refs).slice(0, 400))
    const savedAlpha = saved.views.find(v => v.id === 'view-1')
    const savedBeta = saved.views.find(v => v.id === 'view-2')

    check(savedAlpha && savedBeta &&
      savedAlpha.external.session_id === 'ses_alpha' &&
      savedAlpha.external.parts === undefined &&
      savedAlpha.external.container_ref === 'fake-opencode:ses_alpha' &&
      savedBeta.external.session_id === 'ses_beta' &&
      savedBeta.external.parts === undefined &&
      savedBeta.external.container_ref === 'fake-opencode:ses_beta',
      'restore external refs mismatch')
    expectEqual(savedAlpha.external.questions, [ ALPHA_QUESTION, ALPHA_FORM_OP ],
      'restore saved alpha question fields/options/custom')
    expectEqual(savedBeta.external.questions, [ BETA_QUESTION, BETA_FORM_OP ],
      'restore saved beta question fields/options/custom')
    expectEqual(savedAlpha.external.permissions, [
      { id: 'perm_a1', action: 'edit', resources: [ 'alpha.go' ],
        save: [ 'always' ], call_id: 'call_a_read' },
      { id: 'perm_a_op', action: 'bash', resources: [ 'go test ./...' ],
        call_id: 'call_a_read' },
    ], 'restore saved alpha permissions')
    expectEqual(savedBeta.external.permissions, [
      { id: 'perm_b1', action: 'write', resources: [ 'beta.txt' ],
        save: [ 'session' ], call_id: 'call_b_stream' },
    ], 'restore saved beta permissions')
    expectEqual(savedAlpha.external.prompt, alphaNow.external.prompt,
      'restore saved alpha prompt/steer queue')
    expectEqual(savedBeta.external.prompt, betaNow.external.prompt,
      'restore saved beta prompt')

    const saveRes2 = await mainSvc.rq('restore-save')

    check(saveRes2.ok === true && saveRes2.seq === seq,
      'second restore-save failed')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'restore file is not deterministic across back-to-back saves')

    // Reload from restore file: pending first frame, then async reattach.
    const reloadRuntime = Path.join(root, 'reload-runtime')

    reloadSvc = await startService({
      work, runtimeDir: reloadRuntime, role: 'command', restoreFile,
      reattachDelayMs: 150, reattachTimeoutMs: 2000,
    })
    const firstReload = await reloadSvc.rq('view')

    check(firstReload.ok === true && firstReload.seq === seq,
      'restored first frame mismatch: ' + JSON.stringify({
        ok: firstReload.ok, seq: firstReload.seq, savedSeq: seq,
      }))
    const firstAlpha = findView(firstReload.view, 'ses_alpha')
    const firstBeta = findView(firstReload.view, 'ses_beta')

    check(firstAlpha.external.reattach === 'pending' &&
      firstBeta.external.reattach === 'pending' &&
      firstAlpha.external.parts.length === 0 &&
      firstBeta.external.parts.length === 0,
      'restored first frame should be pending with no parts: ' +
      JSON.stringify({
        alpha: firstAlpha.external.reattach,
        beta: firstBeta.external.reattach,
        alphaParts: firstAlpha.external.parts.length,
        betaParts: firstBeta.external.parts.length,
      }))
    expectEqual(firstAlpha.external.questions, [ ALPHA_QUESTION, ALPHA_FORM_OP ],
      'restored first frame alpha question')
    expectEqual(firstBeta.external.questions, [ BETA_QUESTION, BETA_FORM_OP ],
      'restored first frame beta question')
    expectEqual(firstAlpha.external.permissions,
      [ stripPermissionMetadata(PERM_A1), stripPermissionMetadata(PERM_A_OP) ],
      'restored first frame alpha permissions')
    expectEqual(firstBeta.external.permissions,
      [ stripPermissionMetadata(PERM_B1) ],
      'restored first frame beta permissions')
    expectEqual(firstAlpha.external.pending_permission,
      stripPermissionMetadata(PERM_A1), 'restored pending permission')
    expectEqual(firstAlpha.external.prompt, alphaNow.external.prompt,
      'restored first frame alpha prompt/queued steer')
    expectEqual(firstBeta.external.prompt, betaNow.external.prompt,
      'restored first frame beta prompt')
    expectEqual(firstReload.view.domain.attention, EXPECTED_ATTENTION,
      'restored first frame attention order')
    expectEqual(firstReload.view.domain.sessions, EXPECTED_SESSIONS,
      'restored first frame sessions')
    check(firstAlpha.lines.includes('Question: Targets [id=q_alpha]') &&
      firstAlpha.lines.includes('Queued: Alpha steer') &&
      firstBeta.lines.includes('Question: Choose scope [id=form_beta]') &&
      !firstAlpha.lines.includes('Alpha streamed') &&
      !firstBeta.lines.includes('Beta answer'),
      'restored first frame rows mismatch: ' +
      JSON.stringify(firstAlpha.lines))
    const reloadState0 = await reloadSvc.rq('state')

    expectEqual(reloadState0.state, baseline.state, 'restored canonical .state')
    expectEqual(reloadState0.frame, baseline.frame, 'restored canonical .frame')

    const wantRestored = normalizeForRestore(preSaveView, work)
    const attachedView = await waitUntil(async () => {
      const rv = await reloadSvc.rq('view')

      if (!rv.ok)
        return null
      const a = findView(rv.view, 'ses_alpha')
      const b = findView(rv.view, 'ses_beta')
      const aTool = a.external.parts.find(p => p.id === 'call_a_read')
      const bTool = b.external.parts.find(p => p.id === 'call_b_stream')

      if (a.external.reattach === 'attached' &&
        b.external.reattach === 'attached' &&
        a.external.parts.length === 4 &&
        b.external.parts.length === 3 &&
        aTool && aTool.status === 'completed' &&
        bTool && bTool.status === 'running' &&
        bTool.input === '{"command":"go test ./..."}' &&
        bTool.metadata && bTool.metadata.percent === 50 &&
        JSON.stringify(normalizeForRestore(rv.view, work)) === JSON.stringify(wantRestored))
        return rv.view
      return null
    }, 'restored edge fixture reattach settled to pre-save view', 4000, 10)

    expectEqual(normalizeForRestore(attachedView, work), normalizeForRestore(preSaveView, work),
      'restored reattached view mismatch')
    const attachedSeq = (await reloadSvc.rq('view')).seq

    check(attachedSeq > seq, 'reattach events did not advance seq')
    const reloadState1 = await reloadSvc.rq('state')

    expectEqual(reloadState1.state, baseline.state, 'reattach changed canonical .state')
    expectEqual(reloadState1.frame, baseline.frame, 'reattach changed canonical .frame')
    check(Buffer.compare(savedBytes, Fs.readFileSync(restoreFile)) === 0,
      'reload mutated restore file')
    expectEqual(snapshotTree(work), beforeWork, 'restore/reload mutated workspace')
    const hReload = reloadSvc

    reloadSvc = null
    await quitService(hReload, 'reload')
    console.log('fixture-edge-check: PASS restore-save/reload + async reattach')

    // Permission/question reply/cancel ops (adapter calls 3,4,5).
    r = await mainSvc.rq('code-permission', {
      session: 'ses_alpha', request_id: 'perm_a_op', decision: 'always',
      base_seq: seq,
    })
    check(r.ok === true && r.adapter === 'fake-opencode' &&
      r.action === 'permission.reply' && r.session_id === 'ses_alpha' &&
      r.request_id === 'perm_a_op' && r.decision === 'always' &&
      r.seq === seq + 1,
      'code-permission response mismatch: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    alphaNow = findView(r.view, 'ses_alpha')
    expectEqual(alphaNow.external.permissions, [ PERM_A1 ],
      'alpha permissions after reply op')
    expectEqual(alphaNow.external.pending_permission, PERM_A1,
      'alpha pending permission after reply op')
    check(!alphaNow.lines.includes('Permission: bash go test ./... [id=perm_a_op]'),
      'removed permission row still rendered')
    expectEqual(r.view.domain.attention, [
      EXPECTED_ATTENTION[ 0 ], EXPECTED_ATTENTION[ 2 ], EXPECTED_ATTENTION[ 3 ],
      EXPECTED_ATTENTION[ 4 ], EXPECTED_ATTENTION[ 5 ], EXPECTED_ATTENTION[ 6 ],
    ], 'attention after permission reply')

    r = await mainSvc.rq('code-question', {
      session: 'ses_alpha', form_id: 'form_a_op',
      answer: { apply: 'yes' }, base_seq: seq,
    })
    check(r.ok === true && r.adapter === 'fake-opencode' &&
      r.action === 'session.form.reply' && r.session_id === 'ses_alpha' &&
      r.request_id === 'form_a_op' && r.seq === seq + 1,
      'code-question reply response mismatch: ' + JSON.stringify(r).slice(0, 400))
    expectEqual(r.answer, { apply: 'yes' }, 'code-question reply answer echo')
    seq = r.seq
    alphaNow = findView(r.view, 'ses_alpha')
    expectEqual(alphaNow.external.questions, [ ALPHA_QUESTION ],
      'alpha questions after reply op')
    expectEqual(alphaNow.external.pending_question, ALPHA_QUESTION,
      'alpha pending question after reply op')
    check(!alphaNow.lines.includes('Question: Apply now? [id=form_a_op]'),
      'replied question row still rendered')
    expectEqual(r.view.domain.attention, [
      EXPECTED_ATTENTION[ 0 ], EXPECTED_ATTENTION[ 2 ],
      EXPECTED_ATTENTION[ 4 ], EXPECTED_ATTENTION[ 5 ], EXPECTED_ATTENTION[ 6 ],
    ], 'attention after question reply')

    r = await mainSvc.rq('code-question', {
      session: 'ses_beta', form_id: 'form_b_op', cancel: true, base_seq: seq,
    })
    check(r.ok === true && r.adapter === 'fake-opencode' &&
      r.action === 'session.form.cancel' && r.session_id === 'ses_beta' &&
      r.request_id === 'form_b_op' && r.seq === seq + 1,
      'code-question cancel response mismatch: ' + JSON.stringify(r).slice(0, 400))
    expectEqual(r.answer, {}, 'code-question cancel answer echo')
    seq = r.seq
    betaNow = findView(r.view, 'ses_beta')
    expectEqual(betaNow.external.questions, [ BETA_QUESTION ],
      'beta questions after cancel op')
    expectEqual(betaNow.external.pending_question, BETA_QUESTION,
      'beta pending question after cancel op')
    check(!betaNow.lines.includes('Question: Cancel me [id=form_b_op]'),
      'cancelled question row still rendered')
    expectEqual(r.view.domain.attention, [
      EXPECTED_ATTENTION[ 0 ], EXPECTED_ATTENTION[ 2 ],
      EXPECTED_ATTENTION[ 4 ], EXPECTED_ATTENTION[ 5 ],
    ], 'attention after question cancel')

    const finalState = await mainSvc.rq('state')

    expectEqual(finalState.state, baseline.state, 'code ops changed canonical .state')
    expectEqual(finalState.frame, baseline.frame, 'code ops changed canonical .frame')
    expectEqual(snapshotTree(work), beforeWork, 'code ops mutated workspace')
    const hMain = mainSvc

    mainSvc = null
    await quitService(hMain, 'main')
    console.log('fixture-edge-check: PASS two mains/rename/update/streams/question/permission/ops')
    console.log('fixture-edge-check: PASS all M6-T10 edge-fixture translation checks')
  }
  finally {
    await killService(reloadSvc)
    await killService(mainSvc)
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('fixture-edge-check: FAIL ' + (err && err.stack ? err.stack : err))
  process.exit(1)
})
