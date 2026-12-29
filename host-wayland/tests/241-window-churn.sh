#!/bin/sh
# weight: 2500 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 241: Live seq churn from an unrelated file watcher must not stall or drop
# Code window actions. view-scroll and code-prompt are window-origin UI ops
# rebased onto the newest service state instead of spinning through base_seq
# conflicts; Space/Backspace page scrolls use the async frame-paced scroll
# pipeline in the interactive event loop.

W_DIR="$TMP/window-churn"
W_RUNTIME="$W_DIR/runtime"
W_WORK="$W_DIR/work"
W_SOCK="$W_RUNTIME/context.sock"
W_TOKEN="$W_RUNTIME/token"
W_HOME="$W_DIR/home"
mkdir -p "$W_RUNTIME" "$W_WORK" "$W_HOME/.config"
chmod 700 "$W_RUNTIME"

printf 'watched initial\n' >"$W_WORK/watched.txt"
touch -d @1700000000 "$W_WORK/watched.txt"
{
  printf '{"type":"server.connected","data":{}}\n'
  printf '{"type":"session.created","data":{"sessionID":"ses_main","title":"Churn Code","agent":"build"}}\n'
  printf '{"type":"session.execution.started","data":{"sessionID":"ses_main"}}\n'
  i=1
  while [ "$i" -le 90 ]; do
    printf '{"type":"session.synthetic","data":{"sessionID":"ses_main","text":"body","description":"churn code line %02d"}}\n' "$i"
    i=$((i + 1))
  done
} >"$W_DIR/code.events.jsonl"

"$GO_WRAPPER" --service socket --runtime-dir "$W_RUNTIME" --work "$W_WORK" \
  --context-id ctx-window-churn --role command --subscribe-queue 8 \
  --response-queue 128 --dir-watch-interval 0 --file-watch-interval 1 \
  --opencode-fixture "$W_DIR/code.events.jsonl" \
  >"$W_DIR/svc.out" 2>"$W_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$W_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 241 service exited early" >&2
    cat "$W_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$W_SOCK" ] || {
  echo "test: 241 socket missing" >&2
  cat "$W_DIR/svc.err" >&2 || true
  exit 1
}
W_TOKEN_VALUE=$(cat "$W_TOKEN")

cat >"$W_DIR/setup.txt" <<'SETUP'
focus ses_main
pane split horizontal
open-file watched.txt 1 1
focus ses_main
SETUP
cat >"$W_DIR/bench.txt" <<'BENCH'
30 keyseq Space
30 keyseq Space
30 keyseq Backspace
40 keyseq Enter
30 text churn prompt
30 keyseq Enter
100 finish
BENCH

cat >"$W_DIR/touch-loop.mjs" <<'TOUCH'
import Fs from 'node:fs'
const file = process.argv[2]
const ready = process.argv[3]
const stop = process.argv[4]
const until = Date.now() + 15000
let i = 0
function tick() {
  if (Fs.existsSync(stop) || Date.now() > until)
    process.exit(0)
  i++
  const t = (i % 2) ? 1700000002 : 1700000000
  try { Fs.utimesSync(file, t, t) } catch {}
  if (i === 1)
    Fs.writeFileSync(ready, 'ready\n')
  setTimeout(tick, 1)
}
tick()
TOUCH
rm -f "$W_DIR/touch-ready" "$W_DIR/touch-stop"
node "$W_DIR/touch-loop.mjs" "$W_WORK/watched.txt" \
  "$W_DIR/touch-ready" "$W_DIR/touch-stop" >/dev/null 2>&1 &
TOUCH_PID=$!
i=0
while [ ! -e "$W_DIR/touch-ready" ] && [ "$i" -lt 500 ]; do
  kill -0 "$TOUCH_PID" 2>/dev/null || break
  sleep 0.01
  i=$((i + 1))
done
[ -e "$W_DIR/touch-ready" ] || {
  echo "test: 241 touch loop did not start" >&2
  exit 1
}

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  HOME="$W_HOME" XDG_CONFIG_HOME="$W_HOME/.config" \
  XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
  XDG_CURRENT_DESKTOP= \
  timeout 25 "$BIN" --socket "$W_SOCK" --token-file "$W_TOKEN" \
  --role edit --width 900 --height 440 --windowed-view \
  --script "$W_DIR/setup.txt" --latency-bench "$W_DIR/bench.txt" \
  >"$W_DIR/host.out" 2>"$W_DIR/host.err"
w_rc=$?
set -e
: > "$W_DIR/touch-stop"
wait "$TOUCH_PID" 2>/dev/null || true
if [ "$w_rc" -ne 0 ]; then
  echo "test: 241 host exited $w_rc" >&2
  cat "$W_DIR/host.out" "$W_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$W_DIR/host.err" || {
  echo "test: 241 missing ready stage" >&2
  cat "$W_DIR/host.err" >&2 || true
  exit 1
}
if grep -q '^info warning=service_wait_timeout' "$W_DIR/host.out" ||
   grep -q '^info host_detach reason=latency_bench_timeout' "$W_DIR/host.out"; then
  echo "test: 241 service timeout under churn" >&2
  grep -E 'service_wait_timeout|latency_bench_timeout' "$W_DIR/host.out" >&2 || true
  exit 1
fi
conflict_ids=$(grep '^info window_request .* op=\(view-scroll\|code-prompt\) ' \
  "$W_DIR/host.out" | sed -n 's/.* id=\(w[0-9]*\) .*/\1/p')
for wid in $conflict_ids; do
  if grep -q "^info service_response id=$wid .*code=conflict" "$W_DIR/host.out"; then
    echo "test: 241 scroll/prompt request $wid conflicted under churn" >&2
    grep -E "id=$wid |op=(view-scroll|code-prompt)" "$W_DIR/host.out" | tail -10 >&2 || true
    exit 1
  fi
done
grep -q '^info host_prompt_result kind=code-prompt action=submit .*ok=1 response_ok=1 code=$' \
  "$W_DIR/host.out" || {
  echo "test: 241 code prompt submit did not succeed under churn" >&2
  grep -E 'host_prompt_result|host_prompt |op=code-prompt' "$W_DIR/host.out" | tail -30 >&2 || true
  cat "$W_DIR/host.err" >&2 || true
  exit 1
}
grep -q '^info window_request id=w[0-9]* op=code-prompt base_seq=-1 ' \
  "$W_DIR/host.out" || {
  echo "test: 241 code prompt did not omit stale base_seq" >&2
  grep 'op=code-prompt' "$W_DIR/host.out" >&2 || true
  exit 1
}
grep -q '^info host_scroll_async action=send .* dy=[1-9][0-9]* dx=0 ' \
  "$W_DIR/host.out" || {
  echo "test: 241 Code Space did not use async scroll" >&2
  grep 'host_scroll_async\|host_scroll ' "$W_DIR/host.out" | tail -20 >&2 || true
  exit 1
}
grep -q '^info host_scroll_async action=send .* dy=-[1-9][0-9]* dx=0 ' \
  "$W_DIR/host.out" || {
  echo "test: 241 Code Backspace did not use async scroll" >&2
  grep 'host_scroll_async\|host_scroll ' "$W_DIR/host.out" | tail -20 >&2 || true
  exit 1
}
if grep -q '^info host_scroll_async action=complete .* ok=0 ' \
  "$W_DIR/host.out"; then
  echo "test: 241 async scroll failed under churn" >&2
  grep 'host_scroll_async action=complete' "$W_DIR/host.out" >&2 || true
  exit 1
fi
if ! grep -q '^info service_event .*audit_source=file-watch' "$W_DIR/host.out"; then
  echo "test: 241 churn did not produce file-watch service events" >&2
  grep -E 'service_event|service_dev' "$W_DIR/host.out" | tail -20 >&2 || true
  exit 1
fi
if grep -Fq "$W_TOKEN_VALUE" "$W_DIR/host.out" "$W_DIR/host.err"; then
  echo "test: 241 capability token leaked" >&2
  exit 1
fi
echo "test: PASS window request churn scroll/prompt rebase"
