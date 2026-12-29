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

# 12. M6-T21 host attention overlay: service-client attention entry parsing/
#     retention (index optional) and additive service_attention_entry logs;
#     window-owned C-x a attention overlay listing index/kind/id/title/session/
#     view, numeric/id/kind selection highlight, one-shot attention focus with
#     base_seq + window audit, Escape/script cancel, empty list deterministic
#     message/no request, local no-match and stale conflict structured no-op;
#     script `attention-overlay open|list|select <target>|submit|cancel` while
#     existing `attention` script and C-x g/h remain unchanged; PPM/status/token
#     checks under headless Weston.
M6T21_DIR="$TMP/m6t21"
M6T21_RUNTIME="$M6T21_DIR/runtime"
M6T21_WORK="$M6T21_DIR/work"
M6T21_SOCK="$M6T21_RUNTIME/context.sock"
M6T21_TOKEN="$M6T21_RUNTIME/token"
M6T21_STEPS_A="$M6T21_DIR/steps-a"
M6T21_STEPS_LIVE="$M6T21_DIR/steps-live"
M6T21_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M6T21_RUNTIME" "$M6T21_WORK" "$M6T21_STEPS_A" "$M6T21_STEPS_LIVE"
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
key C-x a
text 4
key Enter
key C-x a
attention-overlay select perm_2
attention-overlay submit
key C-x a
attention-overlay select question
attention-overlay submit
key C-x a
attention-overlay select perm_sub
key Enter
key C-x a
text bogus
key Enter
key Escape
attention-overlay open
attention-overlay cancel
key C-x a
text 9
key Enter
key Escape
key C-x g
key C-x G
attention-overlay list
attention-overlay cancel
click-control attention
attention-overlay cancel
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
grep -q '^info attention_control action=open source=pointer ok=1 count=5 x=622\.00 y=3\.00 w=22\.00 h=18\.00$' "$M6T21_DIR/a.out" || {
  echo "test: M6T21 top-bar attention icon click geometry missing" >&2
  grep '^info attention_control ' "$M6T21_DIR/a.out" >&2 || true
  exit 1
}
if grep -E '^info host_status .*\[attention\]' "$M6T21_DIR/a.out"; then
  echo "test: M6T21 attention still appended to echo/status bar" >&2
  grep -E '^info host_status .*\[attention\]' "$M6T21_DIR/a.out" >&2 || true
  exit 1
fi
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
if grep '^info service_attention_entry ' "$M6T21_DIR/a.out" | awk '{print $3}' | grep -qv '^index='; then
  echo "test: M6T21 malformed service_attention_entry log" >&2
  exit 1
fi
node - "$M6T21_DIR/a.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let order = []
const blank = () => ({
  reqs: [], prompts: [], errors: [], statuses: [], overlays: [],
  focus: [], results: [], responses: [], events: []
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
  else if (line.startsWith('info attention_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info attention_focus ')) pending.focus.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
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
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function req(n, re) { one(step(n).reqs, re, 'step ' + n + ' request') }
function noReq(n) { none(step(n).reqs, /op=attention/, 'step ' + n + ' attention request') }
function overlay(n, re) { one(step(n).overlays, re, 'step ' + n + ' attention_overlay') }
function focusLine(n, re) { one(step(n).focus, re, 'step ' + n + ' attention_focus') }
function status(n, re) { one(step(n).statuses, re, 'step ' + n + ' host_status') }
// Todo 104: clean attention header and no removed key legends in visible logs.
if (!lines.some(l => /^info host_ui_text kind=attention text="Attention" source=render$/.test(l)))
  fail('clean attention header log missing')
for (const l of lines) {
  if (/Enter focus|Enter select|Esc cancel|Esc\/C-g cancel|Up\/Down select/.test(l))
    fail('removed attention key legend leaked: ' + l)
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
if (!(order.indexOf('attention:0') < order.indexOf('attention:1') &&
      order.indexOf('attention:1') < order.indexOf('attention:2') &&
      order.indexOf('attention:2') < order.indexOf('attention:3') &&
      order.indexOf('attention:3') < order.indexOf('attention:4')))
  fail('service_attention order changed: ' + JSON.stringify(order.slice(0, 16)))
// Step 1: existing attention script unchanged (list request, no overlay).
req(1, /op=attention base_seq=\d+ fields="action":"list"$/)
one(step(1).responses, /^info service_response .*ok=1 /, 'step 1 list response')
none(step(1).overlays, /./, 'step 1 overlay')
// Step 2: C-x a opens window-owned overlay with default first selection.
overlay(2, /^info attention_overlay active=1 kind=attention-overlay count=5 selection=0 selection_id=perm_1 selection_kind= selection_value= text="" event=open$/)
status(2, /^info host_status text="Host prompt \[attention-overlay\]:" theme=dark$/)
noReq(2)
// Step 3: numeric index selection highlights perm_sub; no request yet.
overlay(3, /^info attention_overlay active=1 kind=attention-overlay count=5 selection=4 selection_id=perm_sub selection_kind=index selection_value=4 text="4" event=edit$/)
status(3, /Host prompt \[attention-overlay\]: 4"/)
noReq(3)
// Step 4: Enter submits focus index 4 with stale-free base_seq + window audit.
req(4, /op=attention base_seq=\d+ fields="action":"focus","index":4$/)
focusLine(4, /^info attention_focus action=submit target=4 selection=4 field=index value=4 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-2 no_mutation=0 source=window actor=window$/)
overlay(4, /selection=4 selection_id=perm_sub .*text="4" event=submit$/)
one(step(4).results, /^info host_prompt_result kind=attention-overlay action=submit selection=4 field=index value="4" ok=1 response_ok=1 code=$/)
status(4, /status: Task: scan tests/)
if (!/focus=view-2 .*active_title="Task: scan tests/.test(step(4).line))
  fail('step 4 numeric focus did not focus subagent: ' + step(4).line)
// Steps 5-7: id selection perm_2 -> attention_id focus, back to main view.
overlay(5, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
noReq(5)
overlay(6, /count=5 selection=1 selection_id=perm_2 selection_kind=attention_id selection_value=perm_2 text="perm_2" event=edit$/)
status(6, /Host prompt \[attention-overlay\]: perm_2"/)
noReq(6)
req(7, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"perm_2"$/)
focusLine(7, /attention_focus action=submit target=perm_2 selection=1 field=attention_id value=perm_2 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/)
one(step(7).results, /host_prompt_result kind=attention-overlay action=submit selection=1 field=attention_id value="perm_2" ok=1 response_ok=1 code=$/)
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(7).line))
  fail('step 7 id focus did not focus main: ' + step(7).line)
// Steps 8-10: kind selection question -> first question entry form_1.
overlay(8, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
overlay(9, /count=5 selection=2 selection_id=form_1 selection_kind=kind selection_value=question text="question" event=edit$/)
status(9, /Host prompt \[attention-overlay\]: question"/)
noReq(9)
req(10, /op=attention base_seq=\d+ fields="action":"focus","kind":"question"$/)
focusLine(10, /attention_focus action=submit target=question selection=2 field=kind value=question ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/)
one(step(10).results, /host_prompt_result kind=attention-overlay action=submit selection=2 field=kind value="question" ok=1 response_ok=1 code=$/)
// Steps 11-13: id perm_sub with key Enter focuses subagent.
overlay(11, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
overlay(12, /count=5 selection=4 selection_id=perm_sub selection_kind=attention_id selection_value=perm_sub text="perm_sub" event=edit$/)
noReq(12)
req(13, /op=attention base_seq=\d+ fields="action":"focus","attention_id":"perm_sub"$/)
focusLine(13, /attention_focus action=submit target=perm_sub selection=4 field=attention_id value=perm_sub ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-2 no_mutation=0 source=window actor=window$/)
if (!/focus=view-2 .*active_title="Task: scan tests/.test(step(13).line))
  fail('step 13 id focus did not focus subagent: ' + step(13).line)
// Steps 14-17: unknown target is a local structured error, no request/no mutation;
// Escape cancels without a service request.
overlay(14, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
overlay(15, /count=5 selection=-1 selection_id= selection_kind= selection_value= text="bogus" event=edit$/)
status(15, /Host prompt \[attention-overlay\]: bogus"/)
noReq(15)
one(step(16).errors, /^info host_prompt_error kind=attention-overlay target= reason=attention_not_found$/)
focusLine(16, /^info attention_focus action=submit target=bogus selection=-1 field= value= ok=0 code=attention_not_found reason=no_match base_seq=\d+ seq=\d+ focus=view-2 no_mutation=1 source=window actor=window$/)
none(step(16).reqs, /op=attention/, 'step 16 no-match request')
none(step(16).overlays, /event=(submit|cancel)$/, 'step 16 no-match prompt close')
status(16, /Host prompt \[attention-overlay\]: bogus"/)
const seq15 = step(15).line.match(/seq=(\d+)/)[1]
const seq16 = step(16).line.match(/seq=(\d+)/)[1]
if (seq15 !== seq16) fail('step 16 no-match mutated seq: ' + seq15 + ' -> ' + seq16)
overlay(17, /count=5 selection=-1 selection_id= selection_kind= selection_value= text="bogus" event=cancel$/)
noReq(17)
none(step(17).reqs, /op=attention/, 'step 17 cancel request')
status(17, /status: Task: scan tests/)
// Steps 18-19: script open/cancel helper deterministic, no request.
overlay(18, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
noReq(18)
overlay(19, /count=5 selection=0 selection_id=perm_1 .*text="" event=cancel$/)
noReq(19)
// Steps 20-23: out-of-range numeric index local error/no request; cancel.
overlay(20, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
overlay(21, /count=5 selection=-1 selection_id= selection_kind= selection_value= text="9" event=edit$/)
status(21, /Host prompt \[attention-overlay\]: 9"/)
one(step(22).errors, /^info host_prompt_error kind=attention-overlay target= reason=attention_not_found$/)
focusLine(22, /^info attention_focus action=submit target=9 selection=-1 field= value= ok=0 code=attention_not_found reason=no_match base_seq=\d+ seq=\d+ focus=view-2 no_mutation=1 source=window actor=window$/)
none(step(22).reqs, /op=attention/, 'step 22 out-of-range request')
overlay(23, /count=5 selection=-1 selection_id= selection_kind= selection_value= text="9" event=cancel$/)
none(step(23).reqs, /op=attention/, 'step 23 cancel request')
// Steps 24-25: existing C-x g/h attention next/prev preserved.
req(24, /op=attention base_seq=\d+ fields="action":"next"$/)
one(step(24).responses, /^info service_response .*ok=1 /, 'step 24 next response')
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(24).line))
  fail('step 24 C-x g next did not focus main: ' + step(24).line)
req(25, /op=attention base_seq=\d+ fields="action":"prev"$/)
one(step(25).responses, /^info service_response .*ok=1 /, 'step 25 prev response')
if (!/focus=view-2 .*active_title="Task: scan tests/.test(step(25).line))
  fail('step 25 C-x G prev did not focus subagent: ' + step(25).line)
// Steps 26-27: script attention-overlay list alias opens deterministic overlay.
overlay(26, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/)
noReq(26)
overlay(27, /count=5 selection=0 selection_id=perm_1 .*text="" event=cancel$/)
noReq(27)
NODE
check_ppm_ink "$M6T21_STEPS_A/step-01.ppm" 800 400 50
check_ppm_ink "$M6T21_STEPS_A/step-02.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_A/step-03.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_A/step-04.ppm" 800 400 50
check_ppm_ink "$M6T21_STEPS_A/step-06.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_A/step-15.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_A/step-17.ppm" 800 400 50
check_ppm_ink "$M6T21_DIR/m6t21-a.ppm" 800 400 50
for pair in "01 02 open-overlay" "02 03 numeric-highlight" "03 04 focus-submit" \
            "04 05 reopen" "05 06 id-highlight" "06 07 id-submit" \
            "08 09 kind-highlight" "11 12 id-perm-sub" "14 15 no-match-highlight" \
            "16 17 escape-cancel" "18 19 script-cancel" "20 21 range-highlight" \
            "22 23 range-cancel" "25 26 script-list-open"; do
  a=${pair%% *}
  rest=${pair#* }
  b=${rest%% *}
  label=${rest#* }
  if cmp -s "$M6T21_STEPS_A/step-$a.ppm" "$M6T21_STEPS_A/step-$b.ppm"; then
    echo "test: M6T21 attention overlay PPM unchanged ($label: $a -> $b)" >&2
    exit 1
  fi
done

# Live stale base_seq conflict: host blocks on the script fifo after selecting,
# an agent focus update bumps service seq, then submit is a one-shot conflict
# no-op (no retry/no mutation); a fresh overlay submit then succeeds.
cat >"$M6T21_DIR/live-focus.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"focus","session":"ses_sub"}}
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
printf 'attention-overlay open\n' >&3
wait_m6t21_live_step 1
printf 'attention-overlay select perm_1\n' >&3
wait_m6t21_live_step 2
node "$AGENT_CLI" --socket "$M6T21_SOCK" --token-file "$M6T21_TOKEN" --role edit \
  --source agent --actor m6t21-live --session ses_m6t21_live \
  <"$M6T21_DIR/live-focus.jsonl" \
  >"$M6T21_DIR/live-focus.out" 2>"$M6T21_DIR/live-focus.err"
grep -q '"ok":true' "$M6T21_DIR/live-focus.out" || {
  echo "test: M6T21 live agent focus update failed" >&2
  cat "$M6T21_DIR/live-focus.out" "$M6T21_DIR/live-focus.err" >&2 || true
  exit 1
}
printf 'attention-overlay submit\n' >&3
wait_m6t21_live_step 3
printf 'key C-x a\n' >&3
wait_m6t21_live_step 4
printf 'attention-overlay select perm_1\n' >&3
wait_m6t21_live_step 5
printf 'attention-overlay submit\n' >&3
wait_m6t21_live_step 6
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
const blank = () => ({ reqs: [], responses: [], focus: [], overlays: [], events: [], errors: [] })
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info attention_focus ')) pending.focus.push(line)
  else if (line.startsWith('info attention_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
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
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (const n of [ 1, 2, 4, 5 ]) {
  none(step(n).reqs, /op=attention/, 'step ' + n + ' local overlay request')
}
one(step(1).overlays, /count=5 selection=0 selection_id=perm_1 .*text="" event=open$/, 'step 1 open')
one(step(2).overlays, /selection=0 selection_id=perm_1 selection_kind=attention_id selection_value=perm_1 text="perm_1" event=edit$/, 'step 2 select')
if (!/response_ok=0 response_code=conflict /.test(step(3).line))
  fail('step 3 stale conflict script_step mismatch: ' + step(3).line)
const req3 = step(3).reqs.filter(l => /op=attention/.test(l))
if (req3.length !== 1)
  fail('step 3 stale conflict retried/extra request: ' + JSON.stringify(req3))
if (!/op=attention base_seq=\d+ fields="action":"focus","attention_id":"perm_1"$/.test(req3[0]))
  fail('step 3 stale conflict focus request mismatch: ' + req3[0])
one(step(3).responses, /^info service_response .*ok=0 .*code=conflict /, 'step 3 conflict response')
const focus3 = step(3).focus.filter(l => /^info attention_focus / .test(l))
if (focus3.length !== 1)
  fail('step 3 stale conflict focus log count mismatch: ' + JSON.stringify(focus3))
if (!/^info attention_focus action=submit target=perm_1 selection=0 field=attention_id value=perm_1 ok=0 code=conflict reason=service_error base_seq=\d+ seq=\d+ focus=\S+ no_mutation=1 source=window actor=window$/.test(focus3[0]))
  fail('step 3 stale conflict focus log mismatch: ' + focus3[0])
none(step(3).focus, / ok=1 /, 'step 3 stale conflict success')
if (!/response_ok=1 /.test(step(6).line))
  fail('step 6 recovery response_ok mismatch: ' + step(6).line)
const req6 = step(6).reqs.filter(l => /op=attention/.test(l))
if (req6.length !== 1)
  fail('step 6 recovery request count mismatch: ' + JSON.stringify(req6))
if (!/op=attention base_seq=(\d+) fields="action":"focus","attention_id":"perm_1"$/.test(req6[0]))
  fail('step 6 recovery focus request mismatch: ' + req6[0])
const base3 = Number(req3[0].match(/base_seq=(\d+)/)[1])
const base6 = Number(req6[0].match(/base_seq=(\d+)/)[1])
if (!(base6 > base3))
  fail('step 6 recovery did not use fresh base_seq: ' + base3 + ' -> ' + base6)
one(step(6).responses, /^info service_response .*ok=1 /, 'step 6 recovery response')
one(step(6).focus, /^info attention_focus action=submit target=perm_1 selection=0 field=attention_id value=perm_1 ok=1 code= reason= base_seq=\d+ seq=\d+ focus=view-1 no_mutation=0 source=window actor=window$/, 'step 6 recovery focus')
if (!/focus=view-1 .*active_title="Code: Fix parser"/.test(step(6).line))
  fail('step 6 recovery did not focus perm_1 view: ' + step(6).line)
NODE
check_ppm_ink "$M6T21_STEPS_LIVE/step-01.ppm" 800 400 100
check_ppm_ink "$M6T21_STEPS_LIVE/step-03.ppm" 800 400 50
check_ppm_ink "$M6T21_STEPS_LIVE/step-04.ppm" 800 400 100
check_ppm_ink "$M6T21_DIR/m6t21-live.ppm" 800 400 50
if cmp -s "$M6T21_STEPS_LIVE/step-01.ppm" "$M6T21_STEPS_LIVE/step-02.ppm"; then
  echo "test: M6T21 live overlay selection highlight PPM did not change" >&2
  exit 1
fi

if grep -Fq "$M6T21_TOKEN_VALUE" "$M6T21_DIR"/*.out "$M6T21_DIR"/*.err \
   "$M6T21_DIR"/svc.* "$M6T21_WORK"/* "$M6T21_DIR"/live-focus.* 2>/dev/null; then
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

# Empty attention domain: overlay opens with deterministic no-attention message,
# selections/submits send no request and leave seq/state unchanged.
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
key C-x a
text 0
key Enter
key Escape
attention-overlay open
attention-overlay select perm_1
attention-overlay submit
attention-overlay cancel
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
  echo "test: M6T21E empty overlay sent an attention request" >&2
  grep 'window_request ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6T21E_DIR/e.out"; then
  echo "test: M6T21E empty overlay saw a failed service response" >&2
  exit 1
fi
[ "$(grep -c '^info host_prompt_error kind=attention-overlay .* reason=no_attention$' "$M6T21E_DIR/e.out")" -eq 2 ] || {
  echo "test: M6T21E empty no_attention error count mismatch" >&2
  grep '^info host_prompt_error ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info attention_focus .* ok=0 code=no_attention reason=empty .*no_mutation=1 source=window actor=window$' "$M6T21E_DIR/e.out")" -eq 2 ] || {
  echo "test: M6T21E empty attention_focus no-op count mismatch" >&2
  grep '^info attention_focus ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
grep -q '^info attention_overlay active=1 kind=attention-overlay count=0 selection=-1 selection_id= selection_kind= selection_value= text="" event=open$' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty overlay open log mismatch" >&2
  grep '^info attention_overlay ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
grep -q 'Host prompt \[attention-overlay\]: no pending attention"' "$M6T21E_DIR/e.out" || {
  echo "test: M6T21E empty deterministic status message missing" >&2
  grep 'host_status .*attention-overlay' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
}
if grep -q '^info attention_focus .* ok=1 ' "$M6T21E_DIR/e.out"; then
  echo "test: M6T21E empty overlay reported a focus success" >&2
  exit 1
fi
if grep '^info script_step ' "$M6T21E_DIR/e.out" | awk '{for(i=1;i<=NF;i++) if($i ~ /^seq=/) print $i}' | sort -u | wc -l | grep -qv '^1$'; then
  echo "test: M6T21E empty overlay mutated service seq" >&2
  grep '^info script_step ' "$M6T21E_DIR/e.out" >&2 || true
  exit 1
fi
check_ppm_ink "$M6T21E_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$M6T21E_DIR/m6t21e.ppm" 800 400 50
if cmp -s "$M6T21E_STEPS/step-01.ppm" "$M6T21E_STEPS/step-04.ppm"; then
  echo "test: M6T21E empty overlay open/cancel PPM did not change" >&2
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
echo "test: PASS M6-T21 host attention overlay/list/select/focus/cancel/empty/stale/PPM under Weston"

