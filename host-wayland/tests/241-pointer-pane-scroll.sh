#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 241. Pointer/touchpad scroll targets the pane/buffer under the pointer,
# not the focused/active pane: split editable panes, non-active host special
# pane, fling target latch, horizontal axis, chrome no-op, script active
# scroll fallback, and async coalescing per target pane.
D="$TMP/ptrscroll"
W="$D/work"
mkdir -p "$W" "$D/steps"
chmod 700 "$D"
i=1
while [ "$i" -le 120 ]; do
  printf 'alpha line %03d %s\n' "$i" "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" >>"$W/alpha.txt"
  printf 'beta line %03d %s\n' "$i" "yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy" >>"$W/beta.txt"
  i=$((i + 1))
done

start_svc() {
  s_rt=$1
  s_ctx=$2
  mkdir -p "$s_rt"
  chmod 700 "$s_rt"
  "$GO_WRAPPER" --service socket --runtime-dir "$s_rt" --work "$W" \
    --context-id "$s_ctx" --role command --subscribe-queue 8 \
    --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
    >"$s_rt/svc.out" 2>"$s_rt/svc.err" &
  SVC_PID=$!
  i=0
  while { [ ! -S "$s_rt/context.sock" ] || [ ! -f "$s_rt/token" ]; } && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 241 service exited early" >&2
      cat "$s_rt/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  { [ -S "$s_rt/context.sock" ] && [ -f "$s_rt/token" ]; } || {
    echo "test: 241 socket missing" >&2
    cat "$s_rt/svc.err" >&2 || true
    exit 1
  }
  SRT="$s_rt"
  STOKEN="$s_rt/token"
}

run_host() {
  h_name=$1
  h_script=$2
  shift 2
  mkdir -p "$D/steps-$h_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$SRT/context.sock" --token-file "$STOKEN" --role edit \
    --exit-after-ready --script "$h_script" \
    --ppm-step-dir "$D/steps-$h_name" --ppm "$D/$h_name.ppm" \
    --width 800 --height 400 "$@" >"$D/$h_name.out" 2>"$D/$h_name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 241 host $h_name exited $rc" >&2
    cat "$D/$h_name.out" "$D/$h_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D/$h_name.err" || {
    echo "test: 241 $h_name not ready" >&2
    cat "$D/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$D/$h_name.out"; then
    echo "test: 241 $h_name rejected script action" >&2
    grep 'response_ok=0' "$D/$h_name.out" >&2 || true
    exit 1
  fi
}

stop_svc() {
  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
}

# A. Split editable panes: pointer target independent of active focus, chrome
# no-op, script scroll active fallback, horizontal axis target pane.
start_svc "$D/rt-main" ctx-host-241-main
cat >"$D/main.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
focus alpha.txt
axis-source finger
pointer-move 600 100
axis vertical 15
axis vertical 15
pointer-move 100 100
axis vertical 15
focus beta.txt
pointer-move 100 100
axis vertical 15
pointer-move 600 100
axis vertical 15
pointer-move 100 5
axis vertical 15
pointer-move 100 100
scroll 3
pointer-move 100 100
axis-shift vertical 15
axis-source wheel
axis-shift vertical 15
SCRIPT
run_host main "$D/main.txt"
node - "$D/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    steps.push(pending.concat([line]))
    pending = []
  } else pending.push(line)
}
function fail(msg) { console.error('test: 241 main ' + msg); process.exit(1) }
function step(cmd, nth = 0) {
  const hits = steps.filter(s => s.some(l => l.includes('command=' + cmd + ' seq=')))
  if (nth < 0) nth = hits.length + nth
  if (!hits[nth]) fail('missing step: ' + cmd + ' nth=' + nth)
  return hits[nth]
}
function reqs(stepLines) {
  return stepLines.filter(l => / op=view-scroll /.test(l))
}
function pane(stepLines, id) {
  const l = stepLines.filter(x => x.startsWith('info service_pane ') && x.includes(' pane=' + id + ' ')).pop()
  if (!l) fail('missing service_pane ' + id)
  return l
}
function field(line, k) { return Number((line.match(new RegExp(' ' + k + '=(-?[0-9]+) ')) || [])[1]) }
function checkNoReq(cmd, nth, label) {
  if (reqs(step(cmd, nth)).length !== 0)
    fail(label + ' unexpectedly scrolled: ' + JSON.stringify(reqs(step(cmd, nth))))
}
const sP1a = step('axis vertical 15', 0)
if (!reqs(sP1a).some(l => /fields="pane":"pane-1","dy":1$/.test(l)))
  fail('active pane-0, pointer pane-1 scroll did not target pane-1: ' + JSON.stringify(reqs(sP1a)))
if (field(pane(sP1a, 'pane-0'), 'first_line') !== 0 ||
    field(pane(sP1a, 'pane-1'), 'first_line') !== 1)
  fail('pane-1 scroll changed wrong pane: ' + JSON.stringify(sP1a.filter(l => /service_pane|view-scroll/.test(l))))
if (!/active_pane=pane-0/.test(sP1a.find(l => l.startsWith('info script_step '))))
  fail('pane-1 scroll changed active pane: ' + sP1a.find(l => l.startsWith('info script_step ')))
const sP0 = step('axis vertical 15', 2)
if (!reqs(sP0).some(l => /fields="pane":"pane-0","dy":2$/.test(l)) ||
    field(pane(sP0, 'pane-0'), 'first_line') !== 2 ||
    field(pane(sP0, 'pane-1'), 'first_line') !== 3)
  fail('pointer pane-0 scroll mismatch: ' + JSON.stringify(sP0.filter(l => /service_pane|view-scroll/.test(l))))
const sNonActive = step('axis vertical 15', 3)
if (!reqs(sNonActive).some(l => /fields="pane":"pane-0","dy":2$/.test(l)) ||
    field(pane(sNonActive, 'pane-0'), 'first_line') !== 4 ||
    field(pane(sNonActive, 'pane-1'), 'first_line') !== 3 ||
    !/active_pane=pane-1/.test(sNonActive.find(l => l.startsWith('info script_step '))))
  fail('active pane-1, pointer pane-0 scroll mismatch: ' + JSON.stringify(sNonActive.filter(l => /service_pane|view-scroll|script_step/.test(l))))
const sP1b = step('axis vertical 15', 4)
if (!reqs(sP1b).some(l => /fields="pane":"pane-1","dy":2$/.test(l)) ||
    field(pane(sP1b, 'pane-0'), 'first_line') !== 4 ||
    field(pane(sP1b, 'pane-1'), 'first_line') !== 5)
  fail('pointer pane-1 scroll mismatch: ' + JSON.stringify(sP1b.filter(l => /service_pane|view-scroll/.test(l))))
const sChrome = step('axis vertical 15', 5)
checkNoReq('axis vertical 15', 5, 'pointer over top chrome')
if (sChrome.some(l => l.startsWith('info service_pane ')))
  fail('chrome pointer scroll produced pane state change: ' + JSON.stringify(sChrome.filter(l => /service_pane/.test(l))))
const sScript = step('scroll 3', 0)
if (!reqs(sScript).some(l => /fields="pane":"pane-1","dy":3$/.test(l)) ||
    field(pane(sScript, 'pane-0'), 'first_line') !== 4 ||
    field(pane(sScript, 'pane-1'), 'first_line') !== 8)
  fail('script scroll active-pane fallback mismatch: ' + JSON.stringify(sScript.filter(l => /service_pane|view-scroll/.test(l))))
const sHoriz = step('axis-shift vertical 15', 0)
if (!reqs(sHoriz).some(l => /fields="pane":"pane-0","x":1$/.test(l)) ||
    field(pane(sHoriz, 'pane-0'), 'scroll_x') !== 1 ||
    field(pane(sHoriz, 'pane-1'), 'scroll_x') !== 0)
  fail('horizontal axis did not target pointer pane-0: ' + JSON.stringify(sHoriz.filter(l => /service_pane|view-scroll/.test(l))))
const sHorizWheel = step('axis-shift vertical 15', 1)
if (!reqs(sHorizWheel).some(l => /fields="pane":"pane-0","x":4$/.test(l)) ||
    field(pane(sHorizWheel, 'pane-0'), 'scroll_x') !== 4 ||
    field(pane(sHorizWheel, 'pane-1'), 'scroll_x') !== 0)
  fail('wheel horizontal axis did not move 3 columns on pointer pane-0: ' + JSON.stringify(sHorizWheel.filter(l => /service_pane|view-scroll/.test(l))))
NODE
stop_svc
check_ppm_ink "$D/main.ppm" 800 400 100

# B. Non-active host special pane (About) scrolls its pane; active About does
# not steal scroll from a pointer over the editable sibling.
start_svc "$D/rt-special" ctx-host-241-special
cat >"$D/special.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
command run about
focus alpha.txt
axis-source finger
pointer-move 600 100
axis vertical 15
axis vertical 15
command run about
pointer-move 100 100
axis vertical 15
SCRIPT
run_host special "$D/special.txt"
node - "$D/special.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    steps.push(pending.concat([line]))
    pending = []
  } else pending.push(line)
}
function fail(msg) { console.error('test: 241 special ' + msg); process.exit(1) }
function step(cmd, nth = 0) {
  const hits = steps.filter(s => s.some(l => l.includes('command=' + cmd + ' seq=')))
  if (!hits[nth]) fail('missing step: ' + cmd)
  return hits[nth]
}
function reqs(s) { return s.filter(l => / op=view-scroll /.test(l)) }
function pane(s, id) {
  const l = s.filter(x => x.startsWith('info service_pane ') && x.includes(' pane=' + id + ' ')).pop()
  if (!l) fail('missing service_pane ' + id)
  return l
}
function field(line, k) { return Number((line.match(new RegExp(' ' + k + '=(-?[0-9]+) ')) || [])[1]) }
const s1 = step('axis vertical 15', 0)
if (!reqs(s1).some(l => /fields="pane":"pane-1","y":1$/.test(l)) ||
    !s1.some(l => /^info about_scroll action=scroll .* source=axis$/.test(l)) ||
    field(pane(s1, 'pane-0'), 'first_line') !== 0 ||
    field(pane(s1, 'pane-1'), 'first_line') !== 1)
  fail('non-active About pane scroll mismatch: ' + JSON.stringify(s1.filter(l => /service_pane|view-scroll|about_scroll/.test(l))))
const s2 = step('axis vertical 15', 1)
if (!reqs(s2).some(l => /fields="pane":"pane-1","y":3$/.test(l)) ||
    field(pane(s2, 'pane-0'), 'first_line') !== 0 ||
    field(pane(s2, 'pane-1'), 'first_line') !== 3)
  fail('non-active About second scroll mismatch: ' + JSON.stringify(s2.filter(l => /service_pane|view-scroll|about_scroll/.test(l))))
const s3 = step('axis vertical 15', 2)
if (!reqs(s3).some(l => /fields="pane":"pane-0","dy":2$/.test(l)) ||
    field(pane(s3, 'pane-0'), 'first_line') !== 2 ||
    field(pane(s3, 'pane-1'), 'first_line') !== 3)
  fail('active About stole scroll from pointer pane-0: ' + JSON.stringify(s3.filter(l => /service_pane|view-scroll/.test(l))))
NODE
stop_svc

# C. Touchpad fling latches the pane where the gesture started even if the
# pointer moves before the next fling tick.
start_svc "$D/rt-fling" ctx-host-241-fling
cat >"$D/fling.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
focus beta.txt
axis-source finger
pointer-move 100 100
axis-at vertical 10 0
axis-at vertical 10 16
axis-at vertical 10 32
axis-stop vertical
pointer-move 600 100
scroll-tick 16
scroll-tick 16
SCRIPT
run_host fling "$D/fling.txt"
node - "$D/fling.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const ticksStart = lines.findIndex(l => l.startsWith('info pointer scroll_tick '))
if (ticksStart < 0) { console.error('test: 241 fling no scroll_tick'); process.exit(1) }
const tail = lines.slice(ticksStart)
const scrolls = tail.filter(l => / op=view-scroll /.test(l))
if (!scrolls.length || !scrolls.every(l => /"pane":"pane-0"/.test(l)))
  console.error('test: 241 fling ticks did not stay on latched pane-0: ' + JSON.stringify(scrolls))
if (scrolls.length && !scrolls.every(l => /"pane":"pane-0"/.test(l))) process.exit(1)
if (!scrolls.length) process.exit(1)
const lastP0 = lines.filter(l => l.startsWith('info service_pane ') && l.includes(' pane=pane-0 ')).pop() || ''
const lastP1 = lines.filter(l => l.startsWith('info service_pane ') && l.includes(' pane=pane-1 ')).pop() || ''
if (!/ first_line=[1-9][0-9]* /.test(lastP0) || !/ first_line=0 /.test(lastP1))
  console.error('test: 241 fling pane state mismatch: ' + lastP0 + ' / ' + lastP1), process.exit(1)
NODE
stop_svc

# D. Async coalesced touchpad scroll targets the pointer pane.
start_svc "$D/rt-async" ctx-host-241-async
cat >"$D/async.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1 split vertical
focus alpha.txt
axis-source finger
pointer-move 600 100
axis vertical 3
axis vertical 3
axis vertical 3
scroll-settle
SCRIPT
run_host async "$D/async.txt" --async-scroll
node - "$D/async.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const sends = lines.filter(l => / op=view-scroll /.test(l))
if (sends.length !== 1 || !/"pane":"pane-1","dy":[1-9][0-9]*$/.test(sends[0]))
  console.error('test: 241 async target/coalesce mismatch: ' + JSON.stringify(sends)), process.exit(1)
const dy = Number((sends[0].match(/"dy":([0-9]+)$/) || [])[1])
const lastP0 = lines.filter(l => l.startsWith('info service_pane ') && l.includes(' pane=pane-0 ')).pop() || ''
const lastP1 = lines.filter(l => l.startsWith('info service_pane ') && l.includes(' pane=pane-1 ')).pop() || ''
if (!/ first_line=0 /.test(lastP0) || !new RegExp(' first_line=' + dy + ' ').test(lastP1))
  console.error('test: 241 async pane state mismatch: ' + lastP0 + ' / ' + lastP1), process.exit(1)
NODE
stop_svc

echo "test: PASS 241 pointer/touchpad scroll targets pane under pointer"
