#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 106. Add tab (C-t / add tab): legacy + windowed host coverage for duplicate
#      tabs of the same shared editable buffer/view, Dir view identity, key/
#      script/command paths, A-N switch by tab_index, click-tab selection,
#      close one duplicate tab individually, last-tab refusal, service layout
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
// Empty pane add from key and command: no request/seq bump, structured no-op.
one(st(1).tabs, /^info host_tab_action action=add ok=0 reason=no_tab no_mutation=1$/, 'C-t empty no-op log')
none(st(1).reqs, /op=tab /, 'C-t empty no request')
one(st(2).cmds, /host_command kind=execute command="add tab" source=direct context=service ok=0 result=noop/, 'empty add tab command noop')
none(st(2).reqs, /op=tab /, 'empty add tab command no request')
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
SCRIPT
run_aat_host metadata "$AAT_DIR/metadata.txt"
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

# Host1 added 5 tabs (initial + 2 key C-t + command + script repeat) all on the
# single shared editable view; check the service layout snapshot and buffer.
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
if (tabs.length !== 5) fail('expected 5 duplicate area tabs, got ' + tabs.length)
const viewId = tabs[0].view
if (!viewId) fail('missing view id')
if (!tabs.every(t => t.view === viewId && t.kind === 'editable' && t.title === 'a.txt'))
  fail('area tabs do not share editable view identity: ' + JSON.stringify(tabs))
if (v.layout.active_tab !== tabs[4].id || v.layout.active_tab_index !== 4)
  fail('active duplicate area tab index mismatch: active=' + v.layout.active_tab +
    ' index=' + v.layout.active_tab_index)
if (root.tabs !== undefined || root.active_tab !== undefined ||
    root.active_tab_index !== undefined || root.view !== viewId)
  fail('active area layout root still carries per-pane tabs or wrong view: ' + JSON.stringify(root))
if (v.views.length !== 1 || v.layout.focus !== viewId)
  fail('duplicate tabs created extra service views: ' + JSON.stringify(v.views.map(x => x.id)))
const b = v.views[0].buffer
if (!b || b.text !== 'SHARED-AFTERalpha\n' || b.modified !== true)
  fail('shared buffer edit/unsaved state mismatch: ' + JSON.stringify(b))
console.log('  layout after add: 5 duplicate tabs view=' + viewId +
  ' active_index=4 shared_text=ok')
NODE

# Host2 switches duplicates individually by A-2/A-5/prev/next/A-1, clicks a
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
if (tabs.length !== 3) fail('expected 3 area tabs after two closes, got ' + tabs.length)
if (!tabs.every(t => t.view === tabs[0].view && t.kind === 'editable'))
  fail('remaining area tabs lost shared view: ' + JSON.stringify(tabs))
if (v.layout.active_tab_index !== 2) fail('active index after closes = ' + v.layout.active_tab_index + ', want 2')
if (v.views.length !== 1 || v.views[0].buffer.text !== 'SHARED-AFTERalpha\n' ||
    v.views[0].buffer.modified !== true)
  fail('shared buffer changed across switches/close: ' + JSON.stringify(v.views))
console.log('  layout after switch/close: 3 duplicate tabs active_index=2 shared_text=ok')
NODE

# Host3 closes duplicates to one tab, then verifies last-tab refusal; then Dir
# duplicate tabs preserve one listing view identity.
cat >"$AAT_DIR/close-last.txt" <<'SCRIPT'
key A-1
command run close tab
command run close tab
command run close tab
open-dir .
key C-t
key C-t
command run close tab
SCRIPT
run_aat_host close-last "$AAT_DIR/close-last.txt" \
  --ppm-step-dir "$AAT_STEPS/close-last"
grep -q 'host_tab_action action=close ok=0 reason=last_tab no_mutation=1' \
  "$AAT_DIR/close-last.out" || {
  echo "test: 106 last-tab close refusal log missing" >&2
  grep 'host_tab_action' "$AAT_DIR/close-last.out" >&2 || true
  exit 1
}
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.AAT_DIR + '/close-last.out', 'utf8').split('\n')
let step4 = null, step6 = null, cur = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      const n = Number(m[1])
      if (n === 4) step4 = { line, lines: cur }
      if (n === 6) step6 = { line, lines: cur }
      cur = []
      continue
    }
  }
  cur.push(line)
}
function fail(msg) { console.error('test: 106 close-last ' + msg); process.exit(1) }
if (!step4 || !step4.lines.some(l => /^info host_tab_action action=close ok=0 reason=last_tab no_mutation=1$/.test(l)))
  fail('last tab close was not refused')
if (step4 && step4.lines.some(l => /op=tab /.test(l)))
  fail('last tab close sent a service request')
const seq3 = (lines.find(l => /script_step index=3 /.test(l)) || '').match(/ seq=(\d+)/)
const seq4 = (step4.line.match(/ seq=(\d+)/) || [])
if (!seq3 || !seq4[1] || seq3[1] !== seq4[1]) fail('last tab close changed seq')
if (!step6 || !step6.lines.some(l => /op=tab .*fields="action":"add"$/.test(l)))
  fail('C-t on Dir did not send tab add')
NODE
query_aat_view after-dir
AAT_DIR="$AAT_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.AAT_DIR
function fail(msg) { console.error('test: 106 layout after-dir ' + msg); process.exit(1) }
function tabPanes(v, tab) {
  if (tab && tab.root && tab.root.kind === 'pane') return [ tab.root ]
  return v.layout.root && v.layout.root.kind === 'pane' ? [ v.layout.root ] : []
}
const res = JSON.parse(fs.readFileSync(dir + '/after-dir.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('view failed')
const v = res.view
const root = v.layout.root
const tabs = v.layout.tabs || []
if (tabs.length !== 3) fail('expected a + 2 Dir area tabs, got ' + tabs.length)
const dirTabs = tabs.filter(t => t.kind === 'listing')
if (dirTabs.length !== 2 || dirTabs[0].view !== dirTabs[1].view)
  fail('Dir duplicate area tabs lost listing view identity: ' + JSON.stringify(tabs))
if (tabPanes(v, dirTabs[0]).length !== 1 || tabPanes(v, dirTabs[1]).length !== 1)
  fail('Dir area tab layouts missing single pane root')
const listings = v.views.filter(x => x.kind === 'listing')
if (listings.length !== 1 || listings[0].id !== dirTabs[0].view)
  fail('Dir duplicate area tabs created extra listing views: ' + JSON.stringify(listings.map(x => x.id)))
if (v.layout.active_tab !== dirTabs[1].id || v.layout.active_tab_index !== 2)
  fail('Dir active duplicate mismatch: ' + v.layout.active_tab + '/' + v.layout.active_tab_index)
console.log('  Dir duplicate tabs share listing view=' + dirTabs[0].view)
NODE

check_ppm_ink "$AAT_DIR/editable-add.ppm" 800 400 100
check_ppm_ink "$AAT_DIR/switch-close.ppm" 800 400 100
check_ppm_ink "$AAT_DIR/close-last.ppm" 800 400 100
for step in "$AAT_STEPS/editable-add/step-06.ppm" \
            "$AAT_STEPS/editable-add/step-08.ppm" \
            "$AAT_STEPS/editable-add/step-12.ppm" \
            "$AAT_STEPS/switch-close/step-06.ppm" \
            "$AAT_STEPS/switch-close/step-07.ppm" \
            "$AAT_STEPS/close-last/step-04.ppm"; do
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

if grep -q '^info service_response .*ok=0' "$AAT_DIR/editable-add.out" "$AAT_DIR/switch-close.out" "$AAT_DIR/close-last.out"; then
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
grep -q '^info host_tab_action action=add ok=0 reason=no_tab no_mutation=1$' \
  "$AAT_DIR/windowed.out" || {
  echo "test: 106 windowed empty-pane C-t no-op log missing" >&2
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
if (tabs.length !== 2) fail('expected 2 duplicate area tabs in windowed, got ' + tabs.length)
const id = tabs[0].view
if (!tabs.every(t => t.view === id && t.kind === 'editable'))
  fail('windowed area tabs lost shared view: ' + JSON.stringify(tabs))
if (v.layout.active_tab_index !== 1 || v.layout.active_tab !== tabs[1].id)
  fail('windowed active area tab index mismatch: ' + v.layout.active_tab + '/' + v.layout.active_tab_index)
if (v.views.length !== 1 || v.views[0].buffer.text !== 'W-alpha\n')
  fail('windowed shared buffer mismatch: ' + JSON.stringify(v.views))
const lines = fs.readFileSync(dir + '/windowed.out', 'utf8').split('\n')
if (!lines.some(l => /^info window_request .*op=tab .*fields="action":"add"$/.test(l)))
  fail('windowed add request missing')
console.log('  windowed: 2 duplicate tabs active_index=1 shared_text=ok')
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
