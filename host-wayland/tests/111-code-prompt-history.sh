#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 111. Code prompt/steer editing parity and prompt history:
#     separate global persistent New Code Session (hist=initial, code-new only)
#     and regular prompt/steer history (hist=chat, every code-prompt/code-steer)
#     shared across sessions and host restarts (32 bounded newest-first, consecutive duplicate suppression,
#     draft save/restore, reopen reset, cancel/empty-safe, service-error
#     retention, separate files/restart persistence), shared
#     prompt editing (C-y clipboard paste with Wayland/internal precedence and
#     no service events, CRLF/CR-to-LF multiline preservation in Code prompts
#     with panel growth, TAB/other controls single-line normalization, UTF-8
#     cursor stepping and cap-safe truncation, A-b/A-b/A-f/A-f word movement,
#     C-k kill-to-end with slice kill-ring/editor semantics, save-as/open-file prompt
#     coverage), shell/compile history isolation, PPM/log/token/workspace
#     non-leak.
CPH_DIR="$TMP/cph"
CPH_RUNTIME="$CPH_DIR/runtime"
CPH_WORK="$CPH_DIR/work"
CPH_SOCK="$CPH_RUNTIME/context.sock"
CPH_TOKEN="$CPH_RUNTIME/token"
CPH_STEPS="$CPH_DIR/steps"
mkdir -p "$CPH_RUNTIME" "$CPH_WORK" "$CPH_STEPS"
chmod 700 "$CPH_RUNTIME"
printf 'package parser\n' >"$CPH_WORK/parser.go"
printf 'hello world\n' >"$CPH_WORK/clip.txt"
printf 'alpha\n' >"$CPH_WORK/a.txt"
( cd "$CPH_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$CPH_DIR/workspace.before"

"$GO_WRAPPER" --service socket --runtime-dir "$CPH_RUNTIME" --work "$CPH_WORK" \
  --context-id ctx-host-cph --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CPH_DIR/svc.out" 2>"$CPH_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CPH_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 111 socket service exited early" >&2
    cat "$CPH_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CPH_SOCK" ] || {
  echo "test: 111 context socket did not appear" >&2
  cat "$CPH_DIR/svc.err" >&2 || true
  exit 1
}
CPH_TOKEN_VALUE=$(cat "$CPH_TOKEN")

run_cph_host() {
  name=$1
  role=$2
  script=$3
  shift 3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$CPH_SOCK" --token-file "$CPH_TOKEN" \
    --role "$role" --exit-after-ready --script "$script" "$@" \
    >"$CPH_DIR/$name.out" 2>"$CPH_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 111 host $name exited $rc" >&2
    cat "$CPH_DIR/$name.out" "$CPH_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$CPH_DIR/$name.err" || {
    echo "test: 111 host $name missing ready stage" >&2
    cat "$CPH_DIR/$name.err" >&2 || true
    exit 1
  }
}

# ---- 1. Code prompt/steer history editing + isolation -------------------
cat >"$CPH_DIR/history.txt" <<'EOF'
focus ses_main
key Enter
key Space
text prompt one
key Space
key Enter
key Enter
key A-p
key A-n
text prompt two
key Enter
key Enter
text draft text
key A-p
key A-p
key A-p
key A-n
key A-n
key A-n
key Up
key Down
key C-g
key Enter
key A-p
key Escape
key Enter
key End
key Enter
key Enter
key A-p
key A-p
key C-g
command run code steer
text steer alpha
key Enter
command run code steer
key A-p
key A-n
text steer beta
key Enter
command run code steer
key A-p
key A-p
key A-n
key A-n
key C-g
key Enter
key C-a
key C-k
key Space
key Enter
key A-p
key C-g
focus ses_sub
key Enter
key A-p
key A-n
text sub one
key Enter
key Enter
key A-p
key C-g
focus ses_main
key Enter
key A-p
key A-n
key C-a
key C-k
key Escape
EOF
run_cph_host history edit "$CPH_DIR/history.txt" \
  --ppm-step-dir "$CPH_STEPS" --ppm "$CPH_DIR/history.ppm" \
  --width 800 --height 400

node - "$CPH_DIR/history.out" "$CPH_STEPS" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const stepsDir = process.argv[3]
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], histories: [], placeholders: [],
           panels: [], pastes: [], results: [], errors: [], reqs: [],
           responses: [], events: [], clip: [], statuses: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_placeholder ')) pending.placeholders.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info clipboard ')) pending.clip.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 111 history ' + msg); process.exit(1) }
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
if (Object.keys(steps).length !== 69)
  fail('expected 69 script steps, got ' + Object.keys(steps).length)
for (let n = 1; n <= 69; n++) {
  const st = step(n)
  if (!/response_ok=1 /.test(st.line))
    fail('step ' + n + ' response_ok mismatch: ' + st.line)
}
// Trimmed submit records non-empty history once and sends trimmed text.
one(step(2).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'open code prompt')
one(step(2).placeholders, /^info host_prompt_placeholder active=1 kind=code-prompt present=0 len=0$/, 'empty initial placeholder')
one(step(7).placeholders, /^info host_prompt_placeholder active=1 kind=code-prompt present=1 len=10$/, 'history placeholder on reopen')
one(step(23).placeholders, /^info host_prompt_placeholder active=1 kind=code-prompt present=1 len=10$/, 'history placeholder stays newest')
one(step(23).prompts, /kind=code-prompt .*text="draft text" event=open$/, 'reopen after C-g restores cancelled draft')
one([].concat(...Object.values(steps).map(s => s.placeholders)), /^info host_prompt_placeholder active=1 kind=code-steer present=1 len=10$/, 'steer placeholder')
one(step(6).prompts, /^info host_prompt active=1 kind=code-prompt .*text="prompt one" event=submit$/, 'trimmed submit text')
one(step(6).histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=1$/, 'first add')
one(step(6).reqs, /op=code-prompt .*fields="session":"ses_main","text":"prompt one"$/, 'trimmed request')
one(step(6).results, /^info host_prompt_result kind=code-prompt action=submit session=ses_main ok=1 response_ok=1 code=$/, 'submit result')
// Recall after reopen starts at newest; next restores the empty draft.
one(step(8).prompts, /kind=code-prompt .*text="prompt one" event=history$/, 'A-p recall')
one(step(8).histories, /kind=code-prompt hist=chat action=prev session=ses_main index=0 count=1$/, 'A-p metadata')
one(step(9).prompts, /kind=code-prompt .*text="" event=history$/, 'A-n restore empty draft')
one(step(9).histories, /action=next session=ses_main index=-1 count=1$/, 'A-n metadata')
one(step(11).histories, /action=add session=ses_main index=0 count=2$/, 'second add')
one(step(11).reqs, /op=code-prompt .*"session":"ses_main","text":"prompt two"$/, 'second request')
// Draft save / navigate / restore and boundary no-ops.
one(step(14).prompts, /kind=code-prompt .*text="prompt two" event=history$/, 'draft saved, newest recalled')
one(step(15).prompts, /kind=code-prompt .*text="prompt one" event=history$/, 'older recalled')
none(step(16).histories, /action=(prev|next|add)/, 'A-p at oldest no-op')
none(step(16).prompts, /event=history/, 'A-p at oldest no prompt log')
one(step(17).prompts, /text="prompt two" event=history$/, 'A-n forward')
one(step(18).prompts, /text="draft text" event=history$/, 'draft restored')
one(step(18).histories, /action=next .*index=-1 count=2$/, 'draft restore metadata')
none(step(19).histories, /action=(prev|next|add)/, 'A-n at newest no-op')
one(step(20).prompts, /text="prompt two" event=history$/, 'Up recall')
one(step(21).prompts, /text="draft text" event=history$/, 'Down restore draft')
// Cancel neither adds nor corrupts history.
one(step(22).prompts, /kind=code-prompt .*text="draft text" event=cancel$/, 'cancel prompt')
none(step(22).reqs, /op=code-prompt|op=code-steer/, 'cancel no request')
none(step(22).histories, /action=add/, 'cancel no history add')
one(step(24).prompts, /text="prompt two" event=history$/, 'reopen after cancel starts newest')
one(step(26).prompts, /kind=code-prompt .*text="prompt two" event=open$/, 'Escape cancel restores recalled text')
// Consecutive duplicate newest is ignored.
one(step(28).histories, /kind=code-prompt hist=chat action=duplicate session=ses_main index=0 count=2$/, 'duplicate suppressed')
none(step(28).histories, /action=add/, 'duplicate no add')
one(step(30).prompts, /text="prompt two" event=history$/, 'duplicate recall newest')
one(step(31).prompts, /text="prompt one" event=history$/, 'duplicate not between history items')
// Steer shares the per-session history and records trims.
one(step(35).histories, /kind=code-steer hist=chat action=add session=ses_main index=0 count=3$/, 'steer add')
one(step(35).reqs, /op=code-steer .*"session":"ses_main","text":"steer alpha"$/, 'steer request')
one(step(35).results, /kind=code-steer action=submit session=ses_main ok=1 response_ok=1 code=$/, 'steer result')
one(step(37).prompts, /kind=code-steer .*text="steer alpha" event=history$/, 'steer recall')
one(step(38).prompts, /kind=code-steer .*text="" event=history$/, 'steer A-n draft')
one(step(40).histories, /kind=code-steer hist=chat action=add session=ses_main index=0 count=4$/, 'second steer add')
one(step(42).prompts, /kind=code-steer .*text="steer beta" event=history$/, 'steer beta recall')
one(step(43).prompts, /kind=code-steer .*text="steer alpha" event=history$/, 'steer alpha recall')
one(step(44).prompts, /kind=code-steer .*text="steer beta" event=history$/, 'steer forward')
one(step(45).prompts, /kind=code-steer .*text="" event=history$/, 'steer draft restore')
one(step(47).prompts, /kind=code-prompt .*text="prompt one" event=open$/, 'Code prompt restores draft after steer cancel')
// Empty submit rejected, prompt stays open, no request/history add.
one(step(51).errors, /^info host_prompt_error kind=code-prompt target=ses_main reason=empty_prompt$/, 'empty submit error')
none(step(51).reqs, /op=code-prompt|op=code-steer/, 'empty submit no request')
none(step(51).histories, /action=add/, 'empty submit no history add')
none(step(51).prompts, /event=(submit|cancel)/, 'empty submit prompt stays open')
one(step(52).prompts, /kind=code-prompt .*text="steer beta" event=history$/, 'empty submit history intact')
// Global history: ses_sub sees ses_main's entries, and ses_main sees ses_sub's.
one(step(55).prompts, /kind=code-prompt target=ses_sub session=ses_sub text="" event=open$/, 'ses_sub open')
one(step(56).histories, /kind=code-prompt hist=chat action=prev session=ses_sub index=0 count=4$/, 'ses_sub global history')
one(step(56).prompts, /kind=code-prompt .*text="steer beta" event=history$/, 'ses_sub recalls global newest')
one(step(57).histories, /kind=code-prompt hist=chat action=next session=ses_sub index=-1 count=4$/, 'ses_sub draft restore')
one(step(59).histories, /action=add session=ses_sub index=0 count=5$/, 'ses_sub add global')
one(step(59).reqs, /op=code-prompt .*"session":"ses_sub","text":"sub one"$/, 'ses_sub request')
one(step(61).prompts, /kind=code-prompt .*text="sub one" event=history$/, 'ses_sub recall newest')
one(step(65).histories, /action=prev session=ses_main index=0 count=5$/, 'ses_main sees shared history')
one(step(65).prompts, /kind=code-prompt .*text="sub one" event=history$/, 'ses_main recalls shared newest')
one(step(66).prompts, /kind=code-prompt .*text="steer beta" event=history$/, 'ses_main draft restore')
const reqText = Object.values(steps).flatMap(s => s.reqs)
const cp = reqText.filter(l => /op=code-prompt /.test(l))
const cs = reqText.filter(l => /op=code-steer /.test(l))
if (cp.length !== 4) fail('expected 4 code-prompt requests got ' + cp.length)
if (cs.length !== 2) fail('expected 2 code-steer requests got ' + cs.length)
for (const l of Object.values(steps).flatMap(s => s.histories)) {
  if (/ text=/.test(l)) fail('history metadata leaked text: ' + l)
}
for (const l of Object.values(steps).flatMap(s => s.placeholders)) {
  if (!/^info host_prompt_placeholder active=1 kind=code-(prompt|steer) present=[01] len=[0-9]+$/.test(l))
    fail('bad placeholder metadata: ' + l)
}
// Bred-style ghost placeholder is visible: the empty prompt input row at
// step 7 (history "prompt one") has more non-fill ink than the initial empty
// input at step 2 (only its cursor bar), with the same panel geometry.
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const start = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', start, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok())
  tok()
  pos += buf[pos] === 13 ? 2 : 1
  return { w, h, data: buf.subarray(pos) }
}
function panelField(panel, name) {
  const m = panel.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
function inputInk(im, panel, lineH, fill) {
  const x0 = panelField(panel, 'input_x')
  const y0 = panelField(panel, 'input_y')
  const w = panelField(panel, 'input_w')
  let n = 0
  for (let y = y0 + 2; y < y0 + lineH - 2; y++) {
    for (let x = x0; x < x0 + w; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] !== fill[0] || im.data[i + 1] !== fill[1] ||
          im.data[i + 2] !== fill[2]) n++
    }
  }
  return n
}
const vpLine = lines.find(l => l.startsWith('info viewport ')) || ''
const lineH = Number((vpLine.match(/ line_h=(\d+)/) || [])[1])
if (!(lineH > 0)) fail('missing viewport line_h for placeholder PPM check')
const panel2 = step(2).panels.find(l => l.includes('kind=code-prompt '))
const panel7 = step(7).panels.find(l => l.includes('kind=code-prompt '))
if (!panel2 || !panel7) fail('missing code-prompt panel geometry for placeholder PPM check')
const im2 = readPPM(stepsDir + '/step-02.ppm')
const im7 = readPPM(stepsDir + '/step-07.ppm')
const inputX = panelField(panel7, 'input_x')
const inputY = panelField(panel7, 'input_y')
const inputW = panelField(panel7, 'input_w')
const fillIndex = ((inputY + Math.floor(lineH / 2)) * im7.w +
  (inputX + inputW - 2)) * 3
const fill = [ im7.data[fillIndex], im7.data[fillIndex + 1], im7.data[fillIndex + 2] ]
const ink2 = inputInk(im2, panel2, lineH, fill)
const ink7 = inputInk(im7, panel7, lineH, fill)
if (!(ink7 > ink2 + 20))
  fail('Code prompt placeholder pixels missing: step2=' + ink2 + ' step7=' + ink7)
console.log('  code prompt/steer history editing/isolation assertions PASS')
NODE
check_ppm_ink "$CPH_DIR/history.ppm" 800 400 100

# ---- 2. Word editing and C-k in save-as / open-file prompts -------------
cat >"$CPH_DIR/edit.txt" <<'EOF'
open-file a.txt 1 1
key C-x C-w
key A-b
key A-b
key A-f
key A-f
key Home
key A-f
key C-k
key C-k
key End
text .txt
key C-a
key A-f
key C-k
key C-g
key C-x C-f
text one two three
key A-b
key A-b
key A-f
key C-k
key C-k
key Home
key A-f
key A-b
key A-f
key End
key A-b
key Escape
EOF
run_cph_host edit edit "$CPH_DIR/edit.txt" --width 800 --height 300

node - "$CPH_DIR/edit.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], reqs: [], errors: [], clip: [], events: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info clipboard ')) pending.clip.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 111 edit ' + msg); process.exit(1) }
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
if (Object.keys(steps).length !== 30)
  fail('expected 30 edit steps, got ' + Object.keys(steps).length)
function cursor(n, cur, len, text, kind) {
  one(step(n).cursors, new RegExp('^info host_prompt_cursor active=1 kind=' +
      kind + ' cursor=' + cur + ' len=' + len + ' text="' + text +
      '" event=edit$'), 'step ' + n + ' cursor')
}
one(step(2).cursors, /^info host_prompt_cursor active=1 kind=save-as cursor=5 len=5 text="a\.txt" event=open$/, 'save-as open cursor')
cursor(3, 2, 5, 'a\\.txt', 'save-as')
cursor(4, 0, 5, 'a\\.txt', 'save-as')
cursor(5, 1, 5, 'a\\.txt', 'save-as')
cursor(6, 5, 5, 'a\\.txt', 'save-as')
cursor(7, 0, 5, 'a\\.txt', 'save-as')
cursor(8, 1, 5, 'a\\.txt', 'save-as')
cursor(9, 1, 1, 'a', 'save-as')
none(step(10).cursors, /event=edit/, 'C-k at end no-op')
none(step(10).prompts, /event=edit/, 'C-k at end no prompt edit')
none(step(11).cursors, /event=edit/, 'End at end no-op')
cursor(12, 5, 5, 'a\\.txt', 'save-as')
cursor(13, 0, 5, 'a\\.txt', 'save-as')
cursor(14, 1, 5, 'a\\.txt', 'save-as')
cursor(15, 1, 1, 'a', 'save-as')
one(step(16).prompts, /kind=save-as .*text="a" event=cancel$/, 'save-as cancel')
none(step(16).reqs, /op=save-as/, 'save-as cancel no request')
one(step(17).prompts, /kind=open-file .*text="" event=open$/, 'open-file open')
cursor(18, 13, 13, 'one two three', 'open-file')
cursor(19, 8, 13, 'one two three', 'open-file')
cursor(20, 4, 13, 'one two three', 'open-file')
cursor(21, 7, 13, 'one two three', 'open-file')
cursor(22, 7, 7, 'one two', 'open-file')
none(step(23).cursors, /event=edit/, 'C-k at end no-op open-file')
cursor(24, 0, 7, 'one two', 'open-file')
cursor(25, 3, 7, 'one two', 'open-file')
cursor(26, 0, 7, 'one two', 'open-file')
cursor(27, 3, 7, 'one two', 'open-file')
cursor(28, 7, 7, 'one two', 'open-file')
cursor(29, 4, 7, 'one two', 'open-file')
one(step(30).prompts, /kind=open-file .*text="one two" event=cancel$/, 'open-file cancel')
none(step(30).reqs, /op=open-file/, 'open-file cancel no request')
for (const n of [3,4,5,6,7,8,9,12,13,14,15,18,19,20,21,22,24,25,26,27,28,29]) {
  const m = step(n).line.match(/response_ok=(\d+)/)
  if (!m || m[1] !== '1') fail('edit step ' + n + ' response_ok mismatch')
}
console.log('  prompt word edit/C-k save-as/open-file assertions PASS')
NODE

# ---- 3. Clipboard paste in prompts: precedence, normalization, UTF-8 ----
cat >"$CPH_DIR/paste.txt" <<'EOF'
open-file clip.txt 1 1
point 0
key C-space
point 5
key A-w
focus ses_main
key Enter
key C-y
key C-a
key C-k
key Escape
clipboard set line1\nline2\tend
key Enter
key C-y
key C-a
key C-k
key Backspace
key C-a
key C-k
key Escape
key Enter
text AB
key Left
clipboard set xé😀y
key C-y
key Left
key Left
key Left
key Left
key Left
key Right
key Right
key Right
key Right
key Escape
key Enter
clipboard clear
key C-y
key Escape
EOF
run_cph_host paste edit "$CPH_DIR/paste.txt" --width 800 --height 300

node - "$CPH_DIR/paste.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], pastes: [], panels: [], reqs: [],
           events: [], clip: [], histories: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info clipboard ')) pending.clip.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 111 paste ' + msg); process.exit(1) }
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
if (Object.keys(steps).length !== 39)
  fail('expected 39 paste steps, got ' + Object.keys(steps).length)
one(step(5).clip, /^info clipboard action=copy source=key ok=1 bytes=5$/, 'internal copy')
one(step(8).pastes, /^info host_prompt_paste kind=code-prompt source=key origin=kill-ring action=paste ok=1 bytes=5 inserted=5 truncated=0 cursor=5$/, 'kill-ring paste log')
one(step(8).prompts, /kind=code-prompt .*text="hello" event=edit$/, 'kill-ring paste text')
one(step(8).cursors, /kind=code-prompt cursor=5 len=5 text="hello" event=edit$/, 'kill-ring paste cursor')
none(step(8).events, /C-y|yank-text/, 'prompt paste no service key/yank')
none(step(8).reqs, /op=apply|op=code-prompt|op=code-steer/, 'prompt paste no request')
one(step(14).pastes, /kind=code-prompt source=key origin=internal action=paste ok=1 bytes=15 inserted=15 truncated=0 cursor=15$/, 'multiline paste log')
one(step(14).prompts, /kind=code-prompt .*text="line1\\nline2 end" event=edit$/, 'multiline paste keeps newline, normalizes tab')
one(step(14).cursors, /kind=code-prompt cursor=15 len=15 text="line1\\nline2 end" event=edit$/, 'multiline paste cursor')
one(step(14).panels, /^info host_prompt_panel active=1 kind=code-prompt .*input_rows=2 .*cursor=15 .*input_line=1 /, 'multiline paste grows code prompt panel')
none(step(14).events, /C-y|yank-text/, 'normalized paste no service event')
one(step(25).pastes, /kind=code-prompt source=key origin=internal action=paste ok=1 bytes=8 inserted=8 truncated=0 cursor=9$/, 'utf8 paste log')
one(step(25).prompts, /kind=code-prompt .*text="Axé😀yB" event=edit$/, 'utf8 paste text')
one(step(25).cursors, /kind=code-prompt cursor=9 len=10 text="Axé😀yB" event=edit$/, 'utf8 paste cursor')
const utf8Cursors = [[26,8],[27,4],[28,2],[29,1],[30,0],[31,1],[32,2],[33,4],[34,8]]
for (const [n, cur] of utf8Cursors) {
  one(step(n).cursors, new RegExp('kind=code-prompt cursor=' + cur +
      ' len=10 text="Axé😀yB" event=edit$'), 'step ' + n + ' utf8 cursor')
  none(step(n).events, /C-y|yank-text/, 'step ' + n + ' no service event')
}
one(step(35).prompts, /kind=code-prompt .*text="Axé😀yB" event=cancel$/, 'utf8 cancel text')
one(step(37).clip, /^info clipboard action=clear source=script ok=1$/, 'clipboard clear')
one(step(38).pastes, /^info host_prompt_paste kind=code-prompt source=key origin=none action=paste ok=0 bytes=0 inserted=0 truncated=0 reason=no_clipboard$/, 'empty clipboard paste no-op')
none(step(38).events, /C-y|yank-text/, 'empty paste no service event')
none(step(38).reqs, /op=apply/, 'empty paste no service apply')
console.log('  prompt clipboard paste normalization/UTF-8 assertions PASS')
NODE

# ---- 4. Prompt paste never logs content or sends service events --------
cat >"$CPH_DIR/paste-secret.txt" <<'EOF'
focus ses_main
key Enter
clipboard set PASTESECRET\nvalue
key C-y
key Escape
EOF
run_cph_host paste-secret edit "$CPH_DIR/paste-secret.txt" --width 800 --height 300
node - "$CPH_DIR/paste-secret.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 111 paste-secret ' + msg); process.exit(1) }
let pasteLine = null
for (const l of lines) {
  if (l.startsWith('info host_prompt_paste ')) {
    pasteLine = pasteLine || l
    if (l.includes('PASTESECRET'))
      fail('paste log leaked clipboard content: ' + l)
  }
  if (l.startsWith('info clipboard ') && l.includes('PASTESECRET'))
    fail('clipboard log leaked clipboard content: ' + l)
  if (/^info window_event .*C-y|^info window_event .*yank-text/.test(l))
    fail('prompt paste leaked service event: ' + l)
  if (/^info window_event type=apply/.test(l))
    fail('prompt paste leaked service apply: ' + l)
}
if (!pasteLine ||
    !/origin=internal action=paste ok=1 bytes=17 inserted=17 truncated=0/.test(pasteLine))
  fail('paste log missing/mismatch: ' + pasteLine)
console.log('  prompt paste no-secret/no-service-event assertions PASS')
NODE

# ---- 5. Prompt paste cap: bounded truncation + UTF-8 boundary -----------
CPH_LONG=$(node -e 'process.stdout.write("a".repeat(3000))')
cat >"$CPH_DIR/paste-long.txt" <<'EOF'
focus ses_main
key Enter
key C-y
key Escape
EOF
run_cph_host paste-long edit "$CPH_DIR/paste-long.txt" \
  --clipboard-text "$CPH_LONG" --width 800 --height 300
node - "$CPH_DIR/paste-long.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 111 paste-long ' + msg); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
one(/^info host_prompt_paste kind=code-prompt source=key origin=internal action=paste ok=1 bytes=3000 inserted=3000 truncated=0 cursor=3000$/, 'large paste log')
one(/^info host_prompt_cursor active=1 kind=code-prompt cursor=3000 len=3000 /, 'large paste prompt len')
console.log('  prompt large paste accepted assertions PASS')
NODE
CPH_UTF8_LONG=$(node -e 'process.stdout.write("a".repeat(2046)+"é"+"b".repeat(100))')
run_cph_host paste-long-utf8 edit "$CPH_DIR/paste-long.txt" \
  --clipboard-text "$CPH_UTF8_LONG" --width 800 --height 300
node - "$CPH_DIR/paste-long-utf8.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 111 paste-long-utf8 ' + msg); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
one(/^info host_prompt_paste kind=code-prompt source=key origin=internal action=paste ok=1 bytes=2148 inserted=2148 truncated=0 cursor=2148$/, 'utf8 large paste log')
one(/^info host_prompt_cursor active=1 kind=code-prompt cursor=2148 len=2148 /, 'utf8 large paste prompt len')
console.log('  prompt paste UTF-8 large-paste assertions PASS')
NODE

# ---- 6. History bound (32 newest entries, oldest dropped) --------------
{
  echo 'focus ses_main'
  i=1
  while [ "$i" -le 34 ]; do
    echo 'key Enter'
    echo "text p$i"
    echo 'key Enter'
    i=$((i + 1))
  done
  echo 'key Enter'
  i=1
  while [ "$i" -le 33 ]; do
    echo 'key A-p'
    i=$((i + 1))
  done
  echo 'key Escape'
} >"$CPH_DIR/bound.txt"
run_cph_host bound edit "$CPH_DIR/bound.txt" --width 800 --height 300
node - "$CPH_DIR/bound.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 111 bound ' + msg); process.exit(1) }
const adds = lines.filter(l => /^info host_prompt_history kind=code-prompt hist=chat action=add /.test(l))
if (adds.length !== 34) fail('expected 34 add logs got ' + adds.length)
const counts = adds.map(l => Number((l.match(/ count=(\d+)/) || [])[1]))
if (counts[31] !== 32 || counts[32] !== 32 || counts[33] !== 32)
  fail('history did not cap at 32: ' + counts.slice(-4))
const rec = lines.filter(l => /^info host_prompt_history kind=code-prompt hist=chat action=prev /.test(l))
if (rec.length !== 32)
  fail('expected 32 prev moves (33rd at oldest no-op) got ' + rec.length)
const last = rec[rec.length - 1]
if (!/ index=31 count=32$/.test(last))
  fail('oldest recall metadata wrong: ' + last)
if (!lines.some(l => /^info host_prompt_cursor active=1 kind=code-prompt cursor=2 len=2 text="p3" event=history$/.test(l)))
  fail('oldest retained entry should be p3')
const prompts = lines.filter(l => /^info host_prompt active=1 kind=code-prompt /.test(l))
const recalls = prompts.filter(l => /event=history$/.test(l))
if (recalls.length !== 32)
  fail('expected 32 history prompt logs got ' + recalls.length)
if (!/text="p34" event=history$/.test(recalls[0]))
  fail('newest recall should be p34: ' + recalls[0])
if (!/text="p3" event=history$/.test(recalls[31]))
  fail('oldest recall should be p3: ' + recalls[31])
console.log('  prompt history 32-entry bound assertions PASS')
NODE

# ---- 7. Service-error submit keeps history ------------------------------
cat >"$CPH_DIR/readonly.txt" <<'EOF'
focus ses_main
key Enter
text denied prompt
key Enter
key Enter
key Up
key Escape
EOF
run_cph_host readonly read-only "$CPH_DIR/readonly.txt" --width 800 --height 300
node - "$CPH_DIR/readonly.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], histories: [], results: [], responses: [], reqs: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 111 readonly ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
one(steps[4].results, /^info host_prompt_result kind=code-prompt action=submit session=ses_main ok=1 response_ok=0 code=capability_denied$/, 'denied submit result')
one(steps[4].responses, /^info service_response .*ok=0 .*code=capability_denied/, 'denied service response')
one(steps[4].histories, /action=add session=ses_main index=0 count=1$/, 'denied submit recorded')
one(steps[6].prompts, /kind=code-prompt .*text="denied prompt" event=history$/, 'history survives service error')
one(steps[6].histories, /action=prev session=ses_main index=0 count=1$/, 'history recall after error')
console.log('  prompt history service-error retention assertions PASS')
NODE

# ---- 8. Shell/compile histories stay separate and unchanged -------------
cat >"$CPH_DIR/shellcompile.txt" <<'EOF'
focus ses_main
key Enter
text code-only
key Enter
command run shell command in buffer
text true
key Enter
shell-wait 3000
focus ses_main
command run shell command in buffer
key Up
key Up
key Down
key Escape
command run compile
text true
key Enter
shell-wait 3000
focus ses_main
command run compile
key Up
key Up
key Down
key Escape
EOF
run_cph_host shellcompile edit "$CPH_DIR/shellcompile.txt" --width 800 --height 300
node - "$CPH_DIR/shellcompile.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 111 shellcompile ' + msg); process.exit(1) }
const shellPrompts = lines.filter(l => l.startsWith('info host_prompt ') && /kind=shell /.test(l))
const compilePrompts = lines.filter(l => l.startsWith('info host_prompt ') && /kind=compile /.test(l))
if (!shellPrompts.some(l => /text="true" event=history$/.test(l)))
  fail('shell history Up did not recall true')
if (!shellPrompts.some(l => /text="" event=history$/.test(l)))
  fail('shell history Down did not restore draft')
if (shellPrompts.some(l => /text="code-only"/.test(l)))
  fail('shell history merged Code history')
if (!compilePrompts.some(l => /text="true" event=history$/.test(l)))
  fail('compile history Up did not recall true')
if (!compilePrompts.some(l => /text="" event=history$/.test(l)))
  fail('compile history Down did not restore draft')
if (compilePrompts.some(l => /text="code-only"/.test(l)))
  fail('compile history merged Code history')
if (lines.some(l => /^info host_prompt_history kind=(shell|compile) /.test(l)))
  fail('shell/compile history unexpectedly used Code history metadata')
if (!lines.some(l => /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=1$/.test(l)))
  fail('Code history add missing before shell/compile checks')
console.log('  shell/compile history isolation assertions PASS')
NODE

# ---- 9. Persistent Code history across host restart + sessions ----------
CPH_HIST_FILE="$CPH_DIR/code-history.txt"
cat >"$CPH_DIR/persist-write.txt" <<'EOF'
focus ses_main
key Enter
text persisted alpha
key Enter
key Enter
text persisted beta
key Enter
key Escape
EOF
run_cph_host persist-write edit "$CPH_DIR/persist-write.txt" \
  --code-history-file "$CPH_HIST_FILE" --width 800 --height 300
[ -s "$CPH_HIST_FILE" ] || {
  echo "test: 111 persisted history file missing" >&2
  exit 1
}
[ "$(stat -c '%a' "$CPH_HIST_FILE")" = "600" ] || {
  echo "test: 111 persisted history file mode want 600 got $(stat -c '%a' "$CPH_HIST_FILE")" >&2
  exit 1
}
cat >"$CPH_DIR/persist-read.txt" <<'EOF'
focus ses_sub
key Enter
key A-p
key A-p
key Escape
EOF
run_cph_host persist-read edit "$CPH_DIR/persist-read.txt" \
  --code-history-file "$CPH_HIST_FILE" --width 800 --height 300
node - "$CPH_DIR/persist-read.out" "$CPH_HIST_FILE" <<'NODE'
const fs = require('fs')
const out = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const hist = fs.readFileSync(process.argv[3], 'utf8')
function fail(msg) { console.error('test: 111 persist ' + msg); process.exit(1) }
const rec = out.filter(l => /^info host_prompt_history kind=code-prompt hist=chat action=prev /.test(l))
const prompts = out.filter(l => /^info host_prompt .*event=history$/.test(l))
if (rec.length !== 2) fail('expected 2 persisted recalls got ' + JSON.stringify(rec))
if (!/action=prev session=ses_sub index=0 count=2$/.test(rec[0]) ||
    !/action=prev session=ses_sub index=1 count=2$/.test(rec[1]))
  fail('persisted recall metadata mismatch: ' + JSON.stringify(rec))
if (!/text="persisted beta" event=history$/.test(prompts[0]) ||
    !/text="persisted alpha" event=history$/.test(prompts[1]))
  fail('persisted recall order mismatch: ' + JSON.stringify(prompts))
if (!out.some(l => /^info host_prompt_history_file hist=chat action=load count=2 ok=1$/.test(l)))
  fail('persisted history load log missing')
if (!out.some(l => /^info host_prompt_placeholder active=1 kind=code-prompt present=1 len=14$/.test(l)))
  fail('persisted newest placeholder missing on open')
if (hist.split('\n')[0] !== 'persisted beta' ||
    hist.split('\n')[1] !== 'persisted alpha')
  fail('persisted history file content/order mismatch')
if (out.filter(l => /^info host_prompt_history( |_file )/.test(l))
         .some(l => /persisted (alpha|beta)/.test(l)))
  fail('persisted prompt text leaked into history metadata')
console.log('  persistent Code history across restart/session assertions PASS')
NODE

# ---- 10. Separate initial/first-prompt Code history (Bred code vs code.chat) ----
CPH_INIT_CHAT="$CPH_DIR/code-chat-history.txt"
CPH_INIT_FIRST="$CPH_DIR/code-initial-history.txt"
cat >"$CPH_DIR/initial-history.txt" <<'EOF'
focus ses_main
key Enter
text chat seed
key Enter
key Escape
key N
text initial seed
key Enter
key Enter
key A-p
key A-n
key Escape
key Enter
text first alpha
key Enter
key Enter
key A-p
key A-n
key Escape
command run code steer
key A-p
key Escape
key N
key A-p
key A-n
key Escape
EOF
run_cph_host initial-history edit "$CPH_DIR/initial-history.txt" \
  --code-history-file "$CPH_INIT_CHAT" \
  --code-initial-history-file "$CPH_INIT_FIRST" \
  --width 800 --height 300

node - "$CPH_DIR/initial-history.out" "$CPH_INIT_CHAT" "$CPH_INIT_FIRST" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const chatFile = process.argv[3]
const initFile = process.argv[4]
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], histories: [], placeholders: [],
           panels: [], reqs: [], events: [], statuses: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_placeholder ')) pending.placeholders.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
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
function fail(msg) { console.error('test: 111 initial-history ' + msg); process.exit(1) }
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
if (Object.keys(steps).length !== 26)
  fail('expected 26 initial-history steps, got ' + Object.keys(steps).length)
// Regular Code prompt records chat history only.
one(step(4).histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=1$/, 'chat seed add')
// New Code Session prompt adds to the separate initial history only; every
// code-prompt (including the first prompt of a just-created session) uses chat
// history and never sees the initial entry.
one(step(8).histories, /^info host_prompt_history kind=code-new hist=initial action=add session= index=0 count=1$/, 'code-new initial add')
one(step(8).reqs, /op=code-session .*"action":"create"/, 'new session create')
one(step(9).prompts, /^info host_prompt active=1 kind=code-prompt .*text="" event=open$/, 'first code-prompt open')
one(step(9).placeholders, /^info host_prompt_placeholder active=1 kind=code-prompt present=1 len=9$/, 'first code-prompt placeholder uses chat not initial')
one(step(10).histories, /^info host_prompt_history kind=code-prompt hist=chat action=prev session=ses_created_\d+ index=0 count=1$/, 'first code-prompt recalls chat')
one(step(10).prompts, /kind=code-prompt .*text="chat seed" event=history$/, 'first code-prompt sees chat seed only')
none(step(10).prompts, /text="initial seed"/, 'first code-prompt did not see initial history')
one(step(11).histories, /^info host_prompt_history kind=code-prompt hist=chat action=next session=ses_created_\d+ index=-1 count=1$/, 'first prompt draft restore')
one(step(13).prompts, /^info host_prompt active=1 kind=code-prompt .*text="" event=open$/, 'reopened code-prompt')
one(step(15).histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_created_\d+ index=0 count=2$/, 'first prompt submit chat add')
one(step(15).reqs, /op=code-prompt .*"text":"first alpha"$/, 'first code-prompt request')
one(step(16).placeholders, /^info host_prompt_placeholder active=1 kind=code-prompt present=1 len=11$/, 'later prompt placeholder uses chat')
one(step(17).histories, /^info host_prompt_history kind=code-prompt hist=chat action=prev session=ses_created_\d+ index=0 count=2$/, 'later prompt recall chat')
one(step(17).prompts, /kind=code-prompt .*text="first alpha" event=history$/, 'later prompt recalls newest chat entry')
one(step(18).histories, /^info host_prompt_history kind=code-prompt hist=chat action=next session=ses_created_\d+ index=-1 count=2$/, 'chat draft restore')
one(step(18).prompts, /kind=code-prompt .*text="" event=history$/, 'chat draft restored empty')
// code-steer always uses chat history too.
one(step(20).prompts, /^info host_prompt active=1 kind=code-steer .*event=open$/, 'steer open')
one(step(21).histories, /^info host_prompt_history kind=code-steer hist=chat action=prev session=ses_created_\d+ index=0 count=2$/, 'steer recall chat')
one(step(21).prompts, /kind=code-steer .*text="first alpha" event=history$/, 'steer recalls chat newest')
// New Code Session prompt sees only initial history (initial seed), never chat.
one(step(23).prompts, /^info host_prompt active=1 kind=code-new .*event=open$/, 'code-new open')
one(step(23).placeholders, /^info host_prompt_placeholder active=1 kind=code-new present=1 len=12$/, 'code-new placeholder uses initial')
one(step(24).histories, /^info host_prompt_history kind=code-new hist=initial action=prev session= index=0 count=1$/, 'code-new initial prev')
one(step(24).prompts, /kind=code-new .*text="initial seed" event=history$/, 'code-new recalls initial seed only')
one(step(25).histories, /^info host_prompt_history kind=code-new hist=initial action=next session= index=-1 count=1$/, 'code-new draft restore')
// Separate persistence files, modes/content and no metadata text leak.
const chat = fs.readFileSync(chatFile, 'utf8').trimEnd().split('\n')
const init = fs.readFileSync(initFile, 'utf8').trimEnd().split('\n')
if (chat.length !== 2 || chat[0] !== 'first alpha' || chat[1] !== 'chat seed')
  fail('chat history file mismatch: ' + JSON.stringify(chat))
if (init.length !== 1 || init[0] !== 'initial seed')
  fail('initial history file mismatch: ' + JSON.stringify(init))
if (fs.statSync(chatFile).mode & 0o777 !== 0o600 ||
    fs.statSync(initFile).mode & 0o777 !== 0o600)
  fail('Code history file mode is not 0600')
if (lines.filter(l => /^info host_prompt_history( |_file )/.test(l))
         .some(l => /chat seed|first alpha/.test(l)))
  fail('Code history metadata leaked prompt text')
console.log('  separate initial/chat Code history assertions PASS')
NODE
[ "$(stat -c '%a' "$CPH_INIT_CHAT")" = "600" ] &&
  [ "$(stat -c '%a' "$CPH_INIT_FIRST")" = "600" ] || {
  echo "test: 111 initial Code history file mode mismatch" >&2
  exit 1
}

cat >"$CPH_DIR/initial-read.txt" <<'EOF'
focus ses_main
key Enter
key A-p
key Escape
key N
key A-p
key Escape
key C-x k
EOF
run_cph_host initial-read edit "$CPH_DIR/initial-read.txt" \
  --code-history-file "$CPH_INIT_CHAT" \
  --code-initial-history-file "$CPH_INIT_FIRST" \
  --width 800 --height 300
grep -q '^info code_prompt_meta kind=code-prompt model="[^"]*" enter=1 source=render$' \
  "$CPH_DIR/initial-read.out" || {
  echo "test: 111 code-prompt model/enter meta missing" >&2
  grep '^info code_prompt_meta ' "$CPH_DIR/initial-read.out" >&2 || true
  exit 1
}
node - "$CPH_DIR/initial-read.out" <<'NODE'
const fs = require('fs')
const out = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 111 initial-persist ' + msg); process.exit(1) }
if (!out.some(l => /^info host_prompt_history_file hist=chat action=load count=2 ok=1$/.test(l)))
  fail('chat history load log missing')
if (!out.some(l => /^info host_prompt_history_file hist=initial action=load count=1 ok=1$/.test(l)))
  fail('initial history load log missing')
const prompts = out.filter(l => l.startsWith('info host_prompt '))
if (!prompts.some(l => /kind=code-prompt .*text="first alpha" event=history$/.test(l)))
  fail('persisted chat recall missing')
if (prompts.some(l => /kind=code-prompt .*text="initial seed" event=history$/.test(l)))
  fail('persisted code-prompt saw initial history')
if (!prompts.some(l => /kind=code-new .*text="initial seed" event=history$/.test(l)))
  fail('persisted initial recall missing')
if (!out.some(l => /^info host_prompt_placeholder active=1 kind=code-new present=1 len=12$/.test(l)))
  fail('persisted initial placeholder missing')
console.log('  persistent separate initial/chat Code history assertions PASS')
NODE

# ---- 11. New Code Session prompt history (Bred initial prompt A-p/A-n) ----
CPH_NEW_CHAT="$CPH_DIR/code-new-chat.txt"
CPH_NEW_FIRST="$CPH_DIR/code-new-initial.txt"
cat >"$CPH_DIR/code-new-history.txt" <<'EOF'
focus ses_main
key Enter
text chat only
key Enter
key Escape
key N
key A-p
key A-n
text Alpha title
key Enter
key N
key A-p
key A-n
key Up
key Down
key Escape
key C-x k
EOF
run_cph_host code-new-history edit "$CPH_DIR/code-new-history.txt" \
  --code-history-file "$CPH_NEW_CHAT" \
  --code-initial-history-file "$CPH_NEW_FIRST" \
  --width 800 --height 300
node - "$CPH_DIR/code-new-history.out" "$CPH_NEW_CHAT" "$CPH_NEW_FIRST" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const chatFile = process.argv[3]
const initFile = process.argv[4]
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], histories: [], placeholders: [],
           reqs: [], keys: [], events: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_placeholder ')) pending.placeholders.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keys.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 111 code-new-history ' + msg); process.exit(1) }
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
function req(n, re) {
  if (!step(n).reqs.some(r => re.test(r)))
    fail('missing request ' + re + ' in ' + JSON.stringify(step(n).reqs))
}
if (Object.keys(steps).length !== 17)
  fail('expected 17 code-new history steps, got ' + Object.keys(steps).length)
one(step(4).histories, /^info host_prompt_history kind=code-prompt hist=chat action=add session=ses_main index=0 count=1$/, 'chat seed add')
// Opening New Code Session uses initial history (not chat), and A-p/A-n are
// history commands rather than an unbound-key shrug.
one(step(6).prompts, /^info host_prompt active=1 kind=code-new target= session= text="" event=open$/, 'code-new open')
one(step(6).placeholders, /^info host_prompt_placeholder active=1 kind=code-new present=0 len=0$/, 'code-new initial placeholder isolated from chat')
one(step(7).histories, /^info host_prompt_history kind=code-new hist=initial action=prev_empty session= index=-1 count=0$/, 'code-new A-p empty initial history')
none(step(7).keys, /seq="A-p"/, 'code-new A-p no shrug')
one(step(8).histories, /^info host_prompt_history kind=code-new hist=initial action=next_empty session= index=-1 count=0$/, 'code-new A-n empty initial history')
none(step(8).keys, /seq="A-n"/, 'code-new A-n no shrug')
// Submit adds the entered title to initial history only; reopening shows the
// newest initial placeholder and A-p/A-n/Up/Down recall/restore the draft.
one(step(10).histories, /^info host_prompt_history kind=code-new hist=initial action=add session= index=0 count=1$/, 'code-new title initial add')
one(step(10).reqs, /op=code-session .*"action":"create","title":"Alpha title"/, 'code-new create request')
one(step(11).placeholders, /^info host_prompt_placeholder active=1 kind=code-new present=1 len=11$/, 'code-new placeholder shows initial newest')
one(step(12).histories, /^info host_prompt_history kind=code-new hist=initial action=prev session= index=0 count=1$/, 'code-new A-p recall metadata')
one(step(12).prompts, /kind=code-new .*text="Alpha title" event=history$/, 'code-new A-p recalls title')
one(step(13).histories, /^info host_prompt_history kind=code-new hist=initial action=next session= index=-1 count=1$/, 'code-new A-n draft metadata')
one(step(13).prompts, /kind=code-new .*text="" event=history$/, 'code-new A-n restores draft')
one(step(14).prompts, /kind=code-new .*text="Alpha title" event=history$/, 'code-new Up recalls title')
one(step(15).prompts, /kind=code-new .*text="" event=history$/, 'code-new Down restores draft')
none(step(16).prompts, /event=cancel$/, 'code-new Escape did not cancel/close draft')
req(17, /op=close-buffer /, 'code-new explicit C-x k close')
if (fs.readFileSync(chatFile, 'utf8').trimEnd() !== 'chat only')
  fail('chat history file mismatch: ' + JSON.stringify(fs.readFileSync(chatFile, 'utf8')))
if (fs.readFileSync(initFile, 'utf8').trimEnd() !== 'Alpha title')
  fail('initial history file mismatch: ' + JSON.stringify(fs.readFileSync(initFile, 'utf8')))
if (lines.filter(l => /^info host_prompt_history( |_file )/.test(l))
         .some(l => /chat only|Alpha title/.test(l)))
  fail('code-new history metadata leaked prompt text')
console.log('  code-new initial prompt history assertions PASS')
NODE

# ---- 12. Code prompt placeholder Enter submits (Bred), whitespace rejects ----
CPH_PH_CHAT="$CPH_DIR/code-placeholder-chat.txt"
cat >"$CPH_DIR/placeholder-submit.txt" <<'EOF'
focus ses_main
key Enter
text placeholder one
key Enter
key Enter
key Enter
key Enter
key Space
key Space
key Enter
key Escape
command run code steer
key Enter
EOF
run_cph_host placeholder-submit edit "$CPH_DIR/placeholder-submit.txt" \
  --code-history-file "$CPH_PH_CHAT" --width 800 --height 300
node - "$CPH_DIR/placeholder-submit.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], histories: [], placeholders: [], reqs: [], errors: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_prompt_placeholder ')) pending.placeholders.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 111 placeholder ' + msg); process.exit(1) }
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
if (Object.keys(steps).length !== 13)
  fail('expected 13 placeholder steps, got ' + Object.keys(steps).length)
one(step(5).placeholders, /^info host_prompt_placeholder active=1 kind=code-prompt present=1 len=15$/, 'code-prompt placeholder visible')
one(step(6).prompts, /kind=code-prompt .*text="placeholder one" event=submit$/, 'code-prompt Enter submits placeholder text')
one(step(6).reqs, /op=code-prompt .*"session":"ses_main","text":"placeholder one"$/, 'code-prompt placeholder request')
one(step(6).histories, /kind=code-prompt hist=chat action=duplicate session=ses_main index=0 count=1$/, 'placeholder submit dedupes history')
one(step(10).errors, /^info host_prompt_error kind=code-prompt target=ses_main reason=empty_prompt$/, 'whitespace-only still rejects empty_prompt')
none(step(10).reqs, /op=code-prompt|op=code-steer/, 'whitespace-only no request')
none(step(10).prompts, /event=(submit|cancel)/, 'whitespace-only prompt stays open')
one(step(11).prompts, /kind=code-prompt .*event=cancel$/, 'whitespace-only Escape cancel')
one(step(12).placeholders, /^info host_prompt_placeholder active=1 kind=code-steer present=1 len=15$/, 'code-steer placeholder visible')
one(step(13).prompts, /kind=code-steer .*text="placeholder one" event=submit$/, 'code-steer Enter submits placeholder text')
one(step(13).reqs, /op=code-steer .*"session":"ses_main","text":"placeholder one"$/, 'code-steer placeholder request')
one(step(13).histories, /kind=code-steer hist=chat action=duplicate session=ses_main index=0 count=1$/, 'steer placeholder dedupes history')
console.log('  Code prompt/steer placeholder Enter submit assertions PASS')
NODE

# ---- Code prompt/steer header model+enter icon hover pointer + click submit ----
cat >"$CPH_DIR/enter-click.txt" <<'EOF'
focus ses_main
key Enter
text prompt enter click
cursor-probe 787 370
pointer-enter 300 370
cursor-probe 300 370
pointer-enter 787 370
cursor-probe 787 370
pointer-enter 787 370
click-at 787 370
command run code steer
text steer enter click
pointer-enter 787 370
click-at 787 370
EOF
run_cph_host enter-click edit "$CPH_DIR/enter-click.txt" --width 800 --height 400
node - "$CPH_DIR/enter-click.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], ptr: [], reqs: [], results: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function fail(msg) { console.error('test: 111 enter-click ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
// Probe over the prompt header enter icon is pointer; header elsewhere default.
one(step(4).cursors, /^info host_cursor kind=pointer .* source=probe /, 'code-prompt enter pointer probe')
one(step(6).cursors, /^info host_cursor kind=default .* source=probe /, 'code-prompt header default probe')
one(step(8).cursors, /^info host_cursor kind=pointer .* source=probe /, 'code-prompt enter hover pointer probe')
// Clicking the enter icon submits the prompt/steer with the current text.
one(step(10).ptr, /^info prompt_pointer kind=code-prompt action=activate source=pointer row=0 index=-1 count=0 reason=enter$/, 'code-prompt enter click activate')
one(step(10).prompts, /kind=code-prompt .*text="prompt enter click" event=submit$/, 'code-prompt enter click submit')
one(step(10).reqs, /op=code-prompt .*"session":"ses_main","text":"prompt enter click"$/, 'code-prompt enter click request')
one(step(10).results, /kind=code-prompt action=submit session=ses_main ok=1 response_ok=1 code=$/, 'code-prompt enter click result')
one(step(14).ptr, /^info prompt_pointer kind=code-steer action=activate source=pointer row=0 index=-1 count=0 reason=enter$/, 'code-steer enter click activate')
one(step(14).prompts, /kind=code-steer .*text="steer enter click" event=submit$/, 'code-steer enter click submit')
one(step(14).reqs, /op=code-steer .*"session":"ses_main","text":"steer enter click"$/, 'code-steer enter click request')
one(step(14).results, /kind=code-steer action=submit session=ses_main ok=1 response_ok=1 code=$/, 'code-steer enter click result')
console.log('  Code prompt/steer enter icon pointer/click assertions PASS')
NODE

# ---- Global checks: workspace, token, no secret in paste/clipboard -------
( cd "$CPH_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$CPH_DIR/workspace.after"
cmp -s "$CPH_DIR/workspace.before" "$CPH_DIR/workspace.after" || {
  echo "test: 111 workspace mutated" >&2
  diff -u "$CPH_DIR/workspace.before" "$CPH_DIR/workspace.after" >&2 || true
  exit 1
}
if grep -Fq "$CPH_TOKEN_VALUE" "$CPH_DIR"/*.out "$CPH_DIR"/*.err \
    "$CPH_DIR"/svc.* 2>/dev/null; then
  echo "test: 111 capability token leaked into logs" >&2
  exit 1
fi
if grep -E '^info (host_prompt_paste|clipboard) ' "$CPH_DIR/paste-secret.out" |
   grep -Fq 'PASTESECRET'; then
  echo "test: 111 pasted secret leaked into paste/clipboard logs" >&2
  exit 1
fi

cat >"$CPH_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CPH_SOCK" --token-file "$CPH_TOKEN" --role command \
  --session ses_cph_quit <"$CPH_DIR/quit.jsonl" \
  >"$CPH_DIR/quit.out" 2>"$CPH_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 111 service quit exit want 0 got $rc" >&2
  cat "$CPH_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$CPH_SOCK" ] && [ ! -e "$CPH_TOKEN" ] || {
  echo "test: 111 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS Code prompt editing parity/history/paste under Weston"
