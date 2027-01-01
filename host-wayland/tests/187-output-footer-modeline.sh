#!/bin/sh
# shellcheck disable=SC1091
# weight: 7000 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 187. Todo 152: shell/compile (scib) output views render the busy/done
# footer as the last content line (Bred .shell-exit-w) plus modeline busy/exit
# indicator (.ml-busy): busy wave+BUSY+--clr-busy bg+cwd right, check+0,
# cross+code, skull+ERR safe message; rerun/interrupt transitions; footer
# content-end scroll/visibility/
# pointer/diagnostics; compile/runline/run-code/region; dark/light/modern/
# narrow/tiny/split/hidden-tab/windowed/scale2 PPM+geometry; partial/full
# redraw parity; token/secret non-leak.

M187="$TMP/outputfooter"
M187_WORK="$M187/work"
M187_GATE_THEME="$M187/gate.theme"
M187_GATE_LAYOUT="$M187/gate.layout"
M187_GATE_SPLIT="$M187/gate.split"
M187_GATE_MAIN="$M187/gate.main"
M187_FIXTURE="$M187/empty.events.jsonl"
mkdir -p "$M187_WORK/sub" "$M187_WORK/nox" "$M187/steps"
chmod 700 "$M187_WORK/nox"
printf 'alpha\n' >"$M187_WORK/sub/a.txt"
printf 'split-a\n' >"$M187_WORK/sub/split-a.txt"
printf 'package main\n' >"$M187_WORK/main.go"
cat >"$M187_WORK/lines.sh" <<'EOF'
printf 'run-line\n'
# comment line
printf 'selected-line\n'
printf 'region-line\n'
EOF
cat >"$M187_WORK/notes.md" <<'EOF'
before
```sh
printf 'run-code\n'
```
after
EOF
printf '{"type":"server.connected","data":{}}\n' >"$M187_FIXTURE"
M187_SECRET="M187_OUTPUT_SECRET_91c2"

start_m187_svc() {
  m_name=$1
  m_work=$2
  shift 2
  m_rt="$M187/runtime-$m_name"
  mkdir -p "$m_rt"
  chmod 700 "$m_rt"
  M187_SOCK="$m_rt/context.sock"
  M187_TOKEN="$m_rt/token"
  TRICH_SECRET_TOKEN="$M187_SECRET" API_KEY="$M187_SECRET" \
    "$GO_WRAPPER" --service socket --runtime-dir "$m_rt" --work "$m_work" \
    --context-id "ctx-host-187-$m_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 --opencode-fixture "$M187_FIXTURE" "$@" \
    >"$M187/svc-$m_name.out" 2>"$M187/svc-$m_name.err" &
  M187_SVC_PID=$!
  i=0
  while [ ! -S "$M187_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$M187_SVC_PID" 2>/dev/null; then
      echo "test: 187 service $m_name exited early" >&2
      cat "$M187/svc-$m_name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M187_SOCK" ] || {
    echo "test: 187 service $m_name socket missing" >&2
    cat "$M187/svc-$m_name.err" >&2 || true
    exit 1
  }
}

stop_m187_svc() {
  if [ -n "${M187_SVC_PID:-}" ]; then
    kill -TERM "$M187_SVC_PID" 2>/dev/null || true
    wait "$M187_SVC_PID" 2>/dev/null || true
    M187_SVC_PID=""
  fi
}

run_m187_host() {
  m_name=$1
  m_script=$2
  m_sock=$3
  m_token=$4
  shift 4
  mkdir -p "$M187/steps/$m_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${M187_WAYLAND:-wayland-test}" \
    timeout 75 "$BIN" --socket "$m_sock" --token-file "$m_token" \
    --role edit --work "${M187_HOST_WORK:-$M187_WORK}" --exit-after-ready \
    --script "$m_script" --ppm-step-dir "$M187/steps/$m_name" \
    --ppm "$M187/$m_name.ppm" "$@" \
    >"$M187/$m_name.out" 2>"$M187/$m_name.err"
  m_rc=$?
  set -e
  if [ "$m_rc" -ne 0 ]; then
    echo "test: 187 host $m_name exited $m_rc" >&2
    cat "$M187/$m_name.out" "$M187/$m_name.err" >&2 || true
    tail -30 "$M187"/svc-*.err 2>/dev/null >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M187/$m_name.err" || {
    echo "test: 187 host $m_name missing ready stage" >&2
    cat "$M187/$m_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$M187/$m_name.out"; then
    echo "test: 187 host $m_name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$M187/$m_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$M187/$m_name.out"; then
    echo "test: 187 host $m_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$M187/$m_name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Main service: shell busy/exit7/rerun/scroll/interrupt, compile,
# run-line/code/region, shell exit0 -----------------------------------------
start_m187_svc main "$M187_WORK"
MAIN_SOCK="$M187_SOCK"
MAIN_TOKEN="$M187_TOKEN"
MAIN_PID="$M187_SVC_PID"
M187_SVC_PID=""

cat >"$M187/main.txt" <<SCRIPT
command list
open-file sub/a.txt 1 1
command run shell command in buffer
text while [ ! -e "$M187_GATE_MAIN.5" ] && [ ! -e "$M187_GATE_MAIN.7" ]; do sleep 0.01; done; rm -f "$M187_GATE_MAIN.5" "$M187_GATE_MAIN.7"; printf 'start\n'; seq 1 60; printf 'main.go:1:1: error: boom\n'; exit 7
key Enter
shell-wait 5000
key g
shell-wait 5000
scroll 99
command run output scroll up
command run shell command in buffer
text sleep 5; exit 0
key Enter
command run shell interrupt
shell-wait 5000
command run compile
text while [ ! -e "$M187_GATE_MAIN.18" ]; do sleep 0.01; done; rm -f "$M187_GATE_MAIN.18"; printf 'compile-out\n'; exit 0
key Enter
shell-wait 5000
open-file ../lines.sh 1 1
command run run this line
shell-wait 5000
open-file notes.md 3 1
command run run this code in shell
shell-wait 5000
open-file lines.sh 2 1
run-region 2 4
shell-wait 5000
command run shell command in buffer
text while [ ! -e "$M187_GATE_MAIN.31" ]; do sleep 0.01; done; rm -f "$M187_GATE_MAIN.31"; exit 0
key Enter
shell-wait 5000
SCRIPT
arm_log_gates "$M187/main.out" \
  "5:$M187_GATE_MAIN.5" "7:$M187_GATE_MAIN.7" \
  "18:$M187_GATE_MAIN.18" "31:$M187_GATE_MAIN.31"
run_m187_host main "$M187/main.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
  --width 800 --height 400 --theme dark
wait_log_gate

M187_DIR="$M187" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M187_DIR
const lines = Fs.readFileSync(dir + '/main.out', 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { footers: [], modelines: [], outputs: [], panes: [], reqs: [],
           prompts: [], cmds: [], lists: [], lines: [] }
}
function fail(m) { console.error('test: 187 main ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
  else if (line.startsWith('info host_modeline ')) pending.modelines.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_command kind=')) pending.cmds.push(line)
  else if (line.startsWith('info host_command_list ')) pending.lists.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line }
    pending = blank()
  }
}
function st(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function kv(line, key) {
  const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
function kvs(line, key) {
  const m = line.match(new RegExp(' ' + key + '="([^"]*)"'))
  return m ? m[1] : ''
}
function kvt(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
function footerFor(n, pred) {
  const list = st(n).footers.filter(pred || (() => true))
  if (!list.length) fail('step ' + n + ' missing host_output_footer')
  return list[list.length - 1]
}
function modelineFor(n, pane) {
  const l = st(n).modelines.find(x => kvt(x, 'pane') === pane &&
                                      / source=modeline$/.test(x))
  if (!l) fail('step ' + n + ' missing modeline for ' + pane)
  return l
}
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad ppm ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function countColor(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function countNotColor(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (!eq(px(im, x, y), color)) n++
  return n
}
const BG_DARK = [ 0, 43, 54 ]
const BUSY_DARK = [ 8, 64, 72 ]
const TEXT_EMPH_DARK = [ 253, 246, 227 ]

// step 1: unchanged command metadata for output mode.
one(st(1).lists, / host_command_list .* name="rerun command" key="g" contexts=service .*modes=output$/, 'rerun command list')
one(st(1).lists, / host_command_list .* name="shell interrupt" key="" contexts=service .*modes=output$/, 'interrupt command list')
one(st(1).lists, / host_command_list .* name="output scroll down" key="Space" contexts=service .*modes=output$/, 'output scroll list')

// step 5: running shell footer BUSY/wave/busy bg/cwd right + modeline busy.
const fBusy = footerFor(5, l => / state=busy /.test(l))
if (!/ running=1 exit_code=- status=running error="" footer_visible=1 /.test(fBusy))
  fail('busy footer metadata wrong: ' + fBusy)
if (!/ footer_bg=1 footer_icon=wave footer_text="BUSY" /.test(fBusy))
  fail('busy footer text/icon/bg wrong: ' + fBusy)
if (!/ modeline_busy="busy" /.test(fBusy))
  fail('busy modeline text wrong: ' + fBusy)
const busyPane = kvt(fBusy, 'pane')
const busyView = kvt(fBusy, 'view')
if (!busyView || busyView === '-') fail('busy view id missing')
const busyMl = modelineFor(5, busyPane)
const pX = kv(busyMl, 'pane_x'), pY = kv(busyMl, 'pane_y')
const pW = kv(busyMl, 'pane_w'), pH = kv(busyMl, 'pane_h')
const rowY = kv(busyMl, 'row_y'), closeX = kv(busyMl, 'close_x')
const fY = kv(fBusy, 'footer_y'), fH = kv(fBusy, 'footer_h')
if (!(fH > 0)) fail('busy footer height missing')
if (!(fY >= pY && fY + fH <= pY + pH))
  fail('footer outside pane: ' + fBusy)
if (fY + fH >= pY + pH)
  fail('short-output footer unexpectedly pinned to pane bottom: ' +
       fY + '+' + fH + ' vs ' + (pY + pH))
if (fY < pY + rowY + kv(busyMl, 'row_h'))
  fail('footer overlaps modeline: ' + fBusy)
const cwdX = kv(fBusy, 'cwd_x'), cwdW = kv(fBusy, 'cwd_w')
const tX = kv(fBusy, 'text_x'), tW = kv(fBusy, 'text_w')
if (!(cwdW > 0 && cwdX > tX + tW + 2 && cwdX + cwdW <= pX + pW))
  fail('cwd right alignment wrong: ' + fBusy)
if (!/ cwd="[^"]*\/work\/sub"/.test(fBusy))
  fail('cwd path wrong/leaked: ' + fBusy)
if (!/ cwd_cols=[1-9]/.test(fBusy)) fail('cwd cols missing: ' + fBusy)
const bX = kv(fBusy, 'busy_x'), bW = kv(fBusy, 'busy_w')
const bY = kv(fBusy, 'busy_y'), bH = kv(fBusy, 'busy_h')
if (!(bW > 0 && bH > 0 && bY === rowY && bX >= pX &&
      bX + bW <= (kv(busyMl, 'close_present') === 1 ? closeX : pX + pW)))
  fail('modeline busy geometry wrong: ' + fBusy + ' / ' + busyMl)
// PPM busy background fills inner footer width, including far-right edge
// (short output has no vertical scrollbar), with visible icon/text/cwd ink.
const busyIm = readPPM(dir + '/steps/main/step-05.ppm')
const scale = Number((Fs.readFileSync(dir + '/main.out', 'utf8')
  .match(/^info viewport cols=\d+ rows=\d+ scale=(\d+)/m) || [])[1]) || 1
const sampleX = Math.max(tX + tW + 4, pX + 8)
const sampleY = fY + Math.floor(fH / 2)
const gx = sampleX * scale, gy = sampleY * scale
const rightX = pX + pW - 2
if (!eq(px(busyIm, gx, gy), BUSY_DARK) || !eq(px(busyIm, rightX * scale, gy), BUSY_DARK))
  fail('busy bg color/pixel at footer gap/right edge wrong: ' +
       JSON.stringify([ px(busyIm, gx, gy), px(busyIm, rightX * scale, gy) ]))
if (countNotColor(busyIm, BUSY_DARK, kv(fBusy, 'icon_x') * scale,
                  fY * scale, (kv(fBusy, 'icon_x') + kv(fBusy, 'icon_w')) * scale,
                  (fY + fH) * scale) <= 0)
  fail('busy wave icon has no visible ink')
if (countNotColor(busyIm, BUSY_DARK, tX * scale, fY * scale,
                  (tX + tW) * scale, (fY + fH) * scale) <= 0)
  fail('busy footer text has no visible ink')
if (countNotColor(busyIm, BUSY_DARK, cwdX * scale, fY * scale,
                  (cwdX + cwdW) * scale, (fY + fH) * scale) <= 0)
  fail('busy footer cwd has no visible ink')

// step 6: sticky tail follow keeps long streamed output at the content end,
// where the trailing footer is visible; exit 7 + modeline exit 7, no stale
// busy bg.
const fExit7 = footerFor(6, l => / state=exit /.test(l))
if (!/ running=0 exit_code=7 status=exited error="" footer_visible=1 /.test(fExit7))
  fail('exit7 follow-end metadata wrong: ' + fExit7)
if (!/ footer_bg=0 footer_icon=cross footer_text="7" /.test(fExit7))
  fail('exit7 footer content wrong: ' + fExit7)
if (!/ modeline_busy="exit 7" /.test(fExit7))
  fail('exit7 modeline text wrong: ' + fExit7)
const exitIm = readPPM(dir + '/steps/main/step-06.ppm')
if (countColor(exitIm, BUSY_DARK, pX * scale,
               (pY + kv(busyMl, 'row_h')) * scale,
               (pX + pW) * scale, (pY + pH) * scale) !== 0)
  fail('busy bg pixels remain after exit7')

// step 7/8: rerun returns to busy then exit 7 on same view.
const fRerunBusy = footerFor(7, l => / state=busy /.test(l))
if (kvt(fRerunBusy, 'view') !== busyView ||
    !/ modeline_busy="busy" /.test(fRerunBusy))
  fail('rerun busy transition wrong: ' + fRerunBusy)
if (!/op=shell-run .*"action":"rerun".*"view":"/.test(st(7).reqs.join('\n')))
  fail('rerun request missing')
const fRerunExit = footerFor(8, l => / state=exit /.test(l) && / exit_code=7 /.test(l))
if (!/ modeline_busy="exit 7" /.test(fRerunExit) ||
    !/ footer_visible=1 /.test(fRerunExit))
  fail('rerun exit7 transition wrong: ' + fRerunExit)

// step 9/10: scrolling to the content end shows the footer after the last
// output line; scrolling back up moves it out of view (not pinned chrome).
one([ st(9).line ], / active_kind=output /, 'content-end scroll keeps output active')
const endPane = st(9).panes[st(9).panes.length - 1] || ''
const endFirst = kv(endPane, 'first_line')
if (!(endFirst > 0)) fail('content-end scroll did not move output: ' + endPane)
const fEnd = footerFor(9, l => / state=exit /.test(l))
if (!/ running=0 exit_code=7 status=exited error="" footer_visible=1 /.test(fEnd) ||
    !/ footer_bg=0 footer_icon=cross footer_text="7" /.test(fEnd) ||
    !/ modeline_busy="exit 7" /.test(fEnd))
  fail('content-end exit7 footer wrong: ' + fEnd)
const endY = kv(fEnd, 'footer_y'), endH = kv(fEnd, 'footer_h')
if (!(endY > fY && endH > 0)) fail('content-end footer position wrong: ' + fEnd)
const endIm = readPPM(dir + '/steps/main/step-09.ppm')
if (countNotColor(endIm, BG_DARK, kv(fEnd, 'icon_x') * scale,
                  endY * scale,
                  (kv(fEnd, 'icon_x') + kv(fEnd, 'icon_w')) * scale,
                  (endY + endH) * scale) <= 0)
  fail('content-end exit7 cross icon has no ink')
if (countColor(endIm, BUSY_DARK, pX * scale, endY * scale,
               (pX + pW) * scale, (endY + endH) * scale) !== 0)
  fail('content-end exit7 footer painted busy bg')
const fUp = footerFor(10, l => / state=exit /.test(l))
if (!/ footer_visible=0 /.test(fUp))
  fail('scrolling up should move content-end footer out of view: ' + fUp)
const upPane = st(10).panes[st(10).panes.length - 1] || ''
if (!(kv(upPane, 'first_line') < endFirst))
  fail('scroll up did not move above content end')

// step 13/15: interrupt transitions busy -> exit -1 cross -1 / exit -1.
const fIntBusy = footerFor(13, l => / state=busy /.test(l))
if (!/ footer_icon=wave footer_text="BUSY" /.test(fIntBusy))
  fail('interrupt busy step wrong: ' + fIntBusy)
const fInterrupt = footerFor(15, l => / state=exit /.test(l) && / exit_code=-1 /.test(l))
if (!/ running=0 exit_code=-1 status=interrupted error="" footer_visible=1 /.test(fInterrupt) ||
    !/ footer_bg=0 footer_icon=cross footer_text="-1" /.test(fInterrupt) ||
    !/ modeline_busy="exit -1" /.test(fInterrupt))
  fail('interrupt exit -1 footer/modeline wrong: ' + fInterrupt)

// step 18/19: compile output busy then exit 0 check+0/modeline exit 0.
const fCompileBusy = footerFor(18, l => / kind=compile /.test(l) && / state=busy /.test(l))
if (!/ footer_bg=1 footer_icon=wave footer_text="BUSY" /.test(fCompileBusy) ||
    !/ modeline_busy="busy" /.test(fCompileBusy))
  fail('compile busy footer wrong: ' + fCompileBusy)
const fCompile = footerFor(19, l => / kind=compile /.test(l) && / state=exit /.test(l))
if (!/ running=0 exit_code=0 status=exited error="" footer_visible=1 /.test(fCompile) ||
    !/ footer_bg=0 footer_icon=check footer_text="0" /.test(fCompile) ||
    !/ modeline_busy="exit 0" /.test(fCompile))
  fail('compile exit0 footer wrong: ' + fCompile)
one(st(19).modelines, / surface=output .* mode_key=compile mode_name=Compile .* source=modeline$/, 'compile modeline mode')

// steps 22/25/28: run-line, run-code, run-region output all show footer/modeline.
for (const [ n, desc ] of [ [ 22, 'run-line' ], [ 25, 'run-code' ], [ 28, 'run-region' ] ]) {
  const f = footerFor(n, l => / state=exit /.test(l) && / exit_code=0 /.test(l))
  if (!/ footer_bg=0 footer_icon=check footer_text="0" /.test(f) ||
      !/ modeline_busy="exit 0" /.test(f))
    fail(desc + ' exit0 footer/modeline wrong: ' + f)
}

// steps 31/32: shell exit 0 final busy/exit and no stale busy bg.
const fLastBusy = footerFor(31, l => / state=busy /.test(l))
if (!/ footer_bg=1 footer_icon=wave footer_text="BUSY" /.test(fLastBusy) ||
    !/ modeline_busy="busy" /.test(fLastBusy))
  fail('final shell busy footer wrong: ' + fLastBusy)
const fLastExit = footerFor(32, l => / state=exit /.test(l) && / exit_code=0 /.test(l))
if (!/ footer_bg=0 footer_icon=check footer_text="0" /.test(fLastExit) ||
    !/ modeline_busy="exit 0" /.test(fLastExit))
  fail('final shell exit0 footer wrong: ' + fLastExit)
const lastPane = kvt(fLastExit, 'pane')
const lastView = kvt(fLastExit, 'view')
const lastMl = modelineFor(32, lastPane)
const lastIm = readPPM(dir + '/steps/main/step-32.ppm')
const lx = kv(fLastExit, 'text_x') + kv(fLastExit, 'text_w') + 8
const ly = kv(fLastExit, 'footer_y') + Math.floor(kv(fLastExit, 'footer_h') / 2)
const lastPx = px(lastIm, lx * scale, ly * scale)
if (!eq(lastPx, BG_DARK))
  fail('final exit0 footer background wrong got=' + JSON.stringify(lastPx) +
       ' at=' + lx + ',' + ly + ' footer_y=' + kv(fLastExit, 'footer_y') +
       ' footer_h=' + kv(fLastExit, 'footer_h') + ' footer=' + fLastExit +
       ' modeline=' + lastMl)
const outMeta = st(5).outputs.concat(st(6).outputs).join('\n')
if (!/ service_output .*kind=output surface=shell .*diagnostic_count=1 /.test(outMeta))
  fail('output diagnostic metadata changed')

// Dynamically compute footer/content click coordinates for the pointer step.
const footerClickX = (kv(lastMl, 'pane_x') + kv(lastMl, 'pane_w') / 2) / scale
const footerClickY = (kv(fLastExit, 'footer_y') + kv(fLastExit, 'footer_h') / 2) / scale
const contentClickX = (kv(lastMl, 'pane_x') + 4 + 4) / scale
const contentClickY = (kv(lastMl, 'pane_y') + kv(lastMl, 'row_h') * 1.5) / scale
Fs.writeFileSync(dir + '/click.txt', [
  'click-at ' + footerClickX.toFixed(3) + ' ' + footerClickY.toFixed(3),
  'click-at ' + contentClickX.toFixed(3) + ' ' + contentClickY.toFixed(3),
  'key C-h',
  'key k',
  'key g',
].join('\n') + '\n')
Fs.writeFileSync(dir + '/main-meta.json', JSON.stringify({
  busyPane, busyView, lastPane, lastView, scale,
}, null, 2))
console.log('  main shell busy/exit/rerun/scroll/interrupt/compile/runline footers PASS')
NODE

# ---- 2. Pointer footer click no-op + content click + describe-key ---------
run_m187_host click "$M187/click.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
  --width 800 --height 400 --theme dark
M187_DIR="$M187" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M187_DIR
const meta = JSON.parse(Fs.readFileSync(dir + '/main-meta.json', 'utf8'))
const lines = Fs.readFileSync(dir + '/click.out', 'utf8').split('\n')
const steps = []
let pending = { footers: [], outputs: [], lines: [], descs: [], pointers: [] }
for (const line of lines) {
  if (line.startsWith('info host_output_footer_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_output ')) pending.outputs.push(line)
  else if (line.startsWith('info describe_key ')) pending.descs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line }
    pending = { footers: [], outputs: [], lines: [], descs: [], pointers: [] }
  }
}
function fail(m) { console.error('test: 187 click ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list))
}
one(steps[1].pointers, new RegExp('^info host_output_footer_pointer action=noop pane=' + meta.lastPane + ' view=' + meta.lastView + ' source=pointer$'), 'footer click noop log')
none(steps[1].outputs, /action=cursor/, 'footer click no cursor line')
one(steps[2].outputs, new RegExp('^info host_output action=cursor view=' + meta.lastView + ' line=[0-9]+$'), 'content click cursor line')
none(steps[2].pointers, /host_output_footer_pointer/, 'content click no footer noop')
// describe-key on output mode key g captures rerun command without changing view.
if (!steps[5] || !steps[5].descs.some(l => /describe_key key="g" command="rerun command" desc="Rerun focused shell\/compile command" context="service" mode=output found=1$/.test(l)))
  fail('describe-key g on output mode wrong: ' + JSON.stringify(steps[5] ? steps[5].descs : null))
console.log('  footer pointer no-op/content click/describe-key PASS')
NODE

# ---- 3. Theme matrix: dark/light/modern-dark/modern-light busy bg + exit0 -
cat >"$M187/theme.txt" <<SCRIPT
open-file $M187_WORK/sub/a.txt 1 1
command run shell command in buffer
text while [ ! -e "$M187_GATE_THEME" ]; do sleep 0.01; done; rm -f "$M187_GATE_THEME"; printf 'theme'; exit 0
key Enter
shell-wait 5000
SCRIPT
for m_theme in dark light modern-dark modern-light; do
  m_name="theme-$m_theme"
  arm_log_gate "$M187/$m_name.out" "$M187_GATE_THEME" '^info script_step index=4 '
  run_m187_host "$m_name" "$M187/theme.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
    --width 800 --height 400 --theme "$m_theme"
  wait_log_gate
done

M187_DIR="$M187" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M187_DIR
const themes = {
  dark: { bg: [0, 43, 54], busy: [8, 64, 72] },
  light: { bg: [253, 246, 227], busy: [232, 234, 216] },
  'modern-dark': { bg: [13, 17, 23], busy: [19, 41, 66] },
  'modern-light': { bg: [255, 255, 255], busy: [233, 239, 246] },
}
function fail(m) { console.error('test: 187 theme ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function kv(line, key) { const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function kvs(line, key) { const m = line.match(new RegExp(' ' + key + '="([^"]*)"')); return m ? m[1] : '' }
for (const name of Object.keys(themes)) {
  const out = Fs.readFileSync(dir + '/theme-' + name + '.out', 'utf8').split('\n')
  const vm = out.find(l => l.startsWith('info viewport ')) || ''
  const scale = Number((vm.match(/scale=(\d+)/) || [])[1]) || 1
  const footers = out.filter(l => l.startsWith('info host_output_footer '))
  const busy = footers.find(l => / state=busy /.test(l))
  const exit0 = footers.find(l => / state=exit /.test(l) && / exit_code=0 /.test(l))
  if (!busy || !exit0) fail(name + ' missing busy/exit0 footer logs')
  if (!/ footer_bg=1 footer_icon=wave footer_text="BUSY" /.test(busy) ||
      !/ modeline_busy="busy" /.test(busy))
    fail(name + ' busy footer log wrong: ' + busy)
  if (!/ footer_bg=0 footer_icon=check footer_text="0" /.test(exit0) ||
      !/ modeline_busy="exit 0" /.test(exit0))
    fail(name + ' exit0 footer log wrong: ' + exit0)
  const fY = kv(busy, 'footer_y'), fH = kv(busy, 'footer_h')
  const tX = kv(busy, 'text_x'), tW = kv(busy, 'text_w')
  const sampleX = tX + tW + 8
  const sampleY = fY + Math.floor(fH / 2)
  const busyIm = readPPM(dir + '/steps/theme-' + name + '/step-04.ppm')
  const exitIm = readPPM(dir + '/steps/theme-' + name + '/step-05.ppm')
  const bg = themes[name].bg, busyC = themes[name].busy
  if (!eq(px(busyIm, sampleX * scale, sampleY * scale), busyC))
    fail(name + ' busy bg PPM wrong: ' + JSON.stringify(px(busyIm, sampleX * scale, sampleY * scale)) +
         ' want ' + JSON.stringify(busyC))
  if (!eq(px(exitIm, sampleX * scale, sampleY * scale), bg))
    fail(name + ' exit0 bg PPM wrong: ' + JSON.stringify(px(exitIm, sampleX * scale, sampleY * scale)) +
         ' want ' + JSON.stringify(bg))
  if (!kvs(exit0, 'cwd_visible').length) fail(name + ' cwd missing')
}
console.log('  dark/light/modern-dark/modern-light busy bg + exit0 PPM PASS')
NODE

# ---- 4. Narrow/tiny/split/windowed using visible-bar main service ----------
cat >"$M187/layout.txt" <<SCRIPT
open-file $M187_WORK/sub/a.txt 1 1
command run shell command in buffer
text while [ ! -e "$M187_GATE_LAYOUT" ]; do sleep 0.01; done; rm -f "$M187_GATE_LAYOUT"; printf 'layout'; exit 0
key Enter
shell-wait 5000
SCRIPT
arm_log_gate "$M187/narrow.out" "$M187_GATE_LAYOUT" '^info script_step index=4 '
run_m187_host narrow "$M187/layout.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
  --width 320 --height 200 --theme dark
wait_log_gate
arm_log_gate "$M187/tiny.out" "$M187_GATE_LAYOUT" '^info script_step index=4 '
run_m187_host tiny "$M187/layout.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
  --width 220 --height 80 --theme dark
wait_log_gate
cat >"$M187/split.txt" <<SCRIPT
open-file $M187_WORK/sub/a.txt 1 1
command run shell command in buffer
text while [ ! -e "$M187_GATE_SPLIT" ]; do sleep 0.01; done; rm -f "$M187_GATE_SPLIT"; printf 'split'; exit 0
key Enter
shell-wait 5000
open-file $M187_WORK/sub/split-a.txt 1 1 split vertical
SCRIPT
arm_log_gate "$M187/split.out" "$M187_GATE_SPLIT" '^info script_step index=4 '
run_m187_host split "$M187/split.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
  --width 800 --height 400 --theme dark
wait_log_gate
arm_log_gate "$M187/windowed.out" "$M187_GATE_LAYOUT" '^info script_step index=4 '
run_m187_host windowed "$M187/layout.txt" "$MAIN_SOCK" "$MAIN_TOKEN" \
  --width 800 --height 400 --theme dark --windowed-view
wait_log_gate

# Hidden tab bar fresh service (startup Dir hidden live area).
start_m187_svc hidden "$M187_WORK"
HIDDEN_SOCK="$M187_SOCK"
HIDDEN_TOKEN="$M187_TOKEN"
HIDDEN_PID="$M187_SVC_PID"
M187_SVC_PID=""
arm_log_gate "$M187/hidden.out" "$M187_GATE_LAYOUT" '^info script_step index=4 '
run_m187_host hidden "$M187/layout.txt" "$HIDDEN_SOCK" "$HIDDEN_TOKEN" \
  --width 800 --height 400 --theme dark
wait_log_gate

M187_DIR="$M187" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M187_DIR
function fail(m) { console.error('test: 187 layout ' + m); process.exit(1) }
function kv(line, key) { const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function kvt(line, key) { const m = line.match(new RegExp(' ' + key + '=([^ ]+)')); return m ? m[1] : '' }
for (const name of [ 'narrow', 'tiny', 'split', 'windowed', 'hidden' ]) {
  const out = Fs.readFileSync(dir + '/' + name + '.out', 'utf8')
  const lines = out.split('\n')
  const footers = lines.filter(l => l.startsWith('info host_output_footer '))
  const busy = footers.filter(l => / state=busy /.test(l)).pop()
  const exit0 = footers.filter(l => / state=exit /.test(l) && / exit_code=0 /.test(l)).pop()
  if (!exit0) fail(name + ' missing output footer log')
  if (!/ footer_bg=0 footer_icon=check footer_text="0" /.test(exit0) ||
      !/ modeline_busy="exit 0" /.test(exit0))
    fail(name + ' exit0 footer wrong: ' + exit0)
  if (name !== 'tiny' && (!busy || !/ footer_bg=1 footer_icon=wave footer_text="BUSY" /.test(busy) ||
      !/ modeline_busy="busy" /.test(busy)))
    fail(name + ' busy footer wrong: ' + (busy || 'missing'))
  const pane = kvt(exit0, 'pane')
  const ml = lines.filter(l => l.startsWith('info host_modeline ') &&
    kvt(l, 'pane') === pane &&
    / surface=output .* source=modeline$/.test(l)).pop()
  if (!ml) fail(name + ' output modeline missing for ' + pane)
  const px0 = kv(ml, 'pane_x'), py0 = kv(ml, 'pane_y')
  const pw = kv(ml, 'pane_w'), ph = kv(ml, 'pane_h')
  const fy = kv(exit0, 'footer_y'), fh = kv(exit0, 'footer_h')
  const vis = / footer_visible=1 /.test(exit0) ? 1 : 0
  if (vis) {
    if (!(fh > 0) || fy + fh > py0 + ph + 0.01 || fy < py0)
      fail(name + ' footer geometry out of pane: ' + exit0)
    const cx = kv(exit0, 'cwd_x'), cw = kv(exit0, 'cwd_w')
    if (cw > 0 && (cx < px0 || cx + cw > px0 + pw + 0.01))
      fail(name + ' cwd overflowing pane: ' + exit0)
    const bx = kv(exit0, 'busy_x'), bw = kv(exit0, 'busy_w')
    if (bw > 0 && (bx < px0 || bx + bw > px0 + pw + 0.01))
      fail(name + ' modeline busy overflowing pane: ' + exit0)
    const dx = kv(ml, 'dir_x'), dw = kv(ml, 'dir_w')
    if (dw > 0 && bw > 0 && bx - (dx + dw) < 8)
      fail(name + ' modeline dir/exit pad missing: dir=' + dx + '+' + dw +
        ' busy=' + bx + ' ml=' + ml + ' exit=' + exit0)
  } else if (name !== 'tiny') {
    fail(name + ' footer unexpectedly hidden: ' + exit0)
  }
  if (name === 'narrow') {
    if (!/ cwd_visible="[^"]*…/.test(exit0) && !/ cwd_cols=\d+/.test(exit0))
      fail('narrow cwd truncation missing: ' + exit0)
  }
  if (name === 'split') {
    const panes = lines.filter(l => l.startsWith('info service_pane ')).length
    if (panes < 2) fail('split did not create 2 panes')
    if (!(pw < 760)) {
      fail('split output pane not narrowed: pane_w=' + pw + ' pane=' + pane + ' exit0=' + exit0 + ' ml=' + ml)
    }
  }
  if (name === 'hidden') {
    if (lines.some(l => /tab_bar_hidden=/.test(l) || /op=tab /.test(l)))
      fail('no-tab output run emitted tab fields/requests')
  }
  if (name === 'windowed') {
    if (!out.includes('service_window mode=windowed'))
      fail('windowed mode logs missing')
  }
}
const tinyOut = Fs.readFileSync(dir + '/tiny.out', 'utf8')
if (!tinyOut.includes('info host_output_footer '))
  fail('tiny output pane missing footer status log')
console.log('  narrow/tiny/split/windowed/no-tab footer geometry PASS')
NODE

# ---- 5. Scale=2 private headless Weston ------------------------------------
S2_RT="$M187/wl-s2"
mkdir -p "$S2_RT"
chmod 700 "$S2_RT"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$S2_RT" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m187s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M187/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$S2_RT" weston \
    --backend=headless-backend.so --socket=wayland-test-m187s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M187/weston-s2.log" >/dev/null 2>&1 &
fi
S2_PID=$!
i=0
while [ ! -S "$S2_RT/wayland-test-m187s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S2_RT/wayland-test-m187s2" ] || {
  echo "test: 187 scale2 weston socket missing" >&2
  cat "$M187/weston-s2.log" >&2 || true
  kill -TERM -"$S2_PID" 2>/dev/null || true
  kill -KILL -"$S2_PID" 2>/dev/null || true
  exit 1
}
arm_log_gate "$M187/scale2.out" "$M187_GATE_LAYOUT" '^info script_step index=4 '
set +e
XDG_RUNTIME_DIR="$S2_RT" WAYLAND_DISPLAY=wayland-test-m187s2 \
  timeout 45 "$BIN" --socket "$MAIN_SOCK" --token-file "$MAIN_TOKEN" \
  --role edit --work "$M187_WORK" --width 400 --height 200 --theme dark \
  --exit-after-ready --script "$M187/layout.txt" \
  --ppm-step-dir "$M187/steps/scale2" --ppm "$M187/scale2.ppm" \
  >"$M187/scale2.out" 2>"$M187/scale2.err"
S2_RC=$?
set -e
wait_log_gate
kill -TERM -"$S2_PID" 2>/dev/null || true
i=0
while kill -0 "$S2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do sleep 0.02; i=$((i + 1)); done
kill -KILL -"$S2_PID" 2>/dev/null || true
wait "$S2_PID" 2>/dev/null || true
[ "$S2_RC" -eq 0 ] || {
  echo "test: 187 scale2 host exited $S2_RC" >&2
  cat "$M187/scale2.out" "$M187/scale2.err" >&2 || true
  exit 1
}
grep -q '^info surface=.*scale=2' "$M187/scale2.out" || {
  echo "test: 187 scale2 surface scale evidence missing" >&2
  grep 'info surface=' "$M187/scale2.out" >&2 || true
  exit 1
}
grep -q '^info host_output_footer .*footer_visible=1 .*footer_bg=1 .*modeline_busy="busy"' \
  "$M187/scale2.out" || {
  echo "test: 187 scale2 busy footer log missing" >&2
  grep '^info host_output_footer ' "$M187/scale2.out" >&2 | tail -5 || true
  exit 1
}
grep -q '^info host_output_footer .*footer_visible=1 .*footer_bg=0 .*modeline_busy="exit 0"' \
  "$M187/scale2.out" || {
  echo "test: 187 scale2 exit0 footer log missing" >&2
  exit 1
}
check_ppm_ink "$M187/scale2.ppm" 800 400 100
echo "  scale2 busy/exit footer/modeline geometry+PPM PASS"

# ---- 6. Spawn/error state: skull + ERR safe msg + modeline exit err --------
chmod 700 "$M187_WORK/nox"
printf 'nox\n' >"$M187_WORK/nox/a.txt"
start_m187_svc error "$M187_WORK"
ERR_SOCK="$M187_SOCK"
ERR_TOKEN="$M187_TOKEN"
ERR_PID="$M187_SVC_PID"
M187_SVC_PID=""
cat >"$M187/err-open.txt" <<'SCRIPT'
open-file nox/a.txt 1 1
SCRIPT
run_m187_host err-open "$M187/err-open.txt" "$ERR_SOCK" "$ERR_TOKEN" \
  --width 800 --height 400 --theme dark
chmod 000 "$M187_WORK/nox"
cat >"$M187/err-run.txt" <<'SCRIPT'
command run shell command in buffer
text echo never
key Enter
shell-wait 5000
SCRIPT
run_m187_host error "$M187/err-run.txt" "$ERR_SOCK" "$ERR_TOKEN" \
  --width 800 --height 400 --theme dark
chmod 700 "$M187_WORK/nox"
M187_DIR="$M187" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M187_DIR
const text = Fs.readFileSync(dir + '/error.out', 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: 187 error ' + m); process.exit(1) }
const footers = lines.filter(l => l.startsWith('info host_output_footer '))
const err = footers.find(l => / state=error /.test(l))
if (!err) fail('missing error footer log: ' + JSON.stringify(footers.slice(-5)))
if (!/ running=0 exit_code=- status=error error="[^"]+" footer_visible=1 /.test(err))
  fail('error metadata wrong: ' + err)
if (!/ footer_bg=0 footer_icon=skull footer_text="ERR [^"]+" /.test(err))
  fail('error footer content wrong: ' + err)
{
  const em = err.match(/ error="([^"]*)" /)
  const fm = err.match(/ footer_text="([^"]*)" /)
  if (!em || !fm || fm[1] !== 'ERR ' + em[1])
    fail('error footer ERR message mismatch: ' + err)
}
if (!/ modeline_busy="exit err" /.test(err))
  fail('error modeline text wrong: ' + err)
const scale = Number((text.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+)/m) || [])[1]) || 1
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function kv(line, key) { const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function countNot(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++)
    if (!eq(px(im, x, y), color)) n++
  return n
}
function countEq(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++)
    if (eq(px(im, x, y), color)) n++
  return n
}
const im = readPPM(dir + '/error.ppm')
const fY = kv(err, 'footer_y'), fH = kv(err, 'footer_h')
const ix = kv(err, 'icon_x'), iw = kv(err, 'icon_w')
const tx = kv(err, 'text_x'), tw = kv(err, 'text_w')
const bg = [0, 43, 54]
if (countEq(im, [8, 64, 72], 0, fY * scale, im.w, (fY + fH) * scale) !== 0)
  fail('error footer painted busy bg')
if (countNot(im, bg, ix * scale, fY * scale, (ix + iw) * scale, (fY + fH) * scale) <= 0)
  fail('error skull icon has no ink')
if (countNot(im, bg, tx * scale, fY * scale, (tx + tw) * scale, (fY + fH) * scale) <= 0)
  fail('error text has no ink')
console.log('  spawn error skull+ERR/modeline exit err PASS')
NODE

# ---- 7. Partial vs full redraw parity with output status transitions -------
start_parity_svc() {
  p_name=$1
  p_rt="$M187/parity-runtime-$p_name"
  mkdir -p "$p_rt"
  chmod 700 "$p_rt"
  M187_SOCK="$p_rt/context.sock"
  M187_TOKEN="$p_rt/token"
  "$GO_WRAPPER" --service socket --runtime-dir "$p_rt" --work "$M187_WORK" \
    --context-id "ctx-host-187-parity-$p_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 --opencode-fixture "$M187_FIXTURE" \
    >"$M187/svc-parity-$p_name.out" 2>"$M187/svc-parity-$p_name.err" &
  M187_SVC_PID=$!
  i=0
  while [ ! -S "$M187_SOCK" ] && [ "$i" -lt 500 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M187_SOCK" ] || {
    echo "test: 187 parity $p_name service missing" >&2
    cat "$M187/svc-parity-$p_name.err" >&2 || true
    exit 1
  }
  PARITY_SOCK="$M187_SOCK"
  PARITY_TOKEN="$M187_TOKEN"
}
cat >"$M187/parity.txt" <<'SCRIPT'
open-file sub/a.txt 1 1
command run shell command in buffer
text sleep 0.3; printf 'parity\n'; exit 0
key Enter
shell-wait 5000
key g
shell-wait 5000
SCRIPT
start_parity_svc partial
run_m187_host parity-partial "$M187/parity.txt" "$PARITY_SOCK" "$PARITY_TOKEN" \
  --width 800 --height 360 --theme dark
stop_m187_svc
start_parity_svc full
run_m187_host parity-full "$M187/parity.txt" "$PARITY_SOCK" "$PARITY_TOKEN" \
  --width 800 --height 360 --theme dark --full-redraw
stop_m187_svc
grep -q '^info redraw .*full=0 ' "$M187/parity-partial.out" || {
  echo "test: 187 partial redraw never used" >&2
  grep '^info redraw' "$M187/parity-partial.out" >&2 || true
  exit 1
}
if grep -q '^info redraw .*full=0 ' "$M187/parity-full.out"; then
  echo "test: 187 --full-redraw emitted partial" >&2
  exit 1
fi
for ppm in "$M187"/steps/parity-partial/step-*.ppm; do
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$M187/steps/parity-full/$base"; then
    echo "test: 187 partial/full PPM differs: $base" >&2
    exit 1
  fi
done
if ! grep -q '^info host_output_footer .*state=busy .*footer_bg=1 ' "$M187/parity-partial.out" ||
   ! grep -q '^info host_output_footer .*state=exit .*exit_code=0 .*footer_bg=0 ' "$M187/parity-partial.out"; then
  echo "test: 187 parity footer state evidence missing" >&2
  exit 1
fi
echo "  partial/full output footer/modeline redraw parity PASS"

# ---- 8. Token/secret non-leak + cleanup ------------------------------------
MAIN_TOKEN_VALUE=$(cat "$MAIN_TOKEN" 2>/dev/null || true)
HIDDEN_TOKEN_VALUE=$(cat "$HIDDEN_TOKEN" 2>/dev/null || true)
ERR_TOKEN_VALUE=$(cat "$ERR_TOKEN" 2>/dev/null || true)
for tok in "$MAIN_TOKEN_VALUE" "$HIDDEN_TOKEN_VALUE" "$ERR_TOKEN_VALUE"; do
  if [ -z "$tok" ]; then
    echo "test: 187 capability token missing before leak check" >&2
    exit 1
  fi
done
for pid in "$MAIN_PID" "${HIDDEN_PID:-}" "${ERR_PID:-}" "${M187_SVC_PID:-}"; do
  if [ -n "$pid" ]; then
    kill -TERM "$pid" 2>/dev/null || true
  fi
done
for pid in "$MAIN_PID" "${HIDDEN_PID:-}" "${ERR_PID:-}" "${M187_SVC_PID:-}"; do
  if [ -n "$pid" ]; then
    wait "$pid" 2>/dev/null || true
  fi
done
FILES=$(find "$M187" -type f ! -path '*/runtime-*/*' ! -path '*/parity-runtime-*/*' \
  ! -path '*/wl-s2/*' -print0 2>/dev/null)
LEAKS=$(printf '%s' "$FILES" | xargs -0 -r grep -l -aF "$M187_SECRET" 2>/dev/null || true)
if [ -n "$LEAKS" ]; then
  echo "test: 187 secret leaked into files: $LEAKS" >&2
  exit 1
fi
for tok in "$MAIN_TOKEN_VALUE" "$HIDDEN_TOKEN_VALUE" "$ERR_TOKEN_VALUE"; do
  TOKEN_LEAKS=$(printf '%s' "$FILES" | xargs -0 -r grep -l -aF "$tok" 2>/dev/null || true)
  if [ -n "$TOKEN_LEAKS" ]; then
    echo "test: 187 capability token leaked into files: $TOKEN_LEAKS" >&2
    exit 1
  fi
done
echo "test: PASS output footer/modeline busy/exit/error (todo 152)"
