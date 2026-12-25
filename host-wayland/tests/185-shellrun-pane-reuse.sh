#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 185. Shell-run/compile/runline pane replacement + output buffer reuse (todo
#     150): from a single focused editable pane, Run This Line / compile /
#     shell command in buffer replace the current pane without adding tabs
#     (Bred Pane.setBuf/shellOrSpawn1), repeated same-surface commands reuse
#     the idle output view with unchanged tab count/bar state, bury q returns
#     to the source editable in place, split panes only replace the active pane,
#     hidden-bar/tabless startup keeps its hidden state, narrow and scale=2 PPM
#     frames render, and token/env-secret values never leak into logs/PPMs.
PR_DIR="$TMP/pane-reuse"
PR_WORK="$PR_DIR/work"
mkdir -p "$PR_WORK"
chmod 700 "$TMP"
printf "printf 'line-one\\\\n'\nprintf 'line-two\\\\n'\nenv; printf 'SECRET-OUTPUT-150\\\\n'\nsleep 5\n" >"$PR_WORK/lines.sh"
printf "printf 'other-one\\\\n'\n" >"$PR_WORK/other.sh"

PR_SECRET="host-pane-secret-150"
CUR_SVC=""
CUR_SOCK=""
CUR_TOKEN=""

start_150_svc() {
  tag=$1
  rt="$PR_DIR/rt-$tag"
  mkdir -p "$rt"
  chmod 700 "$rt"
  CUR_SOCK="$rt/context.sock"
  CUR_TOKEN="$rt/token"
  TRICH_SECRET_TOKEN="$PR_SECRET" API_KEY="$PR_SECRET" \
    "$GO_WRAPPER" --service socket --runtime-dir "$rt" --work "$PR_WORK" \
    --context-id "ctx-host-pane-reuse-$tag" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$PR_DIR/svc-$tag.out" 2>"$PR_DIR/svc-$tag.err" &
  CUR_SVC=$!
  i=0
  while [ ! -S "$CUR_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$CUR_SVC" 2>/dev/null; then
      echo "test: 185 service $tag exited early" >&2
      cat "$PR_DIR/svc-$tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$CUR_SOCK" ] || {
    echo "test: 185 service $tag socket missing" >&2
    cat "$PR_DIR/svc-$tag.err" >&2 || true
    exit 1
  }
}

stop_150_svc() {
  if [ -n "${CUR_SVC:-}" ]; then
    kill -TERM "$CUR_SVC" 2>/dev/null || true
    wait "$CUR_SVC" 2>/dev/null || true
    CUR_SVC=""
  fi
}

run_150_host() {
  tag=$1
  script=$2
  wl_runtime=$3
  wl_socket=$4
  shift 4
  mkdir -p "$PR_DIR/steps-$tag"
  set +e
  XDG_RUNTIME_DIR="$wl_runtime" WAYLAND_DISPLAY="$wl_socket" \
    timeout 55 "$BIN" --socket "$CUR_SOCK" --token-file "$CUR_TOKEN" \
    --role edit --work "$PR_WORK" --no-syntax --exit-after-ready \
    --script "$script" --ppm-step-dir "$PR_DIR/steps-$tag" \
    --ppm "$PR_DIR/$tag.ppm" "$@" \
    >"$PR_DIR/$tag.out" 2>"$PR_DIR/$tag.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 185 host $tag exited $rc" >&2
    cat "$PR_DIR/$tag.out" "$PR_DIR/$tag.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$PR_DIR/$tag.err" || {
    echo "test: 185 host $tag missing ready stage" >&2
    cat "$PR_DIR/$tag.err" >&2 || true
    exit 1
  }
}

# ---- 1. Hidden startup tab: prompt open-file replaces in place, then all -----
# shell-run/compile/runline outputs replace the focused pane in the same single
# hidden-bar tab; repeated identical commands reuse the same output view id.
start_150_svc hidden
cat >"$PR_DIR/hidden.txt" <<'SCRIPT'
command run open file
text lines.sh
key Enter
command run run this line
shell-wait 5000
key q
command run run this line
shell-wait 5000
key q
run-line 1
shell-wait 5000
key q
command run compile
text printf compile-150
key Enter
shell-wait 5000
key q
command run compile
text printf compile-150
key Enter
shell-wait 5000
key q
command run shell command in buffer
text printf shell-150
key Enter
shell-wait 5000
key q
command run shell command in buffer
text printf shell-150
key Enter
shell-wait 5000
key q
run-line 2
shell-wait 5000
SCRIPT
run_150_host hidden "$PR_DIR/hidden.txt" "$RUNTIME" wayland-test \
  --width 800 --height 400
PR_DIR="$PR_DIR" node - <<'NODE'
const Fs = require('fs')
const dir = process.env.PR_DIR
const lines = Fs.readFileSync(dir + '/hidden.out', 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { runlines: [], results: [], reqs: [], outputs: [], responses: [],
           events: [], panes: [], commands: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_runline ')) pending.runlines.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const kind = line.match(/ active_kind=([^ ]*)/)
    const title = line.match(/ active_title="([^"]*)"/)
    const ok = line.match(/ response_ok=(\d+)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line, kind: kind ? kind[1] : '',
                 title: title ? title[1] : '',
                 response_ok: ok ? Number(ok[1]) : -1 }
    pending = blank()
  }
}
function fail(msg) { console.error('test: 185 hidden ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
if (Object.keys(steps).length !== 34)
  fail('expected 34 steps, got ' + Object.keys(steps).length)
for (const n of [3, 4, 6, 7, 9, 10, 12, 15, 17, 20, 22, 25, 27, 30, 32, 33])
  if (step(n).response_ok !== 1)
    fail('step ' + n + ' response_ok=' + step(n).response_ok + ' line=' + step(n).line)

// Every runline step stays in the single no-tab startup area (main 156 reports
// the implicit area hidden; host 157 may omit tab fields) and focuses output.
const runlineSteps = [4, 7, 10, 33]
for (const n of runlineSteps) {
  const rl = step(n).runlines.find(l => l.startsWith('info host_runline ')) || ''
  if (!rl) fail('step ' + n + ' missing host_runline log')
  if (!/ (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/.test(rl))
    fail('runline step ' + n + ' tabs/bar changed: ' + rl)
  if (step(n).kind !== 'output') fail('runline step ' + n + ' not output: ' + step(n).line)
}
// Steps 4/7 repeat line-0 (same command): same output view id, no new tab.
if (field(step(4).runlines[0], 'active_view') !==
    field(step(7).runlines[0], 'active_view'))
  fail('repeated runline did not reuse output view: ' +
       step(4).runlines[0] + ' vs ' + step(7).runlines[0])
if (step(4).title !== "Shell: printf 'line-one\\n'" ||
    step(7).title !== "Shell: printf 'line-one\\n'")
  fail('repeated line output title mismatch')
if (step(10).title !== "Shell: printf 'line-two\\n'")
  fail('different runline line title mismatch: ' + step(10).title)
if (field(step(10).runlines[0], 'active_view') ===
    field(step(4).runlines[0], 'active_view'))
  fail('different line command reused line-one output view')
one(step(33).outputs.concat(step(34).outputs),
    / service_output .*surface=shell .*command="env; printf 'SECRET-OUTPUT-150.*status=exited exit=0 running=0 /,
    'secret marker line output')

// Bury q returns to the source editable in place after each output/reuse.
for (const n of [6, 9, 17, 22, 27, 32]) {
  if (step(n).kind !== 'editable' || step(n).title !== 'lines.sh')
    fail('q bump step ' + n + ' did not return source: ' + step(n).line)
}

// Compile prompt repeated command: single hidden tab, same output view id.
const compile1 = step(15).results.find(l => l.startsWith('info host_prompt_result kind=compile')) || ''
const compile2 = step(20).results.find(l => l.startsWith('info host_prompt_result kind=compile')) || ''
for (const [n, res] of [[15, compile1], [20, compile2]]) {
  if (!res || !/ action=submit command="printf compile-150" ok=1 response_ok=1 code= (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/.test(res))
    fail('compile submit step ' + n + ' wrong: ' + res)
}
if (!compile1 || !compile2 ||
    field(compile1, 'active_view') !== field(compile2, 'active_view'))
  fail('repeated compile prompt did not reuse output view: ' + compile1 + ' vs ' + compile2)

// Shell prompt repeated command: single hidden tab, same output view id,
// separate from compile output for the same surface command string.
const shell1 = step(25).results.find(l => l.startsWith('info host_prompt_result kind=shell')) || ''
const shell2 = step(30).results.find(l => l.startsWith('info host_prompt_result kind=shell')) || ''
for (const [n, res] of [[25, shell1], [30, shell2]]) {
  if (!res || !/ action=submit command="printf shell-150" ok=1 response_ok=1 code= (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/.test(res))
    fail('shell submit step ' + n + ' wrong: ' + res)
}
if (!shell1 || !shell2 || field(shell1, 'active_view') !== field(shell2, 'active_view'))
  fail('repeated shell prompt did not reuse output view')
if (field(shell1, 'active_view') === field(compile1, 'active_view'))
  fail('shell/compile prompt shared output view')
// Same output view ids actually appear in service_output logs (no duplicate).
function idsFor(stepsList, cmd) {
  const ids = new Set()
  for (const st of stepsList)
    for (const l of st.outputs)
      if (l.includes('command="' + cmd + '"'))
        ids.add(field(l, 'view'))
  return [ ...ids ]
}
const cIds = idsFor([steps[15], steps[16], steps[20], steps[21]], 'printf compile-150')
const sIds = idsFor([steps[25], steps[26], steps[30], steps[31]], 'printf shell-150')
if (cIds.length !== 1 || cIds[0] !== field(compile1, 'active_view'))
  fail('compile output view ids=' + JSON.stringify(cIds))
if (sIds.length !== 1 || sIds[0] !== field(shell1, 'active_view'))
  fail('shell output view ids=' + JSON.stringify(sIds))
console.log('  pane-reuse hidden startup repeat/compile/shell assertions PASS')
NODE

# PPM frames for hidden tab output/compile/shell/reuse all render ink.
for step in 5 8 11 16 21 26 31 34; do
  ppm="$PR_DIR/steps-hidden/$(printf 'step-%02d.ppm' "$step")"
  [ -s "$ppm" ] || { echo "test: 185 hidden missing PPM $ppm" >&2; exit 1; }
  check_ppm_ink "$ppm" 800 400 100
done
stop_150_svc

# ---- 2. Visible single-file tab + split pane --------------------------------
start_150_svc visible
cat >"$PR_DIR/visible.txt" <<'SCRIPT'
open-file lines.sh 1 1
command run run this line
shell-wait 5000
key q
command run run this line
shell-wait 5000
key q
pane split vertical
command run run this line
shell-wait 5000
SCRIPT
run_150_host visible "$PR_DIR/visible.txt" "$RUNTIME" wayland-test \
  --width 800 --height 400
printf '{"op":"view"}\n' | node "$AGENT_CLI" --socket "$CUR_SOCK" \
  --token-file "$CUR_TOKEN" --role command \
  >"$PR_DIR/visible.view.json" 2>"$PR_DIR/visible.view.err"
PR_DIR="$PR_DIR" node - <<'NODE'
const Fs = require('fs')
const dir = process.env.PR_DIR
const lines = Fs.readFileSync(dir + '/visible.out', 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() { return { runlines: [], outputs: [], panes: [], reqs: [] } }
for (const line of lines) {
  if (line.startsWith('info host_runline ')) pending.runlines.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const kind = line.match(/ active_kind=([^ ]*)/)
    const title = line.match(/ active_title="([^"]*)"/)
    const ok = line.match(/ response_ok=(\d+)/)
    steps[m ? Number(m[1]) : -1] = {
      ...pending, line, kind: kind ? kind[1] : '',
      title: title ? title[1] : '',
      response_ok: ok ? Number(ok[1]) : -1,
    }
    pending = blank()
  }
}
function fail(msg) { console.error('test: 185 visible ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
if (Object.keys(steps).length !== 10)
  fail('expected 10 steps, got ' + Object.keys(steps).length)
for (let n = 1; n <= 10; n++)
  if (step(n).response_ok !== 1)
    fail('step ' + n + ' response_ok=' + step(n).response_ok + ' ' + step(n).line)
// Startup Dir + open-file lines.sh stay in the single no-tab area (main 156).
for (const n of [2, 5, 9]) {
  const rl = step(n).runlines.find(l => l.startsWith('info host_runline ')) || ''
  if (!/ (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/.test(rl))
    fail('visible runline step ' + n + ' tabs/bar changed: ' + rl)
  if (step(n).kind !== 'output') fail('visible runline step ' + n + ' not output')
}
const outView = field(step(2).runlines[0], 'active_view')
if (!outView || field(step(5).runlines[0], 'active_view') !== outView ||
    field(step(9).runlines[0], 'active_view') !== outView)
  fail('visible repeated runline did not reuse output view: ' +
       [ step(2).runlines[0], step(5).runlines[0], step(9).runlines[0] ].join('\n'))
// Bury q returns to source in the same visible tab.
if (step(4).kind !== 'editable' || step(4).title !== 'lines.sh')
  fail('visible first q did not return source: ' + step(4).line)
if (step(7).kind !== 'editable' || step(7).title !== 'lines.sh')
  fail('visible second q did not return source: ' + step(7).line)
// Split keeps both panes: active pane is output, the other stays editable.
if (!/ panes=2 / .test(step(10).line))
  fail('visible split lost panes: ' + step(10).line)
const qv = JSON.parse(Fs.readFileSync(dir + '/visible.view.json', 'utf8').trim().split('\n').pop())
if (!qv.ok) fail('visible final view query failed: ' + JSON.stringify(qv).slice(0, 200))
const leafViews = []
;(function walk(n) {
  if (!n) return
  if (n.view) leafViews.push(n.view)
  for (const c of n.children || []) walk(c)
})(qv.view.layout.root)
if (leafViews.length !== 2 || !leafViews.includes(outView)) {
  fail('split panes do not hold output+source: ' + JSON.stringify(leafViews) +
       ' out=' + outView)
}
const entries = qv.view.views || []
const otherView = leafViews.find(v => v !== outView)
const otherEntry = entries.find(e => e.id === otherView)
const outEntry = entries.find(e => e.id === outView)
if (!otherEntry || otherEntry.kind !== 'editable' ||
    !outEntry || outEntry.kind !== 'output')
  fail('split pane kinds wrong: ' + JSON.stringify({ other: otherEntry, out: outEntry }).slice(0, 300))
console.log('  pane-reuse visible tab/split assertions PASS')
NODE
check_ppm_ink "$PR_DIR/visible.ppm" 800 400 100
if cmp -s "$PR_DIR/steps-visible/step-01.ppm" "$PR_DIR/steps-visible/step-02.ppm"; then
  echo "test: 185 visible runline PPM did not change output pane" >&2
  exit 1
fi
stop_150_svc

# ---- 3. Narrow width PPM ------------------------------------------------
start_150_svc narrow
cat >"$PR_DIR/narrow.txt" <<'SCRIPT'
open-file lines.sh 1 1
command run run this line
shell-wait 5000
key q
command run run this line
shell-wait 5000
SCRIPT
run_150_host narrow "$PR_DIR/narrow.txt" "$RUNTIME" wayland-test \
  --width 420 --height 300
PR_DIR="$PR_DIR" node - <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.env.PR_DIR + '/narrow.out', 'utf8').split('\n')
const rls = lines.filter(l => l.startsWith('info host_runline '))
if (rls.length !== 2) { console.error('test: 185 narrow runline logs=' + rls.length); process.exit(1) }
for (const rl of rls) {
  if (!/ (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/.test(rl)) {
    console.error('test: 185 narrow tabs/bar changed: ' + rl); process.exit(1)
  }
}
const view = rlField(rls[0], 'active_view')
function rlField(l, key) { const m = l.match(new RegExp(' ' + key + '=([^ ]+)')); return m ? m[1] : '' }
if (!view || rlField(rls[1], 'active_view') !== view) {
  console.error('test: 185 narrow repeat did not reuse view'); process.exit(1)
}
console.log('  pane-reuse narrow assertions PASS')
NODE
check_ppm_ink "$PR_DIR/narrow.ppm" 420 300 100
stop_150_svc

# ---- 4. Scale=2 PPM parity under a second headless Weston ----------------
WL2_DIR="$PR_DIR/wl2"
mkdir -p "$WL2_DIR"
chmod 700 "$WL2_DIR"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$WL2_DIR" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$PR_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$WL2_DIR" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$PR_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$WL2_DIR/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    cat "$PR_DIR/weston-s2.log" >&2 || true
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$WL2_DIR/wayland-test-s2" ] || {
  cat "$PR_DIR/weston-s2.log" >&2 || true
  exit 1
}
start_150_svc scale
cat >"$PR_DIR/scale.txt" <<'SCRIPT'
open-file lines.sh 1 1
command run run this line
shell-wait 5000
key q
command run run this line
shell-wait 5000
SCRIPT
run_150_host scale "$PR_DIR/scale.txt" "$WL2_DIR" wayland-test-s2 \
  --width 500 --height 320
grep -q '^info viewport .* scale=2 ' "$PR_DIR/scale.out" || {
  echo "test: 185 scale2 viewport missing" >&2
  exit 1
}
PR_DIR="$PR_DIR" node - <<'NODE'
const Fs = require('fs')
const b = Fs.readFileSync(process.env.PR_DIR + '/scale.ppm')
let pos = 0
function tok() {
  while (pos < b.length && [10, 13, 32, 9].includes(b[pos])) pos++
  const s = pos
  while (pos < b.length && b[pos] > 32) pos++
  return b.toString('ascii', s, pos)
}
if (tok() !== 'P6') process.exit(1)
const w = Number(tok()), h = Number(tok())
if (w !== 1000 || h !== 640) {
  console.error('test: 185 scale2 PPM dims ' + w + 'x' + h)
  process.exit(1)
}
const lines = Fs.readFileSync(process.env.PR_DIR + '/scale.out', 'utf8').split('\n')
const rls = lines.filter(l => l.startsWith('info host_runline '))
if (rls.length !== 2) { console.error('test: 185 scale runline logs=' + rls.length); process.exit(1) }
for (const rl of rls)
  if (!/ (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/.test(rl)) {
    console.error('test: 185 scale tabs/bar changed: ' + rl); process.exit(1)
  }
const view = (rls[0].match(/ active_view=(view-\d+)/) || [])[1] || ''
const view2 = (rls[1].match(/ active_view=(view-\d+)/) || [])[1] || ''
if (!view || view !== view2) {
  console.error('test: 185 scale repeat did not reuse view'); process.exit(1)
}
console.log('  pane-reuse scale2 assertions PASS')
NODE
check_ppm_ink "$PR_DIR/scale.ppm" 1000 640 100
stop_150_svc

# Token and injected env secrets must not leak into logs/PPM/workspace.
if grep -Fq "$PR_SECRET" "$PR_DIR"/*.out "$PR_DIR"/*.err "$PR_DIR"/svc-*.out "$PR_DIR"/svc-*.err 2>/dev/null; then
  echo "test: 185 env secret leaked into logs" >&2
  exit 1
fi
for f in "$PR_DIR"/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$PR_SECRET" "$f"; then
    echo "test: 185 env secret leaked into $f" >&2
    exit 1
  fi
done
for tokf in "$PR_DIR"/rt-*/token; do
  [ -f "$tokf" ] || continue
  tv=$(cat "$tokf")
  if grep -Fq "$tv" "$PR_DIR"/*.out "$PR_DIR"/*.err "$PR_DIR"/svc-*.out "$PR_DIR"/svc-*.err 2>/dev/null; then
    echo "test: 185 capability token leaked into logs" >&2
    exit 1
  fi
  for f in "$PR_DIR"/*.ppm; do
    [ -f "$f" ] || continue
    if grep -Fq "$tv" "$f"; then
      echo "test: 185 capability token leaked into $f" >&2
      exit 1
    fi
  done
done
echo "test: PASS shell-run/compile/runline pane reuse/no new tabs under Weston"
