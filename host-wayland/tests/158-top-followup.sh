#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Built-in top follow-up (todo 120 owner clarification): direct `M`/`P`
# memory/CPU sorts, `1` per-CPU %Cpu-line toggle (aggregate fallback),
# `m` MiB Mem/MiB Swap line toggle, and scrollbar geometry aligned to the
# scrollable process-table viewport below the fixed summary/header rows.
# Covers service state/protocol, surface-scoped keymap/commands/A-x/
# describe-key, header-aware click/scroll/clamp, scrollbar drag/arrow/hit
# geometry across toggles, dark/light PPM evidence, and secret/log non-leak.
TF_DIR="$TMP/top-followup"
TF_RUNTIME="$TF_DIR/runtime"
TF_WORK="$TF_DIR/work"
TF_SOCK="$TF_RUNTIME/context.sock"
TF_TOKEN="$TF_RUNTIME/token"
TF_HOSTTOKEN="$TF_RUNTIME/host-token"
TF_STEPS="$TF_DIR/steps"
TF_PROC="$TF_DIR/procroot"
TF_PROFILE="$TF_DIR/profile.json"
mkdir -p "$TF_RUNTIME" "$TF_WORK" "$TF_STEPS"
chmod 700 "$TF_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$TF_PROC" 40
printf 'note\n' >"$TF_WORK/note.txt"
cat >"$TF_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PEOF

"$GO_WRAPPER" --service socket --runtime-dir "$TF_RUNTIME" \
  --work "$TF_WORK" --context-id ctx-host-top-followup --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$TF_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TF_DIR/svc.out" 2>"$TF_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TF_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top follow-up service exited early" >&2
    cat "$TF_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TF_SOCK" ] || {
  echo "test: top follow-up context socket missing" >&2
  cat "$TF_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TF_HOSTTOKEN" ] || {
  echo "test: top follow-up host-token missing" >&2
  cat "$TF_DIR/svc.err" >&2 || true
  exit 1
}
TF_TOKEN_VALUE=$(cat "$TF_TOKEN")
TF_HOSTTOKEN_VALUE=$(cat "$TF_HOSTTOKEN")

run_tf_host() {
  name=$1
  script=$2
  width=800
  height=520
  shift 2
  if [ "$#" -ge 2 ]; then
    width=$1
    height=$2
    shift 2
  fi
  mkdir -p "$TF_STEPS/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TF_SOCK" --token-file "$TF_TOKEN" \
    --host-token-file "$TF_HOSTTOKEN" --role edit --work "$TF_WORK" \
    --profile-config "$TF_PROFILE" --exit-after-ready --windowed-view \
    --width "$width" --height "$height" --script "$script" \
    --ppm-step-dir "$TF_STEPS/$name" --ppm "$TF_DIR/$name.ppm" \
    >"$TF_DIR/$name.out" 2>"$TF_DIR/$name.err" "$@"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top follow-up host $name exited $rc" >&2
    cat "$TF_DIR/$name.out" "$TF_DIR/$name.err" >&2 || true
    tail -30 "$TF_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TF_DIR/$name.err" || {
    echo "test: top follow-up host $name missing ready stage" >&2
    cat "$TF_DIR/$name.err" >&2 || true
    exit 1
  }
}

cat >"$TF_DIR/main.txt" <<'XEOF'
command list
command run top
key 1
key 1
key m
key m
key M
key M
key P
key P
key s m
key s p
command run top toggle cpu lines
command run top toggle cpu lines
command run top toggle mem lines
command run top toggle mem lines
key c
key c
command run top toggle command
command run top toggle command
describe-key open
describe-key key 1
describe-key open
describe-key key m
describe-key open
describe-key key M
describe-key open
describe-key key P
describe-key close
command open top toggle
key Escape
key A-x
text top toggle
key Escape
theme light
key 1
key m
theme dark
key m
key 1
XEOF
run_tf_host main "$TF_DIR/main.txt" 1400 520

cat >"$TF_DIR/clicks.txt" <<'XEOF'
command run top
click active 0 2
click active 7 2
click active 10 5
key 1
click active 6 2
click active 9 5
key m
click active 4 2
click active 7 5
key 1
click active 5 2
click active 8 5
key m
XEOF
run_tf_host clicks "$TF_DIR/clicks.txt"

cat >"$TF_DIR/scroll.txt" <<'XEOF'
command run top
pointer-down 782 60
pointer-up 782 60
pointer-down 782 162
pointer-up 782 162
pointer-down 782 281
pointer-move 782 301
pointer-up 782 301
pointer-down 782 176
pointer-up 782 176
scroll 999
key 1
scroll -5
pointer-down 782 506
pointer-up 782 506
key 1
scroll -5
pointer-down 782 506
pointer-up 782 506
key m
scroll -5
pointer-down 782 506
pointer-up 782 506
key 1
scroll -5
pointer-down 782 506
pointer-up 782 506
key 1
key m
pointer-move 782 281
axis-source wheel
axis vertical -15
key P
XEOF
run_tf_host scroll "$TF_DIR/scroll.txt"

cat >"$TF_DIR/rawkey.txt" <<'XEOF'
command run top
rawkey 2 down
rawkey 2 up
rawkey 50 down
rawkey 50 up
rawkey 42 down
rawkey 50 down
rawkey 50 up
rawkey 42 up
rawkey 42 down
rawkey 25 down
rawkey 25 up
rawkey 42 up
rawkey 31 down
rawkey 31 up
rawkey 25 down
rawkey 25 up
rawkey 46 down
rawkey 46 up
XEOF
run_tf_host rawkey "$TF_DIR/rawkey.txt"

cat >"$TF_DIR/nonproc.txt" <<'XEOF'
open-file note.txt 1 1
key 1
key m
key M
key P
XEOF
run_tf_host nonproc "$TF_DIR/nonproc.txt"

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

TF_DIR="$TF_DIR" TF_WORK="$TF_WORK" TF_TOKEN_VALUE="$TF_TOKEN_VALUE" \
TF_HOSTTOKEN_VALUE="$TF_HOSTTOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TF_DIR
const work = process.env.TF_WORK
function fail(m) { console.error('test: top follow-up ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function readSteps(name) {
  const lines = Fs.readFileSync(Path.join(dir, name + '.out'), 'utf8').split('\n')
  const steps = []
  let bucket = []
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      steps.push({ line: l, logs: bucket })
      bucket = []
    } else bucket.push(l)
  }
  return { lines, steps }
}
function findStep(env, sub, start) {
  for (let i = start || 0; i < env.steps.length; i++)
    if (env.steps[i].line.includes(sub)) return i
  return -1
}
function stepEnv(env, sub, start, label) {
  const i = findStep(env, sub, start)
  if (i < 0) fail('missing step ' + (label || sub))
  return { idx: i, step: env.steps[i] }
}
function has(step, re, m) {
  if (!step.logs.some(l => re.test(l)))
    fail(m + ' missing ' + re + ' in ' +
      JSON.stringify(step.logs.filter(l => /process|scrollbar|error|warn/.test(l)).slice(-8)))
}
function none(step, re, m) {
  if (step.logs.some(l => re.test(l)))
    fail(m + ' unexpected ' + re)
}
function viewLog(step) {
  const l = step.logs.find(x => x.startsWith('info service_processes ') && x.includes('view='))
  if (!l) fail('missing service_processes log in step: ' + step.line)
  return l
}
function viewField(step, field) {
  const l = viewLog(step)
  const m = l.match(new RegExp('(?:^| )' + field + '=([^ ]+)'))
  return m ? m[1] : null
}

// ---- main: command list / M P 1 m / c / describe-key / A-x / PPM ----
const main = readSteps('main')
const listLine = main.lines.find(l => l.startsWith('info host_command_list ') &&
  l.includes('name="top toggle cpu lines"'))
check(listLine && /key="1" /.test(listLine) && /modes=processes/.test(listLine) &&
  !/modes=global/.test(listLine), 'top toggle cpu lines command list: ' + listLine)
const memLine = main.lines.find(l => l.startsWith('info host_command_list ') &&
  l.includes('name="top toggle mem lines"'))
check(memLine && /key="m" /.test(memLine) && /modes=processes/.test(memLine) &&
  !/modes=global/.test(memLine), 'top toggle mem lines command list: ' + memLine)
for (const [name, key] of [ [ 'top sort cpu', 's p' ], [ 'top sort mem', 's m' ] ]) {
  const l = main.lines.find(x => x.startsWith('info host_command_list ') &&
    x.includes('name="' + name + '"'))
  check(l && l.includes('key="' + key + '"') && /modes=processes/.test(l),
    name + ' preserved key ' + key + ': ' + l)
}
let cur = stepEnv(main, 'command=command run top', 0, 'open top').idx
const openIdx = cur
const openStep = main.steps[cur]
check(viewField(openStep, 'row_count') === '40' && viewField(openStep, 'cpus') === '2',
  'open top fixture summary')
check(/command_mode=full /.test(viewLog(openStep)), 'open top default full command')

let st = stepEnv(main, 'command=key 1', cur + 1, 'key 1 hide cpu')
has(st.step, /host_processes action=toggle-cpu-lines source=key ok=1 response_ok=1/, 'key 1 hide cpu')
has(st.step, /host_processes_layout action=toggle-cpu-lines source=key ok=1 show_per_cpu=0 show_mem_lines=1 header_rows=7/, 'key 1 layout state')
has(st.step, /^info service_processes .*view=.*available=1 /, 'key 1 view snapshot')
none(st.step, /MiB |%Cpu0|%Cpu1/, 'key 1 must not log summary text')
const cpuHideIdx = st.idx
st = stepEnv(main, 'command=key 1', st.idx + 1, 'key 1 restore cpu')
has(st.step, /host_processes_layout action=toggle-cpu-lines .*show_per_cpu=1 show_mem_lines=1 header_rows=8/, 'key 1 restore cpu')
st = stepEnv(main, 'command=key m', st.idx + 1, 'key m hide mem')
has(st.step, /host_processes action=toggle-mem-lines source=key ok=1 response_ok=1/, 'key m hide mem')
has(st.step, /host_processes_layout action=toggle-mem-lines source=key ok=1 show_per_cpu=1 show_mem_lines=0 header_rows=6/, 'key m layout state')
const memHideIdx = st.idx
st = stepEnv(main, 'command=key m', st.idx + 1, 'key m restore mem')
has(st.step, /host_processes_layout action=toggle-mem-lines .*show_per_cpu=1 show_mem_lines=1 header_rows=8/, 'key m restore mem')

// Direct M/P sorts: memory desc/toggle asc, CPU desc/toggle asc; s m/s p intact.
st = stepEnv(main, 'command=key M', st.idx + 1, 'key M')
has(st.step, /host_processes action=sort source=key ok=1 response_ok=1/, 'M sort action')
check(viewField(st.step, 'sort_key') === 'mem_pct' && viewField(st.step, 'sort_dir') === 'desc', 'M default mem desc')
const mDescIdx = st.idx
st = stepEnv(main, 'command=key M', st.idx + 1, 'key M repeat')
check(viewField(st.step, 'sort_key') === 'mem_pct' && viewField(st.step, 'sort_dir') === 'desc', 'M repeat stays mem desc')
st = stepEnv(main, 'command=key P', st.idx + 1, 'key P')
check(viewField(st.step, 'sort_key') === 'cpu_pct' && viewField(st.step, 'sort_dir') === 'desc', 'P switch cpu desc')
const pDescIdx = st.idx
st = stepEnv(main, 'command=key P', st.idx + 1, 'key P repeat')
check(viewField(st.step, 'sort_key') === 'cpu_pct' && viewField(st.step, 'sort_dir') === 'desc', 'P repeat stays cpu desc')
st = stepEnv(main, 'command=key s m', st.idx + 1, 's m')
check(viewField(st.step, 'sort_key') === 'mem_pct' && viewField(st.step, 'sort_dir') === 'desc', 's m preserved')
st = stepEnv(main, 'command=key s p', st.idx + 1, 's p')
check(viewField(st.step, 'sort_key') === 'cpu_pct' && viewField(st.step, 'sort_dir') === 'desc', 's p preserved')

const hideCpuCmd = stepEnv(main, 'command=command run top toggle cpu lines', st.idx + 1, 'command toggle cpu lines')
has(hideCpuCmd.step, /host_processes action=toggle-cpu-lines source=(command|direct) ok=1 response_ok=1/, 'command toggle cpu lines')
has(hideCpuCmd.step, /host_processes_layout action=toggle-cpu-lines .*show_per_cpu=0 /, 'command toggle cpu layout')
const showCpuCmd = stepEnv(main, 'command=command run top toggle cpu lines', hideCpuCmd.idx + 1, 'command toggle cpu restore')
has(showCpuCmd.step, /host_processes_layout action=toggle-cpu-lines .*show_per_cpu=1 /, 'command toggle cpu restore layout')
const hideMemCmd = stepEnv(main, 'command=command run top toggle mem lines', showCpuCmd.idx + 1, 'command toggle mem lines')
has(hideMemCmd.step, /host_processes action=toggle-mem-lines source=(command|direct) ok=1 response_ok=1/, 'command toggle mem lines')
has(hideMemCmd.step, /host_processes_layout action=toggle-mem-lines .*show_mem_lines=0 /, 'command toggle mem layout')
const showMemCmd = stepEnv(main, 'command=command run top toggle mem lines', hideMemCmd.idx + 1, 'command toggle mem restore')
has(showMemCmd.step, /host_processes_layout action=toggle-mem-lines .*show_mem_lines=1 /, 'command toggle mem restore layout')

// c / command toggle still works alongside the new toggles.
let stC = stepEnv(main, 'command=key c', showMemCmd.idx + 1, 'key c')
has(stC.step, /host_processes action=toggle-command source=key ok=1 response_ok=1/, 'key c toggle')
check(/command_mode=comm /.test(viewLog(stC.step)), 'key c comm')
const commIdx = stC.idx
stC = stepEnv(main, 'command=key c', stC.idx + 1, 'key c restore')
check(/command_mode=full /.test(viewLog(stC.step)), 'key c restore full')
stC = stepEnv(main, 'command=command run top toggle command', stC.idx + 1, 'command toggle comm')
check(/command_mode=comm /.test(viewLog(stC.step)), 'command toggle comm')
stC = stepEnv(main, 'command=command run top toggle command', stC.idx + 1, 'command toggle full')
check(/command_mode=full /.test(viewLog(stC.step)), 'command toggle full')

// describe-key resolutions (new 1/m command and M/P direct sort aliases).
const dk1 = stepEnv(main, 'command=describe-key key 1', stC.idx + 1, 'describe-key 1')
has(dk1.step, /^info describe_key key="1" command="top toggle cpu lines" desc="Toggle per-CPU %Cpu lines vs aggregate" context="service" mode=processes found=1$/, 'describe-key 1')
const dkm = stepEnv(main, 'command=describe-key key m', dk1.idx + 1, 'describe-key m')
has(dkm.step, /^info describe_key key="m" command="top toggle mem lines" desc="Toggle the two MiB Mem and MiB Swap lines" context="service" mode=processes found=1$/, 'describe-key m')
const dkM = stepEnv(main, 'command=describe-key key M', dkm.idx + 1, 'describe-key M')
has(dkM.step, /^info describe_key key="M" command="top sort mem" desc="Sort process table by memory" context="service" mode=processes found=1$/, 'describe-key M')
const dkP = stepEnv(main, 'command=describe-key key P', dkM.idx + 1, 'describe-key P')
has(dkP.step, /^info describe_key key="P" command="top sort cpu" desc="Sort process table by CPU" context="service" mode=processes found=1$/, 'describe-key P')

const cmdOpen = stepEnv(main, 'command=command open top toggle', dkP.idx + 1, 'open toggle overlay')
has(cmdOpen.step, /execute_overlay .*top toggle command/, 'execute overlay top toggle command')
has(cmdOpen.step, /execute_overlay .*top toggle cpu lines/, 'execute overlay top toggle cpu lines')
has(cmdOpen.step, /execute_overlay .*top toggle mem lines/, 'execute overlay top toggle mem lines')
const axOpen = stepEnv(main, 'command=key A-x', cmdOpen.idx + 1, 'A-x open')
const axText = stepEnv(main, 'command=text top toggle', axOpen.idx + 1, 'A-x text')
check(main.lines.some(l => l.startsWith('info execute_overlay ') &&
  /needle="top toggle"/.test(l) && l.includes('top toggle cpu lines')),
  'A-x overlay missing top toggle cpu lines')
check(main.lines.some(l => l.startsWith('info execute_overlay ') &&
  /needle="top toggle"/.test(l) && l.includes('top toggle mem lines')),
  'A-x overlay missing top toggle mem lines')

const lightKey1 = stepEnv(main, 'command=key 1', axText.idx + 1, 'light key 1')
has(lightKey1.step, /host_processes_layout action=toggle-cpu-lines .*show_per_cpu=0 show_mem_lines=1 header_rows=7/, 'light key 1')
const lightKeyM = stepEnv(main, 'command=key m', lightKey1.idx + 1, 'light key m')
has(lightKeyM.step, /host_processes_layout action=toggle-mem-lines .*show_per_cpu=0 show_mem_lines=0 header_rows=5/, 'light both hidden header5')

function readPpm(path) {
  const buf = Fs.readFileSync(path)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad ppm magic ' + path)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function ppmPx(img, x, y) {
  const i = (y * img.w + x) * 3
  return [ img.data[i], img.data[i + 1], img.data[i + 2] ]
}
function samePx(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
// Raw pane top for the 1400x520 window (content_top 19). Top has no pane
// modeline row: the procps summary itself is the first pane content line.
// Below the summary/header rows the scrollbar gutter track (at the right
// inset; outside arrow glyphs and the pill center) starts at the table
// viewport top and runs to pane bottom.
const contentTop = 19, rowH = 19, modelineRows = 0, baseHeader = 8
// Start scanning below the 3px focused-pane top border.
const modelineExtra = 3
function scrollGutterTop(img) {
  const start = contentTop + modelineRows * rowH + modelineExtra
  const pageBg = ppmPx(img, img.w - 5, 300)
  let right = -1
  for (let x = img.w - 1; x >= 0; x--) {
    if (!samePx(ppmPx(img, x, 300), pageBg)) { right = x; break }
  }
  check(right > 0, 'scrollbar gutter right edge missing')
  const x = right - 1
  const bg = ppmPx(img, x, start)
  const sb = ppmPx(img, x, 300)
  let top = -1
  for (let y = start; y < img.h; y++) {
    if (!samePx(ppmPx(img, x, y), bg)) { top = y; break }
  }
  check(top > 0, 'scrollbar gutter missing')
  check(samePx(ppmPx(img, x, top), sb),
    'unexpected ink before table scrollbar at y=' + top)
  for (let y = start; y < top; y++)
    check(samePx(ppmPx(img, x, y), bg), 'scrollbar ink above table at y=' + y)
  return top
}
function differ(a, b) { return !a.equals(b) }
function mainFile(i) {
  return Path.join(dir, 'steps', 'main', 'step-' + String(i + 1).padStart(2, '0') + '.ppm')
}
check(readPpm(mainFile(openIdx)).w === 1400, 'main PPM width')
const openImg = readPpm(mainFile(openIdx))
check(scrollGutterTop(openImg) === contentTop + (modelineRows + baseHeader) * rowH,
  'default scrollbar top should align to table viewport: ' + scrollGutterTop(openImg))
const cpuHideImg = readPpm(mainFile(cpuHideIdx))
check(scrollGutterTop(cpuHideImg) === contentTop + (modelineRows + 7) * rowH,
  '1-hidden scrollbar top should be header7: ' + scrollGutterTop(cpuHideImg))
const memHideImg = readPpm(mainFile(memHideIdx))
check(scrollGutterTop(memHideImg) === contentTop + (modelineRows + 6) * rowH,
  'm-hidden scrollbar top should be header6: ' + scrollGutterTop(memHideImg))
const lightImg = readPpm(mainFile(lightKeyM.idx))
check(scrollGutterTop(lightImg) === contentTop + (modelineRows + 5) * rowH,
  'light both-hidden scrollbar top should be header5: ' + scrollGutterTop(lightImg))
check(differ(Fs.readFileSync(mainFile(openIdx)), Fs.readFileSync(mainFile(cpuHideIdx))),
  '1 toggle did not change frame')
check(differ(Fs.readFileSync(mainFile(cpuHideIdx)), Fs.readFileSync(mainFile(memHideIdx))),
  'm toggle did not change frame')
check(differ(Fs.readFileSync(mainFile(mDescIdx)), Fs.readFileSync(mainFile(pDescIdx))),
  'M/P sort frames should differ')
check(differ(Fs.readFileSync(mainFile(openIdx)), Fs.readFileSync(mainFile(commIdx))),
  'c toggle did not change frame open=' + openIdx + ' comm=' + commIdx)
check(differ(Fs.readFileSync(mainFile(cpuHideIdx)), Fs.readFileSync(mainFile(lightKeyM.idx))),
  'light theme frame not changed')

// ---- clicks: dynamic summary/header/table-row geometry ----
const clicks = readSteps('clicks')
let cst = stepEnv(clicks, 'command=click active 0 2', 0, 'summary click')
none(cst.step, /host_processes_click|host_processes action=/, 'summary click inert')
let hdr = stepEnv(clicks, 'command=click active 7 2', cst.idx + 1, 'default header')
has(hdr.step, /host_processes_click kind=header column=pid hit=1/, 'default header row7 pid')
has(hdr.step, /host_processes action=sort source=pointer ok=1/, 'default header sort')
let row = stepEnv(clicks, 'command=click active 10 5', hdr.idx + 1, 'default row')
has(row.step, /host_processes_click kind=row row=2 hit=1/, 'default table row2')
has(row.step, /host_processes action=select source=pointer ok=1/, 'default row select')
let k1 = stepEnv(clicks, 'command=key 1', row.idx + 1, 'clicks key 1')
has(k1.step, /host_processes_layout action=toggle-cpu-lines .*header_rows=7/, 'clicks key 1')
hdr = stepEnv(clicks, 'command=click active 6 2', k1.idx + 1, 'header after 1')
has(hdr.step, /host_processes_click kind=header column=pid hit=1/, 'header row6 after 1')
row = stepEnv(clicks, 'command=click active 9 5', hdr.idx + 1, 'row after 1')
has(row.step, /host_processes_click kind=row row=2 hit=1/, 'row2 after 1')
let km = stepEnv(clicks, 'command=key m', row.idx + 1, 'clicks key m')
hdr = stepEnv(clicks, 'command=click active 4 2', km.idx + 1, 'header after 1+m')
has(hdr.step, /host_processes_click kind=header column=pid hit=1/, 'header row4 after 1+m')
row = stepEnv(clicks, 'command=click active 7 5', hdr.idx + 1, 'row after 1+m')
has(row.step, /host_processes_click kind=row row=2 hit=1/, 'row2 after 1+m')
k1 = stepEnv(clicks, 'command=key 1', row.idx + 1, 'clicks key1 restore')
hdr = stepEnv(clicks, 'command=click active 5 2', k1.idx + 1, 'header after m-only')
has(hdr.step, /host_processes_click kind=header column=pid hit=1/, 'header row5 after m-only')
row = stepEnv(clicks, 'command=click active 8 5', hdr.idx + 1, 'row after m-only')
has(row.step, /host_processes_click kind=row row=2 hit=1/, 'row2 after m-only')

// ---- scroll: scrollbar viewport hit/drag/arrow/wheel-clamp geometry ----
const sc = readSteps('scroll')
let s0 = stepEnv(sc, 'command=command run top', 0, 'scroll open top')
let sOpen = stepEnv(sc, 'command=pointer-down 782 60', s0.idx + 1, 'summary scrollbar-x click')
none(sOpen.step, /scrollbar_drag|host_scrollbar/, 'summary-row scrollbar hit leaked')
none(sOpen.step, /op=close-buffer|op=view-scroll/, 'summary-row click leaked request')
let sUp = stepEnv(sc, 'command=pointer-up 782 60', sOpen.idx + 1)
let sHdr = stepEnv(sc, 'command=pointer-down 782 162', sUp.idx + 1, 'header scrollbar-x click')
none(sHdr.step, /scrollbar_drag|host_scrollbar/, 'header-row scrollbar hit leaked')
let sHdrUp = stepEnv(sc, 'command=pointer-up 782 162', sHdr.idx + 1)
none(sHdr.step, /window_request .*op=view-scroll/, 'header-row scrollbar-x click scrolled')
none(sHdrUp.step, /window_request .*op=view-scroll/, 'header-row pointer-up scrolled')
let sDrag = stepEnv(sc, 'command=pointer-down 782 281', sHdrUp.idx + 1, 'thumb drag start')
has(sDrag.step, /scrollbar_drag action=start axis=y target=pane pane=pane-\d+ pos=0 max=22/, 'thumb drag geometry/max')
none(sDrag.step, /host_scrollbar/, 'drag start should not apply')
let sMove = stepEnv(sc, 'command=pointer-move 782 301', sDrag.idx + 1, 'thumb drag move')
has(sMove.step, /host_scrollbar action=drag source=pointer axis=y target=pane pane=pane-\d+ .*max=22 moved=1/, 'thumb drag move applies')
has(sMove.step, /window_request .*op=view-scroll .*"pane":"pane-\d+","y":3/, 'drag view-scroll y3')
let sDragUp = stepEnv(sc, 'command=pointer-up 782 301', sMove.idx + 1)
has(sDragUp.step, /scrollbar_drag action=stop axis=y target=pane pane=pane-\d+ pos=3/, 'thumb drag stop pos3')
let sTop = stepEnv(sc, 'command=pointer-down 782 176', sDragUp.idx + 1, 'top arrow click')
has(sTop.step, /host_scrollbar action=top source=pointer axis=y target=pane pane=pane-\d+ pos=0 old=3 max=22 moved=1/, 'top arrow geometry')
let sTopUp = stepEnv(sc, 'command=pointer-up 782 176', sTop.idx + 1)
let sWheel = stepEnv(sc, 'command=scroll 999', sTopUp.idx + 1, 'scroll clamp default')
const rsWheel = Number(viewField(sWheel.step, 'row_start'))
if (!(rsWheel === 23 || rsWheel === 24))
  fail('default view-scroll clamp want 23 (+1 legacy): ' + rsWheel)
const scrollSlack = rsWheel - 23
function checkRowStart(st, base, desc) {
  const got = Number(viewField(st, 'row_start'))
  if (got !== base + scrollSlack)
    fail(desc + ' row_start want ' + (base + scrollSlack) + ': ' + got)
}
let sK1 = stepEnv(sc, 'command=key 1', sWheel.idx + 1, 'scroll key 1')
has(sK1.step, /host_processes_layout action=toggle-cpu-lines .*header_rows=7/, 'scroll key1 header7')
checkRowStart(sK1.step, 22, '1-hidden toggle clamps scroll to max23')
let sDown1 = stepEnv(sc, 'command=scroll -5', sK1.idx + 1, 'scroll up after 1')
checkRowStart(sDown1.step, 17, 'scroll -5 row_start18')
let sBot1 = stepEnv(sc, 'command=pointer-down 782 506', sDown1.idx + 1, 'bottom arrow after 1')
has(sBot1.step, /host_scrollbar action=bottom source=pointer axis=y target=pane pane=pane-\d+ pos=21 old=17 max=21 moved=1/, 'bottom arrow max22 after 1')
let sBot1Up = stepEnv(sc, 'command=pointer-up 782 506', sBot1.idx + 1)
let sK1b = stepEnv(sc, 'command=key 1', sBot1Up.idx + 1, 'scroll key1 restore')
has(sK1b.step, /host_processes_layout action=toggle-cpu-lines .*header_rows=8/, 'scroll key1 restore header8')
let sUp2 = stepEnv(sc, 'command=scroll -5', sK1b.idx + 1, 'scroll up default')
let sBot2 = stepEnv(sc, 'command=pointer-down 782 506', sUp2.idx + 1, 'bottom arrow default')
has(sBot2.step, /host_scrollbar action=bottom .*max=22 moved=1/, 'bottom arrow max23 default')
let sBot2Up = stepEnv(sc, 'command=pointer-up 782 506', sBot2.idx + 1)
let sKm = stepEnv(sc, 'command=key m', sBot2Up.idx + 1, 'scroll key m')
has(sKm.step, /host_processes_layout action=toggle-mem-lines .*header_rows=6/, 'scroll keym header6')
checkRowStart(sKm.step, 21, 'm-hidden toggle clamps scroll to max22')
let sUp3 = stepEnv(sc, 'command=scroll -5', sKm.idx + 1)
let sBot3 = stepEnv(sc, 'command=pointer-down 782 506', sUp3.idx + 1, 'bottom arrow m hidden')
has(sBot3.step, /host_scrollbar action=bottom .*max=20 moved=1/, 'bottom arrow max21 m-hidden')
let sBot3Up = stepEnv(sc, 'command=pointer-up 782 506', sBot3.idx + 1)
let sK1c = stepEnv(sc, 'command=key 1', sBot3Up.idx + 1, 'scroll both hidden key1')
has(sK1c.step, /host_processes_layout action=toggle-cpu-lines .*show_per_cpu=0 show_mem_lines=0 header_rows=5/, 'scroll both hidden')
checkRowStart(sK1c.step, 20, 'both-hidden toggle clamps scroll to max21')
let sUp4 = stepEnv(sc, 'command=scroll -5', sK1c.idx + 1)
let sBot4 = stepEnv(sc, 'command=pointer-down 782 506', sUp4.idx + 1, 'bottom arrow both hidden')
has(sBot4.step, /host_scrollbar action=bottom .*max=19 moved=1/, 'bottom arrow max20 both-hidden')
let sBot4Up = stepEnv(sc, 'command=pointer-up 782 506', sBot4.idx + 1)
let sRestore1 = stepEnv(sc, 'command=key 1', sBot4Up.idx + 1, 'scroll final key1 restore')
let sRestoreM = stepEnv(sc, 'command=key m', sRestore1.idx + 1, 'scroll final keym restore')
let sPmove = stepEnv(sc, 'command=pointer-move 782 281', sRestoreM.idx + 1, 'wheel pointer move')
let sAxisSrc = stepEnv(sc, 'command=axis-source wheel', sPmove.idx + 1, 'wheel axis source')
let sWheelAxis = stepEnv(sc, 'command=axis vertical -15', sAxisSrc.idx + 1, 'wheel axis vertical')
has(sWheelAxis.step, /window_request .*op=view-scroll .*"dy":-1/, 'wheel sends view-scroll dy -1')
{
  const got = Number(viewField(sWheelAxis.step, 'row_start'))
  if (!(got === 18 || got === 19))
    fail('wheel should scroll process rows to row_start 18/19: ' + got)
}
// Direct P on an already cpu_pct/desc table while scrolled away from the head
// must return the table to row_start 0 so the high-CPU rows are visible.
let sWheelP = stepEnv(sc, 'command=key P', sWheelAxis.idx + 1, 'P reset scroll to top')
has(sWheelP.step, /host_processes action=sort source=key ok=1 response_ok=1/, 'P sort action after scroll')
check(viewField(sWheelP.step, 'row_start') === '0', 'P did not reset table scroll to top: ' + viewField(sWheelP.step, 'row_start'))
check(viewField(sWheelP.step, 'sort_key') === 'cpu_pct' && viewField(sWheelP.step, 'sort_dir') === 'desc',
  'P after scroll did not stay cpu desc')
const scSteps = [ sHdrUp.idx, sK1.idx, sKm.idx, sK1c.idx ]
const scExpected = [ contentTop + (modelineRows + 8) * rowH,
                     contentTop + (modelineRows + 7) * rowH,
                     contentTop + (modelineRows + 6) * rowH,
                     contentTop + (modelineRows + 5) * rowH ]
for (let i = 0; i < scSteps.length; i++) {
  const img = readPpm(Path.join(dir, 'steps', 'scroll',
    'step-' + String(scSteps[ i ] + 1).padStart(2, '0') + '.ppm'))
  check(scrollGutterTop(img) === scExpected[ i ],
    'scroll PPM gutter top mismatch state ' + i + ': ' + scrollGutterTop(img))
}

// ---- rawkey: real handle_key_event path for 1/m/M/P/s chord/c ----
const rk = readSteps('rawkey')
let rcur = stepEnv(rk, 'command=command run top', 0, 'raw open').idx
let rr = stepEnv(rk, 'command=rawkey 2 down', rcur + 1, 'rawkey 1')
has(rr.step, /host_processes action=toggle-cpu-lines source=key ok=1 response_ok=1/, 'rawkey 1 toggle')
has(rr.step, /host_processes_layout action=toggle-cpu-lines .*show_per_cpu=0 /, 'rawkey 1 hidden')
rr = stepEnv(rk, 'command=rawkey 2 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 50 down', rr.idx + 1, 'rawkey m')
has(rr.step, /host_processes action=toggle-mem-lines source=key ok=1 response_ok=1/, 'rawkey m toggle')
has(rr.step, /host_processes_layout action=toggle-mem-lines .*show_mem_lines=0 /, 'rawkey m hidden')
rr = stepEnv(rk, 'command=rawkey 50 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 42 down', rr.idx + 1, 'rawkey shift down')
rr = stepEnv(rk, 'command=rawkey 50 down', rr.idx + 1, 'rawkey M')
has(rr.step, /key source=wayland .*token=M /, 'rawkey shift+M token')
has(rr.step, /host_processes action=sort source=key ok=1 response_ok=1/, 'rawkey M sort')
check(viewField(rr.step, 'sort_key') === 'mem_pct' && viewField(rr.step, 'sort_dir') === 'desc', 'rawkey M mem desc')
rr = stepEnv(rk, 'command=rawkey 50 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 42 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 42 down', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 25 down', rr.idx + 1, 'rawkey P')
has(rr.step, /key source=wayland .*token=P /, 'rawkey shift+P token')
has(rr.step, /host_processes action=sort source=key ok=1 response_ok=1/, 'rawkey P sort')
check(viewField(rr.step, 'sort_key') === 'cpu_pct' && viewField(rr.step, 'sort_dir') === 'desc', 'rawkey P cpu desc')
rr = stepEnv(rk, 'command=rawkey 25 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 42 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 31 down', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 31 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 25 down', rr.idx + 1, 'rawkey s p')
has(rr.step, /host_processes action=sort source=key ok=1 response_ok=1/, 'rawkey s p chord sort')
check(viewField(rr.step, 'sort_key') === 'cpu_pct' && viewField(rr.step, 'sort_dir') === 'asc', 'rawkey s p toggle asc')
rr = stepEnv(rk, 'command=rawkey 25 up', rr.idx + 1)
rr = stepEnv(rk, 'command=rawkey 46 down', rr.idx + 1, 'rawkey c')
has(rr.step, /host_processes action=toggle-command source=key ok=1 response_ok=1/, 'rawkey c toggle')
check(/command_mode=comm /.test(viewLog(rr.step)), 'rawkey c comm')

// ---- nonproc: new top keys are surface-scoped (no process op/action) ----
const np = readSteps('nonproc')
check(!np.lines.some(l => /host_processes action=|host_processes_layout action=/.test(l)),
  'editable surface leaked top key action')
check(!np.lines.some(l => /window_request .*op=processes/.test(l)),
  'editable surface sent processes op')
check(Fs.readFileSync(Path.join(work, 'note.txt'), 'utf8') === 'note\n',
  'nonproc note.txt file mutated')

// ---- security/no-leak across new logs/PPMs ----
const sentinels = [ 'TRICH_SECRET_SHOULD_NOT_BE_READ', 'ENV-DECOY',
  'cmdline-decoy', '--password=TRICH', 'proc-1000' ]
const token = process.env.TF_TOKEN_VALUE
const hostToken = process.env.TF_HOSTTOKEN_VALUE
const files = [ 'main.out', 'main.err', 'clicks.out', 'clicks.err',
  'scroll.out', 'scroll.err', 'rawkey.out', 'rawkey.err',
  'nonproc.out', 'nonproc.err', 'svc.out', 'svc.err' ]
for (const name of files) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  for (const s of sentinels) check(!t.includes(s), s + ' leaked into ' + name)
  check(!t.includes(token), 'service token leaked into ' + name)
  check(!t.includes(hostToken), 'host token leaked into ' + name)
}
for (const sub of [ 'main', 'clicks', 'scroll', 'rawkey', 'nonproc' ]) {
  const sd = Path.join(dir, 'steps', sub)
  if (!Fs.existsSync(sd)) continue
  for (const f of Fs.readdirSync(sd).filter(x => x.endsWith('.ppm'))) {
    const t = Fs.readFileSync(Path.join(sd, f)).toString('latin1')
    for (const s of sentinels) check(!t.includes(s), s + ' leaked into PPM ' + sub + '/' + f)
  }
}
console.log('  top follow-up M/P sort, 1/m toggles, dynamic table-viewport scrollbar/click/PPM PASS')
NODE

echo "test: PASS top follow-up keys/toggles/table-viewport scrollbar under Weston"
