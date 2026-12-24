#!/bin/sh
# Host buffer start/end keys (A-< / A-> plus M-< / M-> / Home / End) and
# commands across editable, Dir, Code (windowed + legacy) and bare core mode.
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=$(cd .. && pwd)
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.mjs"

if [ ! -x "$BIN" ]; then
  make
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-bufkeys.$$"
RUNTIME="$TMP/runtime"
WORK="$TMP/work"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
WESTON_PID=""
SVC_PID=""

cleanup() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    if kill -0 "$WESTON_PID" 2>/dev/null; then
      kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    fi
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  if [ "${KEEP_TMP:-0}" = 1 ]; then
    echo "test: kept $TMP" >&2
  else
    rm -rf "$TMP"
  fi
}
trap cleanup EXIT INT TERM

mkdir -p "$RUNTIME" "$WORK/many" "$WORK/empty"
chmod 700 "$RUNTIME"

if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-bufkeys \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-bufkeys \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
fi
WESTON_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-bufkeys" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$WESTON_PID" 2>/dev/null; then
    echo "test: bufkeys weston exited before creating socket" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
if [ ! -S "$RUNTIME/wayland-bufkeys" ]; then
  echo "test: bufkeys weston socket did not appear" >&2
  cat "$TMP/weston.log" >&2 || true
  exit 1
fi

node - "$WORK" "$TMP/fixture.jsonl" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ work, fixture ] = process.argv.slice(2)
Fs.writeFileSync(Path.join(work, 'editable.txt'),
  Array.from({ length: 60 }, (_, i) => 'line ' + String(i).padStart(2, '0')).join('\n') + '\n')
for (let i = 0; i < 120; i++)
  Fs.writeFileSync(Path.join(work, 'many', 'f' + String(i).padStart(3, '0') + '.txt'),
    'content ' + i + '\n')
Fs.writeFileSync(Path.join(work, 'corebuf.txt'),
  'one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n')
const output = Array.from({ length: 70 }, (_, i) => 'output line ' + i).join('\n')
const events = [
  { type: 'server.connected', data: {} },
  { type: 'session.created', data: { sessionID: 'ses_buf', title: 'Buffer code', agent: 'build' } },
  { type: 'session.execution.started', data: { sessionID: 'ses_buf' } },
  { type: 'session.tool.called', data: {
    sessionID: 'ses_buf', assistantMessageID: 'msg1', id: 'call_out',
    name: 'bash', input: { command: 'seq 70' } } },
  { type: 'session.tool.success', data: {
    sessionID: 'ses_buf', assistantMessageID: 'msg1', id: 'call_out',
    name: 'bash', content: [ { type: 'text', text: output } ] } }
]
Fs.writeFileSync(fixture, events.map(e => JSON.stringify(e)).join('\n') + '\n')
NODE

cat >"$TMP/svc-ops.mjs" <<'EOF'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile ] = process.argv.slice(2)
const token = Fs.readFileSync(tokenFile, 'utf8').trim()
const ops = []
for (const raw of Fs.readFileSync(0, 'utf8').split('\n')) {
  const line = raw.trim()
  if (!line) continue
  const obj = JSON.parse(line)
  if (obj.op === 'hello') continue
  if (obj.op === 'raw' && obj.request) ops.push(obj.request)
  else if (obj.op && obj.op !== 'hello') ops.push(obj)
}
const s = Net.createConnection(sock)
let buf = ''
let next = 0
const timer = setTimeout(() => { console.error('timeout'); process.exit(1) }, 30000)
function fail(msg) { console.error(msg); process.exit(1) }
function send(obj) { s.write(JSON.stringify(obj) + '\n') }
function sendNext() {
  if (next >= ops.length) {
    clearTimeout(timer)
    s.end()
    process.exit(0)
  }
  const id = 'c' + (next + 1)
  send({ ...ops[next], v: 1, id, source: 'agent', actor: 'bufkeys-prep' })
}
s.on('connect', () => {
  send({ v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, source: 'agent', actor: 'bufkeys-prep',
    role: 'edit', capabilities: [ 'view-window-v1', 'view-only-events' ],
    view_schema: 2, token })
})
s.on('data', (chunk) => {
  buf += chunk.toString('utf8')
  for (;;) {
    const nl = buf.indexOf('\n')
    if (nl < 0) break
    const line = buf.slice(0, nl)
    buf = buf.slice(nl + 1)
    if (!line.trim()) continue
    const msg = JSON.parse(line)
    if (msg.id === 'hello') {
      if (!msg.ok) fail('hello failed: ' + line)
      sendNext()
      continue
    }
    if (typeof msg.id === 'string' && msg.id.startsWith('c')) {
      Fs.writeSync(1, line + '\n')
      if (!msg.ok) fail('prep op failed: ' + line)
      next++
      sendNext()
    }
  }
})
s.on('error', (err) => fail(String(err)))
EOF

PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket \
  --runtime-dir "$RUNTIME" --work "$WORK" \
  --context-id ctx-host-bufkeys --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$TMP/fixture.jsonl" \
  >"$TMP/svc.out" 2>"$TMP/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: bufkeys service exited early" >&2
    cat "$TMP/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
if [ ! -S "$SOCK" ]; then
  echo "test: bufkeys context socket did not appear" >&2
  cat "$TMP/svc.err" >&2 || true
  exit 1
fi
TOKEN_VALUE=$(cat "$TOKEN")

run_agent() {
  name=$1
  set +e
  node "$TMP/svc-ops.mjs" "$SOCK" "$TOKEN" \
    >"$TMP/agent-$name.out" 2>"$TMP/agent-$name.err"
  arc=$?
  set -e
  if [ "$arc" -ne 0 ] || ! grep -q '"ok":true' "$TMP/agent-$name.out"; then
    echo "test: bufkeys agent prep $name failed rc=$arc" >&2
    cat "$TMP/agent-$name.out" "$TMP/agent-$name.err" >&2 || true
    tail -20 "$TMP/svc.err" >&2 || true
    exit 1
  fi
}

run_host() {
  name=$1
  w=$2
  h=$3
  shift 3
  out="$TMP/$name.out"
  err="$TMP/$name.err"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-bufkeys \
    timeout 40 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
    --role edit --exit-after-ready --width "$w" --height "$h" "$@" \
    >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: bufkeys host $name exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  if ! grep -q '^stage ready ' "$err"; then
    echo "test: bufkeys host $name missing ready stage" >&2
    cat "$err" >&2 || true
    exit 1
  fi
  if grep -q 'response_ok=0' "$out"; then
    echo "test: bufkeys host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$out"; then
    echo "test: bufkeys host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$out" >&2 || true
    exit 1
  fi
}

# ---- editable (service): keys/aliases + direct commands, point and scroll
cat >"$TMP/prep-ed.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-file","path":"editable.txt","line":1,"col":1}}
EOF
run_agent ed <"$TMP/prep-ed.jsonl"
cat >"$TMP/ed-script.txt" <<'EOF'
command list
key A->
key A-<
key End
key Home
key M->
key M-<
command run buffer end
command run buffer start
EOF
run_host ed 800 300 --windowed-view --script "$TMP/ed-script.txt"
BUF_TMP="$TMP" BUF_WORK="$WORK" node - "$TMP/ed.out" <<'NODE'
const Fs = require('fs')
const out = Fs.readFileSync(process.argv[2], 'utf8')
const lines = out.split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], commands: [], list: [], overlays: [],
    views: [], panes: [], surfaces: [], listings: [], rows: [], windows: [], externals: [] }
}
function fail(msg) { console.error('test: bufkeys editable ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info service_view ')) pending.views.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_surface ')) pending.surfaces.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.rows.push(line)
  else if (line.startsWith('info service_window ')) pending.windows.push(line)
  else if (line.startsWith('info service_external ')) pending.externals.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function last(list, re, desc) {
  for (let i = list.length - 1; i >= 0; i--)
    if (re.test(list[i])) return list[i]
  fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function any(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
  return list.find(l => re.test(l))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const listLines = step(1).list
const names = listLines.filter(l => / host_command_list index=/.test(l)).map(l => (l.match(/ name="([^"]+)"/) || [])[1])
if (new Set(names).size !== names.length) fail('duplicate command list names')
const count = Number((last(listLines, /host_command_list count=(\d+)/, 'command list count').match(/count=(\d+)/) || [])[1])
if (count !== names.length) fail('command list count ' + count + ' != ' + names.length)
any(listLines, /name="buffer end" key="A->" contexts=service,core description="[^"]+"/, 'buffer end list')
any(listLines, /name="buffer start" key="A-<" contexts=service,core description="[^"]+"/, 'buffer start list')
const expectedPoint = Fs.statSync(require('path').join(process.env.BUF_WORK, 'editable.txt')).size
function checkEnd(n, eventRe, desc) {
  const s = step(n)
  if (eventRe) any(s.events, eventRe, desc + ' event')
  const sv = last(s.views, / point=(\d+) /, desc + ' service_view')
  if (Number(sv.match(/ point=(\d+) /)[1]) !== expectedPoint)
    fail(desc + ' point not EOF: ' + sv)
  const sf = last(s.surfaces, /kind=editable .*buffer=editable\.txt .*point_line=(\d+) point_col=(\d+) /, desc + ' surface')
  if (!/point_line=60 point_col=0 /.test(sf)) fail(desc + ' point_line not EOF: ' + sf)
  const pane = last(s.panes, / pane=pane-\d+ first_line=(\d+) .* rows=(\d+) /, desc + ' pane')
  const first = Number(pane.match(/ first_line=(\d+) /)[1])
  const rows = Number(pane.match(/ rows=(\d+) /)[1])
  const total = Number(sf.match(/ line_count=(\d+) /)[1])
  // Per-pane modeline consumes one of the pane rows for host content; the
  // host requests that modeline-aware max, while service first_line clamps to
  // its pane-row max.
  const hostMaxScroll = Math.max(0, total - (rows > 2 ? rows - 1 : 1))
  const serviceMaxScroll = Math.max(0, total - (rows > 1 ? rows : 1))
  if (!(hostMaxScroll > 0)) fail(desc + ' expected positive max scroll')
  if (first !== serviceMaxScroll)
    fail(desc + ' first_line ' + first + ' != service max ' + serviceMaxScroll)
  any(s.reqs, new RegExp('op=view-scroll .*"pane":"pane-\\d+","y":' + hostMaxScroll + '$'), desc + ' view-scroll')
  none(s.reqs, /"dy":/, desc + ' local dy')
}
function checkStart(n, eventRe, desc) {
  const s = step(n)
  if (eventRe) any(s.events, eventRe, desc + ' event')
  const sv = last(s.views, / point=(\d+) /, desc + ' service_view')
  if (Number(sv.match(/ point=(\d+) /)[1]) !== 0) fail(desc + ' point not 0: ' + sv)
  const sf = last(s.surfaces, /kind=editable .*buffer=editable\.txt .*point_line=(\d+) point_col=(\d+) /, desc + ' surface')
  if (!/point_line=0 point_col=0 /.test(sf)) fail(desc + ' point_line not 0: ' + sf)
  const pane = last(s.panes, / pane=pane-\d+ first_line=(\d+) /, desc + ' pane')
  if (!/ first_line=0 /.test(pane)) fail(desc + ' first_line not 0: ' + pane)
  any(s.reqs, /op=view-scroll .*"pane":"pane-\d+","y":0$/, desc + ' view-scroll y=0')
}
checkEnd(2, /event=\["key","A->"\]/, 'key A->')
checkStart(3, /event=\["key","A-<"\]/, 'key A-<')
checkEnd(4, /event=\["key","End"\]/, 'key End')
checkStart(5, /event=\["key","Home"\]/, 'key Home')
checkEnd(6, /event=\["key","M->"\]/, 'key M->')
checkStart(7, /event=\["key","M-<"\]/, 'key M-<')
checkEnd(8, /event=\["command","buffer end"\]/, 'command buffer end')
any(step(8).commands, /command="buffer end" source=direct context=service ok=1/, 'buffer end command log')
checkStart(9, /event=\["command","buffer start"\]/, 'command buffer start')
any(step(9).commands, /command="buffer start" source=direct context=service ok=1/, 'buffer start command log')
console.log('  bufkeys editable A->/A-</End/Home/M->/M-< + commands PASS')
NODE

# ---- Dir (windowed): large move op, service cursor/scroll at edges, overlay cmds
cat >"$TMP/prep-dir.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"many","base":"workspace"}}
{"op":"raw","request":{"op":"dir","action":"sort","value":"name"}}
{"op":"raw","request":{"op":"dir","action":"select","index":39}}
EOF
run_agent dir <"$TMP/prep-dir.jsonl"
cat >"$TMP/dir-script.txt" <<'EOF'
key A->
key A-<
command open buffer end
command submit
command open buffer start
command submit
EOF
run_host dir 800 300 --windowed-view --script "$TMP/dir-script.txt"
node - "$TMP/dir.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], commands: [], list: [], overlays: [],
    views: [], panes: [], surfaces: [], listings: [], rows: [], windows: [], externals: [] }
}
function fail(msg) { console.error('test: bufkeys dir ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info service_view ')) pending.views.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_surface ')) pending.surfaces.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.rows.push(line)
  else if (line.startsWith('info service_window ')) pending.windows.push(line)
  else if (line.startsWith('info service_external ')) pending.externals.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function last(list, re, desc) {
  for (let i = list.length - 1; i >= 0; i--)
    if (re.test(list[i])) return list[i]
  fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function any(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const initial = step(1).listings.find(l => / path=many cursor=39 /.test(l))
if (!initial) fail('initial middle cursor=39 missing')
if (!/ selection=many\/f039\.txt /.test(initial)) fail('initial middle selection missing: ' + initial)
function checkEdge(n, end, desc) {
  const s = step(n)
  const delta = end ? 1073741824 : -1073741824
  any(s.reqs, new RegExp('op=dir .*"action":"move","delta":' + delta + ',"view":"view-\\d+"$'), desc + ' dir move')
  const listing = last(s.listings, / path=many /, desc + ' listing')
  const cursor = Number(listing.match(/ cursor=(\d+) /)[1])
  const total = Number(listing.match(/ line_count=(\d+) /)[1])
  if (end) {
    if (cursor !== total - 1) fail(desc + ' cursor ' + cursor + ' != last ' + (total - 1))
    if (!/ selection=many\/f119\.txt /.test(listing)) fail(desc + ' last selection wrong: ' + listing)
  } else {
    if (cursor !== 0) fail(desc + ' cursor not 0: ' + cursor)
    if (!/ selection=many\/f000\.txt /.test(listing)) fail(desc + ' top selection wrong: ' + listing)
  }
  const pane = last(s.panes, / pane=pane-\d+ first_line=(\d+) .* rows=(\d+) /, desc + ' pane')
  const first = Number(pane.match(/ first_line=(\d+) /)[1])
  const rows = Number(pane.match(/ rows=(\d+) /)[1])
  const serviceMax = Math.max(0, total - (rows > 1 ? rows : 1))
  const hostMax = Math.max(0, total - (rows > 2 ? rows - 1 : 1))
  if (end) {
    // Windowed Dir follow accounts for the per-pane modeline row: host asks
    // for one modeline-aware step while service first_line clamps at its pane max.
    any(s.reqs, new RegExp('op=view-scroll .*"pane":"pane-\\d+","y":' + hostMax + '$'), desc + ' host reveal scroll')
  } else {
    none(s.reqs, /op=view-scroll/, desc + ' start local scroll request')
  }
  if (first !== (end ? serviceMax : 0))
    fail(desc + ' first_line ' + first + ' != ' + (end ? serviceMax : 0))
}
checkEdge(1, true, 'key A->')
checkEdge(2, false, 'key A-<')
any(step(3).overlays, /execute_overlay active=1 kind=execute needle="buffer end" count=1 selection=0 command="buffer end" results="buffer end"/, 'buffer end overlay')
any(step(4).commands, /command="buffer end" source=prompt context=service ok=1/, 'buffer end overlay command')
checkEdge(4, true, 'overlay buffer end')
any(step(5).overlays, /execute_overlay active=1 kind=execute needle="buffer start" count=1 selection=0 command="buffer start" results="buffer start"/, 'buffer start overlay')
any(step(6).commands, /command="buffer start" source=prompt context=service ok=1/, 'buffer start overlay command')
checkEdge(6, false, 'overlay buffer start')
console.log('  bufkeys Dir windowed cursor/first_line edge+commands PASS')
NODE

# ---- Dir (legacy): same service move ops and pane first_line follow
cat >"$TMP/prep-dirleg.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"many","base":"workspace"}}
{"op":"raw","request":{"op":"dir","action":"sort","value":"name"}}
{"op":"raw","request":{"op":"dir","action":"select","index":39}}
{"op":"raw","request":{"op":"view-scroll","y":0}}
EOF
run_agent dirleg <"$TMP/prep-dirleg.jsonl"
cat >"$TMP/dirleg-script.txt" <<'EOF'
key A->
key A-<
command run buffer end
command run buffer start
EOF
run_host dirleg 800 300 --script "$TMP/dirleg-script.txt"
node - "$TMP/dirleg.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], commands: [], overlays: [], panes: [], listings: [] }
}
function fail(msg) { console.error('test: bufkeys dir legacy ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function last(list, re, desc) {
  for (let i = list.length - 1; i >= 0; i--)
    if (re.test(list[i])) return list[i]
  fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function any(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
const initial = step(1).listings.find(l => / path=many cursor=39 /.test(l))
if (!initial) fail('legacy initial middle cursor=39 missing')
if (!/ lines=120 /.test(initial)) fail('legacy listing lines missing: ' + initial)
function checkEdge(n, end, desc) {
  const s = step(n)
  const delta = end ? 1073741824 : -1073741824
  any(s.reqs, new RegExp('op=dir .*"action":"move","delta":' + delta + ',"view":"view-\\d+"$'), desc + ' dir move')
  const listing = last(s.listings, / path=many /, desc + ' listing')
  const cursor = Number(listing.match(/ cursor=(\d+) /)[1])
  if (cursor !== (end ? 119 : 0)) fail(desc + ' cursor ' + cursor)
  if (end && !/ selection=many\/f119\.txt /.test(listing)) fail(desc + ' last selection wrong')
  if (!end && !/ selection=many\/f000\.txt /.test(listing)) fail(desc + ' top selection wrong')
  const pane = last(s.panes, / pane=pane-\d+ first_line=(\d+) .* rows=(\d+) /, desc + ' pane')
  const first = Number(pane.match(/ first_line=(\d+) /)[1])
  const rows = Number(pane.match(/ rows=(\d+) /)[1])
  const maxScroll = Math.max(0, 120 - (rows > 1 ? rows : 1))
  if (first !== (end ? maxScroll : 0))
    fail(desc + ' first_line ' + first + ' != ' + (end ? maxScroll : 0))
}
checkEdge(1, true, 'key A->')
checkEdge(2, false, 'key A-<')
checkEdge(3, true, 'command buffer end')
any(step(3).commands, /command="buffer end" source=direct context=service ok=1/, 'buffer end command log')
checkEdge(4, false, 'command buffer start')
any(step(4).commands, /command="buffer start" source=direct context=service ok=1/, 'buffer start command log')
console.log('  bufkeys Dir legacy cursor/first_line edge+commands PASS')
NODE

# ---- Dir empty listing: edge keys safe/no failure
cat >"$TMP/prep-empty.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"empty","base":"workspace"}}
EOF
run_agent empty <"$TMP/prep-empty.jsonl"
cat >"$TMP/empty-script.txt" <<'EOF'
key A->
key A-<
EOF
run_host empty 800 300 --windowed-view --script "$TMP/empty-script.txt"
node - "$TMP/empty.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: bufkeys empty ' + msg); process.exit(1) }
if (lines.some(l => l.startsWith('info script_step ') && / response_ok=0 /.test(l)))
  fail('empty listing step rejected')
const stepLines = lines.filter(l => l.startsWith('info script_step '))
if (stepLines.length !== 2) fail('empty listing expected 2 script steps')
for (const l of stepLines) {
  if (!/ response_ok=1 /.test(l)) fail('empty listing step response not ok: ' + l)
  if (!/ active_kind=listing active_title="Dir empty"/.test(l)) fail('empty listing title mismatch: ' + l)
}
const reqs = lines.filter(l => l.startsWith('info window_request ') && /op=dir .*"action":"move"/.test(l))
if (reqs.length !== 2) fail('empty listing expected 2 move requests, got ' + reqs.length)
const listings = lines.filter(l => l.startsWith('info service_listing ') && / path=empty /.test(l))
const tail = listings[listings.length - 1] || ''
if (!/ cursor=0 /.test(tail) || !/ entries=0 /.test(tail) || !/ line_count=1 /.test(tail))
  fail('empty listing final state wrong: ' + tail)
const panes = lines.filter(l => l.startsWith('info service_pane '))
const pane = panes[panes.length - 1] || ''
if (!/ first_line=0 /.test(pane)) fail('empty listing pane scrolled: ' + pane)
console.log('  bufkeys Dir empty listing safe PASS')
NODE

# ---- Code (windowed): absolute y max/0, selection row unchanged, overlay cmds
cat >"$TMP/prep-code.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"code-row","action":"select","session":"ses_buf","index":2}}
{"op":"raw","request":{"op":"focus","session":"ses_buf"}}
{"op":"raw","request":{"op":"view-scroll","session":"ses_buf","y":0}}
EOF
run_agent code <"$TMP/prep-code.jsonl"
cat >"$TMP/code-script.txt" <<'EOF'
key A->
key A-<
key End
key Home
key M->
key M-<
command open buffer end
command submit
command open buffer start
command submit
EOF
run_host code 800 300 --windowed-view --script "$TMP/code-script.txt"
node - "$TMP/code.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], commands: [], overlays: [], panes: [], windows: [], externals: [], rows: [] }
}
function fail(msg) { console.error('test: bufkeys code ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_window ')) pending.windows.push(line)
  else if (line.startsWith('info service_external ')) pending.externals.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.rows.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function last(list, re, desc) {
  for (let i = list.length - 1; i >= 0; i--)
    if (re.test(list[i])) return list[i]
  fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function any(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const firstWin = last(step(1).windows, / line_count=(\d+) /, 'code window line_count')
const total = Number(firstWin.match(/ line_count=(\d+) /)[1])
const firstPane = last(step(1).panes, / pane=pane-\d+ first_line=(\d+) .* rows=(\d+) /, 'code pane')
const rows = Number(firstPane.match(/ rows=(\d+) /)[1])
const serviceMaxScroll = Math.max(0, total - (rows > 1 ? rows : 1))
const hostMaxScroll = Math.max(0, total - (rows > 2 ? rows - 1 : 1))
if (!(serviceMaxScroll > 0)) fail('code transcript does not exceed viewport')
const selection = last(step(1).rows, / selection_row=(\d+) /, 'code selection row')
const selId = selection.match(/ selection_row_id=(\S+) /)[1]
if (!/ selection_row=2 /.test(selection)) fail('code initial selection row not 2')
function checkEdge(n, end, desc) {
  const s = step(n)
  const y = end ? hostMaxScroll : 0
  any(s.reqs, new RegExp('op=view-scroll .*"pane":"pane-\\d+","y":' + y + '$'), desc + ' view-scroll y=' + y)
  none(s.reqs, /"dy":/, desc + ' relative scroll')
  none(s.reqs, /op=code-row/, desc + ' code-row change')
  const pane = last(s.panes, / pane=pane-\d+ first_line=(\d+) /, desc + ' pane')
  const wantFirst = end ? serviceMaxScroll : 0
  if (Number(pane.match(/ first_line=(\d+) /)[1]) !== wantFirst)
    fail(desc + ' first_line != ' + wantFirst + ': ' + pane)
  const row = last(s.rows, / selection_row=(\d+) /, desc + ' row cursor')
  if (!/ selection_row=2 /.test(row) || !row.includes(' selection_row_id=' + selId + ' '))
    fail(desc + ' selection row changed: ' + row)
}
checkEdge(1, true, 'key A->')
checkEdge(2, false, 'key A-<')
checkEdge(3, true, 'key End')
checkEdge(4, false, 'key Home')
checkEdge(5, true, 'key M->')
checkEdge(6, false, 'key M-<')
any(step(7).overlays, /execute_overlay active=1 kind=execute needle="buffer end" count=1 selection=0 command="buffer end" results="buffer end"/, 'buffer end overlay')
any(step(8).commands, /command="buffer end" source=prompt context=service ok=1/, 'buffer end overlay command')
checkEdge(8, true, 'overlay buffer end')
any(step(9).overlays, /execute_overlay active=1 kind=execute needle="buffer start" count=1 selection=0 command="buffer start" results="buffer start"/, 'buffer start overlay')
any(step(10).commands, /command="buffer start" source=prompt context=service ok=1/, 'buffer start overlay command')
checkEdge(10, false, 'overlay buffer start')
console.log('  bufkeys Code windowed y=max/0 + selection unchanged + commands PASS')
NODE

# ---- Code (legacy): absolute y max/0 and selection unchanged
cat >"$TMP/prep-codeleg.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"code-row","action":"select","session":"ses_buf","index":1}}
{"op":"raw","request":{"op":"focus","session":"ses_buf"}}
{"op":"raw","request":{"op":"view-scroll","session":"ses_buf","y":0}}
EOF
run_agent codeleg <"$TMP/prep-codeleg.jsonl"
cat >"$TMP/codeleg-script.txt" <<'EOF'
key A->
key A-<
command run buffer end
command run buffer start
EOF
run_host codeleg 800 300 --script "$TMP/codeleg-script.txt"
node - "$TMP/codeleg.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], commands: [], panes: [], externals: [], rows: [] }
}
function fail(msg) { console.error('test: bufkeys code legacy ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_external ')) pending.externals.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.rows.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function last(list, re, desc) {
  for (let i = list.length - 1; i >= 0; i--)
    if (re.test(list[i])) return list[i]
  fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function any(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
const ext = last(step(1).externals, / lines=(\d+) /, 'legacy code external')
const total = Number((ext.match(/ line_count=(\d+) /) || ext.match(/ lines=(\d+) /))[1])
if (!(total > 0)) fail('legacy code line count missing: ' + ext)
const firstPane = last(step(1).panes, / pane=pane-\d+ first_line=(\d+) .* rows=(\d+) /, 'legacy code pane')
const rows = Number(firstPane.match(/ rows=(\d+) /)[1])
const serviceMaxScroll = Math.max(0, total - (rows > 1 ? rows : 1))
const hostMaxScroll = Math.max(0, total - (rows > 2 ? rows - 1 : 1))
if (!(serviceMaxScroll > 0)) fail('legacy code transcript does not exceed viewport')
const selection = last(step(1).rows, / selection_row=(\d+) /, 'legacy code selection')
const selId = selection.match(/ selection_row_id=(\S+) /)[1]
if (!/ selection_row=1 /.test(selection)) fail('legacy code initial selection row not 1')
function checkEdge(n, end, desc) {
  const s = step(n)
  const y = end ? hostMaxScroll : 0
  any(s.reqs, new RegExp('op=view-scroll .*"pane":"pane-\\d+","y":' + y + '$'), desc + ' view-scroll y=' + y)
  const pane = last(s.panes, / pane=pane-\d+ first_line=(\d+) /, desc + ' pane')
  const wantFirst = end ? serviceMaxScroll : 0
  if (Number(pane.match(/ first_line=(\d+) /)[1]) !== wantFirst)
    fail(desc + ' first_line != ' + wantFirst + ': ' + pane)
  const row = last(s.rows, / selection_row=(\d+) /, desc + ' row cursor')
  if (!/ selection_row=1 /.test(row) || !row.includes(' selection_row_id=' + selId + ' '))
    fail(desc + ' selection row changed: ' + row)
}
checkEdge(1, true, 'key A->')
checkEdge(2, false, 'key A-<')
checkEdge(3, true, 'command buffer end')
any(step(3).commands, /command="buffer end" source=direct context=service ok=1/, 'buffer end command log')
checkEdge(4, false, 'command buffer start')
any(step(4).commands, /command="buffer start" source=direct context=service ok=1/, 'buffer start command log')
console.log('  bufkeys Code legacy y=max/0 + selection unchanged + commands PASS')
NODE

# ---- bare core mode: keys/aliases + execute overlay command
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-bufkeys \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 300 \
  "$WORK/corebuf.txt" \
  --send-key 'A->' \
  --send-key A-x --send-key b --send-key u --send-key f --send-key f \
  --send-key e --send-key r --send-key Space --send-key s --send-key t \
  --send-key a --send-key r --send-key t --send-key Enter \
  --send-key End --send-key 'M-<' --send-key 'M->' --send-key Home \
  >"$TMP/core.out" 2>"$TMP/core.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: bufkeys core host exited $rc" >&2
  cat "$TMP/core.out" "$TMP/core.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TMP/core.err" || {
  echo "test: bufkeys core host missing ready stage" >&2
  cat "$TMP/core.err" >&2 || true
  exit 1
}
node - "$TMP/core.out" "$WORK/corebuf.txt" <<'NODE'
const Fs = require('fs')
const out = Fs.readFileSync(process.argv[2], 'utf8')
const size = Fs.statSync(process.argv[3]).size
function fail(msg) { console.error('test: bufkeys core ' + msg); process.exit(1) }
const inputs = out.split('\n').filter(l => l.startsWith('info core input='))
const expect = [
  [ 'key', 'buffer end', size ],
  [ 'command', 'buffer start', 0 ],
  [ 'key', 'buffer end', size ],
  [ 'key', 'buffer start', 0 ],
  [ 'key', 'buffer end', size ],
  [ 'key', 'buffer start', 0 ]
]
if (inputs.length < expect.length)
  fail('core input count ' + inputs.length + ' < ' + expect.length + ': ' + JSON.stringify(inputs))
let at = 0
for (const [ what, cmd, point ] of expect) {
  let found = -1
  for (let i = at; i < inputs.length; i++) {
    const l = inputs[i]
    if (l.includes(' input=' + what + ' ') && l.includes('command="' + cmd + '"') &&
        l.includes(' point=' + point + ' ') && l.includes(' ok=1 ')) {
      found = i
      break
    }
  }
  if (found < 0) fail('core missing ' + what + ' ' + cmd + ' point=' + point + ' after ' + at + ': ' + JSON.stringify(inputs))
  at = found + 1
}
if (!out.includes('info host_command kind=execute command="buffer start" source=prompt context=core ok=1'))
  fail('core execute overlay buffer start log missing')
if (!out.includes('info host_command kind=execute command="buffer start" source=direct context=core ok=1') &&
    !out.includes('info host_prompt_result kind=execute action=submit command="buffer start" ok=1 source=prompt context=core result=ok'))
  fail('core execute overlay buffer start prompt result missing')
console.log('  bufkeys core keys/aliases + execute overlay command PASS')
NODE

# Token must not leak into outputs/logs.
for f in "$TMP"/*.out "$TMP"/*.err "$TMP"/svc.* "$TMP"/agent-* "$TMP"/fixture.jsonl; do
  [ -f "$f" ] || continue
  if grep -Fq "$TOKEN_VALUE" "$f"; then
    echo "test: bufkeys capability token leaked into $f" >&2
    exit 1
  fi
done

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: bufkeys context died after host detach" >&2
  exit 1
}
cat >"$TMP/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  --session ses_bufkeys_quit <"$TMP/quit.jsonl" \
  >"$TMP/quit.out" 2>"$TMP/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: bufkeys service quit exit want 0 got $rc" >&2
  cat "$TMP/svc.err" >&2 || true
  exit 1
fi
if [ -e "$SOCK" ] || [ -e "$TOKEN" ]; then
  echo "test: bufkeys service cleanup incomplete" >&2
  exit 1
fi
echo "test: PASS host buffer start/end keys+commands editable/Dir/Code/core under Weston"
