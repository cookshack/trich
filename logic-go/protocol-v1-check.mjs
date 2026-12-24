#!/usr/bin/env node

// M3-T1 protocol v1 context-service checks: hello/version negotiation, id echo,
// seq monotonicity, base_seq conflict no-op, subscribe since_seq/coalescing,
// source/actor audit isolation, legacy v0 compatibility, and canonical
// .state/.frame byte-parity against the C baseline scenarios.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const baselineArg = Process.argv[3] ? Path.resolve(Process.argv[3]) : null

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function v1Args(work, extra = []) {
  return [ '--protocol', 'stdio', '--protocol-version', '1', '--work', work, ...extra ]
}

class V1Session {
  constructor(args) {
    this.args = args
    this.lines = []
    this.history = []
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
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.abort(new Error('non-JSON response line: ' + raw.slice(0, 200)))
          return
        }
        this.lines.push({ raw, value })
        this.history.push({ raw, value })
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => {
      if (this.stderr.length < 8192)
        this.stderr += chunk
    })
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

  sendRaw(text) {
    this.child.stdin.write(text)
  }

  send(obj) {
    this.sendRaw(JSON.stringify(obj) + '\n')
  }

  waitFor(pred, description, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ line ] = this.lines.splice(idx, 1)

      return Promise.resolve(line)
    }
    return new Promise((resolve, reject) => {
      const w = { pred,
                  resolve: line => { clearTimeout(timer); resolve(line) },
                  reject: err => { clearTimeout(timer); reject(err) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description +
                         '; buffered=' + this.lines.map(l => l.raw.slice(0, 140)).join(' || ') +
                         ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  async request(obj, extraPred, description) {
    this.send(obj)
    const pred = line => line.value && line.value.type == 'response' &&
                         line.value.id === obj.id && (extraPred == null || extraPred(line.value))
    return (await this.waitFor(pred, description || ('response id=' + obj.id))).value
  }

  async waitEvent(pred, description) {
    return (await this.waitFor(line => line.value && line.value.type == 'event' && pred(line.value),
                               description || 'event')).value
  }

  async close() {
    this.child.stdin.end()
    let timer = null
    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('timeout waiting for session exit')), 5000)
      }),
    ])

    if (timer != null)
      clearTimeout(timer)
    check(r.code === 0, 'session exit code=' + r.code + ' signal=' + r.signal + ' stderr=' + this.stderr.trim())
    check(this.stderr.trim().length === 0, 'unexpected stderr: ' + this.stderr.trim())
    check(this.buffer.trim().length === 0, 'trailing partial stdout line: ' + this.buffer.slice(0, 120))
    return r
  }
}

function writeFixture(work, fixture) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, fixture.path), fixture.text, 'utf8')
}

function runDirectScenario(tempRoot, bin, scenarioPath, fixture) {
  const dir = Fs.mkdtempSync(Path.join(tempRoot, 'direct-'))
  const work = Path.join(dir, 'work')
  const statePath = Path.join(dir, 'out.state')
  const framePath = Path.join(dir, 'out.frame')
  const tracePath = Path.join(dir, 'out.trace')

  writeFixture(work, fixture)
  const r = spawnSync(bin, [
    'run', scenarioPath,
    '--work', work,
    '--state', statePath,
    '--frame', framePath,
    '--trace', tracePath,
  ], { encoding: 'utf8' })

  if (r.error)
    fail('direct scenario spawn failed: ' + r.error.message)
  if (r.status !== 0)
    fail('direct scenario exited ' + r.status + ': ' + (r.stderr || '').trim())
  return { state: Fs.readFileSync(statePath, 'utf8'),
           frame: Fs.readFileSync(framePath, 'utf8') }
}

function checkContractFiles(tempRoot, label, stateText, frameText) {
  const dir = Fs.mkdtempSync(Path.join(tempRoot, 'contract-'))
  const statePath = Path.join(dir, 'out.state')
  const framePath = Path.join(dir, 'out.frame')

  Fs.writeFileSync(statePath, stateText, 'utf8')
  Fs.writeFileSync(framePath, frameText, 'utf8')
  const r = spawnSync(Process.execPath, [ contractScript, 'check', statePath, framePath ],
                      { encoding: 'utf8' })

  if (r.error)
    fail(label + ': contract check spawn failed: ' + r.error.message)
  if (r.status !== 0)
    fail(label + ': contract check failed: ' + (r.stderr || r.stdout || '').trim())
}

async function hello(session, id, extra = {}) {
  const req = { v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'edit', ...extra }
  const res = await session.request(req)

  check(res.ok === true, 'hello failed: ' + JSON.stringify(res))
  check(res.v === 1 && res.type === 'response', 'hello envelope mismatch')
  check(res.protocol === 'trich-context' && res.protocol_version === 1, 'hello protocol mismatch')
  check(res.context && res.context.id && res.context.role === 'edit', 'hello context mismatch')
  check(res.seq === 0, 'hello seq want 0 got ' + res.seq)
  return res
}

const openEditSaveFixture = { path: 'a.txt', text: 'alpha\n' }
const searchFixture = { path: 'search.txt', text: 'one\ntwo\nthree\nfour\n' }

async function testMainFlow(tempRoot) {
  const work = Path.join(tempRoot, 'main-work')
  const fixture = openEditSaveFixture

  writeFixture(work, fixture)
  const s = new V1Session(v1Args(work, [ '--context-id', 'ctx-main', '--role', 'edit' ]))

  const h = await hello(s, 'h1', { source: 'window', actor: 'window' })

  check(h.audit && h.audit.source === 'window' && h.audit.actor === 'window', 'hello audit missing')
  check(Array.isArray(h.capabilities) && h.capabilities.includes('view') &&
        h.capabilities.includes('subscribe') && h.capabilities.includes('base_seq') &&
        h.capabilities.includes('audit'), 'hello capabilities incomplete')
  check(Array.isArray(h.reserved_ops) && h.reserved_ops.includes('resize') &&
        h.reserved_ops.includes('scroll') && h.reserved_ops.includes('attach') &&
        h.reserved_ops.includes('propose'), 'hello reserved_ops incomplete')
  check(h.legacy_v0 && h.legacy_v0.flag === '--protocol-version 0', 'hello legacy_v0 note missing')

  let r = await s.request({ v: 1, id: 'bad-op', op: 'nope' })

  check(r.ok === false && r.code === 'unknown_op' && r.id === 'bad-op' && r.seq === 0,
        'unknown op id/error echo failed: ' + JSON.stringify(r))
  r = await s.request({ v: 1, id: 42, op: 'open', path: 'a.txt', actor: { x: 1 } })
  check(r.ok === false && r.id === 42 && typeof r.id === 'number' &&
        r.code === 'invalid_audit' && r.seq === 0, 'numeric id/invalid audit echo failed')
  r = await s.request({ v: 1, id: 'bad-base', op: 'open', path: 'a.txt', base_seq: -1 })
  check(r.ok === false && r.id === 'bad-base' && r.code === 'invalid_base_seq' && r.seq === 0,
        'invalid base_seq check failed')

  // Open with untrusted audit metadata containing control characters.
  r = await s.request({ v: 1, id: 'open-1', op: 'open', path: 'a.txt', base_seq: 0,
                        source: 'test', actor: 'agent:ses_1\n{"x":1}\x7f' })
  check(r.ok === true && r.seq === 1 && r.view && r.view.seq === 1,
        'open failed: ' + JSON.stringify(r).slice(0, 300))
  check(r.audit && r.audit.source === 'test' && r.audit.actor.startsWith('agent:ses_1 '),
        'open audit missing/sanitization failed: ' + JSON.stringify(r.audit))
  check(/[\x00-\x1f\x7f]/.test(r.audit.actor) === false, 'open audit retains control characters')
  check(JSON.stringify(r.view).includes('agent:ses_1') === false, 'audit leaked into view')
  check(r.view.buffer && r.view.buffer.name === 'a.txt' && r.view.buffer.modified === false &&
        r.view.point.offset === 0 && r.view.cursor.x === 0 && r.view.cursor.y === 0 &&
        r.view.scroll.x === 0 && r.view.scroll.y === 0 &&
        r.view.rows.length === 24 && r.view.rows[ 23 ].kind === 'status' &&
        r.view.visible_lines.length === 23 && r.view.prompt.kind === 'minibuffer' &&
        r.view.echo === '' && r.view.status === 'status: a.txt',
        'structured view fields mismatch')

  r = await s.request({ v: 1, id: 'state-1', op: 'state' })
  check(r.ok === true && r.seq === 1 && r.view.seq === 1 &&
        typeof r.state === 'string' && typeof r.frame === 'string', 'state-1 failed')
  const state1 = r.state
  const frame1 = r.frame

  // Stale base_seq returns structured conflict + current snapshot and changes nothing.
  r = await s.request({ v: 1, id: 'stale-apply', op: 'apply', event: [ 'key', 'A->' ], base_seq: 0 })
  check(r.ok === false && r.code === 'conflict' && r.id === 'stale-apply' &&
        r.seq === 1 && r.current_seq === 1 && r.base_seq === 0 &&
        r.state === state1 && r.frame === frame1 && r.view && r.view.seq === 1,
        'stale apply conflict mismatch: ' + JSON.stringify(r).slice(0, 240))
  check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\n',
        'stale conflict changed workspace')

  r = await s.request({ v: 1, id: 'state-2', op: 'state' })
  check(r.seq === 1 && r.state === state1 && r.frame === frame1,
        'state changed after conflict no-op')

  // Valid mutations advance seq monotonically.
  const seqs = [ h.seq, 1 ]
  r = await s.request({ v: 1, id: 'apply-1', op: 'apply', event: [ 'key', 'A->' ], base_seq: 1 })
  check(r.ok === true && r.seq === 2 && r.view.seq === 2 && r.view.point.offset === 6,
        'apply-1 failed: ' + JSON.stringify(r).slice(0, 200))
  seqs.push(r.seq)
  r = await s.request({ v: 1, id: 'apply-2', op: 'apply', event: [ 'type', 'beta\n' ], base_seq: 2 })
  check(r.ok === true && r.seq === 3 && r.view.seq === 3 &&
        r.view.buffer.text === 'alpha\nbeta\n' && r.view.buffer.modified === true,
        'apply-2 failed')
  seqs.push(r.seq)
  r = await s.request({ v: 1, id: 'apply-3', op: 'apply', event: [ 'type', 'Z' ], base_seq: 3 })
  check(r.ok === true && r.seq === 4 && r.view.buffer.text === 'alpha\nbeta\nZ',
        'apply-3 failed')
  seqs.push(r.seq)
  check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\n',
        'unsaved mutation changed workspace file')

  // Stale save conflicts and must not touch the workspace.
  r = await s.request({ v: 1, id: 'stale-save', op: 'save', base_seq: 3 })
  check(r.ok === false && r.code === 'conflict' && r.seq === 4 && r.state && r.frame && r.view,
        'stale save conflict mismatch')
  check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\n',
        'stale save conflict wrote workspace')

  r = await s.request({ v: 1, id: 'save-1', op: 'save', base_seq: 4 })
  check(r.ok === true && r.seq === 5 && r.view.seq === 5 && r.view.echo === 'Saved' &&
        r.view.buffer.modified === false, 'save-1 failed')
  seqs.push(r.seq)
  check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\nZ',
        'valid save wrote wrong workspace bytes')

  // Reads and rejected ops do not advance seq.
  r = await s.request({ v: 1, id: 'view-1', op: 'view' })
  check(r.ok === true && r.seq === 5 && r.view.seq === 5, 'view read changed seq')
  r = await s.request({ v: 1, id: 'reserved-1', op: 'resize', cols: 100, rows: 30 })
  check(r.ok === false && r.code === 'not_implemented' && r.reserved === true && r.seq === 5,
        'reserved resize op mismatch')
  r = await s.request({ v: 1, id: 'reserved-2', op: 'scroll', y: 1 })
  check(r.ok === false && r.code === 'not_implemented' && r.reserved === true && r.seq === 5,
        'reserved scroll op mismatch')
  r = await s.request({ v: 1, id: 'propose-1', op: 'propose', event: [ 'type', 'q' ] })
  check(r.ok === false && r.code === 'not_implemented' && r.reserved === true && r.seq === 5,
        'reserved propose op mismatch')
  r = await s.request({ v: 1, id: 'state-3', op: 'state' })
  check(r.ok === true && r.seq === 5, 'state read changed seq')
  check(seqs.join(',') === '0,1,2,3,4,5', 'mutation seq sequence mismatch: ' + seqs.join(','))

  await s.close()
  console.log('protocol-v1-check: PASS hello/id/seq/base_seq-conflict/view/reserved (audit sanitized, conflict no-op)')
}

async function testNegotiation(tempRoot) {
  const work = Path.join(tempRoot, 'neg-work')

  Fs.mkdirSync(work, { recursive: true })
  // Use the --service stdio alias to cover the documented v1 entry point too.
  const s = new V1Session([ '--service', 'stdio', '--work', work, '--context-id', 'ctx-neg', '--role', 'edit' ])

  let r = await s.request({ v: 1, id: 'pre', op: 'state' })
  check(r.ok === false && r.code === 'hello_required' && r.id === 'pre' && r.seq === 0,
        'pre-hello request not rejected: ' + JSON.stringify(r))

  r = await s.request({ v: 1, id: 'v2', op: 'hello', protocol: 'trich-context', protocol_version: 2 })
  check(r.ok === false && r.code === 'unsupported_version' && r.id === 'v2' &&
        Array.isArray(r.supported_versions) && r.supported_versions.includes(1) && r.seq === 0,
        'unsupported protocol_version error mismatch')

  r = await s.request({ v: 1, id: 'v0', op: 'hello', protocol: 'trich-context', protocol_version: 0 })
  check(r.ok === false && r.code === 'unsupported_version' && r.id === 'v0' &&
        r.legacy_v0 && r.legacy_v0.flag === '--protocol-version 0',
        'v0 hello compatibility hint missing')

  r = await s.request({ v: 1, id: 'proto', op: 'hello', protocol: 'other', protocol_version: 1 })
  check(r.ok === false && r.code === 'unsupported_protocol' && r.id === 'proto',
        'unsupported protocol name not rejected')

  r = await s.request({ v: 1, id: 'role', op: 'hello', protocol: 'trich-context',
                        protocol_version: 1, role: 'read-only' })
  check(r.ok === false && r.code === 'role_mismatch' && r.id === 'role' && r.role === 'edit',
        'role mismatch not rejected')

  s.sendRaw('not json\n')
  let line = await s.waitFor(l => l.value && l.value.type === 'response' &&
                                  l.value.code === 'invalid_json' && l.value.id === null,
                             'invalid_json response')
  check(line.value.ok === false && line.value.seq === 0, 'malformed line error mismatch')

  s.sendRaw('{"v":1,"id":{"x":1},"op":"state"}\n')
  line = await s.waitFor(l => l.value && l.value.type === 'response' &&
                              l.value.code === 'invalid_id' && l.value.id === null,
                         'invalid_id response')
  check(line.value.ok === false && line.value.seq === 0, 'invalid id error mismatch')

  r = await s.request({ v: 2, id: 'env2', op: 'state' })
  check(r.ok === false && r.code === 'unsupported_version' && r.id === 'env2',
        'unsupported envelope v check failed')

  r = await s.request({ v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1 })
  check(r.ok === true && r.id === 'h' && r.context.id === 'ctx-neg' &&
        r.context.role === 'edit' && r.seq === 0, 'valid hello after rejections failed')
  r = await s.request({ v: 1, id: 'st', op: 'state' })
  check(r.ok === true && r.seq === 0 && r.id === 'st', 'post-hello state failed')

  await s.close()
  console.log('protocol-v1-check: PASS hello/version negotiation, id echo, unsupported-version rejections')
}

async function testSubscribe(tempRoot) {
  const work = Path.join(tempRoot, 'sub-work')

  writeFixture(work, openEditSaveFixture)
  const s = new V1Session(v1Args(work, [ '--context-id', 'ctx-sub', '--subscribe-queue', '4' ]))

  await hello(s, 'h')
  let r = await s.request({ v: 1, id: 'sub-0', op: 'subscribe', since_seq: 0 })
  check(r.ok === true && r.subscriber === 'sub-0' && r.seq === 0 && r.since_seq === 0,
        'subscribe since_seq=current failed: ' + JSON.stringify(r))

  // since_seq == current emits no initial snapshot; open emits one seq=1 event.
  r = await s.request({ v: 1, id: 'open', op: 'open', path: 'a.txt', base_seq: 0 })
  check(r.ok === true && r.seq === 1, 'open failed')
  let ev = await s.waitEvent(e => e.subscriber === 'sub-0' && e.seq === 1,
                             'sub-0 event seq=1')
  check(ev.v === 1 && ev.event === 'update' && ev.view.seq === 1 && ev.view.buffer.name === 'a.txt' &&
        typeof ev.state === 'string' && typeof ev.frame === 'string', 'event envelope/payload mismatch')

  // Omitted since_seq gets an initial snapshot at current seq (seq=1).
  r = await s.request({ v: 1, id: 'sub-1', op: 'subscribe' })
  check(r.ok === true && r.subscriber === 'sub-1' && r.seq === 1, 'subscribe snapshot failed')
  ev = await s.waitEvent(e => e.subscriber === 'sub-1' && e.seq === 1, 'sub-1 initial snapshot')
  check(typeof ev.state === 'string' && ev.view.seq === 1, 'sub-1 initial snapshot payload mismatch')

  // since_seq < current gets one coalesced latest snapshot (no seq 0 event).
  r = await s.request({ v: 1, id: 'sub-2', op: 'subscribe', since_seq: 0 })
  check(r.ok === true && r.subscriber === 'sub-2' && r.seq === 1, 'subscribe since_seq catch-up failed')
  ev = await s.waitEvent(e => e.subscriber === 'sub-2' && e.seq === 1, 'sub-2 catch-up snapshot')
  check(ev.view.seq === 1 && ev.state.includes('(state'), 'sub-2 catch-up payload mismatch')

  r = await s.request({ v: 1, id: 'ahead', op: 'subscribe', since_seq: 99 })
  check(r.ok === false && r.code === 'invalid_since_seq' && r.seq === 1 &&
        r.current_seq === 1, 'ahead since_seq should fail with current seq')

  // Mutations publish updates to all subscribers with audit metadata separate.
  r = await s.request({ v: 1, id: 'm1', op: 'apply', event: [ 'key', 'A->' ], base_seq: 1,
                        source: 'test', actor: 'key' })
  check(r.ok === true && r.seq === 2 && r.audit && r.audit.actor === 'key', 'm1 failed/audit missing')
  for (const sub of [ 'sub-0', 'sub-1', 'sub-2' ]) {
    ev = await s.waitEvent(e => e.subscriber === sub && e.seq === 2, sub + ' event seq=2')
    check(ev.audit && ev.audit.source === 'test' && ev.audit.actor === 'key',
          sub + ' event audit missing')
  }
  r = await s.request({ v: 1, id: 'm2', op: 'apply', event: [ 'type', 'beta\n' ], base_seq: 2 })
  check(r.ok === true && r.seq === 3, 'm2 failed')
  for (const sub of [ 'sub-0', 'sub-1', 'sub-2' ])
    ev = await s.waitEvent(e => e.subscriber === sub && e.seq === 3, sub + ' event seq=3')

  const eventsBySub = {}
  for (const sub of [ 'sub-0', 'sub-1', 'sub-2' ])
    eventsBySub[ sub ] = []
  for (const item of s.history) {
    if (item.value.type === 'event' && eventsBySub[ item.value.subscriber ])
      eventsBySub[ item.value.subscriber ].push(item.value.seq)
  }
  check(eventsBySub[ 'sub-0' ].join(',') === '1,2,3', 'sub-0 events=' + eventsBySub[ 'sub-0' ].join(','))
  check(eventsBySub[ 'sub-1' ].join(',') === '1,2,3', 'sub-1 events=' + eventsBySub[ 'sub-1' ].join(','))
  check(eventsBySub[ 'sub-2' ].join(',') === '1,2,3', 'sub-2 events=' + eventsBySub[ 'sub-2' ].join(','))
  check(s.lines.filter(l => l.value.type === 'event' && l.value.seq === 0).length === 0,
        'unexpected seq=0 event')

  r = await s.request({ v: 1, id: 'state', op: 'state' })
  check(r.ok === true && r.seq === 3 && r.view.seq === 3 &&
        r.view.buffer.text === 'alpha\nbeta\n', 'subscribe final state mismatch')

  await s.close()
  console.log('protocol-v1-check: PASS subscribe since_seq/initial/coalescing/events/audit (sub->seq map 1,2,3)')
}

async function testAuditIsolation(tempRoot) {
  async function runSeq(label, withAudit) {
    const work = Path.join(tempRoot, 'audit-' + label + '-work')

    writeFixture(work, openEditSaveFixture)
    const s = new V1Session(v1Args(work))
    const meta = withAudit ? { source: 'test', actor: 'agent:ses_audit' } : {}

    await hello(s, 'h')
    let r = await s.request({ v: 1, id: 'o', op: 'open', path: 'a.txt', base_seq: 0, ...meta })
    check(r.ok === true && r.seq === 1, label + ' open failed')
    if (withAudit)
      check(r.audit && r.audit.source === 'test' && r.audit.actor === 'agent:ses_audit', 'audit missing on open')
    else
      check(r.audit == null, 'audit unexpectedly present')

    r = await s.request({ v: 1, id: 'k', op: 'apply', event: [ 'key', 'A->' ], base_seq: 1, ...meta })
    check(r.ok === true && r.seq === 2, label + ' key failed')
    if (withAudit)
      check(r.audit && r.audit.actor === 'agent:ses_audit', 'audit missing on apply')
    r = await s.request({ v: 1, id: 't', op: 'apply', event: [ 'type', 'beta\n' ], base_seq: 2, ...meta })
    check(r.ok === true && r.seq === 3, label + ' type failed')
    if (withAudit)
      check(r.audit && r.audit.actor === 'agent:ses_audit', 'audit missing on type')
    r = await s.request({ v: 1, id: 's', op: 'save', base_seq: 3, ...meta })
    check(r.ok === true && r.seq === 4, label + ' save failed')
    r = await s.request({ v: 1, id: 'st', op: 'state' })
    check(r.ok === true && r.seq === 4, label + ' state failed')
    const out = { state: r.state, frame: r.frame, view: JSON.stringify(r.view),
                  workspace: Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') }

    await s.close()
    return out
  }

  const plain = await runSeq('plain', false)
  const audited = await runSeq('audited', true)

  check(plain.state === audited.state, 'audit changed canonical .state bytes')
  check(plain.frame === audited.frame, 'audit changed canonical .frame bytes')
  check(plain.view === audited.view, 'audit changed structured view')
  check(plain.workspace === audited.workspace, 'audit changed workspace bytes')
  check(plain.state.includes('agent:ses_audit') === false &&
        audited.state.includes('agent:ses_audit') === false &&
        audited.frame.includes('agent:ses_audit') === false &&
        audited.view.includes('agent:ses_audit') === false,
        'audit metadata leaked into canonical state/frame/view')
  console.log('protocol-v1-check: PASS source/actor audit separate from canonical state/frame/view')
}

async function v1ScenarioSession(tempRoot, label, work, fixture, scenarioPath, steps) {
  writeFixture(work, fixture)
  const s = new V1Session(v1Args(work, [ '--context-id', 'ctx-' + label, '--role', 'edit' ]))
  const seqs = []

  await hello(s, 'h')
  for (let i = 0; i < steps.length; i++) {
    const step = steps[ i ]
    const res = await s.request({ v: 1, id: 'r' + (i + 1), ...step })

    check(res.ok === true, label + ' step ' + (i + 1) + ' failed: ' + JSON.stringify(res).slice(0, 300))
    seqs.push(res.seq)
  }
  const st = await s.request({ v: 1, id: 'final', op: 'state' })

  check(st.ok === true && st.seq === seqs[ seqs.length - 1 ], label + ' final state seq mismatch')
  const directBin = baselineArg || binary
  const direct = runDirectScenario(tempRoot, directBin, scenarioPath, fixture)

  check(st.state === direct.state, label + ': v1 canonical .state differs from baseline')
  check(st.frame === direct.frame, label + ': v1 canonical .frame differs from baseline')
  checkContractFiles(tempRoot, label, st.state, st.frame)
  await s.close()
  return { state: st.state, frame: st.frame, view: st.view, seqs }
}

async function testCanonicalParity(tempRoot) {
  const openScenario = Path.join(repoRoot, 'scenarios', 'open-edit-save.scn')
  const openSteps = [
    { op: 'open', path: 'a.txt', base_seq: 0 },
    { op: 'apply', event: [ 'key', 'A->' ], base_seq: 1 },
    { op: 'apply', event: [ 'type', 'beta\n' ], base_seq: 2 },
    { op: 'apply', event: [ 'key', 'C-x C-s' ], base_seq: 3 },
    { op: 'save', base_seq: 4 },
  ]
  const open1 = await v1ScenarioSession(tempRoot, 'open-edit-save-1',
                                       Path.join(tempRoot, 'parity-open-1'),
                                       openEditSaveFixture, openScenario, openSteps)

  check(open1.view.seq === 5 && open1.view.buffer.name === 'a.txt' &&
        open1.view.buffer.text === 'alpha\nbeta\n' && open1.view.buffer.modified === false &&
        open1.view.point.offset === 11 && open1.view.echo === 'Saved' &&
        open1.view.visible_lines[ 0 ] === 'alpha' && open1.view.visible_lines[ 1 ] === 'beta',
        'open-edit-save view fields mismatch')
  check(open1.seqs.join(',') === '1,2,3,4,5', 'open-edit-save seqs=' + open1.seqs.join(','))

  // Deterministic across fresh clients/processes with the same request stream.
  const open2 = await v1ScenarioSession(tempRoot, 'open-edit-save-2',
                                       Path.join(tempRoot, 'parity-open-2'),
                                       openEditSaveFixture, openScenario, openSteps)
  check(open1.state === open2.state && open1.frame === open2.frame &&
        open1.seqs.join(',') === open2.seqs.join(','),
        'v1 session not deterministic across fresh clients')

  const searchScenario = Path.join(repoRoot, 'host-wayland', 'search-forward.scn')
  const searchSteps = [
    { op: 'open', path: 'search.txt', base_seq: 0 },
    { op: 'apply', event: [ 'key', 'C-s' ], base_seq: 1 },
    { op: 'apply', event: [ 'type', 'three' ], base_seq: 2 },
  ]
  const search = await v1ScenarioSession(tempRoot, 'search-forward',
                                         Path.join(tempRoot, 'parity-search'),
                                         searchFixture, searchScenario, searchSteps)

  check(search.view.seq === 3 && search.view.buffer.name === 'search.txt' &&
        search.view.point.offset === 13 && search.view.prompt.active === true &&
        search.view.prompt.kind === 'search' && search.view.prompt.text === 'three',
        'search-forward view fields mismatch')

  const baselineNote = baselineArg ? 'C baseline' : 'direct scenario (no C baseline arg)'

  console.log('protocol-v1-check: PASS canonical .state/.frame parity vs ' + baselineNote +
              ' (open-edit-save, search-forward), deterministic fresh clients, contracts')
}

function testLegacyV0(tempRoot) {
  const workDefault = Path.join(tempRoot, 'legacy-default')
  const workExplicit = Path.join(tempRoot, 'legacy-explicit')

  writeFixture(workDefault, openEditSaveFixture)
  writeFixture(workExplicit, openEditSaveFixture)
  const requests = [
    { op: 'open', path: 'a.txt' },
    { op: 'apply', event: [ 'key', 'A->' ] },
    { op: 'apply', event: [ 'type', 'beta\n' ] },
    { op: 'apply', event: [ 'key', 'C-x C-s' ] },
    { op: 'save' },
    { op: 'state' },
    { op: 'invalid-op' },
    { op: 'state' },
  ]
  const input = requests.map(r => JSON.stringify(r)).join('\n') + '\n'

  function runLegacy(work, extra) {
    return spawnSync(binary, [ '--protocol', 'stdio', ...extra, '--work', work ],
                     { input, encoding: 'utf8' })
  }
  const a = runLegacy(workDefault, [])
  const b = runLegacy(workExplicit, [ '--protocol-version', '0' ])

  check(!a.error && a.status === 0, 'legacy v0 default failed: ' + (a.stderr || '').trim())
  check(!b.error && b.status === 0, 'legacy v0 explicit failed: ' + (b.stderr || '').trim())
  check(a.stderr === '' && b.stderr === '', 'legacy v0 wrote stderr')
  check(a.stdout === b.stdout, 'legacy default and --protocol-version 0 outputs differ')
  const lines = a.stdout.trim().split('\n').map(l => JSON.parse(l))

  check(lines.length === requests.length, 'legacy response count want ' + requests.length +
        ' got ' + lines.length)
  for (const res of lines) {
    check(res.v === undefined && res.type === undefined && res.id === undefined && res.seq === undefined,
          'legacy v0 response unexpectedly has v1 envelope fields: ' + JSON.stringify(res).slice(0, 160))
  }
  check(lines[ 6 ].ok === false && typeof lines[ 6 ].error === 'string' &&
        lines[ 6 ].error.length > 0, 'legacy invalid-op probe missing structured error')
  const stateRes = lines[ 5 ]

  check(stateRes.ok === true && typeof stateRes.state === 'string' && typeof stateRes.frame === 'string',
        'legacy state response missing state/frame')
  const directBin = baselineArg || binary
  const direct = runDirectScenario(tempRoot, directBin,
                                   Path.join(repoRoot, 'scenarios', 'open-edit-save.scn'),
                                   openEditSaveFixture)

  check(stateRes.state === direct.state, 'legacy v0 canonical .state differs from baseline')
  check(stateRes.frame === direct.frame, 'legacy v0 canonical .frame differs from baseline')
  check(lines[ 7 ].state === stateRes.state && lines[ 7 ].frame === stateRes.frame,
        'legacy state changed after error probe')
  check(Fs.readFileSync(Path.join(workDefault, 'a.txt'), 'utf8') === 'alpha\nbeta\n',
        'legacy v0 workspace bytes mismatch')
  console.log('protocol-v1-check: PASS legacy M2-T0 v0 compatibility (default == --protocol-version 0, canonical parity)')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  if (baselineArg != null && !Fs.existsSync(baselineArg))
    fail('missing C baseline binary ' + baselineArg)
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-service-v1-'))

  try {
    await testMainFlow(tempRoot)
    await testNegotiation(tempRoot)
    await testSubscribe(tempRoot)
    await testAuditIsolation(tempRoot)
    await testCanonicalParity(tempRoot)
    testLegacyV0(tempRoot)
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
  console.log('protocol-v1-check: PASS all M3-T1 checks')
}

try {
  await main()
}
catch (err) {
  console.error('protocol-v1-check: FAIL ' + String(err?.message || err))
  Process.exit(1)
}
