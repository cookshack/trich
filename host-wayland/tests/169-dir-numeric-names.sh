#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Focused Dir numeric/leading-zero byte-exact names: existing sibling `2`
# must not block literal `02`/`002` via host `+` mkdir prompt (`text 02`),
# dir create `02.txt`, nested `parent/02`, absolute Dir `03` beside `3`,
# rename/copy destinations, true exact-collision already_exists refusals,
# exact listing/status/header names, and token non-leak.
HNN_DIR="$TMP/dir-numeric-names"
HNN_RUNTIME="$HNN_DIR/runtime"
HNN_WORK="$HNN_DIR/work"
HNN_SOCK="$HNN_RUNTIME/context.sock"
HNN_TOKEN="$HNN_RUNTIME/token"
HNN_STEPS="$HNN_DIR/steps"
HNN_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$HNN_RUNTIME" "$HNN_WORK/2" "$HNN_WORK/3" "$HNN_WORK/4" \
  "$HNN_WORK/5" "$HNN_WORK/parent" "$HNN_STEPS"
chmod 700 "$HNN_RUNTIME"
printf 'two\n' >"$HNN_WORK/2.txt"
printf 'nested-two\n' >"$HNN_WORK/parent/2"
"$GO_WRAPPER" --service socket --runtime-dir "$HNN_RUNTIME" \
  --work "$HNN_WORK" --context-id ctx-host-dir-numeric --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$HNN_FIXTURE" \
  >"$HNN_DIR/svc.out" 2>"$HNN_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$HNN_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: Dir numeric socket service exited early" >&2
    cat "$HNN_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$HNN_SOCK" ] || {
  echo "test: Dir numeric context socket did not appear" >&2
  cat "$HNN_DIR/svc.err" >&2 || true
  exit 1
}
HNN_TOKEN_VALUE=$(cat "$HNN_TOKEN")
cat >"$HNN_DIR/script.txt" <<EOF
open-dir .
key +
text 02
key Enter
key +
text 002
key Enter
key +
text 2
key Enter
command run create file
text 02.txt
key Enter
command run create file
text 2.txt
key Enter
dir mkdir parent/02
dir create parent/02.txt nested
dir rename 002 020
dir rename 020 2
dir copy 02 0202 recursive
dir copy 02 2 recursive
dir refresh
dir clear-marks
dir mark $HNN_WORK/02
dir mark $HNN_WORK/020
dir mark $HNN_WORK/0202
dir mark $HNN_WORK/2
dir mark $HNN_WORK/02.txt
open-dir $HNN_WORK
key +
text 03
key Enter
dir refresh
dir clear-marks
dir mark $HNN_WORK/03
dir mark $HNN_WORK/3
key +
rawkey 11 down
rawkey 11 up
rawkey 5 down
rawkey 5 up
key Enter
dir refresh
dir mark $HNN_WORK/04
key +
clipboard set 05
key C-y
key Enter
dir refresh
dir mark $HNN_WORK/05
key +
text 02
key Enter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 40 "$BIN" --socket "$HNN_SOCK" --token-file "$HNN_TOKEN" --role edit \
  --exit-after-ready --script "$HNN_DIR/script.txt" \
  --ppm-step-dir "$HNN_STEPS" --ppm "$HNN_DIR/numeric.ppm" \
  --width 800 --height 400 >"$HNN_DIR/run.out" 2>"$HNN_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: Dir numeric host exited $rc" >&2
  cat "$HNN_DIR/run.out" "$HNN_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$HNN_DIR/run.err" || {
  echo "test: Dir numeric host missing ready stage" >&2
  cat "$HNN_DIR/run.err" >&2 || true
  exit 1
}
HNN_DIR="$HNN_DIR" HNN_WORK="$HNN_WORK" \
HNN_TOKEN_VALUE="$HNN_TOKEN_VALUE" node - "$HNN_DIR/run.out" <<'NODE'
const fs = require('fs')
const work = process.env.HNN_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
const blank = () => ({
  reqs: [], prompts: [], errors: [], statuses: [], listings: [],
  responses: [], dirresp: [], dirops: [], results: [], commands: []
})
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_dir_response ')) pending.dirresp.push(line)
  else if (line.startsWith('info host_dir_op ')) pending.dirops.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: Dir numeric ' + msg); process.exit(1) }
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
function listingSelection(n) {
  return field(listing(n), 'selection')
}
function listingMarks(n) {
  return field(listing(n), 'marks').split(',').filter(Boolean)
}
function eq(got, want, msg) {
  if (got !== want)
    fail(msg + ': got ' + JSON.stringify(got) + ' want ' + JSON.stringify(want))
}
function req(n, re, desc) {
  one(step(n).reqs, re, desc || ('step ' + n + ' request'))
}
const failed = new Set([10, 16, 20, 22, 54])
const requested = new Set([4, 7, 10, 13, 16, 17, 18, 19, 20, 21, 22, 23,
  24, 25, 26, 27, 28, 29, 30, 33, 34, 35, 36, 37, 43, 44, 45, 49, 50, 51,
  54])
for (let n = 1; n <= 54; n++) {
  if (!requested.has(n)) continue
  const st = step(n)
  if (failed.has(n)) {
    if (!/response_ok=0 response_code=already_exists /.test(st.line))
      fail('step ' + n + ' expected already_exists: ' + st.line)
  }
  else if (!/response_ok=1 /.test(st.line))
    fail('step ' + n + ' unexpected response_ok: ' + st.line)
}
one(step(2).prompts, new RegExp('kind=dir-mkdir target=' + wesc + ' .*text="" event=open$'), '+ mkdir prompt open')
one(step(3).prompts, /kind=dir-mkdir .*text="02" event=edit$/, '+ mkdir typed 02')
one(step(4).prompts, /kind=dir-mkdir .*text="02" event=submit$/, '+ mkdir submit 02')
req(4, /op=dir .*"action":"mkdir","name":"02"/, 'mkdir 02 request')
one(step(7).prompts, /kind=dir-mkdir .*text="002" event=submit$/, '+ mkdir submit 002')
req(7, /op=dir .*"action":"mkdir","name":"002"/, 'mkdir 002 request')
one(step(10).prompts, /kind=dir-mkdir .*text="2" event=submit$/, '+ mkdir submit 2 existing')
req(10, /op=dir .*"action":"mkdir","name":"2"/, 'mkdir 2 existing request')
one(step(10).responses, /ok=0 .*code=already_exists/, 'mkdir 2 existing response')
one(step(13).prompts, /kind=dir-create .*text="02.txt" event=submit$/, 'create 02.txt submit')
req(13, /op=dir .*"action":"create","name":"02\.txt"/, 'create 02.txt request')
one(step(16).prompts, /kind=dir-create .*text="2\.txt" event=submit$/, 'create 2.txt existing submit')
req(16, /op=dir .*"action":"create","name":"2\.txt"/, 'create 2.txt existing request')
one(step(16).responses, /ok=0 .*code=already_exists/, 'create 2.txt existing response')
req(17, /op=dir .*"action":"mkdir","name":"parent\/02"/, 'nested mkdir parent/02 request')
req(18, /op=dir .*"action":"create","name":"parent\/02\.txt"/, 'nested create parent/02.txt request')
req(19, /op=dir .*"action":"rename","from":"002","to":"020"/, 'rename 002->020 request')
req(20, /op=dir .*"action":"rename","from":"020","to":"2"/, 'rename 020->2 request')
one(step(20).responses, /ok=0 .*code=already_exists/, 'rename 020->2 existing response')
req(21, /op=dir .*"action":"copy","from":"02","to":"0202","recursive":true/, 'copy 02->0202 request')
req(22, /op=dir .*"action":"copy","from":"02","to":"2","recursive":true/, 'copy 02->2 request')
one(step(22).responses, /ok=0 .*code=already_exists/, 'copy 02->2 existing response')
one(step(4).dirops, new RegExp('host_dir_op action=mkdir source=prompt target="' + wesc + '/02" .*ok=1 response_ok=1 code= '), 'mkdir 02 host_dir_op')
one(step(4).results, new RegExp('host_prompt_result kind=dir-mkdir action=submit target="' + wesc + '/02" ok=1 response_ok=1 code='), 'mkdir 02 prompt result')
eq(field(listing(4), 'entries'), '7', 'after 02 entry count')
eq(listingSelection(4), work + '/02', 'mkdir 02 selected exact name')
one(step(7).dirops, new RegExp('host_dir_op action=mkdir source=prompt target="' + wesc + '/002" .*ok=1 response_ok=1 code= '), 'mkdir 002 host_dir_op')
one(step(7).results, new RegExp('host_prompt_result kind=dir-mkdir action=submit target="' + wesc + '/002" ok=1 response_ok=1 code='), 'mkdir 002 prompt result')
eq(field(listing(7), 'entries'), '8', 'after 002 entry count')
eq(listingSelection(7), work + '/002', 'mkdir 002 selected exact name')
one(step(10).dirops, /host_dir_op action=mkdir source=prompt target="2" .*ok=1 response_ok=0 code=already_exists/, 'mkdir 2 existing host_dir_op')
one(step(10).results, /host_prompt_result kind=dir-mkdir action=submit target="2" ok=1 response_ok=0 code=already_exists/, 'mkdir 2 existing prompt result')
one(step(13).dirops, new RegExp('host_dir_op action=create source=prompt target="' + wesc + '/02\\.txt" .*ok=1 response_ok=1 code= '), 'create 02.txt host_dir_op')
one(step(13).results, new RegExp('host_prompt_result kind=dir-create action=submit target="' + wesc + '/02\\.txt" ok=1 response_ok=1 code='), 'create 02.txt prompt result')
eq(listingSelection(13), work + '/02.txt', 'create 02.txt selected exact name')
one(step(16).dirops, /host_dir_op action=create source=prompt target="2\.txt" .*ok=1 response_ok=0 code=already_exists/, 'create 2.txt existing host_dir_op')
one(step(16).results, /host_prompt_result kind=dir-create action=submit target="2\.txt" ok=1 response_ok=0 code=already_exists/, 'create 2.txt existing prompt result')
one(step(19).dirresp, new RegExp('service_dir_response .*action=rename .*target="' + wesc + '/020".*ok=1|service_dir_response .*ok=1 .*action=rename .*target="' + wesc + '/020"'), 'rename 002->020 service response')
one(step(20).responses, /ok=0 .*code=already_exists/, 'rename 020->2 service error')
one(step(21).dirresp, new RegExp('service_dir_response .*ok=1 .*action=copy .*target="' + wesc + '/0202"'), 'copy 02->0202 service response')
one(step(22).responses, /ok=0 .*code=already_exists/, 'copy 02->2 service error')
eq(field(listing(23), 'entries'), '10', 'relative listing entry count')
for (const [n, rel] of [[25, '02'], [26, '020'], [27, '0202'], [28, '2'], [29, '02.txt']]) {
  req(n, new RegExp('"action":"mark","path":"' + wesc + '/'), 'mark exact ' + rel)
  const marks = listingMarks(n)
  if (!marks.includes(work + '/' + rel))
    fail('marks at step ' + n + ' missing exact ' + rel + ': ' + JSON.stringify(marks))
}
const relMarks = listingMarks(29)
for (const rel of ['02', '020', '0202', '2', '02.txt']) {
  if (!relMarks.includes(work + '/' + rel))
    fail('relative marks missing exact ' + rel + ': ' + JSON.stringify(relMarks))
}
if (relMarks.some(m => m.endsWith('/002')))
  fail('relative marks kept renamed 002: ' + JSON.stringify(relMarks))
one(step(31).prompts, new RegExp('kind=dir-mkdir target=' + wesc + ' .*event=open$'), 'absolute Dir + mkdir prompt open')
one(step(32).prompts, /kind=dir-mkdir .*text="03" event=edit$/, 'absolute Dir + mkdir typed 03')
one(step(33).prompts, /kind=dir-mkdir .*text="03" event=submit$/, 'absolute Dir + mkdir submit 03')
req(33, /op=dir .*"action":"mkdir","name":"03"/, 'absolute Dir mkdir 03 request')
eq(field(listing(33), 'entries'), '11', 'absolute listing entry count')
eq(listingSelection(33), work + '/03', 'mkdir 03 selected exact name')
for (const [n, rel] of [[36, '03'], [37, '3']]) {
  const marks = listingMarks(n)
  if (!marks.includes(work + '/' + rel))
    fail('absolute marks at step ' + n + ' missing exact ' + rel + ': ' + JSON.stringify(marks))
}
if (!new RegExp('active_title="Dir ' + wesc + '"').test(step(30).line))
  fail('absolute Dir title exact missing: ' + step(30).line)
one(step(43).prompts, /kind=dir-mkdir .*text="04" event=submit$/, 'rawkey typed 04 submit')
req(43, /op=dir .*"action":"mkdir","name":"04"/, 'rawkey mkdir 04 request')
one(step(43).results, new RegExp('host_prompt_result kind=dir-mkdir action=submit target="' + wesc + '/04" ok=1 response_ok=1 code='), 'rawkey mkdir 04 result')
eq(field(listing(44), 'entries'), '12', 'after rawkey 04 entry count')
eq(listingSelection(44), work + '/04', 'rawkey mkdir 04 exact')
one(step(43).dirops, new RegExp('host_dir_op action=mkdir source=prompt target="' + wesc + '/04" .*ok=1 response_ok=1 code= '), 'rawkey mkdir 04 host_dir_op')
one(step(49).prompts, /kind=dir-mkdir .*text="05" event=submit$/, 'paste 05 submit')
req(49, /op=dir .*"action":"mkdir","name":"05"/, 'paste mkdir 05 request')
one(step(49).results, new RegExp('host_prompt_result kind=dir-mkdir action=submit target="' + wesc + '/05" ok=1 response_ok=1 code='), 'paste mkdir 05 result')
eq(field(listing(50), 'entries'), '13', 'after paste 05 entry count')
eq(listingSelection(50), work + '/05', 'paste mkdir 05 exact')
one(step(54).prompts, /kind=dir-mkdir .*text="02" event=submit$/, 're-mkdir 02 submit')
req(54, /op=dir .*"action":"mkdir","name":"02"/, 're-mkdir 02 request')
one(step(54).responses, new RegExp('ok=0 .*code=already_exists error="path already exists: ' + wesc + '/02"'), 're-mkdir 02 exact error path')
one(step(54).dirops, /host_dir_op action=mkdir source=prompt target="02" .*ok=1 response_ok=0 code=already_exists/, 're-mkdir 02 host_dir_op')
one(step(54).results, /host_prompt_result kind=dir-mkdir action=submit target="02" ok=1 response_ok=0 code=already_exists/, 're-mkdir 02 prompt result')
const tok = process.env.HNN_TOKEN_VALUE
if (tok) {
  for (const f of fs.readdirSync(process.env.HNN_DIR)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (fs.readFileSync(process.env.HNN_DIR + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
NODE
[ -d "$HNN_WORK/02" ] || { echo "test: Dir numeric 02 dir missing" >&2; exit 1; }
[ -d "$HNN_WORK/020" ] || { echo "test: Dir numeric 020 dir missing" >&2; exit 1; }
[ -d "$HNN_WORK/0202" ] || { echo "test: Dir numeric 0202 dir missing" >&2; exit 1; }
[ -d "$HNN_WORK/parent/02" ] || { echo "test: Dir numeric parent/02 dir missing" >&2; exit 1; }
[ -f "$HNN_WORK/02.txt" ] || { echo "test: Dir numeric 02.txt file missing" >&2; exit 1; }
[ -f "$HNN_WORK/parent/02.txt" ] || { echo "test: Dir numeric parent/02.txt file missing" >&2; exit 1; }
[ -d "$HNN_WORK/03" ] || { echo "test: Dir numeric 03 dir missing" >&2; exit 1; }
[ -d "$HNN_WORK/04" ] || { echo "test: Dir numeric rawkey 04 dir missing" >&2; exit 1; }
[ -d "$HNN_WORK/05" ] || { echo "test: Dir numeric paste 05 dir missing" >&2; exit 1; }
[ -d "$HNN_WORK/2" ] || { echo "test: Dir numeric existing 2 dir changed" >&2; exit 1; }
[ -f "$HNN_WORK/2.txt" ] || { echo "test: Dir numeric existing 2.txt changed" >&2; exit 1; }
check_ppm_ink "$HNN_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$HNN_DIR/numeric.ppm" 800 400 100
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: Dir numeric context died" >&2
  exit 1
}
echo "test: PASS Dir numeric/leading-zero byte-exact names"
