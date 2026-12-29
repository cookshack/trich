#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 103. Code agent/model selection and status: code-config script hook,
#     b/p Code keys, command registry/chooser/picker (agents + provider->model
#     ->variant stages, scroll/select/cancel/Escape/C-g), per-buffer
#     selections without new-session leakage (new creates use option defaults),
#     session isolation,
#     subagent lane blocked, permission decisions unaffected, service/status/PPM
#     evidence, describe-key C-h k, workspace/token non-leak.
CC_DIR="$TMP/cc"
CC_RUNTIME="$CC_DIR/runtime"
CC_WORK="$CC_DIR/work"
CC_SOCK="$CC_RUNTIME/context.sock"
CC_TOKEN="$CC_RUNTIME/token"
CC_STEPS="$CC_DIR/steps"
mkdir -p "$CC_RUNTIME" "$CC_WORK" "$CC_STEPS"
chmod 700 "$CC_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$CC_WORK/parser.go"
( cd "$CC_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$CC_DIR/workspace.before"
"$GO_WRAPPER" --service socket --runtime-dir "$CC_RUNTIME" --work "$CC_WORK" \
  --context-id ctx-host-cc --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CC_DIR/svc.out" 2>"$CC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CC_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 103 socket service exited early" >&2
    cat "$CC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CC_SOCK" ] || {
  echo "test: 103 context socket did not appear" >&2
  cat "$CC_DIR/svc.err" >&2 || true
  exit 1
}
CC_TOKEN_VALUE=$(cat "$CC_TOKEN")

cat >"$CC_DIR/script.txt" <<'EOF'
focus ses_main
code-new
focus ses_main
key p
key b
key a
command run permission reject
command run set agent
key Down
key Enter
command run set agent
key Escape
command run set agent
key C-g
command run set code model
key Escape
command run set code model
key C-g
command run set code model
key Down
key Enter
key Enter
key Down
key Enter
code-new Remembered
focus ses_sub
key p
key b
focus ses_main
code-config status
code-config agent build view view-1
command run toggle code agent
code-config model openai gpt-5 high
code-config model openai gpt-5 bogus
code-config model openai nope
code-config agent bogus
code-config list agents
code-config list models
code-config list
key C-h k
key b
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$CC_SOCK" --token-file "$CC_TOKEN" --role edit \
  --exit-after-ready --script "$CC_DIR/script.txt" \
  --ppm-step-dir "$CC_STEPS" --ppm "$CC_DIR/cc.ppm" \
  --width 800 --height 400 >"$CC_DIR/host.out" 2>"$CC_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 103 host exited $rc" >&2
  cat "$CC_DIR/host.out" "$CC_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CC_DIR/host.err" || {
  echo "test: 103 host missing ready stage" >&2
  cat "$CC_DIR/host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$CC_DIR/svc.err"; then
  echo "test: 103 service stderr reported errors" >&2
  cat "$CC_DIR/svc.err" >&2 || true
  exit 1
fi
if grep -Fq "$CC_TOKEN_VALUE" "$CC_DIR/host.out" "$CC_DIR/host.err" \
    "$CC_DIR/svc.out" "$CC_DIR/svc.err"; then
  echo "test: 103 capability token leaked in logs" >&2
  exit 1
fi
( cd "$CC_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$CC_DIR/workspace.after"
if ! cmp -s "$CC_DIR/workspace.before" "$CC_DIR/workspace.after"; then
  echo "test: 103 workspace mutated" >&2
  diff -u "$CC_DIR/workspace.before" "$CC_DIR/workspace.after" >&2 || true
  exit 1
fi
if find "$CC_WORK" -maxdepth 2 \( -name '*.state' -o -name '*.frame' -o -name '*.trace' \) | grep -q .; then
  echo "test: 103 canonical .state/.frame/.trace file created" >&2
  exit 1
fi

for pair in '07 08' '14 15' '23 24' '39 40'; do
  set -- $pair
  prev="$CC_STEPS/step-$1.ppm"
  cur="$CC_STEPS/step-$2.ppm"
  if [ ! -s "$prev" ] || [ ! -s "$cur" ]; then
    echo "test: 103 missing PPM step evidence $prev/$cur" >&2
    exit 1
  fi
  if cmp -s "$prev" "$cur"; then
    echo "test: 103 overlay step $2 did not change rendered frame vs step $1" >&2
    exit 1
  fi
done
check_ppm_ink "$CC_STEPS/step-08.ppm" 800 400 1000
check_ppm_ink "$CC_DIR/cc.ppm" 800 400 1000

node - "$CC_DIR/host.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = {
  reqs: [], prompts: [], pickers: [], configs: [], statuses: [],
  results: [], commands: [], describes: [], externals: [],
  sessions: [], switchers: [], errors: [],
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_command ')) pending.commands.push(line)
  else if (line.startsWith('info describe_key ')) pending.describes.push(line)
  else if (line.startsWith('info code_picker ')) pending.pickers.push(line)
  else if (line.startsWith('info host_code_config ')) pending.configs.push(line)
  else if (line.startsWith('info service_external ')) pending.externals.push(line)
  else if (line.startsWith('info service_session ')) pending.sessions.push(line)
  else if (line.startsWith('info service_switcher_item ')) pending.switchers.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = {
        reqs: [], prompts: [], pickers: [], configs: [], statuses: [],
        results: [], commands: [], describes: [], externals: [],
        sessions: [], switchers: [], errors: [],
      }
    }
  }
}
function fail(msg) {
  console.error('test: 103 ' + msg)
  process.exit(1)
}
function step(n) {
  if (!steps[n])
    fail('missing script step ' + n)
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
function status(n, re) {
  one(step(n).statuses, re, 'step ' + n + ' host_status')
}
function req(n, re, desc) {
  one(step(n).reqs, re, 'step ' + n + ' request' + (desc ? ' ' + desc : ''))
}
function noReq(n, re, desc) {
  none(step(n).reqs, re, 'step ' + n + ' request' + (desc ? ' ' + desc : ''))
}

if (Object.keys(steps).length !== 41)
  fail('expected 41 script steps, got ' + Object.keys(steps).length)
for (let n = 1; n <= 41; n++) {
  const st = step(n)
  const m = st.line.match(/response_ok=(\d+)/)
  if (!m)
    fail('step ' + n + ' missing response_ok: ' + st.line)
  const wantZero = n >= 34 && n <= 36
  if (Number(m[1]) !== (wantZero ? 0 : 1))
    fail('step ' + n + ' response_ok=' + m[1] + ' want ' + (wantZero ? 0 : 1) +
      ' line=' + st.line)
}

// 1-2: look at ses_main then default code-new starts in planner and no model.
none(step(1).reqs, /op=code-config/, 'focus should not send code-config')
none(step(2).reqs, /op=code-config .*"action":"(agent|model)"/, 'default code-new sent code-config agent/model')
req(2, /op=code-session .*fields="action":"create","agent":"planner"$/, 'default create')
req(2, /op=code-config .*fields="action":"thinking","session":"ses_created_1","mode":"mid"$/, 'default thinking')
status(2, /status: Code: New session  ses_created_1  idle  agent=planner  model=-/)
one(step(2).sessions, /id=ses_created_1 .*title="New session" agent=planner$/)
one(step(2).externals, /view=view-3 .*session=ses_created_1 .*agent=planner$/)

// 3-5: p/b target focused ses_main only.
req(4, /op=code-config .*fields="action":"agent","session":"ses_main","agent":"planner"$/)
one(step(4).configs, /host_code_config action=agent agent=planner session=ses_main source=key mode=code ok=1 response_ok=1 code= no_mutation=0/)
status(4, /status: Code: Fix parser  ses_main  busy  agent=planner  model=-/)
req(5, /op=code-config .*fields="action":"agent","session":"ses_main","agent":"build"$/)
one(step(5).configs, /host_code_config action=agent agent=build session=ses_main source=key mode=code ok=1 response_ok=1 code= no_mutation=0/)
status(5, /status: Code: Fix parser  ses_main  busy  agent=build  model=-/)
none(step(4).reqs, /session":"ses_created_1/, 'p switched unrelated new session')
none(step(5).reqs, /session":"ses_created_1/, 'b switched unrelated new session')

// 6-7: a and permission-reject command remain permission decisions, not agent switches.
req(6, /op=code-permission .*"session":"ses_main","request_id":"perm_1","decision":"always"$/)
noReq(6, /op=code-config/, 'a key sent code-config')
req(7, /op=code-permission .*"session":"ses_main","request_id":"perm_2","decision":"reject"$/)
noReq(7, /op=code-config/, 'permission reject sent code-config')

// 8-10: agent chooser list open/current marker, move, submit.
req(8, /op=code-config .*fields="action":"list","kind":"agents","session":"ses_main","view":"view-1"$/)
one(step(8).configs, /host_code_config action=list kind=agents session=ses_main view=view-1 source=direct ok=1 response_ok=1 agents=4/)
one(step(8).pickers, /code_picker kind=code-agent-picker stage=agent selection=0 count=2 selection_id=build current_agent=build .*event=open/)
one(step(9).pickers, /code_picker kind=code-agent-picker stage=agent selection=1 count=2 selection_id=planner current_agent=build .*event=edit/)
noReq(9, /op=code-config/, 'picker move hit service')
req(10, /op=code-config .*fields="action":"agent","session":"ses_main","agent":"planner"$/)
one(step(10).configs, /host_code_config action=agent agent=planner session=ses_main source=prompt mode=code ok=1/)
one(step(10).results, /host_prompt_result kind=code-agent-picker action=submit agent=planner ok=1 response_ok=1/)
one(step(10).pickers, /event=submit$/)
status(10, /status: Code: Fix parser  ses_main  busy  agent=planner  model=-/)

// 11-14: agent chooser cancel via Escape and C-g leaves selection intact.
req(11, /op=code-config .*"action":"list","kind":"agents"/)
one(step(11).pickers, /selection_id=planner current_agent=planner .*event=open/)
one(step(12).results, /kind=code-agent-picker action=cancel ok=1 result=cancel no_mutation=1/)
one(step(12).pickers, /event=cancel$/)
noReq(12, /op=code-config/, 'agent Escape cancel hit service')
req(13, /op=code-config .*"action":"list","kind":"agents"/)
one(step(14).results, /kind=code-agent-picker action=cancel ok=1 result=cancel no_mutation=1/)
one(step(14).pickers, /event=cancel$/)
noReq(14, /op=code-config/, 'agent C-g cancel hit service')
status(14, /status: Code: Fix parser  ses_main  busy  agent=planner  model=-/)

// 15-18: model chooser cancel via Escape and C-g.
req(15, /op=code-config .*fields="action":"list","kind":"providers","session":"ses_main","view":"view-1"$/)
one(step(15).pickers, /code_picker kind=code-model-picker stage=provider selection=0 count=2 selection_id=openai current_agent=planner current_model= current_provider= current_variant= event=open/)
one(step(16).results, /kind=code-model-picker action=cancel ok=1 result=cancel no_mutation=1/)
one(step(16).pickers, /event=cancel$/)
noReq(16, /op=code-config/, 'model Escape cancel hit service')
req(17, /op=code-config .*"action":"list","kind":"providers"/)
one(step(18).results, /kind=code-model-picker action=cancel ok=1 result=cancel no_mutation=1/)
one(step(18).pickers, /event=cancel$/)
noReq(18, /op=code-config/, 'model C-g cancel hit service')

// 19-24: provider -> model -> variant picker selection/submit.
one(step(20).pickers, /code-model-picker stage=provider selection=1 count=2 selection_id=anthropic .*event=edit/)
noReq(20, /op=code-config/, 'provider move hit service')
one(step(21).pickers, /code-model-picker stage=model selection=0 count=1 selection_id=claude-sonnet-4 current_agent=planner .*event=edit/)
req(21, /op=code-config .*fields="action":"list","kind":"models","provider":"anthropic","session":"ses_main","view":"view-1"$/, 'provider enter loads models')
one(step(22).pickers, /code-model-picker stage=variant selection=0 count=2 selection_id=low .*event=edit/)
noReq(22, /op=code-config/, 'model enter hit service')
one(step(23).pickers, /code-model-picker stage=variant selection=1 count=2 selection_id=high .*event=edit/)
noReq(23, /op=code-config/, 'variant move hit service')
req(24, /op=code-config .*fields="action":"model","model":"claude-sonnet-4","provider":"anthropic","variant":"high","session":"ses_main"$/)
one(step(24).configs, /host_code_config action=model provider=anthropic model=claude-sonnet-4 variant=high session=ses_main source=prompt mode=code ok=1/)
one(step(24).results, /kind=code-model-picker action=submit provider=anthropic model=claude-sonnet-4 variant=high ok=1 response_ok=1/)
status(24, /status: Code: Fix parser  ses_main  busy  agent=planner  model=anthropic\/claude-sonnet-4  variant=high/)
one(step(24).externals, /view=view-1 session=ses_main .*agent=planner model=claude-sonnet-4 provider=anthropic variant=high/)
one(step(24).sessions, /id=ses_main .*agent=planner model=claude-sonnet-4 provider=anthropic variant=high$/)

// 25: per-buffer selections do not leak into new session creation; the new
// Code buffer uses option defaults (none configured in this headless host, so
// exactly agent planner and no model fields) and starts at mid thinking.
req(25, /op=code-session .*fields="action":"create","title":"Remembered","agent":"planner"$/)
req(25, /op=code-config .*fields="action":"thinking","session":"ses_created_[0-9]+","mode":"mid"$/, 'new thinking default')
status(25, /status: Code: Remembered  ses_created_[0-9]+  idle  agent=planner  model=-/)
one(step(25).sessions, /title="Remembered" agent=planner$/)
one(step(25).externals, /session=ses_created_[0-9]+ .*agent=planner$/)

// 26-28: subagent lane is blocked for p/b with no request and no mutation.
none(step(27).reqs, /op=code-config/, 'subagent p sent code-config')
none(step(28).reqs, /op=code-config/, 'subagent b sent code-config')
one(step(27).configs, /host_code_config action=agent session=ses_sub source=key mode=code ok=0 response_ok=0 code=subagent_lane reason=subagent_lane no_mutation=1/)
one(step(28).configs, /host_code_config action=agent session=ses_sub source=key mode=code ok=0 response_ok=0 code=subagent_lane reason=subagent_lane no_mutation=1/)
status(27, /status: Task: scan tests \(explore agent\)  ses_sub  done  agent=explore  model=-/)

// 29-33: status probe, explicit view target, toggle command, model switch.
req(30, /op=code-config .*fields="action":"status","session":"ses_main","view":"view-1"$/)
one(step(30).configs, /host_code_config action=status session=ses_main view=view-1 source=script mode=code ok=1 response_ok=1 .*agent=planner model=claude-sonnet-4 provider=anthropic variant=high/)
req(31, /op=code-config .*fields="action":"agent","session":"ses_main","agent":"build"$/)
one(step(31).configs, /host_code_config action=agent agent=build session=ses_main source=script mode=code ok=1/)
status(31, /status: Code: Fix parser  ses_main  busy  agent=build  model=anthropic\/claude-sonnet-4  variant=high/)
req(32, /op=code-config .*fields="action":"agent","session":"ses_main","agent":"planner"$/)
one(step(32).commands, /host_command kind=execute command="toggle code agent" .*ok=1 result=ok/)
one(step(32).configs, /host_code_config action=agent agent=planner session=ses_main source=direct mode=code ok=1/)
req(33, /op=code-config .*fields="action":"model","model":"gpt-5","provider":"openai","variant":"high","session":"ses_main"$/)
one(step(33).configs, /host_code_config action=model provider=openai model=gpt-5 variant=high session=ses_main source=script mode=code ok=1/)
status(33, /status: Code: Fix parser  ses_main  busy  agent=planner  model=openai\/gpt-5  variant=high/)

// 34-36: structured errors, sanitized yell/status, no_mutation, state kept.
req(34, /op=code-config .*"variant":"bogus"/)
one(step(34).configs, /host_code_config action=model provider=openai model=gpt-5 variant=bogus session=ses_main source=script mode=code ok=0 response_ok=0 code=variant_unsupported no_mutation=1/)
status(34, /host_status text="variant_unsupported: model gpt-5 has no variant bogus"/)
req(35, /op=code-config .*"model":"nope"/)
one(step(35).configs, /host_code_config action=model provider=openai model=nope variant= session=ses_main source=script mode=code ok=0 response_ok=0 code=model_not_found no_mutation=1/)
status(35, /host_status text="model_not_found: unknown opencode model: nope"/)
req(36, /op=code-config .*"agent":"bogus"/)
one(step(36).configs, /host_code_config action=agent agent=bogus session=ses_main source=script mode=code ok=0 response_ok=0 code=agent_not_found no_mutation=1/)
status(36, /host_status text="agent_not_found: opencode agent not found: bogus"/)

// 37-39: script catalog probes.
req(37, /op=code-config .*fields="action":"list","kind":"agents","session":"ses_main","view":"view-1"$/)
one(step(37).configs, /host_code_config action=list kind=agents session=ses_main view=view-1 source=script mode=code ok=1 response_ok=1 adapter=fake-opencode adapter_id=default agents=4 models=0/)
req(38, /op=code-config .*fields="action":"list","kind":"models","session":"ses_main","view":"view-1"$/)
one(step(38).configs, /host_code_config action=list kind=models session=ses_main view=view-1 source=script mode=code ok=1 response_ok=1 adapter=fake-opencode adapter_id=default agents=0 models=2/)
req(39, /op=code-config .*fields="action":"list","session":"ses_main","view":"view-1"$/)
one(step(39).configs, /host_code_config action=list kind=all session=ses_main view=view-1 source=script mode=code ok=1 response_ok=1 adapter=fake-opencode adapter_id=default agents=4 models=2/)

// 40-41: C-h k describes b on Code surface; prior selection/episode intact.
one(step(40).prompts, /host_prompt active=1 kind=describe-key .*event=open/)
one(step(41).describes, /^info describe_key key="b" command="set agent build" .*context="service" mode=code found=1/)
status(41, /host_status text="Help: Describe Key  b -> set agent build" theme=/)

// Final state integrity: no isolation/subagent changes; error steps didn't
// mutate the focused session; new session from step 2 stayed planner/no model.
const allReqs = Object.values(steps).flatMap(s => s.reqs)
none(allReqs, /"session":"ses_sub"/, 'any code-config targeted ses_sub')
none(allReqs, /op=code-config .*fields="action":"(agent|model)".*"session":"ses_created_/, 'any code-config agent/model targeted default new session')
const lastExternals = []
for (const st of Object.values(steps))
  for (const l of st.externals) lastExternals.push(l)
const finalView = {}
for (const l of lastExternals) {
  const m = l.match(/view=(\S+)/)
  if (m) finalView[m[1]] = l
}
one(Object.values(finalView), /view=view-1 session=ses_main .*agent=planner model=gpt-5 provider=openai variant=high/)
one(Object.values(finalView), /view=view-2 session=ses_sub .*agent=explore$/)
one(Object.values(finalView), /view=view-3 session=ses_created_1 .*agent=planner$/)
const lastSessions = Object.values(steps).flatMap(s => s.sessions).slice(-8)
one(lastSessions, /id=ses_main .*agent=planner model=gpt-5 provider=openai variant=high$/)
one(lastSessions, /id=ses_sub .*agent=explore$/)
one(lastSessions, /id=ses_created_1 .*agent=planner$/)
console.log('  code-config/keys/pickers/status/errors/isolation/describe-key assertions PASS')
NODE

# ---- Prompt model-label click opens picker; prompt preserved; code-new draft model ----
cat >"$CC_DIR/model-click.txt" <<'EOF'
focus ses_main
key Enter
text keep model prompt
cursor-probe 672 370
pointer-enter 300 370
cursor-probe 300 370
pointer-enter 672 370
cursor-probe 672 370
click-at 672 370
key Escape
click-at 672 370
key Down
key Enter
key Enter
key Down
key Enter
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$CC_SOCK" --token-file "$CC_TOKEN" --role edit \
  --exit-after-ready --script "$CC_DIR/model-click.txt" \
  --ppm "$CC_DIR/model-click.ppm" --width 800 --height 400 \
  >"$CC_DIR/model-click.out" 2>"$CC_DIR/model-click.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 103 model-click host exited $rc" >&2
  cat "$CC_DIR/model-click.out" "$CC_DIR/model-click.err" >&2 || true
  exit 1
fi
if grep -q 'script_step .*response_ok=0' "$CC_DIR/model-click.out"; then
  echo "test: 103 model-click rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$CC_DIR/model-click.out" >&2 || true
  exit 1
fi
node - "$CC_DIR/model-click.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], ptr: [], reqs: [], results: [],
           pickers: [], configs: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info code_picker ')) pending.pickers.push(line)
  else if (line.startsWith('info host_code_config ')) pending.configs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(msg) { console.error('test: 103 model-click ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
one(step(4).cursors, /^info host_cursor kind=pointer .* source=probe /, 'model-label pointer cursor')
one(step(6).cursors, /^info host_cursor kind=default .* source=probe /, 'header non-model default cursor')
one(step(8).cursors, /^info host_cursor kind=pointer .* source=probe /, 'model-label hover pointer cursor')
one(step(9).ptr, /^info prompt_pointer kind=code-prompt action=activate source=pointer row=0 index=-1 count=0 reason=model$/, 'model label click activate')
one(step(9).reqs, /op=code-config .*fields="action":"list","kind":"providers","session":"ses_main","view":"view-1"$/, 'model picker list request')
one(step(9).pickers, /code-model-picker stage=provider .*current_model=gpt-5 current_provider=openai current_variant=high event=open/, 'model picker current model marked')
one(step(10).results, /kind=code-model-picker action=cancel ok=1 result=cancel no_mutation=1/, 'model picker Escape cancel')
one(step(10).prompts, /host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="keep model prompt" event=open/, 'prompt restored after picker cancel')
one(step(12).pickers, /code-model-picker stage=provider selection=1 count=2 selection_id=anthropic/, 'provider move to anthropic')
one(step(13).reqs, /op=code-config .*fields="action":"list","kind":"models","provider":"anthropic","session":"ses_main","view":"view-1"$/, 'model picker provider load request')
one(step(13).pickers, /code-model-picker stage=model selection=0 count=1 selection_id=claude-sonnet-4/, 'model select claude')
one(step(15).pickers, /code-model-picker stage=variant selection=1 .*selection_id=high/, 'variant move high')
one(step(16).reqs, /op=code-config .*fields="action":"model","model":"claude-sonnet-4","provider":"anthropic","variant":"high","session":"ses_main"$/, 'model picker submit request')
one(step(16).results, /kind=code-model-picker action=submit provider=anthropic model=claude-sonnet-4 variant=high ok=1 response_ok=1/, 'model picker submit result')
one(step(16).prompts, /host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="keep model prompt" event=open/, 'prompt restored after model submit')
one(step(17).prompts, /kind=code-prompt .*event=cancel$/, 'restored prompt Escape cancels')
console.log('  Code prompt model-label pointer/click/restore assertions PASS')
NODE

cat >"$CC_DIR/model-new.txt" <<'EOF'
focus ses_main
key n
text new model draft
cursor-probe 672 50
pointer-enter 300 50
cursor-probe 300 50
pointer-enter 672 50
cursor-probe 672 50
click-at 672 50
key Down
key Enter
key Enter
key Down
key Enter
key Enter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$CC_SOCK" --token-file "$CC_TOKEN" --role edit \
  --exit-after-ready --script "$CC_DIR/model-new.txt" \
  --ppm "$CC_DIR/model-new.ppm" --width 800 --height 400 \
  >"$CC_DIR/model-new.out" 2>"$CC_DIR/model-new.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 103 model-new host exited $rc" >&2
  cat "$CC_DIR/model-new.out" "$CC_DIR/model-new.err" >&2 || true
  exit 1
fi
if grep -q 'script_step .*response_ok=0' "$CC_DIR/model-new.out"; then
  echo "test: 103 model-new rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$CC_DIR/model-new.out" >&2 || true
  exit 1
fi
node - "$CC_DIR/model-new.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], ptr: [], reqs: [], results: [],
           pickers: [], codeNew: [], metas: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info code_picker ')) pending.pickers.push(line)
  else if (line.startsWith('info code_new ')) pending.codeNew.push(line)
  else if (line.startsWith('info code_new_prompt_meta ')) pending.metas.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(msg) { console.error('test: 103 model-new ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
one(step(4).cursors, /^info host_cursor kind=pointer .* source=probe /, 'code-new model pointer')
one(step(6).cursors, /^info host_cursor kind=default .* source=probe /, 'code-new non-model default')
one(step(8).cursors, /^info host_cursor kind=pointer .* source=probe /, 'code-new model hover pointer')
one(step(9).ptr, /^info prompt_pointer kind=code-new action=activate source=pointer row=0 index=-1 count=0 reason=model$/, 'code-new model click activate')
one(step(9).codeNew, /^info code_new action=model-picker source=pointer view=view-[0-9]+$/, 'code-new model picker open')
one(step(9).reqs, /op=code-config .*fields="action":"list","kind":"providers","session":"ses_main","view":"view-1"$/, 'code-new model catalog request')
one(step(9).pickers, /code-model-picker stage=provider selection=0 count=2 selection_id=openai/, 'code-new model provider open')
one(step(11).reqs, /op=code-config .*fields="action":"list","kind":"models","provider":"anthropic","session":"ses_main","view":"view-1"$/, 'code-new model provider load request')
one(step(14).reqs, /op=builtin .*fields="action":"update","surface":"code-new","view":"view-[0-9]+","provider":"anthropic","model":"claude-sonnet-4","variant":"high"$/, 'code-new draft model update request')
one(step(14).codeNew, /^info code_new action=model ok=1 view=view-[0-9]+ provider=anthropic model=claude-sonnet-4 variant=high source=prompt$/, 'code-new draft model update log')
one(step(14).results, /kind=code-model-picker action=submit provider=anthropic model=claude-sonnet-4 variant=high ok=1 response_ok=1/, 'code-new model submit result')
one(step(14).prompts, /host_prompt active=1 kind=code-new .*text="new model draft" event=open/, 'code-new draft restored after model submit')
one(step(14).metas, /^info code_new_prompt_meta model="anthropic\/claude-sonnet-4:high" enter=1 source=render$/, 'code-new prompt meta shows selected model')
one(step(15).reqs, /op=code-session .*fields="action":"create","title":"new model draft","agent":"planner","model":"claude-sonnet-4","provider":"anthropic","variant":"high"$/, 'code-new create carries draft model')
one(step(15).results, /kind=code-new action=submit mounts=0 ok=1 response_ok=1 code= no_mutation=0/, 'code-new submit result')
console.log('  New Code Session draft model pointer/click/submit assertions PASS')
NODE

echo "test: PASS 103 code agent/model config, keys, pickers, status, isolation under Weston"
