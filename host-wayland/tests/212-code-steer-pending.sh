#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 212. Bred parity pending steer: a queued/steer inbox prompt renders as a
# normal right-aligned user message with a user-meta date line carrying the
# hourglass pending icon (never the legacy "Queued: " text prefix).
C212_DIR="$TMP/code212"
C212_RT="$C212_DIR/runtime"
C212_WORK="$C212_DIR/work"
C212_SOCK="$C212_RT/context.sock"
C212_TOKEN="$C212_RT/token"
C212_FIXTURE="$C212_DIR/steer.events.jsonl"
C212_STEPS="$C212_DIR/steps"
mkdir -p "$C212_RT" "$C212_WORK" "$C212_STEPS"
chmod 700 "$C212_RT"
printf 'package parser\n' >"$C212_WORK/parser.go"
cat >"$C212_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Steer pending","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_steer","delivery":"steer","item":{"type":"user","payload":{"text":"Steer pending message"}}},"created":1700000000000}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C212_RT" \
  --work "$C212_WORK" --context-id ctx-host-code212 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C212_FIXTURE" \
  >"$C212_DIR/svc.out" 2>"$C212_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C212_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 212 service exited early" >&2
    cat "$C212_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C212_SOCK" ] || {
  echo "test: 212 service socket missing" >&2
  cat "$C212_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$C212_DIR/script.txt" <<'EOF'
focus ses_main
code-row select queued:inbox_steer
code-row select queued:inbox_steer:meta
pointer-move 10 10
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C212_SOCK" --token-file "$C212_TOKEN" --role edit \
  --exit-after-ready --script "$C212_DIR/script.txt" \
  --ppm-step-dir "$C212_STEPS" --ppm "$C212_DIR/steer.ppm" \
  --width 800 --height 400 --no-syntax \
  >"$C212_DIR/out" 2>"$C212_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 212 host exited $rc" >&2
  cat "$C212_DIR/out" "$C212_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C212_DIR/err" || {
  echo "test: 212 host missing ready stage" >&2
  cat "$C212_DIR/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$C212_DIR/out"; then
  echo "test: 212 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$C212_DIR/out" >&2 || true
  exit 1
fi
node - "$C212_DIR/out" "$C212_DIR/steer.ppm" <<'NODE'
const fs = require('fs')
const [ outFile, ppmFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: 212 ' + m); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing: ' + JSON.stringify(lines.filter(l => /service_row|service_external|host_key/.test(l)).slice(-8)))
}
// Service rows expose normal user + user-meta rows for the pending steer.
one(/^info service_row .* row=0 row_id=queued:inbox_steer kind=user cells=1 actions=0 .* text="Steer pending message"$/, 'pending steer user row')
one(/^info service_row .* row=1 row_id=queued:inbox_steer:meta kind=user-meta cells=1 actions=0 .* text=""$/, 'pending steer user-meta row')
if (/Queued:|queued-prompt/.test(text))
  fail('legacy Queued text/kind leaked: ' + JSON.stringify(lines.filter(l => /Queued:|queued-prompt/.test(l)).slice(0, 5)))

const buf = fs.readFileSync(ppmFile)
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
if (tok() !== 'P6') fail('bad PPM')
const W = Number(tok()), H = Number(tok())
tok()
pos += buf[pos] === 13 ? 2 : 1
const data = buf.subarray(pos)
function px(x, y) {
  const i = (y * W + x) * 3
  return [ data[i], data[i + 1], data[i + 2] ]
}
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) fail('missing viewport geometry')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
const contentTop = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) fail('missing active pane geometry')
const px0 = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const mlm = text.match(/^info host_modeline .* row_h=(\d+)/m)
const mlExtra = mlm ? Math.max(0, Number(mlm[1]) - lineH) : 0
const contentTopY = contentTop + (py + hasChrome) * lineH + mlExtra
const margin = 0 * scale
const textX0 = margin + px0 * cell + 21 * scale
const textX1 = margin + (px0 + pcols) * cell
const metaScale = 0.9
const right = textX1 - scale - (3 + 8) * scale
// Pending prefix is "⏳ ⚡build  " (10 cols) + 8-col timestamp = 18 cols.
const lineW = 18 * cell * metaScale
let lineX = right - lineW
if (lineX < textX0) lineX = textX0
const metaY0 = Math.round(contentTopY + 1 * lineH)
const metaY1 = Math.round(contentTopY + 2 * lineH)
const hourX0 = Math.floor(lineX + 1 * scale)
const hourX1 = Math.ceil(lineX + 1.3 * cell * metaScale)
const bg = [ 0, 43, 54 ]
const accent = [ 0x85, 0x99, 0x00 ]
let hourInk = 0, hourAccent = 0
for (let y = metaY0 + 1; y < metaY1 - 1 && y < H; y++) {
  for (let x = hourX0; x < hourX1 && x < W; x++) {
    const c = px(x, y)
    if (!same(c, bg)) {
      hourInk++
      if (same(c, accent)) hourAccent++
    }
  }
}
// Hourglass glyph ink must sit in the date line's pending slot; it must be
// drawn (not an empty reserved gap) in the user meta accent colour family.
if (hourInk < 4)
  fail('pending hourglass glyph missing on user-meta date line (ink=' + hourInk +
       ' x=' + hourX0 + '..' + hourX1 + ' y=' + metaY0 + '..' + metaY1 + ')')
if (hourAccent < 2)
  fail('pending hourglass glyph not drawn in user meta accent (accent=' + hourAccent +
       ' ink=' + hourInk + ')')
console.log('  pending steer user row + hourglass date-line icon assertions PASS')
NODE
check_ppm_ink "$C212_DIR/steer.ppm" 800 400 50
echo "test: PASS 212 pending steer renders as user message with hourglass date-line icon"
