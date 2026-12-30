#!/bin/sh
# weight: 1600
set -eu

. "$(dirname "$0")/lib.sh"

# 257. Code Sessions buffers are per-directory and keep their own directory
# no matter which other buffer is focused. Two ByDir Code Sessions buffers
# (root and sub) live in split panes; focusing a Code buffer in one directory
# must not switch the other pane's Code Sessions rows to another dir's view.
# Running `code sessions` for the current directory focuses the existing
# per-dir buffer (reused=1, same view id) rather than creating a duplicate.

S_DIR="$TMP/code-sessions-per-dir"
S_RUNTIME="$S_DIR/runtime"
S_WORK="$S_DIR/work"
S_SOCK="$S_RUNTIME/context.sock"
S_TOKEN="$S_RUNTIME/token"
S_FIXTURE="$S_DIR/events.jsonl"
S_BIN="$S_DIR/bin"

mkdir -p "$S_RUNTIME" "$S_WORK/sub" "$S_BIN"
chmod 700 "$S_RUNTIME"
printf 'hello\n' >"$S_WORK/notes.txt"
printf 'sub\n' >"$S_WORK/sub/inside.txt"
cat >"$S_FIXTURE" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_live","title":"Live root","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_live"}}
JSONL

WORK_JSON=$(printf '%s' "$S_WORK" | sed 's/\\/\\\\/g; s/"/\\"/g')
SUB_JSON=$(printf '%s' "$S_WORK/sub" | sed 's/\\/\\\\/g; s/"/\\"/g')
cat >"$S_RUNTIME/code-sessions-catalog.json" <<JSON
{
  "schema": "trich-code-session-catalog/v1",
  "entries": {
    "ses_closed_root": {
      "session_id": "ses_closed_root",
      "lane": "main",
      "lane_kind": "main",
      "buffer_id": "closed-root-buf",
      "workspace_id": "closed-root-buf",
      "adapter_id": "buf-closed-root-buf",
      "adapter": "opencode-closed-root-buf",
      "work": "$WORK_JSON",
      "title": "Closed root",
      "agent": "planner",
      "first_message": "root closed prompt",
      "last_message": "root closed answer",
      "status": "closed",
      "closed": true,
      "running": false,
      "created_at": 100,
      "updated_at": 200
    },
    "ses_closed_sub": {
      "session_id": "ses_closed_sub",
      "lane": "main",
      "lane_kind": "main",
      "buffer_id": "closed-sub-buf",
      "workspace_id": "closed-sub-buf",
      "adapter_id": "buf-closed-sub-buf",
      "adapter": "opencode-closed-sub-buf",
      "work": "$SUB_JSON",
      "title": "Closed sub",
      "agent": "planner",
      "first_message": "sub closed prompt",
      "last_message": "sub closed answer",
      "status": "closed",
      "closed": true,
      "running": false,
      "created_at": 100,
      "updated_at": 200
    }
  }
}
JSON
chmod 600 "$S_RUNTIME/code-sessions-catalog.json"

PATH="$S_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S_RUNTIME" --work "$S_WORK" \
  --context-id ctx-code-sessions-per-dir --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S_FIXTURE" \
  --opencode-supervisor "$S_DIR/does-not-exist" \
  >"$S_DIR/svc.out" 2>"$S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 257 service exited early" >&2
    cat "$S_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S_SOCK" ] || {
  echo "test: 257 context socket did not appear" >&2
  cat "$S_DIR/svc.err" >&2 || true
  exit 1
}
S_TOKEN_VALUE=$(cat "$S_TOKEN")
cleanup() {
  kill "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
}
trap cleanup EXIT

cat >"$S_DIR/probe.txt" <<SCRIPT
code-sessions open
code-sessions status
pane split vertical
open-dir $S_WORK/sub
code-sessions open
code-sessions status
pane focus pane-0
command run most recent agent
code-sessions status
code-sessions open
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
  echo "test: 257 host exited $rc" >&2
  cat "$S_DIR/probe.out" "$S_DIR/probe.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$S_DIR/probe.err" || {
  echo "test: 257 host missing ready stage" >&2
  cat "$S_DIR/probe.err" >&2 || true
  exit 1
}
if grep 'script_step .*response_ok=0' "$S_DIR/probe.out" | grep -vq 'response_code=supervisor_unavailable'; then
  echo "test: 257 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$S_DIR/probe.out" >&2 || true
  exit 1
fi

node - "$S_DIR/probe.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 257 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const opens = lines.filter(l => l.startsWith('info code_sessions_open ')).map(fields)
if (opens.length < 3) fail('expected code sessions opens: ' + JSON.stringify(opens))
if (!String(opens[0].dir).endsWith('/code-sessions-per-dir/work') ||
    !String(opens[1].dir).endsWith('/code-sessions-per-dir/work/sub') ||
    opens[0].view === opens[1].view)
  fail('per-dir open did not create distinct root/sub views: ' + JSON.stringify(opens))
const states = lines.filter(l => l.startsWith('info code_sessions_status ')).map(fields)
if (states.length < 4) fail('missing code sessions status states: ' + JSON.stringify(states))
// State 0: root browser focused (live + closed root rows).
if (states[0].pane !== 'pane-0' || Number(states[0].total) !== 2)
  fail('root browser initial rows mismatch: ' + JSON.stringify(states[0]))
// State 1: sub browser focused (only sub closed row).
if (states[1].pane !== 'pane-1' || Number(states[1].total) !== 1 ||
    states[1].selected !== 'ses_closed_sub')
  fail('sub browser initial rows mismatch: ' + JSON.stringify(states[1]))
// State 2: Code buffer focused in pane-0; the other pane still presents the
// sub Code Sessions buffer and must not borrow the root (or first) view's dir.
if (states[2].pane !== 'pane-1' || Number(states[2].total) !== 1 ||
    states[2].selected !== 'ses_closed_sub')
  fail('sub browser rows changed while Code buffer focused: ' + JSON.stringify(states[2]))
// State 3: running code sessions in the root dir reuses the existing root
// view (same id, reused=1) and shows root rows again.
if (opens[2].reused !== '1' || opens[2].view !== opens[0].view ||
    !String(opens[2].dir).endsWith('/code-sessions-per-dir/work') ||
    Number(states[3].total) !== 2)
  fail('code sessions reuse of existing root view mismatch: ' + JSON.stringify({open: opens[2], state: states[3]}))
console.log('  Code Sessions per-dir isolation/reuse in split panes PASS')
NODE

if ! [ -s "$S_DIR/probe.ppm" ]; then
  echo "test: 257 missing PPM" >&2
  exit 1
fi
for f in "$S_DIR"/*.out "$S_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    echo "test: 257 token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS Code Sessions per-dir isolation/reuse"
