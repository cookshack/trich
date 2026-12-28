#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 224. Code provider retry status: session.retry.scheduled updates one
# transient retry status line (attempt + reason) instead of appending
# permanent "retry attempt N" transcript rows; repeated attempts replace it,
# and real model output clears it back to the normal transcript.
C224_DIR="$TMP/code-retry-status"
C224_RT="$C224_DIR/runtime"
C224_WORK="$C224_DIR/work"
C224_SOCK="$C224_RT/context.sock"
C224_TOKEN="$C224_RT/token"
C224_STEPS="$C224_DIR/steps"
C224_FIXTURE="$C224_DIR/retry.events.jsonl"
mkdir -p "$C224_RT" "$C224_WORK" "$C224_STEPS"
chmod 700 "$C224_RT"
printf 'package parser\n' >"$C224_WORK/parser.go"
cat >"$C224_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_a","title":"Agent A","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_a"}}
{"type":"session.retry.scheduled","data":{"sessionID":"ses_a","assistantMessageID":"msg_a1","attempt":2,"at":1,"error":{"type":"provider.error","message":"network unreachable"}}}
{"type":"session.retry.scheduled","data":{"sessionID":"ses_a","assistantMessageID":"msg_a1","attempt":3,"at":2,"error":{"type":"provider.error","message":"network unreachable again"}}}
{"type":"session.created","data":{"sessionID":"ses_b","title":"Agent B","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_b"}}
{"type":"session.retry.scheduled","data":{"sessionID":"ses_b","assistantMessageID":"msg_b1","attempt":2,"at":3,"error":{"type":"provider.error","message":"dns down"}}}
{"type":"session.text.started","data":{"sessionID":"ses_b","assistantMessageID":"msg_b1","ordinal":0}}
{"type":"session.text.delta","data":{"sessionID":"ses_b","assistantMessageID":"msg_b1","ordinal":0,"delta":"resumed work"}}
{"type":"session.text.ended","data":{"sessionID":"ses_b","assistantMessageID":"msg_b1","ordinal":0,"text":"resumed work"}}
FIX

"$GO_WRAPPER" --service socket --runtime-dir "$C224_RT" --work "$C224_WORK" \
  --context-id ctx-host-code-retry-status --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C224_FIXTURE" \
  >"$C224_DIR/svc.out" 2>"$C224_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C224_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 224 service exited early" >&2
    cat "$C224_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C224_SOCK" ] || {
  echo "test: 224 service socket missing" >&2
  cat "$C224_DIR/svc.err" >&2 || true
  exit 1
}
C224_TOKEN_VALUE=$(cat "$C224_TOKEN")

cat >"$C224_DIR/script.txt" <<'SCRIPT'
focus ses_a
focus ses_b
focus ses_a
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$C224_SOCK" --token-file "$C224_TOKEN" \
  --role edit --work "$C224_WORK" --exit-after-ms 800 \
  --script "$C224_DIR/script.txt" --ppm-step-dir "$C224_STEPS" \
  --ppm "$C224_DIR/frame.ppm" --width 800 --height 400 --no-syntax \
  >"$C224_DIR/host.out" 2>"$C224_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 224 host exited $rc" >&2
  cat "$C224_DIR/host.out" "$C224_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^info service_external view=.*session=ses_a .*status=busy .*retry_attempt=3 net_stale=0' "$C224_DIR/host.out" || {
  echo "test: 224 host missing retry_attempt=3 for ses_a" >&2
  grep '^info service_external ' "$C224_DIR/host.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=.*session=ses_b .*status=busy .*retry_attempt=0 net_stale=0' "$C224_DIR/host.out" || {
  echo "test: 224 host missing retry_attempt=0 for ses_b" >&2
  grep '^info service_external ' "$C224_DIR/host.out" >&2 || true
  exit 1
}

cat >"$C224_DIR/range.jsonl" <<'RANGE'
{"op":"hello"}
{"op":"raw","request":{"op":"view-range","session":"ses_a","start_line":0,"count":100}}
{"op":"raw","request":{"op":"view-range","session":"ses_b","start_line":0,"count":100}}
RANGE
node "$AGENT_CLI" --socket "$C224_SOCK" --token-file "$C224_TOKEN" --role edit \
  --session ses_ct_range <"$C224_DIR/range.jsonl" >"$C224_DIR/range.out" 2>"$C224_DIR/range.err" || {
  echo "test: 224 view-range query failed" >&2
  cat "$C224_DIR/range.out" "$C224_DIR/range.err" >&2 || true
  exit 1
}
if grep -Fq "$C224_TOKEN_VALUE" "$C224_DIR/host.out" "$C224_DIR/host.err" \
    "$C224_DIR/svc.out" "$C224_DIR/svc.err" "$C224_DIR/range.out"; then
  echo "test: 224 capability token leaked" >&2
  exit 1
fi
C224_DIR="$C224_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.C224_DIR
const lines = fs.readFileSync(path.join(dir, 'range.out'), 'utf8').split('\n')
  .filter(Boolean).map(l => { try { return JSON.parse(l) } catch { return null } })
  .filter(Boolean)
function fail(m) { console.error('test: 224 ' + m); process.exit(1) }
const views = lines.filter(o => o.kind === 'external-stream')
if (views.length !== 2) fail('view-range responses=' + views.length)
const a = views[0]
const b = views[1]
const aText = (a.lines || []).join('\n')
if (!aText.includes('🔁 retry 3: network unreachable again'))
  fail('ses_a retry status missing: ' + JSON.stringify(a.lines))
if (aText.includes('retry attempt') || aText.includes('retry 2') || aText.includes('Status: busy'))
  fail('ses_a accumulated retry/status rows: ' + JSON.stringify(a.lines))
if (a.line_count > 20)
  fail('ses_a retry expanded transcript line_count=' + a.line_count)
const bText = (b.lines || []).join('\n')
if (bText.includes('🔁 retry') || bText.includes('retry attempt'))
  fail('ses_b retry did not clear on work: ' + JSON.stringify(b.lines))
if (!bText.includes('resumed work'))
  fail('ses_b work text missing: ' + JSON.stringify(b.lines))
console.log('  Code retry status replace/clear assertions PASS')
NODE

cat >"$C224_DIR/quit.jsonl" <<'QUIT'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT
node "$AGENT_CLI" --socket "$C224_SOCK" --token-file "$C224_TOKEN" --role command \
  --session ses_ct_quit <"$C224_DIR/quit.jsonl" \
  >"$C224_DIR/quit.out" 2>"$C224_DIR/quit.err" || true
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS Code retry status replaces transcript rows and clears on work"
