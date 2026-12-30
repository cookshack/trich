#!/bin/sh
# weight: 3000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 177. Todo 128/164 Bred-parity active-line underline/cursor color:
# focused editable underline and cursor use the exact cursor palette color,
# which since todo 164 is the focused current-line gutter-number orange
# (active_line == cursor == gutter_active_fg); inactive panes use
# active_line_dim (40% orange over background); core-local and service
# editable panes; all four palettes dark/light/modern-dark/modern-light; split
# focus swaps; live theme switch redraw; partial/full redraw parity; cursor
# geometry preserved; old blue/red/washed-out active-line colors gone;
# token/secret non-leak.

AL_DIR="$TMP/active-line"
AL_WORK="$AL_DIR/work"
AL_RT="$AL_DIR/runtime"
AL_SOCK="$AL_RT/context.sock"
AL_TOKEN="$AL_RT/token"
AL_DIR_STEPS="$AL_DIR/steps"
AL_CORE_DIR="$AL_DIR/core"
AL_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
AL_SECRET="ACTIVE_LINE_SECRET_128_SENTINEL"
mkdir -p "$AL_RT" "$AL_WORK" "$AL_DIR_STEPS" "$AL_CORE_DIR"
chmod 700 "$AL_RT"
printf 'alpha one\nbeta two\ngamma three\ndelta four\n' >"$AL_WORK/a.txt"
printf 'bravo one\nbravo two\nbravo three\n' >"$AL_WORK/b.txt"

run_core() {
  c_name=$1
  c_theme=$2
  set +e
  TRICH_SECRET_TOKEN="$AL_SECRET" API_KEY="$AL_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    "$AL_WORK/a.txt" --exit-after-ready --width 800 --height 200 \
    --no-syntax --theme "$c_theme" \
    --ppm "$AL_CORE_DIR/$c_name.ppm" \
    >"$AL_CORE_DIR/$c_name.out" 2>"$AL_CORE_DIR/$c_name.err"
  c_rc=$?
  set -e
  if [ "$c_rc" -ne 0 ]; then
    echo "test: 177 core $c_name exited $c_rc" >&2
    cat "$AL_CORE_DIR/$c_name.out" "$AL_CORE_DIR/$c_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AL_CORE_DIR/$c_name.err" || {
    echo "test: 177 core $c_name missing ready stage" >&2
    cat "$AL_CORE_DIR/$c_name.err" >&2 || true
    exit 1
  }
}

run_core dark dark
run_core light light
run_core modern-dark modern-dark
run_core modern-light modern-light

AL_DIR="$AL_DIR" node - "$AL_CORE_DIR" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.argv[2]
function fail(msg) { console.error('test: 177 ' + msg); process.exit(1) }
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
const PALETTES = {
  dark: {
    cursor: [ 220, 50, 47 ], dim: [ 88, 46, 51 ],
    oldActive: [ 110, 47, 51 ], oldDim: [ 33, 44, 53 ],
    oldBlue: [ 38, 139, 210 ],
  },
  light: {
    cursor: [ 220, 50, 47 ], dim: [ 240, 168, 155 ],
    oldActive: [ 237, 148, 137 ], oldDim: [ 248, 217, 200 ],
    oldBlue: [ 38, 139, 210 ],
  },
  'modern-dark': {
    cursor: [ 255, 166, 87 ], dim: [ 110, 77, 49 ],
    oldActive: [ 33, 38, 45 ], oldDim: [ 18, 23, 30 ],
    oldBlue: [ 88, 166, 255 ],
  },
  'modern-light': {
    cursor: [ 188, 76, 0 ], dim: [ 228, 183, 153 ],
    oldActive: [ 234, 238, 242 ], oldDim: [ 246, 248, 250 ],
    oldBlue: [ 9, 105, 218 ],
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
  if (!vm || !gm) fail('core ' + palette + ' missing viewport/gutter log')
  const gf = parseKv(gm[0])
  const scale = Number(vm[1]), cell = Number(vm[2]), lineH = Number(vm[3])
  const top = Number(gf.top), gr = Number(gf.gutter_right)
  const first = Number(gf.first_line), active = Number(gf.active_line)
  const textX0 = Number(gf.text_x0)
  const row = active - first
  if (row < 0) fail('core ' + palette + ' active line offscreen')
  const uy = top + (row + 1) * lineH - scale
  const x0 = gr + 4
  const width = 120
  const x1 = x0 + width
  const got = count(im, p.cursor, x0, uy, x1, uy + scale)
  if (got !== width * scale)
    fail('core ' + palette + ' focused underline cursor pixels=' + got +
         ' want ' + width * scale + ' at y=' + uy)
  if (count(im, p.dim, x0, uy, x1, uy + scale) !== 0)
    fail('core ' + palette + ' focused underline rendered dim color')
  if (count(im, p.oldActive, x0, uy, x1, uy + scale) !== 0 ||
      count(im, p.oldDim, x0, uy, x1, uy + scale) !== 0)
    fail('core ' + palette + ' focused underline rendered old active-line color')
  if (count(im, p.oldBlue, x0, uy, x1, uy + scale) !== 0)
    fail('core ' + palette + ' focused underline rendered old blue cursor color')
  const cursorX = textX0
  const cursorY0 = top + row * lineH + scale
  const cursorY1 = top + (row + 1) * lineH - scale
  const cursorPx = count(im, p.cursor, cursorX, cursorY0,
                         cursorX + 2 * scale, cursorY1)
  if (cursorPx <= 0)
    fail('core ' + palette + ' cursor bar missing at x=' + cursorX +
         ' y=' + cursorY0 + '..' + cursorY1)
  const bgPx = count(im, p.cursor, cursorX + Math.round(cell * 4),
                     cursorY0, cursorX + Math.round(cell * 5), cursorY1)
  if (bgPx !== 0)
    fail('core ' + palette + ' cursor color leaked beyond cursor cell')
  console.log('  active-line core ' + palette + ' underline/cursor pixels=' +
              got + '/' + cursorPx + ' PASS')
}
for (const palette of [ 'dark', 'light', 'modern-dark', 'modern-light' ])
  checkCore(palette, palette)
NODE

start_service() {
  rm -f "$AL_SOCK" "$AL_TOKEN"
  "$GO_WRAPPER" --service socket --runtime-dir "$AL_RT" --work "$AL_WORK" \
    --context-id ctx-host-active-line --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 --opencode-fixture "$AL_FIXTURE" \
    >"$AL_DIR/svc.out" 2>"$AL_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$AL_SOCK" ] || [ ! -f "$AL_TOKEN" ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 177 service exited early" >&2
      cat "$AL_DIR/svc.err" >&2 || true
      exit 1
    fi
    i=$((i + 1))
    [ "$i" -lt 500 ] || {
      echo "test: 177 service socket/token missing" >&2
      cat "$AL_DIR/svc.err" >&2 || true
      exit 1
    }
    sleep 0.02
  done
  AL_TOKEN_VALUE=$(cat "$AL_TOKEN")
}

stop_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  rm -f "$AL_SOCK" "$AL_TOKEN"
}

cat >"$AL_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1 split vertical
theme dark
theme light
theme modern-dark
theme modern-light
key C-o
theme dark
key C-o
SCRIPT

run_service_host() {
  h_name=$1
  shift
  h_steps="$AL_DIR_STEPS/$h_name"
  mkdir -p "$h_steps"
  set +e
  TRICH_SECRET_TOKEN="$AL_SECRET" API_KEY="$AL_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$AL_SOCK" --token-file "$AL_TOKEN" --role edit \
    --work "$AL_WORK" --exit-after-ready --script "$AL_DIR/script.txt" \
    --ppm-step-dir "$h_steps" --ppm "$AL_DIR/$h_name.ppm" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$AL_DIR/$h_name.out" 2>"$AL_DIR/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 177 service host $h_name exited $h_rc" >&2
    cat "$AL_DIR/$h_name.out" "$AL_DIR/$h_name.err" >&2 || true
    tail -30 "$AL_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AL_DIR/$h_name.err" || {
    echo "test: 177 service host $h_name missing ready stage" >&2
    cat "$AL_DIR/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$AL_DIR/$h_name.out"; then
    echo "test: 177 service host $h_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$AL_DIR/$h_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$AL_DIR/$h_name.out"; then
    echo "test: 177 service host $h_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$AL_DIR/$h_name.out" >&2 || true
    exit 1
  fi
}

start_service
run_service_host partial
AL_SERVICE_TOKEN="$AL_TOKEN_VALUE"
stop_service

start_service
run_service_host full --full-redraw
stop_service

AL_DIR="$AL_DIR" AL_DIR_STEPS="$AL_DIR_STEPS" \
AL_TOKEN_VALUE="$AL_SERVICE_TOKEN" AL_SECRET="$AL_SECRET" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.AL_DIR
const stepsRoot = process.env.AL_DIR_STEPS
function fail(msg) { console.error('test: 177 ' + msg); process.exit(1) }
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
const PALETTES = {
  dark: {
    cursor: [ 220, 50, 47 ], dim: [ 88, 46, 51 ],
    oldActive: [ 110, 47, 51 ], oldDim: [ 33, 44, 53 ],
    oldBlue: [ 38, 139, 210 ],
  },
  light: {
    cursor: [ 220, 50, 47 ], dim: [ 240, 168, 155 ],
    oldActive: [ 237, 148, 137 ], oldDim: [ 248, 217, 200 ],
    oldBlue: [ 38, 139, 210 ],
  },
  'modern-dark': {
    cursor: [ 255, 166, 87 ], dim: [ 110, 77, 49 ],
    oldActive: [ 33, 38, 45 ], oldDim: [ 18, 23, 30 ],
    oldBlue: [ 88, 166, 255 ],
  },
  'modern-light': {
    cursor: [ 188, 76, 0 ], dim: [ 228, 183, 153 ],
    oldActive: [ 234, 238, 242 ], oldDim: [ 246, 248, 250 ],
    oldBlue: [ 9, 105, 218 ],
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
function checkServiceRun(name) {
  const { lines, steps } = parseSections(path.join(dir, name + '.out'))
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const vm = vp.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!vm) fail(name + ' missing viewport log')
  const scale = Number(vm[3]), cell = Number(vm[4]), lineH = Number(vm[5])
  const margin = 0 * scale
  const stepPalette = {
    3: 'dark', 4: 'light', 5: 'modern-dark', 6: 'modern-light',
    7: 'modern-light', 8: 'dark', 9: 'dark',
  }
  const panes = {}
  for (const line of lines) {
    if (line.startsWith('info service_pane ')) {
      const s = parseKv(line)
      if (s.pane) panes[s.pane] = s
    }
  }
  for (let stepNo = 3; stepNo <= 9; stepNo++) {
    const section = steps[stepNo]
    if (!section) fail(name + ' missing script step ' + stepNo)
    const palette = stepPalette[stepNo]
    const p = PALETTES[palette]
    const gutters = {}
    for (const line of section) {
      if (line.startsWith('info gutter surface=editable ')) {
        const g = parseKv(line)
        if (g.pane) gutters[g.pane] = g
      }
    }
    const ids = Object.keys(gutters)
    if (ids.length !== 2)
      fail(name + ' step ' + stepNo + ' expected 2 editable panes got ' +
           JSON.stringify(ids))
    const active = ids.filter(id => gutters[id].focused === '1')
    const inactive = ids.filter(id => gutters[id].focused === '0')
    if (active.length !== 1 || inactive.length !== 1)
      fail(name + ' step ' + stepNo + ' focus state wrong: active=' +
           JSON.stringify(active) + ' inactive=' + JSON.stringify(inactive))
    const im = readPPM(path.join(stepsRoot, name,
      'step-' + String(stepNo).padStart(2, '0') + '.ppm'))
    for (const id of ids) {
      const g = gutters[id]
      const pane = panes[id]
      if (!pane) fail(name + ' step ' + stepNo + ' missing service_pane ' + id)
      const top = Number(g.top)
      const gr = Number(g.gutter_right)
      const textX0 = Number(g.text_x0)
      const first = Number(g.first_line)
      const activeLine = Number(g.active_line)
      const row = activeLine - first
      const uy = top + (row + 1) * lineH - scale
      const paneX1 = Math.min(im.w, margin +
        Math.round((Number(pane.x) + Number(pane.cols)) * cell))
      const x0 = gr + 4
      const width = 80
      const x1 = Math.min(x0 + width, paneX1 - scale)
      const bandW = x1 - x0
      if (bandW < 40)
        fail(name + ' step ' + stepNo + ' pane ' + id + ' band clipped ' +
             bandW + ' x0=' + x0 + ' x1=' + x1)
      const focused = g.focused === '1'
      const want = focused ? p.cursor : p.dim
      const other = focused ? p.dim : p.cursor
      const got = count(im, want, x0, uy, x1, uy + scale)
      if (got !== bandW * scale)
        fail(name + ' step ' + stepNo + ' ' + palette + ' pane ' + id +
             (focused ? ' focused' : ' inactive') + ' underline pixels=' +
             got + ' want ' + bandW * scale + ' y=' + uy + ' x=' +
             x0 + '..' + x1 + ' color=' + want)
      if (count(im, other, x0, uy, x1, uy + scale) !== 0)
        fail(name + ' step ' + stepNo + ' ' + palette + ' pane ' + id +
             ' underline rendered opposite focus color')
      if (count(im, p.oldActive, x0, uy, x1, uy + scale) !== 0 ||
          count(im, p.oldDim, x0, uy, x1, uy + scale) !== 0)
        fail(name + ' step ' + stepNo + ' ' + palette + ' pane ' + id +
             ' underline rendered old active-line color')
      if (count(im, p.oldBlue, x0, uy, x1, uy + scale) !== 0)
        fail(name + ' step ' + stepNo + ' ' + palette + ' pane ' + id +
             ' underline rendered old blue cursor color')
      const boxX0 = textX0
      const boxY0 = top + row * lineH + scale
      const boxY1 = top + (row + 1) * lineH - scale
      const bar = count(im, p.cursor, boxX0, boxY0,
                        boxX0 + 2 * scale, boxY1)
      if (focused && bar <= 0)
        fail(name + ' step ' + stepNo + ' focused pane ' + id +
             ' cursor bar missing')
      if (!focused && bar !== 0)
        fail(name + ' step ' + stepNo + ' inactive pane ' + id +
             ' rendered cursor bar pixels=' + bar)
    }
    console.log('  active-line service ' + name + ' step ' + stepNo +
                ' palette=' + palette + ' focused/inactive underline PASS')
  }
}
checkServiceRun('partial')
checkServiceRun('full')
for (let stepNo = 1; stepNo <= 9; stepNo++) {
  const f = 'step-' + String(stepNo).padStart(2, '0') + '.ppm'
  const a = fs.readFileSync(path.join(stepsRoot, 'partial', f))
  const b = fs.readFileSync(path.join(stepsRoot, 'full', f))
  if (!a.equals(b))
    fail('partial/full redraw PPM mismatch at ' + f)
}
console.log('  active-line partial/full redraw PPM parity PASS')
const token = process.env.AL_TOKEN_VALUE || ''
const secret = process.env.AL_SECRET || ''
if (!token || !secret) fail('missing token/secret sentinel')
for (const name of [ 'partial', 'full' ]) {
  for (const ext of [ '.out', '.err' ]) {
    const text = fs.readFileSync(path.join(dir, name + ext), 'utf8')
    if (text.includes(token)) fail(name + ext + ' leaked service token')
    if (text.includes(secret)) {
      const lines = text.split('\n').filter(l => l.includes(secret))
      fail(name + ext + ' leaked secret sentinel: ' + lines.slice(0, 3))
    }
  }
}
const coreFiles = [ 'dark', 'light', 'modern-dark', 'modern-light' ]
for (const name of coreFiles) {
  for (const ext of [ '.out', '.err' ]) {
    const text = fs.readFileSync(path.join(dir, 'core', name + ext), 'utf8')
    if (text.includes(token)) fail('core/' + name + ext + ' leaked service token')
    if (text.includes(secret)) fail('core/' + name + ext + ' leaked secret sentinel')
  }
}
NODE

if grep -aFq "$AL_SERVICE_TOKEN" "$AL_DIR_STEPS"/partial/*.ppm \
     "$AL_DIR_STEPS"/full/*.ppm "$AL_DIR"/partial.ppm "$AL_DIR"/full.ppm \
     "$AL_DIR"/core/*.ppm 2>/dev/null; then
  echo "test: 177 service token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS 177 active-line underline cursor orange color (core+service, four palettes, focus/partial/full/token)"
