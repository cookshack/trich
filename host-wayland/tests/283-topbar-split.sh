#!/bin/sh
# shellcheck disable=SC1091
# weight: 4200
# 283: top-bar Split icon (Bred img/split.svg / easy split). Covers presence
# and horizontal-divider ink, hover background/tooltip/cursor, click running
# `easy split` (single pane -> split, already split -> maximize) without
# falling through to execute/paste, click-control, font-zoom geometry, and
# safe logs.
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/topbar-split283"
S="$D/scripts"
RUNTIME_ST="$D/runtime"
WORK="$D/work"
STEPS="$D/steps"
mkdir -p "$S" "$RUNTIME_ST" "$WORK" "$STEPS"
chmod 700 "$RUNTIME_ST"
printf 'alpha\nbeta\n' >"$WORK/a.txt"

fail() { echo "test: 283 topbar split $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

cat >"$S/main.txt" <<'SCRIPT'
open-file a.txt 1 1
pointer-enter 633 12
pointer-move 633 12
pointer-move 10 10
pointer-move 633 12
click-at 633 12
click-control split
click-control split
key C-=
key C-=
click-control split
key C--
key C--
SCRIPT

"$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME_ST" \
  --work "$WORK" --context-id ctx-host-topbar-split --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$RUNTIME_ST/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 283 split service exited early" >&2
    cat "$D/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME_ST/context.sock" ] || {
  echo "test: 283 split service socket missing" >&2
  cat "$D/svc.err" >&2 || true
  exit 1
}

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
  --socket "$RUNTIME_ST/context.sock" \
  --token-file "$RUNTIME_ST/token" --role edit --work "$WORK" \
  --exit-after-ready --script "$S/main.txt" \
  --ppm-step-dir "$STEPS" --ppm "$D/final.ppm" \
  --width 800 --height 400 --theme dark \
  >"$D/host.out" 2>"$D/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 283 host exited $rc" >&2
  cat "$D/host.out" "$D/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D/host.err" || {
  echo "test: 283 host missing ready stage" >&2
  cat "$D/host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$D/host.out"; then
  echo "test: 283 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D/host.out"; then
  echo "test: 283 saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D/host.out" >&2 || true
  exit 1
fi

M="$D/host.out"
has_re "$M" '^info host_cursor kind=pointer ' "split icon hover cursor pointer"
has_re "$M" '^info host_cursor kind=default ' "split icon hover-off default cursor"
has_re "$M" '^info host_tooltip visible=1 kind=command text="split" ' "split icon hover tooltip"
has_re "$M" '^info split_control action=easy-split branch=split source=pointer ok=1 x=622\.00 y=3\.00 w=22\.00 h=18\.00$' "split default click geometry"
has_re "$M" '^info split_control action=easy-split branch=max source=pointer ok=1 x=622\.00 y=3\.00 w=22\.00 h=18\.00$' "split max branch geometry"
has_re "$M" '^info split_control action=easy-split branch=max source=pointer ok=1 x=599\.7[0-9] y=3\.3[0-9] w=24\.75 h=20\.25$' "split zoomed click geometry"
has_re "$M" '^info host_easy_split command="easy split" branch=split panes_before=1 panes=2 ok=1 response_ok=1 result=ok ' "easy split single pane splits"
has_re "$M" '^info host_easy_split command="easy split" branch=max panes_before=2 panes=1 ok=1 response_ok=1 result=ok ' "easy split already split maximizes"
has_re "$M" '^info window_request .*op=pane .*"action":"split","orientation":"horizontal"' "horizontal pane split request"
has_re "$M" '^info window_request .*op=pane .*"action":"max"' "pane max request"
not_re "$M" '^info execute_overlay active=1' "split click does not open execute overlay"
not_re "$M" '^info paste_result .* source=pointer' "split click does not paste"
not_re "$M" '^info split_control .* ok=0 ' "split hit tests all ok"

node - "$M" "$D" <<'NODE'
const Fs = require('fs')
const path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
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
function stepPPM(step) {
  const l = lines.find(l => l.startsWith('info script_ppm step=' + step + ' '))
  if (!l) throw new Error('missing script_ppm step ' + step)
  return l.replace(/^.* path=/, '')
}
const final = readPPM(path.join(dir, 'final.ppm'))
const ink = countColor(final, [0x93, 0xa1, 0xa1], 622, 3, 644, 21)
if (ink < 12) {
  console.error('test: 283 top-bar split icon ink missing: ' + ink)
  process.exit(1)
}
const midInk = countColor(final, [0x93, 0xa1, 0xa1], 622, 11, 644, 14)
if (midInk < 8) {
  console.error('test: 283 top-bar split horizontal divider ink missing: ' + midInk)
  process.exit(1)
}
const hover = readPPM(stepPPM(3))
const off = readPPM(stepPPM(4))
if (Fs.readFileSync(stepPPM(3)).equals(Fs.readFileSync(stepPPM(4)))) {
  console.error('test: 283 split icon hover PPM unchanged')
  process.exit(1)
}
if (!eq(px(hover, 623, 4), [0x00, 0x2b, 0x36])) {
  console.error('test: 283 split icon hover background missing: ' +
    px(hover, 623, 4))
  process.exit(1)
}
if (!eq(px(off, 623, 4), [0x15, 0x41, 0x4b])) {
  console.error('test: 283 split icon non-hover background wrong: ' +
    px(off, 623, 4))
  process.exit(1)
}
console.log('  split icon ink=' + ink + ' midInk=' + midInk + ' PASS')
NODE

echo "test: PASS 283 top-bar Split icon"
