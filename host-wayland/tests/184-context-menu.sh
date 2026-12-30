#!/bin/sh
# weight: 7000 (runner scheduling hint)
# shellcheck disable=SC1091,SC2016
set -eu

. "$(dirname "$0")/lib.sh"

# 184. Todo 160 native Bred-style right-click context menu: open/cancel/key/
# outside/disabled no-mutation + point/selection preservation, item set/key
# hints/enable matrix (Cut/Copy/Paste, Spell placeholder, Run Line/Code Shell/
# Other Pane, parent/bury, omitted Annotate/Hex/Inspect/Dom), clicked-pane
# targeting in splits, Dir/Output mode items, geometry/clamp/narrow/tiny/
# scroll/cursor/scale2, four-palette PPM colors and partial/full redraw PPM
# parity, resize/view-close invalidation, core/A-x/profile/describe-key
# command parity, redaction/no token/buffer-content leak, host unit tests
# cover pure layout/hash/code-at-click helpers separately.

CM_DIR="$TMP/context-menu"
CM_ENV_SECRET="CONTEXT_MENU_ENV_SECRET_160_f3a9"
CM_FILE_SECRET="CM_BUFFER_SECRET_160_KEEP"
CM_WD="wayland-test"
mkdir -p "$CM_DIR"

fail() {
  echo "test: 184 context-menu $1" >&2
  if [ -n "${CM_KEEP:-}" ]; then
    rm -rf /tmp/opencode/cm-keep
    cp -a "$CM_DIR" /tmp/opencode/cm-keep 2>/dev/null || true
  fi
  exit 1
}

cm_case() {
  cm_name=$1
  shift
  cm_d="$CM_DIR/$cm_name"
  cm_work="${CM_SHARED_WORK:-$cm_d/work}"
  mkdir -p "$cm_d/runtime" "$cm_work" "$cm_d/steps"
  chmod 700 "$cm_d/runtime"
  printf '{"type":"server.connected","data":{}}\n' >"$cm_d/fixture.jsonl"
  printf 'printf LINE_OK\nalpha two\n`printf INLINE_OK` three\n```\nprintf CODE_OK\n```\n%s\n' \
    "$CM_FILE_SECRET" >"$cm_work/a.txt"
  printf 'echo B_OK\nbravo two\n' >"$cm_work/b.txt"
  printf 'hello world\nhelo wrld\nalpha two\n' >"$cm_work/c.txt"
  "$GO_WRAPPER" --service socket --runtime-dir "$cm_d/runtime" \
    --work "$cm_work" --context-id "ctx-cm-$cm_name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$cm_d/fixture.jsonl" \
    >"$cm_d/svc.out" 2>"$cm_d/svc.err" &
  SVC_PID=$!
  cm_i=0
  while [ ! -S "$cm_d/runtime/context.sock" ] && [ "$cm_i" -lt 300 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      fail "service $cm_name exited early"
    fi
    sleep 0.02
    cm_i=$((cm_i + 1))
  done
  [ -S "$cm_d/runtime/context.sock" ] || {
    cat "$cm_d/svc.err" >&2 || true
    fail "service $cm_name socket missing"
  }
  cat "$cm_d/runtime/token" >"$cm_d/token.txt"
  cat >"$cm_d/script.txt"
  cm_exit="--exit-after-ready"
  case " $* " in
    *" --exit-after-ms "*) cm_exit="" ;;
  esac
  set +e
  # shellcheck disable=SC2086
  TRICH_SECRET_TOKEN="$CM_ENV_SECRET" API_KEY="$CM_ENV_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="$CM_WD" timeout 55 "$BIN" \
    --socket "$cm_d/runtime/context.sock" \
    --token-file "$cm_d/runtime/token" --role edit \
    --work "$cm_work" $cm_exit --script "$cm_d/script.txt" \
    --ppm-step-dir "$cm_d/steps" --ppm "$cm_d/final.ppm" \
    "$@" >"$cm_d/out" 2>"$cm_d/err"
  cm_rc=$?
  set -e
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ "$cm_rc" -ne 0 ]; then
    echo "test: 184 host $cm_name exited $cm_rc" >&2
    cat "$cm_d/out" "$cm_d/err" "$cm_d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$cm_d/err" || {
    cat "$cm_d/err" >&2 || true
    fail "host $cm_name missing ready stage"
  }
  if grep -q 'response_ok=0' "$cm_d/out"; then
    grep 'script_step .*response_ok=0' "$cm_d/out" >&2 || true
    fail "host $cm_name rejected a script step"
  fi
}

# A. Basic open/cancel/key/outside/disabled/hover/keyboard/pointer action.
cm_case basic --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 60 60
context-menu status
context-menu cancel
context-menu status
right-click-at 60 60
key Escape
right-click-at 60 60
key C-g
context-menu status
right-click-at 60 60
key x
context-menu status
right-click-at 60 60
context-menu click 5 5
context-menu status
right-click-at 60 60
context-menu click 200 200
context-menu status
context-menu cancel
right-click-at 60 60
context-menu next
context-menu next
context-menu next
context-menu next
context-menu status
context-menu key Up
context-menu key Down
context-menu key Home
context-menu key End
context-menu status
context-menu cancel
right-click-at 60 60
context-menu hover 200 155
context-menu click 200 177
context-menu status
right-click-at 60 60
axis vertical 1
context-menu status
SCRIPT

# A2. Rawkey Down/Escape live path and prompt precedence.
cm_case rawkey --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-down-at 60 60
context-menu status
right-up-at 60 60
rawkey 108 down
rawkey 108 up
context-menu status
rawkey 1 down
rawkey 1 up
context-menu status
SCRIPT

cm_case precedence --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
key C-x C-f
right-click-at 60 60
context-menu status
key Escape
context-menu status
key Escape
SCRIPT

# B. Enable matrix with no selection and no clipboard, plus copy action.
cm_case matrix --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 60 60
context-menu status
context-menu cancel
SCRIPT

cm_case copy --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 60 60
context-menu select 7
context-menu activate 7
context-menu status
right-click-at 60 60
context-menu status
context-menu cancel
SCRIPT

# C. Cut/Copy/Paste fresh-service action + enable transitions.
cm_case cutpaste --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 60 60
context-menu status
context-menu select 6
context-menu activate 6
context-menu status
right-click-at 60 60
context-menu status
context-menu select 8
context-menu activate 8
context-menu status
SCRIPT

# D. Run line / inline code / fenced code in shell + output mode menu.
cm_case run --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 60 41
context-menu status
context-menu select 0
context-menu activate 0
shell-wait 5000
context-menu status
right-click-at 100 81
context-menu status
context-menu cancel
open-file a.txt 1 1
right-click-at 100 85
context-menu status
context-menu select 2
context-menu activate 2
shell-wait 5000
context-menu status
open-file a.txt 1 1
right-click-at 100 124
context-menu status
context-menu select 2
context-menu activate 2
shell-wait 5000
context-menu status
SCRIPT

# E. Run line/code in other pane (split + existing pane next branch).
cm_case otherpane --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 60 41
context-menu select 1
context-menu activate 1
context-menu status
right-click-at 60 41
context-menu select 1
context-menu activate 1
context-menu status
SCRIPT

cm_case otherpane-code --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 100 85
context-menu select 3
context-menu activate 3
context-menu status
SCRIPT

# E2. Spell Check Word at click uses clicked coordinates/pane (151 consumer).
cm_case spell --width 800 --height 400 --theme dark <<'SCRIPT'
open-file c.txt 1 1
point 0
right-click-at 60 41
context-menu status
context-menu select 10
context-menu activate 10
context-menu status
right-click-at 60 61
context-menu status
context-menu select 10
context-menu activate 10
context-menu status
SCRIPT

cm_case spell-split --width 800 --height 400 --theme dark <<'SCRIPT'
open-file c.txt 1 1
open-file b.txt 1 1 split vertical
point 0
right-click-at 60 41
context-menu status
context-menu select 10
context-menu activate 10
context-menu status
SCRIPT

# F. Clicked-pane targeting in splits: Copy, keyboard parent, bury.
cm_case split-copy --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
open-file b.txt 1 1 split vertical
right-click-at 60 60
context-menu status
context-menu select 7
context-menu activate 7
context-menu status
SCRIPT

cm_case parent --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1 split vertical
right-click-at 60 60
key Down
key Down
key Down
context-menu status
key Enter
SCRIPT

cm_case bury --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1 split vertical
right-click-at 60 60
context-menu select 4
context-menu activate 4
SCRIPT

# G. Surface mode items: Dir and Output (Output checked in `run`).
cm_case dir --width 800 --height 400 --theme dark <<'SCRIPT'
open-dir .
right-click-at 60 60
context-menu status
context-menu cancel
SCRIPT

# H. Geometry: bottom-right clamp (single + split), narrow scroll, tiny, scale2.
cm_case clamp --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 760 380
context-menu status
context-menu cancel
open-file b.txt 1 1 split vertical
right-click-at 760 380
context-menu status
context-menu cancel
SCRIPT

cm_case narrow --width 400 --height 160 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 60 60
context-menu status
context-menu select 10
context-menu status
context-menu key Up
context-menu key Down
context-menu key End
context-menu key Home
context-menu status
context-menu key Escape
right-click-at 60 60
context-menu click 200 125
context-menu status
context-menu cancel
right-click-at 60 60
axis vertical 1
context-menu status
SCRIPT

cm_case tiny --width 260 --height 140 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 100 61
context-menu status
context-menu select 10
context-menu status
context-menu cancel
SCRIPT

cm_case cursor --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
right-click-at 60 60
cursor-probe 200 74
cursor-probe 200 177
cursor-probe 5 5
context-menu cancel
SCRIPT

# Scale=2 private headless Weston.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-cm2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$CM_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-cm2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$CM_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
cm_i=0
while [ ! -S "$RUNTIME/wayland-test-cm2" ] && [ "$cm_i" -lt 250 ]; do
  if ! kill -0 "$WESTON2_PID" 2>/dev/null; then
    cat "$CM_DIR/weston-s2.log" >&2 || true
    fail "scale2 weston exited early"
  fi
  sleep 0.02
  cm_i=$((cm_i + 1))
done
[ -S "$RUNTIME/wayland-test-cm2" ] || {
  cat "$CM_DIR/weston-s2.log" >&2 || true
  fail "scale2 weston socket missing"
}
CM_WD="wayland-test-cm2"
cm_case scale2 --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 60 60
context-menu status
cursor-probe 200 175
context-menu hover 200 175
context-menu click 200 175
context-menu status
SCRIPT
CM_WD="wayland-test"
kill -TERM -"$WESTON2_PID" 2>/dev/null || true
cm_i=0
while kill -0 "$WESTON2_PID" 2>/dev/null && [ "$cm_i" -lt 100 ]; do
  sleep 0.02
  cm_i=$((cm_i + 1))
done
kill -KILL -"$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""

# I. Palettes (render log RGB + PPM region checks) and partial/full parity.
for cm_theme in dark light modern-dark modern-light; do
  cm_case "pal-$cm_theme" --width 800 --height 400 --theme "$cm_theme" <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 100 104
context-menu select 9
SCRIPT
done

CM_SHARED_WORK="$CM_DIR/parity-work"
cm_case parity-partial --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 100 104
context-menu select 9
context-menu hover 200 295
context-menu next
context-menu cancel
right-click-at 60 60
context-menu scroll 1
context-menu status
SCRIPT

cm_case parity-full --width 800 --height 400 --theme dark --full-redraw <<'SCRIPT'
open-file a.txt 1 1
point 0
key C-space
point 5
right-click-at 100 104
context-menu select 9
context-menu hover 200 295
context-menu next
context-menu cancel
right-click-at 60 60
context-menu scroll 1
context-menu status
SCRIPT
unset CM_SHARED_WORK

# J. Invalidation: view close on clicked pane, compositor resize.
cm_case invalidate --width 800 --height 400 --theme dark <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1 split vertical
right-click-at 500 60
context-menu status
command run close buffer
context-menu status
SCRIPT

cm_case resize --width 800 --height 400 --theme dark --exit-after-ms 500 <<'SCRIPT'
open-file a.txt 1 1
click-control maximize
right-click-at 60 60
context-menu status
SCRIPT

# K. Core-local context menu + command parity.
cm_core="$CM_DIR/core"
mkdir -p "$cm_core/work" "$cm_core/steps"
printf 'alpha one\nbeta two\n`printf CORE_CODE` tail\n' >"$cm_core/work/a.txt"
cat >"$cm_core/script.txt" <<'SCRIPT'
command run context menu
context-menu status
context-menu cancel
right-click-at 60 60
context-menu status
context-menu next
context-menu status
context-menu cancel
command list
SCRIPT
set +e
TRICH_SECRET_TOKEN="$CM_ENV_SECRET" API_KEY="$CM_ENV_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  "$cm_core/work/a.txt" --exit-after-ready --script "$cm_core/script.txt" \
  --ppm-step-dir "$cm_core/steps" --ppm "$cm_core/final.ppm" \
  --width 800 --height 400 >"$cm_core/out" 2>"$cm_core/err"
cm_rc=$?
set -e
[ "$cm_rc" -eq 0 ] || {
  cat "$cm_core/out" "$cm_core/err" >&2 || true
  fail "core host exited $cm_rc"
}
grep -q '^stage ready ' "$cm_core/err" || fail "core host missing ready stage"

# L. Service A-x/profile/describe-key/describe-command parity.
mkdir -p "$CM_DIR/cmdpar"
cat >"$CM_DIR/cmdpar/profile.json" <<'JSON'
{"schema":"trich-init/v1","profile":"P160","options":{},"commands":[],"bindings":[{"key":"F5","command":"context menu"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$CM_DIR/cmdpar/profile.json"
cm_case cmdpar --width 800 --height 400 --theme dark \
  --profile-config "$CM_DIR/cmdpar/profile.json" <<'SCRIPT'
open-file a.txt 1 1
command list
command run context menu
context-menu status
context-menu cancel
key F5
context-menu status
context-menu cancel
key A-x
text context menu
key Enter
context-menu status
context-menu cancel
describe-key open
describe-key key F5
describe-key status
key q
command run describe command
text context menu
key Escape
SCRIPT

# M. PPM byte parity partial vs full.
cm_i=0
for cm_step in "$CM_DIR/parity-partial/steps"/step-*.ppm; do
  [ -e "$cm_step" ] || fail "parity partial step PPMs missing"
  cm_base=$(basename "$cm_step")
  [ -s "$CM_DIR/parity-full/steps/$cm_base" ] || \
    fail "parity full missing $cm_base"
  cmp -s "$cm_step" "$CM_DIR/parity-full/steps/$cm_base" || \
    fail "partial/full step PPM differs: $cm_base"
  cm_i=$((cm_i + 1))
done
[ "$cm_i" -ge 12 ] || fail "parity compared too few step PPMs ($cm_i)"
cmp -s "$CM_DIR/parity-partial/final.ppm" \
  "$CM_DIR/parity-full/final.ppm" || \
  fail "partial/full final PPM differs"

for cm_f in "$CM_DIR"/*/out "$CM_DIR"/*/err; do
  [ -e "$cm_f" ] || continue
  if grep -av '^info service_text=' "$cm_f" | grep -aFq "$CM_FILE_SECRET"; then
    fail "buffer sentinel leaked outside service_text in $cm_f"
  fi
done
if grep -aFq "$CM_ENV_SECRET" "$CM_DIR"/*/out "$CM_DIR"/*/err \
     "$CM_DIR"/*/final.ppm "$CM_DIR"/*/steps/*.ppm \
     "$CM_DIR"/*/svc.out "$CM_DIR"/*/svc.err 2>/dev/null; then
  fail "environment secret leaked into logs/PPM"
fi
for cm_tokfile in "$CM_DIR"/*/token.txt; do
  [ -e "$cm_tokfile" ] || continue
  cm_tok=$(cat "$cm_tokfile")
  cm_tdir=$(dirname "$cm_tokfile")
  if grep -aFq "$cm_tok" "$cm_tdir/out" "$cm_tdir/err" \
      "$cm_tdir/final.ppm" "$cm_tdir"/steps/*.ppm \
      "$cm_tdir/svc.out" "$cm_tdir/svc.err" 2>/dev/null; then
    fail "service token leaked in $(basename "$cm_tdir")"
  fi
done

CM_DIR="$CM_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CM_DIR
function fail(msg) {
  if (process.env.CM_KEEP) {
    try {
      fs.rmSync('/tmp/opencode/cm-keep', { recursive: true, force: true })
      fs.cpSync(dir, '/tmp/opencode/cm-keep', { recursive: true })
    }
    catch (e) {}
  }
  console.error('test: 184 context-menu ' + msg)
  process.exit(1)
}
function readLines(name, file) {
  return fs.readFileSync(path.join(dir, name, file || 'out'), 'utf8').split('\n')
}
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (p < buf.length && buf[p] <= 32) p++
    const s = p
    while (p < buf.length && buf[p] > 32) p++
    return buf.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[p] === 13 && buf[p + 1] === 10) p += 2
  else p++
  return { w, h, data: buf.subarray(p) }
}
function rgbAt(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function countColor(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(rgbAt(im, x, y), color)) n++
  return n
}
function parseKv(line) {
  const out = {}
  const re = /([a-z0-9_]+)=("[^"]*"|\S+)/g
  let m
  while ((m = re.exec(line)) !== null) {
    let v = m[2]
    if (v.startsWith('"') && v.endsWith('"')) v = v.slice(1, -1)
    out[m[1]] = v
  }
  return out
}
function parsed(lines, prefix) {
  return lines.filter(l => l.startsWith(prefix)).map(parseKv)
}
function one(lines, re, desc) {
  const l = lines.find(x => re.test(x))
  if (!l) fail(desc + ' missing ' + re)
  return l
}
function none(lines, re, desc) {
  const l = lines.find(x => re.test(x))
  if (l) fail(desc + ' unexpected ' + l)
}
function all(lines, re, desc) {
  const a = lines.filter(x => re.test(x))
  if (!a.length) fail(desc + ' none matching ' + re)
  return a
}
function int(kv, k) {
  if (kv[k] === undefined) fail('missing field ' + k)
  const n = Number(kv[k])
  if (!Number.isFinite(n)) fail('bad numeric field ' + k + '=' + kv[k])
  return n
}
function eqField(kv, k, want, desc) {
  if (String(kv[k]) !== String(want))
    fail(desc + ': ' + k + ' got ' + kv[k] + ' want ' + want)
}
function parseSteps(lines) {
  const steps = []
  let pending = []
  for (const line of lines) {
    const m = line.match(/^info script_step index=(\d+) command=(.*?) seq=(\d+) focus=(\S*) active_pane=(\S*) panes=(\d+) views=(\d+) response_ok=(\d+) response_code=(\S*) active_kind=(\S*) active_title="([^"]*)" ink_pixels=(\d+) buffer_ink_pixels=(\d+) scroll_x=(-?\d+) viewport_cols=(\d+) max_line_cols=(\d+) display_col=(-?\d+) point_offset=(-?\d+) cursor_col=(-?\d+) cursor_line=(-?\d+)/)
    if (m) {
      steps[Number(m[1])] = {
        line, command: m[2], seq: Number(m[3]), focus: m[4], active_pane: m[5],
        panes: Number(m[6]), views: Number(m[7]), response_ok: Number(m[8]),
        active_kind: m[10], active_title: m[11], display_col: Number(m[16]),
        point_offset: Number(m[17]), cursor_col: Number(m[18]),
        cursor_line: Number(m[19]), logs: pending
      }
      pending = []
    }
    else if (line.startsWith('info ')) pending.push(line)
  }
  return steps
}
function stepValues(steps) { return Object.values(steps).filter(Boolean) }
function itemMap(lines) {
  const out = []
  for (const line of lines) {
    if (!line.startsWith('info host_context_menu_item event=open ')) break
    out.push(parseKv(line))
  }
  return out
}
function openItemsAfter(lines, openLine) {
  const i = lines.indexOf(openLine)
  if (i < 0) fail('open line not found')
  const out = []
  for (let j = i + 1; j < lines.length; j++) {
    if (!lines[j].startsWith('info host_context_menu_item event=open ')) break
    out.push(parseKv(lines[j]))
  }
  return out
}
function openBlocks(lines, name) {
  const out = []
  for (let i = 0; i < lines.length; i++) {
    if (lines[i].startsWith('info host_context_menu event=open ')) {
      const items = []
      for (let j = i + 1; j < lines.length &&
           lines[j].startsWith('info host_context_menu_item event=open '); j++)
        items.push(parseKv(lines[j]))
      out.push({ kv: parseKv(lines[i]), line: lines[i], items })
    }
  }
  return out
}
function canvasCheck(im, w, h, desc) {
  if (im.w !== w || im.h !== h)
    fail(desc + ' PPM dims got ' + im.w + 'x' + im.h + ' want ' + w + 'x' + h)
}
function noControls(lines, desc) {
  for (const line of lines) {
    for (const b of Buffer.from(line, 'utf8'))
      if (b < 0x20 || b === 0x7f)
        fail(desc + ' raw control byte: ' + JSON.stringify(line))
  }
}

// ---------- basic ----------
{
  const name = 'basic'
  const lines = readLines(name)
  const steps = parseSteps(lines)
  const opens = openBlocks(lines)
  if (opens.length < 8) fail('basic expected many opens got ' + opens.length)
  const o = opens[0]
  eqField(o.kv, 'source', 'script', 'basic open source')
  eqField(o.kv, 'pane', 'pane-0', 'basic open pane')
  eqField(o.kv, 'view', 'view-1', 'basic open view')
  eqField(o.kv, 'surface', 'editable', 'basic open surface')
  eqField(o.kv, 'editable', 1, 'basic open editable')
  eqField(o.kv, 'focused', 1, 'basic open focused')
  eqField(o.kv, 'fallback', 0, 'basic open fallback')
  eqField(o.kv, 'scale', 1, 'basic open scale')
  eqField(o.kv, 'click_x', 60, 'basic open click x')
  eqField(o.kv, 'click_y', 60, 'basic open click y')
  eqField(o.kv, 'x', 60, 'basic open x')
  eqField(o.kv, 'y', 60, 'basic open y')
  eqField(o.kv, 'w', 286, 'basic open w')
  eqField(o.kv, 'h', 181, 'basic open h')
  eqField(o.kv, 'border', 1, 'basic open border')
  eqField(o.kv, 'row_h', 23, 'basic open row_h')
  eqField(o.kv, 'content_h', 176, 'basic open content_h')
  eqField(o.kv, 'view_h', 176, 'basic open view_h')
  eqField(o.kv, 'scroll', 0, 'basic open scroll')
  eqField(o.kv, 'max_scroll', 0, 'basic open max_scroll')
  eqField(o.kv, 'rows', 11, 'basic open rows')
  eqField(o.kv, 'items', 11, 'basic open items')
  eqField(o.kv, 'click_line', 1, 'basic open click_line')
  eqField(o.kv, 'click_col', 1, 'basic open click_col')
  eqField(o.kv, 'has_click', 1, 'basic open has_click')
  eqField(o.kv, 'code_at_click', 0, 'basic open code_at_click')
  eqField(o.kv, 'selection', 1, 'basic open selection')
  eqField(o.kv, 'clipboard', 0, 'basic open clipboard')
  eqField(o.kv, 'readonly_role', 0, 'basic open readonly_role')
  eqField(o.kv, 'theme', 'dark', 'basic open theme')
  const expectItems = [
    [ 0, 'item', 'Run This Line In Shell', 'run this line', '', 1 ],
    [ 1, 'item', 'Run This Line In Other Pane',
      'run this line in other pane', '', 1 ],
    [ 2, 'separator', '', '', '', 0 ],
    [ 3, 'icon-parent', '⋀', 'parent', '', 1 ],
    [ 4, 'icon-bury', '⟱', 'bury', '', 1 ],
    [ 5, 'separator', '', '', '', 0 ],
    [ 6, 'item', 'Cut', 'cut', 'C-w', 1 ],
    [ 7, 'item', 'Copy', 'copy', 'A-w', 1 ],
    [ 8, 'item', 'Paste', 'paste', 'C-y', 0 ],
    [ 9, 'separator', '', '', '', 0 ],
    [ 10, 'item', 'Spell Check Word', 'spell check word at click', '', 1 ]
  ]
  if (o.items.length !== expectItems.length)
    fail('basic open item count ' + o.items.length)
  for (let i = 0; i < expectItems.length; i++) {
    const it = o.items[i]
    const ex = expectItems[i]
    eqField(it, 'index', ex[0], 'basic item ' + i + ' index')
    eqField(it, 'kind', ex[1], 'basic item ' + i + ' kind')
    eqField(it, 'name', ex[2], 'basic item ' + i + ' name')
    eqField(it, 'cmd', ex[3], 'basic item ' + i + ' cmd')
    eqField(it, 'key', ex[4], 'basic item ' + i + ' key')
    eqField(it, 'enabled', ex[5], 'basic item ' + i + ' enabled')
    eqField(it, 'visible', 1, 'basic item ' + i + ' visible')
  }
  none(lines, /host_context_menu_item .*name="(Annotate|Hex|Inspect Element|Dom|Dom And Css Right)"/,
       'basic omitted items')
  const statuses = parsed(lines, 'info host_context_menu_status ')
  if (statuses.length < 6) fail('basic status lines ' + statuses.length)
  eqField(statuses[0], 'active', 1, 'basic status active')
  eqField(statuses[0], 'pane', 'pane-0', 'basic status pane')
  eqField(statuses[0], 'view', 'view-1', 'basic status view')
  eqField(statuses[0], 'surface', 'editable', 'basic status surface')
  eqField(statuses[0], 'selected', -1, 'basic status selected')
  eqField(statuses[0], 'hover', -1, 'basic status hover')
  eqField(statuses[0], 'items', 11, 'basic status items')
  eqField(statuses[0], 'x', 60, 'basic status x')
  eqField(statuses[0], 'y', 60, 'basic status y')
  eqField(statuses[0], 'w', 286, 'basic status w')
  eqField(statuses[0], 'h', 181, 'basic status h')
  if (!statuses.some(s => s.active === '1' && s.hover === '8' &&
                           s.selected === '-1'))
    fail('basic disabled click status hover=8 selected=-1 missing')
  if (!statuses.some(s => s.active === '1' && s.selected === '10'))
    fail('basic keyboard navigation selected=10 missing')
  if (statuses[statuses.length - 1].active !== '0')
    fail('basic final status should be inactive')
  const cancels = parsed(lines, 'info host_context_menu event=cancel ')
  const wantCancels = [
    [ 'script', 'script' ], [ 'escape', 'key' ], [ 'escape', 'key' ],
    [ 'key_other', 'key' ], [ 'outside', 'script' ], [ 'script', 'script' ],
    [ 'script', 'script' ], [ 'scroll', 'pointer' ]
  ]
  if (cancels.length !== wantCancels.length)
    fail('basic cancel count ' + cancels.length + ' want ' +
         wantCancels.length + ' ' + JSON.stringify(cancels))
  for (let i = 0; i < wantCancels.length; i++) {
    eqField(cancels[i], 'reason', wantCancels[i][0], 'basic cancel ' + i + ' reason')
    eqField(cancels[i], 'source', wantCancels[i][1], 'basic cancel ' + i + ' source')
    eqField(cancels[i], 'no_mutation', 1, 'basic cancel ' + i + ' no_mutation')
  }
  const selects = parsed(lines, 'info host_context_menu event=select ')
  const selItems = selects.map(s => Number(s.item))
  for (const want of [ 0, 1, 3, 4, 3, 4, 0, 10 ])
    if (!selItems.includes(want))
      fail('basic keyboard select missing item ' + want + ': ' + selItems)
  if (selItems.includes(5))
    fail('basic keyboard selected disabled item: ' + selItems)
  const hov = one(lines, /^info host_context_menu event=hover item=6 name="Cut" cmd="cut" key="C-w" enabled=1 source=script$/,
                  'basic hover Cut')
  const dis = one(lines, /^info host_context_menu event=disabled pane=pane-0 view=view-1 surface=editable item=8 name="Paste" cmd="paste" enabled=0 ok=0 result=disabled no_mutation=1 source=script$/,
                  'basic disabled Paste')
  const act = one(lines, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=7 name="Copy" cmd="copy" enabled=1 ok=1 result=ok focus_changed=0 source=script no_mutation=0$/,
                  'basic pointer Copy action')
  one(lines, /^info clipboard action=copy source=command ok=1 bytes=5$/, 'basic copy clipboard')
  one(lines, /^info service_clipboard id=\S+ action=copy bytes=5$/, 'basic copy service clipboard')
  one(lines, /^info host_context_menu event=right_release source=script$/, 'basic right release')
  if (steps[1].command !== 'open-file a.txt 1 1' || steps[1].seq !== 2)
    fail('basic step1 open-file mismatch')
  if (steps[4].point_offset !== 5 || steps[4].seq !== 5)
    fail('basic selection point setup mismatch')
  for (let n = 5; n <= 37; n++) {
    if (!steps[n]) fail('basic missing step ' + n)
    if (n !== 38 && steps[n].seq !== 5)
      fail('basic step ' + n + ' seq changed: ' + steps[n].seq)
    if (steps[n].point_offset !== 5)
      fail('basic step ' + n + ' point moved: ' + steps[n].point_offset +
           ' cmd=' + steps[n].command)
    if (steps[n].active_title !== 'a.txt')
      fail('basic step ' + n + ' active title ' + steps[n].active_title)
  }
  if (steps[38].seq !== 6 || steps[38].point_offset !== 5)
    fail('basic Copy action step changed point/wrong seq')
  if (steps[41].command !== 'axis vertical 1')
    fail('basic expected axis step at 41 got ' + steps[41].command)
  if (steps[42].point_offset !== 5 || steps[42].seq !== 6)
    fail('basic axis cancel mutated point/seq')
  none(lines, /^info host_context_menu event=action .*cmd="spell check word at click"/,
       'basic disabled action executed')
  none(lines, /event=\["key","x"\]/, 'basic key x leaked to service')
  const ctxLines = lines.filter(l => /^info (host_context_menu|host_runline|host_cursor)/.test(l))
  if (!ctxLines.length) fail('basic context logs missing')
  noControls(ctxLines, 'basic context log')
  for (const l of ctxLines) {
    if (l.includes('CM_BUFFER_SECRET_160_KEEP') ||
        l.includes('CONTEXT_MENU_ENV_SECRET_160_f3a9'))
      fail('basic context log leaked content/env secret: ' + l)
  }
  const im1 = readPPM(path.join(dir, name, 'steps', 'step-06.ppm'))
  const im2 = readPPM(path.join(dir, name, 'steps', 'step-07.ppm'))
  canvasCheck(im1, 800, 400, 'basic step06')
  canvasCheck(im2, 800, 400, 'basic step07')
  if (im1.data.equals(im2.data)) fail('basic menu open/cancel PPM identical')
  canvasCheck(readPPM(path.join(dir, name, 'final.ppm')), 800, 400, 'basic final')
}

// ---------- rawkey / precedence ----------
{
  const lines = readLines('rawkey')
  one(lines, /^info pointer_right phase=press button=273 source=script /,
      'rawkey right press')
  one(lines, /^info pointer_right phase=release button=273 source=script /,
      'rawkey right release')
  one(lines, /^key source=wayland .*token=C-n /, 'rawkey Down event')
  one(lines, /^info host_context_menu event=select item=0 name="Run This Line In Shell" cmd="run this line" key="" enabled=1 source=key$/,
      'rawkey Down selects first mode item')
  one(lines, /^key source=wayland .*token=Escape /, 'rawkey Escape event')
  one(lines, /^info host_context_menu event=cancel reason=escape source=key /,
      'rawkey Escape cancels')
  const sts = parsed(lines, 'info host_context_menu_status ')
  if (sts.length < 3 || sts[0].active !== '1' ||
      sts[1].selected !== '0' || sts[2].active !== '0')
    fail('rawkey menu status sequence mismatch')
  const steps = parseSteps(lines)
  let armed = false
  for (const k of Object.keys(steps)) {
    const st = steps[k]
    if (st.command.startsWith('open-file ')) continue
    if (st.command === 'point 5') { armed = true; continue }
    if (!armed) continue
    if (st.point_offset !== 5) fail('rawkey menu moved point: ' + st.command)
  }
  if (!armed) fail('rawkey point 5 step missing')
  one(lines, /^info host_context_menu event=open source=script pane=pane-0 view=view-1 /,
      'rawkey open pane')

  const pl = readLines('precedence')
  one(pl, /^info host_prompt active=1 kind=open-file /, 'precedence prompt open')
  one(pl, /^info host_context_menu event=open source=script pane=pane-0 /,
      'precedence menu open over prompt')
  const psts = parsed(pl, 'info host_context_menu_status ')
  if (psts.length < 2 || psts[0].active !== '1' || psts[1].active !== '0')
    fail('precedence menu status sequence mismatch')
  one(pl, /^info host_context_menu event=cancel reason=escape source=key /,
      'precedence menu Escape consumed')
  one(pl, /^info host_prompt active=1 kind=open-file .*event=cancel$/,
      'precedence prompt remains and cancels after menu')
  one(pl, /^info host_context_menu event=open /, 'precedence open present')
  const cancels = parsed(pl, 'info host_context_menu event=cancel ')
  if (cancels.length !== 1)
    fail('precedence menu cancel count ' + cancels.length)
}

// ---------- matrix ----------
{
  const lines = readLines('matrix')
  const opens = openBlocks(lines)
  eqField(opens[0].kv, 'selection', 0, 'matrix open selection')
  eqField(opens[0].kv, 'clipboard', 0, 'matrix open clipboard')
  const byIdx = {}
  for (const it of opens[0].items) byIdx[it.index] = it
  for (const idx of [ 6, 7, 8 ])
    eqField(byIdx[String(idx)], 'enabled', 0, 'matrix item ' + idx + ' disabled')
  eqField(byIdx['10'], 'enabled', 1, 'matrix Spell Check Word enabled')
  for (const idx of [ 0, 1 ])
    eqField(byIdx[String(idx)], 'enabled', 1, 'matrix item ' + idx + ' enabled')
  one(lines, /^info host_context_menu event=cancel reason=script source=script .* no_mutation=1$/,
      'matrix cancel')
  const steps = parseSteps(lines)
  for (const n of [ 1, 2, 3 ])
    if (steps[n].seq !== 2 || steps[n].point_offset !== 0)
      fail('matrix step ' + n + ' mutated seq/point')
  none(lines, /^info host_context_menu event=action/, 'matrix action')
  none(lines, /^info clipboard action=/, 'matrix clipboard')
  if (lines.some(l => /^info window_request /.test(l) && !/ op=open-file /.test(l)))
    fail('matrix context menu issued a mutating request')
}

// ---------- copy ----------
{
  const lines = readLines('copy')
  const opens = openBlocks(lines)
  eqField(opens[0].kv, 'selection', 1, 'copy initial selection')
  one(lines, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=7 name="Copy" cmd="copy" enabled=1 ok=1 result=ok focus_changed=0 source=script no_mutation=0$/,
      'copy action')
  one(lines, /^info clipboard action=copy source=command ok=1 bytes=5$/, 'copy clipboard')
  one(lines, /^info service_clipboard id=\S+ action=copy bytes=5$/, 'copy service clipboard')
  const steps = parseSteps(lines)
  const actStep = stepValues(steps).find(s => s.command === 'context-menu activate 7')
  if (!actStep || actStep.point_offset !== 5 || actStep.seq !== 6)
    fail('copy point not preserved')
  for (const s of stepValues(steps)) {
    if (s.command.startsWith('context-menu') && s.point_offset !== 5)
      fail('copy step moved point: ' + s.line)
  }
  eqField(opens[1].kv, 'selection', 0, 'copy post selection deactivated')
  eqField(opens[1].kv, 'clipboard', 1, 'copy post clipboard available')
  const byIdx = {}
  for (const it of opens[1].items) byIdx[it.index] = it
  eqField(byIdx['6'], 'enabled', 0, 'copy post Cut disabled')
  eqField(byIdx['7'], 'enabled', 0, 'copy post Copy disabled')
  eqField(byIdx['8'], 'enabled', 1, 'copy post Paste enabled')
}

// ---------- cutpaste ----------
{
  const lines = readLines('cutpaste')
  const opens = openBlocks(lines)
  eqField(opens[0].kv, 'selection', 1, 'cutpaste open selection')
  eqField(opens[0].kv, 'clipboard', 0, 'cutpaste open clipboard')
  const by0 = {}
  for (const it of opens[0].items) by0[it.index] = it
  eqField(by0['6'], 'enabled', 1, 'cutpaste Cut enabled')
  eqField(by0['7'], 'enabled', 1, 'cutpaste Copy enabled')
  eqField(by0['8'], 'enabled', 0, 'cutpaste Paste disabled')
  one(lines, /^info host_context_menu event=action .* item=6 name="Cut" cmd="cut" enabled=1 ok=1 result=ok /,
      'cutpaste cut action')
  one(lines, /^info clipboard action=cut source=command ok=1 bytes=5$/,
      'cutpaste cut clipboard')
  one(lines, /^info service_clipboard id=\S+ action=cut bytes=5$/,
      'cutpaste cut service clipboard')
  const texts = lines.filter(l => l.startsWith('info service_text='))
  if (!texts.some(l => l.includes('service_text="f LINE_OK')))
    fail('cutpaste cut did not remove selected prefix')
  one(lines, /^info host_context_menu event=action .* item=8 name="Paste" cmd="paste" enabled=1 ok=1 result=ok /,
      'cutpaste paste action')
  one(lines, /^info clipboard action=paste source=command\/kill-ring ok=1$/,
      'cutpaste paste clipboard')
  if (!texts.some(l => l.includes('service_text="printf LINE_OK')))
    fail('cutpaste paste did not restore buffer prefix')
  eqField(opens[1].kv, 'selection', 0, 'cutpaste post selection')
  eqField(opens[1].kv, 'clipboard', 1, 'cutpaste post clipboard')
  const by1 = {}
  for (const it of opens[1].items) by1[it.index] = it
  eqField(by1['6'], 'enabled', 0, 'cutpaste post Cut disabled')
  eqField(by1['7'], 'enabled', 0, 'cutpaste post Copy disabled')
  eqField(by1['8'], 'enabled', 1, 'cutpaste post Paste enabled')
  const steps = parseSteps(lines)
  const cutStep = stepValues(steps).find(s => s.command === 'context-menu activate 6')
  if (!cutStep || cutStep.point_offset !== 0)
    fail('cutpaste post-cut point should be 0')
  const pasteStep = stepValues(steps).find(s => s.command === 'context-menu activate 8')
  if (!pasteStep || pasteStep.point_offset !== 5)
    fail('cutpaste post-paste point should be 5')
  const disk = fs.readFileSync(path.join(dir, 'cutpaste', 'work', 'a.txt'), 'utf8')
  if (!disk.startsWith('printf LINE_OK') || !disk.includes('CM_BUFFER_SECRET_160_KEEP'))
    fail('cutpaste mutated unsaved disk file')
}

// ---------- run ----------
{
  const lines = readLines('run')
  const opens = openBlocks(lines)
  // Plain line menu.
  eqField(opens[0].kv, 'code_at_click', 0, 'run plain code_at_click')
  eqField(opens[0].kv, 'items', 11, 'run plain items')
  one(lines, /^info host_context_menu event=action .* item=0 name="Run This Line In Shell" cmd="run this line" enabled=1 ok=1 result=ok /,
      'run line action')
  one(lines, /^info window_request .* op=shell-run .*"surface":"shell","action":"run","command_source":"line","view":"view-1","line":0/,
      'run line request')
  one(lines, /^info host_runline command_source=line line=0 col=-1 start_line=-1 end_line=-1 ok=1 response_ok=1 code= focus=\S+ target_view="view-1" other_pane=0 split_ok=1 source=script$/,
      'run line log')
  one(lines, /^info service_output view=\S+ kind=output surface=shell command="printf LINE_OK" .*status=exited exit=0 /,
      'run line output')
  // Output mode menu.
  const outOpen = opens.find(o => o.kv.surface === 'output')
  if (!outOpen) fail('run output surface menu missing')
  eqField(outOpen.kv, 'editable', 0, 'run output editable')
  const outBy = {}
  for (const it of outOpen.items) outBy[it.name] = it
  if (!outBy['Rerun Command']) fail('run output missing Rerun Command')
  eqField(outBy['Rerun Command'], 'cmd', 'rerun command', 'run output rerun cmd')
  eqField(outBy['Rerun Command'], 'key', 'g', 'run output rerun key')
  eqField(outBy['Rerun Command'], 'enabled', 1, 'run output rerun enabled')
  for (const nm of [ 'Cut', 'Copy', 'Paste', 'Spell Check Word' ])
    if (!outBy[nm] || outBy[nm].enabled !== '0')
      fail('run output item ' + nm + ' should be present disabled')
  if (outBy['Run This Line In Shell'])
    fail('run output unexpectedly offers Run This Line')
  // Inline code menu.
  const inlineOpen = opens.find(o => o.kv.click_line === '2')
  if (!inlineOpen) fail('run inline menu missing')
  eqField(inlineOpen.kv, 'code_at_click', 1, 'run inline code_at_click')
  eqField(inlineOpen.kv, 'click_col', 5, 'run inline click_col')
  eqField(inlineOpen.kv, 'items', 13, 'run inline items')
  const inBy = {}
  for (const it of inlineOpen.items) inBy[it.index] = it
  eqField(inBy['2'], 'name', 'Run This Code In Shell', 'run inline item2 name')
  eqField(inBy['2'], 'cmd', 'run this code in shell', 'run inline item2 cmd')
  eqField(inBy['2'], 'enabled', 1, 'run inline item2 enabled')
  eqField(inBy['3'], 'name', 'Run This Code In Other Pane', 'run inline item3 name')
  eqField(inBy['3'], 'cmd', 'run this code in other pane', 'run inline item3 cmd')
  eqField(inBy['3'], 'enabled', 1, 'run inline item3 enabled')
  one(lines, /^info host_context_menu event=action .* item=2 name="Run This Code In Shell" cmd="run this code in shell" enabled=1 ok=1 result=ok /,
      'run inline code action')
  one(lines, /^info window_request .* op=shell-run .*"command_source":"code","view":"view-1","line":2,"col":5/,
      'run inline code request')
  one(lines, /^info host_runline command_source=code line=2 col=5 start_line=-1 end_line=-1 ok=1 response_ok=1 code= focus=\S+ target_view="view-1" other_pane=0 split_ok=1 source=script$/,
      'run inline code log')
  one(lines, /^info service_output view=\S+ kind=output surface=shell command="printf INLINE_OK" .*status=exited exit=0 /,
      'run inline output')
  // Fenced code menu.
  const fenceOpen = opens.find(o => o.kv.click_line === '4')
  if (!fenceOpen) fail('run fenced menu missing')
  eqField(fenceOpen.kv, 'code_at_click', 1, 'run fenced code_at_click')
  eqField(fenceOpen.kv, 'click_col', 5, 'run fenced click_col')
  eqField(fenceOpen.kv, 'items', 13, 'run fenced items')
  one(lines, /^info window_request .* op=shell-run .*"command_source":"code","view":"view-1","line":4,"col":5/,
      'run fenced code request')
  one(lines, /^info host_runline command_source=code line=4 col=5 start_line=-1 end_line=-1 ok=1 response_ok=1 code= focus=\S+ target_view="view-1" other_pane=0 split_ok=1 source=script$/,
      'run fenced code log')
  one(lines, /^info service_output view=\S+ kind=output surface=shell command="printf CODE_OK" .*status=exited exit=0 /,
      'run fenced output')
  const steps = parseSteps(lines)
  if (steps[6].command !== 'shell-wait 5000' || steps[6].response_ok !== 1 ||
      steps[6].active_kind !== 'output' ||
      steps[6].active_title !== 'Shell: printf LINE_OK')
    fail('run line shell-wait/output focus mismatch: ' + JSON.stringify(steps[6]))
  if (steps[16].command !== 'shell-wait 5000' || steps[16].response_ok !== 1 ||
      steps[16].active_kind !== 'output' ||
      steps[16].active_title !== 'Shell: printf INLINE_OK')
    fail('run inline shell-wait/output focus mismatch')
  if (steps[23].command !== 'shell-wait 5000' || steps[23].response_ok !== 1 ||
      steps[23].active_kind !== 'output' ||
      steps[23].active_title !== 'Shell: printf CODE_OK')
    fail('run fenced shell-wait/output focus mismatch')
}

// ---------- otherpane / otherpane-code ----------
{
  const lines = readLines('otherpane')
  const opens = openBlocks(lines)
  if (opens.length !== 2) fail('otherpane open count ' + opens.length)
  const steps = parseSteps(lines)
  const splits = parsed(lines, 'info host_pane_next_or_split ')
  if (splits.length !== 2) fail('otherpane split branch count ' + splits.length)
  eqField(splits[0], 'branch', 'split', 'otherpane first branch')
  eqField(splits[0], 'panes_before', 1, 'otherpane first panes_before')
  eqField(splits[0], 'panes', 2, 'otherpane first panes')
  eqField(splits[1], 'branch', 'next', 'otherpane second branch')
  eqField(splits[1], 'panes_before', 2, 'otherpane second panes_before')
  eqField(splits[1], 'panes', 2, 'otherpane second panes')
  const acts = parsed(lines, 'info host_context_menu event=action ')
  if (acts.length !== 2) fail('otherpane action count ' + acts.length)
  for (const a of acts) {
    eqField(a, 'item', 1, 'otherpane action item')
    eqField(a, 'cmd', 'run this line in other pane', 'otherpane action cmd')
    eqField(a, 'ok', 1, 'otherpane action ok')
    eqField(a, 'focus_changed', 0, 'otherpane action focus_changed')
  }
  const reqs = lines.filter(l => l.startsWith('info window_request '))
  const runs = reqs.filter(l => l.includes('op=shell-run '))
  if (runs.length !== 2) fail('otherpane shell-run requests ' + runs.length)
  for (const r of runs)
    if (!/"surface":"shell","action":"run","command_source":"line","view":"view-1","line":0/.test(r))
      fail('otherpane shell-run fields wrong: ' + r)
  const runlines = parsed(lines, 'info host_runline ')
  if (runlines.length !== 2) fail('otherpane host_runline count ' + runlines.length)
  for (const r of runlines) {
    eqField(r, 'command_source', 'line', 'otherpane runline source')
    eqField(r, 'line', 0, 'otherpane runline line')
    eqField(r, 'target_view', 'view-1', 'otherpane runline target')
    eqField(r, 'other_pane', 1, 'otherpane runline other_pane')
    eqField(r, 'split_ok', 1, 'otherpane runline split_ok')
    eqField(r, 'ok', 1, 'otherpane runline ok')
  }
  const outs = lines.filter(l => l.includes('info service_output ') &&
    l.includes('command="printf LINE_OK"') && l.includes('status=exited exit=0'))
  if (outs.length < 2) fail('otherpane outputs did not finish: ' + outs.length)
  const focusPane1 = reqs.filter(l => l.includes('op=focus ') && l.includes('"pane":"pane-0"'))
  if (focusPane1.length < 2)
    fail('otherpane did not refocus clicked pane: ' + focusPane1.length)
  const splitReqIdx = reqs.findIndex(l => l.includes('op=pane '))
  const runReqIdx = reqs.findIndex(l => l.includes('op=shell-run '))
  if (splitReqIdx < 0 || runReqIdx < 0 || splitReqIdx > runReqIdx)
    fail('otherpane split did not precede shell-run')
  if (steps[8].command !== 'context-menu activate 1' ||
      steps[8].active_kind !== 'editable' ||
      steps[8].active_title !== 'a.txt' || steps[8].active_pane !== 'pane-0' ||
      steps[8].panes !== 2)
    fail('otherpane final refocus/clicked-pane mismatch: ' + JSON.stringify(steps[8]))
  const lastStep = steps[steps.length - 1]
  if (!lastStep || lastStep.command !== 'context-menu status' ||
      lastStep.active_kind !== 'editable' || lastStep.active_title !== 'a.txt' ||
      lastStep.active_pane !== 'pane-0')
    fail('otherpane final status not on clicked editable pane')

  // otherpane-code
  const cLines = readLines('otherpane-code')
  const cOpen = openBlocks(cLines)
  eqField(cOpen[0].kv, 'code_at_click', 1, 'otherpane-code code_at_click')
  eqField(cOpen[0].kv, 'items', 13, 'otherpane-code items')
  one(cLines, /^info host_context_menu event=action .* item=3 name="Run This Code In Other Pane" cmd="run this code in other pane" enabled=1 ok=1 result=ok /,
      'otherpane-code action')
  one(cLines, /^info window_request .* op=pane .*"action":"split","orientation":"horizontal"/,
      'otherpane-code split request')
  one(cLines, /^info window_request .* op=shell-run .*"command_source":"code","view":"view-1","line":2,"col":5/,
      'otherpane-code shell-run request')
  one(cLines, /^info host_runline command_source=code line=2 col=5 .* target_view="view-1" other_pane=1 split_ok=1 source=script$/,
      'otherpane-code host_runline')
  one(cLines, /^info service_output view=\S+ kind=output surface=shell command="printf INLINE_OK" .*status=exited exit=0 /,
      'otherpane-code output')
  const cSteps = parseSteps(cLines)
  const cLast = cSteps[cSteps.length - 1]
  if (cLast.active_kind !== 'editable' || cLast.active_title !== 'a.txt' ||
      cLast.active_pane !== 'pane-0' || cLast.panes !== 2)
    fail('otherpane-code final refocus mismatch')
}

// ---------- spell / spell-split ----------
{
  const sl = readLines('spell')
  const so = openBlocks(sl)
  if (so.length !== 2) fail('spell open count ' + so.length)
  eqField(so[0].kv, 'click_line', 0, 'spell open line')
  eqField(so[0].kv, 'click_col', 1, 'spell open col')
  eqField(so[1].kv, 'click_line', 1, 'spell second open line')
  eqField(so[1].kv, 'click_col', 1, 'spell second open col')
  one(sl, /^info spell_click surface=editable context=service context_menu=click fallback=none no_mutation=1 source=context$/,
      'spell click context log')
  one(sl, /^info spell_check mode=click surface=editable context=service result=ok status=ok word_len=5 suggestions=0 alternatives=0 truncated=0 reason=- line=0 col=1 no_raw_word=1 source=context$/,
      'spell click known word')
  one(sl, /^info host_say source=spell .* text="OK"$/,
      'spell click say OK')
  one(sl, /^info spell_check mode=click surface=editable context=service result=suggestions status=suggestions word_len=4 /,
      'spell click suggestion')
  one(sl, /^info host_yell source=spell /, 'spell click yell')
  const sacts = parsed(sl, 'info host_context_menu event=action ')
  if (sacts.length !== 2) fail('spell action count ' + sacts.length)
  for (const a of sacts) {
    eqField(a, 'item', 10, 'spell action item')
    eqField(a, 'cmd', 'spell check word at click', 'spell action cmd')
    eqField(a, 'ok', 1, 'spell action ok')
  }
  const ssteps = parseSteps(sl)
  for (const k of Object.keys(ssteps)) {
    if (Number(k) < 2) continue
    const st = ssteps[k]
    if (st.point_offset !== 0 || st.seq !== 3)
      fail('spell menu mutated point/seq: ' + st.command)
  }
  const sStatuses = parsed(sl, 'info host_context_menu_status ')
  if (sStatuses.length < 4 || sStatuses[1].active !== '0' ||
      sStatuses[3].active !== '0')
    fail('spell menu status active/cancel mismatch')

  const ssl = readLines('spell-split')
  const sso = openBlocks(ssl)[0]
  eqField(sso.kv, 'pane', 'pane-0', 'spell-split clicked pane')
  eqField(sso.kv, 'view', 'view-1', 'spell-split clicked view')
  eqField(sso.kv, 'click_line', 0, 'spell-split line')
  one(ssl, /^info host_context_menu event=focus pane=pane-0 source=script$/,
      'spell-split focus clicked pane')
  one(ssl, /^info spell_check mode=click surface=editable context=service result=ok status=ok word_len=5 suggestions=0 alternatives=0 truncated=0 reason=- line=0 col=1 no_raw_word=1 source=context$/,
      'spell-split clicked-pane word')
  one(ssl, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=10 name="Spell Check Word" cmd="spell check word at click" enabled=1 ok=1 result=ok focus_changed=1 source=script no_mutation=0$/,
      'spell-split action')
  const sss = parseSteps(ssl)
  const sLast = sss[sss.length - 1]
  if (!sLast || sLast.focus !== 'view-1' || sLast.active_pane !== 'pane-0' ||
      sLast.active_title !== 'c.txt')
    fail('spell-split final focus/title mismatch')
}

// ---------- split-copy / parent / bury ----------
{
  const sl = readLines('split-copy')
  const so = openBlocks(sl)[0]
  eqField(so.kv, 'pane', 'pane-0', 'split-copy pane')
  eqField(so.kv, 'view', 'view-1', 'split-copy view')
  eqField(so.kv, 'focused', 0, 'split-copy focused')
  eqField(so.kv, 'fallback', 0, 'split-copy fallback')
  eqField(so.kv, 'selection', 1, 'split-copy selection')
  one(sl, /^info host_context_menu event=focus pane=pane-0 source=script$/,
      'split-copy focus target')
  one(sl, /^info window_request .* op=focus .*"pane":"pane-0"/,
      'split-copy focus request')
  one(sl, /^info service_clipboard id=\S+ action=copy bytes=5$/,
      'split-copy clipboard from clicked pane')
  one(sl, /^info clipboard action=copy source=command ok=1 bytes=5$/,
      'split-copy clipboard action')
  one(sl, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=7 name="Copy" cmd="copy" enabled=1 ok=1 result=ok focus_changed=1 source=script no_mutation=0$/,
      'split-copy action')
  const ss = parseSteps(sl)
  const sStatus = stepValues(ss).find(s => s.command === 'context-menu status')
  if (!sStatus || sStatus.focus !== 'view-2' || sStatus.active_pane !== 'pane-1')
    fail('split-copy status should still show focused pane-1')
  const sAct = stepValues(ss).find(s => s.command === 'context-menu activate 7')
  if (!sAct || sAct.focus !== 'view-1' || sAct.active_pane !== 'pane-0' ||
      sAct.active_title !== 'a.txt' || sAct.point_offset !== 5)
    fail('split-copy activate did not target clicked pane')

  const pl = readLines('parent')
  const po = openBlocks(pl)[0]
  eqField(po.kv, 'pane', 'pane-0', 'parent pane')
  eqField(po.kv, 'focused', 0, 'parent focused')
  one(pl, /^info host_context_menu event=select item=3 name="⋀" cmd="parent" key="" enabled=1 source=key$/,
      'parent keyboard select')
  one(pl, /^info host_context_menu event=focus pane=pane-0 source=key$/,
      'parent focus target source key')
  one(pl, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=3 name="⋀" cmd="parent" enabled=1 ok=1 result=ok focus_changed=1 source=key no_mutation=0$/,
      'parent action')
  one(pl, /^info window_request .* op=open-dir .*"path":".*\/work".*"replace":true,"reveal":".*\/work\/a.txt"/,
      'parent open-dir request')
  const ps = parseSteps(pl)
  const pLast = ps[ps.length - 1]
  if (!pLast || pLast.focus !== 'view-0' || pLast.active_pane !== 'pane-0' ||
      pLast.active_kind !== 'listing' || pLast.panes !== 2)
    fail('parent final state mismatch')

  const bl = readLines('bury')
  const bo = openBlocks(bl)[0]
  eqField(bo.kv, 'pane', 'pane-0', 'bury pane')
  eqField(bo.kv, 'focused', 0, 'bury focused')
  one(bl, /^info host_context_menu event=focus pane=pane-0 source=script$/,
      'bury focus target')
  one(bl, /^info window_request .* op=bury /, 'bury request')
  one(bl, /^info host_bury action=bury source=command ok=1 result=ok reason= buried=view-1 focus=view-2 /,
      'bury host log')
  one(bl, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=4 name="⟱" cmd="bury" enabled=1 ok=1 result=ok focus_changed=1 source=script no_mutation=0$/,
      'bury action')
  const bs = parseSteps(bl)
  const bLast = bs[bs.length - 1]
  if (!bLast || bLast.active_pane !== 'pane-0' || bLast.focus !== 'view-2' ||
      bLast.active_title !== 'b.txt')
    fail('bury final state mismatch')
}

// ---------- dir ----------
{
  const lines = readLines('dir')
  const o = openBlocks(lines)[0]
  eqField(o.kv, 'pane', 'pane-0', 'dir open pane')
  eqField(o.kv, 'view', 'view-0', 'dir open view')
  eqField(o.kv, 'surface', 'dir', 'dir open surface')
  eqField(o.kv, 'editable', 0, 'dir open editable')
  eqField(o.kv, 'focused', 1, 'dir open focused')
  eqField(o.kv, 'click_line', 0, 'dir open click_line')
  eqField(o.kv, 'click_col', 0, 'dir open click_col')
  eqField(o.kv, 'has_click', 0, 'dir open has_click')
  eqField(o.kv, 'selection', 0, 'dir open selection')
  eqField(o.kv, 'clipboard', 0, 'dir open clipboard')
  eqField(o.kv, 'items', 12, 'dir open items')
  const expect = [
    [ 0, 'item', 'Edit', 'dir edit', 'e', 1 ],
    [ 1, 'item', 'Open in Other Pane', 'dir open other pane', 'o', 1 ],
    [ 2, 'item', 'Refresh', 'dir refresh', 'g', 1 ],
    [ 3, 'separator', '', '', '', 0 ],
    [ 4, 'icon-parent', '⋀', 'parent', '', 1 ],
    [ 5, 'icon-bury', '⟱', 'bury', '', 1 ],
    [ 6, 'separator', '', '', '', 0 ],
    [ 7, 'item', 'Cut', 'cut', 'C-w', 0 ],
    [ 8, 'item', 'Copy', 'copy', 'A-w', 0 ],
    [ 9, 'item', 'Paste', 'paste', 'C-y', 0 ],
    [ 10, 'separator', '', '', '', 0 ],
    [ 11, 'item', 'Spell Check Word', 'spell check word at click', '', 0 ]
  ]
  for (let i = 0; i < expect.length; i++) {
    const it = o.items[i]
    const ex = expect[i]
    eqField(it, 'kind', ex[1], 'dir item ' + i + ' kind')
    eqField(it, 'name', ex[2], 'dir item ' + i + ' name')
    eqField(it, 'cmd', ex[3], 'dir item ' + i + ' cmd')
    eqField(it, 'key', ex[4], 'dir item ' + i + ' key')
    eqField(it, 'enabled', ex[5], 'dir item ' + i + ' enabled')
  }
  none(lines, /host_context_menu_item .*name="Run This/,
       'dir run items absent')
  none(lines, /host_context_menu .*event=action/, 'dir cancel only')
  one(lines, /^info host_context_menu event=cancel reason=script source=script .* no_mutation=1$/,
      'dir cancel')
}

// ---------- clamp / narrow / tiny / cursor ----------
{
  const cl = readLines('clamp')
  const co = openBlocks(cl)
  if (co.length !== 2) fail('clamp open count ' + co.length)
  eqField(co[0].kv, 'click_x', 760, 'clamp click_x')
  eqField(co[0].kv, 'click_y', 380, 'clamp click_y')
  eqField(co[0].kv, 'x', 504, 'clamp x')
  eqField(co[0].kv, 'y', 209, 'clamp y')
  eqField(co[0].kv, 'w', 286, 'clamp w')
  eqField(co[0].kv, 'h', 181, 'clamp h')
  eqField(co[0].kv, 'pane', 'pane-0', 'clamp first pane')
  eqField(co[1].kv, 'pane', 'pane-1', 'clamp split pane')
  eqField(co[1].kv, 'view', 'view-2', 'clamp split view')
  eqField(co[1].kv, 'focused', 1, 'clamp split focused')
  eqField(co[1].kv, 'x', 504, 'clamp split x')
  eqField(co[1].kv, 'y', 209, 'clamp split y')
  eqField(co[1].kv, 'w', 286, 'clamp split w')
  eqField(co[1].kv, 'h', 181, 'clamp split h')
  for (const o of co)
    if (int(o.kv, 'x') < 0 || int(o.kv, 'y') < 0 ||
        int(o.kv, 'x') + int(o.kv, 'w') > 800 ||
        int(o.kv, 'y') + int(o.kv, 'h') > 400)
      fail('clamp menu outside window')
  canvasCheck(readPPM(path.join(dir, 'clamp', 'final.ppm')), 800, 400, 'clamp final')

  const nl = readLines('narrow')
  const no = openBlocks(nl)
  eqField(no[0].kv, 'click_x', 60, 'narrow click_x')
  eqField(no[0].kv, 'click_y', 60, 'narrow click_y')
  eqField(no[0].kv, 'x', 60, 'narrow x')
  eqField(no[0].kv, 'y', 10, 'narrow y')
  eqField(no[0].kv, 'w', 286, 'narrow w')
  eqField(no[0].kv, 'h', 140, 'narrow h')
  eqField(no[0].kv, 'content_h', 176, 'narrow content_h')
  eqField(no[0].kv, 'view_h', 135, 'narrow view_h')
  eqField(no[0].kv, 'max_scroll', 41, 'narrow max_scroll')
  eqField(no[0].kv, 'scroll', 0, 'narrow scroll')
  const narrowBy = {}
  for (const it of no[0].items) narrowBy[it.index] = it
  eqField(narrowBy['10'], 'visible', 0, 'narrow bottom item initially clipped')
  eqField(narrowBy['7'], 'visible', 1, 'narrow Copy visible')
  one(nl, /^info host_context_menu event=select item=10 name="Spell Check Word" cmd="spell check word at click" key="" enabled=1 source=script$/,
      'narrow bottom auto-scroll select')
  const ns = parsed(nl, 'info host_context_menu_status ')
  if (!ns.some(s => s.active === '1' && s.selected === '10' && s.scroll === '41' &&
                     s.max_scroll === '41'))
    fail('narrow select 10 scroll status missing')
  if (!ns.some(s => s.active === '1' && s.selected === '0' && s.scroll === '0'))
    fail('narrow Home scroll reset status missing')
  one(nl, /^info host_context_menu event=cancel reason=escape source=script .* no_mutation=1$/,
      'narrow Escape cancel')
  one(nl, /^info host_context_menu event=disabled pane=pane-0 view=view-1 surface=editable item=7 name="Copy" cmd="copy" enabled=0 ok=0 result=disabled no_mutation=1 source=script$/,
      'narrow disabled pointer click')
  one(nl, /^info host_context_menu_status active=1 pane=pane-0 view=view-1 surface=editable selected=-1 hover=7 items=11 scroll=0 max_scroll=41 /,
      'narrow disabled keeps menu open')
  one(nl, /^info host_context_menu event=scroll pane=pane-0 view=view-1 scroll=2 max_scroll=41 source=pointer$/,
      'narrow wheel axis scroll')
  const narrowRenders = parsed(nl, 'info host_context_menu event=render ')
  if (!narrowRenders.some(r => r.x === '60' && r.y === '10' && r.w === '286' && r.h === '140' &&
                                r.scroll === '0'))
    fail('narrow initial render geometry missing')
  if (!narrowRenders.some(r => r.clip === 'partial'))
    fail('narrow partial menu render missing')
  canvasCheck(readPPM(path.join(dir, 'narrow', 'final.ppm')), 400, 160, 'narrow final')

  const tl = readLines('tiny')
  const to = openBlocks(tl)[0]
  eqField(to.kv, 'x', 10, 'tiny x')
  eqField(to.kv, 'y', 10, 'tiny y')
  eqField(to.kv, 'w', 240, 'tiny w')
  eqField(to.kv, 'h', 120, 'tiny h')
  eqField(to.kv, 'max_scroll', 61, 'tiny max_scroll')
  if (int(to.kv, 'x') + int(to.kv, 'w') > 260 ||
      int(to.kv, 'y') + int(to.kv, 'h') > 140)
    fail('tiny menu outside window')
  const ts = parsed(tl, 'info host_context_menu_status ')
  if (!ts.some(s => s.selected === '10' && s.scroll === '61' && s.max_scroll === '61'))
    fail('tiny select bottom auto-scroll status missing')
  canvasCheck(readPPM(path.join(dir, 'tiny', 'final.ppm')), 260, 140, 'tiny final')

  const cr = readLines('cursor')
  const curs = parsed(cr, 'info host_cursor ')
  if (curs.length < 3) fail('cursor probes missing')
  eqField(curs[0], 'kind', 'pointer', 'cursor enabled item kind')
  eqField(curs[0], 'x', '200.00', 'cursor enabled x')
  eqField(curs[0], 'y', '74.00', 'cursor enabled y')
  eqField(curs[1], 'kind', 'default', 'cursor disabled item kind')
  eqField(curs[2], 'kind', 'default', 'cursor outside kind')
  one(cr, /^info host_context_menu event=cancel reason=script source=script .* no_mutation=1$/,
      'cursor cancel')
  // narrow cursor probe is not present; remove accidental requirement above
}

// ---------- scale2 ----------
{
  const lines = readLines('scale2')
  one(lines, /^info viewport cols=\d+ rows=\d+ scale=2 /, 'scale2 viewport')
  const opens = openBlocks(lines)
  const o = opens[0].kv
  eqField(o, 'scale', 2, 'scale2 open scale')
  eqField(o, 'click_x', 120, 'scale2 click_x physical')
  eqField(o, 'click_y', 120, 'scale2 click_y physical')
  eqField(o, 'x', 120, 'scale2 x')
  eqField(o, 'y', 120, 'scale2 y')
  eqField(o, 'border', 2, 'scale2 border')
  eqField(o, 'row_h', 45, 'scale2 row_h')
  eqField(o, 'content_h', 345, 'scale2 content_h')
  eqField(o, 'view_h', 345, 'scale2 view_h')
  eqField(o, 'items', 11, 'scale2 items')
  eqField(o, 'selection', 1, 'scale2 selection')
  if (int(o, 'w') <= 286 || int(o, 'h') !== 355)
    fail('scale2 menu width/height not scaled: ' + o.w + 'x' + o.h)
  if (int(o, 'x') + int(o, 'w') > 1600 || int(o, 'y') + int(o, 'h') > 800)
    fail('scale2 menu outside physical window')
  one(lines, /^info host_cursor kind=pointer .* source=probe x=200\.00 y=175\.00$/,
      'scale2 cursor probe pointer')
  one(lines, /^info host_context_menu event=hover item=7 name="Copy" cmd="copy" key="A-w" enabled=1 source=script$/,
      'scale2 hover Copy')
  one(lines, /^info host_context_menu event=action pane=pane-0 view=view-1 surface=editable item=7 name="Copy" cmd="copy" enabled=1 ok=1 result=ok focus_changed=0 source=script no_mutation=0$/,
      'scale2 pointer action')
  one(lines, /^info clipboard action=copy source=command ok=1 bytes=5$/,
      'scale2 copy clipboard')
  const renders = parsed(lines, 'info host_context_menu event=render ')
  if (!renders.some(r => r.scale === '2' && r.theme === 'dark' &&
                           r.hover === '7' && r.bg_rgb === '21,65,75' &&
                           r.border_rgb === '38,139,210' &&
                           r.selected_rgb === '8,62,85'))
    fail('scale2 render palette/geometry log missing')
  const im = readPPM(path.join(dir, 'scale2', 'final.ppm'))
  canvasCheck(im, 1600, 800, 'scale2 final')
  const steps = parseSteps(lines)
  if (steps[10].point_offset !== 5 || steps[10].active_title !== 'a.txt')
    fail('scale2 pointer action changed point/pan')
  const st = parsed(lines, 'info host_context_menu_status ')
  if (!st.some(s => s.active === '1') || st[st.length - 1].active !== '0')
    fail('scale2 status active/open state mismatch')
}

// ---------- palettes + parity ----------
{
  const palettes = {
    'dark': [ '21,65,75', '38,139,210', '8,62,85' ],
    'light': [ '238,232,213', '38,139,210', '203,225,223' ],
    'modern-dark': [ '39,41,45', '88,166,255', '24,57,96' ],
    'modern-light': [ '234,234,234', '9,105,218', '209,222,238' ]
  }
  const ppmHashes = {}
  for (const theme of Object.keys(palettes)) {
    const name = 'pal-' + theme
    const lines = readLines(name)
    const o = openBlocks(lines)[0]
    eqField(o.kv, 'theme', theme, name + ' open theme')
    eqField(o.kv, 'code_at_click', 1, name + ' code_at_click')
    eqField(o.kv, 'click_line', 3, name + ' click_line')
    eqField(o.kv, 'click_col', 5, name + ' click_col')
    eqField(o.kv, 'items', 13, name + ' items')
    eqField(o.kv, 'rows', 13, name + ' rows')
    eqField(o.kv, 'w', 286, name + ' w')
    eqField(o.kv, 'h', 227, name + ' h')
    eqField(o.kv, 'selection', 1, name + ' selection')
    const renders = parsed(lines, 'info host_context_menu event=render ')
    const r = renders[renders.length - 1]
    if (!r) fail(name + ' missing render log')
    eqField(r, 'theme', theme, name + ' render theme')
    eqField(r, 'scale', 1, name + ' render scale')
    eqField(r, 'x', 100, name + ' render x')
    eqField(r, 'y', 104, name + ' render y')
    eqField(r, 'w', 286, name + ' render w')
    eqField(r, 'h', 227, name + ' render h')
    eqField(r, 'rows', 13, name + ' render rows')
    eqField(r, 'items', 13, name + ' render items')
    eqField(r, 'selected', 9, name + ' render selected')
    eqField(r, 'bg_rgb', palettes[theme][0], name + ' render bg')
    eqField(r, 'border_rgb', palettes[theme][1], name + ' render border')
    eqField(r, 'selected_rgb', palettes[theme][2], name + ' render selected rgb')
    const im = readPPM(path.join(dir, name, 'final.ppm'))
    canvasCheck(im, 800, 400, name + ' final')
    if (im.data.includes(Buffer.from('CONTEXT_MENU_ENV_SECRET_160_f3a9')))
      fail(name + ' PPM leaked env secret')
    const bg = palettes[theme][0].split(',').map(Number)
    const border = palettes[theme][1].split(',').map(Number)
    const sel = palettes[theme][2].split(',').map(Number)
    const x = 100, y = 104, w = 286, h = 227
    if (x < 0 || y < 0 || x + w > im.w || y + h > im.h)
      fail(name + ' menu rect outside PPM')
    const bgCount = countColor(im, bg, x, y, x + w, y + h)
    const borderCount = countColor(im, border, x, y, x + w, y + h)
    const selCount = countColor(im, sel, x, y, x + w, y + h)
    if (bgCount < 1000) fail(name + ' PPM bg pixels=' + bgCount)
    if (borderCount < 500) fail(name + ' PPM border pixels=' + borderCount)
    if (selCount < 500) fail(name + ' PPM selected pixels=' + selCount)
    // Selected row is item index 9 (Copy) from its open item rect.
    const itemSelRow = o.items.find(it => Number(it.index) === 9)
    if (!itemSelRow) fail(name + ' item9 missing')
    const itemSel = countColor(im, sel, int(itemSelRow, 'x'), int(itemSelRow, 'y'),
                               int(itemSelRow, 'x') + int(itemSelRow, 'w'),
                               int(itemSelRow, 'y') + int(itemSelRow, 'h'))
    if (itemSel < 500) fail(name + ' Copy row selected fill pixels=' + itemSel)
    ppmHashes[theme] = im.data.toString('base64').slice(0, 64) + ':' + im.data.length
  }
  const vals = Object.values(ppmHashes)
  if (new Set(vals).size !== vals.length)
    fail('palette reconstructed PPMs are not distinct')

  for (const name of [ 'parity-partial', 'parity-full' ]) {
    const lines = readLines(name)
    const renders = parsed(lines, 'info host_context_menu event=render ')
    if (!renders.length) fail(name + ' missing menu render logs')
    if (name === 'parity-partial') {
      if (!renders.some(r => r.clip === 'partial'))
        fail('parity-partial had no partial menu render')
      if (!renders.some(r => r.clip === 'full'))
        fail('parity-partial had no full menu render')
    }
    else {
      if (renders.some(r => r.clip === 'partial'))
        fail('parity-full emitted partial menu render')
      if (!renders.some(r => r.clip === 'full'))
        fail('parity-full had no full menu render')
    }
    if (!renders.some(r => r.selected === '9' && r.bg_rgb === '21,65,75'))
      fail(name + ' selected render missing')
    if (!renders.some(r => r.hover === '10'))
      fail(name + ' hover render missing')
    if (!renders.some(r => r.selected === '12'))
      fail(name + ' next keyboard selected=12 render missing')
    const cancels = parsed(lines, 'info host_context_menu event=cancel ')
    if (!cancels.some(c => c.reason === 'script' && c.source === 'script'))
      fail(name + ' script cancel missing')
    if (!cancels.some(c => c.reason === 'scroll' && c.source === 'script'))
      fail(name + ' scroll cancel missing')
    const steps = parseSteps(lines)
    const last = steps[steps.length - 1]
    if (!last || last.command !== 'context-menu status')
      fail(name + ' final status step missing')
  }
}

// ---------- invalidate / resize ----------
{
  const il = readLines('invalidate')
  const io = openBlocks(il)[0]
  eqField(io.kv, 'pane', 'pane-1', 'invalidate open pane')
  eqField(io.kv, 'view', 'view-2', 'invalidate open view')
  eqField(io.kv, 'focused', 1, 'invalidate open focused')
  eqField(io.kv, 'surface', 'editable', 'invalidate open surface')
  eqField(io.kv, 'click_x', 500, 'invalidate click_x')
  eqField(io.kv, 'click_y', 60, 'invalidate click_y')
  one(il, /^info host_context_menu event=cancel reason=view_changed source=validate pane=pane-1 view=view-2 surface=editable selected=-1 hover=-1 no_mutation=1$/,
      'invalidate view_changed cancel')
  const is = parsed(il, 'info host_context_menu_status ')
  if (is[0].active !== '1' || is[is.length - 1].active !== '0')
    fail('invalidate status active sequence mismatch')
  const ist = parseSteps(il)
  const iLast = ist[ist.length - 1]
  if (!iLast || iLast.active_title !== 'a.txt' || iLast.focus !== 'view-1')
    fail('invalidate close buffer final focus mismatch')

  const rl = readLines('resize')
  one(rl, /^info toplevel_configure width=1024 height=\d+ maximized=1 /,
      'resize maximize configure')
  one(rl, /^info host_context_menu event=open source=script .* click_x=60 click_y=60 /,
      'resize open menu')
  one(rl, /^info host_context_menu event=cancel reason=resize source=resize pane=pane-0 view=view-1 surface=editable selected=-1 hover=-1 no_mutation=1$/,
      'resize cancel event')
  one(rl, /^info host_detach reason=exit_after_ms$/, 'resize host detach')
  one(rl, /^info window_control action=maximize source=pointer which=2 ok=1$/,
      'resize maximize control')
}

// ---------- core ----------
{
  const lines = readLines('core')
  const opens = openBlocks(lines)
  if (opens.length !== 2) fail('core open count ' + opens.length)
  const cmdOpen = opens[0]
  eqField(cmdOpen.kv, 'source', 'command', 'core command open source')
  eqField(cmdOpen.kv, 'pane', '-', 'core open pane dash')
  eqField(cmdOpen.kv, 'view', '-', 'core open view dash')
  eqField(cmdOpen.kv, 'surface', 'core', 'core open surface')
  eqField(cmdOpen.kv, 'editable', 1, 'core open editable')
  eqField(cmdOpen.kv, 'focused', 0, 'core open focused')
  eqField(cmdOpen.kv, 'pane_known', 0, 'core open pane_known')
  eqField(cmdOpen.kv, 'view_known', 0, 'core open view_known')
  eqField(cmdOpen.kv, 'items', 5, 'core open items')
  eqField(cmdOpen.kv, 'x', 47, 'core fallback x')
  eqField(cmdOpen.kv, 'y', 38, 'core fallback y')
  eqField(cmdOpen.kv, 'w', 176, 'core open w')
  eqField(cmdOpen.kv, 'h', 102, 'core open h')
  const expect = [
    [ 0, 'Cut', 'cut', 'C-w' ],
    [ 1, 'Copy', 'copy', 'A-w' ],
    [ 2, 'Paste', 'paste', 'C-y' ],
    [ 3, '', '', '' ],
    [ 4, 'Spell Check Word', 'spell check word at click', '' ]
  ]
  for (let i = 0; i < expect.length; i++) {
    const it = cmdOpen.items[i]
    eqField(it, 'name', expect[i][1], 'core item ' + i + ' name')
    eqField(it, 'cmd', expect[i][2], 'core item ' + i + ' cmd')
    if (i !== 3) eqField(it, 'key', expect[i][3], 'core item ' + i + ' key')
    eqField(it, 'enabled', i === 4 ? 1 : 0,
            'core item ' + i + (i === 4 ? ' enabled' : ' disabled'))
  }
  none(lines, /host_context_menu_item .*name="(parent|bury|Run This|Annotate|Hex|Inspect|Dom)/,
       'core omitted service items')
  one(lines, /^info host_command kind=execute command="context menu" source=direct context=core ok=1 result=ok response_ok=1 seq=0 reason=ok mode=core$/,
      'core context menu command')
  one(lines, /^info host_context_menu_status active=1 pane=- view=- surface=core selected=-1 hover=-1 items=5 /,
      'core status active')
  one(lines, /^info host_context_menu event=cancel reason=script source=script pane=- view=- surface=core selected=-1 hover=-1 no_mutation=1$/,
      'core cancel')
  const ro = opens[1]
  eqField(ro.kv, 'source', 'script', 'core right-click source')
  eqField(ro.kv, 'surface', 'core', 'core right-click surface')
  eqField(ro.kv, 'x', 60, 'core right-click x')
  eqField(ro.kv, 'y', 60, 'core right-click y')
  one(lines, /^info host_command_list index=\d+ name="context menu" key="" contexts=service,core description="Open the right-click context menu at the pointer" modes=global$/,
      'core command list context menu')
  one(lines, /^info host_context_menu event=select item=4 name="Spell Check Word" cmd="spell check word at click" key="" enabled=1 source=script$/,
      'core menu keyboard select Spell')
  const steps = parseSteps(lines)
  for (const n of Object.keys(steps)) {
    const s = steps[n]
    if (s.point_offset !== 0 || s.active_title !== '')
      fail('core context menu mutated point/title: ' + s.command)
  }
  canvasCheck(readPPM(path.join(dir, 'core', 'final.ppm')), 800, 400, 'core final')
}

// ---------- cmdpar ----------
{
  const lines = readLines('cmdpar')
  one(lines, /^info profile_config loaded=1 profile=P160 places=0 roots=0 commands=0 bindings=1 warnings=0 font_size_applied=0$/,
      'cmdpar profile load')
  one(lines, /^info host_command_list index=\d+ name="context menu" key="" contexts=service,core description="Open the right-click context menu at the pointer" modes=global$/,
      'cmdpar command list')
  one(lines, /^info host_command kind=execute command="context menu" source=direct context=service ok=1 result=ok /,
      'cmdpar direct command run')
  one(lines, /^info profile_binding key="F5" command="context menu" source=key$/,
      'cmdpar profile binding')
  one(lines, /^info host_command kind=execute command="context menu" source=key context=service ok=1 result=ok /,
      'cmdpar profile key execute')
  one(lines, /^info execute_overlay active=1 kind=execute needle="context menu" count=1 selection=0 command="context menu" results="context menu"/,
      'cmdpar A-x filter')
  one(lines, /^info host_command kind=execute command="context menu" source=prompt context=service ok=1 result=ok /,
      'cmdpar A-x execute')
  one(lines, /^info describe_key key="F5" command="context menu" desc="Open the right-click context menu at the pointer" context="service" mode=editable found=1$/,
      'cmdpar describe-key report')
  one(lines, /^info describe_key_view_open ok=1 active=1 pane=pane-0 key="F5" command="context menu" desc="Open the right-click context menu at the pointer" context=service mode=editable surface=global found=1 source_file="host-wayland\/host_commands.c" source_line=unavailable source_available=1 s_binding=source /,
      'cmdpar describe-key view')
  one(lines, /^info describe_key_line index=1 text="Command: context menu" source=key$/,
      'cmdpar describe-key command line')
  one(lines, /^info execute_overlay active=1 kind=describe-command needle="context menu" count=1 selection=0 command="context menu" results="context menu"/,
      'cmdpar describe-command filter')
  const opens = openBlocks(lines)
  if (opens.length < 3) fail('cmdpar open count ' + opens.length)
  for (const o of opens) {
    eqField(o.kv, 'pane', 'pane-0', 'cmdpar open pane')
    eqField(o.kv, 'surface', 'editable', 'cmdpar open surface')
    eqField(o.kv, 'items', 11, 'cmdpar open items')
  }
  one(lines, /^info host_command kind=execute command="context menu" source=direct context=service ok=1 result=ok /,
      'cmdpar direct open')
  const sts = parsed(lines, 'info host_context_menu_status ')
  const cancels = parsed(lines, 'info host_context_menu event=cancel ')
  if (sts.filter(s => s.active === '1').length < 3 ||
      cancels.length < 3)
    fail('cmdpar active/cancel status sequence mismatch')
}

// ---------- global redaction across every context log ----------
{
  const root = dir
  for (const ent of fs.readdirSync(root)) {
    const d = path.join(root, ent)
    if (!fs.statSync(d).isDirectory()) continue
    for (const f of [ 'out', 'err' ]) {
      const p = path.join(d, f)
      if (!fs.existsSync(p)) continue
      const lines = fs.readFileSync(p, 'utf8').split('\n')
      const ctx = lines.filter(l => /^info (host_context_menu|host_context_menu_item|host_context_menu_status|host_runline|host_cursor)/.test(l))
      noControls(ctx, ent + '/' + f)
      for (const l of ctx) {
        if (l.includes('CM_BUFFER_SECRET_160_KEEP') ||
            l.includes('CONTEXT_MENU_ENV_SECRET_160_f3a9'))
          fail('context log leaked secret/content in ' + ent + '/' + f + ': ' + l)
      }
    }
  }
  if (grepFixed(path.join(dir, 'basic', 'out'), 'CM_BUFFER_SECRET_160_KEEP') !==
      fs.readFileSync(path.join(dir, 'basic', 'out'), 'utf8').split('\n')
        .filter(l => l.startsWith('info service_text=') && l.includes('CM_BUFFER_SECRET_160_KEEP')).length)
    fail('unexpected buffer sentinel outside service_text logs')
}
function grepFixed(file, needle) {
  return fs.readFileSync(file, 'utf8').split('\n').filter(l => l.includes(needle)).length
}
NODE

if grep -aFq "$CM_FILE_SECRET" "$CM_DIR"/*/final.ppm "$CM_DIR"/*/steps/*.ppm 2>/dev/null; then
  fail "buffer sentinel leaked into PPM"
fi

echo "test: PASS 184 native right-click context menu (items/actions/keyboard/pointer/panes/Dir/clamp/scale2/palettes/parity/invalidation/parity/core/redaction)"
