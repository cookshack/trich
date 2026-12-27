#!/bin/sh
# 200. Todo 171 initial window presentation regression: xdg initial
# commit -> configure -> ack ordering, post-ack first buffer attach/commit/flush
# -> first roundtrip -> mapped, and a deterministic post-map full-damage
# re-present so the first UI frame cannot stay blank/hung until an external
# GNOME workspace switch. Covers --exit-after-ready PPM/log ordering and live
# event-loop startup (normal and --maximized), bounded/safe logs, no secret/token
# leak. Twice-runnable and deterministic under headless Weston.
#
# Real GNOME Wayland repro/verification checklist (owner host; container has no
# GNOME session; see host-wayland/STARTUP-PRESENTATION.md for the full list):
#   1. Build trich-host and launch bin/trich (normal and restored maximized)
#      10 times; do not touch/switch workspaces for 3 s and confirm the UI is
#      painted immediately every time.
#   2. Confirm startup stdout order: info toplevel_configure ->
#      info configure_ack ... mapped=0 -> info window=wayland
#      configure_serial_acked=1 -> info surface=... ->
#      info present_commit first=1 mapped=1 ... damage_full=1 ... flush=ok ->
#      info present_roundtrip first=1 mapped=1 ... -> either
#      info first_expose trigger=post_map ... followed by an
#      info redraw ... force=1 frame, or a post-map toplevel_configure followed
#      by info redraw ... force=1.
#   3. Switch GNOME workspaces away/back; a re-expose configure must log
#      info toplevel_configure ... and an info redraw ... force=1 frame, with no
#      info warning=frame_wait_timeout and no blank surface.
#   4. Check logs contain only bounded numeric/state fields (no token/secret).

# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

P200_DIR="$TMP/initial-presentation"
mkdir -p "$P200_DIR"

line_of() {
  p_pat=$1
  p_file=$2
  p_line=$(grep -n -m1 -E -- "$p_pat" "$p_file" | cut -d: -f1 || true)
  if [ -z "$p_line" ]; then
    echo "test: 200 missing /$p_pat/ in $p_file" >&2
    cat "$p_file" >&2 || true
    exit 1
  fi
  printf '%s\n' "$p_line"
}

require_before() {
  p_a=$1
  p_b=$2
  p_file=$3
  p_msg=$4
  p_la=$(line_of "$p_a" "$p_file")
  p_lb=$(line_of "$p_b" "$p_file")
  if [ "$p_la" -ge "$p_lb" ]; then
    echo "test: 200 $p_msg (line $p_la >= $p_lb)" >&2
    grep -n -E '^info (toplevel_configure|configure_ack|surface=|present_|first_expose|frame_callback|redraw|window_state|ppm=|host_exit)|^info warning=frame_wait_timeout' "$p_file" >&2 || true
    exit 1
  fi
}

wait_for_match() {
  p_file=$1
  p_pat=$2
  p_pid=$3
  p_tries=0
  while ! grep -q -E -- "$p_pat" "$p_file" 2>/dev/null; do
    if ! kill -0 "$p_pid" 2>/dev/null; then
      echo "test: 200 host $p_pid exited before /$p_pat/" >&2
      cat "$p_file" >&2 || true
      return 1
    fi
    p_tries=$((p_tries + 1))
    if [ "$p_tries" -ge 500 ]; then
      echo "test: 200 timed out waiting for /$p_pat/ in $p_file" >&2
      cat "$p_file" >&2 || true
      return 1
    fi
    sleep 0.01
  done
  return 0
}

stop_host() {
  p_pid=$1
  kill -TERM "$p_pid" 2>/dev/null || true
  p_i=0
  while kill -0 "$p_pid" 2>/dev/null && [ "$p_i" -lt 200 ]; do
    sleep 0.01
    p_i=$((p_i + 1))
  done
  if kill -0 "$p_pid" 2>/dev/null; then
    kill -KILL "$p_pid" 2>/dev/null || true
  fi
  set +e
  wait "$p_pid"
  p_rc=$?
  set -e
  return "$p_rc"
}

# ---- 1. Legacy exit-after-ready first-present + PPM ordering ---------------
E_OUT="$P200_DIR/exit.out"
E_ERR="$P200_DIR/exit.err"
E_PPM="$P200_DIR/exit.ppm"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$BIN" --exit-after-ready --width 800 --height 200 --ppm "$E_PPM" \
  >"$E_OUT" 2>"$E_ERR"
e_rc=$?
set -e
if [ "$e_rc" -ne 0 ]; then
  echo "test: 200 exit-after-ready host exited $e_rc" >&2
  cat "$E_OUT" "$E_ERR" >&2 || true
  exit 1
fi
for stage in libs_loaded display_connect fontconfig freetype shape core_ready \
             window_configure buffer_surface first_present ready; do
  require_stage "$E_ERR" "$stage"
done
if grep -q '^info warning=frame_wait_timeout' "$E_OUT"; then
  echo "test: 200 exit-after-ready hit frame_wait_timeout" >&2
  cat "$E_OUT" >&2
  exit 1
fi
grep -q -E '^info configure_ack acked=1 mapped=0$' "$E_OUT" || {
  echo "test: 200 initial configure ack log missing" >&2
  grep -E '^(info toplevel_configure|info configure_ack|info window=wayland)' "$E_OUT" >&2 || true
  exit 1
}
grep -q -E '^info window=wayland .*configure_serial_acked=1$' "$E_OUT" || {
  echo "test: 200 window configure ack flag missing" >&2
  exit 1
}
grep -q -E '^info present_commit first=1 mapped=1 buffer=800x200 damage_full=1 frame_pending=1 flush=ok$' "$E_OUT" || {
  echo "test: 200 first commit/flush log missing or wrong" >&2
  grep '^info present_' "$E_OUT" >&2 || true
  exit 1
}
grep -q -E '^info present_roundtrip first=1 mapped=1 ' "$E_OUT" || {
  echo "test: 200 first present roundtrip log missing" >&2
  exit 1
}
require_before '^info toplevel_configure ' '^info configure_ack ' "$E_OUT" \
  "toplevel configure must precede configure ack"
require_before '^info configure_ack ' '^info window=wayland ' "$E_OUT" \
  "configure ack must precede window info"
require_before '^info window=wayland ' '^info surface=' "$E_OUT" \
  "window configure must precede first surface render"
require_before '^info surface=' '^info present_commit first=1 ' "$E_OUT" \
  "first surface render must precede commit"
require_before '^info present_commit first=1 ' '^info present_roundtrip first=1 ' "$E_OUT" \
  "first commit/flush must precede first roundtrip"
require_before '^info present_roundtrip first=1 ' '^info ppm=' "$E_OUT" \
  "first roundtrip must precede PPM dump"
require_before '^stage present_submit ' '^stage first_present ' "$E_ERR" \
  "present_submit stage must precede first_present stage"
require_before '^stage first_present ' '^stage ppm_dump ' "$E_ERR" \
  "first_present stage must precede ppm_dump stage"
check_ppm_ink "$E_PPM" 800 200 100
echo "  exit-after-ready configure_ack -> surface -> commit/flush -> roundtrip -> ppm order ok"

# ---- 2. Live event-loop post-map re-present (5 fresh launches) -------------
LIVE_DIR="$P200_DIR/live"
mkdir -p "$LIVE_DIR"
i=1
while [ "$i" -le 5 ]; do
  L_OUT="$LIVE_DIR/run-$i.out"
  L_ERR="$LIVE_DIR/run-$i.err"
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    "$BIN" --width 640 --height 240 >"$L_OUT" 2>"$L_ERR" &
  l_pid=$!
  if ! wait_for_match "$L_OUT" '^info first_expose trigger=post_map ' "$l_pid"; then
    stop_host "$l_pid" >/dev/null 2>&1 || true
    exit 1
  fi
  if ! wait_for_match "$L_OUT" '^info redraw .*force=1' "$l_pid"; then
    stop_host "$l_pid" >/dev/null 2>&1 || true
    exit 1
  fi
  if ! wait_for_match "$L_OUT" '^info frame_callback first=1 ' "$l_pid"; then
    stop_host "$l_pid" >/dev/null 2>&1 || true
    exit 1
  fi
  if ! stop_host "$l_pid"; then
    echo "test: 200 live run $i SIGTERM exit failed" >&2
    cat "$L_OUT" "$L_ERR" >&2 || true
    exit 1
  fi
  grep -q '^info host_exit reason=signal sig=15$' "$L_OUT" || {
    echo "test: 200 live run $i clean signal exit log missing" >&2
    cat "$L_OUT" >&2 || true
    exit 1
  }
  if grep -q '^info warning=frame_wait_timeout' "$L_OUT"; then
    echo "test: 200 live run $i hit frame_wait_timeout" >&2
    cat "$L_OUT" >&2
    exit 1
  fi
  require_before '^info toplevel_configure ' '^info configure_ack ' "$L_OUT" \
    "live run $i configure before ack"
  require_before '^info configure_ack ' '^info surface=' "$L_OUT" \
    "live run $i ack before first surface"
  require_before '^info surface=' '^info present_commit first=1 ' "$L_OUT" \
    "live run $i surface before first commit"
  require_before '^info present_commit first=1 ' '^info present_roundtrip first=1 ' "$L_OUT" \
    "live run $i commit before first roundtrip"
  require_before '^info present_roundtrip first=1 ' '^info first_expose trigger=post_map ' "$L_OUT" \
    "live run $i roundtrip before post-map first-expose request"
  require_before '^info first_expose trigger=post_map ' '^info redraw .*force=1' "$L_OUT" \
    "live run $i first-expose request before forced redraw/commit"
  grep -q -E '^info frame_callback first=1 .*mapped=1$' "$L_OUT" || {
    echo "test: 200 live run $i first frame callback log missing" >&2
    exit 1
  }
  require_stage "$L_ERR" ready
  require_stage "$L_ERR" event_loop
  require_stage "$L_ERR" exit
  i=$((i + 1))
done
echo "  live post-map re-present + frame callback 5/5 launches ok"

# ---- 3. Live --maximized still presents immediately (no state-configure hang)
# GNOME can defer the maximize configure until an external expose/workspace
# switch; the post-map full-damage present must not wait for it.
M_OUT="$P200_DIR/maximized.out"
M_ERR="$P200_DIR/maximized.err"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  "$BIN" --width 640 --height 240 --maximized >"$M_OUT" 2>"$M_ERR" &
m_pid=$!
if ! wait_for_match "$M_OUT" '^info redraw .*force=1' "$m_pid"; then
  stop_host "$m_pid" >/dev/null 2>&1 || true
  exit 1
fi
if ! stop_host "$m_pid"; then
  echo "test: 200 maximized live SIGTERM exit failed" >&2
  cat "$M_OUT" "$M_ERR" >&2 || true
  exit 1
fi
if grep -q '^info warning=frame_wait_timeout' "$M_OUT"; then
  echo "test: 200 maximized live hit frame_wait_timeout" >&2
  cat "$M_OUT" >&2
  exit 1
fi
require_before '^info surface=' '^info present_commit first=1 ' "$M_OUT" \
  "maximized surface before first commit"
require_before '^info present_commit first=1 ' '^info window_state ' "$M_OUT" \
  "maximized commit before flags log"
require_before '^info window_state ' '^info redraw .*force=1' "$M_OUT" \
  "maximized post-map force redraw after flags log"
grep -q -E '^info toplevel_configure .*maximized=1 ' "$M_OUT" || {
  echo "test: 200 maximized initial configure missing maximized state" >&2
  grep -E '^info (toplevel_configure|configure_ack|surface=|present_|window_state|first_expose|redraw)' "$M_OUT" >&2 || true
  exit 1
}
require_before '^info toplevel_configure .*maximized=1 ' '^info surface=' "$M_OUT" \
  "maximized initial configure before first surface render"
require_stage "$M_ERR" ready
require_stage "$M_ERR" event_loop
require_stage "$M_ERR" exit
echo "  maximized immediate post-map redraw (not gated on state configure) ok"

echo "test: PASS 200 initial window presentation configure/ack/commit/flush/post-map redraw"
