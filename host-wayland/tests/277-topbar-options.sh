#!/bin/sh
# shellcheck disable=SC1091
# weight: 4200
# 277: top-bar Options gear icon. Covers presence/ink, hover background,
# hover tooltip/cursor, click opens the Options overlay through the existing
# `options` command without falling through to execute/paste, script
# click-control, font-zoom geometry/ink growth, and safe logs.
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/topbar-options277"
S="$D/scripts"
mkdir -p "$S" "$D/steps"

fail() { echo "test: 277 options gear $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

cat >"$S/main.txt" <<'SCRIPT'
pointer-enter 608 12
pointer-move 608 12
pointer-move 10 10
pointer-move 608 12
click-at 608 12
options status
key Escape
options status
click-control options
options status
key Escape
key C-=
key C-=
click-control options
options status
key Escape
key C--
key C--
click-control options
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
  --exit-after-ready --work "$D" --text "core 277 options gear" \
  --script "$S/main.txt" --ppm-step-dir "$D/steps" --ppm "$D/final.ppm" \
  --width 800 --height 400 --theme dark \
  >"$D/host.out" 2>"$D/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 277 host exited $rc" >&2
  cat "$D/host.out" "$D/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D/host.err" || {
  echo "test: 277 host missing ready stage" >&2
  cat "$D/host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$D/host.out"; then
  echo "test: 277 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D/host.out" >&2 || true
  exit 1
fi

M="$D/host.out"
has_re "$M" '^info host_cursor kind=pointer ' "options gear hover cursor pointer"
has_re "$M" '^info host_cursor kind=default ' "options gear hover-off default cursor"
has_re "$M" '^info host_tooltip visible=1 kind=command text="options" ' "options gear hover tooltip"
has_re "$M" '^info options_control action=open source=pointer ok=1 x=597\.00 y=3\.00 w=22\.00 h=18\.00$' "options gear default click geometry"
has_re "$M" '^info host_command kind=execute command="options" source=pointer context=core ok=1 result=ok' "options gear click command"
has_re "$M" '^info options_open ok=1 active=1 .* source=command$' "options overlay opens from gear click"
has_re "$M" '^info options_status active=1 .* source=script$' "options overlay active after gear click"
has_re "$M" '^info options_status active=0 .* source=script$' "options overlay closes on Escape"
has_re "$M" '^info options_control action=open source=pointer ok=1 x=571\.6[0-9] y=3\.3[0-9] w=24\.75 h=20\.25$' "options gear zoomed click geometry"
not_re "$M" '^info options_control .* ok=0 ' "options gear hit tests all ok"
not_re "$M" '^info execute_overlay active=1' "options gear click does not open execute overlay"
not_re "$M" '^info paste_result .* source=pointer' "options gear click does not paste"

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
const ink = countColor(final, [0x93, 0xa1, 0xa1], 597, 3, 619, 21)
if (ink < 8) {
  console.error('test: 277 top-bar options gear ink missing: ' + ink)
  process.exit(1)
}
const hover = readPPM(stepPPM(2))
const off = readPPM(stepPPM(3))
if (Fs.readFileSync(stepPPM(2)).equals(Fs.readFileSync(stepPPM(3)))) {
  console.error('test: 277 options gear hover PPM unchanged')
  process.exit(1)
}
if (!eq(px(hover, 598, 4), [0x00, 0x2b, 0x36])) {
  console.error('test: 277 options gear hover background missing: ' +
    px(hover, 598, 4))
  process.exit(1)
}
if (!eq(px(off, 598, 4), [0x15, 0x41, 0x4b])) {
  console.error('test: 277 options gear non-hover background wrong: ' +
    px(off, 598, 4))
  process.exit(1)
}
// Zoomed step 14 (click-control after two C-=): gear slot moved to x=571.63.
const zoom = readPPM(stepPPM(14))
const zoomInk = countColor(zoom, [0x93, 0xa1, 0xa1], 571, 3, 597, 25)
if (zoomInk <= ink) {
  console.error('test: 277 zoomed options gear ink did not grow: ' +
    ink + ' -> ' + zoomInk)
  process.exit(1)
}
console.log('  options gear icon ink=' + ink + ' zoomed ink=' + zoomInk +
            ' PASS')
NODE

echo "test: PASS 277 top-bar Options gear icon"
