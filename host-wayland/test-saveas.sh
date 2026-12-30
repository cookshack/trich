#!/bin/sh
# Headless Weston acceptance test for native save-as and revert-buffer:
# Go context service + host transient prompts, C-x C-w / C-c A-r / A-x
# commands, inline cursor editing, overwrite confirm/cancel, outside path
# attempts, binary/read-only/Code/Dir safety, dirty confirmation, external disk reload,
# legacy/windowed views, PPM/log evidence and token non-leak.
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=$(cd .. && pwd)
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.mjs"
FIXTURE="$ROOT/logic-go/fixtures/opencode-session.events.jsonl"

if [ ! -x "$BIN" ]; then
  make
fi

TMP="/tmp/opencode/trich-saveas-test.$$"
RUNTIME="$TMP/runtime"
LOG="$TMP/weston.log"
WESTON_PID=""
SVC_PID=""
SVC2_PID=""
mkdir -p "$TMP"
cleanup() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ -n "${SVC2_PID:-}" ]; then
    kill -TERM "$SVC2_PID" 2>/dev/null || true
    wait "$SVC2_PID" 2>/dev/null || true
    SVC2_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    kill -KILL -"$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

fail() {
  echo "test: FAIL $*" >&2
  exit 1
}

require_stage() {
  errfile=$1
  stage=$2
  grep -q "^stage $stage " "$errfile" || {
    echo "test: missing stage $stage in $errfile" >&2
    cat "$errfile" >&2 || true
    exit 1
  }
}

check_ppm() {
  ppm=$1
  min=${2:-100}
  [ -s "$ppm" ] || fail "missing PPM $ppm"
  [ "$(head -c 2 "$ppm")" = "P6" ] || fail "bad PPM magic $ppm"
  PPM_FILE="$ppm" PPM_MIN="$min" node <<'NODE'
const fs = require('fs')
const buf = fs.readFileSync(process.env.PPM_FILE)
let pos = 0
function tok() {
  while (pos < buf.length && [ 10, 13, 32, 9 ].includes(buf[pos])) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
if (tok() !== 'P6') process.exit(1)
const w = Number(tok()), h = Number(tok()), mx = Number(tok())
if (!w || !h || mx !== 255) process.exit(1)
if (buf[pos] === 13) pos++
pos++
const data = buf.subarray(pos)
if (data.length !== w * h * 3) process.exit(1)
let ink = 0
for (let y = 0; y < h - 20; y++)
  for (let x = 0; x < w; x++) {
    const i = (y * w + x) * 3
    if (data[i] !== 30 || data[i + 1] !== 30 || data[i + 2] !== 30) ink++
  }
if (ink < Number(process.env.PPM_MIN)) {
  console.error('PPM ink ' + ink + ' < ' + process.env.PPM_MIN)
  process.exit(1)
}
NODE
}

wait_socket() {
  sock=$1
  pid=$2
  err=$3
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 1000 ]; do
    kill -0 "$pid" 2>/dev/null || { cat "$err" >&2 || true; fail "service exited before socket $sock"; }
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$sock" ] || { cat "$err" >&2 || true; fail "socket did not appear: $sock"; }
}

start_service() {
  runtime=$1
  work=$2
  out=$3
  err=$4
  shift 4
  mkdir -p "$runtime" "$work"
  chmod 700 "$runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$runtime" --work "$work" \
    --context-id "ctx-saveas-$(basename "$runtime")" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 "$@" \
    >"$out" 2>"$err" &
}

stop_service() {
  pid=$1
  runtime=$2
  node "$AGENT_CLI" --socket "$runtime/context.sock" \
    --token-file "$runtime/token" --role command \
    --session ses_saveas_quit <<'EOF' >"$TMP/quit.out" 2>"$TMP/quit.err"
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
  set +e
  wait "$pid"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || { cat "$TMP/quit.out" "$TMP/quit.err" >&2 || true; fail "service quit exit $rc"; }
  [ ! -e "$runtime/context.sock" ] || fail "socket not removed on quit"
  [ ! -e "$runtime/token" ] || fail "token not removed on quit"
}

run_host() {
  name=$1
  sock=$2
  token=$3
  role=$4
  shift 4
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$sock" --token-file "$token" --role "$role" \
    --exit-after-ready "$@" \
    >"$TMP/$name.out" 2>"$TMP/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: host $name rc=$rc" >&2
    cat "$TMP/$name.out" "$TMP/$name.err" >&2 || true
    fail "host $name failed"
  }
  require_stage "$TMP/$name.err" ready
}

# Shared runner Weston when available, else private headless Weston.
mkdir -p "$RUNTIME"
chmod 700 "$RUNTIME"
if [ -n "${TRICH_HOST_TEST_WAYLAND_SOCKET:-}" ] && [ -S "$TRICH_HOST_TEST_WAYLAND_SOCKET" ]; then
  ln -sf "$TRICH_HOST_TEST_WAYLAND_SOCKET" "$RUNTIME/wayland-test"
  : > "$LOG"
else
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
      --backend=headless-backend.so --socket=wayland-test --use-pixman \
      --idle-time=0 --no-config --width=1024 --height=640 --log="$LOG" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$RUNTIME" weston \
      --backend=headless-backend.so --socket=wayland-test --use-pixman \
      --idle-time=0 --no-config --width=1024 --height=640 --log="$LOG" >/dev/null 2>&1 &
  fi
  WESTON_PID=$!
  i=0
  while [ ! -S "$RUNTIME/wayland-test" ] && [ "$i" -lt 80 ]; do
    kill -0 "$WESTON_PID" 2>/dev/null || { cat "$LOG" >&2 || true; fail "weston exited early"; }
    sleep 0.05
    i=$((i + 1))
  done
  [ -S "$RUNTIME/wayland-test" ] || fail "weston socket missing"
fi

# Main workspace + service.
WORK="$TMP/work"
SRUNTIME="$TMP/sruntime"
SOCK="$SRUNTIME/context.sock"
TOKEN="$SRUNTIME/token"
mkdir -p "$WORK/sub" "$TMP/outside-dir"
printf 'alpha\n' >"$WORK/a.txt"
printf 'old\n' >"$WORK/existing.txt"
printf 'nested\n' >"$WORK/sub/nested.txt"
printf '\211PNG\r\n\032\n\000\000binary' >"$WORK/shot.png"
printf 'OUTSIDE-SECRET\n' >"$TMP/outside.txt"
printf 'old\n' >"$TMP/expect-old"
printf 'alpha\n' >"$TMP/expect-a"
printf 'EDITED-alpha\n' >"$TMP/expect-new"
ln -s "$TMP/outside.txt" "$WORK/escape-file"
ln -s "$TMP/outside-dir" "$WORK/escape-dir"
ln -s escape-dir/new.txt "$WORK/dangle-out"
ln -s loop "$WORK/loop"
start_service "$SRUNTIME" "$WORK" "$TMP/svc.out" "$TMP/svc.err"
SVC_PID=$!
wait_socket "$SOCK" "$SVC_PID" "$TMP/svc.err"
TOKEN_VALUE=$(cat "$TOKEN")
if tr '\0' ' ' <"/proc/$SVC_PID/cmdline" | grep -Fq "$TOKEN_VALUE"; then
  fail "capability token leaked into service argv"
fi

# 1. C-x C-w save-as prompt: default current path/dir, inline editing/cursor,
#    creates a new file from modified content, title/status update + PPM.
cat >"$TMP/new-save-as.txt" <<'EOF'
open-file a.txt 1 1
text EDITED-
key C-x C-w
key C-a
key C-k
text new.txt
key Left
key Delete
text t
key Enter
EOF
run_host new-save-as "$SOCK" "$TOKEN" edit \
  --script "$TMP/new-save-as.txt" \
  --ppm-step-dir "$TMP/new-steps" --ppm "$TMP/new.ppm" \
  --window-state-file "$TMP/state.json" --width 800 --height 300
NEWOUT="$TMP/new-save-as.out"
grep -q "^info host_save_as_action action=open ok=1 .*default=\"a.txt\" default_dir=\"$WORK\"$" "$NEWOUT" || {
  echo "test: save-as open/default log missing" >&2
  grep 'host_save_as_action\|host_prompt active=1' "$NEWOUT" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=save-as .*text="a.txt"' "$NEWOUT" || {
  echo "test: save-as prompt default text missing" >&2
  grep 'host_prompt.*save-as' "$NEWOUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_cursor active=1 kind=save-as cursor=6 len=7 .*event=edit' "$NEWOUT" || {
  echo "test: save-as inline cursor edit log missing" >&2
  grep 'host_prompt_cursor.*save-as' "$NEWOUT" >&2 || true
  exit 1
}
grep -q 'window_request .*op=save-as .*fields="path":"new.txt","overwrite":false,"view":"view-[0-9]*"' "$NEWOUT" || {
  echo "test: save-as request fields missing" >&2
  grep 'window_request.*save-as' "$NEWOUT" >&2 || true
  exit 1
}
grep -q "host_prompt_result kind=save-as action=submit path=\"new.txt\" ok=1 response_ok=1 response_code= overwrite_required=0 active_title=\"$WORK/new.txt\" modified=0 echo=\"Saved as $WORK/new.txt\"" "$NEWOUT" || {
  echo "test: save-as success result log missing" >&2
  grep 'host_prompt_result.*save-as' "$NEWOUT" >&2 || true
  exit 1
}
grep -q "service_layout .*active_title=\"$WORK/new.txt\"" "$NEWOUT" || fail "save-as active title not updated"
cmp -s "$WORK/new.txt" "$TMP/expect-new" || fail "new.txt bytes mismatch"
cmp -s "$WORK/a.txt" "$TMP/expect-a" || fail "old a.txt changed"
[ "$(stat -c %a "$TMP/state.json")" = 600 ] || fail "window state mode != 600"
check_ppm "$TMP/new.ppm" 100
if find "$WORK" -name '.trich-save-*' | grep -q .; then
  fail "temp file left behind after save-as"
fi

# 2. Overwrite prompt cancel (n) leaves existing file and title unchanged.
cat >"$TMP/overwrite-cancel.txt" <<'EOF'
open-file a.txt 1 1
key C-x C-w
key C-a
key C-k
text existing.txt
key Enter
key n
EOF
run_host overwrite-cancel "$SOCK" "$TOKEN" edit --script "$TMP/overwrite-cancel.txt"
OCOUT="$TMP/overwrite-cancel.out"
grep -q 'host_prompt_result kind=save-as action=submit path="existing.txt" ok=1 response_ok=0 response_code=file_exists overwrite_required=1' "$OCOUT" || {
  echo "test: overwrite file_exists result log missing" >&2
  grep 'host_prompt_result.*save-as' "$OCOUT" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=save-as-overwrite .*target=existing.txt' "$OCOUT" || fail "overwrite confirm prompt missing"
grep -q 'host_prompt_result kind=save-as-overwrite action=cancel path="existing.txt" ok=1 result=cancel' "$OCOUT" || fail "overwrite cancel result log missing"
cmp -s "$WORK/existing.txt" "$TMP/expect-old" || fail "canceled overwrite changed existing.txt"
if grep -q 'window_request .*op=save-as .*"overwrite":true' "$OCOUT"; then
  fail "canceled overwrite sent overwrite request"
fi
grep -q 'service_layout .*active_title="a.txt"' "$OCOUT" || fail "canceled overwrite changed title"

# 3. Overwrite confirm (y) replaces atomically and updates title/status.
cat >"$TMP/overwrite-confirm.txt" <<'EOF'
open-file a.txt 1 1
key C-x C-w
key C-a
key C-k
text existing.txt
key Enter
key y
EOF
run_host overwrite-confirm "$SOCK" "$TOKEN" edit --script "$TMP/overwrite-confirm.txt" \
  --ppm "$TMP/overwrite.ppm" --width 800 --height 300
OCOUT2="$TMP/overwrite-confirm.out"
grep -q 'window_request .*op=save-as .*"path":"existing.txt","overwrite":true' "$OCOUT2" || {
  echo "test: overwrite confirm request missing" >&2
  grep 'window_request.*save-as' "$OCOUT2" >&2 || true
  exit 1
}
grep -q "host_prompt_result kind=save-as-overwrite action=submit path=\"existing.txt\" ok=1 response_ok=1 response_code= overwrite_required=0 active_title=\"$WORK/existing.txt\" modified=0 echo=\"Saved as $WORK/existing.txt\"" "$OCOUT2" || {
  echo "test: overwrite success result missing" >&2
  grep 'host_prompt_result.*save-as' "$OCOUT2" >&2 || true
  exit 1
}
cmp -s "$WORK/existing.txt" "$TMP/expect-a" || fail "overwrite-confirm bytes mismatch"
check_ppm "$TMP/overwrite.ppm" 100

# 4. A-x execute command "save as" opens the same save-as prompt.
cat >"$TMP/ax-save-as.txt" <<'EOF'
open-file a.txt 1 1
key A-x
text save as
key Enter
key C-a
key C-k
text via-ax.txt
key Enter
EOF
run_host ax-save-as "$SOCK" "$TOKEN" edit --script "$TMP/ax-save-as.txt"
AXOUT="$TMP/ax-save-as.out"
grep -q 'host_command kind=execute command="save as" .* ok=1 result=ok' "$AXOUT" || {
  echo "test: A-x save as command missing" >&2
  grep 'host_command.*save as' "$AXOUT" >&2 || true
  exit 1
}
grep -q "host_prompt_result kind=save-as action=submit path=\"via-ax.txt\" ok=1 response_ok=1 .*active_title=\"$WORK/via-ax.txt\"" "$AXOUT" || fail "A-x save as result missing"
cmp -s "$WORK/via-ax.txt" "$TMP/expect-a" || fail "via-ax.txt bytes mismatch"

# 5. Script hook + outside save-as attempts + invalid/binary/symlink safety.
cat >"$TMP/invalid.txt" <<EOF
open-file a.txt 1 1
save-as $TMP/outside.txt
save-as $WORK/escape-file
save-as $WORK/escape-dir/new.txt
save-as $TMP/outside-created.txt
save-as $WORK/dangle-out
save-as $WORK/loop
save-as $WORK/shot.png overwrite
save-as $WORK/sub
save-as $WORK/missingdir/x.txt
save-as $WORK/.
EOF
run_host invalid-paths "$SOCK" "$TOKEN" edit --script "$TMP/invalid.txt"
IOUT="$TMP/invalid-paths.out"
grep -q 'service_response .*ok=0 .*code=invalid_request' "$IOUT" || fail "invalid path not rejected as invalid_request"
grep -q 'service_response .*ok=0 .*code=binary_file' "$IOUT" || fail "binary save-as not rejected"
grep -q 'service_response .*ok=0 .*code=event_failed' "$IOUT" || fail "directory/missing-parent/loop save-as not rejected"
grep -q 'service_response .*ok=0 .*code=file_exists' "$IOUT" || fail "existing outside/symlink target not file_exists"
[ "$(grep -c 'service_response .*code=file_exists' "$IOUT")" -ge 3 ] || fail "expected >=3 file_exists rejections"
cmp -s "$TMP/outside-dir/new.txt" "$TMP/expect-a" || fail "outside symlink save-as did not write target"
cmp -s "$TMP/outside-created.txt" "$TMP/expect-a" || fail "traversal save-as did not write target"
printf 'OUTSIDE-SECRET\n' >"$TMP/expect-outside"
cmp -s "$TMP/outside.txt" "$TMP/expect-outside" || fail "outside secret changed"
printf '\211PNG\r\n\032\n\000\000binary' >"$TMP/expect-png"
cmp -s "$WORK/shot.png" "$TMP/expect-png" || fail "binary file modified"
grep -q "service_layout .*active_title=\"$TMP/outside-created.txt\"" "$IOUT" || fail "failed save-as changed active title"
if find "$WORK" "$TMP" -name '.trich-save-*' | grep -q .; then
  fail "temp file left after save-as attempts"
fi

# 6. Dir focus safety for keys/commands/script op.
cat >"$TMP/dir-safety.txt" <<SCRIPT
open-dir $WORK
key C-x C-w
key C-c
key A-r
command run save as
command run revert buffer
save-as dir-out.txt
SCRIPT
run_host dir-safety "$SOCK" "$TOKEN" edit --script "$TMP/dir-safety.txt"
DOUT="$TMP/dir-safety.out"
grep -q 'host_save_as_action action=open source=key ok=0 reason=not_editable' "$DOUT" || fail "Dir C-x C-w not refused"
grep -q 'host_revert_action action=open source=key ok=0 reason=not_editable' "$DOUT" || fail "Dir C-c A-r not refused"
grep -q 'host_command kind=execute command="save as" .*ok=0 result=context_mismatch' "$DOUT" || fail "Dir save as command not context mismatch"
grep -q 'host_command kind=execute command="revert buffer" .*ok=0 result=context_mismatch' "$DOUT" || fail "Dir revert buffer command not context mismatch"
grep -q 'service_response .*ok=0 .*code=read_only_view' "$DOUT" || fail "Dir save-as op not rejected read_only_view"
[ ! -e "$WORK/dir-out.txt" ] || fail "Dir save-as wrote a file"

# 7. Revert buffer: prepare modified buffer via service, change disk externally,
#    cancel dirty confirmation, confirm reload (point preserved, undo reset,
#    no write), then clean A-x revert and missing-file error.
printf 'disc\n' >"$WORK/r.txt"
cat >"$TMP/revert-prepare.txt" <<'EOF'
open-file r.txt 1 1
point 2
text LOCAL-
EOF
run_host revert-prepare "$SOCK" "$TOKEN" edit --script "$TMP/revert-prepare.txt" \
  --ppm "$TMP/revert-before.ppm" --width 800 --height 300
grep -q 'service_layout .*active_title="r.txt"' "$TMP/revert-prepare.out" || fail "revert prepare title missing"
grep -q 'service_view .*modified=1 .*point=8' "$TMP/revert-prepare.out" || {
  echo "test: revert prepare modified/point missing" >&2
  grep 'service_view' "$TMP/revert-prepare.out" >&2 || true
  exit 1
}
printf 'disc\n' >"$TMP/expect-disc"
cmp -s "$WORK/r.txt" "$TMP/expect-disc" || fail "revert prepare wrote disk"
printf 'disk-one\ndisk-two\n' >"$WORK/r.txt"

cat >"$TMP/revert-cancel.txt" <<'EOF'
key C-c
key A-r
key Escape
EOF
run_host revert-cancel "$SOCK" "$TOKEN" edit --script "$TMP/revert-cancel.txt"
RCOUT="$TMP/revert-cancel.out"
grep -q '^info host_prompt active=1 kind=revert-buffer .*target=r.txt' "$RCOUT" || fail "revert dirty confirm prompt missing"
grep -q 'host_revert_action action=confirm .*path="r.txt"' "$RCOUT" || fail "revert confirm action log missing"
grep -q 'host_prompt_result kind=revert-buffer action=cancel path="r.txt" ok=1 result=cancel' "$RCOUT" || fail "revert cancel result missing"
if grep -q 'window_request .*op=revert-buffer' "$RCOUT"; then
  fail "canceled revert sent request"
fi
grep -q 'service_view .*modified=1 .*point=8' "$RCOUT" || fail "canceled revert changed buffer"

cat >"$TMP/revert-confirm.txt" <<'EOF'
key C-c A-r
key y
EOF
run_host revert-confirm "$SOCK" "$TOKEN" edit --script "$TMP/revert-confirm.txt" \
  --ppm-step-dir "$TMP/revert-steps" --ppm "$TMP/revert-after.ppm" \
  --width 800 --height 300
RCOUT2="$TMP/revert-confirm.out"
grep -q 'window_request .*op=revert-buffer .*fields="view":"view-[0-9]*"' "$RCOUT2" || fail "revert request missing view"
grep -q 'host_prompt_result kind=revert-buffer action=submit ok=1 response_ok=1 response_code= old_modified=1 active_title="r.txt" modified=0 point=8 echo="Reverted"' "$RCOUT2" || {
  echo "test: revert confirm result missing" >&2
  grep 'host_prompt_result.*revert-buffer' "$RCOUT2" >&2 || true
  exit 1
}
printf 'disk-one\ndisk-two\n' >"$TMP/expect-disk"
cmp -s "$WORK/r.txt" "$TMP/expect-disk" || fail "revert wrote disk"
grep -q 'service_view .*modified=0 .*point=8' "$RCOUT2" || fail "revert view not clean/point-preserved"
grep -q 'info service_text="disk-one\\ndisk-two\\n"' "$RCOUT2" || {
  echo "test: revert service text not reloaded" >&2
  grep 'service_text' "$RCOUT2" | tail -2 >&2 || true
  exit 1
}
check_ppm "$TMP/revert-before.ppm" 100
check_ppm "$TMP/revert-after.ppm" 100
if cmp -s "$TMP/revert-before.ppm" "$TMP/revert-after.ppm"; then
  fail "revert PPM did not change"
fi

printf 'clean-one\n' >"$WORK/r.txt"
cat >"$TMP/ax-revert-clean.txt" <<'EOF'
key A-x
text revert buffer
key Enter
EOF
run_host ax-revert-clean "$SOCK" "$TOKEN" edit --script "$TMP/ax-revert-clean.txt"
AROUT="$TMP/ax-revert-clean.out"
grep -q 'host_command kind=execute command="revert buffer" .*ok=1 result=ok response_ok=1' "$AROUT" || {
  echo "test: A-x revert buffer command missing" >&2
  grep 'host_command.*revert' "$AROUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_result kind=revert-buffer action=direct ok=1 response_ok=1 response_code= old_modified=0 active_title="r.txt" modified=0 point=8 echo="Reverted"' "$AROUT" || {
  echo "test: clean direct revert result missing" >&2
  grep 'host_prompt_result.*revert-buffer' "$AROUT" >&2 || true
  exit 1
}
if grep -q '^info host_prompt active=1 kind=revert-buffer' "$AROUT"; then
  fail "clean revert opened dirty confirmation"
fi
printf 'clean-one\n' >"$TMP/expect-clean"
cmp -s "$WORK/r.txt" "$TMP/expect-clean" || fail "clean revert changed disk"
grep -q 'info service_text="clean-one\\n"' "$AROUT" || fail "clean revert did not reload content"

# Script hook sanity: direct revert-buffer on a clean buffer.
printf 'clean-two\n' >"$WORK/r.txt"
cat >"$TMP/script-revert.txt" <<'EOF'
revert-buffer
EOF
run_host script-revert "$SOCK" "$TOKEN" edit --script "$TMP/script-revert.txt"
grep -q 'info service_text="clean-two\\n"' "$TMP/script-revert.out" || fail "script revert-buffer hook failed"

# Missing file: structured error, no disk write/recreate, buffer unchanged.
rm "$WORK/r.txt"
cat >"$TMP/revert-missing.txt" <<'EOF'
key C-c
key A-r
EOF
run_host revert-missing "$SOCK" "$TOKEN" edit --script "$TMP/revert-missing.txt"
RMOUT="$TMP/revert-missing.out"
grep -q 'service_response .*ok=0 .*code=file_not_found' "$RMOUT" || {
  echo "test: missing revert error missing" >&2
  grep 'service_response.*file_not_found\|host_prompt_result.*revert' "$RMOUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_result kind=revert-buffer action=direct .*response_ok=0 response_code=file_not_found .*modified=0' "$RMOUT" || fail "missing revert result log missing"
[ ! -e "$WORK/r.txt" ] || fail "missing revert recreated file"
grep -q 'info service_text="clean-two\\n"' "$RMOUT" || fail "missing revert changed buffer text"

# 8. Read-only connection: host prompt/request reaches service and is denied;
#    no file write or buffer mutation.
cat >"$TMP/focus-a.txt" <<'EOF'
open-file a.txt 1 1
EOF
run_host focus-a "$SOCK" "$TOKEN" edit --script "$TMP/focus-a.txt"
cat >"$TMP/ro-safety.txt" <<'EOF'
key C-x C-w
key C-a
key C-k
text ro-out.txt
key Enter
key C-c A-r
EOF
run_host ro-safety "$SOCK" "$TOKEN" read-only --script "$TMP/ro-safety.txt"
ROOUT="$TMP/ro-safety.out"
[ "$(grep -c 'service_response .*ok=0 .*code=capability_denied' "$ROOUT")" -ge 2 ] || {
  echo "test: read-only save-as/revert not capability_denied" >&2
  grep 'service_response' "$ROOUT" >&2 || true
  exit 1
}
[ ! -e "$WORK/ro-out.txt" ] || fail "read-only save-as wrote file"
cmp -s "$WORK/a.txt" "$TMP/expect-a" || fail "read-only revert touched a.txt"

# 9. Code (external-stream) focus safety with fixture service.
CWORK="$TMP/code-work"
CRUNTIME="$TMP/code-runtime"
CSOCK="$CRUNTIME/context.sock"
CTOKEN="$CRUNTIME/token"
mkdir -p "$CWORK"
start_service "$CRUNTIME" "$CWORK" "$TMP/code-svc.out" "$TMP/code-svc.err" \
  --opencode-fixture "$FIXTURE"
SVC2_PID=$!
wait_socket "$CSOCK" "$SVC2_PID" "$TMP/code-svc.err"
cat >"$TMP/code-safety.txt" <<'EOF'
focus ses_main
key C-x C-w
key C-c A-r
command run save as
command run revert buffer
save-as code-out.txt
EOF
run_host code-safety "$CSOCK" "$CTOKEN" edit --script "$TMP/code-safety.txt"
COUT="$TMP/code-safety.out"
grep -q 'host_save_as_action action=open source=key ok=0 reason=not_editable' "$COUT" || fail "Code C-x C-w not refused"
grep -q 'host_revert_action action=open source=key ok=0 reason=not_editable' "$COUT" || fail "Code C-c A-r not refused"
grep -q 'host_command kind=execute command="save as" .*ok=0 result=context_mismatch' "$COUT" || fail "Code save as command not context mismatch"
grep -q 'host_command kind=execute command="revert buffer" .*ok=0 result=context_mismatch' "$COUT" || fail "Code revert command not context mismatch"
grep -q 'service_response .*ok=0 .*code=read_only_view' "$COUT" || fail "Code save-as op not rejected read_only_view"
[ ! -e "$CWORK/code-out.txt" ] || fail "Code save-as wrote file"
stop_service "$SVC2_PID" "$CRUNTIME"
SVC2_PID=""

# 10. Legacy and windowed view compatibility: save-as new path, external disk
#     change, dirty revert confirm; PPM updates and clean logs in both modes.
for mode in legacy windowed; do
  WWORK="$TMP/w-work-$mode"
  WRUNTIME="$TMP/w-runtime-$mode"
  WSOCK="$WRUNTIME/context.sock"
  WTOKEN="$WRUNTIME/token"
  mkdir -p "$WWORK"
  printf 'oldtext\n' >"$WWORK/w.txt"
  start_service "$WRUNTIME" "$WWORK" "$TMP/$mode-svc.out" "$TMP/$mode-svc.err"
  SVC2_PID=$!
  wait_socket "$WSOCK" "$SVC2_PID" "$TMP/$mode-svc.err"
  if [ "$mode" = windowed ]; then modeflag="--windowed-view"; else modeflag=""; fi
  cat >"$TMP/$mode-save.txt" <<'EOF'
open-file w.txt 1 1
text INS-
key C-x C-w
key C-a
key C-k
text w2.txt
key Enter
text LOCAL-
EOF
  # shellcheck disable=SC2086
  run_host "$mode-save" "$WSOCK" "$WTOKEN" edit $modeflag \
    --script "$TMP/$mode-save.txt" --ppm "$TMP/$mode-save.ppm" \
    --width 800 --height 300
  WSAVE="$TMP/$mode-save.out"
  grep -q "host_prompt_result kind=save-as action=submit path=\"w2.txt\" ok=1 response_ok=1 .*active_title=\"$WWORK/w2.txt\" modified=0 echo=\"Saved as $WWORK/w2.txt\"" "$WSAVE" || {
    echo "test: $mode save-as result missing" >&2
    grep 'host_prompt_result.*save-as' "$WSAVE" >&2 || true
    exit 1
  }
  if [ "$mode" = windowed ]; then
    grep -q '^info service_window mode=windowed schema=2 view_only=1$' "$WSAVE" || fail "windowed mode not negotiated"
  else
    if grep -q '^info service_window mode=windowed' "$WSAVE"; then
      fail "legacy mode unexpectedly windowed"
    fi
  fi
  printf 'INS-oldtext\n' >"$TMP/$mode-expect-w2"
  cmp -s "$WWORK/w2.txt" "$TMP/$mode-expect-w2" || fail "$mode save-as w2.txt mismatch"
  printf 'ondisk-a\nondisk-b\n' >"$WWORK/w2.txt"
  cat >"$TMP/$mode-revert.txt" <<'EOF'
key C-c
key A-r
key y
EOF
  # shellcheck disable=SC2086
  run_host "$mode-revert" "$WSOCK" "$WTOKEN" edit $modeflag \
    --script "$TMP/$mode-revert.txt" --ppm "$TMP/$mode-revert.ppm" \
    --width 800 --height 300
  WREV="$TMP/$mode-revert.out"
  grep -q "host_prompt_result kind=revert-buffer action=submit ok=1 response_ok=1 response_code= old_modified=1 active_title=\"$WWORK/w2.txt\" modified=0 .*echo=\"Reverted\"" "$WREV" || {
    echo "test: $mode revert result missing" >&2
    grep 'host_prompt_result.*revert-buffer' "$WREV" >&2 || true
    exit 1
  }
  if [ "$mode" = windowed ]; then
    grep -q '^info service_window mode=windowed schema=2 view_only=1$' "$WREV" || fail "windowed revert mode not negotiated"
  fi
  if [ "$mode" = legacy ]; then
    grep -q 'info service_text="ondisk-a\\nondisk-b\\n"' "$WREV" || fail "legacy revert text not reloaded"
  else
    grep -q 'service_window pane=.*active=1 view=view-.*has_window=1' "$WREV" || fail "windowed revert window payload missing"
  fi
  if grep -q 'response_ok=0' "$WREV"; then
    echo "test: $mode revert had rejected step" >&2
    grep 'response_ok=0' "$WREV" >&2 || true
    exit 1
  fi
  printf 'ondisk-a\nondisk-b\n' >"$TMP/$mode-expect-disk"
  cmp -s "$WWORK/w2.txt" "$TMP/$mode-expect-disk" || fail "$mode revert wrote disk"
  check_ppm "$TMP/$mode-save.ppm" 100
  check_ppm "$TMP/$mode-revert.ppm" 100
  if cmp -s "$TMP/$mode-save.ppm" "$TMP/$mode-revert.ppm"; then
    fail "$mode PPM unchanged across revert"
  fi
  stop_service "$SVC2_PID" "$WRUNTIME"
  SVC2_PID=""
done

# Token non-leak across host/service outputs, PPMs and metadata (never argv).
stop_service "$SVC_PID" "$SRUNTIME"
SVC_PID=""
if find "$TMP" -type f ! -name token -print0 | xargs -0 -r grep -aF -q "$TOKEN_VALUE"; then
  fail "capability token leaked into outputs/metadata/workspace"
fi

echo "test: PASS save-as/revert-buffer prompts, overwrite/cancel, outside attempts, safety, revert reload, legacy/windowed, PPM, token non-leak"
