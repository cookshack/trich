#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 250. Options overlay string-option editing: Enter on a plain string option
#      opens a prefilled option-edit prompt (e edits the selected string row
#      too), Enter submits into the target layer/profile/global with bridge
#      persistence, Escape/C-g cancels without mutation, and sensitive string
#      options refuse editing/redaction-safe logging.
OS_DIR="$TMP/opt-strings"
OS_RUNTIME="$OS_DIR/runtime"
OS_WORK="$OS_DIR/work"
OS_SOCK="$OS_RUNTIME/context.sock"
OS_TOKEN="$OS_RUNTIME/token"
OS_CFG="$OS_DIR/profile-config.json"
OS_BRIDGE="$OS_DIR/bridge.json"
OS_STEPS="$OS_DIR/steps"
OS_SECRET="OPTION_STRING_SECRET_3f8a"
mkdir -p "$OS_RUNTIME" "$OS_WORK" "$OS_STEPS"
chmod 700 "$OS_RUNTIME"
printf 'alpha\n' >"$OS_WORK/a.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$OS_RUNTIME" --work "$OS_WORK" \
  --context-id ctx-host-option-strings --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$OS_DIR/svc.out" 2>"$OS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OS_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$OS_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$OS_SOCK" ] || { cat "$OS_DIR/svc.err" >&2; exit 1; }
OS_TOKEN_VALUE=$(cat "$OS_TOKEN")

cat >"$OS_CFG" <<JSON
{"schema":"trich-init/v1","profile":"Main","options":{"custom.label":"seed","custom.global":"seedg","auth.secret":"$OS_SECRET"},"option_meta":{"custom.label":{"type":"str","source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"seed"}},"custom.global":{"type":"str","source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"seedg"}},"auth.secret":{"type":"str","source":"profile","shadowed":false,"sensitive":true,"layers":{"profile":true}}},"commands":[],"bindings":[],"places":[],"roots":["$OS_WORK"],"warnings":[]}
JSON
chmod 600 "$OS_CFG"

cat >"$OS_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
command run options
options select custom.label
key Enter
key Escape
options select custom.label
key Enter
key C-u
keys C-a C-k
text edited
key Enter
options select custom.global
options scope global
key Enter
key C-u
keys C-a C-k
text gval
key Enter
options select auth.secret
key Enter
key e
options select custom.label
key e
key Escape
key Escape
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$OS_SOCK" --token-file "$OS_TOKEN" --role edit \
  --work "$OS_WORK" --profile-config "$OS_CFG" --exit-after-ready \
  --script "$OS_DIR/script.txt" --ppm-step-dir "$OS_STEPS" \
  --ppm "$OS_DIR/run.ppm" --width 800 --height 400 \
  --window-state-file "$OS_BRIDGE" \
  >"$OS_DIR/run.out" 2>"$OS_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 250 host rc=$rc" >&2
  cat "$OS_DIR/run.out" "$OS_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$OS_DIR/run.out"; then
  echo "test: 250 script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$OS_DIR/run.out" >&2 || true
  exit 1
fi
if grep -Fq "$OS_TOKEN_VALUE" "$OS_DIR/run.out" "$OS_DIR/run.err" \
    "$OS_DIR/svc.out" "$OS_DIR/svc.err"; then
  echo "test: 250 capability token leaked" >&2
  exit 1
fi
if grep -Fq "$OS_SECRET" "$OS_DIR/run.out" "$OS_DIR/run.err" \
    "$OS_DIR/svc.out" "$OS_DIR/svc.err"; then
  echo "test: 250 secret option value leaked in logs" >&2
  exit 1
fi

node - "$OS_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], promptResults: [], options: [], edits: [], sets: [],
           statuses: [], universal: [], shows: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.promptResults.push(line)
  else if (line.startsWith('info options_edit ')) pending.edits.push(line)
  else if (line.startsWith('info options_set ')) pending.sets.push(line)
  else if (line.startsWith('info host_universal ')) pending.universal.push(line)
  else if (line.startsWith('info pending_sequence ')) pending.shows.push(line)
  else if (line.startsWith('info options_') || line.startsWith('info host_status '))
    pending.options.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(msg) { console.error('test: 250 ' + msg); process.exit(1) }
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
if (count !== 25) fail('expected 25 script steps, got ' + count)

// 4-5: Enter on a plain string row opens prefilled edit prompt; Escape cancels.
one(step(4).edits, /options_edit action=open ok=1 name="custom.label" scope=profile value_len=4 source=key/, 'open edit log')
one(step(4).prompts, /host_prompt active=1 kind=option-edit target=custom.label session= text="seed" event=open/, 'edit prompt prefilled')
one(step(5).prompts, /host_prompt active=1 kind=option-edit .*event=cancel$/, 'edit prompt cancel')
none(step(5).sets, /custom\.label/, 'cancel mutated option')

// 6-11: C-u uses the Bred universal-argument prefix (never clears prompt
// text); C-a C-k clears Bred-style, then typed value submits into profile.
one(step(7).prompts, /host_prompt active=1 kind=option-edit target=custom.label .*text="seed" event=open/, 'reopen prefilled')
one(step(8).universal, /^info host_universal action=press arg=4 chain=1 source=key command="universal argument"$/, 'prompt C-u universal')
one(step(8).shows, /^info pending_sequence action=show seq="C-u" context=service reason=prefix$/, 'prompt C-u pending')
none(step(8).prompts, /event=(edit|cancel)/, 'prompt C-u did not clear/cancel')
one(step(9).prompts, /host_prompt active=1 kind=option-edit target=custom.label .*text="" event=edit$/, 'C-a C-k clears prefill')
one(step(10).prompts, /host_prompt active=1 kind=option-edit target=custom.label .*text="edited" event=edit$/, 'typed edited')
one(step(11).edits, /options_edit action=submit name="custom.label" scope=profile ok=1/, 'submit edit')
one(step(11).sets, /options_set ok=1 action=set name="custom.label" type=str scope=profile pending=1 effective_scope=profile .*source=options/, 'profile option set')
one(step(11).prompts, /host_prompt active=1 kind=option-edit .*event=submit/, 'prompt submit close')

// 12-18: target layer global and edit another string option; same C-u/clear.
one(step(13).options, /options_scope ok=1 scope=global previous=profile active=1 source=script/, 'global scope')
one(step(14).edits, /options_edit action=open ok=1 name="custom.global" scope=global value_len=5 source=key/, 'global edit open')
one(step(14).prompts, /host_prompt active=1 kind=option-edit target=custom.global .*text="seedg" event=open/, 'global prefilled')
one(step(15).universal, /^info host_universal action=press arg=4 chain=1 source=key command="universal argument"$/, 'global prompt C-u universal')
none(step(15).prompts, /event=(edit|cancel)/, 'global prompt C-u did not clear/cancel')
one(step(16).prompts, /host_prompt active=1 kind=option-edit target=custom.global .*text="" event=edit$/, 'global clear typed')
one(step(17).prompts, /host_prompt active=1 kind=option-edit target=custom.global .*text="gval" event=edit$/, 'global typed gval')
one(step(18).edits, /options_edit action=submit name="custom.global" scope=global ok=1/, 'global edit submit')
one(step(18).sets, /options_set ok=1 action=set name="custom.global" type=str scope=global pending=2 .*source=options/, 'global option set')

// 19-21: sensitive string option refuses activation/e edit without opening prompt.
none(step(20).prompts, /kind=option-edit/, 'sensitive option opened prompt')
one(step(20).edits, /options_edit action=open ok=0 name="auth.secret" type=str reason=sensitive no_mutation=1 source=key/, 'sensitive Enter refused')
one(step(21).edits, /options_edit action=open ok=0 name="auth.secret" type=str reason=sensitive no_mutation=1 source=key/, 'sensitive e refused')

// 22-25: e edits selected string row; Escape cancels without mutation; close.
one(step(23).edits, /options_edit action=open ok=1 name="custom.label" scope=global value_len=6 source=key/, 'e edit open')
one(step(23).prompts, /host_prompt active=1 kind=option-edit target=custom.label .*text="edited" event=open/, 'e edit prefilled')
one(step(24).prompts, /host_prompt active=1 kind=option-edit .*event=cancel$/, 'e edit cancel')
one(step(25).options, /options_close action=close/, 'options closed after picker cancel')
console.log('  option string edit prompt/sensitive assertions PASS')
NODE

node - "$OS_BRIDGE" "$OS_SECRET" <<'NODE'
const fs = require('fs')
const raw = fs.readFileSync(process.argv[2], 'utf8')
const doc = JSON.parse(raw)
if (doc.schema !== 'trich-window-state/v1') process.exit(1)
const changes = doc.option_changes || {}
const want = {
  'custom.label': { scope: 'profile', value: 'edited' },
  'custom.global': { scope: 'global', value: 'gval' },
}
for (const k of Object.keys(want)) {
  if (JSON.stringify(changes[k]) !== JSON.stringify(want[k])) {
    console.error('custom option_changes[' + k + ']=' +
                  JSON.stringify(changes[k]) + ' want ' + JSON.stringify(want[k]))
    process.exit(1)
  }
}
for (const k of Object.keys(changes))
  if (!Object.hasOwn(want, k)) {
    console.error('unexpected option_changes key ' + k)
    process.exit(1)
  }
if (raw.includes(process.argv[3])) {
  console.error('secret option value leaked in bridge')
  process.exit(1)
}
console.log('  option string edit bridge persistence PASS')
NODE

check_ppm_ink "$OS_STEPS/step-04.ppm" 800 400 100
if cmp -s "$OS_STEPS/step-03.ppm" "$OS_STEPS/step-04.ppm"; then
  echo "test: 250 option-edit prompt open PPM did not change" >&2
  exit 1
fi

echo "test: PASS 250 Options overlay string option editing"
