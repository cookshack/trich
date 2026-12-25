#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Electron keymap parity: C-x o open line + C-x d/C-x C-d open directory.
# Covers Go core C-x o/open line semantics through host key/command/A-x/script/
# profile/describe-key, editable-only routing (Dir/Code/prompt safe guards),
# selection/undo/redo/save, C-o pane next/split and pane next command intact,
# C-x d/C-x C-d open-dir prompt open/submit/cancel/validation/recents with no
# direct request before submit, C-x C-j parent reveal unchanged, `open dir`
# direct root command unbound, PPM ink and token/log non-leak.
OLD_DIR="$TMP/oline"
OLD_RUNTIME="$OLD_DIR/runtime"
OLD_WORK="$OLD_DIR/work"
OLD_SOCK="$OLD_RUNTIME/context.sock"
OLD_TOKEN="$OLD_RUNTIME/token"
OLD_CFG="$OLD_DIR/profile-config.json"
OLD_STEPS="$OLD_DIR/steps"
mkdir -p "$OLD_RUNTIME" "$OLD_WORK/sub" "$OLD_STEPS"
chmod 700 "$OLD_RUNTIME"
printf 'alpha beta\n' >"$OLD_WORK/a.txt"
printf 'hello world\n' >"$OLD_WORK/menu.txt"
printf 'ab\n' >"$OLD_WORK/prof.txt"
printf 'xy' >"$OLD_WORK/hook.txt"
printf 'hello world\n' >"$OLD_WORK/sel.txt"
printf 'one two\n' >"$OLD_WORK/redo.txt"
printf 'package sub\n' >"$OLD_WORK/sub/util.go"
cat >"$OLD_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"OpenLineDir","options":{},"commands":[],"bindings":[{"key":"C-c o","command":"open line"},{"key":"C-c d","command":"open directory"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$OLD_CFG"

"$GO_WRAPPER" --service socket --runtime-dir "$OLD_RUNTIME" \
  --work "$OLD_WORK" --context-id ctx-host-openline --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$OLD_DIR/svc.out" 2>"$OLD_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OLD_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: open-line service exited early" >&2
    cat "$OLD_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OLD_SOCK" ] || {
  echo "test: open-line context socket did not appear" >&2
  cat "$OLD_DIR/svc.err" >&2 || true
  exit 1
}
OLD_TOKEN_VALUE=$(cat "$OLD_TOKEN")

cat >"$OLD_DIR/script.txt" <<'EOF'
command list
open-file a.txt 1 1
describe-key open
describe-key key C-x o
describe-key open
describe-key key C-x d
describe-key open
describe-key key C-x C-d
describe-key open
describe-key key C-x C-j
describe-key open
describe-key key C-o
describe-key close
point 5
key C-x o
key C-x C-s
open-file menu.txt 1 1
point 5
key A-x
text open line
key Enter
key C-x C-s
open-file prof.txt 1 1
point 1
key C-c o
key C-c d
key Escape
key C-x C-s
open-file hook.txt 1 1
point 1
open-line
key C-x C-s
open-file sel.txt 1 1
point 0
key C-space
point 5
key C-x o
key C-x C-s
open-file redo.txt 1 1
point 3
key C-x o
key C-x u
key C-x r
key C-x C-s
open-file sub/util.go 1 1
key C-x C-j
key C-x C-j
key C-x d
key Escape
key C-x C-d
text sub
key Enter
key C-x d
text ..
key Enter
key C-x C-d
text a.txt
key Enter
key Escape
key C-x d
key C-r
key Escape
key C-x o
open-file a.txt 1 1
key C-x o
key C-o
key C-o
command run pane next
key C-x C-f
key C-x
key o
key Escape
focus ses_main
key C-x o
command run open directory
key Escape
command run open dir
describe-key open
describe-key key C-x o
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 55 "$BIN" --socket "$OLD_SOCK" --token-file "$OLD_TOKEN" \
  --role edit --work "$OLD_WORK" --profile-config "$OLD_CFG" \
  --exit-after-ready --script "$OLD_DIR/script.txt" \
  --ppm-step-dir "$OLD_STEPS" --ppm "$OLD_DIR/main.ppm" \
  --width 800 --height 400 >"$OLD_DIR/run.out" 2>"$OLD_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: open-line host exited $rc" >&2
  cat "$OLD_DIR/run.out" "$OLD_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$OLD_DIR/run.err" || {
  echo "test: open-line host missing ready stage" >&2
  cat "$OLD_DIR/run.err" >&2 || true
  exit 1
}
bad_old=$(grep 'script_step .*response_ok=0' "$OLD_DIR/run.out" | grep -v 'response_code=event_failed' || true)
if [ -n "$bad_old" ]; then
  echo "test: open-line host rejected a script action" >&2
  printf '%s\n' "$bad_old" >&2
  exit 1
fi
bad_sr=$(grep '^info service_response .*ok=0' "$OLD_DIR/run.out" | grep -v 'code=event_failed' || true)
if [ -n "$bad_sr" ]; then
  echo "test: open-line host saw failed service response" >&2
  printf '%s\n' "$bad_sr" >&2
  exit 1
fi

[ "$(cat "$OLD_WORK/a.txt")" = "$(printf 'alpha\n beta\n')" ] || {
  echo "test: open-line a.txt content mismatch" >&2
  cat "$OLD_WORK/a.txt" >&2 || true
  exit 1
}
[ "$(cat "$OLD_WORK/menu.txt")" = "$(printf 'hello\n world\n')" ] || {
  echo "test: open-line menu.txt A-x content mismatch" >&2
  cat "$OLD_WORK/menu.txt" >&2 || true
  exit 1
}
[ "$(cat "$OLD_WORK/prof.txt")" = "$(printf 'a\nb\n')" ] || {
  echo "test: open-line prof.txt profile content mismatch" >&2
  cat "$OLD_WORK/prof.txt" >&2 || true
  exit 1
}
[ "$(cat "$OLD_WORK/hook.txt")" = "$(printf 'x\ny')" ] || {
  echo "test: open-line hook.txt script content mismatch" >&2
  cat "$OLD_WORK/hook.txt" >&2 || true
  exit 1
}
[ "$(cat "$OLD_WORK/sel.txt")" = "$(printf '\n world\n')" ] || {
  echo "test: open-line sel.txt selection content mismatch" >&2
  cat "$OLD_WORK/sel.txt" >&2 || true
  exit 1
}
[ "$(cat "$OLD_WORK/redo.txt")" = "$(printf 'one\n two\n')" ] || {
  echo "test: open-line redo.txt undo/redo content mismatch" >&2
  cat "$OLD_WORK/redo.txt" >&2 || true
  exit 1
}

OLD_DIR="$OLD_DIR" OLD_WORK="$OLD_WORK" OLD_TOKEN_VALUE="$OLD_TOKEN_VALUE" node - "$OLD_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.OLD_WORK
const escWork = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const steps = []
let pending = blank()
function blank() {
  return {
    reqs: [], events: [], prompts: [], results: [], commands: [], list: [],
    describe: [], edits: [], keys: [], profiles: [], errors: [], cens: [],
    misc: []
  }
}
function fail(msg) { console.error('test: 114 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info describe_key ')) pending.describe.push(line)
  else if (line.startsWith('info edit_command ')) pending.edits.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keys.push(line)
  else if (line.startsWith('info profile_binding ')) pending.profiles.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.cens.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[1]) ] = { line, ...pending }
      pending = blank()
    }
  }
  else if (line.startsWith('info ')) pending.misc.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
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
function hasReq(n, re, desc) { one(step(n).reqs, re, desc) }
function noReq(n, re, desc) { none(step(n).reqs, re, desc) }

// Step 1: command registry metadata.
one(step(1).list, / host_command_list index=\d+ name="open line" key="C-x o" contexts=service description="[^"]+" modes=editable$/, 'command list open line')
one(step(1).list, / host_command_list index=\d+ name="open directory" key="C-x d" contexts=service description="[^"]+" modes=global$/, 'command list open directory')
one(step(1).list, / host_command_list index=\d+ name="open dir" key="" contexts=service description="Open workspace root Dir directly" modes=global$/, 'command list open dir direct')
one(step(1).list, / host_command_list index=\d+ name="pane next" key="" contexts=service description="Focus next pane" modes=global$/, 'command list pane next unbound')

// Steps 3..12: describe-key parity on editable.
one(step(4).describe, /^info describe_key key="C-x o" command="open line" desc="[^"]+" context="service" mode=editable found=1$/, 'describe-key C-x o')
one(step(6).describe, /^info describe_key key="C-x d" command="open directory" desc="[^"]+" context="service" mode=editable found=1$/, 'describe-key C-x d')
one(step(8).describe, /^info describe_key key="C-x C-d" command="open directory" desc="[^"]+" context="service" mode=editable found=1$/, 'describe-key C-x C-d alias')
one(step(10).describe, /^info describe_key key="C-x C-j" command="parent" desc="Open\/reveal parent Dir of current file" context="service" mode=editable found=1$/, 'describe-key C-x C-j parent')
one(step(12).describe, /^info describe_key key="C-o" command="pane next or split" desc="Focus next pane or split current pane" context="service" mode=editable found=1$/, 'describe-key C-o')

// Step 15: editable C-x o routes open line key event, does not switch pane.
one(step(15).events, /^info window_event .* event=\["key","C-x o"\]/, 'C-x o editable key event')
one(step(15).edits, /^info edit_command command="open line" source=key key=C-x o ok=1 response_ok=1 /, 'C-x o edit_command')
noReq(15, /op=(focus|pane) /, 'C-x o editable no pane/focus request')

// Step 21: A-x open line. Step 25: profile C-c o. Step 31: script hook.
one(step(21).commands, /^info host_command kind=execute command="open line" source=prompt context=service ok=1 result=ok /, 'A-x open line command')
one(step(21).events, /^info window_event .* event=\["command","open line"\]/, 'A-x open line event')
one(step(25).profiles, /^info profile_binding key="C-c o" command="open line" source=key$/, 'profile C-c o open line')
one(step(25).commands, /^info host_command kind=execute command="open line" source=key context=service ok=1 result=ok /, 'profile open line command')
one(step(25).events, /^info window_event .* event=\["command","open line"\]/, 'profile open line event')
one(step(26).profiles, /^info profile_binding key="C-c d" command="open directory" source=key$/, 'profile C-c d open directory')
one(step(26).prompts, /^info host_prompt active=1 kind=open-dir .* event=open$/, 'profile C-c d opens open-dir prompt')
noReq(26, /op=open-dir /, 'profile C-c d no direct request')
one(step(27).prompts, /^info host_prompt active=1 kind=open-dir .* event=cancel$/, 'profile C-c d Escape cancel')
one(step(31).edits, /^info edit_command command="open line" source=script .*ok=1 response_ok=1 /, 'script open-line hook')
one(step(31).events, /^info window_event .* event=\["command","open line"\]/, 'script open-line event')

// Step 37 selection open line; step 43 redo.
one(step(37).events, /^info window_event .* event=\["key","C-x o"\]/, 'selection C-x o event')
one(step(37).edits, /^info edit_command command="open line" source=key key=C-x o ok=1 response_ok=1 /, 'selection C-x o edit_command')
one(step(43).events, /^info window_event .* event=\["key","C-x r"\]/, 'redo key event')

// Step 46: C-x C-j editable combined reveal unchanged.
hasReq(46, new RegExp('op=open-dir .*fields="path":"' + escWork + '/sub","replace":true,"reveal":"' + escWork + '/sub/util\\.go"'), 'C-x C-j editable reveal')
one([ step(46).line ], new RegExp('active_kind=listing active_title="Dir ' + escWork + '/sub"'), 'C-x C-j opens Dir sub')
noReq(46, /op=dir .*"action":"reveal"/, 'C-x C-j no redundant reveal')
// Step 47: C-x C-j Dir parent.
hasReq(47, new RegExp('op=open-dir .*fields="path":"' + escWork + '","replace":true,"reveal":"' + escWork + '/sub"'), 'C-x C-j Dir parent reveal')

// Steps 48/49: C-x d opens prompt, cancel no request.
one(step(48).prompts, /^info host_prompt active=1 kind=open-dir .* event=open$/, 'C-x d opens prompt')
noReq(48, /op=open-dir /, 'C-x d prompt no request before submit')
one(step(49).prompts, /^info host_prompt active=1 kind=open-dir .* event=cancel$/, 'C-x d Escape cancel')
noReq(49, /op=open-dir /, 'C-x d cancel no request')

// Steps 50..52: C-x C-d prompt submit.
one(step(50).prompts, /^info host_prompt active=1 kind=open-dir .* event=open$/, 'C-x C-d opens prompt')
noReq(50, /op=open-dir /, 'C-x C-d prompt no request before submit')
hasReq(52, /op=open-dir .*fields="path":"sub","replace":true/, 'C-x C-d submit request')
one(step(52).results, /^info host_prompt_result kind=open-dir action=submit path="sub" ok=1 response_ok=1 code=$/, 'C-x C-d submit result')
one([ step(52).line ], new RegExp('active_kind=listing active_title="Dir ' + escWork + '/sub"'), 'C-x C-d submit opens Dir sub')

// Steps 53..55: C-x d prompt submit root.
one(step(53).prompts, /^info host_prompt active=1 kind=open-dir .* event=open$/, 'C-x d opens prompt again')
noReq(53, /op=open-dir /, 'C-x d second prompt no request')
hasReq(55, /op=open-dir .*fields="path":"\.\.","replace":true/, 'C-x d submit root request')
one(step(55).results, /^info host_prompt_result kind=open-dir action=submit path="\.\." ok=1 response_ok=1 code=$/, 'C-x d submit result')
one([ step(55).line ], new RegExp('active_kind=listing active_title="Dir ' + escWork + '"'), 'C-x d submit opens work root')

// Steps 56..59: non-directory target is attempted through the service.
one(step(56).prompts, /^info host_prompt active=1 kind=open-dir .* event=open$/, 'C-x C-d invalid prompt')
one(step(57).prompts, /^info host_prompt active=1 kind=open-dir .*text="a\.txt" event=edit$/, 'open-dir a.txt text')
hasReq(58, /op=open-dir .*fields="path":"a\.txt","replace":true/, 'open-dir non-directory attempt req')
one(step(58).results, /^info host_prompt_result kind=open-dir action=submit path="a\.txt" ok=1 response_ok=0 code=event_failed$/, 'open-dir non-directory OS error')
none(step(58).errors, /not_a_directory/, 'open-dir no local not-directory block')
none(step(59).prompts, /active=1 kind=open-dir/, 'open-dir cleared after submit')
noReq(59, /op=open-dir /, 'open-dir invalid Escape no request')

// Steps 60..62: recents cycle uses existing open-dir recents.
one(step(61).cens, /^info host_prompt_recent kind=open-dir action=next index=0 count=2 path="[^"]*" event=key$/, 'open-dir recent root')
one(step(62).prompts, /^info host_prompt active=1 kind=open-dir .* event=cancel$/, 'open-dir recent Escape cancel')
noReq(62, /op=open-dir /, 'open-dir recent cancel no request')

// Step 63/74: non-editable C-x o deterministic safe no-op (no pane/focus/event).
for (const n of [ 63, 74 ]) {
  one(step(n).edits, /^info edit_command command="open line" source=key key=C-x o ok=0 reason=not_editable no_mutation=1$/, 'non-editable C-x o guard step ' + n)
  none(step(n).events, /event=\["key","C-x o"\]/, 'non-editable C-x o no key event step ' + n)
  noReq(n, /op=(focus|pane) /, 'non-editable C-x o no pane/focus step ' + n)
}

// Steps 65..68: C-o pane split/next and pane next command intact.
one(step(65).edits, /^info edit_command command="open line" source=key key=C-x o ok=1 response_ok=1 /, 'C-x o after reopen editable')
noReq(65, /op=(focus|pane) /, 'C-x o after reopen no pane focus')
one(step(66).commands, /^info host_command kind=execute command="pane next or split" source=key context=service ok=1 result=ok /, 'C-o split command')
hasReq(66, /op=pane .*fields="action":"split","orientation":"horizontal"$/, 'C-o split request')
one(step(66).misc, /^info host_pane_next_or_split command="pane next or split" branch=split panes_before=1 panes=2 ok=1 response_ok=1 result=ok .* source=key$/, 'C-o split branch')
one(step(67).commands, /^info host_command kind=execute command="pane next or split" source=key context=service ok=1 result=ok /, 'C-o next command')
hasReq(67, /op=focus .*fields="pane":"pane-/, 'C-o next focus request')
one(step(67).misc, /^info host_pane_next_or_split command="pane next or split" branch=next panes_before=2 panes=2 ok=1 response_ok=1 result=ok .* source=key$/, 'C-o next branch')
one(step(68).commands, /^info host_command kind=execute command="pane next" source=direct context=service ok=1 result=ok /, 'pane next command preserved')
hasReq(68, /op=focus .*fields="pane":"pane-/, 'pane next command focus')

// Steps 69..72: prompt/pending prefix handling is not swallowed.
one(step(69).prompts, /^info host_prompt active=1 kind=open-file .* event=open$/, 'prompt open-file for pending check')
one(step(71).keys, /^info host_key_empty seq="C-x o" source=key context=service .* reason=no_command$/, 'prompt C-x o unbound')
none(step(71).edits, /^info edit_command /, 'prompt C-x o no edit command')
none(step(71).events, /C-x o/, 'prompt C-x o no event')
one(step(72).prompts, /^info host_prompt active=1 kind=open-file .* event=cancel$/, 'prompt still active then Escape cancels')

// Steps 75..76: command run open directory prompt; 77 open dir direct root.
one(step(75).commands, /^info host_command kind=execute command="open directory" source=direct context=service ok=1 result=ok /, 'command run open directory')
one(step(75).prompts, /^info host_prompt active=1 kind=open-dir .* event=open$/, 'command open directory opens prompt')
noReq(75, /op=open-dir /, 'command open directory no direct request')
one(step(76).prompts, /^info host_prompt active=1 kind=open-dir .* event=cancel$/, 'command open directory Escape cancel')
hasReq(77, new RegExp('op=open-dir .*fields="path":"' + escWork + '","replace":true$'), 'open dir direct root absolute preserved')

// End: describe-key on Dir surface reports C-x o unbound (step 79).
one(step(79).describe, /^info describe_key key="C-x o" command="" desc="" context="service" mode=dir found=0$/, 'describe C-x o unbound on Dir')

// Token must not appear in logs/workspace.
const tok = process.env.OLD_TOKEN_VALUE
if (tok) {
  const dir = process.env.OLD_DIR
  for (const f of fs.readdirSync(dir)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (fs.readFileSync(dir + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
  for (const f of [ 'a.txt', 'menu.txt', 'prof.txt', 'hook.txt', 'sel.txt', 'redo.txt', 'sub/util.go' ]) {
    if (fs.readFileSync(dir + '/work/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
NODE

check_ppm_ink "$OLD_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$OLD_STEPS/step-21.ppm" 800 400 100
check_ppm_ink "$OLD_STEPS/step-48.ppm" 800 400 100
check_ppm_ink "$OLD_DIR/main.ppm" 800 400 100
if grep -Fq "$OLD_TOKEN_VALUE" "$OLD_DIR"/svc.* 2>/dev/null; then
  echo "test: open-line capability token leaked in service logs" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: open-line context died after host detach" >&2
  exit 1
}
cat >"$OLD_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$OLD_SOCK" --token-file "$OLD_TOKEN" --role command \
  --session ses_openline_quit <"$OLD_DIR/quit.jsonl" \
  >"$OLD_DIR/quit.out" 2>"$OLD_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: open-line service quit rc=$rc" >&2
  exit 1
}
[ ! -e "$OLD_SOCK" ] && [ ! -e "$OLD_TOKEN" ] || {
  echo "test: open-line service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS open line C-x o + open directory C-x d/C-x C-d host parity"
