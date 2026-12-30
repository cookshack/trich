#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Native Trich-like editor line-number gutter: core and service editable panes.
GUTTER_DIR="$TMP/gutter"
mkdir -p "$GUTTER_DIR"
node - "$GUTTER_DIR/core.txt" "$GUTTER_DIR/many.txt" "$GUTTER_DIR/short.txt" <<'NODE'
const Fs = require('fs')
const [ coreFile, manyFile, shortFile ] = process.argv.slice(2)
const lines = []
for (let i = 1; i <= 40; i++) {
  if (i === 2) lines.push('')
  else if (i === 1) lines.push('one')
  else if (i === 3) lines.push('three')
  else lines.push('line ' + i)
}
Fs.writeFileSync(coreFile, lines.join('\n'))
const many = []
for (let i = 1; i <= 100; i++) many.push('row ' + i)
Fs.writeFileSync(manyFile, many.join('\n'))
Fs.writeFileSync(shortFile, 'one\ntwo\nthree')
NODE

run_gutter_core() {
  gname=$1
  gfile=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    "$gfile" --exit-after-ready --width 320 --height 200 --no-syntax \
    --ppm "$GUTTER_DIR/core-$gname.ppm" "$@" \
    >"$GUTTER_DIR/core-$gname.out" 2>"$GUTTER_DIR/core-$gname.err"
  grc=$?
  set -e
  if [ "$grc" -ne 0 ]; then
    echo "test: gutter core $gname exited $grc" >&2
    cat "$GUTTER_DIR/core-$gname.out" "$GUTTER_DIR/core-$gname.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$GUTTER_DIR/core-$gname.err" || {
    echo "test: gutter core $gname missing ready stage" >&2
    cat "$GUTTER_DIR/core-$gname.err" >&2 || true
    exit 1
  }
}

run_gutter_core dark "$GUTTER_DIR/core.txt" --theme dark
run_gutter_core light "$GUTTER_DIR/core.txt" --theme light
run_gutter_core scroll "$GUTTER_DIR/core.txt" --theme dark --send-key C-v
run_gutter_core many "$GUTTER_DIR/many.txt" --theme dark
run_gutter_core short "$GUTTER_DIR/short.txt" --theme dark

grep -q '^info gutter surface=core pane=- view=core.txt lines=40 number_width=2 gutter_cols=3 x0=0 gutter_right=29 text_x0=31 top=38 first_line=0 scroll_x=0 active_line=0 focused=1 blank_lines=empty bg=#15414b fg=#839496 border=#244d56 active_bg=#002b36 active_fg=#dc322f$' "$GUTTER_DIR/core-dark.out" || {
  echo "test: gutter core dark log mismatch" >&2
  grep '^info gutter' "$GUTTER_DIR/core-dark.out" >&2 || true
  exit 1
}
grep -q '^info gutter surface=core pane=- view=core.txt lines=40 number_width=2 gutter_cols=3 x0=0 gutter_right=29 text_x0=31 top=38 first_line=0 scroll_x=0 active_line=0 focused=1 blank_lines=empty bg=#eee8d5 fg=#657b83 border=#efe9d8 active_bg=#fdf6e3 active_fg=#dc322f$' "$GUTTER_DIR/core-light.out" || {
  echo "test: gutter core light log mismatch" >&2
  grep '^info gutter' "$GUTTER_DIR/core-light.out" >&2 || true
  exit 1
}
grep -q '^info gutter surface=core pane=- view=core.txt lines=40 number_width=2 gutter_cols=3 .* first_line=7 ' "$GUTTER_DIR/core-scroll.out" || {
  echo "test: gutter core scroll offset log missing first_line=8" >&2
  grep '^info gutter' "$GUTTER_DIR/core-scroll.out" >&2 || true
  exit 1
}
grep -q '^info gutter surface=core pane=- view=many.txt lines=100 number_width=3 gutter_cols=4 x0=0 gutter_right=39 text_x0=41 ' "$GUTTER_DIR/core-many.out" || {
  echo "test: gutter core 100-line digit width mismatch" >&2
  grep '^info gutter' "$GUTTER_DIR/core-many.out" >&2 || true
  exit 1
}
grep -q '^info gutter surface=core pane=- view=short.txt lines=3 number_width=2 gutter_cols=3 x0=0 gutter_right=29 text_x0=31 ' "$GUTTER_DIR/core-short.out" || {
  echo "test: gutter core short log mismatch" >&2
  grep '^info gutter' "$GUTTER_DIR/core-short.out" >&2 || true
  exit 1
}

PPM="$GUTTER_DIR/core-dark.ppm" OUT="$GUTTER_DIR/core-dark.out" MODE=dark node <<'NODE'
const Fs = require('fs')
const [ ppmFile, outFile, mode ] = [ process.env.PPM, process.env.OUT, process.env.MODE ]
function fail(m) { console.error('test: gutter core ' + mode + ' ' + m); process.exit(1) }
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
const out = Fs.readFileSync(outFile, 'utf8')
const gm = out.match(/^info gutter (.*)$/m)
const vm = out.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/m)
if (!gm || !vm) fail('missing gutter/viewport log')
const gf = {}
for (const part of gm[1].split(' ')) {
  const i = part.indexOf('=')
  if (i > 0) gf[part.slice(0, i)] = part.slice(i + 1)
}
const lineH = Number(vm[5])
const x0 = Number(gf.x0), gr = Number(gf.gutter_right), top = Number(gf.top)
const im = readPpm(ppmFile)
const dark = mode === 'dark'
const bg = dark ? [ 21, 65, 75 ] : [ 238, 232, 213 ]
const activeBg = dark ? [ 0, 43, 54 ] : [ 253, 246, 227 ]
const border = dark ? [ 36, 77, 86 ] : [ 239, 233, 216 ]
function rowMid(r) { return top + r * lineH + Math.floor(lineH / 2) }
if (!same(px(im, x0 + 1, rowMid(0)), activeBg))
  fail('focused active line gutter background wrong: ' + px(im, x0 + 1, rowMid(0)))
if (!same(px(im, x0 + 1, rowMid(1)), bg))
  fail('normal gutter background wrong: ' + px(im, x0 + 1, rowMid(1)))
if (!same(px(im, gr - 1, rowMid(1)), border))
  fail('gutter border color wrong: ' + px(im, gr - 1, rowMid(1)))
let blankInk = 0, nonblankInk = 0, activeRed = 0, normalFg = 0
for (let y = top + lineH; y < top + 2 * lineH; y++)
  for (let x = x0; x < gr - 1; x++)
    if (!same(px(im, x, y), bg)) blankInk++
for (let y = top + 2 * lineH; y < top + 3 * lineH; y++)
  for (let x = x0; x < gr - 1; x++) {
    const c = px(im, x, y)
    if (!same(c, bg)) nonblankInk++
    if (c[1] > c[0] + 20) normalFg++
  }
for (let y = top; y < top + lineH; y++)
  for (let x = x0; x < gr - 1; x++) {
    const c = px(im, x, y)
    if (c[0] > c[1] + 20) activeRed++
  }
if (blankInk !== 0) fail('blank line 2 rendered gutter ink pixels=' + blankInk)
if (nonblankInk <= 0) fail('nonblank line 3 missing gutter number ink')
if (activeRed <= 0) fail('focused active line number is not red nb3')
if (normalFg <= 0) fail('normal line number is not base0/base00 fg')
NODE

cat >"$GUTTER_DIR/core-probe.js" <<'NODE'
const Fs = require('fs')
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  tok()
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
const [ aFile, bFile, outFile, mode ] = process.argv.slice(2)
const out = Fs.readFileSync(outFile, 'utf8')
const gm = out.match(/^info gutter (.*)$/m)
const vm = out.match(/^info viewport cols=\d+ rows=\d+ scale=\d+ cell=[0-9.]+ line_h=(\d+)/m)
if (!gm || !vm) { console.error('test: gutter core scroll log missing'); process.exit(1) }
const gf = {}
for (const part of gm[1].split(' ')) {
  const i = part.indexOf('=')
  if (i > 0) gf[part.slice(0, i)] = part.slice(i + 1)
}
if (Number(gf.first_line) !== 7) {
  console.error('test: gutter core scroll first_line=' + gf.first_line + ' want 7')
  process.exit(1)
}
const lineH = Number(vm[1])
const a = readPpm(aFile), b = readPpm(bFile)
const x0 = Number(gf.x0), gr = Number(gf.gutter_right), top = Number(gf.top)
let diff = 0, ink = 0
const bg = [ 21, 65, 75 ]
for (let y = top; y < top + lineH; y++)
  for (let x = x0; x < gr - 1; x++) {
    const i = (y * a.w + x) * 3
    if (a.data[i] !== b.data[i] || a.data[i + 1] !== b.data[i + 1] ||
        a.data[i + 2] !== b.data[i + 2]) diff++
  }
for (let y = top; y < top + lineH; y++)
  for (let x = x0; x < gr - 1; x++) {
    const i = (y * b.w + x) * 3
    if (b.data[i] !== bg[0] || b.data[i + 1] !== bg[1] || b.data[i + 2] !== bg[2])
      ink++
  }
if (diff <= 0) { console.error('test: gutter core scroll PPM row 0 unchanged'); process.exit(1) }
if (ink <= 0) { console.error('test: gutter core scroll row 0 missing number ink'); process.exit(1) }
console.log('  gutter core ' + mode + ' scroll rows changed=' + diff + ' ink=' + ink)
NODE
node "$GUTTER_DIR/core-probe.js" "$GUTTER_DIR/core-dark.ppm" \
  "$GUTTER_DIR/core-scroll.ppm" "$GUTTER_DIR/core-scroll.out" dark
PPM="$GUTTER_DIR/core-short.ppm" OUT="$GUTTER_DIR/core-short.out" node <<'NODE'
const Fs = require('fs')
const [ ppmFile, outFile ] = [ process.env.PPM, process.env.OUT ]
function fail(m) { console.error('test: gutter core short ' + m); process.exit(1) }
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
const out = Fs.readFileSync(outFile, 'utf8')
const gm = out.match(/^info gutter (.*)$/m)
const vm = out.match(/^info viewport cols=\d+ rows=(\d+) scale=\d+ cell=[0-9.]+ line_h=(\d+)/m)
if (!gm || !vm) fail('missing gutter/viewport log')
const gf = {}
for (const part of gm[1].split(' ')) {
  const i = part.indexOf('=')
  if (i > 0) gf[part.slice(0, i)] = part.slice(i + 1)
}
const lineH = Number(vm[2]), rows = Number(vm[1])
if (rows <= 3) fail('viewport too short rows=' + rows)
const x0 = Number(gf.x0), gr = Number(gf.gutter_right), top = Number(gf.top)
const im = readPpm(ppmFile)
const bg = [ 21, 65, 75 ], background = [ 0, 43, 54 ], border = [ 36, 77, 86 ]
function rowMid(r) { return top + r * lineH + Math.floor(lineH / 2) }
if (!same(px(im, x0 + 1, rowMid(0)), background))
  fail('focused active line gutter background wrong')
if (!same(px(im, x0 + 1, rowMid(1)), bg) || !same(px(im, x0 + 1, rowMid(2)), bg))
  fail('content rows 2-3 gutter background wrong')
if (!same(px(im, x0 + 1, rowMid(3)), background))
  fail('gutter background continued past content: ' + px(im, x0 + 1, rowMid(3)))
if (!same(px(im, gr - 1, rowMid(1)), border))
  fail('gutter border missing beside content')
if (!same(px(im, gr - 1, rowMid(3)), background))
  fail('gutter border continued past content: ' + px(im, gr - 1, rowMid(3)))
NODE
for gutter_core_ppm in core-dark core-light core-scroll core-many core-short; do
  check_ppm_ink "$GUTTER_DIR/$gutter_core_ppm.ppm" 320 200 100
done
echo "test: PASS native core line-number gutter dark/light/blank/digits/scroll/PPM"

# Service editable pane gutter, dim/light palette, vertical scroll, gutter click
# no-op, text click mapping (legacy and windowed), and no gutter on Dir/Code.
GS_DIR="$TMP/gutter-svc"
GS_RUNTIME="$GS_DIR/runtime"
GS_WORK="$GS_DIR/work"
GS_SOCK="$GS_RUNTIME/context.sock"
GS_TOKEN="$GS_RUNTIME/token"
mkdir -p "$GS_RUNTIME" "$GS_WORK"
chmod 700 "$GS_RUNTIME"
node - "$GS_WORK/notes.txt" "$GS_WORK/short.txt" <<'NODE'
const Fs = require('fs')
const lines = []
for (let i = 1; i <= 105; i++) {
  if (i === 2) lines.push('')
  else if (i === 1) lines.push('first')
  else if (i === 3) lines.push('third')
  else lines.push('line ' + i)
}
Fs.writeFileSync(process.argv[2], lines.join('\n'))
Fs.writeFileSync(process.argv[3], 'one\ntwo\nthree')
NODE
"$GO_WRAPPER" --service socket --runtime-dir "$GS_RUNTIME" --work "$GS_WORK" \
  --context-id ctx-host-gutter --role command --subscribe-queue 8 \
  --response-queue 128 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$GS_DIR/svc.out" 2>"$GS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$GS_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: gutter service exited early" >&2
    cat "$GS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$GS_SOCK" ] || {
  echo "test: gutter service socket did not appear" >&2
  cat "$GS_DIR/svc.err" >&2 || true
  exit 1
}

cat >"$GS_DIR/script.txt" <<'EOF'
open-file notes.txt 1 1
click-gutter active 0
click active 2 2
scroll 5
theme light
open-dir .
focus ses_main
theme dark
open-file short.txt 1 1
EOF

for gmode in legacy windowed; do
  gextra=""
  [ "$gmode" = windowed ] && gextra="--windowed-view"
  mkdir -p "$GS_DIR/steps-$gmode"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$GS_SOCK" --token-file "$GS_TOKEN" --role edit \
    --exit-after-ready --script "$GS_DIR/script.txt" \
    --ppm-step-dir "$GS_DIR/steps-$gmode" --ppm "$GS_DIR/$gmode.ppm" \
    --width 800 --height 400 $gextra \
    >"$GS_DIR/$gmode.out" 2>"$GS_DIR/$gmode.err"
  grc=$?
  set -e
  if [ "$grc" -ne 0 ]; then
    echo "test: gutter service $gmode host exited $grc" >&2
    cat "$GS_DIR/$gmode.out" "$GS_DIR/$gmode.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$GS_DIR/$gmode.err" || {
    echo "test: gutter service $gmode missing ready stage" >&2
    cat "$GS_DIR/$gmode.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$GS_DIR/$gmode.out"; then
    echo "test: gutter service $gmode rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$GS_DIR/$gmode.out" >&2 || true
    exit 1
  fi
done

for gmode in legacy windowed; do
  GS_OUT="$GS_DIR/$gmode.out" GS_MODE="$gmode" node <<'NODE'
const Fs = require('fs')
const outFile = process.env.GS_OUT
const mode = process.env.GS_MODE
function fail(m) { console.error('test: gutter service ' + mode + ' ' + m); process.exit(1) }
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: pending }
      pending = []
    }
  }
  else pending.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
const g1 = step(1).logs.filter(l => l.startsWith('info gutter '))
if (!g1.some(l => /surface=editable pane=pane-[0-9]+ view=view-\d+ lines=105 number_width=3 gutter_cols=4 /
    .test(l) && /bg=#15414b fg=#839496 border=#244d56 active_bg=#002b36 active_fg=#dc322f$/.test(l)))
  fail('step 1 dark editable gutter log mismatch: ' + JSON.stringify(g1))
if (!g1.some(l => / top=\d+ first_line=0 scroll_x=0 active_line=0 focused=1 blank_lines=empty /.test(l)))
  fail('step 1 gutter geometry/active-line log mismatch: ' + JSON.stringify(g1))
const g2 = step(2).logs
if (!g2.some(l => /^info gutter_click surface=editable pane=pane-[0-9]+ line=0 col=none action=none set_point=0$/.test(l)))
  fail('step 2 gutter click no-op log missing: ' + JSON.stringify(g2.filter(l => /gutter_click/.test(l))))
if (g2.some(l => /window_event type=apply .*set-point/.test(l)))
  fail('step 2 gutter click sent set-point')
const g3 = step(3).logs
if (!g3.some(l => /window_event type=apply .*event=\["command","set-point","9"\]/.test(l)))
  fail('step 3 text click did not send set-point 9: ' + JSON.stringify(g3.filter(l => /window_event/.test(l))))
if (mode === 'windowed' &&
    !g3.some(l => /^info windowed_click view=view-\d+ line=2 col=2 offset=9 ok=1$/.test(l)))
  fail('step 3 windowed click mapping mismatch: ' + JSON.stringify(g3.filter(l => /windowed_click/.test(l))))
const g4 = step(4).logs.filter(l => l.startsWith('info gutter '))
if (!g4.some(l => /surface=editable .* first_line=5 scroll_x=0 active_line=2 focused=1 /.test(l)))
  fail('step 4 vertical scroll gutter first_line=5 active_line=2 missing: ' + JSON.stringify(g4))
const g5 = step(5).logs.filter(l => l.startsWith('info gutter '))
if (!g5.some(l => /surface=editable .*bg=#eee8d5 fg=#657b83 border=#efe9d8 active_bg=#fdf6e3 active_fg=#dc322f$/.test(l)))
  fail('step 5 light editable gutter palette mismatch: ' + JSON.stringify(g5))
if (step(6).logs.some(l => l.startsWith('info gutter ')))
  fail('step 6 Dir pane unexpectedly rendered a line-number gutter')
if (step(7).logs.some(l => l.startsWith('info gutter ')))
  fail('step 7 Code pane unexpectedly rendered a line-number gutter')
const g9 = step(9).logs.filter(l => l.startsWith('info gutter '))
if (!g9.some(l => /surface=editable pane=pane-[0-9]+ view=view-\d+ lines=3 number_width=2 gutter_cols=3 /.test(l)))
  fail('step 9 short editable gutter log mismatch: ' + JSON.stringify(g9))
NODE
done

GS_DIR="$GS_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.GS_DIR
function fail(m) { console.error('test: gutter service PPM ' + m); process.exit(1) }
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
const out = Fs.readFileSync(Path.join(dir, 'legacy.out'), 'utf8')
const vm = out.match(/^info viewport cols=\d+ rows=\d+ scale=\d+ cell=[0-9.]+ line_h=(\d+)/m)
if (!vm) fail('missing viewport line_h')
const lineH = Number(vm[1])
const stepLogs = {}
let pending = []
for (const line of out.split('\n')) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      stepLogs[Number(m[1])] = pending
      pending = []
    }
  }
  else pending.push(line)
}
function gutterFields(step) {
  const lines = stepLogs[step] || []
  for (const line of lines) {
    if (!line.startsWith('info gutter surface=editable '))
      continue
    const f = {}
    for (const part of line.slice('info gutter '.length).split(' ')) {
      const i = part.indexOf('=')
      if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
    }
    return f
  }
  return null
}
function checkStep(step, bgName, bg, activeBg, border, expectBlank) {
  const ppmFile = Path.join(dir, 'steps-legacy', 'step-0' + step + '.ppm')
  const gf = gutterFields(step)
  if (!gf || gf.bg !== bgName) fail('step ' + step + ' gutter log missing')
  const x0 = Number(gf.x0), gr = Number(gf.gutter_right), top = Number(gf.top)
  const im = readPpm(ppmFile)
  function mid(r) { return top + r * lineH + Math.floor(lineH / 2) }
  const y0 = Number(gf.first_line) === 0
  if (y0 && !same(px(im, x0 + 1, mid(0)), activeBg))
    fail('step ' + step + ' active gutter background wrong: ' + px(im, x0 + 1, mid(0)))
  if (!same(px(im, x0 + 1, mid(y0 ? 1 : 0)), bg))
    fail('step ' + step + ' gutter background wrong: ' + px(im, x0 + 1, mid(y0 ? 1 : 0)))
  if (!same(px(im, gr - 1, mid(y0 ? 1 : 0)), border))
    fail('step ' + step + ' gutter border wrong: ' + px(im, gr - 1, mid(y0 ? 1 : 0)))
  if (expectBlank) {
    let blankInk = 0, nonblankInk = 0
    for (let y = top + lineH; y < top + 2 * lineH; y++)
      for (let x = x0; x < gr - 1; x++)
        if (!same(px(im, x, y), bg)) blankInk++
    for (let y = top + 2 * lineH; y < top + 3 * lineH; y++)
      for (let x = x0; x < gr - 1; x++)
        if (!same(px(im, x, y), bg)) nonblankInk++
    if (blankInk !== 0) fail('step ' + step + ' blank line gutter ink=' + blankInk)
    if (nonblankInk <= 0) fail('step ' + step + ' nonblank line gutter ink missing')
  }
  let red = 0
  for (let y = top; y < top + lineH; y++)
    for (let x = x0; x < gr - 1; x++) {
      const c = px(im, x, y)
      if (c[0] > c[1] + 20) red++
    }
  if (y0 && red <= 0) fail('step ' + step + ' active line number not red')
  return { x0, gr, top }
}
const darkGeom = checkStep(1, '#15414b', [ 21, 65, 75 ], [ 0, 43, 54 ],
                           [ 36, 77, 86 ], true)
checkStep(4, '#15414b', [ 21, 65, 75 ], [ 0, 43, 54 ],
          [ 36, 77, 86 ], false)
checkStep(5, '#eee8d5', [ 238, 232, 213 ], [ 253, 246, 227 ],
          [ 239, 233, 216 ], false)
// Vertical scroll changed the rendered gutter numbers on row 0.
const p1 = readPpm(Path.join(dir, 'steps-legacy', 'step-01.ppm'))
const p4 = readPpm(Path.join(dir, 'steps-legacy', 'step-04.ppm'))
let diff = 0
for (let y = darkGeom.top; y < darkGeom.top + lineH; y++)
  for (let x = darkGeom.x0; x < darkGeom.gr - 1; x++) {
    const i = (y * p1.w + x) * 3
    if (p1.data[i] !== p4.data[i] || p1.data[i + 1] !== p4.data[i + 1] ||
        p1.data[i + 2] !== p4.data[i + 2]) diff++
  }
if (diff <= 0) fail('vertical scroll did not change gutter numbers')
console.log('  gutter service dark/light/blank/scroll/click PPM PASS')
NODE

GS_DIR="$GS_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.GS_DIR
function fail(m) { console.error('test: gutter service short ' + m); process.exit(1) }
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
for (const mode of [ 'legacy', 'windowed' ]) {
  const out = Fs.readFileSync(Path.join(dir, mode + '.out'), 'utf8')
  const vm = out.match(/^info viewport cols=\d+ rows=(\d+) scale=\d+ cell=[0-9.]+ line_h=(\d+)/m)
  if (!vm) fail(mode + ' missing viewport line_h')
  const lineH = Number(vm[2]), rows = Number(vm[1])
  if (rows <= 3) fail(mode + ' viewport too short rows=' + rows)
  const stepLogs = {}
  let pending = []
  for (const line of out.split('\n')) {
    if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        stepLogs[Number(m[1])] = pending
        pending = []
      }
    }
    else pending.push(line)
  }
  const gl = (stepLogs[9] || []).find(l => l.startsWith('info gutter surface=editable '))
  if (!gl) fail(mode + ' missing step 9 gutter log')
  const gf = {}
  for (const part of gl.slice('info gutter '.length).split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) gf[part.slice(0, i)] = part.slice(i + 1)
  }
  if (gf.lines !== '3' || gf.gutter_cols !== '3') fail(mode + ' short gutter log mismatch ' + gl)
  const im = readPpm(Path.join(dir, 'steps-' + mode, 'step-09.ppm'))
  const x0 = Number(gf.x0), gr = Number(gf.gutter_right), top = Number(gf.top)
  const bg = [ 21, 65, 75 ], background = [ 0, 43, 54 ], border = [ 36, 77, 86 ]
  function mid(r) { return top + r * lineH + Math.floor(lineH / 2) }
  if (!same(px(im, x0 + 1, mid(0)), background))
    fail(mode + ' active line gutter background wrong')
  if (!same(px(im, x0 + 1, mid(1)), bg) || !same(px(im, x0 + 1, mid(2)), bg))
    fail(mode + ' content rows gutter background wrong')
  if (!same(px(im, x0 + 1, mid(3)), background))
    fail(mode + ' gutter background continued past content: ' + px(im, x0 + 1, mid(3)))
  if (!same(px(im, gr - 1, mid(1)), border))
    fail(mode + ' gutter border missing beside content')
  if (!same(px(im, gr - 1, mid(3)), background))
    fail(mode + ' gutter border continued past content: ' + px(im, gr - 1, mid(3)))
}
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
for gutter_svc_ppm in steps-legacy/step-01 steps-legacy/step-04 steps-legacy/step-05 \
                       steps-legacy/step-09 steps-windowed/step-01 \
                       steps-windowed/step-05 steps-windowed/step-09; do
  check_ppm_ink "$GS_DIR/$gutter_svc_ppm.ppm" 800 400 100
done
echo "test: PASS native service editable line-number gutter legacy/windowed/dark/light/scroll/click/Dir-Code/PPM"

