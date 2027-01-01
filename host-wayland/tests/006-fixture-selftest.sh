#!/bin/sh
# Persistent fixture/reset/cleanup/parity self-check (todo 089).  Runs under
# the runner's shared headless Weston, resets fresh work/runtime/token/steps
# fixtures across scenarios, proves no cross-scenario leakage, failure
# recovery, private-Weston fallback, canonical PPM/scenario parity, and that
# no fixture service/Weston processes or temp dirs survive.
set -eu

. "$(dirname "$0")/lib.sh"
. "$(dirname "$0")/fixture.sh"

FIX_ROOT="$TMP/fixture"
FIX_CTX="ctx-host-fixture-selftest"

# Scenario A: fresh fixture, save edited bytes and capture canonical PPM.
fixture_reset "$FIX_ROOT" scenario-a
printf 'alpha\n' >"$FIX_WORK/a.txt"
fixture_start_service "$FIX_CTX"
TOKEN_A=$(cat "$FIX_TOKEN")
cat >"$FIX_ROOT/a.txt" <<'SCRIPT'
open-file a.txt 1 1
text host-A
key C-x C-s
SCRIPT
fixture_run_host a "$FIX_ROOT/a.txt"
[ "$(cat "$FIX_WORK/a.txt")" = "host-Aalpha" ] || {
  echo "test: fixture scenario A save mismatch: $(cat "$FIX_WORK/a.txt")" >&2
  exit 1
}
cp "$FIX_LAST_DIR/out.ppm" "$FIX_ROOT/a.ppm"
check_ppm_ink "$FIX_ROOT/a.ppm" 800 400 100
grep -q 'host-A' "$FIX_LAST_DIR/out" || {
  echo "test: fixture scenario A log missing edit" >&2
  exit 1
}

# Stop service then reset: scenario B gets new work/runtime/token and must not
# see scenario A files, token, or state.
fixture_reset "$FIX_ROOT" scenario-b
[ ! -e "$FIX_WORK/a.txt" ] || { echo "test: fixture reset leaked work file" >&2; exit 1; }
printf 'beta\n' >"$FIX_WORK/b.txt"
fixture_start_service "$FIX_CTX"
TOKEN_B=$(cat "$FIX_TOKEN")
[ "$TOKEN_A" != "$TOKEN_B" ] || { echo "test: fixture reset reused token" >&2; exit 1; }
cat >"$FIX_ROOT/b.txt" <<'SCRIPT'
open-file b.txt 1 1
text host-B
key C-x C-s
SCRIPT
fixture_run_host b "$FIX_ROOT/b.txt"
[ "$(cat "$FIX_WORK/b.txt")" = "host-Bbeta" ] || {
  echo "test: fixture scenario B save mismatch: $(cat "$FIX_WORK/b.txt")" >&2
  exit 1
}
if grep -Fq 'host-A' "$FIX_LAST_DIR/out" "$FIX_LAST_DIR/err"; then
  echo "test: fixture scenario B saw scenario A state" >&2
  exit 1
fi
grep -q 'active_title="b.txt"' "$FIX_LAST_DIR/out" || {
  echo "test: fixture scenario B did not open fresh work buffer" >&2
  exit 1
}

# Failure recovery: aborted host script cannot wedge fixture; a fresh reset and
# service recovers cleanly (including after abrupt service kill).
cat >"$FIX_ROOT/fail.txt" <<'SCRIPT'
open-file missing.txt 1 1
SCRIPT
set +e
fixture_run_host fail "$FIX_ROOT/fail.txt" >/dev/null 2>&1
fail_rc=$?
set -e
[ "$fail_rc" -ne 0 ] || { echo "test: fixture expected failing script to fail" >&2; exit 1; }
kill -KILL "$FIX_PID" 2>/dev/null || true
wait "$FIX_PID" 2>/dev/null || true
FIX_PID=""
SVC_PID=""
[ ! -S "$FIX_SOCK" ] || rm -f "$FIX_SOCK" "$FIX_TOKEN"
fixture_reset "$FIX_ROOT" scenario-c
printf 'gamma\n' >"$FIX_WORK/c.txt"
fixture_start_service "$FIX_CTX"
cat >"$FIX_ROOT/c.txt" <<'SCRIPT'
open-file c.txt 1 1
text host-C
key C-x C-s
SCRIPT
fixture_run_host c "$FIX_ROOT/c.txt"
[ "$(cat "$FIX_WORK/c.txt")" = "host-Cgamma" ] || {
  echo "test: fixture recovery save mismatch: $(cat "$FIX_WORK/c.txt")" >&2
  exit 1
}
fixture_stop_service
[ ! -S "$FIX_SOCK" ] || { echo "test: fixture stop left socket" >&2; exit 1; }
if command -v pgrep >/dev/null 2>&1; then
  if pgrep -f "$FIX_CTX" >/dev/null 2>&1; then
    echo "test: fixture left service process after stop" >&2
    exit 1
  fi
fi

# Canonical scenario parity across fixture resets: same scenario + fresh work
# yields byte-identical state/frame/trace/PPM.
run_scenario_reset() {
  _tag=$1
  # Use the same fresh work path for each reset run: the visible core-local
  # modeline now includes the editable buffer's current directory (todo 129),
  # so differing fixture tag directories would intentionally change the PPM
  # while state/frame/trace remain byte-identical; reset still wipes the path.
  fixture_reset "$FIX_ROOT" "scenario-$_tag"
  mkdir -p "$FIX_ROOT/work"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 20 "$BIN" --scenario "$OPEN_SCN" --work "$FIX_ROOT/work" \
    --state "$FIX_ROOT/$_tag.state" --frame "$FIX_ROOT/$_tag.frame" \
    --trace "$FIX_ROOT/$_tag.trace" --ppm "$FIX_ROOT/$_tag.ppm" \
    --width 800 --height 320 >"$FIX_ROOT/$_tag.out" 2>"$FIX_ROOT/$_tag.err"
  _rc=$?
  set -e
  [ "$_rc" -eq 0 ] || { echo "test: fixture scenario $_tag exited $_rc" >&2; exit 1; }
  grep -q '^PASS open-edit-save ' "$FIX_ROOT/$_tag.out" || {
    echo "test: fixture scenario $_tag did not PASS" >&2
    exit 1
  }
  check_ppm_ink "$FIX_ROOT/$_tag.ppm" 800 320 100
}
run_scenario_reset p1
run_scenario_reset p2
for f in state frame trace ppm; do
  cmp -s "$FIX_ROOT/p1.$f" "$FIX_ROOT/p2.$f" || {
    echo "test: fixture reset canonical $f parity mismatch" >&2
    exit 1
  }
done

# Private-Weston fallback: with the shared socket hidden/absent, lib.sh starts
# a private Weston for the script and cleanup reaps it.
if [ -n "${TRICH_HOST_TEST_WAYLAND_SOCKET:-}" ] && [ -S "$TRICH_HOST_TEST_WAYLAND_SOCKET" ]; then
  TRICH_HOST_TEST_WAYLAND_SOCKET=/nonexistent/lib-fallback-socket \
  TRICH_HOST_TEST_FAST_STEPS=1 sh -c '
    set -eu
    . "$1/tests/lib.sh"
    [ -S "$RUNTIME/wayland-test" ] || { echo "test: private weston socket missing" >&2; exit 1; }
    [ -n "${WESTON_PID:-}" ] || { echo "test: private weston PID missing" >&2; exit 1; }
    printf "fallback\n" >"$RUNTIME/check.txt"
    echo "test: private weston fallback socket ok"
  ' "$SCRIPT_DIR/tests/lib.sh" "$SCRIPT_DIR" >"$FIX_ROOT/fallback.out" 2>"$FIX_ROOT/fallback.err" || {
    echo "test: private Weston fallback failed" >&2
    cat "$FIX_ROOT/fallback.out" "$FIX_ROOT/fallback.err" >&2 || true
    exit 1
  }
  grep -q 'private weston fallback socket ok' "$FIX_ROOT/fallback.out" || {
    echo "test: private Weston fallback check missing" >&2
    exit 1
  }
fi

# Bounded log-gate helper: a release file appears only after the matching
# script_step log line, the watcher is reaped, and multi-step gates touch each
# configured release once without retriggering after consumption.
GATE_DIR="$FIX_ROOT/gate"
mkdir -p "$GATE_DIR"
: >"$GATE_DIR/log"
arm_log_gate "$GATE_DIR/log" "$GATE_DIR/release" '^info script_step index=4 ' 200
[ ! -e "$GATE_DIR/release" ] || { echo "test: log gate released early" >&2; exit 1; }
printf 'info script_step index=4 command=key\n' >>"$GATE_DIR/log"
i=0
while [ ! -e "$GATE_DIR/release" ] && [ "$i" -lt 100 ]; do
  sleep 0.01
  i=$((i + 1))
done
[ -e "$GATE_DIR/release" ] || { echo "test: log gate did not release" >&2; exit 1; }
wait_log_gate
[ ! -e "$GATE_DIR/release" ] || { echo "test: log gate release not cleaned" >&2; exit 1; }

: >"$GATE_DIR/log"
GATE_R5="$GATE_DIR/r5"
GATE_R7="$GATE_DIR/r7"
arm_log_gates "$GATE_DIR/log" "5:$GATE_R5" "7:$GATE_R7"
printf 'info script_step index=5 command=key\n' >>"$GATE_DIR/log"
i=0
while [ ! -e "$GATE_R5" ] && [ "$i" -lt 100 ]; do
  sleep 0.01
  i=$((i + 1))
done
[ -e "$GATE_R5" ] || { echo "test: multi log gate did not release step5" >&2; exit 1; }
[ ! -e "$GATE_R7" ] || { echo "test: multi log gate released step7 early" >&2; exit 1; }
printf 'info script_step index=7 command=key\n' >>"$GATE_DIR/log"
i=0
while [ ! -e "$GATE_R7" ] && [ "$i" -lt 100 ]; do
  sleep 0.01
  i=$((i + 1))
done
[ -e "$GATE_R7" ] || { echo "test: multi log gate did not release step7" >&2; exit 1; }
wait_log_gate
rm -f "$GATE_R5" "$GATE_R7"

# Cleanup still reaps a leftover direct child even though the no-child fast path
# skips pkill/sleep; verify an unreaped background child is killed on exit.
CHILD_PID_FILE="$FIX_ROOT/leftover.pid"
rm -f "$CHILD_PID_FILE"
TRICH_HOST_TEST_FAST_STEPS=1 sh -c '
  set -eu
  . "$1/tests/lib.sh"
  sleep 30 &
  echo $! > "$2"
  echo "test: leftover child armed"
' "$SCRIPT_DIR/tests/lib.sh" "$SCRIPT_DIR" "$CHILD_PID_FILE" >"$FIX_ROOT/leftover.out" 2>"$FIX_ROOT/leftover.err" || {
  cat "$FIX_ROOT/leftover.out" "$FIX_ROOT/leftover.err" >&2 || true
  echo "test: cleanup leftover-child check script failed" >&2
  exit 1
}
grep -q 'leftover child armed' "$FIX_ROOT/leftover.out" || {
  echo "test: cleanup leftover-child check did not arm" >&2
  exit 1
}
LEFTOVER_PID=$(cat "$CHILD_PID_FILE")
if kill -0 "$LEFTOVER_PID" 2>/dev/null; then
  echo "test: cleanup left unreaped child $LEFTOVER_PID" >&2
  exit 1
fi

echo "test: PASS persistent fixture reset/cleanup/failure/private-Weston/canonical parity"
