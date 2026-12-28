#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# Todo 134: owner feedback typing clears say/yell/echo/shrug/hot-yell/
# pending-derived status messages immediately like Bred Mess.echoMore/Em,
# while Messages history stays intact. Covers service+core host paths:
# script text/key/command, real Wayland rawkey input, service/core echo
# (save/count region), pending prefix precedence, prompt/overlay and special
# view typing, Dir keys, hot-bar PPM clear, redacted token non-leak.

CI_DIR="$TMP/clear-input"
CI_RUNTIME="$CI_DIR/runtime"
CI_WORK="$CI_DIR/work"
CI_SOCK="$CI_RUNTIME/context.sock"
CI_TOKEN="$CI_RUNTIME/token"
CI_STEPS="$CI_DIR/steps"
CI_FIXTURE="$CI_DIR/empty.events.jsonl"
mkdir -p "$CI_RUNTIME" "$CI_WORK" "$CI_STEPS"
chmod 700 "$CI_RUNTIME"
printf '{"type":"server.connected","data":{}}\n' >"$CI_FIXTURE"
printf 'alpha\n' >"$CI_WORK/a.txt"
printf 'beta\n' >"$CI_WORK/b.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$CI_RUNTIME" \
  --work "$CI_WORK" --context-id ctx-host-clear-input --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CI_FIXTURE" \
  >"$CI_DIR/svc.out" 2>"$CI_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CI_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: clear-on-input service exited early" >&2
    cat "$CI_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CI_SOCK" ] || {
  echo "test: clear-on-input service socket missing" >&2
  cat "$CI_DIR/svc.err" >&2 || true
  exit 1
}
CI_TOKEN_VALUE=$(cat "$CI_TOKEN")

cat >"$CI_DIR/script.txt" <<'EOF'
open-file a.txt 1 1
yell Service hot yell
text x
command run save
key C-x
key Escape
command run save
text y
yell Wayland key hot yell
rawkey 30 down
rawkey 30 up
say token=SUPERSECRETABC
text z
key A-x
yell Prompt hot yell
text abc
key Escape
command run messages
messages list
yell Special view yell
key j
key q
open-dir .
yell Dir hot yell
key j
command run shrug
key n
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$CI_SOCK" --token-file "$CI_TOKEN" --role edit \
  --work "$CI_WORK" --exit-after-ready --script "$CI_DIR/script.txt" \
  --ppm-step-dir "$CI_STEPS" --ppm "$CI_DIR/clear.ppm" \
  --width 800 --height 400 >"$CI_DIR/main.out" 2>"$CI_DIR/main.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: clear-on-input host exited $rc" >&2
  cat "$CI_DIR/main.out" "$CI_DIR/main.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$CI_DIR/main.err" || {
  echo "test: clear-on-input host missing ready stage" >&2
  cat "$CI_DIR/main.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$CI_DIR/main.out"; then
  echo "test: clear-on-input script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CI_DIR/main.out" >&2 || true
  exit 1
fi
if grep -Fq 'SUPERSECRETABC' "$CI_DIR/main.out" "$CI_DIR/main.err" \
   "$CI_STEPS"/*.ppm "$CI_DIR/clear.ppm"; then
  echo "test: clear-on-input say redaction leaked script secret" >&2
  exit 1
fi
CI_DIR="$CI_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CI_DIR
const lines = fs.readFileSync(path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = {}
function blank() {
  return {
    reqs: [], events: [], statuses: [], yells: [], says: [], echoClear: [],
    prompts: [], results: [], opens: [], items: [], closes: [], keys: [],
    coreInput: [], pending: [], shrugs: []
  }
}
let pending = blank()
function fail(msg) { console.error('test: clear-on-input ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info host_say ')) pending.says.push(line)
  else if (line.startsWith('info host_echo_clear ')) pending.echoClear.push(line)
  else if (line.startsWith('info host_shrug ')) pending.shrugs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info messages_open ')) pending.opens.push(line)
  else if (line.startsWith('info messages_item ')) pending.items.push(line)
  else if (line.startsWith('info messages_close ')) pending.closes.push(line)
  else if (line.startsWith('key source=wayland ')) pending.keys.push(line)
  else if (line.startsWith('info core input=')) pending.coreInput.push(line)
  else if (line.startsWith('info core pending=')) pending.pending.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 27; n++) {
  if (!steps[n] || !/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' missing/response_ok mismatch: ' + (steps[n] && steps[n].line))
}
// 1-3 editable host yell clears on typed text and PPM drops hot red bar.
one(step(2).yells, /^info host_yell source=script .* context=service surface=editable .* text="Service hot yell"$/, 'editable yell log')
one(step(2).statuses, /^info host_status text="Service hot yell" theme=dark$/, 'editable yell status')
none(step(3).statuses, /Service hot yell/, 'text did not clear editable yell')
one(step(3).statuses, /^info host_status text="status: a\.txt" theme=dark$/, 'editable clear returns plain status')
// 4-8 service core echo Saved: save reasserts Saved, typing/pending clear it.
one(step(4).statuses, /^info host_status text="Saved" theme=dark$/, 'service save echo status')
one(step(5).pending, /^info core pending=C-x$/, 'C-x pending set')
one(step(5).echoClear, /^info host_echo_clear context=service source=input reason=stale cleared=1$/, 'pending host-handled input clears stale service echo')
none(step(5).statuses, /Saved/, 'pending input left stale Saved echo')
one(step(5).statuses, /  C-x/, 'pending prefix visible after echo clear')
none(step(6).statuses, /  C-x|Saved/, 'Escape cancels pending without stale echo')
one(step(7).statuses, /^info host_status text="Saved" theme=dark$/, 'repeat save reasserts Saved echo')
none(step(8).statuses, /Saved/, 'typed text did not clear service Saved echo')
one(step(8).statuses, /^info host_status text="status: a\.txt" theme=dark$/, 'service clear returns plain status')
// 9-11 real Wayland rawkey text input clears hot yell and inserts.
one(step(9).yells, /text="Wayland key hot yell"/, 'wayland yell log')
one(step(9).statuses, /^info host_status text="Wayland key hot yell" theme=dark$/, 'wayland yell status')
one(step(10).keys, /^key source=wayland .*text=a .*token=a .*/, 'rawkey a press logged')
none(step(10).statuses, /Wayland key hot yell/, 'rawkey input did not clear yell')
one(step(10).statuses, /^info host_status text="status: a\.txt" theme=dark$/, 'rawkey clear returns plain status')
// 12-13 redacted say clears on typed text.
one(step(12).says, /text="token=<redacted>"$/, 'say redaction log')
one(step(12).statuses, /^info host_status text="token=<redacted>" theme=dark$/, 'say redaction status')
none(step(13).statuses, /token|<redacted>/, 'text did not clear redacted say')
// 14-17 prompt/overlay typing clears yell, keeps prompt text active.
one(step(14).prompts, /^info host_prompt active=1 kind=execute .* event=open$/, 'A-x overlay open')
one(step(15).statuses, /^info host_status text="Prompt hot yell" theme=dark$/, 'yell over prompt status')
none(step(15).results, /action=cancel/, 'yell closed prompt early')
one(step(16).prompts, /^info host_prompt active=1 kind=execute .*text="abc" event=edit$/, 'prompt typing preserved')
none(step(16).statuses, /Prompt hot yell/, 'prompt typing did not clear yell')
one(step(17).prompts, /^info host_prompt active=1 kind=execute .* event=cancel$/, 'Escape cancels prompt overlay')
// 18-22 Messages history retained; special-view scroll clears hot yell.
one(step(18).opens, /^info messages_open ok=1 active=1 .* entries=4 /, 'messages open history count')
one(step(19).items, /type=yell .* text="Service hot yell"$/, 'history keeps editable yell')
one(step(19).items, /type=yell .* text="Wayland key hot yell"$/, 'history keeps wayland yell')
one(step(19).items, /type=say .* text="token=<redacted>"$/, 'history keeps redacted say')
none(step(19).items, /SUPERSECRETABC/, 'messages history leaked secret')
one(step(20).statuses, /^info host_status text="Special view yell" theme=dark$/, 'special view yell status')
none(step(21).statuses, /Special view yell/, 'special view key did not clear yell')
none(step(22).statuses, /Special view yell/, 'closing special view kept stale yell')
// 23-25 Dir host yell clears on Dir key input.
one(step(24).yells, /^info host_yell source=script .* surface=dir .* text="Dir hot yell"$/, 'Dir yell log')
one(step(24).statuses, /^info host_status text="Dir hot yell" theme=dark$/, 'Dir yell status')
none(step(25).statuses, /Dir hot yell/, 'Dir key input did not clear yell')
one(step(25).statuses, /ツ/, 'Dir key input leaves shrug status')
one(step(25).yells, /^info host_yell source=key .* surface=dir /, 'Dir key shrug yell log')
one(step(25).shrugs, /^info host_shrug source=key seq="j" context=service surface=dir /, 'Dir key shrug after clear')
one(step(26).shrugs, /^info host_shrug source=command .* context=service surface=dir /, 'shrug command log')
one(step(26).statuses, /ツ/, 'shrug status visible')
none(step(27).statuses, /ツ/, 'next key did not clear shrug status')

function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad ppm magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === color[0] && im.data[i + 1] === color[1] &&
          im.data[i + 2] === color[2]) n++
    }
  return n
}
const stepPPM = n => readPPM(path.join(dir, 'steps',
  'step-' + String(n).padStart(2, '0') + '.ppm'))
const red = [ 220, 50, 47 ], darkBar = [ 21, 65, 75 ], light = [ 253, 246, 227 ]
function hot(n, label) {
  const im = stepPPM(n)
  const reds = count(im, red, 0, 0, 760, 19)
  if (reds < 200 || reds >= 10000)
    fail(label + ' hot yell text highlight wrong size at step ' + n + ': ' + reds)
  if (count(im, darkBar, 0, 0, 760, 19) < 500)
    fail(label + ' normal hot-yell bar background missing at step ' + n)
  if (count(im, light, 0, 0, 760, 19) < 20)
    fail(label + ' hot yell emphasized text ink missing at step ' + n)
}
function cleared(n, label) {
  const im = stepPPM(n)
  if (count(im, red, 0, 0, 760, 19) > 20)
    fail(label + ' status still red at step ' + n)
}
hot(2, 'editable yell')
hot(9, 'wayland yell')
hot(15, 'prompt yell')
hot(20, 'special view yell')
hot(24, 'Dir yell')
cleared(3, 'editable text clear')
cleared(10, 'wayland rawkey clear')
cleared(16, 'prompt text clear')
cleared(21, 'special view key clear')
hot(25, 'Dir key clear shrug yell')
const normalBar = stepPPM(3)
if (count(normalBar, darkBar, 0, 0, 760, 19) < 10000)
  fail('cleared editable status normal bar missing')
console.log('  clear-on-input service editable/Wayland/say/prompt/special/Dir/log/PPM PASS')
NODE

# Core host mode: host say/yell and core slice echo (count region) clear on
# typed text/key/pending/rawkey; Messages history stays; redaction holds.
CI_CORE_DIR="$CI_DIR/core"
CI_CORE_STEPS="$CI_CORE_DIR/steps"
mkdir -p "$CI_CORE_DIR" "$CI_CORE_STEPS"
cat >"$CI_CORE_DIR/script.txt" <<'EOF'
yell Core host yell
text q
key Space
key A-/
key C-x
key Escape
yell Core wayland yell
rawkey 30 down
rawkey 30 up
say token=CORESECRET
text w
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --text "core" --exit-after-ready --script "$CI_CORE_DIR/script.txt" \
  --ppm-step-dir "$CI_CORE_STEPS" --ppm "$CI_CORE_DIR/core.ppm" \
  --width 800 --height 400 >"$CI_CORE_DIR/run.out" 2>"$CI_CORE_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: clear-on-input core host exited $rc" >&2
  cat "$CI_CORE_DIR/run.out" "$CI_CORE_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$CI_CORE_DIR/run.err" || {
  echo "test: clear-on-input core host missing ready stage" >&2
  cat "$CI_CORE_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$CI_CORE_DIR/run.out"; then
  echo "test: clear-on-input core script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CI_CORE_DIR/run.out" >&2 || true
  exit 1
fi
if grep -Fq 'CORESECRET' "$CI_CORE_DIR/run.out" "$CI_CORE_DIR/run.err" \
   "$CI_CORE_STEPS"/*.ppm "$CI_CORE_DIR/core.ppm"; then
  echo "test: clear-on-input core say redaction leaked secret" >&2
  exit 1
fi
CI_CORE_DIR="$CI_CORE_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CI_CORE_DIR
const lines = fs.readFileSync(path.join(dir, 'run.out'), 'utf8').split('\n')
const steps = {}
function blank() {
  return { statuses: [], yells: [], says: [], echoClear: [], coreInput: [],
           keys: [], pending: [], pendingSeq: [] }
}
let pending = blank()
function fail(msg) { console.error('test: clear-core ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info host_say ')) pending.says.push(line)
  else if (line.startsWith('info host_echo_clear ')) pending.echoClear.push(line)
  else if (line.startsWith('info core input=')) pending.coreInput.push(line)
  else if (line.startsWith('key source=wayland ')) pending.keys.push(line)
  else if (line.startsWith('info core pending=')) pending.pending.push(line)
  else if (line.startsWith('info pending_sequence ')) pending.pendingSeq.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 11; n++) {
  if (!steps[n] || !/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' missing/response_ok mismatch: ' + (steps[n] && steps[n].line))
}
one(step(1).yells, /^info host_yell source=script .* context=core .* text="Core host yell"$/, 'core host yell log')
one(step(1).statuses, /^info host_status text="Core host yell" theme=dark$/, 'core host yell status')
none(step(2).statuses, /Core host yell/, 'core text did not clear host yell')
one(step(2).coreInput, /^info core input=type command="insert" ok=1 .* echo="" /, 'core typed insert clear log')
one(step(4).coreInput, /^info core input=key command="complete" ok=1 .* echo="That's all" /, 'core completion echo log')
one(step(5).pending, /^info core pending=C-x$/, 'core pending C-x')
one(step(5).echoClear, /^info host_echo_clear context=core source=input reason=stale cleared=1$/, 'core host-handled key clears stale core echo')
none(step(5).statuses, /That's all/, 'core pending input left stale core echo')
one(step(5).statuses, /  C-x/, 'core pending prefix visible')
one(step(6).pendingSeq, /^info pending_sequence action=clear seq="C-x" context=core reason=cancel$/, 'core Escape cancels pending prefix')
none(step(6).statuses, /  C-x|That's all/, 'core Escape cancels pending without stale echo')
one(step(7).statuses, /^info host_status text="Core wayland yell" theme=dark$/, 'core wayland yell status')
one(step(8).keys, /^key source=wayland .*text=a .*token=a .*/, 'core rawkey a press logged')
none(step(8).statuses, /Core wayland yell/, 'core rawkey did not clear yell')
one(step(8).coreInput, /^info core input=type command="insert" ok=1 .* echo="" /, 'core rawkey insert log')
one(step(10).says, /text="token=<redacted>"$/, 'core redacted say log')
one(step(10).statuses, /^info host_status text="token=<redacted>" theme=dark$/, 'core redacted say status')
none(step(11).statuses, /token|<redacted>/, 'core text did not clear redacted say')

function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad ppm magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === color[0] && im.data[i + 1] === color[1] &&
          im.data[i + 2] === color[2]) n++
    }
  return n
}
const stepPPM = n => readPPM(path.join(dir, 'steps',
  'step-' + String(n).padStart(2, '0') + '.ppm'))
const red = [ 220, 50, 47 ], darkBar = [ 21, 65, 75 ]
function hot(n, label) {
  const im = stepPPM(n)
  const reds = count(im, red, 0, 0, 760, 19)
  if (reds < 200 || reds >= 10000)
    fail(label + ' hot yell text highlight wrong size at step ' + n + ': ' + reds)
  if (count(im, darkBar, 0, 0, 760, 19) < 500)
    fail(label + ' normal hot-yell bar background missing at step ' + n)
}
function cleared(n, label) {
  const im = stepPPM(n)
  if (count(im, red, 0, 0, 760, 19) > 20)
    fail(label + ' status still red at step ' + n)
}
hot(1, 'core host yell')
hot(7, 'core wayland yell')
cleared(2, 'core text clear')
cleared(8, 'core rawkey clear')
console.log('  clear-on-input core say/yell/echo/pending/rawkey/log/PPM PASS')
NODE

grep -q '^stage ready ' "$CI_DIR/main.err"
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$CI_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$CI_SOCK" --token-file "$CI_TOKEN" --role command \
  --session ses_clear_input_quit <"$CI_DIR/quit.jsonl" \
  >"$CI_DIR/quit.out" 2>"$CI_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: clear-on-input service quit exit $rc" >&2
  cat "$CI_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$CI_SOCK" ] && [ ! -e "$CI_TOKEN" ] || {
  echo "test: clear-on-input service cleanup incomplete" >&2
  exit 1
}
for f in "$CI_DIR"/*.out "$CI_DIR"/*.err "$CI_DIR"/svc.* \
  "$CI_STEPS"/*.ppm "$CI_DIR/clear.ppm"; do
  [ -f "$f" ] || continue
  if grep -Fq "$CI_TOKEN_VALUE" "$f"; then
    echo "test: clear-on-input capability token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS clear say/yell/echo/shrug status on user input service/core (temp+rawkey+pending+prompt/special/Dir+history/PPM/redaction)"
