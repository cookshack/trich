#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 213. Bred `yes`/`no` (Code y/n) parity: pending permission answers
# once/reject without switching agent, Main y/n first switches to build then
# submits literal "yes"/"no", subagent lane sends without agent switch, and
# Bred promptBlocked guards (open Code prompt, pending question, missing model)
# block with no mutation. Covers keys and commands, logs and token non-leak.
C213_DIR="$TMP/codeyesno213"
C213_RT="$C213_DIR/runtime"
C213_WORK="$C213_DIR/work"
C213_SOCK="$C213_RT/context.sock"
C213_TOKEN="$C213_RT/token"
C213_FIXTURE="$C213_DIR/yesno.events.jsonl"
C213_STEPS="$C213_DIR/steps"
mkdir -p "$C213_RT" "$C213_WORK" "$C213_STEPS"
chmod 700 "$C213_RT"
printf 'package parser\n' >"$C213_WORK/parser.go"
cat >"$C213_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main yesno","agent":"planner","model":{"id":"claude-sonnet-4","providerID":"anthropic"}}}
{"type":"session.created","data":{"sessionID":"ses_q","title":"Question yesno","agent":"build","model":{"id":"claude-sonnet-4","providerID":"anthropic"}}}
{"type":"form.created","data":{"sessionID":"ses_q","form":{"id":"form_1","title":"Pick one","fields":[{"key":"scope","title":"Scope","type":"string"}]}}}
{"type":"session.created","data":{"sessionID":"ses_nomodel","title":"No model yesno","agent":"build"}}
{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_main","title":"Lane yesno","agent":"explore","model":{"id":"claude-sonnet-4","providerID":"anthropic"}}}
{"type":"session.created","data":{"sessionID":"ses_perm","title":"Perm yesno","agent":"planner","model":{"id":"claude-sonnet-4","providerID":"anthropic"}}}
{"type":"permission.asked","data":{"id":"perm_y","sessionID":"ses_perm","action":"edit","resources":["parser.go"]}}
{"type":"permission.asked","data":{"id":"perm_n","sessionID":"ses_perm","action":"bash","resources":["go test"]}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C213_RT" --work "$C213_WORK" \
  --context-id ctx-host-code213 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C213_FIXTURE" \
  >"$C213_DIR/svc.out" 2>"$C213_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C213_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 213 service exited early" >&2
    cat "$C213_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C213_SOCK" ] || {
  echo "test: 213 context socket missing" >&2
  cat "$C213_DIR/svc.err" >&2 || true
  exit 1
}
C213_TOKEN_VALUE=$(cat "$C213_TOKEN")

cat >"$C213_DIR/script.txt" <<'EOF'
focus ses_q
key y
focus ses_nomodel
key y
focus ses_sub
key y
focus ses_main
key y
key n
command run yes
command run no
focus ses_perm
key y
key n
focus ses_main
key Enter
command run yes
key C-g
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C213_SOCK" --token-file "$C213_TOKEN" --role edit \
  --exit-after-ready --script "$C213_DIR/script.txt" \
  --ppm-step-dir "$C213_STEPS" --ppm "$C213_DIR/run.ppm" \
  --width 800 --height 400 --no-syntax \
  >"$C213_DIR/out" 2>"$C213_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 213 host exited $rc" >&2
  cat "$C213_DIR/out" "$C213_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C213_DIR/err" || {
  echo "test: 213 host missing ready stage" >&2
  cat "$C213_DIR/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$C213_DIR/out"; then
  echo "test: 213 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$C213_DIR/out" >&2 || true
  cat "$C213_DIR/out" >&2 || true
  exit 1
fi
node - "$C213_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { reqs: [], yells: [], configs: [], yesnos: [], prompts: [] }
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info host_code_config ')) pending.configs.push(line)
  else if (line.startsWith('info host_code_yesno ')) pending.yesnos.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 213 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function blocked(n, reason, text) {
  one(step(n).yesnos, new RegExp('^info host_code_yesno action=blocked session=\\S+ reason=' + reason + ' source=\\S+ no_mutation=1$'), 'step ' + n + ' blocked log')
  one(step(n).yells, new RegExp('^info host_yell .* text="' + text + '"$'), 'step ' + n + ' yell')
  none(step(n).reqs, /op=code-config|op=code-prompt|op=code-permission/, 'step ' + n + ' blocked mutation')
}
// 2: pending question blocks y in main context.
blocked(2, 'question', 'Question pending')
// 4: missing model/provider blocks y.
blocked(4, 'model', 'No model selected')
// 6: subagent lane sends literal yes without switching agent to build.
one(step(6).reqs, /^info window_request .*op=code-prompt .*fields="session":"ses_sub","text":"yes"$/, 'step 6 subagent yes prompt')
none(step(6).reqs, /op=code-config/, 'step 6 subagent no agent switch')
one(step(6).yesnos, /^info host_code_yesno action=send session=ses_sub text=yes source=key ok=1 response_ok=1 code=$/, 'step 6 send log')
// 8: Main y switches planner -> build before submitting yes.
one(step(8).reqs, /^info window_request .*op=code-config .*fields="action":"agent","session":"ses_main","agent":"build"$/, 'step 8 build switch request')
one(step(8).reqs, /^info window_request .*op=code-prompt .*fields="session":"ses_main","text":"yes"$/, 'step 8 yes prompt')
one(step(8).configs, /^info host_code_config action=agent agent=build session=ses_main source=key mode=code ok=1 response_ok=1 code= no_mutation=0$/, 'step 8 build switch log')
{
  const i = step(8).reqs.findIndex(l => /op=code-config/.test(l))
  const j = step(8).reqs.findIndex(l => /op=code-prompt/.test(l))
  if (!(i >= 0 && j > i)) fail('step 8 agent switch must precede code-prompt')
}
one(step(8).yesnos, /^info host_code_yesno action=send session=ses_main text=yes source=key ok=1 response_ok=1 code=$/, 'step 8 send log')
// 9: n submits literal no.
one(step(9).reqs, /^info window_request .*op=code-prompt .*fields="session":"ses_main","text":"no"$/, 'step 9 no prompt')
one(step(9).yesnos, /^info host_code_yesno action=send session=ses_main text=no source=key ok=1 response_ok=1 code=$/, 'step 9 send log')
// 10/11: yes/no commands behave like keys.
one(step(10).reqs, /^info window_request .*op=code-config .*fields="action":"agent","session":"ses_main","agent":"build"$/, 'step 10 command yes build switch')
one(step(10).reqs, /^info window_request .*op=code-prompt .*fields="session":"ses_main","text":"yes"$/, 'step 10 command yes prompt')
one(step(10).yesnos, /^info host_code_yesno action=send session=ses_main text=yes source=command ok=1/, 'step 10 command send log')
one(step(11).reqs, /^info window_request .*op=code-prompt .*fields="session":"ses_main","text":"no"$/, 'step 11 command no prompt')
one(step(11).yesnos, /^info host_code_yesno action=send session=ses_main text=no source=command ok=1/, 'step 11 command send log')
// 13/14: pending permission answers once/reject and never switches agent.
one(step(13).reqs, /^info window_request .*op=code-permission .*fields="session":"ses_perm","request_id":"perm_y","decision":"once"$/, 'step 13 permission once')
none(step(13).reqs, /op=code-config|op=code-prompt/, 'step 13 permission no agent switch/prompt')
one(step(14).reqs, /^info window_request .*op=code-permission .*fields="session":"ses_perm","request_id":"perm_n","decision":"reject"$/, 'step 14 permission reject')
none(step(14).reqs, /op=code-config|op=code-prompt/, 'step 14 permission no agent switch/prompt')
// 16 opens code-prompt; 17 command yes must yell Close the prompt first.
one(step(16).prompts, /^info host_prompt active=1 kind=code-prompt .*event=open$/, 'step 16 prompt open')
blocked(17, 'prompt_open', 'Close the prompt first')
NODE
if grep -q "$C213_TOKEN_VALUE" "$C213_DIR/out"; then
  echo "test: 213 token leaked in host output" >&2
  exit 1
fi
echo "test: PASS 213 Code y/n Bred yes/no commands, build switch and promptBlocked guards"
