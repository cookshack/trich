#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 189. Todo 157 focused no-tab host slice: area/window tabs removed entirely
# (single implicit area internally, canonical compatibility per 156 decision).
# Verifies no tab bar/log/pixels/geometry/hit/cursor, no tab commands/keys
# (unbound safe no-ops, describe-key unbound, no op=tab requests), content
# starts at pane modeline row 0 with full rows, and buffer ring/bury/buffers/
# close-buffer + pane split/focus/resize/max/history/shell/compile/builtin/
# Dir/open-file remain live across legacy dark, windowed light and narrow
# layouts. PPM/log/token non-leak.

NT_DIR="$TMP/notab"
NT_WORK="$NT_DIR/work"
NT_FIXTURE="$NT_DIR/empty.events.jsonl"
mkdir -p "$NT_DIR" "$NT_WORK"
printf 'alpha\n' >"$NT_WORK/alpha.txt"
printf 'beta\n' >"$NT_WORK/beta.txt"
printf 'gamma\n' >"$NT_WORK/gamma.txt"
printf '{"type":"server.connected","data":{}}\n' >"$NT_FIXTURE"

start_nt_service() {
  nt_name=$1
  nt_runtime="$NT_DIR/runtime-$nt_name"
  NT_SOCK="$nt_runtime/context.sock"
  NT_TOKEN="$nt_runtime/token"
  mkdir -p "$nt_runtime"
  chmod 700 "$nt_runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$nt_runtime" \
    --work "$NT_WORK" --context-id "ctx-notab-$nt_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$NT_FIXTURE" \
    >"$NT_DIR/svc-$nt_name.out" 2>"$NT_DIR/svc-$nt_name.err" &
  NT_PID=$!
  SVC_PID=$NT_PID
  i=0
  while [ ! -S "$NT_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$NT_PID" 2>/dev/null; then
      echo "test: 193 service $nt_name exited early" >&2
      cat "$NT_DIR/svc-$nt_name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$NT_SOCK" ] || {
    echo "test: 193 service $nt_name socket missing" >&2
    cat "$NT_DIR/svc-$nt_name.err" >&2 || true
    exit 1
  }
}

stop_nt_service() {
  if [ -n "${NT_PID:-}" ]; then
    nt_old=$NT_PID
    kill -TERM "$NT_PID" 2>/dev/null || true
    wait "$NT_PID" 2>/dev/null || true
    NT_PID=""
    if [ "${SVC_PID:-}" = "$nt_old" ]; then
      SVC_PID=""
    fi
  fi
}

run_nt_host() {
  nt_name=$1
  nt_script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$NT_SOCK" --token-file "$NT_TOKEN" \
    --role edit --work "$NT_WORK" --width 800 --height 400 \
    --exit-after-ready --script "$nt_script" --ppm "$NT_DIR/$nt_name.ppm" \
    "$@" >"$NT_DIR/$nt_name.out" 2>"$NT_DIR/$nt_name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 193 host $nt_name exited $rc" >&2
    cat "$NT_DIR/$nt_name.out" "$NT_DIR/$nt_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$NT_DIR/$nt_name.err" || {
    echo "test: 193 host $nt_name missing ready" >&2
    cat "$NT_DIR/$nt_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$NT_DIR/$nt_name.out"; then
    echo "test: 193 host $nt_name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$NT_DIR/$nt_name.out" >&2 || true
    exit 1
  fi
}

# ---- A. Legacy dark: keys/commands/ring/bury/split/focus/resize/history/
# shell/compile/open-file/Dir/builtin/close-buffer, describe-key unbound.
start_nt_service legacy
cat >"$NT_DIR/legacy.txt" <<'SCRIPT'
command list
key C-t
key A-1
key A-2
key A-9
key C-x C-p
open-file alpha.txt 1 1
cursor-probe 75 50
click-at 40 28
command run run this line
open-file beta.txt 1 1
command run close buffer
pane split vertical
pane focus pane-1
pane resize root 0.4
command run buffers
key Escape
key C-x C-b
open-dir .
command run compile
text printf 'NT' > out.txt
key Enter
key C-h k
key C-t
key C-h k
key A-1
key C-h k
key C-x
key C-p
key Escape
SCRIPT
run_nt_host legacy "$NT_DIR/legacy.txt" \
  --ppm-step-dir "$NT_DIR/legacy-steps"
NT_TOKEN_VALUE=$(cat "$NT_TOKEN")
stop_nt_service

# ---- B. Windowed light + narrow: no tab row/bar pixels; active pane starts at
# modeline row 0 full rows; ring/bury/scroll remain live.
start_nt_service windowed
cat >"$NT_DIR/windowed.txt" <<'SCRIPT'
command list
key C-t
key A-2
open-file alpha.txt 1 1
open-file beta.txt 1 1
pane split vertical
pane focus pane-1
key C-x b
key Escape
scroll 1
key C-x C-b
command run buffers
key Escape
SCRIPT
run_nt_host windowed-light "$NT_DIR/windowed.txt" --windowed-view \
  --theme light --size 20 --ppm-step-dir "$NT_DIR/windowed-steps"
run_nt_host narrow "$NT_DIR/windowed.txt" --width 320 --height 200
NT_WIN_TOKEN=$(cat "$NT_TOKEN")
stop_nt_service

NT_DIR="$NT_DIR" NT_WORK="$NT_WORK" node <<'NODE'
const Fs = require('fs')
const dir = process.env.NT_DIR
const work = process.env.NT_WORK
function fail(msg) { console.error('test: 193 ' + msg); process.exit(1) }
function parse(file) {
  const lines = Fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let cur = { reqs: [], descs: [], lists: [], cursors: [], pointers: [], panes: [],
              modelines: [], cmds: [], close: [], events: [], prompts: [] }
  for (const l of lines) {
    if (l.startsWith('info window_request ')) cur.reqs.push(l)
    else if (l.startsWith('info describe_key ')) cur.descs.push(l)
    else if (l.startsWith('info host_command_list ')) cur.lists.push(l)
    else if (l.startsWith('info host_cursor ')) cur.cursors.push(l)
    else if (l.startsWith('info host_modeline_pointer ')) cur.pointers.push(l)
    else if (l.startsWith('info service_pane ')) cur.panes.push(l)
    else if (l.startsWith('info host_modeline ')) cur.modelines.push(l)
    else if (l.startsWith('info host_command kind=')) cur.cmds.push(l)
    else if (l.startsWith('info host_close_buffer ')) cur.close.push(l)
    else if (l.startsWith('info service_response ')) cur.events.push(l)
    else if (l.startsWith('info host_prompt ')) cur.prompts.push(l)
    else if (l.startsWith('info script_step ')) {
      const m = l.match(/index=(\d+)/)
      if (m) {
        steps[Number(m[1])] = { line: l, ...cur }
        cur = { reqs: [], descs: [], lists: [], cursors: [], pointers: [], panes: [],
                modelines: [], cmds: [], close: [], events: [], prompts: [] }
      }
    }
  }
  return { lines, steps }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function noTabChrome(lines, label) {
  if (lines.some(l => /^info host_tab_bar |^info host_tab_action |^info host_dir_tab /.test(l)))
    fail(label + ' emitted tab chrome logs')
  if (lines.some(l => /^info window_request .* op=tab /.test(l)))
    fail(label + ' sent op=tab request')
  if (lines.some(l => /^info host_cursor .*tab_strip|^info host_middle .*tab_strip/.test(l)))
    fail(label + ' emitted tab_strip hit/cursor')
}
function checkPpmNoTabBar(file, contentTop, lineH, theme) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  const d = b.subarray(p)
  const tabBg = theme === 'light' ? [ 203, 225, 223 ] : [ 8, 62, 85 ]
  let fill = 0
  for (let y = contentTop; y < Math.min(h, contentTop + lineH); y++) {
    for (let x = 0; x < w; x++) {
      const i = (y * w + x) * 3
      if (d[i] === tabBg[0] && d[i + 1] === tabBg[1] && d[i + 2] === tabBg[2]) fill++
    }
  }
  if (fill > w * 0.5)
    fail('PPM ' + file + ' still has full-width tab bar fill pixels=' + fill)
}
function viewport(lines) {
  const vpLine = [...lines].reverse().find(l => l.startsWith('info viewport ')) || ''
  const m = vpLine.match(/ line_h=(\d+) content_top=(\d+)/)
  if (!m) fail('missing viewport metrics')
  return { lineH: +m[1], contentTop: +m[2] }
}
{
  const { lines, steps } = parse(dir + '/legacy.out')
  noTabChrome(lines, 'legacy')
  one(lines, /^info host_cursor kind=text .* source=probe /, 'editable content cursor')
  // Step 1 command registry has no tab commands and includes ring/pane commands.
  const list = steps[1].lists
  one(list, / name="switch to buffer" key="C-x b" /, 'switch to buffer metadata')
  one(list, / name="buffers" key="C-x A-b" /, 'buffers metadata')
  one(list, / name="bury" key="C-x C-b" /, 'bury metadata')
  one(list, / name="close buffer" key="C-x k" /, 'close buffer metadata')
  one(list, / name="pane next or split" key="C-o" /, 'pane split metadata')
  for (const l of list) {
    if (/ name="(add tab|close tab|next tab|previous tab|switch to tab [1-9])" /.test(l))
      fail('removed tab command in registry: ' + l)
  }
  // Steps 2-6: old tab keys are unbound safe no-ops with no request/mutation.
  for (let n = 2; n <= 6; n++) {
    none(steps[n].reqs, /./, 'removed tab key step ' + n + ' request')
    none(steps[n].cmds, /command=".*tab/, 'removed tab key step ' + n + ' command')
    if (/op=tab /.test(steps[n].line)) fail('removed tab key op request step ' + n)
  }
  // Step 8 click on top content row hits pane modeline content, never tab bar.
  one(steps[9].pointers, /^info host_modeline_pointer action=(noop|focus) pane=pane-\d+ /, 'top-row click modeline hit')
  none(steps[9].reqs, /op=tab /, 'top-row click no tab request')
  // open-file/runline/split/focus/resize/buffers/bury/open-dir/compile work.
  one(steps[10].reqs, /op=shell-run .*"command_source":"line"/, 'run this line request')
  one(steps[12].reqs, /op=close-buffer /, 'close buffer request')
  one(steps[13].reqs, /op=pane .*"action":"split","orientation":"vertical"/, 'pane split request')
  one(steps[14].reqs, /op=pane .*"action":"focus","pane":"pane-1"/, 'pane focus request')
  one(steps[15].reqs, /op=pane .*"action":"resize","split":"root","ratio":0\.400000/, 'pane resize request')
  one(steps[16].reqs, /op=builtin .*"surface":"buffers"/, 'buffers open request')
  one(steps[18].reqs, /op=bury /, 'bury request')
  one(steps[19].reqs, /op=open-dir .*"path":"\."/, 'open-dir request')
  one(steps[20].prompts, /host_prompt active=1 kind=compile .*event=open/, 'compile prompt open')
  one(steps[22].reqs, /op=shell-run .*"surface":"compile"/, 'compile shell-run request')
  one(steps[20].cmds, /command="compile" .*ok=1/, 'compile command result')
  // Steps 23/25/28: describe-key for C-t/A-1/C-x C-p reports unbound.
  one(steps[24].descs, /^info describe_key key="C-t" command="" desc="" context="service" mode=\S+ found=0$/, 'describe C-t unbound')
  one(steps[26].descs, /^info describe_key key="A-1" command="" desc="" context="service" mode=\S+ found=0$/, 'describe A-1 unbound')
  one(steps[29].descs, /^info describe_key key="C-x C-p" command="" desc="" context="service" mode=\S+ found=0$/, 'describe C-x C-p unbound')
  // All panes sit at y=0 with full height (no reserved tab row); first pane
  // modeline row starts at content_top.
  const vp = viewport(lines)
  const panes = [...steps[15].panes, ...lines.filter(l => l.startsWith('info service_pane '))]
  if (!panes.length) fail('missing service_pane logs')
  for (const l of panes) {
    if (/ y=1 /.test(l)) fail('visible tab row geometry leaked into pane: ' + l)
    if (!/ y=0 /.test(l)) fail('pane did not start at y=0: ' + l)
  }
  const firstMl = steps[15].modelines[steps[15].modelines.length - 1] || lines.find(l => l.startsWith('info host_modeline ')) || ''
  if (!new RegExp(' pane_y=' + vp.contentTop + ' ').test(firstMl))
    fail('first pane modeline not at content_top/modeline row: ' + firstMl)
  checkPpmNoTabBar(dir + '/legacy.ppm', vp.contentTop, vp.lineH, 'dark')
  checkPpmNoTabBar(dir + '/legacy-steps/step-06.ppm', vp.contentTop, vp.lineH, 'dark')
  console.log('  todo157 legacy no-tab commands/keys/geometry/ring/pane/describe/PPM PASS')
}
{
  const { lines, steps } = parse(dir + '/windowed-light.out')
  noTabChrome(lines, 'windowed-light')
  const vp = viewport(lines)
  if (!lines.some(l => /^info service_window mode=windowed schema=2 view_only=1$/.test(l)))
    fail('windowed negotiation missing')
  if (!steps[1].lists.every(l => !/ name="(add tab|close tab|next tab|previous tab|switch to tab [1-9])" /.test(l)))
    fail('windowed-light registry still lists tab commands')
  const panes = lines.filter(l => l.startsWith('info service_pane '))
  if (!panes.length || panes.some(l => / y=1 /.test(l)))
    fail('windowed-light pane y=0 geometry missing')
  for (let n = 1; n <= 13; n++)
    if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
      fail('windowed-light step ' + n + ' failed')
  one(steps[6].reqs, /op=pane .*"action":"split","orientation":"vertical"/, 'windowed split request')
  one(steps[8].reqs, /op=builtin .*"surface":"buffers"/, 'windowed C-x b buffers prompt')
  one(steps[10].reqs, /op=view-scroll /, 'windowed scroll request')
  one(steps[11].reqs, /op=bury /, 'windowed bury request')
  checkPpmNoTabBar(dir + '/windowed-light.ppm', vp.contentTop, vp.lineH, 'light')
  console.log('  todo157 windowed-light no-tab geometry/ring/keys/PPM PASS')
}
{
  const { lines, steps } = parse(dir + '/narrow.out')
  noTabChrome(lines, 'narrow')
  const vp = viewport(lines)
  const panes = lines.filter(l => l.startsWith('info service_pane '))
  if (!panes.length || panes.some(l => / y=1 /.test(l)))
    fail('narrow pane y=0 geometry missing')
  for (let n = 1; n <= 13; n++)
    if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
      fail('narrow step ' + n + ' failed')
  checkPpmNoTabBar(dir + '/narrow.ppm', vp.contentTop, vp.lineH, 'dark')
  one(lines, /^info host_modeline surface=editable .* row_y=19 /, 'narrow modeline starts at row 0')
  console.log('  todo157 narrow no-tab geometry/modeline/PPM PASS')
}
NODE

# Token non-leak across logs and PPMs.
for f in "$NT_DIR"/*.out "$NT_DIR"/*.err "$NT_DIR"/svc-*.; do
  [ -f "$f" ] || continue
  if grep -Fq "$NT_TOKEN_VALUE" "$f" || grep -Fq "$NT_WIN_TOKEN" "$f"; then
    echo "test: 193 capability token leaked into $f" >&2
    exit 1
  fi
done
if grep -aFq "$NT_TOKEN_VALUE" "$NT_DIR"/*.ppm "$NT_DIR"/*/step-*.ppm 2>/dev/null ||
   grep -aFq "$NT_WIN_TOKEN" "$NT_DIR"/*.ppm "$NT_DIR"/*/step-*.ppm 2>/dev/null; then
  echo "test: 193 capability token leaked into PPM" >&2
  exit 1
fi
for p in "$NT_DIR/legacy.ppm" "$NT_DIR/windowed-light.ppm" "$NT_DIR/narrow.ppm"; do
  check_ppm_ink "$p" 800 400 100 2>/dev/null || check_ppm_ink "$p" 320 200 50
done
echo "test: PASS todo157 host no area tab bar/geometry/hit/commands/keys + ring/splits/modeline/PPM"
