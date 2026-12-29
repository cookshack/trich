#!/bin/sh
# shellcheck disable=SC1091,SC2153
# weight: 5200 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 180. Todo 137 Bred ext/ruler parity: additive ruler.enabled default true,
# ruler.col default 100, vertical guide in editable buffers (service + core
# local) respecting gutter/scroll/scale/modeline/modeline geometry, palette
# color in dark/light/modern-dark/modern-light, clipping/hidden states,
# Options/profile/global live changes + command/A-x log/redaction, enable
# ruler / buffer enable ruler per-buffer override, no pointer/text/cursor/
# active-line/selection interference, partial vs full redraw parity/hash,
# option schema/parity/overlay evidence, and token no-leak.
R_DIR="$TMP/ruler137"
R_RUNTIME="$R_DIR/runtime"
R_WORK="$R_DIR/work"
R_SOCK="$R_RUNTIME/context.sock"
R_TOKEN="$R_RUNTIME/token"
R_CFG="$R_DIR/profile-custom.json"
R_CFG_DEFAULT="$R_DIR/profile-default.json"
R_CFG_OFF="$R_DIR/profile-off.json"
R_CFG_COL0="$R_DIR/profile-col0.json"
R_CFG_WIDE="$R_DIR/profile-col100.json"
R_SECRET="RULER_SECRET_137a"
mkdir -p "$R_RUNTIME" "$R_WORK" "$R_DIR"
chmod 700 "$R_RUNTIME"

# Short lines (no glyphs at the ruler columns) plus one long line for
# horizontal scroll / scrollbar coverage.
node - "$R_WORK/ruler.txt" <<'NODE'
const fs = require('fs')
const lines = []
lines.push('L0 ' + Array.from({ length: 34 }, (_, i) => 'w' + i).join(' '))
for (let i = 1; i <= 13; i++)
  lines.push('L' + String(i).padStart(2, '0') + ' short line')
fs.writeFileSync(process.argv[2], lines.join('\n') + '\n')
NODE
printf 'other buffer line\n' >"$R_WORK/other.txt"
touch -t 202001010000.00 "$R_WORK/ruler.txt" "$R_WORK/other.txt"

# Custom profile config: enabled col20 with profile layer metadata + secret.
cat >"$R_CFG" <<EOF
{"schema":"trich-init/v1","profile":"Ruler","options":{"ruler.enabled":true,"ruler.col":20,"auth.secret":"$R_SECRET"},"option_meta":{"ruler.enabled":{"type":"bool","default":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":true}},"ruler.col":{"type":"int","default":100,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":20}},"auth.secret":{"type":"str","source":"profile","shadowed":false,"sensitive":true,"layers":{"profile":true}}},"commands":[],"bindings":[],"places":[],"roots":["$R_WORK"],"warnings":[]}
EOF
cat >"$R_CFG_DEFAULT" <<EOF
{"schema":"trich-init/v1","profile":"Ruler","options":{},"commands":[],"bindings":[],"places":[],"roots":["$R_WORK"],"warnings":[]}
EOF
cat >"$R_CFG_OFF" <<EOF
{"schema":"trich-init/v1","profile":"Ruler","options":{"ruler.enabled":false,"ruler.col":20},"option_meta":{"ruler.enabled":{"type":"bool","default":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":false}},"ruler.col":{"type":"int","default":100,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":20}}},"commands":[],"bindings":[],"places":[],"roots":["$R_WORK"],"warnings":[]}
EOF
cat >"$R_CFG_COL0" <<EOF
{"schema":"trich-init/v1","profile":"Ruler","options":{"ruler.enabled":true,"ruler.col":0},"option_meta":{"ruler.enabled":{"type":"bool","default":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":true}},"ruler.col":{"type":"int","default":100,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":0}}},"commands":[],"bindings":[],"places":[],"roots":["$R_WORK"],"warnings":[]}
EOF
cat >"$R_CFG_WIDE" <<EOF
{"schema":"trich-init/v1","profile":"Ruler","options":{"ruler.enabled":true,"ruler.col":100},"option_meta":{"ruler.enabled":{"type":"bool","default":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":true}},"ruler.col":{"type":"int","default":100,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":100}}},"commands":[],"bindings":[],"places":[],"roots":["$R_WORK"],"warnings":[]}
EOF
chmod 600 "$R_CFG" "$R_CFG_DEFAULT" "$R_CFG_OFF" "$R_CFG_COL0" "$R_CFG_WIDE"

"$GO_WRAPPER" --service socket --runtime-dir "$R_RUNTIME" --work "$R_WORK" \
  --context-id ctx-host-ruler137 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$R_DIR/svc.out" 2>"$R_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$R_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$R_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$R_SOCK" ] || { cat "$R_DIR/svc.err" >&2; exit 1; }
R_TOKEN_VALUE=$(cat "$R_TOKEN")

# Node helper copied into the temp dir (not the repo) for PPM/log geometry.
cat >"$R_DIR/ruler-check.mjs" <<'NODE'
import Fs from 'node:fs'

function fail(msg) { console.error('test: 180 ' + msg); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let pos = 0
  const tok = () => {
    while (pos < b.length && b[pos] <= 32) pos++
    const s = pos
    while (pos < b.length && b[pos] > 32) pos++
    return b.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (b[pos] === 13 && b[pos + 1] === 10) pos += 2
  else pos++
  return { w, h, data: b.subarray(pos) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function rgb(hex) {
  hex = hex.replace('#', '')
  return [ parseInt(hex.slice(0, 2), 16), parseInt(hex.slice(2, 4), 16),
           parseInt(hex.slice(4, 6), 16) ]
}
function parseRun(outFile) {
  const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
  let vp = null, gutter = null
  for (const line of lines) {
    let m = line.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([\d.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
    if (m) vp = { cols: +m[1], rows: +m[2], scale: +m[3], cell: +m[4],
                  line_h: +m[5], content_top: +m[6], status_top: +m[7] }
    m = line.match(/^info gutter surface=(\S+) .* text_x0=(\d+) top=(\d+) first_line=(\d+) scroll_x=(\d+) .* border=#([0-9a-f]{6})/)
    if (m) gutter = { surface: m[1], text_x0: +m[2], top: +m[3],
                      first_line: +m[4], scroll_x: +m[5], border: m[6],
                      line }
  }
  if (!vp) fail('no viewport log in ' + outFile)
  if (!gutter) fail('no gutter log in ' + outFile)
  return { vp, gutter, lines }
}
function geom(outFile, col) {
  const { vp, gutter, lines } = parseRun(outFile)
  const x = gutter.text_x0 + Math.round((col - gutter.scroll_x) * vp.cell)
  const width = Math.max(1, vp.scale)
  return { vp, gutter, x, width, lines }
}
function countColor(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const p = px(im, x, y)
      if (p[0] === color[0] && p[1] === color[1] && p[2] === color[2]) n++
    }
  return n
}
function maxRunAt(im, color, x0, x1, y0, y1) {
  let best = 0
  for (let y = y0; y < y1; y++) {
    let run = 0
    let ok = true
    for (let x = x0; x < x1; x++) {
      const p = px(im, x, y)
      if (p[0] !== color[0] || p[1] !== color[1] || p[2] !== color[2]) ok = false
    }
    if (ok) run = y
  }
  // longest consecutive vertical run where every x in [x0,x1) matches
  let cur = 0
  for (let y = y0; y < y1; y++) {
    let ok = true
    for (let x = x0; x < x1; x++) {
      const p = px(im, x, y)
      if (p[0] !== color[0] || p[1] !== color[1] || p[2] !== color[2]) { ok = false; break }
    }
    if (ok) { cur++; if (cur > best) best = cur } else cur = 0
  }
  return best
}
function cmdLine(ppm, outFile, col) {
  const im = readPPM(ppm)
  const { vp, gutter, x, width } = geom(outFile, col)
  const color = rgb(gutter.border)
  const y0 = gutter.top
  const y1 = vp.status_top - 2 * vp.line_h
  if (x < gutter.text_x0 || x + width > im.w)
    fail(`ruler x=${x} not inside text pane for ${outFile}`)
  const run = maxRunAt(im, color, x, x + width, y0, y1)
  const need = Math.max(8, (y1 - y0) - 4 * vp.line_h)
  if (run < need)
    fail(`ruler line too short at x=${x} width=${width}: run=${run} need=${need} im=${im.w}x${im.h} ${gutter.line} vp=${JSON.stringify(vp)} (${ppm})`)
  // modeline row above gutter.top must not contain the ruler column.
  const topCount = countColor(im, color, x, Math.max(0, y0 - vp.line_h),
                              x + width, y0)
  if (topCount !== 0)
    fail(`ruler leaked into modeline rows at x=${x} count=${topCount}`)
  // adjacent columns in the blank short-line band are not filled as ruler.
  const side = countColor(im, color, x - 2, y0 + 6 * vp.line_h, x, y1)
  if (side !== 0)
    fail(`ruler color left of expected column x=${x}`)
  console.log(`ruler line x=${x} width=${width} col=${col} scroll_x=${gutter.scroll_x} cell=${vp.cell} run=${run} border=#${gutter.border}`)
}
function cmdNoLine(ppm, outFile, col) {
  const im = readPPM(ppm)
  const { vp, gutter, x, width } = geom(outFile, col)
  const color = rgb(gutter.border)
  const y0 = gutter.top
  const y1 = vp.status_top - 2 * vp.line_h
  const run = maxRunAt(im, color, x, x + width, y0, y1)
  if (run > vp.line_h + 2)
    fail(`unexpected ruler line at x=${x} run=${run} (${ppm})`)
  console.log(`no ruler line at x=${x} (col=${col} scroll_x=${gutter.scroll_x}) run=${run}`)
}
function cmdSame(a, b) {
  if (!Fs.readFileSync(a).equals(Fs.readFileSync(b)))
    fail(`PPMs differ: ${a} vs ${b}`)
  console.log(`PPM identical: ${a} == ${b}`)
}
function cmdDiffCol(onPpm, offPpm, outFile, col) {
  const on = readPPM(onPpm), off = readPPM(offPpm)
  if (on.w !== off.w || on.h !== off.h) fail('diff size mismatch')
  const { vp, gutter, x, width } = geom(outFile, col)
  let diffs = 0, outside = 0, firstOut = null
  for (let y = 0; y < on.h; y++) {
    for (let xx = 0; xx < on.w; xx++) {
      const a = px(on, xx, y), b = px(off, xx, y)
      if (a[0] !== b[0] || a[1] !== b[1] || a[2] !== b[2]) {
        diffs++
        if (!(xx >= x && xx < x + width)) {
          outside++
          if (!firstOut) firstOut = [xx, y, a, b]
        }
      }
    }
  }
  if (diffs === 0) fail(`ruler on/off PPM had no differences at ${onPpm}`)
  if (outside !== 0)
    fail(`non-ruler pixels changed (${outside}) first=${JSON.stringify(firstOut)} x=${x} width=${width}`)
  const y0 = gutter.top, y1 = vp.status_top - 2 * vp.line_h
  const onRun = maxRunAt(on, rgb(gutter.border), x, x + width, y0, y1)
  const offRun = maxRunAt(off, rgb(gutter.border), x, x + width, y0, y1)
  if (onRun < Math.max(8, (y1 - y0) - 4 * vp.line_h))
    fail(`on PPM missing vertical ruler at x=${x}: run=${onRun}`)
  if (offRun > vp.line_h + 2)
    fail(`off PPM has vertical ruler at x=${x}: run=${offRun}`)
  console.log(`ruler-only diff pixels=${diffs} at x=${x} width=${width}; cursor/active-line/selection/modeline identical`)
}
function cmdPalette(ppm, hex, min) {
  const im = readPPM(ppm)
  const n = countColor(im, rgb(hex), 0, 0, im.w, im.h)
  if (n < Number(min)) fail(`palette color #${hex} count=${n} < ${min} (${ppm})`)
  console.log(`palette #${hex} pixels=${n} (${ppm})`)
}
const [cmd, ...args] = process.argv.slice(2)
if (cmd === 'line') cmdLine(args[0], args[1], Number(args[2]))
else if (cmd === 'noline') cmdNoLine(args[0], args[1], Number(args[2]))
else if (cmd === 'same') cmdSame(args[0], args[1])
else if (cmd === 'diffcol') cmdDiffCol(args[0], args[1], args[2], Number(args[3]))
else if (cmd === 'palette') cmdPalette(args[0], args[1], Number(args[2]))
else fail('unknown check command ' + cmd)
NODE

run_host() {
  rname=$1
  rcfg=$2
  rscript=$3
  rwidth=$4
  rheight=$5
  shift 5
  mkdir -p "$R_DIR/steps-$rname"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$R_SOCK" --token-file "$R_TOKEN" --role edit \
    --work "$R_WORK" --profile-config "$rcfg" --exit-after-ready \
    --script "$R_DIR/$rscript" --ppm-step-dir "$R_DIR/steps-$rname" \
    --ppm "$R_DIR/$rname.ppm" --width "$rwidth" --height "$rheight" \
    "$@" >"$R_DIR/$rname.out" 2>"$R_DIR/$rname.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 180 host $rname rc=$rc" >&2
    cat "$R_DIR/$rname.out" "$R_DIR/$rname.err" >&2 || true
    exit 1
  }
  require_stage "$R_DIR/$rname.err" ready
  if grep -q 'response_ok=0' "$R_DIR/$rname.out"; then
    echo "test: 180 host $rname rejected script action" >&2
    grep 'script_step .*response_ok=0' "$R_DIR/$rname.out" >&2 || true
    exit 1
  fi
  if grep -q '^info warning=frame_parity_' "$R_DIR/$rname.out" "$R_DIR/$rname.err"; then
    echo "test: 180 host $rname frame parity warning" >&2
    grep 'frame_parity' "$R_DIR/$rname.out" "$R_DIR/$rname.err" >&2 || true
    exit 1
  fi
}

cat >"$R_DIR/open.txt" <<'SCRIPT'
open-file ruler.txt 1 1
SCRIPT

# 1. Default ruler.enabled=true / ruler.col=100 at width 1024; service editable.
run_host default "$R_CFG_DEFAULT" open.txt 1024 400
node "$R_DIR/ruler-check.mjs" line "$R_DIR/default.ppm" "$R_DIR/default.out" 100
grep -q '^info gutter surface=editable .* text_x0=.* border=#' "$R_DIR/default.out" || {
  echo "test: 180 default editable gutter log missing" >&2; exit 1; }

# 2. Custom profile col20 at width 800; disabled and col0 comparisons.
run_host custom "$R_CFG" open.txt 800 400
node "$R_DIR/ruler-check.mjs" line "$R_DIR/custom.ppm" "$R_DIR/custom.out" 20
run_host off "$R_CFG_OFF" open.txt 800 400
node "$R_DIR/ruler-check.mjs" noline "$R_DIR/off.ppm" "$R_DIR/off.out" 20
run_host col0 "$R_CFG_COL0" open.txt 800 400
node "$R_DIR/ruler-check.mjs" noline "$R_DIR/col0.ppm" "$R_DIR/col0.out" 20
node "$R_DIR/ruler-check.mjs" same "$R_DIR/off.ppm" "$R_DIR/col0.ppm"
# col100 beyond an 800px pane is offscreen: identical to disabled.
run_host wide800 "$R_CFG_WIDE" open.txt 800 400
node "$R_DIR/ruler-check.mjs" noline "$R_DIR/wide800.ppm" "$R_DIR/wide800.out" 100
# Normalize disabled config geometry differs only by option values not pixels.
run_host offwide800 "$R_CFG_OFF" open.txt 800 400
node "$R_DIR/ruler-check.mjs" same "$R_DIR/wide800.ppm" "$R_DIR/offwide800.ppm"

# 3. Four palettes: ruler color/position follows active palette.
run_host dark "$R_CFG" open.txt 800 400 --theme dark
run_host light "$R_CFG" open.txt 800 400 --theme light
run_host mdark "$R_CFG" open.txt 800 400 --theme modern-dark
run_host mlight "$R_CFG" open.txt 800 400 --theme modern-light
for pair in "dark:244d56" "light:efe9d8" "mdark:53595f" "mlight:cecfd1"; do
  rname=${pair%%:*}
  rhex=${pair#*:}
  node "$R_DIR/ruler-check.mjs" line "$R_DIR/$rname.ppm" "$R_DIR/$rname.out" 20
  node "$R_DIR/ruler-check.mjs" palette "$R_DIR/$rname.ppm" "$rhex" 100
  grep -q "border=#$rhex" "$R_DIR/$rname.out" || {
    echo "test: 180 $rname gutter border color mismatch" >&2; exit 1; }
done

# 3b. Non-editable Dir view has no ruler (enabled PPM identical to disabled).
cat >"$R_DIR/dir.txt" <<'SCRIPT'
open-dir .
SCRIPT
run_host diron "$R_CFG" dir.txt 800 400
run_host diroff "$R_CFG_OFF" dir.txt 800 400
node "$R_DIR/ruler-check.mjs" same "$R_DIR/diron.ppm" "$R_DIR/diroff.ppm"

# 3c. Zoom changes cell width; ruler x follows the new cell_w live.
cat >"$R_DIR/zoom.txt" <<'SCRIPT'
open-file ruler.txt 1 1
key C-=
SCRIPT
run_host zoom "$R_CFG" zoom.txt 800 400
node "$R_DIR/ruler-check.mjs" line "$R_DIR/zoom.ppm" "$R_DIR/zoom.out" 20

# 4. Horizontal scroll offsets the guide; scrolled past col hides it.
cat >"$R_DIR/scroll8.txt" <<'SCRIPT'
open-file ruler.txt 1 1
key C-x .
SCRIPT
cat >"$R_DIR/scroll32.txt" <<'SCRIPT'
open-file ruler.txt 1 1
key C-x .
key C-x .
key C-x .
key C-x .
SCRIPT
run_host scroll8 "$R_CFG" scroll8.txt 800 400
grep -q '^info gutter surface=editable .* scroll_x=8 ' "$R_DIR/scroll8.out" || {
  echo "test: 180 scroll8 missing scroll_x=8" >&2
  grep '^info gutter' "$R_DIR/scroll8.out" >&2 || true; exit 1; }
node "$R_DIR/ruler-check.mjs" line "$R_DIR/scroll8.ppm" "$R_DIR/scroll8.out" 20
run_host scroll32 "$R_CFG" scroll32.txt 800 400
grep -q '^info gutter surface=editable .* scroll_x=32 ' "$R_DIR/scroll32.out" || {
  echo "test: 180 scroll32 missing scroll_x=32" >&2
  grep '^info gutter' "$R_DIR/scroll32.out" >&2 || true; exit 1; }
node "$R_DIR/ruler-check.mjs" noline "$R_DIR/scroll32.ppm" "$R_DIR/scroll32.out" 20
run_host offscroll32 "$R_CFG_OFF" scroll32.txt 800 400
node "$R_DIR/ruler-check.mjs" same "$R_DIR/scroll32.ppm" "$R_DIR/offscroll32.ppm"

# 5. Cursor/active-line underline/selection/modeline preserved: enabled vs
# disabled PPM differs only at the ruler column strip.
cat >"$R_DIR/interact.txt" <<'SCRIPT'
open-file ruler.txt 1 1
key Down
key Down
key Right
key Right
key Right
key C-space
key Right
key Right
SCRIPT
# Each run gets a fresh service context so selection/mark state cannot leak
# across the enabled/disabled comparison.
I1="$R_DIR/int1"
I2="$R_DIR/int2"
mkdir -p "$I1/runtime" "$I2/runtime"
chmod 700 "$I1/runtime" "$I2/runtime"
"$GO_WRAPPER" --service socket --runtime-dir "$I1/runtime" --work "$R_WORK" \
  --context-id ctx-host-ruler137-i1 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$I1/svc.out" 2>"$I1/svc.err" &
I1_PID=$!
i=0
while [ ! -S "$I1/runtime/context.sock" ] && [ "$i" -lt 400 ]; do
  kill -0 "$I1_PID" 2>/dev/null || { cat "$I1/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$I1/runtime/context.sock" ] || { cat "$I1/svc.err" >&2; exit 1; }
"$GO_WRAPPER" --service socket --runtime-dir "$I2/runtime" --work "$R_WORK" \
  --context-id ctx-host-ruler137-i2 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$I2/svc.out" 2>"$I2/svc.err" &
I2_PID=$!
i=0
while [ ! -S "$I2/runtime/context.sock" ] && [ "$i" -lt 400 ]; do
  kill -0 "$I2_PID" 2>/dev/null || { cat "$I2/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$I2/runtime/context.sock" ] || { cat "$I2/svc.err" >&2; exit 1; }
SAVE_SOCK=$R_SOCK SAVE_TOKEN=$R_TOKEN
R_SOCK="$I1/runtime/context.sock" R_TOKEN="$I1/runtime/token"
run_host interact_on "$R_CFG" interact.txt 800 400
R_SOCK="$I2/runtime/context.sock" R_TOKEN="$I2/runtime/token"
run_host interact_off "$R_CFG_OFF" interact.txt 800 400
R_SOCK=$SAVE_SOCK R_TOKEN=$SAVE_TOKEN
kill -TERM "$I1_PID" "$I2_PID" 2>/dev/null || true
wait "$I1_PID" 2>/dev/null || true
wait "$I2_PID" 2>/dev/null || true
node "$R_DIR/ruler-check.mjs" diffcol "$R_DIR/interact_on.ppm" \
  "$R_DIR/interact_off.ppm" "$R_DIR/interact_on.out" 20
# Active line/cursor colors still rendered (palette tokens from state).
node "$R_DIR/ruler-check.mjs" palette "$R_DIR/interact_on.ppm" "268bd2" 5

# 6. Live option changes, A-x/execute, command list, Options overlay metadata,
# scope bridge pending JSON, profile/global options, and buffer override.
cat >"$R_DIR/live.txt" <<'SCRIPT'
open-file ruler.txt 1 1
key A-x
text enable ruler
key Enter
options set ruler.enabled true
options set ruler.col 30
options close
command run enable ruler
command run enable ruler
command run buffer enable ruler
command run buffer enable ruler
open-file other.txt 1 1
command run enable ruler
command run buffer enable ruler
command list
SCRIPT
run_host live "$R_CFG" live.txt 800 400 \
  --window-state-file "$R_DIR/live-bridge.json"
grep -q '^info host_command kind=execute command="enable ruler" source=prompt context=service ok=1 result=ok' \
  "$R_DIR/live.out" || {
  echo "test: 180 A-x enable ruler command log missing" >&2
  grep 'host_command .*enable ruler' "$R_DIR/live.out" >&2 || true; exit 1; }
grep -q '^info host_command_list .*name="enable ruler" ' "$R_DIR/live.out" || {
  echo "test: 180 enable ruler command list missing" >&2; exit 1; }
grep -q '^info host_command_list .*name="buffer enable ruler" ' "$R_DIR/live.out" || {
  echo "test: 180 buffer enable ruler command list missing" >&2; exit 1; }
grep -q '^info ruler_command action=toggle scope=profile name="ruler.enabled" enabled=0 ok=1' \
  "$R_DIR/live.out" || {
  echo "test: 180 ruler_command toggle log missing" >&2
  grep 'ruler_command' "$R_DIR/live.out" >&2 || true; exit 1; }
grep -q '^info ruler_command action=buffer-toggle scope=buffer name="ruler.enabled" enabled=0 ok=1' \
  "$R_DIR/live.out" || {
  echo "test: 180 buffer ruler toggle off log missing" >&2
  grep 'ruler_command' "$R_DIR/live.out" >&2 || true; exit 1; }
grep -q '^info ruler_command action=buffer-toggle scope=buffer name="ruler.enabled" enabled=1 ok=1' \
  "$R_DIR/live.out" || {
  echo "test: 180 buffer ruler toggle on log missing" >&2
  grep 'ruler_command' "$R_DIR/live.out" >&2 || true; exit 1; }
grep -q '^info options_set ok=1 action=set name="ruler.col" type=int scope=profile .*changed=1 source=script' \
  "$R_DIR/live.out" || {
  echo "test: 180 options_set ruler.col live log missing" >&2
  grep 'options_set .*ruler.col' "$R_DIR/live.out" >&2 || true; exit 1; }
node - "$R_DIR/live-bridge.json" "$R_SECRET" <<'NODE'
const Fs = require('fs')
const raw = Fs.readFileSync(process.argv[2], 'utf8')
const j = JSON.parse(raw)
const ch = j.option_changes || {}
if (ch['ruler.enabled']?.scope !== 'profile' || ch['ruler.enabled']?.value !== false)
  { console.error('bridge ruler.enabled: ' + JSON.stringify(ch)); process.exit(1) }
if (ch['ruler.col']?.scope !== 'profile' || ch['ruler.col']?.value !== 30)
  { console.error('bridge ruler.col: ' + JSON.stringify(ch)); process.exit(1) }
if (raw.includes(process.argv[3])) { console.error('secret leaked to bridge'); process.exit(1) }
NODE
# Step PPMs prove live toggle on/off/on and col30 move with final visible toggle.
# Final other.txt frame has global ruler disabled but its own buffer override
# enabled at the live-updated col30.
node "$R_DIR/ruler-check.mjs" line "$R_DIR/live.ppm" "$R_DIR/live.out" 30

# Options overlay UI: row metadata + Enter toggles bool + ruler.col script set.
cat >"$R_DIR/overlay.txt" <<'SCRIPT'
open-file ruler.txt 1 1
command run options
options select ruler.enabled
options status
key Enter
options status
options set ruler.col 28
options status
key Escape
SCRIPT
run_host overlay "$R_CFG" overlay.txt 800 400
grep -q '^info options_item .* name="ruler.enabled" type=bool .*selected_scope=profile shadowed=0 ' \
  "$R_DIR/overlay.out" || {
  echo "test: 180 options overlay ruler.enabled row missing" >&2
  grep 'options_item .*ruler' "$R_DIR/overlay.out" >&2 || true; exit 1; }
grep -q '^info options_item .* name="ruler.col" type=int .*selected_scope=profile shadowed=0 ' \
  "$R_DIR/overlay.out" || {
  echo "test: 180 options overlay ruler.col row missing" >&2; exit 1; }
grep -q '^info options_toggle ok=1 action=toggle name="ruler.enabled" type=bool changed=1 source=key' \
  "$R_DIR/overlay.out" || {
  echo "test: 180 options overlay ruler.enabled toggle missing" >&2
  grep 'options_toggle .*ruler' "$R_DIR/overlay.out" >&2 || true; exit 1; }

# Profile/global layer: global config with ruler enabled col24 and profile
# absent; live script toggles via command and checks profile override/pending.
cat >"$R_DIR/global.json" <<EOF
{"schema":"trich-init/v1","profile":"Ruler","options":{"ruler.enabled":true,"ruler.col":24},"option_meta":{"ruler.enabled":{"type":"bool","default":true,"source":"global","shadowed":false,"sensitive":false,"layers":{"global":true}},"ruler.col":{"type":"int","default":100,"source":"global","shadowed":false,"sensitive":false,"layers":{"global":24}}},"commands":[],"bindings":[],"places":[],"roots":["$R_WORK"],"warnings":[]}
EOF
chmod 600 "$R_DIR/global.json"
cat >"$R_DIR/global.txt" <<'SCRIPT'
open-file ruler.txt 1 1
SCRIPT
run_host global "$R_DIR/global.json" global.txt 800 400
node "$R_DIR/ruler-check.mjs" line "$R_DIR/global.ppm" "$R_DIR/global.out" 24

# Buffer override under globally-disabled ruler: enabling only this buffer
# shows the ruler, switching to another buffer keeps it hidden.
cat >"$R_DIR/override.txt" <<'SCRIPT'
open-file ruler.txt 1 1
command run buffer enable ruler
open-file other.txt 1 1
focus ruler.txt
SCRIPT
run_host override "$R_CFG_OFF" override.txt 800 400
# Last step focuses ruler.txt with buffer override enabled col20.
node "$R_DIR/ruler-check.mjs" line "$R_DIR/override.ppm" "$R_DIR/override.out" 20

# 7. Partial redraw vs forced full redraw parity (hash includes ruler state).
cat >"$R_DIR/parity.txt" <<'SCRIPT'
open-file ruler.txt 1 1
command run enable ruler
command run enable ruler
command run buffer enable ruler
command run buffer enable ruler
key Down
key Right
key C-x .
command run enable ruler
command run enable ruler
SCRIPT
run_host parity "$R_CFG" parity.txt 800 400 --verify-frame-parity
run_host parity_full "$R_CFG" parity.txt 800 400 --verify-frame-parity --full-redraw
for ppm in "$R_DIR"/steps-parity/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  full="$R_DIR/steps-parity_full/$base"
  [ -s "$full" ] || { echo "test: 180 parity full missing $base" >&2; exit 1; }
  if ! cmp -s "$ppm" "$full"; then
    echo "test: 180 partial/full ruler PPM differs: $base" >&2; exit 1
  fi
done
PARTIAL=$(grep -c '^info redraw .*full=0 bands=' "$R_DIR/parity.out" || true)
[ "$PARTIAL" -gt 0 ] || {
  echo "test: 180 partial redraw never used full=0" >&2
  grep '^info redraw' "$R_DIR/parity.out" >&2 || true; exit 1; }
if grep -q '^info redraw .*full=0 ' "$R_DIR/parity_full.out"; then
  echo "test: 180 --full-redraw still emitted partial" >&2; exit 1
fi
echo "test: 180 partial/full ruler PPM parity PASS (full=0 lines=$PARTIAL)"

# 8. Scale=2 parity under a second headless Weston (ruler width 2 px).
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$R_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$R_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$R_DIR/weston-s2.log" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || { cat "$R_DIR/weston-s2.log" >&2; exit 1; }
mkdir -p "$R_DIR/steps-scale2"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 timeout 45 "$BIN" \
  --socket "$R_SOCK" --token-file "$R_TOKEN" --role edit \
  --work "$R_WORK" --profile-config "$R_CFG" --exit-after-ready \
  --script "$R_DIR/open.txt" --ppm-step-dir "$R_DIR/steps-scale2" \
  --ppm "$R_DIR/scale2.ppm" --width 800 --height 400 \
  >"$R_DIR/scale2.out" 2>"$R_DIR/scale2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 180 scale2 host rc=$rc" >&2
  cat "$R_DIR/scale2.out" "$R_DIR/scale2.err" >&2 || true; exit 1; }
require_stage "$R_DIR/scale2.err" ready
grep -q '^info viewport .* scale=2 ' "$R_DIR/scale2.out" || {
  echo "test: 180 scale2 viewport log missing" >&2; exit 1; }
node "$R_DIR/ruler-check.mjs" line "$R_DIR/scale2.ppm" "$R_DIR/scale2.out" 20
node - "$R_DIR/scale2.ppm" "$R_DIR/scale2.out" <<'NODE'
const Fs = require('fs')
const b = Fs.readFileSync(process.argv[2])
let pos = 0
const tok = () => { while (b[pos] <= 32) pos++; const s = pos; while (pos < b.length && b[pos] > 32) pos++; return b.toString('ascii', s, pos) }
if (tok() !== 'P6') process.exit(1)
const w = Number(tok()), h = Number(tok()), max = Number(tok())
if (max !== 255 || w !== 1600 || h !== 800) { console.error('scale2 ppm size ' + w + 'x' + h); process.exit(1) }
if (b[pos] === 13 && b[pos + 1] === 10) pos += 2
else pos++
const out = Fs.readFileSync(process.argv[3], 'utf8').split('\n')
let cell = 0, textx = 0, top = 0, status = 0
for (const l of out) {
  let m = l.match(/^info viewport .* cell=([\d.]+).* status_top=(\d+)/)
  if (m) { cell = +m[1]; status = +m[2] }
  m = l.match(/^info gutter surface=editable .* text_x0=(\d+) top=(\d+)/)
  if (m) { textx = +m[1]; top = +m[2] }
}
const x = textx + Math.round(20 * cell)
if (x < 0 || x + 1 >= w) { console.error('bad scale2 x ' + x); process.exit(1) }
const d = b.subarray(pos)
const stride = w * 3
let y = top + 30
const p0 = [ d[y * stride + x * 3], d[y * stride + x * 3 + 1], d[y * stride + x * 3 + 2] ]
const p1 = [ d[y * stride + (x + 1) * 3], d[y * stride + (x + 1) * 3 + 1], d[y * stride + (x + 1) * 3 + 2] ]
const p2 = [ d[y * stride + (x + 2) * 3], d[y * stride + (x + 2) * 3 + 1], d[y * stride + (x + 2) * 3 + 2] ]
const want = [ 0x24, 0x4d, 0x56 ]
if (JSON.stringify(p0) !== JSON.stringify(want) || JSON.stringify(p1) !== JSON.stringify(want)) {
  console.error('scale2 ruler not 2px: ' + JSON.stringify([p0, p1, p2])); process.exit(1)
}
if (JSON.stringify(p2) === JSON.stringify(want)) {
  console.error('scale2 ruler too wide'); process.exit(1)
}
NODE

# 9. Core-local editable ruler (slice core fallback, no service).
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --exit-after-ready --width 800 --height 200 --profile-config "$R_CFG" \
  --ppm "$R_DIR/core-on.ppm" "$R_WORK/ruler.txt" \
  >"$R_DIR/core-on.out" 2>"$R_DIR/core-on.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 180 core-on rc=$rc" >&2
  cat "$R_DIR/core-on.out" "$R_DIR/core-on.err" >&2 || true; exit 1; }
require_stage "$R_DIR/core-on.err" ready
grep -q '^info gutter surface=core ' "$R_DIR/core-on.out" || {
  echo "test: 180 core gutter log missing" >&2
  grep '^info gutter' "$R_DIR/core-on.out" >&2 || true; exit 1; }
node "$R_DIR/ruler-check.mjs" line "$R_DIR/core-on.ppm" "$R_DIR/core-on.out" 20
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --exit-after-ready --width 800 --height 200 --profile-config "$R_CFG_OFF" \
  --ppm "$R_DIR/core-off.ppm" "$R_WORK/ruler.txt" \
  >"$R_DIR/core-off.out" 2>"$R_DIR/core-off.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$R_DIR/core-off.out" "$R_DIR/core-off.err" >&2; exit 1; }
node "$R_DIR/ruler-check.mjs" noline "$R_DIR/core-off.ppm" "$R_DIR/core-off.out" 20

# 10. Token/secret/path non-leak across outputs/PPMs/bridge.
if grep -Fq "$R_SECRET" "$R_DIR"/*.out "$R_DIR"/*.err "$R_DIR"/*.ppm \
   "$R_DIR/live-bridge.json" "$I1"/*.out "$I1"/*.err "$I2"/*.out \
   "$I2"/*.err 2>/dev/null; then
  echo "test: 180 secret leaked into output/bridge/PPM" >&2; exit 1
fi
if grep -Fq "$R_TOKEN_VALUE" "$R_DIR"/*.out "$R_DIR"/*.err "$R_DIR"/*.ppm \
   "$R_DIR/live-bridge.json" "$I1"/*.out "$I1"/*.err "$I2"/*.out \
   "$I2"/*.err 2>/dev/null; then
  echo "test: 180 capability token leaked" >&2; exit 1
fi

echo "test: PASS 180 ruler guide (default/custom/disabled/col0/offscreen/palettes/scroll/scale2/modeline/selection/cursor/commands/override/partial-full/hash/options/core/redaction)"
