#!/bin/sh
# weight: 10000 (runner scheduling hint; see tests/run.sh)
# Headless acceptance test for native indentation / comment region / trailing
# whitespace editing commands: keyboard shortcuts (Tab, C-x Tab, C-c ;, A-z),
# command table/A-x/describe-key, script hooks, mark/point region selection,
# mixed tabs/CRLF/UTF-8 byte-exact save, single-step undo/redo, per-language
# comment/uncomment roundtrips, flush/keep lines, horizontal scrolling
# (keys/script/click/reveal/clamp/PPM/clipping), read-only Code/Dir safety,
# legacy + windowed service views, and token non-leak.
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=$(cd .. && pwd)
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.sh"

if [ ! -x "$BIN" ]; then
  make
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-editops.$$"
WESTON_PID=""
SVC_PID=""
MODE_PIDS=""

cleanup() {
  for p in ${MODE_PIDS:-}; do
    kill -TERM "$p" 2>/dev/null || true
  done
  for p in ${MODE_PIDS:-}; do
    wait "$p" 2>/dev/null || true
  done
  MODE_PIDS=""
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    if kill -0 "$WESTON_PID" 2>/dev/null; then
      kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    fi
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  if [ "${KEEP_TMP:-0}" = 1 ]; then
    echo "test: kept $TMP" >&2
  else
    rm -rf "$TMP"
  fi
}
trap cleanup EXIT INT TERM

check_ppm_ink() {
  if [ ! -x "$SCRIPT_DIR/build/ppm-check" ]; then
    make -C "$SCRIPT_DIR" build/ppm-check >/dev/null
  fi
  "$SCRIPT_DIR/build/ppm-check" ink "$@"
}


mkdir -p "$TMP"
chmod 700 "$TMP"
WL_RUNTIME="$TMP/wl"
mkdir -p "$WL_RUNTIME"
chmod 700 "$WL_RUNTIME"
if [ -n "${TRICH_HOST_TEST_WAYLAND_SOCKET:-}" ] && [ -S "$TRICH_HOST_TEST_WAYLAND_SOCKET" ]; then
  ln -sf "$TRICH_HOST_TEST_WAYLAND_SOCKET" "$WL_RUNTIME/wayland-editops"
  : > "$TMP/weston.log"
else
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
      --backend=headless-backend.so \
      --socket=wayland-editops \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$TMP/weston.log" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$WL_RUNTIME" weston \
      --backend=headless-backend.so \
      --socket=wayland-editops \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$TMP/weston.log" >/dev/null 2>&1 &
  fi
  WESTON_PID=$!
  i=0
  while [ ! -S "$WL_RUNTIME/wayland-editops" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$WESTON_PID" 2>/dev/null; then
      echo "test: editops weston exited before creating socket" >&2
      cat "$TMP/weston.log" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  if [ ! -S "$WL_RUNTIME/wayland-editops" ]; then
    echo "test: editops weston socket did not appear" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  fi
fi

run_mode() {
  mode=$1
  host_extra=$2
  mode_cleanup() {
    if [ -n "${SVC_PID:-}" ]; then
      kill -TERM "$SVC_PID" 2>/dev/null || true
      wait "$SVC_PID" 2>/dev/null || true
      SVC_PID=""
    fi
  }
  # Backgrounded "both" mode subshells need their own service trap; single
  # split cases keep the outer cleanup trap so the private Weston, temp dirs,
  # and service are all reaped on success or failure.
  if [ "${EDITOPS_IN_SUBSHELL:-0}" = 1 ]; then
    trap mode_cleanup EXIT INT TERM
  fi
  DIR="$TMP/$mode"
  RUNTIME="$DIR/runtime"
  WORK="$DIR/work"
  SOCK="$RUNTIME/context.sock"
  TOKEN="$RUNTIME/token"
  STEPS="$DIR/steps"
  mkdir -p "$RUNTIME" "$WORK" "$STEPS"
  chmod 700 "$RUNTIME"

  printf 'one\n\ttwo  \nthree\n' >"$WORK/keys.js"
  printf 'a\nb\n\nc\n' >"$WORK/mark.go"
  printf 'a  \nb  \nc  \n' >"$WORK/region.txt"
  printf 'a  \r\nb\t \r\nc  \n' >"$WORK/trailing.txt"
  printf 'keep\nremove me\nlast\n' >"$WORK/flush.txt"
  printf 'a x\nb\nc x\n' >"$WORK/keep.txt"
  printf 'a  b   c\n' >"$WORK/trim.txt"
  printf '\tfoo\n  \tbar\r\n' >"$WORK/tabs.txt"
  printf 'a\nb\nc\n' >"$WORK/prompt.txt"
  printf 'one two three\n' >"$WORK/editkeys.txt"
  LONG_LINE=""
  i=1
  while [ "$i" -le 30 ]; do
    LONG_LINE="${LONG_LINE}0123456789"
    i=$((i + 1))
  done
  LONG_TAB=""
  i=1
  while [ "$i" -le 24 ]; do
    LONG_TAB="${LONG_TAB}abcdefghij"
    i=$((i + 1))
  done
  printf '%s\nshort\n\t%s\n' "$LONG_LINE" "$LONG_TAB" >"$WORK/long.txt"
  printf 'package p\n\n// %s\n' "$LONG_LINE" >"$WORK/long.go"
  TAB80=""
  i=1
  while [ "$i" -le 80 ]; do
    TAB80="${TAB80}x"
    i=$((i + 1))
  done
  printf '\t%s\n' "$TAB80" >"$WORK/tablong.txt"
  node -e "process.stdout.write('é'.repeat(100)+'\\n')" >"$WORK/utf8long.txt"
  node - "$WORK" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const work = process.argv[2]
const wide = [
  'a中b😀c',
  'e\u0301x',
  '中'.repeat(60),
  '中\tX',
  '\tfoo'
].join('\n') + '\n'
Fs.writeFileSync(Path.join(work, 'wide.txt'), wide)
Fs.writeFileSync(Path.join(work, 'wide.go'),
  'package p\n// ' + '中😀e\u0301'.repeat(30) + '\n' +
  'var wide = "' + '中😀'.repeat(10) + '\u0301"\n')
NODE
  printf 'one two three\n' >"$WORK/aliasdel.txt"
  printf 'hello world\n' >"$WORK/case.txt"
  printf 'foo bar baz\n' >"$WORK/transpose.txt"
  printf 'abcd\n' >"$WORK/chars.txt"
  printf 'def a\n  body\n\ndef b\n  body\n' >"$WORK/top.txt"
  printf 'one two\nTHREE\n' >"$WORK/count.txt"
  for f in comments.sh comments.py comments.go comments.c comments.js comments.ts comments.sql comments.lua comments.txt; do
    printf '  one\n\n    two\n' >"$WORK/$f"
  done
  SAMPLES="$DIR/samples"
  mkdir -p "$SAMPLES"
  {
    printf 'package main\n\n// secret-sample-body\n'
    i=1
    while [ "$i" -le 60 ]; do
      printf '// filler line %d\n' "$i"
      i=$((i + 1))
    done
    printf '\nfunc main() {\n\tprintln("ok")\n}\n'
  } >"$SAMPLES/sample.go"
  printf '# sample\n\n- item one\n- item two\n\n```\ncode\n```\n' >"$SAMPLES/sample.md"
  printf '#!/bin/sh\n# shell sample\necho secret-sample-body\n' >"$SAMPLES/sample.sh"
  printf 'diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n+new\n' >"$SAMPLES/sample.patch"
  printf '{\n  "long": "%s"\n}\n' "$LONG_LINE$LONG_LINE" >"$SAMPLES/sample.json"
  printf '# readme\n' >"$SAMPLES/README.md"
  printf 'abc\000def\n' >"$SAMPLES/binary.bin"
  node -e "require('fs').writeFileSync(process.argv[1], 'a\\n'.repeat(600000))" "$SAMPLES/big.txt"
  node -e "require('fs').writeFileSync(process.argv[1], Array.from({length: 2001}, (_, i) => 'line ' + i).join('\\n') + '\\n')" "$SAMPLES/many.txt"
  printf 'secret-hidden-body\n' >"$SAMPLES/.hidden.txt"
  printf 'outside-secret-body\n' >"$WORK/secret.txt"
  ln -s "$WORK/secret.txt" "$SAMPLES/escape.txt"
  printf 'line %d\n' $(seq 1 80) >"$WORK/scroll.txt"

  : >"$DIR/svc.out"
  : >"$DIR/svc.err"
  start_service() {
    rm -f "$SOCK" "$TOKEN"
    PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket \
      --runtime-dir "$RUNTIME" --work "$WORK" --context-id "ctx-editops-$mode" \
      --role command --subscribe-queue 8 --response-queue 64 \
      --dir-watch-interval 0 --file-watch-interval 0 "$@" \
      --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
      >>"$DIR/svc.out" 2>>"$DIR/svc.err" &
    SVC_PID=$!
    i=0
    while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
      if ! kill -0 "$SVC_PID" 2>/dev/null; then
        echo "test: editops $mode service exited early" >&2
        cat "$DIR/svc.err" >&2 || true
        exit 1
      fi
      sleep 0.02
      i=$((i + 1))
    done
    [ -S "$SOCK" ] || {
      echo "test: editops $mode socket did not appear" >&2
      cat "$DIR/svc.err" >&2 || true
      exit 1
    }
    TOKEN_VALUE=$(cat "$TOKEN")
  }
  stop_service() {
    if [ -n "${SVC_PID:-}" ]; then
      kill -TERM "$SVC_PID" 2>/dev/null || true
      wait "$SVC_PID" 2>/dev/null || true
      SVC_PID=""
    fi
    rm -f "$SOCK" "$TOKEN"
  }
  start_service

  run_host() {
    name=$1
    extra2=${2:-}
    script="$DIR/$name.txt"
    out="$DIR/$name.out"
    err="$DIR/$name.err"
    set +e
    TRICH_SECRET_TOKEN=host-editops-secret API_KEY=host-editops-secret \
      TRICH_SAMPLES_DIR="${TEST_SAMPLES_DIR:-}" \
      XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-editops \
      timeout 45 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
      --role edit --exit-after-ready --script "$script" \
      $host_extra $extra2 --ppm-step-dir "$STEPS/$name" --ppm "$DIR/$name.ppm" \
      --width 800 --height 400 >"$out" 2>"$err"
    rc=$?
    set -e
    if [ "$rc" -ne 0 ]; then
      echo "test: editops $mode host $name exited $rc" >&2
      cat "$out" "$err" >&2 || true
      exit 1
    fi
    grep -q '^stage ready ' "$err" || {
      echo "test: editops $mode host $name missing ready stage" >&2
      cat "$err" >&2 || true
      exit 1
    }
    if [ "${3:-0}" != 1 ]; then
      if grep -q 'response_ok=0' "$out"; then
        echo "test: editops $mode host $name saw failed response_ok=0" >&2
        grep 'script_step .*response_ok=0' "$out" >&2 || true
        exit 1
      fi
      if grep -q '^info service_response .*ok=0' "$out"; then
        echo "test: editops $mode host $name saw failed service response" >&2
        grep '^info service_response .*ok=0' "$out" >&2 || true
        exit 1
      fi
    fi
  }

  cmp_want() {
    file=$1
    want=$2
    name=$3
    cmp -s "$WORK/$file" "$want" || {
      echo "test: editops $mode $name mismatch for $file" >&2
      od -An -tx1 "$WORK/$file" >&2 || true
      echo "want:" >&2
      od -An -tx1 "$want" >&2 || true
      exit 1
    }
  }

  # ---- Phase 1: command registry, A-x overlay, describe-key ----
  cat >"$DIR/phase1.txt" <<'EOF'
command list
open-file keys.js 1 1
command open indent region
command cancel
command open comment region
command cancel
command open flush trailing
command cancel
describe-key open
describe-key key Tab
describe-key open
describe-key key C-c ;
describe-key open
describe-key key C-x Tab
describe-key open
describe-key key A-z
EOF
  run_host phase1

  node - "$DIR/phase1.out" "$mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: editops ' + mode + ' phase1 ' + m); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(lines.slice(-10)))
}
one(/host_command_list .* name="indent region" key="Tab" contexts=service .*modes=editable$/, 'indent region list')
one(/host_command_list .* name="indent rigidly" key="C-x Tab" contexts=service .*modes=editable$/, 'indent rigidly list')
one(/host_command_list .* name="comment region" key="C-c ;" contexts=service .*modes=editable$/, 'comment region list')
one(/host_command_list .* name="trim" key="A-z" contexts=service .*modes=editable$/, 'trim list')
one(/host_command_list .* name="flush trailing whitespace" key="" contexts=service .*modes=editable$/, 'flush trailing list')
one(/host_command_list .* name="indent buffer" key="" contexts=service .*modes=editable$/, 'indent buffer list')
one(/host_command_list .* name="uncomment region" key="" contexts=service .*modes=editable$/, 'uncomment region list')
one(/host_command_list .* name="flush lines" key="" contexts=service .*modes=editable$/, 'flush lines list')
one(/execute_overlay .*needle="indent region" count=1 .*command="indent region"/, 'indent overlay')
one(/execute_overlay .*needle="comment region" count=2 .*command="comment region"/, 'comment overlay')
one(/execute_overlay .*needle="flush trailing" count=1 .*command="flush trailing whitespace"/, 'flush trailing overlay')
one(/info describe_key key="Tab" command="indent region" .*found=1/, 'describe Tab')
one(/info describe_key key="C-c ;" command="comment region" .*found=1/, 'describe C-c ;')
one(/info describe_key key="C-x Tab" command="indent rigidly" .*found=1/, 'describe C-x Tab')
one(/info describe_key key="A-z" command="trim" .*found=1/, 'describe A-z')
if (mode === 'windowed' && !Fs.readFileSync(out, 'utf8').includes('service_window mode=windowed'))
  fail('missing windowed service logs')
console.log('  editops ' + mode + ' phase1 command registry/A-x/describe-key PASS')
NODE

  # ---- Phase 1b: global page scroll + bundled samples Dir/editable behavior ----
  cat >"$DIR/phase1b.txt" <<'EOF'
command list
open-file scroll.txt 1 1
key C-v
key A-v
key Page_Down
key Page_Up
key A-v
key C-x
key Page_Down
command run scroll down
command run scroll up
describe-key open
describe-key key A-v
describe-key open
describe-key key C-v
describe-key open
describe-key key Page_Up
describe-key open
describe-key key PageUp
describe-key open
describe-key key Page_Down
describe-key open
describe-key key PageDown
samples open
samples status
key C-h k
key q
key Escape
dir sort name
dir select 5
samples status
key Enter
samples status
describe-key open
describe-key key C-h k
describe-key open
describe-key key C-x C-j
describe-key open
describe-key key C-x C-b
describe-key close
text X
key C-x C-s
key C-x C-j
samples status
key q
samples open
dir sort name
dir select 6
key Enter
key C-x .
key C-x ,
key Right
key Left
theme light
theme dark
key C-x C-j
samples status
EOF
  cp "$SAMPLES/sample.go" "$DIR/sample.go.orig"
  run_host phase1b "--samples-dir $SAMPLES"
  node - "$DIR/phase1b.out" "$STEPS/phase1b" "$SAMPLES" "$mode" <<'NODE'
const Fs = require('fs')
const [ out, stepsDir, samplesDirArg, mode ] = process.argv.slice(2)
const samplesDir = Fs.realpathSync(samplesDirArg)
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const samplesEsc = esc(samplesDir)
const text = Fs.readFileSync(out, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: editops ' + mode + ' phase1b ' + m); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(lines.slice(-12)))
}
function none(re, desc) {
  const hit = lines.find(l => re.test(l))
  if (hit)
    fail(desc + ' unexpected ' + hit)
}
one(/host_command_list .* name="samples" key="" contexts=service,core .*modes=global$/, 'samples command list')
one(/host_command_list .* name="scroll up" key="A-v" contexts=service,core .*modes=global$/, 'scroll up command list')
one(/host_command_list .* name="scroll down" key="C-v" contexts=service,core .*modes=global$/, 'scroll down command list')
const scrolls = lines.filter(l => /^info host_scroll /.test(l))
if (scrolls.length !== 8)
  fail('host_scroll count=' + scrolls.length + ' want 8: ' + JSON.stringify(scrolls))
const pageMatch = scrolls[0].match(/ page=(\d+)$/)
if (!pageMatch || Number(pageMatch[1]) < 1)
  fail('host_scroll page missing ' + scrolls[0])
const page = Number(pageMatch[1])
for (const s of scrolls) {
  if (!s.endsWith(' page=' + page))
    fail('host_scroll page mismatch ' + s)
}
for (const [ re, desc ] of [
  [/^info host_scroll action=down source=key seq=C-v page=/, 'C-v scroll'],
  [/^info host_scroll action=up source=key seq=A-v page=/, 'A-v scroll'],
  [/^info host_scroll action=down source=key seq=Page_Down page=/, 'Page_Down scroll'],
  [/^info host_scroll action=up source=key seq=Page_Up page=/, 'Page_Up scroll'],
  [/^info host_scroll action=down source=command seq=C-v page=/, 'command scroll down'],
  [/^info host_scroll action=up source=command seq=A-v page=/, 'command scroll up']
]) {
  if (!scrolls.some(l => re.test(l)))
    fail(desc + ' missing')
}
for (const [ key, cmd ] of [
  [ 'A-v', 'scroll up' ], [ 'C-v', 'scroll down' ],
  [ 'Page_Up', 'scroll up' ], [ 'PageUp', 'scroll up' ],
  [ 'Page_Down', 'scroll down' ], [ 'PageDown', 'scroll down' ]
]) {
  one(new RegExp('^info describe_key key="' + key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') +
    '" command="' + cmd + '" .*found=1$'), 'describe ' + key)
}
// Editable point follows page scroll keys/commands (rows-1 lines, clamped).
const stepLines = lines.filter(l => /^info script_step /.test(l))
function stepField(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
const openLine = stepLines.find(l => / command=open-file /.test(l))
if (!openLine)
  fail('open-file step missing')
const openPoint = Number(stepField(openLine, 'point_offset'))
const firstSamplesStep = Number((stepLines.find(l => / command=samples open /.test(l)) ||
  '').match(/index=(\d+)/)[1] || 0)
const pageSteps = stepLines.filter(l => {
  const idx = Number((l.match(/index=(\d+)/) || [])[1])
  return idx < firstSamplesStep &&
    (/ command=key (C-v|A-v|Page_Down|Page_Up) /.test(l) ||
     / command=command run scroll (down|up) /.test(l))
})
if (pageSteps.length !== 8)
  fail('editable page step count=' + pageSteps.length + ' want 8')
const down1 = pageSteps[0]
const downPoint = Number(stepField(down1, 'point_offset'))
if (!(downPoint > openPoint) || !(Number(stepField(down1, 'cursor_line')) > 0))
  fail('editable C-v did not move point down: ' + down1)
if (Number(stepField(pageSteps[1], 'point_offset')) !== openPoint ||
    Number(stepField(pageSteps[1], 'cursor_line')) !== 0)
  fail('editable A-v did not return point to start: ' + pageSteps[1])
if (stepField(pageSteps[2], 'point_offset') !== String(downPoint) ||
    stepField(pageSteps[3], 'point_offset') !== String(openPoint) ||
    stepField(pageSteps[4], 'point_offset') !== String(openPoint))
  fail('editable Page_Down/Page_Up/clamp point mismatch')
if (stepField(pageSteps[5], 'point_offset') !== String(downPoint))
  fail('editable pending Page_Down point mismatch: ' + pageSteps[5])
if (!(Number(stepField(pageSteps[6], 'point_offset')) > downPoint))
  fail('editable command scroll down did not advance point: ' + pageSteps[6])
if (stepField(pageSteps[7], 'point_offset') !== String(downPoint))
  fail('editable command scroll up point mismatch: ' + pageSteps[7])
const pageLogs = lines.filter(l => /^info host_page /.test(l))
if (pageLogs.length !== 8)
  fail('host_page count=' + pageLogs.length + ' want 8')
for (const l of pageLogs) {
  if (!/ surface=editable /.test(l) || !/ response_ok=1$/.test(l))
    fail('host_page log mismatch: ' + l)
}
// No tab bar (todo 157): full pane height yields one more content row per page.
one(new RegExp('^info host_page action=down source=key seq=C-v page=' + page +
  ' surface=editable from_line=0 to_line=' + page + ' '), 'editable key page log')
one(new RegExp('^info host_page action=down source=command seq=C-v page=' + page +
  ' surface=editable from_line=' + page + ' to_line=' + (page * 2) + ' '),
  'editable command page log')
none(/^info window_event type=apply .*"Page_Down"/, 'pending page key forwarded')
none(/^info window_event type=apply .*"C-x"/, 'pending C-x forwarded')

// Trich behavior: samples opens a normal Dir view in the current pane, not a
// whole-window picker/viewer overlay; selecting a sample opens a normal
// editable file view in place while global keys/describe/parent/bury work.
function oneT(textRe, desc) {
  if (!lines.some(l => new RegExp(textRe).test(l)))
    fail(desc + ' missing ' + textRe + ' in ' + JSON.stringify(lines.slice(-12)))
}
one(/^info samples_open ok=1 active=1 mode=dir files=10 selection=0 source=script$/, 'samples_open summary')
oneT('^info service_listing view=.* path=' + samplesEsc + ' .* entries=10 .* sort=name-asc ', 'samples Dir listing')
oneT('^info script_step .* command=samples open <redacted> .* panes=1 .* active_kind=listing active_title="Dir ' + samplesEsc + '" ', 'samples opened in current pane')
oneT('^info script_step .* command=dir select 6 .* active_kind=listing active_title="Dir ' + samplesEsc + '" ', 'samples dir select')
oneT('^info script_step .* command=key Enter .* active_kind=editable active_title="' + samplesEsc + '/sample\\.go"', 'sample opens editable')
oneT('^info service_surface view=.* kind=editable surface=document buffer=' + samplesEsc + '/sample\\.go modified=1 ', 'sample editable modified')
oneT('^info service_surface view=.* kind=editable surface=document buffer=' + samplesEsc + '/sample\\.go modified=0 ', 'sample saved clean')
oneT('^info service_listing .* path=' + samplesEsc + ' .* selection=' + samplesEsc + '/sample\\.go ', 'samples Dir selection')
one(/^info describe_key key="q" command="bury" desc="Bury current buffer and switch to next" context="service" mode=dir found=1$/, 'C-h k works on samples Dir')
one(/^info describe_key key="C-x C-b" command="bury" .* mode=editable found=1$/, 'describe C-x C-b editable')
one(/^info describe_key key="C-x C-j" command="parent" .* mode=editable found=1$/, 'describe C-x C-j editable')
one(/^info host_bury action=bury source=key ok=1 result=ok /, 'bury works from samples Dir')
oneT('^info script_step .* command=text X .* active_kind=editable active_title="' + samplesEsc + '/sample\\.go"', 'sample text edit')
oneT('^info script_step .* command=key C-x C-j .* active_kind=listing active_title="Dir ' + samplesEsc + '"', 'parent opens samples Dir')
none(/samples_view|samples_select|samples_scroll|samples_hscroll|mode=picker|mode=viewer/, 'legacy samples overlay path present')
if (/\[read-only\]|Samples picker|Samples viewer/.test(text))
  fail('legacy samples overlay UI present')
if (text.includes('@samples'))
  fail('legacy @samples alias surfaced in logs')
if (text.includes('secret-hidden-body') || text.includes('outside-secret-body'))
  fail('hidden/secret content leaked in logs')
if (Fs.readFileSync(samplesDir + '/sample.go', 'utf8').startsWith('Xpackage main') == false)
  fail('sample save did not update the samples file')
one(/^info host_hscroll action=scroll right source=key .* moved=1 /, 'samples sample hscroll right')
one(/^info host_hscroll action=scroll left source=key .* moved=1 /, 'samples sample hscroll left')
oneT('^info service_surface view=.* kind=editable surface=document buffer=' + samplesEsc + '/sample\\.json ', 'sample.json editable')
one(/^info host_theme theme=light source=script$/, 'theme light script')
one(/^info host_theme theme=dark source=script$/, 'theme dark script')
// Script step redaction/no path leakage and normal editor requests.
for (const l of stepLines) {
  if (/ command=samples /.test(l) &&
      !/ command=samples (open|status) <redacted>/.test(l))
    fail('unexpected samples script step ' + l)
}
one(/^info window_request .* op=samples-open .* fields=<redacted>$/, 'samples-open request redacted')
// Theme and horizontal scroll must change presented pixels.
function stepFor(logRe) {
  for (let i = 0; i < lines.length; i++) {
    if (logRe.test(lines[i])) {
      for (let j = i + 1; j < lines.length; j++) {
        const m = lines[j].match(/^info script_step index=(\d+) /)
        if (m) return Number(m[1])
      }
    }
  }
  return -1
}
function readPpm(file) {
  if (!Fs.existsSync(file)) fail('missing ppm ' + file)
  return Fs.readFileSync(file)
}
const goViewStep = stepFor(new RegExp('^info service_surface view=.* buffer=' + samplesEsc + '/sample\\.go modified=1 '))
const lightStep = stepFor(/^info host_theme theme=light source=script$/)
const darkStep = stepFor(/^info host_theme theme=dark source=script$/)
const jsonViewStep = stepFor(new RegExp('^info service_surface view=.* buffer=' + samplesEsc + '/sample\\.json '))
const rightStep = stepFor(/^info host_hscroll action=scroll right source=key /)
const leftStep = stepFor(/^info host_hscroll action=scroll left source=key /)
for (const [ n, desc ] of [
  [ goViewStep, 'go view' ], [ lightStep, 'light' ], [ darkStep, 'dark' ],
  [ jsonViewStep, 'json view' ], [ rightStep, 'right' ], [ leftStep, 'left' ]
])
  if (n < 1) fail('could not locate step for ' + desc)
const ppm = n => readPpm(stepsDir + '/step-' + String(n).padStart(2, '0') + '.ppm')
if (ppm(goViewStep).equals(ppm(jsonViewStep)))
  fail('samples json view unchanged')
if (ppm(rightStep).equals(ppm(leftStep)))
  fail('samples horizontal scroll did not change pixels')
if (ppm(lightStep).equals(ppm(darkStep)))
  fail('theme dark did not recolor samples view')
console.log('  editops ' + mode + ' phase1b page scroll/samples Dir/editable/syntax/security/redaction PASS')
NODE
  # File watcher events are disabled for deterministic scripted phases;
  # allow any prior external file settle before the next scripted host.
  sleep 0.05
  if grep -Fq '@samples' "$DIR/phase1b.out" "$DIR/phase1b.err"; then
    echo "test: editops $mode phase1b legacy @samples alias surfaced" >&2
    exit 1
  fi
  if grep -aFq 'secret-hidden-body' "$STEPS/phase1b"/*.ppm "$DIR/phase1b.ppm" \
       "$DIR/phase1b.out" "$DIR/phase1b.err" 2>/dev/null; then
    echo "test: editops $mode phase1b hidden sample content leaked" >&2
    exit 1
  fi
  check_ppm_ink "$DIR/phase1b.ppm" 800 400 100

  # ---- Phase 1b2: removed alias path syntax is no longer magic ----
  cat >"$DIR/flags_alias.txt" <<'EOF'
samples open
open-dir @samples
open-dir @home
EOF
  run_host flags_alias "--samples-dir $SAMPLES" 1
  node - "$DIR/flags_alias.out" "$SAMPLES" "$mode" <<'NODE'
const Fs = require('fs')
const [ out, samplesDirArg, mode ] = process.argv.slice(2)
const samplesDir = Fs.realpathSync(samplesDirArg)
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const text = Fs.readFileSync(out, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: editops ' + mode + ' alias-removal ' + m); process.exit(1) }
const fails = lines.filter(l => /^info script_step .* command=open-dir /.test(l))
if (fails.length !== 2)
  fail('expected 2 rejected literal @ dir opens, got ' + fails.length)
for (const l of fails) {
  if (!/ response_ok=0 response_code=(invalid_request|invalid_path|event_failed) /.test(l))
    fail('literal @ path not rejected: ' + l)
}
if (!lines.some(l => new RegExp('^info service_listing .* path=' + esc(samplesDir) + ' .* entries=10 ').test(l)))
  fail('samples listing missing')
console.log('  editops ' + mode + ' phase1b2 removed @ alias boundary PASS')
NODE

  # ---- Phase 1c: samples flags/env/missing/symlink/default/bound behavior ----
  cat >"$DIR/flags_missing.txt" <<EOF
open-file $WORK/scroll.txt 1 1
samples open
samples status
EOF
  run_host flags_missing "--samples-dir $DIR/missing-samples"
  grep -q '^info samples_open ok=0 .* reason=dir_missing source=script$' "$DIR/flags_missing.out" || {
    echo "test: editops $mode missing samples dir error missing" >&2
    grep 'samples_' "$DIR/flags_missing.out" >&2 || true; exit 1; }
  grep -q '^info samples_error action=open reason=dir_missing source=script$' "$DIR/flags_missing.out" || {
    echo "test: editops $mode missing samples dir samples_error missing" >&2
    grep 'samples_' "$DIR/flags_missing.out" >&2 || true; exit 1; }
  grep -q '^info samples_status active=0 mode=none ' "$DIR/flags_missing.out" || {
    echo "test: editops $mode missing samples dir not no-op" >&2
    grep 'samples_status' "$DIR/flags_missing.out" >&2 || true; exit 1; }
  if grep -Fq "$DIR/missing-samples" "$DIR/flags_missing.out" "$DIR/flags_missing.err"; then
    echo "test: editops $mode missing samples path leaked" >&2
    exit 1
  fi

  ln -s "$SAMPLES" "$DIR/samples-link"
  cp "$DIR/flags_missing.txt" "$DIR/flags_linkdir.txt"
  run_host flags_linkdir "--samples-dir $DIR/samples-link"
  grep -q '^info samples_open ok=0 .* reason=dir_symlink source=script$' "$DIR/flags_linkdir.out" || {
    echo "test: editops $mode symlink samples dir not rejected" >&2
    grep 'samples_' "$DIR/flags_linkdir.out" >&2 || true; exit 1; }

  cat >"$DIR/flags_env.txt" <<'EOF'
samples open
dir sort name
dir select 5
key Enter
EOF
  TEST_SAMPLES_DIR="$SAMPLES"
  run_host flags_env ""
  TEST_SAMPLES_DIR=""
  SAMPLES_REAL=$(readlink -f "$SAMPLES")
  grep -q '^info samples_open ok=1 active=1 mode=dir files=10 selection=[0-9][0-9]* source=script$' "$DIR/flags_env.out" || {
    echo "test: editops $mode TRICH_SAMPLES_DIR env open missing" >&2
    grep 'samples_open' "$DIR/flags_env.out" >&2 || true; exit 1; }
  grep -Fq "buffer=$SAMPLES_REAL/sample.go " "$DIR/flags_env.out" || {
    echo "test: editops $mode TRICH_SAMPLES_DIR env sample editable view missing" >&2
    grep 'service_surface' "$DIR/flags_env.out" >&2 || true; exit 1; }

  cat >"$DIR/flags_default.txt" <<'EOF'
samples open
samples status
dir sort name
dir select 7
key Enter
EOF
  run_host flags_default ""
  SAMPLES_DEFAULT_REAL=$(readlink -f "$SCRIPT_DIR/../samples")
  grep -q '^info samples_open ok=1 active=1 mode=dir files=16 selection=[0-9][0-9]* source=script$' "$DIR/flags_default.out" || {
    echo "test: editops $mode default bundled samples dir listing missing" >&2
    grep 'samples_open' "$DIR/flags_default.out" >&2 || true; exit 1; }
  grep -Fq "buffer=$SAMPLES_DEFAULT_REAL/go.go " "$DIR/flags_default.out" || {
    echo "test: editops $mode default bundled samples editable view missing" >&2
    grep 'service_surface' "$DIR/flags_default.out" >&2 || true; exit 1; }

  mkdir -p "$DIR/samples-many"
  i=1
  while [ "$i" -le 70 ]; do
    printf 'plain\n' >"$DIR/samples-many/file-$(printf '%02d' "$i").txt"
    i=$((i + 1))
  done
  cat >"$DIR/flags_cap.txt" <<'EOF'
samples open
samples status
dir sort name
dir select 63
EOF
  run_host flags_cap "--samples-dir $DIR/samples-many"
  SAMPLES_CAP_REAL=$(readlink -f "$DIR/samples-many")
  grep -q '^info samples_open ok=1 active=1 mode=dir files=70 selection=[0-9][0-9]* source=script$' "$DIR/flags_cap.out" || {
    echo "test: editops $mode samples full listing missing" >&2
    grep 'samples_open' "$DIR/flags_cap.out" >&2 || true; exit 1; }
  grep -q '^info samples_status active=1 mode=dir files=70 selection=[0-9][0-9]* ' "$DIR/flags_cap.out" || {
    echo "test: editops $mode samples status files=70 missing" >&2
    grep 'samples_status' "$DIR/flags_cap.out" >&2 || true; exit 1; }
  grep -Fq "path=$SAMPLES_CAP_REAL cursor=63 entries=70" "$DIR/flags_cap.out" || {
    echo "test: editops $mode samples 64th sorted item missing" >&2
    grep 'service_listing' "$DIR/flags_cap.out" >&2 || true; exit 1; }
  grep -Fq "selection=$SAMPLES_CAP_REAL/file-64.txt" "$DIR/flags_cap.out" || {
    echo "test: editops $mode samples 64th sorted selection missing" >&2
    grep 'service_listing' "$DIR/flags_cap.out" >&2 || true; exit 1; }
  if grep -Fq '@samples' "$DIR/flags_cap.out" "$DIR/flags_cap.err"; then
    echo "test: editops $mode legacy @samples alias surfaced" >&2
    exit 1
  fi
  echo "test: PASS editops $mode phase1c samples flags/env/missing/symlink/default/listing dir"

  # Samples tests above open samples buffers in the service; restart the
  # service so the rest of the editing suite starts from its clean budget.
  stop_service
  start_service

  # ---- Phase 2: keys Tab / C-x Tab / C-c ; / A-z + undo/redo + save ----
  cat >"$DIR/phase2.txt" <<'EOF'
open-file keys.js 1 1
key Tab
point 6
key C-x Tab
key C-c ;
key C-/
key C-x C-r
key C-/
key C-/
key C-/
key C-x C-r
key C-x C-s
open-file trim.txt 1 1
point 2
key A-z
key C-x C-s
EOF
  run_host phase2
  printf '  one\n\ttwo  \nthree\n' >"$TMP/$mode-want-keys"
  cmp_want keys.js "$TMP/$mode-want-keys" phase2
  printf 'ab   c\n' >"$TMP/$mode-want-trim"
  cmp_want trim.txt "$TMP/$mode-want-trim" phase2
  grep -q '^info edit_command command="indent region" source=key key=Tab ok=1 response_ok=1' "$DIR/phase2.out" || {
    echo "test: editops $mode Tab edit log missing" >&2; exit 1; }
  grep -q '^info edit_command command="indent rigidly" source=key key=C-x Tab ok=1 response_ok=1' "$DIR/phase2.out" || {
    echo "test: editops $mode C-x Tab edit log missing" >&2; exit 1; }
  grep -q '^info edit_command command="comment region" source=key key=C-c ; ok=1 response_ok=1' "$DIR/phase2.out" || {
    echo "test: editops $mode C-c ; edit log missing" >&2; exit 1; }
  grep -q '^info edit_command command="trim" source=key key=A-z ok=1 response_ok=1' "$DIR/phase2.out" || {
    echo "test: editops $mode A-z edit log missing" >&2; exit 1; }
  grep -q '^info window_event .*event=\["command","indent region"\]' "$DIR/phase2.out" || {
    echo "test: editops $mode indent region command event missing" >&2; exit 1; }
  grep -q '^info window_event .*event=\["command","comment region"\]' "$DIR/phase2.out" || {
    echo "test: editops $mode comment region command event missing" >&2; exit 1; }
  echo "test: PASS editops $mode phase2 keys/undo/redo/trim/save"

  # ---- Phase 3: mark/point region indent/unindent/comment roundtrip ----
  cat >"$DIR/phase3.txt" <<'EOF'
open-file mark.go 1 1
point 0
key C-space
point 4
indent-region
key C-x C-s
EOF
  run_host phase3
  printf '  a\n  b\n\nc\n' >"$TMP/$mode-want-mark-indent"
  cmp_want mark.go "$TMP/$mode-want-mark-indent" phase3
  grep -q '^info edit_command command="indent region" source=script ok=1 response_ok=1' "$DIR/phase3.out" || {
    echo "test: editops $mode indent-region script hook log missing" >&2; exit 1; }

  cat >"$DIR/phase3b.txt" <<'EOF'
unindent-region
comment-region
key C-x C-s
EOF
  run_host phase3b
  printf '// a\n// b\n\nc\n' >"$TMP/$mode-want-mark-comment"
  cmp_want mark.go "$TMP/$mode-want-mark-comment" phase3b

  cat >"$DIR/phase3c.txt" <<'EOF'
key C-g
point 0
key C-space
point 9999
uncomment-region
key C-x C-s
EOF
  run_host phase3c
  printf 'a\nb\n\nc\n' >"$TMP/$mode-want-mark-orig"
  cmp_want mark.go "$TMP/$mode-want-mark-orig" phase3c
  echo "test: PASS editops $mode phase3 mark region indent/comment/uncomment"

  # ---- Phase 4: trailing whitespace CRLF region + undo/redo byte exact ----
  cat >"$DIR/phase4.txt" <<'EOF'
open-file trailing.txt 1 1
point 0
flush-trailing
key C-x C-s
EOF
  run_host phase4
  printf 'a\r\nb\r\nc\n' >"$TMP/$mode-want-trailing"
  cmp_want trailing.txt "$TMP/$mode-want-trailing" phase4

  cat >"$DIR/phase4b.txt" <<'EOF'
focus trailing.txt
key C-/
key C-x C-s
EOF
  run_host phase4b
  printf 'a  \r\nb\t \r\nc  \n' >"$TMP/$mode-want-trailing-orig"
  cmp_want trailing.txt "$TMP/$mode-want-trailing-orig" phase4b

  cat >"$DIR/phase4c.txt" <<'EOF'
focus trailing.txt
key C-x C-r
key C-x C-s
open-file region.txt 1 1
point 4
key C-space
point 8
flush-trailing
key C-x C-s
EOF
  run_host phase4c
  cmp_want trailing.txt "$TMP/$mode-want-trailing" phase4c
  printf 'a  \nb\nc  \n' >"$TMP/$mode-want-region-trailing"
  cmp_want region.txt "$TMP/$mode-want-region-trailing" phase4c
  echo "test: PASS editops $mode phase4 trailing CRLF region undo/redo"

  # ---- Phase 5: comment/uncomment roundtrip per language ----
  cat >"$DIR/phase5.txt" <<'EOF'
open-file comments.sh 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.py 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.go 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.c 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.js 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.ts 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.sql 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.lua 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
open-file comments.txt 1 1
point 0
key C-space
point 9999
comment-region
key C-x C-s
EOF
  run_host phase5
  for spec in 'comments.sh:#' 'comments.py:#' 'comments.go://' 'comments.c://' \
              'comments.js://' 'comments.ts://' 'comments.sql:--' \
              'comments.lua:--' 'comments.txt:#'; do
    file=${spec%%:*}
    token=${spec#*:}
    printf '  %s one\n\n  %s   two\n' "$token" "$token" >"$TMP/$mode-want-$file"
    cmp_want "$file" "$TMP/$mode-want-$file" phase5
  done

  # Build a deterministic script with explicit C-g + C-space per file.
  {
    for f in comments.sh comments.py comments.go comments.c comments.js comments.ts comments.sql comments.lua comments.txt; do
      echo "open-file $f 1 1"
      echo "key C-g"
      echo "point 0"
      echo "key C-space"
      echo "point 9999"
      echo "uncomment-region"
      echo "key C-x C-s"
    done
  } >"$DIR/phase5b.txt"
  run_host phase5b
  for f in comments.sh comments.py comments.go comments.c comments.js comments.ts comments.sql comments.lua comments.txt; do
    printf '  one\n\n    two\n' >"$TMP/$mode-want-$f-orig"
    cmp_want "$f" "$TMP/$mode-want-$f-orig" phase5b
  done
  echo "test: PASS editops $mode phase5 per-language comment/uncomment roundtrip"

  # ---- Phase 6: flush/keep lines, prompt path, untabify ----
  cat >"$DIR/phase6.txt" <<'EOF'
open-file flush.txt 1 1
flush-lines remove
key C-x C-s
open-file keep.txt 1 1
keep-lines x
key C-x C-s
open-file prompt.txt 1 1
key C-g
command run flush lines
text b
key Enter
key C-x C-s
open-file tabs.txt 1 1
untabify 4
key C-x C-s
EOF
  run_host phase6
  printf 'keep\nlast\n' >"$TMP/$mode-want-flush"
  cmp_want flush.txt "$TMP/$mode-want-flush" phase6
  printf 'a x\nc x\n' >"$TMP/$mode-want-keep"
  cmp_want keep.txt "$TMP/$mode-want-keep" phase6
  printf 'a\nc\n' >"$TMP/$mode-want-prompt"
  cmp_want prompt.txt "$TMP/$mode-want-prompt" phase6
  printf '    foo\n    bar\r\n' >"$TMP/$mode-want-tabs"
  cmp_want tabs.txt "$TMP/$mode-want-tabs" phase6
  grep -q '^info host_prompt_result kind=flush lines action=submit ok=1 response_ok=1' "$DIR/phase6.out" || {
    echo "test: editops $mode flush lines prompt result missing" >&2
    grep 'host_prompt' "$DIR/phase6.out" >&2 || true; exit 1; }
  echo "test: PASS editops $mode phase6 flush/keep/prompt/untabify"

  # ---- Phase 6b: Electron edit keys/commands registry/A-x/describe ----
  cat >"$DIR/phase6b.txt" <<'EOF'
command list
open-file editkeys.txt 1 1
command open delete next
command cancel
command open delete previous
command cancel
command open transpose
command cancel
command open count region
command cancel
command open top level
command cancel
describe-key open
describe-key key A-d
describe-key open
describe-key key A-Delete
describe-key open
describe-key key A-Backspace
describe-key open
describe-key key A-BS
describe-key open
describe-key key A-c
describe-key open
describe-key key A-l
describe-key open
describe-key key A-u
describe-key open
describe-key key A-t
describe-key open
describe-key key C-x t
describe-key open
describe-key key A-=
describe-key open
describe-key key C-A-a
describe-key open
describe-key key C-A-e
open-dir .
describe-key open
describe-key key A-d
key C-h
key k
key A-d
EOF
  run_host phase6b
  node - "$DIR/phase6b.out" "$mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const text = Fs.readFileSync(out, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: editops ' + mode + ' phase6b ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
for (const [ name, key ] of [
  [ 'capitalize word', 'A-c' ], [ 'count region', 'A-=' ],
  [ 'delete next word', 'A-d' ], [ 'delete previous word', 'A-Backspace' ],
  [ 'lowercase word', 'A-l' ], [ 'top level end', 'C-A-e' ],
  [ 'top level start', 'C-A-a' ], [ 'transpose chars', 'C-x t' ],
  [ 'transpose words', 'A-t' ], [ 'uppercase word', 'A-u' ]
]) {
  one(lines, new RegExp(' host_command_list index=\\d+ name="' + name +
    '" key="' + key + '" contexts=service description="[^"]+" modes=editable$'),
    'command list ' + name)
}
one(lines, /execute_overlay .*needle="delete next" count=2 selection=0 command="delete next char" results="delete next char\|delete next word"/, 'delete next overlay')
one(lines, /execute_overlay .*needle="delete previous" count=2 selection=0 command="delete previous char" results="delete previous char\|delete previous word"/, 'delete previous overlay')
one(lines, /execute_overlay .*needle="transpose" count=2 selection=0 command="transpose chars" results="transpose chars\|transpose words"/, 'transpose overlay')
one(lines, /execute_overlay .*needle="count region" count=1 selection=0 command="count region" results="count region"/, 'count region overlay')
one(lines, /execute_overlay .*needle="top level" count=2 selection=0 command="top level end" results="top level end\|top level start"/, 'top level overlay')
for (const [ key, name ] of [
  [ 'A-d', 'delete next word' ], [ 'A-Delete', 'delete next word' ],
  [ 'A-Backspace', 'delete previous word' ], [ 'A-BS', 'delete previous word' ],
  [ 'A-c', 'capitalize word' ], [ 'A-l', 'lowercase word' ],
  [ 'A-u', 'uppercase word' ], [ 'A-t', 'transpose words' ],
  [ 'C-x t', 'transpose chars' ], [ 'A-=', 'count region' ],
  [ 'C-A-a', 'top level start' ], [ 'C-A-e', 'top level end' ]
]) {
  one(lines, new RegExp('^info describe_key key="' + key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') +
    '" command="' + name + '" .*context="service" mode=editable found=1$'),
    'describe editable ' + key)
}
if (lines.filter(l => /^info describe_key key="A-d" command="" desc="" context="service" mode=dir found=0$/.test(l)).length < 2)
  fail('describe Dir A-d / C-h k A-d unbound reports missing')
if (text.includes('window_event type=apply'))
  fail('describe/command-open leaked an apply event')
console.log('  editops ' + mode + ' phase6b registry/A-x/describe-key PASS')
NODE

  # ---- Phase 6c: keys/aliases, pending C-x t, undo/redo/dirty/save ----
  cat >"$DIR/phase6c.txt" <<'EOF'
open-file editkeys.txt 1 1
key A-d
key C-x u
key C-x C-r
key A-Delete
key C-x u
key C-x u
point 1
key C-x
key t
key C-x C-s
open-file aliasdel.txt 1 1
point 13
key A-Backspace
key C-x u
point 3
key A-BS
key C-x u
point 4
key A-BS
key C-x C-s
open-file case.txt 1 1
key A-c
point 0
key A-l
point 0
key A-u
key C-x C-s
open-file transpose.txt 1 1
point 4
key A-t
key C-x C-s
open-file chars.txt 1 1
point 2
key C-x t
key C-x C-s
open-file top.txt 1 1
point 3
key C-A-e
point 22
key C-A-a
key C-x C-s
EOF
  run_host phase6c
  printf 'noe two three\n' >"$TMP/$mode-want-editkeys"
  cmp_want editkeys.txt "$TMP/$mode-want-editkeys" phase6c
  printf 'two three\n' >"$TMP/$mode-want-aliasdel"
  cmp_want aliasdel.txt "$TMP/$mode-want-aliasdel" phase6c
  printf 'HELLO world\n' >"$TMP/$mode-want-case"
  cmp_want case.txt "$TMP/$mode-want-case" phase6c
  printf 'bar foo baz\n' >"$TMP/$mode-want-transpose"
  cmp_want transpose.txt "$TMP/$mode-want-transpose" phase6c
  printf 'acbd\n' >"$TMP/$mode-want-chars"
  cmp_want chars.txt "$TMP/$mode-want-chars" phase6c
  printf 'def a\n  body\n\ndef b\n  body\n' >"$TMP/$mode-want-top"
  cmp_want top.txt "$TMP/$mode-want-top" phase6c
  for pat in \
    'event=\["key","A-d"\]' \
    'event=\["key","C-x C-r"\]' \
    'event=\["key","A-Delete"\]' \
    'event=\["key","A-Backspace"\]' \
    'event=\["key","A-BS"\]' \
    'event=\["key","A-BS"\]' \
    'event=\["key","A-c"\]' \
    'event=\["key","A-l"\]' \
    'event=\["key","A-u"\]' \
    'event=\["key","A-t"\]' \
    'event=\["key","C-x t"\]' \
    'event=\["key","C-A-a"\]' \
    'event=\["key","C-A-e"\]'; do
    grep -q "window_event .*$pat" "$DIR/phase6c.out" || {
      echo "test: editops $mode phase6c missing key event $pat" >&2
      grep 'window_event' "$DIR/phase6c.out" >&2 || true
      exit 1
    }
  done
  grep -q '^info core pending=C-x$' "$DIR/phase6c.out" || {
    echo "test: editops $mode phase6c pending C-x log missing" >&2; exit 1; }
  grep -q '^info edit_command command="transpose chars" source=key key=C-x t ok=1 response_ok=1' "$DIR/phase6c.out" || {
    echo "test: editops $mode phase6c C-x t edit log missing" >&2; exit 1; }
  grep -q '^info service_clipboard id=.* action=delete-word bytes=3$' "$DIR/phase6c.out" || {
    echo "test: editops $mode phase6c delete-word clipboard response missing" >&2; exit 1; }
  grep -q '^info clipboard action=delete-word source=key ok=1 bytes=3$' "$DIR/phase6c.out" || {
    echo "test: editops $mode phase6c delete-word host log missing" >&2; exit 1; }
  grep -q '^info service_view .*buffer=editkeys.txt modified=1 ' "$DIR/phase6c.out" || {
    echo "test: editops $mode phase6c dirty state not observed" >&2; exit 1; }
  grep -q '^info service_view .*buffer=editkeys.txt modified=0 ' "$DIR/phase6c.out" || {
    echo "test: editops $mode phase6c save did not clear dirty state" >&2; exit 1; }
  echo "test: PASS editops $mode phase6c key routes/aliases/C-x t/undo/redo/save"

  # ---- Phase 6d: count region echo/status non-mutation ----
  cat >"$DIR/phase6d.txt" <<'EOF'
open-file count.txt 1 1
point 0
key C-space
point 7
key A-=
key A-=
command run count region
EOF
  run_host phase6d
  printf 'one two\nTHREE\n' >"$TMP/$mode-want-count"
  cmp_want count.txt "$TMP/$mode-want-count" phase6d
  grep -q '^info host_status text="Region has 1 lines, 2 words, 7 characters' "$DIR/phase6d.out" || {
    echo "test: editops $mode phase6d count echo status missing" >&2
    grep 'host_status\|service_view' "$DIR/phase6d.out" >&2 | tail -20 || true
    exit 1; }
  grep -q '^info edit_command command="count region" source=key key=A-= ok=1 response_ok=1' "$DIR/phase6d.out" || {
    echo "test: editops $mode phase6d A-= log missing" >&2; exit 1; }
  grep -q '^info edit_command command="count region" source=key key=A-= ok=1 response_ok=1' "$DIR/phase6d.out" || {
    echo "test: editops $mode phase6d A-= alias log missing" >&2; exit 1; }
  grep -q '^info host_command kind=execute command="count region" source=direct context=service ok=1 result=ok' "$DIR/phase6d.out" || {
    echo "test: editops $mode phase6d count command missing" >&2; exit 1; }
  grep -q '^info service_view .*buffer=count.txt modified=0 point=7 ' "$DIR/phase6d.out" || {
    echo "test: editops $mode phase6d count mutated dirty/point" >&2; exit 1; }
  if grep -q '^info service_clipboard .*action=delete-word' "$DIR/phase6d.out"; then
    echo "test: editops $mode phase6d count produced clipboard mutation" >&2; exit 1
  fi
  echo "test: PASS editops $mode phase6d count region echo/status no mutation"

  # ---- Phase 6e: horizontal scroll keys/script/clamp/syntax PPM ----
  cat >"$DIR/phase6e.txt" <<'EOF'
open-file long.txt 1 1
scroll-x 20
key C-x .
key C-x ,
key C-x }
key C-x {
scroll-x -1000
scroll-x 1000
scroll-x 1000
scroll-to-x 0
open-file long.go 1 1
scroll-to-x 50
scroll-to-x 0
axis-source wheel
axis horizontal 15
axis-shift vertical 15
axis horizontal -15
axis horizontal 60
open-file tablong.txt 1 1
scroll-to-x 1000
open-file utf8long.txt 1 1
scroll-to-x 1000
EOF
  run_host phase6e
  node - "$DIR/phase6e.out" "$mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
function fail(msg) { console.error('test: editops ' + mode + ' phase6e ' + msg); process.exit(1) }
let pending = { reqs: [], hs: [], panes: [] }
const steps = {}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_hscroll ')) pending.hs.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], hs: [], panes: [] }
    }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function num(line, name) { return Number(field(line, name)) }
function scrollX(n) { return num(step(n).line, 'scroll_x') }
function cols(n) { return num(step(n).line, 'viewport_cols') }
const cols1 = cols(1)
if (!(cols1 > 0)) fail('viewport_cols missing/invalid: ' + step(1).line)
const maxWant = 300 - cols1 + 1
if (scrollX(1) !== 0) fail('open-file should start at scroll_x=0')
if (scrollX(2) !== 20) fail('scroll-x 20 scroll_x=' + scrollX(2))
if (scrollX(3) !== 28) fail('C-x . scroll_x=' + scrollX(3))
if (scrollX(4) !== 20) fail('C-x , scroll_x=' + scrollX(4))
if (scrollX(5) !== 20 + cols1 - 1)
  fail('C-x } page scroll_x=' + scrollX(5) + ' want ' + (20 + cols1 - 1))
if (scrollX(6) !== 20) fail('C-x { page scroll_x=' + scrollX(6))
if (scrollX(7) !== 0) fail('scroll-x clamp low=' + scrollX(7))
if (scrollX(8) !== maxWant)
  fail('scroll-x clamp max=' + scrollX(8) + ' want ' + maxWant)
if (scrollX(9) !== maxWant) fail('second max clamp changed: ' + scrollX(9))
if (step(9).reqs.some(l => /op=view-scroll/.test(l)))
  fail('clamped max scroll still sent view-scroll: ' + JSON.stringify(step(9).reqs))
if (scrollX(10) !== 0) fail('scroll-to-x 0 failed: ' + scrollX(10))
if (scrollX(11) !== 0) fail('long.go open scroll_x=' + scrollX(11))
if (scrollX(12) !== 50) fail('long.go scroll-to-x 50 scroll_x=' + scrollX(12))
if (scrollX(13) !== 0) fail('phase6e reset scroll_x=' + scrollX(13))
if (scrollX(15) !== 1) fail('horizontal wheel axis scroll_x=' + scrollX(15))
if (scrollX(16) !== 2) fail('shift+vertical wheel scroll_x=' + scrollX(16))
if (scrollX(17) !== 1) fail('horizontal wheel back scroll_x=' + scrollX(17))
if (scrollX(18) !== 5) fail('horizontal wheel multi-step scroll_x=' + scrollX(18))
if (scrollX(19) !== 0) fail('tablong open scroll_x=' + scrollX(19))
if (scrollX(20) !== 88 - cols1 + 1)
  fail('tab expand display width clamp=' + scrollX(20) + ' want ' + (88 - cols1 + 1))
if (scrollX(21) !== 0) fail('utf8long open scroll_x=' + scrollX(21))
if (scrollX(22) !== 100 - cols1 + 1)
  fail('utf8 display width clamp=' + scrollX(22) + ' want ' + (100 - cols1 + 1))
function expectReq(n, x) {
  const re = new RegExp('op=view-scroll .*fields="pane":"[^"]+","x":' + x + '$')
  if (!step(n).reqs.some(l => re.test(l)))
    fail('step ' + n + ' missing view-scroll x=' + x + ': ' + JSON.stringify(step(n).reqs))
}
expectReq(2, 20)
expectReq(3, 28)
expectReq(4, 20)
expectReq(5, 20 + cols1 - 1)
expectReq(6, 20)
expectReq(7, 0)
expectReq(8, maxWant)
expectReq(10, 0)
expectReq(12, 50)
expectReq(13, 0)
expectReq(15, 1)
expectReq(16, 2)
expectReq(17, 1)
expectReq(18, 5)
expectReq(20, 88 - cols1 + 1)
expectReq(22, 100 - cols1 + 1)
if (!step(15).hs.some(l => /action=scroll source=axis .* x=1 /.test(l)))
  fail('horizontal axis host_hscroll log missing: ' + JSON.stringify(step(15).hs))
if (!step(16).hs.some(l => /action=scroll source=axis .* x=2 /.test(l)))
  fail('shift axis host_hscroll log missing: ' + JSON.stringify(step(16).hs))
for (const n of [ 2, 3, 4, 5, 6, 7, 8, 10, 12, 13, 15, 16, 17, 18, 20, 22 ]) {
  const hs = step(n).hs.find(l => l.includes('info host_hscroll '))
  if (!hs) fail('step ' + n + ' missing host_hscroll log')
  if (!hs.includes(' scroll_x=') && !/ x=/.test(hs))
    fail('step ' + n + ' host_hscroll missing x: ' + hs)
  const p = step(n).panes[step(n).panes.length - 1]
  if (p) {
    const px = num(p, 'scroll_x')
    if (px !== scrollX(n))
      fail('step ' + n + ' service_pane scroll_x=' + px + ' != step ' + scrollX(n))
  }
}
if (!step(2).hs.some(l => /action=scroll-x source=script .* x=20 old_x=0 /.test(l)))
  fail('step 2 host_hscroll script log mismatch: ' + JSON.stringify(step(2).hs))
if (!step(8).hs.some(l => new RegExp('max_x=' + maxWant + ' ').test(l)))
  fail('step 8 unsynchronized max_x log: ' + JSON.stringify(step(8).hs))
console.log('  editops ' + mode + ' phase6e horizontal scroll keys/script/clamp/panes PASS')
NODE
  check_ppm_ink "$STEPS/phase6e/step-01.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6e/step-02.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6e/step-11.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6e/step-12.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6e/step-20.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6e/step-22.ppm" 800 400 100
  if cmp -s "$STEPS/phase6e/step-19.ppm" "$STEPS/phase6e/step-20.ppm"; then
    echo "test: editops $mode phase6e tab slice scroll PPM unchanged" >&2
    exit 1
  fi
  if cmp -s "$STEPS/phase6e/step-21.ppm" "$STEPS/phase6e/step-22.ppm"; then
    echo "test: editops $mode phase6e utf8 slice scroll PPM unchanged" >&2
    exit 1
  fi
  if cmp -s "$STEPS/phase6e/step-01.ppm" "$STEPS/phase6e/step-02.ppm"; then
    echo "test: editops $mode phase6e horizontal scroll PPM unchanged" >&2
    exit 1
  fi
  if cmp -s "$STEPS/phase6e/step-11.ppm" "$STEPS/phase6e/step-12.ppm"; then
    echo "test: editops $mode phase6e syntax slice scroll PPM unchanged" >&2
    exit 1
  fi
  echo "test: PASS editops $mode phase6e horizontal scroll keys/script/clamp/syntax PPM"

  # ---- Phase 6f: auto-reveal, click mapping, cursor hide/reveal PPM ----
  cat >"$DIR/phase6f.txt" <<'EOF'
open-file long.txt 1 1
point 75
key C-f
key C-f
key C-f
key C-f
key C-f
key C-f
text Q
scroll-to-x 0
key C-f
scroll-to-x 20
point 5
scroll-to-x 20
click active 0 5
click active 0 70
click active 1 50
open-file long.txt 1 150
EOF
  run_host phase6f
  node - "$DIR/phase6f.out" "$STEPS/phase6f" "$mode" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ out, stepsDir, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
function fail(msg) { console.error('test: editops ' + mode + ' phase6f ' + msg); process.exit(1) }
let pending = { reqs: [], hs: [], clicks: [], applies: [] }
const steps = {}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_hscroll ') || line.startsWith('info service_hscroll '))
    pending.hs.push(line)
  else if (line.startsWith('info windowed_click ')) pending.clicks.push(line)
  else if (line.startsWith('info window_event type=apply ')) pending.applies.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], hs: [], clicks: [], applies: [] }
    }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function num(line, name) { return Number(field(line, name)) }
function checkStep(n, col, lineNo, scroll, wantHscrollRe) {
  const st = step(n)
  if (num(st.line, 'cursor_col') !== col || num(st.line, 'cursor_line') !== lineNo)
    fail('step ' + n + ' cursor ' + num(st.line, 'cursor_col') + ':' +
      num(st.line, 'cursor_line') + ' want ' + col + ':' + lineNo)
  if (num(st.line, 'scroll_x') !== scroll)
    fail('step ' + n + ' scroll_x=' + num(st.line, 'scroll_x') + ' want ' + scroll)
  if (wantHscrollRe && !st.hs.some(l => wantHscrollRe.test(l)))
    fail('step ' + n + ' missing hscroll ' + wantHscrollRe + ': ' + JSON.stringify(st.hs))
}
// long.txt has 3 lines -> 2-digit number width + 1 gutter column = 3;
// the full-width pane exposes 79 editable viewport columns for reveal.
checkStep(8, 81, 0, 3, /service_hscroll kind=cursor .* target_col=81 old_x=2 x=3 /)
checkStep(9, 82, 0, 4, /service_hscroll kind=cursor .* target_col=82 old_x=3 x=4 /)
checkStep(10, 82, 0, 0, null)
checkStep(11, 83, 0, 5, /service_hscroll kind=cursor .* target_col=83 old_x=0 x=5 /)
checkStep(13, 5, 0, 5, /service_hscroll kind=cursor .* target_col=5 old_x=20 x=5 /)
checkStep(14, 5, 0, 20, null)
checkStep(15, 25, 0, 20, null)
checkStep(16, 90, 0, 20, null)
checkStep(17, 5, 1, 5, null)
checkStep(18, 149, 0, 71, /service_hscroll kind=cursor .* target_col=149 old_x=5 x=71 /)
function expectSetPoint(n, off) {
  const re = new RegExp('"set-point","' + off + '"')
  if (!step(n).applies.some(l => re.test(l)))
    fail('step ' + n + ' missing set-point ' + off + ': ' + JSON.stringify(step(n).applies))
}
expectSetPoint(13, 5)
expectSetPoint(15, 25)
expectSetPoint(16, 90)
expectSetPoint(17, 307)
if (mode === 'windowed') {
  if (!step(15).clicks.some(l => /line=0 col=25 offset=25 ok=1$/.test(l)))
    fail('windowed click step 15 line/col/offset wrong: ' + JSON.stringify(step(15).clicks))
  if (!step(16).clicks.some(l => /line=0 col=90 offset=90 ok=1$/.test(l)))
    fail('windowed click step 16 line/col/offset wrong: ' + JSON.stringify(step(16).clicks))
  if (!step(17).clicks.some(l => /line=1 col=70 offset=307 ok=1$/.test(l)))
    fail('windowed click step 17 line/col/offset wrong: ' + JSON.stringify(step(17).clicks))
}
// PPM cursor-color probe below the focused pane's top nb0 bar and right of
// the left focus border (dark cursor = 220,50,47, same orange as the focused
// active-line underline and current-line gutter number per todo 164). Exclude
// the active-line underline row and gutter rects and count only the vertical
// cursor bar pixels.
let cursorVp = null
let cursorPaneY = 0
for (const line of lines) {
  const vm = line.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+)/)
  if (vm) cursorVp = { scale: Number(vm[1]), lineH: Number(vm[3]), contentTop: Number(vm[4]) }
  if (line.startsWith('info service_pane ')) {
    const pm = line.match(/ x=(-?\d+) y=(-?\d+) cols=\d+ rows=\d+ .* active=(\d+)$/)
    if (pm && pm[3] === '1') cursorPaneY = Number(pm[2])
  }
}
if (!cursorVp) fail('missing viewport metrics')
const cursorTopBarY0 = cursorVp.contentTop + cursorPaneY * cursorVp.lineH
// Skip the pane focus top bar plus the per-pane modeline row (one line tall).
const cursorChromeBottom = cursorTopBarY0 + cursorVp.lineH
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] === 10 || b[p] === 13 || b[p] === 32 || b[p] === 9) p++
    const s = p
    while (p < b.length && b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
const cursorGutters = []
for (const line of lines) {
  const gm = line.match(/^info gutter surface=editable .* x0=(\d+) gutter_right=(\d+)/)
  if (gm && !cursorGutters.some(g => g.x0 === Number(gm[1]) && g.right === Number(gm[2])))
    cursorGutters.push({ x0: Number(gm[1]), right: Number(gm[2]) })
}
function cursorPixels(file) {
  const im = readPpm(file)
  let n = 0
  // Skip status/top-bar/modeline chrome (todo 164: orange also colors the
  // window close-x/error glyphs there).
  for (let y = cursorChromeBottom; y < im.h - 20; y++) {
    // Mask each content row's bottom pixel row (active-line underline) so
    // only the cursor bar itself counts; a missing cursor bar still fails.
    if (((y - cursorChromeBottom) % cursorVp.lineH) === cursorVp.lineH - 1)
      continue
    for (let x = 12; x < im.w - 8; x++) {
      // The focused current-line gutter number shares the cursor orange.
      if (cursorGutters.some(g => x >= g.x0 && x < g.right))
        continue
      const i = (y * im.w + x) * 3
      if (im.data[i] === 220 && im.data[i + 1] === 50 && im.data[i + 2] === 47)
        n++
    }
  }
  return n
}
const hiddenPpm = Path.join(stepsDir, 'step-14.ppm')
const shownPpm = Path.join(stepsDir, 'step-15.ppm')
const hiddenCursor = cursorPixels(hiddenPpm)
const shownCursor = cursorPixels(shownPpm)
if (hiddenCursor !== 0)
  fail('hidden offscreen cursor still rendered pixels=' + hiddenCursor)
if (shownCursor <= 0)
  fail('revealed click cursor missing pixels=' + shownCursor)
const a = Fs.readFileSync(hiddenPpm)
const b = Fs.readFileSync(shownPpm)
if (a.equals(b)) fail('cursor show/hide PPM did not change')
console.log('  editops ' + mode + ' phase6f auto-reveal/click/cursor-hide PPM PASS')
NODE
  check_ppm_ink "$STEPS/phase6f/step-14.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6f/step-15.ppm" 800 400 100
  if cmp -s "$STEPS/phase6f/step-08.ppm" "$STEPS/phase6f/step-09.ppm"; then
    echo "test: editops $mode phase6f typing reveal PPM unchanged" >&2
    exit 1
  fi
  echo "test: PASS editops $mode phase6f auto-reveal/click/cursor hide+show PPM"

  # ---- Phase 6g: multi-pane clipping keeps neighbor pane PPM clean ----
  cat >"$DIR/phase6g.txt" <<'EOF'
open-file long.txt 1 1
pane split vertical long.txt
scroll-to-x 0
scroll-to-x 20
EOF
  run_host phase6g
  node - "$DIR/phase6g.out" "$STEPS/phase6g" "$mode" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ out, stepsDir, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
function fail(msg) { console.error('test: editops ' + mode + ' phase6g ' + msg); process.exit(1) }
let vp = null
for (const l of lines) {
  const m = l.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/)
  if (m) vp = { cols: Number(m[1]), rows: Number(m[2]), scale: Number(m[3]),
    cell: Number(m[4]), lineH: Number(m[5]) }
}
if (!vp) fail('missing viewport metrics')
let panes = {}
let paneSeq = -1
const steps = {}
for (const l of lines) {
  if (l.startsWith('info service_pane ')) {
    const m = l.match(/seq=(\d+) pane=(\S+) first_line=(-?\d+) scroll_x=(-?\d+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+)/)
    if (m) {
      const seq = Number(m[1])
      if (seq !== paneSeq) { paneSeq = seq; panes = {} }
      panes[m[2]] = { scrollX: Number(m[4]), x: Number(m[5]), y: Number(m[6]),
        cols: Number(m[7]), rows: Number(m[8]) }
    }
  } else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) steps[Number(m[1])] = {
      line: l,
      panes: JSON.parse(JSON.stringify(panes))
    }
  }
}
if (!steps[3] || !steps[4]) fail('missing steps 3/4')
if (Number((steps[4].line.match(/ scroll_x=(-?\d+)/) || [])[1]) !== 20)
  fail('step 4 scroll_x not 20: ' + steps[4].line)
const sortedPanes = Object.keys(steps[3].panes).map(id => steps[3].panes[id])
  .sort((a, b) => a.x - b.x || a.y - b.y)
const left = sortedPanes[0]
const right = sortedPanes[1]
if (!left || !right) fail('missing pane rects: ' + JSON.stringify(steps[3].panes))
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] === 10 || b[p] === 13 || b[p] === 32 || b[p] === 9) p++
    const s = p
    while (p < b.length && b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
const margin = 8 * vp.scale
function rect(p) {
  const x0 = margin + Math.round(p.x * vp.cell)
  const x1 = margin + Math.round((p.x + p.cols) * vp.cell)
  const y0 = p.y * vp.lineH
  const y1 = (p.y + p.rows) * vp.lineH
  return { x0, y0, x1, y1 }
}
function regionDiff(imA, imB, r) {
  let diff = 0
  for (let y = r.y0; y < r.y1; y++) {
    for (let x = r.x0; x < r.x1; x++) {
      const i = (y * imA.w + x) * 3
      if (imA.data[i] !== imB.data[i] || imA.data[i + 1] !== imB.data[i + 1] ||
          imA.data[i + 2] !== imB.data[i + 2])
        diff++
    }
  }
  return diff
}
const a = readPpm(Path.join(stepsDir, 'step-03.ppm'))
const b = readPpm(Path.join(stepsDir, 'step-04.ppm'))
const leftRect = rect(left)
const rightRect = rect(right)
if (regionDiff(a, b, leftRect) !== 0)
  fail('neighbor left pane pixels changed when right pane scrolled')
if (regionDiff(a, b, rightRect) <= 0)
  fail('scrolled right pane did not change any pixels')
console.log('  editops ' + mode + ' phase6g neighbor-pane clipping PPM PASS')
NODE
  check_ppm_ink "$STEPS/phase6g/step-03.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6g/step-04.ppm" 800 400 100
  if cmp -s "$STEPS/phase6g/step-03.ppm" "$STEPS/phase6g/step-04.ppm"; then
    echo "test: editops $mode phase6g pane scroll PPM unchanged" >&2
    exit 1
  fi
  echo "test: PASS editops $mode phase6g clipped ink does not spill into neighbor pane"

  # ---- Phase 6h: wide-character display columns, cursor and click mapping ----
  node - "$DIR/phase6h.txt" "$DIR/phase6h.json" <<'NODE'
const Fs = require('fs')
const [ script, expfile ] = process.argv.slice(2)
const cmds = []
const exp = []
function add(cmd, e) { cmds.push(cmd); exp.push(e) }
function key(cmd, line, display, offset) {
  add(cmd, { line, display, offset })
}
function click(row, col, line, display, offset, opts) {
  const o = opts || {}
  add('click active ' + row + ' ' + col, {
    line, display, offset,
    click: { row, col, offset, checkCursor: o.checkCursor !== false },
    ppmCursor: o.ppmCursor ? display : undefined
  })
}
key('open-file wide.txt 1 1', 0, 0, 0)
key('key C-f', 0, 1, 1)
key('key C-f', 0, 3, 4)
key('key C-f', 0, 4, 5)
key('key C-f', 0, 6, 9)
key('key C-f', 0, 7, 10)
key('key C-b', 0, 6, 9)
key('key C-b', 0, 4, 5)
key('key C-a', 0, 0, 0)
key('key C-e', 0, 7, 10)
key('open-file wide.txt 2 1', 1, 0, 11)
key('key C-f', 1, 1, 12)
key('key C-f', 1, 1, 14)
key('key C-f', 1, 2, 15)
key('key C-b', 1, 1, 14)
key('key C-b', 1, 1, 12)
key('key C-b', 1, 0, 11)
key('key C-a', 1, 0, 11)
key('key C-e', 1, 2, 15)
key('open-file wide.txt 1 1', 0, 0, 0)
click(0, 0, 0, 0, 0, { ppmCursor: true })
click(0, 1, 0, 1, 1)
click(0, 2, 0, 1, 1)
click(0, 3, 0, 3, 4, { ppmCursor: true })
click(0, 4, 0, 4, 5)
click(0, 5, 0, 4, 5)
click(0, 6, 0, 6, 9, { ppmCursor: true })
click(0, 7, 0, 7, 10)
click(0, 20, 0, 7, 10)
click(1, 0, 1, 0, 11)
click(1, 1, 1, 1, 14)
click(1, 2, 1, 2, 15)
click(1, 3, 1, 2, 15)
click(2, 0, 2, 0, 16)
click(2, 1, 2, 0, 16)
click(2, 2, 2, 2, 19)
click(2, 30, 2, 30, 61)
// Gutter takes 3 of the 41 pane columns, so 36 is the rightmost
// whole-wide-char clickable display column in this half-width pane.
click(2, 36, 2, 36, 70)
click(3, 0, 3, 0, 197)
click(3, 1, 3, 0, 197)
click(3, 2, 3, 2, 200)
click(3, 7, 3, 2, 200)
click(3, 8, 3, 8, 201)
click(3, 9, 3, 9, 202)
click(3, 20, 3, 9, 202)
click(4, 0, 4, 0, 203)
click(4, 3, 4, 0, 203)
click(4, 8, 4, 8, 204)
click(4, 9, 4, 9, 205)
click(4, 20, 4, 11, 207)
click(5, 0, 5, 0, 208, { checkCursor: false })
Fs.writeFileSync(script, cmds.join('\n') + '\n')
Fs.writeFileSync(expfile, JSON.stringify(exp))
NODE
  run_host phase6h
  node - "$DIR/phase6h.out" "$DIR/phase6h.json" "$STEPS/phase6h" "$mode" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ outFile, expFile, stepsDir, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const exp = JSON.parse(Fs.readFileSync(expFile, 'utf8'))
function fail(msg) { console.error('test: editops ' + mode + ' phase6h ' + msg); process.exit(1) }
let pending = { applies: [], clicks: [] }
const steps = {}
const gutters = []
let vp = null
let cursorPaneY = 0
for (const line of lines) {
  const vm = line.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+)/)
  if (vm) vp = { scale: Number(vm[3]), cell: Number(vm[4]),
    lineH: Number(vm[5]), contentTop: Number(vm[6]) }
  if (line.startsWith('info service_pane ')) {
    const pm = line.match(/ x=(-?\d+) y=(-?\d+) cols=\d+ rows=\d+ .* active=(\d+)$/)
    if (pm && pm[3] === '1') cursorPaneY = Number(pm[2])
  }
  const gm = line.match(/^info gutter surface=editable .* x0=(\d+) gutter_right=(\d+)/)
  if (gm && !gutters.some(g => g.x0 === Number(gm[1]) && g.right === Number(gm[2])))
    gutters.push({ x0: Number(gm[1]), right: Number(gm[2]) })
  if (line.startsWith('info window_event type=apply ')) pending.applies.push(line)
  else if (line.startsWith('info windowed_click ')) pending.clicks.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { applies: [], clicks: [] }
    }
  }
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function num(line, name) { return Number(field(line, name)) }
if (!vp) fail('missing viewport metrics')
let ppmBaseX = 0
for (let i = 0; i < exp.length; i++) {
  const n = i + 1
  const st = steps[n]
  const e = exp[i]
  if (!st) fail('missing step ' + n + ' ' + JSON.stringify(e))
  if (e.click) {
    const want = '"set-point","' + e.click.offset + '"'
    if (!st.applies.some(l => l.includes(want)))
      fail('step ' + n + ' missing set-point ' + e.click.offset + ': ' + JSON.stringify(st.applies))
    if (mode === 'windowed') {
      const re = new RegExp('^info windowed_click view=view-[0-9]+ line=' +
        e.click.row + ' col=' + e.click.col + ' offset=' + e.click.offset + ' ok=1$')
      if (!st.clicks.some(l => re.test(l)))
        fail('step ' + n + ' windowed_click mismatch: ' + JSON.stringify(st.clicks))
    }
  }
  if (e.click && !e.click.checkCursor) continue
  if (num(st.line, 'cursor_line') !== e.line ||
      num(st.line, 'display_col') !== e.display ||
      num(st.line, 'cursor_col') !== e.display ||
      num(st.line, 'point_offset') !== e.offset)
    fail('step ' + n + ' cursor line/display/offset=' +
      num(st.line, 'cursor_line') + '/' + num(st.line, 'display_col') + '/' +
      num(st.line, 'cursor_col') + '/' + num(st.line, 'point_offset') +
      ' want ' + e.line + '/' + e.display + '/' + e.display + '/' + e.offset)
  if (e.ppmCursor !== undefined) {
    const file = Path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm')
    const b = Fs.readFileSync(file)
    let p = 0
    function tok() {
      while (b[p] === 10 || b[p] === 13 || b[p] === 32 || b[p] === 9) p++
      const s = p
      while (p < b.length && b[p] > 32) p++
      return b.toString('ascii', s, p)
    }
    if (tok() !== 'P6') fail('bad PPM ' + file)
    const w = Number(tok()), h = Number(tok())
    tok()
    if (b[p] === 13 && b[p + 1] === 10) p += 2
    else p++
    const colCount = new Array(w).fill(0)
    const focusTopY0 = vp.contentTop + cursorPaneY * vp.lineH
    const chromeBottom = focusTopY0 + vp.lineH
    for (let y = 0; y < h - 20; y++) {
      // Skip top status bar and pane chrome/modeline rows; todo 164 orange
      // matches error/close-x accent pixels in window chrome.
      if (y < chromeBottom)
        continue
      // Todo 128/164: focused active-line underline shares the cursor orange;
      // mask each content row's bottom underline pixel row so only the
      // vertical cursor bars remain.
      if (((y - chromeBottom) % vp.lineH) === vp.lineH - 1)
        continue
      for (let x = 12; x < w; x++) {
        // The focused current-line gutter number shares the cursor orange;
        // mask the gutter rects found in the info gutter logs.
        if (gutters.some(g => x >= g.x0 && x < g.right))
          continue
        const k = p + (y * w + x) * 3
        if (b[k] === 220 && b[k + 1] === 50 && b[k + 2] === 47)
          colCount[x]++
      }
    }
    let minx = w, maxx = -1
    for (let x = 12; x < w; x++) {
      if (gutters.some(g => x >= g.x0 && x < g.right))
        continue
      if (colCount[x] > 0 && colCount[x] <= 2 * vp.lineH) {
        if (x < minx) minx = x
        if (x > maxx) maxx = x
      }
    }
    if (maxx < 0 || maxx - minx > 4)
      fail('step ' + n + ' cursor PPM x=' + minx + '..' + maxx)
    if (n === 21) ppmBaseX = minx
    const wantx = ppmBaseX + Math.round(e.ppmCursor * vp.cell)
    if (minx !== wantx)
      fail('step ' + n + ' cursor PPM x=' + minx + ' want ' + wantx)
  }
}
console.log('  editops ' + mode + ' phase6h wide cursor/click/combining mapping PASS')
NODE
  check_ppm_ink "$STEPS/phase6h/step-25.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6h/step-28.ppm" 800 400 100
  echo "test: PASS editops $mode phase6h wide cursor/click/combining mapping"

  # ---- Phase 6i: wide typing, hscroll clamp/reveal, syntax slice, click after scroll ----
  node - "$DIR/phase6i.txt" "$DIR/phase6i.json" <<'NODE'
const Fs = require('fs')
const [ script, expfile ] = process.argv.slice(2)
const cmds = []
const exp = []
function add(cmd, e) { cmds.push(cmd); exp.push(e) }
function key(cmd, line, display, offset, extra) {
  add(cmd, Object.assign({ line, display, offset }, extra || {}))
}
key('open-file wide.txt 3 1', 2, 0, 16)
key('scroll-to-x 0', 2, 0, 16)
key('scroll-to-x 1', 2, 0, 16)
key('scroll-to-x 2', 2, 0, 16)
key('scroll-to-x 1000', 2, 0, 16, { hscrollMaxLine: 120, hscrollMaxX: true })
key('scroll-to-x 0', 2, 0, 16)
key('key C-x .', 2, 0, 16)
key('key C-e', 2, 120, 196, { revealTarget: 120 })
key('key C-a', 2, 0, 16)
key('open-file wide.go 2 1', 1, 0, 10)
key('scroll-to-x 1', 1, 0, 10)
key('scroll-to-x 2', 1, 0, 10)
key('scroll-to-x 1000', 1, 0, 10, { hscrollMaxLine: 153, hscrollMaxX: true })
key('open-file wide.txt 3 1', 2, 0, 16)
key('scroll-to-x 1', 2, 0, 16)
add('click active 2 1', {
  line: 2, display: 2, offset: 19,
  click: { row: 2, col: 2, offset: 19 },
  scroll: 1
})
add('click active 2 0', {
  line: 2, display: 0, offset: 16,
  click: { row: 2, col: 1, offset: 16 },
  scroll: 0
})
key('open-file wide.txt 1 1', 0, 0, 0)
key('key End', 5, 0, 208)
key('key Home', 0, 0, 0)
key('key C-e', 0, 7, 10)
key('text 中', 0, 9, 13)
key('text 😀', 0, 11, 17)
key('text e', 0, 12, 18)
key('text \u0301', 0, 12, 20)
key('key C-b', 0, 12, 18)
key('key C-b', 0, 11, 17)
key('key C-f', 0, 12, 18)
key('key C-f', 0, 12, 20)
key('key C-a', 0, 0, 0)
key('key C-e', 0, 12, 20)
Fs.writeFileSync(script, cmds.join('\n') + '\n')
Fs.writeFileSync(expfile, JSON.stringify(exp))
NODE
  run_host phase6i
  node - "$DIR/phase6i.out" "$DIR/phase6i.json" "$STEPS/phase6i" "$mode" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ outFile, expFile, stepsDir, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const exp = JSON.parse(Fs.readFileSync(expFile, 'utf8'))
function fail(msg) { console.error('test: editops ' + mode + ' phase6i ' + msg); process.exit(1) }
let pending = { hs: [], shs: [], applies: [], clicks: [] }
const steps = {}
for (const line of lines) {
  if (line.startsWith('info host_hscroll ')) pending.hs.push(line)
  else if (line.startsWith('info service_hscroll ')) pending.shs.push(line)
  else if (line.startsWith('info window_event type=apply ')) pending.applies.push(line)
  else if (line.startsWith('info windowed_click ')) pending.clicks.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { hs: [], shs: [], applies: [], clicks: [] }
    }
  }
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function num(line, name) { return Number(field(line, name)) }
for (let i = 0; i < exp.length; i++) {
  const n = i + 1
  const st = steps[n]
  const e = exp[i]
  if (!st) fail('missing step ' + n + ' ' + JSON.stringify(e))
  if (num(st.line, 'cursor_line') !== e.line ||
      num(st.line, 'display_col') !== e.display ||
      num(st.line, 'cursor_col') !== e.display ||
      num(st.line, 'point_offset') !== e.offset)
    fail('step ' + n + ' cursor line/display/offset=' +
      num(st.line, 'cursor_line') + '/' + num(st.line, 'display_col') + '/' +
      num(st.line, 'point_offset') + ' want ' +
      e.line + '/' + e.display + '/' + e.offset)
  if (e.scroll !== undefined && num(st.line, 'scroll_x') !== e.scroll)
    fail('step ' + n + ' scroll_x=' + num(st.line, 'scroll_x') + ' want ' + e.scroll)
  if (e.hscrollMaxLine !== undefined) {
    const hs = st.hs.find(l => / host_hscroll /.test(' ' + l) && l.includes('moved='))
    if (!hs) fail('step ' + n + ' missing host_hscroll: ' + JSON.stringify(st.hs))
    if (num(hs, 'max_line_cols') !== e.hscrollMaxLine)
      fail('step ' + n + ' max_line_cols=' + field(hs, 'max_line_cols') +
        ' want ' + e.hscrollMaxLine + ': ' + hs)
    if (e.hscrollMaxX) {
      const cols = num(hs, 'viewport_cols')
      const want = e.hscrollMaxLine - cols + 1
      if (num(hs, 'x') !== want || num(hs, 'max_x') !== want)
        fail('step ' + n + ' hscroll clamp x/max_x=' + field(hs, 'x') + '/' +
          field(hs, 'max_x') + ' want ' + want + ': ' + hs)
    }
  }
  if (e.revealTarget !== undefined) {
    const sh = st.shs.find(l => l.includes('kind=cursor'))
    if (!sh) fail('step ' + n + ' missing service_hscroll cursor reveal')
    const cols = num(sh, 'viewport_cols')
    const want = e.revealTarget - cols + 1
    if (num(sh, 'target_col') !== e.revealTarget ||
        num(sh, 'x') !== want || num(sh, 'max_x') !== want)
      fail('step ' + n + ' reveal mismatch: ' + sh)
  }
  if (e.click) {
    const want = '"set-point","' + e.click.offset + '"'
    if (!st.applies.some(l => l.includes(want)))
      fail('step ' + n + ' missing set-point ' + e.click.offset)
    if (mode === 'windowed') {
      const re = new RegExp('^info windowed_click view=view-[0-9]+ line=' +
        e.click.row + ' col=' + e.click.col + ' offset=' + e.click.offset + ' ok=1$')
      if (!st.clicks.some(l => re.test(l)))
        fail('step ' + n + ' windowed_click mismatch: ' + JSON.stringify(st.clicks))
    }
  }
}
// Step 8/9 reveal (C-e/C-a on wide.txt line 3) uses display columns.
const revealCols = num(steps[8].line, 'viewport_cols')
const revealWant = 120 - revealCols + 1
const reveal = steps[8].shs.find(l => l.includes('kind=cursor'))
if (!reveal || num(reveal, 'target_col') !== 120 ||
    num(reveal, 'old_x') !== 8 || num(reveal, 'x') !== revealWant ||
    num(reveal, 'max_x') !== revealWant)
  fail('step 8 wide C-e reveal mismatch: ' + JSON.stringify(steps[8].shs))
const homeReveal = steps[9].shs.find(l => l.includes('kind=cursor'))
if (!homeReveal || num(homeReveal, 'target_col') !== 0 ||
    num(homeReveal, 'old_x') !== revealWant || num(homeReveal, 'x') !== 0)
  fail('step 9 wide C-a reveal mismatch: ' + JSON.stringify(steps[9].shs))
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] === 10 || b[p] === 13 || b[p] === 32 || b[p] === 9) p++
    const s = p
    while (p < b.length && b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
function differs(a, b) {
  if (a.length !== b.length) return true
  for (let i = 0; i < a.length; i++)
    if (a[i] !== b[i]) return true
  return false
}
const s2 = Fs.readFileSync(Path.join(stepsDir, 'step-02.ppm'))
const s3 = Fs.readFileSync(Path.join(stepsDir, 'step-03.ppm'))
const s4 = Fs.readFileSync(Path.join(stepsDir, 'step-04.ppm'))
if (!differs(s2, s3) || !differs(s3, s4))
  fail('wide hscroll PPM did not change for scroll 0/1/2 mid-glyph')
const s10 = Fs.readFileSync(Path.join(stepsDir, 'step-10.ppm'))
const s11 = Fs.readFileSync(Path.join(stepsDir, 'step-11.ppm'))
const s12 = Fs.readFileSync(Path.join(stepsDir, 'step-12.ppm'))
if (!differs(s10, s11) || !differs(s11, s12))
  fail('wide syntax hscroll PPM did not change for scroll 0/1/2')
for (const stepNo of [ 1, 8, 12, 13, 22, 25, 31 ]) {
  const im = readPpm(Path.join(stepsDir, 'step-' + String(stepNo).padStart(2, '0') + '.ppm'))
  if (!im.data.length) fail('empty PPM step ' + stepNo)
}
console.log('  editops ' + mode + ' phase6i wide typing/hscroll/syntax/click-scroll PASS')
NODE
  check_ppm_ink "$STEPS/phase6i/step-08.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6i/step-12.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6i/step-13.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6i/step-25.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6i/step-31.ppm" 800 400 100
  echo "test: PASS editops $mode phase6i wide typing/hscroll/syntax/click-scroll"

  # ---- Phase 6j: wide mid-glyph hscroll clipping keeps neighbor pane clean ----
  cat >"$DIR/phase6j.txt" <<'EOF'
open-file wide.txt 3 1
pane split vertical wide.txt
scroll-to-x 0
scroll-to-x 1
scroll-to-x 2
EOF
  run_host phase6j
  node - "$DIR/phase6j.out" "$STEPS/phase6j" "$mode" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ out, stepsDir, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
function fail(msg) { console.error('test: editops ' + mode + ' phase6j ' + msg); process.exit(1) }
let vp = null
for (const l of lines) {
  const m = l.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/)
  if (m) vp = { cols: Number(m[1]), rows: Number(m[2]), scale: Number(m[3]),
    cell: Number(m[4]), lineH: Number(m[5]) }
}
if (!vp) fail('missing viewport metrics')
let panes = {}
let paneSeq = -1
const steps = {}
for (const l of lines) {
  if (l.startsWith('info service_pane ')) {
    const m = l.match(/seq=(\d+) pane=(\S+) first_line=(-?\d+) scroll_x=(-?\d+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+)/)
    if (m) {
      const seq = Number(m[1])
      if (seq !== paneSeq) { paneSeq = seq; panes = {} }
      panes[m[2]] = { scrollX: Number(m[4]), x: Number(m[5]), y: Number(m[6]),
        cols: Number(m[7]), rows: Number(m[8]) }
    }
  }
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) steps[Number(m[1])] = {
      line: l, panes: JSON.parse(JSON.stringify(panes))
    }
  }
}
if (!steps[3] || !steps[4] || !steps[5]) fail('missing steps 3/4/5')
if (Number((steps[4].line.match(/ scroll_x=(-?\d+)/) || [])[1]) !== 1)
  fail('step 4 scroll_x not 1: ' + steps[4].line)
if (Number((steps[5].line.match(/ scroll_x=(-?\d+)/) || [])[1]) !== 2)
  fail('step 5 scroll_x not 2: ' + steps[5].line)
const activeField = (steps[3].line.match(/ active_pane=([^ ]+)/) || [])[1]
const active = steps[3].panes[activeField]
if (!active) fail('missing active pane rect ' + activeField)
const others = Object.keys(steps[3].panes).filter(id => id !== activeField)
  .map(id => ({ id, rect: steps[3].panes[id] }))
if (!others.length) fail('no neighbor pane present')
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] === 10 || b[p] === 13 || b[p] === 32 || b[p] === 9) p++
    const s = p
    while (p < b.length && b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad PPM magic')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, data: b.subarray(p) }
}
const margin = 8 * vp.scale
function rect(p) {
  const x0 = margin + Math.round(p.x * vp.cell)
  const x1 = margin + Math.round((p.x + p.cols) * vp.cell)
  const y0 = p.y * vp.lineH
  const y1 = (p.y + p.rows) * vp.lineH
  return { x0, y0, x1, y1 }
}
function regionDiff(imA, imB, r) {
  let diff = 0
  for (let y = r.y0; y < r.y1; y++) {
    for (let x = r.x0; x < r.x1; x++) {
      const i = (y * imA.w + x) * 3
      if (imA.data[i] !== imB.data[i] || imA.data[i + 1] !== imB.data[i + 1] ||
          imA.data[i + 2] !== imB.data[i + 2])
        diff++
    }
  }
  return diff
}
const a = readPpm(Path.join(stepsDir, 'step-03.ppm'))
const b = readPpm(Path.join(stepsDir, 'step-04.ppm'))
const c = readPpm(Path.join(stepsDir, 'step-05.ppm'))
const activeRect = rect(active)
for (const o of others) {
  const r = rect(o.rect)
  if (regionDiff(a, b, r) !== 0 || regionDiff(b, c, r) !== 0)
    fail('neighbor pane ' + o.id + ' changed when wide active pane scrolled')
}
if (regionDiff(a, b, activeRect) <= 0 || regionDiff(b, c, activeRect) <= 0)
  fail('wide active pane did not change pixels at scroll 0/1/2')
console.log('  editops ' + mode + ' phase6j wide mid-glyph clipping neighbor pane PPM PASS')
NODE
  check_ppm_ink "$STEPS/phase6j/step-03.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6j/step-04.ppm" 800 400 100
  check_ppm_ink "$STEPS/phase6j/step-05.ppm" 800 400 100
  if cmp -s "$STEPS/phase6j/step-03.ppm" "$STEPS/phase6j/step-04.ppm" ||
     cmp -s "$STEPS/phase6j/step-04.ppm" "$STEPS/phase6j/step-05.ppm"; then
    echo "test: editops $mode phase6j wide pane scroll PPM unchanged" >&2
    exit 1
  fi
  echo "test: PASS editops $mode phase6j wide mid-glyph clipping keeps neighbor pane clean"

  # ---- Phase 7: Dir/Code safety (no service apply event / no mutation) ----
  find "$WORK" -type f -exec sha256sum {} + | sort >"$TMP/$mode-before.sha"
  cat >"$DIR/phase7.txt" <<'EOF'
open-dir .
key Tab
key C-x Tab
key C-c ;
key A-z
key A-d
key A-Delete
key A-Backspace
key A-BS
key C-A-a
key C-A-e
key A-c
key A-l
key A-u
key A-t
key A-=
key C-x
key t
key A-d
key A-=
key C-x .
key C-x ,
scroll-x 5
click active 1 5
command run scroll right
command run scroll left
indent-line
indent-region
unindent-region
comment-region
uncomment-region
flush-trailing
flush-lines keep
delete-next-word
delete-previous-word
capitalize-word
lowercase-word
uppercase-word
transpose-words
transpose-chars
count-region
top-level-start
top-level-end
command run indent region
command run delete next word
command run delete previous word
command run capitalize word
command run lowercase word
command run uppercase word
command run transpose words
command run transpose chars
command run count region
command run top level start
command run top level end
focus ses_main
key Tab
key C-x Tab
key C-c ;
key A-z
key A-d
key A-Delete
key A-Backspace
key A-BS
key C-A-a
key C-A-e
key A-c
key A-l
key A-u
key A-t
key A-=
key C-x
key t
key C-x .
key C-x ,
scroll-x 5
command run scroll right
command run scroll left
indent-line
indent-region
comment-region
flush-trailing
delete-next-word
capitalize-word
count-region
command run comment region
command run delete next word
command run transpose chars
EOF
  run_host phase7
  if grep -q '^info window_event type=apply' "$DIR/phase7.out"; then
    echo "test: editops $mode non-editable surface leaked a service apply event" >&2
    grep '^info window_event type=apply' "$DIR/phase7.out" >&2 || true
    exit 1
  fi
  count=$(grep -c '^info edit_command .*ok=0 reason=not_editable no_mutation=1' "$DIR/phase7.out" || true)
  [ "$count" -ge 24 ] || {
    echo "test: editops $mode non-editable edit guards missing count=$count" >&2
    grep 'edit_command' "$DIR/phase7.out" >&2 || true
    exit 1
  }
  grep -q '^info host_hscroll action=scroll right source=key ' "$DIR/phase7.out" || {
    echo "test: editops $mode non-editable horizontal scroll key missing" >&2
    grep 'host_hscroll' "$DIR/phase7.out" >&2 || true; exit 1; }
  grep -q '^info host_hscroll action=scroll-x source=script ' "$DIR/phase7.out" || {
    echo "test: editops $mode non-editable horizontal scroll script missing" >&2
    grep 'host_hscroll' "$DIR/phase7.out" >&2 || true; exit 1; }
  grep -q '^info clipboard action=delete-word key=A-d source=key ok=0 reason=not_editable no_mutation=1$' "$DIR/phase7.out" || {
    echo "test: editops $mode non-editable delete-word clipboard guard missing" >&2
    grep 'clipboard' "$DIR/phase7.out" >&2 || true; exit 1; }
  grep -q '^info edit_command command="transpose chars" source=key key=C-x t ok=0 reason=not_editable no_mutation=1$' "$DIR/phase7.out" || {
    echo "test: editops $mode non-editable C-x t guard missing" >&2
    grep 'edit_command' "$DIR/phase7.out" >&2 || true; exit 1; }
  grep -q '^info host_command kind=execute command="indent region" source=direct context=service ok=0 result=context_mismatch' "$DIR/phase7.out" || {
    echo "test: editops $mode Dir/Code command context mismatch missing" >&2
    grep 'host_command' "$DIR/phase7.out" >&2 || true; exit 1; }
  for cname in 'delete next word' 'capitalize word' 'transpose chars' 'count region' 'top level end'; do
    grep -q "^info host_command kind=execute command=\"$cname\" source=direct context=service ok=0 result=context_mismatch" "$DIR/phase7.out" || {
      echo "test: editops $mode Dir/Code command context mismatch missing for $cname" >&2
      exit 1; }
  done
  find "$WORK" -type f -exec sha256sum {} + | sort >"$TMP/$mode-after.sha"
  cmp -s "$TMP/$mode-before.sha" "$TMP/$mode-after.sha" || {
    echo "test: editops $mode non-editable surface mutated workspace" >&2
    exit 1
  }
  echo "test: PASS editops $mode phase7 read-only Code/Dir safety"

  # ---- Phase 8: read-only role denied at service capability check ----
  cat >"$DIR/ro.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"apply","event":["command","indent line"],"base_seq":0}}
EOF
  set +e
  "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role read-only \
    --session "ses_editops_ro_${mode}" <"$DIR/ro.jsonl" \
    >"$DIR/ro.out" 2>"$DIR/ro.err"
  set -e
  grep -q '"code":"capability_denied"' "$DIR/ro.out" || {
    echo "test: editops $mode read-only role capability denial missing" >&2
    cat "$DIR/ro.out" "$DIR/ro.err" >&2 || true
    exit 1
  }

  # Token / env secret non-leak across host/service logs, workspace and PPMs.
  for f in "$DIR"/*.out "$DIR"/*.err "$DIR"/svc.* "$WORK"/* "$DIR"/*.ppm; do
    [ -f "$f" ] || continue
    if grep -Fq "$TOKEN_VALUE" "$f"; then
      echo "test: editops $mode capability token leaked into $f" >&2
      exit 1
    fi
    if grep -Fq "host-editops-secret" "$f"; then
      echo "test: editops $mode env secret leaked into $f" >&2
      exit 1
    fi
  done

  kill -0 "$SVC_PID" 2>/dev/null || {
    echo "test: editops $mode context died after host detach" >&2
    exit 1
  }
  cat >"$DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
  "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
    --session "ses_editops_${mode}_quit" <"$DIR/quit.jsonl" \
    >"$DIR/quit.out" 2>"$DIR/quit.err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || { echo "test: editops $mode quit rc=$rc" >&2; exit 1; }
  [ ! -e "$SOCK" ] && [ ! -e "$TOKEN" ] || {
    echo "test: editops $mode service cleanup incomplete" >&2
    exit 1
  }
}

EDITOPS_MODE=${TRICH_EDITOPS_MODE:-both}
case "$EDITOPS_MODE" in
  legacy)
    run_mode legacy ""
    ;;
  windowed)
    run_mode windowed "--windowed-view"
    ;;
  both)
    EDITOPS_IN_SUBSHELL=1 run_mode legacy "" >"$TMP/legacy.log" 2>&1 &
    pid_legacy=$!
    EDITOPS_IN_SUBSHELL=1 run_mode windowed "--windowed-view" >"$TMP/windowed.log" 2>&1 &
    pid_windowed=$!
    MODE_PIDS="$pid_legacy $pid_windowed"
    set +e
    wait "$pid_legacy"
    rc_legacy=$?
    wait "$pid_windowed"
    rc_windowed=$?
    set -e
    MODE_PIDS=""
    cat "$TMP/legacy.log" || true
    cat "$TMP/windowed.log" || true
    if [ "$rc_legacy" -ne 0 ] || [ "$rc_windowed" -ne 0 ]; then
      echo "test: editops mode failed legacy=$rc_legacy windowed=$rc_windowed" >&2
      exit 1
    fi
    ;;
  *)
    echo "test: invalid TRICH_EDITOPS_MODE=$EDITOPS_MODE (want legacy|windowed|both)" >&2
    exit 2
    ;;
esac
echo "test: PASS host indent/comment/trailing editing commands ($EDITOPS_MODE)"
