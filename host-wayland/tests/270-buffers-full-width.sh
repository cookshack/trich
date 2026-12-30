#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Buffers rows size their mode/name columns from the pane width and give the
# path the remaining width (ellipsis only at the right edge), instead of the
# old fixed 8/22-column cuts.  A long buffer name is visible past column 22 in
# a wide pane; a narrow pane shrinks the name and fills the pane width.

BW_DIR="$TMP/buffers-width"
BW_RUNTIME="$BW_DIR/runtime"
BW_WORK=$(mktemp -d /tmp/bw-XXXXXX)
BW_SOCK="$BW_RUNTIME/context.sock"
BW_TOKEN="$BW_RUNTIME/token"
BW_NAME="long-buffer-name-0123456789abcdefghij.txt"
BW_NAME_LEN=${#BW_NAME}
mkdir -p "$BW_RUNTIME" "$BW_DIR/wide-steps" "$BW_DIR/narrow-steps"
chmod 700 "$BW_RUNTIME"
trap 'rm -rf "$BW_WORK"; cleanup' EXIT INT TERM
printf 'long name\n' >"$BW_WORK/$BW_NAME"
printf 'short\n' >"$BW_WORK/s.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$BW_RUNTIME" --work "$BW_WORK" \
  --context-id ctx-host-buffers-width --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$BW_DIR/svc.out" 2>"$BW_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$BW_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$BW_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$BW_SOCK" ] || { cat "$BW_DIR/svc.err" >&2; exit 1; }
BW_TOKEN_VALUE=$(cat "$BW_TOKEN")

cat >"$BW_DIR/script.txt" <<SCRIPT
open-file $BW_NAME 1 1
buffers open
buffers filter long-buffer
buffers status
SCRIPT

run_host() {
  width=$1
  steps=$2
  out=$3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
    --socket "$BW_SOCK" --token-file "$BW_TOKEN" --role edit --work "$BW_WORK" \
    --exit-after-ready --script "$BW_DIR/script.txt" \
    --ppm-step-dir "$steps" --ppm "$BW_DIR/run-$width.ppm" \
    --width "$width" --height 400 >"$out" 2>"$BW_DIR/run-$width.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: buffers width host ($width) rc=$rc" >&2
    cat "$out" "$BW_DIR/run-$width.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$out"; then
    echo "test: buffers width script rejected an action ($width)" >&2
    grep 'script_step .*response_ok=0' "$out" >&2 || true
    exit 1
  fi
  if grep -Fq "$BW_TOKEN_VALUE" "$out" "$BW_DIR/run-$width.err" \
      "$BW_DIR/run-$width.ppm" "$steps"/*.ppm; then
    echo "test: buffers width leaked capability token ($width)" >&2
    exit 1
  fi
}

run_host 1400 "$BW_DIR/wide-steps" "$BW_DIR/wide.out"
run_host 700 "$BW_DIR/narrow-steps" "$BW_DIR/narrow.out"

BW_NAME_LEN="$BW_NAME_LEN" BW_DIR="$BW_DIR" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.BW_DIR
const nameLen = Number(process.env.BW_NAME_LEN)
function fail(m) { console.error('test: buffers width ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
function cellAt(im, x, y) {
  const i = (y * im.w + x) * 3
  return [im.d[i], im.d[i + 1], im.d[i + 2]].join(',')
}
function analyze(tag) {
  const out = Fs.readFileSync(Path.join(dir, tag + '.out'), 'utf8').split('\n')
  const viewport = out.find(l => /^info viewport cols=\d+ rows=\d+ /.test(l))
  const vm = viewport && viewport.match(/cell=([\d.]+) /)
  if (!vm) fail(tag + ' viewport cell metric missing')
  const cell = Number(vm[1])
  const modelines = out.filter(l => /^info host_modeline .*surface=buffers /.test(l))
  let bgeom = null
  for (const l of modelines) {
    const m = l.match(/ row_y=(\d+) row_h=(\d+) /)
    if (m) bgeom = [+m[1], +m[2]]
  }
  if (!bgeom) fail(tag + ' Buffers modeline geometry missing')
  const item = out.find(l => l.startsWith('info buffers_item ') &&
    new RegExp(' name_len=' + nameLen + ' ').test(l))
  if (!item) fail(tag + ' long-name buffers_item missing')
  const pm = item.match(/ path_len=(\d+) /)
  if (!pm) fail(tag + ' buffers_item path_len missing')
  const pathLen = Number(pm[1])
  const statusStep = out.filter(l => l.startsWith('info script_step '))
    .map(l => l.match(/ index=(\d+) command=buffers status /))
    .filter(Boolean).pop()
  if (!statusStep) fail(tag + ' buffers status script step missing')
  const ppmFile = Path.join(dir, tag + '-steps',
                            'step-' + String(Number(statusStep[1])).padStart(2, '0') + '.ppm')
  if (!Fs.existsSync(ppmFile)) fail(tag + ' step PPM missing: ' + ppmFile)
  const im = readPPM(ppmFile)
  const contentTop = bgeom[0] + bgeom[1]
  const bg = cellAt(im, im.w - 10, im.h - 10)
  let selY0 = -1, selY1 = -1
  for (let y = contentTop; y < im.h - 4; y++) {
    let bgCount = 0
    for (let x = 0; x < im.w; x++)
      if (cellAt(im, x, y) === bg) bgCount++
    if (bgCount < im.w / 2) {
      if (selY0 < 0) selY0 = y
      selY1 = y
    }
  }
  if (selY0 < 0) fail(tag + ' selected row band missing')
  const fill = cellAt(im, im.w / 2, selY0)
  let fx0 = im.w, fx1 = -1
  for (let x = 0; x < im.w; x++)
    if (cellAt(im, x, (selY0 + selY1) >> 1) === fill) {
      if (x < fx0) fx0 = x
      if (x > fx1) fx1 = x
    }
  if (fx0 > 4 + cell || fx1 < im.w - 8 - 2 * cell)
    fail(tag + ' selected row fill does not span pane: ' + fx0 + '..' + fx1)
  let rightmost = -1
  for (let x = fx0 + 2; x < fx1 - 1; x++)
    if (cellAt(im, x, (selY0 + selY1) >> 1) !== fill)
      rightmost = x
  if (rightmost < 0) fail(tag + ' Buffers row text ink missing')
  return { cell, width: im.w, rightmost, pathLen }
}

const wide = analyze('wide')
// New layout: suffix starts at 8px + 6 prefix cols (marker icon gap icon gap).
// Old fixed row ended at 8 + (6 + 8 + 2 + 22 + 2 + pathLen) * cell, cutting the
// 41-column name at 22; the full-width row ends at 8 + (6 + 4 + 2 + nameLen +
// 2 + pathLen) * cell.
const oldEndCols = 6 + 8 + 2 + 22 + 2 + wide.pathLen
const newEndCols = 6 + 4 + 2 + nameLen + 2 + wide.pathLen
const oldEndX = 8 + oldEndCols * wide.cell
const newEndX = 8 + newEndCols * wide.cell
if (wide.rightmost <= oldEndX + 4 * wide.cell)
  fail('wide Buffers row still cut at old 22-column name: ink=' +
       wide.rightmost + ' oldEnd=' + oldEndX.toFixed(1) +
       ' newEnd=' + newEndX.toFixed(1))
if (wide.rightmost > newEndX + 2 * wide.cell)
  fail('wide Buffers row exceeded full column width: ink=' + wide.rightmost +
       ' newEnd=' + newEndX.toFixed(1))
console.log('  buffers width wide rows use full content width: ink=' +
            wide.rightmost + ' oldEnd=' + oldEndX.toFixed(1) +
            ' newEnd=' + newEndX.toFixed(1))
const narrow = analyze('narrow')
if (narrow.rightmost < narrow.width - 8 - 3 * narrow.cell)
  fail('narrow Buffers row did not use full pane width: ink=' +
       narrow.rightmost + ' width=' + narrow.width)
console.log('  buffers width narrow rows reach pane right edge: ink=' +
            narrow.rightmost + ' width=' + narrow.width)
NODE

printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$BW_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$BW_SOCK" --token-file "$BW_TOKEN" --role command \
  --session ses_bw_quit <"$BW_DIR/quit.jsonl" \
  >"$BW_DIR/quit.out" 2>"$BW_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: buffers width service quit rc=$rc" >&2; exit 1; }
echo "test: PASS native Buffers row full-width columns (wide/narrow)"
