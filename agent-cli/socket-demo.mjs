#!/usr/bin/env node

// Repeatable M3-T3 proof: headless per-context Go service over a Unix socket,
// agent CLI over the same v1 JSONL protocol/socket with no window, token/role
// enforcement, conflict handling against a separate window client connection,
// contract-valid state/frame, and explicit context quit.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Readline from 'node:readline'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const wrapper = Path.resolve(scriptDir, '..', 'logic-go', 'trich-service')
const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')
const contractPath = Path.resolve(scriptDir, '..', 'contracts', 'trich-contract.mjs')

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

function runContractCheck(statePath, framePath) {
  const r = spawnSync(Process.execPath, [ contractPath, 'check', statePath, framePath ],
                      { encoding: 'utf8' })

  if (r.error)
    fail('contract check spawn failed: ' + r.error.message)
  if (r.status !== 0)
    fail('contract check failed: ' + (r.stderr || r.stdout || '').trim())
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
    this.lines = []
    this.events = []
    this.waiters = []
    this.buffer = ''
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
        const value = JSON.parse(raw)
        const item = { raw, value }

        this.lines.push(item)
        if (value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
    this.socket.on('close', () => {
      this.closed = true
      this.wake()
    })
    this.socket.on('error', () => { this.wake() })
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
        w.resolve(item.value)
      }
      else if (w.closedPred && w.closedPred()) {
        this.waiters.splice(i, 1)
        i--
        w.resolve(null)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000, closedPred = null) {
    const idx = this.lines.findIndex(l => pred(l.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item.value)
    }
    return new Promise((resolve, reject) => {
      const w = { pred: l => pred(l.value), resolve, reject, closedPred }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  async request(obj) {
    this.socket.write(JSON.stringify(obj) + '\n')
    return this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
                        'response id=' + obj.id)
  }

  async waitEvent(pred, description) {
    return this.waitFor(v => v && v.type === 'event' && pred(v), description)
  }

  close() {
    if (!this.closed)
      this.socket.destroy()
  }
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
                             ' stderr=' + this.stderr.trim()))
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
        const value = JSON.parse(raw)

        this.lines.push(value)
        const w = this.waiters.shift()

        if (w) {
          clearTimeout(w.timer)
          w.resolve(value)
        }
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => { this.stderr += chunk })
  }

  send(cmd, label) {
    this.child.stdin.write(JSON.stringify(cmd) + '\n')
    return new Promise((resolve, reject) => {
      const w = {
        resolve,
        reject,
        timer: setTimeout(() => reject(new Error('timeout waiting for ' + label)), 15000),
      }

      this.waiters.push(w)
    })
  }

  async endInput() {
    this.child.stdin.end()
    return this.exitPromise
  }
}

function runCliSync(args, scriptText) {
  const r = spawnSync(Process.execPath, [ cliPath, ...args ], {
    input: scriptText,
    encoding: 'utf8',
  })

  if (r.error)
    fail('agent-cli spawn failed: ' + r.error.message)
  const lines = r.stdout.trim() == '' ? []
    : r.stdout.trim().split('\n').map(l => JSON.parse(l))

  return { status: r.status, stdout: r.stdout, stderr: r.stderr, lines }
}

function writeFile(path, text, mode = 0o644) {
  Fs.writeFileSync(path, text, { mode })
  Fs.chmodSync(path, mode)
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-socket-demo-'))
  const runtime = Path.join(tempRoot, 'runtime')
  const work = Path.join(tempRoot, 'work')
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const bin = Fs.existsSync(builtBin) ? builtBin : wrapper
  let proc = null

  try {
    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    writeFile(Path.join(work, 'a.txt'), 'alpha\n')

    const tStart = nowMs()
    const serviceArgs = [
      '--service', 'socket',
      '--runtime-dir', runtime,
      '--work', work,
      '--context-id', 'ctx-m3t3-socket',
      '--role', 'command',
      '--subscribe-queue', '4',
      '--dir-watch-interval', '0',
    ]

    proc = spawn(bin, serviceArgs, { stdio: [ 'ignore', 'pipe', 'pipe' ] })
    let serviceOut = ''
    let serviceErr = ''

    proc.stdout.setEncoding('utf8')
    proc.stderr.setEncoding('utf8')
    proc.stdout.on('data', c => { serviceOut += c })
    proc.stderr.on('data', c => { serviceErr += c })
    const exitPromise = new Promise(resolve => {
      proc.on('close', (code, signal) => resolve({ code, signal }))
    })

    await waitForFile(socketPath)
    const serviceStartMs = nowMs() - tStart
    const token = Fs.readFileSync(tokenPath, 'utf8').trim()

    check((Fs.statSync(runtime).mode & 0o777) === 0o700, 'runtime dir mode wrong')
    check((Fs.statSync(socketPath).mode & 0o777) === 0o600, 'socket mode wrong')
    check((Fs.statSync(tokenPath).mode & 0o777) === 0o600, 'token mode wrong')

    const baseArgs = [ '--socket', socketPath, '--token-file', tokenPath ]

    // 1. Headless edit/search/save over the socket with no window.
    const t1 = nowMs()
    const headlessScript = [
      { op: 'hello' },
      { op: 'open', path: 'a.txt' },
      { op: 'key', keys: 'A->' },
      { op: 'type', text: 'beta\n' },
      { op: 'search', text: 'beta' },
      { op: 'key', keys: 'Enter' },
      { op: 'save' },
      { op: 'view' },
      { op: 'state' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const headless = runCliSync([
      ...baseArgs, '--role', 'edit', '--session', 'ses_m3t3_socket',
    ], headlessScript)

    check(headless.status === 0, 'headless socket CLI exit want 0 got ' + headless.status +
          ' stderr=' + headless.stderr + ' out=' + headless.stdout.slice(0, 400))
    check(headless.stderr === '', 'unexpected CLI stderr: ' + headless.stderr)
    check(headless.lines.length === 9, 'headless line count want 9 got ' + headless.lines.length)
    const hHello = headless.lines[ 0 ]

    check(hHello.ok === true && hHello.context.id === 'ctx-m3t3-socket' &&
          hHello.context.role === 'edit' && hHello.context.transport === 'socket' &&
          hHello.auth === 'token', 'socket hello mismatch: ' + JSON.stringify(hHello))
    const hSave = headless.lines[ 6 ]
    const hState = headless.lines[ 8 ]

    check(hSave.ok === true && hSave.seq === 7 && hSave.view.echo === 'Saved' &&
          hSave.audit && hSave.audit.actor === 'agent:ses_m3t3_socket',
          'socket save/audit mismatch: ' + JSON.stringify(hSave).slice(0, 220))
    check(hState.ok === true && hState.seq === 7 && hState.view.buffer.text === 'alpha\nbeta\n',
          'socket state mismatch')
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\n',
          'saved workspace bytes mismatch')
    check(headless.stdout.includes(token) === false, 'token leaked into CLI output')
    const statePath = Path.join(tempRoot, 'socket.state')
    const framePath = Path.join(tempRoot, 'socket.frame')

    Fs.writeFileSync(statePath, hState.state, 'utf8')
    Fs.writeFileSync(framePath, hState.frame, 'utf8')
    runContractCheck(statePath, framePath)
    const headlessMs = nowMs() - t1
    console.log('socket-demo: PASS headless edit/search/save over socket (contract ok, seq=7)')

    // 2. Wrong token: hello rejected cleanly, service stays alive.
    const wrongTokenPath = Path.join(tempRoot, 'wrong.token')

    writeFile(wrongTokenPath, 'not-the-token\n', 0o600)
    const wrong = runCliSync([
      '--socket', socketPath, '--token-file', wrongTokenPath, '--role', 'edit',
    ], JSON.stringify({ op: 'hello' }) + '\n')

    check(wrong.status === 2, 'wrong token exit want 2 got ' + wrong.status)
    check(wrong.lines.length === 1 && wrong.lines[ 0 ].ok === false &&
          wrong.lines[ 0 ].code === 'auth_failed' &&
          wrong.lines[ 0 ].view === undefined,
          'wrong token response mismatch: ' + JSON.stringify(wrong.lines[ 0 ]))
    check(proc.exitCode == null, 'service died after wrong token')
    console.log('socket-demo: PASS wrong token rejected/closed, service alive')

    // 3. Read-only role cannot edit; edit role cannot lifecycle/quit/shell.
    const roScript = [
      { op: 'hello' },
      { op: 'view' },
      { op: 'open', path: 'a.txt' },
      { op: 'raw', request: { op: 'lifecycle', action: 'status' } },
      { op: 'raw', request: { op: 'quit' } },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const ro = runCliSync([ ...baseArgs, '--role', 'read-only' ], roScript)

    check(ro.status === 3, 'read-only CLI exit want 3 got ' + ro.status)
    check(ro.lines[ 0 ].ok === true && ro.lines[ 0 ].context.role === 'read-only',
          'read-only hello mismatch')
    check(ro.lines[ 1 ].ok === true && ro.lines[ 1 ].seq === 7, 'read-only view failed')
    check(ro.lines[ 2 ].ok === false && ro.lines[ 2 ].code === 'capability_denied' &&
          ro.lines[ 2 ].seq === 7, 'read-only open not denied: ' + JSON.stringify(ro.lines[ 2 ]))
    check(ro.lines[ 3 ].ok === false && ro.lines[ 3 ].code === 'capability_denied',
          'read-only lifecycle not denied')
    check(ro.lines[ 4 ].ok === false && ro.lines[ 4 ].code === 'capability_denied',
          'read-only quit not denied')
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\n',
          'read-only role changed workspace')

    const editDeniedScript = [
      { op: 'hello' },
      { op: 'raw', request: { op: 'lifecycle', action: 'status' } },
      { op: 'raw', request: { op: 'quit' } },
      { op: 'raw', request: { op: 'apply', event: [ 'inject', 'shell', 's1', 'id\n' ] } },
      { op: 'raw', request: { op: 'view' } },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const editDenied = runCliSync([ ...baseArgs, '--role', 'edit' ], editDeniedScript)

    check(editDenied.status === 3, 'edit-denied exit want 3 got ' + editDenied.status)
    check(editDenied.lines[ 0 ].ok === true && editDenied.lines[ 0 ].context.role === 'edit',
          'edit hello mismatch')
    for (let i = 1; i <= 3; i++) {
      check(editDenied.lines[ i ].ok === false &&
            editDenied.lines[ i ].code === 'capability_denied' &&
            editDenied.lines[ i ].seq === 7,
            'edit denied response ' + i + ' mismatch: ' + JSON.stringify(editDenied.lines[ i ]))
    }
    check(editDenied.lines[ 4 ].ok === true && editDenied.lines[ 4 ].seq === 7,
          'edit denied mutated seq')
    console.log('socket-demo: PASS role enforcement (read-only no edit; edit no lifecycle/quit/shell)')

    // 4. Conflict with a separate window client connection; structured/no-op,
    // re-read/retry, stale save no-write.
    const tConflict = nowMs()
    const cli = new InteractiveCli([ ...baseArgs, '--role', 'edit', '--session', 'ses_m3t3_conflict' ])
    const steps = []

    async function step(cmd) {
      const res = await cli.send(cmd, JSON.stringify(cmd))

      steps.push({ cmd, res })
      return res
    }

    let r = await step({ op: 'hello' })

    check(r.ok === true && r.seq === 7 && r.context.role === 'edit', 'conflict hello mismatch')
    r = await step({ op: 'open', path: 'a.txt' })

    check(r.ok === true && r.seq === 8, 'conflict open mismatch')
    r = await step({ op: 'key', keys: 'A->' })
    check(r.ok === true && r.seq === 9, 'conflict point-to-end mismatch')
    r = await step({ op: 'view' })

    check(r.ok === true && r.seq === 9, 'conflict view mismatch')

    const window = new SocketClient(socketPath)

    await window.connect()
    r = await window.request({
      v: 1, id: 'w-hello', op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'edit', token, source: 'window', actor: 'window',
    })
    check(r.ok === true && r.context.role === 'edit', 'window hello failed')
    r = await window.request({ v: 1, id: 'w-sub', op: 'subscribe', since_seq: 9,
                               source: 'window', actor: 'window' })

    check(r.ok === true && r.subscriber === 'sub-0', 'window subscribe failed')
    r = await window.request({
      v: 1, id: 'w-edit', op: 'apply', event: [ 'type', 'WINDOW' ], base_seq: 9,
      source: 'window', actor: 'window',
    })
    check(r.ok === true && r.seq === 10 && r.view.buffer.text === 'alpha\nbeta\nWINDOW',
          'window edit mismatch: ' + JSON.stringify(r).slice(0, 220))
    const ev = await window.waitEvent(e => e.subscriber === 'sub-0' && e.seq === 10,
                                      'window update seq10')

    check(ev.audit && ev.audit.source === 'window' && ev.audit.actor === 'window',
          'window event audit mismatch')

    // Agent still holds seq 9 -> stale auto base_seq conflict, no mutation/write.
    r = await step({ op: 'type', text: 'AGENT' })
    check(r.ok === false && r.code === 'conflict' && r.base_seq === 9 &&
          r.current_seq === 10 && r.seq === 10 &&
          r.view.buffer.text === 'alpha\nbeta\nWINDOW' &&
          r.view.buffer.text.includes('AGENT') === false &&
          typeof r.state === 'string' && typeof r.frame === 'string',
          'agent stale socket conflict mismatch: ' + JSON.stringify(r).slice(0, 260))
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\n',
          'conflict wrote workspace')
    r = await step({ op: 'state' })
    check(r.ok === true && r.seq === 10 && r.view.buffer.text === 'alpha\nbeta\nWINDOW',
          're-read state mismatch')
    r = await step({ op: 'type', text: '-AGENT' })
    check(r.ok === true && r.seq === 11 &&
          r.view.buffer.text === 'alpha\nbeta\nWINDOW-AGENT', 'retry type mismatch')
    r = await step({ op: 'save' })
    check(r.ok === true && r.seq === 12 && r.view.buffer.modified === false,
          'retry save mismatch')
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\nWINDOW-AGENT',
          'retry save workspace mismatch')

    // Second stale save after another window edit must not write.
    r = await step({ op: 'raw', request: {
      op: 'view',
    } })
    check(r.ok === true && r.seq === 12, 'view seq12 mismatch')
    r = await window.request({
      v: 1, id: 'w-edit2', op: 'apply', event: [ 'type', '+WIN2' ], base_seq: 12,
      source: 'window', actor: 'window',
    })
    check(r.ok === true && r.seq === 13, 'window edit 2 mismatch')
    r = await step({ op: 'save', base_seq: 12 })
    check(r.ok === false && r.code === 'conflict' && r.current_seq === 13 && r.seq === 13,
          'stale save conflict mismatch')
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\nWINDOW-AGENT',
          'stale save conflict wrote workspace')
    r = await step({ op: 'state' })
    check(r.ok === true && r.seq === 13, 'state seq13 mismatch')
    r = await step({ op: 'save' })
    check(r.ok === true && r.seq === 14, 'save seq14 mismatch')
    const finalBytes = Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8')

    check(finalBytes === 'alpha\nbeta\nWINDOW-AGENT+WIN2', 'final workspace mismatch')

    const cliExit = await cli.endInput()

    check(cliExit.code === 3, 'conflict CLI exit want 3 got ' + cliExit.code +
          ' stderr=' + cliExit.stderr)
    check(cliExit.stderr === '', 'unexpected conflict CLI stderr: ' + cliExit.stderr)
    window.close()
    console.log('socket-demo: PASS separate window connection conflict/re-read/retry/stale-save no-write ' +
                '(exit 3 expected)')
    const conflictMs = nowMs() - tConflict

    // 5. Command role lifecycle status + explicit quit; socket/token cleaned, service exits 0.
    const cmdScript = [
      { op: 'hello' },
      { op: 'raw', request: { op: 'lifecycle', action: 'status' } },
      { op: 'raw', request: { op: 'quit' } },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const cmd = runCliSync([ ...baseArgs, '--role', 'command' ], cmdScript)

    check(cmd.status === 0, 'command CLI exit want 0 got ' + cmd.status +
          ' stderr=' + cmd.stderr + ' out=' + cmd.stdout.slice(0, 300))
    check(cmd.lines[ 0 ].ok === true && cmd.lines[ 0 ].context.role === 'command',
          'command hello mismatch')
    check(cmd.lines[ 1 ].ok === true && cmd.lines[ 1 ].lifecycle === 'running' &&
          cmd.lines[ 1 ].seq === 14, 'lifecycle status mismatch')
    check(cmd.lines[ 2 ].ok === true && cmd.lines[ 2 ].quitting === true,
          'lifecycle command quit mismatch')
    const exit = await exitPromise

    check(exit.code === 0, 'service exit code want 0 got ' + exit.code + ' stderr=' + serviceErr)
    check(!Fs.existsSync(socketPath), 'socket not cleaned after quit')
    check(!Fs.existsSync(tokenPath), 'auto token not cleaned after quit')
    check(serviceOut.includes(token) === false && serviceErr.includes(token) === false &&
          cmd.stdout.includes(token) === false, 'token leaked into service/CLI output')

    console.log('socket-demo: PASS command lifecycle status + explicit quit cleanup')
    console.log('agent-cli socket demo: PASS')
    console.log('timing: service_start_to_socket=' + serviceStartMs +
                'ms headless=' + headlessMs + 'ms conflict=' + conflictMs + 'ms')
  }
  finally {
    if (proc && proc.exitCode == null)
      proc.kill('SIGKILL')
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('agent-cli socket demo: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
