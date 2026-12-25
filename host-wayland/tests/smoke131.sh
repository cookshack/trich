#!/bin/sh
set -eu
. "$(dirname "$0")/lib.sh"

D="$TMP/smoke"
R="$D/runtime"
W="$D/work"
S="$R/socket"
T="$R/token"
mkdir -p "$R" "$W" "$D/steps"
chmod 700 "$R"
printf 'alpha\n' > "$W/a.txt"
: > "$D/empty.events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$R" \
  --work "$W" --context-id ctx-smoke --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D/empty.events.jsonl" >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S" ] && [ "$i" -lt 300 ]; do sleep 0.02; i=$((i+1)); done
[ -S "$S" ] || { cat "$D/svc.err" >&2; exit 1; }
cat > "$D/script.txt" <<'SCRIPT'
open-file a.txt 1 1
command run ascii
ascii status
key v
ascii status
key g
key j
ascii next
key Escape
describe-key open
describe-key key C-x C-b
describe-key status
describe-key source
key s
describe-key status
key q
describe-key open
describe-key key C-q
describe-key status
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$S" --token-file "$T" --role edit \
  --exit-after-ready --script "$D/script.txt" \
  --ppm-step-dir "$D/steps" --ppm "$D/out.ppm" \
  --width 800 --height 400 >"$D/run.out" 2>"$D/run.err"
rc=$?
set -e
echo "host rc=$rc"
grep -E 'ascii_|describe_key_|script_step|host_status' "$D/run.out" | head -120
rm -f "$D/quit"
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' > "$D/quit.jsonl"
node "$AGENT_CLI" --socket "$S" --token-file "$T" --role command --session ses_smoke <"$D/quit.jsonl" >"$D/q.out" 2>"$D/q.err" || true
wait "$SVC_PID" || true
