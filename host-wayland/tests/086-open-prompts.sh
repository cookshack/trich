#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 10. Host open-file/open-dir prompt completion, directory listing
#     suggestions, bounded in-memory recents, escape/hidden rejection,
#     and A-x open recent command under headless Weston.
FP_DIR="$TMP/fileprompt"
FP_RUNTIME="$FP_DIR/runtime"
FP_WORK="$FP_DIR/work"
FP_HOME="$FP_DIR/home"
FP_SOCK="$FP_RUNTIME/context.sock"
FP_TOKEN="$FP_RUNTIME/token"
FP_STEPS="$FP_DIR/steps"
mkdir -p "$FP_RUNTIME" "$FP_WORK/dirOne" "$FP_WORK/sub/nested" \
  "$FP_WORK/.secretdir" "$FP_HOME/dirOne" "$FP_HOME/sub/nested" \
  "$FP_HOME/.secretdir" "$FP_HOME/escape" "$FP_STEPS"
chmod 700 "$FP_RUNTIME"
printf 'alpha one\n' >"$FP_WORK/alpha1.txt"
printf 'alpha two\n' >"$FP_WORK/alpha2.txt"
printf 'beta\n' >"$FP_WORK/beta.txt"
printf 'backup\n' >"$FP_WORK/beta.txt~"
printf 'backup\n' >"$FP_WORK/backup~"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$FP_WORK/parser.go"
printf 'notes\n' >"$FP_WORK/notes.md"
printf 'open /etc/passwd end\n' >"$FP_DIR/atpoint.txt"
printf 'package sub\n' >"$FP_WORK/sub/util.go"
printf 'hidden sub\n' >"$FP_WORK/sub/.subhidden"
printf 'deep\n' >"$FP_WORK/sub/nested/deep.txt"
printf 'dir one\n' >"$FP_WORK/dirOne/a.txt"
printf 'hidden\n' >"$FP_WORK/.hidden.txt"
printf 'secret\n' >"$FP_WORK/.secretdir/secret.txt"
ln -s /etc "$FP_WORK/escape"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$FP_HOME/parser.go"
printf 'package sub\n' >"$FP_HOME/sub/util.go"
printf 'hidden sub\n' >"$FP_HOME/sub/.subhidden"
printf 'deep\n' >"$FP_HOME/sub/nested/deep.txt"
printf 'dir one\n' >"$FP_HOME/dirOne/a.txt"
printf 'hidden\n' >"$FP_HOME/.hidden.txt"
printf 'secret\n' >"$FP_HOME/.secretdir/secret.txt"
find "$FP_WORK" -type f -printf '%P\n' | sort >"$FP_DIR/work.before"
HOME="$FP_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$FP_RUNTIME" --work "$FP_WORK" \
  --context-id ctx-host-fp --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$FP_DIR/svc.out" 2>"$FP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$FP_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: fileprompt socket service exited early" >&2
    cat "$FP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FP_SOCK" ] || {
  echo "test: fileprompt context socket did not appear" >&2
  cat "$FP_DIR/svc.err" >&2 || true
  exit 1
}
FP_TOKEN_VALUE=$(cat "$FP_TOKEN")
cat >"$FP_DIR/script.txt" <<EOF
key C-x C-f
text par
key Tab
key Enter
key C-x C-f
text a
key Tab
key Tab
key Tab
key Tab
key Down
key Up
key Enter
key C-x C-f
key C-r
key C-r
key C-r
key Escape
command run open recent
key Enter
key C-x C-f
text notes
key Tab
key Enter
key C-x C-f
text ~/par
key Tab
key Enter
key C-x C-f
text ./sub/util
key Tab
key Escape
key C-x C-f
text ./sub
key Tab
key Escape
key C-x C-d
text ~/dirO
key Tab
key Enter
open-file $FP_WORK/parser.go 1 1
key C-x C-d
text ~
key Tab
key Escape
key C-x C-d
key C-r
key Escape
key C-x C-f
text .hidden
key Tab
key Escape
key C-x C-f
text hidden
key Tab
key Escape
key C-x C-f
text ../outside
key Tab
key Enter
key Escape
key C-x C-f
text /etc/passwd
key Enter
open-file $FP_WORK/parser.go 1 1
key C-x C-f
text escape/passwd
key Enter
key Escape
key C-x C-d
text parser.go
key Enter
open-file $FP_WORK/parser.go 1 1
key C-x C-f
text PAR
key Tab
key Escape
key C-x C-f
text AL
key Tab
key Tab
key Escape
key C-x C-f
text :par
key Tab
key Enter
key C-x C-f
text home:/sub/util
key Tab
key Escape
key C-x C-f
text ./sub/
key Tab
key Escape
key C-x C-f
text ~user
key Tab
key Escape
key C-x C-f
text PARSER.GO
key Tab
key Escape
key C-x C-d
text home:dirO
key Tab
key Escape
key C-x C-f
text a
key Tab
key Tab
keys C-a C-k
key Tab
key Escape
key C-x C-f
text file:///etc/passwd
key Tab
key Escape
open-file $FP_DIR/atpoint.txt 1 1
point 7
key C-u
key C-x
key C-f
key Escape
EOF
set +e
HOME="$FP_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$FP_SOCK" --token-file "$FP_TOKEN" --role edit \
  --work "$FP_WORK" --exit-after-ready --script "$FP_DIR/script.txt" \
  --ppm-step-dir "$FP_STEPS" --ppm "$FP_DIR/fp.ppm" \
  --width 800 --height 400 >"$FP_DIR/run.out" 2>"$FP_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: fileprompt host exited $rc" >&2
  cat "$FP_DIR/run.out" "$FP_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$FP_DIR/run.err" || {
  echo "test: fileprompt host missing ready stage" >&2
  cat "$FP_DIR/run.err" >&2 || true
  exit 1
}
bad_fp=$(grep 'script_step .*response_ok=0' "$FP_DIR/run.out" | grep -Ev 'index=72 ' || true)
if [ -n "$bad_fp" ]; then
  echo "test: fileprompt host rejected a script action" >&2
  printf '%s\n' "$bad_fp" >&2
  exit 1
fi
node - "$FP_DIR/run.out" "$FP_HOME" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const home = process.argv[3]
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], opens: [], panels: [], completions: [], suggests: [], recents: [], errors: [], reqs: [], results: [], statuses: [], commands: [], commandsExec: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_open_at_point ')) pending.opens.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_completion ')) pending.completions.push(line)
  else if (line.startsWith('info host_prompt_suggest ')) pending.suggests.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_recent ')) pending.recents.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_command_list ')) pending.commands.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commandsExec.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], opens: [], panels: [], completions: [], suggests: [], recents: [], errors: [], reqs: [], results: [], statuses: [], commands: [], commandsExec: [] }
    }
  }
}
function fail(msg) { console.error('test: fileprompt ' + msg); process.exit(1) }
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
one(step(1).prompts, /^info host_prompt active=1 kind=open-file target= session= text="" event=open$/, 'step1 open')
one(step(1).suggests, /^info host_prompt_suggest kind=open-file text="" dir="\." partial="" count=8 selection=-1 candidates="alpha1\.txt\|alpha2\.txt\|beta\.txt\|dirOne\/\|escape\/\|notes\.md\|parser\.go\|sub\/" recents="" reason= event=open$/, 'step1 suggestions')
none(step(1).suggests, /\.hidden|secretdir/, 'step1 hidden leak')
one(step(2).suggests, /kind=open-file text="par" dir="\." partial="par" count=1 .*candidates="parser\.go"/, 'step2 par suggest')
one(step(3).prompts, /kind=open-file target= session= text="parser\.go" event=edit$/, 'step3 prompt text')
one(step(3).completions, /^info host_prompt_completion kind=open-file action=complete text="parser\.go" count=1 selection=0 candidate="parser\.go" event=tab$/, 'step3 completion')
one(step(4).reqs, /op=open-file .*"path":"parser\.go","replace":true/, 'step4 open req')
one(step(4).results, /host_prompt_result kind=open-file action=submit path="parser\.go" ok=1 response_ok=1 code=$/, 'step4 result')
one(step(4).recents, /^info host_recent kind=file action=add path="[^"]*parser\.go" count=1 source=prompt$/, 'step4 recent')
one([step(4).line], /active_kind=editable active_title="parser\.go"/, 'step4 active')
one(step(6).suggests, /text="a" dir="\." partial="a" count=2 .*candidates="alpha1\.txt\|alpha2\.txt"/, 'step6 a suggest')
one(step(7).completions, /action=common_prefix text="alpha" count=2 selection=-1 candidate="" event=tab/, 'step7 common prefix')
one(step(7).prompts, /text="alpha" event=edit$/, 'step7 text')
one(step(8).completions, /action=cycle text="alpha1\.txt" count=2 selection=0 candidate="alpha1\.txt" event=tab/, 'step8 cycle')
one(step(9).completions, /action=cycle text="alpha2\.txt" count=2 selection=1 candidate="alpha2\.txt" event=tab/, 'step9 cycle')
one(step(10).completions, /action=cycle text="alpha1\.txt" count=2 selection=0 candidate="alpha1\.txt" event=tab/, 'step10 wrap')
one(step(11).completions, /action=cycle text="alpha2\.txt" count=2 selection=1 candidate="alpha2\.txt" event=key/, 'step11 down')
one(step(12).completions, /action=prev text="alpha1\.txt" count=2 selection=0 candidate="alpha1\.txt" event=key/, 'step12 up')
one(step(13).reqs, /op=open-file .*"path":"alpha1\.txt","replace":true/, 'step13 req')
one(step(13).recents, /^info host_recent kind=file action=add path="[^"]*alpha1\.txt" count=2 source=prompt$/, 'step13 recent')
one(step(15).recents, /^info host_prompt_recent kind=open-file action=next index=0 count=2 path="[^"]*alpha1\.txt" event=key$/, 'step15 recent next')
one(step(15).prompts, /text="[^"]*alpha1\.txt" event=edit$/, 'step15 text')
one(step(16).recents, /^info host_prompt_recent kind=open-file action=next index=1 count=2 path="[^"]*parser\.go" event=key$/, 'step16 recent next')
one(step(17).recents, /^info host_prompt_recent kind=open-file action=next index=0 count=2 path="[^"]*alpha1\.txt" event=key$/, 'step17 recent wrap')
one(step(18).prompts, /kind=open-file .*text="[^"]*alpha1\.txt" event=cancel$/, 'step18 cancel')
none(step(18).reqs, /op=open-file/, 'step18 cancel no req')
one(step(19).commandsExec, /host_command kind=execute command="open recent" source=direct context=service ok=1/, 'step19 open recent cmd')
one(step(19).prompts, /kind=open-recent .*event=open$/, 'step19 open recent prompt')
one(step(19).recents, /^info host_prompt_recent kind=open-recent action=list count=2 paths="[^"]*alpha1\.txt\|[^"]*parser\.go" event=open$/, 'step19 recent list')
one(step(20).reqs, /op=open-file .*"path":"[^"]*alpha1\.txt","create":true,"replace":true/, 'step20 open recent req')
one(step(20).results, /host_prompt_result kind=open-recent action=submit path="[^"]*alpha1\.txt" ok=1 response_ok=1 code=$/, 'step20 result')
one(step(23).completions, /action=complete text="notes\.md" count=1 selection=0 candidate="notes\.md" event=tab/, 'step23 notes tab')
one(step(24).reqs, /"path":"notes\.md"/, 'step24 notes open')
one(step(24).recents, /^info host_recent kind=file action=add path="[^"]*notes\.md" count=3 source=prompt$/, 'step24 recent')
one(step(26).suggests, new RegExp('kind=open-file text="~/par" dir="' + esc(home) + '" partial="par" count=1 .*candidates="parser\\.go"'), 'step26 tilde suggest HOME')
one(step(27).completions, /action=complete text="~\/parser\.go" count=1 selection=0 candidate="parser\.go" event=tab/, 'step27 tilde tab')
one(step(27).prompts, /text="~\/parser\.go" event=edit$/, 'step27 tilde text')
one(step(28).reqs, new RegExp('"path":"' + esc(home) + '/parser\\.go","replace":true'), 'step28 expanded HOME path')
one(step(28).prompts, /kind=open-file .*text="~\/parser\.go" event=submit$/, 'step28 raw submit text')
one(step(28).recents, new RegExp('^info host_recent kind=file action=add path="' + esc(home) + '/parser\\.go" count=4 source=prompt$'), 'step28 recent')
one(step(31).completions, /action=complete text="\.\/sub\/util\.go" count=1 selection=0 candidate="util\.go" event=tab/, 'step31 dot tab')
one(step(32).prompts, /kind=open-file .*text="\.\/sub\/util\.go" event=cancel$/, 'step32 subdir prompt cancel')
none(step(32).reqs, /op=open-file/, 'step32 cancel no request')
one(step(35).completions, /action=complete text="\.\/sub\/" count=1 selection=0 candidate="sub\/" event=tab/, 'step35 dir slash')
one(step(35).suggests, /kind=open-file text="\.\/sub\/" dir="sub" partial="" count=3 .*candidates="\.subhidden\|nested\/\|util\.go"/, 'step35 dir listing')
one(step(37).prompts, /kind=open-dir .*event=open$/, 'step37 open-dir prompt')
one(step(37).suggests, /kind=open-dir text="" dir="\." partial="" count=3 .*candidates="dirOne\/\|escape\/\|sub\/"/, 'step37 dirs only')
one(step(39).completions, /action=complete text="~\/dirOne\/" count=1 selection=0 candidate="dirOne\/" event=tab/, 'step39 dir tab')
one(step(40).reqs, new RegExp('op=open-dir .*"path":"' + esc(home) + '/dirOne","replace":true'), 'step40 open-dir req')
one(step(40).results, new RegExp('host_prompt_result kind=open-dir action=submit path="' + esc(home) + '/dirOne" ok=1 response_ok=1 code=$'), 'step40 result')
one(step(40).recents, new RegExp('^info host_recent kind=dir action=add path="' + esc(home) + '/dirOne" count=1 source=prompt$'), 'step40 recent dir')
one(step(43).suggests, new RegExp('kind=open-dir text="~" dir="' + esc(home) + '" partial="" count=4 .*candidates="\\.secretdir/\\|dirOne/\\|escape/\\|sub/"'), 'step42 tilde root HOME dirs')
one(step(44).completions, /action=cycle text="~\/\.secretdir\/" count=4 selection=0 candidate="\.secretdir\/" event=tab/, 'step43 tilde cycle')
one(step(47).recents, new RegExp('^info host_prompt_recent kind=open-dir action=next index=0 count=1 path="' + esc(home) + '/dirOne" event=key$'), 'step46 recent dir')
one(step(50).suggests, /kind=open-file text="\.hidden" dir="\." partial="\.hidden" count=1 .*candidates="\.hidden\.txt"/, 'step49 hidden suggest')
one(step(51).completions, /action=complete text="\.hidden\.txt" count=1 selection=0 candidate="\.hidden\.txt" event=tab/, 'step50 hidden tab')
one(step(54).suggests, /kind=open-file text="hidden" dir="\." partial="hidden" count=0 selection=-1 candidates="" recents=.* reason= event=edit$/, 'step53 hidden filtered')
one(step(55).completions, /^info host_prompt_completion kind=open-file action=tab text="hidden" count=0 selection=-1 candidate="" event=tab$/, 'step54 no match tab')
one(step(58).suggests, /kind=open-file text="\.\.\/outside" dir="\.\." partial="outside" count=0 .*reason= event=edit$/, 'step57 traversal suggest')
one(step(59).completions, /action=tab text="\.\.\/outside" count=0 selection=-1 candidate="" event=tab/, 'step58 traversal tab')
none(step(60).errors, /path_escapes_workspace/, 'step59 traversal no confinement error')
one(step(60).reqs, /op=open-file .*"path":"\.\.\/outside","create":true,"replace":true/, 'step59 traversal attempt req')
one(step(60).results, /^info host_prompt_result kind=open-file action=submit path="\.\.\/outside" ok=1 response_ok=1 code=$/, 'step59 traversal create result')
one([step(60).line], /ink_pixels=[1-9]/, 'step59 ink')
one(step(63).suggests, /text="\/etc\/passwd" dir="\/etc" partial="passwd" count=2 .*candidates="passwd\|passwd-".*reason= event=edit$/, 'step62 abs suggest')
none(step(64).errors, /path_escapes_workspace/, 'step63 abs no confinement error')
one(step(64).reqs, /op=open-file .*"path":"\/etc\/passwd","replace":true/, 'step63 abs attempt req')
one(step(64).results, /^info host_prompt_result kind=open-file action=submit path="\/etc\/passwd" ok=1 response_ok=1 code=$/, 'step63 abs open result')
one(step(67).suggests, /text="escape\/passwd" dir="escape" partial="passwd" count=2 .*candidates="passwd\|passwd-".*reason= event=edit$/, 'step66 symlink suggest')
none(step(68).errors, /path_escapes_workspace/, 'step67 symlink no confinement error')
one(step(68).reqs, /op=open-file .*"path":"escape\/passwd","replace":true/, 'step67 symlink attempt req')
one(step(68).results, /^info host_prompt_result kind=open-file action=submit path="escape\/passwd" ok=1 response_ok=1 code=$/, 'step67 symlink open result')
one(step(71).suggests, /kind=open-dir text="parser\.go" .*count=0 .*reason= event=edit$/, 'step70 non-dir')
none(step(72).errors, /not_a_directory/, 'step71 service not-dir error')
one(step(72).reqs, /op=open-dir .*"path":"parser\.go","replace":true/, 'step71 open-dir attempt req')
one(step(72).results, /^info host_prompt_result kind=open-dir action=submit path="parser\.go" ok=1 response_ok=0 code=event_failed$/, 'step71 open-dir OS error')
one(step(75).suggests, /kind=open-file text="PAR" dir="\." partial="PAR" count=1 .*candidates="parser\.go"/, 'step74 case-insensitive suggest')
one(step(76).completions, /action=complete text="parser\.go" count=1 selection=0 candidate="parser\.go" event=tab/, 'step75 case-insensitive complete')
one(step(79).suggests, /kind=open-file text="AL" dir="\." partial="AL" count=2 .*candidates="alpha1\.txt\|alpha2\.txt"/, 'step78 uppercase AL suggest')
one(step(80).completions, /action=common_prefix text="alpha" count=2 selection=-1 candidate="" event=tab/, 'step79 uppercase common prefix')
one(step(81).completions, /action=cycle text="alpha1\.txt" count=2 selection=0 candidate="alpha1\.txt" event=tab/, 'step80 uppercase cycle')
one(step(84).suggests, /kind=open-file text=":par" dir="\." partial="par" count=1 .*candidates="parser\.go"/, 'step83 colon scheme suggest')
one(step(85).completions, /action=complete text=":parser\.go" count=1 selection=0 candidate="parser\.go" event=tab/, 'step84 colon scheme complete')
one(step(86).reqs, /op=open-file .*"path":"parser\.go","replace":true/, 'step85 colon scheme req')
none(step(86).recents, /^info host_recent kind=file /, 'step85 colon scheme already-top recent dedup')
one(step(88).suggests, /kind=open-file text="home:\/sub\/util" dir="sub" partial="util" count=1 .*candidates="util\.go"/, 'step87 home scheme suggest')
one(step(89).completions, /action=complete text="home:\/sub\/util\.go" count=1 selection=0 candidate="util\.go" event=tab/, 'step88 home scheme complete')
one(step(90).prompts, /kind=open-file .*text="home:\/sub\/util\.go" event=cancel$/, 'step89 home scheme cancel')
none(step(90).reqs, /op=open-file/, 'step89 home scheme no request')
one(step(92).suggests, /kind=open-file text="\.\/sub\/" dir="sub" partial="" count=3 .*candidates="\.subhidden\|nested\/\|util\.go"/, 'step91 trailing slash hidden')
one(step(93).completions, /action=cycle text="\.\/sub\/\.subhidden" count=3 selection=0 candidate="\.subhidden" event=tab/, 'step92 trailing slash cycle')
one(step(96).suggests, /kind=open-file text="~user" .*count=0 .*reason=escape event=edit$/, 'step95 tilde-user suggest')
one(step(97).completions, /^info host_prompt_completion kind=open-file action=tab text="~user" count=0 selection=-1 candidate="" event=tab$/, 'step96 tilde-user tab')
one(step(101).completions, /^info host_prompt_completion kind=open-file action=tab text="PARSER\.GO" count=1 selection=-1 candidate="" event=tab$/, 'step100 equal-length case tab no-op')
one(step(104).suggests, /kind=open-dir text="home:dirO" dir="\." partial="dirO" count=1 .*candidates="dirOne\/"/, 'step103 home dir suggest')
one(step(105).completions, /action=complete text="home:dirOne\/" count=1 selection=0 candidate="dirOne\/" event=tab/, 'step104 home dir complete')
one(step(106).prompts, /kind=open-dir .*text="home:dirOne\/" event=cancel$/, 'step105 home dir cancel')
none(step(106).reqs, /op=open-dir/, 'step105 home dir no request')
one(step(109).completions, /action=common_prefix text="alpha" count=2 selection=-1 candidate="" event=tab/, 'step108 cycle common prefix')
one(step(110).completions, /action=cycle text="alpha1\.txt" count=2 selection=0 candidate="alpha1\.txt" event=tab/, 'step109 cycle before clear')
one(step(111).suggests, /kind=open-file text="" dir="\." partial="" count=8 selection=-1 candidates="alpha1\.txt\|alpha2\.txt\|beta\.txt\|dirOne\/\|escape\/\|notes\.md\|parser\.go\|sub\/" recents=.* reason= event=edit$/, 'step110 C-u clear suggestions' )
one(step(111).prompts, /kind=open-file .*text="" event=edit$/, 'step110 C-u clear text')
one(step(112).completions, /action=cycle text="alpha1\.txt" count=8 selection=0 candidate="alpha1\.txt" event=tab/, 'step111 cycle after clear')
one(step(115).suggests, /kind=open-file text="file:\/\/\/etc\/passwd" .*count=0 .*reason=escape event=edit$/, 'step114 file scheme suggest')
one(step(116).completions, /^info host_prompt_completion kind=open-file action=tab text="file:\/\/\/etc\/passwd" count=0 selection=-1 candidate="" event=tab$/, 'step115 file scheme tab')
one(step(122).opens, /^info host_open_at_point event=detect source=key arg=4 found=1 protocol=file placeholder=1 .* reason=ok no_mutation=1$/, 'step121 C-u C-x C-f at-point')
one(step(122).prompts, /^info host_prompt active=1 kind=open-file .* text="" event=open$/, 'step121 C-u prompt open empty')
one(step(122).panels, /^info host_prompt_panel active=1 kind=open-file .* title="Open file"/, 'step121 C-u prompt panel')
one(step(123).prompts, /kind=open-file .*event=cancel$/, 'step122 cancel C-u prompt')
none(step(123).reqs, /op=open-file/, 'step122 cancel no request')
console.log('  fileprompt completion/recent assertion PASS')
NODE
check_ppm_ink "$FP_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$FP_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$FP_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$FP_STEPS/step-37.ppm" 800 400 100
check_ppm_ink "$FP_STEPS/step-40.ppm" 800 400 100
check_ppm_ink "$FP_DIR/fp.ppm" 800 400 100
if cmp -s "$FP_STEPS/step-01.ppm" "$FP_STEPS/step-02.ppm"; then
  echo "test: fileprompt prompt edit/suggestions PPM did not change" >&2
  exit 1
fi
if cmp -s "$FP_STEPS/step-14.ppm" "$FP_STEPS/step-15.ppm"; then
  echo "test: fileprompt recent-cycle PPM did not change" >&2
  exit 1
fi
if cmp -s "$FP_STEPS/step-17.ppm" "$FP_STEPS/step-18.ppm"; then
  echo "test: fileprompt recent cancel PPM did not change" >&2
  exit 1
fi
if cmp -s "$FP_STEPS/step-36.ppm" "$FP_STEPS/step-37.ppm"; then
  echo "test: fileprompt open-dir prompt PPM did not change" >&2
  exit 1
fi
find "$FP_WORK" -type f -printf '%P\n' | sort >"$FP_DIR/work.after"
cmp -s "$FP_DIR/work.before" "$FP_DIR/work.after" || {
  echo "test: fileprompt host changed workspace files" >&2
  diff -u "$FP_DIR/work.before" "$FP_DIR/work.after" >&2 || true
  exit 1
}
if find "$FP_WORK" -type f -exec grep -Fq "$FP_TOKEN_VALUE" {} + 2>/dev/null ||
   grep -Fq "$FP_TOKEN_VALUE" "$FP_DIR"/*.out "$FP_DIR"/*.err \
     "$FP_DIR"/svc.* 2>/dev/null; then
  echo "test: fileprompt capability token leaked into output/log/workspace" >&2
  exit 1
fi
cat >"$FP_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$FP_SOCK" --token-file "$FP_TOKEN" --role command \
  --session ses_fp_quit <"$FP_DIR/quit.jsonl" \
  >"$FP_DIR/quit.out" 2>"$FP_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: fileprompt service quit exit want 0 got $rc" >&2
  cat "$FP_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$FP_SOCK" ] && [ ! -e "$FP_TOKEN" ] || {
  echo "test: fileprompt service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host open-file/open-dir prompt completion/suggestions/recents under Weston"

# 11. Host open-file/open-dir prompt Enter selection parity with Trich:
#     Enter opens the selected/first partial listing match instead of creating a
#     duplicate, directory partial matches descend in open-file, exact/case
#     insensitive matches open the existing entry, and only a genuinely
#     unmatched new name requests create:true (once). Focused Weston section.
OMP_DIR="$TMP/openmatch"
OMP_RUNTIME="$OMP_DIR/runtime"
OMP_WORK="$OMP_DIR/work"
OMP_SOCK="$OMP_RUNTIME/context.sock"
OMP_TOKEN="$OMP_RUNTIME/token"
OMP_STEPS="$OMP_DIR/steps"
mkdir -p "$OMP_RUNTIME" "$OMP_WORK/projdir" "$OMP_WORK/otherdir" \
  "$OMP_WORK/.secretdir" "$OMP_STEPS"
chmod 700 "$OMP_RUNTIME"
printf 'unique file\n' >"$OMP_WORK/uniqfile.txt"
printf 'alpha one\n' >"$OMP_WORK/alpha1.txt"
printf 'alpha two\n' >"$OMP_WORK/alpha2.txt"
printf 'exact file\n' >"$OMP_WORK/exact.txt"
printf 'inside proj\n' >"$OMP_WORK/projdir/inside.txt"
printf 'inside other\n' >"$OMP_WORK/otherdir/other.txt"
printf 'dot\n' >"$OMP_WORK/.dotfile.txt"
printf 'backup\n' >"$OMP_WORK/uniqfile.txt~"
"$GO_WRAPPER" --service socket --runtime-dir "$OMP_RUNTIME" --work "$OMP_WORK" \
  --context-id ctx-host-omp --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$OMP_DIR/svc.out" 2>"$OMP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OMP_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: openmatch socket service exited early" >&2
    cat "$OMP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OMP_SOCK" ] || {
  echo "test: openmatch context socket did not appear" >&2
  cat "$OMP_DIR/svc.err" >&2 || true
  exit 1
}
OMP_TOKEN_VALUE=$(cat "$OMP_TOKEN")
cat >"$OMP_DIR/script.txt" <<'EOF'
key C-x C-f
text uniq
key Enter
key C-x C-f
text alpha
key Down
key Down
key Enter
key C-x C-f
text alpha
key Enter
key C-x C-f
text proj
key Enter
key Escape
key C-x C-f
text exact.txt
key Enter
key C-x C-f
text brandnew.txt
key Enter
key C-x C-f
text brandnew.txt
key Enter
key C-x C-f
text UNIQ
key Enter
key C-x C-f
text .dot
key Enter
key C-x C-d
text proj
key Enter
key C-x C-f
key Down
key Down
key Up
key Enter
key C-x C-d
text ../
key Down
key Down
key Down
key Down
key Up
key Down
key Enter
key C-x C-f
key Down
key Down
text z
key Escape
key C-x C-f
key Down
key Down
key Enter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$OMP_SOCK" --token-file "$OMP_TOKEN" --role edit \
  --work "$OMP_WORK" --exit-after-ready --script "$OMP_DIR/script.txt" \
  --ppm-step-dir "$OMP_STEPS" --ppm "$OMP_DIR/omp.ppm" \
  --width 800 --height 400 >"$OMP_DIR/run.out" 2>"$OMP_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: openmatch host exited $rc" >&2
  cat "$OMP_DIR/run.out" "$OMP_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$OMP_DIR/run.err" || {
  echo "test: openmatch host missing ready stage" >&2
  cat "$OMP_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$OMP_DIR/run.out"; then
  echo "test: openmatch host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$OMP_DIR/run.out" >&2 || true
  exit 1
fi
node - "$OMP_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], completions: [], suggests: [], recents: [], errors: [], reqs: [], results: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_completion ')) pending.completions.push(line)
  else if (line.startsWith('info host_prompt_suggest ')) pending.suggests.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_recent ')) pending.recents.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], completions: [], suggests: [], recents: [], errors: [], reqs: [], results: [] }
    }
  }
}
function fail(msg) { console.error('test: openmatch ' + msg); process.exit(1) }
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
if (Object.values(steps).some(s => s.errors.length))
  fail('unexpected host prompt error: ' + JSON.stringify(Object.values(steps).flatMap(s => s.errors)))
// Unique partial match opens the existing file, without create:true.
one(step(2).suggests, /kind=open-file text="uniq" dir="\." partial="uniq" count=1 .*candidates="uniqfile\.txt"/, 'step2 unique partial suggest')
none(step(2).suggests, /uniqfile\.txt~/, 'step2 backup excluded')
one(step(3).reqs, /op=open-file .*"path":"uniqfile\.txt","replace":true/, 'step3 unique partial open existing')
none(step(3).reqs, /"create":true/, 'step3 existing match no create')
one(step(3).results, /host_prompt_result kind=open-file action=submit path="uniqfile\.txt" ok=1 response_ok=1 code=$/, 'step3 result')
one([step(3).line], /active_kind=editable active_title="uniqfile\.txt"/, 'step3 active')
// Multiple partial matches: cycled selection opens alpha2, default opens alpha1.
one(step(5).suggests, /text="alpha" dir="\." partial="alpha" count=2 .*candidates="alpha1\.txt\|alpha2\.txt"/, 'step5 multiple suggest')
one(step(7).completions, /action=cycle text="alpha2\.txt" count=2 selection=1 candidate="alpha2\.txt" event=key/, 'step7 selected second')
one(step(8).reqs, /op=open-file .*"path":"alpha2\.txt","replace":true/, 'step8 selected match opens')
none(step(8).reqs, /"create":true/, 'step8 selected match no create')
one(step(10).suggests, /text="alpha" dir="\." partial="alpha" count=2 .*candidates="alpha1\.txt\|alpha2\.txt"/, 'step10 multiple suggest again')
one(step(11).reqs, /op=open-file .*"path":"alpha1\.txt","replace":true/, 'step11 first match opens')
none(step(11).reqs, /"create":true/, 'step11 first match no create')
// Directory partial match descends; no open request until a child is selected.
one(step(13).suggests, /text="proj" dir="\." partial="proj" count=1 .*candidates="projdir\/"/, 'step13 dir partial suggest')
one(step(14).prompts, /kind=open-file .*text="projdir\/" event=edit$/, 'step14 descends prompt text')
one(step(14).suggests, /kind=open-file text="projdir\/" dir="projdir" partial="" count=1 .*candidates="inside\.txt".* event=descend$/, 'step14 descends listing')
none(step(14).reqs, /op=open-file/, 'step14 descend no request')
one(step(14).completions, /action=descend text="projdir\/" count=1 selection=0 candidate="projdir\/" event=submit/, 'step14 descend log')
one(step(15).prompts, /kind=open-file .*text="projdir\/" event=cancel$/, 'step15 child prompt cancel')
none(step(15).reqs, /op=open-file/, 'step15 child cancel no request')
// Exact match opens without create:true.
one(step(17).suggests, /kind=open-file text="exact\.txt" dir="\." partial="exact\.txt" count=1 .*candidates="exact\.txt"/, 'step17 exact suggest')
one(step(18).reqs, /op=open-file .*"path":"exact\.txt","replace":true/, 'step18 exact opens')
none(step(18).reqs, /"create":true/, 'step18 exact no create')
one([step(18).line], /active_kind=editable active_title="exact\.txt"/, 'step18 active')
// Unmatched new name requests create:true once; opening it again is existing.
one(step(20).suggests, /kind=open-file text="brandnew\.txt" dir="\." partial="brandnew\.txt" count=0 /, 'step20 unmatched no suggestions')
one(step(21).reqs, /op=open-file .*"path":"brandnew\.txt","create":true,"replace":true/, 'step21 create request')
one(step(21).results, /host_prompt_result kind=open-file action=submit path="brandnew\.txt" ok=1 response_ok=1 code=$/, 'step21 create result')
one([step(21).line], /active_kind=editable active_title="brandnew\.txt"/, 'step21 active created')
one(step(23).suggests, /kind=open-file text="brandnew\.txt" dir="\." partial="brandnew\.txt" count=1 .*candidates="brandnew\.txt"/, 'step23 created now match')
one(step(24).reqs, /op=open-file .*"path":"brandnew\.txt","replace":true/, 'step24 reopen existing')
none(step(24).reqs, /"create":true/, 'step24 reopen no create')
const allReqs = Object.values(steps).flatMap(s => s.reqs)
const createReqs = allReqs.filter(l => /op=open-file .*"create":true/.test(l))
if (createReqs.length !== 1)
  fail('expected exactly one create:true request, got ' + JSON.stringify(createReqs))
// Case-insensitive partial opens real case; hidden partial opens dotfile.
one(step(26).suggests, /text="UNIQ" .*count=1 .*candidates="uniqfile\.txt"/, 'step26 case-insensitive suggest')
one(step(27).reqs, /op=open-file .*"path":"uniqfile\.txt","replace":true/, 'step27 case-insensitive real path')
none(step(27).reqs, /"create":true/, 'step27 case-insensitive no create')
one(step(29).suggests, /text="\.dot" .*count=1 .*candidates="\.dotfile\.txt"/, 'step29 hidden suggest')
one(step(30).reqs, /op=open-file .*"path":"\.dotfile\.txt","replace":true/, 'step30 hidden open existing')
none(step(30).reqs, /"create":true/, 'step30 hidden no create')
// open-dir partial match opens the matched directory directly.
one(step(32).suggests, /kind=open-dir text="proj" dir="\." partial="proj" count=1 .*candidates="projdir\/"/, 'step32 dir partial suggest')
one(step(33).reqs, /op=open-dir .*"path":"projdir","replace":true/, 'step33 dir partial opens')
one(step(33).results, /host_prompt_result kind=open-dir action=submit path="projdir" ok=1 response_ok=1 code=$/, 'step33 dir result')
one([step(33).line], /active_kind=listing active_title="Dir [^"]*projdir"/, 'step33 dir active')
// Arrow Down past the last suggestion enters the Recent rows (highlight only,
// no input rewrite); Enter opens the highlighted recent; Up returns to the
// prior suggestion selection.
one(step(35).completions, /action=cycle text="inside\.txt" count=1 selection=0 candidate="inside\.txt" event=key/, 'step35 suggestion selected')
one(step(36).recents, /^info host_prompt_recent kind=open-file action=select index=0 count=6 path="[^"]*\.dotfile\.txt" event=key$/, 'step36 down enters recent 0')
none(step(36).prompts, /kind=open-file .*event=edit$/, 'step36 recent select does not rewrite input')
one(step(37).recents, /^info host_prompt_recent kind=open-file action=leave index=-1 count=6 path="" event=key$/, 'step37 up leaves recents')
one(step(38).reqs, /op=open-file .*"path":"inside\.txt","replace":true/, 'step38 up restored suggestion then enter opens it')
one(step(38).results, /host_prompt_result kind=open-file action=submit path="inside\.txt" ok=1 response_ok=1 code=$/, 'step38 suggestion result')
one([step(38).line], /active_kind=editable active_title="inside\.txt"/, 'step38 suggestion active')
// open-dir: Down past both directory suggestions reaches the recent directory,
// Up returns to suggestions, Down re-enters recents, Enter opens it directly.
one(step(41).completions, /action=cycle text="\.\.\/\.secretdir\/" count=3 selection=0 candidate="\.secretdir\/" event=key/, 'step41 first dir suggestion')
one(step(42).completions, /action=cycle text="\.\.\/otherdir\/" count=3 selection=1 candidate="otherdir\/" event=key/, 'step42 second dir suggestion')
one(step(43).completions, /action=cycle text="\.\.\/projdir\/" count=3 selection=2 candidate="projdir\/" event=key/, 'step43 last dir suggestion')
one(step(44).recents, /^info host_prompt_recent kind=open-dir action=select index=0 count=1 path="[^"]*projdir" event=key$/, 'step44 down enters recent dir')
one(step(45).recents, /^info host_prompt_recent kind=open-dir action=leave index=-1 count=1 path="" event=key$/, 'step45 up returns to suggestions')
one(step(46).recents, /^info host_prompt_recent kind=open-dir action=select index=0 count=1 path="[^"]*projdir" event=key$/, 'step46 down re-enters recent dir')
one(step(47).reqs, /op=open-dir .*"path":"[^"]*projdir","replace":true/, 'step47 recent dir opens')
one(step(47).results, /host_prompt_result kind=open-dir action=submit path="[^"]*projdir" ok=1 response_ok=1 code=$/, 'step47 recent dir result')
// Typing clears the recent highlight and refreshes the listing normally.
one(step(49).completions, /action=cycle text="inside\.txt" count=1 selection=0 candidate="inside\.txt" event=key/, 'step49 suggestion selected after dir open')
one(step(50).recents, /^info host_prompt_recent kind=open-file action=select index=0 count=7 path="[^"]*inside\.txt" event=key$/, 'step50 recent selected again')
one(step(51).prompts, /kind=open-file .*text="inside\.txtz" event=edit$/, 'step51 typing edits suggestion text')
none(step(51).recents, /host_prompt_recent .*action=select/, 'step51 typing clears recent selection')
one(step(52).prompts, /kind=open-file .*event=cancel$/, 'step52 cancel after recent clear')
// Enter opens the highlighted recent file directly without rewriting input.
one(step(54).completions, /action=cycle text="inside\.txt" count=1 selection=0 candidate="inside\.txt" event=key/, 'step54 suggestion selected')
one(step(55).recents, /^info host_prompt_recent kind=open-file action=select index=0 count=7 path="[^"]*inside\.txt" event=key$/, 'step55 recent selected')
one(step(56).reqs, /op=open-file .*"path":"[^"]*inside\.txt","replace":true/, 'step56 enter opens recent file')
one(step(56).results, /host_prompt_result kind=open-file action=submit path="[^"]*inside\.txt" ok=1 response_ok=1 code=$/, 'step56 recent file result')
one([step(56).line], /active_kind=editable active_title="inside\.txt"/, 'step56 recent file active')
console.log('  openmatch Enter selection assertion PASS')
NODE
check_ppm_ink "$OMP_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$OMP_STEPS/step-14.ppm" 800 400 100
check_ppm_ink "$OMP_STEPS/step-33.ppm" 800 400 100
check_ppm_ink "$OMP_STEPS/step-44.ppm" 800 400 50
check_ppm_ink "$OMP_STEPS/step-56.ppm" 800 400 100
check_ppm_ink "$OMP_DIR/omp.ppm" 800 400 100
if cmp -s "$OMP_STEPS/step-13.ppm" "$OMP_STEPS/step-14.ppm"; then
  echo "test: openmatch directory descend PPM did not change" >&2
  exit 1
fi
if cmp -s "$OMP_STEPS/step-43.ppm" "$OMP_STEPS/step-44.ppm"; then
  echo "test: openmatch recent selection PPM did not change" >&2
  exit 1
fi
[ -f "$OMP_WORK/brandnew.txt" ] || {
  echo "test: openmatch unmatched new name was not created" >&2
  exit 1
}
[ "$(find "$OMP_WORK" -maxdepth 1 -name 'brandnew*' | wc -l)" -eq 1 ] || {
  echo "test: openmatch unmatched name created multiple entries" >&2
  exit 1
}
if find "$OMP_WORK" -type f -exec grep -Fq "$OMP_TOKEN_VALUE" {} + 2>/dev/null ||
   grep -Fq "$OMP_TOKEN_VALUE" "$OMP_DIR"/*.out "$OMP_DIR"/*.err \
     "$OMP_DIR"/svc.* 2>/dev/null; then
  echo "test: openmatch capability token leaked into output/log/workspace" >&2
  exit 1
fi
cat >"$OMP_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$OMP_SOCK" --token-file "$OMP_TOKEN" --role command \
  --session ses_omp_quit <"$OMP_DIR/quit.jsonl" \
  >"$OMP_DIR/quit.out" 2>"$OMP_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: openmatch service quit exit want 0 got $rc" >&2
  cat "$OMP_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$OMP_SOCK" ] && [ ! -e "$OMP_TOKEN" ] || {
  echo "test: openmatch service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host open-file/open-dir prompt Enter selection parity under Weston"


