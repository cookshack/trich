#!/bin/sh
# Reusable per-scenario service/host fixture helpers (todo 089) for feature
# scripts that source tests/lib.sh.  The runner keeps one headless Weston per
# runner shard; each fixture reset creates a fresh temp work/runtime/socket/
# token/steps profile so scenarios never inherit service or client state.
# lib.sh cleanup() still owns SVC_PID/WESTON_PID fallback cleanup.

FIX_PID=""
FIX_RUNTIME=""
FIX_WORK=""
FIX_SOCK=""
FIX_TOKEN=""

fixture_reset() {
  # fixture_reset ROOT NAME [--keep-runtime]
  _fix_root=$1
  _fix_name=$2
  _fix_keep=${3:-}
  fixture_stop_service
  FIX_RUNTIME="$_fix_root/$_fix_name/runtime"
  FIX_WORK="$_fix_root/$_fix_name/work"
  FIX_SOCK="$FIX_RUNTIME/context.sock"
  FIX_TOKEN="$FIX_RUNTIME/token"
  if [ "$_fix_keep" != "--keep-runtime" ]; then
    rm -rf "$_fix_root/$_fix_name"
  fi
  mkdir -p "$FIX_RUNTIME" "$FIX_WORK"
  chmod 700 "$FIX_RUNTIME"
}

fixture_start_service() {
  # fixture_start_service CONTEXT_ID [extra service args...]
  _fix_ctx=$1
  shift
  fixture_stop_service
  rm -f "$FIX_SOCK" "$FIX_TOKEN"
  "$GO_WRAPPER" --service socket --runtime-dir "$FIX_RUNTIME" \
    --work "$FIX_WORK" --context-id "$_fix_ctx" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    "$@" >"${FIX_RUNTIME%/runtime}/svc.out" 2>"${FIX_RUNTIME%/runtime}/svc.err" &
  FIX_PID=$!
  SVC_PID=$FIX_PID
  _fix_i=0
  while [ ! -S "$FIX_SOCK" ] && [ "$_fix_i" -lt 500 ]; do
    if ! kill -0 "$FIX_PID" 2>/dev/null; then
      echo "test: fixture service exited early" >&2
      cat "${FIX_RUNTIME%/runtime}/svc.err" >&2 2>/dev/null || true
      FIX_PID=""
      SVC_PID=""
      return 1
    fi
    sleep 0.02
    _fix_i=$((_fix_i + 1))
  done
  [ -S "$FIX_SOCK" ] || {
    echo "test: fixture service socket missing" >&2
    cat "${FIX_RUNTIME%/runtime}/svc.err" >&2 2>/dev/null || true
    return 1
  }
}

fixture_stop_service() {
  if [ -n "${FIX_PID:-}" ]; then
    kill -TERM "$FIX_PID" 2>/dev/null || true
    _fix_j=0
    while kill -0 "$FIX_PID" 2>/dev/null && [ "$_fix_j" -lt 150 ]; do
      sleep 0.02
      _fix_j=$((_fix_j + 1))
    done
    kill -KILL "$FIX_PID" 2>/dev/null || true
    wait "$FIX_PID" 2>/dev/null || true
    FIX_PID=""
  fi
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
  fi
  SVC_PID=""
  [ -z "${FIX_SOCK:-}" ] || rm -f "$FIX_SOCK"
  [ -z "${FIX_TOKEN:-}" ] || rm -f "$FIX_TOKEN"
}

fixture_run_host() {
  # fixture_run_host NAME SCRIPT [extra host args...]
  _fix_hname=$1
  _fix_script=$2
  shift 2
  _fix_dir="${FIX_RUNTIME%/runtime}/host-$_fix_hname"
  mkdir -p "$_fix_dir/steps"
  if XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --socket "$FIX_SOCK" --token-file "$FIX_TOKEN" \
    --role edit --work "$FIX_WORK" --exit-after-ready \
    --script "$_fix_script" --ppm-step-dir "$_fix_dir/steps" \
    --ppm "$_fix_dir/out.ppm" --width 800 --height 400 "$@" \
    >"$_fix_dir/out" 2>"$_fix_dir/err"; then
    _fix_rc=0
  else
    _fix_rc=$?
  fi
  if [ "$_fix_rc" -ne 0 ]; then
    echo "test: fixture host $_fix_hname exited $_fix_rc" >&2
    cat "$_fix_dir/out" "$_fix_dir/err" >&2 2>/dev/null || true
    return 1
  fi
  if ! grep -q '^stage ready ' "$_fix_dir/err"; then
    echo "test: fixture host $_fix_hname missing ready stage" >&2
    cat "$_fix_dir/err" >&2 2>/dev/null || true
    return 1
  fi
  if grep -q 'response_ok=0' "$_fix_dir/out"; then
    echo "test: fixture host $_fix_hname rejected script action" >&2
    grep 'script_step .*response_ok=0' "$_fix_dir/out" >&2 || true
    return 1
  fi
  FIX_LAST_DIR="$_fix_dir"
}
