#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 275. N (New Code session) in Code Overview opens the code-new draft in the
# currently selected row's directory: live session row work dir, or attention
# row's owning Code view/session dir, instead of Code Overview's own dir.
# Lowercase n stays row-down navigation and empty/no-row fallback is unchanged.

D275="$TMP/overview-new-dir"
D275_BASE="$D275/base"
D275_A="$D275/dir-a"
D275_B="$D275/dir-b"
D275_C="$D275/dir-c"
D275_RT="$D275/runtime"
D275_SOCK="$D275_RT/context.sock"
D275_TOKEN="$D275_RT/token"
D275_FIX="$D275/sessions.events.jsonl"
mkdir -p "$D275_RT" "$D275_BASE" "$D275_A" "$D275_B" "$D275_C"
chmod 700 "$D275_RT"
printf 'a\n' >"$D275_A/a.txt"
printf 'b\n' >"$D275_B/b.txt"
printf 'c\n' >"$D275_C/c.txt"

cat >"$D275_FIX" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_att","title":"Attention session","agent":"build"}}
{"type":"permission.asked","data":{"id":"perm_att","sessionID":"ses_att","action":"edit","resources":["a.txt"]}}
JSONL

"$GO_WRAPPER" --service socket --runtime-dir "$D275_RT" \
  --work "$D275_BASE" --context-id ctx-host-275-overview-new-dir --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D275_FIX" \
  >"$D275/svc.out" 2>"$D275/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D275_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 275: service exited early" >&2
    cat "$D275/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D275_SOCK" ] || {
  echo "test 275: service socket missing" >&2
  cat "$D275/svc.err" >&2 || true
  exit 1
}
D275_TOKEN_VALUE=$(cat "$D275_TOKEN")

cat >"$D275/script.txt" <<SCRIPT
open-dir $D275_A
command run code
key Enter
current-dir
open-dir $D275_B
command run code
key Enter
current-dir
open-dir $D275_C
command run code overview
attention-buffer select ses_att
key N
key Enter
current-dir
key A-g o
attention-buffer select ses_created_1
key N
key Enter
current-dir
key A-g o
attention-buffer select ses_created_2
key N
key Enter
current-dir
key A-g o
attention-buffer select perm_att
key N
key Enter
current-dir
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$D275_SOCK" --token-file "$D275_TOKEN" --role edit \
  --work "$D275_BASE" --exit-after-ready --script "$D275/script.txt" \
  --width 800 --height 400 >"$D275/host.out" 2>"$D275/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 275: host exited $rc" >&2
  cat "$D275/host.out" "$D275/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D275/host.err" || {
  echo "test 275: host missing ready stage" >&2
  cat "$D275/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D275/host.out"; then
  echo "test 275: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D275/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D275/host.out"; then
  echo "test 275: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D275/host.out" >&2 || true
  exit 1
fi

D275_BASE="$D275_BASE" D275_A="$D275_A" D275_B="$D275_B" \
  node - "$D275/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const base = process.env.D275_BASE
const dirA = process.env.D275_A
const dirB = process.env.D275_B
const steps = {}
let pending = { reqs: [], cdir: [], buffer: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_current_dir ')) pending.cdir.push(line)
  else if (line.startsWith('info attention_buffer_') || line.startsWith('info attention_code_new ')) pending.buffer.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], cdir: [], buffer: [] }
    }
  }
}
function fail(msg) { console.error('test: 275 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
for (let n = 1; n <= 29; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Session creation from Dir A and B establishes two live session rows.
one(step(2).reqs, /op=code-mounts .*fields="work":"\."$/, 'Dir A fresh code mounts in active dir')
one(step(3).reqs, /op=code-session .*"action":"create"/, 'Dir A session create')
one(step(4).cdir, new RegExp('^info host_current_dir kind=active .*current_dir="' + esc(dirA) + '"'),
  'Dir A created session current dir')
one(step(6).reqs, /op=code-mounts .*fields="work":"\."$/, 'Dir B fresh code mounts in active dir')
one(step(7).reqs, /op=code-session .*"action":"create"/, 'Dir B session create')
one(step(8).cdir, new RegExp('^info host_current_dir kind=active .*current_dir="' + esc(dirB) + '"'),
  'Dir B created session current dir')
// Code Overview opened from Dir C for attention row BASE, session rows A and B.
one(step(9).reqs, /op=open-dir /, 'Dir C open-dir')
one(step(11).buffer, /^info attention_buffer_select .* id=ses_att kind=session .*source=script$/,
  'select session row attention session in base dir')
one(step(12).reqs, new RegExp('^info window_request .*op=builtin .*fields="action":"open","surface":"code-new","dir":"' + esc(base) + '"$'),
  'N on session row base opens code-new in base dir')
one(step(12).reqs, new RegExp('^info window_request .*op=code-mounts .*fields="work":"' + esc(base) + '"$'),
  'N on session row base fetches mounts for base dir')
one(step(12).buffer, new RegExp('^info attention_code_new ok=1 dir="' + esc(base) + '" source=key$'),
  'N on session row base logs selected dir')
one(step(14).cdir, new RegExp('^info host_current_dir kind=active .*current_dir="' + esc(base) + '"'),
  'base session create current dir')
one(step(16).buffer, /^info attention_buffer_select .* id=ses_created_1 kind=session .*source=script$/,
  'select session row in dir A')
one(step(17).reqs, new RegExp('^info window_request .*op=builtin .*fields="action":"open","surface":"code-new","dir":"' + esc(dirA) + '"$'),
  'N on session row A opens code-new in A')
one(step(17).reqs, new RegExp('^info window_request .*op=code-mounts .*fields="work":"' + esc(dirA) + '"$'),
  'N on session row A fetches mounts for A')
one(step(19).cdir, new RegExp('^info host_current_dir kind=active .*current_dir="' + esc(dirA) + '"'),
  'A session create current dir')
one(step(21).buffer, /^info attention_buffer_select .* id=ses_created_2 kind=session .*source=script$/,
  'select session row in dir B')
one(step(22).reqs, new RegExp('^info window_request .*op=builtin .*fields="action":"open","surface":"code-new","dir":"' + esc(dirB) + '"$'),
  'N on session row B opens code-new in B')
one(step(24).cdir, new RegExp('^info host_current_dir kind=active .*current_dir="' + esc(dirB) + '"'),
  'B session create current dir')
one(step(26).buffer, /^info attention_buffer_select .* id=perm_att kind=permission .*source=script$/,
  'select attention row in base dir')
one(step(27).reqs, new RegExp('^info window_request .*op=builtin .*fields="action":"open","surface":"code-new","dir":"' + esc(base) + '"$'),
  'N on attention row opens code-new in base dir')
one(step(27).reqs, new RegExp('^info window_request .*op=code-mounts .*fields="work":"' + esc(base) + '"$'),
  'N on attention row fetches mounts for base dir')
one(step(29).cdir, new RegExp('^info host_current_dir kind=active .*current_dir="' + esc(base) + '"'),
  'attention-row session create current dir')
console.log('  Code Overview N new-session selected-row dir PASS')
NODE

if grep -Fq "$D275_TOKEN_VALUE" "$D275/host.out" "$D275/host.err" \
   "$D275"/svc.* 2>/dev/null; then
  echo "test 275: capability token leaked into output/log" >&2
  exit 1
fi
echo "test: PASS 275 Code Overview N uses selected row directory"
