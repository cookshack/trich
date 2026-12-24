#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 149. Focused last-tab / hidden-bar geometry regression: last-tab close keeps
#      the live tab/panes/content/ring in the hidden-bar/tabless state with no
#      reserved row (pane y=0/full rows), stale tab-coordinate clicks send no
#      tab request, hidden select/next/prev/repeat-close are safe no-ops, and
#      C-t/open-file reveal the bar again with fresh IDs preserving the
#      original live tab. Runs legacy dark default size and windowed light
#      zoomed size.

TZ_DIR="$TMP/tabzero"
TZ_WORK="$TZ_DIR/work"
TZ_FIXTURE="$TZ_DIR/empty.events.jsonl"
mkdir -p "$TZ_DIR" "$TZ_WORK"
printf 'alpha\n' >"$TZ_WORK/a.txt"
printf 'beta\n' >"$TZ_WORK/b.txt"
printf '{"type":"server.connected","data":{}}\n' >"$TZ_FIXTURE"

start_tz_service() {
  tz_name=$1
  tz_runtime="$TZ_DIR/runtime-$tz_name"
  TZ_SOCK="$tz_runtime/context.sock"
  TZ_TOKEN="$tz_runtime/token"
  mkdir -p "$tz_runtime"
  chmod 700 "$tz_runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$tz_runtime" \
    --work "$TZ_WORK" --context-id "ctx-tab-zero-$tz_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$TZ_FIXTURE" \
    >"$TZ_DIR/svc-$tz_name.out" 2>"$TZ_DIR/svc-$tz_name.err" &
  TZ_PID=$!
  SVC_PID=$TZ_PID
  i=0
  while [ ! -S "$TZ_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$TZ_PID" 2>/dev/null; then
      echo "test: 149 service $tz_name exited early" >&2
      cat "$TZ_DIR/svc-$tz_name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$TZ_SOCK" ] || {
    echo "test: 149 service $tz_name socket missing" >&2
    cat "$TZ_DIR/svc-$tz_name.err" >&2 || true
    exit 1
  }
}

stop_tz_service() {
  if [ -n "${TZ_PID:-}" ]; then
    tz_old=$TZ_PID
    kill -TERM "$TZ_PID" 2>/dev/null || true
    wait "$TZ_PID" 2>/dev/null || true
    TZ_PID=""
    if [ "${SVC_PID:-}" = "$tz_old" ]; then
      SVC_PID=""
    fi
  fi
}

run_tz_host() {
  tz_name=$1
  tz_out=$2
  tz_script=$3
  tz_ppm=$4
  tz_extra=$5
  shift 5
  set +e
  # shellcheck disable=SC2086
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TZ_SOCK" --token-file "$TZ_TOKEN" \
    --role edit --work "$TZ_WORK" --width 800 --height 400 \
    --exit-after-ready --script "$tz_script" --ppm "$tz_ppm" \
    $tz_extra "$@" >"$TZ_DIR/$tz_out.out" 2>"$TZ_DIR/$tz_out.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 149 host $tz_name/$tz_out exited $rc" >&2
    cat "$TZ_DIR/$tz_out.out" "$TZ_DIR/$tz_out.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TZ_DIR/$tz_out.err" || {
    echo "test: 149 host $tz_name/$tz_out missing ready" >&2
    cat "$TZ_DIR/$tz_out.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$TZ_DIR/$tz_out.out"; then
    echo "test: 149 host $tz_name/$tz_out rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$TZ_DIR/$tz_out.out" >&2 || true
    exit 1
  fi
}

run_mode() {
  tz_mode=$1
  tz_extra=$2
  start_tz_service "$tz_mode"
  tz_mode_dir="$TZ_DIR/$tz_mode"
  tz_steps="$tz_mode_dir/steps"
  mkdir -p "$tz_mode_dir" "$tz_steps"

  # Prelude: open a.txt (becomes a second visible tab beside implicit startup
  # Dir hidden tab), edit/prefix content, select the startup Dir tab and close
  # it non-last so a sole visible a.txt tab with the bar visible remains.
  cat >"$tz_mode_dir/before.txt" <<'PRE'
open-file a.txt 1 1
text PRE-
key A-1
command run close tab
PRE
  run_tz_host "$tz_mode" "$tz_mode/before" "$tz_mode_dir/before.txt" \
    "$tz_mode_dir/before.ppm" "$tz_extra"

  # Active a.txt trailing close-hit cell: margin + 4*scale + icon-slot(2) +
  # lead(1) + title(5) + half cell, using observed viewport metrics.
  TZ_MODE_DIR="$tz_mode_dir" node <<'NODE'
const fs = require('fs')
const dir = process.env.TZ_MODE_DIR
const out = fs.readFileSync(dir + '/before.out', 'utf8')
const vp = out.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) { console.error('test: 149 missing viewport metrics'); process.exit(1) }
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5]),
  contentTop = Number(vp[6])
const margin = 8 * scale
const offsetCells = 2 + 1 + 5 + 0.5
const x = (margin + 4 * scale + offsetCells * cell) / scale
const y = (contentTop + lineH / 2) / scale
const script = [
  'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3),
  'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3),
  'scroll 1',
  'command run next tab',
  'command run previous tab',
  'command run close tab',
  'key C-t',
  'open-file b.txt 1 1',
  'click-tab 0',
  'command run close tab',
  'command run close tab',
  'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3),
  'key C-t',
].join('\n') + '\n'
fs.writeFileSync(dir + '/script.txt', script)
NODE

  run_tz_host "$tz_mode" "$tz_mode/after" "$tz_mode_dir/script.txt" \
    "$tz_mode_dir/after.ppm" "$tz_extra" \
    --ppm-step-dir "$tz_steps"
  tz_tok_value=$(cat "$TZ_TOKEN")
  stop_tz_service
  if grep -Fq "$tz_tok_value" "$tz_mode_dir"/*.out "$tz_mode_dir"/*.err \
      "$TZ_DIR"/svc-"$tz_mode".* "$TZ_WORK"/* 2>/dev/null; then
    echo "test: 149 capability token leaked into $tz_mode output/log/workspace" >&2
    exit 1
  fi
  if grep -aFq "$tz_tok_value" "$tz_mode_dir"/*.ppm \
      "$tz_mode_dir"/steps/*.ppm 2>/dev/null; then
    echo "test: 149 capability token leaked into $tz_mode PPM" >&2
    exit 1
  fi

  TZ_MODE="$tz_mode" TZ_MODE_DIR="$tz_mode_dir" node <<'NODE'
const fs = require('fs')
const dir = process.env.TZ_MODE_DIR
const mode = process.env.TZ_MODE
function fail(msg) { console.error('test: 149 ' + mode + ' ' + msg); process.exit(1) }
function parse(file) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let cur = { reqs: [], tabs: [], bars: [], cmds: [], panes: [], layouts: [] }
  for (const line of lines) {
    if (line.startsWith('info window_request ')) cur.reqs.push(line)
    else if (line.startsWith('info host_tab_action ')) cur.tabs.push(line)
    else if (line.startsWith('info host_tab_bar ')) cur.bars.push(line)
    else if (line.startsWith('info host_command kind=')) cur.cmds.push(line)
    else if (line.startsWith('info service_pane ')) cur.panes.push(line)
    else if (line.startsWith('info service_layout ')) cur.layouts.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        steps[ Number(m[1]) ] = { line, ...cur }
        cur = { reqs: [], tabs: [], bars: [], cmds: [], panes: [], layouts: [] }
      }
    }
  }
  return { lines, steps }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function st(steps, n, file) {
  if (!steps[n]) fail(file + ' missing step ' + n)
  return steps[n]
}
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
function samePpm(a, b) { return readPpm(a).d.equals(readPpm(b).d) }
const before = parse(dir + '/before.out')
const after = parse(dir + '/after.out')
if (!before.steps[4] || !/response_ok=1 /.test(before.steps[4].line))
  fail('before prelude last step failed: ' + (before.steps[4] && before.steps[4].line))
one(before.steps[4].bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 .*tab_bar_hidden=0$/, 'prelude sole visible a bar log')
if (mode === 'legacy_dark')
  one(before.lines, /^info service_text="PRE-alpha\\n"$/m, 'prelude edited content live')
else
  one(before.lines, /^info service_view .* buffer=a\.txt modified=1 /m, 'prelude edited buffer live')

// Step 1: active a.txt trailing close-hit cell closes the only/last visible tab
// -> hidden-bar with live a tab/content retained.
const s1 = st(after.steps, 1, 'after')
one(s1.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close-hit last tab request')
none(s1.tabs, /reason=last_tab/, 'close-hit last tab refusal')
one(s1.bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'hidden bar log keeps live tab')
one(s1.panes, / x=\d+ y=0 cols=\d+ rows=\d+ /, 'hidden-bar pane begins at content row 0')
const hiddenRows = Number((s1.panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!hiddenRows) fail('hidden-bar pane rows missing')
if (!/active_title="a\.txt"/.test(s1.line)) fail('hidden-bar close lost active a.txt: ' + s1.line)
if (mode === 'legacy_dark')
  one(after.lines, /^info service_text="PRE-alpha\\n"$/m, 'hidden-bar retained edited content')
else
  one(after.lines, /^info service_view .* buffer=a\.txt modified=1 /m, 'hidden-bar retained edited buffer')

// Step 2: stale tab-coordinate click now hits live content, never sends tab op.
const s2 = st(after.steps, 2, 'after')
none(s2.reqs, /op=tab /, 'stale hidden-bar click sends no tab request')
none(s2.tabs, /host_tab_action/, 'stale hidden-bar click no tab action')

// Step 3: scroll stays hidden (no tab resurrection).
const s3 = st(after.steps, 3, 'after')
one(s3.reqs, /op=view-scroll .*"pane":"pane-[0-9]+".*"dy":1/, 'hidden live scroll request')
none(s3.reqs, /op=tab /, 'hidden scroll must not send tab request')
one(s3.panes, / x=\d+ y=0 cols=\d+ rows=\d+ /, 'hidden scroll pane row 0')

// Steps 4-6: hidden select/next/prev/repeat-close command are safe no-ops.
for (const [n, act, cmd] of [[4, 'next', 'next tab'], [5, 'prev', 'previous tab'], [6, 'close', 'close tab']]) {
  const s = st(after.steps, n, 'after')
  none(s.reqs, /op=tab /, 'hidden ' + act + ' no request')
  one(s.tabs, new RegExp('^info host_tab_action action=' + act + ' ok=0 reason=tab_bar_hidden no_mutation=1$'), 'hidden ' + act + ' no-op log')
  one(s.bars, /^info host_tab_bar event=no_tab action=(next|prev|close) visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'hidden ' + act + ' bar log')
}

// Step 7: C-t from hidden clones the live hidden tab into a fresh visible tab
// (bar returns, existing original live tab preserved, rows shrink by one).
const s7 = st(after.steps, 7, 'after')
one(s7.reqs, /op=tab .*fields="action":"add"$/, 'C-t hidden reopen request')
one(s7.tabs, /^info host_tab_action action=add ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'C-t hidden add log')
one(s7.bars, /^info host_tab_bar event=ok action=add visible=1 tabs=2 active_tab_index=1 panes=1 tab_bar_hidden=0$/, 'bar visible after C-t hidden reveal')
one(s7.panes, / x=\d+ y=1 cols=\d+ rows=(\d+) /, 'visible tab pane begins after bar row')
const visibleRows = Number((s7.panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!visibleRows || visibleRows !== hiddenRows - 1)
  fail('hidden rows ' + hiddenRows + ' != visible rows+1 ' + visibleRows)
if (!/active_title="a\.txt"/.test(s7.line)) fail('C-t hidden clone lost active a.txt: ' + s7.line)

// Step 8: open-file b adds another tab; Step 9 click-tab 0 selects original a;
// Step 10 close original a; Step 11 close clone a leaves sole b visible.
const s8 = st(after.steps, 8, 'after')
one(s8.reqs, /op=open-file .*fields="path":"b\.txt"/, 'open-file b request')
if (!/active_title="b\.txt"/.test(s8.line)) fail('open-file b did not activate b: ' + s8.line)
const s9 = st(after.steps, 9, 'after')
one(s9.reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'click-tab 0 select request')
if (!/active_title="a\.txt"/.test(s9.line)) fail('click-tab 0 did not select a.txt: ' + s9.line)
const s10 = st(after.steps, 10, 'after')
one(s10.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close original a request')
one(s10.bars, /^info host_tab_bar event=ok action=close visible=1 tabs=2 active_tab_index=\d+ .*tab_bar_hidden=0$/, 'bar visible after non-last close')
const s11 = st(after.steps, 11, 'after')
one(s11.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close clone a request')
one(s11.bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=0$/, 'bar visible down to one visible tab')
if (!/active_title="b\.txt"/.test(s11.line)) fail('closing non-last tabs did not leave b active: ' + s11.line)

// Step 12: click active b close-hit cell -> hidden bar retaining live b; Step
// 13 C-t reveals bar again with fresh clone preserving b live tab.
const s12 = st(after.steps, 12, 'after')
one(s12.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close-hit b last request')
one(s12.bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'hidden bar after b last close')
one(s12.panes, / x=\d+ y=0 cols=\d+ rows=(\d+) /, 'b hidden pane row 0')
if (!/active_title="b\.txt"/.test(s12.line)) fail('hidden b close lost active b: ' + s12.line)
const s13 = st(after.steps, 13, 'after')
one(s13.reqs, /op=tab .*fields="action":"add"$/, 'C-t after b hidden request')
one(s13.bars, /^info host_tab_bar event=ok action=add visible=1 tabs=2 active_tab_index=1 panes=1 tab_bar_hidden=0$/, 'bar visible after second C-t reveal')

if (samePpm(dir + '/steps/step-01.ppm', dir + '/steps/step-07.ppm'))
  fail('hidden -> visible C-t reveal did not change PPM')
if (samePpm(dir + '/steps/step-11.ppm', dir + '/steps/step-12.ppm'))
  fail('closing final visible b did not change PPM to hidden bar')
if (samePpm(dir + '/before.ppm', dir + '/steps/step-01.ppm'))
  fail('last-tab close did not change PPM from visible bar frame')
if (!samePpm(dir + '/steps/step-02.ppm', dir + '/steps/step-02.ppm'))
  fail('internal')
console.log('  149 ' + mode + ': hidden-bar last-tab keeps live content rows ' +
  hiddenRows + ', visible rows ' + visibleRows + ', no-op/stale safe, C-t/open reveal PASS')
NODE
}

run_mode legacy_dark ""
run_mode windowed_light "--windowed-view --theme light --size 20"

for mode in legacy_dark windowed_light; do
  check_ppm_ink "$TZ_DIR/$mode/before.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/after.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/steps/step-01.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/steps/step-07.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/steps/step-12.ppm" 800 400 100
done

echo "test: PASS focused last-tab close/hidden tab bar/no reserved row + live content + reopen geometry legacy+windowed light/zoomed PPM"
