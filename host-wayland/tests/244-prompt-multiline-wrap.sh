#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 244. Multiline prompt panels (Code Prompt and shell/scib prompts) soft-wrap
# long input lines at the input display width instead of scrolling
# horizontally: each logical line occupies as many visual rows as needed,
# earlier lines stay put, the panel grows by wrapped rows, Home moves to the
# buffer start without changing wrap layout, and pointer clicks map visual
# rows/columns back to logical text offsets. No horizontal offset remains.
P244_DIR="$TMP/prompt244"
P244_RT="$P244_DIR/runtime"
P244_WORK="$P244_DIR/work"
P244_SOCK="$P244_RT/context.sock"
P244_TOKEN="$P244_RT/token"
P244_STEPS="$P244_DIR/steps"
mkdir -p "$P244_RT" "$P244_WORK" "$P244_STEPS"
chmod 700 "$P244_RT"
printf 'package parser\n' >"$P244_WORK/parser.go"

"$GO_WRAPPER" --service socket --runtime-dir "$P244_RT" --work "$P244_WORK" \
  --context-id ctx-host-prompt244 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$P244_DIR/svc.out" 2>"$P244_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$P244_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 244 service exited early" >&2
    cat "$P244_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$P244_SOCK" ] || {
  echo "test: 244 socket service did not appear" >&2
  cat "$P244_DIR/svc.err" >&2 || true
  exit 1
}
P244_TOKEN_VALUE=$(cat "$P244_TOKEN")

run_p244_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$P244_SOCK" --token-file "$P244_TOKEN" \
    --role edit --work "$P244_WORK" --no-syntax --exit-after-ready \
    --script "$script" --width 800 --height 400 "$@" \
    >"$P244_DIR/$name.out" 2>"$P244_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 244 host $name exited $rc" >&2
    cat "$P244_DIR/$name.out" "$P244_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$P244_DIR/$name.err" || {
    echo "test: 244 host $name missing ready stage" >&2
    cat "$P244_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$P244_DIR/$name.out"; then
    echo "test: 244 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$P244_DIR/$name.out" >&2 || true
    exit 1
  fi
}

L1="LINE-ONE-$(printf 'A%.0s' $(seq 1 41))"
L2_PART="LINE-TWO-$(printf 'B%.0s' $(seq 1 31))"
L2_REST=$(printf 'C%.0s' $(seq 1 80))

# ---------- 1. Code Prompt multiline whole-buffer horizontal scroll --------
cat >"$P244_DIR/code-view.txt" <<EOF
focus ses_main
key Enter
text $L1
key A-j
text $L2_PART
text $L2_REST
key Home
key Escape
EOF
P244_CODE_STEPS="$P244_DIR/code-steps"
mkdir -p "$P244_CODE_STEPS"
run_p244_host code-view "$P244_DIR/code-view.txt" \
  --ppm-step-dir "$P244_CODE_STEPS" --ppm "$P244_DIR/code-view.ppm"

node - "$P244_DIR/code-view.out" "$P244_CODE_STEPS" "$P244_DIR" \
  "$L1" "$L2_PART" "$L2_REST" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, workDir, L1, L2_PART, L2_REST ] = process.argv.slice(2)
const L2 = L2_PART + L2_REST
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 244 code ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [], prompts: [], ptr: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { ...pending }; pending = { panels: [], prompts: [], ptr: [] } }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+ scale=\d+ cell=/.test(l)) || ''
const vm = vp.match(/scale=(\d+) cell=([0-9.]+) line_h=(\d+)/)
if (!vm) fail('missing viewport geometry')
const scale = Number(vm[1]), cell = Number(vm[2]), lineH = Number(vm[3])
function panelOf(n, kind) {
  const p = step(n).panels.filter(l => l.includes('kind=' + kind + ' ')).pop()
  if (!p) fail('missing ' + kind + ' panel at step ' + n)
  return p
}
const p3 = panelOf(3, 'code-prompt')
const p5 = panelOf(5, 'code-prompt'), p6 = panelOf(6, 'code-prompt')
const p7 = panelOf(7, 'code-prompt')
const cols = field(p6, 'input_cols')
const L1rows = Math.ceil(L1.length / cols)
const L2partRows = Math.ceil(L2_PART.length / cols)
const L2rows = Math.ceil(L2.length / cols)
const wrap6 = field(p6, 'wrap_rows')
if (!(field(p3, 'input_rows') === 1 && field(p3, 'wrap_rows') === 1 &&
      field(p3, 'scroll_col') === 0))
  fail('short first line should be a single unwrapped row: ' + p3)
if (!(field(p5, 'input_rows') === L1rows + L2partRows &&
      field(p5, 'wrap_rows') === L1rows + L2partRows &&
      field(p5, 'scroll_col') === 0))
  fail('short line2 state should have no horizontal scroll: ' + p5)
if (!(wrap6 === L1rows + L2rows && field(p6, 'input_rows') === wrap6 &&
      field(p6, 'scroll_col') === 0))
  fail('long line2 did not wrap to expected rows: ' + p6)
if (!(field(p6, 'input_line') === wrap6 - 1 &&
      field(p6, 'cursor_col') === L2.length - (L2rows - 1) * cols))
  fail('wrapped cursor row/col mismatch: ' + p6)
if (!(field(p7, 'scroll_col') === 0 && field(p7, 'cursor_col') === 0 &&
      field(p7, 'input_line') === 0 && field(p7, 'input_rows') === wrap6 &&
      field(p7, 'wrap_rows') === wrap6))
  fail('Home did not move to wrapped buffer start: ' + p7)

function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM ' + file)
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
  return { w, h, data: d.subarray(pos) }
}
const s5 = readPPM(Path.join(stepsDir, 'step-05.ppm'))
const s6 = readPPM(Path.join(stepsDir, 'step-06.ppm'))
const s7 = readPPM(Path.join(stepsDir, 'step-07.ppm'))
function rowDiffAt(a, ay, b, by, x0, x1, y0, y1) {
  let diff = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const ia = ((ay + y) * a.w + x) * 3
    const ib = ((by + y) * b.w + x) * 3
    if (a.data[ia] !== b.data[ib] || a.data[ia + 1] !== b.data[ib + 1] ||
        a.data[ia + 2] !== b.data[ib + 2]) diff++
  }
  return diff
}
function nonFillPixels(img, x0, x1, y0, y1, fillX, fillY) {
  const fi = (fillY * img.w + fillX) * 3
  const fr = img.data[fi], fg = img.data[fi + 1], fb = img.data[fi + 2]
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const i = (y * img.w + x) * 3
    if (Math.abs(img.data[i] - fr) + Math.abs(img.data[i + 1] - fg) +
        Math.abs(img.data[i + 2] - fb) > 30) n++
  }
  return n
}
const inputX = field(p6, 'input_x')
const inputW = field(p6, 'input_w')
const inputY5 = field(p5, 'input_y')
const inputY6 = field(p6, 'input_y')
const inputY7 = field(p7, 'input_y')
const textX0 = inputX + 6 * scale
// Row 0 is the first (short) logical line; wrapping row 2 must leave it
// pixel-identical instead of shifting it horizontally.
if (rowDiffAt(s5, inputY5, s6, inputY6, inputX, inputX + inputW, 0,
             lineH) !== 0)
  fail('first prompt line shifted when second line wrapped')
// Row 1 shows the first wrapped chunk of L2, and row 2 has the continuation.
if (rowDiffAt(s5, inputY5, s6, inputY6, inputX, inputX + inputW, lineH,
              lineH * 2) === 0)
  fail('wrapped line2 first chunk did not change at full width')
if (nonFillPixels(s6, textX0, textX0 + cols * cell, inputY6 + lineH * 2,
                  inputY6 + lineH * 3, inputX + 2, inputY6 + lineH * 2 + 1) < 20)
  fail('wrapped line2 continuation row has no text ink')
// Home moves the cursor bar to row 0 without changing wrapped text/rows.
if (rowDiffAt(s6, inputY6, s7, inputY7, textX0 + 4, inputX + inputW, 0,
              lineH) !== 0)
  fail('Home changed first-line pixels outside the cursor cell')
if (rowDiffAt(s6, inputY6, s7, inputY7, inputX, inputX + inputW, lineH,
              lineH * 2) !== 0)
  fail('Home changed wrapped row 1')
{
  const curX = Math.round(textX0 + field(p6, 'cursor_col') * cell)
  if (rowDiffAt(s6, inputY6, s7, inputY7, inputX, Math.max(inputX, curX - 4),
                lineH * 2, lineH * 3) !== 0 ||
      rowDiffAt(s6, inputY6, s7, inputY7, Math.min(inputX + inputW, curX + 8),
                inputX + inputW, lineH * 2, lineH * 3) !== 0)
    fail('Home changed wrapped row 2 outside the moved cursor cell')
}

// Generate a pointer script from the rendered panel geometry; clicking the
// wrapped continuation row 2 at screen col 10 must land at L2 offset cols+10,
// and row 0 at screen col 5 must land at line 1 col 5 (no horizontal offset).
const x1 = Math.round(textX0 + (5 + 0.5) * cell)
const x2 = Math.round(textX0 + (10 + 0.5) * cell)
const yRow0 = Math.round(inputY6 + lineH / 2)
const yRow2 = Math.round(inputY6 + lineH * 2 + lineH / 2)
fs.writeFileSync(Path.join(workDir, 'code-ptr.txt'), [
  'focus ses_main',
  'key Enter',
  'text ' + L1,
  'key A-j',
  'text ' + L2_PART,
  'text ' + L2_REST,
  'click-at ' + x2 + ' ' + yRow2,
  'key End',
  'click-at ' + x1 + ' ' + yRow0,
  'key Escape',
].join('\n') + '\n')
const expect = { cols, L1: L1.length, L2: L2.length }
fs.writeFileSync(Path.join(workDir, 'code-expect.json'), JSON.stringify(expect))
console.log('  code-prompt wrap geometry/PPM/Home PASS')
NODE

run_p244_host code-ptr "$P244_DIR/code-ptr.txt"
node - "$P244_DIR/code-ptr.out" "$P244_DIR/code-expect.json" <<'NODE'
const fs = require('fs')
const [ outFile, expectFile ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const expect = JSON.parse(fs.readFileSync(expectFile, 'utf8'))
function fail(m) { console.error('test: 244 code-ptr ' + m); process.exit(1) }
const ptrs = []
const cursors = []
for (let i = 0; i < lines.length; i++) {
  if (!/^info prompt_pointer .* action=cursor /.test(lines[i])) continue
  ptrs.push(lines[i])
  for (let j = i - 1; j >= 0 && j >= i - 4; j--) {
    if (lines[j].startsWith('info host_prompt_cursor ') &&
        / event=edit$/.test(lines[j])) { cursors.push(lines[j]); break }
  }
}
if (ptrs.length < 2 || cursors.length < 2)
  fail('missing pointer click logs: ' + JSON.stringify(ptrs))
if (!/action=cursor .* col=10 scroll_col=0$/.test(ptrs[0]))
  fail('wrapped row2 click col mismatch: ' + ptrs[0])
if (!/action=cursor .* col=5 scroll_col=0$/.test(ptrs[1]))
  fail('row0 click col mismatch: ' + ptrs[1])
if (!new RegExp(' cursor=' + (expect.L1 + 1 + expect.cols + 10) +
                ' len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[0]))
  fail('wrapped row2 click cursor index mismatch: ' + cursors[0])
if (!new RegExp(' cursor=5 ' +
                'len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[1]))
  fail('line1 click cursor index mismatch: ' + cursors[1])
console.log('  code-prompt wrapped multiline pointer mapping PASS')
NODE

# ---------- 2. Shell (scib) Prompt multiline whole-buffer scroll -------------
cat >"$P244_DIR/shell-view.txt" <<EOF
command run shell command in buffer
text $L1
key A-j
text $L2_PART
text $L2_REST
key Home
key Escape
EOF
P244_SHELL_STEPS="$P244_DIR/shell-steps"
mkdir -p "$P244_SHELL_STEPS"
run_p244_host shell-view "$P244_DIR/shell-view.txt" \
  --ppm-step-dir "$P244_SHELL_STEPS" --ppm "$P244_DIR/shell-view.ppm"

node - "$P244_DIR/shell-view.out" "$P244_SHELL_STEPS" "$P244_DIR" \
  "$L1" "$L2_PART" "$L2_REST" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, workDir, L1, L2_PART, L2_REST ] = process.argv.slice(2)
const L2 = L2_PART + L2_REST
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 244 shell ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { ...pending }; pending = { panels: [] } }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+ scale=\d+ cell=/.test(l)) || ''
const vm = vp.match(/scale=(\d+) cell=([0-9.]+) line_h=(\d+)/)
if (!vm) fail('missing viewport geometry')
const scale = Number(vm[1]), cell = Number(vm[2]), lineH = Number(vm[3])
function panelOf(n) {
  const p = step(n).panels.filter(l => l.includes('kind=shell ')).pop()
  if (!p) fail('missing shell panel at step ' + n)
  return p
}
const p4 = panelOf(4), p5 = panelOf(5), p6 = panelOf(6)
const cols = field(p5, 'input_cols')
const L1rows = Math.ceil(L1.length / cols)
const L2partRows = Math.ceil(L2_PART.length / cols)
const L2rows = Math.ceil(L2.length / cols)
const wrap5 = field(p5, 'wrap_rows')
if (!(field(p4, 'input_rows') === L1rows + L2partRows &&
      field(p4, 'wrap_rows') === L1rows + L2partRows &&
      field(p4, 'scroll_col') === 0))
  fail('shell short line2 state should have no horizontal scroll: ' + p4)
if (!(wrap5 === L1rows + L2rows && field(p5, 'input_rows') === wrap5 &&
      field(p5, 'scroll_col') === 0))
  fail('shell long line2 did not wrap to expected rows: ' + p5)
if (!(field(p5, 'input_line') === wrap5 - 1 &&
      field(p5, 'cursor_col') === L2.length - (L2rows - 1) * cols))
  fail('shell wrapped cursor row/col mismatch: ' + p5)
if (!(field(p6, 'scroll_col') === 0 && field(p6, 'cursor_col') === 0 &&
      field(p6, 'input_line') === 0 && field(p6, 'input_rows') === wrap5 &&
      field(p6, 'wrap_rows') === wrap5))
  fail('shell Home did not move to wrapped buffer start: ' + p6)

function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM ' + file)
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
  return { w, h, data: d.subarray(pos) }
}
const s4 = readPPM(Path.join(stepsDir, 'step-04.ppm'))
const s5 = readPPM(Path.join(stepsDir, 'step-05.ppm'))
const s6 = readPPM(Path.join(stepsDir, 'step-06.ppm'))
function rowDiffAt(a, ay, b, by, x0, x1, y0, y1) {
  let diff = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const ia = ((ay + y) * a.w + x) * 3
    const ib = ((by + y) * b.w + x) * 3
    if (a.data[ia] !== b.data[ib] || a.data[ia + 1] !== b.data[ib + 1] ||
        a.data[ia + 2] !== b.data[ib + 2]) diff++
  }
  return diff
}
function nonFillPixels(img, x0, x1, y0, y1, fillX, fillY) {
  const fi = (fillY * img.w + fillX) * 3
  const fr = img.data[fi], fg = img.data[fi + 1], fb = img.data[fi + 2]
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const i = (y * img.w + x) * 3
    if (Math.abs(img.data[i] - fr) + Math.abs(img.data[i + 1] - fg) +
        Math.abs(img.data[i + 2] - fb) > 30) n++
  }
  return n
}
const inputX = field(p5, 'input_x')
const inputW = field(p5, 'input_w')
const inputY4 = field(p4, 'input_y')
const inputY5 = field(p5, 'input_y')
const inputY6 = field(p6, 'input_y')
const textX0 = inputX + 6 * scale
if (rowDiffAt(s4, inputY4, s5, inputY5, inputX, inputX + inputW, 0,
             lineH) !== 0)
  fail('shell first line shifted when second line wrapped')
if (rowDiffAt(s4, inputY4, s5, inputY5, inputX, inputX + inputW, lineH,
              lineH * 2) === 0)
  fail('shell wrapped line2 first chunk did not change at full width')
if (nonFillPixels(s5, textX0, textX0 + cols * cell, inputY5 + lineH * 2,
                  inputY5 + lineH * 3, inputX + 2, inputY5 + lineH * 2 + 1) < 20)
  fail('shell wrapped line2 continuation row has no text ink')
if (rowDiffAt(s5, inputY5, s6, inputY6, textX0 + 4, inputX + inputW, 0,
              lineH) !== 0)
  fail('shell Home changed first-line pixels outside the cursor cell')
if (rowDiffAt(s5, inputY5, s6, inputY6, inputX, inputX + inputW, lineH,
              lineH * 2) !== 0)
  fail('shell Home changed wrapped row 1')
{
  const curX = Math.round(textX0 + field(p5, 'cursor_col') * cell)
  if (rowDiffAt(s5, inputY5, s6, inputY6, inputX, Math.max(inputX, curX - 4),
                lineH * 2, lineH * 3) !== 0 ||
      rowDiffAt(s5, inputY5, s6, inputY6, Math.min(inputX + inputW, curX + 8),
                inputX + inputW, lineH * 2, lineH * 3) !== 0)
    fail('shell Home changed wrapped row 2 outside the moved cursor cell')
}

const x1 = Math.round(textX0 + (5 + 0.5) * cell)
const x2 = Math.round(textX0 + (10 + 0.5) * cell)
const yRow0 = Math.round(inputY5 + lineH / 2)
const yRow2 = Math.round(inputY5 + lineH * 2 + lineH / 2)
fs.writeFileSync(Path.join(workDir, 'shell-ptr.txt'), [
  'command run shell command in buffer',
  'text ' + L1,
  'key A-j',
  'text ' + L2_PART,
  'text ' + L2_REST,
  'click-at ' + x2 + ' ' + yRow2,
  'key End',
  'click-at ' + x1 + ' ' + yRow0,
  'key Escape',
].join('\n') + '\n')
fs.writeFileSync(Path.join(workDir, 'shell-expect.json'),
                 JSON.stringify({ cols, L1: L1.length, L2: L2.length }))
console.log('  shell-prompt wrap geometry/PPM/Home PASS')
NODE

run_p244_host shell-ptr "$P244_DIR/shell-ptr.txt"
node - "$P244_DIR/shell-ptr.out" "$P244_DIR/shell-expect.json" <<'NODE'
const fs = require('fs')
const [ outFile, expectFile ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const expect = JSON.parse(fs.readFileSync(expectFile, 'utf8'))
function fail(m) { console.error('test: 244 shell-ptr ' + m); process.exit(1) }
const ptrs = []
const cursors = []
for (let i = 0; i < lines.length; i++) {
  if (!/^info prompt_pointer .* action=cursor /.test(lines[i])) continue
  ptrs.push(lines[i])
  for (let j = i - 1; j >= 0 && j >= i - 4; j--) {
    if (lines[j].startsWith('info host_prompt_cursor ') &&
        / event=edit$/.test(lines[j])) { cursors.push(lines[j]); break }
  }
}
if (ptrs.length < 2 || cursors.length < 2)
  fail('missing pointer click logs: ' + JSON.stringify(ptrs))
if (!/action=cursor .* col=10 scroll_col=0$/.test(ptrs[0]))
  fail('shell wrapped row2 click col mismatch: ' + ptrs[0])
if (!/action=cursor .* col=5 scroll_col=0$/.test(ptrs[1]))
  fail('shell row0 click col mismatch: ' + ptrs[1])
if (!new RegExp(' cursor=' + (expect.L1 + 1 + expect.cols + 10) +
                ' len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[0]))
  fail('shell wrapped row2 cursor index mismatch: ' + cursors[0])
if (!new RegExp(' cursor=5 ' +
                'len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[1]))
  fail('shell line1 click cursor index mismatch: ' + cursors[1])
console.log('  shell-prompt wrapped multiline pointer mapping PASS')
NODE

# ---------- 3. Long wrapped prompt windows vertically inside 8 rows --------
LONG=$(printf 'W%.0s' $(seq 1 1000))
cat >"$P244_DIR/code-long.txt" <<EOF
focus ses_main
key Enter
text $LONG
key Home
key Escape
EOF
run_p244_host code-long "$P244_DIR/code-long.txt"

node - "$P244_DIR/code-long.out" "$LONG" <<'NODE'
const fs = require('fs')
const [ outFile, LONG ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 244 long ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { panels: pending.panels }; pending = { panels: [] } }
  }
}
function panelOf(n) {
  const p = (steps[n] ? steps[n].panels : []).filter(l => l.includes('kind=code-prompt ')).pop()
  if (!p) fail('missing code-prompt panel at step ' + n)
  return p
}
const p3 = panelOf(3), p4 = panelOf(4)
const cols = field(p3, 'input_cols')
const wrapRows = Math.ceil(LONG.length / cols)
if (!(wrapRows > 8 && field(p3, 'wrap_rows') === wrapRows &&
      field(p3, 'input_rows') === 8 && field(p3, 'scroll_col') === 0))
  fail('long wrapped input did not clamp to 8 visible rows: ' + p3)
if (!(field(p3, 'input_line') === wrapRows - 1 &&
      field(p3, 'input_scroll') === wrapRows - 8))
  fail('cursor-follow vertical wrap window mismatch: ' + p3)
if (!(field(p4, 'cursor_col') === 0 && field(p4, 'input_line') === 0 &&
      field(p4, 'input_scroll') === 0 && field(p4, 'input_rows') === 8 &&
      field(p4, 'wrap_rows') === wrapRows))
  fail('Home did not reveal the first 8 wrapped rows: ' + p4)
console.log('  code-prompt long wrap vertical window PASS')
NODE

if grep -Fq "$P244_TOKEN_VALUE" "$P244_DIR"/*.out "$P244_DIR"/*.err \
   "$P244_DIR"/svc.* 2>/dev/null; then
  echo "test: 244 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$P244_SOCK" --token-file "$P244_TOKEN" \
    --role command --session ses_p244_quit \
    >"$P244_DIR/quit.out" 2>"$P244_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 244 service quit exit want 0 got $rc" >&2
  cat "$P244_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$P244_SOCK" ] && [ ! -e "$P244_TOKEN" ] || {
  echo "test: 244 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 244 multiline prompt panels wrap long input lines"
