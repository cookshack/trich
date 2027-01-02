#!/bin/sh
# shellcheck disable=SC1091
# weight: 1200
set -eu

. "$(dirname "$0")/lib.sh"

# 292. Code Overview attention rows use semantic kind colours for their glyph
# (permission/question/tool-error/error/ready) and the same stable
# per-directory colour as the Sessions rows for a row's owning Code session
# work dir, while keeping the selected-row fill and message text readable.

D292="$TMP/overview-attention-colors"
D292_RT="$D292/runtime"
D292_WORK="$D292/work"
D292_SOCK="$D292_RT/context.sock"
D292_TOKEN="$D292_RT/token"
D292_FIC="$D292/attention.events.jsonl"
D292_SECRET="D292_ATTN_COLOR_SECRET_e19c"
mkdir -p "$D292_RT" "$D292_WORK"
chmod 700 "$D292_RT"
printf 'package parser\n' >"$D292_WORK/parser.go"

cat >"$D292_FIC" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_perm","title":"Permission session","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_perm"}}
{"type":"permission.asked","data":{"id":"perm_1","sessionID":"ses_perm","action":"edit","resources":["parser.go"],"metadata":{"callID":"call_1"}}}
{"type":"form.created","data":{"sessionID":"ses_perm","form":{"id":"form_1","title":"Choose scope","fields":[{"key":"scope","title":"Scope","description":"Which files?","type":"select","options":[{"value":"all","label":"All"}]}]}}}
{"type":"session.created","data":{"sessionID":"ses_ready","title":"Ready session","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_ready"}}
{"type":"session.text.ended","data":{"sessionID":"ses_ready","assistantMessageID":"msg_ready","ordinal":0,"text":"Finished the turn."}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_ready"}}
{"type":"session.created","data":{"sessionID":"ses_tool","title":"Tool failure","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_tool"}}
{"type":"session.tool.called","data":{"sessionID":"ses_tool","assistantMessageID":"msg_tool","id":"call_err","name":"bash","input":{"command":"false"}}}
{"type":"session.tool.failed","data":{"sessionID":"ses_tool","assistantMessageID":"msg_tool","id":"call_err","name":"bash","content":[{"type":"text","text":"command failed"}],"error":{"message":"exit 1"}}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_tool"}}
{"type":"session.created","data":{"sessionID":"ses_error","title":"Error session","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_error"}}
{"type":"session.execution.failed","data":{"sessionID":"ses_error","error":{"message":"provider failed"}}}
JSONL

HOME="$D292" TRICH_SECRET_TOKEN="$D292_SECRET" API_KEY="$D292_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D292_RT" \
  --work "$D292_WORK" --context-id ctx-host-292-attn-colors --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D292_FIC" \
  --opencode-supervisor "$D292/does-not-exist" \
  >"$D292/svc.out" 2>"$D292/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D292_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 292: service exited early" >&2
    cat "$D292/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D292_SOCK" ] || {
  echo "test 292: service socket missing" >&2
  cat "$D292/svc.err" >&2 || true
  exit 1
}
D292_TOKEN_VALUE=$(cat "$D292_TOKEN")

cat >"$D292/script.txt" <<'EOF2'
key A-g o
attention-buffer status
EOF2

set +e
HOME="$D292" TRICH_SECRET_TOKEN="$D292_SECRET" API_KEY="$D292_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$D292_SOCK" --token-file "$D292_TOKEN" --role edit \
  --work "$D292_WORK" --exit-after-ready --script "$D292/script.txt" \
  --ppm "$D292/overview.ppm" --width 800 --height 400 --no-syntax \
  --theme dark >"$D292/host.out" 2>"$D292/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 292: host exited $rc" >&2
  cat "$D292/host.out" "$D292/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D292/host.err" || {
  echo "test 292: host missing ready stage" >&2
  cat "$D292/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D292/host.out"; then
  echo "test 292: host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$D292/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D292/host.out"; then
  echo "test 292: host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$D292/host.out" >&2 || true
  exit 1
fi

node - "$D292/host.out" "$D292/overview.ppm" <<'NODE'
const fs = require('fs')
const [ outFile, ppmFile ] = process.argv.slice(2)
function fail(m) { console.error('test 292: ' + m); process.exit(1) }
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const layLine = lines.find(l => l.startsWith('info attention_buffer_layout '))
if (!layLine) fail('missing attention_buffer_layout')
const domainLine = lines.find(l => l.startsWith('info service_domain '))
if (!domainLine) fail('missing service_domain')
if (!/ attention=5 sessions=4 permission=1 question=1 tool_error=1 error=1 ready=1($| )/.test(domainLine))
  fail('fixture attention counts unexpected: ' + domainLine)
function kv(l, k) {
  const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
const padX = kv(layLine, 'pad_x')
const cell = kv(layLine, 'cell_w')
const lineH = kv(layLine, 'line_h')
const contentY0 = kv(layLine, 'content_y0')
const titleStartCol = kv(layLine, 'title_start_col')
const scale = kv(layLine, 'scale')
if (!(padX > 0 && cell > 0 && lineH > 0 && scale > 0 && titleStartCol >= 3))
  fail('bad layout geometry: ' + layLine)
if (titleStartCol !== 3) fail('unexpected attention title column: ' + titleStartCol)
const rows = lines.filter(l => l.startsWith('info attention_buffer_row '))
if (rows.length !== 5) fail('expected 5 attention row colour logs, got ' + rows.length)
const expectedKindColor = {
  permission: 'b58900', // SYN_CONSTANT (dark)
  question: '268bd2',   // SYN_TYPE
  'tool-error': 'dc322f', // SYN_ERROR
  error: 'dc322f',      // SYN_ERROR
  ready: '859900',      // SYN_STRING
}
const byKind = {}
function fv(l, k) {
  const m = l.match(new RegExp(' ' + k + '=([0-9a-f]{6})\\b'))
  return m ? m[1] : ''
}
for (const l of rows) {
  const kind = (l.match(/ kind=(\S+) /) || [])[1]
  const id = (l.match(/ id=(\S+) /) || [])[1]
  const icon = fv(l, 'icon_color')
  const title = fv(l, 'title_color')
  const source = (l.match(/ title_source=(\S+) /) || [])[1]
  const hash = (l.match(/ dir_hash=([0-9a-f]{16})\b/) || [])[1]
  if (!kind || !id) fail('bad attention row log: ' + l)
  if (!icon || !title || source !== 'dir' || !hash)
    fail('attention row missing colour/dir metadata: ' + l)
  if (expectedKindColor[kind] !== icon)
    fail('kind ' + kind + ' icon colour ' + icon + ' != ' + expectedKindColor[kind])
  if (byKind[kind]) fail('duplicate attention kind row ' + kind)
  byKind[kind] = {
    row: kv(l, 'row'), id, icon, title, hash,
  }
}
for (const kind of Object.keys(expectedKindColor)) {
  if (!byKind[kind]) fail('missing attention row kind ' + kind)
}
// Every attention row's title uses its owning session work dir colour, and
// that colour/hash matches the Sessions directory row for the same dir.
const dirs = lines.filter(l => l.startsWith('info attention_buffer_dir '))
if (dirs.length !== 4) fail('expected 4 session dir rows, got ' + dirs.length)
const dir0 = dirs[0]
const dirColor = (dir0.match(/ color=([0-9a-f]{6})\b/) || [])[1]
const dirHash = (dir0.match(/ target_hash=([0-9a-f]{16})\b/) || [])[1]
if (!dirColor || !dirHash) fail('session dir colour/hash missing: ' + dir0)
for (const kind of Object.keys(byKind)) {
  const r = byKind[kind]
  if (r.title !== dirColor)
    fail(kind + ' title colour ' + r.title + ' != session dir colour ' + dirColor)
  if (r.hash !== dirHash)
    fail(kind + ' dir hash ' + r.hash + ' != session dir hash ' + dirHash)
  for (const d of dirs) {
    const c = (d.match(/ color=([0-9a-f]{6})\b/) || [])[1]
    if (c !== dirColor) fail('session dir colours diverged: ' + c + ' vs ' + dirColor)
  }
}
// PPM evidence: each kind glyph row renders pixels of its semantic colour and
// each title row renders its directory colour within the computed row box.
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
const im = readPPM(ppmFile)
function rgb(hex) {
  return [parseInt(hex.slice(0, 2), 16), parseInt(hex.slice(2, 4), 16),
          parseInt(hex.slice(4, 6), 16)]
}
// Count pixels close to a palette colour; thin glyphs (for example `!`) have
// antialiased stroke pixels around the core colour rather than exact RGB.
function countColor(x0, y0, x1, y1, color) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++) {
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const i = (y * im.w + x) * 3
      if (Math.abs(im.data[i] - color[0]) <= 32 &&
          Math.abs(im.data[i + 1] - color[1]) <= 32 &&
          Math.abs(im.data[i + 2] - color[2]) <= 32) n++
    }
  }
  return n
}
for (const kind of Object.keys(byKind)) {
  const r = byKind[kind]
  const y0 = contentY0 + r.row * lineH
  const y1 = y0 + lineH
  const iconX0 = padX
  const iconX1 = Math.round(padX + 2 * cell)
  const titleX0 = Math.round(padX + titleStartCol * cell)
  const titleX1 = Math.round(padX + (titleStartCol + 12) * cell)
  const iconInk = countColor(iconX0, y0, iconX1, y1, rgb(r.icon))
  const titleInk = countColor(titleX0, y0, titleX1, y1, rgb(r.title))
  if (iconInk < 3)
    fail(kind + ' glyph colour ink missing in PPM (' + iconInk + ')')
  if (titleInk < 12)
    fail(kind + ' title colour ink missing in PPM (' + titleInk + ')')
}
console.log('  Code Overview attention row kind/dir colours PASS')
NODE

if grep -Fq "$D292_TOKEN_VALUE" "$D292"/*.out "$D292"/*.err "$D292"/svc.* 2>/dev/null; then
  echo "test 292: capability token leaked" >&2
  exit 1
fi
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 292 Code Overview attention rows use kind and directory colours"
