#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 106. Add tab (C-t / add tab): legacy + windowed host coverage for duplicate
#      tabs of the same shared editable buffer/view, Dir view identity, key/
#      script/command paths, A-N switch by tab_index, click-tab selection,
#      add from 0-tab area, closing every tab including the last (0 tabs,
#      hidden tab bar), close one duplicate tab individually, service layout
#      snapshot, tab-strip PPM evidence, command/describe-key metadata and
#      token non-leak.

AAT_DIR="$TMP/addtab"
AAT_RUNTIME="$AAT_DIR/runtime"
AAT_WORK="$AAT_DIR/work"
AAT_SOCK="$AAT_RUNTIME/context.sock"
AAT_TOKEN="$AAT_RUNTIME/token"
AAT_STEPS="$AAT_DIR/steps"
AAT_FIXTURE="$AAT_DIR/empty.events.jsonl"
mkdir -p "$AAT_RUNTIME" "$AAT_WORK" "$AAT_STEPS"
chmod 700 "$AAT_RUNTIME"
printf 'alpha\n' >"$AAT_WORK/a.txt"
printf 'beta\n' >"$AAT_WORK/b.txt"
printf '{"type":"server.connected","data":{}}\n' >"$AAT_FIXTURE"

start_aat_service() {
  aat_runtime=$1
  aat_sock="$aat_runtime/context.sock"
  aat_token="$aat_runtime/token"
  AAT_SOCK="$aat_sock"
  AAT_TOKEN="$aat_token"
  mkdir -p "$aat_runtime"
  chmod 700 "$aat_runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$aat_runtime" \
    --work "$AAT_WORK" --context-id "ctx-host-addtab-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$AAT_FIXTURE" \
    >"$AAT_DIR/svc-$(basename "$aat_runtime").out" \
    2>"$AAT_DIR/svc-$(basename "$aat_runtime").err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$aat_sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 106 service exited early" >&2
      cat "$AAT_DIR/svc-$(basename "$aat_runtime").err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$aat_sock" ] || {
    echo "test: 106 context socket did not appear" >&2
    cat "$AAT_DIR/svc-$(basename "$aat_runtime").err" >&2 || true
    exit 1
  }
}

run_aat_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$AAT_SOCK" --token-file "$AAT_TOKEN" \
    --role edit --work "$AAT_WORK" --exit-after-ready --script "$script" \
    --ppm "$AAT_DIR/$name.ppm" --width 800 --height 400 \
    "$@" >"$AAT_DIR/$name.out" 2>"$AAT_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 106 host $name exited $rc" >&2
    cat "$AAT_DIR/$name.out" "$AAT_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AAT_DIR/$name.err" || {
    echo "test: 106 host $name missing ready stage" >&2
    cat "$AAT_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$AAT_DIR/$name.out"; then
    echo "test: 106 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$AAT_DIR/$name.out" >&2 || true
    exit 1
  fi
}

query_aat_view() {
  qname=$1
  printf '{"op":"view"}\n' | node "$AGENT_CLI" --socket "$AAT_SOCK" \
    --token-file "$AAT_TOKEN" --role command \
    >"$AAT_DIR/$qname.view.json" 2>"$AAT_DIR/$qname.view.err"
}

start_aat_service "$AAT_RUNTIME"
AAT_TOKEN_VALUE=$(cat "$AAT_TOKEN")

cat >"$AAT_DIR/editable-add.txt" <<'SCRIPT'
key C-t
command run add tab
key C-h
key k
key C-t
open-file a.txt 1 1
text SHARED-
key C-t
text AFTER
key C-t
command run add tab
tab add
SCRIPT
run_aat_host editable-add "$AAT_DIR/editable-add.txt" \
  --ppm-step-dir "$AAT_STEPS/editable-add"
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.AAT_DIR + '/editable-add.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], tabs: [], cmds: [], descs: [], lists: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) cur.reqs.push(line)
  else if (line.startsWith('info host_tab_action ')) cur.tabs.push(line)
  else if (line.startsWith('info host_command kind=')) cur.cmds.push(line)
  else if (line.startsWith('info describe_key ')) cur.descs.push(line)
  else if (line.startsWith('info host_command_list ')) cur.lists.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[1]) ] = { line, ...cur }
      cur = { reqs: [], tabs: [], cmds: [], descs: [], lists: [] }
    }
  }
}
function fail(msg) { console.error('test: 106 editable-add ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function st(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
for (let n = 1; n <= 12; n++)
  if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response_ok mismatch: ' + (steps[n] && steps[n].line))
// Empty 0-tab area C-t / command add tab each create a fresh scratch tab with
// fresh tab/pane ids and restore the visible tab bar.
one(st(1).tabs, /^info host_tab_action action=add ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'C-t empty add log')
one(st(1).reqs, /op=tab .*fields="action":"add"$/, 'C-t empty add request')
one(st(1).tabs, /^info host_tab_action /, 'C-t empty add tab log')
one(st(2).cmds, /host_command kind=execute command="add tab" source=direct context=service ok=1 result=ok/, 'empty add tab command ok')
one(st(2).reqs, /op=tab .*fields="action":"add"$/, 'empty add tab command request')
// Describe-key for C-t includes add tab metadata.
one(st(5).descs, /^info describe_key key="C-t" command="add tab" desc="Add a new tab showing the current buffer" context="service" .*found=1$/, 'describe-key C-t')
// C-t key, command and direct script tab add each send an additive tab add request.
one(st(8).reqs, /op=tab .*fields="action":"add"$/, 'C-t key add request')
one(st(8).tabs, /^info host_tab_action action=add ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'C-t key add log')
one(st(10).reqs, /op=tab .*fields="action":"add"$/, 'second C-t add request')
one(st(11).cmds, /host_command kind=execute command="add tab" source=direct context=service ok=1 result=ok/, 'add tab command ok')
one(st(11).reqs, /op=tab .*fields="action":"add"$/, 'command add tab request')
one(st(12).reqs, /op=tab .*fields="action":"add"$/, 'script tab add request')
NODE
# The command-list check is easier against the full log (script does not run
# `command list`, so check describe/metadata via a separate tiny host script).
cat >"$AAT_DIR/metadata.txt" <<'SCRIPT'
open-file a.txt 1 1
command list
key C-h
key c
text add tab
key Enter
describe-command status
describe-command close
SCRIPT
run_aat_host metadata "$AAT_DIR/metadata.txt"
# The metadata host opened/closed the persistent Describe Cmd builtin in the
# active duplicate tab (normal close-buffer leaves the focused tab empty and
# drops it); re-add the duplicate tab so the shared layout check below sees
# the five editable duplicates created by the first host.
printf '{"op":"raw","request":{"op":"tab","action":"add"}}\n' | \
  node "$AGENT_CLI" --socket "$AAT_SOCK" --token-file "$AAT_TOKEN" --role edit \
  --session ses_aat_restore_tab >"$AAT_DIR/restore-tab.out" 2>"$AAT_DIR/restore-tab.err"
grep -q '^info host_command_list .* name="add tab" key="C-t" contexts=service description="Add a new tab showing the current buffer" modes=global$' \
  "$AAT_DIR/metadata.out" || {
  echo "test: 106 add tab command metadata missing" >&2
  grep 'host_command_list.*add tab' "$AAT_DIR/metadata.out" >&2 || true
  exit 1
}
grep -q '^info describe_command_status active=1 .*command="add tab"' \
  "$AAT_DIR/metadata.out" || {
  echo "test: 106 describe command add tab missing" >&2
  grep 'describe_command' "$AAT_DIR/metadata.out" | tail -6 >&2 || true
  exit 1
}

# Host1 added 2 scratch tabs from the empty 0-tab area, then a.txt and 4 more
# duplicate a.txt tabs all on the single shared editable a.txt view; check the
# service layout snapshot and buffer.
query_aat_view after-add
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 layout after-add ' + msg); process.exit(1) }
const res = JSON.parse(fs.readFileSync(dir + '/after-add.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('view request failed: ' + JSON.stringify(res))
const v = res.view
const root = v.layout.root
const tabs = v.layout.tabs || []
if (tabs.length !== 7) fail('expected 2 scratch + 5 a.txt area tabs, got ' + tabs.length)
const scratchView = tabs[0].view
const viewId = tabs[2].view
if (!scratchView || !viewId || scratchView === viewId) fail('scratch/a view ids mismatch')
if (!tabs.slice(0, 2).every(t => t.view === scratchView && t.kind === 'editable' && t.title === '*scratch*'))
  fail('0-tab add tabs did not share scratch view identity: ' + JSON.stringify(tabs))
if (!tabs.slice(2).every(t => t.view === viewId && t.kind === 'editable' && t.title === 'a.txt'))
  fail('a.txt area tabs do not share editable view identity: ' + JSON.stringify(tabs))
if (v.layout.active_tab !== tabs[6].id || v.layout.active_tab_index !== 6)
  fail('active duplicate area tab index mismatch: active=' + v.layout.active_tab +
    ' index=' + v.layout.active_tab_index)
if (root.tabs !== undefined || root.active_tab !== undefined ||
    root.active_tab_index !== undefined || root.view !== viewId)
  fail('active area layout root still carries per-pane tabs or wrong view: ' + JSON.stringify(root))
const av = v.views.find(x => x.id === viewId)
const sv = v.views.find(x => x.id === scratchView)
if (v.views.length !== 2 || v.layout.focus !== viewId || !av || !sv ||
    !av.buffer || !sv.buffer)
  fail('duplicate/scratch tabs created wrong service views: ' + JSON.stringify(v.views.map(x => x.id)))
const b = av.buffer
if (!b || b.text !== 'SHARED-AFTERalpha\n' || b.modified !== true)
  fail('shared buffer edit/unsaved state mismatch: ' + JSON.stringify(b))
if (sv.buffer.text !== '' || sv.buffer.modified !== false)
  fail('scratch buffer state mismatch: ' + JSON.stringify(sv.buffer))
console.log('  layout after add: 2 scratch + 5 a.txt tabs view=' + viewId +
  ' active_index=6 shared_text=ok')
NODE

# Host2 switches tabs individually by A-2/A-5/prev/next/A-1, clicks a
# duplicate tab, and closes two duplicate tabs one at a time.
cat >"$AAT_DIR/switch-close.txt" <<'SCRIPT'
key A-2
key A-5
key C-x
key C-p
command run next tab
key A-1
click-tab 3
command run close tab
command run close tab
SCRIPT
run_aat_host switch-close "$AAT_DIR/switch-close.txt" \
  --ppm-step-dir "$AAT_STEPS/switch-close"
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.AAT_DIR + '/switch-close.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], tabs: [], cmds: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) cur.reqs.push(line)
  else if (line.startsWith('info host_tab_action ')) cur.tabs.push(line)
  else if (line.startsWith('info host_command kind=')) cur.cmds.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[1]) ] = { line, ...cur }
      cur = { reqs: [], tabs: [], cmds: [] }
    }
  }
}
function fail(msg) { console.error('test: 106 switch-close ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function st(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
for (let n = 1; n <= 9; n++)
  if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response fail')
one(st(1).reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'A-2 area tab select')
one(st(2).reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'A-5 area tab select')
one(st(4).reqs, /op=tab .*fields="action":"prev"$/, 'C-x C-p prev duplicate')
one(st(5).cmds, /host_command kind=execute command="next tab" source=direct context=service ok=1 result=ok/, 'next tab command')
one(st(5).reqs, /op=tab .*fields="action":"next"$/, 'next tab duplicate request')
one(st(6).reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'A-1 area tab select')
one(st(7).reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'click-tab area tab select')
one(st(8).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close active area tab')
one(st(8).tabs, /^info host_tab_action action=close ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'close duplicate tab log')
one(st(9).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close second area tab')
NODE
query_aat_view after-switch
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 layout after-switch ' + msg); process.exit(1) }
const res = JSON.parse(fs.readFileSync(dir + '/after-switch.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('view failed')
const v = res.view
const root = v.layout.root
const tabs = v.layout.tabs || []
if (tabs.length !== 5) fail('expected 5 area tabs after two a.txt closes (2 scratch + 3 a.txt), got ' + tabs.length)
const scratchView = tabs[0].view
const aView = tabs[2].view
if (!tabs.slice(0, 2).every(t => t.view === scratchView && t.kind === 'editable' && t.title === '*scratch*'))
  fail('remaining scratch tabs lost shared view: ' + JSON.stringify(tabs))
if (!tabs.slice(2).every(t => t.view === aView && t.kind === 'editable' && t.title === 'a.txt'))
  fail('remaining a.txt area tabs lost shared view: ' + JSON.stringify(tabs))
if (v.layout.active_tab_index !== 3) fail('active index after closes = ' + v.layout.active_tab_index + ', want 3')
if (v.views.length !== 2) fail('views changed across switch/close: ' + JSON.stringify(v.views.map(x => x.id)))
const av = v.views.find(x => x.id === aView)
if (!av || av.buffer.text !== 'SHARED-AFTERalpha\n' || av.buffer.modified !== true)
  fail('shared buffer changed across switches/close: ' + JSON.stringify(v.views))
console.log('  layout after switch/close: 2 scratch + 3 a.txt tabs active_index=3 shared_text=ok')
NODE

# Host3 closes every remaining tab one by one through the last tab: the 0-tab
# area hides the tab bar with no reserved row, then opening a Dir tab from 0
# tabs creates the first tab and shows the bar again; C-t duplicates preserve
# one listing view identity.
cat >"$AAT_DIR/close-all.txt" <<'SCRIPT'
key A-1
command run close tab
command run close tab
command run close tab
command run close tab
command run close tab
command run close tab
SCRIPT
run_aat_host close-all "$AAT_DIR/close-all.txt" \
  --ppm-step-dir "$AAT_STEPS/close-all"
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.AAT_DIR + '/close-all.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], tabs: [], bars: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) cur.reqs.push(line)
  else if (line.startsWith('info host_tab_action ')) cur.tabs.push(line)
  else if (line.startsWith('info host_tab_bar ')) cur.bars.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[1]) ] = { line, ...cur }
      cur = { reqs: [], tabs: [], bars: [] }
    }
  }
}
function fail(msg) { console.error('test: 106 close-all ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function st(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
for (let n = 1; n <= 7; n++)
  if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response fail')
for (let n = 2; n <= 6; n++) {
  one(st(n).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close tab request step ' + n)
  one(st(n).tabs, /^info host_tab_action action=close ok=1 pane=pane-\d+ .*no_mutation=0$/, 'close tab ok log step ' + n)
}
for (let n = 2; n <= 5; n++)
  one(st(n).bars, /^info host_tab_bar event=ok action=close visible=1 tabs=[1-4] active_tab_index=\d+ /, 'visible bar after non-last close step ' + n)
one(st(6).tabs, /^info host_tab_action action=close ok=1 pane=pane-\d+ view= no_mutation=0$/, 'last tab close ok log')
one(st(6).bars, /^info host_tab_bar event=ok action=close visible=0 tabs=0 active_tab_index=-1 /, 'hidden bar after last close')
if (st(6).tabs.some(l => /reason=last_tab/.test(l)) || st(6).bars.some(l => /visible=1/.test(l)))
  fail('last tab close still refused or reported a visible bar')
if (st(7).reqs.some(l => /op=tab /.test(l)))
  fail('repeat close on 0-tab area sent a tab request')
one(st(7).tabs, /^info host_tab_action action=close ok=0 reason=no_tab no_mutation=1$/, '0-tab repeat close no-op log')
one(st(7).bars, /^info host_tab_bar event=no_tab action=close visible=0 tabs=0 active_tab_index=-1 /, '0-tab repeat close bar log')
const seq5 = (st(5).line.match(/ seq=(\d+)/) || [])[1]
const seq6 = (st(6).line.match(/ seq=(\d+)/) || [])[1]
const seq7 = (st(7).line.match(/ seq=(\d+)/) || [])[1]
if (!seq5 || !seq6 || Number(seq6) !== Number(seq5) + 1)
  fail('last tab close did not bump seq: ' + seq5 + ' -> ' + seq6)
if (!seq7 || seq7 !== seq6) fail('0-tab repeat close changed seq: ' + seq6 + ' -> ' + seq7)
console.log('  close-all: 5 closes including last + 0-tab no-op, seq ' + seq5 + '->' + seq6 +
    '->' + seq7 + ', hidden bar at 0 tabs')
NODE
query_aat_view after-zero
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 after-zero ' + msg); process.exit(1) }
const res = JSON.parse(fs.readFileSync(dir + '/after-zero.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('view failed')
const v = res.view
const root = v.layout.root
const tabs = v.layout.tabs || []
if (tabs.length !== 0) fail('expected 0 area tabs after closing last tab, got ' + tabs.length)
if (v.layout.active_tab !== undefined || v.layout.active_tab_index !== undefined)
  fail('0-tab layout still carries active tab metadata: ' + JSON.stringify(v.layout))
if (!root || root.kind !== 'pane' || root.view !== undefined && root.view !== '')
  fail('0-tab blank layout root mismatch: ' + JSON.stringify(root))
if (v.layout.focus) fail('0-tab focus not cleared: ' + v.layout.focus)
if (v.views.length !== 2) fail('closed tab views not kept live for reopen: ' + JSON.stringify(v.views.map(x => x.id)))
console.log('  after-zero: 0 tabs, blank root pane=' + root.id + ', 2 live views kept')
NODE

cat >"$AAT_DIR/after-dir.txt" <<'SCRIPT'
open-dir .
key C-t
key C-t
command run close tab
SCRIPT
run_aat_host after-dir "$AAT_DIR/after-dir.txt" \
  --ppm-step-dir "$AAT_STEPS/after-dir"
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.AAT_DIR + '/after-dir.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], tabs: [], bars: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) cur.reqs.push(line)
  else if (line.startsWith('info host_tab_action ')) cur.tabs.push(line)
  else if (line.startsWith('info host_tab_bar ')) cur.bars.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[1]) ] = { line, ...cur }
      cur = { reqs: [], tabs: [], bars: [] }
    }
  }
}
function fail(msg) { console.error('test: 106 after-dir ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function st(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
for (let n = 1; n <= 4; n++)
  if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
    fail('step ' + n + ' response fail')
one(st(1).reqs, /op=open-dir .*fields="path":"\."$/, 'open-dir from 0 tabs')
one(st(2).reqs, /op=tab .*fields="action":"add"$/, 'C-t after 0-tab reopen')
one(st(3).reqs, /op=tab .*fields="action":"add"$/, 'second C-t after 0-tab reopen')
one(st(4).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close cloned Dir tab')
one(st(2).bars, /^info host_tab_bar event=ok action=add visible=1 tabs=2 active_tab_index=1 /, 'bar visible when C-t opens second tab after 0-tab reopen')
NODE
query_aat_view after-dir
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 layout after-dir ' + msg); process.exit(1) }
const res = JSON.parse(fs.readFileSync(dir + '/after-dir.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('view failed')
const v = res.view
const root = v.layout.root
const tabs = v.layout.tabs || []
if (tabs.length !== 2) fail('expected 2 Dir area tabs, got ' + tabs.length)
const dirTabs = tabs.filter(t => t.kind === 'listing')
if (dirTabs.length !== 2 || dirTabs[0].view !== dirTabs[1].view)
  fail('Dir duplicate area tabs lost listing view identity: ' + JSON.stringify(tabs))
const listings = v.views.filter(x => x.kind === 'listing')
if (listings.length !== 1 || listings[0].id !== dirTabs[0].view)
  fail('Dir duplicate area tabs created extra listing views: ' + JSON.stringify(listings.map(x => x.id)))
if (v.layout.active_tab !== dirTabs[1].id || v.layout.active_tab_index !== 1)
  fail('Dir active duplicate mismatch: ' + v.layout.active_tab + '/' + v.layout.active_tab_index)
if (!root || root.kind !== 'pane')
  fail('Dir area tab root missing single pane: ' + JSON.stringify(root))
console.log('  Dir duplicate tabs from 0-tab area share listing view=' + dirTabs[0].view)
NODE

check_ppm_ink "$AAT_DIR/editable-add.ppm" 800 400 100
check_ppm_ink "$AAT_DIR/switch-close.ppm" 800 400 100
check_ppm_ink "$AAT_DIR/close-all.ppm" 800 400 100
check_ppm_ink "$AAT_DIR/after-dir.ppm" 800 400 100
for step in "$AAT_STEPS/editable-add/step-06.ppm" \
            "$AAT_STEPS/editable-add/step-08.ppm" \
            "$AAT_STEPS/editable-add/step-12.ppm" \
            "$AAT_STEPS/switch-close/step-06.ppm" \
            "$AAT_STEPS/switch-close/step-07.ppm" \
            "$AAT_STEPS/close-all/step-05.ppm" \
            "$AAT_STEPS/close-all/step-06.ppm" \
            "$AAT_STEPS/after-dir/step-01.ppm" \
            "$AAT_STEPS/after-dir/step-02.ppm"; do
  check_ppm_ink "$step" 800 400 100
done
if cmp -s "$AAT_STEPS/editable-add/step-06.ppm" "$AAT_STEPS/editable-add/step-08.ppm"; then
  echo "test: 106 tab strip PPM unchanged after first C-t add tab" >&2
  exit 1
fi
if cmp -s "$AAT_STEPS/editable-add/step-08.ppm" "$AAT_STEPS/editable-add/step-12.ppm"; then
  echo "test: 106 tab strip PPM unchanged after repeated add tab" >&2
  exit 1
fi
if cmp -s "$AAT_STEPS/switch-close/step-06.ppm" "$AAT_STEPS/switch-close/step-07.ppm"; then
  echo "test: 106 tab strip PPM unchanged when switching duplicate tab (A-1 vs click-tab 3)" >&2
  exit 1
fi
if cmp -s "$AAT_STEPS/close-all/step-05.ppm" "$AAT_STEPS/close-all/step-06.ppm"; then
  echo "test: 106 PPM unchanged when last tab closed (bar must hide)" >&2
  exit 1
fi
if cmp -s "$AAT_STEPS/close-all/step-06.ppm" "$AAT_STEPS/after-dir/step-01.ppm"; then
  echo "test: 106 PPM unchanged when first tab opens from 0-tab area (bar must show)" >&2
  exit 1
fi
if cmp -s "$AAT_STEPS/after-dir/step-01.ppm" "$AAT_STEPS/after-dir/step-02.ppm"; then
  echo "test: 106 PPM unchanged after C-t adds second Dir tab" >&2
  exit 1
fi
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 ppm ' + msg); process.exit(1) }
const out = fs.readFileSync(dir + '/editable-add.out', 'utf8')
const lhM = out.match(/^info viewport cols=\d+ rows=\d+ scale=\d+ cell=[0-9.]+ line_h=(\d+)/m)
if (!lhM) fail('missing line_h')
const lh = Number(lhM[1])
function readPpm(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, d: b.subarray(p) }
}
function strip(file) {
  const im = readPpm(file)
  // content_top = one line_h row (top bar); the pane tab strip is the row
  // immediately below it (y = line_h .. 2*line_h).
  const y0 = lh
  const y1 = Math.min(im.h, 2 * lh)
  return im.d.subarray(y0 * im.w * 3, y1 * im.w * 3)
}
const s06 = strip(dir + '/steps/editable-add/step-06.ppm')
const s08 = strip(dir + '/steps/editable-add/step-08.ppm')
const s12 = strip(dir + '/steps/editable-add/step-12.ppm')
if (s06.equals(s08)) fail('one-tab and two-tab strips identical')
if (s08.equals(s12)) fail('two-tab and five-tab strips identical')
const sw06 = strip(dir + '/steps/switch-close/step-06.ppm')
const sw07 = strip(dir + '/steps/switch-close/step-07.ppm')
if (sw06.equals(sw07)) fail('active duplicate tab strip highlight did not change')
console.log('  tab-strip PPM region differs for add and duplicate tab selection')
NODE

if grep -q '^info service_response .*ok=0' "$AAT_DIR/editable-add.out" "$AAT_DIR/switch-close.out" "$AAT_DIR/close-all.out" "$AAT_DIR/after-dir.out"; then
  echo "test: 106 host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$AAT_DIR"/*.out >&2 || true
  exit 1
fi

# Stop the legacy service and start a fresh one for --windowed-view coverage.
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

AAT2_RUNTIME="$AAT_DIR/runtime2"
AAT2_STEPS="$AAT_DIR/steps-windowed"
mkdir -p "$AAT2_STEPS"
start_aat_service "$AAT2_RUNTIME"
AAT_TOKEN_VALUE=$(cat "$AAT_TOKEN")

cat >"$AAT_DIR/windowed.txt" <<'SCRIPT'
key C-t
command run add tab
open-file a.txt 1 1
text W-
key C-t
tab add
key A-2
key A-3
command run close tab
SCRIPT
run_aat_host windowed "$AAT_DIR/windowed.txt" --windowed-view \
  --ppm-step-dir "$AAT2_STEPS"
grep -q '^info service_window mode=windowed schema=2 view_only=1$' \
  "$AAT_DIR/windowed.out" || {
  echo "test: 106 windowed view negotiation missing" >&2
  exit 1
}
grep -q '^info host_tab_action action=add ok=1 pane=pane-[0-9]* view=view-[0-9]* no_mutation=0$' \
  "$AAT_DIR/windowed.out" || {
  echo "test: 106 windowed empty-pane C-t add log missing" >&2
  grep 'host_tab_action' "$AAT_DIR/windowed.out" >&2 || true
  exit 1
}
query_aat_view windowed-view
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 windowed ' + msg); process.exit(1) }
const res = JSON.parse(fs.readFileSync(dir + '/windowed-view.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('view failed')
const v = res.view
const root = v.layout.root
const tabs = v.layout.tabs || []
if (tabs.length !== 4) fail('expected 2 scratch + 2 a.txt area tabs in windowed, got ' + tabs.length)
const scratchView = tabs[0].view
const id = tabs[2].view
if (!tabs.slice(0, 2).every(t => t.view === scratchView && t.kind === 'editable' && t.title === '*scratch*'))
  fail('windowed 0-tab add scratch tabs mismatch: ' + JSON.stringify(tabs))
if (!tabs.slice(2).every(t => t.view === id && t.kind === 'editable' && t.title === 'a.txt'))
  fail('windowed a.txt area tabs lost shared view: ' + JSON.stringify(tabs))
if (v.layout.active_tab_index !== 2 || v.layout.active_tab !== tabs[2].id)
  fail('windowed active area tab index mismatch: ' + v.layout.active_tab + '/' + v.layout.active_tab_index)
if (v.views.length !== 2) fail('windowed views mismatch: ' + JSON.stringify(v.views.map(x => x.id)))
const av = v.views.find(x => x.id === id)
if (!av || av.buffer.text !== 'W-alpha\n')
  fail('windowed shared buffer mismatch: ' + JSON.stringify(v.views))
if (!root || root.view !== id)
  fail('windowed active root view mismatch: ' + JSON.stringify(root))
const lines = fs.readFileSync(dir + '/windowed.out', 'utf8').split('\n')
if (!lines.some(l => /^info window_request .*op=tab .*fields="action":"add"$/.test(l)))
  fail('windowed add request missing')
console.log('  windowed: 2 scratch + 2 a.txt tabs active_index=2 shared_text=ok')
NODE
check_ppm_ink "$AAT_DIR/windowed.ppm" 800 400 100
check_ppm_ink "$AAT2_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$AAT2_STEPS/step-06.ppm" 800 400 100
if cmp -s "$AAT2_STEPS/step-05.ppm" "$AAT2_STEPS/step-06.ppm"; then
  echo "test: 106 windowed tab strip PPM unchanged after C-t" >&2
  exit 1
fi

# Token non-leak across host logs, service logs and PPM/workspace files.
if grep -Fq "$AAT_TOKEN_VALUE" "$AAT_DIR"/*.out "$AAT_DIR"/*.err \
   "$AAT_DIR"/svc-*.out "$AAT_DIR"/svc-*.err "$AAT_WORK"/* 2>/dev/null; then
  echo "test: 106 capability token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -aFq "$AAT_TOKEN_VALUE" "$AAT_DIR"/*.ppm "$AAT_DIR"/steps-*/*.ppm 2>/dev/null; then
  echo "test: 106 capability token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS add tab (C-t / add tab) editable+Dir duplicate tabs, shared buffer, switch/close/restore layout, legacy+windowed PPM"
