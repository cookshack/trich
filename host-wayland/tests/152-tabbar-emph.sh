#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 152. Focused tab-bar emphasis/no-bracket regression:
#      Current/active tab title, Dir icon/label and close target use palette
#      text_emph; every other tab uses regular tab text (palette tab_text).
#      Tab labels have no `[ ]` brackets and active/inactive entries share the
#      same geometry (one leading padding cell + title/icon + one trailing
#      cell). The active trailing cell after the title is the close hit target;
#      active title/leading cells are a safe no-op and any inactive entry cell
#      selects. Runs legacy dark/light, windowed light zoomed and scale-2 dark
#      PPM color/no-bracket probes plus click hit-testing geometry.

EM_DIR="$TMP/tabemph"
EM_WORK="$EM_DIR/work"
EM_FIXTURE="$EM_DIR/empty.events.jsonl"
mkdir -p "$EM_DIR" "$EM_WORK"
printf 'alpha\n' >"$EM_WORK/aa"
printf 'beta\n' >"$EM_WORK/bb"
printf 'alpha\n' >"$EM_WORK/a.txt"
printf 'beta\n' >"$EM_WORK/b.txt"
printf '{"type":"server.connected","data":{}}\n' >"$EM_FIXTURE"

start_em_service() {
  em_name=$1
  em_runtime="$EM_DIR/runtime-$em_name"
  EM_SOCK="$em_runtime/context.sock"
  EM_TOKEN="$em_runtime/token"
  mkdir -p "$em_runtime"
  chmod 700 "$em_runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$em_runtime" \
    --work "$EM_WORK" --context-id "ctx-tab-emph-$em_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$EM_FIXTURE" \
    >"$EM_DIR/svc-$em_name.out" 2>"$EM_DIR/svc-$em_name.err" &
  EM_PID=$!
  SVC_PID=$EM_PID
  i=0
  while [ ! -S "$EM_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$EM_PID" 2>/dev/null; then
      echo "test: 152 service $em_name exited early" >&2
      cat "$EM_DIR/svc-$em_name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$EM_SOCK" ] || {
    echo "test: 152 service $em_name socket missing" >&2
    cat "$EM_DIR/svc-$em_name.err" >&2 || true
    exit 1
  }
}

stop_em_service() {
  if [ -n "${EM_PID:-}" ]; then
    em_old=$EM_PID
    kill -TERM "$EM_PID" 2>/dev/null || true
    wait "$EM_PID" 2>/dev/null || true
    EM_PID=""
    if [ "${SVC_PID:-}" = "$em_old" ]; then
      SVC_PID=""
    fi
  fi
}

run_em_host() {
  em_name=$1
  em_out=$2
  em_script=$3
  em_ppm=$4
  em_socket=$5
  em_extra=$6
  shift 6
  set +e
  # shellcheck disable=SC2086
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="$em_socket" \
    timeout 45 "$BIN" --socket "$EM_SOCK" --token-file "$EM_TOKEN" \
    --role edit --work "$EM_WORK" --width 800 --height 400 \
    --exit-after-ready --script "$em_script" --ppm "$em_ppm" \
    $em_extra "$@" >"$EM_DIR/$em_out.out" 2>"$EM_DIR/$em_out.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 152 host $em_name/$em_out exited $rc" >&2
    cat "$EM_DIR/$em_out.out" "$EM_DIR/$em_out.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$EM_DIR/$em_out.err" || {
    echo "test: 152 host $em_name/$em_out missing ready" >&2
    cat "$EM_DIR/$em_out.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$EM_DIR/$em_out.out"; then
    echo "test: 152 host $em_name/$em_out rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$EM_DIR/$em_out.out" >&2 || true
    exit 1
  fi
}

start_em_scale2_weston() {
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
      --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
      --use-pixman --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$EM_DIR/weston-s2.log" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$RUNTIME" weston \
      --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
      --use-pixman --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$EM_DIR/weston-s2.log" >/dev/null 2>&1 &
  fi
  WESTON2_PID=$!
  i=0
  while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$WESTON2_PID" 2>/dev/null; then
      echo "test: 152 scale2 weston exited early" >&2
      cat "$EM_DIR/weston-s2.log" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$RUNTIME/wayland-test-s2" ] || {
    echo "test: 152 scale2 weston socket missing" >&2
    cat "$EM_DIR/weston-s2.log" >&2 || true
    exit 1
  }
}

start_em_scale2_weston

run_mode() {
  em_mode=$1
  em_theme=$2
  em_extra=$3
  em_socket=$4
  if [ "$em_socket" = "wayland-test-s2" ]; then
    em_w=1600
    em_h=800
  else
    em_w=800
    em_h=400
  fi
  start_em_service "$em_mode"
  em_mode_dir="$EM_DIR/$em_mode"
  em_steps="$em_mode_dir/steps-visual"
  em_geom_steps="$em_mode_dir/steps-geom"
  mkdir -p "$em_mode_dir" "$em_steps" "$em_geom_steps"

  # Visual run: Dir + aa + bb area tabs (Dir entry width=dirCells+2,
  # aa/bb=4 after bracket removal), then select Dir (step 4) and b (step 5).
  cat >"$em_mode_dir/visual.txt" <<'SCRIPT'
open-dir .
open-file aa 1 1
open-file bb 1 1
click-tab 0
click-tab 2
SCRIPT
  run_em_host "$em_mode" "$em_mode/visual" "$em_mode_dir/visual.txt" \
    "$em_mode_dir/visual.ppm" "$em_socket" "$em_extra" \
    --ppm-step-dir "$em_steps"

  EM_MODE="$em_mode" EM_THEME="$em_theme" EM_MODE_DIR="$em_mode_dir" EM_WORK="$EM_WORK" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.EM_MODE_DIR
const mode = process.env.EM_MODE
const theme = process.env.EM_THEME
const work = process.env.EM_WORK
function fail(msg) { console.error('test: 152 ' + mode + ' ' + msg); process.exit(1) }
const out = fs.readFileSync(dir + '/visual.out', 'utf8')
const vp = out.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) fail('missing viewport metrics')
const scale = Number(vp[1]), cell = Number(vp[2]), lineH = Number(vp[3]),
  contentTop = Number(vp[4])
const margin = 8 * scale
const slot = Math.round(2 * cell)
const tabsX = margin + 4 * scale + slot
const isLight = theme === 'light'
const activeFg = isLight ? [ 0, 43, 54 ] : [ 253, 246, 227 ]
const inactiveFg = isLight ? [ 101, 123, 131 ] : [ 131, 148, 150 ]
const tabBg = isLight ? [ 203, 225, 223 ] : [ 8, 62, 85 ]

const dirTitle = 'Dir ' + work
const dirCells = work.length + 3
const dirTab = out.match(/^info host_dir_tab pane=\S+ index=0 title="([^"]*)" label="([^"]*)" icon=dir cells=(\d+) active=1$/m)
if (!dirTab || dirTab[1] !== dirTitle || dirTab[2] !== work)
  fail('missing active Dir tab render log: ' + JSON.stringify(dirTab))
if (Number(dirTab[3]) !== dirCells) fail('Dir title cells changed: ' + dirTab[3] + ' want ' + dirCells)
const dirSel = out.match(/^info host_dir_tab pane=\S+ index=0 title="([^"]*)" label="([^"]*)" icon=dir cells=(\d+) active=0$/m)
if (!dirSel || dirSel[1] !== dirTitle || dirSel[2] !== work || Number(dirSel[3]) !== dirCells)
  fail('missing inactive Dir tab render log after click-tab 2: ' + JSON.stringify(dirSel))
if (!/fields="action":"select","tab_id":"tab-[0-9]+"/.test(out))
  fail('click-tab select request log missing')
if ((out.match(/^info host_tab_bar event=ok action=select /gm) || []).length < 2)
  fail('click-tab select bar logs missing')

function readPpm(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM ' + file)
  const w = +tok(), h = +tok(), max = +tok()
  if (max !== 255) fail('bad PPM max ' + file)
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, d: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.d[i], im.d[i + 1], im.d[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function regionStats(im, off0, off1) {
  const x0 = tabsX + Math.round(off0 * cell)
  const x1 = tabsX + Math.round(off1 * cell)
  const y0 = contentTop, y1 = contentTop + lineH
  let active = 0, inactive = 0, bg = 0, other = 0
  for (let y = y0; y < y1 && y < im.h; y++)
    for (let x = x0; x < x1 && x < im.w; x++) {
      const got = px(im, x, y)
      if (eq(got, activeFg)) active++
      else if (eq(got, inactiveFg)) inactive++
      else if (eq(got, tabBg)) bg++
      else other++
    }
  return { active, inactive, bg, other, area: Math.max(0, x1 - x0) * Math.max(0, Math.min(im.h, y1) - y0) }
}

// Entry cell offsets: Dir title cells=work.length+3 -> width dirCells+2
// (padding 0/dirCells+1); aa/bb title cells=2 -> width 4 (padding 0/3).
// Tab order after steps 1-3: Dir, aa, bb.
const dirW = dirCells + 2
const tabs = [
  { name: 'Dir', start: 0, titleCells: dirCells, width: dirW },
  { name: 'aa', start: dirW, titleCells: 2, width: 4 },
  { name: 'bb', start: dirW + 4, titleCells: 2, width: 4 },
]

function checkStep(stepNum, activeIdx) {
  const im = readPpm(path.join(dir, 'steps-visual', 'step-' + String(stepNum).padStart(2, '0') + '.ppm'))
  if (im.w !== 800 * scale || im.h !== 400 * scale)
    fail('step ' + stepNum + ' PPM size ' + im.w + 'x' + im.h + ' want ' +
      (800 * scale) + 'x' + (400 * scale))
  for (let t = 0; t < tabs.length; t++) {
    const tab = tabs[t]
    const active = t === activeIdx
    const title = regionStats(im, tab.start + 1, tab.start + 1 + tab.titleCells)
    if (active) {
      if (title.active < 8)
        fail('step ' + stepNum + ' active tab ' + tab.name +
          ' lacks emphasis ink ' + JSON.stringify(title) + ' want ' + activeFg)
      if (title.inactive !== 0)
        fail('step ' + stepNum + ' active tab ' + tab.name +
          ' has inactive tab_text ink ' + JSON.stringify(title))
    }
    else {
      if (title.inactive < 8)
        fail('step ' + stepNum + ' inactive tab ' + tab.name +
          ' lacks regular tab ink ' + JSON.stringify(title) + ' want ' + inactiveFg)
      if (title.active !== 0)
        fail('step ' + stepNum + ' inactive tab ' + tab.name +
          ' has emphasis ink ' + JSON.stringify(title))
    }
    // No bracket glyphs: leading padding and trailing close/trailing padding
    // cells must be tab-bar background in every entry. Allow at most one
    // anti-aliased fringe pixel from the adjacent title glyph (never the
    // multi-pixel ink a removed `[`/`]` bracket would leave).
    for (const padOff of [ tab.start, tab.start + tab.titleCells + 1 ]) {
      const pad = regionStats(im, padOff, padOff + 1)
      if (pad.bg < pad.area - 1 || pad.other > 1)
        fail('step ' + stepNum + ' tab ' + tab.name +
          ' padding/bracket cell ' + padOff + ' has glyph ink ' + JSON.stringify(pad))
    }
  }
  return im
}
const s4 = checkStep(4, 0)
const s5 = checkStep(5, 2)
if (s4.d.equals(s5.d)) fail('selecting Dir vs b did not change visual frame')
console.log('  152 ' + mode + ': active emph / inactive tab_text + no-bracket padding cells PASS')
NODE

  # Compute click coordinates from the visual run's viewport/log geometry.
  : >"$em_mode_dir/coords.txt"
  EM_MODE_DIR="$em_mode_dir" EM_WORK="$EM_WORK" node <<'NODE'
const fs = require('fs')
const dir = process.env.EM_MODE_DIR
const work = process.env.EM_WORK
const out = fs.readFileSync(dir + '/visual.out', 'utf8')
const vp = out.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+)/m)
if (!vp) { console.error('test: 152 missing viewport for coords'); process.exit(1) }
const scale = Number(vp[1]), cell = Number(vp[2]), lineH = Number(vp[3]),
  top = Number(vp[4])
function at(startOffset, relCell) {
  const bx = 8 * scale + 4 * scale + Math.round(2 * cell) +
    (startOffset + relCell + 0.5) * cell
  const by = top + lineH / 2
  return (bx / scale).toFixed(3) + ' ' + (by / scale).toFixed(3)
}
// Initial tabs: Dir(0,w=dirCells+2), aa(dirW,w4), bb(dirW+4,w4).
const dirCells = work.length + 3
const dirW = dirCells + 2
const aStart = dirW, bStart = dirW + 4
const lines = {
  bTitle: at(bStart, 1),
  bClose: at(bStart, 3),
  aTitle: at(aStart, 1),
  dirTrailing: at(0, dirCells + 1),
  dirTitle: at(0, 2),
  dirClose: at(0, dirCells + 1),
  // After Dir closes only aa remains at entry offset 0 (w4).
  soloATitle: at(0, 1),
  soloAClose: at(0, 3),
}
fs.writeFileSync(dir + '/coords.txt', Object.entries(lines).map(([ k, v ]) => k + ' ' + v + '\n').join(''))
const coords = Object.fromEntries(Object.entries(lines))
const script = [
  'open-dir .',
  'open-file aa 1 1',
  'open-file bb 1 1',
  'click-at ' + coords.bTitle,
  'click-at ' + coords.bClose,
  'click-at ' + coords.aTitle,
  'click-at ' + coords.dirTrailing,
  'click-at ' + coords.dirTitle,
  'click-at ' + coords.dirClose,
  'click-at ' + coords.soloATitle,
  'click-at ' + coords.soloAClose,
].join('\n') + '\n'
fs.writeFileSync(dir + '/geometry.txt', script)
NODE

  stop_em_service
  start_em_service "$em_mode"
  run_em_host "$em_mode" "$em_mode/geometry" "$em_mode_dir/geometry.txt" \
    "$em_mode_dir/geometry.ppm" "$em_socket" "$em_extra" \
    --ppm-step-dir "$em_geom_steps"

  EM_MODE="$em_mode" EM_MODE_DIR="$em_mode_dir" node <<'NODE'
const fs = require('fs')
const dir = process.env.EM_MODE_DIR
const mode = process.env.EM_MODE
function fail(msg) { console.error('test: 152 ' + mode + ' ' + msg); process.exit(1) }
const lines = fs.readFileSync(dir + '/geometry.out', 'utf8').split('\n')
const steps = []
let cur = { reqs: [], tabs: [], bars: [], cmds: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) cur.reqs.push(line)
  else if (line.startsWith('info host_tab_action ')) cur.tabs.push(line)
  else if (line.startsWith('info host_tab_bar ')) cur.bars.push(line)
  else if (line.startsWith('info host_command kind=')) cur.cmds.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[1]) ] = { line, ...cur }
      cur = { reqs: [], tabs: [], bars: [], cmds: [] }
    }
  }
}
function st(n) {
  if (!steps[n]) fail('missing geometry step ' + n)
  if (!/response_ok=1 /.test(steps[n].line))
    fail('geometry step ' + n + ' not ok: ' + steps[n].line)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (const n of [ 1, 2, 3 ]) {
  const s = st(n)
  one(s.reqs, /op=(open-dir|open-file) /, 'setup request step ' + n)
}
// Step 4: click active b title area -> consumed safe no-op.
none(st(4).reqs, /./, 'active title click must not send a request')
// Step 5: click active b trailing cell after title -> close b (non-last).
one(st(5).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'active trailing close cell close request')
one(st(5).bars, /^info host_tab_bar event=ok action=close visible=1 tabs=2 active_tab_index=1 /, 'close b bar geometry')
// Step 6: click active a title area -> consumed safe no-op.
none(st(6).reqs, /./, 'active a title click must not send a request')
// Step 7: click inactive Dir trailing cell -> selects Dir, never closes it.
one(st(7).reqs, /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'inactive trailing cell select request')
none(st(7).reqs, /"action":"close"/, 'inactive trailing cell must not close')
one(st(7).bars, /^info host_tab_bar event=ok action=select visible=1 tabs=2 active_tab_index=0 /, 'select Dir bar geometry')
// Step 8: click active Dir title -> consumed safe no-op.
none(st(8).reqs, /./, 'active Dir title click must not send a request')
// Step 9: click active Dir trailing cell -> closes Dir.
one(st(9).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'active Dir close request')
one(st(9).bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 /, 'close Dir bar geometry')
// Step 10: click remaining active a title -> safe no-op.
none(st(10).reqs, /./, 'active solo a title click must not send a request')
// Step 11: click remaining active a trailing cell -> closes last tab, bar hides.
one(st(11).reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'last active close cell request')
one(st(11).bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'last close hidden bar keeps live world')
console.log('  152 ' + mode + ': active title no-op / trailing close / inactive select / last close geometry PASS')
NODE

  em_token_value=$(cat "$EM_TOKEN")
  stop_em_service
  if grep -Fq "$em_token_value" "$em_mode_dir"/*.out "$em_mode_dir"/*.err \
      "$EM_DIR"/svc-"$em_mode".* "$EM_WORK"/* 2>/dev/null; then
    echo "test: 152 capability token leaked into $em_mode output/log/workspace" >&2
    exit 1
  fi
  if grep -aFq "$em_token_value" "$em_mode_dir"/*.ppm \
      "$em_mode_dir"/steps-*/*.ppm 2>/dev/null; then
    echo "test: 152 capability token leaked into $em_mode PPM" >&2
    exit 1
  fi
  check_ppm_ink "$em_mode_dir/visual.ppm" "$em_w" "$em_h" 100
  check_ppm_ink "$em_mode_dir/steps-visual/step-04.ppm" "$em_w" "$em_h" 100
  check_ppm_ink "$em_mode_dir/steps-visual/step-05.ppm" "$em_w" "$em_h" 100
  check_ppm_ink "$em_mode_dir/geometry.ppm" "$em_w" "$em_h" 100
  check_ppm_ink "$em_mode_dir/steps-geom/step-11.ppm" "$em_w" "$em_h" 100
}

run_mode legacy_dark dark "" wayland-test ""
run_mode legacy_light light "--theme light" wayland-test ""
run_mode windowed_light_zoom light "--windowed-view --theme light --size 20" wayland-test ""
run_mode legacy_dark_scale2 dark "" wayland-test-s2 ""

echo "test: PASS focused tab-bar active emph/inactive tab_text/no brackets + close-hit geometry dark/light/windowed/zoom/scale2 PPM"
