#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 214. Bred `.paneWW` parity: every interior pane boundary draws a thin
# `pane_divider` line (Bred --clr-text-light = text_dim) whenever there is a
# neighboring pane to the right/below, in vertical/horizontal splits,
# focused/unfocused, and under overlays; the focused pane keeps only its top
# bar (no blue left outline); outer right/bottom edges (including the unused
# bottom row and Assist sidebar boundary) stay clear. Covered
# across dark/light/modern-dark/modern-light plus Assist.

M214_DIR="$TMP/pane-divider-always"
M214_WORK="$M214_DIR/work"
M214_STEPS="$M214_DIR/steps"
mkdir -p "$M214_WORK" "$M214_STEPS"
printf 'alpha one\nalpha two\n' >"$M214_WORK/alpha.txt"
printf 'beta one\nbeta two\n' >"$M214_WORK/beta.txt"

start_214_service() {
  tag=$1
  M214_RT="$M214_DIR/rt-$tag"
  M214_SOCK="$M214_RT/context.sock"
  M214_TOKEN="$M214_RT/token"
  mkdir -p "$M214_RT"
  chmod 700 "$M214_RT"
  "$GO_WRAPPER" --service socket --runtime-dir "$M214_RT" --work "$M214_WORK" \
    --context-id "ctx-host-214-$tag" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$M214_DIR/svc-$tag.out" 2>"$M214_DIR/svc-$tag.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$M214_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 214 service $tag exited early" >&2
      cat "$M214_DIR/svc-$tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M214_SOCK" ] || {
    echo "test: 214 service socket missing ($tag)" >&2
    cat "$M214_DIR/svc-$tag.err" >&2 || true
    exit 1
  }
}

stop_214_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_214_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$M214_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$M214_SOCK" --token-file "$M214_TOKEN" --role edit \
    --work "$M214_WORK" --exit-after-ready --script "$script" \
    --ppm-step-dir "$M214_STEPS/$name" --ppm "$M214_DIR/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$M214_DIR/$name.out" 2>"$M214_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 214 host $name exited $rc" >&2
    cat "$M214_DIR/$name.out" "$M214_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M214_DIR/$name.err" || {
    echo "test: 214 host $name missing ready stage" >&2
    cat "$M214_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M214_DIR/$name.out"; then
    echo "test: 214 host $name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$M214_DIR/$name.out" >&2 || true
    exit 1
  fi
}

cat >"$M214_DIR/single.txt" <<'SCRIPT'
open-file alpha.txt 1 1
SCRIPT
cat >"$M214_DIR/vertical.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
key A-x
key Escape
focus view-0
SCRIPT
cat >"$M214_DIR/horizontal.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split horizontal
focus view-0
SCRIPT
cat >"$M214_DIR/assist.txt" <<'SCRIPT'
assist on
open-dir .
assist geometry
SCRIPT

for theme in dark light modern-dark modern-light; do
  for layout in single vertical horizontal; do
    tag="$theme-$layout"
    start_214_service "$tag"
    run_214_host "$tag" "$M214_DIR/$layout.txt" --theme "$theme"
    stop_214_service
  done
done
start_214_service dark-assist
run_214_host dark-assist "$M214_DIR/assist.txt" --theme dark
stop_214_service

M214_DIR="$M214_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M214_DIR
const palettes = {
  dark: { divider: [ 0x83, 0x94, 0x96 ], focus: [ 0x26, 0x8b, 0xd2 ], bg: [ 0, 43, 54 ] },
  light: { divider: [ 0x65, 0x7b, 0x83 ], focus: [ 0x26, 0x8b, 0xd2 ], bg: [ 253, 246, 227 ] },
  'modern-dark': { divider: [ 0x8b, 0x94, 0x9e ], focus: [ 0x58, 0xa6, 0xff ], bg: [ 13, 17, 23 ] },
  'modern-light': { divider: [ 0x57, 0x60, 0x6a ], focus: [ 0x09, 0x69, 0xda ], bg: [ 255, 255, 255 ] },
}
function fail(m) { console.error('test: 214 ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (p < b.length && b[p] <= 32) p++
    const s = p
    while (p < b.length && b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad ppm ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function expectPx(im, x, y, color, label) {
  if (x < 0 || y < 0 || x >= im.w || y >= im.h)
    fail(label + ' out of bounds ' + x + ',' + y)
  const got = px(im, x, y)
  if (!eq(got, color))
    fail(label + ' at ' + x + ',' + y + ' want ' + color + ' got ' + got)
}
function expectNotPx(im, x, y, color, label) {
  if (x < 0 || y < 0 || x >= im.w || y >= im.h)
    fail(label + ' out of bounds ' + x + ',' + y)
  const got = px(im, x, y)
  if (eq(got, color))
    fail(label + ' at ' + x + ',' + y + ' unexpectedly drew ' + color)
}
function parseSteps(name) {
  const lines = Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8').split('\n')
  const steps = []
  let pending = { panes: [] }
  let lastPanes = []
  let vp = null
  for (const l of lines) {
    const vm = l.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
    if (vm)
      vp = { scale: Number(vm[1]), cell: Number(vm[2]), lineH: Number(vm[3]),
             top: Number(vm[4]), status: Number(vm[5]) }
    else if (l.startsWith('info service_pane '))
      pending.panes.push(l)
    else if (l.startsWith('info script_step ')) {
      const m = l.match(/index=(\d+)/)
      if (m) {
        if (pending.panes.length)
          lastPanes = pending.panes
        steps[Number(m[1])] = { line: l, panes: lastPanes }
        pending = { panes: [] }
      }
    }
  }
  if (!vp) fail(name + ' missing viewport')
  return { vp, steps }
}
function paneRects(step, vp, name, label) {
  const byId = new Map()
  for (const l of step.panes) {
    const m = l.match(/ pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) .* active=(\d+)$/)
    if (!m) fail(name + ' ' + label + ' bad pane log: ' + l)
    const p = { id: m[1], x: Number(m[2]), y: Number(m[3]),
                cols: Number(m[4]), rows: Number(m[5]), active: m[6] === '1' }
    const margin = 8 * vp.scale
    p.x0 = margin + Math.round(p.x * vp.cell)
    p.x1 = margin + Math.round((p.x + p.cols) * vp.cell)
    p.y0 = vp.top + p.y * vp.lineH
    p.y1 = Math.min(vp.status, vp.top + (p.y + p.rows) * vp.lineH)
    if (p.x1 > 800) p.x1 = 800
    byId.set(p.id, p)
  }
  const out = [ ...byId.values() ]
  if (!out.length) fail(name + ' ' + label + ' missing panes')
  if (out.filter(p => p.active).length !== 1)
    fail(name + ' ' + label + ' expected one active pane: ' + JSON.stringify(out))
  return out
}
function checkLines(im, pane, panes, vp, palette, label) {
  const color = palette.divider
  const s = vp.scale
  const focusTopH = Math.max(1, Math.round(16 * 0.2 * s))
  const hasRight = panes.some(q => q.id !== pane.id &&
    q.x === pane.x + pane.cols &&
    q.y < pane.y + pane.rows && pane.y < q.y + q.rows)
  const hasBottom = panes.some(q => q.id !== pane.id &&
    q.y === pane.y + pane.rows &&
    q.x < pane.x + pane.cols && pane.x < q.x + q.cols)
  const rx = pane.x1 - s
  const by = pane.y1 - s
  const yStart = pane.active ? pane.y0 + focusTopH : pane.y0
  if (hasRight) {
    for (let y = yStart; y < pane.y1; y++)
      expectPx(im, rx + Math.floor(s / 2), y, color, label + ' right line')
  } else {
    expectNotPx(im, rx + Math.floor(s / 2), Math.floor((yStart + pane.y1) / 2),
                color, label + ' no outer right line')
  }
  const xStart = pane.active ? pane.x0 + s : pane.x0
  if (hasBottom) {
    for (let x = xStart; x < pane.x1; x++)
      expectPx(im, x, by + Math.floor(s / 2), color, label + ' bottom line')
  } else {
    expectNotPx(im, Math.floor((xStart + pane.x1) / 2), by + Math.floor(s / 2),
                color, label + ' no outer bottom line')
  }
  // Focused pane keeps its top bar only: no blue left edge below the bar.
  if (pane.active) {
    expectPx(im, pane.x0, pane.y0, palette.focus, label + ' focus top')
    expectNotPx(im, pane.x0, pane.y0 + focusTopH + 5, palette.focus,
                label + ' no focus left line')
  }
}
function checkEchoLine(im, vp, palette, label) {
  const s = vp.scale
  const y = vp.top - 1 - Math.floor(s / 2)
  let n = 0
  for (let x = 0; x < im.w; x++)
    if (eq(px(im, x, y), palette.divider)) n++
  if (n < Math.floor(im.w / 2))
    fail(label + ' echo-area bottom divider line missing: ' + n + '/' + im.w)
}
for (const theme of Object.keys(palettes)) {
  const palette = palettes[theme]
  const color = palette.divider
  for (const layout of [ 'single', 'vertical', 'horizontal' ]) {
    const name = theme + '-' + layout
    const { vp, steps } = parseSteps(name)
    const files = Fs.readdirSync(Path.join(dir, 'steps', name))
      .filter(f => /^step-\d+\.ppm$/.test(f)).sort()
      .map(f => ({ n: Number(f.match(/(\d+)/)[1]), im: readPPM(Path.join(dir, 'steps', name, f)) }))
    if (!files.length) fail(name + ' missing step ppm')
    let stepIndex = 0
    for (const f of files) {
      const st = steps[f.n]
      if (!st) continue
      const stepNo = stepIndex + 1
      stepIndex++
      const panes = paneRects(st, vp, name, 'step ' + stepNo)
      const want = layout === 'single' || stepNo === 1 ? 1 : 2
      if (panes.length !== want)
        fail(name + ' step ' + stepNo + ' expected ' + want + ' panes: ' + JSON.stringify(panes))
      checkEchoLine(f.im, vp, palette, name + ' step ' + stepNo)
      for (const p of panes)
        checkLines(f.im, p, panes, vp, palette, name + ' step ' + stepNo + ' ' + p.id)
      if (layout === 'vertical' && stepNo === 2) {
        // The focused right pane keeps only the neutral divider line along
        // the left pane's right edge (at the split boundary); there is no
        // blue left focus border beside it.
        const left = panes.find(p => !p.active)
        const right = panes.find(p => p.active)
        if (!left || !right || left.x1 !== right.x0)
          fail(name + ' vertical boundary geometry')
        expectPx(f.im, left.x1 - 1, left.y0 + 50, color,
                 name + ' vertical boundary neutral line')
      }
    }
    if (stepIndex < 1)
      fail(name + ' no script steps checked')
    if (layout === 'single' && stepIndex !== 1)
      fail(name + ' single expected 1 step, got ' + stepIndex)
    if (layout === 'vertical' && stepIndex !== 5)
      fail(name + ' vertical expected 5 steps, got ' + stepIndex)
    if (layout === 'horizontal' && stepIndex !== 3)
      fail(name + ' horizontal expected 3 steps, got ' + stepIndex)
  }
}
{
  const name = 'dark-assist'
  const out = Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8')
  if (!/^info host_assist .* visible=1 /m.test(out))
    fail(name + ' assist sidebar not visible')
  const { vp, steps } = parseSteps(name)
  const stepNos = Object.keys(steps).map(Number).sort((a, b) => a - b)
  if (!stepNos.length) fail(name + ' missing steps')
  const last = steps[stepNos[stepNos.length - 1]]
  const panes = paneRects(last, vp, name, 'last')
  if (panes.length !== 1) fail(name + ' expected one pane')
  const files = Fs.readdirSync(Path.join(dir, 'steps', name))
    .filter(f => /^step-\d+\.ppm$/.test(f)).sort()
  const im = readPPM(Path.join(dir, 'steps', name, files[files.length - 1]))
  checkEchoLine(im, vp, palettes.dark, name)
  checkLines(im, panes[0], panes, vp, palettes.dark, name)
  const sumLine = out.split('\n').filter(l => l.startsWith('info host_assist_geometry_summary ')).pop() || ''
  const sm = sumLine.match(/inner_x0=(\d+) inner_x1=(\d+) .* bottom_y=(\d+)/)
  if (!sm) fail(name + ' missing assist geometry summary')
  const ix0 = Number(sm[1]), ix1 = Number(sm[2]), fy = Number(sm[3])
  let rule = 0
  for (let x = ix0; x < ix1; x++)
    if (eq(px(im, x, fy), palettes.dark.divider)) rule++
  if (rule !== 0)
    fail(name + ' stray Assist footer divider line pixels=' + rule)
}
console.log('  pane divider interior separators vertical/horizontal/focus/overlay/assist dark/light/modern PASS')
NODE

echo "test: PASS 214 Bred pane interior separators (single/vertical/horizontal, focus/overlay/assist, 4 palettes; no outer bottom/Assist line)"
