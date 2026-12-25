#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T10 host pane close/max keys + Electron split orientation/terms + Dir
# sort time/toggle under headless Weston.
# Covers C-x 0 pane close (active collapse, focus valid), C-x 1 pane max,
# C-x 2 horizontal split (stacked top/bottom pane rects) and C-x 3 vertical
# split (side-by-side frame rects), last-pane close rejection/no-op
# (structured last_pane, no seq bump), script pane split explicit orientation
# unchanged + pane close [pane] + pane max pass-through, command registry
# split/frame split/pane close/pane max consistency, focused Dir s t sort time
# (value time + toggle:true) and repeated s n/s s/s t direction toggles,
# PPM/token checks.
M7T10_DIR="$TMP/m7t10"
M7T10_RUNTIME="$M7T10_DIR/runtime"
M7T10_WORK="$M7T10_DIR/work"
M7T10_SOCK="$M7T10_RUNTIME/context.sock"
M7T10_TOKEN="$M7T10_RUNTIME/token"
M7T10_STEPS="$M7T10_DIR/steps"
M7T10_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M7T10_RUNTIME" "$M7T10_WORK/sub" "$M7T10_STEPS"
chmod 700 "$M7T10_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7T10_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M7T10_WORK/notes.txt"
printf 'package sub\n' >"$M7T10_WORK/sub/util.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M7T10_RUNTIME" \
  --work "$M7T10_WORK" --context-id ctx-host-m7t10 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T10_FIXTURE" \
  >"$M7T10_DIR/svc.out" 2>"$M7T10_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T10_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T10 socket service exited early" >&2
    cat "$M7T10_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T10_SOCK" ] || {
  echo "test: M7-T10 context socket did not appear" >&2
  cat "$M7T10_DIR/svc.err" >&2 || true
  exit 1
}
M7T10_TOKEN_VALUE=$(cat "$M7T10_TOKEN")
cat >"$M7T10_DIR/script.txt" <<'EOF'
open-file parser.go 1 1
key C-x 2
key C-x 1
key C-x 3
key C-x 0
key C-x 0
pane split vertical parser.go
pane max
pane split horizontal parser.go
pane close
pane split vertical parser.go
pane close
open-dir .
focus view-0
key s t
key s t
key s n
key s n
key s s
key s s
command run split
command run pane max
command run frame split
command run pane close
command run split frame
command run pane max
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$M7T10_SOCK" --token-file "$M7T10_TOKEN" --role edit \
  --exit-after-ready --script "$M7T10_DIR/script.txt" \
  --ppm-step-dir "$M7T10_STEPS" --ppm "$M7T10_DIR/m7t10.ppm" \
  --width 800 --height 400 >"$M7T10_DIR/run.out" 2>"$M7T10_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T10 host exited $rc" >&2
  cat "$M7T10_DIR/run.out" "$M7T10_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T10_DIR/run.err" || {
  echo "test: M7-T10 host missing ready stage" >&2
  cat "$M7T10_DIR/run.err" >&2 || true
  exit 1
}
M7T10_DIR="$M7T10_DIR" M7T10_WORK="$M7T10_WORK" \
M7T10_TOKEN_VALUE="$M7T10_TOKEN_VALUE" node - "$M7T10_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const work = process.env.M7T10_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const steps = []
let pending = blank()
function blank() {
  return {
    reqs: [], pans: [], listings: [], responses: [], commands: [], misc: []
  }
}
function fail(msg) { console.error('test: M7-T10 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_pane ')) pending.pans.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_status ')) pending.misc.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[ n ])
    fail('missing script step ' + n)
  return steps[ n ]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]*)'))
  return m ? m[ 1 ] : ''
}
function numField(line, key) {
  const v = field(line, key)
  if (!/^-?\d+$/.test(v))
    fail('missing numeric ' + key + ' in ' + line)
  return Number(v)
}
function seqOf(n) {
  return numField(step(n).line, 'seq')
}
function panesAt(n) {
  const seq = seqOf(n)
  const byId = new Map()
  for (const l of step(n).pans) {
    if (numField(l, 'seq') !== seq)
      continue
    const id = field(l, 'pane')
    // A response snapshot and the matching update event can both log the same
    // seq/pane; keep one pane per id for this layout.
    if (!byId.has(id))
      byId.set(id, {
        id,
        x: numField(l, 'x'),
        y: numField(l, 'y'),
        cols: numField(l, 'cols'),
        rows: numField(l, 'rows'),
        active: field(l, 'active'),
        raw: l
      })
  }
  const ps = [ ...byId.values() ]
  if (!ps.length) fail('step ' + n + ' has no service_pane logs for seq ' + seq)
  return ps
}
function listing(n) {
  const ls = step(n).listings
  if (!ls.length) fail('step ' + n + ' has no service_listing line')
  const l = ls[ ls.length - 1 ]
  return {
    sort: (l.match(/ sort=([^ ]*) filter=/) || [])[ 1 ],
    entries: Number((l.match(/ entries=(\d+)/) || [])[ 1 ]),
    raw: l
  }
}
function horizontalRects(n) {
  const ps = panesAt(n)
  if (ps.length !== 2)
    fail('step ' + n + ' expected 2 panes got ' + ps.length + ': ' + JSON.stringify(ps))
  ps.sort((a, b) => a.y - b.y)
  const [ a, b ] = ps
  if (a.x !== b.x || a.cols !== b.cols)
    fail('step ' + n + ' horizontal split not stacked columns: ' + JSON.stringify(ps))
  if (!(a.y >= 0 && b.y === a.y + a.rows && b.y > 0 && b.rows > 0))
    fail('step ' + n + ' horizontal split rects not top/bottom: ' + JSON.stringify(ps))
  if (!/ panes=2 /.test(step(n).line))
    fail('step ' + n + ' panes=2 missing')
  return ps
}
function verticalRects(n) {
  const ps = panesAt(n)
  if (ps.length !== 2)
    fail('step ' + n + ' expected 2 panes got ' + ps.length + ': ' + JSON.stringify(ps))
  ps.sort((a, b) => a.x - b.x)
  const [ a, b ] = ps
  if (a.y !== b.y || a.rows !== b.rows)
    fail('step ' + n + ' vertical split not side-by-side rows: ' + JSON.stringify(ps))
  if (!(a.x === 0 && b.x === a.cols && b.x > 0 && b.cols > 0))
    fail('step ' + n + ' vertical split rects not left/right: ' + JSON.stringify(ps))
  return ps
}
function onePane(n, label) {
  const ps = panesAt(n)
  if (ps.length !== 1)
    fail('step ' + n + ' expected 1 pane after ' + label + ' got ' + ps.length + ': ' + JSON.stringify(ps))
  if (ps[ 0 ].active !== '1')
    fail('step ' + n + ' remaining pane not active after ' + label + ': ' + ps[ 0 ].raw)
  if (!/ panes=1 /.test(step(n).line))
    fail('step ' + n + ' panes=1 missing after ' + label)
  return ps[ 0 ]
}

for (let n = 1; n <= 26; n++) {
  const line = step(n).line
  if (n === 6) {
    if (!/response_ok=0 .*response_code=last_pane /.test(line))
      fail('step 6 last-pane close not rejected with last_pane: ' + line)
  } else if (!/response_ok=1 /.test(line)) {
    fail('step ' + n + ' unexpected response_ok: ' + line)
  }
}
if (step(1).line.indexOf('active_kind=editable') < 0)
  fail('open parser.go failed: ' + step(1).line)

// C-x 2 horizontal pane split (top/bottom); C-x 1 max leaves one pane.
one(step(2).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'C-x 2 horizontal split request')
horizontalRects(2)
one(step(3).reqs, /op=pane .*"action":"max"/, 'C-x 1 max request')
onePane(3, 'C-x 1')

// C-x 3 vertical frame split (left/right); C-x 0 close collapses/focus.
one(step(4).reqs, /op=pane .*"action":"split","orientation":"vertical"/, 'C-x 3 vertical split request')
verticalRects(4)
const seqSplit3 = seqOf(4)
const pane3 = onePane(3, 'C-x 1')
one(step(5).reqs, /op=pane .*"action":"close"/, 'C-x 0 close request')
const pane5 = onePane(5, 'C-x 0')
if (pane5.id !== pane3.id)
  fail('C-x 0 close did not collapse to sibling ' + pane3.id + ': ' + pane5.raw)
if (seqOf(5) <= seqSplit3)
  fail('C-x 0 close did not advance seq')
if (step(5).line.indexOf('active_title="parser.go"') < 0)
  fail('C-x 0 close lost editable focus: ' + step(5).line)

// Last-pane close rejection: structured last_pane, no mutation/seq bump.
one(step(6).reqs, /op=pane .*"action":"close"/, 'last-pane close request')
one(step(6).responses, /^info service_response .*ok=0 .*code=last_pane /, 'last-pane structured error')
if (seqOf(6) !== seqOf(5))
  fail('last-pane close changed seq ' + seqOf(5) + ' -> ' + seqOf(6))
if (!new RegExp('active_pane=' + pane5.id + ' panes=1 ').test(step(6).line))
  fail('last-pane close mutated layout/focus: ' + step(6).line)
const pane6Pans = step(6).pans.filter(l => numField(l, 'seq') === seqOf(6))
if (pane6Pans.length !== 0)
  fail('last-pane close published a layout update: ' + JSON.stringify(pane6Pans))

// Script pane split explicit orientation unchanged; pane close [pane] and max.
one(step(7).reqs, /op=pane .*"action":"split","orientation":"vertical","view":"view-\d+"/, 'script pane split vertical explicit')
verticalRects(7)
one(step(8).reqs, /op=pane .*"action":"max"/, 'script pane max request')
onePane(8, 'script pane max')
one(step(9).reqs, /op=pane .*"action":"split","orientation":"horizontal","view":"view-\d+"/, 'script pane split horizontal explicit')
horizontalRects(9)
one(step(10).reqs, /op=pane .*"action":"close"/, 'script pane close active pane')
const pane10 = onePane(10, 'script pane close active')
const pane8 = onePane(8, 'script pane max')
if (pane10.id !== pane8.id)
  fail('pane close left wrong pane: ' + pane10.raw)
one(step(11).reqs, /op=pane .*"action":"split","orientation":"vertical","view":"view-\d+"/, 'script pane split before active close')
verticalRects(11)
one(step(12).reqs, /op=pane .*"action":"close"( |$)/, 'script pane close active')
none(step(12).reqs, /"pane":/, 'script pane close active no pane field')
const pane12 = onePane(12, 'script pane close active')
if (pane12.id !== pane8.id)
  fail('active pane close did not collapse to sibling ' + pane8.id + ': ' + pane12.raw)

// Focused Dir s t time sort with toggle:true and repeated s n/s s/s t toggles.
one([ step(14).line ], new RegExp('active_kind=listing active_title="Dir ' + wesc + '"'), 'focus Dir root')
if (listing(14).sort !== 'time-desc')
  fail('initial Dir sort want time-desc got ' + listing(14).sort)
one(step(15).reqs, /op=dir .*"action":"sort","value":"time","view":"view-\d+","toggle":true/, 'key s t time sort toggle request')
if (listing(15).sort !== 'time-asc')
  fail('key s t want time-asc got ' + listing(15).sort)
one(step(16).reqs, /op=dir .*"action":"sort","value":"time","view":"view-\d+","toggle":true/, 'key s t repeated request')
if (listing(16).sort !== 'time-desc')
  fail('key s t repeated want time-desc got ' + listing(16).sort)
one(step(17).reqs, /op=dir .*"action":"sort","value":"name","view":"view-\d+"/, 'key s n new field request')
none(step(17).reqs, /"toggle":true/, 'key s n new field no toggle')
if (listing(17).sort !== 'name-asc')
  fail('key s n want name-asc got ' + listing(17).sort)
one(step(18).reqs, /op=dir .*"action":"sort","value":"name","view":"view-\d+","toggle":true/, 'key s n repeated toggle request')
if (listing(18).sort !== 'name-desc')
  fail('key s n repeated want name-desc got ' + listing(18).sort)
one(step(19).reqs, /op=dir .*"action":"sort","value":"size","view":"view-\d+"/, 'key s s new field request')
none(step(19).reqs, /"toggle":true/, 'key s s new field no toggle')
if (listing(19).sort !== 'size-asc')
  fail('key s s want size-asc got ' + listing(19).sort)
one(step(20).reqs, /op=dir .*"action":"sort","value":"size","view":"view-\d+","toggle":true/, 'key s s repeated toggle request')
if (listing(20).sort !== 'size-desc')
  fail('key s s repeated want size-desc got ' + listing(20).sort)

// Command registry split/frame split/pane close/pane max consistency.
one(step(21).reqs, /op=pane .*"action":"split","orientation":"horizontal"/, 'command split horizontal request')
one(step(21).commands, /host_command kind=execute command="split" source=direct context=service ok=1/, 'command split log')
horizontalRects(21)
one(step(22).reqs, /op=pane .*"action":"max"/, 'command pane max request')
one(step(22).commands, /host_command kind=execute command="pane max" source=direct context=service ok=1/, 'command pane max log')
onePane(22, 'command pane max')
one(step(23).reqs, /op=pane .*"action":"split","orientation":"vertical"/, 'command frame split vertical request')
one(step(23).commands, /host_command kind=execute command="frame split" source=direct context=service ok=1/, 'command frame split log')
verticalRects(23)
one(step(24).reqs, /op=pane .*"action":"close"/, 'command pane close request')
one(step(24).commands, /host_command kind=execute command="pane close" source=direct context=service ok=1/, 'command pane close log')
onePane(24, 'command pane close')
one(step(25).reqs, /op=pane .*"action":"split","orientation":"vertical"/, 'command split frame vertical request')
one(step(25).commands, /host_command kind=execute command="split frame" source=direct context=service ok=1/, 'command split frame log')
verticalRects(25)
one(step(26).reqs, /op=pane .*"action":"max"/, 'command pane max after split frame')
onePane(26, 'command pane max final')

// Only the expected last-pane rejection may be an ok=0 service response.
const badResponses = steps.slice(1).flatMap((st, i) => st.responses
  .filter(l => / ok=0 /.test(l))
  .map(l => 'step ' + (i + 1) + ': ' + l))
if (badResponses.length !== 1 || !/^step 6: /.test(badResponses[ 0 ]))
  fail('unexpected failed service responses: ' + JSON.stringify(badResponses))

// Token must not appear in logs/output/workspace.
const tok = process.env.M7T10_TOKEN_VALUE
if (tok) {
  for (const f of fs.readdirSync(process.env.M7T10_DIR)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (fs.readFileSync(process.env.M7T10_DIR + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
console.log('  m7t10 pane keys/rects/script/command/Dir sort assertions PASS')
NODE
check_ppm_ink "$M7T10_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$M7T10_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$M7T10_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$M7T10_STEPS/step-21.ppm" 800 400 100
check_ppm_ink "$M7T10_STEPS/step-23.ppm" 800 400 100
check_ppm_ink "$M7T10_DIR/m7t10.ppm" 800 400 100
if cmp -s "$M7T10_STEPS/step-01.ppm" "$M7T10_STEPS/step-02.ppm"; then
  echo "test: M7-T10 C-x 2 split PPM did not change" >&2
  exit 1
fi
if cmp -s "$M7T10_STEPS/step-02.ppm" "$M7T10_STEPS/step-04.ppm"; then
  echo "test: M7-T10 horizontal vs vertical split PPM did not change" >&2
  exit 1
fi
if cmp -s "$M7T10_STEPS/step-04.ppm" "$M7T10_STEPS/step-05.ppm"; then
  echo "test: M7-T10 C-x 0 close PPM did not change" >&2
  exit 1
fi
# Dir sort/filter state is intentionally log-only now (clean visible status),
# so sort changes are verified through service_listing logs above rather than
# through a status-text PPM diff.
if grep -Fq "$M7T10_TOKEN_VALUE" "$M7T10_DIR"/*.out "$M7T10_DIR"/*.err \
   "$M7T10_DIR"/svc.* "$M7T10_WORK"/*.txt "$M7T10_WORK"/parser.go \
   "$M7T10_WORK"/sub/util.go 2>/dev/null; then
  echo "test: M7-T10 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T10 context died after host detach" >&2
  exit 1
}
cat >"$M7T10_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T10_SOCK" --token-file "$M7T10_TOKEN" --role command \
  --session ses_m7t10_quit <"$M7T10_DIR/quit.jsonl" \
  >"$M7T10_DIR/quit.out" 2>"$M7T10_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T10 service quit exit want 0 got $rc" >&2
  cat "$M7T10_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T10_SOCK" ] && [ ! -e "$M7T10_TOKEN" ] || {
  echo "test: M7-T10 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T10 host pane C-x 0/1/2/3 keys + script/command + Dir sort time/toggle/PPM/token under Weston"

