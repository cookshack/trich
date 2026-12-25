#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M8-T17 touchpad smooth accumulation + kinetic fling under headless Weston:
# fractional faster mapping, multi-tick decaying fling with service pane/PPM
# movement, wheel/discrete/value120 no-fling, horizontal safety, cancel on
# button/new input/key, bounded fling distance, scroll bounds stop, and
# event-loop idle/exit liveness.
M8_DIR="$TMP/m8t17"
M8_RUNTIME="$M8_DIR/runtime"
M8_WORK="$M8_DIR/work"
M8_SOCK="$M8_RUNTIME/context.sock"
M8_TOKEN="$M8_RUNTIME/token"
M8_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M8_RUNTIME" "$M8_WORK"
chmod 700 "$M8_RUNTIME"
m8_mkfile() {
  m8_path=$1
  m8_count=$2
  m8_i=1
  while [ "$m8_i" -le "$m8_count" ]; do
    printf 'line %03d\n' "$m8_i" >>"$m8_path"
    m8_i=$((m8_i + 1))
  done
}
m8_mkfile "$M8_WORK/small.txt" 40
m8_mkfile "$M8_WORK/fling.txt" 300
m8_mkfile "$M8_WORK/wheel.txt" 100
m8_mkfile "$M8_WORK/horiz.txt" 100
m8_mkfile "$M8_WORK/cancel.txt" 100
m8_mkfile "$M8_WORK/cap.txt" 400
m8_mkfile "$M8_WORK/bounds.txt" 24
m8_mkfile "$M8_WORK/live.txt" 100
"$GO_WRAPPER" --service socket --runtime-dir "$M8_RUNTIME" --work "$M8_WORK" \
  --context-id ctx-host-m8t17 --role command --subscribe-queue 8 \
  --response-queue 256 --opencode-fixture "$M8_FIXTURE" \
  >"$M8_DIR/svc.out" 2>"$M8_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M8_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M8-T17 socket service exited early" >&2
    cat "$M8_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M8_SOCK" ] || {
  echo "test: M8-T17 context socket did not appear" >&2
  cat "$M8_DIR/svc.err" >&2 || true
  exit 1
}
M8_TOKEN_VALUE=$(cat "$M8_TOKEN")

run_m8_host() {
  m8_name=$1
  m8_script=$2
  m8_steps=$3
  shift 3
  mkdir -p "$m8_steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --socket "$M8_SOCK" --token-file "$M8_TOKEN" --role edit \
    --script "$m8_script" --ppm-step-dir "$m8_steps" \
    --ppm "$M8_DIR/$m8_name.ppm" --width 800 --height 400 "$@" \
    >"$M8_DIR/$m8_name.out" 2>"$M8_DIR/$m8_name.err"
  m8_rc=$?
  set -e
  if [ "$m8_rc" -ne 0 ]; then
    echo "test: M8-T17 host $m8_name exited $m8_rc" >&2
    cat "$M8_DIR/$m8_name.out" "$M8_DIR/$m8_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M8_DIR/$m8_name.err" || {
    echo "test: M8-T17 host $m8_name missing ready stage" >&2
    cat "$M8_DIR/$m8_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M8_DIR/$m8_name.out"; then
    echo "test: M8-T17 host $m8_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M8_DIR/$m8_name.out" >&2 || true
    exit 1
  fi
}

cat >"$M8_DIR/small.txt" <<'EOF'
open-file small.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 3 0
axis-at vertical 3 16
axis-at vertical 3 32
axis-at vertical 2 48
axis-at vertical 2 64
axis-at vertical 2 80
axis-at vertical 1 96
EOF
run_m8_host small "$M8_DIR/small.txt" "$M8_DIR/steps-small" --exit-after-ready
node - "$M8_DIR/small.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = pending.concat([line])
      pending = []
    }
  } else pending.push(line)
}
function fail(msg) { console.error('test: M8-T17 small ' + msg); process.exit(1) }
function scrolls(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n].filter(l => /op=view-scroll/.test(l))
}
for (const n of [ 1, 3, 4, 5, 7, 8, 9 ]) {
  if (scrolls(n).length !== 0)
    fail('unexpected scroll at step ' + n + ': ' + JSON.stringify(scrolls(n)))
}
if (scrolls(2).length !== 1 || !/"dy":-10000$/.test(scrolls(2)[0]))
  fail('reset scroll step missing: ' + JSON.stringify(scrolls(2)))
for (const n of [ 6, 10 ]) {
  const s = scrolls(n)
  if (s.length !== 1) fail('step ' + n + ' expected 1 view-scroll got ' + JSON.stringify(s))
  if (!/fields="pane":"[^"]+","dy":1$/.test(s[0])) fail('step ' + n + ' expected dy=1: ' + s[0])
}
if (lines.some(l => l.startsWith('info pointer axis_fling ')))
  fail('slow touchpad mapping unexpectedly started a fling')
if (lines.some(l => l.startsWith('info pointer scroll_tick ')))
  fail('slow touchpad mapping unexpectedly ticked a fling')
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=2 /.test(panes[panes.length - 1]))
  fail('service pane did not end at first_line=2: ' + JSON.stringify(panes.slice(-3)))
NODE
check_ppm_ink "$M8_DIR/steps-small/step-05.ppm" 800 400 100
check_ppm_ink "$M8_DIR/steps-small/step-06.ppm" 800 400 100
check_ppm_ink "$M8_DIR/small.ppm" 800 400 100
if cmp -s "$M8_DIR/steps-small/step-05.ppm" "$M8_DIR/steps-small/step-06.ppm"; then
  echo "test: M8-T17 small touchpad scroll did not change rendered frame" >&2
  exit 1
fi
echo "test: PASS M8-T17 touchpad fractional mapping (small events prompt, remainder preserved)"

cat >"$M8_DIR/fling.txt" <<'EOF'
open-file fling.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 10 0
axis-at vertical 10 16
axis-at vertical 10 32
axis-stop vertical
scroll-tick 16
scroll-tick 16
scroll-tick 16
scroll-tick 16
scroll-tick 1600
EOF
run_m8_host fling "$M8_DIR/fling.txt" "$M8_DIR/steps-fling" --exit-after-ready
node - "$M8_DIR/fling.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = pending.concat([line])
      pending = []
    }
  } else pending.push(line)
}
function fail(msg) { console.error('test: M8-T17 fling ' + msg); process.exit(1) }
const starts = lines.filter(l => l.startsWith('info pointer axis_fling start=1 '))
if (starts.length !== 1) fail('expected 1 fling start got ' + JSON.stringify(starts))
const vm = starts[0].match(/velocity=([0-9.]+)/)
if (!vm || Math.abs(Number(vm[1]) - 78.125) > 0.01)
  fail('unaexpected fling start velocity: ' + starts[0])
const ticks = []
let stopIdx = -1
let stopLine = ''
lines.forEach((l, i) => {
  if (l.startsWith('info pointer scroll_tick ')) {
    const m = l.match(/tick=(\d+) dt=([0-9.]+) steps=(-?\d+) velocity=([0-9.]+) accum=([0-9.]+) total=([0-9.]+)/)
    if (!m) fail('bad scroll_tick line: ' + l)
    ticks.push({ i, tick: Number(m[1]), steps: Number(m[3]), velocity: Number(m[4]), total: Number(m[6]) })
  } else if (l.startsWith('info pointer axis_fling start=0 ')) {
    stopIdx = i
    stopLine = l
  }
})
if (ticks.length < 20) fail('expected multi-tick fling got ' + ticks.length)
if (!/reason=velocity /.test(stopLine)) fail('fling did not stop on min velocity: ' + stopLine)
for (let i = 1; i < ticks.length; i++)
  if (ticks[i].velocity >= ticks[i - 1].velocity)
    fail('fling velocity did not decay at tick ' + ticks[i].tick)
if (stopIdx < ticks[ticks.length - 1].i) fail('stop logged before last tick')
if (lines.slice(stopIdx + 1).some(l => l.startsWith('info pointer scroll_tick ')))
  fail('scroll_tick logged after fling stop')
const sum = ticks.reduce((a, t) => a + t.steps, 0)
if (sum < 15 || sum > 120)
  fail('fling distance out of expected range: ' + sum)
if (steps[7].some(l => /op=view-scroll/.test(l)))
  fail('axis-stop should not emit a scroll request before a tick')
if (!steps[8].some(l => /op=view-scroll .*"dy":1$/.test(l)))
  fail('first fling tick did not scroll one line: ' + JSON.stringify(steps[8]))
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=25 /.test(panes[panes.length - 1]))
  fail('service pane did not end at fling first_line=25: ' + JSON.stringify(panes.slice(-3)))
NODE
check_ppm_ink "$M8_DIR/steps-fling/step-07.ppm" 800 400 100
check_ppm_ink "$M8_DIR/steps-fling/step-08.ppm" 800 400 100
check_ppm_ink "$M8_DIR/fling.ppm" 800 400 100
if cmp -s "$M8_DIR/steps-fling/step-07.ppm" "$M8_DIR/steps-fling/step-08.ppm"; then
  echo "test: M8-T17 fling tick did not change rendered frame" >&2
  exit 1
fi
echo "test: PASS M8-T17 axis-stop kinetic fling multi-tick decay/stop + pane/PPM movement"

cat >"$M8_DIR/wheel.txt" <<'EOF'
open-file wheel.txt 1 1
scroll -10000
axis-source wheel
axis-discrete vertical 1
axis vertical 15
axis-value120 vertical 120
axis vertical 0
axis vertical 15
axis vertical 10
axis-at vertical 15 0
axis-at vertical 15 16
axis-at vertical 15 32
axis-stop vertical
axis-source wheel_tilt
axis horizontal 15
scroll-tick 160
EOF
run_m8_host wheel "$M8_DIR/wheel.txt" "$M8_DIR/steps-wheel" --exit-after-ready
node - "$M8_DIR/wheel.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = pending.concat([line])
      pending = []
    }
  } else pending.push(line)
}
function fail(msg) { console.error('test: M8-T17 wheel ' + msg); process.exit(1) }
function scrolls(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n].filter(l => /op=view-scroll/.test(l))
}
for (const n of [ 5, 7, 8, 9, 10, 11, 12 ]) {
  const s = scrolls(n)
  if (s.length !== 1 || !/fields="pane":"[^"]+","dy":1$/.test(s[0]))
    fail('wheel step ' + n + ' expected one dy=1 scroll: ' + JSON.stringify(s))
}
for (const n of [ 1, 3, 4, 6, 13, 14, 15, 16 ]) {
  if (scrolls(n).length !== 0)
    fail('wheel step ' + n + ' unexpected scroll: ' + JSON.stringify(scrolls(n)))
}
if (scrolls(2).length !== 1 || !/"dy":-10000$/.test(scrolls(2)[0]))
  fail('wheel reset scroll step missing: ' + JSON.stringify(scrolls(2)))
if (lines.some(l => l.startsWith('info pointer axis_fling start=1 ')))
  fail('wheel/discrete/value120 unexpectedly started a fling')
if (lines.some(l => l.startsWith('info pointer scroll_tick ')))
  fail('wheel/discrete/value120 unexpectedly produced fling ticks')
if (!lines.some(l => /^pointer axis_discrete axis=0 name=vertical discrete=1 clamped=1$/.test(l)))
  fail('missing discrete wheel log')
if (!lines.some(l => /^pointer axis_value120 axis=0 name=vertical value120=120 accum=1\.00$/.test(l)))
  fail('missing value120=120 -> 1 notch log')
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=7 /.test(panes[panes.length - 1]))
  fail('wheel service pane did not end at first_line=7: ' + JSON.stringify(panes.slice(-3)))
NODE
echo "test: PASS M8-T17 wheel/discrete/value120 notch mapping no fling"

cat >"$M8_DIR/horiz.txt" <<'EOF'
open-file horiz.txt 1 1
scroll -10000
axis-source finger
axis-at horizontal 40 0
axis-at horizontal 40 16
axis-at horizontal 40 32
axis-stop horizontal
scroll-tick 16
scroll-tick 160
EOF
run_m8_host horiz "$M8_DIR/horiz.txt" "$M8_DIR/steps-horiz" --exit-after-ready
node - "$M8_DIR/horiz.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: M8-T17 horiz ' + msg); process.exit(1) }
if (lines.some(l => /op=view-scroll/.test(l) && !/"dy":-10000$/.test(l)))
  fail('horizontal swipe emitted a vertical scroll request')
if (lines.some(l => l.startsWith('info pointer axis_fling start=1 ')))
  fail('horizontal swipe started a vertical fling')
if (lines.some(l => l.startsWith('info pointer scroll_tick ')))
  fail('horizontal swipe produced vertical fling ticks')
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=0 /.test(panes[panes.length - 1]))
  fail('horizontal swipe moved vertical first_line: ' + JSON.stringify(panes.slice(-3)))
NODE
check_ppm_ink "$M8_DIR/horiz.ppm" 800 400 100
echo "test: PASS M8-T17 horizontal finger swipe/fling never moves vertical scroll"

cat >"$M8_DIR/cancel.txt" <<'EOF'
open-file cancel.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 10 0
axis-at vertical 10 16
axis-at vertical 10 32
axis-stop vertical
scroll-tick 16
pointer-button
scroll-tick 16
axis-at vertical 10 80
axis-at vertical 10 96
axis-at vertical 10 112
axis-stop vertical
scroll-tick 16
axis-at vertical 10 160
scroll-tick 16
axis-at vertical 10 400
axis-at vertical 10 416
axis-at vertical 10 432
axis-stop vertical
scroll-tick 16
axis-at horizontal 40 464
scroll-tick 16
axis-at vertical 10 640
axis-at vertical 10 656
axis-at vertical 10 672
axis-stop vertical
scroll-tick 16
key Left
scroll-tick 16
EOF
run_m8_host cancel "$M8_DIR/cancel.txt" "$M8_DIR/steps-cancel" --exit-after-ready
node - "$M8_DIR/cancel.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = pending.concat([line])
      pending = []
    }
  } else pending.push(line)
}
function fail(msg) { console.error('test: M8-T17 cancel ' + msg); process.exit(1) }
function has(n, re) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n].some(l => re.test(l))
}
const starts = lines.filter(l => l.startsWith('info pointer axis_fling start=1 '))
if (starts.length !== 4) fail('expected 4 fling starts got ' + starts.length)
const stops = lines.filter(l => l.startsWith('info pointer axis_fling start=0 '))
  .map(l => (l.match(/reason=(\w+)/) || [])[1])
if (JSON.stringify(stops) !== JSON.stringify([ 'button', 'new_axis', 'new_axis', 'key' ]))
  fail('cancel reasons mismatch: ' + JSON.stringify(stops))
const tickCount = lines.filter(l => l.startsWith('info pointer scroll_tick ')).length
if (tickCount !== 4) fail('expected 4 fling ticks got ' + tickCount)
if (!has(9, /axis_fling start=0 .*reason=button/) || has(9, /scroll_tick/))
  fail('pointer-button step did not cancel fling')
if (has(10, /scroll_tick|op=view-scroll/))
  fail('fling ticked after pointer-button cancel')
if (!has(15, /scroll_tick/) || !has(16, /axis_fling start=0 .*reason=new_axis/)
    || has(16, /scroll_tick/) || has(17, /scroll_tick|op=view-scroll/))
  fail('new vertical axis input did not cancel/replace fling')
if (!has(22, /scroll_tick/) || !has(23, /axis_fling start=0 .*reason=new_axis/)
    || has(23, /op=view-scroll/) || has(24, /scroll_tick|op=view-scroll/))
  fail('new horizontal axis input did not cancel fling cleanly')
if (!has(29, /scroll_tick/) || !has(30, /axis_fling start=0 .*reason=key/)
    || has(30, /scroll_tick/) || has(31, /scroll_tick|op=view-scroll/))
  fail('keyboard input did not cancel fling')
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=([1-9][0-9]*) /.test(panes[panes.length - 1]))
  fail('cancel run pane did not scroll')
NODE
check_ppm_ink "$M8_DIR/cancel.ppm" 800 400 100
echo "test: PASS M8-T17 fling cancel on pointer button/new axis/key"

cat >"$M8_DIR/cap.txt" <<'EOF'
open-file cap.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 100 0
axis-at vertical 100 16
axis-at vertical 100 32
axis-stop vertical
scroll-tick 2000
EOF
run_m8_host cap "$M8_DIR/cap.txt" "$M8_DIR/steps-cap" --exit-after-ready
node - "$M8_DIR/cap.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: M8-T17 cap ' + msg); process.exit(1) }
const starts = lines.filter(l => l.startsWith('info pointer axis_fling start=1 '))
if (starts.length !== 1) fail('expected 1 fling start got ' + starts.length)
if (!/velocity=600\.000 /.test(starts[0])) fail('fling start velocity was not clamped: ' + starts[0])
let sum = 0
let count = 0
let stopIdx = -1
let stopLine = ''
lines.forEach((l, i) => {
  if (l.startsWith('info pointer scroll_tick ')) {
    const m = l.match(/steps=(-?\d+) /)
    if (!m) fail('bad scroll_tick line: ' + l)
    sum += Math.abs(Number(m[1]))
    count++
  } else if (l.startsWith('info pointer axis_fling start=0 ')) {
    stopIdx = i
    stopLine = l
  }
})
if (count < 10 || count > 100)
  fail('fling tick count out of bounded range: ' + count)
if (sum < 100 || sum > 120)
  fail('fling scroll distance out of bounded range: ' + sum)
if (!/reason=distance /.test(stopLine))
  fail('fling did not stop at distance cap: ' + stopLine)
const tm = stopLine.match(/total=([0-9.]+)/)
if (!tm || Number(tm[1]) > 120.0001 || Number(tm[1]) < 119.999)
  fail('fling total cap mismatch: ' + stopLine)
if (stopIdx < 0 || lines.slice(stopIdx + 1).some(l => l.startsWith('info pointer scroll_tick ')))
  fail('fling continued past stop cap')
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=157 /.test(panes[panes.length - 1]))
  fail('capped fling service pane first_line mismatch: ' + JSON.stringify(panes.slice(-3)))
NODE
check_ppm_ink "$M8_DIR/cap.ppm" 800 400 100
echo "test: PASS M8-T17 fling distance cap bounded (no runaway)"

cat >"$M8_DIR/bounds.txt" <<'EOF'
open-file bounds.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 100 0
axis-at vertical 100 16
axis-at vertical 100 32
axis-stop vertical
scroll-tick 16
scroll-tick 16
EOF
run_m8_host bounds "$M8_DIR/bounds.txt" "$M8_DIR/steps-bounds" --exit-after-ready
node - "$M8_DIR/bounds.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: M8-T17 bounds ' + msg); process.exit(1) }
const ticks = lines.filter(l => l.startsWith('info pointer scroll_tick '))
if (ticks.length !== 1)
  fail('expected fling to stop after one bounds tick got ' + ticks.length)
if (!/steps=0 /.test(ticks[0]))
  fail('bounds tick should emit zero lines: ' + ticks[0])
const stops = lines.filter(l => l.startsWith('info pointer axis_fling start=0 '))
if (stops.length !== 1 || !/reason=bounds /.test(stops[0]))
  fail('fling did not stop cleanly at bounds: ' + JSON.stringify(stops))
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
// 25 logical lines (24 written lines + trailing newline) minus 18 content
// rows below the per-pane modeline clamps the bottom start at 7. The no-tab
// host (156/157) reclaims the old tab-bar row for one extra content row.
if (!panes.length || !/first_line=7 /.test(panes[panes.length - 1]))
  fail('bounded pane final first_line mismatch: ' + JSON.stringify(panes.slice(-3)))
NODE
check_ppm_ink "$M8_DIR/bounds.ppm" 800 400 100
echo "test: PASS M8-T17 fling stops cleanly at scroll bounds"

cat >"$M8_DIR/live.txt" <<'EOF'
open-file live.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 10 0
axis-at vertical 10 16
axis-at vertical 10 32
axis-stop vertical
EOF
run_m8_host live "$M8_DIR/live.txt" "$M8_DIR/steps-live" --exit-after-ms 450
require_stage "$M8_DIR/live.err" event_loop
require_stage "$M8_DIR/live.err" exit
grep -q '^info host_detach reason=exit_after_ms' "$M8_DIR/live.out" || {
  echo "test: M8-T17 live fling host did not detach at exit_after_ms" >&2
  tail -n 20 "$M8_DIR/live.out" >&2 || true
  exit 1
}
grep -q '^info pointer axis_fling start=1 ' "$M8_DIR/live.out" || {
  echo "test: M8-T17 live fling did not start" >&2
  cat "$M8_DIR/live.out" >&2 || true
  exit 1
}
live_ticks=$(grep -c '^info pointer scroll_tick ' "$M8_DIR/live.out" || true)
if [ "$live_ticks" -lt 2 ]; then
  echo "test: M8-T17 event loop did not tick fling (ticks=$live_ticks)" >&2
  cat "$M8_DIR/live.out" >&2 || true
  exit 1
fi
check_ppm_ink "$M8_DIR/live.ppm" 800 400 100
echo "test: PASS M8-T17 kinetic fling ticks in event loop and detach/exit not blocked (ticks=$live_ticks)"

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  /usr/bin/time -f '%e %U %S' -o "$M8_DIR/idle.time" \
  timeout 10 "$BIN" --socket "$M8_SOCK" --token-file "$M8_TOKEN" --role edit \
  --exit-after-ms 250 --width 800 --height 400 \
  >"$M8_DIR/idle.out" 2>"$M8_DIR/idle.err"
idle_rc=$?
set -e
[ "$idle_rc" -eq 0 ] || {
  echo "test: M8-T17 idle host exited $idle_rc" >&2
  cat "$M8_DIR/idle.out" "$M8_DIR/idle.err" >&2 || true
  exit 1
}
grep -q '^info host_detach reason=exit_after_ms' "$M8_DIR/idle.out" || {
  echo "test: M8-T17 idle host did not detach" >&2
  cat "$M8_DIR/idle.out" >&2 || true
  exit 1
}
require_stage "$M8_DIR/idle.err" event_loop
require_stage "$M8_DIR/idle.err" exit
if grep -q '^info pointer axis_fling \|^info pointer scroll_tick ' "$M8_DIR/idle.out"; then
  echo "test: M8-T17 idle host unexpectedly ran fling work" >&2
  exit 1
fi
awk '{ if ($1 < 0.15 || $1 > 5.0 || ($2 + $3) > 0.8) { print "test: M8-T17 idle timing/spin out of range: " $0 > "/dev/stderr"; exit 1 } }' "$M8_DIR/idle.time" || exit 1
echo "test: PASS M8-T17 idle event loop sleeps until exit deadline without busy spin ($(cat "$M8_DIR/idle.time"))"

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M8-T17 context died after host runs" >&2
  exit 1
}
for m8_f in "$M8_DIR"/*.out "$M8_DIR"/*.err "$M8_DIR"/svc.* \
  "$M8_DIR"/*.time "$M8_WORK"/*; do
  [ -f "$m8_f" ] || continue
  if grep -Fq "$M8_TOKEN_VALUE" "$m8_f"; then
    echo "test: M8-T17 capability token leaked into $m8_f" >&2
    exit 1
  fi
done
cat >"$M8_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M8_SOCK" --token-file "$M8_TOKEN" --role command \
  --session ses_m8t17_quit <"$M8_DIR/quit.jsonl" \
  >"$M8_DIR/quit.out" 2>"$M8_DIR/quit.err"
set +e
wait "$SVC_PID"
m8_rc=$?
set -e
SVC_PID=""
[ "$m8_rc" -eq 0 ] || {
  echo "test: M8-T17 service quit exit want 0 got $m8_rc" >&2
  cat "$M8_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M8_SOCK" ] && [ ! -e "$M8_TOKEN" ] || {
  echo "test: M8-T17 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M8-T17 touchpad smooth accumulation + kinetic fling/cancel/cap/bounds/wheel/horizontal/idle under Weston"

# M8-T17S frame-paced async scroll coalescing/benchmark evidence under headless
# Weston: --async-scroll queues touchpad/axis flushes and coalesces them into a
# single nonblocking service view-scroll on settle, and the interactive event
# loop runs the async pipeline automatically with multiple fling ticks folded
# into fewer per-frame requests (summary timings/coalescing, PPM, token safe).
SC_DIR="$TMP/m8t17s"
SC_RUNTIME="$SC_DIR/runtime"
SC_WORK="$SC_DIR/work"
SC_SOCK="$SC_RUNTIME/context.sock"
SC_TOKEN="$SC_RUNTIME/token"
SC_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$SC_RUNTIME" "$SC_WORK"
chmod 700 "$SC_RUNTIME"
i=1
while [ "$i" -le 100 ]; do
  printf 'coalesce line %03d\n' "$i" >>"$SC_WORK/coalesce.txt"
  printf 'live line %03d\n' "$i" >>"$SC_WORK/live.txt"
  i=$((i + 1))
done
"$GO_WRAPPER" --service socket --runtime-dir "$SC_RUNTIME" --work "$SC_WORK" \
  --context-id ctx-host-m8t17s --role command --subscribe-queue 8 \
  --response-queue 256 --opencode-fixture "$SC_FIXTURE" \
  >"$SC_DIR/svc.out" 2>"$SC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SC_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M8-T17S socket service exited early" >&2
    cat "$SC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SC_SOCK" ] || {
  echo "test: M8-T17S context socket did not appear" >&2
  cat "$SC_DIR/svc.err" >&2 || true
  exit 1
}
SC_TOKEN_VALUE=$(cat "$SC_TOKEN")
cat >"$SC_DIR/coalesce.txt" <<'EOF'
open-file coalesce.txt 1 1
scroll -10000
axis-source finger
axis vertical 3
axis vertical 3
axis vertical 3
axis vertical 3
axis vertical 3
axis vertical 8
axis vertical 8
scroll-settle
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$SC_SOCK" --token-file "$SC_TOKEN" --role edit \
  --async-scroll --exit-after-ready --script "$SC_DIR/coalesce.txt" \
  --ppm-step-dir "$SC_DIR/steps" --ppm "$SC_DIR/coalesce.ppm" \
  --width 800 --height 400 >"$SC_DIR/coalesce.out" 2>"$SC_DIR/coalesce.err"
sc_rc=$?
set -e
[ "$sc_rc" -eq 0 ] || {
  echo "test: M8-T17S coalesce host exited $sc_rc" >&2
  cat "$SC_DIR/coalesce.out" "$SC_DIR/coalesce.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$SC_DIR/coalesce.err" || {
  echo "test: M8-T17S coalesce host missing ready stage" >&2
  cat "$SC_DIR/coalesce.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$SC_DIR/coalesce.out"; then
  echo "test: M8-T17S coalesce host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$SC_DIR/coalesce.out" >&2 || true
  exit 1
fi
node - "$SC_DIR/coalesce.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
const pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = pending.splice(0).concat([line])
    }
  } else pending.push(line)
}
function fail(msg) { console.error('test: M8-T17S coalesce ' + msg); process.exit(1) }
function scrolls(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n].filter(l => /op=view-scroll/.test(l))
}
if (!lines.some(l => /^info host_scroll_async_mode mode=async source=flag$/.test(l)))
  fail('missing async scroll flag mode log')
if (scrolls(2).length !== 1 || !/"dy":-10000$/.test(scrolls(2)[0]))
  fail('reset scroll step missing: ' + JSON.stringify(scrolls(2)))
for (let n = 4; n <= 10; n++)
  if (scrolls(n).length !== 0)
    fail('axis step ' + n + ' dispatched before settle: ' + JSON.stringify(scrolls(n)))
const settled = scrolls(11)
if (settled.length !== 1) fail('settle expected 1 view-scroll got ' + JSON.stringify(settled))
if (!/fields="pane":"[^"]+","dy":3$/.test(settled[0]))
  fail('settle coalesced dy mismatch: ' + settled[0])
const sends = lines.filter(l => l.startsWith('info host_scroll_async action=send '))
if (sends.length !== 1 || !/ dy=3 dx=0 coalesced=2 inflight=1$/.test(sends[0]))
  fail('async send log mismatch: ' + JSON.stringify(sends))
const comps = lines.filter(l => l.startsWith('info host_scroll_async action=complete '))
if (comps.length !== 1 || !/ ok=1 wait_ms=[0-9.]+ coalesced=2 dy=3 dx=0 inflight=0$/.test(comps[0]))
  fail('async complete log mismatch: ' + JSON.stringify(comps))
const settle = lines.find(l => l.startsWith('info host_scroll_settle '))
if (!settle || !/ ok=1 batches=3 requests=1 completed=1 wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=0 inflight=0$/.test(settle))
  fail('settle summary mismatch: ' + settle)
const summary = lines.find(l => l.startsWith('info host_scroll_summary '))
if (!summary || !/ mode=async batches=3 requests=1 coalesced=2 completed=1 wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=0 inflight=0 conflicts=0 frames=[1-9][0-9]*$/.test(summary))
  fail('scroll summary mismatch: ' + summary)
const panes = lines.filter(l => l.startsWith('info service_pane ') && /pane=pane-[0-9]+ /.test(l))
if (!panes.length || !/first_line=3 /.test(panes[panes.length - 1]))
  fail('coalesced pane first_line mismatch: ' + JSON.stringify(panes.slice(-3)))
NODE
check_ppm_ink "$SC_DIR/steps/step-10.ppm" 800 400 100
check_ppm_ink "$SC_DIR/steps/step-11.ppm" 800 400 100
check_ppm_ink "$SC_DIR/coalesce.ppm" 800 400 100
if cmp -s "$SC_DIR/steps/step-10.ppm" "$SC_DIR/steps/step-11.ppm"; then
  echo "test: M8-T17S settle did not change rendered frame" >&2
  exit 1
fi

cat >"$SC_DIR/live.txt" <<'EOF'
open-file live.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 10 0
axis-at vertical 10 16
axis-at vertical 10 32
axis-stop vertical
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$SC_SOCK" --token-file "$SC_TOKEN" --role edit \
  --script "$SC_DIR/live.txt" --exit-after-ms 500 --ppm "$SC_DIR/live.ppm" \
  --width 800 --height 400 >"$SC_DIR/live.out" 2>"$SC_DIR/live.err"
sc_rc=$?
set -e
[ "$sc_rc" -eq 0 ] || {
  echo "test: M8-T17S live host exited $sc_rc" >&2
  cat "$SC_DIR/live.out" "$SC_DIR/live.err" >&2 || true
  exit 1
}
grep -q '^info host_detach reason=exit_after_ms' "$SC_DIR/live.out" || {
  echo "test: M8-T17S live host did not detach" >&2
  tail -n 20 "$SC_DIR/live.out" >&2 || true
  exit 1
}
node - "$SC_DIR/live.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: M8-T17S live ' + msg); process.exit(1) }
if (!lines.some(l => /^info host_scroll_async_mode mode=async source=event_loop$/.test(l)))
  fail('missing interactive event-loop async mode log')
const ticks = lines.filter(l => l.startsWith('info pointer scroll_tick ')).length
const summary = lines.find(l => l.startsWith('info host_scroll_summary '))
if (!summary) fail('missing interactive scroll summary')
const m = summary.match(/ mode=async batches=(\d+) requests=(\d+) coalesced=(\d+) completed=(\d+) wait_ms=([0-9.]+) max_wait_ms=([0-9.]+) pending=\d+ inflight=\d+ conflicts=0 frames=(\d+)$/)
if (!m) fail('bad interactive summary: ' + summary)
const batches = Number(m[1])
const requests = Number(m[2])
const coalesced = Number(m[3])
const completed = Number(m[4])
const waitMs = Number(m[5])
const maxWaitMs = Number(m[6])
const frames = Number(m[7])
if (ticks < 5) fail('expected multiple interactive fling ticks got ' + ticks)
if (requests < 1) fail('expected interactive async scroll requests got 0')
if (ticks <= requests)
  fail('interactive fling did not coalesce ticks (ticks=' + ticks + ' requests=' + requests + ')')
if (completed < 1 || completed > requests)
  fail('interactive completion accounting mismatch: ' + summary)
if (batches < requests || coalesced !== batches - requests)
  fail('interactive batch accounting mismatch: ' + summary)
if (frames < 1 || requests > frames + 1)
  fail('interactive per-frame request bound mismatch: ' + summary)
if (!(waitMs >= 0) || !(maxWaitMs >= 0) || maxWaitMs > 500)
  fail('interactive wait timing out of range: ' + summary)
NODE
check_ppm_ink "$SC_DIR/live.ppm" 800 400 100
for sc_f in "$SC_DIR"/*.out "$SC_DIR"/*.err "$SC_DIR"/svc.* \
  "$SC_DIR"/*.ppm "$SC_WORK"/*; do
  [ -f "$sc_f" ] || continue
  if grep -Fq "$SC_TOKEN_VALUE" "$sc_f"; then
    echo "test: M8-T17S capability token leaked into $sc_f" >&2
    exit 1
  fi
done
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M8-T17S context died after host runs" >&2
  exit 1
}
cat >"$SC_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$SC_SOCK" --token-file "$SC_TOKEN" --role command \
  --session ses_m8t17s_quit <"$SC_DIR/quit.jsonl" \
  >"$SC_DIR/quit.out" 2>"$SC_DIR/quit.err"
set +e
wait "$SVC_PID"
sc_rc=$?
set -e
SVC_PID=""
[ "$sc_rc" -eq 0 ] || {
  echo "test: M8-T17S service quit exit want 0 got $sc_rc" >&2
  cat "$SC_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$SC_SOCK" ] && [ ! -e "$SC_TOKEN" ] || {
  echo "test: M8-T17S service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M8-T17S frame-paced async scroll coalescing/timing evidence + PPM/token under Weston"

