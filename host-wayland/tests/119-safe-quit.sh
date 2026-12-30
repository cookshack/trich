#!/bin/sh
# weight: 4500 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 119. Safe quit/restart/close guard (todo 023): clean immediate quit, dirty
# buffer C-x C-c prompt (n/Esc/y), save-all including ring/background dirty
# buffers, bounded list truncation, save failure staying running with partial
# save + conflict intact, busy Code agents do not prompt/block (straight to
# dirty files; cancel/fresh retry), restart without prompt in restore-save mode
# (command/titlebar control direct exit 7; --no-restore-save keeps restarting
# wording/source guard), window-control/toplevel close second-request
# ignore, raw C-q/Escape guard + prompt semantics, optional save-and-exit/
# relaunch commands, PPM/dialog/log evidence and token non-leak.

QG_ROOT="$TMP/qg"
mkdir -p "$QG_ROOT"
EMPTY_FIXTURE="$QG_ROOT/empty.events.jsonl"
printf '{"type":"server.connected","data":{}}\n' >"$EMPTY_FIXTURE"
BUSY_FIXTURE="$QG_ROOT/busy-two.events.jsonl"
cat >"$BUSY_FIXTURE" <<'EOF'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_one","title":"Fix parser","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_one"}}
{"type":"session.created","data":{"sessionID":"ses_two","title":"Scan tests","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_two"}}
EOF
: >"$QG_ROOT/tokens"

fail() {
  echo "test: quitguard $*" >&2
  exit 1
}

qg_start() {
  QG_NAME=$1
  fixture=$2
  QG_DIR="$QG_ROOT/$QG_NAME"
  QG_WORK="$QG_DIR/work"
  QG_RUNTIME="$QG_DIR/runtime"
  QG_SOCK="$QG_RUNTIME/context.sock"
  QG_TOKEN="$QG_RUNTIME/token"
  QG_STEPS="$QG_DIR/steps"
  mkdir -p "$QG_RUNTIME" "$QG_WORK" "$QG_STEPS"
  chmod 700 "$QG_RUNTIME"
  "$GO_WRAPPER" --service socket --runtime-dir "$QG_RUNTIME" \
    --work "$QG_WORK" --context-id "ctx-qg-$QG_NAME" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 --opencode-fixture "$fixture" \
    >"$QG_DIR/svc.out" 2>"$QG_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$QG_SOCK" ] && [ "$i" -lt 100 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      cat "$QG_DIR/svc.err" >&2 || true
      fail "$QG_NAME service exited before socket"
    fi
    sleep 0.05
    i=$((i + 1))
  done
  [ -S "$QG_SOCK" ] || {
    cat "$QG_DIR/svc.err" >&2 || true
    fail "$QG_NAME service socket missing"
  }
  QG_TOKEN_VALUE=$(cat "$QG_TOKEN")
  printf '%s\n' "$QG_TOKEN_VALUE" >>"$QG_ROOT/tokens"
}

qg_stop() {
  name=$QG_NAME
  printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' \
    >"$QG_DIR/quit.jsonl"
  node "$AGENT_CLI" --socket "$QG_SOCK" --token-file "$QG_TOKEN" \
    --role command --session "ses_qg_quit_$name" <"$QG_DIR/quit.jsonl" \
    >"$QG_DIR/quit.out" 2>"$QG_DIR/quit.err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || {
    cat "$QG_DIR/quit.out" "$QG_DIR/quit.err" >&2 || true
    fail "$name service quit exit $rc"
  }
  [ ! -e "$QG_SOCK" ] || fail "$name socket not removed on direct quit"
  [ ! -e "$QG_TOKEN" ] || fail "$name token not removed on direct quit"
}

qg_host() {
  host_name=$1
  script_file=$2
  want_rc=$3
  shift 3
  QG_OUT="$QG_DIR/$host_name.out"
  QG_ERR="$QG_DIR/$host_name.err"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$QG_SOCK" --token-file "$QG_TOKEN" --role edit \
    --exit-after-ready --script "$script_file" --width 800 --height 400 \
    "$@" >"$QG_OUT" 2>"$QG_ERR"
  rc=$?
  set -e
  [ "$rc" -eq "$want_rc" ] || {
    echo "test: quitguard $QG_NAME/$host_name host exit $rc != $want_rc" >&2
    cat "$QG_OUT" "$QG_ERR" >&2 || true
    fail "$QG_NAME/$host_name host exit mismatch"
  }
  grep -q '^stage ready ' "$QG_ERR" || {
    cat "$QG_ERR" >&2 || true
    fail "$QG_NAME/$host_name missing ready stage"
  }
}

qg_grep() {
  file=$1
  pat=$2
  desc=$3
  grep -q -- "$pat" "$file" || {
    echo "test: quitguard $desc missing pattern $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_prompt_dialog_list|host_prompt_dialog_action|host_exit|host_restart|host_yell|host_yell_service|service_save_all|service_file|window_request|host_key_empty|toplevel_close|window_control|host_command )' "$file" >&2 | tail -120 || true
    cat "$file" >&2 || true
    fail "$desc"
  }
}

qg_fixed() {
  file=$1
  pat=$2
  desc=$3
  grep -Fq -- "$pat" "$file" || {
    echo "test: quitguard $desc missing literal $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_prompt_dialog_list|host_exit|host_restart|host_yell|service_save_all)' "$file" >&2 | tail -120 || true
    fail "$desc"
  }
}

qg_count() {
  file=$1
  pat=$2
  want=$3
  desc=$4
  got=$(grep -c -- "$pat" "$file" || true)
  [ "$got" -eq "$want" ] || {
    echo "test: quitguard $desc count $got != $want for $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_prompt_dialog_list|host_prompt_dialog_action|host_exit|host_restart|host_yell|service_save_all|window_request|host_key_empty|toplevel_close|window_control|host_command )' "$file" >&2 | tail -140 || true
    fail "$desc"
  }
}

qg_no() {
  file=$1
  pat=$2
  desc=$3
  if grep -q -- "$pat" "$file"; then
    echo "test: quitguard $desc unexpected pattern $pat in $file" >&2
    grep -E '^info (host_quit|host_quit_prompt|host_prompt|host_prompt_dialog|host_exit|host_restart|host_yell|service_save_all|window_request)' "$file" >&2 | tail -120 || true
    fail "$desc"
  fi
}

qg_alive() {
  kill -0 "$SVC_PID" 2>/dev/null || fail "$QG_NAME service died"
  [ -S "$QG_SOCK" ] && [ -f "$QG_TOKEN" ] || fail "$QG_NAME service socket/token missing"
}

# ---- 1. Clean state exits immediately without any quit prompt.
mkdir -p "$QG_ROOT/clean/work"
printf 'clean\n' >"$QG_ROOT/clean/work/clean.txt"
qg_start clean "$EMPTY_FIXTURE"
cat >"$QG_DIR/clean.txt" <<'EOF'
open-file clean.txt 1 1
key C-x
key C-c
EOF
qg_host clean "$QG_DIR/clean.txt" 0 --ppm "$QG_DIR/clean.ppm"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "clean immediate exit"
qg_no "$QG_OUT" '^info host_quit action=open' "clean quit must not prompt"
qg_no "$QG_OUT" '^info host_prompt active=1 kind=quit-' "clean quit must not open host prompt"
check_ppm_ink "$QG_DIR/clean.ppm" 800 400 100
qg_alive
qg_stop

# ---- 2. Dirty C-x C-c opens quit-unsaved; n discards and exits; inline list/PPM.
mkdir -p "$QG_ROOT/discard/work"
printf 'alpha\n' >"$QG_ROOT/discard/work/a.txt"
qg_start discard "$EMPTY_FIXTURE"
cat >"$QG_DIR/discard.txt" <<'EOF'
open-file a.txt 1 1
text DISCARD-
key C-x
key C-c
key n
EOF
qg_host discard "$QG_DIR/discard.txt" 0 \
  --ppm-step-dir "$QG_STEPS" --ppm "$QG_DIR/discard.ppm"
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "dirty open log"
qg_fixed "$QG_OUT" 'info host_quit_prompt active=1 kind=quit-unsaved restart=0 source=key items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "dirty prompt log"
qg_grep "$QG_OUT" '^info host_prompt_dialog active=1 kind=quit-unsaved .*inline=1 .*bold=1 .*selected=yes selection=0 .*key_hints=y/n/c source=render$' "dirty inline dialog render"
qg_grep "$QG_OUT" '^info host_prompt_dialog_list active=1 kind=quit-unsaved items=1 shown=1 list_lines=1 truncated=0 selected=yes selection=0$' "dirty dialog list render"
qg_grep "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved choice=no restart=0 source=key state=discarding' "dirty discard log"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "dirty discard exit"
qg_no "$QG_OUT" 'window_request .*op=save-all' "dirty discard must not save"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "dirty discard changed file bytes"
check_ppm_ink "$QG_DIR/discard.ppm" 800 400 100
check_ppm_ink "$QG_STEPS/step-04.ppm" 800 400 100
if cmp -s "$QG_STEPS/step-03.ppm" "$QG_STEPS/step-04.ppm"; then
  fail "quit-unsaved prompt did not change PPM frame"
fi
qg_alive
qg_stop

# ---- 3. Dirty Escape cancels, clears state, and a later C-x C-c starts fresh.
mkdir -p "$QG_ROOT/escape/work"
printf 'alpha\n' >"$QG_ROOT/escape/work/a.txt"
qg_start escape "$EMPTY_FIXTURE"
cat >"$QG_DIR/escape.txt" <<'EOF'
open-file a.txt 1 1
text CANCEL-
key C-x
key C-c
key Escape
key C-x
key C-c
key n
EOF
qg_host escape "$QG_DIR/escape.txt" 0
qg_count "$QG_OUT" '^info host_quit action=open kind=quit-unsaved ' 2 "Escape cancel fresh open count"
qg_grep "$QG_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "dirty Escape cancel log"
qg_count "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved ' 1 "fresh discard count"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "fresh exit count"
qg_no "$QG_OUT" 'window_request .*op=save-all' "escape cancel must not save"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "escape cancel changed file bytes"
qg_stop

# ---- 4. Dirty y runs save-all for multiple buffers including background ring ones.
mkdir -p "$QG_ROOT/saveall/work"
printf 'alpha\n' >"$QG_ROOT/saveall/work/a.txt"
printf 'beta\n' >"$QG_ROOT/saveall/work/b.txt"
printf 'clean\n' >"$QG_ROOT/saveall/work/clean.txt"
qg_start saveall "$EMPTY_FIXTURE"
cat >"$QG_DIR/saveall.txt" <<'EOF'
open-file a.txt 1 1
text AA
open-file b.txt 1 1
text BB
open-file clean.txt 1 1
key C-x
key C-c
key y
EOF
qg_host saveall "$QG_DIR/saveall.txt" 0 --ppm "$QG_DIR/saveall.ppm"
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=2 shown=2 truncated=0 message="Save these files before quitting?" list="a.txt | b.txt"' "save-all dirty open list"
qg_grep "$QG_OUT" '^info host_prompt_dialog_list active=1 kind=quit-unsaved items=2 shown=2 list_lines=2 truncated=0 selected=yes selection=0$' "save-all dialog list"
qg_grep "$QG_OUT" 'window_request .*op=save-all' "save-all request"
qg_grep "$QG_OUT" '^info service_save_all_response ok=1 total=2 saved=2 failed=0 conflict_failures=0 saved_names=2$' "save-all response"
qg_grep "$QG_OUT" '^info host_quit action=save kind=quit-unsaved choice=yes restart=0 source=key state=saving' "save-all host save log"
qg_grep "$QG_OUT" '^info host_quit action=exit kind=quit-unsaved choice=yes restart=0 source=key state=saved' "save-all host exit log"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "save-all exit"
qg_grep "$QG_OUT" '^info service_file .*path="b.txt" .*modified=1 ' "background b.txt dirty domain evidence"
[ "$(cat "$QG_WORK/a.txt")" = "AAalpha" ] || fail "save-all a.txt bytes mismatch"
[ "$(cat "$QG_WORK/b.txt")" = "BBbeta" ] || fail "save-all background b.txt bytes mismatch"
[ "$(cat "$QG_WORK/clean.txt")" = "clean" ] || fail "save-all modified clean.txt"
check_ppm_ink "$QG_DIR/saveall.ppm" 800 400 100
qg_stop

# ---- 5. Bounded dirty list: max 4 names + "+N more" marker and 5 list lines.
mkdir -p "$QG_ROOT/trunc/work"
i=1
while [ "$i" -le 6 ]; do
  printf 'f%d\n' "$i" >"$QG_ROOT/trunc/work/f$i.txt"
  i=$((i + 1))
done
qg_start trunc "$EMPTY_FIXTURE"
cat >"$QG_DIR/trunc.txt" <<'EOF'
open-file f1.txt 1 1
text x
open-file f2.txt 1 1
text x
open-file f3.txt 1 1
text x
open-file f4.txt 1 1
text x
open-file f5.txt 1 1
text x
open-file f6.txt 1 1
text x
key C-x
key C-c
key n
EOF
qg_host trunc "$QG_DIR/trunc.txt" 0
qg_fixed "$QG_OUT" 'info host_quit_prompt active=1 kind=quit-unsaved restart=0 source=key items=6 shown=4 truncated=1 message="Save these files before quitting?" list="f1.txt | f2.txt | f3.txt | f4.txt | +2 more"' "truncated quit prompt list"
qg_grep "$QG_OUT" '^info host_prompt_dialog_list active=1 kind=quit-unsaved items=6 shown=4 list_lines=5 truncated=1 selected=yes selection=0$' "truncated dialog list render"
qg_grep "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved choice=no' "truncated discard"
qg_stop

# ---- 6. Partial save failure (conflict) stays running, yells N/M, keeps failed dirty;
#        a fresh C-x C-c retries from scratch, and n discards without overwriting disk.
mkdir -p "$QG_ROOT/fail/work"
printf 'alpha\n' >"$QG_ROOT/fail/work/a.txt"
printf 'beta\n' >"$QG_ROOT/fail/work/b.txt"
qg_start fail "$EMPTY_FIXTURE"
cat >"$QG_DIR/prep.txt" <<'EOF'
open-file a.txt 1 1
text A
open-file b.txt 1 1
text B
EOF
qg_host prep "$QG_DIR/prep.txt" 0
printf 'EXTERNAL\n' >"$QG_WORK/b.txt"
cat >"$QG_DIR/fail.txt" <<'EOF'
key C-x
key C-c
key y
key C-x
key C-c
key n
EOF
qg_host fail "$QG_DIR/fail.txt" 0 --ppm-step-dir "$QG_STEPS"
qg_grep "$QG_OUT" '^info service_save_all_response ok=0 total=2 saved=1 failed=1 conflict_failures=1 saved_names=1$' "partial failure save-all response"
qg_grep "$QG_OUT" '^info host_yell source=quit .*text="1/2 saves failed: b.txt"$' "partial failure yell text"
qg_grep "$QG_OUT" '^info host_quit action=save_failed kind=quit-unsaved choice=yes restart=0 source=key state=failed' "partial failure save_failed log"
qg_count "$QG_OUT" '^info host_quit action=open kind=quit-unsaved ' 2 "partial failure fresh prompt count"
qg_fixed "$QG_OUT" 'list="b.txt"' "partial failure second prompt only remaining dirty b.txt"
qg_grep "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved choice=no' "partial failure final discard"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "partial failure exits only after fresh discard"
[ "$(cat "$QG_WORK/a.txt")" = "Aalpha" ] || fail "partial save-all did not save a.txt"
[ "$(cat "$QG_WORK/b.txt")" = "EXTERNAL" ] || fail "partial save-all overwrote conflicted b.txt"
cat >"$QG_DIR/after.txt" <<'EOF'
# attach-only probe to inspect retained dirty buffer
EOF
qg_host after "$QG_DIR/after.txt" 0
qg_grep "$QG_OUT" '^info service_surface .*buffer=b.txt .*modified=1 ' "failed buffer remains dirty after failure/discard"
qg_no "$QG_OUT" '^info host_quit action=open' "attach-only probe must not prompt"
qg_stop

# ---- 7. Busy Code agents do not prompt; quit goes straight to dirty prompt.
#         Escape cancels dirty prompt with no save/exit/mutation.
mkdir -p "$QG_ROOT/busy-cancel/work"
printf 'alpha\n' >"$QG_ROOT/busy-cancel/work/a.txt"
qg_start busy-cancel "$BUSY_FIXTURE"
cat >"$QG_DIR/busy-cancel.txt" <<'EOF'
open-file a.txt 1 1
text NOPE-
key C-x
key C-c
key Escape
EOF
qg_host busy-cancel "$QG_DIR/busy-cancel.txt" 0
qg_no "$QG_OUT" 'kind=quit-busy' "busy agents must not open a busy prompt"
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "busy straight to dirty prompt"
qg_grep "$QG_OUT" '^info host_prompt_dialog active=1 kind=quit-unsaved .*inline=1 .*bold=1 .*key_hints=y/n/c source=render$' "dirty inline dialog render"
qg_grep "$QG_OUT" '^info host_prompt_dialog_list active=1 kind=quit-unsaved items=1 shown=1 list_lines=1 truncated=0 selected=yes selection=0$' "dirty dialog list render"
qg_grep "$QG_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "dirty cancel log"
qg_no "$QG_OUT" 'window_request .*op=save-all' "dirty cancel must not save"
qg_no "$QG_OUT" '^info host_exit ' "dirty cancel must not exit"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "dirty cancel changed file bytes"
qg_alive
qg_stop

# ---- 8. Busy y -> dirty prompt (Esc cancel) -> fresh quit -> dirty y save+exit.
mkdir -p "$QG_ROOT/sequence/work"
printf 'alpha\n' >"$QG_ROOT/sequence/work/a.txt"
qg_start sequence "$BUSY_FIXTURE"
cat >"$QG_DIR/sequence.txt" <<'EOF'
open-file a.txt 1 1
text SAVED-
key C-x
key C-c
key Escape
key C-x
key C-c
key y
EOF
qg_host sequence "$QG_DIR/sequence.txt" 0 \
  --ppm-step-dir "$QG_STEPS" --ppm "$QG_DIR/sequence.ppm"
qg_no "$QG_OUT" 'kind=quit-busy' "busy sequence must not open busy prompt"
qg_count "$QG_OUT" '^info host_quit action=open kind=quit-unsaved ' 2 "busy sequence dirty prompt count"
qg_grep "$QG_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "dirty Esc cancel in sequence"
qg_grep "$QG_OUT" '^info host_quit action=save kind=quit-unsaved choice=yes restart=0 source=key state=saving' "sequence save log"
qg_grep "$QG_OUT" '^info service_save_all_response ok=1 total=1 saved=1 failed=0' "sequence save-all response"
qg_grep "$QG_OUT" '^info host_quit action=exit kind=quit-unsaved choice=yes restart=0 source=key state=saved' "sequence exit log"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-x C-c"$' 1 "sequence single exit"
[ "$(cat "$QG_WORK/a.txt")" = "SAVED-alpha" ] || fail "sequence save-all bytes mismatch"
check_ppm_ink "$QG_DIR/sequence.ppm" 800 400 100
check_ppm_ink "$QG_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$QG_STEPS/step-05.ppm" 800 400 100
if cmp -s "$QG_STEPS/step-04.ppm" "$QG_STEPS/step-05.ppm"; then
  fail "dirty prompt cancel frames did not change PPM"
fi
qg_stop

# ---- 9. Restart command on dirty buffer: restore auto-save preserves the
#         edited buffer, so no dirty prompt/save-all and exit 7 directly.
mkdir -p "$QG_ROOT/restart-cmd/work"
printf 'alpha\n' >"$QG_ROOT/restart-cmd/work/a.txt"
qg_start restart-cmd "$EMPTY_FIXTURE"
cat >"$QG_DIR/restart-cmd.txt" <<'EOF'
open-file a.txt 1 1
text RCMD-
command run restart
EOF
qg_host restart-cmd "$QG_DIR/restart-cmd.txt" 7
qg_no "$QG_OUT" '^info host_quit action=open' "restart command must not prompt"
qg_no "$QG_OUT" '^info host_prompt active=1 kind=quit-' "restart command must not open quit prompt"
qg_no "$QG_OUT" '^info host_prompt_dialog' "restart command must not render quit dialog"
qg_no "$QG_OUT" 'window_request .*op=save-all' "restart command must not save-all"
qg_grep "$QG_OUT" '^info host_restart source=command ok=1$' "restart command host_restart log"
qg_no "$QG_OUT" '^info host_exit ' "restart must not log host_exit"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "restart command changed bytes"
qg_stop

# ---- 9b. Titlebar restart control on dirty buffer: same direct exit 7 with
#          no dirty prompt/save-all.
mkdir -p "$QG_ROOT/restart-direct/work"
printf 'beta\n' >"$QG_ROOT/restart-direct/work/b.txt"
qg_start restart-direct "$EMPTY_FIXTURE"
cat >"$QG_DIR/restart-direct.txt" <<'EOF'
open-file b.txt 1 1
text RDIR-
click-control restart
EOF
qg_host restart-direct "$QG_DIR/restart-direct.txt" 7
qg_grep "$QG_OUT" '^info window_control action=restart source=pointer which=0 ok=1$' "restart direct window_control log"
qg_no "$QG_OUT" '^info host_quit action=open' "restart control must not prompt"
qg_no "$QG_OUT" 'window_request .*op=save-all' "restart control must not save-all"
qg_grep "$QG_OUT" '^info host_restart source=pointer ok=1$' "restart direct host_restart source"
qg_no "$QG_OUT" '^info host_exit ' "restart direct must not log host_exit"
[ "$(cat "$QG_WORK/b.txt")" = "beta" ] || fail "restart direct changed bytes"
qg_stop

# ---- 10. Titlebar restart control on dirty buffer with --no-restore-save:
#          restart has no restore auto-save, so it keeps the restarting wording
#          guard and y saves all before exiting 7.
mkdir -p "$QG_ROOT/restart-ctl/work"
printf 'beta\n' >"$QG_ROOT/restart-ctl/work/b.txt"
qg_start restart-ctl "$EMPTY_FIXTURE"
cat >"$QG_DIR/restart-ctl.txt" <<'EOF'
open-file b.txt 1 1
text RCTL-
click-control restart
key y
EOF
qg_host restart-ctl "$QG_DIR/restart-ctl.txt" 7 --no-restore-save
qg_grep "$QG_OUT" '^info window_control action=restart source=pointer which=0 ok=1$' "restart control window_control log"
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=1 source=pointer state=prompting items=1 shown=1 truncated=0 message="Save these files before restarting?" list="b.txt"' "restart control prompt wording"
qg_grep "$QG_OUT" '^info service_save_all_response ok=1 total=1 saved=1 failed=0' "restart control save-all"
qg_grep "$QG_OUT" '^info host_restart source=pointer ok=1$' "restart control host_restart source"
qg_no "$QG_OUT" '^info host_exit ' "restart control must not log host_exit"
[ "$(cat "$QG_WORK/b.txt")" = "RCTL-beta" ] || fail "restart control did not save b.txt"
qg_stop

# ---- 11. Window-control close prompts; second close during prompt is ignored; n discards.
mkdir -p "$QG_ROOT/winclose/work"
printf 'alpha\n' >"$QG_ROOT/winclose/work/a.txt"
qg_start winclose "$EMPTY_FIXTURE"
cat >"$QG_DIR/winclose.txt" <<'EOF'
open-file a.txt 1 1
text CLOSE-
click-control close
click-control close
key n
EOF
qg_host winclose "$QG_DIR/winclose.txt" 0
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=pointer state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "window close prompt"
qg_count "$QG_OUT" '^info host_quit action=open kind=quit-unsaved ' 1 "window close second close must not reopen"
qg_grep "$QG_OUT" '^info host_quit action=ignore kind=quit-unsaved choice= restart=0 source=pointer state=prompting reason=prompt_active$' "window close second close ignored"
qg_grep "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved choice=no restart=0 source=pointer state=discarding' "window close discard"
qg_count "$QG_OUT" '^info host_exit reason=pointer$' 1 "window close exit reason pointer"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "window close discard changed bytes"
qg_stop

# ---- 12. Compositor toplevel close prompts; second close ignored; y saves then closes host.
mkdir -p "$QG_ROOT/toplevel/work"
printf 'alpha\n' >"$QG_ROOT/toplevel/work/a.txt"
qg_start toplevel "$EMPTY_FIXTURE"
cat >"$QG_DIR/toplevel.txt" <<'EOF'
open-file a.txt 1 1
text TOP-
toplevel-close
toplevel-close
key y
EOF
qg_host toplevel "$QG_DIR/toplevel.txt" 0
qg_count "$QG_OUT" '^info toplevel_close$' 2 "toplevel close log count"
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=toplevel_close state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "toplevel close prompt"
qg_grep "$QG_OUT" '^info host_quit action=ignore kind=quit-unsaved choice= restart=0 source=toplevel_close state=prompting reason=prompt_active$' "toplevel second close ignored"
qg_grep "$QG_OUT" '^info host_quit action=save kind=quit-unsaved choice=yes restart=0 source=toplevel_close state=saving' "toplevel save log"
qg_grep "$QG_OUT" '^info service_save_all_response ok=1 total=1 saved=1 failed=0' "toplevel save-all response"
qg_count "$QG_OUT" '^info host_exit reason=toplevel_close$' 1 "toplevel exit reason"
[ "$(cat "$QG_WORK/a.txt")" = "TOP-alpha" ] || fail "toplevel close did not save a.txt"
qg_stop

# ---- 13. Raw C-q prompts; C-q while prompt is open follows prompt semantics (ignored, no exit);
#         n discards and exits with key seq C-q.
mkdir -p "$QG_ROOT/rawcq/work"
printf 'alpha\n' >"$QG_ROOT/rawcq/work/a.txt"
qg_start rawcq "$EMPTY_FIXTURE"
cat >"$QG_DIR/rawcq.txt" <<'EOF'
open-file a.txt 1 1
text RAWQ-
rawkey 29 down
rawkey 16 down
rawkey 16 up
rawkey 29 up
rawkey 29 down
rawkey 16 down
rawkey 16 up
rawkey 29 up
key n
EOF
qg_host rawcq "$QG_DIR/rawcq.txt" 0
qg_fixed "$QG_OUT" 'info host_quit action=open kind=quit-unsaved choice= restart=0 source=key state=prompting items=1 shown=1 truncated=0 message="Save these files before quitting?" list="a.txt"' "raw C-q prompt"
qg_count "$QG_OUT" '^info host_quit action=open kind=quit-unsaved ' 1 "raw C-q second press must not reopen"
qg_grep "$QG_OUT" '^info host_key_empty seq="C-q" source=key' "raw C-q while prompt open uses prompt key semantics"
qg_grep "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved choice=no restart=0 source=key state=discarding' "raw C-q discard"
qg_count "$QG_OUT" '^info host_exit reason=key seq="C-q"$' 1 "raw C-q exit key seq"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "raw C-q discard changed bytes"
qg_stop

# ---- 14. Raw Escape prompts; Escape while prompt open cancels; later raw Escape starts fresh;
#         n discards and exits with key seq Escape.
mkdir -p "$QG_ROOT/rawesc/work"
printf 'alpha\n' >"$QG_ROOT/rawesc/work/a.txt"
qg_start rawesc "$EMPTY_FIXTURE"
cat >"$QG_DIR/rawesc.txt" <<'EOF'
open-file a.txt 1 1
text RAWE-
rawkey 1 down
rawkey 1 up
rawkey 1 down
rawkey 1 up
rawkey 1 down
rawkey 1 up
key n
EOF
qg_host rawesc "$QG_DIR/rawesc.txt" 0
qg_count "$QG_OUT" '^info host_quit action=open kind=quit-unsaved ' 2 "raw Escape open/cancel/fresh open count"
qg_grep "$QG_OUT" '^info host_quit action=cancel kind=quit-unsaved choice=no restart=0 source=key state=cancelled .*no_mutation=1$' "raw Escape cancel"
qg_count "$QG_OUT" '^info host_quit action=discard kind=quit-unsaved ' 1 "raw Escape discard"
qg_count "$QG_OUT" '^info host_exit reason=key seq="Escape"$' 1 "raw Escape exit key seq"
qg_no "$QG_OUT" 'window_request .*op=save-all' "raw Escape discard must not save"
[ "$(cat "$QG_WORK/a.txt")" = "alpha" ] || fail "raw Escape discard changed bytes"
qg_stop

# ---- 15. Optional save and exit / save and relaunch commands save all without prompt.
mkdir -p "$QG_ROOT/saveexit/work"
printf 'alpha\n' >"$QG_ROOT/saveexit/work/a.txt"
qg_start saveexit "$EMPTY_FIXTURE"
cat >"$QG_DIR/saveexit.txt" <<'EOF'
command list
open-file a.txt 1 1
text SE-
command run save and exit
EOF
qg_host saveexit "$QG_DIR/saveexit.txt" 0
qg_grep "$QG_OUT" '^info host_command_list .* name="save and exit" key="" contexts=service,core description="Save all modified files and exit" modes=global$' "save and exit command metadata"
qg_grep "$QG_OUT" '^info service_save_all_response ok=1 total=1 saved=1 failed=0' "save and exit save-all"
qg_count "$QG_OUT" '^info host_exit reason=direct$' 1 "save and exit host exit"
qg_no "$QG_OUT" '^info host_quit action=open' "save and exit must not prompt"
[ "$(cat "$QG_WORK/a.txt")" = "SE-alpha" ] || fail "save and exit did not save a.txt"
qg_stop

mkdir -p "$QG_ROOT/saverelaunch/work"
printf 'beta\n' >"$QG_ROOT/saverelaunch/work/b.txt"
qg_start saverelaunch "$EMPTY_FIXTURE"
cat >"$QG_DIR/saverelaunch.txt" <<'EOF'
command list
open-file b.txt 1 1
text SR-
command run save and relaunch
EOF
qg_host saverelaunch "$QG_DIR/saverelaunch.txt" 7
qg_grep "$QG_OUT" '^info host_command_list .* name="save and relaunch" key="" contexts=service,core description="Save all modified files and relaunch" modes=global$' "save and relaunch command metadata"
qg_grep "$QG_OUT" '^info service_save_all_response ok=1 total=1 saved=1 failed=0' "save and relaunch save-all"
qg_grep "$QG_OUT" '^info host_restart source=direct ok=1$' "save and relaunch host_restart"
qg_no "$QG_OUT" '^info host_quit action=open' "save and relaunch must not prompt"
[ "$(cat "$QG_WORK/b.txt")" = "SR-beta" ] || fail "save and relaunch did not save b.txt"
qg_stop

# ---- Token non-leak across all host/service logs (and direct quit cleaned sockets/tokens).
while IFS= read -r tok; do
  [ -n "$tok" ] || continue
  if grep -R -Fq -- "$tok" \
      "$QG_ROOT"/*.out "$QG_ROOT"/*.err "$QG_ROOT"/*/svc.out "$QG_ROOT"/*/svc.err \
      "$QG_ROOT"/*/quit.out "$QG_ROOT"/*/quit.err 2>/dev/null; then
    fail "capability token leaked into logs"
  fi
done <"$QG_ROOT/tokens"

echo "test: PASS safe quit/restart/close guard (clean/dirty/busy/save-all/failure/restart/close/raw keys/PPM)"
