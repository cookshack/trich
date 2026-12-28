#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 173. Todo 144 Bred dir-size-thou Dir size column highlight:
# <1000 plain; 1000..999999 highlighted thousands group + plain remainder;
# >=1000000 plain millions + padded highlighted thousands group + plain
# remainder; no comma separators; files/dirs/links/marked/selected rows;
# unknown stat `?` plain; right alignment/fixed-width clipping; scroll_x
# clipping; narrow pane; scale=2; dark/light/modern-dark/modern-light PPM
# segment colors; live theme switch redraw; partial/full redraw parity;
# pointer size-cell hit unchanged; token/secret non-leak.

DS_DIR="$TMP/dir-size"
DS_RUNTIME="$DS_DIR/runtime"
DS_WORK="$DS_DIR/work"
DS_UNKNOWN="$DS_WORK/d0-unknown"
DS_SOCK="$DS_RUNTIME/context.sock"
DS_TOKEN="$DS_RUNTIME/token"
DS_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
DS_SECRET="DIR_SIZE_SECRET_144_SENTINEL"
mkdir -p "$DS_RUNTIME" "$DS_WORK" "$DS_UNKNOWN" "$DS_DIR/steps"
chmod 700 "$DS_RUNTIME"
printf 'sub\n' >"$DS_WORK/d0-unknown/inside.txt"
printf '%s\n' "$DS_SECRET" >"$DS_WORK/d0-unknown/secret.txt"
truncate -s 2 "$DS_WORK/f01-sz-2"
truncate -s 4 "$DS_WORK/f02-sz-4"
truncate -s 18 "$DS_WORK/f03-sz-18"
truncate -s 999 "$DS_WORK/f04-sz-999"
truncate -s 1000 "$DS_WORK/f05-sz-1000"
truncate -s 1001 "$DS_WORK/f06-sz-1001"
truncate -s 1234 "$DS_WORK/f07-sz-1234"
truncate -s 12345 "$DS_WORK/f08-sz-12345"
truncate -s 999999 "$DS_WORK/f09-sz-999999"
truncate -s 1000000 "$DS_WORK/f10-sz-1000000"
truncate -s 1234567 "$DS_WORK/f11-sz-1234567"
truncate -s 999999999 "$DS_WORK/f12-sz-999999999"
truncate -s 1234567890 "$DS_WORK/f13-sz-1234567890"
DS_LONG="f14-long-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
truncate -s 4 "$DS_WORK/$DS_LONG"
node - "$DS_WORK/f15-link-1234" <<'NODE'
const fs = require('fs')
fs.symlinkSync('t'.repeat(1234), process.argv[2])
NODE
chmod 0644 "$DS_WORK"/f*-sz-* "$DS_WORK/$DS_LONG"

"$GO_WRAPPER" --service socket --runtime-dir "$DS_RUNTIME" \
  --work "$DS_WORK" --context-id ctx-host-dir-size --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$DS_FIXTURE" \
  >"$DS_DIR/svc.out" 2>"$DS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$DS_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 173 service exited early" >&2
    cat "$DS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$DS_SOCK" ] || {
  echo "test: 173 service socket missing" >&2
  cat "$DS_DIR/svc.err" >&2 || true
  exit 1
}
DS_TOKEN_VALUE=$(cat "$DS_TOKEN")

run_ds_host() {
  h_name=$1
  h_script=$2
  shift 2
  mkdir -p "$DS_DIR/steps/$h_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${DS_WAYLAND_DISPLAY:-wayland-test}" \
    timeout 40 "$BIN" --socket "$DS_SOCK" --token-file "$DS_TOKEN" --role edit \
    --work "$DS_WORK" --exit-after-ready --script "$h_script" \
    --ppm-step-dir "$DS_DIR/steps/$h_name" --ppm "$DS_DIR/$h_name.ppm" \
    "$@" >"$DS_DIR/$h_name.out" 2>"$DS_DIR/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 173 host $h_name exited $h_rc" >&2
    cat "$DS_DIR/$h_name.out" "$DS_DIR/$h_name.err" >&2 || true
    tail -30 "$DS_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$DS_DIR/$h_name.err" || {
    echo "test: 173 host $h_name missing ready stage" >&2
    cat "$DS_DIR/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$DS_DIR/$h_name.out"; then
    echo "test: 173 host $h_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$DS_DIR/$h_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$DS_DIR/$h_name.out"; then
    echo "test: 173 host $h_name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$DS_DIR/$h_name.out" >&2 || true
    exit 1
  fi
}

cat >"$DS_DIR/base.txt" <<EOF
open-dir .
scroll-to-x 0
dir sort name
dir clear-marks
dir mark f11-sz-1234567
dir reveal $DS_WORK/f08-sz-12345
EOF
cat >"$DS_DIR/live.txt" <<EOF
open-dir .
scroll-to-x 0
dir sort name
dir clear-marks
dir mark f11-sz-1234567
dir reveal $DS_WORK/f08-sz-12345
theme light
theme modern-dark
theme modern-light
theme dark
EOF
cat >"$DS_DIR/click.txt" <<EOF
open-dir $DS_WORK
scroll-to-x 0
dir sort name
dir clear-marks
dir mark f11-sz-1234567
dir reveal $DS_WORK/f08-sz-12345
click active 9 35
EOF
cat >"$DS_DIR/narrow.txt" <<EOF
open-dir .
dir sort name
scroll-to-x 0
scroll-x 35
EOF

# Static palette captures (dark/light/modern-dark/modern-light) at 800x500.
run_ds_host dark "$DS_DIR/base.txt" --width 800 --height 500
run_ds_host light "$DS_DIR/base.txt" --width 800 --height 500 --theme light
run_ds_host modern-dark "$DS_DIR/base.txt" --width 800 --height 500 \
  --theme modern-dark
run_ds_host modern-light "$DS_DIR/base.txt" --width 800 --height 500 \
  --theme modern-light

# Live palette switch run + forced full-redraw parity, plus pointer cell hit.
run_ds_host live "$DS_DIR/live.txt" --width 800 --height 500
run_ds_host live-full "$DS_DIR/live.txt" --width 800 --height 500 --full-redraw

# Narrow pane: right-edge clipping + horizontal scroll left clipping.
run_ds_host narrow "$DS_DIR/narrow.txt" --width 390 --height 400

# Scale=2 under a private headless Weston (modern-light).
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-ds2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$DS_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-ds2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$DS_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
DS_W2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-ds2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-ds2" ] || {
  echo "test: 173 scale2 weston socket missing" >&2
  cat "$DS_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$DS_W2_PID" 2>/dev/null || true
  kill -KILL -"$DS_W2_PID" 2>/dev/null || true
  exit 1
}
DS_WAYLAND_DISPLAY=wayland-test-ds2 \
  run_ds_host scale2 "$DS_DIR/base.txt" --width 800 --height 500 \
  --theme modern-light
kill -TERM -"$DS_W2_PID" 2>/dev/null || true
i=0
while kill -0 "$DS_W2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done
kill -KILL -"$DS_W2_PID" 2>/dev/null || true
wait "$DS_W2_PID" 2>/dev/null || true

# Unknown stat `?`: a read-only/no-exec search directory lists names but
# fstatat fails, so the service emits mode=0 and host renders plain `?`.
chmod 0400 "$DS_UNKNOWN"
cat >"$DS_DIR/unknown.txt" <<'EOF'
open-dir d0-unknown
dir sort name
EOF
set +e
run_ds_host unknown "$DS_DIR/unknown.txt" --width 800 --height 400
DS_UNKNOWN_RC=$?
set -e
chmod 0700 "$DS_UNKNOWN"
[ "$DS_UNKNOWN_RC" -eq 0 ] || exit 1

# Pointer size-cell hit check runs last so its opened editable view cannot
# alter later Dir frame captures on the shared service session.
run_ds_host click "$DS_DIR/click.txt" --width 800 --height 500

DS_DIR="$DS_DIR" DS_WORK="$DS_WORK" DS_TOKEN_VALUE="$DS_TOKEN_VALUE" \
DS_SECRET="$DS_SECRET" DS_LONG="$DS_LONG" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.DS_DIR
const work = process.env.DS_WORK
function fail(msg) { console.error('test: 173 ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }

function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  check(max === 255, 'bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos), file }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function countColor(im, color, x0, y0, x1, y1) {
  let n = 0
  const X0 = Math.max(0, Math.floor(x0)), X1 = Math.min(im.w, Math.ceil(x1))
  const Y0 = Math.max(0, Math.floor(y0)), Y1 = Math.min(im.h, Math.ceil(y1))
  for (let y = Y0; y < Y1; y++) {
    for (let x = X0; x < X1; x++) {
      if (eq(px(im, x, y), color)) n++
    }
  }
  return n
}
function parseLines(file) { return fs.readFileSync(file, 'utf8').split('\n') }
function parseSteps(file) {
  const steps = {}
  let pending = []
  for (const line of parseLines(file)) {
    if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        pending.push(line)
        steps[Number(m[1])] = pending
        pending = []
        continue
      }
    }
    pending.push(line)
  }
  return steps
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function geomOf(outFile) {
  const lines = parseLines(outFile)
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const vm = vp.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!vm) fail('missing viewport line in ' + outFile)
  const paneLine = lines.find(l => /^info service_pane /.test(l)) || ''
  const pm = paneLine.match(/ pane=([^ ]+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=/)
  if (!pm) fail('missing service_pane geometry in ' + outFile + ': ' + paneLine)
  const scale = Number(vm[3]), cell = Number(vm[4]), lineH = Number(vm[5])
  const contentTop = Number(vm[6])
  const cols = Number(vm[1])
  const paneX = Number(pm[2]), paneY = Number(pm[3])
  const margin = 8 * scale
  return {
    scale, cell, lineH, contentTop, cols, paneX, paneY, margin,
    textX0: margin + paneX * cell + 4 * scale,
    rowY: (row) => contentTop + (paneY + 1 + row) * lineH,
  }
}
function cellBand(im, g, col, row, scrollX) {
  const x0 = g.textX0 + (col - scrollX) * g.cell
  const x1 = x0 + g.cell
  const y0 = g.rowY(row)
  return { x0, y0, x1, y1: y0 + g.lineH }
}
function colorBand(im, color, band) {
  return countColor(im, color, band.x0, band.y0, band.x1, band.y1)
}

// Bred makeF/size() reference segments + host right alignment width 9.
function expectedSize(size) {
  if (size < 1000) return [ { text: String(size), hi: false } ]
  if (size < 1000000) {
    return [
      { text: String(Math.floor((size % 1000000) / 1000)), hi: true },
      { text: String(size % 1000).padStart(3, '0'), hi: false },
    ]
  }
  return [
    { text: String(Math.floor(size / 1000000)), hi: false },
    { text: String(Math.floor((size % 1000000) / 1000)).padStart(3, '0'), hi: true },
    { text: String(size % 1000).padStart(3, '0'), hi: false },
  ]
}
function expectedChars(size) {
  const chars = []
  for (const seg of expectedSize(size))
    for (const ch of seg.text) chars.push({ ch, hi: seg.hi })
  return chars
}
const PALETTES = {
  dark: {
    plain: [ 0x93, 0xa1, 0xa1 ], hi: [ 0x2a, 0xa1, 0x98 ],
    markedBg: [ 0x15, 0x41, 0x4b ], selectedBg: [ 0x08, 0x3e, 0x55 ],
  },
  light: {
    plain: [ 0x58, 0x6e, 0x75 ], hi: [ 0x2a, 0xa1, 0x98 ],
    markedBg: [ 0xee, 0xe8, 0xd5 ], selectedBg: [ 0xcb, 0xe1, 0xdf ],
  },
  'modern-dark': {
    plain: [ 0xc9, 0xd1, 0xd9 ], hi: [ 0xff, 0x7b, 0x72 ],
    markedBg: [ 0x27, 0x29, 0x2d ], selectedBg: [ 0x18, 0x39, 0x60 ],
  },
  'modern-light': {
    plain: [ 0x24, 0x29, 0x2f ], hi: [ 0xcf, 0x22, 0x2e ],
    markedBg: [ 0xea, 0xea, 0xea ], selectedBg: [ 0xd1, 0xde, 0xee ],
  },
}

// Fixture row order under `dir sort name` (directories first, then files).
const dirSize = fs.lstatSync(path.join(work, 'd0-unknown')).size
const rows = [
  { name: 'd0-unknown', size: dirSize, kind: 'dir', row: 0 },
  { name: 'f01-sz-2', size: 2, kind: 'file', row: 1 },
  { name: 'f02-sz-4', size: 4, kind: 'file', row: 2 },
  { name: 'f03-sz-18', size: 18, kind: 'file', row: 3 },
  { name: 'f04-sz-999', size: 999, kind: 'file', row: 4 },
  { name: 'f05-sz-1000', size: 1000, kind: 'file', row: 5 },
  { name: 'f06-sz-1001', size: 1001, kind: 'file', row: 6 },
  { name: 'f07-sz-1234', size: 1234, kind: 'file', row: 7 },
  { name: 'f08-sz-12345', size: 12345, kind: 'file', row: 8 },
  { name: 'f09-sz-999999', size: 999999, kind: 'file', row: 9 },
  { name: 'f10-sz-1000000', size: 1000000, kind: 'file', row: 10 },
  { name: 'f11-sz-1234567', size: 1234567, kind: 'file', row: 11 },
  { name: 'f12-sz-999999999', size: 999999999, kind: 'file', row: 12 },
  { name: 'f13-sz-1234567890', size: 1234567890, kind: 'file', row: 13 },
  { name: process.env.DS_LONG, size: 4, kind: 'file', row: 14 },
  { name: 'f15-link-1234', size: 1234, kind: 'link', row: 15 },
]

function checkSizeRow(im, g, palette, rowInfo, scrollX, opts) {
  const pal = PALETTES[palette]
  const chars = expectedChars(rowInfo.size)
  const width = 9
  const clipped = chars.length > width
  const shown = clipped ? chars.slice(0, width) : chars
  const startCol = 31 + width - shown.length
  let hiPx = 0, plainPx = 0
  for (let i = 0; i < shown.length; i++) {
    const col = startCol + i
    const vis = opts && opts.visibleCols !== undefined
      ? { min: opts.minVisible || 0, max: opts.visibleCols }
      : null
    const band = cellBand(im, g, col, rowInfo.row, scrollX)
    if (vis && (col < vis.min || col >= vis.max)) {
      // Off-pane columns are clipped; never check their pixels as visible.
      const hiOff = colorBand(im, pal.hi, band)
      if (hiOff !== 0)
        fail(rowInfo.name + ' highlighted pixels in clipped/offscreen col ' + col)
      continue
    }
    const c = shown[i].hi ? pal.hi : pal.plain
    const n = colorBand(im, c, band)
    if (n <= 0)
      fail(rowInfo.name + ' size=' + rowInfo.size + ' col=' + col +
           ' expected ' + (shown[i].hi ? 'highlight' : 'plain') + ' pixels, got 0')
    if (shown[i].hi) hiPx += n; else plainPx += n
  }
  return { hiPx, plainPx, chars: shown.length }
}

function assertPaletteRun(name, palette) {
  const im = readPPM(path.join(dir, name + '.ppm'))
  const g = geomOf(path.join(dir, name + '.out'))
  const pal = PALETTES[palette]
  let totalHi = 0, totalPlain = 0
  for (const r of rows) {
    const got = checkSizeRow(im, g, palette, r, 0)
    totalHi += got.hiPx
    totalPlain += got.plainPx
  }
  // Selected row f08-sz-12345 and marked row f11-sz-1234567 keep both row
  // fill and highlighted thousands-group pixels in the size column.
  const sizeBand = (row) => ({
    x0: g.textX0 + 31 * g.cell,
    x1: g.textX0 + 40 * g.cell,
    y0: g.rowY(row),
    y1: g.rowY(row) + g.lineH,
  })
  const selBg = countColor(im, pal.selectedBg, g.textX0, g.rowY(8),
                           im.w - g.margin, g.rowY(8) + g.lineH)
  const markBg = countColor(im, pal.markedBg, g.textX0, g.rowY(11),
                            im.w - g.margin, g.rowY(11) + g.lineH)
  const selHi = colorBand(im, pal.hi, sizeBand(8))
  const markHi = colorBand(im, pal.hi, sizeBand(11))
  check(selBg > 100, name + ' selected row background missing: ' + selBg)
  check(markBg > 100, name + ' marked row background missing: ' + markBg)
  check(selHi > 0, name + ' selected row highlight missing: ' + selHi)
  check(markHi > 0, name + ' marked row highlight missing: ' + markHi)
  // Unknown `?` probe in the dedicated unknown run is checked separately.
  console.log('  dir-size ' + name + ' palette=' + palette +
              ' size highlight/plain pixels=' + totalHi + '/' + totalPlain +
              ' selected/marked bg+hi=' + selBg + '/+'+ selHi + ' ' +
              markBg + '/+'+ markHi + ' PASS')
}

for (const p of [ 'dark', 'light', 'modern-dark', 'modern-light' ])
  assertPaletteRun(p, p)

// Live theme switch PPMs equal the corresponding static palette frames.
// Step 4 = dark state, 5 = light, 6 = modern-dark, 7 = modern-light,
// 8 = dark again; 9 = pointer size-cell click opens f08.
const staticPpm = {
  dark: fs.readFileSync(path.join(dir, 'dark.ppm')),
  light: fs.readFileSync(path.join(dir, 'light.ppm')),
  'modern-dark': fs.readFileSync(path.join(dir, 'modern-dark.ppm')),
  'modern-light': fs.readFileSync(path.join(dir, 'modern-light.ppm')),
}
const liveChecks = [
  [ 6, 'dark' ], [ 7, 'light' ], [ 8, 'modern-dark' ],
  [ 9, 'modern-light' ], [ 10, 'dark' ],
]
for (const [ step, pal ] of liveChecks) {
  const f = path.join(dir, 'steps', 'live', 'step-' + String(step).padStart(2, '0') + '.ppm')
  check(fs.existsSync(f), 'missing live step PPM ' + f)
  check(fs.readFileSync(f).equals(staticPpm[pal]),
        'live theme step ' + step + ' differs from static ' + pal)
  const ff = path.join(dir, 'steps', 'live-full', 'step-' +
                       String(step).padStart(2, '0') + '.ppm')
  check(fs.existsSync(ff), 'missing live-full step PPM ' + ff)
  check(fs.readFileSync(f).equals(fs.readFileSync(ff)),
        'partial/full redraw mismatch at live step ' + step)
}
const liveSteps = parseSteps(path.join(dir, 'live.out'))
one(liveSteps[7] || [], /^info host_theme theme=light source=script$/,
    'live script light theme log')
one(liveSteps[8] || [], /^info host_theme theme=modern-dark source=script palette=modern mode=dark$/,
    'live script modern-dark theme log')
one(liveSteps[9] || [], /^info host_theme theme=modern-light source=script palette=modern mode=light$/,
    'live script modern-light theme log')
one(liveSteps[10] || [], /^info host_theme theme=dark source=script$/,
    'live script dark theme log')
const clickSteps = parseSteps(path.join(dir, 'click.out'))
one(clickSteps[7] || [],
    /^info dir_click action=open source=pointer .* line=8 col=35 .*name="f08-sz-12345" kind=file/,
    'pointer size-cell click hit unchanged')
one(parseLines(path.join(dir, 'click.out')),
    /^info window_request .*op=dir .*"action":"select","index":8/,
    'pointer size-cell click select request')
one(parseLines(path.join(dir, 'click.out')),
    /^info window_request .*op=dir .*"action":"open","replace":true/,
    'pointer size-cell click open request')
console.log('  dir-size live palette switch == static PPMs + partial/full parity + pointer cell hit PASS')

// Narrow pane: right-edge clipping at scroll 0, then scroll_x=35 left
// clipping keeps visible highlighted digits and drops clipped ones.
{
  const outFile = path.join(dir, 'narrow.out')
  const g = geomOf(outFile)
  check(g.cols < 40 && g.cols >= 37,
        'narrow viewport cols expected 37..39 got ' + g.cols)
  const im0 = readPPM(path.join(dir, 'steps', 'narrow', 'step-03.ppm'))
  const row11 = rows.find(r => r.name === 'f11-sz-1234567')
  // Initial scroll 0: highlight cols 34-36 visible, right remainder clipped
  // at the pane edge (col 38-39 outside cols).
  let hi0 = 0
  for (const col of [ 34, 35, 36 ])
    hi0 += colorBand(im0, PALETTES.dark.hi, cellBand(im0, g, col, 11, 0))
  check(hi0 > 0, 'narrow initial highlighted digits missing: ' + hi0)
  for (let col = 37; col < 40; col++) {
    const band = cellBand(im0, g, col, 11, 0)
    if (col >= g.cols) {
      const n = colorBand(im0, PALETTES.dark.hi, band)
      check(n === 0, 'narrow clipped right col ' + col + ' has highlight pixels ' + n)
    }
  }
  const lines = parseLines(outFile)
  const pane = [ ...lines ].reverse().find(l => /^info service_pane /.test(l)) || ''
  const sm = pane.match(/ scroll_x=(-?\d+) /)
  check(sm && Number(sm[1]) === 35,
        'narrow scroll-x expected 35 got ' + (sm ? sm[1] : 'missing'))
  const im1 = readPPM(path.join(dir, 'steps', 'narrow', 'step-04.ppm'))
  // At scroll_x=35 the row's cols 33..39 map to visual cols -2..4:
  // visible highlighted '3','4' at visual 0,1; plain '5','6','7' at 2..4.
  const scrollX = 35
  for (const visCol of [ 0, 1 ]) {
    const physicalCol = visCol + scrollX
    const n = colorBand(im1, PALETTES.dark.hi, cellBand(im1, g, physicalCol, 11, scrollX))
    check(n > 0, 'narrow scroll highlight visual col ' + visCol + ' missing')
  }
  for (const visCol of [ 2, 3, 4 ]) {
    const physicalCol = visCol + scrollX
    const band = cellBand(im1, g, physicalCol, 11, scrollX)
    check(colorBand(im1, PALETTES.dark.plain, band) > 0,
          'narrow scroll plain visual col ' + visCol + ' missing')
    check(colorBand(im1, PALETTES.dark.hi, band) === 0,
          'narrow scroll highlight leaked into plain visual col ' + visCol)
  }
  console.log('  dir-size narrow clip cols=' + g.cols + ' scroll_x=35 hi0=' +
              hi0 + ' PASS')
}

// Scale=2 modern-light probes.
{
  const outFile = path.join(dir, 'scale2.out')
  const g = geomOf(outFile)
  check(g.scale === 2, 'scale2 viewport scale missing: ' + g.scale)
  const im = readPPM(path.join(dir, 'scale2.ppm'))
  check(im.w === 800 * g.scale && im.h === 500 * g.scale,
        'scale2 PPM dimensions unexpected ' + im.w + 'x' + im.h)
  let hi = 0
  for (const r of rows) hi += checkSizeRow(im, g, 'modern-light', r, 0).hiPx
  check(hi > 0, 'scale2 modern-light highlight pixels missing')
  const pal = PALETTES['modern-light']
  check(countColor(im, pal.selectedBg, g.textX0, g.rowY(8),
                   im.w - g.margin, g.rowY(8) + g.lineH) > 100,
        'scale2 selected background missing')
  check(countColor(im, pal.markedBg, g.textX0, g.rowY(11),
                   im.w - g.margin, g.rowY(11) + g.lineH) > 100,
        'scale2 marked background missing')
  console.log('  dir-size scale2 modern-light cell=' + g.cell.toFixed(2) +
              ' hi=' + hi + ' PASS')
}

// Unknown stat `?` run: size cell col 39 plain `?`, no highlight anywhere in
// the size band; all unknown fields plain.
{
  const outFile = path.join(dir, 'unknown.out')
  const g = geomOf(outFile)
  const im = readPPM(path.join(dir, 'unknown.ppm'))
  const pal = PALETTES.dark
  const qBand = cellBand(im, g, 39, 0, 0)
  check(colorBand(im, pal.plain, qBand) > 0, 'unknown ? plain pixels missing')
  let hi = 0, plainOther = 0
  for (let col = 31; col < 39; col++) {
    const band = cellBand(im, g, col, 0, 0)
    hi += colorBand(im, pal.hi, band)
    plainOther += colorBand(im, pal.plain, band)
  }
  check(hi === 0, 'unknown ? row has highlight pixels: ' + hi)
  check(plainOther === 0, 'unknown ? size digits leaked before ?: ' + plainOther)
  console.log('  dir-size unknown stat ? plain pixels=' +
              colorBand(im, pal.plain, qBand) + ' PASS')
}

// Token/secret non-leak across logs, stderr, and PPMs.
const token = process.env.DS_TOKEN_VALUE || ''
const secret = process.env.DS_SECRET || ''
function walk(d) {
  const out = []
  for (const ent of fs.readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, ent.name)
    if (ent.isDirectory()) out.push(...walk(p))
    else out.push(p)
  }
  return out
}
for (const f of walk(dir)) {
  if (!/\.(out|err|ppm)$/.test(f)) continue
  const buf = fs.readFileSync(f)
  if (token && buf.includes(Buffer.from(token)))
    fail('token leaked into ' + path.relative(dir, f))
  if (secret && buf.includes(Buffer.from(secret)))
    fail('secret leaked into ' + path.relative(dir, f))
}
console.log('  dir-size token/secret non-leak PASS')
console.log('test: PASS 173 dir-size thousands highlight (Bred dir-size-thou)')
NODE

check_ppm_ink "$DS_DIR/dark.ppm" 800 500 100
check_ppm_ink "$DS_DIR/light.ppm" 800 500 100
check_ppm_ink "$DS_DIR/modern-dark.ppm" 800 500 100
check_ppm_ink "$DS_DIR/modern-light.ppm" 800 500 100
check_ppm_ink "$DS_DIR/steps/scale2/step-06.ppm" 1600 1000 100
check_ppm_ink "$DS_DIR/unknown.ppm" 800 400 100
echo "test: PASS 173 Bred Dir size thousands highlight under Weston"
