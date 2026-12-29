#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 232. Bred ext/outline native Outline slice: mode detection (Emacs modeline
# -*- outline -*- and native .outline extension), heading line decorators by
# star level (Bred palette parity incl. the 5-star no-decorator gap and bare
# 6+ star runs), `outline mode` per-buffer override, and mode metadata across
# modeline/describe/Buffers/Assist in core + service legacy/windowed.
OL_DIR="$TMP/outline"
OL_WORK="$OL_DIR/work"
mkdir -p "$OL_WORK"

cat >"$OL_WORK/outline.outline" <<'EOF'
* One
body one
** Two
body two
*** Three
body three
**** Four
body four
***** Five
body five
****** Six
body six
******
body bare
*A not heading
 ** Two leading
EOF
{
  printf '# -*- outline -*-\n'
  cat "$OL_WORK/outline.outline"
} >"$OL_WORK/modeline.txt"
cp "$OL_WORK/outline.outline" "$OL_WORK/plain.txt"
printf 'other\nbody\n' >"$OL_WORK/other.txt"

run_ol_core() {
  ol_name=$1
  ol_file=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --exit-after-ready --width 800 --height 400 \
    --ppm "$OL_DIR/$ol_name.ppm" "$@" "$OL_WORK/$ol_file" \
    >"$OL_DIR/$ol_name.out" 2>"$OL_DIR/$ol_name.err"
  ol_rc=$?
  set -e
  if [ "$ol_rc" -ne 0 ]; then
    echo "test: outline core $ol_name exited $ol_rc" >&2
    cat "$OL_DIR/$ol_name.out" "$OL_DIR/$ol_name.err" >&2 || true
    exit 1
  fi
  require_stage "$OL_DIR/$ol_name.err" ready
  if grep -q '^info warning=frame_wait_timeout' "$OL_DIR/$ol_name.out"; then
    echo "test: outline core $ol_name frame wait timeout" >&2
    exit 1
  fi
}

run_ol_core outline-dark outline.outline --theme dark
run_ol_core outline-light outline.outline --theme light
run_ol_core outline-nosyntax outline.outline --theme dark --no-syntax
run_ol_core modeline-txt modeline.txt --theme dark
run_ol_core plain-txt plain.txt --theme dark
run_ol_core outline-narrow outline.outline --theme dark --width 360 --height 240

printf 'command run outline mode\n' >"$OL_DIR/core-override.txt"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --theme dark --exit-after-ready --width 800 --height 400 \
  --script "$OL_DIR/core-override.txt" --ppm "$OL_DIR/core-override.ppm" \
  "$OL_WORK/plain.txt" >"$OL_DIR/core-override.out" 2>"$OL_DIR/core-override.err"
ol_rc=$?
set -e
if [ "$ol_rc" -ne 0 ]; then
  echo "test: outline core override exited $ol_rc" >&2
  cat "$OL_DIR/core-override.out" "$OL_DIR/core-override.err" >&2 || true
  exit 1
fi
require_stage "$OL_DIR/core-override.err" ready
grep -q '^info outline_command action=set scope=buffer enabled=1 ok=1 source=' \
  "$OL_DIR/core-override.out" || {
  echo "test: outline core override command log missing" >&2
  exit 1
}
grep -q '^info host_modeline surface=core .* mode_key=outline mode_name=Outline lang=outline icon=letter-o icon_kind=badge ' \
  "$OL_DIR/core-override.out" || {
  echo "test: outline core override modeline metadata missing" >&2
  grep '^info host_modeline ' "$OL_DIR/core-override.out" >&2 || true
  exit 1
}

check_ppm_ink "$OL_DIR/outline-dark.ppm" 800 400 100
check_ppm_ink "$OL_DIR/outline-light.ppm" 800 400 100
check_ppm_ink "$OL_DIR/modeline-txt.ppm" 800 400 100
check_ppm_ink "$OL_DIR/plain-txt.ppm" 800 400 100
check_ppm_ink "$OL_DIR/outline-narrow.ppm" 360 240 100
if cmp -s "$OL_DIR/outline-dark.ppm" "$OL_DIR/outline-light.ppm"; then
  echo "test: outline dark/light PPMs unexpectedly identical" >&2
  exit 1
fi
if cmp -s "$OL_DIR/outline-dark.ppm" "$OL_DIR/plain-txt.ppm"; then
  echo "test: outline vs plain PPM unexpectedly identical" >&2
  exit 1
fi
if ! cmp -s "$OL_DIR/outline-dark.ppm" "$OL_DIR/outline-nosyntax.ppm"; then
  echo "test: outline decorator pixels changed under --no-syntax" >&2
  exit 1
fi

grep -q '^info host_modeline surface=core .* mode_key=outline mode_name=Outline lang=outline icon=letter-o icon_kind=badge ' \
  "$OL_DIR/outline-dark.out" || {
  echo "test: outline core modeline metadata missing" >&2
  grep '^info host_modeline ' "$OL_DIR/outline-dark.out" >&2 || true
  exit 1
}
grep -q '^info host_modeline surface=core .* mode_key=outline mode_name=Outline lang=outline icon=letter-o icon_kind=badge ' \
  "$OL_DIR/modeline-txt.out" || {
  echo "test: outline modeline detection metadata missing" >&2
  grep '^info host_modeline ' "$OL_DIR/modeline-txt.out" >&2 || true
  exit 1
}
grep -q '^info host_modeline surface=core .* mode_key=text mode_name=Text lang=plain icon=text icon_kind=text ' \
  "$OL_DIR/plain-txt.out" || {
  echo "test: plain .txt unexpectedly detected as outline" >&2
  grep '^info host_modeline ' "$OL_DIR/plain-txt.out" >&2 || true
  exit 1
}

OL_DIR="$OL_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.OL_DIR
function fail(m) { console.error('test: outline core ' + m); process.exit(1) }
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
function parseGutter(out) {
  const m = out.match(/^info gutter surface=core .*$/m)
  if (!m) fail('missing core gutter log')
  const f = {}
  for (const part of m[0].split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
  }
  return f
}
function parseViewport(out) {
  const m = out.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/m)
  if (!m) fail('missing viewport log')
  return { lineH: Number(m[5]) }
}
const DARK_BG = [ 0, 43, 54 ]
const LIGHT_BG = [ 253, 246, 227 ]
const COLORS = {
  defaultDark: [ 0x93, 0xa1, 0xa1 ],
  defaultLight: [ 0x58, 0x6e, 0x75 ],
  violet: [ 0x6c, 0x71, 0xc4 ],   // syntax3 -> *
  cyan: [ 0x2a, 0xa1, 0x98 ],     // syntax1 -> **
  green: [ 0x85, 0x99, 0x00 ],    // syntax0 -> ***
  yellow: [ 0xb5, 0x89, 0x00 ],   // syntax4 -> ****
  orange: [ 0xcb, 0x4b, 0x16 ]    // syntax5 -> ******+
}
function distSeg(p, a, b) {
  const ab = [ b[0] - a[0], b[1] - a[1], b[2] - a[2] ]
  const ap = [ p[0] - a[0], p[1] - a[1], p[2] - a[2] ]
  const denom = ab[0] * ab[0] + ab[1] * ab[1] + ab[2] * ab[2]
  let t = denom > 0 ? (ap[0] * ab[0] + ap[1] * ab[1] + ap[2] * ab[2]) / denom : 0
  t = Math.max(0, Math.min(1, t))
  const q = [ a[0] + ab[0] * t, a[1] + ab[1] * t, a[2] + ab[2] * t ]
  return Math.hypot(p[0] - q[0], p[1] - q[1], p[2] - q[2])
}
function rowCounts(im, gutter, viewport, bg, palette, row) {
  const top = Number(gutter.top)
  const textX0 = Number(gutter.text_x0)
  const statusBg = bg[0] === 0 ? [ 21, 65, 75 ] : [ 238, 232, 213 ]
  const y0 = top + row * viewport.lineH + 3
  const y1 = top + (row + 1) * viewport.lineH - 2
  const counts = {}
  for (const k of Object.keys(palette)) counts[k] = 0
  for (let y = y0; y < y1; y++) {
    for (let x = textX0; x < Math.min(im.w, textX0 + 500); x++) {
      const p = px(im, x, y)
      if (p[0] === bg[0] && p[1] === bg[1] && p[2] === bg[2]) continue
      if (p[0] === statusBg[0] && p[1] === statusBg[1] && p[2] === statusBg[2]) continue
      if (Math.hypot(p[0] - bg[0], p[1] - bg[1], p[2] - bg[2]) < 8) continue
      let best = null, bestD = 1e9
      for (const k of Object.keys(palette)) {
        const d = distSeg(p, bg, palette[k])
        if (d < bestD) { bestD = d; best = k }
      }
      if (best && bestD <= 14) counts[best]++
    }
  }
  return counts
}
function checkRow(ppm, out, bg, palette, row, want, label) {
  const im = readPpm(ppm)
  const counts = rowCounts(im, parseGutter(out), parseViewport(out), bg, palette, row)
  let top = null, topN = -1, total = 0
  for (const k of Object.keys(counts)) {
    total += counts[k]
    if (counts[k] > topN) { topN = counts[k]; top = k }
  }
  if (total < 15) fail(label + ' row ' + row + ' too little ink ' + JSON.stringify(counts))
  if (top !== want)
    fail(label + ' row ' + row + ' dominant=' + top + ' want=' + want + ' ' + JSON.stringify(counts))
}
const darkPal = {
  default: COLORS.defaultDark, violet: COLORS.violet, cyan: COLORS.cyan,
  green: COLORS.green, yellow: COLORS.yellow, orange: COLORS.orange
}
const lightPal = {
  default: COLORS.defaultLight, violet: COLORS.violet, cyan: COLORS.cyan,
  green: COLORS.green, yellow: COLORS.yellow, orange: COLORS.orange
}
const outDark = Fs.readFileSync(Path.join(dir, 'outline-dark.out'), 'utf8')
const outLight = Fs.readFileSync(Path.join(dir, 'outline-light.out'), 'utf8')
const outModeline = Fs.readFileSync(Path.join(dir, 'modeline-txt.out'), 'utf8')
const outPlain = Fs.readFileSync(Path.join(dir, 'plain-txt.out'), 'utf8')
const outCoreOverride = Fs.readFileSync(Path.join(dir, 'core-override.out'), 'utf8')
const expected = [
  [ 0, 'violet' ], [ 1, 'default' ], [ 2, 'cyan' ], [ 4, 'green' ],
  [ 6, 'yellow' ], [ 8, 'default' ], [ 10, 'orange' ], [ 12, 'orange' ],
  [ 13, 'default' ], [ 14, 'default' ], [ 15, 'default' ]
]
for (const [ row, want ] of expected) {
  checkRow(Path.join(dir, 'outline-dark.ppm'), outDark, DARK_BG, darkPal, row, want, 'dark')
  checkRow(Path.join(dir, 'outline-light.ppm'), outLight, LIGHT_BG, lightPal, row, want, 'light')
  checkRow(Path.join(dir, 'outline-nosyntax.ppm'), outDark, DARK_BG, darkPal, row, want, 'nosyntax')
}
// Modeline first line is not a heading; line 1 "* One" is violet.
checkRow(Path.join(dir, 'modeline-txt.ppm'), outModeline, DARK_BG, darkPal, 0, 'default', 'modeline')
checkRow(Path.join(dir, 'modeline-txt.ppm'), outModeline, DARK_BG, darkPal, 1, 'violet', 'modeline')
// Plain .txt has no Outline decorators.
for (const row of [ 0, 2, 4, 6, 10, 12 ])
  checkRow(Path.join(dir, 'plain-txt.ppm'), outPlain, DARK_BG, darkPal, row, 'default', 'plain')
checkRow(Path.join(dir, 'core-override.ppm'), outCoreOverride, DARK_BG, darkPal, 0, 'violet', 'core-override')
console.log('  outline core mode/modeline/decorator palette PPM matrix PASS')
NODE

# ---------------- Service legacy + windowed: outline mode override/meta ----------------
OL_SVC="$OL_DIR/svc"
OL_RT="$OL_SVC/runtime"
OL_SOCK="$OL_RT/context.sock"
OL_TOKEN="$OL_RT/token"
mkdir -p "$OL_RT" "$OL_SVC/legacy-steps" "$OL_SVC/windowed-steps"
chmod 700 "$OL_RT"
: >"$OL_SVC/empty.events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$OL_RT" --work "$OL_WORK" \
  --context-id ctx-host-233-outline --role command --subscribe-queue 8 \
  --response-queue 128 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$OL_SVC/empty.events.jsonl" \
  >"$OL_SVC/svc.out" 2>"$OL_SVC/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OL_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: outline service exited early" >&2
    cat "$OL_SVC/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OL_SOCK" ] || {
  echo "test: outline service socket missing" >&2
  cat "$OL_SVC/svc.err" >&2 || true
  exit 1
}
OL_TOKEN_VALUE=$(cat "$OL_TOKEN")
cat >"$OL_SVC/script.txt" <<'SCRIPT'
open-file plain.txt 1 1
command run outline mode
command run describe buffer
describe-buffer status
key q
open-file other.txt 1 1
open-file plain.txt 1 1
command run outline mode
buffers open
buffers status
buffers close
command run outline foldable
point 6
command run outline foldable
SCRIPT

run_ol_host() {
  ol_name=$1
  ol_steps=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$OL_SOCK" --token-file "$OL_TOKEN" --role edit \
    --work "$OL_WORK" --exit-after-ready --script "$OL_SVC/script.txt" \
    --ppm-step-dir "$ol_steps" --ppm "$OL_SVC/$ol_name.ppm" \
    --width 800 --height 400 "$@" \
    >"$OL_SVC/$ol_name.out" 2>"$OL_SVC/$ol_name.err"
  ol_rc=$?
  set -e
  if [ "$ol_rc" -ne 0 ]; then
    echo "test: outline host $ol_name exited $ol_rc" >&2
    cat "$OL_SVC/$ol_name.out" "$OL_SVC/$ol_name.err" >&2 || true
    tail -30 "$OL_SVC/svc.err" >&2 || true
    exit 1
  fi
  require_stage "$OL_SVC/$ol_name.err" ready
  if grep -q 'response_ok=0' "$OL_SVC/$ol_name.out" ||
     grep -q '^info service_response .*ok=0' "$OL_SVC/$ol_name.out"; then
    echo "test: outline host $ol_name rejected a script action" >&2
    grep 'response_ok=0' "$OL_SVC/$ol_name.out" >&2 || true
    grep '^info service_response .*ok=0' "$OL_SVC/$ol_name.out" >&2 || true
    exit 1
  fi
}

run_ol_host legacy "$OL_SVC/legacy-steps"
run_ol_host windowed "$OL_SVC/windowed-steps" --windowed-view

OL_SVC="$OL_SVC" OL_TOKEN_VALUE="$OL_TOKEN_VALUE" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.OL_SVC
function fail(m) { console.error('test: outline service ' + m); process.exit(1) }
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
function parseFields(line) {
  const f = {}
  for (const part of line.split(' ')) {
    const i = part.indexOf('=')
    if (i > 0) f[part.slice(0, i)] = part.slice(i + 1)
  }
  return f
}
const DARK_BG = [ 0, 43, 54 ]
const DEFAULT = [ 0x93, 0xa1, 0xa1 ]
const VIOLET = [ 0x6c, 0x71, 0xc4 ]
function distSeg(p, a, b) {
  const ab = [ b[0] - a[0], b[1] - a[1], b[2] - a[2] ]
  const ap = [ p[0] - a[0], p[1] - a[1], p[2] - a[2] ]
  const denom = ab[0] * ab[0] + ab[1] * ab[1] + ab[2] * ab[2]
  let t = denom > 0 ? (ap[0] * ab[0] + ap[1] * ab[1] + ap[2] * ab[2]) / denom : 0
  t = Math.max(0, Math.min(1, t))
  const q = [ a[0] + ab[0] * t, a[1] + ab[1] * t, a[2] + ab[2] * t ]
  return Math.hypot(p[0] - q[0], p[1] - q[1], p[2] - q[2])
}
function rowDominant(ppm, gutter, lineH, row, palette) {
  const im = readPpm(ppm)
  const top = Number(gutter.top), textX0 = Number(gutter.text_x0)
  const y0 = top + row * lineH + 3, y1 = top + (row + 1) * lineH - 2
  const counts = {}
  for (const k of Object.keys(palette)) counts[k] = 0
  for (let y = y0; y < y1; y++) {
    for (let x = textX0; x < Math.min(im.w, textX0 + 500); x++) {
      const p = px(im, x, y)
      if (p[0] === 21 && p[1] === 65 && p[2] === 75) continue
      if (Math.hypot(p[0] - DARK_BG[0], p[1] - DARK_BG[1], p[2] - DARK_BG[2]) < 8) continue
      let best = null, bestD = 1e9
      for (const k of Object.keys(palette)) {
        const d = distSeg(p, DARK_BG, palette[k])
        if (d < bestD) { bestD = d; best = k }
      }
      if (best && bestD <= 14) counts[best]++
    }
  }
  let topK = null, topN = -1
  for (const k of Object.keys(counts)) if (counts[k] > topN) { topN = counts[k]; topK = k }
  return { topK, topN, counts }
}
const palette = { default: DEFAULT, violet: VIOLET }

for (const mode of [ 'legacy', 'windowed' ]) {
  const text = Fs.readFileSync(Path.join(dir, mode + '.out'), 'utf8')
  const lines = text.split('\n')
  const steps = []
  let cur = { idx: 0, line: '', logs: [] }
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      const idx = Number((l.match(/index=(\d+)/) || [])[1])
      cur.idx = idx
      cur.line = l
      steps.push(cur)
      cur = { idx: null, line: '', logs: [] }
    }
    else if (cur && (l.startsWith('info ') || l.startsWith('pointer '))) {
      cur.logs.push(l)
    }
  }
  if (steps.length !== 14) fail(mode + ' step count=' + steps.length)
  function lastMode(step) {
    const logs = step.logs.filter(l => /^info host_modeline /.test(l))
    if (logs.length === 0) fail(mode + ' step ' + step.idx + ' missing modeline log')
    const f = parseFields(logs[logs.length - 1])
    return f
  }
  const modes = steps.map(s => lastMode(s).mode_key)
  if (modes[0] !== 'text') fail(mode + ' initial plain mode=' + modes[0])
  if (modes[1] !== 'outline') fail(mode + ' outline mode command mode=' + modes[1])
  if (modes[2] !== 'describe') fail(mode + ' describe overlay mode=' + modes[2])
  if (modes[5] !== 'text') fail(mode + ' other buffer leaked outline override mode=' + modes[5])
  if (modes[6] !== 'outline') fail(mode + ' returning to plain lost outline override mode=' + modes[6])
  if (modes[7] !== 'outline') fail(mode + ' re-running outline mode not idempotent mode=' + modes[7])
  if (!/^info outline_command action=set scope=buffer enabled=1 ok=1 source=\S+$/m.test(
      steps[1].logs.join('\n')))
    fail(mode + ' outline_command log missing')
  if (!/^info outline_command action=set scope=buffer enabled=1 ok=1 source=\S+$/m.test(
      steps[7].logs.join('\n')))
    fail(mode + ' idempotent outline_command log missing')
  const fold0 = steps[11].logs.join('\n')
  if (!/^info outline_fold action=query ok=1 .* line=0 heading_level=1 foldable=1 from_line=0 from_offset=5 to_line=15 /m.test(fold0))
    fail(mode + ' outline foldable line0 log mismatch: ' + fold0.split('\n').filter(l => /outline_fold/.test(l)).join(' | '))
  const fold1 = steps[13].logs.join('\n')
  if (!/^info outline_fold action=query ok=1 .* line=1 heading_level=0 foldable=0 from_line=-1 /m.test(fold1))
    fail(mode + ' outline foldable non-heading log mismatch: ' + fold1.split('\n').filter(l => /outline_fold/.test(l)).join(' | '))

  const desc = lines.filter(l => l.startsWith('info describe_buffer_line '))
    .map(l => (l.match(/ text="([^"]*)"/) || [])[1] || '')
  for (const want of [
    'Mode Name: Outline', 'Mode Key: outline',
    'Mode Backend Lang: outline', 'Mode Icon Name: letter-o',
    'Comment Token: Line: -'
  ]) {
    if (!desc.includes(want)) fail(mode + ' describe line missing: ' + want)
  }
  const items = lines.filter(l => l.startsWith('info buffers_item '))
  if (!items.some(l => l.includes('mode_key=outline') && l.includes('lang=outline') &&
                       l.includes('icon_name=letter-o')))
    fail(mode + ' Buffers row outline metadata missing/inconsistent')

  // Service editable render path: step 1 heading row colored violet, other
  // buffer default, returning to plain colored violet again.
  const stepsDir = Path.join(dir, mode + '-steps')
  function stepGutter(step) {
    const gl = step.logs.filter(l => /^info gutter surface=editable /.test(l))
    if (gl.length === 0) fail(mode + ' step ' + step.idx + ' missing editable gutter')
    return parseFields(gl[gl.length - 1])
  }
  const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/m)
  if (!vp) fail(mode + ' missing viewport log')
  const lineH = Number(vp[5])
  const stepPpm = n => Path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm')
  let r = rowDominant(stepPpm(2), stepGutter(steps[1]), lineH, 0, palette)
  if (r.topK !== 'violet' || r.topN < 15)
    fail(mode + ' service outline heading row not violet: ' + JSON.stringify(r))
  r = rowDominant(stepPpm(6), stepGutter(steps[5]), lineH, 0, palette)
  if (r.topK !== 'default')
    fail(mode + ' service other buffer row unexpectedly colored: ' + JSON.stringify(r))
  r = rowDominant(stepPpm(7), stepGutter(steps[6]), lineH, 0, palette)
  if (r.topK !== 'violet' || r.topN < 15)
    fail(mode + ' service returning plain heading row not violet: ' + JSON.stringify(r))
  if (text.includes(process.env.OL_TOKEN_VALUE))
    fail(mode + ' capability token leaked')
  console.log('  outline ' + mode + ' mode/override/describe/Buffers/render PASS')
}
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

echo "test: PASS 233 outline mode (heading decorators, modeline/extension, override, metadata, PPM)"
