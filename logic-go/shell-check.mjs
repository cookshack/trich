#!/usr/bin/env node
// Native shell command in buffer / compile deterministic service checks.
// Covers bounded async runner (stdout/stderr/exit/timeout/cap/cwd/rerun/
// interrupt), socket role gating, editable transient output buffers
// (point/mark/apply/undo/view-point/not_file_buffer saves/rerun reset) +
// scroll/range, command history-free protocol behavior, restore metadata and
// secret non-leakage (capability token, env secrets, output/command not
// persisted).

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'

const bin = Process.argv[2]
if (!bin) {
  console.error('usage: shell-check.mjs <trich-service>')
  Process.exit(2)
}
let fails = 0
function check(cond, msg) {
  if (!cond) {
    fails++
    console.error('shell-check: FAIL ' + msg)
  }
}
function fail(msg) {
  console.error('shell-check: FAIL ' + msg)
  Process.exit(1)
}
function wait(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}
const tmp = Fs.mkdtempSync('/tmp/opencode/trich-shell-check-')
const work = Path.join(tmp, 'work')
const runtime = Path.join(tmp, 'runtime')
const restorePath = Path.join(tmp, 'restore.json')
Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
Fs.mkdirSync(runtime, { recursive: true })
Fs.chmodSync(runtime, 0o700)
Fs.writeFileSync(Path.join(work, 'sub', 'a.txt'), 'alpha\n')
Fs.writeFileSync(Path.join(work, 'root.txt'), 'root\n')
Fs.mkdirSync(Path.join(work, 'runline'), { recursive: true })
Fs.writeFileSync(Path.join(work, 'runline', 'lines.sh'),
  "printf 'runline-one\\n'\n# comment line\n   \necho runline-err; exit 7\n")
Fs.writeFileSync(Path.join(work, 'runline', 'notes.md'),
  'before\n```sh\necho code-one\n# code comment\nprintf \'code-two\\n\'\n```\nafter\ninline `printf \'inline-ok\\n\'` end\n')
Fs.writeFileSync(Path.join(work, 'runline', 'sel.sh'),
  "printf 'sel-ok\\n'\n")
Fs.writeFileSync(Path.join(work, 'runline', 'sec.txt'),
  "env; printf 'source-secret-output\\n'\n")
Process.on('exit', () => {
  try { Fs.rmSync(tmp, { recursive: true, force: true }) } catch {}
})

const secretEnv = 'shell-env-secret-xyz'
const svc = spawn(bin, [
  '--service', 'socket', '--runtime-dir', runtime,
  '--work', work, '--context-id', 'ctx-shell-check', '--role', 'command',
  '--subscribe-queue', '8', '--response-queue', '64',
  '--dir-watch-interval', '0', '--restore-file', restorePath,
], {
  stdio: [ 'ignore', 'pipe', 'pipe' ],
  env: { ...Process.env, TRICH_SECRET_TOKEN: secretEnv, API_KEY: secretEnv },
})
let svcOut = ''
let svcErr = ''
svc.stdout.on('data', d => { svcOut += d })
svc.stderr.on('data', d => { svcErr += d })
const sock = Path.join(runtime, 'context.sock')
const tokenPath = Path.join(runtime, 'token')

async function waitSocket() {
  for (let i = 0; i < 100; i++) {
    if (Fs.existsSync(sock) && Fs.existsSync(tokenPath))
      return
    if (svc.exitCode != null)
      fail('service exited early: ' + svcErr)
    await wait(20)
  }
  fail('service socket did not appear')
}

class Client {
  constructor(role, token) {
    this.role = role
    this.token = token
    this.buf = ''
    this.next = 0
    this.pending = new Map()
    this.events = []
    this.listeners = new Set()
    this.socket = Net.createConnection(sock)
    this.ready = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => this.onData(chunk))
  }
  onData(chunk) {
    this.buf += chunk
    for (;;) {
      const nl = this.buf.indexOf('\n')
      if (nl < 0) break
      const line = this.buf.slice(0, nl)
      this.buf = this.buf.slice(nl + 1)
      if (!line.trim()) continue
      const msg = JSON.parse(line)
      if (msg.type === 'event') {
        this.events.push(msg)
        for (const fn of [ ...this.listeners ]) fn(msg)
        continue
      }
      const key = JSON.stringify(msg.id)
      const p = this.pending.get(key)
      if (p) {
        this.pending.delete(key)
        clearTimeout(p.timer)
        p.resolve(msg)
      }
    }
  }
  async hello(extra = {}) {
    await this.ready
    this.socket.write(JSON.stringify({
      v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: this.role, token: this.token, ...extra,
    }) + '\n')
    return this.waitId('hello')
  }
  waitId(id, ms = 10000) {
    return new Promise((resolve, reject) => {
      const key = JSON.stringify(id)
      const timer = setTimeout(() => {
        this.pending.delete(key)
        reject(new Error('timeout waiting response id=' + id))
      }, ms)
      this.pending.set(key, { resolve, timer })
    })
  }
  async request(fields) {
    const id = 'c' + (++this.next)
    const p = this.waitId(id)
    this.socket.write(JSON.stringify({
      v: 1, id, source: 'agent', actor: 'shell-check', ...fields,
    }) + '\n')
    return p
  }
  onEvent(fn) {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }
  close() {
    this.socket.destroy()
  }
}

function viewEntry(view, id) {
  return view && Array.isArray(view.views)
    ? view.views.find(v => v.id === id) : null
}

async function waitDone(client, viewId, timeoutMs = 5000) {
  const start = Date.now()
  for (;;) {
    const res = await client.request({ op: 'view' })
    if (!res.ok) fail('view failed while waiting: ' + JSON.stringify(res).slice(0, 300))
    const e = viewEntry(res.view, viewId)
    if (e && e.output && !e.output.running)
      return { entry: e, view: res.view }
    if (Date.now() - start > timeoutMs)
      fail('timed out waiting for output view ' + viewId + ': ' + JSON.stringify(e && e.output))
    await wait(20)
  }
}

try {
  await waitSocket()
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  check(token.length > 0, 'token file empty')

  const ro = new Client('read-only', token)
  const edit = new Client('edit', token)
  const cmd = new Client('command', token)
  const hro = await ro.hello()
  const hed = await edit.hello()
  const hcmd = await cmd.hello()
  check(hro.ok && hed.ok && hcmd.ok, 'hello failed for roles')
  check(Array.isArray(hed.capabilities) && hed.capabilities.includes('shell-run'),
        'hello capabilities missing shell-run')
  check(Array.isArray(hed.surface_kinds) && hed.surface_kinds.includes('output'),
        'hello surface_kinds missing output')

  // Read-only role denied, no mutation.
  {
    const r = await ro.request({ op: 'shell-run', surface: 'shell', command: 'echo no' })
    check(r.ok === false && r.code === 'capability_denied' && r.seq === 0,
          'read-only shell-run not denied cleanly: ' + JSON.stringify(r).slice(0, 250))
    const ri = await ro.request({ op: 'shell-interrupt', view: 'view-0' })
    check(ri.ok === false && ri.code === 'capability_denied' && ri.seq === 0,
          'read-only shell-interrupt not denied: ' + JSON.stringify(ri).slice(0, 250))
  }

  // Selected file directory cwd, stdout/stderr combined, exit status, events.
  {
    const open = await edit.request({ op: 'open-file', base: 'workspace', path: 'sub/a.txt' })
    check(open.ok === true, 'open-file sub/a.txt failed')
    const sub = await edit.request({ op: 'subscribe', since_seq: open.seq })
    check(sub.ok === true, 'subscribe failed')
    let sawAsyncUpdate = null
    const off = edit.onEvent(ev => {
      if (ev.audit && ev.audit.source === 'shell' && ev.view &&
          ev.view.views)
        sawAsyncUpdate = ev
    })
    const r = await edit.request({
      op: 'shell-run', surface: 'shell',
      command: 'pwd; printf "out\\n"; printf "err\\n" >&2; exit 3',
    })
    check(r.ok === true && r.view_id && r.shell && r.shell.running === true,
          'shell-run response mismatch: ' + JSON.stringify(r).slice(0, 300))
    check(r.shell.cwd === 'sub', 'selected cwd = ' + r.shell.cwd + ', want sub')
    check(r.shell.output_limit === 67108864 && r.shell.timeout_ms === 0,
          'shell limits mismatch: ' + JSON.stringify(r.shell))
    const done = await waitDone(edit, r.view_id)
    const out = done.entry.output
    check(out.status === 'exited' && out.exit_code === 3,
          'exit status mismatch: ' + JSON.stringify(out))
    const text = done.entry.lines.join('\n')
    check(text.includes('out') && text.includes('err'),
          'stdout/stderr missing: ' + text)
    check(text.includes('/sub'), 'pwd not in selected dir: ' + text)
    check(done.entry.kind === 'output' && done.entry.surface === 'shell' &&
          done.entry.editable === false && done.entry.title.startsWith('Shell: ') &&
          done.entry.buffer && done.entry.point &&
          done.entry.cursor && done.entry.cursor.kind === 'point' &&
          done.entry.output.edited !== true,
          'read-only output view metadata mismatch: ' +
          JSON.stringify(done.entry).slice(0, 400))
    check(sawAsyncUpdate != null, 'no async shell event observed')
    off()

    // Non-interactive output is a read-only file-backed log: view-point and
    // view-range work, edits and file ops reject without mutation, and the
    // read-only role remains denied.
    const vp = await edit.request({
      op: 'view-point', view: r.view_id, line: 0, col: 0,
    })
    check(vp.ok === true && vp.offset === 0 && vp.line === 0 &&
          vp.line_count === done.entry.line_count,
          'output view-point mismatch: ' + JSON.stringify(vp).slice(0, 250))
    let rr = await edit.request({ op: 'apply', event: [ 'command', 'set-point', 0 ] })
    check(rr.ok === true, 'output point set-point failed: ' + JSON.stringify(rr).slice(0, 250))
    rr = await edit.request({ op: 'apply', event: [ 'key', 'C-n' ] })
    check(rr.ok === true, 'output C-n navigation failed: ' + JSON.stringify(rr).slice(0, 250))
    rr = await edit.request({ op: 'apply', event: [ 'type', 'Z' ] })
    check(rr.ok === false && rr.code === 'read_only_view',
          'output type edit not rejected read-only: ' + JSON.stringify(rr).slice(0, 250))
    let ov = await edit.request({ op: 'view' })
    let oe = viewEntry(ov.view, r.view_id)
    check(oe && oe.editable === false && oe.buffer && oe.point &&
          oe.point.line === 1 && oe.buffer.text === undefined,
          'output point mutated unexpectedly after rejected edit: ' +
          JSON.stringify(oe && { b: oe.buffer, p: oe.point, o: oe.output }).slice(0, 400))
    // Read-only mark + copy region works.
    rr = await edit.request({ op: 'apply', event: [ 'key', 'C-space' ] })
    check(rr.ok === true, 'output mark toggle failed: ' + JSON.stringify(rr).slice(0, 250))
    rr = await edit.request({ op: 'apply', event: [ 'key', 'C-n' ] })
    rr = await edit.request({ op: 'apply', event: [ 'key', 'A-w' ] })
    check(rr.ok === true && rr.clipboard && rr.clipboard.action === 'copy' &&
          rr.clipboard.text.includes('/sub'),
          'output read-only copy mismatch: ' + JSON.stringify(rr).slice(0, 250))
    for (const req of [
      { op: 'save' },
      { op: 'save-as', path: 'out.txt' },
      { op: 'revert-buffer', view: r.view_id },
    ]) {
      const fr = await edit.request(req)
      check(fr.ok === false && fr.code === 'read_only_view' &&
            fr.no_mutation === true,
            'output file op not rejected read-only for ' + req.op + ': ' +
            JSON.stringify(fr).slice(0, 250))
    }
    const roEdit = await ro.request({
      op: 'apply', view: r.view_id, event: [ 'type', 'Q' ],
    })
    check(roEdit.ok === false && roEdit.code === 'capability_denied',
          'read-only output edit not denied: ' + JSON.stringify(roEdit).slice(0, 250))
    // Reset active current dir to workspace root for the remaining legacy
    // workspace-relative shell/compile fixtures (per-buffer cwd persists on
    // output views created from the selected subdirectory).
    const rootOpen = await edit.request({
      op: 'open-file', base: 'workspace', path: 'root.txt',
    })
    check(rootOpen.ok === true, 'open workspace root reset file failed')
  }

  // Async liveness: shell-run returns immediately, view responds while running.
  {
    const t0 = Date.now()
    const r = await edit.request({
      op: 'shell-run', surface: 'shell',
      command: 'printf start; sleep 0.35; printf end',
    })
    const runMs = Date.now() - t0
    check(r.ok === true, 'async shell-run failed')
    check(runMs < 300, 'shell-run blocked ' + runMs + 'ms')
    const t1 = Date.now()
    const mid = await edit.request({ op: 'view' })
    const viewMs = Date.now() - t1
    check(mid.ok === true && viewMs < 300, 'view blocked ' + viewMs + 'ms')
    const me = viewEntry(mid.view, r.view_id)
    check(me && me.output && me.output.running === true,
          'running state not visible while command sleeps')
    const done = await waitDone(edit, r.view_id)
    const text = done.entry.lines.join('\n')
    check(done.entry.output.status === 'exited' &&
          done.entry.output.exit_code === 0 &&
          text.includes('start') && text.includes('end'),
          'async output incomplete: ' + JSON.stringify(done.entry.output))
  }

  // Timeout kills the process group and reports timed_out.
  {
    const t0 = Date.now()
    const r = await edit.request({
      op: 'shell-run', surface: 'shell', command: 'sleep 5', timeout_ms: 120,
    })
    check(r.ok === true, 'timeout shell-run failed')
    const done = await waitDone(edit, r.view_id, 2500)
    const ms = Date.now() - t0
    check(ms < 2000, 'timeout took ' + ms + 'ms')
    check(done.entry.output.status === 'timed_out' &&
          done.entry.output.running === false &&
          done.entry.output.exit_code === -1,
          'timeout status mismatch: ' + JSON.stringify(done.entry.output))
  }

  // Full output spool: beyond the old 64 KiB cap stays complete/untruncated
  // and view-range stays bounded.
  {
    const r = await edit.request({
      op: 'shell-run', surface: 'shell', command: 'seq 1 30000',
    })
    check(r.ok === true, 'large shell-run failed')
    const done = await waitDone(edit, r.view_id)
    const out = done.entry.output
    check(out.truncated !== true && out.output_bytes > 65536 &&
          out.output_limit === 67108864,
          'full output mismatch: ' + JSON.stringify(out))
    check(!done.entry.lines.join('\n').includes('output truncated at'),
          'unexpected truncation marker')
    check(done.entry.lines.length >= 30001 ||
          done.entry.line_count >= 30001,
          'full output line count mismatch: ' +
          JSON.stringify({ lines: done.entry.lines.length, lc: done.entry.line_count }))
    const range = await edit.request({
      op: 'view-range', view: r.view_id, start_line: 29998, count: 4,
    })
    check(range.ok === true && Array.isArray(range.lines) &&
          range.lines.length <= 4 && range.lines.length > 0 &&
          range.line_count >= 30001 &&
          range.lines[0] === '29998' && range.lines[1] === '29999',
          'view-range on output mismatch: ' + JSON.stringify(range).slice(0, 250))
    const scroll = await edit.request({ op: 'view-scroll', y: 5 })
    check(scroll.ok === true && scroll.scroll && scroll.scroll.y === 5,
          'view-scroll on output mismatch: ' + JSON.stringify(scroll).slice(0, 250))
    // PTY stdin bytes reach a running command.
    const rr = await edit.request({
      op: 'shell-run', surface: 'shell',
      command: 'read line; printf "got:%s\\n" "$line"',
    })
    check(rr.ok === true, 'PTY stdin shell-run failed')
    await wait(60)
    const inp = await edit.request({
      op: 'shell-stdin', view: rr.view_id, data: 'pty-line\r',
    })
    check(inp.ok === true && inp.bytes === 9,
          'shell-stdin request mismatch: ' + JSON.stringify(inp).slice(0, 250))
    const ptyDone = await waitDone(edit, rr.view_id)
    check(ptyDone.entry.lines.join('\n').includes('got:pty-line'),
          'PTY stdin output missing: ' + ptyDone.entry.lines.join('\n'))
  }

  // Compile surface: title/footer/exit code.
  {
    const r = await edit.request({
      op: 'shell-run', surface: 'compile',
      command: 'printf "compile-ok"; exit 2',
    })
    check(r.ok === true, 'compile shell-run failed')
    const done = await waitDone(edit, r.view_id)
    check(done.entry.surface === 'compile' &&
          done.entry.title.startsWith('Compile: ') &&
          done.entry.output.kind === 'compile' &&
          done.entry.output.status === 'exited' &&
          done.entry.output.exit_code === 2,
          'compile metadata mismatch: ' + JSON.stringify(done.entry).slice(0, 300))
    const text = done.entry.lines.join('\n')
    check(text.includes('compile-ok') &&
          text.includes('### Compile exit with 2'),
          'compile footer missing: ' + text)
  }

  // Compiler/tool diagnostics: parse, navigate/stop/skip, line action,
  // legacy+windowed metadata, role non-leak/role gating.
  let errorViewId = null
  {
    Fs.writeFileSync(Path.join(work, 'main.go'),
      'package main\n\nfunc main() {\n\tx\n}\n')
    Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
    Fs.writeFileSync(Path.join(work, 'sub', 'a.c'),
      'int main(){\n  return 0\n}\n')
    Fs.writeFileSync(Path.join(work, 'real.go'), 'package main\n')
    Fs.writeFileSync(Path.join(work, 'f.go'), 'package main\n')
    const r = await edit.request({
      op: 'shell-run', surface: 'compile',
      command: "printf 'main.go:4:2: undefined: x\\nsub/a.c:2:3: warning: unused variable\\n'",
    })
    check(r.ok === true, 'diagnostic compile-run failed')
    errorViewId = r.view_id
    const done = await waitDone(edit, errorViewId)
    const out = done.entry.output
    check(out.diagnostic_count === 2 && out.diagnostic_index === -1 &&
          out.diagnostic_limit === 64 && out.diagnostics_truncated !== true &&
          Array.isArray(out.diagnostics) && out.diagnostics.length === 2,
          'compile diagnostic metadata mismatch: ' + JSON.stringify(out).slice(0, 400))
    check(out.diagnostics[0].path === 'main.go' &&
          out.diagnostics[0].line === 4 && out.diagnostics[0].col === 2 &&
          out.diagnostics[0].severity === 'error' &&
          out.diagnostics[0].message === 'undefined: x' &&
          out.diagnostics[0].output_line === 1,
          'Go diagnostic parse mismatch: ' + JSON.stringify(out.diagnostics[0]))
    check(out.diagnostics[1].path === 'sub/a.c' &&
          out.diagnostics[1].severity === 'warning' &&
          out.diagnostics[1].output_line === 2,
          'gcc warning diagnostic parse mismatch: ' + JSON.stringify(out.diagnostics[1]))

    const roErr = await ro.request({
      op: 'shell-error', action: 'next', view: errorViewId,
    })
    check(roErr.ok === false && roErr.code === 'capability_denied',
          'read-only shell-error not denied: ' + JSON.stringify(roErr).slice(0, 250))

    let sr = await edit.request({
      op: 'shell-error', action: 'next', view: errorViewId,
    })
    check(sr.ok === true && sr.error_nav === true && sr.status === 'selected' &&
          sr.path === 'main.go' && sr.line === 4 && sr.col === 2 &&
          sr.diagnostic_index === 0 && sr.diagnostic_count === 2,
          'next error 0 mismatch: ' + JSON.stringify(sr).slice(0, 350))
    const seq0 = sr.seq
    sr = await edit.request({ op: 'shell-error', action: 'next', view: errorViewId })
    check(sr.ok === true && sr.status === 'selected' && sr.path === 'sub/a.c' &&
          sr.severity === 'warning' && sr.diagnostic_index === 1 &&
          sr.seq > seq0, 'next error 1 mismatch: ' + JSON.stringify(sr).slice(0, 350))
    const seq1 = sr.seq
    sr = await edit.request({ op: 'shell-error', action: 'next', view: errorViewId })
    check(sr.ok === true && sr.status === 'end' && sr.path === 'sub/a.c' &&
          sr.diagnostic_index === 1 && sr.seq === seq1,
          'next error stop mismatch: ' + JSON.stringify(sr).slice(0, 350))
    sr = await edit.request({ op: 'shell-error', action: 'prev', view: errorViewId })
    check(sr.ok === true && sr.status === 'selected' && sr.path === 'main.go' &&
          sr.diagnostic_index === 0, 'prev error 0 mismatch: ' + JSON.stringify(sr).slice(0, 350))
    const seqStart = sr.seq
    sr = await edit.request({ op: 'shell-error', action: 'prev', view: errorViewId })
    check(sr.ok === true && sr.status === 'start' && sr.path === 'main.go' &&
          sr.diagnostic_index === 0 && sr.seq === seqStart,
          'prev error stop mismatch: ' + JSON.stringify(sr).slice(0, 350))
    sr = await edit.request({
      op: 'shell-error', action: 'line', view: errorViewId, line: 2,
    })
    check(sr.ok === true && sr.status === 'selected' && sr.path === 'sub/a.c' &&
          sr.diagnostic_index === 1,
          'error line select mismatch: ' + JSON.stringify(sr).slice(0, 350))
    const seqLine = sr.seq
    sr = await edit.request({
      op: 'shell-error', action: 'line', view: errorViewId, line: 0,
    })
    check(sr.ok === true && sr.status === 'no_diagnostic_on_line' &&
          sr.seq === seqLine,
          'clean output line not a nonfatal noop: ' + JSON.stringify(sr).slice(0, 350))

    // Windowed client sees the same bounded diagnostics metadata.
    const win = new Client('edit', token)
    const hwin = await win.hello({
      view_schema: 2, capabilities: [ 'view-window-v1' ],
    })
    check(hwin.ok === true && hwin.view_schema === 2,
          'windowed hello failed: ' + JSON.stringify(hwin).slice(0, 250))
    const wv = await win.request({ op: 'view' })
    const wentry = viewEntry(wv.view, errorViewId)
    check(wentry && wentry.kind === 'output' && wentry.output &&
          wentry.output.diagnostic_count === 2 &&
          wentry.output.diagnostics &&
          wentry.output.diagnostics.length === 2 &&
          wentry.window && Array.isArray(wentry.window.lines),
          'windowed output diagnostics metadata mismatch: ' +
          JSON.stringify(wentry && { o: wentry.output, w: wentry.window }).slice(0, 400))
    win.close()

    // Missing/directory diagnostics are skipped; escapes are rejected.
    const skip = await edit.request({
      op: 'shell-run', surface: 'compile',
      command: "printf 'missing.c:1:1: error: gone\\nsub:1:1: error: dir\\nreal.go:2:1: error: real\\n'",
    })
    const skipDone = await waitDone(edit, skip.view_id)
    check(skipDone.entry.output.diagnostic_count === 3,
          'skip diagnostics count mismatch: ' + JSON.stringify(skipDone.entry.output))
    sr = await edit.request({
      op: 'shell-error', action: 'next', view: skip.view_id,
    })
    check(sr.ok === true && sr.status === 'selected' && sr.path === 'real.go' &&
          sr.skipped === 2 && sr.diagnostic_index === 2,
          'skip missing/dir mismatch: ' + JSON.stringify(sr).slice(0, 350))
    const seqSkip = sr.seq
    sr = await edit.request({
      op: 'shell-error', action: 'prev', view: skip.view_id,
    })
    check(sr.ok === true && sr.status === 'missing_file' &&
          sr.path === 'missing.c' && sr.seq === seqSkip && sr.view === undefined,
          'all-unopenable status mismatch: ' + JSON.stringify(sr).slice(0, 350))
    const escape = await edit.request({
      op: 'shell-run', surface: 'compile',
      command: "printf '%s\\n' '../outside.c:1:1: error: escape' '" +
               tmp.replace(/'/g, "") + "/outside.c:1:1: error: abs'",
    })
    const escapeDone = await waitDone(edit, escape.view_id)
    check(escapeDone.entry.output.diagnostic_count === 2 &&
          escapeDone.entry.output.diagnostics.some(d => d.path.includes('outside.c')),
          'outside diagnostics not parsed: ' +
          JSON.stringify(escapeDone.entry.output.diagnostics))
    sr = await edit.request({
      op: 'shell-error', action: 'next', view: escape.view_id,
    })
    check(sr.ok === true && sr.status !== 'no_errors' &&
          typeof sr.path === 'string' && sr.path.includes('outside.c'),
          'outside diagnostic navigation mismatch: ' + JSON.stringify(sr).slice(0, 250))

    const big = await edit.request({
      op: 'shell-run', surface: 'compile',
      command: "seq 1 200 | sed 's/^/f.go:/;s/$/:1: error: big/'",
    })
    const bigDone = await waitDone(edit, big.view_id)
    check(bigDone.entry.output.diagnostic_count === 64 &&
          bigDone.entry.output.diagnostics_truncated === true &&
          bigDone.entry.output.diagnostics.length === 64,
          'bounded diagnostics mismatch: ' +
          JSON.stringify({ c: bigDone.entry.output.diagnostic_count,
                           t: bigDone.entry.output.diagnostics_truncated }).slice(0, 250))
    const clean = await edit.request({
      op: 'shell-run', surface: 'compile', command: 'printf compile-clean',
    })
    const cleanDone = await waitDone(edit, clean.view_id)
    check(cleanDone.entry.output.diagnostic_count === 0,
          'clean compile has diagnostics')
    sr = await edit.request({
      op: 'shell-error', action: 'next', view: clean.view_id,
    })
    check(sr.ok === true && sr.status === 'no_errors',
          'clean compile no_errors mismatch: ' + JSON.stringify(sr).slice(0, 250))
  }

  // Rerun same view replaces output; interrupt running command.
  {
    Fs.writeFileSync(Path.join(work, 'run.txt'), 'one\n')
    const r = await edit.request({ op: 'shell-run', surface: 'shell', command: 'cat run.txt' })
    const first = await waitDone(edit, r.view_id)
    check(first.entry.lines.join('\n').includes('one'), 'rerun initial output missing')
    // Read-only output rejects edits; rerun replaces the transcript.
    const editOut = await edit.request({
      op: 'apply', view: r.view_id, event: [ 'command', 'set-point', 0 ],
    })
    check(editOut.ok === true,
          'rerun output set-point failed: ' + JSON.stringify(editOut).slice(0, 250))
    Fs.writeFileSync(Path.join(work, 'run.txt'), 'two\n')
    const rr = await edit.request({ op: 'shell-run', action: 'rerun', view: r.view_id })
    check(rr.ok === true && rr.view_id === r.view_id, 'rerun failed: ' + JSON.stringify(rr).slice(0, 250))
    const second = await waitDone(edit, r.view_id)
    const stext = second.entry.lines.join('\n')
    check(stext.includes('two') && !stext.includes('one') &&
          !stext.includes('EDIT') && second.entry.output.edited !== true &&
          second.entry.editable === false && second.entry.buffer &&
          second.entry.point,
          'rerun did not replace read-only output: ' + stext)
    const long = await edit.request({
      op: 'shell-run', surface: 'shell', command: 'sleep 5', timeout_ms: 5000,
    })
    const ir = await edit.request({ op: 'shell-interrupt', view: long.view_id })
    check(ir.ok === true && ir.interrupted === true,
          'shell-interrupt failed: ' + JSON.stringify(ir).slice(0, 250))
    const done = await waitDone(edit, long.view_id, 2500)
    check(done.entry.output.status === 'interrupted' &&
          done.entry.output.running === false,
          'interrupted status mismatch: ' + JSON.stringify(done.entry.output))
  }

  // Invalid/validation/bounded errors stay structured no-ops.
  {
    const empty = await edit.request({ op: 'shell-run', surface: 'shell', command: '   ' })
    check(empty.ok === false && empty.code === 'invalid_request', 'empty command accepted')
    const surface = await edit.request({ op: 'shell-run', surface: 'nope', command: 'echo x' })
    check(surface.ok === false && surface.code === 'invalid_request', 'bad surface accepted')
    const bigTimeout = await edit.request({
      op: 'shell-run', command: 'echo big-timeout', timeout_ms: 999999,
    })
    check(bigTimeout.ok === true && bigTimeout.shell.timeout_ms === 999999,
          'large timeout rejected: ' + JSON.stringify(bigTimeout))
    await waitDone(edit, bigTimeout.view_id)
    for (const badTimeout of [ 0, -1 ]) {
      const timeout = await edit.request({
        op: 'shell-run', command: 'echo x', timeout_ms: badTimeout,
      })
      check(timeout.ok === false && timeout.code === 'invalid_request',
            'bad timeout accepted: ' + badTimeout)
    }
    // Commands always use the owning buffer current directory; explicit
    // shell-run cwd overrides are refused with no mutation in the per-buffer
    // cwd model (todo 106 / aa0620d).
    const beforeCwdSeq = (await edit.request({ op: 'view' })).seq
    for (const [ label, cw ] of [
      [ 'outside', '..' ], [ 'absolute', tmp ], [ 'nul', 'bad\u0000cwd' ],
    ]) {
      const resp = await edit.request({ op: 'shell-run', command: 'pwd', cwd: cw })
      check(resp.ok === false && resp.code === 'invalid_request' &&
            resp.no_mutation === true && resp.seq === beforeCwdSeq,
            label + ' cwd override not refused no-mutation: ' +
            JSON.stringify(resp).slice(0, 250))
    }
    const longcmd = await edit.request({ op: 'shell-run', command: 'x'.repeat(5000) })
    check(longcmd.ok === false && longcmd.code === 'invalid_request', 'long command accepted')
  }

  // Secret/token non-leakage: env filtered, restore-only metadata, logs/view clean.
  {
    const r = await edit.request({
      op: 'shell-run', surface: 'shell',
      command: 'env; printf "secret-output-xyz\\n"',
    })
    check(r.ok === true, 'secret run failed')
    const done = await waitDone(edit, r.view_id)
    const outText = done.entry.lines.join('\n')
    check(!outText.includes(token), 'capability token leaked into shell output')
    check(!outText.includes(secretEnv), 'secret env leaked into shell output')
    check(outText.includes('secret-output-xyz'), 'command output missing')
    const rs = await cmd.request({ op: 'restore-save' })
    check(rs.ok === true, 'restore-save failed: ' + JSON.stringify(rs).slice(0, 250))
    const restoreText = Fs.readFileSync(restorePath, 'utf8')
    check(!restoreText.includes(token), 'capability token leaked into restore file')
    check(!restoreText.includes(secretEnv), 'secret env leaked into restore file')
    check(!restoreText.includes('secret-output-xyz'), 'output leaked into restore file')
    check(!restoreText.includes('printf') && !restoreText.includes('env;'),
          'command leaked into restore metadata')
    const rf = JSON.parse(restoreText)
    const outView = rf.views.find(v => v.kind === 'output')
    check(outView && outView.surface === 'shell' && outView.title === 'Shell',
          'restore output view metadata mismatch: ' + JSON.stringify(outView))
    check(!JSON.stringify(svcOut + svcErr).includes(token),
          'capability token leaked into service logs')
    check(!JSON.stringify(svcOut + svcErr).includes(secretEnv),
          'secret env leaked into service logs')
  }

  // Run-this-line/region/code source modes over socket (service resolves the
  // command from the focused editable buffer; cwd follows source buffer dir).
  {
    let open = await edit.request({
      op: 'open-file', base: 'workspace', path: 'runline/lines.sh', line: 1, col: 1,
    })
    check(open.ok === true, 'runline open-file failed: ' + JSON.stringify(open).slice(0, 250))
    let r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line',
    })
    check(r.ok === true && r.shell && r.shell.command === "printf 'runline-one\\n'" &&
          r.shell.cwd === 'runline',
          'runline line response mismatch: ' + JSON.stringify(r).slice(0, 300))
    check(!JSON.stringify(r).includes('"command_source"') ||
          JSON.stringify(r).includes('"kind":"output"'),
          'runline response shape unexpected')
    let done = await waitDone(edit, r.view_id)
    let text = done.entry.lines.join('\n')
    check(done.entry.title === "Shell: printf 'runline-one\\n'" &&
          done.entry.output.status === 'exited' &&
          done.entry.output.exit_code === 0 &&
          text.includes('runline-one') &&
          done.entry.kind === 'output' && done.entry.editable === false &&
          done.entry.buffer && done.entry.point,
          'runline line output mismatch: ' + JSON.stringify(done.entry).slice(0, 300))

    // Comment line runs (exit 0), whitespace is rejected no-op, error exit 7.
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/lines.sh', line: 2, col: 1 })
    r = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'line' })
    check(r.ok === true, 'runline comment run failed: ' + JSON.stringify(r).slice(0, 250))
    done = await waitDone(edit, r.view_id)
    check(done.entry.output.command === '# comment line' &&
          done.entry.output.status === 'exited' &&
          done.entry.output.exit_code === 0,
          'runline comment mismatch: ' + JSON.stringify(done.entry.output))
    const seqBefore = (await edit.request({ op: 'view' })).seq
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/lines.sh', line: 3, col: 1 })
    const seqEditable = (await edit.request({ op: 'view' })).seq
    const blank = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line',
      base_seq: seqEditable,
    })
    check(blank.ok === false && blank.code === 'invalid_request' && blank.seq === seqEditable,
          'runline whitespace line not rejected cleanly: ' + JSON.stringify(blank).slice(0, 250))
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/lines.sh', line: 4, col: 1 })
    r = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'line' })
    check(r.ok === true, 'runline error-line run failed')
    done = await waitDone(edit, r.view_id)
    check(done.entry.output.command === 'echo runline-err; exit 7' &&
          done.entry.output.status === 'exited' &&
          done.entry.output.exit_code === 7 &&
          done.entry.lines.join('\n').includes('runline-err'),
          'runline error exit mismatch: ' + JSON.stringify(done.entry.output))

    // Region line range (multiline comment/whitespace/command), mark selection.
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/lines.sh', line: 1, col: 1 })
    r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'region',
      start_line: 0, end_line: 1,
    })
    check(r.ok === true && r.shell.command === "printf 'runline-one\\n'\n# comment line",
          'runline region response mismatch: ' + JSON.stringify(r).slice(0, 300))
    done = await waitDone(edit, r.view_id)
    check(done.entry.output.status === 'exited' &&
          done.entry.output.exit_code === 0 &&
          done.entry.lines.join('\n').includes('runline-one') &&
          done.entry.title.startsWith('Shell: printf'),
          'runline region output mismatch: ' + JSON.stringify(done.entry).slice(0, 300))

    // Mark/point selection (no explicit line range) through editor commands.
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/sel.sh', line: 1, col: 1 })
    await edit.request({ op: 'apply', event: [ 'command', 'set-point', 0 ] })
    await edit.request({ op: 'apply', event: [ 'command', 'set-mark' ] })
    await edit.request({ op: 'apply', event: [ 'command', 'set-point', 17 ] })
    r = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'region' })
    check(r.ok === true && r.shell.command === "printf 'sel-ok\\n'",
          'runline mark region mismatch: ' + JSON.stringify(r).slice(0, 300))
    done = await waitDone(edit, r.view_id)
    check(done.entry.lines.join('\n').includes('sel-ok') &&
          done.entry.output.exit_code === 0,
          'runline mark region output mismatch')

    // Code at point: fenced block, inline span, plain text reject, range.
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/notes.md', line: 3, col: 1 })
    r = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'code' })
    check(r.ok === true &&
          r.shell.command === "echo code-one\n# code comment\nprintf 'code-two\\n'",
          'runline fenced code mismatch: ' + JSON.stringify(r).slice(0, 300))
    done = await waitDone(edit, r.view_id)
    check(done.entry.output.exit_code === 0 &&
          done.entry.lines.join('\n').includes('code-one') &&
          done.entry.lines.join('\n').includes('code-two'),
          'runline fenced output mismatch')
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/notes.md', line: 8, col: 10 })
    r = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'code' })
    check(r.ok === true && r.shell.command === "printf 'inline-ok\\n'",
          'runline inline code mismatch: ' + JSON.stringify(r).slice(0, 300))
    done = await waitDone(edit, r.view_id)
    check(done.entry.lines.join('\n').includes('inline-ok'), 'runline inline output mismatch')
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/notes.md', line: 7, col: 1 })
    const nocode = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'code' })
    check(nocode.ok === false && nocode.code === 'invalid_request',
          'runline plain text code not rejected: ' + JSON.stringify(nocode).slice(0, 250))
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/notes.md', line: 1, col: 1 })
    r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'code',
      start_line: 2, end_line: 4,
    })
    check(r.ok === true &&
          r.shell.command === "echo code-one\n# code comment\nprintf 'code-two\\n'",
          'runline code range mismatch: ' + JSON.stringify(r).slice(0, 300))
    await waitDone(edit, r.view_id)

    // Rerun keeps resolved command and view.
    const rr = await edit.request({
      op: 'shell-run', action: 'rerun', view: r.view_id,
    })
    check(rr.ok === true && rr.view_id === r.view_id && rr.rerun === true,
          'runline rerun failed: ' + JSON.stringify(rr).slice(0, 250))
    done = await waitDone(edit, r.view_id)
    check(done.entry.output.status === 'exited' &&
          done.entry.lines.join('\n').includes('code-one'),
          'runline rerun output mismatch')
    check((await edit.request({ op: 'view' })).seq > seqBefore, 'runline seq did not advance')

    // Role denial for source modes (read-only).
    const roLine = await ro.request({ op: 'shell-run', surface: 'shell', command_source: 'line' })
    check(roLine.ok === false && roLine.code === 'capability_denied',
          'read-only runline not denied: ' + JSON.stringify(roLine).slice(0, 250))
    const roCode = await ro.request({ op: 'shell-run', surface: 'shell', command_source: 'code' })
    check(roCode.ok === false && roCode.code === 'capability_denied',
          'read-only runline code not denied: ' + JSON.stringify(roCode).slice(0, 250))

    // Source-run secret filtering + restore metadata (buffer text is not a
    // command field; output view command/output never persisted).
    await edit.request({ op: 'open-file', base: 'workspace', path: 'runline/sec.txt', line: 1, col: 1 })
    r = await edit.request({ op: 'shell-run', surface: 'shell', command_source: 'line' })
    check(r.ok === true, 'runline secret source failed')
    done = await waitDone(edit, r.view_id)
    const secText = done.entry.lines.join('\n')
    check(secText.includes('source-secret-output'), 'runline secret output missing')
    check(!secText.includes(token) && !secText.includes(secretEnv),
          'runline source output leaked token/env secret')
    const rs2 = await cmd.request({ op: 'restore-save' })
    check(rs2.ok === true, 'runline restore-save failed')
    const restore2 = Fs.readFileSync(restorePath, 'utf8')
    check(!restore2.includes(token) && !restore2.includes(secretEnv),
          'runline restore leaked token/env secret')
    const rf2 = JSON.parse(restore2)
    const outView2 = rf2.views.find(v => v.id === r.view_id)
    check(outView2 && outView2.kind === 'output' && outView2.surface === 'shell' &&
          outView2.title === 'Shell' && outView2.output === undefined,
          'runline restore output metadata mismatch: ' + JSON.stringify(outView2))
    check(!JSON.stringify(svcOut + svcErr).includes(token) &&
          !JSON.stringify(svcOut + svcErr).includes(secretEnv),
          'runline token/env leaked into service logs')
  }

  // Windowed connection uses the same service-side source resolution while
  // returning a bounded v2 view (no full editable lines).
  {
    const win = new Client('edit', token)
    const hw = await win.hello({
      capabilities: [ 'view-window-v1', 'view-only-events' ], view_schema: 2,
    })
    check(hw.ok === true && hw.view_schema === 2,
          'runline windowed hello mismatch: ' + JSON.stringify(hw).slice(0, 250))
    let open = await win.request({
      op: 'open-file', base: 'workspace', path: 'runline/lines.sh', line: 1, col: 1,
    })
    check(open.ok === true, 'runline windowed open-file failed')
    const wr = await win.request({ op: 'shell-run', surface: 'shell', command_source: 'line' })
    check(wr.ok === true && wr.shell.command === "printf 'runline-one\\n'" &&
          wr.view && wr.view.view_schema === 2,
          'runline windowed run mismatch: ' + JSON.stringify(wr).slice(0, 300))
    const wdone = await waitDone(win, wr.view_id)
    const wlines = wdone.entry.lines ||
      (wdone.entry.window && wdone.entry.window.lines) || []
    check(wdone.entry.output.status === 'exited' &&
          wdone.entry.output.exit_code === 0 &&
          wlines.join('\n').includes('runline-one') &&
          wdone.entry.editable === false && wdone.entry.buffer &&
          wdone.entry.point && wdone.entry.window &&
          wdone.entry.buffer.text === undefined,
          'runline windowed output mismatch: ' + JSON.stringify(wdone.entry).slice(0, 400))
    win.close()
  }

  // Pane placement/reuse contract (todo 150): shell/compile/runline replace
  // the current pane without adding tabs, reuse matching idle output buffers,
  // reject matching running commands with no mutation, and keep detached
  // source/previous output views live in views/ring.
  {
    Fs.writeFileSync(Path.join(work, 'runline', 'pane.txt'), 'first\n')
    Fs.writeFileSync(Path.join(work, 'runline', 'pane.sh'),
      "cat pane.txt\nprintf 'other\\n'\n")
    Fs.writeFileSync(Path.join(work, 'runline', 'sleep.sh'), 'sleep 5\n')

    const openReplace = async (path, line = 1, col = 1) => {
      const r = await edit.request({
        op: 'open-file', base: 'workspace', path, line, col, replace: true,
      })
      check(r.ok === true, 'pane reuse open-file failed: ' + JSON.stringify(r).slice(0, 250))
      return r
    }
    const snapshotView = async () => {
      const r = await edit.request({ op: 'view' })
      if (!r.ok) fail('pane reuse view failed: ' + JSON.stringify(r).slice(0, 250))
      return r.view
    }
    const layoutShape = v => ({
      tabs: (v.layout && v.layout.tabs || []).map(t => t.id),
      active: v.layout ? v.layout.active_tab_index : -1,
      hidden: v.layout ? !!v.layout.tab_bar_hidden : false,
      activeView: v.active_view || '',
      focus: (v.layout && v.layout.focus) || '',
    })
    const entryOf = (v, id) => v.views.find(e => e.id === id) || null
    const sameLayout = (before, after, label) => {
      check(JSON.stringify(after.tabs) === JSON.stringify(before.tabs),
            label + ' tabs changed ' + JSON.stringify(before.tabs) +
            ' -> ' + JSON.stringify(after.tabs))
      check(after.active === before.active,
            label + ' active_tab_index changed ' + before.active + ' -> ' + after.active)
      check(after.hidden === before.hidden,
            label + ' tab_bar_hidden changed ' + before.hidden + ' -> ' + after.hidden)
    }

    await openReplace('runline/pane.sh', 1, 1)
    const v0 = await snapshotView()
    const baseLayout = layoutShape(v0)
    const editableId = baseLayout.focus
    const editableEntry = entryOf(v0, editableId)
    check(editableEntry && editableEntry.kind === 'editable' &&
          baseLayout.activeView === editableId,
          'pane reuse source not editable: ' + JSON.stringify(baseLayout))
    const viewsBefore = v0.views.length

    // Run This Line replaces the focused editable pane; no tab is added.
    let r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line', line: 0,
    })
    check(r.ok === true && r.view_id, 'pane reuse line run failed: ' +
          JSON.stringify(r).slice(0, 250))
    const firstOut = r.view_id
    await waitDone(edit, firstOut)
    const v1 = await snapshotView()
    const l1 = layoutShape(v1)
    sameLayout(baseLayout, l1, 'runline replace')
    check(l1.activeView === firstOut && l1.focus === firstOut,
          'runline did not focus output in place: ' + JSON.stringify(l1))
    check(v1.views.length === viewsBefore + 1,
          'runline view count ' + v1.views.length + ' want ' + (viewsBefore + 1))
    check(v1.views.some(e => e.id === editableId && e.kind === 'editable'),
          'runline dropped source editable view')
    const ring1 = v1.ring || []
    check(ring1[0] === firstOut && ring1.includes(editableId),
          'runline ring mismatch: ' + JSON.stringify(ring1.slice(0, 4)))
    let br = await edit.request({ op: 'bury' })
    check(br.ok === true && br.changed === true && br.focus === editableId,
          'bury did not return to source editable: ' + JSON.stringify(br).slice(0, 250))
    const vb = await snapshotView()
    sameLayout(baseLayout, layoutShape(vb), 'bury source')
    check(layoutShape(vb).activeView === editableId,
          'bury did not show source in same pane')

    // Same command twice while idle reuses the same output view id, clears
    // old output, updates timeout, and keeps the same tab/view count.
    Fs.writeFileSync(Path.join(work, 'runline', 'pane.txt'), 'second\n')
    r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line', line: 0,
      timeout_ms: 4321,
    })
    check(r.ok === true && r.view_id === firstOut,
          'same command did not reuse output view: ' + JSON.stringify(r).slice(0, 300))
    let done = await waitDone(edit, firstOut)
    check(done.entry.output.timeout_ms === 4321,
          'reused output timeout=' + done.entry.output.timeout_ms + ' want 4321')
    const reusedText = done.entry.lines.join('\n')
    check(reusedText.includes('second') && !reusedText.includes('first'),
          'reused output not cleared: ' + reusedText)
    const v2 = await snapshotView()
    sameLayout(baseLayout, layoutShape(v2), 'same command reuse')
    check(v2.views.length === viewsBefore + 1,
          'same command created extra view: ' + v2.views.length)

    // Different command creates its own output view but still replaces the
    // current pane in the same tab; previous output stays live in views/ring.
    br = await edit.request({ op: 'bury' })
    check(br.ok === true && br.changed === true && br.focus === editableId,
          'second bury failed: ' + JSON.stringify(br).slice(0, 250))
    r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line', line: 1,
    })
    check(r.ok === true && r.view_id && r.view_id !== firstOut,
          'different command did not create separate output: ' +
          JSON.stringify(r).slice(0, 300))
    const secondOut = r.view_id
    await waitDone(edit, secondOut)
    const v3 = await snapshotView()
    const l3 = layoutShape(v3)
    sameLayout(baseLayout, l3, 'different command')
    check(l3.activeView === secondOut && v3.views.length === viewsBefore + 2,
          'different command layout/views wrong: ' +
          JSON.stringify({ layout: l3, views: v3.views.length }))
    check(v3.views.some(e => e.id === firstOut) &&
          (v3.ring || []).includes(firstOut),
          'previous output view dropped from views/ring')

    // Compile surface: same command string as shell is a separate output
    // buffer, replaces pane without new tab, and reuses on repeat.
    r = await edit.request({
      op: 'shell-run', surface: 'compile', command: "printf 'compile-pane\\n'",
    })
    check(r.ok === true && r.view_id && r.view_id !== firstOut,
          'compile output reused shell output or failed')
    const compOut = r.view_id
    await waitDone(edit, compOut)
    let vc = await snapshotView()
    sameLayout(baseLayout, layoutShape(vc), 'compile replace')
    check(layoutShape(vc).activeView === compOut &&
          vc.views.length === viewsBefore + 3,
          'compile replace layout/views wrong: ' +
          JSON.stringify({ layout: layoutShape(vc), views: vc.views.length }))
    r = await edit.request({
      op: 'shell-run', surface: 'compile', command: "printf 'compile-pane\\n'",
    })
    check(r.ok === true && r.view_id === compOut,
          'compile same command did not reuse: ' + JSON.stringify(r).slice(0, 300))
    await waitDone(edit, compOut)
    vc = await snapshotView()
    sameLayout(baseLayout, layoutShape(vc), 'compile reuse')
    check(vc.views.length === viewsBefore + 3,
          'compile reuse created extra view: ' + vc.views.length)
    r = await edit.request({
      op: 'shell-run', surface: 'shell', command: "printf 'compile-pane\\n'",
    })
    check(r.ok === true && r.view_id && r.view_id !== compOut,
          'shell run reused compile output for same command string')
    await waitDone(edit, r.view_id)
    vc = await snapshotView()
    sameLayout(baseLayout, layoutShape(vc), 'shell vs compile surface')
    check(vc.views.length === viewsBefore + 4,
          'shell surface duplicate view count wrong: ' + vc.views.length)

    // Running matching command: structured "Command already running" yell
    // with no mutation to seq/views/tabs/focus/output.
    await openReplace('runline/sleep.sh', 1, 1)
    const vs = await snapshotView()
    const conflictLayout = layoutShape(vs)
    const conflictEditable = conflictLayout.focus
    const sleepEntry = entryOf(vs, conflictEditable)
    check(sleepEntry && sleepEntry.kind === 'editable' && conflictEditable !== '',
          'sleep source not editable')
    r = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line', line: 0,
      timeout_ms: 5000,
    })
    check(r.ok === true && r.view_id && r.shell && r.shell.running === true,
          'sleep line run did not start: ' + JSON.stringify(r).slice(0, 300))
    const sleepOut = r.view_id
    br = await edit.request({ op: 'bury' })
    check(br.ok === true && br.changed === true && br.focus === conflictEditable,
          'running bury did not return source: ' + JSON.stringify(br).slice(0, 250))
    const beforeConflict = await snapshotView()
    const seqBeforeConflict = beforeConflict.seq
    const viewsBeforeConflict = beforeConflict.views.length
    const conflict = await edit.request({
      op: 'shell-run', surface: 'shell', command_source: 'line', line: 0,
      timeout_ms: 5000,
    })
    check(conflict.ok === false && conflict.code === 'event_failed' &&
          /Command already running/.test(conflict.error || '') &&
          conflict.no_mutation === true && conflict.view_id === sleepOut &&
          conflict.status === 'running',
          'running conflict mismatch: ' + JSON.stringify(conflict).slice(0, 350))
    const afterConflict = await snapshotView()
    check(afterConflict.seq === seqBeforeConflict &&
          afterConflict.views.length === viewsBeforeConflict &&
          layoutShape(afterConflict).focus === conflictEditable,
          'running conflict mutated state: ' +
          JSON.stringify({ seq: afterConflict.seq, views: afterConflict.views.length, focus: afterConflict.focus }))
    sameLayout(conflictLayout, layoutShape(afterConflict), 'running conflict')
    const ir = await edit.request({ op: 'shell-interrupt', view: sleepOut })
    check(ir.ok === true && ir.interrupted === true,
          'conflict interrupt failed: ' + JSON.stringify(ir).slice(0, 250))
    const sdone = await waitDone(edit, sleepOut, 2500)
    check(sdone.entry.output.status === 'interrupted',
          'conflict interrupted status=' + sdone.entry.output.status)
    console.log('  shell-run pane replace/reuse/conflict assertions PASS')
  }

  // agent-cli semantic shell-run/shell-interrupt pass-through over runtime.
  {
    const cli = Path.resolve(Path.dirname(new URL(import.meta.url).pathname),
                             '..', 'agent-cli', 'agent-cli.mjs')
    const r = spawnSync(Process.execPath, [
      cli, '--runtime', runtime, '--role', 'edit', '--session', 'ses_shell_cli',
    ], {
      encoding: 'utf8',
      input: [
        JSON.stringify({ id: 's1', op: 'shell-run', surface: 'shell',
                         command: 'sleep 5' }),
        JSON.stringify({ id: 's2', op: 'shell-interrupt' }),
      ].join('\n') + '\n',
    })
    check(r.status == 0, 'agent-cli exited ' + r.status + ': ' + r.stderr)
    const sol = (r.stdout || '').trim().split('\n').map(l => JSON.parse(l))
    const s1 = sol.find(x => x.id === 's1')
    const s2 = sol.find(x => x.id === 's2')
    check(s1 && s1.ok === true && s1.shell && s1.shell.running === true,
          'agent-cli shell-run semantic mismatch: ' + JSON.stringify(s1).slice(0, 500))
    check(s2 && s2.ok === true && s2.interrupted === true,
          'agent-cli shell-interrupt semantic mismatch: ' + JSON.stringify(s2).slice(0, 500))
    const errRun = await edit.request({
      op: 'shell-run', surface: 'compile',
      command: "printf 'main.go:4:2: error: cli\\n'",
    })
    await waitDone(edit, errRun.view_id)
    const c2 = spawnSync(Process.execPath, [
      cli, '--runtime', runtime, '--role', 'edit', '--session', 'ses_shell_cli_err',
    ], {
      encoding: 'utf8',
      input: JSON.stringify({ id: 's3', op: 'shell-error', action: 'next',
                              view: errRun.view_id }) + '\n',
    })
    check(c2.status == 0, 'agent-cli shell-error exited ' + c2.status + ': ' + c2.stderr)
    const s3 = (c2.stdout || '').trim().split('\n').map(l => JSON.parse(l))
      .find(x => x.id === 's3')
    check(s3 && s3.ok === true && s3.error_nav === true &&
          s3.status === 'selected' && s3.path === 'main.go' && s3.line === 4 &&
          s3.col === 2,
          'agent-cli shell-error semantic mismatch: ' + JSON.stringify(s3).slice(0, 500))
  }

  // agent-cli semantic runline command_source pass-through over runtime.
  {
    const cli = Path.resolve(Path.dirname(new URL(import.meta.url).pathname),
                             '..', 'agent-cli', 'agent-cli.mjs')
    const r = spawnSync(Process.execPath, [
      cli, '--runtime', runtime, '--role', 'edit', '--session', 'ses_runline_cli',
    ], {
      encoding: 'utf8',
      input: [
        JSON.stringify({ id: 'o', op: 'open-file', path: Path.join(work, 'runline', 'lines.sh'),
                         line: 1, col: 1 }),
        JSON.stringify({ id: 'r', op: 'shell-run', surface: 'shell',
                         command_source: 'line' }),
      ].join('\n') + '\n',
    })
    check(r.status == 0, 'runline agent-cli exited ' + r.status + ': ' + r.stderr)
    const sol = (r.stdout || '').trim().split('\n').map(l => JSON.parse(l))
    const ropen = sol.find(x => x.id === 'o')
    const rrun = sol.find(x => x.id === 'r')
    check(ropen && ropen.ok === true, 'runline agent-cli open-file failed: ' + JSON.stringify(ropen))
    check(rrun && rrun.ok === true && rrun.shell &&
          rrun.shell.command === "printf 'runline-one\\n'",
          'runline agent-cli semantic mismatch: ' + JSON.stringify(sol) + ' err=' + r.stderr)
  }

  // Persistent interactive Shell buffer (GAP-03 shell half) over socket:
  // open/reuse, command output/cwd/exit, history, clear/interrupt/exit,
  // restart, restore non-persistence, role gating and secret non-leak.
  {
    const roSeqBefore = (await ro.request({ op: 'view' })).seq
    const roOpen = await ro.request({ op: 'shell-open' })
    check(roOpen.ok === false && roOpen.code === 'capability_denied' &&
          roOpen.seq === roSeqBefore,
          'read-only shell-open not denied: ' + JSON.stringify(roOpen).slice(0, 250))
    const roInput = await ro.request({
      op: 'shell-input', action: 'enter', input: 'echo no',
    })
    check(roInput.ok === false && roInput.code === 'capability_denied' &&
          roInput.seq === roSeqBefore,
          'read-only shell-input not denied: ' + JSON.stringify(roInput).slice(0, 250))
    const openFile = await edit.request({
      op: 'open-file', base: 'workspace', path: 'sub/a.txt',
    })
    check(openFile.ok === true, 'interactive open-file failed: ' + JSON.stringify(openFile).slice(0, 250))
    const so = await edit.request({ op: 'shell-open' })
    check(so.ok === true && so.view_id && so.reused === false && so.started === true &&
          so.shell && so.shell.interactive === true && so.shell.running === true &&
          so.shell.busy !== true && so.shell.cwd === 'sub' &&
          so.shell.status === 'running',
          'interactive shell-open mismatch: ' + JSON.stringify(so).slice(0, 400))
    const sid = so.view_id
    const reuse = await edit.request({ op: 'shell-open' })
    check(reuse.ok === true && reuse.view_id === sid && reuse.reused === true &&
          reuse.started === false && reuse.shell && reuse.shell.running === true,
          'interactive shell-open reuse mismatch: ' + JSON.stringify(reuse).slice(0, 350))
    const waitIdle = async (viewId, timeoutMs = 5000) => {
      const start = Date.now()
      for (;;) {
        const res = await edit.request({ op: 'view' })
        if (!res.ok) fail('interactive view failed: ' + JSON.stringify(res).slice(0, 250))
        const e = viewEntry(res.view, viewId)
        if (e && e.output && e.output.busy !== true && e.output.running === true)
          return { entry: e, view: res.view }
        if (Date.now() - start > timeoutMs)
          fail('timed out waiting interactive idle: ' + JSON.stringify(e && e.output))
        await wait(20)
      }
    }
    const waitStopped = async (viewId, timeoutMs = 5000) => {
      const start = Date.now()
      for (;;) {
        const res = await edit.request({ op: 'view' })
        const e = viewEntry(res.view, viewId)
        if (e && e.output && e.output.running === false)
          return { entry: e, view: res.view }
        if (Date.now() - start > timeoutMs)
          fail('timed out waiting interactive exit: ' + JSON.stringify(e && e.output))
        await wait(20)
      }
    }
    const runRes = await edit.request({
      op: 'shell-input', action: 'enter',
      input: 'pwd; printf "interactive-out\\n"',
    })
    check(runRes.ok === true && runRes.view_id === sid && runRes.submitted === true &&
          runRes.shell && runRes.shell.busy === true &&
          runRes.shell.command_exit_code === undefined,
          'interactive enter response mismatch: ' + JSON.stringify(runRes).slice(0, 350))
    const done = await waitIdle(sid)
    const dtext = done.entry.lines.join('\n')
    check(done.entry.output.status === 'running' && done.entry.output.running === true &&
          done.entry.output.busy !== true && done.entry.output.command_exit_code === 0 &&
          done.entry.output.cwd === 'sub' && dtext.includes('interactive-out') &&
          dtext.includes('sub') && dtext.endsWith('$ '),
          'interactive command output/state mismatch: ' + JSON.stringify(done.entry.output) + ' text=' + dtext)
    const histPrev = await edit.request({
      op: 'shell-input', action: 'history', direction: 'previous',
    })
    check(histPrev.ok === true && histPrev.changed === true &&
          histPrev.shell && histPrev.shell.busy !== true,
          'interactive history previous mismatch: ' + JSON.stringify(histPrev).slice(0, 300))
    const histPrevView = await edit.request({ op: 'view' })
    const hpe = viewEntry(histPrevView.view, sid)
    check(hpe && (hpe.lines || []).join('\n').includes('$ pwd; printf "interactive-out\\n"'),
          'interactive history previous text mismatch: ' +
          JSON.stringify(hpe && (hpe.lines || []).slice(-2)))
    const histNext = await edit.request({
      op: 'shell-input', action: 'history', direction: 'next',
    })
    check(histNext.ok === true && histNext.changed === true,
          'interactive history next mismatch: ' + JSON.stringify(histNext).slice(0, 300))
    const cleared = await edit.request({ op: 'shell-input', action: 'clear' })
    check(cleared.ok === true && cleared.shell && cleared.shell.output_bytes === 0 &&
          cleared.shell.truncated !== true && cleared.shell.running === true,
          'interactive clear mismatch: ' + JSON.stringify(cleared).slice(0, 300))
    const clearedView = await edit.request({ op: 'view' })
    const cle = viewEntry(clearedView.view, sid)
    check(cle && cle.lines.length === 1 && cle.lines[0] === '$ ',
          'interactive clear lines mismatch: ' + JSON.stringify(cle && cle.lines))
    const sleeper = await edit.request({
      op: 'shell-input', action: 'enter', input: 'sleep 5',
    })
    check(sleeper.ok === true && sleeper.shell && sleeper.shell.busy === true,
          'interactive sleep start mismatch: ' + JSON.stringify(sleeper).slice(0, 300))
    const busyHist = await edit.request({
      op: 'shell-input', action: 'history', direction: 'previous',
    })
    check(busyHist.ok === false && busyHist.code === 'event_failed' &&
          busyHist.no_mutation === true,
          'interactive busy history not rejected: ' + JSON.stringify(busyHist).slice(0, 300))
    const intr = await edit.request({ op: 'shell-interrupt', view: sid })
    check(intr.ok === true && intr.interrupted === true &&
          intr.shell && intr.shell.running === true,
          'interactive interrupt mismatch: ' + JSON.stringify(intr).slice(0, 300))
    const idone = await waitIdle(sid)
    check(idone.entry.output.running === true &&
          idone.entry.output.busy !== true &&
          idone.entry.output.status === 'running' &&
          idone.entry.output.command_exit_code !== 0,
          'interactive post-interrupt state mismatch: ' + JSON.stringify(idone.entry.output))
    const idleIntr = await edit.request({ op: 'shell-interrupt', view: sid })
    check(idleIntr.ok === false && idleIntr.code === 'event_failed' &&
          idleIntr.no_mutation === true,
          'interactive idle interrupt not rejected: ' + JSON.stringify(idleIntr).slice(0, 300))
    const exitRes = await edit.request({
      op: 'shell-input', action: 'enter', input: 'exit 6',
    })
    check(exitRes.ok === true, 'interactive exit submit failed: ' + JSON.stringify(exitRes).slice(0, 300))
    const exited = await waitStopped(sid)
    check(exited.entry.output.status === 'exited' &&
          exited.entry.output.running === false &&
          exited.entry.output.exit_code === 6 &&
          exited.entry.output.command_exit_code === 6 &&
          exited.entry.output.busy !== true,
          'interactive exit state mismatch: ' + JSON.stringify(exited.entry.output))
    const deadInput = await edit.request({
      op: 'shell-input', view: sid, action: 'enter', input: 'echo no',
    })
    check(deadInput.ok === false && deadInput.code === 'event_failed' &&
          deadInput.no_mutation === true && /Process has exited/.test(deadInput.error || ''),
          'interactive exited input not rejected: ' + JSON.stringify(deadInput).slice(0, 300))
    const deadType = await edit.request({
      op: 'apply', view: sid, event: [ 'type', 'x' ],
    })
    check(deadType.ok === false && deadType.code === 'event_failed' &&
          deadType.no_mutation === true,
          'interactive exited typing not rejected: ' + JSON.stringify(deadType).slice(0, 300))
    const restart = await edit.request({ op: 'shell-open' })
    check(restart.ok === true && restart.view_id === sid && restart.reused === true &&
          restart.started === true && restart.shell && restart.shell.running === true &&
          restart.shell.exit_code === undefined,
          'interactive restart mismatch: ' + JSON.stringify(restart).slice(0, 400))
    const secRes = await edit.request({
      op: 'shell-input', action: 'enter',
      input: "printf 'interactive-secret-output\\n'",
    })
    check(secRes.ok === true, 'interactive secret command failed: ' + JSON.stringify(secRes).slice(0, 300))
    const secDone = await waitIdle(sid)
    const secText = secDone.entry.lines.join('\n')
    check(secText.includes('interactive-secret-output') &&
          !secText.includes(token) && !secText.includes(secretEnv),
          'interactive secret output/token mismatch: ' + secText.slice(0, 300))
    const rsInt = await cmd.request({ op: 'restore-save' })
    check(rsInt.ok === true, 'interactive restore-save failed: ' + JSON.stringify(rsInt).slice(0, 250))
    const rInt = Fs.readFileSync(restorePath, 'utf8')
    const leakHits = ['interactive-secret-output', '$ sleep 5', 'exit 6', token, secretEnv]
      .filter(x => rInt.includes(x))
    check(leakHits.length === 0,
          'interactive restore leaked command/output/secret: ' + JSON.stringify(leakHits))
    const rfInt = JSON.parse(rInt)
    const rvInt = rfInt.views.find(v => v.id === sid)
    check(rvInt && rvInt.kind === 'output' && rvInt.surface === 'shell' &&
          rvInt.title === 'Shell' && rvInt.interactive === true &&
          rvInt.output === undefined,
          'interactive restore marker mismatch: ' + JSON.stringify(rvInt))
    const closeRes = await edit.request({ op: 'close-buffer', view: sid })
    check(closeRes.ok === true, 'interactive close-buffer failed: ' + JSON.stringify(closeRes).slice(0, 300))
    const afterClose = await edit.request({ op: 'view' })
    check(!viewEntry(afterClose.view, sid),
          'interactive view survived close-buffer close=' +
          JSON.stringify(closeRes).slice(0, 250) + ' entry=' +
          String(JSON.stringify(viewEntry(afterClose.view, sid))).slice(0, 250))
    console.log('  interactive shell open/entry/history/clear/interrupt/exit/restart/restore/role assertions PASS')
  }

  // Quit via command role cleans up.
  {
    const q = await cmd.request({ op: 'quit' })
    check(q.ok === true && q.quitting === true, 'quit failed')
  }
  ro.close()
  edit.close()
  cmd.close()
  await new Promise(resolve => {
    const t = setTimeout(() => { svc.kill('SIGTERM'); resolve() }, 1000)
    svc.once('exit', () => { clearTimeout(t); resolve() })
  })
} catch (err) {
  try { svc.kill('SIGTERM') } catch {}
  fail(err && err.stack ? err.stack : String(err))
}

if (fails > 0) {
  console.error('shell-check: ' + fails + ' failure(s)')
  Process.exit(1)
}
console.log('shell-check: PASS native shell/compile runner, roles, caps, timeout, restore, secrets')
