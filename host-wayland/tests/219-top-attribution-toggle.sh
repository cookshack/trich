#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Top attribution columns default hidden; processes-scoped `top toggle
# attribution` / `T` (script `top-toggle-attribution [show|hide]`) flips the
# four columns window-only, frees COMMAND width, preserves state and keeps
# attribution in the detail overlay.
AT_DIR="$TMP/top-attribution-toggle"
AT_RUNTIME="$AT_DIR/runtime"
AT_WORK="$AT_DIR/work"
AT_SOCK="$AT_RUNTIME/context.sock"
AT_TOKEN="$AT_RUNTIME/token"
AT_HOSTTOKEN="$AT_RUNTIME/host-token"
AT_STEPS="$AT_DIR/steps"
AT_PROC="$AT_DIR/procroot"
AT_PROFILE="$AT_DIR/profile.json"
mkdir -p "$AT_RUNTIME" "$AT_WORK" "$AT_STEPS"
chmod 700 "$AT_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$AT_PROC" 40
printf 'note\n' >"$AT_WORK/note.txt"
cat >"$AT_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PEOF

"$GO_WRAPPER" --service socket --runtime-dir "$AT_RUNTIME" \
  --work "$AT_WORK" --context-id ctx-host-top-attrib-toggle --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$AT_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$AT_DIR/svc.out" 2>"$AT_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$AT_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: attribution toggle service exited early" >&2
    cat "$AT_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$AT_SOCK" ] || {
  echo "test: attribution toggle context socket missing" >&2
  cat "$AT_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$AT_HOSTTOKEN" ] || {
  echo "test: attribution toggle host-token missing" >&2
  cat "$AT_DIR/svc.err" >&2 || true
  exit 1
}
AT_TOKEN_VALUE=$(cat "$AT_TOKEN")
AT_HOSTTOKEN_VALUE=$(cat "$AT_HOSTTOKEN")

run_at_host() {
  name=$1
  script=$2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$AT_SOCK" --token-file "$AT_TOKEN" \
    --host-token-file "$AT_HOSTTOKEN" --role edit --work "$AT_WORK" \
    --profile-config "$AT_PROFILE" --exit-after-ready --windowed-view \
    --width 800 --height 420 --script "$script" \
    --ppm-step-dir "$AT_STEPS/$name" --ppm "$AT_DIR/$name.ppm" \
    >"$AT_DIR/$name.out" 2>"$AT_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: attribution toggle host $name exited $rc" >&2
    cat "$AT_DIR/$name.out" "$AT_DIR/$name.err" >&2 || true
    tail -30 "$AT_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AT_DIR/$name.err" || {
    echo "test: attribution toggle host $name missing ready stage" >&2
    cat "$AT_DIR/$name.err" >&2 || true
    exit 1
  }
}

cat >"$AT_DIR/main.txt" <<'XEOF'
command list
command run top
key C-x .
key C-x ,
scroll-x 60
top-toggle-attribution show
key C-x .
key C-x ,
top-toggle-attribution hide
scroll-to-x 0
top-toggle-attribution show
key T
key T
command run top toggle attribution
command run top toggle attribution
describe-key open
describe-key key T
describe-key close
command open top toggle
key Escape
key A-x
text top toggle attribution
key Enter
top-toggle-attribution show
top-sort pid
top-filter proc-10
top-clear-filter
top-tick
top-refresh
key C-x .
key C-x ,
top-detail
top-detail close
XEOF
run_at_host main "$AT_DIR/main.txt"

cat >"$AT_DIR/rawkey.txt" <<'XEOF'
command run top
rawkey 42 down
rawkey 20 down
rawkey 20 up
rawkey 42 up
rawkey 42 down
rawkey 20 down
rawkey 20 up
rawkey 42 up
XEOF
run_at_host rawkey "$AT_DIR/rawkey.txt"

cat >"$AT_DIR/nonproc.txt" <<'XEOF'
open-file note.txt 1 1
key T
command run top toggle attribution
XEOF
run_at_host nonproc "$AT_DIR/nonproc.txt"

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

AT_DIR="$AT_DIR" AT_TOKEN_VALUE="$AT_TOKEN_VALUE" \
AT_HOSTTOKEN_VALUE="$AT_HOSTTOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.AT_DIR
function fail(m) { console.error('test: top attribution toggle ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function readLines(file) {
  const raw = Fs.readFileSync(Path.join(dir, file), 'utf8').split('\n')
  const steps = []
  let bucket = []
  for (const l of raw) {
    if (l.startsWith('info script_step ')) {
      steps.push({ step: l, logs: bucket })
      bucket = []
    } else bucket.push(l)
  }
  return { raw, steps }
}
function findStep(steps, sub, from) {
  for (let i = from || 0; i < steps.length; i++)
    if (steps[i].step.includes(sub)) return i
  return -1
}
function layoutLog(step, action) {
  return step.logs.find(l => l.startsWith('info host_processes_layout action=' + action + ' '))
}
function hscrollMax(step) {
  const l = step.logs.find(x => /^info host_hscroll action=scroll right /.test(x))
  check(l, 'horizontal scroll right log missing in ' + step.step)
  const m = l.match(/ max_x=(\d+) /)
  check(m, 'horizontal scroll max_x missing: ' + l)
  return Number(m[1])
}
const main = readLines('main.out')
const raw = main.raw
const steps = main.steps
const list = raw.filter(l => l.startsWith('info host_command_list '))
const cmdLine = list.find(l => l.includes('name="top toggle attribution"'))
check(cmdLine, 'top toggle attribution missing from command list')
check(/key="T" /.test(cmdLine), 'top toggle attribution not bound to T: ' + cmdLine)
check(/modes=processes/.test(cmdLine) && !/modes=global/.test(cmdLine),
  'top toggle attribution must be processes-scoped: ' + cmdLine)

const openIdx = findStep(steps, 'command=command run top')
check(openIdx >= 0, 'top open step missing')
const firstRight = findStep(steps, 'command=key C-x .', openIdx + 1)
const firstLeft = findStep(steps, 'command=key C-x ,', firstRight + 1)
const showIdx = findStep(steps, 'command=top-toggle-attribution show', firstLeft + 1)
const showRight = findStep(steps, 'command=key C-x .', showIdx + 1)
const showLeft = findStep(steps, 'command=key C-x ,', showRight + 1)
const hideIdx = findStep(steps, 'command=top-toggle-attribution hide', showLeft + 1)
const show2Idx = findStep(steps, 'command=top-toggle-attribution show', hideIdx + 1)
const keyT1 = findStep(steps, 'command=key T', show2Idx + 1)
const keyT2 = findStep(steps, 'command=key T', keyT1 + 1)
check([ openIdx, firstRight, firstLeft, showIdx, showRight, showLeft, hideIdx,
        show2Idx, keyT1, keyT2 ].every(x => x >= 0), 'main toggle steps missing')

const defaultMax = hscrollMax(steps[firstRight])
const shownMax = hscrollMax(steps[showRight])
check(shownMax - defaultMax === 36,
  'attribution columns width delta expected 36, got ' + (shownMax - defaultMax) +
  ' (default=' + defaultMax + ' shown=' + shownMax + ')')
check(layoutLog(steps[showIdx], 'toggle-attribution').includes('attrib_show=1'),
  'script show log missing')
check(layoutLog(steps[hideIdx], 'toggle-attribution').includes('attrib_show=0'),
  'script hide log missing')
check(layoutLog(steps[keyT1], 'toggle-attribution').includes('attrib_show=0'),
  'key T hide log missing')
check(layoutLog(steps[keyT2], 'toggle-attribution').includes('attrib_show=1'),
  'key T show log missing')

const cmdToggle1 = findStep(steps, 'command=command run top toggle attribution', keyT2 + 1)
const cmdToggle2 = findStep(steps, 'command=command run top toggle attribution', cmdToggle1 + 1)
check(cmdToggle1 > keyT2 && cmdToggle2 > cmdToggle1, 'command toggle steps missing')
check(layoutLog(steps[cmdToggle1], 'toggle-attribution').includes('attrib_show=0'),
  'command toggle hide log missing')
check(layoutLog(steps[cmdToggle2], 'toggle-attribution').includes('attrib_show=1'),
  'command toggle show log missing')

const dk = findStep(steps, 'command=describe-key key T', cmdToggle2 + 1)
check(dk >= 0, 'describe-key T step missing')
check(steps[dk].logs.some(l => /^info describe_key key="T" command="top toggle attribution" desc="Toggle attribution columns" context="service" mode=processes found=1$/.test(l)),
  'describe-key T resolution missing: ' + JSON.stringify(steps[dk].logs.slice(0, 4)))
check(steps.some(s => s.logs.some(l => l.startsWith('info execute_overlay ') &&
      /needle="top toggle"/.test(l) && l.includes('top toggle attribution'))),
  'A-x/execute overlay missing top toggle attribution')

const axIdx = findStep(steps, 'command=key A-x', dk + 1)
const axEnter = findStep(steps, 'command=key Enter', axIdx + 1)
check(axIdx >= 0 && axEnter > axIdx, 'A-x steps missing')
const axBefore = steps.filter(s => layoutLog(s, 'toggle-attribution')).length
check(axBefore >= 6, 'toggle log count before A-x: ' + axBefore)
// A-x run text "top toggle attribution" flips from shown (after command x2)
// to hidden and logs the toggle.
check(layoutLog(steps[axEnter], 'toggle-attribution').includes('attrib_show=0'),
  'A-x did not execute top toggle attribution')

const preserveShow = findStep(steps, 'command=top-toggle-attribution show', axEnter + 1)
check(preserveShow > axEnter, 'preserve show step missing')
const lastRight = steps.map((s, i) => i).filter(i => steps[i].step.includes('command=key C-x .')).pop()
const lastLeft = steps.map((s, i) => i).filter(i => steps[i].step.includes('command=key C-x ,')).pop()
check(lastRight > preserveShow && lastLeft > lastRight, 'preservation scroll steps missing')
check(hscrollMax(steps[lastRight]) === shownMax,
  'attribution visibility not preserved across sort/filter/tick/refresh')
// Detail overlay remains available after preserving columns and closes cleanly.
check(steps.some(s => s.logs.some(l => /host_processes_overlay action=detail-open /.
      test(l))), 'detail open missing after attribution toggle')
check(steps.some(s => s.logs.some(l => /host_processes_overlay action=detail-close /.
      test(l))), 'detail close missing')

// PPM evidence: default-hidden vs shown and hide/show frame changes.
function stepFile(i) { return 'step-' + String(i + 1).padStart(2, '0') + '.ppm' }
const ppmDir = Path.join(dir, 'steps', 'main')
const ppmFiles = Fs.readdirSync(ppmDir).sort()
function dbg() { return 'open=' + openIdx + ' show=' + showIdx + ' hide=' + hideIdx }
check(!Fs.readFileSync(Path.join(ppmDir, stepFile(openIdx)))
       .equals(Fs.readFileSync(Path.join(ppmDir, stepFile(showIdx)))),
  'default-hidden vs shown frame identical ' + dbg())
check(!Fs.readFileSync(Path.join(ppmDir, stepFile(showIdx)))
       .equals(Fs.readFileSync(Path.join(ppmDir, stepFile(hideIdx)))),
  'show vs hide frame identical ' + dbg())

// Rawkey shift+T path reaches the same toggle.
const rk = readLines('rawkey.out')
const rkSteps = rk.steps
const rkOpen = findStep(rkSteps, 'command=command run top')
const rkT1 = findStep(rkSteps, 'command=rawkey 20 down', rkOpen + 1)
const rkT2 = findStep(rkSteps, 'command=rawkey 20 down', rkT1 + 1)
check(rkOpen >= 0 && rkT1 > rkOpen && rkT2 > rkT1, 'rawkey T steps missing')
check(rkSteps[rkT1].logs.some(l => /key source=wayland .*token=T /.test(l)),
  'rawkey shift+T token missing')
check(layoutLog(rkSteps[rkT1], 'toggle-attribution').includes('attrib_show=1'),
  'rawkey T show log missing')
check(layoutLog(rkSteps[rkT2], 'toggle-attribution').includes('attrib_show=0'),
  'rawkey T hide log missing')

// Non-processes surfaces never toggle attribution or send process actions.
const np = readLines('nonproc.out')
check(!np.raw.some(l => l.includes('action=toggle-attribution')),
  'toggle-attribution leaked onto non-processes surface')
check(!np.raw.some(l => l.includes('host_processes action=toggle-attribution')),
  'non-processes surface sent processes action')
check(!np.raw.some(l => /host_command kind=execute command="top toggle attribution".* ok=1 /.test(l)),
  'non-processes command run unexpectedly succeeded')

for (const name of [ 'main.out', 'main.err', 'rawkey.out', 'nonproc.out',
                     'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  check(!t.includes('proc-100'), 'process comm/cmdline leaked into ' + name)
  for (const secret of [ process.env.AT_TOKEN_VALUE, process.env.AT_HOSTTOKEN_VALUE ])
    if (secret) check(!t.includes(secret), 'token leaked into ' + name)
}
console.log('  top attribution toggle default-hidden/key T/script/command/A-x/describe-key/width/state/PPM/non-leak PASS')
NODE

echo "test: PASS top attribution toggle under Weston"
