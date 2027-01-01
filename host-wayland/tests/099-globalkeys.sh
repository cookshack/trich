#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- global key routing, C-o, A-g and goto-line ----------------
GK_DIR="$TMP/globalkeys"
GK_RUNTIME="$GK_DIR/runtime"
GK_WORK="$GK_DIR/work"
GK_HOME="$GK_DIR/home"
GK_SOCK="$GK_RUNTIME/context.sock"
GK_TOKEN="$GK_RUNTIME/token"
mkdir -p "$GK_RUNTIME" "$GK_WORK/host-wayland" "$GK_HOME/sub"
chmod 700 "$GK_RUNTIME"
printf 'alpha\n' >"$GK_WORK/a.txt"
printf 'beta\n' >"$GK_WORK/b.txt"
printf 'one\ntwo\nthree\n' >"$GK_WORK/lines.txt"
i=0
: >"$GK_WORK/long.txt"
while [ "$i" -lt 100 ]; do
  printf 'line %03d\n' "$i" >>"$GK_WORK/long.txt"
  i=$((i + 1))
done
printf 'one\ntarget line\n' >"$GK_WORK/defs.txt"
cat >"$GK_WORK/TAGS.mjs" <<'EOT'
export let tags = [
{"_type": "tag", "name": "one", "path": "defs.txt", "pattern": "/^one$/", "kind": "function"},
]
EOT
printf 'home\n' >"$GK_HOME/homefile.txt"
printf 'nested\n' >"$GK_HOME/sub/nested.txt"
cat >"$GK_DIR/profile.json" <<EOF
{"schema":"trich-init/v1","profile":"GlobalKeys","options":{},"commands":[{"name":"go src","kind":"go","key":"A-g s","description":"Open source file","path":"lines.txt","resolved_path":"$GK_WORK/lines.txt","place":false},{"name":"go review","kind":"go","key":"A-g r","description":"Open review file","path":"b.txt","resolved_path":"$GK_WORK/b.txt","place":false}],"bindings":[{"key":"C-c p","command":"pane next or split"},{"key":"C-c l","command":"goto line"}],"places":[],"roots":[],"warnings":[]}
EOF
HOME="$GK_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$GK_RUNTIME" \
  --work "$GK_WORK" --context-id ctx-host-globalkeys --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$GK_DIR/svc.out" 2>"$GK_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$GK_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$GK_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$GK_SOCK" ] || { cat "$GK_DIR/svc.err" >&2; exit 1; }
GK_TOKEN_VALUE=$(cat "$GK_TOKEN")

cat >"$GK_DIR/run-a.txt" <<EOF
open-file lines.txt 1 1
command list
command run options
key A-g
key l
text abc
key Enter
keys C-a C-k
text 2
key Enter
key A-g
key l
text 99
key Enter
key A-g
key l
text 0
key Enter
key A-g
key l
key Escape
key A-g
key l
key C-g
key A-g
key d
key A-g
key e
key A-g
key x
key A-g
key h
key A-g
key l
open-file $GK_WORK/lines.txt 1 1
key C-o
key C-o
command run pane next or split
describe-key open
describe-key key C-o
describe-key open
describe-key key A-g l
open-file lines.txt 1 1
key C-c l
key Escape
key C-c p
key C-x
key z
open-file long.txt 1 1
key A-g
key l
text 50
key Enter
key A-g
key s
key A-g
key r
describe-key open
describe-key key A-g s
describe-key open
describe-key key A-g r
describe-key open
describe-key key A-$
describe-key close
open-file lines.txt 1 1
key A-$
EOF
set +e
HOME="$GK_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$GK_SOCK" --token-file "$GK_TOKEN" --role edit \
  --work "$GK_WORK" --profile-config "$GK_DIR/profile.json" \
  --exit-after-ready --script "$GK_DIR/run-a.txt" \
  --width 800 --height 400 >"$GK_DIR/run-a.out" 2>"$GK_DIR/run-a.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: global keys run A host rc=$rc" >&2
  cat "$GK_DIR/run-a.out" "$GK_DIR/run-a.err" >&2 || true
  exit 1
}
node - "$GK_DIR/run-a.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: globalkeys A ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, logs: pending }
      pending = []
    }
  }
  else if (line.startsWith('info ') || line.startsWith('key source='))
    pending.push(line)
}
function step(n) {
  if (!steps[ n ]) fail('missing step ' + n)
  return steps[ n ]
}
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-18)))
}
function none(n, re, desc) {
  if (step(n).logs.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => re.test(l))))
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[ 1 ]) : -1
}
for (const [ name, key, desc ] of [
  [ 'pane next or split', 'C-o', 'Focus next pane or split current pane' ],
  [ 'goto trich', 'A-g e', 'Open the Trich checkout directory' ],
  [ 'goto definition', 'A-g d', 'Jump to definition at point' ],
  [ 'goto home', 'A-g h', 'Open home directory' ],
  [ 'goto line', 'A-g l', 'Jump to a line number' ],
  [ 'universal argument', 'C-u', 'Prefix next command with universal argument, C-u = 4' ],
  [ 'spell check word', '', 'Check spelling of a word' ],
  [ 'spell check word at click', '', 'Check spelling of the word at the click/point position (context-menu fallback)' ],
  [ 'spell check word at point', 'A-$', 'Check spelling of the word at point' ]
]) {
  const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(2, new RegExp(' host_command_list .* name="' + esc(name) + '" key="' + esc(key) + '" contexts=service,core description="' + esc(desc) + '" modes=global$'), 'command list ' + name)
}
has(5, /^info options_close action=close .* source=key$/, 'A-g l closes Options')
has(5, /^info host_command kind=execute command="goto line" source=key context=service ok=1 result=ok /, 'A-g l registry dispatch')
has(5, /^info host_goto command="goto line" target=line key="A-g l" action=prompt ok=1 context=service mode=editable source=key$/, 'A-g l prompt open')
has(5, /^info host_prompt active=1 kind=goto-line .* event=open$/, 'goto-line prompt log')
has(5, /^info host_prompt_band active=1 kind=goto-line inline=1 pane=/,'goto-line inline pane band')
none(5, /^info host_status text="goto line:/, 'goto-line not duplicated in top bar')
none(5, /Enter jump|Esc cancel|Host prompt \[goto-line\]/, 'goto-line no key legend')
has(5, /^info window_request .* op=bury base_seq=.* fields=$/, 'A-g l buries focused builtin to return underlying editable')
none(5, /^info window_event /, 'A-g l prompt no apply mutation')
has(7, /^info host_prompt_error kind=goto-line target= reason=invalid_line$/, 'goto-line invalid input')
none(7, /^info window_(request|event) /, 'goto-line invalid no mutation')
none(7, /host_goto_line /, 'goto-line invalid no jump')
if (seq(7) !== seq(5)) fail('goto-line invalid changed seq')
has(10, /^info host_goto_line action=jump line=2 col=1 offset=4 ok=1 response_ok=1 context=service source=prompt$/, 'goto-line 2 jump')
has(10, /^info window_event .* event=\["command","set-point","4"\]/, 'goto-line 2 set-point')
has(14, /^info host_goto_line action=jump line=4 col=1 offset=14 ok=1 response_ok=1 context=service source=prompt$/, 'goto-line clamp last')
has(14, /^info window_event .* event=\["command","set-point","14"\]/, 'goto-line clamp last set-point')
has(18, /^info host_goto_line action=jump line=1 col=1 offset=0 ok=1 response_ok=1 context=service source=prompt$/, 'goto-line clamp first')
has(18, /^info window_event .* event=\["command","set-point","0"\]/, 'goto-line clamp first set-point')
has(21, /^info host_prompt active=1 kind=goto-line .* event=cancel$/, 'goto-line Escape cancel')
none(21, /^info window_(request|event) /, 'goto-line Escape no mutation')
if (seq(21) !== seq(18)) fail('goto-line Escape changed seq')
has(24, /^info host_prompt active=1 kind=goto-line .* event=cancel$/, 'goto-line C-g cancel')
none(24, /^info window_(request|event) /, 'goto-line C-g no mutation')
if (seq(24) !== seq(18)) fail('goto-line C-g changed seq')
has(26, /^info host_goto command="goto definition" target=definition key="A-g d" ok=1 result=ok word="one" path="defs.txt" line=1 col=1 context=service mode=editable source=key$/, 'goto definition success')
has(26, /^info host_goto_definition command="goto definition" target=definition key="A-g d" word="one" path="defs.txt" line=1 col=1 ok=1 response_ok=1 result=ok context=service mode=editable source=key$/, 'goto definition additive log')
has(26, /^info window_request .* op=goto-definition /, 'goto definition request')
has(26, / active_title="defs.txt" /, 'goto definition opened buffer')
if (seq(26) <= seq(24)) fail('goto definition did not bump seq')
has(28, /^info host_goto command="goto trich" target=trich key="A-g e" path="\/.*" ok=1 response_ok=1 result=ok context=service mode=editable source=key$/, 'goto trich outside success')
has(28, /^info window_request .* op=open-dir .* fields="path":"\/.*","replace":true$/, 'goto trich outside open-dir')
has(28, / active_kind=listing /, 'goto trich outside active Dir')
if (seq(28) <= seq(26)) fail('goto trich outside did not bump seq')
has(30, /^info host_key_empty seq="A-g x" source=key context=service .* reason=no_command$/, 'A-g unknown shrug')
has(30, /^info host_shrug source=key seq="A-g x" context=service .*status=/, 'A-g unknown shrug status')
none(30, /^info window_(request|event) /, 'A-g unknown no mutation')
if (seq(30) !== seq(28)) fail('A-g unknown changed seq')
has(32, /^info host_goto command="goto home" target=home key="A-g h" path="~" ok=1 response_ok=1 result=ok files=2 context=service mode=dir source=key$/, 'goto home success')
has(32, /^info window_request .* op=goto-home .* fields="replace":true$/, 'goto home service op')
has(32, / active_kind=listing active_title="Dir ~" /, 'goto home active Dir')
has(34, /^info host_goto command="goto line" target=line key="A-g l" ok=0 result=noop reason=not_editable context=service mode=dir source=key$/, 'goto line Dir noop')
has(34, /^info host_yell .* text="goto line: not editable"/, 'goto line Dir yell')
none(34, /^info host_prompt .*kind=goto-line .* event=open$/, 'goto line Dir no prompt')
none(34, /^info window_(request|event) /, 'goto line Dir no mutation')
if (seq(34) !== seq(32)) fail('goto line Dir changed seq')
has(36, /^info host_command kind=execute command="pane next or split" source=key context=service ok=1 result=ok /, 'C-o registry dispatch')
has(36, /^info host_pane_next_or_split command="pane next or split" branch=split panes_before=1 panes=2 ok=1 response_ok=1 result=ok context=service mode=editable source=key$/, 'C-o split branch')
has(36, /^info window_request .* op=pane .* fields="action":"split","orientation":"horizontal"$/, 'C-o split request')
has(36, / panes=2 /, 'C-o split panes')
has(37, /^info host_pane_next_or_split command="pane next or split" branch=next panes_before=2 panes=2 ok=1 response_ok=1 result=ok context=service mode=editable source=key$/, 'C-o next branch')
has(37, /^info window_request .* op=focus .* fields="pane":"pane-/, 'C-o focus request')
has(38, /^info host_command kind=execute command="pane next or split" source=direct context=service ok=1 result=ok /, 'direct pane command')
has(38, /^info host_pane_next_or_split command="pane next or split" branch=next panes_before=2 panes=2 .* source=direct$/, 'direct pane next')
has(38, /^info window_request .* op=focus /, 'direct pane focus request')
has(40, /^info describe_key key="C-o" command="pane next or split" desc="Focus next pane or split current pane" context="service" mode=\w+ found=1$/, 'describe-key C-o')
has(42, /^info describe_key key="A-g l" command="goto line" desc="Jump to a line number" context="service" mode=\w+ found=1$/, 'describe-key A-g l')
has(44, /^info profile_binding key="C-c l" command="goto line" source=key$/, 'profile goto line')
has(44, /^info host_command kind=execute command="goto line" source=key context=service ok=1 result=ok /, 'profile goto line registry')
has(44, /^info host_goto command="goto line" target=line key="A-g l" action=prompt ok=1 context=service mode=editable source=key$/, 'profile goto line prompt')
has(44, /^info host_prompt active=1 kind=goto-line .* event=open$/, 'profile goto line prompt open')
has(45, /^info host_prompt active=1 kind=goto-line .* event=cancel$/, 'profile goto line cancel')
if (seq(45) !== seq(44)) fail('profile goto line cancel changed seq')
has(46, /^info profile_binding key="C-c p" command="pane next or split" source=key$/, 'profile pane split')
has(46, /^info host_command kind=execute command="pane next or split" source=key context=service ok=1 result=ok /, 'profile pane registry')
has(46, /^info host_pane_next_or_split command="pane next or split" branch=next .* source=key$/, 'profile pane next')
has(46, /^info window_request .* op=focus /, 'profile pane focus')
has(48, /^info host_key_empty seq="C-x z" source=key context=service .* reason=no_command$/, 'prefixed unbound shrug')
has(48, /^info host_shrug source=key seq="C-x z" context=service .*status=/, 'prefixed unbound shrug status')
none(48, /^info window_(request|event) /, 'prefixed unbound no mutation')
if (seq(48) !== seq(46)) fail('prefixed unbound changed seq')
has(53, /^info host_goto_line action=jump line=50 col=1 offset=/, 'goto-line 50 jump')
has(53, /^info host_recenter source=goto-line seq=A-g l mode=editable editable=1 line=49 .*moved=1 /, 'goto-line centers target line')
has(53, /^info window_request .* op=view-scroll .*fields="pane":"pane-.*"y":/, 'goto-line center view-scroll')
// 54-61: owner profile/init A-g s / A-g r bindings win over defaults (todo 115:
// the defaults were removed; workspace symbols/find references are unbound).
has(54, /^info pending_sequence action=show seq="A-g" context=service reason=prefix$/, 'pending A-g prefix show')
has(55, /^info profile_binding key="A-g s" command="go src" source=key$/, 'profile A-g s owner command')
has(55, /^info host_command kind=execute command="go src" source=key context=service ok=1 result=ok /, 'profile A-g s registry dispatch')
has(55, /^info host_profile_command name="go src" kind=go action=open-file target="lines\.txt" ok=1$/, 'profile A-g s go src action')
has(55, /^info window_request .* op=open-file .*"path":"lines\.txt","line":1,"col":1,"replace":true/, 'profile A-g s open-file request')
none(55, /^info host_workspace_symbol action=open /, 'profile A-g s must not hit workspace symbols')
none(55, /^info host_prompt active=1 kind=workspace-symbol/, 'profile A-g s must not open symbol prompt')
has(56, /^info pending_sequence action=show seq="A-g" context=service reason=prefix$/, 'pending A-g prefix show 2')
has(57, /^info profile_binding key="A-g r" command="go review" source=key$/, 'profile A-g r owner command')
has(57, /^info host_command kind=execute command="go review" source=key context=service ok=1 result=ok /, 'profile A-g r registry dispatch')
has(57, /^info host_profile_command name="go review" kind=go action=open-file target="b\.txt" ok=1$/, 'profile A-g r go review action')
has(57, /^info window_request .* op=open-file .*"path":"b\.txt","line":1,"col":1,"replace":true/, 'profile A-g r open-file request')
none(57, /^info host_references action=open /, 'profile A-g r must not hit find references')
has(59, /^info describe_key key="A-g s" command="go src" desc="Open source file" context="service" mode=\w+ found=1$/, 'describe-key A-g s owner profile command')
has(61, /^info describe_key key="A-g r" command="go review" desc="Open review file" context="service" mode=\w+ found=1$/, 'describe-key A-g r owner profile command')
has(63, /^info describe_key key="A-\$" command="spell check word at point" desc="Check spelling of the word at point" context="service" mode=\w+ found=1$/, 'describe-key A-$')
has(66, /^info host_command kind=execute command="spell check word at point" source=key context=service ok=1 result=ok /, 'A-$ spell key dispatch')
has(66, /^info spell_check mode=at-point .* no_raw_word=1 source=key$/, 'A-$ spell_check log')
console.log('  globalkeys A goto-line/A-g/C-o/profile/describe assertions PASS')
NODE

cat >"$GK_DIR/run-b.txt" <<'EOF'
open-file a.txt 1 1
open-file lines.txt 1 1
key C-x
key C-f
key C-h
key k
key Escape
key C-x
key C-f
key C-h
key b
key q
open-file lines.txt 1 1
key C-x
key C-f
key C-x
key C-b
open-file lines.txt 1 1
key C-x
key C-f
key C-x
key C-j
open-file lines.txt 1 1
key A-x
key C-o
open-file lines.txt 1 1
key A-x
key A-g
key l
key Escape
open-dir .
key C-h
key k
key q
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$GK_SOCK" --token-file "$GK_TOKEN" --role edit \
  --work "$GK_WORK" --exit-after-ready --script "$GK_DIR/run-b.txt" \
  --width 800 --height 400 >"$GK_DIR/run-b.out" 2>"$GK_DIR/run-b.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: global keys run B host rc=$rc" >&2
  cat "$GK_DIR/run-b.out" "$GK_DIR/run-b.err" >&2 || true
  exit 1
}
GK_WORK="$GK_WORK" node - "$GK_DIR/run-b.out" <<'NODE'
const fs = require('fs')
const work = process.env.GK_WORK
const escWork = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: globalkeys B ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, logs: pending }
      pending = []
    }
  }
  else if (line.startsWith('info ') || line.startsWith('key source='))
    pending.push(line)
}
function step(n) {
  if (!steps[ n ]) fail('missing step ' + n)
  return steps[ n ]
}
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-20)))
}
function none(n, re, desc) {
  if (step(n).logs.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => re.test(l))))
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[ 1 ]) : -1
}
has(4, /^info host_prompt active=1 kind=open-file .* event=open$/, 'prompt open-file open')
has(3, /^info host_status text="status: lines\.txt.*  C-x" theme=dark$/, 'pending C-x shown in top bar')
has(3, /^info pending_sequence action=show seq="C-x" context=service reason=prefix$/, 'pending C-x show log')
has(4, /^info host_status text="Host prompt \[open-file\]: /, 'C-x C-f prompt owns top bar')
none(4, /host_status text="[^"]*  C-x"/, 'resolved C-x C-f clears pending display')
has(4, /^info pending_sequence action=clear seq="C-x" context=service reason=resolved$/, 'pending C-x clear log')
has(5, /^info host_status text="Host prompt \[open-file\]: /, 'prompt remains open during C-h prefix')
has(5, /^info pending_sequence action=show seq="C-h" context=service reason=prefix$/, 'pending C-h show log under prompt')
none(5, /host_status text="[^"]*  C-h"/, 'prompt precedence hides pending C-h')
has(6, /^info host_prompt active=1 kind=open-file .* event=cancel$/, 'prompt C-h k cancels open-file')
has(6, /^info host_prompt active=1 kind=describe-key .* event=open$/, 'prompt C-h k opens describe-key')
has(6, /^info pending_sequence action=clear seq="C-h" context=service reason=resolved$/, 'pending C-h clear log')
none(6, /host_status text="[^"]*  C-h"/, 'C-h k clears pending display')
has(7, /^info host_prompt active=1 kind=describe-key .* event=cancel$/, 'describe-key Escape cancel')
has(9, /^info host_prompt active=1 kind=open-file .* event=open$/, 'prompt open-file reopen')
has(11, /^info host_prompt active=1 kind=open-file .* event=cancel$/, 'prompt C-h b cancels open-file')
has(11, /^info describe_buffer_open ok=1 active=1 .* source=key$/, 'prompt C-h b describe buffer')
has(12, /^info describe_buffer_close action=bury .* source=key$/, 'describe q bury close')
has(15, /^info host_prompt active=1 kind=open-file .* event=open$/, 'prompt before C-x C-b')
none(17, /^info host_prompt .* event=cancel$/, 'prompt C-x C-b preserves buffer-owned prompt')
has(17, /^info host_bury action=bury source=key ok=1 result=ok /, 'prompt C-x C-b bury')
has(20, /^info host_prompt active=1 kind=open-file .* event=open$/, 'prompt before C-x C-j')
none(22, /^info host_prompt .* event=cancel$/, 'prompt C-x C-j preserves buffer-owned prompt')
has(22, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + escWork + '","replace":true,"reveal":"' + escWork + '/lines\\.txt"$'), 'prompt C-x C-j parent reveal')
has(24, /^info host_prompt active=1 kind=execute .* event=open$/, 'execute prompt open')
has(25, /^info host_prompt active=1 kind=execute .* event=cancel$/, 'prompt C-o cancel')
has(25, /^info host_command kind=execute command="pane next or split" source=key context=service ok=1 result=ok /, 'prompt C-o registry')
has(25, /^info host_pane_next_or_split command="pane next or split" branch=(split|next) .* ok=1 response_ok=1 result=ok .* source=key$/, 'prompt C-o action')
has(27, /^info host_prompt active=1 kind=execute .* event=open$/, 'execute prompt reopen')
has(29, /^info host_prompt active=1 kind=execute .* event=cancel$/, 'prompt A-g l cancel execute')
has(29, /^info host_command kind=execute command="goto line" source=key context=service ok=1 result=ok /, 'prompt A-g l registry')
has(29, /^info host_goto command="goto line" target=line key="A-g l" action=prompt ok=1 context=service mode=\w+ source=key$/, 'prompt A-g l action')
has(29, /^info host_prompt active=1 kind=goto-line .* event=open$/, 'prompt A-g l opens goto-line')
has(30, /^info host_prompt active=1 kind=goto-line .* event=cancel$/, 'prompt A-g l Escape')
has(33, /^info host_prompt active=1 kind=describe-key .* event=open$/, 'Dir C-h k describe prompt')
has(34, /^info describe_key key="q" command="bury" desc="Bury current buffer and switch to next" context="service" mode=dir found=1$/, 'Dir describe q')
console.log('  globalkeys B prompt/overlay/global routing assertions PASS')
NODE

# Goto trich resolves the checkout/app directory and opens it (inside or outside workspace).
cp "$REAL_HOST" "$GK_WORK/host-wayland/trich-host"
cat >"$GK_DIR/run-c.txt" <<'EOF'
open-file a.txt 1 1
key A-g
key e
EOF
set +e
(cd "$GK_WORK" && XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 \
  "$GK_WORK/host-wayland/trich-host" \
  --socket "$GK_SOCK" --token-file "$GK_TOKEN" --role edit \
  --exit-after-ready --script "$GK_DIR/run-c.txt" \
  --width 800 --height 400) >"$GK_DIR/run-c.out" 2>"$GK_DIR/run-c.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: global keys run C host rc=$rc" >&2
  cat "$GK_DIR/run-c.out" "$GK_DIR/run-c.err" >&2 || true
  exit 1
}
GK_WORK="$GK_WORK" node - "$GK_DIR/run-c.out" <<'NODE'
const fs = require('fs')
const work = process.env.GK_WORK
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: globalkeys C ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, logs: pending }
      pending = []
    }
  }
  else if (line.startsWith('info ') || line.startsWith('key source='))
    pending.push(line)
}
function step(n) {
  if (!steps[ n ]) fail('missing step ' + n)
  return steps[ n ]
}
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-18)))
}
const realWork = fs.realpathSync(work)
const escRealWork = realWork.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
has(3, new RegExp('^info host_goto command="goto trich" target=trich key="A-g e" path="' + escRealWork + '" ok=1 response_ok=1 result=ok context=service mode=editable source=key$'), 'goto trich success absolute resolved app dir')
has(3, new RegExp('^info window_request .* op=open-dir .* fields="path":"' + escRealWork + '","replace":true$'), 'goto trich open-dir absolute path')
has(3, new RegExp(' active_kind=listing active_title="Dir ' + escRealWork + '" '), 'goto trich active Dir')
if (lines.some(l => l.includes('/hometest') && l.startsWith('info host_goto')))
  fail('goto home leaked absolute path')
console.log('  globalkeys C goto trich workspace success assertions PASS')
NODE

cat >"$GK_DIR/run-d.txt" <<EOF
open-dir .
key A-g
key h
key Down
key Up
key Return
open-file $GK_WORK/lines.txt 2 1
key A-g
key d
open-dir .
key A-g
key d
EOF
set +e
HOME="$GK_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$GK_SOCK" --token-file "$GK_TOKEN" --role edit \
  --work "$GK_WORK" --exit-after-ready --script "$GK_DIR/run-d.txt" \
  --width 800 --height 400 >"$GK_DIR/run-d.out" 2>"$GK_DIR/run-d.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: global keys run D host rc=$rc" >&2
  cat "$GK_DIR/run-d.out" "$GK_DIR/run-d.err" >&2 || true
  exit 1
}
GK_WORK="$GK_WORK" GK_HOME="$GK_HOME" node - "$GK_DIR/run-d.out" <<'NODE'
const fs = require('fs')
const work = process.env.GK_WORK
const home = fs.realpathSync(process.env.GK_HOME)
const escWork = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const escHome = home.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: globalkeys D ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, logs: pending }
      pending = []
    }
  }
  else if (line.startsWith('info ') || line.startsWith('key source='))
    pending.push(line)
}
function step(n) {
  if (!steps[ n ]) fail('missing step ' + n)
  return steps[ n ]
}
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-20)))
}
function none(n, re, desc) {
  if (step(n).logs.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => re.test(l))))
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[ 1 ]) : -1
}
has(1, new RegExp(' active_title="Dir ' + escWork + '" '), 'open-dir workspace root')
has(3, /^info host_goto command="goto home" target=home key="A-g h" path="~" ok=1 response_ok=1 result=ok files=2 context=service mode=dir source=key$/, 'goto home from Dir context')
has(3, / active_kind=listing active_title="Dir ~" /, 'goto home Dir active')
has(6, new RegExp(' active_kind=editable active_title="' + escHome + '/homefile\\.txt" '), 'home file opened from Dir listing')
has(6, new RegExp(' host_modified_indicator .* buffer="' + escHome + '/homefile\\.txt"'), 'home file buffer opened')
has(6, new RegExp(' host_status text="status: ' + escHome + '/homefile\\.txt" theme=dark$'), 'home file status')
has(9, /^info host_goto_definition command="goto definition" target=definition key="A-g d" word="two" path="" line=0 col=0 ok=0 response_ok=0 result=noop reason=missing_tag context=service mode=editable source=key$/, 'missing tag structured log')
has(9, /^info host_yell .* text="Missing: two"/, 'missing tag yell')
none(9, /^info window_event /, 'missing tag no mutation')
if (seq(9) !== seq(7)) fail('missing tag changed seq')
has(12, /^info host_goto_definition command="goto definition" target=definition key="A-g d" word="" path="" line=0 col=0 ok=0 response_ok=0 result=noop reason=not_editable context=service mode=dir source=key$/, 'Dir goto definition noop')
has(12, /^info host_yell .* text="goto definition: not editable"/, 'Dir goto definition yell')
none(12, /^info window_request .* op=goto-definition /, 'Dir goto definition no request')
if (seq(12) !== seq(10)) fail('Dir goto definition changed seq')
console.log('  globalkeys D goto home navigate/open and goto definition errors PASS')
NODE

for f in "$GK_DIR"/*.out "$GK_DIR"/*.err; do
  if grep -Fq "$GK_TOKEN_VALUE" "$f"; then
    echo "test: globalkeys leaked capability token in $f" >&2
    exit 1
  fi
done
if grep -Fq "$GK_TOKEN_VALUE" "$GK_DIR"/svc.* 2>/dev/null; then
  echo "test: globalkeys capability token leaked in service logs" >&2
  exit 1
fi
if grep -Fq '@home' "$GK_DIR"/svc.* "$GK_DIR"/*.out 2>/dev/null; then
  echo "test: globalkeys legacy @home alias path leaked" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: globalkeys service died" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$GK_DIR/quit.jsonl"
"$AGENT_CLI" --socket "$GK_SOCK" --token-file "$GK_TOKEN" --role command \
  --session ses_gk_quit <"$GK_DIR/quit.jsonl" \
  >"$GK_DIR/quit.out" 2>"$GK_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: globalkeys service quit rc=$rc" >&2; cat "$GK_DIR/svc.err" >&2 || true; exit 1; }
echo "test: PASS global keys C-o/A-g/goto-line/global routing/shrug/describe/profile/workspace"

