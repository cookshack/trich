#!/bin/sh
# weight: 3200
# 279: top-bar local-time clock. Covers fixed TRICH_TOPBAR_TIME rendering,
# PPM ink/geometry transitions across font zoom, click-through to topbar
# execute, env time text/color change, deterministic/narrow hide, and safe
# metadata logs (raw invalid env never logged).
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/topbar-clock279"
S="$D/scripts"
mkdir -p "$S"

fail() { echo "test: 279 topbar clock $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }
not_fixed() { if grep -qF -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

cat >"$S/main.txt" <<'SCRIPT'
click-at 570 12
key Escape
key C-=
key C-=
key C--
key C--
SCRIPT

run_host() {
  name=$1; time_env=$2; script=$3; width=$4; height=$5; theme=$6
  d="$D/$name"
  mkdir -p "$d/steps"
  set +e
  if [ -n "$time_env" ]; then
    TRICH_TOPBAR_TIME="$time_env" XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
      --exit-after-ready --work "$d" --text "core 279 topbar clock" \
      --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
      --width "$width" --height "$height" --theme "$theme" \
      >"$d/host.out" 2>"$d/host.err"
  else
    env -u TRICH_TOPBAR_TIME XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
      --exit-after-ready --work "$d" --text "core 279 topbar clock" \
      --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
      --width "$width" --height "$height" --theme "$theme" \
      >"$d/host.out" 2>"$d/host.err"
  fi
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 279 host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 279 host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$d/host.out"; then
    echo "test: 279 host $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$d/host.out" >&2 || true
    exit 1
  fi
}

# A: dark, fixed 09:05, click-through + zoom out/back.
run_host a "09:05" "$S/main.txt" 800 400 dark
A="$D/a/host.out"
has_re "$A" '^info host_topbar_clock shown=1 text="09:05" source=env env=valid x=545\.[0-9]+ y=3\.00 w=48\.[0-9]+ h=18\.00$' \
  "fixed clock default geometry log"
has_re "$A" '^info topbar_click action=execute source=pointer x=570 y=12$' \
  "clock area falls through to topbar click-to-execute"
has_re "$A" '^info execute_overlay active=1 kind=execute ' \
  "clock area click opens execute overlay"
not_re "$A" '^info host_topbar_clock .* source=local' \
  "fixed env clock never reads local time"
not_re "$A" '^info host_topbar_clock shown=0' \
  "wide fixed clock never hides"

# B: light theme, different env time (23:58), same script -> default geometry.
run_host b "23:58" "$S/main.txt" 800 400 light
B="$D/b/host.out"
has_re "$B" '^info host_topbar_clock shown=1 text="23:58" source=env env=valid ' \
  "second fixed clock text shown"

# D: invalid env value never forces or leaks into logs.
cat >"$S/plain.txt" <<'SCRIPT'
command run say
SCRIPT

# C: narrow window (200 logical px): controls still fit but clock slot hidden.
run_host c "09:05" "$S/plain.txt" 200 400 dark
C="$D/c/host.out"
has_re "$C" '^info surface=200x400 ' "narrow window rendered"
not_re "$C" '^info host_topbar_clock ' "narrow clock hidden"

run_host d "25:99 SECRET_CLOCK_279" "$S/plain.txt" 800 400 dark
D_OUT="$D/d/host.out"
not_re "$D_OUT" '^info host_topbar_clock .* shown=1' \
  "invalid env not forced in deterministic capture"
not_fixed "$D_OUT" "SECRET_CLOCK_279" "invalid raw env value not logged"

# E: service pending-attention indicator stays leftmost with the clock shown
# (Attention -> Clock -> Options; clock geometry itself does not shift).
E_DIR="$D/e"
mkdir -p "$E_DIR/runtime" "$E_DIR/work" "$E_DIR/steps"
chmod 700 "$E_DIR/runtime"
printf 'package parser\n' >"$E_DIR/work/parser.go"
cat >"$S/attn.txt" <<'SCRIPT'
attention list
click-control attention
SCRIPT
"$GO_WRAPPER" --service socket --runtime-dir "$E_DIR/runtime" \
  --work "$E_DIR/work" --context-id ctx-host-clock-attn --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$E_DIR/svc.out" 2>"$E_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$E_DIR/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 279 attention service exited early" >&2
    cat "$E_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$E_DIR/runtime/context.sock" ] || {
  echo "test: 279 attention service socket missing" >&2
  cat "$E_DIR/svc.err" >&2 || true
  exit 1
}
set +e
TRICH_TOPBAR_TIME=09:05 XDG_RUNTIME_DIR="$RUNTIME" \
  WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$E_DIR/runtime/context.sock" \
  --token-file "$E_DIR/runtime/token" --role edit --exit-after-ready \
  --script "$S/attn.txt" --ppm-step-dir "$E_DIR/steps" \
  --ppm "$E_DIR/final.ppm" --width 800 --height 400 --theme dark \
  >"$E_DIR/host.out" 2>"$E_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 279 attention host exited $rc" >&2
  cat "$E_DIR/host.out" "$E_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$E_DIR/host.err" || {
  echo "test: 279 attention host missing ready stage" >&2
  cat "$E_DIR/host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$E_DIR/host.out"; then
  echo "test: 279 attention host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$E_DIR/host.out" >&2 || true
  exit 1
fi
E_OUT="$E_DIR/host.out"
has_re "$E_OUT" '^info host_topbar_clock shown=1 text="09:05" source=env env=valid x=545\.80 y=3\.00 w=48\.20 h=18\.00$' \
  "attention run clock geometry unchanged left of Options"
has_re "$E_OUT" '^info attention_control action=next source=pointer ok=1 count=5 x=520\.80 y=3\.00 w=22\.00 h=18\.00$' \
  "attention indicator stays leftmost left of clock"
not_re "$E_OUT" '^info host_topbar_clock shown=0' \
  "attention run clock remains shown"

# F: PPM ink/geometry/zoom transitions from the fixed-time captures above;
# the live local-clock resolve/enable/sync path is covered by host_unit_tests.
node - "$D" <<'NODE'
const Fs = require('fs')
const path = require('path')
const dir = process.argv[2]
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad PPM max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function countColor(im, c, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++)
    if (eq(px(im, x, y), c)) n++
  return n
}
const aLines = Fs.readFileSync(path.join(dir, 'a/host.out'), 'utf8').split('\n')
const geom = aLines.filter(l => l.startsWith('info host_topbar_clock shown=1 text="09:05"'))
if (geom.length < 3) {
  console.error('test: 279 clock geometry transitions missing: ' + geom.length)
  process.exit(1)
}
const first = geom[0].match(/x=([0-9.]+) y=([0-9.]+) w=([0-9.]+) h=([0-9.]+)$/)
if (!first) { console.error('test: 279 clock geometry parse failed'); process.exit(1) }
const x0 = Math.round(Number(first[1])), w0 = Math.round(Number(first[3]))
const finalA = readPPM(path.join(dir, 'a/final.ppm'))
const finalB = readPPM(path.join(dir, 'b/final.ppm'))
// Dark palette text_primary in this theme is 0x93,0xa1,0xa1.
const inkA = countColor(finalA, [0x93, 0xa1, 0xa1], x0, 0, x0 + w0, 21)
if (inkA < 12) {
  console.error('test: 279 clock glyph ink missing: ' + inkA +
                ' at x0=' + x0 + ' w=' + w0)
  process.exit(1)
}
// No clock ink left of the Attention slot (the plain Attention dot now always
// occupies the slot immediately left of the clock); status is clear there.
const leftInk = countColor(finalA, [0x93, 0xa1, 0xa1], Math.max(0, x0 - 45), 0, x0 - 25, 21)
if (leftInk !== 0) {
  console.error('test: 279 clock ink leaks left of attention slot: ' + leftInk)
  process.exit(1)
}
const plainDot = countColor(finalA, [0x93, 0xa1, 0xa1], x0 - 25, 0, x0 - 3, 21)
if (plainDot < 10) {
  console.error('test: 279 plain attention dot ink missing: ' + plainDot)
  process.exit(1)
}
// Same geometry, different time text -> pixel region differs.
let diff = 0
for (let y = 0; y < 21; y++) {
  for (let x = x0; x < x0 + w0; x++) {
    if (!eq(px(finalA, x, y), px(finalB, x, y))) diff++
  }
}
if (diff === 0) {
  console.error('test: 279 clock env time change did not change pixels')
  process.exit(1)
}
// Zoomed steps: clock slot grew/moved left with the zoomed controls, and ink
// increased (step 4 has two C-= applied: size 18).
if (!aLines.some(l => /^info host_zoom size_px=18 /.test(l))) {
  console.error('test: 279 zoomed size 18 log missing')
  process.exit(1)
}
const zoomGeom = geom.find(l => {
  const m = l.match(/w=([0-9.]+) h=([0-9.]+)$/)
  return m && Number(m[1]) > w0 + 1 && Number(m[2]) > 18.1
})
if (!zoomGeom) {
  console.error('test: 279 zoomed clock geometry growth log missing')
  process.exit(1)
}
const zStep = aLines.find(l => l.startsWith('info script_ppm step=4 '))
if (!zStep) {
  console.error('test: 279 zoomed step PPM missing')
  process.exit(1)
}
const zoomPpm = readPPM(zStep.replace(/^.* path=/, ''))
const zx0 = Math.round(Number(zoomGeom.match(/x=([0-9.]+)/)[1]))
const zw = Math.round(Number(zoomGeom.match(/w=([0-9.]+)/)[1]))
const zInk = countColor(zoomPpm, [0x93, 0xa1, 0xa1], zx0, 0, zx0 + zw, 32)
if (zInk <= inkA) {
  console.error('test: 279 zoomed clock ink did not grow: ' + inkA + ' -> ' + zInk)
  process.exit(1)
}
console.log('  topbar clock ink=' + inkA + ' zoomed ink=' + zInk +
            ' geometry=' + x0 + '+' + w0 + ' PASS')
NODE

echo "test: PASS 279 top-bar local-time clock"
