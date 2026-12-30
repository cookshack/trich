#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 199. Todo 170 editable/core modeline right-dir per-segment links: home
# shortened display preserved, each rendered path component including the
# leading `~` (opens HOME) clickable with absolute open-dir target,
# separators/ellipsis non-link, hover highlight and hand cursor, tail
# truncation mapping, split pane focus, four palettes, scale=2, core/no-service
# safe boundary, PPM/log/pointer evidence, bounded safe logs/hash and no file
# mutation outside open-dir.

M199_DIR="$TMP/modeline-dir"
M199_HOME="$M199_DIR/home"
M199_WORK="$M199_HOME/proj"
M199_RT="$M199_DIR/runtime"
M199_SOCK="$M199_RT/context.sock"
M199_TOKEN="$M199_RT/token"
M199_STEPS="$M199_DIR/steps"
M199_FIX="$M199_DIR/empty.events.jsonl"
M199_SECRET="M199_MODELINE_LINK_SECRET_4e7a"
M199_NOTES="$M199_WORK/sub/dir/notes.txt"
M199_FRUIT="$M199_HOME/tmp/0/fruit"
mkdir -p "$M199_RT" "$M199_WORK/sub/dir" "$M199_HOME/tmp/0" "$M199_STEPS"
chmod 700 "$M199_RT"
printf 'nested line one\nnested line two\n' >"$M199_NOTES"
printf 'work root\n' >"$M199_WORK/alpha.txt"
printf 'sub one\n' >"$M199_WORK/sub/one.txt"
printf 'fruit line\n' >"$M199_FRUIT"
printf '{"type":"server.connected","data":{}}\n' >"$M199_FIX"

find "$M199_WORK" "$M199_HOME/tmp" -type f -printf '%p %s\n' 2>/dev/null |
  LC_ALL=C sort >"$M199_DIR/files.before" || true

start_m199_service() {
  m_tag=$1
  M199_RT="$M199_DIR/runtime-$m_tag"
  M199_SOCK="$M199_RT/context.sock"
  M199_TOKEN="$M199_RT/token"
  mkdir -p "$M199_RT"
  chmod 700 "$M199_RT"
  HOME="$M199_HOME" TRICH_SECRET_TOKEN="$M199_SECRET" \
    API_KEY="$M199_SECRET" \
    "$GO_WRAPPER" --service socket --runtime-dir "$M199_RT" \
    --work "$M199_WORK" --context-id "ctx-host-199-$m_tag-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 50 --opencode-fixture "$M199_FIX" \
    >"$M199_DIR/svc-$m_tag.out" 2>"$M199_DIR/svc-$m_tag.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$M199_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 199 service $m_tag exited early" >&2
      cat "$M199_DIR/svc-$m_tag.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$M199_SOCK" ] || {
    echo "test: 199 service $m_tag socket missing" >&2
    cat "$M199_DIR/svc-$m_tag.err" >&2 || true
    exit 1
  }
  M199_TOKEN_VALUE=$(cat "$M199_TOKEN")
}

stop_m199_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_m199_host() {
  m_name=$1
  m_script=$2
  shift 2
  mkdir -p "$M199_STEPS/$m_name"
  set +e
  HOME="$M199_HOME" TRICH_SECRET_TOKEN="$M199_SECRET" API_KEY="$M199_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${M199_DISPLAY:-wayland-test}" \
    timeout 60 "$BIN" --socket "$M199_SOCK" --token-file "$M199_TOKEN" \
    --role edit --work "$M199_WORK" --exit-after-ready \
    --script "$m_script" --ppm-step-dir "$M199_STEPS/$m_name" \
    --ppm "$M199_DIR/$m_name.ppm" --width "${M199_WIDTH:-800}" \
    --height "${M199_HEIGHT:-400}" "$@" \
    >"$M199_DIR/$m_name.out" 2>"$M199_DIR/$m_name.err"
  m_rc=$?
  set -e
  if [ "$m_rc" -ne 0 ]; then
    echo "test: 199 host $m_name exited $m_rc" >&2
    cat "$M199_DIR/$m_name.out" "$M199_DIR/$m_name.err" >&2 || true
    tail -30 "$M199_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M199_DIR/$m_name.err" || {
    echo "test: 199 host $m_name missing ready stage" >&2
    cat "$M199_DIR/$m_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$M199_DIR/$m_name.out"; then
    echo "test: 199 host $m_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M199_DIR/$m_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$M199_DIR/$m_name.out"; then
    echo "test: 199 host $m_name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$M199_DIR/$m_name.out" >&2 || true
    exit 1
  fi
}

sed "s|@NOTES@|$M199_NOTES|g; s|@FRUIT@|$M199_FRUIT|g" >"$M199_DIR/main-probe.txt" <<'SCRIPT'
open-file @NOTES@ 1 1
cursor-probe 0 0
SCRIPT
start_m199_service mainprobe
run_m199_host main-probe "$M199_DIR/main-probe.txt" --theme dark
stop_m199_service

sed "s|@NOTES@|$M199_NOTES|g; s|@FRUIT@|$M199_FRUIT|g" >"$M199_DIR/narrow-probe.txt" <<'SCRIPT'
open-file @NOTES@ 1 1
cursor-probe 0 0
SCRIPT
start_m199_service narrowprobe
M199_WIDTH=220 M199_HEIGHT=240 run_m199_host narrow-probe "$M199_DIR/narrow-probe.txt" \
  --theme dark
stop_m199_service

sed "s|@NOTES@|$M199_NOTES|g; s|@FRUIT@|$M199_FRUIT|g" >"$M199_DIR/split-probe.txt" <<'SCRIPT'
open-file @NOTES@ 1 1
open-file @FRUIT@ 1 1 split vertical
cursor-probe 0 0
SCRIPT
start_m199_service splitprobe
run_m199_host split-probe "$M199_DIR/split-probe.txt" --theme dark
stop_m199_service

cat >"$M199_DIR/core-probe.txt" <<'SCRIPT'
cursor-probe 0 0
SCRIPT
set +e
HOME="$M199_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" "$M199_FRUIT" --work "$M199_HOME/tmp/0" \
  --exit-after-ready --width 400 --height 200 --theme dark \
  --ppm-step-dir "$M199_STEPS/core-probe" --ppm "$M199_DIR/core-probe.ppm" \
  --script "$M199_DIR/core-probe.txt" \
  >"$M199_DIR/core-probe.out" 2>"$M199_DIR/core-probe.err"
crc=$?
set -e
[ "$crc" -eq 0 ] || {
  echo "test: 199 core probe exited $crc" >&2
  cat "$M199_DIR/core-probe.out" "$M199_DIR/core-probe.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$M199_DIR/core-probe.err" || {
  echo "test: 199 core probe missing ready stage" >&2
  cat "$M199_DIR/core-probe.err" >&2 || true
  exit 1
}

# ---- Generate deterministic scripts from probe geometry -------------------
M199_DIR="$M199_DIR" M199_NOTES="$M199_NOTES" M199_FRUIT="$M199_FRUIT" \
  M199_HOME="$M199_HOME" M199_WORK="$M199_WORK" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M199_DIR
const home = process.env.M199_HOME
const work = process.env.M199_WORK
const notes = process.env.M199_NOTES
const fruit = process.env.M199_FRUIT

function fail(m) { console.error('test: 199 setup ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function fpane(l) { const m = l.match(/ pane=([^ ]+)/); return m ? m[1] : '' }
function read(file) { return Fs.readFileSync(Path.join(dir, file), 'utf8') }
function viewport(text) {
  const vps = [...text.matchAll(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)$/gm)]
  if (!vps.length) fail('missing viewport in ' + text.slice(0, 80))
  const vp = vps[vps.length - 1]
  return { scale: Number(vp[3]), cell: Number(vp[4]), lineH: Number(vp[5]) }
}
function modelines(text, pred) {
  return text.split('\n').filter(l => l.startsWith('info host_modeline ') &&
    / source=modeline$/.test(l) && (!pred || pred(l)))
}
function parseTokens(disp) {
  const toks = []
  let col = 0
  for (let i = 0; i < disp.length;) {
    if (disp[i] === '/') { i++; col++; continue }
    let j = i
    while (j < disp.length && disp[j] !== '/') j++
    toks.push({ text: disp.slice(i, j), start: col, width: j - i, home: toks.length === 0 && disp.slice(i, j) === '~' })
    col += j - i
    i = j
  }
  return { toks, total: col }
}
function token(toks, text) {
  const t = toks.find(x => x.text === text)
  if (!t) fail('missing token ' + text + ' in ' + JSON.stringify(toks))
  return t
}
function xy(ml, vp, col) {
  const dx = fnum(ml, 'dir_x')
  const dy = fnum(ml, 'dir_y')
  const dh = fnum(ml, 'dir_h')
  const s = vp.scale
  return {
    x: ((dx + (col + 0.5) * vp.cell) / s).toFixed(3),
    y: ((dy + dh / 2) / s).toFixed(3),
  }
}
function writeScript(file, steps) {
  Fs.writeFileSync(Path.join(dir, file), steps.map(s => s.cmd).join('\n') + '\n')
  const map = {}
  steps.forEach((s, i) => { if (s.name) map[s.name] = i + 1 })
  return map
}

function lastModeline(file, pred) {
  const list = modelines(read(file), pred)
  if (!list.length) fail('missing modeline in ' + file)
  return list[list.length - 1]
}

// Main geometry: home-shortened nested editable buffer.
const mainProbe = read('main-probe.out')
const mainVp = viewport(mainProbe)
const mainMl = lastModeline('main-probe.out', l => / surface=editable /.test(l) && / focused=1 /.test(l))
const mainDisp = fstr(mainMl, 'dir')
if (mainDisp !== '~/proj/sub/dir') fail('main dir display wrong: ' + mainDisp)
const mainToks = parseTokens(mainDisp)
const pj = token(mainToks.toks, 'proj')
const sb = token(mainToks.toks, 'sub')
const dr = token(mainToks.toks, 'dir')
const tilde = token(mainToks.toks, '~')
const slashCol = 1
if (pj.start !== 2 || sb.start !== 7 || dr.start !== 11)
  fail('unexpected full token columns: ' + JSON.stringify(mainToks))
const mainY = xy(mainMl, mainVp, 0).y
function coordCol(col) {
  return {
    x: ((fnum(mainMl, 'dir_x') + (col + 0.5) * mainVp.cell) / mainVp.scale).toFixed(3),
    y: mainY,
  }
}
const mainScript = []
function addMain(name, cmd) { mainScript.push({ name, cmd }) }
addMain('open1', 'open-file ' + notes + ' 1 1')
addMain('probeDir', 'cursor-probe ' + coordCol(dr.start + 1).x + ' ' + mainY)
addMain('probeSep', 'cursor-probe ' + coordCol(slashCol).x + ' ' + mainY)
addMain('moveSub', 'pointer-move ' + coordCol(sb.start + 1).x + ' ' + mainY)
addMain('probeSub', 'cursor-probe ' + coordCol(sb.start + 1).x + ' ' + mainY)
addMain('probeTilde', 'cursor-probe ' + coordCol(tilde.start).x + ' ' + mainY)
addMain('clickTilde', 'click-at ' + coordCol(tilde.start).x + ' ' + mainY)
addMain('open2', 'open-file ' + notes + ' 1 1')
addMain('clickSep', 'click-at ' + coordCol(slashCol).x + ' ' + mainY)
addMain('open3', 'open-file ' + notes + ' 1 1')
addMain('clickProj', 'click-at ' + coordCol(pj.start + 1).x + ' ' + mainY)
addMain('open4', 'open-file ' + notes + ' 1 1')
addMain('clickSub', 'click-at ' + coordCol(sb.start + 1).x + ' ' + mainY)
addMain('open5', 'open-file ' + notes + ' 1 1')
addMain('clickDir', 'click-at ' + coordCol(dr.start + 1).x + ' ' + mainY)
addMain('open6', 'open-file ' + notes + ' 1 1')
addMain('clickLabel', 'click-at ' + ((fnum(mainMl, 'dir_x') - 20) / mainVp.scale).toFixed(3) + ' ' + mainY)
addMain('final', 'cursor-probe 0 0')
const mainMap = writeScript('main.txt', mainScript)

// Narrow tail-truncated geometry.
const narrowProbe = read('narrow-probe.out')
const narrowVp = viewport(narrowProbe)
const narrowMl = lastModeline('narrow-probe.out', l => / surface=editable /.test(l) && / focused=1 /.test(l))
const narrowDisp = fstr(narrowMl, 'dir')
if (narrowDisp !== '~/proj/sub/dir') fail('narrow dir display wrong: ' + narrowDisp)
const narrowCols = Math.round(fnum(narrowMl, 'dir_w') / narrowVp.cell)
if (!(narrowCols >= 3 && narrowCols < narrowToksTotal(narrowDisp)))
  fail('narrow not truncated/usable: dir_cols=' + narrowCols)
function narrowToksTotal(_) { return 14 }
const narrowReserve = narrowCols >= 2 ? 1 : 0
const narrowVis = narrowCols - narrowReserve
const narrowFit = (narrowReserve ? '…' : '') + narrowDisp.slice(narrowDisp.length - narrowVis)
if (narrowFit[narrowFit.length - 1] !== 'r')
  fail('narrow fit does not end in dir component: ' + narrowFit)
const narrowScript = []
function addNarrow(name, cmd) { narrowScript.push({ name, cmd }) }
function narrowCoord(col) {
  return {
    x: ((fnum(narrowMl, 'dir_x') + (col + 0.5) * narrowVp.cell) / narrowVp.scale).toFixed(3),
    y: xy(narrowMl, narrowVp, col).y,
  }
}
const narrowLast = narrowFit.length - 1
addNarrow('open1', 'open-file ' + notes + ' 1 1')
addNarrow('probeDir', 'cursor-probe ' + narrowCoord(narrowLast).x + ' ' + narrowCoord(narrowLast).y)
addNarrow('clickDir', 'click-at ' + narrowCoord(narrowLast).x + ' ' + narrowCoord(narrowLast).y)
addNarrow('open2', 'open-file ' + notes + ' 1 1')
if (!'sub'.includes(narrowFit[1])) fail('narrow partial sub prefix expected, fit=' + narrowFit)
addNarrow('probePartial', 'cursor-probe ' + narrowCoord(1).x + ' ' + narrowCoord(1).y)
addNarrow('clickPartial', 'click-at ' + narrowCoord(1).x + ' ' + narrowCoord(1).y)
addNarrow('open3', 'open-file ' + notes + ' 1 1')
addNarrow('clickEllipsis', 'click-at ' + narrowCoord(0).x + ' ' + narrowCoord(0).y)
const narrowMap = writeScript('narrow.txt', narrowScript)

// Split geometry: click unfocused pane dir link.
const splitProbe = read('split-probe.out')
const splitVp = viewport(splitProbe)
const splitByPane = new Map()
for (const l of modelines(splitProbe).filter(l => / surface=editable /.test(l)))
  splitByPane.set(fpane(l), l)
const splitMls = [...splitByPane.values()]
const notesMl = splitMls.find(l => fstr(l, 'dir') === '~/proj/sub/dir')
const fruitMl = splitMls.find(l => fstr(l, 'dir') === '~/tmp/0')
if (!notesMl || !fruitMl) fail('split modelines missing: ' + JSON.stringify(splitMls))
if (fnum(notesMl, 'focused') !== 0)
  fail('split notes pane should start unfocused: ' + notesMl)
const notesToks = parseTokens(fstr(notesMl, 'dir'))
const notesDir = token(notesToks.toks, 'dir')
const splitScript = []
function addSplit(name, cmd) { splitScript.push({ name, cmd }) }
const splitX = ((fnum(notesMl, 'dir_x') +
  (notesDir.start + 1) * splitVp.cell) / splitVp.scale).toFixed(3)
const splitY = ((fnum(notesMl, 'dir_y') + fnum(notesMl, 'dir_h') / 2) / splitVp.scale).toFixed(3)
addSplit('open1', 'open-file ' + notes + ' 1 1')
addSplit('open2', 'open-file ' + fruit + ' 1 1 split vertical')
addSplit('clickUnfocused', 'click-at ' + splitX + ' ' + splitY)
const splitMap = writeScript('split.txt', splitScript)

// Palette hover/cursor + click under each theme.
const paletteScript = []
const paletteSteps = {}
function addPalette(name, cmd) { paletteSteps[name] = paletteScript.length + 1; paletteScript.push(cmd) }
addPalette('open', 'open-file ' + notes + ' 1 1')
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  if (theme !== 'dark') addPalette('theme-' + theme, 'theme ' + theme)
  addPalette('hover-' + theme, 'cursor-probe ' + coordCol(dr.start + 1).x + ' ' + mainY)
  addPalette('nohover-' + theme, 'cursor-probe ' + coordCol(slashCol).x + ' ' + mainY)
}
addPalette('clickDir', 'click-at ' + coordCol(dr.start + 1).x + ' ' + mainY)
writeScript('palette.txt', paletteScript.map((cmd, i) => ({ cmd, name: Object.keys(paletteSteps).find(k => paletteSteps[k] === i + 1) })))

// Core/no-service geometry + hover/cursor/click boundary.
const coreProbe = read('core-probe.out')
const coreVp = viewport(coreProbe)
const coreMl = lastModeline('core-probe.out', l => / surface=core /.test(l))
const coreDisp = fstr(coreMl, 'dir')
if (coreDisp !== '~/tmp/0') fail('core dir display wrong: ' + coreDisp)
const coreToks = parseTokens(coreDisp)
const coreZero = token(coreToks.toks, '0')
const coreTmp = token(coreToks.toks, 'tmp')
function coreCoord(col) {
  return {
    x: ((fnum(coreMl, 'dir_x') + (col + 0.5) * coreVp.cell) / coreVp.scale).toFixed(3),
    y: ((fnum(coreMl, 'dir_y') + fnum(coreMl, 'dir_h') / 2) / coreVp.scale).toFixed(3),
  }
}
const coreScript = []
function addCore(name, cmd) { coreScript.push({ name, cmd }) }
addCore('probeZero', 'cursor-probe ' + coreCoord(coreZero.start).x + ' ' + coreCoord(coreZero.start).y)
addCore('probeSep', 'cursor-probe ' + coreCoord(1).x + ' ' + coreCoord(1).y)
addCore('moveTmp', 'pointer-move ' + coreCoord(coreTmp.start).x + ' ' + coreCoord(coreTmp.start).y)
addCore('probeTmp', 'cursor-probe ' + coreCoord(coreTmp.start).x + ' ' + coreCoord(coreTmp.start).y)
addCore('clickZero', 'click-at ' + coreCoord(coreZero.start).x + ' ' + coreCoord(coreZero.start).y)
const coreMap = writeScript('core.txt', coreScript)

Fs.writeFileSync(Path.join(dir, 'meta.json'), JSON.stringify({
  mainVp, mainMap, narrowVp, narrowMap, narrowCols, narrowFit,
  splitVp, splitMap, notesPane: fpane(notesMl), fruitPane: fpane(fruitMl),
  paletteSteps, coreVp, coreMap,
  notes, fruit, home, work,
  mainDir: { x: fnum(mainMl, 'dir_x'), y: fnum(mainMl, 'dir_y'), h: fnum(mainMl, 'dir_h'), w: fnum(mainMl, 'dir_w'), col: dr.start, width: dr.width, cell: mainVp.cell, scale: mainVp.scale },
  narrowDir: { x: fnum(narrowMl, 'dir_x'), y: fnum(narrowMl, 'dir_y'), h: fnum(narrowMl, 'dir_h'), col: narrowLast, cell: narrowVp.cell, scale: narrowVp.scale },
  coreDir: { x: fnum(coreMl, 'dir_x'), y: fnum(coreMl, 'dir_y'), h: fnum(coreMl, 'dir_h'), col: coreTmp.start, width: coreTmp.width, cell: coreVp.cell, scale: coreVp.scale },
}, null, 2))
console.log('  probe main/narrow/split/core geometry generated')
NODE

start_m199_service main
run_m199_host main "$M199_DIR/main.txt" --theme dark
stop_m199_service
start_m199_service narrow
M199_WIDTH=220 M199_HEIGHT=240 run_m199_host narrow "$M199_DIR/narrow.txt" --theme dark
stop_m199_service
start_m199_service split
run_m199_host split "$M199_DIR/split.txt" --theme dark
stop_m199_service
start_m199_service palette
run_m199_host palette "$M199_DIR/palette.txt" --theme dark
stop_m199_service

set +e
HOME="$M199_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" "$M199_FRUIT" --work "$M199_HOME/tmp/0" \
  --exit-after-ready --width 400 --height 200 --theme dark \
  --ppm-step-dir "$M199_STEPS/core" --ppm "$M199_DIR/core.ppm" \
  --script "$M199_DIR/core.txt" \
  >"$M199_DIR/core.out" 2>"$M199_DIR/core.err"
crc=$?
set -e
[ "$crc" -eq 0 ] || {
  echo "test: 199 core host exited $crc" >&2
  cat "$M199_DIR/core.out" "$M199_DIR/core.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$M199_DIR/core.err" || {
  echo "test: 199 core host missing ready stage" >&2
  cat "$M199_DIR/core.err" >&2 || true
  exit 1
}

# ---- Scale=2 private headless Weston ---------------------------------------
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m199s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M199_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-m199s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M199_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-m199s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-m199s2" ] || {
  echo "test: 199 scale2 weston socket missing" >&2
  cat "$M199_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$WESTON2_PID" 2>/dev/null || true
  kill -KILL "$WESTON2_PID" 2>/dev/null || true
  exit 1
}
sed "s|@NOTES@|$M199_NOTES|g" >"$M199_DIR/scale2-probe.txt" <<'SCRIPT'
open-file @NOTES@ 1 1
cursor-probe 0 0
SCRIPT
start_m199_service scale2
M199_DISPLAY=wayland-test-m199s2 M199_WIDTH=400 M199_HEIGHT=200 \
  run_m199_host scale2-probe "$M199_DIR/scale2-probe.txt" --theme modern-light

M199_DIR="$M199_DIR" M199_NOTES="$M199_NOTES" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M199_DIR
const notes = process.env.M199_NOTES
function fail(m) { console.error('test: 199 scale2 setup ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
const text = Fs.readFileSync(Path.join(dir, 'scale2-probe.out'), 'utf8')
const vps = [...text.matchAll(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)$/gm)]
if (!vps.length) fail('no viewport')
const vp = vps[vps.length - 1]
const scale = Number(vp[3]), cell = Number(vp[4])
if (scale !== 2) fail('scale2 viewport scale=' + scale)
const list = text.split('\n').filter(l => l.startsWith('info host_modeline ') && / surface=editable /.test(l) && / focused=1 /.test(l) && / source=modeline$/.test(l))
if (!list.length) fail('no editable modeline')
const ml = list[list.length - 1]
if (fstr(ml, 'dir') !== '~/proj/sub/dir') fail('scale2 dir display=' + fstr(ml, 'dir'))
const dx = fnum(ml, 'dir_x'), dy = fnum(ml, 'dir_y'), dh = fnum(ml, 'dir_h')
const dirCol = 12 // center of trailing "dir" in ~/proj/sub/dir
const x = ((dx + (dirCol + 0.5) * cell) / scale).toFixed(3)
const y = ((dy + dh / 2) / scale).toFixed(3)
Fs.writeFileSync(Path.join(dir, 'scale2.txt'), [
  'open-file ' + notes + ' 1 1',
  'cursor-probe ' + x + ' ' + y,
  'click-at ' + x + ' ' + y,
].join('\n') + '\n')
NODE

M199_DISPLAY=wayland-test-m199s2 M199_WIDTH=400 M199_HEIGHT=200 \
  run_m199_host scale2 "$M199_DIR/scale2.txt" --theme modern-light
stop_m199_service
kill -TERM -"$WESTON2_PID" 2>/dev/null || true
i=0
while kill -0 "$WESTON2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done
kill -KILL -"$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""

# ---- Assertions: logs, pointer cursor, open-dir request, PPM -------------- \
M199_DIR="$M199_DIR" M199_HOME="$M199_HOME" M199_WORK="$M199_WORK" \
  M199_NOTES="$M199_NOTES" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.M199_DIR
const home = process.env.M199_HOME
const work = process.env.M199_WORK
const notes = process.env.M199_NOTES
const meta = JSON.parse(Fs.readFileSync(Path.join(dir, 'meta.json'), 'utf8'))
function fail(m) { console.error('test: 199 ' + m); process.exit(1) }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function parseSteps(file) {
  const lines = Fs.readFileSync(Path.join(dir, file), 'utf8').split('\n')
  const steps = {}
  let pending = { ml: [], cursors: [], dirclicks: [], reqs: [], responses: [] }
  for (const l of lines) {
    if (l.startsWith('info host_modeline ')) pending.ml.push(l)
    else if (l.startsWith('info host_cursor ')) pending.cursors.push(l)
    else if (l.startsWith('info host_modeline_dir_click ')) pending.dirclicks.push(l)
    else if (l.startsWith('info window_request ')) pending.reqs.push(l)
    else if (l.startsWith('info service_response ')) pending.responses.push(l)
    else if (l.startsWith('info script_step ')) {
      const m = l.match(/index=(\d+)/)
      if (m) { pending.line = l; steps[Number(m[1])] = pending; pending = { ml: [], cursors: [], dirclicks: [], reqs: [], responses: [] } }
    }
  }
  return { lines, steps }
}
function step(steps, n, label) { if (!steps[n]) fail('missing step ' + n + ' ' + label); return steps[n] }
function hasCursor(st, kind, label) {
  if (!st.cursors.some(l => new RegExp('^info host_cursor kind=' + kind + ' ').test(l)))
    fail(label + ' cursor not ' + kind + ': ' + JSON.stringify(st.cursors))
}
function hasOpenDir(st, target, label) {
  const re = new RegExp('^info window_request .* op=open-dir .*fields="path":"' +
    target.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '","replace":true')
  if (!st.reqs.some(l => re.test(l))) fail(label + ' missing open-dir ' + target + ': ' + JSON.stringify(st.reqs))
}
function noOpenDir(st, label) {
  if (st.reqs.some(l => / op=open-dir /.test(l))) fail(label + ' unexpected open-dir: ' + JSON.stringify(st.reqs))
}
function hasClick(st, re, label) {
  if (!st.dirclicks.some(l => re.test(l))) fail(label + ' missing click log ' + re + ': ' + JSON.stringify(st.dirclicks))
}
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm ' + file)
  const w = Number(tok()), h = Number(tok()); tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function ppmPath(sub, n) { return Path.join(dir, 'steps', sub, 'step-' + String(n).padStart(2, '0') + '.ppm') }
function pixel(im, x, y) {
  const i = (Math.floor(y) * im.w + Math.floor(x)) * 3
  return [im.data[i], im.data[i + 1], im.data[i + 2]]
}
function samePx(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function nonBgPixels(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = Math.max(0, Math.floor(y0)); y < Math.min(im.h, Math.ceil(y1)); y++)
    for (let x = Math.max(0, Math.floor(x0)); x < Math.min(im.w, Math.ceil(x1)); x++) {
      const p = pixel(im, x, y)
      if (p[0] !== bg[0] || p[1] !== bg[1] || p[2] !== bg[2]) n++
    }
  return n
}

// ---- Main dark service run ------------------------------------------------
const main = parseSteps('main.out')
const m = meta.mainMap
hasCursor(step(main.steps, m.probeDir, 'main probeDir'), 'pointer', 'dir segment')
hasCursor(step(main.steps, m.probeSep, 'main probeSep'), 'default', 'separator')
hasCursor(step(main.steps, m.probeSub, 'main probeSub'), 'pointer', 'sub segment')
hasCursor(step(main.steps, m.probeTilde, 'main probeTilde'), 'pointer', 'tilde segment')
{
  const st = step(main.steps, m.clickTilde, 'main clickTilde')
  hasOpenDir(st, home, 'tilde')
  hasClick(st, /action=navigate .* segment=\d+ label="~" .* ok=1 response_ok=1 /, 'tilde click')
  if (fnum(st.line, 'response_ok') !== 1)
    fail('tilde script step response_ok not 1')
}
{
  const st = step(main.steps, m.clickSep, 'main clickSep')
  hasClick(st, /action=none .*reason=no_segment/, 'separator click')
  noOpenDir(st, 'separator click')
}
for (const [key, target, label] of [
  ['clickProj', work, 'proj'],
  ['clickSub', work + '/sub', 'sub'],
  ['clickDir', work + '/sub/dir', 'dir'],
]) {
  const st = step(main.steps, m[key], 'main ' + key)
  hasOpenDir(st, target, label)
  hasClick(st, new RegExp('action=navigate .* segment=\\d+ label="' + label + '" .* ok=1 response_ok=1 '), label + ' click')
  if (fnum(step(main.steps, m[key], 'main ' + key).line, 'response_ok') !== 1)
    fail(label + ' script step response_ok not 1')
}
const stLabel = step(main.steps, m.clickLabel, 'main clickLabel')
noOpenDir(stLabel, 'label click')
if (stLabel.dirclicks.length) fail('label click should not log modeline_dir_click: ' + stLabel.dirclicks)

// PPM hover highlight: dark dir segment vs separator baseline.
const imHover = readPPM(ppmPath('main', m.probeDir))
const imBase = readPPM(ppmPath('main', m.probeSep))
const md = meta.mainDir
const hx = Math.floor(md.x + md.col * md.cell)
const hy = Math.floor(md.y) + 4
const pxHover = pixel(imHover, hx, hy)
const pxBase = pixel(imBase, hx, hy)
if (samePx(pxHover, pxBase)) fail('hover segment background did not highlight: ' + pxHover + ' vs ' + pxBase)
if (nonBgPixels(imHover, md.x, md.y + 1, md.x + md.w, md.y + md.h - 1, pxBase) <= 0)
  fail('dir region has no link ink')
console.log('  service per-segment ~/nested clicks, separators no-op, hover PPM PASS')

// ---- Narrow tail truncation ------------------------------------------------
const narrow = parseSteps('narrow.out')
const nm = meta.narrowMap
hasCursor(step(narrow.steps, nm.probeDir, 'narrow probeDir'), 'pointer', 'narrow partial dir segment')
{
  const st = step(narrow.steps, nm.clickDir, 'narrow clickDir')
  hasOpenDir(st, work + '/sub/dir', 'narrow dir click')
  hasClick(st, /action=navigate .* label="dir" .* ok=1 response_ok=1 /, 'narrow dir click')
  const stP = step(narrow.steps, nm.clickPartial, 'narrow clickPartial')
  hasOpenDir(stP, work + '/sub', 'narrow clipped sub segment')
  hasClick(stP, /action=navigate .* label="sub" .* ok=1 response_ok=1 /, 'narrow clipped sub click')
  hasCursor(step(narrow.steps, nm.probePartial, 'narrow probePartial'), 'pointer', 'narrow clipped sub segment')
  const stE = step(narrow.steps, nm.clickEllipsis, 'narrow clickEllipsis')
  noOpenDir(stE, 'narrow ellipsis click')
  hasClick(stE, /action=none .*reason=no_segment/, 'narrow ellipsis no-op')
}
console.log('  narrow tail-truncated dir ' + meta.narrowCols + ' cols (' + meta.narrowFit + ') click/ellipsis PASS')

// ---- Split focus + open-dir in focused pane --------------------------------
const split = parseSteps('split.out')
const sm = meta.splitMap
{
  const st = step(split.steps, sm.clickUnfocused, 'split clickUnfocused')
  hasOpenDir(st, work + '/sub/dir', 'split unfocused pane dir')
  hasClick(st, new RegExp('action=navigate .* pane=' + meta.notesPane + ' .* ok=1 response_ok=1 '),
    'split focus click')
  if (!st.reqs.some(l => / op=focus /.test(l) && l.includes('"pane":"' + meta.notesPane + '"')))
    fail('split click missing focus request for ' + meta.notesPane + ': ' + JSON.stringify(st.reqs))
  if (!st.line.includes('active_pane=' + meta.notesPane + ' '))
    fail('split click did not activate clicked pane: ' + st.line)
}
console.log('  split unfocused pane segment focus+open-dir PASS')

// ---- Four palettes hover/cursor + modern-light click ----------------------
const palette = parseSteps('palette.out')
for (const theme of ['dark', 'light', 'modern-dark', 'modern-light']) {
  const h = step(palette.steps, meta.paletteSteps['hover-' + theme], 'palette hover ' + theme)
  const b = step(palette.steps, meta.paletteSteps['nohover-' + theme], 'palette nohover ' + theme)
  hasCursor(h, 'pointer', theme + ' hover')
  hasCursor(b, 'default', theme + ' separator')
  const imH = readPPM(ppmPath('palette', meta.paletteSteps['hover-' + theme]))
  const imB = readPPM(ppmPath('palette', meta.paletteSteps['nohover-' + theme]))
  if (samePx(pixel(imH, hx, hy), pixel(imB, hx, hy)))
    fail(theme + ' hover background unchanged')
}
{
  const st = step(palette.steps, meta.paletteSteps.clickDir, 'palette clickDir')
  hasOpenDir(st, work + '/sub/dir', 'palette modern-light click')
}
console.log('  palettes dark/light/modern-dark/modern-light hover+click PASS')

// ---- Core/no-service safe boundary ----------------------------------------
const core = parseSteps('core.out')
const cm = meta.coreMap
hasCursor(step(core.steps, cm.probeZero, 'core probeZero'), 'pointer', 'core 0 segment')
hasCursor(step(core.steps, cm.probeSep, 'core probeSep'), 'default', 'core separator')
hasCursor(step(core.steps, cm.probeTmp, 'core probeTmp'), 'pointer', 'core tmp segment')
{
  const st = step(core.steps, cm.clickZero, 'core clickZero')
  hasClick(st, /action=none .*reason=no_service/, 'core click no-service')
  noOpenDir(st, 'core click')
  if (st.reqs.length) fail('core click should send no window requests: ' + JSON.stringify(st.reqs))
}
{
  const imH = readPPM(ppmPath('core', cm.moveTmp))
  const imB = readPPM(ppmPath('core', cm.probeSep))
  const cd = meta.coreDir
  const cx = Math.floor(cd.x + cd.col * cd.cell)
  const cy = Math.floor(cd.y) + 4
  if (samePx(pixel(imH, cx, cy), pixel(imB, cx, cy)))
    fail('core hover segment background unchanged')
}
console.log('  core/no-service cursor/hover/click no-op boundary PASS')

// ---- Scale=2 modern-light click -------------------------------------------
const s2 = parseSteps('scale2.out')
if (!s2.lines.some(l => /^info viewport .* scale=2 /.test(l)))
  fail('scale2 missing viewport scale=2')
{
  const st = s2.steps[3]
  if (!st) fail('scale2 click step missing')
  hasOpenDir(st, work + '/sub/dir', 'scale2 click')
  hasClick(st, /action=navigate .* label="dir" .* ok=1 response_ok=1 /, 'scale2 click')
  if (!Fs.existsSync(Path.join(dir, 'scale2.ppm'))) fail('scale2 ppm missing')
  if (!s2.lines.some(l => /^info host_cursor kind=pointer /.test(l)))
    fail('scale2 pointer cursor missing')
}
console.log('  scale2 modern-light segment click/open-dir PPM PASS')
NODE

# ---- Token/secret/home-path non-leak + no file mutation --------------------
for f in "$M199_DIR"/*.out "$M199_DIR"/*.err "$M199_DIR"/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$M199_TOKEN_VALUE" "$f"; then
    echo "test: 199 capability token leaked in $f" >&2
    exit 1
  fi
  if grep -Fq "$M199_SECRET" "$f"; then
    echo "test: 199 secret sentinel leaked in $f" >&2
    exit 1
  fi
done
for f in "$M199_DIR"/*.out; do
  [ -f "$f" ] || continue
  if grep '^info host_modeline_dir_click ' "$f" | grep -Fq "$M199_HOME"; then
    echo "test: 199 raw HOME path leaked in modeline_dir_click log $f" >&2
    exit 1
  fi
  if grep '^info host_modeline ' "$f" | grep -Fq "$M199_HOME"; then
    echo "test: 199 raw HOME path leaked in modeline log $f" >&2
    exit 1
  fi
done
find "$M199_WORK" "$M199_HOME/tmp" -type f -printf '%p %s\n' 2>/dev/null |
  LC_ALL=C sort >"$M199_DIR/files.after" || true
diff -u "$M199_DIR/files.before" "$M199_DIR/files.after" >/dev/null || {
  echo "test: 199 modeline dir clicks mutated files outside open-dir read" >&2
  diff -u "$M199_DIR/files.before" "$M199_DIR/files.after" >&2 || true
  exit 1
}

echo "test: PASS editable/core modeline right-dir per-segment links (todo 170)"
