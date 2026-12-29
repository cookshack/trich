#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 249. Code option defaults isolate per-buffer changes: agent/model/thinking
#      selections in an existing Code buffer stay on that buffer, while new
#      Code buffers use code.provider.agent / code.model.agent /
#      code.variant.agent / code.agent / code.thinking effective defaults.
#      Global default changes save through the model/agent picker commands and
#      Options overlay, update live defaults, and persist via option_changes.
CD_DIR="$TMP/code-defaults"
CD_RUNTIME="$CD_DIR/runtime"
CD_WORK="$CD_DIR/work"
CD_SOCK="$CD_RUNTIME/context.sock"
CD_TOKEN="$CD_RUNTIME/token"
CD_STEPS="$CD_DIR/steps"
CD_CFG="$CD_DIR/profile-config.json"
CD_BRIDGE="$CD_DIR/bridge.json"
mkdir -p "$CD_RUNTIME" "$CD_WORK" "$CD_STEPS"
chmod 700 "$CD_RUNTIME"
printf 'package parser\n' >"$CD_WORK/parser.go"

"$GO_WRAPPER" --service socket --runtime-dir "$CD_RUNTIME" --work "$CD_WORK" \
  --context-id ctx-code-defaults --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CD_DIR/svc.out" 2>"$CD_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CD_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 249 service exited early" >&2
    cat "$CD_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CD_SOCK" ] || {
  echo "test: 249 context socket did not appear" >&2
  cat "$CD_DIR/svc.err" >&2 || true
  exit 1
}
CD_TOKEN_VALUE=$(cat "$CD_TOKEN")

cat >"$CD_CFG" <<JSON
{"schema":"trich-init/v1","profile":"Main","options":{"code.agent":"build","code.provider.agent":"anthropic","code.model.agent":"claude-sonnet-4","code.variant.agent":"low","code.thinking":"zen","core.theme.mode":"dark"},"option_meta":{"code.agent":{"type":"str","default":"planner","source":"global","shadowed":false,"sensitive":false,"layers":{"global":"build"}},"code.provider.agent":{"type":"str","default":"ollama","source":"global","shadowed":false,"sensitive":false,"layers":{"global":"anthropic"}},"code.model.agent":{"type":"str","default":"deepseek-v4.1-flash:1214","source":"global","shadowed":false,"sensitive":false,"layers":{"global":"claude-sonnet-4"}},"code.variant.agent":{"type":"str","default":"","source":"global","shadowed":false,"sensitive":false,"layers":{"global":"low"}},"code.thinking":{"type":"str","enum":["mid","full","zen"],"default":"mid","source":"global","shadowed":false,"sensitive":false,"layers":{"global":"zen"}},"core.theme.mode":{"type":"str","enum":["dark","light"],"dynamic":true,"source":"global","shadowed":false,"sensitive":false,"layers":{"global":"dark"}}},"commands":[],"bindings":[],"places":[],"roots":["$CD_WORK"],"warnings":[]}
JSON
chmod 600 "$CD_CFG"

cat >"$CD_DIR/script.txt" <<'SCRIPT'
focus ses_main
code-new With Opts
focus ses_main
key t
key p
code-config model openai gpt-5 high
code-new After Buf Change
focus ses_main
code-config status
command run set global code model
key Home
key Enter
key Enter
key End
key Enter
command run set global code agent
key Down
key Enter
command run toggle global code thinking
command run options global
options select code.thinking
key Enter
options select code.model.agent
key Enter
key Escape
key Escape
code-new After Global Save
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$CD_SOCK" --token-file "$CD_TOKEN" --role edit \
  --work "$CD_WORK" --profile-config "$CD_CFG" --exit-after-ready \
  --script "$CD_DIR/script.txt" --ppm-step-dir "$CD_STEPS" \
  --ppm "$CD_DIR/run.ppm" --width 800 --height 400 \
  --window-state-file "$CD_BRIDGE" \
  >"$CD_DIR/run.out" 2>"$CD_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 249 host rc=$rc" >&2
  cat "$CD_DIR/run.out" "$CD_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$CD_DIR/run.out"; then
  echo "test: 249 script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CD_DIR/run.out" >&2 || true
  exit 1
fi
if grep -Fq "$CD_TOKEN_VALUE" "$CD_DIR/run.out" "$CD_DIR/run.err" \
    "$CD_DIR/svc.out" "$CD_DIR/svc.err"; then
  echo "test: 249 capability token leaked" >&2
  exit 1
fi

node - "$CD_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { reqs: [], results: [], pickers: [], configs: [], defaults: [],
           statuses: [], options: [], pickerOpen: [] }
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info code_picker ')) pending.pickers.push(line)
  else if (line.startsWith('info host_code_config ')) pending.configs.push(line)
  else if (line.startsWith('info host_code_default ')) pending.defaults.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info options_') || line.startsWith('info host_prompt '))
    pending.options.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(msg) { console.error('test: 249 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const count = Object.keys(steps).length
if (count !== 27) fail('expected 27 script steps, got ' + count)

// 2: new Code buffer uses option defaults (build/anthropic/claude/high? low) and thinking zen.
one(step(2).reqs, /^info window_request .*op=code-session .*fields="action":"create","title":"With Opts","agent":"build","model":"claude-sonnet-4","provider":"anthropic","variant":"low"$/, 'create with options')
one(step(2).reqs, /^info window_request .*op=code-config .*fields="action":"thinking","session":"ses_created_[0-9]+","mode":"zen"$/, 'thinking zen default')
// 4-6: per-buffer changes only touch ses_main.
one(step(4).reqs, /op=code-config .*fields="action":"thinking","session":"ses_main","view":"view-1","mode":"mid"$/, 'cycle thinking ses_main')
one(step(5).reqs, /op=code-config .*fields="action":"agent","session":"ses_main","agent":"planner"$/, 'switch agent ses_main')
one(step(6).reqs, /op=code-config .*fields="action":"model","model":"gpt-5","provider":"openai","variant":"high","session":"ses_main"$/, 'switch model ses_main')
none(step(6).reqs, /"session":"ses_created_/, 'model switch hit new session')

// 7: another new Code buffer still uses option defaults, not ses_main picks.
one(step(7).reqs, /^info window_request .*op=code-session .*fields="action":"create","title":"After Buf Change","agent":"build","model":"claude-sonnet-4","provider":"anthropic","variant":"low"$/, 'create after buf change uses options')
one(step(7).reqs, /^info window_request .*op=code-config .*fields="action":"thinking","session":"ses_created_[0-9]+","mode":"zen"$/, 'thinking zen after buf change')
none(step(7).reqs, /"model":"gpt-5"|"agent":"planner"|"mode":"mid"/, 'new create leaked per-buffer selection')
// 9: focused ses_main retained its per-buffer values.
one(step(9).statuses, /status: Code: Fix parser  ses_main  .*agent=planner  model=openai\/gpt-5  variant=high/, 'ses_main per-buffer status')

// 10-15: set global code model picker saves provider/model/variant globally.
one(step(10).reqs, /op=code-config .*fields="action":"list","kind":"providers"$/, 'global model catalog')
one(step(10).pickers, /code-model-picker stage=provider .*event=open/, 'global model picker open')
one(step(12).reqs, /op=code-config .*fields="action":"list","kind":"models","provider":"openai"$/, 'global model lazy models')
one(step(15).results, /kind=code-model-picker action=submit provider=openai model=gpt-5 variant=high scope=global ok=1 response_ok=1 code=/, 'global model submit')
one(step(15).defaults, /host_code_default action=model scope=global provider=openai model=gpt-5 variant=high source=prompt ok=1/, 'global model default log')

// 16-18: set global code agent picker saves agent globally.
one(step(16).reqs, /op=code-config .*fields="action":"list","kind":"agents"$/, 'global agent catalog')
one(step(16).pickers, /code-agent-picker stage=agent .*event=open/, 'global agent picker open')
one(step(18).results, /kind=code-agent-picker action=submit agent=planner scope=global ok=1 response_ok=1 code=/, 'global agent submit')
one(step(18).defaults, /host_code_default action=agent scope=global agent=planner source=prompt ok=1/, 'global agent default log')

// 19: toggle global thinking cycles zen -> mid.
one(step(19).defaults, /host_code_default action=thinking scope=global mode=mid source=(command|direct) ok=1/, 'global thinking cycle')

// 20-26: Options overlay global scope edits code.thinking enum and Enter on
// code.model.agent opens the global model picker; Escape cancels without changing.
one(step(20).options, /options_scope ok=1 scope=global previous=profile active=1 source=command/, 'options global scope')
one(step(22).options, /options_toggle ok=1 action=toggle name="code.thinking" type=str changed=1/, 'thinking enum toggle global')
one(step(24).reqs, /op=code-config .*fields="action":"list","kind":"providers"$/, 'options model row opens global picker')
one(step(24).pickers, /code-model-picker stage=provider .*event=open/, 'options model global picker open')
one(step(25).results, /kind=code-model-picker action=cancel ok=1 result=cancel no_mutation=1/, 'options global picker cancel')
one(step(26).options, /options_close action=close/, 'options closed after picker cancel')

// 27: new Code buffer now uses the saved global defaults.
one(step(27).reqs, /^info window_request .*op=code-session .*fields="action":"create","title":"After Global Save","agent":"planner","model":"gpt-5","provider":"openai","variant":"high"$/, 'create after global save')
one(step(27).reqs, /^info window_request .*op=code-config .*fields="action":"thinking","session":"ses_created_[0-9]+","mode":"full"$/, 'thinking full from options toggle')
console.log('  Code option defaults isolation/global-save assertions PASS')
NODE

if [ ! -f "$CD_BRIDGE" ] || [ "$(stat -c %a "$CD_BRIDGE")" != 600 ]; then
  echo "test: 249 bridge missing/mode" >&2
  exit 1
fi
node - "$CD_BRIDGE" <<'NODE'
const fs = require('fs')
const doc = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const changes = doc.option_changes || {}
const want = {
  'code.agent': { scope: 'global', value: 'planner' },
  'code.model.agent': { scope: 'global', value: 'gpt-5' },
  'code.provider.agent': { scope: 'global', value: 'openai' },
  'code.thinking': { scope: 'global', value: 'full' },
  'code.variant.agent': { scope: 'global', value: 'high' },
}
for (const k of Object.keys(want)) {
  if (JSON.stringify(changes[k]) !== JSON.stringify(want[k])) {
    console.error('test: 249 option_changes[' + k + ']=' +
                  JSON.stringify(changes[k]) + ' want ' + JSON.stringify(want[k]))
    process.exit(1)
  }
}
for (const k of Object.keys(changes))
  if (!Object.hasOwn(want, k)) {
    console.error('test: 249 unexpected option_changes key ' + k)
    process.exit(1)
  }
console.log('  Code option defaults bridge persistence PASS')
NODE

echo "test: PASS 249 Code option defaults isolation and global option changes"
