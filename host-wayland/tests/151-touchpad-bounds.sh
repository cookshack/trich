#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Todo 119: touchpad axis/async scroll must not wedge after reaching the top or
# bottom of a long buffer. Reaching a bound and continuing outward can produce
# a clamped view-scroll reply whose visible hash is unchanged; the host must
# release its per-frame async-scroll gate without requiring an unrelated
# redraw, preserve the reverse/continuing deltas queued behind that reply, and
# move immediately. Also covers sync touchpad top/bottom/reverse, kinetic fling
# hit-bound then reverse gesture, async coalescing across a boundary no-op,
# and bounded requests/frames while pegged at a bound.
TD_DIR="$TMP/t119"
TD_RUNTIME="$TD_DIR/runtime"
TD_WORK="$TD_DIR/work"
TD_SOCK="$TD_RUNTIME/context.sock"
TD_TOKEN="$TD_RUNTIME/token"
TD_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$TD_RUNTIME" "$TD_WORK"
chmod 700 "$TD_RUNTIME"
i=1
while [ "$i" -le 120 ]; do
  printf 'bounds line %03d\n' "$i" >>"$TD_WORK/long.txt"
  i=$((i + 1))
done
i=1
while [ "$i" -le 24 ]; do
  printf 'fling bounds line %03d\n' "$i" >>"$TD_WORK/fling-bounds.txt"
  i=$((i + 1))
done
"$GO_WRAPPER" --service socket --runtime-dir "$TD_RUNTIME" --work "$TD_WORK" \
  --context-id ctx-host-t119 --role command --subscribe-queue 8 \
  --response-queue 256 --opencode-fixture "$TD_FIXTURE" \
  >"$TD_DIR/svc.out" 2>"$TD_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TD_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: T119 socket service exited early" >&2
    cat "$TD_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TD_SOCK" ] || {
  echo "test: T119 context socket did not appear" >&2
  cat "$TD_DIR/svc.err" >&2 || true
  exit 1
}
TD_TOKEN_VALUE=$(cat "$TD_TOKEN")

run_td_host() {
  td_name=$1
  td_script=$2
  td_steps=$3
  shift 3
  mkdir -p "$td_steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --socket "$TD_SOCK" --token-file "$TD_TOKEN" --role edit \
    --script "$td_script" --ppm-step-dir "$td_steps" \
    --ppm "$TD_DIR/$td_name.ppm" --width 800 --height 400 "$@" \
    >"$TD_DIR/$td_name.out" 2>"$TD_DIR/$td_name.err"
  td_rc=$?
  set -e
  if [ "$td_rc" -ne 0 ]; then
    echo "test: T119 host $td_name exited $td_rc" >&2
    cat "$TD_DIR/$td_name.out" "$TD_DIR/$td_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TD_DIR/$td_name.err" || {
    echo "test: T119 host $td_name missing ready stage" >&2
    cat "$TD_DIR/$td_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$TD_DIR/$td_name.out"; then
    echo "test: T119 host $td_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$TD_DIR/$td_name.out" >&2 || true
    exit 1
  fi
}

# --- 1. Sync touchpad top/bottom clamp then reverse moves + PPM evidence ---
cat >"$TD_DIR/sync-reverse.txt" <<'EOF'
open-file long.txt 1 1
scroll -10000
axis-source finger
axis vertical -16
axis vertical 24
axis vertical 2048
axis vertical 16
axis vertical -24
EOF
run_td_host sync-reverse "$TD_DIR/sync-reverse.txt" "$TD_DIR/steps-sync" \
  --exit-after-ready
node - "$TD_DIR/sync-reverse.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: T119 sync ' + msg); process.exit(1) }
const reqs = lines.filter(l => l.startsWith('info window_request ') &&
  /op=view-scroll/.test(l))
const dys = reqs.map(l => {
  const m = l.match(/fields="pane":"[^"]+","dy":(-?\d+)$/)
  if (!m) fail('bad view-scroll request line: ' + l)
  return Number(m[1])
})
if (JSON.stringify(dys) !== JSON.stringify([-10000, -2, 3, 256, 2, -3]))
  fail('sync touchpad request delta sequence mismatch: ' + JSON.stringify(dys))
if (lines.some(l => l.startsWith('info host_scroll_async') ||
    l.startsWith('info host_scroll_summary')))
  fail('sync script unexpectedly used async scroll pipeline')
const activePane = (() => { const ss = lines.filter(l => l.startsWith('info script_step ')); const m = ss.length && ss[ss.length - 1].match(/ active_pane=([^ ]+)/); return m ? m[1] : '' })()
const panes = lines.filter(l => /^info service_pane .* pane=pane-[0-9]+ /.test(l) && (!activePane || l.includes(' pane=' + activePane + ' ')))
  .map(l => {
    const f = l.match(/ first_line=(-?\d+) scroll_x=(-?\d+) scroll_y=(-?\d+) /)
    if (!f) fail('bad service_pane line: ' + l)
    return { first: Number(f[1]), sx: Number(f[2]), sy: Number(f[3]) }
  })
if (!panes.length) fail('missing service_pane scroll logs')
const top = panes.find(p => p.first === 0)
if (!top) fail('service pane never presented top boundary')
const three = panes.find(p => p.first === 3 && p.sy === 3)
if (!three) fail('reverse down after top clamp did not move to first_line=3: ' +
  JSON.stringify(panes.slice(-6)))
const maxLine = Math.max(...panes.map(p => p.first))
if (maxLine < 50) fail('sync touchpad did not reach long-file bottom: ' + maxLine)
const last = panes[panes.length - 1]
if (last.first !== maxLine - 3 || last.sy !== last.first)
  fail('reverse up after bottom clamp did not move to bottom-3: ' +
  JSON.stringify({ maxLine, last }))
NODE
check_ppm_ink "$TD_DIR/steps-sync/step-04.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-sync/step-05.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-sync/step-06.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-sync/step-07.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-sync/step-08.ppm" 800 400 100
if cmp -s "$TD_DIR/steps-sync/step-04.ppm" "$TD_DIR/steps-sync/step-05.ppm"; then
  echo "test: T119 sync reverse after top clamp did not change frame" >&2
  exit 1
fi
if cmp -s "$TD_DIR/steps-sync/step-07.ppm" "$TD_DIR/steps-sync/step-08.ppm"; then
  echo "test: T119 sync reverse after bottom clamp did not change frame" >&2
  exit 1
fi
echo "test: PASS T119 sync touchpad top/bottom clamp reverse movement/PPM"

# --- 2. Sync fling hit-bound then inward touchpad gesture moves immediately ---
cat >"$TD_DIR/fling-reverse.txt" <<'EOF'
open-file fling-bounds.txt 1 1
scroll -10000
axis-source finger
axis-at vertical 96 0
axis-at vertical 96 16
axis-at vertical 96 32
axis-stop vertical
scroll-tick 16
axis-at vertical -24 48
EOF
run_td_host fling-reverse "$TD_DIR/fling-reverse.txt" \
  "$TD_DIR/steps-fling" --exit-after-ready
node - "$TD_DIR/fling-reverse.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: T119 fling ' + msg); process.exit(1) }
const reqs = lines.filter(l => l.startsWith('info window_request ') &&
  /op=view-scroll/.test(l))
if (reqs.length !== 5)
  fail('fling bound/reverse request count want 5 got ' + reqs.length)
const lastReq = reqs[reqs.length - 1]
if (!/fields="pane":"[^"]+","dy":-3$/.test(lastReq))
  fail('reverse gesture after fling bound missing dy=-3: ' + lastReq)
const tickIdx = lines.findIndex(l => l.startsWith('info pointer scroll_tick '))
const lastReqIdx = lines.lastIndexOf(lastReq)
if (tickIdx < 0 || lastReqIdx < tickIdx)
  fail('reverse request logged before bounds fling tick')
const ticks = lines.filter(l => l.startsWith('info pointer scroll_tick '))
if (ticks.length !== 1 || !/steps=0 /.test(ticks[0]))
  fail('bounded fling tick did not emit zero steps: ' + JSON.stringify(ticks))
const stops = lines.filter(l => l.startsWith('info pointer axis_fling start=0 '))
if (stops.length !== 1 || !/reason=bounds /.test(stops[0]))
  fail('fling did not stop cleanly at bounds: ' + JSON.stringify(stops))
const activePane = (() => { const ss = lines.filter(l => l.startsWith('info script_step ')); const m = ss.length && ss[ss.length - 1].match(/ active_pane=([^ ]+)/); return m ? m[1] : '' })()
// Ignore the startup snapshot of the previous host's long.txt view; only
// fling-bounds service_pane updates after open-file (script step 1) count.
const flingStart = lines.findIndex(l => l.startsWith('info script_step index=1 '))
const panes = lines.slice(flingStart > 0 ? flingStart : 0)
  .filter(l => /^info service_pane .* pane=pane-[0-9]+ /.test(l) && (!activePane || l.includes(' pane=' + activePane + ' ')))
  .map(l => {
    const f = l.match(/ first_line=(-?\d+) scroll_x=(-?\d+) scroll_y=(-?\d+) /)
    if (!f) fail('bad service_pane line: ' + l)
    return { first: Number(f[1]), sy: Number(f[3]) }
  })
const maxLine = Math.max(...panes.map(p => p.first))
const last = panes[panes.length - 1]
if (maxLine < 4 || last.first !== maxLine - 3 || last.sy !== last.first)
  fail('reverse gesture after fling bound did not move away: ' +
  JSON.stringify({ maxLine, last }))
NODE
check_ppm_ink "$TD_DIR/steps-fling/step-08.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-fling/step-09.ppm" 800 400 100
if cmp -s "$TD_DIR/steps-fling/step-08.ppm" "$TD_DIR/steps-fling/step-09.ppm"; then
  echo "test: T119 reverse gesture after fling bound did not change frame" >&2
  exit 1
fi
echo "test: PASS T119 fling stops cleanly at bound then reverse gesture moves"

# --- 3. Async coalesced boundary no-op then reverse in event loop (repro) ---
cat >"$TD_DIR/async-top.txt" <<'EOF'
open-file long.txt 1 1
scroll -10000
axis-source finger
axis vertical -16
axis vertical -16
axis vertical -8
scroll-settle
axis vertical 24
EOF
run_td_host async-top "$TD_DIR/async-top.txt" "$TD_DIR/steps-async-top" \
  --async-scroll --exit-after-ms 500 --ppm-final
node - "$TD_DIR/async-top.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: T119 async-top ' + msg); process.exit(1) }
if (!lines.some(l => /^info host_scroll_async_mode mode=async source=flag$/.test(l)))
  fail('missing async flag mode log')
const sends = lines.filter(l => l.startsWith('info host_scroll_async action=send '))
if (sends.length !== 2)
  fail('expected boundary + reverse sends (2) got ' + JSON.stringify(sends))
if (!/ dy=-5 dx=0 coalesced=2 inflight=1$/.test(sends[0]))
  fail('coalesced boundary send mismatch: ' + sends[0])
if (!/ dy=3 dx=0 coalesced=0 inflight=1$/.test(sends[1]))
  fail('reverse send mismatch after boundary no-op: ' + sends[1])
const comps = lines.filter(l => l.startsWith('info host_scroll_async action=complete '))
if (comps.length !== 2 || !/ ok=1 wait_ms=[0-9.]+ coalesced=2 dy=-5 dx=0 inflight=0$/.test(comps[0]) ||
    !/ ok=1 wait_ms=[0-9.]+ coalesced=0 dy=3 dx=0 inflight=0$/.test(comps[1]))
  fail('async complete mismatch: ' + JSON.stringify(comps))
const releases = lines.filter(l => l.startsWith('info host_scroll_async action=frame_release '))
if (releases.length !== 1 ||
    !/ reason=no_visual_change pending_dy=0 pending_dx=0$/.test(releases[0]))
  fail('boundary no-op did not release frame gate: ' + JSON.stringify(releases))
const settle = lines.find(l => l.startsWith('info host_scroll_settle '))
if (!settle || !/ ok=1 batches=3 requests=1 completed=1 wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=0 inflight=0$/.test(settle))
  fail('boundary settle mismatch: ' + settle)
const summary = lines.find(l => l.startsWith('info host_scroll_summary '))
if (!summary) fail('missing async scroll summary')
const sm = summary.match(/ mode=async batches=(\d+) requests=(\d+) coalesced=(\d+) completed=(\d+) wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=(\d+) inflight=(\d+) conflicts=(\d+) frames=(\d+)$/)
if (!sm) fail('bad summary format: ' + summary)
if (Number(sm[1]) !== 4 || Number(sm[2]) !== 2 || Number(sm[3]) !== 2 ||
    Number(sm[4]) !== 2 || Number(sm[5]) !== 0 || Number(sm[6]) !== 0 ||
    Number(sm[7]) !== 0 || Number(sm[8]) < 1)
  fail('summary mismatch: ' + summary)
const reverseStep = lines.findIndex(l => /^info script_step index=8 /.test(l))
const secondSend = lines.indexOf(sends[1])
if (reverseStep < 0 || secondSend < reverseStep)
  fail('reverse dispatch did not run after script/event-loop handoff')
const activePane = (() => { const ss = lines.filter(l => l.startsWith('info script_step ')); const m = ss.length && ss[ss.length - 1].match(/ active_pane=([^ ]+)/); return m ? m[1] : '' })()
const panes = lines.filter(l => /^info service_pane .* pane=pane-[0-9]+ /.test(l) && (!activePane || l.includes(' pane=' + activePane + ' ')))
  .map(l => {
    const f = l.match(/ first_line=(-?\d+) scroll_x=(-?\d+) scroll_y=(-?\d+) /)
    if (!f) fail('bad service_pane line: ' + l)
    return { first: Number(f[1]), sy: Number(f[3]) }
  })
const last = panes[panes.length - 1]
if (!last || last.first !== 3 || last.sy !== 3)
  fail('reverse after coalesced boundary no-op did not move to first_line=3: ' +
  JSON.stringify(panes.slice(-4)))
if (!lines.some(l => l.startsWith('info redraw ') && / scroll=3 /.test(l)))
  fail('missing visible redraw at scroll=3 after reverse')
NODE
check_ppm_ink "$TD_DIR/steps-async-top/step-07.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-async-top/step-08.ppm" 800 400 100
check_ppm_ink "$TD_DIR/async-top.ppm" 800 400 100
if cmp -s "$TD_DIR/steps-async-top/step-08.ppm" "$TD_DIR/async-top.ppm"; then
  echo "test: T119 async reverse after top boundary did not change final frame" >&2
  exit 1
fi
echo "test: PASS T119 async coalesced top boundary no-op then reverse moves"

# --- 4. Async bottom boundary no-op then reverse moves in event loop ---
cat >"$TD_DIR/async-bottom.txt" <<'EOF'
open-file long.txt 1 1
scroll 10000
axis-source finger
axis vertical 16
scroll-settle
axis vertical -24
EOF
run_td_host async-bottom "$TD_DIR/async-bottom.txt" \
  "$TD_DIR/steps-async-bottom" --async-scroll --exit-after-ms 500 --ppm-final
node - "$TD_DIR/async-bottom.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: T119 async-bottom ' + msg); process.exit(1) }
const sends = lines.filter(l => l.startsWith('info host_scroll_async action=send '))
if (sends.length !== 2 || !/ dy=2 dx=0 coalesced=0 inflight=1$/.test(sends[0]) ||
    !/ dy=-3 dx=0 coalesced=0 inflight=1$/.test(sends[1]))
  fail('bottom boundary/reverse sends mismatch: ' + JSON.stringify(sends))
const releases = lines.filter(l => l.startsWith('info host_scroll_async action=frame_release '))
if (releases.length !== 1 ||
    !/ reason=no_visual_change pending_dy=0 pending_dx=0$/.test(releases[0]))
  fail('bottom boundary no-op did not release frame gate: ' +
  JSON.stringify(releases))
const summary = lines.find(l => l.startsWith('info host_scroll_summary '))
const sm = summary && summary.match(/ mode=async batches=(\d+) requests=(\d+) coalesced=(\d+) completed=(\d+) wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=(\d+) inflight=(\d+) conflicts=(\d+) frames=(\d+)$/)
if (!sm || Number(sm[1]) !== 2 || Number(sm[2]) !== 2 ||
    Number(sm[3]) !== 0 || Number(sm[4]) !== 2 || Number(sm[5]) !== 0 ||
    Number(sm[6]) !== 0 || Number(sm[7]) !== 0 || Number(sm[8]) < 1)
  fail('bottom summary mismatch: ' + (summary || 'missing'))
const activePane = (() => { const ss = lines.filter(l => l.startsWith('info script_step ')); const m = ss.length && ss[ss.length - 1].match(/ active_pane=([^ ]+)/); return m ? m[1] : '' })()
const panes = lines.filter(l => /^info service_pane .* pane=pane-[0-9]+ /.test(l) && (!activePane || l.includes(' pane=' + activePane + ' ')))
  .map(l => {
    const f = l.match(/ first_line=(-?\d+) scroll_x=(-?\d+) scroll_y=(-?\d+) /)
    if (!f) fail('bad service_pane line: ' + l)
    return { first: Number(f[1]), sy: Number(f[3]) }
  })
const maxLine = Math.max(...panes.map(p => p.first))
const last = panes[panes.length - 1]
if (maxLine < 50 || !last || last.first !== maxLine - 3 || last.sy !== last.first)
  fail('reverse after bottom boundary no-op did not move up 3: ' +
  JSON.stringify({ maxLine, last }))
NODE
check_ppm_ink "$TD_DIR/steps-async-bottom/step-06.ppm" 800 400 100
check_ppm_ink "$TD_DIR/async-bottom.ppm" 800 400 100
if cmp -s "$TD_DIR/steps-async-bottom/step-06.ppm" "$TD_DIR/async-bottom.ppm"; then
  echo "test: T119 async reverse after bottom boundary did not change final frame" >&2
  exit 1
fi
echo "test: PASS T119 async bottom boundary no-op then reverse moves"

# --- 5. Async pegged outward input: no busy loop, bounded requests/frames ---
cat >"$TD_DIR/async-pegged.txt" <<'EOF'
open-file long.txt 1 1
scroll -10000
axis-source finger
axis vertical -16
scroll-settle
axis vertical -16
EOF
run_td_host async-pegged "$TD_DIR/async-pegged.txt" \
  "$TD_DIR/steps-async-pegged" --async-scroll --exit-after-ms 400 --ppm-final
node - "$TD_DIR/async-pegged.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: T119 async-pegged ' + msg); process.exit(1) }
if (!lines.some(l => /^info host_detach reason=exit_after_ms$/.test(l)))
  fail('pegged event loop did not run to exit deadline')
const sends = lines.filter(l => l.startsWith('info host_scroll_async action=send '))
if (sends.length !== 2 || !sends.every(l => / dy=-2 dx=0 coalesced=0 inflight=1$/.test(l)))
  fail('pegged outward sends mismatch: ' + JSON.stringify(sends))
const comps = lines.filter(l => l.startsWith('info host_scroll_async action=complete '))
if (comps.length !== 2 || !comps.every(l => / ok=1 wait_ms=[0-9.]+ coalesced=0 dy=-2 dx=0 inflight=0$/.test(l)))
  fail('pegged outward completes mismatch: ' + JSON.stringify(comps))
const releases = lines.filter(l => l.startsWith('info host_scroll_async action=frame_release '))
if (releases.length !== 2 ||
    !releases.every(l => / reason=no_visual_change pending_dy=0 pending_dx=0$/.test(l)))
  fail('pegged outward releases mismatch: ' + JSON.stringify(releases))
const summary = lines.find(l => l.startsWith('info host_scroll_summary '))
const sm = summary && summary.match(/ mode=async batches=(\d+) requests=(\d+) coalesced=(\d+) completed=(\d+) wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=(\d+) inflight=(\d+) conflicts=(\d+) frames=(\d+)$/)
if (!sm || Number(sm[1]) !== 2 || Number(sm[2]) !== 2 ||
    Number(sm[3]) !== 0 || Number(sm[4]) !== 2 || Number(sm[5]) !== 0 ||
    Number(sm[6]) !== 0 || Number(sm[7]) !== 0 || Number(sm[8]) > 2)
  fail('pegged summary not bounded: ' + (summary || 'missing'))
const activePane = (() => { const ss = lines.filter(l => l.startsWith('info script_step ')); const m = ss.length && ss[ss.length - 1].match(/ active_pane=([^ ]+)/); return m ? m[1] : '' })()
const panes = lines.filter(l => /^info service_pane .* pane=pane-[0-9]+ /.test(l) && (!activePane || l.includes(' pane=' + activePane + ' ')))
  .map(l => {
    const f = l.match(/ first_line=(-?\d+) scroll_x=(-?\d+) scroll_y=(-?\d+) /)
    if (!f) fail('bad service_pane line: ' + l)
    return { first: Number(f[1]), sy: Number(f[3]) }
  })
const last = panes[panes.length - 1]
if (!last || last.first !== 0 || last.sy !== 0)
  fail('pegged outward input moved away from top: ' + JSON.stringify(last))
NODE
check_ppm_ink "$TD_DIR/async-pegged.ppm" 800 400 100
echo "test: PASS T119 pegged outward boundary input bounded/no busy redraw"

# --- 6. Async fling stops at bound, then reverse gesture dispatches ---
cat >"$TD_DIR/async-fling-reverse.txt" <<'EOF'
open-file long.txt 1 1
scroll -10000
axis-source finger
axis-at vertical -96 0
axis-at vertical -96 16
axis-at vertical -96 32
axis-stop vertical
scroll-settle
scroll-tick 16
axis-at vertical 24 48
scroll-settle
EOF
run_td_host async-fling-reverse "$TD_DIR/async-fling-reverse.txt" \
  "$TD_DIR/steps-async-fling" --async-scroll --exit-after-ready
node - "$TD_DIR/async-fling-reverse.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: T119 async-fling ' + msg); process.exit(1) }
const starts = lines.filter(l => l.startsWith('info pointer axis_fling start=1 '))
if (starts.length !== 1 || !/velocity=-600\.000 /.test(starts[0]))
  fail('unexpected async fling starts: ' + JSON.stringify(starts))
const ticks = lines.filter(l => l.startsWith('info pointer scroll_tick '))
if (ticks.length !== 1 || !/steps=0 /.test(ticks[0]))
  fail('async bounded fling tick did not emit zero steps: ' + JSON.stringify(ticks))
const stops = lines.filter(l => l.startsWith('info pointer axis_fling start=0 '))
if (stops.length !== 1 || !/reason=bounds /.test(stops[0]))
  fail('async fling did not stop at bounds: ' + JSON.stringify(stops))
const sends = lines.filter(l => l.startsWith('info host_scroll_async action=send '))
if (sends.length !== 2)
  fail('async fling bound/reverse sends mismatch: ' + JSON.stringify(sends))
const firstDy = Number((sends[0].match(/ dy=(-?\d+) /) || [])[1])
if (!(firstDy < 0) || !/ dy=3 dx=0 coalesced=0 inflight=1$/.test(sends[1]))
  fail('async fling bound/reverse send deltas mismatch: ' + JSON.stringify(sends))
const releases = lines.filter(l => l.startsWith('info host_scroll_async action=frame_release '))
const noVis = releases.filter(l =>
  / reason=no_visual_change pending_dy=0 pending_dx=0$/.test(l))
if (noVis.length !== 1)
  fail('async fling boundary no-op did not release gate: ' +
  JSON.stringify(releases))
if (releases.some(l => !/ reason=(no_visual_change|script_frame) /.test(l)))
  fail('unexpected async fling release reasons: ' + JSON.stringify(releases))
const summary = lines.find(l => l.startsWith('info host_scroll_summary '))
const sm = summary && summary.match(/ mode=async batches=(\d+) requests=(\d+) coalesced=(\d+) completed=(\d+) wait_ms=[0-9.]+ max_wait_ms=[0-9.]+ pending=(\d+) inflight=(\d+) conflicts=(\d+) frames=(\d+)$/)
if (!sm || Number(sm[2]) !== 2 || Number(sm[4]) !== 2 ||
    Number(sm[5]) !== 0 || Number(sm[6]) !== 0 || Number(sm[7]) !== 0)
  fail('async fling summary mismatch: ' + (summary || 'missing'))
const activePane = (() => { const ss = lines.filter(l => l.startsWith('info script_step ')); const m = ss.length && ss[ss.length - 1].match(/ active_pane=([^ ]+)/); return m ? m[1] : '' })()
const panes = lines.filter(l => /^info service_pane .* pane=pane-[0-9]+ /.test(l) && (!activePane || l.includes(' pane=' + activePane + ' ')))
  .map(l => {
    const f = l.match(/ first_line=(-?\d+) scroll_x=(-?\d+) scroll_y=(-?\d+) /)
    if (!f) fail('bad service_pane line: ' + l)
    return { first: Number(f[1]), sy: Number(f[3]) }
  })
const last = panes[panes.length - 1]
if (!last || last.first !== 3 || last.sy !== 3)
  fail('reverse gesture after async fling bound did not move to first_line=3: ' +
  JSON.stringify(panes.slice(-4)))
NODE
check_ppm_ink "$TD_DIR/steps-async-fling/step-10.ppm" 800 400 100
check_ppm_ink "$TD_DIR/steps-async-fling/step-11.ppm" 800 400 100
if cmp -s "$TD_DIR/steps-async-fling/step-10.ppm" "$TD_DIR/steps-async-fling/step-11.ppm"; then
  echo "test: T119 reverse gesture after async fling bound did not change frame" >&2
  exit 1
fi
echo "test: PASS T119 async fling bound stop then reverse gesture moves"

# Token non-leak and service cleanup.
for td_f in "$TD_DIR"/*.out "$TD_DIR"/*.err "$TD_DIR"/svc.* \
  "$TD_DIR"/*.ppm "$TD_WORK"/*; do
  [ -f "$td_f" ] || continue
  if grep -Fq "$TD_TOKEN_VALUE" "$td_f"; then
    echo "test: T119 capability token leaked into $td_f" >&2
    exit 1
  fi
done
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: T119 context died after host runs" >&2
  exit 1
}
cat >"$TD_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$TD_SOCK" --token-file "$TD_TOKEN" --role command \
  --session ses_t119_quit <"$TD_DIR/quit.jsonl" \
  >"$TD_DIR/quit.out" 2>"$TD_DIR/quit.err"
set +e
wait "$SVC_PID"
td_rc=$?
set -e
SVC_PID=""
[ "$td_rc" -eq 0 ] || {
  echo "test: T119 service quit exit want 0 got $td_rc" >&2
  cat "$TD_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$TD_SOCK" ] && [ ! -e "$TD_TOKEN" ] || {
  echo "test: T119 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS T119 touchpad scroll boundary unstick/reverse/no-busy-loop under Weston"
