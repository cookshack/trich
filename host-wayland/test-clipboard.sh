#!/bin/sh
# Headless acceptance test for editable region/clipboard/kill-ring editing:
# native host keyboard shortcuts + command table + script clipboard hooks +
# kill-ring/log assertions + byte-exact save/undo/redo + read-only Code/Dir
# safety + graceful no-focus fallback + real wl_data_device selection write.
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=$(cd .. && pwd)
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.mjs"

if [ ! -x "$BIN" ]; then
  make
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-clip.$$"
RUNTIME="$TMP/runtime"
WORK="$TMP/work"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
WESTON_PID=""
SVC_PID=""

cleanup() {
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

mkdir -p "$RUNTIME" "$WORK"
chmod 700 "$RUNTIME"
printf 'alpha\nbeta\ngamma\n' >"$WORK/edit.txt"
printf 'one\ntwo\nthree\n' >"$WORK/kill.txt"
printf 'hello\n' >"$WORK/paste.txt"
printf 'abcdef\n' >"$WORK/mark.txt"
printf 'alpha\nbeta\ngamma\n' >"$WORK/region.txt"
printf 'abcdef\n' >"$WORK/region2.txt"
printf 'DELETESECRET two three\n' >"$WORK/delete.txt"
printf 'one two three\n' >"$WORK/deletecmd.txt"
printf 'foo---bar baz\n' >"$WORK/deletealias.txt"
printf 'EXTEXThello\n' >"$TMP/want-paste"
printf 'abcdef\n' >"$TMP/want-mark"

if [ -n "${TRICH_HOST_TEST_WAYLAND_SOCKET:-}" ] && [ -S "$TRICH_HOST_TEST_WAYLAND_SOCKET" ]; then
  ln -sf "$TRICH_HOST_TEST_WAYLAND_SOCKET" "$RUNTIME/wayland-clip"
  : > "$TMP/weston.log"
else
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
      --backend=headless-backend.so \
      --socket=wayland-clip \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$TMP/weston.log" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$RUNTIME" weston \
      --backend=headless-backend.so \
      --socket=wayland-clip \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$TMP/weston.log" >/dev/null 2>&1 &
  fi
  WESTON_PID=$!
  i=0
  while [ ! -S "$RUNTIME/wayland-clip" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$WESTON_PID" 2>/dev/null; then
      echo "test: clip weston exited before socket" >&2
      cat "$TMP/weston.log" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  if [ ! -S "$RUNTIME/wayland-clip" ]; then
    echo "test: clip weston socket did not appear" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  fi
fi

"$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME" \
  --work "$WORK" --context-id ctx-host-clip --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TMP/svc.out" 2>"$TMP/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: clip service exited early" >&2
    cat "$TMP/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || { echo "test: clip service socket missing" >&2; cat "$TMP/svc.err" >&2 || true; exit 1; }
TOKEN_VALUE=$(cat "$TOKEN")

cat >"$TMP/check-view.mjs" <<'NODE'
import Fs from 'node:fs'
const [ outFile, file, wantTextFile, wantPoint, wantMark ] = process.argv.slice(2)
const wantText = Fs.readFileSync(wantTextFile, 'utf8')
const lines = Fs.readFileSync(outFile, 'utf8').trim().split('\n')
let res = null
for (const line of lines) {
  try {
    const obj = JSON.parse(line)
    if (obj && obj.type === 'response' && obj.ok === true && obj.view)
      res = obj
  }
  catch (e) {}
}
if (!res) { console.error('no view response in ' + outFile); process.exit(1) }
const v = res.view
const sv = (v.views || []).find(e => e.kind === 'editable' && e.title === file) ||
           ((v.views || []).find(e => e.kind === 'editable') || {})
const text = sv.buffer && typeof sv.buffer.text === 'string'
  ? sv.buffer.text
  : (v.buffer && typeof v.buffer.text === 'string' ? v.buffer.text : null)
if (text !== wantText) {
  console.error('state text mismatch for ' + file + ': got ' + JSON.stringify(text) +
    ' want ' + JSON.stringify(wantText))
  process.exit(1)
}
const point = sv.point && typeof sv.point.offset === 'number'
  ? sv.point.offset : (v.point ? v.point.offset : -1)
if (String(point) !== wantPoint) {
  console.error('state point mismatch: got ' + point + ' want ' + wantPoint)
  process.exit(1)
}
const mark = sv.buffer && sv.buffer.mark != null
  ? sv.buffer.mark : (v.buffer ? v.buffer.mark : null)
if (String(mark) !== wantMark) {
  console.error('state mark mismatch: got ' + mark + ' want ' + wantMark)
  process.exit(1)
}
const wantMarkActive = process.argv[7]
if (wantMarkActive != null) {
  const markActive = sv.buffer && sv.buffer.mark_active != null
    ? sv.buffer.mark_active : (v.buffer ? v.buffer.mark_active : null)
  if (String(markActive) !== wantMarkActive) {
    console.error('state mark_active mismatch: got ' + markActive +
      ' want ' + wantMarkActive)
    process.exit(1)
  }
}
NODE

query_view() {
  name=$1
  printf '{"op":"hello"}\n{"op":"raw","request":{"op":"view"}}\n' \
    >"$TMP/query-$name.jsonl"
  node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
    --session "clipq-$name" <"$TMP/query-$name.jsonl" >"$TMP/query-$name.out"
}

run_host() {
  name=$1
  shift
  out="$TMP/$name.out"
  err="$TMP/$name.err"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-clip \
    timeout 40 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
    --role edit "$@" >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: clip host $name exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  if ! grep -q '^stage ready ' "$err"; then
    echo "test: clip host $name missing ready stage" >&2
    cat "$err" >&2 || true
    exit 1
  fi
  if grep -q 'response_ok=0' "$out"; then
    echo "test: clip host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$out"; then
    echo "test: clip host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$out" >&2 || true
    exit 1
  fi
}

check_ppm() {
  ppm=$1
  PPM_FILE="$ppm" node - <<'NODE'
const Fs = require('fs')
const file = process.env.PPM_FILE
const buf = Fs.readFileSync(file)
if (buf.toString('ascii', 0, 2) !== 'P6') { console.error('bad PPM'); process.exit(1) }
let pos = 2
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
const w = Number(tok()), h = Number(tok()), max = Number(tok())
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2
else pos++
const data = buf.subarray(pos)
if (w !== 800 || h !== 400 || max !== 255 || data.length !== w * h * 3) {
  console.error('bad PPM shape ' + w + 'x' + h + ' max=' + max + ' len=' + data.length)
  process.exit(1)
}
let ink = 0
for (let y = 0; y < h - 20; y++)
  for (let x = 0; x < w; x++) {
    const i = (y * w + x) * 3
    if (data[i] !== 30 || data[i + 1] !== 30 || data[i + 2] !== 30) ink++
  }
if (ink < 100) { console.error('PPM ink too low: ' + ink); process.exit(1) }
NODE
}

# ---- Phase 1: mark/copy/cut/yank/undo/redo/save + PPM evidence ----
cat >"$TMP/script1.txt" <<'SCRIPT'
open-file edit.txt 1 1
point 0
key C-space
point 5
key A-w
key C-w
key C-y
key C-/
key C-/
key C-x C-r
key C-x
key C-s
SCRIPT
mkdir -p "$TMP/steps1"
run_host p1 --exit-after-ready --script "$TMP/script1.txt" \
  --ppm-step-dir "$TMP/steps1" --ppm "$TMP/p1.ppm" \
  --width 800 --height 400
printf '\nbeta\ngamma\n' >"$TMP/want-edit"
cmp -s "$WORK/edit.txt" "$TMP/want-edit" || {
  echo "test: byte-exact save after cut/yank/undo/redo mismatch" >&2
  od -An -tx1 "$WORK/edit.txt" >&2 || true
  exit 1
}
query_view p1
node "$TMP/check-view.mjs" "$TMP/query-p1.out" edit.txt "$TMP/want-edit" 0 null
grep -q '^info service_clipboard id=.* action=copy bytes=5$' "$TMP/p1.out" || {
  echo "test: copy clipboard response missing" >&2; grep 'service_clipboard\|clipboard' "$TMP/p1.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=copy source=key ok=1 bytes=5$' "$TMP/p1.out" || {
  echo "test: copy host log missing" >&2; grep 'clipboard' "$TMP/p1.out" >&2 || true; exit 1; }
grep -Eq '^info clipboard_wayland action=write ok=0 reason=(no_seat|no_focus) fallback=internal bytes=5$' "$TMP/p1.out" || {
  echo "test: no-seat/no-focus fallback log missing" >&2; grep 'clipboard' "$TMP/p1.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=cut source=key ok=1 bytes=5$' "$TMP/p1.out" || {
  echo "test: cut host log missing" >&2; exit 1; }
grep -q '^info clipboard action=paste source=key/kill-ring ok=1$' "$TMP/p1.out" || {
  echo "test: paste kill-ring log missing" >&2; grep 'clipboard' "$TMP/p1.out" >&2 || true; exit 1; }
grep -q '^info window_event .*event=\["command","copy"\]' "$TMP/p1.out" || {
  echo "test: copy command event missing" >&2; exit 1; }
grep -q '^info window_event .*event=\["command","cut"\]' "$TMP/p1.out" || {
  echo "test: cut command event missing" >&2; exit 1; }
check_ppm "$TMP/p1.ppm"
check_ppm "$TMP/steps1/step-12.ppm"
echo "test: PASS phase 1 mark/copy/cut/yank/undo/redo/save/PPM"

# ---- Phase 1b: active-region A-w copy clears selection, keeps mark ----
cat >"$TMP/script1b.txt" <<'SCRIPT'
open-file region.txt 1 1
point 0
key C-space
point 5
key A-w
SCRIPT
mkdir -p "$TMP/steps1b"
run_host p1b --exit-after-ready --script "$TMP/script1b.txt" \
  --ppm-step-dir "$TMP/steps1b" --ppm "$TMP/p1b.ppm" \
  --width 800 --height 400
printf 'alpha\nbeta\ngamma\n' >"$TMP/want-region"
cmp -s "$WORK/region.txt" "$TMP/want-region" || {
  echo "test: active A-w copy mutated region.txt" >&2
  cat "$WORK/region.txt" >&2 || true
  exit 1
}
query_view p1b
node "$TMP/check-view.mjs" "$TMP/query-p1b.out" region.txt \
  "$TMP/want-region" 5 0 false
grep -q '^info service_clipboard id=.* action=copy bytes=5$' "$TMP/p1b.out" || {
  echo "test: active copy service clipboard response missing" >&2
  grep 'service_clipboard\|clipboard' "$TMP/p1b.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=copy source=key ok=1 bytes=5$' "$TMP/p1b.out" || {
  echo "test: active copy host clipboard log missing" >&2
  grep 'clipboard' "$TMP/p1b.out" >&2 || true; exit 1; }
grep -q '^info window_event .*event=\["command","copy"\]' "$TMP/p1b.out" || {
  echo "test: active copy command event missing" >&2; exit 1; }
node - "$TMP/steps1b/step-04.ppm" "$TMP/steps1b/step-05.ppm" <<'NODE'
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
const active = countColor(process.argv[2], 8, 62, 85)
const copied = countColor(process.argv[3], 8, 62, 85)
if (!(active > 50)) {
  console.error('test: active region selection pixels missing active=' + active)
  process.exit(1)
}
if (!(copied < active - 50)) {
  console.error('test: A-w copy did not clear visual selection active=' +
    active + ' copied=' + copied)
  process.exit(1)
}
console.log('  region-active A-w selection pixels active=' + active +
  ' copied=' + copied + ' PASS')
NODE
check_ppm "$TMP/p1b.ppm"
check_ppm "$TMP/steps1b/step-04.ppm"
check_ppm "$TMP/steps1b/step-05.ppm"
echo "test: PASS phase 1b active-region A-w copy clear-selection/persistent-mark"

# ---- Phase 1c: inactive mark copy/cut/yank/roll compatibility ----
cat >"$TMP/script1c.txt" <<'SCRIPT'
open-file region2.txt 1 1
point 0
key C-space
point 3
key A-w
point 1
key A-w
point 2
key C-w
key C-y
key A-y
key C-x
key C-s
SCRIPT
run_host p1c --exit-after-ready --script "$TMP/script1c.txt" \
  --width 800 --height 300
printf 'acdef\n' >"$TMP/want-region2"
cmp -s "$WORK/region2.txt" "$TMP/want-region2" || {
  echo "test: inactive-mark copy/cut/yank/roll save mismatch" >&2
  cat "$WORK/region2.txt" >&2 || true
  exit 1
}
query_view p1c
node "$TMP/check-view.mjs" "$TMP/query-p1c.out" region2.txt \
  "$TMP/want-region2" 1 0 false
[ "$(grep -c '^info clipboard action=copy source=key ok=1 bytes=3$' "$TMP/p1c.out")" -eq 1 ] || {
  echo "test: active region copy bytes=3 log missing" >&2
  grep 'clipboard' "$TMP/p1c.out" >&2 || true; exit 1; }
[ "$(grep -c '^info clipboard action=copy source=key ok=1 bytes=1$' "$TMP/p1c.out")" -eq 1 ] || {
  echo "test: inactive mark copy bytes=1 log missing" >&2
  grep 'clipboard' "$TMP/p1c.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=cut source=key ok=1 bytes=2$' "$TMP/p1c.out" || {
  echo "test: inactive mark cut log missing" >&2
  grep 'clipboard' "$TMP/p1c.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=paste source=key/kill-ring ok=1$' "$TMP/p1c.out" || {
  echo "test: inactive mark yank log missing" >&2
  grep 'clipboard' "$TMP/p1c.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=paste-roll source=key ok=1$' "$TMP/p1c.out" || {
  echo "test: inactive mark yank-roll log missing" >&2
  grep 'clipboard' "$TMP/p1c.out" >&2 || true; exit 1; }
echo "test: PASS phase 1c inactive-mark copy/cut/yank/roll compatibility"

# ---- Phase 2: C-k coalescing kill ring + C-y ----
cat >"$TMP/script2.txt" <<'SCRIPT'
open-file kill.txt 1 1
point 0
key C-k
key C-k
key C-y
key C-x
key C-s
SCRIPT
run_host p2 --exit-after-ready --script "$TMP/script2.txt" \
  --width 800 --height 300
printf 'one\ntwo\nthree\n' >"$TMP/want-kill"
cmp -s "$WORK/kill.txt" "$TMP/want-kill" || {
  echo "test: kill-line coalesce/yank/save mismatch" >&2
  cat "$WORK/kill.txt" >&2 || true
  exit 1
}
query_view p2
node "$TMP/check-view.mjs" "$TMP/query-p2.out" kill.txt "$TMP/want-kill" 4 0
grep -q '^info clipboard action=cut-line source=key ok=1 bytes=3$' "$TMP/p2.out" || {
  echo "test: first cut-line bytes=3 missing" >&2; grep 'clipboard' "$TMP/p2.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=cut-line source=key ok=1 bytes=4$' "$TMP/p2.out" || {
  echo "test: coalesced cut-line bytes=4 missing" >&2; grep 'clipboard' "$TMP/p2.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=paste source=key/kill-ring ok=1$' "$TMP/p2.out" || {
  echo "test: kill-line yank log missing" >&2; exit 1; }
echo "test: PASS phase 2 C-k kill ring coalesce + yank"

# ---- Phase 2b: delete-word clipboard sync/publish + undo/redo/save ----
cat >"$TMP/script2b.txt" <<'SCRIPT'
open-file delete.txt 1 1
point 0
key A-d
key C-x u
key C-x C-r
key C-x C-s
open-file deletecmd.txt 1 1
point 13
command run delete previous word
key C-x C-s
open-file deletealias.txt 1 1
point 3
key A-BS
key C-x C-s
SCRIPT
run_host p2b --exit-after-ready --script "$TMP/script2b.txt" \
  --ppm "$TMP/p2b.ppm" --width 800 --height 400
printf ' two three\n' >"$TMP/want-delete"
cmp -s "$WORK/delete.txt" "$TMP/want-delete" || {
  echo "test: A-d undo/redo/save bytes mismatch" >&2
  cat "$WORK/delete.txt" >&2 || true
  exit 1
}
printf 'one two \n' >"$TMP/want-deletecmd"
cmp -s "$WORK/deletecmd.txt" "$TMP/want-deletecmd" || {
  echo "test: command delete previous word bytes mismatch" >&2
  cat "$WORK/deletecmd.txt" >&2 || true
  exit 1
}
printf '\055\055\055bar baz\n' >"$TMP/want-deletealias"
cmp -s "$WORK/deletealias.txt" "$TMP/want-deletealias" || {
  echo "test: A-BS alias bytes mismatch" >&2
  cat "$WORK/deletealias.txt" >&2 || true
  exit 1
}
grep -q '^info window_event .*event=\["key","A-d"\]' "$TMP/p2b.out" || {
  echo "test: A-d key event missing" >&2; grep 'window_event' "$TMP/p2b.out" >&2 || true; exit 1; }
grep -q '^info service_clipboard id=.* action=delete-word bytes=12$' "$TMP/p2b.out" || {
  echo "test: A-d delete-word service clipboard missing" >&2; grep 'service_clipboard\|clipboard' "$TMP/p2b.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=delete-word source=key ok=1 bytes=12$' "$TMP/p2b.out" || {
  echo "test: A-d delete-word host clipboard log missing" >&2; grep 'clipboard' "$TMP/p2b.out" >&2 || true; exit 1; }
grep -Eq '^info clipboard_wayland action=write ok=0 reason=(no_seat|no_focus) fallback=internal bytes=12$' "$TMP/p2b.out" || {
  echo "test: delete-word publish fallback log missing" >&2; grep 'clipboard' "$TMP/p2b.out" >&2 || true; exit 1; }
grep -q '^info host_command kind=execute command="delete previous word" source=direct context=service ok=1 result=ok' "$TMP/p2b.out" || {
  echo "test: delete previous word command log missing" >&2; grep 'host_command' "$TMP/p2b.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=delete-word source=command ok=1 bytes=5$' "$TMP/p2b.out" || {
  echo "test: delete-word command clipboard log missing" >&2; grep 'clipboard' "$TMP/p2b.out" >&2 || true; exit 1; }
grep -q '^info window_event .*event=\["command","delete previous word"\]' "$TMP/p2b.out" || {
  echo "test: delete previous word command event missing" >&2; exit 1; }
grep -q '^info window_event .*event=\["key","A-BS"\]' "$TMP/p2b.out" || {
  echo "test: A-BS key event missing" >&2; exit 1; }
grep -q '^info clipboard action=delete-word source=key ok=1 bytes=3$' "$TMP/p2b.out" || {
  echo "test: A-BS delete-word clipboard log missing" >&2; grep 'clipboard' "$TMP/p2b.out" >&2 || true; exit 1; }
if grep -E '^info (clipboard|clipboard_wayland|service_clipboard|window_event)' "$TMP/p2b.out" |
   grep -Fq 'DELETESECRET'; then
  echo "test: delete-word buffer text leaked into clipboard/window logs" >&2
  exit 1
fi
check_ppm "$TMP/p2b.ppm"
echo "test: PASS phase 2b delete-word clipboard sync/publish + undo/redo/save"

# ---- Phase 3: script clipboard hooks + external paste/clear/fallback ----
cat >"$TMP/script3.txt" <<'SCRIPT'
open-file paste.txt 1 1
clipboard set CLIPSECRET
clipboard status
clipboard clear
clipboard set EXT
clipboard read
clipboard status
point 0
key C-y
clipboard clear
clipboard status
key C-y
SCRIPT
run_host p3 --exit-after-ready --script "$TMP/script3.txt" \
  --width 800 --height 300
query_view p3
printf 'EXTEXThello\n' >"$TMP/want-paste"
node "$TMP/check-view.mjs" "$TMP/query-p3.out" paste.txt "$TMP/want-paste" 6 3
grep -q '^info clipboard action=set source=script ok=1 bytes=10 ' "$TMP/p3.out" || {
  echo "test: clipboard set CLIPSECRET missing" >&2; grep 'clipboard' "$TMP/p3.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=read source=script ok=1 origin=internal bytes=3$' "$TMP/p3.out" || {
  echo "test: clipboard read internal missing" >&2; grep 'clipboard' "$TMP/p3.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=paste source=key/internal ok=1 bytes=3$' "$TMP/p3.out" || {
  echo "test: clipboard external paste missing" >&2; grep 'clipboard' "$TMP/p3.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=clear source=script ok=1$' "$TMP/p3.out" || {
  echo "test: clipboard clear missing" >&2; exit 1; }
grep -q '^info clipboard action=paste source=key/kill-ring ok=1$' "$TMP/p3.out" || {
  echo "test: clipboard post-clear kill-ring paste missing" >&2; grep 'clipboard' "$TMP/p3.out" >&2 || true; exit 1; }
if grep -Fq 'CLIPSECRET' "$TMP/p3.out" "$TMP/p3.err"; then
  echo "test: clipboard content leaked into host logs" >&2
  exit 1
fi
echo "test: PASS phase 3 clipboard script hooks + external/fallback paste"

# ---- Phase 4: mark set/unset toggle + commands + no-mark safety ----
cat >"$TMP/script4.txt" <<'SCRIPT'
open-file mark.txt 1 1
point 0
key C-space
point 2
key C-space
key C-w
key A-w
command run mark set
point 4
command run mark exchange
SCRIPT
run_host p4 --exit-after-ready --script "$TMP/script4.txt" \
  --width 800 --height 300
query_view p4
node "$TMP/check-view.mjs" "$TMP/query-p4.out" mark.txt "$TMP/want-mark" 2 4
grep -q '^info clipboard action=mark source=key ok=1 toggle=1$' "$TMP/p4.out" || {
  echo "test: mark toggle logs missing" >&2; grep 'clipboard' "$TMP/p4.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=cut source=key ok=0 reason=empty$' "$TMP/p4.out" || {
  echo "test: no-mark cut no-op missing" >&2; grep 'clipboard' "$TMP/p4.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=copy source=key ok=0 reason=empty$' "$TMP/p4.out" || {
  echo "test: no-mark copy no-op missing" >&2; grep 'clipboard' "$TMP/p4.out" >&2 || true; exit 1; }
grep -q '^info host_status text="Set a mark first' "$TMP/p4.out" || {
  echo "test: no-mark copy echo missing" >&2; grep -o '"echo":"[^"]*"' "$TMP/p4.out" >&2 || true; exit 1; }
# Todo 134: the next user input/command (mark set) clears the stale echo,
# so the later view query reports the normal empty echo.
grep -q '"echo":""' "$TMP/query-p4.out" || {
  echo "test: no-mark copy stale echo not cleared by next command" >&2
  grep -o '"echo":"[^"]*"' "$TMP/query-p4.out" >&2 || true; exit 1; }
grep -q '^info host_command kind=execute command="mark set" source=direct context=service ok=1 result=ok .*mode=editable$' "$TMP/p4.out" || {
  echo "test: mark set command missing" >&2; grep 'host_command' "$TMP/p4.out" >&2 || true; exit 1; }
grep -q '^info host_command kind=execute command="mark exchange" source=direct context=service ok=1 result=ok .*mode=editable$' "$TMP/p4.out" || {
  echo "test: mark exchange command missing" >&2; exit 1; }
echo "test: PASS phase 4 mark toggle/set/unset/commands/no-mark safety"

# ---- Phase 5: Dir/Code safety (no requests, no mutation) ----
cat >"$TMP/script5.txt" <<'SCRIPT'
open-dir .
key C-w
key C-y
key C-k
key A-d
key A-Delete
key A-Backspace
key A-BS
command run delete next word
command run delete previous word
command run copy
focus ses_main
key C-w
key C-y
key C-k
key A-d
key A-Delete
key A-Backspace
key A-BS
command run delete next word
command run delete previous word
command run cut
command run paste
SCRIPT
run_host p5 --exit-after-ready --script "$TMP/script5.txt" \
  --width 800 --height 300
[ "$(grep -c '^info clipboard action=cut key=C-w source=key ok=0 reason=not_editable no_mutation=1$' "$TMP/p5.out")" -ge 2 ] || {
  echo "test: non-editable cut guards missing" >&2; grep 'clipboard' "$TMP/p5.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=paste key=C-y source=key ok=0 reason=not_editable no_mutation=1$' "$TMP/p5.out" || {
  echo "test: non-editable paste guard missing" >&2; grep 'clipboard' "$TMP/p5.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=cut-line key=C-k source=key ok=0 reason=not_editable no_mutation=1$' "$TMP/p5.out" || {
  echo "test: non-editable cut-line guard missing" >&2; exit 1; }
[ "$(grep -c '^info clipboard action=delete-word key=.* source=key ok=0 reason=not_editable no_mutation=1$' "$TMP/p5.out" || true)" -ge 4 ] || {
  echo "test: non-editable delete-word key guards missing" >&2; grep 'clipboard' "$TMP/p5.out" >&2 || true; exit 1; }
grep -q '^info host_command kind=execute command="copy" source=direct context=service ok=0 result=context_mismatch' "$TMP/p5.out" || {
  echo "test: Dir copy command context mismatch missing" >&2; grep 'host_command' "$TMP/p5.out" >&2 || true; exit 1; }
grep -q '^info host_command kind=execute command="cut" source=direct context=service ok=0 result=context_mismatch' "$TMP/p5.out" || {
  echo "test: Code cut command context mismatch missing" >&2; exit 1; }
grep -q '^info host_command kind=execute command="paste" source=direct context=service ok=0 result=context_mismatch' "$TMP/p5.out" || {
  echo "test: Code paste command context mismatch missing" >&2; exit 1; }
grep -q '^info host_command kind=execute command="delete next word" source=direct context=service ok=0 result=context_mismatch' "$TMP/p5.out" || {
  echo "test: non-editable delete next word command mismatch missing" >&2; exit 1; }
grep -q '^info host_command kind=execute command="delete previous word" source=direct context=service ok=0 result=context_mismatch' "$TMP/p5.out" || {
  echo "test: non-editable delete previous word command mismatch missing" >&2; exit 1; }
if grep -q '^info window_event .*event=\["key","C-w"\]\|^info window_event .*event=\["key","C-y"\]\|^info window_event .*event=\["key","C-k"\]\|^info window_event .*event=\["key","A-d"\]\|^info window_event .*event=\["key","A-Delete"\]\|^info window_event .*event=\["key","A-Backspace"\]\|^info window_event .*event=\["key","A-BS"\]' "$TMP/p5.out"; then
  echo "test: non-editable clipboard/delete key leaked a service event" >&2
  exit 1
fi
printf 'abcdef\n' >"$TMP/want-mark"
cmp -s "$WORK/mark.txt" "$TMP/want-mark" || {
  echo "test: non-editable surface mutated a file" >&2
  exit 1
}
echo "test: PASS phase 5 read-only Code/Dir safety"

# ---- Phase 6: --clipboard-text option + no-seat fallback status ----
cat >"$TMP/script6.txt" <<'SCRIPT'
clipboard status
SCRIPT
run_host p6 --exit-after-ready --clipboard-text HEADLESS-CLIP \
  --script "$TMP/script6.txt" --width 800 --height 200
grep -q '^info clipboard action=init source=flag ok=1 bytes=13$' "$TMP/p6.out" || {
  echo "test: --clipboard-text init log missing" >&2; grep 'clipboard' "$TMP/p6.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=status source=script bytes=13 owned=0 ' "$TMP/p6.out" || {
  echo "test: --clipboard-text status log missing" >&2; grep 'clipboard' "$TMP/p6.out" >&2 || true; exit 1; }
if grep -q '^info warning=no_wl_seat' "$TMP/p6.err" || grep -q '^info warning=no_wl_seat' "$TMP/p6.out"; then
  grep -q 'data_device=0 seat=0 focused=0' "$TMP/p6.out" || {
    echo "test: no-seat status mismatch" >&2; grep 'clipboard status\|action=status' "$TMP/p6.out" >&2 || true; exit 1; }
fi
echo "test: PASS phase 6 --clipboard-text + graceful no-seat fallback"

# token / secret leak checks
if grep -Fq "$TOKEN_VALUE" "$TMP"/*.out "$TMP"/*.err "$TMP"/svc.* "$WORK"/* 2>/dev/null; then
  echo "test: capability token leaked into clipboard test output" >&2
  exit 1
fi
if grep -aFq "$TOKEN_VALUE" "$TMP"/*.ppm "$TMP"/steps1/*.ppm 2>/dev/null; then
  echo "test: capability token leaked into clipboard test PPM" >&2
  exit 1
fi

# cleanup service via command-role quit
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$TMP/quit.jsonl"
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  --session clip-quit <"$TMP/quit.jsonl" >"$TMP/quit.out" 2>"$TMP/quit.err"
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
[ ! -e "$SOCK" ] || { echo "test: clipboard service socket not cleaned" >&2; exit 1; }
echo "test: PASS editable region/clipboard/kill-ring native acceptance"
