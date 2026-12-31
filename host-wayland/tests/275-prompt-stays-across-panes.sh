#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 275. Buffer-owned Code prompts stay attached to and drawn in their owner
# pane across C-o focus switches to another existing pane (regular Code
# Prompt/Steer and the built-in New Code Session draft). Focus changes never
# park, cancel, hide, or reload the prompt; typing in the other pane goes to
# that buffer; returning to the owner pane continues at the same cursor.
D="$TMP/prompt-stays-panes"
RUNTIME_ST="$D/runtime"
WORK="$D/work"
SOCK="$RUNTIME_ST/context.sock"
TOKEN="$RUNTIME_ST/token"
STEPS="$D/steps"
mkdir -p "$RUNTIME_ST" "$WORK" "$STEPS"
chmod 700 "$RUNTIME_ST"
printf 'one\ntwo\nthree\n' >"$WORK/a.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME_ST" \
  --work "$WORK" --context-id ctx-host-prompt-stays-panes --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m6-row.events.jsonl" \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 275 service exited early" >&2
    cat "$D/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || {
  echo "test: 275 service socket did not appear" >&2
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
    --ppm-step-dir "$STEPS/$name" --ppm "$D/$name.ppm" \
    --width 800 --height 400 >"$D/$name.out" 2>"$D/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 275 host $name exited $rc" >&2
    cat "$D/$name.out" "$D/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D/$name.err" || {
    echo "test: 275 host $name missing ready stage" >&2
    cat "$D/$name.out" "$D/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D/$name.out"; then
    echo "test: 275 host $name rejected a script action" >&2
    grep -E 'script_step .*response_ok=0|service_response' "$D/$name.out" | tail -30 >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D/$name.out"; then
    echo "test: 275 host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$D/$name.out" | tail -20 >&2 || true
    exit 1
  fi
}

# ---- 1. Regular Code prompt stays in its pane across C-o ----------------
cat >"$D/prompt.txt" <<'EOS'
focus ses_main
key Enter
text keep-prompt
key C-x 2
open-file a.txt 1 1
key C-o
text !
key C-o
text Z
key C-o
text ?
key Escape
EOS
run_host prompt "$D/prompt.txt"
node - "$D/prompt.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [], panels: [], splits: [], reqs: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_pane_next_or_split ')) pending.splits.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [], panels: [], splits: [], reqs: [] }
    }
  }
}
function fail(m) { console.error('test: 275 prompt ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// Step 2 Enter opens prompt; step 3 edits; step 4 splits; step 5 replaces the
// active split pane with a.txt while the Code prompt stays in the other pane.
one(step(2).prompts, /kind=code-prompt .*event=open$/, 'code prompt open')
one(step(3).prompts, /kind=code-prompt .*text="keep-prompt" event=edit$/, 'initial prompt edit')
one(step(4).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'C-x 2 split request')
none(step(5).parks, /kind=code-prompt /, 'open-file did not park prompt')
none(step(5).prompts, /event=cancel/, 'open-file did not cancel prompt')
if (!/active_kind=editable active_title="a\.txt"/.test(step(5).line))
  fail('open-file did not focus a.txt: ' + step(5).line)
// Step 6 C-o focuses the existing Code pane; prompt is still active/not parked.
one(step(6).splits, /branch=next panes_before=2 panes=2/, 'C-o focus existing Code pane')
none(step(6).parks, /kind=code-prompt /, 'C-o to Code pane did not park prompt')
none(step(6).restores, /source=parked/, 'C-o to Code pane did not restore parked prompt')
one(step(6).panels, /kind=code-prompt /, 'C-o focus shows focused prompt panel')
one(step(7).prompts, /kind=code-prompt .*text="keep-prompt!" event=edit$/, 'typing continues in prompt')
// Step 8 C-o focuses the existing a.txt pane; prompt stays drawn in Code
// pane while unfocused, and typing in a.txt does not touch it.
one(step(8).splits, /branch=next panes_before=2 panes=2/, 'C-o focus existing a.txt pane')
none(step(8).parks, /kind=code-prompt /, 'C-o away did not park prompt')
none(step(8).prompts, /event=(cancel|open)$/, 'C-o away did not cancel/reopen prompt')
one(step(8).panels, /kind=code-prompt /, 'prompt panel stays drawn in unfocused Code pane')
none(step(9).prompts, /text="keep-prompt!Z"/, 'typing in a.txt did not edit prompt')
if (!/active_title="a\.txt" .*point_offset=1 /.test(step(9).line))
  fail('typing edited a.txt: ' + step(9).line)
// Step 10 C-o returns to Code; no reload, same prompt continues.
one(step(10).splits, /branch=next panes_before=2 panes=2/, 'C-o back to Code pane')
none(step(10).parks, /kind=code-prompt /, 'C-o back did not park prompt')
none(step(10).restores, /source=parked/, 'C-o back did not restore parked prompt')
none(step(10).prompts, /event=(open|cancel)$/, 'C-o back did not reopen/cancel prompt')
one(step(10).panels, /kind=code-prompt /, 'C-o back shows focused prompt panel')
one(step(11).prompts, /kind=code-prompt .*text="keep-prompt!\?" event=edit$/, 'typing after C-o back continues prompt')
one(step(12).prompts, /kind=code-prompt .*text="keep-prompt!\?" event=cancel$/, 'Escape cancels prompt')
console.log('  regular Code prompt stays across existing panes assertions PASS')
NODE

# ---- 2. New Code Session builtin prompt stays across C-o to Code Overview --
cat >"$D/codenew.txt" <<'EOS'
focus ses_main
command run new code session
text draft-A
key C-o
command run code overview
key C-o
text !
key C-o
key C-o
text ?
EOS
run_host codenew "$D/codenew.txt"
node - "$D/codenew.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], parks: [], restores: [], panels: [], splits: [], reqs: [], codeNew: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_pane_next_or_split ')) pending.splits.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info code_new ')) pending.codeNew.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], parks: [], restores: [], panels: [], splits: [], reqs: [], codeNew: [] }
    }
  }
}
function fail(m) { console.error('test: 275 codenew ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// Step 2 opens New Code Session in a pane beside the existing Code pane; its
// draft prompt is open/rendered. Step 3 edits it. Step 4 C-o focuses that
// existing other pane (exact user repro): the prompt stays drawn in its own
// pane, no unload/park/cancel/reopen.
one(step(2).prompts, /kind=code-new .*text="" event=open$/, 'code-new prompt open')
one(step(2).codeNew, /action=open source=command view=view-[0-9]+ /, 'code-new draft opened')
one(step(2).panels, /kind=code-new .*source=render$/, 'code-new prompt panel rendered')
one(step(3).prompts, /kind=code-new .*text="draft-A" event=edit$/, 'code-new draft edit')
one(step(4).splits, /branch=next panes_before=2 panes=2/, 'C-o focus existing other pane')
none(step(4).parks, /kind=code-new|kind=code-prompt /, 'C-o away did not park code-new prompt')
none(step(4).restores, /source=parked/, 'C-o away did not restore anything')
none(step(4).prompts, /event=(open|cancel|submit)$/, 'C-o away did not reopen/cancel/submit prompt')
none(step(4).reqs, /op=close-buffer /, 'C-o away did not close code-new buffer')
one(step(4).panels, /kind=code-new .*source=render$/, 'code-new prompt panel stays drawn in unfocused pane')
// Step 5 replaces that other pane with the Code Overview builtin; step 6 C-o
// focuses code-new again and edits. No reload/open event; same host draft.
if (!/active_kind=builtin active_title="Code Overview"/.test(step(5).line))
  fail('code overview did not focus builtin pane: ' + step(5).line)
none(step(5).parks, /kind=code-new|kind=code-prompt /, 'code overview open did not park code-new prompt')
one(step(6).splits, /branch=next panes_before=2 panes=2/, 'C-o focus existing code-new pane')
none(step(6).parks, /kind=code-new|kind=code-prompt /, 'C-o to code-new did not park prompt')
none(step(6).restores, /source=parked/, 'C-o to code-new did not restore anything')
none(step(6).prompts, /event=(open|cancel|submit)$/, 'C-o to code-new did not reopen/cancel/submit prompt')
one(step(6).panels, /kind=code-new .*source=render$/, 'C-o to code-new renders focused prompt panel')
one(step(7).prompts, /kind=code-new .*text="draft-A!" event=edit$/, 'typing in focused code-new draft edits it')
// Step 8 C-o focuses the existing Code Overview pane: code-new prompt stays
// drawn and untouched while unfocused, no unload/load/park/cancel/close.
one(step(8).splits, /branch=next panes_before=2 panes=2/, 'C-o focus existing Code Overview pane')
if (!/active_kind=builtin active_title="Code Overview"/.test(step(8).line))
  fail('C-o did not focus Code Overview pane: ' + step(8).line)
none(step(8).parks, /kind=code-new|kind=code-prompt /, 'C-o away did not park code-new prompt')
none(step(8).restores, /source=parked/, 'C-o away did not restore anything')
none(step(8).prompts, /event=(open|cancel|submit)$/, 'C-o away did not reopen/cancel/submit prompt')
none(step(8).reqs, /op=close-buffer /, 'C-o away did not close code-new buffer')
one(step(8).panels, /kind=code-new .*source=render$/, 'code-new prompt panel stays drawn in unfocused pane')
// Step 9 C-o returns to New Code Session. No reload/open event: the same
// host draft text/cursor is still attached and editing continues.
one(step(9).splits, /branch=next panes_before=2 panes=2/, 'C-o back to New Code Session pane')
none(step(9).parks, /kind=code-new|kind=code-prompt /, 'C-o back did not park code-new prompt')
none(step(9).restores, /source=parked/, 'C-o back did not restore anything')
none(step(9).prompts, /event=(open|cancel|submit)$/, 'C-o back did not reopen/cancel/submit prompt')
none(step(9).reqs, /op=builtin .*"action":"(open|load)"/, 'C-o back did not reload code-new view')
one(step(9).panels, /kind=code-new .*source=render$/, 'C-o back renders focused code-new prompt panel')
one(step(10).prompts, /kind=code-new .*text="draft-A!\?" event=edit$/, 'typing after C-o back continues code-new draft')
const loads = lines.filter(l => /^info code_new action=(open|load) /.test(l))
if (loads.length !== 1) fail('code-new opened/loaded ' + loads.length + ' times, want 1: ' + JSON.stringify(loads))
console.log('  New Code Session prompt stays across existing Code Overview pane assertions PASS')
NODE

echo "test: PASS 275 Code prompt / New Code Session prompt stay drawn in owner pane across C-o existing panes"
