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
echo "test: PASS 207 Code m toggles main/lane with running/recent/fallback precedence"
