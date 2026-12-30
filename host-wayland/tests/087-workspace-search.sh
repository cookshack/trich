#!/bin/sh
# weight: 3500 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# Native host workspace-search UI (async read-only workspace-search +
# workspace-search-cancel) under headless Weston. Covers A-x command search,
# query/path prompts, literal/regex/case/subdir/no-match/truncated/timeout/
# cancel/error cases, deterministic overlay navigation and exact-line open,
# async responses while other service ops continue, stale response handling,
# PPM/ink and query/result/token non-leak.
WS_DIR="$TMP/ws"
WS_RUNTIME="$WS_DIR/runtime"
WS_WORK="$WS_DIR/work"
WS_SOCK="$WS_RUNTIME/context.sock"
WS_TOKEN="$WS_RUNTIME/token"
WS_STEPS="$WS_DIR/steps"
mkdir -p "$WS_RUNTIME" "$WS_WORK/sub" "$WS_STEPS"
chmod 700 "$WS_RUNTIME"
printf 'needle first\nno\nneedle twice needle\nNeedle upper\n' >"$WS_WORK/a.txt"
printf 'Needle upper\nneedle lower\n' >"$WS_WORK/sub/b.txt"
printf 'a.c literal\nabc regex\n' >"$WS_WORK/regex.txt"
printf 'line one\nline two\nxx NAVNEEDLE here\nline four\nNAVNEEDLE tail\n' >"$WS_WORK/nav.txt"
printf 'y NAVNEEDLE two\n' >"$WS_WORK/nav2.txt"
printf 'before SEARCHQUERYSECRET123 suffix TAG_RESULT_SECRET_456 after\n' >"$WS_WORK/secret.txt"
node - "$WS_WORK/many.txt" <<'NODE'
const fs = require('fs')
const lines = []
for (let i = 0; i < 150; i++)
  lines.push('captoken line ' + i)
fs.writeFileSync(process.argv[2], lines.join('\n') + '\n')
NODE
"$GO_WRAPPER" --service socket --runtime-dir "$WS_RUNTIME" \
  --work "$WS_WORK" --context-id ctx-host-ws --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$WS_DIR/svc.out" 2>"$WS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$WS_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: workspace-search service exited early" >&2
    cat "$WS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$WS_SOCK" ] || {
  echo "test: workspace-search socket did not appear" >&2
  cat "$WS_DIR/svc.err" >&2 || true
  exit 1
}
WS_TOKEN_VALUE=$(cat "$WS_TOKEN")
cat >"$WS_DIR/script.txt" <<'EOF'
command list
command open search
command select search files
command submit
key Escape
command run match files
key Escape
search open literal
search query needle
search submit
search wait 5000
search status
search cancel
search open literal
search query zzznomatchzzz
search submit
search wait 5000
search status
search cancel
search open literal
search query a.c
search submit
search wait 5000
search status
search cancel
search open regex
search query a.c
search submit
search wait 5000
search status
search cancel
search open literal
search path sub
search query needle
search submit
search wait 5000
search status
search cancel
search open literal
text needle
key A-c
key Tab
keys C-a C-k
text sub
key Tab
key Enter
search wait 5000
search status
search cancel
search open literal
search path .
search query captoken
search limit 3
search submit
search wait 5000
search status
search cancel
search limit 200
search open literal
search query SEARCHQUERYSECRET123
search submit
search wait 5000
search status
search cancel
search open literal
search submit
key Escape
search open literal
search query NAVNEEDLE
search submit
search wait 5000
search status
key C-n
key j
key Down
key k
key Up
key C-p
search next
search prev
search select 2
search status
search open-result 0
search status
search open literal
search query NAVNEEDLE
search submit
search wait 5000
search select 2
key Enter
search status
search open regex
search query SECRETBADREGEX_[
search submit
search wait 5000
search status
key C-g
search open literal
search query needle
search submit
search wait 5000
key Escape
search open literal
search query needle
search submit
search wait 5000
key C-g
search open literal
key C-g
search status
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$WS_SOCK" --token-file "$WS_TOKEN" --role edit \
  --work "$WS_WORK" --exit-after-ready --script "$WS_DIR/script.txt" \
  --ppm-step-dir "$WS_STEPS" --ppm "$WS_DIR/ws.ppm" \
  --width 800 --height 400 >"$WS_DIR/run.out" 2>"$WS_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: workspace-search host exited $rc" >&2
  cat "$WS_DIR/run.out" "$WS_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$WS_DIR/run.err" || {
  echo "test: workspace-search host missing ready stage" >&2
  cat "$WS_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$WS_DIR/run.out"; then
  echo "test: workspace-search host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$WS_DIR/run.out" >&2 || true
  exit 1
fi
WS_DIR="$WS_DIR" WS_WORK="$WS_WORK" node - "$WS_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = []
const work = process.env.WS_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const all = []
let pending = blank()
function blank() {
  return { lines: [], prompts: [], errors: [], statuses: [], commands: [], overlays: [], executes: [], reqs: [], results: [], selects: [], opens: [], options: [], searches: [], svcSearch: [], svcResp: [], lists: [], misc: [] }
}
function fail(msg) { console.error('test: workspace-search ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.lists.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info search_request ')) pending.searches.push(line)
  else if (line.startsWith('info search_result ')) pending.results.push(line)
  else if (line.startsWith('info search_select ')) pending.selects.push(line)
  else if (line.startsWith('info search_open_result ')) pending.opens.push(line)
  else if (line.startsWith('info search_option ')) pending.options.push(line)
  else if (line.startsWith('info service_search_response ')) pending.svcSearch.push(line)
  else if (line.startsWith('info service_response ')) pending.svcResp.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      const step = Number(m[1])
      steps[step] = { line, ...pending }
      all.push(...pending.lines)
      pending = blank()
    }
  }
  else if (line.startsWith('info host_prompt_result ')) pending.misc.push(line)
  else if (line.startsWith('info search_status ')) pending.searches.push(line)
  else if (line.startsWith('info search_open ')) pending.searches.push(line)
  else if (line.startsWith('info search_cancel ')) pending.searches.push(line)
  else if (line.startsWith('info search_cancel_request ')) pending.searches.push(line)
  else if (line.startsWith('info search_wait ')) pending.searches.push(line)
  else if (line.startsWith('info search_stale ')) pending.searches.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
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
function seqOf(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
function searchId(n) {
  const l = step(n).searches.find(x => x.startsWith('info search_request '))
  if (!l) fail('missing search_request in step ' + n)
  const m = l.match(/ id=(w\d+)/)
  if (!m) fail('missing search id in step ' + n)
  return m[1]
}
function oneLine(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re)
}
// Command registry/searchability via A-x execute.
const listLines = step(1).lists
for (const name of ['search files', 'search files recursively', 'match files', 'match files recursively', 'search lines', 'match lines', 'search buffers', 'match buffers'])
  one(listLines, new RegExp(' host_command_list index=\\d+ name="' + name + '" key="" contexts=service description="[^"]+"'), 'command list ' + name)
one(step(2).overlays, /execute_overlay active=1 kind=execute needle="search" .*results="search buffers\|search files\|search files recursively\|search lines\|apt search\|vc log search\|vc log search one-line" .*event=open mode=dir/, 'A-x search overlay')
one(step(3).overlays, /execute_overlay .*selection=\d+ command="search files"/, 'execute select search files')
one(step(4).commands, /host_command kind=execute command="search files" source=prompt context=service ok=1/, 'execute submit search files')
one(step(4).prompts, /host_prompt active=1 kind=search-query .*event=open/, 'search files opens prompt')
one(step(5).prompts, /host_prompt .*kind=search-query .*event=cancel/, 'Escape cancels search query prompt')
one(step(6).commands, /host_command kind=execute command="match files" source=direct context=service ok=1/, 'command run match files')
one(step(6).prompts, /host_prompt active=1 kind=search-query .*event=open/, 'match files opens prompt')
one(step(6).searches, /search_open mode=regex /, 'match files regex mode')
one(step(7).prompts, /host_prompt .*kind=search-query .*event=cancel/, 'Escape cancels regex prompt')
// Literal search, no seq bump, no mutation, status counts.
one(step(10).searches, /^info search_request id=w\d+ op=workspace-search ok=1 mode=literal path="\." case_sensitive=1 limit=200 timeout_ms=5000 source=prompt$/, 'literal request')
const litId = searchId(10)
oneLine(new RegExp('^info service_search_response id=' + litId + ' ok=1 status=complete count=3 matches=3 truncated=0 .*timed_out=0 cancelled=0 .* code=$'), 'literal service response')
oneLine(new RegExp('^info search_result id=' + litId + ' ok=1 status=complete matches=3 shown=3 match_count=3 truncated=0 .*source=poll$'), 'literal result')
one(step(12).searches, /^info search_status active=1 kind=search-results in_flight=0 pending=0 have_result=1 ok=1 status=complete match_count=3 shown=3 truncated=0 timed_out=0 cancelled=0 .*selection=0 mode=literal path="\." case_sensitive=1 limit=200 timeout_ms=5000 query_len=6 query_set=1 source=script$/, 'literal status')
if (seqOf(10) !== seqOf(9) + 1 || seqOf(11) !== seqOf(10) || seqOf(12) !== seqOf(10))
  fail('search result buffer seq bump mismatch ' + seqOf(9) + ' ' + seqOf(10) + ' ' + seqOf(11) + ' ' + seqOf(12))
if (!step(10).reqs.some(l => /op=builtin .*fields=".*surface":"search"/.test(l)))
  fail('search result did not open builtin search buffer')
if (!lines.some(l => /^info search_view action=open .* kind=files /.test(l)))
  fail('search_view open log missing')
none(step(12).misc, /host_prompt_result/, 'search has no prompt result')
one(step(13).searches, /^info search_cancel kind=search-results in_flight=0 ok=1 source=script$/, 'close results')
one([step(13).line], /views=1 /, 'closing search result buffer restored prior view')
// No matches and empty query.
one(step(16).searches, /^info search_request id=w\d+ op=workspace-search ok=1 mode=literal path="\." /, 'nomatch request')
const nomatchId = searchId(16)
oneLine(new RegExp('^info search_result id=' + nomatchId + ' .*status=complete matches=0 shown=0 match_count=0 '), 'nomatch result')
one(step(18).searches, /^info search_status .*status=complete match_count=0 shown=0 /, 'nomatch status')
one(step(18).statuses, /Host prompt \[search-results\]: .*\(no matches\)/, 'nomatch status bar')
one(step(22).searches, /op=workspace-search ok=1 mode=literal .*source=prompt$/, 'literal metachar request')
one(step(24).searches, /^info search_status .*status=complete match_count=1 shown=1 /, 'literal metachar count')
// Regex vs literal, case-sensitive vs insensitive, subdir.
one(step(28).searches, /^info search_request .*mode=regex .*case_sensitive=1 /, 'regex request')
one(step(30).searches, /^info search_status .*status=complete match_count=2 shown=2 .*mode=regex .*case_sensitive=1 /, 'regex count')
one(step(33).options, /^info search_option path="sub" event=script$/, 'subdir option')
one(step(35).searches, /^info search_request .*mode=literal path="sub" case_sensitive=1 /, 'subdir request')
one(step(37).searches, /^info search_status .*status=complete match_count=1 shown=1 .*mode=literal path="sub" case_sensitive=1 /, 'subdir count')
// Prompt keys: shared text, A-c case toggle, Tab path -> query -> submit.
one(step(41).options, /^info search_option case_sensitive=0 event=key$/, 'A-c case toggle')
one(step(41).prompts, /host_prompt active=1 kind=search-query .*text="<redacted>"/, 'query prompt redacted')
one(step(42).prompts, /host_prompt active=1 kind=search-path .*text="<redacted>"/, 'Tab opens path prompt')
one(step(45).prompts, /host_prompt active=1 kind=search-query .*text="<redacted>"/, 'Tab returns query prompt')
one(step(46).searches, /^info search_request .*mode=literal path="sub" case_sensitive=0 /, 'key prompt submit request')
one(step(48).searches, /^info search_status .*status=complete match_count=2 shown=2 .*mode=literal path="sub" case_sensitive=0 /, 'case-insensitive subdir count')
// Truncation indicator.
one(step(53).options, /^info search_option limit=3 event=script$/, 'limit option')
one(step(56).searches, /^info search_status .*status=complete match_count=3 shown=3 truncated=1 /, 'truncated status')
one(step(56).statuses, /Host prompt \[search-results\]: .*\(truncated\)/, 'truncated status bar')
// Secret query/result not logged; cancel; empty query no request.
one(step(61).searches, /^info search_request .*ok=1 /, 'secret query request')
one(step(63).searches, /^info search_status .*status=complete match_count=1 shown=1 /, 'secret query result')
one(step(66).errors, /^info host_prompt_error kind=search-query target= reason=empty_query$/, 'empty query error')
none(step(66).searches, /^info search_request /, 'empty query no request')
one(step(67).searches, /^info search_cancel kind=search-query in_flight=0 ok=1 source=key$/, 'Escape query cancel')
// Navigation with keys and script hooks; status selection.
one(step(72).searches, /^info search_status .*status=complete match_count=3 shown=3 .*selection=0 /, 'nav initial')
one(step(73).selects, /^info search_select action=next index=1 count=3 event=key$/, 'C-n next')
one(step(74).selects, /^info search_select action=next index=2 count=3 event=key$/, 'j next')
one(step(75).selects, /^info search_select action=next index=2 count=3 event=key$/, 'Down clamp')
one(step(76).selects, /^info search_select action=prev index=1 count=3 event=key$/, 'k prev')
one(step(77).selects, /^info search_select action=prev index=0 count=3 event=key$/, 'Up prev')
one(step(78).selects, /^info search_select action=prev index=0 count=3 event=key$/, 'C-p clamp')
one(step(79).selects, /^info search_select action=next index=1 count=3 event=script$/, 'script next')
one(step(80).selects, /^info search_select action=prev index=0 count=3 event=script$/, 'script prev')
one(step(81).selects, /^info search_select action=select index=2 count=3 event=script$/, 'script select')
one(step(82).searches, /^info search_status .*selection=2 /, 'selection status')
// Open result exact line/col via script and Enter key.
one(step(83).opens, /^info search_open_result index=0 line=3 col=4 ok=1 response_ok=1 code= source=script$/, 'open result script log')
one(step(83).reqs, new RegExp('op=open-file .*"path":"' + wesc + '/nav\\.txt","line":3,"col":4,"replace":true'), 'open result request')
one([step(83).line], new RegExp('active_kind=editable active_title="' + wesc + '/nav\\.txt".*cursor_col=3 cursor_line=2'), 'open result cursor exact')
one(step(84).searches, /^info search_status active=0 .*have_result=1 .*selection=0 /, 'open result closed overlay')
one(step(89).selects, /^info search_select action=select index=2 count=3 event=script$/, 'select before Enter')
one(step(90).opens, /^info search_open_result index=2 line=1 col=3 ok=1 /, 'Enter open result log')
one(step(90).reqs, new RegExp('op=open-file .*"path":"' + wesc + '/nav2\\.txt","line":1,"col":3,"replace":true'), 'Enter open file request')
one([step(90).line], new RegExp('active_kind=editable active_title="' + wesc + '/nav2\\.txt".*cursor_col=2 cursor_line=0'), 'Enter open result cursor')
// Error result, Escape/C-g close.
const badReId = searchId(94)
oneLine(new RegExp('^info service_search_response id=' + badReId + ' ok=0 status=error count=0 matches=0 .* code=invalid_request$'), 'invalid regex service response')
oneLine(new RegExp('^info search_result id=' + badReId + ' .*ok=0 status=error .*code=invalid_request source=poll$'), 'invalid regex result')
one(step(96).statuses, /Host prompt \[search-results\]: .*\(invalid pattern\)/, 'error status bar')
one(step(97).searches, /^info search_cancel kind=search-results in_flight=0 ok=1 source=key$/, 'C-g closes error overlay')
one(step(102).searches, /^info search_cancel kind=search-results in_flight=0 ok=1 source=key$/, 'Escape closes results')
one(step(107).searches, /^info search_cancel kind=search-results in_flight=0 ok=1 source=key$/, 'C-g closes results')
one(step(109).searches, /^info search_cancel kind=search-query in_flight=0 ok=1 source=key$/, 'C-g closes query prompt')
one(step(110).searches, /^info search_status active=0 .*status=complete .*source=script$/, 'final inactive status')
console.log('  workspace-search normal assertions PASS')
NODE
check_ppm_ink "$WS_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$WS_STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$WS_STEPS/step-72.ppm" 800 400 100
check_ppm_ink "$WS_STEPS/step-73.ppm" 800 400 100
check_ppm_ink "$WS_STEPS/step-83.ppm" 800 400 100
check_ppm_ink "$WS_DIR/ws.ppm" 800 400 100
if cmp -s "$WS_STEPS/step-12.ppm" "$WS_STEPS/step-13.ppm"; then
  echo "test: workspace-search PPM cancel did not change overlay" >&2
  exit 1
fi
if cmp -s "$WS_STEPS/step-72.ppm" "$WS_STEPS/step-73.ppm"; then
  echo "test: workspace-search PPM selection highlight did not change" >&2
  exit 1
fi
if cmp -s "$WS_STEPS/step-08.ppm" "$WS_STEPS/step-12.ppm"; then
  echo "test: workspace-search PPM prompt/results did not change" >&2
  exit 1
fi
if cmp -s "$WS_STEPS/step-01.ppm" "$WS_STEPS/step-12.ppm"; then
  echo "test: workspace-search PPM execute/list did not change" >&2
  exit 1
fi
# Query/result/token must not appear in logs/output/workspace.
if grep -E 'SEARCHQUERYSECRET123|TAG_RESULT_SECRET_456|SECRETBADREGEX_\[|SUPERSECRETQUERY' \
   "$WS_DIR/run.out" "$WS_DIR/run.err" "$WS_DIR"/svc.* 2>/dev/null; then
  echo "test: workspace-search leaked query/result text into logs" >&2
  exit 1
fi
if grep -Fq "$WS_TOKEN_VALUE" "$WS_DIR"/run.out "$WS_DIR"/run.err "$WS_DIR"/svc.* 2>/dev/null; then
  echo "test: workspace-search capability token leaked into logs" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: workspace-search service died after host detach" >&2
  exit 1
}
cat >"$WS_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$WS_SOCK" --token-file "$WS_TOKEN" --role command \
  --session ses_ws_quit <"$WS_DIR/quit.jsonl" \
  >"$WS_DIR/quit.out" 2>"$WS_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: workspace-search service quit exit want 0 got $rc" >&2
  cat "$WS_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$WS_SOCK" ] && [ ! -e "$WS_TOKEN" ] || {
  echo "test: workspace-search service cleanup incomplete" >&2
  exit 1
}

# Async workspace-search while other service ops continue, in-flight cancel,
# stale responses, timeout and invalid regex under headless Weston.
WSS_DIR="$TMP/ws-slow"
WSS_RUNTIME="$WSS_DIR/runtime"
WSS_WORK="$WSS_DIR/work"
WSS_SOCK="$WSS_RUNTIME/context.sock"
WSS_TOKEN="$WSS_RUNTIME/token"
WSS_STEPS="$WSS_DIR/steps"
mkdir -p "$WSS_RUNTIME" "$WSS_WORK/slow" "$WSS_STEPS"
chmod 700 "$WSS_RUNTIME"
printf 'needle target\n' >"$WSS_WORK/hit.txt"
node - "$WSS_WORK/slow" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.argv[2]
const body = 'no match line\n'.repeat(60000)
for (let i = 0; i < 60; i++)
  fs.writeFileSync(path.join(dir, 'f' + String(i).padStart(4, '0') + '.txt'), body)
NODE
"$GO_WRAPPER" --service socket --runtime-dir "$WSS_RUNTIME" \
  --work "$WSS_WORK" --context-id ctx-host-ws-slow --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$WSS_DIR/svc.out" 2>"$WSS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$WSS_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: workspace-search slow service exited early" >&2
    cat "$WSS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$WSS_SOCK" ] || {
  echo "test: workspace-search slow socket did not appear" >&2
  cat "$WSS_DIR/svc.err" >&2 || true
  exit 1
}
WSS_TOKEN_VALUE=$(cat "$WSS_TOKEN")
cat >"$WSS_DIR/script.txt" <<'EOF'
search open literal
search query SLOWQUERYSECRET_654
search path slow
search submit
search status
open-file hit.txt 1 1
search status
search wait 10000
search status
search cancel
search open literal
search query SLOWQUERYSECRET_654
search path slow
search timeout 30000
search submit
search cancel
search wait 10000
search status
search timeout 5000
search open literal
search query needle
search path .
search submit
search wait 10000
search status
search cancel
search timeout 1
search open literal
search query SLOWQUERYSECRET_654
search path slow
search submit
search wait 10000
search status
key Escape
search timeout 5000
search open regex
search query SECRETBADREGEX_[
search submit
search wait 10000
search status
key C-g
search open literal
search query SLOWQUERYSECRET_654
search path slow
search timeout 30000
search submit
key C-g
search wait 10000
search status
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 60 "$BIN" --socket "$WSS_SOCK" --token-file "$WSS_TOKEN" --role edit \
  --work "$WSS_WORK" --exit-after-ready --script "$WSS_DIR/script.txt" \
  --ppm-step-dir "$WSS_STEPS" --ppm "$WSS_DIR/ws-slow.ppm" \
  --width 800 --height 400 >"$WSS_DIR/run.out" 2>"$WSS_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: workspace-search slow host exited $rc" >&2
  cat "$WSS_DIR/run.out" "$WSS_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$WSS_DIR/run.err" || {
  echo "test: workspace-search slow host missing ready stage" >&2
  cat "$WSS_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$WSS_DIR/run.out"; then
  echo "test: workspace-search slow host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$WSS_DIR/run.out" >&2 || true
  exit 1
fi
node - "$WSS_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { lines: [], searches: [], results: [], statuses: [], reqs: [], svcSearch: [], svcResp: [], misc: [] }
}
function fail(msg) { console.error('test: workspace-search slow ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info search_request ')) pending.searches.push(line)
  else if (line.startsWith('info search_result ')) pending.results.push(line)
  else if (line.startsWith('info search_status ')) pending.searches.push(line)
  else if (line.startsWith('info search_cancel')) pending.searches.push(line)
  else if (line.startsWith('info search_wait ')) pending.searches.push(line)
  else if (line.startsWith('info search_stale ')) pending.searches.push(line)
  else if (line.startsWith('info service_search_response ')) pending.svcSearch.push(line)
  else if (line.startsWith('info service_response ')) pending.svcResp.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function seqOf(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
const globalSearches = []
const globalSvc = []
for (const l of lines) {
  if (l.startsWith('info search_stale ')) globalSearches.push(l)
  if (l.startsWith('info service_search_response ')) globalSvc.push(l)
  if (l.startsWith('info window_request ') && l.includes('op=workspace-search-cancel')) globalSearches.push(l)
}
// Submit while slow search runs; open-file succeeds as a separate request;
// search result completes later without extra seq mutation.
one(step(4).searches, /^info search_request id=w\d+ op=workspace-search ok=1 mode=literal path="slow" /, 'slow request')
one(step(6).reqs, /op=open-file .*"path":"hit\.txt","line":1,"col":1/, 'sync open-file during search')
one([step(6).line], /active_kind=editable active_title="hit\.txt"/, 'sync open-file applied during search')
one(step(8).searches, /^info search_wait ok=1 pending=0 /, 'slow search wait')
one(step(9).searches, /^info search_status active=0 kind= .*have_result=1 .*status=complete match_count=0 shown=0 /, 'slow search complete in buried result buffer')
if (seqOf(6) !== seqOf(9))
  fail('search completion bumped seq after other op ' + seqOf(6) + ' -> ' + seqOf(9))
// In-flight cancel sends workspace-search-cancel; stale response ignored;
// subsequent search still works.
one(step(16).searches, /^info search_cancel kind=search-results in_flight=1 ok=1 source=script$/, 'script cancel inflight')
one(step(16).reqs, /op=workspace-search-cancel .*"request_id":"w\d+"/, 'cancel request sent')
one(step(18).searches, /^info search_status active=0 .*in_flight=0 pending=0 /, 'cancel leaves clean inactive state')
one(step(25).searches, /^info search_status active=1 .*status=complete match_count=1 shown=1 /, 'search after cancel works')
// Timeout result.
one(step(33).searches, /^info search_status active=1 .*status=timed_out match_count=\d+ shown=\d+ truncated=\d+ timed_out=1 /, 'timeout status')
one(step(33).statuses, /Host prompt \[search-results\]: .*\(timed out\)/, 'timeout status bar')
// Invalid regex error.
one(step(40).statuses, /Host prompt \[search-results\]: .*\(invalid pattern\)/, 'error status bar')
// C-g cancels in-flight search via workspace-search-cancel.
one(step(47).searches, /^info search_cancel kind=search-results in_flight=1 ok=1 source=key$/, 'C-g cancel inflight')
one(step(47).reqs, /op=workspace-search-cancel .*"request_id":"w\d+"/, 'C-g cancel request')
one(step(49).searches, /^info search_status active=0 .*in_flight=0 pending=0 /, 'C-g cancel inactive')
if (!globalSearches.some(l => l.startsWith('info search_stale ')))
  fail('missing stale response handling after cancel')
if (!globalSvc.some(l => /status=cancelled/.test(l)))
  fail('missing cancelled service search response')
console.log('  workspace-search async/cancel/timeout assertions PASS')
NODE
check_ppm_ink "$WSS_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$WSS_STEPS/step-33.ppm" 800 400 100
check_ppm_ink "$WSS_DIR/ws-slow.ppm" 800 400 100
if grep -E 'SLOWQUERYSECRET_654|SECRETBADREGEX_\[' "$WSS_DIR/run.out" "$WSS_DIR/run.err" "$WSS_DIR"/svc.* 2>/dev/null; then
  echo "test: workspace-search slow leaked query text into logs" >&2
  exit 1
fi
if grep -Fq "$WSS_TOKEN_VALUE" "$WSS_DIR"/run.out "$WSS_DIR"/run.err "$WSS_DIR"/svc.* 2>/dev/null; then
  echo "test: workspace-search slow capability token leaked into logs" >&2
  exit 1
fi
cat >"$WSS_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$WSS_SOCK" --token-file "$WSS_TOKEN" --role command \
  --session ses_ws_slow_quit <"$WSS_DIR/quit.jsonl" \
  >"$WSS_DIR/quit.out" 2>"$WSS_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: workspace-search slow service quit exit want 0 got $rc" >&2
  cat "$WSS_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS native host workspace-search UI (async/overlay/prompt/open-result/PPM/no-leak) under Weston"

