#!/bin/sh
# Shared setup and helpers for headless Weston host test scripts.
# Sourced by tests/NNN-*.sh; each feature script gets its own
# TMP/runtime/weston/service/cleanup via $$ so runner --jobs can run scripts
# concurrently without sharing mutable state.
set -eu

# Test-only host fast script steps: render/log each --script step without
# blocking on a compositor frame callback (identical pixels/logs; opt out with
# TRICH_HOST_TEST_FAST_STEPS=0).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"
# Existing feature baselines pin the legacy font-metric row grid; dedicated
# line-height coverage can opt into the Bred-like 1.5 default explicitly.
export TRICH_LINE_HEIGHT="${TRICH_LINE_HEIGHT:-1.0}"

LIB_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SCRIPT_DIR=$(CDPATH= cd -- "$LIB_DIR/.." && pwd)
cd "$SCRIPT_DIR"
ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
REAL_HOST="$SCRIPT_DIR/trich-host"
export TRICH_TEST_REAL_HOST="$REAL_HOST"
export TRICH_TEST_REAL_SERVICE="$ROOT/logic-go/trich-service"
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.mjs"
OPEN_SCN="$ROOT/scenarios/open-edit-save.scn"

if [ ! -x "$REAL_HOST" ]; then
  make
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-test.$$"
RUNTIME="$TMP/runtime"
LOG="$TMP/weston.log"
OUT="$TMP/host.out"
ERR="$TMP/host.err"
PPM="$TMP/frame.ppm"
WESTON_PID=""
WESTON2_PID=""
SVC_PID=""
HLIVE_PID=""
M7T22_FAKE_PID=""

cleanup() {
  if command -v extra_cleanup >/dev/null 2>&1; then
    extra_cleanup || true
  fi
  if [ -n "${LOG_GATE_PID:-}" ]; then
    kill "$LOG_GATE_PID" 2>/dev/null || true
    wait "$LOG_GATE_PID" 2>/dev/null || true
    LOG_GATE_PID=""
  fi
  if [ -n "${M7T22_FAKE_PID:-}" ]; then
    kill -TERM "$M7T22_FAKE_PID" 2>/dev/null || true
    wait "$M7T22_FAKE_PID" 2>/dev/null || true
    M7T22_FAKE_PID=""
  fi
  if [ -n "${HLIVE_PID:-}" ]; then
    kill -TERM "$HLIVE_PID" 2>/dev/null || true
    wait "$HLIVE_PID" 2>/dev/null || true
    HLIVE_PID=""
  fi
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    # weston is started with setsid, so its PID is also the process-group id;
    # kill the whole group so desktop-shell/keyboard children do not survive.
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    if kill -0 "$WESTON_PID" 2>/dev/null; then
      kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    fi
    kill -KILL -"$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  if [ -n "${WESTON2_PID:-}" ]; then
    kill -TERM -"$WESTON2_PID" 2>/dev/null || kill -TERM "$WESTON2_PID" 2>/dev/null || true
    kill -KILL -"$WESTON2_PID" 2>/dev/null || true
    wait "$WESTON2_PID" 2>/dev/null || true
    WESTON2_PID=""
  fi
  # Reap any remaining direct child (for example an earlier fixture service
  # whose PID variable was overwritten by a later fixture in the same script,
  # or leftover timed-out children) so --jobs runs leave no stale servers.
  # Avoid two /proc-scanning pkill spawns (and the 20 ms grace sleep) when the
  # script already reaped all of its children, which is the common case.
  _children=""
  _has_children=0
  if [ -r "/proc/$$/task/$$/children" ]; then
    { IFS= read -r _children < "/proc/$$/task/$$/children"; } 2>/dev/null || true
    [ -z "${_children:-}" ] || _has_children=1
  else
    _has_children=1
  fi
  if [ "$_has_children" -eq 1 ] && command -v pkill >/dev/null 2>&1; then
    pkill -TERM -P "$$" 2>/dev/null || true
    sleep 0.02
    pkill -KILL -P "$$" 2>/dev/null || true
  fi
  wait 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

# Arm a bounded log watcher that touches RELEASE once ERE appears in LOG.
# Used by feature scripts whose test shell command must stay busy until the
# host has actually logged/rendered that state, replacing fixed sleeps with a
# deterministic condition (bounded by MAX_POLLS * 10 ms). wait_log_gate() kills
# and reaps the watcher after the host invocation (or cleanup reaps it on
# early script exit).
arm_log_gate() {
  LOG_GATE_LOG=$1
  LOG_GATE_RELEASE=$2
  LOG_GATE_ERE=$3
  LOG_GATE_MAX=${4:-500}
  rm -f "$LOG_GATE_RELEASE"
  : >"$LOG_GATE_LOG"
  (
    _lg_i=0
    while [ "$_lg_i" -lt "$LOG_GATE_MAX" ]; do
      if [ -e "$LOG_GATE_RELEASE" ]; then
        exit 0
      fi
      if grep -qE -- "$LOG_GATE_ERE" "$LOG_GATE_LOG" 2>/dev/null; then
        : >"$LOG_GATE_RELEASE"
        exit 0
      fi
      sleep 0.01
      _lg_i=$((_lg_i + 1))
    done
  ) &
  LOG_GATE_PID=$!
  export LOG_GATE_LOG LOG_GATE_RELEASE LOG_GATE_ERE LOG_GATE_MAX
}

wait_log_gate() {
  if [ -n "${LOG_GATE_PID:-}" ]; then
    kill "$LOG_GATE_PID" 2>/dev/null || true
    wait "$LOG_GATE_PID" 2>/dev/null || true
    LOG_GATE_PID=""
  fi
  if [ -n "${LOG_GATE_RELEASE:-}" ]; then
    rm -f "$LOG_GATE_RELEASE"
  fi
}

# Multi-step variant: touch each STEP:RELEASE file once the host has logged
# `script_step index=STEP` (i.e. that busy step's frame is already rendered).
arm_log_gates() {
  LOG_GATE_LOG=$1
  shift
  LOG_GATE_RELEASE=""
  : >"$LOG_GATE_LOG"
  for _spec in "$@"; do
    rm -f "${_spec#*:}"
  done
  (
    _done=" "
    _lg_i=0
    while [ "$_lg_i" -lt 500 ]; do
      _remaining=0
      _need=""
      for _spec in "$@"; do
        _step=${_spec%%:*}
        case "$_done" in
          *" $_step "*) ;;
          *) _remaining=1; _need="${_need:+$_need|}$_step" ;;
        esac
      done
      [ "$_remaining" -eq 0 ] && exit 0
      if grep -qE "^info script_step index=($_need)[[:space:]]" "$LOG_GATE_LOG" 2>/dev/null; then
        for _spec in "$@"; do
          _step=${_spec%%:*}
          _rel=${_spec#*:}
          case "$_done" in
            *" $_step "*) ;;
            *) if grep -qE "^info script_step index=$_step([[:space:]]|$)" "$LOG_GATE_LOG" 2>/dev/null; then
                 : > "$_rel"
                 _done="$_done$_step "
               fi ;;
          esac
        done
      fi
      sleep 0.01
      _lg_i=$((_lg_i + 1))
    done
  ) &
  LOG_GATE_PID=$!
  export LOG_GATE_LOG LOG_GATE_RELEASE
}

require_stage() {
  errfile=$1
  stage=$2
  if ! grep -q "^stage $stage " "$errfile"; then
    echo "test: missing stage line for $stage in $errfile" >&2
    cat "$errfile" >&2 || true
    exit 1
  fi
}

PPM_CHECK="$SCRIPT_DIR/build/ppm-check"
if [ ! -x "$PPM_CHECK" ]; then
  make "$PPM_CHECK" >/dev/null
fi

check_ppm_ink() {
  "$PPM_CHECK" ink "$@"
}

check_ppm_halves_ink() {
  "$PPM_CHECK" halves "$@"
}

mkdir -p "$RUNTIME"
chmod 700 "$RUNTIME"

# Reuse the runner's shared headless Weston when provided and its socket is
# live; otherwise start a private Weston for this script. The symlink keeps
# script-local XDG_RUNTIME_DIR/service paths private while the compositor
# connection resolves to the shared socket. If the shared weston disappears,
# the fallback below starts a private one for the next script.
SHARED_WL_SOCKET="${TRICH_HOST_TEST_WAYLAND_SOCKET:-}"
if [ -n "$SHARED_WL_SOCKET" ] && [ -S "$SHARED_WL_SOCKET" ]; then
  ln -sf "$SHARED_WL_SOCKET" "$RUNTIME/wayland-test"
  : > "$LOG"
else
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
      --backend=headless-backend.so \
      --socket=wayland-test \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$LOG" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$RUNTIME" weston \
      --backend=headless-backend.so \
      --socket=wayland-test \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$LOG" >/dev/null 2>&1 &
  fi
  WESTON_PID=$!

  i=0
  while [ ! -S "$RUNTIME/wayland-test" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$WESTON_PID" 2>/dev/null; then
      echo "test: weston exited before creating socket" >&2
      cat "$LOG" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  if [ ! -S "$RUNTIME/wayland-test" ]; then
    echo "test: weston socket did not appear" >&2
    cat "$LOG" >&2 || true
    exit 1
  fi
fi
