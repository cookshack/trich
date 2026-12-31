#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Top sampling pause (owner request): `S` / processes-scoped `top toggle pause`
# toggles paused/resumed sampling, shows bold `STOPPED` in the summary title, freezes
# manual ticks while an explicit refresh stays one-shot, and discovers through
# command-list/describe-key/A-x. Covers script/key/rawkey paths, PPM frame
# changes, non-processes scoping, and no secret/token leaks.
TPZ_DIR="$TMP/top-pause"
TPZ_RUNTIME="$TPZ_DIR/runtime"
TPZ_WORK="$TPZ_DIR/work"
TPZ_SOCK="$TPZ_RUNTIME/context.sock"
TPZ_TOKEN="$TPZ_RUNTIME/token"
TPZ_HOSTTOKEN="$TPZ_RUNTIME/host-token"
TPZ_STEPS="$TPZ_DIR/steps"
TPZ_PROFILE="$TPZ_DIR/profile.json"
mkdir -p "$TPZ_RUNTIME" "$TPZ_WORK" "$TPZ_STEPS"
chmod 700 "$TPZ_RUNTIME"
printf 'note\n' >"$TPZ_WORK/note.txt"
cat >"$TPZ_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PEOF

"$GO_WRAPPER" --service socket --runtime-dir "$TPZ_RUNTIME" \
  --work "$TPZ_WORK" --context-id ctx-host-top-pause --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$ROOT/logic-go/fixtures/procfs/basic" \
  --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TPZ_DIR/svc.out" 2>"$TPZ_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TPZ_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top pause service exited early" >&2
    cat "$TPZ_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TPZ_SOCK" ] || {
  echo "test: top pause context socket missing" >&2
  cat "$TPZ_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TPZ_HOSTTOKEN" ] || {
  echo "test: top pause host-token missing" >&2
  cat "$TPZ_DIR/svc.err" >&2 || true
  exit 1
}
TPZ_TOKEN_VALUE=$(cat "$TPZ_TOKEN")
TPZ_HOSTTOKEN_VALUE=$(cat "$TPZ_HOSTTOKEN")

run_tpz_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$TPZ_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TPZ_SOCK" --token-file "$TPZ_TOKEN" \
    --host-token-file "$TPZ_HOSTTOKEN" --role edit --work "$TPZ_WORK" \
    --profile-config "$TPZ_PROFILE" --exit-after-ready --windowed-view \
    --width 1000 --height 440 --script "$script" \
    --ppm-step-dir "$TPZ_STEPS/$name" --ppm "$TPZ_DIR/$name.ppm" "$@" \
    >"$TPZ_DIR/$name.out" 2>"$TPZ_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top pause host $name exited $rc" >&2
    cat "$TPZ_DIR/$name.out" "$TPZ_DIR/$name.err" >&2 || true
    tail -30 "$TPZ_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TPZ_DIR/$name.err" || {
    echo "test: top pause host $name missing ready stage" >&2
    cat "$TPZ_DIR/$name.err" >&2 || true
    exit 1
  }
}

cat >"$TPZ_DIR/main.txt" <<'XEOF'
command list
command run top
top-tick
key S
top-tick
key S
top-tick
top-toggle-pause on
top-toggle-pause off
command run top toggle pause
command run top toggle pause
describe-key open
describe-key key S
describe-key close
command open top toggle
key Escape
key A-x
text top toggle pause
key Escape
XEOF
run_tpz_host main "$TPZ_DIR/main.txt"

cat >"$TPZ_DIR/rawkey.txt" <<'XEOF'
command run top
rawkey 42 down
rawkey 31 down
rawkey 31 up
rawkey 42 up
rawkey 42 down
rawkey 31 down
rawkey 31 up
rawkey 42 up
XEOF
run_tpz_host rawkey "$TPZ_DIR/rawkey.txt"

# Real event loop (no script per-step present): S must schedule its own full
# redraw so the STOPPED marker appears immediately, not only on an unrelated
# frame/event.  Rawkey host above left top focused in the live service.
cat >"$TPZ_DIR/bench.txt" <<'XEOF'
200 keyseq S
200 keyseq S
100 finish
XEOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$TPZ_SOCK" --token-file "$TPZ_TOKEN" \
  --host-token-file "$TPZ_HOSTTOKEN" --role edit --work "$TPZ_WORK" \
  --profile-config "$TPZ_PROFILE" --windowed-view \
  --width 1000 --height 440 --latency-bench "$TPZ_DIR/bench.txt" \
  >"$TPZ_DIR/bench.out" 2>"$TPZ_DIR/bench.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: top pause bench host exited $rc" >&2
  cat "$TPZ_DIR/bench.out" "$TPZ_DIR/bench.err" >&2 || true
  tail -30 "$TPZ_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TPZ_DIR/bench.err" || {
  echo "test: top pause bench host missing ready stage" >&2
  cat "$TPZ_DIR/bench.err" >&2 || true
  exit 1
}

cat >"$TPZ_DIR/nonproc.txt" <<'XEOF'
open-file note.txt 1 1
key S
command run top toggle pause
XEOF
run_tpz_host nonproc "$TPZ_DIR/nonproc.txt"

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

TPZ_DIR="$TPZ_DIR" TPZ_TOKEN_VALUE="$TPZ_TOKEN_VALUE" \
TPZ_HOSTTOKEN_VALUE="$TPZ_HOSTTOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TPZ_DIR
function fail(m) { console.error('test: top pause ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function readSteps(name) {
  const lines = Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8').split('\n')
  const steps = []
  let bucket = []
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      steps.push({ line: l, logs: bucket })
      bucket = []
    } else bucket.push(l)
  }
  return { lines, steps }
}
function findStep(env, sub, start) {
  for (let i = start || 0; i < env.steps.length; i++)
    if (env.steps[i].line.includes(sub)) return i
  return -1
}
function stepEnv(env, sub, start, label) {
  const i = findStep(env, sub, start)
  if (i < 0) fail('missing step ' + (label || sub))
  return { idx: i, step: env.steps[i] }
}
function has(step, re, m) {
  if (!step.logs.some(l => re.test(l)))
    fail(m + ' missing ' + re + ' in ' +
      JSON.stringify(step.logs.filter(l => /process|describe|execute|pause|error|warn/.test(l)).slice(-10)))
}
function none(step, re, m) {
  if (step.logs.some(l => re.test(l)))
    fail(m + ' unexpected ' + re + ' in ' +
      JSON.stringify(step.logs.filter(l => /process|pause/.test(l)).slice(-10)))
}
function viewLog(step) {
  const l = step.logs.find(x => x.startsWith('info service_processes ') && x.includes('view='))
  if (!l) fail('missing service_processes log in step: ' + step.line)
  return l
}
function viewField(step, field) {
  const l = viewLog(step)
  const m = l.match(new RegExp('(?:^| )' + field + '=([^ ]+)'))
  return m ? m[1] : null
}
function layoutLog(step, action) {
  return step.logs.find(l => l.startsWith('info host_processes_layout action=' + action + ' '))
}

const main = readSteps('main')
const listLine = main.lines.find(l => l.startsWith('info host_command_list ') &&
  l.includes('name="top toggle pause"'))
check(listLine, 'top toggle pause missing from command list')
check(/key="S" /.test(listLine), 'top toggle pause not bound to S: ' + listLine)
check(/modes=processes/.test(listLine) && !/modes=global/.test(listLine),
  'top toggle pause must be processes-scoped: ' + listLine)

let st = stepEnv(main, 'command=key S', 0, 'key S pause')
has(st.step, /host_processes action=toggle-pause source=key ok=1 response_ok=1/, 'key S pause action')
has(st.step, /host_processes_layout action=toggle-pause source=key ok=1 .*paused=1/, 'key S paused layout')
check(viewField(st.step, 'paused') === '1', 'key S service paused=1: ' + viewLog(st.step))
const pausedIdx = st.idx
const pauseRev = viewField(st.step, 'revision')
const pausedTick = stepEnv(main, 'command=top-tick', st.idx + 1, 'paused top-tick')
has(pausedTick.step, /host_processes action=tick source=script ok=1 response_ok=1/, 'paused tick action')
check(viewField(pausedTick.step, 'paused') === '1' &&
      viewField(pausedTick.step, 'revision') === pauseRev,
  'paused top-tick changed paused revision')
st = stepEnv(main, 'command=key S', pausedTick.idx + 1, 'key S resume')
has(st.step, /host_processes_layout action=toggle-pause source=key ok=1 .*paused=0/, 'key S resumed layout')
check(viewField(st.step, 'paused') === '0', 'key S service paused=0')
const resumedIdx = st.idx
const resumedTick = stepEnv(main, 'command=top-tick', st.idx + 1, 'resumed top-tick')
has(resumedTick.step, /host_processes action=tick source=script ok=1 response_ok=1/, 'resumed tick action')
check(viewField(resumedTick.step, 'paused') === '0', 'resumed top-tick not unpaused')

let scriptOn = stepEnv(main, 'command=top-toggle-pause on', resumedTick.idx + 1, 'script pause on')
has(scriptOn.step, /host_processes action=toggle-pause source=script ok=1 response_ok=1/, 'script pause action')
has(scriptOn.step, /host_processes_layout action=toggle-pause source=script ok=1 .*paused=1/, 'script pause layout')
let scriptOff = stepEnv(main, 'command=top-toggle-pause off', scriptOn.idx + 1, 'script pause off')
has(scriptOff.step, /host_processes_layout action=toggle-pause source=script ok=1 .*paused=0/, 'script resume layout')

let cmdOn = stepEnv(main, 'command=command run top toggle pause', scriptOff.idx + 1, 'command pause')
has(cmdOn.step, /host_command kind=execute command="top toggle pause" source=(command|direct) context=service ok=1/, 'command pause execute')
has(cmdOn.step, /host_processes action=toggle-pause source=(command|direct) ok=1 response_ok=1/, 'command pause action')
has(cmdOn.step, /host_processes_layout action=toggle-pause .*paused=1/, 'command pause layout')
let cmdOff = stepEnv(main, 'command=command run top toggle pause', cmdOn.idx + 1, 'command resume')
has(cmdOff.step, /host_processes_layout action=toggle-pause .*paused=0/, 'command resume layout')

const dk = stepEnv(main, 'command=describe-key key S', cmdOff.idx + 1, 'describe-key S')
has(dk.step, /^info describe_key key="S" command="top toggle pause" desc="Pause or resume process table sampling" context="service" mode=processes found=1$/, 'describe-key S')
const overlay = stepEnv(main, 'command=command open top toggle', dk.idx + 1, 'execute overlay')
has(overlay.step, /^info execute_overlay .*pause/, 'execute overlay pause command')
const ax = stepEnv(main, 'command=key A-x', overlay.idx + 1, 'A-x open')
const axText = stepEnv(main, 'command=text top toggle pause', ax.idx + 1, 'A-x text')
check(main.lines.some(l => l.startsWith('info execute_overlay ') &&
  l.includes('top toggle pause')), 'A-x overlay missing top toggle pause')

// PPM evidence: pausing adds the bold STOPPED summary marker, resuming removes it.
function differ(a, b) { return !Fs.readFileSync(a).equals(Fs.readFileSync(b)) }
function mainFile(i) {
  return Path.join(dir, 'steps', 'main', 'step-' + String(i + 1).padStart(2, '0') + '.ppm')
}
check(differ(mainFile(pausedIdx - 1), mainFile(pausedIdx)),
  'pausing did not change rendered frame')
check(differ(mainFile(pausedIdx), mainFile(resumedIdx)),
  'resuming did not change rendered frame')

// Rawkey shift+S path reaches the same toggle on the real evdev route.
const raw = readSteps('rawkey')
let rk = stepEnv(raw, 'command=rawkey 31 down', 0, 'rawkey S down')
has(rk.step, /^key source=wayland .*token=S /, 'rawkey S token')
has(rk.step, /host_processes action=toggle-pause source=key ok=1 response_ok=1/, 'rawkey S action')
has(rk.step, /host_processes_layout action=toggle-pause source=key ok=1 .*paused=1/, 'rawkey S paused layout')
let rk2 = stepEnv(raw, 'command=rawkey 31 down', rk.idx + 1, 'rawkey S second down')
has(rk2.step, /^key source=wayland .*token=S /, 'rawkey second S token')
has(rk2.step, /host_processes_layout action=toggle-pause source=key ok=1 .*paused=0/, 'rawkey S resumed layout')

// Event-loop S toggles request immediate full-damage redraws (no script
// per-step present); the STOPPED frame is not left to unrelated events.
const benchLines = Fs.readFileSync(Path.join(dir, 'bench.out'), 'utf8').split('\n')
const bpause = benchLines.findIndex(l =>
  /^info host_processes_layout action=toggle-pause .*paused=1$/.test(l))
check(bpause >= 0, 'bench keyseq S pause layout missing')
const bresume = benchLines.findIndex((l, i) =>
  i > bpause && /^info host_processes_layout action=toggle-pause .*paused=0$/.test(l))
check(bresume > bpause, 'bench keyseq S resume layout missing')
const bpauseRedraw = benchLines.slice(bpause + 1, bresume).findIndex(l =>
  /^info redraw .* force=1$/.test(l))
check(bpauseRedraw >= 0, 'bench pause did not schedule an immediate full redraw')
const bresumeRedraw = benchLines.slice(bresume + 1).findIndex(l =>
  /^info redraw .* force=1$/.test(l))
check(bresumeRedraw >= 0, 'bench resume did not schedule an immediate full redraw')
check(benchLines.some(l => l.startsWith('info host_detach reason=latency_bench_done')),
  'bench host did not finish through the event loop')
for (const name of [ 'bench.out', 'bench.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  for (const s of [ 'TRICH_SECRET_SHOULD_NOT_BE_READ', 'ENV-DECOY',
                    'cmdline-decoy', '--password=TRICH', 'proc-1000' ])
    check(!t.includes(s), s + ' leaked into ' + name)
}

// Non-processes surfaces never toggle top sampling or send processes ops.
const nonproc = readSteps('nonproc')
check(!nonproc.lines.some(l => /host_processes action=toggle-pause|host_processes_layout action=toggle-pause/.test(l)),
  'editable surface leaked top pause action')
check(!nonproc.lines.some(l => /window_request .*op=processes/.test(l)),
  'editable surface sent processes request')
check(!nonproc.lines.some(l => /host_command kind=execute command="top toggle pause".* ok=1 /.test(l)),
  'non-processes command run unexpectedly succeeded')

const sentinels = [ 'TRICH_SECRET_SHOULD_NOT_BE_READ', 'ENV-DECOY',
  'cmdline-decoy', '--password=TRICH', 'proc-1000' ]
const token = process.env.TPZ_TOKEN_VALUE
const hostToken = process.env.TPZ_HOSTTOKEN_VALUE
for (const name of [ 'main.out', 'main.err', 'rawkey.out', 'rawkey.err',
                     'bench.out', 'bench.err', 'nonproc.out', 'nonproc.err',
                     'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  for (const s of sentinels) check(!t.includes(s), s + ' leaked into ' + name)
  check(!t.includes(token), 'service token leaked into ' + name)
  check(!t.includes(hostToken), 'host token leaked into ' + name)
}
for (const sub of [ 'main', 'rawkey', 'nonproc' ]) {
  const sd = Path.join(dir, 'steps', sub)
  if (!Fs.existsSync(sd)) continue
  for (const f of Fs.readdirSync(sd).filter(x => x.endsWith('.ppm'))) {
    const t = Fs.readFileSync(Path.join(sd, f)).toString('latin1')
    for (const s of sentinels) check(!t.includes(s), s + ' leaked into PPM ' + sub + '/' + f)
  }
}
console.log('  top pause S/command/script/rawkey/describe-key/overlay/refresh/PPM/scoping PASS')
NODE

echo "test: PASS top sampling pause under Weston"
