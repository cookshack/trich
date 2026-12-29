#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 232. Bred-style inline Code question form: pending question block in the
# focused Code pane with fields/options/custom input/[a]nswer/[s]kip; pointer
# option toggle (single/multiple), custom input focus/typing, key `a` submit,
# Enter in custom submit and Skip action cancel; service code-question answer
# payload shapes, logs, PPM evidence and token non-leak.
Q232_DIR="$TMP/codeq232"
Q232_RT="$Q232_DIR/runtime"
Q232_WORK="$Q232_DIR/work"
Q232_SOCK="$Q232_RT/context.sock"
Q232_TOKEN="$Q232_RT/token"
Q232_FIXTURE="$SCRIPT_DIR/m6-question.events.jsonl"
Q232_STEPS="$Q232_DIR/steps"
mkdir -p "$Q232_RT" "$Q232_WORK" "$Q232_STEPS"
chmod 700 "$Q232_RT"
printf 'package parser\n' >"$Q232_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$Q232_RT" --work "$Q232_WORK" \
  --context-id ctx-host-q232 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$Q232_FIXTURE" \
  >"$Q232_DIR/svc.out" 2>"$Q232_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$Q232_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 232 service exited early" >&2
    cat "$Q232_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$Q232_SOCK" ] || {
  echo "test: 232 context socket missing" >&2
  cat "$Q232_DIR/svc.err" >&2 || true
  exit 1
}
Q232_TOKEN_VALUE=$(cat "$Q232_TOKEN")

run_q232_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$Q232_DIR/$name-steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$Q232_SOCK" --token-file "$Q232_TOKEN" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$Q232_DIR/$name-steps" --ppm "$Q232_DIR/$name.ppm" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$Q232_DIR/$name.out" 2>"$Q232_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 232 host $name exited $rc" >&2
    cat "$Q232_DIR/$name.out" "$Q232_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$Q232_DIR/$name.err" || {
    echo "test: 232 host $name missing ready" >&2
    cat "$Q232_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$Q232_DIR/$name.out"; then
    echo "test: 232 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$Q232_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe the focused ses_q pane's reduced content-row span while form_1 (6-row
# question block) is pending; base rows = span + 6.
printf 'focus ses_q\n' >"$Q232_DIR/probe.txt"
run_q232_host probe "$Q232_DIR/probe.txt"
node - "$Q232_DIR/probe.out" "$Q232_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const spans = [ ...text.matchAll(/^info service_layout .*viewport_row_span=(\d+)/gm) ]
if (!spans.length) throw new Error('missing service_layout viewport_row_span')
const span = Number(spans[spans.length - 1][1])
const base = span + 7
const q1 = base - 6
const q2 = base - 10
const q3 = base - 6
const script = [
  'focus ses_q',
  // form_1: single-select Changed, then key a answers directly.
  'click active ' + (q1 + 4) + ' 1',
  'key a',
  // form_2: multi-select Unit + E2E, custom field 0 "extra", custom field 1
  // "note text", Enter submits.
  'click active ' + (q2 + 3) + ' 1',
  'click active ' + (q2 + 4) + ' 1',
  'click active ' + (q2 + 5) + ' 1',
  'text extra',
  'click active ' + (q2 + 8) + ' 1',
  'text note text',
  'key Enter',
  // form_3: click the [s]kip action button.
  'click active ' + (q3 + 5) + ' 11',
]
fs.writeFileSync(Path.join(dir, 'script.txt'), script.join('\n') + '\n')
NODE
run_q232_host run "$Q232_DIR/script.txt"

node - "$Q232_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], questions: [], responses: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_code_question ')) pending.questions.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], questions: [], responses: [] }
    }
  }
}
function fail(msg) { console.error('test: 232 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 10; n++)
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
// Step 2 single-select Changed toggles All off / Changed on.
one(step(2).questions, /^info host_code_question action=toggle view=\S+ form=form_1 field=0 option=1 multiple=0 selected=1 source=pointer ok=1$/, 'form_1 option toggle')
// Step 3 Bred `a` submits selected option value directly.
one(step(3).questions, /^info host_code_question action=answer view=\S+ form=form_1 fields=1 source=key ok=1 response_ok=1 code= no_mutation=0$/, 'form_1 answer log')
one(step(3).reqs, /op=code-question .*fields="session":"ses_q","form_id":"form_1","answer":\{"scope":"changed"\}$/, 'form_1 answer payload')
// Steps 4-5 multi-select toggles preserve both targets.
one(step(4).questions, /action=toggle .* form=form_2 field=0 option=0 multiple=1 selected=1 /, 'Targets Unit on')
one(step(5).questions, /action=toggle .* form=form_2 field=0 option=1 multiple=1 selected=1 /, 'Targets E2E on')
// Steps 6-9 custom input focus/type across two fields.
one(step(6).questions, /action=focus .* form=form_2 field=0 custom=1 .* source=pointer/, 'Targets custom focus')
one(step(7).questions, /action=input .* form=form_2 field=0 bytes=5 len=5 cursor=5 source=text/, 'Targets custom typed')
one(step(8).questions, /action=focus .* form=form_2 field=1 custom=1 .* source=pointer/, 'Note custom focus')
one(step(9).questions, /action=input .* form=form_2 field=1 bytes=9 len=9 cursor=9 source=text/, 'Note custom typed')
// Step 10 Enter submits arrays + custom values and scalar custom note.
one(step(10).questions, /action=answer .* form=form_2 fields=2 source=key ok=1 response_ok=1 code= no_mutation=0/, 'form_2 answer log')
one(step(10).reqs, /op=code-question .*fields="session":"ses_q","form_id":"form_2","answer":\{"Targets":\["Unit","E2E","extra"\],"Note":"note text"\}$/, 'form_2 answer payload')
// Step 11 action-row click on [s]kip cancels form_3.
one(step(11).questions, /action=skip view=\S+ form=form_3 source=pointer status=skipped ok=1 no_mutation=0/, 'form_3 skip log')
one(step(11).reqs, /op=code-question .*fields="session":"ses_q","form_id":"form_3","cancel":true$/, 'form_3 skip request')
none(lines, /info window_request .*"answer":\{.*hello|secret/i, 'unrelated answer/secret')
const out = lines.join('\n')
if (out.includes(process.env.Q232_TOKEN_VALUE || '__no_token__'))
  fail('token leaked')
console.log('  Code question UI option/custom/answer/skip assertions PASS')
NODE
check_ppm_ink "$Q232_DIR/run.ppm" 800 400 50
check_ppm_ink "$Q232_DIR/run-steps/step-01.ppm" 800 400 50
if cmp -s "$Q232_DIR/run-steps/step-01.ppm" "$Q232_DIR/run-steps/step-02.ppm"; then
  echo "test: 232 option toggle PPM did not change" >&2
  exit 1
fi
if cmp -s "$Q232_DIR/run-steps/step-06.ppm" "$Q232_DIR/run-steps/step-07.ppm"; then
  echo "test: 232 custom input PPM did not change" >&2
  exit 1
fi
if grep -Fq "$Q232_TOKEN_VALUE" "$Q232_DIR"/*.out "$Q232_DIR"/*.err \
   "$Q232_DIR"/svc.* "$Q232_WORK"/parser.go 2>/dev/null; then
  echo "test: 232 token leaked" >&2
  exit 1
fi
echo "test: PASS 232 Bred-style Code question UI options/custom/answer/skip/PPM"
