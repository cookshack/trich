#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 216. Code thinking toggle is per Code buffer (Bred per-buffer vars parity),
# not a host-global mode: toggling/cycling one Code view changes only its
# service view/icon/mode, focusing another Code buffer keeps that buffer's own
# mode, and async event-loop sync does not propagate one buffer's mode onto
# another or clobber a previously toggled buffer on focus switch.
CT_DIR="$TMP/code-thinking-per-buffer"
CT_RUNTIME="$CT_DIR/runtime"
CT_WORK="$CT_DIR/work"
CT_SOCK="$CT_RUNTIME/context.sock"
CT_TOKEN="$CT_RUNTIME/token"
CT_STEPS="$CT_DIR/steps"
CT_FIXTURE="$CT_DIR/thinking.events.jsonl"
mkdir -p "$CT_RUNTIME" "$CT_WORK" "$CT_STEPS"
chmod 700 "$CT_RUNTIME"
printf 'package parser\n' >"$CT_WORK/parser.go"
cat >"$CT_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_a","title":"Agent A","agent":"build"}}
{"type":"session.created","data":{"sessionID":"ses_b","title":"Agent B","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_a"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_b"}}
FIX

"$GO_WRAPPER" --service socket --runtime-dir "$CT_RUNTIME" --work "$CT_WORK" \
  --context-id ctx-host-code-thinking-per-buffer --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CT_FIXTURE" \
  >"$CT_DIR/svc.out" 2>"$CT_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CT_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 216 service exited early" >&2
    cat "$CT_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CT_SOCK" ] || {
  echo "test: 216 service socket missing" >&2
  cat "$CT_DIR/svc.err" >&2 || true
  exit 1
}
CT_TOKEN_VALUE=$(cat "$CT_TOKEN")

cat >"$CT_DIR/script.txt" <<'SCRIPT'
focus ses_a
key t
focus ses_b
key t
key t
focus ses_a
SCRIPT
set +e
HOME="$CT_WORK" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$CT_SOCK" --token-file "$CT_TOKEN" \
  --host-token-file "$CT_RUNTIME/host-token" --role edit --work "$CT_WORK" \
  --exit-after-ms 1200 --script "$CT_DIR/script.txt" \
  --ppm-step-dir "$CT_STEPS" --ppm "$CT_DIR/frame.ppm" \
  --width 800 --height 400 --no-syntax \
  >"$CT_DIR/host.out" 2>"$CT_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 216 host exited $rc" >&2
  cat "$CT_DIR/host.out" "$CT_DIR/host.err" >&2 || true
  exit 1
fi
require_stage "$CT_DIR/host.err" event_loop
if grep -q 'script_step .*response_ok=0' "$CT_DIR/host.out"; then
  echo "test: 216 script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CT_DIR/host.out" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$CT_DIR/host.err"; then
  echo "test: 216 host reported an error" >&2
  cat "$CT_DIR/host.err" >&2 || true
  exit 1
fi

cat >"$CT_DIR/status.jsonl" <<'STATUS'
{"op":"hello"}
{"op":"raw","request":{"op":"code-config","action":"status","session":"ses_a"}}
{"op":"raw","request":{"op":"code-config","action":"status","session":"ses_b"}}
STATUS
node "$AGENT_CLI" --socket "$CT_SOCK" --token-file "$CT_TOKEN" --role edit \
  --source agent --actor ct-status --session ses_ct_status \
  <"$CT_DIR/status.jsonl" >"$CT_DIR/status.out" 2>"$CT_DIR/status.err" || {
  echo "test: 216 status query failed" >&2
  cat "$CT_DIR/status.out" "$CT_DIR/status.err" >&2 || true
  exit 1
}
if grep -Fq "$CT_TOKEN_VALUE" "$CT_DIR/host.out" "$CT_DIR/host.err" \
    "$CT_DIR/svc.out" "$CT_DIR/svc.err" "$CT_DIR/status.out"; then
  echo "test: 216 capability token leaked" >&2
  exit 1
fi

CT_DIR="$CT_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CT_DIR
const host = fs.readFileSync(path.join(dir, 'host.out'), 'utf8').split('\n')
function fail(msg) { console.error('test: 216 ' + msg); process.exit(1) }
const cycles = host.filter(l => l.startsWith('info host_code_thinking '))
const wantCycles = [
  'info host_code_thinking action=cycle mode=full source=key',
  'info host_code_thinking action=cycle mode=full source=key',
  'info host_code_thinking action=cycle mode=zen source=key',
]
if (cycles.length !== wantCycles.length)
  fail('cycle log count=' + cycles.length + ' lines=' + JSON.stringify(cycles))
for (let i = 0; i < wantCycles.length; i++)
  if (cycles[i] !== wantCycles[i])
    fail('cycle log ' + i + '=' + cycles[i] + ' want ' + wantCycles[i])
const reqs = host.filter(l => /op=code-config .*fields="action":"thinking"/.test(l))
function hasReq(session, mode) {
  return reqs.some(l => l.includes('"session":"' + session + '"') &&
                        l.includes('"mode":"' + mode + '"'))
}
if (!hasReq('ses_a', 'full'))
  fail('missing ses_a full thinking request: ' + JSON.stringify(reqs))
if (!hasReq('ses_b', 'full') || !hasReq('ses_b', 'zen'))
  fail('missing ses_b full/zen thinking requests: ' + JSON.stringify(reqs))
if (reqs.some(l => l.includes('"session":"ses_a"') &&
                     l.includes('"mode":"mid"')))
  fail('focus sync clobbered ses_a back to mid: ' + JSON.stringify(reqs))
if (reqs.some(l => l.includes('"session":"ses_a"') &&
                     l.includes('"mode":"zen"')))
  fail('ses_b toggle leaked zen onto ses_a: ' + JSON.stringify(reqs))
if (reqs.some(l => l.includes('"session":"ses_b"') &&
                     l.includes('"mode":"mid"')))
  fail('ses_b was unexpectedly reset to mid: ' + JSON.stringify(reqs))

const status = fs.readFileSync(path.join(dir, 'status.out'), 'utf8').split('\n')
  .filter(Boolean).map(l => { try { return JSON.parse(l) } catch { return null } })
  .filter(Boolean)
function statusFor(session) {
  const found = status.filter(o => JSON.stringify(o).includes('"thinking"') &&
                                   JSON.stringify(o).includes(session))
  if (found.length !== 1)
    fail('status for ' + session + ' not unique: ' + JSON.stringify(found))
  const text = JSON.stringify(found[0])
  const m = text.match(/"thinking":"(mid|full|zen)"/)
  if (!m) fail('status missing thinking for ' + session + ': ' + text)
  return m[1]
}
const a = statusFor('ses_a')
const b = statusFor('ses_b')
if (a !== 'full' || b !== 'zen')
  fail('per-buffer service thinking mismatch: ses_a=' + a + ' ses_b=' + b)
console.log('  per-buffer Code thinking assertions PASS')
NODE

cat >"$CT_DIR/quit.jsonl" <<'QUIT'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT
node "$AGENT_CLI" --socket "$CT_SOCK" --token-file "$CT_TOKEN" --role command \
  --session ses_ct_quit <"$CT_DIR/quit.jsonl" \
  >"$CT_DIR/quit.out" 2>"$CT_DIR/quit.err" || true
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS Code thinking toggle is per Code buffer"
