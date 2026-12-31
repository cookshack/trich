#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 11. M6-T20 host Code session switcher: service-client domain.sessions
#     parsing (id/session/session_id, title, agent, lane, view, status) with
#     additive logs; C-x j/k session cycle and C-x l picker prompt (numeric
#     1-based, id or title selection, cursor editing, Escape cancel, stale /
#     no-session structured no-op); script `session next|prev|select|picker`;
#     focus request with session + base_seq + window audit; one-shot stale
#     conflict no-op; active session/status/overlay rendering + PPM evidence.
M6T20_DIR="$TMP/m6t20"
M6T20_RUNTIME="$M6T20_DIR/runtime"
M6T20_WORK="$M6T20_DIR/work"
M6T20_SOCK="$M6T20_RUNTIME/context.sock"
M6T20_TOKEN="$M6T20_RUNTIME/token"
M6T20_STEPS_A="$M6T20_DIR/steps-a"
M6T20_STEPS_LIVE="$M6T20_DIR/steps-live"
M6T20_FIXTURE="$ROOT/logic-go/fixtures/opencode-session.events.jsonl"
mkdir -p "$M6T20_RUNTIME" "$M6T20_WORK" "$M6T20_STEPS_A" "$M6T20_STEPS_LIVE"
chmod 700 "$M6T20_RUNTIME"
printf 'package parser\n' >"$M6T20_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M6T20_RUNTIME" \
  --work "$M6T20_WORK" --context-id ctx-host-m6t20 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M6T20_FIXTURE" \
  >"$M6T20_DIR/svc.out" 2>"$M6T20_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6T20_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6T20 socket service exited early" >&2
    cat "$M6T20_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6T20_SOCK" ] || {
  echo "test: M6T20 context socket did not appear" >&2
  cat "$M6T20_DIR/svc.err" >&2 || true
  exit 1
}
M6T20_TOKEN_VALUE=$(cat "$M6T20_TOKEN")

cat >"$M6T20_DIR/script-a.txt" <<'EOF'
session select ses_main
session next
session next
session prev
command run session previous
key C-x j
key C-x j
key C-x l
text 2
key Enter
key C-x l
text Fix parser
key Enter
key C-x l
text ses_sub
key Enter
key C-x l
text bogus
key Enter
key Escape
key C-x l
text 9
key Escape
session select ses_main
session select scan tests
session select bogus
session select 1
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6T20_SOCK" --token-file "$M6T20_TOKEN" --role edit \
  --exit-after-ready --script "$M6T20_DIR/script-a.txt" \
  --ppm-step-dir "$M6T20_STEPS_A" --ppm "$M6T20_DIR/m6t20-a.ppm" \
  --width 800 --height 400 >"$M6T20_DIR/a.out" 2>"$M6T20_DIR/a.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6T20 host A exited $rc" >&2
  cat "$M6T20_DIR/a.out" "$M6T20_DIR/a.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6T20_DIR/a.err" || {
  echo "test: M6T20 host A missing ready stage" >&2
  cat "$M6T20_DIR/a.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6T20_DIR/a.out"; then
  echo "test: M6T20 host A rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6T20_DIR/a.out" >&2 || true
  cat "$M6T20_DIR/a.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6T20_DIR/a.out"; then
  echo "test: M6T20 host A saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6T20_DIR/a.out" >&2 || true
  cat "$M6T20_DIR/a.out" >&2 || true
  exit 1
fi
grep -q '^info service_session .*id=ses_main parent=.* lane=main lane_kind=main .*view=view-1 title="Fix parser" agent=build$' "$M6T20_DIR/a.out" || {
  echo "test: M6T20 service_session main agent/additive field missing" >&2
  grep '^info service_session ' "$M6T20_DIR/a.out" | head -4 >&2 || true
  exit 1
}
grep -q '^info service_session .*id=ses_sub parent=ses_main lane=subagent .*agent=explore$' "$M6T20_DIR/a.out" || {
  echo "test: M6T20 service_session subagent agent/additive field missing" >&2
  grep '^info service_session ' "$M6T20_DIR/a.out" | head -4 >&2 || true
  exit 1
}
node - "$M6T20_DIR/a.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
const allItems = []
const allSwitchers = []
let pending = { reqs: [], prompts: [], errors: [], statuses: [], pickers: [], focus: [], responses: [], switches: [], items: [], switchers: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info session_picker ')) pending.pickers.push(line)
  else if (line.startsWith('info service_focus ')) pending.focus.push(line)
  else if (line.startsWith('info session_switch ')) pending.switches.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_switcher ')) {
    pending.switchers.push(line)
    allSwitchers.push(line)
  }
  else if (line.startsWith('info service_switcher_item ')) {
    pending.items.push(line)
    allItems.push(line)
  }
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], prompts: [], errors: [], statuses: [], pickers: [], focus: [], responses: [], switches: [], items: [], switchers: [] }
    }
  }
}
function fail(msg) { console.error('test: M6T20-A ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function req(n, re) { one(step(n).reqs, re, 'step ' + n + ' request') }
function focusLine(n, re) { one(step(n).focus, re, 'step ' + n + ' service_focus') }
function status(n, re) { one(step(n).statuses, re, 'step ' + n + ' host_status') }
function prompt(n, re) { one(step(n).prompts, re, 'step ' + n + ' host_prompt') }
for (let n = 1; n <= 27; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
for (const n of [1, 24, 27]) {
  req(n, /op=focus base_seq=\d+ fields="session":"ses_main"$/)
  focusLine(n, /action=select session=ses_main view=view-1 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/)
  if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(n).line))
    fail('step ' + n + ' did not focus main session: ' + step(n).line)
}
for (const n of [2, 4, 6, 25]) {
  req(n, /op=focus base_seq=\d+ fields="session":"ses_sub"$/)
  focusLine(n, /action=(next|prev|select) session=ses_sub view=view-2 ok=1 code= reason= .*no_mutation=0 source=window actor=window$/)
  if (!/focus=view-2 .*active_title="Task: scan tests/.test(step(n).line))
    fail('step ' + n + ' did not focus subagent session: ' + step(n).line)
}
for (const n of [3, 5, 7]) {
  req(n, /op=focus base_seq=\d+ fields="session":"ses_main"$/)
  focusLine(n, /action=(next|prev) session=ses_main view=view-1 ok=1 .*no_mutation=0 source=window actor=window$/)
}
// Todo 104: clean Sessions header, no key legends in status/prompt/overlay logs.
if (!lines.some(l => /^info host_ui_text kind=session-picker text="Sessions" source=render$/.test(l)))
  fail('clean Sessions header log missing')
for (const l of lines) {
  if (/Enter select|Esc\/C-g cancel|Esc cancel|Up\/Down select/.test(l))
    fail('removed session-picker key legend leaked: ' + l)
}
// Picker opens with active selection, highlights numeric/id/title matches.
prompt(8, /^info host_prompt active=1 kind=session-picker target= session=ses_main text="" event=open$/)
one(allItems, /index=0 id=ses_main title="Fix parser" agent=build lane=main lane_kind=main view=view-1 status=busy active=1/, 'initial main switcher item')
one(allItems, /index=1 id=ses_sub title="scan tests" agent=explore lane=subagent lane_kind=call view=view-2 status=done active=0/, 'initial sub switcher item')
one(allSwitchers, /count=2 active_session=ses_main active_index=0/, 'initial switcher summary')
one(step(8).pickers, /active=1 selection=0 selection_id=ses_main count=2 active_session=ses_main text="" event=open$/, 'step 8 picker')
status(8, /^info host_status text="Host prompt \[session-picker\]:" theme=dark$/)
one(step(9).pickers, /selection=1 selection_id=ses_sub .*text="2" event=edit$/, 'step 9 numeric selection')
status(9, /Host prompt \[session-picker\]: 2"/)
req(10, /op=focus base_seq=\d+ fields="session":"ses_sub"$/)
focusLine(10, /action=picker session=ses_sub view=view-2 ok=1 .*no_mutation=0 source=window actor=window$/)
prompt(10, /kind=session-picker target= session=ses_main text="2" event=submit$/)
one(step(10).responses, /^info service_response .*ok=1 /, 'step 10 response')
status(10, /status: Task: scan tests .*  ses_sub/)
prompt(11, /kind=session-picker target= session=ses_sub text="" event=open$/)
one(step(12).pickers, /selection=0 selection_id=ses_main .*text="Fix parser" event=edit$/, 'step 12 title selection')
status(12, /Host prompt \[session-picker\]: Fix parser"/)
req(13, /op=focus base_seq=\d+ fields="session":"ses_main"$/)
focusLine(13, /action=picker session=ses_main view=view-1 ok=1 .*no_mutation=0 source=window actor=window$/)
one(step(15).pickers, /selection=1 selection_id=ses_sub .*text="ses_sub" event=edit$/, 'step 15 id selection')
req(16, /op=focus base_seq=\d+ fields="session":"ses_sub"$/)
focusLine(16, /action=picker session=ses_sub view=view-2 ok=1 .*no_mutation=0 source=window actor=window$/)
// Unknown/stale picker target stays open, reports structured error, sends no focus.
one(step(19).errors, /^info host_prompt_error kind=session-picker target= reason=session_not_found$/, 'step 19 stale picker error')
none(step(19).reqs, /op=focus /, 'step 19 stale picker')
none(step(19).focus, /./, 'step 19 stale picker focus log')
none(step(19).prompts, /event=(submit|cancel)$/, 'step 19 stale picker prompt close')
prompt(20, /kind=session-picker .*text="bogus" event=cancel$/)
none(step(20).reqs, /op=focus /, 'step 20 picker cancel')
none(step(20).focus, /./, 'step 20 picker cancel focus log')
one(step(22).pickers, /selection=1 selection_id=ses_sub .*text="9" event=edit$/, 'step 22 out-of-range selection fallback')
prompt(23, /kind=session-picker .*text="9" event=cancel$/)
none(step(23).reqs, /op=focus /, 'step 23 picker cancel')
// Script select unknown target is a local structured no-op, no request/mutation.
one(step(26).focus, /^info service_focus action=select session=bogus view= ok=0 code= reason=session_not_found base_seq=\d+ seq=\d+ focus=view-2 no_mutation=1 source=window actor=window$/, 'step 26 script stale selection')
one(step(26).switches, /^info session_switch action=select target=bogus view= ok=0 code= reason=session_not_found base_seq=\d+ seq=\d+ focus=view-2 no_mutation=1 source=window actor=window$/, 'step 26 switch log')
none(step(26).reqs, /op=focus /, 'step 26 stale script selection')
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(27).line))
  fail('step 27 numeric script select failed: ' + step(27).line)
NODE
check_ppm_ink "$M6T20_STEPS_A/step-02.ppm" 800 400 50
check_ppm_ink "$M6T20_STEPS_A/step-08.ppm" 800 400 100
check_ppm_ink "$M6T20_STEPS_A/step-09.ppm" 800 400 100
check_ppm_ink "$M6T20_STEPS_A/step-10.ppm" 800 400 50
check_ppm_ink "$M6T20_STEPS_A/step-12.ppm" 800 400 100
check_ppm_ink "$M6T20_STEPS_A/step-20.ppm" 800 400 50
check_ppm_ink "$M6T20_DIR/m6t20-a.ppm" 800 400 50
if cmp -s "$M6T20_STEPS_A/step-01.ppm" "$M6T20_STEPS_A/step-02.ppm"; then
  echo "test: M6T20 cycle main->sub PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6T20_STEPS_A/step-07.ppm" "$M6T20_STEPS_A/step-08.ppm"; then
  echo "test: M6T20 picker prompt open overlay PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6T20_STEPS_A/step-08.ppm" "$M6T20_STEPS_A/step-09.ppm"; then
  echo "test: M6T20 picker selection highlight PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6T20_STEPS_A/step-09.ppm" "$M6T20_STEPS_A/step-10.ppm"; then
  echo "test: M6T20 picker submit focus/sub PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6T20_STEPS_A/step-11.ppm" "$M6T20_STEPS_A/step-12.ppm"; then
  echo "test: M6T20 picker title selection PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6T20_STEPS_A/step-19.ppm" "$M6T20_STEPS_A/step-20.ppm"; then
  echo "test: M6T20 picker cancel PPM did not change" >&2
  exit 1
fi

# Stale base_seq conflict: host stays blocked on the script fifo while an
# agent update bumps service seq, so the next session cycle uses stale
# base_seq and must be a one-shot structured conflict no-op (no retry, no
# extra mutation), then the following cycle succeeds with the fresh view.
cat >"$M6T20_DIR/live-focus.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"focus","session":"ses_sub"}}
EOF
wait_m6t20_live_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$M6T20_DIR/live.out" 2>/dev/null; do
    if ! kill -0 "$HPID" 2>/dev/null; then
      echo "test: M6T20 live host exited before step $want" >&2
      cat "$M6T20_DIR/live.out" "$M6T20_DIR/live.err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 200 ]; then
      echo "test: M6T20 live host timed out waiting for step $want" >&2
      cat "$M6T20_DIR/live.out" "$M6T20_DIR/live.err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}
mkfifo "$M6T20_DIR/live.fifo"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$M6T20_SOCK" --token-file "$M6T20_TOKEN" --role edit \
  --exit-after-ready --script "$M6T20_DIR/live.fifo" \
  --ppm-step-dir "$M6T20_STEPS_LIVE" --ppm "$M6T20_DIR/m6t20-live.ppm" \
  --width 800 --height 400 \
  >"$M6T20_DIR/live.out" 2>"$M6T20_DIR/live.err" &
HPID=$!
HLIVE_PID=$HPID
exec 3<>"$M6T20_DIR/live.fifo"
printf 'session select ses_main\n' >&3
wait_m6t20_live_step 1
node "$AGENT_CLI" --socket "$M6T20_SOCK" --token-file "$M6T20_TOKEN" --role edit \
  --source agent --actor m6t20-live --session ses_m6t20_live \
  <"$M6T20_DIR/live-focus.jsonl" \
  >"$M6T20_DIR/live-focus.out" 2>"$M6T20_DIR/live-focus.err"
grep -q '"ok":true' "$M6T20_DIR/live-focus.out" || {
  echo "test: M6T20 live agent focus update failed" >&2
  cat "$M6T20_DIR/live-focus.out" "$M6T20_DIR/live-focus.err" >&2 || true
  exit 1
}
printf 'session next\n' >&3
wait_m6t20_live_step 2
printf 'session next\n' >&3
wait_m6t20_live_step 3
exec 3>&-
set +e
wait "$HPID"
rc=$?
set -e
HPID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: M6T20 live host exited $rc" >&2
  cat "$M6T20_DIR/live.out" "$M6T20_DIR/live.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6T20_DIR/live.err" || {
  echo "test: M6T20 live host missing ready stage" >&2
  cat "$M6T20_DIR/live.err" >&2 || true
  exit 1
}
grep -q '^info service_event .*audit_source=agent audit_actor=m6t20-live' "$M6T20_DIR/live.out" || {
  echo "test: M6T20 live host did not receive external agent update" >&2
  grep '^info service_event ' "$M6T20_DIR/live.out" | tail -4 >&2 || true
  exit 1
}
node - "$M6T20_DIR/live.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], responses: [], focus: [], switches: [], events: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_focus ')) pending.focus.push(line)
  else if (line.startsWith('info session_switch ')) pending.switches.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], responses: [], focus: [], switches: [], events: [] }
    }
  }
}
function fail(msg) { console.error('test: M6T20-LIVE ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
if (!/response_ok=1 /.test(step(1).line)) fail('step 1 response_ok mismatch: ' + step(1).line)
if (!/response_ok=0 response_code=conflict /.test(step(2).line))
  fail('step 2 stale conflict script_step mismatch: ' + step(2).line)
one(step(2).responses, /^info service_response .*ok=0 .*code=conflict /, 'step 2 conflict response')
one(step(2).focus, /^info service_focus action=next session=ses_sub view=view-2 ok=0 code=conflict reason=service_error base_seq=\d+ seq=\d+ focus=view-2 no_mutation=1 source=window actor=window$/, 'step 2 conflict focus')
if (step(2).focus.some(l => / ok=1 /.test(l)))
  fail('step 2 stale conflict retried/mutated focus: ' + JSON.stringify(step(2).focus))
one(step(2).switches, /^info session_switch action=next target=ses_sub .*ok=0 code=conflict reason=service_error .*no_mutation=1 source=window actor=window$/, 'step 2 conflict switch')
if (!/response_ok=1 /.test(step(3).line)) fail('step 3 response_ok mismatch: ' + step(3).line)
one(step(3).focus, /^info service_focus action=next session=ses_main view=view-1 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/, 'step 3 recovery focus')
const m2 = step(2).focus[0].match(/seq=(\d+)/)
const m3 = step(3).focus[0].match(/seq=(\d+)/)
if (Number(m3[1]) !== Number(m2[1]) + 1)
  fail('conflict bumped seq or recovery did not: step2 seq=' + m2[1] + ' step3 seq=' + m3[1])
NODE
check_ppm_ink "$M6T20_STEPS_LIVE/step-01.ppm" 800 400 50
check_ppm_ink "$M6T20_STEPS_LIVE/step-02.ppm" 800 400 50
check_ppm_ink "$M6T20_STEPS_LIVE/step-03.ppm" 800 400 50
check_ppm_ink "$M6T20_DIR/m6t20-live.ppm" 800 400 50

# No-session fixture: cycle/select/picker and keys are structured no-ops with
# no focus request, no prompt open, and no seq mutation.
M6T20_EMPTY="$M6T20_DIR/empty.events.jsonl"
printf '{"type":"server.connected","data":{}}\n' >"$M6T20_EMPTY"
M6T20E_DIR="$M6T20_DIR/empty"
M6T20E_RUNTIME="$M6T20E_DIR/runtime"
M6T20E_WORK="$M6T20E_DIR/work"
M6T20E_SOCK="$M6T20E_RUNTIME/context.sock"
M6T20E_TOKEN="$M6T20E_RUNTIME/token"
M6T20E_STEPS="$M6T20E_DIR/steps"
mkdir -p "$M6T20E_RUNTIME" "$M6T20E_WORK" "$M6T20E_STEPS"
chmod 700 "$M6T20E_RUNTIME"
"$GO_WRAPPER" --service socket --runtime-dir "$M6T20E_RUNTIME" \
  --work "$M6T20E_WORK" --context-id ctx-host-m6t20e --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M6T20_EMPTY" \
  >"$M6T20E_DIR/svc.out" 2>"$M6T20E_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6T20E_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6T20E socket service exited early" >&2
    cat "$M6T20E_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6T20E_SOCK" ] || {
  echo "test: M6T20E context socket did not appear" >&2
  cat "$M6T20E_DIR/svc.err" >&2 || true
  exit 1
}
M6T20E_TOKEN_VALUE=$(cat "$M6T20E_TOKEN")
cat >"$M6T20E_DIR/script.txt" <<'EOF'
session next
session prev
session select ses_none
session picker
key C-x j
session prev
key C-x l
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6T20E_SOCK" --token-file "$M6T20E_TOKEN" --role edit \
  --exit-after-ready --script "$M6T20E_DIR/script.txt" \
  --ppm-step-dir "$M6T20E_STEPS" --ppm "$M6T20E_DIR/m6t20e.ppm" \
  --width 800 --height 400 >"$M6T20E_DIR/e.out" 2>"$M6T20E_DIR/e.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6T20E host exited $rc" >&2
  cat "$M6T20E_DIR/e.out" "$M6T20E_DIR/e.err" >&2 || true
  exit 1
fi
grep -q '^info service_switcher count=0 active_session= active_index=-1' "$M6T20E_DIR/e.out" || {
  echo "test: M6T20E service_switcher zero-session summary missing" >&2
  grep '^info service_switcher ' "$M6T20E_DIR/e.out" | head -3 >&2 || true
  exit 1
}
if grep -q 'window_request .*op=focus' "$M6T20E_DIR/e.out"; then
  echo "test: M6T20E no-session switch sent a focus request" >&2
  grep 'window_request ' "$M6T20E_DIR/e.out" >&2 || true
  exit 1
fi
if grep -q 'host_prompt .*kind=session-picker' "$M6T20E_DIR/e.out"; then
  echo "test: M6T20E no-session picker opened a prompt" >&2
  grep 'host_prompt ' "$M6T20E_DIR/e.out" >&2 || true
  exit 1
fi
for action in next prev select picker; do
  grep -q "^info session_switch action=$action .*ok=0 code= reason=no_sessions .*no_mutation=1 source=window actor=window$" "$M6T20E_DIR/e.out" || {
    echo "test: M6T20E no-session structured no-op missing for $action" >&2
    grep '^info session_switch ' "$M6T20E_DIR/e.out" >&2 || true
    exit 1
  }
done
[ "$(grep -c '^info session_switch ' "$M6T20E_DIR/e.out")" -eq 7 ] || {
  echo "test: M6T20E no-session switch log count mismatch" >&2
  grep '^info session_switch ' "$M6T20E_DIR/e.out" >&2 || true
  exit 1
}
if grep -q '^info session_switch .* ok=1 ' "$M6T20E_DIR/e.out"; then
  echo "test: M6T20E no-session switch reported success" >&2
  exit 1
fi
check_ppm_ink "$M6T20E_STEPS/step-01.ppm" 800 400 50
check_ppm_ink "$M6T20E_DIR/m6t20e.ppm" 800 400 50

if grep -Fq "$M6T20_TOKEN_VALUE" "$M6T20_DIR"/*.out "$M6T20_DIR"/*.err \
   "$M6T20_DIR"/svc.* "$M6T20_WORK"/* "$M6T20_DIR"/live-focus.* 2>/dev/null; then
  echo "test: M6T20 capability token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -Fq "$M6T20E_TOKEN_VALUE" "$M6T20E_DIR"/*.out "$M6T20E_DIR"/*.err \
   "$M6T20E_DIR"/svc.* "$M6T20E_WORK"/* 2>/dev/null; then
  echo "test: M6T20E capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: M6T20E context died after host detach" >&2; exit 1; }
cat >"$M6T20E_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6T20E_SOCK" --token-file "$M6T20E_TOKEN" --role command \
  --session ses_m6t20e_quit <"$M6T20E_DIR/quit.jsonl" \
  >"$M6T20E_DIR/quit.out" 2>"$M6T20E_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M6T20E service quit exit want 0 got $rc" >&2; cat "$M6T20E_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$M6T20E_SOCK" ] && [ ! -e "$M6T20E_TOKEN" ] || { echo "test: M6T20E service cleanup incomplete" >&2; exit 1; }
echo "test: PASS M6-T20 host Code session switcher cycle/picker/select/cancel/stale/no-session/status/overlay/PPM under Weston"

# 12. Attention overview buffer: service-client attention entry parsing and
#     additive service_attention_entry logs unchanged; A-g o opens/creates the
#     regular pane-local builtin buffer (surface attention, title Attention,
#     modeline/modeline metadata, ring/Buffers membership, persistent record),
#     reuses/focuses the existing buffer, lists live attention entries with
#     selection highlight, keyboard/script scrolling + q bury + Escape close,
#     Enter activates the selected entry via one-shot attention focus with
#     base_seq + window audit; script `attention-buffer open|close|bury|status|
#     refresh|select <index|id|row_id|kind>|next|prev|activate|page-up|page-down|
#     top|bottom`; empty attention domain renders blank content (no
#     empty-state text) with no attention request; live stale conflict one-shot
#     no-op; A-g n attention next and C-x > unbound; PPM/status/token checks under
#     headless Weston.
M6T21_DIR="$TMP/m6t21"
M6T21_RUNTIME="$M6T21_DIR/runtime"
M6T21_WORK="$M6T21_DIR/work"
M6T21_SOCK="$M6T21_RUNTIME/context.sock"
M6T21_TOKEN="$M6T21_RUNTIME/token"
M6T21_STEPS_A="$M6T21_DIR/steps-a"
M6T21_STEPS_SCROLL="$M6T21_DIR/steps-scroll"
M6T21_STEPS_LIVE="$M6T21_DIR/steps-live"
M6T21_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M6T21_RUNTIME" "$M6T21_WORK" "$M6T21_STEPS_A" \
  "$M6T21_STEPS_SCROLL" "$M6T21_STEPS_LIVE"
chmod 700 "$M6T21_RUNTIME"
printf 'package parser\n' >"$M6T21_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M6T21_RUNTIME" \
  --work "$M6T21_WORK" --context-id ctx-host-m6t21 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M6T21_FIXTURE" \
  >"$M6T21_DIR/svc.out" 2>"$M6T21_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6T21_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6T21 socket service exited early" >&2
    cat "$M6T21_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6T21_SOCK" ] || {
  echo "test: M6T21 context socket did not appear" >&2
  cat "$M6T21_DIR/svc.err" >&2 || true
  exit 1
}
M6T21_TOKEN_VALUE=$(cat "$M6T21_TOKEN")

cat >"$M6T21_DIR/script-a.txt" <<'EOF'
attention list
attention focus perm_sub
key A-g o
attention-buffer select perm_2
attention-buffer submit
key A-g o
attention-buffer select question
attention-buffer submit
key A-g o
key Down
key Up
key End
key Home
key Enter
key A-g o
key A-g n
key C-x >
key A-g o
attention-buffer status
attention-buffer select 99
attention-buffer submit
key A-g o
key q
key A-g o
key Escape
key A-g o
click-control attention
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6T21_SOCK" --token-file "$M6T21_TOKEN" --role edit \
  --exit-after-ready --script "$M6T21_DIR/script-a.txt" \
  --ppm-step-dir "$M6T21_STEPS_A" --ppm "$M6T21_DIR/m6t21-a.ppm" \
  --width 800 --height 400 >"$M6T21_DIR/a.out" 2>"$M6T21_DIR/a.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6T21 host A exited $rc" >&2
  cat "$M6T21_DIR/a.out" "$M6T21_DIR/a.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6T21_DIR/a.err" || {
  echo "test: M6T21 host A missing ready stage" >&2
  cat "$M6T21_DIR/a.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6T21_DIR/a.out"; then
  echo "test: M6T21 host A rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6T21_DIR/a.out" >&2 || true
  cat "$M6T21_DIR/a.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6T21_DIR/a.out"; then
  echo "test: M6T21 host A saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6T21_DIR/a.out" >&2 || true
  cat "$M6T21_DIR/a.out" >&2 || true
  exit 1
fi
if grep -q 'Host prompt \[attention-overlay\]\|attention_overlay\|kind=attention-overlay' "$M6T21_DIR/a.out"; then
  echo "test: M6T21 attention overlay path still active" >&2
  grep 'attention-overlay\|attention_overlay' "$M6T21_DIR/a.out" >&2 || true
  exit 1
fi
grep -q '^info attention_control action=next source=pointer ok=1 count=5 x=572\.00 y=3\.00 w=22\.00 h=18\.00$' "$M6T21_DIR/a.out" || {
  echo "test: M6T21 top-bar attention icon click geometry missing" >&2
  grep '^info attention_control ' "$M6T21_DIR/a.out" >&2 || true
  exit 1
}
grep -q '^info service_domain attention=5 sessions=2 permission=3 question=2 tool_error=0 error=0' "$M6T21_DIR/a.out" || {
  echo "test: M6T21 service_domain counts missing" >&2
  grep '^info service_domain \|^info service_attention ' "$M6T21_DIR/a.out" >&2 || true
  exit 1
}
grep -q '^info service_attention index=4 kind=permission id=perm_sub session=ses_sub view=view-2 action=edit row_id=permission:perm_sub title="Task: scan tests (explore agent)"' "$M6T21_DIR/a.out" || {
  echo "test: M6T21 existing service_attention line missing/changed" >&2
  grep '^info service_attention ' "$M6T21_DIR/a.out" >&2 || true
  exit 1
}
grep -q '^info service_attention_entry index=4 parsed_index=-1 kind=permission id=perm_sub title="Task: scan tests (explore agent)" session=ses_sub view=view-2 message="" action=edit row_id=permission:perm_sub has_index=0$' "$M6T21_DIR/a.out" || {
  echo "test: M6T21 service_attention_entry additive log missing" >&2
  grep '^info service_attention_entry ' "$M6T21_DIR/a.out" | head -8 >&2 || true
  exit 1
}
node - "$M6T21_DIR/a.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let order = []
const blank = () => ({
  reqs: [], prompts: [], errors: [], statuses: [], buffer: [], focus: [],
  results: [], responses: [], events: [], cursors: []
})
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info service_domain ')) order.push('domain')
  else if (line.startsWith('info service_attention ')) {
    const m = line.match(/^info service_attention index=(\d+) /)
    if (m) order.push('attention:' + m[1])
  }
  else if (line.startsWith('info service_attention_entry ')) {
    const m = line.match(/index=(\d+) /)
    if (m) order.push('entry:' + m[1])
  }
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info attention_focus ')) pending.focus.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: M6T21-A ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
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
function req(n, re) { one(step(n).reqs, re, 'step ' + n + ' request') }
function noReq(n, re) { none(step(n).reqs, re || /op=attention/, 'step ' + n + ' request') }
function buf(n, re) { one(step(n).buffer, re, 'step ' + n + ' attention buffer') }
function focusLine(n, re) { one(step(n).focus, re, 'step ' + n + ' attention_focus') }
function status(n, re) { one(step(n).statuses, re, 'step ' + n + ' host_status') }
// Clean header log and no removed key legends / overlay prompt traces.
if (!lines.some(l => /^info host_ui_text kind=attention text="Code Overview" source=render$/.test(l)))
  fail('clean attention buffer header log missing')
for (const l of lines) {
  if (/Enter open|Enter focus|Enter select|Esc cancel|Esc\/C-g cancel|Up\/Down select|Esc\/C-g cancel/.test(l))
    fail('removed attention key legend leaked: ' + l)
  if (/Host prompt \[attention-overlay\]|attention_overlay|kind=attention-overlay/.test(l))
    fail('attention overlay trace leaked: ' + l)
}
for (let n = 1; n <= 27; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Existing service line order preserved; additive entry logs follow each entry.
for (const label of [ 'domain', 'attention:0', 'attention:1', 'attention:2', 'attention:3', 'attention:4' ]) {
  if (!order.includes(label)) fail('missing log order label ' + label)
}
if (order.indexOf('domain') > order.indexOf('attention:0'))
  fail('service_domain no longer precedes service_attention: ' + JSON.stringify(order.slice(0, 12)))
// Step 1: existing attention script list unchanged.
req(1, /op=attention base_seq=\d+ fields="action":"list"$/)
one(step(1).responses, /^info service_response .*ok=1 /, 'step 1 list response')
// Step 2: focus subagent view via attention focus.
req(2, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"perm_sub"$/)
if (!/focus=view-2 .*active_title="Task: scan tests/.test(step(2).line))
  fail('step 2 focus perm_sub did not focus subagent: ' + step(2).line)
// Step 3: A-g o opens/creates the builtin attention buffer (not an overlay).
req(3, /op=builtin base_seq=-?\d+ fields="action":"open","surface":"attention"$/)
buf(3, /^info attention_buffer_open ok=1 active=1 pane=\S+ total=5 selection=0 scroll=0 reused=0 source=command$/)
none(step(3).prompts, /./, 'step 3 attention buffer is not a prompt')
none(step(3).reqs, /op=attention /, 'step 3 builtin open only')
// Step 4: script select by id highlights index 1 without a request.
noReq(4)
buf(4, /^info attention_buffer_select index=1 id=perm_2 kind=permission count=5 action=select source=script$/)
// Step 5: activate selected entry sends one-shot focus index 1.
req(5, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|permission:perm_2"$/)
focusLine(5, /^info attention_focus action=submit target=perm_2 selection=1 field=attention_id value=view-[0-9]+\|permission:perm_2 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/)
buf(5, /^info attention_buffer_activate index=1 kind=permission id=perm_2 title_len=\d+ view=view-1 ok=1 code= source=script$/)
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(5).line))
  fail('step 5 activate did not focus main view: ' + step(5).line)
// Step 6: A-g o re-focuses/reuses the existing attention buffer record.
req(6, /op=builtin base_seq=-?\d+ fields="action":"open","surface":"attention"$/)
buf(6, /^info attention_buffer_open ok=1 active=1 .* selection=1 scroll=0 reused=1 source=command$/)
// Step 7-8: script select by kind question -> index 2; submit focuses it.
noReq(7)
buf(7, /^info attention_buffer_select index=2 id=form_1 kind=question count=5 action=select source=script$/)
req(8, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|question:form_1"$/)
focusLine(8, /^info attention_focus action=submit target=form_1 selection=2 field=attention_id value=view-[0-9]+\|question:form_1 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/)
// Steps 9-14: reopen preserved selection, keyboard navigation + Enter focus.
req(9, /op=builtin .*"surface":"attention"$/)
buf(9, /^info attention_buffer_open ok=1 active=1 .* selection=2 .* reused=1 source=command$/)
buf(10, /^info attention_buffer_select index=3 .* action=next source=key$/)
buf(11, /^info attention_buffer_select index=2 .* action=prev source=key$/)
buf(12, /^info attention_buffer_select index=5 id=ses_main kind=session count=5 action=end source=key$/)
buf(13, /^info attention_buffer_select index=0 id=perm_1 .* action=home source=key$/)
req(14, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|permission:perm_1"$/)
focusLine(14, /^info attention_focus action=submit target=perm_1 selection=0 field=attention_id value=view-[0-9]+\|permission:perm_1 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/)
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(14).line))
  fail('step 14 Enter focus did not focus main: ' + step(14).line)
// Steps 15-17: reopen then A-g n attention next; C-x > is unbound.
req(15, /op=builtin .*"surface":"attention"$/)
req(16, /op=attention base_seq=\d+ fields="action":"next"$/)
one(step(16).responses, /^info service_response .*ok=1 /, 'step 16 next response')
noReq(17)
none(step(17).reqs, /./, 'step 17 C-x > unbound no request')
// Steps 18-21: reopen, status/list, unmatched select no-op, submit current.
req(18, /op=builtin .*"surface":"attention"$/)
buf(18, /^info attention_buffer_open ok=1 active=1 .* reused=1 source=command$/)
buf(19, /^info attention_buffer_status active=1 pane=\S+ total=5 selection=0 scroll=0 rows=\d+ selected_id=perm_1 selected_kind=permission source=script$/)
one(step(19).buffer, /^info attention_buffer_item index=0 kind=permission id=perm_1 view=view-1 title_len=\d+ selected=1$/, 'step 19 list item 0')
buf(20, /^info attention_buffer_select index=-1 id= kind= count=0 action=no_match source=script$/)
noReq(20)
req(21, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|permission:perm_1"$/)
focusLine(21, /^info attention_focus action=submit target=perm_1 selection=0 field=attention_id value=view-[0-9]+\|permission:perm_1 ok=1 .* focus=view-1 /)
// Steps 22-26: reopen, q bury keeps record (reused reopen), Escape closes the
// buffer record, A-g o creates a fresh one (reused=0).
req(22, /op=builtin .*"surface":"attention"$/)
buf(22, /^info attention_buffer_open ok=1 active=1 .* reused=1 source=command$/)
buf(23, /^info attention_buffer_close action=bury .* source=key$/)
none(step(23).reqs, /op=close-buffer/, 'step 23 q bury keeps record')
req(24, /op=builtin .*"surface":"attention"$/)
buf(24, /^info attention_buffer_open ok=1 active=1 .* reused=1 source=command$/)
buf(25, /^info attention_buffer_close action=close .* source=key$/)
one(step(25).reqs, /op=close-buffer /, 'step 25 Escape close-buffer request')
req(26, /op=builtin .*"surface":"attention"$/)
buf(26, /^info attention_buffer_open ok=1 active=1 .* reused=0 source=command$/)
// Step 27: top-bar Attention click with pending attention advances like A-g n.
req(27, /op=attention base_seq=\d+ fields="action":"next"$/)
NODE
check_ppm_ink "$M6T21_STEPS_A/step-03.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_A/step-05.ppm" 800 400 50
check_ppm_ink "$M6T21_STEPS_A/step-19.ppm" 800 400 100
check_ppm_ink "$M6T21_DIR/m6t21-a.ppm" 800 400 50
for pair in "03 04 select-highlight" "05 06 focus-vs-reopen" \
            "12 13 end-home" "21 22 focus-vs-reopen" "23 24 bury-vs-reopen" \
            "25 26 closed-vs-fresh"; do
  a=${pair%% *}
  rest=${pair#* }
  b=${rest%% *}
  label=${rest#* }
  if cmp -s "$M6T21_STEPS_A/step-$a.ppm" "$M6T21_STEPS_A/step-$b.ppm"; then
    echo "test: M6T21 attention buffer PPM unchanged ($label: $a -> $b)" >&2
    exit 1
  fi
done

# Small window scroll/page test: content rows shrink below 5 so the buffer
# scrolls its entry window while keeping selection visible; q buries it.
cat >"$M6T21_DIR/script-scroll.txt" <<'EOF'
attention-buffer open
attention-buffer status
axis vertical 3
key Page_Down
key Down
key Up
key Space
key Backspace
attention-buffer page-down
attention-buffer page-up
key Home
key End
key q
key A-g o
attention-buffer status
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6T21_SOCK" --token-file "$M6T21_TOKEN" --role edit \
  --exit-after-ready --script "$M6T21_DIR/script-scroll.txt" \
  --ppm-step-dir "$M6T21_STEPS_SCROLL" --ppm "$M6T21_DIR/m6t21-scroll.ppm" \
  --width 500 --height 130 >"$M6T21_DIR/scroll.out" 2>"$M6T21_DIR/scroll.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6T21 scroll host exited $rc" >&2
  cat "$M6T21_DIR/scroll.out" "$M6T21_DIR/scroll.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$M6T21_DIR/scroll.out"; then
  echo "test: M6T21 scroll host rejected an action" >&2
  grep 'script_step .*response_ok=0' "$M6T21_DIR/scroll.out" >&2 || true
  exit 1
fi
node - "$M6T21_DIR/scroll.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { buffer: [], reqs: [] }
for (const line of lines) {
  if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { buffer: [], reqs: [] }
    }
  }
}
function fail(msg) { console.error('test: M6T21-SCROLL ' + msg); process.exit(1) }
function one(n, re, desc) {
  const s = steps[n]
  if (!s) fail('missing step ' + n)
  if (!s.buffer.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(s.buffer.slice(-8)))
}
for (let n = 1; n <= 15; n++)
  if (!/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response_ok mismatch: ' + steps[n].line)
one(2, /^info attention_buffer_status active=1 .* total=5 selection=0 scroll=0 rows=[1-4] /, 'open rows')
one(3, /^info attention_buffer_scroll delta=\d+ total=5 scroll=[1-4] old_scroll=0 selection=[0-5] rows=[1-4] moved=1 source=axis$/, 'axis scroll down')
one(4, /^info attention_buffer_select index=[0-5] .* action=page-down source=key$/, 'Page_Down')
one(5, /^info attention_buffer_select index=[0-5] .* action=next source=key$/, 'Down')
one(6, /^info attention_buffer_select index=[0-5] .* action=prev source=key$/, 'Up')
one(7, /^info attention_buffer_select index=[0-5] .* action=page-down source=key$/, 'Space page down')
one(8, /^info attention_buffer_select index=[0-5] .* action=page-up source=key$/, 'Backspace page up')
one(9, /^info attention_buffer_select index=[0-5] .* action=page-down source=script$/, 'script page-down')
one(10, /^info attention_buffer_select index=[0-5] .* action=page-up source=script$/, 'script page-up')
one(11, /^info attention_buffer_select index=0 .* action=home source=key$/, 'Home')
one(12, /^info attention_buffer_select index=5 id=ses_main .* action=end source=key$/, 'End')
one(13, /^info attention_buffer_close action=bury .* source=key$/, 'q bury')
one(14, /^info attention_buffer_open ok=1 active=1 .* selection=5 .* reused=1 source=command$/, 'reopen keeps selection')
one(15, /^info attention_buffer_status active=1 .*selection=5 scroll=[0-5] .*source=script$/, 'reopen status keeps selection/scroll')
NODE
check_ppm_ink "$M6T21_STEPS_SCROLL/step-01.ppm" 500 130 20
check_ppm_ink "$M6T21_DIR/m6t21-scroll.ppm" 500 130 20
if cmp -s "$M6T21_STEPS_SCROLL/step-03.ppm" "$M6T21_STEPS_SCROLL/step-02.ppm"; then
  echo "test: M6T21 scroll axis PPM did not change" >&2
  exit 1
fi

# Live seq bump: host blocks on the script fifo after selecting, an agent
# builtin select update bumps service seq without moving focus, then submit
# still focuses the valid item (attention focus omits base_seq; no conflict
# no-op/no retry); a second submit also succeeds. The rows stay live-updated.
cat >"$M6T21_DIR/live-bump.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"builtin","action":"select","surface":"attention","cursor":2,"selected":"agent","line_count":5}}
EOF
wait_m6t21_live_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$M6T21_DIR/live.out" 2>/dev/null; do
    if ! kill -0 "$HPID" 2>/dev/null; then
      echo "test: M6T21 live host exited before step $want" >&2
      cat "$M6T21_DIR/live.out" "$M6T21_DIR/live.err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 200 ]; then
      echo "test: M6T21 live host timed out waiting for step $want" >&2
      cat "$M6T21_DIR/live.out" "$M6T21_DIR/live.err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}
mkfifo "$M6T21_DIR/live.fifo"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$M6T21_SOCK" --token-file "$M6T21_TOKEN" --role edit \
  --exit-after-ready --script "$M6T21_DIR/live.fifo" \
  --ppm-step-dir "$M6T21_STEPS_LIVE" --ppm "$M6T21_DIR/m6t21-live.ppm" \
  --width 800 --height 400 \
  >"$M6T21_DIR/live.out" 2>"$M6T21_DIR/live.err" &
HPID=$!
HLIVE_PID=$HPID
exec 3<>"$M6T21_DIR/live.fifo"
printf 'attention-buffer open\n' >&3
wait_m6t21_live_step 1
printf 'attention-buffer select perm_2\n' >&3
wait_m6t21_live_step 2
node "$AGENT_CLI" --socket "$M6T21_SOCK" --token-file "$M6T21_TOKEN" --role edit \
  --source agent --actor m6t21-live --session ses_m6t21_live \
  <"$M6T21_DIR/live-bump.jsonl" \
  >"$M6T21_DIR/live-bump.out" 2>"$M6T21_DIR/live-bump.err"
grep -q '"ok":true' "$M6T21_DIR/live-bump.out" || {
  echo "test: M6T21 live agent builtin select update failed" >&2
  cat "$M6T21_DIR/live-bump.out" "$M6T21_DIR/live-bump.err" >&2 || true
  exit 1
}
printf 'attention-buffer submit\n' >&3
wait_m6t21_live_step 3
printf 'attention-buffer submit\n' >&3
wait_m6t21_live_step 4
exec 3>&-
set +e
wait "$HPID"
rc=$?
set -e
HPID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: M6T21 live host exited $rc" >&2
  cat "$M6T21_DIR/live.out" "$M6T21_DIR/live.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6T21_DIR/live.err" || {
  echo "test: M6T21 live host missing ready stage" >&2
  cat "$M6T21_DIR/live.err" >&2 || true
  exit 1
}
grep -q '^info service_event .*audit_source=agent audit_actor=m6t21-live' "$M6T21_DIR/live.out" || {
  echo "test: M6T21 live host did not receive external agent update" >&2
  grep '^info service_event ' "$M6T21_DIR/live.out" | tail -4 >&2 || true
  exit 1
}
node - "$M6T21_DIR/live.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
const blank = () => ({ reqs: [], responses: [], focus: [], buffer: [], events: [], errors: [], yells: [] })
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info attention_focus ')) pending.focus.push(line)
  else if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: M6T21-LIVE ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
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
one(step(1).buffer, /^info attention_buffer_open ok=1 active=1 .* total=5 selection=0 .* source=script$/, 'step 1 open')
one(step(2).buffer, /^info attention_buffer_select index=1 id=perm_2 kind=permission count=5 action=select source=script$/, 'step 2 select')
none(step(1).reqs, /op=attention/, 'step 1 no attention request')
none(step(2).reqs, /op=attention/, 'step 2 no attention request')
if (!/response_ok=1 /.test(step(3).line))
  fail('step 3 live seq-bump submit should succeed: ' + step(3).line)
const req3 = step(3).reqs.filter(l => /op=attention/.test(l))
if (req3.length !== 1)
  fail('step 3 live seq-bump retried/extra request: ' + JSON.stringify(req3))
if (!/op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|permission:perm_2"$/.test(req3[0]))
  fail('step 3 live seq-bump focus request mismatch: ' + req3[0])
one(step(3).responses, /^info service_response .*ok=1 /, 'step 3 live focus response')
const focus3 = step(3).focus.filter(l => /^info attention_focus /.test(l))
if (focus3.length !== 1)
  fail('step 3 live focus log count mismatch: ' + JSON.stringify(focus3))
if (!/^info attention_focus action=submit target=perm_2 selection=1 field=attention_id value=view-[0-9]+\|permission:perm_2 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/.test(focus3[0]))
  fail('step 3 live focus log mismatch: ' + focus3[0])
one(step(3).buffer, /^info attention_buffer_activate index=1 kind=permission id=perm_2 title_len=\d+ view=view-1 ok=1 code= source=script$/, 'step 3 activate log')
none(step(3).yells, /Attention changed/, 'step 3 live focus did not yell stale')
none(step(3).yells, /attention_not_found/, 'step 3 live focus did not report missing')
if (!/response_ok=1 /.test(step(4).line))
  fail('step 4 follow-up submit response_ok mismatch: ' + step(4).line)
const req4 = step(4).reqs.filter(l => /op=attention/.test(l))
if (req4.length !== 1)
  fail('step 4 follow-up request count mismatch: ' + JSON.stringify(req4))
if (!/op=attention base_seq=\d+ fields="action":"focus","attention_id":"view-[0-9]+\|permission:perm_2"$/.test(req4[0]))
  fail('step 4 follow-up focus request mismatch: ' + req4[0])
one(step(4).responses, /^info service_response .*ok=1 /, 'step 4 follow-up response')
one(step(4).focus, /^info attention_focus action=submit target=perm_2 selection=1 field=attention_id value=view-[0-9]+\|permission:perm_2 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/, 'step 4 follow-up focus')
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(4).line))
  fail('step 4 follow-up did not focus perm_2 view: ' + step(4).line)
NODE
check_ppm_ink "$M6T21_STEPS_LIVE/step-01.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_LIVE/step-03.ppm" 800 400 50
check_ppm_ink "$M6T21_STEPS_LIVE/step-04.ppm" 800 400 50
check_ppm_ink "$M6T21_DIR/m6t21-live.ppm" 800 400 50
if cmp -s "$M6T21_STEPS_LIVE/step-01.ppm" "$M6T21_STEPS_LIVE/step-02.ppm"; then
  echo "test: M6T21 live selection highlight PPM did not change" >&2
  exit 1
fi

if grep -Fq "$M6T21_TOKEN_VALUE" "$M6T21_DIR"/*.out "$M6T21_DIR"/*.err \
   "$M6T21_DIR"/svc.* "$M6T21_WORK"/* "$M6T21_DIR"/live-bump.* 2>/dev/null; then
  echo "test: M6T21 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M6T21 context died after host detach" >&2
  exit 1
}
cat >"$M6T21_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6T21_SOCK" --token-file "$M6T21_TOKEN" --role command \
  --session ses_m6t21_quit <"$M6T21_DIR/quit.jsonl" \
  >"$M6T21_DIR/quit.out" 2>"$M6T21_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M6T21 service quit exit want 0 got $rc" >&2
  cat "$M6T21_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M6T21_SOCK" ] && [ ! -e "$M6T21_TOKEN" ] || {
  echo "test: M6T21 service cleanup incomplete" >&2
  exit 1
}

# Empty attention domain: A-g o still opens/creates the attention buffer with
# blank content (no empty-state text), Enter/q send no attention request, close
# removes the record and reopen creates it.
M6T21_EMPTY="$M6T21_DIR/empty.events.jsonl"
printf '{"type":"server.connected","data":{}}\n' >"$M6T21_EMPTY"
M6T21E_DIR="$M6T21_DIR/empty"
M6T21E_RUNTIME="$M6T21E_DIR/runtime"
M6T21E_WORK="$M6T21E_DIR/work"
M6T21E_SOCK="$M6T21E_RUNTIME/context.sock"
M6T21E_TOKEN="$M6T21E_RUNTIME/token"
M6T21E_STEPS="$M6T21E_DIR/steps"
mkdir -p "$M6T21E_RUNTIME" "$M6T21E_WORK" "$M6T21E_STEPS"
chmod 700 "$M6T21E_RUNTIME"
printf 'x\n' >"$M6T21E_WORK/empty.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$M6T21E_RUNTIME" \
  --work "$M6T21E_WORK" --context-id ctx-host-m6t21e --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M6T21_EMPTY" \
  >"$M6T21E_DIR/svc.out" 2>"$M6T21E_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6T21E_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6T21E socket service exited early" >&2
    cat "$M6T21E_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6T21E_SOCK" ] || {
  echo "test: M6T21E context socket did not appear" >&2
  cat "$M6T21E_DIR/svc.err" >&2 || true
  exit 1
}
M6T21E_TOKEN_VALUE=$(cat "$M6T21E_TOKEN")
cat >"$M6T21E_DIR/script.txt" <<'EOF'
open-file empty.txt 1 1
key A-g o
key Enter
attention-buffer status
key q
key A-g o
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6T21E_SOCK" --token-file "$M6T21E_TOKEN" --role edit \
  --exit-after-ready --script "$M6T21E_DIR/script.txt" \
  --ppm-step-dir "$M6T21E_STEPS" --ppm "$M6T21E_DIR/m6t21e.ppm" \
  --width 800 --height 400 >"$M6T21E_DIR/e.out" 2>"$M6T21E_DIR/e.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6T21E host exited $rc" >&2
  cat "$M6T21E_DIR/e.out" "$M6T21E_DIR/e.err" >&2 || true
  exit 1
fi
grep -q '^info service_domain attention=0 ' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E service_domain attention=0 missing" >&2
  grep '^info service_domain ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=attention' "$M6T21E_DIR/e.out"; then
  echo "test: M6T21E empty attention buffer sent an attention request" >&2
  grep 'window_request ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6T21E_DIR/e.out"; then
  echo "test: M6T21E empty attention buffer saw a failed service response" >&2
  exit 1
fi
if grep -q '^info host_prompt_error ' "$M6T21E_DIR/e.out"; then
  echo "test: M6T21E empty attention buffer logged prompt errors" >&2
  grep '^info host_prompt_error ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
fi
grep -q '^info attention_buffer_open ok=1 active=1 .* total=0 selection=0 scroll=0 reused=0 source=command$' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty attention buffer open log mismatch" >&2
  grep '^info attention_buffer_open ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
grep -q '^info attention_buffer_status active=1 .* total=0 selection=0 scroll=0 rows=[0-9]* selected_id= selected_kind= source=script$' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty attention buffer status mismatch" >&2
  grep '^info attention_buffer_status ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
grep -q '^info attention_focus action=submit target= selection=0 field=index value= ok=0 code=no_attention reason=empty .*no_mutation=1 source=window actor=window$' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty attention_focus no-op missing" >&2
  grep '^info attention_focus ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
grep -q '^info attention_buffer_activate index=0 kind= id= title_len=0 view= ok=0 code=no_attention source=key$' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty buffer activate no-op mismatch" >&2
  grep '^info attention_buffer_activate ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
grep -q '^info host_yell .* text="No pending attention"$' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty attention click did not yell" >&2
  grep '^info host_yell ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
if grep -q '^info attention_focus .* ok=1 ' "$M6T21E_DIR/e.out"; then
  echo "test: M6T21E empty attention buffer reported a focus success" >&2
  exit 1
fi
[ "$(grep -c '^info attention_buffer_close action=bury ' "$M6T21E_DIR/e.out")" -eq 1 ] || {
  echo "test: M6T21E empty q bury close log missing" >&2
  grep '^info attention_buffer_close ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
check_ppm_ink "$M6T21E_STEPS/step-02.ppm" 800 400 50
check_ppm_ink "$M6T21E_STEPS/step-03.ppm" 800 400 50
check_ppm_ink "$M6T21E_DIR/m6t21e.ppm" 800 400 50
empty_ink=$(sed -n 's/^info script_step index=2 .* ink_pixels=\([0-9][0-9]*\) .*/\1/p' \
  "$M6T21E_DIR/e.out" | head -n 1)
if [ -z "$empty_ink" ]; then
  echo "test: M6T21E empty attention buffer step ink missing" >&2
  exit 1
fi
# Empty attention content stays blank; the pane modeline still carries the
# Code Overview label/close/dir link (the right dir adds limited ink, far less
# than any content row).
if [ "$empty_ink" -ge 4000 ]; then
  echo "test: M6T21E empty attention buffer is not blank (ink=$empty_ink)" >&2
  exit 1
fi
if cmp -s "$M6T21E_STEPS/step-01.ppm" "$M6T21E_STEPS/step-02.ppm"; then
  echo "test: M6T21E empty attention buffer open PPM unchanged" >&2
  exit 1
fi
if grep -Fq "$M6T21E_TOKEN_VALUE" "$M6T21E_DIR"/*.out "$M6T21E_DIR"/*.err \
   "$M6T21E_DIR"/svc.* "$M6T21E_WORK"/* 2>/dev/null; then
  echo "test: M6T21E capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M6T21E context died after host detach" >&2
  exit 1
}
cat >"$M6T21E_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6T21E_SOCK" --token-file "$M6T21E_TOKEN" --role command \
  --session ses_m6t21e_quit <"$M6T21E_DIR/quit.jsonl" \
  >"$M6T21E_DIR/quit.out" 2>"$M6T21E_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M6T21E service quit exit want 0 got $rc" >&2
  cat "$M6T21E_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M6T21E_SOCK" ] && [ ! -e "$M6T21E_TOKEN" ] || {
  echo "test: M6T21E service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS attention overview buffer open/create/scroll/q/activate/next-prev/empty/stale/PPM under Weston"
