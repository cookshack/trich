#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 263. Editable prompt PageUp/PageDown paging: Code prompt/steer and shell
# prompt panels page the prompt editor by the visible input rows, shift the
# panel viewport with the cursor, preserve the display-column goal across
# wrapped rows, clamp at the first/last row, keep prompt text/marks unchanged,
# and support the C-v/A-v aliases. Logs/PPM/token non-leak.
P263_DIR="$TMP/prompt263"
P263_RT="$P263_DIR/runtime"
P263_WORK="$P263_DIR/work"
P263_SOCK="$P263_RT/context.sock"
P263_TOKEN="$P263_RT/token"
P263_STEPS="$P263_DIR/steps"
mkdir -p "$P263_RT" "$P263_WORK" "$P263_STEPS"
chmod 700 "$P263_RT"
printf 'package parser\n' >"$P263_WORK/parser.go"

"$GO_WRAPPER" --service socket --runtime-dir "$P263_RT" --work "$P263_WORK" \
  --context-id ctx-host-prompt263 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$P263_DIR/svc.out" 2>"$P263_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$P263_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 263 service exited early" >&2
    cat "$P263_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$P263_SOCK" ] || {
  echo "test: 263 socket service did not appear" >&2
  cat "$P263_DIR/svc.err" >&2 || true
  exit 1
}
P263_TOKEN_VALUE=$(cat "$P263_TOKEN")

run_p262_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$P263_SOCK" --token-file "$P263_TOKEN" \
    --role edit --work "$P263_WORK" --no-syntax --exit-after-ready \
    --script "$script" --width 800 --height 400 "$@" \
    >"$P263_DIR/$name.out" 2>"$P263_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 263 host $name exited $rc" >&2
    cat "$P263_DIR/$name.out" "$P263_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$P263_DIR/$name.err" || {
    echo "test: 263 host $name missing ready stage" >&2
    cat "$P263_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$P263_DIR/$name.out"; then
    echo "test: 263 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$P263_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---------- 1. Code prompt multiline paging + aliases + clamping -----------
{
  echo 'focus ses_main'
  echo 'key Enter'
  i=1
  while [ "$i" -le 20 ]; do
    if [ "$i" -gt 1 ]; then echo 'key A-j'; fi
    printf 'text LINE-%02d\n' "$i"
    i=$((i + 1))
  done
  echo 'key Home'       # 42
  echo 'key Page_Down'  # 43
  echo 'key Page_Down'  # 44
  echo 'key Page_Down'  # 45
  echo 'key Page_Down'  # 46 (clamped at end)
  echo 'key Page_Up'    # 47
  echo 'key Page_Up'    # 48
  echo 'key Page_Up'    # 49
  echo 'key C-v'        # 50
  echo 'key A-v'        # 51
  echo 'key Escape'     # 52
} >"$P263_DIR/code-page.txt"
P263_CODE_STEPS="$P263_DIR/code-steps"
mkdir -p "$P263_CODE_STEPS"
run_p262_host code-page "$P263_DIR/code-page.txt" \
  --ppm-step-dir "$P263_CODE_STEPS" --ppm "$P263_DIR/code-page.ppm"

node - "$P263_DIR/code-page.out" "$P263_CODE_STEPS" "$P263_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 263 code ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [], pages: [], prompts: [], reqs: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_page ')) pending.pages.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info window_request ') ||
           line.startsWith('info script_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { ...pending }
      pending = { panels: [], pages: [], prompts: [], reqs: [] }
    }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function panelOf(n) {
  const p = step(n).panels.filter(l => l.includes('kind=code-prompt ')).pop()
  if (!p) fail('missing code-prompt panel at step ' + n + ': ' +
                JSON.stringify(step(n).panels))
  return p
}
const p41 = panelOf(41)
if (!(field(p41, 'input_line') === 19 && field(p41, 'input_scroll') === 12 &&
      field(p41, 'input_rows') === 8 && field(p41, 'wrap_rows') === 20 &&
      field(p41, 'scroll_col') === 0))
  fail('20-line prompt initial bottom window mismatch: ' + p41)
const expected = {
  42: { line: 0, scroll: 0, cols: 0 },
  43: { line: 7, scroll: 7, cols: 0, seq: 'Page_Down', action: 'page-down',
        from: 0, to: 7, old: 0 },
  44: { line: 14, scroll: 12, cols: 0, seq: 'Page_Down', action: 'page-down',
        from: 7, to: 14, old: 7 },
  45: { line: 19, scroll: 12, cols: 0, seq: 'Page_Down', action: 'page-down',
        from: 14, to: 19, old: 12 },
  47: { line: 12, scroll: 5, cols: 0, seq: 'Page_Up', action: 'page-up',
        from: 19, to: 12, old: 12 },
  48: { line: 5, scroll: 0, cols: 0, seq: 'Page_Up', action: 'page-up',
        from: 12, to: 5, old: 5 },
  49: { line: 0, scroll: 0, cols: 0, seq: 'Page_Up', action: 'page-up',
        from: 5, to: 0, old: 0 },
  50: { line: 7, scroll: 7, cols: 0, seq: 'C-v', action: 'page-down',
        from: 0, to: 7, old: 0 },
  51: { line: 0, scroll: 0, cols: 0, seq: 'A-v', action: 'page-up',
        from: 7, to: 0, old: 7 },
}
for (const [ns, e] of Object.entries(expected)) {
  const p = panelOf(Number(ns))
  const gotLine = field(p, 'input_line'), gotScroll = field(p, 'input_scroll')
  if (!(gotLine === e.line && gotScroll === e.scroll &&
        field(p, 'wrap_rows') === 20 && field(p, 'input_rows') === 8 &&
        field(p, 'cursor_col') === e.cols))
    fail('step ' + ns + ' panel mismatch: ' + p)
  if (e.seq) {
    const pg = step(Number(ns)).pages.find(l => l.includes('seq=' + e.seq + ' '))
    if (!pg) fail('step ' + ns + ' missing host_prompt_page log')
    if (!(pg.includes('action=' + e.action + ' ') &&
          field(pg, 'from_line') === e.from &&
          field(pg, 'to_line') === e.to &&
          field(pg, 'scroll') === e.scroll &&
          field(pg, 'old_scroll') === e.old &&
          field(pg, 'moved') === 1))
      fail('step ' + ns + ' page log mismatch: ' + pg)
  }
}
{
  const pg = step(46).pages.find(l => l.includes('seq=Page_Down '))
  if (!pg) fail('step 46 missing clamped page log')
  if (!(pg.includes('action=page-down ') && pg.includes('moved=0 ') &&
        field(pg, 'from_line') === 19 && field(pg, 'to_line') === 19 &&
        field(pg, 'scroll') === 12 && field(pg, 'old_scroll') === 12))
    fail('step 46 clamp page log mismatch: ' + pg)
}
for (let n = 43; n <= 51; n++)
  if (n === 46) continue
  else if (step(n).reqs.some(l => /op=code-prompt|op=code-steer|op=apply/.test(l)))
    fail('page key at step ' + n + ' mutated service state')
if (step(52).reqs.some(l => /op=code-prompt|op=code-steer/.test(l)))
  fail('cancel after page keys sent code-prompt request')
if (!step(52).prompts.some(l =>
    /^info host_prompt active=1 kind=code-prompt .*event=cancel$/.test(l)))
  fail('step 52 missing cancel prompt log')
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
const s42 = readPPM(Path.join(stepsDir, 'step-42.ppm'))
const s43 = readPPM(Path.join(stepsDir, 'step-43.ppm'))
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+ scale=\d+ cell=/.test(l)) || ''
const vm = vp.match(/line_h=(\d+)/)
if (!vm) fail('missing viewport line_h')
const lineH = Number(vm[1])
let diff = 0
const x0 = field(p41, 'input_x'), w = field(p41, 'input_w')
const y0 = field(p41, 'input_y')
for (let y = y0; y < y0 + 8 * lineH && y < s42.h; y++)
  for (let x = x0; x < x0 + w && x < s42.w; x++) {
    const i = (y * s42.w + x) * 3
    if (s42.data[i] !== s43.data[i] || s42.data[i + 1] !== s43.data[i + 1] ||
        s42.data[i + 2] !== s43.data[i + 2]) diff++
  }
if (diff < 100)
  fail('code prompt panel pixels did not change after PageDown: ' + diff)
console.log('  code-prompt page keys/aliases/clamp/PPM PASS')
NODE

# ---------- 2. Code steer prompt paging ------------------------------------
{
  echo 'command run code steer'
  i=1
  while [ "$i" -le 10 ]; do
    if [ "$i" -gt 1 ]; then echo 'key A-j'; fi
    printf 'text steer-line-%02d\n' "$i"
    i=$((i + 1))
  done
  echo 'key Home'       # 21
  echo 'key Page_Down'  # 22
  echo 'key Page_Up'    # 23
  echo 'key Escape'     # 24
} >"$P263_DIR/steer-page.txt"
run_p262_host steer-page "$P263_DIR/steer-page.txt"

node - "$P263_DIR/steer-page.out" <<'NODE'
const fs = require('fs')
const [ outFile ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 263 steer ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [], pages: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_page ')) pending.pages.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { ...pending }; pending = { panels: [], pages: [] } }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function panelOf(n) {
  const p = step(n).panels.filter(l => l.includes('kind=code-steer ')).pop()
  if (!p) fail('missing code-steer panel at step ' + n)
  return p
}
const p21 = panelOf(21), p22 = panelOf(22), p23 = panelOf(23)
if (!(field(p21, 'wrap_rows') === 10 && field(p21, 'input_line') === 0 &&
      field(p21, 'input_scroll') === 0))
  fail('steer Home window mismatch: ' + p21)
if (!(field(p22, 'wrap_rows') === 10 && field(p22, 'input_line') === 7 &&
      field(p22, 'input_scroll') === 2))
  fail('steer PageDown window mismatch: ' + p22)
if (!(field(p23, 'wrap_rows') === 10 && field(p23, 'input_line') === 0 &&
      field(p23, 'input_scroll') === 0))
  fail('steer PageUp window mismatch: ' + p23)
const pg22 = step(22).pages.find(l => l.includes('seq=Page_Down '))
if (!pg22 || !pg22.includes('kind=code-steer ') ||
    !pg22.includes('moved=1 ') || field(pg22, 'page') !== 7)
  fail('steer PageDown log mismatch: ' + JSON.stringify(step(22).pages))
console.log('  code-steer prompt paging PASS')
NODE

# ---------- 3. Long wrapped prompt row goal/paging -------------------------
LONG=$(printf 'W%.0s' $(seq 1 1000))
{
  echo 'focus ses_main'
  echo 'key Enter'
  echo "text $LONG"
  echo 'key Home'                            # 4
  echo 'keys Right Right Right Right Right'  # 5: col 5
  echo 'key Page_Down'                       # 6
  echo 'key Page_Up'                         # 7
  echo 'key Escape'                          # 8
} >"$P263_DIR/wrap-page.txt"
P263_WRAP_STEPS="$P263_DIR/wrap-steps"
mkdir -p "$P263_WRAP_STEPS"
run_p262_host wrap-page "$P263_DIR/wrap-page.txt" \
  --ppm-step-dir "$P263_WRAP_STEPS" --ppm "$P263_DIR/wrap-page.ppm"

node - "$P263_DIR/wrap-page.out" "$P263_WRAP_STEPS" "$LONG" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, LONG ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 263 wrap ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [], pages: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_page ')) pending.pages.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { ...pending }; pending = { panels: [], pages: [] } }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function panelOf(n) {
  const p = step(n).panels.filter(l => l.includes('kind=code-prompt ')).pop()
  if (!p) fail('missing code-prompt panel at step ' + n)
  return p
}
const p5 = panelOf(5), p6 = panelOf(6), p7 = panelOf(7)
const cols = field(p5, 'input_cols')
const wrap = Math.ceil(LONG.length / cols)
const maxScroll = wrap - 8
if (!(wrap > 8 && field(p5, 'wrap_rows') === wrap &&
      field(p5, 'input_rows') === 8 && field(p5, 'input_line') === 0 &&
      field(p5, 'input_scroll') === 0 && field(p5, 'cursor_col') === 5))
  fail('wrapped prompt pre-page state mismatch: ' + p5)
const wantScroll = Math.min(7, maxScroll)
if (!(field(p6, 'input_line') === 7 && field(p6, 'cursor_col') === 5 &&
      field(p6, 'input_scroll') === wantScroll &&
      field(p7, 'input_line') === 0 && field(p7, 'cursor_col') === 5 &&
      field(p7, 'input_scroll') === 0))
  fail('wrapped prompt page goal/scroll mismatch: ' + p6 + ' / ' + p7)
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
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+ scale=\d+ cell=/.test(l)) || ''
const vm = vp.match(/line_h=(\d+)/)
if (!vm) fail('missing viewport line_h')
const lineH = Number(vm[1])
const x0 = field(p5, 'input_x'), w = field(p5, 'input_w')
const y0 = field(p5, 'input_y')
let diff = 0
for (let y = y0; y < y0 + 8 * lineH && y < s5.h; y++)
  for (let x = x0; x < x0 + w && x < s5.w; x++) {
    const i = (y * s5.w + x) * 3
    if (s5.data[i] !== s6.data[i] || s5.data[i + 1] !== s6.data[i + 1] ||
        s5.data[i + 2] !== s6.data[i + 2]) diff++
  }
if (diff < 100)
  fail('wrapped prompt panel pixels did not page: ' + diff)
console.log('  wrapped prompt visual-row page + goal column + PPM PASS')
NODE

# ---------- 4. Code-new buffer title prompt paging -------------------------
P263_LONG_LINE=$(printf 'X%.0s' $(seq 1 200))
{
  echo 'focus ses_main'
  echo 'key N'
  i=1
  while [ "$i" -le 10 ]; do
    if [ "$i" -gt 1 ]; then echo 'key A-j'; fi
    printf 'text new-line-%02d-%s\n' "$i" "$P263_LONG_LINE"
    i=$((i + 1))
  done
  echo 'key Home'       # 22
  echo 'key Page_Down'  # 23
  echo 'key Page_Up'    # 24
  echo 'key Escape'     # 25
} >"$P263_DIR/code-new-page.txt"
P263_NEW_STEPS="$P263_DIR/new-steps"
mkdir -p "$P263_NEW_STEPS"
run_p262_host code-new-page "$P263_DIR/code-new-page.txt" \
  --ppm-step-dir "$P263_NEW_STEPS" --ppm "$P263_DIR/code-new-page.ppm"

node - "$P263_DIR/code-new-page.out" "$P263_NEW_STEPS" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 263 code-new ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [], pages: [], prompts: [], reqs: [], codeNew: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_page ')) pending.pages.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info code_new ')) pending.codeNew.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { ...pending }
      pending = { panels: [], pages: [], prompts: [], reqs: [], codeNew: [] }
    }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function panelOf(n) {
  const p = step(n).panels.filter(l => l.includes('kind=code-new ')).pop()
  if (!p) fail('missing code-new panel at step ' + n + ': ' +
                JSON.stringify(step(n).panels))
  return p
}
const p21 = panelOf(21), p22 = panelOf(22), p23 = panelOf(23), p24 = panelOf(24)
const maxRows = field(p21, 'input_max_rows')
const cols21 = field(p21, 'input_cols')
const lineRows = Math.ceil(('new-line-01-' + 'X'.repeat(200)).length / cols21)
const totalRows = lineRows * 10
if (!(maxRows > 8 && totalRows > maxRows &&
      field(p21, 'input_rows') === maxRows &&
      field(p21, 'input_line') === totalRows - 1 &&
      field(p21, 'input_scroll') === totalRows - maxRows))
  fail('code-new initial window mismatch: ' + p21 +
       ' max=' + maxRows + ' total=' + totalRows)
if (!(field(p22, 'input_rows') === maxRows && field(p22, 'input_line') === 0 &&
      field(p22, 'input_scroll') === 0))
  fail('code-new Home window mismatch: ' + p22)
const page23 = maxRows > 1 ? maxRows - 1 : 1
const pageScroll = Math.min(page23, totalRows - maxRows)
if (!(field(p23, 'input_rows') === maxRows &&
      field(p23, 'input_line') === page23 &&
      field(p23, 'input_scroll') === pageScroll))
  fail('code-new PageDown window mismatch: ' + p23)
if (!(field(p24, 'input_rows') === maxRows && field(p24, 'input_line') === 0 &&
      field(p24, 'input_scroll') === 0))
  fail('code-new PageUp window mismatch: ' + p24)
const pg23 = step(23).pages.find(l => l.includes('seq=Page_Down '))
if (!pg23 || !pg23.includes('kind=code-new ') || !pg23.includes('moved=1 ') ||
    field(pg23, 'from_line') !== 0 || field(pg23, 'to_line') !== page23 ||
    field(pg23, 'page') !== page23)
  fail('code-new PageDown log mismatch: ' + JSON.stringify(step(23).pages))
if (step(25).reqs.some(l => /op=code-session|op=code-prompt/.test(l)))
  fail('code-new page keys/cancel sent create request')
if (!step(25).codeNew.some(l => /action=cancel_noop/.test(l)))
  fail('code-new step 25 missing cancel_noop')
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
const s22 = readPPM(Path.join(stepsDir, 'step-22.ppm'))
const s23 = readPPM(Path.join(stepsDir, 'step-23.ppm'))
let diff = 0
for (let i = 0; i < s22.data.length; i++) if (s22.data[i] !== s23.data[i]) diff++
if (diff < 100)
  fail('code-new title panel pixels did not page: ' + diff)
console.log('  code-new title prompt paging PASS')
NODE

if grep -Fq "$P263_TOKEN_VALUE" "$P263_DIR"/*.out "$P263_DIR"/*.err \
     "$P263_DIR"/svc.out "$P263_DIR"/svc.err; then
  echo "test: 263 host/service log leaked token" >&2
  exit 1
fi
if grep -Eq 'host_prompt_page .*(LINE|steer-line|WWWW|text=)' \
     "$P263_DIR"/*.out; then
  echo "test: 263 prompt text leaked into page logs" >&2
  exit 1
fi

echo "test: PASS prompt page up/down"
