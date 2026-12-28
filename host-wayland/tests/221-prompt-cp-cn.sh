#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 221. Prompt editor C-p/C-n line motion vs A-p/A-n history:
# In Code (multiline) and shell command prompts C-p/C-n move the point to the
# previous/next line without recalling history or changing text, while
# A-p/A-n recall/restore the prompt history/draft (Up/Down retain history).
P221_DIR="$TMP/prompt-cp-cn"
P221_RT="$P221_DIR/runtime"
P221_WORK="$P221_DIR/work"
P221_SOCK="$P221_RT/context.sock"
P221_TOKEN="$P221_RT/token"
mkdir -p "$P221_RT" "$P221_WORK"
chmod 700 "$P221_RT"
"$GO_WRAPPER" --service socket --runtime-dir "$P221_RT" --work "$P221_WORK" \
  --context-id ctx-host-p221 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$P221_DIR/svc.out" 2>"$P221_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$P221_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 221 service exited early" >&2
    cat "$P221_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$P221_SOCK" ] || {
  echo "test: 221 context socket did not appear" >&2
  cat "$P221_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$P221_DIR/script.txt" <<'SCRIPT'
focus ses_main
key Enter
text one
key Enter
key Enter
text alpha
key A-j
text beta
key C-p
key C-p
key C-n
key C-n
key A-p
key A-n
key Escape
command run shell command in buffer
text echo one
key Enter
shell-wait 1500
command run shell command in buffer
text alpha
key A-j
text beta
key C-p
key C-n
key A-p
key A-n
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$P221_SOCK" --token-file "$P221_TOKEN" --role edit \
  --exit-after-ready --script "$P221_DIR/script.txt" \
  --width 800 --height 400 --no-syntax \
  >"$P221_DIR/out" 2>"$P221_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 221 host exited $rc" >&2
  cat "$P221_DIR/out" "$P221_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$P221_DIR/err" || {
  echo "test: 221 host missing ready stage" >&2
  cat "$P221_DIR/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$P221_DIR/out"; then
  echo "test: 221 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$P221_DIR/out" >&2 || true
  cat "$P221_DIR/out" >&2 || true
  exit 1
fi
node - "$P221_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], histories: [], keys: [], reqs: [], events: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keys.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 221 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
if (Object.keys(steps).length !== 28)
  fail('expected 28 script steps, got ' + Object.keys(steps).length)
for (let n = 1; n <= 28; n++) {
  const st = step(n)
  if (!/response_ok=1 /.test(st.line))
    fail('step ' + n + ' response_ok mismatch: ' + st.line)
}
// Code prompt: multiline point motion via C-p/C-n, history via A-p/A-n.
one(step(4).prompts, /kind=code-prompt .*text="one" event=submit$/, 'submit one')
one(step(8).prompts, /kind=code-prompt .*text="alpha\\nbeta" event=edit$/, 'multiline text')
one(step(8).cursors, /^info host_prompt_cursor active=1 kind=code-prompt cursor=10 len=10 text="alpha\\nbeta" event=edit$/, 'end cursor')
one(step(9).cursors, /^info host_prompt_cursor active=1 kind=code-prompt cursor=4 len=10 text="alpha\\nbeta" event=edit$/, 'C-p moves to previous line')
none(step(9).histories, /action=(prev|next|prev_empty|next_empty)/, 'C-p is not history')
none(step(9).keys, /seq="C-p"/, 'C-p not unbound')
one(step(10).cursors, /cursor=0 len=10 text="alpha\\nbeta"/, 'second C-p clamps line start')
one(step(11).cursors, /cursor=6 len=10 text="alpha\\nbeta"/, 'C-n moves to next line start')
one(step(12).cursors, /cursor=10 len=10 text="alpha\\nbeta"/, 'C-n moves to line 2 end')
none(step(12).histories, /action=(prev|next|prev_empty|next_empty)/, 'C-n is not history')
one(step(13).prompts, /kind=code-prompt .*text="one" event=history$/, 'A-p recalls history')
one(step(13).histories, /^info host_prompt_history kind=code-prompt hist=chat action=prev session=ses_main index=0 count=1$/, 'A-p history metadata')
one(step(14).prompts, /kind=code-prompt .*text="alpha\\nbeta" event=history$/, 'A-n restores draft')
one(step(14).histories, /action=next session=ses_main index=-1 count=1$/, 'A-n draft metadata')
// Shell prompt: C-p/C-n line motion, A-p/A-n history.
one(step(18).prompts, /kind=shell .*text="echo one" event=submit$/, 'shell submit')
one(step(20).prompts, /kind=shell .*event=open$/, 'second shell prompt open')
one(step(23).prompts, /kind=shell .*text="alpha\\nbeta" event=edit$/, 'shell multiline text')
one(step(24).cursors, /^info host_prompt_cursor active=1 kind=shell cursor=4 len=10 text="alpha\\nbeta" event=edit$/, 'shell C-p point motion')
none(step(24).histories, /action=(prev|next|prev_empty|next_empty)/, 'shell C-p is not history')
one(step(25).cursors, /^info host_prompt_cursor active=1 kind=shell cursor=10 len=10 text="alpha\\nbeta" event=edit$/, 'shell C-n point motion')
one(step(26).prompts, /kind=shell .*text="echo one" event=history$/, 'shell A-p recall')
one(step(27).prompts, /kind=shell .*text="alpha\\nbeta" event=history$/, 'shell A-n draft')
const reqs = Object.values(steps).flatMap(s => s.reqs)
if (reqs.some(l => /op=code-prompt .*"text":"alpha/.test(l)))
  fail('prompt point motion leaked a code-prompt request: ' + JSON.stringify(reqs))
const events = Object.values(steps).flatMap(s => s.events)
if (events.some(l => /"(command","mark-unset"|"key","C-[pn]")/.test(l)))
  fail('C-p/C-n leaked service events: ' + JSON.stringify(events))
console.log('  prompt C-p/C-n point motion + A-p/A-n history assertions PASS')
NODE
if grep -Fq "$(cat "$P221_TOKEN")" "$P221_DIR/out"; then
  echo "test: 221 token leaked into host log" >&2
  exit 1
fi
echo "test: PASS 221 prompt C-p/C-n point motion and A-p/A-n history"
