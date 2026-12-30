#!/usr/bin/env bash
# Deterministic check for trich-session: runtime/socket/token safety, status,
# restore-save (+ alias), layout change second save, restart restore reload,
# quit cleanup, direct socket/token-env mode, restore errors, token non-leak.
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
CLI="$HERE/trich-session"
MJS="$HERE/trich-session.mjs"
AGENT_CLI="$HERE/../agent-cli/agent-cli.mjs"
WRAPPER="$HERE/trich-service-test-shim.sh"
export TRICH_TEST_REAL_SERVICE="$HERE/../logic-go/trich-service"
BUILT="$HERE/../logic-go/.build/trich-service"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP=$(mktemp -d "$BASE_TMP/trich-session-check.XXXXXX")
cleanup() {
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

[ -x "$CLI" ] || { echo "check: FAIL missing executable $CLI" >&2; exit 1; }
[ -f "$MJS" ] || { echo "check: FAIL missing $MJS" >&2; exit 1; }
sh -n "$CLI" || { echo "check: FAIL wrapper shell syntax" >&2; exit 1; }
node --check "$MJS" || { echo "check: FAIL reference mjs syntax" >&2; exit 1; }
if grep -Eq 'exec[[:space:]]+node|node[[:space:]].*trich-session\.mjs' "$CLI"; then
  echo "check: FAIL trich-session wrapper still invokes node" >&2
  exit 1
fi
"$CLI" --help >/dev/null || {
  echo "check: FAIL trich-session --help failed (Go binary build)" >&2
  exit 1
}
[ -x "$HERE/../logic-go/.build/trich-session" ] || {
  echo "check: FAIL trich-session wrapper did not build/exec Go binary" >&2
  exit 1
}
[ -f "$AGENT_CLI" ] || { echo "check: FAIL missing $AGENT_CLI" >&2; exit 1; }
[ -x "$WRAPPER" ] || { echo "check: FAIL missing $WRAPPER" >&2; exit 1; }
"$WRAPPER" --version >/dev/null || {
  echo "check: FAIL service binary unavailable (build trich)" >&2
  exit 1
}
[ -x "$BUILT" ] || { echo "check: FAIL missing $BUILT" >&2; exit 1; }

cat > "$TMP/check.mjs" <<'EOF'
import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'

const cli = Process.env.TRICH_SESSION_CLI
const agentCli = Process.env.TRICH_SESSION_AGENT_CLI
const serviceBin = Process.env.TRICH_SESSION_SERVICE_BIN
const tmp = Process.env.TRICH_SESSION_TMP
const secrets = new Set()
const outputs = []
const procs = []

function sanitize(value) {
  let text = String(value)

  for (const s of secrets) {
    if (typeof s == 'string' && s.length > 0)
      text = text.split(s).join('[redacted]')
  }
  return text
}

function check(cond, msg) {
  if (!cond)
    throw new Error(sanitize(msg))
}

function pass(msg) {
  console.log('trich-session-check: PASS ' + msg)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function runCli(args, opts = {}) {
  const env = { ...Process.env }

  for (const [ k, v ] of Object.entries(opts.env || {})) {
    if (v === undefined)
      delete env[ k ]
    else
      env[ k ] = v
  }
  const r = spawnSync(cli, args, {
    encoding: 'utf8',
    env,
    timeout: opts.timeout || 15000,
  })

  if (r.error)
    throw new Error('trich-session spawn failed: ' + r.error.message)
  const res = {
    status: r.status,
    signal: r.signal,
    stdout: r.stdout || '',
    stderr: r.stderr || '',
  }

  outputs.push({
    label: 'trich-session ' + args.join(' '),
    stdout: res.stdout,
    stderr: res.stderr,
  })
  return res
}

function expectStatus(r, want, label) {
  check(r.status === want, label + ': exit want ' + want + ' got ' + r.status +
        ' signal=' + r.signal + ' stdout=' + r.stdout.slice(0, 400) +
        ' stderr=' + r.stderr.slice(0, 400))
}

function parseJson(r, label) {
  const text = r.stdout.trim()

  try {
    return JSON.parse(text)
  }
  catch {
    throw new Error(label + ': stdout is not JSON: ' + text.slice(0, 400) +
                    ' stderr=' + r.stderr.slice(0, 400))
  }
}

function combined(r) {
  return r.stdout + '\n' + r.stderr
}

class Service {
  constructor(name, args, cwd) {
    this.name = name
    this.args = args
    this.out = ''
    this.err = ''
    this.exited = null
    const proc = spawn(serviceBin, args, { cwd, stdio: [ 'ignore', 'pipe', 'pipe' ] })

    this.proc = proc
    procs.push(this)
    proc.stdout.setEncoding('utf8')
    proc.stderr.setEncoding('utf8')
    proc.stdout.on('data', chunk => { this.out += chunk })
    proc.stderr.on('data', chunk => { this.err += chunk })
    this.exitPromise = new Promise(resolve => {
      proc.on('close', (code, signal) => {
        if (this.exited == null) {
          this.exited = { code, signal }
          resolve(this.exited)
        }
      })
      proc.on('error', err => {
        this.err += 'spawn error: ' + err.message
        if (this.exited == null) {
          this.exited = { code: null, signal: 'SPAWN_ERROR' }
          resolve(this.exited)
        }
      })
    })
  }

  kill() {
    if (this.exited == null) {
      try {
        this.proc.kill('SIGKILL')
      }
      catch {
      }
    }
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exited != null)
      return this.exited
    const timer = setTimeout(() => this.kill(), timeoutMs)
    const r = await this.exitPromise

    clearTimeout(timer)
    return r
  }
}

async function waitReady(ctx) {
  const deadline = Date.now() + 5000

  for (;;) {
    if (ctx.svc.exited != null) {
      throw new Error('service ' + ctx.svc.name + ' exited before ready: ' +
                      JSON.stringify(ctx.svc.exited) + ' stderr=' +
                      ctx.svc.err.slice(0, 500))
    }
    if (Fs.existsSync(ctx.socket) && Fs.existsSync(ctx.tokenPath) &&
        ctx.svc.err.includes('trich-slice: info'))
      return
    if (Date.now() >= deadline) {
      throw new Error('timed out waiting for service ' + ctx.svc.name +
                      ' stderr=' + ctx.svc.err.slice(0, 500))
    }
    await sleep(10)
  }
}

async function startService(name, runtime, work, opts = {}) {
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--context-id', opts.contextId || 'ctx-trich-session',
    '--role', 'command',
    '--subscribe-queue', '4',
    '--response-queue', '64',
    '--dir-watch-interval', '0',
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const svc = new Service(name, args, work)
  const ctx = {
    svc,
    runtime,
    work,
    contextId: opts.contextId || 'ctx-trich-session',
    socket: Path.join(runtime, 'context.sock'),
    tokenPath: Path.join(runtime, 'token'),
    restoreFile: opts.restoreFile || null,
    token: null,
  }

  await waitReady(ctx)
  ctx.token = Fs.readFileSync(ctx.tokenPath, 'utf8').trim()
  secrets.add(ctx.token)
  return ctx
}

function runAgent(runtime, script, label) {
  const input = script.map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = spawnSync(Process.execPath,
                      [ agentCli, '--runtime', runtime, '--role', 'edit' ],
                      { input, encoding: 'utf8', timeout: 15000 })

  if (r.error)
    throw new Error('agent-cli spawn failed: ' + r.error.message)
  outputs.push({
    label: label || 'agent-cli',
    stdout: r.stdout || '',
    stderr: r.stderr || '',
  })
  check(r.status === 0, (label || 'agent-cli') + ': exit want 0 got ' +
        r.status + ' stdout=' + (r.stdout || '').slice(0, 500) +
        ' stderr=' + (r.stderr || '').slice(0, 300))
  check((r.stderr || '') === '', (label || 'agent-cli') +
        ': unexpected stderr: ' + (r.stderr || '').slice(0, 300))
  const lines = (r.stdout || '').trim().split('\n')
    .filter(line => line !== '')
    .map(line => JSON.parse(line))

  for (let i = 0; i < lines.length; i++)
    check(lines[ i ].ok === true, (label || 'agent-cli') + ': command ' + i +
          ' failed: ' + JSON.stringify(lines[ i ]).slice(0, 300))
  return lines
}

function layoutShape(node) {
  if (node == null)
    return null
  if (node.kind == 'pane') {
    return {
      kind: 'pane',
      id: node.id,
      tabs: (node.tabs || []).map(t => ({ view: t.view, kind: t.kind })),
      active_tab: node.active_tab,
      scroll: node.scroll || null,
    }
  }
  return {
    kind: node.kind,
    orientation: node.orientation,
    children: (node.children || []).map(layoutShape),
  }
}

function viewSummary(view) {
  return {
    layout: layoutShape(view.layout.root),
    active_pane: view.layout.active_pane,
    focus: view.layout.focus,
    views: view.views.map(v => ({
      id: v.id,
      kind: v.kind,
      buffer: v.buffer ? v.buffer.name : null,
    })).sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)),
  }
}

function findEditable(view, name) {
  return view.views.find(v => v.kind == 'editable' && v.buffer &&
                              v.buffer.name == name)
}

function assertRestoreFile(path, res, expectedContextId) {
  const st = Fs.lstatSync(path)

  check(st.isFile() && st.isSymbolicLink() === false,
        'restore path is not a regular file')
  check(st.uid === Process.geteuid(), 'restore file not owned by current user')
  check((st.mode & 0o777) === 0o600,
        'restore file mode want 0600 got ' +
        (st.mode & 0o777).toString(8))
  const buf = Fs.readFileSync(path)

  check(buf.length === res.bytes, 'restore bytes response mismatch: want ' +
        res.bytes + ' got ' + buf.length)
  const text = buf.toString('utf8')

  for (const s of secrets)
    check(text.includes(s) === false, 'token sentinel leaked into restore file')
  const obj = JSON.parse(text)

  check(obj.schema === 'trich-restore' && obj.version === 1,
        'restore schema/version mismatch')
  check(obj.context_id === expectedContextId,
        'restore context_id mismatch: ' + obj.context_id)
  check(Array.isArray(obj.buffers) && obj.buffers.length === res.buffers,
        'restore buffers count mismatch: response=' + res.buffers +
        ' file=' + (obj.buffers || []).length)
  check(Array.isArray(obj.views) && obj.views.length === res.views,
        'restore views count mismatch: response=' + res.views +
        ' file=' + (obj.views || []).length)
  check(obj.layout && obj.layout.root && typeof obj.layout.focus == 'string',
        'restore layout/focus missing')
  return { buf, obj, text }
}

async function expectQuitCleanup(ctx, r, label, human = false) {
  if (human == false) {
    const j = parseJson(r, label)

    check(j.ok === true && j.lifecycle === 'quitting' && j.quitting === true,
          label + ' response mismatch: ' + JSON.stringify(j))
  }
  check(Fs.existsSync(ctx.socket) === false,
        label + ': socket still exists after quit')
  check(Fs.existsSync(ctx.tokenPath) === false,
        label + ': token still exists after quit')
  const exit = await ctx.svc.waitExit(5000)

  check(exit.code === 0, label + ': service exit want 0 got ' +
        JSON.stringify(exit) + ' stderr=' + ctx.svc.err.slice(0, 400))
}

async function main() {
  // Help / usage.
  let r = runCli([ '--help' ])

  expectStatus(r, 0, '--help')
  check(r.stderr === '', '--help wrote stderr')
  check(r.stdout.includes('usage: trich-session') &&
        r.stdout.includes('--runtime') && r.stdout.includes('save-restore') &&
        r.stdout.includes('quit'), '--help missing usage fields')
  check(r.stdout.length < 4000, '--help is not concise (' +
        r.stdout.length + ' bytes)')
  r = runCli([])
  expectStatus(r, 2, 'missing command')
  check(r.stderr.includes('missing command'), 'missing command error')
  r = runCli([ '--bogus' ])
  expectStatus(r, 2, 'unknown option')
  r = runCli([ '--timeout', '0', 'status' ])
  expectStatus(r, 2, 'bad timeout')
  r = runCli([ '--runtime', tmp, '--socket', Path.join(tmp, 'x'), '--json', 'status' ])
  expectStatus(r, 2, 'conflicting runtime/socket')
  r = runCli([ '--socket', Path.join(tmp, 'x'), '--json', 'status' ])
  expectStatus(r, 2, 'missing token source')
  pass('help and usage/exit-2 validation')

  // Wrapper must exec the Go binary, never spawn Node or the reference mjs.
  const fakeNodeDir = Path.join(tmp, 'fake-node-bin')
  const nodeMarker = Path.join(tmp, 'node-was-spawned')

  Fs.mkdirSync(fakeNodeDir, { recursive: true })
  const fakeNode = Path.join(fakeNodeDir, 'node')

  Fs.writeFileSync(fakeNode,
                   '#!/bin/sh\nprintf \'spawned\\n\' > "$NODE_MARKER"\nexit 99\n',
                   { mode: 0o755 })
  Fs.chmodSync(fakeNode, 0o755)
  r = runCli([ '--help' ], {
    env: {
      PATH: fakeNodeDir + Path.delimiter + (Process.env.PATH || ''),
      NODE_MARKER: nodeMarker,
    },
  })
  expectStatus(r, 0, '--help without node')
  check(r.stderr === '', '--help without node wrote stderr')
  check(Fs.existsSync(nodeMarker) === false,
        'trich-session wrapper spawned Node instead of Go CLI')
  pass('Go CLI wrapper execs .build/trich-session without Node')

  const work = Path.join(tmp, 'work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'b.txt'), 'base-b\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'c.txt'), 'base-c\n', 'utf8')

  // Main runtime fixture service.
  const runtime = Path.join(tmp, 'runtime')
  const restorePath = Path.join(runtime, 'restore.json')
  const ctx = await startService('main', runtime, work, {
    restoreFile: restorePath,
  })

  check((Fs.statSync(runtime).mode & 0o777) === 0o700, 'runtime mode want 0700')
  check((Fs.statSync(ctx.socket).mode & 0o777) === 0o600, 'socket mode want 0600')
  check((Fs.statSync(ctx.tokenPath).mode & 0o777) === 0o600, 'token mode want 0600')

  // Drive open/split/edit via agent-cli.
  runAgent(runtime, [
    { op: 'hello' },
    { op: 'open', path: 'a.txt' },
    { op: 'key', keys: 'A->' },
    { op: 'type', text: 'beta\n' },
    { op: 'save' },
    { op: 'open-file', path: 'b.txt', open_in: 'split', orientation: 'vertical' },
    { op: 'type', text: 'gamma\n' },
  ], 'agent-cli initial open/split/edit')
  check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\n',
        'workspace save via agent-cli mismatch')

  // status --json and human.
  r = runCli([ '--runtime', runtime, '--json', 'status' ])
  expectStatus(r, 0, 'status --json')
  check(r.stderr === '', 'status --json wrote stderr')
  let st = parseJson(r, 'status --json')

  check(st.ok === true && st.lifecycle === 'running', 'status lifecycle: ' +
        JSON.stringify(st))
  check(st.context_id === 'ctx-trich-session', 'status context_id: ' + st.context_id)
  check(st.role === 'command', 'status role: ' + st.role)
  check(Number.isInteger(st.subscribers) && st.subscribers >= 0,
        'status subscribers: ' + JSON.stringify(st.subscribers))
  check(st.restore_file === restorePath, 'status restore_file: ' + st.restore_file)
  check(st.restore_loaded === false, 'status restore_loaded want false got ' +
        JSON.stringify(st.restore_loaded))
  check(Array.isArray(st.reattach_pending), 'status reattach_pending missing')
  r = runCli([ '--runtime', runtime, 'status' ])
  expectStatus(r, 0, 'status human')
  check(r.stderr === '', 'status human wrote stderr')
  check(r.stdout.includes('context_id: ctx-trich-session') &&
        r.stdout.includes('role: command') &&
        r.stdout.includes('subscribers: ') &&
        r.stdout.includes('restore_file: ' + restorePath) &&
        r.stdout.includes('restore_loaded: false'), 'status human fields')
  pass('status reports context/role/subscribers/restore info (json+human)')

  // First save, valid 0600 restore.
  r = runCli([ '--runtime', runtime, '--json', 'save' ])
  expectStatus(r, 0, 'first save --json')
  check(r.stderr === '', 'first save wrote stderr')
  const save1 = parseJson(r, 'first save --json')

  check(save1.ok === true && save1.restore_file === restorePath &&
        Number.isInteger(save1.bytes) && save1.bytes > 0 &&
        Number.isInteger(save1.buffers) && save1.buffers >= 2 &&
        Number.isInteger(save1.views) && save1.views >= 2 &&
        'focus' in save1 && (save1.focus === null || typeof save1.focus == 'string'),
        'first save fields mismatch: ' + JSON.stringify(save1))
  const restored1 = assertRestoreFile(restorePath, save1, 'ctx-trich-session')

  check(restored1.obj.layout.root.kind === 'split' &&
        restored1.obj.layout.root.children.length === 2,
        'first restore layout not split: ' + JSON.stringify(restored1.obj.layout))
  check(restored1.obj.buffers.some(b => b.name == 'a.txt' &&
        typeof b.text == 'string' && b.text.includes('beta')) &&
        restored1.obj.buffers.some(b => b.name == 'b.txt' &&
        typeof b.text == 'string' && b.text.includes('gamma')),
        'first restore missing edited buffer contents')
  pass('save writes valid 0600 restore with stable fields')

  // Layout change, second save (options after command), updates restore.
  runAgent(runtime, [
    { op: 'hello' },
    { op: 'open-file', path: 'c.txt', open_in: 'split', orientation: 'horizontal' },
    { op: 'focus', path: 'a.txt' },
  ], 'agent-cli layout change')
  r = runCli([ '--runtime', runtime, 'save', '--json' ])
  expectStatus(r, 0, 'second save post-command --json')
  check(r.stderr === '', 'second save wrote stderr')
  const save2 = parseJson(r, 'second save')

  check(save2.ok === true && save2.restore_file === restorePath &&
        Number.isInteger(save2.bytes) && save2.bytes > 0 &&
        save2.buffers > save1.buffers && save2.views > save1.views,
        'second save did not reflect layout change: ' + JSON.stringify(save2) +
        ' first=' + JSON.stringify(save1))
  const restored2 = assertRestoreFile(restorePath, save2, 'ctx-trich-session')

  check(Buffer.compare(restored1.buf, restored2.buf) !== 0,
        'second restore file did not update')
  check(restored2.obj.views.length === save2.views &&
        restored2.obj.layout.root.kind === 'split' &&
        restored2.obj.layout.root.children.length >= 2,
        'second restore layout/views mismatch')
  pass('second save updates restore after layout change (post-command --json)')

  // Human output and save-restore alias.
  r = runCli([ '--runtime', runtime, 'save-restore' ])
  expectStatus(r, 0, 'save-restore human')
  check(r.stderr === '', 'save-restore wrote stderr')
  for (const field of [ 'ok: true', 'restore_file: ' + restorePath,
                        'bytes: ', 'buffers: ', 'views: ', 'focus: ' ]) {
    check(r.stdout.includes(field), 'save-restore human missing ' + field +
          ': ' + r.stdout.slice(0, 300))
  }
  pass('save-restore alias and human stable fields')

  const beforeQuitLines = runAgent(runtime, [
    { op: 'hello' },
    { op: 'view' },
  ], 'agent-cli pre-quit view')
  const savedView = beforeQuitLines[ 1 ].view
  const savedSummary = viewSummary(savedView)

  check(savedSummary.views.length >= 3 &&
        savedSummary.layout.kind === 'split', 'pre-quit layout unexpected')

  // Quit #1: stop service, wait cleanup of socket/token; restore stays.
  r = runCli([ '--runtime', runtime, '--json', 'quit' ])
  expectStatus(r, 0, 'first quit --json')
  await expectQuitCleanup(ctx, r, 'first quit')
  check(Fs.existsSync(restorePath), 'restore file removed by quit')
  check(Fs.existsSync(runtime), 'runtime directory removed by quit')
  pass('quit stops service and cleans socket+token (runtime mode)')

  // Restart with same restore reloads layout/buffers.
  const ctx2 = await startService('restart', runtime, work, {
    restoreFile: restorePath,
  })
  r = runCli([ '--runtime', runtime, '--json', 'status' ])
  expectStatus(r, 0, 'restart status --json')
  st = parseJson(r, 'restart status')
  check(st.ok === true && st.restore_file === restorePath &&
        st.restore_loaded === true, 'restart status restore_loaded: ' +
        JSON.stringify(st))
  const restoredLines = runAgent(runtime, [
    { op: 'hello' },
    { op: 'view' },
  ], 'agent-cli restored view')
  const restoredView = restoredLines[ 1 ].view
  const restoredSummary = viewSummary(restoredView)

  check(JSON.stringify(restoredSummary) === JSON.stringify(savedSummary),
        'restored layout/views mismatch:\nsaved=' +
        JSON.stringify(savedSummary) + '\nrestored=' +
        JSON.stringify(restoredSummary))
  const restoredA = findEditable(restoredView, 'a.txt')

  check(restoredA && restoredA.buffer.text.includes('beta'),
        'restored a.txt content missing')
  pass('restart with same restore reloads layout/views/buffers')

  // Quit #2 human output.
  r = runCli([ '--runtime', runtime, 'quit' ])
  expectStatus(r, 0, 'second quit human')
  check(r.stderr === '', 'second quit wrote stderr')
  check(r.stdout.includes('ok: true') &&
        r.stdout.includes('lifecycle: quitting') &&
        r.stdout.includes('quitting: true'), 'second quit human fields')
  await expectQuitCleanup(ctx2, r, 'second quit', true)
  pass('quit human output and cleanup on restored service')

  // Direct socket/token-env mode + token refusals with live service.
  const directRuntime = Path.join(tmp, 'direct-runtime')
  const directRestore = Path.join(directRuntime, 'restore.json')
  const direct = await startService('direct', directRuntime, work, {
    contextId: 'ctx-direct',
    restoreFile: directRestore,
  })
  const envName = 'TRICH_SESSION_CHECK_TOKEN'

  // Wrong token file content -> auth_failed exit 2, service alive.
  const wrongTokenPath = Path.join(tmp, 'wrong.token')
  const wrongTokenText = 'wrong-token-sentinel-' + Process.pid + '-do-not-leak'

  secrets.add(wrongTokenText)
  Fs.writeFileSync(wrongTokenPath, wrongTokenText + '\n', { mode: 0o600 })
  Fs.chmodSync(wrongTokenPath, 0o600)
  r = runCli([ '--socket', direct.socket, '--token-file', wrongTokenPath,
               '--json', 'status' ])
  expectStatus(r, 2, 'wrong token')
  let errJson = parseJson(r, 'wrong token')

  check(errJson.ok === false && errJson.code === 'auth_failed',
        'wrong token code: ' + JSON.stringify(errJson))
  check(combined(r).includes('auth_failed'), 'wrong token error text')
  check(direct.svc.exited == null, 'service died after wrong token')

  // Symlink token file -> refused exit 2, service alive.
  const symlinkToken = Path.join(tmp, 'token.symlink')

  Fs.symlinkSync(direct.tokenPath, symlinkToken)
  r = runCli([ '--socket', direct.socket, '--token-file', symlinkToken,
               '--json', 'status' ])
  expectStatus(r, 2, 'symlink token')
  check(combined(r).includes('symlink'), 'symlink token error text: ' +
        combined(r).slice(0, 300))
  check(direct.svc.exited == null, 'service died after symlink token refusal')

  // World/group-readable runtime token -> refused exit 2, service alive.
  Fs.chmodSync(direct.tokenPath, 0o644)
  try {
    r = runCli([ '--runtime', directRuntime, '--json', 'status' ])
    expectStatus(r, 2, 'world-readable token')
    check(combined(r).includes('permissions') &&
          combined(r).includes('0600'), 'world-readable token error text: ' +
          combined(r).slice(0, 300))
    check(direct.svc.exited == null,
          'service died after world-readable token refusal')
  }
  finally {
    Fs.chmodSync(direct.tokenPath, 0o600)
  }

  // Runtime symlink and non-socket refusals leave service alive.
  const linkRuntime = Path.join(tmp, 'runtime-link')

  Fs.symlinkSync(directRuntime, linkRuntime)
  r = runCli([ '--runtime', linkRuntime, '--json', 'status' ])
  expectStatus(r, 2, 'symlink runtime')
  check(combined(r).includes('symlink'), 'symlink runtime error text')
  check(direct.svc.exited == null, 'service died after symlink runtime refusal')

  const badRuntime = Path.join(tmp, 'bad-runtime')

  Fs.mkdirSync(badRuntime, { mode: 0o700 })
  Fs.writeFileSync(Path.join(badRuntime, 'context.sock'), 'not a socket\n', 'utf8')
  Fs.writeFileSync(Path.join(badRuntime, 'token'), 'not-a-real-token\n',
                   { mode: 0o600 })
  r = runCli([ '--runtime', badRuntime, '--json', 'status' ])
  expectStatus(r, 2, 'non-socket socket')
  check(combined(r).includes('not a Unix socket'),
        'non-socket socket error text')
  check(direct.svc.exited == null, 'service died after non-socket refusal')

  // Token env unset -> exit 2, service alive.
  r = runCli([ '--socket', direct.socket, '--token-env', 'TRICH_SESSION_CHECK_MISSING',
               '--json', 'status' ], {
    env: { TRICH_SESSION_CHECK_MISSING: undefined },
  })
  expectStatus(r, 2, 'unset token env')
  check(combined(r).includes('unset or empty'), 'unset token env error text')
  check(direct.svc.exited == null, 'service died after unset token env refusal')
  pass('wrong/symlink/world-readable token and runtime refusals leave service alive')

  // Direct socket + token-env: status/save/quit.
  runAgent(directRuntime, [
    { op: 'hello' },
    { op: 'open', path: 'a.txt' },
    { op: 'key', keys: 'A->' },
    { op: 'type', text: 'direct\n' },
    { op: 'save' },
  ], 'agent-cli direct edit')
  r = runCli([ '--socket', direct.socket, '--token-env', envName,
               '--json', 'status' ], { env: { [ envName ]: direct.token } })
  expectStatus(r, 0, 'direct token-env status')
  st = parseJson(r, 'direct token-env status')
  check(st.ok === true && st.context_id === 'ctx-direct' &&
        st.role === 'command' && st.restore_file === directRestore &&
        st.restore_loaded === false, 'direct status mismatch: ' +
        JSON.stringify(st))
  r = runCli([ '--socket', direct.socket, '--token-env', envName,
               '--json', 'save' ], { env: { [ envName ]: direct.token } })
  expectStatus(r, 0, 'direct token-env save')
  const directSave = parseJson(r, 'direct token-env save')

  check(directSave.ok === true && directSave.restore_file === directRestore &&
        directSave.bytes > 0 && directSave.buffers >= 1 &&
        directSave.views >= 1, 'direct save mismatch: ' +
        JSON.stringify(directSave))
  assertRestoreFile(directRestore, directSave, 'ctx-direct')
  r = runCli([ '--socket', direct.socket, '--token-file', direct.tokenPath,
               '--json', 'status' ])
  expectStatus(r, 0, 'direct token-file status')
  st = parseJson(r, 'direct token-file status')
  check(st.ok === true && st.context_id === 'ctx-direct',
        'direct token-file status mismatch')
  r = runCli([ '--socket', direct.socket, '--token-env', envName,
               '--json', 'quit' ], { env: { [ envName ]: direct.token } })
  expectStatus(r, 0, 'direct token-env quit')
  await expectQuitCleanup(direct, r, 'direct quit')
  pass('direct socket/token-env mode status/save/quit (and token-file)')

  // restore_unconfigured error.
  const noRestoreRuntime = Path.join(tmp, 'norestore-runtime')
  const noRestore = await startService('norestore', noRestoreRuntime, work, {
    contextId: 'ctx-norestore',
  })

  r = runCli([ '--runtime', noRestoreRuntime, '--json', 'save' ])
  expectStatus(r, 3, 'restore_unconfigured')
  errJson = parseJson(r, 'restore_unconfigured')
  check(errJson.ok === false && errJson.code === 'restore_unconfigured',
        'restore_unconfigured code: ' + JSON.stringify(errJson))
  check(combined(r).includes('restore_unconfigured'),
        'restore_unconfigured error text')
  check(noRestore.svc.exited == null, 'service died after restore_unconfigured')
  r = runCli([ '--runtime', noRestoreRuntime, '--json', 'quit' ])
  expectStatus(r, 0, 'norestore quit')
  await expectQuitCleanup(noRestore, r, 'norestore quit')
  pass('restore_unconfigured reports clear code exit 3')

  // restore_write_failed error (unwritable restore path).
  const writeFailRuntime = Path.join(tmp, 'writefail-runtime')
  const badRestorePath = '/proc/trich-session-check-' + Process.pid + '.json'
  const writeFail = await startService('writefail', writeFailRuntime, work, {
    contextId: 'ctx-writefail',
    restoreFile: badRestorePath,
  })

  r = runCli([ '--runtime', writeFailRuntime, '--json', 'save' ])
  expectStatus(r, 3, 'restore_write_failed')
  errJson = parseJson(r, 'restore_write_failed')
  check(errJson.ok === false && errJson.code === 'restore_write_failed',
        'restore_write_failed code: ' + JSON.stringify(errJson))
  check(combined(r).includes('restore_write_failed'),
        'restore_write_failed error text')
  check(writeFail.svc.exited == null, 'service died after restore_write_failed')
  check(Fs.existsSync(badRestorePath) === false,
        'unwritable restore path unexpectedly created')
  r = runCli([ '--runtime', writeFailRuntime, '--json', 'quit' ])
  expectStatus(r, 0, 'writefail quit')
  await expectQuitCleanup(writeFail, r, 'writefail quit')
  pass('restore_write_failed reports clear code exit 3')

  // Transport timeout (fixture socket that never responds) -> exit 5.
  const hangRuntime = Path.join(tmp, 'hang-runtime')
  const hangSocket = Path.join(hangRuntime, 'context.sock')
  const hangToken = Path.join(hangRuntime, 'token')
  const hangTokenText = 'hang-token-sentinel-' + Process.pid + '-do-not-leak'

  secrets.add(hangTokenText)
  Fs.mkdirSync(hangRuntime, { mode: 0o700 })
  Fs.writeFileSync(hangToken, hangTokenText + '\n', { mode: 0o600 })
  Fs.chmodSync(hangToken, 0o600)
  const hangServer = Net.createServer(sock => {
    sock.on('error', () => {})
    sock.on('data', () => {})
  })

  await new Promise((resolve, reject) => {
    hangServer.once('error', reject)
    hangServer.listen(hangSocket, () => resolve())
  })
  Fs.chmodSync(hangSocket, 0o600)
  try {
    r = runCli([ '--runtime', hangRuntime, '--timeout', '150',
                 '--json', 'status' ])
    expectStatus(r, 5, 'transport timeout')
    check(combined(r).includes('timeout'),
          'transport timeout error text: ' + combined(r).slice(0, 300))
  }
  finally {
    await new Promise(resolve => hangServer.close(() => resolve()))
  }
  pass('transport timeout exits 5')

  // Token sentinel absent from all output/logs/files under test.
  for (const entry of outputs) {
    for (const s of secrets) {
      check(entry.stdout.includes(s) === false,
            'token sentinel leaked in stdout of ' + entry.label)
      check(entry.stderr.includes(s) === false,
            'token sentinel leaked in stderr of ' + entry.label)
    }
  }
  for (const svc of procs) {
    for (const s of secrets) {
      check(svc.out.includes(s) === false,
            'token sentinel leaked in service stdout ' + svc.name)
      check(svc.err.includes(s) === false,
            'token sentinel leaked in service stderr ' + svc.name)
    }
    check(svc.exited != null, 'service still running at end: ' + svc.name)
  }
  const logFiles = []

  function walkLogs(dir) {
    let names

    try {
      names = Fs.readdirSync(dir)
    }
    catch {
      return
    }
    for (const name of names) {
      const p = Path.join(dir, name)

      let st

      try {
        st = Fs.lstatSync(p)
      }
      catch {
        continue
      }
      if (st.isSymbolicLink())
        continue
      if (st.isDirectory())
        walkLogs(p)
      else if (st.isFile() && (name.endsWith('.log') || name == 'service.log'))
        logFiles.push(p)
    }
  }
  walkLogs(tmp)
  for (const path of logFiles) {
    const text = Fs.readFileSync(path, 'utf8')

    for (const s of secrets)
      check(text.includes(s) === false, 'token sentinel leaked in log ' + path)
  }
  pass('token sentinels absent from all CLI output/service logs/restore files')
  console.log('trich-session-check: ALL PASS')
}

try {
  await main()
}
catch (err) {
  console.error('trich-session-check: FAIL ' + sanitize(err && err.stack || err))
  Process.exitCode = 1
}
finally {
  for (const svc of procs) {
    if (svc.exited == null) {
      svc.kill()
      await svc.waitExit(2000)
    }
  }
}
EOF

TRICH_SESSION_CLI="$CLI" \
TRICH_SESSION_MJS="$MJS" \
TRICH_SESSION_AGENT_CLI="$AGENT_CLI" \
TRICH_SESSION_SERVICE_BIN="$BUILT" \
TRICH_SESSION_TMP="$TMP" \
  node "$TMP/check.mjs"
