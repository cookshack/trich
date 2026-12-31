#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 276. General in-view C-s jump search:
# - Buffers list (host rows): incremental query jumps selection, C-s/C-r cycle
#   matches, C-g restores origin, Enter accepts; `f` is no longer a filter key.
# - Code Overview (host rows): matches attention rows and session titles, moves
#   selection, wraps, cancels to origin, highlights the match.
# - Code transcript (Go rows): async workspace-search lines drives row
#   selection with C-s/C-r, C-g restores origin, Enter accepts, highlight.

D276="$TMP/view-search"
D276_RT="$D276/runtime"
D276_WORK="$D276/work"
D276_SOCK="$D276_RT/context.sock"
D276_TOKEN="$D276_RT/token"
D276_FIX="$D276/sessions.events.jsonl"
D276_STEPS="$D276/steps"
mkdir -p "$D276_RT" "$D276_WORK" "$D276_STEPS"
chmod 700 "$D276_RT"
printf 'alpha\n' >"$D276_WORK/alpha.txt"
printf 'beta\n' >"$D276_WORK/beta.txt"
printf 'gamma\n' >"$D276_WORK/gamma.txt"
printf 'delta\n' >"$D276_WORK/delta.txt"

cat >"$D276_FIX" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_alpha","title":"Alpha task","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_alpha","inboxID":"inbox_a","item":{"type":"user","payload":{"text":"Fix the parser bug"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_alpha","inboxID":"inbox_a"},"created":1700000000000}
{"type":"session.text.started","data":{"sessionID":"ses_alpha","assistantMessageID":"msg_a","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_alpha","assistantMessageID":"msg_a","ordinal":0,"text":"I will inspect the parser."}}
{"type":"session.tool.input.started","data":{"sessionID":"ses_alpha","assistantMessageID":"msg_a","id":"call_a","name":"read"}}
{"type":"session.tool.called","data":{"sessionID":"ses_alpha","assistantMessageID":"msg_a","id":"call_a","name":"read","input":{"filePath":"parser.go","line":3}}}
{"type":"session.tool.success","data":{"sessionID":"ses_alpha","assistantMessageID":"msg_a","id":"call_a","content":[{"type":"text","text":"line 3: bad token"}]}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_alpha"}}
{"type":"permission.asked","data":{"id":"perm_alpha","sessionID":"ses_alpha","action":"edit","resources":["alpha.txt"]}}
{"type":"session.created","data":{"sessionID":"ses_beta","title":"Beta task","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_beta"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_beta"}}
JSONL

"$GO_WRAPPER" --service socket --runtime-dir "$D276_RT" --work "$D276_WORK" \
  --context-id ctx-host-276-view-search --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D276_FIX" \
  >"$D276/svc.out" 2>"$D276/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D276_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 276: service exited early" >&2
    cat "$D276/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D276_SOCK" ] || {
  echo "test 276: service socket missing" >&2
  cat "$D276/svc.err" >&2 || true
  exit 1
}
D276_TOKEN_VALUE=$(cat "$D276_TOKEN")

cat >"$D276/script.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1
open-file gamma.txt 1 1
open-file delta.txt 1 1
buffers open
key Home
key C-s
text delta
view-search status
buffers status
key C-g
view-search status
buffers status
key C-s
text ta.txt
view-search status
key C-s
view-search status
key C-r
view-search status
key Enter
view-search status
key f
buffers status
key /
buffers status
key Escape
buffers status
key A-g o
attention-buffer select perm_alpha
key C-s
text Beta
attention-buffer status
key C-g
attention-buffer status
key C-s
text Alpha
view-search status
key C-s
attention-buffer status
key C-r
attention-buffer status
key Enter
view-search status
focus ses_alpha
code-row select 0
key C-s
text parser
view-search wait 3000
view-search status
key C-s
view-search status
key C-r
view-search status
key C-g
view-search status
key C-s
text parser
view-search wait 3000
key Enter
view-search status
key C-s
text zzzzz
view-search wait 3000
view-search status
key C-g
buffers open
key Home
key C-s
text gamma
view-search status
key C-g
key C-s
text zzzz
view-search status
key Escape
key Home
key C-s
text ta.txt
view-search status
key C-s
view-search status
key C-s
view-search status
key C-s
view-search status
key C-r
view-search status
key C-r
view-search status
key Enter
view-search status
key End
key C-r
text ta.txt
view-search status
key Escape
view-search status
focus ses_alpha
code-row select 0
key C-s
text parser
view-search wait 3000
view-search status
key C-r
view-search status
key C-s
view-search status
key C-s
view-search status
key C-s
view-search status
key C-g
view-search status
code-row select 3
key C-r
text parser
view-search wait 3000
view-search status
key C-g
view-search status
SCRIPT

set +e
HOME="$D276_WORK" TRICH_SECRET_TOKEN="$D276_TOKEN_VALUE" \
  API_KEY="$D276_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$D276_SOCK" --token-file "$D276_TOKEN" --role edit \
  --work "$D276_WORK" --exit-after-ready --script "$D276/script.txt" \
  --ppm-step-dir "$D276_STEPS" --ppm "$D276/final.ppm" \
  --width 800 --height 400 --no-syntax --theme dark \
  >"$D276/host.out" 2>"$D276/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 276: host exited $rc" >&2
  cat "$D276/host.out" "$D276/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D276/host.err" || {
  echo "test 276: host missing ready stage" >&2
  cat "$D276/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D276/host.out"; then
  echo "test 276: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D276/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D276/host.out"; then
  echo "test 276: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D276/host.out" >&2 || true
  exit 1
fi
if grep -Fq "$D276_TOKEN_VALUE" "$D276/host.out" "$D276/host.err" \
    "$D276/final.ppm" "$D276_STEPS"/*.ppm; then
  echo "test 276: leaked capability token" >&2
  exit 1
fi

export D276 D276_STEPS
node - "$D276/host.out" <<'NODE'
const fs = require('fs')
const dir = process.env.D276
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { vs: [], st: [], sel: [], wreq: [], filter: [], va: [] }
for (const line of lines) {
  if (line.startsWith('info view_search_status ')) pending.vs.push(line)
  else if (line.startsWith('info view_search action=')) pending.va.push(line)
  else if (line.startsWith('info buffers_status ')) pending.st.push(line)
  else if (line.startsWith('info buffers_filter ')) pending.filter.push(line)
  else if (line.startsWith('info buffers_select ') || line.startsWith('info attention_buffer_select ')) pending.sel.push(line)
  else if (line.startsWith('info window_request ')) pending.wreq.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { vs: [], st: [], sel: [], wreq: [], filter: [], va: [] }
    }
  }
}
function fail(msg) { console.error('test: 276 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function status(n) {
  const list = step(n).vs.filter(l => l.startsWith('info view_search_status '))
  if (!list.length) fail('missing view_search_status in step ' + n)
  return list[list.length - 1]
}
function match(n) {
  const l = status(n)
  const m = l.match(/ active=(\d+) scope=(\S+) query_len=(\d+) direction=(\w+) have_match=(\d+) failed=(\d+) match_row=(\d+) .*match_col=(\d+) match_count=(\d+) /)
  if (!m) fail('bad status ' + l)
  return { active: +m[1], scope: m[2], qlen: +m[3], dir: m[4], have: +m[5], failed: +m[6], row: +m[7], col: +m[8], count: +m[9], line: l }
}
function selection(n, kind) {
  const list = step(n).sel.filter(l => kind === 'attention'
    ? l.startsWith('info attention_buffer_select ')
    : l.startsWith('info buffers_select '))
  if (!list.length) return null
  const l = list[list.length - 1]
  const m = l.match(kind === 'attention'
    ? /^info attention_buffer_select index=(\d+) /
    : /^info buffers_select index=(\d+) /)
  return m ? +m[1] : null
}

// 1-6 setup and Buffers list open/Home origin row 0.
for (let n = 1; n <= 6; n++)
  if (!/response_ok=1 /.test(step(n).line)) fail('step ' + n + ' setup failed: ' + step(n).line)
if (selection(6, 'buffers') !== 0) fail('Buffers Home origin expected row 0, got ' + selection(6, 'buffers'))

// 7 C-s opens Buffers search; 8 text delta jumps forward from row 0.
{
  const s = match(9)
  if (!s.active || !s.have || s.failed || s.count !== 1) fail('buffers delta match status wrong: ' + s.line)
  if (s.row <= 0) fail('buffers delta expected a row after Home origin: ' + s.line)
  if (selection(8, 'buffers') !== s.row) fail('buffers delta selection mismatch')
  const origin = +s.line.match(/ origin=(\d+) /)[1]
  if (origin !== 0) fail('Buffers origin expected 0, got ' + origin)
  const cancelled = match(12)
  if (cancelled.active !== 0) fail('C-g did not close buffers search: ' + cancelled.line)
  if (!/ selection=0 /.test(status(12)))
    fail('C-g did not restore Buffers origin selection 0: ' + status(12))
  one(step(11).sel, / action=search-cancel /, 'buffers cancel restore log')
}
// 14-22: ta.txt matches beta/delta; C-s/C-r move between the two matches.
{
  const base = match(16)
  if (!base.active || !base.have || base.count !== 2) fail('ta.txt expected 2 Buffers matches: ' + base.line)
  if (selection(15, 'buffers') !== base.row) fail('ta.txt initial selection mismatch')
  const next = match(18)
  if (next.row <= base.row) fail('C-s did not move to a later Buffers match: ' + next.line)
  if (selection(17, 'buffers') !== next.row) fail('C-s selection mismatch')
  const prev = match(20)
  if (prev.row !== base.row) fail('C-r did not return to previous Buffers match: ' + prev.line)
  if (match(22).active !== 0) fail('Enter did not close Buffers search')
}
// 23 f is unbound (not a Buffers filter key); 25 / still opens filter editing.
{
  if (step(23).filter.some(l => / event=open /.test(l)))
    fail('f still opens Buffers filter: ' + JSON.stringify(step(23).filter))
  one(step(25).filter, / event=open .*source=key$/, '/ opens Buffers filter')
  one(step(27).filter, / event=cancel .*source=key$/, '/ filter Escape cancels')
}

// 29-44 Code Overview: attention row + live session rows.
{
  const selBeta = selection(32, 'attention')
  if (selBeta === null) fail('missing overview selection after Beta')
  if (selBeta !== 2) fail('overview Beta expected session row 2, got ' + selBeta)
  one(step(34).va, /^info view_search action=cancel scope=attention /, 'C-g overview cancel')
  const restored = selection(34, 'attention')
  if (restored !== 0) fail('C-g did not restore overview origin selection 0 (got ' + restored + ')')
  const alpha = match(38)
  if (!alpha.active || !alpha.have || alpha.count !== 2) fail('overview Alpha expected 2 matches: ' + alpha.line)
  const nextSel = selection(39, 'attention')
  if (nextSel !== 1) fail('overview C-s expected session row 1, got ' + nextSel)
  const prevSel = selection(41, 'attention')
  if (prevSel !== 0) fail('overview C-r expected row 0, got ' + prevSel)
  if (match(44).active !== 0) fail('overview Enter did not close search')
}

// 45-61 Code transcript: async workspace-search lines -> code-row selection.
{
  const s = match(50)
  if (!s.active || !s.have || s.failed || s.count < 2) fail('code parser match status: ' + s.line)
  one(step(48).wreq, new RegExp('op=code-row .*"action":"select","index":' + s.row + '($|,)'), 'code search select request')
  const s2 = match(52)
  if (s2.row === s.row) fail('code C-s did not advance match row: ' + s2.line)
  if (s2.count !== s.count) fail('code C-s changed match_count')
  const s3 = match(54)
  if (s3.row !== s.row) fail('code C-r did not return to previous match row: ' + s3.line)
  if (match(56).active !== 0) fail('code C-g did not close search')
  if (!/ selection=0 /.test(status(56))) fail('code cancel did not restore origin row 0: ' + status(56))
  one(step(55).wreq, /op=code-row .*"view":"view-1","action":"select","index":0/, 'code cancel restore request')
  const sa = match(61)
  if (sa.active !== 0) fail('code Enter did not close search')
  if (sa.have !== 0) fail('code accept should clear match state')
}

// 62-66 no-match Code; 67-76 match highlighting in all three views.
{
  const noMatch = match(65)
  if (noMatch.active !== 1 || noMatch.have !== 0 || noMatch.failed !== 1)
    fail('code no-match status wrong: ' + noMatch.line)
  one(step(66).va, /^info view_search action=cancel scope=code /, 'code no-match C-g cancel')
  const bufGamma = match(71)
  if (!bufGamma.active || !bufGamma.have || bufGamma.failed) fail('buffers gamma highlight status wrong: ' + bufGamma.line)
  const bufNo = match(75)
  if (bufNo.active !== 1 || bufNo.have !== 0 || bufNo.failed !== 1) fail('buffers no-match status wrong: ' + bufNo.line)
  one(step(76).va, /^info view_search action=cancel scope=buffers /, 'buffers no-match Escape cancel')
  const stepsDir = process.env.D276_STEPS
  function readPPM(file) {
    const b = fs.readFileSync(file)
    let p = 0
    function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
    tok(); const w = +tok(), h = +tok(); tok(); p++
    return { w, h, d: b.subarray(p) }
  }
  function accent(file) {
    const im = readPPM(file)
    let n = 0
    for (let i = 0; i < im.d.length; i += 3)
      if (im.d[i] === 38 && im.d[i + 1] === 139 && im.d[i + 2] === 210) n++
    return n
  }
  const withMatch = accent(stepsDir + '/step-71.ppm')
  const noMatchPpm = accent(stepsDir + '/step-75.ppm')
  if (withMatch <= noMatchPpm + 100)
    fail('matched Buffers search did not draw prompt_border highlight (accent ' + withMatch + ' vs ' + noMatchPpm + ')')
  const codeMatch = accent(stepsDir + '/step-50.ppm')
  const codeNo = accent(stepsDir + '/step-65.ppm')
  if (codeMatch <= codeNo + 100)
    fail('matched Code search did not draw prompt_border highlight (accent ' + codeMatch + ' vs ' + codeNo + ')')
  const ovMatch = accent(stepsDir + '/step-38.ppm')
  const ovNo = accent(stepsDir + '/step-29.ppm')
  if (ovMatch <= ovNo + 100)
    fail('matched Code Overview search did not draw prompt_border highlight (accent ' + ovMatch + ' vs ' + ovNo + ')')
}

// 77-98 Buffers no-wrap stop at view ends + C-r opens backward search.
{
  const b0 = match(80)
  if (!b0.have || b0.failed || b0.count !== 2 || b0.dir !== 'forward')
    fail('buffers ta.txt forward start wrong: ' + b0.line)
  if (b0.row <= 0) fail('buffers ta.txt forward should pick a row after Home origin: ' + b0.line)
  const b1 = match(82)
  if (!b1.have || b1.failed || b1.row <= b0.row) fail('buffers C-s next wrong: ' + b1.line)
  const end1 = match(84)
  if (end1.have !== 0 || end1.failed !== 1 || end1.row !== b1.row || end1.active !== 1)
    fail('buffers C-s past end did not stop at last match: ' + end1.line)
  if (selection(83, 'buffers') !== null) fail('C-s past end should not move selection')
  const end2 = match(86)
  if (end2.have !== 0 || end2.failed !== 1 || end2.row !== b1.row)
    fail('buffers repeated C-s at end changed state: ' + end2.line)
  const back = match(88)
  if (!back.have || back.failed || back.row !== b0.row) fail('buffers C-r recover wrong: ' + back.line)
  const front = match(90)
  if (front.have !== 0 || front.failed !== 1 || front.row !== b0.row || front.active !== 1)
    fail('buffers C-r past start did not stop at first match: ' + front.line)
  if (match(92).active !== 0) fail('Enter did not close Buffers no-wrap search')
  // 93 End (origin last row); 94 C-r opens backward; 95 ta.txt picks last match.
  const bwd = match(96)
  if (!bwd.active || !bwd.have || bwd.failed || bwd.dir !== 'backward' ||
      bwd.row !== b1.row || bwd.count !== 2)
    fail('C-r backward-open Buffers search wrong: ' + bwd.line)
  if (selection(95, 'buffers') !== b1.row) fail('C-r backward-open selection expected row ' + b1.row)
  if (match(98).active !== 0) fail('Escape did not cancel backward Buffers search')
}

// 99-121 Code transcript no-wrap stop at ends + C-r opens backward search.
{
  const c0 = match(104)
  if (!c0.have || c0.failed || c0.count < 2 || c0.row !== 0)
    fail('code parser start wrong: ' + c0.line)
  const crou = match(106)
  if (crou.active !== 1 || crou.have !== 0 || crou.failed !== 1 || crou.row !== 0)
    fail('code C-r past start did not stop at first match: ' + crou.line)
  const crec = match(108)
  if (!crec.have || crec.failed || crec.row <= 0)
    fail('code C-s after failed C-r did not recover next match: ' + crec.line)
  const cnext = match(110)
  if (!cnext.have || cnext.failed || cnext.row <= crec.row)
    fail('code C-s to later match wrong: ' + cnext.line)
  const cend = match(112)
  if (cend.active !== 1 || cend.have !== 0 || cend.failed !== 1 ||
      cend.row !== cnext.row)
    fail('code C-s past end did not stop at last match: ' + cend.line)
  if (match(114).active !== 0) fail('code C-g did not close no-wrap search')
  if (!/ selection=0 /.test(status(114))) fail('code C-g restore origin 0 missing: ' + status(114))
  // 115 select row3; 116 C-r opens backward; 117 parser picks row2.
  const cbwd = match(119)
  if (!cbwd.active || !cbwd.have || cbwd.failed || cbwd.dir !== 'backward' ||
      cbwd.count < 2 || cbwd.row !== 2)
    fail('C-r backward-open Code search wrong: ' + cbwd.line)
  if (match(121).active !== 0) fail('code backward C-g did not close search')
  if (!/ selection=3 /.test(status(121))) fail('code backward C-g restore origin 3 missing: ' + status(121))
}
console.log('  view-search buffers/overview/code assertions PASS')
NODE
printf '%s\n' 'test: PASS general in-view C-s jump search (Buffers/Code Overview/Code) + f removed from Buffers'
