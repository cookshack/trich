#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Top signal action (owner request): `k` asks for a signal with 15 as dim
# placeholder; Enter sends it to the selected process. Covers prompt open/cancel/
# invalid/default, explicit script `top-signal 9`, command/describe-key
# discoverability, real live-/proc delivery to helper processes, redacted
# prompt/action logs, and PPM prompt evidence.
TS_DIR="$TMP/top-signal"
TS_RUNTIME="$TS_DIR/runtime"
TS_WORK="$TS_DIR/work"
TS_SOCK="$TS_RUNTIME/context.sock"
TS_TOKEN="$TS_RUNTIME/token"
TS_HOSTTOKEN="$TS_RUNTIME/host-token"
TS_STEPS="$TS_DIR/steps"
TS_PROFILE="$TS_DIR/profile.json"
TS_HELP="$TS_DIR/helpers"
mkdir -p "$TS_RUNTIME" "$TS_WORK" "$TS_STEPS" "$TS_HELP"
chmod 700 "$TS_RUNTIME"
printf 'note\n' >"$TS_WORK/note.txt"
cat >"$TS_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PEOF

ln -s /bin/sleep "$TS_HELP/sighelp1"
ln -s /bin/sleep "$TS_HELP/sighelp2"
"$TS_HELP/sighelp1" 300 &
H1PID=$!
"$TS_HELP/sighelp2" 300 &
H2PID=$!
cleanup() {
  kill -9 "$H1PID" "$H2PID" 2>/dev/null || true
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT

H1START=$(awk '{print $22}' "/proc/$H1PID/stat")
H2START=$(awk '{print $22}' "/proc/$H2PID/stat")

"$GO_WRAPPER" --service socket --runtime-dir "$TS_RUNTIME" \
  --work "$TS_WORK" --context-id ctx-host-top-signal --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TS_DIR/svc.out" 2>"$TS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TS_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top signal service exited early" >&2
    cat "$TS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TS_SOCK" ] || {
  echo "test: top signal context socket missing" >&2
  cat "$TS_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TS_HOSTTOKEN" ] || {
  echo "test: top signal host-token missing" >&2
  cat "$TS_DIR/svc.err" >&2 || true
  exit 1
}

cat >"$TS_DIR/main.txt" <<EOF
command list
command run top
describe-key open
describe-key key k
describe-key close
top-filter sighelp1
top-select id:${H1PID}:${H1START}
key k
key Escape
key k
key Backspace
key Backspace
text 0
key Enter
key Backspace
key Enter
top-clear-filter
top-filter sighelp2
top-select id:${H2PID}:${H2START}
top-signal 9
key Enter
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 60 "$BIN" --socket "$TS_SOCK" --token-file "$TS_TOKEN" \
  --host-token-file "$TS_HOSTTOKEN" --role edit --work "$TS_WORK" \
  --profile-config "$TS_PROFILE" --exit-after-ready --windowed-view \
  --width 900 --height 560 --script "$TS_DIR/main.txt" \
  --ppm-step-dir "$TS_STEPS/main" --ppm "$TS_DIR/main.ppm" \
  >"$TS_DIR/main.out" 2>"$TS_DIR/main.err"
TS_RC=$?
set -e
if [ "$TS_RC" -ne 0 ]; then
  echo "test: top signal host exited $TS_RC" >&2
  cat "$TS_DIR/main.out" "$TS_DIR/main.err" >&2 || true
  tail -40 "$TS_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TS_DIR/main.err" || {
  echo "test: top signal host missing ready stage" >&2
  cat "$TS_DIR/main.err" >&2 || true
  exit 1
}

# Wait for each helper to become a zombie, then reap its real wait status in
# the parent shell (a command-substitution subshell cannot wait on children).
wait_helper_ready() {
  pid=$1
  i=0
  while [ "$i" -lt 400 ]; do
    if [ ! -r "/proc/$pid/stat" ]; then
      return 0
    fi
    st=$(awk '{print $3}' "/proc/$pid/stat" 2>/dev/null || echo X)
    if [ "$st" = "Z" ] || [ "$st" = "X" ]; then
      return 0
    fi
    sleep 0.02
    i=$((i + 1))
  done
  echo "test: top signal helper $pid not terminated" >&2
  return 1
}
wait_helper_ready "$H1PID"
wait_helper_ready "$H2PID"
set +e
wait "$H1PID" 2>/dev/null
RC1=$?
wait "$H2PID" 2>/dev/null
RC2=$?
set -e
H1PID=""
H2PID=""
[ "$RC1" -eq 143 ] || {
  echo "test: helper1 exit status $RC1 (want SIGTERM 143)" >&2
  exit 1
}
[ "$RC2" -eq 137 ] || {
  echo "test: helper2 exit status $RC2 (want SIGKILL 137)" >&2
  exit 1
}

TS_DIR="$TS_DIR" TS_STEPS="$TS_STEPS" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TS_DIR
const stepsDir = process.env.TS_STEPS
function fail(m) { console.error('test: top signal ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = []
let bucket = []
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    steps.push({ step: l, logs: bucket })
    bucket = []
  } else if (l.trim()) bucket.push(l)
}
function findStep(sub, start) {
  for (let i = start || 0; i < steps.length; i++)
    if (steps[i].step.includes(sub)) return i
  return -1
}
function stepLogs(i) { return [steps[i].step, ...steps[i].logs].join('\n') }
function stepPath(i) {
  return Path.join(stepsDir, 'main', 'step-' + String(i + 1).padStart(2, '0') + '.ppm')
}
function differ(a, b) { return !Fs.readFileSync(stepPath(a)).equals(Fs.readFileSync(stepPath(b))) }

check(lines.some(l => l.includes('host_command_list ') &&
  l.includes('name="top signal" ') && l.includes('key="k"') &&
  l.includes('modes=processes')), 'command list top signal missing')
const dk = findStep('command=describe-key key k')
check(dk >= 0 && /^info describe_key key="k" command="top signal" desc="Send signal to selected process" context="service" mode=processes found=1$/
  .test(lines.find(l => l.startsWith('info describe_key key="k"')) || ''),
  'describe-key k top signal missing')

const firstK = findStep('command=key k')
const cancelIdx = findStep('command=key Escape', firstK + 1)
check(firstK >= 0 && cancelIdx === firstK + 1, 'first k/Escape steps missing')
check(/host_processes_action action=signal result=confirm .* decision=confirm reason=review source=key/.test(stepLogs(firstK)),
  'signal prompt request log missing: ' + stepLogs(firstK).slice(-600))
check(/host_prompt active=1 kind=process-signal target=<redacted> session= text="" event=open/.test(stepLogs(firstK)),
  'signal prompt open log missing/not redacted/not empty: ' + stepLogs(firstK))
check(/host_prompt_placeholder active=1 kind=process-signal present=1 len=2/.test(stepLogs(firstK)),
  'signal prompt 15 placeholder missing')
check(lines.some(l => /^info host_ui_text kind=prompt-panel text="Send signal to <redacted>\?" source=render$/.test(l)),
  'compact signal prompt panel question missing/leaked')
check(lines.some(l => /^info host_prompt_panel active=1 kind=process-signal .* header_rows=1 input_rows=1 .* title="Send signal to <redacted>\?" source=render$/.test(l)),
  'multi-line signal prompt panel geometry missing')
for (const l of lines) {
  if (l.startsWith('info host_prompt_panel ') && l.includes('kind=process-signal ')) {
    check(!/comm|kind other|profile|context|sighelp[12]|pid \d/.test(l),
      'signal prompt panel question not compact/redacted: ' + l)
  }
}
check(/host_processes_action action=signal result=noop .* reason=cancel source=key/.test(stepLogs(cancelIdx)),
  'signal prompt cancel noop missing: ' + stepLogs(cancelIdx))
check(!/host_processes_signal action=signal/.test(stepLogs(cancelIdx)),
  'cancel sent signal request')
const secondK = findStep('command=key k', cancelIdx + 1)
const invalidSubmit = findStep('command=key Enter', secondK + 1)
check(secondK >= 0 && invalidSubmit > secondK, 'invalid signal submit step missing')
check(/result=invalid ok=0 .* code=invalid_request .* reason=invalid_signal/.test(stepLogs(invalidSubmit)),
  'invalid signal log missing: ' + stepLogs(invalidSubmit).slice(-600))
check(/host_prompt_error kind=process-signal target=<redacted> reason=invalid_signal/.test(stepLogs(invalidSubmit)),
  'invalid signal prompt error missing/leaked target')
check(!/host_processes_signal action=signal/.test(stepLogs(invalidSubmit)),
  'invalid signal sent service request')
const goodSubmit = findStep('command=key Enter', invalidSubmit + 1)
check(goodSubmit > invalidSubmit, 'default signal submit step missing')
check(/host_processes_signal action=signal source=prompt signal=15 ok=1 response_ok=1 code= no_mutation=1/.test(stepLogs(goodSubmit)),
  'default SIGTERM signal log missing: ' + stepLogs(goodSubmit).slice(-600))
check(/host_processes_action action=signal result=allowed ok=1 response_ok=1 .* source=prompt/.test(stepLogs(goodSubmit)),
  'default signal action allowed log missing')
check(/service_response .*ok=1/.test(stepLogs(goodSubmit)),
  'default signal service response missing')
const explicitReq = findStep('command=top-signal 9')
const explicitSubmit = findStep('command=key Enter', explicitReq + 1)
check(explicitReq >= 0 && explicitSubmit >= 0, 'explicit signal steps missing')
check(/host_processes_signal action=signal source=prompt signal=9 ok=1 response_ok=1 code= no_mutation=1/.test(stepLogs(explicitSubmit)),
  'explicit SIGKILL signal log missing: ' + stepLogs(explicitSubmit).slice(-600))

// Prompt open, invalid input, and prompt clear change rendered frames.
check(differ(firstK - 1, firstK), 'signal prompt open did not change frame')
const text0 = findStep('command=text 0', invalidSubmit - 2)
check(text0 >= 0 && differ(text0 - 1, text0), 'signal prompt edit did not change frame')
check(differ(goodSubmit, goodSubmit + 1), 'signal prompt clear did not change frame')

// Prompt/action logs never leak pid/comm of the target.
for (const l of lines) {
  if (/kind=process-signal/.test(l)) {
    check(!/pid \d/.test(l) && !/sighelp[12]/.test(l),
      'signal prompt log leaked pid/comm: ' + l)
  }
  if (l.startsWith('info host_processes_action ') || l.startsWith('info host_processes_signal ')) {
    check(!/pid|comm=|sighelp[12]/.test(l), 'signal action log leaked pid/comm: ' + l)
  }
}
const svc = Fs.readFileSync(Path.join(dir, 'svc.err'), 'utf8') + '\n' +
            Fs.readFileSync(Path.join(dir, 'svc.out'), 'utf8')
const signals = svc.split('\n').filter(l => l.includes('info process_action action=signal '))
check(signals.some(l => /decision=allowed ok=1 .* reason=signal_sent no_mutation=1/.test(l)),
  'service signal allowed audit missing')
for (const l of signals) {
  check(!/pid=|comm=|cmdline|sighelp[12]/.test(l), 'service signal audit leaked row data: ' + l)
}
console.log('  top signal prompt/default/invalid/cancel/script/real-delivery/PPM PASS')
NODE

echo "test: PASS top signal key prompt sends signals to selected process under Weston"
