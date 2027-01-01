#!/usr/bin/env bash
# Headless monitor-trich durability check (todo 061 / PROCESSES.md §8.5).
#
# Scenario: editor A (no top) and monitor B (a normal profile/context with the
# built-in top tab open on a deterministic fixture procfs). Stopping/restarting
# A's host and service must leave B's service pid, socket, tokens, sampler and
# view revisions untouched; closing/reopening B's window must reattach to the
# same service; saving restore and restarting B's service must reopen the top
# tab with sort/filter/cursor/scroll config and resample immediately (and fail
# structured when /proc is unavailable/stale). Stopping B itself ends top, just
# like killing terminal top; surviving other trichs is the requirement.
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -- "$HERE/.." && pwd)
WRAPPER="$HERE/trich-service-test-shim.sh"
export TRICH_TEST_REAL_SERVICE="$REPO_ROOT/logic-go/trich-service"
HOST_BIN="$HERE/trich-host-test-shim.sh"
export TRICH_TEST_REAL_HOST="$REPO_ROOT/host-wayland/trich-host"
GENERATOR="$REPO_ROOT/logic-go/fixtures/procfs/generate-large.mjs"
FIXTURE_SENTINEL="TRICH_SECRET_SHOULD_NOT_BE_READ"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP=$(mktemp -d "$BASE_TMP/trich-processes-durability.XXXXXX")
XDG_DIR="$TMP/xdg"
PROC="$TMP/procroot"
HELPER="$TMP/proto.mjs"
STATE="$TMP/state.json"
WESTON_LOG="$TMP/weston.log"
WESTON_PID=""
SERVICE_PIDS=()
A_PID=""
B_PID=""

fail() {
  echo "durability-check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "durability-check: PASS $*"
}

cleanup() {
  for pid in ${SERVICE_PIDS[@]+"${SERVICE_PIDS[@]}"}; do
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      kill -TERM "$pid" 2>/dev/null || true
      i=0
      while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 50 ]; do
        sleep 0.05
        i=$((i + 1))
      done
      kill -KILL "$pid" 2>/dev/null || true
    fi
  done
  if [ -n "$WESTON_PID" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 50 ]; do
      sleep 0.05
      i=$((i + 1))
    done
    kill -KILL -"$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

command -v node >/dev/null 2>&1 || fail "node is required"
command -v weston >/dev/null 2>&1 || fail "weston is required for window reattach assertions"
[ -f "$WRAPPER" ] && [ -x "$WRAPPER" ] || fail "missing service wrapper $WRAPPER"
[ -f "$GENERATOR" ] || fail "missing procfs fixture generator $GENERATOR"
"$WRAPPER" --version >/dev/null
[ -x "$HOST_BIN" ] || make -C "$REPO_ROOT/host-wayland" -j"${TRICH_BUILD_JOBS:-4}" >/dev/null

mkdir -p "$TMP" "$XDG_DIR"
chmod 700 "$XDG_DIR"
node "$GENERATOR" "$PROC" 80

cat >"$HELPER" <<'NODE'
import Fs from 'node:fs'
import Net from 'node:net'
import Path from 'node:path'
import Process from 'node:process'

const SENTINEL = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const secrets = []

function check(cond, msg) {
  if (!cond)
    throw new Error(msg)
}

function redact(text) {
  let out = String(text)
  for (const s of secrets)
    if (s) out = out.split(s).join('[redacted]')
  return out
}

function readToken(path) {
  const fi = Fs.lstatSync(path)
  check(fi.isFile() && !fi.isSymbolicLink(), 'token path is not a regular file: ' + path)
  check((fi.mode & 0o077) === 0, 'token permissions allow group/other: ' + path)
  const tok = Fs.readFileSync(path, 'utf8').trim()
  check(tok.length > 0 && !tspoil(tok), 'invalid empty token file: ' + path)
  secrets.push(tok)
  return tok
}

function tspoil(tok) {
  return /[\r\n\0]/.test(tok)
}

class Client {
  constructor(socketPath) {
    this.socketPath = socketPath
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.fatal = null
    this.nextID = 0
  }

  connect() {
    return new Promise((resolve, reject) => {
      const sock = Net.createConnection({ path: this.socketPath })

      this.sock = sock
      sock.setEncoding('utf8')
      sock.on('connect', resolve)
      sock.on('error', err => { this.fatal = err; reject(err) })
      sock.on('data', chunk => {
        this.buffer += chunk
        for (;;) {
          const nl = this.buffer.indexOf('\n')

          if (nl < 0)
            break
          const raw = this.buffer.slice(0, nl)

          this.buffer = this.buffer.slice(nl + 1)
          if (!raw.trim())
            continue
          let value

          try {
            value = JSON.parse(raw)
          }
          catch {
            this.fatal = new Error('non-JSON response from service')
            continue
          }
          this.lines.push(value)
          for (let i = 0; i < this.waiters.length; i++) {
            const w = this.waiters[i]

            if (w.pred(value)) {
              this.lines.splice(this.lines.indexOf(value), 1)
              this.waiters.splice(i, 1)
              i--
              clearTimeout(w.timer)
              w.resolve(value)
            }
          }
        }
      })
    })
  }

  send(obj) {
    this.sock.write(JSON.stringify(obj) + '\n')
  }

  request(op, fields = {}, timeoutMs = 5000) {
    const id = 'q' + (++this.nextID)
    const pred = v => v && v.type === 'response' && v.id === id

    const existing = this.lines.findIndex(pred)

    if (existing >= 0) {
      const [v] = this.lines.splice(existing, 1)

      return Promise.resolve(v)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred, resolve,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)

          if (i >= 0) this.waiters.splice(i, 1)
          reject(new Error('timeout waiting for ' + op))
        }, timeoutMs),
      }

      this.waiters.push(w)
      this.send({ v: 1, id, op, ...fields })
    })
  }

  async hello(role = 'command', capabilities = ['processes']) {
    const r = await this.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role,
      capabilities,
    })

    check(r.ok === true, 'hello failed: ' + (r.code || 'unknown'))
    return r
  }

  async helloCommand(token, hostToken) {
    const r = await this.request('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'command',
      capabilities: ['processes'], token, host_token: hostToken,
    })

    check(r.ok === true, 'hello failed: ' + (r.code || 'unknown'))
    check(r.processes_access && r.processes_access.granted === true,
          'processes capability not granted: ' + JSON.stringify(r.processes_access))
    return r
  }

  close() {
    try { this.sock.destroy() } catch {}
  }
}

async function connectRuntime(rt, { command = true, hostToken = false } = {}) {
  const token = readToken(Path.join(rt, 'token'))
  const host = hostToken ? readToken(Path.join(rt, 'host-token')) : null
  const c = new Client(Path.join(rt, 'context.sock'))

  await c.connect()
  if (command)
    await c.helloCommand(token, host)
  else
    await c.hello('edit')
  return { c, token, host }
}

function procFromView(v) {
  check(v && Array.isArray(v.views), 'view missing views')
  const sv = v.views.find(x => x.kind === 'processes')

  check(sv && sv.processes, 'processes view missing')
  return { sv, proc: sv.processes }
}

function findPaneScroll(node, viewID) {
  if (!node || typeof node !== 'object')
    return null
  if (node.kind === 'pane' && node.view === viewID)
    return node.scroll || { x: 0, y: 0 }
  for (const c of node.children || []) {
    const found = findPaneScroll(c, viewID)

    if (found)
      return found
  }
  return null
}

function loadState(path) {
  return Fs.existsSync(path) ? JSON.parse(Fs.readFileSync(path, 'utf8')) : {}
}

function saveState(path, state) {
  Fs.writeFileSync(path, JSON.stringify(state) + '\n')
}

async function modeSetupMonitor(rt, restorePath, statePath) {
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    let r = await c.request('top')

    check(r.ok === true && r.created === true, 'top open failed')
    const viewID = r.view_id

    r = await c.request('processes', { action: 'sort', key: 'pid', direction: 'asc' })
    check(r.ok === true, 'sort failed')
    r = await c.request('processes', { action: 'filter', value: 'proc-1' })
    check(r.ok === true, 'filter failed')
    r = await c.request('processes', { action: 'move', index: 10 })
    check(r.ok === true && r.row_id === '1010:1510', 'move failed: ' + r.row_id)
    r = await c.request('processes', { action: 'scroll', y: 5 })
    check(r.ok === true && r.scroll && r.scroll.y === 5, 'scroll failed')
    r = await c.request('view')
    const { sv, proc } = procFromView(r.view)

    check(sv.id === viewID && proc.available === true && proc.summary.state === 'ok' &&
          proc.summary.sample === 0 && proc.summary.sampled_at === 0,
          'setup sample/config mismatch')
    check(proc.row_count === 80 && proc.filter === 'proc-1' &&
          proc.sort.key === 'pid' && proc.sort.direction === 'asc' &&
          proc.cursor.row === 10 && proc.cursor.row_id === '1010:1510',
          'setup rows/config mismatch')
    check(proc.rows.length > 0 &&
          proc.rows.every(x => typeof x.cmdline === 'string' &&
            x.cmdline.includes('--password=[redacted]') &&
            !x.cmdline.includes(SENTINEL) && !x.cmdline.includes('cmdline-decoy')),
          'row redaction leak')
    const ps = findPaneScroll(r.view.layout.root, viewID)

    check(ps && ps.y === 5, 'setup pane scroll mismatch')
    saveState(statePath, {
      view_id: viewID, revision: proc.revision, sample: proc.summary.sample,
      row_count: proc.row_count, cursor_row: proc.cursor.row, cursor_id: proc.cursor.row_id,
      restore_path: restorePath,
    })
    console.log('  monitor B top opened/config (filter=proc-1 cursor=10 scroll=5 sample=0)')
  }
  finally {
    c.close()
  }
}

async function modeCheckMonitor(rt, statePath) {
  const state = loadState(statePath)
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('view')
    const { sv, proc } = procFromView(r.view)

    check(sv.id === state.view_id, 'monitor view id changed')
    check(proc.available === true && proc.summary.state === 'ok' &&
          proc.summary.stale === false && proc.summary.error === '' &&
          proc.summary.sample === state.sample && proc.revision === state.revision,
          'monitor sample/revision changed unexpectedly')
    check(proc.row_count === state.row_count && proc.filter === 'proc-1' &&
          proc.sort.key === 'pid' && proc.sort.direction === 'asc' &&
          proc.cursor.row === state.cursor_row && proc.cursor.row_id === state.cursor_id,
          'monitor config changed unexpectedly')
    check(proc.rows.length > 0 &&
          proc.rows.every(x => typeof x.cmdline === 'string' &&
            x.cmdline.includes('--password=[redacted]') &&
            !x.cmdline.includes(SENTINEL) && !x.cmdline.includes('cmdline-decoy')),
          'monitor row redaction leak')
    const ps = findPaneScroll(r.view.layout.root, state.view_id)

    check(ps && ps.y === 5, 'monitor pane scroll changed')
    console.log('  monitor B view/sample/revision unchanged (revision=' + proc.revision +
                ' sample=' + proc.summary.sample + ')')
  }
  finally {
    c.close()
  }
}

async function modeTickInc(rt, statePath) {
  const state = loadState(statePath)
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('processes', { action: 'tick' })

    check(r.ok === true, 'tick failed: ' + (r.code || 'unknown'))
    const v = await c.request('view')
    const { proc } = procFromView(v.view)

    check(proc.summary.state === 'ok' && proc.summary.sample === state.sample + 1 &&
          proc.summary.sampled_at === (state.sample + 1) * 1000,
          'tick sample mismatch: ' + JSON.stringify(proc.summary))
    check(proc.revision > state.revision,
          'tick revision did not advance: ' + proc.revision + ' <= ' + state.revision)
    check(proc.row_count === state.row_count && proc.filter === 'proc-1' &&
          proc.sort.key === 'pid' && proc.sort.direction === 'asc' &&
          proc.cursor.row_id === state.cursor_id, 'tick changed config')
    state.revision = proc.revision
    state.sample = proc.summary.sample
    saveState(statePath, state)
    console.log('  monitor B tick sampler continued (revision=' + proc.revision +
                ' sample=' + proc.summary.sample + ')')
  }
  finally {
    c.close()
  }
}

function validateProcessPane(node, viewID) {
  let found = null

  const walk = n => {
    if (!n || typeof n !== 'object' || found) return
    if (n.kind === 'pane' && n.view === viewID) found = n
    for (const c of n.children || []) walk(c)
  }
  walk(node)
  return found
}

async function modeSaveRestore(rt, restorePath, statePath) {
  const state = loadState(statePath)
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('restore-save')

    check(r.ok === true && typeof r.views === 'number' && r.views >= 1, 'restore-save failed: ' + JSON.stringify(r))
  }
  finally {
    c.close()
  }
  const fi = Fs.lstatSync(restorePath)
  const text = Fs.readFileSync(restorePath, 'utf8')
  const saved = JSON.parse(text)
  const pv = saved.views.find(v => v.kind === 'processes')

  check(fi.isFile() && !fi.isSymbolicLink() && (fi.mode & 0o777) === 0o600,
        'restore file mode must be 0600')
  check(pv && pv.id === state.view_id && pv.surface === 'top' && pv.title === 'top',
        'restore processes view metadata mismatch')
  check(pv.processes && pv.processes.sort.key === 'pid' &&
        pv.processes.sort.direction === 'asc' && pv.processes.filter === 'proc-1' &&
        pv.processes.cursor === state.cursor_row &&
        pv.processes.selected_id === state.cursor_id, 'restore processes config mismatch')
  const pane = validateProcessPane(saved.layout.root, pv.id)

  check(pane && pane.scroll && pane.scroll.y === 5, 'restore pane scroll mismatch')
  const pvText = JSON.stringify(pv)
  for (const key of ['summary', 'columns', 'revision', 'scan', 'tasks', 'sampled_at',
                     'sample', 'window', 'cpu_pct', 'rss_bytes', 'comm', 'row_count'])
    check(!pvText.includes('"' + key + '"'), 'restore persisted live payload key ' + key)
  check(!text.includes('"rows":['), 'restore persisted process rows array')
  check(!text.includes(SENTINEL), 'restore leaked sentinel')
  check(!text.includes('--password='), 'restore leaked cmdline decoy')
  check(!text.includes('proc-1000') && !text.includes('1000:1500'),
        'restore leaked row/comm data')
  for (const s of secrets)
    check(!text.includes(s), 'restore leaked runtime token')
  console.log('  restore.json persisted only top view config (sort/filter/cursor/scroll, no rows/secrets)')
}

async function modeVerifyRestore(rt, restorePath, statePath) {
  const state = loadState(statePath)
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('view')
    const { sv, proc } = procFromView(r.view)

    check(sv.id === state.view_id && proc.available === true, 'restored processes view missing')
    check(proc.summary.state === 'ok' && proc.summary.sample === 0 &&
          proc.summary.sampled_at === 0 && proc.summary.stale === false &&
          proc.summary.error === '', 'restore did not resample immediately: ' +
          JSON.stringify(proc.summary))
    check(proc.row_count === state.row_count && proc.filter === 'proc-1' &&
          proc.sort.key === 'pid' && proc.sort.direction === 'asc' &&
          proc.cursor.row === state.cursor_row && proc.cursor.row_id === state.cursor_id,
          'restored config/cursor mismatch')
    check(proc.rows.length > 0, 'restored rows empty')
    const ps = findPaneScroll(r.view.layout.root, state.view_id)

    check(ps && ps.y === 5, 'restored pane scroll mismatch: ' + JSON.stringify(ps))
    state.revision = proc.revision
    state.sample = proc.summary.sample
    saveState(statePath, state)
    console.log('  restarted monitor B restored top tab config/scroll and resampled fresh (sample=0)')
  }
  finally {
    c.close()
  }
}

async function modeTickExpect(rt, statePath, want) {
  const state = loadState(statePath)
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('processes', { action: 'tick' })

    check(r.ok === true, 'tick failed: ' + (r.code || 'unknown'))
    const v = await c.request('view')
    const { proc } = procFromView(v.view)

    check(proc.summary.state === want, 'expected state ' + want + ' got ' +
          proc.summary.state + ' error=' + proc.summary.error)
    if (want === 'stale') {
      check(proc.summary.stale === true && proc.summary.error.length > 0 &&
            proc.row_count === state.row_count && proc.rows.length > 0,
            'stale state must retain last rows/summary and bounded error')
    }
    else if (want === 'ok') {
      check(proc.summary.stale === false && proc.summary.error === '' &&
            proc.row_count === state.row_count && proc.rows.length > 0,
            'ok recovery state mismatch')
    }
    state.revision = proc.revision
    state.sample = proc.summary.sample
    saveState(statePath, state)
    console.log('  monitor B processes state=' + want + ' (revision=' + proc.revision +
                ' error=' + (proc.summary.error || '-') + ')')
  }
  finally {
    c.close()
  }
}

async function modeRestoreError(rt, statePath) {
  const state = loadState(statePath)
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('view')
    const { proc } = procFromView(r.view)

    check(proc.available === true && proc.summary.state === 'error' &&
          proc.summary.error.length > 0 && proc.summary.stale === false &&
          proc.row_count === 0 && proc.rows.length === 0,
          'unavailable proc restore must be structured error state: ' +
          JSON.stringify(proc.summary))
    check(proc.filter === 'proc-1' && proc.sort.key === 'pid' &&
          proc.sort.direction === 'asc', 'restore error lost saved view config')
    console.log('  monitor B restored with unavailable /proc structured error=' +
                proc.summary.error + ' rows=0')
  }
  finally {
    c.close()
  }
}

async function modeQuit(rt) {
  const { c } = await connectRuntime(rt, { command: true, hostToken: true })

  try {
    const r = await c.request('lifecycle', { action: 'quit' })

    check(r.ok === true || r.quitting === true, 'lifecycle quit failed')
  }
  finally {
    c.close()
  }
}

function modeCheckCleanup(rt, pidText) {
  const pid = Number(pidText)

  check(Number.isInteger(pid) && pid > 1, 'bad pid')
  let alive = true

  try {
    Process.kill(pid, 0)
  }
  catch (err) {
    if (err && err.code === 'ESRCH')
      alive = false
  }
  check(!alive, 'service pid ' + pid + ' still alive')
  for (const f of ['context.sock', 'token', 'host-token', 'service.pid']) {
    const p = Path.join(rt, f)

    check(!Fs.existsSync(p), 'cleanup left ' + f)
  }
  for (const name of Fs.readdirSync('/proc')) {
    if (!/^[0-9]+$/.test(name) || Number(name) === Process.pid)
      continue
    let cmdline = ''

    try {
      cmdline = Fs.readFileSync(Path.join('/proc', name, 'cmdline'), 'utf8')
    }
    catch {
      continue
    }
    check(!cmdline.includes(rt), 'orphan process ' + name + ' still references runtime')
  }
  console.log('  stopped service pid=' + pid + ' cleaned socket/tokens and left no orphan processes')
}

async function main() {
  const [mode, ...args] = Process.argv.slice(2)
  if (mode === 'setup-monitor') return modeSetupMonitor(args[0], args[1], args[2])
  if (mode === 'check-monitor') return modeCheckMonitor(args[0], args[1])
  if (mode === 'tick-inc') return modeTickInc(args[0], args[1])
  if (mode === 'save-restore') return modeSaveRestore(args[0], args[1], args[2])
  if (mode === 'verify-restore') return modeVerifyRestore(args[0], args[1], args[2])
  if (mode === 'tick-expect') return modeTickExpect(args[0], args[1], args[2])
  if (mode === 'restore-error') return modeRestoreError(args[0], args[1])
  if (mode === 'quit') return modeQuit(args[0])
  if (mode === 'check-cleanup') return modeCheckCleanup(args[0], args[1])
  throw new Error('unknown helper mode: ' + mode)
}

main().catch(err => {
  console.error('durability-check: FAIL ' + redact(err && err.message || err))
  Process.exit(1)
})
NODE

STARTED_PID=""
start_svc() {
  local name=$1 rt=$2 work=$3 ctx=$4
  shift 4
  mkdir -p "$rt" "$work"
  chmod 700 "$rt"
  "$WRAPPER" --service socket --runtime-dir "$rt" --work "$work" \
    --context-id "$ctx" --role command --subscribe-queue 8 \
    --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
    "$@" >"$TMP/$name.out" 2>"$TMP/$name.err" &
  local pid=$!
  SERVICE_PIDS+=("$pid")
  local i=0
  while [ "$i" -lt 500 ]; do
    if ! kill -0 "$pid" 2>/dev/null; then
      cat "$TMP/$name.err" >&2 || true
      fail "service $name exited before ready"
    fi
    if [ -S "$rt/context.sock" ] && [ -f "$rt/token" ] &&
       [ -f "$rt/host-token" ] && [ -f "$rt/service.pid" ] &&
       grep -q 'trich-slice: info socket=' "$TMP/$name.err" 2>/dev/null; then
      STARTED_PID=$pid
      return 0
    fi
    sleep 0.02
    i=$((i + 1))
  done
  cat "$TMP/$name.err" >&2 || true
  fail "timed out waiting for service $name"
}

stop_svc() {
  local name=$1 pid=$2 rt=$3
  node "$HELPER" quit "$rt" >/dev/null 2>"$TMP/$name-quit.err" || {
    cat "$TMP/$name-quit.err" >&2 || true
    fail "clean quit failed for $name"
  }
  local i=0
  while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 100 ]; do
    sleep 0.05
    i=$((i + 1))
  done
  if kill -0 "$pid" 2>/dev/null; then
    kill -TERM "$pid" 2>/dev/null || true
    i=0
    while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 100 ]; do
      sleep 0.05
      i=$((i + 1))
    done
  fi
  kill -KILL "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
}

run_host_attach() {
  local label=$1 rt=$2 work=$3
  local script="$TMP/$label-script.txt"
  printf '# attach only\n' >"$script"
  set +e
  XDG_RUNTIME_DIR="$XDG_DIR" WAYLAND_DISPLAY=wayland-durability \
    timeout 45 "$HOST_BIN" --socket "$rt/context.sock" --token-file "$rt/token" \
    --host-token-file "$rt/host-token" --role edit --work "$work" \
    --exit-after-ready --windowed-view --width 800 --height 400 \
    --script "$script" >"$TMP/$label.out" 2>"$TMP/$label.err"
  local rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    cat "$TMP/$label.out" "$TMP/$label.err" >&2 || true
    fail "host $label exited $rc"
  fi
  grep -q '^stage ready ' "$TMP/$label.err" || {
    cat "$TMP/$label.err" >&2 || true
    fail "host $label missing ready stage"
  }
}

# Private headless Weston for window close/reopen (B host) and A host attach.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$XDG_DIR" setsid weston \
    --backend=headless-backend.so --socket=wayland-durability \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$WESTON_LOG" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$XDG_DIR" weston \
    --backend=headless-backend.so --socket=wayland-durability \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$WESTON_LOG" >/dev/null 2>&1 &
fi
WESTON_PID=$!
i=0
while [ ! -S "$XDG_DIR/wayland-durability" ] && [ "$i" -lt 100 ]; do
  kill -0 "$WESTON_PID" 2>/dev/null || { cat "$WESTON_LOG" >&2 || true; fail "weston exited early"; }
  sleep 0.05
  i=$((i + 1))
done
[ -S "$XDG_DIR/wayland-durability" ] || { cat "$WESTON_LOG" >&2 || true; fail "weston socket missing"; }

A_RT="$TMP/a-runtime"
A_WORK="$TMP/a-work"
B_RT="$TMP/b-runtime"
B_WORK="$TMP/b-work"
B_RESTORE="$TMP/monitor-restore.json"
mkdir -p "$A_WORK" "$B_WORK"

# 1. Editor A and monitor B start independently (B has top open manually).
start_svc a1 "$A_RT" "$A_WORK" ctx-editor-a
A_PID=$STARTED_PID
start_svc b1 "$B_RT" "$B_WORK" ctx-monitor-b \
  --proc-root "$PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --restore-file "$B_RESTORE"
B_PID=$STARTED_PID
node "$HELPER" setup-monitor "$B_RT" "$B_RESTORE" "$STATE"
B_TOKEN_VALUE=$(cat "$B_RT/token")
B_HOSTTOKEN_VALUE=$(cat "$B_RT/host-token")
B_TOKEN_SHA=$(sha256sum "$B_RT/token" | cut -d' ' -f1)
B_HOSTTOKEN_SHA=$(sha256sum "$B_RT/host-token" | cut -d' ' -f1)
B_SOCK_INODE=$(stat -c '%i' "$B_RT/context.sock")
B_PID_SAVED=$B_PID

# 2. Attach/close A's window, stop A's service, restart A. B must be untouched.
run_host_attach a1-host "$A_RT" "$A_WORK"
kill -0 "$A_PID" 2>/dev/null || fail "editor A service died on host detach"
stop_svc a1 "$A_PID" "$A_RT"
node "$HELPER" check-cleanup "$A_RT" "$A_PID"
start_svc a2 "$A_RT" "$A_WORK" ctx-editor-a
A2_PID=$STARTED_PID
[ "$A2_PID" != "$A_PID" ] || fail "editor A restart reused pid"
run_host_attach a2-host "$A_RT" "$A_WORK"
kill -0 "$B_PID" 2>/dev/null || fail "monitor B pid died during editor A restart"
[ "$(cat "$B_RT/service.pid")" = "$B_PID_SAVED" ] || fail "monitor B pid file changed"
[ "$(sha256sum "$B_RT/token" | cut -d' ' -f1)" = "$B_TOKEN_SHA" ] || fail "monitor B token changed"
[ "$(sha256sum "$B_RT/host-token" | cut -d' ' -f1)" = "$B_HOSTTOKEN_SHA" ] || fail "monitor B host token changed"
[ "$(stat -c '%i' "$B_RT/context.sock")" = "$B_SOCK_INODE" ] || fail "monitor B socket changed"
node "$HELPER" tick-inc "$B_RT" "$STATE"
pass "editor A host/service stop/restart left monitor B pid/socket/tokens/sampler running"

# 3. Close/reopen B's window: reattach to same service, top tab/config intact.
run_host_attach b-window1 "$B_RT" "$B_WORK"
grep -q 'service_layout .*active_kind=processes .*active_title="top"' "$TMP/b-window1.out" || {
  grep 'service_layout\|service_processes' "$TMP/b-window1.out" >&2 || true
  fail "B window1 did not render top tab"
}
grep -q 'service_processes .*state=ok .*row_count=80 .*cursor=10 .*sort_key=pid .*sort_dir=asc filter_set=1' "$TMP/b-window1.out" || {
  grep 'service_processes' "$TMP/b-window1.out" >&2 || true
  fail "B window1 missing top config"
}
node "$HELPER" check-monitor "$B_RT" "$STATE"
kill -0 "$B_PID" 2>/dev/null || fail "monitor B died after window1 close"
run_host_attach b-window2 "$B_RT" "$B_WORK"
grep -q 'service_layout .*active_kind=processes .*active_title="top"' "$TMP/b-window2.out" || {
  fail "B reopened window did not show top tab"
}
[ "$(cat "$B_RT/service.pid")" = "$B_PID_SAVED" ] || fail "B window reopen changed service pid"
node "$HELPER" check-monitor "$B_RT" "$STATE"
pass "monitor B window close/reopen reattached to same service with top tab intact"

# 4. Save restore (config-only), stop B, restart B and verify top tab +
# fresh sample; vanished /proc root -> structured stale retaining rows;
# unavailable /proc on restore -> structured error state.
node "$HELPER" save-restore "$B_RT" "$B_RESTORE" "$STATE"
stop_svc b1 "$B_PID" "$B_RT"
node "$HELPER" check-cleanup "$B_RT" "$B_PID"
start_svc b2 "$B_RT" "$B_WORK" ctx-monitor-b \
  --proc-root "$PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --restore-file "$B_RESTORE"
B2_PID=$STARTED_PID
[ "$B2_PID" != "$B_PID_SAVED" ] || fail "monitor B restart reused pid"
[ "$(sha256sum "$B_RT/token" | cut -d' ' -f1)" != "$B_TOKEN_SHA" ] || fail "monitor B restart kept old token"
node "$HELPER" verify-restore "$B_RT" "$B_RESTORE" "$STATE"
run_host_attach b-restored "$B_RT" "$B_WORK"
grep -q 'service_layout .*active_kind=processes .*active_title="top".*scroll_y=5' "$TMP/b-restored.out" || {
  grep 'service_layout\|service_processes' "$TMP/b-restored.out" >&2 || true
  fail "restarted B host did not show top tab with scroll=5"
}
node "$HELPER" tick-expect "$B_RT" "$STATE" ok
mv "$PROC" "$PROC.away"
node "$HELPER" tick-expect "$B_RT" "$STATE" stale
mv "$PROC.away" "$PROC"
node "$HELPER" tick-expect "$B_RT" "$STATE" ok
stop_svc b2 "$B2_PID" "$B_RT"
node "$HELPER" check-cleanup "$B_RT" "$B2_PID"

start_svc b3 "$B_RT" "$B_WORK" ctx-monitor-b \
  --proc-root "$TMP/missing-proc-root" --proc-tick-ms 1000 --proc-manual-tick \
  --restore-file "$B_RESTORE"
B3_PID=$STARTED_PID
node "$HELPER" restore-error "$B_RT" "$STATE"
stop_svc b3 "$B3_PID" "$B_RT"
node "$HELPER" check-cleanup "$B_RT" "$B3_PID"
pass "monitor B restore reopened top config, resampled, and handled stale/error /proc states"

# 5. Stop editor A and verify cleanup/no orphan processes as well.
stop_svc a2 "$A2_PID" "$A_RT"
node "$HELPER" check-cleanup "$A_RT" "$A2_PID"
pass "stopping editor A and monitor B cleaned services/tokens/samplers with no orphans"

# Sentinel non-leak over all logs/outputs (token values were checked by helper
# state assertions and never printed in logs/argv).
for f in "$TMP"/*.out "$TMP"/*.err "$TMP"/*.log; do
  [ -f "$f" ] || continue
  if grep -Fq -- "$FIXTURE_SENTINEL" "$f" 2>/dev/null; then
    fail "sentinel leaked into $f"
  fi
  if grep -Fq -- "$B_TOKEN_VALUE" "$f" 2>/dev/null; then
    fail "monitor service token leaked into $f"
  fi
  if grep -Fq -- "$B_HOSTTOKEN_VALUE" "$f" 2>/dev/null; then
    fail "monitor host token leaked into $f"
  fi
done
echo "durability-check: ALL PASS"
