#!/bin/sh
# weight: 1700
set -eu

. "$(dirname "$0")/lib.sh"

# 261. Buffer-owned Code prompts stay open per buffer when switching away:
# switching to built-in buffers (Buffers, Code Sessions, Code Overview) or
# another editable buffer parks the active prompt and returning to its Code
# buffer restores it with the same kind/text/cursor without pressing Enter.
# Two Code buffers keep independent prompts; explicit Escape cancels and does
# not resurrect a parked prompt.
D="$TMP/code-prompt-switch"
RUNTIME_SW="$D/runtime"
WORK="$D/work"
SOCK="$RUNTIME_SW/context.sock"
TOKEN="$RUNTIME_SW/token"
mkdir -p "$RUNTIME_SW" "$WORK"
chmod 700 "$RUNTIME_SW"
printf 'one\ntwo\nthree\n' >"$WORK/a.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME_SW" \
  --work "$WORK" --context-id ctx-host-code-prompt-switch --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m6-row.events.jsonl" \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 261 service exited early" >&2
    cat "$D/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || {
  echo "test: 261 service socket did not appear" >&2
  cat "$D/svc.err" >&2 || true
  exit 1
}

run_host() {
  name=$1
  script=$2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$SOCK" --token-file "$TOKEN" --role edit --work "$WORK" \
    --no-syntax --exit-after-ready --script "$script" \
    --width 800 --height 400 >"$D/$name.out" 2>"$D/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 261 host $name exited $rc" >&2
    cat "$D/$name.out" "$D/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D/$name.err" || {
    echo "test: 261 host $name missing ready stage" >&2
    cat "$D/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D/$name.out"; then
    echo "test: 261 host $name rejected a script action" >&2
    grep -E 'script_step .*response_ok=0|service_response' "$D/$name.out" | tail -30 >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D/$name.out"; then
    echo "test: 261 host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$D/$name.out" | tail -20 >&2 || true
    exit 1
  fi
}

# ---- 1. Built-in switches park and restore the Code prompt ----------------
cat >"$D/switch.txt" <<'EOS'
focus ses_main
key Enter
text draft-A
key Left
key Left
key Left
buffers open
focus ses_main
text !
code-sessions open
focus ses_main
text ?
command run code overview
focus ses_main
key Right
text 1
key Escape
EOS
run_host switch "$D/switch.txt"
node - "$D/switch.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [], panels: [], reqs: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [], panels: [], reqs: [] }
    }
  }
}
function fail(m) { console.error('test: 261 switch ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// Step 2 Enter opens prompt; step 3 text edit; steps 4-6 Left cursor 4.
one(step(2).prompts, /kind=code-prompt .*event=open$/, 'initial code prompt open')
one(step(3).prompts, /kind=code-prompt .*text="draft-A" event=edit$/, 'initial prompt edit')
one(step(6).prompts, /kind=code-prompt .*text="draft-A" event=edit$/, 'cursor moved to 4')
// Step 7 buffers open parks prompt silently.
one(step(7).parks, /kind=code-prompt owner=view-1 .*cursor=4 len=7 reason=switch parked=1/, 'buffers open parks prompt')
none(step(7).prompts, /event=cancel/, 'buffers open did not cancel prompt')
// Step 8 returns to Code buffer; prompt is already open/restored.
one(step(8).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=4 len=7 reason=focus source=parked/, 'buffers return restores prompt')
one(step(8).panels, /kind=code-prompt .*cursor=4 /, 'restored panel cursor 4')
none(step(8).prompts, /event=open$/, 'restore did not emit a fresh open event')
one(step(9).prompts, /kind=code-prompt .*text="draf!t-A" .*event=edit$/, 'typing continues in restored prompt')
// Step 10 Code Sessions parks; step 11 restores; step 12 edits.
one(step(10).parks, /kind=code-prompt owner=view-1 .*cursor=5 len=8 reason=switch parked=1/, 'code-sessions parks prompt')
none(step(10).prompts, /event=cancel/, 'code-sessions did not cancel prompt')
one(step(11).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=5 len=8 reason=focus source=parked/, 'code-sessions return restores prompt')
one(step(12).prompts, /kind=code-prompt .*text="draf!\?t-A" .*event=edit$/, 'typing after code-sessions return')
// Step 13 Code Overview parks; step 14 restores; step 15 Right; step 16 1.
one(step(13).parks, /kind=code-prompt owner=view-1 .*cursor=6 len=9 reason=switch parked=1/, 'code overview parks prompt')
none(step(13).prompts, /event=cancel/, 'code overview did not cancel prompt')
one(step(14).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=6 len=9 reason=focus source=parked/, 'code overview return restores prompt')
one(step(16).prompts, /kind=code-prompt .*text="draf!\?t1-A" .*event=edit$/, 'cursor preserved after overview return')
// Step 17 explicit Escape cancels and clears the active prompt/panel.
one(step(17).prompts, /kind=code-prompt .*text="draf!\?t1-A" event=cancel$/, 'explicit Escape cancels')
none(step(17).panels, /kind=code-prompt /, 'panel gone after Escape')
console.log('  switch-away park/restore assertions PASS')
NODE

# ---- 2. Open-file switch keeps the attached prompt --------------------------
cat >"$D/file.txt" <<'EOS'
focus ses_main
command run code prompt
text keep-file-switch
open-file a.txt 1 1
text Z
command run history back
text !
EOS
run_host file "$D/file.txt"
node - "$D/file.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [], panels: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [], panels: [] }
    }
  }
}
function fail(m) { console.error('test: 261 file ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
one(step(3).prompts, /kind=code-prompt .*text="keep-file-switch" event=edit$/, 'file switch prompt edit')
if (!/active_kind=editable active_title="a\.txt"/.test(step(4).line)) fail('open-file switched to a.txt')
// Focus moving to a file buffer leaves the Code prompt attached to its owner
// view instead of parking/hiding it; returning needs no restore/reopen.
none(step(4).parks, /kind=code-prompt /, 'open-file focus did not park prompt')
none(step(4).prompts, /event=cancel/, 'open-file focus did not cancel prompt')
if (!/active_title="Code: Row actions"/.test(step(6).line)) fail('history back returned to Code')
none(step(6).restores, /source=parked/, 'history back did not restore a parked prompt')
none(step(6).prompts, /event=(open|cancel)$/, 'history back did not reopen/cancel prompt')
one(step(7).panels, /kind=code-prompt .*cursor=17 /, 'open-file return shows prompt panel')
one(step(7).prompts, /kind=code-prompt .*text="keep-file-switch!" event=edit$/, 'typing continued after file return')
console.log('  open-file return assertions PASS')
NODE

# ---- 3. Two Code buffers keep independent prompts ---------------------------
cat >"$D/two.txt" <<'EOS'
focus ses_main
command run code prompt
text alpha
focus ses_sub
command run code prompt
text beta
focus ses_main
text 1
focus ses_sub
text 2
key Escape
focus ses_main
key Escape
EOS
run_host two "$D/two.txt"
node - "$D/two.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [] }
    }
  }
}
function fail(m) { console.error('test: 261 two ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
one(step(2).prompts, /kind=code-prompt target=ses_main .*event=open$/, 'main prompt open')
one(step(3).prompts, /kind=code-prompt .*text="alpha" event=edit$/, 'main prompt edit')
// Focusing the other Code buffer leaves the main prompt attached to its
// owner (it is simply not visible in this single pane); opening the sub
// prompt parks it underneath and restores it on return.
none(step(4).parks, /kind=code-prompt /, 'focusing sub did not park main prompt')
one(step(5).parks, /kind=code-prompt owner=view-1 session=ses_main cursor=5 len=5 reason=(open_prompt|open_other)/, 'sub prompt open parked main prompt')
one(step(5).prompts, /kind=code-prompt target=ses_sub .*event=open$/, 'sub prompt open')
one(step(6).prompts, /kind=code-prompt .*text="beta" event=edit$/, 'sub prompt edit')
one(step(7).parks, /kind=code-prompt owner=view-2 session=ses_sub cursor=4 len=4 reason=focus_switch/, 'focusing main parked sub prompt')
one(step(7).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=5 len=5 reason=focus source=parked/, 'main prompt restored')
one(step(8).prompts, /kind=code-prompt .*text="alpha1" event=edit$/, 'main prompt edit preserved')
one(step(9).parks, /kind=code-prompt owner=view-1 session=ses_main cursor=6 len=6 reason=focus_switch/, 'focusing sub parked main prompt again')
one(step(9).restores, /kind=code-prompt owner=view-2 session=ses_sub cursor=4 len=4 reason=focus source=parked/, 'sub prompt restored')
one(step(10).prompts, /kind=code-prompt .*text="beta2" event=edit$/, 'sub prompt edit preserved')
console.log('  two-buffer independent prompt assertions PASS')
NODE

# ---- 3b. Cancelling a buffer switch with C-g restores the Code prompt ------
cat >"$D/cancel-switch.txt" <<'EOS'
focus ses_main
key Enter
text keep-across-switch
key C-x
key b
key C-g
text !
buffers open
key C-g
text ?
key Escape
EOS
run_host cancel-switch "$D/cancel-switch.txt"
node - "$D/cancel-switch.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [], panels: [], filters: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info buffers_filter ')) pending.filters.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [], panels: [], filters: [] }
    }
  }
}
function fail(m) { console.error('test: 261 cancel-switch ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
one(step(3).prompts, /kind=code-prompt .*text="keep-across-switch" event=edit$/, 'prompt edit before switch')
// C-x b opens Buffers switch prompt and parks Code prompt without cancel.
one(step(5).filters, /^info buffers_filter event=prompt active=1 .*source=key$/, 'C-x b switch prompt')
one(step(5).parks, /kind=code-prompt owner=view-1 session=ses_main cursor=18 len=18 reason=switch/, 'C-x b parks prompt')
none(step(5).prompts, /event=cancel/, 'C-x b did not cancel Code prompt')
// C-g cancels the switch and returns to Code with the same prompt restored.
one(step(6).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=18 len=18 reason=focus source=parked/, 'C-g cancel restores Code prompt')
none(step(6).prompts, /event=cancel/, 'C-g cancel did not cancel Code prompt')
one(step(7).prompts, /kind=code-prompt .*text="keep-across-switch!" event=edit$/, 'typing resumes after C-x b C-g')
// Buffers buffer open C-g also restores the parked Code prompt.
one(step(8).parks, /kind=code-prompt owner=view-1 .*cursor=19 len=19 reason=switch/, 'buffers open parks prompt')
none(step(8).prompts, /event=cancel/, 'buffers open did not cancel Code prompt')
one(step(9).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=19 len=19 reason=focus source=parked/, 'buffers C-g restores Code prompt')
one(step(10).prompts, /kind=code-prompt .*text="keep-across-switch!\?" event=edit$/, 'typing resumes after buffers C-g')
console.log('  cancelled switch C-g restore assertions PASS')
NODE

# ---- 5. Cancelling nested prompts/views restores the Code prompt -----------
cat >"$D/nested.txt" <<'EOS'
focus ses_main
key Enter
text base
key A-x
key Escape
text 1
key C-x C-f
key Escape
text 2
key C-x d
key Escape
text 3
key C-x l
key Escape
text 4
key C-h c
key Escape
text 5
key C-h k
key Escape
text 6
key C-h u
key Escape
text 7
key C-x 2
text 8
key C-g
EOS
run_host nested "$D/nested.txt"
node - "$D/nested.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [], reqs: [], results: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [], reqs: [], results: [] }
    }
  }
}
function fail(m) { console.error('test: 261 nested ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// A-x Execute: open parks, Escape cancels Execute and restores Code prompt.
one(step(4).parks, /kind=code-prompt owner=view-1 .*cursor=4 len=4 reason=open_prompt/, 'A-x execute parks Code prompt')
none(step(4).prompts, /kind=code-prompt .*event=cancel/, 'A-x execute did not cancel Code prompt')
one(step(4).prompts, /^info host_prompt active=1 kind=execute .*event=open$/, 'A-x execute open')
one(step(5).prompts, /^info host_prompt active=1 kind=execute .*event=cancel$/, 'A-x execute Escape cancel')
one(step(5).results, /^info host_prompt_result kind=execute action=cancel /, 'A-x execute cancel result')
one(step(5).restores, /kind=code-prompt owner=view-1 session=ses_main cursor=4 len=4 reason=cancel source=parked/, 'execute cancel restores Code prompt')
one(step(6).prompts, /kind=code-prompt .*text="base1" event=edit$/, 'typing after execute cancel')
// C-x C-f open-file prompt.
one(step(7).parks, /kind=code-prompt .*cursor=5 len=5 reason=open_prompt/, 'open-file prompt parks Code prompt')
one(step(7).prompts, /kind=open-file .*event=open$/, 'open-file prompt open')
one(step(8).prompts, /kind=open-file .*event=cancel$/, 'open-file prompt cancel')
one(step(8).restores, /kind=code-prompt .*cursor=5 len=5 reason=cancel source=parked/, 'open-file cancel restores Code prompt')
one(step(9).prompts, /kind=code-prompt .*text="base12" event=edit$/, 'typing after open-file cancel')
// C-x d open-dir prompt.
one(step(10).parks, /kind=code-prompt .*cursor=6 len=6 reason=open_prompt/, 'open-dir parks Code prompt')
one(step(10).prompts, /kind=open-dir .*event=open$/, 'open-dir prompt open')
one(step(11).prompts, /kind=open-dir .*event=cancel$/, 'open-dir prompt cancel')
one(step(11).restores, /kind=code-prompt .*cursor=6 len=6 reason=cancel source=parked/, 'open-dir cancel restores Code prompt')
one(step(12).prompts, /kind=code-prompt .*text="base123" event=edit$/, 'typing after open-dir cancel')
// C-x l session picker.
one(step(13).parks, /kind=code-prompt .*cursor=7 len=7 reason=open_prompt/, 'session picker parks Code prompt')
one(step(13).prompts, /kind=session-picker .*event=open$/, 'session picker open')
one(step(14).prompts, /kind=session-picker .*event=cancel$/, 'session picker cancel')
one(step(14).restores, /kind=code-prompt .*cursor=7 len=7 reason=cancel source=parked/, 'session picker cancel restores Code prompt')
one(step(15).prompts, /kind=code-prompt .*text="base1234" event=edit$/, 'typing after session picker cancel')
// C-h c describe command prompt.
one(step(16).parks, /kind=code-prompt .*cursor=8 len=8 reason=open_prompt/, 'describe-command parks Code prompt')
one(step(16).prompts, /kind=describe-command .*event=open$/, 'describe-command open')
one(step(17).prompts, /kind=describe-command .*event=cancel$/, 'describe-command cancel')
one(step(17).restores, /kind=code-prompt .*cursor=8 len=8 reason=cancel source=parked/, 'describe-command cancel restores Code prompt')
one(step(18).prompts, /kind=code-prompt .*text="base12345" event=edit$/, 'typing after describe-command cancel')
// C-h k describe key prompt.
one(step(19).parks, /kind=code-prompt .*cursor=9 len=9 reason=open_prompt/, 'describe-key parks Code prompt')
one(step(19).prompts, /kind=describe-key .*event=open$/, 'describe-key open')
one(step(20).prompts, /kind=describe-key .*event=cancel$/, 'describe-key cancel')
one(step(20).restores, /kind=code-prompt .*cursor=9 len=9 reason=cancel source=parked/, 'describe-key cancel restores Code prompt')
one(step(21).prompts, /kind=code-prompt .*text="base123456" event=edit$/, 'typing after describe-key cancel')
// C-h u man-query prompt.
one(step(22).parks, /kind=code-prompt .*cursor=10 len=10 reason=(switch|open_prompt)/, 'man query parks Code prompt')
one(step(22).prompts, /kind=man-query .*event=open$/, 'man query open')
one(step(23).prompts, /kind=man-query .*event=cancel$/, 'man query cancel')
one(step(23).restores, /kind=code-prompt .*cursor=10 len=10 reason=cancel source=parked/, 'man query cancel restores Code prompt')
one(step(24).prompts, /kind=code-prompt .*text="base1234567" event=edit$/, 'typing after man query cancel')
// C-x 2 split preserves the focused Code prompt.
one(step(25).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'C-x 2 split request')
none(step(25).prompts, /event=cancel/, 'C-x 2 split did not cancel Code prompt')
none(step(25).parks, /kind=code-prompt /, 'C-x 2 split did not park focused Code prompt')
one(step(26).prompts, /kind=code-prompt .*text="base12345678" event=edit$/, 'typing after C-x 2 split')
one(step(27).prompts, /kind=code-prompt .*event=cancel$/, 'final Escape cancels Code prompt')
console.log('  nested prompt cancel assertions PASS')
NODE

# ---- 5b. Returning from help/builtin views restores the Code prompt ---------
cat >"$D/views.txt" <<'EOS'
focus ses_main
key Enter
text views
key C-h b
key Escape
text 1
key C-h s
key q
text 2
key C-h a
key Escape
text 3
key Escape
EOS
run_host views "$D/views.txt"
node - "$D/views.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [] }
    }
  }
}
function fail(m) { console.error('test: 261 views ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// C-h b describe buffer -> Escape back restores Code prompt.
one(step(4).parks, /kind=code-prompt owner=view-1 .*cursor=5 len=5 reason=switch/, 'C-h b parks Code prompt')
none(step(4).prompts, /kind=code-prompt .*event=cancel/, 'C-h b did not cancel Code prompt')
if (!/active_kind=builtin/.test(step(4).line))
  fail('C-h b did not open describe buffer: ' + step(4).line)
one(step(5).restores, /kind=code-prompt owner=view-1 .*reason=focus source=parked/, 'describe Escape restores Code prompt')
none(step(5).prompts, /kind=code-prompt .*event=cancel/, 'describe Escape did not cancel Code prompt')
one(step(6).prompts, /kind=code-prompt .*text="views1" event=edit$/, 'typing after describe return')
// C-h s messages -> q closes and restores Code prompt.
one(step(7).parks, /kind=code-prompt .*cursor=6 len=6 reason=switch/, 'C-h s parks Code prompt')
none(step(7).prompts, /kind=code-prompt .*event=cancel/, 'C-h s did not cancel Code prompt')
one(step(8).restores, /kind=code-prompt owner=view-1 .*reason=focus source=parked/, 'messages close restores Code prompt')
none(step(8).prompts, /kind=code-prompt .*event=cancel/, 'messages close did not cancel Code prompt')
one(step(9).prompts, /kind=code-prompt .*text="views12" event=edit$/, 'typing after messages return')
// C-h a about -> Escape back restores Code prompt.
one(step(10).parks, /kind=code-prompt .*cursor=7 len=7 reason=switch/, 'C-h a parks Code prompt')
none(step(10).prompts, /kind=code-prompt .*event=cancel/, 'C-h a did not cancel Code prompt')
one(step(11).restores, /kind=code-prompt owner=view-1 .*reason=focus source=parked/, 'about close restores Code prompt')
one(step(12).prompts, /kind=code-prompt .*text="views123" event=edit$/, 'typing after about return')
console.log('  nested view return assertions PASS')
NODE

# ---- 4. Explicit cancel does not resurrect parked/new prompt ----------------
cat >"$D/cancel.txt" <<'EOS'
focus ses_main
command run code prompt
text cancel-me
key Escape
focus ses_sub
focus ses_main
EOS
run_host cancel "$D/cancel.txt"
node - "$D/cancel.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], restores: [], panels: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], restores: [], panels: [] }
    }
  }
}
function fail(m) { console.error('test: 261 cancel ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
if (!step(4).prompts.some(l => /kind=code-prompt .*text="cancel-me" event=cancel$/.test(l)))
  fail('explicit Escape did not cancel prompt')
 // After cancel, focusing another Code buffer and returning must not restore.
none(step(5).restores, /kind=code-prompt /, 'focus away after cancel')
none(step(5).prompts, /event=(open|cancel)/, 'focus away after cancel prompts')
none(step(6).restores, /source=parked/, 'return after cancel restored prompt')
none(step(6).prompts, /event=(open|cancel)/, 'return after cancel prompt activity')
none(step(6).panels, /kind=code-prompt /, 'return after cancel panel')
console.log('  explicit cancel no-resurrect assertions PASS')
NODE
echo "test: PASS 261 Code prompt per-buffer switch park/restore/independent/cancel"

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
