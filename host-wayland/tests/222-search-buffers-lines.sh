#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 222. Bred search-lines / search-buffers extensions + search-files gaps:
# case-insensitive multiline buffer/line search results, shared search-lines
# prompt history, Enter jump, g rerun, o other pane, search-files recurse option
# and C-u toggle / g rerun / o other pane.
S222_DIR="$TMP/search222"
S222_RT="$S222_DIR/runtime"
S222_WORK="$S222_DIR/work"
S222_SOCK="$S222_RT/context.sock"
S222_TOKEN="$S222_RT/token"
mkdir -p "$S222_RT" "$S222_WORK/sub"
chmod 700 "$S222_RT"
printf 'alpha needle\nbeta\ngamma Needle upper\n' >"$S222_WORK/alpha.txt"
printf 'beta needle\nsecond line\n' >"$S222_WORK/beta.txt"
printf 'sub needle\n' >"$S222_WORK/sub/gamma.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$S222_RT" --work "$S222_WORK" \
  --context-id ctx-host-s222 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$S222_DIR/svc.out" 2>"$S222_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S222_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 222 service exited early" >&2
    cat "$S222_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S222_SOCK" ] || {
  echo "test: 222 context socket did not appear" >&2
  cat "$S222_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$S222_DIR/script.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1
command run search buffers
text needle
key Enter
search wait 1000
search status
search select 1
key Enter
search open buffers
search query needle
search submit
search wait 1000
key g
search wait 1000
search status
search select 2
key o
open-file alpha.txt 1 1
command run search lines
key A-p
key Enter
search wait 1000
search status
search select 1
key Enter
command run match lines
key Escape
command run match buffers
key Escape
command run search files
text needle
key Enter
search wait 1000
search status
key g
search wait 1000
search status
key Escape
key C-u
command run search files
text needle
key Enter
search wait 1000
search status
key Escape
search open files
search query needle
search submit
search wait 1000
search select 1
key o
key Escape
options set core.search.files.recurse true
options close
command run search files
text needle
key Enter
search wait 1000
search status
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$S222_SOCK" --token-file "$S222_TOKEN" --role edit \
  --exit-after-ready --script "$S222_DIR/script.txt" \
  --width 800 --height 400 --no-syntax \
  >"$S222_DIR/out" 2>"$S222_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 222 host exited $rc" >&2
  cat "$S222_DIR/out" "$S222_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$S222_DIR/err" || {
  echo "test: 222 host missing ready stage" >&2
  cat "$S222_DIR/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$S222_DIR/out"; then
  echo "test: 222 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$S222_DIR/out" >&2 || true
  cat "$S222_DIR/out" >&2 || true
  exit 1
fi
node - "$S222_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = blank()
function blank() {
  return { prompts: [], histories: [], searches: [], results: [], opens: [], reqs: [], misc: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info search_history ')) pending.histories.push(line)
  else if (line.startsWith('info search_request ')) pending.searches.push(line)
  else if (line.startsWith('info search_open ') || line.startsWith('info search_open_result ') ||
           line.startsWith('info search_status ') || line.startsWith('info search_rerun ') ||
           line.startsWith('info search_select ') ||
           line.startsWith('info search_result ') || line.startsWith('info service_search_response '))
    pending.searches.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 222 ' + msg); process.exit(1) }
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
const allSearches = Object.values(steps).flatMap(s => s.searches)
const total = Object.keys(steps).length
for (let n = 1; n <= total; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// 1-9: search buffers case-insensitive, select alpha line 3, Enter jumps.
one(step(3).searches, /^info search_open kind=buffers mode=literal /, 'search buffers prompt')
one(step(5).searches, /^info search_request .* ok=1 kind=buffers mode=literal case_sensitive=0 /, 'buffers request')
one(allSearches, /^info search_result .* matches=3 shown=3 .* code= kind=buffers source=poll$/, 'buffers result count')
one(step(7).searches, /^info search_status .* shown=3 /, 'buffers status')
one(step(8).searches, /^info search_select action=select index=1 count=3 event=script$/, 'buffers select')
one(step(9).searches, /^info search_open_result index=1 line=3 col=7 ok=1 response_ok=1 code= source=key$/, 'buffers Enter open log')
one([step(9).line], /active_kind=editable active_title=".*alpha\.txt".*cursor_line=2/, 'buffers Enter jumps line 3')
// 10-18: g rerun, o other pane split.
one(step(14).searches, /^info search_rerun ok=1 kind=buffers source=key$/, 'buffers g rerun')
one(step(16).searches, /^info search_status .* shown=3 /, 'buffers rerun status')
one(step(18).searches, /^info search_open_result index=2 line=1 col=6 other=1 ok=1 response_ok=1 /, 'buffers o other pane')
one([step(18).line], /active_title=".*beta\.txt".*cursor_line=0/, 'buffers o opens beta line 1')
// 19-26: search lines uses shared history and jumps selected alpha line 3.
one(step(20).searches, /^info search_open kind=lines mode=literal /, 'search lines prompt')
one(step(21).prompts, /kind=search-query .*text="<redacted>" event=history$/, 'shared A-p history recall')
one(step(21).histories, /^info search_history kind=lines hist=search lines action=prev index=0 count=1$/, 'shared lines history metadata')
one(step(22).searches, /^info search_request .* ok=1 kind=lines mode=literal case_sensitive=0 /, 'lines request')
one(allSearches, /^info search_result .* matches=2 shown=2 .* code= kind=lines source=poll$/, 'lines result count')
one(step(25).searches, /^info search_select action=select index=1 count=2 event=script$/, 'lines select')
one(step(26).searches, /^info search_open_result index=1 line=3 col=7 ok=1 response_ok=1 code= source=key$/, 'lines Enter open')
one([step(26).line], /active_kind=editable active_title=".*alpha\.txt".*cursor_line=2/, 'lines Enter jumps line 3')
// 27-30: match lines/buffers open regex prompts.
one(step(27).searches, /^info search_open kind=lines mode=regex /, 'match lines regex prompt')
one(step(29).searches, /^info search_open kind=buffers mode=regex /, 'match buffers regex prompt')
// 31-38: search files default non-recursive; g rerun.
one(step(31).searches, /^info search_open mode=literal .* recurse=0$/, 'search files default recurse=0')
one(step(33).searches, /^info search_request .* mode=literal /, 'files request')
one(allSearches, /^info search_result .* matches=2 shown=2 .* source=poll$/, 'files nonrecursive count')
one(step(36).searches, /^info search_rerun ok=1 kind=files source=key$/, 'files g rerun')
one(step(38).searches, /^info search_status .* shown=2 /, 'files rerun status')
// 39-45: C-u toggles recurse on for search files.
one(step(41).searches, /^info search_open mode=literal .* recurse=1$/, 'C-u search files recurse=1')
one(step(43).searches, /^info search_request .* mode=literal /, 'files recursive request')
one(allSearches, /^info search_result .* matches=3 shown=3 .* kind=buffers source=poll$/, 'buffers result count present')
// 46-52: script files open + o other pane.
one(step(47).searches, /^info search_open mode=literal /, 'script search open files')

one(step(51).searches, /^info search_select action=select index=1 count=3 event=script$/, 'files script select')
one(step(52).searches, /^info search_open_result index=1 line=1 col=6 other=1 ok=1 /, 'files o other pane')
// 54-61: core.search.files.recurse option true makes search files recursive.
one(step(56).searches, /^info search_open mode=literal .* recurse=1$/, 'option recurse search_open')
one(step(58).searches, /^info search_request .* mode=literal /, 'option recurse request')
one(step(58).searches, /^info search_result .* matches=3 shown=3 .* source=poll$/, 'option recurse result count')
one(step(60).searches, /^info search_status .* shown=3 /, 'option recurse status')
console.log('  search buffers/lines + search files gaps assertions PASS')
NODE
echo "test: PASS 222 search buffers/lines and search files gaps"
