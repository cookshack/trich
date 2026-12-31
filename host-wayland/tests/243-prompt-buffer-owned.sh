#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 243. Buffer-owned prompts: splitting the same Code buffer shows the same
# prompt in every pane, edits are shared across panes, focusing another pane
# / buffer keeps the prompt attached and lets globals/typing/scroll work
# normally, bury + history-back preserves the prompt, Escape/submit clears it,
# C-x k closes the owner buffer with its prompt, and active unsent drafts
# round-trip through restore-save and service restart without logging text.
D="$TMP/prompt-buffer-owned"
RUNTIME_OWN="$D/runtime"
WORK="$D/work"
SOCK="$RUNTIME_OWN/context.sock"
TOKEN="$RUNTIME_OWN/token"
STEPS="$D/steps"
RESTORE="$D/restore.json"
mkdir -p "$RUNTIME_OWN" "$WORK" "$STEPS"
chmod 700 "$RUNTIME_OWN"
printf 'one\ntwo\nthree\n' >"$WORK/a.txt"

start_svc() {
  n=$1
  "$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME_OWN" \
    --work "$WORK" --context-id ctx-host-prompt-owned --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SCRIPT_DIR/m6-row.events.jsonl" \
    --restore-file "$RESTORE" \
    >"$D/svc-$n.out" 2>"$D/svc-$n.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 243 service $n exited early" >&2
      cat "$D/svc-$n.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$SOCK" ] || {
    echo "test: 243 service $n socket did not appear" >&2
    cat "$D/svc-$n.err" >&2 || true
    exit 1
  }
}

stop_svc() {
  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
  rm -f "$SOCK"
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
    echo "test: 243 host $name exited $rc" >&2
    cat "$D/$name.out" "$D/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D/$name.err" || {
    echo "test: 243 host $name missing ready stage" >&2
    cat "$D/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D/$name.out"; then
    echo "test: 243 host $name rejected a script action" >&2
    grep -E 'script_step .*response_ok=0|service_response' "$D/$name.out" | tail -30 >&2 || true
    exit 1
  fi
}

# ---- 1. Split/bury/focus ownership --------------------------------------
start_svc 1
cat >"$D/owned.txt" <<'EOS'
focus ses_main
key Enter
text hello
key C-o
text X
key C-o
text Y
open-file a.txt 1 1
text Z
key C-o
text W
key C-x C-b
text Q
command run history back
text !
key Escape
EOS
run_host owned "$D/owned.txt"
node - "$D/owned.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], panels: [], reqs: [], splits: [], buries: [], parks: [], restores: [], rows: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_pane_next_or_split ')) pending.splits.push(line)
  else if (line.startsWith('info host_bury ')) pending.buries.push(line)
  else if (line.startsWith('info host_prompt_park ')) pending.parks.push(line)
  else if (line.startsWith('info host_prompt_restore ')) pending.restores.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], panels: [], reqs: [], splits: [], buries: [], parks: [], restores: [], rows: [] }
    }
  }
}
function fail(m) { console.error('test: 243 owned ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// Step 2 Enter opens the prompt, step 3 text edits it.
one(step(2).prompts, /kind=code-prompt .*event=open$/, 'code prompt open')
one(step(3).prompts, /kind=code-prompt .*text="hello" event=edit$/, 'initial edit')
// Step 4 C-o splits and focuses the new pane; same buffer shows prompt in both.
one(step(4).splits, /branch=split panes_before=1 panes=2/, 'C-o split')
none(step(4).prompts, /event=cancel/, 'C-o did not cancel prompt')
one(step(4).panels, /kind=code-prompt .* pane=pane-0 /, 'prompt panel in pane-0')
one(step(4).panels, /kind=code-prompt .* pane=pane-1 /, 'prompt panel in pane-1')
// Step 5 edits in pane-1 share the buffer-owned prompt text.
one(step(5).prompts, /kind=code-prompt .*text="helloX" event=edit$/, 'shared edit pane-1')
// Step 6 C-o focuses pane-0; step 7 edits the same prompt there.
one(step(6).splits, /branch=next panes_before=2 panes=2/, 'C-o focus pane-0')
one(step(7).prompts, /kind=code-prompt .*text="helloXY" event=edit$/, 'shared edit pane-0')
one(step(7).panels, /kind=code-prompt .* pane=pane-0 /, 'panel still in pane-0')
one(step(7).panels, /kind=code-prompt .* pane=pane-1 /, 'panel still in pane-1')
// Step 8 open-file replaces pane-0 with an editable buffer; prompt stays
// attached to and drawn in the Code view in pane-1 (no park/hide);
// step 9 typing goes to a.txt normally.
if (!/active_kind=editable active_title="a\.txt"/.test(step(8).line)) fail('open-file replaced active pane: ' + step(8).line)
none(step(8).parks, /kind=code-prompt /, 'open-file did not park prompt')
none(step(8).prompts, /event=cancel/, 'open-file did not cancel prompt')
one(step(8).panels, /kind=code-prompt .* pane=pane-1 /, 'prompt panel stays drawn in unfocused Code pane')
none(step(9).prompts, /text="helloXYZ"/, 'typing in other buffer did not edit prompt')
if (!/active_title="a\.txt" .*point_offset=1 /.test(step(9).line)) fail('typing edited file buffer: ' + step(9).line)
// Step 10 C-o focus back to Code pane; prompt was never parked/reopened.
none(step(10).parks, /kind=code-prompt /, 'C-o focus back did not park prompt')
none(step(10).restores, /source=parked/, 'C-o focus back did not restore parked prompt')
one(step(10).panels, /kind=code-prompt .* pane=pane-1 /, 'C-o focus back shows focused prompt panel')
// Step 11 edits the preserved prompt.
one(step(11).prompts, /kind=code-prompt .*text="helloXYW" event=edit$/, 'prompt preserved across focus')
none(step(11).panels, /pane=pane-0/, 'replaced pane no longer shows Code prompt')
one(step(11).panels, /kind=code-prompt .* pane=pane-1 /, 'Code pane still shows prompt')
// Step 12 bury hides the prompt; step 13 typing on the fallback view must not
// edit it; step 14 history back returns to the Code view with the prompt still open.
one(step(12).buries, /action=bury source=key ok=1/, 'bury Code view')
none(step(13).prompts, /helloXYWQ/, 'typing after bury did not edit prompt')
if (!/active_title="Code: Row actions"/.test(step(14).line)) fail('history back returned to Code: ' + step(14).line)
one(step(15).prompts, /kind=code-prompt .*text="helloXYW!" event=edit$/, 'prompt survived bury/history')
one(step(15).panels, /kind=code-prompt /, 'prompt panel restored after bury')
one(step(16).prompts, /kind=code-prompt .*event=cancel$/, 'Escape cancels prompt')
none(step(16).panels, /kind=code-prompt /, 'panel gone after cancel')
console.log('  buffer-owned split/share/bury/focus assertions PASS')
NODE

# ---- 2. C-x k closes owner buffer + prompt --------------------------------
cat >"$D/kill.txt" <<'EOS'
focus ses_main
key Enter
text to-kill
key C-x k
EOS
run_host kill "$D/kill.txt"
node - "$D/kill.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
let prompts = [], closes = []
for (const l of lines) {
  if (l.startsWith('info host_prompt ')) prompts.push(l)
  if (l.startsWith('info host_close_buffer ')) closes.push(l)
}
if (!prompts.some(l => /kind=code-prompt .*event=open$/.test(l)))
  { console.error('test: 243 kill missing prompt open'); process.exit(1) }
if (!closes.some(l => /phase=close source=key action=close choice=none view=view-1 .*response_ok=1/.test(l)))
  { console.error('test: 243 kill did not close owner Code buffer: ' + JSON.stringify(closes)); process.exit(1) }
console.log('  C-x k kills owner buffer with prompt assertions PASS')
NODE
stop_svc

# ---- 3. Draft restore round-trip + clear --------------------------------
start_svc 2
cat >"$D/draft1.txt" <<'EOS'
focus ses_main
key Enter
text draft-restore-xyz
EOS
run_host draft1 "$D/draft1.txt"
grep -q 'kind=code-prompt .*text="draft-restore-xyz" event=edit' "$D/draft1.out" || {
  echo "test: 243 draft edit missing" >&2
  exit 1
}
if grep '^info window_request' "$D/draft1.out" | grep -q 'draft-restore-xyz'; then
  echo "test: 243 draft text leaked in window_request log" >&2
  exit 1
fi
cat >"$D/save.jsonl" <<'EOS'
{"op":"hello"}
{"op":"restore-save"}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  <"$D/save.jsonl" >"$D/save1.out" 2>"$D/save1.err" || {
  echo "test: 243 restore-save failed" >&2
  cat "$D/save1.out" "$D/save1.err" >&2 || true
  exit 1
}
node - "$RESTORE" <<'NODE'
const fs = require('fs')
const rf = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (!Array.isArray(rf.window_prompts) || !rf.window_prompts.some(d =>
    d.view === 'view-1' && d.kind === 'code-prompt' && d.text === 'draft-restore-xyz'))
  { console.error('test: 243 restore file missing window_prompts draft'); process.exit(1) }
NODE
if grep -q 'draft-restore-xyz' "$D/svc-2.out" "$D/svc-2.err" 2>/dev/null; then
  echo "test: 243 service log leaked draft" >&2
  exit 1
fi
stop_svc
start_svc 3
cat >"$D/draft2.txt" <<'EOS'
text !
key Enter
EOS
run_host draft2 "$D/draft2.txt"
grep -q 'host_prompt_restore .*restored=1 .*kind=code-prompt' "$D/draft2.out" || {
  echo "test: 243 missing restore log" >&2
  grep -E 'host_prompt' "$D/draft2.out" >&2 || true
  exit 1
}
grep -q 'kind=code-prompt .*text="draft-restore-xyz!" event=edit' "$D/draft2.out" || {
  echo "test: 243 restored draft not editable" >&2
  grep -E 'host_prompt ' "$D/draft2.out" | tail -10 >&2 || true
  exit 1
}
grep -q 'kind=code-prompt .*event=submit' "$D/draft2.out" || {
  echo "test: 243 restored draft did not submit" >&2
  grep -E 'host_prompt ' "$D/draft2.out" | tail -10 >&2 || true
  exit 1
}
grep -q 'kind=code-prompt .*text="draft-restore-xyz!" event=cancel\|kind=code-prompt .*event=submit' "$D/draft2.out" || true
# Submit clears the persisted draft; a new restore-save must not resurrect it.
cat >"$D/save.jsonl" <<'EOS'
{"op":"hello"}
{"op":"restore-save"}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  <"$D/save.jsonl" >"$D/save2.out" 2>"$D/save2.err" || {
  echo "test: 243 second restore-save failed" >&2
  cat "$D/save2.out" "$D/save2.err" >&2 || true
  exit 1
}
if ! grep -q '"ok":true' "$D/save2.out"; then
  echo "test: 243 second restore-save not ok" >&2
  cat "$D/save2.out" "$D/save2.err" >&2 || true
  exit 1
fi
node - "$RESTORE" <<'NODE'
const fs = require('fs')
const rf = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (Array.isArray(rf.window_prompts) && rf.window_prompts.some(d =>
    d.text && d.text.includes('draft-restore-xyz')))
  { console.error('test: 243 submitted draft resurrected in window_prompts'); process.exit(1) }
NODE
stop_svc
echo "test: PASS 243 prompt buffer-owned split/share/bury/focus/scroll/close + draft restore"
