#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 210. Bred parity `most recent agent`: profile key A-g a and the command
# registry expose the command globally. It cycles Code agents in MRU order,
# prefers an agent not already visible in a pane, keeps its cycle snapshot
# until manual focus changes, works from a non-Code buffer, and yells
# "Run an agent first" / "Only agent" without mutating focus when there is
# none or only the focused agent.
MRA_DIR="$TMP/most-recent-agent"
MRA_PROFILE="$MRA_DIR/profile.json"
mkdir -p "$MRA_DIR"
cat >"$MRA_PROFILE" <<'EOF'
{"schema":"trich-init/v1","profile":"MostRecentAgent","options":{},"commands":[],"bindings":[{"key":"A-g a","command":"most recent agent"}],"places":[],"roots":[],"warnings":[]}
EOF

start_service() {
  dir=$1
  fixture=$2
  ctx=$3
  mkdir -p "$dir/runtime" "$dir/work" "$dir/steps"
  chmod 700 "$dir/runtime"
  printf 'package parser\n' >"$dir/work/parser.go"
  printf '# doc\n' >"$dir/work/doc.md"
  "$GO_WRAPPER" --service socket --runtime-dir "$dir/runtime" --work "$dir/work" \
    --context-id "$ctx" --role command --subscribe-queue 8 \
    --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$fixture" \
    >"$dir/svc.out" 2>"$dir/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$dir/runtime/context.sock" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 210 service exited early" >&2
      cat "$dir/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  if [ ! -S "$dir/runtime/context.sock" ]; then
    echo "test: 210 service socket missing" >&2
    cat "$dir/svc.err" >&2 || true
    exit 1
  fi
}

stop_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_host() {
  dir=$1
  script=$2
  cat >"$dir/script.txt" <<EOF
$script
EOF
  set +e
  HOME="$dir/work" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 40 "$BIN" --socket "$dir/runtime/context.sock" \
    --token-file "$dir/runtime/token" \
    --host-token-file "$dir/runtime/host-token" --role edit --work "$dir/work" \
    --profile-config "$MRA_PROFILE" --exit-after-ready \
    --script "$dir/script.txt" --ppm "$dir/frame.ppm" \
    --ppm-step-dir "$dir/steps" --width 800 --height 400 --no-syntax \
    >"$dir/out" 2>"$dir/err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 210 host exited $rc in $dir" >&2
    cat "$dir/out" "$dir/err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$dir/err" || {
    echo "test: 210 host missing ready stage in $dir" >&2
    cat "$dir/err" >&2 || true
    exit 1
  }
}

# ---- Empty then single-agent service: no-agent/only-agent yells + command list.
MRA_EMPTY="$MRA_DIR/empty"
printf '{"type":"server.connected","data":{}}\n' >"$MRA_EMPTY.events.jsonl"
start_service "$MRA_EMPTY" "$MRA_EMPTY.events.jsonl" ctx-host-mra-empty
run_host "$MRA_EMPTY" 'command list
key A-g a
command run most recent agent
code-new Only Agent
key A-g a
command run most recent agent
command run ascii
key A-g a
ascii status'
stop_service

# ---- Multi-agent fixture: MRU/visibility/cycle/manual-restart/non-Code current.
MRA_MULTI="$MRA_DIR/multi"
MRA_FIXTURE="$MRA_MULTI.events.jsonl"
cat >"$MRA_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_a","title":"Agent A","agent":"build"}}
{"type":"session.created","data":{"sessionID":"ses_b","title":"Agent B","agent":"build"}}
{"type":"session.created","data":{"sessionID":"ses_c","title":"Agent C","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_a"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_b"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_c"}}
{"type":"session.created","data":{"sessionID":"ses_l","parentID":"ses_c","title":"Lane L","agent":"explore"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_l"}}
FIX
start_service "$MRA_MULTI" "$MRA_FIXTURE" ctx-host-mra-multi
run_host "$MRA_MULTI" 'focus ses_a
pane split vertical
focus ses_b
focus ses_a
focus ses_b
key A-g a
key A-g a
key A-g a
focus ses_c
command run most recent agent
open-file parser.go 1 1
key A-g a'
stop_service

# ---- A-g a must run from every buffer kind and from internal prompts. ----
MRA_ALL="$MRA_DIR/all"
start_service "$MRA_ALL" "$MRA_FIXTURE" ctx-host-mra-all
run_host "$MRA_ALL" 'key C-h
key a
key A-g a
command run options
key A-g a
command run buffers
key A-g a
command run messages
key A-g a
command run describe buffer
key A-g a
describe-command view about
key A-g a
describe-key open
describe-key key C-x C-b
key A-g a
command run ascii
key A-g a
command run top
command run top filter
key A-g a
open-dir .
key A-g a
open-file doc.md 1 1
command run rich
key A-g a
open-file parser.go 1 1
key A-g a
key C-x
key C-f
key A-g a
command run shell command in buffer
text true
key Enter
shell-wait 3000
key A-g a'
stop_service

# ---- Race regression: while the host is blocked reading the script fifo, a
# live agent update bumps service seq. The stale-snapshot A-g a focus must
# still switch (most-recent-agent focus omits the stale base_seq guard) rather
# than turning into a conflict no-op that leaves the same Code buffer focused.
MRA_RACE="$MRA_DIR/race"
start_service "$MRA_RACE" "$MRA_FIXTURE" ctx-host-mra-race
mkdir -p "$MRA_RACE/steps"
cat >"$MRA_RACE/bump.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"focus","session":"ses_a"}}
EOF
mkfifo "$MRA_RACE/live.fifo"
HOME="$MRA_RACE/work" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$MRA_RACE/runtime/context.sock" \
  --token-file "$MRA_RACE/runtime/token" --role edit --work "$MRA_RACE/work" \
  --profile-config "$MRA_PROFILE" --exit-after-ready \
  --script "$MRA_RACE/live.fifo" --ppm "$MRA_RACE/frame.ppm" \
  --ppm-step-dir "$MRA_RACE/steps" --width 800 --height 400 --no-syntax \
  >"$MRA_RACE/out" 2>"$MRA_RACE/err" &
HPID=$!
HLIVE_PID=$HPID
exec 3<>"$MRA_RACE/live.fifo"
wait_mra_race_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$MRA_RACE/out" 2>/dev/null; do
    if ! kill -0 "$HPID" 2>/dev/null; then
      echo "test: 210 race host exited before step $want" >&2
      cat "$MRA_RACE/out" "$MRA_RACE/err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 200 ]; then
      echo "test: 210 race host timed out waiting for step $want" >&2
      cat "$MRA_RACE/out" "$MRA_RACE/err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}
printf 'focus ses_a\n' >&3
wait_mra_race_step 1
node "$AGENT_CLI" --socket "$MRA_RACE/runtime/context.sock" \
  --token-file "$MRA_RACE/runtime/token" --role edit \
  --source agent --actor mra-race --session ses_mra_race \
  <"$MRA_RACE/bump.jsonl" >"$MRA_RACE/bump.out" 2>"$MRA_RACE/bump.err"
grep -q '"ok":true' "$MRA_RACE/bump.out" || {
  echo "test: 210 race seq-bump agent update failed" >&2
  cat "$MRA_RACE/bump.out" "$MRA_RACE/bump.err" >&2 || true
  exit 1
}
printf 'key A-g a\n' >&3
wait_mra_race_step 2
exec 3>&-
set +e
wait "$HPID"
rc=$?
set -e
HPID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: 210 race host exited $rc" >&2
  cat "$MRA_RACE/out" "$MRA_RACE/err" >&2 || true
  exit 1
fi
grep -q '^info host_code_most_recent_agent session=ses_a .*result=switched ok=1 no_mutation=0 source=key$' "$MRA_RACE/out" || {
  echo "test: 210 race A-g a did not switch after seq bump" >&2
  grep -E 'most_recent_agent|service_focus|service_response' "$MRA_RACE/out" >&2 || true
  exit 1
}
grep -q '^info service_focus action=most-recent-agent .*ok=1 .*no_mutation=0 source=window actor=window$' "$MRA_RACE/out" || {
  echo "test: 210 race A-g a focus failed after seq bump" >&2
  grep -E 'most_recent_agent|service_focus|service_response' "$MRA_RACE/out" >&2 || true
  exit 1
}
if grep -q 'response_code=conflict\|code=conflict' "$MRA_RACE/out"; then
  echo "test: 210 race A-g a hit stale-seq conflict" >&2
  grep -E 'conflict|most_recent_agent|service_focus' "$MRA_RACE/out" >&2 || true
  exit 1
fi
stop_service
echo "test: 210 A-g a stale-seq race switches PASS"

node - "$MRA_EMPTY/out" "$MRA_MULTI/out" "$MRA_ALL/out" <<'NODE'
const fs = require('fs')
const emptyLines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const multiLines = fs.readFileSync(process.argv[3], 'utf8').split('\n')
const allLines = fs.readFileSync(process.argv[4], 'utf8').split('\n')
function fail(m) { console.error('test: 210 ' + m); process.exit(1) }
function one(lines, re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing: ' + JSON.stringify(lines.filter(l => /most_recent_agent|most recent agent|host_yell|profile_binding|op=focus|service_focus/.test(l))))
}
function count(lines, re) { return lines.filter(l => re.test(l)).length }

// Command list metadata: global surface, unbound default key (profile owns A-g a).
one(emptyLines, /^info host_command_list .* name="most recent agent" key="" contexts=service description="Switch to the most recent Code agent" modes=global/, 'command list metadata')

// No Code agents: key + command paths yell and do not mutate focus.
if (count(emptyLines, /^info host_code_most_recent_agent .* result=no_agent ok=0 no_mutation=1 source=(key|direct)$/) !== 2)
  fail('expected two no_agent logs, got ' + count(emptyLines, /host_code_most_recent_agent/))
one(emptyLines, /^info profile_binding key="A-g a" command="most recent agent" source=key$/, 'profile binding dispatch')
if (count(emptyLines, /^info host_yell .* text="Run an agent first"$/) !== 2)
  fail('expected two Run an agent first yells, got ' + count(emptyLines, /Run an agent first/))
if (count(emptyLines, /^info window_request .* op=focus /) !== 1)
  fail('expected only the ASCII A-g a switch to send a focus request, got ' +
       count(emptyLines, /^info window_request .* op=focus /))
if (count(emptyLines, /^info service_focus /) !== 1)
  fail('expected only the ASCII A-g a switch to call service focus, got ' +
       count(emptyLines, /^info service_focus /))

// Single focused Code agent: key + command paths yell Only agent, no focus mutation.
if (count(emptyLines, /^info host_code_most_recent_agent .* result=only_agent ok=0 no_mutation=1 source=(key|direct)$/) !== 2)
  fail('expected two only_agent logs, got ' + JSON.stringify(emptyLines.filter(l => /host_code_most_recent_agent/.test(l))))
if (count(emptyLines, /^info host_yell .* text="Only agent"$/) !== 2)
  fail('expected two Only agent yells, got ' + count(emptyLines, /Only agent/))

// ASCII overlay over the lone Code agent: A-g a treats it as a non-Code
// current buffer, switches to the agent, and dismisses the overlay.
if (count(emptyLines, /^info host_code_most_recent_agent session= view= target_session=ses_[^ ]+ target_view=view-[^ ]+ result=switched ok=1 no_mutation=0 source=key$/) !== 1)
  fail('ASCII A-g a did not switch to the Code agent: ' + JSON.stringify(emptyLines.filter(l => /host_code_most_recent_agent|ascii_|profile_binding/.test(l))))
one(emptyLines, /^info ascii_open ok=1 active=1 /, 'ASCII overlay opened')
one(emptyLines, /^info ascii_close action=close .* source=most-recent-agent$/, 'ASCII overlay closed by most-recent-agent')
one(emptyLines, /^info ascii_status active=0 /, 'ASCII overlay inactive after A-g a')

// Parse multi run per script step so each key/command's request/log grouping is exact.
const steps = {}
let pending = []
for (const line of multiLines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { lines: pending }
      pending = []
      continue
    }
  }
  if (line) pending.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing multi step ' + n)
  return steps[n].lines
}
function oneStep(n, re, desc) { one(step(n), re, desc + ' (step ' + n + ')') }
function noneStep(n, re, desc) {
  const hit = step(n).find(l => re.test(l))
  if (hit) fail(desc + ' (step ' + n + '): ' + hit)
}
function agentLine(session, targetSession, result, source, ok, noMutation) {
  return new RegExp('^info host_code_most_recent_agent session=' + session +
    ' view=\\S+ target_session=' + targetSession +
    ' target_view=\\S+ result=' + result + ' ok=' + ok +
    ' no_mutation=' + noMutation + ' source=' + source + '$')
}

// Step 6: from B with split panes A (left, visible) and B (right, active),
// Bred recent order after B is A; because A is already visible, the next
// main Code buffer C (seeded open buffer; lane L is not a separate buffer)
// is preferred.
oneStep(6, /^info profile_binding key="A-g a" command="most recent agent" source=key$/, 'profile A-g a dispatch')
oneStep(6, agentLine('ses_b', 'ses_c', 'switched', 'key', 1, 0), 'visible A skipped for off-screen C buffer')
oneStep(6, /^info window_request .* op=focus .*fields="session":"ses_c"$/, 'focus request to C buffer')
oneStep(6, /^info service_focus action=most-recent-agent session=ses_c .*ok=1/, 'service focus C buffer')
noneStep(6, / op=focus .*fields="ses_a"$/, 'visible A not focused')
noneStep(6, / op=focus .*fields="ses_l"$/, 'subagent lane not treated as separate buffer')

// Steps 7-8: fixed cycle snapshot continues C -> B -> A (not MRU ping-pong).
oneStep(7, agentLine('ses_c', 'ses_b', 'switched', 'key', 1, 0), 'cycle continues to B')
oneStep(8, agentLine('ses_b', 'ses_a', 'switched', 'key', 1, 0), 'cycle continues to A')

// Step 10: manual focus C changes current, so the command restarts from Bred
// looked-at MRU order [C, A, B] and switches to the most recent other buffer A.
oneStep(10, /^info host_command kind=execute command="most recent agent" source=direct context=service ok=1 result=ok /, 'command run dispatch')
oneStep(10, agentLine('ses_c', 'ses_a', 'switched', 'direct', 1, 0), 'manual focus restarts cycle to most recent other buffer A')
oneStep(10, /^info service_focus action=most-recent-agent session=ses_a .*ok=1/, 'service focus A')

// Step 12: from a non-Code editable buffer the focused agent is empty and
// the command switches the active pane to the most recently looked-at Code
// buffer A (not a never-looked buffer or lane).
oneStep(12, /^info host_code_most_recent_agent session= view= target_session=ses_a target_view=\S+ result=switched ok=1 no_mutation=0 source=key$/, 'non-Code current switches to most recent looked-at buffer A')
oneStep(12, /^info window_request .* op=focus .*fields="session":"ses_a"$/, 'non-Code focus request to A')

if (count(multiLines, /^info host_code_most_recent_agent /) !== 5)
  fail('expected five multi-run most_recent_agent logs, got ' + count(multiLines, /^info host_code_most_recent_agent /))

// All-buffer/all-prompt matrix: A-g a switches from every non-Code buffer
// (special/utility/top/Dir/Markdown/output/prompt overlays) and never yells
// Only agent based on a hidden Code buffer.
const allSwitches = allLines.filter(l =>
  /^info host_code_most_recent_agent .*result=switched ok=1 no_mutation=0 source=key$/.test(l))
if (allSwitches.length !== 14)
  fail('expected 14 all-buffer A-g a switches, got ' + allSwitches.length + ': ' +
       JSON.stringify(allLines.filter(l => /host_code_most_recent_agent/.test(l))))
if (count(allLines, /^info host_code_most_recent_agent .*result=(only_agent|no_agent|failed) /) !== 0)
  fail('all-buffer A-g a reported only_agent/no_agent/failed: ' +
       JSON.stringify(allLines.filter(l => /host_code_most_recent_agent/.test(l))))
if (count(allLines, /^info host_yell .*text="Only agent"$/) !== 0)
  fail('all-buffer A-g a yelled Only agent')
one(allLines, /^info ascii_close action=close .* source=most-recent-agent$/, 'all-buffer ASCII overlay closed')
one(allLines, /^info host_prompt active=1 kind=open-file .*event=cancel$/, 'all-buffer prompt cancelled by A-g a')
one(allLines, /^info host_prompt active=1 kind=top-filter .*event=cancel$/, 'all-buffer top-filter prompt cancelled by A-g a')
if (count(allLines, /^info profile_binding key="A-g a" command="most recent agent" source=key$/) !== 14)
  fail('all-buffer profile binding count mismatch: ' + count(allLines, /^info profile_binding key="A-g a"/))
console.log('  most recent agent MRU/visibility/cycle/yells/profile-key/all-buffer assertions PASS')
NODE
check_ppm_ink "$MRA_MULTI/frame.ppm" 800 400 50
echo "test: PASS 210 most recent agent cycles Code agents and handles no/only-agent"
