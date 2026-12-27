#!/bin/sh
# shellcheck disable=SC1091
# weight: 6000 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 198. Todo 167 Bred-style column indicator overlay (`C<col>`): a small
# top-right overlay box of the focused editable pane content (service panes
# plus core/local fallback), 0-based display/visual column (flush left C0; tabs 8-cell stops,
# wide chars 2 cells, h-scroll does not change the document column), live
# updates on cursor/edit/pointer/scroll/focus/theme/scale/resize/split, hidden
# for non-editable surfaces (Dir/Code/output/special/utility) and unfocused
# panes, narrow/tiny safe, click-through, above content below prompt/context
# menu overlays, all four palettes and scale=2, partial/full redraw PPM parity,
# bounded safe logs/hash, and token/content non-leak.

M198_DIR="$TMP/column-indicator"
M198_WORK="$M198_DIR/work"
M198_FIX="$M198_DIR/empty.events.jsonl"
M198_STEPS="$M198_DIR/steps"
M198_SECRET="M198_COLUMN_SECRET_bd7c"
mkdir -p "$M198_WORK" "$M198_STEPS"
node - "$M198_WORK/lines.txt" <<'NODE'
const Fs = require('fs')
const long = Array.from({ length: 120 }, (_, i) => String(i % 10)).join('')
Fs.writeFileSync(process.argv[2],
  [ '0123456789', 'a\tb', '中a', long, 'tail line' ].join('\n') + '\n')
NODE
printf '{"type":"server.connected","data":{}}\n' >"$M198_FIX"

start_m198_service() {
  m_tag=$1
  M198_RT="$M198_DIR/rt-$m_tag"
  M198_SOCK="$M198_RT/context.sock"
  M198_TOKEN_FILE="$M198_RT/token"
  mkdir -p "$M198_RT"
  chmod 700 "$M198_RT"
  TRICH_SECRET_TOKEN="$M198_SECRET" API_KEY="$M198_SECRET" \
    "$GO_WRAPPER" --service socket --runtime-dir "$M198_RT" \
    --work "$M198_WORK" --context-id "ctx-host-198-$m_tag-$$" \
    --role command --subscribe-queue 8 --response-queue 64 \
    --dir-watch-interval 0 --file-watch-interval 50 \
    --opencode-fixture "$M198_FIX" \
    >"$M198_DIR/svc-$m_tag.out" 2>"$M198_DIR/svc-$m_tag.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$M198_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 198 service $m_tag exited early" >&2
      cat "$M198_DIR/svc-$m_tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M198_SOCK" ] || {
    echo "test: 198 service $m_tag socket missing" >&2
    cat "$M198_DIR/svc-$m_tag.err" >&2 || true
    exit 1
  }
}

stop_m198_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_m198_host() {
  m_name=$1
  m_script=$2
  shift 2
  mkdir -p "$M198_STEPS/$m_name"
  set +e
  TRICH_SECRET_TOKEN="$M198_SECRET" API_KEY="$M198_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${M198_DISPLAY:-wayland-test}" \
    timeout 60 "$BIN" --socket "$M198_SOCK" --token-file "$M198_TOKEN_FILE" \
    --role edit --work "$M198_WORK" --exit-after-ready \
    --script "$m_script" --ppm-step-dir "$M198_STEPS/$m_name" \
    --ppm "$M198_DIR/$m_name.ppm" --width "${M198_WIDTH:-640}" \
    --height "${M198_HEIGHT:-320}" "$@" \
    >"$M198_DIR/$m_name.out" 2>"$M198_DIR/$m_name.err"
  m_rc=$?
  set -e
  if [ "$m_rc" -ne 0 ]; then
    echo "test: 198 host $m_name exited $m_rc" >&2
    cat "$M198_DIR/$m_name.out" "$M198_DIR/$m_name.err" >&2 || true
    tail -20 "$M198_DIR"/svc-*.err 2>/dev/null >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M198_DIR/$m_name.err" || {
    echo "test: 198 host $m_name missing ready stage" >&2
    cat "$M198_DIR/$m_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M198_DIR/$m_name.out"; then
    echo "test: 198 host $m_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M198_DIR/$m_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$M198_DIR/$m_name.out"; then
    echo "test: 198 host $m_name saw a failed service response" >&2
    cat "$M198_DIR/$m_name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Probe split geometry/click-through coordinates ---------------------
cat >"$M198_DIR/probe.txt" <<'SCRIPT'
open-file lines.txt 1 1 split vertical
cursor-probe 0 0
SCRIPT
start_m198_service probe
run_m198_host probe "$M198_DIR/probe.txt" --theme dark
stop_m198_service

M198_DIR="$M198_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M198_DIR
function fail(m) { console.error('test: 198 probe ' + m); process.exit(1) }
function parseKv(text) {
  const out = {}
  for (const part of text.split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) out[part.slice(0, i)] = part.slice(i + 1)
  }
  return out
}
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function parseSteps(file) {
  const lines = Fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let pending = { ind: [], ml: [], prompt: [], menu: [] }
  for (const line of lines) {
    if (line.startsWith('info host_column_indicator ')) pending.ind.push(line)
    else if (line.startsWith('info host_modeline ')) pending.ml.push(line)
    else if (line.startsWith('info host_prompt_panel ')) pending.prompt.push(line)
    else if (line.startsWith('info host_context_menu ')) pending.menu.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      const n = m ? Number(m[1]) : -1
      steps[n] = { ...pending, line }
      pending = { ind: [], ml: [], prompt: [], menu: [] }
    }
  }
  return { lines, steps }
}
const { lines, steps } = parseSteps(Path.join(dir, 'probe.out'))
const st = steps[1]
if (!st) fail('missing step 1')
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
const editMl = st.ml.filter(l => / surface=editable /.test(l)).pop()
const dirMl = st.ml.filter(l => / surface=dir /.test(l)).pop()
if (!editMl || !dirMl)
  fail('split missing editable/Dir modelines: ' + JSON.stringify(st.ml))
if (fnum(editMl, 'focused') !== 1 || fnum(dirMl, 'focused') !== 0)
  fail('split focus wrong')
const editPane = parseKv(editMl).pane
const dirPane = parseKv(dirMl).pane
function lastInd(pane) { return st.ind.filter(l => l.includes(' pane=' + pane + ' ')).pop() }
const editInd = lastInd(editPane)
const dirInd = lastInd(dirPane)
if (!editInd || !dirInd)
  fail('missing indicator logs for panes ' + editPane + '/' + dirPane)
const ef = parseKv(editInd)
const df = parseKv(dirInd)
if (ef.visible !== '1' || ef.col !== '0' || ef.text !== '"C0"' || ef.focused !== '1')
  fail('probe editable indicator not C0 visible: ' + editInd)
if (df.visible !== '0' || df.focused !== '0')
  fail('probe unfocused Dir indicator should be hidden: ' + dirInd)
if (ef.bg !== '#15414b' || ef.border_color !== '#268bd2' || ef.fg !== '#fdf6e3')
  fail('probe dark palette colors wrong: ' + editInd)
const rowH = fnum(editMl, 'row_h')
const lineH = Number((vp.match(/ line_h=(\d+)/) || [])[1])
if (Number(ef.border) !== scale)
  fail('probe border not scale: ' + editInd)
if (Number(ef.clip_y) !== fnum(editMl, 'pane_y') + rowH)
  fail('probe content top not directly below modeline: ' + editInd)
if (Number(ef.h) !== lineH)
  fail('probe box height != content line height: ' + editInd)
if (!(Number(ef.x) >= Number(ef.clip_x) &&
      Number(ef.x) + Number(ef.w) <= Number(ef.clip_x) + Number(ef.clip_w) &&
      Number(ef.y) >= Number(ef.clip_y) &&
      Number(ef.y) + Number(ef.h) <= Number(ef.clip_y) + Number(ef.clip_h)))
  fail('probe box outside content clip: ' + editInd)
const clickX = ((Number(ef.x) + Number(ef.w) / 2) / scale).toFixed(3)
const clickY = ((Number(ef.y) + Number(ef.h) / 2) / scale).toFixed(3)
Fs.writeFileSync(Path.join(dir, 'meta.json'), JSON.stringify({
  scale, editPane, dirPane, clickX, clickY,
}, null, 2))
console.log('  probe editable pane=' + editPane + ' dir pane=' + dirPane +
            ' C0 box=' + ef.x + ',' + ef.y + ',' + ef.w + 'x' + ef.h +
            ' click=' + clickX + ',' + clickY)
NODE

M198_EDIT_PANE=$(node -e 'console.log(require(process.argv[1]).editPane)' "$M198_DIR/meta.json")
M198_DIR_PANE=$(node -e 'console.log(require(process.argv[1]).dirPane)' "$M198_DIR/meta.json")
M198_CLICK_X=$(node -e 'console.log(require(process.argv[1]).clickX)' "$M198_DIR/meta.json")
M198_CLICK_Y=$(node -e 'console.log(require(process.argv[1]).clickY)' "$M198_DIR/meta.json")

# ---- 2. Main service split: motions/edits/tab/wide/h-scroll/click/prompt/
# menu/focus swap ------------------------------------------------------------
cat >"$M198_DIR/main.txt" <<SCRIPT
open-file lines.txt 1 1 split vertical
cursor-probe 0 0
key C-e
key C-a
key Down
key Right
key Right
key Right
key C-a
key Down
key Right
key Right
text Z
key C-a
key Down
key C-e
scroll-x 20
cursor-probe 0 0
click-at $M198_CLICK_X $M198_CLICK_Y
cursor-probe 0 0
key C-x C-f
cursor-probe 0 0
key Escape
cursor-probe 0 0
right-click-at $M198_CLICK_X $M198_CLICK_Y
cursor-probe 0 0
key Escape
cursor-probe 0 0
command run pane next
cursor-probe 0 0
command run pane next
cursor-probe 0 0
SCRIPT
start_m198_service main
run_m198_host main "$M198_DIR/main.txt" --theme dark
stop_m198_service

# ---- 3. All four palettes + live theme switch/update -----------------------
cat >"$M198_DIR/palette.txt" <<'SCRIPT'
open-file lines.txt 1 1
cursor-probe 0 0
theme light
cursor-probe 0 0
theme modern-dark
cursor-probe 0 0
theme modern-light
cursor-probe 0 0
key Right
cursor-probe 0 0
SCRIPT
start_m198_service palette
run_m198_host palette "$M198_DIR/palette.txt" --theme dark
stop_m198_service

# ---- 4. Partial vs full redraw PPM parity (indicator changes on lower rows) -
cat >"$M198_DIR/parity.txt" <<'SCRIPT'
open-file lines.txt 1 1
key Down
key Down
key Down
key Right
key Right
key Right
text Q
key C-a
key Up
key Right
SCRIPT
mkdir -p "$M198_DIR/parity-partial" "$M198_DIR/parity-full"
start_m198_service parity-partial
run_m198_host parity-partial "$M198_DIR/parity.txt" --theme dark
stop_m198_service
start_m198_service parity-full
cp "$M198_DIR/parity.txt" "$M198_DIR/parity-full/script.txt"
run_m198_host parity-full "$M198_DIR/parity-full/script.txt" --theme dark \
  --full-redraw
stop_m198_service

# ---- 5. Narrow / tiny panes hide cleanly ------------------------------------
cat >"$M198_DIR/narrow.txt" <<'SCRIPT'
open-file lines.txt 1 1
cursor-probe 0 0
SCRIPT
start_m198_service narrow
M198_WIDTH=64 M198_HEIGHT=160 run_m198_host narrow "$M198_DIR/narrow.txt" \
  --theme dark
stop_m198_service
start_m198_service tiny
M198_WIDTH=500 M198_HEIGHT=40 run_m198_host tiny "$M198_DIR/narrow.txt" \
  --theme dark
stop_m198_service

# ---- 6. Scale=2 (private headless Weston) split -----------------------------
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m198s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M198_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-m198s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M198_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
M198_W2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-m198s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-m198s2" ] || {
  echo "test: 198 scale2 weston socket missing" >&2
  cat "$M198_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$M198_W2_PID" 2>/dev/null || true
  kill -KILL -"$M198_W2_PID" 2>/dev/null || true
  exit 1
}
cat >"$M198_DIR/scale2.txt" <<'SCRIPT'
open-file lines.txt 1 1 split vertical
cursor-probe 0 0
key Right
cursor-probe 0 0
SCRIPT
start_m198_service scale2
M198_DISPLAY=wayland-test-m198s2 M198_WIDTH=400 M198_HEIGHT=200 \
  run_m198_host scale2 "$M198_DIR/scale2.txt" --theme modern-light
stop_m198_service
kill -TERM -"$M198_W2_PID" 2>/dev/null || true
i=0
while kill -0 "$M198_W2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done
kill -KILL -"$M198_W2_PID" 2>/dev/null || true
wait "$M198_W2_PID" 2>/dev/null || true

# ---- 7. Core/no-service editable fallback, all four palettes --------------
cat >"$M198_DIR/core.txt" <<'SCRIPT'
key Right
key Right
text Q
cursor-probe 0 0
SCRIPT
for theme in dark light modern-dark modern-light; do
  set +e
  TRICH_SECRET_TOKEN="$M198_SECRET" API_KEY="$M198_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
    "$M198_WORK/lines.txt" --exit-after-ready --width 500 --height 260 \
    --theme "$theme" --script "$M198_DIR/core.txt" \
    --ppm "$M198_DIR/core-$theme.ppm" \
    >"$M198_DIR/core-$theme.out" 2>"$M198_DIR/core-$theme.err"
  c_rc=$?
  set -e
  [ "$c_rc" -eq 0 ] || {
    echo "test: 198 core $theme host exited $c_rc" >&2
    cat "$M198_DIR/core-$theme.out" "$M198_DIR/core-$theme.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$M198_DIR/core-$theme.err" || {
    echo "test: 198 core $theme missing ready stage" >&2
    cat "$M198_DIR/core-$theme.err" >&2 || true
    exit 1
  }
done

# ---- 8. Node assertions: geometry/text/colors/overlays/PTR/parity -------
M198_DIR="$M198_DIR" M198_STEPS="$M198_STEPS" \
M198_EDIT_PANE="$M198_EDIT_PANE" M198_DIR_PANE="$M198_DIR_PANE" \
M198_SECRET="$M198_SECRET" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M198_DIR
const stepsRoot = process.env.M198_STEPS
const editPane = process.env.M198_EDIT_PANE
const dirPane = process.env.M198_DIR_PANE
const secret = process.env.M198_SECRET
function fail(m) { console.error('test: 198 ' + m); process.exit(1) }
function parseKv(text) {
  const out = {}
  for (const part of text.split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) out[part.slice(0, i)] = part.slice(i + 1)
  }
  return out
}
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function parseSteps(file) {
  const lines = Fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let pending = { ind: [], ml: [], prompt: [], menu: [], status: [] }
  for (const line of lines) {
    if (line.startsWith('info host_column_indicator ')) pending.ind.push(line)
    else if (line.startsWith('info host_modeline ')) pending.ml.push(line)
    else if (line.startsWith('info host_prompt_panel ')) pending.prompt.push(line)
    else if (line.startsWith('info host_context_menu ')) pending.menu.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      const n = m ? Number(m[1]) : -1
      steps[n] = { ...pending, line }
      pending = { ind: [], ml: [], prompt: [], menu: [], status: [] }
    }
  }
  return { lines, steps }
}
function lastInd(step, surface, pane) {
  const list = step.ind.filter(l =>
    l.includes(' surface=' + surface + ' ') &&
    (pane === undefined || l.includes(' pane=' + pane + ' ')))
  return list.length ? list[list.length - 1] : ''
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
function rectDiff(imA, imB, rect) {
  const x0 = Math.max(0, Math.floor(rect.x))
  const y0 = Math.max(0, Math.floor(rect.y))
  const x1 = Math.min(Math.min(imA.w, imB.w), Math.ceil(rect.x + rect.w))
  const y1 = Math.min(Math.min(imA.h, imB.h), Math.ceil(rect.y + rect.h))
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++)
      if (!eq(rgbAt(imA, x, y), rgbAt(imB, x, y))) n++
  return n
}
function rectOf(g) {
  return {
    x: Number(g.x), y: Number(g.y), w: Number(g.w), h: Number(g.h),
  }
}
function textRectOf(g) {
  return {
    x: Number(g.text_x), y: Number(g.text_y),
    w: Number(g.text_w), h: Number(g.text_h),
  }
}
const PALETTES = {
  dark: {
    bg: [0x15, 0x41, 0x4b], border: [0x26, 0x8b, 0xd2],
    fg: [0xfd, 0xf6, 0xe3], divider: [0x58, 0x6e, 0x75],
    promptBg: [0x08, 0x40, 0x48], selected: [0x08, 0x3e, 0x55],
  },
  light: {
    bg: [0xee, 0xe8, 0xd5], border: [0x26, 0x8b, 0xd2],
    fg: [0x00, 0x2b, 0x36], divider: [0x93, 0xa1, 0xa1],
    promptBg: [0xe8, 0xea, 0xd8], selected: [0xcb, 0xe1, 0xdf],
  },
  'modern-dark': {
    bg: [0x16, 0x1b, 0x22], border: [0x58, 0xa6, 0xff],
    fg: [0xf0, 0xf6, 0xfc], divider: [0x30, 0x36, 0x3d],
    promptBg: [0x1c, 0x21, 0x28], selected: [0x1f, 0x3a, 0x5f],
  },
  'modern-light': {
    bg: [0xf6, 0xf8, 0xfa], border: [0x09, 0x69, 0xda],
    fg: [0x1f, 0x23, 0x28], divider: [0xd0, 0xd7, 0xde],
    promptBg: [0xf6, 0xf8, 0xfa], selected: [0xdd, 0xf4, 0xff],
  },
}
function hex(rgb) {
  return '#' + rgb.map(v => v.toString(16).padStart(2, '0')).join('')
}
function checkGeom(label, g, theme, expectedCol, expectedText, scale) {
  if (g.visible !== '1') fail(label + ' not visible: ' + JSON.stringify(g))
  if (Number(g.col) !== expectedCol)
    fail(label + ' col=' + g.col + ' want ' + expectedCol)
  if (g.text !== '"' + expectedText + '"')
    fail(label + ' text=' + g.text + ' want ' + expectedText)
  if (Number(g.focused) !== 1) fail(label + ' not focused')
  if (g.theme !== theme) fail(label + ' theme=' + g.theme + ' want ' + theme)
  const pal = PALETTES[theme]
  if (g.bg !== hex(pal.bg) || g.border_color !== hex(pal.border) ||
      g.fg !== hex(pal.fg))
    fail(label + ' palette colors mismatch: ' + JSON.stringify(g))
  if (Number(g.border) !== scale)
    fail(label + ' border=' + g.border + ' want ' + scale)
  if (!(Number(g.w) > 0 && Number(g.h) > 0 &&
        Number(g.x) >= Number(g.clip_x) &&
        Number(g.x) + Number(g.w) <= Number(g.clip_x) + Number(g.clip_w) &&
        Number(g.y) >= Number(g.clip_y) &&
        Number(g.y) + Number(g.h) <= Number(g.clip_y) + Number(g.clip_h)))
    fail(label + ' box outside content clip: ' + JSON.stringify(g))
}
function checkBoxPixels(label, im, g, theme) {
  const pal = PALETTES[theme]
  const box = rectOf(g)
  if (countRect(im, box, pal.bg) <= 0)
    fail(label + ' box fill pixels missing')
  if (countRect(im, box, pal.border) <= 0)
    fail(label + ' border pixels missing')
  if (countRectNon(im, textRectOf(g), pal.bg) <= 0)
    fail(label + ' text ink missing')
  if (countRect(im, textRectOf(g), pal.fg) <= 0)
    fail(label + ' fg text pixels missing')
}
function checkLogSanity(file) {
  const lines = Fs.readFileSync(file, 'utf8').split('\n')
  for (const line of lines) {
    if (!line.startsWith('info host_column_indicator ')) continue
    if (line.length > 512) fail('column indicator log too long: ' + line.length)
    const kv = parseKv(line)
    if (!/^\d+$/.test(kv.col || ''))
      fail('non-numeric indicator col: ' + line)
    if (line.includes('0123456789') || line.includes('tail line') ||
        line.includes(secret))
      fail('column indicator log leaked content/secret: ' + line)
    if (kv.visible === '1' && !/^"C[0-9]+"$/.test(kv.text || ''))
      fail('bad indicator text field: ' + line)
  }
}

// ---- Main service split assertions ---------------------------------------
const main = parseSteps(Path.join(dir, 'main.out'))
function mstep(n) { if (!main.steps[n]) fail('main missing step ' + n); return main.steps[n] }
function mainInd(stepN, pane) {
  const g = parseKv(lastInd(mstep(stepN), 'service', pane || editPane))
  if (!g.visible && g.focused === undefined)
    fail('main step ' + stepN + ' missing indicator log')
  return g
}
const expectedCols = {
  1: 0, 2: 0, 3: 10, 4: 0, 5: 0, 6: 1, 7: 8, 8: 9,
  9: 0, 10: 0, 11: 2, 12: 3, 13: 4, 14: 0, 15: 0, 16: 120,
  17: 120, 18: 120, 20: 10, 21: 10, 22: 10, 24: 10,
  26: 10, 28: 10, 31: 10, 32: 10,
}
for (const [nStr, col] of Object.entries(expectedCols)) {
  const n = Number(nStr)
  const g = mainInd(n, editPane)
  const text = 'C' + col
  checkGeom('main step ' + n, g, 'dark', col, text, 1)
  // Unfocused Dir/unfocused editable pane indicator hidden where present.
  const dirG = parseKv(lastInd(mstep(n), 'service', dirPane))
  if (dirG.visible !== '0' || dirG.focused !== '0')
    fail('main step ' + n + ' Dir pane indicator should be hidden: ' +
         JSON.stringify(dirG))
}
// C0..C9 are 2 chars; C10+ is 3+ chars, right-aligned to the content clip.
const ind0 = mainInd(1, editPane)
const ind10 = mainInd(3, editPane)
if (!(Number(ind10.w) > Number(ind0.w)))
  fail('C10 box not wider than C0: ' + ind10.w + ' vs ' + ind0.w)
if (Number(ind10.x) + Number(ind10.w) !==
    Number(ind10.clip_x) + Number(ind10.clip_w))
  fail('C10 box not right aligned to content clip: ' + JSON.stringify(ind10))
// h-scroll does not change indicator text/geometry or box pixels.
const ind16 = parseKv(lastInd(mstep(16), 'service', editPane))
const ind17 = parseKv(lastInd(mstep(17), 'service', editPane))
for (const k of [ 'col', 'text', 'x', 'y', 'w', 'h', 'text_x', 'text_w' ])
  if (ind16[k] !== ind17[k])
    fail('h-scroll changed indicator ' + k + ': ' + ind16[k] + ' vs ' + ind17[k])
const im16 = readPPM(Path.join(stepsRoot, 'main', 'step-16.ppm'))
const im17 = readPPM(Path.join(stepsRoot, 'main', 'step-17.ppm'))
if (rectDiff(im16, im17, rectOf(ind16)) !== 0)
  fail('h-scroll changed indicator box pixels')
checkBoxPixels('main step16', im16, ind16, 'dark')
console.log('  main C0/C10/tab C8/wide C2/C3/C4/edit/h-scroll C120/box parity PASS')

// Pointer click-through: clicking inside the overlay moves the content cursor.
const step20 = main.steps[20]
const step20kv = parseKv(step20.line)
if (Number(step20kv.cursor_line) !== 0 || Number(step20kv.cursor_col) <= 0)
  fail('click-through did not move cursor into top content row: ' + step20.line)
const ind20 = mainInd(20, editPane)
if (Number(ind20.col) !== Number(step20kv.cursor_col))
  fail('indicator col != 0-based cursor display col after click: ' +
       ind20.col + ' vs ' + step20kv.cursor_col)
const im20 = readPPM(Path.join(stepsRoot, 'main', 'step-20.ppm'))
checkBoxPixels('main step20', im20, ind20, 'dark')
// Left click must not have opened a context menu/prompt.
if (step20.menu.some(l => / event=render /.test(l)))
  fail('left click inside indicator opened context menu')
console.log('  pointer click-through box -> cursor line0 col' +
            step20kv.cursor_col + ' indicator ' + ind20.text + ' PASS')

// Prompt panel overlay precedence: prompt covers the box; Escape restores it.
const step22 = main.steps[22]
const step21 = main.steps[21]
const prompt = step22.prompt.concat(step21.prompt)
  .filter(l => / kind=open-file /.test(l)).pop()
if (!prompt) fail('open-file prompt panel render log missing')
const pg = parseKv(prompt)
const box20 = rectOf(ind20)
if (!(Number(pg.x) <= box20.x &&
      Number(pg.x) + Number(pg.w) >= box20.x + box20.w &&
      Number(pg.y) <= box20.y &&
      Number(pg.y) + Number(pg.h) >= box20.y + box20.h))
  fail('prompt panel does not cover indicator box: ' + prompt)
const im22 = readPPM(Path.join(stepsRoot, 'main', 'step-22.ppm'))
const palDark = PALETTES.dark
if (countRect(im22, box20, palDark.promptBg) <= 0)
  fail('prompt panel fill not painted over indicator box')
if (countRect(im22, box20, palDark.border) !== 0)
  fail('indicator border survived under prompt panel')
const im24 = readPPM(Path.join(stepsRoot, 'main', 'step-24.ppm'))
if (rectDiff(im20, im24, box20) !== 0)
  fail('indicator did not return after prompt cancel')
console.log('  prompt panel overlay above indicator + cancel restore PASS')

// Context menu overlay precedence (drawn last over indicator).
const step25 = main.steps[25]
const menu = step25.menu.filter(l => / event=render /.test(l)).pop()
if (!menu) fail('context menu render log missing over indicator')
const mg = parseKv(menu)
const menuRect = { x: Number(mg.x), y: Number(mg.y), w: Number(mg.w), h: Number(mg.h) }
const overlapX0 = Math.max(box20.x, menuRect.x)
const overlapY0 = Math.max(box20.y, menuRect.y)
const overlapX1 = Math.min(box20.x + box20.w, menuRect.x + menuRect.w)
const overlapY1 = Math.min(box20.y + box20.h, menuRect.y + menuRect.h)
if (overlapX1 <= overlapX0 || overlapY1 <= overlapY0)
  fail('context menu does not overlap indicator box')
const im25 = readPPM(Path.join(stepsRoot, 'main', 'step-25.ppm'))
if (rectDiff(im20, im25, box20) <= 0)
  fail('context menu did not paint over indicator box pixels')
const im28 = readPPM(Path.join(stepsRoot, 'main', 'step-28.ppm'))
if (rectDiff(im20, im28, box20) !== 0)
  fail('indicator did not return after context menu cancel')
console.log('  context menu overlay above indicator + cancel restore PASS')

// Focus swap to Dir (non-editable) hides both; swap back restores editable.
for (const n of [ 29, 30 ]) {
  const eg = parseKv(lastInd(mstep(n), 'service', editPane))
  const dg = parseKv(lastInd(mstep(n), 'service', dirPane))
  if (eg.visible !== '0' || eg.focused !== '0')
    fail('step ' + n + ' unfocused editable indicator not hidden')
  if (dg.visible !== '0' || dg.focused !== '1' || dg.col !== '0')
    fail('step ' + n + ' focused Dir indicator not hidden: ' + JSON.stringify(dg))
  const im = readPPM(Path.join(stepsRoot, 'main', `step-${String(n).padStart(2, '0')}.ppm`))
  if (rectDiff(im20, im, box20) <= 0)
    fail('step ' + n + ' Dir focus did not remove indicator overlay')
}
const im31 = readPPM(Path.join(stepsRoot, 'main', 'step-31.ppm'))
if (rectDiff(im20, im31, box20) !== 0)
  fail('indicator did not restore after focus returned to editable')
console.log('  split focus swap editable/Dir hide + restore PASS')

// ---- Palette assertions ---------------------------------------------------
const palette = parseSteps(Path.join(dir, 'palette.out'))
const paletteSteps = [
  [ 2, 'dark', 0, 'C0', 'step-02.ppm' ],
  [ 4, 'light', 0, 'C0', 'step-04.ppm' ],
  [ 6, 'modern-dark', 0, 'C0', 'step-06.ppm' ],
  [ 8, 'modern-light', 0, 'C0', 'step-08.ppm' ],
  [ 10, 'modern-light', 1, 'C1', 'step-10.ppm' ],
]
let paletteFirstBox = null
for (const [n, theme, col, text, pp] of paletteSteps) {
  const st = palette.steps[n]
  if (!st) fail('palette missing step ' + n)
  const g = parseKv(lastInd(st, 'service'))
  checkGeom('palette step ' + n + ' ' + theme, g, theme, col, text, 1)
  const box = rectOf(g)
  if (!paletteFirstBox) paletteFirstBox = box
  const im = readPPM(Path.join(stepsRoot, 'palette', pp))
  checkBoxPixels('palette step ' + n + ' ' + theme, im, g, theme)
  console.log('  palette ' + theme + ' ' + text + ' box=' + g.x + ',' + g.y +
              ',' + g.w + 'x' + g.h + ' PASS')
}

// ---- Partial/full redraw parity ------------------------------------------
if (!/^info redraw .*full=0 /m.test(
    Fs.readFileSync(Path.join(dir, 'parity-partial.out'), 'utf8')))
  fail('partial run never emitted full=0 redraw')
if (/^info redraw .*full=0 /m.test(
    Fs.readFileSync(Path.join(dir, 'parity-full.out'), 'utf8')))
  fail('--full-redraw run emitted partial redraw')
const pSteps = Fs.readdirSync(Path.join(stepsRoot, 'parity-partial'))
  .filter(f => /^step-\d+\.ppm$/.test(f)).sort()
if (!pSteps.length) fail('parity step PPMs missing')
for (const f of pSteps) {
  const a = Fs.readFileSync(Path.join(stepsRoot, 'parity-partial', f))
  const bPath = Path.join(stepsRoot, 'parity-full', f)
  if (!Fs.existsSync(bPath)) fail('parity full missing ' + f)
  if (!a.equals(Fs.readFileSync(bPath)))
    fail('partial/full PPM differs: ' + f)
}
const ppart = parseSteps(Path.join(dir, 'parity-partial.out'))
const pfull = parseSteps(Path.join(dir, 'parity-full.out'))
for (const n of [ 4, 5, 6, 7, 8 ]) {
  const a = parseKv(lastInd(ppart.steps[n], 'service'))
  const b = parseKv(lastInd(pfull.steps[n], 'service'))
  if (a.col !== b.col || a.text !== b.text || a.visible !== b.visible)
    fail('partial/full indicator log differs at step ' + n)
}
console.log('  partial/full redraw PPM byte parity (' + pSteps.length +
            ' steps, indicator changes on lower rows) PASS')

// ---- Narrow/tiny hide ----------------------------------------------------
for (const name of [ 'narrow', 'tiny' ]) {
  const st = parseSteps(Path.join(dir, name + '.out'))
  const n = Object.keys(st.steps).length
  const g = parseKv(lastInd(st.steps[n], 'service'))
  if (g.visible !== '0')
    fail(name + ' expected hidden indicator, got ' + JSON.stringify(g))
  console.log('  ' + name + ' pane indicator hidden safely PASS')
}

// ---- Scale=2 -------------------------------------------------------------
const s2 = parseSteps(Path.join(dir, 'scale2.out'))
const vp2 = s2.lines.find(l => l.startsWith('info viewport ')) || ''
const scale2 = Number((vp2.match(/ scale=(\d+)/) || [])[1]) || 1
if (scale2 !== 2) fail('scale2 viewport scale=' + scale2)
const s2ml = s2.steps[1].ml.filter(l => / surface=editable /.test(l)).pop()
const s2dir = s2.steps[1].ml.filter(l => / surface=dir /.test(l)).pop()
if (!s2ml || !s2dir) fail('scale2 split modelines missing')
const s2editPane = parseKv(s2ml).pane
const s2dirPane = parseKv(s2dir).pane
const s2g1 = parseKv(lastInd(s2.steps[1], 'service', s2editPane))
const s2g2 = parseKv(lastInd(s2.steps[4], 'service', s2editPane))
checkGeom('scale2 step1', s2g1, 'modern-light', 0, 'C0', 2)
checkGeom('scale2 step4', s2g2, 'modern-light', 1, 'C1', 2)
if (Number(s2g1.h) !== Number(s2g2.h) || Number(s2g1.h) <= 24)
  fail('scale2 box height not scaled content row: ' + JSON.stringify(s2g1))
const s2dirG = parseKv(lastInd(s2.steps[4], 'service', s2dirPane))
if (s2dirG.visible !== '0' || s2dirG.focused !== '0')
  fail('scale2 unfocused Dir indicator not hidden')
const ims2 = readPPM(Path.join(stepsRoot, 'scale2', 'step-04.ppm'))
checkBoxPixels('scale2 step4', ims2, s2g2, 'modern-light')
console.log('  scale2 modern-light split C0/C1 border=' + s2g2.border +
            ' box=' + s2g2.w + 'x' + s2g2.h + ' PASS')

// ---- Core/local fallback, all four palettes ------------------------------
for (const theme of [ 'dark', 'light', 'modern-dark', 'modern-light' ]) {
  const parsed = parseSteps(Path.join(dir, 'core-' + theme + '.out'))
  const lastN = Math.max(...Object.keys(parsed.steps).map(Number))
  const g = parseKv(lastInd(parsed.steps[lastN], 'core'))
  checkGeom('core ' + theme, g, theme, 3, 'C3', 1)
  const im = readPPM(Path.join(dir, 'core-' + theme + '.ppm'))
  checkBoxPixels('core ' + theme, im, g, theme)
  console.log('  core ' + theme + ' C3 box=' + g.x + ',' + g.y + ',' +
              g.w + 'x' + g.h + ' PASS')
}

// ---- Bounded/safe logs and token/secret non-leak -------------------------
for (const name of [ 'probe', 'main', 'palette', 'parity-partial',
                     'parity-full', 'narrow', 'tiny', 'scale2' ])
  checkLogSanity(Path.join(dir, name + '.out'))
for (const theme of [ 'dark', 'light', 'modern-dark', 'modern-light' ])
  checkLogSanity(Path.join(dir, 'core-' + theme + '.out'))
for (const f of Fs.readdirSync(dir)) {
  if (!/\.(out|err)$/.test(f)) continue
  const text = Fs.readFileSync(Path.join(dir, f), 'utf8')
  if (text.includes(secret)) fail(f + ' leaked secret sentinel')
}
console.log('  bounded content-free indicator logs + token/secret non-leak PASS')
NODE

if grep -aFq "$M198_SECRET" "$M198_DIR"/*.out "$M198_DIR"/*.err \
     "$M198_STEPS"/*/*.ppm "$M198_DIR"/core-*.ppm 2>/dev/null; then
  echo "test: 198 secret leaked into logs/PPM" >&2
  exit 1
fi
echo "test: PASS 198 Bred C<col> column indicator overlay (service+core, palettes/scale2/split/narrow/tiny, click-through, overlays, partial/full parity)"
