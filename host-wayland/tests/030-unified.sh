#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 4. M3-T6 unified surfaces/layout model: fixture opencode Code + subagent
#    external views, jump to editable file at line, edit/search/save, split,
#    Code semantic permission op, return to Code; then Dir listing view
#    navigation/open/edit/refresh with external filesystem changes.
UNIFIED_DIR="$TMP/unified"
URUNTIME="$UNIFIED_DIR/runtime"
UWORK="$UNIFIED_DIR/work"
USOCK="$URUNTIME/context.sock"
UTOKEN="$URUNTIME/token"
USTEPS1="$UNIFIED_DIR/steps1"
USTEPS2="$UNIFIED_DIR/steps2"
USTEPS3="$UNIFIED_DIR/steps3"
mkdir -p "$URUNTIME" "$UWORK/sub" "$USTEPS1" "$USTEPS2" "$USTEPS3"
chmod 700 "$URUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$UWORK/parser.go"
printf 'one\ntwo\nthree\n' >"$UWORK/notes.txt"
printf 'package sub\n' >"$UWORK/sub/util.go"
cat >"$UNIFIED_DIR/script1.txt" <<'EOF'
focus ses_sub
focus ses_main
open-file parser.go 4 2
text /* edited */
key C-s
text bad
key Enter
save
pane split vertical ses_main
focus parser.go
tab next
focus parser.go
focus ses_main
code-steer ses_main focus on tests
scroll 1
code-prompt ses_sub Summarize findings
code-interrupt ses_sub
code-permission ses_main perm_1 once
EOF
cat >"$UNIFIED_DIR/script2.txt" <<EOF
open-dir .
dir move 1
dir move -1
dir select 0
dir enter
dir up
dir back
dir up
dir sort size
dir sort name
dir select 2
dir open current
text HOSTDIR
save
focus $UWORK
dir refresh
EOF
cat >"$UNIFIED_DIR/script3.txt" <<EOF
focus $UWORK
dir refresh
EOF
"$GO_WRAPPER" --service socket --runtime-dir "$URUNTIME" --work "$UWORK" \
  --context-id ctx-host-unified --role command --subscribe-queue 4 \
  --response-queue 32 \
  --opencode-fixture "$ROOT/logic-go/fixtures/opencode-session.events.jsonl" \
  >"$UNIFIED_DIR/svc.out" 2>"$UNIFIED_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$USOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: unified socket service exited early" >&2
    cat "$UNIFIED_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$USOCK" ] || { echo "test: unified context socket did not appear" >&2; cat "$UNIFIED_DIR/svc.err" >&2 || true; exit 1; }
UTOKEN_VALUE=$(cat "$UTOKEN")

# Run a host script against the unified fixture context under headless Weston.
run_unified_host() {
  name=$1
  script=$2
  steps=$3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --socket "$USOCK" --token-file "$UTOKEN" --role edit \
    --exit-after-ready --script "$script" --ppm-step-dir "$steps" \
    --ppm "$UNIFIED_DIR/$name.ppm" --width 800 --height 400 \
    >"$UNIFIED_DIR/$name.out" 2>"$UNIFIED_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: unified host $name exited $rc" >&2
    cat "$UNIFIED_DIR/$name.out" "$UNIFIED_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$UNIFIED_DIR/$name.err" || {
    echo "test: unified host $name missing ready stage" >&2
    cat "$UNIFIED_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$UNIFIED_DIR/$name.out"; then
    echo "test: unified host $name had a rejected script action" >&2
    grep 'script_step .*response_ok=0' "$UNIFIED_DIR/$name.out" >&2 || true
    cat "$UNIFIED_DIR/$name.out" >&2 || true
    exit 1
  fi
}

run_unified_host script1 "$UNIFIED_DIR/script1.txt" "$USTEPS1"
grep -q '^info service_layout schema=1 .*focus=view-1 active_pane=pane-1 views=3 panes=1 .*active_kind=external-stream active_title="Code: Fix parser"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not render initial Code layout/subagent tabs" >&2
  grep '^info service_layout ' "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-1 session=ses_main parent= lane=main lane_kind=main status=busy permission=perm_1 prompt_active=1 .*prompt_last="Fix the parser bug"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not render main Code session identity/prompt" >&2
  cat "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-2 session=ses_sub parent=ses_main lane=subagent lane_kind=call status=done .*surface=code-subagent' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not render subagent lane" >&2
  cat "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=open-file parser.go 4 2 .*active_kind=editable active_title="parser.go"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host jump to editable file at line failed" >&2
  grep 'script_step ' "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=save .*active_kind=editable active_title="parser.go"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host save editable file failed" >&2
  exit 1
}
grep -q 'script_step .*command=pane split vertical ses_main .*panes=2 .*active_kind=external-stream active_title="Code: Fix parser"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host split pane/Code return failed" >&2
  grep 'script_step ' "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
grep -q 'window_request id=w.* op=code-steer .*"session":"ses_main","text":"focus on tests"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not route Code steer semantic op" >&2
  grep 'window_request ' "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
# focus ses_main selects pane-1, which actively shows the duplicated Code view
# after the split; scroll routes to that active pane.
grep -q 'window_request id=w.* op=view-scroll .*"pane":"pane-[0-9][0-9]*","dy":1' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not route scroll semantic op" >&2
  grep 'window_request ' "$UNIFIED_DIR/script1.out" >&2 || true
  exit 1
}
grep -q 'window_request id=w.* op=code-prompt .*"session":"ses_sub","text":"Summarize findings"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not route Code prompt semantic op" >&2
  exit 1
}
grep -q 'window_request id=w.* op=code-interrupt .*"session":"ses_sub"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not route Code interrupt semantic op" >&2
  exit 1
}
grep -q 'window_request id=w.* op=code-permission .*"session":"ses_main","request_id":"perm_1","decision":"once"' "$UNIFIED_DIR/script1.out" || {
  echo "test: unified host did not route Code permission semantic op" >&2
  exit 1
}
grep '^info service_external view=view-1 ' "$UNIFIED_DIR/script1.out" | tail -n 1 | \
  grep -q 'status=busy permission= ' || {
  echo "test: unified host permission answer did not clear pending permission" >&2
  grep '^info service_external view=view-1 ' "$UNIFIED_DIR/script1.out" | tail -n 1 >&2 || true
  exit 1
}
grep -Fq '/* edited */' "$UWORK/parser.go" || {
  echo "test: unified host edit/save did not write parser.go" >&2
  cat "$UWORK/parser.go" >&2 || true
  exit 1
}
check_ppm_ink "$USTEPS1/step-03.ppm" 800 400 100
check_ppm_ink "$USTEPS1/step-09.ppm" 800 400 100
if cmp -s "$USTEPS1/step-03.ppm" "$USTEPS1/step-09.ppm"; then
  echo "test: unified host split PPM did not change from file view" >&2
  exit 1
fi
if cmp -s "$USTEPS1/step-01.ppm" "$USTEPS1/step-02.ppm"; then
  echo "test: unified host subagent/main tab PPM did not change" >&2
  exit 1
fi
echo "test: PASS unified Code+subagent + file jump/edit/search/save/split/return under Weston"

run_unified_host script2 "$UNIFIED_DIR/script2.txt" "$USTEPS2"
grep -q "script_step .*command=open-dir \. .*active_kind=listing active_title=\"Dir $UWORK\"" "$UNIFIED_DIR/script2.out" || {
  echo "test: unified host did not render Dir listing surface" >&2
  grep 'script_step ' "$UNIFIED_DIR/script2.out" >&2 || true
  exit 1
}
grep -q "^info service_listing view=.* path=$UWORK cursor=[0-9]* entries=3 lines=3" "$UNIFIED_DIR/script2.out" || {
  echo "test: unified host Dir listing metadata missing" >&2
  grep '^info service_listing ' "$UNIFIED_DIR/script2.out" >&2 || true
  exit 1
}
grep -q "script_step .*command=dir enter .*active_kind=listing active_title=\"Dir $UWORK/sub\"" "$UNIFIED_DIR/script2.out" || {
  echo "test: unified host Dir enter navigation failed" >&2
  grep 'script_step ' "$UNIFIED_DIR/script2.out" >&2 || true
  exit 1
}
grep -q "^info service_listing view=.* path=$UWORK/sub .*entries=1 lines=1" "$UNIFIED_DIR/script2.out" || {
  echo "test: unified host Dir sub listing (entry-only) mismatch" >&2
  grep '^info service_listing ' "$UNIFIED_DIR/script2.out" >&2 || true
  exit 1
}
grep -q "script_step .*command=dir open current .*active_kind=editable active_title=\"$UWORK/parser.go\"" "$UNIFIED_DIR/script2.out" || {
  echo "test: unified host Dir open selected file failed" >&2
  grep 'script_step ' "$UNIFIED_DIR/script2.out" >&2 || true
  exit 1
}
grep -Fq 'HOSTDIR' "$UWORK/parser.go" || {
  echo "test: unified host Dir-open file edit/save failed" >&2
  cat "$UWORK/parser.go" >&2 || true
  exit 1
}
grep -q "script_step .*command=focus $UWORK .*active_kind=listing active_title=\"Dir $UWORK\"" "$UNIFIED_DIR/script2.out" || {
  echo "test: unified host Dir return/focus failed" >&2
  exit 1
}
check_ppm_ink "$USTEPS2/step-01.ppm" 800 400 100
check_ppm_ink "$USTEPS2/step-16.ppm" 800 400 100

# External filesystem changes appear after the host routes dir refresh.
printf 'brand new\n' >"$UWORK/fresh.txt"
printf 'second new\n' >"$UWORK/fresh2.txt"
rm -f "$UWORK/notes.txt"
run_unified_host script3 "$UNIFIED_DIR/script3.txt" "$USTEPS3"
grep -q "^info service_listing view=.* path=$UWORK cursor=[0-9]* entries=4 lines=4" "$UNIFIED_DIR/script3.out" || {
  echo "test: unified host Dir refresh did not reflect external create/delete" >&2
  grep '^info service_listing ' "$UNIFIED_DIR/script3.out" >&2 || true
  cat "$UNIFIED_DIR/script3.out" >&2 || true
  exit 1
}
check_ppm_ink "$USTEPS3/step-02.ppm" 800 400 100
if cmp -s "$UNIFIED_DIR/script2.ppm" "$UNIFIED_DIR/script3.ppm"; then
  echo "test: unified host Dir refresh PPM did not change after external files" >&2
  exit 1
fi
echo "test: PASS Dir listing move/select/open/enter/up/back/sort/edit/refresh under Weston"

# Host window detach left context alive; token stays out of logs; explicit quit.
if grep -Fq "$UTOKEN_VALUE" "$UNIFIED_DIR"/*.out "$UNIFIED_DIR"/*.err "$UNIFIED_DIR"/svc.* "$UWORK/parser.go"; then
  echo "test: unified capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: unified context died after host detach" >&2; exit 1; }
cat >"$UNIFIED_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$USOCK" --token-file "$UTOKEN" --role command \
  --session ses_unified_quit <"$UNIFIED_DIR/quit.jsonl" >"$UNIFIED_DIR/agent-quit.out" 2>"$UNIFIED_DIR/agent-quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: unified service quit exit want 0 got $rc" >&2; cat "$UNIFIED_DIR/svc.err" >&2; exit 1; }
[ ! -e "$USOCK" ] || { echo "test: unified context socket not removed after quit" >&2; exit 1; }
[ ! -e "$UTOKEN" ] || { echo "test: unified auto token not removed after quit" >&2; exit 1; }
grep -q '"adapter":"fake-opencode"' "$UNIFIED_DIR/agent-quit.out" || {
  echo "test: unified service lifecycle missing fixture adapter" >&2
  cat "$UNIFIED_DIR/agent-quit.out" >&2 || true
  exit 1
}
echo "test: PASS unified multi-client context detach/token/lifecycle cleanup"

