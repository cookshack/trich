#!/bin/sh
# weight: 4000 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 229. Assist sidebar horizontal resize by dragging its left separator,
# matching Bred frameRight resize: separator hit band (separator + sidebar
# left padding only), live width update + service pane resize, clamp to
# min/max columns, release persistence in window-state bridge and restart
# restore, cancel on pointer leave with no stray requests, resize-h cursor
# and reset, no click-through/row activation/scrollbar steal, narrow window
# hide, scale=2 and light/dark rendering, partial/full redraw parity, and
# bounded token/content-safe logs.

AR_DIR="$TMP/assist-resize"
AR_RUNTIME="$AR_DIR/runtime"
AR_WORK="$AR_DIR/work"
AR_SOCK="$AR_RUNTIME/context.sock"
AR_TOKEN="$AR_RUNTIME/token"
AR_STATE="$AR_DIR/state.json"
AR_SECRET="ASSIST_RESIZE_SECRET_229_c4e9"
mkdir -p "$AR_RUNTIME" "$AR_WORK" "$AR_DIR/scripts" "$AR_DIR/scripts2"
chmod 700 "$AR_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "%s"\n}\n' "$AR_SECRET" \
  >"$AR_WORK/parser.go"
i=1
: >"$AR_WORK/big.txt"
while [ "$i" -le 90 ]; do
  printf 'assist resize scroll line %02d\n' "$i" >>"$AR_WORK/big.txt"
  i=$((i + 1))
done

start_ar_service() {
  tag=$1
  rt="$AR_DIR/rt-$tag"
  mkdir -p "$rt"
  chmod 700 "$rt"
  "$GO_WRAPPER" --service socket --runtime-dir "$rt" --work "$AR_WORK" \
    --context-id "ctx-host-assist-resize-$tag" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$AR_DIR/svc-$tag.out" 2>"$AR_DIR/svc-$tag.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$rt/context.sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 229 service $tag exited early" >&2
      cat "$AR_DIR/svc-$tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$rt/context.sock" ] || {
    echo "test: 229 service $tag socket missing" >&2
    cat "$AR_DIR/svc-$tag.err" >&2 || true
    exit 1
  }
  AR_SOCK="$rt/context.sock"
  AR_TOKEN="$rt/token"
}

stop_ar_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_ar_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${AR_WAYLAND:-wayland-test}" \
    timeout 60 "$BIN" --socket "$AR_SOCK" --token-file "$AR_TOKEN" \
    --role edit --work "$AR_WORK" --exit-after-ready --no-syntax \
    --script "$script" --width 800 --height 400 "$@" \
    >"$AR_DIR/$name.out" 2>"$AR_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 229 host $name exited $rc" >&2
    cat "$AR_DIR/$name.out" "$AR_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AR_DIR/$name.err" || {
    echo "test: 229 host $name missing ready stage" >&2
    cat "$AR_DIR/$name.out" "$AR_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$AR_DIR/$name.out"; then
    echo "test: 229 host $name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$AR_DIR/$name.out" >&2 || true
    exit 1
  fi
}

cat >"$AR_DIR/gen.js" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ probeFile, metaFile, outDir, wStr ] = process.argv.slice(2)
const W = Number(wStr)
const lines = Fs.readFileSync(probeFile, 'utf8').split('\n')
function fail(m) { console.error('test: 229 gen ' + m); process.exit(1) }
function fields(l) {
  return Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)]
    .map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
}
let vp = null
for (const l of lines) {
  const m = l.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (m) vp = { scale: Number(m[1]), cell: Number(m[2]), lineH: Number(m[3]),
               top: Number(m[4]), status: Number(m[5]) }
}
if (!vp) fail('missing viewport in ' + probeFile)
const assists = lines.filter(l => l.startsWith('info host_assist '))
const st = [...assists].reverse().find(l => / event=status /.test(l) &&
  / visible=1 /.test(l) && / width=26 /.test(l))
if (!st) fail('missing width=26 assist status in ' + probeFile)
const f = fields(st)
const scale = vp.scale
const cell = vp.cell
const lineH = vp.lineH
const margin = 0 * scale
const sep = Number(f.x0)
const y0 = Number(f.y0)
const frame = Number(f.frame_cols)
const main0 = Number(f.main_cols)
const sb0 = Number(f.sidebar_cols)
if (!(frame > 0 && sep > 0 && y0 > 0 && sb0 === 26 && main0 + sb0 === frame))
  fail('bad probe geometry ' + JSON.stringify({ frame, sep, y0, sb0, main0, vp }))
const rowPx = y0 + 4 * lineH
const rowY = rowPx / scale
const sepX = (sep + 2 * scale) / scale
function xForCols(cols) {
  const main = frame - cols
  const sepPx = margin + Math.round(main * cell)
  return (sepPx + 2 * scale) / scale
}
const wideCols = Math.min(40, frame - 24 - 1)
if (wideCols <= sb0 + 2) fail('frame too narrow for widen scenario: ' + frame)
const narrowCols = Math.max(18, sb0 - 4)
const minCols = 18
const maxCols = frame - 24
if (maxCols <= wideCols) fail('frame too narrow for clamp scenario: ' + frame)
const meta = {
  scale, cell, lineH, margin, sep, y0, frame, main0, sb0,
  wideCols, narrowCols, minCols, maxCols, rowY, sepX,
  wideX: xForCols(wideCols),
  minX: W - 12,
  maxX: 10,
  sidebarX: (sep + 80 * scale) / scale,
  scrollX: (sep - 2 * scale) / scale,
  W,
}
Fs.writeFileSync(metaFile, JSON.stringify(meta, null, 2) + '\n')
function write(name, body) {
  Fs.writeFileSync(Path.join(outDir, name), body.trim() + '\n')
}
const head = [
  'open-file parser.go 1 1',
  'assist on',
  'assist width 26',
  'assist status',
]
write('widen.txt', [
  ...head,
  `drag-at ${meta.sepX} ${meta.rowY} ${meta.wideX} ${meta.rowY}`,
  'assist status',
].join('\n'))
write('clamp-min.txt', [
  ...head,
  `drag-at ${meta.sepX} ${meta.rowY} ${meta.minX} ${meta.rowY}`,
  'assist status',
].join('\n'))
write('clamp-max.txt', [
  ...head,
  `drag-at ${meta.sepX} ${meta.rowY} ${meta.maxX} ${meta.rowY}`,
  'assist status',
].join('\n'))
write('cancel.txt', [
  ...head,
  `pointer-enter ${meta.sepX} ${meta.rowY}`,
  `pointer-down ${meta.sepX} ${meta.rowY}`,
  `pointer-move ${meta.wideX} ${meta.rowY}`,
  'pointer-leave',
  'assist status',
].join('\n'))
write('cursor.txt', [
  ...head,
  `pointer-enter ${meta.sepX} ${meta.rowY}`,
  `cursor-probe ${meta.sepX} ${meta.rowY}`,
  `pointer-move 30 ${meta.rowY}`,
  `pointer-move ${meta.sidebarX} ${meta.rowY}`,
  'pointer-leave',
].join('\n'))
write('scrollbar.txt', [
  'open-file big.txt 1 1',
  'assist on',
  'assist width 26',
  'assist status',
  `cursor-probe ${meta.scrollX} ${meta.rowY}`,
  `click-at ${meta.scrollX} ${meta.rowY}`,
].join('\n'))
write('parity.txt', [
  ...head,
  `drag-at ${meta.sepX} ${meta.rowY} ${meta.wideX} ${meta.rowY}`,
  'assist status',
  'assist off',
  'assist status',
  // Two non-structural cursor steps after the drag exercise the row-partial
  // redraw path in the direct double-buffer renderer as well.
  'key Right',
  'key Left',
].join('\n'))
write('theme.txt', [
  ...head,
  `drag-at ${meta.sepX} ${meta.rowY} ${meta.wideX} ${meta.rowY}`,
  'assist status',
].join('\n'))
NODE

start_ar_service main

# Fresh probe gives geometry for one 800x400 window at scale 1.
cat >"$AR_DIR/probe.txt" <<'SCRIPT'
open-file parser.go 1 1
assist on
assist width 26
assist status
SCRIPT
run_ar_host probe "$AR_DIR/probe.txt" --ppm "$AR_DIR/probe.ppm"
check_ppm_ink "$AR_DIR/probe.ppm" 800 400 50
node "$AR_DIR/gen.js" "$AR_DIR/probe.out" "$AR_DIR/meta.json" \
  "$AR_DIR/scripts" 800

# ---- 1. Drag wider: live width + service pane resize + persistence --------
run_ar_host widen "$AR_DIR/scripts/widen.txt" --ppm "$AR_DIR/widen.ppm" \
  --window-state-file "$AR_STATE"
check_ppm_ink "$AR_DIR/widen.ppm" 800 400 50
if cmp -s "$AR_DIR/probe.ppm" "$AR_DIR/widen.ppm"; then
  echo "test: 229 widen PPM identical to width-26 frame" >&2
  exit 1
fi
[ -f "$AR_STATE" ] || { echo "test: 229 window state not written" >&2; exit 1; }
[ "$(stat -c %a "$AR_STATE")" = 600 ] || {
  echo "test: 229 window state mode != 600" >&2
  exit 1
}
node - "$AR_DIR/widen.out" "$AR_DIR/meta.json" "$AR_STATE" <<'NODE'
const Fs = require('fs')
const [ outFile, metaFile, stateFile ] = process.argv.slice(2)
const meta = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 229 widen ' + m); process.exit(1) }
function fields(l) {
  return Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)]
    .map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
}
const starts = lines.filter(l => /^info assist_resize action=start /.test(l))
if (!starts.length) fail('missing assist_resize start')
if (Number(fields(starts[0]).width) !== 26) fail('start width not 26: ' + starts[0])
const requests = lines.filter(l => /^info assist_resize action=request /.test(l))
if (!requests.length) fail('missing assist_resize request')
const stops = lines.filter(l => /^info assist_resize action=stop /.test(l))
if (!stops.length) fail('missing assist_resize stop')
const stop = fields(stops[stops.length - 1])
if (stop.changed !== '1' || Number(stop.requests) < 1)
  fail('stop did not record change/requests: ' + stops[stops.length - 1])
const statusLines = lines.filter(l => l.startsWith('info host_assist ') &&
  / event=status /.test(l))
const after = fields(statusLines[statusLines.length - 1])
const width = Number(after.width)
const main = Number(after.main_cols)
const frame = Number(after.frame_cols)
if (after.visible !== '1' || after.narrow !== '0')
  fail('post-drag sidebar not visible: ' + statusLines[statusLines.length - 1])
if (Math.abs(width - meta.wideCols) > 1)
  fail('drag width ' + width + ' expected ~' + meta.wideCols)
if (main + width !== frame) fail('main+sidebar != frame')
if (main >= meta.main0) fail('main pane did not shrink: ' + main + ' vs ' + meta.main0)
if (lines.some(l => /^info host_assist action=click /.test(l)))
  fail('separator drag activated sidebar click/row')
if (lines.some(l => /^info window_request .*op=set-point /.test(l)))
  fail('separator drag sent set-point')
const panes = lines.filter(l => l.startsWith('info service_pane ')).map(fields)
const active = panes.filter(p => p.active === '1')
if (!active.length) fail('missing active service pane log')
if (Number(active[active.length - 1].cols) !== main)
  fail('service pane cols ' + active[active.length - 1].cols + ' != main ' + main)
const state = JSON.parse(Fs.readFileSync(stateFile, 'utf8'))
if (state.schema !== 'trich-window-state/v1' || state.assist !== true ||
    state.assist_width !== width)
  fail('persisted state mismatch: ' + JSON.stringify(state) + ' width=' + width)
console.log('  drag widen live-geometry/service-resize/persist PASS width=' + width + ' main=' + main)
NODE

# Restart from persisted state restores the dragged width.
cat >"$AR_DIR/restore.txt" <<'SCRIPT'
open-file parser.go 1 1
assist status
SCRIPT
run_ar_host restore "$AR_DIR/restore.txt" --window-state-file "$AR_STATE"
node - "$AR_DIR/restore.out" "$AR_STATE" <<'NODE'
const Fs = require('fs')
const [ outFile, stateFile ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const state = JSON.parse(Fs.readFileSync(stateFile, 'utf8'))
function fail(m) { console.error('test: 229 restore ' + m); process.exit(1) }
function fields(l) {
  return Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)]
    .map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
}
const loaded = lines.find(l => l.startsWith('info host_assist_state '))
if (!loaded || !new RegExp(' loaded=1 assist=1 width=' + state.assist_width + '$').test(loaded))
  fail('state not loaded: ' + loaded)
const st = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).pop()
if (!st) fail('missing status after restore')
const f = fields(st)
if (f.visible !== '1' || Number(f.width) !== state.assist_width ||
    Number(f.sidebar_cols) !== state.assist_width)
  fail('restored width mismatch: ' + st)
if (lines.some(l => /^info assist_resize /.test(l)))
  fail('restore unexpectedly dragged/resized')
console.log('  restart restores dragged width=' + state.assist_width + ' PASS')
NODE

# ---- 2. Clamp at minimum (drag far right) and maximum (drag far left) -----
run_ar_host clamp-min "$AR_DIR/scripts/clamp-min.txt" --ppm "$AR_DIR/clamp-min.ppm"
run_ar_host clamp-max "$AR_DIR/scripts/clamp-max.txt" --ppm "$AR_DIR/clamp-max.ppm"
check_ppm_ink "$AR_DIR/clamp-min.ppm" 800 400 50
check_ppm_ink "$AR_DIR/clamp-max.ppm" 800 400 50
node - "$AR_DIR/clamp-min.out" "$AR_DIR/clamp-max.out" "$AR_DIR/meta.json" <<'NODE'
const Fs = require('fs')
const [ minFile, maxFile, metaFile ] = process.argv.slice(2)
const meta = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
function fields(l) {
  return Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)]
    .map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
}
function check(file, minSidebar) {
  const lines = Fs.readFileSync(file, 'utf8').split('\n')
  const st = lines.filter(l => l.startsWith('info host_assist ') &&
    / event=status /.test(l)).pop()
  if (!st) throw new Error('missing status in ' + file)
  const f = fields(st)
  const wantSidebar = minSidebar ? 18 : meta.frame - 24
  const wantMain = minSidebar ? meta.frame - 18 : 24
  if (Number(f.sidebar_cols) !== wantSidebar || Number(f.main_cols) !== wantMain)
    throw new Error('clamp mismatch in ' + file + ': ' + st +
      ' want sidebar=' + wantSidebar + ' main=' + wantMain)
  const stop = lines.filter(l => /^info assist_resize action=stop /.test(l)).pop()
  if (!stop || !/ changed=1 /.test(stop)) throw new Error('missing stop change in ' + file)
  if (lines.some(l => /^info host_assist action=click /.test(l)))
    throw new Error('clamp drag activated sidebar click in ' + file)
  return f
}
const a = check(minFile, true)
const b = check(maxFile, false)
console.log('  drag clamp min(sidebar=' + a.sidebar_cols + ' main=' + a.main_cols +
  ') max(sidebar=' + b.sidebar_cols + ' main=' + b.main_cols + ') PASS')
NODE

# ---- 3. Cancel on pointer leave: no stray requests; cursor reset ----------
run_ar_host cancel "$AR_DIR/scripts/cancel.txt"
node - "$AR_DIR/cancel.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 229 cancel ' + m); process.exit(1) }
const cancels = lines.map((l, i) => [ l, i ])
  .filter(([ l ]) => /^info assist_resize action=cancel /.test(l))
if (!cancels.length) fail('missing assist_resize cancel')
const [ cline, cidx ] = cancels[cancels.length - 1]
if (!/ reason=leave /.test(cline)) fail('cancel reason not leave: ' + cline)
if (lines.some(l => /^info assist_resize action=stop /.test(l)))
  fail('cancel unexpectedly emitted stop')
if (lines.slice(cidx + 1).some(l => /^info assist_resize action=request /.test(l)))
  fail('request emitted after cancel')
if (!lines.some(l => /^info host_cursor_reset reason=leave /.test(l)))
  fail('pointer leave did not reset cursor')
console.log('  pointer-leave cancel no stray requests + cursor reset PASS')
NODE

# ---- 4. Cursor feedback over separator, drag, main/sidebar, leave ---------
run_ar_host cursor "$AR_DIR/scripts/cursor.txt"
node - "$AR_DIR/cursor.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 229 cursor ' + m); process.exit(1) }
const steps = []
let pending = { cursors: [], resets: [], probes: [] }
for (const line of lines) {
  if (line.startsWith('info host_cursor ')) {
    if (/ source=probe /.test(line)) pending.probes.push(line)
    else pending.cursors.push(line)
  } else if (line.startsWith('info host_cursor_reset ')) pending.resets.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { cursors: [], resets: [], probes: [] }
    }
  }
}
function findCmd(re, from = 0) {
  for (let n = from; n < steps.length; n++)
    if (steps[n] && re.test(steps[n].line)) return n
  return -1
}
function lastKind(arr) {
  const l = arr[arr.length - 1] || ''
  const m = l.match(/^info host_cursor kind=(\S+) /)
  return m ? m[1] : null
}
const nEnter = findCmd(/command=pointer-enter /)
if (nEnter < 0) fail('missing pointer-enter step')
if (!steps[nEnter].cursors.some(l => /^info host_cursor kind=resize-h /.test(l)))
  fail('separator enter missing resize-h: ' + JSON.stringify(steps[nEnter].cursors))
const nProbe = findCmd(/command=cursor-probe /, nEnter)
if (nProbe < 0 || lastKind(steps[nProbe].probes) !== 'resize-h')
  fail('separator cursor-probe not resize-h: ' + JSON.stringify(steps[nProbe] && steps[nProbe].probes))
const nMain = findCmd(/command=pointer-move /, nProbe)
if (nMain < 0 || lastKind(steps[nMain].cursors) === 'resize-h')
  fail('main-pane move kept resize-h: ' + JSON.stringify(steps[nMain] && steps[nMain].cursors))
const nSide = findCmd(/command=pointer-move /, nMain + 1)
if (nSide < 0 || lastKind(steps[nSide].cursors) === 'resize-h')
  fail('sidebar body move kept resize-h: ' + JSON.stringify(steps[nSide] && steps[nSide].cursors))
const nLeave = findCmd(/command=pointer-leave /, nSide)
if (nLeave < 0 || !steps[nLeave].resets.some(l => / reason=leave /.test(l)))
  fail('leave did not reset cursor')
console.log('  separator resize-h cursor + main/sidebar default + leave reset PASS')
NODE

# ---- 5. Separator band does not steal main-pane scrollbar click -----------
run_ar_host scrollbar "$AR_DIR/scripts/scrollbar.txt"
node - "$AR_DIR/scrollbar.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 229 scrollbar ' + m); process.exit(1) }
if (lines.some(l => /^info assist_resize /.test(l)))
  fail('scrollbar-side click started assist resize')
if (lines.some(l => /^info host_assist action=click /.test(l)))
  fail('scrollbar-side click logged assist click')
const probes = lines.filter(l => /^info host_cursor .* source=probe /.test(l))
if (!probes.length) fail('missing scrollbar cursor probe')
if (/^info host_cursor kind=resize-h /.test(probes[probes.length - 1]))
  fail('scrollbar-side probe returned resize-h: ' + probes[probes.length - 1])
console.log('  separator hit band leaves main-pane scrollbar untouched PASS')
NODE

# ---- 6. Narrow windows hide Assist safely with no drag target --------------
cat >"$AR_DIR/narrow.txt" <<'SCRIPT'
open-file parser.go 1 1
assist on
assist status
drag-at 250 100 200 100
assist status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$AR_SOCK" --token-file "$AR_TOKEN" --role edit --work "$AR_WORK" \
  --exit-after-ready --no-syntax --script "$AR_DIR/narrow.txt" \
  --ppm "$AR_DIR/narrow.ppm" --width 320 --height 240 \
  >"$AR_DIR/narrow.out" 2>"$AR_DIR/narrow.err"
NRC=$?
set -e
[ "$NRC" -eq 0 ] || {
  echo "test: 229 narrow host exited $NRC" >&2
  cat "$AR_DIR/narrow.out" "$AR_DIR/narrow.err" >&2 || true
  exit 1
}
check_ppm_ink "$AR_DIR/narrow.ppm" 320 240 20
node - "$AR_DIR/narrow.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 229 narrow ' + m); process.exit(1) }
const status = lines.filter(l => l.startsWith('info host_assist ') &&
  / event=status /.test(l)).pop()
if (!status || !/ visible=0 enabled=1 narrow=1 /.test(status))
  fail('narrow sidebar not hidden: ' + status)
if (lines.some(l => /^info assist_resize /.test(l)))
  fail('narrow window unexpectedly accepted assist resize')
console.log('  narrow hidden sidebar has no resize target PASS')
NODE

# ---- 7. Light/dark drag rendering -----------------------------------------
run_ar_host theme-light "$AR_DIR/scripts/theme.txt" --theme light \
  --ppm "$AR_DIR/theme-light.ppm"
check_ppm_ink "$AR_DIR/theme-light.ppm" 800 400 50
if cmp -s "$AR_DIR/widen.ppm" "$AR_DIR/theme-light.ppm"; then
  echo "test: 229 light/dark drag PPM identical" >&2
  exit 1
fi
node - "$AR_DIR/theme-light.out" "$AR_DIR/meta.json" <<'NODE'
const Fs = require('fs')
const [ file, metaFile ] = process.argv.slice(2)
const meta = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
const lines = Fs.readFileSync(file, 'utf8').split('\n')
function fail(m) { console.error('test: 229 theme ' + m); process.exit(1) }
const status = lines.filter(l => l.startsWith('info host_assist ') &&
  / event=status /.test(l)).pop()
if (!status || !/ theme=light /.test(status) || !/ visible=1 /.test(status))
  fail('light theme dragged sidebar missing: ' + status)
const m = status.match(/ width=(\d+) /)
if (!m || Math.abs(Number(m[1]) - meta.wideCols) > 1)
  fail('light theme drag width mismatch: ' + status)
if (!lines.some(l => /^info assist_resize action=stop .* changed=1 /.test(l)))
  fail('light theme drag not committed')
console.log('  light/dark dragged sidebar render PASS')
NODE

# ---- 8. Scale=2 drag (private scale-2 headless Weston) --------------------
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 \
    --scale=2 --use-pixman --idle-time=0 --no-config \
    --width=1024 --height=640 --log="$AR_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 \
    --scale=2 --use-pixman --idle-time=0 --no-config \
    --width=1024 --height=640 --log="$AR_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    echo "test: 229 scale2 weston exited early" >&2
    cat "$AR_DIR/weston-s2.log" >&2 || true
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || {
  echo "test: 229 scale2 weston socket missing" >&2
  cat "$AR_DIR/weston-s2.log" >&2 || true
  exit 1
}
AR_WAYLAND=wayland-test-s2 run_ar_host probe2 "$AR_DIR/probe.txt" \
  --ppm "$AR_DIR/probe2.ppm"
node "$AR_DIR/gen.js" "$AR_DIR/probe2.out" "$AR_DIR/meta2.json" \
  "$AR_DIR/scripts2" 800
AR_WAYLAND=wayland-test-s2 run_ar_host widen2 "$AR_DIR/scripts2/widen.txt" \
  --ppm "$AR_DIR/widen2.ppm"
AR_WAYLAND=wayland-test-s2 run_ar_host cursor2 "$AR_DIR/scripts2/cursor.txt"
node - "$AR_DIR/widen2.out" "$AR_DIR/cursor2.out" "$AR_DIR/meta2.json" <<'NODE'
const Fs = require('fs')
const [ file, cursorFile, metaFile ] = process.argv.slice(2)
const meta = JSON.parse(Fs.readFileSync(metaFile, 'utf8'))
const lines = Fs.readFileSync(file, 'utf8').split('\n')
const cursorLines = Fs.readFileSync(cursorFile, 'utf8').split('\n')
function fail(m) { console.error('test: 229 scale2 ' + m); process.exit(1) }
if (meta.scale !== 2) fail('scale2 probe not scale=2: ' + JSON.stringify(meta))
const status = lines.filter(l => l.startsWith('info host_assist ') &&
  / event=status /.test(l)).pop()
if (!status || !/ visible=1 enabled=1 narrow=0 /.test(status))
  fail('scale2 sidebar not visible: ' + status)
const m = status.match(/ width=(\d+) /)
if (!m || Math.abs(Number(m[1]) - meta.wideCols) > 1)
  fail('scale2 drag width mismatch: ' + status)
if (!cursorLines.some(l => /^info host_cursor kind=resize-h .* scale=2 /.test(l)))
  fail('scale2 separator cursor resize-h missing')
if (!lines.some(l => /^info assist_resize action=stop .* changed=1 /.test(l)))
  fail('scale2 drag not committed')
console.log('  scale=2 separator drag/cursor PASS')
NODE

# ---- 9. Partial/full redraw parity across the drag ------------------------
run_ar_parity() {
  pname=$1
  shift
  start_ar_service "par-$pname"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$AR_SOCK" --token-file "$AR_TOKEN" --role edit --work "$AR_WORK" \
    --exit-after-ready --no-syntax --script "$AR_DIR/scripts/parity.txt" \
    --ppm-step-dir "$AR_DIR/steps-$pname" --ppm "$AR_DIR/par-$pname.ppm" \
    --width 800 --height 400 "$@" \
    >"$AR_DIR/par-$pname.out" 2>"$AR_DIR/par-$pname.err"
  prc=$?
  set -e
  stop_ar_service
  [ "$prc" -eq 0 ] || {
    echo "test: 229 parity host $pname exited $prc" >&2
    cat "$AR_DIR/par-$pname.out" "$AR_DIR/par-$pname.err" >&2 || true
    exit 1
  }
}
run_ar_parity partial
run_ar_parity full --full-redraw
if ! grep -q '^info redraw .*full=0 ' "$AR_DIR/par-partial.out"; then
  echo "test: 229 assist resize never used partial redraw path" >&2
  grep 'info redraw' "$AR_DIR/par-partial.out" >&2 || true
  exit 1
fi
if grep -q '^info redraw .*full=0 ' "$AR_DIR/par-full.out"; then
  echo "test: 229 --full-redraw emitted partial redraw" >&2
  exit 1
fi
for ppm in "$AR_DIR"/steps-partial/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$AR_DIR/steps-full/$base"; then
    echo "test: 229 assist resize partial/full PPM differs: $base" >&2
    exit 1
  fi
done
echo "  assist resize partial/full redraw PPM parity PASS"

stop_ar_service

# ---- 10. Token/secret non-leak --------------------------------------------
for tokf in "$AR_DIR"/rt-*/token; do
  [ -f "$tokf" ] || continue
  tokval=$(cat "$tokf")
  for f in "$AR_DIR"/*.out "$AR_DIR"/*.err "$AR_DIR"/svc-*; do
    [ -f "$f" ] || continue
    if grep -Fq "$tokval" "$f" 2>/dev/null; then
      echo "test: 229 capability token leaked into $f" >&2
      exit 1
    fi
  done
  for ppm in "$AR_DIR"/*.ppm; do
    [ -f "$ppm" ] || continue
    if grep -aFq "$tokval" "$ppm" 2>/dev/null; then
      echo "test: 229 capability token leaked into $ppm" >&2
      exit 1
    fi
  done
done
for f in "$AR_DIR"/*.out "$AR_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -E '^info (host_assist|assist_resize|host_cursor) ' "$f" 2>/dev/null |
      grep -Fq "$AR_SECRET"; then
    echo "test: 229 secret content leaked into assist/cursor log $f" >&2
    exit 1
  fi
done
for f in "$AR_DIR"/*.ppm; do
  [ -f "$f" ] || continue
  if grep -aFq "$AR_SECRET" "$f" 2>/dev/null; then
    echo "test: 229 secret content leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS 229 assist sidebar horizontal resize"
