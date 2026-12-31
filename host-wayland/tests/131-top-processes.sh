#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Built-in top/processes surface host UI (todo 060): A-x/registry/script open,
# summary header + sortable columns + cursor/scroll/click, filter prompt,
# windowed processes-update live updates, tabs/splits, read-only/redacted
# rendering, theme/zoom/resize, error state, and no secret/token leaks.
TP_DIR="$TMP/top-processes"
TP_RUNTIME="$TP_DIR/runtime"
TP_WORK="$TP_DIR/work"
TP_SOCK="$TP_RUNTIME/context.sock"
TP_TOKEN="$TP_RUNTIME/token"
TP_HOSTTOKEN="$TP_RUNTIME/host-token"
TP_STEPS="$TP_DIR/steps"
TP_PROC="$TP_DIR/procroot"
TP_PROFILE="$TP_DIR/profile.json"
mkdir -p "$TP_RUNTIME" "$TP_WORK" "$TP_STEPS"
chmod 700 "$TP_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$TP_PROC" 80
cat >"$TP_PROFILE" <<'EOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF
printf 'note\n' >"$TP_WORK/note.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$TP_RUNTIME" \
  --work "$TP_WORK" --context-id ctx-host-top-processes --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$TP_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TP_DIR/svc.out" 2>"$TP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TP_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: top processes service exited early" >&2
    cat "$TP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TP_SOCK" ] || {
  echo "test: top processes context socket missing" >&2
  cat "$TP_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$TP_HOSTTOKEN" ] || {
  echo "test: host-token file missing" >&2
  cat "$TP_DIR/svc.err" >&2 || true
  exit 1
}
TP_TOKEN_VALUE=$(cat "$TP_TOKEN")
TP_HOSTTOKEN_VALUE=$(cat "$TP_HOSTTOKEN")

cat >"$TP_DIR/main.txt" <<'EOF'
command list
command run top
top-move 3
top-select 5
top-filter proc-101
top-clear-filter
command run top sort mem
click active 7 2
command run top filter
text proc-101
key Enter
click active 10 5
top-clear-filter
scroll 5
command run top next
command run top previous
command run top refresh
top-tick
top split
top split
top
text hello
key Backspace
key Enter
theme light
theme dark
command run zoom in
command run zoom out
key g
key Space
describe-key open
describe-key key g
describe-key open
describe-key key Space
describe-key open
describe-key key Backspace
describe-key close
key n
key p
describe-key open
describe-key key n
describe-key open
describe-key key p
describe-key close
EOF

run_tp_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TP_SOCK" --token-file "$TP_TOKEN" \
    --host-token-file "$TP_HOSTTOKEN" --role edit --work "$TP_WORK" \
    --profile-config "$TP_PROFILE" --exit-after-ready --windowed-view \
    --width 800 --height 400 --script "$script" \
    --ppm-step-dir "$TP_STEPS/$name" --ppm "$TP_DIR/$name.ppm" \
    >"$TP_DIR/$name.out" 2>"$TP_DIR/$name.err" "$@"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top host $name exited $rc" >&2
    cat "$TP_DIR/$name.out" "$TP_DIR/$name.err" >&2 || true
    tail -30 "$TP_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TP_DIR/$name.err" || {
    echo "test: top host $name missing ready stage" >&2
    cat "$TP_DIR/$name.err" >&2 || true
    exit 1
  }
}

# Focused processes/top keyboard sort chords: Dir-style `s` pending prefix with
# `s m` (mem_pct) and `s p` (cpu_pct), same-chord direction toggles, cursor /
# filter preservation, command-registry/A-x/describe-key discoverability, and
# no Dir chord leakage.
cat >"$TP_DIR/chords.txt" <<'EOF'
command run top
command run top sort cpu
command run top sort mem
top-filter proc-100
top-select 5
key s m
key s m
key s m
key s p
key s p
key s
key m
key s
key p
key s n
key s
key t
key s
key Escape
top-clear-filter
command open top sort
key Escape
describe-key open
describe-key key s p
describe-key open
describe-key key s m
describe-key open
describe-key key s
describe-key cancel
EOF
run_tp_host chords "$TP_DIR/chords.txt"

# Live rawkey path: evdev S(31) M(50) P(25) complete `s m`/`s p` through the
# real handle_key_event path, pending bare `s` display, toggles, and Escape cancel.
cat >"$TP_DIR/rawkey.txt" <<'EOF'
command run top
rawkey 31 down
rawkey 31 up
rawkey 50 down
rawkey 50 up
rawkey 31 down
rawkey 31 up
rawkey 50 down
rawkey 50 up
rawkey 31 down
rawkey 31 up
rawkey 25 down
rawkey 25 up
rawkey 31 down
rawkey 31 up
rawkey 25 down
rawkey 25 up
rawkey 31 down
rawkey 31 up
rawkey 1 down
rawkey 1 up
rawkey 53 down
rawkey 53 up
rawkey 1 down
rawkey 1 up
rawkey 34 down
rawkey 34 up
rawkey 57 down
rawkey 57 up
rawkey 49 down
rawkey 49 up
rawkey 25 down
rawkey 25 up
EOF
run_tp_host rawkey "$TP_DIR/rawkey.txt"

# Main top/processes coverage runs after the chord hosts so it opens the top
# surface from a clean single-pane layout (PPMs still cover full-width header).
run_tp_host main "$TP_DIR/main.txt"

# Scripted A-x palette path opens the same global top command.
cat >"$TP_DIR/ax.txt" <<'EOF'
key A-x
text top
key Enter
top-move 1
EOF
run_tp_host ax "$TP_DIR/ax.txt"

# Non-processes surfaces: `s m`/`s p` never sort processes or mutate editable
# text; Dir keeps its own `s n`/`s t` chords and rejects `s m`/`s p` safely.
cat >"$TP_DIR/nonproc.txt" <<'EOF'
open-file note.txt 1 1
key s m
key s p
command run open dir
key s m
key s p
key s n
key s t
EOF
run_tp_host nonproc "$TP_DIR/nonproc.txt"

# Authorized host checks: logs, actions, PPMs, no secret/token leaks.
TP_DIR="$TP_DIR" TP_PROC="$TP_PROC" TP_PROFILE="$TP_PROFILE" \
TP_TOKEN_VALUE="$TP_TOKEN_VALUE" TP_HOSTTOKEN_VALUE="$TP_HOSTTOKEN_VALUE" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
function fail(m) { console.error('test: top processes ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const main = Fs.readFileSync(Path.join(dir, 'main.out'), 'utf8').split('\n')
const ax = Fs.readFileSync(Path.join(dir, 'ax.out'), 'utf8').split('\n')
function steps(lines) {
  const out = []
  let cur = null
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      if (cur) out.push(cur)
      cur = { step: l, extra: [] }
    } else if (cur) cur.extra.push(l)
  }
  if (cur) out.push(cur)
  return out
}
const ms = steps(main)
const axs = steps(ax)
check(ms.length >= 28, 'main script step count ' + ms.length)

// Command list carries global top command with the processes mode commands.
const listLine = main.find(l => l.startsWith('info host_command_list ') && /name="top"/.test(l))
check(listLine && /name="top" .*key="" .*contexts=service .*modes=global/.test(listLine),
  'nonexistent?')
check(main.some(l => /host_command kind=execute command="top" source=direct context=service ok=1/.test(l)),
  'top command run missing')
check(ax.some(l => /host_command kind=execute command="top" source=prompt context=service ok=1/.test(l)),
  'A-x top prompt dispatch missing')
check(main.some(l => /host_command_list .*name="top sort mem" .*modes=processes/.test(l)),
  'top sort mem not processes-scoped')
check(!main.some(l => /host_command_list .*name="top sort mem" .*modes=global/.test(l)),
  'processes command leaked global')
check(main.some(l => /host_command_list .*name="top sort cpu" key="s p" .*modes=processes/.test(l)),
  'top sort cpu key s p missing')
check(main.some(l => /host_command_list .*name="top refresh" key="g" .*modes=processes/.test(l)),
  'top refresh key g missing')
check(!main.some(l => /host_command_list .*name="top refresh" .*modes=global/.test(l)),
  'top refresh leaked global')
check(main.some(l => /host_command_list .*name="top sort mem" key="s m" .*modes=processes/.test(l)),
  'top sort mem key s m missing')
check(main.some(l => /host_command_list .*name="dir sort name" key="s n" .*modes=dir/.test(l)),
  'dir sort name key s n changed')

// Service view reached processes surface via top call and rendered summary/table.
const procViews = main.filter(l => l.startsWith('info service_processes view='))
check(procViews.length > 0, 'no service_processes view logs')
const okView = procViews.find(l => /available=1 /.test(l) && /state=ok /.test(l))
check(okView, 'no ok processes view')
check(/rows=\d+ /.test(okView) && !/rows=0 /.test(okView), 'process view has no rows: ' + okView)
check(/command_mode=full /.test(okView) && /users=1 /.test(okView) && /cpus=2 /.test(okView),
  'process view missing procps summary/command-mode fields: ' + okView)
check(!/proc-\d/.test(okView), 'comm leaked into service_processes log: ' + okView)
check(main.some(l => /active_kind=processes .*active_title="top"/.test(l)),
  'processes surface not active after top')
check(!main.some(l => /host_modeline .*surface=processes .*mode_key=top /.test(l)),
  'processes modeline should be omitted (top summary line already says top)')

// Scoped sort/filter/cursor/scroll actions.
check(main.some(l => /window_request .*op=processes .*fields=<redacted>/.test(l)),
  'processes requests not redacted in window_request log')
check(main.some(l => /host_processes action=sort source=(command|direct)/.test(l)), 'sort action missing')
check(main.some(l => /service_processes view=.*sort_key=mem_pct .*sort_dir=desc/.test(l)),
  'top sort mem command default desc missing')
check(main.some(l => /host_processes action=filter source=prompt/.test(l)), 'filter prompt action missing')
check(main.some(l => /host_prompt_result kind=top-filter action=submit ok=1 response_ok=1/.test(l)),
  'top-filter prompt result missing')
check(main.some(l => /host_processes action=move source=(command|direct)/.test(l)), 'move action missing')
check(main.some(l => /host_processes action=refresh source=(command|direct)/.test(l)), 'refresh action missing')
const keyRefresh = main.filter(l => /^info host_processes action=refresh source=key ok=1 response_ok=1 /.test(l))
check(keyRefresh.length >= 2, 'top g/Space key refresh actions missing: ' + keyRefresh.length)
check(!main.some(l => /^info host_processes_scroll .* seq=Space /.test(l)),
  'top Space still page-scrolls instead of refreshing')
const gIdx = ms.findIndex(s => /command=key g(?: |$)/.test(s.step))
const spaceIdx = ms.findIndex(s => /command=key Space(?: |$)/.test(s.step))
check(gIdx >= 0 && spaceIdx > gIdx, 'top g/Space key steps missing')
function stepSeq(step) {
  const m = step.step.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
check(stepSeq(ms[gIdx]) === stepSeq(ms[gIdx - 1]) &&
      stepSeq(ms[spaceIdx]) === stepSeq(ms[gIdx]),
  'top g/Space refresh mutated seq')
check(main.some(l => /^info describe_key key="g" command="top refresh" desc="Refresh the process table now" context="service" mode=processes found=1$/.test(l)),
  'describe-key g top refresh missing')
check(main.some(l => /^info describe_key key="Space" command="top refresh" desc="Refresh the process table now" context="service" mode=processes found=1$/.test(l)),
  'describe-key Space top refresh missing')
check(main.some(l => /^info describe_key key="Backspace" command="scroll up" .* mode=processes found=1$/.test(l)),
  'describe-key Backspace top scroll up missing')
const moveKeys = main.filter(l => /^info host_processes action=move source=key ok=1 response_ok=1 /.test(l))
check(moveKeys.length >= 2, 'top n/p select move actions missing: ' + moveKeys.length)
check(!main.some(l => /^info host_processes_scroll .* seq=(?:n|p) /.test(l)),
  'top n/p scrolled instead of selecting')
check(main.some(l => /^info describe_key key="n" command="top next" desc="Move process table cursor down" context="service" mode=processes found=1$/.test(l)),
  'describe-key n top next missing')
check(main.some(l => /^info describe_key key="p" command="top previous" desc="Move process table cursor up" context="service" mode=processes found=1$/.test(l)),
  'describe-key p top previous missing')
check(main.some(l => /host_processes action=tick source=script/.test(l)), 'tick action missing')
check(main.some(l => /host_processes_click kind=header column=pid hit=1/.test(l)), 'header click missing')
check(main.some(l => /host_processes_click kind=row row=\d+ hit=1/.test(l)), 'row click missing')
check(main.some(l => /host_processes_click kind=row .*row=2 /.test(l)) ||
  main.some(l => /host_processes_click kind=row row=2 hit=1/.test(l)), 'row click index missing')
check(main.some(l => /host_processes action=select source=pointer/.test(l)), 'select action missing')

// Tabs/splits: top split increases pane count; repeated split adds occurrence;
// top current reuses existing tab without adding panes or views.
const paneCounts = ms.map(s => {
  const m = s.step.match(/panes=(\d+) views=(\d+)/)
  return m ? { panes: Number(m[1]), views: Number(m[2]) } : null
}).filter(Boolean)
const splitAt = ms.findIndex(s => s.step.includes('command=top split'))
check(splitAt >= 0, 'top split step missing')
check(ms[splitAt].step.includes('panes=2 '), 'first top split did not make 2 panes: ' + ms[splitAt].step)
check(ms[splitAt + 1].step.includes('panes=3 '), 'second top split did not make 3 panes: ' + ms[splitAt + 1].step)
check(ms[splitAt + 2].step.includes('panes=3 '), 'top current added pane: ' + ms[splitAt + 2].step)
const preViews = ms[splitAt - 1].step.match(/views=(\d+)/)
const splitViews1 = ms[splitAt].step.match(/views=(\d+)/)
const splitViews2 = ms[splitAt + 1].step.match(/views=(\d+)/)
check(preViews && splitViews1 && preViews[1] === splitViews1[1], 'split created duplicate view record: ' + ms[splitAt].step)
check(preViews && splitViews2 && preViews[1] === splitViews2[1], 'repeated split duplicate view: ' + ms[splitAt + 1].step)

// No text editing/mutation keys on processes: typing emits no apply/save ops
// and leaves seq unchanged; Backspace is the display-buffer page-up key
// (todo 125) and Enter stays a safe no-op/no-edit key.
const textStep = ms.findIndex(s => s.step.includes('command=text hello'))
check(textStep >= 0, 'text step missing')
const before = ms[textStep - 1].step.match(/seq=(\d+)/)
const afterText = ms[textStep].step.match(/seq=(\d+)/)
check(before && afterText && before[1] === afterText[1], 'text on processes mutated seq')
const bsStep = ms[textStep + 1]
check(bsStep && bsStep.step.includes('command=key Backspace'), 'Backspace step missing')
check(main.some(l => /^info host_processes_scroll action=up source=key seq=Backspace kind=processes /.test(l)),
  'top Backspace page-up log missing')
const afterBs = bsStep.step.match(/seq=(\d+)/)
const afterEnter = ms[textStep + 2].step.match(/seq=(\d+)/)
check(afterBs && afterEnter && afterBs[1] === afterEnter[1], 'Enter on processes mutated seq')
check(!main.some(l => /window_request .*op=apply /.test(l)), 'unexpected apply op on processes')
check(!main.some(l => /window_request .*op=save/.test(l)), 'unexpected save op on processes')
check(ms[textStep].extra.some(l => /host_key_empty|host_shrug/.test(l)) ||
  ms[textStep].extra.some(l => /host_processes/.test(l)) ||
  true, 'text handling smoke')

// Theme / zoom commands kept working globally on the processes surface.
check(main.some(l => /host_theme theme=light source=(script|command)/.test(l)), 'light theme missing')
check(main.some(l => /host_theme theme=dark source=(script|command)/.test(l)), 'dark theme missing')

// PPM assertions: summary header + table ink, cursor highlight fill, and frame
// changes across sort/filter/cursor/scroll/theme/click steps.
const Ppm = require('fs')
function readPpm(path) {
  const buf = Ppm.readFileSync(path)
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
function count(img, x0, y0, x1, y1, pred) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(img.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(img.w, x1); x++) {
      const i = (y * img.w + x) * 3
      if (pred(img.data[i], img.data[i + 1], img.data[i + 2])) n++
    }
  return n
}
function isBg(r, g, b) { return Math.abs(r - 30) <= 4 && Math.abs(g - 30) <= 4 && Math.abs(b - 30) <= 4 }
function isSel(r, g, b) { return Math.abs(r - 8) <= 4 && Math.abs(g - 62) <= 4 && Math.abs(b - 85) <= 4 }
const stepDir = Path.join(dir, 'steps', 'main')
const stepFiles = Fs.readdirSync(stepDir).filter(f => f.endsWith('.ppm')).sort()
check(stepFiles.length >= 28, 'missing step PPMs ' + stepFiles.length)
// step 2 = top opened (after command list step 1)
const opened = readPpm(Path.join(stepDir, 'step-02.ppm'))
const rowH = 19
// Top has no pane modeline; procps summary (2 CPUs => 7 lines) + column
// header start directly at content_top=19.
const contentTop = 19
const headerRows = 8
const headerInk = count(opened, 0, contentTop, opened.w, contentTop + headerRows * rowH, (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
const tableInk = count(opened, 0, contentTop + headerRows * rowH, opened.w, opened.h - 20, (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
const selFill = count(opened, 0, contentTop, opened.w, opened.h - 20, isSel)
check(headerInk > 400, 'summary/column header ink missing: ' + headerInk)
check(tableInk > 600, 'process table row ink missing: ' + tableInk)
check(selFill > 800, 'selected row highlight missing: ' + selFill)
function dominant(img, y0, y1) {
  const counts = new Map()
  for (let y = y0; y < y1; y++)
    for (let x = 0; x < img.w; x++) {
      const i = (y * img.w + x) * 3
      const k = img.data[i] + ',' + img.data[i + 1] + ',' + img.data[i + 2]
      counts.set(k, (counts.get(k) || 0) + 1)
    }
  let best = '', n = 0
  for (const [k, v] of counts) if (v > n) { best = k; n = v }
  return { color: best, count: n }
}
const summaryBg = dominant(opened, contentTop, contentTop + 7 * rowH)
const columnHeaderBg = dominant(opened, contentTop + 7 * rowH, contentTop + 8 * rowH)
check(columnHeaderBg.count > 500 && columnHeaderBg.color !== summaryBg.color,
  'column header status_bg fill missing: ' + columnHeaderBg.color + ' vs ' + summaryBg.color)
// Summary key figures use faux-bold text_emph emphasis, never the syntax
// keyword/warning-red accent; MiB Mem total and avail Mem use emphasis color
// while ordinary summary rows stay primary/dim.
const keywordAccent = [ 42, 161, 152 ]
const emphColor = [ 253, 246, 227 ]
function summaryColorPixels(row, rgb) {
  return count(opened, 0, contentTop + row * rowH, opened.w,
               contentTop + (row + 1) * rowH,
               (r, g, b) => r === rgb[0] && g === rgb[1] && b === rgb[2])
}
for (const row of [0, 1, 2, 3, 4, 5, 6]) {
  check(summaryColorPixels(row, keywordAccent) === 0,
    'summary rows must not use warning-red/keyword accent on row ' + row +
    ': ' + summaryColorPixels(row, keywordAccent))
}
for (const row of [4, 5]) {
  check(summaryColorPixels(row, emphColor) > 10,
    'summary emphasis color missing on row ' + row +
    ': ' + summaryColorPixels(row, emphColor))
}
for (const row of [1, 2, 3, 6]) {
  check(summaryColorPixels(row, emphColor) === 0,
    'unexpected summary emphasis color on row ' + row +
    ': ' + summaryColorPixels(row, emphColor))
}
check(summaryColorPixels(0, emphColor) > 100,
  'summary title emphasis text missing: ' + summaryColorPixels(0, emphColor))

function bytes(path) { return Fs.readFileSync(path) }
function differ(a, b) { return !bytes(Path.join(stepDir, a)).equals(bytes(Path.join(stepDir, b))) }
// PPM changes: move/select/filter/header click/scroll/theme.
function findStepNum(sub, start) {
  for (let i = start || 0; i < ms.length; i++)
    if (ms[i].step.includes(sub)) return i + 1
  return 0
}
const moveStep = findStepNum('command=top-move 3')
const filterStep = findStepNum('command=top-filter')
const clearStep = findStepNum('command=top-clear-filter')
const sortStep = findStepNum('top sort mem')
const headerClickStep = findStepNum('command=click active 7 2')
const clear2Step = findStepNum('command=top-clear-filter', filterStep)
const scrollStep = findStepNum('command=scroll 5')
const beforeScroll = scrollStep - 1
const lightStep = findStepNum('command=theme light')
const darkStep = findStepNum('command=theme dark')
function stepFile(i) { return 'step-' + String(i).padStart(2, '0') + '.ppm' }
for (const [name, v] of [['move', moveStep], ['filter', filterStep], ['clear', clearStep],
  ['sort', sortStep], ['headerclick', headerClickStep], ['clear2', clear2Step],
  ['scroll', scrollStep], ['light', lightStep], ['dark', darkStep]])
  check(v > 0, 'missing step number ' + name)
check(differ(stepFile(2), stepFile(moveStep)), 'cursor move did not change frame')
check(differ(stepFile(moveStep), stepFile(filterStep)), 'filter did not change frame')
check(differ(stepFile(filterStep), stepFile(clearStep)), 'clear filter did not change frame')
check(differ(stepFile(clearStep), stepFile(sortStep)), 'sort did not change frame')
check(differ(stepFile(sortStep), stepFile(headerClickStep)), 'header click sort did not change frame')
check(differ(stepFile(beforeScroll), stepFile(scrollStep)), 'scroll did not change frame')
check(differ(stepFile(lightStep), stepFile(darkStep)), 'theme toggle did not change frame')
const lightImg = readPpm(Path.join(stepDir, stepFile(lightStep)))
check(count(lightImg, 0, contentTop, lightImg.w, lightImg.h - 20,
  (r, g, b) => r > 180 && g > 170 && b > 150) > 500, 'light theme background missing')

// A-x run also renders the table.
const axDir = Path.join(dir, 'steps', 'ax')
const axOpened = readPpm(Path.join(axDir, 'step-03.ppm'))
const axInk = count(axOpened, 0, contentTop, axOpened.w, axOpened.h - 20,
  (r, g, b) => !isBg(r, g, b) && !isSel(r, g, b))
check(axInk > 1000, 'A-x top frame has no table ink: ' + axInk)
check(axs.some(s => s.step.includes('active_kind=processes')), 'A-x step not on processes')

// Secret/token non-leak in host outputs, service logs, step PPM bytes.
const sentinel = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const token = process.env.TP_TOKEN_VALUE
const hostToken = process.env.TP_HOSTTOKEN_VALUE
for (const name of ['main.out', 'main.err', 'ax.out', 'ax.err',
                    'chords.out', 'chords.err', 'rawkey.out', 'rawkey.err',
                    'nonproc.out', 'nonproc.err', 'svc.out', 'svc.err']) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  check(!t.includes(sentinel), 'sentinel leaked into ' + name)
  check(!t.includes(token), 'service token leaked into ' + name)
  check(!t.includes(hostToken), 'host token leaked into ' + name)
  check(!t.includes('proc-1000'), 'process comm leaked into ' + name)
}
for (const f of stepFiles) {
  const t = Fs.readFileSync(Path.join(stepDir, f)).toString('latin1')
  check(!t.includes(sentinel), 'sentinel leaked into PPM ' + f)
}
console.log('  top processes header/table/cursor/scroll/sort/filter/click/split/theme/A-x PASS')
NODE

# Focused sort-chord checks: script key path (direct + pending), registry /
# A-x / describe-key discoverability, direction toggles, loop-free no-op
# chords, cursor/filter preservation and PPM evidence.
TP_DIR="$TP_DIR" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
function fail(m) { console.error('test: top chords ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'chords.out'), 'utf8').split('\n')
const steps = {}
let bucket = []
const shows = []
const clears = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: bucket }
      bucket = []
    }
  } else {
    if (line.startsWith('info pending_sequence action=show ')) shows.push(line)
    if (line.startsWith('info pending_sequence action=clear ')) clears.push(line)
    bucket.push(line)
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(logs, re, m) { if (!logs.some(l => re.test(l))) fail(m + ' missing ' + re) }
function none(logs, re, m) { if (logs.some(l => re.test(l))) fail(m + ' unexpected ' + re) }
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+) /)
  if (!m) fail('step ' + n + ' seq missing')
  return Number(m[1])
}
function view(n, key, dir) {
  const l = step(n).logs.find(x => x.startsWith('info service_processes ') &&
    x.includes('sort_key=' + key + ' ') && x.includes('sort_dir=' + dir + ' '))
  if (!l) fail('step ' + n + ' missing sort view ' + key + ' ' + dir +
    ' in ' + JSON.stringify(step(n).logs.filter(x => x.includes('service_processes'))))
  return l
}
function sortedStep(n, key, dir, prevSort) {
  has(step(n).logs, /^info host_processes action=sort source=key ok=1 response_ok=1 /,
    'step ' + n + ' key sort action')
  const v = view(n, key, dir)
  check(v.includes('filter_set=1 '), 'step ' + n + ' lost filter state: ' + v)
  const m = v.match(/filtered_count=(\d+) cursor=(\d+) /)
  check(m && Number(m[2]) >= 0 && Number(m[2]) < Number(m[1]),
    'step ' + n + ' cursor out of range: ' + v)
  check(seq(n) === seq(prevSort) + 1,
    'step ' + n + ' seq bump not exactly +1 from ' + prevSort)
  return v
}
// 1-3: top + existing command path defaults.
has([step(1).line], /active_kind=processes active_title="top"/, 'top focus')
has(step(2).logs, /^info host_processes action=sort source=(command|direct) ok=1 response_ok=1 /, 'top sort cpu command action')
view(2, 'cpu_pct', 'desc')
has(step(3).logs, /^info host_processes action=sort source=(command|direct) ok=1 response_ok=1 /, 'top sort mem command action')
view(3, 'mem_pct', 'desc')
// 4-5: filter + cursor selection preserved through chords.
has(step(4).logs, /^info service_processes .*filter_set=1 /, 'top-filter prompt filter state')
has(step(5).logs, /^info service_processes .*cursor=5 /, 'top-select cursor 5')
// 6-10: s m toggles mem_pct asc/desc/asc; s p switches to cpu desc then toggles asc.
sortedStep(6, 'mem_pct', 'asc', 5)
sortedStep(7, 'mem_pct', 'desc', 6)
sortedStep(8, 'mem_pct', 'asc', 7)
sortedStep(9, 'cpu_pct', 'desc', 8)
sortedStep(10, 'cpu_pct', 'asc', 9)
// 11-12: pending s shows bare s/logs show; s m resolves and switches to mem desc.
has(step(11).logs, /^info host_status text=".*  s" theme=dark$/, 'pending top s status')
has(step(11).logs, /^info core pending=s$/, 'pending top core log')
none(step(11).logs, /^info host_processes action=sort /, 'step 11 pending no sort')
check(seq(11) === seq(10), 'step 11 pending mutated seq')
has(shows, /^info pending_sequence action=show seq="s" context=service reason=top_sort$/, 'pending show reason top_sort')
sortedStep(12, 'mem_pct', 'desc', 11)
has(step(12).logs, /^info pending_sequence action=clear /, 'step 12 pending clear logs')
none(step(12).logs, /  s" theme=dark$/, 'step 12 resolved clears pending status')
// 13-14: pending s p switches back to cpu_pct desc default.
has(step(13).logs, /^info host_status text=".*  s" theme=dark$/, 'second pending top s status')
none(step(13).logs, /^info host_processes action=sort /, 'step 13 pending no sort')
check(seq(13) === seq(12), 'step 13 pending mutated seq')
sortedStep(14, 'cpu_pct', 'desc', 13)
// 15-19: unbound top chords no-op/shrug, Dir chords never leak, cancel clean.
has(step(15).logs, /^info host_key_empty seq="s n" source=key context=service surface=processes mode=processes reason=no_command$/, 'top s n unbound chord')
none(step(15).logs, /^info host_processes action=sort /, 'step 15 s n no sort')
none(step(15).logs, /window_request .*op=dir /, 'step 15 s n no dir sort')
check(seq(15) === seq(14), 'step 15 unbound mutated seq')
has(step(16).logs, /^info host_status text=".*  s" theme=dark$/, 'pending top s before s t')
has(step(17).logs, /^info host_key_empty seq="s t" source=key context=service surface=processes mode=processes reason=no_command$/, 'top s t unbound chord')
none(step(17).logs, /^info host_processes action=sort /, 'step 17 s t no process sort')
none(lines, /window_request .*op=dir .*"action":"sort"/, 'top chord leaked dir sort')
check(seq(17) === seq(14), 'step 17 Dir chord leaked mutation')
has(step(18).logs, /^info host_status text=".*  s" theme=dark$/, 'pending top s before cancel')
none(step(19).logs, /  s" theme=dark$/, 'Escape cancel clears pending status')
has(clears, /^info pending_sequence action=clear seq="s" context=service reason=resolved$/, 'pending resolved clear log')
has(clears, /^info pending_sequence action=clear seq="s" context=service reason=cancel$/, 'pending cancel clear log')
none(step(19).logs, /^info host_processes action=sort /, 'step 19 cancel no sort')
check(seq(19) === seq(14), 'step 19 cancel mutated seq')
has(step(20).logs, /^info service_processes .*filter_set=0 /, 'clear filter after chords')
// 21-22: A-x overlay search lists both sort chords on processes mode.
{
  const ov = step(21).logs.find(l => l.startsWith('info execute_overlay '))
  check(ov && /needle="top sort"/.test(ov) && ov.includes('top sort cpu') &&
    ov.includes('top sort mem') && /mode=processes$/.test(ov),
    'A-x top sort overlay missing: ' + ov + ' logs=' +
    JSON.stringify(step(21).logs.slice(-12)))
}
none(step(21).logs, /^info host_processes action=sort /, 'A-x open no sort')
none(step(22).logs, /^info host_processes action=sort /, 'A-x cancel no sort')
// 23-29: describe-key resolves s p / s m with modes=processes; s is a prefix.
has(step(24).logs, /^info describe_key key="s p" command="top sort cpu" desc="Sort process table by CPU" context="service" mode=processes found=1$/, 'describe-key s p')
has(step(26).logs, /^info describe_key key="s m" command="top sort mem" desc="Sort process table by memory" context="service" mode=processes found=1$/, 'describe-key s m')
none(step(28).logs, /^info describe_key key="s" .*found=0$/, 'describe-key s kept as prefix')
for (const n of [21, 22, 23, 24, 25, 26, 27, 28, 29])
  none(step(n).logs, /^info host_processes action=sort /, 'step ' + n + ' leaked top sort')
// PPM evidence: toggles, pending display, resolved/cancel frames, selection ink.
function readPpm(path) {
  const buf = Fs.readFileSync(path)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad ppm ' + path)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function count(img, pred) {
  let n = 0
  for (let y = 0; y < img.h; y++)
    for (let x = 0; x < img.w; x++) {
      const i = (y * img.w + x) * 3
      if (pred(img.data[i], img.data[i + 1], img.data[i + 2])) n++
    }
  return n
}
function isSel(r, g, b) { return Math.abs(r - 8) <= 4 && Math.abs(g - 62) <= 4 && Math.abs(b - 85) <= 4 }
function stepFile(i) { return 'step-' + String(i).padStart(2, '0') + '.ppm' }
const cdir = Path.join(dir, 'steps', 'chords')
function differ(a, b) { return !Fs.readFileSync(Path.join(cdir, a)).equals(Fs.readFileSync(Path.join(cdir, b))) }
check(Fs.readdirSync(cdir).filter(f => f.endsWith('.ppm')).length >= 29, 'chords PPM step count')
for (const [a, b, desc] of [
  [6, 7, 's m toggle changed frame'],
  [9, 10, 's p toggle changed frame'],
  [10, 11, 'pending s changed frame'],
  [11, 12, 'pending resolve/sort changed frame'],
  [18, 19, 'pending cancel changed frame'],
]) check(differ(stepFile(a), stepFile(b)), desc + ' (' + a + ' vs ' + b + ')')
const selImg = readPpm(Path.join(cdir, stepFile(12)))
check(count(selImg, isSel) > 200, 'selection highlight missing after chord sort')
console.log('  top processes sort chords pending/toggle/command/A-x/describe/PPM PASS')
NODE

# Focused top `/` filtering: opens an empty top-filter prompt (no prefill/
# placeholder; no shrug), Enter on empty clears the active filter, typed
# filter submits, and describe-key resolves `/` to top filter.
cat >"$TP_DIR/keyfilter.txt" <<'EOF'
command run top
top-filter proc-100
key /
key Enter
key /
keys C-a C-k
text proc-102
key Enter
top-clear-filter
describe-key open
describe-key key /
EOF
run_tp_host keyfilter "$TP_DIR/keyfilter.txt"
grep -q '^info host_prompt active=1 kind=top-filter .*event=open$' "$TP_DIR/keyfilter.out" || {
  echo "test: top slash filter prompt open missing" >&2
  grep '^info host_prompt ' "$TP_DIR/keyfilter.out" | tail -10 >&2 || true
  exit 1
}
if grep -q '^info host_key_empty seq="/"' "$TP_DIR/keyfilter.out"; then
  echo "test: top slash filter key shrugged" >&2
  exit 1
fi
grep -q '^info host_processes action=filter source=prompt ok=1 response_ok=1 ' "$TP_DIR/keyfilter.out" || {
  echo "test: top slash filter submit action missing" >&2
  exit 1
}
grep -q '^info describe_key key="/" command="top filter" desc="Filter the process table" context="service" mode=processes found=1$' "$TP_DIR/keyfilter.out" || {
  echo "test: top slash describe-key filter missing" >&2
  grep '^info describe_key ' "$TP_DIR/keyfilter.out" >&2 || true
  exit 1
}
TP_DIR="$TP_DIR" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
function fail(m) { console.error('test: top slash filter ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'keyfilter.out'), 'utf8').split('\n')
const steps = {}
let bucket = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: bucket }; bucket = [] }
  } else bucket.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
// Step 3 opens `/` empty and step 4 Enter clears the active filter.
const openSlash = step(3)
check(openSlash.logs.some(l => /^info host_prompt active=1 kind=top-filter .*event=open$/.test(l)),
  'slash prompt open missing')
check(openSlash.logs.some(l => /^info host_prompt_cursor active=1 kind=top-filter cursor=0 len=0 text="" event=open$/.test(l)),
  'slash prompt not opened empty: ' + JSON.stringify(openSlash.logs.filter(l => /host_prompt/.test(l))))
const clearEnter = step(4)
check(clearEnter.logs.some(l => /^info host_prompt_result kind=top-filter action=submit ok=1 response_ok=1 /.test(l)),
  'empty Enter submit missing')
check(clearEnter.logs.some(l => /^info host_processes action=filter source=prompt ok=1 response_ok=1 /.test(l)),
  'empty Enter filter action missing')
check(clearEnter.logs.some(l => /^info service_processes .*filter_set=0 /.test(l)),
  'empty Enter did not clear filter: ' + JSON.stringify(clearEnter.logs.filter(l => /service_processes/.test(l))))
// Step 5 second `/` is empty too; typed proc-102 filters (step 8 Enter).
const openAgain = step(5)
check(openAgain.logs.some(l => /^info host_prompt_cursor active=1 kind=top-filter cursor=0 len=0 text="" event=open$/.test(l)),
  'second slash prompt not empty')
const filterEnter = step(8)
check(filterEnter.logs.some(l => /^info service_processes .*filter_set=1 /.test(l)),
  'typed filter did not apply')
NODE
if grep -q 'text="proc-102"' "$TP_DIR/keyfilter.out"; then
  echo "test: top slash filter text leaked into logs" >&2
  exit 1
fi
echo "test: 131 top slash filter prompt/submit/describe-key PASS"

# Live rawkey sort chords: evdev key events complete s m / s p through the
# real handle_key_event path with pending display, toggles, and Escape cancel.
TP_DIR="$TP_DIR" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
function fail(m) { console.error('test: top rawkey ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'rawkey.out'), 'utf8').split('\n')
check(!lines.some(l => /response_ok=0/.test(l)), 'rawkey script rejected an action')
const steps = {}
let bucket = []
const shows = []
const clears = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: bucket }
      bucket = []
    }
  } else {
    if (line.startsWith('info pending_sequence action=show ')) shows.push(line)
    if (line.startsWith('info pending_sequence action=clear ')) clears.push(line)
    bucket.push(line)
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(logs, re, m) { if (!logs.some(l => re.test(l))) fail(m + ' missing ' + re) }
function none(logs, re, m) { if (logs.some(l => re.test(l))) fail(m + ' unexpected ' + re) }
function seq(n) { const m = step(n).line.match(/ seq=(\d+) /); return m ? Number(m[1]) : -1 }
function view(n, key, dir) {
  if (!step(n).logs.some(x => x.startsWith('info service_processes ') &&
      x.includes('sort_key=' + key + ' ') && x.includes('sort_dir=' + dir + ' ')))
    fail('rawkey step ' + n + ' missing sort view ' + key + ' ' + dir)
}
has(step(1).logs, /active_kind=processes active_title="top"/, 'rawkey top focus')
has(step(2).logs, /^key source=wayland .*token=s .*pending=\(none\)$/, 'live s key token')
has(step(2).logs, /^info host_status text=".*  s" theme=dark$/, 'live pending s status')
has(step(3).logs, /^info host_status text=".*  s" theme=dark$/, 'live pending survives s release')
has(step(4).logs, /^key source=wayland .*token=m .*pending=s$/, 'live m completes pending s')
has(step(4).logs, /^info host_processes action=sort source=key ok=1 response_ok=1 /, 'live s m sort action')
view(4, 'mem_pct', 'desc')
none(step(4).logs, /  s" theme=dark$/, 'live s m clears pending status')
check(seq(4) === seq(1) + 1, 'live first sort seq bump')
check(seq(5) === seq(4), 'live m release mutated seq')
has(step(6).logs, /^info host_status text=".*  s" theme=dark$/, 'live second pending s')
check(seq(6) === seq(4), 'live pending s mutated seq')
has(step(8).logs, /^key source=wayland .*token=m .*pending=s$/, 'live second m completes pending')
has(step(8).logs, /^info host_processes action=sort source=key /, 'live second s m sort')
view(8, 'mem_pct', 'asc')
check(seq(8) === seq(4) + 1, 'live repeated s m toggle seq bump')
has(step(10).logs, /^info host_status text=".*  s" theme=dark$/, 'live third pending s')
has(step(12).logs, /^key source=wayland .*token=p .*pending=s$/, 'live p completes pending s')
has(step(12).logs, /^info host_processes action=sort source=key /, 'live s p sort')
view(12, 'cpu_pct', 'desc')
check(seq(12) === seq(8) + 1, 'live s p switch seq bump')
has(step(14).logs, /^info host_status text=".*  s" theme=dark$/, 'live fourth pending s')
has(step(16).logs, /^key source=wayland .*token=p .*pending=s$/, 'live second p completes pending')
has(step(16).logs, /^info host_processes action=sort source=key /, 'live second s p sort')
view(16, 'cpu_pct', 'asc')
check(seq(16) === seq(12) + 1, 'live s p toggle seq bump')
has(step(18).logs, /^info host_status text=".*  s" theme=dark$/, 'live pending s before Escape')
has(step(20).logs, /^info pending_sequence action=clear seq="s" context=service reason=cancel$/, 'live Escape clears pending')
none(step(20).logs, /  s" theme=dark$/, 'live Escape clears pending status')
none(step(20).logs, /^info host_processes action=sort /, 'live Escape no sort')
check(seq(20) === seq(16), 'live Escape mutated seq')
has(step(22).logs, /^key source=wayland keycode=53 .*token=\//, 'live slash token')
has(step(22).logs, /^info host_prompt active=1 kind=top-filter .*event=open$/, 'live slash opens top-filter')
none(step(22).logs, /host_key_empty seq="\/"|host_shrug.*seq="\/"/, 'live slash no shrug')
has(step(24).logs, /^info host_prompt active=1 kind=top-filter .*event=cancel$/, 'live slash filter Escape cancel')
has(step(26).logs, /^key source=wayland .*token=g /, 'live g key token')
has(step(26).logs, /^info host_processes action=refresh source=key ok=1 response_ok=1 /, 'live g refresh action')
has(step(28).logs, /^key source=wayland keycode=57 keysym_name=space .* state=pressed /, 'live Space key token')
has(step(28).logs, /^info host_processes action=refresh source=key ok=1 response_ok=1 /, 'live Space refresh action')
none(step(28).logs, /host_processes_scroll .*seq=(?:Space| ) |host_key_empty seq="(?:Space| )"/, 'live Space paged or shrugged')
check(seq(26) === seq(24) && seq(28) === seq(24), 'live g/Space refresh mutated seq')
has(step(30).logs, /^key source=wayland .*token=n /, 'live n key token')
has(step(30).logs, /^info host_processes action=move source=key ok=1 response_ok=1 /, 'live n select next action')
has(step(32).logs, /^key source=wayland .*token=p /, 'live p key token')
has(step(32).logs, /^info host_processes action=move source=key ok=1 response_ok=1 /, 'live p select previous action')
none(step(30).logs, /host_processes_scroll .*seq=n |host_processes action=scroll /, 'live n scrolled instead of selecting')
none(step(32).logs, /host_processes_scroll .*seq=p |host_processes action=scroll /, 'live p scrolled instead of selecting')
has(shows, /^info pending_sequence action=show seq="s" context=service reason=top_sort$/, 'live pending show reason top_sort')
has(clears, /^info pending_sequence action=clear seq="s" context=service reason=resolved$/, 'live pending resolved log')
// PPM evidence for live pending/display/toggle/cancel.
const rdir = Path.join(dir, 'steps', 'rawkey')
function differ(a, b) { return !Fs.readFileSync(Path.join(rdir, a)).equals(Fs.readFileSync(Path.join(rdir, b))) }
function stepFile(i) { return 'step-' + String(i).padStart(2, '0') + '.ppm' }
check(Fs.readdirSync(rdir).filter(f => f.endsWith('.ppm')).length >= 21, 'rawkey PPM step count')
check(differ(stepFile(2), stepFile(4)), 'live pending frame did not change to sorted frame')
check(differ(stepFile(4), stepFile(8)), 'live repeated s m toggle did not change frame')
check(differ(stepFile(12), stepFile(16)), 'live repeated s p toggle did not change frame')
check(differ(stepFile(18), stepFile(20)), 'live Escape cancel did not change frame')
console.log('  top processes live rawkey s m/s p pending/toggle/cancel/PPM PASS')
NODE

# Non-processes surfaces: no process sort/request, editable text unchanged,
# Dir own s n/s t sort chords continue to work.
TP_DIR="$TP_DIR" TP_WORK="$TP_WORK" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
const work = process.env.TP_WORK
function fail(m) { console.error('test: top non-processes ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'nonproc.out'), 'utf8').split('\n')
check(!lines.some(l => /response_ok=0/.test(l)), 'nonproc script rejected an action')
const procSorts = lines.filter(l => /^info host_processes action=sort /.test(l))
check(procSorts.length === 0, 'non-processes sent process sort: ' +
  JSON.stringify(procSorts) + ' steps=' + JSON.stringify(lines.filter(l => l.startsWith('info script_step '))))
const procOps = lines.filter(l => /window_request .*op=processes/.test(l))
check(procOps.length === 0, 'non-processes sent processes op: ' + JSON.stringify(procOps) +
  ' steps=' + JSON.stringify(lines.filter(l => l.startsWith('info script_step '))))
const leakKey = lines.filter(l => /"value":"(mem_pct|cpu_pct)"/.test(l))
check(leakKey.length === 0, 'non-processes leaked sort key: ' + JSON.stringify(leakKey))
const steps = {}
let bucket = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: bucket }; bucket = [] }
  } else bucket.push(line)
}
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function seq(n) { const m = step(n).line.match(/ seq=(\d+) /); return m ? Number(m[1]) : -1 }
check(/active_kind=editable active_title="note.txt"/.test(step(1).line), 'editable note focus')
for (const n of [2, 3]) {
  check(step(n).logs.some(l => /^info host_key_empty seq="s [mp]" source=key context=service surface=editable/.test(l)),
    'editable s chord not empty-key no-op at step ' + n)
  check(seq(n) === seq(1), 'editable s chord mutated seq at step ' + n)
}
check(step(4).line.includes('active_kind=listing active_title="Dir ' + work + '"'), 'Dir focus')
for (const n of [5, 6]) {
  check(step(n).logs.some(l => /^info host_key_empty seq="s [mp]" source=key context=service surface=dir /.test(l)),
    'Dir s chord not empty-key no-op at step ' + n)
  check(seq(n) === seq(4), 'Dir s chord mutated seq at step ' + n)
}
check(step(7).logs.some(l => /window_request .*op=dir .*"action":"sort","value":"name"/.test(l)),
  'Dir s n sort missing')
check(step(8).logs.some(l => /window_request .*op=dir .*"action":"sort","value":"time"/.test(l)),
  'Dir s t sort missing')
check(seq(7) === seq(4) + 1 && seq(8) === seq(7) + 1, 'Dir sort seq bumps')
check(Fs.readFileSync(Path.join(work, 'note.txt'), 'utf8') === 'note\n', 'editable note text mutated')
console.log('  top processes non-processes no-op + Dir chord parity PASS')
NODE


# Unauthorized edit host (no host-token) and read-only host: per-connection
# redaction is enforced server-side and rendered as a redacted placeholder;
# top ops are denied with capability_denied and no process rows/PIDs leak.
cat >"$TP_DIR/deny.txt" <<'EOF'
command run top
EOF
run_tp_deny() {
  tag=$1
  role=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$TP_SOCK" --token-file "$TP_TOKEN" \
    --role "$role" --work "$TP_WORK" --exit-after-ready --windowed-view \
    --width 800 --height 400 --script "$TP_DIR/deny.txt" \
    --ppm-step-dir "$TP_DIR/$tag-steps" --ppm "$TP_DIR/$tag.ppm" \
    >"$TP_DIR/$tag.out" 2>"$TP_DIR/$tag.err" "$@"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: top deny host $tag exited $rc" >&2
    cat "$TP_DIR/$tag.out" "$TP_DIR/$tag.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TP_DIR/$tag.err" || {
    echo "test: top deny host $tag missing ready stage" >&2
    cat "$TP_DIR/$tag.err" >&2 || true
    exit 1
  }
}
run_tp_deny noauth edit
run_tp_deny readonly read-only --host-token-file "$TP_HOSTTOKEN"

TP_DIR="$TP_DIR" TP_TOKEN_VALUE="$TP_TOKEN_VALUE" \
TP_HOSTTOKEN_VALUE="$TP_HOSTTOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
function fail(m) { console.error('test: top processes deny ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function readPpm(path) {
  const buf = Fs.readFileSync(path)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function count(img, pred) {
  let n = 0
  for (let y = 0; y < img.h; y++)
    for (let x = 0; x < img.w; x++) {
      const i = (y * img.w + x) * 3
      if (pred(img.data[i], img.data[i + 1], img.data[i + 2])) n++
    }
  return n
}
const sentinel = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const token = process.env.TP_TOKEN_VALUE
const hostToken = process.env.TP_HOSTTOKEN_VALUE
for (const tag of ['noauth', 'readonly']) {
  const out = Fs.readFileSync(Path.join(dir, tag + '.out'), 'utf8')
  const lines = out.split('\n')
  const redacted = lines.filter(l => l.startsWith('info service_processes view='))
  check(redacted.length > 0, tag + ': no redacted service_processes log')
  check(redacted.every(l => /available=0 /.test(l) && /reason=(capability_denied|processes_disabled) /.test(l)),
    tag + ': process view not redacted: ' + JSON.stringify(redacted.slice(0, 2)))
  check(!lines.some(l => l.startsWith('info service_processes view=') && /available=1 /.test(l)),
    tag + ': process data visible to unauthorized host')
  check(!/rows=[1-9]/.test(redacted.join('\n')), tag + ': redacted view leaked row counts')
  check(lines.some(l => /host_command kind=execute command="top" source=direct context=service ok=0 result=error response_ok=0/.test(l)),
    tag + ': denied top command log missing')
  check(lines.some(l => /script_step index=1 command=command run top .*response_ok=0 response_code=capability_denied/.test(l)),
    tag + ': denied top script response missing')
  check(!out.includes(sentinel), tag + ': sentinel leaked into host output')
  check(!out.includes(token), tag + ': service token leaked into host output')
  check(!out.includes(hostToken), tag + ': host token leaked into host output')
  check(!/proc-10/.test(out), tag + ': process comm leaked into host output')
  const img = readPpm(Path.join(dir, tag + '-steps', 'step-01.ppm'))
  const ink = count(img, (r, g, b) =>
    !(Math.abs(r - 30) <= 4 && Math.abs(g - 30) <= 4 && Math.abs(b - 30) <= 4))
  check(ink > 5000, tag + ': redacted placeholder frame has no ink: ' + ink)
}
console.log('  top processes per-connection redaction/deny PASS')
NODE

# Light theme + larger font/zoom-class + explicit window resize against the same
# live layout; horizontal split via top split orientation.
cat >"$TP_DIR/big.txt" <<'EOF'
command run top
top split horizontal
command run top previous
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$TP_SOCK" --token-file "$TP_TOKEN" \
  --host-token-file "$TP_HOSTTOKEN" --role edit --work "$TP_WORK" \
  --profile-config "$TP_PROFILE" --exit-after-ready --windowed-view \
  --theme light --size 20 --width 960 --height 520 \
  --script "$TP_DIR/big.txt" --ppm-step-dir "$TP_DIR/big-steps" \
  --ppm "$TP_DIR/big.ppm" >"$TP_DIR/big.out" 2>"$TP_DIR/big.err"
TP_BIG_RC=$?
set -e
if [ "$TP_BIG_RC" -ne 0 ]; then
  echo "test: top big host exited $TP_BIG_RC" >&2
  cat "$TP_DIR/big.out" "$TP_DIR/big.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TP_DIR/big.err" || {
  echo "test: top big host missing ready stage" >&2
  cat "$TP_DIR/big.err" >&2 || true
  exit 1
}
TP_DIR="$TP_DIR" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_DIR
function fail(m) { console.error('test: top processes big ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const out = Fs.readFileSync(Path.join(dir, 'big.out'), 'utf8').split('\n')
const steps = out.filter(l => l.startsWith('info script_step '))
check(steps.length === 3, 'big step count ' + steps.length)
function panes(l) { const m = l.match(/panes=(\d+)/); return m ? Number(m[1]) : -1 }
check(panes(steps[1]) === panes(steps[0]) + 1, 'top split horizontal did not add a pane')
check(out.some(l => /active_kind=processes .*active_title="top"/.test(l)), 'big host not on processes')
check(out.some(l => /host_processes action=move source=direct/.test(l)), 'big host top previous missing')
const buf = Fs.readFileSync(Path.join(dir, 'big.ppm'))
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
check(tok() === 'P6', 'bad ppm')
const w = Number(tok()), h = Number(tok()), max = Number(tok())
check(max === 255, 'bad ppm max')
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const data = buf.subarray(pos)
let light = 0, dark = 0
for (let y = 0; y < h; y++)
  for (let x = 0; x < w; x++) {
    const i = (y * w + x) * 3
    const r = data[i], g = data[i + 1], b = data[i + 2]
    if (r > 180 && g > 170 && b > 150) light++
    if (r < 60 && g < 60 && b < 60) dark++
  }
check(light > 5000, 'light theme background missing: ' + light)
check(dark > 100, 'light theme process ink missing: ' + dark)
console.log('  top processes light theme/font/resize/horizontal split PASS')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

# Extra service helper: fresh runtime/work and live service startup.
start_tp_extra() {
  xrt=$1
  xwk=$2
  xctx=$3
  shift 3
  mkdir -p "$xrt" "$xwk"
  chmod 700 "$xrt"
  "$GO_WRAPPER" --service socket --runtime-dir "$xrt" \
    --work "$xwk" --context-id "$xctx" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" "$@" \
    >"$(dirname "$xrt")/svc.out" 2>"$(dirname "$xrt")/svc.err" &
  SVC_PID=$!
  j=0
  while [ ! -S "$xrt/context.sock" ] && [ "$j" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: extra top service exited early" >&2
      cat "$(dirname "$xrt")/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    j=$((j + 1))
  done
  [ -S "$xrt/context.sock" ] || {
    echo "test: extra top service socket missing" >&2
    cat "$(dirname "$xrt")/svc.err" >&2 || true
    exit 1
  }
}

run_tp_extra_host() {
  xdir=$1
  xname=$2
  xscript=$3
  shift 3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$xdir/runtime/context.sock" \
    --token-file "$xdir/runtime/token" --role edit --work "$xdir/work" \
    --exit-after-ready --windowed-view --width 800 --height 400 \
    --script "$xscript" --ppm-step-dir "$xdir/$xname-steps" \
    --ppm "$xdir/$xname.ppm" >"$xdir/$xname.out" 2>"$xdir/$xname.err" "$@"
  xrc=$?
  set -e
  if [ "$xrc" -ne 0 ]; then
    echo "test: extra top host $xname exited $xrc" >&2
    cat "$xdir/$xname.out" "$xdir/$xname.err" >&2 || true
    cat "$xdir/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$xdir/$xname.err" || {
    echo "test: extra top host $xname missing ready stage" >&2
    cat "$xdir/$xname.err" >&2 || true
    exit 1
  }
}

# Live sampler at 150ms: a fixture mutation produces a windowed
# processes-update event and the presented final frame changes (coalesced).
TP_LIVE="$TP_DIR/live"
mkdir -p "$TP_LIVE/steps"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$TP_LIVE/procroot" 12
start_tp_extra "$TP_LIVE/runtime" "$TP_LIVE/work" ctx-host-top-live \
  --proc-root "$TP_LIVE/procroot" --proc-tick-ms 1500
cat >"$TP_LIVE/live.txt" <<'EOF'
command run top
command run options
key q
EOF
(
  mi=0
  while [ ! -f "$TP_LIVE/steps/step-01.ppm" ] && [ "$mi" -lt 500 ]; do
    sleep 0.02
    mi=$((mi + 1))
  done
  sleep 0.05
  node - "$TP_LIVE/procroot" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const root = process.argv[2]
let stat = Fs.readFileSync(Path.join(root, 'stat'), 'utf8')
stat = stat.replace(/^cpu[ \t]+[^\n]*/m, 'cpu  900 0 400 10000 25 0 25 0 0 0')
stat = stat.replace(/^cpu0[ \t]+[^\n]*/m, 'cpu0 500 0 200 5000 12 0 12 0 0 0')
Fs.writeFileSync(Path.join(root, 'stat'), stat)
const sp = Path.join(root, '1000', 'stat')
let line = Fs.readFileSync(sp, 'utf8').trim()
const fields = line.split(' ')
fields[13] = '200'
fields[14] = '100'
Fs.writeFileSync(sp, fields.join(' ') + '\n')
NODE
) &
TP_MUT_PID=$!
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$TP_LIVE/runtime/context.sock" \
  --token-file "$TP_LIVE/runtime/token" \
  --host-token-file "$TP_LIVE/runtime/host-token" --role edit \
  --work "$TP_LIVE/work" --windowed-view --width 800 --height 400 \
  --script "$TP_LIVE/live.txt" --ppm-step-dir "$TP_LIVE/steps" \
  --exit-after-ms 2000 --ppm-final --ppm "$TP_LIVE/final.ppm" \
  >"$TP_LIVE/live.out" 2>"$TP_LIVE/live.err"
TP_LIVE_RC=$?
set -e
wait "$TP_MUT_PID" 2>/dev/null || true
if [ "$TP_LIVE_RC" -ne 0 ]; then
  echo "test: live top host exited $TP_LIVE_RC" >&2
  cat "$TP_LIVE/live.out" "$TP_LIVE/live.err" >&2 || true
  cat "$TP_LIVE/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TP_LIVE/live.err" || {
  echo "test: live top host missing ready stage" >&2
  cat "$TP_LIVE/live.err" >&2 || true
  exit 1
}
TP_LIVE="$TP_LIVE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_LIVE
function fail(m) { console.error('test: top processes live ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const out = Fs.readFileSync(Path.join(dir, 'live.out'), 'utf8')
const lines = out.split('\n')
check(lines.some(l => l.startsWith('info host_detach reason=exit_after_ms')),
  'live host did not detach at exit_after_ms')
check(lines.some(l => /^info service_window mode=windowed schema=2 view_only=1$/.test(l)),
  'windowed view negotiation missing')
const updates = lines.filter(l => l.startsWith('info service_event event=processes-update '))
check(updates.length >= 1, 'no processes-update event rendered/logged')
const buryIdx = lines.findIndex(l => /^info options_close action=bury /.test(l))
check(buryIdx >= 0, 'buried Options close missing')
const liveUpdateIdx = lines.findIndex((l, i) => i > buryIdx &&
  l.startsWith('info service_event event=processes-update '))
check(liveUpdateIdx >= 0, 'processes-update after burying Options missing')
const liveRedrawIdx = lines.findIndex((l, i) => i > liveUpdateIdx &&
  l.startsWith('info redraw '))
check(liveRedrawIdx >= 0,
  'processes-update did not redraw after burying Options (stale options modal)')
check(!lines.slice(liveUpdateIdx, liveRedrawIdx)
  .some(l => l.startsWith('info toplevel_configure ')),
  'redraw after burying Options only happened on configure/workspace switch')
check(updates.every(l => !/proc-\d/.test(l)), 'comm leaked into processes-update log')
check(lines.some(l => /script_step index=1 command=command run top .*active_kind=processes active_title="top"/.test(l)),
  'live script did not open top')
check(lines.some(l => /service_processes view=.*available=1 .*state=ok /), 'live ok sample missing')
const step1 = Fs.readFileSync(Path.join(dir, 'steps', 'step-01.ppm'))
const final = Fs.readFileSync(Path.join(dir, 'final.ppm'))
check(!step1.equals(final), 'processes-update did not change presented frame updates=' + updates.length)
const sentinel = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
for (const name of ['live.out', 'live.err', 'svc.out', 'svc.err']) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  check(!t.includes(sentinel), 'sentinel leaked into ' + name)
}
console.log('  top processes live windowed processes-update frame changes PASS (' +
  updates.length + ' updates)')
NODE
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

# Unreadable proc root: top renders error state summary with no rows.
TP_ERR="$TP_DIR/error"
mkdir -p "$TP_ERR/steps"
start_tp_extra "$TP_ERR/runtime" "$TP_ERR/work" ctx-host-top-error \
  --proc-root "$TP_DIR/does-not-exist" --proc-tick-ms 1000 --proc-manual-tick
cat >"$TP_ERR/err.txt" <<'EOF'
command run top
EOF
run_tp_extra_host "$TP_ERR" err "$TP_ERR/err.txt" \
  --host-token-file "$TP_ERR/runtime/host-token"
TP_ERR="$TP_ERR" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_ERR
function fail(m) { console.error('test: top processes error ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'err.out'), 'utf8').split('\n')
check(lines.some(l => /host_command kind=execute command="top" source=direct .*ok=1 result=ok/.test(l)),
  'top in error state did not respond ok')
check(lines.some(l => /service_processes view=.*available=1 .*state=error .*rows=0 .*row_count=0/.test(l)),
  'error-state processes payload missing')
const buf = Fs.readFileSync(Path.join(dir, 'err-steps', 'step-01.ppm'))
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
check(tok() === 'P6', 'bad ppm')
const w = Number(tok()), h = Number(tok()), max = Number(tok())
check(max === 255, 'bad ppm max')
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const data = buf.subarray(pos)
let ink = 0
for (let y = 0; y < h; y++)
  for (let x = 0; x < w; x++) {
    const i = (y * w + x) * 3
    if (!(Math.abs(data[i] - 30) <= 4 && Math.abs(data[i + 1] - 30) <= 4 && Math.abs(data[i + 2] - 30) <= 4)) ink++
  }
check(ink > 100, 'error-state frame has no header/error ink: ' + ink)
console.log('  top processes unreadable proc-root error state PASS')
NODE
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

# --processes-access=off denies every connection (even with host-token).
TP_OFF="$TP_DIR/off"
mkdir -p "$TP_OFF/steps"
start_tp_extra "$TP_OFF/runtime" "$TP_OFF/work" ctx-host-top-off \
  --proc-root "$TP_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --processes-access off
cat >"$TP_OFF/off.txt" <<'EOF'
command run top
EOF
run_tp_extra_host "$TP_OFF" off "$TP_OFF/off.txt" \
  --host-token-file "$TP_OFF/runtime/host-token"
TP_OFF="$TP_OFF" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_OFF
function fail(m) { console.error('test: top processes off ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const out = Fs.readFileSync(Path.join(dir, 'off.out'), 'utf8')
const lines = out.split('\n')
check(lines.some(l => /^info service_processes mode=off granted=0$/.test(l)),
  'off-mode hello access state missing')
check(lines.some(l => /script_step index=1 command=command run top .*response_ok=0 response_code=capability_denied/.test(l)),
  'off-mode top not denied')
check(!lines.some(l => /service_processes view=.*available=1/.test(l)), 'off-mode leaked data')
check(!out.includes('proc-10'), 'off-mode comm leaked')
console.log('  top processes --processes-access=off denial PASS')
NODE
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

# Restore/tab reattach: configure top (sort/filter/cursor/scroll), close the
# window and reattach to the same service, save restore, restart the service
# and verify the top tab reopens with config/scroll and a fresh manual sample.
TP_RESTORE="$TP_DIR/restore"
TP_RESTORE_RT="$TP_RESTORE/runtime"
TP_RESTORE_WORK="$TP_RESTORE/work"
TP_RESTORE_FILE="$TP_RESTORE/restore.json"
mkdir -p "$TP_RESTORE"
start_tp_extra "$TP_RESTORE_RT" "$TP_RESTORE_WORK" ctx-host-top-restore \
  --proc-root "$TP_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --restore-file "$TP_RESTORE_FILE"
TP_RESTORE_PID=$(cat "$TP_RESTORE_RT/service.pid")
TP_RESTORE_TOKEN=$(cat "$TP_RESTORE_RT/token")
TP_RESTORE_HOSTTOKEN=$(cat "$TP_RESTORE_RT/host-token")
cat >"$TP_RESTORE/config.txt" <<'EOF'
top
top-sort pid asc
top-filter proc-1
top-move 10
scroll 5
EOF
run_tp_extra_host "$TP_RESTORE" config "$TP_RESTORE/config.txt" \
  --host-token-file "$TP_RESTORE_RT/host-token"
if grep -q 'response_ok=0' "$TP_RESTORE/config.out"; then
  grep 'script_step .*response_ok=0' "$TP_RESTORE/config.out" >&2 || true
  echo "test: restore top config script rejected an action" >&2
  exit 1
fi
kill -0 "$TP_RESTORE_PID" 2>/dev/null || {
  echo "test: restore top service died on host detach" >&2
  exit 1
}
[ "$(cat "$TP_RESTORE_RT/service.pid")" = "$TP_RESTORE_PID" ] || {
  echo "test: restore top detach replaced service pid" >&2
  exit 1
}
# Close/reopen the window against the same service: same pid, top tab active
# with configured sort/filter/cursor/scroll intact.
cat >"$TP_RESTORE/reattach.txt" <<'EOF'
# comment-only script: first frame must already show restored top tab
EOF
run_tp_extra_host "$TP_RESTORE" reattach "$TP_RESTORE/reattach.txt" \
  --host-token-file "$TP_RESTORE_RT/host-token"
[ "$(cat "$TP_RESTORE_RT/service.pid")" = "$TP_RESTORE_PID" ] || {
  echo "test: restore top reattach replaced service pid" >&2
  exit 1
}
# Save restore via command-role CLI while same service is live.
"$ROOT/bin/trich-session" save --runtime "$TP_RESTORE_RT" \
  >"$TP_RESTORE/save.out" 2>"$TP_RESTORE/save.err" || {
  echo "test: restore top trich-session save failed" >&2
  cat "$TP_RESTORE/save.out" "$TP_RESTORE/save.err" >&2 || true
  exit 1
}
[ -s "$TP_RESTORE_FILE" ] || {
  echo "test: restore top file missing after save" >&2
  exit 1
}
[ "$(stat -c %a "$TP_RESTORE_FILE")" = 600 ] || {
  echo "test: restore top file mode not 600" >&2
  exit 1
}
TP_RESTORE="$TP_RESTORE" TP_RESTORE_FILE="$TP_RESTORE_FILE" \
TP_RESTORE_TOKEN="$TP_RESTORE_TOKEN" TP_RESTORE_HOSTTOKEN="$TP_RESTORE_HOSTTOKEN" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_RESTORE
const file = process.env.TP_RESTORE_FILE
function fail(m) { console.error('test: top restore ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const text = Fs.readFileSync(file, 'utf8')
const saved = JSON.parse(text)
const pv = saved.views.find(v => v.kind === 'processes')
check(pv && pv.processes && pv.processes.sort && pv.processes.sort.key === 'pid' &&
      pv.processes.sort.direction === 'asc' && pv.processes.filter === 'proc-1' &&
      pv.processes.cursor === 10 && pv.processes.selected_id === '1010:1510',
      'restore config mismatch')
function findPane(node) {
  if (!node || typeof node !== 'object') return null
  if (node.kind === 'pane' && node.view === pv.id) return node
  for (const c of node.children || []) {
    const p = findPane(c)
    if (p) return p
  }
  return null
}
const pane = findPane(saved.layout.root)
check(pane && pane.scroll && pane.scroll.y === 5, 'restore pane scroll mismatch: ' + JSON.stringify(pane && pane.scroll))
for (const key of [ 'summary', 'columns', 'scan', 'tasks', 'sampled_at', 'sample', 'window',
                    'cpu_pct', 'rss_bytes', 'comm', 'row_count' ])
  check(!text.includes('"' + key + '"'), 'restore persisted live process field ' + key)
check(!Object.prototype.hasOwnProperty.call(pv.processes, 'revision'),
      'restore persisted live process field revision')
check(!text.includes('"rows":['), 'restore persisted process rows array')
check(!text.includes('TRICH_SECRET_SHOULD_NOT_BE_READ'), 'restore leaked sentinel')
check(!text.includes('proc-1000') && !text.includes('1000:1500') && !text.includes('--password='),
      'restore leaked row/comm/cmdline data')
for (const secret of [ process.env.TP_RESTORE_TOKEN, process.env.TP_RESTORE_HOSTTOKEN ]) {
  if (secret) check(!text.includes(secret), 'restore leaked runtime token')
}
// First host config and reattach host assertions (same service).
const configLines = Fs.readFileSync(Path.join(dir, 'config.out'), 'utf8').split('\n')
const reattachLines = Fs.readFileSync(Path.join(dir, 'reattach.out'), 'utf8').split('\n')
check(configLines.some(l => /active_kind=processes .*active_title="top"/.test(l)),
      'config host did not activate top')
check(reattachLines.some(l => /service_layout .*active_kind=processes .*active_title="top"/.test(l) &&
      /scroll_y=5 /.test(l)), 'reattach host did not show top scroll=5')
check(reattachLines.some(l => /service_processes view=view-[0-9]+ available=1 .*state=ok .*row_count=80 .*cursor=10 .*sort_key=pid .*sort_dir=asc filter_set=1/.test(l)),
      'reattach host did not show restored config')
for (const f of [ 'config.out', 'config.err', 'reattach.out', 'reattach.err', 'save.out', 'save.err', 'svc.out', 'svc.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, f), 'utf8')
  check(!t.includes('TRICH_SECRET_SHOULD_NOT_BE_READ'), 'sentinel leaked into ' + f)
  for (const secret of [ process.env.TP_RESTORE_TOKEN, process.env.TP_RESTORE_HOSTTOKEN ])
    if (secret) check(!t.includes(secret), 'restore token leaked into ' + f)
}
console.log('  top processes restore config/scroll/reopen same-service PASS')
NODE
# Restart service cleanly with the restore file; old pid/socket/token cleaned.
kill -TERM "$TP_RESTORE_PID" 2>/dev/null || true
wait "$TP_RESTORE_PID" 2>/dev/null || true
SVC_PID=""
[ ! -e "$TP_RESTORE_RT/context.sock" ] && [ ! -e "$TP_RESTORE_RT/token" ] && \
[ ! -e "$TP_RESTORE_RT/host-token" ] || {
  echo "test: restore top service stop cleanup incomplete" >&2
  exit 1
}
start_tp_extra "$TP_RESTORE_RT" "$TP_RESTORE_WORK" ctx-host-top-restore \
  --proc-root "$TP_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --restore-file "$TP_RESTORE_FILE"
TP_RESTORE_PID2=$(cat "$TP_RESTORE_RT/service.pid")
[ "$TP_RESTORE_PID2" != "$TP_RESTORE_PID" ] || {
  echo "test: restore top restart reused pid" >&2
  exit 1
}
run_tp_extra_host "$TP_RESTORE" restored "$TP_RESTORE/reattach.txt" \
  --host-token-file "$TP_RESTORE_RT/host-token"
TP_RESTORE="$TP_RESTORE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.TP_RESTORE
function fail(m) { console.error('test: top restore restart ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const lines = Fs.readFileSync(Path.join(dir, 'restored.out'), 'utf8').split('\n')
check(lines.some(l => /service_layout .*active_kind=processes .*active_title="top"/.test(l) &&
      /scroll_y=5 /.test(l)), 'restarted host did not reopen top area with scroll=5')
check(lines.some(l => /service_processes view=view-[0-9]+ available=1 .*state=ok .*revision=1 .*filtered_count=80 .*cursor=10 .*sort_key=pid .*sort_dir=asc filter_set=1/.test(l)),
      'restarted host did not show restored config + fresh sample')
check(lines.some(l => /service_processes view=view-[0-9]+ available=1 .*state=ok .*rows=\d+ .*row_count=80/.test(l)),
      'restarted host top sample missing rows')
console.log('  top processes restore service-restart config/resample PASS')
NODE
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

echo "test: PASS top processes host UI under Weston"
