#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 6. M5-T3 host cockpit UX: attention focus, Code quick actions, host transient
#    prompts, Dir keys/script file ops/marks/reveal, and live Dir watcher under
#    headless Weston with PPM step/final ink and changed-frame evidence.
M5_DIR="$TMP/m5"
M5_RUNTIME="$M5_DIR/runtime"
M5_WORK="$M5_DIR/work"
M5_SOCK="$M5_RUNTIME/context.sock"
M5_TOKEN="$M5_RUNTIME/token"
M5_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M5_RUNTIME" "$M5_WORK/sub"
chmod 700 "$M5_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M5_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M5_WORK/notes.txt"
printf 'package sub\n' >"$M5_WORK/sub/util.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M5_RUNTIME" --work "$M5_WORK" \
  --context-id ctx-host-m5 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 50 \
  --opencode-fixture "$M5_FIXTURE" \
  >"$M5_DIR/svc.out" 2>"$M5_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M5_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M5 socket service exited early" >&2
    cat "$M5_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M5_SOCK" ] || {
  echo "test: M5 context socket did not appear" >&2
  cat "$M5_DIR/svc.err" >&2 || true
  exit 1
}
M5_TOKEN_VALUE=$(cat "$M5_TOKEN")

run_m5_host() {
  name=$1
  script=$2
  steps=$3
  mkdir -p "$steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --socket "$M5_SOCK" --token-file "$M5_TOKEN" --role edit \
    --exit-after-ready --script "$script" --ppm-step-dir "$steps" \
    --ppm "$M5_DIR/$name.ppm" --width 800 --height 400 \
    >"$M5_DIR/$name.out" 2>"$M5_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: M5 host $name exited $rc" >&2
    cat "$M5_DIR/$name.out" "$M5_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M5_DIR/$name.err" || {
    echo "test: M5 host $name missing ready stage" >&2
    cat "$M5_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M5_DIR/$name.out"; then
    echo "test: M5 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M5_DIR/$name.out" >&2 || true
    cat "$M5_DIR/$name.out" >&2 || true
    exit 1
  fi
}

M5_STEPS_A="$M5_DIR/steps-a"
cat >"$M5_DIR/script-a.txt" <<'EOF'
attention list
attention focus perm_sub
attention focus perm_1
key A-g n
key A-g n
key A-g n
key A-g n
attention prev
attention focus question
focus ses_main
key y
key Escape
code-answer ses_main always
code-cancel-question ses_main
focus ses_sub
key a
focus ses_main
command run code row activate
focus ses_main
key C-x C-f
text m5new.txy
key Backspace
text t
key Enter
text created-by-host
save
key C-x C-j
focus ses_main
key Enter
text review diff
key Enter
command run code steer
text tighten
key Enter
command run code interrupt
key C-x 2
key C-x 3
key C-o
command run history back
command run history forward
EOF
run_m5_host m5a "$M5_DIR/script-a.txt" "$M5_STEPS_A"
grep -q '^info service_domain attention=5 sessions=2 permission=3 question=2 tool_error=0 error=0' "$M5_DIR/m5a.out" || {
  echo "test: M5 service_domain counts missing" >&2
  grep '^info service_domain \|^info service_attention ' "$M5_DIR/m5a.out" >&2 || true
  cat "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q '^info service_attention index=4 kind=permission id=perm_sub session=ses_sub view=view-2 action=edit row_id=permission:perm_sub title="Task: scan tests (explore agent)"' "$M5_DIR/m5a.out" || {
  echo "test: M5 domain attention subagent entry missing" >&2
  grep '^info service_attention ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=attention focus perm_sub .*active_title="Task: scan tests (explore agent)"' "$M5_DIR/m5a.out" || {
  echo "test: M5 attention focus subagent view failed" >&2
  grep 'script_step ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=key A-g n .*active_title="Task: scan tests (explore agent)"' "$M5_DIR/m5a.out" || {
  echo "test: M5 A-g n attention next did not focus subagent view" >&2
  grep 'script_step .*command=key A-g n ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=attention prev .*active_title="Code: Fix parser"' "$M5_DIR/m5a.out" || {
  echo "test: M5 attention prev script command did not focus Code main view" >&2
  grep 'script_step .*command=attention prev ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-1 .*question=form_1 question_title="Choose scope"' "$M5_DIR/m5a.out" || {
  echo "test: M5 external pending_question parse/log missing" >&2
  grep '^info service_external ' "$M5_DIR/m5a.out" | head -3 >&2 || true
  exit 1
}
grep -q 'window_request .*op=attention .*"action":"next"' "$M5_DIR/m5a.out" || { echo "test: M5 attention next request missing" >&2; exit 1; }
grep -q 'window_request .*op=attention .*"action":"prev"' "$M5_DIR/m5a.out" || { echo "test: M5 attention prev request missing" >&2; exit 1; }
grep -q 'window_request .*op=code-permission .*"session":"ses_main","request_id":"perm_1","decision":"once"' "$M5_DIR/m5a.out" || {
  echo "test: M5 Code quick y permission once request missing" >&2
  grep 'window_request .*op=code-permission' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=code-question .*"session":"ses_main","form_id":"form_1","cancel":true' "$M5_DIR/m5a.out" || {
  echo "test: M5 Code quick Esc cancel question request missing" >&2
  grep 'window_request .*op=code-question' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=code-permission .*"session":"ses_main","decision":"always"' "$M5_DIR/m5a.out" || {
  echo "test: M5 code-answer script command missing" >&2
  grep 'window_request .*op=code-permission' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=code-question .*"session":"ses_main","cancel":true' "$M5_DIR/m5a.out" || {
  echo "test: M5 code-cancel-question script command missing" >&2
  grep 'window_request .*op=code-question' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=code-permission .*"session":"ses_sub","request_id":"perm_sub","decision":"always"' "$M5_DIR/m5a.out" || {
  echo "test: M5 Code quick a permission always on subagent missing" >&2
  grep 'window_request .*op=code-permission' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q '^info service_action view=view-1 op=open-file path=parser.go line=4' "$M5_DIR/m5a.out" || {
  echo "test: M5 diff open-file action missing" >&2
  grep '^info service_action ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=command run code row activate .*active_kind=editable active_title="parser.go"' "$M5_DIR/m5a.out" || {
  echo "test: M5 Code row activate command diff/open-file jump failed" >&2
  grep 'script_step .*command=command run code row activate ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'script_step .*active_kind=external-stream active_title="Code: Fix parser"' "$M5_DIR/m5a.out" || {
  echo "test: M5 Code main view not restored" >&2
  exit 1
}
grep -q '^info host_prompt active=1 kind=open-file .*event=open' "$M5_DIR/m5a.out" || {
  echo "test: M5 host open-file prompt open log missing" >&2
  grep '^info host_prompt ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=open-file .*text="m5new.txt" event=submit' "$M5_DIR/m5a.out" || {
  echo "test: M5 host open-file prompt edit/submit text mismatch" >&2
  grep '^info host_prompt ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-file .*"path":"m5new.txt","create":true' "$M5_DIR/m5a.out" || {
  echo "test: M5 host open-file create request missing" >&2
  grep 'window_request .*op=open-file' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=save .*active_kind=editable active_title="m5new.txt"' "$M5_DIR/m5a.out" || {
  echo "test: M5 host-created file edit/save step failed" >&2
  grep 'script_step ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
[ -f "$M5_WORK/m5new.txt" ] || { echo "test: M5 host-created file missing" >&2; exit 1; }
[ "$(cat "$M5_WORK/m5new.txt")" = "created-by-host" ] || {
  echo "test: M5 host-created file content mismatch" >&2
  cat "$M5_WORK/m5new.txt" >&2 || true
  exit 1
}
grep -q "window_request .*op=open-dir .*\"path\":\"$M5_WORK\",\"replace\":true,\"reveal\":\"$M5_WORK/m5new.txt\"" "$M5_DIR/m5a.out" || {
  echo "test: M5 C-x C-j combined open-dir reveal request missing" >&2
  grep 'window_request .*op=open-dir\|window_request .*op=dir' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
if grep -q "window_request .*op=open-dir .*\"path\":\"$M5_WORK\"" "$M5_DIR/m5a.out" && grep -q 'window_request .*op=dir .*"action":"reveal"' "$M5_DIR/m5a.out"; then :; fi
if grep -q 'window_request .*op=dir .*"action":"reveal","path":"m5new.txt"' "$M5_DIR/m5a.out"; then
  echo "test: M5 C-x C-j sent redundant legacy reveal after combined reveal" >&2
  exit 1
fi
grep -q '^info host_prompt active=1 kind=code-prompt .*event=submit' "$M5_DIR/m5a.out" || {
  echo "test: M5 host code-prompt prompt submit missing" >&2
  grep '^info host_prompt ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=code-prompt .*"session":"ses_main","text":"review diff"' "$M5_DIR/m5a.out" || {
  echo "test: M5 host code-prompt request missing" >&2
  exit 1
}
grep -q '^info host_prompt active=1 kind=code-steer .*event=submit' "$M5_DIR/m5a.out" || {
  echo "test: M5 host code-steer prompt submit missing" >&2
  exit 1
}
grep -q 'window_request .*op=code-steer .*"session":"ses_main","text":"tighten"' "$M5_DIR/m5a.out" || {
  echo "test: M5 host code-steer request missing" >&2
  exit 1
}
grep -q 'window_request .*op=code-interrupt .*"session":"ses_main"' "$M5_DIR/m5a.out" || {
  echo "test: M5 code interrupt request missing" >&2
  exit 1
}
grep -q 'window_request .*op=pane .*"action":"split","orientation":"horizontal"' "$M5_DIR/m5a.out" || {
  echo "test: M5 C-x 2 split horizontal request missing" >&2
  exit 1
}
grep -q 'window_request .*op=pane .*"action":"split","orientation":"vertical"' "$M5_DIR/m5a.out" || {
  echo "test: M5 C-x 3 split vertical request missing" >&2
  exit 1
}
grep -q 'window_request .*op=focus .*"pane":"pane-' "$M5_DIR/m5a.out" || {
  echo "test: M5 C-o focus next pane request missing" >&2
  exit 1
}
if grep -q 'window_request .*op=tab ' "$M5_DIR/m5a.out"; then
  echo "test: M5 sent removed area tab request" >&2
  grep 'window_request .*op=tab ' "$M5_DIR/m5a.out" >&2 || true
  exit 1
fi
grep -q 'window_request .*op=history .*"action":"back"' "$M5_DIR/m5a.out" || {
  echo "test: M5 history back request missing" >&2
  exit 1
}
grep -q 'window_request .*op=history .*"action":"forward"' "$M5_DIR/m5a.out" || {
  echo "test: M5 history forward request missing" >&2
  exit 1
}
check_ppm_ink "$M5_STEPS_A/step-07.ppm" 800 400 100
check_ppm_ink "$M5_STEPS_A/step-20.ppm" 800 400 100
check_ppm_ink "$M5_STEPS_A/step-27.ppm" 800 400 100
check_ppm_ink "$M5_DIR/m5a.ppm" 800 400 100
if cmp -s "$M5_STEPS_A/step-01.ppm" "$M5_STEPS_A/step-07.ppm"; then
  echo "test: M5 attention focus Code/subagent PPM did not change" >&2
  exit 1
fi
if cmp -s "$M5_STEPS_A/step-19.ppm" "$M5_STEPS_A/step-20.ppm"; then
  echo "test: M5 host prompt PPM did not change when opened" >&2
  exit 1
fi
if cmp -s "$M5_STEPS_A/step-24.ppm" "$M5_STEPS_A/step-27.ppm"; then
  echo "test: M5 open-file vs Dir reveal PPM did not change" >&2
  exit 1
fi
echo "test: PASS M5 attention/diff/Code quick actions/host prompts/keymap under Weston"

M5_STEPS_B="$M5_DIR/steps-b"
cat >"$M5_DIR/script-b.txt" <<EOF
open-file-new m5scriptnew.txt
focus ses_main
open-dir .
dir mkdir m5dir
dir create m5file.txt hello
dir rename m5file.txt m5renamed.txt
dir copy m5renamed.txt m5copy.txt
dir mark m5renamed.txt
dir mark m5copy.txt
dir clear-marks
dir mark m5copy.txt
dir reveal $M5_WORK/m5copy.txt
dir delete m5copy.txt
dir delete m5dir recursive
EOF
run_m5_host m5b "$M5_DIR/script-b.txt" "$M5_STEPS_B"
grep -q 'window_request .*op=open-file .*"path":"m5scriptnew.txt".*"create":true' "$M5_DIR/m5b.out" || {
  echo "test: M5 open-file-new script command missing" >&2
  grep 'window_request .*op=open-file' "$M5_DIR/m5b.out" >&2 || true
  exit 1
}
[ -f "$M5_WORK/m5scriptnew.txt" ] || { echo "test: M5 open-file-new did not create file" >&2; exit 1; }
[ -f "$M5_WORK/m5renamed.txt" ] || { echo "test: M5 dir rename target missing" >&2; exit 1; }
[ "$(cat "$M5_WORK/m5renamed.txt")" = "hello" ] || {
  echo "test: M5 dir create/copy content mismatch" >&2
  cat "$M5_WORK/m5renamed.txt" >&2 || true
  exit 1
}
[ ! -e "$M5_WORK/m5copy.txt" ] || { echo "test: M5 dir delete copy failed" >&2; exit 1; }
[ ! -e "$M5_WORK/m5dir" ] || { echo "test: M5 dir delete recursive failed" >&2; exit 1; }
grep -q "^info service_listing .*revision=[0-9][0-9]* invalidation=refresh marks=$M5_WORK/m5copy.txt,$M5_WORK/m5renamed.txt" "$M5_DIR/m5b.out" || {
  echo "test: M5 Dir listing marks parse/log missing" >&2
  grep '^info service_listing ' "$M5_DIR/m5b.out" | head -20 >&2 || true
  exit 1
}
grep -q "^info service_listing .*selection=$M5_WORK/m5copy.txt " "$M5_DIR/m5b.out" || {
  echo "test: M5 Dir listing selection parse/log missing" >&2
  grep '^info service_listing ' "$M5_DIR/m5b.out" >&2 || true
  exit 1
}
for act in 'dir mkdir m5dir' 'dir create m5file.txt' 'dir rename m5file.txt m5renamed.txt' \
           'dir copy m5renamed.txt m5copy.txt' 'dir mark m5copy.txt' 'dir clear-marks' \
           "dir reveal $M5_WORK/m5copy.txt" 'dir delete m5copy.txt' 'dir delete m5dir recursive'; do
  grep -q "script_step .*command=$act .*response_ok=1" "$M5_DIR/m5b.out" || {
    echo "test: M5 script step failed: $act" >&2
    grep 'script_step ' "$M5_DIR/m5b.out" >&2 || true
    exit 1
  }
done
check_ppm_ink "$M5_STEPS_B/step-06.ppm" 800 400 100
check_ppm_ink "$M5_DIR/m5b.ppm" 800 400 100
echo "test: PASS M5 script attention/dir file ops/marks/reveal/open-file-new under Weston"

M5_STEPS_C="$M5_DIR/steps-c"
cat >"$M5_DIR/script-c.txt" <<'EOF'
dir sort name
dir select 4
key n
key p
key n
key Enter
key ^
key g
key m
key u
key U
command run create file
text keycreated.txt
key Enter
key r
text keyrenamed.txt
key Enter
key c
text keycopied.txt
key Enter
key d
key n
key d
key y
key +
text keydir
key Enter
EOF
run_m5_host m5c "$M5_DIR/script-c.txt" "$M5_STEPS_C"
grep -q "script_step .*command=key Enter .*active_title=\"Dir $M5_WORK/sub\"" "$M5_DIR/m5c.out" || {
  echo "test: M5 Dir key Enter did not enter sub" >&2
  grep 'script_step ' "$M5_DIR/m5c.out" >&2 || true
  exit 1
}
grep -q "script_step .*command=key \^ .*active_title=\"Dir $M5_WORK\"" "$M5_DIR/m5c.out" || {
  echo "test: M5 Dir key ^ did not go up" >&2
  grep 'script_step ' "$M5_DIR/m5c.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=dir .*"action":"move","delta":1' "$M5_DIR/m5c.out" || { echo "test: M5 Dir key n move missing" >&2; exit 1; }
grep -q 'window_request .*op=dir .*"action":"move","delta":-1' "$M5_DIR/m5c.out" || { echo "test: M5 Dir key p move missing" >&2; exit 1; }
grep -q 'window_request .*op=dir .*"action":"up"' "$M5_DIR/m5c.out" || { echo "test: M5 Dir key up missing" >&2; exit 1; }
grep -q 'window_request .*op=dir .*"action":"refresh"' "$M5_DIR/m5c.out" || { echo "test: M5 Dir key g refresh missing" >&2; exit 1; }
grep -q 'window_request .*op=dir .*"action":"mark"' "$M5_DIR/m5c.out" || { echo "test: M5 Dir key mark missing" >&2; exit 1; }
grep -q 'window_request .*op=dir .*"action":"clear-marks"' "$M5_DIR/m5c.out" || { echo "test: M5 Dir key U clear-marks missing" >&2; exit 1; }
for kd in dir-create dir-mkdir dir-rename dir-copy dir-delete-confirm; do
  grep -q "^info host_prompt active=1 kind=$kd .*event=open" "$M5_DIR/m5c.out" || {
    echo "test: M5 host prompt open missing for $kd" >&2
    grep '^info host_prompt ' "$M5_DIR/m5c.out" >&2 || true
    exit 1
  }
  grep -q "^info host_prompt active=1 kind=$kd .*event=submit" "$M5_DIR/m5c.out" || {
    echo "test: M5 host prompt submit missing for $kd" >&2
    grep '^info host_prompt ' "$M5_DIR/m5c.out" >&2 || true
    exit 1
  }
done
grep -q '^info host_prompt active=1 kind=dir-delete-confirm .*event=cancel' "$M5_DIR/m5c.out" || {
  echo "test: M5 dir-delete-confirm n cancel missing" >&2
  grep '^info host_prompt ' "$M5_DIR/m5c.out" >&2 || true
  exit 1
}
for act in create mkdir rename copy delete; do
  grep -q "window_request .*op=dir .*\"action\":\"$act\"" "$M5_DIR/m5c.out" || {
    echo "test: M5 Dir prompt $act request missing" >&2
    grep 'window_request .*op=dir' "$M5_DIR/m5c.out" >&2 || true
    exit 1
  }
done
[ -f "$M5_WORK/keyrenamed.txt" ] || { echo "test: M5 Dir key create/rename file missing" >&2; exit 1; }
[ ! -e "$M5_WORK/keycreated.txt" ] || { echo "test: M5 Dir key rename left old file" >&2; exit 1; }
[ ! -e "$M5_WORK/keycopied.txt" ] || { echo "test: M5 Dir key delete-confirm did not delete" >&2; exit 1; }
[ -d "$M5_WORK/keydir" ] || { echo "test: M5 Dir key mkdir missing" >&2; exit 1; }
check_ppm_ink "$M5_STEPS_C/step-11.ppm" 800 400 100
check_ppm_ink "$M5_STEPS_C/step-20.ppm" 800 400 100
check_ppm_ink "$M5_DIR/m5c.ppm" 800 400 100
if cmp -s "$M5_STEPS_C/step-19.ppm" "$M5_STEPS_C/step-20.ppm"; then
  echo "test: M5 Dir delete-confirm prompt PPM did not change" >&2
  exit 1
fi
echo "test: PASS M5 Dir keys/prompts (n/p/Enter/^/g/m/u/U/T/r/c/d/+/) under Weston"

# Live Dir watcher: external create/delete reflected with no explicit refresh.
start_m5_live_host() {
  name=$1
  ppm=$2
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 20 "$BIN" --socket "$M5_SOCK" --token-file "$M5_TOKEN" --role edit \
    --exit-on-external-update --ppm-final --ppm "$ppm" \
    --width 800 --height 400 >"$M5_DIR/$name.out" 2>"$M5_DIR/$name.err" &
  HLIVE_PID=$!
  i=0
  while ! grep -q '^info service_attach ' "$M5_DIR/$name.out" 2>/dev/null ||
        ! grep -q '^info ppm=' "$M5_DIR/$name.out" 2>/dev/null; do
    if ! kill -0 "$HLIVE_PID" 2>/dev/null; then
      echo "test: M5 live host $name exited before attach/first frame" >&2
      cat "$M5_DIR/$name.out" "$M5_DIR/$name.err" >&2 || true
      exit 1
    fi
    if [ "$i" -ge 200 ]; then
      echo "test: timed out waiting for M5 live host $name" >&2
      cat "$M5_DIR/$name.out" "$M5_DIR/$name.err" >&2 || true
      kill -TERM "$HLIVE_PID" 2>/dev/null || true
      exit 1
    fi
    sleep 0.05
    i=$((i + 1))
  done
}

start_m5_live_host watch-create "$M5_DIR/watch-create.ppm"
printf 'live-watch\n' >"$M5_WORK/live.txt"
set +e
wait "$HLIVE_PID"
rc=$?
set -e
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: M5 live watcher create host exited $rc" >&2
  cat "$M5_DIR/watch-create.out" "$M5_DIR/watch-create.err" >&2 || true
  exit 1
fi
grep -q '^info service_event .*audit_source=dir-watch audit_actor=watcher' "$M5_DIR/watch-create.out" || {
  echo "test: M5 live watcher create event missing" >&2
  grep '^info service_event ' "$M5_DIR/watch-create.out" >&2 || true
  exit 1
}
grep -q '^info host_detach reason=external_update' "$M5_DIR/watch-create.out" || {
  echo "test: M5 live watcher create host did not detach on external update" >&2
  exit 1
}
node -e '
const fs = require("fs")
const lines = fs.readFileSync(process.argv[1], "utf8").split("\n")
  .filter(l => l.startsWith("info service_listing "))
if (lines.length < 2) process.exit(1)
const num = (l, key) => {
  const m = l.match(new RegExp(key + "=([0-9]+)"))
  return m ? Number(m[1]) : -1
}
const str = (l, key) => {
  const m = l.match(new RegExp(key + "=(\\S*)"))
  return m ? m[1] : ""
}
const a = lines[0]
const b = lines[lines.length - 1]
if (num(b, "entries") !== num(a, "entries") + 1) process.exit(2)
if (!(num(b, "revision") > num(a, "revision"))) process.exit(3)
if (str(b, "invalidation") !== "watch") process.exit(4)
' "$M5_DIR/watch-create.out" || {
  echo "test: M5 live watcher create listing/revision/invalidation evidence mismatch" >&2
  grep '^info service_listing ' "$M5_DIR/watch-create.out" >&2 || true
  exit 1
}
check_ppm_ink "$M5_DIR/watch-create.ppm" 800 400 100

start_m5_live_host watch-delete "$M5_DIR/watch-delete.ppm"
rm -f "$M5_WORK/live.txt"
set +e
wait "$HLIVE_PID"
rc=$?
set -e
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: M5 live watcher delete host exited $rc" >&2
  cat "$M5_DIR/watch-delete.out" "$M5_DIR/watch-delete.err" >&2 || true
  exit 1
fi
grep -q '^info service_event .*audit_source=dir-watch audit_actor=watcher' "$M5_DIR/watch-delete.out" || {
  echo "test: M5 live watcher delete event missing" >&2
  grep '^info service_event ' "$M5_DIR/watch-delete.out" >&2 || true
  exit 1
}
node -e '
const fs = require("fs")
const lines = fs.readFileSync(process.argv[1], "utf8").split("\n")
  .filter(l => l.startsWith("info service_listing "))
if (lines.length < 2) process.exit(1)
const num = (l, key) => {
  const m = l.match(new RegExp(key + "=([0-9]+)"))
  return m ? Number(m[1]) : -1
}
const str = (l, key) => {
  const m = l.match(new RegExp(key + "=(\\S*)"))
  return m ? m[1] : ""
}
const a = lines[0]
const b = lines[lines.length - 1]
if (num(b, "entries") !== num(a, "entries") - 1) process.exit(2)
if (!(num(b, "revision") > num(a, "revision"))) process.exit(3)
if (str(b, "invalidation") !== "watch") process.exit(4)
' "$M5_DIR/watch-delete.out" || {
  echo "test: M5 live watcher delete listing/revision/invalidation evidence mismatch" >&2
  grep '^info service_listing ' "$M5_DIR/watch-delete.out" >&2 || true
  exit 1
}
check_ppm_ink "$M5_DIR/watch-delete.ppm" 800 400 100
if cmp -s "$M5_DIR/watch-create.ppm" "$M5_DIR/watch-delete.ppm"; then
  echo "test: M5 live watcher create/delete PPM did not change" >&2
  exit 1
fi
if grep -q 'window_request .* op=dir .*"action":"refresh"' "$M5_DIR/watch-create.out" "$M5_DIR/watch-delete.out"; then
  echo "test: M5 live watcher used explicit refresh" >&2
  exit 1
fi
echo "test: PASS M5 live Dir watcher (--dir-watch-interval 50) create/delete without explicit refresh"

if grep -Fq "$M5_TOKEN_VALUE" "$M5_DIR"/*.out "$M5_DIR"/*.err "$M5_DIR"/svc.* \
   "$M5_WORK/m5new.txt" "$M5_WORK/m5renamed.txt" 2>/dev/null; then
  echo "test: M5 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: M5 context died after host detach" >&2; exit 1; }
cat >"$M5_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M5_SOCK" --token-file "$M5_TOKEN" --role command \
  --session ses_m5_quit <"$M5_DIR/quit.jsonl" >"$M5_DIR/quit.out" 2>"$M5_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M5 service quit exit want 0 got $rc" >&2; cat "$M5_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$M5_SOCK" ] && [ ! -e "$M5_TOKEN" ] || { echo "test: M5 service cleanup incomplete" >&2; exit 1; }
echo "test: PASS M5 host cockpit UX/actions/navigation/live watcher + PPM evidence"

