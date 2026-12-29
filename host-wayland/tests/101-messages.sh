#!/bin/sh
# weight: 8000 (runner scheduling hint; see tests/run.sh)
# fast: 0 (2.6s real-time hot-message timeout soak; full tier covers it)
set -eu

. "$(dirname "$0")/lib.sh"

# Host feedback: Trich-like host say/yell messages, pane-local Messages special
# view (split/bury/global keys/scrolling/timeout), direct code focus/create and
# code_unavailable failure yell/no-blank/no-leak, command/key/script and status
# styling (hot/quiet/cleared/say/prompt/overlay) across Dir/editable/Code.
MY_DIR="$TMP/messages-yell"
MY_RUNTIME="$MY_DIR/runtime"
MY_WORK="$MY_DIR/work"
MY_SOCK="$MY_RUNTIME/context.sock"
MY_TOKEN="$MY_RUNTIME/token"
MY_STEPS="$MY_DIR/steps"
MY_FIXTURE="$MY_DIR/empty.events.jsonl"
MY_DICT="$MY_DIR/spell-dict.txt"
mkdir -p "$MY_RUNTIME" "$MY_WORK" "$MY_STEPS"
chmod 700 "$MY_RUNTIME"
printf '{"type":"server.connected","data":{}}\n' >"$MY_FIXTURE"
printf 'package parser\n' >"$MY_WORK/parser.go"
printf 'notes\n' >"$MY_WORK/notes.txt"
cat >"$MY_DICT" <<'EOF'
hello 1000
help 500
hell 400
hellos 10
EOF
"$GO_WRAPPER" --service socket --runtime-dir "$MY_RUNTIME" \
  --work "$MY_WORK" --context-id ctx-host-messages --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$MY_FIXTURE" \
  >"$MY_DIR/svc.out" 2>"$MY_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MY_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: messages service exited early" >&2
    cat "$MY_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MY_SOCK" ] || {
  echo "test: messages service socket missing" >&2
  cat "$MY_DIR/svc.err" >&2 || true
  exit 1
}
MY_TOKEN_VALUE=$(cat "$MY_TOKEN")

cat >"$MY_DIR/script.txt" <<'EOF'
open-file parser.go 1 1
yell Editable yell
key C-l
open-dir .
yell Dir yell
key C-l
command run code
key Enter
open-file parser.go 1 1
command run code
command run new code session
key C-x k
command run say
key A-x
text yell
key Enter
say token=SUPERSECRETABC
command run yell
key C-h s
messages list
messages status
messages refresh
EOF
i=1
while [ "$i" -le 30 ]; do
  printf 'say scroll line %02d\n' "$i" >>"$MY_DIR/script.txt"
  i=$((i + 1))
done
cat >>"$MY_DIR/script.txt" <<'EOF'
messages status
key g
key Home
key j
key C-v
key A-v
key End
key Space
key Backspace
key q
messages status
messages open
key C-o
messages status
key C-o
messages status
key q
messages status
key C-o
messages status
key Escape
messages status
key A-x
yell Overlay prompt yell
key Escape
open-file parser.go 1 1
command run spell check word
text helo
key Enter
command run spell check word
text hello
key Enter
key C-h s
messages list
EOF
set +e
TRICH_SPELL_SYNC=1 TRICH_SPELL_DICTIONARY="$MY_DICT" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$MY_SOCK" --token-file "$MY_TOKEN" --role edit --work "$MY_WORK" \
  --exit-after-ready --script "$MY_DIR/script.txt" \
  --ppm-step-dir "$MY_STEPS" --ppm "$MY_DIR/messages.ppm" \
  --width 800 --height 400 >"$MY_DIR/main.out" 2>"$MY_DIR/main.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: messages/yell host exited $rc" >&2
  cat "$MY_DIR/main.out" "$MY_DIR/main.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$MY_DIR/main.err" || {
  echo "test: messages/yell host missing ready stage" >&2
  cat "$MY_DIR/main.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$MY_DIR/main.out"; then
  echo "test: messages/yell script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$MY_DIR/main.out" >&2 || true
  exit 1
fi
if grep -Fq 'SUPERSECRETABC' "$MY_DIR/main.out" "$MY_DIR/main.err" \
   "$MY_STEPS"/*.ppm "$MY_DIR/messages.ppm"; then
  echo "test: yell/say redaction leaked script secret" >&2
  exit 1
fi
MY_DIR="$MY_DIR" MY_WORK="$MY_WORK" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.MY_DIR
const lines = fs.readFileSync(path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = {}
function blank() {
  return {
    reqs: [], cmds: [], prompts: [], results: [], statuses: [], yells: [],
    says: [], opens: [], mstatus: [], items: [], scrolls: [], refreshes: [],
    closes: [], buries: [], overlays: []
  }
}
let pending = blank()
function fail(msg) { console.error('test: messages/yell ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_command kind=')) pending.cmds.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info host_say ')) pending.says.push(line)
  else if (line.startsWith('info messages_open ')) pending.opens.push(line)
  else if (line.startsWith('info messages_status ')) pending.mstatus.push(line)
  else if (line.startsWith('info messages_item ')) pending.items.push(line)
  else if (line.startsWith('info messages_scroll ')) pending.scrolls.push(line)
  else if (line.startsWith('info messages_refresh ')) pending.refreshes.push(line)
  else if (line.startsWith('info messages_close ')) pending.closes.push(line)
  else if (line.startsWith('info host_bury ')) pending.buries.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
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
for (let n = 1; n <= 86; n++) {
  if (!steps[n] || !/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' missing/response_ok mismatch')
}
one(step(2).yells, /^info host_yell source=script op= code= context=service surface=editable mode=editable hot_ms=2000 entries=1 text="Editable yell"$/, 'editable yell')
one(step(2).statuses, /^info host_status text="Editable yell" theme=dark$/, 'editable yell status')
none(step(3).statuses, /Editable yell/, 'next key did not clear editable yell status')
one(step(5).yells, /^info host_yell source=script op= code= context=service surface=dir mode=dir hot_ms=2000 entries=2 text="Dir yell"$/, 'Dir yell')
none(step(6).statuses, /Dir yell/, 'next key did not clear Dir yell status')
const workRe = fs.realpathSync(process.env.MY_WORK).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
one(step(7).prompts, /^info host_prompt active=1 kind=code-new .*event=open$/, 'code fresh opens code-new prompt')
one(step(7).cmds, /^info host_command kind=execute command="code" source=direct context=service ok=1 result=ok /, 'code command log')
none(step(7).reqs, /op=code-session/, 'code fresh create waits for prompt submit')
one(step(8).reqs, /^info window_request .*op=code-session .*fields="action":"create"/, 'code fresh prompt create')
one(step(8).prompts, /kind=code-new .*event=submit$/, 'code fresh prompt submit')
if (!/active_kind=external-stream active_title="Code: New session"/.test(step(8).line))
  fail('code create did not focus new Code view: ' + step(8).line)
one(step(10).reqs, /^info window_request .*op=focus .*fields="view":"view-[0-9]+"$/, 'code command focus existing')
none(step(10).reqs, /op=code-session/, 'code focus existing created a session')
one(step(10).says, /^info host_say source=command context=service surface=code mode=code entries=3 text="Switched to Code buffer"$/, 'code focus say')
if (!/active_kind=external-stream active_title="Code: New session"/.test(step(10).line))
  fail('code focus did not return to Code view: ' + step(10).line)
one(step(11).prompts, /^info host_prompt active=1 kind=code-new target= session= text="" event=open$/, 'new code session prompt')
none(step(11).reqs, /op=code-session/, 'new code session prompt sent request early')
none(step(12).reqs, /op=code-session /, 'new code session Escape/close did not submit')
one(step(12).reqs, /op=close-buffer /, 'new code session explicit close')
none(step(13).reqs, /./, 'say command no request')
one(step(13).says, /^info host_say source=command context=service surface=code mode=code entries=4 text="Test of Mess.say"$/, 'say command text')
one(step(13).statuses, /^info host_status text="Test of Mess.say" theme=dark$/, 'say command status')
one(step(16).prompts, /^info host_prompt active=1 kind=execute .* event=submit$/, 'execute overlay yell submit')
one(step(16).cmds, /^info host_command kind=execute command="yell" source=prompt context=service ok=1 result=ok /, 'A-x yell command log')
one(step(16).yells, /^info host_yell source=command op= code= context=service surface=code mode=code hot_ms=2000 entries=5 text="Test of Mess.yell"$/, 'A-x yell text')
one(step(16).statuses, /^info host_status text="Test of Mess.yell" theme=dark$/, 'A-x yell status')
one(step(17).says, /^info host_say source=script context=service surface=code mode=code entries=6 text="token=<redacted>"$/, 'say redaction')
one(step(17).statuses, /^info host_status text="token=<redacted>" theme=dark$/, 'say redaction status')
if (!/command=say <redacted>/.test(step(17).line))
  fail('script_step did not redact say text: ' + step(17).line)
one(step(18).yells, /^info host_yell source=command op= code= context=service surface=code mode=code hot_ms=2000 entries=7 text="Test of Mess.yell"$/, 'command run yell')
one(step(19).opens, /^info messages_open ok=1 active=1 pane=pane-0 entries=7 scroll=0 rows=19 source=key$/, 'C-h s messages open')
one(step(19).statuses, /^info host_status text="Messages: 7 messages" theme=dark$/, 'messages status after clear')
none(step(19).statuses, /Test of Mess.yell/, 'C-h s did not clear yell echo')
one(step(20).items, /^info messages_item index=0 seq=1 type=yell time=[0-9]+ source=script text="Editable yell"$/, 'messages list first item')
one(step(20).items, /type=yell .* source=command text="Test of Mess.yell"/, 'messages list yell item')
one(step(20).items, /type=say .* source=script text="token=<redacted>"/, 'messages list redacted item')
none(step(20).items, /SUPERSECRETABC/, 'messages list leaked secret')
one(step(21).mstatus, /^info messages_status active=1 pane=pane-0 entries=7 scroll=0 rows=19 source=script$/, 'messages status active')
one(step(22).refreshes, /^info messages_refresh ok=1 pane=pane-0 entries=7 scroll=0 rows=19 source=script$/, 'messages refresh')
one(step(53).mstatus, /^info messages_status active=1 pane=pane-0 entries=37 scroll=[1-9][0-9]* rows=19 source=script$/, 'messages entries 38 at bottom')
one(step(54).refreshes, /^info messages_refresh ok=1 pane=pane-0 entries=37 scroll=[1-9][0-9]* rows=19 source=key$/, 'g refresh bottom')
one(step(55).scrolls, /^info messages_scroll action=up delta=-2147483647 entries=37 scroll=0 old_scroll=[1-9][0-9]* rows=19 moved=1 source=key$/, 'Home scroll top')
one(step(56).scrolls, /^info messages_scroll action=down delta=1 entries=37 scroll=1 old_scroll=0 rows=19 moved=1 source=key$/, 'j scroll down')
one(step(57).scrolls, /^info messages_scroll action=down .* moved=1 source=key$/, 'C-v page down')
one(step(58).scrolls, /^info messages_scroll action=up .* moved=1 source=key$/, 'A-v page up')
one(step(59).scrolls, /^info messages_scroll action=down .* moved=1 source=key$/, 'End scroll bottom')
one(step(60).scrolls, /^info messages_scroll action=down .* moved=0 source=key$/, 'Space clamps at bottom')
one(step(61).scrolls, /^info messages_scroll action=up .* moved=1 source=key$/, 'Backspace page up')
one(step(62).closes, /^info messages_close action=bury pane=pane-0 entries=37 .* source=key$/, 'q buries messages')
one(step(62).buries, /^info host_bury action=bury source=key ok=1 result=ok /, 'q service bury')
one(step(63).mstatus, /^info messages_status active=0 pane=- entries=37 /, 'messages inactive after q')
if (!/active_kind=external-stream active_title="Code: New session"/.test(step(63).line))
  fail('q did not bury Messages back to previous ring view: ' + step(63).line)
one(step(64).opens, /^info messages_open ok=1 active=1 pane=pane-0 entries=37 .* source=script$/, 'messages reopen')
one(step(65).reqs, /^info window_request .*op=pane .*fields="action":"split","orientation":"horizontal"/, 'C-o split request')
if (!/active_pane=pane-1 panes=2 /.test(step(65).line))
  fail('C-o split did not focus pane-1: ' + step(65).line)
one(step(66).mstatus, /^info messages_status active=1 pane=pane-1 entries=37 /, 'messages visible split pane-1')
one(step(67).reqs, /^info window_request .*op=focus .*fields="pane":"pane-0"$/, 'second C-o focus pane-0')
if (!/active_pane=pane-0 /.test(step(67).line))
  fail('second C-o did not focus pane-0: ' + step(67).line)
one(step(68).mstatus, /^info messages_status active=1 pane=pane-0 entries=37 /, 'messages visible pane-0')
one(step(69).buries, /^info host_bury action=bury source=key ok=1 result=ok /, 'split q bury')
one(step(70).mstatus, /^info messages_status active=1 pane=pane-1 entries=37 /, 'q leaves messages in pane-1')
one(step(71).reqs, /^info window_request .*op=focus .*fields="pane":"pane-1"$/, 'third C-o focus pane-1')
one(step(72).mstatus, /^info messages_status active=1 pane=pane-1 entries=37 /, 'messages visible focused pane-1')
one(step(73).closes, /^info messages_close action=close pane=pane-1 entries=37 .* source=key$/, 'Escape closes last split messages')
one(step(74).mstatus, /^info messages_status active=0 pane=- entries=37 /, 'messages inactive after Escape')
one(step(75).prompts, /^info host_prompt active=1 kind=execute .* event=open$/, 'execute overlay open')
one(step(76).yells, /^info host_yell source=script .* text="Overlay prompt yell"$/, 'yell over prompt/overlay')
one(step(76).statuses, /^info host_status text="Overlay prompt yell" theme=dark$/, 'yell status over prompt/overlay')
none(step(76).results, /action=cancel/, 'yell closed execute overlay early')
one(step(77).prompts, /^info host_prompt active=1 kind=execute .* event=cancel$/, 'Escape cancels execute overlay')
none(step(77).statuses, /Overlay prompt yell/, 'next key did not clear overlay yell')
one(step(79).prompts, /^info host_prompt active=1 kind=spell-check .*text="" event=open$/, 'spell prompt open')
one(step(80).prompts, /^info host_prompt active=1 kind=spell-check .*text="<redacted>" event=edit$/, 'spell prompt edit redacted')
if (!/command=text <redacted> /.test(step(80).line))
  fail('script_step leaked spell prompt text: ' + step(80).line)
one(step(81).yells, /^info host_yell source=spell op= code= context=service surface=editable mode=editable hot_ms=2000 entries=[0-9]+ text="hello \(OR  help hell hellos\)"$/, 'spell misspelling yell')
one(step(81).statuses, /^info host_status text="hello \(OR  help hell hellos\)"/, 'spell misspelling status')
one(step(84).says, /^info host_say source=spell context=service surface=editable mode=editable entries=[0-9]+ text="OK"$/, 'spell known say')
one(step(84).statuses, /^info host_status text="OK" theme=dark$/, 'spell known status')
one(step(85).opens, /^info messages_open ok=1 active=1 pane=pane-[0-9]+ entries=40 scroll=[0-9]+ rows=9 source=key$/, 'spell messages open 40 entries')
one(step(86).items, /^info messages_item .* type=yell .* source=spell text="hello \(OR  help hell hellos\)"$/, 'spell yell in messages list')
one(step(86).items, /^info messages_item .* type=say .* source=spell text="OK"$/, 'spell say in messages list')
none(step(86).items, /helo|SECRET/, 'spell raw prompt word leaked into messages list')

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
const s2 = stepPPM(2), s12 = stepPPM(13), s16 = stepPPM(17), s17 = stepPPM(18)
const s18 = stepPPM(19), s75 = stepPPM(76), s76 = stepPPM(77)
function hot(im, label) {
  const reds = count(im, red, 0, 0, 760, 19)
  const bars = count(im, darkBar, 0, 0, 760, 19)
  if (reds < 200 || reds >= 10000)
    fail(label + ' hot yell text highlight wrong size: ' + reds)
  if (count(im, light, 0, 0, 760, 19) < 20)
    fail(label + ' hot yell emphasized text ink missing')
  if (bars < 500)
    fail(label + ' normal hot-yell bar background missing around highlight: ' + bars)
}
function normal(im, label, lightMin) {
  if (count(im, darkBar, 0, 0, 760, 19) < 10000)
    fail(label + ' normal status background missing: ' + count(im, darkBar, 0, 0, 760, 19))
  if (count(im, red, 0, 0, 760, 19) > 20)
    fail(label + ' unexpected red status hot fill')
  if (lightMin && count(im, light, 0, 0, 760, 19) < lightMin)
    fail(label + ' say text ink missing')
}
hot(s2, 'editable yell')
hot(s17, 'command yell')
hot(s75, 'overlay prompt yell')
normal(s12, 'say command', 20)
normal(s16, 'redacted say', 20)
normal(s18, 'cleared messages', 0)
normal(s76, 'cleared overlay yell', 0)
console.log('  messages/yell/code/status-scroll-split assertions PASS')
NODE
check_ppm_ink "$MY_STEPS/step-19.ppm" 800 400 100
check_ppm_ink "$MY_STEPS/step-53.ppm" 800 400 100
check_ppm_ink "$MY_STEPS/step-76.ppm" 800 400 100

cat >"$MY_DIR/quiet.txt" <<'EOF'
command run yell
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --socket "$MY_SOCK" --token-file "$MY_TOKEN" --role edit --work "$MY_WORK" \
  --script "$MY_DIR/quiet.txt" --exit-after-ms 2600 --ppm-final \
  --ppm "$MY_DIR/quiet.ppm" --width 800 --height 400 \
  >"$MY_DIR/quiet.out" 2>"$MY_DIR/quiet.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: quiet yell host exited $rc" >&2
  cat "$MY_DIR/quiet.out" "$MY_DIR/quiet.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$MY_DIR/quiet.err" || {
  echo "test: quiet yell host missing ready stage" >&2
  cat "$MY_DIR/quiet.err" >&2 || true
  exit 1
}
grep -q '^info host_yell source=command op= code= context=service .* text="Test of Mess.yell"$' "$MY_DIR/quiet.out" || {
  echo "test: quiet yell command log missing" >&2
  grep 'host_yell' "$MY_DIR/quiet.out" >&2 || true
  exit 1
}
grep -q '^info host_detach reason=exit_after_ms$' "$MY_DIR/quiet.out" || {
  echo "test: quiet yell host did not take event-loop timeout" >&2
  tail -20 "$MY_DIR/quiet.out" >&2 || true
  exit 1
}
MY_DIR="$MY_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.MY_DIR
function fail(msg) { console.error('test: quiet yell ' + msg); process.exit(1) }
const buf = fs.readFileSync(path.join(dir, 'quiet.ppm'))
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
if (tok() !== 'P6') fail('bad PPM magic')
const w = Number(tok()), h = Number(tok())
if (w !== 800 || h !== 400 || Number(tok()) !== 255) fail('bad PPM header')
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const data = buf.subarray(pos)
function count(color, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * w + x) * 3
      if (data[i] === color[0] && data[i + 1] === color[1] &&
          data[i + 2] === color[2]) n++
    }
  return n
}
const red = [ 220, 50, 47 ], darkBar = [ 21, 65, 75 ]
const reds = count(red, 0, 0, 760, 19)
const bars = count(darkBar, 0, 0, 760, 19)
if (bars < 10000) fail('quiet yell status background missing: ' + bars)
if (reds < 20) fail('quiet yell red text ink missing: ' + reds)
if (reds > 5000) fail('quiet yell still hot status fill: ' + reds)
console.log('  quiet yell reverted red-on-normal-bar ink=' + reds + ' PASS')
NODE

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: messages/yell service died before cleanup" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$MY_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$MY_SOCK" --token-file "$MY_TOKEN" --role command \
  --session ses_messages_quit <"$MY_DIR/quit.jsonl" \
  >"$MY_DIR/quit.out" 2>"$MY_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: messages/yell service quit exit $rc" >&2
  cat "$MY_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$MY_SOCK" ] && [ ! -e "$MY_TOKEN" ] || {
  echo "test: messages/yell service cleanup incomplete" >&2
  exit 1
}
for f in "$MY_DIR"/*.out "$MY_DIR"/*.err "$MY_DIR"/svc.* \
  "$MY_STEPS"/*.ppm "$MY_DIR/messages.ppm" "$MY_DIR/quiet.ppm"; do
  [ -f "$f" ] || continue
  if grep -Fq "$MY_TOKEN_VALUE" "$f"; then
    echo "test: messages/yell capability token leaked into $f" >&2
    exit 1
  fi
done

# Supervisor-unavailable failure: direct code command does not silently fall
# back to the static/no-adapter path; it yells the sanitized structured
# supervisor_unavailable error, keeps the Dir pane non-blank, and logs the yell
# in the Messages view; subsequent key clears the echo.
MYF_DIR="$TMP/messages-yell-fail"
MYF_RUNTIME="$MYF_DIR/runtime"
MYF_WORK="$MYF_DIR/work"
MYF_SOCK="$MYF_RUNTIME/context.sock"
MYF_TOKEN="$MYF_RUNTIME/token"
MYF_STEPS="$MYF_DIR/steps"
mkdir -p "$MYF_RUNTIME" "$MYF_WORK" "$MYF_STEPS"
chmod 700 "$MYF_RUNTIME"
printf 'alpha\n' >"$MYF_WORK/a.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$MYF_RUNTIME" \
  --work "$MYF_WORK" --context-id ctx-host-messages-fail --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-supervisor "$MYF_DIR/missing-supervisor" \
  >"$MYF_DIR/svc.out" 2>"$MYF_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MYF_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: code-fail service exited early" >&2
    cat "$MYF_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MYF_SOCK" ] || {
  echo "test: code-fail service socket missing" >&2
  cat "$MYF_DIR/svc.err" >&2 || true
  exit 1
}
MYF_TOKEN_VALUE=$(cat "$MYF_TOKEN")
cat >"$MYF_DIR/script.txt" <<'EOF'
open-dir .
command run code
key C-l
command run messages
messages list
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$MYF_SOCK" --token-file "$MYF_TOKEN" --role edit --work "$MYF_WORK" \
  --exit-after-ready --script "$MYF_DIR/script.txt" \
  --ppm-step-dir "$MYF_STEPS" --ppm "$MYF_DIR/fail.ppm" \
  --width 800 --height 400 >"$MYF_DIR/run.out" 2>"$MYF_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: code-fail host exited $rc" >&2
  cat "$MYF_DIR/run.out" "$MYF_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$MYF_DIR/run.err" || {
  echo "test: code-fail host missing ready stage" >&2
  cat "$MYF_DIR/run.err" >&2 || true
  exit 1
}
MYF_DIR="$MYF_DIR" MYF_WORK="$MYF_WORK" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.MYF_DIR
const work = process.env.MYF_WORK
const lines = fs.readFileSync(path.join(dir, 'run.out'), 'utf8').split('\n')
const steps = {}
function blank() {
  return { reqs: [], cmds: [], statuses: [], yells: [], opens: [], items: [],
           closes: [] }
}
let p = blank()
function fail(msg) { console.error('test: code-fail ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) p.reqs.push(line)
  else if (line.startsWith('info host_command kind=')) p.cmds.push(line)
  else if (line.startsWith('info host_status ')) p.statuses.push(line)
  else if (line.startsWith('info host_yell ')) p.yells.push(line)
  else if (line.startsWith('info messages_open ')) p.opens.push(line)
  else if (line.startsWith('info messages_item ')) p.items.push(line)
  else if (line.startsWith('info messages_close ')) p.closes.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...p }
      p = blank()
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
const errText = 'supervisor_unavailable: container supervisor is unavailable (not accessible)'
const errRe = errText.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const workRe = fs.realpathSync(work).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
one(step(2).reqs, new RegExp('^info window_request .*op=code-session .*fields="action":"create","agent":"planner","work":"' + workRe + '"$'), 'code failure request')
one(step(2).cmds, /^info host_command kind=execute command="code" source=direct context=service ok=0 result=error response_ok=0 .*reason=error .*mode=dir$/, 'code failure command log')
one(step(2).yells, new RegExp('^info host_yell source=service op=code-session code=supervisor_unavailable context=service surface=dir mode=dir hot_ms=2000 entries=1 text="' + errRe + '"$'), 'code failure yell')
one(step(2).statuses, new RegExp('^info host_status text="' + errRe + '" theme=dark$'), 'code failure status')
if (!new RegExp('active_pane=pane-0 panes=1 .*active_kind=listing active_title="Dir ' + work + '" ').test(step(2).line))
  fail('code failure left blank/changed pane: ' + step(2).line)
none(step(3).statuses, /supervisor_unavailable/, 'next key did not clear failure yell')
one(step(4).cmds, /^info host_command kind=execute command="messages" source=direct context=service ok=1 result=ok /, 'messages command log')
one(step(4).opens, /^info messages_open ok=1 active=1 pane=pane-0 entries=1 scroll=0 rows=19 source=command$/, 'messages command open')
one(step(4).statuses, /^info host_status text="Messages: 1 message" theme=dark$/, 'messages one message status')
one(step(5).items, /^info messages_item index=0 seq=1 type=yell time=[0-9]+ source=service:code-session text="supervisor_unavailable: container supervisor is unavailable \(not accessible\)"$/, 'failure in messages list')
one(step(6).closes, /^info messages_close action=close pane=pane-0 entries=1 .* source=key$/, 'messages close after failure')
const buf = fs.readFileSync(path.join(dir, 'steps', 'step-02.ppm'))
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
tok(); const w = Number(tok()), h = Number(tok()); tok()
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const data = buf.subarray(pos)
let red = 0
for (let y = 0; y < 19; y++)
  for (let x = 0; x < 760; x++) {
    const i = (y * w + x) * 3
    if (data[i] === 220 && data[i + 1] === 50 && data[i + 2] === 47) red++
  }
if (red < 8000) fail('failure yell hot status fill missing: ' + red)
console.log('  code_unavailable yell/no-blank/messages assertions PASS')
NODE
check_ppm_ink "$MYF_STEPS/step-02.ppm" 800 400 100
if grep -Fq "$MYF_TOKEN_VALUE" "$MYF_DIR"/run.out "$MYF_DIR"/run.err \
   "$MYF_DIR"/svc.* "$MYF_STEPS"/*.ppm "$MYF_DIR"/fail.ppm; then
  echo "test: code-fail capability token leaked" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: code-fail service died before cleanup" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$MYF_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$MYF_SOCK" --token-file "$MYF_TOKEN" --role command \
  --session ses_code_fail_quit <"$MYF_DIR/quit.jsonl" \
  >"$MYF_DIR/quit.out" 2>"$MYF_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: code-fail service quit exit $rc" >&2
  cat "$MYF_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$MYF_SOCK" ] && [ ! -e "$MYF_TOKEN" ] || {
  echo "test: code-fail service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS native host say/yell/messages log+special view (split/bury/scroll/global keys/timeout/PPM/redaction) and direct code focus/create+failure yell"

