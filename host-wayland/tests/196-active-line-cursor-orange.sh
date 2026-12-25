#!/bin/sh
# weight: 3000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 196. Todo 164 active-line underline + cursor share the focused current-line
# gutter number's orange accent (active_line == cursor == gutter_active_fg):
# core-local and service editable panes across Solarized dark/light and modern
# dark/light, focused underline/cursor/gutter-number PPM color parity,
# inactive-pane active_line_dim underline + documented dim-blue gutter number,
# split focus swap, live theme switch redraw, edit-cursor PPM change, and
# token/secret non-leak.

AC_DIR="$TMP/active-line-orange"
AC_WORK="$AC_DIR/work"
AC_RT="$AC_DIR/runtime"
AC_SOCK="$AC_RT/context.sock"
AC_TOKEN="$AC_RT/token"
AC_DIR_STEPS="$AC_DIR/steps"
AC_CORE_DIR="$AC_DIR/core"
AC_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
AC_SECRET="ACTIVE_LINE_ORANGE_SECRET_164_SENTINEL"
mkdir -p "$AC_RT" "$AC_WORK" "$AC_RT" "$AC_DIR_STEPS" "$AC_CORE_DIR"
chmod 700 "$AC_RT"
printf 'alpha one\nbeta two\ngamma three\ndelta four\n' >"$AC_WORK/a.txt"
printf 'bravo one\nbravo two\nbravo three\n' >"$AC_WORK/b.txt"

run_core() {
  c_name=$1
  c_theme=$2
  set +e
  TRICH_SECRET_TOKEN="$AC_SECRET" API_KEY="$AC_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    "$AC_WORK/a.txt" --exit-after-ready --width 800 --height 200 \
    --no-syntax --theme "$c_theme" \
    --ppm "$AC_CORE_DIR/$c_name.ppm" \
    >"$AC_CORE_DIR/$c_name.out" 2>"$AC_CORE_DIR/$c_name.err"
  c_rc=$?
  set -e
  if [ "$c_rc" -ne 0 ]; then
    echo "test: 196 core $c_name exited $c_rc" >&2
    cat "$AC_CORE_DIR/$c_name.out" "$AC_CORE_DIR/$c_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AC_CORE_DIR/$c_name.err" || {
    echo "test: 196 core $c_name missing ready stage" >&2
    cat "$AC_CORE_DIR/$c_name.err" >&2 || true
    exit 1
  }
}

run_core dark dark
run_core light light
run_core modern-dark modern-dark
run_core modern-light modern-light

AC_CORE_DIR="$AC_CORE_DIR" node - "$AC_CORE_DIR" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.argv[2]
function fail(msg) { console.error('test: 196 core ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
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
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function hex(rgb) {
  return '#' + rgb.map(v => v.toString(16).padStart(2, '0')).join('')
}
// cursor/active_line == gutter_active_fg orange; active_line_dim = 40% orange
// over background; documented inactive gutter number stays dim blue.
const PALETTES = {
  dark: {
    orange: [ 220, 50, 47 ], dim: [ 88, 46, 51 ],
    inactiveGutter: [ 38, 139, 210 ], oldBlue: [ 38, 139, 210 ],
  },
  light: {
    orange: [ 220, 50, 47 ], dim: [ 240, 168, 155 ],
    inactiveGutter: [ 38, 139, 210 ], oldBlue: [ 38, 139, 210 ],
  },
  'modern-dark': {
    orange: [ 255, 166, 87 ], dim: [ 110, 77, 49 ],
    inactiveGutter: [ 88, 166, 255 ], oldBlue: [ 88, 166, 255 ],
  },
  'modern-light': {
    orange: [ 188, 76, 0 ], dim: [ 228, 183, 153 ],
    inactiveGutter: [ 9, 105, 218 ], oldBlue: [ 9, 105, 218 ],
  },
}
function parseKv(text) {
  const out = {}
  for (const part of text.split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) out[part.slice(0, i)] = part.slice(i + 1)
  }
  return out
}
function checkCore(name, palette) {
  const p = PALETTES[palette]
  const out = fs.readFileSync(path.join(dir, name + '.out'), 'utf8')
  const im = readPPM(path.join(dir, name + '.ppm'))
  const vm = out.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
  const gm = out.match(/^info gutter surface=core .*$/m)
  if (!vm || !gm) fail(palette + ' missing viewport/gutter log')
  const gf = parseKv(gm[0])
  const scale = Number(vm[1]), lineH = Number(vm[3])
  const top = Number(gf.top), gr = Number(gf.gutter_right)
  const first = Number(gf.first_line), active = Number(gf.active_line)
  const textX0 = Number(gf.text_x0)
  const row = active - first
  if (row < 0) fail(palette + ' active line offscreen')
  if (gf.focused !== '1') fail(palette + ' core gutter not focused')
  if (gf.active_fg !== hex(p.orange))
    fail(palette + ' gutter active_fg=' + gf.active_fg + ' want ' + hex(p.orange))
  const uy = top + (row + 1) * lineH - scale
  const x0 = gr + 4
  const width = 120
  const x1 = x0 + width
  const got = count(im, p.orange, x0, uy, x1, uy + scale)
  if (got !== width * scale)
    fail(palette + ' core underline orange pixels=' + got + ' want ' +
         width * scale + ' at y=' + uy)
  if (count(im, p.dim, x0, uy, x1, uy + scale) !== 0 ||
      count(im, p.oldBlue, x0, uy, x1, uy + scale) !== 0)
    fail(palette + ' core focused underline rendered non-orange color')
  const cursorX = textX0
  const cursorY0 = top + row * lineH + scale
  const cursorY1 = top + (row + 1) * lineH - scale
  const cursorPx = count(im, p.orange, cursorX, cursorY0,
                         cursorX + 2 * scale, cursorY1)
  if (cursorPx <= 0)
    fail(palette + ' core cursor bar missing at x=' + cursorX +
         ' y=' + cursorY0 + '..' + cursorY1)
  if (count(im, p.oldBlue, cursorX, cursorY0,
            cursorX + 2 * scale, cursorY1) !== 0)
    fail(palette + ' core cursor bar rendered old blue')
  const gutterX0 = Number(gf.x0)
  const gutterX1 = Math.max(gutterX0 + 1, gr - scale)
  const numPx = count(im, p.orange, gutterX0, top + row * lineH,
                      gutterX1, top + (row + 1) * lineH)
  if (numPx <= 0)
    fail(palette + ' core focused gutter number missing orange pixels')
  if (count(im, p.inactiveGutter, gutterX0, top + row * lineH,
            gutterX1, top + (row + 1) * lineH) !== 0)
    fail(palette + ' core focused gutter number rendered inactive blue')
  console.log('  active-line-orange core ' + palette + ' underline/cursor/gutter=' +
              got + '/' + cursorPx + '/' + numPx + ' PASS')
}
for (const palette of [ 'dark', 'light', 'modern-dark', 'modern-light' ])
  checkCore(palette, palette)
NODE

start_service() {
  rm -f "$AC_SOCK" "$AC_TOKEN"
  "$GO_WRAPPER" --service socket --runtime-dir "$AC_RT" --work "$AC_WORK" \
    --context-id ctx-host-active-line-orange --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 --opencode-fixture "$AC_FIXTURE" \
    >"$AC_DIR/svc.out" 2>"$AC_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$AC_SOCK" ] || [ ! -f "$AC_TOKEN" ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 196 service exited early" >&2
      cat "$AC_DIR/svc.err" >&2 || true
      exit 1
    fi
    i=$((i + 1))
    [ "$i" -lt 500 ] || {
      echo "test: 196 service socket/token missing" >&2
      cat "$AC_DIR/svc.err" >&2 || true
      exit 1
    }
    sleep 0.02
  done
  AC_TOKEN_VALUE=$(cat "$AC_TOKEN")
}

stop_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  rm -f "$AC_SOCK" "$AC_TOKEN"
}

cat >"$AC_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1 split vertical
theme dark
theme light
theme modern-dark
theme modern-light
key C-o
theme dark
key C-o
text Z
SCRIPT

run_service_host() {
  h_steps="$AC_DIR_STEPS"
  mkdir -p "$h_steps"
  set +e
  TRICH_SECRET_TOKEN="$AC_SECRET" API_KEY="$AC_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$AC_SOCK" --token-file "$AC_TOKEN" --role edit \
    --work "$AC_WORK" --exit-after-ready --script "$AC_DIR/script.txt" \
    --ppm-step-dir "$h_steps" --ppm "$AC_DIR/service.ppm" \
    --width 800 --height 400 --no-syntax \
    >"$AC_DIR/service.out" 2>"$AC_DIR/service.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 196 service host exited $h_rc" >&2
    cat "$AC_DIR/service.out" "$AC_DIR/service.err" >&2 || true
    tail -30 "$AC_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AC_DIR/service.err" || {
    echo "test: 196 service host missing ready stage" >&2
    cat "$AC_DIR/service.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$AC_DIR/service.out"; then
    echo "test: 196 service host rejected script action" >&2
    grep 'script_step .*response_ok=0' "$AC_DIR/service.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$AC_DIR/service.out"; then
    echo "test: 196 service host saw failed service response" >&2
    grep '^info service_response .*ok=0' "$AC_DIR/service.out" >&2 || true
    exit 1
  fi
}

start_service
run_service_host
AC_SERVICE_TOKEN="$AC_TOKEN_VALUE"
stop_service

AC_DIR="$AC_DIR" AC_DIR_STEPS="$AC_DIR_STEPS" \
AC_TOKEN_VALUE="$AC_SERVICE_TOKEN" AC_SECRET="$AC_SECRET" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.AC_DIR
const stepsRoot = process.env.AC_DIR_STEPS
function fail(msg) { console.error('test: 196 ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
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
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function hex(rgb) {
  return '#' + rgb.map(v => v.toString(16).padStart(2, '0')).join('')
}
const PALETTES = {
  dark: {
    orange: [ 220, 50, 47 ], dim: [ 88, 46, 51 ],
    inactiveGutter: [ 38, 139, 210 ], oldBlue: [ 38, 139, 210 ],
  },
  light: {
    orange: [ 220, 50, 47 ], dim: [ 240, 168, 155 ],
    inactiveGutter: [ 38, 139, 210 ], oldBlue: [ 38, 139, 210 ],
  },
  'modern-dark': {
    orange: [ 255, 166, 87 ], dim: [ 110, 77, 49 ],
    inactiveGutter: [ 88, 166, 255 ], oldBlue: [ 88, 166, 255 ],
  },
  'modern-light': {
    orange: [ 188, 76, 0 ], dim: [ 228, 183, 153 ],
    inactiveGutter: [ 9, 105, 218 ], oldBlue: [ 9, 105, 218 ],
  },
}
function parseKv(text) {
  const out = {}
  for (const part of text.split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) out[part.slice(0, i)] = part.slice(i + 1)
  }
  return out
}
function parseSections(file) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  const steps = {}
  let pending = []
  for (const line of lines) {
    if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        pending.push(line)
        steps[Number(m[1])] = pending
        pending = []
        continue
      }
    }
    pending.push(line)
  }
  return { lines, steps }
}
const { lines, steps } = parseSections(path.join(dir, 'service.out'))
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vm) fail('service missing viewport log')
const scale = Number(vm[3]), cell = Number(vm[4]), lineH = Number(vm[5])
const margin = 8 * scale
const stepPalette = {
  3: 'dark', 4: 'light', 5: 'modern-dark', 6: 'modern-light',
  7: 'modern-light', 8: 'dark', 9: 'dark', 10: 'dark',
}
const panes = {}
for (const line of lines) {
  if (line.startsWith('info service_pane ')) {
    const s = parseKv(line)
    if (s.pane) panes[s.pane] = s
  }
}
function checkPane(im, stepNo, palette, id, g, focused, cursorCol) {
  const p = PALETTES[palette]
  const pane = panes[id]
  if (!pane) fail('step ' + stepNo + ' missing service_pane ' + id)
  if (g.active_fg !== hex(p.orange))
    fail('step ' + stepNo + ' pane ' + id + ' active_fg=' + g.active_fg +
         ' want ' + hex(p.orange))
  const top = Number(g.top)
  const gr = Number(g.gutter_right)
  const textX0 = Number(g.text_x0)
  const first = Number(g.first_line)
  const activeLine = Number(g.active_line)
  const row = activeLine - first
  if (row < 0) fail('step ' + stepNo + ' pane ' + id + ' active line offscreen')
  const uy = top + (row + 1) * lineH - scale
  const paneX1 = Math.min(im.w, margin +
    Math.round((Number(pane.x) + Number(pane.cols)) * cell))
  const x0 = gr + 4
  const width = 80
  const x1 = Math.min(x0 + width, paneX1 - scale)
  const bandW = x1 - x0
  if (bandW < 40)
    fail('step ' + stepNo + ' pane ' + id + ' band clipped ' + bandW)
  const want = focused ? p.orange : p.dim
  const other = focused ? p.dim : p.orange
  const got = count(im, want, x0, uy, x1, uy + scale)
  if (got !== bandW * scale)
    fail('step ' + stepNo + ' ' + palette + ' pane ' + id +
         (focused ? ' focused' : ' inactive') + ' underline pixels=' + got +
         ' want ' + bandW * scale + ' color=' + want)
  if (count(im, other, x0, uy, x1, uy + scale) !== 0 ||
      count(im, p.oldBlue, x0, uy, x1, uy + scale) !== 0)
    fail('step ' + stepNo + ' ' + palette + ' pane ' + id +
         ' underline rendered non-target/old color')
  const boxY0 = top + row * lineH + scale
  const boxY1 = top + (row + 1) * lineH - scale
  const scrollX = Number(g.scroll_x || 0)
  const focusedBoxX0 = textX0 + Math.round((cursorCol - scrollX) * cell)
  const bar = count(im, p.orange, focusedBoxX0, boxY0,
                    focusedBoxX0 + 2 * scale, boxY1)
  if (focused && bar <= 0)
    fail('step ' + stepNo + ' focused pane ' + id + ' orange cursor bar missing at x=' +
         focusedBoxX0 + ' col=' + cursorCol + ' textX0=' + textX0 +
         ' row=' + row + ' bar=' + bar)
  if (!focused &&
      count(im, p.orange, textX0, boxY0, textX0 + 2 * scale, boxY1) !== 0)
    fail('step ' + stepNo + ' inactive pane ' + id +
         ' rendered orange cursor bar pixels')
  const gutterX0 = Number(g.x0)
  const gutterX1 = Math.max(gutterX0 + 1, gr - scale)
  const rowY0 = top + row * lineH
  const rowY1 = top + (row + 1) * lineH
  const numOrange = count(im, p.orange, gutterX0, rowY0, gutterX1, rowY1)
  const numDimBlue = count(im, p.inactiveGutter, gutterX0, rowY0,
                           gutterX1, rowY1)
  if (focused && numOrange <= 0)
    fail('step ' + stepNo + ' focused pane ' + id +
         ' gutter number missing orange pixels')
  if (focused && numDimBlue !== 0)
    fail('step ' + stepNo + ' focused pane ' + id +
         ' gutter number rendered inactive blue')
  if (!focused && numOrange !== 0)
    fail('step ' + stepNo + ' inactive pane ' + id +
         ' gutter number rendered orange pixels=' + numOrange)
  if (!focused && numDimBlue <= 0)
    fail('step ' + stepNo + ' inactive pane ' + id +
         ' gutter number missing documented dim-blue pixels')
  if (focused)
    console.log('  active-line-orange service step ' + stepNo + ' ' + palette +
                ' focused underline/cursor/gutter=' + got + '/' + bar + '/' +
                numOrange + ' PASS')
}

for (let stepNo = 3; stepNo <= 10; stepNo++) {
  const section = steps[stepNo]
  if (!section) fail('service missing script step ' + stepNo)
  const palette = stepPalette[stepNo]
  const gutters = {}
  for (const line of section) {
    if (line.startsWith('info gutter surface=editable ')) {
      const g = parseKv(line)
      if (g.pane) gutters[g.pane] = g
    }
  }
  const ids = Object.keys(gutters)
  if (ids.length !== 2)
    fail('step ' + stepNo + ' expected 2 editable panes got ' + JSON.stringify(ids))
  const active = ids.filter(id => gutters[id].focused === '1')
  const inactive = ids.filter(id => gutters[id].focused === '0')
  if (active.length !== 1 || inactive.length !== 1)
    fail('step ' + stepNo + ' focus state wrong active=' + JSON.stringify(active) +
         ' inactive=' + JSON.stringify(inactive))
  const im = readPPM(path.join(stepsRoot,
    'step-' + String(stepNo).padStart(2, '0') + '.ppm'))
  const stepLine = section.find(l => l.startsWith('info script_step ')) || ''
  const stepKv = parseKv(stepLine)
  const cursorCol = stepKv.cursor_col !== undefined ? Number(stepKv.cursor_col) : 0
  for (const id of ids)
    checkPane(im, stepNo, palette, id, gutters[id], gutters[id].focused === '1',
              cursorCol)
}
const editA = fs.readFileSync(path.join(stepsRoot, 'step-09.ppm'))
const editB = fs.readFileSync(path.join(stepsRoot, 'step-10.ppm'))
if (editA.equals(editB))
  fail('service text edit step-10 PPM did not change')
console.log('  active-line-orange service edit cursor/active-line PPM change PASS')

if (process.env.AC_DIR_STEPS) {
  const token = process.env.AC_TOKEN_VALUE || ''
  const secret = process.env.AC_SECRET || ''
  if (!token || !secret) fail('missing token/secret sentinel')
  for (const ext of [ '.out', '.err' ]) {
    const text = fs.readFileSync(path.join(dir, 'service' + ext), 'utf8')
    if (text.includes(token)) fail('service' + ext + ' leaked service token')
    if (text.includes(secret)) fail('service' + ext + ' leaked secret sentinel')
  }
  for (const name of [ 'dark', 'light', 'modern-dark', 'modern-light' ]) {
    for (const ext of [ '.out', '.err' ]) {
      const text = fs.readFileSync(path.join(dir, 'core', name + ext), 'utf8')
      if (text.includes(token)) fail('core/' + name + ext + ' leaked service token')
      if (text.includes(secret)) fail('core/' + name + ext + ' leaked secret sentinel')
    }
  }
}
NODE

if grep -aFq "$AC_SERVICE_TOKEN" "$AC_DIR_STEPS"/*.ppm "$AC_DIR/service.ppm" \
     "$AC_CORE_DIR"/*.ppm 2>/dev/null; then
  echo "test: 196 service token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS 196 active-line underline cursor orange matches current-line gutter number (core+service, four palettes, focus/split/edit)"
