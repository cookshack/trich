#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Top signal fallback: when the selected process row is missing from the
# current row window (e.g. the table was scrolled away from it), `k` selects
# and reveals the very first row before opening the signal prompt.
SF_DIR="$TMP/top-signal-select-first"
SF_RUNTIME="$SF_DIR/runtime"
SF_WORK="$SF_DIR/work"
SF_SOCK="$SF_RUNTIME/context.sock"
SF_TOKEN="$SF_RUNTIME/token"
SF_HOSTTOKEN="$SF_RUNTIME/host-token"
SF_STEPS="$SF_DIR/steps"
SF_PROC="$SF_DIR/procroot"
SF_PROFILE="$SF_DIR/profile.json"
mkdir -p "$SF_RUNTIME" "$SF_WORK" "$SF_STEPS"
chmod 700 "$SF_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$SF_PROC" 40
printf 'note\n' >"$SF_WORK/note.txt"
cat >"$SF_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PEOF

"$GO_WRAPPER" --service socket --runtime-dir "$SF_RUNTIME" \
  --work "$SF_WORK" --context-id ctx-host-top-signal-first --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$SF_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$SF_DIR/svc.out" 2>"$SF_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SF_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: signal select-first service exited early" >&2
    cat "$SF_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SF_SOCK" ] || {
  echo "test: signal select-first context socket missing" >&2
  cat "$SF_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$SF_HOSTTOKEN" ] || {
  echo "test: signal select-first host-token missing" >&2
  cat "$SF_DIR/svc.err" >&2 || true
  exit 1
}

cat >"$SF_DIR/main.txt" <<'EOF'
command run top
top-select 0
scroll 100
key k
key Escape
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$SF_SOCK" --token-file "$SF_TOKEN" \
  --host-token-file "$SF_HOSTTOKEN" --role edit --work "$SF_WORK" \
  --profile-config "$SF_PROFILE" --exit-after-ready --windowed-view \
  --width 800 --height 420 --script "$SF_DIR/main.txt" \
  --ppm-step-dir "$SF_STEPS/main" --ppm "$SF_DIR/main.ppm" \
  >"$SF_DIR/main.out" 2>"$SF_DIR/main.err"
SF_RC=$?
set -e
if [ "$SF_RC" -ne 0 ]; then
  echo "test: signal select-first host exited $SF_RC" >&2
  cat "$SF_DIR/main.out" "$SF_DIR/main.err" >&2 || true
  tail -40 "$SF_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$SF_DIR/main.err" || {
  echo "test: signal select-first host missing ready stage" >&2
  cat "$SF_DIR/main.err" >&2 || true
  exit 1
}

SF_DIR="$SF_DIR" SF_STEPS="$SF_STEPS" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.SF_DIR
const stepsDir = process.env.SF_STEPS
function fail(m) { console.error('test: signal select-first ' + m); process.exit(1) }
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

const scrollIdx = findStep('command=scroll 100')
const kIdx = findStep('command=key k', scrollIdx + 1)
const escIdx = findStep('command=key Escape', kIdx + 1)
check(scrollIdx >= 0 && kIdx === scrollIdx + 1 && escIdx === kIdx + 1,
  'scroll/k/Escape steps missing')
const kLogs = stepLogs(kIdx)
// The fallback selects row 0 (and reveals it) before opening the prompt.
const selectPos = kLogs.search(/host_processes action=select source=key ok=1 response_ok=1/)
const confirmPos = kLogs.search(/host_processes_action action=signal result=confirm ok=1 response_ok=1 .* decision=confirm reason=review source=key/)
const promptPos = kLogs.search(/host_prompt active=1 kind=process-signal target=<redacted> /)
check(selectPos >= 0, 'missing fallback select row 0 log: ' + kLogs.slice(-800))
check(/service_response_row id=w\d+ .* action=select row=0 row_id=/.test(kLogs),
  'fallback did not select row 0: ' + kLogs.slice(-1200))
check(confirmPos > selectPos, 'fallback did not select first row before confirm')
check(promptPos > confirmPos, 'signal prompt did not open after fallback select')
check(/host_prompt_placeholder active=1 kind=process-signal present=1 len=2/.test(kLogs),
  'signal prompt 15 placeholder missing after fallback')
check(/host_prompt active=1 kind=process-signal target=<redacted> session= text="" event=open/.test(kLogs),
  'signal prompt should open empty with placeholder after fallback')
check(lines.some(l => /^info host_prompt_panel active=1 kind=process-signal .* header_rows=1 input_rows=1 .* title="Send signal to <redacted>\?" source=render$/.test(l)),
  'fallback multi-line signal prompt panel geometry missing')
check(lines.some(l => /^info host_ui_text kind=prompt-panel text="Send signal to <redacted>\?" source=render$/.test(l)),
  'fallback compact signal prompt question missing')
for (const l of lines) {
  if (l.startsWith('info host_prompt_panel ') && l.includes('kind=process-signal '))
    check(!/comm|kind other|profile|context|proc-10|pid \d/.test(l),
      'fallback signal prompt panel question not compact/redacted: ' + l)
}
check(/service_reveal kind=processes .* target=0 /.test(kLogs) &&
  /window_request id=w\d+ op=view-scroll .*"y":0/.test(kLogs),
  'fallback did not reveal/scroll to first row: ' + kLogs.slice(-1600))
check(/host_processes_action action=signal result=noop .* reason=cancel source=key/.test(stepLogs(escIdx)),
  'fallback signal prompt cancel noop missing')
check(differ(kIdx - 1, kIdx), 'fallback prompt/select did not change frame')
for (const l of kLogs.split('\n')) {
  if (/kind=process-signal|host_processes_action action=signal/.test(l))
    check(!/pid \d|proc-10|comm=/.test(l), 'fallback log leaked target: ' + l)
}
console.log('  top signal missing-selection selects/reveals first row BEFORE prompt PASS')
NODE

echo "test: PASS top signal fallback selects first row before signalling under Weston"
