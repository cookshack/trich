#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 226. Switch-to-Buffer filter input renders inside the pane buffer (not the
# echo/status bar), and search results render as a pane-local builtin buffer
# listed in Buffers instead of a window overlay. Covers prompt row PPM/text
# log, Backspace/edit filtering, search result builtin identity/ring/buffers
# list round-trip, Enter open, and query/token non-leak.
B226_DIR="$TMP/buffers226"
B226_RT="$B226_DIR/runtime"
B226_WORK="$B226_DIR/work"
B226_SOCK="$B226_RT/context.sock"
B226_TOKEN="$B226_RT/token"
B226_STEPS="$B226_DIR/steps"
B226_QUERY="BUF226QUERYSECRET_71c9"
mkdir -p "$B226_RT" "$B226_WORK" "$B226_STEPS"
chmod 700 "$B226_RT"
printf 'alpha %s\nsecond line\n' "$B226_QUERY" >"$B226_WORK/a.txt"
printf 'beta %s\n' "$B226_QUERY" >"$B226_WORK/b.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$B226_RT" --work "$B226_WORK" \
  --context-id ctx-host-b226 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$B226_DIR/svc.out" 2>"$B226_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$B226_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 226 service exited early" >&2
    cat "$B226_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$B226_SOCK" ] || {
  echo "test: 226 context socket did not appear" >&2
  cat "$B226_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$B226_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1
key C-x
key b
buffers status
text b.t
buffers status
key Backspace
buffers status
key Escape
buffers status
command run search buffers
text BUF226QUERYSECRET_71c9
key Enter
search wait 1000
search status
buffers open
buffers filter Search
buffers status
buffers activate
search status
key Enter
search status
buffers open
buffers filter Search
buffers status
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$B226_SOCK" --token-file "$B226_TOKEN" --role edit \
  --exit-after-ready --script "$B226_DIR/script.txt" \
  --ppm-step-dir "$B226_STEPS" --ppm "$B226_DIR/run.ppm" \
  --width 800 --height 400 --no-syntax \
  >"$B226_DIR/out" 2>"$B226_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 226 host exited $rc" >&2
  cat "$B226_DIR/out" "$B226_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$B226_DIR/err" || {
  echo "test: 226 host missing ready stage" >&2
  cat "$B226_DIR/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$B226_DIR/out"; then
  echo "test: 226 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$B226_DIR/out" >&2 || true
  cat "$B226_DIR/out" >&2 || true
  exit 1
fi
if grep -E '^info (search_|host_prompt|host_status|host_ui_text|script_step|window_request)' \
    "$B226_DIR/out" | grep -Fq "$B226_QUERY"; then
  echo "test: 226 search query leaked into search/prompt logs" >&2
  exit 1
fi
if grep -Fq "$B226_QUERY" "$B226_DIR/err"; then
  echo "test: 226 search query leaked into stderr" >&2
  exit 1
fi
B226_TOKEN_VALUE=$(cat "$B226_TOKEN")
if grep -Fq "$B226_TOKEN_VALUE" "$B226_DIR/out" "$B226_DIR/err" \
    "$B226_DIR/run.ppm"; then
  echo "test: 226 capability token leaked" >&2
  exit 1
fi
node - "$B226_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = {
  buffersOpen: [], buffersStatus: [], buffersFilter: [], buffersItems: [],
  buffersActivate: [], searchStatus: [], searchView: [], reqs: [], ui: [], misc: []
}
for (const line of lines) {
  if (line.startsWith('info buffers_open ')) pending.buffersOpen.push(line)
  else if (line.startsWith('info buffers_status ')) pending.buffersStatus.push(line)
  else if (line.startsWith('info buffers_filter ')) pending.buffersFilter.push(line)
  else if (line.startsWith('info buffers_item ')) pending.buffersItems.push(line)
  else if (line.startsWith('info buffers_activate ')) pending.buffersActivate.push(line)
  else if (line.startsWith('info search_status ')) pending.searchStatus.push(line)
  else if (line.startsWith('info search_view ')) pending.searchView.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_ui_text ')) pending.ui.push(line)
  else if (line.startsWith('info host_status ')) pending.misc.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = {
        buffersOpen: [], buffersStatus: [], buffersFilter: [], buffersItems: [],
        buffersActivate: [], searchStatus: [], searchView: [], reqs: [], ui: [], misc: []
      }
    }
  }
}
function fail(msg) { console.error('test: 226 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
// Step 2: open files; b.txt active before switch prompt.
if (!/active_kind=editable active_title=".*b\.txt"/.test(step(2).line))
  fail('b.txt active before switch prompt missing: ' + step(2).line)
// Steps 3-5: C-x b opens Switch to Buffer with in-pane input row; status logs
// remain redacted and the rendered prompt row is the pane buffer, not echo.
if (!/active_kind=builtin active_title="Buffers"/.test(step(4).line))
  fail('C-x b did not show Buffers builtin buffer: ' + step(4).line)
one(step(4).buffersOpen, /^info buffers_open ok=1 active=1 pane=pane-\d+ .* prompt_mode=1 .*source=key$/, 'C-x b builtin open')
one(step(4).buffersFilter, /^info buffers_filter event=prompt active=1 /, 'C-x b prompt event')
one(step(4).ui, /^info host_ui_text kind=buffers-prompt text="Switch to Buffer" source=render$/, 'in-pane Switch to Buffer prompt row')
one(step(4).misc, /^info host_status text="Switch to Buffer:?"/, 'log-safe switch status redacted')
one(step(5).buffersStatus, /^info buffers_status active=1 .* filter_edit=1 /, 'C-x b filter_edit')
// Steps 6-7: typing filters inside the same pane buffer; Backspace edits it.
if (!/active_kind=builtin active_title="Buffers"/.test(step(7).line))
  fail('typing in switch prompt left pane buffer')
one(step(6).buffersFilter, /^info buffers_filter event=edit active=1 filter_len=3 .*count=1 /, 'typing filters in pane buffer')
one(step(7).buffersStatus, /^info buffers_status active=1 .* filter_len=3 /, 'filter text length')
// Steps 8-9: Backspace edits filter back to empty inside pane.
one(step(8).buffersFilter, /^info buffers_filter event=edit active=1 filter_len=2 .*count=1 /, 'Backspace edits in-pane filter')
one(step(9).buffersStatus, /^info buffers_status active=1 .* filter_len=2 /, 'Backspace edited filter')
// Step 10-11: Escape closes prompt and returns to b.txt.
one([step(10).line], /active_kind=editable active_title=".*b\.txt"/, 'Escape returned to b.txt')
one(step(11).buffersStatus, /^info buffers_status active=0 /, 'buffers closed after Escape')
// Steps 12-16: search buffers opens a Search builtin buffer, not overlay.
if (!/active_kind=builtin active_title="Search"/.test(step(14).line))
  fail('search submit did not show Search builtin buffer: ' + step(14).line)
one(step(14).reqs, /op=builtin .*"action":"open","surface":"search"/, 'search builtin open request')
one(step(14).searchView, /^info search_view action=open pane=pane-\d+ view="view-\d+" kind=buffers source=key$/, 'search_view builtin log')
if (!/active_kind=builtin active_title="Search"/.test(step(15).line))
  fail('search wait left Search builtin buffer')
one(step(16).searchStatus, /^info search_status active=1 kind=search-results .*have_result=1 ok=1 status=complete match_count=2 shown=2 .*source=script$/, 'search result active in buffer')
one(step(16).misc, /^info host_status text="Host prompt \[search-results\]: <redacted>  Search Buffers/, 'log-safe search buffer status')
// Steps 17-19: Buffers list lists Search as a truthful builtin buffer row.
one(step(19).buffersItems, /^info buffers_item .* kind=builtin mode=Search marker=none icon=S .*name_len=6 /, 'Search builtin row in Buffers list')
one(step(19).buffersStatus, /^info buffers_status active=1 .*selected_kind=builtin selected_mode=Search /, 'Search builtin selected in Buffers filter')
// Steps 20-21: activating the row focuses the Search buffer again.
one(step(20).buffersActivate, /^info buffers_activate ok=1 action=activate .* kind=builtin mode=Search .*response_ok=1 /, 'Buffers activate focuses Search builtin')
one(step(21).searchStatus, /^info search_status active=1 kind=search-results /, 'Search active after Buffers activate')
// Steps 22-23: Enter opens selected match and leaves Search buried in ring.
one([step(22).line], /active_kind=editable active_title=".*\.txt"/, 'Enter opened search match')
one(step(23).searchStatus, /^info search_status active=0 kind= /, 'Search inactive after opening match')
// Steps 24-26: reopened Buffers list still shows the Search builtin buffer.
one(step(26).buffersItems, /^info buffers_item .* kind=builtin mode=Search marker=none icon=S /, 'buried Search builtin remains listed')
console.log('  buffers prompt-in-pane + search builtin buffer assertions PASS')
NODE
check_ppm_ink "$B226_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$B226_STEPS/step-07.ppm" 800 400 100
check_ppm_ink "$B226_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$B226_STEPS/step-21.ppm" 800 400 100
if cmp -s "$B226_STEPS/step-05.ppm" "$B226_STEPS/step-07.ppm"; then
  echo "test: 226 switch prompt filter PPM did not change" >&2
  exit 1
fi
if cmp -s "$B226_STEPS/step-03.ppm" "$B226_STEPS/step-15.ppm"; then
  echo "test: 226 search buffer PPM did not replace pane content" >&2
  exit 1
fi
echo "test: PASS 226 buffers prompt in pane + search results as builtin buffer"
