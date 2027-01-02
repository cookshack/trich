#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 271. Code Overview session rows use a real full-pane column grid (fixed
# glyph slot, content-sized directory column taken from actual home-shortened
# dirs, title/content column using all remaining pane width) and render session
# work dirs with the same tail-fit cleaning and clickable path links as modeline
# dirs: hover open-link overlay/hand cursor, click open-dir for each token
# (`~` -> HOME, component -> absolute prefix), separators non-link/no-op, row
# activation unchanged, narrow pane tail ellipsis, no workspace mutation or
# token/path leak in tooltip logs.

D271="$TMP/overview-session-dirs"
D271_HOME="$D271/home"
D271_WS="$D271_HOME/workspace"
D271_WORK="$D271_WS/alpha-proj"
D271_RT="$D271/runtime"
D271_SOCK="$D271_RT/context.sock"
D271_TOKEN="$D271_RT/token"
D271_FIC="$D271/sessions.events.jsonl"
D271_SECRET="D271_SESSION_DIR_SECRET_7c4e"
mkdir -p "$D271_RT" "$D271_WORK"
chmod 700 "$D271_RT"
printf 'note\n' >"$D271_WORK/note.txt"
printf 'ws\n' >"$D271_WS/other.txt"

cat >"$D271_FIC" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_short","title":"AA","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_short"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_short"}}
{"type":"session.created","data":{"sessionID":"ses_long","title":"A very long session title that uses the full remaining content column","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_long"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_long"}}
{"type":"session.created","data":{"sessionID":"ses_stopped","title":"BB stopped title","agent":"build"}}
{"type":"session.status","data":{"sessionID":"ses_stopped","status":{"type":"stopped"}}}
JSONL

HOME="$D271_HOME" TRICH_SECRET_TOKEN="$D271_SECRET" API_KEY="$D271_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D271_RT" --work "$D271_WORK" \
  --context-id ctx-host-271-overview-dirs --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D271_FIC" \
  --opencode-supervisor "$D271/does-not-exist" \
  >"$D271/svc.out" 2>"$D271/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D271_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 271: service exited early" >&2
    cat "$D271/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D271_SOCK" ] || {
  echo "test 271: service socket missing" >&2
  cat "$D271/svc.err" >&2 || true
  exit 1
}
D271_TOKEN_VALUE=$(cat "$D271_TOKEN")

run_host() {
  r_name=$1
  r_script=$2
  shift 2
  set +e
  HOME="$D271_HOME" TRICH_SECRET_TOKEN="$D271_SECRET" API_KEY="$D271_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$D271_SOCK" --token-file "$D271_TOKEN" --role edit \
    --work "$D271_WORK" --exit-after-ready --script "$r_script" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$D271/$r_name.out" 2>"$D271/$r_name.err"
  r_rc=$?
  set -e
  if [ "$r_rc" -ne 0 ]; then
    echo "test 271: host $r_name exited $r_rc" >&2
    cat "$D271/$r_name.out" "$D271/$r_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D271/$r_name.err" || {
    echo "test 271: host $r_name missing ready stage" >&2
    cat "$D271/$r_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D271/$r_name.out"; then
    echo "test 271: host $r_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$D271/$r_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D271/$r_name.out"; then
    echo "test 271: host $r_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$D271/$r_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D271/probe.txt" <<'EOF2'
open-dir .
command run code overview
attention-buffer status
pointer-move 10 10
EOF2
run_host probe "$D271/probe.txt"

node - "$D271/probe.out" "$D271/main.txt" "$D271/tilde.txt" \
  "$D271/sep.txt" "$D271/row.txt" <<'NODE'
const fs = require('fs')
const [ probeFile, mainScript, tildeScript, sepScript, rowScript ] =
  process.argv.slice(2)
const text = fs.readFileSync(probeFile, 'utf8')
function fail(m) { console.error('test 271 setup: ' + m); process.exit(1) }
const lines = text.split('\n')
const layLine = lines.find(l => l.startsWith('info attention_buffer_layout '))
if (!layLine) fail('missing attention_buffer_layout')
function kv(l, k) {
  const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
function sv(l, k) {
  const m = l.match(new RegExp(' ' + k + '="([^"]*)"'))
  return m ? m[1] : ''
}
const scale = kv(layLine, 'scale')
const cell = kv(layLine, 'cell_w')
const lineH = kv(layLine, 'line_h')
const dirX = kv(layLine, 'dir_x')
const titleX = kv(layLine, 'title_x')
const titleCols = kv(layLine, 'title_cols')
const dirCols = kv(layLine, 'dir_cols')
const availCols = kv(layLine, 'avail_cols')
const titleStartCol = kv(layLine, 'title_start_col')
const contentY0 = kv(layLine, 'content_y0')
if (!(scale > 0 && cell > 0 && lineH > 0)) fail('bad layout metrics: ' + layLine)
if (!(dirCols > 0 && dirX > 0)) fail('missing dir column: ' + layLine)
if (dirCols !== 22)
  fail('dir column should be sized to actual ~/workspace/alpha-proj width 22, got ' + dirCols)
if (titleCols !== availCols - dirCols - titleStartCol - 2)
  fail('title/content column should use all remaining pane width: ' + layLine)
if (dirX < titleX + titleCols * cell) fail('dir column overlaps title column: ' + layLine)
const dirs = lines.filter(l => l.startsWith('info attention_buffer_dir '))
if (dirs.length !== 3) fail('expected 3 session dir rows, got ' + dirs.length)
const byId = {}
for (const l of dirs) {
  const id = (l.match(/ id=(\S+) /) || [])[1]
  const row = kv(l, 'row')
  const dx = kv(l, 'dir_x')
  const dc = kv(l, 'dir_cols')
  const display = sv(l, 'display')
  const fit = sv(l, 'fit')
  const segs = kv(l, 'segments')
  const color = (l.match(/ color=([0-9a-f]{6})\b/) || [])[1]
  if (!id || !(row >= 0)) fail('bad session dir row: ' + l)
  if (!color) fail('missing per-dir color: ' + l)
  if (dx !== dirX) fail('session dir not aligned to column ' + dirX + ': ' + l)
  if (dc !== dirCols) fail('session dir column width mismatch: ' + l)
  if (display !== '~/workspace/alpha-proj')
    fail('expected home-shortened dir, got "' + display + '": ' + l)
  if (fit !== '~/workspace/alpha-proj')
    fail('expected full fit at 800px, got "' + fit + '": ' + l)
  if (segs < 3) fail('expected ~/workspace/alpha-proj token segments: ' + l)
  byId[id] = { row, display, fit, color }
}
for (const id of ['ses_short', 'ses_long', 'ses_stopped']) {
  if (!byId[id]) fail('missing session dir row for ' + id)
}
if (byId.ses_short.color !== byId.ses_long.color ||
    byId.ses_long.color !== byId.ses_stopped.color)
  fail('sessions sharing a dir must share the per-dir color')
const row1 = byId.ses_short.row
function yCenter(row) {
  return ((contentY0 + row * lineH + lineH / 2) / scale).toFixed(3)
}
function tokCenter(display, name, row) {
  const idx = display.indexOf(name)
  if (idx < 0) fail('token missing: ' + name + ' in ' + display)
  const start = idx
  const width = name.length
  return {
    x: ((dirX + (start + width / 2) * cell) / scale).toFixed(3),
    y: yCenter(row),
  }
}
const tildeCol = 0
const tilde = { x: ((dirX + (tildeCol + 0.5) * cell) / scale).toFixed(3), y: yCenter(row1) }
const sep = { x: ((dirX + 1.5 * cell) / scale).toFixed(3), y: yCenter(row1) }
const ws = tokCenter(byId.ses_short.display, 'workspace', row1)
const proj = tokCenter(byId.ses_short.display, 'alpha-proj', row1)
const title = {
  x: ((titleX + 1.5 * cell) / scale).toFixed(3),
  y: yCenter(row1),
}
fs.writeFileSync(mainScript, [
  'open-dir .',
  'command run code overview',
  'pointer-move ' + ws.x + ' ' + ws.y,
  'cursor-probe ' + ws.x + ' ' + ws.y,
  'click-at ' + ws.x + ' ' + ws.y,
].join('\n') + '\n')
fs.writeFileSync(tildeScript, [
  'open-dir .',
  'command run code overview',
  'pointer-move ' + tilde.x + ' ' + tilde.y,
  'cursor-probe ' + tilde.x + ' ' + tilde.y,
  'click-at ' + tilde.x + ' ' + tilde.y,
].join('\n') + '\n')
fs.writeFileSync(sepScript, [
  'open-dir .',
  'command run code overview',
  'click-at ' + sep.x + ' ' + sep.y,
  'pointer-move ' + proj.x + ' ' + proj.y,
  'cursor-probe ' + proj.x + ' ' + proj.y,
  'click-at ' + proj.x + ' ' + proj.y,
].join('\n') + '\n')
fs.writeFileSync(rowScript, [
  'open-dir .',
  'command run code overview',
  'pointer-move ' + title.x + ' ' + title.y,
  'click-at ' + title.x + ' ' + title.y,
].join('\n') + '\n')
NODE

run_host main "$D271/main.txt"
run_host tilde "$D271/tilde.txt"
run_host sep "$D271/sep.txt"
run_host row "$D271/row.txt"

node - "$D271/main.out" "$D271/tilde.out" "$D271/sep.out" \
  "$D271/row.out" "$D271_WORK" "$D271_WS" "$D271_HOME" "$D271_SECRET" <<'NODE'
const fs = require('fs')
const [ mainFile, tildeFile, sepFile, rowFile, work, wsDir, home, secret ] =
  process.argv.slice(2)
function fail(m) { console.error('test 271: ' + m); process.exit(1) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function read(file) { return fs.readFileSync(file, 'utf8').split('\n') }
function has(lines, re, what) {
  if (!lines.some(l => re.test(l))) {
    console.error(lines.filter(l => /^(info attention|info window_request|info script_step|info host_tooltip)/.test(l)).join('\n'))
    fail(what + ' missing: ' + re)
  }
}
function no(lines, re, what) {
  if (lines.some(l => re.test(l))) fail(what + ' unexpectedly present: ' + re)
}
{
  const lines = read(mainFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'workspace token hover open link')
  has(lines, /^info host_cursor kind=pointer .* source=probe /, 'hand cursor')
  no(lines, /^info attention_buffer_activate /, 'link click activated session')
  has(lines, /^info attention_dir_click action=navigate source=pointer session=ses_short segment=[0-9]+ target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'workspace link navigate log')
  has(lines, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(wsDir) + '","replace":true$'),
      'workspace open-dir request')
  has(lines, /^info script_step index=5 command=click-at .* active_kind=listing active_title="Dir /,
      'workspace click switched pane to Dir')
}
{
  const lines = read(tildeFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'tilde hover open link')
  has(lines, /^info host_cursor kind=pointer .* source=probe /, 'tilde hand cursor')
  has(lines, /^info attention_dir_click action=navigate source=pointer session=ses_short segment=[0-9]+ target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'tilde navigate log')
  has(lines, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(home) + '","replace":true$'),
      'tilde open-dir request to HOME')
  has(lines, /^info script_step index=5 command=click-at .* active_kind=listing active_title="Dir /,
      'tilde click switched pane to Dir')
}
{
  const lines = read(sepFile)
  has(lines, /^info attention_dir_click action=none source=pointer session=ses_short segment=-1 reason=no_segment$/,
      'separator no-segment click')
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'alpha-proj hover open link')
  has(lines, /^info host_cursor kind=pointer .* source=probe /, 'alpha-proj hand cursor')
  const workReqs = lines.filter(l => new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(work) + '","replace":true$').test(l))
  if (workReqs.length !== 1)
    fail('expected exactly one open-dir request for alpha-proj click, got ' + workReqs.length)
  const navs = lines.filter(l => /^info attention_dir_click action=navigate /.test(l))
  if (navs.length !== 1)
    fail('expected exactly one navigate (separator no-op), got ' + navs.length)
  has(lines, /^info script_step index=6 command=click-at .* active_kind=listing active_title="Dir /,
      'alpha-proj click switched pane to Dir')
}
{
  const lines = read(rowFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="attention focus" /,
      'row title hover attention focus')
  has(lines, /^info attention_buffer_activate .* kind=session id=ses_short .* ok=1 .* source=pointer$/,
      'row title click activates session')
  no(lines, /^info attention_dir_click action=navigate /, 'row title click navigated dir')
  no(lines, /op=open-dir .*fields="path":"[^.]/, 'row title click sent open-dir')
}
for (const file of [ mainFile, tildeFile, sepFile, rowFile ]) {
  const text = fs.readFileSync(file, 'utf8')
  if (text.includes(secret)) fail(file + ' leaked secret')
  for (const l of read(file)) {
    if (!l.startsWith('info host_tooltip ')) continue
    if (l.includes(work) || l.includes(home) || l.includes(secret))
      fail('host_tooltip leaked path/secret: ' + l)
    if (/text="[^"]*\//.test(l))
      fail('host_tooltip text carried a path: ' + l)
  }
}
NODE

# Narrow pane: directory column tail-fits with an ellipsis while keeping the
# rightmost component clickable and targeting the full absolute work dir.
cat >"$D271/narrow-probe.txt" <<'EOF2'
open-dir .
command run code overview
attention-buffer status
EOF2
run_host narrow-probe "$D271/narrow-probe.txt" --width 300
node - "$D271/narrow-probe.out" "$D271/narrow.txt" <<'NODE'
const fs = require('fs')
const [ probeFile, outScript ] = process.argv.slice(2)
const lines = fs.readFileSync(probeFile, 'utf8').split('\n')
function fail(m) { console.error('test 271 narrow: ' + m); process.exit(1) }
const layLine = lines.find(l => l.startsWith('info attention_buffer_layout '))
if (!layLine) fail('missing layout')
function kv(l, k) {
  const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
function sv(l, k) {
  const m = l.match(new RegExp(' ' + k + '="([^"]*)"'))
  return m ? m[1] : ''
}
const dirLine = lines.find(l => l.startsWith('info attention_buffer_dir ') &&
  / id=ses_short /.test(l))
if (!dirLine) fail('missing ses_short dir row')
const display = sv(dirLine, 'display')
const fit = sv(dirLine, 'fit')
if (display !== '~/workspace/alpha-proj') fail('narrow display changed: ' + display)
if (!fit.includes('\u2026')) fail('expected tail ellipsis in narrow pane: ' + fit)
const idx = fit.lastIndexOf('alpha-proj')
if (idx < 0) fail('rightmost component missing from narrow fit: ' + fit)
const scale = kv(layLine, 'scale')
const cell = kv(layLine, 'cell_w')
const lineH = kv(layLine, 'line_h')
const dirX = kv(layLine, 'dir_x')
const contentY0 = kv(layLine, 'content_y0')
const row = kv(dirLine, 'row')
const x = ((dirX + (idx + 'alpha-proj'.length / 2) * cell) / scale).toFixed(3)
const y = ((contentY0 + row * lineH + lineH / 2) / scale).toFixed(3)
fs.writeFileSync(outScript, [
  'open-dir .',
  'command run code overview',
  'pointer-move ' + x + ' ' + y,
  'cursor-probe ' + x + ' ' + y,
  'click-at ' + x + ' ' + y,
].join('\n') + '\n')
NODE
run_host narrow "$D271/narrow.txt" --width 300
node - "$D271/narrow.out" "$D271_WORK" <<'NODE'
const fs = require('fs')
const [ file, work ] = process.argv.slice(2)
function fail(m) { console.error('test 271 narrow: ' + m); process.exit(1) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const lines = fs.readFileSync(file, 'utf8').split('\n')
if (!lines.some(l => /^info host_tooltip visible=1 kind=command text="open link" /.test(l)))
  fail('narrow token hover open link missing')
if (!lines.some(l => /^info host_cursor kind=pointer .* source=probe /.test(l)))
  fail('narrow hand cursor missing')
if (!lines.some(l => /^info attention_dir_click action=navigate .* ok=1 response_ok=1 code= reason=/.test(l)))
  fail('narrow component navigate missing')
if (!lines.some(l => new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(work) + '","replace":true$').test(l)))
  fail('narrow component open-dir target mismatch')
if (!lines.some(l => /^info script_step index=5 command=click-at .* active_kind=listing active_title="Dir /.test(l)))
  fail('narrow component click did not switch to Dir')
NODE
if grep -Fq "$D271_TOKEN_VALUE" "$D271"/*.out "$D271"/*.err "$D271"/svc.* 2>/dev/null; then
  echo "test 271: capability token leaked into output/log" >&2
  exit 1
fi
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 271 Code Overview session dir columns and clickable home-shortened dirs"
