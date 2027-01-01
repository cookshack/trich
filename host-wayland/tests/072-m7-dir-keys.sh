#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T5 host Dir keymap alignment with Electron Bred Dir/View bindings plus
# global C-x C-j Parent alias. Covers n/p/Up/Down/C-n/C-p, Enter, ^, g, marks
# m/u/U/t, s n/s s chords (including pending s prefix), F filter prompt,
# r/+ /c/d/D/T/e/o prompts/ops, Space/Backspace scroll, removed invented keys
# (j/k/r refresh/f filter/Space mark/c create/m mkdir/R rename/C copy/x delete)
# not colliding, unsupported Electron Dir keys as local no-ops, C-x C-j parent
# reveal for editable file + workspace root from Code/Dir, C-x d prompt,
# PPM/token checks.
M7T5_DIR="$TMP/m7t5"
M7T5_RUNTIME="$M7T5_DIR/runtime"
M7T5_WORK="$M7T5_DIR/work"
M7T5_SOCK="$M7T5_RUNTIME/context.sock"
M7T5_TOKEN="$M7T5_RUNTIME/token"
M7T5_STEPS="$M7T5_DIR/steps"
M7T5_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
M7T5_BIN="$M7T5_DIR/bin"
mkdir -p "$M7T5_RUNTIME" "$M7T5_WORK/sub" "$M7T5_STEPS" "$M7T5_BIN"
chmod 700 "$M7T5_RUNTIME"
cat >"$M7T5_BIN/xdg-open" <<'SH'
#!/bin/sh
printf '%s' "$1" >"$M7T5_XDG_LOG"
exit 0
SH
chmod +x "$M7T5_BIN/xdg-open"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7T5_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M7T5_WORK/sub/util.go"
printf 'notes\n' >"$M7T5_WORK/notes.txt"
# Make the sub directory deterministically newest so default time-desc
# (intermingled dirs/files) selects it first for Enter/^ regardless of
# filesystem timestamp granularity.
touch -t 202001010000 "$M7T5_WORK/notes.txt" "$M7T5_WORK/parser.go" \
  "$M7T5_WORK/sub/util.go"
touch -t 202001010001 "$M7T5_WORK/sub"
"$GO_WRAPPER" --service socket --runtime-dir "$M7T5_RUNTIME" \
  --work "$M7T5_WORK" --context-id ctx-host-m7t5 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T5_FIXTURE" \
  >"$M7T5_DIR/svc.out" 2>"$M7T5_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T5_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T5 socket service exited early" >&2
    cat "$M7T5_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T5_SOCK" ] || {
  echo "test: M7-T5 context socket did not appear" >&2
  cat "$M7T5_DIR/svc.err" >&2 || true
  exit 1
}
M7T5_TOKEN_VALUE=$(cat "$M7T5_TOKEN")
cat >"$M7T5_DIR/script.txt" <<EOF
open-dir .
key n
key p
key Down
key Up
key C-n
key C-p
key j
key k
key Enter
key ^
key g
key F
text txt
key Enter
key F
key Backspace
key Backspace
key Backspace
key Escape
key F
key Escape
dir filter
key s s
key s n
key s
key s
key s
key n
dir select 0
key m
key m
key u
key u
dir select 2
key m
dir select 1
key m
key t
key U
key Space
key Backspace
key q
focus view-0
key f
key r
key Escape
key R
key C
key c
key Escape
key x
key d
key n
key D
key n
key m
key +
text keydir2
key Enter
command run create file
text keynew.txt
key Enter
key r
text keyrenamed.txt
key Enter
key c
text keycopied.txt
key Enter
key d
key y
dir reveal $M7T5_WORK/parser.go
key e
focus view-0
key o
focus view-0
key C-x C-j
open-file $M7T5_WORK/sub/util.go 1 1
key C-x C-j
focus ses_main
key C-x C-j
focus ses_main
key C-x d
key Escape
open-dir .
dir filter sub
key v
key ^
dir filter parser.go
key v
open-dir .
dir filter sub
command run dir view
key ^
describe-key open
describe-key key v
key Escape
open-dir .
dir create report.pdf %PDF-1.4
dir filter report.pdf
key v
command run dir view
EOF
set +e
M7T5_XDG_LOG="$M7T5_DIR/xdg.log" PATH="$M7T5_BIN:$PATH" \
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$M7T5_SOCK" --token-file "$M7T5_TOKEN" --role edit \
  --exit-after-ready --script "$M7T5_DIR/script.txt" \
  --ppm-step-dir "$M7T5_STEPS" --ppm "$M7T5_DIR/m7t5.ppm" \
  --width 800 --height 400 >"$M7T5_DIR/run.out" 2>"$M7T5_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T5 host exited $rc" >&2
  cat "$M7T5_DIR/run.out" "$M7T5_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T5_DIR/run.err" || {
  echo "test: M7-T5 host missing ready stage" >&2
  cat "$M7T5_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T5_DIR/run.out"; then
  echo "test: M7-T5 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7T5_DIR/run.out" >&2 || true
  cat "$M7T5_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M7T5_DIR/run.out"; then
  echo "test: M7-T5 host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M7T5_DIR/run.out" >&2 || true
  cat "$M7T5_DIR/run.out" >&2 || true
  exit 1
fi
M7T5_DIR="$M7T5_DIR" M7T5_WORK="$M7T5_WORK" \
M7T5_TOKEN_VALUE="$M7T5_TOKEN_VALUE" node - "$M7T5_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const work = process.env.M7T5_WORK
const parent = require('path').dirname(work)
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const pesc = parent.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const fileAbs = (sub) => (work + '/' + sub).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
const blank = () => ({
  reqs: [], prompts: [], statuses: [], listings: [], responses: [],
  pending: [], errors: [], descs: [], externals: []
})
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info core pending=')) pending.pending.push(line)
  else if (line.startsWith('info describe_key ')) pending.descs.push(line)
  else if (line.startsWith('info host_dir_external ')) pending.externals.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: M7-T5 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function listing(n) {
  for (let i = n; i >= 1; i--) {
    const ls = step(i).listings
    if (ls.length) return ls[ls.length - 1]
  }
  fail('no service_listing line at or before step ' + n)
}
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]*)'))
  return m ? m[1] : ''
}
function eq(got, want, msg) {
  if (got !== want)
    fail(msg + ': got ' + JSON.stringify(got) + ' want ' + JSON.stringify(want))
}
function markCount(n) {
  return step(n).reqs.filter(r => /op=dir .*"action":"mark"/.test(r)).length
}
function req(n, re, desc) {
  one(step(n).reqs, re, desc || ('step ' + n + ' request'))
}
for (let n = 1; n <= 102; n++)
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)

// Navigation n/p + arrows/C-n/C-p, Enter/^, g refresh.
req(2, /op=dir .*"action":"move","delta":1/, 'key n move')
req(3, /op=dir .*"action":"move","delta":-1/, 'key p move')
req(4, /op=dir .*"action":"move","delta":1/, 'key Down move')
req(5, /op=dir .*"action":"move","delta":-1/, 'key Up move')
req(6, /op=dir .*"action":"move","delta":1/, 'key C-n move')
req(7, /op=dir .*"action":"move","delta":-1/, 'key C-p move')
none(step(8).reqs, /op=dir /, 'removed key j')
none(step(9).reqs, /op=dir /, 'removed key k')
one([ step(10).line ], new RegExp('command=key Enter .*active_title="Dir ' + fileAbs('sub') + '"'), 'Enter open sub')
req(11, /op=dir .*"action":"up"/, 'key ^ up')
one([ step(11).line ], new RegExp('command=key \\^ .*active_title="Dir ' + wesc + '"'), 'key ^ back to root')
req(12, /op=dir .*"action":"refresh"/, 'key g refresh')

// Filter moved to F; old f is no-op (and never opens dir-filter).
one(step(13).prompts, new RegExp('kind=dir-filter target=' + wesc + ' .*text="" event=open$'), 'F filter prompt open')
one(step(15).prompts, /kind=dir-filter .*text="txt" event=submit$/, 'F filter submit')
req(15, /op=dir .*"action":"filter","value":"txt"/, 'filter request')
eq(field(listing(15), 'filter'), 'txt', 'filter applied')
eq(field(listing(15), 'entries'), '1', 'filter entries')
one(step(16).prompts, /kind=dir-filter .*text="txt" event=open$/, 'F preload')
one(step(20).prompts, /kind=dir-filter .*text="" event=cancel$/, 'filter Escape cancel')
none(step(20).reqs, /op=dir /, 'filter Escape no request')
one(step(22).prompts, /kind=dir-filter .*text="txt" event=cancel$/, 'preloaded filter Escape cancel')
none(step(22).reqs, /op=dir /, 'preloaded filter Escape no request')
req(23, /op=dir .*"action":"filter","value":""/, 'dir filter clear')
eq(field(listing(23), 'filter'), '', 'filter cleared')
eq(field(listing(23), 'entries'), '3', 'filter clear entries')

// s n/s s chords via combined sequence and pending s prefix.
req(24, /op=dir .*"action":"sort","value":"size"/, 'key s s sort size')
eq(field(listing(24), 'sort'), 'size-asc', 's s sort size listing')
req(25, /op=dir .*"action":"sort","value":"name"/, 'key s n sort name')
eq(field(listing(25), 'sort'), 'name-asc', 's n sort name listing')
one(step(26).pending, /^info core pending=s$/, 'key s pending prefix')
req(27, /op=dir .*"action":"sort","value":"size"/, 'pending s + s sort size')
eq(field(listing(27), 'sort'), 'size-asc', 'pending s s listing')
one(step(28).pending, /^info core pending=s$/, 'second key s pending prefix')
req(29, /op=dir .*"action":"sort","value":"name"/, 'pending s + n sort name')
eq(field(listing(29), 'sort'), 'name-asc', 'pending s n listing')

// Marks: m adds current only (idempotent), u removes current only, U clears,
// t toggles every visible row's mark.
req(30, /op=dir .*"action":"select","index":0/, 'select notes')
req(31, /op=dir .*"action":"mark".*"view":"view-\d+"/, 'm mark notes')
eq(markCount(31), 1, 'm mark count')
eq(field(listing(31), 'marks'), work + '/notes.txt', 'm marks notes')
eq(markCount(32), 0, 'm on marked row no-op')
eq(field(listing(32), 'marks'), work + '/notes.txt', 'm idempotent marks')
req(33, /op=dir .*"action":"mark"/, 'u unmark notes')
eq(markCount(33), 1, 'u unmark request count')
eq(field(listing(33), 'marks'), '', 'u clears current mark')
eq(markCount(34), 0, 'u on unmarked row no-op')
req(36, /op=dir .*"action":"mark"/, 'm mark sub')
eq(field(listing(36), 'marks'), work + '/sub', 'start sub mark')
req(37, /op=dir .*"action":"select","index":1/, 'select parser')
req(38, /op=dir .*"action":"mark"/, 'm mark parser')
eq(field(listing(38), 'marks'), work + '/parser.go,' + work + '/sub', 'two marks')
eq(markCount(39), 3, 't toggle visible rows')
eq(field(listing(39), 'marks'), work + '/notes.txt', 't toggles all visible marks')
req(40, /op=dir .*"action":"clear-marks"/, 'U clear marks')
eq(field(listing(40), 'marks'), '', 'U clears all marks')

// View-mode Space/Backspace scroll, not mark/up.
req(41, /op=view-scroll .*"dy":[1-9]/, 'Space scroll down')
none(step(41).reqs, /op=dir .*"action":"mark"/, 'Space not mark')
none(step(41).reqs, /op=dir /, 'Space no dir op')
req(42, /op=view-scroll .*"dy":-[1-9]/, 'Backspace scroll up')
none(step(42).reqs, /op=dir .*"action":"up"/, 'Backspace not up')
none(step(42).reqs, /op=dir /, 'Backspace no dir op')

// Unsupported/removed keys do not collide or open prompts. Dir q buries the
// Dir view (focus switches to top other), then the test refocuses Dir for the
// remaining Dir key checks.
none(step(43).reqs, /op=dir /, 'q bury not dir op')
req(43, /op=bury /, 'q Dir bury request')
none(step(43).prompts, /dir-/, 'q no prompt')
one(step(44).reqs, /op=focus /, 'refocus Dir after q bury')
none(step(45).reqs, /op=dir /, 'old f filter no-op')
none(step(45).prompts, /kind=dir-filter/, 'old f does not open filter')
one(step(46).prompts, new RegExp('kind=dir-rename .*target=' + fileAbs('parser.go') + ' .*event=open$'), 'r rename prompt')
none(step(46).reqs, /op=dir /, 'rename prompt no immediate request')
one(step(47).prompts, /kind=dir-rename .*event=cancel$/, 'rename Escape cancel')
none(step(48).reqs, /op=dir /, 'old R no-op')
none(step(48).prompts, /dir-/, 'old R no prompt')
none(step(49).reqs, /op=dir /, 'old C no-op')
none(step(49).prompts, /dir-/, 'old C no prompt')
one(step(50).prompts, new RegExp('kind=dir-copy .*target=' + fileAbs('parser.go') + ' .*event=open$'), 'c copy prompt')
one(step(51).prompts, /kind=dir-copy .*event=cancel$/, 'copy Escape cancel')
none(step(52).reqs, /op=dir /, 'old x no-op')
none(step(52).prompts, /dir-delete-confirm/, 'old x no delete prompt')
one(step(53).prompts, new RegExp('kind=dir-delete-confirm .*target=' + fileAbs('parser.go') + ' .*text="' + fileAbs('parser.go') + '" event=open$'), 'd delete prompt')
one(step(54).prompts, /kind=dir-delete-confirm .*event=cancel$/, 'd n cancel')
one(step(55).prompts, new RegExp('kind=dir-delete-confirm .*target=' + fileAbs('parser.go') + ' .*event=open$'), 'D delete prompt')
one(step(56).prompts, /kind=dir-delete-confirm .*event=cancel$/, 'D n cancel')
req(57, /op=dir .*"action":"mark"/, 'm mark after clear')
eq(field(listing(57), 'marks'), work + '/parser.go', 'm marks parser')

// + mkdir, T create, r rename, c copy, d/D delete confirm.
one(step(58).prompts, new RegExp('kind=dir-mkdir target=' + wesc + ' .*event=open$'), '+ mkdir prompt')
one(step(60).prompts, /kind=dir-mkdir .*text="keydir2" event=submit$/, '+ mkdir submit')
req(60, /op=dir .*"action":"mkdir","name":"keydir2"/, 'mkdir request')
if (!fs.statSync(process.env.M7T5_WORK + '/keydir2').isDirectory()) fail('mkdir keydir2 missing')
one(step(61).prompts, new RegExp('kind=dir-create target=' + wesc + ' .*event=open$'), 'create file command prompt')
one(step(63).prompts, /kind=dir-create .*text="keynew.txt" event=submit$/, 'create file submit')
req(63, /op=dir .*"action":"create","name":"keynew.txt"/, 'create request')
one(step(64).prompts, new RegExp('kind=dir-rename .*target=' + fileAbs('keynew.txt') + ' .*event=open$'), 'r rename prompt keynew')
one(step(66).prompts, /kind=dir-rename .*text="keyrenamed.txt" event=submit$/, 'r rename submit')
req(66, new RegExp('op=dir .*"action":"rename","from":"' + fileAbs('keynew.txt') + '","to":"keyrenamed.txt"'), 'rename request')
if (!fs.existsSync(process.env.M7T5_WORK + '/keyrenamed.txt') || fs.existsSync(process.env.M7T5_WORK + '/keynew.txt')) fail('rename keynew->keyrenamed failed')
one(step(67).prompts, new RegExp('kind=dir-copy .*target=' + fileAbs('keyrenamed.txt') + ' .*event=open$'), 'c copy prompt keyrenamed')
one(step(69).prompts, /kind=dir-copy .*text="keycopied.txt" event=submit$/, 'c copy submit')
req(69, new RegExp('op=dir .*"action":"copy","from":"' + fileAbs('keyrenamed.txt') + '","to":"keycopied.txt","recursive":true'), 'copy request')
one(step(70).prompts, new RegExp('kind=dir-delete-confirm .*target=' + fileAbs('keycopied.txt') + ' .*text="' + fileAbs('keycopied.txt') + '" event=open$'), 'd delete prompt keycopied')
one(step(71).prompts, new RegExp('kind=dir-delete-confirm .*text="' + fileAbs('keycopied.txt') + '" event=submit$'), 'd y delete submit')
req(71, new RegExp('op=dir .*"action":"delete","path":"' + fileAbs('keycopied.txt') + '","recursive":true'), 'delete request')
if (fs.existsSync(process.env.M7T5_WORK + '/keycopied.txt')) fail('delete keycopied failed')

// e open/edit, o open in split.
req(72, new RegExp('op=dir .*"action":"reveal","path":"' + fileAbs('parser.go') + '"'), 'reveal parser')
req(73, /op=dir .*"action":"open".*"view":"view-\d+"/, 'e open selected')
one([ step(73).line ], new RegExp('active_kind=editable active_title="' + fileAbs('parser.go') + '"'), 'e opens parser.go')
req(75, /op=dir .*"action":"open".*"open_in":"split".*"orientation":"horizontal"/, 'o open split')
one([ step(75).line ], new RegExp('panes=2 .*active_kind=editable active_title="' + fileAbs('parser.go') + '"'), 'o splits parser.go')

// C-x C-j Parent alias: actual parent+reveal for canonical absolute Dir and
// editable paths; Code falls back to workspace-root open-dir; C-x d opens the
// open-dir prompt with no direct request.
req(77, new RegExp('op=open-dir .*"path":"' + pesc + '","replace":true,"reveal":"' + wesc + '"$'), 'C-x C-j Dir actual parent reveal')
none(step(77).reqs, /op=dir .*"action":"reveal"/, 'C-x C-j Dir no redundant legacy reveal')
one([ step(77).line ], new RegExp('active_kind=listing active_title="Dir ' + pesc + '"'), 'C-x C-j Dir opens parent Dir')
req(79, new RegExp('op=open-dir .*"path":"' + fileAbs('sub') + '","replace":true,"reveal":"' + fileAbs('sub/util.go') + '"$'), 'C-x C-j editable parent combined open-dir reveal')
none(step(79).reqs, /op=dir .*"action":"reveal"/, 'C-x C-j editable no redundant legacy reveal')
one([ step(79).line ], new RegExp('active_kind=listing active_title="Dir ' + fileAbs('sub') + '"'), 'C-x C-j editable opens Dir sub')
req(81, /op=open-dir .*"path":"\."/, 'C-x C-j Code root')
none(step(81).reqs, /"action":"reveal"/, 'C-x C-j Code no reveal')
one([ step(81).line ], new RegExp('active_kind=listing active_title="Dir ' + wesc + '"'), 'C-x C-j Code opens Dir root')
one(step(83).prompts, /host_prompt active=1 kind=open-dir .*event=open$/, 'C-x d opens open-dir prompt')
none(step(83).reqs, /./, 'C-x d prompt no direct request')
one(step(84).prompts, /host_prompt active=1 kind=open-dir .*event=cancel$/, 'C-x d prompt Escape cancel')
none(step(84).reqs, /./, 'C-x d cancel no request')

// Electron Dir v = view: same Enter-style dir open replace path (directories
// navigate, Markdown renders read-only, other files open editable) without
// the markdown source editable flag used by e; command registry `dir view`.
req(87, new RegExp('op=dir .*"action":"open","replace":true,"view":"view-\\d+"$'), 'v open sub Dir')
none(step(87).reqs, /"editable":true/, 'v Dir no editable flag')
one([ step(87).line ], new RegExp('active_kind=listing active_title="Dir ' + fileAbs('sub') + '"'), 'v opens sub Dir listing')
req(88, /op=dir .*"action":"up"/, '^ after v returns root')
req(90, new RegExp('op=dir .*"action":"open","replace":true,"view":"view-\\d+"$'), 'v open parser.go')
none(step(90).reqs, /"editable":true/, 'v parser no editable flag')
one([ step(90).line ], new RegExp('active_kind=editable active_title="' + fileAbs('parser.go') + '"'), 'v opens parser.go editable')
req(93, new RegExp('op=dir .*"action":"open","replace":true,"view":"view-\\d+"$'), 'command run dir view')
none(step(93).reqs, /"editable":true/, 'command run dir view no editable flag')
one([ step(93).line ], new RegExp('active_kind=listing active_title="Dir ' + fileAbs('sub') + '"'), 'dir view opens sub Dir')
one(step(96).descs, /^info describe_key key="v" command="dir view" desc="View selected Dir entry \(directory, Markdown or file\)" context="service" mode=dir found=1$/, 'describe-key Dir v dir view')

// Dir v on a binary file falls back to the OS opener (Bred shell.open file
// URL) instead of sending a service dir open that refuses binary_file.
none(step(101).reqs, /./, 'v pdf external no service request')
one(step(101).externals, /^info host_dir_external action=view ok=1 /, 'v pdf external key launch')
eq(fs.readFileSync(process.env.M7T5_DIR + '/xdg.log', 'utf8'),
   'file://' + work + '/report.pdf', 'v pdf xdg-open file URL')
none(step(102).reqs, /./, 'command run dir view pdf no service request')
one(step(102).externals, /^info host_dir_external action=view ok=1 /, 'command run dir view pdf external launch')

// Token must not appear in logs/output/workspace.
const tok = process.env.M7T5_TOKEN_VALUE
if (tok) {
  for (const f of fs.readdirSync(process.env.M7T5_DIR)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (fs.readFileSync(process.env.M7T5_DIR + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
NODE
check_ppm_ink "$M7T5_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-10.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-15.ppm" 800 400 50
check_ppm_ink "$M7T5_STEPS/step-24.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-31.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-39.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-46.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-61.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-75.ppm" 800 400 100
check_ppm_ink "$M7T5_STEPS/step-79.ppm" 800 400 100
check_ppm_ink "$M7T5_DIR/m7t5.ppm" 800 400 100
for pair in "23 24 sort-size" "30 31 mark-row" "38 39 toggle-marks" \
            "45 46 rename-prompt" "60 61 create-prompt" "74 75 split-open" \
            "78 79 parent-reveal"; do
  a=${pair%% *}
  rest=${pair#* }
  b=${rest%% *}
  label=${rest#* }
  if cmp -s "$M7T5_STEPS/step-$a.ppm" "$M7T5_STEPS/step-$b.ppm"; then
    echo "test: M7-T5 PPM unchanged ($label: $a -> $b)" >&2
    exit 1
  fi
done
if grep -Fq "$M7T5_TOKEN_VALUE" "$M7T5_DIR"/*.out "$M7T5_DIR"/*.err \
   "$M7T5_DIR"/svc.* "$M7T5_WORK"/*.txt "$M7T5_WORK"/parser.go \
   "$M7T5_WORK"/sub/util.go "$M7T5_WORK"/keyrenamed.txt 2>/dev/null; then
  echo "test: M7-T5 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T5 context died after host detach" >&2
  exit 1
}
cat >"$M7T5_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$M7T5_SOCK" --token-file "$M7T5_TOKEN" --role command \
  --session ses_m7t5_quit <"$M7T5_DIR/quit.jsonl" \
  >"$M7T5_DIR/quit.out" 2>"$M7T5_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T5 service quit exit want 0 got $rc" >&2
  cat "$M7T5_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T5_SOCK" ] && [ ! -e "$M7T5_TOKEN" ] || {
  echo "test: M7-T5 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T5 host Dir Electron keymap + C-x C-j Parent alias/PPM/token under Weston"

