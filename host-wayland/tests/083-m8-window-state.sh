#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M8-T19 window state bridge and maximized/fullscreen flags.
WS_DIR="$TMP/m8t19-window-state"
mkdir -p "$WS_DIR"
WS_FILE="$WS_DIR/state.json"
WS_BASE="$WS_DIR/base.json"
WS_LINK="$WS_DIR/link.json"
WS_TARGET="$WS_DIR/target.txt"
WS_TERM="$WS_DIR/term.json"
printf 'old\n' >"$WS_FILE"
chmod 644 "$WS_FILE"

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$BIN" --exit-after-ready --width 640 --height 240 --maximized --fullscreen \
  --window-state-file "$WS_FILE" >"$WS_DIR/flags.out" 2>"$WS_DIR/flags.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T19 flags host exit $rc" >&2
  cat "$WS_DIR/flags.out" "$WS_DIR/flags.err" >&2 || true
  exit 1
}
grep -q '^info window_state width=1024 height=640 maximized=1 fullscreen=1 requested_maximized=1 requested_fullscreen=1$' \
  "$WS_DIR/flags.out" || {
  echo "test: M8-T19 window_state flags log missing" >&2
  grep 'window_state' "$WS_DIR/flags.out" >&2 || true
  exit 1
}
grep -q '^info surface=1024x640 ' "$WS_DIR/flags.out" || {
  echo "test: M8-T19 initial surface dims missing" >&2
  exit 1
}
[ -f "$WS_FILE" ] || {
  echo "test: M8-T19 window state bridge missing" >&2
  exit 1
}
[ "$(stat -c %a "$WS_FILE")" = 600 ] || {
  echo "test: M8-T19 bridge mode $(stat -c %a "$WS_FILE") != 600" >&2
  exit 1
}
node -e '
const fs = require("fs")
const raw = fs.readFileSync(process.argv[1], "utf8")
if (!raw.endsWith("\n")) process.exit(1)
const j = JSON.parse(raw)
if (j.schema !== "trich-window-state/v1") process.exit(1)
if (j.width !== 1024 || j.height !== 640) {
  console.error("unexpected exit-after-ready bounds: " + JSON.stringify(j))
  process.exit(1)
}
if (j.maximized !== true || j.fullscreen !== true) process.exit(1)
' "$WS_FILE" || {
  echo "test: M8-T19 flags bridge JSON invalid" >&2
  cat "$WS_FILE" >&2 || true
  exit 1
}

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$BIN" --exit-after-ready --width 500 --height 210 \
  --window-state-file "$WS_BASE" >"$WS_DIR/base.out" 2>"$WS_DIR/base.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T19 base host exit $rc" >&2
  exit 1
}
grep -q '^info window_state width=500 height=210 maximized=0 fullscreen=0 requested_maximized=0 requested_fullscreen=0$' \
  "$WS_DIR/base.out" || {
  echo "test: M8-T19 base window_state log missing" >&2
  exit 1
}
[ "$(stat -c %a "$WS_BASE")" = 600 ] || {
  echo "test: M8-T19 base bridge mode != 600" >&2
  exit 1
}
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.schema !== "trich-window-state/v1" || j.width !== 500 ||
    j.height !== 210 || j.maximized !== false || j.fullscreen !== false)
  process.exit(1)
' "$WS_BASE" || {
  echo "test: M8-T19 base bridge JSON invalid" >&2
  cat "$WS_BASE" >&2 || true
  exit 1
}

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$BIN" --exit-after-ready --window-state-file "" >"$WS_DIR/empty.out" 2>"$WS_DIR/empty.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  echo "test: M8-T19 empty bridge path exit $rc != 2" >&2
  exit 1
}
grep -q 'window-state-file requires a non-empty path' "$WS_DIR/empty.err" || {
  echo "test: M8-T19 empty bridge path message missing" >&2
  exit 1
}

printf 'sentinel\n' >"$WS_TARGET"
chmod 600 "$WS_TARGET"
ln -s "$WS_TARGET" "$WS_LINK"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 15 \
  "$BIN" --exit-after-ready --window-state-file "$WS_LINK" \
  >"$WS_DIR/link.out" 2>"$WS_DIR/link.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T19 symlink bridge host exit $rc" >&2
  cat "$WS_DIR/link.err" >&2 || true
  exit 1
}
grep -q 'window state write failed' "$WS_DIR/link.err" || {
  echo "test: M8-T19 symlink bridge refusal warning missing" >&2
  cat "$WS_DIR/link.err" >&2 || true
  exit 1
}
[ -L "$WS_LINK" ] || {
  echo "test: M8-T19 symlink bridge removed" >&2
  exit 1
}
[ "$(cat "$WS_TARGET")" = "sentinel" ] || {
  echo "test: M8-T19 symlink bridge target changed" >&2
  exit 1
}
[ "$(stat -c %a "$WS_TARGET")" = 600 ] || {
  echo "test: M8-T19 symlink bridge target mode changed" >&2
  exit 1
}

XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  "$BIN" --width 560 --height 260 --window-state-file "$WS_TERM" \
  >"$WS_DIR/term.out" 2>"$WS_DIR/term.err" &
HLIVE_PID=$!
i=0
while ! grep -q '^stage ready ' "$WS_DIR/term.err" 2>/dev/null; do
  if [ "$i" -ge 100 ]; then
    kill -KILL "$HLIVE_PID" 2>/dev/null || true
    wait "$HLIVE_PID" 2>/dev/null || true
    HLIVE_PID=""
    echo "test: M8-T19 SIGTERM host did not become ready" >&2
    cat "$WS_DIR/term.out" "$WS_DIR/term.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
kill -TERM "$HLIVE_PID" 2>/dev/null || {
  echo "test: M8-T19 could not SIGTERM host" >&2
  exit 1
}
set +e
wait "$HLIVE_PID"
rc=$?
set -e
HLIVE_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M8-T19 SIGTERM host exit $rc != 0" >&2
  cat "$WS_DIR/term.out" "$WS_DIR/term.err" >&2 || true
  exit 1
}
grep -q '^info host_exit reason=signal sig=15$' "$WS_DIR/term.out" || {
  echo "test: M8-T19 SIGTERM host exit log missing" >&2
  exit 1
}
[ -f "$WS_TERM" ] || {
  echo "test: M8-T19 SIGTERM bridge missing" >&2
  exit 1
}
[ "$(stat -c %a "$WS_TERM")" = 600 ] || {
  echo "test: M8-T19 SIGTERM bridge mode != 600" >&2
  exit 1
}
node -e '
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
if (j.schema !== "trich-window-state/v1" || j.width !== 560 ||
    j.height !== 260 || j.maximized !== false || j.fullscreen !== false)
  process.exit(1)
' "$WS_TERM" || {
  echo "test: M8-T19 SIGTERM bridge JSON invalid" >&2
  cat "$WS_TERM" >&2 || true
  exit 1
}
echo "test: PASS M8-T19 window state bridge/flags/mode/0600/SIGTERM"

