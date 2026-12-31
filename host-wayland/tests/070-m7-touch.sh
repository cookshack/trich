#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T1 touchpad/high-resolution pointer axis regression under headless Weston:
# full wl_pointer listener, smooth fractional accumulation, discrete/value120,
# horizontal safety, burst clamp/coalescing, service pane scroll movement,
# PPM frame shift, service survival and token non-leak.
M7_DIR="$TMP/m7"
M7_RUNTIME="$M7_DIR/runtime"
M7_WORK="$M7_DIR/work"
M7_SOCK="$M7_RUNTIME/context.sock"
M7_TOKEN="$M7_RUNTIME/token"
M7_STEPS="$M7_DIR/steps"
M7_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M7_RUNTIME" "$M7_WORK" "$M7_STEPS"
chmod 700 "$M7_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M7_WORK/notes.txt"
i=1
while [ "$i" -le 80 ]; do
  printf 'scroll line %02d\n' "$i" >>"$M7_WORK/long.txt"
  i=$((i + 1))
done
"$GO_WRAPPER" --service socket --runtime-dir "$M7_RUNTIME" --work "$M7_WORK" \
  --context-id ctx-host-m7t1 --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$M7_FIXTURE" \
  >"$M7_DIR/svc.out" 2>"$M7_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T1 socket service exited early" >&2
    cat "$M7_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7_SOCK" ] || {
  echo "test: M7-T1 context socket did not appear" >&2
  cat "$M7_DIR/svc.err" >&2 || true
  exit 1
}
M7_TOKEN_VALUE=$(cat "$M7_TOKEN")
cat >"$M7_DIR/axis.txt" <<'EOF'
open-file long.txt 1 1
axis-source finger
axis vertical 3
axis vertical 3
axis vertical 3
axis vertical 3
axis vertical 3
axis-batch vertical 3 20
axis horizontal 25
axis-batch horizontal 30 10
axis-discrete vertical 2
axis vertical 30
axis-value120 vertical 60
axis vertical 3.75
axis-value120 vertical 60
axis vertical 3.75
axis-batch vertical 100000 5
axis vertical 0
axis horizontal 0
axis-stop vertical
axis-source wheel
axis-discrete vertical 1
axis vertical 15
axis vertical 10
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M7_SOCK" --token-file "$M7_TOKEN" --role edit \
  --exit-after-ready --script "$M7_DIR/axis.txt" --ppm-step-dir "$M7_STEPS" \
  --ppm "$M7_DIR/m7.ppm" --width 800 --height 400 \
  >"$M7_DIR/axis.out" 2>"$M7_DIR/axis.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T1 axis host exited $rc" >&2
  cat "$M7_DIR/axis.out" "$M7_DIR/axis.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7_DIR/axis.err" || {
  echo "test: M7-T1 axis host missing ready stage" >&2
  cat "$M7_DIR/axis.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7_DIR/axis.out"; then
  echo "test: M7-T1 axis host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7_DIR/axis.out" >&2 || true
  exit 1
fi
node - "$M7_DIR/axis.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
const panes = []
let pending = []
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.push(line)
  else if (line.startsWith('info service_pane ')) panes.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, reqs: pending }
      pending = []
    }
  }
}
function fail(msg) { console.error('test: M7-T1 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
const expected = new Map([
  [5, 1], [8, 8], [12, 2], [16, 1], [17, 1024], [23, 3], [24, 3]
])
for (let n = 1; n <= 24; n++) {
  const reqs = step(n).reqs
  const scrolls = reqs.filter(l => /op=view-scroll/.test(l))
  if (expected.has(n)) {
    if (scrolls.length !== 1)
      fail('step ' + n + ' expected 1 view-scroll got ' + JSON.stringify(scrolls))
    if (!new RegExp('fields="pane":"[^"]+","dy":' + expected.get(n) + '$').test(scrolls[0]))
      fail('step ' + n + ' view-scroll dy mismatch: ' + scrolls[0])
  } else if (scrolls.length !== 0) {
    fail('step ' + n + ' unexpected view-scroll: ' + JSON.stringify(scrolls))
  }
}
for (const n of [9, 10, 19]) {
  const reqs = step(n).reqs.filter(l => /op=view-scroll|op=apply .*\["key","scroll"/.test(l))
  if (reqs.length !== 0)
    fail('horizontal step ' + n + ' sent a scroll request: ' + JSON.stringify(reqs))
}
// 81 logical lines (80 written + trailing newline) minus 19 content rows
// below the per-pane modeline clamps bottom scroll at first_line=62. The
// no-tab host (156/157) reclaims the old tab-bar row for one extra row.
if (!panes.some(l => /pane=pane-[0-9][0-9]* .*first_line=62 /.test(l)))
  fail('service pane did not scroll to first_line=62: ' + JSON.stringify(panes.slice(-4)))
if (panes.filter(l => /pane=pane-[0-9][0-9]* /.test(l)).length < 2)
  fail('service_pane scroll logs missing: ' + JSON.stringify(panes))
NODE
grep -q '^pointer axis_source source=1 name=finger$' "$M7_DIR/axis.out" || {
  echo "test: M7-T1 finger axis_source callback log missing" >&2
  grep '^pointer ' "$M7_DIR/axis.out" | head -10 >&2 || true
  exit 1
}
grep -q '^pointer axis_discrete axis=0 name=vertical discrete=2 clamped=2$' "$M7_DIR/axis.out" || {
  echo "test: M7-T1 axis_discrete callback log missing" >&2
  exit 1
}
grep -q '^pointer axis_value120 axis=0 name=vertical value120=60 ' "$M7_DIR/axis.out" || {
  echo "test: M7-T1 axis_value120 callback log missing" >&2
  exit 1
}
grep -q '^pointer axis_stop time=0 axis=0 name=vertical$' "$M7_DIR/axis.out" || {
  echo "test: M7-T1 axis_stop callback log missing" >&2
  exit 1
}
check_ppm_ink "$M7_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$M7_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$M7_DIR/m7.ppm" 800 400 100
if cmp -s "$M7_STEPS/step-04.ppm" "$M7_STEPS/step-05.ppm"; then
  echo "test: M7-T1 vertical axis scroll did not change rendered frame" >&2
  exit 1
fi
if grep -Fq "$M7_TOKEN_VALUE" "$M7_DIR"/*.out "$M7_DIR"/*.err \
   "$M7_DIR"/svc.* "$M7_WORK"/* 2>/dev/null; then
  echo "test: M7-T1 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T1 context died after host axis run" >&2
  exit 1
}
cat >"$M7_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7_SOCK" --token-file "$M7_TOKEN" --role command \
  --session ses_m7t1_quit <"$M7_DIR/quit.jsonl" \
  >"$M7_DIR/quit.out" 2>"$M7_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T1 service quit exit want 0 got $rc" >&2
  cat "$M7_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7_SOCK" ] && [ ! -e "$M7_TOKEN" ] || {
  echo "test: M7-T1 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T1 touchpad/high-res axis accumulation/coalescing/horizontal safety under Weston"

