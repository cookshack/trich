#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 167. Todo 138 prominent Bred-style prompt panel above the buffer:
# editable prompts (compile/shell/open-file/save-as/dir-filter/code-prompt/...)
# render as a multi-line pane-top panel below the per-pane modeline with a
# header icon + title, full-width distinct-fill input row with a visible
# editor cursor (tracking typing/mid-text/scroll), bounded under-lists
# (suggestions/recents/mounts), shifted buffer content and pointer/click hit
# geometry; prompt key/history/paste/submit/cancel semantics and y/n/goto-line
# composition remain intact. PPM/log evidence across dark/light/modern,
# split/narrow/tiny/scale2/windowed/no-tab layouts, pointer probes,
# redraw parity and token/path non-leak.
PP_DIR="$TMP/prompt-panel"
PP_RUNTIME="$PP_DIR/runtime"
PP_WORK="$PP_DIR/work"
PP_SOCK="$PP_RUNTIME/context.sock"
PP_TOKEN="$PP_RUNTIME/token"
PP_STEPS="$PP_DIR/steps"
mkdir -p "$PP_RUNTIME" "$PP_WORK/sub" "$PP_STEPS"
chmod 700 "$PP_RUNTIME"
node - "$PP_WORK" <<'NODE'
const fs = require('fs')
const dir = process.argv[2]
let a = ''
for (let i = 1; i <= 30; i++)
  a += 'alpha-line-' + String(i).padStart(2, '0') + '\n'
fs.writeFileSync(dir + '/a.txt', a)
fs.writeFileSync(dir + '/alpha.txt', 'alpha target\n')
fs.writeFileSync(dir + '/b.txt', 'beta target\n')
fs.writeFileSync(dir + '/sub/b.txt', 'sub beta\n')
NODE
printf '{"type":"server.connected","data":{}}\n' >"$PP_DIR/empty.events.jsonl"

"$GO_WRAPPER" --service socket --runtime-dir "$PP_RUNTIME" \
  --work "$PP_WORK" --context-id ctx-host-prompt-panel --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$PP_DIR/svc.out" 2>"$PP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PP_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 167 service exited early" >&2
    cat "$PP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PP_SOCK" ] || {
  echo "test: 167 socket service did not appear" >&2
  cat "$PP_DIR/svc.err" >&2 || true
  exit 1
}
PP_TOKEN_VALUE=$(cat "$PP_TOKEN")

run_pp_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${PP_WL_DISPLAY:-wayland-test}" \
    timeout 55 "$BIN" --socket "$PP_SOCK" --token-file "$PP_TOKEN" \
    --role edit --work "$PP_WORK" --no-syntax --exit-after-ready \
    --script "$script" "$@" >"$PP_DIR/$name.out" 2>"$PP_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 167 host $name exited $rc" >&2
    cat "$PP_DIR/$name.out" "$PP_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$PP_DIR/$name.err" || {
    echo "test: 167 host $name missing ready stage" >&2
    cat "$PP_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$PP_DIR/$name.out"; then
    echo "test: 167 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$PP_DIR/$name.out" >&2 || true
    grep -E 'service_event|service_response|error|failed' "$PP_DIR/$name.out" | tail -40 >&2 || true
    cat "$PP_DIR/svc.err" >&2 || true
    exit 1
  fi
}

# ---------- 1. Compile prompt panel: geometry, color, cursor, typing --------
cat >"$PP_DIR/compile.txt" <<EOF
open-file $PP_WORK/sub/b.txt 1 1
command run compile
text printf 'PANEL-OK' > compile-out.txt
key Left
key Left
text X
key Home
key Right
text Y
key End
key Backspace
key Escape
text Q
EOF
run_pp_host compile "$PP_DIR/compile.txt" \
  --ppm-step-dir "$PP_STEPS" --ppm "$PP_DIR/compile.ppm" \
  --width 800 --height 400

PP_DIR="$PP_DIR" PP_STEPS="$PP_STEPS" node - "$PP_DIR/compile.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], panels: [], pastes: [], results: [],
           errors: [], reqs: [], events: [], statuses: [], redraws: [],
           uitext: [], paneLines: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info redraw ')) pending.redraws.push(line)
  else if (line.startsWith('info host_ui_text ')) pending.uitext.push(line)
  else if (line.startsWith('info service_pane ')) pending.paneLines.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 167 compile ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, re2, desc) {
  if (!list.some(l => re.test(l) && (!re2 || re2.test(l))))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
// step 1: editable buffer baseline, no panel prompt active.
if (step(1).prompts.length) fail('panel unexpectedly active on open-file')
// step 2: C-c c/compile opens prominent panel with title/icon/input row.
const p2 = step(2).panels
one(p2, /^info host_prompt_panel active=1 kind=compile theme=dark scale=1 pane=[^ ]+ /,
    / header_row=0 input_row=1 .*header_rows=1 input_rows=1 under_rows=0 /,
    'compile panel render geometry')
one(p2, / icon=compile title="Compile Command in [^"]*\/sub" source=render$/,
    null, 'compile panel icon/title')
one(p2, / header_rows=1 input_rows=1 under_rows=0 /,
    null, 'compile panel rows/shift')
one(p2, /\bfont_px=[1-9]\d* /, null, 'compile panel font')
one(step(2).prompts, /^info host_prompt active=1 kind=compile .*event=open$/,
    null, 'compile prompt open log')
one(step(2).statuses, /^info host_status text="Host prompt \[compile\]: /,
    null, 'compile log-safe diagnostic status retained')
one(step(2).uitext, /kind=prompt-panel text="Compile Command in [^"]*\/sub" source=render$/,
    null, 'compile panel clean ui title')
const g2 = p2[p2.length - 1]
const headerH = field(g2, 'input_y') - field(g2, 'header_y')
const lineH = field(g2, 'content_y') - field(g2, 'input_y')
const panelY = field(g2, 'y'), panelX = field(g2, 'x')
const panelW = field(g2, 'w'), panelH = field(g2, 'h')
const inputX = field(g2, 'input_x'), inputW = field(g2, 'input_w')
const cursorX0 = field(g2, 'cursor_x')
const inputRowY = field(g2, 'input_y')
if (!(panelW > 400 && headerH > lineH && panelH === headerH + lineH))
  fail('compile panel not multi-row/full width: ' + [ panelW, panelH, lineH ].join(','))
const inputPadX = inputX - panelX
if (!(inputPadX > 0 && inputW > 0 && inputW < panelW &&
      panelX + panelW - (inputX + inputW) === inputPadX))
  fail('compile input field missing symmetric outer padding: ' +
       [ inputX, inputW, panelX, panelW ].join(','))
if (field(g2, 'content_shift') !== 1 * lineH ||
    field(g2, 'content_y') !== panelY + panelH)
  fail('compile panel content shift mismatch: ' + g2)
if (field(g2, 'cursor_col') !== 0 || field(g2, 'scroll_col') !== 0)
  fail('compile initial cursor col mismatch: ' + g2)
// step 3: typing updates text + cursor column/x and panel log.
one(step(3).prompts, /kind=compile .*text="printf 'PANEL-OK' > compile-out\.txt" event=edit$/,
    null, 'compile typing text')
one(step(3).cursors, /kind=compile cursor=35 len=35 /, null, 'compile typing cursor at end')
one(step(3).panels, /kind=compile .*cursor=35 cursor_col=35 /, null, 'compile panel cursor col 35')
const g3 = step(3).panels[step(3).panels.length - 1]
if (field(g3, 'cursor_x') <= cursorX0) fail('typing did not move panel cursor right')
// step 4/5: Left moves cursor back two cells.
one(step(5).cursors, /kind=compile cursor=33 len=35 /, null, 'compile Left cursor 33')
one(step(5).panels, /kind=compile .*cursor_col=33 /, null, 'compile panel cursor col 33')
if (field(step(5).panels[step(5).panels.length - 1], 'cursor_x') >= field(g3, 'cursor_x'))
  fail('Left did not move cursor left')
// step 6: mid-text insert at byte 33 (cursor 34, len 36).
one(step(6).prompts, /kind=compile .*event=edit$/, null, 'compile mid-text insert edit')
one(step(6).cursors, /kind=compile cursor=34 len=36 /, null, 'compile mid-text insert cursor')
// step 7 Home -> col 0; step 8 Right -> col 1; step 9 insert Y.
one(step(7).panels, /kind=compile .*cursor_col=0 scroll_col=0 /, null, 'Home resets cursor/scroll')
one(step(8).cursors, /kind=compile cursor=1 /, null, 'Right after Home cursor 1')
one(step(9).prompts, /kind=compile .*event=edit$/, null, 'typed Y after Home/Right')
// step 12 Escape cancel; panel disappears, top status no debug prefix.
one(step(12).prompts, /^info host_prompt active=1 kind=compile .*event=cancel$/,
    null, 'compile Escape cancel')
none(step(12).panels, /^info host_prompt_panel /, 'panel still drawn after cancel')
if (step(12).panels.length && !step(12).panels.some(l => /event=cancel/.test(l)))
  fail('unexpected panel draw after cancel')
if (Object.values(steps).some(s => s.errors.length))
  fail('unexpected prompt error')
none(lines, /^info host_prompt_panel .*text=/, 'panel log leaked prompt text field')
// While the panel is modal the render is full; after cancel an edit renders
// via the normal partial redraw path (damage parity outside the modal panel).
if (!Object.values(steps).some(s => s.redraws.some(l => /full=1 /.test(l))))
  fail('missing full redraw for modal prompt panel')
if (!step(13).redraws.some(l => /full=0 /.test(l)))
  fail('missing partial redraw after panel cancel: ' + JSON.stringify(step(13).redraws))
console.log('  compile panel geometry/title/input/cursor/cancel/redraw assertions PASS')
NODE

# PPM evidence: distinct header/input colors, cursor bar, shifted buffer rows.
PP_DIR="$PP_DIR" PP_STEPS="$PP_STEPS" node <<'NODE'
const fs = require('fs')
const dir = process.env.PP_DIR
const steps = process.env.PP_STEPS
function fail(msg) { console.error('test: 167 compile PPM ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  pos += buf[pos] === 13 ? 2 : 1
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function rowInk(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (!eq(px(im, x, y), bg)) n++
  return n
}
const out = fs.readFileSync(dir + '/compile.out', 'utf8').split('\n')
const vpLine = out.find(l => l.startsWith('info viewport ')) || ''
const vm = vpLine.match(/ line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vm) fail('missing viewport')
const lineH = Number(vm[1]), contentTop = Number(vm[2]), statusTop = Number(vm[3])
const panelLine = out.find(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=compile ') && /title="Compile Command in [^"]*\/sub"/.test(l))
if (!panelLine) fail('missing compile panel log')
function field(name) {
  const m = panelLine.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const panelX = field('x'), panelY = field('y'), panelW = field('w'), panelH = field('h')
const headerY = field('header_y'), inputY = field('input_y')
const headerH = inputY - headerY
const inputX = field('input_x'), inputW = field('input_w')
const cursorX = field('cursor_x')
const stepFile = n => steps + '/step-' + String(n).padStart(2, '0') + '.ppm'
const base = readPPM(stepFile(1))
const open = readPPM(stepFile(2))
const typed = readPPM(stepFile(3))
const home = readPPM(stepFile(7))
const canceled = readPPM(stepFile(12))
const bg = [ 0, 43, 54 ], statusBg = [ 21, 65, 75 ], promptBg = [ 8, 64, 72 ]
// Prompt-panel cursor reuses pal->cursor; since todo 164 Solarized dark
// cursor is the same orange as the active-line/current-gutter accent.
const cursorColor = [ 220, 50, 47 ], textEmph = [ 253, 246, 227 ]
const promptBorder = [ 38, 139, 210 ]
const hdrCount = count(open, statusBg, panelX, headerY, panelX + panelW,
                        headerY + headerH)
if (hdrCount < panelW * headerH * 0.5)
  fail('compile panel header fill missing count=' + hdrCount)
if (count(open, promptBg, inputX, inputY, inputX + inputW, inputY + lineH) < inputW * lineH * 0.3)
  fail('compile input field fill missing/distinct')
const bgSample = px(open, inputX + Math.floor(inputW / 2), inputY + Math.floor(lineH / 2))
if (!eq(bgSample, promptBg))
  fail('input row not using distinct prompt fill: ' + bgSample)
// Outer padding around the input field uses panel background, not input fill.
if (!eq(px(open, inputX - 2, inputY + Math.floor(lineH / 2)), bg))
  fail('input field missing left outer padding pixel: ' +
       px(open, inputX - 2, inputY + Math.floor(lineH / 2)))
if (!eq(px(open, inputX + inputW + 2, inputY + Math.floor(lineH / 2)), bg))
  fail('input field missing right outer padding pixel: ' +
       px(open, inputX + inputW + 2, inputY + Math.floor(lineH / 2)))
if (!eq(px(open, inputX + 10, inputY + 1), bg))
  fail('input field missing vertical outer padding pixel: ' +
       px(open, inputX + 10, inputY + 1))
// Bred-style calm prompt: input row has no accent border (fill-only); the
// panel has a single prompt_border line along its bottom edge and no header
// divider line.
if (count(open, promptBorder, inputX, inputY, inputX + inputW, inputY + lineH - 1) !== 0)
  fail('input row has unexpected accent border pixels')
const panelBottomCount = count(open, promptBorder, panelX, panelY + panelH - 1,
  panelX + panelW, panelY + panelH)
if (panelBottomCount !== panelW)
  fail('panel single bottom border missing count=' + panelBottomCount + ' want=' + panelW)
if (!eq(px(open, panelX + panelW - 2, headerY + headerH - 1), statusBg))
  fail('header divider border still drawn: ' + px(open, panelX + panelW - 2, headerY + lineH - 1))
// Cursor bar inside the input field at initial column; excludes vertical text padding.
const innerY0 = inputY + 4, innerY1 = inputY + lineH - 4
if (count(open, cursorColor, cursorX, innerY0, cursorX + 2, innerY1) < Math.max(1, innerY1 - innerY0 - 1))
  fail('compile panel visible cursor bar missing at initial cursor')
// Typed cursor moved right; old cursor cell no longer has cursor bar ink.
const typedPanel = out.find(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=compile ') && / cursor_col=35 /.test(l))
if (!typedPanel) fail('missing typed cursor panel log')
const cursorXTyped = Number((typedPanel.match(/ cursor_x=(\d+) /) || [])[1])
if (!(cursorXTyped > cursorX + 40)) fail('typed cursor did not track across input: ' + [cursorX, cursorXTyped].join(','))
if (count(typed, cursorColor, cursorXTyped, innerY0, cursorXTyped + 2, innerY1) < Math.max(1, innerY1 - innerY0 - 1))
  fail('typed cursor bar missing at moved column')
if (count(typed, cursorColor, cursorX, innerY0, cursorX + 2, innerY1) !== 0)
  fail('old cursor bar still visible after typing')
if (Buffer.compare(open.data, typed.data) === 0)
  fail('typing did not change panel PPM')
if (Buffer.compare(open.data, home.data) === 0)
  fail('Home cursor move did not change panel PPM')
// Buffer content shifted down: row band at content_y (below panel) has text ink.
const contentY = field('content_y')
if (rowInk(open, panelX, contentY, panelX + panelW, contentY + lineH, bg) < 20)
  fail('shifted buffer content row missing ink below panel')
if (rowInk(open, panelX, contentY + lineH, panelX + panelW, contentY + 2 * lineH, bg) < 20)
  fail('second shifted buffer content row missing ink below panel')
// The old unshifted content row is now covered by the panel input/header.
const oldContentY = contentY - lineH
if (eq(px(open, panelX + 20, oldContentY + Math.floor(lineH / 2)),
       px(base, panelX + 20, oldContentY + Math.floor(lineH / 2))))
  fail('panel did not cover old first content row')
// Cancelled frame equals the pre-prompt baseline (no panel, content restored).
if (Buffer.compare(base.data, canceled.data) !== 0)
  fail('cancel did not restore baseline frame (panel/content shift leak)')
// Existing prompt-bar palette parity is preserved (top bar retains prompt_bg
// while a prompt is active); only the visible prompt text is not duplicated.
const topBar = px(open, 5, 5)
if (!eq(topBar, promptBg))
  fail('top status bar prompt palette regressed: ' + topBar)
// Panel ink remains enough for readability.
if (rowInk(open, 0, contentTop, 800, statusTop, bg) < 2000)
  fail('compile panel frame has insufficient ink')
console.log('  compile panel PPM fill/cursor/content-shift/cancel assertions PASS')
NODE

# ---------- 2. Submit/history/paste/cancel + compile/shell separation -------
cat >"$PP_DIR/history.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
command run compile
text printf 'C1' > compile-out.txt
key Enter
shell-wait 5000
command run shell command in buffer
text printf 'S1' > shell-out.txt
key Enter
shell-wait 5000
key q
key q
command run compile
key Up
key Up
key Escape
command run shell command in buffer
key Up
key Up
key Escape
command run compile
text printf 'C2' > compile-out.txt
key C-g
command run compile
clipboard set CLIP_SECRET_VALUE
key C-y
key Escape
EOF
# extra key up entries harmless if history bounded; keep script deterministic
run_pp_host history "$PP_DIR/history.txt" --width 800 --height 400

PP_DIR="$PP_DIR" node - "$PP_DIR/history.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 167 history ' + m); process.exit(1) }
const prompts = lines.filter(l => l.startsWith('info host_prompt '))
const cursors = lines.filter(l => l.startsWith('info host_prompt_cursor '))
const results = lines.filter(l => l.startsWith('info host_prompt_result '))
const reqs = lines.filter(l => l.startsWith('info window_request '))
const pastes = lines.filter(l => l.startsWith('info host_prompt_paste '))
const panels = lines.filter(l => l.startsWith('info host_prompt_panel '))
function has(re, desc, list) {
  if (!(list || lines).some(l => re.test(l))) fail(desc + ' missing ' + re)
}
has(/host_prompt_result kind=compile action=submit .*command="printf 'C1' > compile-out\.txt"/, 'compile C1 submit', results)
has(/op=shell-run .*"surface":"compile".*"command":"printf 'C1' > compile-out\.txt"/, 'compile shell-run request', reqs)
has(/host_prompt_result kind=shell action=submit .*command="printf 'S1' > shell-out\.txt"/, 'shell S1 submit', results)
has(/op=shell-run .*"surface":"shell".*"command":"printf 'S1' > shell-out\.txt"/, 'shell run request', reqs)
// After re-opening compile and Up, compile history recalls C1 (not S1).
if (!prompts.some(l => /kind=compile .*text="printf 'C1' > compile-out\.txt" event=history$/.test(l)))
  fail('compile Up did not recall compile history C1')
if (prompts.some(l => /kind=compile .*text="printf 'S1'/.test(l)))
  fail('compile history leaked shell command')
// After re-opening shell and Up, shell history recalls S1 (not C1).
if (!prompts.some(l => /kind=shell .*text="printf 'S1' > shell-out\.txt" event=history$/.test(l)))
  fail('shell Up did not recall shell history S1')
if (prompts.some(l => /kind=shell .*text="printf 'C1'/.test(l)))
  fail('shell history leaked compile command')
has(/^info host_prompt active=1 kind=compile .*event=cancel$/, 'compile Escape cancel', prompts)
has(/^info host_prompt active=1 kind=shell .*event=cancel$/, 'shell Escape cancel', prompts)
has(/^info host_prompt active=1 kind=compile .*event=cancel$/, 'compile C-g cancel', prompts)
// C-g cancels the C2 compile draft and its panel PPM/log no longer remains.
has(/host_prompt_paste kind=compile .*origin=internal action=paste ok=1 bytes=17 /, 'compile paste log', pastes)
has(/kind=compile .*text="CLIP_SECRET_VALUE" event=edit$/, 'compile paste edited text', prompts)
has(/kind=compile .*event=cancel$/, 'compile paste cancel', prompts)
// Panel logs never include prompt text or clipboard payload.
if (panels.some(l => l.includes('CLIP_SECRET_VALUE')))
  fail('panel log leaked prompt/clipboard text')
if (lines.some(l => /^info host_prompt_panel .*CLIP_SECRET_VALUE/.test(l)))
  fail('panel log leaked clipboard payload')
if (pastes.some(l => l.includes('CLIP_SECRET_VALUE')))
  fail('paste log leaked clipboard payload')
console.log('  submit/history/C-g/paste assertions PASS')
NODE

# ---------- 3. Long-input wrap + completion/suggestions click ----------
cat >"$PP_DIR/scroll.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
command run compile
text 0123456789abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz
key Home
key End
key Escape
EOF
run_pp_host scroll "$PP_DIR/scroll.txt" \
  --ppm-step-dir "$PP_DIR/scroll-steps" --ppm "$PP_DIR/scroll.ppm" \
  --width 800 --height 300

PP_DIR="$PP_DIR" node - "$PP_DIR/scroll.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const panels = lines.filter(l => l.startsWith('info host_prompt_panel ') && l.includes('kind=compile '))
function fail(m) { console.error('test: 167 scroll ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const endPanel = panels.find(l =>
  / title="Compile Command in /.test(l) &&
  field(l, 'cursor') >= 100 && field(l, 'wrap_rows') > 1)
if (!endPanel) fail('missing long input panel log: ' + JSON.stringify(panels.slice(-4)))
const cols = field(endPanel, 'input_cols')
const cursor = field(endPanel, 'cursor')
const cursorCol = field(endPanel, 'cursor_col')
const scrollCol = field(endPanel, 'scroll_col')
const wrapRows = field(endPanel, 'wrap_rows')
const inputRows = field(endPanel, 'input_rows')
const inputLine = field(endPanel, 'input_line')
const inputX = field(endPanel, 'input_x')
const cursorX = field(endPanel, 'cursor_x')
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+ scale=\d+ cell=/.test(l)) || ''
const vm = vp.match(/scale=(\d+) cell=([0-9.]+) line_h=/)
if (!vm) fail('missing viewport geometry')
const scale = Number(vm[1]), cell = Number(vm[2])
const expectRows = Math.ceil(cursor / cols)
const expectCol = cursor - (expectRows - 1) * cols
if (!(cols > 10 && wrapRows === expectRows && expectRows > 1 &&
      inputRows === wrapRows))
  fail('long input did not soft-wrap by rows: ' +
       [cols, cursor, wrapRows, inputRows].join(','))
if (scrollCol !== 0)
  fail('long input kept horizontal scroll offset: ' + scrollCol)
if (!(inputLine === wrapRows - 1 && cursorCol === expectCol))
  fail('wrapped cursor row/col mismatch: ' +
       [inputLine, cursorCol, wrapRows, expectCol].join(','))
const expectedX = Math.round(inputX + 6 * scale + cursorCol * cell)
if (Math.abs(cursorX - expectedX) > 1)
  fail('wrapped cursor x mismatch: ' + [cursorX, expectedX].join(','))
const homePanel = panels.find(l => / title="Compile Command in /.test(l) &&
  field(l, 'cursor_col') === 0 && field(l, 'scroll_col') === 0 &&
  field(l, 'input_line') === 0 && field(l, 'input_rows') === inputRows &&
  field(l, 'wrap_rows') === wrapRows)
if (!homePanel) fail('Home did not move to wrapped input start')
// After Escape cancel the last panel state is gone (no draw log for cancel).
const lastPrompt = lines.filter(l => l.startsWith('info host_prompt ')).pop() || ''
if (!/kind=compile .*event=cancel$/.test(lastPrompt))
  fail('long input Escape cancel missing')
console.log('  long input wrap/Home/cancel assertions PASS')
NODE

cat >"$PP_DIR/suggest.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
key C-x C-f
text alpha
key Escape
key C-x C-f
text alpha
key Tab
key Escape
key C-x C-f
text alp
key Escape
EOF
run_pp_host suggest "$PP_DIR/suggest.txt" \
  --ppm-step-dir "$PP_DIR/suggest-steps" --ppm "$PP_DIR/suggest.ppm" \
  --width 800 --height 400

PP_DIR="$PP_DIR" node - "$PP_DIR/suggest.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 167 suggest ' + m); process.exit(1) }
const panels = lines.filter(l => l.startsWith('info host_prompt_panel '))
const openPanels = panels.filter(l => l.includes('kind=open-file '))
if (!openPanels.length) fail('missing open-file panel log')
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
if (!openPanels.some(l => / under_kind=1 under_count=[1-9]/.test(l) &&
    field(l, 'under_rows') >= 1 && / title="Open file"/.test(l)))
  fail('open-file under suggestion rows missing: ' + JSON.stringify(openPanels.slice(0, 3)))
if (!openPanels.some(l => l.includes('kind=open-file theme=dark') &&
    / header_rows=1 input_rows=1 under_rows=[1-9]/.test(l)))
  fail('open-file panel header+input+under geometry missing')
if (!lines.some(l => /host_prompt_completion kind=open-file action=(complete|cycle|common_prefix) /.test(l)))
  fail('Tab suggestion completion/cycle missing')
console.log('  open-file panel under suggestions/cycle assertions PASS')
NODE

# ---------- 4. Other editable prompt kinds: panel parity ------------------
cat >"$PP_DIR/kinds.txt" <<EOF
open-file $PP_WORK/sub/b.txt 1 1
key C-x C-w
text draft.txt
key Escape
open-dir $PP_WORK
key F
text b
key Escape
focus ses_main
key Enter
text steer draft
key Escape
open-file $PP_WORK/a.txt 1 1
key A-g l
text 5
key Enter
EOF
run_pp_host kinds "$PP_DIR/kinds.txt" --width 800 --height 400 \
  --ppm-step-dir "$PP_DIR/kinds-steps"

PP_DIR="$PP_DIR" node - "$PP_DIR/kinds.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 167 kinds ' + m); process.exit(1) }
const panels = lines.filter(l => l.startsWith('info host_prompt_panel '))
function panelOf(kind, title) {
  return panels.filter(l => l.includes('kind=' + kind + ' ') &&
    l.includes('title="' + title + '"') &&
    / header_rows=1 input_rows=1 /.test(l) &&
    /font_px=[1-9]/.test(l))
}
if (!panelOf('save-as', 'Save as').length)
  fail('save-as panel parity missing')
if (!panelOf('dir-filter', 'Filter directory').length)
  fail('dir-filter panel parity missing')
const codePanels = panelOf('code-prompt', 'Code Prompt')
if (!codePanels.length)
  fail('code-prompt panel parity missing')
{
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const vm = vp.match(/line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  const cp = codePanels[codePanels.length - 1]
  const field = name => {
    const m = cp.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
    return m ? Number(m[1]) : NaN
  }
  if (!vm) fail('missing viewport for code-prompt bottom check')
  const lineH = Number(vm[1]), statusTop = Number(vm[3])
  const bottom = field('y') + field('h')
  // With the prompt reserving two rows, this transcript fills the remaining
  // viewport: the prompt pins to the pane bottom and the transcript scrolls
  // above it instead of being covered by the panel.
  if (!/ anchor=pane anchor_rows=0 /.test(cp) || !/ inset=2 /.test(cp))
    fail('code-prompt reserved viewport/pane anchor missing: ' + cp)
  if (!(bottom <= statusTop && bottom >= statusTop - 2 * lineH) ||
      field('input_y') + lineH !== bottom ||
      field('content_shift') !== 0 ||
      Math.abs((field('content_y') + field('content_rows') * lineH) - field('y')) > 1)
    fail('code-prompt panel reserved-row geometry wrong: ' + cp)
  const compilePanels = panelOf('shell', 'Shell') || []
  void compilePanels
  // Bred .code-prompt-w border-top: bottom-anchored Code prompt panel draws
  // its single prompt_border line along its top edge, not its bottom edge.
  {
    const buf = fs.readFileSync(process.env.PP_DIR + '/kinds-steps/step-10.ppm')
    let pos = 0
    const tok = () => {
      while (pos < buf.length && buf[pos] <= 32) pos++
      const st = pos
      while (pos < buf.length && buf[pos] > 32) pos++
      return buf.toString('ascii', st, pos)
    }
    if (tok() !== 'P6') fail('bad code-prompt PPM')
    const w = Number(tok()), h = Number(tok())
    tok()
    pos += buf[pos] === 13 ? 2 : 1
    const data = buf.subarray(pos)
    const px = (x, y) => {
      const i = (y * w + x) * 3
      return [ data[i], data[i + 1], data[i + 2] ]
    }
    const border = [ 38, 139, 210 ]
    const eq = (a, b) => a[0] === b[0] && a[1] === b[1] && a[2] === b[2]
    const topY = field('y'), botY = topY + field('h') - 1
    const x0 = field('x'), x1 = x0 + field('w')
    for (let x = x0; x < x1; x++) {
      if (!eq(px(x, topY), border))
        fail('code-prompt top border missing at x=' + x + ' got ' + px(x, topY))
      if (eq(px(x, botY), border))
        fail('code-prompt unexpected bottom border at x=' + x)
    }
    if (h < botY + 1) fail('code-prompt PPM height too small')
  }
}
if (panels.some(l => /kind=(goto-line|dir-delete-confirm|dir-delete)\b/.test(l)))
  fail('goto/y-n prompt incorrectly rendered as panel')
if (!lines.some(l => l.startsWith('info host_prompt_band active=1 kind=goto-line ')))
  fail('goto-line inline band log missing after panel cancel')
if (!lines.some(l => /^info host_prompt active=1 kind=goto-line .*event=submit$/.test(l)))
  fail('goto-line submit missing')
if (!lines.some(l => /^info host_goto_line action=jump line=5 /m.test(l)))
  fail('goto-line jump missing')
console.log('  other editable prompt kinds/goto compose assertions PASS')
NODE

# Bred Code prompt floats directly under a short transcript (content bottom),
# leaving the rest of the pane below the prompt.
cat >"$PP_DIR/code-short.txt" <<EOF
focus ses_sub
key Enter
text short draft
EOF
run_pp_host code-short "$PP_DIR/code-short.txt" --width 800 --height 400
PP_DIR="$PP_DIR" node - "$PP_DIR/code-short.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 167 code-short ' + m); process.exit(1) }
const panels = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=code-prompt ') && / title="Code Prompt"/.test(l))
const cp = panels.pop()
if (!cp) fail('code-prompt panel missing')
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vm) fail('missing viewport')
const lineH = Number(vm[1]), statusTop = Number(vm[3])
const field = name => {
  const m = cp.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const bottom = field('y') + field('h')
// A genuinely short transcript still places the prompt directly under content,
// while reserving its rows in the service viewport.
if (!/ anchor=content anchor_rows=[1-9][0-9]* /.test(cp) || !/ inset=2 /.test(cp))
  fail('short code-prompt should reserve rows and anchor to content bottom: ' + cp)
if (field('y') !== field('content_y') + field('anchor_rows') * lineH)
  fail('short code-prompt y not directly under transcript: ' + cp)
if (!(bottom < statusTop - 2 * lineH))
  fail('short code-prompt still pinned near pane bottom: ' + cp)
console.log('  code-prompt short content reserves rows/floats at content bottom PASS')
NODE

# Bred Code prompt stays pane-bottom anchored when the transcript scrolls
# (content taller than the available pane rows), unlike the floating short case.
cat >"$PP_DIR/code-tall.txt" <<EOF
focus ses_main
key Enter
text tall draft
EOF
run_pp_host code-tall "$PP_DIR/code-tall.txt" --width 800 --height 200
PP_DIR="$PP_DIR" node - "$PP_DIR/code-tall.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 167 code-tall ' + m); process.exit(1) }
const panels = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=code-prompt ') && / title="Code Prompt"/.test(l))
const cp = panels.pop()
if (!cp) fail('code-prompt panel missing')
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vm) fail('missing viewport')
const lineH = Number(vm[1]), statusTop = Number(vm[3])
const field = name => {
  const m = cp.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
if (!/ inset=2 /.test(cp))
  fail('tall code-prompt should reserve rows: ' + cp)
const bottom = field('y') + field('h')
if (!(bottom <= statusTop && bottom >= statusTop - 2 * lineH))
  fail('tall code-prompt panel not at pane bottom: ' + cp)
if (Math.abs((field('content_y') + field('content_rows') * lineH) - field('y')) > 1)
  fail('tall code-prompt transcript viewport does not end at prompt top: ' + cp)
console.log('  code-prompt tall content reserved viewport/pane-bottom anchor PASS')
NODE

# ---------- 5. Pointer hit/cursor/click geometry in the moved panel --------
cat >"$PP_DIR/ptr-probe.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
command run compile
text abcdef
EOF
run_pp_host ptr-probe "$PP_DIR/ptr-probe.txt" --width 800 --height 400
node - "$PP_DIR/ptr-probe.out" "$PP_WORK/a.txt" "$PP_DIR/ptr.txt" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const aPath = process.argv[3]
const outScript = process.argv[4]
function fail(m) { console.error('test: 167 ptr-probe ' + m); process.exit(1) }
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/line_h=(\d+) .* status_top=(\d+)/)
const cm = vp.match(/ scale=(\d+) cell=([0-9.]+) /)
const panel = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=compile ') && /title="Compile Command in /.test(l)).pop()
if (!vm || !cm || !panel) fail('missing viewport/compile panel geometry')
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const scale = Number(cm[1]), cell = Number(cm[2]), lineH = Number(vm[1])
const panelX = field(panel, 'x'), panelY = field(panel, 'y')
const panelW = field(panel, 'w'), panelH = field(panel, 'h')
const headerY = field(panel, 'header_y'), inputY = field(panel, 'input_y')
const inputH = lineH
const inputX0 = field(panel, 'input_x')
const textX0 = inputX0 + 6 * scale
const clickX = Math.round(textX0 + (4 + 0.5) * cell)
const inputClickY = Math.round(inputY + inputH / 2)
const headerClickX = Math.round(panelX + 80 * scale)
const headerClickY = Math.round(headerY + lineH / 2)
const contentY = field(panel, 'content_y')
const outsideX = Math.round(panelX + 60 * scale)
const outsideY = Math.round(contentY + lineH + lineH / 2)
if (!(inputClickY >= inputY && inputClickY < inputY + inputH))
  fail('computed input click outside input row')
if (!(outsideY > panelY + panelH))
  fail('computed outside click not below panel')
fs.writeFileSync(outScript, [
  'open-file ' + aPath + ' 1 1',
  'command run compile',
  'text abcdef',
  'cursor-probe ' + clickX + ' ' + inputClickY,
  'cursor-probe ' + headerClickX + ' ' + headerClickY,
  'click-at ' + clickX + ' ' + inputClickY,
  'key Left',
  'text Z',
  'click-at ' + headerClickX + ' ' + headerClickY,
  'click-at ' + outsideX + ' ' + outsideY,
  'key Escape',
].join('\n') + '\n')
NODE
run_pp_host ptr "$PP_DIR/ptr.txt" --width 800 --height 400
PP_DIR="$PP_DIR" node - "$PP_DIR/ptr.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], panels: [], ptr: [], reqs: [],
           events: [], probes: [], cursorLogs: [], results: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_cursor ')) {
    pending.probes.push(line)
    pending.cursorLogs.push(line)
  }
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(m) { console.error('test: 167 ptr ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// Input row hover uses text cursor; header hover keeps default cursor.
one(step(4).probes, /^info host_cursor kind=text .*source=probe /, 'input row text cursor probe')
one(step(5).probes, /^info host_cursor kind=default .*source=probe /, 'header default cursor probe')
// Click in input positions cursor at display column 4, then Left + Z edits there.
one(step(6).ptr, /^info prompt_pointer kind=compile action=cursor source=pointer row=1 index=4 count=6 reason=input col=4 scroll_col=0$/,
    'input click cursor placement log')
one(step(6).cursors, /kind=compile cursor=4 len=6 text="abcdef" event=edit$/,
    'input click prompt cursor state')
one(step(7).cursors, /kind=compile cursor=3 len=6 /, 'Left after click cursor 3')
one(step(8).prompts, /kind=compile .*text="abcZdef" event=edit$/, 'mid-text insert after click')
one(step(8).cursors, /kind=compile cursor=4 len=7 /, 'mid-text insert cursor 4')
none(step(6).events, /./, 'input click leaked service event')
none(step(6).reqs, /./, 'input click leaked service request')
// Header click and outside-panel click are absorbed no-ops; underlying content
// is not hit and the prompt remains active until Escape.
one(step(9).ptr, /^info prompt_pointer kind=compile action=noop source=pointer row=0 index=-1 count=0 reason=header$/,
    'header click absorbed noop')
one(step(10).ptr, /^info prompt_pointer kind=compile action=noop source=pointer row=-1 index=-1 count=0 reason=outside$/,
    'outside click absorbed noop')
none(step(9).reqs, /./, 'header click leaked service request')
none(step(10).reqs, /./, 'outside click leaked service request')
none(step(10).events, /./, 'outside click leaked service event')
one(step(11).prompts, /^info host_prompt active=1 kind=compile .*event=cancel$/,
    'prompt still active/ailed until Escape cancel')
console.log('  compile panel pointer hover/click/cursor/outside-absorb assertions PASS')
NODE

# Open-file suggestion under-row hover pointer + click activates existing action.
cat >"$PP_DIR/sptr-probe.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
key C-x C-f
text alp
EOF
run_pp_host sptr-probe "$PP_DIR/sptr-probe.txt" --width 800 --height 400
node - "$PP_DIR/sptr-probe.out" "$PP_WORK/a.txt" "$PP_DIR/sptr.txt" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const aPath = process.argv[3]
const outScript = process.argv[4]
function fail(m) { console.error('test: 167 sptr-probe ' + m); process.exit(1) }
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/line_h=(\d+) /)
const cm = vp.match(/ scale=(\d+) /)
const panel = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=open-file ') && /under_kind=1 under_count=1 /.test(l)).pop()
if (!vm || !cm || !panel) fail('missing open-file under panel geometry')
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const scale = Number(cm[1]), lineH = Number(vm[1])
const sx = Math.round(field(panel, 'x') + 80 * scale)
const sy = Math.round(field(panel, 'under_y') + lineH / 2)
fs.writeFileSync(outScript, [
  'open-file ' + aPath + ' 1 1',
  'key C-x C-f',
  'text alp',
  'cursor-probe ' + sx + ' ' + sy,
  'click-at ' + sx + ' ' + sy,
].join('\n') + '\n')
NODE
run_pp_host sptr "$PP_DIR/sptr.txt" --width 800 --height 400
PP_DIR="$PP_DIR" node - "$PP_DIR/sptr.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { ptr: [], probes: [], reqs: [], results: [], prompts: [] }
}
for (const line of lines) {
  if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info host_cursor ')) pending.probes.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(m) { console.error('test: 167 sptr ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
one(step(4).probes, /^info host_cursor kind=pointer .*source=probe /,
    'suggestion row pointer cursor probe')
one(step(5).ptr, /^info prompt_pointer kind=open-file action=activate source=pointer row=2 index=0 count=1 reason=row$/,
    'suggestion row click activate log')
one(step(5).reqs, /op=open-file .*"path":"alpha\.txt","replace":true/,
    'suggestion click opens alpha.txt request')
one(step(5).results, /host_prompt_result kind=open-file action=submit path="alpha\.txt" ok=1 response_ok=1 /,
    'suggestion click submit result')
one([ step(5).line ], /active_kind=editable active_title="alpha\.txt"/,
    'suggestion click opened alpha.txt')
console.log('  open-file under suggestion pointer/cursor/click assertions PASS')
NODE

# Keyboard Down past suggestions selects recent rows without rewriting the
# input; recents reserve/scroll in a short panel; Up returns through recents.
cat >"$PP_DIR/recents-kbd.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
open-file $PP_WORK/alpha.txt 1 1
open-file $PP_WORK/b.txt 1 1
key C-x C-f
text a
key Down
key Down
key Down
key Down
key Down
key Up
key Escape
EOF
run_pp_host recents-kbd "$PP_DIR/recents-kbd.txt" \
  --ppm-step-dir "$PP_DIR/recents-kbd-steps" --ppm "$PP_DIR/recents-kbd.ppm" \
  --width 800 --height 160
PP_DIR="$PP_DIR" node - "$PP_DIR/recents-kbd.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], recents: [], completions: [], panels: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info host_prompt_completion ')) pending.completions.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], recents: [], completions: [], panels: [] } }
  }
}
function fail(m) { console.error('test: 167 recents-kbd ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
one(step(7).completions, /action=cycle text="alpha\.txt" count=2 selection=1 candidate="alpha\.txt" event=key/, 'step7 last suggestion selected')
one(step(8).recents, /host_prompt_recent kind=open-file action=select index=0 count=3 path="[^"]*\/b\.txt" event=key/, 'step8 down enters recent 0')
if (step(8).prompts.length)
  fail('step8 recent selection unexpectedly rewrote input/logged prompt')
one(step(9).recents, /host_prompt_recent kind=open-file action=select index=1 count=3 path="[^"]*\/alpha\.txt" event=key/, 'step9 down recent 1')
one(step(10).recents, /host_prompt_recent kind=open-file action=select index=2 count=3 path="[^"]*\/a\.txt" event=key/, 'step10 down recent 2')
one(step(11).recents, /host_prompt_recent kind=open-file action=select index=1 count=3 path="[^"]*\/alpha\.txt" event=key/, 'step11 up recent 1')
one(step(12).prompts, /kind=open-file .*event=cancel$/, 'step12 cancel recent selection')
const selectedPanels = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=open-file ') && field(l, 'under_rec_selected') >= 0)
if (!selectedPanels.length) fail('missing selected-recent panel logs')
const p0 = selectedPanels.find(l => field(l, 'under_rec_selected') === 0)
if (!p0) fail('missing panel with recent 0 selected')
for (const l of selectedPanels) {
  const rows = field(l, 'under_rows')
  const recY = field(l, 'under_rec_y')
  const recShown = field(l, 'under_rec_shown')
  const header = rows >= 2 && recShown > 0 ? 1 : 0
  if (!(field(l, 'under_selected') === -1 &&
        field(l, 'under_rec_shown') >= 1 &&
        recY + header + recShown <= rows))
    fail('selected-recent panel geometry misses highlight/reserved rows: ' + l)
}
const p2 = selectedPanels.find(l => field(l, 'under_rec_selected') === 2)
if (!p2 || !(field(p2, 'under_rec_top') >= 1 && field(p2, 'under_rec_shown') >= 1))
  fail('recent 2 selection did not scroll recent window: ' + (p2 || 'missing'))
if (!selectedPanels.some(l => field(l, 'under_visible') < 2))
  fail('short panel did not reflow suggestions to show selected recent')
console.log('  open-file recent keyboard selection/scroll assertions PASS')
NODE
if cmp -s "$PP_DIR/recents-kbd-steps/step-07.ppm" \
          "$PP_DIR/recents-kbd-steps/step-08.ppm"; then
  echo "test: 167 recent selection PPM did not change" >&2
  exit 1
fi
if cmp -s "$PP_DIR/recents-kbd-steps/step-08.ppm" \
          "$PP_DIR/recents-kbd-steps/step-09.ppm"; then
  echo "test: 167 recent move PPM did not change" >&2
  exit 1
fi

# Recent row pointer hover/click opens the selected recent through the panel.
cat >"$PP_DIR/recents-sptr-probe.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
open-file $PP_WORK/alpha.txt 1 1
open-file $PP_WORK/b.txt 1 1
key C-x C-f
EOF
run_pp_host recents-sptr-probe "$PP_DIR/recents-sptr-probe.txt" \
  --width 800 --height 400
node - "$PP_DIR/recents-sptr-probe.out" "$PP_WORK/a.txt" "$PP_DIR/recents-sptr.txt" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const aPath = process.argv[3]
const outScript = process.argv[4]
function fail(m) { console.error('test: 167 recents-sptr-probe ' + m); process.exit(1) }
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/line_h=(\d+) /)
const cm = vp.match(/ scale=(\d+) /)
const panel = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  l.includes('kind=open-file ') && /under_rec_shown=[1-9]/.test(l)).pop()
if (!vm || !cm || !panel) fail('missing open-file recents panel geometry')
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const scale = Number(cm[1]), lineH = Number(vm[1])
const shown = field(panel, 'under_visible')
const header = field(panel, 'under_rows') >= 2 ? 1 : 0
const sx = Math.round(field(panel, 'x') + 80 * scale)
const sy = Math.round(field(panel, 'under_y') + (shown + header + 1) * lineH + lineH / 2)
fs.writeFileSync(outScript, [
  'open-file ' + aPath + ' 1 1',
  'open-file alpha.txt 1 1',
  'open-file b.txt 1 1',
  'key C-x C-f',
  'cursor-probe ' + sx + ' ' + sy,
  'click-at ' + sx + ' ' + sy,
].join('\n') + '\n')
NODE
run_pp_host recents-sptr "$PP_DIR/recents-sptr.txt" --width 800 --height 400
PP_DIR="$PP_DIR" node - "$PP_DIR/recents-sptr.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { ptr: [], probes: [], reqs: [], results: [], prompts: [], recents: [] }
}
for (const line of lines) {
  if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info host_cursor ')) pending.probes.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(m) { console.error('test: 167 recents-sptr ' + m); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
one(step(5).probes, /^info host_cursor kind=pointer .*source=probe /,
    'recent row pointer cursor probe')
one(step(6).ptr, /^info prompt_pointer kind=open-file action=activate source=pointer row=\d+ index=1 count=3 reason=row$/,
    'recent row click activate log')
one(step(6).recents, /host_prompt_recent kind=open-file action=select index=1 count=3 path="[^"]*alpha\.txt" event=pointer$/,
    'recent row click select log')
one(step(6).reqs, /op=open-file .*"path":"[^"]*alpha\.txt","replace":true/,
    'recent click opens alpha.txt request')
one(step(6).results, /host_prompt_result kind=open-file action=submit path="[^"]*alpha\.txt" ok=1 response_ok=1 /,
    'recent click submit result')
one([ step(6).line ], /active_kind=editable active_title="alpha\.txt"/,
    'recent click opened alpha.txt')
console.log('  open-file recent pointer hover/click assertions PASS')
NODE

# ---------- 6. Theme/layout PPM parity -------------------------------------
cat >"$PP_DIR/theme.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
command run compile
text printf 'THEME' > out.txt
EOF
run_pp_host theme-dark "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/theme-dark-steps" --ppm "$PP_DIR/theme-dark.ppm" \
  --width 800 --height 400 --theme dark
run_pp_host theme-light "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/theme-light-steps" --ppm "$PP_DIR/theme-light.ppm" \
  --width 800 --height 400 --theme light
run_pp_host theme-moderndark "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/theme-moderndark-steps" --ppm "$PP_DIR/theme-moderndark.ppm" \
  --width 800 --height 400 --theme modern-dark
run_pp_host theme-modernlight "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/theme-modernlight-steps" --ppm "$PP_DIR/theme-modernlight.ppm" \
  --width 800 --height 400 --theme modern-light
run_pp_host layout-windowed "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/layout-windowed-steps" --ppm "$PP_DIR/layout-windowed.ppm" \
  --width 800 --height 400 --windowed-view --theme light --size 20
run_pp_host layout-narrow "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/layout-narrow-steps" --ppm "$PP_DIR/layout-narrow.ppm" \
  --width 320 --height 200
run_pp_host layout-tiny "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/layout-tiny-steps" --ppm "$PP_DIR/layout-tiny.ppm" \
  --width 320 --height 110

cat >"$PP_DIR/split.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
pane split vertical
command run compile
text printf 'SPLIT' > out.txt
EOF
run_pp_host layout-split "$PP_DIR/split.txt" \
  --ppm-step-dir "$PP_DIR/layout-split-steps" --ppm "$PP_DIR/layout-split.ppm" \
  --width 800 --height 400

cat >"$PP_DIR/hidden.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
command run compile
text printf 'HIDDEN' > out.txt
EOF
PP_HID_RT="$PP_DIR/runtime-hidden"
mkdir -p "$PP_HID_RT"
chmod 700 "$PP_HID_RT"
"$GO_WRAPPER" --service socket --runtime-dir "$PP_HID_RT" \
  --work "$PP_WORK" --context-id ctx-host-prompt-panel-hidden --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$PP_DIR/empty.events.jsonl" \
  >"$PP_DIR/hidden-svc.out" 2>"$PP_DIR/hidden-svc.err" &
PP_HID_PID=$!
i=0
while [ ! -S "$PP_HID_RT/context.sock" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$PP_HID_PID" 2>/dev/null; then
    echo "test: 167 hidden service exited early" >&2
    cat "$PP_DIR/hidden-svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PP_HID_RT/context.sock" ] || {
  echo "test: 167 hidden service socket missing" >&2
  cat "$PP_DIR/hidden-svc.err" >&2 || true
  exit 1
}
PP_HID_TOKEN_VALUE=$(cat "$PP_HID_RT/token")
PP_MAIN_SOCK=$PP_SOCK
PP_MAIN_TOKEN=$PP_TOKEN
PP_MAIN_SVC_PID=$SVC_PID
PP_SOCK="$PP_HID_RT/context.sock"
PP_TOKEN="$PP_HID_RT/token"
SVC_PID=$PP_HID_PID
run_pp_host layout-hidden "$PP_DIR/hidden.txt" \
  --ppm-step-dir "$PP_DIR/layout-hidden-steps" --ppm "$PP_DIR/layout-hidden.ppm" \
  --width 800 --height 400
cat >"$PP_DIR/hidden-quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$PP_SOCK" --token-file "$PP_TOKEN" --role command \
  --session ses_pp_hidden_quit <"$PP_DIR/hidden-quit.jsonl" \
  >"$PP_DIR/hidden-quit.out" 2>"$PP_DIR/hidden-quit.err"
set +e
wait "$SVC_PID"
hid_rc=$?
set -e
if [ "$hid_rc" -ne 0 ]; then
  echo "test: 167 hidden service quit rc=$hid_rc" >&2
  exit 1
fi
[ ! -e "$PP_HID_RT/context.sock" ] && [ ! -e "$PP_HID_RT/token" ] || {
  echo "test: 167 hidden service cleanup incomplete" >&2
  exit 1
}
PP_SOCK=$PP_MAIN_SOCK
PP_TOKEN=$PP_MAIN_TOKEN
SVC_PID=$PP_MAIN_SVC_PID

PP_DIR="$PP_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.PP_DIR
function fail(m) { console.error('test: 167 layouts ' + m); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  pos += buf[pos] === 13 ? 2 : 1
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
function readOut(name) {
  return fs.readFileSync(dir + '/' + name + '.out', 'utf8').split('\n')
}
function panelOf(name, kind) {
  const lines = readOut(name).filter(l => l.startsWith('info host_prompt_panel ') &&
    l.includes('kind=' + (kind || 'compile') + ' '))
  if (!lines.length) fail(name + ' missing panel log')
  return { lines, panel: lines[lines.length - 1] }
}
function viewportOf(name) {
  const l = readOut(name).find(x => x.startsWith('info viewport ')) || ''
  const m = l.match(/line_h=(\d+) content_top=(\d+) status_top=(\d+) .*scale=(\d+) cell=([0-9.]+)/)
  const n = l.match(/ cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!n) fail(name + ' missing viewport metrics: ' + l)
  return { cols: +n[1], rows: +n[2], scale: +n[3], cell: +n[4],
           lineH: +n[5], contentTop: +n[6], statusTop: +n[7] }
}
function ink(im) {
  let n = 0
  const bg = px(im, 0, im.h - 1)
  for (let y = 0; y < im.h; y += 2)
    for (let x = 0; x < im.w; x += 2)
      if (!eq(px(im, x, y), bg)) n++
  return n
}
const themeSpecs = {
  'theme-dark': { theme: 'dark', fill: [ 8, 64, 72 ], header: [ 21, 65, 75 ],
                  kind: 'compile', titleRe: /Compile Command in / },
  'theme-light': { theme: 'light', fill: [ 232, 234, 216 ], header: [ 238, 232, 213 ],
                   kind: 'compile', titleRe: /Compile Command in / },
  'theme-moderndark': { theme: 'modern-dark', fill: [ 19, 41, 66 ], header: [ 39, 41, 45 ],
                        kind: 'compile', titleRe: /Compile Command in / },
  'theme-modernlight': { theme: 'modern-light', fill: [ 233, 239, 246 ], header: [ 234, 234, 234 ],
                         kind: 'compile', titleRe: /Compile Command in / },
  'layout-windowed': { theme: 'light', fill: [ 232, 234, 216 ], header: [ 238, 232, 213 ],
                       kind: 'compile', titleRe: /Compile Command in / },
}
for (const [name, spec] of Object.entries(themeSpecs)) {
  const vp = viewportOf(name)
  const { panel } = panelOf(name)
  if (!new RegExp(' theme=' + spec.theme + ' ').test(panel))
    fail(name + ' wrong theme: ' + panel)
  if (!/scale=1 /.test(panel)) fail(name + ' expected scale=1')
  if (!spec.titleRe.test(panel)) fail(name + ' title mismatch: ' + panel)
  if (!/header_rows=1 input_rows=1 /.test(panel)) fail(name + ' multi-row missing')
  if (field(panel, 'content_shift') !== 1 * vp.lineH ||
      field(panel, 'content_y') !== field(panel, 'y') + field(panel, 'h'))
    fail(name + ' content shift mismatch')
  const im = readPPM(dir + '/' + name + '.ppm')
  if (im.w !== 800 || im.h !== 400) fail(name + ' PPM dims ' + im.w + 'x' + im.h)
  const sx = field(panel, 'input_x') + field(panel, 'input_w') - 20
  const sy = field(panel, 'input_y') + Math.floor(vp.lineH / 2)
  if (!eq(px(im, sx, sy), spec.fill))
    fail(name + ' input fill pixel mismatch got ' + px(im, sx, sy) + ' want ' + spec.fill)
  const pscale = Number((panel.match(/ scale=(\d+) /) || [])[1] || 1)
  const hx = field(panel, 'x') + 2 * pscale
  const hy = field(panel, 'header_y') + Math.floor(vp.lineH / 2)
  if (!eq(px(im, hx, hy), spec.header))
    fail(name + ' header fill pixel mismatch got ' + px(im, hx, hy) + ' want ' + spec.header)
  if (ink(im) < 100) fail(name + ' PPM insufficient ink')
}

for (const [name, W, H] of [['layout-narrow', 320, 200], ['layout-tiny', 320, 110]]) {
  const vp = viewportOf(name)
  const { panel } = panelOf(name)
  const x = field(panel, 'x'), y = field(panel, 'y')
  const w = field(panel, 'w'), h = field(panel, 'h')
  const shiftRows = field(panel, 'content_shift') / vp.lineH
  const totalRows = field(panel, 'header_rows') + field(panel, 'input_rows') +
    field(panel, 'under_rows')
  const headerExtra = field(panel, 'header_rows')
    ? field(panel, 'input_y') - field(panel, 'header_y') - vp.lineH : 0
  if (!(field(panel, 'h') === totalRows * vp.lineH + headerExtra) ||
      !(shiftRows === totalRows - 1))
    fail(name + ' panel row partition mismatch: ' + panel)
  if (!(field(panel, 'input_rows') === 1)) fail(name + ' missing input row on small pane')
  if (!(x >= 0 && x + w <= W * vp.scale && y >= vp.contentTop &&
        y + h <= vp.statusTop && field(panel, 'content_y') <= vp.statusTop))
    fail(name + ' panel outside clipped pane/window: ' +
         [x, y, w, h, vp.contentTop, vp.statusTop].join(','))
  if (!(field(panel, 'content_rows') >= 1))
    fail(name + ' crushed buffer content rows')
  if (ink(readPPM(dir + '/' + name + '.ppm')) < 50)
    fail(name + ' PPM insufficient ink')
}

{
  const vp = viewportOf('layout-split')
  const { panel } = panelOf('layout-split')
  const lines = readOut('layout-split')
  const x = field(panel, 'x'), y = field(panel, 'y')
  const w = field(panel, 'w'), h = field(panel, 'h')
  const panes = lines.filter(l => l.startsWith('info service_pane '))
  if (!panes.length) fail('split missing service_pane logs')
  if (!lines.some(l => /^info script_step .*panes=2 /.test(l)))
    fail('split did not create two panes')
  if (!(w < 800 * vp.scale * 0.75 && w > 100))
    fail('split panel spans wrong width: ' + w)
  if (!/ pane=pane-\d+ /.test(panel)) fail('split panel missing owning pane id')
  const im = readPPM(dir + '/layout-split.ppm')
  const header = [ 21, 65, 75 ]
  let rowMatch = 0
  const headerRowY = y + vp.lineH - 1
  for (let xx = Math.ceil(x); xx < Math.floor(x + w); xx++)
    if (eq(px(im, xx, headerRowY), header)) rowMatch++
  if (rowMatch < w * 0.9)
    fail('split panel header missing in active pane width: ' + [rowMatch, w].join(','))
  if (ink(im) < 100) fail('split PPM insufficient ink')
  if (field(panel, 'content_shift') !== 1 * vp.lineH)
    fail('split panel content shift mismatch')
  // Non-active pane modeline/content remains at its own rectangle (panel does
  // not cover the sibling pane's area): panel x is not the full window origin.
  if (x <= 0 || x + w > 800 * vp.scale)
    fail('split panel geometry invalid: ' + [x, w].join(','))
}

{
  const vp = viewportOf('layout-hidden')
  const lines = readOut('layout-hidden')
  if (lines.some(l => l.startsWith('info host_tab_bar ')))
    fail('no-tab layout emitted host_tab_bar log')
  if (lines.some(l => /op=tab /.test(l)))
    fail('no-tab layout sent op=tab request')
  if (!lines.some(l => /^info service_pane .* y=0 .*active=1($| )/.test(l)))
    fail('no-tab pane did not start at y=0')
  const { panel } = panelOf('layout-hidden')
  if (!/ theme=dark / .test(panel)) fail('no-tab panel theme mismatch')
  if (field(panel, 'content_shift') !== 1 * vp.lineH)
    fail('no-tab panel content shift mismatch')
  const visiblePanel = panelOf('theme-dark').panel
  const hiddenY = field(panel, 'y'), visibleY = field(visiblePanel, 'y')
  if (hiddenY !== visibleY)
    fail('no-tab panel y differs from always-no-bar layout: ' +
         [hiddenY, visibleY, vp.lineH].join(','))
  if (ink(readPPM(dir + '/layout-hidden.ppm')) < 100)
    fail('no-tab PPM insufficient ink')
}

if (fs.existsSync(dir + '/layout-scale2.out')) {
  const vp = viewportOf('layout-scale2')
  const { panel } = panelOf('layout-scale2')
  if (vp.scale !== 2 || !/scale=2 /.test(panel))
    fail('scale2 panel geometry scale mismatch')
  if (!/title="Compile Command in /.test(panel))
    fail('scale2 panel title missing')
  const im = readPPM(dir + '/layout-scale2.ppm')
  if (im.w !== 1600 || im.h !== 800)
    fail('scale2 PPM dims ' + im.w + 'x' + im.h)
  if (ink(im) < 200) fail('scale2 PPM insufficient ink')
}
console.log('  theme/layout PPM parity (dark/light/modern/windowed/narrow/tiny/split/hidden/scale2) PASS')
NODE

# Output scale=2 second headless Weston parity.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$PP_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$PP_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    echo "test: 167 scale2 weston exited" >&2
    cat "$PP_DIR/weston-s2.log" >&2 || true
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || {
  echo "test: 167 scale2 weston socket missing" >&2
  cat "$PP_DIR/weston-s2.log" >&2 || true
  exit 1
}
PP_WL_DISPLAY=wayland-test-s2
export PP_WL_DISPLAY
run_pp_host layout-scale2 "$PP_DIR/theme.txt" \
  --ppm-step-dir "$PP_DIR/layout-scale2-steps" --ppm "$PP_DIR/layout-scale2.ppm" \
  --width 800 --height 400
unset PP_WL_DISPLAY
PP_DIR="$PP_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.PP_DIR
function fail(m) { console.error('test: 167 scale2 ' + m); process.exit(1) }
const vp = fs.readFileSync(dir + '/layout-scale2.out', 'utf8').split('\n')
  .find(l => l.startsWith('info viewport ')) || ''
if (!/scale=2 /.test(vp)) fail('scale2 viewport missing: ' + vp)
const panel = fs.readFileSync(dir + '/layout-scale2.out', 'utf8').split('\n')
  .filter(l => l.startsWith('info host_prompt_panel ') && l.includes('kind=compile ')).pop()
if (!panel) fail('scale2 panel log missing')
if (!/scale=2 /.test(panel)) fail('scale2 panel scale mismatch: ' + panel)
if (!/title="Compile Command in /.test(panel)) fail('scale2 title missing')
const b = fs.readFileSync(dir + '/layout-scale2.ppm')
let pos = 0
function tok() { while (pos < b.length && b[pos] <= 32) pos++; const s = pos; while (pos < b.length && b[pos] > 32) pos++; return b.toString('ascii', s, pos) }
if (tok() !== 'P6') fail('bad scale2 PPM')
const w = Number(tok()), h = Number(tok())
if (w !== 1600 || h !== 800) fail('scale2 PPM dims ' + w + 'x' + h)
let ink = 0
for (let i = pos + 3; i < b.length; i++) {
  if (b[i] !== b[pos + 3]) { ink++; break }
}
console.log('  scale2 panel viewport/geometry/PPM PASS')
NODE

# ---------- 7. y/n and goto-line inline-band compose/priority ------------
cat >"$PP_DIR/compose.txt" <<EOF
open-file $PP_WORK/a.txt 1 1
command run compile
text printf 'CANCEL' > cancel.txt
key Escape
open-dir $PP_WORK
dir reveal b.txt
key d
key n
open-file $PP_WORK/a.txt 1 1
key A-g l
text 5
key Enter
EOF
run_pp_host compose "$PP_DIR/compose.txt" \
  --ppm-step-dir "$PP_DIR/compose-steps" --ppm "$PP_DIR/compose.ppm" \
  --width 800 --height 400
PP_DIR="$PP_DIR" node - "$PP_DIR/compose.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 167 compose ' + m); process.exit(1) }
const panels = lines.filter(l => l.startsWith('info host_prompt_panel '))
const dialogs = lines.filter(l => l.startsWith('info host_prompt_dialog '))
const bands = lines.filter(l => l.startsWith('info host_prompt_band '))
if (!panels.some(l => l.includes('kind=compile ') && / header_rows=1 input_rows=1 / .test(l)))
  fail('compile panel missing before y/n/goto compose')
if (panels.some(l => /kind=(dir-delete-confirm|goto-line)\b/.test(l)))
  fail('y/n or goto-line rendered as prominent panel')
if (!dialogs.some(l => /^info host_prompt_dialog active=1 kind=dir-delete-confirm theme=dark .*inline=1 .*selected=yes selection=0 .*key_hints=y\/n\/c source=render$/.test(l)))
  fail('y/n inline dialog compose missing after panel cancel')
if (!bands.some(l => /^info host_prompt_band active=1 kind=goto-line inline=1 pane=.* content_shift=\d+ source=render$/.test(l)))
  fail('goto-line inline band compose missing after panel cancel')
if (!lines.some(l => /^info host_prompt active=1 kind=dir-delete-confirm .*event=cancel$/.test(l)))
  fail('y/n cancel after panel missing')
if (!lines.some(l => /^info host_goto_line action=jump line=5 /m.test(l)))
  fail('goto-line jump after panel missing')
// First panel frame differs from preceding buffer; after cancel y/n/goto frames
// still render (PPM ink/files exist).
for (const n of [1, 2, 3, 7, 8, 9, 10, 12]) {
  const f = process.env.PP_DIR + '/compose-steps/step-' +
    String(n).padStart(2, '0') + '.ppm'
  if (!fs.existsSync(f)) fail('missing compose PPM step ' + n)
  const st = fs.statSync(f)
  if (st.size < 1000) fail('empty compose PPM step ' + n)
}
console.log('  y/n + goto-line inline band compose assertions PASS')
NODE

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: 167 service died after host runs" >&2
  exit 1
}
if grep -aFq "$PP_TOKEN_VALUE" "$PP_DIR"/*.out "$PP_DIR"/*.err \
   "$PP_DIR"/svc.* "$PP_DIR"/*.ppm "$PP_STEPS"/*.ppm 2>/dev/null ||
   grep -aFq "$PP_HID_TOKEN_VALUE" "$PP_DIR"/*.out "$PP_DIR"/*.err \
     "$PP_DIR"/*.ppm 2>/dev/null; then
  echo "test: 167 capability token leaked into logs/PPM" >&2
  exit 1
fi
if find "$PP_WORK" -type f -exec grep -Fq "$PP_TOKEN_VALUE" {} + 2>/dev/null ||
   find "$PP_WORK" -type f -exec grep -Fq "$PP_HID_TOKEN_VALUE" {} + 2>/dev/null; then
  echo "test: 167 capability token leaked into workspace" >&2
  exit 1
fi

cat >"$PP_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$PP_SOCK" --token-file "$PP_TOKEN" --role command \
  --session ses_pp_quit <"$PP_DIR/quit.jsonl" \
  >"$PP_DIR/quit.out" 2>"$PP_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 167 service quit rc=$rc" >&2; exit 1; }
[ ! -e "$PP_SOCK" ] && [ ! -e "$PP_TOKEN" ] || {
  echo "test: 167 service cleanup incomplete" >&2; exit 1
}
echo "test: PASS prominent prompt panel (compile/editable kinds/geometry/PPM/history/pointer/security)"
