#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M8-T24 About help buffer (C-h a / C-h C-a / about) and Describe Cmd
# (C-h c / describe command) under headless Weston, service and core contexts.
ADC_DIR="$TMP/adc"
ADC_RUNTIME="$ADC_DIR/runtime"
ADC_WORK="$ADC_DIR/work"
ADC_SOCK="$ADC_RUNTIME/context.sock"
ADC_TOKEN="$ADC_RUNTIME/token"
ADC_STEPS="$ADC_DIR/steps"
ADC_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
ADC_XDG="$ADC_DIR/xdg"
ADC_GLOBAL_INIT="$ADC_XDG/trich/init.json"
mkdir -p "$ADC_RUNTIME" "$ADC_WORK" "$ADC_STEPS" "$ADC_XDG/trich"
chmod 700 "$ADC_RUNTIME" "$ADC_XDG" "$ADC_XDG/trich"
printf '{"schema":"trich-init-input/v1"}\n' >"$ADC_GLOBAL_INIT"
chmod 600 "$ADC_GLOBAL_INIT"
printf 'alpha\n' >"$ADC_WORK/a.txt"
printf 'beta\n' >"$ADC_WORK/b.txt"
printf 'gamma\n' >"$ADC_WORK/c.txt"
cat >"$ADC_DIR/profile.json" <<'JSON'
{"schema":"trich-init/v1","profile":"NativeProfile","options":{"core.fontSize":16,"core.theme.mode":"dark","auth.secret":"TOP_SECRET_VALUE"},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$ADC_DIR/profile.json"
"$GO_WRAPPER" --service socket --runtime-dir "$ADC_RUNTIME" \
  --work "$ADC_WORK" --context-id ctx-host-adc --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$ADC_FIXTURE" \
  >"$ADC_DIR/svc.out" 2>"$ADC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$ADC_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$ADC_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i+1))
done
[ -S "$ADC_SOCK" ] || { cat "$ADC_DIR/svc.err" >&2; exit 1; }
ADC_TOKEN_VALUE=$(cat "$ADC_TOKEN")
ADC_VERSION=$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$ROOT/package.json" | head -n 1)
[ -n "$ADC_VERSION" ] || { echo "test: ADC missing package version" >&2; exit 1; }

cat >"$ADC_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-h
key a
about status
about page-down
about top
about status
about close
about status
key C-h
key C-a
about bury
about status
about open
key Escape
about status
command run about
about status
about close
open-dir .
key C-h
key a
about status
about close
focus ses_main
key C-h
key a
about status
about close
focus a.txt
key C-h
key c
describe-command status
key Escape
key C-h
key c
key C-g
key C-h
key c
text about
key Enter
describe-command status
key C-x
key k
describe-command status
key C-h
key c
text dir refresh
key Enter
describe-command status
describe-command close
describe-command view about
describe-command status
key C-g
describe-command status
describe-command open
text about
describe-command select about
describe-command submit
describe-command status
describe-command close
command list
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 30 down
rawkey 30 up
rawkey 1 down
rawkey 1 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 46 down
rawkey 46 up
rawkey 1 down
rawkey 1 up
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_XDG" timeout 50 "$BIN" \
  --socket "$ADC_SOCK" --token-file "$ADC_TOKEN" --role edit \
  --work "$ADC_WORK" --profile-config "$ADC_DIR/profile.json" \
  --exit-after-ready --script "$ADC_DIR/script.txt" \
  --ppm-step-dir "$ADC_STEPS" --ppm "$ADC_DIR/adc.ppm" \
  --width 800 --height 400 >"$ADC_DIR/run.out" 2>"$ADC_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC host rc=$rc" >&2
  cat "$ADC_DIR/run.out" "$ADC_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$ADC_DIR/run.err" || {
  echo "test: ADC missing ready" >&2
  cat "$ADC_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$ADC_DIR/run.out"; then
  echo "test: ADC rejected script action" >&2
  grep 'script_step .*response_ok=0' "$ADC_DIR/run.out" >&2 || true
  exit 1
fi
ADC_DIR="$ADC_DIR" ADC_WORK="$ADC_WORK" ADC_TOKEN_VALUE="$ADC_TOKEN_VALUE" ADC_VERSION="$ADC_VERSION" ADC_GLOBAL_INIT="$ADC_GLOBAL_INIT" \
node - "$ADC_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return {
    reqs: [], events: [], prompts: [], results: [], commands: [],
    buries: [], statuses: [], aboutOpens: [], aboutLines: [],
    aboutStatus: [], aboutScroll: [], aboutClose: [],
    dcPrompts: [], dcOpens: [], dcLines: [], dcStatus: [], dcClose: [],
    dcScroll: [], overlays: [], list: [], closes: []
  }
}
function fail(msg) { console.error('test: ADC ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function parseKV(line, key) {
  const m = line.match(new RegExp('(?:^| )' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info host_close_buffer ')) pending.closes.push(line)
  else if (line.startsWith('info host_bury ')) pending.buries.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info about_open ')) pending.aboutOpens.push(line)
  else if (line.startsWith('info about_line ')) pending.aboutLines.push(line)
  else if (line.startsWith('info about_status ')) pending.aboutStatus.push(line)
  else if (line.startsWith('info about_scroll ')) pending.aboutScroll.push(line)
  else if (line.startsWith('info about_close ')) pending.aboutClose.push(line)
  else if (line.startsWith('info describe_command_prompt ')) pending.dcPrompts.push(line)
  else if (line.startsWith('info describe_command_open ')) pending.dcOpens.push(line)
  else if (line.startsWith('info describe_command_line ')) pending.dcLines.push(line)
  else if (line.startsWith('info describe_command_status ')) pending.dcStatus.push(line)
  else if (line.startsWith('info describe_command_close ')) pending.dcClose.push(line)
  else if (line.startsWith('info describe_command_scroll ')) pending.dcScroll.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    const seqM = line.match(/ seq=(\d+)/)
    const focusM = line.match(/ focus=([^ ]+)/)
    const titleM = line.match(/ active_title="([^"]*)"/)
    const kindM = line.match(/ active_kind=([^ ]*)/)
    steps[n] = {
      ...pending, line,
      seq: seqM ? Number(seqM[1]) : -1,
      focus: focusM ? focusM[1] : '',
      title: titleM ? titleM[1] : '',
      kind: kindM ? kindM[1] : ''
    }
    pending = blank()
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function seqSame(a, b, desc) {
  if (step(a).seq !== step(b).seq)
    fail(desc + ' seq changed ' + step(a).seq + ' -> ' + step(b).seq)
}
function lifecycleOnly(st, desc) {
  for (const l of st.reqs) {
    if (!/^info window_request .* op=(builtin|view-scroll|close-buffer|bury) /.test(l))
      fail(desc + ' unexpected request ' + l)
  }
}
function hasReq(st, re, desc) {
  if (typeof st === 'number') st = step(st)
  if (!st || !st.reqs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(st ? st.reqs.slice(-8) : []))
}

// 1-9: C-h a opens About on editable, status/scroll/top/close are read-only.
one(step(3).aboutOpens, /^info about_open ok=1 active=1 .*refreshed=0 source=key$/, 'C-h a about open')
one(step(3).aboutLines, / text="Trich" /, 'about heading')
one(step(3).aboutLines, new RegExp('text="  Version: ' + process.env.ADC_VERSION.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '"'), 'about version from package.json')
one(step(3).aboutLines, /text="  Host PID: [1-9][0-9]*"/, 'about host PID')
one(step(3).aboutLines, /Host Binary: trich-host/, 'about host binary')
one(step(3).aboutLines, /Host Build: trich/, 'about host build')
one(step(3).aboutLines, /Protocol: trich-context v1/, 'about protocol')
one(step(3).aboutLines, /Adapters: Wayland/, 'about adapters')
one(step(3).aboutLines, /Service: connected/, 'about service')
one(step(3).aboutLines, /Profile: NativeProfile/, 'about profile name')
one(step(3).aboutLines, /Profile Config: .*profile\.json/, 'about profile config path')
one(step(3).aboutLines, /Workspace Root: \//, 'about workspace root')
one(step(3).aboutLines, /Init File: .*profile\.json/, 'about init file')
one(step(3).aboutLines, new RegExp('text="  Global Init: ' + process.env.ADC_GLOBAL_INIT.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '"'), 'about global init path')
one(step(3).aboutLines, /Working Dir: \//, 'about working dir')
one(step(3).aboutLines, /App Dir: \//, 'about app dir')
one(step(3).aboutLines, /text="  COPYING: \//, 'about copying path row')
one(step(3).aboutLines, /CC0 1\.0 Universal/, 'about licence')
one(step(3).aboutLines, /COPYING/, 'about licence COPYING')
// Todo 104: About Options row has no parenthetical key legend.
for (const l of step(3).aboutLines) {
  if (/\(A-x options\)|Enter open|Esc cancel|Up\/Down select/.test(l))
    fail('removed About key legend leaked: ' + l)
}
one(step(3).aboutLines, /text="  Options: Options buffer"/, 'about options row clean')
one(step(4).statuses, /host_status text="Help: About Trich"/, 'about status visible')
one(step(4).aboutStatus, /^info about_status active=1 pane=[^ ]+ lines=[0-9]+ scroll=0 rows=/, 'about status log')
one(step(5).aboutScroll, /action=scroll .*moved=1 source=script/, 'about page-down scrolled')
one(step(6).aboutScroll, /action=scroll .*scroll=0 .*source=script/, 'about top reset')
one(step(8).aboutClose, /^info about_close action=close .*source=script/, 'about close')
one(step(9).aboutStatus, /^info about_status active=0 /, 'about status closed')
// Service-backed lifecycle: C-h a opens/focuses the persistent About record
// (builtin op), scroll mirrors the per-pane service view-scroll, and close
// uses normal close-buffer semantics.
hasReq(step(3), /^info window_request .* op=builtin .*fields="action":"open","surface":"about"/, 'about builtin open')
hasReq(step(5), /^info window_request .* op=view-scroll /, 'about scroll request')
hasReq(step(6), /^info window_request .* op=view-scroll /, 'about top request')
hasReq(step(8), /^info window_request .* op=close-buffer .*fields="view":"view-[0-9]+"/, 'about close-buffer')
none(step(9).reqs, /./, 'about status closed no request')
for (let n = 2; n <= 9; n++) {
  lifecycleOnly(step(n), 'about step ' + n)
  none(step(n).events, /./, 'about step ' + n + ' event')
}
// 10-13: C-h C-a reopens About; bury closes special via service ring.
one(step(11).aboutOpens, /^info about_open ok=1 active=1 .*source=key$/, 'C-h C-a about open')
hasReq(step(11), /^info window_request .* op=builtin .*surface":"about"/, 'about reopen builtin')
one(step(12).aboutClose, /^info about_close action=bury .*source=script/, 'about bury via service')
none(step(12).aboutClose, /action=close/, 'about bury single transition only')
one(step(12).buries, /^info host_bury action=bury source=script ok=1 result=ok/, 'about bury host_bury')
one(step(12).reqs, /op=bury /, 'about bury service request')
one(step(13).aboutStatus, /^info about_status active=0 /, 'about closed after bury')
// 14-19: Escape close, reopen via command run about, close.
one(step(14).aboutOpens, /^info about_open ok=1 active=1 .*source=script$/, 'about open hook')
one(step(15).aboutClose, /^info about_close action=close .*source=key/, 'about Escape close')
one(step(17).commands, /^info host_command kind=execute command="about" source=direct context=service ok=1 result=ok/, 'command run about')
one(step(17).aboutOpens, /^info about_open ok=1 active=1/, 'command run about opens')
one(step(18).aboutStatus, /^info about_status active=1 /, 'about open after command run')
one(step(19).aboutClose, /^info about_close action=close .*source=script/, 'about close hook')
hasReq(step(14), /^info window_request .* op=builtin .*surface":"about"/, 'reopen builtin')
hasReq(step(15), /^info window_request .* op=close-buffer /, 'Escape close-buffer')
hasReq(step(17), /^info window_request .* op=builtin .*surface":"about"/, 'command open builtin')
hasReq(step(19), /^info window_request .* op=close-buffer /, 'hook close-buffer')
for (let n = 14; n <= 19; n++) {
  lifecycleOnly(step(n), 'about reopen step ' + n)
  none(step(n).events, /./, 'about reopen step ' + n + ' event')
}
// 20-24: About in Dir context.
one([ step(20).line ], /active_kind=listing|active_title="Dir \./, 'Dir focus for about')
one(step(22).aboutOpens, /^info about_open ok=1 active=1/, 'about opens on Dir')
hasReq(step(22), /^info window_request .* op=builtin .*surface":"about"/, 'about Dir builtin open')
lifecycleOnly(step(22), 'about Dir open')
one(step(23).aboutStatus, /^info about_status active=1 /, 'about status Dir')
one(step(24).aboutClose, /^info about_close action=close /, 'about Dir close')
hasReq(step(24), /^info window_request .* op=close-buffer /, 'about Dir close-buffer')
// 25-29: About in Code context.
one([ step(25).line ], /active_title="Code: Fix parser"/, 'Code focus for about')
one(step(27).aboutOpens, /^info about_open ok=1 active=1/, 'about opens on Code')
hasReq(step(27), /^info window_request .* op=builtin .*surface":"about"/, 'about Code builtin open')
lifecycleOnly(step(27), 'about Code open')
one(step(28).aboutStatus, /^info about_status active=1 /, 'about status Code')
one(step(29).aboutClose, /^info about_close action=close /, 'about Code close')
hasReq(step(29), /^info window_request .* op=close-buffer /, 'about Code close-buffer')
// 30-37: C-h c picker opens and Escape/C-g cancel with no mutation/seq bump.
one([ step(30).line ], /active_title="a\.txt"/, 'editable focus for describe command')
one(step(32).dcPrompts, /^info describe_command_prompt active=1 mode=editable context=service event=open source=key$/, 'C-h c prompt open')
one(step(32).prompts, /^info host_prompt active=1 kind=describe-command .*event=open$/, 'C-h c host prompt open')
one(step(32).overlays, /execute_overlay active=1 kind=describe-command needle="" count=[0-9]+ .*mode=editable$/, 'C-h c overlay')
one(step(32).overlays, /results="[^"]*about[^"]*describe command[^"]*"/, 'picker lists registry commands')
one(step(33).dcStatus, /^info describe_command_status active=0 /, 'describe view inactive at picker')
one(step(34).prompts, /^info host_prompt active=1 kind=describe-command .*event=cancel$/, 'picker Escape cancel')
one(step(34).results, /^info host_prompt_result kind=describe-command action=cancel command="" ok=1 source=prompt context=service result=cancel no_mutation=1$/, 'picker Escape result')
one(step(37).prompts, /^info host_prompt active=1 kind=describe-command .*event=cancel$/, 'picker C-g cancel')
one(step(37).results, /^info host_prompt_result kind=describe-command action=cancel command="" ok=1 source=prompt context=service result=cancel no_mutation=1$/, 'picker C-g result')
for (let n = 31; n <= 37; n++) {
  none(step(n).reqs, /./, 'picker cancel step ' + n + ' request')
  none(step(n).events, /./, 'picker cancel step ' + n + ' event')
  none(step(n).commands, /./, 'picker cancel step ' + n + ' command')
  seqSame(30, n, 'picker cancel step ' + n)
}
// 38-45: pick "about", Describe Cmd view shows registry fields; C-x k closes.
one(step(40).statuses, /host_status text="Command to Describe: about"/, 'picker typed status')
one(step(41).results, /^info host_prompt_result kind=describe-command action=submit command="about" ok=1 source=prompt context=service result=ok$/, 'picker submit result')
one(step(41).dcOpens, /^info describe_command_open ok=1 active=1 .*command="about" .*source=prompt$/, 'describe command open')
one(step(41).dcLines, /text="Command: about"/, 'dcmd command')
one(step(41).dcLines, /text="Description: Open the About help buffer"/, 'dcmd description')
one(step(41).dcLines, /text="Keys: C-h a \(alias C-h C-a\)"/, 'dcmd keys alias')
one(step(41).dcLines, /text="Contexts: service,core"/, 'dcmd contexts')
one(step(41).dcLines, /text="Surfaces: global"/, 'dcmd surfaces')
one(step(41).dcLines, /Source File: host-wayland\/host_commands\.c/, 'dcmd source file')
one(step(41).dcLines, /Source Symbol: host_commands\[\]/, 'dcmd source symbol')
one(step(42).dcStatus, /^info describe_command_status active=1 .*command="about" lines=[0-9]+/, 'describe view status about')
one(step(45).dcStatus, /^info describe_command_status active=0 /, 'C-x k closes describe view')
one(step(44).closes, /^info host_close_buffer phase=close source=key action=close choice=none view=special path="describe-command" /, 'C-x k close special log')
hasReq(41, /^info window_request .* op=builtin .*surface":"describe-command"/, 'dcmd builtin open')
hasReq(44, /^info window_request .* op=close-buffer /, 'dcmd C-x k close-buffer')
for (let n = 38; n <= 45; n++) {
  lifecycleOnly(step(38), 'dcmd view step 38')
  if (n !== 41 && n !== 44 && step(n) && step(n).reqs.length)
    fail('dcmd view step ' + n + ' unexpected request: ' + step(n).reqs.join(' '))
  none(step(n).events, /./, 'dcmd view step ' + n + ' event')
}
// 46-50: all registry commands are pickable even from editable (dir refresh).
one(step(49).dcOpens, /^info describe_command_open ok=1 active=1 .*command="dir refresh"/, 'describe dir refresh open')
one(step(49).dcLines, /text="Command: dir refresh"/, 'dcmd dir refresh command')
one(step(49).dcLines, /text="Keys: g"/, 'dcmd dir refresh keys')
one(step(49).dcLines, /text="Contexts: service"/, 'dcmd dir refresh contexts')
one(step(49).dcLines, /text="Surfaces: dir"/, 'dcmd dir refresh surfaces')
one(step(50).dcStatus, /^info describe_command_status active=1 .*command="dir refresh"/, 'dcmd dir refresh status')
one(step(51).dcClose, /^info describe_command_close action=close .*command="dir refresh"/, 'dcmd close hook')
hasReq(49, /^info window_request .* op=builtin .*surface":"describe-command"/, 'dcmd picker2 builtin open')
hasReq(51, /^info window_request .* op=close-buffer /, 'dcmd picker2 close-buffer')
for (let n = 46; n <= 51; n++) {
  lifecycleOnly(step(n), 'dcmd picker2 step ' + n)
  if (n !== 49 && n !== 51 && step(n) && step(n).reqs.length)
    fail('dcmd picker2 step ' + n + ' unexpected request')
  none(step(n).events, /./, 'dcmd picker2 step ' + n + ' event')
}
// 52-55: direct view hook, C-g close.
one(step(52).dcOpens, /^info describe_command_open ok=1 active=1 .*command="about" .*source=script$/, 'direct view hook')
one(step(53).dcStatus, /^info describe_command_status active=1 .*command="about"/, 'direct view status')
one(step(54).dcClose, /^info describe_command_close action=close .*source=key/, 'C-g closes describe view')
one(step(55).dcStatus, /^info describe_command_status active=0 /, 'describe view closed status')
// 56-...: script hook picker open/select/submit and command list registry.
one(step(56).dcPrompts, /^info describe_command_prompt active=1 mode=editable context=service event=open source=script$/, 'hook picker open')
one(step(59).dcOpens, /^info describe_command_open ok=1 active=1 .*command="about" .*source=prompt$/, 'hook picker submit')
one(step(60).dcStatus, /^info describe_command_status active=1 .*command="about"/, 'hook view status')
one(step(61).dcClose, /^info describe_command_close action=close .*source=script/, 'hook view close')
one(step(62).list, / host_command_list .* name="about" key="C-h a" contexts=service,core description="Open the About help buffer" modes=global$/, 'command list about')
one(step(62).list, / host_command_list .* name="describe command" key="C-h c" contexts=service,core description="Describe a command by name" modes=global$/, 'command list describe command')
// 63-77: live handle_key_event path via rawkey: C-h a opens About, Escape
// closes it (does not exit), C-h c opens picker, Escape cancels picker.
const rawSteps = steps.slice(63, 78).filter(Boolean)
const rawAbout = rawSteps.flatMap(s => s.aboutOpens).filter(l => /source=key$/.test(l))
if (rawAbout.length !== 1)
  fail('rawkey C-h a did not open About once: ' + JSON.stringify(rawAbout))
const rawDcPrompt = rawSteps.flatMap(s => s.dcPrompts).filter(l => /source=key$/.test(l))
if (rawDcPrompt.length !== 1)
  fail('rawkey C-h c did not open describe prompt once: ' + JSON.stringify(rawDcPrompt))
const rawCancel = rawSteps.flatMap(s => s.results).filter(l => /kind=describe-command action=cancel/.test(l))
if (rawCancel.length !== 1)
  fail('rawkey Escape did not cancel describe prompt: ' + JSON.stringify(rawCancel))
one(rawSteps.flatMap(s => s.aboutClose), /^info about_close action=close .*source=key/, 'rawkey Escape closed About')
// Script arguments redacted and secret/token never rendered or logged.
const outText = lines.join('\n')
if (outText.indexOf(process.env.ADC_TOKEN_VALUE) >= 0)
  fail('capability token leaked into output')
if (outText.indexOf('TOP_SECRET_VALUE') >= 0)
  fail('profile secret value leaked into output')
one([ step(4).line ], /command=about status <redacted>/, 'script hook about args redacted')
one([ step(52).line ], /command=describe-command view <redacted>/, 'script hook describe-command args redacted')
console.log('  m8t24 about/describe-command service assertions PASS')
NODE
cmp -s "$ADC_STEPS/step-02.ppm" "$ADC_STEPS/step-03.ppm" && {
  echo "test: ADC about open PPM unchanged" >&2; exit 1
}
cmp -s "$ADC_STEPS/step-31.ppm" "$ADC_STEPS/step-32.ppm" && {
  echo "test: ADC describe picker PPM unchanged" >&2; exit 1
}
cmp -s "$ADC_STEPS/step-40.ppm" "$ADC_STEPS/step-41.ppm" && {
  echo "test: ADC describe view PPM unchanged" >&2; exit 1
}
check_ppm_ink "$ADC_STEPS/step-03.ppm" 800 400 100
# Link style: scrolled About (step-05) paints path values in the palette
# dir_link violet (0x6c,0x71,0xc4), distinct from plain primary text.
node - "$ADC_STEPS/step-05.ppm" <<'NODE'
const fs = require('fs')
const buf = fs.readFileSync(process.argv[2])
const m = buf.toString('latin1', 0, 64).match(/^P6\s+(\d+)\s+(\d+)\s+255\s/)
if (!m) { console.error('test: ADC step-05 PPM header'); process.exit(1) }
let pos = m[0].length
if (buf[pos - 1] === 0x0a && buf[pos - 2] === 0x0d) pos += 0
let violet = 0
for (let i = pos; i + 2 < buf.length; i += 3) {
  if (buf[i] === 0x6c && buf[i + 1] === 0x71 && buf[i + 2] === 0xc4)
    violet++
}
if (violet < 20) {
  console.error('test: ADC about link style missing violet path pixels: ' + violet)
  process.exit(1)
}
console.log('  ppm link-style violet pixels=' + violet)
NODE
check_ppm_ink "$ADC_STEPS/step-32.ppm" 800 400 100
check_ppm_ink "$ADC_STEPS/step-41.ppm" 800 400 100
check_ppm_ink "$ADC_DIR/adc.ppm" 800 400 100
if grep -Fq "$ADC_TOKEN_VALUE" "$ADC_DIR"/*.out "$ADC_DIR"/*.err \
   "$ADC_DIR"/svc.* "$ADC_WORK"/* 2>/dev/null; then
  echo "test: ADC capability token leaked into logs/workspace" >&2; exit 1
fi
if grep -aFq "$ADC_TOKEN_VALUE" "$ADC_STEPS"/*.ppm "$ADC_DIR/adc.ppm" "$ADC_DIR/links.ppm" "$ADC_DIR/link-err.ppm" 2>/dev/null; then
  echo "test: ADC capability token leaked into PPM" >&2; exit 1
fi
# Small window: Describe Cmd view scrolls/clamps and changes PPM ink.
ADC_SMALL_STEPS="$ADC_DIR/small-steps"
mkdir -p "$ADC_SMALL_STEPS"
cat >"$ADC_DIR/small-script.txt" <<'SCRIPT'
describe-command view about
describe-command status
describe-command page-down
describe-command top
describe-command close
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_XDG" timeout 30 "$BIN" \
  --socket "$ADC_SOCK" --token-file "$ADC_TOKEN" --role edit \
  --work "$ADC_WORK" --profile-config "$ADC_DIR/profile.json" \
  --exit-after-ready --script "$ADC_DIR/small-script.txt" \
  --ppm-step-dir "$ADC_SMALL_STEPS" --ppm "$ADC_DIR/small.ppm" \
  --width 800 --height 140 >"$ADC_DIR/small.out" 2>"$ADC_DIR/small.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC small host rc=$rc" >&2
  cat "$ADC_DIR/small.out" "$ADC_DIR/small.err" >&2 || true
  exit 1
}
if grep -E '^info window_request .* op=(builtin|view-scroll|close-buffer|bury) ' "$ADC_DIR/small.out" >/dev/null; then
  :
fi
if grep -vE '^info window_request .* op=(builtin|view-scroll|close-buffer|bury) ' "$ADC_DIR/small.out" | grep -q '^info window_request '; then
  echo "test: ADC small describe view sent unexpected request" >&2
  grep '^info window_request ' "$ADC_DIR/small.out" >&2 || true
  exit 1
fi
grep -q '^info window_request .* op=builtin .*surface":"describe-command"' "$ADC_DIR/small.out" || {
  echo "test: ADC small describe view missing builtin open request" >&2
  cat "$ADC_DIR/small.out" >&2
  exit 1
}
grep -q '^info window_request .* op=close-buffer ' "$ADC_DIR/small.out" || {
  echo "test: ADC small describe view missing close-buffer request" >&2
  cat "$ADC_DIR/small.out" >&2
  exit 1
}
grep -q '^info describe_command_status active=1 .*command="about" lines=9 scroll=0 rows=[0-8]' "$ADC_DIR/small.out" || {
  echo "test: ADC small describe view rows/status wrong" >&2
  grep 'describe_command_status' "$ADC_DIR/small.out" >&2 || true
  exit 1
}
grep -q '^info describe_command_scroll action=scroll .*moved=1 source=script$' "$ADC_DIR/small.out" || {
  echo "test: ADC small describe page-down did not scroll" >&2
  grep 'describe_command_scroll' "$ADC_DIR/small.out" >&2 || true
  exit 1
}
grep -q '^info describe_command_scroll action=scroll .*scroll=0 .*source=script$' "$ADC_DIR/small.out" || {
  echo "test: ADC small describe top did not reset scroll" >&2
  grep 'describe_command_scroll' "$ADC_DIR/small.out" >&2 || true
  exit 1
}
cmp -s "$ADC_SMALL_STEPS/step-02.ppm" "$ADC_SMALL_STEPS/step-03.ppm" && {
  echo "test: ADC small describe scroll PPM unchanged" >&2; exit 1
}
check_ppm_ink "$ADC_SMALL_STEPS/step-02.ppm" 800 140 100
check_ppm_ink "$ADC_SMALL_STEPS/step-03.ppm" 800 140 100
# ---------------- About path link pointer/cursor/click ----------------
# Generate deterministic pointer coordinates from the first run's viewport/pane
# geometry and About rows, then click link paths in a fresh host attached to the
# same service. Only path values are clickable, labels are no-op.
node - "$ADC_DIR/run.out" "$ADC_DIR/link-script.txt" "$ADC_DIR/link-expect.json" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile, expectFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const lines = text.split('\n')
const vps = [ ...text.matchAll(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)$/gm) ]
if (!vps.length) throw new Error('missing viewport geometry')
const vp = vps[vps.length - 1]
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=1$/gm) ]
if (!panes.length) throw new Error('missing active pane geometry')
const p = panes[panes.length - 1]
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const px = Number(p[1])
const py = Number(p[2])
const prows = Number(p[4])
const vprows = Number(p[6])
const hasTabs = prows > 1 && vprows < prows ? 1 : 0
const margin = 0 * scale
const x0 = margin + px * cell
const textX0 = x0 + 4 * scale
const xAtCol = col => (textX0 + (col + 0.5) * cell) / scale
const aboutMap = new Map()
for (const m of lines) {
  const a = m.match(/^info about_line index=(\d+) text="(.*)" source=key$/)
  if (a) aboutMap.set(Number(a[1]), a[2])
}
if (!aboutMap.size) throw new Error('missing about lines')
const lineCount = aboutMap.size
const rows = vprows
const scroll = Math.max(0, lineCount - rows)
const yAtLine = idx => (top + (py + hasTabs + (idx - scroll) + 0.5) * lineH) / scale
function row(label) {
  let idx = -1, txt = ''
  for (const [ i, t ] of aboutMap) {
    if (t.startsWith('  ' + label + ': ')) { idx = i; txt = t; break }
  }
  if (idx < 0) throw new Error('missing about row ' + label)
  const pathStart = txt.indexOf(': ') + 2
  const path = txt.slice(pathStart)
  return {
    idx,
    text: txt,
    path,
    labelX: xAtCol(4),
    pathX: xAtCol(pathStart + 2),
    y: yAtLine(idx)
  }
}
const ws = row('Workspace Root')
const cfg = row('Profile Config')
const app = row('App Dir')
const copy = row('COPYING')
const gi = row('Global Init')
const f = n => n.toFixed(3)
const script = [
  'focus a.txt',
  'key C-h',
  'key a',
  'about status',
  'about bottom',
  'about status',
  'cursor-probe ' + f(ws.labelX) + ' ' + f(ws.y),
  'cursor-probe ' + f(ws.pathX) + ' ' + f(ws.y),
  'cursor-probe ' + f(app.pathX) + ' ' + f(app.y),
  'click-at ' + f(ws.labelX) + ' ' + f(ws.y),
  'about status',
  'click-at ' + f(ws.pathX) + ' ' + f(ws.y),
  'about status',
  'key q',
  'about status',
  'key C-h',
  'key a',
  'about bottom',
  'click-at ' + f(cfg.labelX) + ' ' + f(cfg.y),
  'about status',
  'click-at ' + f(cfg.pathX) + ' ' + f(cfg.y),
  'about status',
  'key C-h',
  'key a',
  'about bottom',
  'click-at ' + f(copy.pathX) + ' ' + f(copy.y),
  'about status',
  'key C-h',
  'key a',
  'about bottom',
  'cursor-probe ' + f(gi.labelX) + ' ' + f(gi.y),
  'cursor-probe ' + f(gi.pathX) + ' ' + f(gi.y),
  'click-at ' + f(gi.pathX) + ' ' + f(gi.y),
  'about status'
]
fs.writeFileSync(scriptFile, script.join('\n') + '\n')
fs.writeFileSync(expectFile, JSON.stringify({ ws, cfg, app, copy, gi, scroll, rows, lineCount }, null, 2))
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_XDG" timeout 40 "$BIN" \
  --socket "$ADC_SOCK" --token-file "$ADC_TOKEN" --role edit \
  --work "$ADC_WORK" --profile-config "$ADC_DIR/profile.json" \
  --exit-after-ready --script "$ADC_DIR/link-script.txt" \
  --ppm "$ADC_DIR/links.ppm" --width 800 --height 400 \
  >"$ADC_DIR/links.out" 2>"$ADC_DIR/links.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC about links host rc=$rc" >&2
  cat "$ADC_DIR/links.out" "$ADC_DIR/links.err" >&2 || true
  exit 1
}
ADC_DIR="$ADC_DIR" ADC_WORK="$ADC_WORK" ADC_TOKEN_VALUE="$ADC_TOKEN_VALUE" ADC_GLOBAL_INIT="$ADC_GLOBAL_INIT" ADC_EXPECT="$ADC_DIR/link-expect.json" \
node - "$ADC_DIR/links.out" <<'NODE'
const fs = require('fs')
const [ outFile ] = process.argv.slice(2)
const exp = JSON.parse(fs.readFileSync(process.env.ADC_EXPECT, 'utf8'))
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { cursors: [], links: [], opens: [], reqs: [], statuses: [], responses: [], yells: [], buries: [] }
}
function fail(msg) { console.error('test: ADC about links ' + msg); process.exit(1) }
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
for (const line of lines) {
  if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info about_link ')) pending.links.push(line)
  else if (line.startsWith('info about_open ')) pending.opens.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info about_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info host_yell ')) pending.yells.push(line)
  else if (line.startsWith('info host_bury ')) pending.buries.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line }
    pending = blank()
  }
}
const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const wsPath = esc(exp.ws.path)
const cfgPath = esc(exp.cfg.path)
const copyPath = esc(exp.copy.path)
const giPath = esc(exp.gi.path)
// 1-6: open About, scroll to bottom (path links are on lower rows).
one(step(3).opens, /^info about_open ok=1 active=1 .*lines=31 .*source=key$/, 'about link open')
one(step(4).statuses, /^info about_status active=1 .*lines=31 scroll=0 rows=19 /, 'about status top')
one(step(6).statuses, /^info about_status active=1 .*lines=31 scroll=12 rows=19 /, 'about status bottom')
// 7-9: cursor is default over label, hand over dir/file path links.
one(step(7).cursors, /^info host_cursor kind=default .* source=probe /, 'label cursor default')
one(step(8).cursors, /^info host_cursor kind=pointer .* source=probe /, 'workspace link cursor pointer')
one(step(9).cursors, /^info host_cursor kind=pointer .* source=probe /, 'app dir link cursor pointer')
// 10-11: label click is a safe non-link no-op (no request/seq mutation).
one(step(10).links, /^info about_link action=noop source=pointer region=body target=- kind=- line=22 path="" ok=0 response_ok=0 code= reason=non_link no_mutation=1$/, 'label click noop')
none(step(10).reqs, /./, 'label click request')
one(step(11).statuses, /^info about_status active=1 /, 'about still active after label click')
// 12-13: Workspace Root path click sends open-dir replace; About stays in
// the shared ring while the focused pane becomes Dir.
one(step(12).links, new RegExp('^info about_link action=select source=pointer region=link target=workspace_root kind=dir line=22 path="' + wsPath + '" ok=1 response_ok=1 code=$'), 'workspace link select')
one(step(12).reqs, new RegExp('^info window_request .*op=open-dir .*fields="path":"' + wsPath + '","replace":true'), 'workspace open-dir request')
one(step(12).responses, /^info service_response .*ok=1 /, 'workspace open-dir response')
one(step(13).statuses, /^info about_status active=0 /, 'about unfocused after workspace open')
// 14-15: burying Dir returns to the same live About record with its scroll.
one(step(14).reqs, /^info window_request .*op=bury /, 'Dir bury request returns About')
one(step(14).buries, /^info host_bury action=bury source=key ok=1 result=ok /, 'Dir bury host_bury')
one(step(15).statuses, /^info about_status active=1 .*lines=31 scroll=12 rows=19 /, 'about returns after bury Dir with scroll')
// 16-22: re-focus About, Profile Config label no-op, path click opens file.
one(step(17).opens, /^info about_open ok=1 active=1 .*source=key$/, 'about reopen after Dir')
one(step(19).links, /^info about_link action=noop source=pointer region=body target=- kind=- line=19 path="" ok=0 response_ok=0 code= reason=non_link no_mutation=1$/, 'profile label click noop')
none(step(19).reqs, /./, 'profile label click request')
one(step(20).statuses, /^info about_status active=1 /, 'about still active after profile label click')
one(step(21).links, new RegExp('^info about_link action=select source=pointer region=link target=profile_config kind=file line=19 path="' + cfgPath + '" ok=1 response_ok=1 code=$'), 'profile config link select')
one(step(21).reqs, new RegExp('^info window_request .*op=open-file .*fields="path":"' + cfgPath + '","line":1,"col":1,"replace":true'), 'profile open-file request')
one(step(22).statuses, /^info about_status active=0 /, 'about unfocused after profile open')
// 23-27: re-focus, COPYING path click opens the licence file outside --work.
one(step(24).opens, /^info about_open ok=1 active=1 .*source=key$/, 'about reopen before COPYING')
one(step(26).links, new RegExp('^info about_link action=select source=pointer region=link target=copying kind=file line=28 path="' + copyPath + '" ok=1 response_ok=1 code=$'), 'copying link select')
one(step(26).reqs, new RegExp('^info window_request .*op=open-file .*fields="path":"' + copyPath + '","line":1,"col":1,"replace":true'), 'copying open-file request')
one(step(27).statuses, /^info about_status active=0 /, 'about unfocused after COPYING open')
// 28-34: re-focus About; Global Init row label is plain, path link opens the
// global declarative init file via open-file with replace:true.
one(step(29).opens, /^info about_open ok=1 active=1 .*source=key$/, 'about reopen before Global Init')
one(step(31).cursors, /^info host_cursor kind=default .* source=probe /, 'global init label cursor default')
one(step(32).cursors, /^info host_cursor kind=pointer .* source=probe /, 'global init link cursor pointer')
one(step(33).links, new RegExp('^info about_link action=select source=pointer region=link target=global_init kind=file line=21 path="' + giPath + '" ok=1 response_ok=1 code=$'), 'global init link select')
one(step(33).reqs, new RegExp('^info window_request .*op=open-file .*fields="path":"' + giPath + '","line":1,"col":1,"replace":true'), 'global init open-file request')
one(step(34).statuses, /^info about_status active=0 /, 'about unfocused after Global Init open')
const outText = lines.join('\n')
if (outText.indexOf(process.env.ADC_TOKEN_VALUE) >= 0)
  fail('capability token leaked into about link output')
if (outText.indexOf('TOP_SECRET_VALUE') >= 0)
  fail('profile secret leaked into about link output')
console.log('  about path link pointer/cursor/click assertions PASS')
NODE
# Structured error on denied click: missing profile config path fails open-file,
# logs about_link response_ok=0, yells, and leaves About active (no mutation).
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_XDG" timeout 40 "$BIN" \
  --socket "$ADC_SOCK" --token-file "$ADC_TOKEN" --role edit \
  --work "$ADC_WORK" --profile-config "$ADC_DIR/missing-profile.json" \
  --exit-after-ready --script "$ADC_DIR/link-script.txt" \
  --ppm "$ADC_DIR/link-err.ppm" --width 800 --height 400 \
  >"$ADC_DIR/link-err.out" 2>"$ADC_DIR/link-err.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC about link error host rc=$rc" >&2
  cat "$ADC_DIR/link-err.out" "$ADC_DIR/link-err.err" >&2 || true
  exit 1
}
grep -q '^info about_link action=select source=pointer region=link target=profile_config kind=file line=19 path=".*missing-profile.json" ok=0 response_ok=0 code=event_failed$' "$ADC_DIR/link-err.out" || {
  echo "test: ADC about missing profile click not structured denial" >&2
  grep 'about_link' "$ADC_DIR/link-err.out" >&2 || true
  exit 1
}
grep -q '^info host_yell .*op=open-file .*code=event_failed ' "$ADC_DIR/link-err.out" || {
  echo "test: ADC about missing profile click missing yell" >&2
  grep 'host_yell' "$ADC_DIR/link-err.out" >&2 || true
  exit 1
}
grep -q '^info about_open ok=1 active=1 .*source=key$' "$ADC_DIR/link-err.out" || {
  echo "test: ADC about error run missing open" >&2; cat "$ADC_DIR/link-err.out" >&2; exit 1
}

# Structured error on a missing Global Init target: the resolved path is still
# shown/clickable, the click logs about_link response_ok=0, yells and leaves
# About usable/active; no stored secret/token leaks.
node - "$ADC_DIR/link-expect.json" "$ADC_DIR/global-missing-script.txt" <<'NODE'
const fs = require('fs')
const [ expectFile, scriptFile ] = process.argv.slice(2)
const exp = JSON.parse(fs.readFileSync(expectFile, 'utf8'))
const gi = exp.gi
const f = n => n.toFixed(3)
const script = [
  'focus a.txt',
  'key C-h',
  'key a',
  'about bottom',
  'cursor-probe ' + f(gi.labelX) + ' ' + f(gi.y),
  'cursor-probe ' + f(gi.pathX) + ' ' + f(gi.y),
  'click-at ' + f(gi.pathX) + ' ' + f(gi.y),
  'about status'
]
fs.writeFileSync(scriptFile, script.join('\n') + '\n')
NODE
ADC_MISS_XDG="$ADC_DIR/missing-xdg"
ADC_MISS_PATH="$ADC_MISS_XDG/trich/init.json"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_MISS_XDG" timeout 30 "$BIN" \
  --socket "$ADC_SOCK" --token-file "$ADC_TOKEN" --role edit \
  --work "$ADC_WORK" --profile-config "$ADC_DIR/profile.json" \
  --exit-after-ready --script "$ADC_DIR/global-missing-script.txt" \
  --ppm "$ADC_DIR/global-missing.ppm" --width 800 --height 400 \
  >"$ADC_DIR/global-missing.out" 2>"$ADC_DIR/global-missing.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC missing global init host rc=$rc" >&2
  cat "$ADC_DIR/global-missing.out" "$ADC_DIR/global-missing.err" >&2 || true
  exit 1
}
grep -Fq "info about_line index=21 text=\"  Global Init: $ADC_MISS_PATH\" source=key" "$ADC_DIR/global-missing.out" || {
  echo "test: ADC missing global init path row not shown" >&2
  grep 'about_line' "$ADC_DIR/global-missing.out" >&2 || true
  exit 1
}
grep -Fq "info about_link action=select source=pointer region=link target=global_init kind=file line=21 path=\"$ADC_MISS_PATH\" ok=0 response_ok=0 code=event_failed" "$ADC_DIR/global-missing.out" || {
  echo "test: ADC missing global init click not structured denial" >&2
  grep 'about_link' "$ADC_DIR/global-missing.out" >&2 || true
  exit 1
}
grep -q '^info host_yell .*op=open-file .*code=event_failed ' "$ADC_DIR/global-missing.out" || {
  echo "test: ADC missing global init click missing yell" >&2
  grep 'host_yell' "$ADC_DIR/global-missing.out" >&2 || true
  exit 1
}
grep -q '^info about_status active=1 .*source=script$' "$ADC_DIR/global-missing.out" || {
  echo "test: ADC missing global init left About unusable" >&2
  grep 'about_status' "$ADC_DIR/global-missing.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default .* source=probe ' "$ADC_DIR/global-missing.out" || {
  echo "test: ADC global init missing label cursor not default" >&2
  grep 'host_cursor' "$ADC_DIR/global-missing.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer .* source=probe ' "$ADC_DIR/global-missing.out" || {
  echo "test: ADC global init missing link cursor not pointer" >&2
  grep 'host_cursor' "$ADC_DIR/global-missing.out" >&2 || true
  exit 1
}
if grep -Fq "$ADC_TOKEN_VALUE" "$ADC_DIR/global-missing.out" "$ADC_DIR/global-missing.err" \
   || grep -Fq "TOP_SECRET_VALUE" "$ADC_DIR/global-missing.out" "$ADC_DIR/global-missing.err"; then
  echo "test: ADC missing global init leaked token/secret" >&2; exit 1
fi

kill -0 "$SVC_PID" 2>/dev/null || { echo "test: ADC service died" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$ADC_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$ADC_SOCK" --token-file "$ADC_TOKEN" --role command \
  --session ses_adc_quit <"$ADC_DIR/quit.jsonl" >"$ADC_DIR/quit.out" 2>"$ADC_DIR/quit.err"
set +e; wait "$SVC_PID"; rc=$?; set -e; SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: ADC quit rc=$rc" >&2; exit 1; }

# ---------------- core/no-service About + Describe Cmd ----------------
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_XDG" timeout 25 "$BIN" \
  --exit-after-ready --text "core about" \
  --send-key C-h --send-key a --send-key Escape \
  --send-key C-h --send-key C-a --send-key q \
  --send-key C-h --send-key a --ppm "$TMP/core-about.ppm" \
  --width 800 --height 400 >"$TMP/core-about.out" 2>"$TMP/core-about.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC core about rc=$rc" >&2
  cat "$TMP/core-about.out" "$TMP/core-about.err" >&2 || true
  exit 1
}
grep -q '^info about_open ok=1 active=1 .*source=key$' "$TMP/core-about.out" || {
  echo "test: ADC core about open missing" >&2; cat "$TMP/core-about.out" >&2; exit 1
}
grep -q 'info about_line .*Backend: slice core' "$TMP/core-about.out" || {
  echo "test: ADC core about backend missing" >&2; cat "$TMP/core-about.out" >&2; exit 1
}
grep -Fq "info about_line index=20 text=\"  Global Init: $ADC_GLOBAL_INIT\" source=key" "$TMP/core-about.out" || {
  echo "test: ADC core about global init path missing" >&2
  grep 'about_line' "$TMP/core-about.out" >&2 || true
  exit 1
}
grep -q 'info about_close action=close .*source=key' "$TMP/core-about.out" || {
  echo "test: ADC core about Escape close missing" >&2; cat "$TMP/core-about.out" >&2; exit 1
}
grep -q 'info about_close action=bury .*source=key' "$TMP/core-about.out" || {
  echo "test: ADC core about q bury missing" >&2; cat "$TMP/core-about.out" >&2; exit 1
}
[ "$(grep -c '^info about_open ok=1' "$TMP/core-about.out")" -eq 3 ] || {
  echo "test: ADC core about open count wrong" >&2; cat "$TMP/core-about.out" >&2; exit 1
}
check_ppm_ink "$TMP/core-about.ppm" 800 400 100

# Core/no-service About pointer geometry: links still paint/cursor as hand, but
# clicks log a safe no_service no-op with no request/state mutation.
node - "$TMP/core-about.out" "$TMP/core-link-script.txt" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)$/m)
if (!vp) throw new Error('core missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const statusTop = Number(vp[7])
const aboutMap = new Map()
for (const m of text.matchAll(/^info about_line index=(\d+) text="(.*)" source=key$/gm))
  aboutMap.set(Number(m[1]), m[2])
if (!aboutMap.size) throw new Error('core missing about lines')
const lineCount = aboutMap.size
const rows = Math.max(1, Math.floor((statusTop - top) / lineH))
const scroll = Math.max(0, lineCount - rows)
const textX0 = 8 * scale + 4 * scale
const xAtCol = col => (textX0 + (col + 0.5) * cell) / scale
const yAtLine = idx => (top + (idx - scroll + 0.5) * lineH) / scale
let app = null
for (const [ i, t ] of aboutMap) {
  if (t.startsWith('  App Dir: ')) app = { idx: i, text: t }
}
if (!app) throw new Error('core missing App Dir row')
const pathStart = app.text.indexOf(': ') + 2
const f = n => n.toFixed(3)
const script = [
  'key C-h',
  'key a',
  'about bottom',
  'cursor-probe ' + f(xAtCol(4)) + ' ' + f(yAtLine(app.idx)),
  'cursor-probe ' + f(xAtCol(pathStart + 2)) + ' ' + f(yAtLine(app.idx)),
  'click-at ' + f(xAtCol(pathStart + 2)) + ' ' + f(yAtLine(app.idx)),
  'about status'
]
fs.writeFileSync(scriptFile, script.join('\n') + '\n')
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$ADC_XDG" timeout 25 "$BIN" \
  --exit-after-ready --text "core about links" --script "$TMP/core-link-script.txt" \
  --width 800 --height 400 >"$TMP/core-link.out" 2>"$TMP/core-link.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC core about links rc=$rc" >&2
  cat "$TMP/core-link.out" "$TMP/core-link.err" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default .* source=probe ' "$TMP/core-link.out" || {
  echo "test: ADC core about label cursor not default" >&2
  grep 'host_cursor' "$TMP/core-link.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer .* source=probe ' "$TMP/core-link.out" || {
  echo "test: ADC core about link cursor not pointer" >&2
  grep 'host_cursor' "$TMP/core-link.out" >&2 || true
  exit 1
}
grep -q '^info about_link action=noop source=pointer region=link target=app_dir kind=dir line=23 path=".*" ok=0 response_ok=0 code=no_service reason=no_service no_mutation=1$' "$TMP/core-link.out" || {
  echo "test: ADC core about link click not safe no_service noop" >&2
  grep 'about_link' "$TMP/core-link.out" >&2 || true
  exit 1
}
grep -q '^info about_status active=1 .*source=script$' "$TMP/core-link.out" || {
  echo "test: ADC core about still not active after noop" >&2
  cat "$TMP/core-link.out" >&2 || true
  exit 1
}
if grep -q '^info window_request ' "$TMP/core-link.out"; then
  echo "test: ADC core about link sent service request" >&2
  cat "$TMP/core-link.out" >&2
  exit 1
fi

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --exit-after-ready --text "core describe cancel" \
  --send-key C-h --send-key c --send-key Escape \
  --width 800 --height 400 >"$TMP/core-cancel.out" 2>"$TMP/core-cancel.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC core describe cancel rc=$rc" >&2
  cat "$TMP/core-cancel.out" "$TMP/core-cancel.err" >&2 || true
  exit 1
}
grep -q '^info describe_command_prompt active=1 mode=core context=core event=open source=key$' "$TMP/core-cancel.out" || {
  echo "test: ADC core describe prompt missing" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
}
grep -q '^info host_prompt_result kind=describe-command action=cancel command="" ok=1 source=prompt context=core result=cancel no_mutation=1$' "$TMP/core-cancel.out" || {
  echo "test: ADC core describe cancel result missing" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
}
if grep -q '^info describe_command_open ' "$TMP/core-cancel.out"; then
  echo "test: ADC core cancel opened describe view" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
fi

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --exit-after-ready --text "core describe select" \
  --send-key C-h --send-key c --send-key a --send-key b --send-key o \
  --send-key u --send-key t --send-key Enter \
  --ppm "$TMP/core-dcmd.ppm" --width 800 --height 400 \
  >"$TMP/core-select.out" 2>"$TMP/core-select.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: ADC core describe select rc=$rc" >&2
  cat "$TMP/core-select.out" "$TMP/core-select.err" >&2 || true
  exit 1
}
grep -q '^info describe_command_open ok=1 active=1 .*command="about" .*source=prompt$' "$TMP/core-select.out" || {
  echo "test: ADC core describe select open missing" >&2; cat "$TMP/core-select.out" >&2; exit 1
}
grep -q 'info describe_command_line .*text="Command: about"' "$TMP/core-select.out" || {
  echo "test: ADC core describe command field missing" >&2; cat "$TMP/core-select.out" >&2; exit 1
}
grep -q 'info describe_command_line .*text="Contexts: service,core"' "$TMP/core-select.out" || {
  echo "test: ADC core describe contexts missing" >&2; cat "$TMP/core-select.out" >&2; exit 1
}
if grep -q '^info window_request ' "$TMP/core-select.out"; then
  echo "test: ADC core describe view sent service request" >&2; cat "$TMP/core-select.out" >&2; exit 1
fi
check_ppm_ink "$TMP/core-dcmd.ppm" 800 400 100

echo "test: PASS M8-T24 about buffer + describe command (C-h a/C-h C-a/C-h c) service/Dir/Code/core"
