#!/usr/bin/env node

// Focused bounded async man page read service checks: installed man page
// (read-only allowed, no seq/view/restore mutation), missing/unsafe/ambiguous
// structured errors without path or secret leakage, timeout/cancel/caps,
// socket transport event delivery + disconnect cleanup.

import { spawn, spawnSync } from 'node:child_process'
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

class LineClient {
  constructor(child) {
    this.child = child
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.closed = false
    this.closeInfo = null
    child.stdout.setEncoding('utf8')
    child.stderr.setEncoding('utf8')
    child.stdout.on('data', chunk => {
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
          for (const w of this.waiters.splice(0))
            w.reject(new Error('non-JSON service output: ' + raw.slice(0, 120)))
          continue
        }
        this.lines.push(value)
        this.pump()
      }
    })
    child.stderr.on('data', chunk => { this.stderr += chunk })
    child.on('exit', (code, signal) => {
      this.closed = true
      this.closeInfo = { code, signal }
      for (const w of this.waiters.splice(0))
        w.reject(new Error('service exited code=' + code + ' signal=' + signal +
                           ' stderr=' + this.stderr.slice(0, 200)))
    })
  }

  pump() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[i]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        clearTimeout(w.timer)
        w.resolve(item)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 10000) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        resolve,
        reject,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)

          if (i >= 0)
            this.waiters.splice(i, 1)
          reject(new Error('timed out waiting for ' + description))
        }, timeoutMs),
      }

      this.waiters.push(w)
    })
  }

  request(obj, timeoutMs = 10000) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
    return this.waitFor(v => v && v.type == 'response' && v.id == obj.id,
                        'response ' + obj.id, timeoutMs)
  }
}

class StdioService {
  constructor(args, env = Process.env) {
    this.child = spawn(binary, [ '--protocol', 'stdio', '--protocol-version', '1',
                                 '--dir-watch-interval', '0', ...args ],
                       { stdio: [ 'pipe', 'pipe', 'pipe' ], env })
    this.client = new LineClient(this.child)
  }

  async hello(role) {
    const r = await this.client.request({
      v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role,
    })

    check(r.ok === true, 'hello failed: ' + JSON.stringify(r))
    return r
  }

  request(obj, timeoutMs) {
    return this.client.request({ v: 1, source: 'agent', actor: 'man-check', ...obj },
                               timeoutMs)
  }

  async close() {
    this.child.stdin.end()
    const deadline = Date.now() + 5000

    while (this.client.closed == false && Date.now() < deadline)
      await sleep(10)
    check(this.client.closed, 'stdio service did not exit on EOF')
    return this.client.closeInfo
  }
}

class SocketService {
  constructor(args, env = Process.env) {
    this.stderr = ''
    this.child = spawn(binary, [ '--service', 'socket', '--dir-watch-interval', '0',
                                 ...args ],
                       { stdio: [ 'ignore', 'pipe', 'pipe' ], env })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => { this.stderr += chunk })
    this.exitPromise = new Promise(resolve => {
      this.child.on('exit', (code, signal) => resolve({ code, signal }))
    })
  }

  async stop() {
    if (this.child.exitCode == null)
      this.child.kill('SIGTERM')
    const deadline = Date.now() + 3000

    while (this.child.exitCode == null && Date.now() < deadline)
      await sleep(10)
    if (this.child.exitCode == null) {
      this.child.kill('SIGKILL')
      return { code: null, signal: 'SIGKILL' }
    }
    return this.exitPromise
  }
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.socket = Net.createConnection({ path: socketPath })
    this.connected = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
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
        this.lines.push(JSON.parse(raw))
        for (let i = 0; i < this.waiters.length; i++) {
          const w = this.waiters[i]
          const idx = this.lines.findIndex(w.pred)

          if (idx >= 0) {
            const [ item ] = this.lines.splice(idx, 1)

            this.waiters.splice(i, 1)
            i--
            clearTimeout(w.timer)
            w.resolve(item)
          }
        }
      }
    })
    this.socket.on('close', () => { this.closed = true })
    this.socket.on('error', () => {})
  }

  async connect() {
    await this.connected
    return this
  }

  waitFor(pred, description, timeoutMs = 10000) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred,
        resolve,
        reject,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)

          if (i >= 0)
            this.waiters.splice(i, 1)
          reject(new Error('timed out waiting for ' + description))
        }, timeoutMs),
      }

      this.waiters.push(w)
    })
  }

  request(obj, timeoutMs = 10000) {
    this.socket.write(JSON.stringify(obj) + '\n')
    return this.waitFor(v => v && v.type == 'response' && v.id == obj.id,
                        'response ' + obj.id, timeoutMs)
  }

  destroy() {
    this.socket.destroy()
  }
}

const fakeManScript = `#!/bin/sh
isw=0
hass=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  [ "$a" = "-s" ] && hass=1
  last="$a"
done
case "$last" in
  ambig)
    if [ "$isw" = 1 ]; then
      if [ "$hass" = 1 ]; then
        printf '/fake/man5/ambig.5.gz\\n'
      else
        printf '/fake/man3/ambig.3.gz\\n/fake/man5/ambig.5.gz\\n'
      fi
      exit 0
    fi
    printf 'AMBIG(5)                           User Commands                          AMBIG(5)\\n\\nNAME\\n       ambig - test page\\n\\nSEE ALSO\\n       man(1), printf(3)\\n'
    exit 0
    ;;
  slow)
    if [ "$isw" = 1 ]; then printf '/fake/man1/slow.1.gz\\n'; exit 0; fi
    sleep 5
    printf 'SLOW(1)\\n'
    exit 0
    ;;
  capsline)
    if [ "$isw" = 1 ]; then printf '/fake/man1/capsline.1.gz\\n'; exit 0; fi
    printf 'LONG '
    head -c 600 /dev/zero | tr '\\0' x
    printf '\\n'
    i=0
    while [ "$i" -lt 5000 ]; do printf 'line %s\\n' "$i"; i=$((i+1)); done
    exit 0
    ;;
  failpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/failpage.1.gz\\n'; exit 0; fi
    printf 'SECRET_TOKEN_VALUE /fake/secret\\n' >&2
    exit 1
    ;;
  envpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/envpage.1.gz\\n'; exit 0; fi
    printf 'ENV %s %s\\n' "$TRICH_TEST_TOKEN" "$MY_SECRET"
    exit 0
    ;;
  body)
    if [ "$isw" = 1 ]; then printf '/fake/man1/body.1.gz\\n'; exit 0; fi
    printf 'BODY(1)                            User Commands                           BODY(1)\\n\\nNAME\\n       body - marker BODY_MARKER_XYZ\\n\\nSEE ALSO\\n       printf(3)\\n'
    exit 0
    ;;
  stylepage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/stylepage.1.gz\\n'; exit 0; fi
    printf 'STYLE(1)                    User Commands                   STYLE(1)\\n\\n'
    printf 'N\\bNA\\bAM\\bME\\bE\\n'
    printf '       body \\033[1mbold\\033[22m and \\033[4munder\\033[24m and _\\bu_\\bn: printf(3)\\n'
    printf '\\nSEE ALSO\\n       https://example.com/style\\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
`

function hasPathLeak(text) {
  return text.includes('/fake/') || text.includes('/usr/share/man')
}

const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tmp = Fs.mkdtempSync(Path.join(tmpBase, 'trich-man-check-'))

try {
  const fakeBin = Path.join(tmp, 'bin')
  const work = Path.join(tmp, 'work')

  Fs.mkdirSync(fakeBin, { recursive: true })
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(fakeBin, 'man'), fakeManScript, { mode: 0o755 })
  const fakeEnv = {
    ...Process.env,
    PATH: fakeBin + ':' + (Process.env.PATH || ''),
    TRICH_TEST_TOKEN: 'ENV_SECRET_VALUE_XYZ',
    MY_SECRET: 'ENV_SECRET_VALUE_ABC',
  }

  // Installed man page: read-only role allowed, deterministic plain text,
  // sections, no seq/view mutation, structured missing/unsafe errors.
  const real = new StdioService([ '--work', work, '--role', 'read-only' ])

  const hello = await real.hello('read-only')

  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('man'),
        'hello capabilities missing man')
  let r = await real.request({
    id: 'm1', op: 'man', page: 'man', section: 1,
  })

  check(r.ok === true && r.status == 'ok' && r.page == 'man' && r.section == '1' &&
        r.title != '' && r.path.startsWith('/') && r.text.includes('NAME') &&
        Array.isArray(r.lines) && r.lines.join('\n') == r.text &&
        r.line_count === r.lines.length && r.output_bytes === Buffer.byteLength(r.text) &&
        Array.isArray(r.sections) && r.sections.some(s => s.title == 'NAME') &&
        Array.isArray(r.links),
        'installed man read mismatch: ' + JSON.stringify(r).slice(0, 400))
  check(r.seq === 0, 'man read bumped seq: ' + r.seq)
  check(r.text.includes('\b') == false && r.text.includes('\u001b') == false,
        'man text contains overstrike/ANSI controls')
  check(Array.isArray(r.spans) && r.spans.length > 0 &&
        r.spans_truncated === false &&
        r.spans.every(s => s && Number.isInteger(s.line) &&
          s.line >= 0 && s.line < r.lines.length &&
          Number.isInteger(s.start) && Number.isInteger(s.end) &&
          s.start >= 0 && s.end > s.start &&
          s.end <= Buffer.byteLength(r.lines[s.line]) &&
          typeof s.style == 'string' && s.style.length > 0 &&
          s.style.includes('\b') == false && s.style.includes('\u001b') == false),
        'installed man style spans mismatch: ' +
        JSON.stringify((r.spans || []).slice(0, 4)))
  check(r.spans.some(s => s.style == 'heading' &&
          r.lines[s.line].slice(s.start, s.end) == 'NAME') &&
        r.spans.some(s => /bold/.test(s.style)) &&
        r.spans.some(s => /italic|underline/.test(s.style)),
        'installed man missing heading/emphasis spans: ' +
        JSON.stringify((r.spans || []).slice(0, 20)))
  check(r.limits && r.limits.max_spans === 4096 &&
        r.limits.max_spans_per_line === 32,
        'installed man span limits mismatch: ' + JSON.stringify(r.limits))

  const v = await real.request({ id: 'v', op: 'view' })

  check(v.ok === true && v.seq === 0, 'man mutated view/seq')
  r = await real.request({ id: 'missing', op: 'man', page: 'nonexistent_man_page_trich_xyz' })
  check(r.ok === false && r.code == 'not_found' && hasPathLeak(JSON.stringify(r)) == false,
        'missing page mismatch: ' + JSON.stringify(r))
  r = await real.request({ id: 'unsafe', op: 'man', page: '-ls' })
  check(r.ok === false && r.code == 'invalid_request' &&
        JSON.stringify(r).includes('-ls') == false,
        'unsafe page mismatch: ' + JSON.stringify(r))
  await real.close()

  // Fake man: ambiguity, caps, timeout, cancel, errors/no secrets/no paths.
  const fake = new StdioService([ '--work', work, '--role', 'edit' ], fakeEnv)

  await fake.hello('edit')
  r = await fake.request({ id: 'ambig', op: 'man', page: 'ambig' })
  check(r.ok === false && r.code == 'man_ambiguous' &&
        Array.isArray(r.sections) && r.sections.join(',') == '3,5' &&
        hasPathLeak(JSON.stringify(r)) == false,
        'ambiguous page mismatch: ' + JSON.stringify(r))
  r = await fake.request({ id: 'ambig5', op: 'man', page: 'ambig', section: '5' })
  check(r.ok === true && r.section == '5' && r.path == '/fake/man5/ambig.5.gz' &&
        r.sections.map(s => s.title).join(',') == 'NAME,SEE ALSO' &&
        r.links.some(l => l.href == 'man:printf(3)' && l.page == 'printf' &&
                          l.section == '3'),
        'ambiguous section read mismatch: ' + JSON.stringify(r).slice(0, 400))

  r = await fake.request({ id: 'style', op: 'man', page: 'stylepage' })
  const styleRaw = JSON.stringify(r)
  check(r.ok === true && r.status == 'ok' && Array.isArray(r.spans) &&
        r.spans.length > 0 && r.spans_truncated === false &&
        r.lines.join('\n') == r.text &&
        r.spans.every(s => s.line >= 0 && s.line < r.lines.length &&
          s.start >= 0 && s.end > s.start &&
          s.end <= Buffer.byteLength(r.lines[s.line])),
        'styled fake man spans mismatch: ' + styleRaw.slice(0, 400))
  check(r.spans.some(s => s.style == 'heading' &&
          r.lines[s.line].slice(s.start, s.end) == 'NAME') &&
        r.spans.some(s => s.style == 'bold' &&
          r.lines[s.line].slice(s.start, s.end) == 'bold') &&
        r.spans.some(s => s.style == 'underline' &&
          r.lines[s.line].slice(s.start, s.end) == 'under') &&
        r.spans.some(s => s.style == 'link' &&
          r.lines[s.line].slice(s.start, s.end) == 'printf(3)') &&
        r.spans.some(s => s.style == 'link' &&
          r.lines[s.line].slice(s.start, s.end) == 'https://example.com/style'),
        'styled fake man missing classes: ' + JSON.stringify(r.spans))
  const spansRaw = JSON.stringify(r.spans)
  check(spansRaw.includes('STYLE(1)') == false &&
        spansRaw.includes('printf(3)') == false &&
        !r.spans.some(s => typeof s.style != 'string' || /[\r\n]/.test(s.style)),
        'style spans must contain only bounded class tokens')

  let start = Date.now()
  r = await fake.request({ id: 'timeout', op: 'man', page: 'slow', timeout_ms: 100 })
  check(r.ok === true && r.timed_out === true && r.status == 'timed_out' &&
        Date.now() - start < 2000,
        'timeout man mismatch: ' + JSON.stringify(r))

  const slowId = 'slow-cancel'
  const slowP = fake.request({ id: slowId, op: 'man', page: 'slow', timeout_ms: 5000 })
  const cr = await fake.request({ id: 'cancel', op: 'man-cancel', request_id: slowId })

  check(cr.ok === true && cr.cancelled === true && cr.cancelled_count === 1,
        'man-cancel response mismatch: ' + JSON.stringify(cr))
  start = Date.now()
  r = await slowP
  check(r.ok === true && r.cancelled === true && r.status == 'cancelled' &&
        Date.now() - start < 2000,
        'cancelled man mismatch: ' + JSON.stringify(r))

  r = await fake.request({ id: 'caps', op: 'man', page: 'capsline' })
  const lines = Array.isArray(r.lines) ? r.lines : []
  check(r.ok === true && r.truncated === true && r.truncated_width === true &&
        r.truncated_lines === true && lines.length == 4000 &&
        r.line_count === 4000 && r.output_bytes === Buffer.byteLength(r.text) &&
        Buffer.byteLength(r.text) <= (128 << 10) && lines.join('\n') === r.text &&
        lines.every(l => Buffer.byteLength(l) <= 240) &&
        Array.isArray(r.spans) && r.spans.length <= 4096,
        'caps man mismatch: ' + JSON.stringify({ truncated: r.truncated,
          lines: lines.length, bytes: r.text && r.text.length }))

  r = await fake.request({ id: 'fail', op: 'man', page: 'failpage' })
  const failRaw = JSON.stringify(r)

  check(r.ok === false && r.code == 'man_failed' &&
        failRaw.includes('SECRET_TOKEN_VALUE') == false && hasPathLeak(failRaw) == false,
        'failed man leaked or wrong: ' + failRaw)

  r = await fake.request({ id: 'env', op: 'man', page: 'envpage' })
  const envRaw = JSON.stringify(r)

  check(r.ok === true && envRaw.includes('ENV_SECRET_VALUE_XYZ') == false &&
        envRaw.includes('ENV_SECRET_VALUE_ABC') == false,
        'env secret leaked into man output: ' + envRaw)

  await fake.close()

  // Socket transport: read-only man allowed; disconnect cancels slow worker
  // and the context service stays up for another connection.
  const rt = Path.join(tmp, 'runtime')

  Fs.mkdirSync(rt, { recursive: true })
  const sock = new SocketService([
    '--runtime-dir', rt, '--work', work, '--role', 'edit',
  ], fakeEnv)

  await waitForFile(Path.join(rt, 'context.sock'))
  await waitForFile(Path.join(rt, 'token'))
  const token = Fs.readFileSync(Path.join(rt, 'token'), 'utf8').trim()
  let sc = await new SocketClient(Path.join(rt, 'context.sock')).connect()
  let hr = await sc.request({
    v: 1, id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role: 'read-only', token,
  })

  check(hr.ok === true && hr.capabilities.includes('man'), 'socket hello failed')
  r = await sc.request({ id: 'sm', op: 'man', page: 'body' })
  check(r.ok === true && r.status == 'ok' && r.seq === 0 &&
        r.text.includes('BODY_MARKER_XYZ'),
        'socket man read mismatch: ' + JSON.stringify(r).slice(0, 300))
  sc.socket.write(JSON.stringify({ id: 'disc-slow', op: 'man', page: 'slow',
                                   timeout_ms: 5000 }) + '\n')
  await sleep(50)
  sc.destroy()
  await sleep(100)
  sc = await new SocketClient(Path.join(rt, 'context.sock')).connect()
  hr = await sc.request({
    v: 1, id: 'h2', op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role: 'read-only', token,
  })
  check(hr.ok === true, 'service did not survive disconnected man client')
  r = await sc.request({ id: 'alive', op: 'view' })
  check(r.ok === true && r.seq === 0, 'view after disconnect failed')
  sc.destroy()
  start = Date.now()
  const stopInfo = await sock.stop()

  check(stopInfo.code === 0 && Date.now() - start < 2500,
        'socket service shutdown mismatch: ' + JSON.stringify(stopInfo))

  console.log('man-check: PASS')
}
finally {
  Fs.rmSync(tmp, { recursive: true, force: true })
}
