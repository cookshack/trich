#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 201. `code` is per-directory (Electron Bred parity): from a Dir/editable
# buffer in dir A it focuses the existing Code buffer whose workspace is A, or
# opens the container mount checklist prompt (Bred fresh-Code parity) then
# creates with work=A; dir B gets its own Code buffer and
# returning to A focuses A again. Other prompts/new-code behavior unchanged.
CPD_DIR="$TMP/code-per-dir"
CPD_RUNTIME="$CPD_DIR/runtime"
CPD_WORK="$CPD_DIR/work"
CPD_A="$CPD_WORK/alpha"
CPD_B="$CPD_WORK/beta"
CPD_SOCK="$CPD_RUNTIME/context.sock"
CPD_TOKEN="$CPD_RUNTIME/token"
CPD_STEPS="$CPD_DIR/steps"
CPD_FIXTURE="$CPD_DIR/empty.events.jsonl"
mkdir -p "$CPD_RUNTIME" "$CPD_A" "$CPD_B" "$CPD_STEPS"
chmod 700 "$CPD_RUNTIME"
printf 'alpha file\n' >"$CPD_A/a.txt"
printf 'beta file\n' >"$CPD_B/b.txt"
printf '{"type":"server.connected","data":{}}\n' >"$CPD_FIXTURE"

"$GO_WRAPPER" --service socket --runtime-dir "$CPD_RUNTIME" \
  --work "$CPD_WORK" --context-id ctx-host-code-per-dir --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CPD_FIXTURE" \
  >"$CPD_DIR/svc.out" 2>"$CPD_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CPD_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: code-per-dir service exited early" >&2
    cat "$CPD_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CPD_SOCK" ] || {
  echo "test: code-per-dir service socket missing" >&2
  cat "$CPD_DIR/svc.err" >&2 || true
  exit 1
}
CPD_TOKEN_VALUE=$(cat "$CPD_TOKEN")

cat >"$CPD_DIR/script.txt" <<EOF
open-dir $CPD_A
command run code
key Enter
open-dir $CPD_B
command run code
key Enter
open-dir $CPD_A
command run code
open-dir $CPD_B
command run code
open-dir $CPD_A
dir up
command run code
key Enter
current-dir
open-dir $CPD_A
dir up
key N
key Enter
current-dir
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$CPD_SOCK" --token-file "$CPD_TOKEN" --role edit \
  --work "$CPD_WORK" --exit-after-ready --script "$CPD_DIR/script.txt" \
  --ppm-step-dir "$CPD_STEPS" --ppm "$CPD_DIR/run.ppm" \
  --width 800 --height 400 >"$CPD_DIR/run.out" 2>"$CPD_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: code-per-dir host exited $rc" >&2
  cat "$CPD_DIR/run.out" "$CPD_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CPD_DIR/run.err" || {
  echo "test: code-per-dir host missing ready stage" >&2
  cat "$CPD_DIR/run.out" "$CPD_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$CPD_DIR/run.out"; then
  echo "test: code-per-dir script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CPD_DIR/run.out" >&2 || true
  exit 1
fi
CPD_DIR="$CPD_DIR" CPD_A_REAL=$(cd "$CPD_A" && pwd -P) \
  CPD_B_REAL=$(cd "$CPD_B" && pwd -P) \
  CPD_WORK_REAL=$(cd "$CPD_WORK" && pwd -P) node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CPD_DIR
const a = process.env.CPD_A_REAL
const b = process.env.CPD_B_REAL
const work = process.env.CPD_WORK_REAL
const lines = fs.readFileSync(path.join(dir, 'run.out'), 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], cmds: [], says: [], prompts: [], cdir: [] }
function fail(msg) { console.error('test: code-per-dir ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_command kind=')) pending.cmds.push(line)
  else if (line.startsWith('info host_say ')) pending.says.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_current_dir ')) pending.cdir.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], cmds: [], says: [], prompts: [], cdir: [] }
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function activeView(n) {
  const m = step(n).line.match(/focus=(view-[0-9]+)/)
  if (!m) fail('step ' + n + ' missing focus view: ' + step(n).line)
  return m[1]
}
function openPrompt(n, work) {
  if (!step(n).reqs.some(l => /op=code-mounts /.test(l) &&
      l.includes('"work":"."')))
    fail('step ' + n + ' fresh code did not fetch mounts: ' + JSON.stringify(step(n).reqs))
  if (!step(n).prompts.some(l => /^info host_prompt active=1 kind=code-new .*event=open$/.test(l)))
    fail('step ' + n + ' fresh code did not open code-new prompt: ' + JSON.stringify(step(n).prompts))
  if (!step(n).cmds.some(l => /command="code" .*ok=1 result=ok /.test(l)))
    fail('step ' + n + ' code command not ok')
}
function createWork(n, work) {
  const re = /^info window_request .*op=code-session .*fields="action":"create","agent":"planner"$/
  if (!step(n).reqs.some(l => re.test(l)))
    fail('step ' + n + ' code create request mismatch: ' + JSON.stringify(step(n).reqs))
  return activeView(n)
}
function focusView(n, view) {
  if (!step(n).reqs.some(l => l.includes('op=focus ') &&
      l.includes('"view":"' + view + '"')))
    fail('step ' + n + ' did not focus ' + view + ': ' + JSON.stringify(step(n).reqs))
  if (step(n).reqs.some(l => /op=code-session /.test(l)))
    fail('step ' + n + ' focus unexpectedly created a Code session')
  if (step(n).prompts.some(l => /kind=code-new /.test(l)))
    fail('step ' + n + ' focus unexpectedly opened new-session prompt')
  if (!step(n).says.some(l => /text="Switched to Code buffer"$/.test(l)))
    fail('step ' + n + ' focus say missing')
}
openPrompt(2, a)
const viewA = createWork(3, a)
openPrompt(5, b)
const viewB = createWork(6, b)
if (viewA === viewB) fail('dir A and dir B shared one Code view: ' + viewA)
focusView(8, viewA)
focusView(10, viewB)
// Navigating a Dir view up must update its current_dir cache so a fresh Code
// session inherits the navigated directory (not the original alpha dir).
openPrompt(13, work)
const viewWork = createWork(14, work)
if (viewWork === viewA || viewWork === viewB)
  fail('navigated work dir reused alpha/beta Code view: ' + viewWork)
if (!step(15).cdir.some(l => l.includes('current_dir="' + work + '"')))
  fail('navigated Dir new Code current_dir missing ' + work + ': ' + JSON.stringify(step(15).cdir))
if (step(15).cdir.some(l => l.includes('current_dir="' + a + '"')))
  fail('navigated Dir new Code inherited stale alpha dir: ' + JSON.stringify(step(15).cdir))
// Dir N opens the new-code prompt bound to the navigated listing directory,
// and confirming creates an additional session in that directory.
if (!step(18).reqs.some(l => /op=code-mounts /.test(l) &&
    l.includes('"work":"' + work + '"')))
  fail('Dir N did not fetch mounts for navigated dir ' + work + ': ' + JSON.stringify(step(18).reqs))
if (!step(18).prompts.some(l => /^info host_prompt active=1 kind=code-new .*event=open$/.test(l)))
  fail('Dir N did not open code-new prompt: ' + JSON.stringify(step(18).prompts))
if (step(18).reqs.some(l => /op=code-session /.test(l)))
  fail('Dir N sent create before confirm')
const viewWorkDirN = createWork(19, work)
if (viewWorkDirN === viewWork)
  fail('Dir N reused existing work-dir Code view: ' + viewWorkDirN)
if (!step(20).cdir.some(l => l.includes('current_dir="' + work + '"')))
  fail('Dir N new Code current_dir missing ' + work + ': ' + JSON.stringify(step(20).cdir))
if (step(20).cdir.some(l => l.includes('current_dir="' + a + '"')))
  fail('Dir N new Code inherited stale alpha dir: ' + JSON.stringify(step(20).cdir))
console.log('  per-dir Code create/focus assertions PASS')
NODE
echo "test: PASS code command per-directory Code buffers"
