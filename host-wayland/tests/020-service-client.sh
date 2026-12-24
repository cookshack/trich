#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 3. M3-T3 Wayland host as a client of an existing Go context socket:
#    attach/render structured view, host resize/window event, agent socket
#    edits visible live and after reattach, window close/detach survival,
#    token/role denial, conflict no-op, explicit lifecycle quit cleanup.
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.mjs"
CLIENT_DIR="$TMP/client"
CRUNTIME="$CLIENT_DIR/runtime"
CWORK="$CLIENT_DIR/work"
CSOCK="$CRUNTIME/context.sock"
CTOKEN="$CRUNTIME/token"

"$GO_WRAPPER" --help >/dev/null
mkdir -p "$CRUNTIME" "$CWORK"
chmod 700 "$CRUNTIME"
printf 'alpha\n' >"$CWORK/a.txt"
printf 'wrong-token\n' >"$CLIENT_DIR/wrong.token"
chmod 600 "$CLIENT_DIR/wrong.token"

"$GO_WRAPPER" --service socket --runtime-dir "$CRUNTIME" --work "$CWORK" \
  --context-id ctx-host-client --role command --subscribe-queue 4 \
  --response-queue 16 --dir-watch-interval 0 --file-watch-interval 0 \
  >"$CLIENT_DIR/svc.out" 2>"$CLIENT_DIR/svc.err" &
SVC_PID=$!

i=0
while [ ! -S "$CSOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: socket service exited early" >&2
    cat "$CLIENT_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
if [ ! -S "$CSOCK" ]; then
  echo "test: context socket did not appear" >&2
  cat "$CLIENT_DIR/svc.err" >&2 || true
  exit 1
fi
[ "$(stat -c %a "$CRUNTIME")" = 700 ] || { echo "test: runtime dir mode not 700" >&2; exit 1; }
[ "$(stat -c %a "$CSOCK")" = 600 ] || { echo "test: socket mode not 600" >&2; exit 1; }
[ "$(stat -c %a "$CTOKEN")" = 600 ] || { echo "test: token mode not 600" >&2; exit 1; }
CTOKEN_VALUE=$(cat "$CTOKEN")

run_agent_ok() {
  role=$1
  script=$2
  out=$3
  node "$AGENT_CLI" --socket "$CSOCK" --token-file "$CTOKEN" --role "$role" \
    --session "ses_host_$role" <"$script" >"$out" 2>"$out.err"
}

cat >"$CLIENT_DIR/open.jsonl" <<'EOF'
{"op":"hello"}
{"op":"open","path":"a.txt"}
EOF
run_agent_ok edit "$CLIENT_DIR/open.jsonl" "$CLIENT_DIR/agent-open.out"

# (a) Host attaches to already-running context socket and renders its view.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$CSOCK" --token-file "$CTOKEN" \
  --exit-after-ready --ppm "$CLIENT_DIR/host-a.ppm" \
  --width 800 --height 320 >"$CLIENT_DIR/host-a.out" 2>"$CLIENT_DIR/host-a.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: client host A exited $rc" >&2
  cat "$CLIENT_DIR/host-a.out" "$CLIENT_DIR/host-a.err" >&2 || true
  exit 1
fi
grep -q '^info service_attach .*role=edit .*auth=token' "$CLIENT_DIR/host-a.out" || {
  echo "test: host A did not attach/authenticate" >&2
  cat "$CLIENT_DIR/host-a.out" >&2
  exit 1
}
grep -q '^stage service_attach ' "$CLIENT_DIR/host-a.err" || {
  echo "test: host A missing service_attach stage" >&2
  cat "$CLIENT_DIR/host-a.err" >&2
  exit 1
}
grep -q '^info service_view .*buffer=a.txt' "$CLIENT_DIR/host-a.out" || {
  echo "test: host A did not render service view" >&2
  cat "$CLIENT_DIR/host-a.out" >&2
  exit 1
}
grep -Fq 'info service_text="alpha\n"' "$CLIENT_DIR/host-a.out" || {
  echo "test: host A view text missing alpha" >&2
  cat "$CLIENT_DIR/host-a.out" >&2
  exit 1
}
grep -q '^info window_event type=resize ' "$CLIENT_DIR/host-a.out" || {
  echo "test: host A did not send semantic resize event" >&2
  cat "$CLIENT_DIR/host-a.out" >&2
  exit 1
}
check_ppm_ink "$CLIENT_DIR/host-a.ppm" 800 320 100
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: context service died when host A exited" >&2
  exit 1
}
echo "test: PASS host attach/render from existing context socket"

# Wrong token is rejected cleanly (host exits 2; service stays alive).
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 15 "$BIN" --socket "$CSOCK" --token-file "$CLIENT_DIR/wrong.token" \
  --exit-after-ready >"$CLIENT_DIR/host-wrong.out" 2>"$CLIENT_DIR/host-wrong.err"
rc=$?
set -e
if [ "$rc" -ne 2 ]; then
  echo "test: wrong-token host exit want 2 got $rc" >&2
  cat "$CLIENT_DIR/host-wrong.out" "$CLIENT_DIR/host-wrong.err" >&2 || true
  exit 1
fi
if ! grep -q 'auth_failed' "$CLIENT_DIR/host-wrong.out" "$CLIENT_DIR/host-wrong.err"; then
  echo "test: wrong-token host did not report auth_failed" >&2
  cat "$CLIENT_DIR/host-wrong.out" "$CLIENT_DIR/host-wrong.err" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: service died after wrong token" >&2; exit 1; }

# (b) Headless agent edit after window close still works on the same context;
# then a live-attached host sees the next agent edit update its rendered view.
cat >"$CLIENT_DIR/edit1.jsonl" <<'EOF'
{"op":"hello"}
{"op":"key","keys":"A->"}
{"op":"type","text":"BETA\n"}
{"op":"save"}
EOF
run_agent_ok edit "$CLIENT_DIR/edit1.jsonl" "$CLIENT_DIR/agent-edit1.out"
printf 'alpha\nBETA\n' >"$CLIENT_DIR/expected-edit1"
cmp -s "$CWORK/a.txt" "$CLIENT_DIR/expected-edit1" || {
  echo "test: headless socket agent edit/save mismatch" >&2
  cat "$CWORK/a.txt" >&2
  exit 1
}

XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$CSOCK" --token-file "$CTOKEN" \
  --exit-on-external-update --ppm-final --ppm "$CLIENT_DIR/host-live.ppm" \
  --width 800 --height 320 >"$CLIENT_DIR/host-live.out" 2>"$CLIENT_DIR/host-live.err" &
HLIVE_PID=$!
i=0
while ! grep -q '^info service_attach ' "$CLIENT_DIR/host-live.out" 2>/dev/null ||
      ! grep -q '^info ppm=' "$CLIENT_DIR/host-live.out" 2>/dev/null; do
  if ! kill -0 "$HLIVE_PID" 2>/dev/null; then
    echo "test: live host exited before attach/first frame" >&2
    cat "$CLIENT_DIR/host-live.out" "$CLIENT_DIR/host-live.err" >&2 || true
    exit 1
  fi
  if [ "$i" -ge 200 ]; then
    echo "test: timed out waiting for live host attach" >&2
    cat "$CLIENT_DIR/host-live.out" "$CLIENT_DIR/host-live.err" >&2 || true
    kill -TERM "$HLIVE_PID" 2>/dev/null || true
    exit 1
  fi
  sleep 0.05
  i=$((i + 1))
done
cat >"$CLIENT_DIR/edit2.jsonl" <<'EOF'
{"op":"hello"}
{"op":"type","text":"AGENT"}
EOF
run_agent_ok edit "$CLIENT_DIR/edit2.jsonl" "$CLIENT_DIR/agent-edit2.out"
set +e
wait "$HLIVE_PID"
rc=$?
set -e
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: live host exited $rc" >&2
  cat "$CLIENT_DIR/host-live.out" "$CLIENT_DIR/host-live.err" >&2 || true
  exit 1
fi
grep -q '^info service_event .*audit_source=agent' "$CLIENT_DIR/host-live.out" || {
  echo "test: live host did not receive agent update event" >&2
  cat "$CLIENT_DIR/host-live.out" >&2
  exit 1
}
grep -Fq 'info service_text="alpha\nBETA\nAGENT"' "$CLIENT_DIR/host-live.out" || {
  echo "test: live host did not render updated agent edit" >&2
  cat "$CLIENT_DIR/host-live.out" >&2
  exit 1
}
grep -q '^info host_detach reason=external_update' "$CLIENT_DIR/host-live.out" || {
  echo "test: live host did not detach after external update" >&2
  cat "$CLIENT_DIR/host-live.out" >&2
  exit 1
}
check_ppm_ink "$CLIENT_DIR/host-live.ppm" 800 320 100
if cmp -s "$CLIENT_DIR/host-a.ppm" "$CLIENT_DIR/host-live.ppm"; then
  echo "test: live host PPM did not change after agent edit" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: service died after live host detach" >&2; exit 1; }
echo "test: PASS live agent socket edit rendered in attached host window"

# (c) New host window attaches after both windows detached and renders current view.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$CSOCK" --token-file "$CTOKEN" \
  --exit-after-ready --ppm "$CLIENT_DIR/host-c.ppm" \
  --width 800 --height 320 >"$CLIENT_DIR/host-c.out" 2>"$CLIENT_DIR/host-c.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: reattach host C exited $rc" >&2
  cat "$CLIENT_DIR/host-c.out" "$CLIENT_DIR/host-c.err" >&2 || true
  exit 1
fi
grep -Fq 'info service_text="alpha\nBETA\nAGENT"' "$CLIENT_DIR/host-c.out" || {
  echo "test: reattached host C did not render current agent-edited view" >&2
  cat "$CLIENT_DIR/host-c.out" >&2
  exit 1
}
check_ppm_ink "$CLIENT_DIR/host-c.ppm" 800 320 100
echo "test: PASS window detach/context survival/new host reattach current view"

# Host semantic input events (key/text/pointer/quit) carry source window and
# update the context; closing the host afterwards does not kill the service.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$CSOCK" --token-file "$CTOKEN" \
  --exit-after-ready --send-text "HOST" --send-point 10 --send-quit \
  >"$CLIENT_DIR/host-input.out" 2>"$CLIENT_DIR/host-input.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: host input event run exited $rc" >&2
  cat "$CLIENT_DIR/host-input.out" "$CLIENT_DIR/host-input.err" >&2 || true
  exit 1
fi
grep -q 'window_event type=apply .*event=\["type","HOST"\]' "$CLIENT_DIR/host-input.out" || {
  echo "test: host did not send text event" >&2
  cat "$CLIENT_DIR/host-input.out" >&2
  exit 1
}
grep -q 'window_event type=apply .*event=\["command","set-point","10"\]' "$CLIENT_DIR/host-input.out" || {
  echo "test: host did not send pointer set-point event" >&2
  cat "$CLIENT_DIR/host-input.out" >&2
  exit 1
}
grep -q 'window_event type=apply .*event=\["command","quit"\]' "$CLIENT_DIR/host-input.out" || {
  echo "test: host did not send quit event" >&2
  cat "$CLIENT_DIR/host-input.out" >&2
  exit 1
}
grep -Fq 'info service_text="alpha\nBETA\nAGENTHOST"' "$CLIENT_DIR/host-input.out" || {
  echo "test: host semantic input did not update rendered view" >&2
  cat "$CLIENT_DIR/host-input.out" >&2
  exit 1
}
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: service died after host window close/quit event" >&2; exit 1; }

# (d) Role/token enforcement on the same socket service.
cat >"$CLIENT_DIR/role-ro.jsonl" <<'EOF'
{"op":"hello"}
{"op":"view"}
{"op":"open","path":"a.txt"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
set +e
run_agent_ok read-only "$CLIENT_DIR/role-ro.jsonl" "$CLIENT_DIR/agent-ro.out"
rc_ro=$?
cat >"$CLIENT_DIR/role-edit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
{"op":"raw","request":{"op":"apply","event":["inject","shell","s1","id\n"]}}
{"op":"view"}
EOF
run_agent_ok edit "$CLIENT_DIR/role-edit.jsonl" "$CLIENT_DIR/agent-editdeny.out"
rc_ed=$?
set -e
[ "$rc_ro" -eq 3 ] || { echo "test: read-only agent exit want 3 got $rc_ro" >&2; cat "$CLIENT_DIR/agent-ro.out" >&2; exit 1; }
[ "$rc_ed" -eq 3 ] || { echo "test: edit-denied agent exit want 3 got $rc_ed" >&2; cat "$CLIENT_DIR/agent-editdeny.out" >&2; exit 1; }
grep -q '"code":"capability_denied"' "$CLIENT_DIR/agent-ro.out" || { echo "test: read-only edit not denied" >&2; cat "$CLIENT_DIR/agent-ro.out" >&2; exit 1; }
[ "$(grep -c '"code":"capability_denied"' "$CLIENT_DIR/agent-editdeny.out")" -eq 3 ] || {
  echo "test: edit lifecycle/quit/shell denial count mismatch" >&2
  cat "$CLIENT_DIR/agent-editdeny.out" >&2
  exit 1
}
# Read-only role also cannot edit through the host client.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 15 "$BIN" --socket "$CSOCK" --token-file "$CTOKEN" --role read-only \
  --exit-after-ready --send-text "RODENIED"   >"$CLIENT_DIR/host-ro.out" 2>"$CLIENT_DIR/host-ro.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: read-only host attach exit $rc" >&2; cat "$CLIENT_DIR/host-ro.out" "$CLIENT_DIR/host-ro.err" >&2; exit 1; }
grep -q 'id=w1 ok=0 .*code=capability_denied' "$CLIENT_DIR/host-ro.out" || {
  echo "test: read-only host edit not denied" >&2
  cat "$CLIENT_DIR/host-ro.out" >&2
  exit 1
}

# (e) Conflict handling stays structured/no-op over the socket service.
cp "$CWORK/a.txt" "$CLIENT_DIR/before-conflict"
cat >"$CLIENT_DIR/conflict.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"apply","event":["type","STALE"],"base_seq":0}}
{"op":"state"}
EOF
set +e
run_agent_ok edit "$CLIENT_DIR/conflict.jsonl" "$CLIENT_DIR/agent-conflict.out"
rc_conf=$?
set -e
[ "$rc_conf" -eq 3 ] || { echo "test: conflict agent exit want 3 got $rc_conf" >&2; cat "$CLIENT_DIR/agent-conflict.out" >&2; exit 1; }
grep -q '"code":"conflict"' "$CLIENT_DIR/agent-conflict.out" || { echo "test: missing structured conflict" >&2; cat "$CLIENT_DIR/agent-conflict.out" >&2; exit 1; }
node -e '
const fs = require("fs")
const lines = fs.readFileSync(process.argv[1], "utf8").trim().split("\n").map(l => JSON.parse(l))
const conflict = lines.find(o => o.code === "conflict")
const state = lines[lines.length - 1]
if (!conflict || !state.ok || conflict.current_seq !== state.seq ||
    conflict.seq !== state.seq || state.view.buffer.text.includes("STALE"))
  process.exit(1)
' "$CLIENT_DIR/agent-conflict.out" || {
  echo "test: conflict mutated context state" >&2
  cat "$CLIENT_DIR/agent-conflict.out" >&2
  exit 1
}
cmp -s "$CWORK/a.txt" "$CLIENT_DIR/before-conflict" || {
  echo "test: conflict changed workspace" >&2
  exit 1
}
echo "test: PASS role/token enforcement + structured conflict no-op"

# Token never appears in any host/agent/service output, snapshot or log.
if grep -Fq "$CTOKEN_VALUE" "$CLIENT_DIR"/*.out "$CLIENT_DIR"/*.err "$CWORK/a.txt"; then
  echo "test: capability token leaked into output/log/workspace" >&2
  exit 1
fi

# Explicit command-role lifecycle status + quit shuts service and cleans socket/token.
cat >"$CLIENT_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
run_agent_ok command "$CLIENT_DIR/quit.jsonl" "$CLIENT_DIR/agent-quit.out"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: service quit exit want 0 got $rc" >&2; cat "$CLIENT_DIR/svc.err" >&2; exit 1; }
[ ! -e "$CSOCK" ] || { echo "test: context socket not removed after quit" >&2; exit 1; }
[ ! -e "$CTOKEN" ] || { echo "test: auto token not removed after quit" >&2; exit 1; }
grep -q '"lifecycle":"running"' "$CLIENT_DIR/agent-quit.out" || { echo "test: lifecycle status missing" >&2; cat "$CLIENT_DIR/agent-quit.out" >&2; exit 1; }
grep -q '"quitting":true' "$CLIENT_DIR/agent-quit.out" || { echo "test: explicit quit response missing" >&2; cat "$CLIENT_DIR/agent-quit.out" >&2; exit 1; }
echo "test: PASS client host attach/live-update/reattach/roles/conflict/quit (socket $(stat -c %a "$CRUNTIME" 2>/dev/null || true))"
attach_ms=$(sed -n 's/^stage service_attach ms=\([0-9.]*\) .*/\1/p' "$CLIENT_DIR/host-a.err" | head -n 1)
ready_ms=$(sed -n 's/^stage ready ms=\([0-9.]*\) .*/\1/p' "$CLIENT_DIR/host-a.err" | head -n 1)
echo "test: client host timing attach_ms=$attach_ms ready_ms=$ready_ms"

