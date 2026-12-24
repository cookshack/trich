#!/usr/bin/env node

// M5-T7 adversarial/soak acceptance check: malformed/oversized/invalid input
// resilience over stdio+socket, auth/roles/default-deny and token non-leak,
// concurrent clients/conflicts/rapid storm/slow subscriber/reconnect cleanup,
// Dir watcher burst coalescing/quiet ticks/disabled/deleted-recreated/symlink
// safety, Dir/file symlink and path confinement, and adversarial restore
// corruption/escape rejection without serving outside the workspace.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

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

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function modeOf(path) {
  return Fs.statSync(path).mode & 0o777
}

function tempRoot() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-hardening-check-'))
}

async function waitForFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(5)
  }
}

function snapshotTree(root) {
  const out = []

  function walk(dir, rel) {
    let entries

    try {
      entries = Fs.readdirSync(dir, { withFileTypes: true })
    }
    catch (err) {
      return
    }
    entries.sort((a, b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0)
    for (const de of entries) {
      const p = Path.join(dir, de.name)
      const r = rel ? rel + '/' + de.name : de.name
      const st = Fs.lstatSync(p)

      if (st.isSymbolicLink())
        out.push(r + '|l|' + Fs.readlinkSync(p))
      else if (st.isDirectory()) {
        out.push(r + '|d')
        walk(p, r)
      } else if (st.isFile())
        out.push(r + '|f|' + Fs.readFileSync(p).toString('base64'))
      else
        out.push(r + '|o')
    }
  }
  if (Fs.existsSync(root))
    walk(root, '')
  return out.join('\n')
}

function clone(obj) {
  return JSON.parse(JSON.stringify(obj))
}

class LineClient {
  constructor() {
    this.lines = []
    this.events = []
    this.allRaw = []
    this.waiters = []
    this.buffer = Buffer.alloc(0)
    this.closed = false
    this.fatal = null
    this.closePromise = null
  }

  attach(stream) {
    stream.on('data', chunk => this.onData(chunk))
  }

  onData(chunk) {
    const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)

    this.buffer = Buffer.concat([ this.buffer, buf ])
    for (;;) {
      const nl = this.buffer.indexOf(10)

      if (nl < 0)
        break
      let rawBuf = this.buffer.subarray(0, nl)

      this.buffer = this.buffer.subarray(nl + 1)
      if (rawBuf.length > 0 && rawBuf[rawBuf.length - 1] === 13)
        rawBuf = rawBuf.subarray(0, rawBuf.length - 1)
      if (rawBuf.toString('utf8').trim() == '')
        continue
      const raw = rawBuf.toString('utf8')

      this.allRaw.push(raw)
      let value

      try {
        value = JSON.parse(raw)
      }
      catch (err) {
        this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 200))
        this.wake()
        return
      }
      const item = { raw, value }

      this.lines.push(item)
      if (value && value.type === 'event')
        this.events.push(value)
      this.wake()
    }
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

  waitFor(pred, description, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(l => pred(l.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred: l => pred(l.value),
        rejectFatal: opts.rejectFatal === true,
        closedPred: opts.closedPred || null,
        resolve: item => { clearTimeout(timer); resolve(item) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        const buffered = this.lines.slice(0, 4).map(l => l.raw.slice(0, 160)).join(' || ')

        reject(new Error('timeout waiting for ' + description + '; closed=' + this.closed +
                         ' buffered=' + buffered))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  sendRaw(text) {
    if (this.closed)
      throw new Error('client already closed')
    this.writeRaw(text)
  }

  send(obj) {
    this.sendRaw(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + JSON.stringify(obj.id), timeoutMs, { rejectFatal: true })

    return item.value
  }

  async rawRequest(line, pred, description, timeoutMs = 5000) {
    this.sendRaw(line)
    const item = await this.waitFor(
      v => v && v.type === 'response' && pred(v),
      description || 'raw response', timeoutMs, { rejectFatal: true })

    return item.value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(
      v => v && v.type === 'event' && pred(v),
      description || 'event', timeoutMs, { rejectFatal: true })

    return item.value
  }
}

class StdioClient extends LineClient {
  constructor(args, env = null) {
    super()
    this.stderr = ''
    this.stdoutText = ''
    this.child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ], env: env || Process.env })
    this.attach(this.child.stdout)
    this.child.stdout.on('data', c => { this.stdoutText += c.toString('utf8') })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
    this.child.stdin.on('error', () => {})
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.closed = true
        this.exitInfo = { code, signal }
        this.wake()
        resolve(this.exitInfo)
      })
    })
  }

  writeRaw(text) {
    if (this.child.stdin.destroyed)
      throw new Error('stdio already closed')
    this.child.stdin.write(text)
  }

  endStdin() {
    this.child.stdin.end()
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer

    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('stdio: timeout waiting for exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return r
  }

  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.child.kill(signal)
  }
}

class SocketClient extends LineClient {
  constructor(socketPath) {
    super()
    this.socketPath = socketPath
    this.socket = Net.createConnection({ path: socketPath })
    this.attach(this.socket)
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
    this.connectPromise = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
  }

  async connect() {
    await this.connectPromise
    return this
  }

  writeRaw(text) {
    this.socket.write(text)
  }

  pause() {
    this.socket.pause()
  }

  resume() {
    this.socket.resume()
  }

  async waitClosed(timeoutMs = 3000) {
    if (this.closed)
      return true
    await this.waitFor(() => false, 'socket close', timeoutMs, { closedPred: () => this.closed })
    return this.closed
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
    return this.closePromise
  }
}

class ServiceProc {
  constructor(args, label, env = null) {
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.child = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ], env: env || Process.env })
    this.child.stdout.setEncoding('utf8')
    this.child.stderr.setEncoding('utf8')
    this.child.stdout.on('data', c => { this.stdout += c })
    this.child.stderr.on('data', c => { this.stderr += c })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer

    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error(this.label + ': timeout waiting for exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return r
  }

  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.child.kill(signal)
  }
}

function helloReq(role = 'command', id = 'h', extra = {}) {
  return { v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role, ...extra }
}

async function stdioService(work, extraArgs = [], label = 'stdio') {
  const client = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command',
    '--context-id', 'ctx-' + label,
    ...extraArgs,
  ])

  return client
}

async function startSocket(tempRoot, name, setup, extraArgs = [], role = 'command', env = null) {
  const root = Path.join(tempRoot, name)
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  if (setup)
    setup(work, root)
  const contextID = 'ctx-' + name
  const proc = new ServiceProc([
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--work', work,
    '--context-id', contextID,
    '--role', role,
    ...extraArgs,
  ], name, env)
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  await waitForFile(tokenPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return { root, runtime, work, contextID, proc, socketPath, tokenPath, token }
}

async function connectSocket(socketPath, token, role = 'command', id = 'h') {
  const c = new SocketClient(socketPath)

  await c.connect()
  const res = await c.request(helloReq(role, id, token === undefined ? {} : { token }))
  return { c, res }
}

function assertError(res, label, baselineSeq, codes) {
  check(res && res.v === 1 && res.type === 'response' && res.ok === false,
        label + ': expected structured error response got ' + JSON.stringify(res).slice(0, 360))
  if (codes)
    check(codes.includes(res.code),
          label + ': code want ' + codes.join('|') + ' got ' + res.code +
          ' (' + JSON.stringify(res).slice(0, 300) + ')')
  check(res.seq === baselineSeq,
        label + ': error changed seq want ' + baselineSeq + ' got ' + res.seq +
        ' (' + JSON.stringify(res).slice(0, 300) + ')')
}

async function testProtocolClient(label, client, root, work, token, open) {
  const baselineFile = snapshotTree(work)
  const hello = await client.request(helloReq('command', 'hello', token === undefined ? {} : { token }))

  check(hello.ok === true && hello.context.role === 'command', label + ': hello failed: ' + JSON.stringify(hello))

  let r = await client.request({ v: 1, id: 'p-open', op: 'open', path: 'a.txt', base_seq: 0 })

  check(r.ok === true && r.seq === 1, label + ': setup open failed: ' + JSON.stringify(r).slice(0, 300))
  const editableID = r.view_id
  r = await client.request({ v: 1, id: 'p-opendir', op: 'open-dir', path: '.', base_seq: 1 })
  check(r.ok === true && r.seq === 2, label + ': setup open-dir failed: ' + JSON.stringify(r).slice(0, 300))
  const dirID = r.view_id
  r = await client.request({ v: 1, id: 'p-focus', op: 'focus', path: 'a.txt', base_seq: 2 })
  check(r.ok === true && r.seq === 3, label + ': setup focus failed: ' + JSON.stringify(r).slice(0, 300))
  const seq = 3
  const baseline = await client.request({ v: 1, id: 'p-base-state', op: 'state' })

  check(baseline.ok === true && baseline.seq === seq, label + ': baseline state failed')
  const baseState = baseline.state
  const baseFrame = baseline.frame
  const baseView = JSON.stringify(baseline.view)

  async function err(id, fields, codes, desc = id) {
    const res = await client.request({ v: 1, id, ...fields })

    assertError(res, label + ' ' + desc, seq, codes)
    if (token)
      check(JSON.stringify(res).includes(token) === false, label + ' ' + desc + ': token leaked')
    return res
  }

  // Malformed JSON / non-objects / trailing data / oversized garbage via raw lines.
  const rawCases = [
    [ 'not json\n', 'plain garbage', 'invalid_json' ],
    [ '{\n', 'truncated object', 'invalid_json' ],
    [ '{"v":1,"id":"x","op":"view"\n', 'truncated frame', 'invalid_json' ],
    [ '{"v":1,"op":"view"} trailing\n', 'trailing data', 'invalid_json' ],
    [ '{"v":1,"op":"view",}\n', 'trailing comma', 'invalid_json' ],
    [ '[1,2,3]\n', 'array top-level', 'invalid_request' ],
    [ '"string"\n', 'string top-level', 'invalid_request' ],
    [ 'null\n', 'null top-level', 'invalid_request' ],
    [ '123\n', 'number top-level', 'invalid_request' ],
    [ 'true\n', 'bool top-level', 'invalid_request' ],
    [ '{"v":1,"id":"x","op":"\\uD800"}\n', 'lone surrogate', 'invalid_json' ],
    [ '{' + 'x'.repeat(120000) + '\n', 'oversized garbage', 'invalid_json' ],
    [ '{"v":1,"id":"huge-op","op":"' + 'A'.repeat(100000) + '"}\n', 'oversized op', 'unknown_op' ],
  ]

  for (const [ raw, desc, wantCode ] of rawCases) {
    const res = await client.rawRequest(raw,
      v => v.id === null || v.id === undefined || v.id === 'huge-op',
      label + ' raw response ' + desc)

    check(res.ok === false && res.seq === seq && res.v === 1 && res.type === 'response',
          label + ' raw ' + desc + ': mismatch ' + JSON.stringify(res).slice(0, 300))
    if (desc == 'oversized op')
      check(res.code === 'unknown_op' && res.id === 'huge-op', label + ' huge op response mismatch')
    else
      check(res.code === wantCode && res.id === null && res.error.length <= 255,
            label + ' raw ' + desc + ': want ' + wantCode + ' got ' + JSON.stringify(res).slice(0, 300))
  }

  // Invalid UTF-8 bytes in a JSON line must be rejected as a whole (no file).
  {
    const raw = Buffer.concat([
      Buffer.from('{"v":1,"id":"raw-utf8","op":"dir","view":"' + dirID +
                  '","action":"create","name":"bad'),
      Buffer.from([ 0xff ]),
      Buffer.from('name","base_seq":' + seq + '}\n'),
    ])
    const res = await client.rawRequest(raw, v => v && v.type === 'response',
                                        label + ' invalid UTF-8 line')

    check(res.ok === false && res.seq === seq && res.code === 'invalid_json' && res.id === null,
          label + ': invalid UTF-8 line not rejected cleanly: ' + JSON.stringify(res).slice(0, 300))
  }

  // Invalid envelope / fields / types / id / audit / base_seq.
  await err('e-missing-op', { v: 1 }, [ 'invalid_request' ])
  await err('e-op-num', { v: 1, op: 5 }, [ 'invalid_request' ])
  await err('e-op-obj', { v: 1, op: {} }, [ 'invalid_request' ])
  await err('e-op-empty', { v: 1, op: '' }, [ 'unknown_op' ])
  await err('e-op-long', { v: 1, op: 'Z'.repeat(2000) }, [ 'unknown_op' ])
  await err('e-v-bool', { v: true, op: 'view' }, [ 'invalid_request' ])
  await err('e-v-str', { v: '1', op: 'view' }, [ 'invalid_request' ])
  await err('e-v-float', { v: 1.5, op: 'view' }, [ 'invalid_request' ])
  await err('e-v-2', { v: 2, op: 'view' }, [ 'unsupported_version' ])
  await err('e-v-0', { v: 0, op: 'view' }, [ 'unsupported_version' ])
  await err('e-audit-src', { v: 1, op: 'view', source: 7 }, [ 'invalid_audit' ])
  await err('e-audit-actor', { v: 1, op: 'view', actor: {} }, [ 'invalid_audit' ])
  for (const bad of [ -1, '0', 1.5, true, {} ]) {
    await err('e-base-open-' + String(bad), { v: 1, op: 'open', path: 'a.txt', base_seq: bad }, [ 'invalid_base_seq' ])
    await err('e-base-apply-' + String(bad), { v: 1, op: 'apply', event: [ 'type', 'X' ], base_seq: bad }, [ 'invalid_base_seq' ])
    await err('e-base-save-' + String(bad), { v: 1, op: 'save', base_seq: bad }, [ 'invalid_base_seq' ])
    await err('e-base-dir-' + String(bad), { v: 1, op: 'dir', view: dirID, action: 'refresh', base_seq: bad }, [ 'invalid_base_seq' ])
    await err('e-base-openfile-' + String(bad), { v: 1, op: 'open-file', path: 'a.txt', base_seq: bad }, [ 'invalid_base_seq' ])
  }
  // Stale base_seq conflicts are no-ops and include current snapshot.
  {
    const res = await client.request({ v: 1, id: 'e-stale-apply', op: 'apply', event: [ 'type', 'STALE' ], base_seq: 0 })

    assertError(res, label + ' stale apply', seq, [ 'conflict' ])
    check(res.base_seq === 0 && res.current_seq === seq && res.view.seq === seq &&
          typeof res.state === 'string' && typeof res.frame === 'string' &&
          res.state === baseState && res.frame === baseFrame &&
          JSON.stringify(res.view) === baseView,
          label + ': stale conflict snapshot mismatch')
  }
  await err('e-stale-save', { v: 1, op: 'save', path: 'stale-save.txt', base_seq: 0 }, [ 'conflict' ])
  await err('e-stale-openfile', { v: 1, op: 'open-file', path: 'stale-create.txt', create: true, base_seq: 0 }, [ 'conflict' ])
  await err('e-stale-dir', { v: 1, op: 'dir', view: dirID, action: 'create', name: 'stale-dir.txt', base_seq: 0 }, [ 'conflict' ])
  check(!Fs.existsSync(Path.join(work, 'stale-save.txt')) &&
        !Fs.existsSync(Path.join(work, 'stale-create.txt')) &&
        !Fs.existsSync(Path.join(work, 'stale-dir.txt')),
        label + ': stale conflict wrote files')

  // Reserved / unknown / forbidden ops default deny.
  for (const op of [ 'resize', 'set-point', 'scroll', 'attach', 'detach', 'propose' ]) {
    const res = await client.request({ v: 1, id: 'res-' + op, op })

    assertError(res, label + ' reserved ' + op, seq, [ 'not_implemented' ])
    check(res.reserved === true && Array.isArray(res.reserved_ops), label + ': reserved flag missing for ' + op)
  }
  for (const op of [ 'nope', 'shell', 'lsp', 'clipboard', 'proposal' ])
    await err('e-unknown-' + op, { v: 1, op }, [ 'unknown_op' ])

  // Unknown targets / invalid action shapes.
  await err('e-focus-view', { v: 1, op: 'focus', view: 'view-999', base_seq: seq }, [ 'view_not_found' ])
  await err('e-focus-session', { v: 1, op: 'focus', session: 'ses_nope', base_seq: seq }, [ 'session_not_found' ])
  await err('e-focus-pane', { v: 1, op: 'focus', pane: 'pane-999', base_seq: seq }, [ 'pane_not_found' ])
  await err('e-focus-path', { v: 1, op: 'focus', path: 'nope.txt', base_seq: seq }, [ 'view_not_found' ])
  await err('e-focus-dir', { v: 1, op: 'focus', dir: 'nope', base_seq: seq }, [ 'view_not_found' ])
  await err('e-tab-view', { v: 1, op: 'tab', action: 'select', view: 'view-999', base_seq: seq }, [ 'view_not_found' ])
  await err('e-tab-action', { v: 1, op: 'tab', action: 'bogus', base_seq: seq }, [ 'invalid_request' ])
  await err('e-tab-close', { v: 1, op: 'tab', action: 'close', view: 'view-999', base_seq: seq }, [ 'view_not_found' ])
  await err('e-pane-focus', { v: 1, op: 'pane', action: 'focus', pane: 'pane-999', base_seq: seq }, [ 'pane_not_found' ])
  await err('e-pane-action', { v: 1, op: 'pane', action: 'bogus', base_seq: seq }, [ 'invalid_request' ])
  await err('e-history-action', { v: 1, op: 'history', action: 'bogus', base_seq: seq }, [ 'invalid_request' ])
  await err('e-scroll-view', { v: 1, op: 'view-scroll', view: 'view-999', base_seq: seq }, [ 'view_not_found' ])
  await err('e-scroll-pane', { v: 1, op: 'view-scroll', pane: 'pane-999', base_seq: seq }, [ 'pane_not_found' ])
  await err('e-scroll-neg', { v: 1, op: 'view-scroll', x: -1, base_seq: seq }, [ 'invalid_request' ])
  await err('e-scroll-type', { v: 1, op: 'view-scroll', y: '1', base_seq: seq }, [ 'invalid_request' ])
  await err('e-attn-bogus', { v: 1, op: 'attention', action: 'bogus', base_seq: seq }, [ 'invalid_request' ])
  {
    const res = await client.request({ v: 1, id: 'e-attn-empty', op: 'attention', action: 'next', base_seq: seq })

    check(res.ok === false && res.code === 'no_attention' && res.seq === seq,
          label + ': empty attention error mismatch: ' + JSON.stringify(res).slice(0, 300))
    const list = await client.request({ v: 1, id: 'e-attn-list', op: 'attention', action: 'list' })

    check(list.ok === true && list.seq === seq && Array.isArray(list.attention) && list.total === 0,
          label + ': attention list mismatch')
  }
  for (const [ id, op, fields ] of [
    [ 'e-code-prompt', 'code-prompt', { text: 'hi', base_seq: seq } ],
    [ 'e-code-steer', 'code-steer', { session: 'ses_nope', text: 'hi', base_seq: seq } ],
    [ 'e-code-interrupt', 'code-interrupt', { session: 'ses_nope', base_seq: seq } ],
    [ 'e-code-perm', 'code-permission', { session: 'ses_nope', decision: 'once', base_seq: seq } ],
    [ 'e-code-q', 'code-question', { session: 'ses_nope', answer: {}, base_seq: seq } ],
  ]) {
    const res = await client.request({ v: 1, id, op, ...fields })

    check(res.ok === false && res.seq === seq &&
          [ 'session_required', 'session_not_found' ].includes(res.code),
          label + ': ' + id + ' mismatch: ' + JSON.stringify(res).slice(0, 300))
  }

  // Open/save/apply malformed arguments and invalid events.
  await err('e-open-missing', { v: 1, op: 'open', base_seq: seq }, [ 'invalid_request' ])
  await err('e-open-num', { v: 1, op: 'open', path: 5, base_seq: seq }, [ 'invalid_request' ])
  for (const [ id, path ] of [
    [ 'e-open-missing-file', 'missing.txt' ],
    [ 'e-open-missing-parent', '../no-such-dir/escape.txt' ],
    [ 'e-open-nul', 'a\u0000.txt' ],
    [ 'e-open-ctrl', 'a\n.txt' ],
    [ 'e-open-long', 'L'.repeat(1200) ],
  ]) {
    const res = await client.request({ v: 1, id, op: 'open', path, base_seq: seq })

    check(res.ok === false && res.seq === seq &&
          [ 'event_failed', 'invalid_event', 'invalid_request' ].includes(res.code),
          label + ' ' + id + ': mismatch ' + JSON.stringify(res).slice(0, 300))
  }
  await err('e-save-num', { v: 1, op: 'save', path: 5, base_seq: seq }, [ 'invalid_request' ])
  for (const [ id, path ] of [
    [ 'e-save-file-parent', 'a.txt/x' ],
    [ 'e-save-nul', 'a\u0000b' ],
    [ 'e-save-ctrl', 'a\nb' ],
    [ 'e-save-long', 'S'.repeat(1200) ],
  ]) {
    const res = await client.request({ v: 1, id, op: 'save', path, base_seq: seq })

    check(res.ok === false && res.seq === seq &&
          [ 'event_failed', 'invalid_event', 'invalid_request' ].includes(res.code),
          label + ' ' + id + ': mismatch ' + JSON.stringify(res).slice(0, 300))
  }
  await err('e-apply-missing', { v: 1, op: 'apply', base_seq: seq }, [ 'invalid_request' ])
  for (const [ id, event ] of [
    [ 'e-apply-str', 'type' ],
    [ 'e-apply-obj', {} ],
    [ 'e-apply-empty', [] ],
    [ 'e-apply-head', [ 7, 'x' ] ],
    [ 'e-apply-arg', [ 'type', { x: 1 } ] ],
    [ 'e-apply-unknown', [ 'frobnicate', 1 ] ],
    [ 'e-apply-key', [ 'key', 5 ] ],
    [ 'e-apply-resize', [ 'resize', 0, 5 ] ],
  ]) {
    const res = await client.request({ v: 1, id, op: 'apply', event, base_seq: seq })

    check(res.ok === false && res.seq === seq &&
          [ 'invalid_event', 'event_failed', 'invalid_request' ].includes(res.code),
          label + ' ' + id + ': mismatch ' + JSON.stringify(res).slice(0, 300))
  }
  for (const kind of [ 'shell', 'lsp' ]) {
    const event = kind == 'shell'
      ? [ 'inject', kind, 'id1', 'echo hi\n' ]
      : [ 'inject', kind, 'id1', 'method', '{}' ]
    const res = await client.request({
      v: 1, id: 'e-inject-' + kind, op: 'apply', event, base_seq: seq,
    })

    check(res.ok === false && res.code === 'capability_denied' &&
          res.capability === kind && res.seq === seq,
          label + ': inject ' + kind + ' not default-denied: ' + JSON.stringify(res).slice(0, 300))
  }

  // Dir op invalid action/path/name/view and field types.
  await err('e-dir-act-num', { v: 1, op: 'dir', view: dirID, action: 5, base_seq: seq }, [ 'invalid_request' ])
  await err('e-dir-act-bogus', { v: 1, op: 'dir', view: dirID, action: 'bogus', base_seq: seq }, [ 'invalid_request' ])
  await err('e-dir-view', { v: 1, op: 'dir', view: 'view-999', action: 'refresh', base_seq: seq }, [ 'view_not_found' ])
  await err('e-dir-notlist', { v: 1, op: 'dir', view: editableID, action: 'refresh', base_seq: seq }, [ 'listing_required' ])
  await err('e-dir-nolist', { v: 1, op: 'dir', action: 'refresh', base_seq: seq }, [ 'listing_required' ])
  await err('e-dir-noarg', { v: 1, op: 'dir', view: dirID, action: 'create', base_seq: seq }, [ 'invalid_request' ])
  await err('e-dir-type', { v: 1, op: 'dir', view: dirID, action: 'create', name: 5, base_seq: seq }, [ 'invalid_request' ])
  await err('e-dir-bool', { v: 1, op: 'dir', view: dirID, action: 'delete', path: 'a.txt', recursive: 'yes', base_seq: seq }, [ 'invalid_request' ])
  await err('e-dir-sort', { v: 1, op: 'dir', view: dirID, action: 'sort', value: 'bogus', base_seq: seq }, [ 'invalid_request' ])
  await err('e-dir-select', { v: 1, op: 'dir', view: dirID, action: 'select', index: -1, base_seq: seq }, [ 'invalid_request' ])
  for (const [ id, fields, codes ] of [
    [ 'e-dir-create-missing-parent', { action: 'create', name: '../no-such-dir/escape.txt' }, [ 'not_found' ] ],
    [ 'e-dir-create-nul', { action: 'create', name: 'bad\u0000name' }, [ 'invalid_path' ] ],
    [ 'e-dir-create-ctrl', { action: 'create', name: 'bad\nname' }, [ 'invalid_path' ] ],
    [ 'e-dir-create-dot', { action: 'create', name: '.' }, [ 'invalid_path' ] ],
    [ 'e-dir-create-dotdot', { action: 'create', name: '..' }, [ 'already_exists' ] ],
    [ 'e-dir-create-empty', { action: 'create', name: '' }, [ 'invalid_path' ] ],
    [ 'e-dir-create-long', { action: 'create', name: 'N'.repeat(400) }, [ 'event_failed', 'invalid_path' ] ],
    [ 'e-dir-mkdir-root', { action: 'mkdir', path: '.' }, [ 'invalid_path' ] ],
    [ 'e-dir-mkdir-missing-parent', { action: 'mkdir', path: '../no-such-dir/escape-dir' }, [ 'not_found' ] ],
    [ 'e-dir-rename-no-to', { action: 'rename', from: 'a.txt' }, [ 'invalid_request' ] ],
    [ 'e-dir-rename-cycle', { action: 'rename', from: 'sub', to: 'sub/inner' }, [ 'invalid_path' ] ],
    [ 'e-dir-copy-cycle', { action: 'copy', from: 'sub', to: 'sub/inner', recursive: true }, [ 'invalid_path' ] ],
    [ 'e-dir-copy-sym', { action: 'copy', from: 'inside-link', to: 'inside-copy.txt' }, [ 'invalid_path' ] ],
    [ 'e-dir-delete-root', { action: 'delete', path: '.' }, [ 'invalid_path' ] ],
    [ 'e-dir-delete-nul', { action: 'delete', path: 'a\u0000b' }, [ 'invalid_path' ] ],
    [ 'e-dir-mark-root', { action: 'mark', path: '.' }, [ 'invalid_path' ] ],
    [ 'e-dir-mark-missing', { action: 'mark', path: 'missing-mark.txt' }, [ 'not_found' ] ],
    [ 'e-dir-reveal-missing', { action: 'reveal', path: 'missing-reveal' }, [ 'not_found' ] ],
  ])
    await err(id, { v: 1, op: 'dir', view: dirID, base_seq: seq, ...fields }, codes)

  // Audit metadata is sanitized/truncated and never changes state.
  {
    const res = await client.request({
      v: 1, id: 'e-audit', op: 'view',
      source: 'src\n\x7f' + 'S'.repeat(200), actor: 'agent:harden\nX',
    })

    check(res.ok === true && res.seq === seq && res.audit &&
          res.audit.source.length > 0 && res.audit.source.length <= 128 &&
          res.audit.source.includes('\n') === false && res.audit.source.includes('\x7f') === false &&
          res.audit.actor === 'agent:harden X',
          label + ': audit sanitize mismatch: ' + JSON.stringify(res.audit))
  }

  // No state/file mutation across all errors; connection/process still usable.
  const after = await client.request({ v: 1, id: 'p-after-state', op: 'state' })

  check(after.ok === true && after.seq === seq && after.state === baseState &&
        after.frame === baseFrame && JSON.stringify(after.view) === baseView,
        label + ': adversarial errors mutated context state')
  check(snapshotTree(work) === baselineFile,
        label + ': adversarial errors mutated workspace files')
  check(!Fs.existsSync(Path.join(root, 'escape.txt')) &&
        !Fs.existsSync(Path.join(work, 'stale-save.txt')) &&
        !Fs.existsSync(Path.join(work, 'stale-create.txt')) &&
        !Fs.existsSync(Path.join(work, 'stale-dir.txt')) &&
        !Fs.existsSync('/tmp/trich-hardening-abs.txt'),
        label + ': adversarial error created a file')
  r = await client.request({ v: 1, id: 'p-valid-after', op: 'apply', event: [ 'type', 'OK' ], base_seq: seq })
  check(r.ok === true && r.seq === seq + 1 && r.view.buffer && r.view.buffer.text.includes('OK'),
        label + ': valid request after errors failed: ' + JSON.stringify(r).slice(0, 300))
  if (token) {
    check(client.allRaw.join('\n').includes(token) === false,
          label + ': capability token appeared in responses/events')
  }
  if (open)
    console.log('hardening-check: PASS ' + label + ' malformed/invalid-input resilience')
}

async function testProtocolResilience(root) {
  // stdio
  {
    const work = Path.join(root, 'proto-stdio', 'work')

    Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
    Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
    Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'inner\n', 'utf8')
    Fs.symlinkSync('a.txt', Path.join(work, 'inside-link'))
    const c = await stdioService(work, [ '--dir-watch-interval', '0' ], 'proto-stdio')

    try {
      await testProtocolClient('stdio', c, Path.join(root, 'proto-stdio'), work, undefined, true)
      c.endStdin()
      const exit = await c.waitExit()

      check(exit.code === 0, 'proto-stdio exit want 0 got ' + JSON.stringify(exit))
    }
    finally {
      if (c.exitInfo == null)
        c.kill('SIGKILL')
    }
  }
  // socket
  {
    const ctx = await startSocket(root, 'proto-socket', work => {
      Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
      Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
      Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'inner\n', 'utf8')
      Fs.symlinkSync('a.txt', Path.join(work, 'inside-link'))
    }, [ '--dir-watch-interval', '0' ])
    const c = new SocketClient(ctx.socketPath)

    try {
      await c.connect()
      await testProtocolClient('socket', c, ctx.root, ctx.work, ctx.token, true)
    }
    finally {
      await c.close().catch(() => {})
      if (ctx.proc.exitInfo == null) {
        ctx.proc.kill('SIGKILL')
        await ctx.proc.waitExit().catch(() => {})
      }
    }
  }
}

async function testSocketAuthRolesSecrets(root) {
  const restorePath = Path.join(root, 'auth-restore.json')
  const ctx = await startSocket(root, 'auth', work => {
    Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
    Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
    Fs.writeFileSync(Path.join(work, 'sub', 'b.txt'), 'beta\n', 'utf8')
  }, [ '--dir-watch-interval', '0', '--restore-file', restorePath ])
  const clients = []
  const rawOutputs = []
  const baseTree = snapshotTree(ctx.work)

  try {
    check(modeOf(ctx.runtime) === 0o700 && modeOf(ctx.socketPath) === 0o600 &&
          modeOf(ctx.tokenPath) === 0o600 && ctx.token.length >= 32,
          'auth: runtime/socket/token modes or token length mismatch')

    // Missing token: pre-auth error, no context data, connection closed.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      const res = await c.request({ v: 1, id: 'missing', op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'edit' })

      check(res.ok === false && res.code === 'auth_required' && res.seq === 0 &&
            res.state === undefined && res.view === undefined && res.frame === undefined,
            'auth missing token mismatch: ' + JSON.stringify(res))
      check(await c.waitClosed(), 'auth missing token connection not closed')
      rawOutputs.push(c.allRaw.join('\n'))
    }
    // Wrong token: auth_failed and close, no token echo/state.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      const res = await c.request({
        v: 1, id: 'wrong', op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'edit', token: ctx.token + 'x',
      })

      check(res.ok === false && res.code === 'auth_failed' && res.seq === 0 &&
            res.state === undefined && res.view === undefined,
            'auth wrong token mismatch: ' + JSON.stringify(res))
      check(await c.waitClosed(), 'auth wrong token connection not closed')
      rawOutputs.push(c.allRaw.join('\n'))
      check(c.allRaw.join('\n').includes(ctx.token) === false, 'auth error echoed token')
    }
    // Wrong token type also closes.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      const res = await c.request({
        v: 1, id: 'badtype', op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'edit', token: 123,
      })

      check(res.ok === false && res.code === 'invalid_request' && res.seq === 0,
            'auth bad token type mismatch: ' + JSON.stringify(res))
      check(await c.waitClosed(), 'auth bad token type connection not closed')
      rawOutputs.push(c.allRaw.join('\n'))
    }
    // Pipelined lines after a failed auth must never be processed (no state/seq/file change).
    for (const [ mode, tok, code ] of [
      [ 'wrong-pipe', ctx.token + 'bad', 'auth_failed' ],
      [ 'missing-pipe', null, 'auth_required' ],
    ]) {
      const c = new SocketClient(ctx.socketPath)
      const h1 = { v: 1, id: 'pipe-a', op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'command' }

      if (tok !== null)
        h1.token = tok
      await c.connect()
      c.sendRaw(JSON.stringify(h1) + '\n' +
                JSON.stringify(helloReq('command', 'pipe-b', { token: ctx.token })) + '\n' +
                JSON.stringify({ v: 1, id: 'pipe-c', op: 'open', path: 'a.txt', base_seq: 0 }) + '\n')
      const first = await c.waitFor(v => v.type === 'response' && v.id === 'pipe-a', 'piped auth error', 3000)

      check(first.value.ok === false && first.value.code === code && first.value.seq === 0,
            'pipelined auth failure mismatch: ' + JSON.stringify(first.value))
      check(await c.waitClosed(), 'pipelined auth failure connection not closed')
      rawOutputs.push(c.allRaw.join('\n'))
      check(ctx.proc.exitInfo == null, 'service exited after auth failure pipeline')
    }
    {
      const probe = await connectSocket(ctx.socketPath, ctx.token, 'command', 'pipe-probe')

      clients.push(probe.c)
      const v = await probe.c.request({ v: 1, id: 'pipe-view', op: 'view' })

      check(v.ok === true && v.seq === 0 && v.view.buffer === null,
            'auth failure pipeline mutated state: ' + JSON.stringify(v).slice(0, 300))
      check(Fs.readFileSync(Path.join(ctx.work, 'a.txt'), 'utf8') === 'alpha\n',
            'auth failure pipeline wrote file')
    }

    // Ops before hello return hello_required; later valid hello on same connection succeeds.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      for (const [ id, op ] of [
        [ 'pre-view', 'view' ], [ 'pre-state', 'state' ], [ 'pre-open', 'open' ],
        [ 'pre-apply', 'apply' ], [ 'pre-save', 'save' ], [ 'pre-open-file', 'open-file' ],
        [ 'pre-dir', 'dir' ], [ 'pre-attn', 'attention' ], [ 'pre-restore', 'restore-save' ],
        [ 'pre-life', 'lifecycle' ], [ 'pre-quit', 'quit' ], [ 'pre-sub', 'subscribe' ],
        [ 'pre-resize', 'resize' ], [ 'pre-unknown', 'nope' ],
      ]) {
        const res = await c.request({ v: 1, id, op })

        assertError(res, 'pre-auth ' + op, 0, [ 'hello_required' ])
        check(res.state === undefined && res.view === undefined,
              'pre-auth ' + op + ' leaked context')
      }
      const ok = await c.request(helloReq('command', 'pre-hello', { token: ctx.token }))

      check(ok.ok === true && ok.seq === 0, 'valid hello after pre-auth errors failed')
      clients.push(c)
    }

    // Read-only: reads/subscribe work; every mutating op denied with zero side effects.
    const ro = await connectSocket(ctx.socketPath, ctx.token, 'read-only', 'h-ro')

    clients.push(ro.c)
    check(ro.res.ok === true && ro.res.context.role === 'read-only' &&
          ro.res.context.max_role === 'command' && ro.res.auth === 'token' &&
          ro.res.allowed_roles.join(',') === 'read-only,edit,command',
          'read-only hello mismatch: ' + JSON.stringify(ro.res))
    check(JSON.stringify(ro.res).includes(ctx.token) === false, 'hello echoed token')
    {
      const v = await ro.c.request({ v: 1, id: 'ro-view', op: 'view' })
      const s = await ro.c.request({ v: 1, id: 'ro-state', op: 'state' })
      const sub = await ro.c.request({ v: 1, id: 'ro-sub', op: 'subscribe', since_seq: 0 })

      check(v.ok === true && v.seq === 0 && s.ok === true && s.seq === 0 &&
            sub.ok === true, 'read-only read/subscribe failed')
    }
    const roOps = [
      [ 'open', { op: 'open', path: 'a.txt', base_seq: 0 } ],
      [ 'apply', { op: 'apply', event: [ 'type', 'RO' ], base_seq: 0 } ],
      [ 'save', { op: 'save', base_seq: 0 } ],
      [ 'open-file', { op: 'open-file', path: 'a.txt', base_seq: 0 } ],
      [ 'open-file-create', { op: 'open-file', path: 'ro-create.txt', create: true, base_seq: 0 } ],
      [ 'focus', { op: 'focus', path: 'a.txt', base_seq: 0 } ],
      [ 'tab', { op: 'tab', action: 'select', view: 'view-0', base_seq: 0 } ],
      [ 'pane', { op: 'pane', action: 'split', base_seq: 0 } ],
      [ 'history', { op: 'history', action: 'back', base_seq: 0 } ],
      [ 'view-scroll', { op: 'view-scroll', y: 1, base_seq: 0 } ],
      [ 'open-dir', { op: 'open-dir', path: '.', base_seq: 0 } ],
      [ 'dir-create', { op: 'dir', action: 'create', name: 'ro.txt', base_seq: 0 } ],
      [ 'dir-mkdir', { op: 'dir', action: 'mkdir', name: 'ro-dir', base_seq: 0 } ],
      [ 'dir-rename', { op: 'dir', action: 'rename', from: 'a.txt', to: 'ro-moved.txt', base_seq: 0 } ],
      [ 'dir-delete', { op: 'dir', action: 'delete', path: 'a.txt', base_seq: 0 } ],
      [ 'dir-copy', { op: 'dir', action: 'copy', from: 'a.txt', to: 'ro-copy.txt', base_seq: 0 } ],
      [ 'dir-mark', { op: 'dir', action: 'mark', path: 'a.txt', base_seq: 0 } ],
      [ 'dir-clear-marks', { op: 'dir', action: 'clear-marks', base_seq: 0 } ],
      [ 'dir-reveal', { op: 'dir', action: 'reveal', path: 'a.txt', base_seq: 0 } ],
      [ 'attention', { op: 'attention', action: 'next', base_seq: 0 } ],
      [ 'attention-list', { op: 'attention', action: 'list', base_seq: 0 } ],
      [ 'code-prompt', { op: 'code-prompt', session: 'ses_x', text: 'hi', base_seq: 0 } ],
      [ 'code-steer', { op: 'code-steer', session: 'ses_x', text: 'hi', base_seq: 0 } ],
      [ 'code-interrupt', { op: 'code-interrupt', session: 'ses_x', base_seq: 0 } ],
      [ 'code-permission', { op: 'code-permission', session: 'ses_x', decision: 'once', base_seq: 0 } ],
      [ 'code-question', { op: 'code-question', session: 'ses_x', answer: {}, base_seq: 0 } ],
      [ 'restore-save', { op: 'restore-save' } ],
      [ 'lifecycle-status', { op: 'lifecycle', action: 'status' } ],
      [ 'lifecycle-quit', { op: 'lifecycle', action: 'quit' } ],
      [ 'quit', { op: 'quit' } ],
    ]

    for (const [ id, req ] of roOps) {
      const res = await ro.c.request({ v: 1, id: 'ro-' + id, ...req })

      assertError(res, 'read-only ' + id, 0, [ 'capability_denied' ])
      check(res.role === 'read-only', 'read-only denial role missing for ' + id)
      check(JSON.stringify(res).includes(ctx.token) === false, 'read-only denial leaked token')
    }
    for (const op of [ 'resize', 'set-point', 'scroll', 'attach', 'detach', 'propose' ]) {
      const res = await ro.c.request({ v: 1, id: 'ro-res-' + op, op })

      assertError(res, 'read-only reserved ' + op, 0, [ 'not_implemented' ])
    }
    const roAfter = await ro.c.request({ v: 1, id: 'ro-after', op: 'state' })

    check(roAfter.ok === true && roAfter.seq === 0 && roAfter.view.buffer === null &&
          ro.c.events.length === 0, 'read-only denials mutated state or emitted events')
    check(snapshotTree(ctx.work) === baseTree, 'read-only denials mutated workspace files')

    // Edit role: inject shell/lsp, top-level forbidden ops, lifecycle/quit/restore denied.
    const ed = await connectSocket(ctx.socketPath, ctx.token, 'edit', 'h-ed')

    clients.push(ed.c)
    for (const [ id, req, code ] of [
      [ 'ed-shell', { op: 'apply', event: [ 'inject', 'shell', 's1', 'id\n' ], base_seq: 0 }, 'capability_denied' ],
      [ 'ed-lsp', { op: 'apply', event: [ 'inject', 'lsp', 'l1', 'm', '{}' ], base_seq: 0 }, 'capability_denied' ],
      [ 'ed-life', { op: 'lifecycle', action: 'status' }, 'capability_denied' ],
      [ 'ed-life-quit', { op: 'lifecycle', action: 'quit' }, 'capability_denied' ],
      [ 'ed-quit', { op: 'quit' }, 'capability_denied' ],
      [ 'ed-restore', { op: 'restore-save' }, 'capability_denied' ],
      [ 'ed-shell-top', { op: 'shell' }, 'unknown_op' ],
      [ 'ed-lsp-top', { op: 'lsp' }, 'unknown_op' ],
      [ 'ed-clip', { op: 'clipboard' }, 'unknown_op' ],
      [ 'ed-proposal-top', { op: 'proposal' }, 'unknown_op' ],
      [ 'ed-propose', { op: 'propose' }, 'not_implemented' ],
    ]) {
      const res = await ed.c.request({ v: 1, id, ...req })

      assertError(res, 'edit ' + id, 0, [ code ])
    }
    check(snapshotTree(ctx.work) === baseTree, 'edit denials mutated workspace files')
    {
      const badRole = await connectSocket(ctx.socketPath, ctx.token, 'proposal', 'h-prop')

      check(badRole.res.ok === false && badRole.res.code === 'role_mismatch' &&
            badRole.res.seq === 0, 'proposal role not rejected')
      await badRole.c.close()
    }

    // Command role writes restore + edits; token/secret never leaks anywhere.
    const cmd = await connectSocket(ctx.socketPath, ctx.token, 'command', 'h-cmd')

    clients.push(cmd.c)
    let r = await cmd.c.request({
      v: 1, id: 'cmd-open', op: 'open', path: 'a.txt', base_seq: 0,
      source: 'test', actor: 'agent:harden',
    })

    check(r.ok === true && r.seq === 1 && r.audit && r.audit.actor === 'agent:harden',
          'command open failed: ' + JSON.stringify(r).slice(0, 300))
    r = await cmd.c.request({ v: 1, id: 'cmd-edit', op: 'apply', event: [ 'type', 'SECRET-MARKER' ], base_seq: 1 })

    check(r.ok === true && r.seq === 2, 'command edit failed')
    const sub = await cmd.c.request({ v: 1, id: 'cmd-sub', op: 'subscribe', since_seq: 2 })

    check(sub.ok === true, 'command subscribe failed')
    r = await cmd.c.request({ v: 1, id: 'cmd-save', op: 'save', base_seq: 2 })

    check(r.ok === true && r.seq === 3, 'command save failed')
    r = await cmd.c.request({ v: 1, id: 'cmd-restore', op: 'restore-save' })

    check(r.ok === true && r.seq === 3 && Fs.existsSync(restorePath),
          'command restore-save failed: ' + JSON.stringify(r).slice(0, 300))
    check(modeOf(restorePath) === 0o600, 'restore file mode want 0600 got ' + modeOf(restorePath).toString(8))
    const restoreText = Fs.readFileSync(restorePath, 'utf8')

    check(restoreText.includes(ctx.token) === false &&
          restoreText.includes('"token"') === false && restoreText.includes('"secret"') === false,
          'capability token/secret key leaked into restore file')
    r = await cmd.c.request({ v: 1, id: 'cmd-state', op: 'state' })
    check(r.ok === true && r.state.includes(ctx.token) === false &&
          r.frame.includes(ctx.token) === false &&
          JSON.stringify(r.view).includes(ctx.token) === false,
          'capability token leaked into state/frame/view')
    const quit = await cmd.c.request({ v: 1, id: 'cmd-quit', op: 'quit' })

    check(quit.ok === true && quit.quitting === true, 'command quit failed')
    const exit = await ctx.proc.waitExit()

    check(exit.code === 0, 'auth service quit exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
          'auth service did not clean socket/token on quit')
    await Promise.all(clients.map(c => c.close().catch(() => {})))
    const allText = [
      ...rawOutputs, ...clients.map(c => c.allRaw.join('\n')), ctx.proc.stdout, ctx.proc.stderr,
    ].join('\n')

    check(allText.includes(ctx.token) === false, 'capability token leaked into service output/logs')
    console.log('hardening-check: PASS socket auth/roles/default-deny/token-nonleak')
  }
  finally {
    await Promise.all(clients.map(c => c.close().catch(() => {})))
    if (ctx.proc.exitInfo == null) {
      ctx.proc.kill('SIGKILL')
      await ctx.proc.waitExit().catch(() => {})
    }
  }
}

async function testConcurrencyBackpressure(root) {
  const ctx = await startSocket(root, 'concurrency', work => {
    Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
  }, [ '--dir-watch-interval', '0', '--subscribe-queue', '2', '--response-queue', '256' ])
  const clients = []

  try {
    const cmd = await connectSocket(ctx.socketPath, ctx.token, 'command', 'h-cmd')
    const e1 = await connectSocket(ctx.socketPath, ctx.token, 'edit', 'h-e1')
    const e2 = await connectSocket(ctx.socketPath, ctx.token, 'edit', 'h-e2')
    const win = await connectSocket(ctx.socketPath, ctx.token, 'read-only', 'h-win')
    const reader = await connectSocket(ctx.socketPath, ctx.token, 'read-only', 'h-read')

    clients.push(cmd.c, e1.c, e2.c, win.c, reader.c)
    let r = await win.c.request({ v: 1, id: 'win-sub', op: 'subscribe', since_seq: 0 })

    check(r.ok === true, 'concurrency subscribe failed')
    r = await e1.c.request({ v: 1, id: 'e1-open', op: 'open', path: 'a.txt', base_seq: 0 })
    check(r.ok === true && r.seq === 1, 'concurrency setup open failed')
    const ev1 = await win.c.waitEvent(e => e.seq === 1 && e.audit === undefined,
                                      'window event seq1')

    check(ev1.view.buffer.name === 'a.txt', 'window seq1 view mismatch')
    let seq = 1

    // Stale base_seq from another client is a structured no-op.
    r = await e2.c.request({ v: 1, id: 'e2-stale', op: 'apply', event: [ 'type', 'STALE' ], base_seq: 0 })
    assertError(r, 'concurrency stale conflict', 1, [ 'conflict' ])
    let state = await e1.c.request({ v: 1, id: 'stale-state', op: 'state' })

    check(state.ok === true && state.seq === seq && state.view.buffer.text === 'alpha\n',
          'stale conflict mutated text')
    check(Fs.readFileSync(Path.join(ctx.work, 'a.txt'), 'utf8') === 'alpha\n',
          'stale conflict wrote file')

    // Conflicting simultaneous edits: exactly one wins, loser rebases conflict.
    const both = await Promise.all([
      e1.c.request({ v: 1, id: 'race-e1', op: 'apply', event: [ 'type', 'X' ], base_seq: seq }),
      e2.c.request({ v: 1, id: 'race-e2', op: 'apply', event: [ 'type', 'Y' ], base_seq: seq }),
    ])
    const winners = both.filter(x => x.ok === true)
    const losers = both.filter(x => x.ok === false)

    check(winners.length === 1 && losers.length === 1 && losers[0].code === 'conflict' &&
          winners[0].seq === seq + 1 && losers[0].seq === seq + 1 &&
          losers[0].current_seq === seq + 1,
          'simultaneous conflict mismatch: ' + JSON.stringify(both).slice(0, 500))
    seq++
    state = await e1.c.request({ v: 1, id: 'race-state', op: 'state' })
    check(state.seq === seq && (state.view.buffer.text === 'Xalpha\n' ||
          state.view.buffer.text === 'Yalpha\n'),
          'simultaneous conflict corrupted text: ' + JSON.stringify(state.view.buffer.text))

    // Sequential multi-client edits remain consistent and monotonic.
    const beforeSeq = seq
    for (let i = 0; i < 20; i++) {
      const c = i % 2 === 0 ? e1.c : e2.c
      r = await c.request({ v: 1, id: 'seq-edit-' + i, op: 'apply', event: [ 'type', String(i % 10) ], base_seq: seq })
      check(r.ok === true && r.seq === seq + 1, 'sequential edit ' + i + ' failed: ' +
            JSON.stringify(r).slice(0, 250))
      seq = r.seq
    }
    state = await reader.c.request({ v: 1, id: 'seq-state', op: 'state' })
    check(state.seq === seq && state.view.buffer.text.length === 'alpha\nX'.length + 20,
          'sequential edit final text/seq mismatch: ' + state.view.buffer.text.length)
    const evFinal = await win.c.waitEvent(e => e.seq === seq, 'window final sequential event')

    check(evFinal.view.seq === seq, 'window sequential event seq mismatch')
    for (let i = 1; i < win.c.events.length; i++)
      check(win.c.events[ i ].seq >= win.c.events[ i - 1 ].seq,
            'subscription event seq went backwards')

    // Rapid pipelined storm from two connections: all valid, monotonic, no deadlock.
    const stormStart = nowMs()
    const stormReqs = []

    for (let i = 0; i < 80; i++)
      stormReqs.push({ v: 1, id: 'storm-' + i, op: 'apply', event: [ 'type', 's' ] })
    const viewReqs = []

    for (let i = 0; i < 30; i++)
      viewReqs.push({ v: 1, id: 'storm-view-' + i, op: 'view' })
    let rawStorm = ''

    for (const obj of stormReqs)
      rawStorm += JSON.stringify(obj) + '\n'
    let rawViews = ''

    for (const obj of viewReqs)
      rawViews += JSON.stringify(obj) + '\n'
    const stormBase = seq

    e1.c.sendRaw(rawStorm)
    e2.c.sendRaw(rawViews)
    const [ stormRes, viewRes ] = await Promise.all([
      Promise.all(stormReqs.map(o => e1.c.waitFor(v => v && v.type === 'response' && v.id === o.id,
                                                    'storm ' + o.id, 5000, { rejectFatal: true }))),
      Promise.all(viewReqs.map(o => e2.c.waitFor(v => v && v.type === 'response' && v.id === o.id,
                                                  'storm ' + o.id, 5000, { rejectFatal: true }))),
    ])
    const stormMs = nowMs() - stormStart

    check(stormMs < 5000, 'rapid request storm exceeded 5s: ' + stormMs + 'ms')
    for (let i = 0; i < stormRes.length; i++) {
      const val = stormRes[ i ].value

      check(val.ok === true && val.seq === stormBase + i + 1,
            'storm apply ' + i + ' mismatch: ' + JSON.stringify(val).slice(0, 250))
    }
    for (let i = 0; i < viewRes.length; i++)
      check(viewRes[ i ].value.ok === true && viewRes[ i ].value.seq >= stormBase &&
            viewRes[ i ].value.seq <= stormBase + stormRes.length,
            'storm view ' + i + ' mismatch')
    seq = stormBase + stormRes.length
    state = await cmd.c.request({ v: 1, id: 'storm-state', op: 'state' })
    check(state.ok === true && state.seq === seq && state.view.buffer.text.length > 0,
          'state after storm mismatch')

    // Slow/non-reading subscriber must never block writers; its mailbox coalesces.
    const slow = await connectSocket(ctx.socketPath, ctx.token, 'read-only', 'h-slow')

    clients.push(slow.c)
    r = await slow.c.request({ v: 1, id: 'slow-sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'slow subscribe failed')
    slow.c.pause()
    const slowBase = seq
    const slowStart = nowMs();

    for (let i = 0; i < 120; i++) {
      r = await e1.c.request({
        v: 1, id: 'slow-edit-' + i, op: 'apply', event: [ 'type', 'x' ], base_seq: seq,
      }, 3000)
      check(r.ok === true && r.seq === seq + 1, 'slow-writer edit ' + i + ' failed')
      seq = r.seq
    }
    const slowMs = nowMs() - slowStart

    check(slowMs < 3000, 'slow subscriber blocked writers: ' + slowMs + 'ms')
    const winFinal = await win.c.waitEvent(e => e.seq === seq, 'window event after slow burst', 5000)

    check(winFinal.view.seq === seq, 'window event missing after slow burst')
    slow.c.resume()
    const slowEv = await slow.c.waitEvent(e => e.seq >= seq, 'slow coalesced event', 5000)
    const slowSeqs = slow.c.events.filter(e => e.seq >= slowBase).map(e => e.seq)

    check(slowEv.seq === seq && slowEv.view.seq === seq, 'slow subscriber latest event mismatch')
    check(slowSeqs.length < 120, 'slow subscriber was not coalesced: ' + slowSeqs.length)
    check(slowSeqs[ slowSeqs.length - 1 ] === seq, 'slow subscriber last event not latest')
    for (let i = 1; i < slowSeqs.length; i++)
      check(slowSeqs[ i ] >= slowSeqs[ i - 1 ], 'slow subscriber event seq went backwards')

    // Disconnect cleanup: closing subscribed clients removes them; service survives
    // and a reconnect sees current state and can edit.
    await Promise.all([ win.c.close(), reader.c.close(), slow.c.close(), e2.c.close() ])
    let status = null
    const deadline = Date.now() + 1500

    for (;;) {
      status = await cmd.c.request({ v: 1, id: 'status-' + Date.now(), op: 'lifecycle', action: 'status' })
      if (status.ok === true && status.subscribers === 0 && status.clients <= 2)
        break
      if (Date.now() >= deadline)
        fail('disconnect cleanup did not settle: ' + JSON.stringify(status).slice(0, 300))
      await sleep(20)
    }
    check(status.lifecycle === 'running' && ctx.proc.exitInfo == null &&
          Fs.existsSync(ctx.socketPath), 'service unhealthy after disconnects')
    const again = await connectSocket(ctx.socketPath, ctx.token, 'read-only', 'h-again')

    clients.push(again.c)
    check(again.res.ok === true && again.res.seq === seq, 'reconnect seq mismatch')
    r = await again.c.request({ v: 1, id: 'again-view', op: 'view' })
    check(r.ok === true && r.seq === seq && r.view.buffer.text.length > 0,
          'reconnect view mismatch')
    r = await e1.c.request({ v: 1, id: 'again-edit', op: 'apply', event: [ 'type', 'Q' ], base_seq: seq })
    check(r.ok === true && r.seq === seq + 1, 'edit after reconnect failed')
    seq = r.seq;
    const quit = await cmd.c.request({ v: 1, id: 'conc-quit', op: 'quit' })

    check(quit.ok === true && quit.quitting === true, 'concurrency quit failed')
    const exit = await ctx.proc.waitExit()

    check(exit.code === 0, 'concurrency quit exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
          'concurrency service did not clean socket/token')
    check(ctx.proc.stdout.includes(ctx.token) === false &&
          ctx.proc.stderr.includes(ctx.token) === false, 'token leaked in concurrency logs')
    await Promise.all(clients.map(c => c.close().catch(() => {})))
    console.log('hardening-check: PASS concurrency/conflict/storm/slow-subscriber/reconnect/cleanup ' +
                '(storm 80+30 reqs ' + stormMs + 'ms, slow 120 edits ' + slowMs + 'ms, coalesced=' +
                slowSeqs.length + ')')
  }
  finally {
    await Promise.all(clients.map(c => c.close().catch(() => {})))
    if (ctx.proc.exitInfo == null) {
      ctx.proc.kill('SIGKILL')
      await ctx.proc.waitExit().catch(() => {})
    }
  }
}

function prepareWatchWork(work) {
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'keep.txt'), 'keep\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'b.txt'), 'beta\n', 'utf8')
}

function listingFor(ev, id) {
  const view = ev && ev.view && ev.view.views &&
    ev.view.views.find(v => v.id === id)

  return view ? view.listing : undefined
}

async function waitDirWatchEvent(client, seq, pred, description, timeoutMs = 8000) {
  return client.waitEvent(e => e && e.seq > seq && e.audit &&
    e.audit.source === 'dir-watch' && pred(e), description, timeoutMs)
}

async function watcherScenario(client, root, work, label, interval, token) {
  const outside = Path.join(root, 'outside-' + label)

  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-WATCH-SECRET\n', 'utf8')
  // Prepare directories used later before the watcher baseline. Creating them
  // out-of-band after open-dir could otherwise race open-dir's base_seq or be
  // mistaken for the later replacement event when the host is loaded.
  Fs.mkdirSync(Path.join(work, 'ephemeral'))
  Fs.mkdirSync(Path.join(work, 'swap'))
  Fs.writeFileSync(Path.join(work, 'swap', 'inner.txt'), 'inner\n', 'utf8')
  let r = await client.request(helloReq('command', 'h', token === undefined ? {} : { token }))
  check(r.ok === true, label + ': hello failed')
  if (token !== undefined) {
    // Socket startup creates an aa0620d launch-dir Dir tab; close it so the
    // legacy watcher scenario has only the Dir views it explicitly opens.
    const sv = await client.request({ v: 1, id: 'startup-view', op: 'view' })
    const startup = sv && sv.view && sv.view.views &&
      sv.view.views.find(e => e.kind === 'listing' && e.listing)
    if (startup) {
      const cl = await client.request({
        v: 1, id: 'startup-close', op: 'tab', action: 'close', view: startup.id,
      })
      check(cl.ok === true && cl.tabs === 0, label + ': startup close failed')
    }
  }
  r = await client.request({ v: 1, id: 'od', op: 'open-dir', path: '.', base: 'workspace' })
  check(r.ok === true && r.view_id, label + ': open-dir failed: ' + JSON.stringify(r).slice(0, 300))
  const dirID = r.view_id
  let seq = r.seq
  r = await client.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
  check(r.ok === true, label + ': subscribe failed')

  // No-change ticks do not bump seq and emit no events.
  const quietStartEvents = client.events.length

  await sleep(interval * 2 + 30)
  r = await client.request({ v: 1, id: 'quiet', op: 'view' })
  check(r.seq === seq && client.events.length === quietStartEvents,
        label + ': no-change tick emitted event/seq: seq=' + r.seq + ' events=' +
        client.events.length + ' want=' + quietStartEvents)

  // Trigger one tick event, then burst create/modify/rename/delete.
  Fs.writeFileSync(Path.join(work, 'trigger.txt'), 't0\n', 'utf8')
  let ev = await waitDirWatchEvent(client, seq, e => {
    const listing = listingFor(e, dirID)

    return listing && listing.entries &&
      listing.entries.some(x => x.name === 'trigger.txt')
  }, label + ' trigger event')
  seq = ev.seq
  const triggerSize = Fs.statSync(Path.join(work, 'trigger.txt')).size

  check(triggerSize === 3, label + ': trigger file missing in watcher event')
  const burstStart = nowMs()

  for (let i = 0; i < 8; i++)
    Fs.writeFileSync(Path.join(work, 'burst-' + i + '.txt'), 'b' + i + '\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'trigger.txt'), 't0-longer-content\n', 'utf8')
  Fs.renameSync(Path.join(work, 'burst-7.txt'), Path.join(work, 'burst-renamed.txt'))
  Fs.rmSync(Path.join(work, 'burst-6.txt'))
  const triggerFinalSize = Fs.statSync(Path.join(work, 'trigger.txt')).size
  const burstMs = nowMs() - burstStart

  ev = await waitDirWatchEvent(client, seq, e => {
    const listing = listingFor(e, dirID)

    if (!listing || !listing.entries)
      return false
    const names = new Set(listing.entries.map(x => x.name))

    return [ 'burst-0.txt', 'burst-1.txt', 'burst-2.txt', 'burst-3.txt',
      'burst-4.txt', 'burst-5.txt', 'burst-renamed.txt' ].every(n => names.has(n)) &&
      names.has('burst-6.txt') === false && names.has('burst-7.txt') === false &&
      listing.entries.some(x => x.name === 'trigger.txt' && x.size === triggerFinalSize)
  }, label + ' burst coalesced event')
  const listing = listingFor(ev, dirID)
  const burstEvents = client.events.filter(e => e.seq > seq && e.seq <= ev.seq &&
    e.audit && e.audit.source === 'dir-watch')
  // Operations normally fit in one tick, but a host stall can straddle ticks.
  // Allow at most one event per elapsed interval (plus one boundary tick) while
  // still rejecting per-operation or duplicate seq-bump events.
  const maxBurstEvents = 2 + Math.floor(burstMs / interval)

  check(burstEvents.length <= maxBurstEvents &&
        ev.seq <= seq + maxBurstEvents,
        label + ': burst produced too many events: events=' + burstEvents.length +
        ' seq=' + seq + '->' + ev.seq + ' max=' + maxBurstEvents +
        ' burstMs=' + burstMs)
  check(listing.entries.some(e => e.name === 'burst-0.txt') &&
        listing.entries.some(e => e.name === 'burst-renamed.txt') &&
        listing.entries.every(e => e.name !== 'burst-7.txt' && e.name !== 'burst-6.txt') &&
        listing.entries.find(e => e.name === 'trigger.txt').size === triggerFinalSize &&
        listing.invalidation.mode === 'watch' &&
        listing.invalidation.revision === listing.revision,
        label + ': burst final listing mismatch: ' + JSON.stringify(listing).slice(0, 400))
  seq = ev.seq
  const afterBurstEvents = client.events.length

  await sleep(interval * 2 + 30)
  r = await client.request({ v: 1, id: 'burst-quiet', op: 'view' })
  check(r.seq === seq && client.events.length === afterBurstEvents,
        label + ': burst emitted extra per-op/no-change events')

  // Marks/selection survive watcher refreshes.
  r = await client.request({ v: 1, id: 'mark', op: 'dir', view: dirID, action: 'mark', path: 'keep.txt', base_seq: seq })
  check(r.ok === true && r.marks.includes('keep.txt'), label + ': mark keep failed')
  seq = r.seq
  const keepIdx = r.view.views.find(v => v.id === dirID).rows
    .findIndex(row => row.kind === 'file' && row.cells[0].text === 'keep.txt')
  check(keepIdx >= 0, label + ': keep row missing')
  r = await client.request({ v: 1, id: 'sel', op: 'dir', view: dirID, action: 'select', index: keepIdx, base_seq: seq })
  check(r.ok === true, label + ': select keep failed')
  seq = r.seq
  Fs.writeFileSync(Path.join(work, 'preserve-new.txt'), 'preserved\n', 'utf8')
  ev = await waitDirWatchEvent(client, seq, e => {
    const l = listingFor(e, dirID)

    return l && l.marks.includes('keep.txt') && l.selection &&
      l.selection.path === 'keep.txt' &&
      l.entries.some(x => x.name === 'preserve-new.txt')
  }, label + ' preserve event')
  const pl = listingFor(ev, dirID)

  check(pl.marks.includes('keep.txt') && pl.selection && pl.selection.path === 'keep.txt' &&
        pl.entries.some(e => e.name === 'preserve-new.txt'),
        label + ': marks/selection not preserved by watcher: ' + JSON.stringify(pl).slice(0, 400))
  seq = ev.seq

  // Watched directory deleted then recreated is graceful and detected.
  r = await client.request({ v: 1, id: 'od-eph', op: 'open-dir', path: 'ephemeral', base: 'workspace', base_seq: seq })
  check(r.ok === true && r.view_id, label + ': open ephemeral failed')
  const ephID = r.view_id
  seq = r.seq
  Fs.rmdirSync(Path.join(work, 'ephemeral'))
  ev = await waitDirWatchEvent(client, seq, e => {
    const eph = listingFor(e, ephID)
    const top = listingFor(e, dirID)

    return eph && eph.entries.length === 0 && top &&
      top.entries.every(x => x.name !== 'ephemeral')
  }, label + ' deleted watched dir event')
  seq = ev.seq
  r = await client.request({ v: 1, id: 'eph-alive', op: 'view' })
  check(r.ok === true && r.seq === seq, label + ': service unhealthy after watched dir delete')
  Fs.mkdirSync(Path.join(work, 'ephemeral'))
  Fs.writeFileSync(Path.join(work, 'ephemeral', 'reborn.txt'), 'reborn\n', 'utf8')
  ev = await waitDirWatchEvent(client, seq, e => {
    const eph = listingFor(e, ephID)
    const top = listingFor(e, dirID)

    return eph && eph.entries.some(x => x.name === 'reborn.txt') && top &&
      top.entries.some(x => x.name === 'ephemeral')
  }, label + ' recreated watched dir event')
  seq = ev.seq

  // Symlink loops and outside escapes in the watched subtree are never followed.
  Fs.symlinkSync('.', Path.join(work, 'loop'))
  Fs.symlinkSync(outside, Path.join(work, 'escape-link'))
  ev = await waitDirWatchEvent(client, seq, e => {
    const top = listingFor(e, dirID)

    return top && top.entries.some(x => x.name === 'loop') &&
      top.entries.some(x => x.name === 'escape-link')
  }, label + ' symlink entries event')
  seq = ev.seq
  const symText = JSON.stringify(ev)

  check(symText.includes('OUTSIDE-WATCH-SECRET') === false &&
        symText.includes('"secret.txt"') === false,
        label + ': watcher leaked outside symlink target content')
  const symEvents = client.events.length
  const outSecretBefore = Fs.readFileSync(Path.join(outside, 'secret.txt'), 'utf8')

  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-WATCH-SECRET-CHANGED\n', 'utf8')
  Fs.writeFileSync(Path.join(outside, 'newsecret.txt'), 'outside-new\n', 'utf8')
  await sleep(interval * 3 + 30)
  r = await client.request({ v: 1, id: 'sym-quiet', op: 'view' })
  check(r.seq === seq && client.events.length === symEvents,
        label + ': watcher followed outside symlink change')
  check(client.allRaw.join('\n').includes('OUTSIDE-WATCH-SECRET') === false &&
        client.allRaw.join('\n').includes('newsecret.txt') === false,
        label + ': outside symlink data leaked into output')
  check(Fs.readFileSync(Path.join(outside, 'secret.txt'), 'utf8') !== outSecretBefore,
        label + ': outside secret fixture not updated')

  // A watched directory replaced by an outside-pointing symlink follows the
  // OS-resolved directory (path policy 075) and watches its entries without
  // leaking file contents or the capability token.
  r = await client.request({ v: 1, id: 'od-swap', op: 'open-dir', path: 'swap', base: 'workspace', base_seq: seq })
  check(r.ok === true && r.view_id, label + ': open swap failed')
  const swapID = r.view_id
  seq = r.seq
  Fs.rmSync(Path.join(work, 'swap'), { recursive: true })
  Fs.symlinkSync(outside, Path.join(work, 'swap'))
  // Remove->symlink is two filesystem ops, so a tick can observe the interim
  // missing path. Touch a root marker and wait for a snapshot carrying both the
  // final symlink state and the marker; that drains any interim event.
  Fs.writeFileSync(Path.join(work, 'swap-trigger.txt'), 'swap-trigger\n', 'utf8')
  ev = await waitDirWatchEvent(client, seq, e => {
    const top = listingFor(e, dirID)
    const swap = listingFor(e, swapID)

    return top && top.entries.some(x => x.name === 'swap-trigger.txt') &&
      swap && swap.entries.some(x => x.name === 'secret.txt')
  }, label + ' swap symlink event')
  const swapListing = listingFor(ev, swapID)

  check(swapListing && swapListing.entries.some(x => x.name === 'secret.txt') &&
        swapListing.entries.some(x => x.name === 'newsecret.txt') &&
        JSON.stringify(swapListing).includes('OUTSIDE-WATCH-SECRET') === false,
        label + ': watched dir replaced by symlink entries mismatch: ' +
        JSON.stringify(swapListing && swapListing.entries))
  seq = ev.seq
  const refreshRes = await client.request({
    v: 1, id: 'swap-refresh', op: 'dir', view: swapID, action: 'refresh', base_seq: seq,
  })

  check(refreshRes.ok === true && refreshRes.seq === seq + 1 &&
        JSON.stringify(refreshRes).includes('OUTSIDE-WATCH-SECRET') === false,
        label + ': explicit refresh of symlinked view failed: ' + JSON.stringify(refreshRes).slice(0, 300))
  seq = refreshRes.seq
  Fs.writeFileSync(Path.join(outside, 'swap-watch-new.txt'), 'outside-new-name\n', 'utf8')
  ev = await waitDirWatchEvent(client, seq, e => {
    const swap = listingFor(e, swapID)

    return swap && swap.entries.some(x => x.name === 'swap-watch-new.txt')
  }, label + ' symlinked view watch event')
  check(JSON.stringify(ev).includes('outside-new-name') === false,
        label + ': symlinked view watcher leaked outside file content')
  seq = ev.seq
  r = await client.request({ v: 1, id: 'swap-view', op: 'view' })
  check(r.ok === true && r.seq === seq, label + ': service unhealthy after swap symlink')
  client.swapDirID = swapID
}

async function testWatcherSoak(root) {
  // stdio interval 50
  {
    const base = Path.join(root, 'watch-stdio')
    const work = Path.join(base, 'work')

    prepareWatchWork(work)
    const c = await stdioService(work, [ '--dir-watch-interval', '50' ], 'watch-stdio')

    try {
      await watcherScenario(c, base, work, 'stdio50', 50)
      const r = await c.request({ v: 1, id: 'w-quit', op: 'quit' })

      check(r.ok === true && r.quitting === true, 'watch-stdio quit failed')
      const exit = await c.waitExit()

      check(exit.code === 0, 'watch-stdio exit want 0 got ' + JSON.stringify(exit))
      console.log('hardening-check: PASS watcher soak stdio interval=50 burst/quiet/marks/deleted/symlink/quit')
    }
    finally {
      if (c.exitInfo == null)
        c.kill('SIGKILL')
    }
  }
  // socket interval 100 + SIGTERM cleanup (leave enough tick window for burst
  // filesystem ops under host load so a burst cannot straddle two ticks)
  {
    const ctx = await startSocket(root, 'watch-socket', prepareWatchWork, [ '--dir-watch-interval', '100' ])
    const c = new SocketClient(ctx.socketPath)

    try {
      await c.connect()
      await watcherScenario(c, ctx.root, ctx.work, 'socket100', 100, ctx.token)
      check(ctx.proc.exitInfo == null && Fs.existsSync(ctx.socketPath),
            'watch-socket service unhealthy after scenario')
      ctx.proc.kill('SIGTERM')
      const exit = await ctx.proc.waitExit()

      check(exit.code === 0, 'watch-socket SIGTERM exit want 0 got ' + JSON.stringify(exit))
      check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
            'watch-socket SIGTERM did not clean socket/token')
      check(!Fs.existsSync(Path.join(ctx.runtime, 'service.pid')),
            'watch-socket SIGTERM did not clean pid file')
      console.log('hardening-check: PASS watcher soak socket interval=100 burst/quiet/marks/deleted/symlink/SIGTERM')
    }
    finally {
      await c.close().catch(() => {})
      if (ctx.proc.exitInfo == null) {
        ctx.proc.kill('SIGKILL')
        await ctx.proc.waitExit().catch(() => {})
      }
    }
  }
  // disabled interval 0 emits nothing
  {
    const work = Path.join(root, 'watch-disabled', 'work')

    prepareWatchWork(work)
    const c = await stdioService(work, [ '--dir-watch-interval', '0' ], 'watch-disabled')

    try {
      let r = await c.request(helloReq('command', 'h'))

      check(r.ok === true, 'watch-disabled hello failed')
      r = await c.request({ v: 1, id: 'od', op: 'open-dir', path: '.', base: 'workspace' })
      const dirID = r.view_id
      let seq = r.seq
      r = await c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
      check(r.ok === true, 'watch-disabled subscribe failed')
      const before = c.events.length

      Fs.writeFileSync(Path.join(work, 'nowatch.txt'), 'x\n', 'utf8')
      Fs.writeFileSync(Path.join(work, 'a.txt'), 'changed\n', 'utf8')
      await sleep(180)
      r = await c.request({ v: 1, id: 'view', op: 'view' })
      const listing = r.view.views.find(v => v.id === dirID).listing

      check(r.seq === seq && c.events.length === before &&
            listing.entries.every(e => e.name !== 'nowatch.txt'),
            'watch-disabled emitted/refreshed unexpectedly')
      r = await c.request({ v: 1, id: 'refresh', op: 'dir', view: dirID, action: 'refresh', base_seq: seq })
      check(r.ok === true && r.seq === seq + 1 &&
            r.view.views.find(v => v.id === dirID).listing.entries.some(e => e.name === 'nowatch.txt') &&
            r.view.views.find(v => v.id === dirID).listing.invalidation.mode === 'refresh',
            'watch-disabled explicit refresh mismatch')
      r = await c.request({ v: 1, id: 'q', op: 'quit' })
      check(r.ok === true, 'watch-disabled quit failed')
      const exit = await c.waitExit()

      check(exit.code === 0, 'watch-disabled exit want 0 got ' + JSON.stringify(exit))
      console.log('hardening-check: PASS watcher disabled interval=0 quiet')
    }
    finally {
      if (c.exitInfo == null)
        c.kill('SIGKILL')
    }
  }
}

async function testDirFileSecurity(root) {
  const base = Path.join(root, 'dirsec')
  const work = Path.join(base, 'work')
  const outside = Path.join(base, 'outside')

  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'cycle'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'dirwithlink'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'A\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'keep.txt'), 'K\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'inside.txt'), 'I\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'IN\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'dirwithlink', 'normal.txt'), 'N\n', 'utf8')
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-DIR-SECRET\n', 'utf8')
  Fs.symlinkSync('inside.txt', Path.join(work, 'inside-link'))
  Fs.symlinkSync(outside, Path.join(work, 'escape-dir'))
  Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'escape-file'))
  Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'dirwithlink', 'secret-link'))
  Fs.symlinkSync('.', Path.join(work, 'loop'))

  const c = await stdioService(work, [ '--dir-watch-interval', '0' ], 'dirsec')

  try {
    let r = await c.request(helloReq('command', 'h'))

    check(r.ok === true, 'dirsec hello failed')
    r = await c.request({ v: 1, id: 'od', op: 'open-dir', path: '.', base: 'workspace' })
    check(r.ok === true && r.view_id, 'dirsec open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    const baseState0 = await c.request({ v: 1, id: 's0', op: 'state' })
    const baseState = baseState0.state
    const baseFrame = baseState0.frame

    async function expectDir(id, fields, codes) {
      const beforeWork = snapshotTree(work)
      const beforeOut = snapshotTree(outside)
      const beforeSeq = seq
      const res = await c.request({ v: 1, id, op: 'dir', view: dirID, base_seq: seq, ...fields })

      assertError(res, 'dirsec ' + id, beforeSeq, codes)
      check(JSON.stringify(res).includes('OUTSIDE-DIR-SECRET') === false,
            'dirsec ' + id + ': outside secret leaked in error response')
      check(snapshotTree(work) === beforeWork && snapshotTree(outside) === beforeOut,
            'dirsec ' + id + ': failing op mutated files')
      return res
    }

    const errorCases = [
      [ 'create-sym-file', { action: 'create', name: 'escape-file' }, [ 'already_exists' ] ],
      [ 'create-sym-file-child', { action: 'create', name: 'escape-file/x' }, [ 'invalid_path' ] ],
      [ 'mkdir-sym-file', { action: 'mkdir', name: 'escape-file' }, [ 'already_exists' ] ],
      [ 'create-dot', { action: 'create', name: '.' }, [ 'invalid_path' ] ],
      [ 'create-dotdot', { action: 'create', name: '..' }, [ 'already_exists' ] ],
      [ 'create-drive', { action: 'create', name: 'C:\\escape.txt' }, [ 'invalid_path' ] ],
      [ 'create-nul', { action: 'create', name: 'bad\u0000name' }, [ 'invalid_path' ] ],
      [ 'create-ctrl', { action: 'create', name: 'bad\tnname' }, [ 'invalid_path' ] ],
      [ 'create-del', { action: 'create', name: 'bad\u007fname' }, [ 'invalid_path' ] ],
      [ 'create-long', { action: 'create', name: 'L'.repeat(400) }, [ 'event_failed', 'invalid_path' ] ],
      [ 'mkdir-root', { action: 'mkdir', path: '.' }, [ 'invalid_path' ] ],
      [ 'mkdir-dotdot', { action: 'mkdir', path: '..' }, [ 'already_exists' ] ],
      [ 'mkdir-nul', { action: 'mkdir', name: 'bad\u0000dir' }, [ 'invalid_path' ] ],
      [ 'mkdir-long', { action: 'mkdir', name: 'M'.repeat(400) }, [ 'event_failed', 'invalid_path' ] ],
      [ 'delete-root', { action: 'delete', path: '.' }, [ 'invalid_path' ] ],
      [ 'delete-dotdot', { action: 'delete', path: '..' }, [ 'not_empty' ] ],
      [ 'delete-nul', { action: 'delete', path: 'a\u0000b' }, [ 'invalid_path' ] ],
      [ 'delete-ctrl', { action: 'delete', path: 'a\nb' }, [ 'invalid_path' ] ],
      [ 'delete-long', { action: 'delete', path: 'D'.repeat(400) }, [ 'not_found', 'invalid_path', 'event_failed' ] ],
      [ 'rename-cycle', { action: 'rename', from: 'cycle', to: 'cycle/inner' }, [ 'invalid_path' ] ],
      [ 'copy-cycle', { action: 'copy', from: 'cycle', to: 'cycle/inner', recursive: true }, [ 'invalid_path' ] ],
      [ 'copy-symlink-entry', { action: 'copy', from: 'inside-link', to: 'inside-copy.txt' }, [ 'invalid_path' ] ],
      [ 'rename-exists', { action: 'rename', from: 'cycle', to: 'a.txt' }, [ 'already_exists' ] ],
      [ 'copy-exists', { action: 'copy', from: 'cycle', to: 'a.txt', recursive: true }, [ 'already_exists' ] ],
      [ 'mark-dot', { action: 'mark', path: '.' }, [ 'invalid_path' ] ],
    ]

    for (const [ id, fields, codes ] of errorCases)
      await expectDir(id, fields, codes)

    // Canonical state/frame unchanged by all failing dir ops.
    const afterState = await c.request({ v: 1, id: 's1', op: 'state' })

    check(afterState.state === baseState && afterState.frame === baseFrame &&
          afterState.seq === seq, 'dirsec errors mutated canonical state/frame')

    async function dirOk(id, fields) {
      const before = seq
      const res = await c.request({ v: 1, id, op: 'dir', view: dirID, base_seq: seq, ...fields })

      check(res.ok === true, 'dirsec ' + id + ' failed: ' + JSON.stringify(res).slice(0, 360))
      check(res.seq === before + 1, 'dirsec ' + id + ' did not bump seq once')
      seq = res.seq
      return res
    }

    // Positive outside-workspace path attempts (traversal, absolute, symlink
    // file and directory targets) succeed where the OS permits them.
    await dirOk('create-sym-parent', { action: 'create', name: 'escape-dir/pwn.txt', content: 'PWN\n' })
    check(Fs.readFileSync(Path.join(outside, 'pwn.txt'), 'utf8') === 'PWN\n',
          'create through symlink parent did not write outside target')
    await dirOk('create-trav', { action: 'create', name: '../dirsec-escape.txt', content: 'TRAV\n' })
    check(Fs.readFileSync(Path.join(base, 'dirsec-escape.txt'), 'utf8') === 'TRAV\n',
          'parent traversal create did not write outside work dir')
    await dirOk('create-seg-trav', { action: 'create', name: 'sub/../seg-escape.txt', content: 'SEG\n' })
    check(Fs.readFileSync(Path.join(work, 'seg-escape.txt'), 'utf8') === 'SEG\n',
          'normalized segment traversal create mismatch')
    await dirOk('create-abs', { action: 'create', name: Path.join(outside, 'abs-escape.txt'), content: 'ABS\n' })
    check(Fs.readFileSync(Path.join(outside, 'abs-escape.txt'), 'utf8') === 'ABS\n',
          'absolute create did not write outside target')
    await dirOk('mkdir-sym-parent', { action: 'mkdir', name: 'escape-dir/pwn-dir' })
    check(Fs.statSync(Path.join(outside, 'pwn-dir')).isDirectory(),
          'mkdir through symlink parent did not create outside dir')
    await dirOk('mkdir-abs', { action: 'mkdir', path: Path.join(outside, 'abs-dir') })
    check(Fs.statSync(Path.join(outside, 'abs-dir')).isDirectory(),
          'absolute mkdir did not create outside dir')
    await dirOk('rename-from-escape',
                { action: 'rename', from: 'escape-dir/pwn.txt', to: 'escape-dir/renamed.txt' })
    check(!Fs.existsSync(Path.join(outside, 'pwn.txt')) &&
          Fs.readFileSync(Path.join(outside, 'renamed.txt'), 'utf8') === 'PWN\n',
          'rename from symlink parent did not move outside file')
    Fs.writeFileSync(Path.join(work, 'move-me.txt'), 'MOVE\n', 'utf8')
    await dirOk('rename-to-escape',
                { action: 'rename', from: 'move-me.txt', to: 'escape-dir/moved.txt' })
    check(!Fs.existsSync(Path.join(work, 'move-me.txt')) &&
          Fs.readFileSync(Path.join(outside, 'moved.txt'), 'utf8') === 'MOVE\n',
          'rename to symlink parent did not move file outside')
    await dirOk('copy-from-escape',
                { action: 'copy', from: 'escape-dir/secret.txt', to: 'stolen.txt' })
    check(Fs.readFileSync(Path.join(work, 'stolen.txt'), 'utf8') === 'OUTSIDE-DIR-SECRET\n',
          'copy from symlink parent did not copy outside file')
    await dirOk('copy-to-escape',
                { action: 'copy', from: 'a.txt', to: 'escape-dir/stolen.txt' })
    check(Fs.readFileSync(Path.join(outside, 'stolen.txt'), 'utf8') === 'A\n',
          'copy to symlink parent did not copy outside')
    Fs.writeFileSync(Path.join(outside, 'delete-me.txt'), 'DEL\n', 'utf8')
    await dirOk('delete-escape-child', { action: 'delete', path: 'escape-dir/delete-me.txt' })
    check(!Fs.existsSync(Path.join(outside, 'delete-me.txt')),
          'delete child through symlink parent did not remove outside file')
    await dirOk('delete-escape-file', { action: 'delete', path: 'escape-file' })
    check(!Fs.existsSync(Path.join(work, 'escape-file')) &&
          Fs.existsSync(Path.join(outside, 'secret.txt')),
          'delete of symlink file did not remove only the link')
    await dirOk('delete-escape-dir', { action: 'delete', path: 'escape-dir' })
    check(!Fs.existsSync(Path.join(work, 'escape-dir')) &&
          Fs.statSync(outside).isDirectory(),
          'delete of symlink dir did not remove only the link')
    Fs.symlinkSync(outside, Path.join(work, 'escape-dir'))
    Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'escape-file'))

    // Marks keep normalized paths and accept outside/symlink paths.
    r = await dirOk('mark1', { action: 'mark', path: 'keep.txt' })
    check(r.marks.join(',') === 'keep.txt', 'mark keep failed')
    r = await dirOk('mark2', { action: 'mark', path: 'sub/inner.txt' })
    check(r.marks.join(',') === 'keep.txt,sub/inner.txt',
          'mark nested not normalized/sorted: ' + JSON.stringify(r.marks))
    r = await dirOk('mark-escape', { action: 'mark', path: 'escape-dir/secret.txt' })
    check(r.marks.includes('escape-dir/secret.txt'), 'mark through symlink parent failed')
    r = await dirOk('mark-escape-file', { action: 'mark', path: 'escape-file' })
    check(r.marks.includes('escape-file'), 'mark symlink file failed')
    r = await dirOk('mark-trav', { action: 'mark', path: '../outside/secret.txt' })
    check(r.marks.includes('../outside/secret.txt'), 'mark outside traversal failed')
    r = await dirOk('clear', { action: 'clear-marks' })
    check(r.marks.length === 0, 'clear marks failed')

    // reveal/open-dir through symlink target.
    r = await c.request({ v: 1, id: 'od-escape', op: 'open-dir', path: 'escape-dir', base: 'workspace', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1, 'open-dir symlink failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const escView = r.view.views.find(v => v.id === r.view_id)

    check(escView && escView.listing &&
          escView.listing.entries.some(e => e.name === 'secret.txt'),
          'open-dir symlink listing missing outside entries')
    r = await dirOk('reveal-escape-dir', { action: 'reveal', path: 'escape-dir' })
    check(r.path === 'escape-dir' && r.target === 'escape-dir',
          'reveal symlink dir mismatch: ' + JSON.stringify(r).slice(0, 260))

    // open/open-file symlink reads return OS file truth.
    for (const [ id, op, path ] of [
      [ 'open-sym-file', 'open', 'escape-file' ],
      [ 'open-sym-parent', 'open', 'escape-dir/secret.txt' ],
      [ 'openfile-sym-file', 'open-file', 'escape-file' ],
      [ 'openfile-sym-parent', 'open-file', 'escape-dir/secret.txt' ],
    ]) {
      const res = await c.request({ v: 1, id, op, path, base: 'workspace', base_seq: seq })

      check(res.ok === true && res.seq === seq + 1 &&
            res.view.buffer && res.view.buffer.text === 'OUTSIDE-DIR-SECRET\n',
            id + ' symlink read mismatch: ' + JSON.stringify(res).slice(0, 300))
      seq = res.seq
    }
    r = await c.request({
      v: 1, id: 'openfile-create-sym', op: 'open-file', path: 'escape-dir/new.txt',
      create: true, base: 'workspace', base_seq: seq,
    })
    check(r.ok === true && r.seq === seq + 1 && r.created === true &&
          Fs.existsSync(Path.join(outside, 'new.txt')),
          'open-file create through symlink parent failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // Raw invalid UTF-8 name in a dir create must reject the line, not create a byte-name file.
    {
      const before = snapshotTree(work)
      const raw = Buffer.concat([
        Buffer.from('{"v":1,"id":"raw-dir-utf8","op":"dir","view":"' + dirID +
                    '","action":"create","name":"bad'),
        Buffer.from([ 0xfe ]),
        Buffer.from('name","base_seq":' + seq + '}\n'),
      ])
      const res = await c.rawRequest(raw, v => v && v.type === 'response', 'raw invalid UTF-8 dir line')

      check(res.ok === false && res.seq === seq && res.code === 'invalid_json',
            'invalid UTF-8 dir line mismatch: ' + JSON.stringify(res).slice(0, 300))
      check(snapshotTree(work) === before, 'invalid UTF-8 dir line created a file')
    }

    // Recursive delete of dir containing an outside symlink removes only the link.
    r = await c.request({ v: 1, id: 'od-root2', op: 'open-dir', path: '.', base: 'workspace', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1, 'dirsec reopen root failed')
    const rootDirID = r.view_id
    seq = r.seq
    r = await c.request({ v: 1, id: 'del-symlink-dir', op: 'dir', view: rootDirID, action: 'delete', path: 'dirwithlink', recursive: true, base_seq: seq })
    check(r.ok === true && !Fs.existsSync(Path.join(work, 'dirwithlink')) &&
          Fs.existsSync(Path.join(outside, 'secret.txt')) &&
          Fs.readFileSync(Path.join(outside, 'secret.txt'), 'utf8') === 'OUTSIDE-DIR-SECRET\n',
          'recursive delete followed outside symlink')
    seq = r.seq

    // save through symlink file/dir targets writes OS targets; non-directory
    // parent still fails without partial writes.
    r = await c.request({ v: 1, id: 'open-a', op: 'open', path: 'a.txt', base: 'workspace', base_seq: seq })
    check(r.ok === true, 'open a.txt failed')
    seq = r.seq
    r = await c.request({ v: 1, id: 'edit-a', op: 'apply', event: [ 'type', 'MOD' ], base_seq: seq })
    check(r.ok === true, 'edit a.txt failed')
    seq = r.seq
    r = await c.request({ v: 1, id: 'save-sym-file', op: 'save', path: 'escape-file', base: 'workspace', base_seq: seq })
    check(r.ok === true && Fs.readFileSync(Path.join(outside, 'secret.txt'), 'utf8') === 'MODA\n',
          'save through symlink file failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await c.request({ v: 1, id: 'save-sym-parent', op: 'save', path: 'escape-dir/pwn.txt', base: 'workspace', base_seq: seq })
    check(r.ok === true && Fs.readFileSync(Path.join(outside, 'pwn.txt'), 'utf8') === 'MODA\n',
          'save through symlink parent failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const beforeFailWork = snapshotTree(work)
    const beforeFailOut = snapshotTree(outside)
    const failRes = await c.request({ v: 1, id: 'save-sym-file-child', op: 'save', path: 'escape-file/x', base: 'workspace', base_seq: seq })

    check(failRes.ok === false && failRes.seq === seq &&
          [ 'event_failed', 'invalid_event', 'invalid_request' ].includes(failRes.code) &&
          snapshotTree(work) === beforeFailWork && snapshotTree(outside) === beforeFailOut,
          'save with non-directory symlink parent did not fail cleanly: ' + JSON.stringify(failRes).slice(0, 300))
    r = await c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true, 'dirsec quit failed')
    const exit = await c.waitExit()

    check(exit.code === 0, 'dirsec exit want 0 got ' + JSON.stringify(exit))
    console.log('hardening-check: PASS dir/file path-attempts/symlink/root/control/long/marks/no-partial-write security')
  }
  finally {
    if (c.exitInfo == null)
      c.kill('SIGKILL')
  }
}

async function testRestoreAdversarial(root) {
  const base = Path.join(root, 'restore')
  const runtime = Path.join(base, 'runtime')
  const work = Path.join(base, 'work')
  const outside = Path.join(base, 'outside')
  const restorePath = Path.join(base, 'restore.json')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'notes.txt'), 'notes\n', 'utf8')
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'inner\n', 'utf8')
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-RESTORE-SECRET\n', 'utf8')
  Fs.symlinkSync(outside, Path.join(work, 'escape-dir'))
  Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'escape-file'))
  const contextID = 'ctx-restore-harden'
  const proc = new ServiceProc([
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--work', work,
    '--context-id', contextID,
    '--role', 'command',
    '--dir-watch-interval', '0',
    '--restore-file', restorePath,
  ], 'restore-build')
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  let saved
  let savedText
  let token

  try {
    await waitForFile(socketPath)
    await waitForFile(tokenPath)
    token = Fs.readFileSync(tokenPath, 'utf8').trim()
    const h = await connectSocket(socketPath, token, 'command', 'h-rest')

    check(h.res.ok === true, 'restore build hello failed')
    const c = h.c
    let r = await c.request({ v: 1, id: 'open', op: 'open', path: 'a.txt', base: 'workspace', base_seq: 0 })

    check(r.ok === true, 'restore build open failed')
    let seq = r.seq
    // Close the aa0620d socket startup Dir view so restore fixtures contain
    // only the listing view this legacy scenario explicitly opens/marks.
    {
      const sv = await c.request({ v: 1, id: 'startup-view', op: 'view' })
      const startup = sv && sv.view && sv.view.views &&
        sv.view.views.find(e => e.kind === 'listing' && e.listing)
      if (startup) {
        const cl = await c.request({ v: 1, id: 'startup-close', op: 'close-buffer', view: startup.id })
        check(cl.ok === true, 'restore build startup close failed: ' + JSON.stringify(cl).slice(0, 250))
        seq = cl.seq
      }
    }
    r = await c.request({ v: 1, id: 'od', op: 'open-dir', path: '.', base: 'workspace', base_seq: seq })
    check(r.ok === true, 'restore build open-dir failed')
    seq = r.seq
    r = await c.request({ v: 1, id: 'mark', op: 'dir', action: 'mark', path: 'a.txt', base_seq: seq })
    check(r.ok === true && r.marks.includes('a.txt'), 'restore build mark failed')
    seq = r.seq
    r = await c.request({ v: 1, id: 'rs', op: 'restore-save' })
    check(r.ok === true && r.seq === seq && Fs.existsSync(restorePath),
          'restore build save failed: ' + JSON.stringify(r).slice(0, 300))
    check(modeOf(restorePath) === 0o600, 'restore file mode want 0600')
    savedText = Fs.readFileSync(restorePath, 'utf8')
    saved = JSON.parse(savedText)
    check(saved.schema === 'trich-restore' && saved.version === 1 &&
          saved.context_id === contextID && savedText.includes(token) === false,
          'restore build schema/token mismatch')
    r = await c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true, 'restore build quit failed')
    await c.close()
    const exit = await proc.waitExit()

    check(exit.code === 0, 'restore build quit exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(socketPath) && !Fs.existsSync(tokenPath),
          'restore build did not clean socket/token')
    check(proc.stderr.includes(token) === false && proc.stdout.includes(token) === false,
          'restore build logs leaked token')
  }
  finally {
    if (proc.exitInfo == null) {
      proc.kill('SIGKILL')
      await proc.waitExit().catch(() => {})
    }
  }

  const fileName = 'restore.json'
  const restoreView = saved.views.find(v => v.kind === 'listing')

  check(restoreView && restoreView.listing && restoreView.listing.marks.includes('a.txt'),
        'restore fixture missing listing marks')

  const badDir = Path.join(base, 'bad')

  Fs.mkdirSync(badDir, { recursive: true })
  const cases = []

  function add(name, content, extra = {}) {
    const p = Path.join(badDir, name + '.json')

    Fs.writeFileSync(p, typeof content === 'string' ? content : JSON.stringify(content, null, 2), 'utf8')
    cases.push({ name, path: p, ...extra })
  }

  add('truncated', savedText.slice(0, Math.floor(savedText.length / 2)))
  add('not-json', '{ not json\n')
  add('empty', '')
  add('trailing-json', savedText + '{}')
  add('bad-schema', { ...clone(saved), schema: 'other-restore' })
  add('bad-version', { ...clone(saved), version: 2 })
  add('missing-context', { ...clone(saved), context_id: '' })
  add('wrong-context', clone(saved), { extraArgs: [ '--context-id', 'ctx-other' ] })
  add('bad-domain-context', (() => {
    const x = clone(saved)

    x.domain.context.id = 'ctx-other'
    return x
  })())
  add('bad-types-buffers', { ...clone(saved), buffers: 'x' })
  add('bad-types-views', { ...clone(saved), views: 'x' })
  add('bad-layout-root', (() => {
    const x = clone(saved)

    x.layout.root = null
    x.layout.tabs = []
    return x
  })())
  add('bad-buffer-escape', (() => {
    const x = clone(saved)

    x.buffers[0].name = '../escape.txt'
    return x
  })())
  add('bad-buffer-abs', (() => {
    const x = clone(saved)

    x.buffers[0].name = '/etc/passwd'
    return x
  })())
  add('bad-buffer-symlink-file', (() => {
    const x = clone(saved)

    x.buffers[0].name = 'escape-file'
    x.buffers[0].modified = false
    x.buffers[0].text = undefined
    return x
  })())
  add('bad-buffer-symlink-parent', (() => {
    const x = clone(saved)

    x.buffers[0].name = 'escape-dir/pwn.txt'
    x.buffers[0].modified = true
    x.buffers[0].text = 'PWN'
    return x
  })())
  add('bad-buffer-nul', (() => {
    const x = clone(saved)

    x.buffers[0].name = 'a\u0000b.txt'
    return x
  })())
  add('bad-listing-trav', (() => {
    const x = clone(saved)

    x.views.find(v => v.kind === 'listing').listing.path = '../outside'
    return x
  })(), { salvage: true })
  add('bad-listing-abs', (() => {
    const x = clone(saved)

    x.views.find(v => v.kind === 'listing').listing.path = '/tmp'
    return x
  })(), { salvage: true })
  add('bad-listing-symlink', (() => {
    const x = clone(saved)

    x.views.find(v => v.kind === 'listing').listing.path = 'escape-dir'
    return x
  })(), { salvage: true })
  add('bad-listing-history', (() => {
    const x = clone(saved)

    x.views.find(v => v.kind === 'listing').listing.history = [ 'escape-dir' ]
    return x
  })(), { salvage: true })
  for (const [ name, mark ] of [
    [ 'mark-trav', '../escape.txt' ],
    [ 'mark-abs', '/etc/passwd' ],
    [ 'mark-symlink', 'escape-dir/secret.txt' ],
    [ 'mark-symlink-file', 'escape-file' ],
    [ 'mark-nul', 'bad\u0000mark' ],
  ]) {
    add('bad-listing-' + name, (() => {
      const x = clone(saved)

      x.views.find(v => v.kind === 'listing').listing.marks = [ mark ]
      return x
    })(), { salvage: true })
  }
  add('bad-tab-ref', (() => {
    const x = clone(saved)
    const findPane = n => n && (n.kind === 'pane'
      ? n
      : (n.children || []).map(findPane).find(Boolean))
    const p = findPane(x.layout.root)

    if (p)
      p.view = 'view-999'
    else if (Array.isArray(x.layout.root.tabs))
      x.layout.root.tabs[0].view = 'view-999'
    return x
  })(), { salvage: true })
  add('bad-duplicate-view', (() => {
    const x = clone(saved)

    x.views.push(clone(x.views[0]))
    return x
  })())

  const workSnap = snapshotTree(work)
  const outSnap = snapshotTree(outside)

  for (const tc of cases) {
    const args = [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--restore-file', tc.path, '--context-id', contextID,
      ...(tc.extraArgs || []),
    ]
    const cp = spawnSync(binary, args, { input: '', encoding: 'utf8', timeout: 4000 })

    if (tc.salvage) {
      check(cp.status === 0,
            'salvage restore ' + tc.name + ' exit want 0 got ' + cp.status +
            ' stderr=' + (cp.stderr || '').trim().slice(0, 300))
      check((cp.stderr || '').includes('trich-slice: restore: salvaged'),
            'salvage restore ' + tc.name + ' missing safe salvage diagnostic: ' +
            (cp.stderr || '').trim().slice(0, 300))
    }
    else {
      check(cp.status === 2,
            'bad restore ' + tc.name + ' exit want 2 got ' + cp.status +
            ' stderr=' + (cp.stderr || '').trim().slice(0, 300))
      check((cp.stderr || '').includes('trich-slice: restore:'),
            'bad restore ' + tc.name + ' missing structured restore error: ' + (cp.stderr || '').trim())
    }
    check((cp.stderr || '').includes(token) === false &&
          (cp.stdout || '').includes('OUTSIDE-RESTORE-SECRET') === false,
          (tc.salvage ? 'salvage' : 'bad') + ' restore ' + tc.name + ' leaked secret/token')
    check(snapshotTree(work) === workSnap && snapshotTree(outside) === outSnap,
          (tc.salvage ? 'salvage' : 'bad') + ' restore ' + tc.name + ' mutated workspace/outside')
  }

  // Restore path symlink is refused before reading/serving.
  {
    const link = Path.join(badDir, 'restore-link.json')

    Fs.symlinkSync(restorePath, link)
    const cp = spawnSync(binary, [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--restore-file', link, '--context-id', contextID,
    ], { input: '', encoding: 'utf8', timeout: 4000 })

    check(cp.status === 2 && (cp.stderr || '').includes('trich-slice: restore:'),
          'symlink restore path not refused: status=' + cp.status + ' stderr=' + (cp.stderr || '').trim())
  }

  // Valid restore still loads/usable and preserves marks; token/secret-free.
  {
    const runtime2 = Path.join(base, 'runtime-valid')
    const socket2 = Path.join(runtime2, 'context.sock')
    const token2Path = Path.join(runtime2, 'token')

    Fs.mkdirSync(runtime2, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime2, 0o700)
    const proc2 = new ServiceProc([
      '--service', 'socket', '--runtime-dir', runtime2, '--work', work,
      '--context-id', contextID, '--role', 'command', '--dir-watch-interval', '0',
      '--restore-file', restorePath,
    ], 'restore-valid')

    try {
      await waitForFile(socket2)
      await waitForFile(token2Path)
      const token2 = Fs.readFileSync(token2Path, 'utf8').trim()
      const h = await connectSocket(socket2, token2, 'command', 'h-valid')

      check(h.res.ok === true, 'valid restore hello failed')
      const v = await h.c.request({ v: 1, id: 'v', op: 'view' })

      check(v.ok === true, 'valid restore view failed')
      const listing = v.view.views.find(x => x.kind === 'listing')

      check(listing && listing.listing.marks.includes('a.txt') &&
            v.view.buffer && v.view.buffer.name === 'a.txt',
            'valid restore lost marks/buffer: ' + JSON.stringify(v.view).slice(0, 400))
      const st = await h.c.request({ v: 1, id: 'st', op: 'state' })
      const li = await h.c.request({ v: 1, id: 'li', op: 'lifecycle', action: 'status' })
      const all = [ JSON.stringify(v), st.state, st.frame, JSON.stringify(li), JSON.stringify(st.view) ].join('\n')

      check(all.includes(token2) === false && all.includes('OUTSIDE-RESTORE-SECRET') === false &&
            li.restore_loaded === true, 'valid restore leaked secret or status mismatch')
      const q = await h.c.request({ v: 1, id: 'q', op: 'quit' })

      check(q.ok === true, 'valid restore quit failed')
      await h.c.close()
      const exit2 = await proc2.waitExit()

      check(exit2.code === 0, 'valid restore exit want 0 got ' + JSON.stringify(exit2))
    }
    finally {
      if (proc2.exitInfo == null) {
        proc2.kill('SIGKILL')
        await proc2.waitExit().catch(() => {})
      }
    }
  }

  // Direct --opencode-url credentials are rejected without echoing the URL
  // password or token-env value in errors/status/logs.
  {
    const base3 = Path.join(base, 'secrets')
    const runtime3 = Path.join(base3, 'runtime')
    const work3 = Path.join(base3, 'work')
    const restore3 = Path.join(base3, 'restore.json')
    const envSecret = 'oc-hardening-token-SUPERSECRET'
    const urlPass = 'url-pass-SUPERSECRET'

    Fs.mkdirSync(runtime3, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime3, 0o700)
    Fs.mkdirSync(work3, { recursive: true })
    Fs.writeFileSync(Path.join(work3, 'a.txt'), 'alpha\n', 'utf8')
    const r3 = spawnSync(binary, [
      '--service', 'socket', '--runtime-dir', runtime3, '--work', work3,
      '--context-id', 'ctx-secret', '--role', 'command', '--dir-watch-interval', '0',
      '--restore-file', restore3,
      '--opencode-url', 'http://user:' + urlPass + '@127.0.0.1:1',
      '--opencode-token-env', 'OC_HARD_TOKEN',
    ], {
      input: '', encoding: 'utf8', timeout: 5000,
      env: { ...Process.env, OC_HARD_TOKEN: envSecret },
    })
    const all = (r3.stdout || '') + (r3.stderr || '')

    check(r3.status === 2, 'credential URL exit want 2 got ' + r3.status)
    check(all.toLowerCase().includes('credentials'), 'credential URL refusal missing reason')
    for (const secret of [ envSecret, urlPass ])
      check(all.includes(secret) === false, 'secret leaked: ' + secret.slice(0, 8) + '...')
    check(!Fs.existsSync(Path.join(runtime3, 'context.sock')),
      'credential URL refusal created socket')
  }

  console.log('hardening-check: PASS restore adversarial/corrupt/escape/symlink/secret checks')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const root = tempRoot()
  const t0 = nowMs()

  try {
    await testProtocolResilience(root)
    await testSocketAuthRolesSecrets(root)
    await testConcurrencyBackpressure(root)
    await testWatcherSoak(root)
    await testDirFileSecurity(root)
    await testRestoreAdversarial(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('hardening-check: PASS all M5-T7 adversarial/soak checks in ' + (nowMs() - t0) + 'ms')
}

try {
  await main()
}
catch (err) {
  console.error('hardening-check: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
