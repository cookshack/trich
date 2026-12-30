#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 207. Bred parity `m` (`code main tab`) in focused Code buffers: on a
# subagent/subsession lane return to the root main Code session; on Main focus
# a child lane, preferring a running lane, then the last opened lane, then the
# last child. No-lane is a structured no-op; command registry exposes
# `code main tab` on `m`.
C207_DIR="$TMP/code207"
C207_RT="$C207_DIR/runtime"
C207_WORK="$C207_DIR/work"
C207_SOCK="$C207_RT/context.sock"
C207_TOKEN="$C207_RT/token"
C207_FIXTURE="$C207_DIR/lanes.events.jsonl"
C207_STEPS="$C207_DIR/steps"
mkdir -p "$C207_RT" "$C207_WORK" "$C207_STEPS"
chmod 700 "$C207_RT"
printf 'package parser\n' >"$C207_WORK/parser.go"
cat >"$C207_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main code","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_r","name":"subagent","input":{"description":"running task","agent":"explore","prompt":"Run tests"},"metadata":{"sessionID":"ses_call_r"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_call_r","parentID":"ses_main","title":"running task","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_call_r"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_d","name":"subagent","input":{"description":"done task","agent":"explore","prompt":"Done work"},"metadata":{"sessionID":"ses_call_d"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_call_d","parentID":"ses_main","title":"done task","agent":"explore"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_call_d"}}
{"type":"session.created","data":{"sessionID":"ses_adopt_d","parentID":"ses_main","title":"adopted task","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_adopt_d"}}
{"type":"session.created","data":{"sessionID":"ses_main2","title":"Second code","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main2"}}
{"type":"session.created","data":{"sessionID":"ses_other_a","parentID":"ses_main2","title":"other a","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_other_a"}}
{"type":"session.created","data":{"sessionID":"ses_other_b","parentID":"ses_main2","title":"other b","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_other_b"}}
{"type":"session.created","data":{"sessionID":"ses_solo","title":"Solo code","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_solo"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C207_RT" --work "$C207_WORK" \
  --context-id ctx-host-code207 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C207_FIXTURE" \
  >"$C207_DIR/svc.out" 2>"$C207_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C207_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 207 service exited early" >&2
    cat "$C207_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C207_SOCK" ] || {
  echo "test: 207 service socket missing" >&2
  cat "$C207_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$C207_DIR/script.txt" <<'EOF'
assist on
focus ses_solo
key m
focus ses_main
key m
key m
focus ses_call_d
key m
key m
focus ses_main2
key m
key m
command run code main tab
focus ses_solo
command run code main tab
focus ses_call_r
assist scroll bottom
assist geometry
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C207_SOCK" --token-file "$C207_TOKEN" --role edit \
  --exit-after-ready --script "$C207_DIR/script.txt" \
  --ppm "$C207_DIR/code207.ppm" --ppm-step-dir "$C207_STEPS" \
  --width 800 --height 400 --no-syntax \
  >"$C207_DIR/out" 2>"$C207_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 207 host exited $rc" >&2
  cat "$C207_DIR/out" "$C207_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C207_DIR/err" || {
  echo "test: 207 host missing ready stage" >&2
  cat "$C207_DIR/err" >&2 || true
  exit 1
}
node - "$C207_DIR/out" "$C207_DIR/code207.ppm" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const ppmFile = process.argv[3]
function fail(m) { console.error('test: 207 ' + m); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing: ' + JSON.stringify(lines.filter(l => /host_code_main_tab|window_request .*op=focus|host_command_run/.test(l))))
}
// No-child main is a structured no-op with no focus mutation.
one(/^info host_code_main_tab action=to-lane session=ses_solo target= result=no_lane ok=0 no_mutation=1$/, 'solo no-lane log')
// Main `m` prefers the running child lane.
one(/^info host_code_main_tab action=to-lane session=ses_main target=ses_call_r result=switched ok=1 no_mutation=0$/, 'main to running lane log')
one(/^info window_request .* op=focus .*fields="session":"ses_call_r"$/, 'main to running lane focus')
one(/^info service_focus action=code-main-tab session=ses_call_r .*ok=1/, 'main to running lane service focus')
one(/^info host_code_main_tab action=to-main session=ses_call_r target=ses_main result=switched ok=1 no_mutation=0$/, 'lane to main log')
one(/^info window_request .* op=focus .*fields="session":"ses_main"$/, 'lane to main focus')
one(/^info service_layout .* active_title="Code: Main code"/, 'main view visible after m')
// A done lane also returns to Main; Main still prefers the running lane.
one(/^info host_code_main_tab action=to-main session=ses_call_d target=ses_main result=switched ok=1 no_mutation=0$/, 'done lane to main log')
one(/^info host_code_main_tab action=to-lane session=ses_main target=ses_call_r result=switched ok=1 no_mutation=0$/, 'main still prefers running lane')
// With no running lane, Main falls back to the last child lane.
one(/^info host_code_main_tab action=to-lane session=ses_main2 target=ses_other_b result=switched ok=1 no_mutation=0$/, 'main to last done child')
one(/^info host_code_main_tab action=to-main session=ses_other_b target=ses_main2 result=switched ok=1 no_mutation=0$/, 'done child to main')
one(/^info service_layout .* active_title="Code: Second code"/, 'second main visible after m')
// Command registry path works on the same key.
one(/^info host_code_main_tab action=to-lane session=ses_main2 target=ses_other_b result=switched ok=1 no_mutation=0$/, 'command code main tab to lane')
one(/^info host_code_main_tab action=to-lane session=ses_solo target= result=no_lane ok=0 no_mutation=1$/, 'command code main tab solo no-lane')
if (lines.some(l => /^info service_focus .*session=ses_solo .*ok=0/.test(l)))
  fail('solo no-lane sent failed focus')
// No focus request or service focus is emitted by the no-lane solo action.
const soloFocus = lines.filter(l => /^info window_request .* op=focus .*fields="session":"ses_solo"$/.test(l))
if (soloFocus.length !== 0)
  fail('solo m mutated focus: ' + JSON.stringify(soloFocus))
if (lines.some(l => /^info service_focus action=code-main-tab session=ses_solo /.test(l)))
  fail('solo m called service focus')
// Assist active lane row: emphasis only, no "> " row prefix. Compare the
// active row's first two glyph cells against an inactive row starting with the
// same "@<agent>" text (different emphasis colour, same glyph occupancy).
const geomSummary = lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).pop()
if (!geomSummary) fail('missing assist geometry snapshot')
const geom = lines.filter(l => l.startsWith('info host_assist_geometry ')).slice(-Number((geomSummary.match(/ n_lines=(\d+)/) || [])[1] || 0)).map(l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')])))
const active = geom.find(g => g.current === '1' && g.action === 'session' && g.visible === '1')
const inactive = geom.find(g => g.section === active?.section && g.current === '0' && g.action === 'session' && g.visible === '1')
if (!active || !inactive) fail('missing active/inactive subagent row geometry')
const vp = lines.filter(l => l.startsWith('info viewport ')).pop() || ''
const cell = Number((vp.match(/ cell=([0-9.]+)/) || [])[1] || 0)
if (!(cell > 0)) fail('missing viewport cell width')
const ppm = fs.readFileSync(ppmFile)
let pp = 0, pt = []
while (pt.length < 4) { while (ppm[pp] <= 32) pp++; let s = pp; while (ppm[pp] > 32) pp++; pt.push(ppm.toString('ascii', s, pp)) }
pp++
const W = Number(pt[1]), H = Number(pt[2]), D = ppm.subarray(pp)
function pixel(x, y) { const i = (y * W + x) * 3; return [D[i], D[i+1], D[i+2]] }
const same = (a, b) => a[0] === b[0] && a[1] === b[1] && a[2] === b[2]
function rowCheck(g, startCell, cells) {
  const xbase = Number(g.text_x), y0 = Number(g.sy) + Number(g.text_dy), h = Number(g.h)
  const bg = pixel(xbase - 1, y0)
  const x0 = xbase + Math.floor(startCell * cell)
  const n = Math.floor(cells * cell)
  let mask = '', colors = new Map(), nonBg = 0
  for (let y = y0; y < y0 + h && y < H; y++) {
    for (let x = x0; x < x0 + n && x < W; x++) {
      const p = pixel(x, y), ink = !same(p, bg)
      mask += ink ? '#' : '.'
      if (ink) { nonBg++; const k = p.join(','); colors.set(k, (colors.get(k) || 0) + 1) }
    }
  }
  const top = [...colors.entries()].sort((a, b) => b[1] - a[1])[0]?.[0] || ''
  return { mask, top, nonBg }
}
const ra = rowCheck(active, 0, 2), ri = rowCheck(inactive, 0, 2)
if (ra.mask !== ri.mask)
  fail('active subagent row has an unexpected row prefix (glyph mask differs): ' + JSON.stringify(ra.mask) + ' vs ' + JSON.stringify(ri.mask))
if (ra.top === ri.top)
  fail('active subagent name lost emphasis colour: ' + ra.top)
if (ra.top !== '38,139,210')
  fail('active subagent name should use focused-pane blue (pane_focus_border): ' + ra.top)
const raRest = rowCheck(active, 10, 6), riRest = rowCheck(inactive, 10, 6)
if (raRest.top !== riRest.top)
  fail('active subagent description should stay text colour like Bred: ' + raRest.top + ' vs ' + riRest.top)
console.log('  Code m main-tab/lane switching + active sub name emphasis assertions PASS')
NODE
check_ppm_ink "$C207_DIR/code207.ppm" 800 400 50
if cmp -s "$C207_STEPS/step-01.ppm" "$C207_STEPS/step-04.ppm"; then
  echo "test: 207 Code main/lane PPM did not change" >&2
  exit 1
fi

# Live stale-seq regression: while the host is blocked reading the script
# fifo, a live agent update (as a streaming subagent produces) bumps service
# seq. The next `m` on the focused subagent lane must still return to Main
# rather than becoming a stale-base_seq conflict no-op that stays in the lane.
C207_RACE="$C207_DIR/race"
mkdir -p "$C207_RACE"
cat >"$C207_RACE/bump.jsonl" <<'JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"focus","session":"ses_call_r"}}
JSON
mkfifo "$C207_RACE/live.fifo"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C207_SOCK" --token-file "$C207_TOKEN" --role edit \
  --exit-after-ready --script "$C207_RACE/live.fifo" \
  --ppm "$C207_RACE/should-not-be-used.ppm" --ppm-step-dir "$C207_RACE/steps" \
  --width 800 --height 400 --no-syntax \
  >"$C207_RACE/out" 2>"$C207_RACE/err" &
C207_HPID=$!
HLIVE_PID=$C207_HPID
exec 3<>"$C207_RACE/live.fifo"
wait_c207_race_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$C207_RACE/out" 2>/dev/null; do
    if ! kill -0 "$C207_HPID" 2>/dev/null; then
      echo "test: 207 race host exited before step $want" >&2
      cat "$C207_RACE/out" "$C207_RACE/err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 300 ]; then
      echo "test: 207 race host timed out waiting for step $want" >&2
      cat "$C207_RACE/out" "$C207_RACE/err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}
printf 'focus ses_main\n' >&3
wait_c207_race_step 1
printf 'key m\n' >&3
wait_c207_race_step 2
node "$AGENT_CLI" --socket "$C207_SOCK" --token-file "$C207_TOKEN" --role edit \
  --source agent --actor code207-race --session ses_code207_race \
  <"$C207_RACE/bump.jsonl" >"$C207_RACE/bump.out" 2>"$C207_RACE/bump.err"
grep -q '"ok":true' "$C207_RACE/bump.out" || {
  echo "test: 207 race seq-bump agent focus update failed" >&2
  cat "$C207_RACE/bump.out" "$C207_RACE/bump.err" >&2 || true
  exit 1
}
printf 'key m\n' >&3
wait_c207_race_step 3
exec 3>&-
set +e
wait "$C207_HPID"
rc=$?
set -e
C207_HPID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: 207 race host exited $rc" >&2
  cat "$C207_RACE/out" "$C207_RACE/err" >&2 || true
  exit 1
fi
grep -q '^info host_code_main_tab action=to-lane session=ses_main target=ses_call_r result=switched ok=1 no_mutation=0$' \
  "$C207_RACE/out" || {
  echo "test: 207 race m did not enter running lane" >&2
  grep -E 'host_code_main_tab|service_focus|op=focus' "$C207_RACE/out" >&2 || true
  exit 1
}
grep -q '^info host_code_main_tab action=to-main session=ses_call_r target=ses_main result=switched ok=1 no_mutation=0$' \
  "$C207_RACE/out" || {
  echo "test: 207 race m did not return lane -> main after seq bump" >&2
  grep -E 'host_code_main_tab|service_focus|op=focus|service_response' "$C207_RACE/out" >&2 || true
  exit 1
}
grep -q '^info service_focus action=code-main-tab session=ses_main .*ok=1 .*no_mutation=0 source=window actor=window$' \
  "$C207_RACE/out" || {
  echo "test: 207 race lane -> main focus failed after seq bump" >&2
  grep -E 'host_code_main_tab|service_focus|op=focus|service_response' "$C207_RACE/out" >&2 || true
  exit 1
}
grep -q '^info service_layout .*focus=view-1 .*active_title="Code: Main code"' \
  "$C207_RACE/out" || {
  echo "test: 207 race lane -> main did not show Main view" >&2
  grep -E 'service_layout|host_code_main_tab' "$C207_RACE/out" >&2 || true
  exit 1
}
if grep -q 'code=conflict\|"code":"conflict"' "$C207_RACE/out"; then
  echo "test: 207 race m hit stale-seq conflict" >&2
  grep -E 'conflict|host_code_main_tab|service_focus' "$C207_RACE/out" >&2 || true
  exit 1
fi
echo "test: 207 Code m lane -> main survives live seq bump PASS"

echo "test: PASS 207 Code m toggles main/lane with running/recent/fallback precedence"

# Live stale-seq regression for Assist session-row clicks: while the host is
# blocked on the script fifo, a live agent focus update bumps service seq.
# Clicking a Subagents row in the Code Assist sidebar must still switch to that
# lane (not fail with a stale base_seq conflict no-op like `m` before its
# unsequenced focus exemption).
C207_AR="$C207_DIR/assist-race"
mkdir -p "$C207_AR"
cat >"$C207_AR/bump.jsonl" <<'JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"focus","session":"ses_main"}}
JSON
mkfifo "$C207_AR/live.fifo"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C207_SOCK" --token-file "$C207_TOKEN" --role edit \
  --exit-after-ready --script "$C207_AR/live.fifo" \
  --ppm "$C207_AR/should-not-be-used.ppm" --ppm-step-dir "$C207_AR/steps" \
  --width 800 --height 400 --no-syntax \
  >"$C207_AR/out" 2>"$C207_AR/err" &
C207_APID=$!
HLIVE_PID=$C207_APID
exec 3<>"$C207_AR/live.fifo"
wait_c207_assist_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$C207_AR/out" 2>/dev/null; do
    if ! kill -0 "$C207_APID" 2>/dev/null; then
      echo "test: 207 assist race host exited before step $want" >&2
      cat "$C207_AR/out" "$C207_AR/err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 300 ]; then
      echo "test: 207 assist race host timed out waiting for step $want" >&2
      cat "$C207_AR/out" "$C207_AR/err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}
printf 'assist on\nfocus ses_main\nassist sections\nassist geometry\n' >&3
wait_c207_assist_step 1
wait_c207_assist_step 2
wait_c207_assist_step 3
wait_c207_assist_step 4
node - "$C207_AR/out" "$C207_AR/click.txt" <<'NODE'
const fs = require('fs')
const [ out, clickFile ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 207 assist race setup ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const geom = lines.filter(l => l.startsWith('info host_assist ')).map(fields)
  .filter(g => g.visible === '1').pop()
if (!geom) fail('missing visible host_assist geometry')
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const sub = secs.filter(s => s.key === 'subagents').pop()
if (!sub || Number(sub.first_row_line) < 0)
  fail('missing subagents first_row_line: ' + JSON.stringify(sub))
const summary = fields(lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).pop() || '')
const rows = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
const line = Number(sub.first_row_line)
const row = rows.find(r => Number(r.line) === line)
if (!row) fail('missing subagents row geometry for line ' + line)
const scale = Number(geom.scale) || 1
const y0 = Number(geom.y0)
const x0 = Number(geom.x0)
const x1 = Number(geom.x1)
const scrollTop = Number(summary.scroll_top) || 0
const originRow = scrollTop > 0 ? rows.find(r => Number(r.line) === scrollTop) : null
const originY = y0 - (originRow ? Number(originRow.y) : 0)
const cx = ((x0 + x1) / 2) / scale
const cy = (originY + Number(row.y) + Number(row.h) / 2) / scale
if (!(x1 > x0 && Number(row.h) > 0)) fail('bad assist click geometry')
fs.writeFileSync(clickFile, `click-at ${cx.toFixed(3)} ${cy.toFixed(3)}\n`)
console.log('  assist race click target line=' + line + ' cx=' + cx.toFixed(3) + ' cy=' + cy.toFixed(3))
NODE
node "$AGENT_CLI" --socket "$C207_SOCK" --token-file "$C207_TOKEN" --role edit \
  --source agent --actor code207-assist-race --session ses_code207_assist_race \
  <"$C207_AR/bump.jsonl" >"$C207_AR/bump.out" 2>"$C207_AR/bump.err"
grep -q '"ok":true' "$C207_AR/bump.out" || {
  echo "test: 207 assist race seq-bump agent focus update failed" >&2
  cat "$C207_AR/bump.out" "$C207_AR/bump.err" >&2 || true
  exit 1
}
cat "$C207_AR/click.txt" >&3
printf 'assist sections\n' >&3
wait_c207_assist_step 5
wait_c207_assist_step 6
exec 3>&-
set +e
wait "$C207_APID"
rc=$?
set -e
C207_APID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: 207 assist race host exited $rc" >&2
  cat "$C207_AR/out" "$C207_AR/err" >&2 || true
  exit 1
fi
grep -q '^info host_assist_action action=activate source=pointer kind=session section=subagents row=0 .*target="ses_call_r" result=switched ok=1 no_mutation=0$' \
  "$C207_AR/out" || {
  echo "test: 207 assist sub row click did not switch after seq bump" >&2
  grep -E 'host_assist|service_focus|op=focus|conflict' "$C207_AR/out" >&2 || true
  exit 1
}
grep -q '^info service_focus action=assist session=ses_call_r .*ok=1 .*no_mutation=0 source=window actor=window$' \
  "$C207_AR/out" || {
  echo "test: 207 assist sub row focus failed after seq bump" >&2
  grep -E 'host_assist|service_focus|op=focus|conflict' "$C207_AR/out" >&2 || true
  exit 1
}
grep -q '^info service_layout .*focus=view-2 .*active_title="Task: running task' "$C207_AR/out" || {
  echo "test: 207 assist sub row click did not show the running lane" >&2
  grep -E 'service_layout|host_assist' "$C207_AR/out" >&2 || true
  exit 1
}
node - "$C207_AR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const sub = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
  .filter(s => s.key === 'subagents').pop()
if (!sub || sub.current !== '0') {
  console.error('test: 207 assist sub row current marker missing: ' + JSON.stringify(sub))
  process.exit(1)
}
if (lines.some(l => /code=conflict|"code":"conflict"/.test(l))) {
  console.error('test: 207 assist sub row click hit stale-seq conflict')
  process.exit(1)
}
NODE
echo "test: 207 Assist sub row click survives live seq bump PASS"
