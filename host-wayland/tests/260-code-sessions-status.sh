#!/bin/sh
# weight: 1500
set -eu

. "$(dirname "$0")/lib.sh"

# 260. Code Sessions browser first-column state glyphs and persisted last-turn
# state: running, finished turn, question, permission, error, tool error,
# stopped, and idle states appear in status/select logs and are filterable.

S_DIR="$TMP/code-sessions-status"
S_RUNTIME="$S_DIR/runtime"
S_WORK="$S_DIR/work"
S_SOCK="$S_RUNTIME/context.sock"
S_TOKEN="$S_RUNTIME/token"
S_FIXTURE="$S_DIR/status.events.jsonl"
S_BIN="$S_DIR/bin"

mkdir -p "$S_RUNTIME" "$S_WORK" "$S_BIN" "$S_DIR/steps"
chmod 700 "$S_RUNTIME"
cat >"$S_FIXTURE" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_running","title":"Running task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_running"}}
{"type":"session.created","data":{"sessionID":"ses_question","title":"Question task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_question"}}
{"type":"form.created","data":{"sessionID":"ses_question","form":{"id":"form_q","title":"Choose scope","fields":[{"key":"scope","title":"Scope","description":"Which?","type":"string"}]}}}
{"type":"session.created","data":{"sessionID":"ses_permission","title":"Permission task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_permission"}}
{"type":"permission.asked","data":{"id":"perm_1","sessionID":"ses_permission","action":"edit","resources":["notes.txt"]}}
{"type":"session.created","data":{"sessionID":"ses_error","title":"Error task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_error"}}
{"type":"session.execution.failed","data":{"sessionID":"ses_error","error":{"message":"model failed"}}}
{"type":"session.created","data":{"sessionID":"ses_toolerr","title":"Tool error task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_toolerr"}}
{"type":"session.tool.called","data":{"sessionID":"ses_toolerr","assistantMessageID":"msg_tool","id":"call_bad","name":"bash","input":{"command":"false"}}}
{"type":"session.tool.failed","data":{"sessionID":"ses_toolerr","assistantMessageID":"msg_tool","id":"call_bad","name":"bash","content":[{"type":"text","text":"exit 1"}],"error":{"message":"command failed"}}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_toolerr"}}
{"type":"session.created","data":{"sessionID":"ses_stopped","title":"Stopped task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_stopped"}}
{"type":"session.execution.interrupted","data":{"sessionID":"ses_stopped"}}
{"type":"session.created","data":{"sessionID":"ses_done","title":"Finished task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_done"}}
{"type":"session.text.ended","data":{"sessionID":"ses_done","assistantMessageID":"msg_done","ordinal":0,"text":"Finished answer"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_done"}}
{"type":"session.created","data":{"sessionID":"ses_idle","title":"Idle task","agent":"build"}}
JSONL

PATH="$S_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S_RUNTIME" --work "$S_WORK" \
  --context-id ctx-code-sessions-status --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S_FIXTURE" \
  --opencode-supervisor "$S_DIR/does-not-exist" \
  >"$S_DIR/svc.out" 2>"$S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 260 service exited early" >&2
    cat "$S_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S_SOCK" ] || {
  echo "test: 260 context socket did not appear" >&2
  cat "$S_DIR/svc.err" >&2 || true
  exit 1
}
S_TOKEN_VALUE=$(cat "$S_TOKEN")
cleanup() {
  kill "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
}
trap cleanup EXIT

cat >"$S_DIR/probe.txt" <<'SCRIPT'
code-sessions open
code-sessions filter ses_running
code-sessions status
code-sessions select ses_running
code-sessions filter ses_question
code-sessions status
code-sessions filter ses_permission
code-sessions status
code-sessions filter ses_error
code-sessions status
code-sessions filter ses_toolerr
code-sessions status
code-sessions filter ses_stopped
code-sessions status
code-sessions filter ses_done
code-sessions status
code-sessions filter ses_idle
code-sessions status
code-sessions filter running
code-sessions status
code-sessions filter question
code-sessions status
code-sessions filter permission
code-sessions status
code-sessions filter tool-error
code-sessions status
code-sessions filter done
code-sessions status
SCRIPT

set +e
TRICH_SECRET_TOKEN="$S_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
  PATH="$S_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$S_SOCK" --token-file "$S_TOKEN" --role edit \
  --work "$S_WORK" --exit-after-ready --script "$S_DIR/probe.txt" \
  --ppm "$S_DIR/probe.ppm" --width 800 --height 400 \
  >"$S_DIR/probe.out" 2>"$S_DIR/probe.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 260 host exited $rc" >&2
  cat "$S_DIR/probe.out" "$S_DIR/probe.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$S_DIR/probe.err" || {
  echo "test: 260 host missing ready stage" >&2
  cat "$S_DIR/probe.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$S_DIR/probe.out"; then
  echo "test: 260 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$S_DIR/probe.out" >&2 || true
  exit 1
fi

node - "$S_DIR/probe.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 260 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const states = lines.filter(l => l.startsWith('info code_sessions_status ')).map(fields)
const bySelected = new Map(states.map(s => [s.selected, s]))
const want = {
  ses_running: 'running',
  ses_question: 'question',
  ses_permission: 'permission',
  ses_error: 'error',
  ses_toolerr: 'tool-error',
  ses_stopped: 'stopped',
  ses_done: 'done',
  ses_idle: 'idle',
}
for (const [id, state] of Object.entries(want)) {
  const row = bySelected.get(id)
  if (!row || row.state !== state)
    fail(`state mismatch for ${id}: ${JSON.stringify(row)} want=${state}`)
}
const expectSelected = { running: 'ses_running', question: 'ses_question',
  permission: 'ses_permission', 'tool-error': 'ses_toolerr', done: 'ses_done' }
for (const [state, id] of Object.entries(expectSelected)) {
  const hit = states.filter(s => s.state === state && s.selected === id)
  if (!hit.length)
    fail(`state filter missing for ${state}: ${JSON.stringify(states)}`)
}
if (!lines.some(l => /^info code_sessions_select .* id="ses_running" .*state=running /))
  fail('select log missing state field: ' + JSON.stringify(lines.filter(l => /code_sessions_select/.test(l))))
console.log('  Code Sessions first-column state glyphs/state filter PASS')
NODE

if ! [ -s "$S_DIR/probe.ppm" ]; then
  echo "test: 260 missing PPM" >&2
  exit 1
fi
for f in "$S_DIR"/*.out "$S_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    echo "test: 260 token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS Code Sessions first-column status"
