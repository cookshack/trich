#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 203. Code transcript UI polish:
# - selected Code rows no longer paint a per-row background highlight (rows
#   still select for action chips/metadata/keys; a meta row with no actions
#   keeps identical pixels when selected);
# - Code date/model metadata rows render at 0.9x buffer font like Bred;
# - user/assistant message background highlights wrap their content width
#   (short messages get compact boxes); role borders are 3px and text padding
#   is symmetric;
# - visual UI text selection drags Code user/status text and A-w copies it;
# - hovering a Code message date shows a Bred-style bottom-left overlay
#   tooltip (fill + text-colour border + padding) with the full local date,
#   rather than expanding/changing the date inline, and switches the pointer
#   to the help-arrow cursor; hovering the clickable model label shows its
#   canonical command ("set code model") instead; leaving hides it and
#   restores the exact frame; partial redraw matches --full-redraw;
# - the Code modeline ⚡ agent control keeps its bolt closer to the agent label
#   than to the docker link at Bred-like 1.5 line-height / 22px font.
C203_DIR="$TMP/code203"
C203_RUNTIME="$C203_DIR/runtime"
C203_WORK="$C203_DIR/work"
C203_SOCK="$C203_RUNTIME/context.sock"
C203_TOKEN="$C203_RUNTIME/token"
C203_FIXTURE="$C203_DIR/code-meta.events.jsonl"
C203_STEPS="$C203_DIR/steps"
C203_P_STEPS="$C203_DIR/psteps"
C203_P_FULL_STEPS="$C203_DIR/psteps-full"
mkdir -p "$C203_RUNTIME" "$C203_WORK" "$C203_STEPS" \
         "$C203_P_STEPS" "$C203_P_FULL_STEPS"
chmod 700 "$C203_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$C203_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$C203_WORK/notes.txt"
# Deterministic idle Code session fixture: one user turn + assistant reply,
# fixed created timestamps, and a selected model so user-meta/agent and
# text-meta/date+model rows all render deterministically.
cat >"$C203_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Meta tooltip","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":"Fix the parser bug"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}
{"type":"session.model.selected","data":{"sessionID":"ses_main","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Assistant reply"}}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0},"created":1700000000001}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0,"text":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"},"created":1700000000001}
{"type":"session.step.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","tokens":{"input":1000,"output":200,"reasoning":50,"cache":{"read":300,"write":50}}},"created":1700000000001}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C203_RUNTIME" \
  --work "$C203_WORK" --context-id ctx-host-code203 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C203_FIXTURE" \
  >"$C203_DIR/svc.out" 2>"$C203_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C203_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 203 service exited early" >&2
    cat "$C203_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C203_SOCK" ] || {
  echo "test: 203 service socket missing" >&2
  cat "$C203_DIR/svc.err" >&2 || true
  exit 1
}
C203_TOKEN_VALUE=$(cat "$C203_TOKEN")

run_c203_host() {
  name=$1
  out=$2
  steps=$3
  script=$4
  shift 4
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$C203_SOCK" --token-file "$C203_TOKEN" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$steps" --ppm "$out" --width 800 --height 400 \
    --no-syntax "$@" >"$C203_DIR/$name.out" 2>"$C203_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 203 host $name exited $rc" >&2
    cat "$C203_DIR/$name.out" "$C203_DIR/$name.err" >&2 || true
    exit 1
  fi
  if grep -q 'response_ok=0' "$C203_DIR/$name.out"; then
    echo "test: 203 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$C203_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q 'frame_parity_mismatch' "$C203_DIR/$name.out"; then
    echo "test: 203 host $name frame parity mismatch" >&2
    grep -n 'frame_parity_mismatch' "$C203_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe active pane/viewport geometry, then generate pointer/select script.
# Rows: 0 user, 1 user-meta (⚡build + date), 2 text, 3 text-meta (date +
# model `claude-sonnet-4:high`), then the second 100-column assistant text
# wraps into N rows (pane cols - 5), its text-meta footer, status last; fixed
# created 1700000000000.
cat >"$C203_DIR/probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C203_SOCK" --token-file "$C203_TOKEN" --role edit \
  --exit-after-ready --script "$C203_DIR/probe.txt" \
  --ppm "$C203_DIR/probe.ppm" --width 800 --height 400 --no-syntax \
  >"$C203_DIR/probe.out" 2>"$C203_DIR/probe.err"
prc=$?
set -e
if [ "$prc" -ne 0 ]; then
  echo "test: 203 probe host exited $prc" >&2
  cat "$C203_DIR/probe.out" "$C203_DIR/probe.err" >&2 || true
  exit 1
fi
node - "$C203_DIR/probe.out" "$C203_DIR/script.txt" "$C203_DIR/parity.txt" "$C203_DIR/geom.json" "$C203_DIR/update.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('203 probe missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('203 probe missing active pane geometry')
const px = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const mlm = text.match(/^info host_modeline .* row_h=(\d+)/m)
const mlExtra = mlm ? Math.max(0, Number(mlm[1]) - lineH) : 0
const contentTopY = top + (py + hasChrome) * lineH + mlExtra
const margin = 0 * scale
// Code transcript text inset: box inset 2 + role border 3 + inner pad 8.
const textX0 = margin + px * cell + 21 * scale
const textX1 = margin + (px + pcols) * cell
// Code transcript text right edge keeps the 8px pane pad inside the pane
// edge (plus the scrollbar gutter when present); message boxes mirror the
// left 10px box inset (2px inside the pane pad).
const boxRight = textX1 - 10 * scale
const metaScale = 0.9
const dateW = 8 * cell * metaScale
const rowY = (row) => (contentTopY + (row + 0.5) * lineH) / scale
const physX = (x) => x / scale
const f = (n) => n.toFixed(3)
const assistantDate = physX(textX0 + dateW * 0.5)
const modelStart = textX0 + dateW + 2 * cell
const assistantModel = physX(modelStart + 2 * cell)
const assistantText = physX(textX0 + 4 * cell)
// user-meta line is right aligned: "⚡build  HHhMM:SS" = 16 columns, inside
// the same role-border/inner-pad right padding as user message text.
const userLineW = 16 * cell * metaScale
const right = boxRight - (3 + 8) * scale
let userTx = right - userLineW
if (userTx < textX0) userTx = textX0
const userAgent = physX(userTx + 2 * cell * metaScale)
const userDate = physX(userTx + (8 + 4) * cell * metaScale)
const hoverLine = 'pointer-move ' + f(assistantDate) + ' ' + f(rowY(3))
// Visual selection coordinates: user message row 0 ("Fix the parser bug")
// and the centered under-bar model name on the status row.
const x0PxS = Math.round(margin + px * cell)
const userTextRightS = Math.round(boxRight - (3 + 8) * scale)
const userTextStartS = userTextRightS - 18 * cell
const userDragX0 = physX(userTextStartS + 0.5 * cell)
const userDragX1 = physX(userTextRightS - 0.5 * cell)
const statusRowIndexS = 5 + Math.ceil(100 / Math.max(4, pcols - 5))
const statusModelX0S = Math.round(x0PxS + (textX1 - x0PxS) / 2 - 10 * cell)
const statusModelX1S = Math.round(statusModelX0S + 20 * cell)
const statusModelDragX0 = physX(statusModelX0S + 0.2 * cell)
const statusModelDragX1 = physX(statusModelX1S - 0.2 * cell)
const statusDragY = physX(contentTopY + (statusRowIndexS + 0.5) * lineH)
fs.writeFileSync(process.argv[3], [
  'focus ses_main',
  'pointer-move 10 10',
  hoverLine,
  'pointer-move ' + f(assistantModel) + ' ' + f(rowY(3)),
  'pointer-move ' + f(assistantText) + ' ' + f(rowY(2)),
  'pointer-move ' + f(userAgent) + ' ' + f(rowY(1)),
  'pointer-move ' + f(userDate) + ' ' + f(rowY(1)),
  'pointer-leave',
  'code-row select part:msg_1:text:0:meta',
  hoverLine,
  'cursor-probe ' + f(assistantDate) + ' ' + f(rowY(3)),
  'cursor-probe ' + f(assistantModel) + ' ' + f(rowY(3)),
  'cursor-probe ' + f(assistantText) + ' ' + f(rowY(2)),
  'cursor-probe ' + f(userDate) + ' ' + f(rowY(1)),
  'drag-at ' + f(userDragX0) + ' ' + f(rowY(0)) + ' ' + f(userDragX1) + ' ' + f(rowY(0)),
  'key A-w',
  'drag-at ' + f(statusModelDragX0) + ' ' + f(statusDragY) + ' ' + f(statusModelDragX1) + ' ' + f(statusDragY),
  'pointer-leave',
  'key C-g',
].join('\n') + '\n')
fs.writeFileSync(process.argv[4], [
  'focus ses_main',
  'pointer-move 10 10',
  hoverLine,
  'pointer-leave',
  hoverLine,
].join('\n') + '\n')
// A service view update (here code-row select of a no-visual-effect row)
// must not clear an in-progress or completed visual selection while dragging
// or copying live Code/UI text.
fs.writeFileSync(process.argv[6], [
  'focus ses_main',
  'pointer-move 10 10',
  'pointer-down ' + f(userDragX0) + ' ' + f(rowY(0)),
  'pointer-move ' + f(userDragX1) + ' ' + f(rowY(0)),
  'code-row select 0',
  'pointer-up ' + f(userDragX1) + ' ' + f(rowY(0)),
  'code-row select 1',
  'key A-w',
  'key C-g',
].join('\n') + '\n')
const x0Px = Math.round(margin + px * cell)
const userBorderX1 = Math.round(boxRight)
const userBorderX0 = Math.round(userBorderX1 - 3 * scale)
const userTextRight = Math.round(userBorderX1 - (3 + 8) * scale)
// Content-sized boxes: user prompt is 18 cols, assistant reply is 15 cols.
const userBgLeft = Math.round(userBorderX1 - 19 * scale - 18 * cell)
const assistantBgRight = Math.round(textX0 + 15 * cell + 8 * scale)
// Long assistant response wraps at wrap width = pane cols - 5 (100 x cells).
const wrapW = Math.max(4, pcols - 5)
const longRows = Math.ceil(100 / wrapW)
const statusRowIndex = 5 + longRows
const longBgRight = Math.min(Math.round(textX0 + wrapW * cell + 8 * scale),
                             Math.round(boxRight))
// Status-row model is centred in the pane ("claude-sonnet-4:high" = 20 cols).
const statusModelX0 = Math.round(x0Px + (textX1 - x0Px) / 2 - 10 * cell)
const statusModelX1 = Math.round(statusModelX0 + 20 * cell)
fs.writeFileSync(process.argv[5], JSON.stringify({
  cell, lineH, scale, hasChrome,
  textX0, textX1, boxRight,
  x0Px, userBgLeft, assistantBgRight,
  wrapW, longRows, longBgRight,
  modelineRowY0: Math.round(top + py * lineH),
  modelineRowY1: Math.round(top + (py + 1) * lineH),
  statusModelX0, statusModelX1,
  userRowY0: Math.round(contentTopY),
  userRowY1: Math.round(top + (py + hasChrome + 1) * lineH),
  userMetaRowY0: Math.round(top + (py + hasChrome + 1) * lineH),
  userMetaRowY1: Math.round(top + (py + hasChrome + 2) * lineH),
  assistantRowY0: Math.round(top + (py + hasChrome + 2) * lineH),
  assistantRowY1: Math.round(top + (py + hasChrome + 3) * lineH),
  assistantMetaRowY0: Math.round(top + (py + hasChrome + 3) * lineH),
  assistantMetaRowY1: Math.round(top + (py + hasChrome + 4) * lineH),
  longRowY0: Math.round(top + (py + hasChrome + 4) * lineH),
  statusRowY0: Math.round(top + (py + hasChrome + statusRowIndex) * lineH),
  statusRowY1: Math.round(top + (py + hasChrome + statusRowIndex + 1) * lineH),
  userBorderX0, userBorderX1, userTextRight,
  tokenX0: Math.round(textX1 - scale - 9 * cell),
  tokenX1: Math.round(textX1 - scale),
  versionX0: Math.round(textX1 - scale - 9 * cell - 8 * scale - 5 * cell),
  versionX1: Math.round(textX1 - scale - 9 * cell - 8 * scale),
  modelX0: Math.round(modelStart),
  modelX1: Math.round(modelStart + 8 * cell),
}) + '\n')
NODE

run_c203_host main "$C203_DIR/main.ppm" "$C203_STEPS" "$C203_DIR/script.txt" --verify-frame-parity
run_c203_host pnormal "$C203_DIR/pnormal.ppm" "$C203_P_STEPS" "$C203_DIR/parity.txt" --verify-frame-parity
run_c203_host pfull "$C203_DIR/pfull.ppm" "$C203_P_FULL_STEPS" "$C203_DIR/parity.txt" --verify-frame-parity --full-redraw

for f in "$C203_P_STEPS"/step-*.ppm; do
  base=$(basename "$f")
  if ! cmp -s "$f" "$C203_P_FULL_STEPS/$base"; then
    echo "test: 203 partial/full PPM differs: $base" >&2
    exit 1
  fi
done
if grep -q '^info redraw .*full=0 ' "$C203_DIR/pfull.out"; then
  echo "test: 203 --full-redraw emitted partial redraw" >&2
  exit 1
fi

# 203b. Code modeline agent spacing at Bred-like 1.5 line-height / 22px font:
# the ⚡ bolt stays closer to its own agent label than to the docker link on
# its left (the one-cell bolt advance must not reserve the vector icon slot).
cat >"$C203_DIR/spacing.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C203_SOCK" --token-file "$C203_TOKEN" --role edit \
  --exit-after-ready --script "$C203_DIR/spacing.txt" \
  --ppm "$C203_DIR/spacing.ppm" --width 800 --height 400 \
  --size 22 --line-height 1.5 --no-syntax \
  >"$C203_DIR/spacing.out" 2>"$C203_DIR/spacing.err"
node - "$C203_DIR/spacing.out" "$C203_DIR/spacing.ppm" <<'NODE'
const fs = require('fs')
const [ outFile, ppmFile ] = process.argv.slice(2)
function fail(msg) { console.error('test: 203 spacing ' + msg); process.exit(1) }
const text = fs.readFileSync(outFile, 'utf8')
const ml = text.match(/^info host_modeline surface=code .*row_y=(\d+) row_h=(\d+)/m)
if (!ml) fail('missing Code modeline geometry log')
const rowY0 = Number(ml[1]), rowY1 = rowY0 + Number(ml[2])
const d = fs.readFileSync(ppmFile)
if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM')
let pos = 3
const tok = () => {
  while (pos < d.length && /\s/.test(String.fromCharCode(d[pos]))) pos++
  const s = pos
  while (pos < d.length && !/\s/.test(String.fromCharCode(d[pos]))) pos++
  return d.toString('ascii', s, pos)
}
const w = Number(tok()), h = Number(tok()), max = Number(tok())
if (max !== 255) fail('bad PPM max')
pos++
const data = d.subarray(pos)
if (data.length !== w * h * 3) fail('bad PPM payload')
const at = (x, y) => {
  const i = (y * w + x) * 3
  return [ data[i], data[i + 1], data[i + 2] ]
}
const redCols = [], emphCols = []
for (let x = 0; x < w; x++) {
  let red = false, emph = false
  for (let y = rowY0; y < rowY1; y++) {
    const p = at(x, y)
    if (p[0] > p[1] + 30 && p[0] > p[2] + 30) red = true
    if (p[0] > 120 && p[1] > 120 && p[2] > 120) emph = true
  }
  if (red) redCols.push(x)
  if (emph) emphCols.push(x)
}
const runs = (cols) => {
  const out = []
  for (const x of cols) {
    if (out.length && x === out[out.length - 1][1] + 1) out[out.length - 1][1] = x
    else out.push([ x, x ])
  }
  return out
}
const redRuns = runs(redCols)
const emphRuns = runs(emphCols)
if (redRuns.length < 2) fail('missing agent bolt/label ink: ' + JSON.stringify(redRuns))
const bolt = redRuns[0], label = redRuns[1]
const docker = emphRuns.filter(r => r[1] < bolt[0]).pop()
if (!docker) fail('missing docker label ink left of agent control')
const dockerGap = bolt[0] - docker[1] - 1
const labelGap = label[0] - bolt[1] - 1
if (labelGap < 0 || labelGap >= dockerGap)
  fail('bolt is not closer to agent label than docker name: ' +
       JSON.stringify({ dockerRight: docker[1], bolt, label, dockerGap, labelGap }))
console.log('  Code modeline bolt/label spacing PASS (dockerGap=' + dockerGap +
            ' labelGap=' + labelGap + ')')
NODE

node - "$C203_DIR/main.out" "$C203_STEPS" "$C203_DIR/geom.json" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, geomFile ] = process.argv.slice(2)
const geom = JSON.parse(fs.readFileSync(geomFile, 'utf8'))
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const steps = {}
let pending = { tooltips: [], rrows: [], cursors: [], visuals: [], clips: [] }
for (const line of lines) {
  if (line.startsWith('info host_tooltip ')) pending.tooltips.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info visual_selection ')) pending.visuals.push(line)
  else if (line.startsWith('info clipboard ')) pending.clips.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { tooltips: [], rrows: [], cursors: [], visuals: [], clips: [] }
    }
  }
}
function fail(msg) { console.error('test: 203 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
for (let n = 1; n <= 19; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
const pad = (n) => String(n).padStart(2, '0')
const dt = new Date(1700000000000)
const fullDate = dt.getFullYear() + '-' + pad(dt.getMonth() + 1) + '-' + pad(dt.getDate()) +
  ' ' + pad(dt.getHours()) + ':' + pad(dt.getMinutes()) + ':' + pad(dt.getSeconds())
// Step 2 baseline has no tooltip; step 3 hovers only the assistant timestamp
// text span and shows the full local date in the bottom-left overlay.
if (step(2).tooltips.length)
  fail('baseline pointer unexpectedly showed a tooltip: ' + JSON.stringify(step(2).tooltips))
one(step(3).tooltips,
  new RegExp('^info host_tooltip visible=1 kind=date text="' + fullDate +
             '" x=0 y=\\d+ w=\\d+ h=\\d+ text_x=\\d+ text_y=\\d+ text_w=\\d+ text_h=\\d+ border=1 pad=8 font_px=16 scale=1 source=hover$'),
  'step 3 assistant date hover tooltip')
const tipLine = step(3).tooltips.find(l => /^info host_tooltip visible=1 /.test(l))
const tm = tipLine.match(/x=(\d+) y=(\d+) w=(\d+) h=(\d+) text_x=(\d+) text_y=(\d+) text_w=(\d+) text_h=(\d+) border=(\d+) pad=(\d+) font_px=(\d+)/)
if (!tm) fail('step 3 tooltip fields unparsable: ' + tipLine)
const tipX = Number(tm[1]), tipY = Number(tm[2]), tipW = Number(tm[3]), tipH = Number(tm[4])
if (tipX !== 0 || tipY + tipH !== 400 || tipH < 30 || tipW < 120)
  fail('step 3 tooltip not bottom-left overlay: ' + tipLine)
if (Number(tm[5]) !== 9 || Number(tm[6]) !== tipY + 9 || Number(tm[7]) <= 0 ||
    Number(tm[8]) !== 19 || Number(tm[9]) !== 1 || Number(tm[10]) !== 8 ||
    Number(tm[11]) !== 16)
  fail('step 3 tooltip padding/border/font mismatch: ' + tipLine)
// Step 4 hovers the clickable model name on the same meta row: the Bred-style
// command hover replaces the date with the command the click will run.
one(step(4).tooltips,
  /^info host_tooltip visible=1 kind=command text="set code model" /,
  'step 4 model hover shows command tooltip')
// Step 5 assistant text row is not clickable: hides the command tooltip.
one(step(5).tooltips,
  /^info host_tooltip visible=0 kind=command text="" x=0 y=0 w=0 h=0 text_x=0 text_y=0 text_w=0 text_h=0 border=0 pad=0 font_px=0 scale=1 source=hover$/,
  'step 5 non-clickable text hides command tooltip')
// Step 6 user-meta agent text is not clickable, so no tooltip events appear.
if (step(6).tooltips.length)
  fail('step 6 user-meta agent text hover showed tooltip: ' + JSON.stringify(step(6).tooltips))
// Step 7 hovers the user-meta date span: tooltip shows again.
one(step(7).tooltips,
  new RegExp('^info host_tooltip visible=1 kind=date text="' + fullDate + '" '),
  'step 7 user date hover tooltip')
// Step 8 pointer-leave hides the tooltip.
one(step(8).tooltips,
  /^info host_tooltip visible=0 kind=date text="" x=0 y=0 w=0 h=0 text_x=0 text_y=0 text_w=0 text_h=0 border=0 pad=0 font_px=0 scale=1 source=hover$/,
  'step 8 tooltip hide')
// Step 9 selects the action-less assistant meta row: selection response is
// logged and the frame stays byte-identical (no selected-row background).
one(step(9).rrows,
  /action=select row=3 row_id=part:msg_1:text:0:meta row_kind=text-meta/,
  'step 9 meta row select')
if (step(9).tooltips.length)
  fail('step 9 selection unexpectedly logged tooltip: ' + JSON.stringify(step(9).tooltips))
// Step 10 hovers the assistant date again.
one(step(10).tooltips,
  new RegExp('^info host_tooltip visible=1 kind=date text="' + fullDate + '" '),
  'step 10 hover again')
// Bred [data-hover] date tooltip uses the help arrow cursor; the assistant
// model label is clickable (hand), while ordinary transcript rows stay
// default (never the hand).
one(step(11).cursors, /^info host_cursor kind=help .* source=probe /,
  'step 11 assistant date tooltip cursor help')
one(step(12).cursors, /^info host_cursor kind=pointer .* source=probe /,
  'step 12 Code model meta cursor pointer')
one(step(13).cursors, /^info host_cursor kind=default .* source=probe /,
  'step 13 Code text cursor default')
one(step(14).cursors, /^info host_cursor kind=help .* source=probe /,
  'step 14 user date tooltip cursor help')
// Visual UI text selection covers Code transcript/status text; drag does not
// trigger Code row selection, A-w copies the selected text, C-g clears it.
one(step(15).visuals,
  /^info visual_selection action=select source=pointer reason=drag bytes=18 lines=1 truncated=0 text="Fix the parser bug"$/,
  'step 15 Code user message visual selection')
if (step(15).rrows.some(l => /action=select /.test(l)))
  fail('step 15 visual drag unexpectedly selected a Code row: ' + JSON.stringify(step(15).rrows))
one(step(16).clips, /^info clipboard action=copy source=key ok=1 bytes=18$/,
  'step 16 visual A-w clipboard copy')
one(step(16).visuals,
  /^info visual_selection action=copy source=key key=A-w ok=1 bytes=18 lines=1 truncated=0 text="Fix the parser bug"$/,
  'step 16 visual copy log')
one(step(17).visuals,
  /^info visual_selection action=select source=pointer reason=drag bytes=20 lines=1 truncated=0 text="claude-sonnet-4:high"$/,
  'step 17 Code status model visual selection')
one(step(19).visuals, /^info visual_selection action=clear reason=key$/,
  'step 19 C-g clears visual selection')

function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM magic ' + file)
  let pos = 3
  const tok = () => {
    while (pos < d.length && /\s/.test(String.fromCharCode(d[pos]))) pos++
    const s = pos
    while (pos < d.length && !/\s/.test(String.fromCharCode(d[pos]))) pos++
    return d.toString('ascii', s, pos)
  }
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  pos++
  const data = d.subarray(pos)
  if (data.length !== w * h * 3) fail('bad PPM payload ' + file)
  return { w, h, data }
}
const baseline = readPPM(Path.join(stepsDir, 'step-02.ppm'))
const hover = readPPM(Path.join(stepsDir, 'step-03.ppm'))
const modelHover = readPPM(Path.join(stepsDir, 'step-04.ppm'))
const agentHover = readPPM(Path.join(stepsDir, 'step-06.ppm'))
const userDateHover = readPPM(Path.join(stepsDir, 'step-07.ppm'))
const leaves = readPPM(Path.join(stepsDir, 'step-08.ppm'))
const selected = readPPM(Path.join(stepsDir, 'step-09.ppm'))
const hoverAgain = readPPM(Path.join(stepsDir, 'step-10.ppm'))
const userVisual = readPPM(Path.join(stepsDir, 'step-15.ppm'))
const statusVisual = readPPM(Path.join(stepsDir, 'step-17.ppm'))
const visualCleared = readPPM(Path.join(stepsDir, 'step-19.ppm'))
if (Buffer.compare(baseline.data, leaves.data) !== 0)
  fail('pointer-leave did not restore baseline frame')
if (Buffer.compare(baseline.data, selected.data) !== 0)
  fail('selecting an action-less Code meta row changed the frame (highlighted-line bg not removed)')
if (Buffer.compare(baseline.data, modelHover.data) === 0)
  fail('clickable model hover did not show command tooltip frame')
if (Buffer.compare(baseline.data, agentHover.data) !== 0)
  fail('non-clickable agent text hover changed frame')
if (Buffer.compare(hover.data, hoverAgain.data) !== 0)
  fail('re-hovering assistant date after selection did not restore same frame')
if (Buffer.compare(baseline.data, userDateHover.data) === 0)
  fail('user-meta date hover did not show tooltip frame')
if (Buffer.compare(baseline.data, userVisual.data) === 0 ||
    Buffer.compare(baseline.data, statusVisual.data) === 0)
  fail('visual text selection did not highlight selected Code UI text')
if (Buffer.compare(baseline.data, visualCleared.data) !== 0)
  fail('C-g did not clear visual selection highlight frame')

// Hover changes only the bottom overlay box, never the meta row above it
// (the date must not expand/change inline). Check pixel bounds/colors too.
const at = (im, x, y) => {
  const i = (y * im.w + x) * 3
  return [im.data[i], im.data[i + 1], im.data[i + 2]]
}
const same = (a, b) => a[0] === b[0] && a[1] === b[1] && a[2] === b[2]
const textPrimary = [ 0x93, 0xa1, 0xa1 ]   // Solarized dark --clr-text / border/text
const statusBg = [ 0x15, 0x41, 0x4b ]      // Solarized dark --clr-fill
let diffCount = 0
for (let y = 0; y < hover.h; y++) {
  for (let x = 0; x < hover.w; x++) {
    if (!same(at(baseline, x, y), at(hover, x, y))) {
      diffCount++
      if (y < tipY || y >= tipY + tipH || x < tipX || x >= tipX + tipW)
        fail('tooltip frame diff outside bottom overlay at ' + x + ',' + y)
    }
  }
}
if (diffCount < 500) fail('hover tooltip frame diff too small: ' + diffCount)
if (!same(at(hover, 10, 399), textPrimary) ||
    !same(at(hover, 0, 380), textPrimary) ||
    !same(at(hover, 10, 365), statusBg))
  fail('tooltip border/background colors mismatch: bottom=' +
       JSON.stringify(at(hover, 10, 399)) + ' left=' +
       JSON.stringify(at(hover, 0, 380)) + ' fill=' +
       JSON.stringify(at(hover, 10, 365)))
let innerTextInk = 0
for (let y = tipY + 9; y < tipY + tipH - 9; y++)
  for (let x = 9; x < tipW - 9; x++)
    if (same(at(hover, x, y), textPrimary)) innerTextInk++
if (innerTextInk < 30) fail('tooltip inner text ink missing: ' + innerTextInk)

// Assistant text-meta row 3 must actually render its model name beyond the
// date span, proving the model-hover step 4 was over real non-date text.
// Bred colours agent/model identifiers with --clr-nb3 (Solarized red #dc322f).
const nb3 = [ 0xdc, 0x32, 0x2f ]
let modelInk = 0, modelNb3 = 0
for (let y = geom.assistantMetaRowY0; y < geom.assistantMetaRowY1; y++)
  for (let x = geom.modelX0; x < geom.modelX1; x++) {
    const p = at(baseline, x, y)
    if (!(p[0] === 0 && p[1] === 43 && p[2] === 54)) modelInk++
    if (same(p, nb3)) modelNb3++
  }
if (modelInk < 10) fail('model text ink missing on assistant text-meta row: ' + modelInk)
if (modelNb3 < 10)
  fail('assistant meta model is not nb3 red: nb3=' + modelNb3 + ' ink=' + modelInk)
// Code modeline agent control ("⚡build") uses nb3 too.
let modelineNb3 = 0
if (geom.hasChrome) {
  for (let y = geom.modelineRowY0; y < geom.modelineRowY1; y++)
    for (let x = geom.x0Px; x < geom.textX1; x++)
      if (same(at(baseline, x, y), nb3)) modelineNb3++
  if (modelineNb3 < 10)
    fail('Code modeline agent name is not nb3 red: nb3=' + modelineNb3)
}
// Under-bar status model name uses nb3 red.
let statusModelNb3 = 0
for (let y = geom.statusRowY0; y < geom.statusRowY1; y++)
  for (let x = geom.statusModelX0; x < geom.statusModelX1; x++)
    if (same(at(baseline, x, y), nb3)) statusModelNb3++
if (statusModelNb3 < 10)
  fail('Code status model name is not nb3 red: nb3=' + statusModelNb3)
// Bottom-right token/context strip uses step tokens (1000+200+50+300+50=1600)
// and the fixture model catalog context limit (claude-sonnet-4 = 200000).
if (!/^info host_code_tokens .* tokens=1600 context_limit=200000 text="T:1600 1%"/m.test(
      fs.readFileSync(outFile, 'utf8')))
  fail('missing/failed host_code_tokens context strip evidence')

// User-meta row 1 renders "⚡build  HHhMM:SS" at 0.9x buffer font like Bred:
// total ink width is clearly below a full-size 16-character cell run.
const cell = geom.cell
let minX = 9999, maxX = -1
for (let y = geom.userMetaRowY0; y < geom.userMetaRowY1; y++) {
  for (let x = Math.floor(geom.textX0); x < Math.floor(geom.textX1 - 2 * geom.scale); x++) {
    const p = at(baseline, x, y)
    if (p[0] === 0 && p[1] === 43 && p[2] === 54) continue
    if (x < minX) minX = x
    if (x > maxX) maxX = x
  }
}
const metaInk = maxX - minX + 1
const fullRun = cell * 16
if (metaInk <= 0 || metaInk >= fullRun * 0.95 || metaInk < fullRun * 0.7)
  fail('Code meta row is not 0.9x font (user-meta ink=' + metaInk +
       ' full=' + fullRun.toFixed(1) + ')')

// Role accent borders are 3px logical (Solarized dark: assistant
// SYN_FUNCTION orange, user SYN_STRING green).
const assistantAccent = [ 0xcb, 0x4b, 0x16 ]
const userAccent = [ 0x85, 0x99, 0x00 ]
const row2Mid = Math.floor((geom.assistantRowY0 + geom.assistantRowY1) / 2)
let assistantBorderW = 0
for (let x = geom.x0Px + 10 * geom.scale; x < geom.x0Px + 20 * geom.scale; x++) {
  if (!same(at(baseline, x, row2Mid), assistantAccent)) break
  assistantBorderW++
}
if (assistantBorderW !== 3 * geom.scale)
  fail('assistant role border width mismatch: got ' + assistantBorderW +
       ' want ' + (3 * geom.scale))
const row0Mid = Math.floor((geom.userRowY0 + geom.userRowY1) / 2)
let userBorderW = 0
for (let x = geom.userBorderX0 - 2; x <= geom.userBorderX1 + 2; x++) {
  if (same(at(baseline, x, row0Mid), userAccent)) userBorderW++
}
if (userBorderW !== 3 * geom.scale)
  fail('user role border width mismatch: got ' + userBorderW +
       ' want ' + (3 * geom.scale))

// Message background highlights wrap their content width (Bred message box):
// the short assistant reply's fill ends after its text+padding, not at the
// pane's right edge, and the short user prompt's fill starts near its text.
const paneBg = [ 0x00, 0x2b, 0x36 ]
let userBgMinX = 9999
for (let y = geom.userRowY0; y < geom.userRowY1; y++) {
  for (let x = geom.x0Px; x < geom.userBorderX0; x++) {
    if (same(at(baseline, x, y), statusBg) && x < userBgMinX)
      userBgMinX = x
  }
}
if (Math.abs(userBgMinX - geom.userBgLeft) > 2 * geom.scale)
  fail('user message highlight is not content-sized: bg starts ' + userBgMinX +
       ' expected ' + geom.userBgLeft)
let asstBgMaxX = -1, asstBgMinX = 9999
for (let y = geom.assistantRowY0; y < geom.assistantRowY1; y++) {
  for (let x = geom.x0Px; x < geom.textX1; x++) {
    if (!same(at(baseline, x, y), statusBg)) continue
    if (x > asstBgMaxX) asstBgMaxX = x
    if (x < asstBgMinX) asstBgMinX = x
  }
}
if (Math.abs(asstBgMaxX - (geom.assistantBgRight - 1)) > 2 * geom.scale ||
    asstBgMaxX >= geom.textX1 - 10 * cell)
  fail('assistant message highlight is not content-sized: bg ends ' +
       asstBgMaxX + ' expected ' + (geom.assistantBgRight - 1) +
       ' pane=' + geom.textX1)
// Visible fill starts after the 3px role border (2px box inset + 3px).
if (Math.abs(asstBgMinX - (geom.x0Px + 13 * geom.scale)) > geom.scale)
  fail('assistant message highlight left edge mismatch: ' + asstBgMinX)
const beyondPx = at(baseline, Math.floor(geom.textX1 - 4 * cell),
                    Math.floor((geom.assistantRowY0 + geom.assistantRowY1) / 2))
if (!same(beyondPx, paneBg))
  fail('assistant row beyond message box is not pane background: got ' +
       JSON.stringify(beyondPx) + ' at ' +
       Math.floor(geom.textX1 - 4 * cell) + ',' +
       Math.floor((geom.assistantRowY0 + geom.assistantRowY1) / 2) +
       ' boxes=' + JSON.stringify(geom))

// Long regular assistant responses wrap inside their boxes: each wrapped
// row has text ink and the box covers the wrap width (not clipped at pane).
for (let k = 0; k < geom.longRows; k++) {
  const y0 = geom.longRowY0 + k * geom.lineH
  const y1 = Math.round(y0 + geom.lineH)
  let ink = 0
  let bgMax = -1
  for (let y = y0; y < y1; y++) {
    for (let x = Math.floor(geom.textX0); x < Math.floor(geom.textX1); x++) {
      const p = at(baseline, x, y)
      if (p[0] === 0x93 && p[1] === 0xa1 && p[2] === 0xa1) ink++
      if (same(p, statusBg) && x > bgMax) bgMax = x
    }
  }
  if (ink < 10)
    fail('wrapped assistant row ' + k + ' has no text ink: ' + ink)
  if (Math.abs(bgMax - (geom.longBgRight - 1)) > 2 * geom.scale)
    fail('wrapped assistant row ' + k + ' box right mismatch: ' + bgMax +
         ' expected ' + (geom.longBgRight - 1))
}

// User message text aligns to the inner pad before the right role border
// (no extra 2-cell right gap): its last ink is within one cell of the edge.
let userTextMaxX = -1
for (let y = geom.userRowY0; y < geom.userRowY1; y++) {
  for (let x = Math.floor(geom.textX0); x < geom.userBorderX0; x++) {
    const p = at(baseline, x, y)
    if (p[0] === 0 && p[1] === 43 && p[2] === 54) continue
    if (p[0] === 0x15 && p[1] === 0x41 && p[2] === 0x4b) continue
    if (x > userTextMaxX) userTextMaxX = x
  }
}
if (userTextMaxX < geom.userTextRight - cell)
  fail('user message has extra right padding: last ink x=' + userTextMaxX +
       ' text edge=' + geom.userTextRight + ' cell=' + cell)

// Bottom-right token strip renders in the status row (cyan like Bred's
// syntax1 / existing OK status) at the right edge.
const tokenCyan = [ 0x2a, 0xa1, 0x98 ]
let tokenInk = 0, tokenMaxX = -1
for (let y = geom.statusRowY0; y < geom.statusRowY1; y++) {
  for (let x = geom.tokenX0; x < geom.tokenX1; x++) {
    if (same(at(baseline, x, y), tokenCyan)) {
      tokenInk++
      if (x > tokenMaxX) tokenMaxX = x
    }
  }
}
if (tokenInk < 10 || tokenMaxX < geom.tokenX1 - 2 * cell)
  fail('bottom-right token/context strip ink missing: ink=' + tokenInk +
       ' maxX=' + tokenMaxX + ' region=' + geom.tokenX0 + '..' + geom.tokenX1)
// OpenCode version (docker/opencode/opencode-version.json) sits just left of
// the token strip in plain text colour.
let versionInk = 0, versionMinX = 99999, versionMaxX = -1
for (let y = geom.statusRowY0; y < geom.statusRowY1; y++) {
  for (let x = geom.versionX0; x < geom.versionX1; x++) {
    if (same(at(baseline, x, y), textPrimary)) {
      versionInk++
      if (x < versionMinX) versionMinX = x
      if (x > versionMaxX) versionMaxX = x
    }
  }
}
if (versionInk < 10 || versionMaxX < geom.versionX1 - 2 * cell)
  fail('Code status-bar opencode version ink missing: ink=' + versionInk +
       ' maxX=' + versionMaxX + ' region=' + geom.versionX0 + '..' + geom.versionX1)
console.log('  Code meta tooltip/date-only hover/help cursor/nb3 names/0.9x font/padding/border/compact boxes/wrap/tokens/version assertions PASS')
NODE

# 203c. Visual text selection survives service view updates (in-progress drag
# and completed selection) and remains copyable.
mkdir -p "$C203_DIR/usteps"
run_c203_host update "$C203_DIR/update.ppm" "$C203_DIR/usteps" \
  "$C203_DIR/update.txt" --verify-frame-parity
node - "$C203_DIR/update.out" "$C203_DIR/usteps" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const steps = {}
let pending = { visuals: [], clips: [] }
for (const line of lines) {
  if (line.startsWith('info visual_selection ')) pending.visuals.push(line)
  else if (line.startsWith('info clipboard ')) pending.clips.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { visuals: [], clips: [] }
    }
  }
}
function fail(msg) { console.error('test: 203c ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
for (let n = 1; n <= 9; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
if (lines.some(l => /^info visual_selection action=clear reason=view_update$/.test(l)))
  fail('view update cleared visual selection')
one(step(4).visuals,
  /^info visual_selection action=start source=pointer anchor=\d+,\d+ point=\d+,\d+$/,
  'step 4 visual drag start')
one(step(6).visuals,
  /^info visual_selection action=select source=pointer reason=drag bytes=18 lines=1 truncated=0 text="Fix the parser bug"$/,
  'step 6 visual drag survived view update and released')
one(step(8).clips,
  /^info clipboard action=copy source=key ok=1 bytes=18$/,
  'step 8 visual copy after second view update')
one(step(8).visuals,
  /^info visual_selection action=copy source=key key=A-w ok=1 bytes=18 lines=1 truncated=0 text="Fix the parser bug"$/,
  'step 8 visual copy log')
one(step(9).visuals, /^info visual_selection action=clear reason=key$/,
  'step 9 C-g clears visual selection')
function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM magic ' + file)
  let pos = 3
  const tok = () => {
    while (pos < d.length && /\s/.test(String.fromCharCode(d[pos]))) pos++
    const s = pos
    while (pos < d.length && !/\s/.test(String.fromCharCode(d[pos]))) pos++
    return d.toString('ascii', s, pos)
  }
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  pos++
  const data = d.subarray(pos)
  if (data.length !== w * h * 3) fail('bad PPM payload ' + file)
  return { w, h, data }
}
const ppm = (n) => readPPM(Path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm'))
const base = ppm(2), drag = ppm(4), updated = ppm(5), released = ppm(6),
      updated2 = ppm(7), cleared = ppm(9)
if (Buffer.compare(base.data, drag.data) === 0)
  fail('visual drag did not highlight text')
for (const [name, im] of [ [ 'view update during drag', updated ],
                           [ 'release', released ],
                           [ 'view update after release', updated2 ] ]) {
  if (Buffer.compare(drag.data, im.data) !== 0)
    fail(name + ' changed frame (selection highlight lost)')
}
if (Buffer.compare(base.data, cleared.data) !== 0)
  fail('C-g did not restore baseline frame')
console.log('  visual selection survives view updates (drag/release/copy/PPM) PASS')
NODE

# 203d. Tooltip shifts to the right side of the hovered frame/pane (not the
# whole window) when the pointer is near the bottom-left overlay rect, keeping
# the bottom-left Code under-bar readable; moving along the same clickable
# model label away from the left edge returns it to bottom-left, leaving
# restores baseline, partial/full parity holds. The single 41-col pane ends at
# cell-grid x=395 (window width is 400), so the right-anchored tooltip must
# end at 395 rather than the window edge.
# Height 240 puts the Code under-bar status row at the bottom so hovering its
# centered model label near the left edge is within the bottom-left tooltip
# margin (height 400 leaves the short transcript's under-bar mid-window).
C203_SIDE="$C203_DIR/side"
mkdir -p "$C203_SIDE/steps" "$C203_SIDE/psteps" "$C203_SIDE/pfull"
cat >"$C203_DIR/side-probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C203_SOCK" --token-file "$C203_TOKEN" --role edit \
  --exit-after-ready --script "$C203_DIR/side-probe.txt" \
  --ppm "$C203_SIDE/probe.ppm" --width 400 --height 240 --no-syntax \
  >"$C203_SIDE/probe.out" 2>"$C203_SIDE/probe.err"
prc=$?
set -e
if [ "$prc" -ne 0 ]; then
  echo "test: 203d probe host exited $prc" >&2
  cat "$C203_SIDE/probe.out" "$C203_SIDE/probe.err" >&2 || true
  exit 1
fi
node - "$C203_SIDE/probe.out" "$C203_SIDE/script.txt" \
  "$C203_SIDE/parity.txt" "$C203_SIDE/geom.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('203d probe missing viewport geometry')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5]), top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('203d probe missing active pane geometry')
const px = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const mlm = text.match(/^info host_modeline .* row_h=(\d+)/m)
const mlExtra = mlm ? Math.max(0, Number(mlm[1]) - lineH) : 0
const contentTopY = top + (py + hasChrome) * lineH + mlExtra
const margin = 0 * scale
const textX1 = margin + (px + pcols) * cell
const x0PxS = Math.round(margin + px * cell)
const wrapW = Math.max(4, pcols - 5)
const longRows = Math.ceil(100 / wrapW)
const statusRow = 5 + longRows
const statusModelX0S = Math.round(x0PxS + (textX1 - x0PxS) / 2 - 10 * cell)
const statusModelX1S = Math.round(statusModelX0S + 20 * cell)
const statusY = (contentTopY + (statusRow + 0.5) * lineH) / scale
const nearX = (statusModelX0S + 1.5 * cell) / scale
// "set code model" box is 14 cells (~135px) + 18px padding/border = ~153px,
// so the left-anchored near zone ends near 169px; stay inside the 20-cell
// model label on the right half.
const farX = (statusModelX1S - 2.5 * cell) / scale
if (farX <= 169 || nearX >= 169 || farX <= nearX)
  throw new Error('203d pointer positions outside near/far model label: ' +
    JSON.stringify({ nearX, farX, statusModelX0S, statusModelX1S }))
const f = (n) => n.toFixed(3)
const steps = [
  'focus ses_main',
  'pointer-move 10 10',
  'pointer-move ' + f(nearX) + ' ' + f(statusY),
  'pointer-move ' + f(farX) + ' ' + f(statusY),
  'pointer-move ' + f(nearX) + ' ' + f(statusY),
  'pointer-leave',
]
fs.writeFileSync(process.argv[3], steps.join('\n') + '\n')
fs.writeFileSync(process.argv[4], steps.slice(0, 3).join('\n') + '\n')
const frameRight = margin + Math.round((px + pcols) * cell)
fs.writeFileSync(process.argv[5], JSON.stringify({ cell, statusModelX0S, statusModelX1S, nearX, farX, frameRight }) + '\n')
NODE
run_c203_host side "$C203_SIDE/normal.ppm" "$C203_SIDE/steps" \
  "$C203_SIDE/script.txt" --width 400 --height 240 --verify-frame-parity
run_c203_host sidep "$C203_SIDE/pnorm.ppm" "$C203_SIDE/psteps" \
  "$C203_SIDE/parity.txt" --width 400 --height 240 --verify-frame-parity
run_c203_host sidef "$C203_SIDE/pfull.ppm" "$C203_SIDE/pfull" \
  "$C203_SIDE/parity.txt" --width 400 --height 240 --verify-frame-parity \
  --full-redraw
for f in "$C203_SIDE/psteps"/step-*.ppm; do
  base=$(basename "$f")
  if ! cmp -s "$f" "$C203_SIDE/pfull/$base"; then
    echo "test: 203d partial/full PPM differs: $base" >&2
    exit 1
  fi
done
if grep -q '^info redraw .*full=0 ' "$C203_DIR/sidef.out"; then
  echo "test: 203d --full-redraw emitted partial redraw" >&2
  exit 1
fi
node - "$C203_DIR/side.out" "$C203_SIDE/steps" "$C203_SIDE/geom.txt" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, geomFile ] = process.argv.slice(2)
const geom = JSON.parse(fs.readFileSync(geomFile, 'utf8'))
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const steps = {}
let pending = { tooltips: [] }
for (const line of lines) {
  if (line.startsWith('info host_tooltip ')) pending.tooltips.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { tooltips: [] }
    }
  }
}
function fail(msg) { console.error('test: 203d ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  const hits = list.filter(l => re.test(l))
  if (hits.length !== 1)
    fail(desc + ' expected one match, got ' + hits.length + ' in ' + JSON.stringify(list))
  return hits[0]
}
for (let n = 1; n <= 6; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
if (step(2).tooltips.length)
  fail('baseline pointer unexpectedly showed a tooltip')
const rightTip = one(step(3).tooltips,
  /^info host_tooltip visible=1 kind=command text="set code model" /,
  'near-bottom-left hover should show right-anchored command tooltip')
const rm = rightTip.match(/ x=(\d+) y=(\d+) w=(\d+) h=(\d+) text_x=(\d+) text_y=(\d+) text_w=(\d+) text_h=(\d+) /)
if (!rm) fail('right tooltip geometry unparsable: ' + rightTip)
const rx = Number(rm[1]), ry = Number(rm[2]), rw = Number(rm[3]), rh = Number(rm[4])
if (rx + rw !== geom.frameRight || ry + rh !== 240 || rx === 0 ||
    geom.frameRight >= 400)
  fail('near-bottom-left tooltip not anchored to the frame right edge: ' +
       rightTip + ' frameRight=' + geom.frameRight)
if (Number(rm[5]) !== rx + 9 || Number(rm[7]) !== rw - 18)
  fail('right-anchored tooltip text padding mismatch: ' + rightTip)
const leftTip = one(step(4).tooltips,
  /^info host_tooltip visible=1 kind=command text="set code model" /,
  'far hover over same label should return to left-anchored tooltip')
const lm = leftTip.match(/ x=(\d+) y=(\d+) w=(\d+) h=(\d+) text_x=(\d+) text_y=(\d+) text_w=(\d+) text_h=(\d+) /)
if (!lm) fail('left tooltip geometry unparsable: ' + leftTip)
const lx = Number(lm[1]), ly = Number(lm[2]), lw = Number(lm[3]), lh = Number(lm[4])
if (lx !== 0 || lw !== rw || lh !== rh || ly !== ry)
  fail('same tooltip changed box geometry beyond anchor: ' + leftTip + ' vs ' + rightTip)
if (Number(lm[5]) !== 9) fail('left tooltip text x mismatch: ' + leftTip)
one(step(5).tooltips,
  new RegExp('^info host_tooltip visible=1 kind=command text="set code model" x=' + rx +
             ' y=' + ry + ' w=' + rw + ' h=' + rh + ' '),
  'returning near bottom-left should log right-anchored tooltip again')
one(step(6).tooltips,
  /^info host_tooltip visible=0 kind=command text="" x=0 y=0 w=0 h=0 text_x=0 text_y=0 text_w=0 text_h=0 border=0 pad=0 font_px=0 scale=1 source=hover$/,
  'pointer leave hides side-flipped tooltip')
function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM magic ' + file)
  let pos = 3
  const tok = () => {
    while (pos < d.length && /\s/.test(String.fromCharCode(d[pos]))) pos++
    const s = pos
    while (pos < d.length && !/\s/.test(String.fromCharCode(d[pos]))) pos++
    return d.toString('ascii', s, pos)
  }
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  pos++
  const data = d.subarray(pos)
  if (data.length !== w * h * 3) fail('bad PPM payload ' + file)
  return { w, h, data }
}
const ppm = (n) => readPPM(Path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm'))
const base = ppm(2), right = ppm(3), left = ppm(4), rightAgain = ppm(5), gone = ppm(6)
if (Buffer.compare(base.data, gone.data) !== 0)
  fail('pointer leave did not restore baseline frame')
if (Buffer.compare(right.data, rightAgain.data) !== 0)
  fail('re-hovering near bottom-left did not restore identical right frame')
if (Buffer.compare(right.data, left.data) === 0)
  fail('side flip did not redraw same tooltip at the other edge')
const at = (im, x, y) => {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
const same = (a, b) => a[0] === b[0] && a[1] === b[1] && a[2] === b[2]
function onlyDiffIn(before, after, x0, x1, y0, y1, desc) {
  let diff = 0
  for (let y = 0; y < after.h; y++)
    for (let x = 0; x < after.w; x++)
      if (!same(at(before, x, y), at(after, x, y))) {
        diff++
        if (x < x0 || x >= x1 || y < y0 || y >= y1)
          fail(desc + ' frame diff outside overlay at ' + x + ',' + y)
      }
  if (diff < 500) fail(desc + ' frame diff too small: ' + diff)
}
onlyDiffIn(base, right, rx, rx + rw, ry, ry + rh, 'right-anchored tooltip')
onlyDiffIn(base, left, lx, lx + lw, ly, ly + lh, 'left-anchored tooltip')
const statusBg = [ 0x15, 0x41, 0x4b ]
if (!same(at(right, rx + 5, ry + 5), statusBg))
  fail('right-anchored tooltip missing fill background: ' +
       JSON.stringify(at(right, rx + 5, ry + 5)))
if (!same(at(right, 10, 239), at(base, 10, 239)))
  fail('bottom-left changed after right anchor: ' +
       JSON.stringify([ at(base, 10, 239), at(right, 10, 239) ]))
console.log('  tooltip right-anchors near bottom-left and flips back along same target PASS')
NODE

if grep -Fq "$C203_TOKEN_VALUE" "$C203_DIR"/*.out "$C203_DIR"/*.err \
   "$C203_DIR"/svc.* 2>/dev/null; then
  echo "test: 203 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$C203_SOCK" --token-file "$C203_TOKEN" \
    --role command --session ses_c203_quit \
    >"$C203_DIR/quit.out" 2>"$C203_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 203 service quit exit want 0 got $rc" >&2
  cat "$C203_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$C203_SOCK" ] && [ ! -e "$C203_TOKEN" ] || {
  echo "test: 203 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 203 Code meta font/tooltip/bottom overlay/no selected-row bg under Weston"
