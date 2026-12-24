#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 5. M3-T5 restore/reattach: save a context restore file with Code main+subagent
#    and an editable file in a split layout, stop the service (simulating a
#    window/service restart with surviving opencode fixture state), restart
#    with --restore-file, attach a host immediately (restored editor/layout
#    first frame, Code views pending async reattach), then reattach Code and
#    steer + edit/search/save through the host. Also proves window detach does
#    not kill the context and the token never enters restore files/logs.
REST_DIR="$TMP/restore"
RRUNTIME="$REST_DIR/runtime"
RWORK="$REST_DIR/work"
RRESTORE="$REST_DIR/restore.json"
RSOCK="$RRUNTIME/context.sock"
RTOKEN="$RRUNTIME/token"
RSTEPS="$REST_DIR/steps"
mkdir -p "$RRUNTIME" "$RWORK" "$RSTEPS"
chmod 700 "$RRUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$RWORK/parser.go"
printf 'notes\n' >"$RWORK/notes.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$RRUNTIME" --work "$RWORK" \
  --context-id ctx-host-restore --role command --subscribe-queue 8 \
  --response-queue 32 --opencode-fixture "$ROOT/logic-go/fixtures/opencode-session.events.jsonl" \
  --restore-file "$RRESTORE" >"$REST_DIR/svc1.out" 2>"$REST_DIR/svc1.err" &
SVC_PID=$!
i=0
while [ ! -S "$RSOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: restore save service exited early" >&2
    cat "$REST_DIR/svc1.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RSOCK" ] || { echo "test: restore save socket did not appear" >&2; cat "$REST_DIR/svc1.err" >&2 || true; exit 1; }
FIRST_TOKEN_VALUE=$(cat "$RTOKEN")
cat >"$REST_DIR/build.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-file","path":"parser.go","line":4,"col":2}}
{"op":"raw","request":{"op":"pane","action":"split","orientation":"vertical","session":"ses_main"}}
{"op":"raw","request":{"op":"focus","session":"ses_sub"}}
{"op":"raw","request":{"op":"focus","path":"parser.go"}}
{"op":"raw","request":{"op":"focus","session":"ses_main"}}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$RSOCK" --token-file "$RTOKEN" --role command \
  --session ses_host_restore_build <"$REST_DIR/build.jsonl" \
  >"$REST_DIR/build.out" 2>"$REST_DIR/build.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: restore save service quit exit $rc" >&2; cat "$REST_DIR/svc1.err" >&2 || true; exit 1; }
[ -s "$RRESTORE" ] || { echo "test: restore file not written by host build" >&2; cat "$REST_DIR/build.out" >&2 || true; exit 1; }
[ "$(stat -c %a "$RRESTORE")" = 600 ] || { echo "test: restore file mode not 600" >&2; exit 1; }
[ ! -e "$RSOCK" ] || { echo "test: restore save socket not cleaned" >&2; exit 1; }
grep -q '"schema":"trich-restore"' "$REST_DIR/build.out" || {
  echo "test: restore-save response missing schema" >&2
  cat "$REST_DIR/build.out" >&2 || true
  exit 1
}
grep -q '"views":4' "$REST_DIR/build.out" || {
  echo "test: restore-save response view count mismatch" >&2
  cat "$REST_DIR/build.out" >&2 || true
  exit 1
}
# Restart the context service with the restore file + surviving fixture
# (reattach delayed 500 ms so the restored first frame is observably pending).
"$GO_WRAPPER" --service socket --runtime-dir "$RRUNTIME" --work "$RWORK" \
  --context-id ctx-host-restore --role command --subscribe-queue 8 \
  --response-queue 32 --opencode-fixture "$ROOT/logic-go/fixtures/opencode-session.events.jsonl" \
  --restore-file "$RRESTORE" --opencode-reattach-delay 500 \
  --opencode-reattach-timeout 2000 >"$REST_DIR/svc2.out" 2>"$REST_DIR/svc2.err" &
SVC_PID=$!
i=0
while [ ! -S "$RSOCK" ] && [ "$i" -lt 50 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: restored service exited early" >&2
    cat "$REST_DIR/svc2.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RSOCK" ] || { echo "test: restored socket did not appear" >&2; cat "$REST_DIR/svc2.err" >&2 || true; exit 1; }
RTOKEN_VALUE=$(cat "$RTOKEN")
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$RSOCK" --token-file "$RTOKEN" --role edit \
  --exit-after-ready --ppm "$REST_DIR/restored.ppm" \
  --width 800 --height 320 >"$REST_DIR/first.out" 2>"$REST_DIR/first.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: restored first host exited $rc" >&2; cat "$REST_DIR/first.out" "$REST_DIR/first.err" >&2 || true; exit 1; }
grep -q '^info service_layout schema=1 .* panes=2 .*active_kind=external-stream active_title="Code: Fix parser"' "$REST_DIR/first.out" || {
  echo "test: restored first host did not render split layout/Code focus" >&2
  grep '^info service_layout ' "$REST_DIR/first.out" >&2 || true
  cat "$REST_DIR/first.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-1 session=ses_main .*reattach=pending' "$REST_DIR/first.out" || {
  echo "test: restored first host main Code not pending async reattach" >&2
  grep '^info service_external ' "$REST_DIR/first.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-2 session=ses_sub .*reattach=pending' "$REST_DIR/first.out" || {
  echo "test: restored first host subagent not pending async reattach" >&2
  grep '^info service_external ' "$REST_DIR/first.out" >&2 || true
  exit 1
}
grep -q '^info service_surface view=view-3 kind=editable surface=document buffer=parser.go modified=0 point_line=3 point_col=1' "$REST_DIR/first.out" || {
  echo "test: restored first host did not render editable buffer/point" >&2
  grep '^info service_surface ' "$REST_DIR/first.out" >&2 || true
  exit 1
}
check_ppm_ink "$REST_DIR/restored.ppm" 800 320 100
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: restored service died on host detach" >&2; exit 1; }

# Wait for async Code/subagent reattach, then host script steers Code and
# edits/search/saves parser.go in the restored context.
sleep 0.8
cat >"$REST_DIR/script.txt" <<'EOF'
focus ses_main
code-steer ses_main restored host steer
open-file parser.go 1 1
text // restored-host\n
key C-s
text parse
key Enter
save
focus ses_main
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$RSOCK" --token-file "$RTOKEN" --role edit \
  --exit-after-ready --script "$REST_DIR/script.txt" \
  --ppm-step-dir "$RSTEPS" --ppm "$REST_DIR/after.ppm" \
  --width 800 --height 320 >"$REST_DIR/after.out" 2>"$REST_DIR/after.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: restored host script exited $rc" >&2; cat "$REST_DIR/after.out" "$REST_DIR/after.err" >&2 || true; exit 1; }
if grep -q 'response_ok=0' "$REST_DIR/after.out"; then
  echo "test: restored host script had rejected action" >&2
  grep 'script_step .*response_ok=0' "$REST_DIR/after.out" >&2 || true
  exit 1
fi
grep -q '^info service_external view=view-1 session=ses_main .*status=busy .*reattach=attached' "$REST_DIR/after.out" || {
  echo "test: restored host did not see main Code reattach attached" >&2
  grep '^info service_external ' "$REST_DIR/after.out" >&2 || true
  grep '^info service_external ' "$REST_DIR/first.out" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-2 session=ses_sub .*status=done .*reattach=attached' "$REST_DIR/after.out" || {
  echo "test: restored host did not see subagent reattach attached/done" >&2
  grep '^info service_external ' "$REST_DIR/after.out" >&2 || true
  exit 1
}
grep -q 'window_request .* op=code-steer .*"session":"ses_main","text":"restored host steer"' "$REST_DIR/after.out" || {
  echo "test: restored host did not route Code steer" >&2
  grep 'window_request ' "$REST_DIR/after.out" >&2 || true
  exit 1
}
grep -q 'script_step .*command=save .*active_kind=editable active_title="parser.go"' "$REST_DIR/after.out" || {
  echo "test: restored host file edit/save step failed" >&2
  grep 'script_step ' "$REST_DIR/after.out" >&2 || true
  exit 1
}
grep -Fq '// restored-host' "$RWORK/parser.go" || {
  echo "test: restored host edit/save did not write parser.go" >&2
  cat "$RWORK/parser.go" >&2 || true
  exit 1
}
[ -s "$RSTEPS/step-01.ppm" ] || { echo "test: restored host did not dump script PPM steps" >&2; exit 1; }
check_ppm_ink "$RSTEPS/step-01.ppm" 800 320 100
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: restored service died after host script/detach" >&2; exit 1; }
if grep -Fq "$RTOKEN_VALUE" "$REST_DIR"/*.out "$REST_DIR"/*.err "$REST_DIR/svc2.out" "$REST_DIR/svc2.err" "$RRESTORE" "$RWORK/parser.go"; then
  echo "test: restored context token leaked into output/log/restore/workspace" >&2
  exit 1
fi
if [ -n "$FIRST_TOKEN_VALUE" ] && grep -Fq "$FIRST_TOKEN_VALUE" "$RRESTORE"; then
  echo "test: first context token leaked into restore file" >&2
  exit 1
fi
if grep -q '"token"' "$RRESTORE"; then
  echo "test: restore file contains token key" >&2
  exit 1
fi
cat >"$REST_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$RSOCK" --token-file "$RTOKEN" --role command \
  --session ses_host_restore_quit <"$REST_DIR/quit.jsonl" \
  >"$REST_DIR/quit.out" 2>"$REST_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: restored service quit exit $rc" >&2; cat "$REST_DIR/svc2.err" >&2 || true; exit 1; }
[ ! -e "$RSOCK" ] && [ ! -e "$RTOKEN" ] || { echo "test: restored service cleanup incomplete" >&2; exit 1; }
grep -q '"restore_loaded":true' "$REST_DIR/quit.out" || {
  echo "test: restored lifecycle status missing restore_loaded" >&2
  cat "$REST_DIR/quit.out" >&2 || true
  exit 1
}
echo "test: PASS restore/reattach split layout + editor buffer + Code/subagent + host steer/edit/save"

