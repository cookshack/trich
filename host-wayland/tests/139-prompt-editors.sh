#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 139. todo 087 prompts-as-real-editors under headless Weston:
# window-owned transient prompt editor backed by the slice core keymap:
# mark/active region, copy/cut/yank, kill-ring coalescing, yank-roll,
# undo/redo (C-x u/C-x C-r/C-z/C-x C-r), word delete/motion, word case, word/char
# transpose, quoted insert, UTF-8 self insert, C-a C-k clear, shell/compile
# prompts (including shell command in buffer submission), open-file/open-dir/
# save-as/dir-filter/goto-line/code-prompt editor bindings and history,
# pending C-x/C-c prefixes resolved inside prompts (prompt-local editor keys
# win; global/profile bindings run and cancel the prompt) without service
# leaks, clipboard normalization, C-g/Escape active-mark vs cancel
# semantics, non-editable confirm/picker preservation, PPM diff, and
# token/secret/window-state/workspace non-leak.
PE_DIR="$TMP/prompt-editors"
PE_RUNTIME="$PE_DIR/runtime"
PE_WORK="$PE_DIR/work"
PE_SOCK="$PE_RUNTIME/context.sock"
PE_TOKEN="$PE_RUNTIME/token"
PE_STEPS="$PE_DIR/shell-steps"
PE_CLIP_SECRET="PE_CLIP_SECRET_087"
mkdir -p "$PE_RUNTIME" "$PE_WORK" "$PE_STEPS"
chmod 700 "$PE_RUNTIME"
printf 'alpha\n' >"$PE_WORK/a.txt"
i=1
: >"$PE_WORK/lines.txt"
while [ "$i" -le 20 ]; do
  printf 'line %02d\n' "$i" >>"$PE_WORK/lines.txt"
  i=$((i + 1))
done
mkdir -p "$PE_WORK/subdir"
printf 'sub\n' >"$PE_WORK/subdir/inner.txt"
cat >"$PE_DIR/profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"PromptEditor","options":{},"commands":[],"bindings":[{"key":"C-c p","command":"toggle theme"}],"places":[],"roots":[],"warnings":[]}
EOF

"$GO_WRAPPER" --service socket --runtime-dir "$PE_RUNTIME" \
  --work "$PE_WORK" --context-id ctx-host-prompt-editors --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$PE_DIR/svc.out" 2>"$PE_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PE_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 139 service exited early" >&2
    cat "$PE_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PE_SOCK" ] || {
  echo "test: 139 socket service did not appear" >&2
  cat "$PE_DIR/svc.err" >&2 || true
  exit 1
}
PE_TOKEN_VALUE=$(cat "$PE_TOKEN")

run_pe_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 55 "$BIN" --socket "$PE_SOCK" --token-file "$PE_TOKEN" --role edit \
    --work "$PE_WORK" --no-syntax --exit-after-ready --script "$script" "$@" \
    >"$PE_DIR/$name.out" 2>"$PE_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 139 host $name exited $rc" >&2
    cat "$PE_DIR/$name.out" "$PE_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$PE_DIR/$name.err" || {
    echo "test: 139 host $name missing ready stage" >&2
    cat "$PE_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$PE_DIR/$name.out"; then
    echo "test: 139 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$PE_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Shell/compile prompts: full editor convenience bindings -------
cat >"$PE_DIR/shell.txt" <<'EOF'
open-file a.txt 1 1
command run shell command in buffer
text hello world
key C-space
key Home
key C-w
key C-y
key C-x u
key C-x C-r
key C-z
key C-x C-r
keys C-a C-k
key Escape
command run compile
text compile draft
key C-space
key Home
key C-w
key C-y
key C-z
key C-x C-r
key Escape
command run shell command in buffer
text first second
key C-space
key Home
key C-w
text THIRD
key C-space
key Home
key C-w
key C-y
key A-y
key A-y
keys C-a C-k
key Escape
command run shell command in buffer
text killone\nkilltwo
key Home
key A-f
key C-k
key C-k
key C-y
key Escape
command run shell command in buffer
text foo bar baz
key A-b
key A-Backspace
key A-f
key C-a
key A-d
key Delete
key End
keys C-a C-k
text hello world
key Home
key A-c
key Home
key A-u
key Home
key A-l
keys C-a C-k
text foo bar baz
key Home
key A-f
key A-t
keys C-a C-k
text abcd
key Home
key Right
key Right
key C-x t
key C-z
key C-x C-r
keys C-a C-k
key C-q
key Space
key C-q
key !
keys C-a C-k
text aé
key Left
text b
keys C-a C-k
text printf 'EDITOR-OK' > prompt-out.txt
key Enter
shell-wait 5000
key q
command run shell command in buffer
text printf 'EDITOR-OK' > prompt-out.txt
key Enter
shell-wait 5000
EOF
run_pe_host shell "$PE_DIR/shell.txt" \
  --ppm-step-dir "$PE_STEPS" --ppm "$PE_DIR/shell.ppm" \
  --width 800 --height 400

node - "$PE_DIR/shell.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], pastes: [], results: [], errors: [],
           reqs: [], events: [], clip: [], responses: [], outputs: [],
           footers: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info clipboard ')) pending.clip.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 139 shell ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const count = Object.keys(steps).length
if (count !== 92) fail('expected 92 shell steps, got ' + count)
// 3-13: mark/active region, cut, yank, undo/redo aliases, clear/cancel.
one(step(4).prompts, /kind=shell .*text="hello world" event=edit$/, 'C-space logs edit')
one(step(6).prompts, /kind=shell .*text="" event=edit$/, 'C-w cut selected region')
one(step(6).clip, /^info clipboard action=cut source=key ok=1 bytes=11$/, 'cut clipboard')
one(step(7).pastes, /^info host_prompt_paste kind=shell source=key origin=internal action=paste ok=1 bytes=11 inserted=11 truncated=0 cursor=11$/, 'C-y paste log')
one(step(7).prompts, /kind=shell .*text="hello world" event=edit$/, 'C-y yank text')
one(step(8).prompts, /kind=shell .*text="" event=edit$/, 'C-x u undo')
one(step(9).prompts, /kind=shell .*text="hello world" event=edit$/, 'C-x C-r redo')
one(step(10).prompts, /kind=shell .*text="" event=edit$/, 'C-z undo')
one(step(11).prompts, /kind=shell .*text="hello world" event=edit$/, 'C-x C-r redo')
one(step(12).prompts, /kind=shell .*text="" event=edit$/, 'clear')
one(step(13).prompts, /kind=shell .*text="" event=cancel$/, 'Escape cancel')
// 14-22: compile prompt uses same editor bindings.
one(step(14).prompts, /kind=compile .*text="" event=open$/, 'compile prompt open')
one(step(18).prompts, /kind=compile .*text="" event=edit$/, 'compile C-w cut')
one(step(18).clip, /^info clipboard action=cut source=key ok=1 bytes=13$/, 'compile cut clipboard')
one(step(19).pastes, /^info host_prompt_paste kind=compile .*origin=internal .*bytes=13 inserted=13/, 'compile C-y paste')
one(step(20).prompts, /kind=compile .*text="" event=edit$/, 'compile C-z undo')
one(step(21).prompts, /kind=compile .*text="compile draft" event=edit$/, 'compile C-x C-r redo')
one(step(22).prompts, /kind=compile .*text="compile draft" event=cancel$/, 'compile cancel')
// 23-36: kill-ring yank-roll across prompt cuts.
one(step(31).clip, /^info clipboard action=cut source=key ok=1 bytes=5$/, 'second cut clipboard')
one(step(32).pastes, /origin=internal action=paste ok=1 bytes=5 inserted=5 truncated=0 cursor=5$/, 'THIRD paste')
one(step(33).prompts, /kind=shell .*text="first second" event=edit$/, 'A-y rolls to first second')
one(step(33).clip, /^info clipboard action=paste-roll source=key ok=1 bytes=12$/, 'roll sync clipboard')
one(step(34).prompts, /kind=shell .*text="THIRD" event=edit$/, 'A-y rolls back to THIRD')
one(step(35).prompts, /kind=shell .*text="" event=edit$/, 'clear roll result')
// 37-44: C-k kill-ring coalescing at line break + normalized paste.
one(step(41).clip, /^info clipboard action=cut-line source=key ok=1 bytes=1$/, 'first C-k kill newline')
one(step(42).clip, /^info clipboard action=cut-line source=key ok=1 bytes=8$/, 'coalesced C-k bytes=8')
one(step(42).prompts, /kind=shell .*text="killone" event=edit$/, 'C-k leaves killone')
one(step(43).pastes, /origin=internal action=paste ok=1 bytes=8 inserted=8 truncated=0 cursor=15$/, 'normalized coalesced paste')
one(step(43).prompts, /kind=shell .*text="killone killtwo" event=edit$/, 'C-y inserts normalized coalesced kill')
// 45-66: word motion/deletion and word case/transpose.
one(step(47).cursors, /kind=shell cursor=8 len=11 text="foo bar baz" event=edit$/, 'A-b word backward')
one(step(48).prompts, /kind=shell .*text="foo baz" event=edit$/, 'A-Backspace deletes bar')
one(step(48).clip, /^info clipboard action=delete-word source=key ok=1 bytes=4$/, 'A-Backspace clipboard')
one(step(51).prompts, /kind=shell .*text=" baz" event=edit$/, 'A-d deletes foo')
one(step(52).prompts, /kind=shell .*text="baz" event=edit$/, 'Delete removes space')
one(step(57).prompts, /kind=shell .*text="Hello world" event=edit$/, 'A-c capitalize')
one(step(59).prompts, /kind=shell .*text="HELLO world" event=edit$/, 'A-u uppercase')
one(step(61).prompts, /kind=shell .*text="hello world" event=edit$/, 'A-l lowercase')
one(step(66).prompts, /kind=shell .*text="bar foo baz" event=edit$/, 'A-t transpose words')
// 67-74: C-x t transpose chars + undo/redo.
one(step(72).prompts, /kind=shell .*text="acbd" event=edit$/, 'C-x t transpose chars')
one(step(73).prompts, /kind=shell .*text="abcd" event=edit$/, 'C-z undo transpose')
one(step(74).prompts, /kind=shell .*text="acbd" event=edit$/, 'C-x C-r redo transpose')
// 75-83: quoted insert + UTF-8 self insert at cursor.
one(step(77).prompts, /kind=shell .*text=" " event=edit$/, 'C-q Space quoted insert')
one(step(79).prompts, /kind=shell .*text=" !" event=edit$/, 'C-q ! quoted insert')
one(step(81).prompts, /kind=shell .*text="aé" event=edit$/, 'UTF-8 insert')
one(step(83).prompts, /kind=shell .*text="abé" event=edit$/, 'UTF-8 insert at cursor')
// 84-92: final shell command submits unchanged and runs; q returns to the
// source editable and repeating the same command reuses the output view in
// the same tab with no tab creep (todo 150).
one(step(86).prompts, /kind=shell .*text="printf 'EDITOR-OK' > prompt-out\.txt" event=submit$/, 'shell submit text')
one(step(86).reqs, /op=shell-run .*"surface":"shell".*"command":"printf 'EDITOR-OK' > prompt-out\.txt"/, 'shell-run request')
one(step(86).results, /kind=shell action=submit command="printf 'EDITOR-OK' > prompt-out\.txt" ok=1 response_ok=1 code= (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/, 'shell submit result')
const shellSubmit1 = (step(86).results.find(l => /kind=shell action=submit/.test(l)) || '')
const shellView1 = (shellSubmit1.match(/active_view=(view-\d+)/) || [])[1] || ''
const shellTabs1 = (shellSubmit1.match(/ tabs=(\d+) /) || [])[1] || '1'
const shellTabIdx1 = (shellSubmit1.match(/ active_tab_index=(\d+) /) || [])[1] || '0'
if (!shellView1 || !shellTabs1 || !shellTabIdx1)
  fail('first shell submit missing active output/tab fields: ' + shellSubmit1)
const shellOut1 = lines.filter(l => l.startsWith('info service_output ') &&
  l.includes('view=' + shellView1 + ' ') && /surface=shell/.test(l) &&
  /status=exited exit=0 running=0/.test(l)).pop() || ''
if (!shellOut1)
  fail('first shell command exit status missing: ' + (lines.filter(l =>
    l.startsWith('info service_output ') && l.includes('view=' + shellView1 + ' ')).pop() || ''))
one(step(89).prompts, /^info host_prompt active=1 kind=shell .*event=open$/, 'second shell prompt open after q')
one(step(91).reqs, /op=shell-run .*"surface":"shell".*"command":"printf 'EDITOR-OK' > prompt-out\.txt"/, 'repeated shell-run request')
one(step(91).results, /kind=shell action=submit command="printf 'EDITOR-OK' > prompt-out\.txt" ok=1 response_ok=1 code= (tabs=1 active_tab_index=0 tab_bar_hidden=1 )?active_view=view-\d+$/, 'repeated shell submit result')
const shellSubmit2 = (step(91).results.find(l => /kind=shell action=submit/.test(l)) || '')
const shellView2 = (shellSubmit2.match(/active_view=(view-\d+)/) || [])[1] || ''
const shellTabs2 = (shellSubmit2.match(/ tabs=(\d+) /) || [])[1] || '1'
const shellTabIdx2 = (shellSubmit2.match(/ active_tab_index=(\d+) /) || [])[1] || '0'
if (shellView2 !== shellView1 || shellTabs2 !== shellTabs1 ||
    shellTabIdx2 !== shellTabIdx1)
  fail('repeated shell prompt did not reuse output view/no tab creep: ' +
       JSON.stringify({ tabs1: shellTabs1, tabs2: shellTabs2,
                        idx1: shellTabIdx1, idx2: shellTabIdx2,
                        view1: shellView1, view2: shellView2 }))
if (!step(92).line.includes('active_kind=output'))
  fail('repeated shell output not active: ' + step(92).line)
const shellOut2 = lines.filter(l => l.startsWith('info service_output ') &&
  l.includes('view=' + shellView2 + ' ') && /surface=shell/.test(l)).pop() || ''
if (!/status=exited exit=0 running=0/.test(shellOut2))
  fail('repeated shell command exit status missing: ' + shellOut2)

if (!lines.some(l => /^info host_output_footer .*kind=shell state=exit running=0 exit_code=0 status=exited .* footer_visible=1 .* footer_bg=0 footer_icon=check footer_text="0" .* modeline_busy="exit 0" /.test(l)))
  fail('shell command exit 0 footer/modeline missing')
// No service events leaked while any prompt was editing or cancelling.
none(lines.filter(l => /^info window_event /.test(l)), /"(C-|A-|key|apply|set-point)/, 'prompt editing service leak')
if (lines.some(l => /^info host_prompt_error /.test(l)))
  fail('unexpected prompt error: ' + lines.filter(l => /host_prompt_error/.test(l)).join('\n'))
console.log('  shell/compile prompt editor bindings assertions PASS')
NODE
[ "$(cat "$PE_WORK/prompt-out.txt")" = "EDITOR-OK" ] || {
  echo "test: 139 shell command output file mismatch" >&2
  cat "$PE_WORK/prompt-out.txt" >&2 || true
  exit 1
}
check_ppm_ink "$PE_DIR/shell.ppm" 800 400 100
check_ppm_ink "$PE_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$PE_STEPS/step-03.ppm" 800 400 100
if cmp -s "$PE_STEPS/step-02.ppm" "$PE_STEPS/step-03.ppm"; then
  echo "test: 139 shell prompt edit PPM did not change" >&2
  exit 1
fi

# ---- 2. Other prompt kinds + non-editable confirm/picker semantics ----
cat >"$PE_DIR/prompts.txt" <<'EOF'
open-file a.txt 1 1
key C-x C-f
text alpha beta
key C-space
key Home
key C-w
text a
key Tab
key Enter
key C-x C-w
keys C-a C-k
text draft.txt
key C-z
key C-x C-r
key Escape
open-dir .
key F
text draft filter
key C-space
key Home
key C-w
keys C-a C-k
text txt
key Escape
open-file lines.txt 1 1
key A-g l
text 12
key C-a
text 9
key C-z
key C-x C-r
key C-z
key End
key Enter
focus ses_main
key Enter
text alpha beta
key C-space
key Home
key C-w
key C-y
key Enter
key Enter
key Up
keys C-a C-k
key Escape
key A-x
text shell
keys C-a C-k
text compile
key Escape
open-dir .
dir reveal a.txt
key d
key C-space
key Escape
command run open recent
key Down
key Up
key Escape
EOF
run_pe_host prompts "$PE_DIR/prompts.txt"

PE_WORK="$PE_WORK" node - "$PE_DIR/prompts.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.PE_WORK
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], pastes: [], results: [], errors: [],
           reqs: [], events: [], responses: [], dialogs: [], recents: [],
           completes: [], overlays: [], commands: [], histories: [], keys: [],
           saveas: [], goto: [], clip: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_prompt_completion ')) pending.completes.push(line)
  else if (line.startsWith('info host_prompt_dialog_action ')) pending.dialogs.push(line)
  else if (line.startsWith('info clipboard ')) pending.clip.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info host_prompt_dialog_action ')) pending.dialogs.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_command kind=execute ')) pending.commands.push(line)
  else if (line.startsWith('info host_prompt_history ')) pending.histories.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keys.push(line)
  else if (line.startsWith('info host_save_as_action ')) pending.saveas.push(line)
  else if (line.startsWith('info host_goto ')) pending.goto.push(line)
  else if (line.startsWith('info host_goto_line ')) pending.goto.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 139 prompts ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const count = Object.keys(steps).length
if (count !== 60) fail('expected 60 prompt steps, got ' + count)
// open-file prompt: cut selected region then Tab completion still works.
one(step(2).prompts, /^info host_prompt active=1 kind=open-file target= session= text="" event=open$/, 'open-file open')
one(step(6).prompts, /kind=open-file .*text="" event=edit$/, 'open-file C-w cut')
one(step(6).clip, /^info clipboard action=cut source=key ok=1 bytes=10$/, 'open-file cut clipboard')
one(step(7).prompts, /kind=open-file .*text="a" event=edit$/, 'open-file typed a')
one(step(8).prompts, /kind=open-file .*text="a\.txt" event=edit$/, 'open-file Tab completion text')
one(step(8).completes, /^info host_prompt_completion kind=open-file action=complete text="a\.txt" count=1 selection=0 candidate="a\.txt" event=tab$/, 'open-file completion log')
one(step(9).reqs, /op=open-file .*"path":"a\.txt","replace":true/, 'open-file submit request')
one(step(9).results, /kind=open-file action=submit path="a\.txt" ok=1 response_ok=1 code=$/, 'open-file submit result')
// save-as prompt: clear, undo/redo, cancel with no request/file.
one(step(10).prompts, /^info host_prompt active=1 kind=save-as .*text="a\.txt" event=open$/, 'save-as prefilled')
one(step(11).prompts, /kind=save-as .*text="" event=edit$/, 'save-as clear')
one(step(13).prompts, /kind=save-as .*text="" event=edit$/, 'save-as C-z undo')
one(step(14).prompts, /kind=save-as .*text="draft\.txt" event=edit$/, 'save-as C-x C-r redo')
one(step(15).prompts, /kind=save-as .*text="draft\.txt" event=cancel$/, 'save-as cancel')
none(step(15).reqs, /op=save-as/, 'save-as cancel no request')
// dir-filter prompt: mark/cut, clear no-op on empty, cancel no dir request.
one(step(17).prompts, new RegExp('^info host_prompt active=1 kind=dir-filter target=' + work + ' session= text="" event=open$'), 'dir-filter open')
one(step(21).prompts, /kind=dir-filter .*text="" event=edit$/, 'dir-filter C-w cut')
one(step(21).clip, /^info clipboard action=cut source=key ok=1 bytes=12$/, 'dir-filter cut clipboard')
none(step(22).prompts, /event=edit/, 'dir-filter clear empty no-op')
one(step(23).prompts, /kind=dir-filter .*text="txt" event=edit$/, 'dir-filter text')
one(step(24).prompts, /kind=dir-filter .*text="txt" event=cancel$/, 'dir-filter cancel')
none(step(24).reqs, /op=dir /, 'dir-filter cancel no request')
// goto-line inline prompt: undo/redo and submit.
one(step(26).prompts, /kind=goto-line .*text="" event=open$/, 'goto-line open')
one(step(29).prompts, /kind=goto-line .*text="912" event=edit$/, 'goto-line text')
one(step(30).prompts, /kind=goto-line .*text="12" event=edit$/, 'goto-line C-z undo')
one(step(31).prompts, /kind=goto-line .*text="912" event=edit$/, 'goto-line C-x C-r redo')
one(step(32).prompts, /kind=goto-line .*text="12" event=edit$/, 'goto-line C-z undo again')
one(step(34).prompts, /kind=goto-line .*text="12" event=submit$/, 'goto-line submit')
one(step(34).goto, /^info host_goto_line action=jump line=12 col=1 offset=88 ok=1 response_ok=1 context=service source=prompt$/, 'goto-line jump 12')
// code-prompt: mark/cut/paste bindings, submit, history recall/clear/cancel.
one(step(36).prompts, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'code-prompt open')
one(step(40).prompts, /kind=code-prompt .*text="" event=edit$/, 'code-prompt C-w cut')
one(step(41).pastes, /^info host_prompt_paste kind=code-prompt source=key origin=internal action=paste ok=1 bytes=10 inserted=10 truncated=0 cursor=10$/, 'code-prompt C-y paste')
one(step(41).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'code-prompt yank text')
one(step(42).reqs, /op=code-prompt .*"session":"ses_main","text":"alpha beta"/, 'code-prompt submit')
one(step(42).histories, /action=add session=ses_main index=0 count=1$/, 'code-prompt history add')
one(step(44).prompts, /kind=code-prompt .*text="alpha beta" event=history$/, 'code-prompt Up recall')
one(step(45).prompts, /kind=code-prompt .*text="" event=edit$/, 'code-prompt clear')
one(step(46).prompts, /kind=code-prompt .*text="" event=cancel$/, 'code-prompt cancel')
// execute overlay filter uses the editor while keeping selection semantics.
one(step(47).prompts, /^info host_prompt active=1 kind=execute target= session= text="" event=open$/, 'execute open')
one(step(48).overlays, /execute_overlay active=1 kind=execute needle="shell" count=2 selection=0 command="shell" results="shell\|shell command in buffer"/, 'execute shell filter')
one(step(49).overlays, /execute_overlay active=1 kind=execute needle="" count=\d+ selection=0/, 'execute clear filter')
one(step(50).overlays, /execute_overlay active=1 kind=execute needle="compile" count=1 .*command="compile"/, 'execute compile filter')
one(step(51).prompts, /kind=execute .*text="compile" event=cancel$/, 'execute cancel')
// dir delete confirm is non-editable: C-space is unbound and doesn't edit/cancel.
one(step(54).prompts, /^info host_prompt active=1 kind=dir-delete-confirm .*target=a\.txt .*event=open$/, 'confirm open')
one(step(55).keys, /^info host_key_empty seq="C-space" source=key context=service surface=dir mode=dir reason=no_command$/, 'confirm C-space unbound')
none(step(55).prompts, /event=edit/, 'confirm C-space no edit')
one(step(56).dialogs, /^info host_prompt_dialog_action active=1 kind=dir-delete-confirm action=cancel choice=cancel selected=0 source=key$/, 'confirm cancel action')
one(step(56).prompts, /kind=dir-delete-confirm .*event=cancel$/, 'confirm cancel prompt')
// open-recent list picker remains a non-editable selection overlay.
one(step(57).prompts, /^info host_prompt active=1 kind=open-recent target= session= text="" event=open$/, 'open-recent open')
one(step(58).recents, new RegExp('^info host_prompt_recent kind=open-recent action=next index=1 count=3 path="' + work + '/a\\.txt" event=key$'), 'open-recent Down')
one(step(59).recents, /^info host_prompt_recent kind=open-recent action=prev index=0 count=3 path="lines\.txt" event=key$/, 'open-recent Up')
one(step(60).prompts, /kind=open-recent .*text="" event=cancel$/, 'open-recent cancel')
// No prompt key leaked to service key/apply/type events (goto-line submit's
// set-point command is the only expected apply after submission).
for (const st of Object.values(steps)) {
  none(st.events, /event=\["(key|type)"|"apply"|"C-|"A-/, 'prompt key service event leak')
  for (const l of st.events)
    if (/event=\["command","set-point"/.test(l) && !/line=12/.test(st.goto.join('\n')) && !st.goto.some(g => /action=jump line=12/.test(g)))
      fail('unexpected set-point event: ' + l)
}
console.log('  other prompts/confirm/picker editor assertions PASS')
NODE
[ ! -e "$PE_WORK/draft.txt" ] || {
  echo "test: 139 cancelled save-as created draft.txt" >&2
  exit 1
}
[ -f "$PE_WORK/a.txt" ] || {
  echo "test: 139 confirm C-space/cancel deleted a.txt" >&2
  exit 1
}

# ---- 2b. Copy aliases, mark exchange, active-mark C-g vs cancel --------
cat >"$PE_DIR/copycancel.txt" <<'EOF'
focus ses_main
key Enter
text alpha beta
key C-space
key Home
key A-w
keys C-a C-k
key C-y
key C-space
key Home
key C-space
key End
key C-x C-x
key C-g
key C-g
key Enter
key C-a
key C-k
key Escape
key Enter
text gamma delta
key C-space
key Home
key A-w
keys C-a C-k
key C-y
key Escape
key Enter
key C-a
key C-k
key Escape
key Enter
text gamma delta
key Home
key A-Delete
key Escape
EOF
run_pe_host copycancel "$PE_DIR/copycancel.txt" --width 800 --height 300
node - "$PE_DIR/copycancel.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], pastes: [], results: [], errors: [],
           reqs: [], events: [], clip: [], keys: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info clipboard ')) pending.clip.push(line)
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
function fail(msg) { console.error('test: 139 copycancel ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const count = Object.keys(steps).length
if (count !== 36) fail('expected 36 copy/cancel steps, got ' + count)
one(step(4).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'C-space mark edit')
one(step(6).clip, /^info clipboard action=copy source=key ok=1 bytes=10$/, 'A-w copy clipboard')
one(step(6).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'A-w copy prompt edit')
one(step(6).cursors, /kind=code-prompt cursor=0 len=10 text="alpha beta" event=edit$/, 'A-w copy does not move point')
one(step(8).pastes, /^info host_prompt_paste kind=code-prompt source=key origin=internal action=paste ok=1 bytes=10 inserted=10 truncated=0 cursor=10$/, 'A-w copy then C-y paste')
one(step(8).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'C-y inserted copy')
one(step(9).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'C-space toggles existing mark')
one(step(13).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'C-x C-x exchange')
one(step(13).cursors, /kind=code-prompt cursor=0 len=10 text="alpha beta" event=edit$/, 'C-x C-x moves point to mark')
one(step(14).prompts, /kind=code-prompt .*text="alpha beta" event=edit$/, 'C-g clears active mark')
none(step(14).prompts, /event=cancel/, 'C-g active mark does not cancel')
one(step(15).prompts, /kind=code-prompt .*text="alpha beta" event=cancel$/, 'second C-g cancels prompt')
one(step(16).prompts, /kind=code-prompt .*text="alpha beta" event=open$/, 'Enter after C-g restores draft')
one(step(24).clip, /^info clipboard action=copy source=key ok=1 bytes=11$/, 'A-w copy clipboard')
one(step(24).cursors, /kind=code-prompt cursor=0 len=11 text="gamma delta" event=edit$/, 'A-w copy keeps point')
one(step(26).pastes, /^info host_prompt_paste kind=code-prompt source=key origin=internal action=paste ok=1 bytes=11 inserted=11 truncated=0 cursor=11$/, 'A-w copy then C-y paste')
one(step(27).prompts, /kind=code-prompt .*text="gamma delta" event=cancel$/, 'Escape after yank cancels')
one(step(28).prompts, /kind=code-prompt .*text="gamma delta" event=open$/, 'Enter after Escape restores draft')
one(step(35).clip, /^info clipboard action=delete-word source=key ok=1 bytes=5$/, 'A-Delete word clipboard')
one(step(35).prompts, /kind=code-prompt .*text=" delta" event=edit$/, 'A-Delete removes next word')
one(step(36).prompts, /kind=code-prompt .*text=" delta" event=cancel$/, 'A-Delete prompt cancel')
for (const st of Object.values(steps)) {
  none(st.events, /event=\["(key|type)"|"apply"|"C-|"A-/, 'copy/cancel service event leak')
  none(st.reqs, /op=code-prompt/, 'copy/cancel unexpected request')
}
console.log('  copy aliases/mark exchange/C-g active-mark assertions PASS')
NODE

# ---- 3. Pending prefixes inside prompts + clipboard normalization/security ----
cat >"$PE_DIR/prefixclip.txt" <<'EOF'
focus ses_main
key Enter
text abc
key C-x
key u
key C-x
key C-r
key C-x
key C-x
key C-c
key p
key Enter
key C-c
key ;
key C-x
key z
keys C-a C-k
text clip
key C-q
key Space
key C-q
key X
key Escape
key C-x C-f
text draft secret
key C-x
key z
key Escape
clipboard set PE_CLIP_SECRET_087\nvalue
command run shell command in buffer
key C-y
keys C-a C-k
text secret-token-xyz
key Escape
EOF
( cd "$PE_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$PE_DIR/work.before3"
run_pe_host prefixclip "$PE_DIR/prefixclip.txt" \
  --profile-config "$PE_DIR/profile.json" \
  --window-state-file "$PE_DIR/state.json" \
  --ppm "$PE_DIR/prefixclip.ppm" --width 800 --height 400

node - "$PE_DIR/prefixclip.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], cursors: [], pastes: [], results: [], errors: [],
           reqs: [], events: [], keys: [], clipboard: [], profiles: [],
           commands: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_paste ')) pending.pastes.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keys.push(line)
  else if (line.startsWith('info clipboard ')) pending.clipboard.push(line)
  else if (line.startsWith('info profile_binding ')) pending.profiles.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 139 prefixclip ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const count = Object.keys(steps).length
if (count !== 34) fail('expected 34 prefix/clip steps, got ' + count)
const norm = 'PE_CLIP_SECRET_087 value'
const rawLen = norm.length
// C-x u / C-x C-r undo/redo inside code-prompt; mark exchange no mark no-op.
one(step(5).prompts, /kind=code-prompt .*text="" event=edit$/, 'C-x u undo in prompt')
one(step(7).prompts, /kind=code-prompt .*text="abc" event=edit$/, 'C-x C-r redo in prompt')
none(step(9).prompts, /event=(edit|cancel)/, 'C-x C-x no-mark no-op')
// C-c p profile binding runs globally from the prompt and cancels it;
// C-c ; remains a prompt-local structured no-op after reopening.
one(step(11).profiles, /^info profile_binding key="C-c p" command="toggle theme" source=key$/, 'C-c p profile binding applies in prompt')
one(step(11).commands, /^info host_command kind=execute command="toggle theme" source=key context=service ok=1 result=ok /, 'C-c p command executes in prompt')
one(step(11).prompts, /kind=code-prompt .*text="abc" event=cancel$/, 'C-c p cancels prompt before global command')
none(step(11).keys, /C-c p/, 'C-c p not key_empty')
one(step(12).prompts, /^info host_prompt active=1 kind=code-prompt .*text="abc" event=open$/, 'prompt reopened after global binding restores draft')
none(step(14).prompts, /event=(edit|cancel)/, 'C-c ; structured no-op')
// C-x z is unbound inside the prompt and does not leak or close it.
one(step(16).keys, /^info host_key_empty seq="C-x z" source=key context=service .*reason=no_command$/, 'C-x z swallowed')
none(step(17).prompts, /event=cancel/, 'prompt alive after C-x z (clear no-op on empty)')
none(step(16).events, /C-x z/, 'C-x z no service event')
// Quoted insert inserts the next key literally.
one(step(20).prompts, /kind=code-prompt .*text="clip " event=edit$/, 'C-q Space quoted')
one(step(22).prompts, /kind=code-prompt .*text="clip X" event=edit$/, 'C-q X quoted')
one(step(23).prompts, /kind=code-prompt .*text="clip X" event=cancel$/, 'quoted prompt cancel')
// open-file prompt prefix handling and cancel.
one(step(24).prompts, /^info host_prompt active=1 kind=open-file .*text="" event=open$/, 'open-file open')
one(step(28).prompts, /kind=open-file .*text="draft secret" event=cancel$/, 'open-file cancel')
none(step(27).events, /C-x z/, 'open-file C-x z no event')
// Clipboard paste normalization and log metadata/no secret leak.
one(step(30).prompts, /^info host_prompt active=1 kind=shell target= session= text="" event=open$/, 'shell prompt open')
one(step(31).pastes, new RegExp('^info host_prompt_paste kind=shell source=key origin=internal action=paste ok=1 bytes=' + rawLen + ' inserted=' + rawLen + ' truncated=0 cursor=' + rawLen + '$'), 'normalized paste log')
one(step(31).prompts, /kind=shell .*text="PE_CLIP_SECRET_087 value" event=edit$/, 'normalized paste prompt text')
one(step(33).prompts, /kind=shell .*text="secret-token-xyz" event=edit$/, 'shell secret typed')
one(step(34).prompts, /kind=shell .*text="secret-token-xyz" event=cancel$/, 'shell secret cancel')
// Prompt editing/prefix handling stayed host-local: only the initial focus
// script step sent a service request; no apply/key/type events.
const reqs = Object.values(steps).flatMap(s => s.reqs)
// Prompt-panel opening/closing syncs the service view inset (host-window
// view-inset metadata); no prompt key/edit content reaches the service.
const nonInset = reqs.filter(l => !/ op=view-inset /.test(l))
if (reqs.some(l => !/ op=(focus|view-inset) /.test(l)))
  fail('unexpected service requests during prompt editing: ' + JSON.stringify(reqs))
if (nonInset.length !== 1 || !/op=focus .*"view":"view-1"/.test(nonInset[0]))
  fail('prompt editing did not keep only focus+view-inset requests: ' + JSON.stringify(reqs))
const events = Object.values(steps).flatMap(s => s.events)
if (events.some(l => /event=\["(key|type)"|"apply"/.test(l)))
  fail('service key/apply/type event leaked from prompt: ' + events.join('\n'))
const profiles = Object.values(steps).flatMap(s => s.profiles)
if (profiles.length !== 1 || !/key="C-c p" command="toggle theme"/.test(profiles[0]))
  fail('unexpected profile bindings during prompt test: ' + profiles.join('\n'))
const clipboardLines = Object.values(steps).flatMap(s => s.clipboard)
const pasteLines = Object.values(steps).flatMap(s => s.pastes)
if (clipboardLines.some(l => l.includes('PE_CLIP_SECRET')) ||
    pasteLines.some(l => l.includes('PE_CLIP_SECRET')))
  fail('clipboard secret leaked into clipboard/paste logs')
if (Object.values(steps).some(s => s.errors.length))
  fail('prompt errors during prefix/clip test')
console.log('  pending prefix/clipboard normalization assertions PASS')
NODE
( cd "$PE_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$PE_DIR/work.after3"
cmp -s "$PE_DIR/work.before3" "$PE_DIR/work.after3" || {
  echo "test: 139 prompt edits/cancel mutated workspace" >&2
  diff -u "$PE_DIR/work.before3" "$PE_DIR/work.after3" >&2 || true
  exit 1
}
[ -f "$PE_DIR/state.json" ] || {
  echo "test: 139 window state file missing" >&2
  exit 1
}
[ "$(stat -c %a "$PE_DIR/state.json")" = 600 ] || {
  echo "test: 139 window state mode != 600" >&2
  exit 1
}
if grep -Fq 'PE_CLIP_SECRET' "$PE_DIR/state.json" ||
   grep -Fq 'draft secret' "$PE_DIR/state.json" ||
   grep -Fq 'secret-token-xyz' "$PE_DIR/state.json"; then
  echo "test: 139 prompt/clipboard text persisted to window state" >&2
  exit 1
fi
if grep -E '^info (clipboard|host_prompt_paste) ' "$PE_DIR/prefixclip.out" |
   grep -Fq 'PE_CLIP_SECRET'; then
  echo "test: 139 clipboard secret leaked into metadata logs" >&2
  exit 1
fi
check_ppm_ink "$PE_DIR/prefixclip.ppm" 800 400 100
if grep -Fq "$PE_TOKEN_VALUE" "$PE_DIR"/*.out "$PE_DIR"/*.err \
    "$PE_DIR"/svc.* 2>/dev/null; then
  echo "test: 139 capability token leaked into logs" >&2
  exit 1
fi
if grep -Fq "$PE_TOKEN_VALUE" "$PE_DIR/shell.ppm" "$PE_DIR/prefixclip.ppm" \
    2>/dev/null; then
  echo "test: 139 capability token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS prompt editor convenience bindings/history/prefix/clipboard/PPM/security under Weston"
