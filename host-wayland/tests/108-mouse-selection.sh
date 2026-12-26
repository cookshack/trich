#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 108. Mouse text selection in editable core and service (legacy + windowed):
# press/drag anchor->point across lines/newlines, release leaves selection,
# plain click clears mark, shift-click extends from active mark or previous
# point, double-click word/glyph run, triple-click line (CodeMirror semantics:
# includes trailing newline when present), wide/combining/tab display cells,
# horizontal scroll.x and scrolled/start_line window lines, outside-pane
# motion/release no stray requests, exact A-w copy/C-w cut and C-g/Escape clear,
# Dir read-only drag uses the host visual text layer and A-w copy, plus
# selection PPM/log/offset evidence.
SEL_DIR="$TMP/selmouse"
SEL_RUNTIME="$SEL_DIR/runtime"
SEL_WORK="$SEL_DIR/work"
SEL_SOCK="$SEL_RUNTIME/context.sock"
SEL_TOKEN="$SEL_RUNTIME/token"
mkdir -p "$SEL_RUNTIME" "$SEL_WORK"
chmod 700 "$SEL_RUNTIME"
node - "$SEL_WORK" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const work = process.argv[2]
for (const mode of [ 'legacy', 'windowed' ]) {
  const w = (name, text) => Fs.writeFileSync(Path.join(work, name + '-' + mode + '.txt'), text)
  w('drag', 'alpha beta\nsecond line\nthird line\n')
  w('cut', 'alpha beta\nsecond line\n')
  w('copy', 'alpha beta\nsecond line\n')
  w('paste', '')
  w('clear', 'alpha beta\nsecond line\nthird line\n')
  w('shift', 'alpha beta\nsecond line\n')
  w('word', 'alpha beta\nsecond line\n')
  w('wide', 'a\tb 中x e\u0301z\n')
  w('scrollx', 'abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ\n')
  let long = ''
  for (let i = 0; i < 400; i++) long += 'line' + String(i).padStart(2, '0') + ' abc\n'
  w('long', long)
  w('outside', 'alpha beta\nsecond line\n')
}
Fs.writeFileSync(Path.join(work, 'probe-long.txt'),
  Array.from({ length: 400 }, (_, i) =>
    'line' + String(i).padStart(2, '0') + ' abc').join('\n') + '\n')
NODE
printf '{"type":"server.connected","data":{}}\n' >"$SEL_DIR/events.jsonl"
PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket \
  --runtime-dir "$SEL_RUNTIME" --work "$SEL_WORK" \
  --context-id ctx-host-selmouse --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SEL_DIR/events.jsonl" \
  >"$SEL_DIR/svc.out" 2>"$SEL_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SEL_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: selmouse service exited early" >&2
    cat "$SEL_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SEL_SOCK" ] || {
  echo "test: selmouse context socket did not appear" >&2
  cat "$SEL_DIR/svc.err" >&2 || true
  exit 1
}

run_sel_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$SEL_DIR/$name-steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$SEL_SOCK" --token-file "$SEL_TOKEN" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$SEL_DIR/$name-steps" --ppm "$SEL_DIR/$name.ppm" \
    "$@" >"$SEL_DIR/$name.out" 2>"$SEL_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: selmouse host $name exited $rc" >&2
    cat "$SEL_DIR/$name.out" "$SEL_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$SEL_DIR/$name.err" || {
    echo "test: selmouse host $name missing ready stage" >&2
    cat "$SEL_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$SEL_DIR/$name.out"; then
    echo "test: selmouse host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$SEL_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$SEL_DIR/$name.out"; then
    echo "test: selmouse host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$SEL_DIR/$name.out" >&2 || true
    exit 1
  fi
}

run_core_host() {
  name=$1
  script=$2
  text=$3
  shift 3
  mkdir -p "$SEL_DIR/$name-steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
    --text "$text" --exit-after-ready --width 400 --height 220 --no-syntax \
    --script "$script" --ppm-step-dir "$SEL_DIR/$name-steps" \
    --ppm "$SEL_DIR/$name.ppm" "$@" \
    >"$SEL_DIR/$name.out" 2>"$SEL_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: selmouse core $name exited $rc" >&2
    cat "$SEL_DIR/$name.out" "$SEL_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$SEL_DIR/$name.err" || {
    echo "test: selmouse core $name missing ready stage" >&2
    cat "$SEL_DIR/$name.err" >&2 || true
    exit 1
  }
}

# ---- service probe geometry (800x420, dark, no-syntax) ----
printf '# probe\n' >"$SEL_DIR/probe-core.txt"
run_core_host probe-core "$SEL_DIR/probe-core.txt" \
  'alpha beta
second line
third line
' --ppm "$SEL_DIR/core-base.ppm"
printf '# probe\n' >"$SEL_DIR/probe-wide.txt"
CORE_WIDE_TEXT=$(node -e 'process.stdout.write("a\tb 中x e\u0301z\n")')
run_core_host probe-wide "$SEL_DIR/probe-wide.txt" "$CORE_WIDE_TEXT" \
  --ppm "$SEL_DIR/core-wide-base.ppm"
printf 'open-file drag-legacy.txt 1 1\n' >"$SEL_DIR/probe.txt"
run_sel_host probe "$SEL_DIR/probe.txt" --width 800 --height 420 --no-syntax
printf 'open-file probe-long.txt 1 1\n' >"$SEL_DIR/probe-long.txt"
run_sel_host probe-long "$SEL_DIR/probe-long.txt" --width 800 --height 420 --no-syntax

# Generate all pointer scripts from reported viewport/gutter geometry.
node - "$SEL_DIR" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.argv[2]
function geom(outFile, surface) {
  const text = Fs.readFileSync(outFile, 'utf8')
  const vp = text.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!vp) throw new Error('missing viewport in ' + outFile)
  const scale = Number(vp[1]), cell = Number(vp[2]), lineH = Number(vp[3])
  const top = Number(vp[4]), statusTop = Number(vp[5])
  const re = new RegExp('info gutter surface=' + surface + ' .*', 'g')
  const gl = text.match(re)
  if (!gl || !gl.length) throw new Error('missing gutter in ' + outFile)
  const g = gl[gl.length - 1].split(' ')
  const field = (name) => {
    const p = g.find(x => x.startsWith(name + '='))
    if (!p) throw new Error('missing ' + name + ' in ' + outFile)
    return Number(p.slice(name.length + 1))
  }
  return { scale, cell, lineH, top, statusTop,
           x0: field('x0'), text_x0: field('text_x0'), gutterTop: field('top') }
}
function coord(g) {
  const x = (col, scroll = 0) => ((g.text_x0 + (col - scroll + 0.5) * g.cell) / g.scale).toFixed(3)
  const y = (row) => ((g.gutterTop + (row + 0.5) * g.lineH) / g.scale).toFixed(3)
  const dirX = (col) => ((g.x0 + (col + 0.5) * g.cell) / g.scale).toFixed(3)
  const outX = ((800 + 50) / g.scale).toFixed(3)
  const outY = ((g.top + 2 * g.lineH) / g.scale).toFixed(3)
  return { x, y, dirX, outX, outY }
}
const coreMain = geom(Path.join(dir, 'probe-core.out'), 'core')
const coreWide = geom(Path.join(dir, 'probe-wide.out'), 'core')
const svc = geom(Path.join(dir, 'probe.out'), 'editable')
const svcLong = geom(Path.join(dir, 'probe-long.out'), 'editable')
const cm = coord(coreMain)
const cw = coord(coreWide)
const sv = coord(svc)
const sl = coord(svcLong)
const write = (name, lines) => Fs.writeFileSync(Path.join(dir, name), lines.join('\n') + '\n')

// Core scripts
write('core-drag.txt', [ 'drag-at ' + cm.x(1) + ' ' + cm.y(0) + ' ' + cm.x(5) + ' ' + cm.y(1) ])
write('core-shift.txt', [
  'drag-at ' + cm.x(1) + ' ' + cm.y(0) + ' ' + cm.x(3) + ' ' + cm.y(0),
  'shift-click-at ' + cm.x(9) + ' ' + cm.y(0),
  'click-at ' + cm.x(5) + ' ' + cm.y(0),
  'shift-click-at ' + cm.x(2) + ' ' + cm.y(0),
])
write('core-word.txt', [
  'double-click-at ' + cm.x(7) + ' ' + cm.y(0),
  'triple-click-at ' + cm.x(2) + ' ' + cm.y(1),
])
write('core-clear.txt', [
  'drag-at ' + cm.x(1) + ' ' + cm.y(0) + ' ' + cm.x(5) + ' ' + cm.y(1),
  'click-at ' + cm.x(4) + ' ' + cm.y(0),
])
write('core-outside.txt', [
  'pointer-down ' + cm.x(1) + ' ' + cm.y(0),
  'pointer-move ' + cm.outX + ' ' + cm.outY,
  'pointer-up ' + cm.outX + ' ' + cm.outY,
])
write('core-wide.txt', [
  'drag-at ' + cw.x(10) + ' ' + cw.y(0) + ' ' + cw.x(15) + ' ' + cw.y(0),
  'click-at ' + cw.x(8) + ' ' + cw.y(0),
  'click-at ' + cw.x(11) + ' ' + cw.y(0),
  'click-at ' + cw.x(15) + ' ' + cw.y(0),
  'double-click-at ' + cw.x(14) + ' ' + cw.y(0),
])
write('core-last.txt', [ 'triple-click-at ' + cm.x(2) + ' ' + cm.y(1) ])
write('core-time.txt', [
  'click-at ' + cm.x(2) + ' ' + cm.y(0) + ' 1000',
  'click-at ' + cm.x(2) + ' ' + cm.y(0) + ' 1400',
  'click-at ' + cm.x(2) + ' ' + cm.y(0) + ' 1400',
  'click-at ' + cm.x(2) + ' ' + cm.y(0) + ' 1801',
])
write('core-margin.txt', [
  'click-at 7 ' + cm.y(0),
  'drag-at 7 ' + cm.y(0) + ' ' + cm.x(3) + ' ' + cm.y(0),
])

// Service scripts (one fresh file per scenario per mode).
for (const mode of [ 'legacy', 'windowed' ]) {
  write('drag-' + mode + '.txt', [
    'open-file drag-' + mode + '.txt 1 1',
    'drag-at ' + sv.x(1) + ' ' + sv.y(0) + ' ' + sv.x(5) + ' ' + sv.y(1),
  ])
  write('cut-' + mode + '.txt', [
    'open-file cut-' + mode + '.txt 1 1',
    'drag-at ' + sv.x(1) + ' ' + sv.y(0) + ' ' + sv.x(5) + ' ' + sv.y(1),
    'key C-w',
    'key C-x C-s',
  ])
  write('copy-' + mode + '.txt', [
    'open-file copy-' + mode + '.txt 1 1',
    'drag-at ' + sv.x(1) + ' ' + sv.y(0) + ' ' + sv.x(5) + ' ' + sv.y(1),
    'key A-w',
    'open-file paste-' + mode + '.txt 1 1',
    'key C-y',
    'key C-x C-s',
  ])
  write('clear-' + mode + '.txt', [
    'open-file clear-' + mode + '.txt 1 1',
    'drag-at ' + sv.x(1) + ' ' + sv.y(0) + ' ' + sv.x(5) + ' ' + sv.y(1),
    'key C-g',
    'drag-at ' + sv.x(1) + ' ' + sv.y(0) + ' ' + sv.x(3) + ' ' + sv.y(0),
    'key Escape',
  ])
  write('shift-' + mode + '.txt', [
    'open-file shift-' + mode + '.txt 1 1',
    'drag-at ' + sv.x(1) + ' ' + sv.y(0) + ' ' + sv.x(3) + ' ' + sv.y(0),
    'shift-click-at ' + sv.x(9) + ' ' + sv.y(0),
    'click-at ' + sv.x(5) + ' ' + sv.y(0),
    'shift-click-at ' + sv.x(2) + ' ' + sv.y(0),
  ])
  write('word-' + mode + '.txt', [
    'open-file word-' + mode + '.txt 1 1',
    'double-click-at ' + sv.x(7) + ' ' + sv.y(0),
    'triple-click-at ' + sv.x(2) + ' ' + sv.y(1),
  ])
  write('wide-' + mode + '.txt', [
    'open-file wide-' + mode + '.txt 1 1',
    'drag-at ' + sv.x(10) + ' ' + sv.y(0) + ' ' + sv.x(15) + ' ' + sv.y(0),
    'click-at ' + sv.x(8) + ' ' + sv.y(0),
    'click-at ' + sv.x(11) + ' ' + sv.y(0),
    'click-at ' + sv.x(15) + ' ' + sv.y(0),
    'double-click-at ' + sv.x(14) + ' ' + sv.y(0),
  ])
  write('scrollx-' + mode + '.txt', [
    'open-file scrollx-' + mode + '.txt 1 1',
    'scroll-to-x 4',
    'drag-at ' + sv.x(6, 4) + ' ' + sv.y(0) + ' ' + sv.x(12, 4) + ' ' + sv.y(0),
  ])
  write('long-' + mode + '.txt', [
    'open-file long-' + mode + '.txt 1 1',
    'scroll 300',
    'drag-at ' + sl.x(0) + ' ' + sl.y(0) + ' ' + sl.x(2) + ' ' + sl.y(1),
  ])
  write('outside-' + mode + '.txt', [
    'open-file outside-' + mode + '.txt 1 1',
    'pointer-down ' + sv.x(1) + ' ' + sv.y(0),
    'pointer-move ' + sv.outX + ' ' + sv.outY,
    'pointer-up ' + sv.outX + ' ' + sv.outY,
  ])
  write('dir-' + mode + '.txt', [
    'open-dir .',
    'drag-at ' + sv.dirX(2) + ' ' + sv.y(10) + ' ' + sv.dirX(4) + ' ' + sv.y(12),
    'key A-w',
  ])
}
NODE

# ---- Core selection: drag, shift-click, word/line, clear, outside, wide ----
CORE_TEXT='alpha beta
second line
third line
'
run_core_host core-drag "$SEL_DIR/core-drag.txt" "$CORE_TEXT"
grep -q '^info selection action=drag source=pointer view="" pane="" line=1 col=5 anchor=1 point=16 ok=1$' "$SEL_DIR/core-drag.out" || {
  echo "test: core multi-line drag selection log missing" >&2
  grep '^info selection ' "$SEL_DIR/core-drag.out" >&2 || true; exit 1; }
grep -q '^info selection_drag stop=1 active=1 anchor=1 point=16$' "$SEL_DIR/core-drag.out" || {
  echo "test: core drag release log missing" >&2
  grep 'selection_drag' "$SEL_DIR/core-drag.out" >&2 || true; exit 1; }
grep -q '^info core input=command command="set-selection" ok=1 point=16 ' "$SEL_DIR/core-drag.out" || {
  echo "test: core set-selection command log missing" >&2
  grep '^info core input' "$SEL_DIR/core-drag.out" >&2 || true; exit 1; }

run_core_host core-shift "$SEL_DIR/core-shift.txt" "$CORE_TEXT"
grep -q '^info selection action=shift-click source=pointer view="" pane="" line=0 col=9 anchor=1 point=9 ok=1$' "$SEL_DIR/core-shift.out" || {
  echo "test: core shift-click anchor from mark log missing" >&2
  grep '^info selection ' "$SEL_DIR/core-shift.out" >&2 || true; exit 1; }
grep -q '^info selection action=shift-click source=pointer view="" pane="" line=0 col=2 anchor=5 point=2 ok=1$' "$SEL_DIR/core-shift.out" || {
  echo "test: core shift-click from previous point log missing" >&2
  grep '^info selection ' "$SEL_DIR/core-shift.out" >&2 || true; exit 1; }

run_core_host core-word "$SEL_DIR/core-word.txt" "$CORE_TEXT"
grep -q '^info selection action=double-click source=pointer view="" pane="" line=0 col=7 anchor=6 point=10 ok=1$' "$SEL_DIR/core-word.out" || {
  echo "test: core double-click word range log missing" >&2
  grep '^info selection ' "$SEL_DIR/core-word.out" >&2 || true; exit 1; }
grep -q '^info selection action=triple-click source=pointer view="" pane="" line=1 col=2 anchor=11 point=23 ok=1$' "$SEL_DIR/core-word.out" || {
  echo "test: core triple-click line range log missing" >&2
  grep '^info selection ' "$SEL_DIR/core-word.out" >&2 || true; exit 1; }

run_core_host core-clear "$SEL_DIR/core-clear.txt" "$CORE_TEXT"
grep -q '^info core input=command command="mark-unset" ok=1 ' "$SEL_DIR/core-clear.out" || {
  echo "test: core plain click did not clear mark" >&2
  grep '^info core input' "$SEL_DIR/core-clear.out" >&2 || true; exit 1; }

run_core_host core-outside "$SEL_DIR/core-outside.txt" "$CORE_TEXT"
[ "$(grep -c '^info core input=command command="set-selection"' "$SEL_DIR/core-outside.out" || true)" -eq 0 ] || {
  echo "test: core outside drag dispatched set-selection" >&2
  grep '^info core input' "$SEL_DIR/core-outside.out" >&2 || true; exit 1; }
[ "$(grep -c '^info core input=command command="set-point"' "$SEL_DIR/core-outside.out" || true)" -eq 1 ] || {
  echo "test: core outside drag sent stray set-point" >&2
  grep '^info core input' "$SEL_DIR/core-outside.out" >&2 || true; exit 1; }
grep -q '^info selection_drag skip=1 reason=outside ' "$SEL_DIR/core-outside.out" || {
  echo "test: core outside drag skip log missing" >&2
  grep 'selection_drag' "$SEL_DIR/core-outside.out" >&2 || true; exit 1; }

run_core_host core-wide "$SEL_DIR/core-wide.txt" "$CORE_WIDE_TEXT"
grep -q '^info selection action=drag source=pointer view="" pane="" line=0 col=15 anchor=4 point=12 ok=1$' "$SEL_DIR/core-wide.out" || {
  echo "test: core wide/combining/tab drag offsets missing" >&2
  grep '^info selection ' "$SEL_DIR/core-wide.out" >&2 || true; exit 1; }
grep -q '^info selection action=click source=pointer view="" pane="" line=0 col=8 anchor=2 point=2 ok=1$' "$SEL_DIR/core-wide.out" || {
  echo "test: core tab-end cell offset missing" >&2
  grep '^info selection ' "$SEL_DIR/core-wide.out" >&2 || true; exit 1; }
grep -q '^info selection action=click source=pointer view="" pane="" line=0 col=11 anchor=4 point=4 ok=1$' "$SEL_DIR/core-wide.out" || {
  echo "test: core wide glyph cell offset missing" >&2
  grep '^info selection ' "$SEL_DIR/core-wide.out" >&2 || true; exit 1; }
grep -q '^info selection action=click source=pointer view="" pane="" line=0 col=15 anchor=12 point=12 ok=1$' "$SEL_DIR/core-wide.out" || {
  echo "test: core combining advance cell offset missing" >&2
  grep '^info selection ' "$SEL_DIR/core-wide.out" >&2 || true; exit 1; }
grep -q '^info selection action=double-click source=pointer view="" pane="" line=0 col=14 anchor=9 point=13 ok=1$' "$SEL_DIR/core-wide.out" || {
  echo "test: core combining word range missing" >&2
  grep '^info selection ' "$SEL_DIR/core-wide.out" >&2 || true; exit 1; }

# Last line without trailing newline: triple-click selects line text only.
run_core_host core-last "$SEL_DIR/core-last.txt" 'alpha
last'
grep -q '^info selection action=triple-click source=pointer view="" pane="" line=1 col=2 anchor=6 point=10 ok=1$' "$SEL_DIR/core-last.out" || {
  echo "test: core last-line triple-click newline semantics missing" >&2
  grep '^info selection ' "$SEL_DIR/core-last.out" >&2 || true; exit 1; }

# Multi-click detection uses explicit Wayland time (400ms window, 4px tolerance).
run_core_host core-time "$SEL_DIR/core-time.txt" "$CORE_TEXT"
grep -q '^info selection action=click source=pointer view="" pane="" line=0 col=2 anchor=2 point=2 ok=1$' "$SEL_DIR/core-time.out" || {
  echo "test: core timed click 1 missing" >&2
  grep '^info selection ' "$SEL_DIR/core-time.out" >&2 || true; exit 1; }
grep -q '^info selection action=double-click source=pointer view="" pane="" line=0 col=2 anchor=0 point=5 ok=1$' "$SEL_DIR/core-time.out" || {
  echo "test: core timed double-click missing" >&2
  grep '^info selection ' "$SEL_DIR/core-time.out" >&2 || true; exit 1; }
grep -q '^info selection action=triple-click source=pointer view="" pane="" line=0 col=2 anchor=0 point=11 ok=1$' "$SEL_DIR/core-time.out" || {
  echo "test: core timed triple-click missing" >&2
  grep '^info selection ' "$SEL_DIR/core-time.out" >&2 || true; exit 1; }
[ "$(grep -c '^info selection action=click source=pointer view="" pane="" line=0 col=2 anchor=2 point=2 ok=1$' "$SEL_DIR/core-time.out")" -eq 2 ] || {
  echo "test: core timed click after >400ms did not reset to single click" >&2
  grep '^info selection ' "$SEL_DIR/core-time.out" >&2 || true; exit 1; }

# Margin clicks/drags do not hit editable text or dispatch edit commands.
run_core_host core-margin "$SEL_DIR/core-margin.txt" "$CORE_TEXT"
[ "$(grep -c '^info core input=command command="\(set-point\|set-selection\|mark-unset\)"' "$SEL_DIR/core-margin.out" || true)" -eq 0 ] || {
  echo "test: core margin click/drag dispatched edit commands" >&2
  grep '^info core input' "$SEL_DIR/core-margin.out" >&2 || true; exit 1; }
[ "$(grep -c '^info selection ' "$SEL_DIR/core-margin.out" || true)" -eq 0 ] || {
  echo "test: core margin click/drag logged a selection" >&2
  grep '^info selection ' "$SEL_DIR/core-margin.out" >&2 || true; exit 1; }

node - "$SEL_DIR" <<'NODE'
const Fs = require('fs')
const dir = process.argv[2]
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
function countColor(file, r, g, b) {
  const im = readPPM(file)
  let n = 0
  for (let i = 0; i + 2 < im.d.length; i += 3)
    if (im.d[i] === r && im.d[i + 1] === g && im.d[i + 2] === b) n++
  return n
}
const sel = [ 8, 62, 85 ]
const base = countColor(dir + '/core-base.ppm', ...sel)
const drag = countColor(dir + '/core-drag.ppm', ...sel)
const clear1 = countColor(dir + '/core-clear-steps/step-01.ppm', ...sel)
const clear2 = countColor(dir + '/core-clear-steps/step-02.ppm', ...sel)
if (!(drag > base + 50))
  throw new Error('core drag selection PPM missing base=' + base + ' drag=' + drag)
if (!(clear1 > clear2 + 20))
  throw new Error('core click did not clear selection PPM selected=' + clear1 + ' cleared=' + clear2)
console.log('  core selection PPM base=' + base + ' drag=' + drag + ' click-clear=' + clear2 + ' PASS')
NODE
for f in core-drag core-shift core-word core-clear core-outside core-wide core-last core-time core-margin; do
  check_ppm_ink "$SEL_DIR/$f.ppm" 400 220 100
done
echo "test: PASS core mouse text selection (drag/shift/word/line/clear/outside/wide/time/margin) + PPM"

# ---- Service legacy + windowed ----
for mode in legacy windowed; do
  mode_arg=""
  if [ "$mode" = windowed ]; then mode_arg="--windowed-view"; fi
  for name in drag cut copy clear shift word wide scrollx long outside dir; do
    run_sel_host "$name-$mode" "$SEL_DIR/$name-$mode.txt" \
      --width 800 --height 420 --no-syntax $mode_arg
  done
  # drag: multi-line selection + release leaves selection active + PPM
  grep -q '^info selection action=drag source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=1 col=5 anchor=1 point=16 ok=1$' "$SEL_DIR/drag-$mode.out" || {
    echo "test: sel $mode multi-line drag selection log missing" >&2
    grep '^info selection ' "$SEL_DIR/drag-$mode.out" >&2 || true; exit 1; }
  grep -q 'window_event type=apply .*event=\["command","set-selection","1","16"\]' "$SEL_DIR/drag-$mode.out" || {
    echo "test: sel $mode atomic set-selection event missing" >&2
    grep 'window_event' "$SEL_DIR/drag-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection_drag stop=1 active=1 anchor=1 point=16$' "$SEL_DIR/drag-$mode.out" || {
    echo "test: sel $mode release log missing" >&2
    grep 'selection_drag' "$SEL_DIR/drag-$mode.out" >&2 || true; exit 1; }
  # cut exact region
  [ "$(cat "$SEL_WORK/cut-$mode.txt")" = "ad line" ] || {
    echo "test: sel $mode wait cut file content mismatch" >&2
    od -An -tc "$SEL_WORK/cut-$mode.txt" >&2 || true; exit 1; }
  # Note: printf file had trailing newline; shell $(cat) strips it. Check bytes exactly.
  node - "$SEL_WORK/cut-$mode.txt" <<'NODE'
const Fs = require('fs')
const got = Fs.readFileSync(process.argv[2], 'utf8')
if (got !== 'ad line\n') {
  console.error('test: sel cut exact selection mismatch: ' + JSON.stringify(got))
  process.exit(1)
}
NODE
  # copy exact region via A-w then paste into empty buffer and save
  node - "$SEL_WORK/paste-$mode.txt" <<'NODE'
const Fs = require('fs')
const got = Fs.readFileSync(process.argv[2], 'utf8')
if (got !== 'lpha beta\nsecon') {
  console.error('test: sel copy exact selection mismatch: ' + JSON.stringify(got))
  process.exit(1)
}
NODE
  # clear via C-g and Escape: PPM selection fill toggles off
  node - "$SEL_DIR" "$mode" <<'NODE'
const Fs = require('fs')
const dir = process.argv[2], mode = process.argv[3]
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  tok(); tok(); tok(); p++
  return { d: b.subarray(p) }
}
function countColor(file) {
  const im = readPPM(file)
  let n = 0
  for (let i = 0; i + 2 < im.d.length; i += 3)
    if (im.d[i] === 8 && im.d[i + 1] === 62 && im.d[i + 2] === 85) n++
  return n
}
const base = countColor(dir + '/clear-' + mode + '-steps/step-01.ppm')
const first = countColor(dir + '/clear-' + mode + '-steps/step-02.ppm')
const cleared1 = countColor(dir + '/clear-' + mode + '-steps/step-03.ppm')
const second = countColor(dir + '/clear-' + mode + '-steps/step-04.ppm')
const cleared2 = countColor(dir + '/clear-' + mode + '-steps/step-05.ppm')
if (!(first > base + 40 && second > base + 20))
  throw new Error('sel ' + mode + ' drag selection PPM missing base=' + base + ' first=' + first + ' second=' + second)
if (!(cleared1 < first && cleared2 < second))
  throw new Error('sel ' + mode + ' C-g/Escape did not clear selection PPM first=' + first + '/' + cleared1 + ' second=' + second + '/' + cleared2)
console.log('  sel ' + mode + ' selection PPM base=' + base + ' drag=' + first + ' C-g=' + cleared1 + ' Escape=' + cleared2 + ' PASS')
NODE
  # shift-click
  grep -q '^info selection action=shift-click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=9 anchor=1 point=9 ok=1$' "$SEL_DIR/shift-$mode.out" || {
    echo "test: sel $mode shift-click from mark log missing" >&2
    grep '^info selection ' "$SEL_DIR/shift-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection action=shift-click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=2 anchor=5 point=2 ok=1$' "$SEL_DIR/shift-$mode.out" || {
    echo "test: sel $mode shift-click from previous point log missing" >&2
    grep '^info selection ' "$SEL_DIR/shift-$mode.out" >&2 || true; exit 1; }
  grep -q 'window_event type=apply .*event=\["command","mark-unset"\]' "$SEL_DIR/shift-$mode.out" || {
    echo "test: sel $mode plain click did not clear mark" >&2
    grep 'window_event' "$SEL_DIR/shift-$mode.out" >&2 || true; exit 1; }
  # double/triple click
  grep -q '^info selection action=double-click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=7 anchor=6 point=10 ok=1$' "$SEL_DIR/word-$mode.out" || {
    echo "test: sel $mode double-click word log missing" >&2
    grep '^info selection ' "$SEL_DIR/word-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection action=triple-click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=1 col=2 anchor=11 point=23 ok=1$' "$SEL_DIR/word-$mode.out" || {
    echo "test: sel $mode triple-click line log missing" >&2
    grep '^info selection ' "$SEL_DIR/word-$mode.out" >&2 || true; exit 1; }
  # wide/combining/tab cells
  grep -q '^info selection action=drag source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=15 anchor=4 point=12 ok=1$' "$SEL_DIR/wide-$mode.out" || {
    echo "test: sel $mode wide/combining/tab drag log missing" >&2
    grep '^info selection ' "$SEL_DIR/wide-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection action=click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=8 anchor=2 point=2 ok=1$' "$SEL_DIR/wide-$mode.out" || {
    echo "test: sel $mode tab-end cell log missing" >&2
    grep '^info selection ' "$SEL_DIR/wide-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection action=click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=11 anchor=4 point=4 ok=1$' "$SEL_DIR/wide-$mode.out" || {
    echo "test: sel $mode wide glyph cell log missing" >&2
    grep '^info selection ' "$SEL_DIR/wide-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection action=double-click source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=14 anchor=9 point=13 ok=1$' "$SEL_DIR/wide-$mode.out" || {
    echo "test: sel $mode combining word range log missing" >&2
    grep '^info selection ' "$SEL_DIR/wide-$mode.out" >&2 || true; exit 1; }
  # horizontal scroll.x coordinate mapping
  grep -q '^info selection action=drag source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=0 col=12 anchor=6 point=12 ok=1$' "$SEL_DIR/scrollx-$mode.out" || {
    echo "test: sel $mode horizontal scroll drag log missing" >&2
    grep '^info selection ' "$SEL_DIR/scrollx-$mode.out" >&2 || true; exit 1; }
  grep -q '^info script_step index=3 .* scroll_x=4 ' "$SEL_DIR/scrollx-$mode.out" || {
    echo "test: sel $mode scroll_x=4 not retained" >&2
    grep '^info script_step ' "$SEL_DIR/scrollx-$mode.out" >&2 || true; exit 1; }
  # vertical scroll / window start_line
  grep -q '^info selection action=drag source=pointer view="view-[0-9]*" pane="pane-[0-9]*" line=301 col=2 anchor=3500 point=3514 ok=1$' "$SEL_DIR/long-$mode.out" || {
    echo "test: sel $mode scrolled start_line selection log missing" >&2
    grep '^info selection ' "$SEL_DIR/long-$mode.out" >&2 || true; exit 1; }
  if [ "$mode" = windowed ]; then
    grep -q '^info service_window pane=pane-[0-9]* active=1 view=view-[0-9]* start_line=[1-9][0-9]* ' "$SEL_DIR/long-$mode.out" || {
      echo "test: sel $mode nonzero window start_line missing" >&2
      grep '^info service_window ' "$SEL_DIR/long-$mode.out" | tail -10 >&2 || true; exit 1; }
  fi
  # drag outside pane no stray requests
  [ "$(grep -c 'window_event type=apply .*"command","set-selection"' "$SEL_DIR/outside-$mode.out" || true)" -eq 0 ] || {
    echo "test: sel $mode outside drag dispatched set-selection" >&2
    grep 'window_event' "$SEL_DIR/outside-$mode.out" >&2 || true; exit 1; }
  [ "$(grep -c 'window_event type=apply .*"command","set-point"' "$SEL_DIR/outside-$mode.out" || true)" -eq 1 ] || {
    echo "test: sel $mode outside drag sent stray set-point" >&2
    grep 'window_event' "$SEL_DIR/outside-$mode.out" >&2 || true; exit 1; }
  grep -q '^info selection_drag skip=1 reason=outside ' "$SEL_DIR/outside-$mode.out" || {
    echo "test: sel $mode outside drag skip log missing" >&2
    grep 'selection_drag' "$SEL_DIR/outside-$mode.out" >&2 || true; exit 1; }
  # Dir non-editable surface: drag selects visible host text (visual layer)
  # and A-w copies it, not service editable set-selection/set-point.
  [ "$(grep -c 'window_event type=apply .*"command","set-selection"' "$SEL_DIR/dir-$mode.out" || true)" -eq 0 ] || {
    echo "test: sel $mode Dir drag dispatched set-selection" >&2
    grep 'window_event' "$SEL_DIR/dir-$mode.out" >&2 || true; exit 1; }
  [ "$(grep -c 'window_event type=apply .*"command","set-point"' "$SEL_DIR/dir-$mode.out" || true)" -eq 0 ] || {
    echo "test: sel $mode Dir drag dispatched set-point" >&2
    grep 'window_event' "$SEL_DIR/dir-$mode.out" >&2 || true; exit 1; }
  grep -q '^info visual_selection action=select source=pointer reason=drag bytes=[1-9][0-9]* lines=[1-9][0-9]* truncated=0 text="' "$SEL_DIR/dir-$mode.out" || {
    echo "test: sel $mode Dir visual selection log missing" >&2
    grep '^info visual_selection ' "$SEL_DIR/dir-$mode.out" >&2 || true; exit 1; }
  grep -q '^info clipboard action=copy source=key ok=1 bytes=[1-9][0-9]*$' "$SEL_DIR/dir-$mode.out" || {
    echo "test: sel $mode Dir visual A-w copy missing" >&2
    grep '^info clipboard ' "$SEL_DIR/dir-$mode.out" >&2 || true; exit 1; }
  # never leak buffer text in selection logs
  if grep -E '^info (selection|selection_drag) ' "$SEL_DIR"/*-$mode.out | grep -q 'alpha beta\|second line\|line20'; then
    echo "test: sel $mode selection logs leaked buffer text" >&2
    exit 1
  fi
  check_ppm_ink "$SEL_DIR/drag-$mode.ppm" 800 420 100
  echo "test: PASS service $mode mouse selection (drag/shift/word/line/wide/scroll/outside/cut/copy/clear/Dir) + PPM"
done

echo "test: PASS mouse text selection core + service legacy/windowed under Weston"
