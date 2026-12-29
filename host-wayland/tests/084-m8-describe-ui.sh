#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- multi-view fixture service ----------------
M8T20_DIR="$TMP/m8t20"
M8T20_RUNTIME="$M8T20_DIR/runtime"
M8T20_WORK="$M8T20_DIR/work"
M8T20_SOCK="$M8T20_RUNTIME/context.sock"
M8T20_TOKEN="$M8T20_RUNTIME/token"
M8T20_STEPS="$M8T20_DIR/steps"
mkdir -p "$M8T20_RUNTIME" "$M8T20_WORK" "$M8T20_STEPS"
chmod 700 "$M8T20_RUNTIME"
printf 'alpha\n' >"$M8T20_WORK/a.txt"
printf 'beta\n' >"$M8T20_WORK/b.txt"
printf 'gamma\n' >"$M8T20_WORK/c.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$M8T20_RUNTIME" \
  --work "$M8T20_WORK" --context-id ctx-host-m8t20 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$M8T20_DIR/svc.out" 2>"$M8T20_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M8T20_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$M8T20_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i+1))
done
[ -S "$M8T20_SOCK" ] || { cat "$M8T20_DIR/svc.err" >&2; exit 1; }
M8T20_TOKEN_VALUE=$(cat "$M8T20_TOKEN")

cat >"$M8T20_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1
open-file c.txt 1 1
key C-x
key C-b
command run bury
open-dir .
key q
focus a.txt
text UNSAVED
bury
focus a.txt
focus ses_main
bury
focus ses_main
key C-x
key C-b
command run bury
focus a.txt
describe-key open
describe-key key C-x C-b
describe-key open
key C-x
key C-b
describe-key open
key C-h
key k
describe-key open
describe-key key C-q
describe-key open
key Escape
describe-key open
key C-g
key C-h
key k
key Escape
key A-x
text describe key
key Enter
describe-key key C-x C-f
command run describe key
describe-key key C-x C-b
focus view-0
describe-key open
describe-key key q
describe-key open
describe-key key F
describe-key open
describe-key key C-x C-b
describe-key open
describe-key key s n
focus ses_main
describe-key open
describe-key key j
describe-key open
describe-key key C-x p
describe-key open
describe-key key q
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$M8T20_SOCK" --token-file "$M8T20_TOKEN" --role edit \
  --exit-after-ready --script "$M8T20_DIR/script.txt" \
  --ppm-step-dir "$M8T20_STEPS" --ppm "$M8T20_DIR/m8t20.ppm" \
  --width 800 --height 400 >"$M8T20_DIR/run.out" 2>"$M8T20_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "M8-T20 host rc=$rc" >&2; cat "$M8T20_DIR/run.out" "$M8T20_DIR/run.err" >&2; exit 1; }
grep -q '^stage ready ' "$M8T20_DIR/run.err" || { echo "M8-T20 missing ready" >&2; cat "$M8T20_DIR/run.err" >&2; exit 1; }
if grep -q 'response_ok=0' "$M8T20_DIR/run.out"; then
  echo "M8-T20 rejected script action" >&2; grep 'script_step .*response_ok=0' "$M8T20_DIR/run.out" >&2; exit 1
fi
if grep -q '^info service_response .*ok=0' "$M8T20_DIR/run.out"; then
  echo "M8-T20 service error" >&2; grep '^info service_response .*ok=0' "$M8T20_DIR/run.out" >&2; exit 1
fi
[ "$(cat "$M8T20_WORK/a.txt")" = "alpha" ] || { echo "M8-T20 a.txt changed" >&2; exit 1; }
[ "$(cat "$M8T20_WORK/b.txt")" = "beta" ] || { echo "M8-T20 b.txt changed" >&2; exit 1; }
M8T20_DIR="$M8T20_DIR" M8T20_WORK="$M8T20_WORK" M8T20_TOKEN_VALUE="$M8T20_TOKEN_VALUE" node - "$M8T20_DIR/run.out" <<'NODE'
const Fs = require('fs')
const file = process.argv[2]
const lines = Fs.readFileSync(file, 'utf8').split('\n')
const work = process.env.M8T20_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const steps = []
let pending = blank()
let currentRing = []
let currentSurfaces = {}
let currentExternals = {}
let currentDomains = []
let pendingSurfaces = {}
let pendingExternals = {}
let pendingDomains = []
function blank() {
  return { reqs: [], events: [], prompts: [], results: [], commands: [], buries: [], descs: [], promptsKey: [], statuses: [], rings: [], pendings: [], cancels: [] }
}
function fail(msg) { console.error('test: M8-T20 ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function parseKV(line, key) {
  const m = line.match(new RegExp('(?:^| )' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
function parseQuoted(line, key) {
  const m = line.match(new RegExp(' ' + key + '="([^"]*)"'))
  return m ? m[1] : ''
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) {
    pending.prompts.push(line)
    if (/event=key$/.test(line)) pending.promptsKey.push(line)
    if (/event=cancel$/.test(line)) pending.cancels.push(line)
  }
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_bury ')) pending.buries.push(line)
  else if (line.startsWith('info describe_key ')) pending.descs.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info core pending=')) pending.pendings.push(line)
  else if (line.startsWith('info service_ring ')) {
    const ring = parseKV(line, 'ring')
    currentRing = ring ? ring.split(',') : []
    pending.rings.push(currentRing.slice())
    pending.ringLine = line
  }
  else if (line.startsWith('info service_surface ')) {
    const id = parseKV(line, 'view')
    currentSurfaces[id] = line
    pendingSurfaces[id] = line
  }
  else if (line.startsWith('info service_external ')) {
    const id = parseKV(line, 'view')
    currentExternals[id] = line
    pendingExternals[id] = line
  }
  else if (line.startsWith('info service_domain ')) {
    currentDomains.push(line)
    pendingDomains.push(line)
  }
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
      kind: kindM ? kindM[1] : '',
      ring: currentRing.slice(),
      surfaces: { ...currentSurfaces },
      externals: { ...currentExternals },
      domains: currentDomains.slice(),
      pendingSurfaces: { ...pendingSurfaces },
      pendingExternals: { ...pendingExternals },
      pendingDomains: pendingDomains.slice(),
    }
    pending = blank()
    pendingSurfaces = {}
    pendingExternals = {}
    pendingDomains = []
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function expectSeqSame(a, b, desc) {
  if (step(a).seq !== step(b).seq)
    fail(desc + ' seq changed ' + step(a).seq + ' -> ' + step(b).seq)
}
function lastRingOf(st) { return st.ring }
// 1-3: open A/B/C MRU order.
const s1 = step(1), s2 = step(2), s3 = step(3)
if (s1.title !== 'a.txt' || s2.title !== 'b.txt' || s3.title !== 'c.txt')
  fail('open A/B/C titles mismatch')
const aID = s1.focus, bID = s2.focus, cID = s3.focus
if (!aID || !bID || !cID || aID === bID || bID === cID) fail('view ids invalid')
if (s1.ring[0] !== aID) fail('open A not ring front: ' + s1.ring)
if (s2.ring[0] !== bID || s2.ring[1] !== aID) fail('open B MRU order: ' + s2.ring)
if (s3.ring[0] !== cID || s3.ring[1] !== bID || s3.ring[2] !== aID)
  fail('open C MRU order: ' + s3.ring)
// 4: C-x pending, no request/seq.
none(step(4).reqs, /./, 'C-x alone request')
none(step(4).events, /./, 'C-x alone event')
expectSeqSame(3, 4, 'C-x pending')
one(step(4).pendings, /^info core pending=C-x$/, 'C-x pending log')
// 5: C-b buries C, focuses B, C at bottom.
one(step(5).reqs, /op=bury /, 'C-x C-b bury request')
one(step(5).buries, /^info host_bury action=bury source=key ok=1 result=ok .*buried=/, 'C-x C-b host_bury')
one(step(5).buries, new RegExp('buried=' + cID + ' focus=' + bID + ' '), 'C-x C-b host_bury focus')
if (step(5).focus !== bID || step(5).title !== 'b.txt') fail('bury C did not focus B')
if (step(5).ring[0] !== bID || step(5).ring[step(5).ring.length - 1] !== cID)
  fail('bury C ring order: ' + step(5).ring)
if (step(5).seq !== step(4).seq + 1) fail('bury C did not bump seq')
// 6: command run bury buries B, focuses A.
one(step(6).reqs, /op=bury /, 'command bury request')
one(step(6).commands, /host_command kind=execute command="bury" source=direct context=service ok=1 result=ok/, 'command bury log')
one(step(6).buries, /^info host_bury action=bury source=command ok=1 result=ok/, 'command bury host_bury')
if (step(6).focus !== aID || step(6).title !== 'a.txt') fail('command bury did not focus A')
if (step(6).ring[0] !== aID || step(6).ring[step(6).ring.length - 1] !== bID)
  fail('command bury ring order: ' + step(6).ring)
// 7-8: Dir enters ring front; q buries Dir away.
const dirID = step(7).focus
if (!dirID || step(7).kind !== 'listing' || step(7).title !== 'Dir ' + work) fail('open-dir active state')
if (step(7).ring[0] !== dirID) fail('Dir not at ring front')
one(step(8).reqs, /op=bury /, 'Dir q bury request')
none(step(8).reqs, /op=dir /, 'Dir q no dir request')
one(step(8).buries, /^info host_bury action=bury source=key ok=1 result=ok/, 'Dir q host_bury')
if (step(8).focus !== aID || step(8).title !== 'a.txt') fail('Dir q did not focus A')
if (step(8).ring[step(8).ring.length - 1] !== dirID) fail('Dir q not bottom: ' + step(8).ring)
none(step(8).prompts, /dir-/, 'Dir q prompt')
// 9-12: unsaved edit on A survives bury; view/workspace intact.
one(step(9).reqs, /op=focus /, 'focus a request')
if (step(9).focus !== aID) fail('focus a id')
if (step(12).focus !== aID || step(12).title !== 'a.txt') fail('refocus A after bury failed')
const surfA = step(12).surfaces[aID] || ''
if (!/kind=editable .*buffer=a.txt modified=1 /.test(surfA))
  fail('A modified state lost after bury: ' + surfA)
one(step(11).buries, /^info host_bury action=bury source=script ok=1 result=ok/, 'script bury A')
one(step(11).reqs, /op=bury /, 'script bury A request')
if (step(11).ring[step(11).ring.length - 1] !== aID) fail('A not bottom after bury')
// 13-17: Code view buries and survives; C-x C-b key.
const mainID = step(13).focus
if (step(13).title !== 'Code: Fix parser') fail('focus Code main')
if (step(13).ring[0] !== mainID) fail('Code focus not ring front')
one(step(14).buries, /^info host_bury action=bury source=script ok=1 result=ok/, 'bury Code')
if (step(14).ring[step(14).ring.length - 1] !== mainID) fail('Code not bottom after bury')
if (step(15).focus !== mainID || step(15).title !== 'Code: Fix parser') fail('Code lost after bury')
one(Object.values(step(15).externals), /session=ses_main /, 'Code main session state lost after bury')
if (!Object.values(step(15).externals).some(l => /session=ses_sub /.test(l)))
  fail('Code sub session lost after bury')
one(step(15).domains, /sessions=2 /, 'Code sessions count after bury')
none(step(16).reqs, /./, 'C-x pending no request')
expectSeqSame(15, 16, 'C-x pending Code')
one(step(17).reqs, /op=bury /, 'C-x C-b Code request')
one(step(17).buries, /^info host_bury action=bury source=key ok=1 result=ok/, 'C-x C-b Code host_bury')
if (step(17).ring[step(17).ring.length - 1] !== mainID) fail('C-x C-b Code not bottom')
// 18 command run bury on top other; 19 focus A for describe tests.
one(step(18).buries, /^info host_bury action=bury source=command ok=1 result=ok/, 'command bury after Code')
one(step(19).reqs, /op=focus /, 'focus A before describe')
if (step(19).focus !== aID || step(19).title !== 'a.txt') fail('focus A for describe')
// 20-21: describe-key open, capture C-x C-b on editable, no execution/seq change.
expectSeqSame(19, 20, 'describe open')
none(step(20).reqs, /./, 'describe open request')
one(step(20).prompts, /^info host_prompt active=1 kind=describe-key .*event=open$/, 'describe open log')
one(step(20).statuses, /Host prompt \[describe-key\]: Describe key: press a key sequence\.\.\./, 'describe open status')
none(step(20).descs, /^info describe_key /, 'describe open no report')
expectSeqSame(20, 21, 'describe C-x C-b report')
none(step(21).reqs, /./, 'describe C-x C-b request')
none(step(21).events, /./, 'describe C-x C-b event')
one(step(21).descs, /^info describe_key key="C-x C-b" command="bury" desc="Bury current buffer and switch to next" context="service" mode=editable found=1$/, 'describe C-x C-b editable report')
one(step(21).prompts, /^info host_prompt active=1 kind=describe-key .*text="C-x C-b" event=submit$/, 'describe report submit log')
one(step(21).statuses, /host_status text="Help: Describe Key  C-x C-b -> bury" theme=/, 'describe report status')
if (step(21).focus !== aID) fail('describe C-x C-b focused wrong view')
// 22-24: key path inside prompt captures multi-key C-x C-b.
none(step(23).descs, /^info describe_key /, 'describe prefix no report')
one(step(23).promptsKey, /^info host_prompt active=1 kind=describe-key .*text="C-x" event=key$/, 'describe prefix key log')
one(step(24).descs, /^info describe_key key="C-x C-b" command="bury" .*mode=editable found=1$/, 'describe key path C-x C-b')
none(step(24).reqs, /./, 'describe key path no request')
// 25-27: C-h k described as itself via key path.
one(step(26).promptsKey, /text="C-h" event=key/, 'describe C-h prefix log')
one(step(27).descs, /^info describe_key key="C-h k" command="describe key" .*mode=editable found=1$/, 'describe C-h k report')
// 28-29 unknown key.
one(step(29).descs, /^info describe_key key="C-q" command="" desc="" context="service" mode=editable found=0$/, 'describe unknown key')
one(step(29).statuses, /host_status text="Help: Describe Key  C-q -> unbound" theme=/, 'describe unknown status')
// 30-33 Esc/C-g cancel prompt.
one(step(31).cancels, /^info host_prompt active=1 kind=describe-key .*event=cancel$/, 'describe Escape cancel')
none(step(31).descs, /^info describe_key /, 'describe Escape cancel report')
one(step(33).cancels, /^info host_prompt active=1 kind=describe-key .*event=cancel$/, 'describe C-g cancel')
// 34-36 pending C-h prefix opens describe-key, Escape cancels.
one(step(34).pendings, /^info core pending=C-h$/, 'C-h pending log')
none(step(34).prompts, /kind=describe-key/, 'C-h alone no prompt')
none(step(35).descs, /^info describe_key /, 'C-h k open no report')
one(step(35).prompts, /^info host_prompt active=1 kind=describe-key .*event=open$/, 'C-h k opens describe')
one(step(36).cancels, /^info host_prompt active=1 kind=describe-key .*event=cancel$/, 'C-h k Escape cancel')
// 37-40 A-x describe key command opens prompt, then describes C-x C-f.
one(step(37).prompts, /^info host_prompt active=1 kind=execute .*event=open$/, 'A-x execute open')
one(step(39).commands, /^info host_command kind=execute command="describe key" source=prompt context=service ok=1 result=ok/, 'A-x describe key command')
one(step(39).prompts, /^info host_prompt active=1 kind=describe-key .*event=open$/, 'A-x describe opens prompt')
one(step(40).descs, /^info describe_key key="C-x C-f" command="open file" .*mode=editable found=1$/, 'describe C-x C-f')
none(step(40).reqs, /./, 'describe C-x C-f no request')
// 41-42 command run describe key direct.
one(step(41).commands, /^info host_command kind=execute command="describe key" source=direct context=service ok=1 result=ok/, 'direct describe key command')
one(step(41).prompts, /^info host_prompt active=1 kind=describe-key .*event=open$/, 'direct describe key opens prompt')
one(step(42).descs, /^info describe_key key="C-x C-b" command="bury" .*mode=editable found=1$/, 'direct describe key capture')
// 43-51 Dir surface describe: q->bury, F->dir filter, C-x C-b, s n.
if (step(43).title !== 'Dir ' + work) fail('focus Dir for describe')
one(step(45).descs, /^info describe_key key="q" command="bury" desc="Bury current buffer and switch to next" context="service" mode=dir found=1$/, 'describe Dir q')
none(step(45).reqs, /./, 'describe Dir q no bury request')
none(step(45).buries, /^info host_bury /, 'describe Dir q no host_bury')
one(step(47).descs, /^info describe_key key="F" command="dir filter" .*mode=dir found=1$/, 'describe Dir F')
none(step(47).prompts, /kind=dir-filter/, 'describe Dir F no filter prompt')
one(step(49).descs, /^info describe_key key="C-x C-b" command="bury" .*mode=dir found=1$/, 'describe Dir C-x C-b')
one(step(51).descs, /^info describe_key key="s n" command="dir sort name" .*mode=dir found=1$/, 'describe Dir s n')
// 52-58 Code surface describe: j, C-x p, q.
if (step(52).title !== 'Code: Fix parser') fail('focus Code for describe')
one(step(54).descs, /^info describe_key key="j" command="code scroll down" .*context="service" mode=code found=1$/, 'describe Code j')
none(step(54).reqs, /./, 'describe Code j no request')
one(step(56).descs, /^info describe_key key="C-x p" .*mode=code found=0/, 'describe Code C-x p unbound')
one(step(58).descs, /^info describe_key key="q" command="bury" desc="Bury current buffer and switch to next" .*context="service" mode=code found=1$/, 'describe Code q bury')
// Every describe/report/cancel/prompt step must not mutate service seq or
// send any request/apply event; focus steps 19/43/52 are the only ones before
// each surface block that may bump seq.
for (const n of [20,21,22,23,24,25,26,27,28,29,30,31,32,33,34,35,36,37,38,39,40,41,42,44,45,46,47,48,49,50,51,53,54,55,56,57,58]) {
  none(step(n).reqs, /./, 'describe step ' + n + ' sent a request')
  none(step(n).events, /./, 'describe step ' + n + ' sent an apply event')
}
for (let n = 20; n <= 42; n++)
  if (step(n).seq !== step(19).seq)
    fail('describe editable step ' + n + ' changed seq ' + step(19).seq + ' -> ' + step(n).seq)
for (let n = 44; n <= 51; n++)
  if (step(n).seq !== step(43).seq)
    fail('describe Dir step ' + n + ' changed seq ' + step(43).seq + ' -> ' + step(n).seq)
for (let n = 53; n <= 58; n++)
  if (step(n).seq !== step(52).seq)
    fail('describe Code step ' + n + ' changed seq ' + step(52).seq + ' -> ' + step(n).seq)
for (const pair of [[20,21],[22,24],[25,27],[28,29],[30,31],[32,33],[34,35],[36,37],[41,42],[44,45],[46,47],[48,49],[50,51],[53,54],[55,56],[57,58]]) {
  if (step(pair[0]).seq !== step(pair[1]).seq)
    fail('describe step ' + pair + ' changed seq ' + step(pair[0]).seq + ' -> ' + step(pair[1]).seq)
}
one(step(43).reqs, /op=focus /, 'focus Dir for describe')
one(step(52).reqs, /op=focus /, 'focus Code for describe')
console.log('  m8t20 buffer ring/bury + describe-key editable/Dir/Code assertions PASS')
NODE
cmp -s "$M8T20_STEPS/step-20.ppm" "$M8T20_STEPS/step-21.ppm" && {
  echo "test: M8-T20 describe-key prompt PPM unchanged" >&2; exit 1
}
check_ppm_ink "$M8T20_STEPS/step-20.ppm" 800 400 100
check_ppm_ink "$M8T20_DIR/m8t20.ppm" 800 400 100
kill -0 "$SVC_PID" 2>/dev/null || { echo "M8-T20 service died" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$M8T20_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$M8T20_SOCK" --token-file "$M8T20_TOKEN" --role command \
  --session ses_m8t20_quit <"$M8T20_DIR/quit.jsonl" >"$M8T20_DIR/quit.out" 2>"$M8T20_DIR/quit.err"
set +e; wait "$SVC_PID"; rc=$?; set -e; SVC_PID=""
[ "$rc" -eq 0 ] || { echo "M8-T20 quit rc=$rc" >&2; exit 1; }
[ ! -e "$M8T20_SOCK" ] && [ ! -e "$M8T20_TOKEN" ] || {
  echo "test: M8-T20 service cleanup incomplete" >&2; exit 1
}
if grep -Fq "$M8T20_TOKEN_VALUE" "$M8T20_DIR"/*.out "$M8T20_DIR"/*.err \
   "$M8T20_DIR"/svc.* "$M8T20_DIR"/quit.* "$M8T20_WORK"/* 2>/dev/null; then
  echo "test: M8-T20 capability token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -aFq "$M8T20_TOKEN_VALUE" "$M8T20_STEPS"/*.ppm "$M8T20_DIR/m8t20.ppm" 2>/dev/null; then
  echo "test: M8-T20 capability token leaked into PPM" >&2
  exit 1
fi
[ "$(ls -A "$M8T20_WORK" | sort | tr '\n' ' ')" = "a.txt b.txt c.txt " ] || {
  echo "test: M8-T20 workspace files mutated" >&2; ls -la "$M8T20_WORK" >&2 || true; exit 1
}

# ---------------- single-buffer / sole Dir q no-op service ----------------
M8T20S_DIR="$TMP/m8t20s"
M8T20S_RUNTIME="$M8T20S_DIR/runtime"
M8T20S_WORK="$M8T20S_DIR/work"
M8T20S_SOCK="$M8T20S_RUNTIME/context.sock"
M8T20S_TOKEN="$M8T20S_RUNTIME/token"
mkdir -p "$M8T20S_RUNTIME" "$M8T20S_WORK"
chmod 700 "$M8T20S_RUNTIME"
: >"$M8T20S_DIR/empty.events.jsonl"
printf 'alpha\n' >"$M8T20S_WORK/a.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$M8T20S_RUNTIME" \
  --work "$M8T20S_WORK" --context-id ctx-host-m8t20s --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M8T20S_DIR/empty.events.jsonl" \
  >"$M8T20S_DIR/svc.out" 2>"$M8T20S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M8T20S_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$M8T20S_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i+1))
done
[ -S "$M8T20S_SOCK" ] || { cat "$M8T20S_DIR/svc.err" >&2; exit 1; }
M8T20S_TOKEN_VALUE=$(cat "$M8T20S_TOKEN")
cat >"$M8T20S_DIR/script.txt" <<SCRIPT
open-dir .
key q
open-file a.txt 1 1
focus view-0
key C-x k
command run bury
open-dir .
key q
focus $M8T20S_WORK
command run bury
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$M8T20S_SOCK" --token-file "$M8T20S_TOKEN" --role edit \
  --exit-after-ready --script "$M8T20S_DIR/script.txt" \
  --ppm "$M8T20S_DIR/single.ppm" --width 800 --height 400 \
  >"$M8T20S_DIR/run.out" 2>"$M8T20S_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "M8-T20 sole host rc=$rc" >&2; cat "$M8T20S_DIR/run.out" "$M8T20S_DIR/run.err" >&2; exit 1; }
if grep -q 'response_ok=0' "$M8T20S_DIR/run.out"; then
  echo "M8-T20 sole rejected action" >&2; grep 'script_step .*response_ok=0' "$M8T20S_DIR/run.out" >&2; exit 1
fi
M8T20S_DIR="$M8T20S_DIR" M8T20S_WORK="$M8T20S_WORK" node - "$M8T20S_DIR/run.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.M8T20S_WORK
const steps = []
let pending = blank()
let ring = []
function blank() { return { reqs: [], prompts: [], buries: [], commands: [], rings: [], statuses: [] } }
function fail(m) { console.error('test: M8-T20 sole ' + m); process.exit(1) }
function one(list, re, desc) { if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8))) }
function none(list, re, desc) { if (list.some(l => re.test(l))) fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l)))) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_bury ')) pending.buries.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_ring ')) {
    const m = line.match(/ ring=([^ ]*)/)
    ring = m && m[1] ? m[1].split(',') : []
    pending.rings.push(ring.slice())
  }
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const seqM = line.match(/ seq=(\d+)/)
    const focusM = line.match(/ focus=([^ ]+)/)
    const titleM = line.match(/ active_title="([^"]*)"/)
    const kindM = line.match(/ active_kind=([^ ]*)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line, seq: seqM ? Number(seqM[1]) : -1,
                 focus: focusM ? focusM[1] : '', title: titleM ? titleM[1] : '',
                 kind: kindM ? kindM[1] : '', ring: ring.slice() }
    pending = blank()
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
// 1-2: sole Dir ring; q no-op no request/no prompt.
if (step(1).kind !== 'listing' || step(1).ring.length !== 1) fail('sole Dir open ring')
one(step(2).buries, /^info host_bury action=bury source=key ok=0 result=noop reason=single_buffer no_mutation=1 /, 'sole Dir q noop')
none(step(2).reqs, /./, 'sole Dir q request')
none(step(2).prompts, /./, 'sole Dir q prompt')
if (step(2).seq !== step(1).seq) fail('sole Dir q changed seq')
// 3-5: open A, focus Dir, close Dir buffer -> sole editable A; bury no-op no request.
if (step(3).title !== 'a.txt' || step(3).ring.length !== 2) fail('open A ring')
one(step(4).reqs, /op=focus .*fields="view":"view-0"$/, 'focus Dir request')
if (step(4).kind !== 'listing') fail('focus Dir did not activate Dir: ' + step(4).line)
one(step(5).reqs, /op=close-buffer /, 'close Dir buffer request')
none(step(5).reqs, /op=tab /, 'no removed tab request')
if (step(5).ring.length !== 1) fail('sole A ring length: ' + step(5).ring)
if (step(5).title !== 'a.txt') fail('close Dir did not fall back to A: ' + step(5).line)
one(step(6).buries, /^info host_bury action=bury source=command ok=0 result=noop reason=single_buffer no_mutation=1 /, 'sole A bury noop')
none(step(6).reqs, /./, 'sole A bury request')
if (step(6).seq !== step(5).seq) fail('sole A bury changed seq')
if (step(6).title !== 'a.txt') fail('sole A focus changed')
// 7-10: reopen Dir -> multi ring; q and command bury switch to A.
if (step(7).kind !== 'listing' || step(7).ring.length !== 2) fail('reopen Dir ring')
one(step(8).reqs, /op=bury /, 'multi Dir q request')
one(step(8).buries, /^info host_bury action=bury source=key ok=1 result=ok/, 'multi Dir q host_bury')
if (step(8).title !== 'a.txt') fail('multi Dir q focus')
if (step(9).title !== 'Dir ' + work || step(9).ring[0] !== step(7).focus) fail('refocus Dir')
one(step(10).reqs, /op=bury /, 'multi Dir command bury request')
one(step(10).buries, /^info host_bury action=bury source=command ok=1 result=ok/, 'multi Dir command host_bury')
if (step(10).title !== 'a.txt') fail('multi Dir command focus')
console.log('  m8t20 sole-buffer/Dir-q-noop assertions PASS')
NODE
kill -0 "$SVC_PID" 2>/dev/null || { echo "M8-T20 sole service died" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$M8T20S_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$M8T20S_SOCK" --token-file "$M8T20S_TOKEN" --role command \
  --session ses_m8t20s_quit <"$M8T20S_DIR/quit.jsonl" \
  >"$M8T20S_DIR/quit.out" 2>"$M8T20S_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "M8-T20 sole quit rc=$rc" >&2; exit 1; }
[ ! -e "$M8T20S_SOCK" ] && [ ! -e "$M8T20S_TOKEN" ] || {
  echo "test: M8-T20 sole service cleanup incomplete" >&2; exit 1
}
if grep -Fq "$M8T20S_TOKEN_VALUE" "$M8T20S_DIR"/*.out "$M8T20S_DIR"/*.err \
   "$M8T20S_DIR"/svc.* "$M8T20S_DIR"/quit.* "$M8T20S_WORK"/* 2>/dev/null; then
  echo "test: M8-T20 sole capability token leaked" >&2; exit 1
fi
if grep -aFq "$M8T20S_TOKEN_VALUE" "$M8T20S_DIR/single.ppm" 2>/dev/null; then
  echo "test: M8-T20 sole capability token leaked into PPM" >&2; exit 1
fi

# ---------------- core/no-service describe-key ----------------
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" --exit-after-ready \
  --text "core describe key" --send-key C-h --send-key k \
  --send-key C-x --send-key C-f --ppm "$TMP/core-desc.ppm" \
  --width 800 --height 400 >"$TMP/core-desc.out" 2>"$TMP/core-desc.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "M8-T20 core describe rc=$rc" >&2; cat "$TMP/core-desc.out" "$TMP/core-desc.err" >&2; exit 1; }
grep -q '^info describe_key key="C-x C-f" command="open file" desc="Open file with path prompt" context="core" mode=core found=1$' "$TMP/core-desc.out" || {
  echo "M8-T20 core describe report missing" >&2; cat "$TMP/core-desc.out" >&2; exit 1
}
if grep -q '^info core input=' "$TMP/core-desc.out"; then
  echo "M8-T20 core describe executed key" >&2; cat "$TMP/core-desc.out" >&2; exit 1
fi
check_ppm_ink "$TMP/core-desc.ppm" 800 400 100
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" --exit-after-ready \
  --text "core describe cancel" --send-key C-h --send-key k \
  --send-key Escape >"$TMP/core-cancel.out" 2>"$TMP/core-cancel.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "M8-T20 core cancel rc=$rc" >&2; cat "$TMP/core-cancel.out" "$TMP/core-cancel.err" >&2; exit 1; }
grep -q '^info host_prompt active=1 kind=describe-key .*event=open$' "$TMP/core-cancel.out" || {
  echo "M8-T20 core describe open missing" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
}
grep -q '^info host_prompt active=1 kind=describe-key .*event=cancel$' "$TMP/core-cancel.out" || {
  echo "M8-T20 core describe cancel missing" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
}
if grep -q '^info describe_key ' "$TMP/core-cancel.out"; then
  echo "M8-T20 core cancel reported key" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
fi
if grep -q '^info core input=' "$TMP/core-cancel.out"; then
  echo "M8-T20 core cancel executed key" >&2; cat "$TMP/core-cancel.out" >&2; exit 1
fi
# Core/no-service F-key describe-key capture (unbound F2, bound F8 -> shrug)
# and F8 profile binding dispatch through the key path.
cat >"$TMP/core-fkey.json" <<'EOF'
{"schema":"trich-init/v1","profile":"CoreFKeys","options":{},"commands":[],"bindings":[{"key":"F8","command":"shrug"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$TMP/core-fkey.json"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" --exit-after-ready \
  --profile-config "$TMP/core-fkey.json" --text "core fkey" \
  --send-key C-h --send-key k --send-key F2 \
  --send-key C-h --send-key k --send-key F8 --send-key F8 \
  --ppm "$TMP/core-fkey.ppm" --width 800 --height 400 \
  >"$TMP/core-fkey.out" 2>"$TMP/core-fkey.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "M8-T20 core fkey rc=$rc" >&2; cat "$TMP/core-fkey.out" "$TMP/core-fkey.err" >&2; exit 1; }
grep -q '^info profile_config loaded=1 profile=CoreFKeys places=0 roots=0 commands=0 bindings=1 warnings=0 font_size_applied=0$' "$TMP/core-fkey.out" || {
  echo "M8-T20 core fkey profile config summary missing" >&2; grep 'profile_config' "$TMP/core-fkey.out" >&2 || true; exit 1
}
grep -q '^info describe_key key="F2" command="" desc="" context="core" mode=core found=0$' "$TMP/core-fkey.out" || {
  echo "M8-T20 core fkey unbound F2 report missing" >&2; grep 'describe_key' "$TMP/core-fkey.out" >&2 || true; exit 1
}
grep -q '^info describe_key key="F8" command="shrug" desc="Show the shrug in the status line" context="core" mode=core found=1$' "$TMP/core-fkey.out" || {
  echo "M8-T20 core fkey bound F8 report missing" >&2; grep 'describe_key' "$TMP/core-fkey.out" >&2 || true; exit 1
}
grep -q 'host_status text=".*(ツ)' "$TMP/core-fkey.out" || {
  echo "M8-T20 core fkey bound status missing" >&2; grep 'host_status' "$TMP/core-fkey.out" >&2 || true; exit 1
}
if grep -q '\[describe_key:' "$TMP/core-fkey.out"; then
  echo "M8-T20 core fkey duplicate describe echo suffix present" >&2; grep '\[describe_key:' "$TMP/core-fkey.out" >&2 || true; exit 1
fi
grep -q '^info profile_binding key="F8" command="shrug" source=key$' "$TMP/core-fkey.out" || {
  echo "M8-T20 core fkey F8 profile binding dispatch missing" >&2; grep 'profile_binding' "$TMP/core-fkey.out" >&2 || true; exit 1
}
grep -q '^info host_command kind=execute command="shrug" source=key context=core ok=1 result=ok response_ok=1 seq=0 reason=ok mode=core$' "$TMP/core-fkey.out" || {
  echo "M8-T20 core fkey shrug command log missing" >&2; grep 'host_command' "$TMP/core-fkey.out" >&2 || true; exit 1
}
if grep -q '^info core input=' "$TMP/core-fkey.out"; then
  echo "M8-T20 core fkey describe/binding executed core key input" >&2; cat "$TMP/core-fkey.out" >&2; exit 1
fi
check_ppm_ink "$TMP/core-fkey.ppm" 800 400 100
echo "test: PASS M8-T20 buffer ring/bury + C-h k describe-key service/sole/core F-key under Weston"


# M8-T21 interactive same-pane opens, Dir o next-pane/horizontal split,
# frameless window controls, zoom bridge, and binary-open guard.
M8UI_DIR="$TMP/m8ui"
M8UI_RUNTIME="$M8UI_DIR/runtime"
M8UI_WORK="$M8UI_DIR/work"
M8UI_SOCK="$M8UI_RUNTIME/context.sock"
M8UI_TOKEN="$M8UI_RUNTIME/token"
mkdir -p "$M8UI_RUNTIME" "$M8UI_WORK/sub"
chmod 700 "$M8UI_RUNTIME"
printf 'alpha\n' >"$M8UI_WORK/a.txt"
printf 'beta\n' >"$M8UI_WORK/b.txt"
printf 'gamma\n' >"$M8UI_WORK/c.txt"
printf 'delta\n' >"$M8UI_WORK/sub/d.txt"
printf '\211PNG\r\n\032\n\000\000\000binary' >"$M8UI_WORK/shot.png"
"$GO_WRAPPER" --service socket --runtime-dir "$M8UI_RUNTIME" \
  --work "$M8UI_WORK" --context-id ctx-host-m8ui --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$M8UI_DIR/svc.out" 2>"$M8UI_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M8UI_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$M8UI_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i+1))
done
[ -S "$M8UI_SOCK" ] || { cat "$M8UI_DIR/svc.err" >&2; exit 1; }
M8UI_TOKEN_VALUE=$(cat "$M8UI_TOKEN")
cat >"$M8UI_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1
key C-x
key C-f
text c.txt
key Enter
open-dir .
dir filter a.txt
dir select 0
key e
open-dir .
dir filter sub
dir select 0
key o
dir filter d.txt
dir select 1
key o
click-control maximize
click-control minimize
key C-=
click-control close
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$M8UI_SOCK" --token-file "$M8UI_TOKEN" --role edit \
  --script "$M8UI_DIR/script.txt" --ppm "$M8UI_DIR/m8ui.ppm" \
  --window-state-file "$M8UI_DIR/state.json" \
  --width 800 --height 400 >"$M8UI_DIR/run.out" 2>"$M8UI_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T21 host rc=$rc" >&2
  cat "$M8UI_DIR/run.out" "$M8UI_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$M8UI_DIR/run.err" || {
  echo "test: M8-T21 host not ready" >&2
  cat "$M8UI_DIR/run.err" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-file .*fields="path":"c.txt","replace":true' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 interactive open-file prompt missing replace" >&2
  grep 'op=open-file' "$M8UI_DIR/run.out" >&2 || true
  exit 1
}
[ "$(grep -c 'window_request .*op=dir .*fields="action":"open","replace":true,"view":"view-[0-9]*"' "$M8UI_DIR/run.out")" -ge 2 ] || {
  echo "test: M8-T21 Dir e/o same-pane replace requests missing" >&2
  grep 'op=dir' "$M8UI_DIR/run.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-dir .*fields="path":"sub","open_in":"split","orientation":"horizontal"' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 Dir o single-pane split not horizontal" >&2
  grep 'op=open-dir' "$M8UI_DIR/run.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=focus .*fields="pane":"pane-[0-9][0-9]*"' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 Dir o multi-pane next focus missing" >&2
  grep 'op=focus' "$M8UI_DIR/run.out" >&2 || true
  exit 1
}
LAST_LAYOUT=$(grep 'service_layout' "$M8UI_DIR/run.out" | tail -1)
printf '%s\n' "$LAST_LAYOUT" | grep -q "active_pane=pane-[0-9][0-9]* .*panes=2 .*active_title=\"$M8UI_WORK/sub/d.txt\"" || {
  echo "test: M8-T21 Dir o multi-pane final layout wrong: $LAST_LAYOUT" >&2
  exit 1
}
grep -q '^info window_control action=maximize source=pointer which=2 ok=1$' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 maximize control click missing" >&2
  grep 'window_control' "$M8UI_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info window_control action=minimize source=pointer which=1 ok=1$' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 minimize control click missing" >&2
  exit 1
}
grep -q '^info window_control action=close source=pointer which=3 ok=1$' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 close control click missing" >&2
  exit 1
}
grep -q '^info host_zoom size_px=17 offset=in delta=1 clamped=0 ' "$M8UI_DIR/run.out" || {
  echo "test: M8-T21 zoom step missing" >&2
  exit 1
}
[ "$(stat -c %a "$M8UI_DIR/state.json")" = 600 ] || {
  echo "test: M8-T21 window state bridge mode != 600" >&2
  exit 1
}
node - "$M8UI_DIR/state.json" "$M8UI_DIR/m8ui.ppm" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.schema !== 'trich-window-state/v1' || j.size_px !== 17)
  process.exit(1)
const buf = fs.readFileSync(process.argv[3])
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
if (tok() !== 'P6') process.exit(1)
const w = Number(tok()), h = Number(tok()), max = Number(tok())
if (max !== 255) process.exit(1)
if (buf[pos] === 13) pos++
pos++
const data = buf.subarray(pos)
let controlInk = 0
const x0 = w - 6 - 97, x1 = w - 6, y0 = 3, y1 = 21
for (let y = y0; y < y1; y++)
  for (let x = x0; x < x1; x++) {
    const i = (y * w + x) * 3
    if (data[i] !== 30 || data[i+1] !== 30 || data[i+2] !== 30)
      controlInk++
  }
if (controlInk < 500)
  process.exit(1)
NODE
cat >"$M8UI_DIR/bin-script.txt" <<SCRIPT
open-file $M8UI_WORK/shot.png 1 1
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$M8UI_SOCK" --token-file "$M8UI_TOKEN" --role edit \
  --exit-after-ready --script "$M8UI_DIR/bin-script.txt" \
  >"$M8UI_DIR/bin.out" 2>"$M8UI_DIR/bin.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M8-T21 binary guard host rc=$rc" >&2
  cat "$M8UI_DIR/bin.out" "$M8UI_DIR/bin.err" >&2 || true
  exit 1
}
grep -q "window_request .*op=open-file .*fields=\"path\":\"$M8UI_WORK/shot.png\"" "$M8UI_DIR/bin.out" || {
  echo "test: M8-T21 binary guard request missing" >&2
  cat "$M8UI_DIR/bin.out" >&2 || true
  exit 1
}
grep -q 'service_response .*code=binary_file' "$M8UI_DIR/bin.out" || {
  echo "test: M8-T21 binary guard response missing" >&2
  cat "$M8UI_DIR/bin.out" >&2 || true
  exit 1
}
if grep -q 'info warning=no_wl_seat' "$M8UI_DIR/run.out" && grep -q '^info service_view .*buffer=shot.png' "$M8UI_DIR/bin.out"; then
  echo "test: M8-T21 binary opened as text" >&2
  exit 1
fi
if grep -Fq "$M8UI_TOKEN_VALUE" "$M8UI_DIR/run.out" "$M8UI_DIR/run.err" \
   "$M8UI_DIR/bin.out" "$M8UI_DIR/bin.err" "$M8UI_DIR/state.json"; then
  echo "test: M8-T21 token leaked" >&2
  exit 1
fi

# Restart control + registered restart command: exit code 7, additive logs.
cat >"$M8UI_DIR/restart-control.txt" <<'SCRIPT'
click-control restart
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$M8UI_SOCK" --token-file "$M8UI_TOKEN" --role edit \
  --exit-after-ready --script "$M8UI_DIR/restart-control.txt" \
  --width 800 --height 400 >"$M8UI_DIR/restart-control.out" 2>"$M8UI_DIR/restart-control.err"
rc=$?
set -e
[ "$rc" -eq 7 ] || {
  echo "test: restart control exit $rc != 7" >&2
  cat "$M8UI_DIR/restart-control.out" "$M8UI_DIR/restart-control.err" >&2 || true
  exit 1
}
grep -q '^info window_control action=restart source=pointer which=0 ok=1$' "$M8UI_DIR/restart-control.out" || {
  echo "test: restart control window_control log missing" >&2
  cat "$M8UI_DIR/restart-control.out" >&2 || true
  exit 1
}
grep -q '^info host_restart source=pointer ok=1$' "$M8UI_DIR/restart-control.out" || {
  echo "test: restart control host_restart log missing" >&2
  cat "$M8UI_DIR/restart-control.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=1 command=click-control restart .*response_ok=1' "$M8UI_DIR/restart-control.out" || {
  echo "test: restart control script step log missing" >&2
  cat "$M8UI_DIR/restart-control.out" >&2 || true
  exit 1
}

cat >"$M8UI_DIR/restart-command.txt" <<'SCRIPT'
command list
command run restart
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$M8UI_SOCK" --token-file "$M8UI_TOKEN" --role edit \
  --exit-after-ready --script "$M8UI_DIR/restart-command.txt" \
  --width 800 --height 400 >"$M8UI_DIR/restart-command.out" 2>"$M8UI_DIR/restart-command.err"
rc=$?
set -e
[ "$rc" -eq 7 ] || {
  echo "test: restart command exit $rc != 7" >&2
  cat "$M8UI_DIR/restart-command.out" "$M8UI_DIR/restart-command.err" >&2 || true
  exit 1
}
grep -q '^info host_command_list index=[0-9]* name="restart" key="" contexts=service,core description="Restart Trich" modes=global$' \
  "$M8UI_DIR/restart-command.out" || {
  echo "test: restart command table entry missing" >&2
  grep 'host_command_list.*restart' "$M8UI_DIR/restart-command.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="restart" source=direct context=service ok=1 result=ok response_ok=1 seq=[0-9]* reason=ok mode=editable$' \
  "$M8UI_DIR/restart-command.out" || {
  echo "test: restart command log missing" >&2
  cat "$M8UI_DIR/restart-command.out" >&2 || true
  exit 1
}
grep -q '^info host_restart source=command ok=1$' "$M8UI_DIR/restart-command.out" || {
  echo "test: restart command host_restart log missing" >&2
  cat "$M8UI_DIR/restart-command.out" >&2 || true
  exit 1
}

# Core context: registered restart available and exits 7 (via profile binding key).
cat >"$M8UI_DIR/core-restart.json" <<'EOF'
{"schema":"trich-init/v1","profile":"CoreRestart","options":{},"commands":[],"bindings":[{"key":"C-c z","command":"restart"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$M8UI_DIR/core-restart.json"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --profile-config "$M8UI_DIR/core-restart.json" --send-key "C-c z" \
  --width 400 --height 200 >"$M8UI_DIR/core-restart.out" 2>"$M8UI_DIR/core-restart.err"
rc=$?
set -e
[ "$rc" -eq 7 ] || {
  echo "test: core restart exit $rc != 7" >&2
  cat "$M8UI_DIR/core-restart.out" "$M8UI_DIR/core-restart.err" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="restart" source=key context=core ok=1 result=ok response_ok=1 seq=0 reason=ok mode=core$' \
  "$M8UI_DIR/core-restart.out" || {
  echo "test: core restart command log missing" >&2
  cat "$M8UI_DIR/core-restart.out" >&2 || true
  exit 1
}
grep -q '^info host_restart source=command ok=1$' "$M8UI_DIR/core-restart.out" || {
  echo "test: core restart host_restart log missing" >&2
  cat "$M8UI_DIR/core-restart.out" >&2 || true
  exit 1
}
if grep -Fq "$M8UI_TOKEN_VALUE" "$M8UI_DIR/restart-control.out" \
    "$M8UI_DIR/restart-control.err" "$M8UI_DIR/restart-command.out" \
    "$M8UI_DIR/restart-command.err" "$M8UI_DIR/core-restart.out" \
    "$M8UI_DIR/core-restart.err"; then
  echo "test: restart logs leaked service token" >&2
  exit 1
fi
cat >"$M8UI_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M8UI_SOCK" --token-file "$M8UI_TOKEN" --role command \
  --session ses_m8ui_quit <"$M8UI_DIR/quit.jsonl" \
  >"$M8UI_DIR/quit.out" 2>"$M8UI_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M8-T21 service quit exit $rc" >&2; exit 1; }
echo "test: PASS M8-T21 interactive replace, Dir o next/horizontal, window controls, zoom bridge, binary guard"


