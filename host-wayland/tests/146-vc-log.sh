#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 146. Todo 105 native VC log parity:
#   - full `vc log` on C-x v L, one-line `vc log one-line` on C-x v l,
#     search prompts `vc log search` on C-x v S / `vc log search one-line`
#     on C-x v s, command list/describe-key/A-x dispatch;
#   - all 55 commits (no implicit 20 cap) for full/one-line, bounded truncation
#     marker/footer for explicit limit, multiline body rows, -S search variants,
#     prompt history/empty/too-long rejection/no request and term redaction;
#   - highlighted full/one-line rows (hash accent/clickable, distinct field
#     colors), selection cursor, n/p/Tab/C-Tab commit navigation, Enter/e/=
#     and hash-row click opening the selected commit patch read-only, < / >
#     log-list stepping, L full conversion, g/l refresh, no key-hint footers;
#   - PPM evidence dark/light/scale, partial/full parity, read-only/no seq
#     mutation, and no subject/body/search-term/remote/token leaks in logs.

VC_DIR="$TMP/vc-log"
VC_RUNTIME="$VC_DIR/runtime"
VC_WORK="$VC_DIR/work"
VC_SOCK="$VC_RUNTIME/context.sock"
VC_TOKEN="$VC_RUNTIME/token"
VC_STEPS="$VC_DIR/steps"
VC_PAR="$VC_DIR/par-steps"
VC_SEARCH_TERM="VC_LOG_SEARCH_TERM_7c4a"
VC_SUBJECT_SECRET="VC_LOG_SUBJECT_9d2f"
VC_BODY_SECRET="VC_LOG_BODY_6e1b"
VC_REMOTE_SECRET="VC_LOG_REMOTE_5b3e"
mkdir -p "$VC_RUNTIME" "$VC_WORK" "$VC_STEPS"
chmod 700 "$VC_RUNTIME"

if ! command -v git >/dev/null 2>&1; then
  echo "test: 146 vc log requires git" >&2
  exit 1
fi
git -C "$VC_WORK" init -q -b main
git -C "$VC_WORK" config user.name "VC Log Test"
git -C "$VC_WORK" config user.email "vc-log@example.test"
printf 'line 01\n' >"$VC_WORK/a.txt"
git -C "$VC_WORK" add a.txt
git -C "$VC_WORK" commit -q -m "commit 01"
i=2
while [ "$i" -le 55 ]; do
  printf 'line %02d\n' "$i" >"$VC_WORK/a.txt"
  if [ "$i" -eq 20 ]; then
    printf '%s\n' "$VC_SEARCH_TERM" >"$VC_WORK/history.txt"
    git -C "$VC_WORK" add history.txt
  fi
  if [ "$i" -eq 30 ]; then
    git -C "$VC_WORK" commit -q -am "commit 30 $VC_SUBJECT_SECRET" \
      -m "body one $VC_BODY_SECRET" -m "body two second line"
  else
    git -C "$VC_WORK" commit -q -am "commit $i"
  fi
  i=$((i + 1))
done
git -C "$VC_WORK" remote add origin \
  "https://user:${VC_REMOTE_SECRET}@example.com/repo.git"

"$GO_WRAPPER" --service socket --runtime-dir "$VC_RUNTIME" \
  --work "$VC_WORK" --context-id ctx-host-vc-log --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$VC_DIR/svc.out" 2>"$VC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$VC_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 146 vc log service exited early" >&2
    cat "$VC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$VC_SOCK" ] || {
  echo "test: 146 vc log socket did not appear" >&2
  cat "$VC_DIR/svc.err" >&2 || true
  exit 1
}
VC_TOKEN_VALUE=$(cat "$VC_TOKEN")

run_log_host() {
  name=$1
  script=$2
  steps=$3
  shift 3
  mkdir -p "$steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$VC_SOCK" --token-file "$VC_TOKEN" --role edit \
    --work "$VC_WORK" --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$steps" --ppm "$VC_DIR/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$VC_DIR/$name.out" 2>"$VC_DIR/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 146 vc log host $name exited $rc" >&2
    cat "$VC_DIR/$name.out" "$VC_DIR/$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$VC_DIR/$name.err" || {
    echo "test: 146 vc log host $name missing ready stage" >&2
    cat "$VC_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$VC_DIR/$name.out"; then
    echo "test: 146 vc log host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$VC_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Geometry probe for clickable log hash rows (row 1 body hash at 800x400).
cat >"$VC_DIR/probe.txt" <<'SCRIPT'
open-file a.txt 1 1
command run vc log one-line
vc wait 5000
vc status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$VC_SOCK" --token-file "$VC_TOKEN" --role edit \
  --work "$VC_WORK" --no-syntax --exit-after-ready \
  --script "$VC_DIR/probe.txt" --ppm-step-dir "$VC_DIR/probe-steps" \
  --width 800 --height 400 \
  >"$VC_DIR/probe.out" 2>"$VC_DIR/probe.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 146 vc log probe host exited $rc" >&2
  cat "$VC_DIR/probe.out" "$VC_DIR/probe.err" >&2 || true
  exit 1
}
node - "$VC_DIR/probe.out" "$VC_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp)
  throw new Error('missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const statusTop = Number(vp[7])
const margin = 0 * scale
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const active = panes.filter(x => x[8] === '1')
const p = active[active.length - 1] || panes[panes.length - 1]
if (!p)
  throw new Error('missing active pane geometry')
const px = Number(p[1])
const py = Number(p[2])
const prows = Number(p[4])
const vprows = Number(p[6])
const hasTabs = prows > 1 && vprows < prows ? 1 : 0
const px0 = margin + Math.round(px * cell)
const py0 = top + py * lineH
const py1 = top + (py + prows) * lineH
const contentRows = vprows > 0 ? vprows : prows - hasTabs
const contentY0 = py0 + hasTabs * lineH
const contentBottom = Math.min(contentY0 + contentRows * lineH, Math.min(py1, statusTop))
const textX0 = px0 + 6 * scale
const f = (n) => n.toFixed(3)
const at = (x, y) => f(x) + ' ' + f(y)
const xHash = (textX0 + (2 + 0.5) * cell) / scale
const yRow1 = (contentY0 + (0 + 0.5) * lineH) / scale
const body = [
  'cursor-probe ' + at(xHash, yRow1),
  'click-at ' + at(xHash, yRow1),
  'vc wait 5000',
  'vc status',
  'key Escape',
]
fs.writeFileSync(Path.join(dir, 'pointer.txt'), body.join('\n') + '\n')
NODE

cat >"$VC_DIR/part1.txt" <<'SCRIPT'
open-file a.txt 1 1
command list
key C-x
key v
key L
vc wait 5000
vc status
key n
key p
key Tab
key C-Tab
key =
vc wait 5000
vc status
key <
vc wait 5000
vc status
key >
vc wait 5000
vc status
key >
vc status
key Escape
vc status
key C-x
key v
key L
vc wait 5000
vc status
SCRIPT
cat >"$VC_DIR/part2.txt" <<'SCRIPT'
key C-x
key v
key l
vc wait 5000
vc status
key n
key p
key Tab
key C-Tab
SCRIPT
cat >"$VC_DIR/part3.txt" <<'SCRIPT'
key C-x
key v
key l
vc wait 5000
key e
vc wait 5000
vc status
key Escape
command run vc log one-line
vc wait 5000
key =
vc wait 5000
vc status
key Escape
key C-x
key v
key l
vc wait 5000
vc status
key L
vc wait 5000
vc status
key g
vc wait 5000
key l
vc wait 5000
key Escape
vc status
key C-x
key v
key S
text VC_LOG_SEARCH_TERM_7c4a
key Enter
vc wait 5000
vc status
key Escape
key C-x
key v
key s
key Up
key Enter
vc wait 5000
vc status
key L
vc wait 5000
vc status
key Escape
key C-x
key v
key S
key Enter
key Escape
key C-x
key v
key S
text XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX
key Enter
key Escape
key C-x
key v
key S
text VC_NO_SUCH_TERM_8a1f
key Enter
vc wait 5000
vc status
key Escape
vc status
key A-x
text vc log one-line
key Enter
vc wait 5000
vc status
key Escape
vc open log 7
vc wait 5000
vc status
key Page_Down
vc status
key n
key p
key Page_Up
vc status
key n
key p
vc scroll bottom
key Page_Up
vc status
key n
key p
command run vc log one-line
vc wait 5000
vc status
key Page_Down
vc status
key n
key p
key Page_Up
vc status
key Escape
vc status
describe-key open
describe-key key C-x v L
describe-key open
describe-key key C-x v l
describe-key open
describe-key key C-x v S
describe-key open
describe-key key C-x v s
describe-key close
command run vc log
vc wait 5000
vc status
key Home
key C-n
key C-p
key Down
key Up
key j
key k
key Home
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key A-,
key A-.
command run top of pane
command run bottom of pane
key End
key A-<
key A->
command run buffer start
command run buffer end
key Escape
command run vc log one-line
vc wait 5000
vc status
key Home
key C-n
key C-p
key Down
key Up
key j
key k
key Home
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key C-n
key A-,
key A-.
command run top of pane
command run bottom of pane
key End
key A-<
key A->
command run buffer start
command run buffer end
describe-key open
describe-key key Home
describe-key open
describe-key key End
describe-key close
describe-bindings open
describe-bindings status
key q
key Escape
SCRIPT
cat "$VC_DIR/part1.txt" "$VC_DIR/pointer.txt" "$VC_DIR/part2.txt" \
  "$VC_DIR/pointer.txt" "$VC_DIR/part3.txt" >"$VC_DIR/main.txt"

run_log_host main "$VC_DIR/main.txt" "$VC_STEPS"

VC_DIR="$VC_DIR" VC_WORK="$VC_WORK" VC_TOKEN_VALUE="$VC_TOKEN_VALUE" \
VC_SEARCH_TERM="$VC_SEARCH_TERM" VC_SUBJECT_SECRET="$VC_SUBJECT_SECRET" \
VC_BODY_SECRET="$VC_BODY_SECRET" VC_REMOTE_SECRET="$VC_REMOTE_SECRET" \
node - "$VC_DIR/main.out" <<'NODE'
const fs = require('fs')
const outFile = process.argv[2]
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(msg) { console.error('test: 146 vc log ' + msg); process.exit(1) }
function has(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
function hasAll(re, desc) {
  const found = lines.filter(l => re.test(l))
  if (!found.length) fail(desc + ' missing ' + re)
  return found
}
function none(re, desc) {
  if (lines.some(l => re.test(l))) fail(desc + ' unexpected ' + re)
}
const commands = lines.filter(l => l.startsWith('info host_command_list ')).map(l => {
  const m = l.match(/name="([^"]*)" key="([^"]*)" contexts=service description="([^"]*)" modes=global$/)
  return m ? { name: m[1], key: m[2], desc: m[3] } : null
}).filter(Boolean)
for (const [ name, key, desc ] of [
  [ 'vc log', 'C-x v L', 'Show full Git commit log' ],
  [ 'vc log one-line', 'C-x v l', 'Show one-line Git commit log' ],
  [ 'vc log search', 'C-x v S', 'Search full Git commit log' ],
  [ 'vc log search one-line', 'C-x v s', 'Search one-line Git commit log' ],
]) {
  const c = commands.find(x => x.name === name)
  if (!c || c.key !== key || c.desc !== desc)
    fail('command list ' + name + ' mismatch: ' + JSON.stringify(c))
}
for (const [ key, cmd ] of [
  [ 'C-x v L', 'vc log' ], [ 'C-x v l', 'vc log one-line' ],
  [ 'C-x v S', 'vc log search' ], [ 'C-x v s', 'vc log search one-line' ],
]) {
  const esc = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(new RegExp('^info describe_key key="' + esc + '" command="' + cmd + '" .*found=1$'), 'describe-key ' + key)
  has(new RegExp('^info host_command kind=execute command="' + cmd + '" source=key .* ok=1 '), 'key command ' + cmd)
}
has(/^info execute_overlay active=1 .*needle="vc log one-line".*command="vc log one-line"/, 'A-x vc log one-line overlay')
has(/^info host_command kind=execute command="vc log one-line" source=prompt .* ok=1 /, 'A-x execute vc log one-line')
has(/^info vc_request id=v\d+ op=vc ok=1 action=log has_path=1 mode= scope= has_commit=0 untracked=-1 limit=0 format=one-line has_search=0 has_range=0 timeout_ms=5000 source=prompt$/, 'A-x one-line log request')
// 55 commits all returned for full and one-line (no implicit 20 cap).
const logRequests = lines.filter(l => /^info vc_request id=v\d+ op=vc ok=1 action=log /.test(l))
const fullResults = lines.filter(l => /^info vc_result id=v\d+ ok=1 action=log .* format=full /.test(l))
const oneResults = lines.filter(l => /^info vc_result id=v\d+ ok=1 action=log .* format=one-line /.test(l))
if (!fullResults.some(l => /commits=55 commit_count=55 /.test(l) && /search=0 log_lines=(3[0-9][0-9]|[4-9][0-9][0-9])/.test(l)))
  fail('full 55-commit log result missing')
if (!oneResults.some(l => /commits=55 commit_count=55 lines=55 line_count=55 /.test(l) && /search=0 log_lines=55 limit=0 /.test(l)))
  fail('one-line 55-commit log result missing')
if (!logRequests.some(l => /format=full has_search=0 has_range=0 timeout_ms=5000 source=key$/.test(l)))
  fail('full C-x v L request missing')
if (!logRequests.some(l => /format=one-line has_search=0 has_range=0 timeout_ms=5000 source=key$/.test(l)))
  fail('one-line C-x v l request missing')
if (!logRequests.some(l => /has_search=1 has_range=0 .*source=key$/.test(l) && /format=full /.test(l)))
  fail('search preserved full log request missing')
const searchReq = logRequests.filter(l => /has_search=1 /.test(l))
if (searchReq.length !== 4) fail('unexpected search request count: ' + searchReq.length)
has(/^info vc_result id=v\d+ ok=1 action=log .* format=full search=1 log_lines=\d+ limit=0 /, 'full search result')
has(/^info vc_result id=v\d+ ok=1 action=log .* format=full search=1 log_lines=\d+ limit=0 .*source=poll$/, 'full search result poll')
has(/^info vc_result id=v\d+ ok=1 action=log .* format=one-line search=1 log_lines=1 limit=0 /, 'one-line search result')
has(/^info vc_result id=v\d+ ok=1 action=log .* commits=7 commit_count=7 .* truncated=1 .* format=full search=0 log_lines=44 limit=7 .*source=poll$/, 'limited truncated full log result')
has(/^info vc_result id=v\d+ ok=1 action=log .* commits=0 commit_count=0 .* search=1 log_lines=0 limit=0 /, 'no-hit search result')
// Visible mode/title, count and footer summaries (no key-hint footers).
has(/^info host_status text="VC: log  55 commits" theme=/, 'full log title/count')
has(/^info host_modeline surface=vc .* label="VC: log\s+.*55 commits"/, 'full log modeline label')
has(/^info host_modeline surface=vc .* label="VC: log one-line\s+.*55 commits"/, 'one-line log modeline label')
has(/^info host_status text="VC: log one-line  55 commits" theme=/, 'one-line log title/count')
has(/^info host_status text="VC: log  \(search\)  1 commits" theme=/, 'full search title/count')
has(/^info host_status text="VC: log one-line  \(search\)  1 commits" theme=/, 'one-line search title/count')
has(/^info host_status text="VC: log  \(search\)  0 commits" theme=/, 'no-hit search title/count')
has(/^info host_status text="VC: log  7 commits  \(truncated\)" theme=/, 'limited truncated title')
has(/^info host_ui_text kind=vc-footer text="Commits 55 \(all\)"/, 'all-commits footer')
has(/^info host_ui_text kind=vc-footer text="Commits 7 \(limit 7\)  \(truncated\)"/, 'limited truncated footer')
has(/^info host_ui_text kind=vc-footer text="Commits 0 \(all\)"/, 'empty search footer')
has(/^info host_ui_text kind=vc-footer text="Commits 1 \(all\)"/, 'single result footer')
// Log commit navigation keys (n/p/Tab/C-Tab) and scroll selection.
hasAll(/^info vc_hunk action=next index=1 count=55 /, 'log next commit')
hasAll(/^info vc_hunk action=prev index=0 count=55 /, 'log prev commit')
has(/^info vc_hunk action=next index=1 count=55 .* log_index=1 .*source=key$/, 'n/Tab next log commit')
has(/^info vc_hunk action=prev index=0 count=55 .* log_index=0 .*source=key$/, 'p/C-Tab prev log commit')
// Scrolling moves the selected commit into the new viewport so the next
// n/p continues from the visible selection instead of jumping back.
has(/^info vc_scroll action=page-down delta=18 line_index=18 max_line=26 line_count=44 rows=18 log_index=3 /, 'full log Page_Down moves selection')
has(/^info vc_hunk action=next index=4 count=7 line=18 open_line=0 log_index=4 row=25 source=key$/, 'full log Page_Down then n next commit')
has(/^info vc_hunk action=prev index=3 count=7 line=18 open_line=0 log_index=3 row=19 source=key$/, 'full log Page_Down then p prev commit')
has(/^info vc_scroll action=page-up delta=-18 line_index=0 max_line=26 line_count=44 rows=18 log_index=2 /, 'full log Page_Up moves selection')
has(/^info vc_scroll action=page-up delta=-18 line_index=8 max_line=26 line_count=44 rows=18 log_index=4 /, 'full log bottom then Page_Up moves selection')
has(/^info vc_scroll action=page-down delta=18 line_index=18 max_line=37 line_count=55 rows=18 log_index=18 /, 'one-line log Page_Down moves selection')
has(/^info vc_hunk action=next index=19 count=55 line=18 open_line=0 log_index=19 row=19 source=key$/, 'one-line Page_Down then n next commit')
has(/^info vc_hunk action=prev index=18 count=55 line=18 open_line=0 log_index=18 row=18 source=key$/, 'one-line Page_Down then p prev commit')
has(/^info vc_scroll action=page-up delta=-18 line_index=0 max_line=37 line_count=55 rows=18 log_index=17 /, 'one-line log Page_Up moves selection')
// Buffer start/end bindings: Home/A-< select the first commit, End/A->
// select the last commit, scroll to the buffer edge, and the commands work
// from command run and describe-key on the VC log surface.
has(/^info vc_hunk action=select index=0 count=55 .* log_index=0 row=\d+ source=key$/, 'Home/A-< selects first log commit')
has(/^info vc_hunk action=select index=54 count=55 .* log_index=54 row=\d+ source=key$/, 'End/A-> selects last log commit')
has(/^info vc_scroll action=top delta=0 line_index=0 max_line=\d+ line_count=\d+ rows=18 log_index=0 /, 'Home/A-< scrolls full log to start')
has(/^info vc_scroll action=bottom delta=0 line_index=\d+ max_line=\d+ line_count=\d+ rows=18 log_index=54 .*source=key$/, 'End/A-> scrolls to log bottom')
has(/^info vc_scroll action=top delta=0 line_index=0 max_line=37 line_count=55 rows=18 log_index=0 /, 'one-line Home/A-< top')
has(/^info vc_scroll action=bottom delta=0 line_index=37 max_line=37 line_count=55 rows=18 log_index=54 /, 'one-line End/A-> bottom')
has(/^info vc_hunk action=select index=0 count=55 .* log_index=0 row=\d+ source=direct$/, 'command buffer start selects first commit')
has(/^info vc_hunk action=select index=54 count=55 .* log_index=54 row=\d+ source=direct$/, 'command buffer end selects last commit')
// C-n/C-p/Down/Up/j/k move the selected commit first (same as n/p) and
// scroll only when the selected row leaves the visible viewport.
has(/^info vc_hunk action=next index=1 count=55 line=0 open_line=0 log_index=1 row=\d+ source=key$/, 'C-n/Down moves next commit without scrolling')
has(/^info vc_hunk action=prev index=0 count=55 line=0 open_line=0 log_index=0 row=0 source=key$/, 'C-p/Up moves previous commit without scrolling')
has(/^info vc_hunk action=next index=20 count=55 line=[1-9]\d* open_line=0 log_index=20 row=\d+ source=key$/, 'C-n scrolls when selected commit leaves viewport')
has(/^info vc_hunk action=next index=20 count=55 line=3 open_line=0 log_index=20 row=20 source=key$/, 'one-line C-n scrolls to selected commit')
none(/^info vc_scroll action=line-(down|up) .*seq=(C-n|C-p|Down|Up|j|k) /, 'log C-n/C-p must not viewport-scroll only')
// top/bottom of pane (A-, / A-.) select the first/last VISIBLE commit
// without changing the scroll position, and work as commands too.
has(/^info host_pane_edge action=top key=A-, source=key context=service mode=vc display=1 result=ok no_mutation=1$/, 'VC log top of pane key')
has(/^info host_pane_edge action=bottom key=A-\. source=key context=service mode=vc display=1 result=ok no_mutation=1$/, 'VC log bottom of pane key')
has(/^info host_pane_edge action=top key=A-, source=direct context=service mode=vc display=1 result=ok no_mutation=1$/, 'VC log top of pane command')
has(/^info host_pane_edge action=bottom key=A-\. source=direct context=service mode=vc display=1 result=ok no_mutation=1$/, 'VC log bottom of pane command')
has(/^info vc_hunk action=select index=3 count=55 line=3 open_line=0 log_index=3 row=3 source=key$/, 'VC log top of pane selects first visible commit')
has(/^info vc_hunk action=select index=20 count=55 line=3 open_line=0 log_index=20 row=20 source=key$/, 'VC log bottom of pane selects last visible commit')
has(/^info vc_hunk action=select index=3 count=55 .*source=direct$/, 'VC log top of pane command selects first visible commit')
has(/^info vc_hunk action=select index=20 count=55 .*source=direct$/, 'VC log bottom of pane command selects last visible commit')
has(/^info host_command kind=execute command="buffer start" source=direct .* ok=1 /, 'command run buffer start accepted on VC log')
has(/^info host_command kind=execute command="buffer end" source=direct .* ok=1 /, 'command run buffer end accepted on VC log')
has(/^info describe_key key="Home" command="buffer start" .*found=1$/, 'describe-key Home -> buffer start on VC log')
has(/^info describe_key key="End" command="buffer end" .*found=1$/, 'describe-key End -> buffer end on VC log')
has(/^info describe_bindings_open ok=1 active=1 .* surface=vc /, 'VC log describe-bindings surface=vc')
has(/^info describe_bindings_status active=1 .* surface=vc .*bindings=[1-9]\d* /, 'VC log describe-bindings status')
for (const key of ['Home', 'A-<'])
  has(new RegExp('^info describe_bindings_line .* text="' + key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + ' +buffer start '), 'VC log bindings Home/A-< -> buffer start')
for (const key of ['End', 'A->']) {
  const esc = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(new RegExp('^info describe_bindings_line .* text="' + esc + ' +buffer end '), 'VC log bindings End/A-> -> buffer end')
}
has(/^info describe_bindings_line .* text="A-, +top of pane /, 'VC log bindings A-, -> top of pane')
has(/^info describe_bindings_line .* text="A-\. +bottom of pane /, 'VC log bindings A-. -> bottom of pane')
none(/^info describe_bindings_line .* text="(Home|A-<|End|A->) +(top of pane|bottom of pane) /, 'VC log bindings no top/bottom of pane labels')
// Open commit patch read-only via =/e/Enter/click and < / > log stepping.
has(/^info vc_commit action=open ok=1 index=0 count=55 source=key$/, '= open selected commit')
has(/^info vc_commit action=open ok=1 index=0 count=55 source=pointer$/, 'hash click open selected commit')
has(/^info vc_pointer action=select source=pointer region=body log_index=0 commit_count=55 line=0$/, 'hash click select row')
has(/^info host_cursor kind=pointer .*source=probe/, 'pointer cursor over clickable log row')
has(/^info vc_request id=v\d+ op=vc ok=1 action=show has_path=1 mode= scope=commit has_commit=1 .*source=key$/, 'commit show read-only request')
has(/^info vc_commit action=previous ok=1 target=log index=1 count=55 source=key$/, 'log < older commit')
has(/^info vc_commit action=next ok=1 target=log index=0 count=55 source=key$/, 'log > newer commit')
has(/^info vc_commit action=next ok=0 result=start_of_log index=0 count=55 source=key$/, 'log > boundary')
has(/^info host_yell source=key .* text="Start of log"/, 'Start of log yell')
has(/^info vc_result id=v\d+ ok=1 action=show status=ok .* source=poll$/, 'show patch result')
// Refresh and L format conversion log lines.
has(/^info vc_refresh action=log has_path=1 mode= limit=0 format=full has_search=0 has_range=0 .*source=key$/, 'refresh full log')
has(/^info host_command kind=execute command="vc log one-line" source=key .* ok=1 /, 'key one-line command')
has(/^info vc_result id=v\d+ ok=1 action=log .*format=full search=1 /, 'L converted search log to full')
// Search prompt open/edit/history/reject/submit (term redacted in logs).
has(/^info host_prompt active=1 kind=vc-log-search target=full .*text="" event=open$/, 'full search prompt open')
has(/^info host_prompt active=1 kind=vc-log-search target=one-line .*event=open$/, 'one-line search prompt open')
has(/^info host_prompt active=1 kind=vc-log-search .*text="<redacted>" event=edit$/, 'search prompt text redacted')
has(/^info host_prompt active=1 kind=vc-log-search .*text="<redacted>" event=history$/, 'search prompt history recall redacted')
has(/^info vc_search action=submit ok=1 format=full has_term=1 source=prompt$/, 'full search submit')
has(/^info vc_search action=submit ok=1 format=one-line has_term=1 source=prompt$/, 'one-line search submit')
has(/^info host_prompt_error kind=vc-log-search target=full reason=empty_search$/, 'empty search prompt error')
has(/^info vc_search action=submit ok=0 format=full reason=empty_search source=prompt$/, 'empty search rejected')
has(/^info host_prompt_error kind=vc-log-search target=full reason=search_too_long$/, 'too-long search prompt error')
has(/^info vc_search action=submit ok=0 format=full reason=search_too_long source=prompt$/, 'too-long search rejected')
// No key-hint/legend footer text in any log.
none(/footer_keys/, 'removed footer_keys hit/log region')
for (const l of lines) {
  if (/n\/p hunk|Enter open|g refresh|q bury|Esc close|Esc\/C-g cancel/.test(l))
    fail('removed key hint/legend leaked in log: ' + l)
}
// Read-only VC log service requests never mutate seq; persistent builtin
// open/close lifecycle may bump seq outside the vc request itself.
{
  let lastSeq = -1
  const pending = new Map()
  const lifecycle = new Set()
  let vcCount = 0
  for (const l of lines) {
    const wr = l.match(/^info window_request id=([^ ]+) op=builtin /)
    if (wr) {
      lifecycle.add(wr[1])
      continue
    }
    const sr = l.match(/^info service_response id=([^ ]+) ok=\d+ seq=(\d+)/)
    if (sr) {
      if (pending.has(sr[1])) {
        const want = pending.get(sr[1])
        pending.delete(sr[1])
        if (Number(sr[2]) !== want)
          fail('vc log read-only request mutated seq: ' + sr[1] + ' ' + want + ' -> ' + sr[2])
      }
      else if (lifecycle.has(sr[1])) {
        // The VC builtin open/focus lifecycle legitimately bumps seq while a
        // read-only vc request is in flight (immediate patch buffer open).
        const bump = Number(sr[2]) - lastSeq
        if (bump !== 0)
          for (const [k, v] of pending) pending.set(k, v + bump)
      }
      lastSeq = Number(sr[2])
      continue
    }
    const vcReq = l.match(/^info vc_request id=(v\d+) /)
    if (vcReq) {
      if (lastSeq < 0) fail('missing prior service seq before vc request')
      pending.set(vcReq[1], lastSeq)
      vcCount++
    }
  }
  if (pending.size > 0) fail('unmatched vc request response')
  if (vcCount === 0) fail('missing vc requests in main run')
}
// No commit subject/body/search term/remote/token in logs.
for (const line of lines) {
  if (line.includes(process.env.VC_SEARCH_TERM)) fail('search term leaked in log: ' + line)
  if (line.includes(process.env.VC_SUBJECT_SECRET)) fail('commit subject leaked in log: ' + line)
  if (line.includes(process.env.VC_BODY_SECRET)) fail('commit body leaked in log: ' + line)
  if (line.includes(process.env.VC_REMOTE_SECRET) || line.includes('https://user:'))
    fail('remote URL/credential leaked in log: ' + line)
  if (line.includes(process.env.VC_TOKEN_VALUE)) fail('token leaked in log: ' + line)
}
console.log('  vc log main assertions PASS')
NODE

# ---- dark/light/scale + partial-vs-full redraw parity ---------------------
cat >"$VC_DIR/parity.txt" <<'SCRIPT'
open-file a.txt 1 1
command run vc log one-line
vc wait 5000
key n
key p
command run vc log
vc wait 5000
key n
key p
theme light
theme dark
key C-=
key C--
command run vc log search
text VC_LOG_SEARCH_TERM_7c4a
key Enter
vc wait 5000
command run vc log search one-line
text VC_LOG_SEARCH_TERM_7c4a
key Enter
vc wait 5000
key Escape
key C-x
key v
key l
vc wait 5000
key Enter
vc wait 5000
key <
vc wait 5000
key Escape
SCRIPT
run_parity_log() {
  name=$1
  shift
  steps="$VC_DIR/steps-$name"
  mkdir -p "$steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$VC_SOCK" --token-file "$VC_TOKEN" --role edit \
    --work "$VC_WORK" --no-syntax --exit-after-ready \
    --script "$VC_DIR/parity.txt" --ppm-step-dir "$steps" \
    --ppm "$VC_DIR/par-$name.ppm" --width 800 --height 240 "$@" \
    >"$VC_DIR/par-$name.out" 2>"$VC_DIR/par-$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 146 vc log parity host $name exited $rc" >&2
    cat "$VC_DIR/par-$name.out" "$VC_DIR/par-$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$VC_DIR/par-$name.err" || {
    echo "test: 146 vc log parity host $name missing ready stage" >&2
    exit 1
  }
}
run_parity_log partial
run_parity_log full --full-redraw
if ! grep -q '^info redraw .*full=0 ' "$VC_DIR/par-partial.out"; then
  echo "test: 146 vc log partial redraw never used" >&2
  grep 'info redraw' "$VC_DIR/par-partial.out" >&2 || true
  exit 1
fi
if grep -q '^info redraw .*full=0 ' "$VC_DIR/par-full.out"; then
  echo "test: 146 vc log --full-redraw emitted partial redraw" >&2
  exit 1
fi
for ppm in "$VC_DIR"/steps-partial/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$VC_DIR/steps-full/$base"; then
    echo "test: 146 vc log partial/full PPM differs: $base" >&2
    exit 1
  fi
done
ppm_at() {
  printf '%s/steps-partial/step-%s.ppm' "$VC_DIR" "$1"
}
for st in 03 04 07 08 10 12 14 15 17 21 26 28 30; do
  check_ppm_ink "$(ppm_at "$st")" 800 240 50
done
cmp_diff() {
  if cmp -s "$(ppm_at "$1")" "$(ppm_at "$2")"; then
    echo "test: 146 vc log PPM unchanged steps $1/$2" >&2
    exit 1
  fi
}
cmp_diff 03 04   # one-line commit selection/navigation (n)
cmp_diff 04 05   # one-line commit selection returns (p)
cmp_diff 03 07   # one-line vs full highlighted log
cmp_diff 07 08   # full log commit selection/navigation (n)
cmp_diff 08 09   # full log selection cursor returns (p)
cmp_diff 10 11   # light vs dark theme
cmp_diff 11 12   # zoom scale in
cmp_diff 07 17   # full vs full search log
cmp_diff 17 21   # full search vs one-line search log
cmp_diff 26 28   # one-line log vs opened commit patch (Enter)
cmp_diff 28 30   # commit patch vs older commit patch (<)
echo "test: PASS vc log full/one-line highlighting, search, navigation, PPM parity"

# ---- safe logs / no secret or token or subject/body leaks -----------------
for f in "$VC_DIR"/*.out "$VC_DIR"/*.err "$VC_DIR"/svc.* "$VC_DIR"/probe.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$VC_TOKEN_VALUE" "$f"; then
    echo "test: 146 vc log capability token leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_SEARCH_TERM" "$f"; then
    echo "test: 146 vc log search term leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_SUBJECT_SECRET" "$f"; then
    echo "test: 146 vc log commit subject leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_BODY_SECRET" "$f"; then
    echo "test: 146 vc log commit body leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_REMOTE_SECRET" "$f" || grep -Fq "https://user:" "$f"; then
    echo "test: 146 vc log remote URL/credential leaked into $f" >&2
    exit 1
  fi
done
if grep -Fq "$VC_TOKEN_VALUE" "$VC_DIR"/*.ppm "$VC_DIR"/*/step-*.ppm 2>/dev/null; then
  echo "test: 146 vc log token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS vc log host highlighting/search/navigation/read-only (todo 105)"
