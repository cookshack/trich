#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 156. Focused Code buffer Enter/Return/C-m opens a fresh Code prompt entry
# (code-prompt) for the active/selected Code session through the existing
# editor-backed prompt/history path instead of activating a selected row or
# action_open_path. Covers live rawkey Return + script Enter/Return/C-m, selected
# action row/selected diff row/offscreen row/no-row fake service/subagent lane/
# read-only role, prompt/overlay/question/y-n precedence, cancel with no
# mutation, per-session history parity, PPM/log/token/workspace non-leak, and
# explicit command/script/pointer row action parity.
CEP_DIR="$TMP/cep"
CEP_RUNTIME="$CEP_DIR/runtime"
CEP_WORK="$CEP_DIR/work"
CEP_SOCK="$CEP_RUNTIME/context.sock"
CEP_TOKEN="$CEP_RUNTIME/token"
CEP_STEPS="$CEP_DIR/steps"
CEP_FIXTURE="$SCRIPT_DIR/m6-row.events.jsonl"
mkdir -p "$CEP_RUNTIME" "$CEP_WORK" "$CEP_STEPS"
chmod 700 "$CEP_RUNTIME"
i=1
while [ "$i" -le 30 ]; do
  printf 'line %d\n' "$i"
  i=$((i + 1))
done >"$CEP_WORK/parser.go"
cp "$CEP_WORK/parser.go" "$CEP_DIR/parser.before"
"$GO_WRAPPER" --service socket --runtime-dir "$CEP_RUNTIME" \
  --work "$CEP_WORK" --context-id ctx-host-cep --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CEP_FIXTURE" \
  >"$CEP_DIR/svc.out" 2>"$CEP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CEP_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 156 service exited early" >&2
    cat "$CEP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CEP_SOCK" ] || {
  echo "test: 156 context socket did not appear" >&2
  cat "$CEP_DIR/svc.err" >&2 || true
  exit 1
}
CEP_TOKEN_VALUE=$(cat "$CEP_TOKEN")

run_cep_host() {
  name=$1
  role=$2
  script=$3
  shift 3
  mkdir -p "$CEP_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$CEP_SOCK" --token-file "$CEP_TOKEN" --role "$role" \
    --exit-after-ready --script "$script" --ppm-step-dir "$CEP_STEPS/$name" \
    --ppm "$CEP_DIR/$name.ppm" --width 800 --height 400 --no-syntax "$@" \
    >"$CEP_DIR/$name.out" 2>"$CEP_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 156 host $name exited $rc" >&2
    cat "$CEP_DIR/$name.out" "$CEP_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$CEP_DIR/$name.err" || {
    echo "test: 156 host $name missing ready stage" >&2
    cat "$CEP_DIR/$name.err" >&2 || true
    exit 1
  }
  if [ "${CEP_ALLOW_FAIL:-0}" != 1 ] &&
     grep -q 'response_ok=0' "$CEP_DIR/$name.out"; then
    echo "test: 156 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$CEP_DIR/$name.out" >&2 || true
    cat "$CEP_DIR/$name.out" >&2 || true
    exit 1
  fi
}

prep_focus_main() {
  cat >"$CEP_DIR/prep-focus.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"focus","session":"ses_main"}}
EOF
  node "$AGENT_CLI" --socket "$CEP_SOCK" --token-file "$CEP_TOKEN" --role edit     --session ses_cep_prep <"$CEP_DIR/prep-focus.jsonl"     >"$CEP_DIR/prep-focus.out" 2>"$CEP_DIR/prep-focus.err"
  grep -q '"ok":true' "$CEP_DIR/prep-focus.out" || {
    echo "test: 156 prep focus ses_main failed" >&2
    cat "$CEP_DIR/prep-focus.out" "$CEP_DIR/prep-focus.err" >&2 || true
    exit 1
  }
}

# ---- 1. Pending prompt/overlay/question/y-n precedence -------------------
cat >"$CEP_DIR/prec.txt" <<'EOF'
focus ses_main
open-file parser.go 1 1
text DIRTY
focus ses_main
key A-g o
text 0
key Enter
focus ses_main
key Enter
text active prompt
key Enter
command run answer question
text scope=all
key Enter
key C-x C-c
key Right
key Right
key Enter
open-file parser.go 1 1
command run undo
EOF
run_cep_host prec edit "$CEP_DIR/prec.txt"
node - "$CEP_DIR/prec.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], results: [], quits: [], exits: [], reqs: [],
           responses: [], rows: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_quit ')) pending.quits.push(line)
  else if (line.startsWith('info host_exit ')) pending.exits.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 precedence ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 18; n++)
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
// Attention buffer owns Enter: activates the selected attention entry, never
// opens code-prompt.
one(step(7).reqs, /op=attention .*"action":"focus","attention_id":"view-[0-9]+\\|permission:perm_1"$/, 'attention buffer focus request')
none(step(7).codePrompts, /code-prompt/, 'attention buffer no code prompt')
none(step(7).prompts, /kind=(code-prompt|attention-overlay) /, 'attention buffer opens no prompt')
// Existing code-prompt owns Enter: submits once, no nested/duplicate prompt.
one(step(11).prompts, /kind=code-prompt .*text="active prompt" event=submit$/, 'active prompt submit')
one(step(11).reqs, /op=code-prompt .*fields="session":"ses_main","text":"active prompt"$/, 'active prompt request')
none(step(11).codePrompts, /code-prompt/, 'active prompt Enter is not Code Enter')
none(step(11).prompts, /kind=code-prompt .*event=open$/, 'no nested code prompt open')
// Question-answer prompt owns Enter: submits answer, never opens code-prompt.
one(step(14).prompts, /kind=question-answer .*text="scope=all" event=submit$/, 'question-answer submit')
one(step(14).reqs, /op=code-question .*"session":"ses_main","form_id":"form_1","answer":\{"scope":"all"\}/, 'question-answer request')
none(step(14).codePrompts, /code-prompt/, 'question prompt Enter is not Code Enter')
none(step(14).reqs, /op=code-prompt /, 'question prompt no code-prompt request')
// Busy agents add no prompt; C-x C-c opens the dirty y/n quit prompt, where
// Enter on the selected cancel cancels without exit/code prompt.
one(step(15).quits, /^info host_quit action=open kind=quit-unsaved /, 'C-x C-c opens dirty quit prompt')
none(step(15).quits, /kind=quit-busy/, 'busy agents no prompt')
one(step(18).quits, /^info host_quit action=cancel kind=quit-unsaved choice=no .*source=key state=cancelled/, 'quit-unsaved cancel via Enter')
none(step(18).codePrompts, /code-prompt/, 'y-n prompt Enter is not Code Enter')
none(step(18).reqs, /op=code-prompt |op=code-row /, 'y-n prompt no Code Enter request')
none(step(18).exits, /^info host_exit /, 'y-n cancel does not exit')
const allCodePrompts = Object.values(steps).flatMap(s => s.codePrompts)
if (allCodePrompts.length !== 1)
  fail('expected exactly one Code Enter open log, got ' + JSON.stringify(allCodePrompts))
const codeOpen = Object.values(steps).flatMap(s => s.prompts)
  .filter(l => /kind=code-prompt /.test(l) && /event=open$/.test(l))
if (codeOpen.length !== 1)
  fail('expected exactly one C-x p code-prompt open, got ' + JSON.stringify(codeOpen))
const allCpReq = Object.values(steps).flatMap(s => s.reqs).filter(l => /op=code-prompt /.test(l))
if (allCpReq.length !== 1)
  fail('expected exactly one code-prompt request from active prompt, got ' + JSON.stringify(allCpReq))
console.log('  code Enter prompt/overlay/question/y-n precedence assertions PASS')
NODE
check_ppm_ink "$CEP_STEPS/prec/step-02.ppm" 800 400 100
check_ppm_ink "$CEP_STEPS/prec/step-08.ppm" 800 400 100

# ---- 1b. Code buffer + key opens prompt like Enter (same as modeline +) --
cat >"$CEP_DIR/plus.txt" <<'EOF'
focus ses_main
rawkey 78 down
repeat-tick
rawkey 78 up
key Escape
key +
key Escape
key +
rawkey 78 down
rawkey 78 up
key Escape
EOF
run_cep_host plus edit "$CEP_DIR/plus.txt"
node - "$CEP_DIR/plus.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], repeats: [], reqs: [], responses: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info key_repeat_tick ')) pending.repeats.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 plus ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 11; n++)
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
const openRe = /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/
const promptOpen = /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/
// Real rawkey keypad + opens a fresh Code prompt instead of the empty-key
// shrug (raw keys arrive through the text path, script/command key through
// the key-sequence path; both must match Enter).
one(step(2).codePrompts, openRe, 'keypad + log')
one(step(2).prompts, promptOpen, 'keypad + prompt open')
if (step(2).reqs.filter(l => !/ op=view-inset /.test(l)).length)
  fail('keypad + sent request: ' + JSON.stringify(step(2).reqs))
// Held + repeat must not spill '+' into the prompt it just opened.
one(step(3).repeats, /^info key_repeat_tick source=script fired=0 key=0 keysym_name=\(none\) reason=no_key$/, 'held + repeat cancelled')
none(step(3).prompts, /event=edit|text="[^"]*\+/, 'held + no prompt spill')
none(step(4).prompts, /event=(edit|submit)/, 'rawkey + release no prompt edit')
one(step(5).prompts, /kind=code-prompt .*text="" event=cancel$/, 'keypad + Escape cancel')
// Script key + opens prompt; Escape cancels.
one(step(6).codePrompts, openRe, 'key + log')
one(step(6).prompts, promptOpen, 'key + prompt open')
one(step(7).prompts, /kind=code-prompt .*text="" event=cancel$/, 'key + Escape cancel')
// Inside an active Code prompt, + still self-inserts literal '+'.
one(step(8).codePrompts, openRe, 'prompt-open + log')
one(step(9).prompts, /kind=code-prompt .*text="\+" event=edit$/, 'prompt + inserts literal plus')
none(step(9).codePrompts, /code-prompt/, 'prompt + does not reopen prompt')
one(step(11).prompts, /kind=code-prompt .*text="\+" event=cancel$/, 'prompt + Escape cancel')
const all = Object.values(steps).flatMap(s => s.reqs)
for (const bad of [/op=code-row /, /op=open-file /, /op=code-session /,
                   /op=code-config /, /op=code-prompt /,
                   /op=attention /, /op=bury /, /op=close-buffer /]) {
  if (all.some(l => bad.test(l)))
    fail('unexpected request ' + bad + ': ' + JSON.stringify(all.filter(l => bad.test(l))))
}
if (Object.values(steps).flatMap(s => s.responses).some(l => /ok=0/.test(l)))
  fail('unexpected failed service response')
const codeOpens = Object.values(steps).flatMap(s => s.codePrompts)
if (codeOpens.length !== 3)
  fail('expected 3 Code + prompt opens, got ' + JSON.stringify(codeOpens))
console.log('  Code buffer + key opens prompt like Enter assertions PASS')
NODE
check_ppm_ink "$CEP_STEPS/plus/step-02.ppm" 800 400 50
if cmp -s "$CEP_STEPS/plus/step-01.ppm" "$CEP_STEPS/plus/step-02.ppm"; then
  echo "test: 156 Code + prompt open PPM did not change" >&2
  exit 1
fi

# ---- 2. Focused Code Enter rawkey/Return/C-m/row/subagent/submit/history --
cat >"$CEP_DIR/main.txt" <<'EOF'
focus ses_main
rawkey 28 down
rawkey 28 up
text prompt from enter
key Enter
key Return
key A-p
key Escape
key C-m
text cm draft
key C-g
code-row select part:call_diff:diff:5
key Enter
key Escape
focus ses_sub
key Enter
text sub prompt
key Enter
key Return
key A-p
key Escape
EOF
run_cep_host main edit "$CEP_DIR/main.txt"
node - "$CEP_DIR/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], histories: [], results: [], reqs: [],
           responses: [], rows: [], cursors: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.cursors.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 main ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 21; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Live rawkey Return press (keycode 28) opens prompt; release never submits.
one(step(2).codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/, 'rawkey Enter log')
one(step(2).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'rawkey Enter prompt open')
none(step(2).prompts, /event=submit/, 'rawkey press does not submit')
if (step(2).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('rawkey Enter prompt open sent request: ' + JSON.stringify(step(2).reqs))
if (step(3).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('rawkey Enter release sent request: ' + JSON.stringify(step(3).reqs))
none(step(3).prompts, /event=(submit|open)/, 'rawkey release no prompt action')
one(step(4).prompts, /kind=code-prompt .*text="prompt from enter" event=edit$/, 'typed prompt edit')
// Submit sends normal code-prompt request, records history, no row/open-file.
one(step(5).prompts, /kind=code-prompt .*text="prompt from enter" event=submit$/, 'Enter submit')
one(step(5).reqs, /op=code-prompt .*fields="session":"ses_main","text":"prompt from enter"$/, 'Enter code-prompt request')
one(step(5).results, /^info host_prompt_result kind=code-prompt action=submit session=ses_main ok=1 response_ok=1 code=$/, 'Enter submit result')
one(step(5).histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=1$/, 'Enter submit history add')
none(step(5).reqs, /op=code-row |op=open-file |op=code-session |op=code-config |op=focus |op=code-permission |op=code-question/, 'Enter submit no row/session/agent mutation')
none(step(5).responses, /^info service_response .*ok=0/, 'Enter submit no failed response')
// Return opens a fresh prompt; A-p recalls per-session history; Escape cancels.
one(step(6).codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/, 'Return Enter log')
one(step(6).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'Return prompt open')
if (step(6).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('Return prompt open sent request')
one(step(7).prompts, /kind=code-prompt .*text="prompt from enter" event=history$/, 'A-p recall')
one(step(7).histories, /kind=code-prompt hist=chat action=prev session=ses_main index=0 count=1$/, 'A-p history metadata')
if (step(7).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('prompt history recall sent request')
one(step(8).prompts, /kind=code-prompt .*text="prompt from enter" event=cancel$/, 'Escape cancel prompt')
if (step(8).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('Escape prompt cancel sent request: ' + JSON.stringify(step(8).reqs))
none(step(8).histories, /action=(add|duplicate)/, 'Escape cancel no history add')
// C-m alias opens prompt on focused Code; cancelled prompt text is retained
// in that Code buffer (Bred Code Prompt nested buffer) and restored on reopen.
one(step(9).codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/, 'C-m Enter log')
one(step(9).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="prompt from enter" event=open$/, 'C-m prompt open restores draft')
if (step(9).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('C-m prompt open sent request')
one(step(10).prompts, /kind=code-prompt .*text="prompt from entercm draft" event=edit$/, 'C-m draft edit')
one(step(11).prompts, /kind=code-prompt .*text="prompt from entercm draft" event=cancel$/, 'C-g cancel prompt retains draft')
if (step(11).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('C-g prompt cancel sent request')
none(step(11).histories, /action=(add|duplicate)/, 'C-g cancel no history add')
// Selected diff row with action: Enter opens prompt, never code-row activate/open-file,
// and restores the cancelled Code prompt draft.
one(step(12).reqs, /op=code-row .*fields="action":"select","row_id":"part:call_diff:diff:5"$/, 'diff row select request')
none(step(12).codePrompts, /code-prompt/, 'row select is not Enter')
one(step(13).codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/, 'selected row Enter log')
one(step(13).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="prompt from entercm draft" event=open$/, 'selected row Enter prompt restores draft')
if (step(13).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('selected row Enter sent request: ' + JSON.stringify(step(13).reqs))
none(step(13).reqs, /op=code-row |op=open-file /, 'selected row Enter no activate/open-file')
one(step(14).prompts, /kind=code-prompt .*text="prompt from entercm draft" event=cancel$/, 'selected row prompt Escape cancel')
if (step(14).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('selected row prompt cancel sent request')
// Subagent lane targets ses_sub/session view-2, with isolated history parity.
one(step(15).reqs, /op=focus .*fields="session":"ses_sub"|op=focus .*"view":"view-2"/, 'focus subagent')
one(step(16).codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_sub view=view-2 source=key result=ok no_mutation=0$/, 'subagent Enter log')
one(step(16).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_sub session=ses_sub text="" event=open$/, 'subagent Enter prompt open')
if (step(16).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('subagent Enter prompt open sent request: ' + JSON.stringify(step(16).reqs))
one(step(17).prompts, /kind=code-prompt .*text="sub prompt" event=edit$/, 'subagent prompt edit')
one(step(18).prompts, /kind=code-prompt .*text="sub prompt" event=submit$/, 'subagent prompt submit')
one(step(18).reqs, /op=code-prompt .*fields="session":"ses_sub","text":"sub prompt"$/, 'subagent code-prompt request')
one(step(18).results, /^info host_prompt_result kind=code-prompt action=submit session=ses_sub ok=1 response_ok=1 code=$/, 'subagent submit result')
one(step(18).histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_sub index=0 count=2$/, 'subagent global history add')
none(step(18).reqs, /op=code-row |op=open-file |op=code-session |op=code-config |op=focus /, 'subagent submit no row/session/agent mutation')
one(step(19).codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_sub view=view-2 source=key result=ok no_mutation=0$/, 'subagent Return log')
one(step(19).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_sub session=ses_sub text="" event=open$/, 'subagent Return prompt open')
if (step(19).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('subagent Return prompt open sent request')
one(step(20).prompts, /kind=code-prompt .*text="sub prompt" event=history$/, 'subagent A-p recall')
one(step(20).histories, /kind=code-prompt hist=chat action=prev session=ses_sub index=0 count=2$/, 'subagent history metadata')
one(step(21).prompts, /kind=code-prompt .*text="sub prompt" event=cancel$/, 'subagent Escape cancel')
if (step(21).reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('subagent Escape cancel sent request')
// Global request/state/non-leak invariants.
const allReqs = Object.values(steps).flatMap(s => s.reqs)
const cpReqs = allReqs.filter(l => /op=code-prompt /.test(l))
if (cpReqs.length !== 2)
  fail('expected exactly 2 code-prompt requests got ' + JSON.stringify(cpReqs))
const rowReqs = allReqs.filter(l => /op=code-row /.test(l))
if (rowReqs.length !== 1 || !/fields="action":"select","row_id":"part:call_diff:diff:5"$/.test(rowReqs[0]))
  fail('expected only the explicit row select request, got ' + JSON.stringify(rowReqs))
for (const bad of [/op=code-row .*fields="action":"activate"/, /op=open-file /,
                   /op=code-session /, /op=code-config /, /op=code-permission /,
                   /op=code-question /, /op=attention /, /op=bury /, /op=close-buffer /]) {
  if (allReqs.some(l => bad.test(l)))
    fail('unexpected mutation request ' + bad + ': ' + JSON.stringify(allReqs.filter(l => bad.test(l))))
}
const allCodePrompts = Object.values(steps).flatMap(s => s.codePrompts)
if (allCodePrompts.length !== 6)
  fail('expected 6 Code Enter prompt logs got ' + JSON.stringify(allCodePrompts))
for (const l of allCodePrompts) {
  if (/ text=|prompt from enter|sub prompt|cm draft/.test(l))
    fail('Code Enter log leaked prompt text: ' + l)
  if (!/^info host_code_prompt action=open kind=code-prompt session=ses_(main|sub) view=view-[12] source=key result=ok no_mutation=0$/.test(l))
    fail('Code Enter log malformed: ' + l)
}
const hist = Object.values(steps).flatMap(s => s.histories)
if (hist.some(l => / text=/.test(l)))
  fail('Code history metadata leaked text: ' + JSON.stringify(hist))
console.log('  Code Enter rawkey/Return/C-m/row/subagent/submit/history assertions PASS')
NODE
for f in 01 02 04 05 13 16 18; do
  check_ppm_ink "$CEP_STEPS/main/step-$f.ppm" 800 400 50
done
if cmp -s "$CEP_STEPS/main/step-01.ppm" "$CEP_STEPS/main/step-02.ppm"; then
  echo "test: 156 Code Enter prompt open PPM did not change" >&2
  exit 1
fi
if cmp -s "$CEP_STEPS/main/step-02.ppm" "$CEP_STEPS/main/step-04.ppm"; then
  echo "test: 156 Code Enter prompt edit PPM did not change" >&2
  exit 1
fi
if cmp -s "$CEP_STEPS/main/step-04.ppm" "$CEP_STEPS/main/step-05.ppm"; then
  echo "test: 156 Code Enter prompt submit PPM did not change" >&2
  exit 1
fi
if cmp -s "$CEP_STEPS/main/step-13.ppm" "$CEP_STEPS/main/step-14.ppm"; then
  echo "test: 156 selected-row Enter prompt cancel PPM did not change" >&2
  exit 1
fi

# ---- 3. Read-only role: prompt opens/submits, service denies, no mutation --
prep_focus_main
cat >"$CEP_DIR/readonly.txt" <<'EOF'
key Enter
text denied enter prompt
key Enter
EOF
CEP_ALLOW_FAIL=1 run_cep_host readonly read-only "$CEP_DIR/readonly.txt"
node - "$CEP_DIR/readonly.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], histories: [], results: [], reqs: [],
           responses: [], rows: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 readonly ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
for (let n = 1; n <= 3; n++)
  if (!/^info script_step index=\d+ command=.* seq=\d+ focus=view-1 active_pane=pane-0 .*active_title="Code: Row actions"/.test(steps[n].line))
    fail('readonly step ' + n + ' did not stay on focused Code: ' + steps[n].line)
if (!/response_ok=0 response_code=capability_denied /.test(steps[3].line))
  fail('readonly submit step expected capability_denied: ' + steps[3].line)
one(steps[1].codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/, 'readonly Enter log')
one(steps[1].prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'readonly prompt open')
if (steps[1].reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('readonly prompt open sent request: ' + JSON.stringify(steps[1].reqs))
one(steps[2].prompts, /kind=code-prompt .*text="denied enter prompt" event=edit$/, 'readonly prompt edit')
one(steps[3].prompts, /kind=code-prompt .*text="denied enter prompt" event=submit$/, 'readonly prompt submit')
one(steps[3].reqs, /op=code-prompt .*fields="session":"ses_main","text":"denied enter prompt"$/, 'readonly code-prompt request')
one(steps[3].results, /^info host_prompt_result kind=code-prompt action=submit session=ses_main ok=1 response_ok=0 code=capability_denied$/, 'readonly denied submit result')
one(steps[3].responses, /^info service_response .*ok=0 .*code=capability_denied/, 'readonly service denial response')
one(steps[3].histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=1$/, 'readonly history add')
for (const bad of [/op=code-row /, /op=open-file /, /op=code-session /,
                   /op=code-config /, /op=code-permission /, /op=code-question /,
                   /op=focus /, /op=attention /]) {
  const all = Object.values(steps).flatMap(s => s.reqs)
  if (all.some(l => bad.test(l)))
    fail('readonly unexpected request ' + bad + ': ' + JSON.stringify(all.filter(l => bad.test(l))))
}
if (!/active_title="Code: Row actions"/.test(steps[3].line))
  fail('readonly prompt submit changed focused Code view: ' + steps[4].line)
console.log('  Code Enter read-only role denial/no-mutation assertions PASS')
NODE
check_ppm_ink "$CEP_STEPS/readonly/step-01.ppm" 800 400 50
if cmp -s "$CEP_STEPS/readonly/step-01.ppm" "$CEP_STEPS/readonly/step-03.ppm"; then
  echo "test: 156 readonly prompt open/submit-close PPM did not change" >&2
  exit 1
fi

# ---- 4. Offscreen selected row in windowed Code view --------------------
cat >"$CEP_DIR/offscreen.txt" <<'EOF'
focus ses_main
code-row select question:form_2
key Enter
text offscreen prompt
key Enter
EOF
run_cep_host offscreen edit "$CEP_DIR/offscreen.txt" \
  --windowed-view --height 200
node - "$CEP_DIR/offscreen.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], histories: [], results: [], reqs: [],
           responses: [], rows: [], cursors: [], windows: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info service_window ')) pending.windows.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 offscreen ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
for (let n = 1; n <= 5; n++)
  if (!/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response_ok mismatch: ' + steps[n].line)
one(steps[2].reqs, /op=code-row .*fields="action":"select","row_id":"question:form_2"$/, 'offscreen select request')
one(steps[2].cursors, /selection_row_id=question:form_2/, 'offscreen selection metadata')
one(steps[3].codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/, 'offscreen Enter log')
one(steps[3].prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'offscreen Enter prompt open')
if (steps[3].reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('offscreen Enter sent request: ' + JSON.stringify(steps[3].reqs))
one(steps[4].prompts, /kind=code-prompt .*text="offscreen prompt" event=edit$/, 'offscreen prompt edit')
one(steps[5].reqs, /op=code-prompt .*fields="session":"ses_main","text":"offscreen prompt"$/, 'offscreen prompt request')
one(steps[5].histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=2 count=2$|^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=\d+$/, 'offscreen history add')
const all = Object.values(steps).flatMap(s => s.reqs)
if (all.some(l => /op=code-row .*fields="action":"activate"/.test(l)) ||
    all.some(l => /op=open-file /.test(l)))
  fail('offscreen Enter activated/open-file: ' + JSON.stringify(all))
console.log('  Code Enter offscreen row prompt-entry assertions PASS')
NODE
check_ppm_ink "$CEP_DIR/offscreen.ppm" 800 200 50

# ---- 5. Fake service: no-row Code view targets active session; no-session --
CEP_FAKE_JS="$CEP_DIR/fake-service.mjs"
cat >"$CEP_FAKE_JS" <<'NODE'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, logFile, mode ] = process.argv.slice(2)
try { Fs.unlinkSync(sock) } catch {}
const log = Fs.createWriteStream(logFile, { flags: 'a' })
function respond(s, obj) { s.write(JSON.stringify(obj) + '\n') }
function codeView() {
  const text = mode === 'nosession' ? 'No session Code view' : 'No row Code view'
  const view = {
    id: 'view-0', kind: 'external-stream', surface: 'code-session',
    title: 'Code: Fake', editable: false, line_count: 1, lines: [ text ],
    rows: [], cursor: { kind: 'none', row: -1, row_id: '' },
    selection: { kind: 'none', row: -1, row_id: '' },
    external: mode === 'nosession'
      ? { status: 'idle' }
      : { session_id: 'ses_fake', status: 'idle', lane: 'main', lane_kind: 'main' },
    actions: [],
  }
  return {
    seq: 1, size: { cols: 80, rows: 20 },
    buffer: { name: 'Code: Fake', modified: 0, point: 0 },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: [ text ], view_schema: 1,
    layout: { active_pane: 'pane-0', focus: 'view-0',
      tabs: [ { id: 'tab-0', view: 'view-0', title: 'Code: Fake', kind: 'external-stream' } ],
      active_tab: 'tab-0', active_tab_index: 0,
      root: {
        kind: 'pane', id: 'pane-0', rect: { x: 0, y: 1, cols: 80, rows: 19 },
        view: 'view-0', scroll: { x: 0, y: 0 },
        viewport: { cols: 80, rows: 19, first_line: 0 }
      } },
    views: [ view ],
    domain: { attention: [], sessions: [] },
  }
}
const server = Net.createServer((s) => {
  let buf = ''
  s.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    for (;;) {
      const nl = buf.indexOf('\n')
      if (nl < 0) break
      const line = buf.slice(0, nl)
      buf = buf.slice(nl + 1)
      if (!line.trim()) continue
      const req = JSON.parse(line)
      log.write(JSON.stringify({ op: req.op, id: req.id }) + '\n')
      const base = { v: 1, id: req.id, type: 'response', ok: true }
      if (req.op === 'hello') {
        const token = Fs.readFileSync(tokenFile, 'utf8').trim()
        if (req.token !== token) {
          respond(s, { ...base, ok: false, code: 'bad_token', error: 'denied' })
          continue
        }
        respond(s, { ...base, protocol: 'trich-context', protocol_version: 1,
          capabilities: [ 'hello', 'view', 'state', 'frame', 'subscribe' ],
          view_schema: 1 })
      } else if (req.op === 'view') {
        respond(s, { ...base, view: codeView() })
      } else if (req.op === 'subscribe') {
        respond(s, { ...base, subscriber: 'sub-0', seq: 1 })
      } else {
        respond(s, { ...base, seq: 1 })
      }
    }
  })
  s.on('error', () => {})
})
server.listen(sock, () => { Fs.chmodSync(sock, 0o600) })
process.on('SIGTERM', () => {
  server.close()
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
})
NODE
start_cep_fake() {
  fake_mode=$1
  CEP_FAKE_DIR="$CEP_DIR/fake-$fake_mode"
  CEP_FAKE_SOCK="$CEP_FAKE_DIR/context.sock"
  CEP_FAKE_TOKEN="$CEP_FAKE_DIR/token"
  CEP_FAKE_LOG="$CEP_FAKE_DIR/requests.jsonl"
  mkdir -p "$CEP_FAKE_DIR"
  printf 'fake-token-code-enter-126-%s\n' "$fake_mode" >"$CEP_FAKE_TOKEN"
  chmod 600 "$CEP_FAKE_TOKEN"
  node "$CEP_FAKE_JS" "$CEP_FAKE_SOCK" "$CEP_FAKE_TOKEN" \
    "$CEP_FAKE_LOG" "$fake_mode" >"$CEP_FAKE_DIR/svc.out" \
    2>"$CEP_FAKE_DIR/svc.err" &
  CEP_FAKE_PID=$!
  i=0
  while [ ! -S "$CEP_FAKE_SOCK" ] && [ "$i" -lt 250 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$CEP_FAKE_SOCK" ] || {
    echo "test: 156 fake $fake_mode socket did not appear" >&2
    cat "$CEP_FAKE_DIR/svc.err" >&2 || true
    exit 1
  }
}
stop_cep_fake() {
  if [ -n "${CEP_FAKE_PID:-}" ]; then
    kill -TERM "$CEP_FAKE_PID" 2>/dev/null || true
    wait "$CEP_FAKE_PID" 2>/dev/null || true
    CEP_FAKE_PID=""
  fi
}
run_cep_fake_host() {
  name=$1
  script=$2
  mkdir -p "$CEP_FAKE_DIR/steps-$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --socket "$CEP_FAKE_SOCK" --token-file "$CEP_FAKE_TOKEN" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$CEP_FAKE_DIR/steps-$name" \
    --ppm "$CEP_FAKE_DIR/$name.ppm" --width 800 --height 400 --no-syntax \
    >"$CEP_FAKE_DIR/$name.out" 2>"$CEP_FAKE_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 156 fake $name host exited $rc" >&2
    cat "$CEP_FAKE_DIR/$name.out" "$CEP_FAKE_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$CEP_FAKE_DIR/$name.err" || {
    echo "test: 156 fake $name missing ready stage" >&2
    cat "$CEP_FAKE_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$CEP_FAKE_DIR/$name.out"; then
    echo "test: 156 fake $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$CEP_FAKE_DIR/$name.out" >&2 || true
    cat "$CEP_FAKE_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# No row/selection at all: Enter still opens prompt for active Code session.
start_cep_fake session
printf 'key Enter\ntext fake prompt\nkey Enter\n' >"$CEP_FAKE_DIR/norow.txt"
run_cep_fake_host norow "$CEP_FAKE_DIR/norow.txt"
node - "$CEP_FAKE_DIR/norow.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], histories: [], results: [], reqs: [],
           responses: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 norow ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
for (let n = 1; n <= 3; n++)
  if (!/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response_ok mismatch: ' + steps[n].line)
one(steps[1].codePrompts, /^info host_code_prompt action=open kind=code-prompt session=ses_fake view=view-0 source=key result=ok no_mutation=0$/, 'norow Enter log')
one(steps[1].prompts, /^info host_prompt active=1 kind=code-prompt target=ses_fake session=ses_fake text="" event=open$/, 'norow prompt open')
if (steps[1].reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('norow prompt open sent request: ' + JSON.stringify(steps[1].reqs))
one(steps[2].prompts, /kind=code-prompt .*text="fake prompt" event=edit$/, 'norow prompt edit')
one(steps[3].reqs, /op=code-prompt .*fields="session":"ses_fake","text":"fake prompt"$/, 'norow prompt request')
one(steps[3].results, /^info host_prompt_result kind=code-prompt action=submit session=ses_fake ok=1 response_ok=1 code=$/, 'norow submit result')
one(steps[3].histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_fake index=0 count=1$/, 'norow history add')
const all = Object.values(steps).flatMap(s => s.reqs)
if (all.some(l => /op=code-row |op=open-file /.test(l)))
  fail('norow Enter sent row/open-file request: ' + JSON.stringify(all))
console.log('  Code Enter no-row prompt-entry assertions PASS')
NODE
check_ppm_ink "$CEP_FAKE_DIR/norow.ppm" 800 400 50
if cmp -s "$CEP_FAKE_DIR/steps-norow/step-01.ppm" "$CEP_FAKE_DIR/steps-norow/step-02.ppm"; then
  echo "test: 156 fake no-row Enter prompt edit PPM did not change" >&2
  exit 1
fi
if grep -q '"op":"code-row"\|"op":"open-file"' "$CEP_FAKE_LOG" "$CEP_FAKE_DIR/norow.out"; then
  echo "test: 156 fake no-row Enter sent row/open-file request" >&2
  exit 1
fi
if ! grep -q '"op":"code-prompt"' "$CEP_FAKE_LOG"; then
  echo "test: 156 fake no-row submit did not send code-prompt to service" >&2
  cat "$CEP_FAKE_LOG" >&2 || true
  exit 1
fi
stop_cep_fake

# No Code session resolves: bounded no_session log/Yell, no prompt/request.
start_cep_fake nosession
printf 'key Enter\n' >"$CEP_FAKE_DIR/nosession.txt"
run_cep_fake_host nosession "$CEP_FAKE_DIR/nosession.txt"
node - "$CEP_FAKE_DIR/nosession.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], yells: [], reqs: [], events: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 nosession ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
if (!steps[1] || !/response_ok=1 /.test(steps[1].line))
  fail('step 1 response_ok mismatch: ' + (steps[1] ? steps[1].line : 'missing'))
one(steps[1].codePrompts, /^info host_code_prompt action=open kind=code-prompt session= view= source=key result=no_session no_mutation=1$/, 'no-session Enter log')
one(steps[1].yells, /^info host_yell source=key .* text="Code: no Code session for prompt"$/, 'no-session bounded yell')
if (steps[1].prompts.some(l => /kind=code-prompt |event=open/.test(l)))
  fail('no-session Enter opened a host prompt: ' + JSON.stringify(steps[1].prompts))
if (steps[1].reqs.filter(l => !/ op=view-inset /.test(l)).length) fail('no-session Enter sent request: ' + JSON.stringify(steps[1].reqs))
if (steps[1].events.some(l => !/type=resize /.test(l))) fail('no-session Enter sent apply event: ' + JSON.stringify(steps[1].events))
console.log('  Code Enter no-session bounded no-op/Yell assertions PASS')
NODE
if grep -q '"op":"code-prompt"\|"op":"code-row"\|"op":"open-file"\|"op":"code-session"\|"op":"code-config"' "$CEP_FAKE_LOG" "$CEP_FAKE_DIR/nosession.out"; then
  echo "test: 156 fake no-session Enter sent a mutating/Code prompt request" >&2
  exit 1
fi
grep -q "info host_code_prompt action=open kind=code-prompt session= view= source=key result=no_session no_mutation=1" "$CEP_FAKE_DIR/nosession.out" || {
  echo "test: 156 fake no-session log missing" >&2
  cat "$CEP_FAKE_DIR/nosession.out" >&2 || true
  exit 1
}
stop_cep_fake

# ---- 6. Workspace/token non-leak + explicit row action parity ------------
cmp -s "$CEP_WORK/parser.go" "$CEP_DIR/parser.before" || {
  echo "test: 156 Code Enter prompt path mutated parser.go" >&2
  diff -u "$CEP_DIR/parser.before" "$CEP_WORK/parser.go" >&2 || true
  exit 1
}
if grep -Fq "$CEP_TOKEN_VALUE" "$CEP_DIR"/*.out "$CEP_DIR"/*.err \
   "$CEP_DIR"/svc.* "$CEP_WORK/parser.go" 2>/dev/null; then
  echo "test: 156 capability token leaked into output/log/workspace" >&2
  exit 1
fi
for tok in "$CEP_DIR"/fake-*/token; do
  t=$(cat "$tok")
  if grep -Fq "$t" "$CEP_DIR"/fake-*/*.out "$CEP_DIR"/fake-*/*.err \
       "$CEP_DIR"/fake-*/svc.* "$CEP_WORK/parser.go" 2>/dev/null; then
    echo "test: 156 fake token leaked into output/log/workspace" >&2
    exit 1
  fi
done

# Explicit command/script/pointer row activation remains live alongside Enter.
cat >"$CEP_DIR/rowactivate.txt" <<'EOF'
focus ses_main
command list
describe-key open
describe-key key Enter
describe-key open
describe-key key C-m
code-row select part:call_diff:diff:5
command run code row activate
EOF
run_cep_host rowactivate edit "$CEP_DIR/rowactivate.txt"
grep -q '^info host_command_list .* name="code row activate" key="" contexts=service description="Activate selected Code row" modes=code$' "$CEP_DIR/rowactivate.out" || {
  echo "test: 156 code row activate command metadata missing" >&2
  grep '^info host_command_list ' "$CEP_DIR/rowactivate.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="Enter" command="code prompt" .* context="service" mode=code found=1$' "$CEP_DIR/rowactivate.out" || {
  echo "test: 156 describe-key Enter on Code missing" >&2
  grep '^info describe_key ' "$CEP_DIR/rowactivate.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="C-m" command="code prompt" .* context="service" mode=code found=1$' "$CEP_DIR/rowactivate.out" || {
  echo "test: 156 describe-key C-m on Code missing" >&2
  grep '^info describe_key ' "$CEP_DIR/rowactivate.out" >&2 || true
  exit 1
}
node - "$CEP_DIR/rowactivate.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], codePrompts: [], reqs: [], rrows: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 156 rowactivate ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
for (let n = 1; n <= 8; n++)
  if (!/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response_ok mismatch: ' + steps[n].line)
one(steps[7].reqs, /op=code-row .*fields="action":"select","row_id":"part:call_diff:diff:5"$/, 'row select')
one(steps[8].reqs, /op=code-row .*fields="action":"activate"$/, 'code row activate command request')
one(steps[8].rrows, /action=activate row=6 row_id=part:call_diff:diff:5 row_kind=diff-add row_action=open-file path="parser.go" line=25 col=1/, 'code row activate command action response')
if (steps[8].codePrompts.length || steps[8].prompts.length)
  fail('code row activate command opened prompt: ' + JSON.stringify(steps[8]))
if (!/active_kind=editable active_title="parser.go"/.test(steps[8].line))
  fail('code row activate command did not open parser.go: ' + steps[8].line)
console.log('  Code row activate command prompt-bypass parity assertions PASS')
NODE
check_ppm_ink "$CEP_DIR/rowactivate.ppm" 800 400 50
if grep -Fq "$CEP_TOKEN_VALUE" "$CEP_DIR"/rowactivate.out \
   "$CEP_DIR"/rowactivate.err "$CEP_DIR"/svc.* 2>/dev/null; then
  echo "test: 156 capability token leaked into row-activate output/log" >&2
  exit 1
fi
cmp -s "$CEP_WORK/parser.go" "$CEP_DIR/parser.before" || {
  echo "test: 156 row-activate or Enter path mutated parser.go" >&2
  diff -u "$CEP_DIR/parser.before" "$CEP_WORK/parser.go" >&2 || true
  exit 1
}

# ---- 5b. C-x C-c from an open Code prompt cancels draft and continues quit --
cat >"$CEP_DIR/quit-code-prompt.txt" <<'EOF'
focus ses_sub
key Enter
text draft quit prompt
key C-x C-c
EOF
run_cep_host quit-code-prompt edit "$CEP_DIR/quit-code-prompt.txt"
node - "$CEP_DIR/quit-code-prompt.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], quits: [], exits: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_quit ')) pending.quits.push(line)
  else if (line.startsWith('info host_exit ')) pending.exits.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], quits: [], exits: [] }
    }
  }
}
const fail = msg => { console.error('test: 156 quit-code-prompt ' + msg); process.exit(1) }
const one = (list, re, desc) => {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
const none = (list, re, desc) => {
  if (list.some(l => re.test(l))) fail(desc + ' unexpected ' + re)
}
one(steps[2].prompts, /^info host_prompt active=1 kind=code-prompt .*event=open$/, 'open Code prompt')
one(steps[3].prompts, /^info host_prompt active=1 kind=code-prompt .*text="draft quit prompt" event=edit$/, 'draft edit')
one(steps[4].prompts, /^info host_prompt active=1 kind=code-prompt .*event=cancel$/, 'C-x C-c cancels Code prompt draft')
none(steps[4].prompts, /^info host_prompt active=1 kind=quit-/, 'busy agents add no prompt after Code prompt cancel')
one(steps[4].exits, /^info host_exit reason=key seq="C-x C-c"$/, 'C-x C-c exits immediately after cancelling Code prompt')
const allExits = Object.values(steps).flatMap(s => s.exits)
if (!allExits.some(l => /^info host_exit reason=key seq="C-x C-c"$/.test(l)))
  fail('quit did not complete with original C-x C-c keyseq: ' + JSON.stringify(allExits))
console.log('  Code prompt C-x C-c cancel+continue quit assertions PASS')
NODE

# ---- 5c. Visual selection/copy in the open Code prompt panel ----
cat >"$CEP_DIR/prompt-select.txt" <<'EOF'
focus ses_main
key Enter
text draft quit prompt
drag-at 24 391 196 391
key A-w
key C-g
key Escape
EOF
run_cep_host prompt-select edit "$CEP_DIR/prompt-select.txt"
node - "$CEP_DIR/prompt-select.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], visuals: [], clips: [], reqs: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info visual_selection ')) pending.visuals.push(line)
  else if (line.startsWith('info clipboard ')) pending.clips.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], visuals: [], clips: [], reqs: [] }
    }
  }
}
const fail = msg => { console.error('test: 156 prompt-select ' + msg); process.exit(1) }
const one = (list, re, desc) => {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
one(steps[2].prompts, /^info host_prompt active=1 kind=code-prompt .*event=open$/, 'open Code prompt')
one(steps[3].prompts, /^info host_prompt active=1 kind=code-prompt .*text="draft quit prompt" event=edit$/, 'draft edit')
one(steps[4].visuals, /^info visual_selection action=select source=pointer reason=drag bytes=17 lines=1 truncated=0 text="draft quit prompt"$/, 'prompt input visual selection')
if (steps[4].reqs.some(l => /op=code-prompt /.test(l)))
  fail('prompt selection sent a code-prompt request')
one(steps[5].clips, /^info clipboard action=copy source=key ok=1 bytes=17$/, 'prompt visual A-w copy')
one(steps[6].visuals, /^info visual_selection action=clear reason=key$/, 'C-g clears prompt visual selection')
one(steps[7].prompts, /^info host_prompt active=1 kind=code-prompt .*event=cancel$/, 'Escape still cancels prompt after selection clear')
console.log('  Code prompt panel visual select/copy assertions PASS')
NODE

kill -0 "$SVC_PID" 2>/dev/null || { echo "test: 156 service died" >&2; exit 1; }
cat >"$CEP_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CEP_SOCK" --token-file "$CEP_TOKEN" --role command \
  --session ses_cep_quit <"$CEP_DIR/quit.jsonl" \
  >"$CEP_DIR/quit.out" 2>"$CEP_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 156 service quit exit want 0 got $rc" >&2
  cat "$CEP_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$CEP_SOCK" ] && [ ! -e "$CEP_TOKEN" ] || {
  echo "test: 156 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 156 Code Enter opens Code prompt entry (rawkey/command/row/subagent/read-only/offscreen/fake/precedence/PPM/non-leak)"
