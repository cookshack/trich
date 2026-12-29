#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 244. Multiline prompt panels (Code Prompt and shell/scib prompts) scroll
# horizontally as one input buffer: when the cursor line overflows the field,
# every visible input line shifts by the same scroll_col instead of pinning
# earlier lines at column 0. Home restores all lines, pointer clicks map to
# the clicked logical line with the shared horizontal offset, and the panel
# keeps the cursor visible.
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
const p5 = panelOf(5, 'code-prompt'), p6 = panelOf(6, 'code-prompt')
const p7 = panelOf(7, 'code-prompt')
const cols = field(p6, 'input_cols')
const scroll6 = field(p6, 'scroll_col')
if (!(field(p5, 'input_rows') === 2 && field(p5, 'scroll_col') === 0))
  fail('line2 short state should have no scroll: ' + p5)
if (!(field(p6, 'input_rows') === 2 && field(p6, 'input_line') === 1))
  fail('multiline panel geometry mismatch: ' + p6)
if (!(scroll6 > 20 && scroll6 < L1.length &&
      scroll6 === L2.length - cols + 1))
  fail('expected whole-buffer horizontal offset, got scroll_col=' + scroll6 +
       ' cols=' + cols + ' L1=' + L1.length + ' L2=' + L2.length)
if (!/ cursor_col=120 /.test(p6))
  fail('long line2 cursor col not 120: ' + p6)
if (!(field(p7, 'scroll_col') === 0 && field(p7, 'cursor_col') === 0))
  fail('Home did not reset whole-buffer scroll: ' + p7)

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
function rowDiff(a, b, x0, x1, y0, y1) {
  let diff = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const i = (y * a.w + x) * 3
    if (a.data[i] !== b.data[i] || a.data[i + 1] !== b.data[i + 1] ||
        a.data[i + 2] !== b.data[i + 2]) diff++
  }
  return diff
}
const inputX = field(p6, 'input_x')
const inputW = field(p6, 'input_w')
const inputY = field(p6, 'input_y')
// Row 0 is the short first line. Under the old cursor-line-only scroll it
// stayed pixel-identical when row 1 overflowed; whole-buffer scroll shifts it.
if (rowDiff(s5, s6, inputX, inputX + inputW, inputY, inputY + lineH) === 0)
  fail('first prompt line stayed pinned when second line overflowed')
// Home moves to buffer start (row 0 cursor bar) and restores the same
// first-line pixels as the unscrolled state outside that cursor cell.
if (rowDiff(s5, s7, inputX + 12, inputX + inputW, inputY,
            inputY + lineH) !== 0)
  fail('Home did not restore first line pixels')

// Generate a pointer script from the rendered panel geometry; clicking row 0
// at screen col 5 must land at line 1 col scroll+5, and row 1 at screen col 10
// must land at line 2 col scroll+10 (not line 1 / column 0 from the start).
const textX0 = inputX + 6 * scale
const x1 = Math.round(textX0 + (5 + 0.5) * cell)
const x2 = Math.round(textX0 + (10 + 0.5) * cell)
const yRow0 = Math.round(inputY + lineH / 2)
const yRow1 = Math.round(inputY + lineH + lineH / 2)
fs.writeFileSync(Path.join(workDir, 'code-ptr.txt'), [
  'focus ses_main',
  'key Enter',
  'text ' + L1,
  'key A-j',
  'text ' + L2_PART,
  'text ' + L2_REST,
  'click-at ' + x2 + ' ' + yRow1,
  'key End',
  'click-at ' + x1 + ' ' + yRow0,
  'key Escape',
].join('\n') + '\n')
const expect = { scroll: scroll6, L1: L1.length, L2: L2.length }
fs.writeFileSync(Path.join(workDir, 'code-expect.json'), JSON.stringify(expect))
console.log('  code-prompt whole-buffer hscroll/PPM/Home PASS')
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
if (!new RegExp('action=cursor .* scroll_col=' + expect.scroll + '$').test(ptrs[0]))
  fail('line2 click scroll mismatch: ' + ptrs[0])
if (!new RegExp('action=cursor .* scroll_col=' + expect.scroll + '$').test(ptrs[1]))
  fail('line1 click scroll mismatch: ' + ptrs[1])
if (!new RegExp(' cursor=' + (expect.L1 + 1 + expect.scroll + 10) +
                ' len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[0]))
  fail('line2 click cursor index mismatch: ' + cursors[0])
if (!new RegExp(' cursor=' + (expect.scroll + 5) +
                ' len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[1]))
  fail('line1 click cursor index mismatch: ' + cursors[1])
console.log('  code-prompt scrolled multiline pointer mapping PASS')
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
const scroll5 = field(p5, 'scroll_col')
if (!(field(p4, 'input_rows') === 2 && field(p4, 'scroll_col') === 0))
  fail('shell line2 short state should have no scroll: ' + p4)
if (!(field(p5, 'input_rows') === 2 && field(p5, 'input_line') === 1))
  fail('shell multiline panel geometry mismatch: ' + p5)
if (!(scroll5 > 20 && scroll5 < L1.length &&
      scroll5 === L2.length - cols + 1))
  fail('expected shell whole-buffer horizontal offset, got scroll_col=' +
       scroll5 + ' cols=' + cols)
if (!(field(p6, 'scroll_col') === 0 && field(p6, 'cursor_col') === 0))
  fail('shell Home did not reset whole-buffer scroll: ' + p6)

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
function rowDiff(a, b, x0, x1, y0, y1) {
  let diff = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const i = (y * a.w + x) * 3
    if (a.data[i] !== b.data[i] || a.data[i + 1] !== b.data[i + 1] ||
        a.data[i + 2] !== b.data[i + 2]) diff++
  }
  return diff
}
const inputX = field(p5, 'input_x')
const inputW = field(p5, 'input_w')
const inputY = field(p5, 'input_y')
if (rowDiff(s4, s5, inputX, inputX + inputW, inputY, inputY + lineH) === 0)
  fail('shell first line stayed pinned when second line overflowed')
if (rowDiff(s4, s6, inputX + 12, inputX + inputW, inputY,
            inputY + lineH) !== 0)
  fail('shell Home did not restore first line pixels')

const textX0 = inputX + 6 * scale
const x1 = Math.round(textX0 + (5 + 0.5) * cell)
const x2 = Math.round(textX0 + (10 + 0.5) * cell)
const yRow0 = Math.round(inputY + lineH / 2)
const yRow1 = Math.round(inputY + lineH + lineH / 2)
fs.writeFileSync(Path.join(workDir, 'shell-ptr.txt'), [
  'command run shell command in buffer',
  'text ' + L1,
  'key A-j',
  'text ' + L2_PART,
  'text ' + L2_REST,
  'click-at ' + x2 + ' ' + yRow1,
  'key End',
  'click-at ' + x1 + ' ' + yRow0,
  'key Escape',
].join('\n') + '\n')
fs.writeFileSync(Path.join(workDir, 'shell-expect.json'),
                 JSON.stringify({ scroll: scroll5, L1: L1.length, L2: L2.length }))
console.log('  shell-prompt whole-buffer hscroll/PPM/Home PASS')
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
if (!new RegExp('action=cursor .* scroll_col=' + expect.scroll + '$').test(ptrs[0]))
  fail('shell line2 click scroll mismatch: ' + ptrs[0])
if (!new RegExp('action=cursor .* scroll_col=' + expect.scroll + '$').test(ptrs[1]))
  fail('shell line1 click scroll mismatch: ' + ptrs[1])
if (!new RegExp(' cursor=' + (expect.L1 + 1 + expect.scroll + 10) +
                ' len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[0]))
  fail('shell line2 click cursor index mismatch: ' + cursors[0])
if (!new RegExp(' cursor=' + (expect.scroll + 5) +
                ' len=' + (expect.L1 + 1 + expect.L2) + ' ').test(cursors[1]))
  fail('shell line1 click cursor index mismatch: ' + cursors[1])
console.log('  shell-prompt scrolled multiline pointer mapping PASS')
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
echo "test: PASS 244 multiline prompt panels scroll the whole input buffer"
