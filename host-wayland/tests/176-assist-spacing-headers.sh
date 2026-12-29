#!/bin/sh
# weight: 3000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 176. Assist Bred parity spacing + section-header fill (todo 148):
#   outer 0.5rem content padding, 0.5rem section-header top gaps, 0.25rem
#   padded section bands with --clr-fill-equivalent status_bg fill, 0.25rem
#   body group padding + 1px fill border-bottom, 2rem end spacer, inset text
#   width/ellipsis, pointer/gap hit alignment after scroll, pixel-aware
#   scroll_max/reveal, all four palettes dark/light/modern-dark/modern-light
#   PPM header/background/border probes, sections across Dir/File+Pages/Man/
#   Code/About modes, narrow/tiny/scale2 widgets, partial/full redraw parity,
#   and token/secret/path non-leak.

S_DIR="$TMP/spacing"
S_RUNTIME="$S_DIR/runtime"
S_WORK="$S_DIR/work"
S_BIN="$S_DIR/bin"
S_SOCK="$S_RUNTIME/context.sock"
S_TOKEN="$S_RUNTIME/token"
S_FIXTURE="$SCRIPT_DIR/assist-extras.events.jsonl"
S_SECRET="ASSIST_SPACING_SECRET_9d4f2a"
S_CFG="$S_DIR/profile.json"
mkdir -p "$S_RUNTIME" "$S_WORK/sub" "$S_BIN" "$S_DIR/steps-pal" \
  "$S_DIR/steps-redraw" "$S_DIR/steps-sections"
chmod 700 "$S_RUNTIME"
printf 'notes line\n' >"$S_WORK/notes.txt"
printf 'package sub\n\nfunc deep() {}\n' >"$S_WORK/sub/util.go"
cat >"$S_WORK/pages.txt" <<EOF
Cover title

Second page alpha $S_SECRET
EOF
python3 - "$S_WORK/pages.txt" <<'PY'
import sys
lines = ["Cover title\r\n", "\f\r\n", "Second page alpha ASSIST_SPACING_SECRET_9d4f2a\r\n"]
for i in range(3, 24):
    lines.append("filler line %02d\r\n" % i)
lines.append("\f\r\n")
lines.append("Third page omega\r\n")
open(sys.argv[1], "wb").write("".join(lines).encode())
PY
cat >"$S_BIN/man" <<'SH'
#!/bin/sh
if [ "$1" = "-w" ]; then
  printf '/fake/man1/body.1.gz\n'
  exit 0
fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - spacing man test page\n\nSYNOPSIS\n       body [OPTIONS]\n\nSECTION A\n       first section\n\nSECTION B\n       second section\n'
exit 0
SH
chmod +x "$S_BIN/man"
cat >"$S_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"Spacing","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$S_CFG"

PATH="$S_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S_RUNTIME" --work "$S_WORK" \
  --context-id ctx-host-assist-spacing --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S_FIXTURE" \
  >"$S_DIR/svc.out" 2>"$S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 176 service exited early" >&2
    cat "$S_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S_SOCK" ] || {
  echo "test: 176 context socket did not appear" >&2
  cat "$S_DIR/svc.err" >&2 || true
  exit 1
}
S_TOKEN_VALUE=$(cat "$S_TOKEN")

run_s_host() {
  name=$1
  script=$2
  width=$3
  height=$4
  shift 4
  set +e
  TRICH_SECRET_TOKEN="$S_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
    PATH="$S_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$S_SOCK" --token-file "$S_TOKEN" --role edit --work "$S_WORK" \
    --no-syntax --exit-after-ready --profile-config "$S_CFG" \
    --script "$script" --ppm "$S_DIR/$name.ppm" \
    --width "$width" --height "$height" "$@" \
    >"$S_DIR/$name.out" 2>"$S_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 176 host $name exited $rc" >&2
    cat "$S_DIR/$name.out" "$S_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$S_DIR/$name.err" || {
    echo "test: 176 host $name missing ready stage" >&2
    cat "$S_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$S_DIR/$name.out"; then
    echo "test: 176 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$S_DIR/$name.out" >&2 || true
    exit 1
  fi
}

fail() {
  echo "test: 176 $*" >&2
  exit 1
}

# ---- 1. Palette/spacing/header-fill PPM probes ---------------------------
cat >"$S_DIR/palettes.txt" <<'SCRIPT'
assist on
open-dir .
assist geometry
theme light
assist geometry
theme modern-dark
assist geometry
theme modern-light
assist geometry
theme dark
SCRIPT
run_s_host palettes "$S_DIR/palettes.txt" 800 400 \
  --ppm-step-dir "$S_DIR/steps-pal"
node - "$S_DIR/palettes.out" "$S_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 176 palettes ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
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
const vp = lines.filter(l => l.startsWith('info viewport ')).pop() || ''
const vpm = vp.match(/ line_h=(\d+) /)
if (!vpm) fail('viewport line_h missing')
const lineH = Number(vpm[1])
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
const statusDims = lines.filter(l => l.startsWith('info host_assist ')).map(fields)
if (!statusDims.length) fail('no host_assist log')
const geomSummaries = []
const geomRows = []
let currentRows = null
for (const l of lines) {
  if (l.startsWith('info host_assist_geometry_summary ')) {
    currentRows = []
    geomSummaries.push({ summary: fields(l), rows: currentRows })
  }
  else if (l.startsWith('info host_assist_geometry ')) {
    if (!currentRows) fail('geometry row without summary')
    currentRows.push(fields(l))
  }
}
if (geomSummaries.length !== 4)
  fail('expected 4 geometry summaries got ' + geomSummaries.length)
const themes = [
  { name: 'dark', step: '03', bg: [ 0, 43, 54 ], fill: [ 21, 65, 75 ], syntax0: [ 133, 153, 0 ] },
  { name: 'light', step: '05', bg: [ 253, 246, 227 ], fill: [ 238, 232, 213 ], syntax0: [ 133, 153, 0 ] },
  { name: 'modern-dark', step: '07', bg: [ 13, 17, 23 ], fill: [ 39, 41, 45 ], syntax0: [ 126, 231, 135 ] },
  { name: 'modern-light', step: '09', bg: [ 255, 255, 255 ], fill: [ 234, 234, 234 ], syntax0: [ 17, 99, 41 ] },
]
const baseDims = statusDims.find(f => / visible=1 /.test(f.visible || '')) ||
                  statusDims.find(f => f.visible === '1') ||
                  statusDims[0]
for (let ti = 0; ti < themes.length; ti++) {
  const theme = themes[ti]
  const { summary: g, rows } = geomSummaries[ti]
  const dims = statusDims.find(f => f.theme === theme.name && f.visible === '1' &&
                                   f.surface === 'dir')
  if (!dims) fail('missing dir dims for ' + theme.name)
  const scale = Number(dims.scale)
  if (Number(g.top_pad) !== 8 * scale ||
      Number(g.box_pad_x) !== 4 * scale ||
      Number(g.box_pad_y) !== 4 * scale ||
      Number(g.section_gap) !== 8 * scale ||
      Number(g.end_spacer) !== 32 * scale ||
      Number(g.border) !== scale)
    fail(theme.name + ' spacing metric mismatch: ' + JSON.stringify(g))
  const x0 = Number(dims.x0), x1 = Number(dims.x1)
  const y0 = Number(dims.y0)
  if (!(Number(g.inner_x0) > x0 + scale)) fail(theme.name + ' missing left outer padding')
  if (!(Number(g.inner_x1) < x1)) fail(theme.name + ' missing right outer padding')
  if (Number(g.inner_x0) - (x0 + scale + 3 * scale) !== Number(g.top_pad))
    fail(theme.name + ' left padding not 0.5rem: ' + JSON.stringify(g))
  if (Number(g.text_x0) - Number(g.inner_x0) !== Number(g.box_pad_x))
    fail(theme.name + ' body/header text padding not 0.25rem')
  if (Number(g.inner_x1) - Number(g.text_x1) !== Number(g.box_pad_x))
    fail(theme.name + ' right text padding not 0.25rem')
  if (Number(g.text_cols) < 10)
    fail(theme.name + ' text cols collapsed: ' + g.text_cols)
  const sections = rows.filter(r => r.kind === 'section')
  const headers = rows.filter(r => r.kind === 'header')
  const bodies = rows.filter(r => r.kind === 'text' || r.kind === 'dim')
  if (sections.length < 4) fail(theme.name + ' section rows missing: ' + sections.length)
  if (!headers.length || !bodies.length) fail(theme.name + ' header/body rows missing')
  for (const r of headers) if (r.fill !== '0') fail('header line should not be filled: ' + JSON.stringify(r))
  for (const r of sections) {
    if (r.fill !== '1') fail('section header not filled: ' + JSON.stringify(r))
    if (Number(r.h) !== lineH + 2 * Number(g.box_pad_y))
      fail('section header height not padded: ' + JSON.stringify(r))
    if (Number(r.text_dy) !== Number(g.box_pad_y))
      fail('section header text not vertically padded: ' + JSON.stringify(r))
    if (Number(r.text_x) !== Number(g.text_x0))
      fail('section header text not inset: ' + JSON.stringify(r))
  }
  for (const r of bodies) if (r.fill !== '0') fail('body row should not be filled: ' + JSON.stringify(r))
  // Body group top padding after section heading, border-bottom after group.
  const firstBody = rows.findIndex(r => r.kind === 'text' || r.kind === 'dim')
  if (firstBody <= 0) fail(theme.name + ' no body after section')
  const secBefore = rows[firstBody - 1]
  if (secBefore.kind !== 'section') fail(theme.name + ' body not after section')
  if (Number(rows[firstBody].y) - (Number(secBefore.y) + Number(secBefore.h)) !==
      Number(g.box_pad_y))
    fail(theme.name + ' body top padding missing: ' +
         JSON.stringify([rows[firstBody], secBefore]))
  const bordered = rows.find(r => r.border_y !== '-1' && Number(r.border_y) > 0 &&
                                  Number(r.border_y) < Number(g.bottom_y))
  if (!bordered) fail(theme.name + ' no visible section body border')
  if (Number(bordered.border_y) - (Number(bordered.sy) + Number(bordered.h)) !==
      Number(g.box_pad_y))
    fail(theme.name + ' border not after 0.25rem bottom padding: ' +
         JSON.stringify(bordered))
  if (Number(bordered.border_h) !== scale) fail('border height not 1px scaled')
  // Gap before section header (0.5rem between groups / before sections).
  const secRows = rows.filter(r => r.kind === 'section')
  const secondSec = secRows[1]
  if (!secondSec) fail(theme.name + ' missing second section')
  if (Number(secondSec.y) - (Number(rows[bodiesIndexOf(rows, secondSec.y)].y) +
      Number(rows[bodiesIndexOf(rows, secondSec.y)].h)) < Number(g.section_gap))
    fail(theme.name + ' section top gap missing: ' + JSON.stringify(secondSec))
  // PPM pixel probes: header fill, body/sidebar background, gap, border.
  const im = readPPM(Path.join(dir, 'steps-pal', 'step-' + theme.step + '.ppm'))
  if (im.w !== 800 * scale || im.h !== 400 * scale)
    fail(theme.name + ' PPM dims ' + im.w + 'x' + im.h)
  const firstHeader = headers[0]
  const modeInk = count(im, theme.syntax0, Number(g.inner_x0),
                        Number(firstHeader.sy),
                        Number(g.inner_x1),
                        Number(firstHeader.sy) + Number(firstHeader.h))
  if (modeInk < 4)
    fail(theme.name + ' Bred <Mode> Mode header highlight ink missing: ' +
         modeInk + ' ' + JSON.stringify(firstHeader))
  const firstSec = secRows[0]
  const hx = Number(g.inner_x0) + scale
  const hy = Number(firstSec.sy) + 1
  const gotFill = px(im, hx, hy)
  if (!eq(gotFill, theme.fill))
    fail(theme.name + ' header fill pixel want ' + theme.fill + ' got ' + gotFill +
         ' at ' + hx + ',' + hy)
  const fillArea = (Number(g.inner_x1) - Number(g.inner_x0)) * Number(firstSec.h)
  const fillCount = count(im, theme.fill, Number(g.inner_x0), Number(firstSec.sy),
                          Number(g.inner_x1), Number(firstSec.sy) + Number(firstSec.h))
  if (fillCount < fillArea * 0.5)
    fail(theme.name + ' section header fill not full width: ' + fillCount + '/' + fillArea)
  const topGapPx = px(im, hx, y0 + Math.max(1, Math.floor(Number(g.top_pad) / 2)))
  if (!eq(topGapPx, theme.bg))
    fail(theme.name + ' outer top padding bg want ' + theme.bg + ' got ' + topGapPx)
  const gapY = Number(firstSec.sy) - Math.max(1, Math.floor(Number(g.section_gap) / 2))
  const gapPx = px(im, hx, gapY)
  if (!eq(gapPx, theme.bg))
    fail(theme.name + ' section top gap bg want ' + theme.bg + ' got ' + gapPx)
  const borderPx = px(im, hx, Number(bordered.border_y))
  if (!eq(borderPx, theme.fill))
    fail(theme.name + ' section border want ' + theme.fill + ' got ' + borderPx)
  const rightPadX = Number(g.inner_x1) + scale
  if (rightPadX < im.w) {
    const rightPx = px(im, rightPadX, y0 + Number(firstSec.h))
    if (!eq(rightPx, theme.bg))
      fail(theme.name + ' outer right padding bg want ' + theme.bg + ' got ' + rightPx)
  }
  if (eq(theme.fill, theme.bg)) fail(theme.name + ' fill equals bg')
}
function bodiesIndexOf(rows, secY) {
  let idx = -1
  for (let i = 0; i < rows.length; i++) {
    if (Number(rows[i].y) >= Number(secY)) break
    if (rows[i].kind === 'text' || rows[i].kind === 'dim') idx = i
  }
  return idx
}
console.log('  Bred spacing/header-fill PPM probes dark/light/modern-dark/modern-light PASS')
NODE
for st in 03 05 07 09; do
  check_ppm_ink "$S_DIR/steps-pal/step-$st.ppm" 800 400 50
done

# ---- 2. Sections across Dir/File+Pages/Man/Code/About + geometry ----------
cat >"$S_DIR/sections.txt" <<EOF
assist on
open-dir .
assist geometry
assist sections
open-file $S_WORK/pages.txt 1 1
assist geometry
assist sections
man open body 1
man wait 5000
assist geometry
assist sections
focus ses_main
assist geometry
assist sections
about open
assist geometry
assist sections
EOF
run_s_host sections "$S_DIR/sections.txt" 800 400 \
  --ppm-step-dir "$S_DIR/steps-sections"
node - "$S_DIR/sections.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 176 sections ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const summaries = lines.filter(l => l.startsWith('info host_assist_geometry_summary ')).map(fields)
if (summaries.length !== 5) fail('expected 5 geometry summaries got ' + summaries.length)
const rows = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
if (!rows.length) fail('geometry rows missing')
for (const r of rows) {
  if (r.kind === 'section' && r.fill !== '1') fail('section row not filled: ' + JSON.stringify(r))
  if (r.kind !== 'section' && r.fill !== '0') fail('non-section row filled: ' + JSON.stringify(r))
}
const sec = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const keys = new Set(sec.map(s => s.key))
for (const k of [ 'dir-counts', 'code-sessions', 'pages', 'dir', 'man-sections', 'main', 'subagents', 'subsessions' ])
  if (!keys.has(k)) fail('missing section key ' + k)
const texts = lines.filter(l => l.startsWith('info host_assist ')).map(l => (l.match(/ text="([^"]*)"/) || [])[1]).filter(Boolean)
for (const want of [ 'Directory', 'Listing', 'Marks', 'Code Sessions', 'Pages', 'Page', 'Sections', 'Subagents', 'Subsessions' ])
  if (!texts.some(t => t.includes(want))) fail('missing summary section ' + want)
for (let i = 0; i < 5; i++) {
  const g = summaries[i]
  if (Number(g.end_spacer) !== 32) fail('end spacer missing summary ' + i)
  if (Number(g.content_height) <= 0) fail('content height missing summary ' + i)
}
console.log('  Dir/File+Pages/Man/Code/About section header fills + geometry PASS')
NODE
for st in 02 04 06 08 10; do
  [ -f "$S_DIR/steps-sections/step-$st.ppm" ] && \
    check_ppm_ink "$S_DIR/steps-sections/step-$st.ppm" 800 400 50
done

# ---- 3. Pointer/gap hit alignment, scroll/reveal, pixel-aware footer -------
cat >"$S_DIR/probe.txt" <<'SCRIPT'
assist on
open-dir .
assist geometry
assist status
assist sections
SCRIPT
run_s_host probe "$S_DIR/probe.txt" 800 400
node - "$S_DIR/probe.out" "$S_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ out, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 176 probe ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const geomSum = fields(lines.find(l => l.startsWith('info host_assist_geometry_summary ')) || '')
const geomRows = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const dims = lines.filter(l => l.startsWith('info host_assist ')).map(fields)
  .filter(f => f.visible === '1' && f.surface === 'dir').pop()
if (!dims || !geomRows.length) fail('missing probe geometry')
const cs = secs.find(s => s.key === 'code-sessions')
if (!cs || cs.first_row_line === '-1') fail('missing code-sessions probe section')
const target = geomRows.find(r => Number(r.line) === Number(cs.first_row_line))
if (!target) fail('missing code-sessions row geometry')
const scrollMax = Number(dims.scroll_max)
const scrollRow = geomRows.find(r => Number(r.line) === scrollMax)
if (!scrollRow) fail('missing scroll_max row geometry')
const scale = Number(dims.scale)
const y0 = Number(dims.y0)
const bottom = Number(dims.footer_y) > 0 ? Number(dims.footer_y) : Number(dims.y1)
const x0 = Number(dims.x0), x1 = Number(dims.x1)
const hx = Number(geomSum.inner_x0) + 2 * scale
const cx = ((x0 + x1) / 2 + 40) / scale
const rowScreenY = y0 + Number(target.y) - Number(scrollRow.y)
const cy = (rowScreenY + Number(target.h) / 2) / scale
if (!(rowScreenY > y0 && rowScreenY + Number(target.h) <= bottom))
  fail('target row not visible after scroll bottom: ' +
       JSON.stringify([rowScreenY, target.h, y0, bottom]))
const secsForGap = geomRows.filter(r => r.kind === 'section' && Number(r.line) > Number(scrollMax))
if (!secsForGap.length) fail('no section gap target')
const gapTarget = secsForGap[0]
const gapLayoutY = Number(gapTarget.y) -
  Math.max(1, Math.floor(Number(geomSum.section_gap) / 2))
const gapScreenY = y0 + gapLayoutY - Number(scrollRow.y)
const gapCy = (gapScreenY + 0.5) / scale
if (!(gapScreenY > y0 && gapScreenY < bottom))
  fail('gap target not visible after scroll: ' + gapScreenY)
const f = n => n.toFixed(3)
fs.writeFileSync(Path.join(dir, 'pointer.txt'), [
  'assist on',
  'open-dir .',
  'assist scroll bottom',
  'assist geometry',
  'click-at ' + f(hx / scale) + ' ' + f(gapCy),
  'assist status',
  'cursor-probe ' + f(cx) + ' ' + f(cy),
  'click-at ' + f(cx) + ' ' + f(cy),
  'assist sections',
  'assist status',
].join('\n') + '\n')
console.log('  spacing geometry pointer/gap coordinate setup PASS')
NODE
run_s_host pointer "$S_DIR/pointer.txt" 800 400
node - "$S_DIR/pointer.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 176 pointer ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const sumAfterScroll = fields(lines.find(l => l.startsWith('info host_assist_geometry_summary ')) || '')
if (!sumAfterScroll || Number(sumAfterScroll.scroll_top) <= 0)
  fail('scroll bottom geometry missing: ' + JSON.stringify(sumAfterScroll))
if (Number(sumAfterScroll.origin_y) + Number(sumAfterScroll.content_height) >
    Number(sumAfterScroll.bottom_y) + 1)
  fail('scroll bottom did not reveal content end+end-spacer: ' +
       JSON.stringify(sumAfterScroll))
const rows = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
if (!rows.some(r => r.visible === '1' && r.line === sumAfterScroll.scroll_top))
  fail('scroll_top line not visible after scroll bottom')
if (!lines.some(l => /^info host_assist_footer event=click source=pointer kind=none .*code=gap$/.test(l)))
  fail('header gap click did not log consumed gap no-op')
if (lines.some(l => /^info host_assist_action .* result=switched/.test(l) &&
    !/section=code-sessions .*row=0 .*target="ses_main"/.test(l)))
  fail('unexpected session activation')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=session section=code-sessions row=0 .*target="ses_main" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('aligned pointer click did not activate code-sessions row')
if (!lines.some(l => /^info host_cursor kind=pointer .*source=probe /.test(l)))
  fail('pointer cursor over aligned action row missing')
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (!statuses.some(s => s.surface === 'code-session' && s.mode === 'code'))
  fail('pointer click did not switch to Code view')
console.log('  pointer/gap hit alignment + scroll reveal assertions PASS')
NODE

# ---- 4. Tiny compact, narrow hidden, split and scale2 adaptation ----------
cat >"$S_DIR/tiny.txt" <<'SCRIPT'
assist on
open-dir .
assist geometry
assist status
SCRIPT
run_s_host tiny "$S_DIR/tiny.txt" 800 80
node - "$S_DIR/tiny.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 176 tiny ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const g = fields(lines.find(l => l.startsWith('info host_assist_geometry_summary ')) || '')
if (!g || g.top_pad !== '0' || g.section_gap !== '0' ||
    g.box_pad_y !== '0' || g.end_spacer !== '0')
  fail('tiny window did not compact vertical rhythm: ' + JSON.stringify(g))
const s = lines.filter(l => l.startsWith('info host_assist ')).map(fields)
  .filter(f => f.event === 'status').pop()
if (!s || s.rows !== '3' || s.content_rows !== '1' || s.footer_rows !== '2')
  fail('tiny footer geometry changed: ' + JSON.stringify(s))
console.log('  tiny compact spacing/footer clamp PASS')
NODE
check_ppm_ink "$S_DIR/tiny.ppm" 800 80 20

cat >"$S_DIR/narrow.txt" <<'SCRIPT'
assist on
assist status
SCRIPT
run_s_host narrow "$S_DIR/narrow.txt" 320 240
grep -q '^info host_assist .* visible=0 enabled=1 narrow=1 ' "$S_DIR/narrow.out" ||
  fail 'narrow window did not hide Assist safely'
check_ppm_ink "$S_DIR/narrow.ppm" 320 240 50

cat >"$S_DIR/small.txt" <<'SCRIPT'
assist on
open-dir .
assist geometry
assist status
SCRIPT
run_s_host small "$S_DIR/small.txt" 480 300
node - "$S_DIR/small.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 176 small ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const g = fields(lines.find(l => l.startsWith('info host_assist_geometry_summary ')) || '')
if (!g) fail('small geometry summary missing')
if (Number(g.text_cols) < 4 || Number(g.inner_x1) - Number(g.inner_x0) < 4)
  fail('small window content inset crushed: ' + JSON.stringify(g))
if (!(Number(g.inner_x0) >= 0 && Number(g.text_x1) <= 480))
  fail('small window horizontal overflow: ' + JSON.stringify(g))
console.log('  small clamped pane spacing/overflow PASS')
NODE
check_ppm_ink "$S_DIR/small.ppm" 480 300 50

cat >"$S_DIR/split.txt" <<'SCRIPT'
assist on
open-file notes.txt 1 1
pane split vertical
assist geometry
assist status
SCRIPT
run_s_host split "$S_DIR/split.txt" 800 400
node - "$S_DIR/split.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 176 split ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const s = lines.filter(l => l.startsWith('info host_assist ')).map(fields)
  .filter(f => f.visible === '1').pop()
if (!s || s.narrow !== '0' || Number(s.main_cols) < 24)
  fail('split pane Assist geometry broken: ' + JSON.stringify(s))
const g = fields(lines.find(l => l.startsWith('info host_assist_geometry_summary ')) || '')
if (!g || Number(g.end_spacer) !== 32)
  fail('split pane spacing missing: ' + JSON.stringify(g))
console.log('  split pane Assist spacing/width PASS')
NODE
check_ppm_ink "$S_DIR/split.ppm" 800 400 50

# Scale2 second headless Weston: spacing metric/formula scales with px/scale.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$S_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$S_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    echo "test: 176 scale2 weston exited early" >&2
    cat "$S_DIR/weston-s2.log" >&2 || true
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || {
  echo "test: 176 scale2 weston socket missing" >&2
  cat "$S_DIR/weston-s2.log" >&2 || true
  exit 1
}
cat >"$S_DIR/scale2.txt" <<'SCRIPT'
assist on
open-dir .
assist geometry
assist status
SCRIPT
set +e
TRICH_SECRET_TOKEN="$S_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
  PATH="$S_BIN:$PATH" WAYLAND_DISPLAY=wayland-test-s2 timeout 45 "$BIN" \
  --socket "$S_SOCK" --token-file "$S_TOKEN" --role edit --work "$S_WORK" \
  --no-syntax --exit-after-ready --profile-config "$S_CFG" \
  --script "$S_DIR/scale2.txt" --ppm "$S_DIR/scale2.ppm" \
  --width 800 --height 400 \
  >"$S_DIR/scale2.out" 2>"$S_DIR/scale2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 176 scale2 host exited $rc" >&2
  cat "$S_DIR/scale2.out" "$S_DIR/scale2.err" >&2 || true
  exit 1
}
grep -q '^info viewport .* scale=2 ' "$S_DIR/scale2.out" ||
  fail 'scale2 viewport missing'
node - "$S_DIR/scale2.out" "$S_DIR/scale2.ppm" <<'NODE'
const fs = require('fs')
const [ out, ppm ] = process.argv.slice(2)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 176 scale2 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const g = fields(lines.find(l => l.startsWith('info host_assist_geometry_summary ')) || '')
if (!g || g.top_pad !== '16' || g.box_pad_x !== '8' || g.box_pad_y !== '8' ||
    g.section_gap !== '16' || g.end_spacer !== '64' || g.border !== '2')
  fail('scale2 spacing metrics not scaled: ' + JSON.stringify(g))
const rows = lines.filter(l => l.startsWith('info host_assist_geometry ')).map(fields)
const sec = rows.find(r => r.kind === 'section')
if (!sec || sec.fill !== '1') fail('scale2 section fill geometry missing')
const buf = fs.readFileSync(ppm)
let pos = 0
function tok() { while (pos < buf.length && buf[pos] <= 32) pos++; const s = pos; while (pos < buf.length && buf[pos] > 32) pos++; return buf.toString('ascii', s, pos) }
if (tok() !== 'P6') fail('bad scale2 PPM')
const w = Number(tok()), h = Number(tok()), max = Number(tok())
if (w !== 1600 || h !== 800 || max !== 255) fail('scale2 PPM dims ' + w + 'x' + h)
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const px = (x, y) => { const i = pos + (y * w + x) * 3; return [ buf[i], buf[i + 1], buf[i + 2] ] }
const fillPx = px(Number(g.inner_x0) + 2, Number(sec.sy) + 2)
if (fillPx[0] !== 21 || fillPx[1] !== 65 || fillPx[2] !== 75)
  fail('scale2 header fill pixel mismatch: ' + JSON.stringify(fillPx))
console.log('  scale2 spacing/header fill PPM PASS')
NODE
check_ppm_ink "$S_DIR/scale2.ppm" 1600 800 50

# ---- 5. Partial/full redraw parity + hidden sidebar PPM -------------------
cat >"$S_DIR/redraw.txt" <<'SCRIPT'
focus ses_main
assist on
assist geometry
assist scroll bottom
assist geometry
assist scroll-section subagents down 1
assist sections
theme light
assist geometry
theme dark
assist off
SCRIPT
run_redraw() {
  rname=$1
  shift
  set +e
  TRICH_SECRET_TOKEN="$S_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
    PATH="$S_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
    --socket "$S_SOCK" --token-file "$S_TOKEN" --role edit --work "$S_WORK" \
    --no-syntax --exit-after-ready --profile-config "$S_CFG" \
    --script "$S_DIR/redraw.txt" \
    --ppm-step-dir "$S_DIR/steps-$rname" --ppm "$S_DIR/redraw-$rname.ppm" \
    --width 800 --height 180 "$@" \
    >"$S_DIR/redraw-$rname.out" 2>"$S_DIR/redraw-$rname.err"
  rrc=$?
  set -e
  [ "$rrc" -eq 0 ] || {
    echo "test: 176 redraw $rname exited $rrc" >&2
    cat "$S_DIR/redraw-$rname.out" "$S_DIR/redraw-$rname.err" >&2 || true
    exit 1
  }
}
run_redraw partial
run_redraw full --full-redraw
for ppm in "$S_DIR"/steps-partial/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  cmp -s "$ppm" "$S_DIR/steps-full/$base" ||
    fail "partial/full redraw PPM differs: $base"
done
echo "test: PASS spacing/header-fill partial/full redraw PPM parity"

# ---- 6. Token/secret/path non-leak ----------------------------------------
for f in "$S_DIR"/*.out "$S_DIR"/*.err "$S_DIR"/svc.out "$S_DIR"/svc.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    fail "capability token leaked into $f"
  fi
  if grep -Eq '^info host_assist.*'"$S_SECRET" "$f"; then
    fail "page content secret leaked into assist logs in $f"
  fi
done
for f in "$S_DIR"/*.ppm "$S_DIR"/steps-*/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    fail "capability token leaked into $f"
  fi
done
echo "test: PASS Assist spacing/header-fill non-leak"
echo "test: PASS Bred parity Assist spacing, header fills, pointer geometry, palettes, scale2"
