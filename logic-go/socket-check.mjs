#!/usr/bin/env node

// M3-T3 per-context Unix socket checks: 0700 runtime dir / 0600 socket and
// token, token auth at hello (missing/wrong rejected + closed), role
// capability matrix (read-only/edit/command, default-deny shell/LSP,
// lifecycle/quit command-only), path attempts, multi-client
// subscriptions/coalescing, nonblocking slow subscriber, disconnect survival,
// explicit quit/SIGTERM cleanup, token never in logs/contracts/responses.

import { spawn } from './test-spawn.mjs'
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

class SocketClient {
  constructor(socketPath) {
    this.socketPath = socketPath
    this.lines = []
    this.events = []
    this.history = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.closeInfo = null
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
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        const item = { raw, value }

        this.lines.push(item)
        this.history.push(item)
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

  pause() {
    this.socket.pause()
  }

  resume() {
    this.socket.resume()
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      let idx = this.lines.findIndex(w.pred)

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
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred,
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

        reject(new Error('timeout waiting for ' + description +
                         '; closed=' + this.closed +
                         ' buffered=' + buffered))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.sendRaw(JSON.stringify(obj) + '\n')
  }

  sendRaw(text) {
    if (this.closed)
      throw new Error('socket already closed')
    this.socket.write(text)
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(
      line => line.value && line.value.type == 'response' && line.value.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })

    return item.value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(
      line => line.value && line.value.type == 'event' && pred(line.value),
      description || 'event', timeoutMs, { rejectFatal: true })

    return item.value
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
  constructor(args, label) {
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.child = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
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
    if (!this.exitInfo)
      this.child.kill(signal)
  }
}

function writeWork(work, name, text) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, name), text, 'utf8')
}

async function startContext(tempRoot, name, extraArgs = [], role = 'command') {
  const root = Path.join(tempRoot, name)
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')
  const contextID = 'ctx-' + name

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  writeWork(work, 'a.txt', 'alpha\n')
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--work', work,
    '--context-id', contextID,
    '--role', role,
    '--subscribe-queue', '2',
    '--response-queue', '4',
    ...extraArgs,
  ]
  const started = nowMs()
  const proc = new ServiceProc(args, name)
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  const startMs = nowMs() - started
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return { root, runtime, work, contextID, proc, socketPath, tokenPath, token, startMs, args }
}

async function connectHello(socketPath, token, role, id = 'h', extra = {}) {
  const c = new SocketClient(socketPath)

  await c.connect()
  const req = {
    v: 1,
    id,
    op: 'hello',
    protocol: 'trich-context',
    protocol_version: 1,
    role,
    ...extra,
  }

  if (token !== undefined)
    req.token = token
  const res = await c.request(req)

  return { c, res }
}

async function testAuthAndRoles(tempRoot) {
  const ctx = await startContext(tempRoot, 'roles')
  const clients = []

  try {
    check(modeOf(ctx.runtime) === 0o700, 'runtime dir mode want 0700 got ' + modeOf(ctx.runtime).toString(8))
    check(modeOf(ctx.socketPath) === 0o600, 'socket mode want 0600 got ' + modeOf(ctx.socketPath).toString(8))
    check(modeOf(ctx.tokenPath) === 0o600, 'token mode want 0600 got ' + modeOf(ctx.tokenPath).toString(8))
    check(ctx.token.length >= 32, 'generated token too short')

    // Missing token: structured error before any context access, then close.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      const res = await c.request({
        v: 1, id: 'missing', op: 'hello', protocol: 'trich-context', protocol_version: 1, role: 'edit',
      })

      check(res.ok === false && res.code === 'auth_required' && res.seq === 0 &&
            res.state === undefined && res.view === undefined,
            'missing token response mismatch: ' + JSON.stringify(res))
      check(await c.waitClosed(), 'missing token connection was not closed')
      check(ctx.proc.exitInfo == null, 'service exited after auth rejection')
    }

    // Wrong token: auth_failed and close, no state leak.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      const res = await c.request({
        v: 1, id: 'wrong', op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'edit', token: 'wrong-token',
      })

      check(res.ok === false && res.code === 'auth_failed' && res.view === undefined &&
            res.state === undefined, 'wrong token response mismatch: ' + JSON.stringify(res))
      check(await c.waitClosed(), 'wrong token connection was not closed')
    }

    // Non-hello before hello gets hello_required and no context data.
    {
      const c = new SocketClient(ctx.socketPath)

      await c.connect()
      const res = await c.request({ v: 1, id: 'pre', op: 'view' })

      check(res.ok === false && res.code === 'hello_required' && res.seq === 0,
            'pre-hello op mismatch: ' + JSON.stringify(res))
      await c.close()
    }

    // Read-only: reads/subscribe allowed; every mutation/lifecycle denied with no seq change.
    {
      const { c, res } = await connectHello(ctx.socketPath, ctx.token, 'read-only', 'h-ro')

      clients.push(c)
      check(res.ok === true && res.context.role === 'read-only' && res.context.max_role === 'command' &&
            res.auth === 'token' && Array.isArray(res.allowed_roles) &&
            res.allowed_roles.join(',') === 'read-only,edit,command',
            'read-only hello mismatch: ' + JSON.stringify(res))
      let r = await c.request({ v: 1, id: 'ro-view', op: 'view' })

      check(r.ok === true && r.seq === 0 && r.view.seq === 0, 'read-only view failed')
      r = await c.request({ v: 1, id: 'ro-sub', op: 'subscribe', since_seq: 0 })

      check(r.ok === true && r.subscriber === 'sub-0', 'read-only subscribe failed: ' + JSON.stringify(r))
      for (const [ id, req ] of [
        [ 'ro-open', { op: 'open', path: 'a.txt', base_seq: 0 } ],
        [ 'ro-apply', { op: 'apply', event: [ 'type', 'x' ], base_seq: 0 } ],
        [ 'ro-save', { op: 'save', base_seq: 0 } ],
        [ 'ro-life', { op: 'lifecycle', action: 'status' } ],
        [ 'ro-quit', { op: 'quit' } ],
      ]) {
        r = await c.request({ v: 1, id, ...req })
        check(r.ok === false && r.code === 'capability_denied' && r.seq === 0 &&
              r.role === 'read-only', 'read-only ' + req.op + ' not denied: ' + JSON.stringify(r))
      }
      r = await c.request({ v: 1, id: 'ro-state', op: 'state' })

      check(r.ok === true && r.seq === 0 && r.view.buffer === null, 'read-only mutation changed seq/state')
    }

    // Edit: open/apply/save allowed; lifecycle/quit and shell/LSP inject denied;
    // path attempts outside --work are sent to the OS and succeed/deny normally.
    let editor
    let editorSeq = 1
    {
      const out = await connectHello(ctx.socketPath, ctx.token, 'edit', 'h-edit')

      editor = out.c
      clients.push(editor)
      check(out.res.ok === true && out.res.context.role === 'edit', 'edit hello mismatch')
      let r = await editor.request({ v: 1, id: 'ed-open', op: 'open', path: 'a.txt', base_seq: 0 })

      check(r.ok === true && r.seq === 1 && r.view.buffer.name === 'a.txt', 'edit open failed')
      for (const [ id, req ] of [
        [ 'ed-life', { op: 'lifecycle', action: 'status' } ],
        [ 'ed-life-quit', { op: 'lifecycle', action: 'quit' } ],
        [ 'ed-quit', { op: 'quit' } ],
        [ 'ed-shell', { op: 'apply', event: [ 'inject', 'shell', 's1', 'id\n' ], base_seq: 1 } ],
        [ 'ed-lsp', { op: 'apply', event: [ 'inject', 'lsp', 'l1', 'm', '{}' ], base_seq: 1 } ],
      ]) {
        r = await editor.request({ v: 1, id, ...req })
        check(r.ok === false && r.code === 'capability_denied' && r.seq === 1,
              'edit ' + id + ' not denied/no-op: ' + JSON.stringify(r))
      }
      const outsidePath = Path.join(ctx.root, 'escape.txt')
      const outsideSave = Path.join(ctx.root, 'escape-save.txt')

      Fs.writeFileSync(outsidePath, 'outside-file\n')
      r = await editor.request({ v: 1, id: 'ed-escape-open', op: 'open', path: '../escape.txt', base_seq: editorSeq })
      check(r.ok === true && r.view.buffer.name === '../escape.txt' &&
            r.view.buffer.text === 'outside-file\n' && r.seq === editorSeq + 1,
            'path traversal open failed: ' + JSON.stringify(r))
      editorSeq = r.seq
      r = await editor.request({ v: 1, id: 'ed-escape-save', op: 'save', path: '../escape-save.txt', base_seq: editorSeq })
      check(r.ok === true && Fs.readFileSync(outsideSave, 'utf8') === 'outside-file\n',
            'path traversal save failed: ' + JSON.stringify(r))
      editorSeq = r.seq
      r = await editor.request({ v: 1, id: 'ed-missing-open', op: 'open', path: '../missing-escape.txt', base_seq: editorSeq })
      check(r.ok === false && r.seq === editorSeq &&
            !/escapes workspace/.test(r.error || ''),
            'missing outside open error mismatch: ' + JSON.stringify(r))
      r = await editor.request({ v: 1, id: 'ed-state', op: 'state' })
      check(r.ok === true && r.seq === editorSeq && r.state.includes('outside-file'),
            'edit state after path attempts mismatch')
      check(r.state.includes(ctx.token) === false && r.frame.includes(ctx.token) === false &&
            JSON.stringify(r.view).includes(ctx.token) === false,
            'token leaked into state/frame/view')
    }

    // Command role: lifecycle status allowed; lifecycle quit shuts service down cleanly.
    {
      const { c, res } = await connectHello(ctx.socketPath, ctx.token, 'command', 'h-cmd')

      clients.push(c)
      check(res.ok === true && res.context.role === 'command', 'command hello failed')
      let r = await c.request({ v: 1, id: 'cmd-life', op: 'lifecycle', action: 'status' })

      check(r.ok === true && r.lifecycle === 'running' && r.clients >= 2 && r.seq === editorSeq,
            'command lifecycle status mismatch: ' + JSON.stringify(r))
      r = await c.request({ v: 1, id: 'cmd-quit', op: 'lifecycle', action: 'quit' })
      check(r.ok === true && r.quitting === true && r.lifecycle === 'quitting',
            'command lifecycle quit mismatch: ' + JSON.stringify(r))
      const exit = await ctx.proc.waitExit()

      check(exit.code === 0, 'service lifecycle quit exit code want 0 got ' + exit.code +
            ' stderr=' + ctx.proc.stderr.trim())
      check(!Fs.existsSync(ctx.socketPath), 'socket not removed after lifecycle quit')
      check(!Fs.existsSync(ctx.tokenPath), 'auto-generated token not removed after lifecycle quit')
      check(ctx.proc.stdout.includes(ctx.token) === false &&
            ctx.proc.stderr.includes(ctx.token) === false,
            'token appeared in service stdout/stderr')
    }
    await Promise.all(clients.map(c => c.close()))
    console.log('socket-check: PASS auth/modes/roles/path-attempts/lifecycle-quit')
  }
  finally {
    if (ctx.proc.exitInfo == null) {
      ctx.proc.kill('SIGKILL')
      await ctx.proc.waitExit().catch(() => {})
    }
  }
}

async function testMultiClientConflictAndSlow(tempRoot) {
  // Disable the live watchers for this synthetic fixture: the startup Dir view
  // legitimately publishes an async dir-watch seq bump after save changes
  // a.txt on disk, which would race the bulk apply loop's strict seq checks.
  // Watcher behavior is covered by the dedicated dir/file-watch stages.
  const ctx = await startContext(tempRoot, 'multi', [
    '--dir-watch-interval', '0',
    '--file-watch-interval', '0',
  ])
  const clients = []

  try {
    const editor = await connectHello(ctx.socketPath, ctx.token, 'edit', 'h-ed')
    const window = await connectHello(ctx.socketPath, ctx.token, 'edit', 'h-win')
    const ro = await connectHello(ctx.socketPath, ctx.token, 'read-only', 'h-ro')
    const slow = await connectHello(ctx.socketPath, ctx.token, 'read-only', 'h-slow')

    clients.push(editor.c, window.c, ro.c, slow.c)
    let r = await window.c.request({ v: 1, id: 'win-sub', op: 'subscribe', since_seq: 0 })

    check(r.ok === true && r.subscriber === 'sub-0', 'window subscribe failed')
    r = await ro.c.request({ v: 1, id: 'ro-sub', op: 'subscribe', since_seq: 0 })
    check(r.ok === true && r.subscriber === 'sub-1', 'ro subscribe failed')
    r = await slow.c.request({ v: 1, id: 'slow-sub', op: 'subscribe', since_seq: 0 })
    check(r.ok === true && r.subscriber === 'sub-2', 'slow subscribe failed')
    slow.c.pause()

    // Editor opens; window/ro get initial update via subscription (since 0 < seq).
    r = await editor.c.request({
      v: 1, id: 'ed-open', op: 'open', path: 'a.txt', base_seq: 0,
      source: 'agent', actor: 'agent:ses_m3t3',
    })
    check(r.ok === true && r.seq === 1 && r.audit && r.audit.actor === 'agent:ses_m3t3',
          'editor open failed/audit missing')
    let ev = await window.c.waitEvent(e => e.subscriber === 'sub-0' && e.seq === 1,
                                      'window event seq1')
    check(ev.view.buffer.name === 'a.txt' && ev.audit && ev.audit.actor === 'agent:ses_m3t3',
          'window update seq1 mismatch')
    ev = await ro.c.waitEvent(e => e.subscriber === 'sub-1' && e.seq === 1, 'ro event seq1')
    check(ev.view.seq === 1, 'ro event seq1 mismatch')

    // Editor edits; broadcast update to all; conflict from stale window base_seq is structured/no-op.
    r = await editor.c.request({
      v: 1, id: 'ed-end', op: 'apply', event: [ 'key', 'A->' ], base_seq: 1,
      source: 'agent', actor: 'agent:ses_m3t3',
    })
    check(r.ok === true && r.seq === 2, 'editor end-of-buffer failed')
    r = await editor.c.request({
      v: 1, id: 'ed-type', op: 'apply', event: [ 'type', 'beta' ], base_seq: 2,
      source: 'agent', actor: 'agent:ses_m3t3',
    })
    check(r.ok === true && r.seq === 3 && r.view.buffer.text === 'alpha\nbeta', 'editor type failed')
    ev = await window.c.waitEvent(e => e.subscriber === 'sub-0' && e.seq === 3, 'window event seq3')
    check(ev.view.buffer.text === 'alpha\nbeta', 'window update seq3 text mismatch')

    r = await window.c.request({
      v: 1, id: 'win-stale', op: 'apply', event: [ 'key', 'A->' ], base_seq: 1,
      source: 'window', actor: 'window',
    })
    check(r.ok === false && r.code === 'conflict' && r.base_seq === 1 && r.current_seq === 3 &&
          r.seq === 3 && r.view.seq === 3 && r.view.buffer.text === 'alpha\nbeta' &&
          typeof r.state === 'string' && typeof r.frame === 'string',
          'window stale conflict mismatch: ' + JSON.stringify(r).slice(0, 260))
    check(Fs.readFileSync(Path.join(ctx.work, 'a.txt'), 'utf8') === 'alpha\n',
          'conflict wrote workspace')
    r = await editor.c.request({ v: 1, id: 'ed-state', op: 'state' })
    check(r.ok === true && r.seq === 3 && r.view.buffer.text === 'alpha\nbeta',
          'conflict mutated context')

    r = await editor.c.request({ v: 1, id: 'ed-save', op: 'save', base_seq: 3 })
    check(r.ok === true && r.seq === 4 && r.view.buffer.modified === false, 'editor save failed')
    check(Fs.readFileSync(Path.join(ctx.work, 'a.txt'), 'utf8') === 'alpha\nbeta',
          'saved workspace mismatch')

    // Slow/non-reading subscriber: 120 serialized edits must all answer promptly
    // on the editor connection while the paused subscriber's mailbox coalesces.
    const beforeSlow = nowMs()
    let seq = r.seq

    for (let i = 0; i < 120; i++) {
      r = await editor.c.request({
        v: 1, id: 'bulk-' + i, op: 'apply', event: [ 'type', 'x' ], base_seq: seq,
      }, 3000)
      check(r.ok === true && r.seq === seq + 1, 'bulk mutation ' + i + ' failed: ' +
            JSON.stringify(r).slice(0, 200))
      seq = r.seq
    }
    const bulkMs = nowMs() - beforeSlow

    check(seq === 124, 'final seq want 124 got ' + seq)
    // The editor connection stayed responsive; window receives events during/after burst.
    ev = await window.c.waitEvent(e => e.subscriber === 'sub-0' && e.seq === 124,
                                  'window final event seq124', 5000)
    check(ev.view.seq === 124, 'window final event mismatch')

    // Resume paused subscriber: it must eventually receive the coalesced latest snapshot.
    slow.c.resume()
    ev = await slow.c.waitEvent(e => e.subscriber === 'sub-2' && e.seq >= 124,
                                'slow subscriber latest event', 5000)
    check(ev.seq === 124 && ev.view.seq === 124, 'slow subscriber latest snapshot mismatch')
    const slowSeqs = slow.c.history
      .filter(l => l.value && l.value.type === 'event' && l.value.subscriber === 'sub-2')
      .map(l => l.value.seq)

    check(slowSeqs.length < 124, 'paused subscriber was not coalesced (received ' +
          slowSeqs.length + ' events)')
    check(slowSeqs[slowSeqs.length - 1] === 124, 'slow subscriber final event not latest')

    // Disconnect all clients; context survives; reconnect sees current view.
    await Promise.all([ editor.c.close(), window.c.close(), ro.c.close(), slow.c.close() ])
    await sleep(30)
    check(ctx.proc.exitInfo == null, 'service exited when clients disconnected')
    check(Fs.existsSync(ctx.socketPath), 'socket disappeared when clients disconnected')
    const again = await connectHello(ctx.socketPath, ctx.token, 'read-only', 'h-again')

    clients.push(again.c)
    check(again.res.ok === true && again.res.seq === 124, 'reconnect hello seq mismatch')
    r = await again.c.request({ v: 1, id: 'again-view', op: 'view' })
    check(r.ok === true && r.seq === 124 && r.view.buffer.text.startsWith('alpha\nbeta') &&
          r.view.buffer.text.length === 130, 'reconnect view mismatch')
    r = await again.c.request({ v: 1, id: 'again-state', op: 'state' })
    check(r.ok === true && r.state.includes('alpha\\nbeta') || r.state.includes('alpha\nbeta'),
          'reconnect state missing text')

    // Explicit quit via command role; service exits and cleans socket/token.
    const cmd = await connectHello(ctx.socketPath, ctx.token, 'command', 'h-cmd')

    clients.push(cmd.c)
    r = await cmd.c.request({ v: 1, id: 'final-quit', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'top-level quit failed: ' + JSON.stringify(r))
    const exit = await ctx.proc.waitExit()

    check(exit.code === 0, 'service quit exit code want 0 got ' + exit.code)
    check(!Fs.existsSync(ctx.socketPath), 'socket remains after quit')
    check(!Fs.existsSync(ctx.tokenPath), 'token remains after quit')
    check(ctx.proc.stderr.includes(ctx.token) === false &&
          ctx.proc.stdout.includes(ctx.token) === false, 'token leaked in service logs')
    console.log('socket-check: PASS multi-client/broadcast/conflict/slow-subscriber/reconnect/quit ' +
                '(bulk 120 edits ' + bulkMs + 'ms, slow events=' + slowSeqs.length + ')')
  }
  finally {
    await Promise.all(clients.map(c => c.close().catch(() => {})))
    if (ctx.proc.exitInfo == null) {
      ctx.proc.kill('SIGKILL')
      await ctx.proc.waitExit().catch(() => {})
    }
  }
}

async function testRoleCeilingAndSignal(tempRoot) {
  // Service max role edit: command hello rejected with role_mismatch; edit works.
  // Then SIGTERM shuts down and cleans socket/token with exit 0.
  const ctx = await startContext(tempRoot, 'ceiling', [], 'edit')
  let c

  try {
    const bad = await connectHello(ctx.socketPath, ctx.token, 'command', 'h-ceil')

    c = bad.c
    check(bad.res.ok === false && bad.res.code === 'role_mismatch' &&
          bad.res.role === 'edit' && Array.isArray(bad.res.allowed_roles) &&
          bad.res.allowed_roles.join(',') === 'read-only,edit',
          'role ceiling mismatch: ' + JSON.stringify(bad.res))
    let r = await c.request({
      v: 1, id: 'h-edit-after', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: 'edit', token: ctx.token,
    })
    check(r.ok === true && r.context.role === 'edit', 'edit hello after ceiling rejection failed')
    r = await c.request({ v: 1, id: 'ceiling-open', op: 'open', path: 'a.txt', base_seq: 0 })
    check(r.ok === true && r.seq === 1, 'ceiling open failed')
    ctx.proc.kill('SIGTERM')
    const exit = await ctx.proc.waitExit()

    check(exit.code === 0, 'SIGTERM exit code want 0 got ' + exit.code)
    check(!Fs.existsSync(ctx.socketPath), 'socket not removed on SIGTERM')
    check(!Fs.existsSync(ctx.tokenPath), 'token not removed on SIGTERM')
    console.log('socket-check: PASS role-ceiling + SIGTERM cleanup')
  }
  finally {
    if (c)
      await c.close().catch(() => {})
    if (ctx.proc.exitInfo == null) {
      ctx.proc.kill('SIGKILL')
      await ctx.proc.waitExit().catch(() => {})
    }
  }
}

async function testStaleSocketSafety(tempRoot) {
  const root = Path.join(tempRoot, 'stale')
  const runtime = Path.join(root, 'runtime')
  const work = Path.join(root, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  // A non-socket path at the socket location must never be unlinked.
  const bogus = Path.join(runtime, 'context.sock')

  Fs.writeFileSync(bogus, 'not a socket\n')
  const proc = new ServiceProc([
    '--service', 'socket', '--runtime-dir', runtime, '--work', work, '--context-id', 'ctx-stale',
  ], 'stale-bogus')
  const exit = await proc.waitExit()

  check(exit.code === 2, 'non-socket path should fail exit 2 got ' + exit.code)
  check(Fs.readFileSync(bogus, 'utf8') === 'not a socket\n', 'non-socket path was modified/removed')
  Fs.rmSync(bogus)

  // A stale real socket inode is safely replaced; service starts and cleans up.
  const staleProc = spawn('node', [ '-e', `
    const net = require('net')
    const fs = require('fs')
    const p = ${JSON.stringify(bogus)}
    try { fs.unlinkSync(p) } catch {}
    const s = net.createServer()
    s.listen(p, () => { process.exit(0) })
  ` ], { stdio: 'ignore' })

  await new Promise(resolve => staleProc.on('close', resolve))
  check(Fs.existsSync(bogus), 'stale socket fixture missing')
  const good = new ServiceProc([
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', 'ctx-stale', '--role', 'edit',
  ], 'stale-good')

  try {
    await waitForFile(Path.join(runtime, 'token'))
    const deadline = Date.now() + 5000

    while (!good.stderr.includes('info socket=') && Date.now() < deadline)
      await sleep(10)
    check(modeOf(bogus) === 0o600, 'replaced stale socket mode wrong')
    check(Fs.existsSync(Path.join(runtime, 'token')), 'token not created with stale socket')
    good.kill('SIGTERM')
    const gexit = await good.waitExit()

    check(gexit.code === 0, 'stale-replaced service exit code ' + gexit.code)
    check(!Fs.existsSync(bogus), 'stale-replaced socket not cleaned')
    console.log('socket-check: PASS stale/non-socket safe cleanup')
  }
  finally {
    if (good.exitInfo == null) {
      good.kill('SIGKILL')
      await good.waitExit().catch(() => {})
    }
  }
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-socket-check-'))
  const t0 = nowMs()

  try {
    const ctx = await startContext(tempRoot, 'timing')
    const c = new SocketClient(ctx.socketPath)

    await c.connect()
    const helloStart = nowMs()
    const res = await c.request({
      v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'edit', token: ctx.token,
    })
    const helloMs = nowMs() - helloStart

    check(res.ok === true, 'timing hello failed')
    await c.close()
    ctx.proc.kill('SIGTERM')
    await ctx.proc.waitExit()
    console.log('socket-check: timing service_start_to_socket=' + ctx.startMs +
                'ms hello_rtt=' + helloMs + 'ms')

    await testAuthAndRoles(tempRoot)
    await testMultiClientConflictAndSlow(tempRoot)
    await testRoleCeilingAndSignal(tempRoot)
    await testStaleSocketSafety(tempRoot)
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
  console.log('socket-check: PASS all M3-T3 socket/auth/role checks in ' + (nowMs() - t0) + 'ms')
}

try {
  await main()
}
catch (err) {
  console.error('socket-check: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
