#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 208. Bred parity `s` (`skip question or stop`) in focused Code buffers:
# a pending question is skipped, otherwise the first `s` arms a 5s confirmation
# ("Again to stop agent") for the focused session/lane and the second `s`
# sends `code-interrupt` for that exact session. Covers main, running lane,
# command registry, no interruption on the first press, and PPM/status evidence.
C208_DIR="$TMP/code208"
C208_RT="$C208_DIR/runtime"
C208_WORK="$C208_DIR/work"
C208_SOCK="$C208_RT/context.sock"
C208_TOKEN="$C208_RT/token"
C208_FIXTURE="$C208_DIR/stop.events.jsonl"
C208_STEPS="$C208_DIR/steps"
mkdir -p "$C208_RT" "$C208_WORK" "$C208_STEPS"
chmod 700 "$C208_RT"
printf 'package parser\n' >"$C208_WORK/parser.go"
cat >"$C208_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main stop","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_r","name":"subagent","input":{"description":"running lane","agent":"explore","prompt":"Work"},"metadata":{"sessionID":"ses_call_r"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_call_r","parentID":"ses_main","title":"running lane","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_call_r"}}
{"type":"session.created","data":{"sessionID":"ses_q","title":"Question stop","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_q"}}
{"type":"form.created","data":{"sessionID":"ses_q","form":{"id":"form_1","title":"Choose scope","fields":[{"key":"scope","title":"Scope","description":"Which files?","type":"select","options":[{"value":"all","label":"All"},{"value":"changed","label":"Changed"}]}]}}}
{"type":"session.created","data":{"sessionID":"ses_cmd","title":"Command stop","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_cmd"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C208_RT" --work "$C208_WORK" \
  --context-id ctx-host-code208 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C208_FIXTURE" \
  >"$C208_DIR/svc.out" 2>"$C208_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C208_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 208 service exited early" >&2
    cat "$C208_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C208_SOCK" ] || {
  echo "test: 208 service socket missing" >&2
  cat "$C208_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$C208_DIR/script.txt" <<'EOF'
focus ses_q
key s
focus ses_main
key s
key s
focus ses_call_r
key s
key s
focus ses_cmd
command run skip question or stop
command run skip question or stop
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C208_SOCK" --token-file "$C208_TOKEN" --role edit \
  --exit-after-ready --script "$C208_DIR/script.txt" \
  --ppm "$C208_DIR/code208.ppm" --ppm-step-dir "$C208_STEPS" \
  --width 800 --height 400 --no-syntax \
  >"$C208_DIR/out" 2>"$C208_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 208 host exited $rc" >&2
  cat "$C208_DIR/out" "$C208_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C208_DIR/err" || {
  echo "test: 208 host missing ready stage" >&2
  cat "$C208_DIR/err" >&2 || true
  exit 1
}
node - "$C208_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 208 ' + m); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing: ' + JSON.stringify(lines.filter(l => /host_code_stop|code-interrupt|Again to stop|Stopped agent/.test(l))))
}
// Pending question: s skips it through the existing code-question cancel path,
// without arming/stopping the agent.
one(/^info host_code_stop action=skip_question session=ses_q form=form_1 result=skipped ok=1 no_mutation=0 source=key$/, 'skip question log')
one(/^info window_request .* op=code-question .*fields="session":"ses_q","form_id":"form_1","cancel":true$/, 'skip question cancel request')
one(/^info host_code_stop action=arm session=ses_main timeout_ms=5000 result=armed ok=1 no_mutation=1 source=key$/, 'main first s arms')
one(/^info host_yell .* text="Again to stop agent"$/, 'first s confirmation yell')
one(/^info host_code_stop action=stop session=ses_main result=interrupted ok=1 no_mutation=0 source=key$/, 'main second s stops')
one(/^info window_request .* op=code-interrupt .*fields="session":"ses_main"$/, 'main code-interrupt request')
one(/^info host_yell .* text="Stopped agent"$/, 'second s stopped yell')
one(/^info host_code_stop action=arm session=ses_call_r timeout_ms=5000 result=armed ok=1 no_mutation=1 source=key$/, 'lane first s arms')
one(/^info host_code_stop action=stop session=ses_call_r result=interrupted ok=1 no_mutation=0 source=key$/, 'lane second s stops')
one(/^info window_request .* op=code-interrupt .*fields="session":"ses_call_r"$/, 'lane code-interrupt request')
one(/^info host_code_stop action=arm session=ses_cmd timeout_ms=5000 result=armed ok=1 no_mutation=1 source=key$/, 'command first s arms')
one(/^info host_code_stop action=stop session=ses_cmd result=interrupted ok=1 no_mutation=0 source=key$/, 'command second s stops')
one(/^info window_request .* op=code-interrupt .*fields="session":"ses_cmd"$/, 'command code-interrupt request')
function count(re) { return lines.filter(l => re.test(l)).length }
if (count(/^info window_request .* op=code-interrupt /) !== 3)
  fail('expected exactly 3 code-interrupt requests, got ' + count(/^info window_request .* op=code-interrupt /))
if (count(/^info window_request .* op=code-interrupt .*fields="session":"ses_q"/) !== 0)
  fail('question skip sent code-interrupt')
if (count(/^info host_yell .* text="Again to stop agent"$/) !== 3)
  fail('expected 3 arm yells, got ' + count(/^info host_yell .* text="Again to stop agent"$/))
if (count(/^info host_yell .* text="Stopped agent"$/) !== 3)
  fail('expected 3 stopped yells, got ' + count(/^info host_yell .* text="Stopped agent"$/))
console.log('  Code s skip-question / double-s stop assertions PASS')
NODE
check_ppm_ink "$C208_DIR/code208.ppm" 800 400 50
if cmp -s "$C208_STEPS/step-03.ppm" "$C208_STEPS/step-04.ppm"; then
  echo "test: 208 arm/stop status PPM did not change" >&2
  exit 1
fi
echo "test: PASS 208 Code s skips question and s s confirms agent stop"
