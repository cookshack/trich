#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Top process tree mode (owner request): `t` / processes-scoped `top toggle
# tree` toggles parent-before-child ordering with additive row depth and host
# command indentation; sibling sorting/filter ancestors work through the
# service and tree toggles reset table scroll to head. Covers command-list/
# describe-key/A-x discoverability, script/key/rawkey paths, PPM frame changes,
# and no secret/token leaks.
TT_DIR="$TMP/top-tree"
TT_RUNTIME="$TT_DIR/runtime"
TT_WORK="$TT_DIR/work"
TT_SOCK="$TT_RUNTIME/context.sock"
TT_TOKEN="$TT_RUNTIME/token"
TT_HOSTTOKEN="$TT_RUNTIME/host-token"
TT_STEPS="$TT_DIR/steps"
TT_PROFILE="$TT_DIR/profile.json"
mkdir -p "$TT_RUNTIME" "$TT_WORK" "$TT_STEPS"
chmod 700 "$TT_RUNTIME"
printf 'note\n' >"$TT_WORK/note.txt"
cat >"$TT_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PEOF

"$GO_WRAPPER" --service socket --runtime-dir "$TT_RUNTIME" \
  --work "$TT_WORK" --context-id ctx-host-top-tree --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$ROOT/logic-go/fixtures/procfs/basic" \
  --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TT_DIR/svc.out" 2>"$TT_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TT_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top tree service exited early" >&2
    cat "$TT_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TT_SOCK" ] || {
  echo "test: top tree context socket missing" >&2
  cat "$TT_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TT_HOSTTOKEN" ] || {
  echo "test: top tree host-token missing" >&2
  cat "$TT_DIR/svc.err" >&2 || true
  exit 1
}
TT_TOKEN_VALUE=$(cat "$TT_TOKEN")
TT_HOSTTOKEN_VALUE=$(cat "$TT_HOSTTOKEN")

run_tt_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$TT_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TT_SOCK" --token-file "$TT_TOKEN" \
    --host-token-file "$TT_HOSTTOKEN" --role edit --work "$TT_WORK" \
    --profile-config "$TT_PROFILE" --exit-after-ready --windowed-view \
    --width 1000 --height 440 --script "$script" \
    --ppm-step-dir "$TT_STEPS/$name" --ppm "$TT_DIR/$name.ppm" "$@" \
    >"$TT_DIR/$name.out" 2>"$TT_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top tree host $name exited $rc" >&2
    cat "$TT_DIR/$name.out" "$TT_DIR/$name.err" >&2 || true
    tail -30 "$TT_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TT_DIR/$name.err" || {
    echo "test: top tree host $name missing ready stage" >&2
    cat "$TT_DIR/$name.err" >&2 || true
    exit 1
  }
}

cat >"$TT_DIR/main.txt" <<'XEOF'
command list
command run top
key t
key t
top-toggle-tree on
top-toggle-tree off
command run top toggle tree
command run top toggle tree
describe-key open
describe-key key t
describe-key close
command open top toggle
key Escape
key A-x
text top toggle tree
key Escape
top-sort pid desc
key t
top-filter worker
top-clear-filter
key t
XEOF
run_tt_host main "$TT_DIR/main.txt"

cat >"$TT_DIR/rawkey.txt" <<'XEOF'
command run top
rawkey 20 down
rawkey 20 up
rawkey 20 down
rawkey 20 up
XEOF
run_tt_host rawkey "$TT_DIR/rawkey.txt"

cat >"$TT_DIR/nonproc.txt" <<'XEOF'
open-file note.txt 1 1
key t
XEOF
run_tt_host nonproc "$TT_DIR/nonproc.txt"

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

TT_DIR="$TT_DIR" TT_TOKEN_VALUE="$TT_TOKEN_VALUE" \
TT_HOSTTOKEN_VALUE="$TT_HOSTTOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TT_DIR
function fail(m) { console.error('test: top tree ' + m); process.exit(1) }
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
      JSON.stringify(step.logs.filter(l => /process|describe|execute|tree|error|warn/.test(l)).slice(-10)))
}
function none(step, re, m) {
  if (step.logs.some(l => re.test(l)))
    fail(m + ' unexpected ' + re + ' in ' +
      JSON.stringify(step.logs.filter(l => /process|tree/.test(l)).slice(-10)))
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
  l.includes('name="top toggle tree"'))
check(listLine, 'top toggle tree missing from command list')
check(/key="t" /.test(listLine), 'top toggle tree not bound to t: ' + listLine)
check(/modes=processes/.test(listLine) && !/modes=global/.test(listLine),
  'top toggle tree must be processes-scoped: ' + listLine)

let st = stepEnv(main, 'command=key t', 0, 'key t on')
has(st.step, /host_processes action=toggle-tree source=key ok=1 response_ok=1/, 'key t toggle action')
has(st.step, /host_processes_layout action=toggle-tree source=key ok=1 .*show_tree=1/, 'key t layout on')
check(viewField(st.step, 'show_tree') === '1', 'key t service show_tree=1: ' + viewLog(st.step))
const firstTreeIdx = st.idx
st = stepEnv(main, 'command=key t', st.idx + 1, 'key t off')
has(st.step, /host_processes_layout action=toggle-tree source=key ok=1 .*show_tree=0/, 'key t layout off')
check(viewField(st.step, 'show_tree') === '0', 'key t service show_tree=0')

let scriptOn = stepEnv(main, 'command=top-toggle-tree on', st.idx + 1, 'script tree on')
has(scriptOn.step, /host_processes action=toggle-tree source=script ok=1 response_ok=1/, 'script tree on action')
has(scriptOn.step, /host_processes_layout action=toggle-tree source=script ok=1 .*show_tree=1/, 'script tree on layout')
let scriptOff = stepEnv(main, 'command=top-toggle-tree off', scriptOn.idx + 1, 'script tree off')
has(scriptOff.step, /host_processes_layout action=toggle-tree source=script ok=1 .*show_tree=0/, 'script tree off layout')

let cmdOn = stepEnv(main, 'command=command run top toggle tree', scriptOff.idx + 1, 'command tree on')
has(cmdOn.step, /host_processes action=toggle-tree source=(command|direct) ok=1 response_ok=1/, 'command tree on action')
has(cmdOn.step, /host_processes_layout action=toggle-tree source=(command|direct) ok=1 .*show_tree=1/, 'command tree on layout')
let cmdOff = stepEnv(main, 'command=command run top toggle tree', cmdOn.idx + 1, 'command tree off')
has(cmdOff.step, /host_processes_layout action=toggle-tree source=(command|direct) ok=1 .*show_tree=0/, 'command tree off layout')

const dk = stepEnv(main, 'command=describe-key key t', cmdOff.idx + 1, 'describe-key t')
has(dk.step, /^info describe_key key="t" command="top toggle tree" desc="Toggle process tree hierarchy" context="service" mode=processes found=1$/, 'describe-key t')
const overlay = stepEnv(main, 'command=command open top toggle', dk.idx + 1, 'open toggle overlay')
has(overlay.step, /execute_overlay .*top toggle tree/, 'execute overlay top toggle tree')
const ax = stepEnv(main, 'command=key A-x', overlay.idx + 1, 'A-x open')
const axText = stepEnv(main, 'command=text top toggle tree', ax.idx + 1, 'A-x text')
check(main.lines.some(l => l.startsWith('info execute_overlay ') &&
  l.includes('top toggle tree')), 'A-x overlay missing top toggle tree')

const sortDesc = stepEnv(main, 'command=top-sort pid desc', axText.idx + 1, 'sort pid desc')
const treeSorted = stepEnv(main, 'command=key t', sortDesc.idx + 1, 'tree on after sort')
has(treeSorted.step, /host_processes_layout action=toggle-tree source=key ok=1 .*show_tree=1/, 'tree on after sort layout')
const filter = stepEnv(main, 'command=top-filter', treeSorted.idx + 1, 'tree filter worker')
check(viewField(filter.step, 'filtered_count') === '2', 'tree filter should keep ancestor+match: ' + viewLog(filter.step))
check(viewField(filter.step, 'show_tree') === '1', 'tree filter lost show_tree')
const clear = stepEnv(main, 'command=top-clear-filter', filter.idx + 1, 'tree clear filter')
check(viewField(clear.step, 'filtered_count') === '3', 'tree clear-filter row count: ' + viewLog(clear.step))
const treeOff = stepEnv(main, 'command=key t', clear.idx + 1, 'tree off final')
has(treeOff.step, /host_processes_layout action=toggle-tree source=key ok=1 .*show_tree=0/, 'tree off final layout')

// PPM evidence: tree on changes frame from flat sorted frame; rawkey path works.
function differ(a, b) { return !Fs.readFileSync(a).equals(Fs.readFileSync(b)) }
function mainFile(i) {
  return Path.join(dir, 'steps', 'main', 'step-' + String(i + 1).padStart(2, '0') + '.ppm')
}
const openIdx = findStep(main, 'command=command run top', 0)
check(openIdx >= 0 && firstTreeIdx > openIdx, 'open/tree steps missing')
check(differ(mainFile(openIdx), mainFile(firstTreeIdx)), 'tree toggle did not change frame')

const raw = readSteps('rawkey')
let rv = stepEnv(raw, 'command=rawkey 20 down', 0, 'rawkey t down')
has(rv.step, /^key source=wayland .*token=t /, 'rawkey t token')
has(rv.step, /host_processes action=toggle-tree source=key ok=1 response_ok=1/, 'rawkey t action')
has(rv.step, /host_processes_layout action=toggle-tree source=key ok=1 .*show_tree=1/, 'rawkey t layout')
rv = stepEnv(raw, 'command=rawkey 20 up', rv.idx + 1)
rv = stepEnv(raw, 'command=rawkey 20 down', rv.idx + 1, 'rawkey t second')
has(rv.step, /host_processes_layout action=toggle-tree source=key ok=1 .*show_tree=0/, 'rawkey t second layout')

// Surface scoping: editable key t must not trigger top tree action.
const nonproc = readSteps('nonproc')
check(!nonproc.lines.some(l => /host_processes action=toggle-tree|host_processes_layout action=toggle-tree/.test(l)),
  'editable surface leaked top tree action')
check(!nonproc.lines.some(l => /window_request .*op=processes/.test(l)),
  'editable surface sent processes request')

const sentinels = [ 'TRICH_SECRET_SHOULD_NOT_BE_READ', 'ENV-DECOY',
  'cmdline-decoy', '--password=TRICH', 'proc-1000' ]
const token = process.env.TT_TOKEN_VALUE
const hostToken = process.env.TT_HOSTTOKEN_VALUE
for (const name of [ 'main.out', 'main.err', 'rawkey.out', 'rawkey.err',
                     'nonproc.out', 'nonproc.err', 'svc.out', 'svc.err' ]) {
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
console.log('  top process tree t/command/script/rawkey/filter/PPM/scoping PASS')
NODE

echo "test: PASS top tree mode under Weston"
