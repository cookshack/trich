#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- native Buffers list (pane-local host special buffer) ----------------
BUF_DIR="$TMP/buffers"
BUF_RUNTIME="$BUF_DIR/runtime"
BUF_WORK="$BUF_DIR/work"
BUF_SOCK="$BUF_RUNTIME/context.sock"
BUF_TOKEN="$BUF_RUNTIME/token"
BUF_STEPS="$BUF_DIR/steps"
BUF_FILTER_SECRET="FILTER_SECRET_5bd1"
mkdir -p "$BUF_RUNTIME" "$BUF_WORK/sub" "$BUF_STEPS"
chmod 700 "$BUF_RUNTIME"
i=1
while [ "$i" -le 10 ]; do
  printf 'line one %d\nline two %d\n' "$i" "$i" >"$BUF_WORK/f$(printf '%02d' "$i").txt"
  i=$((i + 1))
done
printf 'sub file\n' >"$BUF_WORK/sub/x.txt"
printf 'unicode filter row\n' >"$BUF_WORK/café笔记.txt"
printf 'exact md\n' >"$BUF_WORK/md"
printf 'prefix md\n' >"$BUF_WORK/md-notes.md"
printf 'substring md\n' >"$BUF_WORK/readme.md"
cat >"$BUF_DIR/profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"BufProfile","options":{},"commands":[],"bindings":[{"key":"C-c b","command":"buffers"},{"key":"C-c s","command":"switch to buffer"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$BUF_DIR/profile.json"
"$GO_WRAPPER" --service socket --runtime-dir "$BUF_RUNTIME" --work "$BUF_WORK" \
  --context-id ctx-host-buffers --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$BUF_DIR/svc.out" 2>"$BUF_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$BUF_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$BUF_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$BUF_SOCK" ] || { cat "$BUF_DIR/svc.err" >&2; exit 1; }
BUF_TOKEN_VALUE=$(cat "$BUF_TOKEN")

cat >"$BUF_DIR/script.txt" <<'SCRIPT'
command list
open-file f01.txt 1 1
open-file f02.txt 1 1
open-file f03.txt 1 1
open-file f04.txt 1 1
open-file f05.txt 1 1
open-file f06.txt 1 1
open-file f07.txt 1 1
open-file f08.txt 1 1
open-file f09.txt 1 1
open-file f10.txt 1 1
open-dir .
focus ses_main
command run shell command in buffer
text printf shell-ok
key Enter
shell-wait 3000
buffers open
buffers status
command run buffers
key j
key k
text n
text p
key C-n
key C-p
key Page_Down
key Page_Up
key C-v
key A-v
key End
key Home
key g
buffers filter f03
buffers status
buffers filter SECRETFILTER
buffers status
buffers filter
key /
keys C-a C-k
text f0
key Backspace
text 2
key Enter
buffers status
key /
key Escape
buffers filter
buffers select f03.txt
buffers status
buffers activate
buffers open
key Enter
key C-x
key A-b
key C-x
key A-b
key Escape
buffers open
key C-h
key k
key C-x
key A-b
buffers open
key C-x
key C-j
buffers open
text q
buffers open
key C-x
key C-b
buffers open
click active 1 5
buffers close
buffers status
key C-x
key b
buffers status
text f03
key Enter
buffers status
key C-x
key b
key Escape
buffers status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$BUF_SOCK" --token-file "$BUF_TOKEN" --role edit --work "$BUF_WORK" \
  --exit-after-ready --script "$BUF_DIR/script.txt" \
  --ppm-step-dir "$BUF_STEPS" --ppm "$BUF_DIR/run.ppm" \
  --width 800 --height 400 >"$BUF_DIR/run.out" 2>"$BUF_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: buffers host rc=$rc" >&2
  cat "$BUF_DIR/run.out" "$BUF_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$BUF_DIR/run.out"; then
  echo "test: buffers script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$BUF_DIR/run.out" >&2 || true
  cat "$BUF_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$BUF_DIR/run.out"; then
  echo "test: buffers service error" >&2
  grep '^info service_response .*ok=0' "$BUF_DIR/run.out" >&2 || true
  exit 1
fi
grep -q '^info host_command_list .* name="buffers" key="C-x A-b" contexts=service description="List open buffers" modes=global$' \
  "$BUF_DIR/run.out" || {
  echo "test: buffers command table entry missing" >&2
  grep 'host_command_list.*buffers' "$BUF_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_command_list .* name="switch to buffer" key="C-x b" contexts=service description="Switch to another open buffer" modes=global$' \
  "$BUF_DIR/run.out" || {
  echo "test: switch to buffer command table entry missing" >&2
  grep 'host_command_list.*switch to buffer' "$BUF_DIR/run.out" >&2 || true
  exit 1
}
if grep -qE '^info host_command_list .* name="(add tab|close tab|next tab|previous tab|switch to tab [1-9])" ' "$BUF_DIR/run.out"; then
  echo "test: removed area tab command still listed" >&2
  grep 'host_command_list.* tab' "$BUF_DIR/run.out" >&2 || true
  exit 1
fi
grep -q '^info host_command kind=execute command="buffers" source=direct .*ok=1 ' "$BUF_DIR/run.out" || {
  echo "test: buffers command dispatch missing" >&2
  grep 'host_command .*command="buffers"' "$BUF_DIR/run.out" >&2 || true
  exit 1
}
if grep -Fq "$BUF_FILTER_SECRET" "$BUF_DIR/run.out" "$BUF_DIR/run.err"; then
  echo "test: buffers filter text leaked into logs" >&2
  exit 1
fi
if grep -Fq "$BUF_TOKEN_VALUE" "$BUF_DIR/run.out" "$BUF_DIR/run.err" \
    "$BUF_DIR/run.ppm"; then
  echo "test: buffers leaked capability token" >&2
  exit 1
fi
node - "$BUF_DIR/run.out" <<'NODE'
const Fs = require('fs')
const file = process.argv[2]
const lines = Fs.readFileSync(file, 'utf8').split('\n')
function fail(m) { console.error('test: buffers ' + m); process.exit(1) }
const opens = lines.filter(l => l.startsWith('info buffers_open '))
const closes = lines.filter(l => l.startsWith('info buffers_close '))
const selects = lines.filter(l => l.startsWith('info buffers_select '))
const items = lines.filter(l => l.startsWith('info buffers_item '))
const activates = lines.filter(l => l.startsWith('info buffers_activate '))
const buries = lines.filter(l => l.startsWith('info host_bury '))
const reqs = lines.filter(l => l.startsWith('info window_request '))
const descs = lines.filter(l => l.startsWith('info describe_key '))
const statuses = lines.filter(l => l.startsWith('info buffers_status '))
if (opens.length < 6) fail('expected multiple buffers_open logs, got ' + opens.length)
if (!opens.some(l => / active=1 .* refreshed=0 source=script$/.test(l))) fail('script open log missing')
if (!opens.some(l => / active=1 .* refreshed=1 source=key$/.test(l))) fail('C-x A-b refresh log missing')
if (!opens.some(l => / source=key$/.test(l))) fail('C-x A-b open log missing')
if (!closes.some(l => / action=bury .* source=key$/.test(l))) fail('q/C-x C-b close-on-bury log missing')
if (!closes.some(l => / action=activate .*/.test(l))) fail('activate close log missing')
if (!closes.some(l => / action=close .* source=service$/.test(l))) fail('C-x C-j service auto-close missing')
if (!closes.some(l => / action=close .* source=key$/.test(l))) fail('Escape close log missing')
if (!statuses.some(l => / active=0 pane= total=0 count=0/.test(l))) fail('closed buffers_status missing')
if (!items.some(l => / kind=editable mode=File marker=none icon=F /.test(l))) fail('editable row missing')
if (!items.some(l => / kind=dir mode=Dir marker=none icon=D /.test(l))) fail('dir row missing')
if (!items.some(l => / kind=output mode=Shell marker=shell icon=S /.test(l))) fail('shell marker row missing')
if (!items.some(l => / kind=code mode=Code marker=code icon=C /.test(l))) fail('code marker row missing')
if (!selects.some(l => / action=next source=key$/.test(l))) fail('j/n/C-n movement missing')
if (!selects.some(l => / action=prev source=key$/.test(l))) fail('k/p/C-p movement missing')
if (!selects.some(l => / action=page-down source=key$/.test(l))) fail('page down movement missing')
if (!selects.some(l => / action=page-up source=key$/.test(l))) fail('page up movement missing')
if (!selects.some(l => / action=home source=key$/.test(l))) fail('Home movement missing')
if (!selects.some(l => / action=end source=key$/.test(l))) fail('End movement missing')
if (!lines.some(l => /^info buffers_filter event=script active=1 filter_len=\d+ total=\d+ count=1 /.test(l))) fail('filter script count missing')
if (!lines.some(l => /^info buffers_filter event=open /.test(l))) fail('filter edit open missing')
if (!lines.some(l => /^info buffers_filter event=edit /.test(l))) fail('filter edit update missing')
if (!lines.some(l => /^info buffers_filter event=commit /.test(l))) fail('filter commit missing')
if (!lines.some(l => /^info buffers_filter event=cancel /.test(l))) fail('filter cancel missing')
if (!lines.some(l => /^info buffers_filter event=clear /.test(l))) fail('filter clear missing')
if (!lines.some(l => /^info buffers_refresh ok=1 .* source=key$/.test(l))) fail('g refresh log missing')
if (!lines.some(l => /^info buffers_scroll action=scroll .* source=axis$/.test(l)) &&
    !lines.some(l => /^info buffers_select .* action=page-down /.test(l))) fail('scroll log missing')
if (!activates.some(l => / ok=1 action=activate .* view="view-/.test(l) &&
    /pane=pane-[0-9]+ op=focus response_ok=1 /.test(l))) fail('script activate row missing')
if (!activates.some(l => / ok=1 action=enter .* response_ok=1 /.test(l))) fail('Enter activate missing')
if (!activates.some(l => / ok=1 action=click .* source=pointer$/.test(l))) fail('pointer click activate missing')
if (!reqs.some(l => /op=focus .*fields="view":"view-\d+","pane":"pane-[0-9]+"/.test(l))) fail('buffer switch focus request missing')
if (!reqs.some(l => /op=open-dir .*fields="path":"\.","replace":true/.test(l))) fail('C-x C-j global parent request missing')
if (!descs.some(l => / key="C-x A-b" command="buffers" desc="List open buffers" context="service" mode=service found=1$/.test(l))) fail('C-h k describe-key for C-x A-b missing')
if (!buries.some(l => /action=bury source=key ok=1/.test(l))) fail('bury via q/C-x C-b missing')
const steps = lines.filter(l => l.startsWith('info script_step '))
if (!lines.some(l => /^info buffers_filter event=prompt active=1 .*source=key$/.test(l))) fail('C-x b switch prompt open missing')
if (!lines.some(l => /^info buffers_close action=close .* source=key$/.test(l))) fail('C-x b Esc cancel close missing')
{
  const firstPrompt = lines.findIndex(l => /^info buffers_filter event=prompt active=1 /.test(l))
  if (firstPrompt < 0) fail('C-x b switch prompt event missing')
  if (!lines.slice(firstPrompt).some(l => /^info buffers_activate ok=1 action=enter .*response_ok=1 /.test(l)))
    fail('C-x b Enter did not switch selected buffer')
}
if (!steps.some(l => /command=buffers filter <redacted>/.test(l))) fail('buffers script step not redacted')
if (!steps.some(l => /command=text <redacted>/.test(l))) fail('buffers text step not redacted')
// Todo 104: clean visible Buffers/status headers and no removed key legends.
const hostStatuses = lines.filter(l => l.startsWith('info host_status '))
if (!hostStatuses.some(l => /^info host_status text="Buffers"/.test(l))) fail('clean Buffers status missing')
for (const l of lines) {
  if (/Host prompt \[buffers|Up\/Down select|Enter open, Esc cancel|Enter select, Esc\/C-g cancel/.test(l))
    fail('removed buffers key legend leaked: ' + l)
}
console.log('  buffers list assertions PASS')
NODE
check_ppm_ink "$BUF_STEPS/step-18.ppm" 800 400 100
check_ppm_ink "$BUF_STEPS/step-19.ppm" 800 400 100
if cmp -s "$BUF_STEPS/step-18.ppm" "$BUF_STEPS/step-21.ppm"; then
  echo "test: buffers list movement did not change PPM" >&2
  exit 1
fi

cat >"$BUF_DIR/profile-script.txt" <<'SCRIPT'
key C-c b
buffers status
key Escape
buffers status
key C-c s
buffers status
key Escape
buffers status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$BUF_SOCK" --token-file "$BUF_TOKEN" --role edit --work "$BUF_WORK" \
  --profile-config "$BUF_DIR/profile.json" --exit-after-ready \
  --script "$BUF_DIR/profile-script.txt" --width 800 --height 400 \
  >"$BUF_DIR/profile.out" 2>"$BUF_DIR/profile.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: buffers profile host rc=$rc" >&2
  cat "$BUF_DIR/profile.out" "$BUF_DIR/profile.err" >&2 || true
  exit 1
}
grep -q '^info profile_binding key="C-c b" command="buffers" source=key$' \
  "$BUF_DIR/profile.out" || {
  echo "test: buffers profile binding log missing" >&2
  grep 'profile_binding' "$BUF_DIR/profile.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="buffers" source=key .*ok=1 ' \
  "$BUF_DIR/profile.out" || {
  echo "test: buffers profile binding dispatch missing" >&2
  grep 'host_command .*command="buffers"' "$BUF_DIR/profile.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open ok=1 active=1 pane=pane-[0-9]* ' "$BUF_DIR/profile.out" || {
  echo "test: buffers profile binding did not open list" >&2
  grep 'buffers_open' "$BUF_DIR/profile.out" >&2 || true
  exit 1
}
grep -q '^info profile_binding key="C-c s" command="switch to buffer" source=key$' \
  "$BUF_DIR/profile.out" || {
  echo "test: switch to buffer profile binding log missing" >&2
  grep 'profile_binding' "$BUF_DIR/profile.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="switch to buffer" source=key .*ok=1 ' \
  "$BUF_DIR/profile.out" || {
  echo "test: switch to buffer profile binding dispatch missing" >&2
  grep 'host_command .*switch to buffer' "$BUF_DIR/profile.out" >&2 || true
  exit 1
}
grep -q '^info buffers_open ok=1 active=1 pane=pane-[0-9]* .*prompt_mode=1 .*source=' \
  "$BUF_DIR/profile.out" || {
  echo "test: switch to buffer profile binding did not open prompt" >&2
  grep 'buffers_open' "$BUF_DIR/profile.out" >&2 || true
  exit 1
}
if grep -Fq "$BUF_TOKEN_VALUE" "$BUF_DIR/profile.out" "$BUF_DIR/profile.err"; then
  echo "test: buffers profile run leaked token" >&2
  exit 1
fi
cat >"$BUF_DIR/switch-script.txt" <<'SCRIPT'
open-file f01.txt 1 1
open-file f02.txt 1 1
open-file f03.txt 1 1
open-dir .
key C-x
key b
buffers status
key Down
key Up
key n
key p
key j
key k
key C-n
key C-p
key Page_Down
key Page_Up
key Home
key End
key g
key Escape
buffers status
key C-x
key b
text f01
buffers status
key Enter
buffers status
open-file f03.txt 1 1
key C-x
key b
text f02
key C-g
buffers status
key C-x
key b
text dir
buffers status
key Enter
buffers status
open-file f02.txt 1 1
command run switch to buffer
buffers status
command run switch to next buffer
command run switch to previous buffer
command run switch to selected buffer
buffers status
open-file f03.txt 1 1
key C-x
key b
key C-h
key k
key C-x
key b
buffers status
key Escape
buffers status
key C-x
key b
key Escape
buffers status
command run options
key C-x
key b
buffers status
key Escape
options status
open-file md 1 1
open-file md-notes.md 1 1
open-file readme.md 1 1
key C-x
key b
text md
key Enter
buffers status
open-file readme.md 1 1
key C-x
key b
text md
key Down
key Enter
buffers status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$BUF_SOCK" --token-file "$BUF_TOKEN" --role edit --work "$BUF_WORK" \
  --exit-after-ready --script "$BUF_DIR/switch-script.txt" \
  --ppm-step-dir "$BUF_DIR/switch-steps" --ppm "$BUF_DIR/switch.ppm" \
  --width 800 --height 400 >"$BUF_DIR/switch.out" 2>"$BUF_DIR/switch.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: switch buffer host rc=$rc" >&2
  cat "$BUF_DIR/switch.out" "$BUF_DIR/switch.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$BUF_DIR/switch.out"; then
  echo "test: switch buffer script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$BUF_DIR/switch.out" >&2 || true
  cat "$BUF_DIR/switch.out" >&2 || true
  exit 1
fi
if grep -Fq "$BUF_TOKEN_VALUE" "$BUF_DIR/switch.out" "$BUF_DIR/switch.err" \
    "$BUF_DIR/switch.ppm"; then
  echo "test: switch buffer leaked capability token" >&2
  exit 1
fi
BUF_WORK="$BUF_WORK" node - "$BUF_DIR/switch.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.BUF_WORK
function fail(m) { console.error('test: switch buffer ' + m); process.exit(1) }
const opens = lines.filter(l => l.startsWith('info buffers_open '))
const filters = lines.filter(l => l.startsWith('info buffers_filter '))
const selects = lines.filter(l => l.startsWith('info buffers_select '))
const activates = lines.filter(l => l.startsWith('info buffers_activate '))
const closes = lines.filter(l => l.startsWith('info buffers_close '))
const reqs = lines.filter(l => l.startsWith('info window_request '))
const cmds = lines.filter(l => l.startsWith('info host_command kind=execute '))
const descs = lines.filter(l => l.startsWith('info describe_key '))
const statuses = lines.filter(l => l.startsWith('info buffers_status '))
const steps = lines.filter(l => l.startsWith('info script_step '))
if (!opens.some(l => / active=1 .* prompt_mode=1 .*source=key$/.test(l))) fail('C-x b prompt open source=key missing')
if (!filters.some(l => /^info buffers_filter event=prompt active=1 /.test(l))) fail('prompt open filter event missing')
if (!selects.some(l => / action=next source=key$/.test(l))) fail('n/j/C-n next movement missing')
if (!selects.some(l => / action=prev source=key$/.test(l))) fail('p/k/C-p prev movement missing')
if (!selects.some(l => / action=page-down source=key$/.test(l))) fail('page-down movement missing')
if (!selects.some(l => / action=page-up source=key$/.test(l))) fail('page-up movement missing')
if (!selects.some(l => / action=home source=key$/.test(l))) fail('home movement missing')
if (!selects.some(l => / action=end source=key$/.test(l))) fail('end movement missing')
if (!lines.some(l => /^info buffers_refresh ok=1 .* source=key$/.test(l))) fail('g refresh in switch prompt missing')
if (!filters.some(l => /^info buffers_filter event=edit active=1 .*count=1 /.test(l))) fail('typing filter count=1 missing')
if (!closes.some(l => / action=close .* source=key$/.test(l))) fail('Esc/C-g cancel close missing')
if (!activates.some(l => / ok=1 action=enter .* op=focus response_ok=1 .* source=key$/.test(l))) fail('Enter switch via key missing')
if (!activates.some(l => / ok=1 action=enter .* response_ok=1 .* source=command$/.test(l))) fail('switch to selected buffer command missing')
if (!cmds.some(l => /host_command kind=execute command="switch to buffer" source=direct context=service ok=1 result=ok/.test(l))) fail('switch to buffer command dispatch missing')
if (!cmds.some(l => /host_command kind=execute command="switch to next buffer" source=direct context=service ok=1 result=ok/.test(l))) fail('switch to next buffer command missing')
if (!cmds.some(l => /host_command kind=execute command="switch to previous buffer" source=direct context=service ok=1 result=ok/.test(l))) fail('switch to previous buffer command missing')
if (!cmds.some(l => /host_command kind=execute command="switch to selected buffer" source=direct context=service ok=1 result=ok/.test(l))) fail('switch to selected buffer command missing')
if (!descs.some(l => / key="C-x b" command="switch to buffer" desc="Switch to another open buffer" context="service" .*found=1$/.test(l))) fail('C-h k describe-key C-x b missing')
if (!reqs.some(l => /op=focus .*fields="view":"view-\d+","pane":"pane-[0-9]+"/.test(l))) fail('buffer switch focus request missing')
if (reqs.some(l => /op=tab /.test(l))) fail('removed tab op requested during buffer switch')
if (!steps.some(l => /command=key Enter /.test(l) && /active_title="f01\.txt"/.test(l))) fail('C-x b filter Enter did not select f01.txt')
if (!steps.some(l => l.includes('command=key Enter ') && l.includes('active_title="Dir ' + work + '"'))) fail('C-x b mode filter did not select Dir')
if (!steps.some(l => /command=key C-g /.test(l) && /active_title="f03\.txt"/.test(l))) fail('C-x b C-g cancel changed active view')
if (!steps.some(l => /command=text <redacted>/.test(l))) fail('switch prompt text step not redacted')
if (!statuses.some(l => / active=1 .* filter_edit=1 /.test(l))) fail('switch prompt status filter_edit missing')
if (!lines.some(l => /^info options_open ok=1 .* source=command$/.test(l))) fail('options open before C-x b missing')
// MRU focus-last ordering: after open-dir . the first selected row is not the
// focused Dir view (f03 was the newest buffer before Dir).
{
  const firstPromptIdx = lines.findIndex(l => l.startsWith('info buffers_open ') && /prompt_mode=1 /.test(l) && /source=key$/.test(l))
  if (firstPromptIdx < 0) fail('first C-x b open missing')
  let firstSel = null
  for (let i = firstPromptIdx + 1; i < lines.length; i++) {
    if (lines[i].startsWith('info buffers_status ')) {
      const m = lines[i].match(/ selected_view="([^"]*)"/)
      if (m) firstSel = m[1]
      break
    }
  }
  if (!firstSel) fail('first prompt selected view missing')
  if (!/selected_view="view-\d+"/.test('selected_view="' + firstSel + '"')) fail('first prompt selected view not a view')
  if (!steps.some(l => l.includes('active_title="Dir ' + work + '"')))
    fail('Dir active before switch prompt missing')
}
for (const l of lines) {
  if (l.startsWith('info script_step ') && /filter /.test(l) && !/<redacted>/.test(l))
    fail('switch filter script step not redacted: ' + l)
  if (/Lettered|Up\/Down select|Enter open, Esc cancel|Enter select, Esc\/C-g cancel|\(.*select,.*cancel\)/.test(l))
    fail('removed switch/prompt key legend leaked: ' + l)
}
if (!lines.some(l => /^info host_status text="Switch to Buffer/.test(l)))
  fail('clean Switch to Buffer status missing')
// Filter ranking: exact name match beats prefix/substring matches, and a name
// prefix beats a name substring. Focus-last still keeps the current buffer off
// the top row.
{
  const enters = steps.filter(l => /command=key Enter /.test(l))
  if (!enters.some(l => / active_title="md" /.test(l)))
    fail('filter md Enter did not select exact buffer md')
  if (!enters.some(l => / active_title="md-notes\.md" /.test(l)))
    fail('filter md Down Enter did not select prefix buffer md-notes.md')
}
console.log('  switch to buffer assertions PASS')
NODE
if cmp -s "$BUF_DIR/switch-steps/step-08.ppm" "$BUF_DIR/switch-steps/step-09.ppm"; then
  echo "test: switch to buffer prompt PPM did not change" >&2
  exit 1
fi
check_ppm_ink "$BUF_DIR/switch-steps/step-06.ppm" 800 400 100
# C-o in Buffers splits the pane and keeps the list buffer visible in both
# panes (same-Buf split), focuses the new pane, cycles panes on further C-o,
# and q/Escape bury or close only the active pane's list view.
BUF_SPLIT_STEPS="$BUF_DIR/split-steps"
mkdir -p "$BUF_SPLIT_STEPS"
cat >"$BUF_DIR/split-script.txt" <<'SCRIPT'
open-file f03.txt 1 1
buffers open
buffers status
key C-o
buffers status
key C-o
buffers status
key q
buffers status
key C-o
buffers status
key Escape
buffers status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$BUF_SOCK" --token-file "$BUF_TOKEN" --role edit --work "$BUF_WORK" \
  --exit-after-ready --script "$BUF_DIR/split-script.txt" \
  --ppm-step-dir "$BUF_SPLIT_STEPS" --ppm "$BUF_DIR/split.ppm" \
  --width 800 --height 400 >"$BUF_DIR/split.out" 2>"$BUF_DIR/split.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: buffers split host rc=$rc" >&2
  cat "$BUF_DIR/split.out" "$BUF_DIR/split.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$BUF_DIR/split.out"; then
  echo "test: buffers split script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$BUF_DIR/split.out" >&2 || true
  exit 1
fi
if grep -q '^info buffers_close .*source=service$' "$BUF_DIR/split.out"; then
  echo "test: C-o split unexpectedly auto-closed Buffers" >&2
  grep 'buffers_close' "$BUF_DIR/split.out" >&2 || true
  exit 1
fi
if grep -Fq "$BUF_TOKEN_VALUE" "$BUF_DIR/split.out" "$BUF_DIR/split.err" \
    "$BUF_SPLIT_STEPS"/*.ppm; then
  echo "test: buffers split leaked capability token" >&2
  exit 1
fi
node - "$BUF_DIR/split.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: buffers split ' + m); process.exit(1) }
const steps = {}
const reqs = []
const opens = []
const closes = []
const statuses = []
const buries = []
let cur = { reqs: [], closes: [], statuses: [], buries: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) cur.reqs.push(l)
  else if (l.startsWith('info buffers_open ')) opens.push(l)
  else if (l.startsWith('info buffers_close ')) cur.closes.push(l)
  else if (l.startsWith('info buffers_status ')) cur.statuses.push(l)
  else if (l.startsWith('info host_bury ')) cur.buries.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line: l, ...cur }
      cur = { reqs: [], closes: [], statuses: [], buries: [] }
    }
  }
}
if (!opens.some(l => / active=1 .* source=script$/.test(l))) fail('buffers open missing')
if (!steps[1] || !/ active_pane=pane-\d+ panes=1 /.test(steps[1].line)) fail('initial single pane missing')
const initialPane = (steps[2].line.match(/ active_pane=(\S+) /) || [])[1]
const splitPane = (steps[4].line.match(/ active_pane=(\S+) /) || [])[1]
if (!steps[4] || !/ panes=2 /.test(steps[4].line) || !splitPane || splitPane === initialPane)
  fail('C-o split new active pane missing')
if (!steps[4].reqs.some(l => /op=pane .*fields="action":"split","orientation":"horizontal"/.test(l))) fail('C-o split request missing')
if (!steps[5].statuses.some(l => new RegExp(' active=1 pane=' + splitPane + ' ').test(l))) fail('buffers status in new pane missing')
if (steps[4].closes.length) fail('C-o split closed buffers')
if (!steps[6].reqs.some(l => new RegExp('op=focus .*fields="pane":"' + initialPane + '"').test(l))) fail('second C-o focus next pane missing')
if (!steps[6].line.includes('active_pane=' + initialPane)) fail('second C-o active pane wrong')
if (!steps[7].statuses.some(l => new RegExp(' active=1 pane=' + initialPane + ' ').test(l))) fail('buffers visible in focused pane missing')
if (!steps[8].buries.some(l => /action=bury source=key ok=1 result=ok /.test(l))) fail('q from split pane did not bury service view')
if (!steps[9].statuses.some(l => new RegExp(' active=1 pane=' + splitPane + ' ').test(l))) fail('q in one pane did not leave buffers visible in other pane')
if (!steps[10].reqs.some(l => new RegExp('op=focus .*fields="pane":"' + splitPane + '"').test(l))) fail('C-o focus remaining pane missing')
if (!steps[11].statuses.some(l => new RegExp(' active=1 pane=' + splitPane + ' ').test(l))) fail('buffers visible in remaining pane missing')
if (!steps[12].closes.some(l => / action=close .* source=key$/.test(l))) fail('Escape did not close last pane list view')
if (!steps[13].statuses.some(l => / active=0 pane= total=0 count=0/.test(l))) fail('closed buffers status missing')
if (closes.some(l => /source=service/.test(l))) fail('service auto-closed buffers')
console.log('  buffers split/bury assertions PASS')
NODE
if cmp -s "$BUF_DIR/split-steps/step-03.ppm" "$BUF_DIR/split-steps/step-04.ppm"; then
  echo "test: buffers C-o split did not change rendered PPM" >&2
  exit 1
fi
check_ppm_halves_ink "$BUF_DIR/split-steps/step-04.ppm" 800 400 1000
# Todo 145: Backspace edits the Switch to Buffer (C-x b) prompt filter and the
# Buffers f// filter instead of paging; UTF-8 codepoint deletion, repeated
# Backspace clears, empty Backspace is a handled no-op, and non-editing
# list-mode Backspace after committing a filter still pages up (todo 125).
BUF_FILTER_STEPS="$BUF_DIR/filter-steps"
mkdir -p "$BUF_FILTER_STEPS"
BUF_FILTER_145_SECRET="FILTER145_SECRET_9e73"
BUF_FILTER_145_LONG=""
j=0
while [ "$j" -lt 140 ]; do
  BUF_FILTER_145_LONG="${BUF_FILTER_145_LONG}x"
  j=$((j + 1))
done
cat >"$BUF_DIR/filter-script.txt" <<SCRIPT
open-file f01.txt 1 1
open-file f02.txt 1 1
open-file f03.txt 1 1
open-file café笔记.txt 1 1
key C-x
key b
buffers status
text f03
buffers status
key Backspace
buffers status
key Down
key Down
key Backspace
buffers status
key Backspace
buffers status
key Backspace
buffers status
text f03
buffers status
keys C-a C-k
buffers status
text café
buffers status
key Backspace
buffers status
key Backspace
key Backspace
key Backspace
key Backspace
buffers status
text 笔记
buffers status
key Backspace
buffers status
key Backspace
buffers status
rawkey 14 down
rawkey 14 up
buffers status
key Escape
buffers status
key C-x
key b
text f03
rawkey 14 down
rawkey 14 up
buffers status
rawkey 14 down
rawkey 14 up
buffers status
text 03
key Enter
buffers status
key C-x
key b
text $BUF_FILTER_145_SECRET
key Backspace
buffers status
keys C-a C-k
text $BUF_FILTER_145_LONG
buffers status
key Backspace
buffers status
keys C-a C-k
key Escape
buffers open
key /
buffers status
text f0
buffers status
key Backspace
buffers status
key Backspace
buffers status
key Backspace
buffers status
text 笔记
key Backspace
buffers status
key Backspace
buffers status
key Escape
buffers status
key /
text f03
key Backspace
buffers status
key Enter
buffers status
key Backspace
buffers status
key Escape
buffers status
buffers open
key /
text $BUF_FILTER_145_SECRET
key Enter
buffers status
key /
keys C-a C-k
key Enter
buffers status
key Escape
buffers open
buffers filter f03
buffers filter F03
buffers status
key Escape
buffers open
key /
key Escape
buffers status
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$BUF_SOCK" --token-file "$BUF_TOKEN" --role edit --work "$BUF_WORK" \
  --exit-after-ready --script "$BUF_DIR/filter-script.txt" \
  --ppm-step-dir "$BUF_FILTER_STEPS" --ppm "$BUF_DIR/filter.ppm" \
  --width 800 --height 400 >"$BUF_DIR/filter.out" 2>"$BUF_DIR/filter.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: buffers filter host rc=$rc" >&2
  cat "$BUF_DIR/filter.out" "$BUF_DIR/filter.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$BUF_DIR/filter.out"; then
  echo "test: buffers filter script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$BUF_DIR/filter.out" >&2 || true
  exit 1
fi
if grep -Fq "$BUF_FILTER_145_SECRET" "$BUF_DIR/filter.out" \
    "$BUF_DIR/filter.err" "$BUF_DIR/filter.ppm" "$BUF_FILTER_STEPS"/*.ppm; then
  echo "test: buffers filter text leaked into logs or PPM" >&2
  exit 1
fi
if grep -Fq "$BUF_TOKEN_VALUE" "$BUF_DIR/filter.out" "$BUF_DIR/filter.err" \
    "$BUF_DIR/filter.ppm" "$BUF_FILTER_STEPS"/*.ppm; then
  echo "test: buffers filter leaked capability token" >&2
  exit 1
fi
BUF_FILTER_STEPS="$BUF_FILTER_STEPS" node - "$BUF_DIR/filter.out" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const file = process.argv[2]
const stepsDir = process.env.BUF_FILTER_STEPS
const lines = Fs.readFileSync(file, 'utf8').split('\n')
function fail(m) { console.error('test: buffers filter ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
const filters = lines.filter(l => l.startsWith('info buffers_filter '))
const statuses = lines.filter(l => l.startsWith('info buffers_status '))
const selects = lines.filter(l => l.startsWith('info buffers_select '))
const activates = lines.filter(l => l.startsWith('info buffers_activate '))
const opens = lines.filter(l => l.startsWith('info buffers_open '))
const hostStatuses = lines.filter(l => l.startsWith('info host_status '))
const steps = lines.filter(l => l.startsWith('info script_step '))
if (!opens.some(l => / active=1 .* prompt_mode=1 .* source=key$/.test(l)))
  fail('prompt open source=key missing')
if (!opens.some(l => / active=1 .* prompt_mode=0 .* source=script$/.test(l)))
  fail('Buffers open source=script missing')
if (!statuses.some(l => / filter_edit=1 filter_len=3 /.test(l)))
  fail('prompt status filter_edit=1 filter_len=3 missing')
if (!statuses.some(l => / filter_edit=1 filter_len=2 /.test(l)))
  fail('status filter_edit=1 filter_len=2 missing')
if (!statuses.some(l => / filter_edit=1 filter_len=127 /.test(l)) ||
    !statuses.some(l => / filter_edit=1 filter_len=126 /.test(l)))
  fail('bounded filter_len 127/126 status missing')
if (!statuses.some(l => / filter_edit=0 .*filter_len=2 /.test(l)))
  fail('committed list status filter_edit=0 filter_len=2 missing')
// Exact ordered filter/edit/cancel/commit sequence: every Backspace deletes
// one UTF-8 codepoint (é is 5->3, 记/笔 is 6->3->0); empty Backspace emits no
// edit event; C-a C-k clear, Escape cancel, Enter commit, and f// open remain.
const seq = filters.map(l => {
  const ev = (l.match(/ event=(\S+)/) || [])[1]
  const len = Number((l.match(/ filter_len=(\d+)/) || [])[1])
  const src = (l.match(/ source=(\S+)/) || [])[1]
  return ev + ':' + len + ':' + src
})
const expected = [
  'prompt:0:key',
  'edit:3:key', 'edit:2:key', 'edit:1:key', 'edit:0:key',
  'edit:3:key', 'clear:0:key',
  'edit:5:key', 'edit:3:key', 'edit:2:key', 'edit:1:key', 'edit:0:key',
  'edit:6:key', 'edit:3:key', 'edit:0:key',
  'prompt:0:key', 'edit:3:key', 'edit:2:key', 'edit:1:key', 'edit:3:key',
  'prompt:0:key', 'edit:21:key', 'edit:20:key', 'clear:0:key',
  'edit:127:key', 'edit:126:key', 'clear:0:key',
  'open:0:key',
  'edit:2:key', 'edit:1:key', 'edit:0:key',
  'edit:6:key', 'edit:3:key', 'edit:0:key',
  'cancel:0:key',
  'open:0:key', 'edit:3:key', 'edit:2:key', 'commit:2:key',
  'open:0:key', 'edit:21:key', 'commit:21:key',
  'open:21:key', 'clear:0:key', 'commit:0:key',
  'script:3:script', 'script:3:script',
  'open:0:key', 'cancel:0:key'
]
if (JSON.stringify(seq) !== JSON.stringify(expected))
  fail('filter event sequence mismatch:\n  got  ' + JSON.stringify(seq) + '\n  want ' + JSON.stringify(expected))
const f03Edit = filters.find(l => / event=edit active=1 filter_len=3 .*count=1 /.test(l))
if (!f03Edit) fail('f03 edit count=1 missing')
const f0Edit = filters.find(l => / event=edit active=1 filter_len=2 .*count=9 /.test(l))
if (!f0Edit) fail('f0 edit count=9 missing')
const promptOpen = filters.find(l => / event=prompt active=1 filter_len=0 /.test(l))
const openCount = (promptOpen.match(/ count=(\d+)/) || [])[1]
if (!filters.some(l => / event=edit .* filter_len=0 .* selection=0 scroll=0 /.test(l) &&
    l.includes(' count=' + openCount + ' ')))
  fail('Backspace to empty did not restore unfiltered count=' + openCount)
const fEdit = filters.find(l => / event=edit .* filter_len=1 /.test(l))
if (!fEdit || !/ selection=0 scroll=0 /.test(fEdit))
  fail('Backspace after selection move did not reset selection/scroll: ' + JSON.stringify(fEdit))
const pageUps = selects.filter(l => / action=page-up source=key$/.test(l))
if (pageUps.length !== 1)
  fail('expected exactly one list-mode page-up Backspace, got ' + pageUps.length)
const commitIdx = lines.findIndex(l => l.startsWith('info buffers_filter ') && / event=commit /.test(l))
const pageUpIdx = lines.findIndex(l => l.startsWith('info buffers_select ') && / action=page-up source=key$/.test(l))
if (!(commitIdx >= 0 && pageUpIdx > commitIdx))
  fail('list-mode Backspace page-up not after commit')
if (!lines.some(l => /^info script_step .*command=key Enter .*active_title="f03\.txt"/.test(l)))
  fail('prompt filter Enter did not switch to f03.txt')
if (!activates.some(l => / ok=1 action=enter .* op=focus response_ok=1 .* source=key$/.test(l)))
  fail('prompt filter Enter activation missing')
if (!lines.some(l => /^key source=wayland keycode=14 .*state=pressed .*token=Backspace /.test(l)))
  fail('rawkey Backspace evdev token missing')
if (!lines.some(l => /^info host_status text="Switch to Buffer: <redacted>"/))
  fail('redacted Switch to Buffer status missing')
if (!lines.some(l => /^info host_status text="Switch to Buffer" theme=/))
  fail('empty Switch to Buffer status missing')
if (!lines.some(l => /^info host_status text="Buffers filter: <redacted>"/))
  fail('redacted Buffers filter status missing')
if (!lines.some(l => /^info host_status text="Buffers: <redacted>"/))
  fail('redacted committed Buffers filter status missing')
if (!steps.some(l => /command=text <redacted>/.test(l)))
  fail('filter text steps not redacted')
const modelines = lines.filter(l => l.startsWith('info host_modeline '))
if (!modelines.some(l => / surface=buffers .* label="Buffers" /.test(l)))
  fail('unfiltered Buffers modeline label missing')
if (!modelines.some(l => / surface=buffers .* label="Buffers: <redacted>" /.test(l)))
  fail('filtered Buffers modeline label missing')
if (!modelines.some(l => / surface=buffers .* label="Buffers:" /.test(l)))
  fail('empty inline Buffers filter modeline label missing')
if (lines.some(l => /^info host_ui_text kind=buffers-prompt text="Buffers Filter"/.test(l)))
  fail('non-prompt Buffers filter still rendered a separate prompt row')
if (modelines.some(l => / surface=buffers .* label="Buffers: f0" /.test(l)) ||
    modelines.some(l => / surface=buffers .* label="Buffers: 03" /.test(l)))
  fail('raw Buffers filter term leaked into modeline log')
const filterCommitIdx = lines.findIndex(l =>
  l.startsWith('info buffers_filter ') && / event=commit .* filter_len=2 /.test(l))
if (filterCommitIdx < 0 ||
    !lines.slice(filterCommitIdx).some(l =>
      / surface=buffers .* label="Buffers: <redacted>" /.test(l)))
  fail('committed Buffers filter term did not stay in modeline')
const secretCommitIdx = lines.findIndex(l =>
  l.startsWith('info buffers_filter ') && / event=commit .* filter_len=21 /.test(l))
if (secretCommitIdx < 0 ||
    !lines.slice(secretCommitIdx).some(l =>
      / surface=buffers .* label="Buffers: <redacted>" /.test(l)))
  fail('secret Buffers modeline redaction missing')
// PPM changes across the first filter Backspace edit.
const stepEvents = []
let bucket = []
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/ index=(\d+) command=(.*?) seq=/)
    if (m) stepEvents.push({ n: Number(m[1]), cmd: m[2], logs: bucket })
    bucket = []
  } else bucket.push(l)
}
const typeStep = stepEvents.find(s => s.cmd === 'text <redacted>')
if (!typeStep) fail('first text step missing')
const bsStep = stepEvents.find(s => s.n > typeStep.n && s.cmd === 'key Backspace')
if (!bsStep) fail('first Backspace step missing')
if (!bsStep.logs.some(l => / event=edit .* filter_len=2 /.test(l)))
  fail('first Backspace step did not edit filter to len=2')
const stepFile = n => Path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm')
if (!Fs.existsSync(stepFile(typeStep.n)) || !Fs.existsSync(stepFile(bsStep.n)))
  fail('filter step PPM files missing')
if (Fs.readFileSync(stepFile(typeStep.n)).equals(Fs.readFileSync(stepFile(bsStep.n))))
  fail('filter Backspace did not change rendered PPM')
const caseSteps = stepEvents.filter(s => s.cmd === 'buffers filter <redacted>')
if (caseSteps.length < 2) fail('buffers filter case-change steps missing')
const casePpm0 = stepFile(caseSteps[caseSteps.length - 2].n)
const casePpm1 = stepFile(caseSteps[caseSteps.length - 1].n)
if (!Fs.existsSync(casePpm0) || !Fs.existsSync(casePpm1))
  fail('buffer filter modeline PPM files missing')
if (Fs.readFileSync(casePpm0).equals(Fs.readFileSync(casePpm1)))
  fail('Buffers filter term change did not change rendered modeline PPM')
const bmode = modelines.find(l => / surface=buffers /.test(l) &&
  /row_y=\d+ row_h=\d+/.test(l))
const bgeom = bmode && bmode.match(/ row_y=(\d+) row_h=(\d+) /)
if (!bgeom) fail('Buffers modeline geometry missing')
const cim = readPPM(casePpm0)
let accentPixels = 0
for (let y = +bgeom[1]; y < +bgeom[1] + +bgeom[2]; y++) {
  for (let x = 0; x < cim.w; x++) {
    const i = (y * cim.w + x) * 3
    if (cim.d[i] === 38 && cim.d[i + 1] === 139 && cim.d[i + 2] === 210)
      accentPixels++
  }
}
if (accentPixels <= 0)
  fail('Buffers filter term missing prompt_border accent pixels')
let openEditIdx = -1
for (let i = stepEvents.length - 1; i >= 0; i--) {
  if (/^buffers open(?: <redacted>)?$/.test(stepEvents[i].cmd)) {
    openEditIdx = i
    break
  }
}
const slashEditStep = openEditIdx >= 0 ? stepEvents[openEditIdx + 1] : null
if (!slashEditStep || slashEditStep.cmd !== 'key /')
  fail('inline Buffers filter edit step missing')
const openPpm = stepFile(stepEvents[openEditIdx].n)
const slashPpm = stepFile(slashEditStep.n)
if (!Fs.existsSync(openPpm) || !Fs.existsSync(slashPpm))
  fail('inline Buffers filter PPM files missing')
const oim = readPPM(openPpm)
const sim = readPPM(slashPpm)
const modelineY0 = +bgeom[1], modelineY1 = modelineY0 + +bgeom[2]
let modelineDiff = 0
for (let y = modelineY0; y < modelineY1; y++) {
  for (let x = 0; x < oim.w; x++) {
    const i = (y * oim.w + x) * 3
    if (oim.d[i] !== sim.d[i] || oim.d[i + 1] !== sim.d[i + 1] ||
        oim.d[i + 2] !== sim.d[i + 2]) modelineDiff++
  }
}
if (modelineDiff <= 0)
  fail('inline Buffers filter edit did not change modeline PPM')
let modelineCursor = 0
let simInputFill = 0
let simStatusBg = 0
let openInputFill = 0
for (let y = modelineY0; y < modelineY1; y++) {
  for (let x = 0; x < sim.w; x++) {
    const i = (y * sim.w + x) * 3
    if (sim.d[i] === 220 && sim.d[i + 1] === 50 && sim.d[i + 2] === 47)
      modelineCursor++
    if (sim.d[i] === 8 && sim.d[i + 1] === 64 && sim.d[i + 2] === 72)
      simInputFill++
    if (sim.d[i] === 21 && sim.d[i + 1] === 65 && sim.d[i + 2] === 75)
      simStatusBg++
    if (oim.d[i] === 8 && oim.d[i + 1] === 64 && oim.d[i + 2] === 72)
      openInputFill++
  }
}
if (modelineCursor <= 0)
  fail('inline Buffers filter cursor missing from modeline PPM')
if (simInputFill <= 0 || simStatusBg <= 0 || openInputFill !== 0)
  fail('inline Buffers filter input background is not limited to the field: ' +
       'edit=' + simInputFill + ' statusBg=' + simStatusBg +
       ' open=' + openInputFill)
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+/.test(l))
const vpm = vp && vp.match(/ status_top=(\d+)/)
const contentBottom = vpm ? +vpm[1] : sim.h
let contentDiff = 0
for (let y = modelineY1; y < contentBottom; y++) {
  for (let x = 0; x < oim.w; x++) {
    const i = (y * oim.w + x) * 3
    if (oim.d[i] !== sim.d[i] || oim.d[i + 1] !== sim.d[i + 1] ||
        oim.d[i + 2] !== sim.d[i + 2]) contentDiff++
  }
}
if (contentDiff !== 0)
  fail('inline Buffers filter edit shifted/changed list content pixels: ' + contentDiff)
console.log('  buffers filter/backspace assertions PASS')
NODE
check_ppm_ink "$BUF_DIR/filter.ppm" 800 400 100
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$BUF_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$BUF_SOCK" --token-file "$BUF_TOKEN" --role command \
  --session ses_buf_quit <"$BUF_DIR/quit.jsonl" \
  >"$BUF_DIR/quit.out" 2>"$BUF_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: buffers service quit rc=$rc" >&2; exit 1; }
echo "test: PASS native Buffers list pane-local rows/keys/filter/scroll/activate/refresh/bury/global keys/PPM/profile"

# ---------------- native mode/language metadata, Dir tab icon + describe buffer ----------------
MH_DIR="$TMP/modehelp"
MH_RUNTIME="$MH_DIR/runtime"
MH_WORK="$MH_DIR/work"
MH_SOCK="$MH_RUNTIME/context.sock"
MH_TOKEN="$MH_RUNTIME/token"
MH_STEPS="$MH_DIR/steps"
MH_SECRET="MODEHELP_SECRET_4c91e7"
mkdir -p "$MH_RUNTIME" "$MH_WORK/sub" "$MH_STEPS"
chmod 700 "$MH_RUNTIME"
printf 'package main\n// hello\nfunc main() {}\n' >"$MH_WORK/hello.go"
printf 'plain text\n' >"$MH_WORK/plain.txt"
printf '#!/bin/sh\necho hi\n' >"$MH_WORK/script.sh"
printf 'sub\n' >"$MH_WORK/sub/x.txt"
cat >"$MH_DIR/profile.json" <<EOF
{"schema":"trich-init/v1","profile":"ModeHelpProfile","options":{"core.fontSize":16,"auth.secret":"$MH_SECRET"},"commands":[],"bindings":[{"key":"C-c d","command":"describe buffer"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$MH_DIR/profile.json"
"$GO_WRAPPER" --service socket --runtime-dir "$MH_RUNTIME" --work "$MH_WORK" \
  --context-id ctx-host-modehelp --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$MH_DIR/svc.out" 2>"$MH_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MH_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$MH_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$MH_SOCK" ] || { cat "$MH_DIR/svc.err" >&2; exit 1; }
MH_TOKEN_VALUE=$(cat "$MH_TOKEN")

cat >"$MH_DIR/script.txt" <<'SCRIPT'
open-file hello.go 1 1
open-file plain.txt 1 1
open-file script.sh 1 1
open-dir .
focus ses_main
open-file hello.go 1 1
cursor-probe 39 9
cursor-probe 100 9
command run describe buffer
describe-buffer status
key g
key j
key k
key C-h
key k
key C-x
key C-j
describe-buffer status
key C-x
key C-j
describe-buffer status
command run describe buffer
describe-buffer status
key q
describe-buffer status
command run describe buffer
key C-x
key C-b
describe-buffer status
key C-c
key d
describe-buffer status
key Escape
describe-buffer status
key C-h
key b
key C-h
key b
key Escape
describe-buffer status
command list
key Escape
click-at 39 9
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$MH_SOCK" --token-file "$MH_TOKEN" --role edit --work "$MH_WORK" \
  --profile-config "$MH_DIR/profile.json" --exit-after-ready \
  --script "$MH_DIR/script.txt" --ppm-step-dir "$MH_STEPS" \
  --ppm "$MH_DIR/run.ppm" --width 800 --height 400 \
  >"$MH_DIR/run.out" 2>"$MH_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: modehelp host rc=$rc" >&2
  cat "$MH_DIR/run.out" "$MH_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$MH_DIR/run.out"; then
  echo "test: modehelp script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$MH_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$MH_DIR/run.out"; then
  echo "test: modehelp service error" >&2
  grep '^info service_response .*ok=0' "$MH_DIR/run.out" >&2 || true
  exit 1
fi
grep -q '^info host_command_list .* name="describe buffer" key="C-h b" contexts=service,core description="Describe current buffer" modes=global$' \
  "$MH_DIR/run.out" || {
  echo "test: modehelp describe buffer command table entry missing" >&2
  grep 'host_command_list.*describe buffer' "$MH_DIR/run.out" >&2 || true
  exit 1
}
if grep -Fq "$MH_SECRET" "$MH_DIR/run.out" "$MH_DIR/run.err" \
    "$MH_DIR/svc.out" "$MH_DIR/svc.err" "$MH_DIR/run.ppm"; then
  echo "test: modehelp leaked sensitive option value" >&2
  exit 1
fi
if grep -Fq "$MH_TOKEN_VALUE" "$MH_DIR/run.out" "$MH_DIR/run.err" \
    "$MH_DIR"/svc.* "$MH_DIR/run.ppm" "$MH_STEPS"/*.ppm; then
  echo "test: modehelp leaked capability token" >&2
  exit 1
fi
MH_WORK="$MH_WORK" node - "$MH_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.MH_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
function fail(m) { console.error('test: modehelp ' + m); process.exit(1) }
function has(re, what) {
  if (!lines.some(l => re.test(l))) fail(what + ' missing')
}
const modelines = lines.filter(l => l.startsWith('info host_modeline ') &&
  l.includes('source=modeline'))
if (!modelines.some(l => / surface=editable .* mode_key=go mode_name=Go lang=go icon=letter-g icon_kind=badge modified=0 disk=0 clickable=1 /.test(l)))
  fail('editable Go modeline icon missing')
if (!modelines.some(l => / surface=editable .* mode_key=text mode_name=Text lang=plain icon=text icon_kind=text modified=0 /.test(l)))
  fail('editable text modeline icon missing')
if (!modelines.some(l => / surface=editable .* mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(l)))
  fail('editable shell modeline icon missing')
if (!modelines.some(l => / surface=dir .* mode_key=dir mode_name=Dir lang=- icon=dir icon_kind=dir /.test(l)))
  fail('Dir modeline icon missing')
if (!modelines.some(l => / surface=code .* mode_key=code mode_name=Code lang=- icon=robot icon_kind=robot /.test(l)))
  fail('Code modeline icon missing')
if (!modelines.some(l => / icon_x=[1-9][0-9]* .* row_y=[1-9][0-9]* row_h=[1-9][0-9]* .* focused=[01] source=modeline$/.test(l)))
  fail('per-pane modeline geometry missing')
if (!modelines.some(l => / clickable=1 /.test(l)))
  fail('per-pane modeline icon not clickable')
if (!lines.some(l => /^info host_cursor kind=default .* source=probe x=39\.00 y=9\.00$/.test(l)))
  fail('old topbar icon slot cursor probe not default')
if (!lines.some(l => /^info host_cursor kind=default .* source=probe x=100\.00 y=9\.00$/.test(l)))
  fail('status text default cursor probe missing')
has(/^info topbar_click action=execute source=pointer x=39 y=9$/, 'topbar click-to-execute')
has(/^info execute_overlay active=1 kind=execute /, 'topbar click opened execute overlay')
if (lines.some(l => /^info host_modeline_click /.test(l)))
  fail('topbar modeline icon click log unexpectedly present')
has(/^info host_command kind=execute command="describe buffer" source=direct .*ok=1 /, 'describe buffer command run')
has(/^info host_command kind=execute command="describe buffer" source=key .*ok=1 /, 'describe buffer profile dispatch')
has(/^info profile_binding key="C-c d" command="describe buffer" source=key$/, 'describe buffer profile binding')
has(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ target_view="view-\d+" surface=editable mode_key=go lang=go icon=letter-g lines=\d+ scroll=0 rows=\d+ refreshed=0 source=command$/, 'command-open describe buffer')
has(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ target_view="view-\d+" surface=dir mode_key=dir lang=- icon=dir .* source=command$/, 'Dir describe buffer open')
has(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ .* refreshed=1 source=key$/, 'C-h b refresh-open describe buffer')
has(/^info describe_buffer_open ok=1 active=1 pane=pane-[0-9]+ .* source=key$/, 'C-h b open describe buffer')
has(/^info describe_buffer_refresh ok=1 pane=pane-[0-9]+ target_view="view-\d+" surface=editable mode_key=go .* source=key$/, 'g refresh describe buffer')
has(/^info describe_buffer_scroll action=scroll delta=1 .* moved=1 source=key$/, 'j scroll describe buffer')
has(/^info describe_buffer_scroll action=scroll delta=-1 .* moved=1 source=key$/, 'k scroll describe buffer')
has(/^info describe_buffer_status active=1 pane=pane-[0-9]+ .* mode_key=go .* source=script$/, 'active describe status')
has(/^info describe_buffer_status active=0 pane= target_view= .* source=script$/, 'closed describe status')
has(/^info describe_buffer_close action=bury .* source=key$/, 'describe q/C-x C-b bury')
has(/^info describe_buffer_close action=close .* source=service$/, 'describe C-x C-j auto-close')
has(/^info describe_buffer_close action=close .* source=key$/, 'describe Escape close')
has(/^info describe_key key="C-x C-j" command="parent" desc="Open\/reveal parent Dir of current file" context="service" mode=service found=1$/, 'describe-key global C-x C-j')
has(new RegExp('^info window_request .* op=open-dir .* fields="path":"' + wesc + '","replace":true,"reveal":"' + wesc + '/hello\\.go"'), 'global parent request from describe')
if (lines.filter(l => /^info host_bury action=bury source=key ok=1 /.test(l)).length < 2)
  fail('expected service buries from describe q and C-x C-b')
const dl = lines.filter(l => l.startsWith('info describe_buffer_line '))
function line(s) {
  if (!dl.some(l => l.includes('text="' + s + '"')))
    fail('describe line missing: ' + s)
}
for (const s of [
  'Buffer Details', 'Buffer Name: hello.go', 'Buffer File: hello.go',
  'Buffer File Type: file', 'Buffer Dir: .', 'Buffer Path: hello.go',
  'Mode Name: Go', 'Mode Key: go', 'Mode Backend Lang: go',
  'Comment Token: Line: //', 'Comment Token: Block: /* ... */',
  'Mode Icon Name: letter-g', 'Minor Modes: (none)', 'Options',
  '  auth.secret: ******** (str)', '  core.fontSize: 16 (int)',
  '  core.theme.mode: dark (str)', 'Vars', '  surface: document',
  '  kind: editable', '  modified: 0', '  point: 0:0'
])
  line(s)
if (!dl.some(l => l.includes('text="Buffer File Type: dir"')))
  fail('Dir describe line missing')
if (!dl.some(l => l.includes('text="Mode Name: Dir"')))
  fail('Dir describe mode line missing')
if (dl.some(l => l.includes('MODEHELP_SECRET')))
  fail('describe lines leaked secret value')
const steps = lines.filter(l => l.startsWith('info script_step '))
if (!steps.some(l => /command=describe-buffer status <redacted>/.test(l)))
  fail('describe-buffer script step not redacted')
console.log('  modehelp modeline/describe assertions PASS')
NODE
check_ppm_ink "$MH_STEPS/step-09.ppm" 800 400 100
check_ppm_ink "$MH_STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$MH_DIR/run.ppm" 800 400 100
if ! cmp -s "$MH_STEPS/step-09.ppm" "$MH_STEPS/step-11.ppm"; then
  echo "test: modehelp describe refresh changed PPM" >&2
  exit 1
fi
if cmp -s "$MH_STEPS/step-11.ppm" "$MH_STEPS/step-12.ppm"; then
  echo "test: modehelp describe j scroll did not change PPM" >&2
  exit 1
fi
if ! cmp -s "$MH_STEPS/step-11.ppm" "$MH_STEPS/step-13.ppm"; then
  echo "test: modehelp describe k scroll did not restore PPM" >&2
  exit 1
fi

# Describing buffer under C-o split behaves like a normal buffer: split keeps
# the describe view in both panes, C-o cycles panes, q leaves the other pane's
# view, and Escape closes the last pane view.
MH_SPLIT_STEPS="$MH_DIR/split-steps"
mkdir -p "$MH_SPLIT_STEPS"
cat >"$MH_DIR/split-script.txt" <<'SCRIPT'
open-file hello.go 1 1
key C-h b
describe-buffer status
key C-o
describe-buffer status
key C-o
describe-buffer status
key q
describe-buffer status
key C-o
describe-buffer status
key Escape
describe-buffer status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$MH_SOCK" --token-file "$MH_TOKEN" --role edit --work "$MH_WORK" \
  --profile-config "$MH_DIR/profile.json" --exit-after-ready \
  --script "$MH_DIR/split-script.txt" --ppm-step-dir "$MH_SPLIT_STEPS" \
  --ppm "$MH_DIR/split.ppm" --width 800 --height 400 \
  >"$MH_DIR/split.out" 2>"$MH_DIR/split.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: modehelp describe split host rc=$rc" >&2
  cat "$MH_DIR/split.out" "$MH_DIR/split.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$MH_DIR/split.out"; then
  echo "test: modehelp describe split script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$MH_DIR/split.out" >&2 || true
  exit 1
fi
if grep -q '^info describe_buffer_close .*source=service$' "$MH_DIR/split.out"; then
  echo "test: C-o split unexpectedly auto-closed describe buffer" >&2
  grep 'describe_buffer_close' "$MH_DIR/split.out" >&2 || true
  exit 1
fi
if grep -Fq "$MH_TOKEN_VALUE" "$MH_DIR/split.out" "$MH_DIR/split.err" \
    "$MH_SPLIT_STEPS"/*.ppm; then
  echo "test: modehelp describe split leaked capability token" >&2
  exit 1
fi
node - "$MH_DIR/split.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: modehelp describe split ' + m); process.exit(1) }
const steps = {}
let cur = { reqs: [], closes: [], statuses: [], buries: [], opens: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) cur.reqs.push(l)
  else if (l.startsWith('info describe_buffer_open ')) cur.opens.push(l)
  else if (l.startsWith('info describe_buffer_close ')) cur.closes.push(l)
  else if (l.startsWith('info describe_buffer_status ')) cur.statuses.push(l)
  else if (l.startsWith('info host_bury ')) cur.buries.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line: l, ...cur }
      cur = { reqs: [], closes: [], statuses: [], buries: [], opens: [] }
    }
  }
}
if (!steps[2].opens.some(l => / active=1 pane=pane-[0-9]+ .* source=key$/.test(l))) fail('describe open missing')
if (!steps[3].statuses.some(l => / active=1 pane=pane-[0-9]+ /.test(l))) fail('describe status active missing')
const describeOpens = steps[2].opens.find(l => / active=1 pane=pane-[0-9]+ .* source=key$/.test(l))
const initialPane = (describeOpens.match(/ pane=(\S+) /) || [])[1]
const splitPane = (steps[4].line.match(/ active_pane=(\S+) /) || [])[1]
if (!steps[4].reqs.some(l => /op=pane .*fields="action":"split","orientation":"horizontal"/.test(l))) fail('C-o split request missing')
if (!/ panes=2 /.test(steps[4].line) || !splitPane || splitPane === initialPane) fail('C-o split new active pane missing')
if (!steps[5].statuses.some(l => new RegExp(' active=1 pane=' + splitPane + ' ').test(l))) fail('describe visible in split pane missing')
if (steps[4].closes.length) fail('C-o split closed describe buffer')
if (!steps[6].reqs.some(l => new RegExp('op=focus .*fields="pane":"' + initialPane + '"').test(l))) fail('second C-o focus next pane missing')
if (!steps[7].statuses.some(l => new RegExp(' active=1 pane=' + initialPane + ' ').test(l))) fail('describe visible in focused pane missing')
if (!steps[8].buries.some(l => /action=bury source=key ok=1 result=ok /.test(l))) fail('q from split describe pane did not bury service view')
if (!steps[9].statuses.some(l => new RegExp(' active=1 pane=' + splitPane + ' ').test(l))) fail('q in one pane did not leave describe visible in other pane')
if (!steps[10].reqs.some(l => new RegExp('op=focus .*fields="pane":"' + splitPane + '"').test(l))) fail('C-o focus remaining pane missing')
if (!steps[11].statuses.some(l => new RegExp(' active=1 pane=' + splitPane + ' ').test(l))) fail('describe visible in remaining pane missing')
if (!steps[12].closes.some(l => / action=close .* source=key$/.test(l))) fail('Escape did not close last pane describe view')
if (!steps[13].statuses.some(l => / active=0 pane= target_view= /.test(l))) fail('closed describe status missing')
console.log('  describe split/bury assertions PASS')
NODE
if cmp -s "$MH_SPLIT_STEPS/step-03.ppm" "$MH_SPLIT_STEPS/step-04.ppm"; then
  echo "test: describe C-o split did not change rendered PPM" >&2
  exit 1
fi
check_ppm_halves_ink "$MH_SPLIT_STEPS/step-04.ppm" 800 400 1000

# Light-theme plain topbar status PPM + log (no mode icon slots).
cat >"$MH_DIR/light-script.txt" <<'SCRIPT'
open-file hello.go 1 1
command run say
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$MH_SOCK" --token-file "$MH_TOKEN" --role edit --work "$MH_WORK" \
  --profile-config "$MH_DIR/profile.json" --theme light --exit-after-ready \
  --script "$MH_DIR/light-script.txt" --ppm "$MH_DIR/light.ppm" \
  --width 800 --height 400 >"$MH_DIR/light.out" 2>"$MH_DIR/light.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: modehelp light host rc=$rc" >&2
  cat "$MH_DIR/light.out" "$MH_DIR/light.err" >&2 || true
  exit 1
}
[ -s "$MH_DIR/light.ppm" ] || { echo "test: modehelp light ppm missing" >&2; exit 1; }
grep -q '^info host_status text=".*" theme=light$' "$MH_DIR/light.out" || {
  echo "test: modehelp light host_status missing" >&2
  exit 1
}

# Core surface mode metadata + describe buffer open/refresh/close.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  "$MH_WORK/hello.go" --exit-after-ready --width 800 --height 400 \
  --ppm "$MH_DIR/core-base.ppm" >"$MH_DIR/core-base.out" 2>"$MH_DIR/core-base.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: modehelp core base rc=$rc" >&2
  cat "$MH_DIR/core-base.out" "$MH_DIR/core-base.err" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  "$MH_WORK/hello.go" --exit-after-ready --width 800 --height 400 \
  --send-key C-h --send-key b --send-key g \
  --ppm "$MH_DIR/core-desc.ppm" >"$MH_DIR/core-desc.out" 2>"$MH_DIR/core-desc.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: modehelp core describe rc=$rc" >&2
  cat "$MH_DIR/core-desc.out" "$MH_DIR/core-desc.err" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  "$MH_WORK/hello.go" --exit-after-ready --width 800 --height 400 \
  --send-key C-h --send-key b --send-key q \
  --ppm "$MH_DIR/core-close.ppm" >"$MH_DIR/core-close.out" 2>"$MH_DIR/core-close.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: modehelp core close rc=$rc" >&2
  cat "$MH_DIR/core-close.out" "$MH_DIR/core-close.err" >&2 || true
  exit 1
}
grep -q '^info host_modeline surface=core pane=- view="hello\.go" mode_key=go mode_name=Go lang=go icon=letter-g icon_kind=badge modified=0 disk=0 clickable=0 ' \
  "$MH_DIR/core-base.out" || {
  echo "test: modehelp core modeline log missing" >&2
  grep 'host_modeline' "$MH_DIR/core-base.out" >&2 || true
  exit 1
}
grep -q '^info describe_buffer_open ok=1 active=1 pane= target_view="" surface=core mode_key=go lang=go icon=letter-g .* source=key$' \
  "$MH_DIR/core-desc.out" || {
  echo "test: modehelp core describe open missing" >&2
  grep 'describe_buffer' "$MH_DIR/core-desc.out" >&2 || true
  exit 1
}
grep -q '^info describe_buffer_refresh ok=1 pane= target_view="" surface=core mode_key=go .* source=key$' \
  "$MH_DIR/core-desc.out" || {
  echo "test: modehelp core describe refresh missing" >&2
  grep 'describe_buffer_refresh' "$MH_DIR/core-desc.out" >&2 || true
  exit 1
}
grep -q 'text="Buffer Name: hello\.go" source=key' "$MH_DIR/core-desc.out" || {
  echo "test: modehelp core describe content missing" >&2
  grep 'describe_buffer_line' "$MH_DIR/core-desc.out" >&2 || true
  exit 1
}
grep -q 'text="Comment Token: Line: //" source=key' "$MH_DIR/core-desc.out" || {
  echo "test: modehelp core describe comment tokens missing" >&2
  exit 1
}
grep -q '^info host_status text="Help: Buffer .*" theme=dark$' "$MH_DIR/core-desc.out" || {
  echo "test: modehelp core describe status missing" >&2
  grep 'host_status' "$MH_DIR/core-desc.out" >&2 || true
  exit 1
}
grep -q '^info describe_buffer_close action=bury pane= target_view="" .* source=key$' \
  "$MH_DIR/core-close.out" || {
  echo "test: modehelp core q bury close missing" >&2
  grep 'describe_buffer_close' "$MH_DIR/core-close.out" >&2 || true
  exit 1
}
if cmp -s "$MH_DIR/core-base.ppm" "$MH_DIR/core-desc.ppm"; then
  echo "test: modehelp core describe did not change PPM" >&2
  exit 1
fi
if ! cmp -s "$MH_DIR/core-base.ppm" "$MH_DIR/core-close.ppm"; then
  echo "test: modehelp core q close did not restore PPM" >&2
  exit 1
fi
check_ppm_ink "$MH_DIR/core-base.ppm" 800 400 100
check_ppm_ink "$MH_DIR/core-desc.ppm" 800 400 100

node - "$MH_DIR/light.out" "$MH_DIR/light.ppm" \
  "$MH_DIR/core-base.out" "$MH_DIR/core-base.ppm" <<'NODE'
const fs = require('fs')
const [ lightOut, lightPpm, coreOut, corePpm ] = process.argv.slice(2)
function fail(m) { console.error('test: modehelp ' + m); process.exit(1) }
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
function nonBg(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      if (im.d[i] !== bg[0] || im.d[i + 1] !== bg[1] || im.d[i + 2] !== bg[2]) n++
    }
  return n
}
function check(name, outFile, ppmFile, bg) {
  const out = fs.readFileSync(outFile, 'utf8')
  const m = out.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!m) fail('missing viewport in ' + outFile)
  const scale = +m[1], cell = +m[2], top = +m[4]
  const im = readPPM(ppmFile)
  const margin = 0 * scale
  const slot = Math.round(2 * cell)
  const bar_bottom = top - scale
  let firstInk = -1
  for (let x = 0; x < margin + 4 * slot && firstInk < 0; x++)
    for (let y = 0; y < bar_bottom; y++) {
      const i = (y * im.w + x) * 3
      if (im.d[i] !== bg[0] || im.d[i + 1] !== bg[1] || im.d[i + 2] !== bg[2]) {
        firstInk = x
        break
      }
    }
  const leftInk = nonBg(im, margin, 0, margin + slot, bar_bottom, bg)
  if (leftInk <= 0) fail(name + ' status text missing at left margin')
  if (firstInk < margin || firstInk >= margin + slot)
    fail(name + ' topbar still reserves icon slots (firstInk=' + firstInk + ')')
  console.log('  ' + name + ' topbar plain status firstInk=' + firstInk + ' PASS')
}
check('light', lightOut, lightPpm, [ 238, 232, 213 ])
check('core', coreOut, corePpm, [ 21, 65, 75 ])
NODE

printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$MH_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$MH_SOCK" --token-file "$MH_TOKEN" --role command \
  --session ses_mh_quit <"$MH_DIR/quit.jsonl" \
  >"$MH_DIR/quit.out" 2>"$MH_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: modehelp service quit rc=$rc" >&2; exit 1; }
echo "test: PASS native mode metadata + describe buffer pane special view (service/core, topbar click-to-execute/keys/refresh/bury/redaction/PPM)"
