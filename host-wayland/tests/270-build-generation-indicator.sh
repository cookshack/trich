#!/bin/sh
# weight: 1800
# Published build generation titlebar indicator: launcher-provided generation
# env + newer complete active pointer shows the dot left of the toolbar, and
# clicking it invokes Restart (exit 7). Incomplete candidates and the running
# generation do not show/activate the control.
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/generation270"
GEN="$D/generations"
RT="$D/runtime"
WORK="$D/work"
FIX="$D/empty.events.jsonl"
SCRIPT="$D/script.txt"
OUTF="$D/host.out"
ERRF="$D/host.err"
mkdir -p "$GEN/gen-old" "$GEN/gen-new" "$RT" "$WORK" "$D/home" "$D/config" "$D/state"
chmod 700 "$RT"
printf 'generation indicator\n' >"$WORK/a.txt"
printf '{"type":"server.connected","data":{}}\n' >"$FIX"
for name in trich trich-service trich-host; do
  for id in gen-old gen-new; do
    file="$GEN/$id/$name"
    printf '#!/bin/sh\nexit 0\n' >"$file"
    chmod 755 "$file"
  done
done
printf 'gen-new\n' >"$GEN/active"

fail() { echo "test: 270 generation indicator $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

HOME="$D/home" XDG_CONFIG_HOME="$D/config" XDG_STATE_HOME="$D/state" \
"$GO_WRAPPER" --service socket --runtime-dir "$RT" \
  --work "$WORK" --context-id ctx-host-generation270 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$FIX" >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$RT/context.sock" ] && [ "$i" -lt 500 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || {
    cat "$D/svc.err" >&2 || true
    fail "service exited early"
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RT/context.sock" ] || fail "service socket missing"

cat >"$SCRIPT" <<'SCRIPT'
assist off
pointer-move 708 12
pointer-move 10 10
pointer-move 708 12
click-control generation
SCRIPT

set +e
HOME="$D/home" XDG_CONFIG_HOME="$D/config" XDG_STATE_HOME="$D/state" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  TRICH_BUILD_GENERATION_ROOT="$GEN" TRICH_BUILD_GENERATION_ID=gen-old \
  timeout 45 "$BIN" --socket "$RT/context.sock" --token-file "$RT/token" \
  --role edit --exit-after-ready --script "$SCRIPT" \
  --width 800 --height 400 --theme dark --no-syntax \
  >"$OUTF" 2>"$ERRF"
rc=$?
set -e
[ "$rc" -eq 7 ] || {
  cat "$OUTF" "$ERRF" >&2 || true
  fail "indicator click exit $rc != 7"
}
has_re "$OUTF" '^info build_generation ready=1 ready_id=gen-new current=gen-old source=init$' "indicator init ready log"
has_re "$OUTF" '^info build_generation_control action=restart source=pointer ok=1 ready_id=gen-new x=697\.00 y=3\.00 w=22\.00 h=18\.00$' "indicator click geometry/action log"
has_re "$OUTF" '^info host_restart source=pointer ok=1$' "indicator click requests restart"
has_re "$OUTF" '^info script_step index=5 command=click-control generation .*response_ok=1' "indicator click script step"
has_re "$OUTF" '^info host_tooltip visible=1 kind=command text="restart for new build"' "indicator hover shows integrated restart tooltip"

# With the Assist sidebar open, Restart/Assist move left to the main-pane edge
# and the dot sits in the base slot right of the spacer, immediately left of
# Minimize (x=697 at 800x400).
cat >"$SCRIPT" <<'SCRIPT'
open-file a.txt 1 1
assist on
generation-poll
click-control generation
SCRIPT
set +e
HOME="$D/home" XDG_CONFIG_HOME="$D/config" XDG_STATE_HOME="$D/state" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  TRICH_BUILD_GENERATION_ROOT="$GEN" TRICH_BUILD_GENERATION_ID=gen-old \
  timeout 45 "$BIN" --socket "$RT/context.sock" --token-file "$RT/token" \
  --role edit --exit-after-ready --script "$SCRIPT" \
  --width 800 --height 400 --theme dark --no-syntax \
  >"$D/spacer.out" 2>"$D/spacer.err"
rc=$?
set -e
[ "$rc" -eq 7 ] || {
  cat "$D/spacer.out" "$D/spacer.err" >&2 || true
  fail "sidebar spacer indicator click exit $rc != 7"
}
has_re "$D/spacer.out" '^info build_generation_control action=restart source=pointer ok=1 ready_id=gen-new x=576\.00 y=3\.00 w=22\.00 h=18\.00$' "indicator restart follows moved restart geometry"

# Running generation matches active: no readiness indicator, and a direct
# generation control action is a no-op (host script completes normally).
printf 'gen-old\n' >"$GEN/active"
cat >"$SCRIPT" <<'SCRIPT'
assist off
pointer-move 683 12
generation-poll
SCRIPT
set +e
HOME="$D/home" XDG_CONFIG_HOME="$D/config" XDG_STATE_HOME="$D/state" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  TRICH_BUILD_GENERATION_ROOT="$GEN" TRICH_BUILD_GENERATION_ID=gen-old \
  timeout 45 "$BIN" --socket "$RT/context.sock" --token-file "$RT/token" \
  --role edit --exit-after-ready --script "$SCRIPT" \
  --width 800 --height 400 --theme dark --no-syntax \
  >"$D/current.out" 2>"$D/current.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "current-generation host exit $rc != 0"
not_re "$D/current.out" '^info build_generation ready=1' "current generation shows no ready indicator"
not_re "$D/current.out" '^info build_generation_control ' "current generation has no control action"

# Incomplete candidate is ignored.
printf 'gen-broken\n' >"$GEN/active"
mkdir -p "$GEN/gen-broken"
printf '#!/bin/sh\nexit 0\n' >"$GEN/gen-broken/trich"
chmod 755 "$GEN/gen-broken/trich"
set +e
HOME="$D/home" XDG_CONFIG_HOME="$D/config" XDG_STATE_HOME="$D/state" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  TRICH_BUILD_GENERATION_ROOT="$GEN" TRICH_BUILD_GENERATION_ID=gen-old \
  timeout 45 "$BIN" --socket "$RT/context.sock" --token-file "$RT/token" \
  --role edit --exit-after-ready --script "$SCRIPT" \
  --width 800 --height 400 --theme dark --no-syntax \
  >"$D/broken.out" 2>"$D/broken.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "incomplete generation host exit $rc != 0"
not_re "$D/broken.out" '^info build_generation ready=1' "incomplete generation shows no ready indicator"

echo "test: PASS 270 build generation titlebar indicator"
