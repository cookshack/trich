#!/bin/sh
# shellcheck disable=SC1091
# weight: 8500
set -eu

. "$(dirname "$0")/lib.sh"

# 189. Todo 155: shell/compile output views behave as regular editable buffers
# on the host while keeping output diagnostics/rerun/bury/busy-exit footer
# behavior. Covers point/mark motion + editing, clipboard/yank/kill/undo/redo,
# mouse drag selection + pointer cursor/footer, stream append preservation,
# rerun clear, Compile/Shell key precedence, close/interrupt/save no-op,
# read-only rejection, legacy/windowed views, themes/narrow/split/hidden/scale2
# PPM evidence, and token/buffer-content non-leak.

OE="$TMP/output-editable"
OE_RT="$OE/runtime"
OE_WORK="$OE/work"
OE_SOCK="$OE_RT/context.sock"
OE_TOKEN="$OE_RT/token"
OE_STEPS="$OE/steps"
OE_SECRET="OE_OUTPUT_SECRET_155_4f9a"
mkdir -p "$OE_RT" "$OE_WORK" "$OE_STEPS"
chmod 700 "$OE_RT"
printf 'alpha\n' >"$OE_WORK/a.txt"
printf '%s\n' "$OE_SECRET" >"$OE_WORK/secret.txt"
printf '{"type":"server.connected","data":{}}\n' >"$OE/empty.events.jsonl"

"$GO_WRAPPER" --service socket --runtime-dir "$OE_RT" \
  --work "$OE_WORK" --context-id ctx-host-output-editable --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 0 --opencode-fixture "$OE/empty.events.jsonl" \
  >"$OE/svc.out" 2>"$OE/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OE_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 189 service exited early" >&2
    cat "$OE/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OE_SOCK" ] || {
  echo "test: 189 service socket missing" >&2
  cat "$OE/svc.err" >&2 || true
  exit 1
}
OE_TOKEN_VALUE=$(cat "$OE_TOKEN")

run_oe_host() {
  oe_name=$1
  oe_script=$2
  shift 2
  mkdir -p "$OE/steps/$oe_name"
  set +e
  XDG_RUNTIME_DIR="${OE_WL_RUNTIME:-$RUNTIME}" \
    WAYLAND_DISPLAY="${OE_WL_SOCKET:-wayland-test}" \
    timeout 70 "$BIN" --socket "$OE_SOCK" --token-file "$OE_TOKEN" \
    --role "${OE_ROLE:-edit}" --work "$OE_WORK" --no-syntax --exit-after-ready \
    --script "$oe_script" --ppm-step-dir "$OE/steps/$oe_name" \
    --ppm "$OE/$oe_name.ppm" "$@" \
    >"$OE/$oe_name.out" 2>"$OE/$oe_name.err"
  oe_rc=$?
  set -e
  if [ "$oe_rc" -ne 0 ]; then
    echo "test: 189 host $oe_name exited $oe_rc" >&2
    cat "$OE/$oe_name.out" "$OE/$oe_name.err" >&2 || true
    exit 1
  fi
  require_stage "$OE/$oe_name.err" ready
  if [ "${OE_ALLOW_DENY:-0}" != 1 ] &&
     grep -q '^info service_response .*ok=0' "$OE/$oe_name.out"; then
    echo "test: 189 host $oe_name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$OE/$oe_name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Main legacy editable-output behavior ------------------------------
cat >"$OE/main.txt" <<'SCRIPT'
open-file a.txt 1 1
command run shell command in buffer
text echo alpha beta; echo gamma delta
key Enter
shell-wait 5000
key A-<
key End
key Home
key C-f
key C-f
key A-f
key A-b
key Right
key Left
key Down
key Up
key C-n
key C-p
key Home
text XY
key Backspace
key Home
key Delete
key C-e
key Enter
key C-a
key C-space
key C-f
key C-f
key C-f
key A-w
key C-w
key C-y
key C-k
key C-y
key A-y
key C-/
key C-x u
key C-x C-r
command run undo
command run redo
command run new line
command run transpose chars
command run save
key C-x C-s
key C-x C-w
command run save as
key C-c A-r
command run revert buffer
key q
command run compile
text echo alpha beta; echo gamma delta; seq 1 40
key Enter
shell-wait 5000
key n
key p
command run next error
command run previous error
key Enter
key e
key o
key Space
key Backspace
key Home
key g
key End
key A-f
key C-b
key C-f
key Delete
key C-j
key C-space
key C-f
key A-w
key q
command run shell command in buffer
text echo stream-start; sleep 1; echo stream-end
key Enter
point 2
text ZZ
key g
key C-space
key C-f
shell-wait 5000
key A-w
key C-y
key g
shell-wait 5000
command run close buffer
command run shell command in buffer
text sleep 5
key Enter
command run shell interrupt
shell-wait 5000
key q
command run shell command in buffer
text cat secret.txt
key Enter
shell-wait 5000
key q
command run shell command in buffer
text echo abcd efgh; echo second line
key Enter
shell-wait 5000
SCRIPT
run_oe_host main "$OE/main.txt" --width 800 --height 400 --theme dark

OE_DIR="$OE" node - "$OE/main.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 189 main ' + m); process.exit(1) }
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], responses: [], outputs: [], footers: [], clip: [],
           cmds: [], prompts: [], yell: [], keyEmpty: [], shrugs: [],
           pointers: [], sel: [], cursors: [], events: [] }
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
  else if (line.startsWith('info clipboard action=')) pending.clip.push(line)
  else if (line.startsWith('info host_command kind=')) pending.cmds.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_yell ')) pending.yell.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keyEmpty.push(line)
  else if (line.startsWith('info host_shrug ')) pending.shrugs.push(line)
  else if (line.startsWith('info pointer_middle ')) pending.pointers.push(line)
  else if (line.startsWith('info selection ')) pending.sel.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    const cmd = (line.match(/command=(.*?) seq=/) || [])[1] || ''
    const off = line.match(/ point_offset=(-?\d+)/)
    const col = line.match(/ cursor_col=(-?\d+)/)
    const cl = line.match(/ cursor_line=(-?\d+)/)
    const dc = line.match(/ display_col=(-?\d+)/)
    const seq = line.match(/ seq=(\d+)/)
    const title = line.match(/ active_title="([^"]*)"/)
    const kind = line.match(/ active_kind=([^ ]*)/)
    steps[n] = { ...pending, line, n, cmd,
                 off: off ? Number(off[1]) : -1,
                 col: col ? Number(col[1]) : -1,
                 cl: cl ? Number(cl[1]) : -1,
                 dc: dc ? Number(dc[1]) : -1,
                 seq: seq ? Number(seq[1]) : -1,
                 title: title ? title[1] : '',
                 kind: kind ? kind[1] : '' }
    pending = blank()
  }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function find(cmdRe, from = 1) {
  for (let i = from; i < steps.length; i++)
    if (steps[i] && cmdRe.test(steps[i].cmd)) return steps[i]
  fail('missing step command ' + cmdRe)
}
function findLast(cmdRe) {
  let hit = null
  for (const s of steps) if (s && cmdRe.test(s.cmd)) hit = s
  if (!hit) fail('missing last step command ' + cmdRe)
  return hit
}
const sEnd = find(/^key End$/)
const sHome = find(/^key Home$/)
const sText = find(/^text XY$/)
const sBack = find(/^key Backspace$/)
const sDel = find(/^key Delete$/)
const sEnter = find(/^key Enter$/, sDel.n + 1)
if (!(sEnd.off > 0 && sEnd.cl > 0)) fail('End cursor/point not moved: ' + JSON.stringify(sEnd.line))
if (!(sHome.dc === 0 && sHome.off === 0)) fail('Home cursor/point not at 0: ' + JSON.stringify(sHome.line))
if (!(sText.dc === 2 && sText.off === 2))
  fail('typing into output did not insert at start: ' + JSON.stringify(sText.line))
if (!(sBack.off < sText.off)) fail('Backspace did not delete: ' + sText.off + ' -> ' + sBack.off)
if (!(sDel.seq > sBack.seq)) fail('Delete did not edit: seq ' + sBack.seq + ' -> ' + sDel.seq)
if (!(sEnter.cl >= 1)) fail('Enter did not insert newline in shell output: ' + JSON.stringify(sEnter.line))
one(find(/^key A-w$/).clip, /^info clipboard action=copy source=key ok=1 bytes=[1-9]/, 'output A-w copy')
one(find(/^key C-w$/).clip, /^info clipboard action=cut source=key ok=1 bytes=[1-9]/, 'output C-w cut')
one(find(/^key C-y$/).clip, /^info clipboard action=paste source=key\/.* ok=1/, 'output C-y paste')
one(find(/^key C-k$/).clip, /^info clipboard action=cut-line source=key ok=1 bytes=[1-9]/, 'output C-k kill')
one(find(/^key A-y$/).clip, /^info clipboard action=paste-roll source=key ok=1/, 'output A-y yank roll')
const sUndo = find(/^key C-x u$/)
const sUndoKey = find(/^key C-\/$/)
const sRedo = find(/^key C-x C-r$/)
if (!(sUndo.seq > 0 && sUndoKey.seq !== sUndo.seq && sRedo.seq > sUndoKey.seq))
  fail('undo/redo key sequence did not apply: ' + [sUndo.seq, sUndoKey.seq, sRedo.seq])
const cmdUndo = find(/^command run undo$/)
const cmdRedo = find(/^command run redo$/)
one(cmdUndo.cmds, /command="undo" .*result=ok/, 'output command undo ok')
one(cmdRedo.cmds, /command="redo" .*result=ok/, 'output command redo ok')
one(find(/^command run new line$/).cmds, /command="new line" .*result=ok/, 'output command new line ok')
one(find(/^command run transpose chars$/).cmds, /command="transpose chars" .*result=ok/, 'output command transpose ok')

// Save/save-as/revert are local no-mutation not_file_buffer rejects, no prompts.
const saveSteps = lines.filter(l => /^info host_(save_action|save_as_action|revert_action) /.test(l))
one(saveSteps, /^info host_save_action source=(command|direct) action=request .*response_code=not_file_buffer .*no_mutation=1$/, 'output save no-op log')
one(saveSteps, /^info host_save_action source=key action=request .*response_code=not_file_buffer .*no_mutation=1$/, 'output C-x C-s no-op log')
one(saveSteps, /^info host_save_as_action action=open source=(key|command|direct) .*reason=not_file_buffer .*no_mutation=1$/, 'output save-as no-op log')
one(saveSteps, /^info host_revert_action action=open source=key .*reason=not_file_buffer .*no_mutation=1$/, 'output revert no-op log')
one(lines, /^info host_yell .*Output buffer is not a file/, 'output save/revert yell')
const saveStepIdx = steps.findIndex(s => s && /^command run save$/.test(s.cmd))
if (saveStepIdx < 0) fail('missing save command step')
const beforeSave = steps[saveStepIdx - 1]
const afterSave = steps[saveStepIdx]
if (afterSave.seq !== beforeSave.seq)
  fail('output save changed service seq: ' + beforeSave.seq + ' -> ' + afterSave.seq)
if (Fs.readFileSync(process.env.OE_DIR + '/work/a.txt', 'utf8') !== 'alpha\n')
  fail('output save/revert mutated a.txt')
if (Fs.existsSync(process.env.OE_DIR + '/work/a.txt~'))
  fail('output save created backup file')

// Compile diagnostics mode mapping + Compile g insert vs Shell g rerun.
const sCompile = find(/^key o$/)
one(sCompile.reqs, /^info window_request .* op=shell-error .*fields="action":"line","view":"view-\d+","line":\d+/, 'Compile e/Enter/o line request')
one(find(/^key n$/).reqs, /op=shell-error .*"action":"next","view":"view-\d+"/, 'Compile n next error')
one(find(/^key p$/).reqs, /op=shell-error .*"action":"prev","view":"view-\d+"/, 'Compile p prev error')
one(find(/^command run next error$/).cmds, /command="next error" .*result=noop/, 'command next error noop')
one(find(/^command run previous error$/).cmds, /command="previous error" .*result=noop/, 'command prev error noop')
one(find(/^key Space$/).reqs, /op=view-scroll .*"dy":[1-9]/, 'Compile Space viewport scroll')
one(find(/^key Backspace$/, find(/^key e$/).n).reqs, /op=view-scroll .*"dy":-[1-9]/, 'Compile Backspace viewport scroll')
const compileG = find(/^key g$/, find(/^key Home$/, find(/^command run previous error$/).n).n)
if (!(compileG.seq > 0)) fail('Compile g did not edit/insert')
const compileGIdx = steps.indexOf(compileG)
if (steps.slice(compileGIdx - 3, compileGIdx).some(s => s && /op=shell-run.*"action":"rerun"/.test(s.reqs.join(' '))))
  fail('Compile g unexpectedly reran')

// Shell exited g rerun clears edits, running g self-inserts; close/interrupt.
const sRunningG = find(/^key g$/, find(/^point 2$/).n)
one(sRunningG.reqs, /window_event type=apply/, 'Shell running g uses editable apply')
const sWait = find(/^shell-wait 5000$/, find(/^key C-f$/, find(/^point 2$/).n).n)
if (!(sWait.cl === 0 && sWait.off > 5))
  fail('stream append did not preserve edited point/selection: ' + JSON.stringify(sWait.line))
const sStreamCopy = find(/^key A-w$/, sWait.n)
one(sStreamCopy.clip, /^info clipboard action=copy source=key ok=1 bytes=1$/, 'stream append preserved mark selection')
const sRerun = findLast(/^key g$/)
one(sRerun.reqs, /op=shell-run .*"action":"rerun"/, 'Shell exited g rerun request')
const sAfterRerun = steps[steps.indexOf(sRerun) + 1]
if (!(sAfterRerun.off === 0 && sAfterRerun.dc === 0))
  fail('rerun did not reset output point: ' + JSON.stringify(sAfterRerun.line))
one(find(/^command run close buffer$/).reqs, /op=close-buffer/, 'output close buffer request')
none(lines.filter(l => /^info host_prompt /.test(l)), /close-buffer/, 'output close no dirty prompt')
one(find(/^command run shell interrupt$/).reqs, /op=shell-interrupt/, 'output shell interrupt request')

// Output text edits reset diagnostics and final output has gutter/active/footer.
const finalFooter = lines.filter(l => l.startsWith('info host_output_footer ')).pop()
if (!/ state=exit .* modeline_busy="exit 0" /.test(finalFooter))
  fail('final output footer/modeline missing: ' + finalFooter)
const finalGutter = lines.filter(l => l.startsWith('info gutter surface=editable ')).pop()
if (!finalGutter) fail('output gutter log missing')
if (!/ lines=\d+/.test(finalGutter)) fail('output gutter line count missing')
one(lines, /^info host_modeline surface=output .* dir="\/.*" /, 'output modeline editable dir')
console.log('  output editable editing/selection/clipboard/undo/compile/stream/rerun/close/interrupt assertions PASS')
NODE

# Secret/buffer text must not leak into host logs/status/service output.
for f in "$OE"/*.out "$OE"/*.err "$OE"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$OE_SECRET" "$f"; then
    echo "test: 189 output secret leaked into $f" >&2
    exit 1
  fi
done

# ---- 2. Pointer drag selection/cursor/footer on the active output view -----
node - "$OE/main.out" "$OE/pointer.txt" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const vp = lines.filter(l => l.startsWith('info viewport ')).pop()
const gut = lines.filter(l => l.startsWith('info gutter surface=editable ')).pop()
const foot = lines.filter(l => l.startsWith('info host_output_footer ')).pop()
if (!vp || !gut || !foot) throw new Error('missing output geometry')
const scale = Number((vp.match(/scale=(\d+)/) || [])[1]) || 1
const cell = Number((vp.match(/cell=([0-9.]+)/) || [])[1])
const lineH = Number((vp.match(/line_h=(\d+)/) || [])[1])
const kv = (line, k) => Number((line.match(new RegExp(' ' + k + '=(-?[0-9.]+)')) || [])[1])
const tx = kv(gut, 'text_x0'), top = kv(gut, 'top'), x0 = kv(gut, 'x0')
const fy = kv(foot, 'footer_y'), fh = kv(foot, 'footer_h')
const px = (col) => ((tx + (col + 0.5) * cell) / scale).toFixed(3)
const py = (row) => ((top + (row + 0.5) * lineH) / scale).toFixed(3)
const footerY = ((fy + fh / 2) / scale).toFixed(3)
const gutterX = ((x0 + (1.2 * cell)) / scale).toFixed(3)
const meta = { scale, x0: px(0), x1: px(4), y0: py(0), footerY, gutterX,
               contentX: px(2) }
Fs.writeFileSync(process.argv[3],
  [
    'pointer-enter ' + meta.contentX + ' ' + meta.y0,
    'cursor-probe ' + meta.contentX + ' ' + meta.y0,
    'cursor-probe ' + meta.gutterX + ' ' + meta.y0,
    'cursor-probe ' + meta.contentX + ' ' + meta.footerY,
    'click-at ' + meta.contentX + ' ' + meta.footerY,
    'drag-at ' + meta.x0 + ' ' + meta.y0 + ' ' + meta.x1 + ' ' + meta.y0,
    'key A-w',
    'clipboard primary-set text/plain;charset=utf-8 PASTE',
    'middle-click-at ' + meta.x0 + ' ' + meta.y0,
    'cursor-probe 0 0',
  ].join('\n') + '\n')
NODE
run_oe_host pointer "$OE/pointer.txt" --width 800 --height 400 --theme dark

OE_DIR="$OE" node - "$OE/pointer.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 189 pointer ' + m); process.exit(1) }
const steps = []
let pending = { cursors: [], probes: [], sel: [], clip: [], pointers: [],
                reqs: [], outputs: [] }
for (const line of lines) {
  if (line.startsWith('info host_cursor ')) {
    if (/ source=probe /.test(line)) pending.probes.push(line)
    else pending.cursors.push(line)
  }
  else if (line.startsWith('info selection ')) pending.sel.push(line)
  else if (line.startsWith('info clipboard action=')) pending.clip.push(line)
  else if (line.startsWith('info pointer_middle ')) pending.pointers.push(line)
  else if (line.startsWith('info host_output_footer_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.reqs.push(line)
  else if (line.startsWith('info host_output ')) pending.outputs.push(line)
  else if (line.startsWith('info script_step ')) {
    const n = Number((line.match(/index=(\d+)/) || [])[1]) - 1
    steps[n] = { ...pending, line }
    pending = { cursors: [], probes: [], sel: [], clip: [], pointers: [],
                reqs: [], outputs: [] }
  }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l))) fail(desc + ' unexpected ' + re)
}
one(steps[0].cursors, /^info host_cursor kind=text /, 'pointer enter output text cursor')
one(steps[1].probes, /^info host_cursor kind=text /, 'content probe text cursor')
one(steps[2].probes, /^info host_cursor kind=default /, 'gutter probe default cursor')
one(steps[3].probes, /^info host_cursor kind=default /, 'footer probe default cursor')
one(steps[4].pointers, /^info host_output_footer_pointer action=noop /, 'footer click noop')
none(steps[4].outputs, /action=cursor/, 'footer click no cursor point')
one(steps[5].sel, /^info selection action=drag source=pointer view="view-\d+" pane="pane-\d+" line=0 col=4 anchor=0 point=4 ok=1$/, 'output drag selection log')
one(steps[5].reqs, /window_event type=apply .*set-selection/, 'output drag apply selection request')
one(steps[6].clip, /^info clipboard action=copy source=key ok=1 bytes=4$/, 'drag selection A-w copy')
one(steps[8].pointers, /^info pointer_middle action=paste target=buffer .* ok=1 bytes=5 /, 'output middle PRIMARY paste')
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok()); tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, d: b.subarray(p) }
}
function countColor(file, r, g, bl) {
  const im = readPPM(file); let n = 0
  for (let i = 0; i + 2 < im.d.length; i += 3)
    if (im.d[i] === r && im.d[i + 1] === g && im.d[i + 2] === bl) n++
  return n
}
const dir = process.env.OE_DIR + '/steps/pointer'
const base = countColor(dir + '/step-05.ppm', 8, 62, 85)
const drag = countColor(dir + '/step-06.ppm', 8, 62, 85)
if (!(drag > base + 20))
  fail('drag selection PPM fill missing base=' + base + ' drag=' + drag)
console.log('  output pointer/drag selection/cursor/footer/middle-paste PPM assertions PASS')
NODE

# ---- 3. Windowed host editing evidence --------------------------------------
cat >"$OE/windowed.txt" <<'SCRIPT'
command run shell command in buffer
text echo windowed output
key Enter
shell-wait 5000
key Home
text W
key C-space
key C-f
key C-f
key A-w
key C-y
key Backspace
key End
key Home
SCRIPT
run_oe_host windowed "$OE/windowed.txt" --width 800 --height 400 \
  --theme dark --windowed-view
grep -q 'service_window mode=windowed' "$OE/windowed.out" || {
  echo "test: 189 windowed mode log missing" >&2; exit 1; }
grep -q '^info service_response .* ok=1 ' "$OE/windowed.out" || {
  echo "test: 189 windowed apply missing" >&2; exit 1; }
grep -q '^info clipboard action=copy source=key ok=1 bytes=[1-9]' "$OE/windowed.out" || {
  echo "test: 189 windowed copy missing" >&2; exit 1; }
grep -q '^info gutter surface=editable ' "$OE/windowed.out" || {
  echo "test: 189 windowed output gutter missing" >&2; exit 1; }

# ---- 4. Themes / narrow / split / hidden-tab output PPM --------------------
printf 'key C-f\n' >"$OE/theme.txt"
run_oe_host light "$OE/theme.txt" --width 800 --height 400 --theme light
run_oe_host modern "$OE/theme.txt" --width 800 --height 400 --theme modern-dark
run_oe_host narrow "$OE/theme.txt" --width 420 --height 260 --theme dark
cat >"$OE/split.txt" <<'SCRIPT'
pane split vertical
key C-f
SCRIPT
run_oe_host split "$OE/split.txt" --width 800 --height 400 --theme dark

# Fresh service: hidden startup tab output PPM.
OE_HID_RT="$OE/rt-hidden"
mkdir -p "$OE_HID_RT"
chmod 700 "$OE_HID_RT"
OE_HID_SOCK="$OE_HID_RT/context.sock"
OE_HID_TOKEN="$OE_HID_RT/token"
"$GO_WRAPPER" --service socket --runtime-dir "$OE_HID_RT" \
  --work "$OE_WORK" --context-id ctx-host-output-editable-hidden --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 0 --opencode-fixture "$OE/empty.events.jsonl" \
  >"$OE/svc-hidden.out" 2>"$OE/svc-hidden.err" &
HID_PID=$!
i=0
while [ ! -S "$OE_HID_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$HID_PID" 2>/dev/null; then
    echo "test: 189 hidden service exited early" >&2
    cat "$OE/svc-hidden.err" >&2 || true; exit 1
  fi
  sleep 0.02; i=$((i + 1))
done
[ -S "$OE_HID_SOCK" ] || { echo "test: 189 hidden socket missing" >&2; exit 1; }
cat >"$OE/hidden.txt" <<'SCRIPT'
command run shell command in buffer
text echo hidden output
key Enter
shell-wait 5000
key C-f
SCRIPT
mkdir -p "$OE/steps/hidden"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 55 "$BIN" --socket "$OE_HID_SOCK" --token-file "$OE_HID_TOKEN" \
  --role edit --work "$OE_WORK" --no-syntax --exit-after-ready \
  --script "$OE/hidden.txt" --ppm-step-dir "$OE/steps/hidden" \
  --ppm "$OE/hidden.ppm" --width 800 --height 400 --theme dark \
  >"$OE/hidden.out" 2>"$OE/hidden.err"
hid_rc=$?
set -e
[ "$hid_rc" -eq 0 ] || {
  echo "test: 189 hidden host exited $hid_rc" >&2
  cat "$OE/hidden.out" "$OE/hidden.err" >&2 || true; exit 1; }
grep -q '^stage ready ' "$OE/hidden.err" || {
  echo "test: 189 hidden host missing ready" >&2; exit 1; }
if grep -qE '^info (host_tab_bar|host_tab_action) |^info window_request .* op=tab ' "$OE/hidden.out"; then
  echo "test: 189 no-tab output emitted tab chrome/request" >&2; exit 1; fi
grep -q '^info service_pane .* y=0 ' "$OE/hidden.out" || {
  echo "test: 189 no-tab output pane did not start at y=0" >&2; exit 1; }
if ! kill -0 "$HID_PID" 2>/dev/null; then
  echo "test: 189 hidden service died" >&2; exit 1
fi
kill -TERM "$HID_PID" 2>/dev/null || true
wait "$HID_PID" 2>/dev/null || true

# Scale=2 private headless Weston (same pattern as 185/187).
OE_S2_RT="$OE/wl-s2"
mkdir -p "$OE_S2_RT"
chmod 700 "$OE_S2_RT"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$OE_S2_RT" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-oe-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$OE/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$OE_S2_RT" weston \
    --backend=headless-backend.so --socket=wayland-test-oe-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$OE/weston-s2.log" >/dev/null 2>&1 &
fi
S2_PID=$!
i=0
while [ ! -S "$OE_S2_RT/wayland-test-oe-s2" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$S2_PID" 2>/dev/null; then
    echo "test: 189 scale2 weston exited early" >&2; exit 1
  fi
  sleep 0.02; i=$((i + 1))
done
[ -S "$OE_S2_RT/wayland-test-oe-s2" ] || {
  echo "test: 189 scale2 weston socket missing" >&2; exit 1; }
mkdir -p "$OE/steps/scale2"
set +e
XDG_RUNTIME_DIR="$OE_S2_RT" WAYLAND_DISPLAY=wayland-test-oe-s2 \
  timeout 55 "$BIN" --socket "$OE_SOCK" --token-file "$OE_TOKEN" \
  --role edit --work "$OE_WORK" --no-syntax --exit-after-ready \
  --script "$OE/theme.txt" --ppm-step-dir "$OE/steps/scale2" \
  --ppm "$OE/scale2.ppm" --width 800 --height 400 --theme dark \
  >"$OE/scale2.out" 2>"$OE/scale2.err"
s2_rc=$?
set -e
if [ "$s2_rc" -ne 0 ]; then
  echo "test: 189 scale2 host exited $s2_rc" >&2
  cat "$OE/scale2.out" "$OE/scale2.err" >&2 || true; exit 1
fi
kill -TERM -"$S2_PID" 2>/dev/null || kill -TERM "$S2_PID" 2>/dev/null || true
wait "$S2_PID" 2>/dev/null || true
grep -q '^info surface=.*scale=2' "$OE/scale2.out" || {
  echo "test: 189 scale2 surface evidence missing" >&2; exit 1; }

for spec in light modern narrow split hidden scale2; do
  out="$OE/$spec.out"
  grep -q '^info gutter surface=editable ' "$out" || {
    echo "test: 189 $spec output gutter missing" >&2; exit 1; }
  grep -q '^info host_output_footer .* state=exit .* modeline_busy="exit 0" ' "$out" || {
    echo "test: 189 $spec output footer/modeline missing" >&2; exit 1; }
  grep -q '^info host_modeline surface=output ' "$out" || {
    echo "test: 189 $spec output modeline missing" >&2; exit 1; }
  if [ "$spec" = narrow ]; then
    check_ppm_ink "$OE/steps/$spec/step-01.ppm" 420 260 100
  elif [ "$spec" = scale2 ]; then
    check_ppm_ink "$OE/steps/$spec/step-01.ppm" 1600 800 100
  else
    check_ppm_ink "$OE/steps/$spec/step-01.ppm" 800 400 100
  fi
done
# narrow PPM width differs; verify dimensions from header.
node - "$OE/steps/narrow/step-01.ppm" "$OE/steps/light/step-01.ppm" \
       "$OE/steps/modern/step-01.ppm" "$OE/steps/split/step-01.ppm" \
       "$OE/steps/scale2/step-01.ppm" <<'NODE'
const Fs = require('fs')
for (const file of process.argv.slice(2)) {
  const b = Fs.readFileSync(file)
  if (b.toString('ascii', 0, 2) !== 'P6') {
    console.error('test: 189 bad ppm ' + file); process.exit(1)
  }
}
NODE
if ! cmp -s "$OE/steps/light/step-01.ppm" "$OE/steps/modern/step-01.ppm"; then
  :
else
  echo "test: 189 light/modern PPM unexpectedly identical" >&2; exit 1
fi
# split created two panes with output gutter in active pane.
grep -q '^info service_pane ' "$OE/split.out" || {
  echo "test: 189 split pane logs missing" >&2; exit 1; }
[ "$(grep -c '^info service_pane ' "$OE/split.out")" -ge 2 ] || {
  echo "test: 189 split did not create two panes" >&2; exit 1; }

# ---- 5. Read-only role rejects output edits with no mutation --------------
printf 'key Right\ntext RO\ncommand run indent line\n' >"$OE/readonly.txt"
OE_ROLE=read-only OE_ALLOW_DENY=1 run_oe_host readonly "$OE/readonly.txt" \
  --width 800 --height 400 --theme dark
grep -q 'response_code=capability_denied' "$OE/readonly.out" || {
  echo "test: 189 read-only output edit not denied" >&2
  grep 'capability_denied\|script_step' "$OE/readonly.out" | tail -10 >&2 || true
  exit 1
}
if [ "$(grep -c '^info service_response .*ok=0 .*code=capability_denied' "$OE/readonly.out")" -lt 2 ]; then
  echo "test: 189 read-only output denial responses missing" >&2
  grep 'service_response' "$OE/readonly.out" >&2 || true
  exit 1
fi
# Point/seq did not change across denied read-only output edit steps.
node - "$OE/readonly.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
  .filter(l => l.startsWith('info script_step '))
if (lines.length < 3) { console.error('test: 189 readonly steps missing'); process.exit(1) }
const field = (l, k) => (l.match(new RegExp(' ' + k + '=(-?\\d+)')) || [])[1]
const p0 = field(lines[0], 'point_offset'), c0 = field(lines[0], 'cursor_col')
const s0 = field(lines[0], 'seq')
for (const l of lines) {
  if (field(l, 'point_offset') !== p0 || field(l, 'cursor_col') !== c0 || field(l, 'seq') !== s0) {
    console.error('test: 189 read-only denied edit mutated output point/seq: ' + l)
    process.exit(1)
  }
}
NODE

# Token/buffer text must not leak in logs/PPM/workspace.
for f in "$OE"/*.out "$OE"/*.err "$OE"/svc* "$OE_WORK"/*; do
  [ -f "$f" ] || continue
  [ "$f" = "$OE_WORK/secret.txt" ] && continue
  if grep -Fq "$OE_SECRET" "$f"; then
    echo "test: 189 secret leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$OE_TOKEN_VALUE" "$f"; then
    echo "test: 189 token leaked into $f" >&2
    exit 1
  fi
done

echo "test: PASS output editable buffers host (todo 155)"
