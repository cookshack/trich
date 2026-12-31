#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 267. Code Overview built-in modeline right directory:
# - the Code Overview view's own current_dir is displayed on the right of the
#   pane modeline, home-shortened (~/ws/proj instead of /home/...);
# - Code Overview's mode icon is a Code robot variation emphasizing code:
#   procedural robot head/antenna with `< >` code-bracket eyes, logged as
#   `code-overview` shared across modeline, Describe buffer, and Buffers row;
# - each path item including the leading `~` is a clickable link (hover shows
#   "open link" + hand cursor, click navigates to that absolute directory via
#   open-dir and switches the pane to Dir); separators remain non-link text;
# - no workspace mutation and no capability-token leak.

D267="$TMP/overview-mline"
D267_HOME="$D267/home"
D267_WORK="$D267_HOME/ws/proj"
D267_RT="$D267/runtime"
D267_SOCK="$D267_RT/context.sock"
D267_TOKEN="$D267_RT/token"
D267_FIC="$D267/empty.events.jsonl"
D267_SECRET="D267_OVERVIEW_DIR_SECRET_9b3c"
mkdir -p "$D267_RT" "$D267_WORK/sub"
chmod 700 "$D267_RT"
printf 'sub file\n' >"$D267_WORK/sub/x.txt"
printf 'note\n' >"$D267_WORK/note.txt"
printf '{"type":"server.connected","data":{}}\n' >"$D267_FIC"

( cd "$D267_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$D267/workspace.before"

HOME="$D267_HOME" TRICH_SECRET_TOKEN="$D267_SECRET" API_KEY="$D267_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D267_RT" --work "$D267_WORK" \
  --context-id ctx-host-267-overview-dir --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D267_FIC" \
  >"$D267/svc.out" 2>"$D267/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D267_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 267: service exited early" >&2
    cat "$D267/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D267_SOCK" ] || {
  echo "test 267: service socket missing" >&2
  cat "$D267/svc.err" >&2 || true
  exit 1
}
D267_TOKEN_VALUE=$(cat "$D267_TOKEN")

run_host() {
  r_name=$1
  r_script=$2
  shift 2
  set +e
  HOME="$D267_HOME" TRICH_SECRET_TOKEN="$D267_SECRET" API_KEY="$D267_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$D267_SOCK" --token-file "$D267_TOKEN" --role edit \
    --work "$D267_WORK" --exit-after-ready --script "$r_script" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$D267/$r_name.out" 2>"$D267/$r_name.err"
  r_rc=$?
  set -e
  if [ "$r_rc" -ne 0 ]; then
    echo "test 267: host $r_name exited $r_rc" >&2
    cat "$D267/$r_name.out" "$D267/$r_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D267/$r_name.err" || {
    echo "test 267: host $r_name missing ready stage" >&2
    cat "$D267/$r_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D267/$r_name.out"; then
    echo "test 267: host $r_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$D267/$r_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D267/$r_name.out"; then
    echo "test 267: host $r_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$D267/$r_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D267/probe.txt" <<'EOF2'
open-dir .
command run code overview
pointer-move 10 10
command run describe buffer
command run buffers
buffers status
EOF2
run_host probe "$D267/probe.txt"
node - "$D267/probe.out" "$D267/main.txt" "$D267/sep.txt" "$D267/tilde.txt" <<'NODE'
const fs = require('fs')
const [ outFile, mainScript, sepScript, tildeScript ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
function fail(m) { console.error('test 267 setup: ' + m); process.exit(1) }
const ml = text.split('\n').find(l => l.startsWith('info host_modeline ') &&
  / surface=attention /.test(l) && / source=modeline$/.test(l))
if (!ml) fail('missing Code Overview modeline geometry')
function kv(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function sv(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/)
if (!vp) fail('missing viewport')
const scale = Number(vp[3])
const cell = Number(vp[4])
const dx = kv(ml, 'dir_x'), dy = kv(ml, 'dir_y'), dh = kv(ml, 'dir_h'), dw = kv(ml, 'dir_w')
if (!(dx > 0 && dw > 0 && dh > 0)) fail('Code Overview modeline dir geometry missing: ' + ml)
const paneX = kv(ml, 'pane_x'), paneW = kv(ml, 'pane_w')
if (!(dx > paneX + paneW / 2)) fail('modeline dir not on the right: ' + ml)
if (dx + dw > paneX + paneW + 1) fail('modeline dir exceeds pane: ' + ml)
const dir = sv(ml, 'dir')
if (dir !== '~/ws/proj') fail('expected home-shortened dir "~/ws/proj", got "' + dir + '": ' + ml)
if (!/ label="Code Overview" /.test(ml)) fail('Code Overview modeline label missing: ' + ml)
if (!/ icon=code-overview icon_kind=code-overview /.test(ml))
  fail('Code Overview modeline icon is not code-overview robot variant: ' + ml)
if (!text.split('\n').some(l => /^info describe_buffer_open ok=1 .* surface=attention .* icon=code-overview /.test(l)))
  fail('Code Overview describe buffer icon metadata missing')
if (!text.split('\n').some(l => /^info buffers_item .* kind=builtin mode=View .* mode_key=attention .* icon_name=code-overview$/.test(l)))
  fail('Code Overview Buffers row icon metadata missing')
const label = '~/ws/proj'
function tokenCenter(name) {
  let col = 0, start = -1, width = 0
  for (let i = 0; i < label.length;) {
    if (label[i] === '/') { i++; col++; continue }
    let j = i
    while (j < label.length && label[j] !== '/') j++
    if (label.slice(i, j) === name) { start = col; width = j - i; break }
    col += j - i
    i = j
  }
  if (start < 0) fail('token missing: ' + name)
  return {
    x: ((dx + (start + width / 2) * cell) / scale).toFixed(3),
    y: ((dy + dh / 2) / scale).toFixed(3),
  }
}
const tildeCol = 0
const sepCol = 1 // first '/'
const tilde = { x: ((dx + (tildeCol + 0.5) * cell) / scale).toFixed(3), y: ((dy + dh / 2) / scale).toFixed(3) }
const sep = { x: ((dx + (sepCol + 0.5) * cell) / scale).toFixed(3), y: ((dy + dh / 2) / scale).toFixed(3) }
const ws = tokenCenter('ws')
const proj = tokenCenter('proj')
fs.writeFileSync(mainScript, [
  'open-dir .',
  'command run code overview',
  'pointer-move ' + ws.x + ' ' + ws.y,
  'cursor-probe ' + ws.x + ' ' + ws.y,
  'click-at ' + ws.x + ' ' + ws.y,
].join('\n') + '\n')
fs.writeFileSync(sepScript, [
  'open-dir .',
  'command run code overview',
  'click-at ' + sep.x + ' ' + sep.y,
  'pointer-move ' + proj.x + ' ' + proj.y,
  'cursor-probe ' + proj.x + ' ' + proj.y,
  'click-at ' + proj.x + ' ' + proj.y,
].join('\n') + '\n')
fs.writeFileSync(tildeScript, [
  'open-dir .',
  'command run code overview',
  'pointer-move ' + tilde.x + ' ' + tilde.y,
  'cursor-probe ' + tilde.x + ' ' + tilde.y,
  'click-at ' + tilde.x + ' ' + tilde.y,
].join('\n') + '\n')
NODE
run_host main "$D267/main.txt"
run_host sep "$D267/sep.txt"
run_host tilde "$D267/tilde.txt"

node - "$D267/main.out" "$D267/sep.out" "$D267/tilde.out" \
  "$D267_WORK" "$D267_HOME/ws" "$D267_HOME" "$D267_SECRET" <<'NODE'
const fs = require('fs')
const [ mainFile, sepFile, tildeFile, work, wsDir, home, secret ] = process.argv.slice(2)
function fail(m) { console.error('test 267: ' + m); process.exit(1) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function read(file) { return fs.readFileSync(file, 'utf8').split('\n') }
function has(lines, re, what) {
  if (!lines.some(l => re.test(l))) fail(what + ' missing: ' + re)
}
function no(lines, re, what) {
  if (lines.some(l => re.test(l))) fail(what + ' unexpectedly present: ' + re)
}
{
  const lines = read(mainFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'ws token hover open link command')
  has(lines, /^info host_cursor kind=pointer .* source=probe /, 'hand cursor')
  no(lines, /^info host_modeline_pointer action=/, 'dir token click falling through')
  has(lines, /^info host_modeline_dir_click action=navigate source=pointer pane=pane-[0-9]+ view="view-[0-9]+" segment=[0-9]+ label="ws" target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'ws segment navigate log')
  has(lines, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(wsDir) + '","replace":true$'),
      'open-dir request for clicked ws segment')
  has(lines, /^info script_step index=5 command=click-at .* active_kind=listing active_title="Dir /,
      'clicked ws path switched pane to Dir')
}
{
  const lines = read(sepFile)
  has(lines, /^info host_modeline_dir_click action=none source=pointer pane=\S+ view="view-[0-9]+" segment=-1 reason=no_segment$/,
      'separator no-segment click')
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'proj token hover open link command')
  has(lines, /^info host_cursor kind=pointer .* source=probe /, 'hand cursor')
  const workReqs = lines.filter(l => new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(work) + '","replace":true$').test(l))
  if (workReqs.length !== 1)
    fail('expected exactly one open-dir request for proj click, got ' + workReqs.length)
  const navs = lines.filter(l => /^info host_modeline_dir_click action=navigate /.test(l))
  if (navs.length !== 1)
    fail('expected exactly one navigate (separator no-op), got ' + navs.length)
  has(lines, /^info host_modeline_dir_click action=navigate source=pointer pane=\S+ view="view-[0-9]+" segment=[0-9]+ label="proj" target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'proj segment navigate log')
  has(lines, /^info script_step index=6 command=click-at .* active_kind=listing active_title="Dir /,
      'clicked proj path switched pane to Dir')
}
{
  const lines = read(tildeFile)
  has(lines, /^info host_tooltip visible=1 kind=command text="open link" /,
      'tilde token hover open link command')
  has(lines, /^info host_cursor kind=pointer .* source=probe /, 'hand cursor')
  has(lines, /^info host_modeline_dir_click action=navigate source=pointer pane=\S+ view="view-[0-9]+" segment=[0-9]+ label="~" target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'tilde segment navigate log')
  has(lines, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(home) + '","replace":true$'),
      'open-dir request for clicked tilde segment')
  has(lines, /^info script_step index=5 command=click-at .* active_kind=listing active_title="Dir /,
      'clicked tilde path switched pane to Dir')
}
for (const file of [ mainFile, sepFile, tildeFile ]) {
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

( cd "$D267_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$D267/workspace.after"
if ! cmp -s "$D267/workspace.before" "$D267/workspace.after"; then
  echo "test 267: workspace mutated" >&2
  diff -u "$D267/workspace.before" "$D267/workspace.after" >&2 || true
  exit 1
fi
for f in "$D267"/*.out "$D267"/*.err "$D267"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$D267_TOKEN_VALUE" "$f"; then
    echo "test 267: token leaked into $f" >&2
    exit 1
  fi
done
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 267 Code Overview modeline right dir home-shortened clickable path items"
