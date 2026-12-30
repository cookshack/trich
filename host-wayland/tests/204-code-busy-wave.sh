#!/bin/sh
set -eu

# shellcheck disable=SC1091
. "$(dirname "$0")/lib.sh"

# 204. Code busy status strip draws the real 🌊 emoji (U+1F30A) instead of the
# old procedural wave lines. With a color emoji font it renders in color; in
# minimal containers where the codepoint has no fallback face the primary glyph
# still uses the theme blue syntax/type accent (not plain text_primary grey).
# Idle OK status remains unchanged.
C204_DIR="$TMP/code204"
C204_RT="$C204_DIR/runtime"
C204_WORK="$C204_DIR/work"
C204_SOCK="$C204_RT/context.sock"
C204_TOKEN="$C204_RT/token"
C204_FIXTURE="$C204_DIR/busy.events.jsonl"
mkdir -p "$C204_RT" "$C204_WORK"
chmod 700 "$C204_RT"
printf 'package parser\n' >"$C204_WORK/parser.go"
cat >"$C204_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Busy wave","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Working"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C204_RT" --work "$C204_WORK" \
  --context-id ctx-host-code204 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C204_FIXTURE" \
  >"$C204_DIR/svc.out" 2>"$C204_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C204_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 204 service exited early" >&2
    cat "$C204_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C204_SOCK" ] || {
  echo "test: 204 service socket missing" >&2
  cat "$C204_DIR/svc.err" >&2 || true
  exit 1
}
C204_TOKEN_VALUE=$(cat "$C204_TOKEN")
printf 'focus ses_main\n' >"$C204_DIR/script.txt"
for name in dark modern-dark; do
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$C204_SOCK" --token-file "$C204_TOKEN" --role edit \
    --exit-after-ready --script "$C204_DIR/script.txt" \
    --theme "$name" --ppm "$C204_DIR/$name.ppm" --width 800 --height 400 \
    --no-syntax >"$C204_DIR/$name.out" 2>"$C204_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 204 host $name exited $rc" >&2
    cat "$C204_DIR/$name.out" "$C204_DIR/$name.err" >&2 || true
    exit 1
  fi
  if grep -q 'response_ok=0' "$C204_DIR/$name.out"; then
    echo "test: 204 host $name rejected script" >&2
    grep 'script_step .*response_ok=0' "$C204_DIR/$name.out" >&2 || true
    exit 1
  fi
done
node - "$C204_DIR" <<'NODE'
const fs = require('fs')
const dir = process.argv[2]
function fail(m) { console.error('test: 204 ' + m); process.exit(1) }
function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM ' + file)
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
  return { w, h, data: d.subarray(pos) }
}
const cases = [
  { name: 'dark', blue: [ 0x26, 0x8b, 0xd2 ], old: [ 0x93, 0xa1, 0xa1 ] },
  { name: 'modern-dark', blue: [ 0x56, 0xd4, 0xdd ], old: [ 0xc9, 0xd1, 0xd9 ] },
]
for (const c of cases) {
  const out = fs.readFileSync(`${dir}/${c.name}.out`, 'utf8')
  const vp = out.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!vp) fail(c.name + ' missing viewport')
  const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5]), top = Number(vp[6])
  const panes = [ ...out.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
  const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
  if (!p) fail(c.name + ' missing active pane')
  const px = Number(p[1]), py = Number(p[2]), prows = Number(p[4]), vprows = Number(p[6])
  const hasChrome = prows > 1 && vprows < prows ? 1 : 0
  const margin = 0 * scale
  const textX0 = margin + px * cell + 4 * scale
  // Busy fixture rows: 0 text, 1 text-meta, 2 status (🌊 emoji at left).
  const statusRow = 2
  const y0 = Math.round(top + (py + hasChrome + statusRow) * lineH)
  const y1 = Math.round(top + (py + hasChrome + statusRow + 1) * lineH)
  const x0 = Math.floor(textX0)
  const x1 = Math.floor(textX0 + 2 * lineH)
  const im = readPPM(`${dir}/${c.name}.ppm`)
  const eq = (p, col) => p[0] === col[0] && p[1] === col[1] && p[2] === col[2]
  const colorFallback = /^info font_fallback .* color=1 path=.+$/m.test(out)
  const freq = new Map()
  let blue = 0, old = 0, blueDominant = 0
  for (let y = y0; y < y1; y++) {
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      const p = [ im.data[i], im.data[i + 1], im.data[i + 2] ]
      const k = p.join(',')
      freq.set(k, (freq.get(k) || 0) + 1)
      if (eq(p, c.blue)) blue++
      if (eq(p, c.old)) old++
      if (p[2] > p[0] + 20) blueDominant++
    }
  }
  let bgKey = '', bgN = 0
  for (const [ k, n ] of freq) if (n > bgN) { bgN = n; bgKey = k }
  const bg = bgKey.split(',').map(Number)
  let ink = 0
  for (const [ k, n ] of freq) if (k !== bgKey) ink += n
  if (ink < 20) fail(c.name + ' Code busy wave emoji has no visible ink: ink=' + ink)
  if (old !== 0) fail(c.name + ' Code busy wave still uses old text_primary grey: old=' + old)
  if (colorFallback) {
    if (blueDominant < 10)
      fail(c.name + ' Code busy 🌊 color emoji is not blue-ish: blueDominant=' + blueDominant)
  } else {
    if (blue < 10)
      fail(c.name + ' Code busy 🌊 monochrome fallback is not theme blue accent: blue=' + blue)
  }
  console.log('  Code busy 🌊 ' + (colorFallback ? 'color emoji' : 'monochrome/theme-blue') +
              ' assertions PASS (ink=' + ink + ', blue=' + blue + ', blueDominant=' + blueDominant + ')')
}
NODE
if grep -Fq "$C204_TOKEN_VALUE" "$C204_DIR"/*.out "$C204_DIR"/*.err \
   "$C204_DIR"/svc.* 2>/dev/null; then
  echo "test: 204 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$C204_SOCK" --token-file "$C204_TOKEN" \
    --role command --session ses_c204_quit \
    >"$C204_DIR/quit.out" 2>"$C204_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 204 service quit exit want 0 got $rc" >&2
  cat "$C204_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$C204_SOCK" ] && [ ! -e "$C204_TOKEN" ] || {
  echo "test: 204 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 204 Code busy wave emoji under Weston"
