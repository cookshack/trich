#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 191. Todo 161 focused editable modeline left label basename-only coverage:
#   - service relative/nested, absolute and HOME-under editable buffers show
#     the basename on the left while the right home-shortened dir link stays
#     unchanged (and PPM evidence draws both label and dir regions);
#   - modified/save/undo and owner-only `[disk]` suffix keep the basename;
#   - Dir (header/no label), Markdown (Rich: note.md -> note.md), About and
#     output/shell command labels stay unchanged;
#   - core/no-service scratch `*scratch*`, nested path scenario and absolute
#     file arg show basename-only editable labels with right dir link;
#   - token/secret non-leak.

MB_DIR="$TMP/modeline-basename"
MB_HOME="$MB_DIR/home"
MB_WORK="$MB_HOME/proj"
MB_RT="$MB_DIR/runtime"
MB_SOCK="$MB_RT/context.sock"
MB_TOKEN_FILE="$MB_RT/token"
MB_FIX="$MB_DIR/empty.events.jsonl"
MB_STEPS="$MB_DIR/steps-main"
MB_SECRET="MB161_SENTINEL_SECRET_5c9d"
mkdir -p "$MB_RT" "$MB_WORK/sub/dir" "$MB_WORK/docs" "$MB_WORK/other" \
  "$MB_HOME/tmp/0" "$MB_STEPS" "$MB_DIR/core"
chmod 700 "$MB_RT"
printf 'alpha line\n' >"$MB_WORK/alpha.txt"
printf 'nested notes\n' >"$MB_WORK/sub/dir/notes.txt"
printf 'other notes\n' >"$MB_WORK/other/notes.txt"
printf 'sub one\n' >"$MB_WORK/sub/one.txt"
printf '# note\n\ntext\n' >"$MB_WORK/docs/note.md"
printf 'HOME fruit\n' >"$MB_HOME/tmp/0/fruit"
printf '{"type":"server.connected","data":{}}\n' >"$MB_FIX"

HOME="$MB_HOME" TRICH_SECRET_TOKEN="$MB_SECRET" API_KEY="$MB_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$MB_RT" --work "$MB_WORK" \
  --context-id ctx-host-191-modeline-basename --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 50 --opencode-fixture "$MB_FIX" \
  >"$MB_DIR/svc.out" 2>"$MB_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MB_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 191 service exited early" >&2
    cat "$MB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MB_SOCK" ] || {
  echo "test: 191 service socket missing" >&2
  cat "$MB_DIR/svc.err" >&2 || true
  exit 1
}
MB_TOKEN_VALUE=$(cat "$MB_TOKEN_FILE")

run_mb_host() {
  mb_name=$1
  mb_script=$2
  shift 2
  mkdir -p "$MB_DIR/steps-$mb_name"
  set +e
  HOME="$MB_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 60 "$BIN" --socket "$MB_SOCK" --token-file "$MB_TOKEN_FILE" \
    --role edit --work "$MB_WORK" --exit-after-ready --script "$mb_script" \
    --ppm-step-dir "$MB_DIR/steps-$mb_name" --ppm "$MB_DIR/$mb_name.ppm" \
    --width 800 --height 400 "$@" >"$MB_DIR/$mb_name.out" 2>"$MB_DIR/$mb_name.err"
  mb_rc=$?
  set -e
  if [ "$mb_rc" -ne 0 ]; then
    echo "test: 191 host $mb_name exited $mb_rc" >&2
    cat "$MB_DIR/$mb_name.out" "$MB_DIR/$mb_name.err" >&2 || true
    tail -30 "$MB_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$MB_DIR/$mb_name.err" || {
    echo "test: 191 host $mb_name missing ready stage" >&2
    cat "$MB_DIR/$mb_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$MB_DIR/$mb_name.out"; then
    echo "test: 191 host $mb_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$MB_DIR/$mb_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$MB_DIR/$mb_name.out"; then
    echo "test: 191 host $mb_name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$MB_DIR/$mb_name.out" >&2 || true
    exit 1
  fi
}

sed "s|@HOME@|$MB_HOME|g; s|@WORK@|$MB_WORK|g" >"$MB_DIR/main.txt" <<'SCRIPT'
open-dir .
cursor-probe 0 0
open-file sub/dir/notes.txt 1 1
cursor-probe 0 0
key x
cursor-probe 0 0
key C-x u
cursor-probe 0 0
open-file @WORK@/sub/one.txt 1 1 split vertical
cursor-probe 0 0
open-file @HOME@/tmp/0/fruit 1 1 split horizontal
cursor-probe 0 0
open-file @HOME@/tmp/0/fruit 1 1
cursor-probe 0 0
open-file @WORK@/alpha.txt 1 1
cursor-probe 0 0
open-markdown docs/note.md
cursor-probe 0 0
command run about
cursor-probe 0 0
open-file @HOME@/tmp/0/fruit 1 1
cursor-probe 0 0
SCRIPT
run_mb_host main "$MB_DIR/main.txt"

# ---- 1. Service modeline basename assertions + PPM evidence ---------------
MB_DIR="$MB_DIR" MB_HOME="$MB_HOME" MB_WORK="$MB_WORK" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.MB_DIR
const home = process.env.MB_HOME
const work = process.env.MB_WORK
const lines = Fs.readFileSync(Path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = []
let pending = { modelines: [], mods: [], disks: [] }
function blank() { return { modelines: [], mods: [], disks: [] } }
function fail(m) { console.error('test: 191 service ' + m); process.exit(1) }
for (const l of lines) {
  if (l.startsWith('info host_modeline ')) pending.modelines.push(l)
  else if (l.startsWith('info host_modified_indicator ')) pending.mods.push(l)
  else if (l.startsWith('info host_disk_indicator ')) pending.disks.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function mls(n) { return step(n).modelines.filter(l => / source=modeline$/.test(l)) }
function mlBy(n, pred) { return mls(n).find(pred) || '' }
function has(list, re, desc) {
  if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
// Step 2: Dir top line keeps empty label (pinned header, no modeline row).
const dirMl = mlBy(2, l => / surface=dir /.test(l))
if (!dirMl || fstr(dirMl, 'label') !== '' || fnum(dirMl, 'modeline_rows') !== 0)
  fail('Dir top-line label/modeline_rows changed: ' + dirMl)
// Step 4: relative nested editable buffer -> basename + unchanged right dir.
const relMl = mlBy(4, l => / surface=editable /.test(l) && fstr(l, 'label') === 'notes.txt')
if (!relMl) fail('relative nested label notes.txt missing: ' + JSON.stringify(mls(4)))
if (fstr(relMl, 'dir') !== '~/proj/sub/dir') fail('relative nested dir wrong: ' + relMl)
if (fstr(relMl, 'label').indexOf('/') >= 0) fail('relative label leaked path: ' + relMl)
// Step 6/8: edit modified=1/save indicator and undo keep basename.
const editMl = mlBy(6, l => / surface=editable /.test(l) && / modified=1 /.test(l))
if (!editMl || fstr(editMl, 'label') !== 'notes.txt')
  fail('edited modeline label/modified wrong: ' + JSON.stringify(mls(6)))
if (fstr(editMl, 'dir') !== '~/proj/sub/dir')
  fail('edited modeline dir changed: ' + editMl)
has(step(6).mods, / indicator=save /, 'edit save indicator')
const undoMl = mlBy(8, l => / surface=editable /.test(l) && / modified=0 /.test(l))
if (!undoMl || fstr(undoMl, 'label') !== 'notes.txt')
  fail('undo modeline label/modified wrong: ' + JSON.stringify(mls(8)))
// Step 10: absolute workspace path buffer -> basename, right dir ~/proj/sub.
const oneMl = mlBy(10, l => / surface=editable /.test(l) && fstr(l, 'label') === 'one.txt')
if (!oneMl) fail('absolute one.txt label missing: ' + JSON.stringify(mls(10)))
if (fstr(oneMl, 'dir') !== '~/proj/sub') fail('absolute one.txt dir wrong: ' + oneMl)
// Step 12: absolute HOME path buffer -> basename, right dir ~/tmp/0.
const fruitMl = mlBy(12, l => / surface=editable /.test(l) && fstr(l, 'label') === 'fruit')
if (!fruitMl) fail('home fruit label missing: ' + JSON.stringify(mls(12)))
if (fstr(fruitMl, 'dir') !== '~/tmp/0') fail('home fruit dir wrong: ' + fruitMl)
// Step 17: Markdown dedicated view label unchanged (Rich: stripped -> note.md).
const mdMl = mlBy(17, l => / surface=markdown /.test(l))
if (!mdMl || fstr(mdMl, 'label') !== 'note.md')
  fail('Markdown label changed: ' + mdMl)
// Step 19: built-in About special label unchanged.
const aboutMl = mlBy(19, l => / label="About"/.test(l))
if (!aboutMl || /^(Text|View|Dir|Rich)[ :]/.test(fstr(aboutMl, 'label')))
  fail('About special label changed: ' + JSON.stringify(mls(19)))
// Step 22: final focused editable fruit pane basename + right dir + PPM ink.
const finalMl = mlBy(22, l => / surface=editable /.test(l) && / focused=1 /.test(l))
if (!finalMl || fstr(finalMl, 'label') !== 'fruit' || fstr(finalMl, 'dir') !== '~/tmp/0')
  fail('final fruit modeline wrong: ' + JSON.stringify(mls(22)))
for (const l of mls(22)) {
  if (/ surface=editable /.test(l) && / label="[^"]*\//.test(l))
    fail('editable label leaked directory path: ' + l)
}
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok()); tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function countNonBg(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = Math.max(0, Math.floor(y0)); y < Math.min(im.h, Math.ceil(y1)); y++)
    for (let x = Math.max(0, Math.floor(x0)); x < Math.min(im.w, Math.ceil(x1)); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] !== bg[0] || im.data[i + 1] !== bg[1] || im.data[i + 2] !== bg[2]) n++
    }
  return n
}
const ppmFile = Path.join(dir, 'steps-main', 'step-22.ppm')
if (!Fs.existsSync(ppmFile)) fail('step-22 ppm missing')
const im = readPPM(ppmFile)
const bg = [0x15, 0x41, 0x4b]
const rx = fnum(finalMl, 'pane_x'), rw = fnum(finalMl, 'pane_w')
const ry = fnum(finalMl, 'row_y'), rh = fnum(finalMl, 'row_h')
const sx = fnum(finalMl, 'save_x') + fnum(finalMl, 'save_w')
const dx = fnum(finalMl, 'dir_x'), dw = fnum(finalMl, 'dir_w')
const labelX1 = dx > 0 ? dx : rx + rw
if (countNonBg(im, sx, ry + 2, labelX1, ry + rh - 2, bg) <= 0)
  fail('left label region has no visible pixels: ' + finalMl)
if (!(dw > 0) || countNonBg(im, dx, ry + 2, dx + dw, ry + rh - 2, bg) <= 0)
  fail('right dir region has no visible pixels: ' + finalMl)
console.log('  service editable basename/right-dir/modified/save/undo/Markdown/About + PPM PASS')
NODE

# ---- 2. Disk suffix keeps basename; output/shell command label unchanged ---
printf 'changed on disk\n' >"$MB_HOME/tmp/0/fruit"
i=0
while ! grep -q 'file_watch event=changed .*fruit' "$MB_DIR/svc.err" 2>/dev/null && [ "$i" -lt 150 ]; do
  sleep 0.05
  i=$((i + 1))
done
grep -q 'file_watch event=changed .*fruit' "$MB_DIR/svc.err" || {
  echo "test: 191 file watcher did not flag fruit change" >&2
  tail -30 "$MB_DIR/svc.err" >&2 || true
  exit 1
}
sed "s|@HOME@|$MB_HOME|g" >"$MB_DIR/disk.txt" <<'SCRIPT'
open-file @HOME@/tmp/0/fruit 1 1
cursor-probe 0 0
SCRIPT
run_mb_host disk "$MB_DIR/disk.txt"
sed "s|@WORK@|$MB_WORK|g" >"$MB_DIR/output.txt" <<'SCRIPT'
open-file @WORK@/sub/one.txt 1 1
command run shell command in buffer
text printf 'ok'; sleep 0.2; exit 0
key Enter
shell-wait 5000
cursor-probe 0 0
SCRIPT
run_mb_host output "$MB_DIR/output.txt"

MB_DIR="$MB_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.MB_DIR
function fail(m) { console.error('test: 191 disk/output ' + m); process.exit(1) }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function lastMl(file, pred) {
  const lines = Fs.readFileSync(Path.join(dir, file + '.out'), 'utf8').split('\n')
  const list = lines.filter(l => l.startsWith('info host_modeline ') &&
    / source=modeline$/.test(l) && pred(l))
  return list[list.length - 1] || ''
}
const diskMl = lastMl('disk', l => / surface=editable /.test(l))
if (!diskMl || fstr(diskMl, 'label') !== 'fruit [disk]' ||
    fstr(diskMl, 'dir') !== '~/tmp/0' || !/ disk=1 /.test(diskMl))
  fail('disk modeline label/dir wrong: ' + diskMl)
const outMl = lastMl('output', l => / surface=output /.test(l))
if (!outMl) fail('output modeline missing')
const outLabel = fstr(outMl, 'label')
if (!outLabel.includes('printf') || outLabel === 'one.txt' ||
    /^Shell[ :]/.test(outLabel))
  fail('output command label changed: ' + outMl)
console.log('  disk suffix basename + output command label unchanged PASS')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

# ---- 3. Core/no-service scratch, nested scenario, absolute file arg -------
cat >"$MB_DIR/core-blank.txt" <<'SCRIPT'
cursor-probe 0 0
SCRIPT
# scratch *scratch* (no file arg) keeps label and work dir right link.
set +e
HOME="$MB_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --work "$MB_WORK" --exit-after-ready --width 400 --height 200 \
  --theme dark --ppm "$MB_DIR/core-scratch.ppm" \
  --script "$MB_DIR/core-blank.txt" \
  >"$MB_DIR/core-scratch.out" 2>"$MB_DIR/core-scratch.err"
cb_rc=$?
set -e
[ "$cb_rc" -eq 0 ] || {
  echo "test: 191 core scratch exited $cb_rc" >&2
  cat "$MB_DIR/core-scratch.out" "$MB_DIR/core-scratch.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$MB_DIR/core-scratch.err" || {
  echo "test: 191 core scratch missing ready stage" >&2
  exit 1
}
# Absolute HOME file arg: basename label, right dir home-shortened.
set +e
HOME="$MB_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" "$MB_HOME/tmp/0/fruit" --work "$MB_HOME/tmp/0" \
  --exit-after-ready --width 400 --height 200 --theme dark \
  --ppm "$MB_DIR/core-abs.ppm" --script "$MB_DIR/core-blank.txt" \
  >"$MB_DIR/core-abs.out" 2>"$MB_DIR/core-abs.err"
cb_rc=$?
set -e
[ "$cb_rc" -eq 0 ] || {
  echo "test: 191 core abs exited $cb_rc" >&2
  cat "$MB_DIR/core-abs.out" "$MB_DIR/core-abs.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$MB_DIR/core-abs.err" || {
  echo "test: 191 core abs missing ready stage" >&2
  cat "$MB_DIR/core-abs.err" >&2 || true
  exit 1
}
# Nested relative path in core via scenario: basename label, work dir link.
cat >"$MB_DIR/core-nested.scn" <<'SCN'
(scenario "modeline-basename-core"
  (version 0)
  (events (open "sub/dir/notes.txt"))
  (expect (buffer "sub/dir/notes.txt" (contains "nested notes")))
)
SCN
set +e
HOME="$MB_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --scenario "$MB_DIR/core-nested.scn" --work "$MB_WORK" \
  --width 800 --height 200 --theme dark --ppm "$MB_DIR/core-nested.ppm" \
  >"$MB_DIR/core-nested.out" 2>"$MB_DIR/core-nested.err"
cn_rc=$?
set -e
[ "$cn_rc" -eq 0 ] || {
  echo "test: 191 core nested scenario exited $cn_rc" >&2
  cat "$MB_DIR/core-nested.out" "$MB_DIR/core-nested.err" >&2 || true
  exit 1
}
grep -q '^PASS modeline-basename-core' "$MB_DIR/core-nested.out" || {
  echo "test: 191 core nested scenario did not PASS" >&2
  cat "$MB_DIR/core-nested.out" >&2 || true
  exit 1
}

MB_DIR="$MB_DIR" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.MB_DIR
function fail(m) { console.error('test: 191 core ' + m); process.exit(1) }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function ml(file) {
  const lines = Fs.readFileSync(Path.join(dir, file + '.out'), 'utf8').split('\n')
  const list = lines.filter(l => l.startsWith('info host_modeline surface=core ') &&
    / source=modeline$/.test(l))
  return list[list.length - 1] || ''
}
const scratch = ml('core-scratch')
if (!scratch || fstr(scratch, 'label') !== '*scratch*' ||
    fstr(scratch, 'dir') !== '~/proj')
  fail('core scratch label/dir wrong: ' + scratch)
const abs = ml('core-abs')
if (!abs || fstr(abs, 'label') !== 'fruit' || fstr(abs, 'dir') !== '~/tmp/0')
  fail('core absolute label/dir wrong: ' + abs)
const nested = ml('core-nested')
if (!nested || fstr(nested, 'label') !== 'notes.txt' ||
    fstr(nested, 'dir') !== '~/proj' ||
    fstr(nested, 'view') !== 'sub/dir/notes.txt')
  fail('core nested label/dir/view wrong: ' + nested)
for (const f of [ 'core-scratch.ppm', 'core-abs.ppm', 'core-nested.ppm' ]) {
  const b = Fs.readFileSync(Path.join(dir, f))
  if (b.subarray(0, 2).toString() !== 'P6') fail('bad core ppm ' + f)
}
console.log('  core/no-service scratch/nested/absolute basename + right dir PASS')
NODE

# ---- 4. Token/secret non-leak ----------------------------------------------
for f in "$MB_DIR"/*.out "$MB_DIR"/*.err "$MB_DIR"/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$MB_TOKEN_VALUE" "$f"; then
    echo "test: 191 capability token leaked in $f" >&2
    exit 1
  fi
  if grep -Fq "$MB_SECRET" "$f"; then
    echo "test: 191 secret sentinel leaked in $f" >&2
    exit 1
  fi
done
for f in "$MB_DIR"/main.out "$MB_DIR"/disk.out "$MB_DIR"/core-abs.out; do
  if grep '^info host_modeline ' "$f" | grep -Fq "$MB_HOME"; then
    echo "test: 191 raw HOME path leaked into modeline logs in $f" >&2
    exit 1
  fi
done
echo "test: PASS modeline left label basename-only (todo 161)"
