#!/bin/sh
# weight: 3200
# 284: top-bar Attention control is always present, plain when no pending
# attention and red while pending; clicking advances like A-g n when pending
# and opens Code Overview when none remain; A-g n with no pending attention
# opens Code Overview instead of yelling.
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/topbar-attention284"
S="$D/scripts"
FIX="$D/attention.events.jsonl"
mkdir -p "$S" "$D/runtime" "$D/work" "$D/steps"
chmod 700 "$D/runtime"
printf 'package parser\n' >"$D/work/parser.go"

cat >"$FIX" <<'EOF'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Fix parser","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"permission.asked","data":{"id":"perm_1","sessionID":"ses_main","action":"edit","resources":["parser.go"],"metadata":{"callID":"call_1"}}}
EOF

cat >"$S/main.txt" <<'SCRIPT'
key A-g n
click-control attention
code-answer ses_main once
attention list
click-control attention
key A-g n
SCRIPT

"$GO_WRAPPER" --service socket --runtime-dir "$D/runtime" \
  --work "$D/work" --context-id ctx-host-topbar-attn --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$FIX" \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 284 service exited early" >&2
    cat "$D/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D/runtime/context.sock" ] || {
  echo "test: 284 service socket missing" >&2
  cat "$D/svc.err" >&2 || true
  exit 1
}

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$D/runtime/context.sock" \
  --token-file "$D/runtime/token" --role edit --exit-after-ready \
  --script "$S/main.txt" --ppm-step-dir "$D/steps" \
  --ppm "$D/final.ppm" --width 800 --height 400 --theme dark \
  >"$D/host.out" 2>"$D/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 284 host exited $rc" >&2
  cat "$D/host.out" "$D/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D/host.err" || {
  echo "test: 284 host missing ready stage" >&2
  cat "$D/host.err" >&2 || true
  exit 1
}
if grep -q '^info service_response .*ok=0' "$D/host.out"; then
  echo "test: 284 host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$D/host.out" >&2 || true
  exit 1
fi

OUT="$D/host.out"
fail() { echo "test: 284 $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

has_re "$OUT" '^info service_domain attention=1 ' "initial pending attention log missing"
has_re "$OUT" '^info service_domain attention=0 ' "cleared attention log missing"
# Steps 1-2: pending attention -> A-g n and icon click both send attention next.
[ "$(grep -c '^info window_request .*op=attention .*"action":"next"' "$OUT")" -eq 2 ] ||
  fail 'pending attention A-g n/icon did not send exactly two attention next requests'
has_re "$OUT" '^info attention_control action=next source=pointer ok=1 count=1 x=572\.00 y=3\.00 w=22\.00 h=18\.00$' \
  "red attention icon click geometry missing"
# Steps 5-6: no pending attention -> icon click and A-g n open Code Overview,
# with no attention request and no yell.
has_re "$OUT" '^info attention_control action=open source=pointer ok=1 count=0 x=572\.00 y=3\.00 w=22\.00 h=18\.00$' \
  "plain attention icon click geometry missing"
# Only the explicit attention list after clearing plus the two pending next
# requests; the post-answer icon click and A-g n send no attention request.
[ "$(grep -c '^info window_request .*op=attention ' "$OUT")" -eq 3 ] ||
  fail 'unexpected attention request count (want 2 next + 1 explicit list)'
not_re "$OUT" '^info window_request .*op=attention .*"action":"(focus|prev)"' \
  "unexpected focus/prev attention request"
not_re "$OUT" '^info host_yell ' "no-pending A-g n yelled"
# A-g n fallback opens (and then reuses) the Code Overview builtin buffer.
has_re "$OUT" '^info attention_buffer_open ok=1 active=1 .* total=0 selection=0 scroll=0 reused=0 source=command$' \
  "first Code Overview open missing"
has_re "$OUT" '^info attention_buffer_open ok=1 active=1 .* total=0 selection=0 scroll=0 reused=1 source=command$' \
  "second Code Overview open (reuse) missing"
# Exactly the two post-answer opens: icon click then A-g n.
[ "$(grep -c '^info attention_buffer_open ok=1 active=1 ' "$OUT")" -eq 2 ] ||
  fail 'post-answer Code Overview opens missing/extra'

node - "$D/steps" <<'NODE'
const Fs = require('fs'), path = require('path')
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
// Attention slot at 800x400 without a clock: x=572..594, y=3..21.
function stats(im) {
  const bg = px(im, 567, 12)
  let nonbg = 0, red = 0, plain = 0
  for (let y = 3; y < 21; y++) for (let x = 572; x < 594; x++) {
    const c = px(im, x, y)
    if (!eq(c, bg)) {
      nonbg++
      if (c[0] > c[1] + 40 && c[0] > c[2] + 40) red++
      else if (Math.abs(c[0] - c[1]) < 40) plain++
    }
  }
  return { nonbg, red, plain }
}
const redStep = readPPM(path.join(dir, 'step-02.ppm'))
const plainStep = readPPM(path.join(dir, 'step-05.ppm'))
const rs = stats(redStep), ps = stats(plainStep)
if (rs.red < 10) { console.error('test: 284 red attention dot ink missing: ' + JSON.stringify(rs)); process.exit(1) }
if (ps.nonbg < 10 || ps.plain < 10 || ps.red !== 0) {
  console.error('test: 284 plain attention dot ink missing/wrong: ' + JSON.stringify(ps))
  process.exit(1)
}
console.log('  topbar attention red=' + rs.red + ' plain=' + ps.plain)
NODE

echo "test: PASS 284 topbar attention always visible/red-pending/plain-next-click/overview"
