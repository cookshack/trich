#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 197. Todo 165 Bred-style modeline fill: the per-pane modeline row draws one
# uniform status_bg fill with no 1px bottom status_border/pane_focus_border
# strip across focused/unfocused panes, splits, Dir headers, output views,
# core/no-service, all four palettes and scale=2, while mode/save/close icons
# and labels remain visible.

M197_DIR="$TMP/modeline-fill"
M197_WORK="$M197_DIR/work"
M197_GATE_OUT="$M197_DIR/gate.output"
M197_FIX="$M197_DIR/empty.events.jsonl"
M197_STEPS="$M197_DIR/steps"
mkdir -p "$M197_WORK/sub" "$M197_STEPS"
printf 'alpha line\n' >"$M197_WORK/alpha.txt"
printf 'sub one\n' >"$M197_WORK/sub/one.txt"
printf '{"type":"server.connected","data":{}}\n' >"$M197_FIX"

start_m197_service() {
  m_tag=$1
  M197_RT="$M197_DIR/rt-$m_tag"
  M197_SOCK="$M197_RT/context.sock"
  M197_TOKEN="$M197_RT/token"
  mkdir -p "$M197_RT"
  chmod 700 "$M197_RT"
  "$GO_WRAPPER" --service socket --runtime-dir "$M197_RT" --work "$M197_WORK" \
    --context-id "ctx-host-197-$m_tag" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 50 --opencode-fixture "$M197_FIX" \
    >"$M197_DIR/svc-$m_tag.out" 2>"$M197_DIR/svc-$m_tag.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$M197_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 197 service $m_tag exited early" >&2
      cat "$M197_DIR/svc-$m_tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M197_SOCK" ] || {
    echo "test: 197 service socket missing ($m_tag)" >&2
    cat "$M197_DIR/svc-$m_tag.err" >&2 || true
    exit 1
  }
}

stop_m197_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_m197_host() {
  m_name=$1
  m_script=$2
  m_sock=$3
  m_token=$4
  shift 4
  mkdir -p "$M197_STEPS/$m_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${M197_DISPLAY:-wayland-test}" \
    timeout 60 "$BIN" --socket "$m_sock" --token-file "$m_token" \
    --role edit --work "$M197_WORK" --exit-after-ready \
    --script "$m_script" --ppm-step-dir "$M197_STEPS/$m_name" \
    --ppm "$M197_DIR/$m_name.ppm" --width "${M197_WIDTH:-800}" \
    --height "${M197_HEIGHT:-400}" "$@" \
    >"$M197_DIR/$m_name.out" 2>"$M197_DIR/$m_name.err"
  m_rc=$?
  set -e
  if [ "$m_rc" -ne 0 ]; then
    echo "test: 197 host $m_name exited $m_rc" >&2
    cat "$M197_DIR/$m_name.out" "$M197_DIR/$m_name.err" >&2 || true
    tail -20 "$M197_DIR"/svc-"$m_name".err 2>/dev/null >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M197_DIR/$m_name.err" || {
    echo "test: 197 host $m_name missing ready stage" >&2
    cat "$M197_DIR/$m_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M197_DIR/$m_name.out"; then
    echo "test: 197 host $m_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M197_DIR/$m_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$M197_DIR/$m_name.out"; then
    echo "test: 197 host $m_name saw a failed service response" >&2
    cat "$M197_DIR/$m_name.out" >&2 || true
    exit 1
  fi
}

# Probe split layout to derive the Dir header click point (logical coords).
cat >"$M197_DIR/split-probe.txt" <<'SCRIPT'
open-file alpha.txt 1 1 split vertical
key x
cursor-probe 0 0
SCRIPT
start_m197_service split-probe
run_m197_host split-probe "$M197_DIR/split-probe.txt" \
  "$M197_SOCK" "$M197_TOKEN" --theme dark
stop_m197_service
M197_DIR="$M197_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M197_DIR
const lines = Fs.readFileSync(dir + '/split-probe.out', 'utf8').split('\n')
function fail(m) { console.error('test: 197 probe ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
let dirMl = null
for (const l of lines)
  if (l.startsWith('info host_modeline ') && / surface=dir /.test(l)) dirMl = l
if (!dirMl) fail('Dir modeline missing')
const px = fnum(dirMl, 'pane_x'), py = fnum(dirMl, 'pane_y')
const pw = fnum(dirMl, 'pane_w')
const cx = (px + pw / 2) / scale
const cy = (py + fnum(dirMl, 'row_h') / 2) / scale
Fs.writeFileSync(dir + '/dir-click.txt',
  'click-at ' + cx.toFixed(3) + ' ' + cy.toFixed(3) + '\n')
console.log('  probe Dir click ' + cx.toFixed(3) + ' ' + cy.toFixed(3))
NODE
M197_DIR_CLICK=$(cat "$M197_DIR/dir-click.txt")

# Split service: editable focused modified (step 3), then focused Dir with
# unfocused editable (step 5). Re-run fresh service per palette.
cat >"$M197_DIR/split.txt" <<SCRIPT
open-file alpha.txt 1 1 split vertical
key x
cursor-probe 0 0
$M197_DIR_CLICK
cursor-probe 0 0
SCRIPT

# Output service: busy indicator frame (step 5) then exit 0 frame (step 7).
cat >"$M197_DIR/output.txt" <<SCRIPT
open-file alpha.txt 1 1
command run shell command in buffer
text while [ ! -e "$M197_GATE_OUT" ]; do sleep 0.01; done; rm -f "$M197_GATE_OUT"; printf 'out\n'; exit 0
key Enter
cursor-probe 0 0
shell-wait 5000
cursor-probe 0 0
SCRIPT

for theme in dark light modern-dark modern-light; do
  start_m197_service "split-$theme"
  run_m197_host "split-$theme" "$M197_DIR/split.txt" \
    "$M197_SOCK" "$M197_TOKEN" --theme "$theme"
  stop_m197_service
  start_m197_service "output-$theme"
  arm_log_gate "$M197_DIR/output-$theme.out" "$M197_GATE_OUT" \
    '^info script_step index=5 '
  run_m197_host "output-$theme" "$M197_DIR/output.txt" \
    "$M197_SOCK" "$M197_TOKEN" --theme "$theme"
  wait_log_gate
  stop_m197_service
done

# Core/no-service modeline, one run per palette.
cat >"$M197_DIR/core.txt" <<'SCRIPT'
cursor-probe 0 0
SCRIPT
for theme in dark light modern-dark modern-light; do
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
    --exit-after-ready --width 500 --height 220 --theme "$theme" \
    --script "$M197_DIR/core.txt" --ppm "$M197_DIR/core-$theme.ppm" \
    >"$M197_DIR/core-$theme.out" 2>"$M197_DIR/core-$theme.err"
  c197_rc=$?
  set -e
  [ "$c197_rc" -eq 0 ] || {
    echo "test: 197 core $theme host exited $c197_rc" >&2
    cat "$M197_DIR/core-$theme.out" "$M197_DIR/core-$theme.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$M197_DIR/core-$theme.err" || {
    echo "test: 197 core $theme missing ready" >&2
    exit 1
  }
  grep -q '^info host_modeline surface=core pane=- ' "$M197_DIR/core-$theme.out" || {
    echo "test: 197 core $theme modeline missing" >&2
    exit 1
  }
done

# Scale=2 (private headless Weston), modern-light split.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m197s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M197_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-m197s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M197_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
M197_W2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-m197s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-m197s2" ] || {
  echo "test: 197 scale2 weston socket missing" >&2
  cat "$M197_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$M197_W2_PID" 2>/dev/null || true
  kill -KILL -"$M197_W2_PID" 2>/dev/null || true
  exit 1
}
cat >"$M197_DIR/split-s2.txt" <<'SCRIPT'
open-file alpha.txt 1 1 split vertical
key x
cursor-probe 0 0
SCRIPT
start_m197_service split-s2
M197_DISPLAY=wayland-test-m197s2 M197_WIDTH=400 M197_HEIGHT=200 \
  run_m197_host split-s2 "$M197_DIR/split-s2.txt" \
  "$M197_SOCK" "$M197_TOKEN" --theme modern-light
stop_m197_service
kill -TERM -"$M197_W2_PID" 2>/dev/null || true
i=0
while kill -0 "$M197_W2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done
kill -KILL -"$M197_W2_PID" 2>/dev/null || true
wait "$M197_W2_PID" 2>/dev/null || true

M197_DIR="$M197_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M197_DIR
const palettes = {
  dark: {
    bg: [0x15, 0x41, 0x4b], border: [0x58, 0x6e, 0x75],
    focus: [0x26, 0x8b, 0xd2], emph: [0xfd, 0xf6, 0xe3],
    primary: [0x93, 0xa1, 0xa1], err: [0xdc, 0x32, 0x2f],
  },
  light: {
    bg: [0xee, 0xe8, 0xd5], border: [0x93, 0xa1, 0xa1],
    focus: [0x26, 0x8b, 0xd2], emph: [0x00, 0x2b, 0x36],
    primary: [0x58, 0x6e, 0x75], err: [0xdc, 0x32, 0x2f],
  },
  'modern-dark': {
    bg: [0x27, 0x29, 0x2d], border: [0x30, 0x36, 0x3d],
    focus: [0x58, 0xa6, 0xff], emph: [0xf0, 0xf6, 0xfc],
    primary: [0xc9, 0xd1, 0xd9], err: [0xf8, 0x51, 0x49],
  },
  'modern-light': {
    bg: [0xea, 0xea, 0xea], border: [0xd0, 0xd7, 0xde],
    focus: [0x09, 0x69, 0xda], emph: [0x1f, 0x23, 0x28],
    primary: [0x24, 0x29, 0x2f], err: [0xb3, 0x1d, 0x28],
  },
}
function fail(m) { console.error('test: 197 ' + m); process.exit(1) }
function fnum(l, k) {
  const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
function fstr(l, k) {
  const m = l.match(new RegExp(' ' + k + '=([^ ]+)'))
  return m ? m[1] : ''
}
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad ppm ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function rgbAt(im, x, y) {
  const i = (y * im.w + x) * 3
  return [im.data[i], im.data[i + 1], im.data[i + 2]]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function inIm(im, x, y) { return x >= 0 && y >= 0 && x < im.w && y < im.h }
function countRect(im, rect, color) {
  const x0 = Math.max(0, Math.floor(rect.x))
  const y0 = Math.max(0, Math.floor(rect.y))
  const x1 = Math.min(im.w, Math.ceil(rect.x + rect.w))
  const y1 = Math.min(im.h, Math.ceil(rect.y + rect.h))
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++)
      if (eq(rgbAt(im, x, y), color)) n++
  return n
}
function countRectNon(im, rect, color) {
  const x0 = Math.max(0, Math.floor(rect.x))
  const y0 = Math.max(0, Math.floor(rect.y))
  const x1 = Math.min(im.w, Math.ceil(rect.x + rect.w))
  const y1 = Math.min(im.h, Math.ceil(rect.y + rect.h))
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++)
      if (!eq(rgbAt(im, x, y), color)) n++
  return n
}
function parseSteps(lines) {
  const steps = []
  let pending = { modelines: [], footers: [] }
  for (const line of lines) {
    if (line.startsWith('info host_modeline ')) pending.modelines.push(line)
    else if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      const n = m ? Number(m[1]) : -1
      steps[n] = { line, ...pending }
      pending = { modelines: [], footers: [] }
    }
  }
  return steps
}
function checkRow(label, im, ml, theme, scale, opts) {
  const pal = palettes[theme]
  const p = {
    x: fnum(ml, 'pane_x'), y: fnum(ml, 'row_y'),
    w: fnum(ml, 'pane_w'), h: fnum(ml, 'row_h'),
  }
  if (!(p.w > 0 && p.h > 0)) fail(label + ' invalid modeline geometry: ' + ml)
  const edge = 2 * scale
  const ix0 = Math.max(0, Math.floor(p.x + edge))
  const ix1 = Math.min(im.w, Math.ceil(p.x + p.w - edge))
  const bottomY = Math.floor(p.y + p.h - 1)
  if (ix1 <= ix0 || bottomY < p.y)
    fail(label + ' modeline interior empty: ' + JSON.stringify(p))
  let border = 0
  let bgBottom = 0
  let nonBgRow = 0
  for (let y = Math.floor(p.y); y < Math.ceil(p.y + p.h); y++) {
    for (let x = ix0; x < ix1; x++) {
      if (!inIm(im, x, y)) fail(label + ' modeline outside ppm')
      const px = rgbAt(im, x, y)
      // The focused pane's unrelated pane_focus_top edge accent paints the
      // first rows of the pane; only the modeline bottom row is checked for
      // the removed border strip. Left/right pane edges are excluded above.
      if (y === bottomY && (eq(px, pal.border) || eq(px, pal.focus)))
        border++
      if (!eq(px, pal.bg)) nonBgRow++
      if (y === bottomY && eq(px, pal.bg)) bgBottom++
    }
  }
  if (border !== 0)
    fail(label + ' modeline bottom row drew border pixels (' + border +
         ') on ' + theme + ' ' + JSON.stringify(p))
  const width = ix1 - ix0
  if (bgBottom < Math.floor(width / 2))
    fail(label + ' modeline bottom row not filled status_bg: ' + bgBottom +
         '/' + width + ' ' + theme + ' ' + JSON.stringify(p))
  if (nonBgRow <= 0)
    fail(label + ' modeline row has no visible ink (text/icons): ' + ml)
  const icon = { x: fnum(ml, 'icon_x'), y: fnum(ml, 'icon_y'),
                 w: fnum(ml, 'icon_w'), h: fnum(ml, 'icon_h') }
  if (icon.w >= 6 && icon.h >= 6) {
    if (countRectNon(im, icon, pal.bg) <= 0)
      fail(label + ' mode icon not visible: ' + ml)
    // Modeline content is padded at top/bottom/left/right within the fill.
    if (icon.y - p.y < 3 * scale ||
        (p.y + p.h) - (icon.y + icon.h) < 3 * scale)
      fail(label + ' mode icon vertical padding too small: ' + ml)
    if (icon.x - p.x < 8 * scale)
      fail(label + ' mode icon left padding too small: ' + ml)
  }
  if (opts && opts.modified) {
    const save = { x: fnum(ml, 'save_x'), y: fnum(ml, 'save_y'),
                   w: fnum(ml, 'save_w'), h: fnum(ml, 'save_h') }
    if (save.w < 6 || countRect(im, save, pal.emph) <= 0)
      fail(label + ' save icon not visible: ' + ml)
  }
  if (opts && opts.dir) {
    const dr = { x: fnum(ml, 'dir_x'), y: fnum(ml, 'dir_y'),
                 w: fnum(ml, 'dir_w'), h: fnum(ml, 'dir_h') }
    if (dr.w <= 0 || countRect(im, dr, pal.primary) <= 0)
      fail(label + ' editable dir link not visible: ' + ml)
  }
  if (fnum(ml, 'close_visible') === 1) {
    const cr = { x: fnum(ml, 'close_x'), y: fnum(ml, 'close_y'),
                 w: fnum(ml, 'close_w'), h: fnum(ml, 'close_h') }
    // Todo 172: close x uses regular modeline text colour (focused emph,
    // unfocused primary), never the red SYN_ERROR error token.
    const closeColor = fnum(ml, 'focused') === 1 ? pal.emph : pal.primary
    if (cr.w < 6 || countRect(im, cr, closeColor) <= 0)
      fail(label + ' close-x not visible in regular text colour: ' + ml)
    if (countRect(im, cr, pal.err) !== 0)
      fail(label + ' close-x drew red SYN_ERROR pixels: ' + ml)
    if ((p.x + p.w) - (cr.x + cr.w) < 2 * scale)
      fail(label + ' modeline right padding too small: ' + ml)
  }
  // Text/label/status outside icon/save/close slots remains visible.
  const slots = [
    { x: fnum(ml, 'icon_x'), y: fnum(ml, 'icon_y'),
      w: fnum(ml, 'icon_w'), h: fnum(ml, 'icon_h') },
    { x: fnum(ml, 'save_x'), y: fnum(ml, 'save_y'),
      w: fnum(ml, 'save_w'), h: fnum(ml, 'save_h') },
    { x: fnum(ml, 'close_x'), y: fnum(ml, 'close_y'),
      w: fnum(ml, 'close_w'), h: fnum(ml, 'close_h') },
  ]
  let textInk = 0
  let textMinY = Infinity
  let textMaxY = -1
  for (let y = Math.floor(p.y); y < Math.ceil(p.y + p.h); y++) {
    for (let x = ix0; x < ix1; x++) {
      const px = rgbAt(im, x, y)
      if (eq(px, pal.bg) || eq(px, pal.border) || eq(px, pal.focus))
        continue
      let inSlot = false
      for (const s of slots)
        if (s.w > 0 && s.h > 0 && x >= s.x && x < s.x + s.w &&
            y >= s.y && y < s.y + s.h) inSlot = true
      if (!inSlot) {
        textInk++
        if (y < textMinY) textMinY = y
        if (y > textMaxY) textMaxY = y
      }
    }
  }
  if (textInk <= 0)
    fail(label + ' modeline label/busy/path text not visible: ' + ml)
  // Modeline text (not just icons) keeps clear top/bottom padding within the
  // row; focused panes also clear the top inset focus band.
  if (fnum(ml, 'modeline_rows') > 0) {
    const focusTopH = fnum(ml, 'focused') === 1
      ? Math.max(1, Math.round(16 * 0.2 * scale)) : 0
    const minTextY = p.y + focusTopH + scale
    const maxTextY = p.y + p.h - 1 - scale
    if (textMinY < minTextY)
      fail(label + ' modeline text top padding too small: minY=' + textMinY +
           ' want>=' + minTextY + ' ' + ml)
    if (textMaxY > maxTextY)
      fail(label + ' modeline text bottom padding too small: maxY=' + textMaxY +
           ' want<=' + maxTextY + ' ' + ml)
  }
}
function loadOut(name) {
  const lines = Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8').split('\n')
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
  return { lines, scale, steps: parseSteps(lines) }
}
let checked = 0

// Split service across all palettes: step 3 editable focused modified +
// unfocused Dir; step 5 focused Dir + unfocused editable (save still visible).
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  const { scale, steps } = loadOut('split-' + theme)
  if (scale !== 1) fail(theme + ' split expected scale=1 got ' + scale)
  for (const [stepN, file, expectDirFocus] of [[3, 'step-03.ppm', false],
                                               [5, 'step-05.ppm', true]]) {
    const st = steps[stepN]
    if (!st) fail(theme + ' split missing step ' + stepN)
    const edit = st.modelines.find(l => / surface=editable /.test(l))
    const dirMl = st.modelines.find(l => / surface=dir /.test(l))
    if (!edit || !dirMl)
      fail(theme + ' split step ' + stepN + ' missing editable/Dir modelines')
    if (fnum(edit, 'focused') !== (expectDirFocus ? 0 : 1))
      fail(theme + ' split step ' + stepN + ' editable focus wrong: ' + edit)
    if (fnum(dirMl, 'focused') !== (expectDirFocus ? 1 : 0))
      fail(theme + ' split step ' + stepN + ' Dir focus wrong: ' + dirMl)
    if (fnum(edit, 'modified') !== 1) fail(theme + ' editable not modified: ' + edit)
    const im = readPPM(Path.join(dir, 'steps', 'split-' + theme, file))
    checkRow(theme + ' split editable step' + stepN, im, edit, theme, scale,
             { modified: true, dir: true })
    checkRow(theme + ' split Dir step' + stepN, im, dirMl, theme, scale, {})
    checked += 2
  }
  if (checked % 4 === 0) console.log('  split fill ' + theme + ' PASS')
}

// Output service all palettes: busy (step 5) and exit0 (step 7) modeline rows.
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  const { scale, steps } = loadOut('output-' + theme)
  let found = 0
  for (const [stepN, file, footerState] of [[5, 'step-05.ppm', / state=busy /],
                                            [7, 'step-07.ppm', / state=exit /]]) {
    const st = steps[stepN]
    if (!st) fail(theme + ' output missing step ' + stepN)
    if (!st.footers.some(l => footerState.test(l)))
      fail(theme + ' output step ' + stepN + ' missing footer state ' + footerState)
    const outMl = st.modelines.find(l => / surface=output /.test(l))
    if (!outMl) fail(theme + ' output step ' + stepN + ' missing output modeline')
    const im = readPPM(Path.join(dir, 'steps', 'output-' + theme, file))
    checkRow(theme + ' output step' + stepN, im, outMl, theme, scale, {})
    found++
    checked++
  }
  if (found !== 2) fail(theme + ' output expected 2 frames')
  console.log('  output fill ' + theme + ' PASS')
}

// Core/no-service all palettes.
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  const { scale, steps } = loadOut('core-' + theme)
  const st = steps[1]
  if (!st) fail(theme + ' core missing step1')
  const coreMl = st.modelines.find(l => / surface=core /.test(l))
  if (!coreMl) fail(theme + ' core modeline missing')
  const im = readPPM(Path.join(dir, 'core-' + theme + '.ppm'))
  checkRow(theme + ' core', im, coreMl, theme, scale, {})
  checked++
  console.log('  core fill ' + theme + ' PASS')
}

// Scale=2 split modern-light: focused editable modified + unfocused Dir.
{
  const { scale, steps } = loadOut('split-s2')
  if (scale !== 2) fail('scale2 viewport scale=' + scale)
  const st = steps[3]
  if (!st) fail('scale2 missing step3')
  const edit = st.modelines.find(l => / surface=editable /.test(l))
  const dirMl = st.modelines.find(l => / surface=dir /.test(l))
  if (!edit || !dirMl) fail('scale2 missing editable/Dir modelines')
  const im = readPPM(Path.join(dir, 'steps', 'split-s2', 'step-03.ppm'))
  if (im.w !== 800 || im.h !== 400)
    fail('scale2 ppm unexpected dims ' + im.w + 'x' + im.h)
  checkRow('scale2 editable', im, edit, 'modern-light', scale,
           { modified: true, dir: true })
  checkRow('scale2 Dir', im, dirMl, 'modern-light', scale, {})
  checked += 2
  console.log('  scale2 fill modern-light PASS')
}
console.log('  modeline uniform fill/no-bottom-border rows checked=' + checked +
            ' (palettes/focus/split/Dir/output/core/scale2) PASS')
NODE

echo "test: PASS modeline bottom border removed, uniform fill across palettes/focus/split/Dir/output/core/scale2 (todo 165)"
