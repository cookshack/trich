#!/bin/sh
# weight: 5500 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 174. Cancelled exit/restart guard then C-x k close-buffer prompt state
# isolation (todo 146): cancelling quit-busy/quit-unsaved (key and pointer
# cancel paths, prompt replacement, C-x k while a quit prompt is active) fully
# clears quit-guard prompt/message/list/restart/source/keyseq state. A later
# C-x k closes clean buffers directly and on a dirty active target opens only
# the single-buffer close-buffer prompt ("Save buffer before closing?"), never
# the multi-buffer quit prompt/list. Covers multi-dirty isolation, only-active
# dirty, clean direct close, y save-success-only, n discard-only, save failure
# staying open dirty, pointer cancel/no/yes, restart/quit-busy origin
# sequences, PPM frames and capability-token non-leak.

QH_ROOT="$TMP/cq"
mkdir -p "$QH_ROOT"
EMPTY_FIXTURE="$QH_ROOT/empty.events.jsonl"
printf '{"type":"server.connected","data":{}}\n' >"$EMPTY_FIXTURE"
BUSY_FIXTURE="$QH_ROOT/busy-two.events.jsonl"
cat >"$BUSY_FIXTURE" <<'EOF'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_one","title":"Fix parser","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_one"}}
{"type":"session.created","data":{"sessionID":"ses_two","title":"Scan tests","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_two"}}
EOF
: >"$QH_ROOT/tokens"

fail() {
  echo "test: cqclose $*" >&2
  exit 1
}

qh_start() {
  QH_NAME=$1
  fixture=$2
  QH_DIR="$QH_ROOT/$QH_NAME"
  QH_WORK="$QH_DIR/work"
  QH_RUNTIME="$QH_DIR/runtime"
  QH_SOCK="$QH_RUNTIME/context.sock"
  QH_TOKEN="$QH_RUNTIME/token"
  QH_STEPS="$QH_DIR/steps"
  mkdir -p "$QH_RUNTIME" "$QH_WORK" "$QH_STEPS"
  chmod 700 "$QH_RUNTIME"
  "$GO_WRAPPER" --service socket --runtime-dir "$QH_RUNTIME" \
    --work "$QH_WORK" --context-id "ctx-cq-$QH_NAME" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 --opencode-fixture "$fixture" \
    >"$QH_DIR/svc.out" 2>"$QH_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$QH_SOCK" ] && [ "$i" -lt 120 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      cat "$QH_DIR/svc.err" >&2 || true
      fail "$QH_NAME service exited before socket"
    fi
    sleep 0.03
    i=$((i + 1))
  done
  [ -S "$QH_SOCK" ] || {
    cat "$QH_DIR/svc.err" >&2 || true
    fail "$QH_NAME service socket missing"
  }
  QH_TOKEN_VALUE=$(cat "$QH_TOKEN")
  printf '%s\n' "$QH_TOKEN_VALUE" >>"$QH_ROOT/tokens"
}

qh_stop() {
  name=$QH_NAME
  printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' \
    >"$QH_DIR/quit.jsonl"
  node "$AGENT_CLI" --socket "$QH_SOCK" --token-file "$QH_TOKEN" \
    --role command --session "ses_cq_quit_$name" <"$QH_DIR/quit.jsonl" \
    >"$QH_DIR/quit.out" 2>"$QH_DIR/quit.err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || {
    cat "$QH_DIR/quit.out" "$QH_DIR/quit.err" >&2 || true
    fail "$name service quit exit $rc"
  }
  [ ! -e "$QH_SOCK" ] || fail "$name socket not removed on quit"
  [ ! -e "$QH_TOKEN" ] || fail "$name token not removed on quit"
}

qh_host() {
  host_name=$1
  script_file=$2
  shift 2
  QH_OUT="$QH_DIR/$host_name.out"
  QH_ERR="$QH_DIR/$host_name.err"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$QH_SOCK" --token-file "$QH_TOKEN" --role edit \
    --exit-after-ready --script "$script_file" --width 800 --height 400 \
    "$@" >"$QH_OUT" 2>"$QH_ERR"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: cqclose $QH_NAME/$host_name host exit $rc" >&2
    cat "$QH_OUT" "$QH_ERR" >&2 || true
    fail "$QH_NAME/$host_name host exit mismatch"
  }
  grep -q '^stage ready ' "$QH_ERR" || {
    cat "$QH_ERR" >&2 || true
    fail "$QH_NAME/$host_name missing ready stage"
  }
}

qh_grep() {
  file=$1
  pat=$2
  desc=$3
  grep -q -- "$pat" "$file" || {
    echo "test: cqclose $desc missing pattern $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_prompt_dialog_list|host_prompt_result|host_close_buffer|host_exit|host_restart|host_yell|window_request|host_command |script_step|describe_key_prompt)' "$file" >&2 | tail -160 || true
    fail "$desc"
  }
}

qh_fixed() {
  file=$1
  pat=$2
  desc=$3
  grep -Fq -- "$pat" "$file" || {
    echo "test: cqclose $desc missing literal $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_result|host_close_buffer|host_exit|host_restart|host_yell|window_request)' "$file" >&2 | tail -160 || true
    fail "$desc"
  }
}

qh_count() {
  file=$1
  pat=$2
  want=$3
  desc=$4
  got=$(grep -c -- "$pat" "$file" || true)
  [ "$got" -eq "$want" ] || {
    echo "test: cqclose $desc count $got != $want for $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_prompt_dialog_list|host_prompt_result|host_close_buffer|host_exit|host_restart|host_yell|window_request|host_command |script_step)' "$file" >&2 | tail -180 || true
    fail "$desc"
  }
}

qh_no() {
  file=$1
  pat=$2
  desc=$3
  if grep -Eq -- "$pat" "$file"; then
    echo "test: cqclose $desc unexpected pattern $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_prompt_dialog_list|host_prompt_result|host_close_buffer|host_exit|host_restart|host_yell|window_request)' "$file" >&2 | tail -160 || true
    fail "$desc"
  fi
}

qh_close_isolated() {
  file=$1
  desc=$2
  if grep -E '^info (host_prompt active=1 kind=close-buffer|host_prompt_result kind=close-buffer|host_prompt_dialog active=1 kind=close-buffer|host_close_buffer)' "$file" |
      grep -Ev '^info host_close_buffer .* view=prompt .* code=closed_prompt ' |
      grep -Eq 'Save these files|restart=1|quit-unsaved|quit-busy|items=|list="'; then
    echo "test: cqclose $desc close-buffer inherited quit wording/list/restart state" >&2
    grep -E '^info (host_prompt active=1 kind=close-buffer|host_prompt_result kind=close-buffer|host_close_buffer .*view=view-|host_prompt_dialog active=1 kind=close-buffer)' "$file" >&2 || true
    fail "$desc"
  fi
  qh_no "$file" '^info host_prompt_dialog_list active=1 kind=close-buffer' "$desc close-buffer dialog list"
}

# ---- A. Two dirty buffers; Escape cancels quit prompt; C-x k opens only the
#         single-buffer close-buffer prompt. Cancel close via c/C-g/Esc, then y
#         saves only active a.txt and closes it; n discards only b.txt.
mkdir -p "$QH_ROOT/key-cancel/work"
printf 'alpha\n' >"$QH_ROOT/key-cancel/work/a.txt"
printf 'beta\n' >"$QH_ROOT/key-cancel/work/b.txt"
qh_start key-cancel "$EMPTY_FIXTURE"
cat >"$QH_DIR/key-cancel.txt" <<'EOF'
open-file a.txt 1 1
text A-
open-file b.txt 1 1
text B-
focus a.txt
key C-x
key C-c
key Escape
key C-x
key k
key c
key C-x
key k
key C-g
key C-x
key k
key Escape
key C-x
key k
key y
focus b.txt
key C-x
key k
key n
EOF
qh_host key-cancel "$QH_DIR/key-cancel.txt" \
  --ppm-step-dir "$QH_STEPS" --ppm "$QH_DIR/key-cancel.ppm"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=2 shown=2 truncated=0 message="Save these files before quitting?" list="a.txt | b.txt"' "A cancelled quit prompt open"
qh_grep "$QH_OUT" '^info host_prompt_dialog_list active=1 kind=quit-unsaved items=2 shown=2 list_lines=2 truncated=0 selected=yes selection=0$' "A quit dialog list"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "A quit Escape cancel"
qh_fixed "$QH_OUT" 'info host_prompt active=1 kind=close-buffer target=a.txt session= text="" event=open' "A close-buffer prompt open"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=prompt choice=none ok=1 result=awaiting_choice view=view-[0-9]* path="a.txt" no_mutation=1$' "A close-buffer prompt result"
qh_grep "$QH_OUT" '^info host_close_buffer phase=prompt source=key action=prompt choice= view=view-[0-9]* path="a.txt" ok=1 response_ok=0 code= .*no_mutation=1$' "A close-buffer prompt close log"
qh_grep "$QH_OUT" '^info host_prompt_dialog active=1 kind=close-buffer .*bold=1 .*selected=yes selection=0 .*key_hints=y/n/c source=render$' "A close-buffer inline dialog"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=cancel choice=no ok=1 result=cancel no_mutation=1' "A close-buffer cancel results"
qh_count "$QH_OUT" '^info host_quit action=open kind=quit-unsaved ' 1 "A only original quit prompt opened"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a\.txt .*event=open$' 4 "A single-target a.txt close prompts"
qh_count "$QH_OUT" '^info host_prompt_result kind=close-buffer action=cancel choice=no ok=1 result=cancel no_mutation=1' 3 "A close cancel c/C-g/Esc count"
qh_count "$QH_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=yes ok=1 result=save_close' 1 "A close y save_close count"
qh_count "$QH_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=no ok=1 result=discard' 1 "A close n discard count"
qh_count "$QH_OUT" 'window_request .*op=save ' 1 "A only one save request (active a)"
qh_no "$QH_OUT" 'window_request .*op=save-all' "A cancelled quit/close must not save-all"
qh_grep "$QH_OUT" '^info service_surface .*buffer=b.txt .*modified=1 ' "A other dirty b remains modified before n"
[ "$(cat "$QH_WORK/a.txt")" = "A-alpha" ] || fail "A y did not save only active a.txt"
[ "$(cat "$QH_WORK/b.txt")" = "beta" ] || fail "A n changed non-target b.txt"
qh_close_isolated "$QH_OUT" "A"
check_ppm_ink "$QH_DIR/key-cancel.ppm" 800 400 100
for step in 07 08 10; do
  check_ppm_ink "$QH_STEPS/step-$step.ppm" 800 400 100
done
if cmp -s "$QH_STEPS/step-07.ppm" "$QH_STEPS/step-08.ppm"; then
  fail "A cancelled quit prompt did not change PPM frame"
fi
if cmp -s "$QH_STEPS/step-08.ppm" "$QH_STEPS/step-10.ppm"; then
  fail "A close-buffer prompt after cancelled quit did not change PPM frame"
fi
if cmp -s "$QH_STEPS/step-07.ppm" "$QH_STEPS/step-10.ppm"; then
  fail "A quit prompt and single close prompt frames identical"
fi
qh_stop

# ---- B. Clean active buffer after cancelled quit command closes directly with
#         no close-buffer prompt/save; other dirty buffer remains modified.
mkdir -p "$QH_ROOT/clean-close/work"
printf 'clean\n' >"$QH_ROOT/clean-close/work/clean.txt"
printf 'dirtybase\n' >"$QH_ROOT/clean-close/work/dirty.txt"
qh_start clean-close "$EMPTY_FIXTURE"
cat >"$QH_DIR/clean-close.txt" <<'EOF'
open-file dirty.txt 1 1
text D-
open-file clean.txt 1 1
command run quit
key Escape
key C-x
key k
EOF
qh_host clean-close "$QH_DIR/clean-close.txt" --ppm "$QH_DIR/clean-close.ppm"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=direct state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="dirty.txt"' "B dirty quit prompt list"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=direct state=cancelled' "B quit Escape cancel"
qh_grep "$QH_OUT" '^info host_close_buffer phase=close source=key action=direct choice=none view=view-[0-9]* path="clean.txt" ok=1 response_ok=1' "B clean close direct log"
qh_count "$QH_OUT" 'window_request .*op=close-buffer ' 1 "B clean direct close request"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer ' 0 "B clean close must not show close prompt"
qh_no "$QH_OUT" 'window_request .*op=save ' "B clean direct close must not save"
qh_grep "$QH_OUT" '^info service_surface .*buffer=dirty.txt .*modified=1 ' "B dirty buffer remains modified"
check_ppm_ink "$QH_DIR/clean-close.ppm" 800 400 100
qh_close_isolated "$QH_OUT" "B"
qh_stop

# ---- C. Remaining key quit-cancel paths (C-g, c, C) on two dirty buffers leave
#         state isolated for a later C-x k close prompt.
mkdir -p "$QH_ROOT/cancel-paths/work"
printf 'alpha\n' >"$QH_ROOT/cancel-paths/work/a.txt"
printf 'beta\n' >"$QH_ROOT/cancel-paths/work/b.txt"
qh_start cancel-paths "$EMPTY_FIXTURE"
cat >"$QH_DIR/cancel-paths.txt" <<'EOF'
open-file a.txt 1 1
text A-
open-file b.txt 1 1
text B-
focus a.txt
key C-x
key C-c
key C-g
key C-x
key C-c
key c
key C-x
key C-c
key C
key C-x
key k
key Escape
EOF
qh_host cancel-paths "$QH_DIR/cancel-paths.txt"
qh_count "$QH_OUT" '^info host_quit action=open kind=quit-unsaved ' 3 "C three quit prompt opens"
qh_count "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' 3 "C three quit cancels"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a\.txt .*event=open$' 1 "C one close-buffer prompt"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=cancel choice=no ok=1 result=cancel no_mutation=1' "C close Escape cancel"
qh_no "$QH_OUT" 'window_request .*op=(save|close-buffer|save-all) ' "C cancels must not send save/close requests"
qh_no "$QH_OUT" '^info host_exit ' "C cancels must not exit"
[ "$(cat "$QH_WORK/a.txt")" = "alpha" ] || fail "C cancel changed a.txt"
[ "$(cat "$QH_WORK/b.txt")" = "beta" ] || fail "C cancel changed b.txt"
qh_close_isolated "$QH_OUT" "C"
qh_stop

# ---- D. Close y save failure after cancelled quit keeps target open/dirty with
#         yell/no close request; n then discards only that target, b stays dirty.
mkdir -p "$QH_ROOT/save-fail/work"
printf 'ro\n' >"$QH_ROOT/save-fail/work/ro.txt"
chmod 444 "$QH_ROOT/save-fail/work/ro.txt"
printf 'beta\n' >"$QH_ROOT/save-fail/work/b.txt"
qh_start save-fail "$EMPTY_FIXTURE"
cat >"$QH_DIR/save-fail.txt" <<'EOF'
open-file ro.txt 1 1
text RO
open-file b.txt 1 1
text B-
focus ro.txt
key C-x
key C-c
key Escape
key C-x
key k
key y
key C-x
key k
key n
EOF
qh_host save-fail "$QH_DIR/save-fail.txt"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=2 shown=2 truncated=0 message="Save these files before quitting?" list="ro.txt | b.txt"' "D quit list"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled' "D quit cancel"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=ro\.txt .*event=open$' 2 "D two close prompts for ro.txt"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=yes ok=0 result=save_failed response_ok=0 code=event_failed' "D save failure result"
qh_grep "$QH_OUT" '^info host_close_buffer phase=save .*path="ro.txt" ok=0 response_ok=0 code=event_failed .*no_mutation=1' "D save failure close log"
qh_grep "$QH_OUT" '^info host_yell source=service op=save .*code=event_failed' "D save failure yell"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=no ok=1 result=discard' "D n discard after failure"
qh_count "$QH_OUT" 'window_request .*op=save ' 1 "D only failed save request"
qh_count "$QH_OUT" 'window_request .*op=close-buffer ' 1 "D only n close request"
qh_grep "$QH_OUT" '^info service_surface .*buffer=b.txt .*modified=1 ' "D non-target b remains modified"
[ "$(cat "$QH_WORK/ro.txt")" = "ro" ] || fail "D failed save/discard changed ro.txt"
[ "$(cat "$QH_WORK/b.txt")" = "beta" ] || fail "D n changed non-target b.txt"
qh_close_isolated "$QH_OUT" "D"
qh_stop

# ---- E. Restart guard (command) cancelled on two dirty buffers: restart flag/
#         message/source cannot leak into close-buffer prompt; no restart occurs.
mkdir -p "$QH_ROOT/restart-cancel/work"
printf 'alpha\n' >"$QH_ROOT/restart-cancel/work/a.txt"
printf 'beta\n' >"$QH_ROOT/restart-cancel/work/b.txt"
qh_start restart-cancel "$EMPTY_FIXTURE"
cat >"$QH_DIR/restart-cancel.txt" <<'EOF'
open-file a.txt 1 1
text A-
open-file b.txt 1 1
text B-
focus a.txt
command run restart
key Escape
key C-x
key k
key Escape
EOF
qh_host restart-cancel "$QH_DIR/restart-cancel.txt"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=1 source=command state=prompting items=2 shown=2 truncated=0 message="Save these files before restarting?" list="a.txt | b.txt"' "E restart quit prompt"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=1 source=command state=cancelled .*no_mutation=1$' "E restart cancel"
qh_grep "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a.txt session= text="" event=open' "E close prompt target a"
qh_no "$QH_OUT" '^info host_restart ' "E cancelled restart must not restart"
qh_no "$QH_OUT" '^info host_exit ' "E cancelled restart must not exit"
qh_no "$QH_OUT" 'window_request .*op=(save|close-buffer|save-all) ' "E cancel/close-cancel no requests"
qh_close_isolated "$QH_OUT" "E"
qh_stop

# ---- F. Quit command and window-control close cancelled, then C-x k close
#         prompt remains isolated with no exit/requests.
for origin in quit-cmd win-close; do
  mkdir -p "$QH_ROOT/$origin/work"
  printf 'alpha\n' >"$QH_ROOT/$origin/work/a.txt"
  qh_start "$origin" "$EMPTY_FIXTURE"
  if [ "$origin" = quit-cmd ]; then
    cat >"$QH_DIR/$origin.txt" <<'EOF'
open-file a.txt 1 1
text A-
command run quit
key Escape
key C-x
key k
key Escape
EOF
  else
    cat >"$QH_DIR/$origin.txt" <<'EOF'
open-file a.txt 1 1
text A-
click-control close
key Escape
key C-x
key k
key Escape
EOF
  fi
  qh_host "$origin" "$QH_DIR/$origin.txt"
  if [ "$origin" = quit-cmd ]; then
    qh_grep "$QH_OUT" '^info host_quit action=open kind=quit-unsaved choice= restart=0 source=direct state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "$origin quit prompt"
    qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=direct state=cancelled .*no_mutation=1$' "$origin quit cancel"
  else
    qh_grep "$QH_OUT" '^info host_quit action=open kind=quit-unsaved choice= restart=0 source=pointer state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "$origin quit prompt"
    qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=pointer state=cancelled .*no_mutation=1$' "$origin quit cancel"
  fi
  qh_grep "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a.txt session= text="" event=open' "$origin close prompt"
  qh_no "$QH_OUT" '^info host_exit ' "$origin must not exit"
  qh_no "$QH_OUT" 'window_request .*op=(save|close-buffer|save-all) ' "$origin no requests"
  [ "$(cat "$QH_WORK/a.txt")" = "alpha" ] || fail "$origin changed a.txt"
  qh_close_isolated "$QH_OUT" "$origin"
  qh_stop
done

# ---- G. Quit-busy prompt: C-x k while busy prompt active cancels that prompt
#         only (no quit/close/dirty prompt/request); later C-x k shows single
#         close prompt for active dirty target.
mkdir -p "$QH_ROOT/busy-cxk/work"
printf 'alpha\n' >"$QH_ROOT/busy-cxk/work/a.txt"
qh_start busy-cxk "$BUSY_FIXTURE"
cat >"$QH_DIR/busy-cxk.txt" <<'EOF'
open-file a.txt 1 1
text A-
key C-x
key C-c
key C-x
key k
key C-x
key k
key Escape
EOF
qh_host busy-cxk "$QH_DIR/busy-cxk.txt"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-busy choice= restart=0 source=key state=prompting items=2 shown=2 truncated=0 message="2 agents are busy. Quit anyway?" list="Fix parser (build) | Scan tests (explore)"' "G busy quit prompt"
qh_grep "$QH_OUT" '^info host_close_buffer phase=close source=key action=close choice=none view=prompt path="quit-busy" ok=1 response_ok=1 code=closed_prompt' "G C-x k cancels busy prompt"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-busy choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "G busy cancel"
qh_count "$QH_OUT" '^info host_quit action=open kind=quit-unsaved ' 0 "G C-x k busy cancel must not open dirty prompt"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a\.txt .*event=open$' 1 "G later C-x k single close prompt"
qh_no "$QH_OUT" 'window_request .*op=(save|close-buffer|save-all) ' "G prompts cancelled; no requests"
qh_no "$QH_OUT" '^info host_exit ' "G no exit"
qh_close_isolated "$QH_OUT" "G"
qh_stop

# ---- H. Quit-busy yes -> restart dirty prompt -> cancel -> C-x k single close
#         prompt; restart flag/message cannot leak and no restart happens.
mkdir -p "$QH_ROOT/busy-restart/work"
printf 'alpha\n' >"$QH_ROOT/busy-restart/work/a.txt"
qh_start busy-restart "$BUSY_FIXTURE"
cat >"$QH_DIR/busy-restart.txt" <<'EOF'
open-file a.txt 1 1
text A-
command run restart
key y
key Escape
key C-x
key k
key Escape
EOF
qh_host busy-restart "$QH_DIR/busy-restart.txt"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-busy choice= restart=1 source=command state=prompting items=2 shown=2 truncated=0 message="2 agents are busy. Restart anyway?" list="Fix parser (build) | Scan tests (explore)"' "H busy restart prompt"
qh_grep "$QH_OUT" '^info host_quit action=proceed kind=quit-busy choice=yes restart=1 source=command state=checking_files' "H busy proceed"
qh_fixed "$QH_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=1 source=command state=prompting items=1 shown=1 truncated=0 message="Save these files before restarting?" list="a.txt"' "H dirty restart prompt"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=1 source=command state=cancelled .*no_mutation=1$' "H dirty restart cancel"
qh_grep "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a.txt session= text="" event=open' "H close prompt target a"
qh_no "$QH_OUT" '^info host_restart ' "H cancelled restart must not restart"
qh_no "$QH_OUT" '^info host_exit ' "H must not exit"
qh_no "$QH_OUT" 'window_request .*op=(save|close-buffer|save-all) ' "H cancelled prompts no requests"
qh_close_isolated "$QH_OUT" "H"
qh_stop

# ---- I. C-x k while quit-unsaved active cancels prompt only; quit-prompt
#         replacement via C-h k clear also isolates state; later C-x k close
#         prompt targets single active dirty a.txt.
mkdir -p "$QH_ROOT/quit-cxk/work"
printf 'alpha\n' >"$QH_ROOT/quit-cxk/work/a.txt"
printf 'beta\n' >"$QH_ROOT/quit-cxk/work/b.txt"
qh_start quit-cxk "$EMPTY_FIXTURE"
cat >"$QH_DIR/quit-cxk.txt" <<'EOF'
open-file a.txt 1 1
text A-
open-file b.txt 1 1
text B-
focus a.txt
key C-x
key C-c
key C-x
key k
key C-x
key C-c
key C-h
key k
key Escape
key C-x
key k
key Escape
EOF
qh_host quit-cxk "$QH_DIR/quit-cxk.txt"
qh_count "$QH_OUT" '^info host_quit action=open kind=quit-unsaved ' 2 "I two quit prompt opens"
qh_grep "$QH_OUT" '^info host_close_buffer phase=close source=key action=close choice=none view=prompt path="quit-unsaved" ok=1 response_ok=1 code=closed_prompt' "I C-x k cancels quit prompt only"
qh_count "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' 2 "I quit cancel via C-x k and C-h k"
qh_grep "$QH_OUT" '^info describe_key_prompt active=1 .*event=open$' "I C-h k replacement prompt opened"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer target=a\.txt .*event=open$' 1 "I single close prompt target a"
qh_no "$QH_OUT" 'window_request .*op=(save|close-buffer|save-all) ' "I cancelled prompts no requests"
qh_no "$QH_OUT" '^info host_exit ' "I no exit"
[ "$(cat "$QH_WORK/a.txt")" = "alpha" ] || fail "I cancel changed a.txt"
qh_close_isolated "$QH_OUT" "I"
qh_stop

# ---- J. Pointer cancel on quit-unsaved and close-buffer prompts, pointer no
#         discards only active a, pointer yes saves only active b then closes.
qh_start pointer "$EMPTY_FIXTURE"
printf 'alpha\n' >"$QH_WORK/a.txt"
printf 'beta\n' >"$QH_WORK/b.txt"
qline=$(grep -m 1 '^info host_prompt_dialog active=1 kind=quit-unsaved ' "$QH_ROOT/key-cancel/key-cancel.out")
cline=$(grep -m 1 '^info host_prompt_dialog active=1 kind=close-buffer ' "$QH_ROOT/key-cancel/key-cancel.out")
[ -n "$qline" ] || fail "J missing quit dialog geometry to probe"
[ -n "$cline" ] || fail "J missing close dialog geometry to probe"
field() {
  printf '%s\n' "$1" | tr ' ' '\n' | sed -n "s/^$2=//p" | head -n 1
}
qcx=$(field "$qline" cancel_x); qcy=$(field "$qline" cancel_y)
qcw=$(field "$qline" cancel_w); qch=$(field "$qline" cancel_h)
ccx=$(field "$cline" cancel_x); ccy=$(field "$cline" cancel_y)
ccw=$(field "$cline" cancel_w); cch=$(field "$cline" cancel_h)
cnx=$(field "$cline" no_x); cny=$(field "$cline" no_y)
cnw=$(field "$cline" no_w); cnh=$(field "$cline" no_h)
cyx=$(field "$cline" yes_x); cyy=$(field "$cline" yes_y)
cyw=$(field "$cline" yes_w); cyh=$(field "$cline" yes_h)
qat_x=$((qcx + qcw / 2)); qat_y=$((qcy + qch / 2))
cat_x=$((ccx + ccw / 2)); cat_y=$((ccy + cch / 2))
no_x=$((cnx + cnw / 2)); no_y=$((cny + cnh / 2))
yes_x=$((cyx + cyw / 2)); yes_y=$((cyy + cyh / 2))
cat >"$QH_DIR/pointer.txt" <<EOF
open-file a.txt 1 1
text A-
open-file b.txt 1 1
text B-
focus a.txt
key C-x
key C-c
click-at $qat_x $qat_y
key C-x
key k
click-at $cat_x $cat_y
key C-x
key k
click-at $no_x $no_y
focus b.txt
key C-x
key k
click-at $yes_x $yes_y
EOF
qh_host pointer "$QH_DIR/pointer.txt" --ppm "$QH_DIR/pointer.ppm"
qh_grep "$QH_OUT" '^info host_prompt_dialog_click active=1 kind=quit-unsaved hit=cancel choice=cancel selected=0 source=pointer ' "J pointer quit cancel click"
qh_grep "$QH_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "J pointer quit cancel"
qh_grep "$QH_OUT" '^info host_prompt_dialog_click active=1 kind=close-buffer hit=cancel choice=cancel selected=0 source=pointer ' "J pointer close cancel click"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=cancel choice=no ok=1 result=cancel no_mutation=1' "J pointer close cancel result"
qh_grep "$QH_OUT" '^info host_prompt_dialog_click active=1 kind=close-buffer hit=no choice=no selected=0 source=pointer ' "J pointer close no click"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=no ok=1 result=discard' "J pointer close no result"
qh_grep "$QH_OUT" '^info host_prompt_dialog_click active=1 kind=close-buffer hit=yes choice=yes selected=0 source=pointer ' "J pointer close yes click"
qh_grep "$QH_OUT" '^info host_prompt_result kind=close-buffer action=submit choice=yes ok=1 result=save_close' "J pointer close yes result"
qh_count "$QH_OUT" '^info host_quit action=open kind=quit-unsaved ' 1 "J only one quit prompt"
qh_count "$QH_OUT" '^info host_prompt active=1 kind=close-buffer .*event=open$' 3 "J three close prompts"
qh_count "$QH_OUT" 'window_request .*op=save ' 1 "J pointer yes saves only b (no did not save a)"
qh_count "$QH_OUT" 'window_request .*op=close-buffer ' 2 "J close requests for a no and b yes"
[ "$(cat "$QH_WORK/a.txt")" = "alpha" ] || fail "J pointer no changed a.txt"
[ "$(cat "$QH_WORK/b.txt")" = "B-beta" ] || fail "J pointer yes did not save b.txt"
qh_close_isolated "$QH_OUT" "J"
check_ppm_ink "$QH_DIR/pointer.ppm" 800 400 100
qh_stop

# ---- Token non-leak across all logs/services.
while IFS= read -r tok; do
  [ -n "$tok" ] || continue
  if grep -R -Fq -- "$tok" \
      "$QH_ROOT"/*.out "$QH_ROOT"/*.err "$QH_ROOT"/*/svc.out \
      "$QH_ROOT"/*/svc.err "$QH_ROOT"/*/quit.out \
      "$QH_ROOT"/*/quit.err 2>/dev/null; then
    fail "capability token leaked into logs"
  fi
done <"$QH_ROOT/tokens"

echo "test: PASS cancelled quit/restart/busy then C-x k single close-buffer prompt isolation (keys/pointer/save/discard/failure/PPM)"
