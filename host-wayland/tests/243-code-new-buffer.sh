#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 243. New Code Session is a persistent multi-instance builtin buffer (not a
# modal overlay): per-directory drafts switch away/back without loss, appear
# in the Buffers list, C-g/Escape never discard input, restore preserves
# drafts, and successful submit consumes only the submitted buffer.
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
buffers open
buffers status
buffers close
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
function blank() { return { lines: [], reqs: [], prompts: [], statuses: [], buffers: [], items: [] } }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info buffers_list ')) pending.buffers.push(line)
  else if (line.startsWith('info buffers_item ')) pending.items.push(line)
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
// Reopening New Code Session for alpha focuses existing draft A rather than
// creating another record; no new code-session request.
none(step(13).reqs, /op=code-session /, 'reused alpha draft created a Code session')
if (!/active_kind=builtin active_title="New Code Session"/.test(step(13).line))
  fail('alpha draft not focused: ' + step(13).line)
one(step(13).prompts, /kind=code-new .*text="alpha draft" event=open$/, 'alpha draft preserved across dir switch')
// Buffers list includes both separate New Code Session buffers (with dirs).
const items = step(15).items.join('\n')
if ((items.match(/kind=builtin mode=New Code /g) || []).length !== 2)
  fail('buffers list missing two New Code Session rows: ' + items)
// Service view has two independent code-new drafts with preserved titles.
const q = Fs.readFileSync(process.argv[3], 'utf8').trim().split('\n').map(l => JSON.parse(l))
const vres = q.find(x => x.id === 'v')
if (!vres || !vres.ok) fail('service view query failed')
const cns = vres.view.views.filter(e => e.kind === 'builtin' && e.surface === 'code-new')
if (cns.length !== 2) fail('service code-new views=' + cns.length + ' want 2')
const drafts = cns.map(e => e.builtin.draft).sort()
if (drafts[0] !== 'alpha draft' || drafts[1] !== 'beta draft')
  fail('draft texts mismatch: ' + JSON.stringify(drafts))
const dirs = cns.map(e => Fs.realpathSync(e.current_dir)).sort()
if (!dirs.includes(alpha) || !dirs.includes(beta))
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
const alpha = Fs.realpathSync(process.argv[3])
const beta = Fs.realpathSync(process.argv[4])
const cns = vres.view.views.filter(e => e.kind === 'builtin' && e.surface === 'code-new')
if (cns.length !== 2) { console.error('restored code-new count ' + cns.length); process.exit(1) }
let a = '', b = ''
for (const e of cns) {
  const d = Fs.realpathSync(e.current_dir)
  if (d === alpha) a = e.id
  else if (d === beta) b = e.id
}
if (!a || !b) { console.error('restored dirs mismatch'); process.exit(1) }
process.stdout.write(a + ' ' + b)
NODE
)
CN_AID=${CN_IDS%% *}
CN_BID=${CN_IDS##* }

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
node - "$CN_DIR/run2.out" "$CN_DIR/svc2.out" "$CN_AID" "$CN_BID" <<'NODE'
const Fs = require('fs')
function fail(m) { console.error('test: 243 restore ' + m); process.exit(1) }
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() { return { lines: [], reqs: [], prompts: [], items: [], buffers: [] } }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info buffers_item ')) pending.items.push(line)
  else if (line.startsWith('info buffers_list ')) pending.buffers.push(line)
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
one(step(3).prompts, /kind=code-new .*text="alpha draft" event=open$/, 'restored alpha draft text')
// Submit consumes only alpha draft and creates a Code session from its title.
one(step(4).reqs, /op=code-session .*"action":"create","title":"alpha draft"/, 'alpha submit create')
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
if (Fs.readFileSync(process.argv[2], 'utf8').includes('CN_TOKEN_SENTINEL_243'))
  fail('token leaked')
console.log('  code-new restore/submit-consume assertions PASS')
NODE

echo "test: PASS code-new persistent multi-instance buffer (switch/C-g/restore/Buffers/submit-consume)"
