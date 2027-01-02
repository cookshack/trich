#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Top/bottom of pane (A-, / A-.): service editable legacy/windowed, Dir
# visible-row selection (focused test 182 covers Dir deeply), core standalone,
# command table/A-x/describe-key/profile/script hooks, real xkb
# Alt+comma/period tokens, scroll-preserving/clamped multi-page/empty/short/
# wide files, Code/read-only safe no-ops, PPM/log evidence, token non-leak.
PE_DIR="$TMP/pane-edges"
PE_WORK="$PE_DIR/work"
PE_CFG="$PE_DIR/profile-config.json"
mkdir -p "$PE_WORK"
chmod 700 "$PE_DIR"
node - "$PE_WORK" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const work = process.argv[2]
const long = Array.from({ length: 80 }, (_, i) => 'line ' + String(i).padStart(2, '0')).join('\n')
Fs.writeFileSync(Path.join(work, 'long.txt'), long)
Fs.writeFileSync(Path.join(work, 'core.txt'), long)
Fs.writeFileSync(Path.join(work, 'empty.txt'), '')
Fs.writeFileSync(Path.join(work, 'short.txt'), 'alpha\nbeta\ngamma')
Fs.writeFileSync(Path.join(work, 'single.txt'), 'solo')
Fs.writeFileSync(Path.join(work, 'emptyline.txt'), 'a\n')
const wide = Array.from({ length: 30 }, (_, i) => '中😀 line ' + String(i).padStart(2, '0')).join('\n')
Fs.writeFileSync(Path.join(work, 'wide.txt'), wide)
NODE
cat >"$PE_CFG" <<'EOF'
{"schema":"trich-init/v1","profile":"PaneEdges","options":{},"commands":[],"bindings":[{"key":"C-c t","command":"top of pane"},{"key":"C-c b","command":"bottom of pane"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$PE_CFG"

LONG_SIZE=$(node -e "const fs=require('fs');process.stdout.write(String(fs.statSync(process.argv[1]).size))" "$PE_WORK/long.txt")

run_mode() {
  pe_mode=$1
  pe_host_extra=$2
  DIR="$PE_DIR/$pe_mode"
  PE_RT="$DIR/runtime"
  PE_SOCK="$PE_RT/context.sock"
  PE_TOKEN="$PE_RT/token"
  PE_STEPS="$DIR/steps"
  mkdir -p "$PE_RT" "$PE_STEPS"
  chmod 700 "$PE_RT"

  "$GO_WRAPPER" --service socket \
    --runtime-dir "$PE_RT" --work "$PE_WORK" \
    --context-id "ctx-host-pane-$pe_mode" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
    >"$DIR/svc.out" 2>"$DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$PE_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: pane-edges $pe_mode service exited early" >&2
      cat "$DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$PE_SOCK" ] || {
    echo "test: pane-edges $pe_mode socket did not appear" >&2
    cat "$DIR/svc.err" >&2 || true
    exit 1
  }
  PE_TOKEN_VALUE=$(cat "$PE_TOKEN")

  run_pe_host() {
    pe_name=$1
    pe_script=$2
    pe_require=${3:-1}
    pe_role=${4:-edit}
    set +e
    TRICH_SECRET_TOKEN=host-pane-secret API_KEY=host-pane-secret \
      XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
      --socket "$PE_SOCK" --token-file "$PE_TOKEN" --role "$pe_role" \
      --work "$PE_WORK" --profile-config "$PE_CFG" \
      --exit-after-ready --script "$pe_script" \
      --ppm-step-dir "$PE_STEPS/$pe_name" --ppm "$DIR/$pe_name.ppm" \
      $pe_host_extra --width 800 --height 400 \
      >"$DIR/$pe_name.out" 2>"$DIR/$pe_name.err"
    pe_rc=$?
    set -e
    if [ "$pe_rc" -ne 0 ]; then
      echo "test: pane-edges $pe_mode host $pe_name exited $pe_rc" >&2
      cat "$DIR/$pe_name.out" "$DIR/$pe_name.err" >&2 || true
      exit 1
    fi
    grep -q '^stage ready ' "$DIR/$pe_name.err" || {
      echo "test: pane-edges $pe_mode host $pe_name missing ready stage" >&2
      cat "$DIR/$pe_name.err" >&2 || true
      exit 1
    }
    if [ "$pe_require" = 1 ] && grep -q 'response_ok=0' "$DIR/$pe_name.out"; then
      echo "test: pane-edges $pe_mode host $pe_name rejected a script step" >&2
      grep 'script_step .*response_ok=0' "$DIR/$pe_name.out" >&2 || true
      exit 1
    fi
  }

  # ---- Phase A: commands/keys/profile/script/rawkey on a scrolled editable file
  cat >"$DIR/main.txt" <<'EOF'
command list
open-file long.txt 1 1
describe-key open
describe-key key A-,
describe-key open
describe-key key A-.
describe-key close
scroll -1000
scroll 10
key A-,
key A-.
key A-<
key A->
scroll -1000
scroll 10
command run top of pane
command run bottom of pane
scroll -1000
scroll 10
top-of-pane
bottom-of-pane
scroll -1000
scroll 10
key C-c t
key C-c b
scroll -1000
scroll 10
rawkey 56 down
rawkey 51 down
rawkey 51 up
rawkey 56 up
rawkey 56 down
rawkey 52 down
rawkey 52 up
rawkey 56 up
EOF
  run_pe_host main "$DIR/main.txt"

  node - "$DIR/main.out" "$pe_mode" "$LONG_SIZE" <<'NODE'
const Fs = require('fs')
const [ out, mode, longSizeArg ] = process.argv.slice(2)
const longSize = Number(longSizeArg)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: pane-edges ' + mode + ' A ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: pending }
      pending = []
    }
  }
  else if (line.startsWith('info ') || line.startsWith('key source='))
    pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  const hit = step(n).logs.find(l => re.test(l))
  if (!hit)
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-20)))
  return hit
}
function none(n, re, desc) {
  if (step(n).logs.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => re.test(l))))
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function off(lineNo) { return lineNo * 8 }
function checkPane(stepNo, first) {
  const pane = has(stepNo, /^info service_pane .* active=1$/, 'service_pane')
  if (Number(field(pane, 'first_line')) !== first ||
      Number(field(pane, 'scroll_y')) !== first)
    fail('step ' + stepNo + ' pane scroll changed: ' + pane)
  return { pane, rows: Number(field(pane, 'viewport_row_span')) }
}
function checkPoint(stepNo, line, offset, col = 0) {
  const surface = has(stepNo, /^info service_surface .* kind=editable /, 'service_surface')
  const m = surface.match(/ point_line=(\d+) point_col=(\d+) .* point_offset=(\d+) /)
  if (!m || Number(m[1]) !== line || Number(m[2]) !== col || Number(m[3]) !== offset)
    fail('step ' + stepNo + ' surface point mismatch want line=' + line + ' col=' + col + ' off=' + offset + ': ' + surface)
}

for (const [ name, key, desc ] of [
  [ 'top of pane', 'A-,', 'Move to first visible line of focused pane' ],
  [ 'bottom of pane', 'A-.', 'Move to last visible line of focused pane' ]
]) {
  const escKey = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(1, new RegExp(' host_command_list .* name="' + name + '" key="' + escKey +
    '" contexts=service,core description="' + desc + '" modes=global$'),
    'command list ' + name)
}
has(4, /^info describe_key key="A-," command="top of pane" desc="Move to first visible line of focused pane" context="service" mode=editable found=1$/, 'describe A-,')
has(6, /^info describe_key key="A\-\." command="bottom of pane" desc="Move to last visible line of focused pane" context="service" mode=editable found=1$/, 'describe A-.')

const before = checkPane(9, 10)
if (!(before.rows > 1 && before.rows < 80)) fail('unexpected pane rows ' + before.rows)

// key A-,: top visible line start (line 10 offset 80), scroll stays 10.
const top = has(10, /^info host_pane_edge action=top key=A-, source=key context=service mode=editable editable=1 /, 'A-, host_pane_edge')
for (const [ k, v ] of [ [ 'target_line', 10 ], [ 'rows', before.rows ],
  [ 'lines', 80 ], [ 'first_line', 10 ], [ 'first_line_after', 10 ],
  [ 'point_offset', 0 ], [ 'target_offset', 80 ], [ 'moved', 1 ],
  [ 'response_ok', 1 ] ]) {
  if (Number(field(top, k)) !== v) fail('A-, ' + k + ' want ' + v + ': ' + top)
}
if (field(top, 'result') !== 'ok') fail('A-, result: ' + top)
has(10, /^info window_event .*event=\["command","set-point","80"\]$/, 'A-, set-point event')
none(10, /^info window_request .*op=view-scroll /, 'A-, no view-scroll')
checkPane(10, 10)
checkPoint(10, 10, 80)

// key A-.: last visible line start, scroll stays 10.
const bottom = has(11, /^info host_pane_edge action=bottom key=A-\. source=key context=service mode=editable editable=1 /, 'A-. host_pane_edge')
const rows = Number(field(bottom, 'rows'))
if (!(rows > 0 && rows <= before.rows)) fail('A-. rows invalid: ' + bottom)
const wantBottom = Math.min(10 + rows - 1, 79)
for (const [ k, v ] of [ [ 'target_line', wantBottom ], [ 'lines', 80 ],
  [ 'first_line', 10 ], [ 'first_line_after', 10 ],
  [ 'point_offset', 80 ], [ 'target_offset', off(wantBottom) ],
  [ 'response_ok', 1 ] ]) {
  if (Number(field(bottom, k)) !== v) fail('A-. ' + k + ' want ' + v + ': ' + bottom)
}
if (field(bottom, 'result') !== 'ok') fail('A-. result: ' + bottom)
has(11, new RegExp('^info window_event .*event=\\["command","set-point","' + off(wantBottom) + '"\\]$'), 'A-. set-point event')
none(11, /^info window_request .*op=view-scroll /, 'A-. no view-scroll')
checkPane(11, 10)
checkPoint(11, wantBottom, off(wantBottom))

// Existing A-< / A-> buffer edges unchanged.
has(12, /^info window_event .*event=\["key","A-<"\]$/, 'A-< event')
none(12, /^info host_pane_edge /, 'A-< not pane edge')
checkPoint(12, 0, 0)
has(13, /^info window_event .*event=\["key","A->"\]$/, 'A-> event')
none(13, /^info host_pane_edge /, 'A-> not pane edge')
checkPoint(13, 79, longSize, 7)

// command run top/bottom of pane (direct source).
checkPane(15, 10)
has(16, /^info host_command kind=execute command="top of pane" source=direct context=service ok=1 result=ok /, 'command run top')
has(16, /^info host_pane_edge action=top key=A-, source=direct context=service mode=editable .*target_line=10 .*first_line=10 first_line_after=10 .*target_offset=80 .*result=ok$/, 'command top action')
none(16, /^info window_request .*op=view-scroll /, 'command top no view-scroll')
checkPane(16, 10)
checkPoint(16, 10, 80)
const cbottom = has(17, /^info host_pane_edge action=bottom key=A-\. source=direct context=service mode=editable /, 'command bottom action')
const crows = Number(field(cbottom, 'rows'))
const cwant = Math.min(10 + crows - 1, 79)
if (Number(field(cbottom, 'target_line')) !== cwant ||
    Number(field(cbottom, 'target_offset')) !== off(cwant) ||
    Number(field(cbottom, 'first_line_after')) !== 10)
  fail('command bottom mismatch: ' + cbottom)
none(17, /^info window_request .*op=view-scroll /, 'command bottom no view-scroll')
checkPane(17, 10)
checkPoint(17, cwant, off(cwant))

// Script hooks top-of-pane / bottom-of-pane (script source).
checkPane(19, 10)
has(20, /^info host_command kind=execute command="top of pane" source=script context=service ok=1 result=ok /, 'script top')
has(20, /^info host_pane_edge action=top key=A-, source=script context=service mode=editable .*target_line=10 .*first_line_after=10 .*target_offset=80 .*result=ok$/, 'script top action')
none(20, /^info window_request .*op=view-scroll /, 'script top no view-scroll')
checkPane(20, 10)
checkPoint(20, 10, 80)
has(21, /^info host_command kind=execute command="bottom of pane" source=script context=service ok=1 result=ok /, 'script bottom')
const sbottom = has(21, /^info host_pane_edge action=bottom key=A-\. source=script context=service mode=editable /, 'script bottom action')
const srows = Number(field(sbottom, 'rows'))
const swant = Math.min(10 + srows - 1, 79)
if (Number(field(sbottom, 'target_line')) !== swant ||
    Number(field(sbottom, 'target_offset')) !== off(swant) ||
    Number(field(sbottom, 'first_line_after')) !== 10)
  fail('script bottom mismatch: ' + sbottom)
none(21, /^info window_request .*op=view-scroll /, 'script bottom no view-scroll')
checkPane(21, 10)
checkPoint(21, swant, off(swant))

// Profile bindings C-c t / C-c b.
checkPane(23, 10)
has(24, /^info profile_binding key="C-c t" command="top of pane" source=key$/, 'profile top binding')
has(24, /^info host_command kind=execute command="top of pane" source=key context=service ok=1 result=ok /, 'profile top command')
has(24, /^info host_pane_edge action=top key=A-, source=key context=service mode=editable .*target_line=10 .*first_line_after=10 .*target_offset=80 .*result=ok$/, 'profile top action')
none(24, /^info window_request .*op=view-scroll /, 'profile top no view-scroll')
checkPane(24, 10)
checkPoint(24, 10, 80)
has(25, /^info profile_binding key="C-c b" command="bottom of pane" source=key$/, 'profile bottom binding')
const pbottom = has(25, /^info host_pane_edge action=bottom key=A-\. source=key context=service mode=editable /, 'profile bottom action')
const prows = Number(field(pbottom, 'rows'))
const pwant = Math.min(10 + prows - 1, 79)
if (Number(field(pbottom, 'target_line')) !== pwant ||
    Number(field(pbottom, 'target_offset')) !== off(pwant) ||
    Number(field(pbottom, 'first_line_after')) !== 10)
  fail('profile bottom mismatch: ' + pbottom)
none(25, /^info window_request .*op=view-scroll /, 'profile bottom no view-scroll')
checkPane(25, 10)
checkPoint(25, pwant, off(pwant))

// Real xkb Alt+comma / Alt+period path.
checkPane(27, 10)
has(29, /^key source=wayland keycode=51 .*alt=1 .*token=A-, /, 'raw Alt+comma token')
has(29, /^info host_pane_edge action=top key=A-, source=key context=service mode=editable .*target_line=10 .*first_line_after=10 .*target_offset=80 .*result=ok$/, 'raw Alt+comma action')
none(29, /^info window_request .*op=view-scroll /, 'raw top no view-scroll')
checkPoint(29, 10, 80)
has(33, /^key source=wayland keycode=52 .*alt=1 .*token=A-\. /, 'raw Alt+period token')
const rbottom = has(33, /^info host_pane_edge action=bottom key=A-\. source=key context=service mode=editable /, 'raw Alt+period action')
const rrows = Number(field(rbottom, 'rows'))
const rwant = Math.min(10 + rrows - 1, 79)
if (Number(field(rbottom, 'target_line')) !== rwant ||
    Number(field(rbottom, 'target_offset')) !== off(rwant) ||
    Number(field(rbottom, 'first_line_after')) !== 10)
  fail('raw bottom mismatch: ' + rbottom)
none(33, /^info window_request .*op=view-scroll /, 'raw bottom no view-scroll')
checkPoint(33, rwant, off(rwant))
console.log('  pane-edges ' + mode + ' A commands/keys/profile/rawkey PASS')
NODE

  check_ppm_ink "$PE_STEPS/main/step-09.ppm" 800 400 100
  check_ppm_ink "$PE_STEPS/main/step-10.ppm" 800 400 100
  check_ppm_ink "$DIR/main.ppm" 800 400 100
  if cmp -s "$PE_STEPS/main/step-09.ppm" "$PE_STEPS/main/step-10.ppm"; then
    echo "test: pane-edges $pe_mode A comma did not move visible cursor/active line" >&2
    exit 1
  fi

  # ---- Phase B: empty/short/single/empty-line/wide clamps without scrolling
  cat >"$DIR/bounds.txt" <<'EOF'
open-file empty.txt 1 1
scroll -1000
key A-,
key A-.
open-file short.txt 1 1
scroll -1000
key A-.
key A-,
open-file single.txt 1 1
scroll -1000
key A-.
key A-,
open-file emptyline.txt 1 1
scroll -1000
key A-.
key A-,
open-file wide.txt 1 1
scroll -1000
key A-.
key A-,
EOF
  run_pe_host bounds "$DIR/bounds.txt"
  node - "$DIR/bounds.out" "$pe_mode" "$PE_WORK" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ out, mode, work ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: pane-edges ' + mode + ' B ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  const hit = step(n).logs.find(l => re.test(l))
  if (!hit) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => /host_pane_edge|service_surface|service_pane/.test(l)).slice(-6)))
  return hit
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function lineOffsets(text) {
  const parts = text.split('\n')
  const offs = []
  let at = 0
  for (const p of parts) {
    offs.push(at)
    at += Buffer.byteLength(p) + 1
  }
  return offs
}
function check(n, name, label, linesWant, offsets, targetLine) {
  const e = has(n, new RegExp('^info host_pane_edge action=' +
    (label === 'top' ? 'top' : 'bottom') + ' key=A-' +
    (label === 'top' ? ',' : '\\.') + ' source=key context=service mode=editable '),
    label + ' host_pane_edge')
  const off = offsets[targetLine]
  for (const [ k, v ] of [ [ 'lines', linesWant ], [ 'target_line', targetLine ],
    [ 'target_offset', off ], [ 'first_line', 0 ], [ 'first_line_after', 0 ],
    [ 'result', 'ok' ], [ 'response_ok', 1 ] ]) {
    if (field(e, k) !== String(v)) fail(label + ' ' + k + ' want ' + v + ': ' + e)
  }
  const s = step(n)
  const escName = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const surface = has(n, new RegExp('^info service_surface .* buffer=' + escName +
    ' .* point_line=' + targetLine + ' point_col=0 .* point_offset=' + off + ' '),
    label + ' service_surface ' + name)
  if (Number(field(s.line, 'point_offset')) !== off)
    fail(label + ' script point mismatch: ' + s.line)
  has(n, new RegExp('^info window_event .*event=\\["command","set-point","' + off + '"\\]$'),
    label + ' set-point')
  if (step(n).logs.some(l => /^info window_request .*op=view-scroll /.test(l)))
    fail(label + ' sent view-scroll')
  has(n, /^info service_pane .* first_line=0 scroll_x=0 scroll_y=0 /, label + ' pane scroll')
}

const emptyOff = lineOffsets('')
check(3, 'empty.txt', 'top', 1, emptyOff, 0)
check(4, 'empty.txt', 'bottom', 1, emptyOff, 0)
const shortText = 'alpha\nbeta\ngamma'
const shortOff = lineOffsets(shortText)
check(7, 'short.txt', 'bottom', 3, shortOff, 2)
check(8, 'short.txt', 'top', 3, shortOff, 0)
const singleOff = lineOffsets('solo')
check(11, 'single.txt', 'bottom', 1, singleOff, 0)
check(12, 'single.txt', 'top', 1, singleOff, 0)
const emptyLineOff = lineOffsets('a\n')
check(15, 'emptyline.txt', 'bottom', 2, emptyLineOff, 1)
check(16, 'emptyline.txt', 'top', 2, emptyLineOff, 0)
const wideText = Fs.readFileSync(Path.join(work, 'wide.txt'), 'utf8')
const wideOff = lineOffsets(wideText)
const widePane = has(18, /^info service_pane /, 'wide pane')
const wideRows = Number(field(widePane, 'viewport_row_span'))
const wideTarget = Math.min(wideRows - 1, wideOff.length - 1)
if (!(wideRows > 1 && wideRows < wideOff.length))
  fail('wide file should exceed pane: rows=' + wideRows)
check(19, 'wide.txt', 'bottom', wideOff.length, wideOff, wideTarget)
check(20, 'wide.txt', 'top', wideOff.length, wideOff, 0)
if (wideOff[1] !== Buffer.byteLength('中😀 line 00') + 1)
  fail('wide fixture byte offsets wrong')
console.log('  pane-edges ' + mode + ' B empty/short/empty-line/wide clamps PASS')
NODE

  check_ppm_ink "$DIR/bounds.ppm" 800 400 100

  # ---- Phase C: Dir pane edges select visible rows; Code remains a no-op
  cat >"$DIR/nonedit.txt" <<'EOF'
open-dir .
dir sort name
dir select 0
key A-,
key A-.
command run top of pane
command run bottom of pane
top-of-pane
bottom-of-pane
focus ses_main
key A-,
key A-.
command run top of pane
command run bottom of pane
top-of-pane
bottom-of-pane
EOF
  run_pe_host nonedit "$DIR/nonedit.txt"
  node - "$DIR/nonedit.out" "$pe_mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: pane-edges ' + mode + ' C ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  if (!m) fail('missing seq in step ' + n + ': ' + step(n).line)
  return Number(m[1])
}
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-12)))
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
if (!/ active_kind=listing active_title="Dir \//.test(step(3).line))
  fail('Dir title missing: ' + step(3).line)
for (const [ n, action, target, source ] of [
  [ 4, 'top', 0, 'key' ], [ 5, 'bottom', 6, 'key' ],
  [ 6, 'top', 0, 'direct' ], [ 7, 'bottom', 6, 'direct' ],
  [ 8, 'top', 0, 'script' ], [ 9, 'bottom', 6, 'script' ]
]) {
  const cmd = action + ' of pane'
  has(n, new RegExp('^info host_command kind=execute command="' + cmd +
    '" source=' + source + ' context=service ok=1 result=ok .*mode=dir$'),
    'Dir step ' + n + ' command')
  const edge = step(n).logs.find(l => l.startsWith('info host_pane_edge '))
  if (!edge || !new RegExp('^info host_pane_edge action=' + action +
      ' key=A-' + (action === 'top' ? ',' : '\\.') + ' source=' + source +
      ' context=service mode=dir editable=0 ').test(edge))
    fail('Dir step ' + n + ' edge header: ' + edge)
  for (const [ k, v ] of [ [ 'index', target === 0 ? (n === 4 ? 0 : 6) : 0 ],
    [ 'target_index', target ], [ 'entries', 7 ], [ 'empty', 0 ],
    [ 'first_line', 0 ], [ 'first_line_after', 0 ], [ 'scroll_x', 0 ],
    [ 'scroll_x_after', 0 ], [ 'response_ok', 1 ] ]) {
    if (Number(field(edge, k)) !== v)
      fail('Dir step ' + n + ' ' + k + ' want ' + v + ': ' + edge)
  }
  if (!/ result=ok$/.test(edge)) fail('Dir step ' + n + ' result: ' + edge)
  has(n, new RegExp('^info window_request .*op=dir .*fields="action":"select","index":' +
    target + ',"view":"view-\\d+"$'), 'Dir step ' + n + ' select request')
  if (step(n).logs.some(l => /^info window_request .*op=view-scroll /.test(l)))
    fail('Dir step ' + n + ' sent view-scroll')
  has(n, new RegExp('^info service_listing .* cursor=' + target + ' entries=7 '),
    'Dir step ' + n + ' listing cursor ' + target)
}
const codeSeq = seq(10)
if (!/ active_kind=external-stream active_title="Code:/.test(step(10).line))
  fail('Code focus missing: ' + step(10).line)
for (let n = 11; n <= 16; n++) {
  if (seq(n) !== codeSeq) fail('Code step ' + n + ' changed seq')
  if (step(n).logs.some(l => /^info window_(event|request) /.test(l)))
    fail('Code step ' + n + ' sent service request/event')
  has(n, /^info host_command kind=execute command="(top|bottom) of pane" .*context=service ok=0 result=noop /, 'Code step ' + n + ' noop')
  has(n, /^info host_pane_edge action=(top|bottom) key=A-(,|\.) source=(key|direct|script) context=service mode=code display=1 result=noop reason=no_cursor no_mutation=1$/, 'Code step ' + n + ' display edge noop')
}
console.log('  pane-edges ' + mode + ' C Dir visible-row edges / Code no-op PASS')
NODE
  check_ppm_ink "$DIR/nonedit.ppm" 800 400 100

  # ---- Phase D: read-only role sends no successful mutation / seq bump
  cat >"$DIR/ro-prep.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-file","path":"long.txt","line":1,"col":1}}
{"op":"raw","request":{"op":"view-scroll","y":10}}
EOF
  "$AGENT_CLI" --socket "$PE_SOCK" --token-file "$PE_TOKEN" --role command \
    --session ses_pe_prep <"$DIR/ro-prep.jsonl" \
    >"$DIR/ro-prep.out" 2>"$DIR/ro-prep.err"
  grep -q '"ok":true' "$DIR/ro-prep.out" || {
    echo "test: pane-edges $pe_mode read-only prep failed" >&2
    cat "$DIR/ro-prep.out" "$DIR/ro-prep.err" >&2 || true
    exit 1
  }
  cat >"$DIR/readonly.txt" <<'EOF'
key A-,
key A-.
EOF
  run_pe_host readonly "$DIR/readonly.txt" 0 read-only
  node - "$DIR/readonly.out" "$pe_mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: pane-edges ' + mode + ' D ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+) /)
  if (!m) fail('missing seq step ' + n)
  return Number(m[1])
}
if (!step(1) || !step(2)) fail('missing read-only steps')
const hello = step(1).logs.find(l => /^info service_response id=hello ok=1 seq=\d+/.test(l))
if (!hello) fail('missing attached hello seq')
const baseSeq = Number(hello.match(/ seq=(\d+)/)[1])
for (const n of [ 1, 2 ]) {
  const s = step(n).line
  if (seq(n) !== baseSeq) fail('read-only step ' + n + ' bumped seq: ' + s)
  if (!/ response_ok=0 response_code=capability_denied /.test(s))
    fail('read-only step ' + n + ' not rejected: ' + s)
  if (!/ point_offset=0 /.test(s))
    fail('read-only step ' + n + ' mutated point: ' + s)
  const label = n === 1 ? 'top' : 'bottom'
  const keyRe = n === 1 ? 'A-,' : 'A-\\.'
  const edge = step(n).logs.find(l => new RegExp('^info host_pane_edge action=' +
    label + ' key=' + keyRe + ' source=key context=service mode=editable ').test(l))
  if (!edge) fail('read-only step ' + n + ' missing host_pane_edge log')
  if (!/ response_ok=0 result=error$/.test(edge))
    fail('read-only step ' + n + ' edge not error: ' + edge)
  if (!/ first_line=10 first_line_after=10 scroll_x=0 scroll_x_after=0 /.test(edge))
    fail('read-only step ' + n + ' scroll changed: ' + edge)
  if (step(n).logs.some(l => /^info window_request .*op=view-scroll /.test(l)))
    fail('read-only step ' + n + ' sent view-scroll')
  if (!step(n).logs.some(l => /capability_denied/.test(l)))
    fail('read-only step ' + n + ' missing capability_denied')
}
if (!step(1).logs.some(l => /^info service_pane .* first_line=10 scroll_x=0 scroll_y=10 /.test(l)))
  fail('read-only initial scroll not 10')
console.log('  pane-edges ' + mode + ' D read-only rejection/no-mutation PASS')
NODE

  # Token/secret non-leak across all logs and PPMs for this mode.
  for f in "$DIR"/*.out "$DIR"/*.err "$DIR"/svc.* "$PE_WORK"/*; do
    [ -f "$f" ] || continue
    if grep -Fq "$PE_TOKEN_VALUE" "$f"; then
      echo "test: pane-edges $pe_mode token leaked into $f" >&2
      exit 1
    fi
    if grep -Fq 'host-pane-secret' "$f"; then
      echo "test: pane-edges $pe_mode env secret leaked into $f" >&2
      exit 1
    fi
  done
  if grep -aFq "$PE_TOKEN_VALUE" "$DIR"/*.ppm "$PE_STEPS"/*/*.ppm 2>/dev/null; then
    echo "test: pane-edges $pe_mode token leaked into PPM" >&2
    exit 1
  fi
  if grep -aFq 'host-pane-secret' "$DIR"/*.ppm "$PE_STEPS"/*/*.ppm 2>/dev/null; then
    echo "test: pane-edges $pe_mode env secret leaked into PPM" >&2
    exit 1
  fi

  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
}

run_mode legacy ""
run_mode windowed "--windowed-view"

# ---- Phase E: core standalone host mode (viewport scroll_top/vis_rows)
CORE_DIR="$PE_DIR/core"
mkdir -p "$CORE_DIR"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --exit-after-ready --ppm "$CORE_DIR/core.ppm" --width 800 --height 300 \
  "$PE_WORK/core.txt" \
  --send-key C-v --send-key C-n \
  --send-key 'A-,' --send-key 'A-.' --send-key 'A-<' --send-key C-v \
  --send-key C-n --send-key A-x \
  --send-key t --send-key o --send-key p --send-key Space \
  --send-key o --send-key f --send-key Space \
  --send-key p --send-key a --send-key n --send-key e --send-key Enter \
  --send-key A-x \
  --send-key b --send-key o --send-key t --send-key t --send-key o --send-key m \
  --send-key Space --send-key o --send-key f --send-key Space \
  --send-key p --send-key a --send-key n --send-key e --send-key Enter \
  --send-key 'A->' \
  >"$CORE_DIR/core.out" 2>"$CORE_DIR/core.err"
pe_core_rc=$?
set -e
if [ "$pe_core_rc" -ne 0 ]; then
  echo "test: pane-edges core host exited $pe_core_rc" >&2
  cat "$CORE_DIR/core.out" "$CORE_DIR/core.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CORE_DIR/core.err" || {
  echo "test: pane-edges core host missing ready stage" >&2
  cat "$CORE_DIR/core.err" >&2 || true
  exit 1
}
if grep -q 'core_error=' "$CORE_DIR/core.out"; then
  echo "test: pane-edges core script step rejected" >&2
  grep 'core_error=' "$CORE_DIR/core.out" >&2 || true
  exit 1
fi
node - "$CORE_DIR/core.out" "$LONG_SIZE" <<'NODE'
const Fs = require('fs')
const [ out, longSizeArg ] = process.argv.slice(2)
const longSize = Number(longSizeArg)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
function fail(msg) { console.error('test: pane-edges core ' + msg); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
const edges = lines.filter(l => l.startsWith('info host_pane_edge '))
if (edges.length !== 4) fail('want 4 core pane edge logs, got ' + edges.length + ': ' + JSON.stringify(edges))
for (let i = 0; i < 4; i++) {
  const bottom = i === 1 || i === 3
  const src = i < 2 ? 'key' : 'prompt'
  const action = bottom ? 'bottom' : 'top'
  const key = bottom ? 'A-\\.' : 'A-,'
  if (!new RegExp('^info host_pane_edge action=' + action + ' key=' + key +
      ' source=' + src + ' context=core mode=core editable=1 ').test(edges[i]))
    fail('edge ' + i + ' header mismatch: ' + edges[i])
  if (!/ scroll_x_after=0 /.test(edges[i]) || !/ response_ok=1 result=ok$/.test(edges[i]))
    fail('edge ' + i + ' failed: ' + edges[i])
}
const topFirst = Number(field(edges[0], 'first_line'))
const rows = Number(field(edges[0], 'rows'))
if (!(topFirst > 0 && topFirst < 79)) fail('core C-v did not scroll mid-file: first=' + topFirst)
if (!(rows > 1 && rows < 80)) fail('core pane rows invalid: ' + rows)
const bottomLine = Math.min(topFirst + rows - 1, 79)
const wantLines = [ topFirst, bottomLine, topFirst, bottomLine ]
for (let i = 0; i < 4; i++) {
  const e = edges[i]
  const want = wantLines[i]
  for (const [ k, v ] of [
    [ 'lines', 80 ], [ 'target_line', want ], [ 'target_offset', want * 8 ],
    [ 'rows', rows ], [ 'first_line', topFirst ],
    [ 'first_line_after', topFirst ] ]) {
    if (Number(field(e, k)) !== v) fail('edge ' + i + ' ' + k + ' want ' + v + ': ' + e)
  }
}
// set-point core input logs in order: C-v initial, top key, bottom key,
// C-v initial after buffer start, top command, bottom command.
const setPoints = lines.filter(l => /^info core input=command command="set-point" /.test(l))
  .map(l => Number(field(l, 'point')))
const wantPoints = [ topFirst * 8, topFirst * 8, bottomLine * 8,
  topFirst * 8, topFirst * 8, bottomLine * 8 ]
if (setPoints.length !== wantPoints.length ||
    setPoints.some((v, i) => v !== wantPoints[i]))
  fail('core set-point sequence mismatch want ' + JSON.stringify(wantPoints) + ' got ' + JSON.stringify(setPoints))
const keyCmds = lines.filter(l => /^info host_command kind=execute /.test(l))
const wantCmds = [
  [ 'top of pane', 'key' ], [ 'bottom of pane', 'key' ],
  [ 'top of pane', 'prompt' ], [ 'bottom of pane', 'prompt' ]
]
let at = 0
for (const [ cmd, src ] of wantCmds) {
  const idx = keyCmds.findIndex((l, i) => i >= at &&
    l.includes(' command="' + cmd + '" source=' + src + ' context=core ok=1 result=ok '))
  if (idx < 0) fail('core missing command ' + cmd + ' source=' + src + ': ' + JSON.stringify(keyCmds))
  at = idx + 1
}
// Existing A-< / A-> core keys are unchanged and do not call pane edge.
if (!lines.some(l => /^info core input=key command="buffer start" ok=1 point=0 /.test(l)))
  fail('core A-< buffer start changed')
if (!lines.some(l => new RegExp('^info core input=key command="buffer end" ok=1 point=' +
    longSize + ' ').test(l)))
  fail('core A-> buffer end changed')
console.log('  pane-edges core standalone keys/commands/scroll-preserve PASS')
NODE
check_ppm_ink "$CORE_DIR/core.ppm" 800 300 100

echo "test: PASS host pane edges top/bottom editable legacy/windowed + Dir + core + Code no-op"
