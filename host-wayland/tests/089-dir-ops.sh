#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Host Dir service operations under headless Weston: hidden/backup visibility
# chords/commands/script, chmod prompt/prefill/validation/Symbolic+octal,
# link prompt/empty/existing/workspace symlink, touch selected/marked/script,
# create-file command retained, service response fields, listings/status
# additive fields, PPM and token/prompt-mode non-leak.
HDO_DIR="$TMP/host-dir-ops"
HDO_RUNTIME="$HDO_DIR/runtime"
HDO_WORK="$HDO_DIR/work"
HDO_SOCK="$HDO_RUNTIME/context.sock"
HDO_TOKEN="$HDO_RUNTIME/token"
HDO_STEPS="$HDO_DIR/steps"
HDO_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$HDO_RUNTIME" "$HDO_WORK/sub" "$HDO_STEPS"
chmod 700 "$HDO_RUNTIME"
printf 'visible\n' >"$HDO_WORK/visible.txt"
printf 'old\n' >"$HDO_WORK/old.txt"
printf 'hidden\n' >"$HDO_WORK/.hidden.txt"
printf 'backup\n' >"$HDO_WORK/backup~"
printf 'inner\n' >"$HDO_WORK/sub/inner.txt"
chmod 0644 "$HDO_WORK/visible.txt"
chmod 0600 "$HDO_WORK/old.txt"
chmod 0600 "$HDO_WORK/.hidden.txt" "$HDO_WORK/backup~"
ln -s missing-outside "$HDO_WORK/badlink"
touch -t 202001010000 "$HDO_WORK/visible.txt" "$HDO_WORK/old.txt" "$HDO_WORK/sub"
"$GO_WRAPPER" --service socket --runtime-dir "$HDO_RUNTIME" \
  --work "$HDO_WORK" --context-id ctx-host-dir-ops --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$HDO_FIXTURE" \
  >"$HDO_DIR/svc.out" 2>"$HDO_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$HDO_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: Dir ops socket service exited early" >&2
    cat "$HDO_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$HDO_SOCK" ] || {
  echo "test: Dir ops context socket did not appear" >&2
  cat "$HDO_DIR/svc.err" >&2 || true
  exit 1
}
HDO_TOKEN_VALUE=$(cat "$HDO_TOKEN")
for help_tok in show-hidden show-backups chmod link touch 'create file'; do
  if ! "$BIN" --help 2>&1 | grep -q "$help_tok"; then
    echo "test: Dir ops --help missing $help_tok" >&2
    "$BIN" --help >&2 || true
    exit 1
  fi
done
cat >"$HDO_DIR/script.txt" <<EOF
command list
open-dir .
key s
key n
key s
key h
key s
key h
command run show hidden
key s
key b
command run show backups
key s
key b
dir show-hidden false
dir show-hidden
dir select 5
key T
dir select 3
key m
dir select 4
key m
key T
key U
dir select 2
key M
text 0600
key Enter
dir reveal $HDO_WORK/visible.txt
key M
key Backspace
key Escape
key M
keys C-a C-k
text u+q
key Enter
keys C-a C-k
text 0600
key Enter
key M
keys C-a C-k
text u+rw,g+r,o+r
key Enter
dir chmod 0600 missing.txt
dir chmod 0640 old.txt
command run chmod
key Escape
command run link
key Escape
key l
key Enter
key l
text linked.txt
key Enter
key Enter
focus $HDO_WORK
dir reveal $HDO_WORK/visible.txt
key l
text linked.txt
key Enter
dir select 2
key m
key l
key U
dir reveal $HDO_WORK/visible.txt
command run touch
command run create file
text created.txt
key Enter
dir touch sub
dir touch created.txt
dir link visible.txt scriptlink.txt
key s
key b
key s
key h
key s
key s
key s
key t
key s
key n
key s
key h
key s
key b
dir reveal $HDO_WORK/visible.txt
key M
keys C-a C-k
text u+r,u
key Enter
key Escape
dir reveal $HDO_WORK/visible.txt
key l
key Up
key Escape
key r
key Up
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 40 "$BIN" --socket "$HDO_SOCK" --token-file "$HDO_TOKEN" --role edit \
  --work "$HDO_WORK" --exit-after-ready --script "$HDO_DIR/script.txt" \
  --ppm-step-dir "$HDO_STEPS" --ppm "$HDO_DIR/dir-ops.ppm" \
  --width 800 --height 400 >"$HDO_DIR/run.out" 2>"$HDO_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: Dir ops host exited $rc" >&2
  cat "$HDO_DIR/run.out" "$HDO_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$HDO_DIR/run.err" || {
  echo "test: Dir ops host missing ready stage" >&2
  cat "$HDO_DIR/run.err" >&2 || true
  exit 1
}
HDO_DIR="$HDO_DIR" HDO_WORK="$HDO_WORK" \
HDO_TOKEN_VALUE="$HDO_TOKEN_VALUE" node - "$HDO_DIR/run.out" <<'NODE'
const fs = require('fs')
const path = require('path')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.HDO_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const steps = {}
const blank = () => ({
  reqs: [], prompts: [], placeholders: [], errors: [], statuses: [],
  listings: [], responses: [], dirresp: [], dirops: [], results: [],
  commands: [], list: [], pending: []
})
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_placeholder ')) pending.placeholders.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_dir_response ')) pending.dirresp.push(line)
  else if (line.startsWith('info host_dir_op ')) pending.dirops.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info core pending=')) pending.pending.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: Dir ops ' + msg); process.exit(1) }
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
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]*)'))
  return m ? m[1] : ''
}
function qfield(line, key) {
  const m = line.match(new RegExp(' ' + key + '="([^"]*)"'))
  return m ? m[1] : ''
}
function listing(n) {
  for (let i = n; i >= 1; i--) {
    const ls = step(i).listings
    if (ls.length) return ls[ls.length - 1]
  }
  fail('no service_listing line at or before step ' + n)
}
function eq(got, want, msg) {
  if (got !== want)
    fail(msg + ': got ' + JSON.stringify(got) + ' want ' + JSON.stringify(want))
}
function req(n, re, desc) {
  one(step(n).reqs, re, desc || ('step ' + n + ' request'))
}
const lastStep = 99
for (let n = 1; n <= lastStep; n++) {
  const st = step(n)
  const m = st.line.match(/response_ok=(\d+) response_code=([^ ]*)/)
  if (n == 28) {
    if (!/response_ok=0 response_code=not_found /.test(st.line))
      fail('step 28 chmod badlink expected not_found: ' + st.line)
  }
  else if (n == 44) {
    if (!/response_ok=0 response_code=not_found /.test(st.line))
      fail('step 44 chmod missing expected not_found: ' + st.line)
  }
  else if (n == 60) {
    if (!/response_ok=0 response_code=already_exists /.test(st.line))
      fail('step 60 link existing expected already_exists: ' + st.line)
  }
  else if (n == 91 || n == 92) {
    if (!/response_ok=0 response_code=invalid_request /.test(st.line))
      fail('step ' + n + ' chmod service invalid mode expected invalid_request: ' + st.line)
  }
  else if (!/response_ok=1 /.test(st.line))
    fail('step ' + n + ' unexpected response_ok: ' + st.line)
  if (!m) fail('step ' + n + ' missing response fields')
}

// Command registry names/keys/surfaces.
const listLines = step(1).list
for (const [ name, key ] of [
  [ 'show hidden', 's h' ], [ 'show backups', 's b' ],
  [ 'chmod', 'M' ], [ 'link', 'l' ], [ 'touch', 'T' ],
  [ 'create file', '' ]
]) {
  const l = listLines.find(x => x.includes(' host_command_list ') && x.includes(' name="' + name + '"'))
  if (!l) fail('command list missing ' + name)
  if (l.indexOf(' key="' + key + '" ') < 0)
    fail('command list key mismatch for ' + name + ': ' + l)
  if (!/ modes=dir$/.test(l))
    fail('command list mode mismatch for ' + name + ': ' + l)
}

// Hidden/backups default absent, key chords/commands/script hooks toggle.
let l = listing(2)
eq(field(l, 'show_hidden'), '0', 'default show_hidden')
eq(field(l, 'show_backups'), '0', 'default show_backups')
eq(field(l, 'hidden'), '0', 'default hidden entry count')
eq(field(l, 'backup'), '0', 'default backup entry count')
eq(field(l, 'entries'), '4', 'default visible entries')
one(step(3).pending, /^info core pending=s$/, 'pending s prefix')
req(4, /op=dir .*"action":"sort","value":"name"/, 's n sort name')
eq(field(listing(4), 'sort'), 'name-asc', 's n sort listing')
one(step(5).pending, /^info core pending=s$/, 'pending s before h')
req(6, /op=dir .*"action":"show-hidden"/, 's h show-hidden request')
l = listing(6)
eq(field(l, 'show_hidden'), '1', 'show hidden listing flag')
eq(field(l, 'hidden'), '1', 'show hidden entry count')
eq(field(l, 'entries'), '5', 'show hidden entries')
one(step(6).dirresp, /service_dir_response .* action=show-hidden .*show_hidden=1 show_backups=0/, 'show hidden response fields')
one(step(6).dirops, /host_dir_op action=show-hidden source=key .*show_hidden=1 show_backups=0 .*response_ok=1/, 'show hidden host_dir_op')
one(step(7).pending, /^info core pending=s$/, 'pending s before second h')
req(8, /op=dir .*"action":"show-hidden"/, 's h hide request')
eq(field(listing(8), 'show_hidden'), '0', 's h toggles hidden off')
eq(field(listing(8), 'entries'), '4', 'hidden off entries')
one(step(9).commands, /host_command kind=execute command="show hidden" source=direct context=service ok=1/, 'show hidden command')
req(9, /op=dir .*"action":"show-hidden"/, 'command show hidden request')
one(step(9).dirops, /host_dir_op action=show-hidden source=command .*show_hidden=1/, 'show hidden command log')
eq(field(listing(9), 'entries'), '5', 'command show hidden entries')
one(step(10).pending, /^info core pending=s$/, 'pending s before b')
req(11, /op=dir .*"action":"show-backups"/, 's b show-backups request')
l = listing(11)
eq(field(l, 'show_backups'), '1', 'show backups listing flag')
eq(field(l, 'backup'), '1', 'show backups entry count')
eq(field(l, 'entries'), '6', 'show backups entries')
one(step(11).dirresp, /service_dir_response .* action=show-backups .*show_hidden=1 show_backups=1/, 'show backups response fields')
one(step(11).dirops, /host_dir_op action=show-backups source=key .*show_backups=1 .*response_ok=1/, 'show backups host_dir_op')
req(12, /op=dir .*"action":"show-backups"/, 'command show backups request')
one(step(12).commands, /host_command kind=execute command="show backups" source=direct context=service ok=1/, 'show backups command')
eq(field(listing(12), 'show_backups'), '0', 'command show backups toggles off')
eq(field(listing(12), 'entries'), '5', 'backups off entries')
req(14, /op=dir .*"action":"show-backups"/, 's b re-show backups')
eq(field(listing(14), 'entries'), '6', 'backups back on entries')
req(15, /op=dir .*"action":"show-hidden","show_hidden":false/, 'script show-hidden false request')
eq(field(listing(15), 'show_hidden'), '0', 'script show-hidden false flag')
eq(field(listing(15), 'show_backups'), '1', 'script show-hidden preserves backups')
eq(field(listing(15), 'entries'), '5', 'script show-hidden false entries')
req(16, /op=dir .*"action":"show-hidden"/, 'script show-hidden toggle request')
one(step(16).dirops, /host_dir_op action=show-hidden source=script/, 'script show-hidden log')
eq(field(listing(16), 'entries'), '6', 'script show-hidden toggle entries')

// Touch selected (visible.txt) then marked (old.txt + sub).
req(17, /op=dir .*"action":"select","index":5/, 'select visible')
req(18, new RegExp('op=dir .*"action":"touch","path":"' + wesc + '/visible.txt","view":"view-\\d+"'), 'T selected touch request')
one(step(18).dirresp, new RegExp('service_dir_response .* action=touch .*target="' + wesc + '/visible.txt"'), 'selected touch response target')
one(step(18).dirops, new RegExp('host_dir_op action=touch source=key target="' + wesc + '/visible.txt" .*response_ok=1'), 'selected touch log')
req(19, /op=dir .*"action":"select","index":3/, 'select old')
req(20, /op=dir .*"action":"mark"/, 'mark old')
req(21, /op=dir .*"action":"select","index":4/, 'select sub')
req(22, /op=dir .*"action":"mark"/, 'mark sub')
const touchReqs = step(23).reqs.filter(x => /op=dir .*"action":"touch"/.test(x))
eq(touchReqs.length, 2, 'key T marked touch count')
if (!touchReqs.some(x => /"path":"old.txt"/.test(x))) fail('marked touch missing old.txt')
if (!touchReqs.some(x => /"path":"sub"/.test(x))) fail('marked touch missing sub')
const touchOps = step(23).dirops.filter(x => /host_dir_op action=touch/.test(x))
eq(touchOps.length, 2, 'marked touch host_dir_op count')
one(step(23).dirops, new RegExp('host_dir_op action=touch source=key target="' + wesc + '/old.txt" .*response_ok=1'), 'marked touch old log')
one(step(23).dirops, new RegExp('host_dir_op action=touch source=key target="' + wesc + '/sub" .*response_ok=1'), 'marked touch sub log')
req(24, /op=dir .*"action":"clear-marks"/, 'U clear marks before chmod')

// Chmod prompt on a dangling escape symlink: empty prefill, service error.
req(25, /op=dir .*"action":"select","index":2/, 'select badlink')
one(step(26).prompts, new RegExp('host_prompt active=1 kind=dir-chmod target=' + wesc + '/badlink .*text="" event=open$'), 'chmod prompt open badlink')
none(step(26).reqs, /op=dir /, 'chmod prompt open no request')
one(step(26).dirops, new RegExp('host_dir_op action=chmod source=key target="' + wesc + '/badlink" mode= .*reason=prompt_open'), 'chmod prompt open log empty prefill')
// text step is redacted in script_step and host_prompt for dir-chmod.
if (/command=text /.test(step(27).line) && /0600/.test(step(27).line))
  fail('chmod prompt text leaked in script_step: ' + step(27).line)
one(step(27).prompts, /host_prompt active=1 kind=dir-chmod .*text="<redacted>" event=edit$/, 'chmod prompt text redacted')
req(28, new RegExp('op=dir .*"action":"chmod","path":"' + wesc + '/badlink","mode":"0600","view":"view-\\d+"'), 'chmod badlink request')
one(step(28).results, new RegExp('host_prompt_result kind=dir-chmod action=submit target="' + wesc + '/badlink" mode=0600 ok=1 response_ok=0 code=not_found count=1'), 'chmod badlink error result')
one(step(28).dirops, new RegExp('host_dir_op action=chmod source=prompt target="' + wesc + '/badlink" mode=0600 .*response_ok=0 code=not_found'), 'chmod badlink error host_dir_op')

// Chmod prompt selected visible.txt: prefill 0644, edit/cancel, local
// validation keeps prompt open, octal success, prefill refresh, symbolic success.
req(29, /op=dir .*"action":"reveal","path":"[^"]*\/visible\.txt"/, 'reveal visible')
one(step(30).prompts, /host_prompt active=1 kind=dir-chmod target=[^ ]*\/visible\.txt .*text="<redacted>" event=open$/, 'chmod prompt open visible')
one(step(30).dirops, /host_dir_op action=chmod source=key target="[^"]*\/visible\.txt" mode=0644 .*reason=prompt_open/, 'chmod prefill 0644 log')
none(step(30).reqs, /op=dir /, 'chmod prompt open visible no request')
one(step(31).prompts, /host_prompt active=1 kind=dir-chmod .*text="<redacted>" event=edit$/, 'chmod backspace edit redacted')
none(step(31).reqs, /op=dir /, 'chmod edit no request')
one(step(32).prompts, /host_prompt active=1 kind=dir-chmod .*text="<redacted>" event=cancel$/, 'chmod prompt Escape cancel')
none(step(32).reqs, /op=dir /, 'chmod cancel no request')
one(step(33).dirops, /host_dir_op action=chmod source=key target="[^"]*\/visible\.txt" mode=0644 .*reason=prompt_open/, 'chmod second prefill')
one(step(35).prompts, /host_prompt active=1 kind=dir-chmod .*text="<redacted>" event=edit$/, 'chmod invalid text edit redacted')
one(step(36).errors, /host_prompt_error kind=dir-chmod target=[^ ]*\/visible\.txt reason=invalid_mode/, 'chmod local invalid_mode error')
one(step(36).dirops, /host_dir_op action=chmod source=prompt target="[^"]*\/visible\.txt" mode= .*ok=0 response_ok=0 .*reason=invalid_mode/, 'chmod local invalid log')
none(step(36).reqs, /op=dir /, 'chmod local invalid no request')
one(step(37).prompts, /host_prompt active=1 kind=dir-chmod .*text="" event=edit$/, 'chmod prompt remains active after invalid')
req(39, /op=dir .*"action":"chmod","path":"[^"]*\/visible\.txt","mode":"0600","view":"view-\d+"/, 'chmod octal request')
one(step(39).dirresp, /service_dir_response .* action=chmod .*target="[^"]*\/visible\.txt" mode=0600/, 'chmod octal response fields')
one(step(39).dirops, /host_dir_op action=chmod source=prompt target="[^"]*\/visible\.txt" mode=0600 .*response_ok=1/, 'chmod octal host_dir_op')
one(step(39).results, /host_prompt_result kind=dir-chmod action=submit target="[^"]*\/visible\.txt" mode=0600 ok=1 response_ok=1 code= count=1/, 'chmod octal result')
one(step(39).prompts, /host_prompt active=1 kind=dir-chmod target=[^ ]*\/visible\.txt .*text="<redacted>" event=submit$/, 'chmod submit log redacted')
one(step(40).dirops, /host_dir_op action=chmod source=key target="[^"]*\/visible\.txt" mode=0600 .*reason=prompt_open/, 'chmod prefill updates to 0600')
req(43, /op=dir .*"action":"chmod","path":"[^"]*\/visible\.txt","mode":"u\+rw,g\+r,o\+r"/, 'chmod symbolic request')
one(step(43).dirresp, /service_dir_response .* action=chmod .*target="[^"]*\/visible\.txt" mode=0644/, 'chmod symbolic response mode')
one(step(43).results, /host_prompt_result kind=dir-chmod action=submit target="[^"]*\/visible\.txt" mode=0644 ok=1 response_ok=1 code= count=1/, 'chmod symbolic result')

// Script chmod error and success hooks.
req(44, /op=dir .*"action":"chmod","mode":"0600","path":"missing.txt"/, 'script chmod missing request')
one(step(44).dirops, /host_dir_op action=chmod source=script target="missing.txt" mode=0600 .*response_ok=0 code=not_found/, 'script chmod missing error log')
req(45, /op=dir .*"action":"chmod","mode":"0640","path":"old.txt"/, 'script chmod old request')
one(step(45).dirresp, /service_dir_response .* action=chmod .*target="[^"]*\/old\.txt" mode=0640/, 'script chmod old response')
one(step(45).dirops, /host_dir_op action=chmod source=script target="[^"]*\/old\.txt" mode=0640 .*response_ok=1/, 'script chmod old log')

// Commands open prompts; cancel leaves no request.
one(step(46).commands, /host_command kind=execute command="chmod" source=direct context=service ok=1/, 'chmod command')
one(step(46).prompts, /host_prompt active=1 kind=dir-chmod target=[^ ]*\/old\.txt .*event=open$/, 'chmod command prompt')
one(step(46).dirops, /host_dir_op action=chmod source=command target="[^"]*\/old\.txt" mode=0640 .*reason=prompt_open/, 'chmod command prefill')
one(step(47).prompts, /host_prompt active=1 kind=dir-chmod .*event=cancel$/, 'chmod command Escape')
none(step(47).reqs, /op=dir /, 'chmod command cancel no request')
one(step(48).commands, /host_command kind=execute command="link" source=direct context=service ok=1/, 'link command')
one(step(48).prompts, /host_prompt active=1 kind=dir-link target=[^ ]*\/old\.txt .*event=open$/, 'link command prompt')
one(step(49).prompts, /host_prompt active=1 kind=dir-link .*event=cancel$/, 'link command Escape')
none(step(49).reqs, /op=dir /, 'link command cancel no request')

// Link prompt: empty rejected safely, success creates workspace symlink and
// selects it, Enter opens it; existing destination is a safe service error.
one(step(50).prompts, /host_prompt active=1 kind=dir-link target=[^ ]*\/old\.txt .*text="" event=open$/, 'l link prompt')
one(step(50).statuses, /Host prompt \[dir-link\]: Link from: .*old\.txt/, 'link prompt status Link from')
one(step(51).errors, /host_prompt_error kind=dir-link target=[^ ]*\/old\.txt reason=empty_destination/, 'link empty destination error')
one(step(51).prompts, /host_prompt active=1 kind=dir-link .*event=cancel$/, 'link empty cancels')
none(step(51).reqs, /op=dir /, 'link empty no request')
one(step(52).prompts, /host_prompt active=1 kind=dir-link target=[^ ]*\/old\.txt .*event=open$/, 'l link prompt again')
one(step(53).prompts, /host_prompt active=1 kind=dir-link .*text="linked.txt" event=edit$/, 'link destination edit')
req(54, /op=dir .*"action":"link","target":"[^"]*\/old\.txt","to":"linked.txt","view":"view-\d+"/, 'link request')
one(step(54).dirresp, /service_dir_response .* action=link .*target="[^"]*\/linked\.txt" .*link_target="[^"]*\/old\.txt"/, 'link response fields')
one(step(54).dirops, /host_dir_op action=link source=prompt target="[^"]*\/linked\.txt" .*link_target="[^"]*\/old\.txt" .*response_ok=1/, 'link host_dir_op')
one(step(54).results, /host_prompt_result kind=dir-link action=submit target="[^"]*\/linked\.txt" link_target="[^"]*\/old\.txt" destination="linked.txt" ok=1 response_ok=1 code=/, 'link result')
eq(field(listing(54), 'selection'), work + '/linked.txt', 'link selects destination')
eq(field(listing(54), 'entries'), '7', 'link listing entries')
req(55, /op=dir .*"action":"open".*"view":"view-\d+"/, 'Enter open linked entry')
one([ step(55).line ], /active_kind=editable/, 'Enter opens linked file editable')
req(56, /op=focus .*"view":"view-\d+"/, 'focus Dir after open')
req(57, /op=dir .*"action":"reveal","path":"[^"]*\/visible\.txt"/, 'reveal visible for existing link')
one(step(58).prompts, /host_prompt active=1 kind=dir-link target=[^ ]*\/visible\.txt .*event=open$/, 'link prompt visible')
one(step(59).prompts, /host_prompt active=1 kind=dir-link .*text="linked.txt" event=edit$/, 'link existing destination edit')
req(60, /op=dir .*"action":"link","target":"[^"]*\/visible\.txt","to":"linked.txt"/, 'link existing request')
one(step(60).results, /host_prompt_result kind=dir-link action=submit target="linked.txt" link_target="[^"]*\/visible\.txt" destination="linked.txt" ok=1 response_ok=0 code=already_exists/, 'link existing error result')
one(step(60).dirops, /host_dir_op action=link source=prompt target="linked.txt" .*link_target="[^"]*\/visible\.txt" .*response_ok=0 code=already_exists/, 'link existing error host_dir_op')

// Link with marks rejects cleanly; clear marks then touch via command.
req(61, /op=dir .*"action":"select","index":2/, 'select badlink for mark')
req(62, /op=dir .*"action":"mark"/, 'mark badlink')
one(step(63).dirops, /host_dir_op action=link source=key .*ok=0 response_ok=0 .*reason=clear_marks_first/, 'link marks rejection')
none(step(63).prompts, /kind=dir-link .*event=open/, 'link marks no prompt')
none(step(63).reqs, /op=dir /, 'link marks no request')
req(64, /op=dir .*"action":"clear-marks"/, 'U clear marks after link reject')
req(65, /op=dir .*"action":"reveal","path":"[^"]*\/visible\.txt"/, 'reveal visible before touch command')
one(step(66).commands, /host_command kind=execute command="touch" source=direct context=service ok=1/, 'touch command')
req(66, /op=dir .*"action":"touch","path":"[^"]*\/visible\.txt"/, 'touch command request')
one(step(66).dirops, /host_dir_op action=touch source=command target="[^"]*\/visible\.txt" .*response_ok=1/, 'touch command log')

// Create-file command retained; script touch/link hooks.
one(step(67).commands, /host_command kind=execute command="create file" source=direct context=service ok=1/, 'create file command')
one(step(67).prompts, new RegExp('host_prompt active=1 kind=dir-create target=' + wesc + ' .*event=open$'), 'create file command prompt')
req(69, /op=dir .*"action":"create","name":"created.txt"/, 'create file request')
one(step(68).prompts, /host_prompt active=1 kind=dir-create .*text="created.txt" event=edit$/, 'create file text edit')
req(70, /op=dir .*"action":"touch","path":"sub"/, 'script touch sub request')
one(step(70).dirops, /host_dir_op action=touch source=script target="[^"]*\/sub" .*response_ok=1/, 'script touch sub log')
req(71, /op=dir .*"action":"touch","path":"created.txt"/, 'script touch created.txt request')
one(step(71).dirops, /host_dir_op action=touch source=script target="[^"]*\/created\.txt" .*response_ok=1/, 'script touch created log')
req(72, /op=dir .*"action":"link","target":"visible.txt","to":"scriptlink.txt"/, 'script link request')
one(step(72).dirresp, /service_dir_response .* action=link .*target="[^"]*\/scriptlink\.txt" .*link_target="[^"]*\/visible\.txt"/, 'script link response')
one(step(72).dirops, /host_dir_op action=link source=script target="[^"]*\/scriptlink\.txt" .*link_target="[^"]*\/visible\.txt" .*response_ok=1/, 'script link log')
eq(field(listing(72), 'entries'), '9', 'script link entries')
eq(field(listing(72), 'selection'), work + '/scriptlink.txt', 'script link selection')
one(step(72).statuses, new RegExp('status: Dir ' + wesc + '(?:[" ]|$)'), 'dir status clean')

// s prefix remains intact for s b/s h/s s/s t/s n after new chords.
one(step(73).pending, /^info core pending=s$/, 'pending s before final s b')
req(74, /op=dir .*"action":"show-backups"/, 's b off after ops')
eq(field(listing(74), 'show_backups'), '0', 'show backups off')
eq(field(listing(74), 'entries'), '8', 'backups off entries after ops')
req(76, /op=dir .*"action":"show-hidden"/, 's h off after ops')
eq(field(listing(76), 'show_hidden'), '0', 'show hidden off')
eq(field(listing(76), 'entries'), '7', 'hidden off entries after ops')
req(78, /op=dir .*"action":"sort","value":"size"/, 's s sort size')
eq(field(listing(78), 'sort'), 'size-asc', 's s sort size listing')
req(80, /op=dir .*"action":"sort","value":"time"/, 's t sort time')
eq(field(listing(80), 'sort'), 'time-desc', 's t sort time listing')
req(82, /op=dir .*"action":"sort","value":"name"/, 's n sort name')
req(84, /op=dir .*"action":"show-hidden"/, 's h on final')
eq(field(listing(84), 'show_hidden'), '1', 'final show hidden on')
eq(field(listing(84), 'entries'), '8', 'final hidden entries')
req(86, /op=dir .*"action":"show-backups"/, 's b on final')
l = listing(86)
eq(field(l, 'show_hidden'), '1', 'final show_hidden')
eq(field(l, 'show_backups'), '1', 'final show_backups')
eq(field(l, 'hidden'), '1', 'final hidden count')
eq(field(l, 'backup'), '1', 'final backup count')
eq(field(l, 'entries'), '9', 'final entries')
one(step(86).statuses, new RegExp('status: Dir ' + wesc + '(?:[" ]|$)'), 'final dir status clean')

// Service invalid_request reopens the chmod prompt with original text
// (redacted in logs); Escape then cancels with no further request.
req(87, /op=dir .*"action":"reveal","path":"[^"]*\/visible\.txt"/, 'reveal visible final chmod')
one(step(88).prompts, /host_prompt active=1 kind=dir-chmod target=[^ ]*\/visible\.txt .*text="<redacted>" event=open$/, 'chmod final prompt open')
one(step(91).prompts, /host_prompt active=1 kind=dir-chmod target=[^ ]*\/visible\.txt .*text="<redacted>" event=open$/, 'chmod invalid_request reopen prompt')
one(step(91).errors, /host_prompt_error kind=dir-chmod target=[^ ]*\/visible\.txt reason=invalid_mode/, 'chmod invalid_request error log')
one(step(91).results, /host_prompt_result kind=dir-chmod action=submit target="[^"]*\/visible\.txt" mode=u\+r,u ok=1 response_ok=0 code=invalid_request count=1/, 'chmod invalid_request result')
one(step(91).dirops, /host_dir_op action=chmod source=prompt target="[^"]*\/visible\.txt" mode=u\+r,u .*response_ok=0 code=invalid_request/, 'chmod invalid_request host_dir_op')
one(step(92).prompts, /host_prompt active=1 kind=dir-chmod target=[^ ]*\/visible\.txt .*event=cancel$/, 'chmod reopened prompt Escape')
none(step(92).reqs, /op=dir /, 'chmod reopened cancel no request')

// Dir history: link submits record the raw destination, the next link prompt
// shows the newest entry as placeholder and Up/Down recall it; copy/rename
// share the same Bred `dir` history.
one(step(94).prompts, /host_prompt active=1 kind=dir-link target=[^ ]*\/visible\.txt .*text="" event=open$/, 'link history prompt reopen')
one(step(94).placeholders, /^info host_prompt_placeholder active=1 kind=dir-link present=1 len=10$/, 'link history placeholder newest')
one(step(95).prompts, /host_prompt active=1 kind=dir-link .*text="linked\.txt" event=history$/, 'link Up recalls history')
one(step(96).prompts, /host_prompt active=1 kind=dir-link .*event=cancel$/, 'link history recall Escape')
req(93, /op=dir .*"action":"reveal","path":"[^"]*\/visible\.txt"/, 'reveal visible for link history')
one(step(97).prompts, /host_prompt active=1 kind=dir-rename target=[^ ]*\/visible\.txt .*event=open$/, 'rename history prompt open')
one(step(98).prompts, /host_prompt active=1 kind=dir-rename .*text="linked\.txt" event=history$/, 'rename shares dir history')
one(step(99).prompts, /host_prompt active=1 kind=dir-rename .*event=cancel$/, 'rename history recall Escape')
none(step(99).reqs, /op=dir .*"action":"(link|rename)"/, 'history recall Escaped without op')

// Actual filesystem effects.
const mode = p => fs.statSync(path.join(work, p)).mode & 0o777
eq(mode('visible.txt'), 0o644, 'visible.txt final mode')
eq(fs.readFileSync(path.join(work, 'visible.txt'), 'utf8'), 'visible\n', 'visible content preserved')
eq(mode('old.txt'), 0o640, 'old.txt chmod mode')
eq(fs.readFileSync(path.join(work, 'old.txt'), 'utf8'), 'old\n', 'old content preserved')
if (!fs.lstatSync(path.join(work, 'linked.txt')).isSymbolicLink())
  fail('linked.txt is not a symlink')
eq(fs.readlinkSync(path.join(work, 'linked.txt')), 'old.txt', 'linked.txt target')
if (!fs.lstatSync(path.join(work, 'scriptlink.txt')).isSymbolicLink())
  fail('scriptlink.txt is not a symlink')
eq(fs.readlinkSync(path.join(work, 'scriptlink.txt')), 'visible.txt', 'scriptlink.txt target')
if (!fs.existsSync(path.join(work, 'created.txt'))) fail('created.txt missing')
if (fs.existsSync(path.join(work, 'missing.txt'))) fail('missing.txt unexpectedly created')
const recent = Date.now() - 3600 * 1000
for (const p of [ 'visible.txt', 'old.txt', 'sub' ]) {
  const st = fs.statSync(path.join(work, p))
  if (!(st.mtimeMs > recent)) fail(p + ' mtime not updated by touch')
}
// Raw invalid prompt mode text must not appear in logs; all dir-chmod prompt
// logs redact text, and injected text script steps are redacted.
if (lines.some(l => l.includes('u+q')))
  fail('invalid prompt mode text leaked into logs')
for (const n of [ 27, 30, 31, 33, 35, 37, 38, 40, 42, 88, 89, 90, 91 ]) {
  for (const p of step(n).prompts) {
    const tm = p.match(/text="([^"]*)"/)
    if (tm && tm[1] && tm[1] !== '<redacted>')
      fail('dir-chmod prompt text not redacted at step ' + n + ': ' + p)
  }
}
for (const n of [ 27, 35, 38, 42, 90 ]) {
  if (!/command=text <redacted>/.test(step(n).line))
    fail('dir-chmod script text step not redacted at step ' + n + ': ' + step(n).line)
}
const tok = process.env.HDO_TOKEN_VALUE
if (tok) {
  for (const f of fs.readdirSync(process.env.HDO_DIR)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (fs.readFileSync(process.env.HDO_DIR + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
console.log('  Dir service ops chords/prompt/chmod/link/touch/listings/fs assertions PASS')
NODE
check_ppm_ink "$HDO_STEPS/step-06.ppm" 800 400 100
check_ppm_ink "$HDO_STEPS/step-11.ppm" 800 400 100
check_ppm_ink "$HDO_STEPS/step-26.ppm" 800 400 100
check_ppm_ink "$HDO_STEPS/step-30.ppm" 800 400 100
check_ppm_ink "$HDO_STEPS/step-54.ppm" 800 400 100
check_ppm_ink "$HDO_DIR/dir-ops.ppm" 800 400 100
if cmp -s "$HDO_STEPS/step-16.ppm" "$HDO_STEPS/step-15.ppm"; then
  echo "test: Dir ops PPM unchanged after show-hidden toggle" >&2
  exit 1
fi
if cmp -s "$HDO_STEPS/step-30.ppm" "$HDO_STEPS/step-29.ppm"; then
  echo "test: Dir ops PPM unchanged after chmod prompt open" >&2
  exit 1
fi
if cmp -s "$HDO_STEPS/step-54.ppm" "$HDO_STEPS/step-53.ppm"; then
  echo "test: Dir ops PPM unchanged after link create" >&2
  exit 1
fi
if grep -Fq "$HDO_TOKEN_VALUE" "$HDO_DIR"/*.out "$HDO_DIR"/*.err \
   "$HDO_DIR"/svc.* "$HDO_WORK"/* "$HDO_WORK"/sub/* 2>/dev/null; then
  echo "test: Dir ops capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: Dir ops context died after host detach" >&2
  exit 1
}
cat >"$HDO_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$HDO_SOCK" --token-file "$HDO_TOKEN" --role command \
  --session ses_hdo_quit <"$HDO_DIR/quit.jsonl" \
  >"$HDO_DIR/quit.out" 2>"$HDO_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: Dir ops service quit exit want 0 got $rc" >&2
  cat "$HDO_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$HDO_SOCK" ] && [ ! -e "$HDO_TOKEN" ] || {
  echo "test: Dir ops service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host Dir service ops (hidden/backup/chmod/link/touch/commands/script/PPM/token) under Weston"

