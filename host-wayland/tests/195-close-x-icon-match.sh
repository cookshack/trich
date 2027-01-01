#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 195. Todo 168/172/titlebar icon weight: the per-pane modeline and Dir header
# close x share the window titlebar close control's glyph geometry/stroke/
# optical size (follows the regular modeline icon box; ~14px span, 2px stroke
# at 16px baseline, scales with font zoom/display scale), using regular
# text/icon colour tokens (window and unfocused modeline/Dir text_primary,
# focused modeline/Dir text_emph), never red SYN_ERROR. Covers all four
# palettes, focused/unfocused/hover visibility, split panes, scale=2, narrow
# hiding, PPM pixel/color/mask parity, red absence, and close actions.

M191_DIR="$TMP/closex"
M191_W="$M191_DIR/work"
M191_PROC="$M191_DIR/proc"
M191_STEPS="$M191_DIR/steps"
M191_TOKENS="$M191_DIR/tokens.txt"
mkdir -p "$M191_W/sub" "$M191_PROC" "$M191_STEPS"
: >"$M191_TOKENS"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$M191_PROC" 20
printf 'alpha line\n' >"$M191_W/alpha.txt"
printf 'sub one\n' >"$M191_W/sub/one.txt"

start_m191_service() {
  m_tag=$1
  M191_RT="$M191_DIR/rt-$m_tag"
  M191_SOCK="$M191_RT/context.sock"
  M191_TOKEN="$M191_RT/token"
  M191_HOSTTOKEN="$M191_RT/host-token"
  mkdir -p "$M191_RT"
  chmod 700 "$M191_RT"
  "$GO_WRAPPER" --service socket --runtime-dir "$M191_RT" --work "$M191_W" \
    --context-id "ctx-host-191-closex-$m_tag" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 50 --proc-root "$M191_PROC" --proc-tick-ms 1000 \
    --proc-manual-tick --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
    >"$M191_DIR/svc-$m_tag.out" 2>"$M191_DIR/svc-$m_tag.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$M191_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 191 service $m_tag exited early" >&2
      cat "$M191_DIR/svc-$m_tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M191_SOCK" ] || {
    echo "test: 191 context socket missing ($m_tag)" >&2
    cat "$M191_DIR/svc-$m_tag.err" >&2 || true
    exit 1
  }
  cat "$M191_TOKEN" >>"$M191_TOKENS"
}

stop_m191_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_m191_host() {
  m_name=$1
  m_script=$2
  shift 2
  mkdir -p "$M191_STEPS/$m_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${M191_DISPLAY:-wayland-test}" \
    timeout 60 "$BIN" \
    --socket "$M191_SOCK" --token-file "$M191_TOKEN" \
    --host-token-file "$M191_HOSTTOKEN" --role edit --work "$M191_W" \
    --exit-after-ready --script "$m_script" \
    --ppm-step-dir "$M191_STEPS/$m_name" --ppm "$M191_DIR/$m_name.ppm" \
    --width "${M191_WIDTH:-800}" --height "${M191_HEIGHT:-400}" "$@" \
    >"$M191_DIR/$m_name.out" 2>"$M191_DIR/$m_name.err"
  m_rc=$?
  set -e
  if [ "$m_rc" -ne 0 ]; then
    echo "test: 191 host $m_name exited $m_rc" >&2
    cat "$M191_DIR/$m_name.out" "$M191_DIR/$m_name.err" >&2 || true
    tail -25 "$M191_DIR"/svc-*.err >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M191_DIR/$m_name.err" || {
    echo "test: 191 host $m_name missing ready stage" >&2
    cat "$M191_DIR/$m_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M191_DIR/$m_name.out"; then
    echo "test: 191 host $m_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M191_DIR/$m_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$M191_DIR/$m_name.out"; then
    echo "test: 191 host $m_name saw a failed service response" >&2
    cat "$M191_DIR/$m_name.out" >&2 || true
    exit 1
  fi
}

cat >"$M191_DIR/split.txt" <<'SCRIPT'
open-file alpha.txt 1 1 split vertical
cursor-probe 0 0
SCRIPT

# Dark palette baseline split: focused editable close visible, non-focused
# non-hovered Dir header close hidden. Write geometry for later scripts.
start_m191_service split
run_m191_host split "$M191_DIR/split.txt"
stop_m191_service
M191_DIR="$M191_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M191_DIR
const out = fs.readFileSync(path.join(dir, 'split.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 191 ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
const vp = out.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
const cell = Number((vp.match(/ cell=([0-9.]+)/) || [])[1]) || 9
let stepIdx = -1
for (let i = 0; i < out.length; i++) if (out[i].startsWith('info script_step ')) stepIdx = i
const final = stepIdx >= 0 ? out.slice(stepIdx + 1) : out
const mls = final.filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
const edit = mls.find(l => / surface=editable /.test(l) && fnum(l, 'focused') === 1)
const dirP = mls.find(l => / surface=dir /.test(l))
if (!edit) fail('split missing focused editable modeline: ' + JSON.stringify(mls))
if (!dirP) fail('split missing Dir header modeline: ' + JSON.stringify(mls))
if (fnum(edit, 'close_present') !== 1 || fnum(edit, 'close_visible') !== 1)
  fail('focused editable close slot not visible: ' + edit)
if (fnum(dirP, 'close_present') !== 1 || fnum(dirP, 'close_visible') !== 0)
  fail('non-focused non-hovered Dir close slot should be hidden: ' + dirP)
const clickOf = l => {
  const cx = fnum(l, 'close_x'), cy = fnum(l, 'close_y')
  const cw = fnum(l, 'close_w'), ch = fnum(l, 'close_h')
  return ((cx + cw / 2) / scale).toFixed(3) + ' ' + ((cy + ch / 2) / scale).toFixed(3)
}
const dirFocus = ((fnum(dirP, 'pane_x') + fnum(dirP, 'pane_w') / 2) / scale).toFixed(3) +
  ' ' + ((fnum(dirP, 'row_y') + fnum(dirP, 'row_h') / 2) / scale).toFixed(3)
const meta = {
  scale,
  editView: fstr(edit, 'view'),
  dirView: fstr(dirP, 'view'),
  editClick: clickOf(edit),
  dirClick: clickOf(dirP),
  dirFocus,
}
fs.writeFileSync(path.join(dir, 'meta.json'), JSON.stringify(meta, null, 2))
NODE

M191_EDIT_CLICK=$(node -e 'console.log(require(process.argv[1]).editClick)' "$M191_DIR/meta.json")
M191_DIR_CLICK=$(node -e 'console.log(require(process.argv[1]).dirClick)' "$M191_DIR/meta.json")
M191_DIR_FOCUS=$(node -e 'console.log(require(process.argv[1]).dirFocus)' "$M191_DIR/meta.json")

# Other palettes at scale=1: same focused editable/window glyph mask + token.
for theme in light modern-dark modern-light; do
  start_m191_service "split-$theme"
  run_m191_host "split-$theme" "$M191_DIR/split.txt" --theme "$theme"
  stop_m191_service
done

# Hover Dir close slot: non-focused Dir becomes visible alongside focused
# editable close and window close for a three-way PPM mask/color comparison
# across all four palettes.
cat >"$M191_DIR/hover.txt" <<SCRIPT
open-file alpha.txt 1 1 split vertical
cursor-probe $M191_DIR_CLICK
SCRIPT
start_m191_service hover
run_m191_host hover "$M191_DIR/hover.txt"
stop_m191_service
for theme in light modern-dark modern-light; do
  start_m191_service "hover-$theme"
  run_m191_host "hover-$theme" "$M191_DIR/hover.txt" --theme "$theme"
  stop_m191_service
done

# Unfocused editable modeline close on hover: focus Dir first, then hover the
# non-focused editable close x to verify the text_primary unfocused mapping.
cat >"$M191_DIR/hover-edit.txt" <<SCRIPT
open-file alpha.txt 1 1 split vertical
click-at $M191_DIR_FOCUS
cursor-probe $M191_EDIT_CLICK
SCRIPT
start_m191_service hover-edit
run_m191_host hover-edit "$M191_DIR/hover-edit.txt"
stop_m191_service

# Narrow layout: close slots do not overlap and hide cleanly.
start_m191_service narrow
M191_WIDTH=100 M191_HEIGHT=100 run_m191_host narrow "$M191_DIR/split.txt"
stop_m191_service

# Scale=2 (private Weston): two-stage split then hover Dir so both per-pane
# affordances and the window control render at scale 2.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m191s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M191_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-m191s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M191_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
M191_W2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-m191s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-m191s2" ] || {
  echo "test: 191 scale2 weston socket missing" >&2
  cat "$M191_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$M191_W2_PID" 2>/dev/null || true
  kill -KILL -"$M191_W2_PID" 2>/dev/null || true
  exit 1
}
start_m191_service split-s2
M191_DISPLAY=wayland-test-m191s2 M191_WIDTH=400 M191_HEIGHT=200 \
  run_m191_host split-s2 "$M191_DIR/split.txt" --theme modern-light
stop_m191_service
M191_DIR="$M191_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M191_DIR
const out = fs.readFileSync(path.join(dir, 'split-s2.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 191 ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
const vp = out.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
if (scale !== 2) fail('scale2 viewport log scale=' + scale)
let stepIdx = -1
for (let i = 0; i < out.length; i++) if (out[i].startsWith('info script_step ')) stepIdx = i
const final = stepIdx >= 0 ? out.slice(stepIdx + 1) : out
const mls = final.filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
const dirP = mls.find(l => / surface=dir /.test(l))
if (!dirP) fail('scale2 split missing Dir header')
const cx = fnum(dirP, 'close_x'), cy = fnum(dirP, 'close_y')
const cw = fnum(dirP, 'close_w'), ch = fnum(dirP, 'close_h')
fs.writeFileSync(path.join(dir, 'meta-s2.json'),
  JSON.stringify({ scale, dirClick: ((cx + cw / 2) / scale).toFixed(3) + ' ' + ((cy + ch / 2) / scale).toFixed(3) }, null, 2))
NODE
M191_S2_DIR_CLICK=$(node -e 'console.log(require(process.argv[1]).dirClick)' "$M191_DIR/meta-s2.json")
cat >"$M191_DIR/hover-s2.txt" <<SCRIPT
open-file alpha.txt 1 1 split vertical
cursor-probe $M191_S2_DIR_CLICK
SCRIPT
start_m191_service hover-s2
M191_DISPLAY=wayland-test-m191s2 M191_WIDTH=400 M191_HEIGHT=200 \
  run_m191_host hover-s2 "$M191_DIR/hover-s2.txt" --theme modern-light
stop_m191_service
kill -TERM -"$M191_W2_PID" 2>/dev/null || true
i=0
while kill -0 "$M191_W2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do sleep 0.02; i=$((i + 1)); done
kill -KILL -"$M191_W2_PID" 2>/dev/null || true
wait "$M191_W2_PID" 2>/dev/null || true

# Close actions: clicking the focused editable close and hovered Dir close
# still send normal close-buffer requests for their owning views.
cat >"$M191_DIR/close-edit.txt" <<SCRIPT
open-file alpha.txt 1 1 split vertical
click-at $M191_EDIT_CLICK
cursor-probe 0 0
SCRIPT
start_m191_service close-edit
run_m191_host close-edit "$M191_DIR/close-edit.txt"
stop_m191_service
cat >"$M191_DIR/close-dir.txt" <<SCRIPT
open-file alpha.txt 1 1 split vertical
cursor-probe $M191_DIR_CLICK
click-at $M191_DIR_CLICK
cursor-probe 0 0
SCRIPT
start_m191_service close-dir
run_m191_host close-dir "$M191_DIR/close-dir.txt"
stop_m191_service

M191_DIR="$M191_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M191_DIR
function fail(m) { console.error('test: 191 ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm ' + file)
  const w = Number(tok()), h = Number(tok()); tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function rgbAt(im, x, y) {
  const i = (y * im.w + x) * 3
  return [im.data[i], im.data[i + 1], im.data[i + 2]]
}
function glyphShape(im, rect, color) {
  const pts = []
  let minX = 1e9, minY = 1e9, maxX = -1, maxY = -1
  for (let y = Math.max(0, rect.y); y < Math.min(im.h, rect.y + rect.h); y++)
    for (let x = Math.max(0, rect.x); x < Math.min(im.w, rect.x + rect.w); x++) {
      const p = rgbAt(im, x, y)
      if (p[0] === color[0] && p[1] === color[1] && p[2] === color[2]) {
        pts.push([x, y])
        if (x < minX) minX = x
        if (y < minY) minY = y
        if (x > maxX) maxX = x
        if (y > maxY) maxY = y
      }
    }
  const offs = pts.map(([x, y]) => (x - minX) + ',' + (y - minY)).sort()
  return { n: pts.length, w: maxX - minX + 1, h: maxY - minY + 1, offs }
}
function countColor(im, rect, color) {
  let n = 0
  for (let y = Math.max(0, rect.y); y < Math.min(im.h, rect.y + rect.h); y++)
    for (let x = Math.max(0, rect.x); x < Math.min(im.w, rect.x + rect.w); x++) {
      const p = rgbAt(im, x, y)
      if (p[0] === color[0] && p[1] === color[1] && p[2] === color[2]) n++
    }
  return n
}
function windowCloseRect(im, scale) {
  const w = 22 * scale, h = 18 * scale
  const x = im.w - (6 + 22) * scale
  const y = 3 * scale
  return { x, y, w, h }
}
function modelRect(l) {
  return {
    x: fnum(l, 'close_x'), y: fnum(l, 'close_y'),
    w: fnum(l, 'close_w'), h: fnum(l, 'close_h'),
  }
}
const paletteColors = {
  dark: {
    dim: [0x83, 0x94, 0x96], primary: [0x93, 0xa1, 0xa1],
    emph: [0xfd, 0xf6, 0xe3], err: [0xdc, 0x32, 0x2f],
  },
  light: {
    dim: [0x65, 0x7b, 0x83], primary: [0x58, 0x6e, 0x75],
    emph: [0x00, 0x2b, 0x36], err: [0xdc, 0x32, 0x2f],
  },
  'modern-dark': {
    dim: [0x8b, 0x94, 0x9e], primary: [0xc9, 0xd1, 0xd9],
    emph: [0xf0, 0xf6, 0xfc], err: [0xf8, 0x51, 0x49],
  },
  'modern-light': {
    dim: [0x57, 0x60, 0x6a], primary: [0x24, 0x29, 0x2f],
    emph: [0x1f, 0x23, 0x28], err: [0xb3, 0x1d, 0x28],
  },
}
function checkShapeEq(a, b, desc) {
  if (a.n !== b.n)
    fail(desc + ': pixel counts differ ' + a.n + ' vs ' + b.n)
  if (a.w !== b.w || a.h !== b.h)
    fail(desc + ': glyph bbox differs ' + a.w + 'x' + a.h + ' vs ' + b.w + 'x' + b.h)
  for (let i = 0; i < a.offs.length; i++)
    if (a.offs[i] !== b.offs[i])
      fail(desc + ': glyph shapes differ at ' + i + ' ' + a.offs[i] + ' vs ' + b.offs[i])
}
function dirRowRect(l) {
  return { x: fnum(l, 'pane_x'), y: fnum(l, 'row_y'),
           w: fnum(l, 'pane_w'), h: fnum(l, 'row_h') }
}
function finalLines(lines) {
  let stepIdx = -1
  for (let i = 0; i < lines.length; i++)
    if (lines[i].startsWith('info script_step ')) stepIdx = i
  return stepIdx >= 0 ? lines.slice(stepIdx + 1) : lines
}
function modelines(outFile) {
  const lines = fs.readFileSync(path.join(dir, outFile), 'utf8').split('\n')
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
  return {
    lines,
    scale,
    mls: finalLines(lines).filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l)),
  }
}
function editableMl(mls) { return mls.find(l => / surface=editable /.test(l)) }
function dirMl(mls) { return mls.find(l => / surface=dir /.test(l)) }

// Scale=1 all four palettes: focused editable close is regular text_emph,
// window close is regular text_primary, hidden unfocused Dir close has no
// glyph and no red; shared glyph masks match and SYN_ERROR/red is absent.
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  const outFile = theme === 'dark' ? 'split.out' : 'split-' + theme + '.out'
  const { lines, scale, mls } = modelines(outFile)
  if (scale !== 1) fail(theme + ' expected scale=1')
  const edit = editableMl(mls), dirP = dirMl(mls)
  if (!edit || !dirP) fail(theme + ' missing editable/Dir modelines')
  if (fnum(edit, 'focused') !== 1 || fnum(edit, 'close_visible') !== 1)
    fail(theme + ' focused editable close not visible')
  if (fnum(dirP, 'focused') !== 0 || fnum(dirP, 'close_visible') !== 0)
    fail(theme + ' non-focused Dir close should be hidden')
  const im = readPPM(path.join(dir, (theme === 'dark' ? 'split' : 'split-' + theme) + '.ppm'))
  const pal = paletteColors[theme]
  const winR = windowCloseRect(im, scale)
  const winShape = glyphShape(im, winR, pal.primary)
  const editShape = glyphShape(im, modelRect(edit), pal.emph)
  if (winShape.n !== 17) fail(theme + ' window close glyph expected 17 text_primary pixels got ' + winShape.n)
  if (editShape.n !== 17) fail(theme + ' modeline close glyph expected 17 text_emph pixels got ' + editShape.n)
  if (countColor(im, winR, pal.dim) !== 0)
    fail(theme + ' window close control still used dim colour')
  checkShapeEq(winShape, editShape, theme + ' window vs modeline close glyph')
  if (countColor(im, winR, pal.err) !== 0)
    fail(theme + ' window close control drew SYN_ERROR/red pixels')
  if (countColor(im, modelRect(edit), pal.err) !== 0)
    fail(theme + ' focused modeline close drew SYN_ERROR/red pixels')
  if (countColor(im, modelRect(edit), pal.primary) !== 0)
    fail(theme + ' focused modeline close used unfocused colour')
  const dirRow = dirRowRect(dirP)
  if (countColor(im, dirRow, pal.err) !== 0)
    fail(theme + ' Dir header row drew SYN_ERROR/red pixels')
  if (countColor(im, dirRow, pal.primary) !== 0 ||
      countColor(im, dirRow, pal.emph) !== 0)
    fail(theme + ' hidden Dir close slot unexpectedly drew regular close pixels')
  if (countColor(im, modelRect(dirP), pal.err) !== 0)
    fail(theme + ' hidden Dir close slot drew SYN_ERROR/red pixels')
  const themeLog = lines.find(l => l.startsWith('info host_theme ')) || ''
  if (!themeLog.includes('theme=' + theme)) fail(theme + ' theme log missing: ' + themeLog)
}

// Hovered non-focused Dir (text_primary) + focused editable (text_emph) +
// window (text_primary): three-way shape parity and red absence across
// palettes.
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  const outFile = theme === 'dark' ? 'hover.out' : 'hover-' + theme + '.out'
  const { lines, scale, mls } = modelines(outFile)
  if (scale !== 1) fail('hover ' + theme + ' expected scale=1')
  const edit = editableMl(mls), dirP = dirMl(mls)
  if (!edit || !dirP) fail('hover ' + theme + ' missing editable/Dir modelines')
  if (fnum(edit, 'focused') !== 1 || fnum(edit, 'close_visible') !== 1)
    fail('hover ' + theme + ' focused editable close hidden')
  if (fnum(dirP, 'focused') !== 0 || fnum(dirP, 'close_visible') !== 1)
    fail('hover ' + theme + ' Dir close not visible on hover')
  const im = readPPM(path.join(dir, (theme === 'dark' ? 'hover' : 'hover-' + theme) + '.ppm'))
  const pal = paletteColors[theme]
  const winR = windowCloseRect(im, scale)
  const editR = modelRect(edit)
  const dirRow = dirRowRect(dirP)
  const winShape = glyphShape(im, winR, pal.primary)
  const editShape = glyphShape(im, editR, pal.emph)
  const dirShape = glyphShape(im, dirRow, pal.primary)
  if (winShape.n !== 17) fail('hover ' + theme + ' window close expected 17 text_primary pixels got ' + winShape.n)
  if (editShape.n !== 17 || dirShape.n !== 17)
    fail('hover ' + theme + ' editable/Dir close glyph expected 17 pixels got ' + editShape.n + '/' + dirShape.n)
  if (countColor(im, winR, pal.dim) !== 0)
    fail('hover ' + theme + ' window close control still used dim colour')
  checkShapeEq(winShape, editShape, 'hover ' + theme + ' window vs modeline close glyph')
  checkShapeEq(winShape, dirShape, 'hover ' + theme + ' window vs Dir header close glyph')
  if (countColor(im, winR, pal.err) !== 0 ||
      countColor(im, editR, pal.err) !== 0 ||
      countColor(im, dirRow, pal.err) !== 0)
    fail('hover ' + theme + ' close controls drew SYN_ERROR/red pixels')
  if (countColor(im, editR, pal.primary) !== 0)
    fail('hover ' + theme + ' focused editable close used unfocused colour')
  if (countColor(im, dirRow, pal.emph) !== 0)
    fail('hover ' + theme + ' unfocused Dir close used focused colour')
  if (!lines.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('hover ' + theme + ' Dir close pointer cursor log missing')
  if (!dirP.includes('close_visible=1')) fail('hover ' + theme + ' Dir line missing close_visible=1')
}

// Unfocused editable modeline close on hover uses regular text_primary; Dir
// focused uses text_emph; window close uses text_primary too.
{
  const { scale, mls } = modelines('hover-edit.out')
  const edit = editableMl(mls), dirP = dirMl(mls)
  if (!edit || !dirP) fail('hover-edit missing editable/Dir modelines')
  if (fnum(edit, 'focused') !== 0 || fnum(edit, 'close_visible') !== 1)
    fail('hover-edit unfocused editable close not visible on hover: ' + edit)
  if (fnum(dirP, 'focused') !== 1 || fnum(dirP, 'close_visible') !== 1)
    fail('hover-edit focused Dir close not visible: ' + dirP)
  const im = readPPM(path.join(dir, 'hover-edit.ppm'))
  const pal = paletteColors.dark
  const winR = windowCloseRect(im, scale)
  const editR = modelRect(edit)
  const dirRow = dirRowRect(dirP)
  const winShape = glyphShape(im, winR, pal.primary)
  const editShape = glyphShape(im, editR, pal.primary)
  const dirShape = glyphShape(im, dirRow, pal.emph)
  if (winShape.n !== 17) fail('hover-edit window close expected 17 text_primary pixels got ' + winShape.n)
  if (editShape.n !== 17 || dirShape.n !== 17)
    fail('hover-edit editable/Dir close expected 17 pixels got ' + editShape.n + '/' + dirShape.n)
  if (countColor(im, winR, pal.dim) !== 0)
    fail('hover-edit window close control still used dim colour')
  checkShapeEq(winShape, editShape, 'hover-edit window vs unfocused modeline close glyph')
  checkShapeEq(winShape, dirShape, 'hover-edit window vs focused Dir close glyph')
  if (countColor(im, winR, pal.err) !== 0 ||
      countColor(im, editR, pal.err) !== 0 ||
      countColor(im, dirRow, pal.err) !== 0)
    fail('hover-edit close controls drew SYN_ERROR/red pixels')
  if (countColor(im, editR, pal.emph) !== 0)
    fail('hover-edit unfocused editable close used focused colour')
  if (countColor(im, dirRow, pal.primary) !== 0)
    fail('hover-edit focused Dir close used unfocused colour')
}

// Click actions still close their owning views (no close-tab substitution).
{
  const meta = JSON.parse(fs.readFileSync(path.join(dir, 'meta.json'), 'utf8'))
  const out = fs.readFileSync(path.join(dir, 'close-edit.out'), 'utf8').split('\n')
  if (!out.some(l => l.startsWith('info window_request ') &&
      l.includes('op=close-buffer') && l.includes('"view":"' + meta.editView + '"')))
    fail('focused editable close click did not send close-buffer for edit view')
  if (!out.some(l => /^info host_close_buffer phase=close .*source=pointer/.test(l) && l.includes('view=' + meta.editView)))
    fail('focused editable close click missing host_close_buffer close log')
  if (out.some(l => /^info window_request .* op=close-tab /.test(l)))
    fail('focused editable close click used close-tab')
  const dout = fs.readFileSync(path.join(dir, 'close-dir.out'), 'utf8').split('\n')
  if (!dout.some(l => l.startsWith('info window_request ') && l.includes('op=close-buffer') && l.includes('"view":"' + meta.dirView + '"')))
    fail('hovered Dir close click did not send close-buffer for Dir view')
  if (dout.some(l => /^info window_request .* op=close-tab /.test(l)))
    fail('hovered Dir close click used close-tab')
}

// Narrow layout hides close slots cleanly with no stray red pixels in panes.
{
  const { mls } = modelines('narrow.out')
  if (mls.length < 2) fail('narrow missing pane modelines')
  for (const l of mls) {
    if (fnum(l, 'close_present') !== 0 || fnum(l, 'close_w') !== 0)
      fail('narrow close slot should hide with zero geometry: ' + l)
  }
  const im = readPPM(path.join(dir, 'narrow.ppm'))
  for (const l of mls) {
    if (countColor(im, dirRowRect(l), paletteColors.dark.err) !== 0)
      fail('narrow pane top row unexpectedly drew SYN_ERROR/red pixels: ' + l)
  }
}

// Scale=2: window (text_primary), focused editable (text_emph), hovered Dir
// (text_primary) glyphs all 66px (compact legacy line-height baseline) with
// the same relative mask, no red.
{
  const out = fs.readFileSync(path.join(dir, 'hover-s2.out'), 'utf8').split('\n')
  const vp = out.find(l => l.startsWith('info viewport ')) || ''
  const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
  if (scale !== 2) fail('scale2 hover viewport scale=' + scale)
  const mls = finalLines(out).filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
  const edit = editableMl(mls), dirP = dirMl(mls)
  if (!edit || !dirP) fail('scale2 hover missing editable/Dir modelines')
  if (fnum(edit, 'close_visible') !== 1 || fnum(dirP, 'close_visible') !== 1)
    fail('scale2 hover focused editable or hovered Dir close hidden')
  const im = readPPM(path.join(dir, 'hover-s2.ppm'))
  if (im.w !== 800 || im.h !== 400) fail('scale2 ppm unexpected dims ' + im.w + 'x' + im.h)
  const pal = paletteColors['modern-light']
  const winR = windowCloseRect(im, scale)
  const editR = modelRect(edit)
  const dirRow = dirRowRect(dirP)
  const winShape = glyphShape(im, winR, pal.primary)
  const editShape = glyphShape(im, editR, pal.emph)
  const dirShape = glyphShape(im, dirRow, pal.primary)
  if (winShape.n !== 66) fail('scale2 window close glyph expected 66 text_primary pixels got ' + winShape.n)
  if (editShape.n !== 66 || dirShape.n !== 66)
    fail('scale2 modeline/Dir close glyph expected 66 pixels got ' + editShape.n + '/' + dirShape.n)
  if (countColor(im, winR, pal.dim) !== 0)
    fail('scale2 window close control still used dim colour')
  checkShapeEq(winShape, editShape, 'scale2 window vs modeline close glyph')
  checkShapeEq(winShape, dirShape, 'scale2 window vs Dir header close glyph')
  if (countColor(im, winR, pal.err) !== 0 ||
      countColor(im, editR, pal.err) !== 0 ||
      countColor(im, dirRow, pal.err) !== 0)
    fail('scale2 close controls drew SYN_ERROR/red pixels')
  if (countColor(im, editR, pal.primary) !== 0)
    fail('scale2 focused modeline close used unfocused colour')
  if (countColor(im, dirRow, pal.emph) !== 0)
    fail('scale2 unfocused Dir close used focused colour')
}

console.log('  close-x regular text/icon colour window/modeline/Dir parity across palettes/focus/hover/scale2/narrow/split + red absence + actions PASS')
NODE

stop_m191_service
if [ -s "$M191_TOKENS" ]; then
  while IFS= read -r tok; do
    [ -n "$tok" ] || continue
    if grep -Fq -- "$tok" "$M191_DIR"/*.out "$M191_DIR"/*.err 2>/dev/null; then
      echo "test: 195 capability token leaked into logs" >&2
      exit 1
    fi
  done <"$M191_TOKENS"
fi
echo "test: PASS focus close-x regular text colour matches window controls with no red error ink (todo 172/168/127/129)"
