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
buffers select alpha.txt
key C-s
text gamma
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
key C-s
text gamma
view-search status
key C-g
key C-s
text zzzz
view-search status
key Escape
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
  const m = l.match(/ active=(\d+) .*have_match=(\d+) failed=(\d+) match_row=(\d+) .*match_col=(\d+) match_count=(\d+) /)
  if (!m) fail('bad status ' + l)
  return { active: +m[1], have: +m[2], failed: +m[3], row: +m[4], col: +m[5], count: +m[6], line: l }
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

// 1-8 setup and Buffers list open/select origin alpha.txt.
for (let n = 1; n <= 8; n++)
  if (!/response_ok=1 /.test(step(n).line)) fail('step ' + n + ' setup failed: ' + step(n).line)
if (selection(6, 'buffers') === null) fail('buffers select origin did not log')

// 7 C-s opens Buffers search; 8 text gamma jumps to gamma.txt.
one(step(9).vs, /^info view_search_status active=1 scope=buffers /, 'buffers search still active after query')
{
  const s = match(9)
  if (!s.active || !s.have || s.failed || s.count !== 1) fail('buffers gamma match status wrong: ' + s.line)
  { const mm = s.line.match(/ origin=(\d+) /); if (!mm) fail('missing origin'); }
}
// 10 buffers status; 11 C-g cancels restoring origin (step 12 status, 13 status unstaged).
{
  const cancelled = match(12)
  if (cancelled.active !== 0) fail('C-g did not close buffers search: ' + cancelled.line)
  {
    const origin = +status(9).match(/ origin=(\d+) /)[1]
    if (!new RegExp(' selection=' + origin + ' ').test(status(12)))
      fail('C-g did not restore Buffers origin selection ' + origin + ': ' + status(12))
  }
  one(step(11).sel, / action=search-cancel /, 'buffers cancel restore log')
}
// 14-20: ta.txt matches beta/delta; C-s/C-r cycle; Enter accepts.
{
  const base = match(16)
  if (!base.active || !base.have || base.count !== 2) fail('ta.txt expected 2 Buffers matches: ' + base.line)
  if (selection(15, 'buffers') !== base.row) fail('ta.txt initial selection mismatch')
  const next = match(18)
  if (next.row === base.row) fail('C-s did not move to next Buffers match: ' + next.line)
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
// 31 C-s opens; 32 text Beta moves to session row 2.
{
  const selBeta = selection(32, 'attention')
  if (selBeta === null) fail('missing overview selection after Beta')
  // Beta session is combined row 2 (attention index 0, sessions 1 and 2).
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
// 62-66: no-match Code search reports failed and restores origin; 67-75:
// match highlighting is drawn (accent-filled current match vs no-match frame).
{
  const noMatch = match(65)
  if (noMatch.active !== 1 || noMatch.have !== 0 || noMatch.failed !== 1)
    fail('code no-match status wrong: ' + noMatch.line)
  one(step(66).va, /^info view_search action=cancel scope=code /, 'code no-match C-g cancel')
  const bufGamma = match(70)
  if (!bufGamma.active || !bufGamma.have || bufGamma.failed) fail('buffers gamma highlight status wrong: ' + bufGamma.line)
  const bufNo = match(74)
  if (bufNo.active !== 1 || bufNo.have !== 0 || bufNo.failed !== 1) fail('buffers no-match status wrong: ' + bufNo.line)
  one(step(75).va, /^info view_search action=cancel scope=buffers /, 'buffers no-match Escape cancel')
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
  const withMatch = accent(stepsDir + '/step-70.ppm')
  const noMatchPpm = accent(stepsDir + '/step-74.ppm')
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
console.log('  view-search buffers/overview/code assertions PASS')
NODE
printf '%s\n' 'test: PASS general in-view C-s jump search (Buffers/Code Overview/Code) + f removed from Buffers'
