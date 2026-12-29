#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 233. Code question custom input shared-editor bindings (word motion M-f/
# M-b, C-a/C-e, C-k/C-y etc.) and cancelled-question transcript record:
# Esc unfocuses custom, second Esc cancels pending question; service cancel
# leaves a disabled record block "▣ Questions (cancelled)" with fields and
# no further requests; PPM/log/token evidence.
Q233_DIR="$TMP/codeq233"
Q233_RT="$Q233_DIR/runtime"
Q233_WORK="$Q233_DIR/work"
Q233_SOCK="$Q233_RT/context.sock"
Q233_TOKEN="$Q233_RT/token"
Q233_FIXTURE="$Q233_DIR/question.events.jsonl"
Q233_STEPS="$Q233_DIR/steps"
mkdir -p "$Q233_RT" "$Q233_WORK" "$Q233_STEPS"
chmod 700 "$Q233_RT"
printf 'package parser\n' >"$Q233_WORK/parser.go"
cat >"$Q233_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_q","title":"Question editor","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_q"}}
{"type":"form.created","data":{"sessionID":"ses_q","form":{"id":"form_1","title":"Note","fields":[{"key":"note","title":"Note","description":"Write a note","type":"string","custom":true}]}}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$Q233_RT" --work "$Q233_WORK" \
  --context-id ctx-host-q233 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$Q233_FIXTURE" \
  >"$Q233_DIR/svc.out" 2>"$Q233_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$Q233_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 233 service exited early" >&2
    cat "$Q233_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$Q233_SOCK" ] || {
  echo "test: 233 context socket missing" >&2
  cat "$Q233_DIR/svc.err" >&2 || true
  exit 1
}
Q233_TOKEN_VALUE=$(cat "$Q233_TOKEN")

run_q233_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$Q233_DIR/$name-steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$Q233_SOCK" --token-file "$Q233_TOKEN" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$Q233_DIR/$name-steps" --ppm "$Q233_DIR/$name.ppm" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$Q233_DIR/$name.out" 2>"$Q233_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 233 host $name exited $rc" >&2
    cat "$Q233_DIR/$name.out" "$Q233_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$Q233_DIR/$name.err" || {
    echo "test: 233 host $name missing ready" >&2
    cat "$Q233_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$Q233_DIR/$name.out"; then
    echo "test: 233 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$Q233_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe reduced content-row span while the 5-row question block + 1-row
# separator are reserved.
printf 'focus ses_q\n' >"$Q233_DIR/probe.txt"
run_q233_host probe "$Q233_DIR/probe.txt"
node - "$Q233_DIR/probe.out" "$Q233_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const spans = [ ...text.matchAll(/^info service_layout .*viewport_row_span=(\d+)/gm) ]
if (!spans.length) throw new Error('missing viewport_row_span')
const span = Number(spans[spans.length - 1][1])
const start = span + 1 // one blank separator row above block
const customRow = start + 3
const actionsRow = start + 4
const lines = [
  'focus ses_q',
  'click active ' + customRow + ' 1',
  'text hello world',
  'key C-a',
  'key M-f',
  'key C-e',
  'text  end',
  'key C-a',
  'key C-k',
  'key C-y',
  'key Escape',
  'key Escape',
  'key a',
  'click active ' + actionsRow + ' 1',
]
fs.writeFileSync(Path.join(dir, 'script.txt'), lines.join('\n') + '\n')
NODE
run_q233_host run "$Q233_DIR/script.txt"

Q233_TOKEN_VALUE="$Q233_TOKEN_VALUE" node - "$Q233_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], questions: [], records: [], uitext: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_code_question ')) pending.questions.push(line)
  else if (line.startsWith('info host_code_question_record ')) pending.records.push(line)
  else if (line.startsWith('info host_ui_text ')) pending.uitext.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], questions: [], records: [], uitext: [] }
    }
  }
}
function fail(msg) { console.error('test: 233 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 14; n++)
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
// Custom input uses shared editor: M-f moves point past "hello", then C-e end.
one(step(5).questions, /action=edit .* field=0 key=M-f .* cursor=5 source=key ok=1$/, 'M-f word forward')
one(step(5).questions, /action=edit .* field=0 key=M-f .* len=11 /, 'M-f preserved text')
one(step(6).questions, /action=edit .* field=0 key=C-e .* cursor=11 source=key ok=1$/, 'C-e line end')
// C-a + C-k kills line into editor kill ring; C-y yanks it back.
one(step(9).questions, /action=edit .* field=0 key=C-k .* len=0 cursor=0 source=key ok=1$/, 'C-k kill line')
one(step(10).questions, /action=edit .* field=0 key=C-y .* len=14 cursor=14 source=key ok=1$/, 'C-y yank back')
// First Esc only unfocuses custom; second Esc cancels question.
one(step(11).questions, /action=unfocus .* field=0 source=key ok=1$/, 'Esc unfocus custom')
one(step(12).questions, /action=skip .* form=form_1 source=key status=cancelled ok=1 no_mutation=0$/, 'Esc cancel question')
one(step(12).reqs, /op=code-question .*fields="session":"ses_q","form_id":"form_1","cancel":true$/, 'cancel request')
one(step(12).records, /^info host_code_question_record action=store view=\S+ form=form_1 status=cancelled no_mutation=1$/, 'cancelled record stored')
one(step(12).uitext, /^info host_ui_text kind=code-question text="▣ Questions \(cancelled\)" source=render$/, 'cancelled record rendered')
// After cancel record is inert: key a and action-row click send no request.
none(step(13).reqs, /op=code-question |op=code-prompt /, 'key a on record')
none(step(14).reqs, /op=code-question |op=code-prompt /, 'click on record')
const out = lines.join('\n')
if (out.includes(process.env.Q233_TOKEN_VALUE || '__no_token__'))
  fail('token leaked')
console.log('  Code question custom-editor + cancelled-record assertions PASS')
NODE
check_ppm_ink "$Q233_DIR/run.ppm" 800 400 50
check_ppm_ink "$Q233_DIR/run-steps/step-01.ppm" 800 400 50
if cmp -s "$Q233_DIR/run-steps/step-01.ppm" "$Q233_DIR/run-steps/step-12.ppm"; then
  echo "test: 233 cancel record PPM did not change" >&2
  exit 1
fi
if grep -Fq "$Q233_TOKEN_VALUE" "$Q233_DIR"/*.out "$Q233_DIR"/*.err \
   "$Q233_DIR"/svc.* "$Q233_WORK"/parser.go 2>/dev/null; then
  echo "test: 233 token leaked" >&2
  exit 1
fi
echo "test: PASS 233 Code question custom-editor bindings + cancelled record"
