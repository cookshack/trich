#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 259. Bred-style hover command overlay over clickable targets:
# - hovering a clickable modeline directory segment shows the canonical command
#   "open link" plus its target argument in the bottom-left overlay while the
#   additive log stays redacted to the command name (no home/workspace path);
# - hovering the modeline close slot shows "close buffer";
# - hovering a window titlebar control shows "close window";
# - leaving or moving to non-clickable text hides the overlay and restores the
#   baseline frame; partial redraw matches --full-redraw.

H259_DIR="$TMP/hover-command"
H259_HOME="$H259_DIR/home"
H259_WORK="$H259_HOME/proj"
H259_NOTES="$H259_WORK/notes.txt"
H259_RT="$H259_DIR/runtime"
H259_SOCK="$H259_RT/context.sock"
H259_TOKEN="$H259_RT/token"
H259_STEPS="$H259_DIR/steps"
H259_P_STEPS="$H259_DIR/psteps"
H259_P_FULL_STEPS="$H259_DIR/psteps-full"
H259_FIX="$H259_DIR/empty.events.jsonl"
H259_SECRET="H259_HOVER_SECRET_9b2c"
mkdir -p "$H259_RT" "$H259_WORK" "$H259_STEPS" "$H259_P_STEPS" \
         "$H259_P_FULL_STEPS"
chmod 700 "$H259_RT"
printf 'hover command notes\n' >"$H259_NOTES"
printf '{"type":"server.connected","data":{}}\n' >"$H259_FIX"

HOME="$H259_HOME" TRICH_SECRET_TOKEN="$H259_SECRET" API_KEY="$H259_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$H259_RT" \
  --work "$H259_WORK" --context-id ctx-host-hover259 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$H259_FIX" \
  >"$H259_DIR/svc.out" 2>"$H259_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$H259_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 259 service exited early" >&2
    cat "$H259_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$H259_SOCK" ] || {
  echo "test: 259 service socket missing" >&2
  cat "$H259_DIR/svc.err" >&2 || true
  exit 1
}
H259_TOKEN_VALUE=$(cat "$H259_TOKEN")

run_h259_host() {
  h_name=$1
  h_out=$2
  h_steps=$3
  h_script=$4
  shift 4
  set +e
  HOME="$H259_HOME" TRICH_SECRET_TOKEN="$H259_SECRET" API_KEY="$H259_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$H259_SOCK" --token-file "$H259_TOKEN" --role edit \
    --work "$H259_WORK" --exit-after-ready --script "$h_script" \
    --ppm-step-dir "$h_steps" --ppm "$h_out" --width 800 --height 400 \
    --theme dark --no-syntax "$@" \
    >"$H259_DIR/$h_name.out" 2>"$H259_DIR/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 259 host $h_name exited $h_rc" >&2
    cat "$H259_DIR/$h_name.out" "$H259_DIR/$h_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$H259_DIR/$h_name.err" || {
    echo "test: 259 host $h_name missing ready stage" >&2
    cat "$H259_DIR/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$H259_DIR/$h_name.out"; then
    echo "test: 259 host $h_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$H259_DIR/$h_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$H259_DIR/$h_name.out"; then
    echo "test: 259 host $h_name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$H259_DIR/$h_name.out" >&2 || true
    exit 1
  fi
}

cat >"$H259_DIR/probe.txt" <<EOF
open-file $H259_NOTES 1 1
pointer-move 10 10
EOF
set +e
HOME="$H259_HOME" TRICH_SECRET_TOKEN="$H259_SECRET" API_KEY="$H259_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$H259_SOCK" --token-file "$H259_TOKEN" --role edit \
  --work "$H259_WORK" --exit-after-ready --script "$H259_DIR/probe.txt" \
  --ppm "$H259_DIR/probe.ppm" --width 800 --height 400 --theme dark \
  --no-syntax >"$H259_DIR/probe.out" 2>"$H259_DIR/probe.err"
H259_PRC=$?
set -e
if [ "$H259_PRC" -ne 0 ]; then
  echo "test: 259 probe host exited $H259_PRC" >&2
  cat "$H259_DIR/probe.out" "$H259_DIR/probe.err" >&2 || true
  exit 1
fi

H259_NOTES="$H259_NOTES" node - "$H259_DIR/probe.out" "$H259_DIR/script.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
function fail(msg) { console.error('test: 259 setup ' + msg); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) fail('missing viewport')
const scale = Number(vp[3]), cell = Number(vp[4])
const mls = text.split('\n').filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
if (!mls.length) fail('missing host_modeline')
const ml = mls[mls.length - 1]
const disp = fstr(ml, 'dir')
const toks = []
let col = 0
for (let i = 0; i < disp.length;) {
  if (disp[i] === '/') { i++; col++; continue }
  let j = i
  while (j < disp.length && disp[j] !== '/') j++
  toks.push({ text: disp.slice(i, j), start: col, width: j - i })
  col += j - i
  i = j
}
const tok = toks.find(t => t.text === 'proj') || toks[toks.length - 1]
if (!tok) fail('missing modeline dir token in ' + disp)
const dirX = ((fnum(ml, 'dir_x') + (tok.start + tok.width / 2) * cell) / scale).toFixed(3)
const dirY = ((fnum(ml, 'dir_y') + fnum(ml, 'dir_h') / 2) / scale).toFixed(3)
const closeX = ((fnum(ml, 'close_x') + fnum(ml, 'close_w') / 2) / scale).toFixed(3)
const closeY = ((fnum(ml, 'close_y') + fnum(ml, 'close_h') / 2) / scale).toFixed(3)
if (!/ close_present=1 /.test(ml)) fail('modeline close slot not present')
const steps = [
  'open-file ' + process.env.H259_NOTES + ' 1 1',
  'pointer-move 10 10',
  'pointer-move ' + dirX + ' ' + dirY,
  'pointer-move ' + closeX + ' ' + closeY,
  'pointer-move 10 10',
  'pointer-move 783 12',
  'pointer-leave',
]
fs.writeFileSync(process.argv[3], steps.join('\n') + '\n')
NODE

cp "$H259_DIR/script.txt" "$H259_DIR/parity.txt"
run_h259_host normal "$H259_DIR/normal.ppm" "$H259_STEPS" \
  "$H259_DIR/script.txt" --verify-frame-parity
run_h259_host pnormal "$H259_DIR/pnormal.ppm" "$H259_P_STEPS" \
  "$H259_DIR/parity.txt" --verify-frame-parity
run_h259_host pfull "$H259_DIR/pfull.ppm" "$H259_P_FULL_STEPS" \
  "$H259_DIR/parity.txt" --verify-frame-parity --full-redraw

for f in "$H259_P_STEPS"/step-*.ppm; do
  base=$(basename "$f")
  if ! cmp -s "$f" "$H259_P_FULL_STEPS/$base"; then
    echo "test: 259 partial/full PPM differs: $base" >&2
    exit 1
  fi
done
if grep -q '^info redraw .*full=0 ' "$H259_DIR/pfull.out"; then
  echo "test: 259 --full-redraw emitted partial redraw" >&2
  exit 1
fi

H259_HOME="$H259_HOME" H259_WORK="$H259_WORK" H259_SECRET="$H259_SECRET" \
node - "$H259_DIR/normal.out" "$H259_P_STEPS" "$H259_DIR" <<'NODE'
const fs = require('fs')
const path = require('path')
const [ outFile, stepsDir, dir ] = process.argv.slice(2)
const home = process.env.H259_HOME
const work = process.env.H259_WORK
const secret = process.env.H259_SECRET
function fail(msg) { console.error('test: 259 ' + msg); process.exit(1) }
const probe = fs.readFileSync(path.join(dir, 'probe.out'), 'utf8')
const pmls = probe.split('\n').filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
const pml = pmls[pmls.length - 1] || ''
const mRowY = pml.match(/ row_y=(\d+)/)
const mRowH = pml.match(/ row_h=(\d+)/)
const mlY0 = mRowY ? Number(mRowY[1]) : 0
const mlY1 = mRowH ? mlY0 + Number(mRowH[1]) : 0
function one(arr, re, msg) {
  const hits = arr.filter(l => re.test(l))
  if (hits.length !== 1) fail(msg + ' (got ' + hits.length + '): ' + JSON.stringify(hits))
  return hits[0]
}
const text = fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
let pending = { tooltips: [], steps: [] }
const steps = {}
for (const line of lines) {
  if (line.startsWith('info host_tooltip ')) pending.tooltips.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      const n = Number(m[1])
      steps[n] = { tooltips: pending.tooltips.slice() }
      pending = { tooltips: [], steps: [] }
    }
  }
}
const step = n => steps[n] || { tooltips: [] }
if (step(2).tooltips.length)
  fail('baseline pointer unexpectedly showed a tooltip: ' + JSON.stringify(step(2).tooltips))
const dirTip = one(step(3).tooltips, /^info host_tooltip visible=1 kind=command text="open link" /,
  'modeline dir hover should log redacted open link')
const dirM = dirTip.match(/ x=(\d+) y=(\d+) w=(\d+) h=(\d+)/)
if (!dirM || Number(dirM[1]) !== 0 || Number(dirM[2]) + Number(dirM[4]) !== 400)
  fail('modeline dir tooltip not bottom-left overlay: ' + dirTip)
const closeTip = one(step(4).tooltips, /^info host_tooltip visible=1 kind=command text="close buffer" /,
  'modeline close hover should show close buffer')
const closeM = closeTip.match(/ x=(\d+) y=(\d+) w=(\d+) h=(\d+)/)
if (!closeM) fail('modeline close tooltip geometry unparsable')
if (Number(dirM[3]) <= Number(closeM[3]))
  fail('open link tooltip did not include its path argument in display width')
one(step(5).tooltips,
  /^info host_tooltip visible=0 kind=command text="" x=0 y=0 w=0 h=0 text_x=0 text_y=0 text_w=0 text_h=0 border=0 pad=0 font_px=0 scale=1 source=hover$/,
  'moving to non-clickable text hides tooltip')
one(step(6).tooltips, /^info host_tooltip visible=1 kind=command text="close window" /,
  'window close control hover should show close window')
one(step(7).tooltips,
  /^info host_tooltip visible=0 kind=command text="" x=0 y=0 w=0 h=0 text_x=0 text_y=0 text_w=0 text_h=0 border=0 pad=0 font_px=0 scale=1 source=hover$/,
  'pointer leave hides window control tooltip')
for (const line of lines) {
  if (!line.startsWith('info host_tooltip ')) continue
  if (line.includes(home) || line.includes(work) || line.includes(secret))
    fail('host_tooltip log leaked a path or secret: ' + line)
  if (/text="[^"]*\//.test(line))
    fail('host_tooltip log text carried a path argument: ' + line)
}
if (text.includes(secret))
  fail('host output leaked secret token')

function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM magic ' + file)
  let pos = 3
  const tok = () => {
    while (pos < d.length && /\s/.test(String.fromCharCode(d[pos]))) pos++
    const s = pos
    while (pos < d.length && !/\s/.test(String.fromCharCode(d[pos]))) pos++
    return d.toString('ascii', s, pos)
  }
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  pos++
  const data = d.subarray(pos)
  if (data.length !== w * h * 3) fail('bad PPM payload ' + file)
  return { w, h, data }
}
const baseline = readPPM(path.join(stepsDir, 'step-02.ppm'))
const dirHover = readPPM(path.join(stepsDir, 'step-03.ppm'))
const closeHover = readPPM(path.join(stepsDir, 'step-04.ppm'))
const hidden = readPPM(path.join(stepsDir, 'step-05.ppm'))
const winHover = readPPM(path.join(stepsDir, 'step-06.ppm'))
const left = readPPM(path.join(stepsDir, 'step-07.ppm'))
if (Buffer.compare(baseline.data, hidden.data) !== 0)
  fail('non-clickable hover did not restore baseline frame')
if (Buffer.compare(baseline.data, left.data) !== 0)
  fail('pointer leave did not restore baseline frame')
if (Buffer.compare(baseline.data, dirHover.data) === 0)
  fail('modeline dir hover did not draw command tooltip')
if (Buffer.compare(baseline.data, closeHover.data) === 0)
  fail('modeline close hover did not draw command tooltip')
if (Buffer.compare(baseline.data, winHover.data) === 0)
  fail('window control hover did not draw command tooltip')
const at = (im, x, y) => { const i = (y * im.w + x) * 3; return [im.data[i], im.data[i + 1], im.data[i + 2]] }
const same = (a, b) => a[0] === b[0] && a[1] === b[1] && a[2] === b[2]
const tipY0 = 400 - Number(dirM[4])
let diff = 0
for (let y = 0; y < dirHover.h; y++)
  for (let x = 0; x < dirHover.w; x++)
    if (!same(at(baseline, x, y), at(dirHover, x, y))) {
      diff++
      if (y < tipY0 && !(y >= mlY0 && y < mlY1))
        fail('hover tooltip diff outside bottom overlay at ' + x + ',' + y)
    }
if (diff < 500) fail('hover command overlay diff too small: ' + diff)
if (same(at(dirHover, 0, 399), at(baseline, 0, 399)))
  fail('hover command overlay missing bottom border')
console.log('  Bred-style hover command overlay (modeline dir redacted log, close buffer, close window, frame restore, partial/full parity) assertions PASS')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 259 Bred-style hover command overlay"
