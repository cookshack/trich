#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 159. Focused todo 121 follow-up regression:
#  A) fresh blank startup hides the tab bar with no reserved row (hidden live
#     implicit startup Dir tab), legacy dark + windowed light/zoomed PPM/log/
#     geometry, and C-t reveals the bar with fresh clone IDs.
#  B) nontrivial hidden last-tab: split panes, two buffers, unsaved edits,
#     scroll; close last tab via command keeps exact panes/buffers/content/
#     focus/scroll live; hidden bar persists across no-op select/next/prev/
#     repeat close, redraw/scroll, open-file-in-current-pane and close-buffer
#     fallback; C-t/open-file then reveal the bar preserving the original
#     hidden tab/layout plus fresh new-tab IDs (service snapshot verified).
#  C) legacy 0-tab restore file compatibility: hidden blank area y=0 no bar,
#     C-t creates first visible scratch tab normally.

TL_DIR="$TMP/tabless"
TL_WORK="$TL_DIR/work"
TL_FIXTURE="$TL_DIR/empty.events.jsonl"
mkdir -p "$TL_DIR" "$TL_WORK"
node -e '
const fs = require("fs");
let a = "", b = "", c = "";
for (let i = 0; i < 30; i++) {
  a += "alpha-" + String(i).padStart(2, "0") + "\n";
  b += "beta-" + String(i).padStart(2, "0") + "\n";
  c += "gamma-" + String(i).padStart(2, "0") + "\n";
}
fs.writeFileSync(process.argv[1] + "/a.txt", a);
fs.writeFileSync(process.argv[1] + "/b.txt", b);
fs.writeFileSync(process.argv[1] + "/c.txt", c);
' "$TL_WORK"
printf '{"type":"server.connected","data":{}}\n' >"$TL_FIXTURE"

start_tl_service() {
  tl_name=$1
  tl_runtime="$TL_DIR/runtime-$tl_name"
  tl_extra_restore=$2
  TL_SOCK="$tl_runtime/context.sock"
  TL_TOKEN="$tl_runtime/token"
  mkdir -p "$tl_runtime"
  chmod 700 "$tl_runtime"
  if [ -n "$tl_extra_restore" ]; then
    set -- --restore-file "$tl_extra_restore"
  else
    set --
  fi
  "$GO_WRAPPER" --service socket --runtime-dir "$tl_runtime" \
    --work "$TL_WORK" --context-id "ctx-tabless-$tl_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$TL_FIXTURE" "$@" \
    >"$TL_DIR/svc-$tl_name.out" 2>"$TL_DIR/svc-$tl_name.err" &
  TL_PID=$!
  SVC_PID=$TL_PID
  i=0
  while [ ! -S "$TL_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$TL_PID" 2>/dev/null; then
      echo "test: 159 service $tl_name exited early" >&2
      cat "$TL_DIR/svc-$tl_name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$TL_SOCK" ] || {
    echo "test: 159 service $tl_name socket missing" >&2
    cat "$TL_DIR/svc-$tl_name.err" >&2 || true
    exit 1
  }
}

stop_tl_service() {
  if [ -n "${TL_PID:-}" ]; then
    tl_old=$TL_PID
    kill -TERM "$TL_PID" 2>/dev/null || true
    wait "$TL_PID" 2>/dev/null || true
    TL_PID=""
    if [ "${SVC_PID:-}" = "$tl_old" ]; then
      SVC_PID=""
    fi
  fi
}

run_tl_host() {
  tl_name=$1
  tl_script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TL_SOCK" --token-file "$TL_TOKEN" \
    --role edit --work "$TL_WORK" --width 800 --height 400 \
    --exit-after-ready --ppm "$TL_DIR/$tl_name.ppm" \
    --script "$tl_script" "$@" \
    >"$TL_DIR/$tl_name.out" 2>"$TL_DIR/$tl_name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 159 host $tl_name exited $rc" >&2
    cat "$TL_DIR/$tl_name.out" "$TL_DIR/$tl_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TL_DIR/$tl_name.err" || {
    echo "test: 159 host $tl_name missing ready" >&2
    cat "$TL_DIR/$tl_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$TL_DIR/$tl_name.out"; then
    echo "test: 159 host $tl_name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$TL_DIR/$tl_name.out" >&2 || true
    exit 1
  fi
}

query_tl_view() {
  printf '{"op":"view"}\n' | node "$AGENT_CLI" --socket "$TL_SOCK" \
    --token-file "$TL_TOKEN" --role command \
    >"$TL_DIR/$1.view.json" 2>"$TL_DIR/$1.view.err"
}

# ---- A. Fresh blank startup hidden bar (legacy dark + windowed light/zoomed).
run_startup_mode() {
  su_mode=$1
  su_extra=$2
  start_tl_service "startup-$su_mode" ""
  su_dir="$TL_DIR/startup-$su_mode"
  mkdir -p "$su_dir" "$su_dir/steps"
  cat >"$su_dir/script.txt" <<'SCRIPT'
scroll 1
key C-t
SCRIPT
  # shellcheck disable=SC2086
  run_tl_host "startup-$su_mode" "$su_dir/script.txt" \
    --ppm-step-dir "$su_dir/steps" $su_extra
  TL_TOKEN_VALUE=$(cat "$TL_TOKEN")
  stop_tl_service
  if grep -Fq "$TL_TOKEN_VALUE" "$TL_DIR"/startup-"$su_mode".out \
      "$TL_DIR"/startup-"$su_mode".err \
      "$TL_DIR"/svc-startup-"$su_mode".* "$TL_WORK"/* 2>/dev/null; then
    echo "test: 159 startup $su_mode token leaked into logs/workspace" >&2
    exit 1
  fi
  if grep -aFq "$TL_TOKEN_VALUE" "$TL_DIR"/startup-"$su_mode".ppm \
      "$su_dir"/steps/*.ppm 2>/dev/null; then
    echo "test: 159 startup $su_mode token leaked into PPM" >&2
    exit 1
  fi
  SU_MODE="$su_mode" SU_DIR="$su_dir" SU_ROOT="$TL_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.SU_DIR
const root = process.env.SU_ROOT
const mode = process.env.SU_MODE
function fail(msg) { console.error('test: 159 startup ' + mode + ' ' + msg); process.exit(1) }
const lines = fs.readFileSync(root + '/startup-' + mode + '.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], bars: [], tabs: [], panes: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) cur.reqs.push(l)
  else if (l.startsWith('info host_tab_bar ')) cur.bars.push(l)
  else if (l.startsWith('info host_tab_action ')) cur.tabs.push(l)
  else if (l.startsWith('info service_pane ')) cur.panes.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, ...cur }; cur = { reqs: [], bars: [], tabs: [], panes: [] } }
  }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
if (!lines.some(l => /^info host_tab_bar event=startup action=render visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/.test(l)))
  fail('startup hidden-bar log missing/mismatch')
one(lines, /^info service_pane .* x=\d+ y=0 cols=\d+ rows=(\d+) .*active=1$/, 'startup pane y=0 full rows')
if (!steps[1] || !steps[2]) fail('startup steps missing')
one(steps[1].reqs, /op=view-scroll .*"pane":"pane-[0-9]+","dy":1$/, 'startup hidden scroll live request')
if (steps[1].reqs.some(l => /op=tab /.test(l))) fail('startup hidden scroll sent tab request')
one(steps[1].panes, / x=\d+ y=0 cols=\d+ rows=(\d+) /, 'startup scroll pane y=0')
const hiddenRows = Number((steps[1].panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!hiddenRows) fail('startup hidden rows missing')
one(steps[2].reqs, /op=tab .*fields="action":"add"$/, 'startup C-t add request')
one(steps[2].bars, /^info host_tab_bar event=ok action=add visible=1 tabs=2 active_tab_index=1 panes=1 tab_bar_hidden=0$/, 'startup C-t reveals bar tabs=2')
one(steps[2].panes, / x=\d+ y=1 cols=\d+ rows=(\d+) /, 'startup revealed pane y=1')
const visibleRows = Number((steps[2].panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!visibleRows || visibleRows !== hiddenRows - 1)
  fail('startup hidden rows ' + hiddenRows + ' != visible+1 ' + visibleRows)
if (fs.readFileSync(dir + '/steps/step-01.ppm').equals(fs.readFileSync(dir + '/steps/step-02.ppm')))
  fail('startup C-t reveal did not change PPM')
console.log('  159 startup ' + mode + ': hidden live startup rows ' + hiddenRows +
  ' -> visible rows ' + visibleRows + ' PPM/log PASS')
NODE
  check_ppm_ink "$su_dir/steps/step-01.ppm" 800 400 100
  check_ppm_ink "$su_dir/steps/step-02.ppm" 800 400 100
}

run_startup_mode legacy_dark ""
run_startup_mode windowed_light "--windowed-view --theme light --size 20"

# ---- B. Nontrivial hidden last-tab live content + close-buffer + reveal.
start_tl_service "live" ""
cat >"$TL_DIR/live-script.txt" <<'SCRIPT'
open-file a.txt 1 1
key A-1
command run close tab
text EDIT-
open-file b.txt 1 1 split vertical
scroll 5
command run close tab
command run next tab
command run previous tab
command run close tab
scroll 1
open-file b.txt 1 1
key C-x k
key C-t
open-file c.txt 1 1
SCRIPT
mkdir -p "$TL_DIR/live-steps"
run_tl_host live "$TL_DIR/live-script.txt" --ppm-step-dir "$TL_DIR/live-steps"
TL_LIVE_TOKEN=$(cat "$TL_TOKEN")
query_tl_view live-final
TL_DIR="$TL_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.TL_DIR
function fail(msg) { console.error('test: 159 live ' + msg); process.exit(1) }
const lines = fs.readFileSync(dir + '/live.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], bars: [], tabs: [], cmds: [], panes: [], views: [], texts: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) cur.reqs.push(l)
  else if (l.startsWith('info host_tab_bar ')) cur.bars.push(l)
  else if (l.startsWith('info host_tab_action ')) cur.tabs.push(l)
  else if (l.startsWith('info host_command kind=')) cur.cmds.push(l)
  else if (l.startsWith('info service_pane ')) cur.panes.push(l)
  else if (l.startsWith('info service_view ')) cur.views.push(l)
  else if (l.startsWith('info service_text=')) cur.texts.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, ...cur }; cur = { reqs: [], bars: [], tabs: [], cmds: [], panes: [], views: [], texts: [] } }
  }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function st(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }

// Steps 1-6 setup sole visible tab with split a(modified unsaved)+b(clean
// scrolled): open a, select/close startup Dir non-last, edit a, split b, scroll.
one(st(1).reqs, /op=open-file .*fields="path":"a\.txt"/, 'open a request')
one(st(3).bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 .*tab_bar_hidden=0$/, 'close startup Dir leaves visible a')
if (!/active_title="a\.txt"/.test(st(3).line)) fail('a not active after closing startup Dir')
one(st(5).reqs, /op=open-file .*fields=".*"open_in":"split"/, 'open b split into same tab')
one(st(5).panes, / x=\d+ y=1 /, 'split visible tab pane y=1')
if (!/panes=2 /.test(st(5).line)) fail('split did not make 2 panes: ' + st(5).line)
if (!/active_title="b\.txt"/.test(st(5).line)) fail('b not active after split: ' + st(5).line)
one(st(6).panes, /scroll_y=[1-9]\d* /, 'scrolled b pane live before hide')

// Step 7: close final visible tab via command -> hidden-bar retains exact split
// panes/views/content/focus/scroll; panes start y=0 full content rows.
const s7 = st(7)
one(s7.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'command close last tab request')
one(s7.cmds, /host_command kind=execute command="close tab" source=direct context=service ok=1 result=ok/, 'close tab command ok')
one(s7.bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=2 tab_bar_hidden=1$/, 'hidden bar retains 2 panes/1 tab')
if (!/panes=2 /.test(s7.line)) fail('hidden last-tab lost split panes: ' + s7.line)
if (!/active_title="b\.txt"/.test(s7.line)) fail('hidden last-tab lost focus b: ' + s7.line)
if (s7.panes.length < 2) fail('hidden last-tab service_pane count mismatch')
for (const p of s7.panes) {
  if (!/ x=\d+ y=0 /.test(p)) fail('hidden last-tab pane not y=0: ' + p)
}
one(s7.panes, /scroll_y=[1-9]\d* /, 'hidden last-tab retained b scroll position')
const hiddenRows = Number((s7.panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!hiddenRows) fail('hidden last-tab rows missing')

// Steps 8-11: hidden next/prev/repeat-close no-ops + scroll; bar/layout/panes
// stay hidden and no tab request is sent.
for (const [n, act] of [[8, 'next'], [9, 'prev'], [10, 'close']]) {
  const s = st(n)
  none(s.reqs, /op=tab /, 'hidden ' + act + ' no request')
  one(s.tabs, new RegExp('^info host_tab_action action=' + act + ' ok=0 reason=tab_bar_hidden no_mutation=1$'), 'hidden ' + act + ' no-op')
  one(s.bars, /^info host_tab_bar event=no_tab action=(next|prev|close) visible=0 tabs=1 active_tab_index=0 panes=2 tab_bar_hidden=1$/, 'hidden ' + act + ' bar log')
}
one(st(11).reqs, /op=view-scroll /, 'hidden scroll request')
none(st(11).reqs, /op=tab /, 'hidden scroll no tab request')
one(st(11).panes, / x=\d+ y=0 /, 'hidden scroll pane y=0')

// Step 12: open-file existing b in current split pane activates it in place;
// must not resurrect hidden bar or create a new tab/pane.
const s12 = st(12)
one(s12.reqs, /op=open-file .*fields="path":"b\.txt"/, 'hidden open-file existing request')
none(s12.reqs, /op=tab /, 'hidden open-file existing no tab request')
none(s12.bars, /visible=1/, 'still hidden after existing open')
if (!/active_title="b\.txt"/.test(s12.line)) fail('existing open lost b active: ' + s12.line)
if (!/panes=2 /.test(s12.line)) fail('existing open changed split panes: ' + s12.line)
for (const p of s12.panes) {
  if (!/ x=\d+ y=0 /.test(p)) fail('hidden existing open pane not y=0: ' + p)
}

// Step 13: close-buffer b in hidden final tab -> clean close, fallback a stays
// live in pane, a unsaved edit remains, hidden bar not resurrected.
const s13 = st(13)
one(s13.reqs, /op=close-buffer /, 'hidden close-buffer b request')
none(s13.reqs, /op=tab /, 'hidden close-buffer sends no tab request')
one(s13.bars, /^info host_tab_bar event=ok action=close-buffer visible=0 tabs=1 active_tab_index=0 panes=2 tab_bar_hidden=1$/, 'hidden close-buffer bar log')
one(s13.views, /^info service_view .* buffer=a\.txt modified=1 /, 'hidden close-buffer retained unsaved a')
one(s13.texts, /^info service_text="EDIT-alpha-00\\n/, 'hidden close-buffer retained edited a content')
if (!/active_title="a\.txt"/.test(s13.line)) fail('hidden close-buffer fallback a not active: ' + s13.line)
for (const p of s13.panes) {
  if (!/ x=\d+ y=0 /.test(p)) fail('hidden close-buffer pane not y=0: ' + p)
}

// Step 14: C-t from hidden clones live split tab with fresh IDs, reveals bar
// preserving original tab (panes=2, same modified a content).
const s14 = st(14)
one(s14.reqs, /op=tab .*fields="action":"add"$/, 'C-t hidden add request')
one(s14.bars, /^info host_tab_bar event=ok action=add visible=1 tabs=2 active_tab_index=1 panes=2 tab_bar_hidden=0$/, 'C-t hidden reveals bar tabs=2')
if (!/panes=2 /.test(s14.line)) fail('C-t hidden clone lost split panes')
if (!/active_title="a\.txt"/.test(s14.line)) fail('C-t hidden clone lost a active')
const s14Rows = Number((s14.panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!s14Rows || s14Rows !== hiddenRows - 1)
  fail('hidden rows ' + hiddenRows + ' != visible rows+1 ' + s14Rows)

// Step 15: open-file c new tab visible active, preserves split tabs.
const s15 = st(15)
one(s15.reqs, /op=open-file .*fields="path":"c\.txt"/, 'open c new tab request')
if (!/active_title="c\.txt"/.test(s15.line)) fail('open c not active: ' + s15.line)

// Service snapshot after host: 3 tabs: original hidden-origin split a/a,
// fresh cloned split a/a, c; shared a view keeps EDIT text modified, b closed.
const res = JSON.parse(fs.readFileSync(dir + '/live-final.view.json', 'utf8').trim().split('\n').pop())
if (!res.ok) fail('final view failed')
const v = res.view
const tabs = v.layout.tabs || []
if (tabs.length !== 3) fail('expected 3 live tabs, got ' + tabs.length)
if (!tabs[0].id || !tabs[1].id || !tabs[2].id ||
    tabs[0].id === tabs[1].id || tabs[1].id === tabs[2].id ||
    tabs[0].id === tabs[2].id)
  fail('fresh clone reused tab IDs: ' + JSON.stringify(tabs))
const aID = tabs[0].view
if (!aID || tabs[1].view !== aID || tabs[0].kind !== 'editable' ||
    tabs[1].kind !== 'editable' || tabs[2].title !== 'c.txt' ||
    tabs[2].view === aID)
  fail('final tab metadata mismatch: ' + JSON.stringify(tabs))
if (v.layout.tab_bar_hidden || v.layout.active_tab_index !== 2 ||
    v.layout.active_tab !== tabs[2].id ||
    !v.layout.root || v.layout.root.kind !== 'pane')
  fail('final visible bar/active tab mismatch: ' + JSON.stringify(v.layout).slice(0, 200))
const s7Pane = (s7.line.match(/active_pane=(pane-\d+)/) || [])[1]
const s14Pane = (s14.line.match(/active_pane=(pane-\d+)/) || [])[1]
if (!s7Pane || !s14Pane || s7Pane === s14Pane)
  fail('fresh clone reused original split pane ID: ' + s7Pane + ' vs ' + s14Pane)
const aView = v.views.find(x => x.id === aID)
const bView = v.views.find(x => x.title === 'b.txt')
if (!aView || !aView.buffer || aView.buffer.modified !== true ||
    !String(aView.buffer.text).startsWith('EDIT-alpha-00'))
  fail('shared a buffer lost unsaved edit: ' + JSON.stringify(aView && aView.buffer && aView.buffer.text).slice(0, 80))
if (bView) fail('closed b view still present')
if (v.views.length !== 3)
  fail('expected live views (startup Dir detached + a + c), got ' + v.views.length)
console.log('  live: hidden close kept split/2buf/unsaved/scroll/focus; close-buffer/open-file/C-t PASS')
NODE
if grep -Fq "$TL_LIVE_TOKEN" "$TL_DIR/live.out" "$TL_DIR/live.err" \
    "$TL_DIR"/svc-live.* "$TL_WORK"/* 2>/dev/null; then
  echo "test: 159 live token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -aFq "$TL_LIVE_TOKEN" "$TL_DIR/live.ppm" "$TL_DIR"/live-steps/*.ppm 2>/dev/null; then
  echo "test: 159 live token leaked into PPM" >&2
  exit 1
fi
check_ppm_ink "$TL_DIR/live.ppm" 800 400 100
check_ppm_ink "$TL_DIR/live-steps/step-07.ppm" 800 400 100
check_ppm_ink "$TL_DIR/live-steps/step-13.ppm" 800 400 100
check_ppm_ink "$TL_DIR/live-steps/step-14.ppm" 800 400 100
if cmp -s "$TL_DIR/live-steps/step-13.ppm" "$TL_DIR/live-steps/step-14.ppm"; then
  echo "test: 159 hidden -> C-t reveal did not change PPM" >&2
  exit 1
fi
if cmp -s "$TL_DIR/live-steps/step-07.ppm" "$TL_DIR/live-steps/step-14.ppm"; then
  echo "test: 159 hidden close vs revealed bar PPM identical" >&2
  exit 1
fi

# ---- C. Legacy 0-tab restore compatibility: hidden blank 0-tab area y=0,
# startup log hidden, C-t creates first visible scratch tab/bar.
ZR_CONTEXT="ctx-tabless-legacyzero-$$"
ZR_FILE="$TL_DIR/restore-legacy-zero.json"
cat >"$ZR_FILE" <<JSON
{"schema":"trich-restore","version":1,"context_id":"$ZR_CONTEXT","layout":{"active_pane":"pane-0","focus":"","root":{"kind":"pane","id":"pane-0"}}}
JSON
TL_LZ_SOCK="$TL_DIR/runtime-legacyzero-r/context.sock"
TL_LZ_TOKEN="$TL_DIR/runtime-legacyzero-r/token"
mkdir -p "$TL_DIR/runtime-legacyzero-r"
chmod 700 "$TL_DIR/runtime-legacyzero-r"
"$GO_WRAPPER" --service socket --runtime-dir "$TL_DIR/runtime-legacyzero-r" \
  --work "$TL_WORK" --context-id "$ZR_CONTEXT" --role command \
  --restore-file "$ZR_FILE" \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$TL_FIXTURE" \
  >"$TL_DIR/svc-legacyzero-r.out" 2>"$TL_DIR/svc-legacyzero-r.err" &
TL_LZ_PID=$!
SVC_PID=$TL_LZ_PID
i=0
while [ ! -S "$TL_LZ_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$TL_LZ_PID" 2>/dev/null; then
    echo "test: 159 legacyzero service exited early" >&2
    cat "$TL_DIR/svc-legacyzero-r.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TL_LZ_SOCK" ] || {
  echo "test: 159 legacyzero socket missing" >&2
  cat "$TL_DIR/svc-legacyzero-r.err" >&2 || true
  exit 1
}
TL_SOCK="$TL_LZ_SOCK"
TL_TOKEN="$TL_LZ_TOKEN"
mkdir -p "$TL_DIR/zero-steps"
cat >"$TL_DIR/zero-script.txt" <<'SCRIPT'
key C-t
SCRIPT
run_tl_host legacyzero "$TL_DIR/zero-script.txt" --ppm-step-dir "$TL_DIR/zero-steps"
TL_LZ_TOKEN_VALUE=$(cat "$TL_LZ_TOKEN")
stop_tl_service
TL_DIR="$TL_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.TL_DIR
function fail(msg) { console.error('test: 159 legacyzero ' + msg); process.exit(1) }
const lines = fs.readFileSync(dir + '/legacyzero.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], bars: [], tabs: [], panes: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) cur.reqs.push(l)
  else if (l.startsWith('info host_tab_bar ')) cur.bars.push(l)
  else if (l.startsWith('info host_tab_action ')) cur.tabs.push(l)
  else if (l.startsWith('info service_pane ')) cur.panes.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, ...cur }; cur = { reqs: [], bars: [], tabs: [], panes: [] } }
  }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
if (!lines.some(l => /^info host_tab_bar event=startup action=render visible=0 tabs=0 active_tab_index=-1 panes=1 tab_bar_hidden=0$/.test(l)))
  fail('legacy 0-tab startup hidden log mismatch')
if (!lines.some(l => /^info service_pane .* x=\d+ y=0 cols=\d+ rows=23 .*active=1$/.test(l)))
  fail('legacy 0-tab startup pane y=0/full rows missing')
const s1 = steps[1]
if (!s1) fail('legacy 0-tab C-t step missing')
one(s1.reqs, /op=tab .*fields="action":"add"$/, 'legacy 0-tab C-t add request')
one(s1.bars, /^info host_tab_bar event=ok action=add visible=1 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=0$/, 'legacy 0-tab C-t shows bar tabs=1')
one(s1.panes, / x=\d+ y=1 cols=\d+ rows=18 /, 'legacy 0-tab C-t visible pane y=1')
console.log('  legacyzero: 0-tab hidden blank y=0 startup + C-t first visible tab PASS')
NODE
if grep -Fq "$TL_LZ_TOKEN_VALUE" "$TL_DIR/legacyzero.out" "$TL_DIR/legacyzero.err" \
    "$TL_DIR"/svc-legacyzero-r.* "$TL_WORK"/* 2>/dev/null; then
  echo "test: 159 legacyzero token leaked" >&2
  exit 1
fi
if grep -aFq "$TL_LZ_TOKEN_VALUE" "$TL_DIR/legacyzero.ppm" \
    "$TL_DIR"/zero-steps/*.ppm 2>/dev/null; then
  echo "test: 159 legacyzero token leaked into PPM" >&2
  exit 1
fi
check_ppm_ink "$TL_DIR/zero-steps/step-01.ppm" 800 400 100

echo "test: PASS focused 159 tabless-live/startup/restore-compat regression"
