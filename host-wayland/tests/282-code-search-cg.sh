#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 282. Code-buffer in-view search C-g/escape termination hardening: C-g cancels
# view search before visual-selection/context-menu/pending-prefix handling, and
# physical Escape cancels view search instead of triggering quit handling.

D282="$TMP/code-search-cg"
D282_RT="$D282/runtime"
D282_WORK="$D282/work"
D282_SOCK="$D282_RT/context.sock"
D282_TOKEN="$D282_RT/token"
D282_FIX="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$D282_RT" "$D282_WORK"
chmod 700 "$D282_RT"
printf 'note\n' >"$D282_WORK/note.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$D282_RT" --work "$D282_WORK" \
  --context-id ctx-host-282-code-search-cg --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D282_FIX" \
  >"$D282/svc.out" 2>"$D282/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D282_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 282: service exited early" >&2
    cat "$D282/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D282_SOCK" ] || {
  echo "test 282: service socket missing" >&2
  cat "$D282/svc.err" >&2 || true
  exit 1
}
D282_TOKEN_VALUE=$(cat "$D282_TOKEN")

cat >"$D282/script.txt" <<'SCRIPT'
focus ses_main
code-row select 0
key C-s
text parser
view-search wait 3000
key C-g
view-search status
key C-s
text parser
view-search wait 3000
drag-at 40 70 160 90
key C-g
view-search status
key C-g
key C-s
text parser
view-search wait 3000
right-click-at 100 80
key C-g
view-search status
key Escape
key C-s
text parser
view-search wait 3000
rawkey 1 down
rawkey 1 up
view-search status
key C-s
text parser
view-search wait 3000
keys p a r s e r C-g
view-search status
SCRIPT

set +e
HOME="$D282_WORK" TRICH_SECRET_TOKEN="$D282_TOKEN_VALUE" \
  API_KEY="$D282_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$D282_SOCK" --token-file "$D282_TOKEN" --role edit \
  --work "$D282_WORK" --exit-after-ready --script "$D282/script.txt" \
  --width 800 --height 400 --no-syntax --theme dark \
  >"$D282/host.out" 2>"$D282/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 282: host exited $rc" >&2
  cat "$D282/host.out" "$D282/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D282/host.err" || {
  echo "test 282: host missing ready stage" >&2
  cat "$D282/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D282/host.out"; then
  echo "test 282: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D282/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D282/host.out"; then
  echo "test 282: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D282/host.out" >&2 || true
  exit 1
fi
if grep -q '^info host_quit ' "$D282/host.out"; then
  echo "test 282: Escape triggered quit handling during search" >&2
  grep '^info host_quit ' "$D282/host.out" >&2 || true
  exit 1
fi

export D282
node - "$D282/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { vs: [], va: [], vis: [] }
for (const line of lines) {
  if (line.startsWith('info view_search_status ')) pending.vs.push(line)
  else if (line.startsWith('info view_search action=')) pending.va.push(line)
  else if (line.startsWith('info visual_selection ')) pending.vis.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { vs: [], va: [], vis: [] }
    }
  }
}
function fail(msg) { console.error('test: 282 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function active(n) {
  const list = step(n).vs.filter(l => l.startsWith('info view_search_status '))
  if (!list.length) fail('missing view_search_status in step ' + n)
  const m = list[list.length - 1].match(/ active=(\d+) /)
  if (!m) fail('bad status in step ' + n)
  return +m[1]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
// 1-7 normal Code search, C-g closes.
one(step(5).vs, /^info view_search_status active=1 .*scope=code .*have_match=1 /, 'normal search active before C-g')
if (active(7) !== 0) fail('normal C-g did not end Code search')
// 8-13 visual-selection drag then C-g must cancel search first.
one(step(11).vis, /^info visual_selection action=select .*reason=drag /, 'Code drag visual selection')
if (active(13) !== 0) fail('C-g with visual selection did not end Code search')
// 14-20 context menu open then C-g must cancel search first.
if (active(20) !== 0) fail('C-g with context menu did not end Code search')
// 21-27 physical Escape must cancel search, not quit.
if (active(27) !== 0) fail('physical Escape did not end Code search')
// 28-32 in-flight cancel C-g still ends search.
if (active(32) !== 0) fail('in-flight C-g did not end Code search')
console.log('  code search C-g/escape assertions PASS')
NODE
printf '%s\n' 'test: PASS Code-buffer search C-g/Escape termination (visual/context/in-flight/physical Escape)'
