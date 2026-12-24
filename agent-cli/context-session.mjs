// Stdlib-only JSONL transport/session for the M3-T1/M3-T3 context service
// protocol v1. Supports either spawning trich-service over stdio or connecting
// to an existing per-context Unix socket (with a capability token presented in
// hello). Both transports use the exact same v1 envelope and matching by
// request id; request()/close() semantics are identical.

import { spawn } from 'node:child_process'
import Net from 'node:net'

export class ContextSession {
  constructor(opts = {}) {
    this.source = opts.source
    this.actor = opts.actor
    this.cwd = opts.cwd
    this.timeoutMs = opts.timeoutMs || 30000
    this.counter = 0
    this.pending = []
    this.events = []
    this.listeners = new Set()
    this.buffer = ''
    this.stderr = ''
    this.exited = null
    this.fatal = null
    this.exitPromise = null

    if (opts.socket) {
      this.mode = 'socket'
      this.socketPath = opts.socket
      this.token = opts.token || null
      this.closing = false
      this.socket = Net.createConnection({ path: opts.socket })

      this.readyPromise = new Promise((resolve, reject) => {
        this.socket.once('connect', () => resolve())
        this.socket.once('error', err => reject(err))
      })
      // Avoid unhandled rejection when ready() is awaited later.
      this.readyPromise.catch(() => {})

      this.socket.setEncoding('utf8')
      this.socket.on('data', chunk => this.onData(chunk))
      this.socket.on('error', err => {
        this.abort(err)
      })

      this.exitPromise = new Promise(resolve => {
        this.socket.on('close', hadError => {
          this.exited = { code: hadError ? 1 : 0, signal: null, stderr: this.stderr }
          if (this.fatal == null && this.pending.length > 0) {
            this.abort(new Error('service socket closed before response' +
                                 (hadError ? ' (connection error)' : '')))
          }
          for (const p of this.pending.splice(0)) {
            clearTimeout(p.timer)
            p.reject(this.fatal || new Error('service socket closed before response'))
          }
          resolve(this.exited)
        })
      })
      return
    }

    if (!opts.bin)
      throw new Error('ContextSession: missing bin or socket')

    this.mode = 'stdio'
    this.bin = opts.bin
    this.args = opts.args || []
    this.readyPromise = Promise.resolve()

    this.child = spawn(this.bin, this.args, {
      cwd: this.cwd, stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.child.stdin.on('error', () => {})
    this.child.stdout.setEncoding('utf8')
    this.child.stderr.setEncoding('utf8')

    this.child.stdout.on('data', chunk => this.onData(chunk))

    this.child.stderr.on('data', chunk => {
      if (this.stderr.length < 65536)
        this.stderr += chunk
    })

    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exited = { code, signal, stderr: this.stderr }
        if (this.fatal == null) {
          const err = new Error('service closed before response (code=' + code +
                                ' signal=' + signal + ')' +
                                (this.stderr.trim() ? ': ' + this.stderr.trim() : ''))

          this.abort(err)
        }
        resolve(this.exited)
      })
    })

    this.child.on('error', err => {
      this.abort(err)
    })
  }

  ready() {
    return this.readyPromise
  }

  onData(chunk) {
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
        this.abort(new Error('non-JSON service line: ' + raw.slice(0, 200)))
        return
      }
      this.dispatch(value)
    }
  }

  abort(err) {
    if (this.fatal == null)
      this.fatal = err
    for (const p of this.pending.splice(0)) {
      clearTimeout(p.timer)
      p.reject(err)
    }
  }

  dispatch(value) {
    if (value && value.type === 'event') {
      this.events.push(value)
      for (const fn of this.listeners)
        fn(value)
      return
    }
    if (!value || value.type !== 'response')
      return
    const key = JSON.stringify(value.id)
    let idx = this.pending.findIndex(p => p.key === key)

    // An invalid id (for example an object/null) yields id:null. The service
    // serves one request at a time, so fall back to the oldest request.
    if (idx < 0 && value.id == null)
      idx = 0
    if (idx < 0) {
      // Not a response to a tracked request (for example a stray error).
      return
    }
    const [ p ] = this.pending.splice(idx, 1)

    clearTimeout(p.timer)
    p.resolve(value)
  }

  onEvent(fn) {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  sendRaw(text) {
    if (this.fatal)
      throw this.fatal
    if (this.mode == 'socket') {
      if (this.socket.destroyed)
        throw new Error('service socket closed')
      this.socket.write(text)
    }
    else {
      this.child.stdin.write(text)
    }
  }

  async request(req) {
    if (this.fatal)
      throw this.fatal
    if (!req || typeof req != 'object' || Array.isArray(req))
      throw new Error('request must be a JSON object')

    await this.ready()

    const payload = { v: 1, ...req }

    if (payload.id === undefined || payload.id === null)
      payload.id = 'c' + (++this.counter)
    if (req.source === undefined && this.source !== undefined && this.source !== null)
      payload.source = this.source
    if (req.actor === undefined && this.actor !== undefined && this.actor !== null)
      payload.actor = this.actor

    const key = JSON.stringify(payload.id)

    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        const i = this.pending.indexOf(entry)

        if (i >= 0)
          this.pending.splice(i, 1)
        reject(new Error('timeout waiting for response id=' + key +
                         ' after ' + this.timeoutMs + 'ms'))
      }, this.timeoutMs)
      const entry = { key, resolve, reject, timer }

      this.pending.push(entry)
      try {
        this.sendRaw(JSON.stringify(payload) + '\n')
      }
      catch (err) {
        clearTimeout(timer)
        const i = this.pending.indexOf(entry)

        if (i >= 0)
          this.pending.splice(i, 1)
        reject(err)
      }
    })
  }

  async close() {
    if (this.exited)
      return this.exited
    if (this.mode == 'socket') {
      this.closing = true
      if (!this.socket.destroyed)
        this.socket.end()
      let timer = null
      const exited = await Promise.race([
        this.exitPromise,
        new Promise(resolve => {
          timer = setTimeout(() => {
            this.socket.destroy()
            resolve({ code: null, signal: 'SIGKILL', stderr: this.stderr, timedOut: true })
          }, 5000)
        }),
      ])

      if (timer != null)
        clearTimeout(timer)
      if (this.exited == null)
        this.exited = exited
      return exited
    }
    if (this.child.exitCode == null && this.child.signalCode == null)
      this.child.stdin.end()
    let timer = null
    const exited = await Promise.race([
      this.exitPromise,
      new Promise(resolve => {
        timer = setTimeout(() => {
          this.child.kill('SIGKILL')
          resolve({ code: null, signal: 'SIGKILL', stderr: this.stderr, timedOut: true })
        }, 5000)
      }),
    ])

    if (timer != null)
      clearTimeout(timer)
    if (this.exited == null)
      this.exited = exited
    return exited
  }
}
