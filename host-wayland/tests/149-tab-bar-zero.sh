#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 149. Focused last-tab / 0-tab tab-bar visibility and geometry regression:
#      close tabs one-by-one including the last via the active tab trailing
#      close-hit cell click, verify 0 tabs + tab bar hidden with no reserved
#      row (service pane y=0/full rows, PPM identical across redraw/focus/
#      scroll/no-op clicks), verify stale tab clicks consume nothing, then
#      reopen via C-t / open-file and verify the bar/geometry/click mapping
#      return. Runs legacy dark default size and windowed light zoomed size.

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

  cat >"$tz_mode_dir/before.txt" <<'EOF'
open-file a.txt 1 1
EOF
  run_tz_host "$tz_mode" "$tz_mode/before" "$tz_mode_dir/before.txt" \
    "$tz_mode_dir/before.ppm" "$tz_extra"

  # Compute the active tab trailing close-hit cell center from the observed
  # viewport metrics (margin=8*scale, tabs start after 4*scale + 2-cell icon
  # slot; a.txt title=5 cells, entry lead=1 cell -> close-hit cell 6, the cell
  # after the title where the removed `]` bracket used to be).
  TZ_MODE_DIR="$tz_mode_dir" node <<'NODE'
const fs = require('fs')
const dir = process.env.TZ_MODE_DIR
const out = fs.readFileSync(dir + '/before.out', 'utf8')
const vp = out.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) { console.error('test: 149 missing viewport metrics'); process.exit(1) }
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5]),
  contentTop = Number(vp[6])
const margin = 8 * scale
const offsetCells = 2 + 1 + 5 + 0.5 // icon slot + lead + a.txt title + half cell
const x = (margin + 4 * scale + offsetCells * cell) / scale
const y = (contentTop + lineH / 2) / scale
fs.writeFileSync(dir + '/click.txt',
  'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3) + '\n')
const script = fs.readFileSync(dir + '/click.txt', 'utf8') + [
  'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3),
  'scroll 1',
  'key C-x C-p',
  'command run next tab',
  'command run close tab',
  'click active 0 0',
  'key C-t',
  'open-file b.txt 1 1',
  'click-tab 0',
  'command run close tab',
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
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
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
function seqOf(st) {
  const m = st.line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
const before = parse(dir + '/before.out')
const after = parse(dir + '/after.out')
if (!before.steps[1] || !/response_ok=1 /.test(before.steps[1].line))
  fail('before open-file step failed')
one(before.steps[1].reqs, /op=open-file .*fields="path":"a\.txt"/, 'before open-file request')
const baseSeq = seqOf(before.steps[1])

// Step 1: click active a.txt trailing close-hit cell -> closes only/last tab.
const s1 = st(after.steps, 1, 'after')
one(s1.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close-hit last tab request')
none(s1.tabs, /reason=last_tab/, 'close-hit last tab refusal')
one(s1.bars, /^info host_tab_bar event=ok action=close visible=0 tabs=0 active_tab_index=-1 /, 'bar hidden after close-hit close')
one(s1.panes, / x=\d+ y=0 cols=\d+ rows=\d+ /, '0-tab pane begins at content row 0')
const hiddenRows = Number((s1.panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!hiddenRows) fail('0-tab pane rows missing')

// Steps 2-7: stale tab-bar click, scroll, focus/tab no-ops, command no-ops
// and pane click must consume nothing and leave the hidden bar/frame stable.
const s2 = st(after.steps, 2, 'after')
none(s2.reqs, /op=tab /, 'stale tab-bar click must not send tab request')
none(s2.reqs, /./, 'stale tab-bar click on blank pane must consume nothing')
const s3 = st(after.steps, 3, 'after')
one(s3.reqs, /op=view-scroll .*"pane":"pane-[0-9]+","dy":1$/, '0-tab scroll request')
none(s3.reqs, /op=tab /, '0-tab scroll must not send tab request')
const s4 = st(after.steps, 4, 'after')
none(s4.reqs, /op=tab /, '0-tab prev no request')
one(s4.tabs, /^info host_tab_action action=prev ok=0 reason=no_tab no_mutation=1$/, '0-tab prev no_tab log')
one(s4.bars, /^info host_tab_bar event=no_tab action=prev visible=0 tabs=0 active_tab_index=-1 /, '0-tab prev hidden bar log')
const s5 = st(after.steps, 5, 'after')
none(s5.reqs, /op=tab /, '0-tab next command no request')
one(s5.cmds, /host_command kind=execute command="next tab" source=direct context=service ok=0 result=noop/, '0-tab next command noop')
one(s5.bars, /^info host_tab_bar event=no_tab action=next visible=0 tabs=0 active_tab_index=-1 /, '0-tab next hidden bar log')
const s6 = st(after.steps, 6, 'after')
none(s6.reqs, /op=tab /, '0-tab close command no request')
one(s6.cmds, /host_command kind=execute command="close tab" source=direct context=service ok=0 result=noop/, '0-tab close command noop')
one(s6.bars, /^info host_tab_bar event=no_tab action=close visible=0 tabs=0 active_tab_index=-1 /, '0-tab close hidden bar log')
const s7 = st(after.steps, 7, 'after')
none(s7.reqs, /op=tab /, '0-tab blank pane click no tab request')
one(s3.panes, / x=\d+ y=0 cols=\d+ rows=\d+ /, '0-tab scroll step pane row0')
for (const n of [2, 3, 4, 5, 6, 7]) {
  if (!samePpm(dir + '/steps/step-01.ppm', dir + '/steps/step-' + String(n).padStart(2, '0') + '.ppm'))
    fail('hidden-bar frame changed at step ' + n)
}

// Step 8: C-t from 0 tabs creates the first scratch tab/bar again.
const s8 = st(after.steps, 8, 'after')
one(s8.reqs, /op=tab .*fields="action":"add"$/, 'C-t reopen request')
one(s8.tabs, /^info host_tab_action action=add ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'C-t reopen log')
one(s8.bars, /^info host_tab_bar event=ok action=add visible=1 tabs=1 active_tab_index=0 /, 'bar visible after C-t reopen')
one(s8.panes, / x=\d+ y=1 cols=\d+ rows=(\d+) /, '1-tab pane begins after tab bar row')
const visibleRows = Number((s8.panes.slice(-1)[0].match(/ rows=(\d+) /) || [])[1])
if (!visibleRows || visibleRows !== hiddenRows - 1)
  fail('hidden pane rows ' + hiddenRows + ' != visible rows+1 ' + visibleRows)
if (samePpm(dir + '/steps/step-07.ppm', dir + '/steps/step-08.ppm'))
  fail('reopening tab did not change PPM')

// Step 9: open-file b.txt adds second tab; Step 10 click-tab 0 selects first;
// Step 11 close tab removes non-last tab leaving one visible bar.
const s9 = st(after.steps, 9, 'after')
one(s9.reqs, /op=open-file .*fields="path":"b\.txt"/, 'open-file second tab request')
one(s9.reqs, /op=open-file .*/, 'open-file second tab')
if (!/active_title="b\.txt"/.test(s9.line)) fail('open-file did not activate b.txt: ' + s9.line)
const s10 = st(after.steps, 10, 'after')
one(s10.reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'reappeared bar click-tab select')
if (!/active_title="\*scratch\*"/.test(s10.line))
  fail('click-tab 0 after reopen did not select scratch tab: ' + s10.line)
const s11 = st(after.steps, 11, 'after')
one(s11.reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close non-last tab request')
one(s11.tabs, /^info host_tab_action action=close ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'close non-last tab log')
one(s11.bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 /, 'bar visible after non-last close')
if (!/active_title="b\.txt"/.test(s11.line))
  fail('non-last close did not return to b.txt tab: ' + s11.line)
if (samePpm(dir + '/steps/step-08.ppm', dir + '/steps/step-09.ppm'))
  fail('open-file second tab did not change PPM')
if (samePpm(dir + '/steps/step-09.ppm', dir + '/steps/step-10.ppm'))
  fail('click-tab select after reopen did not change PPM')
if (samePpm(dir + '/steps/step-10.ppm', dir + '/steps/step-11.ppm'))
  fail('non-last close did not change PPM')
if (samePpm(dir + '/before.ppm', dir + '/steps/step-01.ppm'))
  fail('last-tab close did not change PPM from visible bar frame')
const closeReq = s1.reqs.find(l => /op=tab .*fields="action":"close"/.test(l)) || ''
const closeBase = Number((closeReq.match(/base_seq=(\d+)/) || [])[1])
if (!closeBase || seqOf(s1) !== closeBase + 1 || seqOf(s1) <= baseSeq)
  fail('last-tab close seq mismatch base=' + closeBase + ' step=' + seqOf(s1) +
    ' before=' + baseSeq)
console.log('  149 ' + mode + ': close-hit close last -> hidden bar rows ' +
  hiddenRows + ', stale clicks/scroll/no-ops stable, reopen rows ' +
  visibleRows + ' + select/close geometry PASS')
NODE
}

run_mode legacy_dark ""
run_mode windowed_light "--windowed-view --theme light --size 20"

for mode in legacy_dark windowed_light; do
  check_ppm_ink "$TZ_DIR/$mode/before.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/after.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/steps/step-01.ppm" 800 400 100
  check_ppm_ink "$TZ_DIR/$mode/steps/step-08.ppm" 800 400 100
done

echo "test: PASS focused last-tab close/hidden tab bar/no reserved row + reopen geometry legacy+windowed light/zoomed PPM"
