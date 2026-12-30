#!/bin/sh
# weight: 2500
set -eu

. "$(dirname "$0")/lib.sh"

# 225. Standalone Code Sessions browser builtin surface:
# code sessions command/script open, list roots, toggle subagents, filter,
# open/focus, delete confirm, status/logs, PPM, token non-leak.

S_DIR="$TMP/code-sessions"
S_RUNTIME="$S_DIR/runtime"
S_WORK="$S_DIR/work"
S_SOCK="$S_RUNTIME/context.sock"
S_TOKEN="$S_RUNTIME/token"
S_FIXTURE="$S_DIR/assist.events.jsonl"
S_BIN="$S_DIR/bin"

mkdir -p "$S_RUNTIME" "$S_WORK" "$S_BIN" "$S_DIR/steps"
chmod 700 "$S_RUNTIME"
printf 'hello\n' >"$S_WORK/notes.txt"
cp "$SCRIPT_DIR/assist-extras.events.jsonl" "$S_FIXTURE"
printf '%s\n' \
  '{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_last","ordinal":0}}' \
  '{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_last","ordinal":0,"text":"Latest answer omega"}}' \
  >>"$S_FIXTURE"

PATH="$S_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S_RUNTIME" --work "$S_WORK" \
  --context-id ctx-code-sessions --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S_FIXTURE" \
  >"$S_DIR/svc.out" 2>"$S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 225 service exited early" >&2
    cat "$S_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S_SOCK" ] || {
  echo "test: 225 context socket did not appear" >&2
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
assist on
code-sessions open
code-sessions status
code-sessions toggle
code-sessions status
code-sessions filter parser
code-sessions status
code-sessions filter omega
code-sessions status
code-sessions filter
code-sessions filter adopted
code-sessions status
code-sessions select ses_adopt_1
code-sessions prompt-delete
key y
code-sessions filter
code-sessions status
code-sessions select ses_main
code-sessions activate
assist sections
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
  echo "test: 225 host exited $rc" >&2
  cat "$S_DIR/probe.out" "$S_DIR/probe.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$S_DIR/probe.err" || {
  echo "test: 225 host missing ready stage" >&2
  cat "$S_DIR/probe.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$S_DIR/probe.out"; then
  echo "test: 225 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$S_DIR/probe.out" >&2 || true
  exit 1
fi

node - "$S_DIR/probe.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 225 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const opens = lines.filter(l => l.startsWith('info code_sessions_open ')).map(fields)
if (!opens.some(o => o.ok === '1' && o.total === '1' && o.show_subagents === '0'))
  fail('initial root list missing: ' + JSON.stringify(opens))
const states = lines.filter(l => l.startsWith('info code_sessions_status ')).map(fields)
if (!states.some(s => s.total === '1' && s.count === '1' && s.current === '0' &&
    s.first_len === '18' && s.last_len === '19'))
  fail('initial status/first-last message lengths missing: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_toggle show_subagents=1 source=script$/.test(l)))
  fail('toggle subagents missing')
if (!states.some(s => s.show_subagents === '1' && Number(s.total) > 1))
  fail('subagents not listed after toggle: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_filter filter_len=6 source=script$/.test(l)))
  fail('filter command missing')
if (!states.some(s => s.filter_len === '6' && s.selected === 'ses_main' && s.total === '8'))
  fail('filtered status missing: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_filter filter_len=5 source=script$/.test(l)) ||
    !states.some(s => s.filter_len === '5' && s.total === '1'))
  fail('most-recent message filter missing: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_action action=delete id="ses_adopt_1" ok=1 response_ok=1 code= no_mutation=0 source=prompt$/.test(l)))
  fail('delete confirm did not succeed: ' + JSON.stringify(lines.filter(l => /code_sessions_action|host_prompt_result/.test(l))))
if (!lines.some(l => /^info code_sessions_action action=open id="ses_main" result=switched ok=1 no_mutation=0 source=script$/.test(l)))
  fail('open/activate session switch missing')
if (!lines.some(l => /surface=code-sessions/.test(l)))
  fail('builtin code-sessions view missing')
console.log('  Code Sessions browser list/toggle/filter/delete/open PASS')
NODE

cat >"$S_DIR/keys.txt" <<'SCRIPT'
assist on
code-sessions open
key t
code-sessions status
key s
text second
key Enter
code-sessions status
key s
text parser
key Enter
code-sessions status
key s
keys C-a C-k
key Enter
code-sessions status
key d
key Escape
code-sessions status
key n
code-sessions status
key N
key Escape
key C-x k
code-sessions status
key Enter
key n
assist status
code-sessions open
key N
text New From Browser
key Enter
code-sessions open
code-sessions status
SCRIPT
set +e
TRICH_SECRET_TOKEN="$S_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
  PATH="$S_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$S_SOCK" --token-file "$S_TOKEN" --role edit \
  --work "$S_WORK" --exit-after-ready --script "$S_DIR/keys.txt" \
  --ppm "$S_DIR/keys.ppm" --width 800 --height 400 \
  >"$S_DIR/keys.out" 2>"$S_DIR/keys.err"
krc=$?
set -e
if [ "$krc" -ne 0 ]; then
  echo "test: 225 keys host exited $krc" >&2
  cat "$S_DIR/keys.out" "$S_DIR/keys.err" >&2 || true
  exit 1
fi
if grep -q 'script_step .*response_ok=0' "$S_DIR/keys.out"; then
  echo "test: 225 rejected key script action" >&2
  grep 'script_step .*response_ok=0' "$S_DIR/keys.out" >&2 || true
  exit 1
fi
node - "$S_DIR/keys.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 225 keys ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const states = lines.filter(l => l.startsWith('info code_sessions_status ')).map(fields)
if (!lines.some(l => /^info code_sessions_toggle show_subagents=1 source=key$/.test(l)))
  fail('key t toggle missing')
if (!states.some(s => s.show_subagents === '1' && Number(s.total) > 1))
  fail('key toggle did not expand list: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_filter filter_len=6 source=prompt$/.test(l)))
  fail('search prompt filter missing: ' + JSON.stringify(lines.filter(l => /code_sessions_filter|prompt_result/.test(l))))
if (!states.some(s => s.filter_len === '6' && s.total === '1'))
  fail('search filtered list missing: ' + JSON.stringify(states))
if (!lines.some(l => /^info code_sessions_delete_prompt id="ses_main" source=key$/.test(l)))
  fail('key d delete prompt missing')
if (!lines.some(l => /host_prompt_dialog_action .*kind=code-sessions-delete .*action=cancel/.test(l)))
  fail('delete prompt Escape cancel missing')
if (!lines.some(l => /^info code_sessions_action action=open id="ses_main" result=switched ok=1 no_mutation=0 source=key$/.test(l)))
  fail('key Enter open missing')
const news = lines.filter(l => l.startsWith('info code_sessions_new ')).map(fields)
if (news.length < 2 ||
    !news.every(n => n.ok === '1' && /\/code-sessions\/work$/.test(n.dir) && n.source === 'key'))
  fail('key N new-session log missing/wrong dir: ' + JSON.stringify(news))
const keyOpens = lines.filter(l => /^info code_new action=open source=key /.test(l))
if (keyOpens.length !== 2)
  fail('key N code-new open count mismatch (lowercase n must be no-op): ' + keyOpens.length)
if (!lines.some(l => /^info code_new action=open source=key /.test(l)))
  fail('key N did not open code-new draft')
if (!lines.some(l => /^info code_new action=cancel_noop .*focus=title/.test(l)))
  fail('Escape on code-new draft was not cancel_noop')
if (!lines.some(l => /op=close-buffer .*"view":"view-[0-9]+"/.test(l)))
  fail('C-x k did not close code-new draft')
if (!lines.some(l => /"action":"create","title":"New From Browser","agent":"planner"/.test(l)))
  fail('key N submit did not create titled session: ' + JSON.stringify(lines.filter(l => /code-session /.test(l))))
if (!lines.some(l => /host_prompt_result kind=code-new action=submit .*response_ok=1/.test(l)))
  fail('key N submit result missing')
if (states[states.length - 1].active !== '1' ||
    Number(states[states.length - 1].total) !== Number(states[0].total) + 1)
  fail('new session not in Code Sessions dir list: ' + JSON.stringify(states))
console.log('  Code Sessions browser real key/prompt flow PASS')
NODE

if ! [ -s "$S_DIR/probe.ppm" ]; then
  echo "test: 225 missing PPM" >&2
  exit 1
fi
for f in "$S_DIR"/*.out "$S_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    echo "test: 225 token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS standalone Code Sessions browser"
