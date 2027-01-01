#!/bin/sh
# Focused headless acceptance test for the live xkb key-event path:
# drives handle_key_event with synthetic Linux evdev keycodes/modifier state
# (`rawkey <keycode> <down|up>`) so live C-x A-b from Dir/editable/Options/
# Buffers/Man/Code opens the Buffers list, including Ctrl-leftover C-A-b,
# Meta/Mod4, Shift-uppercase and separate modifier press events. Also checks
# pending-prefix preservation across modifier keys, live A-g l goto-line and
# A-g e outside-workspace open, live C-o pane next or split through the command
# registry, prompt global C-x C-j cancel/parent, unbound A-g shrug/symbol-key
# pass-through, and that
# C-x C-c, C-h k, A-x and A-g still work through the real key path, and
# modifier presses (Shift/Ctrl/Alt/Caps-as-Ctrl) never arm synthetic repeat
# while printable/navigation keys still repeat and releases clear it. Also
# checks live Alt+comma/Alt+period A-,/A-. pane-edge tokens and scroll-preserve
# (editable + Dir),
# live C-t unbound safe no-op through the real xkb key path, and real function-key
# F1-F24 tokenization (plain and C-/A-/C-A- chords), profile bindings
# (F8 -> shell command in buffer), repeat suppression, pending-prefix
# empty-key resolution, script key equivalence and C-h k describe-key capture
# across editable/Dir/Code including unbound/lowercase F keys.
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=$(cd .. && pwd)
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.sh"

if [ ! -x "$BIN" ]; then
  make
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-keys.$$"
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

WL_RUNTIME="$TMP/wl"
DIR="$TMP/run"
RUNTIME="$DIR/runtime"
WORK="$DIR/work"
BIN_DIR="$DIR/bin"
HOME_DIR="$DIR/home"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
mkdir -p "$WL_RUNTIME" "$RUNTIME" "$WORK" "$BIN_DIR" "$HOME_DIR/sub"
chmod 700 "$WL_RUNTIME" "$RUNTIME"
printf 'alpha\n' >"$WORK/a.txt"
printf 'beta\n' >"$WORK/b.txt"
printf 'one\ntwo\nthree\n' >"$WORK/lines.txt"
printf 'cat dog cat bird cat\n' >"$WORK/search.txt"
printf 'one\ntarget line\n' >"$WORK/defs.txt"
printf '  x' >"$WORK/nl.txt"
printf 'repeat\n' >"$WORK/repeat.txt"
printf 'hello\n' >"$WORK/spell-keys.txt"
i=0
: >"$WORK/pane.txt"
while [ "$i" -lt 60 ]; do
  printf 'line %02d\n' "$i" >>"$WORK/pane.txt"
  i=$((i + 1))
done
printf 'foobar foo foobaz\nfoo\n' >"$WORK/dabbrev.txt"
printf 'alpha beta\n' >"$WORK/openline.txt"
printf 'plain\n' >"$WORK/plain.txt"
printf 'open %s/plain.txt end\n' "$WORK" >"$WORK/cu-source.txt"
cat >"$WORK/TAGS.mjs" <<'EOT'
export let tags = [
{"_type": "tag", "name": "alpha", "path": "defs.txt", "pattern": "/^target line$/", "kind": "function"},
]
EOT
printf 'home\n' >"$HOME_DIR/homefile.txt"
printf 'nested\n' >"$HOME_DIR/sub/nested.txt"
# Default Dir sort is time-desc; pin mtimes so home order is deterministic
# (homefile first, then sub) regardless of filesystem timestamp granularity.
touch -t 202001010000 "$HOME_DIR/sub" "$HOME_DIR/sub/nested.txt"
touch -t 202001010001 "$HOME_DIR/homefile.txt"

if [ -n "${TRICH_HOST_TEST_WAYLAND_SOCKET:-}" ] && [ -S "$TRICH_HOST_TEST_WAYLAND_SOCKET" ]; then
  ln -sf "$TRICH_HOST_TEST_WAYLAND_SOCKET" "$WL_RUNTIME/wayland-keys"
  : > "$TMP/weston.log"
else
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
      --backend=headless-backend.so \
      --socket=wayland-keys \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$TMP/weston.log" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$WL_RUNTIME" weston \
      --backend=headless-backend.so \
      --socket=wayland-keys \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$TMP/weston.log" >/dev/null 2>&1 &
  fi
  WESTON_PID=$!
  i=0
  while [ ! -S "$WL_RUNTIME/wayland-keys" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$WESTON_PID" 2>/dev/null; then
      echo "test: keys weston exited before creating socket" >&2
      cat "$TMP/weston.log" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$WL_RUNTIME/wayland-keys" ] || {
    echo "test: keys weston socket did not appear" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  }
fi

cat >"$BIN_DIR/man" <<'EOF'
#!/bin/sh
if [ "$1" = "-w" ]; then
  printf '/fake/man1/body.1.gz\n'
  exit 0
fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - live key test page\n\nSEE ALSO\n       printf(3)\n'
exit 0
EOF
chmod +x "$BIN_DIR/man"

HOME="$HOME_DIR" PATH="$BIN_DIR:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$RUNTIME" --work "$WORK" \
  --context-id ctx-host-keys --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$DIR/svc.out" 2>"$DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: keys service exited early" >&2
    cat "$DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || {
  echo "test: keys service socket missing" >&2
  cat "$DIR/svc.err" >&2 || true
  exit 1
}
TOKEN_VALUE=$(cat "$TOKEN")

run_host() {
  name=$1
  shift
  set +e
  HOME="$HOME_DIR" XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-keys \
    TRICH_SPELL_SYNC="${TRICH_SPELL_SYNC:-}" \
    TRICH_SPELL_DICTIONARY="${TRICH_SPELL_DICTIONARY:-}" \
    timeout -k 5 30 "$BIN" --socket "$SOCK" --token-file "$TOKEN" --role edit \
    --work "$WORK" --width 800 --height 400 "$@" \
    >"$DIR/$name.out" 2>"$DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: keys $name exited $rc" >&2
    cat "$DIR/$name.out" "$DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$DIR/$name.err" || {
    echo "test: keys $name missing ready stage" >&2
    cat "$DIR/$name.err" >&2 || true
    exit 1
  }
  if [ "${ALLOW_RESPONSE_ERROR:-0}" != 1 ] && grep -q 'response_ok=0' "$DIR/$name.out"; then
    echo "test: keys $name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---- Live pending key sequence display: C-x stays visible in the top bar
# while typed/resolved including bare modifier presses, then C-x A-b clears.
mkdir -p "$DIR/livepending-steps"
cat >"$DIR/livepending.txt" <<'EOF'
open-file b.txt 1 1
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 56 down
rawkey 48 down
rawkey 48 up
rawkey 56 up
EOF
run_host livepending --exit-after-ready --script "$DIR/livepending.txt" \
  --ppm-step-dir "$DIR/livepending-steps"
grep -q '^info pending_sequence action=show seq="C-x" context=service reason=prefix$' \
  "$DIR/livepending.out" || {
  echo "test: keys live pending C-x show log missing" >&2
  grep -E 'pending_sequence|host_status' "$DIR/livepending.out" >&2 || true
  exit 1
}
grep -q '^info host_status text="status: b\.txt.*  C-x" theme=dark$' \
  "$DIR/livepending.out" || {
  echo "test: keys live pending C-x top-bar status missing" >&2
  grep -E 'pending_sequence|host_status' "$DIR/livepending.out" >&2 || true
  exit 1
}
grep -q '^info key_modifier keysym_name=Alt_L state=pressed pending=C-x preserved=1$' \
  "$DIR/livepending.out" || {
  echo "test: keys live pending C-x not preserved across Alt press" >&2
  grep -E 'key_modifier|pending_sequence|host_status' "$DIR/livepending.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=clear seq="C-x" context=service reason=resolved$' \
  "$DIR/livepending.out" || {
  echo "test: keys live pending C-x clear log missing" >&2
  grep -E 'pending_sequence|host_status|buffers_open' "$DIR/livepending.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open .*source=key$' "$DIR/livepending.out" || {
  echo "test: keys live pending C-x A-b did not open Buffers" >&2
  grep -E 'pending_sequence|host_status|buffers_open' "$DIR/livepending.out" >&2 || true
  exit 1
}
if grep '^info host_status ' "$DIR/livepending.out" | tail -n 1 | grep -q '  C-x'; then
  echo "test: keys live pending C-x left stale top-bar status after resolve" >&2
  grep '^info host_status ' "$DIR/livepending.out" >&2 || true
  exit 1
fi
if cmp -s "$DIR/livepending-steps/step-01.ppm" "$DIR/livepending-steps/step-03.ppm"; then
  echo "test: keys live pending C-x did not visibly change top bar" >&2
  exit 1
fi
if cmp -s "$DIR/livepending-steps/step-03.ppm" "$DIR/livepending-steps/step-07.ppm"; then
  echo "test: keys live resolved C-x A-b did not visibly clear pending bar" >&2
  exit 1
fi
echo "test: PASS keys live pending prefix top-bar display + clear"

# Evdev keycodes: Ctrl_L 29, x 45, b 48, c 46, Alt_L 56, Shift_L 42,
# Super_L/Meta 125, h 35, k 37, g 34.
live_cx_ab() {
  cat <<'EOF'
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 56 down
rawkey 48 down
rawkey 48 up
rawkey 56 up
EOF
}

live_cx_ab_ctrl_leftover() {
  cat <<'EOF'
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 56 down
rawkey 48 down
rawkey 48 up
rawkey 56 up
rawkey 29 up
EOF
}

live_cx_ab_meta() {
  cat <<'EOF'
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 125 down
rawkey 48 down
rawkey 48 up
rawkey 125 up
EOF
}

live_cx_ab_shift_upper() {
  cat <<'EOF'
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 56 down
rawkey 42 down
rawkey 48 down
rawkey 48 up
rawkey 42 up
rawkey 56 up
EOF
}

# ---- Dir: real live chord with separate Alt press event.
{ printf 'open-dir .\n'; live_cx_ab; } >"$DIR/dir-live.txt"
run_host dir-live --exit-after-ready --script "$DIR/dir-live.txt"
grep -q '^info buffers_open .*source=key$' "$DIR/dir-live.out" || {
  echo "test: keys Dir live C-x A-b did not open Buffers" >&2
  grep -E '^key source=|key_modifier|core pending|buffers_open|window_event type=apply' \
    "$DIR/dir-live.out" >&2 || true
  exit 1
}
grep -q '^info key_modifier keysym_name=Alt_L state=pressed pending=C-x preserved=1$' \
  "$DIR/dir-live.out" || {
  echo "test: keys Dir live Alt press did not preserve pending C-x" >&2
  grep -E '^key source=|key_modifier|core pending' "$DIR/dir-live.out" >&2 || true
  exit 1
}
if grep -q 'window_event type=apply .*event=\["key","A-b"\]' "$DIR/dir-live.out"; then
  echo "test: keys Dir live C-x A-b leaked A-b to service" >&2
  exit 1
fi
echo "test: PASS keys Dir live C-x A-b"

# ---- Dir: Ctrl-leftover C-A-b normalized to C-x A-b.
{ printf 'open-dir .\n'; live_cx_ab_ctrl_leftover; } >"$DIR/dir-leftover.txt"
run_host dir-leftover --exit-after-ready --script "$DIR/dir-leftover.txt"
grep -q '^info key_normalize from="C-x C-A-b" to="C-x A-b" reason=ctrl_leftover$' \
  "$DIR/dir-leftover.out" || {
  echo "test: keys Dir ctrl-leftover normalization missing" >&2
  grep -E '^key source=|key_normalize|buffers_open' "$DIR/dir-leftover.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open .*source=key$' "$DIR/dir-leftover.out" || {
  echo "test: keys Dir ctrl-leftover C-x A-b did not open Buffers" >&2
  grep -E '^key source=|key_normalize|buffers_open' "$DIR/dir-leftover.out" >&2 || true
  exit 1
}
echo "test: PASS keys Dir ctrl-leftover C-x A-b normalization"

# ---- Dir: Meta/Mod4 variant and Shift-uppercase variant.
{ printf 'open-dir .\n'; live_cx_ab_meta; } >"$DIR/dir-meta.txt"
run_host dir-meta --exit-after-ready --script "$DIR/dir-meta.txt"
grep -q '^info buffers_open .*source=key$' "$DIR/dir-meta.out" || {
  echo "test: keys Dir Meta C-x A-b did not open Buffers" >&2
  grep -E '^key source=|buffers_open' "$DIR/dir-meta.out" >&2 || true
  exit 1
}
{ printf 'open-dir .\n'; live_cx_ab_shift_upper; } >"$DIR/dir-shift.txt"
run_host dir-shift --exit-after-ready --script "$DIR/dir-shift.txt"
grep -q '^info key_modifier keysym_name=Shift_L state=pressed pending=C-x preserved=1$' \
  "$DIR/dir-shift.out" || {
  echo "test: keys Dir Shift press did not preserve pending C-x" >&2
  grep -E '^key source=|key_modifier|buffers_open' "$DIR/dir-shift.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open .*source=key$' "$DIR/dir-shift.out" || {
  echo "test: keys Dir Shift+Alt uppercase C-x A-b did not open Buffers" >&2
  grep -E '^key source=|buffers_open' "$DIR/dir-shift.out" >&2 || true
  exit 1
}
echo "test: PASS keys Dir Meta and Shift variants"

# ---- Script key path remains unchanged.
cat >"$DIR/dir-script.txt" <<'EOF'
open-dir .
key C-x
key A-b
EOF
run_host dir-script --exit-after-ready --script "$DIR/dir-script.txt"
grep -q '^info buffers_open .*source=key$' "$DIR/dir-script.out" || {
  echo "test: keys script C-x A-b regression" >&2
  exit 1
}

# ---- Editable, Options, Buffers, Code and Man surfaces.
{ printf 'open-file a.txt 1 1\n'; live_cx_ab; printf 'buffers status\n'; } \
  >"$DIR/editable.txt"
run_host editable --exit-after-ready --script "$DIR/editable.txt"
grep -q '^info buffers_open .*source=key$' "$DIR/editable.out" || {
  echo "test: keys editable live C-x A-b did not open Buffers" >&2
  grep -E '^key source=|buffers_open' "$DIR/editable.out" >&2 || true
  exit 1
}

{ printf 'command run options\noptions status\n'; live_cx_ab; printf 'buffers status\n'; } \
  >"$DIR/options.txt"
run_host options --exit-after-ready --script "$DIR/options.txt"
grep -q '^info buffers_open .*source=key$' "$DIR/options.out" || {
  echo "test: keys Options live C-x A-b did not open Buffers" >&2
  grep -E '^key source=|buffers_open' "$DIR/options.out" >&2 || true
  exit 1
}

{ printf 'command run buffers\nbuffers status\n'; live_cx_ab; printf 'buffers status\n'; } \
  >"$DIR/buffers.txt"
run_host buffers --exit-after-ready --script "$DIR/buffers.txt"
grep -q '^info buffers_open .*refreshed=1 source=key$' "$DIR/buffers.out" || {
  echo "test: keys Buffers live C-x A-b did not refresh Buffers" >&2
  grep -E '^key source=|buffers_open' "$DIR/buffers.out" >&2 || true
  exit 1
}

{ printf 'focus ses_main\n'; live_cx_ab; printf 'buffers status\n'; } \
  >"$DIR/code.txt"
run_host code --exit-after-ready --script "$DIR/code.txt"
grep -q 'active_kind=external-stream active_title="Code: Fix parser"' "$DIR/code.out" || {
  echo "test: keys Code focus missing" >&2
  grep 'script_step' "$DIR/code.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open .*source=key$' "$DIR/code.out" || {
  echo "test: keys Code live C-x A-b did not open Buffers" >&2
  grep -E '^key source=|buffers_open' "$DIR/code.out" >&2 || true
  exit 1
}

# Code mode live p/b keys route to code-config agent selection (evdev p=25,
# b=48) through the real xkb key path, not just script keys.
cat >"$DIR/code-agent.txt" <<'EOF'
focus ses_main
rawkey 25 down
rawkey 25 up
rawkey 48 down
rawkey 48 up
EOF
run_host code-agent --exit-after-ready --script "$DIR/code-agent.txt"
grep -q '^info window_request .*op=code-config .*"action":"agent","session":"ses_main","agent":"planner"$' "$DIR/code-agent.out" || {
  echo "test: keys Code live p did not switch to planner" >&2
  grep -E '^key source=|window_request .*code-config' "$DIR/code-agent.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=code-config .*"action":"agent","session":"ses_main","agent":"build"$' "$DIR/code-agent.out" || {
  echo "test: keys Code live b did not switch to build" >&2
  grep -E '^key source=|window_request .*code-config' "$DIR/code-agent.out" >&2 || true
  exit 1
}
grep -q '^info host_code_config action=agent agent=planner session=ses_main source=key mode=code ok=1' "$DIR/code-agent.out" || {
  echo "test: keys Code live p host_code_config log missing" >&2
  grep 'host_code_config' "$DIR/code-agent.out" >&2 || true
  exit 1
}

cat >"$DIR/man.txt" <<'EOF'
man open body 1
man wait 5000
man status
EOF
live_cx_ab >>"$DIR/man.txt"
printf 'man status\n' >>"$DIR/man.txt"
run_host man --exit-after-ready --script "$DIR/man.txt"
grep -q '^info man_status active=1 .*have_result=1 ok=1 status=ok ' "$DIR/man.out" || {
  echo "test: keys Man page did not open" >&2
  grep 'man_' "$DIR/man.out" >&2 || true
  exit 1
}
grep -q '^info core pending=C-x$' "$DIR/man.out" || {
  echo "test: keys Man C-x did not set pending prefix" >&2
  grep -E '^key source=|core pending|man_' "$DIR/man.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open .*source=key$' "$DIR/man.out" || {
  echo "test: keys Man live C-x A-b did not open Buffers" >&2
  grep -E '^key source=|core pending|buffers_open' "$DIR/man.out" >&2 || true
  exit 1
}
echo "test: PASS keys live C-x A-b on Dir/editable/Options/Buffers/Code/Man"

# ---- Regression: A-x, A-g, C-h k and C-x C-c through raw live key events.
cat >"$DIR/regress.txt" <<'EOF'
open-dir .
rawkey 56 down
rawkey 45 down
rawkey 45 up
rawkey 56 up
key Escape
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
key Escape
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
key Escape
EOF
run_host regress --exit-after-ready --script "$DIR/regress.txt"
grep -q '^info host_prompt .*kind=execute' "$DIR/regress.out" || {
  echo "test: keys live A-x did not open execute overlay" >&2
  grep -E '^key source=|host_prompt|describe_key' "$DIR/regress.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=34 .*token=A-g .*pending=(none)$' \
  "$DIR/regress.out" || {
  echo "test: keys live A-g did not tokenize A-g" >&2
  grep '^key source=' "$DIR/regress.out" >&2 || true
  exit 1
}
grep -q '^info script_step .*' "$DIR/regress.out"
grep -q 'kind=describe-key\|describe_key' "$DIR/regress.out" || {
  echo "test: keys live C-h k did not open describe-key" >&2
  grep -E '^key source=|core pending|describe_key|host_prompt' "$DIR/regress.out" >&2 || true
  exit 1
}

# C-x C-c with Ctrl released between chords (live modifier press preservation).
cat >"$DIR/exit-released.txt" <<'EOF'
open-dir .
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 29 down
rawkey 46 down
rawkey 46 up
rawkey 29 up
key y
EOF
run_host exit-released --exit-after-ready --script "$DIR/exit-released.txt"
grep -q '^info host_exit reason=key seq="C-x C-c"$' "$DIR/exit-released.out" || {
  echo "test: keys live C-x C-c without held Ctrl did not exit" >&2
  grep -E '^key source=|key_modifier|core pending|host_exit' "$DIR/exit-released.out" >&2 || true
  exit 1
}

# C-x C-c with Ctrl held continuously.
cat >"$DIR/exit-held.txt" <<'EOF'
open-dir .
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 46 down
rawkey 46 up
rawkey 29 up
key y
EOF
run_host exit-held --exit-after-ready --script "$DIR/exit-held.txt"
grep -q '^info host_exit reason=key seq="C-x C-c"$' "$DIR/exit-held.out" || {
  echo "test: keys live C-x C-c held Ctrl did not exit" >&2
  grep -E '^key source=|core pending|host_exit' "$DIR/exit-held.out" >&2 || true
  exit 1
}

# ---- Live A-g l: Alt+g then l opens goto-line prompt; text 2 + Enter jumps.
cat >"$DIR/ag-line.txt" <<'EOF'
open-file lines.txt 1 1
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 38 down
rawkey 38 up
text 2
rawkey 28 down
rawkey 28 up
EOF
run_host ag-line --exit-after-ready --script "$DIR/ag-line.txt"
grep -q '^info host_prompt active=1 kind=goto-line .*event=open$' "$DIR/ag-line.out" || {
  echo "test: keys live A-g l did not open goto-line prompt" >&2
  grep -E '^key source=|core pending|host_goto|host_prompt' "$DIR/ag-line.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_band active=1 kind=goto-line inline=1 pane=' "$DIR/ag-line.out" || {
  echo "test: keys live A-g l inline pane band missing" >&2
  grep -E 'host_prompt|host_prompt_band|host_status' "$DIR/ag-line.out" >&2 || true
  exit 1
}
if grep -q '^info host_status text="goto line:' "$DIR/ag-line.out"; then
  echo "test: keys live A-g l duplicated prompt in top bar" >&2
  grep -E 'host_prompt|host_status' "$DIR/ag-line.out" >&2 || true
  exit 1
fi
if grep -Eq 'Enter jump|Esc cancel|Host prompt \[goto-line\]' "$DIR/ag-line.out"; then
  echo "test: keys live A-g l leaked key legend" >&2
  cat "$DIR/ag-line.out" >&2 || true
  exit 1
fi
grep -q '^info host_command kind=execute command="goto line" source=key context=service ok=1 result=ok ' "$DIR/ag-line.out" || {
  echo "test: keys live A-g l did not dispatch goto line command" >&2
  grep 'host_command' "$DIR/ag-line.out" >&2 || true
  exit 1
}
grep -q '^info host_goto_line action=jump line=2 col=1 offset=4 ok=1 response_ok=1 context=service source=prompt$' "$DIR/ag-line.out" || {
  echo "test: keys live A-g l goto-line jump offset mismatch" >&2
  grep -E 'host_goto_line|window_event' "$DIR/ag-line.out" >&2 || true
  exit 1
}
grep -q 'window_event .*event=\["command","set-point","4"\]' "$DIR/ag-line.out" || {
  echo "test: keys live A-g l set-point event missing" >&2
  grep 'window_event' "$DIR/ag-line.out" >&2 || true
  exit 1
}
echo "test: PASS keys live A-g l goto-line"

# ---- Live A-g e outside workspace attempts open-dir through the service.
cat >"$DIR/ag-trich.txt" <<'EOF'
open-file a.txt 1 1
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 18 down
rawkey 18 up
EOF
run_host ag-trich --exit-after-ready --script "$DIR/ag-trich.txt"
grep -q '^info host_goto command="goto trich" target=trich key="A-g e" path="/.*" ok=1 response_ok=1 result=ok context=service mode=editable source=key$' "$DIR/ag-trich.out" || {
  echo "test: keys live A-g e success log missing" >&2
  grep -E '^key source=|host_goto|window_request|host_yell' "$DIR/ag-trich.out" >&2 || true
  exit 1
}
grep -q 'op=open-dir .*fields="path":"/' "$DIR/ag-trich.out" || {
  echo "test: keys live A-g e open-dir request missing" >&2
  grep 'window_request' "$DIR/ag-trich.out" >&2 || true
  exit 1
}
if grep -q 'reason=outside_workspace' "$DIR/ag-trich.out"; then
  echo "test: keys live A-g e still rejected outside workspace" >&2
  exit 1
fi
echo "test: PASS keys live A-g e outside open"

# ---- Live A-g d: tags lookup opens target, missing tag and Dir yell.
cat >"$DIR/ag-def.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 32 down
rawkey 32 up
EOF
run_host ag-def --exit-after-ready --script "$DIR/ag-def.txt"
grep -q '^info host_goto command="goto definition" target=definition key="A-g d" ok=1 result=ok word="alpha" path="defs.txt" line=2 col=1 context=service mode=editable source=key$' "$DIR/ag-def.out" || {
  echo "test: keys live A-g d success log missing" >&2
  grep -E '^key source=|host_goto|host_yell|window_request|window_event' "$DIR/ag-def.out" >&2 || true
  exit 1
}
grep -q '^info host_goto_definition command="goto definition" target=definition key="A-g d" word="alpha" path="defs.txt" line=2 col=1 ok=1 response_ok=1 result=ok context=service mode=editable source=key$' "$DIR/ag-def.out" || {
  echo "test: keys live A-g d additive log missing" >&2
  grep 'host_goto' "$DIR/ag-def.out" >&2 || true
  exit 1
}
grep -q 'active_title="defs.txt" ' "$DIR/ag-def.out" || {
  echo "test: keys live A-g d did not open tag target" >&2
  grep -E 'host_goto|window_event|active_title' "$DIR/ag-def.out" >&2 || true
  exit 1
}
cat >"$DIR/ag-def-missing.txt" <<'EOF'
focus view-0
open-file b.txt 1 1
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 32 down
rawkey 32 up
open-dir .
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 32 down
rawkey 32 up
EOF
ALLOW_RESPONSE_ERROR=1 run_host ag-def-missing --exit-after-ready --script "$DIR/ag-def-missing.txt"
ALLOW_RESPONSE_ERROR=0
grep -q '^info host_goto_definition command="goto definition" target=definition key="A-g d" word="beta" path="" line=0 col=0 ok=0 response_ok=0 result=noop reason=missing_tag context=service mode=editable source=key$' "$DIR/ag-def-missing.out" || {
  echo "test: keys live A-g d missing tag log missing" >&2
  grep -E '^key source=|host_goto|host_yell' "$DIR/ag-def-missing.out" >&2 || true
  exit 1
}
grep -q '^info host_yell .* text="Missing: beta"' "$DIR/ag-def-missing.out" || {
  echo "test: keys live A-g d missing tag yell missing" >&2
  grep 'host_yell' "$DIR/ag-def-missing.out" >&2 || true
  exit 1
}
grep -q '^info host_goto_definition command="goto definition" target=definition key="A-g d" word="" path="" line=0 col=0 ok=0 response_ok=0 result=noop reason=not_editable context=service mode=dir source=key$' "$DIR/ag-def-missing.out" || {
  echo "test: keys live A-g d Dir noop log missing" >&2
  grep -E '^key source=|host_goto|host_yell' "$DIR/ag-def-missing.out" >&2 || true
  exit 1
}
grep -q '^info host_yell .* text="goto definition: not editable"' "$DIR/ag-def-missing.out" || {
  echo "test: keys live A-g d Dir yell missing" >&2
  grep 'host_yell' "$DIR/ag-def-missing.out" >&2 || true
  exit 1
}
echo "test: PASS keys live A-g d goto definition success/missing/Dir"

# ---- Live A-g h: opens HOME Dir and navigates/opens home file, including
# from Dir context, without leaking absolute home paths.
cat >"$DIR/ag-home.txt" <<'EOF'
open-file a.txt 1 1
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 35 down
rawkey 35 up
open-dir .
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 35 down
rawkey 35 up
key Down
key Up
key Return
EOF
run_host ag-home --exit-after-ready --script "$DIR/ag-home.txt"
grep -q '^info host_goto command="goto home" target=home key="A-g h" path="~" ok=1 response_ok=1 result=ok files=2 context=service mode=editable source=key$' "$DIR/ag-home.out" || {
  echo "test: keys live A-g h editable goto missing" >&2
  grep -E '^key source=|host_goto|host_yell|window_request' "$DIR/ag-home.out" >&2 || true
  exit 1
}
grep -q '^info host_goto command="goto home" target=home key="A-g h" path="~" ok=1 response_ok=1 result=ok files=2 context=service mode=dir source=key$' "$DIR/ag-home.out" || {
  echo "test: keys live A-g h Dir goto missing" >&2
  grep -E '^key source=|host_goto|host_yell|window_request' "$DIR/ag-home.out" >&2 || true
  exit 1
}
grep -q '^info window_request .* op=goto-home .* fields="replace":true$' "$DIR/ag-home.out" || {
  echo "test: keys live A-g h service request missing" >&2
  grep 'window_request' "$DIR/ag-home.out" >&2 || true
  exit 1
}
grep -Fq "active_title=\"$HOME_DIR/homefile.txt\" " "$DIR/ag-home.out" || {
  echo "test: keys live A-g h did not open home file" >&2
  grep -E 'window_event|host_status|host_modified_indicator|active_title' "$DIR/ag-home.out" >&2 || true
  exit 1
}
grep -q 'host_modified_indicator .*' "$DIR/ag-home.out" && grep -Fq "buffer=\"$HOME_DIR/homefile.txt\"" "$DIR/ag-home.out" || {
  echo "test: keys live A-g h home file buffer missing" >&2
  grep -E 'window_event|host_status|host_modified_indicator' "$DIR/ag-home.out" >&2 || true
  exit 1
}
echo "test: PASS keys live A-g h goto home/navigate/open"

# ---- Live C-o pane next or split through the command registry.
cat >"$DIR/co-live.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 29 down
rawkey 24 down
rawkey 24 up
rawkey 29 up
EOF
run_host co-live --exit-after-ready --script "$DIR/co-live.txt"
grep -q '^info host_command kind=execute command="pane next or split" source=key context=service ok=1 result=ok ' "$DIR/co-live.out" || {
  echo "test: keys live C-o did not dispatch pane next or split" >&2
  grep -E 'host_command|host_pane_next_or_split|window_request' "$DIR/co-live.out" >&2 || true
  exit 1
}
grep -q '^info host_pane_next_or_split command="pane next or split" branch=split panes_before=1 panes=2 ok=1 response_ok=1 result=ok ' "$DIR/co-live.out" || {
  echo "test: keys live C-o split branch missing" >&2
  grep -E 'host_pane_next_or_split|window_request' "$DIR/co-live.out" >&2 || true
  exit 1
}
grep -q 'op=pane .*fields="action":"split","orientation":"horizontal"' "$DIR/co-live.out" || {
  echo "test: keys live C-o split request missing" >&2
  exit 1
}
echo "test: PASS keys live C-o pane next or split"

# ---- Live C-t: still tokenized through xkb, now unbound safe no-op (tabs removed).
cat >"$DIR/ct-live.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 29 down
rawkey 20 down
rawkey 20 up
rawkey 29 up
EOF
run_host ct-live --exit-after-ready --script "$DIR/ct-live.txt"
grep -q '^key source=wayland keycode=20 .*token=C-t ' "$DIR/ct-live.out" || {
  echo "test: keys live C-t did not tokenize C-t" >&2
  grep '^key source=' "$DIR/ct-live.out" >&2 || true
  exit 1
}
if grep -qE 'op=tab |host_tab_action|host_tab_bar' "$DIR/ct-live.out"; then
  echo "test: keys live C-t sent removed tab request/log" >&2
  grep -E 'op=tab |host_tab_action|host_tab_bar' "$DIR/ct-live.out" >&2 || true
  exit 1
fi
echo "test: PASS keys live C-t safe unbound no-op (no tab request)"

# ---- Live C-x o open line on editable, safe non-editable guard.
cat >"$DIR/cxo-live.txt" <<EOF
open-file $WORK/openline.txt 1 1
point 5
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 24 down
rawkey 24 up
key C-x C-s
EOF
run_host cxo-live --exit-after-ready --script "$DIR/cxo-live.txt"
grep -q '^info window_event .* event=\["key","C-x o"\]' "$DIR/cxo-live.out" || {
  echo "test: keys live C-x o did not send open line key event" >&2
  grep -E '^key source=|core pending|window_event|edit_command' "$DIR/cxo-live.out" >&2 || true
  exit 1
}
grep -q '^info edit_command command="open line" source=key key=C-x o ok=1 response_ok=1 ' "$DIR/cxo-live.out" || {
  echo "test: keys live C-x o open line edit_command missing" >&2
  grep -E 'edit_command|window_event' "$DIR/cxo-live.out" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=\(focus\|pane\) ' "$DIR/cxo-live.out"; then
  echo "test: keys live C-x o switched pane/focus" >&2
  grep 'window_request' "$DIR/cxo-live.out" >&2 || true
  exit 1
fi
[ "$(cat "$WORK/openline.txt")" = "$(printf 'alpha\n beta\n')" ] || {
  echo "test: keys live C-x o saved file mismatch" >&2
  cat "$WORK/openline.txt" >&2 || true
  exit 1
}
echo "test: PASS keys live C-x o open line editable"

cat >"$DIR/cxo-nonedit.txt" <<EOF
open-dir $WORK
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 24 down
rawkey 24 up
EOF
run_host cxo-nonedit --exit-after-ready --script "$DIR/cxo-nonedit.txt"
grep -q '^info edit_command command="open line" source=key key=C-x o ok=0 reason=not_editable no_mutation=1$' "$DIR/cxo-nonedit.out" || {
  echo "test: keys live non-editable C-x o guard missing" >&2
  grep -E 'edit_command|window_event' "$DIR/cxo-nonedit.out" >&2 || true
  exit 1
}
if grep -q 'window_event .*event=\["key","C-x o"\]' "$DIR/cxo-nonedit.out" ||
   [ "$(grep -c 'window_request .*op=open-dir ' "$DIR/cxo-nonedit.out")" -ne 1 ] ||
   grep -q 'window_request .*op=\(focus\|pane\) ' "$DIR/cxo-nonedit.out"; then
  echo "test: keys live non-editable C-x o leaked mutation/pane/focus" >&2
  grep -E 'window_event|window_request' "$DIR/cxo-nonedit.out" >&2 || true
  exit 1
fi
echo "test: PASS keys live C-x o non-editable safe no-op"

# ---- Live C-x d and C-x C-d open the open-dir prompt (no direct request).
cat >"$DIR/cxd-live.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 32 down
rawkey 32 up
key Escape
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 32 down
rawkey 32 up
rawkey 29 up
key Escape
EOF
run_host cxd-live --exit-after-ready --script "$DIR/cxd-live.txt"
[ "$(grep -c '^info host_prompt active=1 kind=open-dir .*event=open$' "$DIR/cxd-live.out")" -eq 2 ] || {
  echo "test: keys live C-x d/C-x C-d did not open open-dir prompt twice" >&2
  grep -E 'host_prompt|window_request|core pending|key_normalize' "$DIR/cxd-live.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt active=1 kind=open-dir .*event=cancel$' "$DIR/cxd-live.out")" -eq 2 ] || {
  echo "test: keys live C-x d/C-x C-d Escape cancel count mismatch" >&2
  grep 'host_prompt' "$DIR/cxd-live.out" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=open-dir ' "$DIR/cxd-live.out"; then
  echo "test: keys live C-x d prompt sent direct open-dir request" >&2
  grep 'window_request' "$DIR/cxd-live.out" >&2 || true
  exit 1
fi
echo "test: PASS keys live C-x d/C-x C-d open-dir prompt"

# ---- Live global C-x C-j opens parent while preserving a buffer-owned prompt.
cat >"$DIR/prompt-parent.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 56 down
rawkey 45 down
rawkey 45 up
rawkey 56 up
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 36 down
rawkey 36 up
rawkey 29 up
EOF
run_host prompt-parent --exit-after-ready --script "$DIR/prompt-parent.txt"
grep -q '^info host_prompt active=1 kind=execute .*event=open$' "$DIR/prompt-parent.out" || {
  echo "test: keys live prompt C-x C-j missing buffer-owned prompt open" >&2
  grep -E 'host_prompt|host_goto|window_request|host_key' "$DIR/prompt-parent.out" >&2 || true
  exit 1
}
if grep -q '^info host_prompt .*event=cancel$' "$DIR/prompt-parent.out"; then
  echo "test: keys live prompt C-x C-j unexpectedly canceled buffer-owned prompt" >&2
  grep -E 'host_prompt|host_goto|window_request|host_key' "$DIR/prompt-parent.out" >&2 || true
  exit 1
fi
grep -q "op=open-dir .*fields=\"path\":\"$WORK\",\"replace\":true,\"reveal\":\"$WORK/a.txt\"" "$DIR/prompt-parent.out" || {
  echo "test: keys live prompt C-x C-j did not open parent" >&2
  grep -E 'host_prompt|window_request|host_key' "$DIR/prompt-parent.out" >&2 || true
  exit 1
}
echo "test: PASS keys live prompt global C-x C-j"

# ---- Live unbound A-g sequence shrugs (including A-g s/A-g r symbol keys).
cat >"$DIR/ag-shrug.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 45 down
rawkey 45 up
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 31 down
rawkey 31 up
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 19 down
rawkey 19 up
EOF
run_host ag-shrug --exit-after-ready --script "$DIR/ag-shrug.txt"
grep -q '^info host_key_empty seq="A-g x" source=key context=service .*mode=editable reason=no_command$' "$DIR/ag-shrug.out" || {
  echo "test: keys live unbound A-g did not shrug" >&2
  grep -E '^key source=|host_key_empty|host_shrug|host_status' "$DIR/ag-shrug.out" >&2 || true
  exit 1
}
grep -q '^info host_shrug source=key seq="A-g x" context=service .*status=' "$DIR/ag-shrug.out" || {
  echo "test: keys live unbound A-g missing host_shrug" >&2
  grep -E 'host_key_empty|host_shrug|host_status' "$DIR/ag-shrug.out" >&2 || true
  exit 1
}
for symkey in s r; do
  grep -q "^info host_key_empty seq=\"A-g $symkey\" source=key context=service .*mode=editable reason=no_command\$" "$DIR/ag-shrug.out" || {
    echo "test: keys live unbound A-g $symkey did not shrug" >&2
    grep -E '^key source=|host_key_empty|host_shrug|host_status' "$DIR/ag-shrug.out" >&2 || true
    exit 1
  }
  grep -q "^info host_shrug source=key seq=\"A-g $symkey\" context=service .*status=" "$DIR/ag-shrug.out" || {
    echo "test: keys live unbound A-g $symkey missing host_shrug" >&2
    grep -E 'host_key_empty|host_shrug|host_status' "$DIR/ag-shrug.out" >&2 || true
    exit 1
  }
done
if grep -Eq '^info (host_workspace_symbol action=open|host_references action=open|host_prompt active=1 kind=workspace-symbol)' "$DIR/ag-shrug.out"; then
  echo "test: keys live A-g s/r invoked symbol UI after default removal" >&2
  grep -E 'host_workspace_symbol|host_references|workspace-symbol' "$DIR/ag-shrug.out" >&2 || true
  exit 1
fi
echo "test: PASS keys live unbound A-g shrug"

# ---- Live rawkey Enter/C-j/A-j newline commands on editable, and Code shrug.
cat >"$DIR/newline-live.txt" <<'EOF'
focus view-0
open-file nl.txt 1 1
point 3
rawkey 28 down
rawkey 28 up
rawkey 29 down
rawkey 36 down
rawkey 36 up
rawkey 29 up
rawkey 56 down
rawkey 36 down
rawkey 36 up
rawkey 56 up
key C-x C-s
EOF
run_host newline-live --exit-after-ready --script "$DIR/newline-live.txt"
grep -q '^info edit_command command="new line and indent" source=key key=Enter ok=1 response_ok=1 ' "$DIR/newline-live.out" || {
  echo "test: keys live rawkey Enter did not run new line and indent" >&2
  grep -E 'edit_command|script_step' "$DIR/newline-live.out" >&2 || true
  exit 1
}
grep -q '^info edit_command command="new line" source=key key=C-j ok=1 response_ok=1 ' "$DIR/newline-live.out" || {
  echo "test: keys live rawkey C-j did not run new line" >&2
  grep -E 'edit_command|script_step' "$DIR/newline-live.out" >&2 || true
  exit 1
}
grep -q '^info edit_command command="new line" source=key key=A-j ok=1 response_ok=1 ' "$DIR/newline-live.out" || {
  echo "test: keys live rawkey A-j did not run new line" >&2
  grep -E 'edit_command|script_step' "$DIR/newline-live.out" >&2 || true
  exit 1
}
[ "$(cat "$WORK/nl.txt")" = "$(printf '  x\n  \n\n')" ] || {
  echo "test: keys live rawkey newline file mismatch" >&2
  od -An -tx1 "$WORK/nl.txt" >&2 || true
  exit 1
}

cat >"$DIR/newline-code.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
focus ses_main
rawkey 29 down
rawkey 36 down
rawkey 36 up
rawkey 29 up
rawkey 56 down
rawkey 36 down
rawkey 36 up
rawkey 56 up
EOF
run_host newline-code --exit-after-ready --script "$DIR/newline-code.txt"
grep -q '^info host_key_empty seq="C-j" source=key context=service .*mode=code reason=no_command$' "$DIR/newline-code.out" || {
  echo "test: keys live rawkey C-j on Code did not shrug" >&2
  grep -E 'host_key_empty|edit_command' "$DIR/newline-code.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="A-j" source=key context=service .*mode=code reason=no_command$' "$DIR/newline-code.out" || {
  echo "test: keys live rawkey A-j on Code did not shrug" >&2
  grep -E 'host_key_empty|edit_command' "$DIR/newline-code.out" >&2 || true
  exit 1
}
if grep -Eq '^info edit_command command="(new line|new line and indent)"' "$DIR/newline-code.out"; then
  echo "test: keys live rawkey newline leaked into Code" >&2
  grep '^info edit_command ' "$DIR/newline-code.out" >&2 || true
  exit 1
fi
echo "test: PASS keys live rawkey Enter/C-j/A-j editable vs Code"

# ---- Live rawkey Alt+/ dabbrev completion (A-/ token, cycle, echo).
cat >"$DIR/dabbrev-live.txt" <<'EOF'
focus view-0
open-file dabbrev.txt 1 1
point 21
rawkey 56 down
rawkey 53 down
rawkey 53 up
rawkey 56 up
rawkey 56 down
rawkey 53 down
rawkey 53 up
rawkey 56 up
rawkey 56 down
rawkey 53 down
rawkey 53 up
rawkey 56 up
key C-x C-s
EOF
run_host dabbrev-live --exit-after-ready --script "$DIR/dabbrev-live.txt"
grep -q '^key source=wayland keycode=53 .* alt=1 .* token=A-/ .*' "$DIR/dabbrev-live.out" || {
  echo "test: keys live Alt+/ did not tokenize A-/" >&2
  grep '^key source=' "$DIR/dabbrev-live.out" >&2 || true
  exit 1
}
grep -q '^info window_event .*event=\["key","A-/"]' "$DIR/dabbrev-live.out" || {
  echo "test: keys live Alt+/ did not route A-/ to service" >&2
  grep -E 'window_event|edit_command' "$DIR/dabbrev-live.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info edit_command command="complete" source=key key=A-/ ok=1 response_ok=1 ' "$DIR/dabbrev-live.out")" -eq 3 ] || {
  echo "test: keys live Alt+/ complete edit_command count mismatch" >&2
  grep 'edit_command' "$DIR/dabbrev-live.out" >&2 || true
  exit 1
}
grep -q '^info host_status text="That.s all' "$DIR/dabbrev-live.out" || {
  echo "test: keys live Alt+/ exhaustion echo status missing" >&2
  grep 'host_status' "$DIR/dabbrev-live.out" >&2 || true
  exit 1
}
[ "$(cat "$WORK/dabbrev.txt")" = "$(printf 'foobar foo foobaz\nfoobar\n')" ] || {
  echo "test: keys live Alt+/ cycle/save file mismatch" >&2
  cat "$WORK/dabbrev.txt" >&2 || true
  exit 1
}
echo "test: PASS keys live Alt+/ dabbrev completion"

# ---- Modifier keys must not arm/emit synthetic key repeat.
cat >"$DIR/repeat-modifiers.txt" <<'EOF'
focus view-0
open-file repeat.txt 1 1
rawkey 42 down
repeat-status
repeat-tick
rawkey 42 up
repeat-status
rawkey 29 down
repeat-status
repeat-tick
rawkey 29 up
rawkey 56 down
repeat-status
repeat-tick
rawkey 56 up
rawkey 58 down
repeat-status
repeat-tick
rawkey 58 up
repeat-status
rawkey 183 down
repeat-status
repeat-tick
rawkey 183 up
repeat-status
EOF
run_host repeat-modifiers --exit-after-ready --script "$DIR/repeat-modifiers.txt"
grep -q '^key source=wayland keycode=42 .*keysym_name=Shift_L .*modifier=1 ' \
  "$DIR/repeat-modifiers.out" || {
  echo "test: keys Shift rawkey did not log Shift_L modifier" >&2
  grep '^key source=' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=29 .*keysym_name=Control_L .*modifier=1 ' \
  "$DIR/repeat-modifiers.out" || {
  echo "test: keys Ctrl rawkey did not log Control_L modifier" >&2
  grep '^key source=' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=56 .*keysym_name=Alt_L .*modifier=1 ' \
  "$DIR/repeat-modifiers.out" || {
  echo "test: keys Alt rawkey did not log Alt_L modifier" >&2
  grep '^key source=' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=58 .*keysym_name=Caps_Lock .*modifier=1 ' \
  "$DIR/repeat-modifiers.out" || {
  echo "test: keys Caps_Lock rawkey did not log modifier" >&2
  grep '^key source=' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
}
if grep -q '^info key_repeat_state armed=1' "$DIR/repeat-modifiers.out"; then
  echo "test: keys modifier/no-token rawkey armed synthetic repeat" >&2
  grep '^info key_repeat_state' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
fi
if grep -q '^key .*repeat=1' "$DIR/repeat-modifiers.out" ||
   grep -q '^info key_repeat_tick .*fired=1' "$DIR/repeat-modifiers.out"; then
  echo "test: keys modifier/no-token rawkey emitted repeat tick" >&2
  grep -E '^key .*repeat=1|^info key_repeat_tick' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
fi
[ "$(grep -c '^info key_repeat_tick source=script fired=0 ' "$DIR/repeat-modifiers.out")" -eq 5 ] || {
  echo "test: keys modifier/no-token repeat-tick count mismatch" >&2
  grep '^info key_repeat_tick' "$DIR/repeat-modifiers.out" >&2 || true
  exit 1
}
echo "test: PASS keys modifier/no-token keys never arm repeat"

# ---- Printable and navigation keys still arm repeat, tick repeat=1, release clears.
cat >"$DIR/repeat-normal.txt" <<'EOF'
focus view-0
open-file repeat.txt 1 1
rawkey 45 down
repeat-status
repeat-tick
rawkey 45 up
repeat-status
repeat-tick
rawkey 105 down
repeat-status
repeat-tick
rawkey 105 up
repeat-status
repeat-tick
EOF
run_host repeat-normal --exit-after-ready --script "$DIR/repeat-normal.txt"
grep -q '^info key_repeat_state armed=1 key=45 keysym_name=x ' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys printable x did not arm repeat" >&2
  grep '^info key_repeat_state' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
grep -q '^info key_repeat_tick source=script fired=1 key=45 keysym_name=x reason=tick$' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys printable x repeat tick missing" >&2
  grep -E '^key source=|^info key_repeat_tick' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=45 .* repeat=1 .* token=x ' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys printable x repeat=1 key dispatch missing" >&2
  grep '^key source=' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
grep -q '^info key_repeat_state armed=1 key=105 keysym_name=Left ' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys Left navigation did not arm repeat" >&2
  grep '^info key_repeat_state' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
grep -q '^info key_repeat_tick source=script fired=1 key=105 keysym_name=Left reason=tick$' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys Left navigation repeat tick missing" >&2
  grep -E '^key source=|^info key_repeat_tick' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=105 .* repeat=1 .* token=C-b ' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys Left navigation repeat=1 key dispatch missing" >&2
  grep '^key source=' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
grep -q '^info key_repeat_state armed=0 key=0 keysym_name=(none) ' \
  "$DIR/repeat-normal.out" || {
  echo "test: keys repeat release did not clear repeat key" >&2
  grep '^info key_repeat_state' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info key_repeat_state armed=0 key=0 ' "$DIR/repeat-normal.out")" -eq 2 ] || {
  echo "test: keys repeat state release clear count mismatch" >&2
  grep '^info key_repeat_state' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info key_repeat_tick source=script fired=0 key=0 keysym_name=(none) reason=no_key$' "$DIR/repeat-normal.out")" -eq 2 ] || {
  echo "test: keys post-release repeat-tick should be no_key" >&2
  grep '^info key_repeat_tick' "$DIR/repeat-normal.out" >&2 || true
  exit 1
}
echo "test: PASS keys printable/navigation repeat armed+cleared"

# ---- Held modifiers during a pending prefix do not corrupt it or repeat.
cat >"$DIR/repeat-pending.txt" <<'EOF'
focus view-0
open-dir .
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 29 down
repeat-status
repeat-tick
rawkey 42 down
repeat-status
repeat-tick
rawkey 42 up
rawkey 58 down
repeat-status
repeat-tick
rawkey 58 up
rawkey 29 up
rawkey 56 down
rawkey 48 down
rawkey 48 up
rawkey 56 up
EOF
run_host repeat-pending --exit-after-ready --script "$DIR/repeat-pending.txt"
grep -q '^info key_modifier keysym_name=Control_L state=pressed pending=C-x preserved=1$' \
  "$DIR/repeat-pending.out" || {
  echo "test: keys held Ctrl during pending C-x lost prefix" >&2
  grep -E '^key source=|key_modifier|core pending' "$DIR/repeat-pending.out" >&2 || true
  exit 1
}
grep -q '^info key_modifier keysym_name=Shift_L state=pressed pending=C-x preserved=1$' \
  "$DIR/repeat-pending.out" || {
  echo "test: keys held Shift during pending C-x lost prefix" >&2
  grep -E '^key source=|key_modifier|core pending' "$DIR/repeat-pending.out" >&2 || true
  exit 1
}
if grep -q '^info key_repeat_state armed=1' "$DIR/repeat-pending.out" ||
   grep -q '^key .*repeat=1' "$DIR/repeat-pending.out" ||
   grep -q '^info key_repeat_tick .*fired=1' "$DIR/repeat-pending.out"; then
  echo "test: keys held modifier during pending prefix armed/emitted repeat" >&2
  grep -E '^info key_repeat_state|^key .*repeat=1|^info key_repeat_tick' \
    "$DIR/repeat-pending.out" >&2 || true
  exit 1
fi
grep -q '^info buffers_open .*source=key$' "$DIR/repeat-pending.out" || {
  echo "test: keys pending C-x did not survive held modifiers" >&2
  grep -E '^key source=|key_modifier|core pending|buffers_open' \
    "$DIR/repeat-pending.out" >&2 || true
  exit 1
}
echo "test: PASS keys held modifier during pending prefix"

# ---- Caps_Lock mapped as Ctrl (ctrl:nocaps) is a modifier, never repeats,
# and still drives a live C-x A-b chord.
cat >"$DIR/repeat-caps-ctrl.txt" <<'EOF'
focus view-0
open-dir .
rawkey 58 down
repeat-status
repeat-tick
rawkey 45 down
rawkey 45 up
rawkey 58 up
rawkey 56 down
rawkey 48 down
rawkey 48 up
rawkey 56 up
EOF
(
  export XKB_DEFAULT_OPTIONS=ctrl:nocaps
  run_host repeat-caps-ctrl --exit-after-ready --script "$DIR/repeat-caps-ctrl.txt"
)
grep -q '^key source=wayland keycode=58 .*keysym_name=Control_L .*modifier=1 ' \
  "$DIR/repeat-caps-ctrl.out" || {
  echo "test: keys Caps_Lock-as-Ctrl mapping not active" >&2
  grep -E '^key source=|keyboard_keymap' "$DIR/repeat-caps-ctrl.out" >&2 || true
  exit 1
}
if grep -q '^info key_repeat_state armed=1' "$DIR/repeat-caps-ctrl.out" ||
   grep -q '^key .*repeat=1' "$DIR/repeat-caps-ctrl.out" ||
   grep -q '^info key_repeat_tick .*fired=1' "$DIR/repeat-caps-ctrl.out"; then
  echo "test: keys Caps_Lock-as-Ctrl armed/emitted repeat" >&2
  grep -E '^info key_repeat_state|^key .*repeat=1|^info key_repeat_tick' \
    "$DIR/repeat-caps-ctrl.out" >&2 || true
  exit 1
fi
grep -q '^info buffers_open .*source=key$' "$DIR/repeat-caps-ctrl.out" || {
  echo "test: keys Caps_Lock-as-Ctrl C-x A-b did not open Buffers" >&2
  grep -E '^key source=|key_modifier|core pending|buffers_open' \
    "$DIR/repeat-caps-ctrl.out" >&2 || true
  exit 1
}
echo "test: PASS keys Caps_Lock-as-Ctrl modifier repeat suppression"

# ---- Live xkb Alt+comma / Alt+period pane edges (A-, / A-.): token generation
# and command routing through the real key-event path without scroll change.
cat >"$DIR/pane-edge.txt" <<'EOF'
focus view-0
open-file pane.txt 1 1
scroll -1000
scroll 5
rawkey 56 down
rawkey 51 down
rawkey 51 up
rawkey 56 up
rawkey 56 down
rawkey 52 down
rawkey 52 up
rawkey 56 up
EOF
run_host pane-edge --exit-after-ready --script "$DIR/pane-edge.txt"
node - "$DIR/pane-edge.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: keys pane-edge ' + msg); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
const commaTokens = lines.filter(l => /^key source=wayland keycode=51 .*alt=1 .*token=A-, /.test(l))
const periodTokens = lines.filter(l => /^key source=wayland keycode=52 .*alt=1 .*token=A-\. /.test(l))
if (commaTokens.length !== 1 || !/ keysym_name=comma /.test(commaTokens[0]))
  fail('raw Alt+comma token mismatch: ' + JSON.stringify(commaTokens))
if (periodTokens.length !== 1 || !/ keysym_name=period /.test(periodTokens[0]))
  fail('raw Alt+period token mismatch: ' + JSON.stringify(periodTokens))
const edges = lines.filter(l => l.startsWith('info host_pane_edge '))
if (edges.length !== 2) fail('expected 2 pane edge actions, got ' + edges.length + ': ' + JSON.stringify(edges))
if (!/^info host_pane_edge action=top key=A-, source=key context=service mode=editable editable=1 /.test(edges[0]))
  fail('top edge header: ' + edges[0])
if (!/^info host_pane_edge action=bottom key=A-\. source=key context=service mode=editable editable=1 /.test(edges[1]))
  fail('bottom edge header: ' + edges[1])
const rows = Number(field(edges[0], 'rows'))
if (!(rows > 1 && rows < 61)) fail('unexpected rows ' + rows)
const bottom = Math.min(5 + rows - 1, 60)
for (const [ i, edge, want ] of [ [ 0, edges[0], 5 ], [ 1, edges[1], bottom ] ]) {
  for (const [ k, v ] of [
    [ 'lines', 61 ], [ 'rows', rows ], [ 'target_line', want ],
    [ 'target_offset', want * 8 ], [ 'first_line', 5 ],
    [ 'first_line_after', 5 ], [ 'scroll_x', 0 ], [ 'scroll_x_after', 0 ],
    [ 'response_ok', 1 ] ]) {
    if (Number(field(edge, k)) !== v) fail('edge ' + i + ' ' + k + ' want ' + v + ': ' + edge)
  }
  if (!/ result=ok$/.test(edge)) fail('edge ' + i + ' result: ' + edge)
  const surfaces = lines.filter(l => new RegExp('^info service_surface .* buffer=pane\\.txt .* point_line=' +
    want + ' point_col=0 .* point_offset=' + (want * 8) + ' ').test(l))
  if (!surfaces.length) fail('edge ' + i + ' missing service_surface at line ' + want)
}
// The explicit scroll reset + scroll 5 are the only view-scroll requests;
// pane edges do not send another one and keep first_line=5.
const scrolls = lines.filter(l => /^info window_request .*op=view-scroll /.test(l))
if (scrolls.length !== 2) fail('expected two initial view-scroll requests, got ' + scrolls.length + ': ' + JSON.stringify(scrolls))
console.log('  pane-edge live Alt+comma/period tokens + scroll-preserve PASS')
NODE
# Dir focused live Alt+comma/Alt+period pane edges select visible listing rows
# through the same raw xkb path and keep first_line/scroll unchanged.
cat >"$DIR/pane-edge-dir.txt" <<'EOF'
open-dir .
rawkey 56 down
rawkey 51 down
rawkey 51 up
rawkey 56 up
rawkey 56 down
rawkey 52 down
rawkey 52 up
rawkey 56 up
EOF
run_host pane-edge-dir --exit-after-ready --script "$DIR/pane-edge-dir.txt"
node - "$DIR/pane-edge-dir.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: keys pane-edge-dir ' + msg); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
const edges = lines.filter(l => l.startsWith('info host_pane_edge '))
if (edges.length !== 2) fail('expected 2 Dir pane edge actions, got ' + edges.length + ': ' + JSON.stringify(edges))
if (!/^info host_pane_edge action=top key=A-, source=key context=service mode=dir editable=0 /.test(edges[0]))
  fail('Dir top edge header: ' + edges[0])
if (!/^info host_pane_edge action=bottom key=A-\. source=key context=service mode=dir editable=0 /.test(edges[1]))
  fail('Dir bottom edge header: ' + edges[1])
const entries = Number(field(edges[0], 'entries'))
const rows = Number(field(edges[0], 'rows'))
if (!(entries > 0 && rows > 0)) fail('unexpected Dir entries/rows ' + entries + '/' + rows)
const first = Number(field(edges[0], 'first_line'))
if (Number(field(edges[0], 'target_index')) !== Math.min(first, entries - 1))
  fail('Dir top edge target mismatch: ' + edges[0])
const bottom = Math.min(first + rows - 1, entries - 1)
if (Number(field(edges[1], 'index')) !== first ||
    Number(field(edges[1], 'target_index')) !== bottom)
  fail('Dir bottom edge target mismatch: ' + edges[1])
for (const [ i, edge, want ] of [ [ 0, edges[0], Math.min(first, entries - 1) ],
  [ 1, edges[1], bottom ] ]) {
  for (const [ k, v ] of [ [ 'entries', entries ], [ 'rows', rows ],
    [ 'target_index', want ], [ 'first_line', first ], [ 'first_line_after', first ],
    [ 'scroll_x', 0 ], [ 'scroll_x_after', 0 ], [ 'response_ok', 1 ] ]) {
    if (Number(field(edge, k)) !== v) fail('Dir edge ' + i + ' ' + k + ' want ' + v + ': ' + edge)
  }
  if (!/ result=ok$/.test(edge)) fail('Dir edge ' + i + ' result: ' + edge)
  if (!lines.some(l => l.startsWith('info window_request ') && l.includes(' op=dir ') &&
      l.includes('fields="action":"select","index":' + want + ',"view":"view-')))
    fail('Dir edge ' + i + ' missing select request for ' + want)
}
console.log('  pane-edge-dir live Alt+comma/period visible-row + scroll-preserve PASS')
NODE
echo "test: PASS keys live xkb A-,/A-. pane edges (editable + Dir)"

# ---- Assist sidebar command metadata + script on/off toggles (todo 026).
cat >"$DIR/assist-meta.txt" <<'EOF'
command list
assist status
assist on
assist status
assist off
assist status
EOF
run_host assist-meta --exit-after-ready --script "$DIR/assist-meta.txt"
grep -q '^info host_command_list index=[0-9]* name="assist" key="" contexts=service,core description="Toggle the Assist sidebar" modes=global$' \
  "$DIR/assist-meta.out" || {
  echo "test: keys assist command metadata missing" >&2
  grep 'host_command_list.*assist' "$DIR/assist-meta.out" >&2 || true
  exit 1
}
grep -q '^info host_assist source=script event=on .* visible=1 enabled=1 ' \
  "$DIR/assist-meta.out" || {
  echo "test: keys assist on log missing" >&2
  grep 'host_assist' "$DIR/assist-meta.out" >&2 || true
  exit 1
}
grep -q '^info host_assist source=script event=off .* visible=0 enabled=0 ' \
  "$DIR/assist-meta.out" || {
  echo "test: keys assist off log missing" >&2
  grep 'host_assist' "$DIR/assist-meta.out" >&2 || true
  exit 1
}
echo "test: PASS keys assist sidebar command metadata and script toggle"

# ---- Assist sidebar stays visible but non-focusable: live rawkey typing
# still edits the main editable pane (no key theft), sidebar geometry stays.
printf 'alpha\n' >"$WORK/keyassist.txt"
cat >"$DIR/assist-keys.txt" <<'EOF'
focus view-0
open-file keyassist.txt 1 1
assist on
rawkey 45 down
rawkey 45 up
key C-x C-s
assist status
EOF
run_host assist-keys --exit-after-ready --script "$DIR/assist-keys.txt"
grep -q '^key source=wayland keycode=45 .*token=x ' "$DIR/assist-keys.out" || {
  echo "test: keys assist rawkey x missing" >&2
  grep '^key source=' "$DIR/assist-keys.out" >&2 || true
  exit 1
}
grep -q '^info service_surface .* buffer=keyassist\.txt modified=1 point_line=0 point_col=1 ' \
  "$DIR/assist-keys.out" || {
  echo "test: keys assist typing did not edit main pane point" >&2
  grep -E 'service_surface .*keyassist|host_key_empty' "$DIR/assist-keys.out" >&2 || true
  exit 1
}
grep -q '^info host_save_action source=key action=request .*path="keyassist\.txt" .*ok=1' \
  "$DIR/assist-keys.out" || {
  echo "test: keys assist C-x C-s save missing" >&2
  grep 'host_save_action' "$DIR/assist-keys.out" >&2 || true
  exit 1
}
[ "$(head -n 1 "$WORK/keyassist.txt")" = "xalpha" ] || {
  echo "test: keys assist typing did not edit main pane" >&2
  od -An -tx1 "$WORK/keyassist.txt" >&2 || true
  exit 1
}
grep -q '^info host_assist source=state .* visible=1 enabled=1 .* width=[1-9][0-9]* .* main_cols=[1-9][0-9]* .* text="Assist ' \
  "$DIR/assist-keys.out" || {
  echo "test: keys assist sidebar not visible with main pane after typing" >&2
  grep '^info host_assist ' "$DIR/assist-keys.out" >&2 | tail -3 || true
  exit 1
}
if grep -q '^info host_assist action=key' "$DIR/assist-keys.out"; then
  echo "test: keys assist sidebar stole a key event" >&2
  grep '^info host_assist action=key' "$DIR/assist-keys.out" >&2 || true
  exit 1
fi
echo "test: PASS keys assist visible non-focusable typing forwards to main pane"

# ---- Todo 107: live search exit on C-f/C-x prefix, search-local C-w,
# profile-binding precedence, and safe no-op unbound keys with host status
# clearing.
mkdir -p "$DIR/search-cf-steps"
cat >"$DIR/search-cf.txt" <<'EOF'
focus view-0
open-file search.txt 1 1
key C-s
text cat
rawkey 29 down
rawkey 33 down
rawkey 33 up
rawkey 29 up
EOF
run_host search-cf --exit-after-ready --script "$DIR/search-cf.txt" \
  --ppm-step-dir "$DIR/search-cf-steps"
grep -q '^key source=wayland keycode=33 .*ctrl=1 .*token=C-f ' \
  "$DIR/search-cf.out" || {
  echo "test: keys search rawkey C-f token missing" >&2
  grep '^key source=' "$DIR/search-cf.out" >&2 || true
  exit 1
}
grep -q '^info window_event type=apply .*event=\["key","C-f"\]' \
  "$DIR/search-cf.out" || {
  echo "test: keys search C-f was not forwarded to service" >&2
  grep -E 'window_event type=apply|host_search' "$DIR/search-cf.out" >&2 || true
  exit 1
}
if grep -q '^info window_event type=apply .*event=\["command","search-exit"\]' \
  "$DIR/search-cf.out"; then
  echo "test: keys search C-f split exit/forward into two service applies" >&2
  grep -E 'window_event type=apply|host_search' "$DIR/search-cf.out" >&2 || true
  exit 1
fi
grep -q '^info service_surface .* buffer=search\.txt .* point_offset=4 ' \
  "$DIR/search-cf.out" || {
  echo "test: keys search C-f did not exit search and move forward to 4" >&2
  grep -E 'service_surface .*search|host_status' "$DIR/search-cf.out" >&2 || true
  exit 1
}
grep -q '^info host_status text="search forward: cat' \
  "$DIR/search-cf.out" || {
  echo "test: keys search pre-C-f search forward status missing" >&2
  grep '^info host_status ' "$DIR/search-cf.out" >&2 || true
  exit 1
}
if grep '^info host_status ' "$DIR/search-cf.out" | tail -n 1 | grep -q 'search forward:'; then
  echo "test: keys search status still shows search prompt after C-f" >&2
  grep '^info host_status ' "$DIR/search-cf.out" | tail -3 >&2 || true
  exit 1
fi
if cmp -s "$DIR/search-cf-steps/step-03.ppm" \
  "$(find "$DIR/search-cf-steps" -name 'step-*.ppm' | sort | tail -n 1)"; then
  echo "test: keys search C-f exit did not change rendered frame" >&2
  exit 1
fi
echo "test: PASS keys live search C-f exit, forward movement, status clear, PPM"

cat >"$DIR/search-local.txt" <<'EOF'
focus view-0
open-file search.txt 1 1
key C-s
text cat
rawkey 29 down
rawkey 17 down
rawkey 17 up
rawkey 29 up
rawkey 29 down
rawkey 22 down
rawkey 22 up
rawkey 29 up
key A-q
key Escape
EOF
run_host search-local --exit-after-ready --script "$DIR/search-local.txt"
grep -q '^info host_status text="search forward: cat dog' \
  "$DIR/search-local.out" || {
  echo "test: keys search C-w did not add word to query" >&2
  grep -E 'host_status|window_event type=apply.*C-w|search-update' \
    "$DIR/search-local.out" >&2 || true
  exit 1
}
if grep -q 'window_event type=apply .*event=\["key","C-u"\]' "$DIR/search-local.out" ||
   grep -q 'window_event type=apply .*event=\["key","A-q"\]' "$DIR/search-local.out"; then
  echo "test: keys search unbound C-u/A-q leaked a service event" >&2
  grep -E 'window_event type=apply.*(C-u|A-q)' "$DIR/search-local.out" >&2 || true
  exit 1
fi
grep -q '^info service_surface .* buffer=search\.txt .* point_offset=0 ' \
  "$DIR/search-local.out" || {
  echo "test: keys search Escape cancel did not restore origin 0" >&2
  grep -E 'service_surface .*search|host_status' "$DIR/search-local.out" >&2 || true
  exit 1
}
if grep '^info host_status ' "$DIR/search-local.out" | tail -n 1 | grep -q 'search forward:'; then
  echo "test: keys search status still shows search prompt after Escape" >&2
  grep '^info host_status ' "$DIR/search-local.out" | tail -3 >&2 || true
  exit 1
fi
echo "test: PASS keys live search C-w add-word + unbound A-q no-op + Escape cancel"

# Todo 107: search-local printable keys win over profile bindings on both the
# live keyboard path (rawkey x) and text-input path (text x).
cat >"$DIR/search-profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"Search","options":{},"commands":[],"bindings":[{"key":"x","command":"shrug"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$DIR/search-profile.json"
cat >"$DIR/search-profile.txt" <<'EOF'
focus view-0
open-file search.txt 1 1
key C-s
text cat
text x
rawkey 45 down
rawkey 45 up
key Escape
EOF
run_host search-profile --exit-after-ready --script "$DIR/search-profile.txt" \
  --profile-config "$DIR/search-profile.json"
grep -q '^info host_status text="search forward: catxx' \
  "$DIR/search-profile.out" || {
  echo "test: keys search profile-bound printable did not append to query" >&2
  grep -E 'host_status|profile_binding|window_event type=apply' \
    "$DIR/search-profile.out" >&2 || true
  exit 1
}
if grep -q '^info profile_binding key="x"' "$DIR/search-profile.out"; then
  echo "test: keys search profile binding stole search-local printable key" >&2
  grep 'profile_binding' "$DIR/search-profile.out" >&2 || true
  exit 1
fi
echo "test: PASS keys live search printable wins over profile binding (keyboard+text)"

cat >"$DIR/search-cx.txt" <<'EOF'
focus view-0
open-file search.txt 1 1
key C-s
text cat
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 29 down
rawkey 33 down
rawkey 33 up
rawkey 29 up
key Escape
EOF
run_host search-cx --exit-after-ready --script "$DIR/search-cx.txt"
grep -q '^info window_event type=apply .*event=\["command","search-exit"\]' \
  "$DIR/search-cx.out" || {
  echo "test: keys search C-x prefix did not exit search" >&2
  grep -E 'window_event type=apply|host_search|pending_sequence' \
    "$DIR/search-cx.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=open-file .*event=open$' \
  "$DIR/search-cx.out" || {
  echo "test: keys search C-x C-f did not open normal open-file prompt" >&2
  grep -E 'host_prompt|window_event type=apply|pending_sequence' \
    "$DIR/search-cx.out" >&2 || true
  exit 1
}
grep -q '^info service_surface .* buffer=search\.txt .* point_offset=3 ' \
  "$DIR/search-cx.out" || {
  echo "test: keys search C-x prefix did not keep match point 3" >&2
  grep -E 'service_surface .*search|host_status' "$DIR/search-cx.out" >&2 || true
  exit 1
}
if grep '^info host_status ' "$DIR/search-cx.out" | tail -n 1 | grep -q 'search forward:'; then
  echo "test: keys search status still shows search prompt after C-x prefix" >&2
  grep '^info host_status ' "$DIR/search-cx.out" | tail -3 >&2 || true
  exit 1
fi
echo "test: PASS keys live search C-x prefix exits, keeps match point, routes C-x C-f"

cat >"$DIR/search-cxs.txt" <<'EOF'
focus view-0
open-file search.txt 1 1
key C-s
text cat
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 29 down
rawkey 31 down
rawkey 31 up
rawkey 29 up
EOF
run_host search-cxs --exit-after-ready --script "$DIR/search-cxs.txt"
grep -q '^info window_event type=apply .*event=\["command","search-exit"\]' \
  "$DIR/search-cxs.out" || {
  echo "test: keys search C-x C-s did not exit search" >&2
  grep -E 'window_event type=apply|host_search|pending_sequence' \
    "$DIR/search-cxs.out" >&2 || true
  exit 1
}
grep -q '^info host_save_action source=key action=request .*path="search\.txt" .*ok=1' \
  "$DIR/search-cxs.out" || {
  echo "test: keys search C-x C-s did not run normal save" >&2
  grep -E 'host_save_action|window_event type=apply|pending_sequence' \
    "$DIR/search-cxs.out" >&2 || true
  exit 1
}
grep -q '^info service_surface .* buffer=search\.txt .* point_offset=3 ' \
  "$DIR/search-cxs.out" || {
  echo "test: keys search C-x C-s did not keep match point 3" >&2
  grep -E 'service_surface .*search|host_status' "$DIR/search-cxs.out" >&2 || true
  exit 1
}
if grep '^info host_status ' "$DIR/search-cxs.out" | tail -n 1 | grep -q 'search forward:'; then
  echo "test: keys search status still shows search prompt after C-x C-s" >&2
  grep '^info host_status ' "$DIR/search-cxs.out" | tail -3 >&2 || true
  exit 1
fi
echo "test: PASS keys live search C-x C-s exits, keeps match point, saves normally"

# ---- Real function keys (F1-F24): live rawkey tokenization, profile bindings,
# C-/A-/C-A- chords, repeat suppression, pending-prefix empty-key resolution,
# script key equivalence and C-h k describe-key capture across surfaces.
if [ ! -x "$SCRIPT_DIR/build/ppm-check" ]; then
  make -C "$SCRIPT_DIR" build/ppm-check >/dev/null
fi
cat >"$DIR/fn-profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"FnKeys","options":{},"commands":[],"bindings":[{"key":"F8","command":"shell command in buffer"},{"key":"F1","command":"shrug"},{"key":"F12","command":"shrug"},{"key":"F13","command":"shrug"},{"key":"F24","command":"shrug"},{"key":"C-F8","command":"shrug"},{"key":"A-F8","command":"shrug"},{"key":"C-A-F8","command":"shrug"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$DIR/fn-profile.json"
mkdir -p "$DIR/fn-steps"
cat >"$DIR/fn-live.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 66 down
repeat-status
repeat-tick
rawkey 66 up
repeat-status
repeat-tick
key Escape
key F8
key Escape
rawkey 29 down
rawkey 66 down
rawkey 66 up
rawkey 29 up
rawkey 56 down
rawkey 66 down
rawkey 66 up
rawkey 56 up
rawkey 29 down
rawkey 56 down
rawkey 66 down
rawkey 66 up
rawkey 56 up
rawkey 29 up
rawkey 59 down
rawkey 59 up
rawkey 88 down
rawkey 88 up
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 66 down
rawkey 66 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 66 down
rawkey 66 up
rawkey 29 down
rawkey 46 down
rawkey 46 up
rawkey 29 up
rawkey 66 down
rawkey 66 up
rawkey 56 down
rawkey 34 down
rawkey 34 up
rawkey 56 up
rawkey 66 down
rawkey 66 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 66 down
rawkey 66 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 60 down
rawkey 60 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
key C-g
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
key Escape
focus view-0
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 66 down
rawkey 66 up
focus ses_main
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 66 down
rawkey 66 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 29 down
rawkey 66 down
rawkey 66 up
rawkey 29 up
describe-key open
describe-key key F8
describe-key open
describe-key key F2
describe-key open
describe-key key f8
EOF
run_host fn-live --exit-after-ready --script "$DIR/fn-live.txt" \
  --profile-config "$DIR/fn-profile.json" \
  --ppm-step-dir "$DIR/fn-steps" --ppm "$DIR/fn-live.ppm"
grep -q '^info profile_config loaded=1 profile=FnKeys places=0 roots=0 commands=0 bindings=8 warnings=0 font_size_applied=0$' \
  "$DIR/fn-live.out" || {
  echo "test: keys function-key profile config summary missing" >&2
  grep 'profile_config' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 keysym_name=F8 text=(none) state=pressed repeat=0 composing=0 ctrl=0 alt=0 shift=0 token=F8 modifier=0 pending=(none)$' \
  "$DIR/fn-live.out" || {
  echo "test: keys rawkey F8 did not tokenize F8" >&2
  grep '^key source=' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 keysym_name=F8 .* state=pressed .* ctrl=1 alt=0 shift=0 token=C-F8 ' \
  "$DIR/fn-live.out" || {
  echo "test: keys rawkey Ctrl+F8 did not tokenize C-F8" >&2
  grep '^key source=' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 keysym_name=F8 .* state=pressed .* ctrl=0 alt=1 shift=0 token=A-F8 ' \
  "$DIR/fn-live.out" || {
  echo "test: keys rawkey Alt+F8 did not tokenize A-F8" >&2
  grep '^key source=' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 .* state=pressed .* ctrl=1 alt=1 shift=0 token=C-A-F8 ' \
  "$DIR/fn-live.out" || {
  echo "test: keys rawkey Ctrl+Alt+F8 did not tokenize C-A-F8" >&2
  grep '^key source=' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=59 keysym_name=F1 .* token=F1 ' "$DIR/fn-live.out" || {
  echo "test: keys rawkey F1 did not tokenize F1" >&2
  grep '^key source=' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=88 keysym_name=F12 .* token=F12 ' "$DIR/fn-live.out" || {
  echo "test: keys rawkey F12 did not tokenize F12" >&2
  grep '^key source=' "$DIR/fn-live.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info profile_binding key="F8" command="shell command in buffer" source=key$' "$DIR/fn-live.out" || true)" -eq 2 ] || {
  echo "test: keys F8 profile binding rawkey/script dispatch count mismatch" >&2
  grep 'profile_binding' "$DIR/fn-live.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt active=1 kind=shell .* event=open$' "$DIR/fn-live.out" || true)" -eq 2 ] || {
  echo "test: keys F8 shell command prompt open count mismatch" >&2
  grep 'host_prompt active=1 kind=shell' "$DIR/fn-live.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_command kind=execute command="shell command in buffer" source=key context=service ok=1 result=ok ' "$DIR/fn-live.out" || true)" -eq 2 ] || {
  echo "test: keys F8 shell command dispatch count mismatch" >&2
  grep 'host_command.*shell command in buffer' "$DIR/fn-live.out" >&2 || true
  exit 1
}
for fn_key in C-F8 A-F8 C-A-F8 F1 F12; do
  grep -q "^info profile_binding key=\"$fn_key\" command=\"shrug\" source=key$" \
    "$DIR/fn-live.out" || {
    echo "test: keys profile binding $fn_key -> shrug missing" >&2
    grep 'profile_binding' "$DIR/fn-live.out" >&2 || true
    exit 1
  }
done
if grep -q '^key .*repeat=1' "$DIR/fn-live.out" ||
   grep -q '^info key_repeat_state armed=1' "$DIR/fn-live.out" ||
   grep -q '^info key_repeat_tick .*fired=1' "$DIR/fn-live.out"; then
  echo "test: keys function key armed/emitted synthetic repeat" >&2
  grep -E '^info key_repeat_state|^key .*repeat=1|^info key_repeat_tick' \
    "$DIR/fn-live.out" >&2 || true
  exit 1
fi
[ "$(grep -c '^info key_repeat_tick source=script fired=0 key=0 keysym_name=(none) reason=no_key$' "$DIR/fn-live.out" || true)" -eq 2 ] || {
  echo "test: keys function-key repeat tick suppression count mismatch" >&2
  grep '^info key_repeat_tick' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-x F8" source=key context=service surface=editable mode=editable reason=no_command$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-x + F8 did not resolve/empty-key" >&2
  grep -E 'pending_sequence|host_key_empty|host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-h F8" source=key context=service surface=editable mode=editable reason=no_command$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-h + F8 did not resolve/empty-key" >&2
  grep -E 'pending_sequence|host_key_empty|host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=clear seq="C-x" context=service reason=resolved$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-x + F8 left prefix wedged" >&2
  grep -E 'pending_sequence|core pending' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=clear seq="C-h" context=service reason=resolved$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-h + F8 left prefix wedged" >&2
  grep -E 'pending_sequence|core pending' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_shrug source=key seq="C-x F8" context=service surface=editable mode=editable ' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-x + F8 did not shrug" >&2
  grep 'host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_shrug source=key seq="C-h F8" context=service surface=editable mode=editable ' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-h + F8 did not shrug" >&2
  grep 'host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-c F8" source=key context=service surface=editable mode=editable reason=no_command$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-c + F8 did not resolve/empty-key" >&2
  grep -E 'pending_sequence|host_key_empty|host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="A-g F8" source=key context=service surface=editable mode=editable reason=no_command$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending A-g + F8 did not resolve/empty-key" >&2
  grep -E 'pending_sequence|host_key_empty|host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=clear seq="C-c" context=service reason=resolved$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-c + F8 left prefix wedged" >&2
  grep -E 'pending_sequence|core pending' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=clear seq="A-g" context=service reason=resolved$' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending A-g + F8 left prefix wedged" >&2
  grep -E 'pending_sequence|core pending' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_shrug source=key seq="C-c F8" context=service surface=editable mode=editable ' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending C-c + F8 did not shrug" >&2
  grep 'host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info host_shrug source=key seq="A-g F8" context=service surface=editable mode=editable ' \
  "$DIR/fn-live.out" || {
  echo "test: keys pending A-g + F8 did not shrug" >&2
  grep 'host_shrug' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="F8" command="shell command in buffer" desc="Prompt for a shell command and run it in a buffer" context="service" mode=editable found=1$' \
  "$DIR/fn-live.out" || {
  echo "test: keys C-h k live F8 editable did not describe binding" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="F2" command="" desc="" context="service" mode=editable found=0$' \
  "$DIR/fn-live.out" || {
  echo "test: keys C-h k live F2 editable did not report unbound" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="F8" command="shell command in buffer" .* context="service" mode=dir found=1$' \
  "$DIR/fn-live.out" || {
  echo "test: keys C-h k live F8 Dir did not describe binding" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info describe_key key="F8" command="shell command in buffer" .* context="service" mode=code found=1$' "$DIR/fn-live.out" || true)" -eq 2 ] || {
  echo "test: keys C-h k live/script F8 Code describe count mismatch" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="C-F8" command="shrug" desc="Show the shrug in the status line" context="service" mode=code found=1$' \
  "$DIR/fn-live.out" || {
  echo "test: keys C-h k live chord C-F8 Code did not describe binding" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="F2" command="" desc="" context="service" mode=code found=0$' \
  "$DIR/fn-live.out" || {
  echo "test: keys describe-key key F2 Code did not report unbound" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="f8" command="" desc="" context="service" mode=code found=0$' \
  "$DIR/fn-live.out" || {
  echo "test: keys lowercase f8 was silently aliased to F8" >&2
  grep 'describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q 'host_status text="Help: Describe Key  F8 -> shell command in buffer"' \
  "$DIR/fn-live.out" || {
  echo "test: keys describe-key bound status line missing" >&2
  grep 'host_status.*describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
grep -q 'host_status text="Help: Describe Key  F2 -> unbound"' \
  "$DIR/fn-live.out" || {
  echo "test: keys describe-key unbound status line missing" >&2
  grep 'host_status.*describe_key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
if grep -q '\[describe_key:' "$DIR/fn-live.out"; then
  echo "test: keys duplicate describe-key echo suffix present" >&2
  grep '\[describe_key:' "$DIR/fn-live.out" >&2 || true
  exit 1
fi
[ "$(grep -c '^info host_prompt active=1 kind=describe-key .* event=cancel$' "$DIR/fn-live.out" || true)" -eq 2 ] || {
  echo "test: keys describe-key live C-g/Escape cancel count mismatch" >&2
  grep 'host_prompt active=1 kind=describe-key' "$DIR/fn-live.out" >&2 || true
  exit 1
}
"$SCRIPT_DIR/build/ppm-check" ink "$DIR/fn-live.ppm" 800 400 100
"$SCRIPT_DIR/build/ppm-check" ink "$DIR/fn-steps/step-03.ppm" 800 400 100
"$SCRIPT_DIR/build/ppm-check" ink "$DIR/fn-steps/step-09.ppm" 800 400 100
if cmp -s "$DIR/fn-steps/step-03.ppm" "$DIR/fn-steps/step-09.ppm"; then
  echo "test: keys F8 shell prompt open/cancel did not change rendered frame" >&2
  exit 1
fi
echo "test: PASS keys live F1-F24 tokens/profile bindings/chords/repeat/pending/describe-key"

# F13-F24 evdev keycodes are media/XF86 in the stock us layout; run this
# focused boundary pass with a test-only xkb extra symbols/inet override so
# live rawkey keycodes 183..194 still exercise the XKB_KEY_F13..F24 path.
XKB_FN_EXTRA="$DIR/xkb-fkeys"
mkdir -p "$XKB_FN_EXTRA/symbols"
if [ ! -f /usr/share/X11/xkb/symbols/inet ]; then
  echo "test: keys missing system symbols/inet for F13-F24 boundary run" >&2
  exit 1
fi
awk '
/xkb_symbols "evdev"/ { in_evdev=1; print; next }
in_evdev && /<FK1[3-9]>|<FK2[0-4]>/ { next }
in_evdev && /^};/ {
  print "    key <FK13> { [ F13 ] };"
  print "    key <FK14> { [ F14 ] };"
  print "    key <FK15> { [ F15 ] };"
  print "    key <FK16> { [ F16 ] };"
  print "    key <FK17> { [ F17 ] };"
  print "    key <FK18> { [ F18 ] };"
  print "    key <FK19> { [ F19 ] };"
  print "    key <FK20> { [ F20 ] };"
  print "    key <FK21> { [ F21 ] };"
  print "    key <FK22> { [ F22 ] };"
  print "    key <FK23> { [ F23 ] };"
  print "    key <FK24> { [ F24 ] };"
  print
  in_evdev=0
  next
}
{ print }
' /usr/share/X11/xkb/symbols/inet >"$XKB_FN_EXTRA/symbols/inet"
cat >"$DIR/fn-boundary.txt" <<'EOF'
focus view-0
open-file a.txt 1 1
rawkey 59 down
rawkey 59 up
rawkey 66 down
rawkey 66 up
key Escape
rawkey 88 down
rawkey 88 up
rawkey 183 down
rawkey 183 up
rawkey 194 down
rawkey 194 up
EOF
(
  export XKB_CONFIG_EXTRA_PATH="$XKB_FN_EXTRA"
  run_host fn-boundary --exit-after-ready --script "$DIR/fn-boundary.txt" \
    --profile-config "$DIR/fn-profile.json"
)
grep -q '^key source=wayland keycode=59 keysym_name=F1 .* token=F1 ' "$DIR/fn-boundary.out" || {
  echo "test: keys boundary rawkey F1 token missing" >&2
  grep '^key source=' "$DIR/fn-boundary.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 keysym_name=F8 .* token=F8 ' "$DIR/fn-boundary.out" || {
  echo "test: keys boundary rawkey F8 token missing" >&2
  grep '^key source=' "$DIR/fn-boundary.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=88 keysym_name=F12 .* token=F12 ' "$DIR/fn-boundary.out" || {
  echo "test: keys boundary rawkey F12 token missing" >&2
  grep '^key source=' "$DIR/fn-boundary.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=183 keysym_name=F13 .* token=F13 ' "$DIR/fn-boundary.out" || {
  echo "test: keys boundary rawkey F13 token missing" >&2
  grep '^key source=' "$DIR/fn-boundary.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=194 keysym_name=F24 .* token=F24 ' "$DIR/fn-boundary.out" || {
  echo "test: keys boundary rawkey F24 token missing" >&2
  grep '^key source=' "$DIR/fn-boundary.out" >&2 || true
  exit 1
}
for fn_key in F1 F8 F12 F13 F24; do
  grep -q "^info profile_binding key=\"$fn_key\" command=\"\(shrug\|shell command in buffer\)\" source=key$" \
    "$DIR/fn-boundary.out" || {
    echo "test: keys boundary profile binding $fn_key missing" >&2
    grep 'profile_binding' "$DIR/fn-boundary.out" >&2 || true
    exit 1
  }
done
echo "test: PASS keys live F1/F8/F12/F13/F24 evdev boundary tokens + bindings"

# ---- Live rawkey C-u universal argument open-file at point (todo 159).
cat >"$DIR/cu-open.txt" <<EOF
open-file cu-source.txt 1 1
point 10
rawkey 29 down
rawkey 22 down
rawkey 22 up
rawkey 29 up
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 29 up
rawkey 29 down
rawkey 33 down
rawkey 33 up
rawkey 29 up
key Enter
EOF
run_host cu-open --exit-after-ready --script "$DIR/cu-open.txt"
grep -q '^info host_universal action=press arg=4 chain=1 source=key ' "$DIR/cu-open.out" || {
  echo "test: keys live C-u universal press missing" >&2
  grep -E 'host_universal|key source=|pending_sequence' "$DIR/cu-open.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=show seq="C-u" context=service reason=prefix$' "$DIR/cu-open.out" || {
  echo "test: keys live C-u pending show missing" >&2
  exit 1
}
grep -q '^info host_open_at_point event=detect source=key arg=4 found=1 protocol=file placeholder=1 .* reason=ok ' "$DIR/cu-open.out" || {
  echo "test: keys live C-u C-x C-f at-point detect missing" >&2
  grep -E 'host_open_at_point|host_prompt_open|key source=' "$DIR/cu-open.out" | tail -20 >&2 || true
  exit 1
}
grep -q "op=open-file .*\"path\":\"$WORK/plain.txt\",\"replace\":true" "$DIR/cu-open.out" || {
  echo "test: keys live C-u Enter did not open plain.txt" >&2
  grep 'window_request' "$DIR/cu-open.out" | tail -10 >&2 || true
  exit 1
}
echo "test: PASS keys live C-u C-x C-f open-file at-point"
# ---- Live rawkey Alt+Shift+4 (A-$) spell check at point + describe-key.
cat >"$DIR/spell-keys.txt" <<'EOF'
open-file spell-keys.txt 1 1
rawkey 56 down
rawkey 42 down
rawkey 5 down
rawkey 5 up
rawkey 42 up
rawkey 56 up
describe-key open
describe-key key A-$
describe-key close
EOF
TRICH_SPELL_SYNC=1 run_host spell-keys --exit-after-ready \
  --script "$DIR/spell-keys.txt"
grep -q '^key source=wayland keycode=5 .*alt=1 shift=1 .*token=A-\$ ' \
  "$DIR/spell-keys.out" || {
  echo "test: keys live Alt+Shift+4 did not tokenize A-$" >&2
  grep '^key source=' "$DIR/spell-keys.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="spell check word at point" source=key context=service ok=1 result=ok ' \
  "$DIR/spell-keys.out" || {
  echo "test: keys live A-$ did not dispatch spell check word at point" >&2
  grep -E 'host_command|spell_check' "$DIR/spell-keys.out" >&2 || true
  exit 1
}
grep -q '^info spell_check mode=at-point surface=editable context=service result=ok status=ok word_len=5 .*no_raw_word=1 source=key$' \
  "$DIR/spell-keys.out" || {
  echo "test: keys live A-$ spell_check log missing OK" >&2
  grep 'spell_check' "$DIR/spell-keys.out" >&2 || true
  exit 1
}
grep -q '^info host_say source=spell .* text="OK"$' "$DIR/spell-keys.out" || {
  echo "test: keys live A-$ spell say OK missing" >&2
  grep 'host_say' "$DIR/spell-keys.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="A-\$" command="spell check word at point" desc="Check spelling of the word at point" context="service" mode=[a-z]* found=1$' \
  "$DIR/spell-keys.out" || {
  echo "test: keys describe-key A-$ missing" >&2
  grep 'describe_key key=' "$DIR/spell-keys.out" >&2 || true
  exit 1
}
echo "test: PASS keys live A-$ spell check word at point + describe-key"

# Token and absolute path non-leak across logs.
for f in "$DIR"/*.out "$DIR"/*.err "$DIR"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$TOKEN_VALUE" "$f"; then
    echo "test: keys capability token leaked into $f" >&2
    exit 1
  fi
  if grep -Fq '@home' "$f" || grep -Fq '@samples' "$f"; then
    echo "test: keys legacy @ alias surfaced into $f" >&2
    grep -E '@home|@samples' "$f" >&2 || true
    exit 1
  fi
done

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: keys service died" >&2
  exit 1
}
cat >"$DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  --session ses_keys_quit <"$DIR/quit.jsonl" >"$DIR/quit.out" 2>"$DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: keys service quit rc=$rc" >&2; exit 1; }
echo "test: PASS host live xkb key-event path (C-x A-b variants + regressions)"
