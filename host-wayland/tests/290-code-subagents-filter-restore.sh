#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 290. Code buffer Assist subagents filter state persists across service and
# host restart: the per-root-session running-only state is service-backed,
# saved on the root external view in restore.json, restored for only the
# filtered buffer, and a fresh host seeds from service state without writing.
C290_DIR="$TMP/code-subagents-filter-restore"
C290_RT="$C290_DIR/runtime"
C290_WORK="$C290_DIR/work"
C290_SOCK="$C290_RT/context.sock"
C290_TOKEN="$C290_RT/token"
C290_RESTORE="$C290_DIR/restore.json"
C290_FIXTURE="$C290_DIR/lanes.events.jsonl"
mkdir -p "$C290_RT" "$C290_WORK"
chmod 700 "$C290_RT"
printf 'package parser\n' >"$C290_WORK/parser.go"
cat >"$C290_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_a","title":"Agent A","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_a"}}
{"type":"session.tool.called","data":{"sessionID":"ses_a","assistantMessageID":"msg_a","id":"call_ar","name":"subagent","input":{"description":"a running task","agent":"explore","prompt":"Run tests"},"metadata":{"sessionID":"ses_a_call_r"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_a_call_r","parentID":"ses_a","title":"a running task","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_a_call_r"}}
{"type":"session.tool.success","data":{"sessionID":"ses_a","assistantMessageID":"msg_a","id":"call_ar","name":"subagent","content":[{"type":"text","text":"The subagent is working in the background."}],"metadata":{"sessionID":"ses_a_call_r","truncated":false}},"created":1700000000001}
{"type":"session.tool.called","data":{"sessionID":"ses_a","assistantMessageID":"msg_a","id":"call_ad","name":"subagent","input":{"description":"a done task","agent":"explore","prompt":"Done work"},"metadata":{"sessionID":"ses_a_call_d"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_a_call_d","parentID":"ses_a","title":"a done task","agent":"explore"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_a_call_d"}}
{"type":"session.created","data":{"sessionID":"ses_a_adopt_r","parentID":"ses_a","title":"a active sub","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_a_adopt_r"}}
{"type":"session.created","data":{"sessionID":"ses_a_adopt_d","parentID":"ses_a","title":"a finished sub","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_a_adopt_d"}}
{"type":"session.created","data":{"sessionID":"ses_b","title":"Agent B","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_b"}}
{"type":"session.tool.called","data":{"sessionID":"ses_b","assistantMessageID":"msg_b","id":"call_br","name":"subagent","input":{"description":"b running task","agent":"explore","prompt":"Run tests"},"metadata":{"sessionID":"ses_b_call_r"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_b_call_r","parentID":"ses_b","title":"b running task","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_b_call_r"}}
{"type":"session.tool.success","data":{"sessionID":"ses_b","assistantMessageID":"msg_b","id":"call_br","name":"subagent","content":[{"type":"text","text":"The subagent is working in the background."}],"metadata":{"sessionID":"ses_b_call_r","truncated":false}},"created":1700000000001}
{"type":"session.tool.called","data":{"sessionID":"ses_b","assistantMessageID":"msg_b","id":"call_bd","name":"subagent","input":{"description":"b done task","agent":"explore","prompt":"Done work"},"metadata":{"sessionID":"ses_b_call_d"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_b_call_d","parentID":"ses_b","title":"b done task","agent":"explore"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_b_call_d"}}
{"type":"session.created","data":{"sessionID":"ses_b_adopt_r","parentID":"ses_b","title":"b active sub","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_b_adopt_r"}}
{"type":"session.created","data":{"sessionID":"ses_b_adopt_d","parentID":"ses_b","title":"b finished sub","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_b_adopt_d"}}
FIX

start_service() {
  "$GO_WRAPPER" --service socket --runtime-dir "$C290_RT" --work "$C290_WORK" \
    --context-id ctx-host-code-filter-restart --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$C290_FIXTURE" \
    --opencode-reattach-delay 100 --opencode-reattach-timeout 2000 \
    --restore-file "$C290_RESTORE" >"$C290_DIR/$1.out" 2>"$C290_DIR/$1.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$C290_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 290 service exited early ($1)" >&2
      cat "$C290_DIR/$1.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$C290_SOCK" ] || {
    echo "test: 290 service socket missing ($1)" >&2
    cat "$C290_DIR/$1.err" >&2 || true
    exit 1
  }
}

query_status() {
  cat >"$C290_DIR/status.jsonl" <<'STATUS'
{"op":"hello"}
{"op":"raw","request":{"op":"code-config","action":"status","session":"ses_a"}}
{"op":"raw","request":{"op":"code-config","action":"status","session":"ses_b"}}
STATUS
  node "$AGENT_CLI" --socket "$C290_SOCK" --token-file "$C290_TOKEN" --role edit \
    --source agent --actor cf-status --session ses_cf_status \
    <"$C290_DIR/status.jsonl" >"$C290_DIR/$1.out" 2>"$C290_DIR/$1.err" || {
    echo "test: 290 status query failed ($1)" >&2
    cat "$C290_DIR/$1.out" "$C290_DIR/$1.err" >&2 || true
    exit 1
  }
  C290_DIR="$C290_DIR" node - "$1" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.C290_DIR
const tag = process.argv[2]
const lines = fs.readFileSync(path.join(dir, tag + '.out'), 'utf8').split('\n')
  .filter(Boolean).map(l => { try { return JSON.parse(l) } catch { return null } })
  .filter(Boolean)
function filterFor(key) {
  const found = lines.filter(o => JSON.stringify(o).includes('"subagents_filter"') &&
                                  JSON.stringify(o).includes('"session_id":"ses_' + key + '"'))
  if (found.length !== 1) {
    console.error('test: 290 status for ses_' + key + ' not unique: ' + JSON.stringify(found))
    process.exit(1)
  }
  const m = JSON.stringify(found[0]).match(/"subagents_filter":"(active|all)"/)
  if (!m) {
    console.error('test: 290 status missing filter for ses_' + key + ': ' + JSON.stringify(found[0]))
    process.exit(1)
  }
  return m[1]
}
if (filterFor('a') !== 'active' || filterFor('b') !== 'all') {
  console.error('test: 290 ' + tag + ' filter mismatch: a=' + filterFor('a') +
                ' b=' + filterFor('b'))
  process.exit(1)
}
NODE
}

run_host() {
  tag=$1
  script=$2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
    --socket "$C290_SOCK" --token-file "$C290_TOKEN" \
    --host-token-file "$C290_RT/host-token" --role edit --work "$C290_WORK" \
    --exit-after-ms 1000 --script "$script" \
    --width 800 --height 400 --no-syntax \
    >"$C290_DIR/$tag.out" 2>"$C290_DIR/$tag.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 290 host $tag exited $rc" >&2
    cat "$C290_DIR/$tag.out" "$C290_DIR/$tag.err" >&2 || true
    exit 1
  fi
  require_stage "$C290_DIR/$tag.err" event_loop
  if grep -q 'response_ok=0' "$C290_DIR/$tag.out" "$C290_DIR/$tag.err"; then
    echo "test: 290 host $tag rejected an action" >&2
    grep 'response_ok=0' "$C290_DIR/$tag.out" "$C290_DIR/$tag.err" >&2 || true
    exit 1
  fi
}

check_snapshots() {
  tag=$1
  want=$2
  C290_DIR="$C290_DIR" node - "$tag" "$want" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.C290_DIR
const tag = process.argv[2]
const want = process.argv[3]
const lines = fs.readFileSync(path.join(dir, tag + '.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 290 ' + tag + ' ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const snaps = []
for (const s of secs) {
  if (s.key === 'main') snaps.push({ main: s, subagents: null, subsessions: null })
  else if (s.key === 'subagents' && snaps.length) snaps[snaps.length - 1].subagents = s
  else if (s.key === 'subsessions' && snaps.length) snaps[snaps.length - 1].subsessions = s
}
if (snaps.length !== 2) fail('expected 2 snapshots, got ' + snaps.length)
const expectRows = [['1', '1'], ['2', '2']]
for (let i = 0; i < 2; i++) {
  const s = snaps[i]
  if (!s.main || !s.subagents || !s.subsessions) fail('missing section in snapshot ' + i)
  if (s.main.rows !== '1') fail('main rows mismatch snapshot ' + i)
  if (s.subagents.rows !== expectRows[i][0] || s.subsessions.rows !== expectRows[i][1])
    fail('lane rows mismatch snapshot ' + i + ': ' + JSON.stringify(s))
}
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell ')).map(fields)
  .filter(c => c.action === 'code-subagents-filter')
if (cells.length !== 2 || cells[0].style !== 'filter-on' || cells[1].style !== 'filter-off')
  fail('filter cell styles mismatch: ' + JSON.stringify(cells))
if (want === 'fresh' && lines.some(l => /op=code-config .*subagents-filter/.test(l)))
  fail('fresh host wrote filter state')
NODE
}

# Initial service: turn filter on for ses_a only, leaving ses_b all-lanes.
start_service svc1
C290_TOKEN_VALUE=$(cat "$C290_TOKEN")
cat >"$C290_DIR/script1.txt" <<'SCRIPT'
assist on
focus ses_a
assist sections
assist footer
command run code subagents filter
assist sections
assist footer
focus ses_b
assist sections
assist footer
SCRIPT
run_host hostA "$C290_DIR/script1.txt"
if grep -Fq "$C290_TOKEN_VALUE" "$C290_DIR/hostA.out" "$C290_DIR/hostA.err" \
    "$C290_DIR/svc1.out" "$C290_DIR/svc1.err"; then
  echo "test: 290 capability token leaked" >&2
  exit 1
fi
C290_DIR="$C290_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.C290_DIR
const lines = fs.readFileSync(path.join(dir, 'hostA.out'), 'utf8').split('\n')
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const snaps = []
for (const s of secs) {
  if (s.key === 'main') snaps.push({ main: s, subagents: null, subsessions: null })
  else if (s.key === 'subagents' && snaps.length) snaps[snaps.length - 1].subagents = s
  else if (s.key === 'subsessions' && snaps.length) snaps[snaps.length - 1].subsessions = s
}
const rows = [['2', '2'], ['1', '1'], ['2', '2']]
if (snaps.length !== 3) { console.error('test: 290 hostA snapshots=' + snaps.length); process.exit(1) }
for (let i = 0; i < 3; i++) {
  const s = snaps[i]
  if (!s.subagents || s.subagents.rows !== rows[i][0] || s.subsessions.rows !== rows[i][1]) {
    console.error('test: 290 hostA rows mismatch ' + i + ': ' + JSON.stringify(s))
    process.exit(1)
  }
}
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell ')).map(fields)
  .filter(c => c.action === 'code-subagents-filter')
if (cells.length !== 3 || cells[0].style !== 'filter-off' ||
    cells[1].style !== 'filter-on' || cells[2].style !== 'filter-off') {
  console.error('test: 290 hostA cell styles mismatch: ' + JSON.stringify(cells))
  process.exit(1)
}
NODE

cat >"$C290_DIR/save.jsonl" <<'SAVE'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
SAVE
node "$AGENT_CLI" --socket "$C290_SOCK" --token-file "$C290_TOKEN" --role command \
  --session ses_cf_save <"$C290_DIR/save.jsonl" \
  >"$C290_DIR/save.out" 2>"$C290_DIR/save.err" || true
set +e
wait "$SVC_PID"
set -e
SVC_PID=""
[ -s "$C290_RESTORE" ] || {
  echo "test: 290 restore file missing" >&2
  cat "$C290_DIR/save.out" "$C290_DIR/save.err" >&2 || true
  exit 1
}
C290_RESTORE="$C290_RESTORE" node <<'NODE'
const fs = require('fs')
const doc = JSON.parse(fs.readFileSync(process.env.C290_RESTORE, 'utf8'))
const got = {}
for (const v of doc.views || []) {
  if (v.external) got[v.external.session_id] = v.external.subagents_filter || ''
}
if (got.ses_a !== 'active' || (got.ses_b || '') !== '' ||
    (got.ses_a_adopt_r || '') !== '' || (got.ses_b_call_r || '') !== '') {
  console.error('test: 290 restore file filter mismatch: ' + JSON.stringify(got))
  process.exit(1)
}
NODE

# Full restart: filter belongs to ses_a only and a fresh host must not write.
start_service svc2
C290_TOKEN_VALUE=$(cat "$C290_TOKEN")
sleep 0.4
query_status status_restored
cat >"$C290_DIR/script2.txt" <<'SCRIPT'
assist on
focus ses_a
assist sections
assist footer
focus ses_b
assist sections
assist footer
SCRIPT
run_host hostB "$C290_DIR/script2.txt"
check_snapshots hostB fresh
if grep -Fq "$C290_TOKEN_VALUE" "$C290_DIR/hostB.out" "$C290_DIR/hostB.err" \
    "$C290_DIR/svc2.out" "$C290_DIR/svc2.err"; then
  echo "test: 290 capability token leaked after restart" >&2
  exit 1
fi
query_status status_after_host

cat >"$C290_DIR/quit.jsonl" <<'QUIT'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT
node "$AGENT_CLI" --socket "$C290_SOCK" --token-file "$C290_TOKEN" --role command \
  --session ses_cf_quit <"$C290_DIR/quit.jsonl" \
  >"$C290_DIR/quit.out" 2>"$C290_DIR/quit.err" || true
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 290 Code subagents filter persists across host and service restarts"
