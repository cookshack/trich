#!/bin/sh
# shellcheck disable=SC1091,SC2153
set -eu

. "$(dirname "$0")/lib.sh"

# 236. GAP-14 Bred keymap parity: C-x [ / C-x ] navigate form-feed pages
# (not view history), C-x h selects the whole buffer; C-x B / C-x F are
# unbound, attention next is A-g n (attention prev unbound; hscroll step
# moved to C-x , / C-x .).
K_DIR="$TMP/keymap14"
K_WORK="$K_DIR/work"
K_RUNTIME="$K_DIR/runtime"
K_SOCK="$K_RUNTIME/context.sock"
K_TOKEN="$K_RUNTIME/token"
mkdir -p "$K_WORK" "$K_RUNTIME"
chmod 700 "$K_RUNTIME"
printf 'one\n\ftwo\nthree\n\ffour\nfive' >"$K_WORK/pages.txt"

# Core/slice mode: real key path drives C slice page + select-all commands.
printf 'key C-x ]\nkey C-x ]\nkey C-x [\nkey C-x h\n' >"$K_DIR/core.script"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --exit-after-ready --width 800 --height 400 --script "$K_DIR/core.script" \
  "$K_WORK/pages.txt" >"$K_DIR/core.out" 2>"$K_DIR/core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: keymap14 core exited $rc" >&2
  cat "$K_DIR/core.out" "$K_DIR/core.err" >&2 || true
  exit 1
}
require_stage "$K_DIR/core.err" ready
grep -q '^info core input=command command="page forward" ok=1 point=4 ' "$K_DIR/core.out" || {
  echo "test: keymap14 core first C-x ] did not reach page 2" >&2
  grep '^info core input=' "$K_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info core input=command command="page forward" ok=1 point=15 ' "$K_DIR/core.out" || {
  echo "test: keymap14 core second C-x ] did not reach page 3" >&2
  grep '^info core input=' "$K_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info core input=command command="page backward" ok=1 point=4 ' "$K_DIR/core.out" || {
  echo "test: keymap14 core C-x [ did not return to page 2" >&2
  grep '^info core input=' "$K_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info core input=command command="select all" ok=1 point=25 ' "$K_DIR/core.out" || {
  echo "test: keymap14 core C-x h did not select all" >&2
  grep '^info core input=' "$K_DIR/core.out" >&2 || true
  exit 1
}

# Service mode: same key bindings route through the Go service; native
# C-x B / C-x F are unbound; history commands remain unbound commands.
"$GO_WRAPPER" --service socket --runtime-dir "$K_RUNTIME" --work "$K_WORK" \
  --context-id ctx-host-i236 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$K_DIR/svc.out" 2>"$K_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$K_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || {
    echo "test: keymap14 service exited early" >&2
    cat "$K_DIR/svc.err" >&2 || true
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$K_SOCK" ] || {
  echo "test: keymap14 service socket missing" >&2
  cat "$K_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$K_DIR/svc.script" <<'EOF'
open-file pages.txt 1 1
key C-x ]
key C-x h
key C-x B
key C-x F
key C-x n
key A-g n
key C-x >
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$K_SOCK" --token-file "$K_TOKEN" --role edit --work "$K_WORK" \
  --exit-after-ready --width 800 --height 400 --script "$K_DIR/svc.script" \
  --ppm "$K_DIR/svc.ppm" >"$K_DIR/svc-host.out" 2>"$K_DIR/svc-host.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: keymap14 service host exited $rc" >&2
  cat "$K_DIR/svc-host.out" "$K_DIR/svc-host.err" >&2 || true
  exit 1
}
require_stage "$K_DIR/svc-host.err" ready
grep -q 'event=\["command","page forward"\]' "$K_DIR/svc-host.out" || {
  echo "test: keymap14 service C-x ] did not send page forward" >&2
  grep 'event=' "$K_DIR/svc-host.out" >&2 || true
  exit 1
}
grep -q 'event=\["command","select all"\]' "$K_DIR/svc-host.out" || {
  echo "test: keymap14 service C-x h did not send select all" >&2
  grep 'event=' "$K_DIR/svc-host.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-x B" source=key context=service .*reason=no_command$' "$K_DIR/svc-host.out" || {
  echo "test: keymap14 service C-x B was not unbound" >&2
  grep -E 'host_key_empty seq="C-x B"|op=history' "$K_DIR/svc-host.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-x F" source=key context=service .*reason=no_command$' "$K_DIR/svc-host.out" || {
  echo "test: keymap14 service C-x F was not unbound" >&2
  grep -E 'host_key_empty seq="C-x F"|op=history' "$K_DIR/svc-host.out" >&2 || true
  exit 1
}
if grep -q 'op=history ' "$K_DIR/svc-host.out"; then
  echo "test: keymap14 removed C-x B/F still sent history request" >&2
  grep 'op=history' "$K_DIR/svc-host.out" >&2 || true
  exit 1
fi
grep -q 'op=attention .*"action":"next"' "$K_DIR/svc-host.out" || {
  echo "test: keymap14 service A-g n did not send attention next" >&2
  grep 'op=attention' "$K_DIR/svc-host.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-x n" source=key context=service .*reason=no_command$' "$K_DIR/svc-host.out" || {
  echo "test: keymap14 service C-x n was not unbound" >&2
  grep -E 'host_key_empty seq="C-x n"|host_shrug seq="C-x n"' "$K_DIR/svc-host.out" >&2 || true
  exit 1
}
if grep -q 'op=attention .*"action":"prev"' "$K_DIR/svc-host.out"; then
  echo "test: keymap14 service C-x > still sent attention prev" >&2
  grep 'op=attention' "$K_DIR/svc-host.out" >&2 || true
  exit 1
fi

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 236 keymap14 (Bred C-x [ ] page + C-x h select-all, A-g n attention next, C-x n/C-x > unbound, C-x B/C-x F unbound)"
