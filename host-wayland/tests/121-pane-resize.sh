#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 121. Resizable split panes/frames (todo 022): divider hit-test + drag in
# headless Weston for vertical/horizontal splits, live resize requests with
# base_seq + updated pane geometry, clamped min-size, click-without-drag
# consume/no pane focus, resize cursor kind probes, scrollbar/tab/editable
# click precedence unaffected, PPM evidence, pane split/max/close regression,
# restore ratio rendering, and token non-leak.

PR_DIR="$TMP/pane-resize"
PR_RUNTIME="$PR_DIR/runtime"
PR_WORK="$PR_DIR/work"
PR_SOCK="$PR_RUNTIME/context.sock"
PR_TOKEN="$PR_RUNTIME/token"
mkdir -p "$PR_RUNTIME" "$PR_WORK"
chmod 700 "$PR_RUNTIME"
cat >"$PR_WORK/alpha.txt" <<'EOF'
alpha one
alpha two
EOF
cat >"$PR_WORK/beta.txt" <<'EOF'
beta one
beta two
EOF
cat >"$PR_WORK/gamma.txt" <<'EOF'
gamma one
gamma two
EOF
{
  i=0
  while [ "$i" -lt 80 ]; do
    printf 'long line %02d\n' "$i"
    i=$((i + 1))
  done
} >"$PR_WORK/long.txt"

start_pr_service() {
  pr_runtime=$1
  pr_restore=${2:-}
  pr_sock="$pr_runtime/context.sock"
  pr_token="$pr_runtime/token"
  mkdir -p "$pr_runtime"
  chmod 700 "$pr_runtime"
  if [ -n "$pr_restore" ]; then
    "$GO_WRAPPER" --service socket --runtime-dir "$pr_runtime" \
      --work "$PR_WORK" --context-id ctx-host-pane-resize --role command \
      --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
      --restore-file "$pr_restore" \
      >"$PR_DIR/svc-$(basename "$pr_runtime").out" \
      2>"$PR_DIR/svc-$(basename "$pr_runtime").err" &
  else
    "$GO_WRAPPER" --service socket --runtime-dir "$pr_runtime" \
      --work "$PR_WORK" --context-id ctx-host-pane-resize --role command \
      --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
      >"$PR_DIR/svc-$(basename "$pr_runtime").out" \
      2>"$PR_DIR/svc-$(basename "$pr_runtime").err" &
  fi
  SVC_PID=$!
  pr_i=0
  while [ ! -S "$pr_sock" ] && [ "$pr_i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: pane-resize service exited early" >&2
      cat "$PR_DIR/svc-$(basename "$pr_runtime").err" >&2 || true
      exit 1
    fi
    sleep 0.02
    pr_i=$((pr_i + 1))
  done
  [ -S "$pr_sock" ] || {
    echo "test: pane-resize context socket did not appear" >&2
    cat "$PR_DIR/svc-$(basename "$pr_runtime").err" >&2 || true
    exit 1
  }
  PR_SOCK="$pr_sock"
  PR_TOKEN="$pr_token"
  PR_TOKEN_VALUE=$(cat "$pr_token")
}

stop_pr_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_pr_host() {
  pr_name=$1
  pr_script=$2
  pr_steps_dir=$3
  shift 3
  mkdir -p "$pr_steps_dir"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$PR_SOCK" --token-file "$PR_TOKEN" --role edit \
    --work "$PR_WORK" --exit-after-ready --script "$pr_script" \
    --ppm-step-dir "$pr_steps_dir" --ppm "$PR_DIR/$pr_name.ppm" \
    "$@" --width 800 --height 400 \
    >"$PR_DIR/$pr_name.out" 2>"$PR_DIR/$pr_name.err"
  pr_rc=$?
  set -e
  if [ "$pr_rc" -ne 0 ]; then
    echo "test: pane-resize host $pr_name exited $pr_rc" >&2
    cat "$PR_DIR/$pr_name.out" "$PR_DIR/$pr_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$PR_DIR/$pr_name.err" || {
    echo "test: pane-resize host $pr_name missing ready stage" >&2
    cat "$PR_DIR/$pr_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$PR_DIR/$pr_name.out"; then
    echo "test: pane-resize host $pr_name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$PR_DIR/$pr_name.out" >&2 || true
    exit 1
  fi
}

# Geometry extraction emits a compact shell-sourceable line (logical coords).
pr_geom() {
  node - "$1" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
let vp = null
let split = null
let panes = {}
let paneSeq = -1
for (const l of lines) {
  const m = l.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (m) vp = { scale: Number(m[3]), cell: Number(m[4]), lineH: Number(m[5]),
                top: Number(m[6]), status: Number(m[7]) }
  const sm = l.match(/^info service_split seq=(\d+) path=(\S+) orientation=(\S+) x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) divider=(-?\d+) ratio=([0-9.]+)/)
  if (sm && sm[2] === 'root') split = { seq: Number(sm[1]), path: sm[2], orient: sm[3],
    x: Number(sm[4]), y: Number(sm[5]), cols: Number(sm[6]), rows: Number(sm[7]),
    divider: Number(sm[8]), ratio: Number(sm[9]) }
  const pm = l.match(/^info service_pane seq=(\d+) pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) /)
  if (pm) {
    const seq = Number(pm[1])
    if (seq >= paneSeq) {
      if (seq > paneSeq) { paneSeq = seq; panes = {} }
      panes[ pm[2] ] = { id: pm[2], x: Number(pm[3]), y: Number(pm[4]),
        cols: Number(pm[5]), rows: Number(pm[6]) }
    }
  }
}
if (!vp || !split) {
  console.error('test: pane-resize missing viewport/split geometry')
  process.exit(1)
}
const margin = 0 * vp.scale
const divPx = split.orient === 'vertical'
  ? margin + Math.round(split.divider * vp.cell)
  : vp.top + split.divider * vp.lineH
const paneList = Object.values(panes).sort((a, b) => a.id.localeCompare(b.id))
const p0 = paneList.find(p => p.x === split.x && p.y === split.y) ||
  paneList.find(p => p.x === split.x + split.divider) || paneList[0]
const p1 = paneList.find(p => p !== p0) || p0
const out = {
  scale: vp.scale, cell: vp.cell, lineH: vp.lineH, top: vp.top,
  status: vp.status, margin,
  orient: split.orient, x: split.x, y: split.y, cols: split.cols,
  rows: split.rows, divider: split.divider, ratio: split.ratio,
  divPx,
  // vertical divider coords (logical): x on divider, y mid split
  vx: divPx / vp.scale,
  vy: (vp.top + (split.y + split.rows * 0.5) * vp.lineH) / vp.scale,
  // horizontal divider coords: y just above boundary, x mid split
  hx: (margin + (split.x + split.cols * 0.5) * vp.cell) / vp.scale,
  hy: (divPx - vp.scale) / vp.scale,
  p0, p1
}
const esc = v => JSON.stringify(v)
for (const [k, v] of Object.entries(out)) {
  if (typeof v === 'object')
    process.stdout.write('PR_' + k.toUpperCase() + '=' + esc(JSON.stringify(v)) + '\n')
  else if (typeof v === 'string')
    process.stdout.write('PR_' + k.toUpperCase() + '=' + esc(v) + '\n')
  else
    process.stdout.write('PR_' + k.toUpperCase() + '=' + v + '\n')
}
NODE
}

start_pr_service "$PR_RUNTIME"

# ---- Vertical split probe + drag ----
cat >"$PR_DIR/probe-v.txt" <<'EOF'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
EOF
run_pr_host probe-v "$PR_DIR/probe-v.txt" "$PR_DIR/probe-v-steps"
node - "$PR_DIR/probe-v.out" >"$PR_DIR/geom-v.sh" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
let vp = null, split = null, paneSeq = -1, panes = {}
for (const l of lines) {
  let m = l.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (m) vp = { scale: +m[1], cell: +m[2], lineH: +m[3], top: +m[4], status: +m[5] }
  m = l.match(/^info service_split seq=\d+ path=root orientation=(\S+) x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) divider=(-?\d+) ratio=([0-9.]+)/)
  if (m) split = { orient: m[1], x: +m[2], y: +m[3], cols: +m[4], rows: +m[5], divider: +m[6], ratio: +m[7] }
  m = l.match(/^info service_pane seq=(\d+) pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) /)
  if (m) {
    const seq = +m[1]
    if (seq >= paneSeq) { if (seq > paneSeq) { paneSeq = seq; panes = {} }
      panes[ m[2] ] = { x: +m[3], y: +m[4], cols: +m[5], rows: +m[6] } }
  }
}
if (!vp || !split) process.exit(1)
const margin = 0 * vp.scale
const divPx = margin + Math.round(split.divider * vp.cell)
const divX = divPx / vp.scale
const midY = (vp.top + (split.y + split.rows / 2) * vp.lineH) / vp.scale
const left = Object.values(panes).find(p => p.x === split.x)
const right = Object.values(panes).find(p => p.x > split.x) || left
const midX = (divPx + 15 * vp.cell) / vp.scale
const farX = (divPx + split.cols * vp.cell * 2) / vp.scale
const editX = (margin + left.x * vp.cell + 4 * vp.scale + 7 * vp.cell) / vp.scale
const editY = (vp.top + (left.y + 2) * vp.lineH + vp.lineH / 2) / vp.scale
const sbX = (divPx - 1 * vp.scale) / vp.scale
const sbY = (vp.top + (left.y + 3) * vp.lineH + vp.lineH / 2) / vp.scale
const sbMoveY = sbY + 3 * vp.lineH / vp.scale
Fs.writeFileSync(process.stdout.fd,
  [ 'PR_SCALE=' + vp.scale, 'PR_CELL=' + vp.cell, 'PR_LINEH=' + vp.lineH,
    'PR_TOP=' + vp.top, 'PR_STATUS=' + vp.status,
    'PR_ORIENT=' + split.orient, 'PR_X=' + split.x, 'PR_Y=' + split.y,
    'PR_COLS=' + split.cols, 'PR_ROWS=' + split.rows,
    'PR_DIVIDER=' + split.divider, 'PR_RATIO=' + split.ratio,
    'PR_DIVPX=' + divPx,
    'PR_DIVX=' + divX, 'PR_MIDY=' + midY, 'PR_MIDX=' + midX,
    'PR_FARX=' + farX, 'PR_EDITX=' + editX, 'PR_EDITY=' + editY,
    'PR_SBX=' + sbX, 'PR_SBY=' + sbY, 'PR_SBMOVEY=' + sbMoveY,
    'PR_LEFTCOL=' + left.cols, 'PR_RIGHTCOL=' + right.cols
  ].join('\n') + '\n')
NODE
. "$PR_DIR/geom-v.sh"
cat >"$PR_DIR/drag-v.txt" <<EOF
cursor-probe $PR_DIVX $PR_MIDY
pointer-down $PR_DIVX $PR_MIDY
pointer-move $PR_MIDX $PR_MIDY
pointer-move $PR_FARX $PR_MIDY
pointer-up $PR_FARX $PR_MIDY
EOF
run_pr_host drag-v "$PR_DIR/drag-v.txt" "$PR_DIR/drag-v-steps"
node - "$PR_DIR/drag-v.out" "$PR_LEFTCOL" "$PR_RIGHTCOL" <<'NODE'
const Fs = require('fs')
const [ out, left0Arg, right0Arg ] = process.argv.slice(2)
const left0 = Number(left0Arg), right0 = Number(right0Arg)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: pane-resize V ' + m); process.exit(1) }
function field(l, k) { const m = l.match(new RegExp(' ' + k + '=([^ ]+)')); return m ? m[1] : null }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/); if (m) { steps[+m[1]] = { line: l, logs: pending }; pending = [] }
  }
  else if (l.startsWith('info ') || l.startsWith('pointer ')) pending.push(l)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  const hit = step(n).logs.find(l => re.test(l))
  if (!hit) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-16)))
  return hit
}
function none(n, re, desc) {
  if (step(n).logs.some(l => re.test(l))) fail(desc + ' unexpected ' + re)
}
const probe = has(1, /^info host_cursor kind=resize-h /, 'cursor probe')
if (!/ source=probe /.test(probe)) fail('probe source')
has(2, /^info pane_resize action=start split=root orientation=vertical ratio=0\.5000 /, 'drag start')
none(2, /^info window_request /, 'start no request')
const req3 = has(3, /^info window_request .*op=pane .*"action":"resize","split":"root","ratio":/, 'mid request')
const r3 = Number(field(req3, 'fields').match(/"ratio":([0-9.]+)/)[1])
if (!(r3 > 0.5 && r3 < 0.9)) fail('mid ratio ' + r3)
const panes3 = step(3).logs.filter(l => /^info service_pane /.test(l))
const lastPanes3 = {}
for (const l of panes3) lastPanes3[ field(l, 'pane') ] = l
const left3 = Number(field(lastPanes3['pane-0'], 'cols'))
const right3 = Number(field(lastPanes3['pane-1'], 'cols'))
if (!(left3 > left0 && right3 < right0 && left3 + right3 === left0 + right0))
  fail('mid pane rects not updated: ' + left3 + '/' + right3 + ' from ' + left0 + '/' + right0)
none(3, /^info selection action=/, 'no selection during drag')
const req4 = has(4, /^info window_request .*op=pane .*"action":"resize","split":"root","ratio":0\.900000/, 'clamp request')
const split4 = has(4, /^info service_split .*path=root .*ratio=0\.9000/, 'clamped split ratio')
const panes4 = step(4).logs.filter(l => /^info service_pane /.test(l))
const lastPanes4 = {}
for (const l of panes4) lastPanes4[ field(l, 'pane') ] = l
const left4 = Number(field(lastPanes4['pane-0'], 'cols'))
const right4 = Number(field(lastPanes4['pane-1'], 'cols'))
if (!(right4 >= 2 && left4 > right4))
  fail('clamped geometry wrong: ' + left4 + '/' + right4)
has(5, /^info pane_resize action=stop split=root orientation=vertical .*requests=2 /, 'drag stop final')
none(5, /^info window_request /, 'release no extra request')
console.log('  pane-resize V cursor/start/mid/clamp/stop PASS')
NODE
check_ppm_ink "$PR_DIR/drag-v-steps/step-02.ppm" 800 400 100
check_ppm_ink "$PR_DIR/drag-v-steps/step-03.ppm" 800 400 100
if cmp -s "$PR_DIR/drag-v-steps/step-02.ppm" "$PR_DIR/drag-v-steps/step-03.ppm"; then
  echo "test: pane-resize V PPM did not change on divider drag" >&2
  exit 1
fi
if cmp -s "$PR_DIR/drag-v-steps/step-03.ppm" "$PR_DIR/drag-v-steps/step-04.ppm"; then
  echo "test: pane-resize V PPM did not change on clamped drag" >&2
  exit 1
fi

# ---- Click-without-drag consumed; editable click unaffected; scrollbar precedence ----
cat >"$PR_DIR/click-v.txt" <<EOF
pane resize root 0.5
cursor-probe $PR_DIVX $PR_MIDY
click-at $PR_DIVX $PR_MIDY
click-at $PR_EDITX $PR_EDITY
click-at 2 200
EOF
run_pr_host click-v "$PR_DIR/click-v.txt" "$PR_DIR/click-v-steps"
node - "$PR_DIR/click-v.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: pane-resize clickV ' + m); process.exit(1) }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/); if (m) { steps[+m[1]] = { line: l, logs: pending }; pending = [] }
  }
  else if (l.startsWith('info ') || l.startsWith('pointer ')) pending.push(l)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, d) { const h = step(n).logs.find(l => re.test(l)); if (!h) fail(d + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-20))); return h }
function none(n, re, d) { if (step(n).logs.some(l => re.test(l))) fail(d + ' unexpected ' + re) }
has(1, /^info window_request .*op=pane .*"action":"resize","split":"root","ratio":0\.500000/, 'reset ratio request')
has(2, /^info host_cursor kind=resize-h /, 'hover resize cursor')
has(3, /^info pane_resize action=start split=root /, 'divider click start')
has(3, /^info pane_resize action=stop split=root .*requests=0 /, 'divider click stop no request')
none(3, /^info window_request /, 'divider click consumed')
none(3, /^info selection action=/, 'divider click no selection')
none(3, /^info window_event /, 'divider click no event')
const before = step(2).line.match(/ active_pane=(\S+)/)[1]
const after = step(3).line.match(/ active_pane=(\S+)/)[1]
if (before !== after) fail('divider click changed active pane ' + before + '->' + after)
has(4, /^info selection action=click /, 'editable click selection')
has(4, /^info window_event .*set-point/, 'editable click set-point')
none(4, /^info pane_resize action=start/, 'editable click not divider')
has(5, /^info resize edges=4 /, 'window-edge resize precedence')
none(5, /^info pane_resize action=start/, 'window-edge click not divider')
none(5, /^info selection action=/, 'window-edge click not selection')
console.log('  pane-resize V click-consume/editable/window-edge-precedence PASS')
NODE

# ---- Frameless window edge/corner resize precedence + cursor cues ----
cat >"$PR_DIR/window-edge.txt" <<EOF
cursor-probe 400 4
cursor-probe 2 200
cursor-probe 798 200
cursor-probe 400 396
cursor-probe 2 2
cursor-probe 798 2
cursor-probe 2 398
cursor-probe 798 398
cursor-probe 400 12
click-at 400 2
click-at 2 200
click-at 798 200
click-at 400 398
click-at 2 2
click-at 798 2
click-at 2 398
click-at 798 398
EOF
run_pr_host window-edge "$PR_DIR/window-edge.txt" "$PR_DIR/window-edge-steps"
node - "$PR_DIR/window-edge.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: pane-resize windowEdge ' + m); process.exit(1) }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/); if (m) { steps[+m[1]] = { line: l, logs: pending }; pending = [] }
  }
  else if (l.startsWith('info ') || l.startsWith('pointer ')) pending.push(l)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, d) { const h = step(n).logs.find(l => re.test(l)); if (!h) fail(d + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-16))); return h }
function none(n, re, d) { if (step(n).logs.some(l => re.test(l))) fail(d + ' unexpected ' + re) }
const wantKinds = [
  'resize-v', 'resize-h', 'resize-h', 'resize-v',
  'resize-nwse', 'resize-nesw', 'resize-nesw', 'resize-nwse',
  'default'
]
for (let i = 0; i < wantKinds.length; i++) {
  has(i + 1, new RegExp('^info host_cursor kind=' + wantKinds[i] + ' '),
      'edge cursor ' + (i + 1))
}
const wantEdges = [ 1, 4, 8, 2, 5, 9, 6, 10 ]
for (let i = 0; i < wantEdges.length; i++) {
  const n = i + 10
  has(n, new RegExp('^info resize edges=' + wantEdges[i] + ' '),
      'edge resize ' + (i + 1))
  none(n, /^info topbar_click /, 'edge resize topbar precedence ' + (i + 1))
  none(n, /^info selection action=/, 'edge resize no selection ' + (i + 1))
  none(n, /^info pane_resize /, 'edge resize no pane drag ' + (i + 1))
}
console.log('  pane-resize window-edge cursor/corner/precedence PASS')
NODE

cat >"$PR_DIR/scroll-v.txt" <<EOF
pane focus pane-0
open-file long.txt 1 1
pane split vertical
pane focus pane-2
pane resize root 0.5
cursor-probe $PR_SBX $PR_SBY
pointer-down $PR_SBX $PR_SBY
pointer-move $PR_SBX $PR_SBMOVEY
pointer-up $PR_SBX $PR_SBMOVEY
EOF
run_pr_host scroll-v "$PR_DIR/scroll-v.txt" "$PR_DIR/scroll-v-steps"
node - "$PR_DIR/scroll-v.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: pane-resize scrollV ' + m); process.exit(1) }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/); if (m) { steps[+m[1]] = { line: l, logs: pending }; pending = [] }
  }
  else if (l.startsWith('info ') || l.startsWith('pointer ')) pending.push(l)
}
function step(n) { if (!steps[n]) fail('missing step ' + n + ' lines=' + JSON.stringify(lines.slice(-20))) ; return steps[n] }
function has(n, re, d) { const h = step(n).logs.find(l => re.test(l)); if (!h) fail(d + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-14))); return h }
function none(n, re, d) { if (step(n).logs.some(l => re.test(l))) fail(d + ' unexpected ' + re) }
has(6, /^info host_cursor kind=pointer /, 'scrollbar cursor precedence')
has(7, /^info scrollbar_drag action=start axis=y /, 'scrollbar drag start')
none(7, /^info pane_resize action=start/, 'scrollbar not divider')
has(8, /^info window_request .*op=view-scroll /, 'scrollbar motion scroll request')
none(8, /^info window_request .*op=pane .*"action":"resize"/, 'scrollbar no resize request')
console.log('  pane-resize V scrollbar-precedence PASS')
NODE

# ---- Horizontal split probe + drag + tab precedence ----
cat >"$PR_DIR/probe-h.txt" <<'EOF'
pane max
open-file beta.txt 1 1 split horizontal
EOF
run_pr_host probe-h "$PR_DIR/probe-h.txt" "$PR_DIR/probe-h-steps"
node - "$PR_DIR/probe-h.out" >"$PR_DIR/geom-h.sh" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
let vp = null, split = null, paneSeq = -1, panes = {}
for (const l of lines) {
  let m = l.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (m) vp = { scale: +m[1], cell: +m[2], lineH: +m[3], top: +m[4], status: +m[5] }
  m = l.match(/^info service_split seq=\d+ path=root orientation=(\S+) x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) divider=(-?\d+) ratio=([0-9.]+)/)
  if (m) split = { orient: m[1], x: +m[2], y: +m[3], cols: +m[4], rows: +m[5], divider: +m[6], ratio: +m[7] }
  m = l.match(/^info service_pane seq=(\d+) pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) /)
  if (m) {
    const seq = +m[1]
    if (seq >= paneSeq) { if (seq > paneSeq) { paneSeq = seq; panes = {} }
      panes[ m[2] ] = { x: +m[3], y: +m[4], cols: +m[5], rows: +m[6] } }
  }
}
if (!vp || !split || split.orient !== 'horizontal') {
  console.error('probe-h missing horizontal split: ' + JSON.stringify({ vp, split }))
  process.exit(1)
}
const margin = 0 * vp.scale
const divPy = vp.top + split.divider * vp.lineH
const hx = (margin + (split.x + split.cols / 2) * vp.cell) / vp.scale
const hy = (divPy - vp.scale) / vp.scale
const midY = (divPy + 4 * vp.lineH) / vp.scale
const farY = (vp.top + (split.y + split.rows) * vp.lineH + 200) / vp.scale
const topPane = Object.values(panes).find(p => p.y === split.y)
const bottomPane = Object.values(panes).find(p => p.y > split.y) || topPane
Fs.writeFileSync(process.stdout.fd, [
  'PH_SCALE=' + vp.scale, 'PH_CELL=' + vp.cell, 'PH_LINEH=' + vp.lineH,
  'PH_TOP=' + vp.top, 'PH_X=' + split.x, 'PH_Y=' + split.y,
  'PH_COLS=' + split.cols, 'PH_ROWS=' + split.rows,
  'PH_DIVIDER=' + split.divider, 'PH_DIVPY=' + divPy,
  'PH_HX=' + hx, 'PH_HY=' + hy, 'PH_MIDY=' + midY, 'PH_FARY=' + farY,
  'PH_TOPROWS=' + topPane.rows, 'PH_BOTROWS=' + bottomPane.rows
].join('\n') + '\n')
NODE
. "$PR_DIR/geom-h.sh"
cat >"$PR_DIR/drag-h.txt" <<EOF
cursor-probe $PH_HX $PH_HY
pointer-down $PH_HX $PH_HY
pointer-move $PH_HX $PH_MIDY
pointer-move $PH_HX $PH_FARY
pointer-up $PH_HX $PH_FARY
EOF
run_pr_host drag-h "$PR_DIR/drag-h.txt" "$PR_DIR/drag-h-steps"
node - "$PR_DIR/drag-h.out" "$PH_TOPROWS" "$PH_BOTROWS" <<'NODE'
const Fs = require('fs')
const [ out, top0Arg, bot0Arg ] = process.argv.slice(2)
const top0 = Number(top0Arg), bot0 = Number(bot0Arg)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: pane-resize H ' + m); process.exit(1) }
function field(l, k) { const m = l.match(new RegExp(' ' + k + '=([^ ]+)')); return m ? m[1] : null }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/); if (m) { steps[+m[1]] = { line: l, logs: pending }; pending = [] }
  }
  else if (l.startsWith('info ') || l.startsWith('pointer ')) pending.push(l)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, d) { const h = step(n).logs.find(l => re.test(l)); if (!h) fail(d + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-16))); return h }
function none(n, re, d) { if (step(n).logs.some(l => re.test(l))) fail(d + ' unexpected ' + re) }
has(1, /^info host_cursor kind=resize-v /, 'horizontal cursor probe')
has(2, /^info pane_resize action=start split=root orientation=horizontal ratio=0\.5000 /, 'horizontal drag start')
has(3, /^info window_request .*op=pane .*"action":"resize","split":"root","ratio":/, 'horizontal mid request')
const req3 = step(3).logs.find(l => /^info window_request .*op=pane .*"action":"resize"/.test(l))
const r3 = Number(req3.match(/"ratio":([0-9.]+)/)[1])
if (!(r3 > 0.5 && r3 < 0.9)) fail('horizontal mid ratio ' + r3)
const lastPanes = {}
for (const l of step(3).logs.filter(l => /^info service_pane /.test(l)))
  lastPanes[ field(l, 'pane') ] = l
const p0 = Object.values(lastPanes)[0], p1 = Object.values(lastPanes)[1]
const rows = Object.values(lastPanes).map(l => Number(field(l, 'rows'))).sort((a, b) => a - b)
if (!(rows[0] < bot0 && rows[1] > top0 && rows[0] + rows[1] === top0 + bot0))
  fail('horizontal rows not updated: ' + JSON.stringify(rows) + ' from ' + top0 + '/' + bot0)
has(4, /^info window_request .*op=pane .*"action":"resize","split":"root","ratio":0\.900000/, 'horizontal clamp request')
has(4, /^info service_split .*path=root orientation=horizontal .*ratio=0\.9000/, 'horizontal clamp ratio')
const lastPanes4 = {}
for (const l of step(4).logs.filter(l => /^info service_pane /.test(l)))
  lastPanes4[ field(l, 'pane') ] = l
const rows4 = Object.values(lastPanes4).map(l => Number(field(l, 'rows')))
if (!rows4.every(r => r >= 2))
  fail('horizontal clamp rows below min: ' + JSON.stringify(rows4))
has(5, /^info pane_resize action=stop split=root orientation=horizontal .*requests=2 /, 'horizontal drag stop')
console.log('  pane-resize H cursor/start/mid/clamp/stop PASS')
NODE
check_ppm_ink "$PR_DIR/drag-h-steps/step-02.ppm" 800 400 100
check_ppm_ink "$PR_DIR/drag-h-steps/step-03.ppm" 800 400 100
if cmp -s "$PR_DIR/drag-h-steps/step-02.ppm" "$PR_DIR/drag-h-steps/step-03.ppm"; then
  echo "test: pane-resize H PPM did not change on divider drag" >&2
  exit 1
fi
check_ppm_ink "$PR_DIR/drag-h-steps/step-04.ppm" 800 400 100
if cmp -s "$PR_DIR/drag-h-steps/step-03.ppm" "$PR_DIR/drag-h-steps/step-04.ppm"; then
  echo "test: pane-resize H PPM did not change on clamped drag" >&2
  exit 1
fi

# ---- Pane close regression after resized split; ratios preserved service-side ----
stop_pr_service
PR_CLOSE_RUNTIME="$PR_DIR/close-runtime"
start_pr_service "$PR_CLOSE_RUNTIME"
cat >"$PR_DIR/close-reg.txt" <<'EOF'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
pane resize root 0.35
pane close pane-1
EOF
run_pr_host close-reg "$PR_DIR/close-reg.txt" "$PR_DIR/close-reg-steps"
node - "$PR_DIR/close-reg.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: pane-resize closeReg ' + m); process.exit(1) }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/); if (m) { steps[+m[1]] = { line: l, logs: pending }; pending = [] }
  }
  else if (l.startsWith('info ')) pending.push(l)
}
function has(n, re, d) { const h = steps[n] && steps[n].logs.find(l => re.test(l)); if (!h) fail(d + ' missing ' + re); return h }
has(4, /^info window_request .*op=pane .*"action":"close","pane":"pane-1"/, 'pane close request after resize')
const lay = [...lines].reverse().find(l => /^info service_view /.test(l))
const lm = lay && lay.match(/ size=(\d+)x(\d+)/)
if (!lm) fail('missing layout size')
const W = Number(lm[1]), H = Number(lm[2])
const pane = [...lines].reverse().find(l => /^info service_pane /.test(l))
const pm = pane && pane.match(/pane=pane-0 .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) /)
if (!pm) fail('missing remaining pane geometry')
if (+pm[1] !== 0 || +pm[2] !== 0 || +pm[3] !== W || +pm[4] !== H - 1)
  fail('remaining pane not full no-tab content size: ' + JSON.stringify({ W, H, pane }))
console.log('  pane-resize close/split regression PASS')
NODE

stop_pr_service

# ---- Restore ratio rendering: create via command agent, restart, attach host ----
PR_RESTORE_DIR="$PR_DIR/restore"
PR_RESTORE_RUNTIME="$PR_RESTORE_DIR/runtime"
PR_RESTORE_FILE="$PR_RESTORE_DIR/restore.json"
mkdir -p "$PR_RESTORE_RUNTIME"
chmod 700 "$PR_RESTORE_RUNTIME"
start_pr_service "$PR_RESTORE_RUNTIME" "$PR_RESTORE_FILE"
cat >"$PR_RESTORE_DIR/setup.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-file","path":"alpha.txt","line":1,"col":1}}
{"op":"raw","request":{"op":"open-file","path":"beta.txt","open_in":"split","orientation":"vertical"}}
{"op":"raw","request":{"op":"pane","action":"resize","split":"root","ratio":0.3}}
{"op":"raw","request":{"op":"restore-save"}}
EOF
node "$AGENT_CLI" --socket "$PR_SOCK" --token-file "$PR_TOKEN" --role command \
  --session ses_pr_restore <"$PR_RESTORE_DIR/setup.jsonl" \
  >"$PR_RESTORE_DIR/setup.out" 2>"$PR_RESTORE_DIR/setup.err"
grep -q '"ok":true' "$PR_RESTORE_DIR/setup.out" || {
  echo "test: pane-resize restore setup failed" >&2
  cat "$PR_RESTORE_DIR/setup.out" "$PR_RESTORE_DIR/setup.err" >&2 || true
  exit 1
}
[ -f "$PR_RESTORE_FILE" ] || {
  echo "test: pane-resize restore file missing" >&2
  exit 1
}
stop_pr_service
PR_RESTORE_RUNTIME2="$PR_RESTORE_DIR/runtime2"
start_pr_service "$PR_RESTORE_RUNTIME2" "$PR_RESTORE_FILE"
cat >"$PR_RESTORE_DIR/restored.txt" <<'EOF'
scroll 0
EOF
run_pr_host restored "$PR_RESTORE_DIR/restored.txt" "$PR_RESTORE_DIR/restored-steps"
node - "$PR_DIR/restored.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const split = [...lines].reverse().find(l => /^info service_split .*path=root orientation=vertical .*ratio=0\.3000/.test(l))
if (!split) {
  console.error('test: pane-resize restored split ratio missing')
  process.exit(1)
}
let panes = {}
for (const l of lines) {
  const m = l.match(/^info service_pane seq=(\d+) pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(-?\d+)/)
  if (m) panes[ m[2] ] = { cols: +m[5], rows: +m[6] }
}
const sm = split.match(/ cols=(\d+) /)
const totalCols = sm ? Number(sm[1]) : 0
const p0 = panes['pane-0'], p1 = panes['pane-1']
if (!p0 || !p1 || !(p0.cols < p1.cols && p0.cols + p1.cols === totalCols)) {
  console.error('unexpected restored panes: ' + JSON.stringify(panes) +
    ' total=' + totalCols)
  process.exit(1)
}
console.log('  pane-resize restored ratio layout PASS')
NODE

stop_pr_service

# Token/secret non-leak across all logs/PPMS.
for f in "$PR_DIR"/*.out "$PR_DIR"/*.err "$PR_DIR"/svc-*.out "$PR_DIR"/svc-*.err "$PR_DIR"/restore/*.out "$PR_DIR"/restore/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$PR_TOKEN_VALUE" "$f"; then
    echo "test: pane-resize token leaked into $f" >&2
    exit 1
  fi
done
if grep -aFq "$PR_TOKEN_VALUE" "$PR_DIR"/*.ppm "$PR_DIR"/*/step-*.ppm 2>/dev/null; then
  echo "test: pane-resize token leaked into PPM" >&2
  exit 1
fi

echo "test: PASS host pane resize divider drag/geometry/cursor/precedence/restore/PPM/token under Weston"
