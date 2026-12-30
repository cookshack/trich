#!/bin/sh
# weight: 1800
set -eu

. "$(dirname "$0")/lib.sh"

# 245. Code Sessions history rows: closed catalog sessions appear in the
# default All browser list, c/toggle-closed hides/shows them, selection/filter
# and closed-row open route through code-session attach (structured failure
# without leaking); live session switching unchanged.

S_DIR="$TMP/code-sessions-history"
S_RUNTIME="$S_DIR/runtime"
S_WORK="$S_DIR/work"
S_SOCK="$S_RUNTIME/context.sock"
S_TOKEN="$S_RUNTIME/token"
S_FIXTURE="$S_DIR/history.events.jsonl"
S_BIN="$S_DIR/bin"

mkdir -p "$S_RUNTIME" "$S_WORK" "$S_BIN"
chmod 700 "$S_RUNTIME"
mkdir -p "$S_WORK/sub"
printf 'hello\n' >"$S_WORK/notes.txt"
cat >"$S_FIXTURE" <<'JSONL'
{"type":"session.created","data":{"sessionID":"ses_live","title":"Live one","agent":"build"}}
JSONL
WORK_JSON=$(printf '%s' "$S_WORK" | sed 's/\\/\\\\/g; s/"/\\"/g')
cat >"$S_RUNTIME/code-sessions-catalog.json" <<JSON
{
  "schema": "trich-code-session-catalog/v1",
  "entries": {
    "ses_closed": {
      "session_id": "ses_closed",
      "lane": "main",
      "lane_kind": "main",
      "buffer_id": "closed-buf",
      "workspace_id": "closed-buf",
      "adapter_id": "buf-closed-buf",
      "adapter": "opencode-closed-buf",
      "work": "$WORK_JSON",
      "title": "Closed history",
      "agent": "planner",
      "first_message": "first closed prompt",
      "last_message": "last closed answer",
      "status": "closed",
      "closed": true,
      "running": true,
      "created_at": 100,
      "updated_at": 200
    }
  }
}
JSON
chmod 600 "$S_RUNTIME/code-sessions-catalog.json"

PATH="$S_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S_RUNTIME" --work "$S_WORK" \
  --context-id ctx-code-sessions-history --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S_FIXTURE" \
  --opencode-supervisor "$S_DIR/does-not-exist" \
  >"$S_DIR/svc.out" 2>"$S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 245 service exited early" >&2
    cat "$S_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S_SOCK" ] || {
  echo "test: 245 context socket did not appear" >&2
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
code-sessions status
code-sessions filter closed
code-sessions status
code-sessions select ses_closed
code-sessions activate
code-sessions filter
code-sessions status
key c
code-sessions status
key c
code-sessions status
key t
code-sessions status
key Space
rawkey 57 down
rawkey 57 up
code-sessions select 0
open-dir sub
code-sessions open
code-sessions status
key n
key Escape
key C-x k
code-sessions status
key n
text Sub New Session
key Enter
code-sessions open
code-sessions status
open-dir ..
code-sessions open
code-sessions status
key q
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
  echo "test: 245 host exited $rc" >&2
  cat "$S_DIR/probe.out" "$S_DIR/probe.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$S_DIR/probe.err" || {
  echo "test: 245 host missing ready stage" >&2
  cat "$S_DIR/probe.err" >&2 || true
  exit 1
}
if grep 'script_step .*response_ok=0' "$S_DIR/probe.out" | grep -vq 'response_code=supervisor_unavailable'; then
  echo "test: 245 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$S_DIR/probe.out" >&2 || true
  exit 1
fi

node - "$S_DIR/probe.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 245 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const opens = lines.filter(l => l.startsWith('info code_sessions_open ')).map(fields)
if (!opens.some(o => o.ok === '1' && o.total === '2'))
  fail('default All list missing closed row: ' + JSON.stringify(opens))
const states = lines.filter(l => l.startsWith('info code_sessions_status ')).map(fields)
if (!states.some(s => s.total === '1' && s.filter_len === '6' &&
    s.selected === 'ses_closed' && s.closed === '1' && s.current === '0' &&
    s.running === '1'))
  fail('closed filter/select missing: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_select .* id="ses_closed" .*current=0 closed=1 running=1 /.test(l)))
  fail('closed select marker log missing')
if (!lines.some(l => /^info code_sessions_action action=open id="ses_closed" result=failed ok=0 no_mutation=1 source=script$/.test(l)))
  fail('closed open failure log missing: ' + JSON.stringify(lines.filter(l => /code_sessions_action/.test(l))))
if (!lines.some(l => /^info code_sessions_toggle_closed show_closed=0 source=key$/.test(l)) ||
    !lines.some(l => /^info code_sessions_toggle_closed show_closed=1 source=key$/.test(l)))
  fail('closed toggle key missing')
const afterHide = states.filter(s => s.filter_len === '0').map(s => s.total)
if (!afterHide.includes('1') || !afterHide.includes('2'))
  fail('hide/show closed totals missing: ' + JSON.stringify(states))
if (!lines.some(l => /surface=code-sessions/.test(l)))
  fail('builtin code-sessions view missing')
const csOpen = lines.filter(l => l.startsWith('info code_sessions_open ')).map(fields)
if (csOpen.length < 4 ||
    csOpen[0].view === csOpen[1].view ||
    !String(csOpen[0].dir).endsWith('/code-sessions-history/work') ||
    !String(csOpen[1].dir).endsWith('/code-sessions-history/work/sub') ||
    csOpen[1].reused !== '0' ||
    csOpen[2].view !== csOpen[1].view || csOpen[2].reused !== '1' ||
    csOpen[3].view !== csOpen[0].view || csOpen[3].reused !== '1')
  fail('per-dir sessions open/dir/reuse mismatch: ' + JSON.stringify(csOpen))
const news = lines.filter(l => l.startsWith('info code_sessions_new ')).map(fields)
if (news.length < 2 ||
    !news.every(n => n.ok === '1' && n.source === 'key' &&
        /\/code-sessions-history\/work\/sub$/.test(n.dir)))
  fail('key n new-session log missing/wrong sub dir: ' + JSON.stringify(news))
if (!lines.some(l => /^info code_new action=open source=key /.test(l)))
  fail('key n did not open code-new draft')
if (!lines.some(l => /^info code_new action=cancel_noop .*focus=title/.test(l)))
  fail('Escape on code-new draft was not cancel_noop')
if (!lines.some(l => /"action":"create","title":"Sub New Session","agent":"planner"/.test(l)))
  fail('key n submit did not create titled session')
if (!states.some(s => s.active === '1' && s.total === '1' && s.count === '1' &&
    /^ses_created_/.test(s.selected)))
  fail('new session not listed in sub Code Sessions view: ' + JSON.stringify(states))
if (states[states.length - 1].active !== '1' || states[states.length - 1].total !== '2')
  fail('sub session leaked into root Code Sessions view: ' + JSON.stringify(states.slice(-3)))
const pageDowns = lines.filter(l => /^info code_sessions_select .* action=page-down source=key$/.test(l))
if (pageDowns.length < 2)
  fail('script/physical Space page-down missing: ' + JSON.stringify(lines.filter(l => /code_sessions_select/.test(l))))
if (!lines.some(l => /^info host_bury action=bury source=key ok=1 result=ok/.test(l)))
  fail('q bury missing: ' + JSON.stringify(lines.filter(l => /host_bury/.test(l))))
console.log('  Code Sessions closed history rows/toggle/filter/open-route/per-dir/q-space PASS')
NODE

if ! [ -s "$S_DIR/probe.ppm" ]; then
  echo "test: 245 missing PPM" >&2
  exit 1
fi
for f in "$S_DIR"/*.out "$S_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    echo "test: 245 token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS Code Sessions closed history browser"
