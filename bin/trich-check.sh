#!/usr/bin/env bash
# M7-T8 deterministic headless-Weston check for trich: one-command startup,
# second attach reuse, status/argv/log discoverability, display/service option
# forwarding, restart, stop cleanup, stale recovery, non-owned refusal,
# stale/missing service binary preflight, live reuse with stale local binary,
# host build failure clarity, token non-leak, missing-display errors, and
# M7-T24 host option forwarding (--theme, --no-syntax, --windowed-view).
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -- "$HERE/.." && pwd)
ROOT=$REPO_ROOT
REAL_LAUNCHER="$HERE/trich"
LAUNCHER="$HERE/trich-test-shim.sh"
WRAPPER="$REPO_ROOT/logic-go/trich-service"
FIXTURE="$REPO_ROOT/logic-go/fixtures/opencode-session.events.jsonl"

cd "$ROOT"

# Ensure the Go wrapper has a fresh prebuilt binary, then make Go unavailable to
# the launcher invocations below: the wrapper must not need Go unless stale.
"$WRAPPER" --version >/dev/null
"$LAUNCHER" --version >/dev/null
export GO=/nonexistent/go

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-test.$$"
export XDG_CONFIG_HOME="$TMP/config"
unset TRICH_NATIVE_PROFILE_DIR || true
WL_RUNTIME="$TMP/wayland"
WESTON_LOG="$TMP/weston.log"
WESTON_PID=""
SLEEP_PID=""
FOLLOW_PID=""
WEDGED_PID=""
SESSIONS=()
EXTRA_PIDS=()

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

copy_logic_go_sources() {
  dest=$1
  (
    cd "$REPO_ROOT/logic-go" || exit 1
    find . -type f -name '*.go' | LC_ALL=C sort
  ) | while IFS= read -r rel; do
    mkdir -p "$dest/$(dirname "$rel")"
    cp "$REPO_ROOT/logic-go/$rel" "$dest/$rel"
  done
}


copy_launcher() {
  dest=$1
  mkdir -p "$(dirname "$dest")" "$(dirname "$dest")/../logic-go/.build"
  cp "$REAL_LAUNCHER" "$dest.real"
  chmod +x "$dest.real"
  cp "$LAUNCHER" "$dest"
  chmod +x "$dest"
  cp "$REPO_ROOT/logic-go/.build/trich" "$(dirname "$dest")/../logic-go/.build/trich"
  chmod +x "$(dirname "$dest")/../logic-go/.build/trich"
  touch -d '2030-01-01 00:00:00 UTC' "$(dirname "$dest")/../logic-go/.build/trich"
}


install_sandbox_service() {
  base=$1
  logic="$base/logic-go"
  mkdir -p "$logic/.build"
  cp "$WRAPPER" "$logic/trich-service"
  chmod +x "$logic/trich-service"
  cp "$REPO_ROOT/logic-go/go.mod" "$logic/go.mod"
  cp "$REPO_ROOT/logic-go/Makefile" "$logic/Makefile"
  copy_logic_go_sources "$logic"
  cp "$REPO_ROOT/logic-go/.build/trich-service" "$logic/.build/trich-service"
  chmod +x "$logic/.build/trich-service"
  find "$logic" -type f -exec touch -d '2020-01-01 00:00:00 UTC' {} +
  touch -d '2025-01-01 00:00:00 UTC' "$logic/.build/trich-service" "$logic/trich-service"
  touch -d '2030-01-01 00:00:00 UTC' "$logic/.build/trich"
}

snapshot_tree() {
  local root=$1
  if [ ! -e "$root" ] && [ ! -L "$root" ]; then
    echo MISSING
    return 0
  fi
  (
    cd "$root"
    find . -printf '%y|%P|%m|%s|%T@|%l\n' | sort
    find . -type f -exec sha256sum {} + | sort
  )
}

wait_process_dead() {
  pid=$1
  i=0
  while [ "$i" -lt 100 ]; do
    if ! kill -0 "$pid" 2>/dev/null; then
      return 0
    fi
    state=$(awk '{print $3}' "/proc/$pid/stat" 2>/dev/null || true)
    if [ "$state" = "Z" ]; then
      return 0
    fi
    sleep 0.05
    i=$((i + 1))
  done
  return 1
}

wait_for_grep() {
  wait_file=$1
  wait_pat=$2
  wait_label=$3
  i=0
  while ! grep -q -- "$wait_pat" "$wait_file" 2>/dev/null; do
    if [ "$i" -ge 60 ]; then
      cat "$wait_file" >&2 || true
      fail "$wait_label"
    fi
    sleep 0.1
    i=$((i + 1))
  done
}

check_ppm_dims() {
  ppm=$1
  want_w=$2
  want_h=$3
  node -e '
const fs = require("fs")
const b = fs.readFileSync(process.argv[1])
const m = /^P6\s+(\d+)\s+(\d+)\s+255\s/.exec(b.subarray(0, 64).toString("ascii"))
if (!m || m[1] !== process.argv[2] || m[2] !== process.argv[3])
  process.exit(1)
' "$ppm" "$want_w" "$want_h"
}

check_ppm_has_rgb() {
  ppm=$1
  want_r=$2
  want_g=$3
  want_b=$4
  min_count=$5
  node -e '
const fs = require("fs")
const b = fs.readFileSync(process.argv[1])
const head = b.subarray(0, 64).toString("ascii")
const m = /^P6\s+(\d+)\s+(\d+)\s+255\s/.exec(head)
if (!m) process.exit(1)
const off = m[0].length
const r = Number(process.argv[2])
const g = Number(process.argv[3])
const bl = Number(process.argv[4])
let count = 0
for (let i = off; i + 2 < b.length; i += 3) {
  if (b[i] === r && b[i + 1] === g && b[i + 2] === bl) count++
}
if (count < Number(process.argv[5])) {
  console.error("color " + r + "," + g + "," + bl + " count=" + count)
  process.exit(1)
}
' "$ppm" "$want_r" "$want_g" "$want_b" "$min_count"
}

cleanup() {
  for r in ${SESSIONS[@]+"${SESSIONS[@]}"}; do
    env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" stop --no-restore-save --runtime "$r" >/dev/null 2>&1 || true
  done
  if [ -n "${SLEEP_PID:-}" ]; then
    kill "$SLEEP_PID" 2>/dev/null || true
    wait "$SLEEP_PID" 2>/dev/null || true
    SLEEP_PID=""
  fi
  if [ -n "${FOLLOW_PID:-}" ]; then
    kill -TERM "$FOLLOW_PID" 2>/dev/null || true
    kill -KILL "$FOLLOW_PID" 2>/dev/null || true
    wait "$FOLLOW_PID" 2>/dev/null || true
    FOLLOW_PID=""
  fi
  if [ -n "${WEDGED_PID:-}" ]; then
    kill -TERM "$WEDGED_PID" 2>/dev/null || true
    kill -KILL "$WEDGED_PID" 2>/dev/null || true
    wait "$WEDGED_PID" 2>/dev/null || true
    WEDGED_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 30 ]; do
      sleep 0.1
      i=$((i + 1))
    done
    if kill -0 "$WESTON_PID" 2>/dev/null; then
      kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    fi
    kill -KILL -"$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  for p in ${EXTRA_PIDS[@]+"${EXTRA_PIDS[@]}"}; do
    kill -KILL "$p" 2>/dev/null || true
    wait "$p" 2>/dev/null || true
  done
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

mkdir -p "$WL_RUNTIME" "$TMP" "$XDG_CONFIG_HOME"
chmod 700 "$WL_RUNTIME"

if ! command -v weston >/dev/null 2>&1; then
  fail "weston not installed"
fi
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-test \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$WESTON_LOG" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$WL_RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-test \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$WESTON_LOG" >/dev/null 2>&1 &
fi
WESTON_PID=$!

i=0
while [ ! -S "$WL_RUNTIME/wayland-test" ] && [ "$i" -lt 50 ]; do
  if ! kill -0 "$WESTON_PID" 2>/dev/null; then
    cat "$WESTON_LOG" >&2 || true
    fail "weston exited before creating socket"
  fi
  sleep 0.1
  i=$((i + 1))
done
if [ ! -S "$WL_RUNTIME/wayland-test" ]; then
  cat "$WESTON_LOG" >&2 || true
  fail "weston socket did not appear"
fi

export XDG_RUNTIME_DIR="$WL_RUNTIME"
export WAYLAND_DISPLAY=wayland-test

# 1. --help
"$LAUNCHER" --help >"$TMP/help.out" 2>"$TMP/help.err" || fail "--help exited nonzero"
grep -q '^usage: trich ' "$TMP/help.out" || fail "--help missing usage"
for opt in --runtime --profile --profile-dir --no-restore-save \
           --status --stop --restart \
           --opencode-fixture --opencode-supervisor --opencode-runtime-kind \
           --opencode-image --opencode-mounts-extra \
           --opencode-container-timeout-ms --opencode-mounts-fixture \
           --opencode-url --opencode-token-env --restore-file --context-id \
           --file-watch-interval --open \
           --exit-after-ready --script --width --height --maximized --fullscreen --size \
           --theme --no-syntax --windowed-view --legacy-view \
           --json --lines --follow -f logs doctor; do
  grep -q -- "$opt" "$TMP/help.out" || fail "--help missing $opt"
done
grep -q 'A-x light mode' "$TMP/help.out" || fail "--help missing A-x light mode note"
grep -q 'A-x dark mode' "$TMP/help.out" || fail "--help missing A-x dark mode note"
for bad in -1 1.5 nope; do
  set +e
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
    --runtime "$TMP/bad-fw-$bad" --file-watch-interval "$bad" --no-build \
    --exit-after-ready >"$TMP/bad-fw-$bad.out" 2>"$TMP/bad-fw-$bad.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || fail "--file-watch-interval $bad exit $rc != 2"
  grep -q 'invalid value for --file-watch-interval' "$TMP/bad-fw-$bad.err" \
    || fail "--file-watch-interval $bad error message missing"
  [ ! -e "$TMP/bad-fw-$bad" ] || fail "--file-watch-interval $bad created runtime"
done
pass "--help + --file-watch-interval validation"

# 2. Missing display errors are clear and side-effect free.
SESS_ERR="$TMP/sess-err"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" \
  --runtime "$SESS_ERR" --no-build --exit-after-ready \
  >"$TMP/nodisplay.out" 2>"$TMP/nodisplay.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing WAYLAND_DISPLAY exit $rc != 2"
grep -q 'WAYLAND_DISPLAY' "$TMP/nodisplay.err" || fail "missing WAYLAND_DISPLAY message"
[ ! -e "$SESS_ERR" ] || fail "missing WAYLAND_DISPLAY created runtime dir"

set +e
env -u XDG_RUNTIME_DIR WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_ERR" --no-build --exit-after-ready \
  >"$TMP/noxdg.out" 2>"$TMP/noxdg.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing XDG_RUNTIME_DIR exit $rc != 2"
grep -q 'XDG_RUNTIME_DIR' "$TMP/noxdg.err" || fail "missing XDG_RUNTIME_DIR message"
[ ! -e "$SESS_ERR" ] || fail "missing XDG_RUNTIME_DIR created runtime dir"

set +e
XDG_RUNTIME_DIR="$TMP/no-such-runtime" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_ERR" --no-build --exit-after-ready \
  >"$TMP/nosock.out" 2>"$TMP/nosock.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing Wayland socket exit $rc != 2"
grep -q 'Wayland socket not found' "$TMP/nosock.err" || fail "missing Wayland socket message"
pass "missing WAYLAND_DISPLAY / XDG_RUNTIME_DIR / socket errors"

# 3. One-command startup, service options, host display options/script, state.
SESS1="$TMP/sess1"
SESSIONS+=("$SESS1")
WORK1="$TMP/work1"
RESTORE1="$TMP/custom-restore.json"
mkdir -p "$WORK1"
printf 'alpha\n' >"$WORK1/a.txt"
cat >"$TMP/script1.txt" <<'EOF'
open-file a.txt 1 1
text ONE
save
EOF
cat >"$TMP/script2.txt" <<'EOF'
open-file a.txt 1 1
text TWO
save
EOF

XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS1" --work "$WORK1" \
  --opencode-fixture "$FIXTURE" --context-id ctx-m7t8 --restore-file "$RESTORE1" \
  --exit-after-ready --script "$TMP/script1.txt" --ppm "$TMP/frame1.ppm" \
  --width 640 --height 240 --size 14 \
  >"$TMP/run1.out" 2>"$TMP/run1.err" || {
  cat "$TMP/run1.out" "$TMP/run1.err" >&2 || true
  fail "first launch failed"
}
grep -q '^trich: started service pid=' "$TMP/run1.err" || fail "start notice missing"
grep -q '^stage ready ' "$TMP/run1.err" || fail "host ready stage missing"
grep -q '^info service_dev_external .*session=ses_main' "$TMP/run1.out" || fail "fixture Code session not rendered"
grep -q '^info script_step .*command=save .*response_ok=1' "$TMP/run1.out" || fail "script save step not executed"
grep -q '^info surface=640x240 ' "$TMP/run1.out" || fail "width/height not forwarded"
grep -q '^info text=.*size_px=14 ' "$TMP/run1.out" || fail "--size not forwarded"
check_ppm_dims "$TMP/frame1.ppm" 640 240 || fail "PPM dimensions not 640x240"
[ "$(cat "$WORK1/a.txt")" = "ONEalpha" ] || fail "script edit/save did not write work/a.txt"

[ -d "$SESS1" ] || fail "runtime dir missing"
[ "$(stat -c %a "$SESS1")" = 700 ] || fail "runtime dir mode not 700"
for f in context.sock token service.pid service.log service.argv; do
  [ -e "$SESS1/$f" ] || fail "missing runtime file $f"
done
[ -S "$SESS1/context.sock" ] || fail "context.sock is not a socket"
[ "$(stat -c %a "$SESS1/context.sock")" = 600 ] || fail "socket mode not 600"
[ "$(stat -c %a "$SESS1/token")" = 600 ] || fail "token mode not 600"
[ "$(stat -c %a "$SESS1/service.pid")" = 600 ] || fail "service.pid mode not 600"
[ "$(stat -c %a "$SESS1/service.log")" = 600 ] || fail "service.log mode not 600"
[ "$(stat -c %a "$SESS1/service.argv")" = 600 ] || fail "service.argv mode not 600"
PID1=$(cat "$SESS1/service.pid")
kill -0 "$PID1" 2>/dev/null || fail "service pid $PID1 not alive"
tr '\0' ' ' <"/proc/$PID1/cmdline" | grep -q 'trich-service --service socket' || fail "service cmdline not trich-service socket"
grep -Fq -- '"--role","command"' "$SESS1/service.argv" || fail "service role=command not recorded"
grep -Fq -- "$FIXTURE" "$SESS1/service.argv" || fail "opencode fixture not recorded"
grep -Fq -- "$RESTORE1" "$SESS1/service.argv" || fail "custom restore file not recorded"
[ "$(readlink "/proc/$PID1/cwd")" = "$WORK1" ] || fail "launch cwd not recorded"
grep -Fq -- '"ctx-m7t8"' "$SESS1/service.argv" || fail "context id not recorded"
pass "one-command startup, files/modes, service/host option forwarding"

# 4. Second invocation reuses the live service and attaches a new host.
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS1" --work "$WORK1" --no-build \
  --exit-after-ready --script "$TMP/script2.txt" --width 500 --height 200 \
  >"$TMP/run2.out" 2>"$TMP/run2.err" || {
  cat "$TMP/run2.out" "$TMP/run2.err" >&2 || true
  fail "second attach failed"
}
grep -q "^trich: reusing service pid=$PID1 " "$TMP/run2.err" || fail "reuse notice missing"
[ "$(cat "$SESS1/service.pid")" = "$PID1" ] || fail "second attach replaced service pid"
kill -0 "$PID1" 2>/dev/null || fail "service pid died after first host exit"
grep -q '^stage ready ' "$TMP/run2.err" || fail "second host ready stage missing"
grep -q '^info service_dev_external .*session=ses_main' "$TMP/run2.out" || fail "second host did not see fixture context"
grep -q '^info script_step .*command=save .*response_ok=1' "$TMP/run2.out" || fail "second script did not save"
grep -q '^info surface=500x200 ' "$TMP/run2.out" || fail "second host width/height not forwarded"
[ "$(cat "$WORK1/a.txt")" = "TWOONEalpha" ] || fail "second attach did not edit shared context/work"
pass "second attach reuses live service (same pid, shared context)"

# 5. status (without display) and token non-leak.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status --runtime "$SESS1" \
  >"$TMP/status.out" 2>"$TMP/status.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "status exit $rc != 0"
grep -q "^running pid=$PID1 runtime=$SESS1 socket=$SESS1/context.sock token-file=$SESS1/token log=$SESS1/service.log work=- restore=$RESTORE1 context=ctx-m7t8$" \
  "$TMP/status.out" || {
  cat "$TMP/status.out" >&2 || true
  fail "status fields/pid mismatch"
}
grep -q 'argv:.*--opencode-fixture' "$TMP/status.out" || fail "status argv not discoverable"
TOKEN1=$(cat "$SESS1/token")
[ -n "$TOKEN1" ] || fail "token file empty"
for f in "$TMP/run1.out" "$TMP/run1.err" "$TMP/run2.out" "$TMP/run2.err" \
         "$TMP/status.out" "$TMP/status.err" "$SESS1/service.log" "$SESS1/service.argv"; do
  if grep -Fq -- "$TOKEN1" "$f" 2>/dev/null; then
    fail "capability token leaked into $f"
  fi
done
pass "status (headless) + argv/log discovery + token non-leak"

# 5b. URL secret validation/redaction: valid localhost URL works, invalid
#     userinfo/query/fragment values exit 2 without echoing the secret or
#     creating runtime state, and old service.argv URLs are redacted in
#     status human/JSON and option-mismatch errors.
SESS_URL="$TMP/sess-url"
SESSIONS+=("$SESS_URL")
WORK_URL="$TMP/work-url"
mkdir -p "$WORK_URL"
printf 'url-work\n' >"$WORK_URL/u.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  TRICH_NATIVE_URL_TEST_AUTH='opencode:url-test-internal-secret' \
  timeout 30 "$LAUNCHER" \
  --runtime "$SESS_URL" --work "$WORK_URL" \
  --opencode-url http://127.0.0.1:9 \
  --opencode-token-env TRICH_NATIVE_URL_TEST_AUTH \
  --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/url-start.out" 2>"$TMP/url-start.err" || {
  cat "$TMP/url-start.out" "$TMP/url-start.err" >&2 || true
  fail "valid localhost URL launch failed"
}
grep -q '^stage ready ' "$TMP/url-start.err" || fail "valid localhost URL host not ready"
grep -Fq -- '"http://127.0.0.1:9"' "$SESS_URL/service.argv" \
  || fail "valid opencode URL not recorded in service.argv"
if grep -Fq 'url-test-internal-secret' "$TMP/url-start.out" "$TMP/url-start.err" \
    "$SESS_URL/service.argv" "$SESS_URL/service.log"; then
  fail "valid opencode URL launch leaked auth secret"
fi

URL_LAUNCH_SECRET="URL_LAUNCH_SECRET_SENTINEL"
for spec in \
  "userinfo|http://user:$URL_LAUNCH_SECRET@127.0.0.1:9" \
  "query|http://127.0.0.1:9/?token=$URL_LAUNCH_SECRET" \
  "fragment|http://127.0.0.1:9/#$URL_LAUNCH_SECRET"; do
  IFS='|' read -r url_label url_value <<EOF
$spec
EOF
  SESS_BAD_URL="$TMP/sess-url-bad-$url_label"
  set +e
  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 5 "$LAUNCHER" \
    --runtime "$SESS_BAD_URL" --work "$WORK_URL" \
    --opencode-url "$url_value" --no-build --exit-after-ready \
    >"$TMP/url-bad-$url_label.out" 2>"$TMP/url-bad-$url_label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || fail "launcher rejected URL $url_label exit $rc != 2"
  grep -q -- '--opencode-url' "$TMP/url-bad-$url_label.err" \
    || fail "launcher URL $url_label error missing option name"
  if grep -Fq -- "$URL_LAUNCH_SECRET" \
      "$TMP/url-bad-$url_label.out" "$TMP/url-bad-$url_label.err"; then
    fail "launcher URL $url_label leaked secret in error"
  fi
  [ ! -e "$SESS_BAD_URL" ] || fail "launcher URL $url_label created runtime dir"
done

URL_ARGV_ORIG=$(cat "$SESS_URL/service.argv")
node - "$SESS_URL/service.argv" <<'EOF'
const fs = require('fs')
const p = process.argv[2]
const a = JSON.parse(fs.readFileSync(p, 'utf8'))
const i = a.indexOf('--opencode-url')
a[i + 1] = 'http://alice:URL_LAUNCH_SECRET_SENTINEL@127.0.0.1:9/'
           + '?token=URL_LAUNCH_SECRET_SENTINEL#URL_LAUNCH_SECRET_SENTINEL'
fs.writeFileSync(p, JSON.stringify(a) + '\n')
fs.chmodSync(p, 0o600)
EOF
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_URL" >"$TMP/url-status.out" 2>"$TMP/url-status.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/url-status.out" "$TMP/url-status.err" >&2 || true
  fail "status with legacy URL argv exit $rc != 0"
}
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_URL" --json >"$TMP/url-status-json.out" 2>"$TMP/url-status-json.err" \
  || fail "status --json with legacy URL argv failed"
for f in "$TMP/url-status.out" "$TMP/url-status.err" \
         "$TMP/url-status-json.out" "$TMP/url-status-json.err"; do
  if grep -Fq -- "$URL_LAUNCH_SECRET" "$f"; then
    fail "status leaked URL credential/query/fragment secret into $f"
  fi
done
grep -Fq -- '--opencode-url' "$TMP/url-status.out" \
  || fail "status human missing redacted opencode URL argv"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const i = j.argv.indexOf("--opencode-url")
if (i < 0 || typeof j.argv[i + 1] != "string"
    || !j.argv[i + 1].includes("127.0.0.1:9")
    || j.argv[i + 1].includes("alice")
    || j.argv[i + 1].includes("URL_LAUNCH_SECRET_SENTINEL")
    || !j.argv[i + 1].includes("[redacted]"))
  process.exit(1)
' "$TMP/url-status-json.out" || fail "status --json URL argv not redacted"

set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_URL" --work "$WORK_URL" \
  --opencode-url http://127.0.0.1:10 \
  --opencode-token-env TRICH_NATIVE_URL_TEST_AUTH \
  --no-build --exit-after-ready \
  >"$TMP/url-mismatch.out" 2>"$TMP/url-mismatch.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  cat "$TMP/url-mismatch.out" "$TMP/url-mismatch.err" >&2 || true
  fail "URL option mismatch exit $rc != 2"
}
if grep -Fq -- "$URL_LAUNCH_SECRET" "$TMP/url-mismatch.out" "$TMP/url-mismatch.err"; then
  fail "URL option mismatch leaked legacy URL secret"
fi
grep -Fq -- '--opencode-url' "$TMP/url-mismatch.err" \
  || fail "URL option mismatch error missing option name"
grep -Fq -- '127.0.0.1:10' "$TMP/url-mismatch.err" \
  || fail "URL option mismatch error missing requested URL"
grep -Fq -- '127.0.0.1:9' "$TMP/url-mismatch.err" \
  || fail "URL option mismatch error missing redacted running URL"
printf '%s\n' "$URL_ARGV_ORIG" >"$SESS_URL/service.argv"
chmod 600 "$SESS_URL/service.argv"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" stop --no-restore-save \
  --runtime "$SESS_URL" >"$TMP/url-stop.out" 2>"$TMP/url-stop.err" \
  || fail "URL test runtime stop failed"
if grep -Fq -- "$URL_LAUNCH_SECRET" "$TMP/url-stop.out" "$TMP/url-stop.err"; then
  fail "URL test runtime stop leaked secret"
fi
pass "URL validation/redaction (valid localhost, reject secrets, status/mismatch redacted)"

# 6. restart replaces only the verified service, leaving restore path untouched.
printf 'persist-restore\n' >"$RESTORE1"
chmod 600 "$RESTORE1"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --restart --no-restore-save --runtime "$SESS1" --work "$WORK1" --no-build \
  --exit-after-ready --width 400 --height 220 \
  >"$TMP/run3.out" 2>"$TMP/run3.err" || {
  cat "$TMP/run3.out" "$TMP/run3.err" >&2 || true
  fail "restart failed"
}
PID2=$(cat "$SESS1/service.pid")
[ "$PID2" != "$PID1" ] || fail "restart kept old service pid"
wait_process_dead "$PID1" || fail "old service pid $PID1 still alive after restart"
kill -0 "$PID2" 2>/dev/null || fail "restarted service pid not alive"
grep -q "^trich: stopped pid=$PID1 " "$TMP/run3.err" || fail "restart stop notice missing"
grep -q "^trich: started service pid=$PID2 " "$TMP/run3.err" || fail "restart start notice missing"
grep -q '^stage ready ' "$TMP/run3.err" || fail "restart host ready stage missing"
grep -q '^info surface=400x220 ' "$TMP/run3.out" || fail "restart host width/height not forwarded"
[ "$(cat "$RESTORE1")" = "persist-restore" ] || fail "restart removed restore file"
TOKEN2=$(cat "$SESS1/token")
[ "$TOKEN2" != "$TOKEN1" ] || fail "restart reused old token"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" status --runtime "$SESS1" \
  >"$TMP/status2.out" 2>"$TMP/status2.err" || fail "status after restart failed"
grep -q "restore=$SESS1/restore.json" "$TMP/status2.out" || fail "default restore path not used/recorded"
pass "restart replaces verified service, keeps restore file, new token"

# 7. stop cleans socket/token/pid/argv and leaves runtime/restore/log.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$LAUNCHER" stop --runtime "$SESS1" \
  >"$TMP/stop.out" 2>"$TMP/stop.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/stop.out" "$TMP/stop.err" >&2 || true
  fail "stop exit $rc != 0"
}
grep -q "^stopped pid=$PID2 runtime=$SESS1" "$TMP/stop.out" || fail "stop notice mismatch"
wait_process_dead "$PID2" || fail "service pid $PID2 still alive after stop"
for f in context.sock token service.pid service.argv; do
  [ ! -e "$SESS1/$f" ] || fail "stop left runtime file $f"
done
[ -d "$SESS1" ] || fail "stop removed runtime dir"
[ "$(stat -c %a "$SESS1")" = 700 ] || fail "stop changed runtime mode"
[ -f "$SESS1/service.log" ] || fail "stop removed service log"
[ "$(cat "$RESTORE1")" = "persist-restore" ] || fail "stop removed/changed restore file"
for f in "$TMP/stop.out" "$TMP/stop.err" "$TMP/status2.out" "$TMP/status2.err"; do
  if grep -Fq -- "$TOKEN2" "$f" 2>/dev/null; then
    fail "token leaked into $f"
  fi
done

env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" --stop --runtime "$SESS1" \
  >"$TMP/stop2.out" 2>"$TMP/stop2.err" || fail "second stop not idempotent"
grep -q '^not running ' "$TMP/stop2.out" || fail "second stop message"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" status --runtime "$SESS1" \
  >"$TMP/status3.out" 2>"$TMP/status3.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "status stopped exit $rc != 1"
grep -q '^not running ' "$TMP/status3.out" || fail "stopped status message"
pass "stop cleanup + idempotence + status stopped"

# 8. Stale recovery: SIGKILL leaves stale socket/token/pid; a stale pid pointing
#    at an unrelated live process is ignored and that process is not killed.
SESS2="$TMP/sess2"
SESSIONS+=("$SESS2")
WORK2="$TMP/work2"
mkdir -p "$WORK2"
printf 'beta\n' >"$WORK2/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS2" --work "$WORK2" --no-build --exit-after-ready \
  >"$TMP/stale1.out" 2>"$TMP/stale1.err" || fail "stale setup launch failed"
PID_OLD=$(cat "$SESS2/service.pid")
TOKEN_OLD=$(cat "$SESS2/token")
kill -KILL "$PID_OLD"
wait_process_dead "$PID_OLD" || fail "killed service pid did not die"
[ -S "$SESS2/context.sock" ] || fail "expected stale socket after SIGKILL"
[ -f "$SESS2/token" ] || fail "expected stale token after SIGKILL"
sleep 30 &
SLEEP_PID=$!
printf '%s\n' "$SLEEP_PID" >"$SESS2/service.pid"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS2" --work "$WORK2" --no-build --exit-after-ready \
  >"$TMP/stale2.out" 2>"$TMP/stale2.err" || {
  cat "$TMP/stale2.out" "$TMP/stale2.err" >&2 || true
  fail "stale recovery launch failed"
}
PID_NEW=$(cat "$SESS2/service.pid")
[ "$PID_NEW" != "$PID_OLD" ] || fail "stale recovery kept old pid"
[ "$PID_NEW" != "$SLEEP_PID" ] || fail "stale recovery adopted unrelated pid"
kill -0 "$SLEEP_PID" 2>/dev/null || fail "stale recovery killed unrelated live pid"
kill -0 "$PID_NEW" 2>/dev/null || fail "stale recovery new service not alive"
grep -q '^stage ready ' "$TMP/stale2.err" || fail "stale recovery host not ready"
TOKEN_NEW=$(cat "$SESS2/token")
[ "$TOKEN_NEW" != "$TOKEN_OLD" ] || fail "stale token not replaced"
[ "$(cat "$WORK2/b.txt")" = "beta" ] || fail "stale recovery touched work file"
kill "$SLEEP_PID" 2>/dev/null || true
wait "$SLEEP_PID" 2>/dev/null || true
SLEEP_PID=""
"$LAUNCHER" stop --runtime "$SESS2" >"$TMP/stale2-stop.out" 2>"$TMP/stale2-stop.err" \
  || fail "stale recovery service stop failed"
pass "stale socket/token recovery + stale unrelated pid ignored"

# 9. stop on stale owned artifacts (after SIGKILL) cleans them without display.
SESS6="$TMP/sess6"
SESSIONS+=("$SESS6")
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS6" --work "$WORK2" --no-build --exit-after-ready \
  >"$TMP/stale-stop1.out" 2>"$TMP/stale-stop1.err" || fail "stale stop setup launch failed"
PID6=$(cat "$SESS6/service.pid")
TOKEN6=$(cat "$SESS6/token")
kill -KILL "$PID6"
wait_process_dead "$PID6" || fail "killed service pid did not die"
[ -S "$SESS6/context.sock" ] || fail "expected stale socket for stop cleanup"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" stop --runtime "$SESS6" \
  >"$TMP/stale-stop.out" 2>"$TMP/stale-stop.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/stale-stop.out" "$TMP/stale-stop.err" >&2 || true
  fail "stale stop exit $rc != 0"
}
grep -q '^not running ' "$TMP/stale-stop.out" || fail "stale stop message"
grep -q 'cleaned=.*socket' "$TMP/stale-stop.out" || fail "stale stop did not report socket cleanup"
for f in context.sock token service.pid service.argv; do
  [ ! -e "$SESS6/$f" ] || fail "stale stop left $f"
done
[ ! -e "$SESS6/restore.json" ] || fail "stale stop unexpectedly auto-saved restore"
if grep -Fq -- "$TOKEN6" "$TMP/stale-stop.out" "$TMP/stale-stop.err"; then
  fail "token leaked into stale stop output"
fi
pass "stale stop cleans owned socket/token/pid/argv (headless)"

# 10. Non-owned/non-regular paths are refused and left untouched.
SESS3="$TMP/sess3"
mkdir -p "$SESS3"
chmod 700 "$SESS3"
printf 'keep-socket\n' >"$SESS3/context.sock"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS3" --no-build --exit-after-ready \
  >"$TMP/refuse1.out" 2>"$TMP/refuse1.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "launch accepted non-socket context.sock path"
grep -q 'non-socket' "$TMP/refuse1.err" || fail "non-socket refusal message missing"
[ "$(cat "$SESS3/context.sock")" = "keep-socket" ] || fail "non-socket path changed/removed"
set +e
timeout 10 "$LAUNCHER" stop --runtime "$SESS3" >"$TMP/refuse1-stop.out" 2>"$TMP/refuse1-stop.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "stop accepted non-socket context.sock path"
grep -q 'non-socket' "$TMP/refuse1-stop.err" || fail "stop non-socket refusal message missing"
[ "$(cat "$SESS3/context.sock")" = "keep-socket" ] || fail "stop changed/removed non-socket path"

SESS4="$TMP/sess4"
mkdir -p "$SESS4"
chmod 700 "$SESS4"
printf 'target-token\n' >"$TMP/token-target"
chmod 600 "$TMP/token-target"
ln -s "$TMP/token-target" "$SESS4/token"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS4" --no-build --exit-after-ready \
  >"$TMP/refuse2.out" 2>"$TMP/refuse2.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "launch accepted symlink token path"
grep -q 'non-regular token' "$TMP/refuse2.err" || {
  cat "$TMP/refuse2.err" >&2 || true
  fail "symlink token refusal message missing"
}
[ "$(cat "$TMP/token-target")" = "target-token" ] || fail "symlink token target changed"
[ -L "$SESS4/token" ] || fail "symlink token removed"
set +e
timeout 10 "$LAUNCHER" stop --runtime "$SESS4" >"$TMP/refuse2-stop.out" 2>"$TMP/refuse2-stop.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "stop accepted symlink token path"
grep -q 'non-regular token' "$TMP/refuse2-stop.err" || fail "stop symlink token refusal missing"
[ -L "$SESS4/token" ] || fail "stop removed symlink token"

SESS5="$TMP/sess5"
mkdir -p "$SESS5"
chmod 700 "$SESS5"
printf 'target-pid\n' >"$TMP/pid-target"
ln -s "$TMP/pid-target" "$SESS5/service.pid"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS5" --no-build --exit-after-ready \
  >"$TMP/refuse3.out" 2>"$TMP/refuse3.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "launch accepted symlink service.pid path"
grep -q 'non-regular service pid' "$TMP/refuse3.err" || fail "symlink pid refusal message missing"
[ "$(cat "$TMP/pid-target")" = "target-pid" ] || fail "symlink pid target changed"
[ -L "$SESS5/service.pid" ] || fail "symlink pid removed"
pass "non-socket/non-regular refusal preserves non-owned paths"

# 11. Default runtime path is documented/used by status (read-only, no display).
# A developer checkout may already have a live default session (for example the
# owner's running window/service), so accept either not-running (1) or running
# (0) and verify the status line names the documented default runtime path.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" --status \
  >"$TMP/default-status.out" 2>"$TMP/default-status.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || [ "$rc" -eq 1 ] || fail "default status unexpected exit $rc"
if [ "$rc" -eq 1 ]; then
  grep -q '^not running' "$TMP/default-status.out" || fail "default status not-running line missing"
else
  grep -q '^running ' "$TMP/default-status.out" || fail "default status running line missing"
fi
grep -Fq "$ROOT/out/session" "$TMP/default-status.out" || fail "default runtime path missing in status"
pass "default runtime path + headless status"

# 12-14 use a temp sandbox copy of launcher/wrapper/sources plus a symlink to
# host-wayland so worktree binaries and mtimes are never mutated.
SB="$TMP/sandbox"
SB_LAUNCHER="$SB/bin/trich"
SB_WRAPPER="$SB/logic-go/trich-service"
SB_BIN="$SB/logic-go/.build/trich-service"
mkdir -p "$SB/bin" "$SB/logic-go/.build"
copy_launcher "$SB_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$SB/bin/trich-init.mjs"
chmod +x "$SB_LAUNCHER"
cp "$WRAPPER" "$SB_WRAPPER"
chmod +x "$SB_WRAPPER"
cp "$REPO_ROOT/logic-go/go.mod" "$SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$SB/logic-go/Makefile"
copy_logic_go_sources "$SB/logic-go"
ln -s "$REPO_ROOT/host-wayland" "$SB/host-wayland"

# 12. Missing service binary + GO=/nonexistent/go fails clearly before creating
#     the runtime dir / pid / log / argv or starting a service.
SESS_PRE_MISSING="$TMP/sess-preflight-missing"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 10 "$SB_LAUNCHER" --runtime "$SESS_PRE_MISSING" --no-build \
  --exit-after-ready >"$TMP/pre-missing.out" 2>"$TMP/pre-missing.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "missing service binary + bad GO unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "missing service binary preflight timed out"
grep -q 'service binary is stale/missing' "$TMP/pre-missing.err" || {
  cat "$TMP/pre-missing.err" >&2 || true
  fail "missing service binary preflight message missing"
}
grep -Fq 'GO=/nonexistent/go is not an executable Go toolchain' "$TMP/pre-missing.err" \
  || fail "bad GO path not reported clearly"
grep -Fq 'make -C logic-go build' "$TMP/pre-missing.err" \
  || fail "service build command missing from preflight error"
grep -Fq 'GO=/path/to/go' "$TMP/pre-missing.err" \
  || fail "GO override hint missing from preflight error"
[ ! -e "$SESS_PRE_MISSING" ] || {
  ls -la "$SESS_PRE_MISSING" >&2 || true
  fail "missing service binary preflight created runtime dir"
}
pass "missing service binary preflight fails clearly, no runtime created"

# 13. Stale service binary + bad GO fails clearly and preserves existing
#     runtime dir/mode/sentinel pid/token/log/argv (no cleanup/start).
cp "$REPO_ROOT/logic-go/.build/trich-service" "$SB_BIN"
chmod +x "$SB_BIN"
touch -d '2000-01-01 00:00:00 UTC' "$SB_BIN"
SESS_PRE_STALE="$TMP/sess-preflight-stale"
mkdir -p "$SESS_PRE_STALE"
chmod 755 "$SESS_PRE_STALE"
printf 'sentinel-pid\n' >"$SESS_PRE_STALE/service.pid"
printf 'sentinel-token\n' >"$SESS_PRE_STALE/token"
printf 'sentinel-log\n' >"$SESS_PRE_STALE/service.log"
chmod 600 "$SESS_PRE_STALE/service.pid" "$SESS_PRE_STALE/token" "$SESS_PRE_STALE/service.log"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 10 "$SB_LAUNCHER" --runtime "$SESS_PRE_STALE" --no-build \
  --exit-after-ready >"$TMP/pre-stale.out" 2>"$TMP/pre-stale.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "stale service binary + bad GO unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "stale service binary preflight timed out"
grep -q 'service binary is stale/missing' "$TMP/pre-stale.err" || {
  cat "$TMP/pre-stale.err" >&2 || true
  fail "stale service binary preflight message missing"
}
grep -q 'older than ' "$TMP/pre-stale.err" || fail "stale binary reason missing"
grep -Fq 'GO=/nonexistent/go is not an executable Go toolchain' "$TMP/pre-stale.err" \
  || fail "stale preflight bad GO message missing"
grep -Fq 'make -C logic-go build' "$TMP/pre-stale.err" \
  || fail "stale preflight build command missing"
[ "$(cat "$SESS_PRE_STALE/service.pid")" = "sentinel-pid" ] || fail "preflight altered service.pid"
[ "$(cat "$SESS_PRE_STALE/token")" = "sentinel-token" ] || fail "preflight altered token"
[ "$(cat "$SESS_PRE_STALE/service.log")" = "sentinel-log" ] || fail "preflight altered service.log"
[ "$(stat -c %a "$SESS_PRE_STALE")" = 755 ] || fail "preflight changed runtime mode"
for f in context.sock service.argv; do
  [ ! -e "$SESS_PRE_STALE/$f" ] || fail "stale preflight created $f"
done
pass "stale service binary preflight preserves runtime/pid/log/token"

# 14. Live reuse still attaches despite a stale local service binary (and a
#     later restart refuses before stopping the live service).
SESS_PRE_REUSE="$TMP/sess-preflight-reuse"
SESSIONS+=("$SESS_PRE_REUSE")
WORK_PRE="$TMP/work-preflight"
mkdir -p "$WORK_PRE"
printf 'preflight-work\n' >"$WORK_PRE/p.txt"
cp "$REPO_ROOT/logic-go/.build/trich-service" "$SB_BIN"
chmod +x "$SB_BIN"
touch -d '2030-01-01 00:00:00 UTC' "$SB_BIN"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SB_LAUNCHER" --runtime "$SESS_PRE_REUSE" --work "$WORK_PRE" \
  --no-build --exit-after-ready --width 420 --height 220 \
  >"$TMP/pre-reuse-start.out" 2>"$TMP/pre-reuse-start.err" || {
  cat "$TMP/pre-reuse-start.out" "$TMP/pre-reuse-start.err" >&2 || true
  fail "sandbox service start failed"
}
PRE_PID=$(cat "$SESS_PRE_REUSE/service.pid")
PRE_TOKEN=$(cat "$SESS_PRE_REUSE/token")
[ -n "$PRE_TOKEN" ] || fail "sandbox token file empty"
touch -d '2000-01-01 00:00:00 UTC' "$SB_BIN"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SB_LAUNCHER" --runtime "$SESS_PRE_REUSE" --work "$WORK_PRE" \
  --no-build --exit-after-ready --width 420 --height 220 \
  >"$TMP/pre-reuse-attach.out" 2>"$TMP/pre-reuse-attach.err" || {
  cat "$TMP/pre-reuse-attach.out" "$TMP/pre-reuse-attach.err" >&2 || true
  fail "live reuse with stale local binary failed"
}
grep -q "^trich: reusing service pid=$PRE_PID " "$TMP/pre-reuse-attach.err" \
  || fail "stale local binary attach did not reuse live service"
[ "$(cat "$SESS_PRE_REUSE/service.pid")" = "$PRE_PID" ] || fail "stale binary attach replaced pid"
kill -0 "$PRE_PID" 2>/dev/null || fail "stale binary attach service died"
grep -q '^stage ready ' "$TMP/pre-reuse-attach.err" || fail "stale binary attach host not ready"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 10 "$SB_LAUNCHER" --restart --runtime "$SESS_PRE_REUSE" --work "$WORK_PRE" \
  --no-build --exit-after-ready >"$TMP/pre-restart.out" 2>"$TMP/pre-restart.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "restart with stale binary + bad GO unexpectedly succeeded"
grep -q 'service binary is stale/missing' "$TMP/pre-restart.err" \
  || fail "restart stale binary preflight message missing"
[ "$(cat "$SESS_PRE_REUSE/service.pid")" = "$PRE_PID" ] || fail "failed restart replaced pid"
kill -0 "$PRE_PID" 2>/dev/null || fail "failed restart stopped live service"
for f in "$TMP/pre-missing.out" "$TMP/pre-missing.err" \
         "$TMP/pre-stale.out" "$TMP/pre-stale.err" \
         "$TMP/pre-reuse-start.out" "$TMP/pre-reuse-start.err" \
         "$TMP/pre-reuse-attach.out" "$TMP/pre-reuse-attach.err" \
         "$TMP/pre-restart.out" "$TMP/pre-restart.err" \
         "$SESS_PRE_REUSE/service.log" "$SESS_PRE_REUSE/service.argv"; do
  if grep -Fq -- "$PRE_TOKEN" "$f" 2>/dev/null; then
    fail "token leaked into $f"
  fi
done
pass "live reuse attaches with stale local binary; restart refuses early; token non-leak"

# 15. Host build failure is reported as a host build error pointing at the
#     host build command, before creating runtime/service state. Use a sandbox
#     with a missing host binary so the launcher actually needs to run make.
FAKE_BIN="$TMP/fake-make-bin"
mkdir -p "$FAKE_BIN"
cat >"$FAKE_BIN/make" <<'EOF'
#!/bin/sh
echo "cc: not found" >&2
exit 2
EOF
chmod +x "$FAKE_BIN/make"
HF_SB="$TMP/sandbox-host-fail"
HF_LAUNCHER="$HF_SB/bin/trich"
mkdir -p "$HF_SB/bin" "$HF_SB/host-wayland"
copy_launcher "$HF_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$HF_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$HF_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$HF_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$HF_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$HF_SB/bin/trich-init.mjs"
chmod +x "$HF_LAUNCHER"
SESS_HOST_FAIL="$TMP/sess-host-fail"
set +e
PATH="$FAKE_BIN:$PATH" XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 10 "$HF_LAUNCHER" --runtime "$SESS_HOST_FAIL" --exit-after-ready \
  >"$TMP/host-fail.out" 2>"$TMP/host-fail.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "host build failure unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "host build failure timed out"
grep -q 'host build failed' "$TMP/host-fail.err" || {
  cat "$TMP/host-fail.err" >&2 || true
  fail "host build failure message missing"
}
grep -Fq 'make -C host-wayland' "$TMP/host-fail.err" \
  || fail "host build command missing from host failure message"
grep -q 'cc: not found' "$TMP/host-fail.err" || fail "make output missing from host failure"
if grep -q 'service' "$TMP/host-fail.err"; then
  fail "host build failure misreported as service failure"
fi
[ ! -e "$SESS_HOST_FAIL" ] || fail "host build failure created runtime dir"
pass "host build failure clear, actionable, no runtime/service side-effects"

# 16. M7-T24 host theme forwarding: --theme light reaches the host and renders
#     the light palette; invalid/missing values are rejected before spawning or
#     reusing any service/host.
SESS_THEME="$TMP/sess-theme"
SESSIONS+=("$SESS_THEME")
WORK_THEME="$TMP/work-theme"
mkdir -p "$WORK_THEME"
printf 'theme\n' >"$WORK_THEME/a.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_THEME" --work "$WORK_THEME" --no-build --verbose-log \
  --theme light --exit-after-ready --ppm "$TMP/theme-light.ppm" \
  --width 640 --height 240 \
  >"$TMP/theme-light.out" 2>"$TMP/theme-light.err" || {
  cat "$TMP/theme-light.out" "$TMP/theme-light.err" >&2 || true
  fail "--theme light launch failed"
}
grep -q '^info host_theme theme=light source=flag$' "$TMP/theme-light.out" \
  || fail "--theme light not forwarded to host"
grep -q '^info host_status .*theme=light$' "$TMP/theme-light.out" \
  || fail "--theme light not reflected in host_status"
grep -q '^stage ready ' "$TMP/theme-light.err" || fail "--theme light host not ready"
check_ppm_dims "$TMP/theme-light.ppm" 640 240 || fail "--theme light PPM dimensions mismatch"
check_ppm_has_rgb "$TMP/theme-light.ppm" 253 246 227 1000 \
  || fail "--theme light PPM missing light background (#fdf6e3)"
THEME_PID=$(cat "$SESS_THEME/service.pid")
pass "--theme light forwarded (host_theme source=flag + light PPM)"

SESS_BAD_THEME="$TMP/sess-bad-theme"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_BAD_THEME" --no-build --theme blue --exit-after-ready \
  >"$TMP/bad-theme.out" 2>"$TMP/bad-theme.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "invalid --theme exit $rc != 2"
grep -q 'invalid value for --theme: blue (want dark|light or a named palette)' "$TMP/bad-theme.err" \
  || fail "invalid --theme error message missing"
[ ! -e "$SESS_BAD_THEME" ] || fail "invalid --theme created runtime dir"

set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_BAD_THEME" --no-build --exit-after-ready --theme \
  >"$TMP/missing-theme.out" 2>"$TMP/missing-theme.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing --theme value exit $rc != 2"
grep -q 'missing value for --theme (want dark|light or a named palette)' "$TMP/missing-theme.err" \
  || fail "missing --theme value error message missing"
[ ! -e "$SESS_BAD_THEME" ] || fail "missing --theme value created runtime dir"

set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_THEME" --no-build --theme blue --exit-after-ready \
  >"$TMP/bad-theme-reuse.out" 2>"$TMP/bad-theme-reuse.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "invalid --theme on live runtime exit $rc != 2"
grep -q 'invalid value for --theme: blue (want dark|light or a named palette)' "$TMP/bad-theme-reuse.err" \
  || fail "invalid --theme reuse error message missing"
if grep -q 'reusing service\|^stage ready ' "$TMP/bad-theme-reuse.err" "$TMP/bad-theme-reuse.out"; then
  fail "invalid --theme reached service/host"
fi
[ "$(cat "$SESS_THEME/service.pid")" = "$THEME_PID" ] \
  || fail "invalid --theme changed live service pid"
kill -0 "$THEME_PID" 2>/dev/null || fail "invalid --theme stopped live service"
pass "--theme invalid/missing rejected before service/host spawn or reuse"

# 17. M7-T24 syntax forwarding: --no-syntax reaches the host and disables
#     lexical coloring (host_syntax state=disabled).
SESS_SYNTAX="$TMP/sess-syntax"
SESSIONS+=("$SESS_SYNTAX")
WORK_SYNTAX="$TMP/work-syntax"
mkdir -p "$WORK_SYNTAX"
printf 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("hi")\n}\n' >"$WORK_SYNTAX/sample.go"
cat >"$TMP/script-syntax.txt" <<'EOF'
open-file sample.go 1 1
EOF
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
  --no-syntax --exit-after-ready --ppm "$TMP/no-syntax.ppm" \
  --script "$TMP/script-syntax.txt" --width 640 --height 240 \
  >"$TMP/no-syntax.out" 2>"$TMP/no-syntax.err" || {
  cat "$TMP/no-syntax.out" "$TMP/no-syntax.err" >&2 || true
  fail "--no-syntax launch failed"
}
grep -q '^info host_syntax .*state=disabled ' "$TMP/no-syntax.out" \
  || {
  cat "$TMP/no-syntax.out" >&2 || true
  fail "--no-syntax not forwarded (host_syntax state=disabled missing)"
}
grep -q '^stage ready ' "$TMP/no-syntax.err" || fail "--no-syntax host not ready"
check_ppm_dims "$TMP/no-syntax.ppm" 640 240 || fail "--no-syntax PPM dimensions mismatch"
SYNTAX_PID=$(cat "$SESS_SYNTAX/service.pid")
pass "--no-syntax forwarded (host_syntax state=disabled)"

# 18. M7-T24 default windowed v2 negotiation, explicit --windowed-view
#     acceptance/forwarding, and --legacy-view / TRICH_LEGACY_VIEW escape hatch.
#     Runtime windowed assertions require M7-T22 host support; otherwise prove
#     launcher->host forwarding via the host's own unknown-option error and
#     report the skip.
WINDOWED_SUPPORTED=0
if "$REPO_ROOT/host-wayland/trich-host" --help 2>&1 \
  | grep -q -- '--windowed-view'; then
  WINDOWED_SUPPORTED=1
fi
if [ "$WINDOWED_SUPPORTED" -eq 1 ]; then
  # Default daily launch (no flag) must negotiate windowed v2.
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
    --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
    --exit-after-ready --ppm "$TMP/windowed-default.ppm" \
    --script "$TMP/script-syntax.txt" --width 640 --height 240 \
    >"$TMP/windowed-default.out" 2>"$TMP/windowed-default.err" || {
    cat "$TMP/windowed-default.out" "$TMP/windowed-default.err" >&2 || true
    fail "default windowed-view launch failed"
  }
  grep -q '^info service_window .*mode=windowed' "$TMP/windowed-default.out" \
    || {
    cat "$TMP/windowed-default.out" >&2 || true
    fail "default launch did not negotiate mode=windowed"
  }
  grep -q '^stage ready ' "$TMP/windowed-default.err" || fail "default windowed host not ready"
  check_ppm_dims "$TMP/windowed-default.ppm" 640 240 || fail "default windowed PPM dimensions mismatch"
  [ "$(cat "$SESS_SYNTAX/service.pid")" = "$SYNTAX_PID" ] \
    || fail "default windowed launch replaced reused service pid"
  pass "default launch forwards --windowed-view and negotiates mode=windowed"

  # Explicit --windowed-view remains accepted and forwarded.
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
    --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
    --windowed-view --exit-after-ready --ppm "$TMP/windowed.ppm" \
    --script "$TMP/script-syntax.txt" --width 640 --height 240 \
    >"$TMP/windowed.out" 2>"$TMP/windowed.err" || {
    cat "$TMP/windowed.out" "$TMP/windowed.err" >&2 || true
    fail "--windowed-view launch failed"
  }
  grep -q '^info service_window .*mode=windowed' "$TMP/windowed.out" \
    || {
    cat "$TMP/windowed.out" >&2 || true
    fail "--windowed-view did not negotiate mode=windowed"
  }
  grep -q '^stage ready ' "$TMP/windowed.err" || fail "--windowed-view host not ready"
  check_ppm_dims "$TMP/windowed.ppm" 640 240 || fail "--windowed-view PPM dimensions mismatch"
  [ "$(cat "$SESS_SYNTAX/service.pid")" = "$SYNTAX_PID" ] \
    || fail "--windowed-view replaced reused service pid"
  pass "--windowed-view forwarded and negotiated (service_window mode=windowed)"

  # --legacy-view opt-out (debugging/tests) must stay legacy v1 and not be
  # forwarded to the host as an unknown option.
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
    --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
    --legacy-view --exit-after-ready --ppm "$TMP/legacy-view.ppm" \
    --script "$TMP/script-syntax.txt" --width 640 --height 240 \
    >"$TMP/legacy-view.out" 2>"$TMP/legacy-view.err" || {
    cat "$TMP/legacy-view.out" "$TMP/legacy-view.err" >&2 || true
    fail "--legacy-view launch failed"
  }
  if grep -q '^info service_window .*mode=windowed' "$TMP/legacy-view.out"; then
    fail "--legacy-view still negotiated windowed mode"
  fi
  grep -q '^stage ready ' "$TMP/legacy-view.err" || fail "--legacy-view host not ready"
  check_ppm_dims "$TMP/legacy-view.ppm" 640 240 || fail "--legacy-view PPM dimensions mismatch"
  [ "$(cat "$SESS_SYNTAX/service.pid")" = "$SYNTAX_PID" ] \
    || fail "--legacy-view replaced reused service pid"
  pass "--legacy-view opt-out runs legacy v1"

  # Documented env escape hatch.
  TRICH_LEGACY_VIEW=1 XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
    --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
    --exit-after-ready --ppm "$TMP/legacy-env.ppm" \
    --script "$TMP/script-syntax.txt" --width 640 --height 240 \
    >"$TMP/legacy-env.out" 2>"$TMP/legacy-env.err" || {
    cat "$TMP/legacy-env.out" "$TMP/legacy-env.err" >&2 || true
    fail "TRICH_LEGACY_VIEW launch failed"
  }
  if grep -q '^info service_window .*mode=windowed' "$TMP/legacy-env.out"; then
    fail "TRICH_LEGACY_VIEW=1 still negotiated windowed mode"
  fi
  grep -q '^stage ready ' "$TMP/legacy-env.err" || fail "TRICH_LEGACY_VIEW host not ready"
  check_ppm_dims "$TMP/legacy-env.ppm" 640 240 || fail "TRICH_LEGACY_VIEW PPM dimensions mismatch"
  pass "TRICH_LEGACY_VIEW=1 opt-out runs legacy v1"
else
  set +e
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
    --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
    --windowed-view --exit-after-ready \
    >"$TMP/windowed.out" 2>"$TMP/windowed.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/windowed.out" "$TMP/windowed.err" >&2 || true
    fail "--windowed-view forward probe exit $rc != 2"
  }
  grep -q 'host: unknown or incomplete option: --windowed-view' "$TMP/windowed.err" \
    || {
    cat "$TMP/windowed.err" >&2 || true
    fail "--windowed-view not forwarded to host"
  }
  [ "$(cat "$SESS_SYNTAX/service.pid")" = "$SYNTAX_PID" ] \
    || fail "--windowed-view forward probe changed live service pid"
  echo "check: SKIP windowed runtime assertions pending M7-T22 (launcher accepted and forwarded flag; current host reports unknown option)"
  pass "--windowed-view accepted/forwarded to host"
fi
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_SYNTAX" --work "$WORK_SYNTAX" --no-build \
  --legacy-view --windowed-view --exit-after-ready \
  >"$TMP/windowed-conflict.out" 2>"$TMP/windowed-conflict.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "--legacy-view --windowed-view conflict exit $rc != 2"
grep -q -- '--legacy-view conflicts with --windowed-view' "$TMP/windowed-conflict.err" \
  || fail "--legacy-view --windowed-view conflict message missing"
[ "$(cat "$SESS_SYNTAX/service.pid")" = "$SYNTAX_PID" ] \
  || fail "conflicting view flags changed live service pid"
pass "--legacy-view and --windowed-view conflict rejected before spawn"

TOKEN_THEME=$(cat "$SESS_THEME/token")
TOKEN_SYNTAX=$(cat "$SESS_SYNTAX/token")
for f in "$TMP/theme-light.out" "$TMP/theme-light.err" \
         "$TMP/no-syntax.out" "$TMP/no-syntax.err" \
         "$TMP/windowed.out" "$TMP/windowed.err" \
         "$TMP/windowed-default.out" "$TMP/windowed-default.err" \
         "$TMP/legacy-view.out" "$TMP/legacy-view.err" \
         "$TMP/legacy-env.out" "$TMP/legacy-env.err" \
         "$TMP/bad-theme.out" "$TMP/bad-theme.err" \
         "$TMP/missing-theme.out" "$TMP/missing-theme.err" \
         "$TMP/bad-theme-reuse.out" "$TMP/bad-theme-reuse.err"; do
  if grep -Fq -- "$TOKEN_THEME" "$f" 2>/dev/null; then
    fail "theme token leaked into $f"
  fi
  if grep -Fq -- "$TOKEN_SYNTAX" "$f" 2>/dev/null; then
    fail "syntax token leaked into $f"
  fi
done
pass "M7-T24 option forwarding token non-leak"

# 19. logs: headless tail/default 80, --lines, missing/unsafe refusals, token
#     non-leak. Works without WAYLAND_DISPLAY/XDG_RUNTIME_DIR.
SESS_LOGS="$TMP/sess-logs"
mkdir -p "$SESS_LOGS"
chmod 700 "$SESS_LOGS"
for i in $(seq -w 1 100); do
  printf 'log-line-%s\n' "$i"
done >"$SESS_LOGS/service.log"
chmod 600 "$SESS_LOGS/service.log"

env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS" >"$TMP/logs-default.out" 2>"$TMP/logs-default.err" \
  || fail "logs default exited nonzero"
[ "$(wc -l <"$TMP/logs-default.out" | tr -d ' ')" -eq 80 ] \
  || fail "logs default line count != 80"
[ "$(head -n 1 "$TMP/logs-default.out")" = "log-line-021" ] \
  || fail "logs default first line != log-line-021"
[ "$(tail -n 1 "$TMP/logs-default.out")" = "log-line-100" ] \
  || fail "logs default last line != log-line-100"
if grep -q '^log-line-020$' "$TMP/logs-default.out"; then
  fail "logs default included line outside tail"
fi

env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS" --lines 5 >"$TMP/logs-lines.out" 2>"$TMP/logs-lines.err" \
  || fail "logs --lines 5 exited nonzero"
[ "$(wc -l <"$TMP/logs-lines.out" | tr -d ' ')" -eq 5 ] \
  || fail "logs --lines 5 line count != 5"
[ "$(head -n 1 "$TMP/logs-lines.out")" = "log-line-096" ] \
  || fail "logs --lines 5 first line != log-line-096"
[ "$(tail -n 1 "$TMP/logs-lines.out")" = "log-line-100" ] \
  || fail "logs --lines 5 last line != log-line-100"

# Missing runtime / missing log are clear nonzero errors (stderr) with no
# runtime dir creation.
SESS_NOLOG="$TMP/sess-nolog"
mkdir -p "$SESS_NOLOG"
chmod 700 "$SESS_NOLOG"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_NOLOG" >"$TMP/logs-nolog.out" 2>"$TMP/logs-nolog.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "logs missing log unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "logs missing log timed out"
grep -q 'service log missing' "$TMP/logs-nolog.err" \
  || fail "logs missing log message missing"
SESS_LOGS_MISSING_RT="$TMP/sess-logs-missing-runtime"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS_MISSING_RT" >"$TMP/logs-nort.out" 2>"$TMP/logs-nort.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "logs missing runtime unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "logs missing runtime timed out"
grep -q 'service log missing (runtime missing:' "$TMP/logs-nort.err" \
  || fail "logs missing runtime message missing"
[ ! -e "$SESS_LOGS_MISSING_RT" ] || fail "logs missing runtime created runtime dir"

# Symlink log refused and target preserved.
SESS_LOGS_SYM="$TMP/sess-logs-sym"
mkdir -p "$SESS_LOGS_SYM"
chmod 700 "$SESS_LOGS_SYM"
printf 'log-symlink-target\n' >"$TMP/log-symlink-target"
chmod 600 "$TMP/log-symlink-target"
ln -s "$TMP/log-symlink-target" "$SESS_LOGS_SYM/service.log"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS_SYM" >"$TMP/logs-sym.out" 2>"$TMP/logs-sym.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "logs accepted symlink log path"
grep -q 'refusing non-regular service log path' "$TMP/logs-sym.err" \
  || fail "logs symlink refusal message missing"
[ -L "$SESS_LOGS_SYM/service.log" ] || fail "logs removed symlink log"
[ "$(cat "$TMP/log-symlink-target")" = "log-symlink-target" ] \
  || fail "logs changed symlink target"

# Non-regular log (directory) refused.
SESS_LOGS_DIR="$TMP/sess-logs-dir"
mkdir -p "$SESS_LOGS_DIR/service.log"
chmod 700 "$SESS_LOGS_DIR"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS_DIR" >"$TMP/logs-dir.out" 2>"$TMP/logs-dir.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "logs accepted directory log path"
grep -q 'refusing non-regular service log path' "$TMP/logs-dir.err" \
  || fail "logs directory refusal message missing"
[ -d "$SESS_LOGS_DIR/service.log" ] || fail "logs removed directory log path"

# Group/other-readable log refused and unchanged.
SESS_LOGS_MODE="$TMP/sess-logs-mode"
mkdir -p "$SESS_LOGS_MODE"
chmod 700 "$SESS_LOGS_MODE"
printf 'log-mode-line\n' >"$SESS_LOGS_MODE/service.log"
chmod 644 "$SESS_LOGS_MODE/service.log"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS_MODE" >"$TMP/logs-mode.out" 2>"$TMP/logs-mode.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "logs accepted group-readable log"
grep -q 'permissions must not allow group/other access' "$TMP/logs-mode.err" \
  || fail "logs mode refusal message missing"
[ "$(stat -c %a "$SESS_LOGS_MODE/service.log")" = 644 ] \
  || fail "logs changed refused log mode"
[ "$(cat "$SESS_LOGS_MODE/service.log")" = "log-mode-line" ] \
  || fail "logs changed refused log content"

# Invalid/missing --lines rejected with exit 2.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS" --lines abc >"$TMP/logs-badlines.out" 2>"$TMP/logs-badlines.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "logs --lines abc exit $rc != 2"
grep -q 'invalid value for --lines: abc' "$TMP/logs-badlines.err" \
  || fail "logs bad --lines message missing"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_LOGS" --lines >"$TMP/logs-missinglines.out" 2>"$TMP/logs-missinglines.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "logs missing --lines value exit $rc != 2"
grep -q 'missing value for --lines' "$TMP/logs-missinglines.err" \
  || fail "logs missing --lines message missing"

# Token non-leak against a live service log (headless).
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_THEME" >"$TMP/logs-live.out" 2>"$TMP/logs-live.err" \
  || fail "logs live runtime exited nonzero"
[ -s "$TMP/logs-live.out" ] || fail "logs live runtime produced no tail"
if grep -Fq -- "$TOKEN_THEME" "$TMP/logs-live.out" "$TMP/logs-live.err"; then
  fail "logs leaked capability token"
fi
pass "logs headless tail/--lines + path/mode refusals + token non-leak"

# 20. logs -f/--follow appends, clean SIGINT/SIGTERM exits, headless.
SESS_FOLLOW="$TMP/sess-follow"
mkdir -p "$SESS_FOLLOW"
chmod 700 "$SESS_FOLLOW"
printf 'follow-base\n' >"$SESS_FOLLOW/service.log"
chmod 600 "$SESS_FOLLOW/service.log"
printf 'follow-token-sentinel\n' >"$SESS_FOLLOW/token"
chmod 600 "$SESS_FOLLOW/token"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" logs \
  --runtime "$SESS_FOLLOW" --lines 1 --follow \
  >"$TMP/follow1.out" 2>"$TMP/follow1.err" &
FOLLOW_PID=$!
wait_for_grep "$TMP/follow1.out" '^follow-base$' "logs --follow did not print initial tail"
printf 'follow-appended-1\nfollow-appended-2\n' >>"$SESS_FOLLOW/service.log"
wait_for_grep "$TMP/follow1.out" '^follow-appended-2$' "logs --follow did not print appended lines"
kill -INT "$FOLLOW_PID" 2>/dev/null || fail "could not SIGINT logs --follow"
set +e
wait "$FOLLOW_PID"
rc=$?
set -e
FOLLOW_PID=""
[ "$rc" -eq 0 ] || {
  cat "$TMP/follow1.out" "$TMP/follow1.err" >&2 || true
  fail "logs --follow SIGINT exit $rc != 0"
}
grep -q '^follow-base$' "$TMP/follow1.out" || fail "follow output lost initial tail"
grep -q '^follow-appended-1$' "$TMP/follow1.out" || fail "follow output missing appended line 1"
grep -q '^follow-appended-2$' "$TMP/follow1.out" || fail "follow output missing appended line 2"
[ ! -s "$TMP/follow1.err" ] || {
  cat "$TMP/follow1.err" >&2 || true
  fail "logs --follow wrote stderr on clean SIGINT"
}

env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LAUNCHER" logs \
  --runtime "$SESS_FOLLOW" --follow \
  >"$TMP/follow2.out" 2>"$TMP/follow2.err" &
FOLLOW_PID=$!
wait_for_grep "$TMP/follow2.out" '^follow-base$' "logs --follow alias did not print initial tail"
kill -TERM "$FOLLOW_PID" 2>/dev/null || fail "could not SIGTERM logs --follow"
set +e
wait "$FOLLOW_PID"
rc=$?
set -e
FOLLOW_PID=""
[ "$rc" -eq 0 ] || {
  cat "$TMP/follow2.out" "$TMP/follow2.err" >&2 || true
  fail "logs --follow SIGTERM exit $rc != 0"
}
[ ! -s "$TMP/follow2.err" ] || {
  cat "$TMP/follow2.err" >&2 || true
  fail "logs --follow wrote stderr on clean SIGTERM"
}
for f in "$TMP/follow1.out" "$TMP/follow1.err" "$TMP/follow2.out" "$TMP/follow2.err"; do
  if grep -Fq 'follow-token-sentinel' "$f" 2>/dev/null; then
    fail "logs follow leaked token sentinel into $f"
  fi
done
pass "logs follow appends + clean SIGINT/SIGTERM (headless)"

# 21. status --json: running + stopped schema/fields/exit codes, token non-leak.
SESS_JSON="$TMP/sess-json"
SESSIONS+=("$SESS_JSON")
WORK_JSON="$TMP/work-json"
mkdir -p "$WORK_JSON"
printf 'json-work\n' >"$WORK_JSON/a.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_JSON" --work "$WORK_JSON" \
  --opencode-fixture "$FIXTURE" --context-id ctx-json \
  --file-watch-interval 0 --no-build \
  --exit-after-ready --width 420 --height 200 \
  >"$TMP/json-start.out" 2>"$TMP/json-start.err" || {
  cat "$TMP/json-start.out" "$TMP/json-start.err" >&2 || true
  fail "status --json setup launch failed"
}
JSON_PID=$(cat "$SESS_JSON/service.pid")
JSON_TOKEN=$(cat "$SESS_JSON/token")
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_JSON" --json >"$TMP/status-json-run.out" 2>"$TMP/status-json-run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/status-json-run.out" "$TMP/status-json-run.err" >&2 || true
  fail "status --json running exit $rc != 0"
}
[ ! -s "$TMP/status-json-run.err" ] || fail "status --json running wrote stderr"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const runtime = process.argv[2]
const pid = Number(process.argv[3])
const work = process.argv[4]
const restore = process.argv[5]
const tokenValue = process.argv[6]
const fail = (m) => { console.error(m); process.exit(1) }
if (j.schema !== "trich-status/v0") fail("schema mismatch")
if (j.running !== true) fail("running != true")
if (j.runtime !== runtime) fail("runtime mismatch")
if (j.pid !== pid) fail("pid mismatch")
if (j.pidVerified !== true) fail("pidVerified != true")
if (j.socket !== runtime + "/context.sock") fail("socket mismatch")
if (j.tokenFile !== runtime + "/token") fail("tokenFile mismatch")
if (j.logFile !== runtime + "/service.log") fail("logFile mismatch")
if (j.work !== null) fail("work mismatch")
if (j.restore !== restore) fail("restore mismatch")
if (j.context !== "ctx-json") fail("context mismatch")
if (!Array.isArray(j.argv) || !j.argv.includes("--opencode-fixture")
    || !j.argv.includes("--role") || !j.argv.includes("--context-id")
    || !j.argv.includes("--file-watch-interval")) fail("argv metadata mismatch")
if (Object.prototype.hasOwnProperty.call(j, "token")) fail("token field present")
if (JSON.stringify(j).includes(tokenValue)) fail("token value leaked")
' "$TMP/status-json-run.out" "$SESS_JSON" "$JSON_PID" "$WORK_JSON" \
  "$SESS_JSON/restore.json" "$JSON_TOKEN" || fail "status --json running schema/fields invalid"

set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS1" --json >"$TMP/status-json-stop.out" 2>"$TMP/status-json-stop.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || {
  cat "$TMP/status-json-stop.out" "$TMP/status-json-stop.err" >&2 || true
  fail "status --json stopped exit $rc != 1"
}
[ ! -s "$TMP/status-json-stop.err" ] || fail "status --json stopped wrote stderr"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const runtime = process.argv[2]
const tokenValue = process.argv[3]
const fail = (m) => { console.error(m); process.exit(1) }
if (j.schema !== "trich-status/v0") fail("schema mismatch")
if (j.running !== false) fail("running != false")
if (j.runtime !== runtime) fail("runtime mismatch")
if (j.pid !== null) fail("pid != null")
if (typeof j.socket !== "string" || typeof j.tokenFile !== "string"
    || typeof j.logFile !== "string" || typeof j.restore !== "string"
    || typeof j.context !== "string") fail("missing stable path/context fields")
if (!Array.isArray(j.argv) || j.argv.length !== 0) fail("stopped argv not empty")
if (Object.prototype.hasOwnProperty.call(j, "token")) fail("token field present")
if (JSON.stringify(j).includes(tokenValue)) fail("token value leaked")
' "$TMP/status-json-stop.out" "$SESS1" "$TOKEN1" || fail "status --json stopped schema/fields invalid"

SESS_JSON_MISSING="$TMP/sess-json-missing"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_JSON_MISSING" --json >"$TMP/status-json-missing.out" 2>"$TMP/status-json-missing.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "status --json missing runtime exit $rc != 1"
grep -q '"running": false' "$TMP/status-json-missing.out" \
  || fail "status --json missing runtime running != false"
grep -q '"reason": "runtime missing:' "$TMP/status-json-missing.out" \
  || fail "status --json missing runtime reason missing"
[ ! -e "$SESS_JSON_MISSING" ] || fail "status --json created runtime dir"

for f in "$TMP/status-json-run.out" "$TMP/status-json-run.err" \
         "$TMP/status-json-stop.out" "$TMP/status-json-stop.err" \
         "$TMP/status-json-missing.out" "$TMP/status-json-missing.err"; do
  if grep -Fq -- "$JSON_TOKEN" "$f" 2>/dev/null; then
    fail "status --json leaked running token into $f"
  fi
  if grep -Fq -- "$TOKEN1" "$f" 2>/dev/null; then
    fail "status --json leaked stopped token into $f"
  fi
done
pass "status --json running/stopped/missing fields + exit codes + token non-leak"

# 22. doctor: read-only sandbox diagnostics (ready, blocked missing service
#     binary + bad GO, stale runtime untouched, optional Go warning, unsafe
#     runtime path, live runtime untouched), no display needed, no real runtime
#     mutation.
if [ ! -x "$REPO_ROOT/host-wayland/trich-host" ]; then
  fail "host-wayland/trich-host missing before doctor tests"
fi
DOC_GO=/home/matt/tools/m2/go/bin/go
if [ ! -x "$DOC_GO" ]; then
  DOC_GO=$(command -v go || true)
fi
[ -n "$DOC_GO" ] || fail "doctor tests need a Go toolchain"

DOC_SB="$TMP/doctor-sandbox"
DOC_LAUNCHER="$DOC_SB/bin/trich"
DOC_BIN="$DOC_SB/logic-go/.build/trich-service"
mkdir -p "$DOC_SB/bin" "$DOC_SB/logic-go/.build"
copy_launcher "$DOC_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$DOC_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$DOC_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$DOC_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$DOC_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$DOC_SB/bin/trich-init.mjs"
chmod +x "$DOC_LAUNCHER"
cp "$WRAPPER" "$DOC_SB/logic-go/trich-service"
chmod +x "$DOC_SB/logic-go/trich-service"
cp "$REPO_ROOT/logic-go/go.mod" "$DOC_SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$DOC_SB/logic-go/Makefile"
copy_logic_go_sources "$DOC_SB/logic-go"
ln -s "$REPO_ROOT/host-wayland" "$DOC_SB/host-wayland"
cp "$REPO_ROOT/logic-go/.build/trich-service" "$DOC_BIN"
chmod +x "$DOC_BIN"
touch -d '2030-01-01 00:00:00 UTC' "$DOC_BIN"

# 22a. Ready sandbox: fresh binaries + Go available, runtime absent, headless.
DOC_READY_RT="$TMP/doctor-ready-rt"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO="$DOC_GO" timeout 10 \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_READY_RT" \
  >"$TMP/doctor-ready.out" 2>"$TMP/doctor-ready.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/doctor-ready.out" "$TMP/doctor-ready.err" >&2 || true
  fail "doctor ready exit $rc != 0"
}
grep -q '^\[ok\] service binary: fresh' "$TMP/doctor-ready.out" \
  || fail "doctor ready missing fresh service binary"
grep -q '^\[ok\] Go toolchain: ok' "$TMP/doctor-ready.out" \
  || fail "doctor ready missing Go toolchain ok"
grep -q '^\[ok\] host binary: fresh' "$TMP/doctor-ready.out" \
  || fail "doctor ready missing fresh host binary"
grep -q '^\[info\] runtime: absent' "$TMP/doctor-ready.out" \
  || fail "doctor ready missing absent runtime"
grep -q '^\[warn\] Wayland display: unavailable' "$TMP/doctor-ready.out" \
  || fail "doctor ready missing headless Wayland warning"
grep -q '^next steps:' "$TMP/doctor-ready.out" \
  || fail "doctor ready missing next steps"
grep -q '^doctor: ok ' "$TMP/doctor-ready.out" \
  || fail "doctor ready summary not ok"
[ ! -e "$DOC_READY_RT" ] || {
  ls -la "$DOC_READY_RT" >&2 || true
  fail "doctor ready created runtime dir"
}
pass "doctor ready/headless (fresh binaries, absent runtime, next steps, no runtime created)"

# 22b. Blocked: service binary missing + GO=/nonexistent/go; existing sentinel
#      runtime is inspected read-only and left byte/mode/time intact.
DOC_BLOCK_RT="$TMP/doctor-blocked-rt"
mkdir -p "$DOC_BLOCK_RT"
chmod 755 "$DOC_BLOCK_RT"
printf 'doc-sentinel-pid\n' >"$DOC_BLOCK_RT/service.pid"
printf 'doc-sentinel-token\n' >"$DOC_BLOCK_RT/token"
printf 'doc-sentinel-log\n' >"$DOC_BLOCK_RT/service.log"
printf '[]\n' >"$DOC_BLOCK_RT/service.argv"
chmod 600 "$DOC_BLOCK_RT/service.pid" "$DOC_BLOCK_RT/token" \
  "$DOC_BLOCK_RT/service.log" "$DOC_BLOCK_RT/service.argv"
rm -f "$DOC_BIN"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO=/nonexistent/go timeout 10 \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_BLOCK_RT" \
  >"$TMP/doctor-blocked.out" 2>"$TMP/doctor-blocked.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor missing service binary + bad GO unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "doctor blocked case timed out"
grep -q '^\[fail\] service binary is stale/missing' "$TMP/doctor-blocked.out" \
  || { cat "$TMP/doctor-blocked.out" >&2 || true; fail "doctor blocked service binary message missing"; }
grep -q 'Go toolchain: unavailable' "$TMP/doctor-blocked.out" \
  || fail "doctor blocked Go toolchain message missing"
grep -q 'GO=/nonexistent/go is not an executable Go toolchain' "$TMP/doctor-blocked.out" \
  || fail "doctor blocked bad GO detail missing"
grep -q 'make -C logic-go build' "$TMP/doctor-blocked.out" \
  || fail "doctor blocked service build command missing"
grep -q '^next steps:' "$TMP/doctor-blocked.out" \
  || fail "doctor blocked next steps missing"
grep -q '^doctor: blocked ' "$TMP/doctor-blocked.out" \
  || fail "doctor blocked summary not blocked"
grep -q '^\[warn\] runtime: stale artifacts' "$TMP/doctor-blocked.out" \
  || fail "doctor blocked stale runtime not reported"
[ "$(cat "$DOC_BLOCK_RT/service.pid")" = "doc-sentinel-pid" ] \
  || fail "doctor altered service.pid"
[ "$(cat "$DOC_BLOCK_RT/token")" = "doc-sentinel-token" ] \
  || fail "doctor altered token"
[ "$(cat "$DOC_BLOCK_RT/service.log")" = "doc-sentinel-log" ] \
  || fail "doctor altered service.log"
[ "$(cat "$DOC_BLOCK_RT/service.argv")" = "[]" ] \
  || fail "doctor altered service.argv"
[ "$(stat -c %a "$DOC_BLOCK_RT")" = 755 ] || fail "doctor changed runtime dir mode"
[ ! -e "$DOC_BLOCK_RT/context.sock" ] || fail "doctor created context.sock"
if grep -Fq 'doc-sentinel-token' "$TMP/doctor-blocked.out" "$TMP/doctor-blocked.err"; then
  fail "doctor leaked token sentinel content"
fi
pass "doctor blocked missing service binary/bad GO + read-only stale runtime"

# 22c. Fresh binary without Go is usable (optional warning, exit 0), and a
#      stale runtime with valid binaries is only a warning and left untouched.
cp "$REPO_ROOT/logic-go/.build/trich-service" "$DOC_BIN"
chmod +x "$DOC_BIN"
touch -d '2030-01-01 00:00:00 UTC' "$DOC_BIN"
DOC_NOGO_RT="$TMP/doctor-nogo-rt"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO=/nonexistent/go timeout 10 \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_NOGO_RT" \
  >"$TMP/doctor-nogo.out" 2>"$TMP/doctor-nogo.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/doctor-nogo.out" "$TMP/doctor-nogo.err" >&2 || true
  fail "doctor fresh binary without Go exit $rc != 0"
}
grep -q '^\[ok\] service binary: fresh' "$TMP/doctor-nogo.out" \
  || fail "doctor no-Go fresh binary not reported fresh"
grep -q '^\[warn\] Go toolchain: unavailable' "$TMP/doctor-nogo.out" \
  || fail "doctor no-Go warning missing"
grep -q '^doctor: ok ' "$TMP/doctor-nogo.out" \
  || fail "doctor no-Go summary not ok"
[ ! -e "$DOC_NOGO_RT" ] || fail "doctor no-Go created runtime dir"

set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO="$DOC_GO" timeout 10 \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_BLOCK_RT" \
  >"$TMP/doctor-stale.out" 2>"$TMP/doctor-stale.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/doctor-stale.out" "$TMP/doctor-stale.err" >&2 || true
  fail "doctor stale safe runtime exit $rc != 0"
}
grep -q '^\[warn\] runtime: stale artifacts' "$TMP/doctor-stale.out" \
  || fail "doctor stale runtime warning missing"
grep -q '^doctor: ok ' "$TMP/doctor-stale.out" \
  || fail "doctor stale runtime summary not ok"
[ "$(cat "$DOC_BLOCK_RT/service.pid")" = "doc-sentinel-pid" ] \
  || fail "doctor stale run altered service.pid"
[ "$(cat "$DOC_BLOCK_RT/token")" = "doc-sentinel-token" ] \
  || fail "doctor stale run altered token"
[ "$(stat -c %a "$DOC_BLOCK_RT")" = 755 ] || fail "doctor stale run changed runtime mode"
[ ! -e "$DOC_BLOCK_RT/context.sock" ] || fail "doctor stale run created context.sock"

# Unsafe runtime path (symlink) is a blocker and untouched.
DOC_SYM_RT="$TMP/doctor-symlink-rt"
ln -s "$DOC_BLOCK_RT" "$DOC_SYM_RT"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO="$DOC_GO" timeout 10 \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_SYM_RT" \
  >"$TMP/doctor-sym.out" 2>"$TMP/doctor-sym.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor accepted symlink runtime path"
[ "$rc" -ne 124 ] || fail "doctor symlink runtime timed out"
grep -q '^\[fail\] runtime: blocked (runtime path is not a directory:' "$TMP/doctor-sym.out" \
  || { cat "$TMP/doctor-sym.out" >&2 || true; fail "doctor symlink runtime refusal missing"; }
[ -L "$DOC_SYM_RT" ] || fail "doctor removed symlink runtime path"
pass "doctor optional Go warning + stale runtime/unsafe symlink read-only checks"

# 22d. Doctor on a live runtime is read-only: same files/pid/token/argv/mode,
#      service still alive, no display required, token value absent.
DOC_LIVE_BEFORE_FILES=$(cd "$SESS_JSON" && ls -1A | sort | tr '\n' ' ')
DOC_LIVE_BEFORE_PID=$(cat "$SESS_JSON/service.pid")
DOC_LIVE_BEFORE_TOKEN=$(cat "$SESS_JSON/token")
DOC_LIVE_BEFORE_ARGV=$(cat "$SESS_JSON/service.argv")
DOC_LIVE_BEFORE_MODE=$(stat -c %a "$SESS_JSON")
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO="$DOC_GO" timeout 10 \
  "$LAUNCHER" doctor --runtime "$SESS_JSON" \
  >"$TMP/doctor-live.out" 2>"$TMP/doctor-live.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/doctor-live.out" "$TMP/doctor-live.err" >&2 || true
  fail "doctor live runtime exit $rc != 0"
}
[ ! -s "$TMP/doctor-live.err" ] || fail "doctor live runtime wrote stderr"
grep -q "^\[ok\] runtime: live pid=$JSON_PID " "$TMP/doctor-live.out" \
  || { cat "$TMP/doctor-live.out" >&2 || true; fail "doctor live runtime pid state missing"; }
grep -q '^\[warn\] Wayland display: unavailable' "$TMP/doctor-live.out" \
  || fail "doctor live runtime missing headless warning"
kill -0 "$JSON_PID" 2>/dev/null || fail "doctor live runtime killed service"
[ "$(cat "$SESS_JSON/service.pid")" = "$DOC_LIVE_BEFORE_PID" ] \
  || fail "doctor live runtime changed pid file"
[ "$(cat "$SESS_JSON/token")" = "$DOC_LIVE_BEFORE_TOKEN" ] \
  || fail "doctor live runtime changed token file"
[ "$(cat "$SESS_JSON/service.argv")" = "$DOC_LIVE_BEFORE_ARGV" ] \
  || fail "doctor live runtime changed argv file"
[ "$(stat -c %a "$SESS_JSON")" = "$DOC_LIVE_BEFORE_MODE" ] \
  || fail "doctor live runtime changed runtime mode"
DOC_LIVE_AFTER_FILES=$(cd "$SESS_JSON" && ls -1A | sort | tr '\n' ' ')
[ "$DOC_LIVE_AFTER_FILES" = "$DOC_LIVE_BEFORE_FILES" ] \
  || fail "doctor live runtime created/removed runtime files"
if grep -Fq -- "$DOC_LIVE_BEFORE_TOKEN" "$TMP/doctor-live.out" "$TMP/doctor-live.err"; then
  fail "doctor live runtime leaked token value"
fi
pass "doctor live runtime read-only + headless + token non-leak"

# 23. Live reuse compatibility: matching effective --work (explicit and cwd
#     default) + matching explicit service options reuse; different work or
#     explicit service options fail with exit 2 and leave runtime/service intact.
WORK_OTHER="$TMP/work-other"
mkdir -p "$WORK_OTHER"
printf 'other-work\n' >"$WORK_OTHER/o.txt"
REUSE_BEFORE_FILES=$(cd "$SESS_JSON" && ls -1A | sort | tr '\n' ' ')
REUSE_BEFORE_PID=$(cat "$SESS_JSON/service.pid")
REUSE_BEFORE_TOKEN=$(cat "$SESS_JSON/token")
REUSE_BEFORE_ARGV=$(cat "$SESS_JSON/service.argv")
REUSE_BEFORE_MODE=$(stat -c %a "$SESS_JSON")

# Same-WORK reuse omitting --work while cwd equals the running work dir.
(
  cd "$WORK_JSON"
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
    "$LAUNCHER" --runtime "$SESS_JSON" --no-build --exit-after-ready \
    --width 420 --height 200 \
    >"$TMP/reuse-cwd.out" 2>"$TMP/reuse-cwd.err"
) || {
  cat "$TMP/reuse-cwd.out" "$TMP/reuse-cwd.err" >&2 || true
  fail "same-work cwd-default reuse failed"
}
grep -q "^trich: reusing service pid=$JSON_PID " "$TMP/reuse-cwd.err" \
  || fail "cwd-default same-work reuse did not reuse live service"
grep -q '^stage ready ' "$TMP/reuse-cwd.err" || fail "cwd-default reuse host not ready"
[ "$(cat "$SESS_JSON/service.pid")" = "$JSON_PID" ] || fail "cwd-default reuse replaced pid"

# Same work + matching explicit context service options (and absent live option
# --opencode-url / --opencode-token-env skipped) reuses successfully.
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_JSON" --work "$WORK_JSON" \
  --opencode-fixture "$FIXTURE" --context-id ctx-json \
  --restore-file "$SESS_JSON/restore.json" \
  --opencode-url http://127.0.0.1:9 --opencode-token-env UNUSED_TOKEN_ENV \
  --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/reuse-match.out" 2>"$TMP/reuse-match.err" || {
  cat "$TMP/reuse-match.out" "$TMP/reuse-match.err" >&2 || true
  fail "same-work/matching-options reuse failed"
}
grep -q "^trich: reusing service pid=$JSON_PID " "$TMP/reuse-match.err" \
  || fail "matching-options reuse did not reuse live service"
grep -q '^stage ready ' "$TMP/reuse-match.err" || fail "matching-options reuse host not ready"
[ "$(cat "$SESS_JSON/service.pid")" = "$JSON_PID" ] || fail "matching-options reuse replaced pid"

# Different explicit --work / cwd: reuse identity no longer depends on the
# launch directory (per-buffer cwd model); the live service is reused intact.
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_JSON" --work "$WORK_OTHER" --no-build --exit-after-ready \
  --width 420 --height 200 \
  >"$TMP/reuse-work-diff.out" 2>"$TMP/reuse-work-diff.err" || {
  cat "$TMP/reuse-work-diff.out" "$TMP/reuse-work-diff.err" >&2 || true
  fail "different --work reuse failed"
}
grep -q "^trich: reusing service pid=$JSON_PID " "$TMP/reuse-work-diff.err" \
  || fail "different --work did not reuse live service"
grep -q '^stage ready ' "$TMP/reuse-work-diff.err" || fail "different --work host not ready"
[ "$(cat "$SESS_JSON/service.pid")" = "$REUSE_BEFORE_PID" ] || fail "work change pid"
[ "$(cat "$SESS_JSON/token")" = "$REUSE_BEFORE_TOKEN" ] || fail "work change token"
[ "$(cat "$SESS_JSON/service.argv")" = "$REUSE_BEFORE_ARGV" ] || fail "work change argv"
[ "$(stat -c %a "$SESS_JSON")" = "$REUSE_BEFORE_MODE" ] || fail "work change runtime mode"
[ "$(cat "$WORK_OTHER/o.txt")" = "other-work" ] || fail "work change other work file"
kill -0 "$JSON_PID" 2>/dev/null || fail "work change killed live service"

(
  cd "$WORK_OTHER"
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
    "$LAUNCHER" --runtime "$SESS_JSON" --no-build --exit-after-ready \
    --width 420 --height 200 \
    >"$TMP/reuse-work-cwd-diff.out" 2>"$TMP/reuse-work-cwd-diff.err"
) || {
  cat "$TMP/reuse-work-cwd-diff.out" "$TMP/reuse-work-cwd-diff.err" >&2 || true
  fail "different cwd reuse failed"
}
grep -q "^trich: reusing service pid=$JSON_PID " "$TMP/reuse-work-cwd-diff.err" \
  || fail "different cwd did not reuse live service"

# Different explicit context service options refuse exit 2 and keep service.
for spec in \
  "context-id|--context-id|ctx-other|ctx-json" \
  "restore-file|--restore-file|$TMP/other-restore.json|$SESS_JSON/restore.json" \
  "fixture|--opencode-fixture|$TMP/other-fixture.jsonl|$FIXTURE" \
  "file-watch-interval|--file-watch-interval|50|0"; do
  IFS='|' read -r label flag requested running <<EOF
$spec
EOF
  set +e
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
    --runtime "$SESS_JSON" --work "$WORK_JSON" "$flag" "$requested" \
    --no-build --exit-after-ready \
    >"$TMP/reuse-opt-$label.out" 2>"$TMP/reuse-opt-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/reuse-opt-$label.out" "$TMP/reuse-opt-$label.err" >&2 || true
    fail "different $flag reuse exit $rc != 2"
  }
  grep -Fq -- "$flag" "$TMP/reuse-opt-$label.err" \
    || fail "different $flag error missing option name"
  grep -Fq -- "$requested" "$TMP/reuse-opt-$label.err" \
    || fail "different $flag error missing requested value"
  grep -Fq -- "$running" "$TMP/reuse-opt-$label.err" \
    || fail "different $flag error missing running value"
  grep -q -- '--runtime' "$TMP/reuse-opt-$label.err" \
    || fail "different $flag error missing --runtime hint"
  grep -q 'restart' "$TMP/reuse-opt-$label.err" \
    || fail "different $flag error missing restart hint"
  if grep -q 'reusing service\|^stage ready ' "$TMP/reuse-opt-$label.out" "$TMP/reuse-opt-$label.err"; then
    fail "different $flag reused/attached service"
  fi
  [ "$(cat "$SESS_JSON/service.pid")" = "$REUSE_BEFORE_PID" ] || fail "$flag mismatch changed pid"
  [ "$(cat "$SESS_JSON/token")" = "$REUSE_BEFORE_TOKEN" ] || fail "$flag mismatch changed token"
  [ "$(cat "$SESS_JSON/service.argv")" = "$REUSE_BEFORE_ARGV" ] || fail "$flag mismatch changed argv"
  [ "$(stat -c %a "$SESS_JSON")" = "$REUSE_BEFORE_MODE" ] || fail "$flag mismatch changed runtime mode"
  kill -0 "$JSON_PID" 2>/dev/null || fail "$flag mismatch killed live service"
done
[ ! -e "$TMP/other-restore.json" ] || fail "restore-file mismatch created restore file"
[ ! -e "$TMP/other-fixture.jsonl" ] || fail "fixture mismatch created fixture file"
for f in "$TMP/reuse-cwd.out" "$TMP/reuse-cwd.err" \
         "$TMP/reuse-match.out" "$TMP/reuse-match.err" \
         "$TMP/reuse-work-diff.out" "$TMP/reuse-work-diff.err" \
         "$TMP/reuse-work-cwd-diff.out" "$TMP/reuse-work-cwd-diff.err" \
         "$TMP"/reuse-opt-*.out "$TMP"/reuse-opt-*.err; do
  if grep -Fq -- "$JSON_TOKEN" "$f" 2>/dev/null; then
    fail "reuse compatibility leaked token into $f"
  fi
done
pass "live reuse work/option compatibility (cwd/explicit match, mismatch exit 2 untouched)"

# 24. Wedged/unresponsive service: fake Unix socket accepts but never responds.
#     status/doctor/launch must be bounded, explicit, and never attach or
#     unlink the live socket; stop/restart remain safe/refusing for unverified pid.
cat >"$TMP/wedged-server.mjs" <<'EOF'
import Net from 'node:net'
import Fs from 'node:fs'
const sock = process.argv[2]
try { Fs.unlinkSync(sock) } catch {}
const server = Net.createServer(conn => {
  conn.on('data', () => {})
  conn.on('error', () => {})
})
server.listen(sock)
const stop = () => {
  server.close()
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
}
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
EOF
SESS_WEDGED="$TMP/sess-wedged"
mkdir -p "$SESS_WEDGED"
chmod 700 "$SESS_WEDGED"
printf 'wedged-token-secret\n' >"$SESS_WEDGED/token"
chmod 600 "$SESS_WEDGED/token"
node "$TMP/wedged-server.mjs" "$SESS_WEDGED/context.sock" \
  >"$TMP/wedged-server.out" 2>"$TMP/wedged-server.err" &
WEDGED_PID=$!
i=0
while [ ! -S "$SESS_WEDGED/context.sock" ] && [ "$i" -lt 50 ]; do
  if ! kill -0 "$WEDGED_PID" 2>/dev/null; then
    cat "$TMP/wedged-server.err" >&2 || true
    fail "fake wedged server exited before socket"
  fi
  sleep 0.1
  i=$((i + 1))
done
[ -S "$SESS_WEDGED/context.sock" ] || fail "fake wedged server socket missing"
chmod 600 "$SESS_WEDGED/context.sock"
printf '%s\n' "$WEDGED_PID" >"$SESS_WEDGED/service.pid"
chmod 600 "$SESS_WEDGED/service.pid"
printf 'wedged-sentinel-log\n' >"$SESS_WEDGED/service.log"
chmod 600 "$SESS_WEDGED/service.log"

# status headless must report unresponsive/wedged explicitly, exit 2 (nonzero),
# not healthy running, and not hang.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_WEDGED" >"$TMP/wedged-status.out" 2>"$TMP/wedged-status.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  cat "$TMP/wedged-status.out" "$TMP/wedged-status.err" >&2 || true
  fail "wedged status exit $rc != 2"
}
[ "$rc" -ne 124 ] || fail "wedged status timed out"
grep -q 'unresponsive/wedged' "$TMP/wedged-status.out" \
  || fail "wedged status message missing unresponsive/wedged"
if grep -q '^running ' "$TMP/wedged-status.out"; then
  fail "wedged status reported healthy running"
fi
grep -q 'stop' "$TMP/wedged-status.out" || fail "wedged status missing stop hint"
grep -q 'restart' "$TMP/wedged-status.out" || fail "wedged status missing restart hint"
if grep -Fq 'wedged-token-secret' "$TMP/wedged-status.out" "$TMP/wedged-status.err"; then
  fail "wedged status leaked token"
fi

set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_WEDGED" --json >"$TMP/wedged-status-json.out" 2>"$TMP/wedged-status-json.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "wedged status --json exit $rc != 2"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const fail = (m) => { console.error(m); process.exit(1) }
if (j.running !== false) fail("wedged running != false")
if (j.state !== "unresponsive") fail("wedged state != unresponsive")
if (j.responsive !== false) fail("wedged responsive != false")
if (!String(j.reason || "").includes("unresponsive/wedged")) fail("wedged reason missing")
if (JSON.stringify(j).includes("wedged-token-secret")) fail("token leaked")
' "$TMP/wedged-status-json.out" || fail "wedged status --json schema invalid"

# doctor identifies wedged and suggests trich restart, nonzero, no hang,
# fake socket/server preserved.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO="$DOC_GO" timeout 10 \
  "$LAUNCHER" doctor --runtime "$SESS_WEDGED" \
  >"$TMP/wedged-doctor.out" 2>"$TMP/wedged-doctor.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "wedged doctor unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "wedged doctor timed out"
grep -q 'unresponsive/wedged' "$TMP/wedged-doctor.out" \
  || { cat "$TMP/wedged-doctor.out" >&2 || true; fail "wedged doctor missing unresponsive/wedged"; }
grep -q 'trich restart' "$TMP/wedged-doctor.out" \
  || fail "wedged doctor missing trich restart suggestion"
if grep -Fq 'wedged-token-secret' "$TMP/wedged-doctor.out" "$TMP/wedged-doctor.err"; then
  fail "wedged doctor leaked token"
fi
[ -S "$SESS_WEDGED/context.sock" ] || fail "wedged doctor unlinked socket"
kill -0 "$WEDGED_PID" 2>/dev/null || fail "wedged doctor killed fake server"

# launch/reuse refuses clearly with stop/restart guidance, does not hang or
# silently attach, and preserves socket/pid/token.
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_WEDGED" --work "$TMP/work-wedged" --no-build --exit-after-ready \
  >"$TMP/wedged-launch.out" 2>"$TMP/wedged-launch.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "wedged launch unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "wedged launch timed out"
grep -q 'unresponsive/wedged' "$TMP/wedged-launch.err" \
  || { cat "$TMP/wedged-launch.err" >&2 || true; fail "wedged launch message missing unresponsive/wedged"; }
grep -q 'stop' "$TMP/wedged-launch.err" || fail "wedged launch missing stop guidance"
grep -q 'restart' "$TMP/wedged-launch.err" || fail "wedged launch missing restart guidance"
if grep -q 'reusing service\|^stage ready ' "$TMP/wedged-launch.out" "$TMP/wedged-launch.err"; then
  fail "wedged launch silently reused/attached"
fi
[ -S "$SESS_WEDGED/context.sock" ] || fail "wedged launch unlinked socket"
[ "$(cat "$SESS_WEDGED/token")" = "wedged-token-secret" ] || fail "wedged launch changed token"
[ "$(cat "$SESS_WEDGED/service.pid")" = "$WEDGED_PID" ] || fail "wedged launch changed pid file"
kill -0 "$WEDGED_PID" 2>/dev/null || fail "wedged launch killed fake server"

# stop/restart on fake wedged socket with unverified pid (node, not
# trich-service) refuse safely without unlinking/killing.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" stop \
  --runtime "$SESS_WEDGED" >"$TMP/wedged-stop.out" 2>"$TMP/wedged-stop.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "wedged fake stop unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "wedged fake stop timed out"
grep -q 'refusing to stop pid' "$TMP/wedged-stop.err" \
  || { cat "$TMP/wedged-stop.err" >&2 || true; fail "wedged fake stop refusal missing"; }
[ -S "$SESS_WEDGED/context.sock" ] || fail "wedged fake stop unlinked socket"
kill -0 "$WEDGED_PID" 2>/dev/null || fail "wedged fake stop killed fake server"

set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --restart --runtime "$SESS_WEDGED" --work "$TMP/work-wedged" --no-build \
  --exit-after-ready >"$TMP/wedged-restart.out" 2>"$TMP/wedged-restart.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "wedged fake restart unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "wedged fake restart timed out"
grep -q 'refusing to stop pid' "$TMP/wedged-restart.err" \
  || { cat "$TMP/wedged-restart.err" >&2 || true; fail "wedged fake restart refusal missing"; }
if grep -q '^stage ready ' "$TMP/wedged-restart.out" "$TMP/wedged-restart.err"; then
  fail "wedged fake restart started host"
fi
[ -S "$SESS_WEDGED/context.sock" ] || fail "wedged fake restart unlinked socket"
kill -0 "$WEDGED_PID" 2>/dev/null || fail "wedged fake restart killed fake server"
for f in "$TMP/wedged-status.out" "$TMP/wedged-status.err" \
         "$TMP/wedged-status-json.out" "$TMP/wedged-status-json.err" \
         "$TMP/wedged-doctor.out" "$TMP/wedged-doctor.err" \
         "$TMP/wedged-launch.out" "$TMP/wedged-launch.err" \
         "$TMP/wedged-stop.out" "$TMP/wedged-stop.err" \
         "$TMP/wedged-restart.out" "$TMP/wedged-restart.err"; do
  if grep -Fq 'wedged-token-secret' "$f" 2>/dev/null; then
    fail "wedged fake-server case leaked token into $f"
  fi
done
kill -TERM "$WEDGED_PID" 2>/dev/null || true
wait "$WEDGED_PID" 2>/dev/null || true
WEDGED_PID=""
pass "wedged fake socket: status/doctor/launch refuse bounded; stop/restart safe"

# 25. Verified real service wedged with SIGSTOP: status/doctor detect it;
#     stop still kills verified pid (SIGTERM->SIGKILL) and cleans up; restart
#     stops the wedged verified service and starts a fresh healthy one.
SESS_WEDGE_STOP="$TMP/sess-wedge-stop"
SESSIONS+=("$SESS_WEDGE_STOP")
WORK_WEDGE_STOP="$TMP/work-wedge-stop"
mkdir -p "$WORK_WEDGE_STOP"
printf 'wedge-stop\n' >"$WORK_WEDGE_STOP/w.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_WEDGE_STOP" --work "$WORK_WEDGE_STOP" --no-build \
  --exit-after-ready --width 420 --height 200 \
  >"$TMP/wedge-stop-start.out" 2>"$TMP/wedge-stop-start.err" || {
  cat "$TMP/wedge-stop-start.out" "$TMP/wedge-stop-start.err" >&2 || true
  fail "wedge-stop setup launch failed"
}
WEDGE_STOP_PID=$(cat "$SESS_WEDGE_STOP/service.pid")
kill -STOP "$WEDGE_STOP_PID" 2>/dev/null || fail "could not SIGSTOP service pid"
i=0
while [ "$(awk '{print $3}' "/proc/$WEDGE_STOP_PID/stat" 2>/dev/null || true)" != "T" ] \
      && [ "$i" -lt 50 ]; do
  sleep 0.05
  i=$((i + 1))
done
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_WEDGE_STOP" >"$TMP/wedge-stop-status.out" 2>"$TMP/wedge-stop-status.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  cat "$TMP/wedge-stop-status.out" "$TMP/wedge-stop-status.err" >&2 || true
  fail "wedged verified status exit $rc != 2"
}
[ "$rc" -ne 124 ] || fail "wedged verified status timed out"
grep -q 'unresponsive/wedged' "$TMP/wedge-stop-status.out" \
  || fail "wedged verified status missing unresponsive/wedged"
grep -Fq "pid=$WEDGE_STOP_PID" "$TMP/wedge-stop-status.out" \
  || fail "wedged verified status missing verified pid"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO="$DOC_GO" timeout 10 \
  "$LAUNCHER" doctor --runtime "$SESS_WEDGE_STOP" \
  >"$TMP/wedge-stop-doctor.out" 2>"$TMP/wedge-stop-doctor.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "wedged verified doctor unexpectedly succeeded"
grep -q 'unresponsive/wedged' "$TMP/wedge-stop-doctor.out" \
  || fail "wedged verified doctor missing unresponsive/wedged"
grep -q 'trich restart' "$TMP/wedge-stop-doctor.out" \
  || fail "wedged verified doctor missing restart suggestion"
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 20 "$LAUNCHER" stop \
  --runtime "$SESS_WEDGE_STOP" >"$TMP/wedge-stop-stop.out" 2>"$TMP/wedge-stop-stop.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/wedge-stop-stop.out" "$TMP/wedge-stop-stop.err" >&2 || true
  fail "wedged verified stop exit $rc != 0"
}
[ "$rc" -ne 124 ] || fail "wedged verified stop timed out"
grep -q "^stopped pid=$WEDGE_STOP_PID " "$TMP/wedge-stop-stop.out" \
  || fail "wedged verified stop notice missing"
wait_process_dead "$WEDGE_STOP_PID" || fail "wedged verified pid still alive after stop"
for f in context.sock token service.pid service.argv; do
  [ ! -e "$SESS_WEDGE_STOP/$f" ] || fail "wedged verified stop left $f"
done
[ -f "$SESS_WEDGE_STOP/service.log" ] || fail "wedged verified stop removed log"
[ "$(cat "$WORK_WEDGE_STOP/w.txt")" = "wedge-stop" ] || fail "wedged verified stop changed work"

# Wedged verified restart: stop kills old verified pid and starts fresh service.
SESS_WEDGE_RESTART="$TMP/sess-wedge-restart"
SESSIONS+=("$SESS_WEDGE_RESTART")
WORK_WEDGE_RESTART="$TMP/work-wedge-restart"
mkdir -p "$WORK_WEDGE_RESTART"
printf 'wedge-restart\n' >"$WORK_WEDGE_RESTART/r.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_WEDGE_RESTART" --work "$WORK_WEDGE_RESTART" --no-build \
  --exit-after-ready --width 420 --height 200 \
  >"$TMP/wedge-restart-start.out" 2>"$TMP/wedge-restart-start.err" || {
  cat "$TMP/wedge-restart-start.out" "$TMP/wedge-restart-start.err" >&2 || true
  fail "wedge-restart setup launch failed"
}
WEDGE_RESTART_PID=$(cat "$SESS_WEDGE_RESTART/service.pid")
WEDGE_RESTART_TOKEN=$(cat "$SESS_WEDGE_RESTART/token")
kill -STOP "$WEDGE_RESTART_PID" 2>/dev/null || fail "could not SIGSTOP restart service pid"
i=0
while [ "$(awk '{print $3}' "/proc/$WEDGE_RESTART_PID/stat" 2>/dev/null || true)" != "T" ] \
      && [ "$i" -lt 50 ]; do
  sleep 0.05
  i=$((i + 1))
done
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --restart --no-restore-save --runtime "$SESS_WEDGE_RESTART" \
  --work "$WORK_WEDGE_RESTART" \
  --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/wedge-restart-run.out" 2>"$TMP/wedge-restart-run.err" || {
  cat "$TMP/wedge-restart-run.out" "$TMP/wedge-restart-run.err" >&2 || true
  fail "wedged verified restart failed"
}
WEDGE_RESTART_NEW_PID=$(cat "$SESS_WEDGE_RESTART/service.pid")
[ "$WEDGE_RESTART_NEW_PID" != "$WEDGE_RESTART_PID" ] || fail "wedged restart kept old pid"
wait_process_dead "$WEDGE_RESTART_PID" || fail "wedged restart old pid still alive"
kill -0 "$WEDGE_RESTART_NEW_PID" 2>/dev/null || fail "wedged restart new service not alive"
grep -q "^trich: stopped pid=$WEDGE_RESTART_PID " "$TMP/wedge-restart-run.err" \
  || fail "wedged restart stop notice missing"
grep -q "^trich: started service pid=$WEDGE_RESTART_NEW_PID " "$TMP/wedge-restart-run.err" \
  || fail "wedged restart start notice missing"
grep -q '^stage ready ' "$TMP/wedge-restart-run.err" || fail "wedged restart host not ready"
[ "$(cat "$SESS_WEDGE_RESTART/token")" != "$WEDGE_RESTART_TOKEN" ] \
  || fail "wedged restart reused old token"
[ "$(cat "$WORK_WEDGE_RESTART/r.txt")" = "wedge-restart" ] \
  || fail "wedged restart changed work file"
pass "wedged verified service: stop SIGTERM/SIGKILL cleanup + restart fresh"

# Auto restore-save helpers for sections 26-31.
check_restore_file() {
  restore_path=$1
  token_val=$2
  node -e '
const fs = require("fs")
const p = process.argv[1]
const tok = process.argv[2] || ""
const fail = (m) => { console.error(m); process.exit(1) }
const st = fs.lstatSync(p)
if (st.isSymbolicLink() || !st.isFile()) fail("restore not regular file")
if (st.uid !== process.geteuid()) fail("restore not owned by current user")
if ((st.mode & 0o777) !== 0o600)
  fail("restore mode want 0600 got " + (st.mode & 0o777).toString(8))
const text = fs.readFileSync(p, "utf8")
if (tok && text.includes(tok)) fail("token sentinel present in restore file")
const j = JSON.parse(text)
if (j.schema !== "trich-restore" || j.version !== 1)
  fail("restore schema/version mismatch")
if (!j.layout || !j.layout.root || typeof j.layout.focus !== "string")
  fail("restore layout/focus missing")
if (!Array.isArray(j.buffers) || !Array.isArray(j.views))
  fail("restore buffers/views missing")
' "$restore_path" "$token_val" || fail "invalid restore file $restore_path"
}

check_restore_split_edits() {
  restore_path=$1
  token_val=$2
  node -e '
const fs = require("fs")
const p = process.argv[1]
const tok = process.argv[2] || ""
const fail = (m) => { console.error(m); process.exit(1) }
const j = JSON.parse(fs.readFileSync(p, "utf8"))
if (j.layout.root.kind !== "split" || j.layout.root.orientation !== "vertical" ||
    (j.layout.root.children || []).length !== 2)
  fail("restore layout is not vertical split: " + JSON.stringify(j.layout.root))
if (j.views.length < 2) fail("restore views < 2")
const a = (j.buffers || []).find(b => b.name === "a.txt")
const b = (j.buffers || []).find(b => b.name === "b.txt")
if (!a || typeof a.text !== "string" || !a.text.includes("AAA"))
  fail("restore a.txt text missing edits")
if (!b || typeof b.text !== "string" || !b.text.includes("BBB"))
  fail("restore b.txt text missing edits")
if (tok && fs.readFileSync(p, "utf8").includes(tok))
  fail("token sentinel present in restore")
' "$restore_path" "$token_val" || fail "restore split/edit content mismatch $restore_path"
}

AUTO_SCRIPT_BUILD="$TMP/script-auto-build.txt"
cat >"$AUTO_SCRIPT_BUILD" <<'EOF'
open-file a.txt 1 1
text AAA
save
open-file b.txt 1 1 split vertical
text BBB
EOF
AUTO_SCRIPT_VERIFY="$TMP/script-auto-verify.txt"
cat >"$AUTO_SCRIPT_VERIFY" <<'EOF'
focus a.txt
EOF

# 26. Automatic restore-save on verified live stop writes a valid 0600 restore
#     and prints a non-secret path/bytes/buffers/views summary.
SESS_AUTO_STOP="$TMP/sess-auto-stop"
SESSIONS+=("$SESS_AUTO_STOP")
WORK_AUTO_STOP="$TMP/work-auto-stop"
mkdir -p "$WORK_AUTO_STOP"
printf 'alpha\n' >"$WORK_AUTO_STOP/a.txt"
printf 'base-b\n' >"$WORK_AUTO_STOP/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_AUTO_STOP" --work "$WORK_AUTO_STOP" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/auto-stop-launch.out" 2>"$TMP/auto-stop-launch.err" || {
  cat "$TMP/auto-stop-launch.out" "$TMP/auto-stop-launch.err" >&2 || true
  fail "auto-save stop setup launch failed"
}
AUTO_STOP_PID=$(cat "$SESS_AUTO_STOP/service.pid")
AUTO_STOP_TOKEN=$(cat "$SESS_AUTO_STOP/token")
[ ! -e "$SESS_AUTO_STOP/restore.json" ] \
  || fail "auto-save stop setup unexpectedly had restore.json"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$LAUNCHER" stop \
  --runtime "$SESS_AUTO_STOP" >"$TMP/auto-stop-stop.out" 2>"$TMP/auto-stop-stop.err" || {
  cat "$TMP/auto-stop-stop.out" "$TMP/auto-stop-stop.err" >&2 || true
  fail "auto-save stop failed"
}
grep -q '^auto-saved restore path=.* bytes=[0-9][0-9]* buffers=[0-9][0-9]* views=[0-9][0-9]*$' \
  "$TMP/auto-stop-stop.out" || {
  cat "$TMP/auto-stop-stop.out" >&2 || true
  fail "stop auto-save summary missing fields"
}
grep -Fq "path=$SESS_AUTO_STOP/restore.json" "$TMP/auto-stop-stop.out" \
  || fail "stop auto-save summary missing restore path"
grep -q "^stopped pid=$AUTO_STOP_PID " "$TMP/auto-stop-stop.out" \
  || fail "auto-save stop notice missing"
wait_process_dead "$AUTO_STOP_PID" || fail "auto-save stop service alive"
for f in context.sock token service.pid service.argv; do
  [ ! -e "$SESS_AUTO_STOP/$f" ] || fail "auto-save stop left $f"
done
[ -f "$SESS_AUTO_STOP/restore.json" ] || fail "stop auto-save missing restore file"
check_restore_file "$SESS_AUTO_STOP/restore.json" "$AUTO_STOP_TOKEN"
check_restore_split_edits "$SESS_AUTO_STOP/restore.json" "$AUTO_STOP_TOKEN"
pass "stop auto-saves valid 0600 restore + non-secret summary"

# 27. Automatic restore-save on restart saves once before stopping and the new
#     service reloads the restored split layout/edits.
SESS_AUTO_RESTART="$TMP/sess-auto-restart"
SESSIONS+=("$SESS_AUTO_RESTART")
WORK_AUTO_RESTART="$TMP/work-auto-restart"
mkdir -p "$WORK_AUTO_RESTART"
printf 'alpha\n' >"$WORK_AUTO_RESTART/a.txt"
printf 'base-b\n' >"$WORK_AUTO_RESTART/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_AUTO_RESTART" --work "$WORK_AUTO_RESTART" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/auto-restart-launch.out" 2>"$TMP/auto-restart-launch.err" || {
  cat "$TMP/auto-restart-launch.out" "$TMP/auto-restart-launch.err" >&2 || true
  fail "auto-save restart setup launch failed"
}
AUTO_RESTART_PID=$(cat "$SESS_AUTO_RESTART/service.pid")
AUTO_RESTART_TOKEN=$(cat "$SESS_AUTO_RESTART/token")
[ ! -e "$SESS_AUTO_RESTART/restore.json" ] \
  || fail "auto-save restart setup unexpectedly had restore.json"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test TRICH_NATIVE_TIMING=1 timeout 30 "$LAUNCHER" \
  --restart --runtime "$SESS_AUTO_RESTART" --work "$WORK_AUTO_RESTART" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_VERIFY" \
  >"$TMP/auto-restart.out" 2>"$TMP/auto-restart.err" || {
  cat "$TMP/auto-restart.out" "$TMP/auto-restart.err" >&2 || true
  fail "auto-save restart failed"
}
for stage in restart_stop service_ready host_spawn; do
  grep -q "^trich: timing stage=$stage " "$TMP/auto-restart.err" \
    || { cat "$TMP/auto-restart.err" >&2 || true; fail "restart timing stage $stage missing"; }
done
for stage in restart_stop service_ready; do
  stage_delta=$(sed -n "s/^trich: timing stage=$stage ms=[0-9.]* delta=\\([0-9.]*\\).*/\\1/p" \
    "$TMP/auto-restart.err" | head -n 1)
  awk -v d="$stage_delta" 'BEGIN { exit !(d >= 0 && d < 500) }' \
    || fail "restart stage $stage too slow (${stage_delta}ms)"
done
AUTO_RESTART_NEW_PID=$(cat "$SESS_AUTO_RESTART/service.pid")
[ "$AUTO_RESTART_NEW_PID" != "$AUTO_RESTART_PID" ] \
  || fail "auto-save restart kept old pid"
wait_process_dead "$AUTO_RESTART_PID" || fail "auto-save restart old pid alive"
kill -0 "$AUTO_RESTART_NEW_PID" 2>/dev/null \
  || fail "auto-save restart new service not alive"
grep -q '^trich: auto-saved restore path=.* bytes=[0-9][0-9]* buffers=[0-9][0-9]* views=[0-9][0-9]*$' \
  "$TMP/auto-restart.err" || {
  cat "$TMP/auto-restart.err" >&2 || true
  fail "restart auto-save summary missing fields"
}
[ "$(grep -c '^trich: auto-saved restore ' "$TMP/auto-restart.err")" -eq 1 ] \
  || fail "restart auto-save summary not printed once"
grep -Fq "path=$SESS_AUTO_RESTART/restore.json" "$TMP/auto-restart.err" \
  || fail "restart auto-save summary missing restore path"
grep -q "^trich: stopped pid=$AUTO_RESTART_PID " "$TMP/auto-restart.err" \
  || fail "restart auto-save stop notice missing"
grep -q "^trich: started service pid=$AUTO_RESTART_NEW_PID " "$TMP/auto-restart.err" \
  || fail "restart auto-save start notice missing"
grep -q '^info script_step .*command=focus a.txt .*panes=2 views=[23] .*response_ok=1 ' \
  "$TMP/auto-restart.out" || {
  cat "$TMP/auto-restart.out" >&2 || true
  fail "restart did not restore split layout/views for host script"
}
check_restore_file "$SESS_AUTO_RESTART/restore.json" "$AUTO_RESTART_TOKEN"
check_restore_split_edits "$SESS_AUTO_RESTART/restore.json" "$AUTO_RESTART_TOKEN"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_AUTO_RESTART" --json \
  >"$TMP/auto-restart-status.out" 2>"$TMP/auto-restart-status.err" \
  || fail "auto-save restart status --json failed"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.running !== true) { console.error("not running"); process.exit(1) }
if (JSON.stringify(j).includes(process.argv[2])) {
  console.error("token leaked"); process.exit(1)
}
' "$TMP/auto-restart-status.out" "$AUTO_RESTART_TOKEN" \
  || fail "auto-save restart status invalid"
AUTO_RESTART_STATUS=$(env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 \
  "$HERE/trich-session" --runtime "$SESS_AUTO_RESTART" --json status) \
  || fail "sibling trich-session status after auto-save restart failed"
node -e '
const fs = require("fs")
const j = JSON.parse(process.argv[1])
if (j.ok !== true || j.restore_loaded !== true) {
  console.error("restore_loaded mismatch: " + process.argv[1]); process.exit(1)
}
' "$AUTO_RESTART_STATUS" || fail "restarted service did not load restored layout"
pass "restart auto-saves restore, reloads split layout, saves once"

# 28. Single save per restart: the launcher uses the in-process socket
#     restore-save fast path (no sibling trich-session spawn) for a verified
#     live restart, with exactly one save summary.
SB_AUTO_COUNT="$TMP/sandbox-auto-count"
mkdir -p "$SB_AUTO_COUNT/bin"
copy_launcher "$SB_AUTO_COUNT/bin/trich"
cp "$HERE/trich-profile.mjs" "$SB_AUTO_COUNT/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$SB_AUTO_COUNT/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$SB_AUTO_COUNT/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$SB_AUTO_COUNT/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$SB_AUTO_COUNT/bin/trich-init.mjs"
chmod +x "$SB_AUTO_COUNT/bin/trich"
install_sandbox_service "$SB_AUTO_COUNT"
ln -s "$REPO_ROOT/host-wayland" "$SB_AUTO_COUNT/host-wayland"
cat >"$SB_AUTO_COUNT/bin/trich-session" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >>"$TRICH_AUTO_WRAPPER_LOG"
exec "$TRICH_AUTO_REAL_SESSION" "$@"
EOF
chmod +x "$SB_AUTO_COUNT/bin/trich-session"
SESS_AUTO_COUNT="$TMP/sess-auto-count"
SESSIONS+=("$SESS_AUTO_COUNT")
WORK_AUTO_COUNT="$TMP/work-auto-count"
mkdir -p "$WORK_AUTO_COUNT"
printf 'alpha\n' >"$WORK_AUTO_COUNT/a.txt"
printf 'base-b\n' >"$WORK_AUTO_COUNT/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_AUTO_COUNT" --work "$WORK_AUTO_COUNT" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/auto-count-launch.out" 2>"$TMP/auto-count-launch.err" || fail "single-save setup launch failed"
AUTO_COUNT_PID=$(cat "$SESS_AUTO_COUNT/service.pid")
AUTO_COUNT_TOKEN=$(cat "$SESS_AUTO_COUNT/token")
AUTO_COUNT_LOG="$TMP/auto-count-calls.log"
rm -f "$AUTO_COUNT_LOG"
TRICH_AUTO_WRAPPER_LOG="$AUTO_COUNT_LOG" \
TRICH_AUTO_REAL_SESSION="$HERE/trich-session" \
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$SB_AUTO_COUNT/bin/trich" \
  --restart --runtime "$SESS_AUTO_COUNT" --work "$WORK_AUTO_COUNT" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_VERIFY" \
  >"$TMP/auto-count-restart.out" 2>"$TMP/auto-count-restart.err" || {
  cat "$TMP/auto-count-restart.out" "$TMP/auto-count-restart.err" >&2 || true
  fail "single-save sandbox restart failed"
}
[ ! -e "$AUTO_COUNT_LOG" ] \
  || fail "restart spawned sibling trich-session instead of in-process save"
[ "$(grep -c '^trich: auto-saved restore ' "$TMP/auto-count-restart.err")" -eq 1 ] \
  || fail "single-save restart summary count != 1"
AUTO_COUNT_NEW_PID=$(cat "$SESS_AUTO_COUNT/service.pid")
[ "$AUTO_COUNT_NEW_PID" != "$AUTO_COUNT_PID" ] || fail "single-save restart kept old pid"
wait_process_dead "$AUTO_COUNT_PID" || fail "single-save restart old pid alive"
check_restore_file "$SESS_AUTO_COUNT/restore.json" "$AUTO_COUNT_TOKEN"
pass "restart auto-save uses in-process save exactly once per restart"

# 29. --no-restore-save skips save for stop/restart, preserves sentinel restore
#     files, and is a no-op for launch/status.
SESS_AUTO_SKIP="$TMP/sess-auto-skip"
SESSIONS+=("$SESS_AUTO_SKIP")
WORK_AUTO_SKIP="$TMP/work-auto-skip"
mkdir -p "$WORK_AUTO_SKIP"
printf 'skip-work\n' >"$WORK_AUTO_SKIP/s.txt"
RESTORE_AUTO_SKIP="$TMP/auto-skip-custom-restore.json"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --no-restore-save --runtime "$SESS_AUTO_SKIP" --work "$WORK_AUTO_SKIP" \
  --restore-file "$RESTORE_AUTO_SKIP" --no-build --exit-after-ready \
  --width 420 --height 200 \
  >"$TMP/auto-skip-launch.out" 2>"$TMP/auto-skip-launch.err" || fail "--no-restore-save launch failed"
AUTO_SKIP_PID=$(cat "$SESS_AUTO_SKIP/service.pid")
AUTO_SKIP_TOKEN=$(cat "$SESS_AUTO_SKIP/token")
printf 'auto-skip-sentinel\n' >"$RESTORE_AUTO_SKIP"
chmod 600 "$RESTORE_AUTO_SKIP"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --restart --no-restore-save --runtime "$SESS_AUTO_SKIP" \
  --work "$WORK_AUTO_SKIP" --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/auto-skip-restart.out" 2>"$TMP/auto-skip-restart.err" || fail "--no-restore-save restart failed"
AUTO_SKIP_NEW_PID=$(cat "$SESS_AUTO_SKIP/service.pid")
[ "$AUTO_SKIP_NEW_PID" != "$AUTO_SKIP_PID" ] || fail "--no-restore-save restart kept pid"
wait_process_dead "$AUTO_SKIP_PID" || fail "--no-restore-save restart old pid alive"
[ "$(cat "$RESTORE_AUTO_SKIP")" = "auto-skip-sentinel" ] \
  || fail "--no-restore-save restart changed custom restore sentinel"
if grep -q 'auto-saved restore' "$TMP/auto-skip-restart.out" "$TMP/auto-skip-restart.err"; then
  fail "--no-restore-save restart still auto-saved"
fi
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --no-restore-save --runtime "$SESS_AUTO_SKIP" --json \
  >"$TMP/auto-skip-status.out" 2>"$TMP/auto-skip-status.err" \
  || fail "--no-restore-save status no-op failed"
grep -q '"running": true' "$TMP/auto-skip-status.out" \
  || fail "--no-restore-save status not running"
printf 'auto-skip-stop-sentinel\n' >"$SESS_AUTO_SKIP/restore.json"
chmod 600 "$SESS_AUTO_SKIP/restore.json"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$LAUNCHER" stop \
  --no-restore-save --runtime "$SESS_AUTO_SKIP" \
  >"$TMP/auto-skip-stop.out" 2>"$TMP/auto-skip-stop.err" \
  || fail "--no-restore-save stop failed"
wait_process_dead "$AUTO_SKIP_NEW_PID" || fail "--no-restore-save stop service alive"
[ "$(cat "$SESS_AUTO_SKIP/restore.json")" = "auto-skip-stop-sentinel" ] \
  || fail "--no-restore-save stop changed default restore sentinel"
if grep -q 'auto-saved restore' "$TMP/auto-skip-stop.out" "$TMP/auto-skip-stop.err"; then
  fail "--no-restore-save stop still auto-saved"
fi
pass "--no-restore-save skips save, preserves sentinels, no-op for launch/status"

# 30. Restart save failure aborts before stopping (pid/socket/token intact,
#     nonzero exit with --no-restore-save hint); stop save failure warns and
#     still performs the verified stop.
SESS_AUTO_FAIL="$TMP/sess-auto-fail"
SESSIONS+=("$SESS_AUTO_FAIL")
WORK_AUTO_FAIL="$TMP/work-auto-fail"
mkdir -p "$WORK_AUTO_FAIL"
printf 'fail-work\n' >"$WORK_AUTO_FAIL/f.txt"
BAD_RESTORE="/proc/trich-auto-fail-$$.json"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_AUTO_FAIL" --work "$WORK_AUTO_FAIL" \
  --restore-file "$BAD_RESTORE" --no-build --exit-after-ready \
  --width 420 --height 200 \
  >"$TMP/auto-fail-launch.out" 2>"$TMP/auto-fail-launch.err" || {
  cat "$TMP/auto-fail-launch.out" "$TMP/auto-fail-launch.err" >&2 || true
  fail "save-failure setup launch failed"
}
AUTO_FAIL_PID=$(cat "$SESS_AUTO_FAIL/service.pid")
AUTO_FAIL_TOKEN=$(cat "$SESS_AUTO_FAIL/token")
AUTO_FAIL_SOCK_INO=$(stat -c %i "$SESS_AUTO_FAIL/context.sock")
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 "$LAUNCHER" \
  --restart --runtime "$SESS_AUTO_FAIL" --work "$WORK_AUTO_FAIL" \
  --restore-file "$BAD_RESTORE" --no-build --exit-after-ready \
  >"$TMP/auto-fail-restart.out" 2>"$TMP/auto-fail-restart.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "restart with save failure unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "restart save failure timed out"
grep -q 'auto-save failed' "$TMP/auto-fail-restart.err" \
  || { cat "$TMP/auto-fail-restart.err" >&2 || true; fail "restart save failure message missing"; }
grep -q -- '--no-restore-save' "$TMP/auto-fail-restart.err" \
  || fail "restart save failure missing --no-restore-save hint"
if grep -q '^trich: stopped pid=' "$TMP/auto-fail-restart.err"; then
  fail "restart save failure still stopped service"
fi
if grep -q '^stage ready ' "$TMP/auto-fail-restart.out"; then
  fail "restart save failure started host"
fi
[ "$(cat "$SESS_AUTO_FAIL/service.pid")" = "$AUTO_FAIL_PID" ] \
  || fail "restart save failure changed pid file"
kill -0 "$AUTO_FAIL_PID" 2>/dev/null || fail "restart save failure killed service pid"
[ "$(cat "$SESS_AUTO_FAIL/token")" = "$AUTO_FAIL_TOKEN" ] \
  || fail "restart save failure changed token"
[ -S "$SESS_AUTO_FAIL/context.sock" ] || fail "restart save failure removed socket"
[ "$(stat -c %i "$SESS_AUTO_FAIL/context.sock")" = "$AUTO_FAIL_SOCK_INO" ] \
  || fail "restart save failure replaced socket"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_AUTO_FAIL" --json >"$TMP/auto-fail-status.out" 2>"$TMP/auto-fail-status.err" \
  || fail "status after aborted restart failed"
grep -q '"running": true' "$TMP/auto-fail-status.out" \
  || fail "service not running after aborted restart"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$LAUNCHER" stop \
  --runtime "$SESS_AUTO_FAIL" >"$TMP/auto-fail-stop.out" 2>"$TMP/auto-fail-stop.err" \
  || { cat "$TMP/auto-fail-stop.out" "$TMP/auto-fail-stop.err" >&2 || true; fail "stop save failure did not stop"; }
grep -q "^stopped pid=$AUTO_FAIL_PID " "$TMP/auto-fail-stop.out" \
  || fail "stop save failure missing stopped notice"
grep -q 'warning: restore auto-save failed' "$TMP/auto-fail-stop.err" \
  || { cat "$TMP/auto-fail-stop.err" >&2 || true; fail "stop save failure warning missing"; }
grep -q -- '--no-restore-save' "$TMP/auto-fail-stop.err" \
  || fail "stop save failure warning missing --no-restore-save hint"
wait_process_dead "$AUTO_FAIL_PID" || fail "stop save failure service still alive"
for f in context.sock token service.pid service.argv; do
  [ ! -e "$SESS_AUTO_FAIL/$f" ] || fail "stop save failure left $f"
done
pass "restart save failure aborts intact; stop save failure warns and stops"

# 31. Internal fallback when sibling trich-session is absent (stop) or unusable
#     (restart): same restore-save interface, token read only in memory.
SB_AUTO_NOSIB="$TMP/sandbox-auto-nosib"
mkdir -p "$SB_AUTO_NOSIB/bin"
copy_launcher "$SB_AUTO_NOSIB/bin/trich"
cp "$HERE/trich-profile.mjs" "$SB_AUTO_NOSIB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$SB_AUTO_NOSIB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$SB_AUTO_NOSIB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$SB_AUTO_NOSIB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$SB_AUTO_NOSIB/bin/trich-init.mjs"
chmod +x "$SB_AUTO_NOSIB/bin/trich"
install_sandbox_service "$SB_AUTO_NOSIB"
ln -s "$REPO_ROOT/host-wayland" "$SB_AUTO_NOSIB/host-wayland"
SESS_AUTO_FB1="$TMP/sess-auto-fb1"
SESSIONS+=("$SESS_AUTO_FB1")
WORK_AUTO_FB1="$TMP/work-auto-fb1"
mkdir -p "$WORK_AUTO_FB1"
printf 'alpha\n' >"$WORK_AUTO_FB1/a.txt"
printf 'base-b\n' >"$WORK_AUTO_FB1/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$SB_AUTO_NOSIB/bin/trich" \
  --runtime "$SESS_AUTO_FB1" --work "$WORK_AUTO_FB1" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/auto-fb1-launch.out" 2>"$TMP/auto-fb1-launch.err" || {
  cat "$TMP/auto-fb1-launch.out" "$TMP/auto-fb1-launch.err" >&2 || true
  fail "fallback absent-sibling launch failed"
}
AUTO_FB1_PID=$(cat "$SESS_AUTO_FB1/service.pid")
AUTO_FB1_TOKEN=$(cat "$SESS_AUTO_FB1/token")
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 \
  "$SB_AUTO_NOSIB/bin/trich" stop --runtime "$SESS_AUTO_FB1" \
  >"$TMP/auto-fb1-stop.out" 2>"$TMP/auto-fb1-stop.err" || {
  cat "$TMP/auto-fb1-stop.out" "$TMP/auto-fb1-stop.err" >&2 || true
  fail "fallback absent-sibling stop failed"
}
grep -q '^auto-saved restore path=.* bytes=[0-9][0-9]* buffers=[0-9][0-9]* views=[0-9][0-9]*$' \
  "$TMP/auto-fb1-stop.out" || fail "absent-sibling fallback summary missing"
wait_process_dead "$AUTO_FB1_PID" || fail "absent-sibling fallback service alive"
check_restore_file "$SESS_AUTO_FB1/restore.json" "$AUTO_FB1_TOKEN"
check_restore_split_edits "$SESS_AUTO_FB1/restore.json" "$AUTO_FB1_TOKEN"

SB_AUTO_BADSIB="$TMP/sandbox-auto-badsib"
mkdir -p "$SB_AUTO_BADSIB/bin"
copy_launcher "$SB_AUTO_BADSIB/bin/trich"
cp "$HERE/trich-profile.mjs" "$SB_AUTO_BADSIB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$SB_AUTO_BADSIB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$SB_AUTO_BADSIB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$SB_AUTO_BADSIB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$SB_AUTO_BADSIB/bin/trich-init.mjs"
chmod +x "$SB_AUTO_BADSIB/bin/trich"
install_sandbox_service "$SB_AUTO_BADSIB"
ln -s "$REPO_ROOT/host-wayland" "$SB_AUTO_BADSIB/host-wayland"
cat >"$SB_AUTO_BADSIB/bin/trich-session" <<'EOF'
#!/bin/sh
printf 'broken-sibling-not-json\n'
exit 7
EOF
chmod +x "$SB_AUTO_BADSIB/bin/trich-session"
SESS_AUTO_FB2="$TMP/sess-auto-fb2"
SESSIONS+=("$SESS_AUTO_FB2")
WORK_AUTO_FB2="$TMP/work-auto-fb2"
mkdir -p "$WORK_AUTO_FB2"
printf 'alpha\n' >"$WORK_AUTO_FB2/a.txt"
printf 'base-b\n' >"$WORK_AUTO_FB2/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$SB_AUTO_BADSIB/bin/trich" \
  --runtime "$SESS_AUTO_FB2" --work "$WORK_AUTO_FB2" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/auto-fb2-launch.out" 2>"$TMP/auto-fb2-launch.err" || {
  cat "$TMP/auto-fb2-launch.out" "$TMP/auto-fb2-launch.err" >&2 || true
  fail "fallback unusable-sibling launch failed"
}
AUTO_FB2_PID=$(cat "$SESS_AUTO_FB2/service.pid")
AUTO_FB2_TOKEN=$(cat "$SESS_AUTO_FB2/token")
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$SB_AUTO_BADSIB/bin/trich" \
  --restart --runtime "$SESS_AUTO_FB2" --work "$WORK_AUTO_FB2" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_VERIFY" \
  >"$TMP/auto-fb2-restart.out" 2>"$TMP/auto-fb2-restart.err" || {
  cat "$TMP/auto-fb2-restart.out" "$TMP/auto-fb2-restart.err" >&2 || true
  fail "fallback unusable-sibling restart failed"
}
AUTO_FB2_NEW_PID=$(cat "$SESS_AUTO_FB2/service.pid")
[ "$AUTO_FB2_NEW_PID" != "$AUTO_FB2_PID" ] || fail "fallback restart kept old pid"
wait_process_dead "$AUTO_FB2_PID" || fail "fallback restart old pid alive"
grep -q '^trich: auto-saved restore path=.* bytes=[0-9][0-9]* buffers=[0-9][0-9]* views=[0-9][0-9]*$' \
  "$TMP/auto-fb2-restart.err" || fail "unusable-sibling fallback summary missing"
grep -q '^info script_step .*command=focus a.txt .*panes=2 views=[23] .*response_ok=1 ' \
  "$TMP/auto-fb2-restart.out" || {
  cat "$TMP/auto-fb2-restart.out" >&2 || true
  fail "fallback restart did not restore split layout"
}
check_restore_file "$SESS_AUTO_FB2/restore.json" "$AUTO_FB2_TOKEN"
check_restore_split_edits "$SESS_AUTO_FB2/restore.json" "$AUTO_FB2_TOKEN"
pass "fallback restore-save works when sibling absent/unusable"

# 32. Token sentinels absent from every new output, restore file, service log,
#     and service.argv entry.
AUTO_TOKENS=(
  "$AUTO_STOP_TOKEN" "$AUTO_RESTART_TOKEN" "$AUTO_COUNT_TOKEN"
  "$AUTO_SKIP_TOKEN" "$AUTO_FAIL_TOKEN" "$AUTO_FB1_TOKEN" "$AUTO_FB2_TOKEN"
)
AUTO_CHECK_FILES=(
  "$TMP/auto-stop-launch.out" "$TMP/auto-stop-launch.err"
  "$TMP/auto-stop-stop.out" "$TMP/auto-stop-stop.err"
  "$TMP/auto-restart-launch.out" "$TMP/auto-restart-launch.err"
  "$TMP/auto-restart.out" "$TMP/auto-restart.err"
  "$TMP/auto-restart-status.out" "$TMP/auto-restart-status.err"
  "$TMP/auto-count-launch.out" "$TMP/auto-count-launch.err"
  "$TMP/auto-count-restart.out" "$TMP/auto-count-restart.err"
  "$TMP/auto-skip-launch.out" "$TMP/auto-skip-launch.err"
  "$TMP/auto-skip-restart.out" "$TMP/auto-skip-restart.err"
  "$TMP/auto-skip-status.out" "$TMP/auto-skip-status.err"
  "$TMP/auto-skip-stop.out" "$TMP/auto-skip-stop.err"
  "$TMP/auto-fail-launch.out" "$TMP/auto-fail-launch.err"
  "$TMP/auto-fail-restart.out" "$TMP/auto-fail-restart.err"
  "$TMP/auto-fail-status.out" "$TMP/auto-fail-status.err"
  "$TMP/auto-fail-stop.out" "$TMP/auto-fail-stop.err"
  "$TMP/auto-fb1-launch.out" "$TMP/auto-fb1-launch.err"
  "$TMP/auto-fb1-stop.out" "$TMP/auto-fb1-stop.err"
  "$TMP/auto-fb2-launch.out" "$TMP/auto-fb2-launch.err"
  "$TMP/auto-fb2-restart.out" "$TMP/auto-fb2-restart.err"
  "$SESS_AUTO_STOP/restore.json" "$SESS_AUTO_RESTART/restore.json"
  "$SESS_AUTO_COUNT/restore.json" "$SESS_AUTO_FB1/restore.json"
  "$SESS_AUTO_FB2/restore.json" "$RESTORE_AUTO_SKIP"
  "$SESS_AUTO_SKIP/restore.json"
)
for d in "$TMP"/sess-auto-*; do
  [ -d "$d" ] || continue
  for f in service.log service.argv; do
    [ -e "$d/$f" ] && AUTO_CHECK_FILES+=("$d/$f")
  done
done
for tok in "${AUTO_TOKENS[@]}"; do
  [ -n "$tok" ] || continue
  for f in "${AUTO_CHECK_FILES[@]}"; do
    [ -e "$f" ] || continue
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "auto restore-save token sentinel leaked into $f"
    fi
  done
done
pass "auto restore-save token sentinels absent everywhere"

# 33-37 use a writable sandbox copy of launcher/wrapper/sources/binary so the
# service binary mtime can be advanced without touching the worktree binaries.
UP_SB="$TMP/sandbox-upgrade"
UP_LAUNCHER="$UP_SB/bin/trich"
UP_BIN="$UP_SB/logic-go/.build/trich-service"
mkdir -p "$UP_SB/bin" "$UP_SB/logic-go/.build"
copy_launcher "$UP_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$UP_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$UP_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$UP_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$UP_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$UP_SB/bin/trich-init.mjs"
chmod +x "$UP_LAUNCHER"
cp "$HERE/trich-session" "$UP_SB/bin/trich-session"
chmod +x "$UP_SB/bin/trich-session"
cp "$HERE/trich-session.mjs" "$UP_SB/bin/trich-session.mjs"
cp "$WRAPPER" "$UP_SB/logic-go/trich-service"
cp "$REPO_ROOT/logic-go/go.mod" "$UP_SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$UP_SB/logic-go/Makefile"
copy_logic_go_sources "$UP_SB/logic-go"
cp "$REPO_ROOT/logic-go/.build/trich-service" "$UP_BIN"
chmod +x "$UP_BIN"
touch "$UP_BIN"
ln -s "$REPO_ROOT/host-wayland" "$UP_SB/host-wayland"

# 33. Healthy compatible stale service: plain launch auto-saves restore, stops
#     old verified pid, starts current binary, restores layout/edits, attaches;
#     second launch immediately reuses fresh service without restarting.
SESS_UP="$TMP/sess-upgrade"
SESSIONS+=("$SESS_UP")
WORK_UP="$TMP/work-upgrade"
mkdir -p "$WORK_UP"
printf 'alpha\n' >"$WORK_UP/a.txt"
printf 'base-b\n' >"$WORK_UP/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_UP" --work "$WORK_UP" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/upgrade-start.out" 2>"$TMP/upgrade-start.err" || {
  cat "$TMP/upgrade-start.out" "$TMP/upgrade-start.err" >&2 || true
  fail "stale upgrade setup launch failed"
}
UP_PID=$(cat "$SESS_UP/service.pid")
UP_TOKEN=$(cat "$SESS_UP/token")
[ ! -e "$SESS_UP/restore.json" ] || fail "stale upgrade setup unexpectedly had restore.json"
sleep 0.05
touch "$UP_BIN"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_UP" --work "$WORK_UP" --no-build \
  --exit-after-ready --width 640 --height 240 --script "$AUTO_SCRIPT_VERIFY" \
  >"$TMP/upgrade-run.out" 2>"$TMP/upgrade-run.err" || {
  cat "$TMP/upgrade-run.out" "$TMP/upgrade-run.err" >&2 || true
  fail "healthy stale auto-upgrade launch failed"
}
UP_NEW_PID=$(cat "$SESS_UP/service.pid")
UP_NEW_TOKEN=$(cat "$SESS_UP/token")
[ "$UP_NEW_PID" != "$UP_PID" ] || fail "stale auto-upgrade kept old service pid"
wait_process_dead "$UP_PID" || fail "stale auto-upgrade old pid still alive"
kill -0 "$UP_NEW_PID" 2>/dev/null || fail "stale auto-upgrade new service not alive"
grep -q "^trich: auto-upgrade stale service pid=$UP_PID " "$TMP/upgrade-run.err" \
  || { cat "$TMP/upgrade-run.err" >&2 || true; fail "stale auto-upgrade message missing"; }
grep -q 'reason=' "$TMP/upgrade-run.err" || fail "stale auto-upgrade structured reason missing"
grep -Fq "binary=$UP_BIN" "$TMP/upgrade-run.err" \
  || fail "stale auto-upgrade message missing current binary path"
grep -q '^trich: auto-saved restore path=.* bytes=[0-9][0-9]* buffers=[0-9][0-9]* views=[0-9][0-9]*$' \
  "$TMP/upgrade-run.err" || fail "stale auto-upgrade auto-save summary missing"
grep -q "^trich: stopped pid=$UP_PID " "$TMP/upgrade-run.err" \
  || fail "stale auto-upgrade stop notice missing"
grep -q "^trich: started service pid=$UP_NEW_PID " "$TMP/upgrade-run.err" \
  || fail "stale auto-upgrade start notice missing"
grep -q '^stage ready ' "$TMP/upgrade-run.err" || fail "stale auto-upgrade host not ready"
grep -q '^info script_step .*command=focus a.txt .*panes=2 views=[23] .*response_ok=1 ' \
  "$TMP/upgrade-run.out" || {
  cat "$TMP/upgrade-run.out" >&2 || true
  fail "stale auto-upgrade did not restore split layout/views"
}
[ "$UP_NEW_TOKEN" != "$UP_TOKEN" ] || fail "stale auto-upgrade reused old token"
check_restore_file "$SESS_UP/restore.json" "$UP_TOKEN"
check_restore_split_edits "$SESS_UP/restore.json" "$UP_TOKEN"

XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_UP" --work "$WORK_UP" --no-build \
  --exit-after-ready --width 640 --height 240 \
  >"$TMP/upgrade-reuse.out" 2>"$TMP/upgrade-reuse.err" || {
  cat "$TMP/upgrade-reuse.out" "$TMP/upgrade-reuse.err" >&2 || true
  fail "second launch after stale auto-upgrade failed"
}
grep -q "^trich: reusing service pid=$UP_NEW_PID " "$TMP/upgrade-reuse.err" \
  || { cat "$TMP/upgrade-reuse.err" >&2 || true; fail "second launch did not reuse fresh service"; }
[ "$(cat "$SESS_UP/service.pid")" = "$UP_NEW_PID" ] \
  || fail "second launch replaced fresh service pid"
kill -0 "$UP_NEW_PID" 2>/dev/null || fail "second launch killed fresh service"
if grep -q 'auto-upgrade\|^trich: stopped pid=\|^trich: started service' \
  "$TMP/upgrade-reuse.err"; then
  fail "second launch restarted fresh service"
fi
grep -q '^stage ready ' "$TMP/upgrade-reuse.err" \
  || fail "second launch host not ready"
pass "healthy stale service auto-upgrades with restore, fresh second launch reuses"

# 34. Stale healthy service with save failure aborts before stopping the old
#     service; --no-restore-save skips saving and upgrades.
SESS_UP_FAIL="$TMP/sess-upgrade-fail"
SESSIONS+=("$SESS_UP_FAIL")
WORK_UP_FAIL="$TMP/work-upgrade-fail"
mkdir -p "$WORK_UP_FAIL"
printf 'upgrade-fail\n' >"$WORK_UP_FAIL/f.txt"
BAD_UP_RESTORE="/proc/trich-upgrade-fail-$$.json"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_UP_FAIL" --work "$WORK_UP_FAIL" \
  --restore-file "$BAD_UP_RESTORE" --no-build --exit-after-ready \
  --width 420 --height 200 \
  >"$TMP/upfail-start.out" 2>"$TMP/upfail-start.err" || fail "upgrade-fail setup launch failed"
UP_FAIL_PID=$(cat "$SESS_UP_FAIL/service.pid")
UP_FAIL_TOKEN=$(cat "$SESS_UP_FAIL/token")
UP_FAIL_ARGV=$(cat "$SESS_UP_FAIL/service.argv")
UP_FAIL_SOCK_INO=$(stat -c %i "$SESS_UP_FAIL/context.sock")
sleep 0.05
touch "$UP_BIN"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 20 "$UP_LAUNCHER" --runtime "$SESS_UP_FAIL" --work "$WORK_UP_FAIL" \
  --restore-file "$BAD_UP_RESTORE" --no-build --exit-after-ready \
  >"$TMP/upfail-abort.out" 2>"$TMP/upfail-abort.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "stale auto-upgrade with save failure unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "stale auto-upgrade save failure timed out"
grep -q 'auto-save failed' "$TMP/upfail-abort.err" \
  || { cat "$TMP/upfail-abort.err" >&2 || true; fail "stale auto-upgrade save failure message missing"; }
grep -q -- '--no-restore-save' "$TMP/upfail-abort.err" \
  || fail "stale auto-upgrade save failure missing --no-restore-save hint"
if grep -q '^trich: stopped pid=' "$TMP/upfail-abort.err"; then
  fail "stale auto-upgrade save failure still stopped service"
fi
if grep -q '^stage ready ' "$TMP/upfail-abort.out"; then
  fail "stale auto-upgrade save failure started host"
fi
[ "$(cat "$SESS_UP_FAIL/service.pid")" = "$UP_FAIL_PID" ] \
  || fail "stale save failure changed pid file"
kill -0 "$UP_FAIL_PID" 2>/dev/null || fail "stale save failure killed service pid"
[ "$(cat "$SESS_UP_FAIL/token")" = "$UP_FAIL_TOKEN" ] \
  || fail "stale save failure changed token"
[ "$(cat "$SESS_UP_FAIL/service.argv")" = "$UP_FAIL_ARGV" ] \
  || fail "stale save failure changed argv"
[ -S "$SESS_UP_FAIL/context.sock" ] || fail "stale save failure removed socket"
[ "$(stat -c %i "$SESS_UP_FAIL/context.sock")" = "$UP_FAIL_SOCK_INO" ] \
  || fail "stale save failure replaced socket"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$UP_LAUNCHER" status \
  --runtime "$SESS_UP_FAIL" --json >"$TMP/upfail-status.out" 2>"$TMP/upfail-status.err" \
  || fail "status after aborted stale upgrade failed"
grep -q '"running": true' "$TMP/upfail-status.out" \
  || fail "service not running after aborted stale upgrade"

XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --no-restore-save --runtime "$SESS_UP_FAIL" \
  --work "$WORK_UP_FAIL" --restore-file "$BAD_UP_RESTORE" --no-build \
  --exit-after-ready --width 420 --height 200 \
  >"$TMP/upfail-nosave.out" 2>"$TMP/upfail-nosave.err" || {
  cat "$TMP/upfail-nosave.out" "$TMP/upfail-nosave.err" >&2 || true
  fail "stale auto-upgrade --no-restore-save failed"
}
UP_FAIL_NEW_PID=$(cat "$SESS_UP_FAIL/service.pid")
UP_FAIL_NEW_TOKEN=$(cat "$SESS_UP_FAIL/token")
[ "$UP_FAIL_NEW_PID" != "$UP_FAIL_PID" ] || fail "stale --no-restore-save kept old pid"
wait_process_dead "$UP_FAIL_PID" || fail "stale --no-restore-save old pid alive"
kill -0 "$UP_FAIL_NEW_PID" 2>/dev/null || fail "stale --no-restore-save new service not alive"
grep -q "^trich: auto-upgrade stale service pid=$UP_FAIL_PID " "$TMP/upfail-nosave.err" \
  || fail "stale --no-restore-save auto-upgrade message missing"
grep -q '^stage ready ' "$TMP/upfail-nosave.err" \
  || fail "stale --no-restore-save host not ready"
if grep -q 'auto-saved restore\|restore auto-save failed' "$TMP/upfail-nosave.err"; then
  fail "stale --no-restore-save still attempted restore save"
fi
[ ! -e "$BAD_UP_RESTORE" ] || fail "stale --no-restore-save created restore file"
[ "$UP_FAIL_NEW_TOKEN" != "$UP_FAIL_TOKEN" ] || fail "stale --no-restore-save reused token"
pass "stale save failure aborts intact; --no-restore-save upgrades without saving"

# 35. Option mismatch still refuses exit 2 and leaves a stale service
#     alive/untouched without auto-upgrade or restore save (launch cwd is not identity).
sleep 0.05
touch "$UP_BIN"
UP_MIS_BEFORE_FILES=$(cd "$SESS_UP_FAIL" && ls -1A | sort | tr '\n' ' ')
UP_MIS_PID=$(cat "$SESS_UP_FAIL/service.pid")
UP_MIS_TOKEN=$(cat "$SESS_UP_FAIL/token")
UP_MIS_ARGV=$(cat "$SESS_UP_FAIL/service.argv")
UP_MIS_SOCK_INO=$(stat -c %i "$SESS_UP_FAIL/context.sock")
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 10 "$UP_LAUNCHER" --runtime "$SESS_UP_FAIL" --work "$WORK_UP_FAIL" \
  --restore-file "$BAD_UP_RESTORE" --context-id ctx-other --no-build \
  --exit-after-ready >"$TMP/up-mismatch-opt.out" 2>"$TMP/up-mismatch-opt.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  cat "$TMP/up-mismatch-opt.out" "$TMP/up-mismatch-opt.err" >&2 || true
  fail "stale option mismatch exit $rc != 2"
}
grep -q -- '--context-id' "$TMP/up-mismatch-opt.err" \
  || fail "stale option mismatch message missing option name"
if grep -q 'auto-upgrade\|auto-saved restore\|^trich: stopped pid=\|^stage ready ' \
  "$TMP/up-mismatch-opt.out" "$TMP/up-mismatch-opt.err"; then
  fail "stale option mismatch upgraded/stopped/attached service"
fi
[ "$(cat "$SESS_UP_FAIL/service.pid")" = "$UP_MIS_PID" ] || fail "stale option mismatch changed pid"
kill -0 "$UP_MIS_PID" 2>/dev/null || fail "stale option mismatch killed service"
UP_MIS_AFTER_FILES=$(cd "$SESS_UP_FAIL" && ls -1A | sort | tr '\n' ' ')
[ "$UP_MIS_AFTER_FILES" = "$UP_MIS_BEFORE_FILES" ] \
  || fail "stale mismatch changed runtime files"
pass "stale service option mismatch refuses exit 2, service left alive/untouched"

# 36. Verified wedged service (SIGSTOP) plain launch auto-recovers: bounded save
#     failure warning, stop SIGTERM/SIGKILL, clean old socket/token, new healthy
#     service starts and host attaches without hang.
SESS_WEDGE_AUTO="$TMP/sess-wedge-auto"
SESSIONS+=("$SESS_WEDGE_AUTO")
WORK_WEDGE_AUTO="$TMP/work-wedge-auto"
mkdir -p "$WORK_WEDGE_AUTO"
printf 'alpha\n' >"$WORK_WEDGE_AUTO/a.txt"
printf 'base-b\n' >"$WORK_WEDGE_AUTO/b.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_WEDGE_AUTO" --work "$WORK_WEDGE_AUTO" \
  --no-build --exit-after-ready --width 640 --height 240 \
  --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/wedge-auto-start.out" 2>"$TMP/wedge-auto-start.err" || {
  cat "$TMP/wedge-auto-start.out" "$TMP/wedge-auto-start.err" >&2 || true
  fail "wedged auto-recover setup launch failed"
}
WEDGE_AUTO_PID=$(cat "$SESS_WEDGE_AUTO/service.pid")
WEDGE_AUTO_TOKEN=$(cat "$SESS_WEDGE_AUTO/token")
WEDGE_AUTO_SOCK_ID=$(stat -c '%i:%y' "$SESS_WEDGE_AUTO/context.sock")
kill -STOP "$WEDGE_AUTO_PID" 2>/dev/null || fail "could not SIGSTOP auto-recover service pid"
i=0
while [ "$(awk '{print $3}' "/proc/$WEDGE_AUTO_PID/stat" 2>/dev/null || true)" != "T" ] \
      && [ "$i" -lt 50 ]; do
  sleep 0.05
  i=$((i + 1))
done
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_WEDGE_AUTO" --work "$WORK_WEDGE_AUTO" \
  --no-build --exit-after-ready --width 640 --height 240 \
  >"$TMP/wedge-auto-run.out" 2>"$TMP/wedge-auto-run.err" || {
  cat "$TMP/wedge-auto-run.out" "$TMP/wedge-auto-run.err" >&2 || true
  fail "verified wedged plain launch auto-recover failed"
}
WEDGE_AUTO_NEW_PID=$(cat "$SESS_WEDGE_AUTO/service.pid")
WEDGE_AUTO_NEW_TOKEN=$(cat "$SESS_WEDGE_AUTO/token")
[ "$WEDGE_AUTO_NEW_PID" != "$WEDGE_AUTO_PID" ] || fail "wedged auto-recover kept old pid"
wait_process_dead "$WEDGE_AUTO_PID" || fail "wedged auto-recover old pid alive"
kill -0 "$WEDGE_AUTO_NEW_PID" 2>/dev/null || fail "wedged auto-recover new service not alive"
grep -q "^trich: auto-recover wedged service pid=$WEDGE_AUTO_PID " \
  "$TMP/wedge-auto-run.err" || {
  cat "$TMP/wedge-auto-run.err" >&2 || true
  fail "wedged auto-recover message missing"
}
grep -q 'warning: restore auto-save failed' "$TMP/wedge-auto-run.err" \
  || { cat "$TMP/wedge-auto-run.err" >&2 || true; fail "wedged auto-recover save warning missing"; }
grep -q -- '--no-restore-save' "$TMP/wedge-auto-run.err" \
  || fail "wedged auto-recover save warning missing --no-restore-save hint"
grep -q "^trich: stopped pid=$WEDGE_AUTO_PID " "$TMP/wedge-auto-run.err" \
  || fail "wedged auto-recover stop notice missing"
grep -q "^trich: started service pid=$WEDGE_AUTO_NEW_PID " "$TMP/wedge-auto-run.err" \
  || fail "wedged auto-recover start notice missing"
grep -q '^stage ready ' "$TMP/wedge-auto-run.err" || fail "wedged auto-recover host not ready"
[ "$WEDGE_AUTO_NEW_TOKEN" != "$WEDGE_AUTO_TOKEN" ] || fail "wedged auto-recover reused token"
[ -S "$SESS_WEDGE_AUTO/context.sock" ] || fail "wedged auto-recover new socket missing"
[ "$(stat -c '%i:%y' "$SESS_WEDGE_AUTO/context.sock")" != "$WEDGE_AUTO_SOCK_ID" ] \
  || fail "wedged auto-recover did not replace socket"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$UP_LAUNCHER" status \
  --runtime "$SESS_WEDGE_AUTO" --json >"$TMP/wedge-auto-status.out" \
  2>"$TMP/wedge-auto-status.err" || fail "wedged auto-recover new service status failed"
grep -q '"running": true' "$TMP/wedge-auto-status.out" \
  || fail "wedged auto-recover new service not running"
pass "verified wedged service auto-recovers (bounded save warning, kill, fresh attach)"

# 37. Verified wedged service with --no-restore-save skips save and recovers.
WEDGE_NOSAVE_PID="$WEDGE_AUTO_NEW_PID"
WEDGE_NOSAVE_TOKEN="$WEDGE_AUTO_NEW_TOKEN"
kill -STOP "$WEDGE_NOSAVE_PID" 2>/dev/null || fail "could not SIGSTOP no-save service pid"
i=0
while [ "$(awk '{print $3}' "/proc/$WEDGE_NOSAVE_PID/stat" 2>/dev/null || true)" != "T" ] \
      && [ "$i" -lt 50 ]; do
  sleep 0.05
  i=$((i + 1))
done
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --no-restore-save --runtime "$SESS_WEDGE_AUTO" \
  --work "$WORK_WEDGE_AUTO" --no-build --exit-after-ready --width 640 --height 240 \
  >"$TMP/wedge-nosave-run.out" 2>"$TMP/wedge-nosave-run.err" || {
  cat "$TMP/wedge-nosave-run.out" "$TMP/wedge-nosave-run.err" >&2 || true
  fail "verified wedged --no-restore-save auto-recover failed"
}
WEDGE_NOSAVE_NEW_PID=$(cat "$SESS_WEDGE_AUTO/service.pid")
WEDGE_NOSAVE_NEW_TOKEN=$(cat "$SESS_WEDGE_AUTO/token")
[ "$WEDGE_NOSAVE_NEW_PID" != "$WEDGE_NOSAVE_PID" ] || fail "wedged --no-restore-save kept old pid"
wait_process_dead "$WEDGE_NOSAVE_PID" || fail "wedged --no-restore-save old pid alive"
kill -0 "$WEDGE_NOSAVE_NEW_PID" 2>/dev/null || fail "wedged --no-restore-save new service not alive"
grep -q "^trich: auto-recover wedged service pid=$WEDGE_NOSAVE_PID " \
  "$TMP/wedge-nosave-run.err" || fail "wedged --no-restore-save recover message missing"
grep -q '^stage ready ' "$TMP/wedge-nosave-run.err" \
  || fail "wedged --no-restore-save host not ready"
if grep -q 'auto-saved restore\|restore auto-save failed' "$TMP/wedge-nosave-run.err"; then
  fail "wedged --no-restore-save still attempted restore save"
fi
[ "$WEDGE_NOSAVE_NEW_TOKEN" != "$WEDGE_NOSAVE_TOKEN" ] \
  || fail "wedged --no-restore-save reused token"
pass "wedged --no-restore-save skips save and recovers"

# 38. Auto-upgrade/auto-recover token sentinels absent everywhere.
UP_TOKENS=(
  "$UP_TOKEN" "$UP_NEW_TOKEN" "$UP_FAIL_TOKEN" "$UP_FAIL_NEW_TOKEN"
  "$WEDGE_AUTO_TOKEN" "$WEDGE_AUTO_NEW_TOKEN" "$WEDGE_NOSAVE_TOKEN"
  "$WEDGE_NOSAVE_NEW_TOKEN"
)
UP_CHECK_FILES=(
  "$TMP/upgrade-start.out" "$TMP/upgrade-start.err"
  "$TMP/upgrade-run.out" "$TMP/upgrade-run.err"
  "$TMP/upgrade-reuse.out" "$TMP/upgrade-reuse.err"
  "$TMP/upfail-start.out" "$TMP/upfail-start.err"
  "$TMP/upfail-abort.out" "$TMP/upfail-abort.err"
  "$TMP/upfail-status.out" "$TMP/upfail-status.err"
  "$TMP/upfail-nosave.out" "$TMP/upfail-nosave.err"
  "$TMP/up-mismatch-work.out" "$TMP/up-mismatch-work.err"
  "$TMP/up-mismatch-opt.out" "$TMP/up-mismatch-opt.err"
  "$TMP/wedge-auto-start.out" "$TMP/wedge-auto-start.err"
  "$TMP/wedge-auto-run.out" "$TMP/wedge-auto-run.err"
  "$TMP/wedge-auto-status.out" "$TMP/wedge-auto-status.err"
  "$TMP/wedge-nosave-run.out" "$TMP/wedge-nosave-run.err"
  "$SESS_UP/restore.json"
)
for d in "$SESS_UP" "$SESS_UP_FAIL" "$SESS_WEDGE_AUTO"; do
  [ -d "$d" ] || continue
  for f in service.log service.argv; do
    [ -e "$d/$f" ] && UP_CHECK_FILES+=("$d/$f")
  done
done
for tok in "${UP_TOKENS[@]}"; do
  [ -n "$tok" ] || continue
  for f in "${UP_CHECK_FILES[@]}"; do
    [ -e "$f" ] || continue
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "auto-upgrade/auto-recover token sentinel leaked into $f"
    fi
  done
done
pass "auto-upgrade/auto-recover token sentinels absent everywhere"

# 39. Container/mount service flags: validation errors exit 2 before runtime
#     creation or service/host spawn.
CT_BAD="$TMP/containers-validation"
expect_ct_parse_error() {
  label=$1
  pattern=$2
  shift 2
  rt="$CT_BAD/$label"
  out="$TMP/ct-val-$label.out"
  err="$TMP/ct-val-$label.err"
  set +e
  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" \
    --runtime "$rt" --no-build --exit-after-ready "$@" >"$out" 2>"$err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$out" "$err" >&2 || true
    fail "$label exit $rc != 2"
  }
  grep -q -- "$pattern" "$err" || {
    cat "$err" >&2 || true
    fail "$label missing error: $pattern"
  }
  [ ! -e "$rt" ] || fail "$label created runtime dir"
  if grep -q 'reusing service\|^stage ready \|started service' "$out" "$err"; then
    fail "$label reached runtime/spawn"
  fi
}
expect_ct_parse_error runtime-kind-bad 'invalid value for --opencode-runtime-kind' \
  --opencode-runtime-kind bogus
expect_ct_parse_error runtime-kind-missing 'missing value for --opencode-runtime-kind' \
  --opencode-runtime-kind
expect_ct_parse_error image-empty 'invalid value for --opencode-image' \
  --opencode-image ''
expect_ct_parse_error image-space 'invalid value for --opencode-image' \
  --opencode-image 'bad image'
expect_ct_parse_error image-dash 'invalid value for --opencode-image' \
  --opencode-image -bad
expect_ct_parse_error image-semi 'invalid value for --opencode-image' \
  --opencode-image 'bad;image'
expect_ct_parse_error image-missing 'missing value for --opencode-image' \
  --opencode-image
expect_ct_parse_error timeout-zero 'invalid value for --opencode-container-timeout-ms' \
  --opencode-container-timeout-ms 0
expect_ct_parse_error timeout-negative 'invalid value for --opencode-container-timeout-ms' \
  --opencode-container-timeout-ms -5
expect_ct_parse_error timeout-float 'invalid value for --opencode-container-timeout-ms' \
  --opencode-container-timeout-ms 1.5
expect_ct_parse_error timeout-alpha 'invalid value for --opencode-container-timeout-ms' \
  --opencode-container-timeout-ms abc
expect_ct_parse_error timeout-missing 'missing value for --opencode-container-timeout-ms' \
  --opencode-container-timeout-ms
expect_ct_parse_error supervisor-empty 'invalid value for --opencode-supervisor' \
  --opencode-supervisor ''
expect_ct_parse_error supervisor-missing 'missing value for --opencode-supervisor' \
  --opencode-supervisor
expect_ct_parse_error supervisor-nextflag 'missing value for --opencode-supervisor' \
  --opencode-supervisor --no-restore-save
expect_ct_parse_error mounts-extra-empty 'invalid value for --opencode-mounts-extra' \
  --opencode-mounts-extra ''
expect_ct_parse_error mounts-extra-missing 'missing value for --opencode-mounts-extra' \
  --opencode-mounts-extra
expect_ct_parse_error mounts-fixture-empty 'invalid value for --opencode-mounts-fixture' \
  --opencode-mounts-fixture ''
expect_ct_parse_error mounts-fixture-missing 'missing value for --opencode-mounts-fixture' \
  --opencode-mounts-fixture
pass "container service flags validation (exit 2, no state/spawn)"

# 40. Sandbox fake service wrapper records forwarded args and strips the new
#     flags before exec'ing the real service binary (parallel S2 compatibility).
CT_SB="$TMP/sandbox-containers"
CT_LAUNCHER="$CT_SB/bin/trich"
CT_BIN="$CT_SB/logic-go/.build/trich-service"
CT_WRAPPER="$CT_SB/logic-go/trich-service"
mkdir -p "$CT_SB/bin" "$CT_SB/logic-go/.build"
copy_launcher "$CT_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$CT_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$CT_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$CT_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$CT_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$CT_SB/bin/trich-init.mjs"
chmod +x "$CT_LAUNCHER"
cp "$HERE/trich-session" "$CT_SB/bin/trich-session"
chmod +x "$CT_SB/bin/trich-session"
cp "$HERE/trich-session.mjs" "$CT_SB/bin/trich-session.mjs"
cp "$REPO_ROOT/logic-go/go.mod" "$CT_SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$CT_SB/logic-go/Makefile"
copy_logic_go_sources "$CT_SB/logic-go"
cat >"$CT_WRAPPER" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -n "${FAKE_TRICH_SERVICE_ARGV_LOG:-}" ]; then
  printf '%s\n' "$@" > "$FAKE_TRICH_SERVICE_ARGV_LOG"
fi
new=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --opencode-supervisor|--opencode-runtime-kind|--opencode-image|--opencode-mounts-extra|--opencode-container-timeout-ms|--opencode-mounts-fixture)
      shift
      if [ "$#" -gt 0 ]; then shift; fi
      ;;
    *)
      new+=("$1")
      shift
      ;;
  esac
done
exec "${FAKE_TRICH_SERVICE_REAL_BIN:?}" "${new[@]}"
EOF
chmod +x "$CT_WRAPPER"
ln -s "$REPO_ROOT/host-wayland" "$CT_SB/host-wayland"
cp "$REPO_ROOT/logic-go/.build/trich-service" "$CT_BIN"
chmod +x "$CT_BIN"
touch "$CT_BIN"

ct_check_pairs() {
  file=$1
  mode=$2
  label=$3
  shift 3
  node -e '
const fs = require("fs")
const mode = process.argv[2]
const raw = fs.readFileSync(process.argv[1], "utf8")
const a = mode === "status" ? JSON.parse(raw).argv
        : mode === "json" ? JSON.parse(raw)
        : raw.split("\n").filter((x, i, arr) => i < arr.length - 1 || x !== "")
const args = process.argv.slice(3)
for (let i = 0; i < args.length; i += 2) {
  const flag = args[i]
  const want = args[i + 1]
  let got = null
  for (let j = 0; j + 1 < a.length; j++)
    if (a[j] === flag) got = a[j + 1]
  if (got !== want) {
    console.error("flag " + flag + " got=" + got + " want=" + want)
    process.exit(1)
  }
}
' "$file" "$mode" "$@" || fail "$label: forwarded argv mismatch"
}

ct_launch() {
  out=$1
  err=$2
  shift 2
  FAKE_TRICH_SERVICE_REAL_BIN="$CT_BIN" FAKE_TRICH_SERVICE_ARGV_LOG="$CT_LOG" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$CT_LAUNCHER" --no-build --exit-after-ready --width 420 --height 220 "$@" \
    >"$out" 2>"$err"
}

CT_WORK="$TMP/work-containers"
mkdir -p "$CT_WORK"
printf 'container-work\n' >"$CT_WORK/c.txt"
CT_SUP="$TMP/ct-supervisor.mjs"
printf '#!/usr/bin/env node\n' >"$CT_SUP"
CT_IMAGE="opencode-bred-test:1"
CT_MOUNTS="$TMP/ct-mounts-extra.json"
printf '[]\n' >"$CT_MOUNTS"
CT_TIMEOUT=4321
CT_MFIX="$TMP/ct-mounts-fixture.jsonl"
printf '{}\n' >"$CT_MFIX"
CT_SESS="$TMP/sess-containers"
CT_MANAGED_MOUNTS="$CT_SESS/opencode-mounts-extra.json"
SESSIONS+=("$CT_SESS")

CT_LOG="$TMP/ct-log-start"
rm -f "$CT_LOG"
ct_launch "$TMP/ct-start.out" "$TMP/ct-start.err" \
  --runtime "$CT_SESS" --work "$CT_WORK" \
  --opencode-fixture "$FIXTURE" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX" || {
  cat "$TMP/ct-start.out" "$TMP/ct-start.err" >&2 || true
  fail "container flags launch failed"
}
CT_PID=$(cat "$CT_SESS/service.pid")
CT_TOKEN=$(cat "$CT_SESS/token")
[ -n "$CT_TOKEN" ] || fail "container flags service token empty"
grep -q '^stage ready ' "$TMP/ct-start.err" || fail "container flags host not ready"
ct_check_pairs "$CT_SESS/service.argv" json "startup service.argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX" \
  --opencode-fixture "$FIXTURE"
ct_check_pairs "$CT_LOG" lines "startup forwarded service argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX" \
  --opencode-fixture "$FIXTURE"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$CT_SESS" --json >"$TMP/ct-status-json.out" 2>"$TMP/ct-status-json.err" \
  || fail "container flags status --json failed"
ct_check_pairs "$TMP/ct-status-json.out" status "status --json argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$CT_SESS" >"$TMP/ct-status.out" 2>"$TMP/ct-status.err" \
  || fail "container flags status failed"
grep -Fq -- '--opencode-supervisor' "$TMP/ct-status.out" \
  || fail "status argv missing --opencode-supervisor"
grep -Fq -- "$CT_SUP" "$TMP/ct-status.out" || fail "status argv missing supervisor value"
grep -Fq -- '--opencode-runtime-kind' "$TMP/ct-status.out" \
  || fail "status argv missing --opencode-runtime-kind"
grep -Fq -- '--opencode-image' "$TMP/ct-status.out" || fail "status argv missing --opencode-image"
grep -Fq -- "$CT_IMAGE" "$TMP/ct-status.out" || fail "status argv missing image value"

# 41. Explicit reuse matches each new flag; omitted flags attach unchanged;
#     each mismatch exits 2 and leaves live service/runtime argv untouched.
rm -f "$CT_LOG"
ct_launch "$TMP/ct-reuse-match.out" "$TMP/ct-reuse-match.err" \
  --runtime "$CT_SESS" --work "$CT_WORK" \
  --opencode-fixture "$FIXTURE" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX" || {
  cat "$TMP/ct-reuse-match.out" "$TMP/ct-reuse-match.err" >&2 || true
  fail "container flags reuse match failed"
}
grep -q "^trich: reusing service pid=$CT_PID " "$TMP/ct-reuse-match.err" \
  || fail "container flags reuse match did not reuse live service"
grep -q '^stage ready ' "$TMP/ct-reuse-match.err" || fail "container flags reuse match host not ready"
[ "$(cat "$CT_SESS/service.pid")" = "$CT_PID" ] || fail "container flags reuse match replaced pid"
[ ! -e "$CT_LOG" ] || fail "container flags reuse match restarted service"

CT_ARGV="$TMP/ct-start.argv"
cp "$CT_SESS/service.argv" "$CT_ARGV"
rm -f "$CT_LOG"
ct_launch "$TMP/ct-omit.out" "$TMP/ct-omit.err" \
  --runtime "$CT_SESS" --work "$CT_WORK" || {
  cat "$TMP/ct-omit.out" "$TMP/ct-omit.err" >&2 || true
  fail "omitted container flags attach failed"
}
grep -q "^trich: reusing service pid=$CT_PID " "$TMP/ct-omit.err" \
  || fail "omitted container flags did not reuse live service"
[ "$(cat "$CT_SESS/service.argv")" = "$(cat "$CT_ARGV")" ] \
  || fail "omitted container flags changed live argv"
[ "$(cat "$CT_SESS/token")" = "$CT_TOKEN" ] || fail "omitted container flags changed token"
[ ! -e "$CT_LOG" ] || fail "omitted container flags restarted service"

CT_BEFORE_FILES=$(cd "$CT_SESS" && ls -1A | sort | tr '\n' ' ')
CT_BEFORE_PID=$(cat "$CT_SESS/service.pid")
CT_BEFORE_TOKEN=$(cat "$CT_SESS/token")
CT_BEFORE_ARGV=$(cat "$CT_SESS/service.argv")
CT_BEFORE_MODE=$(stat -c %a "$CT_SESS")
for spec in \
  "supervisor|--opencode-supervisor|$TMP/ct-other-supervisor.mjs|$CT_SUP" \
  "runtime-kind|--opencode-runtime-kind|podman|docker" \
  "image|--opencode-image|opencode-bred-other:2|$CT_IMAGE" \
  "container-timeout|--opencode-container-timeout-ms|9999|$CT_TIMEOUT" \
  "mounts-fixture|--opencode-mounts-fixture|$TMP/ct-other-fixture.jsonl|$CT_MFIX"; do
  IFS='|' read -r label flag requested running <<EOF
$spec
EOF
  CT_LOG="$TMP/ct-log-mm-$label"
  rm -f "$CT_LOG"
  set +e
  ct_launch "$TMP/ct-mm-$label.out" "$TMP/ct-mm-$label.err" \
    --runtime "$CT_SESS" --work "$CT_WORK" "$flag" "$requested"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/ct-mm-$label.out" "$TMP/ct-mm-$label.err" >&2 || true
    fail "container $flag mismatch exit $rc != 2"
  }
  grep -Fq -- "$flag" "$TMP/ct-mm-$label.err" \
    || fail "container $flag mismatch error missing flag name"
  grep -Fq -- "$requested" "$TMP/ct-mm-$label.err" \
    || fail "container $flag mismatch error missing requested value"
  grep -Fq -- "$running" "$TMP/ct-mm-$label.err" \
    || fail "container $flag mismatch error missing running value"
  grep -q -- '--runtime' "$TMP/ct-mm-$label.err" \
    || fail "container $flag mismatch error missing --runtime hint"
  grep -q 'restart' "$TMP/ct-mm-$label.err" \
    || fail "container $flag mismatch error missing restart hint"
  if grep -q 'reusing service\|^stage ready ' \
      "$TMP/ct-mm-$label.out" "$TMP/ct-mm-$label.err"; then
    fail "container $flag mismatch reused/attached service"
  fi
  [ ! -e "$CT_LOG" ] || fail "container $flag mismatch spawned service"
  [ "$(cat "$CT_SESS/service.pid")" = "$CT_BEFORE_PID" ] \
    || fail "container $flag mismatch changed pid"
  [ "$(cat "$CT_SESS/token")" = "$CT_BEFORE_TOKEN" ] \
    || fail "container $flag mismatch changed token"
  [ "$(cat "$CT_SESS/service.argv")" = "$CT_BEFORE_ARGV" ] \
    || fail "container $flag mismatch changed argv"
  [ "$(stat -c %a "$CT_SESS")" = "$CT_BEFORE_MODE" ] \
    || fail "container $flag mismatch changed runtime mode"
  CT_AFTER_FILES=$(cd "$CT_SESS" && ls -1A | sort | tr '\n' ' ')
  [ "$CT_AFTER_FILES" = "$CT_BEFORE_FILES" ] \
    || fail "container $flag mismatch changed runtime files"
  kill -0 "$CT_BEFORE_PID" 2>/dev/null || fail "container $flag mismatch killed live service"
done
pass "container flags parse/forward + explicit reuse match/mismatch exit 2 untouched"

# 42. Stale auto-upgrade and restart forward requested container flags.
sleep 0.05
touch "$CT_BIN"
CT_LOG="$TMP/ct-log-upgrade"
rm -f "$CT_LOG"
ct_launch "$TMP/ct-upgrade.out" "$TMP/ct-upgrade.err" \
  --runtime "$CT_SESS" --work "$CT_WORK" \
  --opencode-fixture "$FIXTURE" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX" || {
  cat "$TMP/ct-upgrade.out" "$TMP/ct-upgrade.err" >&2 || true
  fail "container flags stale auto-upgrade failed"
}
CT_UP_PID=$(cat "$CT_SESS/service.pid")
CT_UP_TOKEN=$(cat "$CT_SESS/token")
[ "$CT_UP_PID" != "$CT_PID" ] || fail "container flags auto-upgrade kept old pid"
wait_process_dead "$CT_PID" || fail "container flags auto-upgrade old pid alive"
kill -0 "$CT_UP_PID" 2>/dev/null || fail "container flags auto-upgrade new service not alive"
grep -q "^trich: auto-upgrade stale service pid=$CT_PID " "$TMP/ct-upgrade.err" \
  || { cat "$TMP/ct-upgrade.err" >&2 || true; fail "container flags auto-upgrade message missing"; }
grep -q "^trich: stopped pid=$CT_PID " "$TMP/ct-upgrade.err" \
  || fail "container flags auto-upgrade stop notice missing"
grep -q "^trich: started service pid=$CT_UP_PID " "$TMP/ct-upgrade.err" \
  || fail "container flags auto-upgrade start notice missing"
grep -q '^stage ready ' "$TMP/ct-upgrade.err" \
  || fail "container flags auto-upgrade host not ready"
[ "$CT_UP_TOKEN" != "$CT_TOKEN" ] || fail "container flags auto-upgrade reused token"
ct_check_pairs "$CT_SESS/service.argv" json "upgrade service.argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX"
ct_check_pairs "$CT_LOG" lines "upgrade forwarded service argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind docker \
  --opencode-image "$CT_IMAGE" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT" \
  --opencode-mounts-fixture "$CT_MFIX"

CT_IMAGE2="opencode-bred-restart:3"
CT_TIMEOUT2=7777
CT_LOG="$TMP/ct-log-restart"
rm -f "$CT_LOG"
ct_launch "$TMP/ct-restart.out" "$TMP/ct-restart.err" \
  --restart --runtime "$CT_SESS" --work "$CT_WORK" \
  --opencode-fixture "$FIXTURE" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind auto \
  --opencode-image "$CT_IMAGE2" \
  --opencode-mounts-extra "$CT_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT2" \
  --opencode-mounts-fixture "$CT_MFIX" || {
  cat "$TMP/ct-restart.out" "$TMP/ct-restart.err" >&2 || true
  fail "container flags restart failed"
}
CT_RESTART_PID=$(cat "$CT_SESS/service.pid")
CT_RESTART_TOKEN=$(cat "$CT_SESS/token")
[ "$CT_RESTART_PID" != "$CT_UP_PID" ] || fail "container flags restart kept old pid"
wait_process_dead "$CT_UP_PID" || fail "container flags restart old pid alive"
kill -0 "$CT_RESTART_PID" 2>/dev/null || fail "container flags restart new service not alive"
grep -q "^trich: stopped pid=$CT_UP_PID " "$TMP/ct-restart.err" \
  || fail "container flags restart stop notice missing"
grep -q "^trich: started service pid=$CT_RESTART_PID " "$TMP/ct-restart.err" \
  || fail "container flags restart start notice missing"
grep -q '^stage ready ' "$TMP/ct-restart.err" || fail "container flags restart host not ready"
[ "$CT_RESTART_TOKEN" != "$CT_UP_TOKEN" ] || fail "container flags restart reused token"
ct_check_pairs "$CT_SESS/service.argv" json "restart service.argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind auto \
  --opencode-image "$CT_IMAGE2" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT2" \
  --opencode-mounts-fixture "$CT_MFIX"
ct_check_pairs "$CT_LOG" lines "restart forwarded service argv" \
  --opencode-supervisor "$CT_SUP" \
  --opencode-runtime-kind auto \
  --opencode-image "$CT_IMAGE2" \
  --opencode-mounts-extra "$CT_MANAGED_MOUNTS" \
  --opencode-container-timeout-ms "$CT_TIMEOUT2" \
  --opencode-mounts-fixture "$CT_MFIX"
pass "container flags stale auto-upgrade + restart forward argv"

# 43. Doctor container readiness diagnostics: no runtime on PATH is a warning,
#     not a blocker or mutation; oc-ensure presence and bounded read-only image
#     inspect (with a fake runtime) are reported; runtime output/credentials
#     are never printed.
mkdir -p "$DOC_SB/bin"
printf '#!/bin/sh\nexit 0\n' >"$DOC_SB/bin/oc-ensure"
chmod +x "$DOC_SB/bin/oc-ensure"
CT_NODE_BIN=$(command -v node)
CT_NO_DOCKER="$TMP/containers-no-docker-bin"
mkdir -p "$CT_NO_DOCKER"
ln -s "$CT_NODE_BIN" "$CT_NO_DOCKER/node"
DOC_CT_RT="$TMP/doctor-ct-rt"
set +e
timeout 10 env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR PATH="$CT_NO_DOCKER" \
  GO="$DOC_GO" "$DOC_LAUNCHER" doctor --runtime "$DOC_CT_RT" \
  >"$TMP/doctor-ct.out" 2>"$TMP/doctor-ct.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/doctor-ct.out" "$TMP/doctor-ct.err" >&2 || true
  fail "doctor no-docker container readiness exit $rc != 0"
}
[ ! -s "$TMP/doctor-ct.err" ] || { cat "$TMP/doctor-ct.err" >&2 || true; fail "doctor no-docker wrote stderr"; }
grep -q '^\[warn\] container runtime: unavailable' "$TMP/doctor-ct.out" \
  || { cat "$TMP/doctor-ct.out" >&2 || true; fail "doctor no-docker runtime warning missing"; }
grep -q 'install docker or podman\|install/provide docker or podman' "$TMP/doctor-ct.out" \
  || fail "doctor no-docker runtime next step missing"
grep -q '^\[ok\] container image helper: present' "$TMP/doctor-ct.out" \
  || fail "doctor oc-ensure presence line missing"
grep -q '^\[info\] container image: not inspected' "$TMP/doctor-ct.out" \
  || fail "doctor no-docker image info missing"
grep -q '^next steps:' "$TMP/doctor-ct.out" || fail "doctor no-docker next steps missing"
grep -q '^doctor: ok ' "$TMP/doctor-ct.out" || fail "doctor no-docker summary not ok"
[ ! -e "$DOC_CT_RT" ] || fail "doctor no-docker created runtime dir"

CT_BLOCK_BEFORE_FILES=$(cd "$DOC_BLOCK_RT" && ls -1A | sort | tr '\n' ' ')
CT_BLOCK_BEFORE_PID=$(cat "$DOC_BLOCK_RT/service.pid")
CT_BLOCK_BEFORE_TOKEN=$(cat "$DOC_BLOCK_RT/token")
CT_BLOCK_BEFORE_ARGV=$(cat "$DOC_BLOCK_RT/service.argv")
set +e
timeout 10 env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR PATH="$CT_NO_DOCKER" \
  GO="$DOC_GO" "$DOC_LAUNCHER" doctor --runtime "$DOC_BLOCK_RT" \
  --opencode-runtime-kind podman >"$TMP/doctor-ct-podman.out" 2>"$TMP/doctor-ct-podman.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "doctor configured-missing podman exit $rc != 0"
grep -q '^\[warn\] container runtime: podman not found on PATH' "$TMP/doctor-ct-podman.out" \
  || { cat "$TMP/doctor-ct-podman.out" >&2 || true; fail "doctor podman missing warning missing"; }
grep -q '^doctor: ok ' "$TMP/doctor-ct-podman.out" \
  || fail "doctor podman missing summary not ok"
if grep -Fq 'doc-sentinel-token' "$TMP/doctor-ct-podman.out" "$TMP/doctor-ct-podman.err"; then
  fail "doctor container readiness leaked token sentinel"
fi
[ "$(cat "$DOC_BLOCK_RT/service.pid")" = "$CT_BLOCK_BEFORE_PID" ] \
  || fail "doctor container readiness altered service.pid"
[ "$(cat "$DOC_BLOCK_RT/token")" = "$CT_BLOCK_BEFORE_TOKEN" ] \
  || fail "doctor container readiness altered token"
[ "$(cat "$DOC_BLOCK_RT/service.argv")" = "$CT_BLOCK_BEFORE_ARGV" ] \
  || fail "doctor container readiness altered service.argv"
CT_BLOCK_AFTER_FILES=$(cd "$DOC_BLOCK_RT" && ls -1A | sort | tr '\n' ' ')
[ "$CT_BLOCK_AFTER_FILES" = "$CT_BLOCK_BEFORE_FILES" ] \
  || fail "doctor container readiness changed runtime files"

CT_FAKE_DOCKER_BIN="$TMP/containers-fake-docker-bin"
mkdir -p "$CT_FAKE_DOCKER_BIN"
ln -s "$CT_NODE_BIN" "$CT_FAKE_DOCKER_BIN/node"
cat >"$CT_FAKE_DOCKER_BIN/docker" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${FAKE_DOCKER_LOG:?}"
echo "fake-docker-secret-sentinel" >&2
if [ -n "${FAKE_DOCKER_FAIL:-}" ]; then
  exit 1
fi
if [ "$1" = "image" ] && [ "$2" = "inspect" ] && [ "$3" = "trich-code" ]; then
  exit 0
fi
exit 9
EOF
chmod +x "$CT_FAKE_DOCKER_BIN/docker"
CT_FAKE_LOG="$TMP/containers-fake-docker.log"
: >"$CT_FAKE_LOG"
DOC_CT_FAKE_RT="$TMP/doctor-ct-fake-rt"
set +e
timeout 10 env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR PATH="$CT_FAKE_DOCKER_BIN" \
  GO="$DOC_GO" FAKE_DOCKER_LOG="$CT_FAKE_LOG" \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_CT_FAKE_RT" \
  >"$TMP/doctor-ct-fake.out" 2>"$TMP/doctor-ct-fake.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "doctor fake docker exit $rc != 0"
grep -q '^\[ok\] container runtime: docker (' "$TMP/doctor-ct-fake.out" \
  || fail "doctor fake docker runtime ok missing"
grep -q '^\[ok\] container image: present (trich-code via docker)' \
  "$TMP/doctor-ct-fake.out" || fail "doctor fake docker image present missing"
grep -q '^doctor: ok ' "$TMP/doctor-ct-fake.out" || fail "doctor fake docker summary not ok"
[ "$(cat "$CT_FAKE_LOG")" = "image inspect trich-code" ] \
  || fail "doctor fake docker did not run bounded read-only image inspect"
if grep -Fq 'fake-docker-secret-sentinel' \
    "$TMP/doctor-ct-fake.out" "$TMP/doctor-ct-fake.err"; then
  fail "doctor printed container runtime output/credentials"
fi
[ ! -e "$DOC_CT_FAKE_RT" ] || fail "doctor fake docker created runtime dir"

: >"$CT_FAKE_LOG"
DOC_CT_FAKE2_RT="$TMP/doctor-ct-fake2-rt"
set +e
timeout 10 env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR PATH="$CT_FAKE_DOCKER_BIN" \
  GO="$DOC_GO" FAKE_DOCKER_LOG="$CT_FAKE_LOG" FAKE_DOCKER_FAIL=1 \
  "$DOC_LAUNCHER" doctor --runtime "$DOC_CT_FAKE2_RT" --opencode-image custom:1 \
  >"$TMP/doctor-ct-fake2.out" 2>"$TMP/doctor-ct-fake2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "doctor image inspect failure exit $rc != 0"
grep -q '^\[warn\] container image: custom:1 not confirmed via docker' \
  "$TMP/doctor-ct-fake2.out" \
  || { cat "$TMP/doctor-ct-fake2.out" >&2 || true; fail "doctor image warn missing"; }
grep -q '^doctor: ok ' "$TMP/doctor-ct-fake2.out" \
  || fail "doctor image inspect failure summary not ok"
[ "$(cat "$CT_FAKE_LOG")" = "image inspect custom:1" ] \
  || fail "doctor custom image inspect argv mismatch"
if grep -Fq 'fake-docker-secret-sentinel' \
    "$TMP/doctor-ct-fake2.out" "$TMP/doctor-ct-fake2.err"; then
  fail "doctor printed failed runtime inspect output/credentials"
fi
[ ! -e "$DOC_CT_FAKE2_RT" ] || fail "doctor failed image inspect created runtime dir"

CT_DOC_NOENSURE_RT="$TMP/doctor-ct-noensure-rt"
set +e
timeout 10 env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR PATH="$CT_NO_DOCKER" \
  GO="$DOC_GO" TRICH_ELECTRON_ROOT="$TMP/no-electron-helper" "$CT_LAUNCHER" doctor --runtime "$CT_DOC_NOENSURE_RT" \
  >"$TMP/doctor-ct-noensure.out" 2>"$TMP/doctor-ct-noensure.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "doctor missing oc-ensure exit $rc != 0"
grep -q '^\[warn\] container image helper: missing' "$TMP/doctor-ct-noensure.out" \
  || fail "doctor missing oc-ensure warning missing"
grep -q '^doctor: ok ' "$TMP/doctor-ct-noensure.out" \
  || fail "doctor missing oc-ensure summary not ok"
[ ! -e "$CT_DOC_NOENSURE_RT" ] || fail "doctor missing oc-ensure created runtime dir"
pass "doctor container runtime/oc-ensure/image readiness read-only + no-docker warn"

# 44. New container flag outputs/logs/argv never leak service tokens.
CT_TOKENS=( "$CT_TOKEN" "$CT_UP_TOKEN" "$CT_RESTART_TOKEN" )
CT_CHECK_FILES=(
  "$TMP/ct-start.out" "$TMP/ct-start.err"
  "$TMP/ct-reuse-match.out" "$TMP/ct-reuse-match.err"
  "$TMP/ct-omit.out" "$TMP/ct-omit.err"
  "$TMP/ct-upgrade.out" "$TMP/ct-upgrade.err"
  "$TMP/ct-restart.out" "$TMP/ct-restart.err"
  "$TMP/ct-status-json.out" "$TMP/ct-status-json.err"
  "$TMP/ct-status.out" "$TMP/ct-status.err"
  "$TMP/ct-log-start" "$TMP/ct-log-upgrade" "$TMP/ct-log-restart"
  "$TMP/doctor-ct.out" "$TMP/doctor-ct.err"
  "$TMP/doctor-ct-podman.out" "$TMP/doctor-ct-podman.err"
  "$TMP/doctor-ct-fake.out" "$TMP/doctor-ct-fake.err"
  "$TMP/doctor-ct-fake2.out" "$TMP/doctor-ct-fake2.err"
  "$TMP/doctor-ct-noensure.out" "$TMP/doctor-ct-noensure.err"
  "$CT_SESS/service.log" "$CT_SESS/service.argv"
)
for f in "$TMP"/ct-val-*.out "$TMP"/ct-val-*.err "$TMP"/ct-mm-*.out "$TMP"/ct-mm-*.err; do
  [ -e "$f" ] && CT_CHECK_FILES+=("$f")
done
for tok in "${CT_TOKENS[@]}"; do
  [ -n "$tok" ] || continue
  for f in "${CT_CHECK_FILES[@]}"; do
    [ -e "$f" ] || continue
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "container flags token sentinel leaked into $f"
    fi
  done
done
pass "container flags token non-leak"

# 45. Stale detection uses process start time, not post-ready service.argv
#     mtime: a binary rebuilt after service start still auto-upgrades even when
#     service.argv mtime is newer; an older binary reuses fresh service.
SESS_UP_RACE="$TMP/sess-upgrade-race"
SESSIONS+=("$SESS_UP_RACE")
WORK_UP_RACE="$TMP/work-upgrade-race"
mkdir -p "$WORK_UP_RACE"
printf 'race\n' >"$WORK_UP_RACE/r.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --runtime "$SESS_UP_RACE" --work "$WORK_UP_RACE" \
  --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/upgrade-race-start.out" 2>"$TMP/upgrade-race-start.err" || {
  cat "$TMP/upgrade-race-start.out" "$TMP/upgrade-race-start.err" >&2 || true
  fail "stale race setup launch failed"
}
UP_RACE_PID=$(cat "$SESS_UP_RACE/service.pid")
sleep 0.05
touch "$UP_BIN"
touch -d '2030-01-01 00:00:00 UTC' "$SESS_UP_RACE/service.argv"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --no-restore-save --runtime "$SESS_UP_RACE" \
  --work "$WORK_UP_RACE" --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/upgrade-race-run.out" 2>"$TMP/upgrade-race-run.err" || {
  cat "$TMP/upgrade-race-run.out" "$TMP/upgrade-race-run.err" >&2 || true
  fail "stale process-start race upgrade launch failed"
}
UP_RACE_NEW_PID=$(cat "$SESS_UP_RACE/service.pid")
[ "$UP_RACE_NEW_PID" != "$UP_RACE_PID" ] \
  || fail "stale process-start race kept old service pid"
wait_process_dead "$UP_RACE_PID" || fail "stale process-start race old pid alive"
kill -0 "$UP_RACE_NEW_PID" 2>/dev/null || fail "stale process-start race new service not alive"
grep -q "^trich: auto-upgrade stale service pid=$UP_RACE_PID " \
  "$TMP/upgrade-race-run.err" || {
  cat "$TMP/upgrade-race-run.err" >&2 || true
  fail "stale process-start race auto-upgrade message missing"
}
grep -q "reason=.*/proc/$UP_RACE_PID/stat" "$TMP/upgrade-race-run.err" \
  || fail "stale process-start race reason missing /proc starttime"
grep -q '^stage ready ' "$TMP/upgrade-race-run.err" \
  || fail "stale process-start race host not ready"

touch -d '2000-01-01 00:00:00 UTC' "$UP_BIN"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$UP_LAUNCHER" --no-restore-save --runtime "$SESS_UP_RACE" \
  --work "$WORK_UP_RACE" --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/upgrade-race-reuse.out" 2>"$TMP/upgrade-race-reuse.err" || {
  cat "$TMP/upgrade-race-reuse.out" "$TMP/upgrade-race-reuse.err" >&2 || true
  fail "stale older-binary fresh reuse launch failed"
}
grep -q "^trich: reusing service pid=$UP_RACE_NEW_PID " \
  "$TMP/upgrade-race-reuse.err" || {
  cat "$TMP/upgrade-race-reuse.err" >&2 || true
  fail "older binary did not reuse fresh service"
}
[ "$(cat "$SESS_UP_RACE/service.pid")" = "$UP_RACE_NEW_PID" ] \
  || fail "older binary replaced fresh service pid"
if grep -q 'auto-upgrade\|^trich: stopped pid=\|^trich: started service' \
  "$TMP/upgrade-race-reuse.err"; then
  fail "older binary restarted fresh service"
fi
grep -q '^stage ready ' "$TMP/upgrade-race-reuse.err" \
  || fail "older-binary fresh reuse host not ready"
pass "stale detection uses process start (post-ready argv race + older binary)"

# 46. PID identity safety: re-verify immediately before SIGTERM/SIGKILL and
#     after explicit-stop restore save; changed/gone identity is never signaled.
PIDSAFE_SB="$TMP/sandbox-pidsafety"
PIDSAFE_LAUNCHER="$PIDSAFE_SB/bin/trich"
PIDSAFE_BIN="$PIDSAFE_SB/logic-go/.build/trich-service"
mkdir -p "$PIDSAFE_SB/bin" "$PIDSAFE_SB/logic-go/.build"
copy_launcher "$PIDSAFE_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$PIDSAFE_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$PIDSAFE_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$PIDSAFE_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$PIDSAFE_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$PIDSAFE_SB/bin/trich-init.mjs"
chmod +x "$PIDSAFE_LAUNCHER"
cp "$HERE/trich-session" "$PIDSAFE_SB/bin/trich-session"
chmod +x "$PIDSAFE_SB/bin/trich-session"
cp "$HERE/trich-session.mjs" "$PIDSAFE_SB/bin/trich-session.mjs"
cp "$WRAPPER" "$PIDSAFE_SB/logic-go/trich-service"
cp "$REPO_ROOT/logic-go/go.mod" "$PIDSAFE_SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$PIDSAFE_SB/logic-go/Makefile"
copy_logic_go_sources "$PIDSAFE_SB/logic-go"
cp "$REPO_ROOT/logic-go/.build/trich-service" "$PIDSAFE_BIN"
chmod +x "$PIDSAFE_BIN"
touch "$PIDSAFE_BIN"
ln -s "$REPO_ROOT/host-wayland" "$PIDSAFE_SB/host-wayland"

PIDSAFE_FAKE_SERVICE="$TMP/ps-fake-service.sh"
cat >"$PIDSAFE_FAKE_SERVICE" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
trigger=$1
transition=$2
ignore_term=$3
if [ "$ignore_term" = "1" ]; then
  trap '' TERM
fi
while [ ! -e "$trigger" ]; do
  sleep 0.02
done
if [ "$transition" = "exit" ]; then
  exit 0
fi
exec -a "$transition" /bin/sleep 300
EOF
chmod +x "$PIDSAFE_FAKE_SERVICE"

PIDSAFE_SERVER="$TMP/ps-fake-server.mjs"
cat >"$PIDSAFE_SERVER" <<'EOF'
import Fs from 'node:fs'
import Net from 'node:net'
const sock = process.argv[2]
const mode = process.argv[3]
const marker = process.argv[4] || ''
try { Fs.unlinkSync(sock) } catch {}
const server = Net.createServer(conn => {
  conn.setEncoding('utf8')
  let buf = ''
  const send = (obj) => {
    try { conn.write(JSON.stringify(obj) + '\n') } catch {}
  }
  conn.on('data', chunk => {
    buf += chunk
    for (;;) {
      const nl = buf.indexOf('\n')
      if (nl < 0) break
      const line = buf.slice(0, nl).trim()
      buf = buf.slice(nl + 1)
      if (!line || mode === 'wedged') continue
      let req = null
      try { req = JSON.parse(line) } catch { continue }
      if (req == null || typeof req !== 'object') continue
      if (req.op === 'hello') {
        send({ type: 'response', id: req.id, ok: true
          , protocol: 'trich-context', protocol_version: 1, build_key: 'fake' })
      }
      else if (req.op === 'restore-save') {
        if (marker) Fs.appendFileSync(marker, 'saved\n')
        send({ type: 'response', id: req.id, ok: true
          , restore_file: sock.replace(/context\.sock$/, 'restore.json')
          , bytes: 10, buffers: 1, views: 1 })
      }
      else {
        send({ type: 'response', id: req.id, ok: true })
      }
    }
  })
  conn.on('error', () => {})
})
server.listen(sock)
const stop = () => {
  try { server.close() } catch {}
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
}
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
EOF

PIDSAFE_HOOK="$TMP/ps-signal-hook.sh"
cat >"$PIDSAFE_HOOK" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
phase=$1
pid=$2
if [ -n "${PIDSAFE_HOOK_LOG:-}" ]; then
  printf '%s %s\n' "$phase" "$pid" >> "$PIDSAFE_HOOK_LOG"
fi
if [ -n "${PIDSAFE_HOOK_REQUIRE:-}" ] && [ ! -e "$PIDSAFE_HOOK_REQUIRE" ]; then
  echo "expected pre-signal artifact missing: $PIDSAFE_HOOK_REQUIRE" >&2
  exit 1
fi
if [ "$phase" = "${PIDSAFE_HOOK_PHASE:-pre-sigterm}" ]; then
  if [ -n "${PIDSAFE_HOOK_TRIGGER:-}" ]; then
    : > "$PIDSAFE_HOOK_TRIGGER"
  fi
  if [ -n "${PIDSAFE_HOOK_WAIT_GONE_TEXT:-}" ]; then
    i=0
    while [ "$i" -lt 250 ]; do
      if [ ! -r "/proc/$pid/cmdline" ]; then
        exit 0
      fi
      if ! tr '\0' '\n' <"/proc/$pid/cmdline" 2>/dev/null \
          | grep -Fq -- "$PIDSAFE_HOOK_WAIT_GONE_TEXT"; then
        exit 0
      fi
      sleep 0.02
      i=$((i + 1))
    done
    echo "hook timed out waiting for pid $pid cmdline change" >&2
    exit 1
  fi
fi
exit 0
EOF
chmod +x "$PIDSAFE_HOOK"

pidsafe_runtime_init() {
  rt=$1
  tok=$2
  mkdir -p "$rt"
  chmod 700 "$rt"
  printf '%s\n' "$tok" >"$rt/token"
  chmod 600 "$rt/token"
  printf 'fake-log-line\n' >"$rt/service.log"
  chmod 600 "$rt/service.log"
}

pidsafe_start_server() {
  sock=$1
  mode=$2
  marker=$3
  label=$4
  node "$PIDSAFE_SERVER" "$sock" "$mode" "$marker" \
    >"$TMP/ps-server-$label.out" 2>"$TMP/ps-server-$label.err" &
  spid=$!
  EXTRA_PIDS+=("$spid")
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 100 ]; do
    if ! kill -0 "$spid" 2>/dev/null; then
      cat "$TMP/ps-server-$label.err" >&2 || true
      fail "fake service server $label exited before socket"
    fi
    sleep 0.05
    i=$((i + 1))
  done
  [ -S "$sock" ] || fail "fake service server $label socket missing"
}

pidsafe_start_fake_proc() {
  rt=$1
  trigger=$2
  transition=$3
  ignore_term=$4
  bash -c 'exec -a trich-service bash "$@"' -- \
    "$PIDSAFE_FAKE_SERVICE" "$trigger" "$transition" "$ignore_term" \
    --service socket --runtime-dir "$rt" --socket "$rt/context.sock" \
    >"$TMP/ps-fake-proc.out" 2>"$TMP/ps-fake-proc.err" &
  fpid=$!
  EXTRA_PIDS+=("$fpid")
  i=0
  while [ "$i" -lt 100 ]; do
    if [ -r "/proc/$fpid/cmdline" ] \
        && tr '\0' '\n' <"/proc/$fpid/cmdline" | grep -Fq -- '--service'; then
      break
    fi
    sleep 0.02
    i=$((i + 1))
  done
  tr '\0' '\n' <"/proc/$fpid/cmdline" | grep -Fq -- '--service' \
    || fail "fake service pid $fpid did not start with matching cmdline"
  printf '%s\n' "$fpid" >"$rt/service.pid"
  chmod 600 "$rt/service.pid"
  PIDSAFE_PID=$fpid
}

# 46a. Explicit stop saves first, then re-verifies; identity changed during
#      save is refused with no SIGTERM to the new identity.
PS_STOP_RT="$TMP/ps-stop-reverify"
PS_STOP_TOK="ps-stop-token-secret-1"
PS_STOP_MARK="$TMP/ps-stop-reverify.saved"
PS_STOP_TRIG="$TMP/ps-stop-reverify.trigger"
PS_STOP_HOOKLOG="$TMP/ps-stop-reverify.hook.log"
pidsafe_runtime_init "$PS_STOP_RT" "$PS_STOP_TOK"
pidsafe_start_server "$PS_STOP_RT/context.sock" healthy "$PS_STOP_MARK" stop-reverify
pidsafe_start_fake_proc "$PS_STOP_RT" "$PS_STOP_TRIG" not-trich-service 0
PS_STOP_PID=$PIDSAFE_PID
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  TRICH_NATIVE_TEST_SIGNAL_HOOK="$PIDSAFE_HOOK" \
  PIDSAFE_HOOK_LOG="$PS_STOP_HOOKLOG" \
  PIDSAFE_HOOK_PHASE=pre-sigterm \
  PIDSAFE_HOOK_REQUIRE="$PS_STOP_MARK" \
  PIDSAFE_HOOK_TRIGGER="$PS_STOP_TRIG" \
  PIDSAFE_HOOK_WAIT_GONE_TEXT='--service' \
  timeout 15 "$PIDSAFE_LAUNCHER" stop --runtime "$PS_STOP_RT" \
  >"$TMP/ps-stop-reverify.out" 2>"$TMP/ps-stop-reverify.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "stop identity-change unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "stop identity-change timed out"
grep -q 'auto-saved restore' "$TMP/ps-stop-reverify.out" \
  || { cat "$TMP/ps-stop-reverify.out" >&2 || true; fail "stop identity-change did not save before reverify"; }
[ -e "$PS_STOP_MARK" ] || fail "stop identity-change fake save marker missing"
grep -q 'refusing to signal service pid' "$TMP/ps-stop-reverify.err" \
  || { cat "$TMP/ps-stop-reverify.err" >&2 || true; fail "stop identity-change refusal missing"; }
grep -q 'identity verification failed' "$TMP/ps-stop-reverify.err" \
  || fail "stop identity-change reason missing"
grep -q "^pre-sigterm $PS_STOP_PID\$" "$PS_STOP_HOOKLOG" \
  || fail "stop identity-change hook did not run pre-sigterm"
kill -0 "$PS_STOP_PID" 2>/dev/null \
  || fail "stop identity-change killed new identity pid"
if tr '\0' '\n' <"/proc/$PS_STOP_PID/cmdline" | grep -Fq -- '--service'; then
  fail "stop identity-change fake process did not swap identity"
fi
if grep -q '^stopped pid=' "$TMP/ps-stop-reverify.out"; then
  fail "stop identity-change reported stopped"
fi
[ "$(cat "$PS_STOP_RT/token")" = "$PS_STOP_TOK" ] \
  || fail "stop identity-change changed token"
[ -S "$PS_STOP_RT/context.sock" ] || fail "stop identity-change removed socket"
for f in "$TMP/ps-stop-reverify.out" "$TMP/ps-stop-reverify.err" \
         "$PS_STOP_HOOKLOG" "$TMP/ps-server-stop-reverify.out"; do
  if grep -Fq -- "$PS_STOP_TOK" "$f" 2>/dev/null; then
    fail "stop identity-change leaked token into $f"
  fi
done

# 46b. Healthy stale auto-upgrade reverify before SIGTERM refuses changed pid.
PS_UP_RT="$TMP/ps-auto-upgrade"
PS_UP_TOK="ps-auto-upgrade-token-secret-2"
PS_UP_MARK="$TMP/ps-auto-upgrade.saved"
PS_UP_TRIG="$TMP/ps-auto-upgrade.trigger"
PS_UP_HOOKLOG="$TMP/ps-auto-upgrade.hook.log"
PS_UP_WORK="$TMP/ps-auto-upgrade-work"
mkdir -p "$PS_UP_WORK"
printf 'ps-upgrade\n' >"$PS_UP_WORK/u.txt"
pidsafe_runtime_init "$PS_UP_RT" "$PS_UP_TOK"
pidsafe_start_server "$PS_UP_RT/context.sock" healthy "$PS_UP_MARK" auto-upgrade
pidsafe_start_fake_proc "$PS_UP_RT" "$PS_UP_TRIG" not-trich-service 0
PS_UP_PID=$PIDSAFE_PID
sleep 0.05
touch "$PIDSAFE_BIN"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  TRICH_NATIVE_TEST_SIGNAL_HOOK="$PIDSAFE_HOOK" \
  PIDSAFE_HOOK_LOG="$PS_UP_HOOKLOG" \
  PIDSAFE_HOOK_PHASE=pre-sigterm \
  PIDSAFE_HOOK_REQUIRE="$PS_UP_MARK" \
  PIDSAFE_HOOK_TRIGGER="$PS_UP_TRIG" \
  PIDSAFE_HOOK_WAIT_GONE_TEXT='--service' \
  timeout 20 "$PIDSAFE_LAUNCHER" --runtime "$PS_UP_RT" --work "$PS_UP_WORK" \
  --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/ps-auto-upgrade.out" 2>"$TMP/ps-auto-upgrade.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "auto-upgrade identity-change unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "auto-upgrade identity-change timed out"
grep -q "^trich: auto-upgrade stale service pid=$PS_UP_PID " \
  "$TMP/ps-auto-upgrade.err" \
  || { cat "$TMP/ps-auto-upgrade.err" >&2 || true; fail "auto-upgrade identity-change message missing"; }
[ -e "$PS_UP_MARK" ] || fail "auto-upgrade identity-change save marker missing"
grep -q 'refusing to signal service pid' "$TMP/ps-auto-upgrade.err" \
  || fail "auto-upgrade identity-change refusal missing"
grep -q '^stage ready ' "$TMP/ps-auto-upgrade.out" "$TMP/ps-auto-upgrade.err" \
  && fail "auto-upgrade identity-change started host"
if grep -q '^trich: stopped pid=\|^trich: started service' \
  "$TMP/ps-auto-upgrade.err"; then
  fail "auto-upgrade identity-change signaled/started service"
fi
kill -0 "$PS_UP_PID" 2>/dev/null \
  || fail "auto-upgrade identity-change killed new identity pid"
if tr '\0' '\n' <"/proc/$PS_UP_PID/cmdline" | grep -Fq -- '--service'; then
  fail "auto-upgrade identity-change fake process did not swap identity"
fi
[ "$(cat "$PS_UP_RT/token")" = "$PS_UP_TOK" ] \
  || fail "auto-upgrade identity-change changed token"
for f in "$TMP/ps-auto-upgrade.out" "$TMP/ps-auto-upgrade.err" \
         "$PS_UP_HOOKLOG" "$TMP/ps-server-auto-upgrade.out"; do
  if grep -Fq -- "$PS_UP_TOK" "$f" 2>/dev/null; then
    fail "auto-upgrade identity-change leaked token into $f"
  fi
done

# 46c. Wedged verified recovery reverify before SIGTERM refuses changed pid.
PS_WEDGE_RT="$TMP/ps-wedged-recover"
PS_WEDGE_TOK="ps-wedged-token-secret-3"
PS_WEDGE_TRIG="$TMP/ps-wedged-recover.trigger"
PS_WEDGE_HOOKLOG="$TMP/ps-wedged-recover.hook.log"
PS_WEDGE_WORK="$TMP/ps-wedged-work"
mkdir -p "$PS_WEDGE_WORK"
pidsafe_runtime_init "$PS_WEDGE_RT" "$PS_WEDGE_TOK"
pidsafe_start_server "$PS_WEDGE_RT/context.sock" wedged "" wedged-recover
pidsafe_start_fake_proc "$PS_WEDGE_RT" "$PS_WEDGE_TRIG" not-trich-service 0
PS_WEDGE_PID=$PIDSAFE_PID
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  TRICH_NATIVE_TEST_SIGNAL_HOOK="$PIDSAFE_HOOK" \
  PIDSAFE_HOOK_LOG="$PS_WEDGE_HOOKLOG" \
  PIDSAFE_HOOK_PHASE=pre-sigterm \
  PIDSAFE_HOOK_TRIGGER="$PS_WEDGE_TRIG" \
  PIDSAFE_HOOK_WAIT_GONE_TEXT='--service' \
  timeout 20 "$PIDSAFE_LAUNCHER" --no-restore-save --runtime "$PS_WEDGE_RT" \
  --work "$PS_WEDGE_WORK" --no-build --exit-after-ready --width 420 --height 200 \
  >"$TMP/ps-wedged-recover.out" 2>"$TMP/ps-wedged-recover.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "wedged recovery identity-change unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "wedged recovery identity-change timed out"
grep -q "^trich: auto-recover wedged service pid=$PS_WEDGE_PID " \
  "$TMP/ps-wedged-recover.err" \
  || { cat "$TMP/ps-wedged-recover.err" >&2 || true; fail "wedged recovery identity-change message missing"; }
grep -q 'refusing to signal service pid' "$TMP/ps-wedged-recover.err" \
  || fail "wedged recovery identity-change refusal missing"
if grep -q '^stage ready \|^trich: started service' \
  "$TMP/ps-wedged-recover.out" "$TMP/ps-wedged-recover.err"; then
  fail "wedged recovery identity-change started host/service"
fi
kill -0 "$PS_WEDGE_PID" 2>/dev/null \
  || fail "wedged recovery identity-change killed new identity pid"
if tr '\0' '\n' <"/proc/$PS_WEDGE_PID/cmdline" | grep -Fq -- '--service'; then
  fail "wedged recovery identity-change fake process did not swap identity"
fi
[ "$(cat "$PS_WEDGE_RT/token")" = "$PS_WEDGE_TOK" ] \
  || fail "wedged recovery identity-change changed token"
for f in "$TMP/ps-wedged-recover.out" "$TMP/ps-wedged-recover.err" \
         "$PS_WEDGE_HOOKLOG" "$TMP/ps-server-wedged-recover.out"; do
  if grep -Fq -- "$PS_WEDGE_TOK" "$f" 2>/dev/null; then
    fail "wedged recovery identity-change leaked token into $f"
  fi
done

# 46d. Process gone during explicit stop save is refused without signaling.
PS_GONE_RT="$TMP/ps-stop-gone"
PS_GONE_TOK="ps-stop-gone-token-secret-4"
PS_GONE_MARK="$TMP/ps-stop-gone.saved"
PS_GONE_TRIG="$TMP/ps-stop-gone.trigger"
PS_GONE_HOOKLOG="$TMP/ps-stop-gone.hook.log"
pidsafe_runtime_init "$PS_GONE_RT" "$PS_GONE_TOK"
pidsafe_start_server "$PS_GONE_RT/context.sock" healthy "$PS_GONE_MARK" stop-gone
pidsafe_start_fake_proc "$PS_GONE_RT" "$PS_GONE_TRIG" exit 0
PS_GONE_PID=$PIDSAFE_PID
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  TRICH_NATIVE_TEST_SIGNAL_HOOK="$PIDSAFE_HOOK" \
  PIDSAFE_HOOK_LOG="$PS_GONE_HOOKLOG" \
  PIDSAFE_HOOK_PHASE=pre-sigterm \
  PIDSAFE_HOOK_REQUIRE="$PS_GONE_MARK" \
  PIDSAFE_HOOK_TRIGGER="$PS_GONE_TRIG" \
  PIDSAFE_HOOK_WAIT_GONE_TEXT='--service' \
  timeout 15 "$PIDSAFE_LAUNCHER" stop --runtime "$PS_GONE_RT" \
  >"$TMP/ps-stop-gone.out" 2>"$TMP/ps-stop-gone.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "stop gone identity unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "stop gone identity timed out"
grep -q 'refusing to signal service pid' "$TMP/ps-stop-gone.err" \
  || { cat "$TMP/ps-stop-gone.err" >&2 || true; fail "stop gone identity refusal missing"; }
grep -q 'process is not running' "$TMP/ps-stop-gone.err" \
  || fail "stop gone identity reason missing"
[ -e "$PS_GONE_MARK" ] || fail "stop gone identity did not save first"
wait_process_dead "$PS_GONE_PID" || fail "stop gone identity process still alive"
if grep -q '^stopped pid=' "$TMP/ps-stop-gone.out"; then
  fail "stop gone identity reported stopped"
fi
[ "$(cat "$PS_GONE_RT/token")" = "$PS_GONE_TOK" ] \
  || fail "stop gone identity changed token"
if grep -Fq -- "$PS_GONE_TOK" "$TMP/ps-stop-gone.out" "$TMP/ps-stop-gone.err"; then
  fail "stop gone identity leaked token"
fi

# 46e. SIGKILL reverify after SIGTERM timeout refuses changed identity.
PS_KILL_RT="$TMP/ps-stop-kill"
PS_KILL_TOK="ps-stop-kill-token-secret-5"
PS_KILL_TRIG="$TMP/ps-stop-kill.trigger"
PS_KILL_HOOKLOG="$TMP/ps-stop-kill.hook.log"
pidsafe_runtime_init "$PS_KILL_RT" "$PS_KILL_TOK"
pidsafe_start_server "$PS_KILL_RT/context.sock" healthy "" stop-kill
pidsafe_start_fake_proc "$PS_KILL_RT" "$PS_KILL_TRIG" not-trich-service 1
PS_KILL_PID=$PIDSAFE_PID
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  TRICH_NATIVE_TEST_SIGNAL_HOOK="$PIDSAFE_HOOK" \
  PIDSAFE_HOOK_LOG="$PS_KILL_HOOKLOG" \
  PIDSAFE_HOOK_PHASE=pre-sigkill \
  PIDSAFE_HOOK_TRIGGER="$PS_KILL_TRIG" \
  PIDSAFE_HOOK_WAIT_GONE_TEXT='--service' \
  timeout 15 "$PIDSAFE_LAUNCHER" stop --no-restore-save --runtime "$PS_KILL_RT" \
  >"$TMP/ps-stop-kill.out" 2>"$TMP/ps-stop-kill.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "SIGKILL identity-change unexpectedly succeeded"
[ "$rc" -ne 124 ] || fail "SIGKILL identity-change timed out"
grep -q 'refusing to signal service pid' "$TMP/ps-stop-kill.err" \
  || { cat "$TMP/ps-stop-kill.err" >&2 || true; fail "SIGKILL identity-change refusal missing"; }
grep -q 'not sending SIGKILL' "$TMP/ps-stop-kill.err" \
  || fail "SIGKILL identity-change missing no-SIGKILL reason"
grep -q "^pre-sigterm $PS_KILL_PID\$" "$PS_KILL_HOOKLOG" \
  || fail "SIGKILL identity-change pre-sigterm hook missing"
grep -q "^pre-sigkill $PS_KILL_PID\$" "$PS_KILL_HOOKLOG" \
  || fail "SIGKILL identity-change pre-sigkill hook missing"
kill -0 "$PS_KILL_PID" 2>/dev/null \
  || fail "SIGKILL identity-change killed new identity pid"
if tr '\0' '\n' <"/proc/$PS_KILL_PID/cmdline" | grep -Fq -- '--service'; then
  fail "SIGKILL identity-change fake process did not swap identity"
fi
if grep -q '^stopped pid=' "$TMP/ps-stop-kill.out"; then
  fail "SIGKILL identity-change reported stopped"
fi
[ "$(cat "$PS_KILL_RT/token")" = "$PS_KILL_TOK" ] \
  || fail "SIGKILL identity-change changed token"
[ -S "$PS_KILL_RT/context.sock" ] || fail "SIGKILL identity-change removed socket"
if grep -Fq -- "$PS_KILL_TOK" "$TMP/ps-stop-kill.out" "$TMP/ps-stop-kill.err"; then
  fail "SIGKILL identity-change leaked token"
fi

pass "PID identity re-verified before SIGTERM/SIGKILL and after stop save (no foreign signal)"

# 47. M8-T19 profile name validation, saved window state read, explicit CLI
#     override precedence, profile dir env/XDG/HOME resolution, corrupt/symlink
#     fallback warnings, host exit bridge sync, and invalid/missing bridge
#     preservation without token/secret leaks.
PROF_CLI="$REPO_ROOT/bin/trich-profile"
PROF_HOME="$TMP/prof-home"
PROF_XDG="$TMP/prof-xdg"
mkdir -p "$PROF_HOME" "$PROF_XDG"

SESS_BAD_PROFILE="$TMP/sess-bad-profile"
for bad in main MAIN Main1 A aa " Main" Main_ Aaa1 "Main/Evil"; do
  set +e
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
    --runtime "$SESS_BAD_PROFILE" --no-build --exit-after-ready --profile "$bad" \
    >"$TMP/m8t19-bad-profile.out" 2>"$TMP/m8t19-bad-profile.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || fail "invalid --profile [$bad] exit $rc != 2"
  grep -q 'invalid value for --profile (want \^\[A-Z\]\[a-z\]+\$)' \
    "$TMP/m8t19-bad-profile.err" || {
    cat "$TMP/m8t19-bad-profile.err" >&2 || true
    fail "invalid --profile [$bad] message missing"
  }
  [ ! -e "$SESS_BAD_PROFILE" ] || fail "invalid --profile [$bad] created runtime dir"
done

PROF_SECRET="PROFILE_LAUNCH_SECRET_5f3e9a1c7b2d"
set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_BAD_PROFILE" --no-build --exit-after-ready --profile "$PROF_SECRET" \
  >"$TMP/m8t19-bad-profile-secret.out" 2>"$TMP/m8t19-bad-profile-secret.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "invalid secret --profile exit $rc != 2"
if grep -Fq -- "$PROF_SECRET" "$TMP/m8t19-bad-profile-secret.out" \
    "$TMP/m8t19-bad-profile-secret.err"; then
  fail "invalid --profile echoed secret value"
fi
[ ! -e "$SESS_BAD_PROFILE" ] || fail "invalid secret --profile created runtime dir"

set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_BAD_PROFILE" --no-build --exit-after-ready --profile \
  >"$TMP/m8t19-missing-profile.out" 2>"$TMP/m8t19-missing-profile.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing --profile value exit $rc != 2"
grep -q 'missing value for --profile' "$TMP/m8t19-missing-profile.err" \
  || fail "missing --profile value message missing"
[ ! -e "$SESS_BAD_PROFILE" ] || fail "missing --profile value created runtime dir"

set +e
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --runtime "$SESS_BAD_PROFILE" --no-build --exit-after-ready --profile-dir \
  >"$TMP/m8t19-missing-profile-dir.out" 2>"$TMP/m8t19-missing-profile-dir.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing --profile-dir value exit $rc != 2"
grep -q 'missing value for --profile-dir' "$TMP/m8t19-missing-profile-dir.err" \
  || fail "missing --profile-dir value message missing"
[ ! -e "$SESS_BAD_PROFILE" ] || fail "missing --profile-dir value created runtime dir"
pass "M8-T19 --profile/--profile-dir validation (exit 2 before runtime/service)"

env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Work window set \
  '{"width":520,"height":260,"maximized":false,"fullscreen":false,"bounds":{"x":10,"y":20,"width":560,"height":280}}' \
  >/dev/null
WORK_PROF_DB="$PROF_XDG/trich/profile/Work/profile.json"
[ -f "$WORK_PROF_DB" ] || fail "M8-T19 seeded Work profile missing"
[ "$(stat -c %a "$(dirname "$WORK_PROF_DB")")" = 700 ] || fail "M8-T19 profile dir mode != 700"
[ "$(stat -c %a "$WORK_PROF_DB")" = 600 ] || fail "M8-T19 profile store mode != 600"

SESS_PROF="$TMP/sess-prof"
SESSIONS+=("$SESS_PROF")
WORK_PROF="$TMP/work-prof"
mkdir -p "$WORK_PROF"
cat >"$TMP/m8t19-script.txt" <<'EOF'
open-file a.txt 1 1
text STATE
save
EOF
printf 'state\n' >"$WORK_PROF/a.txt"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Work --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  --exit-after-ready --script "$TMP/m8t19-script.txt" --ppm "$TMP/m8t19-work.ppm" \
  >"$TMP/m8t19-work.out" 2>"$TMP/m8t19-work.err" || {
  cat "$TMP/m8t19-work.out" "$TMP/m8t19-work.err" >&2 || true
  fail "M8-T19 saved profile launch failed"
}
grep -q '^info surface=560x280 ' "$TMP/m8t19-work.out" \
  || { cat "$TMP/m8t19-work.out" >&2 || true; fail "saved bounds width/height not applied"; }
grep -q '^info window_state .*requested_maximized=0 requested_fullscreen=0' \
  "$TMP/m8t19-work.out" || {
  cat "$TMP/m8t19-work.out" >&2 || true
  fail "saved window flags not forwarded"
}
grep -q '^stage ready ' "$TMP/m8t19-work.err" || fail "saved profile host not ready"
[ "$(cat "$WORK_PROF/a.txt")" = "STATEstate" ] || fail "saved profile launch broke work/script"
for bf in "$SESS_PROF"/window-state.*.json; do
  [ ! -e "$bf" ] || fail "exit-after-ready left window state bridge $bf"
done

env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Plain window set --width 480 --height 220 --fullscreen 1 >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Plain --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  --exit-after-ready --width 640 --height 240 \
  >"$TMP/m8t19-override.out" 2>"$TMP/m8t19-override.err" || {
  cat "$TMP/m8t19-override.out" "$TMP/m8t19-override.err" >&2 || true
  fail "M8-T19 explicit override launch failed"
}
grep -q '^info window_state .*requested_maximized=0 requested_fullscreen=1' \
  "$TMP/m8t19-override.out" || {
  cat "$TMP/m8t19-override.out" >&2 || true
  fail "saved fullscreen not forwarded with explicit size override"
}

env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Work --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  --exit-after-ready --width 620 \
  >"$TMP/m8t19-partial.out" 2>"$TMP/m8t19-partial.err" || {
  cat "$TMP/m8t19-partial.out" "$TMP/m8t19-partial.err" >&2 || true
  fail "M8-T19 partial override launch failed"
}
grep -q '^info surface=620x280 ' "$TMP/m8t19-partial.out" \
  || { cat "$TMP/m8t19-partial.out" >&2 || true; fail "missing width override did not keep saved height"; }
grep -q '^info window_state .*requested_maximized=0 requested_fullscreen=0' \
  "$TMP/m8t19-partial.out" || fail "saved window flags lost on partial override"
pass "M8-T19 saved window state applied; explicit CLI overrides win; bounds preferred"

# Profile dir resolution: TRICH_NATIVE_PROFILE_DIR, explicit --profile-dir, HOME.
PROF_ENV_DIR="$TMP/prof-env-dir"
env -u XDG_CONFIG_HOME TRICH_NATIVE_PROFILE_DIR="$PROF_ENV_DIR" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Env window set --width 430 --height 210 >/dev/null
env XDG_CONFIG_HOME="$PROF_XDG" TRICH_NATIVE_PROFILE_DIR="$PROF_ENV_DIR" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Env --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  --exit-after-ready >"$TMP/m8t19-env-prof.out" 2>"$TMP/m8t19-env-prof.err" || {
  cat "$TMP/m8t19-env-prof.out" "$TMP/m8t19-env-prof.err" >&2 || true
  fail "M8-T19 TRICH_NATIVE_PROFILE_DIR launch failed"
}
grep -q '^info surface=430x210 ' "$TMP/m8t19-env-prof.out" \
  || fail "TRICH_NATIVE_PROFILE_DIR not honored"

PROF_EXPLICIT_DIR="$TMP/prof-explicit-dir"
env -u XDG_CONFIG_HOME TRICH_NATIVE_PROFILE_DIR="$PROF_EXPLICIT_DIR" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Explicit window set --width 445 --height 215 >/dev/null
env XDG_CONFIG_HOME="$PROF_XDG" TRICH_NATIVE_PROFILE_DIR="$TMP/prof-wrong-env" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Explicit --profile-dir "$PROF_EXPLICIT_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-explicit-prof.out" 2>"$TMP/m8t19-explicit-prof.err" || {
  cat "$TMP/m8t19-explicit-prof.out" "$TMP/m8t19-explicit-prof.err" >&2 || true
  fail "M8-T19 --profile-dir launch failed"
}
grep -q '^info surface=445x215 ' "$TMP/m8t19-explicit-prof.out" \
  || fail "--profile-dir did not override TRICH_NATIVE_PROFILE_DIR"

PROF_HOME_FB="$TMP/prof-home-fallback"
mkdir -p "$PROF_HOME_FB"
env -u TRICH_NATIVE_PROFILE_DIR -u XDG_CONFIG_HOME HOME="$PROF_HOME_FB" \
  "$PROF_CLI" --profile Home window set --width 450 --height 225 >/dev/null
[ -f "$PROF_HOME_FB/.config/trich/profile/Home/profile.json" ] \
  || fail "HOME fallback profile store missing"
env -u TRICH_NATIVE_PROFILE_DIR -u XDG_CONFIG_HOME HOME="$PROF_HOME_FB" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Home --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  --exit-after-ready >"$TMP/m8t19-home-prof.out" 2>"$TMP/m8t19-home-prof.err" || {
  cat "$TMP/m8t19-home-prof.out" "$TMP/m8t19-home-prof.err" >&2 || true
  fail "M8-T19 HOME fallback launch failed"
}
grep -q '^info surface=450x225 ' "$TMP/m8t19-home-prof.out" \
  || fail "HOME fallback profile not honored"
pass "M8-T19 profile dir honors TRICH_NATIVE_PROFILE_DIR/--profile-dir/HOME"

# Missing window state, out-of-range state and corrupt state warn/use defaults.
PROF_EMPTY_DIR="$TMP/prof-empty-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Empty --profile-dir "$PROF_EMPTY_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-empty.out" 2>"$TMP/m8t19-empty.err" || {
  cat "$TMP/m8t19-empty.out" "$TMP/m8t19-empty.err" >&2 || true
  fail "M8-T19 missing window state launch failed"
}
grep -q '^info surface=1200x800 ' "$TMP/m8t19-empty.out" \
  || fail "missing window state did not use default dimensions"
if grep -q 'warning: cannot read profile window state' "$TMP/m8t19-empty.err"; then
  fail "missing window state emitted corrupt-profile warning"
fi

PROF_TINY_DIR="$TMP/prof-tiny-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Tiny --profile-dir "$PROF_TINY_DIR" \
  window set --width 10 --height 10 >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Tiny --profile-dir "$PROF_TINY_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-tiny.out" 2>"$TMP/m8t19-tiny.err" || {
  cat "$TMP/m8t19-tiny.out" "$TMP/m8t19-tiny.err" >&2 || true
  fail "M8-T19 invalid-range window state launch failed"
}
grep -q '^info surface=1200x800 ' "$TMP/m8t19-tiny.out" \
  || fail "out-of-range saved window state did not fall back to defaults"
grep -q '^trich: warning: ignoring invalid saved window width' "$TMP/m8t19-tiny.err" \
  || fail "out-of-range saved width warning missing"
grep -q '^trich: warning: ignoring invalid saved window height' "$TMP/m8t19-tiny.err" \
  || fail "out-of-range saved height warning missing"

PROF_CORRUPT_DIR="$TMP/prof-corrupt-dir"
mkdir -p "$PROF_CORRUPT_DIR"
chmod 700 "$PROF_CORRUPT_DIR"
printf 'not a sqlite database\n' >"$PROF_CORRUPT_DIR/profile.json"
chmod 600 "$PROF_CORRUPT_DIR/profile.json"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Corrupt --profile-dir "$PROF_CORRUPT_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-corrupt.out" 2>"$TMP/m8t19-corrupt.err" || {
  cat "$TMP/m8t19-corrupt.out" "$TMP/m8t19-corrupt.err" >&2 || true
  fail "M8-T19 corrupt profile launch failed"
}
grep -q '^info surface=1200x800 ' "$TMP/m8t19-corrupt.out" \
  || fail "corrupt profile did not fall back to default dimensions"
grep -q '^trich: warning: cannot read profile window state' "$TMP/m8t19-corrupt.err" \
  || { cat "$TMP/m8t19-corrupt.err" >&2 || true; fail "corrupt profile warning missing"; }

# Persisted legacy first-launch 800x200 migrates once to the new default;
# a later explicit 800x200 window state is then preserved.
PROF_LEGACY_DIR="$TMP/prof-legacy-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Legacy --profile-dir "$PROF_LEGACY_DIR" \
  window set --width 800 --height 200 >/dev/null
# Remove the new-save marker to emulate a profile persisted by the old default.
sed -i 's/,"window_default_migrated":"1"//' "$PROF_LEGACY_DIR/profile.json"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Legacy --profile-dir "$PROF_LEGACY_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-legacy.out" 2>"$TMP/m8t19-legacy.err" || {
  cat "$TMP/m8t19-legacy.out" "$TMP/m8t19-legacy.err" >&2 || true
  fail "M8-T19 legacy default window migration launch failed"
}
grep -q '^info surface=1200x800 ' "$TMP/m8t19-legacy.out" \
  || fail "persisted legacy default 800x200 did not migrate to 1200x800"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Legacy --profile-dir "$PROF_LEGACY_DIR" \
  window set --width 800 --height 200 >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Legacy --profile-dir "$PROF_LEGACY_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-legacy-explicit.out" 2>"$TMP/m8t19-legacy-explicit.err" || {
  cat "$TMP/m8t19-legacy-explicit.out" "$TMP/m8t19-legacy-explicit.err" >&2 || true
  fail "M8-T19 explicit legacy-size window launch failed"
}
grep -q '^info surface=800x200 ' "$TMP/m8t19-legacy-explicit.out" \
  || fail "explicit saved 800x200 was migrated again"

PROF_REAL_DIR="$TMP/prof-sym-real"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Sym --profile-dir "$PROF_REAL_DIR" \
  window set --width 500 --height 250 >/dev/null
PROF_SYM_DIR="$TMP/prof-sym-link"
ln -s "$PROF_REAL_DIR" "$PROF_SYM_DIR"
SYM_BEFORE=$(sha256sum "$PROF_REAL_DIR/profile.json" | cut -d' ' -f1)
set +e
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Sym --profile-dir "$PROF_SYM_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t19-sym.out" 2>"$TMP/m8t19-sym.err"
sym_rc=$?
set -e
[ "$sym_rc" -eq 2 ] || {
  cat "$TMP/m8t19-sym.out" "$TMP/m8t19-sym.err" >&2 || true
  fail "M8-T19 symlink profile dir launch exit $sym_rc != 2"
}
grep -Fq "trich: warning: profile init error (invalid_profile_dir: profile directory must not be a symlink; $PROF_SYM_DIR/init.json)" \
  "$TMP/m8t19-sym.err" || {
  cat "$TMP/m8t19-sym.err" >&2 || true
  fail "symlink profile dir warning missing"
}
[ "$(sha256sum "$PROF_REAL_DIR/profile.json" | cut -d' ' -f1)" = "$SYM_BEFORE" ] \
  || fail "symlink profile dir launch changed target db"
pass "M8-T19 missing/out-of-range/corrupt window state warns and uses defaults; symlink profile dir exits with warning"

# Host exit bridge round-trip: normal detach (--exit-after-ms) and SIGTERM.
PROF_ROUND_DIR="$TMP/prof-round-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Round --profile-dir "$PROF_ROUND_DIR" \
  window set --width 400 --height 200 >/dev/null
SESS_ROUND="$TMP/sess-round"
SESSIONS+=("$SESS_ROUND")
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Round --profile-dir "$PROF_ROUND_DIR" \
  --runtime "$SESS_ROUND" --work "$WORK_PROF" --no-build \
  --exit-after-ms 150 --width 510 --height 230 \
  >"$TMP/m8t19-round.out" 2>"$TMP/m8t19-round.err" || {
  cat "$TMP/m8t19-round.out" "$TMP/m8t19-round.err" >&2 || true
  fail "M8-T19 bridge round-trip launch failed"
}
grep -q '^info host_detach reason=exit_after_ms' "$TMP/m8t19-round.out" \
  || fail "M8-T19 bridge round-trip host did not detach via exit_after_ms"
ROUND_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Round --profile-dir "$PROF_ROUND_DIR" --json window)
printf '%s\n' "$ROUND_WIN" >"$TMP/m8t19-round-window.json"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const w = j.window
if (!w || w.width !== 510 || w.height !== 230 || w.maximized !== false || w.fullscreen !== false) {
  console.error("unexpected saved window: " + JSON.stringify(w))
  process.exit(1)
}
' "$TMP/m8t19-round-window.json" || {
  cat "$TMP/m8t19-round-window.json" >&2 || true
  fail "M8-T19 bridge round-trip did not update profile window state"
}
for bf in "$SESS_ROUND"/window-state.*.json; do
  [ ! -e "$bf" ] || fail "bridge round-trip left window state bridge $bf"
done

PROF_TERM_DIR="$TMP/prof-term-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Term --profile-dir "$PROF_TERM_DIR" \
  window set --width 400 --height 200 >/dev/null
SESS_TERM="$TMP/sess-term"
SESSIONS+=("$SESS_TERM")
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  "$LAUNCHER" --profile Term --profile-dir "$PROF_TERM_DIR" \
  --runtime "$SESS_TERM" --work "$WORK_PROF" --no-build --width 525 --height 235 \
  >"$TMP/m8t19-term.out" 2>"$TMP/m8t19-term.err" &
LTERM_PID=$!
wait_for_grep "$TMP/m8t19-term.err" '^stage ready ' "M8-T19 SIGTERM host not ready"
kill -TERM "$LTERM_PID" 2>/dev/null || fail "could not SIGTERM launcher for bridge test"
wait_process_dead "$LTERM_PID" || {
  kill -KILL "$LTERM_PID" 2>/dev/null || true
  wait "$LTERM_PID" 2>/dev/null || true
  fail "M8-T19 SIGTERM launcher did not exit"
}
set +e
wait "$LTERM_PID"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  cat "$TMP/m8t19-term.out" "$TMP/m8t19-term.err" >&2 || true
  fail "M8-T19 SIGTERM launcher exit $rc != 0"
}
grep -q '^info host_exit reason=signal sig=15' "$TMP/m8t19-term.out" \
  || fail "M8-T19 host did not handle SIGTERM cleanly"
TERM_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Term --profile-dir "$PROF_TERM_DIR" --json window)
printf '%s\n' "$TERM_WIN" >"$TMP/m8t19-term-window.json"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const w = j.window
if (!w || w.width !== 525 || w.height !== 235 || w.maximized !== false || w.fullscreen !== false) {
  console.error("unexpected saved window: " + JSON.stringify(w))
  process.exit(1)
}
' "$TMP/m8t19-term-window.json" || {
  cat "$TMP/m8t19-term-window.json" >&2 || true
  fail "M8-T19 SIGTERM bridge did not update profile window state"
}
for bf in "$SESS_TERM"/window-state.*.json; do
  [ ! -e "$bf" ] || fail "SIGTERM bridge round-trip left window state bridge $bf"
done
pass "M8-T19 host exit bridge round-trip (detach + SIGTERM) updates profile and cleans up"

# Fake host sandbox: verify exact argv forwarding and invalid/missing bridge
# preservation; service remains the live SESS_PROF service.
FH_SB="$TMP/sandbox-fake-host"
FH_LAUNCHER="$FH_SB/bin/trich"
mkdir -p "$FH_SB/bin" "$FH_SB/host-wayland"
copy_launcher "$FH_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$FH_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$FH_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$FH_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$FH_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$FH_SB/bin/trich-init.mjs"
chmod +x "$FH_LAUNCHER"
install_sandbox_service "$FH_SB"
cat >"$FH_SB/host-wayland/trich-host" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -n "${FAKE_HOST_ARGV:-}" ]; then
  printf '%s\n' "$@" >"$FAKE_HOST_ARGV"
fi
bridge=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--window-state-file" ] && [ "$#" -ge 2 ]; then
    bridge=$2
    shift 2
    continue
  fi
  shift
done
if [ "${FAKE_HOST_MODE:-ok}" = "invalid" ] && [ -n "$bridge" ]; then
  printf 'not-json\n' >"$bridge"
  chmod 600 "$bridge"
fi
if [ "${FAKE_HOST_MODE:-ok}" = "options" ] && [ -n "$bridge" ]; then
  cp "$FAKE_HOST_BRIDGE_FIXTURE" "$bridge"
  chmod 600 "$bridge"
fi
exit "${FAKE_HOST_RC:-0}"
EOF
chmod +x "$FH_SB/host-wayland/trich-host"

PROF_FAKE_DIR="$TMP/prof-fake-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Fake --profile-dir "$PROF_FAKE_DIR" \
  window set '{"width":470,"height":225,"maximized":true,"fullscreen":false}' >/dev/null
FAKE_PID=$(cat "$SESS_PROF/service.pid")
FAKE_TOKEN=$(cat "$SESS_PROF/token")
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  FAKE_HOST_ARGV="$TMP/m8t19-fake-argv.txt" FAKE_HOST_MODE=invalid \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$FH_LAUNCHER" --profile Fake --profile-dir "$PROF_FAKE_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  >"$TMP/m8t19-fake-invalid.out" 2>"$TMP/m8t19-fake-invalid.err" || {
  cat "$TMP/m8t19-fake-invalid.out" "$TMP/m8t19-fake-invalid.err" >&2 || true
  fail "M8-T19 invalid bridge launch failed"
}
node -e '
const fs = require("fs")
const args = fs.readFileSync(process.argv[1], "utf8").split("\n").slice(0, -1)
const val = (f) => { const i = args.indexOf(f); return i >= 0 ? args[i + 1] : null }
if (val("--width") !== "470" || val("--height") !== "225")
  process.exit(1)
if (!args.includes("--maximized") || args.includes("--fullscreen"))
  process.exit(1)
if (!args.includes("--window-state-file"))
  process.exit(1)
if (args.includes("--token-file") === false || argLeak(args, process.argv[2]))
  process.exit(1)
function argLeak(a, t) { return a.some(x => x.includes(t)) }
' "$TMP/m8t19-fake-argv.txt" "$FAKE_TOKEN" || {
  cat "$TMP/m8t19-fake-argv.txt" >&2 || true
  fail "M8-T19 fake host argv missing saved width/height/maximized/bridge"
}
grep -q '^trich: warning: ignoring window state bridge' "$TMP/m8t19-fake-invalid.err" \
  || { cat "$TMP/m8t19-fake-invalid.err" >&2 || true; fail "invalid bridge warning missing"; }
FAKE_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Fake --profile-dir "$PROF_FAKE_DIR" --json window)
printf '%s\n' "$FAKE_WIN" >"$TMP/m8t19-fake-window-invalid.json"
node -e '
const fs = require("fs")
const w = JSON.parse(fs.readFileSync(process.argv[1], "utf8")).window
if (!w || w.width !== 470 || w.height !== 225 || w.maximized !== true || w.fullscreen !== false)
  process.exit(1)
' "$TMP/m8t19-fake-window-invalid.json" \
  || fail "invalid bridge clobbered saved window state"

env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  FAKE_HOST_MODE=missing \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$FH_LAUNCHER" --profile Fake --profile-dir "$PROF_FAKE_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  >"$TMP/m8t19-fake-missing.out" 2>"$TMP/m8t19-fake-missing.err" || {
  cat "$TMP/m8t19-fake-missing.out" "$TMP/m8t19-fake-missing.err" >&2 || true
  fail "M8-T19 missing bridge launch failed"
}
grep -q '^trich: warning: window state bridge missing after host exit' \
  "$TMP/m8t19-fake-missing.err" \
  || { cat "$TMP/m8t19-fake-missing.err" >&2 || true; fail "missing bridge warning missing"; }
FAKE_WIN2=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Fake --profile-dir "$PROF_FAKE_DIR" --json window)
printf '%s\n' "$FAKE_WIN2" >"$TMP/m8t19-fake-window-missing.json"
node -e '
const fs = require("fs")
const w = JSON.parse(fs.readFileSync(process.argv[1], "utf8")).window
if (!w || w.width !== 470 || w.height !== 225 || w.maximized !== true || w.fullscreen !== false)
  process.exit(1)
' "$TMP/m8t19-fake-window-missing.json" \
  || fail "missing bridge clobbered saved window state"
[ "$(cat "$SESS_PROF/service.pid")" = "$FAKE_PID" ] \
  || fail "M8-T19 profile/bridge launch replaced live service pid"
kill -0 "$FAKE_PID" 2>/dev/null || fail "M8-T19 profile/bridge launch stopped live service"
pass "M8-T19 host argv forwarding + invalid/missing bridge preserves saved state"

# Bridge "options" map: changed options persist into profile SQLite opt table;
# invalid map is ignored whole (window preserved), values never leak to logs.
PROF_OPTS_DIR="$TMP/prof-options-dir"
OPTS_SECRET='BRIDGE_OPTIONS_SECRET_6b2d94'
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" \
  window set '{"width":480,"height":240,"maximized":false,"fullscreen":false}' >/dev/null
OPTS_FIXTURE="$TMP/m8t19-options-bridge.json"
node - "$OPTS_FIXTURE" "$OPTS_SECRET" <<'NODE'
const fs = require('fs')
const fixture = process.argv[2]
const secret = process.argv[3]
fs.writeFileSync(fixture, JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 480,
  height: 240,
  maximized: false,
  fullscreen: false,
  size_px: 18,
  theme: 'light',
  options: {
    'core.throwOnWarn.enabled': true,
    'demo.array': [ '/mnt/a', { path: '/mnt/b', ro: true } ],
    'demo.struct': { alpha: 1, beta: 'two' },
    'auth.secret': secret,
  },
}) + '\n')
NODE
chmod 600 "$OPTS_FIXTURE"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  FAKE_HOST_MODE=options FAKE_HOST_BRIDGE_FIXTURE="$OPTS_FIXTURE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$FH_LAUNCHER" --profile Opts --profile-dir "$PROF_OPTS_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  >"$TMP/m8t19-options.out" 2>"$TMP/m8t19-options.err" || {
  cat "$TMP/m8t19-options.out" "$TMP/m8t19-options.err" >&2 || true
  fail "options bridge launch failed"
}
OPTS_BOOL=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get core.throwOnWarn.enabled)
OPTS_ARRAY=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get demo.array)
OPTS_STRUCT=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get demo.struct)
OPTS_SECRET_GET=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get auth.secret)
OPTS_ZOOM=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get core.fontSize)
OPTS_THEME=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get core.theme.mode)
printf '%s\n%s\n%s\n%s\n%s\n%s\n' "$OPTS_BOOL" "$OPTS_ARRAY" "$OPTS_STRUCT" \
  "$OPTS_SECRET_GET" "$OPTS_ZOOM" "$OPTS_THEME" >"$TMP/m8t19-options-opts.jsonl"
node - "$TMP/m8t19-options-opts.jsonl" "$OPTS_SECRET" <<'NODE'
const fs = require('fs')
const rows = fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').map(JSON.parse)
const secret = process.argv[3]
if (rows[0].value !== true) process.exit(1)
if (JSON.stringify(rows[1].value) !== JSON.stringify([ '/mnt/a', { path: '/mnt/b', ro: true } ]))
  process.exit(1)
if (JSON.stringify(rows[2].value) !== JSON.stringify({ alpha: 1, beta: 'two' })) process.exit(1)
if (rows[3].value !== secret) process.exit(1)
if (rows[4].value !== 18) process.exit(1)
if (rows[5].value !== 'light') process.exit(1)
NODE
for f in "$TMP/m8t19-options.out" "$TMP/m8t19-options.err" \
         "$SESS_PROF/host.log" "$SESS_PROF/service.log" "$SESS_PROF/service.argv"; do
  [ -e "$f" ] || continue
  if grep -Fq -- "$OPTS_SECRET" "$f"; then
    fail "M8-T19 bridge option secret leaked into $f"
  fi
done
for bf in "$SESS_PROF"/window-state.*.json; do
  [ ! -e "$bf" ] || fail "M8-T19 options bridge left window state bridge $bf"
done

OPTS_BAD_FIXTURE="$TMP/m8t19-options-bridge-bad.json"
BAD_BRIDGE_SECRET='BAD_BRIDGE_OPTION_SECRET_71f0'
node - "$OPTS_BAD_FIXTURE" "$BAD_BRIDGE_SECRET" <<'NODE'
const fs = require('fs')
const fixture = process.argv[2]
const secret = process.argv[3]
fs.writeFileSync(fixture, JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 500,
  height: 260,
  maximized: true,
  fullscreen: false,
  options: {
    'auth.secret': secret,
    'bad key': 1,
  },
}) + '\n')
NODE
chmod 600 "$OPTS_BAD_FIXTURE"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  FAKE_HOST_MODE=options FAKE_HOST_BRIDGE_FIXTURE="$OPTS_BAD_FIXTURE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$FH_LAUNCHER" --profile Opts --profile-dir "$PROF_OPTS_DIR" \
  --runtime "$SESS_PROF" --work "$WORK_PROF" --no-build \
  >"$TMP/m8t19-options-bad.out" 2>"$TMP/m8t19-options-bad.err" || {
  cat "$TMP/m8t19-options-bad.out" "$TMP/m8t19-options-bad.err" >&2 || true
  fail "invalid options bridge launch failed"
}
grep -q '^trich: warning: ignoring window state bridge: bridge options invalid' \
  "$TMP/m8t19-options-bad.err" || {
  cat "$TMP/m8t19-options-bad.err" >&2 || true
  fail "invalid options bridge warning missing"
}
if grep -Fq -- "$BAD_BRIDGE_SECRET" "$TMP/m8t19-options-bad.out" \
    "$TMP/m8t19-options-bad.err"; then
  fail "invalid options bridge leaked value to output/stderr"
fi
OPTS_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json window)
OPTS_BAD_SECRET_GET=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Opts --profile-dir "$PROF_OPTS_DIR" --json opt get auth.secret)
printf '%s\n%s\n' "$OPTS_WIN" "$OPTS_BAD_SECRET_GET" >"$TMP/m8t19-options-after-bad.jsonl"
node - "$TMP/m8t19-options-after-bad.jsonl" "$OPTS_SECRET" <<'NODE'
const fs = require('fs')
const rows = fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').map(JSON.parse)
const secret = process.argv[3]
const w = rows[0].window
if (!w || w.width !== 480 || w.height !== 240 || w.maximized !== false || w.fullscreen !== false)
  process.exit(1)
if (rows[1].value !== secret) process.exit(1)
NODE
pass "M8-T19 options bridge map persists to profile opt table; invalid map ignored without leaks"

# status/logs unaffected by --profile option; token/secret non-leak.
set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_PROF" --profile Work >"$TMP/m8t19-status.out" 2>"$TMP/m8t19-status.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "M8-T19 status with --profile exit $rc != 0"
grep -q '^running pid=' "$TMP/m8t19-status.out" || fail "M8-T19 status output missing running"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_PROF" --profile Work --lines 3 \
  >"$TMP/m8t19-logs.out" 2>"$TMP/m8t19-logs.err" || fail "M8-T19 logs with --profile failed"
TOK_PROF=$(cat "$SESS_PROF/token")
TOK_ROUND=$(cat "$SESS_ROUND/token")
TOK_TERM=$(cat "$SESS_TERM/token")
for f in "$TMP"/m8t19-*.out "$TMP"/m8t19-*.err \
         "$SESS_PROF/service.log" "$SESS_PROF/service.argv" \
         "$SESS_ROUND/service.log" "$SESS_ROUND/service.argv" \
         "$SESS_TERM/service.log" "$SESS_TERM/service.argv" \
         "$WORK_PROF_DB" "$PROF_ROUND_DIR/profile.json" "$PROF_TERM_DIR/profile.json" \
         "$PROF_FAKE_DIR/profile.json"; do
  [ -e "$f" ] || continue
  for tok in "$TOK_PROF" "$TOK_ROUND" "$TOK_TERM"; do
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "M8-T19 token leaked into $f"
    fi
  done
  if grep -Fq -- "$PROF_SECRET" "$f" 2>/dev/null; then
    fail "M8-T19 profile secret leaked into $f"
  fi
done
pass "M8-T19 status/logs unaffected; no token/profile-secret leakage"


# 48. M8-T22 launcher host.log capture/permissions/token safety and profile zoom
#     persistence (core.fontSize opt) + explicit --size override.
HOSTLOG_PROF_DIR="$TMP/prof-hostlog-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Hostlog --profile-dir "$HOSTLOG_PROF_DIR" \
  window set --width 500 --height 220 >/dev/null
SESS_HLOG="$TMP/sess-hostlog"
SESSIONS+=("$SESS_HLOG")
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Hostlog --profile-dir "$HOSTLOG_PROF_DIR" \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t22-hlog.out" 2>"$TMP/m8t22-hlog.err" || {
  cat "$TMP/m8t22-hlog.out" "$TMP/m8t22-hlog.err" >&2 || true
  fail "M8-T22 host.log launch failed"
}
HLOG="$SESS_HLOG/host.log"
[ -f "$HLOG" ] || fail "M8-T22 host.log missing"
[ "$(stat -c %a "$HLOG")" = 600 ] || fail "M8-T22 host.log mode != 600"
grep -q '^=== host launch ' "$HLOG" || { cat "$HLOG" >&2 || true; fail "M8-T22 host.log launch header missing"; }
grep -q '^host: ' "$HLOG" || { cat "$HLOG" >&2 || true; fail "M8-T22 host.log argv line missing"; }
grep -q '^stage ready ' "$HLOG" || { cat "$HLOG" >&2 || true; fail "M8-T22 host.log missing stderr stage output"; }
grep -q '^info ' "$HLOG" || { cat "$HLOG" >&2 || true; fail "M8-T22 host.log missing stdout output"; }
grep -q '^=== host exit code=0 signal=- ===$' "$HLOG" \
  || { tail -5 "$HLOG" >&2 || true; fail "M8-T22 host.log exit status missing"; }
HLOG_TOK=$(cat "$SESS_HLOG/token")
if grep -Fq -- "$HLOG_TOK" "$HLOG"; then fail "M8-T22 host.log leaked token"; fi
printf 'sentinel\n' >"$TMP/m8t22-hlog-target"
ln -s "$TMP/m8t22-hlog-target" "$SESS_HLOG/host.log.lnk" 2>/dev/null || true
rm -f "$HLOG"
ln -s "$TMP/m8t22-hlog-target" "$HLOG"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Hostlog --profile-dir "$HOSTLOG_PROF_DIR" \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t22-hlog-link.out" 2>"$TMP/m8t22-hlog-link.err" || {
  cat "$TMP/m8t22-hlog-link.out" "$TMP/m8t22-hlog-link.err" >&2 || true
  fail "M8-T22 symlink host.log launch failed"
}
grep -q 'cannot write host log' "$TMP/m8t22-hlog-link.err" \
  || { cat "$TMP/m8t22-hlog-link.err" >&2 || true; fail "M8-T22 symlink host.log warning missing"; }
[ -L "$HLOG" ] || fail "M8-T22 symlink host.log was replaced"
[ "$(cat "$TMP/m8t22-hlog-target")" = sentinel ] || fail "M8-T22 symlink host.log target changed"
rm -f "$HLOG"
[ "$(cat "$TMP/m8t22-hlog-target")" = sentinel ] || fail "M8-T22 symlink target changed"
pass "M8-T22 launcher host.log capture/exit status/mode/0600/symlink refusal"

PROF_ZOOM_DIR="$TMP/prof-zoom-dir"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Zoom --profile-dir "$PROF_ZOOM_DIR" \
  opt set core.fontSize 18 >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Zoom --profile-dir "$PROF_ZOOM_DIR" \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t22-zoom.out" 2>"$TMP/m8t22-zoom.err" || {
  cat "$TMP/m8t22-zoom.out" "$TMP/m8t22-zoom.err" >&2 || true
  fail "M8-T22 saved zoom launch failed"
}
grep -q '^info text=.*size_px=18 ' "$TMP/m8t22-zoom.out" \
  || { cat "$TMP/m8t22-zoom.out" >&2 || true; fail "M8-T22 saved zoom not applied"; }
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Zoom --profile-dir "$PROF_ZOOM_DIR" --size 20 \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t22-zoom-override.out" 2>"$TMP/m8t22-zoom-override.err" || {
  cat "$TMP/m8t22-zoom-override.out" "$TMP/m8t22-zoom-override.err" >&2 || true
  fail "M8-T22 explicit zoom override launch failed"
}
grep -q '^info text=.*size_px=20 ' "$TMP/m8t22-zoom-override.out" \
  || { cat "$TMP/m8t22-zoom-override.out" >&2 || true; fail "M8-T22 explicit --size did not override saved zoom"; }
ZOOM_OPT=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Zoom --profile-dir "$PROF_ZOOM_DIR" --json opt get core.fontSize)
printf '%s\n' "$ZOOM_OPT" >"$TMP/m8t22-zoom-opt.json"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.value !== 18) process.exit(1)
' "$TMP/m8t22-zoom-opt.json" || fail "M8-T22 exit-after-ready changed saved zoom"
cat >"$TMP/m8t22-zoom-script.txt" <<'EOF'
key C-=
EOF
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Zoom --profile-dir "$PROF_ZOOM_DIR" --script "$TMP/m8t22-zoom-script.txt" \
  --exit-after-ms 150 \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build \
  >"$TMP/m8t22-zoom-save.out" 2>"$TMP/m8t22-zoom-save.err" || {
  cat "$TMP/m8t22-zoom-save.out" "$TMP/m8t22-zoom-save.err" >&2 || true
  fail "M8-T22 zoom bridge save launch failed"
}
grep -q '^info host_zoom size_px=19 ' "$TMP/m8t22-zoom-save.out" \
  || { grep 'host_zoom' "$TMP/m8t22-zoom-save.out" >&2 || true; fail "M8-T22 zoom step missing"; }
ZOOM_SAVED=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Zoom --profile-dir "$PROF_ZOOM_DIR" --json opt get core.fontSize)
printf '%s\n' "$ZOOM_SAVED" >"$TMP/m8t22-zoom-saved.json"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.value !== 19) process.exit(1)
' "$TMP/m8t22-zoom-saved.json" || fail "M8-T22 host exit bridge did not save zoom opt"
for bf in "$SESS_HLOG"/window-state.*.json; do
  [ ! -e "$bf" ] || fail "M8-T22 zoom bridge left window state bridge $bf"
done
pass "M8-T22 profile zoom core.fontSize applied/overridden and saved via host bridge"

PROF_THEME_DIR="$TMP/prof-theme-dir"
cat >"$TMP/m8t22-theme-script.txt" <<'EOF'
theme light
EOF
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Theme --profile-dir "$PROF_THEME_DIR" \
  --script "$TMP/m8t22-theme-script.txt" --exit-after-ms 150 \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build \
  >"$TMP/m8t22-theme-save.out" 2>"$TMP/m8t22-theme-save.err" || {
  cat "$TMP/m8t22-theme-save.out" "$TMP/m8t22-theme-save.err" >&2 || true
  fail "M8-T22 theme bridge save launch failed"
}
grep -q '^info host_theme theme=light source=script$' "$TMP/m8t22-theme-save.out" \
  || { cat "$TMP/m8t22-theme-save.out" >&2 || true; fail "M8-T22 theme script step missing"; }
THEME_SAVED=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Theme --profile-dir "$PROF_THEME_DIR" --json opt get core.theme.mode)
printf '%s\n' "$THEME_SAVED" >"$TMP/m8t22-theme-saved.json"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.value !== "light") process.exit(1)
' "$TMP/m8t22-theme-saved.json" || fail "M8-T22 host exit bridge did not save theme opt"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Theme --profile-dir "$PROF_THEME_DIR" \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t22-theme-restart.out" 2>"$TMP/m8t22-theme-restart.err" || {
  cat "$TMP/m8t22-theme-restart.out" "$TMP/m8t22-theme-restart.err" >&2 || true
  fail "M8-T22 saved theme restart launch failed"
}
grep -q '^info host_theme theme=light source=profile$' "$TMP/m8t22-theme-restart.out" \
  || { cat "$TMP/m8t22-theme-restart.out" >&2 || true; fail "M8-T22 saved theme not restored after restart"; }
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Theme --profile-dir "$PROF_THEME_DIR" --theme dark \
  --runtime "$SESS_HLOG" --work "$WORK_PROF" --no-build --exit-after-ready \
  >"$TMP/m8t22-theme-override.out" 2>"$TMP/m8t22-theme-override.err" || {
  cat "$TMP/m8t22-theme-override.out" "$TMP/m8t22-theme-override.err" >&2 || true
  fail "M8-T22 explicit theme override launch failed"
}
grep -q '^info host_theme theme=dark source=flag$' "$TMP/m8t22-theme-override.out" \
  || { cat "$TMP/m8t22-theme-override.out" >&2 || true; fail "M8-T22 explicit --theme did not override saved theme"; }
THEME_AFTER=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$PROF_XDG" HOME="$PROF_HOME" \
  "$PROF_CLI" --profile Theme --profile-dir "$PROF_THEME_DIR" --json opt get core.theme.mode)
printf '%s\n' "$THEME_AFTER" >"$TMP/m8t22-theme-after.json"
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.value !== "light") process.exit(1)
' "$TMP/m8t22-theme-after.json" || fail "M8-T22 exit-after-ready changed saved theme"
pass "M8-T22 profile theme core.theme.mode saved/restored/overridden via host bridge"


# 49. Profile config integration: load declarative init.json via the Go loader into
#     deterministic runtime profile-config.json (0600), forward --profile-config
#     and --work to service+host, explicit CLI precedence, cleanup on host exit
#     and stop, invalid-config warning/fallback, and secret/token non-leak.
LA_SB="$TMP/sandbox-profile-config"
LA_LAUNCHER="$LA_SB/bin/trich"
LA_SVC="$LA_SB/logic-go/trich-service"
LA_HOST="$LA_SB/host-wayland/trich-host"
LA_REAL_BIN="$REPO_ROOT/logic-go/.build/trich-service"
mkdir -p "$LA_SB/bin" "$LA_SB/logic-go/.build" \
         "$LA_SB/host-wayland"
copy_launcher "$LA_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$LA_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$LA_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$LA_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$LA_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$LA_SB/bin/trich-init.mjs"
chmod +x "$LA_LAUNCHER"
cp "$REPO_ROOT/logic-go/go.mod" "$LA_SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$LA_SB/logic-go/Makefile"
copy_logic_go_sources "$LA_SB/logic-go"
cat >"$LA_SVC" <<EOF
#!/usr/bin/env bash
set -euo pipefail
if [ -n "\${FAKE_SVC_ARGV:-}" ]; then
  printf '%s\n' "\$@" >"\$FAKE_SVC_ARGV"
fi
args=()
skip=0
for a in "\$@"; do
  if [ "\$skip" -eq 1 ]; then skip=0; continue; fi
  if [ "\$a" = "--profile-config" ]; then skip=1; continue; fi
  args+=("\$a")
done
exec "$LA_REAL_BIN" "\${args[@]}"
EOF
chmod +x "$LA_SVC"
cp "$LA_REAL_BIN" "$LA_SB/logic-go/.build/trich-service"
chmod +x "$LA_SB/logic-go/.build/trich-service"
cat >"$LA_HOST" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -n "${FAKE_HOST_ARGV:-}" ]; then
  printf '%s\n' "$@" >"$FAKE_HOST_ARGV"
fi
cfg=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--profile-config" ] && [ "$#" -ge 2 ]; then
    cfg=$2
    shift 2
    continue
  fi
  shift
done
if [ -n "$cfg" ] && [ -f "$cfg" ]; then
  if [ -n "${FAKE_HOST_CONFIG_COPY:-}" ]; then
    cp "$cfg" "$FAKE_HOST_CONFIG_COPY"
  fi
  if [ -n "${FAKE_HOST_MODE_OUT:-}" ]; then
    stat -c %a "$cfg" >"$FAKE_HOST_MODE_OUT"
  fi
fi
exit "${FAKE_HOST_RC:-0}"
EOF
chmod +x "$LA_HOST"

LA_PROF="$TMP/la-profile"
LA_WORK="$TMP/la-work"
LA_MARK="$TMP/la-mark"
mkdir -p "$LA_PROF" "$LA_WORK" "$LA_MARK"
chmod 700 "$LA_PROF"
printf 'placeholder\n' >"$LA_WORK/a.txt"
LA_SECRET='PROFILE_OPT_SECRET_SENTINEL_8a71'
cat >"$LA_PROF/init.json" <<EOF
{
  "schema": "trich-init-input/v1",
  "options": { "core.fontSize": 22, "auth.secret": "$LA_SECRET" },
  "go": [ { "key": "C-c g", "name": "go work", "path": "$LA_WORK/a.txt" } ],
  "bindings": [ { "key": "C-c s", "command": "save" }, { "key": "q", "command": "quit", "surfaces": [ "processes" ] } ],
  "places": [ { "name": "Mark", "path": "$LA_MARK", "key": "C-c m" } ],
  "roots": [ "$LA_MARK" ]
}
EOF
chmod 600 "$LA_PROF/init.json"

LA_SESS="$TMP/sess-la-profile"
SESSIONS+=("$LA_SESS")
FAKE_SVC1="$TMP/la-svc-argv.txt"
FAKE_HOST1="$TMP/la-host-argv.txt"
FAKE_CFG_COPY="$TMP/la-profile-config.json"
FAKE_CFG_MODE="$TMP/la-profile-config.mode"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" \
  FAKE_SVC_ARGV="$FAKE_SVC1" FAKE_HOST_ARGV="$FAKE_HOST1" \
  FAKE_HOST_CONFIG_COPY="$FAKE_CFG_COPY" FAKE_HOST_MODE_OUT="$FAKE_CFG_MODE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$LA_LAUNCHER" --profile Work --profile-dir "$LA_PROF" \
  --runtime "$LA_SESS" --work "$LA_WORK" --no-build --exit-after-ready \
  --theme light --size 20 \
  >"$TMP/la-run1.out" 2>"$TMP/la-run1.err" || {
  cat "$TMP/la-run1.out" "$TMP/la-run1.err" >&2 || true
  fail "profile config launch failed"
}
[ -f "$FAKE_CFG_COPY" ] || fail "profile config file not visible to host"
[ "$(cat "$FAKE_CFG_MODE")" = "600" ] || {
  cat "$FAKE_CFG_MODE" >&2 || true
  fail "runtime profile config mode != 600"
}
[ ! -e "$LA_SESS/profile-config.json" ] || fail "host exit left profile-config.json"
grep -Fq -- '--profile-config' "$FAKE_SVC1" || fail "service argv missing --profile-config"
grep -Fq -- "$LA_SESS/profile-config.json" "$FAKE_SVC1" || fail "service argv missing profile config path"
grep -Fq -- '"--profile-config"' "$LA_SESS/service.argv" || fail "service.argv missing --profile-config"
grep -Fq -- '--profile-config' "$FAKE_HOST1" || fail "host argv missing --profile-config"
! grep -Fq -- '--work' "$FAKE_HOST1" || fail "host argv retained removed --work flag"
grep -Fq -- '--theme' "$FAKE_HOST1" || fail "host argv missing explicit --theme"
node - "$FAKE_HOST1" "$TMP/la-run1.out" "$FAKE_CFG_COPY" "$LA_SECRET" <<'NODE'
const fs = require('fs')
const args = fs.readFileSync(process.argv[2], 'utf8').split('\n').slice(0, -1)
const out = fs.readFileSync(process.argv[3], 'utf8')
const cfg = JSON.parse(fs.readFileSync(process.argv[4], 'utf8'))
const secret = process.argv[5]
function fail(m) { console.error('launcher profile assert: ' + m); process.exit(1) }
const idx = args.indexOf('--size')
if (idx < 0 || args[idx + 1] !== '20') fail('explicit --size 20 not forwarded')
if (args.filter(a => a === '--size').length !== 1) fail('multiple --size flags')
if (args.indexOf('--profile-config') < 0) fail('missing --profile-config')
if (cfg.schema !== 'trich-init/v1' || cfg.profile !== 'Work') fail('schema/profile')
if (!cfg.options || cfg.options['core.fontSize'] !== 22) fail('font option')
if (cfg.options['auth.secret'] !== secret) fail('option value missing')
const cmds = Object.fromEntries(cfg.commands.map(c => [c.name, c]))
if (!cmds['go work'] || !cmds['go mark']) fail('go commands missing')
if (!cfg.bindings.some(b => b.key === 'C-c m' && b.command === 'go mark')) fail('binding missing')
if (!cfg.bindings.some(b => b.key === 'q' && b.command === 'quit'
  && JSON.stringify(b.surfaces) === '["processes"]')) fail('scoped binding surfaces missing')
if (!cfg.places.some(p => p.name === 'Mark')) fail('place missing')
if (!cfg.roots.length) fail('roots missing')
if (out.includes(secret)) fail('option secret leaked to stdout')
NODE
if grep -Fq -- "$LA_SECRET" "$TMP/la-run1.err" "$FAKE_SVC1" "$FAKE_HOST1" \
    "$LA_SESS/service.log" "$LA_SESS/service.argv" "$LA_SESS/host.log"; then
  fail "profile option secret leaked into argv/log/stderr"
fi
LA_TOKEN=$(cat "$LA_SESS/token")
if grep -Fq -- "$LA_TOKEN" "$TMP/la-run1.out" "$TMP/la-run1.err" "$FAKE_CFG_COPY" \
    "$LA_SESS/service.log" "$LA_SESS/service.argv" "$LA_SESS/host.log"; then
  fail "profile launch leaked capability token"
fi
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR "$LA_LAUNCHER" status --runtime "$LA_SESS" \
  >"$TMP/la-status.out" 2>"$TMP/la-status.err"
if grep -Fq -- "$LA_SECRET" "$TMP/la-status.out" "$TMP/la-status.err"; then
  fail "profile status leaked option secret"
fi

# Reuse with no explicit --size: saved zoom (bridge/store) wins over profile opt.
FAKE_SVC2="$TMP/la-svc-argv2.txt"
FAKE_HOST2="$TMP/la-host-argv2.txt"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" \
  FAKE_SVC_ARGV="$FAKE_SVC2" FAKE_HOST_ARGV="$FAKE_HOST2" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$LA_LAUNCHER" --profile Work --profile-dir "$LA_PROF" \
  --runtime "$LA_SESS" --work "$LA_WORK" --no-build --exit-after-ready \
  >"$TMP/la-run2.out" 2>"$TMP/la-run2.err" || {
  cat "$TMP/la-run2.out" "$TMP/la-run2.err" >&2 || true
  fail "profile config reuse launch failed"
}
node - "$FAKE_HOST2" <<'NODE'
const fs = require('fs')
const args = fs.readFileSync(process.argv[2], 'utf8').split('\n').slice(0, -1)
const idx = args.indexOf('--size')
if (idx < 0 || args[idx + 1] !== '22')
  process.exit(1)
if (args.filter(a => a === '--size').length !== 1)
  process.exit(1)
NODE
[ ! -e "$LA_SESS/profile-config.json" ] || fail "reuse host exit left profile-config.json"

# Seed a stale managed profile config and stop: stop cleans it with runtime.
printf '{"schema":"trich-init/v1","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}\n' \
  >"$LA_SESS/profile-config.json"
chmod 600 "$LA_SESS/profile-config.json"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$LA_LAUNCHER" stop \
  --no-restore-save --runtime "$LA_SESS" \
  >"$TMP/la-stop.out" 2>"$TMP/la-stop.err" || {
  cat "$TMP/la-stop.out" "$TMP/la-stop.err" >&2 || true
  fail "profile config stop cleanup failed"
}
[ ! -e "$LA_SESS/profile-config.json" ] || fail "stop left managed profile-config.json"
pass "profile config launch load/0600/forward/precedence/cleanup/non-leak"

# Invalid/unsafe init.json exits launch with a warning before side effects.
LA_BAD="$TMP/la-bad-profile"
LA_BAD_SECRET='BAD_INIT_SECRET_SENTINEL_3c2f'
mkdir -p "$LA_BAD"
chmod 700 "$LA_BAD"
cat >"$LA_BAD/init.json" <<EOF
{"schema":"trich-init-input/v1","options":{"auth.secret":"$LA_BAD_SECRET",}}
EOF
chmod 600 "$LA_BAD/init.json"
LA_SESS_BAD="$TMP/sess-la-bad"
FAKE_SVC_BAD="$TMP/la-svc-bad.txt"
FAKE_HOST_BAD="$TMP/la-host-bad.txt"
set +e
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" \
  FAKE_SVC_ARGV="$FAKE_SVC_BAD" FAKE_HOST_ARGV="$FAKE_HOST_BAD" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$LA_LAUNCHER" --profile Bad --profile-dir "$LA_BAD" \
  --runtime "$LA_SESS_BAD" --work "$LA_WORK" --no-build --exit-after-ready \
  >"$TMP/la-bad.out" 2>"$TMP/la-bad.err"
la_bad_rc=$?
set -e
[ "$la_bad_rc" -eq 2 ] || {
  cat "$TMP/la-bad.out" "$TMP/la-bad.err" >&2 || true
  fail "invalid profile init launch exit $la_bad_rc != 2"
}
grep -Fq "trich: warning: profile init error (invalid_init_json: init file is not valid JSON; $LA_BAD/init.json)" \
  "$TMP/la-bad.err" || {
  cat "$TMP/la-bad.err" >&2 || true
  fail "invalid profile init warning missing"
}
[ ! -e "$FAKE_SVC_BAD" ] && [ ! -e "$FAKE_HOST_BAD" ] \
  || fail "invalid profile init spawned service/host"
[ ! -e "$LA_SESS_BAD" ] || fail "invalid profile init created runtime state"
if grep -Fq -- "$LA_BAD_SECRET" "$TMP/la-bad.out" "$TMP/la-bad.err"; then
  fail "invalid profile config leaked secret"
fi
pass "invalid profile init exits with warning without side effects or secret leak"

# Global init validation/unsafe dir exits launch with warning before side effects.
LA_GI_XDG="$TMP/la-gi-xdg"
LA_GI_HOME="$TMP/la-gi-home"
LA_GI_DIR="$LA_GI_XDG/trich"
LA_GI_PROF="$TMP/la-gi-prof"
LA_GI_SESS="$TMP/sess-la-gi-bad"
LA_GI_SECRET='GLOBAL_INIT_SECRET_SENTINEL_5f21'
mkdir -p "$LA_GI_HOME" "$LA_GI_DIR" "$LA_GI_PROF"
chmod 700 "$LA_GI_HOME" "$LA_GI_XDG" "$LA_GI_DIR" "$LA_GI_PROF"
cat >"$LA_GI_DIR/init.json" <<EOF
{"schema":"trich-init-input/v1","options":{"auth.secret":"$LA_GI_SECRET",}}
EOF
chmod 600 "$LA_GI_DIR/init.json"
set +e
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$LA_GI_XDG" HOME="$LA_GI_HOME" \
  FAKE_SVC_ARGV="$TMP/la-gi-svc.txt" FAKE_HOST_ARGV="$TMP/la-gi-host.txt" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$LA_LAUNCHER" --profile Main --profile-dir "$LA_GI_PROF" \
  --runtime "$LA_GI_SESS" --work "$LA_WORK" --no-build --exit-after-ready \
  >"$TMP/la-gi-bad.out" 2>"$TMP/la-gi-bad.err"
la_gi_rc=$?
set -e
[ "$la_gi_rc" -eq 2 ] || {
  cat "$TMP/la-gi-bad.out" "$TMP/la-gi-bad.err" >&2 || true
  fail "invalid global init launch exit $la_gi_rc != 2"
}
grep -Fq "trich: warning: global init config invalid (global_init_invalid; invalid_init_json: global init config is invalid; reason: init file is not valid JSON; $LA_GI_DIR/init.json)" \
  "$TMP/la-gi-bad.err" || {
  cat "$TMP/la-gi-bad.err" >&2 || true
  fail "invalid global init warning missing"
}
[ ! -e "$TMP/la-gi-svc.txt" ] && [ ! -e "$TMP/la-gi-host.txt" ] \
  || fail "invalid global init spawned service/host"
[ ! -e "$LA_GI_SESS" ] || fail "invalid global init created runtime state"
if grep -Fq -- "$LA_GI_SECRET" "$TMP/la-gi-bad.out" "$TMP/la-gi-bad.err"; then
  fail "invalid global init leaked secret"
fi
printf '{"schema":"trich-init-input/v1"}\n' >"$LA_GI_DIR/init.json"
chmod 600 "$LA_GI_DIR/init.json"
chmod 755 "$LA_GI_DIR"
set +e
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$LA_GI_XDG" HOME="$LA_GI_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$LA_LAUNCHER" --profile Main --profile-dir "$LA_GI_PROF" \
  --runtime "$LA_GI_SESS" --work "$LA_WORK" --no-build --exit-after-ready \
  >"$TMP/la-gi-unsafe.out" 2>"$TMP/la-gi-unsafe.err"
la_gi_rc=$?
set -e
[ "$la_gi_rc" -eq 2 ] || {
  cat "$TMP/la-gi-unsafe.out" "$TMP/la-gi-unsafe.err" >&2 || true
  fail "unsafe global init dir launch exit $la_gi_rc != 2"
}
grep -Fq "trich: warning: global init config unsafe (global_init_invalid; global init directory is unsafe; reason: directory $LA_GI_DIR mode 755 is accessible to group/other (expected 700); $LA_GI_DIR/init.json)" \
  "$TMP/la-gi-unsafe.err" || {
  cat "$TMP/la-gi-unsafe.err" >&2 || true
  fail "unsafe global init dir warning missing"
}
[ ! -e "$LA_GI_SESS" ] || fail "unsafe global init dir created runtime state"
chmod 700 "$LA_GI_DIR"
pass "global init validation/unsafe dir exits with warning without side effects"

# 50. Profile diagnostics: doctor/status read-only profile health (dir/db
#     mode safety, init validity counts, effective commands/bindings/places/
#     roots, code.mounts.extra value:0/ro summary, managed runtime files),
#     corrupt/symlink/unsafe handling, no secret/token leakage, and no writes
#     to runtime/profile/DB/init.
grep -q 'code.mounts.extra' "$TMP/help.out" || fail "--help missing profile mounts diagnostics"
grep -q 'profile-config.json' "$TMP/help.out" || fail "--help missing managed profile config docs"
grep -q 'opencode-mounts-extra.json' "$TMP/help.out" || fail "--help missing managed mounts docs"
grep -q 'profile health object' "$TMP/help.out" || fail "--help missing status profile JSON docs"
grep -q 'value:0' "$TMP/help.out" || fail "--help missing mounts value:0 docs"
grep -q 'ro:1' "$TMP/help.out" || fail "--help missing mounts ro docs"

DIAG_HOME="$TMP/diag-home"
DIAG_XDG="$TMP/diag-xdg"
DIAG_WORK="$TMP/diag-work"
DIAG_RO="$TMP/diag-ro"
DIAG_SECRET='DIAG_INIT_SECRET_SENTINEL_f31c'
DIAG_MOUNT_SECRET='DIAG_MOUNT_SECRET_SENTINEL_b72d'
DIAG_BAD_SECRET='DIAG_BAD_INIT_SECRET_SENTINEL_91a2'
DIAG_CORRUPT_SECRET='DIAG_CORRUPT_DB_SECRET_SENTINEL_5d6e'
DIAG_SYM_SECRET='DIAG_SYM_INIT_SECRET_SENTINEL_47b8'
DIAG_MANAGED_SECRET='DIAG_MANAGED_PROFILE_SECRET_SENTINEL_c9e0'
DIAG_MANAGED_MOUNT_SECRET='DIAG_MANAGED_MOUNT_SECRET_SENTINEL_3a7f'
mkdir -p "$DIAG_HOME" "$DIAG_XDG" "$DIAG_WORK" "$DIAG_RO" "$TMP/$DIAG_MOUNT_SECRET"
chmod 700 "$DIAG_HOME" "$DIAG_XDG" "$DIAG_WORK" "$DIAG_RO" "$TMP/$DIAG_MOUNT_SECRET"
DIAG_MOUNT_DIR="$TMP/$DIAG_MOUNT_SECRET"

diag_no_leak() {
  local label=$1
  shift
  local f
  for f in "$@"; do
    [ -e "$f" ] || continue
    for s in "$DIAG_SECRET" "$DIAG_MOUNT_SECRET" "$DIAG_BAD_SECRET" \
             "$DIAG_CORRUPT_SECRET" "$DIAG_SYM_SECRET" "$DIAG_MANAGED_SECRET" \
             "$DIAG_MANAGED_MOUNT_SECRET" "${JSON_TOKEN:-none}" "${TOKEN1:-none}"; do
      if grep -Fq -- "$s" "$f" 2>/dev/null; then
        fail "$label leaked secret into $f"
      fi
    done
  done
}

diag_doctor() {
  local out=$1
  local err=$2
  local rt=$3
  local name=$4
  local dir=$5
  local rc=0
  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR -u TRICH_NATIVE_PROFILE_DIR \
    HOME="$DIAG_HOME" XDG_CONFIG_HOME="$DIAG_XDG" GO="$DOC_GO" timeout 10 \
    "$DOC_LAUNCHER" doctor --runtime "$rt" --profile "$name" \
    --profile-dir "$dir" >"$out" 2>"$err" || rc=$?
  return "$rc"
}

diag_status_json() {
  local out=$1
  local err=$2
  local rt=$3
  local name=$4
  local dir=$5
  local rc=0
  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR -u TRICH_NATIVE_PROFILE_DIR \
    HOME="$DIAG_HOME" XDG_CONFIG_HOME="$DIAG_XDG" timeout 10 \
    "$DOC_LAUNCHER" status --runtime "$rt" --profile "$name" \
    --profile-dir "$dir" --json >"$out" 2>"$err" || rc=$?
  return "$rc"
}

# 50a. Valid profile + init: counts, mounts value:0/ro, read-only no DB/runtime.
DIAG_PROF="$TMP/diag-profile-valid"
DIAG_RT="$TMP/diag-rt-valid"
mkdir -p "$DIAG_PROF"
chmod 700 "$DIAG_PROF"
cat >"$DIAG_PROF/init.json" <<EOF
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 19,
    "auth.secret": "$DIAG_SECRET",
    "code.mounts.extra": [
      { "path": "$DIAG_WORK", "value": 0 },
      { "path": "$DIAG_MOUNT_DIR", "ro": 1 },
      "$DIAG_RO"
    ]
  },
  "go": [ { "key": "C-c g", "name": "go work", "path": "$DIAG_WORK" } ],
  "bindings": [ { "key": "C-c s", "command": "save" } ],
  "places": [ { "name": "Mark", "path": "$DIAG_RO", "key": "C-c m" } ],
  "roots": [ "$DIAG_WORK" ]
}
EOF
chmod 600 "$DIAG_PROF/init.json"
DIAG_PROF_BEFORE=$(snapshot_tree "$DIAG_PROF")
if diag_doctor "$TMP/diag-valid-doctor.out" "$TMP/diag-valid-doctor.err" \
    "$DIAG_RT" Work "$DIAG_PROF"; then
  :
else
  cat "$TMP/diag-valid-doctor.out" "$TMP/diag-valid-doctor.err" >&2 || true
  fail "doctor valid profile+init exited nonzero"
fi
grep -Fq "[ok] profile: Work dir=$DIAG_PROF (mode 0700)" "$TMP/diag-valid-doctor.out" \
  || fail "doctor valid profile line missing"
grep -Fq "[info] profile store: absent ($DIAG_PROF/profile.json; created on launch)" \
  "$TMP/diag-valid-doctor.out" || fail "doctor valid db absent line missing"
grep -Fq "[ok] profile init: valid ($DIAG_PROF/init.json; options=3 commands=2 bindings=3 places=1 roots=2 warnings=0)" \
  "$TMP/diag-valid-doctor.out" || fail "doctor valid init summary missing"
grep -Fq "[ok] profile effective: source=init options=3 commands=2 bindings=3 places=1 roots=2" \
  "$TMP/diag-valid-doctor.out" || fail "doctor valid effective counts missing"
grep -Fq "[ok] profile mounts code.mounts.extra: count=3 valid=3 disabled=1 read-only=1" \
  "$TMP/diag-valid-doctor.out" || fail "doctor valid mounts value:0/ro summary missing"
grep -Fq "[info] runtime profile-config: absent ($DIAG_RT/profile-config.json)" \
  "$TMP/diag-valid-doctor.out" || fail "doctor valid profile-config absent missing"
grep -Fq "[info] runtime mounts config: absent ($DIAG_RT/opencode-mounts-extra.json)" \
  "$TMP/diag-valid-doctor.out" || fail "doctor valid mounts config absent missing"
grep -q '^doctor: ok ' "$TMP/diag-valid-doctor.out" || fail "doctor valid summary not ok"
[ ! -e "$DIAG_PROF/profile.json" ] || fail "doctor valid created profile.json"
[ ! -e "$DIAG_RT" ] || fail "doctor valid created runtime dir"
[ "$(snapshot_tree "$DIAG_PROF")" = "$DIAG_PROF_BEFORE" ] \
  || fail "doctor valid modified profile dir/init"
diag_no_leak "doctor valid" "$TMP/diag-valid-doctor.out" "$TMP/diag-valid-doctor.err"

set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$DIAG_HOME" XDG_CONFIG_HOME="$DIAG_XDG" timeout 10 \
  "$DOC_LAUNCHER" status --runtime "$DIAG_RT" --profile Work \
  --profile-dir "$DIAG_PROF" >"$TMP/diag-valid-status.out" 2>"$TMP/diag-valid-status.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "status valid missing runtime exit $rc != 1"
grep -q '^  profile: name=Work ' "$TMP/diag-valid-status.out" \
  || fail "status human profile line missing"
grep -Fq 'init=ok(options=3,commands=2,bindings=3,places=1,roots=2)' \
  "$TMP/diag-valid-status.out" || fail "status human init counts missing"
grep -Fq 'effective=init(options=3,commands=2,bindings=3,places=1,roots=2)' \
  "$TMP/diag-valid-status.out" || fail "status human effective counts missing"
grep -Fq 'mounts=ok(count=3,valid=3,disabled=1,read-only=1)' \
  "$TMP/diag-valid-status.out" || fail "status human mounts counts missing"
[ ! -e "$DIAG_RT" ] || fail "status valid created runtime dir"
[ ! -e "$DIAG_PROF/profile.json" ] || fail "status valid created profile.json"
[ "$(snapshot_tree "$DIAG_PROF")" = "$DIAG_PROF_BEFORE" ] \
  || fail "status valid modified profile dir/init"
diag_no_leak "status valid human" "$TMP/diag-valid-status.out" "$TMP/diag-valid-status.err"

if diag_status_json "$TMP/diag-valid-json.out" "$TMP/diag-valid-json.err" \
    "$DIAG_RT" Work "$DIAG_PROF"; then
  fail "status --json valid missing runtime unexpectedly exited 0"
else
  [ "$?" -eq 1 ] || fail "status --json valid missing runtime exit != 1"
fi
node - "$TMP/diag-valid-json.out" "$DIAG_PROF" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const p = j.profile
const fail = m => { console.error(m); process.exit(1) }
if (!p || p.name !== 'Work' || p.health !== 'ok') fail('profile identity/health')
if (p.dirState !== 'ok' || p.dirMode !== '0700') fail('dir state/mode')
if (p.db.state !== 'absent' || p.db.mode !== null) fail('db state')
if (p.init.state !== 'ok' || p.init.code !== null) fail('init state')
if (JSON.stringify(p.init.counts) !== JSON.stringify({ options: 3, commands: 2, bindings: 3, places: 1, roots: 2 })) fail('init counts')
if (p.effective.source !== 'init' || p.effective.options !== 3
    || p.effective.commands !== 2 || p.effective.bindings !== 3
    || p.effective.places !== 1 || p.effective.roots !== 2) fail('effective counts')
if (p.mounts.option !== 'code.mounts.extra' || p.mounts.state !== 'ok'
    || p.mounts.count !== 3 || p.mounts.valid !== 3 || p.mounts.disabled !== 1
    || p.mounts.readOnly !== 1) fail('mounts summary')
if (p.runtime.profileConfig.state !== 'absent'
    || p.runtime.mountsConfig.state !== 'absent') fail('runtime managed states')
if (p.blockers.length !== 0 || p.warnings.length !== 0) fail('unexpected issues')
NODE
[ ! -e "$DIAG_RT" ] || fail "status --json valid created runtime dir"
[ ! -e "$DIAG_PROF/profile.json" ] || fail "status --json valid created profile.json"
[ "$(snapshot_tree "$DIAG_PROF")" = "$DIAG_PROF_BEFORE" ] \
  || fail "status --json valid modified profile dir/init"
diag_no_leak "status valid json" "$TMP/diag-valid-json.out" "$TMP/diag-valid-json.err"
pass "profile diagnostics valid init + mounts value:0/ro + status/doctor read-only"

# 50b. Missing init with persisted SQLite config: counts/mounts, DB untouched.
DIAG_MISSING="$TMP/diag-profile-missing"
DIAG_MISSING_RT="$TMP/diag-rt-missing"
mkdir -p "$DIAG_MISSING"
chmod 700 "$DIAG_MISSING"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$DIAG_HOME" XDG_CONFIG_HOME="$DIAG_XDG" \
  "$PROF_CLI" --profile Missing --profile-dir "$DIAG_MISSING" \
  opt set code.mounts.extra '[{"path":"'"$DIAG_WORK"'","value":0},{"path":"'"$DIAG_RO"'","ro":1}]' \
  >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR HOME="$DIAG_HOME" XDG_CONFIG_HOME="$DIAG_XDG" \
  "$PROF_CLI" --profile Missing --profile-dir "$DIAG_MISSING" \
  set state trich-profile-config/v1 \
  '{"commands":[{"name":"a"},{"name":"b"}],"bindings":[{}],"places":[],"roots":["/tmp"]}' \
  >/dev/null
DIAG_MISSING_BEFORE=$(snapshot_tree "$DIAG_MISSING")
if diag_doctor "$TMP/diag-missing-doctor.out" "$TMP/diag-missing-doctor.err" \
    "$DIAG_MISSING_RT" Missing "$DIAG_MISSING"; then
  :
else
  cat "$TMP/diag-missing-doctor.out" "$TMP/diag-missing-doctor.err" >&2 || true
  fail "doctor missing init exited nonzero"
fi
grep -Fq "[ok] profile store: present ($DIAG_MISSING/profile.json, mode 0600)" \
  "$TMP/diag-missing-doctor.out" || fail "doctor missing init db line missing"
grep -Fq "[info] profile init: missing ($DIAG_MISSING/init.json; optional, using persisted profile options; init state ignored)" \
  "$TMP/diag-missing-doctor.out" || fail "doctor missing init line missing"
grep -Fq "[ok] profile effective: source=persisted options=1 commands=0 bindings=0 places=0 roots=0" \
  "$TMP/diag-missing-doctor.out" || fail "doctor missing init effective counts missing"
grep -Fq "[ok] profile mounts code.mounts.extra: count=2 valid=2 disabled=1 read-only=1" \
  "$TMP/diag-missing-doctor.out" || fail "doctor missing init persisted mounts missing"
[ ! -e "$DIAG_MISSING_RT" ] || fail "doctor missing init created runtime dir"
[ ! -e "$DIAG_MISSING/init.json" ] || fail "doctor missing init created init.json"
[ "$(snapshot_tree "$DIAG_MISSING")" = "$DIAG_MISSING_BEFORE" ] \
  || fail "doctor missing init modified profile/DB"
diag_no_leak "doctor missing init" "$TMP/diag-missing-doctor.out" "$TMP/diag-missing-doctor.err"
if diag_status_json "$TMP/diag-missing-json.out" "$TMP/diag-missing-json.err" \
    "$DIAG_MISSING_RT" Missing "$DIAG_MISSING"; then
  fail "status --json missing init unexpectedly exited 0"
else
  [ "$?" -eq 1 ] || fail "status --json missing init exit != 1"
fi
node - "$TMP/diag-missing-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const p = j.profile
const fail = m => { console.error(m); process.exit(1) }
if (p.db.state !== 'ok' || p.db.mode !== '0600') fail('db state/mode')
if (p.init.state !== 'missing') fail('init missing state')
if (p.effective.source !== 'persisted' || p.effective.options !== 1
    || p.effective.commands !== 0 || p.effective.bindings !== 0
    || p.effective.places !== 0 || p.effective.roots !== 0) fail('persisted effective')
if (p.mounts.state !== 'ok' || p.mounts.count !== 2 || p.mounts.valid !== 2
    || p.mounts.disabled !== 1 || p.mounts.readOnly !== 1) fail('persisted mounts')
if (p.blockers.length !== 0 || p.warnings.length !== 0) fail('unexpected issues')
NODE
[ "$(snapshot_tree "$DIAG_MISSING")" = "$DIAG_MISSING_BEFORE" ] \
  || fail "status --json missing init modified profile/DB"
diag_no_leak "status missing json" "$TMP/diag-missing-json.out" "$TMP/diag-missing-json.err"
pass "profile diagnostics missing init uses persisted options and ignores stale init state read-only"

# 50c. Invalid init syntax: warns/fallback safely without secret leakage.
DIAG_BAD="$TMP/diag-profile-bad"
DIAG_BAD_RT="$TMP/diag-rt-bad"
mkdir -p "$DIAG_BAD"
chmod 700 "$DIAG_BAD"
cat >"$DIAG_BAD/init.json" <<EOF
{"schema":"trich-init-input/v1","options":{"auth.secret":"$DIAG_BAD_SECRET",}}
EOF
chmod 600 "$DIAG_BAD/init.json"
DIAG_BAD_BEFORE=$(snapshot_tree "$DIAG_BAD")
if diag_doctor "$TMP/diag-bad-doctor.out" "$TMP/diag-bad-doctor.err" \
    "$DIAG_BAD_RT" Bad "$DIAG_BAD"; then
  :
else
  fail "doctor invalid init unexpectedly blocked (fallback should be warning)"
fi
grep -Fq '[warn] profile init: invalid (invalid_init_json: init file is not valid JSON); launch falls back without profile config' \
  "$TMP/diag-bad-doctor.out" || fail "doctor invalid init warning missing"
grep -Fq '[info] profile effective: source=unavailable options=0 commands=0 bindings=0 places=0 roots=0' \
  "$TMP/diag-bad-doctor.out" || fail "doctor invalid init effective unavailable missing"
[ ! -e "$DIAG_BAD_RT" ] || fail "doctor invalid init created runtime dir"
[ "$(snapshot_tree "$DIAG_BAD")" = "$DIAG_BAD_BEFORE" ] \
  || fail "doctor invalid init modified profile/init"
diag_no_leak "doctor invalid init" "$TMP/diag-bad-doctor.out" "$TMP/diag-bad-doctor.err"
if diag_status_json "$TMP/diag-bad-json.out" "$TMP/diag-bad-json.err" \
    "$DIAG_BAD_RT" Bad "$DIAG_BAD"; then
  fail "status --json invalid init unexpectedly exited 0"
else
  [ "$?" -eq 1 ] || fail "status --json invalid init exit != 1"
fi
node - "$TMP/diag-bad-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const p = j.profile
const fail = m => { console.error(m); process.exit(1) }
if (p.init.state !== 'invalid' || p.init.code !== 'invalid_init_json') fail('init invalid state/code')
if (p.effective.source !== 'unavailable') fail('effective unavailable')
if (p.health !== 'warn') fail('health warn')
NODE
diag_no_leak "status invalid init" "$TMP/diag-bad-json.out" "$TMP/diag-bad-json.err"
[ "$(snapshot_tree "$DIAG_BAD")" = "$DIAG_BAD_BEFORE" ] \
  || fail "status invalid init modified profile/init"
pass "profile diagnostics invalid init safe fallback + non-leak"

# 50d. Corrupt profile DB: fails safely, read-only, no data leaked/created.
DIAG_CORRUPT="$TMP/diag-profile-corrupt"
DIAG_CORRUPT_RT="$TMP/diag-rt-corrupt"
mkdir -p "$DIAG_CORRUPT"
chmod 700 "$DIAG_CORRUPT"
printf 'not a sqlite database %s\n' "$DIAG_CORRUPT_SECRET" >"$DIAG_CORRUPT/profile.json"
chmod 600 "$DIAG_CORRUPT/profile.json"
DIAG_CORRUPT_BEFORE=$(snapshot_tree "$DIAG_CORRUPT")
set +e
diag_doctor "$TMP/diag-corrupt-doctor.out" "$TMP/diag-corrupt-doctor.err" \
  "$DIAG_CORRUPT_RT" Corrupt "$DIAG_CORRUPT"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor corrupt profile store unexpectedly succeeded"
grep -Fq "[fail] profile store: corrupt (" "$TMP/diag-corrupt-doctor.out" \
  || fail "doctor corrupt profile store line missing"
grep -Fq "[fail] profile store: corrupt (" "$TMP/diag-corrupt-doctor.out" \
  || fail "doctor corrupt profile store failure missing"
grep -q '^doctor: blocked ' "$TMP/diag-corrupt-doctor.out" \
  || fail "doctor corrupt profile store summary not blocked"
[ ! -e "$DIAG_CORRUPT_RT" ] || fail "doctor corrupt profile store created runtime dir"
[ "$(snapshot_tree "$DIAG_CORRUPT")" = "$DIAG_CORRUPT_BEFORE" ] \
  || fail "doctor corrupt profile store modified profile/DB"
diag_no_leak "doctor corrupt db" "$TMP/diag-corrupt-doctor.out" "$TMP/diag-corrupt-doctor.err"
if diag_status_json "$TMP/diag-corrupt-json.out" "$TMP/diag-corrupt-json.err" \
    "$DIAG_CORRUPT_RT" Corrupt "$DIAG_CORRUPT"; then
  fail "status --json corrupt profile store unexpectedly exited 0"
else
  [ "$?" -eq 1 ] || fail "status --json corrupt profile store exit != 1"
fi
node - "$TMP/diag-corrupt-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const p = j.profile
const fail = m => { console.error(m); process.exit(1) }
if (p.db.state !== 'corrupt') fail('db corrupt state')
if (p.health !== 'blocked') fail('health blocked')
if (!Array.isArray(p.blockers) || p.blockers.length < 1) fail('blocker missing')
if (p.init.state !== 'missing' || p.effective.source !== 'unavailable') fail('init/effective fallback')
NODE
[ ! -s "$TMP/diag-corrupt-json.err" ] || fail "status --json corrupt db wrote stderr"
diag_no_leak "status corrupt db" "$TMP/diag-corrupt-json.out" "$TMP/diag-corrupt-json.err"
[ "$(snapshot_tree "$DIAG_CORRUPT")" = "$DIAG_CORRUPT_BEFORE" ] \
  || fail "status corrupt profile store modified profile/DB"
pass "profile diagnostics corrupt DB fail safely + read-only"

# 50e. Symlink init is refused and never imported/evaluated.
DIAG_SYM="$TMP/diag-profile-sym"
DIAG_SYM_TARGET="$TMP/diag-sym-init-target.json"
DIAG_SYM_MARKER="$TMP/diag-sym-marker"
DIAG_SYM_RT="$TMP/diag-rt-sym"
mkdir -p "$DIAG_SYM"
chmod 700 "$DIAG_SYM"
cat >"$DIAG_SYM_TARGET" <<EOF
import Fs from 'node:fs'
Fs.writeFileSync('$DIAG_SYM_MARKER', 'ran')
const secret = '$DIAG_SYM_SECRET'
export function init() {}
EOF
chmod 600 "$DIAG_SYM_TARGET"
ln -s "$DIAG_SYM_TARGET" "$DIAG_SYM/init.json"
DIAG_SYM_BEFORE=$(snapshot_tree "$DIAG_SYM")
DIAG_SYM_TARGET_BEFORE=$(sha256sum "$DIAG_SYM_TARGET" | cut -d' ' -f1)
set +e
diag_doctor "$TMP/diag-sym-doctor.out" "$TMP/diag-sym-doctor.err" \
  "$DIAG_SYM_RT" Sym "$DIAG_SYM"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor symlink init unexpectedly succeeded"
grep -Fq "[fail] profile init: unsafe (init_symlink: init file must not be a symlink; $DIAG_SYM/init.json)" \
  "$TMP/diag-sym-doctor.out" || fail "doctor symlink init refusal missing"
[ ! -e "$DIAG_SYM_MARKER" ] || fail "doctor followed/evaluated symlink init"
[ -L "$DIAG_SYM/init.json" ] || fail "doctor removed symlink init"
[ ! -e "$DIAG_SYM_RT" ] || fail "doctor symlink init created runtime dir"
[ "$(snapshot_tree "$DIAG_SYM")" = "$DIAG_SYM_BEFORE" ] \
  || fail "doctor symlink init modified profile/symlink"
[ "$(sha256sum "$DIAG_SYM_TARGET" | cut -d' ' -f1)" = "$DIAG_SYM_TARGET_BEFORE" ] \
  || fail "doctor symlink init modified target"
diag_no_leak "doctor symlink init" "$TMP/diag-sym-doctor.out" "$TMP/diag-sym-doctor.err"
if diag_status_json "$TMP/diag-sym-json.out" "$TMP/diag-sym-json.err" \
    "$DIAG_SYM_RT" Sym "$DIAG_SYM"; then
  fail "status --json symlink init unexpectedly exited 0"
else
  [ "$?" -eq 1 ] || fail "status --json symlink init exit != 1"
fi
node - "$TMP/diag-sym-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const p = j.profile
const fail = m => { console.error(m); process.exit(1) }
if (p.init.state !== 'unsafe' || p.init.code !== 'init_symlink') fail('init unsafe/symlink state')
if (p.health !== 'blocked') fail('health blocked')
NODE
[ ! -e "$DIAG_SYM_MARKER" ] || fail "status followed/evaluated symlink init"
diag_no_leak "status symlink init" "$TMP/diag-sym-json.out" "$TMP/diag-sym-json.err"
[ "$(snapshot_tree "$DIAG_SYM")" = "$DIAG_SYM_BEFORE" ] \
  || fail "status symlink init modified profile/symlink"
pass "profile diagnostics symlink init refused without import/modification"

# 50f. Symlink profile directory is refused without following target.
DIAG_DIRSYM="$TMP/diag-profile-dirsym"
ln -s "$DIAG_PROF" "$DIAG_DIRSYM"
DIAG_DIRSYM_RT="$TMP/diag-rt-dirsym"
DIAG_DIRSYM_TARGET_BEFORE=$(snapshot_tree "$DIAG_PROF")
set +e
diag_doctor "$TMP/diag-dirsym-doctor.out" "$TMP/diag-dirsym-doctor.err" \
  "$DIAG_DIRSYM_RT" Work "$DIAG_DIRSYM"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor symlink profile dir unexpectedly succeeded"
grep -Fq "[fail] profile: blocked (profile directory must not be a symlink: $DIAG_DIRSYM)" \
  "$TMP/diag-dirsym-doctor.out" || fail "doctor symlink profile dir refusal missing"
[ -L "$DIAG_DIRSYM" ] || fail "doctor removed symlink profile dir"
[ "$(snapshot_tree "$DIAG_PROF")" = "$DIAG_DIRSYM_TARGET_BEFORE" ] \
  || fail "doctor symlink profile dir modified target"
[ ! -e "$DIAG_DIRSYM_RT" ] || fail "doctor symlink profile dir created runtime dir"
diag_no_leak "doctor symlink profile dir" "$TMP/diag-dirsym-doctor.out" "$TMP/diag-dirsym-doctor.err"
pass "profile diagnostics symlink profile dir refused safely"

# 50g. Unsafe init mode and invalid mounts entries report safely without values.
DIAG_PERM="$TMP/diag-profile-perm"
DIAG_PERM_RT="$TMP/diag-rt-perm"
mkdir -p "$DIAG_PERM"
chmod 700 "$DIAG_PERM"
cat >"$DIAG_PERM/init.json" <<'EOF'
{"schema":"trich-init-input/v1"}
EOF
chmod 666 "$DIAG_PERM/init.json"
set +e
diag_doctor "$TMP/diag-perm-doctor.out" "$TMP/diag-perm-doctor.err" \
  "$DIAG_PERM_RT" Perm "$DIAG_PERM"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor unsafe init mode unexpectedly succeeded"
grep -Fq "[fail] profile init: unsafe (init_unsafe_permissions: init file is group/other writable; $DIAG_PERM/init.json)" \
  "$TMP/diag-perm-doctor.out" || fail "doctor unsafe init mode refusal missing"
[ ! -e "$DIAG_PERM_RT" ] || fail "doctor unsafe init mode created runtime dir"
diag_no_leak "doctor unsafe init mode" "$TMP/diag-perm-doctor.out" "$TMP/diag-perm-doctor.err"

DIAG_BADMOUNT="$TMP/diag-profile-badmount"
DIAG_BADMOUNT_RT="$TMP/diag-rt-badmount"
mkdir -p "$DIAG_BADMOUNT"
chmod 700 "$DIAG_BADMOUNT"
cat >"$DIAG_BADMOUNT/init.json" <<EOF
{
  "schema": "trich-init-input/v1",
  "options": {
    "auth.secret": "$DIAG_SECRET",
    "code.mounts.extra": [
      { "path": "$DIAG_MOUNT_DIR", "value": 2 },
      { "path": "$DIAG_RO" }
    ]
  }
}
EOF
chmod 600 "$DIAG_BADMOUNT/init.json"
set +e
diag_doctor "$TMP/diag-badmount-doctor.out" "$TMP/diag-badmount-doctor.err" \
  "$DIAG_BADMOUNT_RT" Badmount "$DIAG_BADMOUNT"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor invalid mounts option unexpectedly succeeded"
grep -Fq "[fail] profile mounts code.mounts.extra: invalid (1 of 2 invalid;" \
  "$TMP/diag-badmount-doctor.out" || fail "doctor invalid mounts summary missing"
[ ! -e "$DIAG_BADMOUNT_RT" ] || fail "doctor invalid mounts created runtime dir"
diag_no_leak "doctor invalid mounts" "$TMP/diag-badmount-doctor.out" "$TMP/diag-badmount-doctor.err"
pass "profile diagnostics unsafe init mode + invalid mounts value safety"

# 50h. Managed runtime transient files: present counts, corrupt, symlink unsafe.
DIAG_MANAGED="$TMP/diag-rt-managed"
DIAG_NO_PROFILE="$TMP/diag-no-profile-dir"
mkdir -p "$DIAG_MANAGED"
chmod 700 "$DIAG_MANAGED"
cat >"$DIAG_MANAGED/profile-config.json" <<EOF
{"schema":"trich-init/v1","profile":"Work","init_file":"","options":{"auth.secret":"$DIAG_MANAGED_SECRET"},"commands":[{},{}],"bindings":[{}],"places":[{},{}],"roots":["/tmp"],"warnings":[]}
EOF
cat >"$DIAG_MANAGED/opencode-mounts-extra.json" <<EOF
[{"path":"$TMP/$DIAG_MANAGED_MOUNT_SECRET","value":0},{"path":"$DIAG_RO","ro":1,"value":1}]
EOF
chmod 600 "$DIAG_MANAGED/profile-config.json" "$DIAG_MANAGED/opencode-mounts-extra.json"
DIAG_MANAGED_BEFORE=$(snapshot_tree "$DIAG_MANAGED")
if diag_doctor "$TMP/diag-managed-doctor.out" "$TMP/diag-managed-doctor.err" \
    "$DIAG_MANAGED" Work "$DIAG_NO_PROFILE"; then
  :
else
  cat "$TMP/diag-managed-doctor.out" "$TMP/diag-managed-doctor.err" >&2 || true
  fail "doctor managed runtime files exited nonzero"
fi
grep -Fq "[ok] runtime profile-config: present ($DIAG_MANAGED/profile-config.json; mode 0600; options=1 commands=2 bindings=1 places=2 roots=1)" \
  "$TMP/diag-managed-doctor.out" || fail "doctor managed profile-config summary missing"
grep -Fq "[ok] runtime mounts config: present ($DIAG_MANAGED/opencode-mounts-extra.json; mode 0600; count=2 valid=2 disabled=1 read-only=1)" \
  "$TMP/diag-managed-doctor.out" || fail "doctor managed mounts config summary missing"
[ ! -e "$DIAG_NO_PROFILE" ] || fail "doctor managed test created profile dir"
[ "$(snapshot_tree "$DIAG_MANAGED")" = "$DIAG_MANAGED_BEFORE" ] \
  || fail "doctor managed files modified runtime"
diag_no_leak "doctor managed files" "$TMP/diag-managed-doctor.out" "$TMP/diag-managed-doctor.err"
if diag_status_json "$TMP/diag-managed-json.out" "$TMP/diag-managed-json.err" \
    "$DIAG_MANAGED" Work "$DIAG_NO_PROFILE"; then
  fail "status --json managed runtime unexpectedly exited 0"
else
  [ "$?" -eq 1 ] || fail "status --json managed runtime exit != 1"
fi
node - "$TMP/diag-managed-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const p = j.profile
const fail = m => { console.error(m); process.exit(1) }
if (p.dirState !== 'absent') fail('profile dir absent state')
if (p.runtime.profileConfig.state !== 'ok') fail('profile-config state')
if (JSON.stringify(p.runtime.profileConfig.counts)
    !== JSON.stringify({ options: 1, commands: 2, bindings: 1, places: 2, roots: 1, warnings: 0 })) fail('profile-config counts')
if (p.runtime.mountsConfig.state !== 'ok' || p.runtime.mountsConfig.count !== 2
    || p.runtime.mountsConfig.valid !== 2 || p.runtime.mountsConfig.disabled !== 1
    || p.runtime.mountsConfig.readOnly !== 1) fail('mounts config counts')
NODE
[ ! -e "$DIAG_NO_PROFILE" ] || fail "status managed test created profile dir"
[ "$(snapshot_tree "$DIAG_MANAGED")" = "$DIAG_MANAGED_BEFORE" ] \
  || fail "status managed files modified runtime"
diag_no_leak "status managed files" "$TMP/diag-managed-json.out" "$TMP/diag-managed-json.err"

DIAG_CORRUPT_MANAGED="$TMP/diag-rt-managed-corrupt"
mkdir -p "$DIAG_CORRUPT_MANAGED"
chmod 700 "$DIAG_CORRUPT_MANAGED"
printf '{"schema":"trich-init/v1","secret":"%s"\n' "$DIAG_MANAGED_SECRET" \
  >"$DIAG_CORRUPT_MANAGED/profile-config.json"
chmod 600 "$DIAG_CORRUPT_MANAGED/profile-config.json"
DIAG_CORRUPT_MANAGED_BEFORE=$(snapshot_tree "$DIAG_CORRUPT_MANAGED")
if diag_doctor "$TMP/diag-mcorrupt-doctor.out" "$TMP/diag-mcorrupt-doctor.err" \
    "$DIAG_CORRUPT_MANAGED" Work "$DIAG_NO_PROFILE"; then
  :
else
  cat "$TMP/diag-mcorrupt-doctor.out" "$TMP/diag-mcorrupt-doctor.err" >&2 || true
  fail "doctor corrupt managed profile-config exited nonzero"
fi
grep -Fq "[warn] runtime profile-config: corrupt (managed profile config is not valid JSON: $DIAG_CORRUPT_MANAGED/profile-config.json)" \
  "$TMP/diag-mcorrupt-doctor.out" || fail "doctor corrupt managed profile-config warning missing"
[ "$(snapshot_tree "$DIAG_CORRUPT_MANAGED")" = "$DIAG_CORRUPT_MANAGED_BEFORE" ] \
  || fail "doctor corrupt managed profile-config modified file"
diag_no_leak "doctor corrupt managed" "$TMP/diag-mcorrupt-doctor.out" "$TMP/diag-mcorrupt-doctor.err"

DIAG_SYMLINK_MANAGED="$TMP/diag-rt-managed-symlink"
DIAG_MANAGED_TARGET="$TMP/diag-managed-target.json"
mkdir -p "$DIAG_SYMLINK_MANAGED"
chmod 700 "$DIAG_SYMLINK_MANAGED"
printf '{"schema":"trich-init/v1","secret":"%s"}\n' "$DIAG_MANAGED_SECRET" \
  >"$DIAG_MANAGED_TARGET"
chmod 600 "$DIAG_MANAGED_TARGET"
ln -s "$DIAG_MANAGED_TARGET" "$DIAG_SYMLINK_MANAGED/profile-config.json"
DIAG_SYMLINK_MANAGED_BEFORE=$(snapshot_tree "$DIAG_SYMLINK_MANAGED")
DIAG_MANAGED_TARGET_BEFORE=$(sha256sum "$DIAG_MANAGED_TARGET" | cut -d' ' -f1)
set +e
diag_doctor "$TMP/diag-msym-doctor.out" "$TMP/diag-msym-doctor.err" \
  "$DIAG_SYMLINK_MANAGED" Work "$DIAG_NO_PROFILE"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "doctor symlink managed profile-config unexpectedly succeeded"
grep -Fq "[fail] runtime profile-config: unsafe (managed profile config path must not be a symlink: $DIAG_SYMLINK_MANAGED/profile-config.json)" \
  "$TMP/diag-msym-doctor.out" || fail "doctor symlink managed profile-config refusal missing"
[ -L "$DIAG_SYMLINK_MANAGED/profile-config.json" ] \
  || fail "doctor removed symlink managed profile-config"
[ "$(snapshot_tree "$DIAG_SYMLINK_MANAGED")" = "$DIAG_SYMLINK_MANAGED_BEFORE" ] \
  || fail "doctor symlink managed profile-config modified runtime"
[ "$(sha256sum "$DIAG_MANAGED_TARGET" | cut -d' ' -f1)" = "$DIAG_MANAGED_TARGET_BEFORE" ] \
  || fail "doctor symlink managed profile-config modified target"
diag_no_leak "doctor symlink managed" "$TMP/diag-msym-doctor.out" "$TMP/diag-msym-doctor.err"
pass "profile diagnostics managed runtime profile-config/mounts files + corrupt/symlink safety"

# 51. Launcher argv/status/log redaction + forwarding safety for clipboard,
#     token/env, profile-config, and unknown/test host options.
RED_CLIP='CLIPBOARD_SECRET_SENTINEL_51a9'
RED_ENV_NAME='TRICH_REDACT_TOKEN_ENV'
RED_ENV_VALUE='ENV_TOKEN_VALUE_SENTINEL_51b2'
RED_PROFILE_SECRET='PROFILE_CONFIG_SECRET_SENTINEL_51c3'
RED_OTHER_ENV='OTHER_TOKEN_ENV_SENTINEL_51d4'
RED_LEGACY_CLIP='LEGACY_CLIPBOARD_SENTINEL_51e5'
RED_LEGACY_CLIP_EQ='LEGACY_CLIPBOARD_EQ_SENTINEL_51f6'
RED_LEGACY_TEXT='LEGACY_TEXT_SENTINEL_5207'
RED_LEGACY_PRIMARY='LEGACY_PRIMARY_SENTINEL_5218'
RED_LEGACY_SEND='LEGACY_SEND_SENTINEL_5229'
RED_LEGACY_TOKEN_ENV='LEGACY_TOKEN_ENV_SENTINEL_523a'
RED_LEGACY_TOKEN_FILE='LEGACY_TOKEN_FILE_SENTINEL_524b'
RED_LEGACY_PASSWORD='LEGACY_PASSWORD_SENTINEL_525c'
RED_LEGACY_SECRET='LEGACY_SECRET_SENTINEL_526d'
RED_LEGACY_URL='LEGACY_URL_SECRET_SENTINEL_527e'
RED_PROF="$TMP/red-profile"
RED_WORK="$TMP/red-work"
mkdir -p "$RED_PROF" "$RED_WORK"
chmod 700 "$RED_PROF"
printf 'redact\n' >"$RED_WORK/r.txt"
cat >"$RED_PROF/init.json" <<EOF
{ "schema": "trich-init-input/v1", "options": { "auth.secret": "$RED_PROFILE_SECRET" } }
EOF
chmod 600 "$RED_PROF/init.json"
SESS_RED="$TMP/sess-redact"
SESSIONS+=("$SESS_RED")
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" \
  TRICH_REDACT_TOKEN_ENV="$RED_ENV_VALUE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Redact --profile-dir "$RED_PROF" \
  --runtime "$SESS_RED" --work "$RED_WORK" --no-build --exit-after-ready \
  --opencode-url http://127.0.0.1:9 \
  --opencode-token-env "$RED_ENV_NAME" \
  --clipboard-text "$RED_CLIP" --width 420 --height 200 \
  >"$TMP/red-launch.out" 2>"$TMP/red-launch.err" || {
  cat "$TMP/red-launch.out" "$TMP/red-launch.err" >&2 || true
  fail "redaction clipboard launch failed"
}
grep -q '^stage ready ' "$TMP/red-launch.err" || fail "redaction launch host not ready"
grep -q '^info clipboard action=init source=flag ok=1 ' "$TMP/red-launch.out" \
  || { cat "$TMP/red-launch.out" >&2 || true; fail "clipboard option not forwarded to host"; }
grep -Fq -- "--clipboard-text '[redacted]'" "$SESS_RED/host.log" || {
  cat "$SESS_RED/host.log" >&2 || true
  fail "host.log clipboard argv not exactly redacted"
}
grep -Fq -- '--profile-config' "$SESS_RED/host.log" \
  || fail "host.log missing profile-config forwarding"
grep -Fq -- "$SESS_RED/profile-config.json" "$SESS_RED/host.log" \
  || fail "host.log missing managed profile-config path"
! grep -Fq -- '--work' "$SESS_RED/host.log" \
  || fail "host.log retained removed --work flag"
[ ! -e "$SESS_RED/profile-config.json" ] \
  || fail "redaction launch left managed profile-config.json"
grep -Fq -- '"--profile-config"' "$SESS_RED/service.argv" \
  || fail "service.argv missing profile-config path"
grep -Fq -- '"--opencode-token-env"' "$SESS_RED/service.argv" \
  || fail "service.argv missing redacted token-env marker"
if grep -Fq -- "$RED_ENV_NAME" "$SESS_RED/service.argv"; then
  fail "service.argv recorded raw token-env value"
fi
RED_TOKEN=$(cat "$SESS_RED/token")
[ -n "$RED_TOKEN" ] || fail "redaction runtime token empty"

env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_RED" >"$TMP/red-status.out" 2>"$TMP/red-status.err" \
  || { cat "$TMP/red-status.out" "$TMP/red-status.err" >&2 || true; fail "redaction status failed"; }
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_RED" --json >"$TMP/red-status-json.out" 2>"$TMP/red-status-json.err" \
  || fail "redaction status --json failed"
grep -Fq -- "--opencode-token-env '[redacted]'" "$TMP/red-status.out" \
  || { cat "$TMP/red-status.out" >&2 || true; fail "status human token-env not exactly redacted"; }
node - "$TMP/red-status-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
if (!Array.isArray(j.argv)) fail('status argv missing')
const i = j.argv.indexOf('--opencode-token-env')
if (i < 0 || j.argv[i + 1] !== '[redacted]') fail('status json token-env not exactly redacted')
NODE
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$XDG_CONFIG_HOME" GO="$DOC_GO" timeout 10 "$LAUNCHER" doctor \
  --profile Redact --profile-dir "$RED_PROF" --runtime "$SESS_RED" \
  >"$TMP/red-doctor.out" 2>"$TMP/red-doctor.err" \
  || { cat "$TMP/red-doctor.out" "$TMP/red-doctor.err" >&2 || true; fail "redaction doctor failed"; }
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" logs \
  --runtime "$SESS_RED" --lines 20 >"$TMP/red-logs.out" 2>"$TMP/red-logs.err" \
  || fail "redaction logs failed"

red_no_secret() {
  local label=$1
  shift
  local f s
  for f in "$@"; do
    [ -e "$f" ] || continue
    for s in "$RED_CLIP" "$RED_ENV_NAME" "$RED_ENV_VALUE" \
             "$RED_PROFILE_SECRET" "$RED_OTHER_ENV" "$RED_TOKEN" \
             "$RED_LEGACY_CLIP" "$RED_LEGACY_CLIP_EQ" "$RED_LEGACY_TEXT" \
             "$RED_LEGACY_PRIMARY" "$RED_LEGACY_SEND" \
             "$RED_LEGACY_TOKEN_ENV" "$RED_LEGACY_TOKEN_FILE" \
             "$RED_LEGACY_PASSWORD" "$RED_LEGACY_SECRET" \
             "$RED_LEGACY_URL"; do
      [ -n "$s" ] || continue
      if grep -Fq -- "$s" "$f" 2>/dev/null; then
        fail "$label leaked secret into $f"
      fi
    done
  done
}
red_no_secret "redaction launch" \
  "$TMP/red-launch.out" "$TMP/red-launch.err" \
  "$TMP/red-status.out" "$TMP/red-status.err" \
  "$TMP/red-status-json.out" "$TMP/red-status-json.err" \
  "$TMP/red-doctor.out" "$TMP/red-doctor.err" \
  "$TMP/red-logs.out" "$TMP/red-logs.err" \
  "$SESS_RED/host.log" "$SESS_RED/service.log" "$SESS_RED/service.argv" \
  "$SESS_RED/service.pid"

# Reuse with matching token-env fingerprint and equals-form clipboard option.
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" \
  TRICH_REDACT_TOKEN_ENV="$RED_ENV_VALUE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --profile Redact --profile-dir "$RED_PROF" \
  --runtime "$SESS_RED" --work "$RED_WORK" --no-build --exit-after-ready \
  --opencode-url http://127.0.0.1:9 \
  --opencode-token-env "$RED_ENV_NAME" \
  "--clipboard-text=$RED_CLIP" --width 420 --height 200 \
  >"$TMP/red-reuse.out" 2>"$TMP/red-reuse.err" || {
  cat "$TMP/red-reuse.out" "$TMP/red-reuse.err" >&2 || true
  fail "redaction clipboard reuse failed"
}
grep -q '^trich: reusing service ' "$TMP/red-reuse.err" \
  || fail "redaction reuse did not reuse live service with token-env fingerprint"
grep -q '^info clipboard action=init source=flag ok=1 ' "$TMP/red-reuse.out" \
  || fail "equals-form clipboard option not forwarded to host"
grep -Fq -- "--clipboard-text '[redacted]'" "$SESS_RED/host.log" \
  || fail "host.log equals-form clipboard argv not exactly redacted"
[ ! -e "$SESS_RED/profile-config.json" ] \
  || fail "redaction reuse left managed profile-config.json"
red_no_secret "redaction reuse" \
  "$TMP/red-reuse.out" "$TMP/red-reuse.err" \
  "$SESS_RED/host.log" "$SESS_RED/service.log" "$SESS_RED/service.argv"

# Token-env mismatch error must redact both values and leave live service intact.
RED_BEFORE_PID=$(cat "$SESS_RED/service.pid")
RED_BEFORE_ARGV=$(cat "$SESS_RED/service.argv")
set +e
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
  --profile Redact --profile-dir "$RED_PROF" \
  --runtime "$SESS_RED" --work "$RED_WORK" --no-build --exit-after-ready \
  --opencode-url http://127.0.0.1:9 \
  --opencode-token-env "$RED_OTHER_ENV" \
  >"$TMP/red-mm.out" 2>"$TMP/red-mm.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  cat "$TMP/red-mm.out" "$TMP/red-mm.err" >&2 || true
  fail "token-env mismatch exit $rc != 2"
}
grep -Fq -- '--opencode-token-env=[redacted]' "$TMP/red-mm.err" \
  || { cat "$TMP/red-mm.err" >&2 || true; fail "token-env mismatch error not redacted"; }
red_no_secret "redaction token-env mismatch" "$TMP/red-mm.out" "$TMP/red-mm.err"
[ "$(cat "$SESS_RED/service.pid")" = "$RED_BEFORE_PID" ] \
  || fail "token-env mismatch changed live pid"
[ "$(cat "$SESS_RED/service.argv")" = "$RED_BEFORE_ARGV" ] \
  || fail "token-env mismatch changed service.argv"

# Legacy service.argv secrets: status human/JSON/doctor redact exact markers.
RED_ARGV_ORIG=$(cat "$SESS_RED/service.argv")
node - "$SESS_RED/service.argv" \
  "$RED_LEGACY_URL" "$RED_LEGACY_TOKEN_ENV" "$RED_LEGACY_CLIP" \
  "$RED_LEGACY_CLIP_EQ" "$RED_LEGACY_TEXT" "$RED_LEGACY_PRIMARY" \
  "$RED_LEGACY_SEND" "$RED_LEGACY_TOKEN_FILE" "$RED_LEGACY_PASSWORD" \
  "$RED_LEGACY_SECRET" <<'NODE'
const fs = require('fs')
const p = process.argv[2]
const a = JSON.parse(fs.readFileSync(p, 'utf8'))
const url = process.argv[3]
const tokenEnv = process.argv[4]
const extras = [
  '--clipboard-text', process.argv[5],
  '--clipboard-text=' + process.argv[6],
  '--text', process.argv[7],
  '--primary-text', process.argv[8],
  '--send-text', process.argv[9],
  '--token-env', tokenEnv,
  '--token-file', process.argv[10],
  '--password', process.argv[11],
  '--secret', process.argv[12],
]
for (const flag of [ '--clipboard-text', '--text', '--primary-text',
                     '--send-text', '--token-env', '--token-file',
                     '--password', '--secret', '--opencode-token-env',
                     '--opencode-url' ]) {
  const i = a.indexOf(flag)
  if (i >= 0) a.splice(i, 2)
}
a.push('--opencode-url',
       'http://alice:' + url + '@127.0.0.1:9/?token=' + url + '#x',
       '--opencode-token-env', tokenEnv, ...extras)
fs.writeFileSync(p, JSON.stringify(a) + '\n')
fs.chmodSync(p, 0o600)
NODE
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_RED" >"$TMP/red-legacy-status.out" 2>"$TMP/red-legacy-status.err" \
  || fail "legacy argv redaction status failed"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" status \
  --runtime "$SESS_RED" --json \
  >"$TMP/red-legacy-json.out" 2>"$TMP/red-legacy-json.err" \
  || fail "legacy argv redaction status --json failed"
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$XDG_CONFIG_HOME" GO="$DOC_GO" timeout 10 "$LAUNCHER" doctor \
  --profile Redact --profile-dir "$RED_PROF" --runtime "$SESS_RED" \
  >"$TMP/red-legacy-doctor.out" 2>"$TMP/red-legacy-doctor.err" \
  || fail "legacy argv redaction doctor failed"
grep -Fq -- "--clipboard-text '[redacted]'" "$TMP/red-legacy-status.out" \
  || { cat "$TMP/red-legacy-status.out" >&2 || true; fail "legacy status human clipboard not exactly redacted"; }
node - "$TMP/red-legacy-json.out" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
if (!Array.isArray(j.argv)) fail('argv missing')
const val = (flag) => {
  const i = j.argv.indexOf(flag)
  return i >= 0 ? j.argv[i + 1] : null
}
for (const flag of [ '--opencode-token-env', '--clipboard-text', '--text',
                     '--primary-text', '--send-text', '--token-env',
                     '--token-file', '--password', '--secret' ]) {
  if (val(flag) !== '[redacted]') fail(flag + ' not exactly redacted: ' + val(flag))
}
if (!j.argv.includes('--clipboard-text=[redacted]'))
  fail('equals-form clipboard not exactly redacted')
const u = val('--opencode-url')
if (!u || !u.includes('127.0.0.1:9') || !u.includes('[redacted]') || u.includes('alice'))
  fail('legacy URL not redacted as expected')
NODE
red_no_secret "legacy argv display" \
  "$TMP/red-legacy-status.out" "$TMP/red-legacy-status.err" \
  "$TMP/red-legacy-json.out" "$TMP/red-legacy-json.err" \
  "$TMP/red-legacy-doctor.out" "$TMP/red-legacy-doctor.err"
printf '%s\n' "$RED_ARGV_ORIG" >"$SESS_RED/service.argv"
chmod 600 "$SESS_RED/service.argv"

# Explicit profile-config and unknown/test options reject safely (no runtime,
# no echoed value, explicit target untouched).
red_reject() {
  local label=$1
  shift
  local rt="$TMP/red-reject-$label-rt"
  local out="$TMP/red-reject-$label.out"
  local err="$TMP/red-reject-$label.err"
  local rc=0
  set +e
  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$LAUNCHER" \
    --runtime "$rt" "$@" >"$out" 2>"$err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$out" "$err" >&2 || true
    fail "redaction reject $label exit $rc != 2"
  }
  [ ! -e "$rt" ] || fail "redaction reject $label created runtime"
  if grep -q 'reusing service\|^stage ready \|started service' "$out" "$err"; then
    fail "redaction reject $label reached runtime/spawn"
  fi
  red_no_secret "redaction reject $label" "$out" "$err"
}
RED_EXPLICIT="$TMP/red-explicit-profile-config.json"
printf '{"schema":"trich-init/v1","options":{"auth.secret":"%s"}}\n' \
  "$RED_PROFILE_SECRET" >"$RED_EXPLICIT"
chmod 600 "$RED_EXPLICIT"
RED_EXPLICIT_BEFORE=$(sha256sum "$RED_EXPLICIT" | cut -d' ' -f1)
red_reject profile-config --profile-config "$RED_EXPLICIT"
grep -Fq -- 'launcher owns --profile-config' "$TMP/red-reject-profile-config.err" \
  || fail "explicit --profile-config refusal missing"
red_reject profile-config-eq "--profile-config=$RED_EXPLICIT"
grep -Fq -- 'launcher owns --profile-config' "$TMP/red-reject-profile-config-eq.err" \
  || fail "equals --profile-config refusal missing"
red_reject token-file-eq "--token-file=$RED_CLIP"
grep -Fq -- 'launcher owns the service token file' "$TMP/red-reject-token-file-eq.err" \
  || fail "equals --token-file refusal missing"
red_reject unknown-shell-eq "--shell-output=$RED_CLIP"
grep -Fq -- 'unknown option: --shell-output' "$TMP/red-reject-unknown-shell-eq.err" \
  || fail "equals unknown shell-output refusal missing"
red_reject unknown-shell-sep --shell-output "$RED_CLIP"
grep -Fq -- 'unknown option: --shell-output' "$TMP/red-reject-unknown-shell-sep.err" \
  || fail "separate unknown shell-output refusal missing"
red_reject unexpected-positional "$RED_CLIP"
grep -Fq -- 'unexpected argument' "$TMP/red-reject-unexpected-positional.err" \
  || fail "unexpected positional refusal missing"
red_reject clipboard-missing --clipboard-text
grep -Fq -- 'missing value for --clipboard-text' "$TMP/red-reject-clipboard-missing.err" \
  || fail "missing clipboard value refusal missing"
[ -f "$RED_EXPLICIT" ] || fail "explicit profile-config target removed"
[ "$(sha256sum "$RED_EXPLICIT" | cut -d' ' -f1)" = "$RED_EXPLICIT_BEFORE" ] \
  || fail "explicit profile-config target changed"
pass "launcher clipboard/token/profile-config argv redaction + forwarding safety"


# 54. Interactive host restart loop: host exit code 7 syncs/saves window-state
#     bridge, auto-saves restore, stops old service, regenerates profile config,
#     starts a fresh service, and relaunches the host. --no-restore-save skips
#     the save; token/profile secrets never leak.
IR_SB="$TMP/sandbox-interactive-restart"
IR_LAUNCHER="$IR_SB/bin/trich"
IR_HOST="$IR_SB/host-wayland/trich-host"
mkdir -p "$IR_SB/bin" "$IR_SB/host-wayland"
copy_launcher "$IR_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$IR_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$IR_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$IR_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$IR_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$IR_SB/bin/trich-init.mjs"
chmod +x "$IR_LAUNCHER"
install_sandbox_service "$IR_SB"
cat >"$IR_HOST" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ "${FAKE_HOST_REAL:-0}" = "1" ]; then
  exec "${FAKE_HOST_REAL_BIN:?}" "$@"
fi
count_file="${FAKE_HOST_COUNT_FILE:?}"
n=0
if [ -f "$count_file" ]; then
  n=$(cat "$count_file")
fi
n=$((n + 1))
printf '%s\n' "$n" >"$count_file"
printf '%s\n' "$@" >"${FAKE_HOST_ARGV_PREFIX:?}.$n"
bridge=""
cfg=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--window-state-file" ] && [ "$#" -ge 2 ]; then
    bridge=$2
    shift 2
    continue
  fi
  if [ "$1" = "--profile-config" ] && [ "$#" -ge 2 ]; then
    cfg=$2
    shift 2
    continue
  fi
  shift
done
if [ -n "$cfg" ] && [ -f "$cfg" ]; then
  if [ -n "${FAKE_HOST_CONFIG_COPY_PREFIX:-}" ]; then
    cp "$cfg" "${FAKE_HOST_CONFIG_COPY_PREFIX}.$n"
  fi
  if [ -n "${FAKE_HOST_CONFIG_MODE_PREFIX:-}" ]; then
    stat -c %a "$cfg" >"${FAKE_HOST_CONFIG_MODE_PREFIX}.$n"
  fi
fi
printf 'fake-host invocation=%s\n' "$n"
if [ "$n" -eq 1 ]; then
  if [ -n "${FAKE_HOST_INIT_FILE:-}" ]; then
    secret="${FAKE_HOST_INIT_SECRET:-}"
    cat >"$FAKE_HOST_INIT_FILE" <<INIT
{ "schema": "trich-init-input/v1", "options": { "core.fontSize": 23, "auth.secret": "$secret" } }
INIT
    chmod 600 "$FAKE_HOST_INIT_FILE"
  fi
  if [ -n "$bridge" ]; then
    printf '{"schema":"trich-window-state/v1","width":455,"height":225,"maximized":false,"fullscreen":false,"theme":"dark"}\n' >"$bridge"
    chmod 600 "$bridge"
  fi
  exit 7
fi
if [ -n "$bridge" ]; then
  printf '{"schema":"trich-window-state/v1","width":445,"height":215,"maximized":false,"fullscreen":false,"theme":"dark"}\n' >"$bridge"
  chmod 600 "$bridge"
fi
exit 0
EOF
chmod +x "$IR_HOST"

IR_PROF="$TMP/ir-profile"
IR_WORK="$TMP/ir-work"
IR_SESS="$TMP/sess-ir"
SESSIONS+=("$IR_SESS")
IR_RESTORE="$TMP/ir-restore.json"
IR_HOME="$TMP/ir-home"
IR_SECRET='IR_PROFILE_SECRET_SENTINEL_7d19'
mkdir -p "$IR_PROF" "$IR_WORK" "$IR_HOME"
chmod 700 "$IR_PROF"
printf 'alpha\n' >"$IR_WORK/a.txt"
printf 'base-b\n' >"$IR_WORK/b.txt"
cat >"$IR_PROF/init.json" <<EOF
{ "schema": "trich-init-input/v1", "options": { "core.fontSize": 21, "auth.secret": "$IR_SECRET" } }
EOF
chmod 600 "$IR_PROF/init.json"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" HOME="$IR_HOME" \
  "$PROF_CLI" --profile Restart --profile-dir "$IR_PROF" \
  window set '{"width":430,"height":210,"maximized":false,"fullscreen":false}' >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" HOME="$IR_HOME" \
  FAKE_HOST_REAL=1 FAKE_HOST_REAL_BIN="$REPO_ROOT/host-wayland/trich-host" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$IR_LAUNCHER" --profile Restart --profile-dir "$IR_PROF" \
  --runtime "$IR_SESS" --work "$IR_WORK" --restore-file "$IR_RESTORE" \
  --no-build --exit-after-ready --width 640 --height 240 \
  --script "$AUTO_SCRIPT_BUILD" \
  >"$TMP/ir-setup.out" 2>"$TMP/ir-setup.err" || {
  cat "$TMP/ir-setup.out" "$TMP/ir-setup.err" >&2 || true
  fail "interactive restart setup launch failed"
}
IR_PID1=$(cat "$IR_SESS/service.pid")
IR_TOKEN1=$(cat "$IR_SESS/token")
[ ! -e "$IR_RESTORE" ] || fail "interactive restart setup unexpectedly had restore file"
IR_COUNT="$TMP/ir-host-count"
IR_ARGV_PREFIX="$TMP/ir-host-argv"
IR_CFG_COPY_PREFIX="$TMP/ir-config-copy"
IR_CFG_MODE_PREFIX="$TMP/ir-config-mode"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" HOME="$IR_HOME" \
  FAKE_HOST_COUNT_FILE="$IR_COUNT" FAKE_HOST_ARGV_PREFIX="$IR_ARGV_PREFIX" \
  FAKE_HOST_CONFIG_COPY_PREFIX="$IR_CFG_COPY_PREFIX" \
  FAKE_HOST_CONFIG_MODE_PREFIX="$IR_CFG_MODE_PREFIX" \
  FAKE_HOST_INIT_FILE="$IR_PROF/init.json" FAKE_HOST_INIT_SECRET="$IR_SECRET" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 \
  "$IR_LAUNCHER" --profile Restart --profile-dir "$IR_PROF" \
  --runtime "$IR_SESS" --work "$IR_WORK" --restore-file "$IR_RESTORE" \
  --no-build >"$TMP/ir-run.out" 2>"$TMP/ir-run.err" || {
  cat "$TMP/ir-run.out" "$TMP/ir-run.err" >&2 || true
  fail "interactive restart loop failed"
}
[ "$(cat "$IR_COUNT")" = "2" ] || fail "interactive restart host not invoked exactly twice"
IR_PID2=$(cat "$IR_SESS/service.pid")
IR_TOKEN2=$(cat "$IR_SESS/token")
[ "$IR_PID2" != "$IR_PID1" ] || fail "interactive restart kept old service pid"
wait_process_dead "$IR_PID1" || fail "interactive restart old service pid alive"
kill -0 "$IR_PID2" 2>/dev/null || fail "interactive restart new service not alive"
[ "$IR_TOKEN2" != "$IR_TOKEN1" ] || fail "interactive restart reused old token"
grep -q '^trich: host requested restart (exit 7); auto-saving restore and restarting service$' \
  "$TMP/ir-run.err" || {
  cat "$TMP/ir-run.err" >&2 || true
  fail "interactive restart request notice missing"
}
[ "$(grep -c '^trich: auto-saved restore ' "$TMP/ir-run.err")" -eq 1 ] \
  || fail "interactive restart auto-save summary count != 1"
grep -Fq "path=$IR_RESTORE" "$TMP/ir-run.err" \
  || fail "interactive restart auto-save summary missing restore path"
grep -q "^trich: stopped pid=$IR_PID1 " "$TMP/ir-run.err" \
  || fail "interactive restart stop notice missing"
grep -q "^trich: started service pid=$IR_PID2 " "$TMP/ir-run.err" \
  || fail "interactive restart start notice missing"
grep -q '^fake-host invocation=1$' "$TMP/ir-run.out" \
  || fail "interactive restart first host output missing"
grep -q '^fake-host invocation=2$' "$TMP/ir-run.out" \
  || fail "interactive restart second host output missing"
node - "$IR_ARGV_PREFIX.1" "$IR_ARGV_PREFIX.2" "$IR_TOKEN1" "$IR_TOKEN2" <<'NODE'
const fs = require('fs')
function args(p) { return fs.readFileSync(p, 'utf8').split('\n').slice(0, -1) }
function val(a, f) { const i = a.indexOf(f); return i >= 0 ? a[i + 1] : null }
const a1 = args(process.argv[2])
const a2 = args(process.argv[3])
const tokens = [ process.argv[4], process.argv[5] ]
const fail = (m) => { console.error('interactive restart assert: ' + m); process.exit(1) }
if (val(a1, '--width') !== '430' || val(a1, '--height') !== '210')
  fail('first host args missing initial saved size: ' + JSON.stringify(a1))
if (val(a2, '--width') !== '455' || val(a2, '--height') !== '225')
  fail('second host args missing bridge-saved size: ' + JSON.stringify(a2))
for (const a of [ a1, a2 ]) {
  if (a.indexOf('--profile-config') < 0) fail('host missing profile config')
  if (a.indexOf('--token-file') < 0) fail('host missing token file path')
  if (a.indexOf('--no-restore-save') >= 0)
    fail('normal interactive restart host unexpectedly got --no-restore-save')
  for (const t of tokens)
    if (t && a.some(x => x.includes(t))) fail('host argv leaked token')
}
NODE
[ "$(cat "$IR_CFG_MODE_PREFIX.1")" = "600" ] \
  || fail "first profile config mode != 600"
[ "$(cat "$IR_CFG_MODE_PREFIX.2")" = "600" ] \
  || fail "second profile config mode != 600"
node - "$IR_CFG_COPY_PREFIX.1" "$IR_CFG_COPY_PREFIX.2" "$IR_SECRET" <<'NODE'
const fs = require('fs')
const fail = (m) => { console.error('interactive restart config: ' + m); process.exit(1) }
const c1 = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const c2 = JSON.parse(fs.readFileSync(process.argv[3], 'utf8'))
if (c1.options['core.fontSize'] !== 21) fail('first profile config stale')
if (c2.options['core.fontSize'] !== 23) fail('profile config not regenerated on restart')
if (c2.options['auth.secret'] !== process.argv[4]) fail('secret option missing')
NODE
[ ! -e "$IR_SESS/profile-config.json" ] \
  || fail "interactive restart left profile-config.json"
check_restore_file "$IR_RESTORE" "$IR_TOKEN1"
check_restore_split_edits "$IR_RESTORE" "$IR_TOKEN1"
IR_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" HOME="$IR_HOME" \
  "$PROF_CLI" --profile Restart --profile-dir "$IR_PROF" --json window)
printf '%s\n' "$IR_WIN" >"$TMP/ir-window.json"
node -e '
const fs = require("fs")
const w = JSON.parse(fs.readFileSync(process.argv[1], "utf8")).window
if (!w || w.width !== 445 || w.height !== 215) process.exit(1)
' "$TMP/ir-window.json" || fail "interactive restart final window state not saved"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$IR_LAUNCHER" status \
  --runtime "$IR_SESS" --json >"$TMP/ir-status.out" 2>"$TMP/ir-status.err" \
  || fail "interactive restart status --json failed"
grep -q '"running": true' "$TMP/ir-status.out" \
  || fail "interactive restart final service not running"
IR_CHECK_FILES=(
  "$TMP/ir-setup.out" "$TMP/ir-setup.err" "$TMP/ir-run.out" "$TMP/ir-run.err"
  "$TMP/ir-status.out" "$TMP/ir-status.err" "$IR_RESTORE"
  "$IR_SESS/host.log" "$IR_SESS/service.log" "$IR_SESS/service.argv"
)
for f in "${IR_CHECK_FILES[@]}"; do
  [ -e "$f" ] || continue
  for tok in "$IR_TOKEN1" "$IR_TOKEN2"; do
    [ -n "$tok" ] || continue
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "interactive restart leaked token into $f"
    fi
  done
  if grep -Fq -- "$IR_SECRET" "$f" 2>/dev/null; then
    fail "interactive restart leaked profile secret into $f"
  fi
done
pass "interactive host exit 7 loop: bridge, auto-save, fresh service, profile config regenerate, no leaks"

# Interactive restart honors --no-restore-save and keeps sentinel restore intact.
IR2_SESS="$TMP/sess-ir2"
SESSIONS+=("$IR2_SESS")
IR2_WORK="$TMP/ir2-work"
IR2_RESTORE="$TMP/ir2-restore.json"
mkdir -p "$IR2_WORK"
printf 'no-save\n' >"$IR2_WORK/n.txt"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" HOME="$IR_HOME" \
  FAKE_HOST_REAL=1 FAKE_HOST_REAL_BIN="$REPO_ROOT/host-wayland/trich-host" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$IR_LAUNCHER" --runtime "$IR2_SESS" --work "$IR2_WORK" \
  --restore-file "$IR2_RESTORE" --no-build --exit-after-ready \
  --width 420 --height 200 >"$TMP/ir2-setup.out" 2>"$TMP/ir2-setup.err" || {
  cat "$TMP/ir2-setup.out" "$TMP/ir2-setup.err" >&2 || true
  fail "interactive no-restore-save setup failed"
}
IR2_PID1=$(cat "$IR2_SESS/service.pid")
IR2_TOKEN1=$(cat "$IR2_SESS/token")
printf 'ir2-sentinel\n' >"$IR2_RESTORE"
chmod 600 "$IR2_RESTORE"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$XDG_CONFIG_HOME" HOME="$IR_HOME" \
  FAKE_HOST_COUNT_FILE="$TMP/ir2-count" FAKE_HOST_ARGV_PREFIX="$TMP/ir2-argv" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 \
  "$IR_LAUNCHER" --no-restore-save --runtime "$IR2_SESS" --work "$IR2_WORK" \
  --no-build \
  >"$TMP/ir2-run.out" 2>"$TMP/ir2-run.err" || {
  cat "$TMP/ir2-run.out" "$TMP/ir2-run.err" >&2 || true
  fail "interactive --no-restore-save restart loop failed"
}
[ "$(cat "$TMP/ir2-count")" = "2" ] \
  || fail "interactive --no-restore-save host not invoked exactly twice"
for n in 1 2; do
  grep -Fxq -- '--no-restore-save' "$TMP/ir2-argv.$n" \
    || fail "interactive --no-restore-save host $n missing forwarded flag"
done
IR2_PID2=$(cat "$IR2_SESS/service.pid")
[ "$IR2_PID2" != "$IR2_PID1" ] || fail "interactive --no-restore-save kept pid"
wait_process_dead "$IR2_PID1" || fail "interactive --no-restore-save old pid alive"
[ "$(cat "$IR2_RESTORE")" = "ir2-sentinel" ] \
  || fail "interactive --no-restore-save changed restore sentinel"
if grep -q 'auto-saved restore' "$TMP/ir2-run.out" "$TMP/ir2-run.err"; then
  fail "interactive --no-restore-save still auto-saved"
fi
grep -q '^trich: host requested restart (exit 7); auto-saving restore and restarting service$' \
  "$TMP/ir2-run.err" || fail "interactive --no-restore-save restart notice missing"
IR2_TOKEN2=$(cat "$IR2_SESS/token")
for f in "$TMP/ir2-run.out" "$TMP/ir2-run.err" "$IR2_SESS/host.log" \
         "$IR2_SESS/service.log" "$IR2_SESS/service.argv" "$IR2_RESTORE"; do
  [ -e "$f" ] || continue
  for tok in "$IR2_TOKEN1" "$IR2_TOKEN2"; do
    [ -n "$tok" ] || continue
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "interactive --no-restore-save leaked token into $f"
    fi
  done
done
pass "interactive host restart honors --no-restore-save and preserves sentinel"

# 55. Focused startup latency: additive TRICH_NATIVE_TIMING stage logs, single
#     service health probe on reuse, one consolidated profile store read, and
#     no make invocation when the host binary is already up to date.
SESS_STARTUP="$TMP/sess-startup-latency"
SESSIONS+=("$SESS_STARTUP")
WORK_STARTUP="$TMP/work-startup-latency"
mkdir -p "$WORK_STARTUP"
printf 'startup\n' >"$WORK_STARTUP/s.txt"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_STARTUP" --work "$WORK_STARTUP" \
  --exit-after-ready --width 420 --height 200 \
  >"$TMP/startup-warmup.out" 2>"$TMP/startup-warmup.err" || {
  cat "$TMP/startup-warmup.out" "$TMP/startup-warmup.err" >&2 || true
  fail "startup latency warmup launch failed"
}
grep -q '^stage ready ' "$TMP/startup-warmup.err" || fail "startup latency warmup host not ready"
STARTUP_PRE_HOST=""
i=1
while [ "$i" -le 3 ]; do
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test TRICH_NATIVE_TIMING=1 \
    timeout 30 "$LAUNCHER" --runtime "$SESS_STARTUP" --work "$WORK_STARTUP" \
    --exit-after-ready --width 420 --height 200 \
    >"$TMP/startup-timing-$i.out" 2>"$TMP/startup-timing-$i.err" || {
    cat "$TMP/startup-timing-$i.out" "$TMP/startup-timing-$i.err" >&2 || true
    fail "startup latency timing run $i failed"
  }
  grep -q '^stage ready ' "$TMP/startup-timing-$i.err" \
    || fail "startup latency timing run $i host not ready"
  for stage in cli_ready wayland_check build_host profile_state mounts_config \
               service_probe service_ready profile_config host_spawn host_exit; do
    grep -q "^trich: timing stage=$stage " "$TMP/startup-timing-$i.err" \
      || { cat "$TMP/startup-timing-$i.err" >&2 || true; fail "startup timing stage $stage missing"; }
  done
  grep -q '^trich: timing stage=build_host .* rebuilt=0 ' \
    "$TMP/startup-timing-$i.err" \
    || fail "startup timing run $i did not skip up-to-date host build"
  build_delta=$(sed -n 's/^trich: timing stage=build_host ms=[0-9.]* delta=\([0-9.]*\) .*/\1/p' \
    "$TMP/startup-timing-$i.err" | head -n 1)
  awk -v d="$build_delta" 'BEGIN { exit !(d >= 0 && d < 150) }' \
    || fail "host build freshness check too slow (${build_delta}ms)"
  probe_count=$(grep -c '^trich: timing stage=service_probe ' \
    "$TMP/startup-timing-$i.err" || true)
  [ "$probe_count" -eq 1 ] \
    || fail "startup timing run $i made $probe_count service probes"
  grep -q '^trich: timing stage=service_probe .* live=1$' \
    "$TMP/startup-timing-$i.err" || fail "startup timing run $i did not probe live service"
  grep -q '^trich: timing stage=service_ready .* started=0$' \
    "$TMP/startup-timing-$i.err" || fail "startup timing run $i did not reuse service"
  host_spawn_ms=$(sed -n 's/^trich: timing stage=host_spawn ms=\([0-9.]*\) .*/\1/p' \
    "$TMP/startup-timing-$i.err" | head -n 1)
  STARTUP_PRE_HOST="$STARTUP_PRE_HOST$host_spawn_ms
"
  i=$((i + 1))
done
STARTUP_MEDIAN=$(printf '%s' "$STARTUP_PRE_HOST" | sed '/^$/d' | sort -n | awk '
  { a[NR] = $1 }
  END { print a[(NR + 1) / 2] }')
echo "  launcher pre-host-spawn ms: $(printf '%s' "$STARTUP_PRE_HOST" | sed '/^$/d' | tr '\n' ' ')median=$STARTUP_MEDIAN"
awk -v m="$STARTUP_MEDIAN" 'BEGIN { exit !(m > 0 && m < 1500) }' \
  || fail "startup launcher pre-host median too slow (${STARTUP_MEDIAN}ms)"
# A failing make on PATH must not matter when the host binary is current.
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test PATH="$FAKE_BIN:$PATH" \
  timeout 30 "$LAUNCHER" --runtime "$SESS_STARTUP" --work "$WORK_STARTUP" \
  --exit-after-ready --width 420 --height 200 \
  >"$TMP/startup-fastpath.out" 2>"$TMP/startup-fastpath.err" || {
  cat "$TMP/startup-fastpath.out" "$TMP/startup-fastpath.err" >&2 || true
  fail "up-to-date host launch unexpectedly invoked make"
}
grep -q "^trich: reusing service pid=" "$TMP/startup-fastpath.err" \
  || fail "up-to-date fast path did not reuse live service"
grep -q '^stage ready ' "$TMP/startup-fastpath.err" \
  || fail "up-to-date fast path host not ready"
pass "startup latency timing stages, single service probe, make fast-path skip"

# 56. Host build freshness is derived from the host Makefile (every host
#     source/header fixed there, client/core/syntax headers and objects, syntax
#     Makefile/query/vendor deps, syntax archive, protocol XMLs, plus Makefile
#     itself). Probe in an isolated sandbox with a fake make and fake host so
#     worktree binaries/mtimes are never modified: an up-to-date tree skips
#     make (rebuilt=0), and making any listed dependency newer than the host
#     binary forces a rebuild decision (rebuilt=1) naming that path. Also probe
#     missing and unreadable build inputs and service build freshness.
FSH="$TMP/sandbox-freshness"
FSH_HW="$FSH/host-wayland"
FSH_LAUNCHER="$FSH/bin/trich"
FSH_RT="$TMP/sess-freshness"
SESSIONS+=("$FSH_RT")
FSH_WORK="$TMP/work-freshness"
FSH_PROF="$TMP/prof-freshness"
FSH_MAKE_BIN="$TMP/fresh-make-bin"
FSH_MAKE_LOG="$TMP/fresh-make.log"
FSH_PROTOCOLS="$FSH/protocols"
mkdir -p "$FSH/bin" "$FSH_HW" "$FSH_WORK" "$FSH_MAKE_BIN" \
         "$TMP/fresh-config" "$TMP/fresh-home"
printf 'freshness\n' >"$FSH_WORK/f.txt"
copy_launcher "$FSH_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$FSH/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$FSH/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$FSH/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$FSH/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$FSH/bin/trich-init.mjs"
cp "$HERE/trich-session" "$FSH/bin/trich-session"
cp "$HERE/trich-session.mjs" "$FSH/bin/trich-session.mjs"
chmod +x "$FSH_LAUNCHER"
cp "$REPO_ROOT/host-wayland/Makefile" "$FSH_HW/Makefile"
install_sandbox_service "$FSH"
node - "$REPO_ROOT/host-wayland" "$FSH_HW" "$FSH_PROTOCOLS" \
  "$TMP/fresh-deps.txt" "$TMP/fresh-missing-path.txt" <<'NODE'
const cp = require('child_process')
const fs = require('fs')
const path = require('path')
const realHw = process.argv[2]
const sbHw = process.argv[3]
const sbProto = process.argv[4]
const listPath = process.argv[5]
const missingPath = process.argv[6]
const makeEnv = { ...process.env }

delete makeEnv.WAYLAND_PROTOCOLS_DIR
const text = cp.execFileSync('make', [ '-C', realHw, '-p', '-n' ],
  { encoding: 'utf8', stdio: [ 'ignore', 'pipe', 'ignore' ], env: makeEnv })
const vars = {}
for (const line of text.split('\n')) {
  const m = /^([A-Z0-9_]+) := (.*)$/.exec(line)
  if (m && vars[ m[ 1 ] ] === undefined)
    vars[ m[ 1 ] ] = m[ 2 ].trim()
}
function words(name) {
  return (vars[ name ] || '').split(/\s+/).filter(x => x.length > 0)
}
function requireWords(name) {
  const out = words(name)
  if (out.length == 0)
    throw new Error('Makefile-derived dependency category is empty: ' + name)
  return out
}
function touch(rel) {
  const dst = path.resolve(sbHw, rel)

  fs.mkdirSync(path.dirname(dst), { recursive: true })
  fs.writeFileSync(dst, '')
}
for (const name of [ 'HOST_SOURCES', 'HOST_HEADERS', 'CLIENT_SOURCE',
                     'CORE_OBJS', 'CORE_HEADERS', 'SYNTAX_HEADERS',
                     'SYNTAX_DEPS', 'SYNTAX_LIB', 'XDG_SHELL_XML',
                     'VIEWPORTER_XML' ])
  requireWords(name)
const testDeps = new Set()
for (const name of [ 'HOST_SOURCES', 'HOST_HEADERS', 'CLIENT_SOURCE',
                     'CORE_HEADERS', 'SYNTAX_HEADERS' ]) {
  for (const rel of words(name)) {
    touch(rel)
    testDeps.add(path.resolve(sbHw, rel))
  }
}
for (const obj of words('CORE_OBJS')) {
  const rel = '../slice/' + path.basename(obj).replace(/\.o$/, '') + '.c'

  touch(rel)
  testDeps.add(path.resolve(sbHw, rel))
}
for (const rel of words('SYNTAX_DEPS')) {
  touch(rel)
  testDeps.add(path.resolve(sbHw, rel))
}
for (const rel of words('SYNTAX_LIB')) {
  touch(rel)
  testDeps.add(path.resolve(sbHw, rel))
}
const protoDir = path.resolve(realHw, vars.WAYLAND_PROTOCOLS_DIR || '.')
for (const rel of words('XDG_SHELL_XML').concat(words('VIEWPORTER_XML'))) {
  const abs = path.resolve(realHw, rel)
  let relToProto = path.relative(protoDir, abs)

  if (relToProto.startsWith('..') || path.isAbsolute(relToProto))
    relToProto = path.join('stable', path.basename(path.dirname(abs)),
                           path.basename(abs))
  const dst = path.resolve(sbProto, relToProto)

  fs.mkdirSync(path.dirname(dst), { recursive: true })
  fs.writeFileSync(dst, '')
  testDeps.add(dst)
}
testDeps.add(path.resolve(sbHw, 'Makefile'))
fs.writeFileSync(missingPath, path.resolve(sbHw, words('HOST_SOURCES')[ 0 ]) + '\n')
fs.writeFileSync(listPath, [ ...testDeps ].sort().join('\n') + '\n')
NODE
printf '#!/bin/sh\nexit 0\n' >"$FSH_HW/trich-host"
chmod +x "$FSH_HW/trich-host"
cat >"$FSH_MAKE_BIN/make" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "$FRESH_MAKE_LOG"
exit 0
EOF
chmod +x "$FSH_MAKE_BIN/make"
find "$FSH" -type f -exec touch -d '2020-01-01 00:00:00 UTC' {} +
touch -d '2030-01-01 00:00:00 UTC' "$FSH_HW/trich-host"
: >"$FSH_MAKE_LOG"
fresh_launch() {
  fresh_label=$1
  XDG_CONFIG_HOME="$TMP/fresh-config" HOME="$TMP/fresh-home" \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
    WAYLAND_PROTOCOLS_DIR="$FSH_PROTOCOLS" \
    PATH="$FSH_MAKE_BIN:$PATH" FRESH_MAKE_LOG="$FSH_MAKE_LOG" \
    TRICH_NATIVE_TIMING=1 timeout 20 "$FSH_LAUNCHER" --runtime "$FSH_RT" \
    --work "$FSH_WORK" --profile-dir "$FSH_PROF" --exit-after-ready \
    --width 420 --height 200 >"$TMP/fresh-$fresh_label.out" \
    2>"$TMP/fresh-$fresh_label.err"
}
if ! fresh_launch setup; then
  cat "$TMP/fresh-setup.out" "$TMP/fresh-setup.err" >&2 || true
  fail "freshness sandbox setup launch failed"
fi
[ ! -s "$FSH_MAKE_LOG" ] || fail "up-to-date host tree unexpectedly invoked make"
grep -q '^trich: timing stage=build_host .* rebuilt=0 ' "$TMP/fresh-setup.err" \
  || { cat "$TMP/fresh-setup.err" >&2 || true; fail "up-to-date host tree did not report rebuilt=0"; }
FRESH_TOKEN=$(cat "$FSH_RT/token")
FRESH_DEPS=$(wc -l <"$TMP/fresh-deps.txt")
[ "$FRESH_DEPS" -ge 60 ] || fail "derived host dependency list too small ($FRESH_DEPS)"
while IFS= read -r dep; do
  [ -n "$dep" ] || continue
  touch -d '2031-01-01 00:00:00 UTC' "$dep"
  : >"$FSH_MAKE_LOG"
  if ! fresh_launch dep; then
    cat "$TMP/fresh-dep.out" "$TMP/fresh-dep.err" >&2 || true
    fail "freshness probe launch failed for $dep"
  fi
  [ -s "$FSH_MAKE_LOG" ] || {
    cat "$TMP/fresh-dep.err" >&2 || true
    fail "newer host dependency did not trigger rebuild: $dep"
  }
  grep -q '^trich: timing stage=build_host .* rebuilt=1 ' "$TMP/fresh-dep.err" \
    || { cat "$TMP/fresh-dep.err" >&2 || true; fail "freshness probe did not report rebuilt=1 for $dep"; }
  grep -Fq -- "$dep" "$TMP/fresh-dep.err" \
    || { cat "$TMP/fresh-dep.err" >&2 || true; fail "rebuild reason did not name $dep"; }
  if [ -n "$FRESH_TOKEN" ] && grep -Fq -- "$FRESH_TOKEN" "$TMP/fresh-dep.err"; then
    fail "freshness timing output leaked service token"
  fi
  touch -d '2020-01-01 00:00:00 UTC' "$dep"
done <"$TMP/fresh-deps.txt"

FSH_MISSING=$(cat "$TMP/fresh-missing-path.txt")
[ -f "$FSH_MISSING" ] || fail "missing-dependency probe path absent: $FSH_MISSING"
rm -f "$FSH_MISSING"
: >"$FSH_MAKE_LOG"
if ! fresh_launch missing; then
  cat "$TMP/fresh-missing.out" "$TMP/fresh-missing.err" >&2 || true
  fail "missing-dependency probe launch failed for $FSH_MISSING"
fi
[ -s "$FSH_MAKE_LOG" ] || fail "missing host dependency did not trigger rebuild: $FSH_MISSING"
grep -q '^trich: timing stage=build_host .* rebuilt=1 ' "$TMP/fresh-missing.err" \
  || { cat "$TMP/fresh-missing.err" >&2 || true; fail "missing host dependency did not report rebuilt=1"; }
grep -Fq -- "$FSH_MISSING" "$TMP/fresh-missing.err" \
  || { cat "$TMP/fresh-missing.err" >&2 || true; fail "missing dependency rebuild reason did not name $FSH_MISSING"; }
printf '' >"$FSH_MISSING"
touch -d '2020-01-01 00:00:00 UTC' "$FSH_MISSING"

if [ "$(id -u)" -ne 0 ]; then
  FSH_PROTO_PARENT="$FSH_PROTOCOLS/stable/viewporter"
  FSH_PROTO_XML="$FSH_PROTO_PARENT/viewporter.xml"
  chmod 000 "$FSH_PROTO_PARENT"
  rc=0
  fresh_launch unreadable || rc=$?
  chmod 755 "$FSH_PROTO_PARENT"
  if [ "$rc" -ne 0 ]; then
    cat "$TMP/fresh-unreadable.out" "$TMP/fresh-unreadable.err" >&2 || true
    fail "unreadable-dependency probe launch failed for $FSH_PROTO_XML"
  fi
  [ -s "$FSH_MAKE_LOG" ] || fail "unreadable host dependency did not trigger rebuild: $FSH_PROTO_XML"
  grep -q '^trich: timing stage=build_host .* rebuilt=1 ' "$TMP/fresh-unreadable.err" \
    || { cat "$TMP/fresh-unreadable.err" >&2 || true; fail "unreadable host dependency did not report rebuilt=1"; }
  grep -Fq -- "$FSH_PROTO_XML" "$TMP/fresh-unreadable.err" \
    || { cat "$TMP/fresh-unreadable.err" >&2 || true; fail "unreadable dependency rebuild reason did not name $FSH_PROTO_XML"; }
fi

: >"$FSH_MAKE_LOG"
if ! fresh_launch final; then
  cat "$TMP/fresh-final.out" "$TMP/fresh-final.err" >&2 || true
  fail "freshness final up-to-date launch failed"
fi
[ ! -s "$FSH_MAKE_LOG" ] || fail "final up-to-date host tree unexpectedly invoked make"
grep -q '^trich: timing stage=build_host .* rebuilt=0 ' "$TMP/fresh-final.err" \
  || fail "final up-to-date host tree did not report rebuilt=0"
pass "host build freshness lists derived from Makefile ($FRESH_DEPS inputs incl SYNTAX_DEPS/SYNTAX_LIB/protocol XMLs); newer/missing/unreadable dep triggers rebuild, up-to-date skips make"

# 56b. Service build freshness is derived from logic-go/Makefile/go.mod/all
#      non-test *.go/optional go.sum; probe via read-only doctor in a copied sandbox so
#      canonical binaries/sources and mtimes are never touched.
FSHS="$TMP/sandbox-svc-freshness"
FSHS_LOGIC="$FSHS/logic-go"
FSHS_LAUNCHER="$FSHS/bin/trich"
FSHS_RT="$TMP/svc-fresh-rt"
mkdir -p "$FSHS/bin" "$FSHS_LOGIC/.build"
copy_launcher "$FSHS_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$FSHS/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$FSHS/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$FSHS/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$FSHS/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$FSHS/bin/trich-init.mjs"
chmod +x "$FSHS_LAUNCHER"
cp "$REPO_ROOT/logic-go/Makefile" "$FSHS_LOGIC/Makefile"
cp "$REPO_ROOT/logic-go/go.mod" "$FSHS_LOGIC/go.mod"
copy_logic_go_sources "$FSHS_LOGIC"
printf '#!/bin/sh\nexit 0\n' >"$FSHS_LOGIC/.build/trich-service"
printf '#!/bin/sh\nexit 0\n' >"$FSHS_LOGIC/trich-service"
chmod +x "$FSHS_LOGIC/.build/trich-service" "$FSHS_LOGIC/trich-service"
ln -s "$REPO_ROOT/host-wayland" "$FSHS/host-wayland"
find "$FSHS_LOGIC" -type f -exec touch -d '2020-01-01 00:00:00 UTC' {} +
touch -d '2040-01-01 00:00:00 UTC' "$FSHS_LOGIC/.build/trich"
touch -d '2030-01-01 00:00:00 UTC' "$FSHS_LOGIC/.build/trich-service" \
  "$FSHS_LOGIC/trich-service"
svc_fresh_doctor() {
  svc_label=$1
  svc_rc=0
  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR GO=/nonexistent/go timeout 10 \
    "$FSHS_LAUNCHER" doctor --runtime "$FSHS_RT" \
    >"$TMP/svc-fresh-$svc_label.out" 2>"$TMP/svc-fresh-$svc_label.err" || svc_rc=$?
  if [ "$svc_rc" -eq 124 ]; then
    cat "$TMP/svc-fresh-$svc_label.out" "$TMP/svc-fresh-$svc_label.err" >&2 || true
    fail "service freshness doctor timed out ($svc_label)"
  fi
}
svc_assert_fresh() {
  svc_label=$1
  svc_fresh_doctor "$svc_label"
  grep -q '^\[ok\] service binary: fresh' "$TMP/svc-fresh-$svc_label.out" \
    || { cat "$TMP/svc-fresh-$svc_label.out" "$TMP/svc-fresh-$svc_label.err" >&2 || true; fail "service freshness expected fresh ($svc_label)"; }
}
svc_assert_stale() {
  svc_label=$1
  svc_path=$2
  svc_fresh_doctor "$svc_label"
  grep -q '^\[fail\] service binary is stale/missing' "$TMP/svc-fresh-$svc_label.out" \
    || { cat "$TMP/svc-fresh-$svc_label.out" "$TMP/svc-fresh-$svc_label.err" >&2 || true; fail "service freshness expected stale/fail ($svc_label)"; }
  grep -Fq -- "$svc_path" "$TMP/svc-fresh-$svc_label.out" \
    || { cat "$TMP/svc-fresh-$svc_label.out" "$TMP/svc-fresh-$svc_label.err" >&2 || true; fail "service stale reason did not name $svc_path ($svc_label)"; }
}
svc_assert_fresh initial
printf 'example.invalid/mod v1.0.0 h1:test\n' >"$FSHS_LOGIC/go.sum"
touch -d '2020-01-01 00:00:00 UTC' "$FSHS_LOGIC/go.sum"
svc_assert_fresh go-sum-old
svc_deps=("$FSHS_LOGIC/Makefile" "$FSHS_LOGIC/go.mod" "$FSHS_LOGIC/go.sum")
while IFS= read -r dep; do
  svc_deps+=("$dep")
done < <(find "$FSHS_LOGIC" -type f -name '*.go' ! -name '*_test.go' | LC_ALL=C sort)
SVC_DEPS=${#svc_deps[@]}
svc_idx=0
for dep in "${svc_deps[@]}"; do
  svc_idx=$((svc_idx + 1))
  touch -d '2031-01-01 00:00:00 UTC' "$dep"
  svc_assert_stale "dep-$svc_idx" "$dep"
  touch -d '2020-01-01 00:00:00 UTC' "$dep"
done
rm -f "$FSHS_LOGIC/go.mod"
svc_assert_stale missing-go-mod "$FSHS_LOGIC/go.mod"
cp "$REPO_ROOT/logic-go/go.mod" "$FSHS_LOGIC/go.mod"
touch -d '2020-01-01 00:00:00 UTC' "$FSHS_LOGIC/go.mod"
mv "$FSHS_LOGIC/.build/trich-service" "$FSHS_LOGIC/.build/trich-service.off"
svc_assert_stale missing-dir "$FSHS_LOGIC/.build/trich-service"
mv "$FSHS_LOGIC/.build/trich-service.off" "$FSHS_LOGIC/.build/trich-service"
if [ "$(id -u)" -ne 0 ]; then
  chmod 111 "$FSHS_LOGIC"
  svc_fresh_doctor unreadable-dir
  chmod 755 "$FSHS_LOGIC"
  grep -q '^\[fail\] service binary is stale/missing' "$TMP/svc-fresh-unreadable-dir.out" \
    || { cat "$TMP/svc-fresh-unreadable-dir.out" "$TMP/svc-fresh-unreadable-dir.err" >&2 || true; fail "unreadable service source dir expected stale/fail"; }
  grep -Fq -- "cannot read service sources in $FSHS_LOGIC" "$TMP/svc-fresh-unreadable-dir.out" \
    || { cat "$TMP/svc-fresh-unreadable-dir.out" "$TMP/svc-fresh-unreadable-dir.err" >&2 || true; fail "unreadable service source dir reason did not name $FSHS_LOGIC"; }
fi
svc_assert_fresh final
pass "service build freshness covers Makefile/go.mod/all non-test *.go recursively/optional go.sum ($SVC_DEPS inputs); stale/missing/unreadable reasons name paths, fresh passes"

# 57. Global option layer: launch merge/precedence, profile overrides, CLI
#     flags win, Options bridge writes profile-only + delete fallback, invalid/
#     unsafe global generic warnings, absent-global fast path without
#     trich-profile-config import, doctor/status metadata-only, non-leak.
GL_HOME="$TMP/gl-home"
GL_XDG="$TMP/gl-xdg"
mkdir -p "$GL_HOME" "$GL_XDG"
GL_PROF_BIN="$HERE/trich-profile"
GL_CONFIG_BIN="$HERE/trich-profile-config"
gl_prof() {
  env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" "$GL_PROF_BIN" "$@"
}
gl_assert_eq() {
  label=$1
  got=$2
  want=$3
  if [ "$got" != "$want" ]; then
    fail "$label (got [$got], want [$want])"
  fi
}
GL_SB="$TMP/sandbox-global"

GL_LAUNCHER="$GL_SB/bin/trich"
GL_SVC="$GL_SB/logic-go/trich-service"
GL_HOST="$GL_SB/host-wayland/trich-host"
GL_REAL_BIN="$REPO_ROOT/logic-go/.build/trich-service"
mkdir -p "$GL_SB/bin" "$GL_SB/logic-go/.build" \
         "$GL_SB/host-wayland"
copy_launcher "$GL_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$GL_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$GL_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$GL_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$GL_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$GL_SB/bin/trich-init.mjs"
chmod +x "$GL_LAUNCHER"
cp "$REPO_ROOT/logic-go/go.mod" "$GL_SB/logic-go/go.mod"
cp "$REPO_ROOT/logic-go/Makefile" "$GL_SB/logic-go/Makefile"
copy_logic_go_sources "$GL_SB/logic-go"
cat >"$GL_SVC" <<EOF
#!/usr/bin/env bash
set -euo pipefail
if [ -n "\${FAKE_SVC_ARGV:-}" ]; then
  printf '%s\n' "\$@" >"\$FAKE_SVC_ARGV"
fi
args=()
while [ "\$#" -gt 0 ]; do
  case "\$1" in
    --profile-config|--opencode-mounts-extra)
      shift 2
      ;;
    *)
      args+=("\$1")
      shift
      ;;
  esac
done
exec "$GL_REAL_BIN" "\${args[@]}"
EOF
chmod +x "$GL_SVC"
cp "$GL_REAL_BIN" "$GL_SB/logic-go/.build/trich-service"
chmod +x "$GL_SB/logic-go/.build/trich-service"
cat >"$GL_HOST" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -n "${FAKE_HOST_ARGV:-}" ]; then
  printf '%s\n' "$@" >"$FAKE_HOST_ARGV"
fi
cfg=""
bridge=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --profile-config)
      [ "$#" -ge 2 ] || exit 2
      cfg=$2
      shift 2
      ;;
    --window-state-file)
      [ "$#" -ge 2 ] || exit 2
      bridge=$2
      shift 2
      ;;
    *)
      shift
      ;;
  esac
done
if [ -n "$cfg" ] && [ -f "$cfg" ] && [ -n "${FAKE_HOST_CONFIG_COPY:-}" ]; then
  cp "$cfg" "$FAKE_HOST_CONFIG_COPY"
fi
if [ -n "$bridge" ] && [ -n "${FAKE_HOST_BRIDGE_FIXTURE:-}" ]; then
  cp "$FAKE_HOST_BRIDGE_FIXTURE" "$bridge"
  chmod 600 "$bridge"
fi
exit "${FAKE_HOST_RC:-0}"
EOF
chmod +x "$GL_HOST"

GL_WORK="$TMP/work-global-layer"
GL_PROF_MAIN="$TMP/gl-prof-main"
GL_SESS="$TMP/sess-global-layer"
GL_MOUNTS="$GL_SESS/opencode-mounts-extra.json"
SESSIONS+=("$GL_SESS")
mkdir -p "$GL_WORK/global-dir" "$GL_WORK/profile-dir" "$GL_WORK/explicit-dir"
GL_SECRET='GLOBAL_LAYER_SECRET_SENTINEL_3d9a'
gl_prof --global opt set core.fontSize 18 >/dev/null
gl_prof --global opt set core.theme.mode '"light"' >/dev/null
gl_prof --global opt set ruler.col 80 >/dev/null
gl_prof --global opt set code.mounts.extra \
  '[{"path":"'"$GL_WORK"'/global-dir"}]' >/dev/null
gl_prof --global --string opt set auth.secret "$GL_SECRET" >/dev/null

gl_launch() {
  out=$1
  err=$2
  argv=$3
  cfg=$4
  shift 4
  env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" \
    FAKE_SVC_ARGV="$GL_SVC_LOG" FAKE_HOST_ARGV="$argv" \
    FAKE_HOST_CONFIG_COPY="$cfg" \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
    "$GL_LAUNCHER" --profile Main --profile-dir "$GL_PROF_MAIN" \
    --runtime "$GL_SESS" --work "$GL_WORK" --no-build \
    --width 420 --height 200 "$@" >"$out" 2>"$err"
}

# Global-only launch: saved zoom (--size), theme/mounts via merged profile
# config and managed mounts file; global values never copied into profile db.
GL_SVC_LOG="$TMP/gl-svc1.txt"
gl_launch "$TMP/gl-run1.out" "$TMP/gl-run1.err" \
  "$TMP/gl-host1.txt" "$TMP/gl-config1.json" --exit-after-ready || {
  cat "$TMP/gl-run1.out" "$TMP/gl-run1.err" >&2 || true
  fail "global-only launch failed"
}
gl_check_args() {
  file=$1
  label=$2
  shift 2
  node - "$file" "$@" <<'NODE'
const fs = require('fs')
const args = fs.readFileSync(process.argv[2], 'utf8').split('\n').slice(0, -1)
const fail = m => { console.error(m); process.exit(1) }
const check = (flag, want, count) => {
  const vals = []
  for (let i = 0; i + 1 < args.length; i++)
    if (args[i] === flag) vals.push(args[i + 1])
  if (vals.length !== count) fail(flag + ' count ' + vals.length + ' != ' + count)
  if (want !== null && vals[0] !== want) fail(flag + ' got ' + vals[0] + ' want ' + want)
}
for (let i = 3; i < process.argv.length; i += 3)
  check(process.argv[i], process.argv[i + 1] === '-' ? null : process.argv[i + 1], Number(process.argv[i + 2]))
NODE
}
gl_check_args "$TMP/gl-host1.txt" "global launch host argv" \
  --size 18 1 --profile-config - 1 --work - 0
GL_CFG1="$TMP/gl-config1.json" GL_MOUNTS="$GL_SESS/opencode-mounts-extra.json" \
  GL_SECRET="$GL_SECRET" GL_WORK="$GL_WORK" GL_SVC_ARGV="$GL_SVC_LOG" \
  node --input-type=module -e '
import Fs from "node:fs"
const fail = m => { console.error("assert: " + m); process.exit(1) }
const cfg = JSON.parse(Fs.readFileSync(process.env.GL_CFG1, "utf8"))
if (cfg.options["core.fontSize"] !== 18) fail("global fontSize not in config")
if (cfg.options["core.theme.mode"] !== "light") fail("global theme not in config")
if (cfg.options["ruler.col"] !== 80) fail("global ruler missing")
if (cfg.options["auth.secret"] !== process.env.GL_SECRET) fail("global option value")
if (JSON.stringify(cfg.options["code.mounts.extra"]) !==
    JSON.stringify([ { path: process.env.GL_WORK + "/global-dir" } ])) fail("global mounts")
const mounts = JSON.parse(Fs.readFileSync(process.env.GL_MOUNTS, "utf8"))
if (!mounts.some(m => m.path === process.env.GL_WORK + "/global-dir")) fail("managed mounts missing global")
const svc = Fs.readFileSync(process.env.GL_SVC_ARGV, "utf8").split("\n")
if (!svc.includes("--opencode-mounts-extra")) fail("service argv missing mounts")
if (!svc.includes("--profile-config")) fail("service argv missing config")
' || fail "global-only launch config/mounts contract"
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" list opt --json >"$TMP/gl-prof-empty.json"
GL_PEMPTY="$TMP/gl-prof-empty.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GL_PEMPTY, "utf8"))
if (Object.keys(d.values).length !== 0) process.exit(1)
' || fail "global-only launch copied global opts into profile db"
[ -e "$GL_MOUNTS" ] || fail "managed mounts file missing"
[ "$(stat -c %a "$GL_MOUNTS")" = "600" ] || fail "managed mounts mode != 600"

# Profile overrides win over global per key; global-only keys remain.
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt set core.fontSize 20 >/dev/null
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt set core.theme.mode '"dark"' >/dev/null
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt set code.mounts.extra \
  '[{"path":"'"$GL_WORK"'/profile-dir"}]' >/dev/null
GL_SVC_LOG="$TMP/gl-svc2.txt"
gl_launch "$TMP/gl-run2.out" "$TMP/gl-run2.err" \
  "$TMP/gl-host2.txt" "$TMP/gl-config2.json" --restart --exit-after-ready || {
  cat "$TMP/gl-run2.out" "$TMP/gl-run2.err" >&2 || true
  fail "profile override launch failed"
}
GL_PID2=$(cat "$GL_SESS/service.pid")
kill -0 "$GL_PID2" 2>/dev/null || fail "profile override service not alive"
gl_check_args "$TMP/gl-host2.txt" "profile override host argv" \
  --size 20 1 --profile-config - 1
GL_CFG2="$TMP/gl-config2.json" GL_MOUNTS="$GL_SESS/opencode-mounts-extra.json" \
  GL_WORK="$GL_WORK" node --input-type=module -e '
import Fs from "node:fs"
const fail = m => { console.error("assert: " + m); process.exit(1) }
const cfg = JSON.parse(Fs.readFileSync(process.env.GL_CFG2, "utf8"))
if (cfg.options["core.fontSize"] !== 20) fail("profile fontSize did not win")
if (cfg.options["core.theme.mode"] !== "dark") fail("profile theme did not win")
if (cfg.options["ruler.col"] !== 80) fail("global-only ruler did not remain")
if (JSON.stringify(cfg.options["code.mounts.extra"]) !==
    JSON.stringify([ { path: process.env.GL_WORK + "/profile-dir" } ])) fail("profile mounts did not win")
const mounts = JSON.parse(Fs.readFileSync(process.env.GL_MOUNTS, "utf8"))
const paths = mounts.map(m => m.path)
if (!paths.includes(process.env.GL_WORK + "/profile-dir")) fail("profile mount missing")
if (paths.includes(process.env.GL_WORK + "/global-dir")) fail("global mount leaked past profile override")
' || fail "profile override precedence contract"

# Explicit CLI flags still win downstream (--size/--theme/mounts merge).
GL_EXTRA="$TMP/gl-explicit-mounts.json"
printf '[{"path":"%s"}]\n' "$GL_WORK/explicit-dir" >"$GL_EXTRA"
GL_SVC_LOG="$TMP/gl-svc3.txt"
gl_launch "$TMP/gl-run3.out" "$TMP/gl-run3.err" \
  "$TMP/gl-host3.txt" "$TMP/gl-config3.json" --restart --exit-after-ready \
  --size 24 --theme light --opencode-mounts-extra "$GL_EXTRA" || {
  cat "$TMP/gl-run3.out" "$TMP/gl-run3.err" >&2 || true
  fail "CLI precedence launch failed"
}
gl_check_args "$TMP/gl-host3.txt" "CLI flags win host argv" \
  --size 24 1 --theme light 1 --profile-config - 1
GL_MOUNTS="$GL_SESS/opencode-mounts-extra.json" GL_WORK="$GL_WORK" \
  node --input-type=module -e '
import Fs from "node:fs"
const mounts = JSON.parse(Fs.readFileSync(process.env.GL_MOUNTS, "utf8"))
const paths = mounts.map(m => m.path)
if (paths[0] !== process.env.GL_WORK + "/explicit-dir") process.exit(1)
if (!paths.includes(process.env.GL_WORK + "/profile-dir")) process.exit(1)
' || fail "CLI explicit mounts did not merge/win"

# Options bridge edits persist to the profile opt table only; deleting a profile
# override falls back to the global value.
GL_BRIDGE="$TMP/gl-bridge.json"
GL_BRIDGE="$GL_BRIDGE" node --input-type=module -e '
import Fs from "node:fs"
Fs.writeFileSync(process.env.GL_BRIDGE, JSON.stringify({
  schema: "trich-window-state/v1",
  width: 420,
  height: 200,
  maximized: false,
  fullscreen: false,
  size_px: 19,
  theme: "light",
  options: {
    "ruler.col": 90,
    "core.throwOnWarn.enabled": true,
  },
}) + "\n")
'
chmod 600 "$GL_BRIDGE"
GL_SVC_LOG="$TMP/gl-svc4.txt"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" \
  FAKE_SVC_ARGV="$GL_SVC_LOG" FAKE_HOST_ARGV="$TMP/gl-host4.txt" \
  FAKE_HOST_CONFIG_COPY="$TMP/gl-config4.json" \
  FAKE_HOST_BRIDGE_FIXTURE="$GL_BRIDGE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$GL_LAUNCHER" --profile Main --profile-dir "$GL_PROF_MAIN" \
  --runtime "$GL_SESS" --work "$GL_WORK" --no-build --restart \
  --width 420 --height 200 >"$TMP/gl-run4.out" 2>"$TMP/gl-run4.err" || {
  cat "$TMP/gl-run4.out" "$TMP/gl-run4.err" >&2 || true
  fail "bridge persistence launch failed"
}
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt get ruler.col >"$TMP/gl-ruler-prof.out"
gl_assert_eq "bridge profile ruler.col" "$(cat "$TMP/gl-ruler-prof.out")" "90"
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt get core.throwOnWarn.enabled >"$TMP/gl-bool-prof.out"
gl_assert_eq "bridge profile bool" "$(cat "$TMP/gl-bool-prof.out")" "true"
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt get core.fontSize >"$TMP/gl-size-prof.out"
gl_assert_eq "bridge profile zoom" "$(cat "$TMP/gl-size-prof.out")" "19"
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt get core.theme.mode >"$TMP/gl-theme-prof.out"
gl_assert_eq "bridge profile theme" "$(cat "$TMP/gl-theme-prof.out")" '"light"'
gl_prof --global opt get ruler.col >"$TMP/gl-ruler-global.out"
gl_assert_eq "bridge did not write global ruler" "$(cat "$TMP/gl-ruler-global.out")" "80"
gl_prof --global opt get core.fontSize >"$TMP/gl-size-global.out"
gl_assert_eq "bridge did not write global zoom" "$(cat "$TMP/gl-size-global.out")" "18"
if gl_prof --global opt get core.throwOnWarn.enabled >/dev/null 2>&1; then
  fail "bridge wrote new key into global store"
fi
gl_prof --profile Main --profile-dir "$GL_PROF_MAIN" opt delete ruler.col >/dev/null
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" \
  "$GL_CONFIG_BIN" --profile Main --profile-dir "$GL_PROF_MAIN" \
  --no-write --json >"$TMP/gl-fallback.json" 2>"$TMP/gl-fallback.err" || {
  cat "$TMP/gl-fallback.json" "$TMP/gl-fallback.err" >&2 || true
  fail "delete profile fallback config failed"
}
GL_FALLBACK="$TMP/gl-fallback.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GL_FALLBACK, "utf8"))
if (d.options["ruler.col"] !== 80) process.exit(1)
if (d.options["core.throwOnWarn.enabled"] !== true) process.exit(1)
' || fail "profile delete did not fall back to global ruler.col"
pass "global option layer launch/precedence/CLI/bridge fallback"

# Invalid and unsafe global store warn generically and launch still succeeds.
GL_BAD_XDG="$TMP/gl-bad-xdg"
GL_BAD_PROF="$TMP/gl-bad-prof"
mkdir -p "$GL_BAD_PROF"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_BAD_XDG" HOME="$GL_HOME" \
  "$GL_PROF_BIN" --profile Main --profile-dir "$GL_BAD_PROF" opt set ruler.col 77 >/dev/null
GL_BAD_SECRET='GLOBAL_CORRUPT_SECRET_SENTINEL_91ac'
mkdir -p "$GL_BAD_XDG/trich"
chmod 700 "$GL_BAD_XDG/trich"
printf 'corrupt %s bytes\n' "$GL_BAD_SECRET" >"$GL_BAD_XDG/trich/global.json"
chmod 600 "$GL_BAD_XDG/trich/global.json"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_BAD_XDG" HOME="$GL_HOME" \
  FAKE_SVC_ARGV="$TMP/gl-bad-svc.txt" FAKE_HOST_ARGV="$TMP/gl-bad-host.txt" \
  FAKE_HOST_CONFIG_COPY="$TMP/gl-bad-config.json" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$GL_LAUNCHER" --profile Main --profile-dir "$GL_BAD_PROF" \
  --runtime "$GL_SESS" --work "$GL_WORK" --no-build --restart \
  --width 420 --height 200 \
  --exit-after-ready >"$TMP/gl-bad.out" 2>"$TMP/gl-bad.err" || {
  cat "$TMP/gl-bad.out" "$TMP/gl-bad.err" >&2 || true
  fail "corrupt global launch did not succeed"
}
grep -q 'global_store_invalid' "$TMP/gl-bad.err" || {
  cat "$TMP/gl-bad.err" >&2 || true
  fail "corrupt global generic warning missing"
}
for f in "$TMP/gl-bad.out" "$TMP/gl-bad.err" "$TMP/gl-bad-host.txt" \
         "$TMP/gl-bad-svc.txt" "$GL_SESS/service.log" "$GL_SESS/host.log"; do
  [ -e "$f" ] || continue
  if grep -Fq -- "$GL_BAD_SECRET" "$f"; then
    fail "corrupt global leaked value into $f"
  fi
done
GL_BAD_CFG="$TMP/gl-bad-config.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GL_BAD_CFG, "utf8"))
if (d.options["ruler.col"] !== 77) process.exit(1)
if (d.options["core.fontSize"] !== undefined) process.exit(1)
' || fail "corrupt global acted as no layer but profile config failed"

chmod 660 "$GL_BAD_XDG/trich/global.json"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_BAD_XDG" HOME="$GL_HOME" \
  FAKE_HOST_ARGV="$TMP/gl-unsafe-host.txt" FAKE_HOST_CONFIG_COPY="$TMP/gl-unsafe-config.json" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$GL_LAUNCHER" --profile Main --profile-dir "$GL_BAD_PROF" \
  --runtime "$GL_SESS" --work "$GL_WORK" --no-build --width 420 --height 200 \
  --exit-after-ready >"$TMP/gl-unsafe.out" 2>"$TMP/gl-unsafe.err" || {
  cat "$TMP/gl-unsafe.out" "$TMP/gl-unsafe.err" >&2 || true
  fail "unsafe global launch did not succeed"
}
grep -q 'global_store_invalid' "$TMP/gl-unsafe.err" || {
  cat "$TMP/gl-unsafe.err" >&2 || true
  fail "unsafe global generic warning missing"
}
if grep -Fq -- "$GL_BAD_SECRET" "$TMP/gl-unsafe.out" "$TMP/gl-unsafe.err"; then
  fail "unsafe global leaked value"
fi
chmod 600 "$GL_BAD_XDG/trich/global.json"
pass "invalid/unsafe global warns generically and launch succeeds"

# Unsafe global parent directory with absent global.json: launch exits with a
# warning before service/host/runtime side effects; doctor/status still report
# generic metadata warnings read-only and create nothing.
GL_UDIR_XDG="$TMP/gl-udir-xdg"
GL_UDIR_DIR="$GL_UDIR_XDG/trich"
GL_UDIR_DB="$GL_UDIR_DIR/global.json"
mkdir -p "$GL_UDIR_DIR"
chmod 770 "$GL_UDIR_DIR"
GL_UDIR_PID_BEFORE=$(cat "$GL_SESS/service.pid")
set +e
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_UDIR_XDG" HOME="$GL_HOME" \
  FAKE_HOST_ARGV="$TMP/gl-udir-host.txt" FAKE_HOST_CONFIG_COPY="$TMP/gl-udir-config.json" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$GL_LAUNCHER" --profile Main --profile-dir "$GL_BAD_PROF" \
  --runtime "$GL_SESS" --work "$GL_WORK" --no-build --restart \
  --width 420 --height 200 --exit-after-ready \
  >"$TMP/gl-udir.out" 2>"$TMP/gl-udir.err"
udir_launch_rc=$?
set -e
[ "$udir_launch_rc" -eq 2 ] || {
  cat "$TMP/gl-udir.out" "$TMP/gl-udir.err" >&2 || true
  fail "unsafe absent-db global launch exit $udir_launch_rc != 2"
}
grep -Fq "trich: warning: global init config unsafe (global_init_invalid; global init directory is unsafe; reason: directory $GL_UDIR_DIR mode 770 is accessible to group/other (expected 700); $GL_UDIR_DIR/init.json)" \
  "$TMP/gl-udir.err" || {
  cat "$TMP/gl-udir.err" >&2 || true
  fail "unsafe absent-db global init warning missing"
}
[ ! -e "$TMP/gl-udir-host.txt" ] && [ ! -e "$TMP/gl-udir-config.json" ] \
  || fail "unsafe absent-db global launch spawned host"
[ "$(cat "$GL_SESS/service.pid")" = "$GL_UDIR_PID_BEFORE" ] \
  || fail "unsafe absent-db global launch touched live service"
for f in "$TMP/gl-udir.out" "$TMP/gl-udir.err" "$TMP/gl-udir-host.txt" \
         "$TMP/gl-udir-config.json"; do
  [ -e "$f" ] || continue
  if grep -Fq -- "$GL_SECRET" "$f"; then
    fail "unsafe absent-db global leaked value into $f"
  fi
done
[ ! -e "$GL_UDIR_DB" ] || fail "unsafe absent-db global launch created global.json"
gl_assert_eq "unsafe absent-db dir mode preserved" "$(stat -c '%a' "$GL_UDIR_DIR")" "770"

GL_UDIR_RT="$TMP/gl-udir-doctor-runtime"
set +e
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_UDIR_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" doctor \
  --profile Main --profile-dir "$GL_BAD_PROF" --runtime "$GL_UDIR_RT" \
  >"$TMP/gl-udir-doctor.out" 2>"$TMP/gl-udir-doctor.err"
udir_doc_rc=$?
set -e
grep -q '^\[warn\] global options: unsafe (' "$TMP/gl-udir-doctor.out" || {
  cat "$TMP/gl-udir-doctor.out" >&2 || true
  fail "doctor unsafe absent-db global line missing (rc=$udir_doc_rc)"
}
grep -q 'global_store_invalid' "$TMP/gl-udir-doctor.out" || {
  cat "$TMP/gl-udir-doctor.out" >&2 || true
  fail "doctor unsafe absent-db global warning code missing"
}
[ ! -e "$GL_UDIR_DB" ] || fail "doctor created unsafe absent-db global store"
[ ! -e "$GL_UDIR_RT" ] || fail "doctor created runtime dir for unsafe absent-db global"
set +e
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_UDIR_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" status --json \
  --profile Main --profile-dir "$GL_BAD_PROF" --runtime "$GL_UDIR_RT" \
  >"$TMP/gl-udir-status.json" 2>"$TMP/gl-udir-status.err"
udir_st_rc=$?
set -e
GL_UDIR_STATUS="$TMP/gl-udir-status.json" GL_UDIR_DB="$GL_UDIR_DB" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GL_UDIR_STATUS, "utf8"))
const g = d.profile.global
if (!g) process.exit(1)
if (g.path !== process.env.GL_UDIR_DB) process.exit(2)
if (g.state !== "unsafe" || g.present !== false || g.safe !== false) process.exit(3)
if (g.options !== 0 || g.warning !== "global_store_invalid") process.exit(4)
' || fail "status --json unsafe absent-db global metadata contract (rc=$udir_st_rc)"
if grep -Fq -- "$GL_SECRET" "$TMP/gl-udir-status.json" "$TMP/gl-udir-status.err" \
    "$TMP/gl-udir-doctor.out" "$TMP/gl-udir-doctor.err"; then
  fail "unsafe absent-db global status/doctor leaked value"
fi
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_UDIR_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" status \
  --profile Main --profile-dir "$GL_BAD_PROF" --runtime "$GL_UDIR_RT" \
  >"$TMP/gl-udir-status-human.out" 2>"$TMP/gl-udir-status-human.err" || true
grep -Fq 'global=unsafe(present=0,safe=0,options=0)' "$TMP/gl-udir-status-human.out" || {
  cat "$TMP/gl-udir-status-human.out" >&2 || true
  fail "status human unsafe absent-db global summary missing"
}
[ ! -e "$GL_UDIR_DB" ] || fail "status created unsafe absent-db global store"
pass "unsafe global dir with absent db fails launch warning and warns generically in doctor/status"

# Absent-global init-absent fast path: no trich-profile-config dependency,
# timing stage lines present, merged profile options still forwarded.
GL_FAST_XDG="$TMP/gl-fast-xdg"
GL_FAST_PROF="$TMP/gl-fast-prof"
GL_FAST_SESS="$TMP/sess-global-fast"
SESSIONS+=("$GL_FAST_SESS")
mkdir -p "$GL_FAST_PROF"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_FAST_XDG" HOME="$GL_HOME" \
  "$GL_PROF_BIN" --profile Main --profile-dir "$GL_FAST_PROF" opt set ruler.col 33 >/dev/null
GL_FAST_SB="$TMP/sandbox-global-fast"
GL_FAST_LAUNCHER="$GL_FAST_SB/bin/trich"
mkdir -p "$GL_FAST_SB/bin" "$GL_FAST_SB/host-wayland"
copy_launcher "$GL_FAST_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$GL_FAST_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$GL_FAST_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$GL_FAST_SB/bin/trich-option-schema.mjs"
chmod +x "$GL_FAST_LAUNCHER"
cp "$GL_HOST" "$GL_FAST_SB/host-wayland/trich-host"
chmod +x "$GL_FAST_SB/host-wayland/trich-host"
install_sandbox_service "$GL_FAST_SB"
[ ! -e "$GL_FAST_SB/bin/trich-profile-config.mjs" ] || fail "fast sandbox unexpectedly has profile-config"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_FAST_XDG" HOME="$GL_HOME" \
  FAKE_HOST_ARGV="$TMP/gl-fast-host.txt" FAKE_HOST_CONFIG_COPY="$TMP/gl-fast-config.json" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test TRICH_NATIVE_TIMING=1 \
  timeout 25 "$GL_FAST_LAUNCHER" --profile Main --profile-dir "$GL_FAST_PROF" \
  --runtime "$GL_FAST_SESS" --work "$GL_WORK" --no-build --width 420 --height 200 \
  --exit-after-ready >"$TMP/gl-fast.out" 2>"$TMP/gl-fast.err" || {
  cat "$TMP/gl-fast.out" "$TMP/gl-fast.err" >&2 || true
  fail "absent-global fast-path launch failed"
}
for stage in cli_ready wayland_check build_host profile_state mounts_config \
             service_probe service_ready profile_config host_spawn host_exit; do
  grep -q "^trich: timing stage=$stage " "$TMP/gl-fast.err" \
    || { cat "$TMP/gl-fast.err" >&2 || true; fail "fast path timing stage $stage missing"; }
done
if grep -q 'profile config unavailable\|Cannot find module\|ERR_MODULE_NOT_FOUND' "$TMP/gl-fast.err"; then
  cat "$TMP/gl-fast.err" >&2 || true
  fail "absent-global fast path imported trich-profile-config"
fi
[ ! -e "$GL_FAST_XDG/trich/global.json" ] \
  || fail "absent-global launch created global store"
gl_check_args "$TMP/gl-fast-host.txt" "fast path host argv" \
  --profile-config - 1 --work - 0
GL_FAST_CFG="$TMP/gl-fast-config.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GL_FAST_CFG, "utf8"))
if (d.options["ruler.col"] !== 33) process.exit(1)
if (!d.warnings.some(w => w.code === "init_missing")) process.exit(1)
' || fail "fast path profile config failed"
pass "absent-global init-absent fast path stays fast without profile-config import"

# Doctor/status global diagnostics: read-only metadata (path/presence/safety/
# opt count), no values/secrets, no creation for absent global.
GL_DOC_RT="$TMP/gl-doctor-runtime"
GL_GLOBAL_DB="$GL_XDG/trich/global.json"
GL_GLOBAL_BEFORE=$(sha256sum "$GL_GLOBAL_DB" | cut -d' ' -f1)
GL_GLOBAL_MODE=$(stat -c %a "$GL_GLOBAL_DB")
set +e
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" doctor \
  --profile Main --profile-dir "$GL_PROF_MAIN" --runtime "$GL_DOC_RT" \
  >"$TMP/gl-doctor.out" 2>"$TMP/gl-doctor.err"
doc_rc=$?
set -e
grep -q '^\[ok\] global options: present (' "$TMP/gl-doctor.out" || {
  cat "$TMP/gl-doctor.out" >&2 || true
  fail "doctor global present line missing (rc=$doc_rc)"
}
grep -q 'opt_count=5' "$TMP/gl-doctor.out" || {
  cat "$TMP/gl-doctor.out" >&2 || true
  fail "doctor global opt_count missing"
}
if grep -Fq -- "$GL_SECRET" "$TMP/gl-doctor.out" "$TMP/gl-doctor.err"; then
  fail "doctor leaked global option value"
fi
[ ! -e "$GL_DOC_RT" ] || fail "doctor created runtime dir"
[ "$(sha256sum "$GL_GLOBAL_DB" | cut -d' ' -f1)" = "$GL_GLOBAL_BEFORE" ] \
  || fail "doctor modified global store"
gl_assert_eq "doctor preserved global mode" "$(stat -c %a "$GL_GLOBAL_DB")" "$GL_GLOBAL_MODE"
set +e
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" status --json \
  --profile Main --profile-dir "$GL_PROF_MAIN" --runtime "$GL_DOC_RT" \
  >"$TMP/gl-status.json" 2>"$TMP/gl-status.err"
st_rc=$?
set -e
GL_STATUS_JSON="$TMP/gl-status.json" GL_GLOBAL_DB="$GL_GLOBAL_DB" node --input-type=module -e '
import Fs from "node:fs"
const raw = Fs.readFileSync(process.env.GL_STATUS_JSON, "utf8")
if (raw.includes("GLOBAL_LAYER_SECRET_SENTINEL_3d9a")) process.exit(1)
const d = JSON.parse(raw)
const g = d.profile.global
if (!g) process.exit(2)
if (g.path !== process.env.GL_GLOBAL_DB) process.exit(3)
if (g.state !== "ok" || g.present !== true || g.safe !== true) process.exit(4)
if (g.options !== 5 || g.warning !== null) process.exit(5)
' || fail "status --json global metadata contract (rc=$st_rc)"
if grep -Fq -- "$GL_SECRET" "$TMP/gl-status.json" "$TMP/gl-status.err"; then
  fail "status --json leaked global option value"
fi
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" status \
  --profile Main --profile-dir "$GL_PROF_MAIN" --runtime "$GL_DOC_RT" \
  >"$TMP/gl-status-human.out" 2>"$TMP/gl-status-human.err" || true
grep -Fq 'global=ok(present=1,safe=1,options=5)' "$TMP/gl-status-human.out" || {
  cat "$TMP/gl-status-human.out" >&2 || true
  fail "status human global summary missing"
}
if grep -Fq -- "$GL_SECRET" "$TMP/gl-status-human.out" "$TMP/gl-status-human.err"; then
  fail "status human leaked global option value"
fi

GL_ABS_XDG="$TMP/gl-absent-xdg"
GL_ABS_PROF="$TMP/gl-absent-prof"
env -u TRICH_NATIVE_PROFILE_DIR XDG_CONFIG_HOME="$GL_ABS_XDG" HOME="$GL_HOME" \
  "$GL_PROF_BIN" --profile Main --profile-dir "$GL_ABS_PROF" path >/dev/null
set +e
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_ABS_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" doctor \
  --profile Main --profile-dir "$GL_ABS_PROF" --runtime "$GL_DOC_RT" \
  >"$TMP/gl-abs-doctor.out" 2>"$TMP/gl-abs-doctor.err"
set -e
grep -q '^\[info\] global options: absent (' "$TMP/gl-abs-doctor.out" || {
  cat "$TMP/gl-abs-doctor.out" >&2 || true
  fail "doctor absent global line missing"
}
if grep -q 'global_store_invalid' "$TMP/gl-abs-doctor.out"; then
  fail "doctor absent global warned"
fi
[ ! -e "$GL_ABS_XDG/trich/global.json" ] || fail "doctor created absent global store"
set +e
env -u TRICH_NATIVE_PROFILE_DIR -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
  XDG_CONFIG_HOME="$GL_ABS_XDG" HOME="$GL_HOME" timeout 20 "$LAUNCHER" status --json \
  --profile Main --profile-dir "$GL_ABS_PROF" --runtime "$GL_DOC_RT" \
  >"$TMP/gl-abs-status.json" 2>"$TMP/gl-abs-status.err"
set -e
GL_ABS_STATUS="$TMP/gl-abs-status.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GL_ABS_STATUS, "utf8"))
const g = d.profile.global
if (g.state !== "absent" || g.present !== false || g.options !== 0 || g.warning !== null)
  process.exit(1)
' || fail "status absent global metadata contract"
[ ! -e "$GL_ABS_XDG/trich/global.json" ] || fail "status created absent global store"

# Token/secret non-leak across launcher outputs/logs/status/doctor.
GL_TOKEN=$(cat "$GL_SESS/token")
for f in "$TMP"/gl-run*.out "$TMP"/gl-run*.err "$TMP"/gl-bad.out "$TMP"/gl-bad.err \
         "$TMP"/gl-unsafe.out "$TMP"/gl-unsafe.err "$TMP"/gl-fast.out "$TMP"/gl-fast.err \
         "$TMP"/gl-doctor.out "$TMP"/gl-doctor.err "$TMP"/gl-status.json \
         "$TMP"/gl-status.err "$TMP"/gl-status-human.out "$TMP"/gl-status-human.err \
         "$GL_SESS/service.log" "$GL_SESS/service.argv" "$GL_SESS/host.log"; do
  [ -e "$f" ] || continue
  if grep -Fq -- "$GL_TOKEN" "$f"; then
    fail "global layer launch leaked token into $f"
  fi
  if grep -Fq -- "$GL_SECRET" "$f"; then
    fail "global layer launch leaked option value into $f"
  fi
done
pass "doctor/status global metadata-only, absent no-create, token/value non-leak"

# 58. Option schema metadata + scope-aware window-state bridge: effective
#     config option_meta (types/defaults/sources/shadowed/layers), profile vs
#     global set/delete/fallback, global/profile isolation, legacy options map,
#     both-maps rejection, invalid/oversized whole-map ignore, delete-absent
#     no-create, secret/token non-leak.
SC_N_HOME="$TMP/sc-native-home"
SC_N_XDG="$TMP/sc-native-xdg"
mkdir -p "$SC_N_HOME"
SC_N_PROF="$TMP/sc-native-prof"
SC_N_SESS="$TMP/sess-scope-bridge"
SESSIONS+=("$SC_N_SESS")
SC_N_SECRET='SCOPE_BRIDGE_SECRET_8e31'
SC_N_GLOBAL_SECRET='SCOPE_GLOBAL_SECRET_8e30'
SC_N_PROFILE_SECRET='SCOPE_PROFILE_SECRET_8e2f'
sc_prof() {
  if [ "${1:-}" = "--global" ]; then
    env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_N_HOME" XDG_CONFIG_HOME="$SC_N_XDG" \
      "$GL_PROF_BIN" "$@"
  else
    env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_N_HOME" XDG_CONFIG_HOME="$SC_N_XDG" \
      "$GL_PROF_BIN" --profile Main --profile-dir "$SC_N_PROF" "$@"
  fi
}
sc_config() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_N_HOME" XDG_CONFIG_HOME="$SC_N_XDG" \
    "$GL_CONFIG_BIN" "$@"
}
sc_launch() {
  out=$1
  err=$2
  argv=$3
  cfg=$4
  bridge=$5
  shift 5
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_N_HOME" XDG_CONFIG_HOME="$SC_N_XDG" \
    FAKE_HOST_ARGV="$argv" FAKE_HOST_CONFIG_COPY="$cfg" \
    FAKE_HOST_BRIDGE_FIXTURE="$bridge" \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
    "$GL_LAUNCHER" --profile Main --profile-dir "$SC_N_PROF" \
    --runtime "$SC_N_SESS" --work "$GL_WORK" --no-build \
    --width 420 --height 200 "$@" >"$out" 2>"$err"
}
sc_prof --global opt set core.throwOnWarn.enabled false >/dev/null
sc_prof --global opt set ruler.col 80 >/dev/null
sc_prof --global opt set minimap.text.type '"characters"' >/dev/null
sc_prof --global --string opt set auth.secret "$SC_N_GLOBAL_SECRET" >/dev/null
sc_prof opt set core.throwOnWarn.enabled true >/dev/null
sc_prof opt set core.fontSize 20 >/dev/null
sc_prof --string opt set auth.secret "$SC_N_PROFILE_SECRET" >/dev/null
SC_N_BRIDGE="$TMP/sc-native-bridge.json"
printf '{"schema":"trich-window-state/v1","width":420,"height":200,"maximized":false,"fullscreen":false}\n' \
  >"$SC_N_BRIDGE"
chmod 600 "$SC_N_BRIDGE"
sc_launch "$TMP/sc-run1.out" "$TMP/sc-run1.err" \
  "$TMP/sc-host1.txt" "$TMP/sc-config1.json" "$SC_N_BRIDGE" || {
  cat "$TMP/sc-run1.out" "$TMP/sc-run1.err" >&2 || true
  fail "option scope metadata launch failed"
}
SC_CFG1="$TMP/sc-config1.json" SC_SECRET="$SC_N_SECRET" node --input-type=module -e '
import Fs from "node:fs"
const raw = Fs.readFileSync(process.env.SC_CFG1, "utf8")
const d = JSON.parse(raw)
const fail = m => { console.error("assert: " + m); process.exit(1) }
const m = d.option_meta
if (!m) fail("option_meta missing")
if (m["core.throwOnWarn.enabled"].source !== "profile" ||
    m["core.throwOnWarn.enabled"].shadowed !== true ||
    m["core.throwOnWarn.enabled"].layers.global !== false ||
    m["core.throwOnWarn.enabled"].layers.profile !== true)
  fail("throwOnWarn meta " + JSON.stringify(m["core.throwOnWarn.enabled"]))
if (m["minimap.text.type"].source !== "global" ||
    m["minimap.text.type"].shadowed !== false ||
    m["minimap.text.type"].layers.global !== "characters" ||
    m["minimap.text.type"].layers.profile !== undefined)
  fail("minimap text meta " + JSON.stringify(m["minimap.text.type"]))
if (m["core.fontSize"].source !== "profile" || m["core.fontSize"].type !== "int" ||
    m["core.fontSize"].dynamic !== true || m["core.fontSize"].min !== 6 ||
    m["core.fontSize"].max !== 128)
  fail("fontSize meta")
if (m["auth.secret"].sensitive !== true || m["auth.secret"].layers.global !== true ||
    m["auth.secret"].layers.profile !== true)
  fail("secret meta")
if (d.options["ruler.col"] !== 80 || m["ruler.col"].source !== "global")
  fail("global ruler default/precedence")
if (d.options["minimap.enabled"] !== true || m["minimap.enabled"].source !== "default")
  fail("default bool")
if (d.options["core.throwOnWarn.enabled"] !== true) fail("profile bool")
' || fail "generated option_meta contract"
if grep -Fq -- "$SC_N_SECRET" "$TMP/sc-run1.out" "$TMP/sc-run1.err" \
    "$TMP/sc-host1.txt" "$SC_N_SESS/service.log" "$SC_N_SESS/service.argv" \
    "$SC_N_SESS/host.log"; then
  fail "option meta launch leaked secret into logs/argv"
fi
sc_prof list opt --json >"$TMP/sc-prof1.json"
SC_PEMPTY="$TMP/sc-prof1.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_PEMPTY, "utf8"))
if (Object.keys(d.values).sort().join(",") !== "auth.secret,core.fontSize,core.throwOnWarn.enabled")
  process.exit(1)
' || fail "global options copied into profile during metadata launch"

# Scope-aware sets in both inventories; isolation and value persistence.
SC_SET="$TMP/sc-set-bridge.json"
node - "$SC_SET" "$SC_N_SECRET" <<'NODE'
const fs = require('fs')
const [ file, secret ] = process.argv.slice(2)
fs.writeFileSync(file, JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 480, height: 240, maximized: false, fullscreen: false,
  option_changes: {
    'core.throwOnWarn.enabled': { scope: 'profile', value: false },
    'ruler.col': { scope: 'profile', value: 90 },
    'minimap.enabled': { scope: 'global', value: false },
    'minimap.text.type': { scope: 'global', value: 'blocks' },
    'custom.global': { scope: 'global', value: { x: 1 } },
    'auth.secret': { scope: 'profile', value: secret },
  },
}) + '\n')
NODE
chmod 600 "$SC_SET"
sc_launch "$TMP/sc-set.out" "$TMP/sc-set.err" "$TMP/sc-set-host.txt" \
  "$TMP/sc-set-cfg.json" "$SC_SET" || {
  cat "$TMP/sc-set.out" "$TMP/sc-set.err" >&2 || true
  fail "scope-aware bridge set launch failed"
}
sc_prof opt get core.throwOnWarn.enabled >"$TMP/sc-set-bool.out" \
  || fail "profile throwOnWarn set missing"
[ "$(cat "$TMP/sc-set-bool.out")" = "false" ] || fail "profile throwOnWarn value"
sc_prof opt get ruler.col >"$TMP/sc-set-ruler.out" || fail "profile ruler set missing"
[ "$(cat "$TMP/sc-set-ruler.out")" = "90" ] || fail "profile ruler value"
sc_prof opt get auth.secret >"$TMP/sc-set-secret.out" || fail "profile secret set missing"
[ "$(cat "$TMP/sc-set-secret.out")" = "\"$SC_N_SECRET\"" ] || fail "profile secret value"
sc_prof --global opt get minimap.enabled >"$TMP/sc-set-global-mm.out" \
  || fail "global minimap set missing"
[ "$(cat "$TMP/sc-set-global-mm.out")" = "false" ] || fail "global minimap value"
sc_prof --global opt get minimap.text.type >"$TMP/sc-set-global-mt.out" \
  || fail "global minimap text set missing"
[ "$(cat "$TMP/sc-set-global-mt.out")" = '"blocks"' ] || fail "global minimap text value"
sc_prof --global opt get custom.global >"$TMP/sc-set-global-cg.out" \
  || fail "global custom set missing"
[ "$(cat "$TMP/sc-set-global-cg.out")" = '{"x":1}' ] || fail "global custom value"
if sc_prof --global opt get core.throwOnWarn.enabled >/dev/null 2>&1 \
   && [ "$(sc_prof --global opt get core.throwOnWarn.enabled)" = "false" ]; then
  : # global seeded false; verify profile did not leak a new global key below
fi
sc_prof --global opt get auth.secret >"$TMP/sc-global-secret.out" \
  || fail "global secret lost"
[ "$(cat "$TMP/sc-global-secret.out")" = "\"$SC_N_GLOBAL_SECRET\"" ] \
  || fail "profile secret written into global store"
if sc_prof --global opt get ruler.col >"$TMP/sc-global-ruler.out" 2>/dev/null; then
  [ "$(cat "$TMP/sc-global-ruler.out")" = "80" ] || fail "profile ruler leaked into global store"
fi
sc_prof list opt --json >"$TMP/sc-prof-set.json"
SC_PROF_SET="$TMP/sc-prof-set.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_PROF_SET, "utf8"))
const keys = Object.keys(d.values).sort()
if (keys.includes("minimap.enabled") || keys.includes("minimap.text.type") ||
    keys.includes("custom.global")) process.exit(1)
if (d.values["core.throwOnWarn.enabled"] !== false || d.values["ruler.col"] !== 90 ||
    d.values["auth.secret"] === undefined) process.exit(2)
' || fail "global edits leaked into profile store"

# Scoped deletes/fallback, global profile isolation on theme, delete-absent.
SC_DEL="$TMP/sc-del-bridge.json"
node - "$SC_DEL" <<'NODE'
const fs = require('fs')
fs.writeFileSync(process.argv[2], JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 480, height: 240, maximized: false, fullscreen: false,
  option_changes: {
    'core.throwOnWarn.enabled': { scope: 'profile', delete: true },
    'ruler.col': { scope: 'profile', delete: true },
    'minimap.enabled': { scope: 'global', delete: true },
    'absent.global.key': { scope: 'global', delete: true },
  },
}) + '\n')
NODE
chmod 600 "$SC_DEL"
sc_launch "$TMP/sc-del.out" "$TMP/sc-del.err" "$TMP/sc-del-host.txt" \
  "$TMP/sc-del-cfg.json" "$SC_DEL" || {
  cat "$TMP/sc-del.out" "$TMP/sc-del.err" >&2 || true
  fail "scope-aware bridge delete launch failed"
}
if sc_prof opt get core.throwOnWarn.enabled >/dev/null 2>&1; then
  fail "profile delete of throwOnWarn did not remove key"
fi
if sc_prof opt get ruler.col >/dev/null 2>&1; then
  fail "profile delete of ruler did not remove key"
fi
if sc_prof --global opt get minimap.enabled >/dev/null 2>&1; then
  fail "global delete of minimap did not remove key"
fi
sc_config --no-write --json >"$TMP/sc-del-config.json" 2>"$TMP/sc-del-config.err" \
  || fail "config after scoped deletes failed"
SC_DELCFG="$TMP/sc-del-config.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_DELCFG, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.options["core.throwOnWarn.enabled"] !== false) fail("bool did not fall back to global false")
if (d.option_meta["core.throwOnWarn.enabled"].source !== "global") fail("bool source not global")
if (d.options["ruler.col"] !== 80) fail("ruler did not fall back to global 80")
if (d.option_meta["ruler.col"].source !== "global") fail("ruler source not global")
if (d.options["minimap.enabled"] !== true) fail("minimap did not fall back to default true")
if (d.option_meta["minimap.enabled"].source !== "default") fail("minimap source not default")
' || fail "scoped delete fallback contract"

# Global theme writes stay global; profile theme delete is not recreated by
# the top-level bridge theme field.
sc_prof opt set core.theme.mode '"dark"' >/dev/null
SC_THEME_SET="$TMP/sc-theme-set-bridge.json"
node - "$SC_THEME_SET" <<'NODE'
const fs = require('fs')
fs.writeFileSync(process.argv[2], JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 480, height: 240, maximized: false, fullscreen: false,
  theme: 'light',
  option_changes: { 'core.theme.mode': { scope: 'global', value: 'light' } },
}) + '\n')
NODE
chmod 600 "$SC_THEME_SET"
sc_launch "$TMP/sc-theme-set.out" "$TMP/sc-theme-set.err" \
  "$TMP/sc-theme-set-host.txt" "$TMP/sc-theme-set-cfg.json" "$SC_THEME_SET" || {
  cat "$TMP/sc-theme-set.out" "$TMP/sc-theme-set.err" >&2 || true
  fail "global theme scope bridge launch failed"
}
sc_prof opt get core.theme.mode >"$TMP/sc-theme-prof.out" \
  || fail "profile theme disappeared"
[ "$(cat "$TMP/sc-theme-prof.out")" = '"dark"' ] || fail "global theme wrote into profile"
sc_prof --global opt get core.theme.mode >"$TMP/sc-theme-global.out" \
  || fail "global theme not written"
[ "$(cat "$TMP/sc-theme-global.out")" = '"light"' ] || fail "global theme value"
SC_THEME_DEL="$TMP/sc-theme-del-bridge.json"
node - "$SC_THEME_DEL" <<'NODE'
const fs = require('fs')
fs.writeFileSync(process.argv[2], JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 480, height: 240, maximized: false, fullscreen: false,
  theme: 'dark',
  option_changes: { 'core.theme.mode': { scope: 'profile', delete: true } },
}) + '\n')
NODE
chmod 600 "$SC_THEME_DEL"
sc_launch "$TMP/sc-theme-del.out" "$TMP/sc-theme-del.err" \
  "$TMP/sc-theme-del-host.txt" "$TMP/sc-theme-del-cfg.json" "$SC_THEME_DEL" || {
  cat "$TMP/sc-theme-del.out" "$TMP/sc-theme-del.err" >&2 || true
  fail "profile theme delete bridge launch failed"
}
if sc_prof opt get core.theme.mode >/dev/null 2>&1; then
  fail "profile theme delete recreated by top-level bridge theme"
fi
sc_prof --global opt get core.theme.mode >"$TMP/sc-theme-global2.out" \
  || fail "global theme lost after profile delete"
[ "$(cat "$TMP/sc-theme-global2.out")" = '"light"' ] || fail "global theme changed on profile delete"

# Legacy options map remains profile-only sets.
SC_LEGACY="$TMP/sc-legacy-bridge.json"
printf '{"schema":"trich-window-state/v1","width":480,"height":240,"maximized":false,"fullscreen":false,"options":{"minimap.enabled":false}}\n' \
  >"$SC_LEGACY"
chmod 600 "$SC_LEGACY"
sc_launch "$TMP/sc-legacy.out" "$TMP/sc-legacy.err" "$TMP/sc-legacy-host.txt" \
  "$TMP/sc-legacy-cfg.json" "$SC_LEGACY" || {
  cat "$TMP/sc-legacy.out" "$TMP/sc-legacy.err" >&2 || true
  fail "legacy options bridge launch failed"
}
sc_prof opt get minimap.enabled >"$TMP/sc-legacy-prof.out" \
  || fail "legacy options profile set missing"
[ "$(cat "$TMP/sc-legacy-prof.out")" = "false" ] || fail "legacy profile value"
if sc_prof --global opt get minimap.enabled >/dev/null 2>&1; then
  fail "legacy options map wrote global store"
fi

# Both maps present => reject whole bridge and preserve saved state/env.
SC_BOTH="$TMP/sc-both-bridge.json"
node - "$SC_BOTH" <<'NODE'
const fs = require('fs')
fs.writeFileSync(process.argv[2], JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 510, height: 260, maximized: true, fullscreen: false,
  options: { 'ruler.col': 91 },
  option_changes: { 'ruler.col': { scope: 'global', value: 92 } },
}) + '\n')
NODE
chmod 600 "$SC_BOTH"
sc_launch "$TMP/sc-both.out" "$TMP/sc-both.err" "$TMP/sc-both-host.txt" \
  "$TMP/sc-both-cfg.json" "$SC_BOTH" || {
  cat "$TMP/sc-both.out" "$TMP/sc-both.err" >&2 || true
  fail "both-bridge-maps launch failed"
}
grep -q '^trich: warning: ignoring window state bridge: bridge options invalid' \
  "$TMP/sc-both.err" || {
  cat "$TMP/sc-both.err" >&2 || true
  fail "both-maps warning missing"
}
sc_prof --json window >"$TMP/sc-both-window.json"
SC_WIN="$TMP/sc-both-window.json" node --input-type=module -e '
import Fs from "node:fs"
const w = JSON.parse(Fs.readFileSync(process.env.SC_WIN, "utf8")).window
if (!w || w.width !== 480 || w.height !== 240 || w.maximized !== false) process.exit(1)
' || fail "both-maps invalid bridge clobbered window state"

# Invalid/oversized option_changes ignores whole map, writes nothing.
SC_BAD_BRIDGE="$TMP/sc-bad-change-bridge.json"
SC_BAD_SECRET='SC_BAD_CHANGE_SECRET_9f10'
node - "$SC_BAD_BRIDGE" "$SC_BAD_SECRET" <<'NODE'
const fs = require('fs')
const [ file, secret ] = process.argv.slice(2)
fs.writeFileSync(file, JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 520, height: 270, maximized: false, fullscreen: false,
  option_changes: {
    'ruler.col': { scope: 'profile', value: 93 },
    'minimap.text.type': { scope: 'galaxy', value: 'blocks' },
    'auth.secret': { scope: 'global', value: secret },
  },
}) + '\n')
NODE
chmod 600 "$SC_BAD_BRIDGE"
sc_launch "$TMP/sc-bad.out" "$TMP/sc-bad.err" "$TMP/sc-bad-host.txt" \
  "$TMP/sc-bad-cfg.json" "$SC_BAD_BRIDGE" || {
  cat "$TMP/sc-bad.out" "$TMP/sc-bad.err" >&2 || true
  fail "invalid scope bridge launch failed"
}
grep -q '^trich: warning: ignoring window state bridge: bridge options invalid' \
  "$TMP/sc-bad.err" || {
  cat "$TMP/sc-bad.err" >&2 || true
  fail "invalid scope map warning missing"
}
sc_prof opt get ruler.col >"$TMP/sc-bad-ruler.out" 2>/dev/null || true
if [ -f "$TMP/sc-bad-ruler.out" ] && [ "$(cat "$TMP/sc-bad-ruler.out")" = "93" ]; then
  fail "invalid scope map applied valid sibling key"
fi
sc_prof --global opt get auth.secret >"$TMP/sc-bad-global-secret.out" \
  || fail "global secret lost on invalid map"
[ "$(cat "$TMP/sc-bad-global-secret.out")" = "\"$SC_N_GLOBAL_SECRET\"" ] \
  || fail "invalid scope map wrote global secret"
if grep -Fq -- "$SC_BAD_SECRET" "$TMP/sc-bad.out" "$TMP/sc-bad.err" \
    "$TMP/sc-bad-host.txt" "$SC_N_SESS/host.log"; then
  fail "invalid scope map leaked value"
fi
SC_OVER_BRIDGE="$TMP/sc-over-bridge.json"
node - "$SC_OVER_BRIDGE" <<'NODE'
const fs = require('fs')
const changes = {}
for (let i = 0; i < 65; i++) changes['k.' + i] = { scope: 'profile', value: i }
fs.writeFileSync(process.argv[2], JSON.stringify({
  schema: 'trich-window-state/v1',
  width: 520, height: 270, maximized: false, fullscreen: false,
  option_changes: changes,
}) + '\n')
NODE
chmod 600 "$SC_OVER_BRIDGE"
sc_launch "$TMP/sc-over.out" "$TMP/sc-over.err" "$TMP/sc-over-host.txt" \
  "$TMP/sc-over-cfg.json" "$SC_OVER_BRIDGE" || {
  cat "$TMP/sc-over.out" "$TMP/sc-over.err" >&2 || true
  fail "oversized scope map launch failed"
}
grep -q '^trich: warning: ignoring window state bridge: bridge options too large' \
  "$TMP/sc-over.err" || {
  cat "$TMP/sc-over.err" >&2 || true
  fail "oversized scope map warning missing"
}

# Delete-only bridge on an absent global store does not create global.db.
SC_ABS_XDG="$TMP/sc-native-abs-xdg"
SC_ABS_PROF="$TMP/sc-native-abs-prof"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_N_HOME" XDG_CONFIG_HOME="$SC_ABS_XDG" \
  "$GL_PROF_BIN" --profile Main --profile-dir "$SC_ABS_PROF" \
  window set '{"width":400,"height":200,"maximized":false,"fullscreen":false}' >/dev/null
SC_ABS_BRIDGE="$TMP/sc-abs-delete-bridge.json"
printf '{"schema":"trich-window-state/v1","width":400,"height":200,"maximized":false,"fullscreen":false,"option_changes":{"absent.key":{"scope":"global","delete":true}}}\n' \
  >"$SC_ABS_BRIDGE"
chmod 600 "$SC_ABS_BRIDGE"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_N_HOME" XDG_CONFIG_HOME="$SC_ABS_XDG" \
  FAKE_HOST_ARGV="$TMP/sc-abs-host.txt" FAKE_HOST_CONFIG_COPY="$TMP/sc-abs-cfg.json" \
  FAKE_HOST_BRIDGE_FIXTURE="$SC_ABS_BRIDGE" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
  "$GL_LAUNCHER" --profile Main --profile-dir "$SC_ABS_PROF" \
  --runtime "$SC_N_SESS" --work "$GL_WORK" --no-build \
  --width 400 --height 200 >"$TMP/sc-abs.out" 2>"$TMP/sc-abs.err" || {
  cat "$TMP/sc-abs.out" "$TMP/sc-abs.err" >&2 || true
  fail "global delete-absent launch failed"
}
[ ! -e "$SC_ABS_XDG/trich/global.json" ] \
  || fail "global delete-absent bridge created global.json"

SC_TOKEN=$(cat "$SC_N_SESS/token")
for f in "$TMP"/sc-run*.out "$TMP"/sc-run*.err \
         "$TMP"/sc-set.out "$TMP"/sc-set.err \
         "$TMP"/sc-del.out "$TMP"/sc-del.err \
         "$TMP"/sc-del-config.err \
         "$TMP"/sc-theme-*.out "$TMP"/sc-theme-*.err \
         "$TMP"/sc-legacy.out "$TMP"/sc-legacy.err \
         "$TMP"/sc-both.out "$TMP"/sc-both.err "$TMP"/sc-both-host.txt \
         "$TMP"/sc-bad.out "$TMP"/sc-bad.err "$TMP"/sc-bad-host.txt \
         "$TMP"/sc-over.out "$TMP"/sc-over.err "$TMP"/sc-over-host.txt \
         "$TMP"/sc-abs.out "$TMP"/sc-abs.err "$TMP"/sc-abs-host.txt \
         "$TMP"/sc-host1.txt "$TMP"/sc-set-host.txt "$TMP"/sc-del-host.txt \
         "$SC_N_SESS/service.log" "$SC_N_SESS/service.argv" \
         "$SC_N_SESS/host.log"; do
  [ -e "$f" ] || continue
  if grep -Fq -- "$SC_N_SECRET" "$f"; then
    fail "scope bridge leaked option secret into $f"
  fi
  if grep -Fq -- "$SC_TOKEN" "$f"; then
    fail "scope bridge leaked token into $f"
  fi
done
pass "option schema metadata + scope-aware bridge set/delete/fallback/isolation/legacy/invalid/non-leak"

# 59. Global-layer bridge isolation: normal host exit must not copy effective
#     global core.theme.mode/core.fontSize into the profile opt table; explicit
#     profile theme/zoom changes still persist, and scope-aware option_changes
#     isolation (including non-theme global edits with a global theme active)
#     stays intact.
gb_prof() {
  xdg=$1
  home=$2
  prof=$3
  shift 3
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$home" XDG_CONFIG_HOME="$xdg" \
    "$GL_PROF_BIN" --profile Main --profile-dir "$prof" "$@"
}
gb_global() {
  xdg=$1
  home=$2
  shift 2
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$home" XDG_CONFIG_HOME="$xdg" \
    "$GL_PROF_BIN" --global "$@"
}
gb_config() {
  xdg=$1
  home=$2
  prof=$3
  shift 3
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$home" XDG_CONFIG_HOME="$xdg" \
    "$GL_CONFIG_BIN" --profile Main --profile-dir "$prof" "$@"
}
gb_launch() {
  xdg=$1
  home=$2
  prof=$3
  sess=$4
  out=$5
  err=$6
  argv=$7
  cfg=$8
  bridge=$9
  shift 9
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$home" XDG_CONFIG_HOME="$xdg" \
    FAKE_HOST_ARGV="$argv" FAKE_HOST_CONFIG_COPY="$cfg" \
    FAKE_HOST_BRIDGE_FIXTURE="$bridge" \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 \
    "$GL_LAUNCHER" --profile Main --profile-dir "$prof" \
    --runtime "$sess" --work "$GL_WORK" --no-build \
    --width 420 --height 200 "$@" >"$out" 2>"$err"
}
gb_write_bridge() {
  gb_bridge_file=$1
  node - "$@" <<'NODE'
const fs = require('fs')
const [ file, width, height, theme, sizePx, changes ] = process.argv.slice(2)
const body = {
  schema: 'trich-window-state/v1',
  width: Number(width),
  height: Number(height),
  maximized: false,
  fullscreen: false,
}
if (theme !== '-') body.theme = theme
if (sizePx !== '-') body.size_px = Number(sizePx)
if (changes !== '-') body.option_changes = JSON.parse(changes)
fs.writeFileSync(file, JSON.stringify(body) + '\n')
NODE
  chmod 600 "$gb_bridge_file"
}

# 59a. Global theme only + empty profile: normal bridge save leaves profile
# without a theme override; next generated option_meta stays source=global.
GB1_HOME="$TMP/gb1-home"
GB1_XDG="$TMP/gb1-xdg"
GB1_PROF="$TMP/gb1-prof"
GB1_SESS="$TMP/sess-gb1"
mkdir -p "$GB1_HOME"
SESSIONS+=("$GB1_SESS")
gb_global "$GB1_XDG" "$GB1_HOME" --string opt set core.theme.mode light >/dev/null
GB1_BRIDGE="$TMP/gb1-bridge.json"
gb_write_bridge "$GB1_BRIDGE" 455 225 light 16 -
gb_launch "$GB1_XDG" "$GB1_HOME" "$GB1_PROF" "$GB1_SESS" \
  "$TMP/gb1-run.out" "$TMP/gb1-run.err" "$TMP/gb1-host.txt" \
  "$TMP/gb1-cfg1.json" "$GB1_BRIDGE" || {
  cat "$TMP/gb1-run.out" "$TMP/gb1-run.err" >&2 || true
  fail "global theme bridge isolation launch failed"
}
gb_prof "$GB1_XDG" "$GB1_HOME" "$GB1_PROF" list opt --json >"$TMP/gb1-prof1.json"
GB1_PROF1="$TMP/gb1-prof1.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB1_PROF1, "utf8"))
if (Object.hasOwn(d.values, "core.theme.mode"))
  process.exit(1)
' || fail "global theme copied into profile on normal bridge save"
gb_prof "$GB1_XDG" "$GB1_HOME" "$GB1_PROF" --json window >"$TMP/gb1-window.json"
GB1_WIN="$TMP/gb1-window.json" node --input-type=module -e '
import Fs from "node:fs"
const w = JSON.parse(Fs.readFileSync(process.env.GB1_WIN, "utf8")).window
if (!w || w.width !== 455 || w.height !== 225) process.exit(1)
' || fail "global theme bridge launch lost window persistence"
gb_launch "$GB1_XDG" "$GB1_HOME" "$GB1_PROF" "$GB1_SESS" \
  "$TMP/gb1-run2.out" "$TMP/gb1-run2.err" "$TMP/gb1-host2.txt" \
  "$TMP/gb1-cfg2.json" "$GB1_BRIDGE" --restart || {
  cat "$TMP/gb1-run2.out" "$TMP/gb1-run2.err" >&2 || true
  fail "global theme next launch failed"
}
GB1_CFG="$TMP/gb1-cfg2.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB1_CFG, "utf8"))
const m = d.option_meta["core.theme.mode"]
if (d.options["core.theme.mode"] !== "light") process.exit(1)
if (!m || m.source !== "global") process.exit(2)
if (m.layers.profile !== undefined) process.exit(3)
' || fail "global theme source not preserved on next launch"
gb_prof "$GB1_XDG" "$GB1_HOME" "$GB1_PROF" list opt --json >"$TMP/gb1-prof2.json"
GB1_PROF2="$TMP/gb1-prof2.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB1_PROF2, "utf8"))
if (Object.hasOwn(d.values, "core.theme.mode")) process.exit(1)
' || fail "global theme later copied into profile"

# 59b. Global fontSize only + empty profile: matching size_px bridge save leaves
# profile core.fontSize absent and source=global on the next launch.
GB2_HOME="$TMP/gb2-home"
GB2_XDG="$TMP/gb2-xdg"
GB2_PROF="$TMP/gb2-prof"
GB2_SESS="$TMP/sess-gb2"
mkdir -p "$GB2_HOME"
SESSIONS+=("$GB2_SESS")
gb_global "$GB2_XDG" "$GB2_HOME" opt set core.fontSize 18 >/dev/null
GB2_BRIDGE="$TMP/gb2-bridge.json"
gb_write_bridge "$GB2_BRIDGE" 465 235 dark 18 -
gb_launch "$GB2_XDG" "$GB2_HOME" "$GB2_PROF" "$GB2_SESS" \
  "$TMP/gb2-run.out" "$TMP/gb2-run.err" "$TMP/gb2-host.txt" \
  "$TMP/gb2-cfg1.json" "$GB2_BRIDGE" || {
  cat "$TMP/gb2-run.out" "$TMP/gb2-run.err" >&2 || true
  fail "global fontSize bridge isolation launch failed"
}
gb_prof "$GB2_XDG" "$GB2_HOME" "$GB2_PROF" list opt --json >"$TMP/gb2-prof1.json"
GB2_PROF1="$TMP/gb2-prof1.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB2_PROF1, "utf8"))
if (Object.hasOwn(d.values, "core.fontSize")) process.exit(1)
' || fail "global fontSize copied into profile on normal bridge save"
gb_launch "$GB2_XDG" "$GB2_HOME" "$GB2_PROF" "$GB2_SESS" \
  "$TMP/gb2-run2.out" "$TMP/gb2-run2.err" "$TMP/gb2-host2.txt" \
  "$TMP/gb2-cfg2.json" "$GB2_BRIDGE" --restart || {
  cat "$TMP/gb2-run2.out" "$TMP/gb2-run2.err" >&2 || true
  fail "global fontSize next launch failed"
}
GB2_CFG="$TMP/gb2-cfg2.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB2_CFG, "utf8"))
const m = d.option_meta["core.fontSize"]
if (d.options["core.fontSize"] !== 18) process.exit(1)
if (!m || m.source !== "global") process.exit(2)
if (m.layers.profile !== undefined) process.exit(3)
' || fail "global fontSize source not preserved on next launch"

# 59c. Explicit host zoom/theme changes still persist to profile even when the
# global layer is active; unchanged inherited values still do not shadow it.
GB3_HOME="$TMP/gb3-home"
GB3_XDG="$TMP/gb3-xdg"
GB3_PROF="$TMP/gb3-prof"
GB3_SESS="$TMP/sess-gb3"
mkdir -p "$GB3_HOME"
SESSIONS+=("$GB3_SESS")
gb_global "$GB3_XDG" "$GB3_HOME" --string opt set core.theme.mode light >/dev/null
gb_global "$GB3_XDG" "$GB3_HOME" opt set core.fontSize 18 >/dev/null
GB3_SAME="$TMP/gb3-same-bridge.json"
gb_write_bridge "$GB3_SAME" 470 240 light 18 -
gb_launch "$GB3_XDG" "$GB3_HOME" "$GB3_PROF" "$GB3_SESS" \
  "$TMP/gb3-run1.out" "$TMP/gb3-run1.err" "$TMP/gb3-host1.txt" \
  "$TMP/gb3-cfg1.json" "$GB3_SAME" || {
  cat "$TMP/gb3-run1.out" "$TMP/gb3-run1.err" >&2 || true
  fail "global inherited theme/zoom launch failed"
}
gb_prof "$GB3_XDG" "$GB3_HOME" "$GB3_PROF" list opt --json >"$TMP/gb3-prof1.json"
GB3_PROF1="$TMP/gb3-prof1.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB3_PROF1, "utf8"))
if (Object.hasOwn(d.values, "core.theme.mode") ||
    Object.hasOwn(d.values, "core.fontSize")) process.exit(1)
' || fail "global inherited theme/zoom shadowed profile"
GB3_CHANGED="$TMP/gb3-changed-bridge.json"
gb_write_bridge "$GB3_CHANGED" 475 245 dark 19 -
gb_launch "$GB3_XDG" "$GB3_HOME" "$GB3_PROF" "$GB3_SESS" \
  "$TMP/gb3-run2.out" "$TMP/gb3-run2.err" "$TMP/gb3-host2.txt" \
  "$TMP/gb3-cfg2.json" "$GB3_CHANGED" --restart || {
  cat "$TMP/gb3-run2.out" "$TMP/gb3-run2.err" >&2 || true
  fail "explicit profile theme/zoom bridge launch failed"
}
gl_assert_eq "explicit profile theme persisted" \
  "$(gb_prof "$GB3_XDG" "$GB3_HOME" "$GB3_PROF" opt get core.theme.mode)" '"dark"'
gl_assert_eq "explicit profile zoom persisted" \
  "$(gb_prof "$GB3_XDG" "$GB3_HOME" "$GB3_PROF" opt get core.fontSize)" "19"
gl_assert_eq "global theme unchanged" \
  "$(gb_global "$GB3_XDG" "$GB3_HOME" opt get core.theme.mode)" '"light"'
gl_assert_eq "global zoom unchanged" \
  "$(gb_global "$GB3_XDG" "$GB3_HOME" opt get core.fontSize)" "18"

# 59d. Scope-aware global/profile theme set/delete isolation plus a non-theme
# global edit exiting with the global theme active leaves no profile override.
GB4_HOME="$TMP/gb4-home"
GB4_XDG="$TMP/gb4-xdg"
GB4_PROF="$TMP/gb4-prof"
GB4_SESS="$TMP/sess-gb4"
mkdir -p "$GB4_HOME"
SESSIONS+=("$GB4_SESS")
gb_global "$GB4_XDG" "$GB4_HOME" --string opt set core.theme.mode light >/dev/null
gb_global "$GB4_XDG" "$GB4_HOME" opt set ruler.col 80 >/dev/null
GB4_SET_GLOBAL="$TMP/gb4-set-global-bridge.json"
gb_write_bridge "$GB4_SET_GLOBAL" 480 250 dark - \
  '{"core.theme.mode":{"scope":"global","value":"dark"}}'
gb_launch "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" "$GB4_SESS" \
  "$TMP/gb4-run1.out" "$TMP/gb4-run1.err" "$TMP/gb4-host1.txt" \
  "$TMP/gb4-cfg1.json" "$GB4_SET_GLOBAL" || {
  cat "$TMP/gb4-run1.out" "$TMP/gb4-run1.err" >&2 || true
  fail "global theme option_changes launch failed"
}
if gb_prof "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" opt get core.theme.mode >/dev/null 2>&1; then
  fail "global theme option_changes leaked into profile"
fi
gl_assert_eq "global theme option_changes applied" \
  "$(gb_global "$GB4_XDG" "$GB4_HOME" opt get core.theme.mode)" '"dark"'
GB4_SET_PROFILE="$TMP/gb4-set-profile-bridge.json"
gb_write_bridge "$GB4_SET_PROFILE" 480 250 light - \
  '{"core.theme.mode":{"scope":"profile","value":"light"}}'
gb_launch "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" "$GB4_SESS" \
  "$TMP/gb4-run2.out" "$TMP/gb4-run2.err" "$TMP/gb4-host2.txt" \
  "$TMP/gb4-cfg2.json" "$GB4_SET_PROFILE" --restart || {
  cat "$TMP/gb4-run2.out" "$TMP/gb4-run2.err" >&2 || true
  fail "profile theme option_changes launch failed"
}
gl_assert_eq "profile theme option_changes applied" \
  "$(gb_prof "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" opt get core.theme.mode)" '"light"'
gl_assert_eq "global theme unchanged by profile set" \
  "$(gb_global "$GB4_XDG" "$GB4_HOME" opt get core.theme.mode)" '"dark"'
GB4_DEL_PROFILE="$TMP/gb4-del-profile-bridge.json"
gb_write_bridge "$GB4_DEL_PROFILE" 480 250 dark - \
  '{"core.theme.mode":{"scope":"profile","delete":true}}'
gb_launch "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" "$GB4_SESS" \
  "$TMP/gb4-run3.out" "$TMP/gb4-run3.err" "$TMP/gb4-host3.txt" \
  "$TMP/gb4-cfg3.json" "$GB4_DEL_PROFILE" --restart || {
  cat "$TMP/gb4-run3.out" "$TMP/gb4-run3.err" >&2 || true
  fail "profile theme delete launch failed"
}
if gb_prof "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" opt get core.theme.mode >/dev/null 2>&1; then
  fail "profile theme delete recreated by top-level bridge theme"
fi
gl_assert_eq "global theme remains after profile delete" \
  "$(gb_global "$GB4_XDG" "$GB4_HOME" opt get core.theme.mode)" '"dark"'
GB4_NONTHEME_GLOBAL="$TMP/gb4-nontheme-global-bridge.json"
gb_write_bridge "$GB4_NONTHEME_GLOBAL" 485 255 dark - \
  '{"ruler.col":{"scope":"global","value":91}}'
gb_launch "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" "$GB4_SESS" \
  "$TMP/gb4-run4.out" "$TMP/gb4-run4.err" "$TMP/gb4-host4.txt" \
  "$TMP/gb4-cfg4.json" "$GB4_NONTHEME_GLOBAL" --restart || {
  cat "$TMP/gb4-run4.out" "$TMP/gb4-run4.err" >&2 || true
  fail "non-theme global edit with global theme launch failed"
}
gb_prof "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" list opt --json >"$TMP/gb4-prof4.json"
GB4_PROF4="$TMP/gb4-prof4.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB4_PROF4, "utf8"))
if (Object.keys(d.values).length !== 0) process.exit(1)
' || fail "global theme copied into profile on non-theme global edit"
gl_assert_eq "non-theme global edit applied" \
  "$(gb_global "$GB4_XDG" "$GB4_HOME" opt get ruler.col)" "91"
gl_assert_eq "global theme stays active after non-theme global edit" \
  "$(gb_global "$GB4_XDG" "$GB4_HOME" opt get core.theme.mode)" '"dark"'
gb_config "$GB4_XDG" "$GB4_HOME" "$GB4_PROF" --no-write --json >"$TMP/gb4-cfg5.json"
GB4_CFG5="$TMP/gb4-cfg5.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GB4_CFG5, "utf8"))
if (d.options["core.theme.mode"] !== "dark") process.exit(1)
if (d.option_meta["core.theme.mode"].source !== "global") process.exit(2)
if (d.option_meta["core.theme.mode"].layers.profile !== undefined) process.exit(3)
' || fail "global theme source changed after non-theme global edit"

GB4_TOKEN=$(cat "$GB4_SESS/token") 2>/dev/null || GB4_TOKEN=""
for f in "$TMP"/gb1-run*.out "$TMP"/gb1-run*.err "$TMP"/gb1-host*.txt \
         "$TMP"/gb2-run*.out "$TMP"/gb2-run*.err "$TMP"/gb2-host*.txt \
         "$TMP"/gb3-run*.out "$TMP"/gb3-run*.err "$TMP"/gb3-host*.txt \
         "$TMP"/gb4-run*.out "$TMP"/gb4-run*.err "$TMP"/gb4-host*.txt; do
  [ -e "$f" ] || continue
  if [ -n "$GB4_TOKEN" ] && grep -Fq -- "$GB4_TOKEN" "$f"; then
    fail "global bridge isolation leaked token into $f"
  fi
done
pass "global layer bridge isolation: inherited theme/zoom not copied, explicit edits persist"

# 60. Native-next todo 048: default container supervisor discovery/wiring,
# status/doctor readiness, explicit flag/env precedence, reuse mismatch/restart,
# static fixture precedence, and non-leak. Uses a sandbox copy so the worktree
# helper/binary mtimes are never mutated.
SUP_SB="$TMP/sandbox-supervisor-default"
SUP_LAUNCHER="$SUP_SB/bin/trich"
SUP_DEFAULT_HELPER="$SUP_SB/bin/trich-opencode"
SUP_EXPLICIT_HELPER="$TMP/supervisor-explicit-helper"
SUP_ENV_HELPER="$TMP/supervisor-env-helper"
mkdir -p "$SUP_SB/bin"
copy_launcher "$SUP_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$SUP_SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$SUP_SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$SUP_SB/bin/trich-option-schema.mjs"
cp "$HERE/trich-profile-config.mjs" "$SUP_SB/bin/trich-profile-config.mjs"
cp "$HERE/trich-init.mjs" "$SUP_SB/bin/trich-init.mjs"
chmod +x "$SUP_LAUNCHER"
install_sandbox_service "$SUP_SB"
ln -s "$REPO_ROOT/host-wayland" "$SUP_SB/host-wayland"
cat >"$SUP_DEFAULT_HELPER" <<'EOF'
#!/bin/sh
printf '%s\n' '{"schema":"trich-opencode-buffer/v1","action":"status","ok":true,"helper":"default"}'
EOF
chmod +x "$SUP_DEFAULT_HELPER"
cat >"$SUP_EXPLICIT_HELPER" <<'EOF'
#!/bin/sh
printf '%s\n' '{"schema":"trich-opencode-buffer/v1","action":"status","ok":true,"helper":"explicit"}'
EOF
chmod +x "$SUP_EXPLICIT_HELPER"
cat >"$SUP_ENV_HELPER" <<'EOF'
#!/bin/sh
printf '%s\n' '{"schema":"trich-opencode-buffer/v1","action":"status","ok":true,"helper":"env"}'
EOF
chmod +x "$SUP_ENV_HELPER"

SUP_WORK="$TMP/work-supervisor"
SUP_HOME="$TMP/home-supervisor"
SUP_XDG="$TMP/xdg-supervisor"
SUP_PROF="$TMP/profile-supervisor"
mkdir -p "$SUP_WORK" "$SUP_HOME" "$SUP_XDG" "$SUP_PROF"
chmod 700 "$SUP_PROF"
printf 'supervisor work\n' >"$SUP_WORK/a.txt"

# 60a. Plain launch with no supervisor flag/env forwards the resolved default
# helper; status human/JSON and doctor report source=default + safe path.
SESS_SUP_DEF="$TMP/sess-supervisor-default"
SESSIONS+=("$SESS_SUP_DEF")
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SUP_LAUNCHER" --runtime "$SESS_SUP_DEF" --work "$SUP_WORK" \
  --no-build --exit-after-ready --width 420 --height 220 \
  >"$TMP/sup-default-launch.out" 2>"$TMP/sup-default-launch.err" || {
  cat "$TMP/sup-default-launch.out" "$TMP/sup-default-launch.err" >&2 || true
  fail "default supervisor launch failed"
}
grep -q '^stage ready ' "$TMP/sup-default-launch.err" \
  || fail "default supervisor launch missing host ready stage"
grep -Fq -- "$SUP_DEFAULT_HELPER" "$SESS_SUP_DEF/service.argv" \
  || { cat "$SESS_SUP_DEF/service.argv" >&2 || true; fail "default supervisor not forwarded in service.argv"; }
SUP_DEF_PID=$(cat "$SESS_SUP_DEF/service.pid")
SUP_DEF_TOKEN=$(cat "$SESS_SUP_DEF/token")

env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 10 "$SUP_LAUNCHER" status --runtime "$SESS_SUP_DEF" \
  >"$TMP/sup-default-status.out" 2>"$TMP/sup-default-status.err" \
  || { cat "$TMP/sup-default-status.out" "$TMP/sup-default-status.err" >&2 || true; fail "default supervisor status failed"; }
grep -Fq -- "supervisor: present (source=default, $SUP_DEFAULT_HELPER)" \
  "$TMP/sup-default-status.out" || {
  cat "$TMP/sup-default-status.out" >&2 || true
  fail "status missing default supervisor readiness line"
}
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 10 "$SUP_LAUNCHER" status --runtime "$SESS_SUP_DEF" --json \
  >"$TMP/sup-default-status.json" 2>"$TMP/sup-default-status-json.err" \
  || fail "default supervisor status --json failed"
SUP_DEFAULT_HELPER="$SUP_DEFAULT_HELPER" node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const s = j.supervisor
if (!s || s.source !== "default" || s.status !== "ok" || s.present !== true ||
    s.path !== process.env.SUP_DEFAULT_HELPER || "reason" in s)
  process.exit(1)
' "$TMP/sup-default-status.json" || fail "status --json default supervisor summary mismatch"

SUP_DOC_RT="$TMP/sup-doctor-runtime"
rm -rf "$SUP_DOC_RT"
set +e
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR HOME="$SUP_HOME" XDG_CONFIG_HOME="$SUP_XDG" \
  GO=/nonexistent/go timeout 20 "$SUP_LAUNCHER" doctor --runtime "$SUP_DOC_RT" \
  --profile Main --profile-dir "$SUP_PROF" \
  >"$TMP/sup-doctor.out" 2>"$TMP/sup-doctor.err"
rc=$?
set -e
grep -Fq -- "[ok] container supervisor: present (source=default, $SUP_DEFAULT_HELPER)" \
  "$TMP/sup-doctor.out" || {
  cat "$TMP/sup-doctor.out" "$TMP/sup-doctor.err" >&2 || true
  fail "doctor missing default supervisor present line (rc=$rc)"
}
[ ! -e "$SUP_DOC_RT" ] || fail "doctor default supervisor check created runtime dir"

# 60b. Reuse with explicit supervisor mismatching live default service is refused
# (no silent wrong supervisor identity, no restart, same pid).
set +e
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 10 "$SUP_LAUNCHER" --runtime "$SESS_SUP_DEF" --work "$SUP_WORK" \
  --no-build --exit-after-ready --opencode-supervisor "$SUP_EXPLICIT_HELPER" \
  >"$TMP/sup-mismatch.out" 2>"$TMP/sup-mismatch.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "explicit supervisor mismatch unexpectedly reused live service"
grep -q -- '--opencode-supervisor' "$TMP/sup-mismatch.err" \
  || { cat "$TMP/sup-mismatch.err" >&2 || true; fail "explicit supervisor mismatch error missing flag"; }
[ "$(cat "$SESS_SUP_DEF/service.pid")" = "$SUP_DEF_PID" ] \
  || fail "supervisor mismatch changed service pid"
kill -0 "$SUP_DEF_PID" 2>/dev/null || fail "supervisor mismatch killed live service"
grep -Fq -- "$SUP_DEFAULT_HELPER" "$SESS_SUP_DEF/service.argv" \
  || fail "supervisor mismatch changed live service argv"

# 60c. Restart with explicit --opencode-supervisor overrides default and new
# service argv records only the explicit helper; status source=flag.
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SUP_LAUNCHER" --restart --runtime "$SESS_SUP_DEF" --work "$SUP_WORK" \
  --no-build --exit-after-ready --width 420 --height 220 \
  --opencode-supervisor "$SUP_EXPLICIT_HELPER" \
  >"$TMP/sup-explicit-restart.out" 2>"$TMP/sup-explicit-restart.err" || {
  cat "$TMP/sup-explicit-restart.out" "$TMP/sup-explicit-restart.err" >&2 || true
  fail "explicit supervisor restart failed"
}
SUP_EXP_PID=$(cat "$SESS_SUP_DEF/service.pid")
[ "$SUP_EXP_PID" != "$SUP_DEF_PID" ] || fail "explicit supervisor restart kept old pid"
wait_process_dead "$SUP_DEF_PID" || fail "explicit supervisor restart old pid alive"
grep -Fq -- "$SUP_EXPLICIT_HELPER" "$SESS_SUP_DEF/service.argv" \
  || { cat "$SESS_SUP_DEF/service.argv" >&2 || true; fail "explicit supervisor not forwarded in service.argv"; }
if grep -Fq -- "$SUP_DEFAULT_HELPER" "$SESS_SUP_DEF/service.argv"; then
  fail "explicit supervisor restart still recorded default helper"
fi
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 10 "$SUP_LAUNCHER" status --runtime "$SESS_SUP_DEF" \
  --opencode-supervisor "$SUP_EXPLICIT_HELPER" \
  >"$TMP/sup-explicit-status.out" 2>"$TMP/sup-explicit-status.err" || {
  cat "$TMP/sup-explicit-status.out" "$TMP/sup-explicit-status.err" >&2 || true
  fail "explicit supervisor status failed"
}
grep -Fq -- "supervisor: present (source=flag, $SUP_EXPLICIT_HELPER)" \
  "$TMP/sup-explicit-status.out" || {
  cat "$TMP/sup-explicit-status.out" >&2 || true
  fail "status missing explicit supervisor readiness line"
}

# 60d. TRICH_OPENCODE_SUPERVISOR wins over default without adding an explicit
# flag (service inherits env); status reflects source=env when env is set and
# source=default when env is absent. A later plain restart returns to default.
env -u TRICH_NATIVE_PROFILE_DIR TRICH_OPENCODE_SUPERVISOR="$SUP_ENV_HELPER" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SUP_LAUNCHER" --restart --runtime "$SESS_SUP_DEF" --work "$SUP_WORK" \
  --no-build --exit-after-ready --width 420 --height 220 \
  >"$TMP/sup-env-restart.out" 2>"$TMP/sup-env-restart.err" || {
  cat "$TMP/sup-env-restart.out" "$TMP/sup-env-restart.err" >&2 || true
  fail "env supervisor restart failed"
}
SUP_ENV_PID=$(cat "$SESS_SUP_DEF/service.pid")
[ "$SUP_ENV_PID" != "$SUP_EXP_PID" ] || fail "env supervisor restart kept old pid"
wait_process_dead "$SUP_EXP_PID" || fail "env supervisor restart old pid alive"
if grep -Fq -- "--opencode-supervisor" "$SESS_SUP_DEF/service.argv"; then
  cat "$SESS_SUP_DEF/service.argv" >&2 || true
  fail "env supervisor restart added explicit --opencode-supervisor flag"
fi
env -u TRICH_NATIVE_PROFILE_DIR TRICH_OPENCODE_SUPERVISOR="$SUP_ENV_HELPER" \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 10 "$SUP_LAUNCHER" status --runtime "$SESS_SUP_DEF" \
  >"$TMP/sup-env-status.out" 2>"$TMP/sup-env-status.err" || {
  cat "$TMP/sup-env-status.out" "$TMP/sup-env-status.err" >&2 || true
  fail "env supervisor status failed"
}
grep -Fq -- "supervisor: present (source=env, $SUP_ENV_HELPER)" \
  "$TMP/sup-env-status.out" || {
  cat "$TMP/sup-env-status.out" >&2 || true
  fail "status missing env supervisor readiness line"
}
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SUP_LAUNCHER" --restart --runtime "$SESS_SUP_DEF" --work "$SUP_WORK" \
  --no-build --exit-after-ready --width 420 --height 220 \
  >"$TMP/sup-return-restart.out" 2>"$TMP/sup-return-restart.err" || {
  cat "$TMP/sup-return-restart.out" "$TMP/sup-return-restart.err" >&2 || true
  fail "default supervisor return restart failed"
}
SUP_RET_PID=$(cat "$SESS_SUP_DEF/service.pid")
[ "$SUP_RET_PID" != "$SUP_ENV_PID" ] || fail "default supervisor return kept old pid"
wait_process_dead "$SUP_ENV_PID" || fail "default supervisor return old pid alive"
grep -Fq -- "$SUP_DEFAULT_HELPER" "$SESS_SUP_DEF/service.argv" \
  || { cat "$SESS_SUP_DEF/service.argv" >&2 || true; fail "default helper not restored on plain restart"; }

# 60e. Explicit static fixture precedence remains intact alongside default
# supervisor wiring (fixture argv preserved; service/status do not leak token).
SESS_SUP_STATIC="$TMP/sess-supervisor-static"
SESSIONS+=("$SESS_SUP_STATIC")
env -u TRICH_OPENCODE_SUPERVISOR -u TRICH_NATIVE_PROFILE_DIR \
  XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test GO=/nonexistent/go \
  timeout 30 "$SUP_LAUNCHER" --runtime "$SESS_SUP_STATIC" --work "$SUP_WORK" \
  --opencode-fixture "$FIXTURE" --context-id ctx-sup-static \
  --no-build --exit-after-ready --width 420 --height 220 \
  >"$TMP/sup-static-launch.out" 2>"$TMP/sup-static-launch.err" || {
  cat "$TMP/sup-static-launch.out" "$TMP/sup-static-launch.err" >&2 || true
  fail "static fixture launch with default supervisor failed"
}
node -e '
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const i = a.indexOf("--opencode-fixture")
if (i < 0 || a[i + 1] !== process.argv[2]) process.exit(1)
' "$SESS_SUP_STATIC/service.argv" "$FIXTURE" || {
  cat "$SESS_SUP_STATIC/service.argv" >&2 || true
  fail "static fixture argv not preserved"
}
grep -Fq -- "$SUP_DEFAULT_HELPER" "$SESS_SUP_STATIC/service.argv" \
  || fail "default supervisor not forwarded alongside static fixture"
grep -q '^stage ready ' "$TMP/sup-static-launch.err" \
  || fail "static fixture launch missing host ready stage"
SUP_STATIC_TOKEN=$(cat "$SESS_SUP_STATIC/token")

# Token non-leak across launch/status/doctor/service outputs for this section.
for tok in "$SUP_DEF_TOKEN" "$SUP_STATIC_TOKEN"; do
  [ -n "$tok" ] || continue
  for f in "$TMP"/sup-*.out "$TMP"/sup-*.err "$TMP"/sup-*.json \
           "$SESS_SUP_DEF/service.log" "$SESS_SUP_DEF/service.argv" \
           "$SESS_SUP_STATIC/service.log" "$SESS_SUP_STATIC/service.argv"; do
    [ -f "$f" ] || continue
    if grep -Fq -- "$tok" "$f" 2>/dev/null; then
      fail "default supervisor checks leaked capability token into $f"
    fi
  done
done
pass "default supervisor launch/status/doctor, explicit/env precedence, reuse/restart, static fixture, non-leak"

# 61. --open top convenience: validated launcher-only flag, opens the built-in
#     top tab in the service before the host attaches, preserves startup timing
#     stages and reuse, and never leaks runtime tokens.
for bad_open in missing invalid command; do
  SESS_BAD_OPEN="$TMP/sess-open-bad-$bad_open"
  case "$bad_open" in
    missing)
      set +e
      XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
        --runtime "$SESS_BAD_OPEN" --open >"$TMP/open-bad-$bad_open.out" 2>"$TMP/open-bad-$bad_open.err"
      rc=$?
      set -e
      [ "$rc" -eq 2 ] || fail "--open missing value exit $rc != 2"
      grep -q 'missing value for --open' "$TMP/open-bad-$bad_open.err" \
        || fail "--open missing value error missing"
      ;;
    invalid)
      set +e
      XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
        --runtime "$SESS_BAD_OPEN" --open split >"$TMP/open-bad-$bad_open.out" 2>"$TMP/open-bad-$bad_open.err"
      rc=$?
      set -e
      [ "$rc" -eq 2 ] || fail "--open split exit $rc != 2"
      grep -q 'invalid value for --open: split (want top)' "$TMP/open-bad-$bad_open.err" \
        || fail "--open split error missing"
      ;;
    command)
      set +e
      XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$LAUNCHER" \
        --runtime "$SESS_BAD_OPEN" --open top status >"$TMP/open-bad-$bad_open.out" 2>"$TMP/open-bad-$bad_open.err"
      rc=$?
      set -e
      [ "$rc" -eq 2 ] || fail "--open top status exit $rc != 2"
      grep -q -- '--open is only valid with launch or restart' "$TMP/open-bad-$bad_open.err" \
        || fail "--open command validation error missing"
      ;;
  esac
  [ ! -e "$SESS_BAD_OPEN" ] || fail "--open validation ($bad_open) created runtime dir"
done
SESS_MON="$TMP/sess-monitor-open"
SESSIONS+=("$SESS_MON")
OPEN_WORK="$TMP/work-open-top"
mkdir -p "$OPEN_WORK"
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test TRICH_NATIVE_TIMING=1 timeout 30 "$LAUNCHER" \
  --runtime "$SESS_MON" --work "$OPEN_WORK" --profile Monitor --verbose-log \
  --proc-root "$REPO_ROOT/logic-go/fixtures/procfs/basic" --proc-tick-ms 100 \
  --open top --no-build --exit-after-ready --width 640 --height 240 \
  >"$TMP/open1.out" 2>"$TMP/open1.err" || {
  cat "$TMP/open1.out" "$TMP/open1.err" >&2 || true
  fail "--open top launch failed"
}
grep -q '^stage ready ' "$TMP/open1.err" || fail "--open top host ready stage missing"
grep -q '^info service_layout .*active_kind=processes .*active_title="top"' "$TMP/open1.out" \
  || { grep 'service_layout\|service_processes' "$TMP/open1.out" >&2 || true; fail "--open top did not activate processes tab on first frame"; }
grep -q '^info service_processes view=.*available=1' "$TMP/open1.out" \
  || fail "--open top processes surface not authorized"
for stage in cli_ready wayland_check build_host profile_state mounts_config \
             service_probe service_preflight runtime_prepare profile_config \
             service_ready profile_config_write host_spawn host_exit; do
  grep -q "^trich: timing stage=$stage " "$TMP/open1.err" \
    || { cat "$TMP/open1.err" >&2 || true; fail "--open top missing timing stage $stage"; }
done
OPEN_PID=$(cat "$SESS_MON/service.pid")
OPEN_TOKEN=$(cat "$SESS_MON/token")
OPEN_HOSTTOKEN=$(cat "$SESS_MON/host-token")
if grep -Fq -- '"--open"' "$SESS_MON/service.argv"; then
  fail "--open leaked into service argv"
fi
for f in "$TMP/open1.out" "$TMP/open1.err" "$SESS_MON/service.log" "$SESS_MON/host.log" "$SESS_MON/service.argv"; do
  if grep -Fq -- "$OPEN_TOKEN" "$f" 2>/dev/null; then
    fail "service token leaked into $f (--open top)"
  fi
  if grep -Fq -- "$OPEN_HOSTTOKEN" "$f" 2>/dev/null; then
    fail "host token leaked into $f (--open top)"
  fi
done
# Reuse the live service with --open top: same pid, no duplicate views/tabs.
XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$LAUNCHER" \
  --runtime "$SESS_MON" --work "$OPEN_WORK" --profile Monitor --no-build --verbose-log \
  --proc-root "$REPO_ROOT/logic-go/fixtures/procfs/basic" --proc-tick-ms 100 \
  --open top --exit-after-ready --width 640 --height 240 \
  >"$TMP/open2.out" 2>"$TMP/open2.err" || {
  cat "$TMP/open2.out" "$TMP/open2.err" >&2 || true
  fail "--open top reuse launch failed"
}
grep -q "^trich: reusing service pid=$OPEN_PID " "$TMP/open2.err" \
  || fail "--open top reuse did not reuse live service"
[ "$(cat "$SESS_MON/service.pid")" = "$OPEN_PID" ] || fail "--open top reuse replaced service pid"
grep -q '^stage ready ' "$TMP/open2.err" || fail "--open top reuse host ready stage missing"
OPEN1="$TMP/open1.out" OPEN2="$TMP/open2.out" node - <<'NODE'
const Fs = require('fs')
function fail(m) { console.error('check: ' + m); process.exit(1) }
function layout(path) {
  const lines = Fs.readFileSync(path, 'utf8').split('\n')
  return lines.filter(l => l.startsWith('info service_layout ')).pop() || ''
}
const a = layout(process.env.OPEN1)
const b = layout(process.env.OPEN2)
const ma = a.match(/ views=(\d+) .*active_kind=(\S+) active_title="([^"]*)"/)
const mb = b.match(/ views=(\d+) .*active_kind=(\S+) active_title="([^"]*)"/)
if (!ma || !mb) fail('--open top layout log missing')
if (ma[1] !== mb[1]) fail('--open top reuse changed view count: ' + ma[1] + ' -> ' + mb[1])
if (mb[2] !== 'processes' || mb[3] !== 'top') fail('--open top reuse not on top: ' + b)
NODE
for f in "$TMP/open2.out" "$TMP/open2.err" "$SESS_MON/service.log" "$SESS_MON/host.log"; do
  if grep -Fq -- "$OPEN_TOKEN" "$f" 2>/dev/null; then
    fail "service token leaked into $f (--open top reuse)"
  fi
  if grep -Fq -- "$OPEN_HOSTTOKEN" "$f" 2>/dev/null; then
    fail "host token leaked into $f (--open top reuse)"
  fi
done
pass "--open top validated launcher flag, first-frame top tab, timing stages, live reuse, token non-leak"

echo "check: ALL PASS"
