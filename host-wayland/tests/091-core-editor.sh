#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Native core-buffer horizontal scroll + auto-reveal (keys through core slice).
CORE_H_TEXT=""
i=1
while [ "$i" -le 30 ]; do
  CORE_H_TEXT="${CORE_H_TEXT}0123456789"
  i=$((i + 1))
done
run_core_h() {
  core_name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --text "$CORE_H_TEXT" --exit-after-ready --width 320 --height 200 \
    --ppm "$TMP/core-h-$core_name.ppm" "$@" \
    >"$TMP/core-h-$core_name.out" 2>"$TMP/core-h-$core_name.err"
  core_rc=$?
  set -e
  if [ "$core_rc" -ne 0 ]; then
    echo "test: core hscroll $core_name exited $core_rc" >&2
    cat "$TMP/core-h-$core_name.out" "$TMP/core-h-$core_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TMP/core-h-$core_name.err" || {
    echo "test: core hscroll $core_name missing ready stage" >&2
    cat "$TMP/core-h-$core_name.err" >&2 || true
    exit 1
  }
}
run_core_h base
run_core_h scroll --send-key 'C-x >' --send-key 'C-x >'
grep -q '^info host_hscroll action=scroll right source=key pane=core x=8 ' "$TMP/core-h-scroll.out" || {
  echo "test: core hscroll C-x > x=8 log missing" >&2
  grep 'host_hscroll' "$TMP/core-h-scroll.out" >&2 || true
  exit 1
}
grep -q '^info host_hscroll action=scroll right source=key pane=core x=16 ' "$TMP/core-h-scroll.out" || {
  echo "test: core hscroll C-x > x=16 log missing" >&2
  exit 1
}
grep -q '^info surface=.*scroll=0 scroll_x=16$' "$TMP/core-h-scroll.out" || {
  echo "test: core hscroll final surface scroll_x=16 missing" >&2
  grep '^info surface=' "$TMP/core-h-scroll.out" >&2 || true
  exit 1
}
if cmp -s "$TMP/core-h-base.ppm" "$TMP/core-h-scroll.ppm"; then
  echo "test: core hscroll PPM did not change when scrolled" >&2
  exit 1
fi
set --
i=1
while [ "$i" -le 55 ]; do
  set -- "$@" --send-key C-f
  i=$((i + 1))
done
run_core_h reveal "$@"
CORE_H_COLS=$(sed -n 's/^info surface=.* cols=\([0-9][0-9]*\) cursor_col=.*$/\1/p' "$TMP/core-h-reveal.out" | head -1)
CORE_H_GUTTER=$(sed -n 's/^info gutter surface=core .* gutter_cols=\([0-9][0-9]*\) .*/\1/p' "$TMP/core-h-reveal.out" | head -1)
CORE_H_WANT=$((55 - (CORE_H_COLS - CORE_H_GUTTER) + 1))
[ "$CORE_H_WANT" -gt 0 ] || {
  echo "test: core hscroll test line not longer than viewport cols=$CORE_H_COLS" >&2
  exit 1
}
grep -q "^info surface=.*cursor_col=55 cursor_line=0 scroll=0 scroll_x=$CORE_H_WANT$" "$TMP/core-h-reveal.out" || {
  echo "test: core hscroll arrow auto-reveal scroll_x=$CORE_H_WANT missing" >&2
  grep '^info surface=' "$TMP/core-h-reveal.out" >&2 || true
  exit 1
}
if cmp -s "$TMP/core-h-base.ppm" "$TMP/core-h-reveal.ppm"; then
  echo "test: core hscroll reveal PPM did not change" >&2
  exit 1
fi
check_ppm_ink "$TMP/core-h-base.ppm" 320 200 100
check_ppm_ink "$TMP/core-h-scroll.ppm" 320 200 100
check_ppm_ink "$TMP/core-h-reveal.ppm" 320 200 100
echo "test: PASS native core horizontal scroll keys/auto-reveal/PPM under Weston"

# Native core-buffer wide-character display cells + horizontal scroll.
CORE_W_TEXT=$(node -e "process.stdout.write(('中a😀e\u0301').repeat(20))")
CORE_W_SMALL=$(node -e "process.stdout.write('a中e\u0301😀')")
run_core_wide() {
  core_name=$1
  core_text=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --text "$core_text" --exit-after-ready --width 320 --height 200 \
    --ppm "$TMP/core-wide-$core_name.ppm" "$@" \
    >"$TMP/core-wide-$core_name.out" 2>"$TMP/core-wide-$core_name.err"
  core_rc=$?
  set -e
  if [ "$core_rc" -ne 0 ]; then
    echo "test: core wide $core_name exited $core_rc" >&2
    cat "$TMP/core-wide-$core_name.out" "$TMP/core-wide-$core_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TMP/core-wide-$core_name.err" || {
    echo "test: core wide $core_name missing ready stage" >&2
    cat "$TMP/core-wide-$core_name.err" >&2 || true
    exit 1
  }
}
run_core_wide base "$CORE_W_TEXT"
run_core_wide end "$CORE_W_TEXT" --send-key End
CORE_W_COLS=$(sed -n 's/^info surface=.* cols=\([0-9][0-9]*\) cursor_col=.*$/\1/p' "$TMP/core-wide-base.out" | head -1)
CORE_W_GUTTER=$(sed -n 's/^info gutter surface=core .* gutter_cols=\([0-9][0-9]*\) .*/\1/p' "$TMP/core-wide-base.out" | head -1)
CORE_W_WANT=$((120 - (CORE_W_COLS - CORE_W_GUTTER) + 1))
[ "$CORE_W_WANT" -gt 0 ] || {
  echo "test: core wide test line not longer than viewport cols=$CORE_W_COLS" >&2
  exit 1
}
grep -q "^info surface=.*cursor_col=120 cursor_line=0 scroll=0 scroll_x=$CORE_W_WANT$" "$TMP/core-wide-end.out" || {
  echo "test: core wide End cursor_col=120 scroll_x=$CORE_W_WANT missing" >&2
  grep '^info surface=' "$TMP/core-wide-end.out" >&2 || true
  exit 1
}
run_core_wide scroll "$CORE_W_TEXT" --send-key 'C-x >' --send-key 'C-x >'
grep -q '^info host_hscroll action=scroll right source=key pane=core x=16 ' "$TMP/core-wide-scroll.out" || {
  echo "test: core wide C-x > scroll_x=16 log missing" >&2
  grep 'host_hscroll' "$TMP/core-wide-scroll.out" >&2 || true
  exit 1
}
grep -q '^info host_hscroll action=scroll right source=key pane=core x=16 .*max_line_cols=120$' "$TMP/core-wide-scroll.out" || {
  echo "test: core wide host_hscroll max_line_cols=120 missing" >&2
  grep 'host_hscroll' "$TMP/core-wide-scroll.out" >&2 || true
  exit 1
}
run_core_wide steps "$CORE_W_SMALL" --send-key C-f --send-key C-f \
  --send-key C-f --send-key C-f --send-key C-f
grep -q '^info surface=.*cursor_col=6 cursor_line=0 scroll=0 scroll_x=0$' "$TMP/core-wide-steps.out" || {
  echo "test: core wide arrow/composing cursor_col=6 missing" >&2
  grep '^info surface=' "$TMP/core-wide-steps.out" >&2 || true
  exit 1
}
for core_w_ppm in base end scroll steps; do
  check_ppm_ink "$TMP/core-wide-$core_w_ppm.ppm" 320 200 100
done
if cmp -s "$TMP/core-wide-base.ppm" "$TMP/core-wide-end.ppm"; then
  echo "test: core wide End reveal PPM unchanged" >&2
  exit 1
fi
if cmp -s "$TMP/core-wide-base.ppm" "$TMP/core-wide-scroll.ppm"; then
  echo "test: core wide hscroll PPM unchanged" >&2
  exit 1
fi
echo "test: PASS native core wide-character cursor/hscroll/PPM under Weston"

# Service editable page navigation + recenter (legacy + windowed service):
# point follows C-v/A-v/Page_Down/Page_Up with display-column goal memory,
# clamp at both ends, C-l/command recenter clamps and preserves point offset,
# and non-editor Dir/Code page scroll + recenter no-op stay viewport-only.
EN_DIR="$TMP/editnav"
EN_WORK="$EN_DIR/work"
EN_STEPS="$EN_DIR/steps"
mkdir -p "$EN_WORK/many" "$EN_STEPS"
i=0
while [ "$i" -le 79 ]; do
  printf 'L%03dxxxxxx\n' "$i" >>"$EN_WORK/page.txt"
  i=$((i + 1))
done
i=0
while [ "$i" -lt 40 ]; do
  printf 'entry %02d\n' "$i" >"$EN_WORK/many/f$(printf '%02d' "$i").txt"
  i=$((i + 1))
done
EN_SCRIPT="$EN_DIR/script.txt"
cat >"$EN_SCRIPT" <<'EOF'
command list
open-file page.txt 1 1
command open recenter
command cancel
describe-key open
describe-key key C-l
describe-key close
point 6
key C-v
key A-v
key Page_Down
key Page_Up
key A-v
command run scroll down
command run scroll up
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
point 440
key C-l
point 22
key C-l
point 869
key C-l
point 330
command run recenter
open-dir many
key C-v
key A-v
key C-l
command run recenter
focus ses_main
key C-v
key C-l
command run recenter
EOF
for en_mode in legacy windowed; do
  EN_RUNTIME="$EN_DIR/$en_mode-runtime"
  EN_MODE_DIR="$EN_DIR/$en_mode"
  EN_MODE_STEPS="$EN_STEPS/$en_mode"
  mkdir -p "$EN_RUNTIME" "$EN_MODE_DIR" "$EN_MODE_STEPS"
  chmod 700 "$EN_RUNTIME"
  EN_SOCK="$EN_RUNTIME/context.sock"
  EN_TOKEN="$EN_RUNTIME/token"
  PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket \
    --runtime-dir "$EN_RUNTIME" --work "$EN_WORK" \
    --context-id "ctx-host-editnav-$en_mode" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
    >"$EN_MODE_DIR/svc.out" 2>"$EN_MODE_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$EN_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: editnav $en_mode service exited early" >&2
      cat "$EN_MODE_DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$EN_SOCK" ] || {
    echo "test: editnav $en_mode socket did not appear" >&2
    cat "$EN_MODE_DIR/svc.err" >&2 || true
    exit 1
  }
  EN_HOST_EXTRA=""
  if [ "$en_mode" = windowed ]; then
    EN_HOST_EXTRA="--windowed-view"
  fi
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 60 "$BIN" --socket "$EN_SOCK" --token-file "$EN_TOKEN" \
    --role edit --exit-after-ready --script "$EN_SCRIPT" \
    $EN_HOST_EXTRA --ppm-step-dir "$EN_MODE_STEPS" \
    --ppm "$EN_MODE_DIR/final.ppm" --width 800 --height 400 \
    >"$EN_MODE_DIR/run.out" 2>"$EN_MODE_DIR/run.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: editnav $en_mode host exited $rc" >&2
    cat "$EN_MODE_DIR/run.out" "$EN_MODE_DIR/run.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$EN_MODE_DIR/run.err" || {
    echo "test: editnav $en_mode host missing ready stage" >&2
    cat "$EN_MODE_DIR/run.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$EN_MODE_DIR/run.out"; then
    echo "test: editnav $en_mode host rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$EN_MODE_DIR/run.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$EN_MODE_DIR/run.out"; then
    echo "test: editnav $en_mode host saw failed service response" >&2
    grep '^info service_response .*ok=0' "$EN_MODE_DIR/run.out" >&2 || true
    exit 1
  fi
  EN_WORK="$EN_WORK" node - "$EN_MODE_DIR/run.out" "$en_mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const text = Fs.readFileSync(out, 'utf8')
const lines = text.split('\n')
const work = process.env.EN_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
function fail(m) { console.error('test: editnav ' + mode + ' ' + m); process.exit(1) }
function blank() {
  return { reqs: [], events: [], lists: [], overlays: [], descs: [], scrolls: [],
    pages: [], dirpages: [], recents: [], commands: [], panes: [], surfaces: [],
    views: [], listings: [] }
}
const steps = {}
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_command_list ')) pending.lists.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info describe_key ')) pending.descs.push(line)
  else if (line.startsWith('info host_scroll ')) pending.scrolls.push(line)
  else if (line.startsWith('info host_page ')) pending.pages.push(line)
  else if (line.startsWith('info host_dir_page ')) pending.dirpages.push(line)
  else if (line.startsWith('info host_recenter ')) pending.recents.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_surface ')) pending.surfaces.push(line)
  else if (line.startsWith('info service_view ')) pending.views.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function field(line, name) {
  const m = line && line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function num(line, name) {
  const v = field(line, name)
  return v === null ? NaN : Number(v)
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function last(list, re, desc) {
  for (let i = list.length - 1; i >= 0; i--)
    if (re.test(list[i])) return list[i]
  fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
const listLines = step(1).lists
one(listLines, / host_command_list .* name="recenter" key="C-l" contexts=service,core description="[^"]+" modes=global$/, 'recenter command list')
one(step(3).overlays, /execute_overlay .*needle="recenter" count=1 selection=0 command="recenter"/, 'recenter overlay')
one(step(6).descs, /^info describe_key key="C-l" command="recenter" .*mode=editable found=1$/, 'describe C-l')

const p8 = step(9).pages.length === 1 ? step(9).pages[0] : null
if (!p8) fail('step 8 host_page missing')
const PAGE = num(p8, 'page')
if (!(PAGE >= 1)) fail('step 8 page invalid: ' + p8)
if (field(p8, 'action') !== 'down' || field(p8, 'source') !== 'key' ||
    field(p8, 'seq') !== 'C-v' || num(p8, 'from_line') !== 0 ||
    num(p8, 'to_line') !== PAGE || num(p8, 'goal_col') !== 6 ||
    num(p8, 'point_offset') !== PAGE * 11 + 6 || num(p8, 'moved') !== 1 ||
    num(p8, 'old_first') !== 0 || num(p8, 'first') !== PAGE ||
    num(p8, 'response_ok') !== 1)
  fail('step 8 host_page mismatch: ' + p8)
const pane8 = last(step(9).panes, / pane=pane-[0-9]+ /, 'step 8 pane')
const ROWS = num(pane8, 'viewport_row_span')
if (!(ROWS >= 2) || ROWS !== PAGE + 1)
  fail('step 8 rows/page mismatch rows=' + ROWS + ' page=' + PAGE)
if (num(pane8, 'first_line') !== PAGE)
  fail('step 8 pane first_line mismatch: ' + pane8)
// Legacy service snapshots may still clamp with the reserved tab row until
// the companion single-area logic slice (156) merges; derive the observed
// bottom clamp and allow the one-row transitional delta from full-height rows.
const rowMaxScroll = 81 - ROWS
const observedMaxFirst = Math.max(0, ...lines.filter(l => /^info host_page .* surface=editable /.test(l))
  .map(l => num(l, 'first')).filter(v => Number.isFinite(v)))
if (!(observedMaxFirst === rowMaxScroll || observedMaxFirst === rowMaxScroll + 1))
  fail('observed bottom clamp ' + observedMaxFirst + ' != ' + rowMaxScroll + ' (+1 legacy)')
const MAXSCROLL = observedMaxFirst
function lineOff(line) { return line === 80 ? 880 : line * 11 + 6 }
function lineDisp(line) { return line === 80 ? 0 : 6 }

function checkEditablePage(n, dir, seq, source, fromLine, toLine, goalCol,
                           off, disp, oldFirst, first, moved) {
  const s = step(n)
  const hp = s.pages.find(l => / surface=editable /.test(l))
  if (!hp) fail('step ' + n + ' host_page missing')
  if (field(hp, 'action') !== dir || field(hp, 'seq') !== seq ||
      field(hp, 'source') !== source || num(hp, 'page') !== PAGE ||
      num(hp, 'from_line') !== fromLine || num(hp, 'to_line') !== toLine ||
      num(hp, 'goal_col') !== goalCol || num(hp, 'point_offset') !== off ||
      num(hp, 'moved') !== moved || num(hp, 'old_first') !== oldFirst ||
      num(hp, 'first') !== first || num(hp, 'response_ok') !== 1)
    fail('step ' + n + ' host_page mismatch: ' + hp)
  one(s.scrolls, new RegExp('^info host_scroll action=' + dir + ' source=' +
    source + ' seq=' + seq + ' page=' + PAGE + '$'), 'step ' + n + ' host_scroll')
  if (num(s.line, 'cursor_line') !== toLine ||
      num(s.line, 'display_col') !== disp ||
      num(s.line, 'point_offset') !== off)
    fail('step ' + n + ' script step point mismatch: ' + s.line)
  const sf = s.surfaces.filter(l => /buffer=page\.txt /.test(l)).pop()
  if (!sf) fail('step ' + n + ' page.txt surface missing')
  if (num(sf, 'point_line') !== toLine || num(sf, 'point_offset') !== off ||
      num(sf, 'display_col') !== disp)
    fail('step ' + n + ' surface point mismatch: ' + sf)
  one(s.events, new RegExp('event=\\["command","set-point","' + off + '"\\]'),
      'step ' + n + ' set-point event')
}

checkEditablePage(9, 'down', 'C-v', 'key', 0, PAGE, 6, lineOff(PAGE), 6, 0, PAGE, 1)
one(step(9).reqs, new RegExp('op=view-scroll .*"dy":' + PAGE + '$'), 'step 8 view-scroll dy')
checkEditablePage(10, 'up', 'A-v', 'key', PAGE, 0, 6, 6, 6, PAGE, 0, 1)
checkEditablePage(11, 'down', 'Page_Down', 'key', 0, PAGE, 6, lineOff(PAGE), 6, 0, PAGE, 1)
checkEditablePage(12, 'up', 'Page_Up', 'key', PAGE, 0, 6, 6, 6, PAGE, 0, 1)
checkEditablePage(13, 'up', 'A-v', 'key', 0, 0, 6, 6, 6, 0, 0, 0)
checkEditablePage(14, 'down', 'C-v', 'command', 0, PAGE, 6, lineOff(PAGE), 6, 0, PAGE, 1)
checkEditablePage(15, 'up', 'A-v', 'command', PAGE, 0, 6, 6, 6, PAGE, 0, 1)

let curLine = 0
let curFirst = 0
let prevOff = 6
for (let n = 16; n <= 28; n++) {
  const to = Math.min(80, curLine + PAGE)
  const nf = Math.min(MAXSCROLL, curFirst + PAGE)
  const off = lineOff(to)
  const moved = off !== prevOff ? 1 : 0
  checkEditablePage(n, 'down', 'C-v', 'key', curLine, to, 6, off, lineDisp(to), curFirst, nf, moved)
  curLine = to
  curFirst = nf
  prevOff = off
}
if (curLine !== 80 || curFirst !== MAXSCROLL)
  fail('end clamp did not reach last line/max scroll: line=' + curLine + ' first=' + curFirst)
checkEditablePage(29, 'up', 'A-v', 'key', 80, 80 - PAGE, 6,
                  lineOff(80 - PAGE), 6, MAXSCROLL,
                  Math.max(0, MAXSCROLL - PAGE), 1)
curLine = 80 - PAGE
curFirst = Math.max(0, MAXSCROLL - PAGE)
prevOff = lineOff(curLine)
for (let n = 30; n <= 42; n++) {
  const to = Math.max(0, curLine - PAGE)
  const nf = Math.max(0, curFirst - PAGE)
  const off = lineOff(to)
  const moved = off !== prevOff ? 1 : 0
  checkEditablePage(n, 'up', 'A-v', 'key', curLine, to, 6, off, lineDisp(to), curFirst, nf, moved)
  curLine = to
  curFirst = nf
  prevOff = off
}
if (curLine !== 0 || curFirst !== 0 || prevOff !== 6)
  fail('top clamp did not return start: line=' + curLine + ' first=' + curFirst)

function checkRecenter(n, source, line, rows, expectedFirst, pointOff, moved,
                       hasCommand, modeName) {
  const s = step(n)
  const r = s.recents.find(l => l.includes('source=' + source))
  if (!r) fail('step ' + n + ' host_recenter missing')
  if (field(r, 'seq') !== 'C-l' || field(r, 'mode') !== modeName ||
      num(r, 'editable') !== 1 || num(r, 'line') !== line ||
      num(r, 'rows') !== rows || num(r, 'first') !== expectedFirst ||
      num(r, 'moved') !== moved || num(r, 'point_offset') !== pointOff ||
      field(r, 'result') !== 'ok')
    fail('step ' + n + ' host_recenter mismatch: ' + r)
  none(s.events, /set-point|"command"/, 'step ' + n + ' recenter apply')
  one(s.reqs, new RegExp('op=view-scroll .*"y":' + expectedFirst + '$'),
      'step ' + n + ' recenter view-scroll y')
  if (num(s.line, 'point_offset') !== pointOff || num(s.line, 'cursor_line') !== line)
    fail('step ' + n + ' recenter script point changed: ' + s.line)
  const sf = s.surfaces.filter(l => /buffer=page\.txt /.test(l)).pop()
  if (!sf || num(sf, 'point_line') !== line || num(sf, 'point_offset') !== pointOff)
    fail('step ' + n + ' recenter surface point changed: ' + sf)
  if (hasCommand)
    one(s.commands, /host_command kind=execute command="recenter" .*result=ok/,
        'step ' + n + ' recenter command log')
}
const target40 = Math.max(0, Math.min(MAXSCROLL, 40 - Math.floor(ROWS / 2)))
const target30 = Math.max(0, Math.min(MAXSCROLL, 30 - Math.floor(ROWS / 2)))
checkRecenter(44, 'key', 40, ROWS, target40, 440, 1, 0, 'editable')
checkRecenter(46, 'key', 2, ROWS, 0, 22, 1, 0, 'editable')
checkRecenter(48, 'key', 79, ROWS, rowMaxScroll, 869, 1, 0, 'editable')
checkRecenter(50, 'command', 30, ROWS, target30, 330, 1, 1, 'editable')
one(step(50).commands, /host_command kind=execute command="recenter" source=direct context=service ok=1 result=ok .*mode=editable/, 'recenter command execute log')

if (!/active_kind=listing /.test(step(52).line))
  fail('Dir focus missing at step 51: ' + step(52).line)
none(step(52).pages, /./, 'Dir page host_page')
one(step(52).dirpages, /^info host_dir_page action=down source=key seq=C-v page=\d+$/, 'Dir C-v host_dir_page')
none(step(52).scrolls, /^info host_scroll /, 'Dir C-v host_scroll')
none(step(52).events, /set-point|"command"/, 'Dir C-v apply')
one(step(52).reqs, /op=view-scroll .*"pane":"pane-[0-9]+","dy":[1-9]/, 'Dir C-v view-scroll dy')
one(step(52).reqs, /op=dir .*"action":"move","delta":[1-9]/, 'Dir C-v dir move')
const dirPage51 = step(52).dirpages.find(l => /^info host_dir_page /.test(l))
const DIRPAGE = num(dirPage51, 'page')
if (!(DIRPAGE > 0)) fail('Dir C-v page missing: ' + dirPage51)
const dirListing51 = last(step(52).listings, new RegExp(' path=' + wesc + '/many '), 'step 51 Dir listing')
const dirCursor51 = num(dirListing51, 'cursor')
if (dirCursor51 !== DIRPAGE)
  fail('Dir C-v cursor mismatch cursor=' + dirCursor51 + ' page=' + DIRPAGE +
       ' want page (entry-only rows)')
const pane51 = last(step(52).panes, / pane=pane-[0-9]+ /, 'step 51 pane')
const dirFirst51 = num(pane51, 'first_line')
if (!(dirFirst51 <= dirCursor51 && dirCursor51 < dirFirst51 + ROWS))
  fail('Dir C-v cursor not visible first=' + dirFirst51 + ' cursor=' + dirCursor51)
none(step(53).pages, /./, 'Dir A-v host_page')
one(step(53).dirpages, /^info host_dir_page action=up source=key seq=A-v page=\d+$/, 'Dir A-v host_dir_page')
none(step(53).scrolls, /^info host_scroll /, 'Dir A-v host_scroll')
none(step(53).events, /set-point|"command"/, 'Dir A-v apply')
one(step(53).reqs, /op=view-scroll .*"pane":"pane-[0-9]+","dy":-[1-9]/, 'Dir A-v view-scroll dy')
one(step(53).reqs, /op=dir .*"action":"move","delta":-[1-9]/, 'Dir A-v dir move')
const dirPage52 = step(53).dirpages.find(l => /^info host_dir_page /.test(l))
const DIRPAGE_UP = num(dirPage52, 'page')
if (DIRPAGE_UP !== DIRPAGE)
  fail('Dir A-v page mismatch up=' + DIRPAGE_UP + ' down=' + DIRPAGE)
const dirListing52 = last(step(53).listings, new RegExp(' path=' + wesc + '/many '), 'step 52 Dir listing')
const dirCursor52 = num(dirListing52, 'cursor')
if (dirCursor52 !== 0)
  fail('Dir A-v cursor mismatch cursor=' + dirCursor52 + ' want first entity row 0')
const pane52 = last(step(53).panes, / pane=pane-[0-9]+ /, 'step 52 pane')
if (num(pane52, 'first_line') !== 0)
  fail('Dir A-v clamp mismatch first=' + field(pane52, 'first_line'))
{
  const r53 = step(54).recents.find(l => /^info host_recenter /.test(l))
  if (!r53 || field(r53, 'source') !== 'key' || field(r53, 'seq') !== 'C-l' ||
      field(r53, 'mode') !== 'dir' || num(r53, 'editable') !== 0 ||
      field(r53, 'moved') !== '0' || field(r53, 'result') !== 'noop' ||
      field(r53, 'reason') !== 'not_editable' ||
      field(r53, 'old_first') !== field(r53, 'first'))
    fail('Dir C-l noop log mismatch: ' + r53)
}
none(step(54).reqs, /./, 'Dir C-l request')
none(step(54).events, /./, 'Dir C-l apply')
one(step(55).commands, /host_command kind=execute command="recenter" source=direct context=service ok=0 result=noop .*mode=dir/, 'Dir recenter command noop')
{
  const r54 = step(55).recents.find(l => /^info host_recenter /.test(l))
  if (!r54 || field(r54, 'source') !== 'command' ||
      field(r54, 'seq') !== 'C-l' || field(r54, 'mode') !== 'dir' ||
      num(r54, 'editable') !== 0 || field(r54, 'moved') !== '0' ||
      field(r54, 'result') !== 'noop' ||
      field(r54, 'reason') !== 'not_editable' ||
      field(r54, 'old_first') !== field(r54, 'first'))
    fail('Dir recenter command log mismatch: ' + r54)
}
none(step(55).reqs, /./, 'Dir recenter command request')
none(step(55).events, /./, 'Dir recenter command apply')
if (!/active_kind=external-stream /.test(step(57).line))
  fail('Code focus missing at step 56: ' + step(57).line)
none(step(57).pages, /./, 'Code page host_page')
one(step(57).scrolls, /^info host_scroll action=down source=key seq=C-v page=\d+$/, 'Code C-v host_scroll')
none(step(57).events, /set-point|"command"/, 'Code C-v apply')
one(step(57).reqs, /op=view-scroll .*"dy":[1-9]/, 'Code C-v view-scroll dy')
{
  const r57 = step(58).recents.find(l => /^info host_recenter /.test(l))
  if (!r57 || field(r57, 'source') !== 'key' || field(r57, 'seq') !== 'C-l' ||
      field(r57, 'mode') !== 'code' || num(r57, 'editable') !== 0 ||
      field(r57, 'moved') !== '0' || field(r57, 'result') !== 'noop' ||
      field(r57, 'reason') !== 'not_editable' ||
      field(r57, 'old_first') !== field(r57, 'first'))
    fail('Code C-l noop log mismatch: ' + r57)
}
none(step(58).reqs, /./, 'Code C-l request')
none(step(58).events, /./, 'Code C-l apply')
one(step(59).commands, /host_command kind=execute command="recenter" source=direct context=service ok=0 result=noop .*mode=code/, 'Code recenter command noop')
{
  const r58 = step(59).recents.find(l => /^info host_recenter /.test(l))
  if (!r58 || field(r58, 'source') !== 'command' ||
      field(r58, 'seq') !== 'C-l' || field(r58, 'mode') !== 'code' ||
      num(r58, 'editable') !== 0 || field(r58, 'moved') !== '0' ||
      field(r58, 'result') !== 'noop' ||
      field(r58, 'reason') !== 'not_editable' ||
      field(r58, 'old_first') !== field(r58, 'first'))
    fail('Code recenter command log mismatch: ' + r58)
}
none(step(59).reqs, /./, 'Code recenter command request')
none(step(59).events, /./, 'Code recenter command apply')
if (lines.filter(l => /^info host_page /.test(l)).length !== 34)
  fail('host_page count ' + lines.filter(l => /^info host_page /.test(l)).length + ' != 34')
none(lines, /window_event type=apply .*"(C-v|A-v|Page_Down|Page_Up|PageUp|C-l)"/, 'page/recenter key forwarded')
console.log('  editnav ' + mode + ' page-follow/goal/clamp/recenter/non-editor PASS')
NODE
  check_ppm_ink "$EN_MODE_STEPS/step-02.ppm" 800 400 100
  check_ppm_ink "$EN_MODE_STEPS/step-09.ppm" 800 400 100
  check_ppm_ink "$EN_MODE_STEPS/step-44.ppm" 800 400 100
  check_ppm_ink "$EN_MODE_STEPS/step-52.ppm" 800 400 100
  check_ppm_ink "$EN_MODE_STEPS/step-57.ppm" 800 400 100
  if cmp -s "$EN_MODE_STEPS/step-08.ppm" "$EN_MODE_STEPS/step-09.ppm"; then
    echo "test: editnav $en_mode page down PPM unchanged" >&2
    exit 1
  fi
  if cmp -s "$EN_MODE_STEPS/step-43.ppm" "$EN_MODE_STEPS/step-44.ppm"; then
    echo "test: editnav $en_mode recenter PPM unchanged" >&2
    exit 1
  fi
  cat >"$EN_MODE_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
  node "$AGENT_CLI" --socket "$EN_SOCK" --token-file "$EN_TOKEN" --role command \
    --session "ses_editnav_${en_mode}_quit" <"$EN_MODE_DIR/quit.jsonl" \
    >"$EN_MODE_DIR/quit.out" 2>"$EN_MODE_DIR/quit.err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || { echo "test: editnav $en_mode quit rc=$rc" >&2; exit 1; }
  echo "test: PASS editnav $en_mode editable page-follow/goal/recenter/non-editor + PPM"
done

# Native core-buffer editable page navigation + recenter via slice core
# send-key path: point follows the viewport, goal column preserved, clamping,
# C-l recenter centers/clamps without changing point offset, additive logs/PPM.
CORE_PAGE_TEXT=""
i=1
while [ "$i" -le 100 ]; do
  CORE_PAGE_TEXT="${CORE_PAGE_TEXT}line $i
"
  i=$((i + 1))
done
run_core_page() {
  core_name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --text "$CORE_PAGE_TEXT" --exit-after-ready --width 320 --height 200 \
    --ppm "$TMP/core-page-$core_name.ppm" "$@" \
    >"$TMP/core-page-$core_name.out" 2>"$TMP/core-page-$core_name.err"
  core_rc=$?
  set -e
  if [ "$core_rc" -ne 0 ]; then
    echo "test: core page $core_name exited $core_rc" >&2
    cat "$TMP/core-page-$core_name.out" "$TMP/core-page-$core_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TMP/core-page-$core_name.err" || {
    echo "test: core page $core_name missing ready stage" >&2
    cat "$TMP/core-page-$core_name.err" >&2 || true
    exit 1
  }
  if grep -q '^info core_error=' "$TMP/core-page-$core_name.out"; then
    echo "test: core page $core_name reported core error" >&2
    grep '^info core_error=' "$TMP/core-page-$core_name.out" >&2 || true
    exit 1
  fi
}
run_core_page down --send-key C-v
CORE_PAGE_ROWS=$(sed -n 's/^info surface=.* rows=\([0-9][0-9]*\) .*$/\1/p' "$TMP/core-page-down.out" | head -1)
CORE_PAGE_WANT=$((CORE_PAGE_ROWS - 1))
[ "$CORE_PAGE_WANT" -ge 1 ] || {
  echo "test: core page rows too small rows=$CORE_PAGE_ROWS" >&2
  exit 1
}
grep -q "^info host_scroll action=down source=key seq=C-v page=$CORE_PAGE_WANT$" "$TMP/core-page-down.out" || {
  echo "test: core page C-v host_scroll missing" >&2
  grep 'host_scroll' "$TMP/core-page-down.out" >&2 || true; exit 1; }
grep -q "^info host_page action=down source=key seq=C-v page=$CORE_PAGE_WANT surface=core from_line=0 to_line=$CORE_PAGE_WANT goal_col=0 .* moved=1 old_first=0 first=$CORE_PAGE_WANT response_ok=1$" "$TMP/core-page-down.out" || {
  echo "test: core page C-v host_page missing/wrong" >&2
  grep 'host_page' "$TMP/core-page-down.out" >&2 || true; exit 1; }
grep -q "^info surface=.*cursor_col=0 cursor_line=$CORE_PAGE_WANT scroll=$CORE_PAGE_WANT scroll_x=0$" "$TMP/core-page-down.out" || {
  echo "test: core page C-v scroll/cursor state wrong" >&2
  grep '^info surface=' "$TMP/core-page-down.out" >&2 || true; exit 1; }
grep -q '^info core input=command command="set-point" ok=1 point=[1-9][0-9]* ' "$TMP/core-page-down.out" || {
  echo "test: core page C-v set-point command missing" >&2
  grep '^info core input=' "$TMP/core-page-down.out" >&2 || true; exit 1; }
run_core_page down2up --send-key C-v --send-key C-v --send-key A-v
grep -q "^info host_scroll action=down source=key seq=C-v page=$CORE_PAGE_WANT$" "$TMP/core-page-down2up.out" || {
  echo "test: core page double down log missing" >&2
  grep 'host_scroll' "$TMP/core-page-down2up.out" >&2 || true; exit 1; }
grep -q "^info host_scroll action=up source=key seq=A-v page=$CORE_PAGE_WANT$" "$TMP/core-page-down2up.out" || {
  echo "test: core page A-v log missing" >&2
  grep 'host_scroll' "$TMP/core-page-down2up.out" >&2 || true; exit 1; }
grep -q "^info host_page action=up source=key seq=A-v page=$CORE_PAGE_WANT surface=core from_line=$((CORE_PAGE_WANT * 2)) to_line=$CORE_PAGE_WANT .* old_first=$((CORE_PAGE_WANT * 2)) first=$CORE_PAGE_WANT response_ok=1$" "$TMP/core-page-down2up.out" || {
  echo "test: core page A-v host_page mismatch" >&2
  grep 'host_page' "$TMP/core-page-down2up.out" >&2 || true; exit 1; }
grep -q "^info surface=.*cursor_col=0 cursor_line=$CORE_PAGE_WANT scroll=$CORE_PAGE_WANT scroll_x=0$" "$TMP/core-page-down2up.out" || {
  echo "test: core page A-v state wrong" >&2
  grep '^info surface=' "$TMP/core-page-down2up.out" >&2 || true; exit 1; }
run_core_page aliases --send-key PageDown --send-key PageUp --send-key PageUp
grep -q "^info host_scroll action=down source=key seq=PageDown page=$CORE_PAGE_WANT$" "$TMP/core-page-aliases.out" || {
  echo "test: core page PageDown alias missing" >&2
  grep 'host_scroll' "$TMP/core-page-aliases.out" >&2 || true; exit 1; }
grep -q "^info host_scroll action=up source=key seq=PageUp page=$CORE_PAGE_WANT$" "$TMP/core-page-aliases.out" || {
  echo "test: core page PageUp alias missing" >&2
  grep 'host_scroll' "$TMP/core-page-aliases.out" >&2 || true; exit 1; }
if [ "$(grep -c "^info host_scroll action=up source=key seq=PageUp page=$CORE_PAGE_WANT$" "$TMP/core-page-aliases.out")" -ne 2 ]; then
  echo "test: core page PageUp clamp repeat missing" >&2
  exit 1
fi
grep -q "^info surface=.*cursor_col=0 cursor_line=0 scroll=0 scroll_x=0$" "$TMP/core-page-aliases.out" || {
  echo "test: core page top clamp state wrong" >&2
  grep '^info surface=' "$TMP/core-page-aliases.out" >&2 || true; exit 1; }
grep -q "^info host_page action=up source=key seq=PageUp page=$CORE_PAGE_WANT surface=core from_line=0 to_line=0 goal_col=0 .* moved=0 old_first=0 first=0 response_ok=1$" "$TMP/core-page-aliases.out" || {
  echo "test: core page PageUp clamp host_page missing" >&2
  grep 'host_page' "$TMP/core-page-aliases.out" >&2 || true; exit 1; }
run_core_page pending --send-key C-x --send-key Page_Down
grep -q "^info host_scroll action=down source=key seq=Page_Down page=$CORE_PAGE_WANT$" "$TMP/core-page-pending.out" || {
  echo "test: core page pending C-x Page_Down missing" >&2
  grep 'host_scroll' "$TMP/core-page-pending.out" >&2 || true; exit 1; }
if grep -q '^info core pending=C-x' "$TMP/core-page-pending.out" && \
   grep -q '^info core input=.*command=".*Page_Down' "$TMP/core-page-pending.out"; then
  echo "test: core page pending prefix swallowed page key" >&2
  exit 1
fi
grep -q "^info surface=.*cursor_col=0 cursor_line=$CORE_PAGE_WANT scroll=$CORE_PAGE_WANT scroll_x=0$" "$TMP/core-page-pending.out" || {
  echo "test: core page pending Page_Down state wrong" >&2
  grep '^info surface=' "$TMP/core-page-pending.out" >&2 || true; exit 1; }

CORE_GOAL_TEXT=""
i=1
while [ "$i" -le 100 ]; do
  CORE_GOAL_TEXT="${CORE_GOAL_TEXT}abcdefgh
"
  i=$((i + 1))
done
run_core_goal() {
  core_name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --text "$CORE_GOAL_TEXT" --exit-after-ready --width 320 --height 200 \
    --ppm "$TMP/core-goal-$core_name.ppm" "$@" \
    >"$TMP/core-goal-$core_name.out" 2>"$TMP/core-goal-$core_name.err"
  core_rc=$?
  set -e
  if [ "$core_rc" -ne 0 ]; then
    echo "test: core goal $core_name exited $core_rc" >&2
    cat "$TMP/core-goal-$core_name.out" "$TMP/core-goal-$core_name.err" >&2 || true
    exit 1
  fi
  grep -q '^info core_error=' "$TMP/core-goal-$core_name.out" && {
    echo "test: core goal $core_name reported error" >&2
    grep '^info core_error=' "$TMP/core-goal-$core_name.out" >&2 || true
    exit 1
  }
  return 0
}
CORE_GOAL_OFF=$((CORE_PAGE_WANT * 9 + 4))
run_core_goal down --send-key C-f --send-key C-f --send-key C-f --send-key C-f --send-key C-v
grep -q "^info host_page action=down source=key seq=C-v page=$CORE_PAGE_WANT surface=core from_line=0 to_line=$CORE_PAGE_WANT goal_col=4 point_offset=$CORE_GOAL_OFF moved=1 old_first=0 first=$CORE_PAGE_WANT response_ok=1$" "$TMP/core-goal-down.out" || {
  echo "test: core goal page down host_page mismatch" >&2
  grep 'host_page' "$TMP/core-goal-down.out" >&2 || true; exit 1; }
grep -q "^info surface=.*cursor_col=4 cursor_line=$CORE_PAGE_WANT scroll=$CORE_PAGE_WANT scroll_x=0$" "$TMP/core-goal-down.out" || {
  echo "test: core goal page down state wrong" >&2
  grep '^info surface=' "$TMP/core-goal-down.out" >&2 || true; exit 1; }
grep -q "^info core input=command command=\"set-point\" ok=1 point=$CORE_GOAL_OFF " "$TMP/core-goal-down.out" || {
  echo "test: core goal page down set-point mismatch" >&2
  grep '^info core input=' "$TMP/core-goal-down.out" >&2 || true; exit 1; }
run_core_goal roundtrip --send-key C-f --send-key C-f --send-key C-f --send-key C-f --send-key C-v --send-key A-v
grep -q "^info surface=.*cursor_col=4 cursor_line=0 scroll=0 scroll_x=0$" "$TMP/core-goal-roundtrip.out" || {
  echo "test: core goal page roundtrip state wrong" >&2
  grep '^info surface=' "$TMP/core-goal-roundtrip.out" >&2 || true; exit 1; }
grep -q "^info core input=command command=\"set-point\" ok=1 point=4 " "$TMP/core-goal-roundtrip.out" || {
  echo "test: core goal page up set-point mismatch" >&2
  grep '^info core input=' "$TMP/core-goal-roundtrip.out" >&2 || true; exit 1; }
run_core_page recstart --send-key C-l
CORE_REC_TARGET=$((CORE_PAGE_ROWS / 2))
CORE_REC_MID=$((CORE_PAGE_WANT - CORE_REC_TARGET))
[ "$CORE_REC_MID" -ge 0 ] || CORE_REC_MID=0
grep -q "^info host_recenter source=key seq=C-l mode=core editable=1 line=0 rows=$CORE_PAGE_ROWS old_first=0 first=0 moved=0 point_offset=0 result=ok$" "$TMP/core-page-recstart.out" || {
  echo "test: core recenter start log/state missing" >&2
  grep 'host_recenter' "$TMP/core-page-recstart.out" >&2 || true; exit 1; }
grep -q "^info surface=.*cursor_col=0 cursor_line=0 scroll=0 scroll_x=0$" "$TMP/core-page-recstart.out" || {
  echo "test: core recenter start state wrong" >&2
  grep '^info surface=' "$TMP/core-page-recstart.out" >&2 || true; exit 1; }
run_core_page recmid --send-key C-v --send-key C-l
CORE_REC_MID_OFF=$(sed -n 's/^info core input=command command="set-point" ok=1 point=\([0-9][0-9]*\) .*/\1/p' "$TMP/core-page-recmid.out" | head -1)
grep -q "^info host_recenter source=key seq=C-l mode=core editable=1 line=$CORE_PAGE_WANT rows=$CORE_PAGE_ROWS old_first=$CORE_PAGE_WANT first=$CORE_REC_MID moved=1 point_offset=$CORE_REC_MID_OFF result=ok$" "$TMP/core-page-recmid.out" || {
  echo "test: core recenter mid log/state missing" >&2
  grep 'host_recenter' "$TMP/core-page-recmid.out" >&2 || true
  grep '^info surface=' "$TMP/core-page-recmid.out" >&2 || true; exit 1; }
grep -q "^info surface=.*cursor_col=0 cursor_line=$CORE_PAGE_WANT scroll=$CORE_REC_MID scroll_x=0$" "$TMP/core-page-recmid.out" || {
  echo "test: core recenter mid state wrong" >&2
  grep '^info surface=' "$TMP/core-page-recmid.out" >&2 || true; exit 1; }
if [ "$(grep -c '^info core input=command command="set-point"' "$TMP/core-page-recmid.out")" -ne 1 ]; then
  echo "test: core recenter changed point or sent extra set-point" >&2
  grep '^info core input=' "$TMP/core-page-recmid.out" >&2 || true; exit 1
fi
CORE_END_ARGS=""
i=1
while [ "$i" -le 20 ]; do
  CORE_END_ARGS="$CORE_END_ARGS --send-key C-v"
  i=$((i + 1))
done
set -- $CORE_END_ARGS
run_core_page recend "$@" --send-key C-l
CORE_REC_END=$((101 - CORE_PAGE_ROWS))
[ "$CORE_REC_END" -ge 0 ] || CORE_REC_END=0
CORE_LAST_OFF=$(sed -n 's/^info core input=command command="set-point" ok=1 point=\([0-9][0-9]*\) .*/\1/p' "$TMP/core-page-recend.out" | tail -1)
grep -q "^info host_recenter source=key seq=C-l mode=core editable=1 line=100 rows=$CORE_PAGE_ROWS old_first=$CORE_REC_END first=$CORE_REC_END moved=0 point_offset=$CORE_LAST_OFF result=ok$" "$TMP/core-page-recend.out" || {
  echo "test: core recenter end clamp log/state missing" >&2
  grep 'host_recenter' "$TMP/core-page-recend.out" >&2 || true
  grep '^info surface=' "$TMP/core-page-recend.out" >&2 || true; exit 1; }
grep -q "^info surface=.*cursor_col=0 cursor_line=100 scroll=$CORE_REC_END scroll_x=0$" "$TMP/core-page-recend.out" || {
  echo "test: core recenter end clamp state wrong" >&2
  grep '^info surface=' "$TMP/core-page-recend.out" >&2 || true; exit 1; }

for core_page_ppm in down down2up aliases pending recstart recmid recend; do
  check_ppm_ink "$TMP/core-page-$core_page_ppm.ppm" 320 200 100
done
for core_goal_ppm in down roundtrip; do
  check_ppm_ink "$TMP/core-goal-$core_goal_ppm.ppm" 320 200 100
done
if cmp -s "$TMP/core-page-down.ppm" "$TMP/core-page-aliases.ppm"; then
  echo "test: core page down vs clamped top PPM unchanged" >&2
  exit 1
fi
if cmp -s "$TMP/core-page-down.ppm" "$TMP/core-page-recmid.ppm"; then
  echo "test: core recenter mid PPM unchanged" >&2
  exit 1
fi
echo "test: PASS native core editable page-follow/goal/clamp/recenter keys/commands/PPM under Weston"

# Native core-buffer selection highlight (C-space mark .. point) via PPM
# selection background pixels; unselected buffer has none.
CORE_SEL_TEXT="alpha beta gamma
second line
third line
"
run_core_sel() {
  sel_name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --text "$CORE_SEL_TEXT" --exit-after-ready --width 320 --height 200 \
    --ppm "$TMP/core-sel-$sel_name.ppm" "$@" \
    >"$TMP/core-sel-$sel_name.out" 2>"$TMP/core-sel-$sel_name.err"
  sel_rc=$?
  set -e
  if [ "$sel_rc" -ne 0 ]; then
    echo "test: core selection $sel_name exited $sel_rc" >&2
    cat "$TMP/core-sel-$sel_name.out" "$TMP/core-sel-$sel_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TMP/core-sel-$sel_name.err" || {
    echo "test: core selection $sel_name missing ready stage" >&2
    exit 1
  }
}
run_core_sel none
run_core_sel active --send-key C-space --send-key C-f --send-key C-f \
  --send-key C-f --send-key C-f --send-key C-f
run_core_sel cleared --send-key C-space --send-key C-f --send-key C-f \
  --send-key C-f --send-key C-f --send-key C-f --send-key C-space
run_core_sel copied --send-key C-space --send-key C-f --send-key C-f \
  --send-key C-f --send-key C-f --send-key C-f --send-key A-w
if cmp -s "$TMP/core-sel-none.ppm" "$TMP/core-sel-active.ppm"; then
  echo "test: core selection PPM unchanged after marking region" >&2
  exit 1
fi
grep -q '^info core input=key command="copy" ok=1 point=5 echo="" prompt_active=0$' \
  "$TMP/core-sel-copied.out" || {
  echo "test: core A-w copy log missing" >&2
  grep '^info core input' "$TMP/core-sel-copied.out" >&2 || true
  exit 1
}
node - "$TMP/core-sel-none.ppm" "$TMP/core-sel-active.ppm" \
  "$TMP/core-sel-cleared.ppm" "$TMP/core-sel-copied.ppm" <<'NODE'
const fs = require('fs')
function countColor(file, r, g, b) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (buf[pos] <= 32) pos++
    const s = pos
    while (buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  tok(); tok(); tok(); tok()
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2
  else pos++
  let n = 0
  for (let i = pos; i + 2 < buf.length; i += 3)
    if (buf[i] === r && buf[i + 1] === g && buf[i + 2] === b) n++
  return n
}
const none = countColor(process.argv[2], 8, 62, 85)
const active = countColor(process.argv[3], 8, 62, 85)
const cleared = countColor(process.argv[4], 8, 62, 85)
const copied = countColor(process.argv[5], 8, 62, 85)
if (!(active > none + 50)) {
  console.error('test: core selection highlight pixels missing active=' + active + ' none=' + none)
  process.exit(1)
}
if (cleared >= active) {
  console.error('test: core selection highlight did not clear active=' + active + ' cleared=' + cleared)
  process.exit(1)
}
if (!(copied < active - 50)) {
  console.error('test: core A-w copy did not clear selection active=' + active + ' copied=' + copied)
  process.exit(1)
}
console.log('  core selection highlight pixels active=' + active + ' none=' + none + ' cleared=' + cleared + ' copied=' + copied + ' PASS')
NODE
for core_sel_ppm in none active cleared copied; do
  check_ppm_ink "$TMP/core-sel-$core_sel_ppm.ppm" 320 200 100
done
echo "test: PASS native core selection highlight/clear/copy PPM under Weston"

# Native Dir page keys move the point, Dir click targets (mark tick, mode
# chmod prompt, name open), and Trich-style vertical scrollbar gutter drawing.
M7SB_DIR="$TMP/m7sb"
M7SB_RUNTIME="$M7SB_DIR/runtime"
M7SB_WORK="$M7SB_DIR/work"
M7SB_SOCK="$M7SB_RUNTIME/context.sock"
M7SB_TOKEN="$M7SB_RUNTIME/token"
M7SB_STEPS="$M7SB_DIR/steps"
mkdir -p "$M7SB_RUNTIME" "$M7SB_WORK/sub" "$M7SB_STEPS"
chmod 700 "$M7SB_RUNTIME"
printf 'package parser\n' >"$M7SB_WORK/parser.go"
printf 'notes\n' >"$M7SB_WORK/notes.txt"
i=1
while [ "$i" -le 24 ]; do
  printf 'file %s\n' "$i" >"$M7SB_WORK/f$(printf '%02d' "$i").txt"
  i=$((i + 1))
done
"$GO_WRAPPER" --service socket --runtime-dir "$M7SB_RUNTIME" \
  --work "$M7SB_WORK" --context-id ctx-host-m7sb --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$M7SB_DIR/svc.out" 2>"$M7SB_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7SB_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-SB service exited early" >&2
    cat "$M7SB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7SB_SOCK" ] || {
  echo "test: M7-SB service socket missing" >&2
  cat "$M7SB_DIR/svc.err" >&2 || true
  exit 1
}
M7SB_TOKEN_VALUE=$(cat "$M7SB_TOKEN")
cat >"$M7SB_DIR/script.txt" <<'EOF'
open-dir .
dir select 1
key Page_Down
key Page_Up
click active 2 0
click active 2 2
key Escape
click active 2 55
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$M7SB_SOCK" --token-file "$M7SB_TOKEN" --role edit \
  --exit-after-ready --script "$M7SB_DIR/script.txt" \
  --ppm-step-dir "$M7SB_STEPS" \
  --ppm "$M7SB_DIR/m7sb.ppm" --width 800 --height 400 \
  >"$M7SB_DIR/run.out" 2>"$M7SB_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-SB host exited $rc" >&2
  cat "$M7SB_DIR/run.out" "$M7SB_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^info host_dir_page action=down source=key seq=Page_Down page=[1-9]' "$M7SB_DIR/run.out" || {
  echo "test: Dir Page_Down point move log missing" >&2
  grep 'host_dir_page\|window_request .*op=dir' "$M7SB_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_dir_page action=up source=key seq=Page_Up page=[1-9]' "$M7SB_DIR/run.out" || {
  echo "test: Dir Page_Up point move log missing" >&2
  exit 1
}
grep -q '^info window_request .*op=dir .*"action":"move","delta":[1-9]' "$M7SB_DIR/run.out" || {
  echo "test: Dir page move request missing" >&2
  exit 1
}
grep -q '^info dir_click action=mark source=pointer .*col=0' "$M7SB_DIR/run.out" || {
  echo "test: Dir mark tick click missing" >&2
  grep 'dir_click' "$M7SB_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=dir .*"action":"mark".*"path":' "$M7SB_DIR/run.out" || {
  echo "test: Dir mark tick click request missing" >&2
  exit 1
}
grep -q '^info dir_click action=chmod source=pointer .*col=2' "$M7SB_DIR/run.out" || {
  echo "test: Dir mode click missing" >&2
  grep 'dir_click' "$M7SB_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=dir-chmod ' "$M7SB_DIR/run.out" || {
  echo "test: Dir mode click did not open chmod prompt" >&2
  grep 'host_prompt' "$M7SB_DIR/run.out" | tail -5 >&2 || true
  exit 1
}
grep -q '^info dir_click action=open source=pointer .*col=55' "$M7SB_DIR/run.out" || {
  echo "test: Dir row/name click missing" >&2
  grep 'dir_click' "$M7SB_DIR/run.out" >&2 || true
  exit 1
}
grep -q '"action":"open","replace":true' "$M7SB_DIR/run.out" || {
  echo "test: Dir row/name click did not open entry" >&2
  grep 'window_request .*op=dir' "$M7SB_DIR/run.out" | tail -5 >&2 || true
  exit 1
}
node - "$M7SB_DIR/steps/step-03.ppm" <<'NODE'
const fs = require('fs')
const buf = fs.readFileSync(process.argv[2])
let pos = 0
function tok() {
  while (buf[pos] <= 32) pos++
  const s = pos
  while (buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
tok()
const w = Number(tok()), h = Number(tok())
tok(); tok()
let gutter = 0
for (let y = 0; y < h; y++) {
  for (let x = w - 14; x < w; x++) {
    const i = pos + (y * w + x) * 3
    if (buf[i] === 21 && buf[i + 1] === 65 && buf[i + 2] === 75) gutter++
  }
}
if (!(gutter > 500)) {
  console.error('test: vertical scrollbar gutter pixels missing count=' + gutter)
  process.exit(1)
}
console.log('  Dir scrollbar gutter pixels=' + gutter + ' PASS')
NODE
check_ppm_ink "$M7SB_DIR/m7sb.ppm" 800 400 100
if grep -Fq "$M7SB_TOKEN_VALUE" "$M7SB_DIR"/run.out "$M7SB_DIR"/run.err "$M7SB_DIR"/svc.out "$M7SB_DIR"/svc.err; then
  echo "test: M7-SB capability token leaked" >&2
  exit 1
fi
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS native Dir page-point/click targets/scrollbar gutter under Weston"

