#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M8-T18 focused-surface/mode command filtering for A-x/A-x execute overlay.
# Editable/Dir/Code/global/core command lists, counts/results/selection and
# execution context checks, with M7-T14 matching/history/rank behavior intact.
M8T18_DIR="$TMP/m8t18"
M8T18_RUNTIME="$M8T18_DIR/runtime"
M8T18_WORK="$M8T18_DIR/work"
M8T18_SOCK="$M8T18_RUNTIME/context.sock"
M8T18_TOKEN="$M8T18_RUNTIME/token"
M8T18_STEPS="$M8T18_DIR/steps"
M8T18_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M8T18_RUNTIME" "$M8T18_WORK/sub" "$M8T18_STEPS"
chmod 700 "$M8T18_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M8T18_WORK/parser.go"
printf 'notes\n' >"$M8T18_WORK/notes.txt"
printf 'package sub\n' >"$M8T18_WORK/sub/util.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M8T18_RUNTIME" \
  --work "$M8T18_WORK" --context-id ctx-host-m8t18 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M8T18_FIXTURE" \
  >"$M8T18_DIR/svc.out" 2>"$M8T18_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M8T18_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M8-T18 socket service exited early" >&2
    cat "$M8T18_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M8T18_SOCK" ] || {
  echo "test: M8-T18 context socket did not appear" >&2
  cat "$M8T18_DIR/svc.err" >&2 || true
  exit 1
}
M8T18_TOKEN_VALUE=$(cat "$M8T18_TOKEN")
cat >"$M8T18_DIR/script.txt" <<'EOF'
command list
open-file parser.go 1 1
command open pane
command cancel
command open
command cancel
command open save
command cancel
command open query replace
command cancel
command open dir
command cancel
command open code
command cancel
text // m8t18
command open save
key Enter
command run dir refresh
command run code row next
open-dir .
command open pane
command cancel
command open
command cancel
command open save
command cancel
command open undo
command cancel
command open query replace
command cancel
command open code
command cancel
command open dir refresh
command cancel
command open dir sort
command cancel
command open open dir
command cancel
command open dir refresh
key Enter
command run save
command run code row next
focus ses_main
command open pane
command cancel
command open
command cancel
command open save
command cancel
command open undo
command cancel
command open query replace
command cancel
command open dir refresh
command cancel
command open dir
command cancel
command open code
command cancel
command open code prompt
key Enter
key Escape
command open attention
command cancel
command open session
command cancel
command open permission
command cancel
command open answer
command cancel
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$M8T18_SOCK" --token-file "$M8T18_TOKEN" \
  --role edit --exit-after-ready --script "$M8T18_DIR/script.txt" \
  --ppm-step-dir "$M8T18_STEPS" --ppm "$M8T18_DIR/m8t18.ppm" \
  --width 800 --height 400 >"$M8T18_DIR/run.out" 2>"$M8T18_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M8-T18 host exited $rc" >&2
  cat "$M8T18_DIR/run.out" "$M8T18_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M8T18_DIR/run.err" || {
  echo "test: M8-T18 host missing ready stage" >&2
  cat "$M8T18_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M8T18_DIR/run.out"; then
  echo "test: M8-T18 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M8T18_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M8T18_DIR/run.out"; then
  echo "test: M8-T18 host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M8T18_DIR/run.out" >&2 || true
  exit 1
fi
grep -Fq '// m8t18' "$M8T18_WORK/parser.go" || {
  echo "test: M8-T18 save command did not write parser.go" >&2
  cat "$M8T18_WORK/parser.go" >&2 || true
  exit 1
}
M8T18_DIR="$M8T18_DIR" M8T18_WORK="$M8T18_WORK" node - "$M8T18_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.M8T18_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], prompts: [], results: [], commands: [], overlays: [], list: [] }
}
function fail(msg) { console.error('test: M8-T18 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[ n ])
    fail('missing script step ' + n)
  return steps[ n ]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function namesFromOverlay(lines, desc) {
  if (!lines.length)
    fail(desc + ' missing overlay log')
  const l = lines[lines.length - 1]
  const m = l.match(/ results="([^"]*)"/)
  if (!m)
    fail(desc + ' missing results field: ' + l)
  return m[ 1 ] ? m[ 1 ].split('|') : []
}
function hasAll(names, want, desc) {
  for (const name of want)
    if (names.indexOf(name) < 0)
      fail(desc + ' missing command ' + JSON.stringify(name) + ' in ' + JSON.stringify(names))
}
function hasNone(names, reject, desc) {
  for (const name of reject)
    if (names.indexOf(name) >= 0)
      fail(desc + ' unexpectedly listed command ' + JSON.stringify(name))
}
function seqOf(st) {
  const m = st.line.match(/ seq=(\d+)/)
  return m ? Number(m[ 1 ]) : -1
}
// Step 1: command list stays complete (all commands) with additive modes.
const listLines = step(1).list
const nameLines = listLines.filter(l => / host_command_list index=/.test(l))
const totalMatch = (listLines.find(l => / host_command_list count=/.test(l)) || '').match(/host_command_list count=(\d+)/)
if (!totalMatch)
  fail('command list total count missing')
const totalCommands = Number(totalMatch[ 1 ])
if (totalCommands < 78 || nameLines.length !== totalCommands)
  fail('command list entry count ' + nameLines.length + ' != ' + totalCommands)
for (const [ name, modes ] of [
  [ 'save', 'editable,core' ], [ 'query replace', 'editable,core' ],
  [ 'dir refresh', 'dir' ], [ 'code prompt', 'code' ],
  [ 'open file', 'global' ], [ 'dark mode', 'global' ],
  [ 'top of pane', 'global' ],
  [ 'bottom of pane', 'global' ],
  [ 'dir open other pane', 'editable,dir,core' ]
]) {
  const l = nameLines.find(x => x.includes(' name="' + name + '"'))
  if (!l || l.indexOf(' modes=' + modes) < 0)
    fail('command list modes mismatch for ' + name + ': ' + l)
}
one(nameLines, / name="close buffer" key="C-x k" contexts=service,core description="Close active buffer" modes=global$/, 'command list close buffer metadata')
if (nameLines.some(l => / name="(add tab|close tab|next tab|previous tab|switch to tab [1-9])" /.test(l)))
  fail('removed area tab command still in command list')

// Editable focus.
one([ step(2).line ], /active_kind=editable active_title="parser.go"/, 'open parser.go editable')
one(step(3).overlays, /execute_overlay active=1 kind=execute needle="pane" count=9 selection=0 command="pane close" results="pane close\|pane max\|pane next\|pane next or split\|bottom of pane\|dir open other pane\|run this code in other pane\|run this line in other pane\|top of pane" .*mode=editable$/, 'editable pane overlay filter')
none(step(3).results, /host_prompt_result/, 'editable overlay open no result')
const editableFull = namesFromOverlay(step(5).overlays, 'editable full overlay')
if (editableFull.length < 40)
  fail('editable full overlay count ' + editableFull.length + ' < 40')
one(step(5).overlays, new RegExp('execute_overlay .*needle="" count=' + editableFull.length + ' selection=0 .*mode=editable$'), 'editable full count/mode')
hasAll(editableFull, [
  'save', 'undo', 'redo', 'query replace', 'search forward', 'search backward',
  'open file', 'pane max', 'pane close', 'pane next', 'toggle theme',
  'top of pane', 'bottom of pane',
  'dark mode', 'light mode', 'open dir', 'open directory', 'open line',
  'parent', 'quit', 'zoom in', 'code'
], 'editable full overlay')
hasNone(editableFull, [
  'dir refresh', 'dir sort name', 'dir enter', 'dir filter', 'dir mark',
  'dir delete', 'dir up', 'code prompt', 'code row next', 'code row select',
  'code steer', 'code interrupt', 'permission once', 'answer question',
  'session picker', 'session next', 'session previous', 'new code session',
  'chmod', 'link', 'touch', 'create file', 'show hidden', 'show backups'
], 'editable full overlay')
one(step(7).overlays, /needle="save" count=4 selection=0 command="save" results="save\|save and exit\|save and relaunch\|save as" .*mode=editable$/, 'editable save filter')
one(step(9).overlays, /needle="query replace" count=1 selection=0 command="query replace" results="query replace" .*mode=editable$/, 'editable query replace filter')
one(step(11).overlays, /needle="dir" count=3 selection=0 command="dir open other pane" results="dir open other pane\|open dir\|open directory" .*mode=editable$/, 'editable dir filter excludes dir commands')
one(step(13).overlays, /needle="code" count=9 selection=0 command="code" results="code\|code overview\|code question\|code sessions\|run this code in other pane\|run this code in shell\|set global code agent\|set global code model\|toggle global code thinking" .*mode=editable$/, 'editable code filter finds code/code overview/code question/code sessions/run-snippets (not new code session)')
one(step(17).commands, /host_command kind=execute command="save" source=prompt context=service ok=1 result=ok .*mode=editable$/, 'editable Enter executes save')
one(step(17).reqs, /op=save /, 'editable save request')
const seqEditable = seqOf(step(17))
one(step(18).commands, /host_command kind=execute command="dir refresh" source=direct context=service ok=0 result=context_mismatch .*mode=editable$/, 'editable direct dir refresh mismatch')
none(step(18).reqs, /./, 'editable direct dir refresh no request')
none(step(18).events, /./, 'editable direct dir refresh no event')
if (seqOf(step(18)) !== seqEditable)
  fail('editable dir refresh mismatch changed seq')
one(step(19).commands, /host_command kind=execute command="code row next" source=direct context=service ok=0 result=context_mismatch .*mode=editable$/, 'editable direct code row mismatch')
none(step(19).reqs, /./, 'editable direct code row no request')
none(step(19).events, /./, 'editable direct code row no event')

// Dir focus.
one([ step(20).line ], new RegExp('active_kind=listing active_title="Dir ' + wesc + '"'), 'open-dir Dir focus')
one(step(21).overlays, /execute_overlay active=1 kind=execute needle="pane" count=7 selection=0 command="pane close" results="pane close\|pane max\|pane next\|pane next or split\|bottom of pane\|dir open other pane\|top of pane" .*mode=dir$/, 'Dir pane overlay filter')
const dirFull = namesFromOverlay(step(23).overlays, 'Dir full overlay')
if (dirFull.length < 55)
  fail('Dir full overlay count ' + dirFull.length + ' < 55')
one(step(23).overlays, new RegExp('execute_overlay .*needle="" count=' + dirFull.length + ' selection=0 .*mode=dir$'), 'Dir full count/mode')
hasAll(dirFull, [
  'dir refresh', 'dir sort name', 'dir sort size', 'dir sort time',
  'dir enter', 'dir filter', 'dir mark', 'dir delete', 'touch',
  'chmod', 'link', 'create file', 'show hidden', 'show backups',
  'dir scroll down', 'dir scroll up', 'dir up', 'open dir', 'open directory',
  'pane max', 'new code session',
  'toggle theme', 'dark mode', 'light mode', 'open file', 'parent'
], 'Dir full overlay')
hasNone(dirFull, [
  'save', 'undo', 'redo', 'query replace', 'search forward', 'search backward',
  'code prompt', 'code row next', 'code row select', 'code steer',
  'code interrupt', 'permission once', 'answer question', 'session picker',
  'session next'
], 'Dir full overlay')
one(step(25).overlays, /needle="save" count=2 selection=0 command="save and exit" results="save and exit\|save and relaunch" .*mode=dir$/, 'Dir save filter empty')
one(step(27).overlays, /needle="undo" count=0 selection=-1 command="" results="" .*mode=dir$/, 'Dir undo filter empty')
one(step(29).overlays, /needle="query replace" count=0 selection=-1 command="" results="" .*mode=dir$/, 'Dir query replace filter empty')
one(step(31).overlays, /needle="code" count=8 selection=0 command="code" results="code\|code overview\|code question\|code sessions\|new code session\|set global code agent\|set global code model\|toggle global code thinking" .*mode=dir$/, 'Dir code filter finds code/code overview/code question/code sessions/new code session/global code')
one(step(33).overlays, /needle="dir refresh" count=1 selection=0 command="dir refresh" results="dir refresh" .*mode=dir$/, 'Dir refresh overlay')
one(step(35).overlays, /needle="dir sort" count=3 selection=0 command="dir sort name" results="dir sort name\|dir sort size\|dir sort time" .*mode=dir$/, 'Dir sort overlay')
one(step(37).overlays, /needle="open dir" count=2 selection=0 command="open dir" results="open dir\|open directory" .*mode=dir$/, 'Dir open dir overlay')
one(step(40).commands, /host_command kind=execute command="dir refresh" source=prompt context=service ok=1 result=ok .*mode=dir$/, 'Dir Enter executes dir refresh')
one(step(40).reqs, /op=dir .*"action":"refresh"/, 'Dir Enter refresh request')
const seqDir = seqOf(step(40))
one(step(41).commands, /host_command kind=execute command="save" source=direct context=service ok=0 result=context_mismatch .*mode=dir$/, 'Dir direct save mismatch')
none(step(41).reqs, /./, 'Dir direct save no request')
none(step(41).events, /./, 'Dir direct save no event')
if (seqOf(step(41)) !== seqDir)
  fail('Dir save mismatch changed seq')
one(step(42).commands, /host_command kind=execute command="code row next" source=direct context=service ok=0 result=context_mismatch .*mode=dir$/, 'Dir direct code row mismatch')
none(step(42).reqs, /./, 'Dir direct code row no request')
none(step(42).events, /./, 'Dir direct code row no event')

// Code focus.
one([ step(43).line ], /active_kind=external-stream active_title="Code: Fix parser"/, 'focus Code session')
one(step(44).overlays, /execute_overlay active=1 kind=execute needle="pane" count=6 selection=0 command="pane close" results="pane close\|pane max\|pane next\|pane next or split\|bottom of pane\|top of pane" .*mode=code$/, 'Code pane overlay filter')
const codeFull = namesFromOverlay(step(46).overlays, 'Code full overlay')
if (codeFull.length < 50)
  fail('Code full overlay count ' + codeFull.length + ' < 50')
one(step(46).overlays, new RegExp('execute_overlay .*needle="" count=' + codeFull.length + ' selection=0 .*mode=code$'), 'Code full count/mode')
hasAll(codeFull, [
  'answer question', 'code prompt', 'code row next', 'code row select',
  'code steer', 'code scroll down', 'code scroll up', 'code interrupt',
  'permission always', 'permission once', 'permission reject',
  'session next', 'session picker', 'session previous', 'new code session',
  'attention next', 'attention prev', 'attention show', 'code overview', 'pane max', 'pane close',
  'pane next', 'toggle theme', 'dark mode', 'open dir', 'open directory',
  'parent', 'quit'
], 'Code full overlay')
hasNone(codeFull, [
  'dir refresh', 'dir sort name', 'dir enter', 'dir filter', 'dir mark',
  'dir delete', 'dir up', 'dir open other pane', 'no',
  'save', 'undo', 'redo', 'query replace', 'search forward', 'search backward'
], 'Code full overlay')
one(step(48).overlays, /needle="save" count=2 selection=0 command="save and exit" results="save and exit\|save and relaunch" .*mode=code$/, 'Code save filter empty')
one(step(50).overlays, /needle="undo" count=0 selection=-1 command="" results="" .*mode=code$/, 'Code undo filter empty')
one(step(52).overlays, /needle="query replace" count=0 selection=-1 command="" results="" .*mode=code$/, 'Code query replace filter empty')
one(step(54).overlays, /needle="dir refresh" count=0 selection=-1 command="" results="" .*mode=code$/, 'Code dir refresh filter empty')
one(step(56).overlays, /needle="dir" count=2 selection=0 command="open dir" results="open dir\|open directory" .*mode=code$/, 'Code dir filter open dir/prompt')
const codeQuery = namesFromOverlay(step(58).overlays, 'Code code-query overlay')
hasAll(codeQuery, [ 'code prompt', 'code row next', 'code steer', 'new code session' ], 'Code query overlay')
none(step(58).overlays, /needle="code" count=0 /, 'Code query overlay non-empty')
one(step(61).commands, /host_command kind=execute command="code prompt" source=prompt context=service ok=1 result=ok .*mode=code$/, 'Code Enter executes code prompt')
one(step(61).prompts, /host_prompt active=1 kind=code-prompt .*event=open/, 'Code prompt opens prompt')
one(step(62).prompts, /host_prompt active=1 kind=code-prompt .*event=cancel/, 'Code prompt Escape cancels')
one(step(63).overlays, /needle="attention" count=3 .*mode=code$/, 'Code attention filter count')
one(step(65).overlays, /needle="session" count=5 .*mode=code$/, 'Code session filter count')
one(step(67).overlays, /needle="permission" count=3 .*mode=code$/, 'Code permission filter count')
one(step(69).overlays, /needle="answer" count=1 selection=0 command="answer question" results="answer question" .*mode=code$/, 'Code answer filter')
console.log('  m8t18 editable/Dir/Code filtering assertions PASS')
NODE
check_ppm_ink "$M8T18_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$M8T18_STEPS/step-21.ppm" 800 400 100
check_ppm_ink "$M8T18_STEPS/step-44.ppm" 800 400 100
check_ppm_ink "$M8T18_DIR/m8t18.ppm" 800 400 100
if grep -Fq "$M8T18_TOKEN_VALUE" "$M8T18_DIR"/*.out "$M8T18_DIR"/*.err \
   "$M8T18_DIR"/svc.* "$M8T18_WORK"/*.txt "$M8T18_WORK"/parser.go \
   "$M8T18_WORK"/sub/util.go 2>/dev/null; then
  echo "test: M8-T18 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M8-T18 context died after host detach" >&2
  exit 1
}
cat >"$M8T18_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$M8T18_SOCK" --token-file "$M8T18_TOKEN" --role command \
  --session ses_m8t18_quit <"$M8T18_DIR/quit.jsonl" \
  >"$M8T18_DIR/quit.out" 2>"$M8T18_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M8-T18 service quit exit want 0 got $rc" >&2
  cat "$M8T18_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M8T18_SOCK" ] && [ ! -e "$M8T18_TOKEN" ] || {
  echo "test: M8-T18 service cleanup incomplete" >&2
  exit 1
}

# Hidden startup Dir: Dir-mode overlays list global+dir commands and filter.
M8T18G_DIR="$M8T18_DIR/global"
M8T18G_RUNTIME="$M8T18G_DIR/runtime"
M8T18G_WORK="$M8T18G_DIR/work"
M8T18G_SOCK="$M8T18G_RUNTIME/context.sock"
M8T18G_TOKEN="$M8T18G_RUNTIME/token"
mkdir -p "$M8T18G_RUNTIME" "$M8T18G_WORK"
chmod 700 "$M8T18G_RUNTIME"
printf 'package parser\n' >"$M8T18G_WORK/parser.go"
printf '{"type":"server.connected","data":{}}\n' >"$M8T18G_DIR/empty.events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$M8T18G_RUNTIME" \
  --work "$M8T18G_WORK" --context-id ctx-host-m8t18-global --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M8T18G_DIR/empty.events.jsonl" \
  >"$M8T18G_DIR/svc.out" 2>"$M8T18G_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M8T18G_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M8-T18 global socket service exited early" >&2
    cat "$M8T18G_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M8T18G_SOCK" ] || {
  echo "test: M8-T18 global context socket did not appear" >&2
  cat "$M8T18G_DIR/svc.err" >&2 || true
  exit 1
}
M8T18G_TOKEN_VALUE=$(cat "$M8T18G_TOKEN")
cat >"$M8T18G_DIR/script.txt" <<'EOF'
command open pane
command cancel
command open
command cancel
command open save
command cancel
command open dir
command cancel
command open code
command cancel
key A-x
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$M8T18G_SOCK" --token-file "$M8T18G_TOKEN" \
  --role edit --exit-after-ready --script "$M8T18G_DIR/script.txt" \
  --ppm "$M8T18G_DIR/global.ppm" --width 800 --height 400 \
  >"$M8T18G_DIR/run.out" 2>"$M8T18G_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T18 global host exited $rc" >&2
  cat "$M8T18G_DIR/run.out" "$M8T18G_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M8T18G_DIR/run.out"; then
  echo "test: M8-T18 global host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M8T18G_DIR/run.out" >&2 || true
  exit 1
fi
M8T18G_DIR="$M8T18G_DIR" node - "$M8T18G_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = { overlays: [], prompts: [], commands: [] }
function fail(msg) { console.error('test: M8-T18 global ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, ...pending }
      pending = { overlays: [], prompts: [], commands: [] }
    }
  }
}
function step(n) {
  if (!steps[ n ])
    fail('missing script step ' + n)
  return steps[ n ]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function names(n, desc) {
  const list = step(n).overlays
  if (!list.length)
    fail(desc + ' missing overlay')
  const m = list[list.length - 1].match(/ results="([^"]*)"/)
  if (!m)
    fail(desc + ' missing results')
  return m[ 1 ] ? m[ 1 ].split('|') : []
}
one(step(1).overlays, /execute_overlay active=1 kind=execute needle="pane" count=7 selection=0 command="pane close" results="pane close\|pane max\|pane next\|pane next or split\|bottom of pane\|dir open other pane\|top of pane" .*mode=dir$/, 'hidden startup Dir pane overlay')
const full = names(3, 'global full overlay')
if (full.length < 34)
  fail('global full overlay count ' + full.length + ' < 34')
one(step(3).overlays, new RegExp('execute_overlay .*needle="" count=' + full.length + ' selection=0 .*mode=dir$'), 'hidden startup Dir full count/mode')
for (const name of [ 'open file', 'open dir', 'open directory', 'pane max', 'pane close', 'pane next', 'toggle theme', 'dark mode', 'light mode', 'quit', 'zoom in', 'attention next', 'parent', 'code', 'new code session' ])
  if (full.indexOf(name) < 0)
    fail('global full overlay missing ' + name)
for (const name of [ 'save', 'undo', 'redo', 'query replace', 'search forward', 'search backward', 'code prompt', 'code row next', 'permission once', 'answer question', 'session picker' ])
  if (full.indexOf(name) >= 0)
    fail('hidden startup Dir full overlay unexpectedly listed ' + name)
one(step(5).overlays, /needle="save" count=2 selection=0 command="save and exit" results="save and exit\|save and relaunch" .*mode=dir$/, 'hidden startup Dir save filter')
one(step(7).overlays, /needle="dir" count=24 selection=0 command="dir clear marks" .*mode=dir$/, 'hidden startup Dir dir filter')
const dirNames = names(7, 'hidden startup Dir dir filter')
for (const name of [ 'dir refresh', 'dir sort name', 'dir filter', 'dir open other pane', 'open dir', 'open directory' ])
  if (dirNames.indexOf(name) < 0)
    fail('hidden startup Dir dir filter missing ' + name)
one(step(9).overlays, /needle="code" count=8 selection=0 command="code" results="code\|code overview\|code question\|code sessions\|new code session\|set global code agent\|set global code model\|toggle global code thinking" .*mode=dir$/, 'hidden startup Dir code filter finds code/code overview/code question/code sessions/new code session/global code')
one(step(11).overlays, new RegExp('execute_overlay active=1 kind=execute needle="" count=' + full.length + ' selection=0 .*mode=dir$'), 'hidden startup Dir A-x overlay safe')
one(step(11).prompts, /host_prompt active=1 kind=execute .*event=open/, 'hidden startup Dir A-x opens execute')
one(step(12).prompts, /host_prompt active=1 kind=execute .*event=cancel/, 'hidden startup Dir A-x Escape cancels')
console.log('  m8t18 hidden-startup-Dir overlay assertions PASS')
NODE
check_ppm_ink "$M8T18G_DIR/global.ppm" 800 400 100
if grep -Fq "$M8T18G_TOKEN_VALUE" "$M8T18G_DIR"/*.out "$M8T18G_DIR"/*.err \
   "$M8T18G_DIR"/svc.* "$M8T18G_WORK"/parser.go 2>/dev/null; then
  echo "test: M8-T18 global capability token leaked" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M8-T18 global context died after host detach" >&2
  exit 1
}
cat >"$M8T18G_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$M8T18G_SOCK" --token-file "$M8T18G_TOKEN" --role command \
  --session ses_m8t18g_quit <"$M8T18G_DIR/quit.jsonl" \
  >"$M8T18G_DIR/quit.out" 2>"$M8T18G_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M8-T18 global service quit exit want 0 got $rc" >&2
  cat "$M8T18G_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M8T18G_SOCK" ] && [ ! -e "$M8T18G_TOKEN" ] || {
  echo "test: M8-T18 global service cleanup incomplete" >&2
  exit 1
}

# Core/no-service mode: editable/global commands listed, Dir/Code mode commands
# filtered out, additive mode=core log preserved.
M8T18C_DIR="$M8T18_DIR/core"
mkdir -p "$M8T18C_DIR"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 400 \
  --send-key A-x --ppm "$M8T18C_DIR/core-overlay.ppm" \
  >"$M8T18C_DIR/run.out" 2>"$M8T18C_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T18 core host exited $rc" >&2
  cat "$M8T18C_DIR/run.out" "$M8T18C_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^info execute_overlay .*needle="" count=.*mode=core$' "$M8T18C_DIR/run.out" || {
  echo "test: M8-T18 core execute overlay log missing mode=core" >&2
  grep 'execute_overlay' "$M8T18C_DIR/run.out" >&2 || true
  exit 1
}
M8T18C_DIR="$M8T18C_DIR" node - "$M8T18C_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const overlay = lines.find(l => l.startsWith('info execute_overlay '))
if (!overlay) {
  console.error('test: M8-T18 core overlay missing')
  process.exit(1)
}
const m = overlay.match(/ results="([^"]*)"/)
const names = m && m[ 1 ] ? m[ 1 ].split('|') : []
for (const name of [ 'save', 'undo', 'query replace', 'open file', 'pane close', 'toggle theme' ])
  if (names.indexOf(name) < 0) {
    console.error('test: M8-T18 core overlay missing ' + name)
    process.exit(1)
  }
for (const name of [ 'dir refresh', 'dir sort name', 'dir filter', 'code prompt', 'code row next', 'permission once', 'answer question', 'session picker' ])
  if (names.indexOf(name) >= 0) {
    console.error('test: M8-T18 core overlay unexpectedly listed ' + name)
    process.exit(1)
  }
console.log('  m8t18 core mode overlay assertions PASS')
NODE
check_ppm_ink "$M8T18C_DIR/core-overlay.ppm" 800 400 100
echo "test: PASS M8-T18 focused-surface A-x/A-x command filtering editable/Dir/Code/global/core"

