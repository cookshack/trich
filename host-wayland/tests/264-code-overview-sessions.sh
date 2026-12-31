#!/bin/sh
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 264. Code Overview sessions section: live main sessions from the current
# service context are listed below attention rows, across work dirs, sorted with
# idle buffers first (then stopped, error, busy/running) and deterministic
# title/id tie-break. Subagents and closed Code Sessions history rows are never
# listed. Enter on a session row focuses that session with the code-overview
# action (no base_seq), even after a concurrent service seq bump.

O_DIR="$TMP/overview-sessions"
O_RUNTIME="$O_DIR/runtime"
O_WORK="$O_DIR/work"
O_SOCK="$O_RUNTIME/context.sock"
O_TOKEN="$O_RUNTIME/token"
O_FIXTURE="$O_DIR/sessions.events.jsonl"
mkdir -p "$O_RUNTIME" "$O_WORK"
chmod 700 "$O_RUNTIME"
printf 'x\n' >"$O_WORK/notes.txt"

cat >"$O_FIXTURE" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_busy","title":"ZZ busy","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_busy"}}
{"type":"session.created","data":{"sessionID":"ses_error","title":"MM error","agent":"build"}}
{"type":"session.status","data":{"sessionID":"ses_error","status":{"type":"error"}}}
{"type":"session.created","data":{"sessionID":"ses_stopped","title":"BB stopped","agent":"build"}}
{"type":"session.status","data":{"sessionID":"ses_stopped","status":{"type":"stopped"}}}
{"type":"session.created","data":{"sessionID":"ses_idle_b","title":"AB idle two","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_idle_b"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_idle_b"}}
{"type":"session.created","data":{"sessionID":"ses_idle_a","title":"AA idle","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_idle_a"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_idle_a"}}
{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_idle_a","title":"AA subagent","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_sub"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_sub"}}
JSONL

O_WORK_JSON=$(printf '%s' "$O_WORK" | sed 's/\\/\\\\/g; s/"/\\"/g')
cat >"$O_RUNTIME/code-sessions-catalog.json" <<JSON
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
      "work": "$O_WORK_JSON",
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
chmod 600 "$O_RUNTIME/code-sessions-catalog.json"

"$GO_WRAPPER" --service socket --runtime-dir "$O_RUNTIME" \
  --work "$O_WORK" --context-id ctx-code-overview-sessions --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$O_FIXTURE" \
  --opencode-supervisor "$O_DIR/does-not-exist" \
  >"$O_DIR/svc.out" 2>"$O_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$O_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 264 service exited early" >&2
    cat "$O_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$O_SOCK" ] || {
  echo "test: 264 context socket did not appear" >&2
  cat "$O_DIR/svc.err" >&2 || true
  exit 1
}
O_TOKEN_VALUE=$(cat "$O_TOKEN")

cat >"$O_DIR/live-bump.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"builtin","action":"select","surface":"attention","cursor":1,"selected":"agent","line_count":5}}
EOF
wait_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$O_DIR/host.out" 2>/dev/null; do
    if ! kill -0 "$HPID" 2>/dev/null; then
      echo "test: 264 host exited before step $want" >&2
      cat "$O_DIR/host.out" "$O_DIR/host.err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 300 ]; then
      echo "test: 264 host timed out waiting for step $want" >&2
      cat "$O_DIR/host.out" "$O_DIR/host.err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}

mkfifo "$O_DIR/script.fifo"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$O_SOCK" --token-file "$O_TOKEN" --role edit \
  --work "$O_WORK" --exit-after-ready --script "$O_DIR/script.fifo" \
  --ppm-step-dir "$O_DIR/steps" --ppm "$O_DIR/overview.ppm" \
  --width 800 --height 400 \
  >"$O_DIR/host.out" 2>"$O_DIR/host.err" &
HPID=$!
HLIVE_PID=$HPID
exec 3<>"$O_DIR/script.fifo"
printf 'code-sessions open\n' >&3
wait_step 1
printf 'key A-g o\n' >&3
wait_step 2
printf 'attention-buffer status\n' >&3
wait_step 3
printf 'attention-buffer select ses_idle_b\n' >&3
wait_step 4
node "$AGENT_CLI" --socket "$O_SOCK" --token-file "$O_TOKEN" --role edit \
  --source agent --actor m264-overview --session ses_m264_bump \
  <"$O_DIR/live-bump.jsonl" \
  >"$O_DIR/live-bump.out" 2>"$O_DIR/live-bump.err"
grep -q '"ok":true' "$O_DIR/live-bump.out" || {
  echo "test: 264 agent seq bump request failed" >&2
  cat "$O_DIR/live-bump.out" "$O_DIR/live-bump.err" >&2 || true
  exit 1
}
printf 'attention-buffer submit\n' >&3
wait_step 5
printf 'key A-g o\n' >&3
wait_step 6
printf 'key n\n' >&3
wait_step 7
printf 'key N\n' >&3
wait_step 8
printf 'key A-g o\n' >&3
wait_step 9
printf 'click active 8 5\n' >&3
wait_step 10
exec 3>&-
set +e
wait "$HPID"
rc=$?
set -e
HPID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: 264 host exited $rc" >&2
  cat "$O_DIR/host.out" "$O_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$O_DIR/host.err" || {
  echo "test: 264 host missing ready stage" >&2
  cat "$O_DIR/host.err" >&2 || true
  exit 1
}

node - "$O_DIR/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { buffer: [], reqs: [], responses: [], focus: [], yells: [] }
for (const line of lines) {
  if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_focus ')) pending.focus.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { buffer: [], reqs: [], responses: [], focus: [], yells: [] }
    }
  }
}
function fail(msg) { console.error('test: 264 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 10; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
const status = step(3).buffer.filter(l => /^info attention_buffer_session /.test(l))
const order = status.map(l => {
  const m = l.match(/order=(\d+) index=(\d+) id=(\S+) status=(\S+) work=(\S*) title_len=(\d+) rank=(\d+)/)
  if (!m) fail('malformed session list line: ' + l)
  return { order: Number(m[1]), index: Number(m[2]), id: m[3], status: m[4], work: m[5], titleLen: Number(m[6]), rank: Number(m[7]) }
})
const ids = order.map(o => o.id)
const want = ['ses_idle_a', 'ses_idle_b', 'ses_stopped', 'ses_error', 'ses_busy']
if (JSON.stringify(ids) !== JSON.stringify(want))
  fail('live session sort mismatch: ' + JSON.stringify(ids))
if (ids.includes('ses_closed') || ids.includes('ses_sub'))
  fail('closed history or subagent leaked into session list: ' + JSON.stringify(ids))
if (order.some(o => o.order !== order.indexOf(o) || o.index !== order.indexOf(o)))
  fail('session order/index mismatch: ' + JSON.stringify(order))
if (order[0].rank !== 0 || order[1].rank !== 0 ||
    order[2].status !== 'stopped' ||
    order[3].status !== 'error' ||
    order[4].status !== 'busy')
  fail('session rank/status mismatch: ' + JSON.stringify(order))
if (order.some(o => !o.work.endsWith('/overview-sessions/work') || o.titleLen <= 0))
  fail('session work/title metadata missing: ' + JSON.stringify(order))
one(step(3).buffer, /^info attention_buffer_status active=1 .* total=0 selection=0 scroll=0 .* selected_id=ses_idle_a selected_kind=session source=script$/, 'status selects first idle session')
one(step(4).buffer, /^info attention_buffer_select index=1 id=ses_idle_b kind=session count=0 action=select source=script$/, 'select session by id')
if (step(4).buffer.some(l => /^info attention_buffer_select .* action=select source=script$/.test(l)) &&
    !step(4).buffer.some(l => /^info attention_buffer_select index=1 id=ses_idle_b kind=session count=0 action=select source=script$/.test(l)))
  fail('select session log mismatch')
const reqs = step(5).reqs.filter(l => /op=focus /.test(l))
if (reqs.length !== 1)
  fail('session activate focus request count mismatch: ' + JSON.stringify(reqs))
if (!/op=focus .*fields="session":"ses_idle_b"$/.test(reqs[0]))
  fail('session activate focus request mismatch: ' + reqs[0])
none(step(5).reqs, /op=attention /, 'session activate does not send attention request')
one(step(5).responses, /^info service_response .*ok=1 /, 'session activate response ok')
one(step(5).focus, /^info service_focus action=code-overview session=ses_idle_b .* ok=1 /, 'session activate focus action')
none(step(5).focus, /action=code-overview .*ok=0/, 'session activate after seq bump did not conflict')
one(step(5).buffer, /^info attention_buffer_activate index=1 kind=session id=ses_idle_b title_len=\d+ view=\S+ ok=1 code= source=script$/, 'session activate buffer log')
one(step(6).buffer, /^info attention_buffer_open ok=1 active=1 .* reused=1 source=command$/, 'A-g o reuses Code Overview')
one(step(7).buffer, /^info attention_buffer_select index=2 .* action=next source=key$/, 'lowercase n still moves next in Code Overview')
one(step(8).reqs, /op=builtin .*fields="action":"open","surface":"code-new","dir":"[^"]+"$/, 'N in Code Overview opens code-new draft in selected row dir')
one(step(9).buffer, /^info attention_buffer_open ok=1 active=1 .* source=command$/, 'A-g o reopens Code Overview after N')
none(step(10).buffer, /^info attention_buffer_activate /, 'blank click below rows activates nothing')
none(step(10).yells, /Attention changed/, 'blank click below rows does not yell stale attention')
if (!lines.some(l => /^info attention_code_new ok=1 dir="[^"]+" source=key$/.test(l)))
  fail('N in Code Overview attention_code_new log missing')
if (!lines.some(l => /^info code_new action=open source=key /.test(l)))
  fail('N in Code Overview code-new open missing')
console.log('  Code Overview sessions list/sort/idle-first/closed-skip/activate/seq-bump/N-new PASS')
NODE
check_ppm_ink "$O_DIR/steps/step-03.ppm" 800 400 1000
check_ppm_ink "$O_DIR/steps/step-05.ppm" 800 400 50

if grep -Fq "$O_TOKEN_VALUE" "$O_DIR/host.out" "$O_DIR/host.err" \
   "$O_DIR"/svc.* "$O_DIR"/live-bump.* 2>/dev/null; then
  echo "test: 264 capability token leaked into output/log" >&2
  exit 1
fi
echo "test: PASS Code Overview sessions section"
