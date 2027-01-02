#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 293. Code Overview attention rows share the aligned directory column with
# session rows: each attention row resolves its owning Code session work dir
# (independent of Code Overview's own current dir), renders the home-shortened
# tail-fit path in the same column and per-directory colour, supports open-link
# hover/hand cursor and open-dir click on path tokens (without activating the
# attention item), keeps separator/ellipsis no-op, and leaves attention row
# title/icon activation unchanged.

D293="$TMP/overview-attention-dirs"
D293_HOME="$D293/home"
D293_BASE="$D293_HOME/base-attention-long"
D293_A="$D293_HOME/a"
D293_B="$D293_HOME/b"
D293_C="$D293_HOME/c"
D293_RT="$D293/runtime"
D293_SOCK="$D293_RT/context.sock"
D293_TOKEN="$D293_RT/token"
D293_FIC="$D293/sessions.events.jsonl"
D293_SECRET="D293_ATTN_DIR_SECRET_5e1b"
mkdir -p "$D293_RT" "$D293_BASE" "$D293_A" "$D293_B" "$D293_C"
chmod 700 "$D293_RT"
printf 'base\n' >"$D293_BASE/note.txt"
printf 'a\n' >"$D293_A/a.txt"
printf 'b\n' >"$D293_B/b.txt"
printf 'c\n' >"$D293_C/c.txt"

cat >"$D293_FIC" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_base","title":"Base attention session","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_base"}}
{"type":"permission.asked","data":{"id":"perm_base","sessionID":"ses_base","action":"edit","resources":["note.txt"],"metadata":{"callID":"call_base"}}}
JSONL

HOME="$D293_HOME" TRICH_SECRET_TOKEN="$D293_SECRET" API_KEY="$D293_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D293_RT" --work "$D293_BASE" \
  --context-id ctx-host-293-attention-dirs --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D293_FIC" \
  --opencode-supervisor "$D293/does-not-exist" \
  >"$D293/svc.out" 2>"$D293/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D293_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 293: service exited early" >&2
    cat "$D293/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D293_SOCK" ] || {
  echo "test 293: service socket missing" >&2
  cat "$D293/svc.err" >&2 || true
  exit 1
}
D293_TOKEN_VALUE=$(cat "$D293_TOKEN")

run_host() {
  r_name=$1
  r_script=$2
  shift 2
  set +e
  HOME="$D293_HOME" TRICH_SECRET_TOKEN="$D293_SECRET" API_KEY="$D293_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$D293_SOCK" --token-file "$D293_TOKEN" --role edit \
    --work "$D293_BASE" --exit-after-ready --script "$r_script" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$D293/$r_name.out" 2>"$D293/$r_name.err"
  r_rc=$?
  set -e
  if [ "$r_rc" -ne 0 ]; then
    echo "test 293: host $r_name exited $r_rc" >&2
    cat "$D293/$r_name.out" "$D293/$r_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D293/$r_name.err" || {
    echo "test 293: host $r_name missing ready stage" >&2
    cat "$D293/$r_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D293/$r_name.out"; then
    echo "test 293: host $r_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$D293/$r_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D293/$r_name.out"; then
    echo "test 293: host $r_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$D293/$r_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D293/probe.txt" <<EOF2
open-dir $D293_A
command run code
key Enter
open-dir $D293_B
command run code
key Enter
open-dir $D293_C
command run code overview
attention-buffer status
EOF2
run_host probe "$D293/probe.txt"

D293_C="$D293_C" node - "$D293/probe.out" "$D293/dir.txt" "$D293/sep.txt" \
  "$D293/title.txt" <<'NODE'
const fs = require('fs')
const [ probeFile, dirScript, sepScript, titleScript ] =
  process.argv.slice(2)
const lines = fs.readFileSync(probeFile, 'utf8').split('\n')
function fail(m) { console.error('test 293 setup: ' + m); process.exit(1) }
function kv(l, k) {
  const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
function sv(l, k) {
  const m = l.match(new RegExp(' ' + k + '="([^"]*)"'))
  return m ? m[1] : ''
}
const layLine = lines.find(l => l.startsWith('info attention_buffer_layout '))
if (!layLine) fail('missing attention_buffer_layout')
const scale = kv(layLine, 'scale')
const cell = kv(layLine, 'cell_w')
const lineH = kv(layLine, 'line_h')
const padX = kv(layLine, 'pad_x')
const titleX = kv(layLine, 'title_x')
const titleCols = kv(layLine, 'title_cols')
const dirX = kv(layLine, 'dir_x')
const dirCols = kv(layLine, 'dir_cols')
const availCols = kv(layLine, 'avail_cols')
const titleStartCol = kv(layLine, 'title_start_col')
const contentY0 = kv(layLine, 'content_y0')
if (!(scale > 0 && cell > 0 && lineH > 0)) fail('bad layout metrics: ' + layLine)
if (!(dirCols > 0 && dirX > 0)) fail('missing dir column: ' + layLine)
if (dirX < titleX + titleCols * cell) fail('dir column overlaps content: ' + layLine)
if (titleCols !== availCols - dirCols - titleStartCol - 2)
  fail('content column does not use full remaining width: ' + layLine)
const rowLine = lines.find(l => l.startsWith('info attention_buffer_row ') &&
  / kind=permission /.test(l) && / id=perm_base /.test(l))
if (!rowLine) fail('missing attention row log')
const row = kv(rowLine, 'row')
if (!(row >= 0)) fail('bad attention row index: ' + rowLine)
const rowDirLine = lines.find(l => l.startsWith('info attention_buffer_row_dir ') &&
  / kind=permission /.test(l) && / id=perm_base /.test(l))
if (!rowDirLine) fail('missing attention row_dir log')
if (sv(rowDirLine, 'display') !== '~/base-attention-long')
  fail('attention dir display mismatch: ' + rowDirLine)
if (kv(rowDirLine, 'dir_x') !== dirX) fail('attention dir not aligned: ' + rowDirLine)
if (kv(rowDirLine, 'dir_cols') !== dirCols) fail('attention dir column mismatch: ' + rowDirLine)
if (sv(rowDirLine, 'fit') !== '~/base-attention-long')
  fail('expected full attention dir fit at 800px: ' + rowDirLine)
const sessionDirs = lines.filter(l => l.startsWith('info attention_buffer_dir ') &&
  / id=/.test(l))
if (sessionDirs.length < 3)
  fail('expected session dir rows for base/a/b, got ' + sessionDirs.length)
const sessionBase = sessionDirs.find(l => sv(l, 'display') === '~/base-attention-long')
if (!sessionBase) fail('missing session base dir row')
const rowColor = (rowLine.match(/ title_color=([0-9a-f]{6})\b/) || [])[1]
const dirColor = (sessionBase.match(/ color=([0-9a-f]{6})\b/) || [])[1]
const rowHash = (rowLine.match(/ dir_hash=([0-9a-f]{16})\b/) || [])[1]
const dirHash = (sessionBase.match(/ target_hash=([0-9a-f]{16})\b/) || [])[1]
if (!rowColor || rowColor !== dirColor)
  fail('attention row title colour does not match dir column colour: ' + rowColor + ' vs ' + dirColor)
if (!rowHash || rowHash !== dirHash)
  fail('attention row dir hash does not match session base dir hash')
for (const l of sessionDirs) {
  if (kv(l, 'dir_x') !== dirX) fail('session dir not aligned for attention grid: ' + l)
  if (kv(l, 'dir_cols') !== dirCols) fail('session dir col mismatch: ' + l)
}
const yCenter = ((contentY0 + row * lineH + lineH / 2) / scale).toFixed(3)
const display = '~/base-attention-long'
const comp = 'base-attention-long'
const idx = display.indexOf(comp)
const compX = ((dirX + (idx + comp.length / 2) * cell) / scale).toFixed(3)
const sepX = ((dirX + 1.5 * cell) / scale).toFixed(3)
const titlePosX = ((titleX + 1.5 * cell) / scale).toFixed(3)
const overviewDir = process.env.D293_C
fs.writeFileSync(dirScript, [
  'open-dir ' + overviewDir,
  'command run code overview',
  'pointer-move ' + compX + ' ' + yCenter,
  'cursor-probe ' + compX + ' ' + yCenter,
  'click-at ' + compX + ' ' + yCenter,
].join('\n') + '\n')
fs.writeFileSync(sepScript, [
  'open-dir ' + overviewDir,
  'command run code overview',
  'click-at ' + sepX + ' ' + yCenter,
].join('\n') + '\n')
fs.writeFileSync(titleScript, [
  'open-dir ' + overviewDir,
  'command run code overview',
  'pointer-move ' + titlePosX + ' ' + yCenter,
  'click-at ' + titlePosX + ' ' + yCenter,
].join('\n') + '\n')
NODE

run_host dir "$D293/dir.txt"
run_host sep "$D293/sep.txt"
run_host title "$D293/title.txt"

node - "$D293/dir.out" "$D293/sep.out" "$D293/title.out" \
  "$D293_BASE" "$D293_SECRET" <<'NODE'
const fs = require('fs')
const [ dirFile, sepFile, titleFile, base, secret ] = process.argv.slice(2)
function fail(m) { console.error('test 293: ' + m); process.exit(1) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function read(file) { return fs.readFileSync(file, 'utf8').split('\n') }
function has(lines, re, what) {
  if (!lines.some(l => re.test(l))) {
    console.error(lines.filter(l => /^(info attention|info window_request|info script_step|info host_tooltip|info host_cursor)/.test(l)).join('\n'))
    fail(what + ' missing: ' + re)
  }
}
function no(lines, re, what) {
  if (lines.some(l => re.test(l))) fail(what + ' unexpectedly present: ' + re)
}
{
  const lines = read(dirFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'attention dir hover open link')
  has(lines, /^info host_cursor kind=pointer .* source=probe /,
      'attention dir hand cursor')
  has(lines, /^info attention_dir_click action=navigate source=pointer session=- row_kind=attention row_id=perm_base segment=[0-9]+ target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'attention dir navigate log')
  has(lines, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(base) + '","replace":true$'),
      'attention dir open-dir request')
  has(lines, /^info script_step index=5 command=click-at .* active_kind=listing active_title="Dir /,
      'attention dir click switched pane to Dir')
  no(lines, /^info attention_buffer_activate /,
      'attention dir click activated attention row')
}
{
  const lines = read(sepFile)
  has(lines, /^info attention_dir_click action=none source=pointer session=- row_kind=attention row_id=perm_base segment=-1 reason=no_segment$/,
      'attention dir separator no-op')
  no(lines, /^info attention_dir_click action=navigate /,
      'attention dir separator navigated')
  no(lines, new RegExp('op=open-dir .*fields="path":"' + esc(base) + '","replace":true$'),
      'attention dir separator sent open-dir')
}
{
  const lines = read(titleFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="attention focus" /,
      'attention title hover attention focus')
  has(lines, /^info attention_buffer_activate .* kind=permission id=perm_base .* ok=1 .* source=pointer$/,
      'attention title click activates item')
  no(lines, /^info attention_dir_click action=navigate /,
      'attention title click navigated dir')
  no(lines, new RegExp('op=open-dir .*fields="path":"' + esc(base) + '","replace":true$'),
      'attention title click sent open-dir')
}
for (const file of [ dirFile, sepFile, titleFile ]) {
  const text = fs.readFileSync(file, 'utf8')
  if (text.includes(secret)) fail(file + ' leaked secret')
  for (const l of read(file)) {
    if (!l.startsWith('info host_tooltip ')) continue
    if (/text="[^"]*\//.test(l))
      fail('host_tooltip text carried a path: ' + l)
  }
}
NODE
# Narrow pane: the attention row directory shares the tail-fit ellipsis column.
cat >"$D293/narrow-probe.txt" <<EOF2
open-dir $D293_C
command run code overview
attention-buffer status
EOF2
run_host narrow-probe "$D293/narrow-probe.txt" --width 280
node - "$D293/narrow-probe.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test 293 narrow: ' + m); process.exit(1) }
function sv(l, k) {
  const m = l.match(new RegExp(' ' + k + '="([^"]*)"'))
  return m ? m[1] : ''
}
const rowDirLine = lines.find(l => l.startsWith('info attention_buffer_row_dir ') &&
  / kind=permission /.test(l) && / id=perm_base /.test(l))
if (!rowDirLine) fail('missing narrow attention row_dir log')
const display = sv(rowDirLine, 'display')
const fit = sv(rowDirLine, 'fit')
if (display !== '~/base-attention-long')
  fail('narrow attention display changed: ' + display)
if (!fit.includes('\u2026')) fail('expected tail ellipsis: ' + fit)
if (!fit.endsWith('long'))
  fail('rightmost attention dir tail missing: ' + fit)
NODE
if grep -Fq "$D293_TOKEN_VALUE" "$D293"/*.out "$D293"/*.err "$D293"/svc.* 2>/dev/null; then
  echo "test 293: capability token leaked into output/log" >&2
  exit 1
fi
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 293 Code Overview aligns clickable dirs on attention rows"
