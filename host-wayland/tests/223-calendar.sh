#!/bin/sh
# weight: 4200
# Todo 220: native host Calendar utility view + top-bar Calendar icon.
# Covers command open/reuse/focus/close/bury/q/Esc, three-month vs full-year
# y/3 toggles, Monday-first weekdays/leading blanks/day counts/year rollover/
# leap day via the bounded TRICH_CALENDAR_DATE test hook, today highlight
# palette colors, scroll/page/Home/End keys, top-bar icon presence/geometry/
# click/hover/cursor, core+service split/focus lifecycle, palette themes,
# narrow/tiny/scale2 PPMs, partial/full redraw parity, and safe logs/redaction.
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/calendar220"
mkdir -p "$D"
TOKEN="CALENDAR_SECRET_220_VALUE"
SECRET="CALENDAR_FILE_SECRET_220"

fail() { echo "test: 220 calendar $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
has_fixed() { grep -qF -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }
not_fixed() { if grep -qF -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

start_service() {
  name=$1
  d="$D/$name"
  mkdir -p "$d/runtime" "$d/work" "$d/steps"
  chmod 700 "$d/runtime"
  printf 'alpha %s TOKEN=%s\n' "$SECRET" "$TOKEN" >"$d/work/a.txt"
  printf 'beta\n' >"$d/work/b.txt"
  : >"$d/opencode.events.jsonl"
  "$GO_WRAPPER" --service socket --runtime-dir "$d/runtime" \
    --work "$d/work" --context-id "ctx-220-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$d/opencode.events.jsonl" \
    >"$d/svc.out" 2>"$d/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || {
      echo "test: 220 service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    }
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 220 service $name socket missing" >&2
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

# run_service name date script width height theme [extra args...]
run_service() {
  name=$1; date=$2; script=$3; width=$4; height=$5; theme=$6
  shift 6
  d="$D/$name"
  start_service "$name"
  set +e
  if [ -n "$date" ]; then
    TRICH_CALENDAR_DATE="$date" XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
      --socket "$d/runtime/context.sock" --token-file "$d/runtime/token" \
      --role edit --exit-after-ready --script "$script" \
      --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
      --width "$width" --height "$height" --theme "$theme" "$@" \
      >"$d/host.out" 2>"$d/host.err"
  else
    env -u TRICH_CALENDAR_DATE XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
      --socket "$d/runtime/context.sock" --token-file "$d/runtime/token" \
      --role edit --exit-after-ready --script "$script" \
      --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
      --width "$width" --height "$height" --theme "$theme" "$@" \
      >"$d/host.out" 2>"$d/host.err"
  fi
  rc=$?
  set -e
  stop_service
  if [ "$rc" -ne 0 ]; then
    echo "test: 220 service host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 220 service host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$d/host.out"; then
    echo "test: 220 service host $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$d/host.out" >&2 || true
    exit 1
  fi
}

# run_core name date script width height theme [extra args...]
run_core() {
  name=$1; date=$2; script=$3; width=$4; height=$5; theme=$6
  shift 6
  d="$D/$name"
  mkdir -p "$d/steps"
  set +e
  if [ -n "$date" ]; then
    TRICH_CALENDAR_DATE="$date" XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY="${WL_DISPLAY:-wayland-test}" timeout 55 "$BIN" \
      --exit-after-ready --text "core 220 calendar" \
      --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
      --width "$width" --height "$height" --theme "$theme" "$@" \
      >"$d/host.out" 2>"$d/host.err"
  else
    env -u TRICH_CALENDAR_DATE XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY="${WL_DISPLAY:-wayland-test}" timeout 55 "$BIN" \
      --exit-after-ready --text "core 220 calendar" \
      --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
      --width "$width" --height "$height" --theme "$theme" "$@" \
      >"$d/host.out" 2>"$d/host.err"
  fi
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 220 core host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 220 core host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

check_ppm_dims() {
  node - "$1" "$2" "$3" <<'NODE'
const Fs = require('fs')
const b = Fs.readFileSync(process.argv[2])
let i = 0
const tok = []
while (tok.length < 4) {
  while (i < b.length && /\s/.test(String.fromCharCode(b[i]))) i++
  let s = ''
  while (i < b.length && !/\s/.test(String.fromCharCode(b[i]))) s += String.fromCharCode(b[i++])
  tok.push(s)
}
if (tok[0] !== 'P6' || Number(tok[1]) !== Number(process.argv[3]) ||
    Number(tok[2]) !== Number(process.argv[4])) {
  console.error('test: 220 bad PPM dims ' + tok.slice(0, 3).join(' ') + ' expected ' + process.argv[3] + 'x' + process.argv[4])
  process.exit(1)
}
NODE
}

check_safe_logs() {
  node - "$1" "$TOKEN" "$SECRET" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const token = process.argv[3]
const secret = process.argv[4] || ''
for (const line of lines) {
  if (!/^info (calendar|calendar_|host_status|host_modeline|host_command |host_cursor )/.test(line)) continue
  if (line.includes(token) || (secret && line.includes(secret))) {
    console.error('test: 220 token/secret leaked in calendar/status log: ' + line)
    process.exit(1)
  }
  for (const b of Buffer.from(line, 'utf8')) {
    if (b < 0x20 || b === 0x7f) {
      console.error('test: 220 raw control byte in calendar/status log: ' + JSON.stringify(line))
      process.exit(1)
    }
  }
}
NODE
}

check_no_token_ppm() {
  if grep -aFq -- "$TOKEN" "$1"; then
    fail "token leaked into PPM $1"
  fi
  if grep -aFq -- "$SECRET" "$1"; then
    fail "file secret leaked into PPM $1"
  fi
}

step_idx() {
  awk -v pat="$1" -v want="${2:-1}" '$0 ~ pat { c++; if (c == want) { print NR; exit } }' "$3"
}

ppm_for_step() {
  sed -n "s/^info script_ppm step=$1 path=//p" "$2" | head -1
}

# =========================================================================
# A. Service context: top-bar icon pointer/click/hover, command open/reuse,
#    focus/split/bury/close, no service mutation, safe logs/PPM.
# =========================================================================
S="$D/scripts"
mkdir -p "$S"
cat >"$S/svc.txt" <<'SCRIPT'
open-file a.txt 1 1
pointer-enter 300 12
pointer-move 658 12
pointer-move 300 12
pointer-move 658 12
click-at 658 12
calendar status
command run calendar
calendar status
calendar bury
calendar status
calendar open
calendar status
command run frame split
calendar status
focus view-0
calendar status
command run calendar
calendar status
focus view-1
calendar status
command run calendar
calendar status
calendar close
calendar status
click-control calendar
calendar status
key Escape
calendar status
SCRIPT
run_service svc 2026-03-28 "$S/svc.txt" 800 400 dark
M="$D/svc/host.out"
[ "$(cat "$D/svc/work/a.txt")" = "alpha $SECRET TOKEN=$TOKEN" ] || fail "svc a.txt mutated"
check_safe_logs "$M"
not_re "$M" '^info service_response .*ok=0' "svc no service error"
not_re "$M" '^info apply ' "svc calendar read-only no apply"

# Top-bar icon pointer/cursor/click metadata.
has_re "$M" '^info host_cursor kind=pointer ' "top-bar calendar hover cursor pointer"
has_re "$M" '^info host_cursor kind=default ' "top-bar calendar hover-off default cursor"
has_re "$M" '^info calendar_control action=open source=pointer ok=1 x=647\.00 y=3\.00 w=22\.00 h=18\.00$' "calendar top-bar control click log geometry"
has_re "$M" '^info host_command kind=execute command="calendar" source=pointer context=service ok=1 result=ok' "calendar top-bar click command"
has_re "$M" '^info calendar_open ok=1 active=1 pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 source=pointer no_mutation=1$' "calendar opens from top-bar click"

# Command reuse/bury/reopen/focus/split/close/click-control/Escape.
has_re "$M" '^info calendar_open ok=1 active=1 pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=0 reused=1 refreshed=1 source=direct no_mutation=1$' "calendar command reuse/focus existing"
has_re "$M" '^info host_modeline surface=calendar .* mode_key=calendar mode_name=Calendar lang=- icon=text icon_kind=badge modified=0 disk=0 .* label="Calendar" dir="" ' "calendar modeline"
has_re "$M" '^info host_status text="Calendar  March 2026" theme=dark$' "calendar status text"
has_re "$M" '^info calendar_close action=bury pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 lines=[0-9]+ scroll=0 generation=0 source=script$' "calendar script bury"
has_re "$M" '^info calendar_status active=0 pane= mode_key=calendar view=three months=3 year=0 month=0 day=0 date_source=none lines=0 scroll=0 rows=[0-9]+ generation=0 source=script$' "calendar status after bury"
has_re "$M" '^info calendar_open ok=1 active=1 pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=0 reused=1 refreshed=0 source=script no_mutation=1$' "calendar reopen after bury preserves state"
has_re "$M" '^info calendar_status active=1 pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=0 source=script$' "calendar active status after reopen"
has_re "$M" '^info calendar_layout view=three pane=pane-[0-9]+ .* month_cols=1 ' "calendar split pane reflow one column"
has_re "$M" '^info host_status text="Calendar  March 2026" theme=dark$' "calendar split focused status"
has_re "$M" '^info calendar_open ok=1 active=1 pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=0 reused=1 refreshed=1 source=direct no_mutation=1$' "calendar command in other pane focuses/reuses existing"
has_re "$M" '^info calendar_close action=close pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 lines=[0-9]+ scroll=0 generation=0 source=script$' "calendar script close"
has_re "$M" '^info calendar_control action=open source=pointer ok=1 x=647\.00 y=3\.00 w=22\.00 h=18\.00$' "calendar click-control invokes top-bar action"
has_re "$M" '^info calendar_close action=close pane=pane-[0-9]+ mode_key=calendar view=three months=3 year=2026 month=3 day=28 lines=[0-9]+ scroll=0 generation=0 source=key$' "calendar Escape closes"

# Service request ops: only explicit open-file/split/focus, no mutation from calendar.
node - "$M" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const ops = []
for (const line of lines) {
  if (!line.startsWith('info window_request ')) continue
  const m = line.match(/ op=([^ ]+) /)
  ops.push(m ? m[1] : '')
}
const allowed = new Set(['open-file', 'pane', 'focus'])
const bad = ops.filter(op => !allowed.has(op))
if (bad.length) {
  console.error('test: 220 calendar sent unexpected service ops: ' + JSON.stringify(bad))
  process.exit(1)
}
if (!ops.includes('open-file') || !ops.includes('pane') || !ops.includes('focus')) {
  console.error('test: 220 service script missing expected baseline ops: ' + JSON.stringify(ops))
  process.exit(1)
}
// Calendar opens/reuses target distinct panes after split/focus retargeting.
const opens = lines.filter(l => l.startsWith('info calendar_open '))
const panes = new Set(opens.map(l => (l.match(/ pane=([^ ]+)/) || [])[1]).filter(Boolean))
if (opens.length < 5 || panes.size < 2) {
  console.error('test: 220 calendar open/focus panes not distinct: ' + JSON.stringify([...panes]))
  process.exit(1)
}
// Focus away from the calendar pane restores a non-Calendar status line.
if (!lines.some(l => l.startsWith('info host_status text="') &&
                      !l.includes('text="Calendar  '))) {
  console.error('test: 220 focus-away status never restored')
  process.exit(1)
}
NODE

# Top-bar icon PPM presence/hover geometry.
node - "$M" "$D/svc" <<'NODE'
const Fs = require('fs')
const path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad PPM max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function countColor(im, c, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++)
    if (eq(px(im, x, y), c)) n++
  return n
}
const vp = (lines.find(l => l.startsWith('info viewport ')) || '')
const scale = Number(vp.match(/ scale=(\d+)/)?.[1] || 1)
const final = readPPM(path.join(dir, 'final.ppm'))
const ink = countColor(final, [0x93, 0xa1, 0xa1], 647 * scale, 3 * scale, 669 * scale, 21 * scale)
if (ink < 8) {
  console.error('test: 220 top-bar calendar icon ink missing: ' + ink)
  process.exit(1)
}
const stepHover = readPPM(path.join(dir, 'steps', 'step-03.ppm'))
const stepOff = readPPM(path.join(dir, 'steps', 'step-04.ppm'))
if (Fs.readFileSync(path.join(dir, 'steps', 'step-03.ppm'))
    .equals(Fs.readFileSync(path.join(dir, 'steps', 'step-04.ppm')))) {
  console.error('test: 220 calendar hover PPM unchanged')
  process.exit(1)
}
if (!eq(px(stepHover, 647 * scale, 4 * scale), [0x00, 0x2b, 0x36])) {
  console.error('test: 220 calendar hover background missing: ' + px(stepHover, 647 * scale, 4 * scale))
  process.exit(1)
}
if (!eq(px(stepOff, 647 * scale, 4 * scale), [0x15, 0x41, 0x4b])) {
  console.error('test: 220 calendar non-hover background wrong: ' + px(stepOff, 647 * scale, 4 * scale))
  process.exit(1)
}
NODE

# Step PPM evidence for service calendar (opened, year, scrolled) + token check.
for p in "$D/svc/steps/step-06.ppm" "$D/svc/final.ppm"; do
  [ -f "$p" ] || fail "missing service PPM $p"
  check_ppm_dims "$p" 800 400
  check_ppm_ink "$p" 800 400 100
  check_no_token_ppm "$p"
done

# =========================================================================
# B. Core deterministic date/keys/scroll/reuse/close + command metadata.
# =========================================================================
cat >"$S/jan.txt" <<'SCRIPT'
command run calendar
calendar status
key y
calendar status
key 3
calendar status
key g
calendar status
command run refresh
command run year
command run three
key Down
key Up
key End
key Home
key Page_Down
key Page_Up
key Space
key Backspace
calendar status
key q
calendar status
calendar open
calendar status
key Escape
calendar status
command run year
command run three
command list
SCRIPT
run_core jan 2026-01-15 "$S/jan.txt" 800 240 dark
J="$D/jan/host.out"
check_safe_logs "$J"
not_re "$J" '^info apply ' "jan core read-only no apply"
has_re "$J" '^info calendar_open ok=1 active=1 pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env env_override=valid lines=12 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 source=direct no_mutation=1$' "jan initial open"
has_fixed "$J" 'info calendar_date source=env env_override=valid year=2026 month=1 day=15 weekday=3 source_event=direct' "jan date log"
has_fixed "$J" 'info calendar_month view=three index=0 year=2025 month=12 name="December" days=31 first_weekday=0 rows=5 today_day=0 source=direct' "jan prev Dec rollover"
has_fixed "$J" 'info calendar_month view=three index=1 year=2026 month=1 name="January" days=31 first_weekday=3 rows=5 today_day=15 source=direct' "jan current Jan today"
has_fixed "$J" 'info calendar_dows view=three index=1 dows="MTWTFSS" leading_blanks=3 trailing_blanks=1 source=direct' "jan Monday-first Jan dows/leading blanks"
has_fixed "$J" 'info calendar_dows view=three index=0 dows="MTWTFSS" leading_blanks=0 trailing_blanks=4 source=direct' "jan prev Dec leading blanks"
has_fixed "$J" 'info calendar_month view=three index=2 year=2026 month=2 name="February" days=28 first_weekday=6 rows=5 today_day=0 source=direct' "jan next Feb"
has_re "$J" '^info calendar_toggle action=year pane= mode_key=calendar view=year months=12 year=2026 month=1 day=15 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=1 source=key no_mutation=1$' "jan y year toggle"
has_re "$J" '^info host_command kind=execute command="year" source=key context=core ok=1 result=ok' "year command via y"
has_fixed "$J" 'info calendar_month view=year index=0 year=2026 month=1 name="January" days=31 first_weekday=3 rows=5 today_day=15 source=key' "year view Jan"
has_fixed "$J" 'info calendar_month view=year index=1 year=2026 month=2 name="February" days=28 first_weekday=6 rows=5 today_day=0 source=key' "year view Feb"
has_fixed "$J" 'info calendar_month view=year index=7 year=2026 month=8 name="August" days=31 first_weekday=5 rows=6 today_day=0 source=key' "year view Aug six rows"
has_fixed "$J" 'info calendar_month view=year index=11 year=2026 month=12 name="December" days=31 first_weekday=1 rows=5 today_day=0 source=key' "year view Dec"
node - "$J" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const yearKey = lines.filter(l => l.startsWith('info calendar_month view=year ') &&
                                  l.endsWith(' source=key'))
const yearDirect = lines.filter(l => l.startsWith('info calendar_month view=year ') &&
                                     l.endsWith(' source=direct'))
if (yearKey.length !== 12 || yearDirect.length !== 12) {
  console.error('test: 220 year month counts=' + yearKey.length + '/' +
                yearDirect.length + ' expected 12/12')
  process.exit(1)
}
const y = lines.find(l => l.startsWith('info calendar_toggle action=year '))
if (!y.includes('generation=1 ')) { console.error('test: 220 year generation'); process.exit(1) }
NODE
has_re "$J" '^info calendar_toggle action=three pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env env_override=valid lines=12 scroll=0 rows=[0-9]+ generation=2 source=key no_mutation=1$' "jan 3 three toggle"
has_re "$J" '^info host_command kind=execute command="three" source=key context=core ok=1 result=ok' "three command via 3"
has_re "$J" '^info host_command kind=execute command="refresh" source=key context=core ok=1 result=ok' "g refresh command"
has_re "$J" '^info calendar_refresh ok=1 pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env env_override=valid lines=12 scroll=0 rows=[0-9]+ generation=3 cache=killed rebuilt=1 source=key no_mutation=1$' "g refresh log"
has_re "$J" '^info calendar_refresh ok=1 pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env env_override=valid lines=12 scroll=0 rows=[0-9]+ generation=4 cache=killed rebuilt=1 source=direct no_mutation=1$' "refresh command log"
has_re "$J" '^info calendar_toggle action=year pane= mode_key=calendar view=year months=12 year=2026 month=1 day=15 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=5 source=direct no_mutation=1$' "direct year command"
has_re "$J" '^info calendar_toggle action=three pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env env_override=valid lines=12 scroll=0 rows=[0-9]+ generation=6 source=direct no_mutation=1$' "direct three command"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=1 lines=12 scroll=1 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "Down scroll"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=-1 lines=12 scroll=0 old_scroll=1 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "Up scroll"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=2147483647 lines=12 scroll=2 old_scroll=0 rows=[0-9]+ max_scroll=2 moved=1 source=key no_mutation=1$' "End scroll"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=-2147483647 lines=12 scroll=0 old_scroll=2 rows=[0-9]+ max_scroll=2 moved=1 source=key no_mutation=1$' "Home scroll"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=9 lines=12 scroll=2 old_scroll=0 rows=10 max_scroll=2 moved=1 source=key no_mutation=1$' "Page_Down scroll delta 9"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=-9 lines=12 scroll=0 old_scroll=2 rows=10 max_scroll=2 moved=1 source=key no_mutation=1$' "Page_Up scroll delta -9"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=9 lines=12 scroll=2 old_scroll=0 rows=10 max_scroll=2 moved=1 source=key no_mutation=1$' "Space page scroll"
has_re "$J" '^info calendar_scroll action=scroll pane= mode_key=calendar view=three delta=-9 lines=12 scroll=0 old_scroll=2 rows=10 max_scroll=2 moved=1 source=key no_mutation=1$' "Backspace page scroll"
has_re "$J" '^info calendar_close action=bury pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 lines=12 scroll=0 generation=6 source=key$' "q bury preserves state"
has_re "$J" '^info calendar_status active=0 pane= mode_key=calendar view=three months=3 year=0 month=0 day=0 date_source=none lines=0 scroll=0 rows=[0-9]+ generation=0 source=script$' "status after bury"
has_re "$J" '^info calendar_open ok=1 active=1 pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env env_override=valid lines=12 scroll=0 rows=[0-9]+ generation=6 reused=1 refreshed=0 source=script no_mutation=1$' "reopen after bury reuses state"
has_re "$J" '^info calendar_close action=close pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 lines=12 scroll=0 generation=6 source=key$' "Escape close"
has_re "$J" '^info calendar_status active=0 pane= mode_key=calendar view=three months=3 year=0 month=0 day=0 date_source=none lines=0 scroll=0 rows=[0-9]+ generation=0 source=script$' "status after close"
has_re "$J" '^info host_command kind=execute command="year" source=direct context=core ok=0 result=noop' "year closed noop"
has_re "$J" '^info host_command kind=execute command="three" source=direct context=core ok=0 result=noop' "three closed noop"
has_re "$J" '^info host_command_list .* name="calendar" key="" contexts=service,core description="Open the Calendar view" modes=global$' "command list calendar"
has_re "$J" '^info host_command_list .* name="year" key="" contexts=service,core description="Show all 12 months in Calendar" modes=global$' "command list year"
has_re "$J" '^info host_command_list .* name="three" key="" contexts=service,core description="Show three months in Calendar" modes=global$' "command list three"

# Today highlight + month band palette PPM probe (Solarized dark).
node - "$J" "$D/jan" <<'NODE'
const Fs = require('fs')
const path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const lay = lines.find(l => l.startsWith('info calendar_layout '))
if (!lay) { console.error('test: 220 missing layout'); process.exit(1) }
function field(l, name) {
  const m = l.match(new RegExp(' ' + name + '=("[^"]*"|[^ ]+)'))
  return m ? m[1].replace(/^"|"$/g, '') : ''
}
const tx = Number(field(lay, 'today_x'))
const ty = Number(field(lay, 'today_y'))
const tw = Number(field(lay, 'today_w'))
const th = Number(field(lay, 'today_h'))
if (!(tw > 0 && th > 0)) { console.error('test: 220 bad today geometry'); process.exit(1) }
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  tok()
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function countColor(im, c, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (px(im, x, y)[0] === c[0] && px(im, x, y)[1] === c[1] &&
          px(im, x, y)[2] === c[2]) n++
  return n
}
const p = path.join(dir, 'steps', 'step-01.ppm')
const im = readPPM(p)
const fill = countColor(im, [0x15, 0x41, 0x4b], tx, ty, tx + tw, ty + th)
const border = countColor(im, [0x85, 0x99, 0x00], tx, ty, tx + tw, ty + th)
const emph = countColor(im, [0xfd, 0xf6, 0xe3], tx, ty, tx + tw, ty + th)
if (fill < Math.floor(tw * th * 0.30)) {
  console.error('test: 220 today fill too small: ' + fill + ' of ' + tw + 'x' + th)
  process.exit(1)
}
if (border < 4) {
  console.error('test: 220 today border missing: ' + border)
  process.exit(1)
}
if (emph < 1) {
  console.error('test: 220 today emph text missing: ' + emph)
  process.exit(1)
}
console.log('  today highlight rect=' + [tx, ty, tw, th].join(',') +
            ' fill=' + fill + ' border=' + border + ' emph=' + emph + ' PASS')
NODE

# PPM evidence for jan steps: default vs year vs scrolled.
idx_default=$(step_idx '^command run calendar$' 1 "$S/jan.txt")
idx_year=$(step_idx '^key y$' 1 "$S/jan.txt")
idx_scroll=$(step_idx '^key End$' 1 "$S/jan.txt")
p_default=$(ppm_for_step "${idx_default:-0}" "$J")
p_year=$(ppm_for_step "${idx_year:-0}" "$J")
p_scroll=$(ppm_for_step "${idx_scroll:-0}" "$J")
for p in "$p_default" "$p_year" "$p_scroll" "$D/jan/final.ppm"; do
  [ -f "$p" ] || fail "missing jan PPM $p"
  check_ppm_dims "$p" 800 240
  check_ppm_ink "$p" 800 240 100
  check_no_token_ppm "$p"
done
if cmp -s "$p_default" "$p_year"; then fail "year view PPM unchanged from three"; fi
if cmp -s "$p_default" "$p_scroll"; then fail "scrolled PPM unchanged from top"; fi

# Partial/full redraw parity.
cat >"$S/parity.txt" <<'SCRIPT'
command run calendar
calendar status
key y
key 3
key End
calendar status
SCRIPT
run_core parity 2026-01-15 "$S/parity.txt" 800 240 dark
run_core parity-full 2026-01-15 "$S/parity.txt" 800 240 dark --full-redraw
if ! cmp -s "$D/parity/final.ppm" "$D/parity-full/final.ppm"; then
  fail "calendar partial/full redraw PPM mismatch"
fi
check_no_token_ppm "$D/parity/final.ppm"

# =========================================================================
# C. Dec rollover, leap day, invalid env fallback, real local date.
# =========================================================================
cat >"$S/dec.txt" <<'SCRIPT'
command run calendar
calendar status
key y
calendar status
SCRIPT
run_core dec 2026-12-31 "$S/dec.txt" 800 240 dark
DE="$D/dec/host.out"
check_safe_logs "$DE"
has_re "$DE" '^info calendar_open ok=1 active=1 pane= mode_key=calendar view=three months=3 year=2026 month=12 day=31 date_source=env env_override=valid lines=[0-9]+ scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 source=direct no_mutation=1$' "dec open"
has_fixed "$DE" 'info calendar_month view=three index=0 year=2026 month=11 name="November" days=30 first_weekday=6 rows=6 today_day=0 source=direct' "dec prev Nov"
has_fixed "$DE" 'info calendar_month view=three index=1 year=2026 month=12 name="December" days=31 first_weekday=1 rows=5 today_day=31 source=direct' "dec current Dec today"
has_fixed "$DE" 'info calendar_month view=three index=2 year=2027 month=1 name="January" days=31 first_weekday=4 rows=5 today_day=0 source=direct' "dec next Jan year rollover"
has_fixed "$DE" 'info calendar_dows view=three index=1 dows="MTWTFSS" leading_blanks=1 trailing_blanks=3 source=direct' "dec Monday-first Dec leading blanks"
has_fixed "$DE" 'info calendar_month view=year index=11 year=2026 month=12 name="December" days=31 first_weekday=1 rows=5 today_day=31 source=key' "dec year view Dec today"

cat >"$S/leap.txt" <<'SCRIPT'
command run calendar
calendar status
key y
calendar status
SCRIPT
run_core leap 2024-02-29 "$S/leap.txt" 800 240 dark
LE="$D/leap/host.out"
check_safe_logs "$LE"
has_fixed "$LE" 'info calendar_month view=three index=0 year=2024 month=1 name="January" days=31 first_weekday=0 rows=5 today_day=0 source=direct' "leap prev Jan"
has_fixed "$LE" 'info calendar_month view=three index=1 year=2024 month=2 name="February" days=29 first_weekday=3 rows=5 today_day=29 source=direct' "leap Feb 29 today"
has_fixed "$LE" 'info calendar_month view=three index=2 year=2024 month=3 name="March" days=31 first_weekday=4 rows=5 today_day=0 source=direct' "leap next Mar"
has_fixed "$LE" 'info calendar_month view=year index=1 year=2024 month=2 name="February" days=29 first_weekday=3 rows=5 today_day=29 source=key' "leap year view Feb"

cat >"$S/invalid.txt" <<'SCRIPT'
command run calendar
calendar status
SCRIPT
run_core invalid 2026-02-30 "$S/invalid.txt" 800 240 dark
IV="$D/invalid/host.out"
check_safe_logs "$IV"
has_re "$IV" '^info calendar_open ok=1 active=1 pane= mode_key=calendar view=three months=3 year=[0-9]+ month=[0-9]+ day=[0-9]+ date_source=local env_override=invalid ' "invalid env falls back local date"
has_re "$IV" '^info calendar_date source=local env_override=invalid year=[0-9]+ month=[0-9]+ day=[0-9]+ weekday=[0-6] ' "invalid env date log never echoes raw"
not_fixed "$IV" '2026-02-30' "invalid env raw value not logged"

run_core local "" "$S/invalid.txt" 800 240 dark
LO="$D/local/host.out"
check_safe_logs "$LO"
has_re "$LO" '^info calendar_open ok=1 active=1 pane= mode_key=calendar view=three months=3 year=[0-9]+ month=[0-9]+ day=[0-9]+ date_source=local env_override=none ' "production local date source"
has_re "$LO" '^info calendar_date source=local env_override=none year=[0-9]+ month=[0-9]+ day=[0-9]+ weekday=[0-6] ' "production local date log"
LOCAL_Y=$(date +%Y)
has_re "$LO" "^info calendar_open .* year=$LOCAL_Y .* date_source=local env_override=none " "local year matches system date"

# =========================================================================
# D. Palette themes (dark/light/modern-dark/modern-light) today colors.
# =========================================================================
cat >"$S/theme.txt" <<'SCRIPT'
command run calendar
calendar status
SCRIPT
for theme in dark light modern-dark modern-light; do
  run_core "theme-$theme" 2026-01-15 "$S/theme.txt" 800 400 "$theme"
  T="$D/theme-$theme/host.out"
  check_safe_logs "$T"
  has_re "$T" '^info calendar_open ok=1 active=1 pane= mode_key=calendar view=three months=3 year=2026 month=1 day=15 date_source=env ' "theme $theme open"
  has_re "$T" '^info host_modeline surface=calendar .* mode_key=calendar mode_name=Calendar .* label="Calendar" dir="" ' "theme $theme modeline"
  check_ppm_dims "$D/theme-$theme/final.ppm" 800 400
  check_ppm_ink "$D/theme-$theme/final.ppm" 800 400 100
  check_no_token_ppm "$D/theme-$theme/final.ppm"
done
if cmp -s "$D/theme-dark/final.ppm" "$D/theme-light/final.ppm"; then fail "dark/light calendar PPM identical"; fi
if cmp -s "$D/theme-dark/final.ppm" "$D/theme-modern-dark/final.ppm"; then fail "dark/modern-dark calendar PPM identical"; fi
if cmp -s "$D/theme-light/final.ppm" "$D/theme-modern-light/final.ppm"; then fail "light/modern-light calendar PPM identical"; fi
node - "$D" <<'NODE'
const Fs = require('fs')
const path = require('path')
const root = process.argv[2]
const expected = {
  dark: { fill: [0x15, 0x41, 0x4b], border: [0x85, 0x99, 0x00], emph: [0xfd, 0xf6, 0xe3] },
  light: { fill: [0xee, 0xe8, 0xd5], border: [0x85, 0x99, 0x00], emph: [0x00, 0x2b, 0x36] },
  'modern-dark': { fill: [0x27, 0x29, 0x2d], border: [0x7e, 0xe7, 0x87], emph: [0xf0, 0xf6, 0xfc] },
  'modern-light': { fill: [0xea, 0xea, 0xea], border: [0x11, 0x63, 0x29], emph: [0x1f, 0x23, 0x28] },
}
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  tok()
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function countColor(im, c, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const q = px(im, x, y)
    if (q[0] === c[0] && q[1] === c[1] && q[2] === c[2]) n++
  }
  return n
}
for (const [ theme, pal ] of Object.entries(expected)) {
  const out = Fs.readFileSync(path.join(root, 'theme-' + theme, 'host.out'), 'utf8').split('\n')
  const lay = out.filter(l => l.startsWith('info calendar_layout ')).pop()
  if (!lay) throw new Error('missing layout ' + theme)
  const f = name => {
    const m = lay.match(new RegExp(' ' + name + '=("[^"]*"|[^ ]+)'))
    return m ? Number(m[1].replace(/^"|"$/g, '')) : NaN
  }
  const tx = f('today_x'), ty = f('today_y'), tw = f('today_w'), th = f('today_h')
  const im = readPPM(path.join(root, 'theme-' + theme, 'final.ppm'))
  const fill = countColor(im, pal.fill, tx, ty, tx + tw, ty + th)
  const border = countColor(im, pal.border, tx, ty, tx + tw, ty + th)
  const emph = countColor(im, pal.emph, tx, ty, tx + tw, ty + th)
  if (fill < Math.floor(tw * th * 0.30) || border < 4 || emph < 1) {
    console.error('test: 220 theme ' + theme + ' today colors missing fill=' +
                  fill + ' border=' + border + ' emph=' + emph + ' rect=' +
                  [tx, ty, tw, th].join(','))
    process.exit(1)
  }
}
console.log('  calendar today palette colors dark/light/modern-dark/modern-light PASS')
NODE

# =========================================================================
# E. Narrow/tiny/scale2 geometry + clipping.
# =========================================================================
cat >"$S/narrow.txt" <<'SCRIPT'
command run calendar
calendar status
key y
calendar status
SCRIPT
run_core narrow 2026-01-15 "$S/narrow.txt" 360 240 dark
NA="$D/narrow/host.out"
check_safe_logs "$NA"
has_re "$NA" '^info calendar_layout view=three .* content_x=0 content_y=[0-9]+ content_w=360 .* month_cols=1 ' "narrow one column bounded"
check_ppm_dims "$D/narrow/final.ppm" 360 240
check_ppm_ink "$D/narrow/final.ppm" 360 240 100
check_no_token_ppm "$D/narrow/final.ppm"
run_core tiny 2026-01-15 "$S/narrow.txt" 120 120 dark
TI="$D/tiny/host.out"
check_safe_logs "$TI"
has_re "$TI" '^info calendar_layout view=three .* content_x=0 content_y=[0-9]+ content_w=120 .* month_cols=1 ' "tiny one column bounded"
check_ppm_dims "$D/tiny/final.ppm" 120 120
check_ppm_ink "$D/tiny/final.ppm" 120 120 20
check_no_token_ppm "$D/tiny/final.ppm"

if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$D/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$D/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    cat "$D/weston-s2.log" >&2 || true
    fail "scale2 weston exited early"
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || fail "scale2 weston socket missing"
WL_DISPLAY=wayland-test-s2 run_core scale2 2026-01-15 "$S/narrow.txt" 800 400 dark
SC="$D/scale2/host.out"
check_safe_logs "$SC"
has_re "$SC" '^info viewport .* scale=2 ' "scale2 viewport"
has_re "$SC" '^info calendar_layout view=three .* content_w=1600 .* cell=[0-9]+x[0-9]+ .* scale=2 ' "scale2 calendar geometry"
check_ppm_dims "$D/scale2/final.ppm" 1600 800
check_ppm_ink "$D/scale2/final.ppm" 1600 800 100
check_no_token_ppm "$D/scale2/final.ppm"

# =========================================================================
# F. Font zoom scales top-bar icons/controls geometry and hit testing.
# =========================================================================
cat >"$S/zoom.txt" <<'SCRIPT'
click-control calendar
key Escape
key C-=
key C-=
click-control calendar
key Escape
key C--
key C--
click-control calendar
key Escape
SCRIPT
run_core zoom 2026-01-15 "$S/zoom.txt" 800 400 dark
ZO="$D/zoom/host.out"
check_safe_logs "$ZO"
has_re "$ZO" '^info host_zoom size_px=17 ' "zoom topbar C-= 17"
has_re "$ZO" '^info host_zoom size_px=18 ' "zoom topbar C-= 18"
has_re "$ZO" '^info calendar_control action=open source=pointer ok=1 x=647\.00 y=3\.00 w=22\.00 h=18\.00$' "topbar default click geometry"
[ "$(grep -c '^info calendar_control action=open source=pointer ok=1 x=647\.00 y=3\.00 w=22\.00 h=18\.00$' "$ZO")" -ge 2 ] || {
  fail "topbar geometry did not return after zoom out"
}
has_re "$ZO" '^info calendar_control action=open source=pointer ok=1 x=627\.8[0-9] y=3\.3[0-9] w=24\.75 h=20\.25$' "topbar zoomed click geometry"
not_re "$ZO" '^info calendar_control .* ok=0 ' "topbar zoomed hit test all ok"
z16=$(step_idx '^key Escape$' 1 "$S/zoom.txt")
z18=$(step_idx '^key Escape$' 2 "$S/zoom.txt")
zppm16=$(ppm_for_step "${z16:-0}" "$ZO")
zppm18=$(ppm_for_step "${z18:-0}" "$ZO")
for p in "$zppm16" "$zppm18"; do
  [ -f "$p" ] || fail "missing zoom topbar PPM $p"
  check_ppm_dims "$p" 800 400
  check_ppm_ink "$p" 800 400 100
  check_no_token_ppm "$p"
done
node - "$zppm16" "$zppm18" <<'NODE'
const Fs = require('fs')
function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad PPM max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function countColor(im, c, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) {
    const i = (y * im.w + x) * 3
    if (im.data[i] === c[0] && im.data[i + 1] === c[1] &&
        im.data[i + 2] === c[2]) n++
  }
  return n
}
const base = readPPM(process.argv[2])
const zoom = readPPM(process.argv[3])
const col = [0x93, 0xa1, 0xa1]
const baseInk = countColor(base, col, 647, 3, 669, 21)
const zoomInk = countColor(zoom, col, 627, 3, 654, 25)
if (baseInk < 8) {
  console.error('test: 220 default topbar calendar ink missing: ' + baseInk)
  process.exit(1)
}
if (zoomInk <= baseInk) {
  console.error('test: 220 zoomed topbar calendar icon did not grow: ' +
                baseInk + ' -> ' + zoomInk)
  process.exit(1)
}
console.log('  topbar calendar icon ink grew with font zoom ' + baseInk +
            ' -> ' + zoomInk + ' PASS')
NODE
check_ppm_ink "$D/zoom/final.ppm" 800 400 100
check_no_token_ppm "$D/zoom/final.ppm"

echo "test: PASS todo 220 native Calendar view (three/year, dates, today, scroll, top-bar icon, themes, narrow/tiny/scale2, redraw, font-zoom top-bar scale, safe logs)"
