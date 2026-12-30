#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 261. Clicking the mode icon at the left of any modeline always opens the
# describe-buffer view for that pane/buffer:
# - service editable, Dir, and Code pane modeline icons open describe buffer
#   with source=pointer;
# - hover over the mode icon shows the command overlay "describe buffer" and
#   the hand cursor;
# - clicking an unfocused split pane's mode icon focuses that pane and
#   describes its own buffer (target_view matches the clicked pane);
# - core/no-service modeline icon click also opens describe buffer.

D261="$TMP/describe-icon"
D261_RT="$D261/runtime"
D261_WORK="$D261/work"
D261_SOCK="$D261_RT/context.sock"
D261_TOKEN="$D261_RT/token"
D261_SECRET="D261_MODE_ICON_SECRET_a71f"
mkdir -p "$D261_RT" "$D261_WORK/sub"
chmod 700 "$D261_RT"
printf 'package main\n// hello\nfunc main() {}\n' >"$D261_WORK/hello.go"
printf 'plain text\n' >"$D261_WORK/plain.txt"
printf 'sub file\n' >"$D261_WORK/sub/x.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$D261_RT" --work "$D261_WORK" \
  --context-id ctx-host-describe-icon-261 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$D261/svc.out" 2>"$D261/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D261_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 261: service exited early" >&2
    cat "$D261/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D261_SOCK" ] || {
  echo "test 261: service socket missing" >&2
  cat "$D261/svc.err" >&2 || true
  exit 1
}
D261_TOKEN_VALUE=$(cat "$D261_TOKEN")

run_svc() {
  r_name=$1
  r_script=$2
  shift 2
  set +e
  TRICH_SECRET_TOKEN="$D261_SECRET" API_KEY="$D261_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$D261_SOCK" --token-file "$D261_TOKEN" --role edit \
    --work "$D261_WORK" --exit-after-ready --script "$r_script" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$D261/$r_name.out" 2>"$D261/$r_name.err"
  r_rc=$?
  set -e
  if [ "$r_rc" -ne 0 ]; then
    echo "test 261: host $r_name exited $r_rc" >&2
    cat "$D261/$r_name.out" "$D261/$r_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D261/$r_name.err" || {
    echo "test 261: host $r_name missing ready stage" >&2
    cat "$D261/$r_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D261/$r_name.out"; then
    echo "test 261: host $r_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$D261/$r_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D261/$r_name.out"; then
    echo "test 261: host $r_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$D261/$r_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D261/probe.txt" <<'EOF'
open-file hello.go 1 1
pointer-move 10 10
EOF
run_svc probe "$D261/probe.txt"
node - "$D261/probe.out" "$D261/main.txt" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
function fail(m) { console.error('test 261 setup: ' + m); process.exit(1) }
const mls = text.split('\n').filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
const ml = mls.find(l => / surface=editable /.test(l) && / clickable=1 /.test(l))
if (!ml) fail('missing editable modeline geometry')
function kv(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
const ix = kv(ml, 'icon_x') + kv(ml, 'icon_w') / 2
const iy = kv(ml, 'icon_y') + kv(ml, 'icon_h') / 2
if (!(ix > 0 && iy > 0)) fail('bad modeline icon geometry: ' + ml)
const x = ix.toFixed(3), y = iy.toFixed(3)
fs.writeFileSync(scriptFile, [
  'open-file hello.go 1 1',
  'pointer-move ' + x + ' ' + y,
  'cursor-probe ' + x + ' ' + y,
  'click-at ' + x + ' ' + y,
  'describe-buffer status',
  'key q',
  'open-dir .',
  'click-at ' + x + ' ' + y,
  'describe-buffer status',
  'key q',
  'focus ses_main',
  'click-at ' + x + ' ' + y,
  'describe-buffer status',
  'key q',
].join('\n') + '\n')
NODE
run_svc main "$D261/main.txt"
node - "$D261/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test 261: ' + m); process.exit(1) }
function has(re, what) { if (!lines.some(l => re.test(l))) fail(what + ' missing') }
function hasN(re, n, what) {
  const got = lines.filter(l => re.test(l)).length
  if (got !== n) fail(what + ' expected ' + n + ' got ' + got)
}
has(/^info host_tooltip visible=1 kind=command text="describe buffer" /, 'mode icon hover command tooltip')
has(/^info host_cursor kind=pointer .* source=probe /, 'mode icon hand cursor')
hasN(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ target_view="view-[0-9]+" surface=editable mode_key=go .*source=pointer$/, 1, 'editable mode icon describe opens')
has(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ target_view="view-[0-9]+" surface=dir mode_key=dir .*source=pointer$/, 'Dir mode icon describe open')
has(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ target_view="view-[0-9]+" surface=code mode_key=code .*source=pointer$/, 'Code mode icon describe open')
has(/^info host_modeline_click ok=1 action=describe pane=pane-[0-9]+ .* source=pointer focused=1$/, 'mode icon click log')
has(/^info describe_buffer_status active=1 pane=pane-[0-9]+ .* source=script$/, 'describe buffer active after icon clicks')
NODE

cat >"$D261/split-probe.txt" <<'EOF'
open-file hello.go 1 1
open-file plain.txt 1 1 split vertical
pointer-move 10 10
EOF
run_svc split-probe "$D261/split-probe.txt"
node - "$D261/split-probe.out" "$D261/split.txt" "$D261/split.json" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile, jsonFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
function fail(m) { console.error('test 261 split setup: ' + m); process.exit(1) }
const mls = text.split('\n').filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
const unfocused = mls.find(l => / focused=0 /.test(l) && / surface=editable /.test(l))
if (!unfocused) fail('missing unfocused split pane modeline: ' + JSON.stringify(mls))
function kv(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function sv(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function fv(l, k) { const m = l.match(new RegExp(' ' + k + '=([^ ]+)')); return m ? m[1] : '' }
const ix = kv(unfocused, 'icon_x') + kv(unfocused, 'icon_w') / 2
const iy = kv(unfocused, 'icon_y') + kv(unfocused, 'icon_h') / 2
const pane = fv(unfocused, 'pane')
const view = sv(unfocused, 'view')
if (!pane || !view || !(ix > 0 && iy > 0)) fail('bad unfocused geometry: ' + unfocused)
const x = ix.toFixed(3), y = iy.toFixed(3)
fs.writeFileSync(scriptFile, [
  'open-file hello.go 1 1',
  'open-file plain.txt 1 1 split vertical',
  'click-at ' + x + ' ' + y,
  'describe-buffer status',
].join('\n') + '\n')
fs.writeFileSync(jsonFile, JSON.stringify({ pane, view, x, y }) + '\n')
NODE
run_svc split "$D261/split.txt"
node - "$D261/split.out" "$D261/split.json" <<'NODE'
const fs = require('fs')
const [ outFile, jsonFile ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(jsonFile, 'utf8'))
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test 261 split: ' + m); process.exit(1) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const focus = lines.find(l => l.includes('op=focus') && l.includes('"pane":"' + meta.pane + '"'))
if (!focus) fail('clicking unfocused mode icon did not focus pane ' + meta.pane)
const open = lines.find(l => /^info describe_buffer_open ok=1 active=1 /.test(l))
if (!open) fail('unfocused mode icon did not open describe buffer')
if (!new RegExp(' target_view="' + esc(meta.view) + '" ').test(open))
  fail('describe targeted wrong view, want ' + meta.view + ': ' + open)
if (!/ surface=editable /.test(open) || !/ source=pointer$/.test(open))
  fail('unfocused mode icon describe metadata wrong: ' + open)
NODE

# Core/no-service modeline icon click opens describe buffer for the core file.
cat >"$D261/core-probe.txt" <<'EOF'
pointer-move 10 10
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  "$D261_WORK/hello.go" --work "$D261_WORK" --exit-after-ready \
  --script "$D261/core-probe.txt" --width 800 --height 400 --no-syntax \
  >"$D261/core-probe.out" 2>"$D261/core-probe.err"
crc=$?
set -e
if [ "$crc" -ne 0 ]; then
  echo "test 261: core probe exited $crc" >&2
  cat "$D261/core-probe.out" "$D261/core-probe.err" >&2 || true
  exit 1
fi
node - "$D261/core-probe.out" "$D261/core.txt" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
function fail(m) { console.error('test 261 core setup: ' + m); process.exit(1) }
const ml = text.split('\n').find(l => l.startsWith('info host_modeline ') &&
  / surface=core /.test(l) && / source=modeline$/.test(l))
if (!ml) fail('missing core modeline geometry')
function kv(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
const ix = kv(ml, 'icon_x') + kv(ml, 'icon_w') / 2
const iy = kv(ml, 'icon_y') + kv(ml, 'icon_h') / 2
if (!(ix > 0 && iy > 0)) fail('bad core icon geometry: ' + ml)
const x = ix.toFixed(3), y = iy.toFixed(3)
fs.writeFileSync(scriptFile, [
  'pointer-move ' + x + ' ' + y,
  'cursor-probe ' + x + ' ' + y,
  'click-at ' + x + ' ' + y,
  'describe-buffer status',
].join('\n') + '\n')
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  "$D261_WORK/hello.go" --work "$D261_WORK" --exit-after-ready \
  --script "$D261/core.txt" --width 800 --height 400 --no-syntax \
  >"$D261/core.out" 2>"$D261/core.err"
crc=$?
set -e
if [ "$crc" -ne 0 ]; then
  echo "test 261: core host exited $crc" >&2
  cat "$D261/core.out" "$D261/core.err" >&2 || true
  exit 1
fi
node - "$D261/core.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test 261 core: ' + m); process.exit(1) }
if (!lines.some(l => /^info host_tooltip visible=1 kind=command text="describe buffer" /.test(l)))
  fail('core mode icon hover command tooltip missing')
if (!lines.some(l => /^info host_cursor kind=pointer .* source=probe /.test(l)))
  fail('core mode icon hand cursor missing')
if (!lines.some(l => /^info describe_buffer_open ok=1 active=1 pane= target_view="" surface=core mode_key=go .*source=pointer$/.test(l)))
  fail('core mode icon describe buffer open missing')
if (!lines.some(l => /^info describe_buffer_status active=1 pane= target_view="" .* source=script$/.test(l)))
  fail('core describe buffer status active missing')
NODE

for f in "$D261"/*.out "$D261"/*.err "$D261"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$D261_TOKEN_VALUE" "$f" || grep -Fq "$D261_SECRET" "$f"; then
    echo "test 261: token/secret leaked into $f" >&2
    exit 1
  fi
done

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 261 mode icon clicks open describe buffer (service/Dir/Code/unfocused split/core)"
