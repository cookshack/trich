#!/bin/sh
# fast: 0 (contains shared-service 1MiB/10MiB windowed stress; skipped only by --fast)
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T22 host windowed view consumption (opt-in --windowed-view) + legacy
# fallback under headless Weston: flag validation, negotiation/logs, fake
# legacy fallback, fake old-service view-point no-op, small windowed PPM ==
# legacy, 1MiB/20k open/scroll/edit/save byte-exact window/revision/dirty,
# 1MiB UTF-8 long-line clip/PPM/save, invalid UTF-8/NUL/control sanitization,
# 10MiB/200k stress bounded payload/RSS vs legacy 1MiB, cursor follow/no snap,
# pointer click via view-point, Dir/Code offscreen selection/action paths,
# multi-pane/tab/focus independent windows/inactive metadata/budget truncation
# with view-range gap fill, additive logs and token non-leak.
M7T22_DIR="$TMP/m7t22"
M7T22_RUNTIME="$M7T22_DIR/runtime"
M7T22_WORK="$M7T22_DIR/work"
M7T22_SOCK="$M7T22_RUNTIME/context.sock"
M7T22_TOKEN="$M7T22_RUNTIME/token"
M7T22_FIXTURE="$M7T22_DIR/m7t22.events.jsonl"
M7T22_STEPS="$M7T22_DIR/steps"
mkdir -p "$M7T22_RUNTIME" "$M7T22_WORK/many" "$M7T22_STEPS"
chmod 700 "$M7T22_RUNTIME"

node - "$M7T22_WORK" "$M7T22_DIR" "$M7T22_FIXTURE" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ work, dir, fixture ] = process.argv.slice(2)

Fs.writeFileSync(Path.join(work, 'small.txt'), 'alpha\nbeta\ngamma\ndelta\n')
Fs.writeFileSync(Path.join(work, 'click.txt'), '\tfoo\naébc\n')
Fs.writeFileSync(Path.join(work, 'parser.go'),
  Array.from({ length: 600 }, (_, i) => 'line ' + (i + 1)).join('\n') + '\n')

const utf8 = 'é'.repeat(500000) + 'XYZ'
Fs.writeFileSync(Path.join(work, 'longutf8.txt'), utf8)
Fs.writeFileSync(Path.join(dir, 'longutf8.base'), utf8)

const control = Buffer.concat([
  Buffer.from('clean line\n'),
  Buffer.from('pre'), Buffer.from([ 0x00 ]), Buffer.from('A'),
  Buffer.from([ 0x01 ]), Buffer.from('B'), Buffer.from([ 0x1f ]),
  Buffer.from('C'), Buffer.from([ 0x7f ]), Buffer.from('D'),
  Buffer.from([ 0xff ]), Buffer.from('E\n'),
  Buffer.from('tail line\n')
])
Fs.writeFileSync(Path.join(work, 'control.txt'), control)
Fs.writeFileSync(Path.join(dir, 'control.base'), control)

Fs.writeFileSync(Path.join(work, 'small50.txt'),
  Array.from({ length: 50 }, (_, i) => 'row ' + String(i).padStart(2, '0') + ' abcdef').join('\n') + '\n')

function makeBig(file, totalBytes, linesCount) {
  const newlines = linesCount - 1
  const contentBytes = totalBytes - newlines
  const base = Math.floor(contentBytes / linesCount)
  const extra = contentBytes - base * linesCount
  const parts = []
  const offsets = []
  let off = 0
  for (let i = 0; i < linesCount; i++) {
    const prefix = 'line ' + String(i).padStart(6, '0') + ' '
    const len = base + (i < extra ? 1 : 0)
    let body = prefix.slice(0, len)
    if (body.length < len)
      body += 'x'.repeat(len - body.length)
    offsets.push(off)
    parts.push(body)
    off += body.length + (i + 1 < linesCount ? 1 : 0)
  }
  const text = parts.join('\n')
  if (Buffer.byteLength(text) !== totalBytes)
    throw new Error('size mismatch for ' + file)
  Fs.writeFileSync(Path.join(work, file), text)
  return offsets
}
const big1 = makeBig('big1.txt', 1048576, 20000)
const big10 = makeBig('big10.txt', 10 * 1048576, 200000)
Fs.writeFileSync(Path.join(dir, 'big1.offset'), String(big1[12000]))
Fs.writeFileSync(Path.join(dir, 'big10.offset'), String(big10[99999]))
Fs.copyFileSync(Path.join(work, 'big1.txt'), Path.join(dir, 'big1.base'))
Fs.copyFileSync(Path.join(work, 'big10.txt'), Path.join(dir, 'big10.base'))

for (let i = 0; i < 120; i++)
  Fs.writeFileSync(Path.join(work, 'many', 'f' + String(i).padStart(3, '0') + '.txt'),
    'content ' + i + '\n')

for (let k = 1; k <= 6; k++) {
  const lines = []
  for (let i = 0; i < 200; i++)
    lines.push('F' + k + ' line ' + String(i).padStart(3, '0') + ' ' + 'x'.repeat(4000))
  Fs.writeFileSync(Path.join(work, 'long' + k + '.txt'), lines.join('\n') + '\n')
}

const events = [
  { type: 'server.connected', data: {} },
  { type: 'session.created', data: { sessionID: 'ses_off', title: 'Offscreen code', agent: 'build' } },
  { type: 'session.execution.started', data: { sessionID: 'ses_off' } },
  { type: 'session.tool.called', data: { sessionID: 'ses_off', assistantMessageID: 'msg1', id: 'call_big', name: 'bash', input: { command: 'seq 90' } } },
  { type: 'session.tool.success', data: { sessionID: 'ses_off', assistantMessageID: 'msg1', id: 'call_big', name: 'bash', content: [ { type: 'text', text: Array.from({ length: 90 }, (_, i) => 'line ' + i + ' of output').join('\n') } ] } },
  { type: 'session.tool.called', data: { sessionID: 'ses_off', assistantMessageID: 'msg1', id: 'call_edge', name: 'edit', input: { filePath: 'parser.go' } } },
  { type: 'session.tool.success', data: { sessionID: 'ses_off', assistantMessageID: 'msg1', id: 'call_edge', name: 'edit', content: [ { type: 'text', text: 'Updated parser.go' } ], metadata: { filePath: 'parser.go', diff: '@@ -500 +500 @@\n-oldX\n+newX' } } }
]
Fs.writeFileSync(fixture, events.map(e => JSON.stringify(e)).join('\n') + '\n')
NODE

M7T22_BIG1_OFFSET=$(cat "$M7T22_DIR/big1.offset")
M7T22_BIG10_OFFSET=$(cat "$M7T22_DIR/big10.offset")

# A tiny read-only protocol query helper for test evidence (legacy/windowed
# view response bytes and window lines), never used by the host itself.
cat >"$M7T22_DIR/svc-view.mjs" <<'EOF'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, mode ] = process.argv.slice(2)
const token = Fs.readFileSync(tokenFile, 'utf8').trim()
const s = Net.createConnection(sock)
let buf = ''
const send = (obj) => s.write(JSON.stringify(obj) + '\n')
const hello = { v: 1, id: 'hello', op: 'hello', protocol: 'trich-context', protocol_version: 1,
  source: 'window', actor: 'window', role: 'edit', token }
if (mode === 'windowed') {
  hello.capabilities = [ 'view-window-v1', 'view-only-events' ]
  hello.view_schema = 2
}
const timer = setTimeout(() => { console.error('timeout'); process.exit(1) }, 15000)
s.on('connect', () => { send(hello) })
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
      send({ v: 1, id: 'v1', op: 'view', source: 'window', actor: 'window' })
    } else if (msg.id === 'v1') {
      clearTimeout(timer)
      Fs.writeSync(1, line + '\n')
      s.end()
      process.exit(0)
    }
  }
})
s.on('error', (err) => { console.error(String(err)); process.exit(1) })
EOF

# Windowed protocol prep helper: sends raw agent requests with negotiated
# view_schema 2/view-only hello so prep responses stay bounded (no full-text
# legacy snapshots) after large buffers are open.
cat >"$M7T22_DIR/svc-ops.mjs" <<'EOF'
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
  const req = { ...ops[next], v: 1, id, source: 'agent', actor: 'm7t22-prep' }
  send(req)
}
s.on('connect', () => {
  send({ v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, source: 'agent', actor: 'm7t22-prep',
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
      if (!msg.ok) fail('hello failed: ' + JSON.stringify(msg))
      sendNext()
      continue
    }
    if (typeof msg.id === 'string' && msg.id.startsWith('c')) {
      Fs.writeSync(1, line + '\n')
      if (!msg.ok) fail('prep op failed: ' + JSON.stringify(msg))
      next++
      sendNext()
    }
  }
})
s.on('error', (err) => fail(String(err)))
EOF

# Invalid/no-socket --windowed-view forms rejected before display setup.
set +e
"$BIN" --windowed-view --exit-after-ready >"$M7T22_DIR/flag-nosocket.out" 2>"$M7T22_DIR/flag-nosocket.err"
m7t22_flag_rc1=$?
"$BIN" --windowed-view=1 --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" --exit-after-ready >"$M7T22_DIR/flag-invalid.out" 2>"$M7T22_DIR/flag-invalid.err"
m7t22_flag_rc2=$?
"$BIN" --windowed-view bad --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" --exit-after-ready >"$M7T22_DIR/flag-value.out" 2>"$M7T22_DIR/flag-value.err"
m7t22_flag_rc3=$?
set -e
if [ "$m7t22_flag_rc1" -eq 0 ] || ! grep -q 'client options require --socket' "$M7T22_DIR/flag-nosocket.err"; then
  echo "test: M7-T22 --windowed-view without --socket not rejected" >&2
  cat "$M7T22_DIR/flag-nosocket.err" >&2 || true
  exit 1
fi
if [ "$m7t22_flag_rc2" -eq 0 ] || ! grep -q 'invalid --windowed-view value' "$M7T22_DIR/flag-invalid.err"; then
  echo "test: M7-T22 --windowed-view=1 not rejected" >&2
  cat "$M7T22_DIR/flag-invalid.err" >&2 || true
  exit 1
fi
if [ "$m7t22_flag_rc3" -eq 0 ] || ! grep -q 'invalid --windowed-view value\|FILE is not used with --socket' "$M7T22_DIR/flag-value.err"; then
  echo "test: M7-T22 --windowed-view bad not rejected" >&2
  cat "$M7T22_DIR/flag-value.err" >&2 || true
  exit 1
fi

# Main real-service section for M7-T22.
PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket --runtime-dir "$M7T22_RUNTIME" \
  --work "$M7T22_WORK" --context-id ctx-host-m7t22 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T22_FIXTURE" \
  >"$M7T22_DIR/svc.out" 2>"$M7T22_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T22_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T22 socket service exited early" >&2
    cat "$M7T22_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T22_SOCK" ] || {
  echo "test: M7-T22 context socket did not appear" >&2
  cat "$M7T22_DIR/svc.err" >&2 || true
  exit 1
}
M7T22_TOKEN_VALUE=$(cat "$M7T22_TOKEN")

m7t22_agent() {
  name=$1
  shift
  set +e
  node "$M7T22_DIR/svc-ops.mjs" "$M7T22_SOCK" "$M7T22_TOKEN" "$@" \
    >"$M7T22_DIR/agent-$name.out" 2>"$M7T22_DIR/agent-$name.err"
  m7t22_arc=$?
  set -e
  if [ "$m7t22_arc" -ne 0 ] || ! grep -q '"ok":true' "$M7T22_DIR/agent-$name.out"; then
    echo "test: M7-T22 agent prep $name failed rc=$m7t22_arc" >&2
    cat "$M7T22_DIR/agent-$name.out" "$M7T22_DIR/agent-$name.err" >&2 || true
    tail -20 "$M7T22_DIR/svc.err" >&2 || true
    exit 1
  fi
}

run_m7t22_host() {
  name=$1
  w=$2
  h=$3
  shift 3
  m7t22_out="$M7T22_DIR/$name.out"
  m7t22_err="$M7T22_DIR/$name.err"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 40 "$BIN" --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" \
    --role edit --exit-after-ready --width "$w" --height "$h" "$@" \
    >"$m7t22_out" 2>"$m7t22_err"
  m7t22_rc=$?
  set -e
  if [ "$m7t22_rc" -ne 0 ]; then
    echo "test: M7-T22 host $name exited $m7t22_rc" >&2
    cat "$m7t22_out" "$m7t22_err" >&2 || true
    tail -40 "$M7T22_DIR/svc.err" >&2 || true
    exit 1
  fi
  if ! grep -q '^stage ready ' "$m7t22_err"; then
    echo "test: M7-T22 host $name missing ready stage" >&2
    cat "$m7t22_err" >&2 || true
    exit 1
  fi
}

# ---- small windowed PPM == legacy + default legacy unchanged + view-only logs
cat >"$M7T22_DIR/prep-small.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-file","path":"small.txt","line":1,"col":1}}
EOF
m7t22_agent small <"$M7T22_DIR/prep-small.jsonl"
run_m7t22_host small-legacy 800 300 --ppm "$M7T22_DIR/small-legacy.ppm"
run_m7t22_host small-windowed 800 300 --windowed-view --ppm "$M7T22_DIR/small-windowed.ppm"
cat >"$M7T22_DIR/small-point.txt" <<'EOF'
point 2
EOF
run_m7t22_host small-windowed-point 800 300 --windowed-view \
  --script "$M7T22_DIR/small-point.txt" --ppm "$M7T22_DIR/small-windowed-point.ppm"
grep -q '^info service_window mode=windowed schema=2 view_only=1$' "$M7T22_DIR/small-windowed.out" || {
  echo "test: M7-T22 windowed negotiation log missing" >&2
  grep 'service_window' "$M7T22_DIR/small-windowed.out" | head -5 >&2 || true
  exit 1
}
if grep -q '^info service_window' "$M7T22_DIR/small-legacy.out"; then
  echo "test: M7-T22 default legacy emitted windowed logs" >&2
  exit 1
fi
if grep -q '^info service_event .* state=' "$M7T22_DIR/small-legacy.out"; then
  echo "test: M7-T22 legacy service_event unexpectedly logged state/frame flags" >&2
  exit 1
fi
grep -q '^info service_window pane=pane-[0-9]* active=1 view=view-[0-9]* start_line=0 ' "$M7T22_DIR/small-windowed.out" || {
  echo "test: M7-T22 windowed service_window pane log missing" >&2
  grep 'service_window' "$M7T22_DIR/small-windowed.out" | head -5 >&2 || true
  exit 1
}
grep -q '^info service_render missing=0 payload=' "$M7T22_DIR/small-windowed.out" || {
  echo "test: M7-T22 service_render log missing" >&2
  exit 1
}
grep -q '^info service_event .* state=0 frame=0$' "$M7T22_DIR/small-windowed-point.out" || {
  echo "test: M7-T22 view-only update state/frame=0 log missing" >&2
  grep '^info service_event ' "$M7T22_DIR/small-windowed-point.out" | tail -5 >&2 || true
  exit 1
}
if ! cmp -s "$M7T22_DIR/small-legacy.ppm" "$M7T22_DIR/small-windowed.ppm"; then
  echo "test: M7-T22 small windowed first frame PPM differs from legacy" >&2
  exit 1
fi
check_ppm_ink "$M7T22_DIR/small-legacy.ppm" 800 300 100
check_ppm_ink "$M7T22_DIR/small-windowed.ppm" 800 300 100

# ---- 1MiB / 20k lines open/scroll middle+bottom/point/edit/save byte-exact
cat >"$M7T22_DIR/big1-script.txt" <<EOF
open-file big1.txt 10000 1
scroll 5000
scroll 100000
point $M7T22_BIG1_OFFSET
text X
save
EOF
run_m7t22_host big1 800 300 --windowed-view \
  --script "$M7T22_DIR/big1-script.txt" --ppm "$M7T22_DIR/big1.ppm"
if grep -q 'response_ok=0' "$M7T22_DIR/big1.out"; then
  echo "test: M7-T22 1MiB script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$M7T22_DIR/big1.out" >&2 || true
  exit 1
fi
M7T22_DIR="$M7T22_DIR" M7T22_BIG1_OFFSET="$M7T22_BIG1_OFFSET" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
const offset = Number(process.env.M7T22_BIG1_OFFSET)
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const base = Fs.readFileSync(Path.join(dir, 'big1.base'))
const got = Fs.readFileSync(Path.join(dir, 'work', 'big1.txt'))
const expected = Buffer.concat([ base.subarray(0, offset), Buffer.from('X'), base.subarray(offset) ])
if (Buffer.compare(got, expected) !== 0)
  fail('1MiB edited/saved bytes differ from byte-exact expected')
if (got.length !== base.length + 1)
  fail('1MiB saved size ' + got.length + ' != ' + (base.length + 1))
const out = Fs.readFileSync(Path.join(dir, 'big1.out'), 'utf8')
const windows = out.split('\n').filter(l => l.startsWith('info service_window pane='))
const parsed = windows.map(l => {
  const f = {}
  for (const p of l.split(' ')) {
    const i = p.indexOf('=')
    if (i > 0) f[p.slice(0, i)] = p.slice(i + 1)
  }
  return f
})
const big = parsed.filter(f => Number(f.line_count) === 20000)
if (!big.length) fail('1MiB service_window line_count=20000 missing')
if (!big.every(f => Number(f.payload) <= 8192))
  fail('1MiB window payload unbounded: ' + JSON.stringify(big.map(f => f.payload)))
const mid = big.find(f => {
  const s = Number(f.start_line)
  return s <= 9999 && s + Number(f.lines) > 9999
})
if (!mid) fail('1MiB open-file line jump window around line 9999 missing')
if (!mid.has_window || mid.has_window !== '1' || mid.truncated !== '0')
  fail('1MiB open window flags wrong: ' + JSON.stringify(mid))
const bottom = big.find(f => Number(f.start_line) >= 19000)
if (!bottom) fail('1MiB bottom scroll window start_line missing')
const jump = big.find(f => Number(f.start_line) >= 11900 && Number(f.start_line) <= 12100)
if (!jump) fail('1MiB set-point reveal window around line 12000 missing')
const revText = big.find(f => Number(f.dirty_from_line) === 12000)
if (!revText) fail('1MiB text edit dirty_from_line=12000 window missing')
const revBefore = Number(revText.content_revision)
const afterSave = big[big.length - 1]
if (Number(afterSave.dirty_from_line) !== -1)
  fail('1MiB save did not clear dirty_from_line: ' + JSON.stringify(afterSave))
if (Number(afterSave.content_revision) !== revBefore)
  fail('1MiB save with unchanged content changed content_revision')
if (!(revBefore > 0)) fail('1MiB content_revision missing')
const renders = out.split('\n').filter(l => l.startsWith('info service_render '))
if (!renders.length) fail('1MiB service_render logs missing')
for (const l of renders) {
  const m = l.match(/missing=(\d+) payload=(\d+)/)
  if (!m || Number(m[1]) !== 0 || Number(m[2]) > 8192)
    fail('1MiB service_render payload/missing unbounded: ' + l)
}
if (!/info service_reveal kind=cursor .* target=9999 /m.test(out))
  fail('1MiB open-file line jump reveal missing')
if (!/info service_reveal kind=cursor .* target=12000 /m.test(out))
  fail('1MiB set-point reveal missing')
if ((out.match(/^info service_reveal kind=cursor /mg) || []).length !== 2)
  fail('1MiB reveals beyond open/point (scroll snapped?)')
if (!/info window_request .* op=view-scroll .*"pane":"pane-\d+","y":9995\b/.test(out) &&
    !/info window_request .* op=view-scroll .*"pane":"pane-\d+","y":\d+/.test(out))
  fail('1MiB reveal view-scroll absolute y request missing')
if (!/info service_event .* state=0 frame=0/m.test(out))
  fail('1MiB updates lacked view-only state=0 frame=0 logs')
console.log('  m7t22 1MiB byte-exact/window/revision/dirty/reveal assertions PASS')
NODE

# Legacy view response payload for the same 1MiB state (external test probe).
node "$M7T22_DIR/svc-view.mjs" "$M7T22_SOCK" "$M7T22_TOKEN" legacy \
  >"$M7T22_DIR/legacy-big1-view.json"
M7T22_LEGACY_BIG1_VIEW_BYTES=$(wc -c <"$M7T22_DIR/legacy-big1-view.json")
if [ "$M7T22_LEGACY_BIG1_VIEW_BYTES" -lt 1000000 ]; then
  echo "test: M7-T22 legacy 1MiB view response unexpectedly small: $M7T22_LEGACY_BIG1_VIEW_BYTES" >&2
  exit 1
fi

# ---- 1MB UTF-8 long line clipped ellipsis + byte-exact edit/save + PPM ink
cat >"$M7T22_DIR/longutf8-script.txt" <<'EOF'
open-file longutf8.txt 1 1
text X
save
EOF
run_m7t22_host longutf8 800 300 --windowed-view \
  --script "$M7T22_DIR/longutf8-script.txt" --ppm "$M7T22_DIR/longutf8.ppm"
if grep -q 'response_ok=0' "$M7T22_DIR/longutf8.out"; then
  echo "test: M7-T22 long UTF-8 script rejected an action" >&2
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const base = Fs.readFileSync(Path.join(dir, 'longutf8.base'))
const got = Fs.readFileSync(Path.join(dir, 'work', 'longutf8.txt'))
const expected = Buffer.concat([ Buffer.from('X'), base ])
if (Buffer.compare(got, expected) !== 0)
  fail('1MB UTF-8 long-line saved bytes not byte-exact')
const out = Fs.readFileSync(Path.join(dir, 'longutf8.out'), 'utf8')
const m = out.match(/^info service_window pane=.* view=.* start_line=0 lines=1 line_count=1 content_revision=\d+ dirty_from_line=-?\d+ truncated=1 truncated_lines=1 truncated_window=0 limits=256\/4096\/262144\/4 has_window=1 payload=(\d+)$/m)
if (!m) fail('long UTF-8 truncated window flags missing')
const payload = Number(m[1])
if (payload < 4000 || payload > 4100)
  fail('long UTF-8 window payload not capped near 4KiB: ' + payload)
const renders = out.split('\n').filter(l => l.startsWith('info service_render '))
if (!renders.some(l => /missing=0 payload=\d+/.test(l)))
  fail('long UTF-8 render log missing')
console.log('  m7t22 long UTF-8 truncation/save payload=' + payload + ' PASS')
NODE
check_ppm_ink "$M7T22_DIR/longutf8.ppm" 800 300 500
node "$M7T22_DIR/svc-view.mjs" "$M7T22_SOCK" "$M7T22_TOKEN" windowed \
  >"$M7T22_DIR/windowed-longutf8-view.json"
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const res = JSON.parse(Fs.readFileSync(Path.join(dir, 'windowed-longutf8-view.json'), 'utf8'))
const view = res.view
if (!view || view.view_schema !== 2) fail('windowed view probe schema != 2')
if (view.buffer && Object.prototype.hasOwnProperty.call(view.buffer, 'text'))
  fail('windowed view includes buffer.text')
const entry = view.views.find(e => e.buffer && e.buffer.name === 'longutf8.txt')
if (!entry || !entry.window) fail('longutf8 window entry missing')
if (!entry.window.lines.length || !entry.window.lines[0].endsWith('\u2026'))
  fail('longutf8 window line does not end with ellipsis')
if (Buffer.byteLength(entry.window.lines[0]) > 4096)
  fail('longutf8 window line exceeds 4096 bytes')
if (entry.window.truncated_lines !== 1 || entry.window.line_count !== 1)
  fail('longutf8 window flags wrong: ' + JSON.stringify(entry.window))
NODE

# ---- invalid UTF-8 / NUL / control sanitization + byte-exact edit/save
cat >"$M7T22_DIR/control-script.txt" <<'EOF'
open-file control.txt 1 1
text X
save
EOF
run_m7t22_host control 800 300 --windowed-view \
  --script "$M7T22_DIR/control-script.txt" --ppm "$M7T22_DIR/control.ppm"
if grep -q 'response_ok=0' "$M7T22_DIR/control.out"; then
  echo "test: M7-T22 control-byte script rejected an action" >&2
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const base = Fs.readFileSync(Path.join(dir, 'control.base'))
const got = Fs.readFileSync(Path.join(dir, 'work', 'control.txt'))
const expected = Buffer.concat([ Buffer.from('X'), base ])
if (Buffer.compare(got, expected) !== 0)
  fail('control-byte file save not byte-exact')
const out = Fs.readFileSync(Path.join(dir, 'control.out'), 'utf8')
if (!/info service_window .*truncated_lines=0 truncated_window=0/.test(out))
  fail('control-byte window unexpectedly byte-truncated')
const windows = out.split('\n').filter(l => l.startsWith('info service_window pane='))
const last = windows[windows.length - 1] || ''
const m = last.match(/payload=(\d+)/)
if (!m || Number(m[1]) < 30 || Number(m[1]) > 64)
  fail('control-byte window payload suggests NUL truncation: ' + last)
console.log('  m7t22 invalid/NUL/control sanitization payload=' + (m ? m[1] : '?') + ' PASS')
NODE
check_ppm_ink "$M7T22_DIR/control.ppm" 800 300 100

# ---- editable pointer click via view-point (UTF-8 cell + tab semantics)
cat >"$M7T22_DIR/click-script.txt" <<'EOF'
open-file click.txt 1 1
click active 1 2
click active 0 3
EOF
run_m7t22_host click 800 300 --windowed-view \
  --script "$M7T22_DIR/click-script.txt" --ppm "$M7T22_DIR/click.ppm"
if grep -q 'response_ok=0' "$M7T22_DIR/click.out"; then
  echo "test: M7-T22 pointer click script rejected an action" >&2
  cat "$M7T22_DIR/click.out" >&2 || true
  exit 1
fi
grep -q '^info windowed_click view=view-[0-9]* line=1 col=2 offset=8 ok=1$' "$M7T22_DIR/click.out" || {
  echo "test: M7-T22 view-point UTF-8 click offset/log missing" >&2
  grep 'windowed_click' "$M7T22_DIR/click.out" >&2 || true
  exit 1
}
grep -q '^info windowed_click view=view-[0-9]* line=0 col=3 offset=0 ok=1$' "$M7T22_DIR/click.out" || {
  echo "test: M7-T22 view-point tab click offset/log missing" >&2
  grep 'windowed_click' "$M7T22_DIR/click.out" >&2 || true
  exit 1
}
grep -q 'info window_event type=apply .*event=\["command","set-point","8"\]' "$M7T22_DIR/click.out" || {
  echo "test: M7-T22 view-point click did not send set-point 8" >&2
  grep 'window_event' "$M7T22_DIR/click.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=2 .*cursor_col=2 cursor_line=1$' "$M7T22_DIR/click.out" || {
  echo "test: M7-T22 click step 2 cursor line/col wrong" >&2
  grep 'script_step' "$M7T22_DIR/click.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=3 .*cursor_col=0 cursor_line=0$' "$M7T22_DIR/click.out" || {
  echo "test: M7-T22 click step 3 cursor line/col wrong" >&2
  grep 'script_step' "$M7T22_DIR/click.out" >&2 || true
  exit 1
}

# ---- cursor follow on type + no snap on wheel
cat >"$M7T22_DIR/small50-script.txt" <<'EOF'
open-file small50.txt 1 1
scroll 20
text Z
save
EOF
run_m7t22_host small50 800 300 --windowed-view \
  --script "$M7T22_DIR/small50-script.txt" --ppm "$M7T22_DIR/small50.ppm"
if grep -q 'response_ok=0' "$M7T22_DIR/small50.out"; then
  echo "test: M7-T22 cursor-follow script rejected an action" >&2
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const out = Fs.readFileSync(Path.join(dir, 'small50.out'), 'utf8')
const lines = out.split('\n')
const steps = []
let pending = { reqs: [], reveals: [], scrolls: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) pending.reqs.push(l)
  else if (l.startsWith('info service_reveal ')) pending.reveals.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line: l, ...pending }
      pending = { reqs: [], reveals: [], scrolls: [] }
    }
  }
}
if (!steps[1] || !steps[2] || !steps[3] || !steps[4])
  fail('small50 script steps missing')
if (steps[2].reveals.length)
  fail('wheel scroll step snapped/revealed: ' + JSON.stringify(steps[2].reveals))
if (!steps[2].reqs.some(l => /op=view-scroll .*"pane":"pane-\d+","dy":20$/.test(l)))
  fail('wheel scroll request missing dy=20')
if (!steps[3].reveals.some(l => /kind=cursor .*target=0 /.test(l)))
  fail('type at offscreen point did not reveal cursor to line 0')
if (!steps[3].reqs.some(l => /op=view-scroll .*"pane":"pane-\d+","y":0$/.test(l)))
  fail('type reveal did not send absolute y=0 view-scroll')
if (steps[4].reveals.length)
  fail('save unexpectedly revealed: ' + JSON.stringify(steps[4].reveals))
const base = Fs.readFileSync(Path.join(dir, 'work', 'small50.txt'))
if (base[0] !== 0x5a) fail('small50 type/save expected leading Z')
console.log('  m7t22 cursor-follow/no-snap assertions PASS')
NODE

# ---- 10MiB / 200k stress: timeout, bounded payload/RSS vs legacy 1MiB
cat >"$M7T22_DIR/big10-script.txt" <<'EOF'
open-file big10.txt 100000 1
scroll 50000
scroll 1000000
text X
save
EOF
cat >"$M7T22_DIR/legacy1-script.txt" <<'EOF'
open-file big1.txt 10000 1
EOF
m7t22_time_bin=/usr/bin/time
if [ ! -x "$m7t22_time_bin" ]; then
  m7t22_time_bin=$(command -v time || true)
fi
set +e
if [ -x "$m7t22_time_bin" ] && [ "$m7t22_time_bin" = "/usr/bin/time" ]; then
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    "$m7t22_time_bin" -v -o "$M7T22_DIR/legacy1.time" \
    timeout 30 "$BIN" --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" \
    --role edit --exit-after-ready --width 800 --height 300 \
    --script "$M7T22_DIR/legacy1-script.txt" \
    >"$M7T22_DIR/legacy1.out" 2>"$M7T22_DIR/legacy1.err"
  m7t22_legacy1_rc=$?
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    "$m7t22_time_bin" -v -o "$M7T22_DIR/win10.time" \
    timeout 30 "$BIN" --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" \
    --role edit --exit-after-ready --width 800 --height 300 \
    --windowed-view --script "$M7T22_DIR/big10-script.txt" \
    --ppm "$M7T22_DIR/big10.ppm" \
    >"$M7T22_DIR/win10.out" 2>"$M7T22_DIR/win10.err"
  m7t22_win10_rc=$?
else
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" \
    --role edit --exit-after-ready --width 800 --height 300 \
    --script "$M7T22_DIR/legacy1-script.txt" \
    >"$M7T22_DIR/legacy1.out" 2>"$M7T22_DIR/legacy1.err"
  m7t22_legacy1_rc=$?
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" \
    --role edit --exit-after-ready --width 800 --height 300 \
    --windowed-view --script "$M7T22_DIR/big10-script.txt" \
    --ppm "$M7T22_DIR/big10.ppm" \
    >"$M7T22_DIR/win10.out" 2>"$M7T22_DIR/win10.err"
  m7t22_win10_rc=$?
fi
set -e
if [ "$m7t22_legacy1_rc" -ne 0 ] || [ "$m7t22_win10_rc" -ne 0 ]; then
  echo "test: M7-T22 10MiB stress/legacy host failed rc=$m7t22_legacy1_rc/$m7t22_win10_rc" >&2
  cat "$M7T22_DIR/win10.out" "$M7T22_DIR/win10.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T22_DIR/win10.err" || {
  echo "test: M7-T22 10MiB host missing ready stage" >&2
  exit 1
}
if grep -q 'response_ok=0' "$M7T22_DIR/win10.out"; then
  echo "test: M7-T22 10MiB script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$M7T22_DIR/win10.out" >&2 || true
  exit 1
fi
M7T22_DIR="$M7T22_DIR" M7T22_BIG10_OFFSET="$M7T22_BIG10_OFFSET" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
const offset = Number(process.env.M7T22_BIG10_OFFSET)
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const base = Fs.readFileSync(Path.join(dir, 'big10.base'))
const got = Fs.readFileSync(Path.join(dir, 'work', 'big10.txt'))
const expected = Buffer.concat([ base.subarray(0, offset), Buffer.from('X'), base.subarray(offset) ])
if (Buffer.compare(got, expected) !== 0)
  fail('10MiB edited/saved bytes not byte-exact')
const out = Fs.readFileSync(Path.join(dir, 'win10.out'), 'utf8')
const windows = out.split('\n').filter(l => l.startsWith('info service_window pane=') && l.includes('line_count=200000'))
if (!windows.length) fail('10MiB service_window line_count=200000 missing')
for (const l of windows) {
  const p = l.match(/ payload=(\d+)/)
  if (!p || Number(p[1]) > 8192)
    fail('10MiB window payload unbounded: ' + l)
}
const renders = out.split('\n').filter(l => l.startsWith('info service_render '))
if (!renders.length) fail('10MiB render logs missing')
for (const l of renders) {
  const m = l.match(/missing=(\d+) payload=(\d+) ms=([0-9.]+)/)
  if (!m || Number(m[1]) !== 0 || Number(m[2]) > 8192)
    fail('10MiB render payload/missing unbounded: ' + l)
}
const vbytes = out.match(/^info service_response_bytes id=view bytes=(\d+)$/m)
if (!vbytes) fail('10MiB windowed view response bytes log missing')
if (Number(vbytes[1]) > 65536)
  fail('10MiB windowed view response payload too large: ' + vbytes[1])
console.log('  m7t22 10MiB byte-exact/window/render payload=' + vbytes[1] + ' PASS')
NODE
check_ppm_ink "$M7T22_DIR/big10.ppm" 800 300 100
node "$M7T22_DIR/svc-view.mjs" "$M7T22_SOCK" "$M7T22_TOKEN" windowed \
  >"$M7T22_DIR/windowed-big10-view.json"
M7T22_WINDOWED_BIG10_VIEW_BYTES=$(wc -c <"$M7T22_DIR/windowed-big10-view.json")
M7T22_DIR="$M7T22_DIR" M7T22_LEGACY_BYTES="$M7T22_LEGACY_BIG1_VIEW_BYTES" \
M7T22_WIN_BYTES="$M7T22_WINDOWED_BIG10_VIEW_BYTES" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const legacy = Number(process.env.M7T22_LEGACY_BYTES)
const win = Number(process.env.M7T22_WIN_BYTES)
if (win > 65536) fail('10MiB windowed view response bytes too large: ' + win)
if (!(win * 50 < legacy))
  fail('10MiB windowed view not << legacy 1MiB view: ' + win + ' vs ' + legacy)
const res = JSON.parse(Fs.readFileSync(Path.join(dir, 'windowed-big10-view.json'), 'utf8'))
const view = res.view
if (view.buffer && Object.prototype.hasOwnProperty.call(view.buffer, 'text'))
  fail('windowed 10MiB view includes buffer.text')
const entry = view.views.find(e => e.buffer && e.buffer.name === 'big10.txt')
if (!entry || !entry.window) fail('big10 window entry missing')
if (entry.window.line_count !== 200000)
  fail('big10 window line_count wrong: ' + entry.window.line_count)
if (entry.window.lines.length > 256)
  fail('big10 window lines exceeds cap: ' + entry.window.lines.length)
const bytes = entry.window.lines.reduce((n, s) => n + Buffer.byteLength(s), 0)
if (bytes > 8192) fail('big10 window line bytes too large: ' + bytes)
console.log('  m7t22 10MiB view bytes=' + win + ' legacy1MiB view bytes=' + legacy + ' PASS')
NODE
if [ -f "$M7T22_DIR/legacy1.time" ] && [ -f "$M7T22_DIR/win10.time" ]; then
  M7T22_LEGACY_RSS=$(sed -n 's/.*Maximum resident set size (kbytes): \([0-9][0-9]*\).*/\1/p' "$M7T22_DIR/legacy1.time")
  M7T22_WIN10_RSS=$(sed -n 's/.*Maximum resident set size (kbytes): \([0-9][0-9]*\).*/\1/p' "$M7T22_DIR/win10.time")
  if [ -z "$M7T22_LEGACY_RSS" ] || [ -z "$M7T22_WIN10_RSS" ]; then
    echo "test: M7-T22 RSS measurement missing" >&2
    cat "$M7T22_DIR/legacy1.time" "$M7T22_DIR/win10.time" >&2 || true
    exit 1
  fi
  if [ "$M7T22_WIN10_RSS" -ge "$M7T22_LEGACY_RSS" ]; then
    echo "test: M7-T22 10MiB windowed RSS $M7T22_WIN10_RSS >= legacy 1MiB $M7T22_LEGACY_RSS" >&2
    exit 1
  fi
  echo "  m7t22 RSS windowed10MiB=${M7T22_WIN10_RSS}KiB legacy1MiB=${M7T22_LEGACY_RSS}KiB"
fi

# ---- Dir > viewport: toggle marks viewport filter; offscreen selection/mark/
#      reveal/open through listing.selection metadata
cat >"$M7T22_DIR/prep-dir-top.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"many","base":"workspace"}}
{"op":"raw","request":{"op":"dir","action":"sort","value":"name"}}
{"op":"raw","request":{"op":"view-scroll","y":0}}
EOF
m7t22_agent dir-top <"$M7T22_DIR/prep-dir-top.jsonl"
cat >"$M7T22_DIR/dir-top-script.txt" <<'EOF'
key t
key U
EOF
run_m7t22_host dir-top 800 300 --windowed-view \
  --script "$M7T22_DIR/dir-top-script.txt"
if grep -q 'response_ok=0' "$M7T22_DIR/dir-top.out"; then
  echo "test: M7-T22 Dir toggle-marks script rejected an action" >&2
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const out = Fs.readFileSync(Path.join(dir, 'dir-top.out'), 'utf8')
const marks = out.split('\n')
  .filter(l => l.startsWith('info window_request ') && /op=dir .*"action":"mark"/.test(l))
  .map(l => (l.match(/"path":"([^"]+)"/) || [])[1])
if (marks.length < 5 || marks.length > 25)
  fail('Dir t visible mark count unexpected: ' + marks.length)
if (marks[0] !== 'f000.txt')
  fail('Dir t first marked path not f000.txt: ' + JSON.stringify(marks))
for (let i = 0; i < marks.length; i++) {
  const want = 'f' + String(i).padStart(3, '0') + '.txt'
  if (marks[i] !== want)
    fail('Dir t marked offscreen/wrong row: ' + m + ' want ' + want)
}
const listings = out.split('\n').filter(l => l.startsWith('info service_listing '))
const last = listings[listings.length - 1] || ''
if (!/ marks= /.test(last))
  fail('Dir key U did not clear marks: ' + last)
console.log('  m7t22 Dir viewport mark toggle count=' + marks.length + ' PASS')
NODE

cat >"$M7T22_DIR/prep-dir-off.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"dir","action":"select","index":89}}
{"op":"raw","request":{"op":"open-dir","path":"many","base":"workspace"}}
{"op":"raw","request":{"op":"dir","action":"sort","value":"name"}}
{"op":"raw","request":{"op":"dir","action":"select","index":89}}
{"op":"raw","request":{"op":"view-scroll","y":0}}
EOF
cat >"$M7T22_DIR/dir-off-script.txt" <<'EOF'
key m
dir reveal many/f110.txt
dir open
EOF
# Legacy + windowed Dir viewport-follow coverage also runs on the compact
# feedback service below (the M7-T22 service has 10MiB views open whose legacy
# snapshot exceeds the per-line client cap).
for mode in windowed; do
  mode_arg=--windowed-view
  # shellcheck disable=SC2086
  m7t22_agent "dir-off-$mode-prep" <"$M7T22_DIR/prep-dir-off.jsonl"
  mkdir -p "$M7T22_DIR/dir-off-$mode-steps"
  # shellcheck disable=SC2086
  run_m7t22_host "dir-off-$mode" 800 300 $mode_arg \
    --script "$M7T22_DIR/dir-off-script.txt" \
    --ppm-step-dir "$M7T22_DIR/dir-off-$mode-steps" \
    --ppm "$M7T22_DIR/dir-off-$mode.ppm"
  if grep -q 'response_ok=0' "$M7T22_DIR/dir-off-$mode.out"; then
    echo "test: M7-T22 Dir offscreen $mode script rejected an action" >&2
    grep 'script_step .*response_ok=0' "$M7T22_DIR/dir-off-$mode.out" >&2 || true
    cat "$M7T22_DIR/dir-off-$mode.out" >&2 || true
    exit 1
  fi
done
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function countColor(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === color[0] && im.data[i + 1] === color[1] &&
          im.data[i + 2] === color[2]) n++
    }
  return n
}
for (const mode of [ 'windowed' ]) {
  const out = Fs.readFileSync(Path.join(dir, 'dir-off-' + mode + '.out'), 'utf8')
  const lines = out.split('\n')
  const initial = lines.filter(l => l.startsWith('info service_listing view=') && l.includes('path=many'))
  if (!initial.some(l => / cursor=89 .* selection=many\/f089\.txt /.test(l)))
    fail(mode + ' Dir offscreen selection metadata missing: ' + JSON.stringify(initial.slice(0, 3)))
  if (mode === 'windowed') {
    if (!initial.some(l => / cursor=89 .* selection=many\/f089\.txt /.test(l) &&
                           / line_count=120 /.test(l) && / window_start_line=0 /.test(l)))
      fail('Dir offscreen windowed metadata missing')
    if (!initial.some(l => {
      const m = l.match(/ window_lines=(\d+)/)
      return m && Number(m[1]) < 89 && / cursor=89 /.test(l)
    }))
      fail('Dir offscreen selection was unexpectedly inside window')
  }
  const scrollReqs = lines.filter(l => l.startsWith('info window_request ') &&
    /op=view-scroll/.test(l))
  if (mode === 'windowed') {
    // Modeline-aware host ensure-visible scrolls one row past service follow
    // when the selected Dir row lands on the last service pane row.
    if (scrollReqs.length !== 2 ||
        !scrollReqs.some(l => /op=view-scroll .*"y":79$/.test(l)) ||
        !scrollReqs.some(l => /op=view-scroll .*"y":100$/.test(l)))
      fail(mode + ' Dir selection modeline-aware view-scroll requests mismatch: ' +
        JSON.stringify(scrollReqs))
  } else if (scrollReqs.length) {
    fail(mode + ' Dir selection sent unexpected view-scroll request: ' +
      JSON.stringify(scrollReqs))
  }
  const markReq = lines.filter(l => l.startsWith('info window_request ') &&
    /op=dir .*fields="action":"mark","view":"view-[0-9]*"$/.test(l))
  if (markReq.length < 1)
    fail(mode + ' Dir offscreen key m did not use selection metadata mark request')
  if (!lines.some(l => l.startsWith('info service_listing ') &&
    / marks=many\/f089\.txt /.test(l)))
    fail(mode + ' Dir offscreen mark did not mark selected metadata path')

  const steps = []
  let pending = { panes: [], listings: [], reqs: [], lines: [] }
  for (const l of lines) {
    if (l.startsWith('info service_pane ')) pending.panes.push(l)
    else if (l.startsWith('info service_listing ')) pending.listings.push(l)
    else if (l.startsWith('info window_request ')) pending.reqs.push(l)
    else if (l.startsWith('info script_step ')) {
      const m = l.match(/index=(\d+)/)
      if (m) {
        steps[Number(m[1])] = { line: l, ...pending }
        pending = { panes: [], listings: [], reqs: [], lines: [] }
      }
    }
  }
  for (let n = 1; n <= 3; n++) {
    if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
      fail(mode + ' step ' + n + ' response_ok mismatch')
  }
  function paneAt(n) {
    const ps = steps[n].panes
    const pl = ps[ps.length - 1] || ''
    const m = pl.match(/pane=(\S+) first_line=(\d+) .*scroll_y=(\d+) .*rows=(\d+)/)
    if (!m) fail(mode + ' step ' + n + ' pane metadata missing: ' + pl)
    return { id: m[1], first: Number(m[2]), scrollY: Number(m[3]), rows: Number(m[4]) }
  }
  function listingAt(n) {
    const ls = steps[n].listings.filter(l => l.includes('path=many'))
    return ls[ls.length - 1] || ''
  }
  // Step 1 mark keeps cursor 90; service ensures viewport follows selection.
  const p1 = paneAt(1)
  if (p1.first <= 0 || p1.first !== p1.scrollY)
    fail(mode + ' mark did not publish followed scroll first_line=' + p1.first + ' scroll_y=' + p1.scrollY)
  if (!/ cursor=89 .* selection=many\/f089\.txt /.test(listingAt(1)))
    fail(mode + ' mark changed selection: ' + listingAt(1))
  const contentRows1 = p1.rows
  if (89 < p1.first || 89 >= p1.first + contentRows1)
    fail(mode + ' mark selection outside viewport')
  // Step 2 explicit reveal jumps to f110 (row 110) with viewport follow.
  const p2 = paneAt(2)
  if (p2.first !== p2.scrollY || p2.first <= p1.first)
    fail(mode + ' reveal did not follow selection first_line=' + p2.first + ' prev=' + p1.first)
  if (!/ cursor=110 .* selection=many\/f110\.txt /.test(listingAt(2)))
    fail(mode + ' reveal selection wrong: ' + listingAt(2))
  if (!steps[2].reqs.some(l => /op=dir .*fields="action":"reveal","path":"many\/f110\.txt"$/.test(l)))
    fail(mode + ' Dir explicit reveal request missing')
  const contentRows2 = p2.rows
  if (110 < p2.first || 110 >= p2.first + contentRows2)
    fail(mode + ' reveal selection outside viewport')
  if (!steps[2].reqs.some(l => /op=dir .*fields="action":"reveal"/.test(l)))
    fail(mode + ' missing reveal request at step 2')
  // Step 3 opens f110 from the revealed selection.
  if (!/active_kind=editable active_title="many\/f110\.txt"/.test(steps[3].line))
    fail(mode + ' Dir offscreen open did not open f110.txt: ' + steps[3].line)
  // PPM: selected-row fill is actually visible inside the followed viewport.
  for (const [ n, rows ] of [ [ 1, contentRows1 ], [ 2, contentRows2 ] ]) {
    const im = readPPM(Path.join(dir, 'dir-off-' + mode + '-steps', 'step-0' + n + '.ppm'))
    const sel = countColor(im, [ 8, 62, 85 ], 0, 0, im.w, im.h - 20)
    if (sel < 1000)
      fail(mode + ' step ' + n + ' selected-row fill missing in PPM: ' + sel)
  }
  console.log('  m7t22 Dir offscreen ' + mode + ' selection/viewport/PPM assertions PASS')
}
NODE
# ---- Code row subset offscreen select/Space/activate-command/diff open + reveal
cat >"$M7T22_DIR/prep-code-a.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"code-row","action":"select","session":"ses_off","row_id":"part:call_edge:diff:2"}}
{"op":"raw","request":{"op":"focus","session":"ses_off"}}
{"op":"raw","request":{"op":"view-scroll","session":"ses_off","y":0}}
EOF
m7t22_agent code-a <"$M7T22_DIR/prep-code-a.jsonl"
cat >"$M7T22_DIR/code-a-script.txt" <<'EOF'
command run code row activate
EOF
run_m7t22_host code-a 800 300 --windowed-view \
  --script "$M7T22_DIR/code-a-script.txt" --ppm "$M7T22_DIR/code-a.ppm"
if grep -q 'response_ok=0' "$M7T22_DIR/code-a.out"; then
  echo "test: M7-T22 Code offscreen activate script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$M7T22_DIR/code-a.out" >&2 || true
  cat "$M7T22_DIR/code-a.out" >&2 || true
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const out = Fs.readFileSync(Path.join(dir, 'code-a.out'), 'utf8')
const lines = out.split('\n')
if (!lines.some(l => l.startsWith('info service_row_cursor ') &&
    / selection_row=94 selection_row_id=part:call_edge:diff:2 /.test(l)))
  fail('Code offscreen selection_row metadata missing')
const initWin = lines.filter(l => l.startsWith('info service_window ') && / line_count=97 /.test(l))
if (!initWin.some(l => {
  const m = l.match(/ lines=(\d+)/)
  return m && Number(m[1]) < 94
}))
  fail('Code initial window unexpectedly covered offscreen row 94')
if (!lines.some(l => l.startsWith('info window_request ') &&
    /op=code-row .*fields="action":"activate","row_id":"part:call_edge:diff:2"$/.test(l)))
  fail('Code offscreen activate command did not activate by global row_id')
if (!lines.some(l => l.startsWith('info service_response_row ') &&
    /action=activate row=94 row_id=part:call_edge:diff:2 row_kind=diff-add row_action=open-file path="parser\.go" line=500 col=1/.test(l)))
  fail('Code diff row activate response evidence missing')
const cursorReveal = lines.find(l => l.startsWith('info service_reveal ') &&
  /kind=cursor .* target=499 /.test(l))
if (!cursorReveal)
  fail('Code diff activate file line jump cursor reveal missing')
const cursorY = (cursorReveal.match(/ y=(\d+)$/) || [])[ 1 ]
if (!cursorY || !lines.some(l => l.startsWith('info window_request ') &&
    new RegExp('op=view-scroll .*\"pane\":\"pane-\\d+\",\"y\":' + cursorY + '$').test(l)))
  fail('Code diff activate reveal view-scroll y=' + cursorY + ' missing')
if (!lines.some(l => l.startsWith('info script_step index=1 ') &&
    /active_kind=editable active_title="parser\.go"/.test(l) &&
    / cursor_line=499$/.test(l)))
  fail('Code diff activate did not land on parser.go line 500')
console.log('  m7t22 Code offscreen activate/diff-open/reveal assertions PASS')
NODE
check_ppm_ink "$M7T22_DIR/code-a.ppm" 800 300 100

cat >"$M7T22_DIR/prep-code-b.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"code-row","action":"select","session":"ses_off","row_id":"part:call_edge:diff:2"}}
{"op":"raw","request":{"op":"focus","session":"ses_off"}}
{"op":"raw","request":{"op":"view-scroll","session":"ses_off","y":0}}
EOF
m7t22_agent code-b <"$M7T22_DIR/prep-code-b.jsonl"
cat >"$M7T22_DIR/code-b-script.txt" <<'EOF'
key Space
EOF
run_m7t22_host code-b 800 300 --windowed-view \
  --script "$M7T22_DIR/code-b-script.txt"
if grep -q 'response_ok=0' "$M7T22_DIR/code-b.out"; then
  echo "test: M7-T22 Code offscreen Space script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$M7T22_DIR/code-b.out" >&2 || true
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const out = Fs.readFileSync(Path.join(dir, 'code-b.out'), 'utf8')
const lines = out.split('\n')
if (!lines.some(l => l.startsWith('info window_request ') &&
    /op=code-row .*fields="action":"select","row_id":"part:call_edge:diff:2"$/.test(l)))
  fail('Code offscreen Space did not select by global row_id')
if (!lines.some(l => l.startsWith('info service_response_row ') &&
    /action=select row=94 row_id=part:call_edge:diff:2 row_kind=diff-add/.test(l)))
  fail('Code offscreen Space response row evidence missing')
const codeReveal = lines.find(l => l.startsWith('info service_reveal ') &&
  /kind=code .* target=94 /.test(l))
if (!codeReveal)
  fail('Code offscreen selection reveal missing')
const codeY = (codeReveal.match(/ y=(\d+)$/) || [])[ 1 ]
if (!codeY || !lines.some(l => l.startsWith('info window_request ') &&
    new RegExp('op=view-scroll .*\"pane\":\"pane-\\d+\",\"y\":' + codeY + '$').test(l)))
  fail('Code offscreen selection reveal y=' + codeY + ' request missing')
console.log('  m7t22 Code offscreen Space/select/reveal assertions PASS')
NODE

# ---- multi-pane/tab/focus independent windows + inactive metadata + shared
#      budget truncation deterministic + view-range gap fill/cache
M7T22_MULTI_RUNTIME="$M7T22_DIR/multi-runtime"
M7T22_MULTI_SOCK="$M7T22_MULTI_RUNTIME/context.sock"
M7T22_MULTI_TOKEN="$M7T22_MULTI_RUNTIME/token"
mkdir -p "$M7T22_MULTI_RUNTIME"
chmod 700 "$M7T22_MULTI_RUNTIME"
PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket \
  --runtime-dir "$M7T22_MULTI_RUNTIME" --work "$M7T22_WORK" \
  --context-id ctx-host-m7t22-multi --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T22_FIXTURE" \
  >"$M7T22_DIR/svc-multi.out" 2>"$M7T22_DIR/svc-multi.err" &
MULTI_SVC_PID=$!
i=0
while [ ! -S "$M7T22_MULTI_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$MULTI_SVC_PID" 2>/dev/null; then
    echo "test: M7-T22 multi service exited early" >&2
    cat "$M7T22_DIR/svc-multi.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T22_MULTI_SOCK" ] || {
  echo "test: M7-T22 multi context socket did not appear" >&2
  exit 1
}
cat >"$M7T22_DIR/multipane-script.txt" <<'EOF'
open-file long1.txt 1 1
open-file long2.txt 1 1 split vertical
open-file long3.txt 1 1 split horizontal
open-file long4.txt 1 1 split vertical
open-file big1.txt 1 1 split vertical
open-file big10.txt 1 1 split vertical
open-file long6.txt 1 1 split vertical
pane focus pane-2
scroll 3
pane focus pane-3
scroll 2
pane focus pane-4
scroll 4
pane focus pane-8
open-file long5.txt 1 1
tab select long6.txt
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 40 "$BIN" --socket "$M7T22_MULTI_SOCK" \
  --token-file "$M7T22_MULTI_TOKEN" --role edit --exit-after-ready \
  --script "$M7T22_DIR/multipane-script.txt" \
  --ppm "$M7T22_DIR/multipane.ppm" --width 800 --height 340 \
  --windowed-view >"$M7T22_DIR/multipane.out" 2>"$M7T22_DIR/multipane.err"
m7t22_multi_rc=$?
set -e
kill -TERM "$MULTI_SVC_PID" 2>/dev/null || true
wait "$MULTI_SVC_PID" 2>/dev/null || true
MULTI_SVC_PID=""
if [ "$m7t22_multi_rc" -ne 0 ]; then
  echo "test: M7-T22 multi host exited $m7t22_multi_rc" >&2
  cat "$M7T22_DIR/multipane.out" "$M7T22_DIR/multipane.err" >&2 || true
  cat "$M7T22_DIR/svc-multi.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T22_DIR/multipane.err" || {
  echo "test: M7-T22 multi host missing ready stage" >&2
  cat "$M7T22_DIR/multipane.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T22_DIR/multipane.out"; then
  echo "test: M7-T22 multi-pane script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$M7T22_DIR/multipane.out" >&2 || true
  cat "$M7T22_DIR/multipane.out" >&2 || true
  exit 1
fi
M7T22_DIR="$M7T22_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M7T22_DIR
function fail(msg) { console.error('test: M7-T22 ' + msg); process.exit(1) }
const out = Fs.readFileSync(Path.join(dir, 'multipane.out'), 'utf8')
const lines = out.split('\n')
const panesFinal = lines.filter(l => l.startsWith('info service_pane '))
if (!panesFinal.some(l => / pane=pane-8 .* active=1$/.test(l)))
  fail('multi-pane final active pane-8 missing')
const paneIds = new Set()
for (const l of panesFinal) {
  const m = l.match(/ pane=(pane-\d+) /)
  if (m) paneIds.add(m[1])
}
if (paneIds.size < 4) fail('multi-pane 4 pane logs missing: ' + JSON.stringify([ ...paneIds ]))
const paneFirst = new Map()
for (const l of panesFinal) {
  const p = l.match(/ pane=(pane-\d+) .*first_line=(\d+)/)
  if (p && (p[1] === 'pane-2' || p[1] === 'pane-3' || p[1] === 'pane-4'))
    paneFirst.set(p[1], Number(p[2]))
}
if (new Set([ ...paneFirst.values() ]).size < 2)
  fail('multi-pane panes did not scroll independently: ' + JSON.stringify([ ...paneFirst ]))
if (!lines.some(l => l.startsWith('info script_step index=16 ') &&
    /active_kind=editable active_title="long6\.txt"/.test(l)))
  fail('multi-pane tab select long6 active title missing: ' +
    JSON.stringify(lines.filter(l => l.startsWith('info script_step ')).slice(-3)))
if (!lines.some(l => l.startsWith('info service_window pane=pane-8 ') &&
    / has_window=1 /.test(l)))
  fail('multi-pane tab select long6 active window missing')
const long5States = lines.filter(l => l.startsWith('info service_surface ') &&
  / buffer=long5\.txt /.test(l))
if (!long5States.length ||
    !/ has_window=0 /.test(long5States[long5States.length - 1]) ||
    !/ line_count=201 /.test(long5States[long5States.length - 1]))
  fail('multi-pane inactive tab long5 metadata/window=0 missing: ' +
    JSON.stringify(long5States.slice(-2)))
const truncated = lines.filter(l => l.startsWith('info service_window ') &&
  /truncated_window=1 /.test(l))
if (!truncated.length)
  fail('multi-pane shared-window budget truncation missing: ' +
    JSON.stringify(lines.filter(l => l.startsWith('info service_window pane=')).slice(-20)))
if (!lines.some(l => l.startsWith('info service_range ') &&
    / ok=1 .* truncated_window=/.test(l)))
  fail('multi-pane view-range gap fill log missing')
if (!lines.some(l => l.startsWith('info host_status ') &&
    /\[window incomplete\]/.test(l)))
  fail('multi-pane degraded status marker missing')
if (!lines.some(l => l.startsWith('info service_window ') &&
    /truncated_lines=0 truncated_window=1/.test(l)) &&
    !truncated.length)
  fail('multi-pane truncation flag log missing')
console.log('  m7t22 multi-pane independent/inactive/truncation/range assertions PASS')
NODE
check_ppm_ink "$M7T22_DIR/multipane.ppm" 800 340 100

# ---- fake legacy service fallback + fake old-service view-point no-op/click
cat >"$M7T22_DIR/fake-service.mjs" <<'EOF'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, mode, logFile ] = process.argv.slice(2)
try { Fs.unlinkSync(sock) } catch {}
const log = Fs.createWriteStream(logFile, { flags: 'a' })
function respond(s, obj) { s.write(JSON.stringify(obj) + '\n') }
function legacyView() {
  const lines = [ 'legacy fallback line', 'second line' ]
  return {
    seq: 1, size: { cols: 80, rows: 20 },
    buffer: { name: 'fake.txt', modified: 0, point: 0, text: lines.join('\n') + '\n' },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: lines, view_schema: 1,
    layout: { active_pane: 'pane-0', focus: 'view-0',
      active_tab: 'tab-0', active_tab_index: 0,
      tabs: [ { id: 'tab-0', view: 'view-0', title: 'fake.txt',
        kind: 'editable', active_pane: 'pane-0', focus: 'view-0',
        root: {
          kind: 'pane', id: 'pane-0', view: 'view-0',
          rect: { x: 0, y: 1, cols: 80, rows: 19 },
          scroll: { x: 0, y: 0 },
          viewport: { cols: 80, rows: 19, first_line: 0 }
        } } ],
      root: {
        kind: 'pane', id: 'pane-0', view: 'view-0',
        rect: { x: 0, y: 1, cols: 80, rows: 19 },
        scroll: { x: 0, y: 0 },
        viewport: { cols: 80, rows: 19, first_line: 0 }
      } },
    views: [ {
      id: 'view-0', kind: 'editable', surface: 'document', title: 'fake.txt',
      editable: true, line_count: lines.length, lines,
      buffer: { name: 'fake.txt', modified: 0, text: lines.join('\n') + '\n' },
      point: { line: 0, col: 0 }, actions: []
    } ],
    domain: { attention: [], sessions: [] }
  }
}
function windowedView() {
  const lines = [ 'window line zero', 'window line one' ]
  return {
    seq: 1, size: { cols: 80, rows: 20 },
    buffer: { name: 'fake.txt', modified: 0, point: 0 },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: lines, view_schema: 2,
    layout: { active_pane: 'pane-0', focus: 'view-0',
      active_tab: 'tab-0', active_tab_index: 0,
      tabs: [ { id: 'tab-0', view: 'view-0', title: 'fake.txt',
        kind: 'editable', active_pane: 'pane-0', focus: 'view-0',
        root: {
          kind: 'pane', id: 'pane-0', view: 'view-0',
          rect: { x: 0, y: 1, cols: 80, rows: 19 },
          scroll: { x: 0, y: 0 },
          viewport: { cols: 80, rows: 19, first_line: 0 }
        } } ],
      root: {
        kind: 'pane', id: 'pane-0', view: 'view-0',
        rect: { x: 0, y: 1, cols: 80, rows: 19 },
        scroll: { x: 0, y: 0 },
        viewport: { cols: 80, rows: 19, first_line: 0 }
      } },
    views: [ {
      id: 'view-0', kind: 'editable', surface: 'document', title: 'fake.txt',
      editable: true, line_count: lines.length, content_revision: 1,
      buffer: { name: 'fake.txt', modified: 0 },
      point: { line: 0, col: 0 }, actions: [],
      window: {
        start_line: 0, lines, line_count: lines.length, content_revision: 1,
        limits: { max_lines: 256, max_line_bytes: 4096, max_bytes: 262144, overscan: 4 }
      }
    } ],
    domain: { attention: [], sessions: [] }
  }
}
const server = Net.createServer((s) => {
  let buf = ''
  s.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    for (;;) {
      const nl = buf.indexOf('\n')
      if (nl < 0) break
      const line = buf.slice(0, nl)
      buf = buf.slice(nl + 1)
      if (!line.trim()) continue
      const req = JSON.parse(line)
      log.write(JSON.stringify({
        op: req.op, id: req.id,
        has_token: Object.prototype.hasOwnProperty.call(req, 'token'),
        caps: req.capabilities, schema: req.view_schema
      }) + '\n')
      const id = req.id
      const base = { v: 1, id, type: 'response', ok: true }
      if (req.op === 'hello') {
        const token = Fs.readFileSync(tokenFile, 'utf8').trim()
        if (req.token !== token) {
          respond(s, { ...base, ok: false, code: 'bad_token', error: 'denied' })
          continue
        }
        if (mode === 'legacy') {
          respond(s, { ...base, protocol: 'trich-context', protocol_version: 1,
            capabilities: [ 'view', 'state', 'frame', 'subscribe', 'hello' ],
            view_schema: 1 })
        } else {
          const caps = [ 'hello', 'view', 'subscribe', 'view-window-v1',
            'view-only-events' ]
          if (mode === 'windowed-reject')
            caps.push('view-point')
          respond(s, { ...base, protocol: 'trich-context', protocol_version: 1,
            capabilities: caps, view_schema: 2,
            negotiated_capabilities: req.capabilities || [],
            view_schema_supported: [ 1, 2 ] })
        }
      } else if (req.op === 'view') {
        respond(s, { ...base, view: mode === 'legacy' ? legacyView() : windowedView() })
      } else if (req.op === 'subscribe') {
        respond(s, { ...base, subscriber: 'sub-0', seq: 1 })
      } else if (req.op === 'view-point') {
        if (mode === 'windowed-reject')
          respond(s, { ...base, ok: false, code: 'unsupported_op',
            error: 'view-point not supported' })
        else
          respond(s, { ...base, offset: 0 })
      } else {
        respond(s, { ...base, seq: 1 })
      }
    }
  })
  s.on('error', () => {})
})
server.listen(sock, () => { Fs.chmodSync(sock, 0o600) })
process.on('SIGTERM', () => {
  server.close()
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
})
EOF

cat >"$M7T22_DIR/fake-click.txt" <<'EOF'
click active 0 2
EOF
for m7t22_fake_mode in legacy windowed-no-point windowed-reject; do
  m7t22_fake_sock="$M7T22_DIR/fake-$m7t22_fake_mode.sock"
  node "$M7T22_DIR/fake-service.mjs" "$m7t22_fake_sock" "$M7T22_TOKEN" \
    "$m7t22_fake_mode" "$M7T22_DIR/fake-$m7t22_fake_mode.svc.log" &
  M7T22_FAKE_PID=$!
  i=0
  while [ ! -S "$m7t22_fake_sock" ] && [ "$i" -lt 250 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$m7t22_fake_sock" ] || {
    echo "test: M7-T22 fake service $m7t22_fake_mode socket missing" >&2
    exit 1
  }
  m7t22_fake_out="$M7T22_DIR/fake-$m7t22_fake_mode.out"
  m7t22_fake_err="$M7T22_DIR/fake-$m7t22_fake_mode.err"
  set +e
  if [ "$m7t22_fake_mode" = legacy ]; then
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
      timeout 20 "$BIN" --socket "$m7t22_fake_sock" --token-file "$M7T22_TOKEN" \
      --role edit --exit-after-ready --windowed-view --width 800 --height 200 \
      --ppm "$M7T22_DIR/fake-legacy.ppm" \
      >"$m7t22_fake_out" 2>"$m7t22_fake_err"
  else
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
      timeout 20 "$BIN" --socket "$m7t22_fake_sock" --token-file "$M7T22_TOKEN" \
      --role edit --exit-after-ready --windowed-view --width 800 --height 200 \
      --script "$M7T22_DIR/fake-click.txt" \
      --ppm "$M7T22_DIR/fake-$m7t22_fake_mode.ppm" \
      >"$m7t22_fake_out" 2>"$m7t22_fake_err"
  fi
  m7t22_fake_rc=$?
  set -e
  kill -TERM "$M7T22_FAKE_PID" 2>/dev/null || true
  wait "$M7T22_FAKE_PID" 2>/dev/null || true
  M7T22_FAKE_PID=""
  if [ "$m7t22_fake_rc" -ne 0 ]; then
    echo "test: M7-T22 fake $m7t22_fake_mode host exited $m7t22_fake_rc" >&2
    cat "$m7t22_fake_out" "$m7t22_fake_err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$m7t22_fake_err" || {
    echo "test: M7-T22 fake $m7t22_fake_mode missing ready stage" >&2
    exit 1
  }
  if [ "$m7t22_fake_mode" = legacy ]; then
    grep -q '^info service_window mode=legacy fallback=1 reason=' "$m7t22_fake_out" || {
      echo "test: M7-T22 fake legacy fallback log missing" >&2
      grep 'service_window\|service_response\|service_view' "$m7t22_fake_out" >&2 || true
      exit 1
    }
    grep -q '^info service_view .*buffer=fake\.txt ' "$m7t22_fake_out" || {
      echo "test: M7-T22 fake legacy fallback host did not render view" >&2
      exit 1
    }
    check_ppm_ink "$M7T22_DIR/fake-legacy.ppm" 800 200 50
    if [ "$(grep -c '"op":"hello"' "$M7T22_DIR/fake-legacy.svc.log")" -lt 2 ]; then
      echo "test: M7-T22 fake legacy fallback did not reconnect with legacy hello" >&2
      cat "$M7T22_DIR/fake-legacy.svc.log" >&2 || true
      exit 1
    fi
    if ! grep -q '"caps":\["view-window-v1","view-only-events"\],"schema":2' "$M7T22_DIR/fake-legacy.svc.log"; then
      echo "test: M7-T22 fake legacy first hello did not request windowed capabilities" >&2
      cat "$M7T22_DIR/fake-legacy.svc.log" >&2 || true
      exit 1
    fi
    if ! grep -q '"op":"hello","id":"hello","has_token":true}$' "$M7T22_DIR/fake-legacy.svc.log"; then
      echo "test: M7-T22 fake legacy fallback did not send legacy hello without capabilities" >&2
      cat "$M7T22_DIR/fake-legacy.svc.log" >&2 || true
      exit 1
    fi
  else
    grep -q '^info service_window mode=windowed schema=2 view_only=1$' "$m7t22_fake_out" || {
      echo "test: M7-T22 fake $m7t22_fake_mode windowed negotiation log missing" >&2
      exit 1
    }
    grep -q '^info windowed_click unsupported view=view-0 line=0 col=2 ok=0 code=' "$m7t22_fake_out" || {
      echo "test: M7-T22 fake $m7t22_fake_mode unsupported click log missing" >&2
      grep 'windowed_click' "$m7t22_fake_out" >&2 || true
      exit 1
    }
    if grep -q 'event=\["command","set-point"' "$m7t22_fake_out"; then
      echo "test: M7-T22 fake $m7t22_fake_mode click sent set-point despite unsupported view-point" >&2
      exit 1
    fi
    if [ "$m7t22_fake_mode" = windowed-no-point ]; then
      grep -q 'code="missing_capability_view_point"' "$m7t22_fake_out" || {
        echo "test: M7-T22 old-service click missing capability code wrong" >&2
        exit 1
      }
      if grep -q '"op":"view-point"' "$M7T22_DIR/fake-windowed-no-point.svc.log"; then
        echo "test: M7-T22 old service without view-point capability received view-point op" >&2
        exit 1
      fi
    else
      grep -q 'code="unsupported_op: view-point not supported"' "$m7t22_fake_out" || {
        echo "test: M7-T22 rejected view-point unsupported log wrong" >&2
        grep 'windowed_click' "$m7t22_fake_out" >&2 || true
        exit 1
      }
      grep -q '"op":"view-point"' "$M7T22_DIR/fake-windowed-reject.svc.log" || {
        echo "test: M7-T22 fake rejected service did not receive view-point request" >&2
        exit 1
      }
    fi
    check_ppm_ink "$M7T22_DIR/fake-$m7t22_fake_mode.ppm" 800 200 50
  fi
done
# New hooks/logs must not leak the capability token (including fake services).
for m7t22_f in "$M7T22_DIR"/*.out "$M7T22_DIR"/*.err "$M7T22_DIR"/*.log \
  "$M7T22_DIR"/*.json "$M7T22_DIR"/*.jsonl \
  "$M7T22_DIR"/svc.* "$M7T22_DIR"/fake-*.svc.log \
  "$M7T22_WORK"/*.txt "$M7T22_WORK"/*.go "$M7T22_WORK"/many/*; do
  [ -f "$m7t22_f" ] || continue
  if grep -Fq "$M7T22_TOKEN_VALUE" "$m7t22_f"; then
    echo "test: M7-T22 capability token leaked into $m7t22_f" >&2
    exit 1
  fi
done
echo "test: PASS M7-T22 host windowed view negotiation/fallback/large-file/pointer/Code/Dir/multi-pane under Weston"

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T22 context died after hosts detached" >&2
  exit 1
}
cat >"$M7T22_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T22_SOCK" --token-file "$M7T22_TOKEN" --role command \
  --session ses_m7t22_quit <"$M7T22_DIR/quit.jsonl" \
  >"$M7T22_DIR/quit.out" 2>"$M7T22_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T22 service quit exit want 0 got $rc" >&2
  cat "$M7T22_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T22_SOCK" ] && [ ! -e "$M7T22_TOKEN" ] || {
  echo "test: M7-T22 service cleanup incomplete" >&2
  exit 1
}

