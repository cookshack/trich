#!/bin/sh
# weight: 3000
set -eu

. "$(dirname "$0")/lib.sh"

# 236. GAP-09 native Cuts/kill-list view: shared service kill ring newest-first
# listing, open/reuse/refresh/bury, Enter and click insertion into the target
# editable buffer without mutating the ring, Missing cut on empty/absent
# selection, C-c C-r binding, logs/PPM and token/secret non-leak.

CUTS_DIR="$TMP/cuts236"
CUTS_WORK="$CUTS_DIR/work"
SECRET="CUTS_FILE_SECRET_236"
mkdir -p "$CUTS_WORK"
printf 'alpha one\n' >"$CUTS_WORK/a.txt"
printf 'beta two\n' >"$CUTS_WORK/b.txt"
printf 'target %s\n' "$SECRET" >"$CUTS_WORK/c.txt"
printf 'four\n' >"$CUTS_WORK/d.txt"
printf 'empty target\n' >"$CUTS_WORK/e.txt"
printf 'gamma three\n' >"$CUTS_WORK/f.txt"
printf 'five\n' >"$CUTS_WORK/g.txt"
printf 'six\n' >"$CUTS_WORK/h.txt"
ML_SECRET="CUTS_ML_SECRET_238"
printf 'TOP\n\nmid\tTAB\nend %s\n' "$ML_SECRET" >"$CUTS_WORK/ml.txt"
for n in 0 1 2 3 4; do : >"$CUTS_WORK/mt$n.txt"; done
: >"$CUTS_WORK/mr_target.txt"
for n in $(seq 0 19); do printf 'L%02d\n' "$n" >"$CUTS_WORK/mn$n.txt"; done
: >"$CUTS_WORK/sc0.txt"
: >"$CUTS_WORK/sc1.txt"
: >"$CUTS_WORK/nr.txt"

fail() { echo "test: 238 cuts $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }
not_fixed() { if grep -qF -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

start_service() {
  name=$1
  d="$CUTS_DIR/$name"
  mkdir -p "$d/runtime" "$d/steps"
  chmod 700 "$d/runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$d/runtime" \
    --work "$CUTS_WORK" --context-id "ctx-236-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$d/svc.out" 2>"$d/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 238 service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 238 service $name socket missing" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
}

stop_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_host_full() {
  name=$1
  script=$2
  width=$3
  height=$4
  shift 4
  d="$CUTS_DIR/$name"
  start_service "$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
    --socket "$d/runtime/context.sock" --token-file "$d/runtime/token" \
    --role edit --exit-after-ready --script "$script" \
    --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width "$width" --height "$height" --no-syntax "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  stop_service
  if [ "$rc" -ne 0 ]; then
    echo "test: 238 host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 238 host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$d/host.out"; then
    echo "test: 238 host $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$d/host.out" >&2 || true
    exit 1
  fi
}

run_host() {
  name=$1
  script=$2
  shift 2
  run_host_full "$name" "$script" 800 400 "$@"
}

run_core() {
  name=$1
  script=$2
  d="$CUTS_DIR/$name"
  mkdir -p "$d/steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${WL_DISPLAY:-wayland-test}" \
    timeout 55 "$BIN" --exit-after-ready --text "core alpha" \
    --script "$script" --ppm "$d/final.ppm" \
    --width 800 --height 400 --no-syntax \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 238 core host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 238 core host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

cat >"$CUTS_DIR/main.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-k
open-file b.txt 1 1
key C-a
key C-k
open-file c.txt 1 1
key C-c
key C-r
cuts status
command list
command run cuts
cuts status
key g
cuts status
key Down
key Up
key Enter
key C-x C-s
open-file d.txt 1 1
key C-c C-r
cuts status
click-at 120 105
key C-x C-s
open-file h.txt 1 1
key C-y
key C-x C-s
open-file f.txt 1 1
key C-k
open-file g.txt 1 1
key C-c C-r
cuts status
key g
cuts status
cuts list
key Enter
key C-x C-s
SCRIPT
run_host main "$CUTS_DIR/main.txt" --theme dark

M="$CUTS_DIR/main/host.out"
# Open/reuse/refresh/status logging (never cut contents).
has_re "$M" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 truncated=0 source=key no_mutation=1$' "C-c C-r opens Cuts newest-first"
has_re "$M" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=1 reused=1 refreshed=1 truncated=0 source=direct no_mutation=1$' "cuts command reuses/refreshes view"
has_re "$M" '^info cuts_status active=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=1 truncated=0 source=script$' "cuts status after reuse"
has_re "$M" '^info cuts_item index=0 bytes=8 truncated=0$' "newest cut metadata"
has_re "$M" '^info cuts_item index=1 bytes=9 truncated=0$' "older cut metadata"
has_re "$M" '^info cuts_refresh ok=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=2 truncated=0 source=key no_mutation=1$' "g refreshes Cuts"
has_re "$M" '^info cuts_select action=select ok=1 index=1 old=0 count=2 scroll=0 source=key no_mutation=1$' "Down selects second cut"
has_re "$M" '^info cuts_select action=select ok=1 index=0 old=1 count=2 scroll=0 source=key no_mutation=1$' "Up selects first cut"
has_re "$M" '^info cuts_close action=bury pane=pane-[0-9]+ mode_key=cuts count=2 selection=0 scroll=0 generation=2 source=key$' "Enter buries Cuts after insert"
has_re "$M" '^info cuts_insert action=insert ok=1 index=0 bytes=8 source=key focus=[^ ]+ seq=[0-9]+ code= result=ok no_mutation=0$' "Enter inserts selected cut"
has_re "$M" '^info cuts_insert action=insert ok=1 index=1 bytes=9 source=pointer focus=[^ ]+ seq=[0-9]+ code= result=ok no_mutation=0$' "click inserts clicked cut"
has_re "$M" '^info cuts_select action=select ok=1 index=1 old=0 count=2 scroll=0 source=pointer no_mutation=1$' "click selects clicked row"
has_re "$M" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=3 total_bytes=28 selection=0 scroll=0 rows=[0-9]+ generation=[0-9]+ reused=1 refreshed=0 truncated=0 source=key no_mutation=1$' "reopen after new cut newest-first"
has_re "$M" '^info cuts_refresh ok=1 pane=pane-[0-9]+ mode_key=cuts count=3 total_bytes=28 selection=0 scroll=0 rows=[0-9]+ generation=[0-9]+ truncated=0 source=key no_mutation=1$' "g refreshes after new cut"
has_re "$M" '^info cuts_item index=0 bytes=11 truncated=0$' "newest cut item after refresh"
[ "$(cat "$CUTS_WORK/c.txt")" = "beta twotarget $SECRET" ] || fail "Enter insert target mismatch: $(cat "$CUTS_WORK/c.txt")"
[ "$(cat "$CUTS_WORK/d.txt")" = "alpha onefour" ] || fail "click insert target mismatch: $(cat "$CUTS_WORK/d.txt")"
[ "$(cat "$CUTS_WORK/h.txt")" = "beta twosix" ] || fail "yank head changed after Cuts inserts: $(cat "$CUTS_WORK/h.txt")"
[ "$(cat "$CUTS_WORK/g.txt")" = "gamma threefive" ] || fail "refresh/new cut insert mismatch: $(cat "$CUTS_WORK/g.txt")"
[ -s "$CUTS_DIR/main/final.ppm" ] || fail "main PPM missing"
check_ppm_ink "$CUTS_DIR/main/final.ppm" 800 400 100
[ -s "$CUTS_DIR/main/steps/step-08.ppm" ] || fail "cuts open step PPM missing"
check_ppm_ink "$CUTS_DIR/main/steps/step-08.ppm" 800 400 100

# Empty Cuts/missing selection/cancel: open empty cuts, Enter and command run
# insert cut report Missing cut without burying or mutating target, Escape
# closes the view, and select out-of-range is a safe no-op.
cat >"$CUTS_DIR/empty.txt" <<'SCRIPT'
open-file e.txt 1 1
command run insert cut
key C-c C-r
cuts status
command run insert cut
key Enter
cuts status
cuts select 99
key Escape
cuts status
key Escape
SCRIPT
run_host empty "$CUTS_DIR/empty.txt"
E="$CUTS_DIR/empty/host.out"
has_re "$E" '^info host_command kind=execute command="insert cut" source=direct context=service ok=0 result=context_mismatch' "insert cut outside Cuts context mismatch"
has_re "$E" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=0 total_bytes=0 selection=-1 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 truncated=0 source=key no_mutation=1$' "Cuts opens empty"
has_re "$E" '^info cuts_status active=1 pane=pane-[0-9]+ mode_key=cuts count=0 total_bytes=0 selection=-1 scroll=0 rows=[0-9]+ generation=0 truncated=0 source=script$' "empty Cuts status"
has_re "$E" '^info host_yell source=direct .* text="Missing cut"$' "empty command reports Missing cut"
has_re "$E" '^info cuts_insert action=insert ok=0 index=-1 bytes=0 result=noop reason=missing_cut count=0 source=direct no_mutation=1$' "empty command missing cut log"
has_re "$E" '^info host_yell source=key .* text="Missing cut"$' "empty Enter reports Missing cut"
has_re "$E" '^info cuts_insert action=insert ok=0 index=-1 bytes=0 result=noop reason=missing_cut count=0 source=key no_mutation=1$' "empty Enter missing cut log"
has_re "$E" '^info cuts_select action=select ok=0 index=99 old=-1 count=0 reason=out_of_range source=script no_mutation=1$' "select out of range no-op"
has_re "$E" '^info cuts_close action=close pane=pane-[0-9]+ mode_key=cuts count=0 selection=-1 scroll=0 generation=0 source=key$' "Escape closes Cuts"
has_re "$E" '^info cuts_status active=0 pane= mode_key=cuts count=0 total_bytes=0 selection=-1 scroll=0 rows=[0-9]+ generation=0 source=script$' "closed Cuts status"
[ "$(cat "$CUTS_WORK/e.txt")" = "empty target" ] || fail "missing cut mutated target"

cat >"$CUTS_DIR/core.txt" <<'SCRIPT'
key C-k
key C-c C-r
cuts status
cuts list
key g
key Enter
SCRIPT
run_core core "$CUTS_DIR/core.txt"
C="$CUTS_DIR/core/host.out"
has_re "$C" '^info cuts_open ok=1 active=1 pane=- mode_key=cuts count=1 total_bytes=10 selection=0 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 truncated=0 source=key no_mutation=1$' "core Cuts opens with kill ring"
has_re "$C" '^info cuts_refresh ok=1 pane=- mode_key=cuts count=1 total_bytes=10 selection=0 scroll=0 rows=[0-9]+ generation=1 truncated=0 source=key no_mutation=1$' "core g refreshes Cuts"
has_re "$C" '^info cuts_insert action=insert ok=1 index=0 bytes=10 source=key result=ok no_mutation=0$' "core Enter inserts cut"
has_re "$C" '^info core input=command command="insert" ok=1 .*' "core insert applied via slice command"
[ -s "$CUTS_DIR/core/final.ppm" ] || fail "core PPM missing"
check_ppm_ink "$CUTS_DIR/core/final.ppm" 800 400 100

cat >"$CUTS_DIR/core-click.txt" <<'SCRIPT'
key C-k
key C-c C-r
cuts status
click-at 120 47
SCRIPT
run_core core-click "$CUTS_DIR/core-click.txt"
CC="$CUTS_DIR/core-click/host.out"
has_re "$CC" '^info cuts_item index=0 bytes=10 truncated=0$' "core click cut metadata"
has_re "$CC" '^info cuts_item_lines index=0 lines=1$' "core click cut line count"
has_re "$CC" '^info cuts_insert action=insert ok=1 index=0 bytes=10 source=pointer result=ok no_mutation=0$' "core pointer click inserts cut"
has_re "$CC" '^info core input=command command="insert" ok=1 .*' "core pointer click insert applied via slice command"

# Multi-line cut rendering: newlines, empty lines and tabs are preserved as a
# block; clicking the padding row and every text line inserts the same full cut.
cat >"$CUTS_DIR/multiline.txt" <<'SCRIPT'
open-file ml.txt 1 1
key C-space
point 35
key C-w
open-file mt0.txt 1 1
key C-c C-r
cuts status
click-at 120 47
key C-x C-s
open-file mt1.txt 1 1
key C-c C-r
click-at 120 66
key C-x C-s
open-file mt2.txt 1 1
key C-c C-r
click-at 600 85
key C-x C-s
open-file mt3.txt 1 1
key C-c C-r
click-at 120 104
key C-x C-s
open-file mt4.txt 1 1
key C-c C-r
cuts status
click-at 120 123
key C-x C-s
SCRIPT
run_host multiline "$CUTS_DIR/multiline.txt" --theme dark
MLO="$CUTS_DIR/multiline/host.out"
has_re "$MLO" '^info cuts_item index=0 bytes=35 truncated=0$' "multi-line cut byte count"
has_re "$MLO" '^info cuts_item_lines index=0 lines=4$' "multi-line cut line count"
[ "$(grep -c '^info cuts_select action=select ok=1 index=0 .* source=pointer ' "$MLO")" -eq 5 ] ||
  fail "multi-line block line clicks did not select cut 5 times"
[ "$(grep -c '^info cuts_insert action=insert ok=1 index=0 bytes=35 source=pointer ' "$MLO")" -eq 5 ] ||
  fail "multi-line block line clicks did not insert cut 5 times"
[ "$(grep -c '^info cuts_close action=bury .* source=pointer$' "$MLO")" -eq 5 ] ||
  fail "multi-line block line clicks did not bury Cuts 5 times"
printf 'TOP\n\nmid\tTAB\nend %s' "$ML_SECRET" >"$CUTS_DIR/ml-expected.txt"
for n in 0 1 2 3 4; do
  cmp -s "$CUTS_DIR/ml-expected.txt" "$CUTS_WORK/mt$n.txt" ||
    fail "multi-line click line $n inserted wrong cut bytes"
done
[ -s "$CUTS_DIR/multiline/final.ppm" ] || fail "multi-line PPM missing"
check_ppm_ink "$CUTS_DIR/multiline/final.ppm" 800 400 100

# PPM multi-line block layout + Bred-like padding/separator palette (dark and
# light): each non-empty text line has ink in its own row band, the empty line
# band stays blank, the selected block has selection_bg, the last row has the
# status_bg bottom separator, and tabbed text is visibly indented.
cat >"$CUTS_DIR/multirender.txt" <<'SCRIPT'
open-file ml.txt 1 1
key C-space
point 35
key C-w
open-file mr_target.txt 1 1
key C-c C-r
cuts status
SCRIPT
run_host multirender "$CUTS_DIR/multirender.txt" --theme dark
run_host multirender-light "$CUTS_DIR/multirender.txt" --theme light
node - "$CUTS_DIR/multirender" "$CUTS_DIR/multirender-light" <<'NODE'
const fs = require('fs')
const path = require('path')
function fail(msg) { console.error('test: 238 ' + msg); process.exit(1) }
function readPpm(file) {
  const b = fs.readFileSync(file)
  let i = 0
  const tok = []
  while (tok.length < 4) {
    while (b[i] <= 32) i++
    const s = i
    while (b[i] > 32) i++
    tok.push(b.toString('ascii', s, i))
  }
  i++
  const w = Number(tok[1]), h = Number(tok[2])
  if (tok[0] !== 'P6' || tok[3] !== '255') fail('bad PPM header ' + file)
  return { w, h, data: b.subarray(i) }
}
function px(im, x, y) {
  const o = (y * im.w + x) * 3
  return [ im.data[o], im.data[o + 1], im.data[o + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function inSet(c, set) { return set.some(s => eq(c, s)) }
function geometry(out) {
  const lines = out.split('\n')
  let vp = null, ml = null
  for (const l of lines) {
    let m = l.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
    if (m) vp = { scale: Number(m[1]), cell: Number(m[2]), line_h: Number(m[3]),
                  content_top: Number(m[4]), status_top: Number(m[5]) }
    m = l.match(/^info host_modeline surface=cuts .* modeline_rows=(\d+) /)
    if (m) ml = { modeline_rows: Number(m[1]) }
  }
  if (!vp || !ml) fail('missing viewport/cuts modeline geometry')
  return { ...vp, y0: vp.content_top + ml.modeline_rows * vp.line_h }
}
function check(dir, palette) {
  const out = fs.readFileSync(path.join(dir, 'host.out'), 'utf8')
  const im = readPpm(path.join(dir, 'final.ppm'))
  const g = geometry(out)
  const rowY = r => g.y0 + r * g.line_h
  const lastY = rowY(5) - 1
  // Selected multi-line block: 1 padding row + 4 text rows.
  for (const x of [ 120, 300, 600 ]) {
    if (!eq(px(im, x, lastY), palette.sep))
      fail('multi-line separator not status_bg at ' + x + ',' + lastY + ': ' + px(im, x, lastY))
  }
  const padPx = px(im, 120, rowY(0) + Math.floor(g.line_h / 2))
  if (!eq(padPx, palette.sel))
    fail('multi-line top padding row not selection_bg: ' + padPx)
  const allowed = [ palette.bg, palette.sel, palette.sep ]
  function inkInRow(r) {
    let n = 0, maxX = -1
    const yStart = rowY(r)
    const yEnd = rowY(r + 1) - 2
    for (let y = yStart; y < yEnd; y++)
      for (let x = 16; x < 781; x++) {
        const c = px(im, x, y)
        if (inSet(c, allowed)) continue
        n++
        if (x > maxX) maxX = x
      }
    return { n, maxX }
  }
  const r1 = inkInRow(1), r2 = inkInRow(2), r3 = inkInRow(3), r4 = inkInRow(4)
  if (r1.n < 5) fail('multi-line first line has no ink')
  if (r2.n !== 0) fail('multi-line preserved empty line has ink: ' + r2.n)
  if (r3.n < 5) fail('multi-line tabbed line has no ink')
  if (r4.n < 5) fail('multi-line last line has no ink')
  if (!(r3.maxX > r1.maxX + 5 * g.cell))
    fail('multi-line tab did not indent visible text: ' + r1.maxX + ' -> ' + r3.maxX)
  console.log('  cuts multi-line PPM ' + path.basename(dir) + ' ink=' +
              r1.n + '/' + r2.n + '/' + r3.n + '/' + r4.n +
              ' sepY=' + lastY)
}
check(process.argv[2], { bg: [0, 43, 54], sel: [8, 62, 85], sep: [21, 65, 75] })
check(process.argv[3], { bg: [253, 246, 227], sel: [203, 225, 223], sep: [238, 232, 213] })
console.log('  cuts multi-line dark/light palette PPM PASS')
NODE

# Scrolling with many multi-line-capable blocks: Space pages by visual rows,
# scrollbar click never inserts a cut, and clicks after scroll hit the correct
# visible block line (index 9 line row and index 10 padding row).
{
  {
    echo 'open-file mn0.txt 1 1'
    echo 'key C-a'
    echo 'key C-k'
    for n in $(seq 1 19); do
      echo "open-file mn$n.txt 1 1"
      echo 'key C-a'
      echo 'key C-k'
    done
  } >"$CUTS_DIR/scroll.txt"
  cat >>"$CUTS_DIR/scroll.txt" <<'SCRIPT'
open-file sc0.txt 1 1
key C-c C-r
cuts status
click-at 782 45
cuts status
key Home
key Space
cuts status
click-at 120 47
key C-x C-s
open-file sc1.txt 1 1
key C-c C-r
key Space
cuts status
click-at 120 66
key C-x C-s
SCRIPT
}
run_host scroll "$CUTS_DIR/scroll.txt" --theme dark
SCO="$CUTS_DIR/scroll/host.out"
has_re "$SCO" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=20 .* selection=0 scroll=0 rows=19 .* truncated=0 source=key' "many cuts open bounded"
has_re "$SCO" '^info cuts_scroll action=scroll delta=19 count=20 scroll=19 old_scroll=0 selection=9 rows=19 moved=1 source=key no_mutation=1$' "Space pages Cuts visual rows"
has_re "$SCO" '^info host_scrollbar action=.* axis=y target=pane pane=pane-[0-9]+ ' "scrollbar click handled by scrollbar"
node - "$SCO" <<'NODE'
const fs = require('fs')
const s = fs.readFileSync(process.argv[2], 'utf8')
const inserts = s.split('\n').filter(l => /^info cuts_insert /.test(l))
if (inserts.length !== 2) {
  console.error('test: 238 scroll insert count ' + inserts.length)
  process.exit(1)
}
if (!/index=9 bytes=3 source=pointer/.test(inserts[0]) ||
    !/index=10 bytes=3 source=pointer/.test(inserts[1])) {
  console.error('test: 238 scroll click indices wrong: ' + JSON.stringify(inserts))
  process.exit(1)
}
const selects = s.split('\n').filter(l => /^info cuts_select .* source=pointer /.test(l))
if (selects.length !== 2) {
  console.error('test: 238 scrollbar click selected cut: ' + JSON.stringify(selects))
  process.exit(1)
}
NODE
[ "$(cat "$CUTS_WORK/sc0.txt")" = "L10" ] || fail "scrolled line click inserted $(cat "$CUTS_WORK/sc0.txt")"
[ "$(cat "$CUTS_WORK/sc1.txt")" = "L09" ] || fail "scrolled padding click inserted $(cat "$CUTS_WORK/sc1.txt")"
[ -s "$CUTS_DIR/scroll/final.ppm" ] || fail "scroll PPM missing"
check_ppm_ink "$CUTS_DIR/scroll/final.ppm" 800 400 100

# Narrow window / adjacent geometry: multi-line block remains clickable and
# inserts the right cut near the pane's right edge.
cat >"$CUTS_DIR/narrow.txt" <<'SCRIPT'
open-file ml.txt 1 1
key C-space
point 35
key C-w
open-file nr.txt 1 1
key C-c C-r
cuts status
click-at 350 123
key C-x C-s
SCRIPT
run_host_full narrow "$CUTS_DIR/narrow.txt" 420 240 --theme dark
NRO="$CUTS_DIR/narrow/host.out"
has_re "$NRO" '^info cuts_item_lines index=0 lines=4$' "narrow multi-line line count"
has_re "$NRO" '^info cuts_insert action=insert ok=1 index=0 bytes=35 source=pointer ' "narrow multi-line click insert"
cmp -s "$CUTS_DIR/ml-expected.txt" "$CUTS_WORK/nr.txt" ||
  fail "narrow multi-line click inserted wrong bytes"
[ -s "$CUTS_DIR/narrow/final.ppm" ] || fail "narrow PPM missing"
check_ppm_ink "$CUTS_DIR/narrow/final.ppm" 420 240 100

# Scroll/long-line bound: a 16-line cut and a long line render bounded with
# clear truncation flags (never collapse or blow up).
{
  for n in $(seq 0 15); do printf 'R%02d\n' "$n"; done
} >"$CUTS_WORK/trunc.txt"
printf '%0300d\n' 0 | tr '0' 'x' >"$CUTS_WORK/long.txt"
cat >"$CUTS_DIR/bounds.txt" <<'SCRIPT'
open-file trunc.txt 1 1
key C-space
point 63
key C-w
open-file long.txt 1 1
key C-space
point 300
key C-w
open-file mt4.txt 1 1
key C-c C-r
cuts status
cuts list
SCRIPT
run_host bounds "$CUTS_DIR/bounds.txt" --theme dark
BO="$CUTS_DIR/bounds/host.out"
has_re "$BO" '^info cuts_item index=0 bytes=300 truncated=1$' "long cut line truncated flag"
has_re "$BO" '^info cuts_item_lines index=0 lines=1$' "long cut line bounded one line"
has_re "$BO" '^info cuts_item index=1 bytes=[0-9]+ truncated=1$' "many-line cut truncated flag"
has_re "$BO" '^info cuts_item_lines index=1 lines=12$' "many-line cut bounded line count"

# Service ops on main scenario are bounded to open-file/cuts/apply(insert-cut)
# + save; no Cuts open/refresh/select mutates context seq via service ops.
node - "$M" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const ops = []
for (const line of lines) {
  if (!line.startsWith('info window_request ')) continue
  const m = line.match(/ op=([^ ]+) /)
  ops.push(m ? m[1] : '')
}
const allowed = new Set(['open-file', 'cuts', 'insert-cut', 'save'])
const bad = ops.filter(op => !allowed.has(op))
if (bad.length) {
  console.error('test: 238 unexpected service ops: ' + JSON.stringify(bad))
  process.exit(1)
}
if (ops.filter(op => op === 'cuts').length < 3) {
  console.error('test: 238 cuts list fetch missing: ' + JSON.stringify(ops))
  process.exit(1)
}
if (ops.filter(op => op === 'insert-cut').length !== 3) {
  console.error('test: 238 insert-cut count mismatch: ' + JSON.stringify(ops))
  process.exit(1)
}
NODE

# Command registry keybindings and profile surface.
has_re "$M" 'name="cuts" key="C-c C-r" contexts=service,core .*modes=global' "cuts command registry entry"
has_re "$M" 'name="insert cut" key="Enter" contexts=service,core .*modes=cuts' "insert cut command registry entry"

# No cut text in Cuts-specific logs, no service token/secret in logs/frames.
if grep -E '^info (cuts_|cuts |service_cuts|host_command .*(cuts|insert cut))' "$M" |
   grep -Eq -- 'alpha one|beta two'; then
  fail "cut content leaked into Cuts log lines"
fi
if grep -E '^info (cuts_|cuts |service_cuts|host_command .*(cuts|insert cut))' "$E" |
   grep -Fq -- "$SECRET"; then
  fail "secret leaked into Cuts log lines"
fi
for f in "$CUTS_DIR/multiline/host.out" "$CUTS_DIR/multirender/host.out" \
         "$CUTS_DIR/multirender-light/host.out" "$CUTS_DIR/bounds/host.out"; do
  if grep -E '^info (cuts_|cuts |service_cuts|host_command .*(cuts|insert cut))' "$f" |
     grep -Eq -- 'CUTS_ML_SECRET_238|mid|TAB'; then
    fail "multi-line cut content leaked into Cuts log lines in $f"
  fi
done
for rtok in "$CUTS_DIR/main/runtime/token" "$CUTS_DIR/empty/runtime/token" \
            "$CUTS_DIR/multiline/runtime/token" "$CUTS_DIR/multirender/runtime/token" \
            "$CUTS_DIR/multirender-light/runtime/token" "$CUTS_DIR/scroll/runtime/token" \
            "$CUTS_DIR/narrow/runtime/token" "$CUTS_DIR/bounds/runtime/token"; do
  [ -f "$rtok" ] || continue
  secret=$(cat "$rtok")
  for f in "$(dirname "$rtok")/../host.out" "$(dirname "$rtok")/../host.err" \
           "$(dirname "$rtok")/../final.ppm" \
           "$CUTS_DIR/main/host.out" "$CUTS_DIR/main/host.err" \
           "$CUTS_DIR/main/final.ppm" "$CUTS_DIR/main/steps/step-08.ppm" \
           "$CUTS_DIR/empty/host.out" "$CUTS_DIR/empty/host.err"; do
    [ -f "$f" ] || continue
    if grep -aFq -- "$secret" "$f"; then
      fail "token leaked into $f"
    fi
  done
done
if grep -aFq -- "$SECRET" "$CUTS_DIR/main/final.ppm" ||
   grep -aFq -- "$SECRET" "$CUTS_DIR/main/steps/step-08.ppm" ||
   grep -aFq -- "$ML_SECRET" "$CUTS_DIR/multirender/final.ppm" ||
   grep -aFq -- "$ML_SECRET" "$CUTS_DIR/multirender-light/final.ppm"; then
  fail "file secret leaked into Cuts PPM"
fi
