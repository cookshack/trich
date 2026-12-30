#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T14 host command registry + A-x execute overlay under headless Weston.
# Covers command list metadata/canonical names, word-prefix in-order matching/
# ranking, recent history promotion within rank, selection clamp via
# keys/script, Backspace/Delete/cursor edit, Enter/submit/direct run, save,
# split (horizontal) + frame split (vertical) + pane close/max, parent,
# open dir, query replace, zoom, open-file prompt, A-x/A-x tokens, cancel with
# no mutation, Dir/Code context mismatch no request/seq bump, service and core
# modes, PPM overlay/selection ink, token non-leak.
M7T14_DIR="$TMP/m7t14"
M7T14_RUNTIME="$M7T14_DIR/runtime"
M7T14_WORK="$M7T14_DIR/work"
M7T14_SOCK="$M7T14_RUNTIME/context.sock"
M7T14_TOKEN="$M7T14_RUNTIME/token"
M7T14_STEPS="$M7T14_DIR/steps"
M7T14_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M7T14_RUNTIME" "$M7T14_WORK/sub" "$M7T14_STEPS"
chmod 700 "$M7T14_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7T14_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M7T14_WORK/notes.txt"
printf 'package sub\n' >"$M7T14_WORK/sub/util.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M7T14_RUNTIME" \
  --work "$M7T14_WORK" --context-id ctx-host-m7t14 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T14_FIXTURE" \
  >"$M7T14_DIR/svc.out" 2>"$M7T14_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T14_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T14 socket service exited early" >&2
    cat "$M7T14_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T14_SOCK" ] || {
  echo "test: M7-T14 context socket did not appear" >&2
  cat "$M7T14_DIR/svc.err" >&2 || true
  exit 1
}
M7T14_TOKEN_VALUE=$(cat "$M7T14_TOKEN")
cat >"$M7T14_DIR/script.txt" <<'EOF'
command list
open-file parser.go 1 1
text // m7t14
command open save
key Enter
command open zoom in
key Enter
command open zoom out
command submit
command run split
command open pane max
key Enter
command run split
command open pane close
key Enter
command run frame split
command run pane max
command run parent
command run open dir
open-file parser.go 1 1
command open query replace
key Enter
key Escape
command open pane
key Down
key C-n
key C-n
key C-n
key Up
key C-p
command cancel
command open pane maxz
key Backspace
key Home
key Right
key Right
key Right
key Right
key Delete
key Space
key Escape
command open f s
key Escape
command open split
key Escape
command run split
command open pane
command select pane close
command submit
command run split
command open pane
command select 0
command prev
command next
command cancel
command open open file
key Enter
key Escape
key A-x
key Escape
key A-x
key Escape
focus view-0
command run dir refresh
command run dir sort time
command run dir sort name
command run code row next
command run dir filter
key Escape
open-file parser.go 1 1
command run dir refresh
command run code row next
command run open file
key Escape
command run search forward
key Escape
pane max
open-dir .
pane split vertical parser.go
key A-x
text save
focus view-0
key Left
key Right
key Escape
focus parser.go
key A-x
text open file
click active 1 10
key Escape
key A-x
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$M7T14_SOCK" --token-file "$M7T14_TOKEN" --role edit \
  --work "$M7T14_WORK" --exit-after-ready --script "$M7T14_DIR/script.txt" \
  --ppm-step-dir "$M7T14_STEPS" --ppm "$M7T14_DIR/m7t14.ppm" \
  --width 800 --height 400 >"$M7T14_DIR/run.out" 2>"$M7T14_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T14 host exited $rc" >&2
  cat "$M7T14_DIR/run.out" "$M7T14_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T14_DIR/run.err" || {
  echo "test: M7-T14 host missing ready stage" >&2
  cat "$M7T14_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T14_DIR/run.out"; then
  echo "test: M7-T14 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7T14_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M7T14_DIR/run.out"; then
  echo "test: M7-T14 host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M7T14_DIR/run.out" >&2 || true
  exit 1
fi
grep -Fq '// m7t14' "$M7T14_WORK/parser.go" || {
  echo "test: M7-T14 save command did not write parser.go" >&2
  cat "$M7T14_WORK/parser.go" >&2 || true
  exit 1
}
M7T14_DIR="$M7T14_DIR" M7T14_WORK="$M7T14_WORK" \
M7T14_TOKEN_VALUE="$M7T14_TOKEN_VALUE" node - "$M7T14_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const work = process.env.M7T14_WORK
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], prompts: [], results: [], commands: [], overlays: [], zooms: [], list: [], misc: [], panes: [] }
}
function fail(msg) { console.error('test: M7-T14 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_zoom ')) pending.zooms.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_response ')) pending.misc.push(line)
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
const required = [
  'save', 'open file', 'parent', 'split', 'pane close', 'pane max',
  'pane next', 'close buffer',
  'history back', 'history forward',
  'attention next', 'attention prev', 'attention show', 'code overview', 'session next',
  'session previous', 'session picker', 'new code session', 'code prompt',
  'code steer', 'code interrupt', 'open dir', 'zoom in', 'zoom out',
  'query replace', 'search forward', 'search backward', 'undo', 'redo', 'quit',
  'dir refresh', 'dir up', 'dir filter', 'dir mark', 'dir unmark',
  'dir clear marks', 'dir toggle marks', 'dir rename', 'dir mkdir', 'dir copy',
  'dir delete', 'dir edit', 'dir open other pane',
  'dir sort name', 'dir sort size', 'dir sort time',
  'chmod', 'link', 'touch', 'create file', 'show hidden', 'show backups',
  'code row next', 'code row previous', 'code row select',
  'code row activate', 'permission once', 'permission always',
  'permission reject', 'answer question', 'frame split', 'split frame'
]
const listLines = step(1).list
const names = listLines.filter(l => / host_command_list index=/.test(l))
const got = names.map(l => {
  const m = l.match(/ name="([^"]+)"/)
  return m ? m[ 1 ] : ''
})
if (new Set(got).size !== got.length)
  fail('duplicate command list names')
for (const name of required)
  if (got.indexOf(name) < 0)
    fail('command list missing ' + JSON.stringify(name))
for (const name of [ 'add tab', 'close tab', 'next tab', 'previous tab',
  'switch to tab 1', 'switch to tab 2', 'switch to tab 3',
  'switch to tab 4', 'switch to tab 5', 'switch to tab 6',
  'switch to tab 7', 'switch to tab 8', 'switch to tab 9' ])
  if (got.indexOf(name) >= 0)
    fail('removed area tab command still listed: ' + JSON.stringify(name))
one(listLines, /host_command_list count=(\d+)/, 'command list summary')
for (const name of [ 'save', 'split', 'dir sort time', 'code row next' ]) {
  const l = names.find(x => x.includes(' name="' + name + '"'))
  if (!l || !/key="[^"]*"/.test(l) || !/contexts=/.test(l) || !/description="[^"]*"/.test(l))
    fail('command list metadata missing for ' + name + ': ' + l)
}
for (const [ name, key ] of [
  [ 'switch to buffer', 'C-x b' ], [ 'session previous', '' ]
]) {
  const l = names.find(x => x.includes(' name="' + name + '"'))
  if (!l || l.indexOf(' key="' + key + '" ') < 0 || !/contexts=service /.test(l))
    fail('command list key metadata mismatch for ' + name + ': ' + l)
}
one(names, / name="close buffer" key="C-x k" contexts=service,core description="Close active buffer" modes=global$/, 'close buffer all-surface metadata')
one(step(2).line ? [ step(2).line ] : [], /active_kind=editable active_title="parser.go"/, 'open parser.go')

// Save via overlay Enter; zoom in/out via overlay and script submit.
one(step(5).results, /host_prompt_result kind=execute action=submit command="save" ok=1 source=prompt context=service/, 'save submit result')
one(step(7).zooms, /host_zoom size_px=17 offset=in/, 'zoom in via Enter')
one(step(7).commands, /host_command kind=execute command="zoom in" source=prompt context=service ok=1/, 'zoom in cmd')
one(step(9).zooms, /host_zoom size_px=16 offset=out/, 'zoom out via submit')
one(step(9).results, /host_prompt_result kind=execute action=submit command="zoom out" ok=1 source=prompt context=service/, 'zoom out submit')

// Split command is horizontal top/bottom; frame split is vertical side-by-side.
one(step(10).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'split horizontal request')
one([ step(10).line ], /panes=2 /, 'split panes=2')
one(step(12).reqs, /op=pane .*"action":"max"/, 'pane max request')
one([ step(12).line ], /panes=1 /, 'pane max panes=1')
one(step(13).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'second split horizontal')
one(step(15).reqs, /op=pane .*"action":"close"/, 'pane close request')
one([ step(15).line ], /panes=1 /, 'pane close panes=1')
one(step(16).reqs, /op=pane .*"action":"split","orientation":"vertical"/, 'frame split vertical request')
one(step(17).reqs, /op=pane .*"action":"max"/, 'pane max after frame split')

// parent/open dir existing service request paths.
one(step(18).reqs, new RegExp('op=open-dir .*"path":"' + work + '","replace":true,"reveal":"' + work + '/parser.go"'), 'parent combined open-dir reveal parser.go')
none(step(18).reqs, /op=dir .*"action":"reveal"/, 'parent no redundant legacy reveal')
const escWork = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
one(step(19).reqs, new RegExp('op=open-dir .*"path":"' + escWork + '","replace":true'), 'open dir absolute workspace-root request')

// Query replace via overlay Enter -> service editor query-replace prompt.
one(step(21).overlays, /execute_overlay active=1 kind=execute needle="query replace" count=1 selection=0 command="query replace"/, 'query replace overlay filter')
one(step(22).commands, /host_command kind=execute command="query replace" source=prompt context=service ok=1/, 'query replace run')
one(step(22).events, /window_event .*event=\["command","query-replace"\]/, 'query replace command event')
one(step(23).misc, /service_response .*ok=1/, 'query replace prompt response')
one(step(23).events, /window_event .*event=\["key","Escape"\]/, 'query replace Escape')

// Filter/rank/history: pane matches include the run-line/code other-pane
// commands; history floats pane max to the front of rank 0 only.
const paneResults = 'pane max|pane close|pane next|pane next or split|bottom of pane|dir open other pane|run this code in other pane|run this line in other pane|top of pane'
one(step(24).overlays, /execute_overlay active=1 kind=execute needle="pane" count=9 selection=0 command="pane max" results="pane max\|pane close\|pane next\|pane next or split\|bottom of pane\|dir open other pane\|run this code in other pane\|run this line in other pane\|top of pane"/, 'pane overlay history order')
one(step(25).overlays, /execute_overlay .* selection=1 command="pane close"/, 'key Down select')
one(step(26).overlays, /execute_overlay .* selection=2 command="pane next"/, 'key C-n select')
one(step(27).overlays, /execute_overlay .* selection=3 command="pane next or split"/, 'key C-n to 4th')
one(step(28).overlays, /execute_overlay .* selection=4 command="bottom of pane"/, 'C-n to rank 1')
one(step(29).overlays, /execute_overlay .* selection=3 command="pane next or split"/, 'key Up select')
one(step(30).overlays, /execute_overlay .* selection=2 command="pane next"/, 'key C-p select')
one(step(31).results, /host_prompt_result kind=execute action=cancel command="" ok=1 source=prompt context=service/, 'cancel result')
none(step(31).reqs, /./, 'cancel no request')
none(step(31).events, /./, 'cancel no event')
none(step(31).commands, /./, 'cancel no command')
const seqBefore = (step(30).line.match(/ seq=(\d+)/) || [])[ 1 ]
const seqAfter = (step(31).line.match(/ seq=(\d+)/) || [])[ 1 ]
if (seqBefore !== seqAfter)
  fail('cancel changed seq ' + seqBefore + ' -> ' + seqAfter)

// Backspace/Delete/cursor editing through shared prompt support.
one(step(32).overlays, /needle="pane maxz" count=0 selection=-1 command=""/, 'no match overlay')
one(step(33).overlays, /needle="pane max" count=1 selection=0 command="pane max"/, 'Backspace edit')
for (const [ n, cur ] of [ [ 34, 0 ], [ 35, 1 ], [ 36, 2 ], [ 37, 3 ], [ 38, 4 ] ])
  one(step(n).misc.concat(step(n).prompts), new RegExp('kind=execute .*event='), 'cursor move ' + n)
one(step(34).results.concat(step(34).prompts), /text="pane max"/, 'Home text intact')
one(step(39).overlays, /needle="panemax" count=0 selection=-1 command=""/, 'Delete edit')
one(step(40).overlays, /needle="pane max" count=1 selection=0 command="pane max"/, 'Space insert at cursor')
one(step(41).results, /host_prompt_result kind=execute action=cancel/, 'Escape cancel edit')
none(step(41).reqs, /./, 'Escape cancel no request')
none(step(41).events, /./, 'Escape cancel no event')

// Word-prefix in-order match and rank ordering with history.
one(step(42).overlays, /needle="f s" count=2 selection=0 command="frame split" results="frame split\|page forward or self insert"/, 'in-order word match f s')
one(step(44).overlays, /execute_overlay .*needle="split" count=4 selection=0 command="split" results="split\|split frame\|frame split\|pane next or split"/, 'rank 0 before rank 1 history')

// Select by name/index, script submit/next/prev, history latest.
one(step(46).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'split before select')
one(step(48).overlays, /execute_overlay .*selection=1 command="pane close"/, 'select pane close by name')
one(step(49).commands, /host_command kind=execute command="pane close" source=prompt context=service ok=1/, 'submit runs selected')
one(step(49).reqs, /op=pane .*"action":"close"/, 'submit pane close request')
one([ step(49).line ], /panes=1 /, 'submit pane close panes=1')
one(step(50).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'split for select index')
one(step(51).overlays, /execute_overlay .*needle="pane" count=9 selection=0 command="pane close" results="pane close\|pane max\|pane next\|pane next or split\|bottom of pane\|dir open other pane\|run this code in other pane\|run this line in other pane\|top of pane"/, 'history newest pane close first')
one(step(52).overlays, /execute_overlay .*selection=0 command="pane close"/, 'select index 0')
one(step(53).overlays, /execute_overlay .*selection=0 command="pane close"/, 'script prev clamp first')
one(step(54).overlays, /execute_overlay .*selection=1 command="pane max"/, 'script next')
one(step(55).results, /host_prompt_result kind=execute action=cancel/, 'script cancel')
none(step(55).reqs, /./, 'script cancel no request')

// Open file command opens service host open-file prompt; Escape cancels no request.
one(step(56).overlays, /execute_overlay .*needle="open file" count=1 selection=0 command="open file"/, 'open file overlay')
one(step(57).results, /host_prompt_result kind=execute action=submit command="open file" ok=1 source=prompt context=service/, 'open file submit')
one(step(57).prompts, /host_prompt active=1 kind=open-file .*event=open/, 'open file prompt open')
none(step(57).reqs, /./, 'open file prompt no request')
one(step(58).prompts, /host_prompt active=1 kind=open-file .*event=cancel/, 'open file prompt cancel')
none(step(58).reqs, /./, 'open file prompt cancel no request')

// A-x opens execute; A-x alias opens execute; Escape cancels.
one(step(59).prompts, /host_prompt active=1 kind=execute .*event=open/, 'A-x opens execute')
one(step(59).overlays, /execute_overlay active=1 kind=execute needle="" count=/, 'A-x overlay list')
one(step(60).results, /host_prompt_result kind=execute action=cancel/, 'A-x Escape cancel')
one(step(61).prompts, /host_prompt active=1 kind=execute .*event=open/, 'A-x alias opens execute')
one(step(62).results, /host_prompt_result kind=execute action=cancel/, 'A-x Escape cancel')

// Focused Dir commands work; wrong-context Code command no request/seq bump.
one(step(64).reqs, /op=dir .*"action":"refresh"/, 'dir refresh command')
one(step(64).commands, /host_command kind=execute command="dir refresh" source=direct context=service ok=1/, 'dir refresh log')
one(step(65).reqs, /op=dir .*"action":"sort","value":"time"/, 'dir sort time command')
one(step(66).reqs, /op=dir .*"action":"sort","value":"name"/, 'dir sort name command')
one(step(67).commands, /host_command kind=execute command="code row next" source=direct context=service ok=0 result=context_mismatch/, 'Code command on Dir mismatch')
none(step(67).reqs, /./, 'Code command on Dir no request')
none(step(67).events, /./, 'Code command on Dir no event')
const seqDir0 = (step(66).line.match(/ seq=(\d+)/) || [])[ 1 ]
const seqDir1 = (step(67).line.match(/ seq=(\d+)/) || [])[ 1 ]
if (seqDir0 !== seqDir1)
  fail('Dir mismatch changed seq ' + seqDir0 + ' -> ' + seqDir1)
one(step(68).prompts, /host_prompt active=1 kind=dir-filter .*event=open/, 'dir filter command prompt')
one(step(69).prompts, /host_prompt active=1 kind=dir-filter .*event=cancel/, 'dir filter Escape cancel')
none(step(69).reqs, /./, 'dir filter cancel no request')
one(step(71).commands, /host_command kind=execute command="dir refresh" source=direct context=service ok=0 result=context_mismatch/, 'Dir command on editable mismatch')
none(step(71).reqs, /./, 'Dir command on editable no request')
one(step(72).commands, /host_command kind=execute command="code row next" source=direct context=service ok=0 result=context_mismatch/, 'Code command on editable mismatch')
none(step(72).reqs, /./, 'Code command on editable no request')
one(step(73).prompts, /host_prompt active=1 kind=open-file .*event=open/, 'direct open file opens prompt')
one(step(74).prompts, /host_prompt active=1 kind=open-file .*event=cancel/, 'direct open file Escape')
none(step(74).reqs, /./, 'direct open file no request')
one(step(75).commands, /host_command kind=execute command="search forward" source=direct context=service ok=1/, 'direct search forward')
one(step(75).events, /window_event .*event=\["key","C-s"\]/, 'search forward key event')
one(step(76).misc, /service_response .*ok=1/, 'search forward cancel response')
if (paneResults.indexOf('|') < 0)
  fail('bad paneResults')

// Pane-local execute UI in split panes: right pane overlay, switch pane moves
// it to the left pane and changes filtering, pointer click runs a result.
const paneMap = new Map()
for (const l of step(79).panes) {
  const m = l.match(/ pane=(\S+) .* x=(\d+) y=(\d+) cols=(\d+) rows=(\d+) .* active=(\d+)$/)
  if (m && !paneMap.has(m[1]))
    paneMap.set(m[1], { id: m[1], x: Number(m[2]), y: Number(m[3]), cols: Number(m[4]), rows: Number(m[5]), active: m[6] === '1' })
}
const splitPanes = [ ...paneMap.values() ].sort((a, b) => a.x - b.x)
if (splitPanes.length !== 2)
  fail('split setup expected 2 panes: ' + JSON.stringify(splitPanes))
const leftPane = splitPanes[0]
const rightPane = splitPanes[1]
if (!rightPane.active || leftPane.active)
  fail('split active pane not right/new pane: ' + JSON.stringify(splitPanes))
function overlayGeom(line) {
  const m = line.match(/ pane=(\S+) x=(\d+) y=(\d+) w=(\d+) h=(\d+) /)
  if (!m)
    fail('execute overlay pane geometry missing: ' + line)
  return { pane: m[1], x: Number(m[2]), y: Number(m[3]), w: Number(m[4]), h: Number(m[5]) }
}
one(step(81).overlays, new RegExp('execute_overlay active=1 kind=execute needle="save" count=4 selection=0 command="save" results="save\\|save and exit\\|save and relaunch\\|save as" pane=' + rightPane.id + ' .* event=edit mode=editable$'), 'right pane editable overlay geometry/mode')
const g80 = overlayGeom(step(81).overlays[step(81).overlays.length - 1])
if (!(g80.x > 0 && g80.x + g80.w <= 800 && g80.y > 20 && g80.h > 0))
  fail('right pane overlay geometry out of pane/behind chrome: ' + JSON.stringify(g80))
one(step(83).overlays, new RegExp('execute_overlay active=1 kind=execute needle="save" count=2 selection=0 command="save and exit" results="save and exit\\|save and relaunch" pane=' + leftPane.id + ' .* event=edit mode=dir$'), 'switched left pane Dir overlay geometry/mode')
const g82 = overlayGeom(step(83).overlays[step(83).overlays.length - 1])
if (!(g82.pane === leftPane.id && g82.x < g80.x && g82.x + g82.w <= g80.x))
  fail('left pane overlay did not relocate/clip left of right pane: ' + JSON.stringify([ g82, g80 ]))
if (g82.y !== g80.y || g82.h !== g80.h || g82.w <= 0 || g80.w <= 0)
  fail('split pane-local overlay height/size mismatch: ' + JSON.stringify([ g82, g80 ]))
one(step(85).overlays, new RegExp('execute_overlay active=1 kind=execute needle="save" count=2 selection=0 command="save and exit" results="save and exit\\|save and relaunch" pane=' + leftPane.id + ' .* event=cancel mode=dir$'), 'left pane Escape cancel geometry/mode')
one(step(89).overlays, new RegExp('execute_overlay .*selection=0 command="open file" .* pane=' + rightPane.id + ' .* event=select mode=editable$'), 'pointer click selects row in active pane')
one(step(89).commands, /host_command kind=execute command="open file" source=pointer context=service ok=1 result=ok .*mode=editable$/, 'pointer click executes row command')
one(step(89).results, /host_prompt_result kind=execute action=submit command="open file" ok=1 source=pointer context=service result=ok$/, 'pointer click submit result')
one(step(89).prompts, /host_prompt active=1 kind=open-file .*event=open$/, 'pointer click open-file prompt')
one(step(90).prompts, /host_prompt active=1 kind=open-file .*event=cancel$/, 'pointer click follow-up Escape cancels prompt')
console.log('  m7t14 service command/overlay assertions PASS')
NODE
check_ppm_ink "$M7T14_STEPS/step-20.ppm" 800 400 100
check_ppm_ink "$M7T14_STEPS/step-24.ppm" 800 400 100
check_ppm_ink "$M7T14_STEPS/step-25.ppm" 800 400 100
check_ppm_ink "$M7T14_STEPS/step-42.ppm" 800 400 100
check_ppm_ink "$M7T14_STEPS/step-59.ppm" 800 400 100
check_ppm_ink "$M7T14_DIR/m7t14.ppm" 800 400 100
if cmp -s "$M7T14_STEPS/step-24.ppm" "$M7T14_STEPS/step-25.ppm"; then
  echo "test: M7-T14 PPM selection highlight unchanged (24 -> 25)" >&2
  exit 1
fi
if cmp -s "$M7T14_STEPS/step-20.ppm" "$M7T14_STEPS/step-24.ppm"; then
  echo "test: M7-T14 PPM execute overlay unchanged (20 -> 24)" >&2
  exit 1
fi
if cmp -s "$M7T14_STEPS/step-24.ppm" "$M7T14_STEPS/step-31.ppm"; then
  echo "test: M7-T14 PPM cancel did not restore view (24 -> 31)" >&2
  exit 1
fi

# Pane-local execute UI PPM probes in the split-pane steps 79..85:
# other pane and tab chrome stay visible, overlay fill/border/focus border are
# clipped to the active pane, and switching panes moves the overlay.
M7T14_STEPS="$M7T14_STEPS" M7T14_DIR="$M7T14_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const stepsDir = process.env.M7T14_STEPS
const dir = process.env.M7T14_DIR
function fail(msg) { console.error('test: M7-T14 ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
const lines = fs.readFileSync(path.join(dir, 'run.out'), 'utf8').split('\n')
const overlaysByStep = {}
const panesByStep = {}
let vp = null
let pendingOverlay = ''
let pendingPanes = []
for (const line of lines) {
  if (line.startsWith('info viewport ')) {
    const m = line.match(/scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
    if (m)
      vp = { scale: Number(m[1]), cell: Number(m[2]), line_h: Number(m[3]),
             content_top: Number(m[4]), status_top: Number(m[5]) }
  }
  else if (line.startsWith('info execute_overlay ')) pendingOverlay = line
  else if (line.startsWith('info service_pane ')) pendingPanes.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+) /)
    if (m) {
      if (pendingOverlay) overlaysByStep[ Number(m[1]) ] = pendingOverlay
      pendingOverlay = ''
      if (pendingPanes.length) panesByStep[ Number(m[1]) ] = pendingPanes
      pendingPanes = []
    }
  }
}
if (!vp) fail('missing viewport log for pane focus chrome probes')
const marginPx = 8 * vp.scale
const focusTopH = Math.max(1, Math.round(16 * 0.2 * vp.scale))
function panesOf(n) {
  const byId = new Map()
  for (const l of panesByStep[ n ] || []) {
    const m = l.match(/ pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) .* active=(\d+)$/)
    if (!m) fail('bad service_pane log at step ' + n + ': ' + l)
    const p = { id: m[1], x: Number(m[2]), y: Number(m[3]), cols: Number(m[4]),
                rows: Number(m[5]), active: m[6] === '1' }
    p.x0 = marginPx + Math.round(p.x * vp.cell)
    p.x1 = marginPx + Math.round((p.x + p.cols) * vp.cell)
    p.y0 = vp.content_top + p.y * vp.line_h
    p.y1 = vp.content_top + (p.y + p.rows) * vp.line_h
    byId.set(p.id, p)
  }
  const out = [ ...byId.values() ]
  if (!out.length) fail('missing pane logs at step ' + n)
  return out
}
function onlyActive(n) {
  const ps = panesOf(n).filter(p => p.active)
  if (ps.length !== 1) fail('expected one active pane at step ' + n + ': ' + JSON.stringify(panesOf(n)))
  return ps[0]
}
function assertFocusedTopBar(im, p, label) {
  for (let y = p.y0; y < p.y0 + focusTopH; y++)
    for (let x = p.x0; x < p.x1; x++) {
      if (!eq(px(im, x, y), blue))
        fail(label + ' focused pane top focus bar missing at ' + x + ',' + y +
             ' want ' + blue + ' got ' + px(im, x, y))
    }
}
function unfocusedTopBlue(im, p) {
  return count(im, blue, p.x0, p.y0, p.x1, p.y0 + focusTopH)
}
const overlay80 = overlaysByStep[ 81 ] || ''
const overlay82 = overlaysByStep[ 83 ] || ''
function geom(line, label) {
  if (!line) fail('missing ' + label + ' execute overlay log')
  const m = line.match(/ pane=(\S+) x=(\d+) y=(\d+) w=(\d+) h=(\d+) /)
  if (!m) fail('missing ' + label + ' geometry: ' + line)
  return { pane: m[1], x: Number(m[2]), y: Number(m[3]), w: Number(m[4]), h: Number(m[5]) }
}
const gR = geom(overlay80, 'step81')
const gL = geom(overlay82, 'step83')
const step = n => readPPM(path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm'))
const s78 = step(79)
const s80 = step(81)
const s82 = step(83)
const darkBg = [ 0, 43, 54 ]
const overlayBg = [ 21, 65, 75 ]
const blue = [ 38, 139, 210 ]
const topBarBottom = Math.floor(gR.y / 2)
if (topBarBottom <= 0)
  fail('bad split overlay y ' + gR.y)
// Other pane remains visible below the top status bar: whole left region
// (tab strip + content) is byte-identical to the pre-overlay split frame.
for (let y = topBarBottom; y < s78.h; y++) {
  for (let x = 0; x < gR.x - 1; x++) {
    if (!eq(px(s78, x, y), px(s80, x, y)))
      fail('left pane changed under right-pane overlay at ' + x + ',' + y)
  }
}
// Right pane tab chrome above the content rectangle stays visible/unchanged.
for (let y = topBarBottom; y < gR.y; y++) {
  for (let x = gR.x - 1; x < s78.w; x++) {
    if (!eq(px(s78, x, y), px(s80, x, y)))
      fail('right pane tab chrome changed above overlay at ' + x + ',' + y)
  }
}
if (eq(px(s80, gR.x - 1, gR.y + 5), blue))
  fail('right pane unexpected blue left focus border under execute overlay')
if (!eq(px(s80, gR.x + gR.w - 10, gR.y + gR.h - 10), overlayBg))
  fail('right pane execute overlay fill missing at bottom-right')
const rightFill80 = count(s80, overlayBg, gR.x + 2, gR.y + 2, gR.x + gR.w - 2, gR.y + gR.h - 2)
if (rightFill80 < 20000)
  fail('right pane execute overlay fill too small: ' + rightFill80)
// After switching to the left pane, the overlay fills the left pane only;
// the right pane (old overlay area) returns to visible buffer background.
if (!eq(px(s82, gL.x + gL.w - 10, gL.y + gL.h - 10), overlayBg))
  fail('left pane execute overlay fill missing at bottom-right')
if (eq(px(s82, gL.x - 1, gL.y + 5), blue))
  fail('left pane unexpected blue left focus border under execute overlay')
const leftFill82 = count(s82, overlayBg, gL.x + 2, gL.y + 2, gL.x + gL.w - 2, gL.y + gL.h - 2)
if (leftFill82 < 20000)
  fail('left pane execute overlay fill too small: ' + leftFill82)
if (!eq(px(s82, gR.x + gR.w - 10, gR.y + gR.h - 10), darkBg))
  fail('right pane did not return to buffer background after pane switch')
const rightFill82 = count(s82, overlayBg, gR.x + 2, gR.y + 2, gR.x + gR.w - 2, gR.y + gR.h - 2)
if (rightFill82 >= rightFill80 / 2)
  fail('right pane still covered by overlay fill after pane switch: ' + rightFill82 + ' vs ' + rightFill80)

// Trich current-pane top nb0 bar: single-pane step 2, vertical split step 79
// (right focused), step 81 (overlay still keeps right top bar), swap to left
// at step 83 (bar moves, old right pane loses it), and horizontal split step 13.
const s2 = step(2)
assertFocusedTopBar(s2, onlyActive(2), 'step2 single pane')
const verticalPanes = panesOf(79)
if (verticalPanes.length !== 2)
  fail('step79 expected two split panes: ' + JSON.stringify(verticalPanes))
const vRight = verticalPanes.find(p => p.active)
const vLeft = verticalPanes.find(p => !p.active)
if (!vRight || !vLeft || vRight.x0 <= vLeft.x0)
  fail('step79 vertical split active/non-active geometry wrong: ' + JSON.stringify(verticalPanes))
assertFocusedTopBar(s78, vRight, 'step79 vertical split')
if (unfocusedTopBlue(s78, vLeft) !== 0)
  fail('step79 unfocused pane has top focus bar blue pixels: ' + unfocusedTopBlue(s78, vLeft))
assertFocusedTopBar(s80, vRight, 'step81 overlay')
if (unfocusedTopBlue(s80, vLeft) !== 0)
  fail('step81 unfocused pane top bar appeared under right overlay')
assertFocusedTopBar(s82, vLeft, 'step83 focused left pane')
if (unfocusedTopBlue(s82, vRight) !== 0)
  fail('step83 old focused right pane kept top focus bar: ' + unfocusedTopBlue(s82, vRight))
const s13 = step(13)
const horizontalPanes = panesOf(13)
if (horizontalPanes.length !== 2)
  fail('step13 expected two horizontal panes: ' + JSON.stringify(horizontalPanes))
const hActive = horizontalPanes.find(p => p.active)
const hInactive = horizontalPanes.find(p => !p.active)
if (!hActive || !hInactive || hActive.y0 <= hInactive.y0)
  fail('step13 horizontal split active/non-active geometry wrong: ' + JSON.stringify(horizontalPanes))
assertFocusedTopBar(s13, hActive, 'step13 horizontal split')
if (unfocusedTopBlue(s13, hInactive) !== 0)
  fail('step13 unfocused top pane has top focus bar blue pixels: ' + unfocusedTopBlue(s13, hInactive))
console.log('  m7t14 pane-local split PPM probes PASS')
console.log('  m7t14 focused pane top focus bar single/split/overlay PPM probes PASS')
NODE

# Core-mode execute overlay (window UI only) via --send-key A-x/A-x.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 400 \
  --send-key A-x --send-key p --send-key a --send-key n --send-key e \
  --ppm "$M7T14_DIR/core-overlay.ppm" \
  >"$M7T14_DIR/core-overlay.out" 2>"$M7T14_DIR/core-overlay.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T14 core overlay host exited $rc" >&2
  cat "$M7T14_DIR/core-overlay.out" "$M7T14_DIR/core-overlay.err" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=execute ' "$M7T14_DIR/core-overlay.out" || {
  echo "test: M7-T14 core A-x did not open execute overlay" >&2
  cat "$M7T14_DIR/core-overlay.out" >&2 || true
  exit 1
}
grep -q '^info execute_overlay .*kind=execute needle="pane" count=7 selection=0 command="pane close"' "$M7T14_DIR/core-overlay.out" || {
  echo "test: M7-T14 core execute filter missing" >&2
  grep 'execute_overlay' "$M7T14_DIR/core-overlay.out" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 400 \
  --send-key A-x --send-key p --send-key a --send-key n --send-key e \
  --send-key Escape --ppm "$M7T14_DIR/core-cancel.ppm" \
  >"$M7T14_DIR/core-cancel.out" 2>"$M7T14_DIR/core-cancel.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T14 core cancel host exited $rc" >&2
  cat "$M7T14_DIR/core-cancel.out" "$M7T14_DIR/core-cancel.err" >&2 || true
  exit 1
}
grep -q '^info host_prompt_result kind=execute action=cancel command="" ok=1 source=prompt context=core result=cancel$' "$M7T14_DIR/core-cancel.out" || {
  echo "test: M7-T14 core Escape cancel result missing" >&2
  grep 'host_prompt_result' "$M7T14_DIR/core-cancel.out" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 400 \
  --send-key A-x --send-key z --send-key o --send-key o --send-key m \
  --send-key Space --send-key i --send-key n --send-key Enter \
  --ppm "$M7T14_DIR/core-zoom.ppm" \
  >"$M7T14_DIR/core-zoom.out" 2>"$M7T14_DIR/core-zoom.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T14 core zoom host exited $rc" >&2
  cat "$M7T14_DIR/core-zoom.out" "$M7T14_DIR/core-zoom.err" >&2 || true
  exit 1
}
grep -q '^info host_zoom size_px=17 offset=in' "$M7T14_DIR/core-zoom.out" || {
  echo "test: M7-T14 core zoom command did not zoom" >&2
  cat "$M7T14_DIR/core-zoom.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="zoom in" source=prompt context=core ok=1 result=ok' "$M7T14_DIR/core-zoom.out" || {
  echo "test: M7-T14 core A-x zoom command log missing" >&2
  grep 'host_command' "$M7T14_DIR/core-zoom.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_result kind=execute action=submit command="zoom in" ok=1 source=prompt context=core result=ok$' "$M7T14_DIR/core-zoom.out" || {
  echo "test: M7-T14 core zoom prompt result missing" >&2
  grep 'host_prompt_result' "$M7T14_DIR/core-zoom.out" >&2 || true
  exit 1
}
check_ppm_ink "$M7T14_DIR/core-overlay.ppm" 800 400 100
check_ppm_ink "$M7T14_DIR/core-cancel.ppm" 800 400 100
check_ppm_ink "$M7T14_DIR/core-zoom.ppm" 800 400 100
if cmp -s "$M7T14_DIR/core-overlay.ppm" "$M7T14_DIR/core-cancel.ppm"; then
  echo "test: M7-T14 core overlay PPM unchanged after cancel" >&2
  exit 1
fi

# Token must not appear in logs/output/workspace.
if grep -Fq "$M7T14_TOKEN_VALUE" "$M7T14_DIR"/*.out "$M7T14_DIR"/*.err \
   "$M7T14_DIR"/svc.* "$M7T14_WORK"/*.txt "$M7T14_WORK"/parser.go \
   "$M7T14_WORK"/sub/util.go 2>/dev/null; then
  echo "test: M7-T14 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T14 context died after host detach" >&2
  exit 1
}
cat >"$M7T14_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T14_SOCK" --token-file "$M7T14_TOKEN" --role command \
  --session ses_m7t14_quit <"$M7T14_DIR/quit.jsonl" \
  >"$M7T14_DIR/quit.out" 2>"$M7T14_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T14 service quit exit want 0 got $rc" >&2
  cat "$M7T14_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T14_SOCK" ] && [ ! -e "$M7T14_TOKEN" ] || {
  echo "test: M7-T14 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T14 host command registry/A-x execute/script/matching/context/PPM/token under Weston"

