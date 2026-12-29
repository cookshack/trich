#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 246. Code under-bar token/context strip: no guessed `0%` placeholder while
# step usage is unknown/unrestored; show `T:<tokens> <pct>%` once tokens and
# the model catalog limit are both known.
C246_DIR="$TMP/context246"
C246_RT="$C246_DIR/runtime"
C246_WORK="$C246_DIR/work"
C246_SOCK="$C246_RT/context.sock"
C246_TOKEN="$C246_RT/token"
C246_FIXTURE="$C246_DIR/events.jsonl"
mkdir -p "$C246_RT" "$C246_WORK"
chmod 700 "$C246_RT"
printf 'package parser\n' >"$C246_WORK/parser.go"
cat >"$C246_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_empty","title":"No tokens yet","agent":"build"}}
{"type":"session.model.selected","data":{"sessionID":"ses_empty","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
{"type":"session.created","data":{"sessionID":"ses_tokens","title":"With tokens","agent":"build"}}
{"type":"session.model.selected","data":{"sessionID":"ses_tokens","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
{"type":"session.step.ended","data":{"sessionID":"ses_tokens","assistantMessageID":"msg_1","tokens":{"input":1000,"output":600}}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C246_RT" --work "$C246_WORK" \
  --context-id ctx-host-context246 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C246_FIXTURE" \
  >"$C246_DIR/svc.out" 2>"$C246_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C246_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 246 service exited early" >&2
    cat "$C246_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C246_SOCK" ] || {
  echo "test: 246 service socket missing" >&2
  cat "$C246_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$C246_DIR/script.txt" <<'EOF'
focus ses_empty
focus ses_tokens
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C246_SOCK" --token-file "$C246_TOKEN" --role edit \
  --exit-after-ready --script "$C246_DIR/script.txt" \
  --ppm "$C246_DIR/context246.ppm" --width 800 --height 400 --no-syntax \
  >"$C246_DIR/out" 2>"$C246_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 246 host exited $rc" >&2
  cat "$C246_DIR/out" "$C246_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C246_DIR/err" || {
  echo "test: 246 host missing ready stage" >&2
  cat "$C246_DIR/err" >&2 || true
  exit 1
}
node - "$C246_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 246 ' + m); process.exit(1) }
if (!lines.some(l => /^info host_code_tokens .* session=ses_empty tokens=0 context_limit=200000 text=""$/.test(l)))
  fail('empty session should omit context % (no guessed 0%): ' + JSON.stringify(lines.filter(l => l.startsWith('info host_code_tokens'))))
if (lines.some(l => /^info host_code_tokens .* session=ses_empty .* text="0%"$/.test(l)))
  fail('empty session still showed guessed 0%')
if (!lines.some(l => /^info host_code_tokens .* session=ses_tokens tokens=1600 context_limit=200000 text="T:1600 1%"$/.test(l)))
  fail('tokens session missing T:1600 1%: ' + JSON.stringify(lines.filter(l => l.startsWith('info host_code_tokens'))))
console.log('  Code token strip omits unknown-usage % and renders T:pct with usage PASS')
NODE
check_ppm_ink "$C246_DIR/context246.ppm" 800 400 50
echo "test: PASS 246 Code token strip context % only with known usage"
