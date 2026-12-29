#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 243. New Code Session is a persistent multi-instance builtin buffer (not a
# modal overlay): every invocation creates a fresh separate buffer, drafts
# switch panes/buffers without loss (including peer-pane rendering), appear in
# the Buffers list, C-g/Escape never discard input, restore preserves drafts,
# and successful submit consumes only the submitted buffer.
CN_DIR="$TMP/code-new-buf"
CN_RT="$CN_DIR/runtime"
CN_WORK="$CN_DIR/work"
CN_ALPHA="$CN_WORK/alpha"
CN_BETA="$CN_WORK/beta"
CN_SOCK="$CN_RT/context.sock"
CN_TOKEN="$CN_RT/token"
CN_RESTORE="$CN_DIR/restore.json"
CN_FIXTURE="$CN_DIR/empty.events.jsonl"
CN_STEPS="$CN_DIR/steps"
mkdir -p "$CN_RT" "$CN_ALPHA" "$CN_BETA" "$CN_STEPS"
chmod 700 "$CN_RT"
printf '{"type":"server.connected","data":{}}\n' >"$CN_FIXTURE"

"$GO_WRAPPER" --service socket --runtime-dir "$CN_RT" --work "$CN_WORK" \
  --context-id ctx-code-new-buf --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CN_FIXTURE" --restore-file "$CN_RESTORE" \
  >"$CN_DIR/svc.out" 2>"$CN_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CN_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 243 service exited early" >&2
    cat "$CN_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CN_SOCK" ] || {
  echo "test: 243 socket missing" >&2
  cat "$CN_DIR/svc.err" >&2 || true
  exit 1
}
CN_TOKEN_VALUE=$(cat "$CN_TOKEN")

cat >"$CN_DIR/script1.txt" <<EOF
open-dir $CN_ALPHA
code-new Alpha Code
key n
text alpha draft
key C-g
open-dir $CN_BETA
code-new Beta Code
key n
text beta draft
key Escape
open-dir $CN_ALPHA
command run code
key n
click-at 757 29
click-at 700 29
key Home
key Enter
text third draft
buffers open
buffers status
buffers close
focus view-3
key C-x 2
focus view-6
command run pane next
text more
focus view-7
focus view-6
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$CN_SOCK" --token-file "$CN_TOKEN" --role edit \
  --work "$CN_WORK" --exit-after-ready --script "$CN_DIR/script1.txt" \
  --ppm-step-dir "$CN_STEPS" --ppm "$CN_DIR/run1.ppm" \
  --width 800 --height 400 --no-syntax >"$CN_DIR/run1.out" 2>"$CN_DIR/run1.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 243 host1 exited $rc" >&2
  cat "$CN_DIR/run1.out" "$CN_DIR/run1.err" >&2 || true
  exit 1
fi
if grep -q 'script_step .*response_ok=0' "$CN_DIR/run1.out"; then
  echo "test: 243 host1 rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$CN_DIR/run1.out" >&2 || true
  exit 1
fi

query_cn() {
  d="$CN_DIR/$1"
  mkdir -p "$d"
  printf '%s\n' '{"id":"v","op":"view"}' >"$d/q.jsonl"
  node "$AGENT_CLI" --socket "$CN_SOCK" --token-file "$CN_TOKEN" \
    --role command --session ses_cn_query <"$d/q.jsonl" \
    >"$d/q.out" 2>"$d/q.err"
}

query_cn live
node - "$CN_DIR/run1.out" "$CN_DIR/live/q.out" "$CN_ALPHA" "$CN_BETA" <<'NODE'
const Fs = require('fs')
function fail(m) { console.error('test: 243 ' + m); process.exit(1) }
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const alpha = Fs.realpathSync(process.argv[4])
const beta = Fs.realpathSync(process.argv[5])
const steps = {}
let pending = blank()
function blank() { return { lines: [], reqs: [], prompts: [], statuses: [], buffers: [], items: [], results: [] } }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info buffers_list ')) pending.buffers.push(line)
  else if (line.startsWith('info buffers_item ')) pending.items.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l))) fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
// C-g on a draft never closes/consumes it (no close-buffer/code-session).
none(step(5).reqs, /op=(close-buffer|code-session) /, 'C-g closed/submitted draft')
// Escape also only no-ops; beta draft persists.
none(step(10).reqs, /op=(close-buffer|code-session) /, 'Escape closed/submitted draft')
// New Code Session always opens a fresh separate buffer (no reuse even in same dir).
one(step(13).reqs, /op=builtin .*fields="action":"open","surface":"code-new"/, 'new draft open')
none(step(13).reqs, /op=code-session /, 'new draft created a Code session')
if (!/active_kind=builtin active_title="New Code Session"/.test(step(13).line))
  fail('third draft not focused: ' + step(13).line)
one(step(13).prompts, /kind=code-new .*text="" event=open$/, 'new draft starts empty')
// Agent/thinking controls on the draft modeline update its service draft state.
// Drafts default to mid, so one click cycles mid -> full.
one(step(14).reqs, /op=builtin .*"action":"update".*"thinking":"full"/, 'thinking control update mid->full')
one(step(15).prompts, /kind=code-agent-picker .*event=open$/, 'agent control picker open')
one(step(17).results, /kind=code-agent-picker action=submit agent=build ok=1/, 'agent picker submit build')
one(step(17).reqs, /op=builtin .*"action":"update".*"agent":"build"/, 'agent control update')
// Buffers list includes all three separate New Code Session buffers with robot icon.
const items = step(20).items.join('\n')
if ((items.match(/kind=builtin mode=New Code /g) || []).length !== 3)
  fail('buffers list missing three New Code Session rows: ' + items)
if ((items.match(/kind=builtin mode=New Code .*icon_name=robot/g) || []).length !== 3)
  fail('Buffers New Code rows missing robot icon: ' + items)
// Focused/pane switching loads each independent draft text.
one(step(22).prompts, /kind=code-new .*text="alpha draft" event=open$/, 'focus alpha draft loads text')
one(step(24).prompts, /kind=code-new .*text="beta draft" event=open$/, 'focus beta draft loads text')
one(step(25).prompts, /kind=code-new .*text="alpha draft" event=open$/, 'pane switch back restores alpha draft')
one(step(27).prompts, /kind=code-new .*text="third draft" event=open$/, 'focus third draft loads text')
one(step(28).prompts, /kind=code-new .*text="beta draft" event=open$/, 'beta draft unchanged after alpha edit')
// Modeline label is the home-short directory with robot agent icon and prompt model/enter meta.
const modelines = lines.filter(l => l.startsWith('info host_modeline ') &&
  /mode_key=code-new /.test(l))
if (!modelines.some(l => /icon=robot icon_kind=robot /.test(l) &&
    /label="[^"]*\/alpha"/.test(l)))
  fail('code-new modeline missing dir label/robot icon: ' + JSON.stringify(modelines.slice(-4)))
if (modelines.some(l => /label="New Code Session"/.test(l)))
  fail('code-new modeline still titled New Code Session')
if (!lines.some(l => /^info code_new_prompt_meta model="[^"]*" enter=1 source=render$/.test(l)))
  fail('code-new prompt model/enter meta render missing')
// Service view has three independent code-new drafts with preserved titles/controls.
const q = Fs.readFileSync(process.argv[3], 'utf8').trim().split('\n').map(l => JSON.parse(l))
const vres = q.find(x => x.id === 'v')
if (!vres || !vres.ok) fail('service view query failed')
const cns = vres.view.views.filter(e => e.kind === 'builtin' && e.surface === 'code-new')
if (cns.length !== 3) fail('service code-new views=' + cns.length + ' want 3')
const drafts = cns.map(e => e.builtin.draft).sort()
if (drafts[0] !== 'alpha draftmore' || drafts[1] !== 'beta draft' ||
    drafts[2] !== 'third draft')
  fail('draft texts mismatch: ' + JSON.stringify(drafts))
const alphaDraft = cns.find(e => e.builtin.draft === 'alpha draftmore')
const betaDraft = cns.find(e => e.builtin.draft === 'beta draft')
const third = cns.find(e => e.builtin.draft === 'third draft')
if (!alphaDraft || alphaDraft.builtin.thinking !== 'mid')
  fail('alpha draft default thinking mismatch: ' + JSON.stringify(alphaDraft))
if (!betaDraft || betaDraft.builtin.thinking !== 'mid')
  fail('beta draft default thinking mismatch: ' + JSON.stringify(betaDraft))
if (!third || third.builtin.agent !== 'build' || third.builtin.thinking !== 'full')
  fail('third draft agent/thinking state mismatch: ' + JSON.stringify(third))
const dirs = cns.map(e => Fs.realpathSync(e.current_dir)).sort()
if (dirs.filter(d => d === alpha).length !== 2 || dirs.filter(d => d === beta).length !== 1)
  fail('draft dirs mismatch: ' + JSON.stringify(dirs))
console.log('  code-new multi-draft/C-g/Escape/persist/Buffers assertions PASS')
NODE

# Save restore and restart the service; drafts must restore.
cat >"$CN_DIR/save.jsonl" <<'JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
JSON
node "$AGENT_CLI" --socket "$CN_SOCK" --token-file "$CN_TOKEN" \
  --role command --session ses_cn_save <"$CN_DIR/save.jsonl" \
  >"$CN_DIR/save.out" 2>"$CN_DIR/save.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 243 service save quit rc=$rc" >&2; cat "$CN_DIR/svc.err" >&2 || true; exit 1; }
[ -s "$CN_RESTORE" ] || { echo "test: 243 restore file missing" >&2; exit 1; }

"$GO_WRAPPER" --service socket --runtime-dir "$CN_RT" --work "$CN_WORK" \
  --context-id ctx-code-new-buf --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CN_FIXTURE" --restore-file "$CN_RESTORE" \
  >"$CN_DIR/svc2.out" 2>"$CN_DIR/svc2.err" &
SVC_PID=$!
i=0
while [ ! -S "$CN_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 243 restored service exited early" >&2
    cat "$CN_DIR/svc2.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CN_SOCK" ] || { echo "test: 243 restored socket missing" >&2; exit 1; }

query_cn restored
CN_IDS=$(node - "$CN_DIR/restored/q.out" "$CN_ALPHA" "$CN_BETA" <<'NODE'
const Fs = require('fs')
const q = Fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').map(l => JSON.parse(l))
const vres = q.find(x => x.id === 'v')
if (!vres || !vres.ok) { console.error('missing view response'); process.exit(1) }
const cns = vres.view.views.filter(e => e.kind === 'builtin' && e.surface === 'code-new')
if (cns.length !== 3) { console.error('restored code-new count ' + cns.length); process.exit(1) }
let a = '', b = '', c = ''
for (const e of cns) {
  const d = e.builtin && e.builtin.draft
  if (d === 'alpha draftmore') a = e.id
  else if (d === 'beta draft') b = e.id
  else if (d === 'third draft') c = e.id
}
if (!a || !b || !c) { console.error('restored draft ids mismatch'); process.exit(1) }
const third = cns.find(e => e.id === c)
if (!third || third.builtin.agent !== 'build' || third.builtin.thinking !== 'full') {
  console.error('restored third draft agent/thinking mismatch'); process.exit(1)
}
process.stdout.write(a + ' ' + b + ' ' + c)
NODE
)
set -- $CN_IDS
CN_AID=$1
CN_BID=$2
CN_CID=$3

cat >"$CN_DIR/script2.txt" <<EOF
buffers open
buffers select $CN_AID
buffers activate
key Enter
buffers open
buffers status
buffers select $CN_BID
buffers activate
key Enter
buffers open
buffers select $CN_CID
buffers activate
key Enter
key C-x 1
key n
text enter click
cursor-probe 780 50
pointer-enter 780 50
cursor-probe 780 50
pointer-leave
pointer-enter 300 50
cursor-probe 300 50
pointer-enter 780 50
click-at 780 50
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$CN_SOCK" --token-file "$CN_TOKEN" --role edit \
  --work "$CN_WORK" --exit-after-ready --script "$CN_DIR/script2.txt" \
  --ppm "$CN_DIR/run2.ppm" --width 800 --height 400 --no-syntax \
  >"$CN_DIR/run2.out" 2>"$CN_DIR/run2.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 243 host2 exited $rc" >&2
  cat "$CN_DIR/run2.out" "$CN_DIR/run2.err" >&2 || true
  exit 1
fi
if grep -q 'script_step .*response_ok=0' "$CN_DIR/run2.out"; then
  echo "test: 243 host2 rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$CN_DIR/run2.out" >&2 || true
  exit 1
fi
node - "$CN_DIR/run2.out" "$CN_DIR/svc2.out" "$CN_AID" "$CN_BID" "$CN_CID" <<'NODE'
const Fs = require('fs')
function fail(m) { console.error('test: 243 restore ' + m); process.exit(1) }
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() { return { lines: [], reqs: [], prompts: [], items: [], buffers: [],
  cursors: [], ptr: [], codeNew: [], results: [] } }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info buffers_item ')) pending.items.push(line)
  else if (line.startsWith('info buffers_list ')) pending.buffers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info prompt_pointer ')) pending.ptr.push(line)
  else if (line.startsWith('info code_new ')) pending.codeNew.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list))
}
// Activating restored alpha draft loads its saved text from the service.
if (!/active_kind=builtin active_title="New Code Session"/.test(step(3).line))
  fail('restored alpha draft not focused: ' + step(3).line)
one(step(3).prompts, /kind=code-new .*text="alpha draftmore" event=open$/, 'restored alpha draft text')
// Submit consumes only alpha draft and creates a Code session from its title.
one(step(4).reqs, /op=code-session .*"action":"create","title":"alpha draftmore"/, 'alpha submit create')
one(step(4).reqs, /op=close-buffer .*"view":"view-[0-9]+"/, 'alpha draft consumed')
// Buffers list after submit still contains beta draft (and no alpha draft).
const items = step(6).items.join('\n')
if (items.includes('view="' + process.argv[4] + '"'))
  fail('consumed alpha draft still listed: ' + items)
if (!items.includes('view="' + process.argv[5] + '"'))
  fail('beta draft missing after alpha submit: ' + items)
// Activating beta draft shows its preserved text; Enter consumes it too.
if (!/active_kind=builtin active_title="New Code Session"/.test(step(8).line))
  fail('restored beta draft not focused: ' + step(8).line)
one(step(8).prompts, /kind=code-new .*text="beta draft" event=open$/, 'restored beta draft text')
one(step(9).reqs, /op=code-session .*"action":"create","title":"beta draft"/, 'beta submit create')
// Third restored draft keeps its agent/thinking and applies them on create.
if (!/active_kind=builtin active_title="New Code Session"/.test(step(12).line))
  fail('restored third draft not focused: ' + step(12).line)
one(step(12).prompts, /kind=code-new .*text="third draft" event=open$/, 'restored third draft text')
one(step(13).reqs, /op=code-session .*"action":"create","title":"third draft","agent":"build"/, 'third submit create agent=build')
one(step(13).reqs, /op=code-config .*fields="action":"thinking".*"mode":"full"/, 'third submit thinking full')
one(step(13).reqs, /op=close-buffer .*"view":"view-[0-9]+"/, 'third draft consumed')
// Enter icon on the draft prompt has a hand cursor and submits on click.
one(step(14).reqs, /op=pane .*"action":"max"/, 'maximize pane before enter click')
if (!/active_kind=builtin active_title="New Code Session"/.test(step(15).line))
  fail('fresh draft after n not focused: ' + step(15).line)
if (!step(17).cursors.some(l => /^info host_cursor kind=pointer .* source=probe /.test(l)))
  fail('code-new enter icon pointer probe missing: ' + JSON.stringify(step(17).cursors))
if (!step(19).cursors.some(l => /^info host_cursor kind=pointer .* source=probe /.test(l)))
  fail('code-new enter icon hover pointer probe missing: ' + JSON.stringify(step(19).cursors))
if (!step(22).cursors.some(l => /^info host_cursor kind=default .* source=probe /.test(l)))
  fail('code-new non-enter prompt pointer should be default: ' + JSON.stringify(step(22).cursors))
one(step(24).ptr, /^info prompt_pointer kind=code-new action=activate source=pointer row=0 index=-1 count=0 reason=enter$/, 'code-new enter click activate')
one(step(24).codeNew, /^info code_new action=submit source=pointer view=view-[0-9]+ click=enter$/, 'code-new enter click submit')
one(step(24).reqs, /op=code-session .*"action":"create","title":"enter click"/, 'code-new enter click create request')
one(step(24).results, /kind=code-new action=submit mounts=0 ok=1 response_ok=1 code= no_mutation=0/, 'code-new enter click submit result')
if (Fs.readFileSync(process.argv[2], 'utf8').includes('CN_TOKEN_SENTINEL_243'))
  fail('token leaked')
console.log('  code-new restore/submit-consume/enter-click assertions PASS')
NODE

echo "test: PASS code-new persistent multi-instance buffer (switch/C-g/restore/Buffers/submit-consume)"
