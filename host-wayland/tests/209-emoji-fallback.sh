#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 209. Missing-glyph font fallback: the default DejaVu Sans Mono primary face
# lacks most emoji codepoints; the renderer lazily resolves a fallback face via
# fontconfig (color emoji font first when installed, otherwise a symbol face),
# then renders the glyph in the 2-cell logical box instead of leaving .notdef
# tofu squares. Renders a wide emoji resolved by a fallback next to a wide
# emoji that may only be covered by an optional color-emoji font and checks the
# fallback log plus distinct, non-empty glyph ink in both 2-cell boxes.
EM_DIR="$TMP/emoji-fallback"
EM_TEXT=$(printf 'A\360\237\230\200B \360\237\232\200')
mkdir -p "$EM_DIR"

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --text "$EM_TEXT" --width 800 --height 400 --exit-after-ready \
  --ppm "$EM_DIR/emoji.ppm" >"$EM_DIR/out" 2>"$EM_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 209 emoji host exited $rc" >&2
  cat "$EM_DIR/out" "$EM_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$EM_DIR/err" || {
  echo "test: 209 emoji host missing ready stage" >&2
  cat "$EM_DIR/out" "$EM_DIR/err" >&2 || true
  exit 1
}
grep -Eq '^info font_fallback index=0 color=[01] path=.+' "$EM_DIR/out" || {
  echo "test: 209 fallback font not loaded/logged" >&2
  grep -E 'font_file|font_fallback|glyph_fallback' "$EM_DIR/out" >&2 || true
  exit 1
}
if grep -Eq '^info font_fallback .*path=.*/(DejaVuSansMono|DejaVuSansMono-Bold)\.ttf$' "$EM_DIR/out"; then
  echo "test: 209 primary font loaded as its own fallback" >&2
  grep 'font_fallback' "$EM_DIR/out" >&2 || true
  exit 1
fi

node - "$EM_DIR/out" "$EM_DIR/emoji.ppm" <<'NODE'
const fs = require('fs')
const out = fs.readFileSync(process.argv[2], 'utf8')
const ppm = fs.readFileSync(process.argv[3])
const vm = out.match(/^info viewport .*scale=([0-9]+) cell=([0-9.]+) line_h=([0-9]+)/m)
const gm = out.match(/^info gutter .*text_x0=([0-9]+) top=([0-9]+)/m)
if (!vm || !gm) { console.error('test: 209 missing viewport/gutter metrics'); process.exit(1) }
const scale = Number(vm[1])
const cell = Number(vm[2])
const lineH = Number(vm[3])
const tx = Number(gm[1])
const top = Number(gm[2])
let pos = 0
function tok() {
  while (pos < ppm.length && [ 10, 13, 32, 9 ].includes(ppm[pos])) pos++
  const s = pos
  while (pos < ppm.length && ppm[pos] > 32) pos++
  return ppm.toString('ascii', s, pos)
}
if (tok() !== 'P6') { console.error('test: 209 PPM magic'); process.exit(1) }
const w = Number(tok())
const h = Number(tok())
if (Number(tok()) !== 255) { console.error('test: 209 PPM maxval'); process.exit(1) }
if (ppm[pos] === 13 && ppm[pos + 1] === 10) pos += 2
else pos++
const data = ppm.subarray(pos)
if (data.length !== w * h * 3) { console.error('test: 209 PPM size'); process.exit(1) }
function rgb(x, y) {
  const i = (y * w + x) * 3
  return [ data[i], data[i + 1], data[i + 2] ]
}
const bg = rgb(w - 1, 1)
function diff(a, b) { return Math.abs(a[0] - b[0]) + Math.abs(a[1] - b[1]) + Math.abs(a[2] - b[2]) }
function ink(x, y) { return diff(rgb(x, y), bg) > 20 }
function cellMask(col, width) {
  const x0 = Math.floor(tx + col * cell)
  const x1 = Math.ceil(tx + (col + width) * cell)
  const y0 = top
  const y1 = Math.min(h, top + lineH)
  let n = 0
  const bits = []
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const k = ink(x, y)
      if (k) n++
      bits.push(k ? '1' : '0')
    }
  return { n, bits: bits.join('') }
}
// Text cells: A(0) U+1F600 emoji(1,2 cells) B(3) space(4) U+1F680(5,2 cells)
const face = cellMask(1, 2)
const rocket = cellMask(5, 2)
if (face.n < 8) {
  console.error('test: 209 fallback emoji cell has no ink: ' + face.n)
  process.exit(1)
}
if (rocket.n < 8) {
  console.error('test: 209 second emoji cell has no ink: ' + rocket.n)
  process.exit(1)
}
// In the minimal container font set, U+1F600 comes from the DejaVu Sans
// fallback while U+1F680 stays a primary .notdef box; with a color emoji font
// both come from color glyphs. Either way the two different emoji must not
// produce the same tofu mask.
if (face.bits === rocket.bits) {
  console.error('test: 209 emoji cells have identical glyph masks (tofu fallback missing)')
  process.exit(1)
}
console.log('  emoji fallback ink cells=' + face.n + '/' + rocket.n)
NODE
echo "test: PASS emoji missing-glyph font fallback"
