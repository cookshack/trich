#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 138. Todo 039 native VC/Git integration:
#   C-x v prefix commands (equal/diff/status/log/refresh/hunks/close and Bred parity keys),
#   command registry / A-x / describe-key / profile binding / script hooks,
#   bounded read-only Go service vc diff/status/log/info with branch/HEAD/
#   upstream/remote-without-URL summary, hunk navigation, source open via
#   open-file, scroll/click hit-testing/pointer cursor, refresh/close/cancel,
#   non-git error UX, theme/scale/partial-vs-full PPM parity, timeout/cancel
#   async stale isolation, safe logs and no secret/remote-URL/token/line leak.

VC_DIR="$TMP/vc"
VC_RUNTIME="$VC_DIR/runtime"
VC_WORK="$VC_DIR/work"
VC_SOCK="$VC_RUNTIME/context.sock"
VC_TOKEN="$VC_RUNTIME/token"
VC_STEPS="$VC_DIR/steps"
VC_CFG="$VC_DIR/profile.json"
VC_NOGIT="$VC_DIR/nogit"
VC_NOGIT_FILE="$VC_NOGIT/x.txt"
VC_SECRET="VC_SECRET_LINE_CONTENT_9c4d2e"
VC_REMOTE_SECRET="VC_REMOTE_TOKEN_7b1f"
mkdir -p "$VC_RUNTIME" "$VC_WORK" "$VC_STEPS" "$VC_NOGIT"
chmod 700 "$VC_RUNTIME"

if ! command -v git >/dev/null 2>&1; then
  echo "test: 138 vc requires git" >&2
  exit 1
fi
git -C "$VC_WORK" init -q -b main
git -C "$VC_WORK" config user.name "VC Host Test"
git -C "$VC_WORK" config user.email "vc-host@example.test"
i=1
: >"$VC_WORK/a.txt"
while [ "$i" -le 60 ]; do
  printf 'original line %02d\n' "$i" >>"$VC_WORK/a.txt"
  i=$((i + 1))
done
printf 'alpha\nbeta\n' >"$VC_WORK/b.txt"
mkdir -p "$VC_WORK/sub"
printf 'nested one\nnested two\n' >"$VC_WORK/sub/c.txt"
python3 - "$VC_WORK/a.txt" "$VC_SECRET" <<'PY'
import sys
path, secret = sys.argv[1], sys.argv[2]
lines = open(path).read().splitlines()
lines[4] = 'original line 05 ' + secret
open(path, 'w').write('\n'.join(lines) + '\n')
PY
git -C "$VC_WORK" add a.txt b.txt sub/c.txt
git -C "$VC_WORK" commit -q -m "initial commit"
python3 - "$VC_WORK/a.txt" <<'PY2'
import sys
path = sys.argv[1]
lines = open(path).read().splitlines()
lines[4] = 'changed line 05 removed original marker'
lines[29] = 'changed line 30 marker'
lines[54] = 'changed line 55 marker'
open(path, 'w').write('\n'.join(lines) + '\n')
PY2
printf 'alpha\nbeta changed staged\n' >"$VC_WORK/b.txt"
git -C "$VC_WORK" add b.txt
printf 'new file line one\nnew file line two\n' >"$VC_WORK/new.txt"
git -C "$VC_WORK" remote add origin "https://user:${VC_REMOTE_SECRET}@example.com/repo.git"
printf 'not git content\n' >"$VC_NOGIT_FILE"

cat >"$VC_CFG" <<JSON
{"schema":"trich-init/v1","profile":"VC","options":{},"commands":[],"bindings":[{"key":"C-c d","command":"vc diff"},{"key":"C-c s","command":"vc status"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$VC_CFG"

"$GO_WRAPPER" --service socket --runtime-dir "$VC_RUNTIME" \
  --work "$VC_WORK" --context-id ctx-host-vc --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$VC_DIR/svc.out" 2>"$VC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$VC_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 138 vc service exited early" >&2
    cat "$VC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$VC_SOCK" ] || {
  echo "test: 138 vc socket did not appear" >&2
  cat "$VC_DIR/svc.err" >&2 || true
  exit 1
}
VC_TOKEN_VALUE=$(cat "$VC_TOKEN")

printf 'open-file a.txt 1 1\nvc open diff\nvc wait 5000\nvc status\n' \
  >"$VC_DIR/probe.txt"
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
  echo "test: 138 vc probe host exited $rc" >&2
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
const activePanes = panes.filter(x => x[8] === '1')
const p = activePanes[activePanes.length - 1] || panes[panes.length - 1]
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
const xText = (c) => (textX0 + (c + 0.5) * cell) / scale
const yRow = (r) => (contentY0 + (r + 0.5) * lineH) / scale
const xHeader = xText(3)
const yHeader = yRow(0)
const xHunk = xText(18)
const yHunk = yRow(10)
const xOutside = 2
const yOutside = (top + 8 * lineH) / scale
const body = [
  'cursor-probe ' + at(xHunk, yHunk),
  'click-at ' + at(xHunk, yHunk),
  'cursor-probe ' + at(xHeader, yHeader),
  'click-at ' + at(xHeader, yHeader),
  'click-at ' + at(xHeader, yRow(contentRows - 1)),
]
fs.writeFileSync(Path.join(dir, 'pointer.txt'), body.join('\n') + '\n')
NODE

run_vc_host() {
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
    echo "test: 138 vc host $name exited $rc" >&2
    cat "$VC_DIR/$name.out" "$VC_DIR/$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$VC_DIR/$name.err" || {
    echo "test: 138 vc host $name missing ready stage" >&2
    cat "$VC_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$VC_DIR/$name.out"; then
    echo "test: 138 vc host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$VC_DIR/$name.out" >&2 || true
    exit 1
  fi
}

cat >"$VC_DIR/main.txt" <<SCRIPT
open-file a.txt 1 1
command list
key A-x
text vc diff
key Enter
vc wait 5000
vc status
key C-x
key v
key =
vc wait 5000
vc status
key C-x
key v
key v
shell-wait 5000
vc status
key C-x
key v
key l
vc wait 5000
vc status
key g
vc wait 5000
vc status
key C-x
key v
key =
vc wait 5000
vc status
key C-x
key v
key n
key p
vc next
vc prev
vc hunk 2
vc hunk 0
key Page_Down
key Page_Up
key Space
key Backspace
key Down
key Up
key j
key k
key Home
key End
key C-x
key v
key =
vc wait 5000
vc status
SCRIPT
cat "$VC_DIR/pointer.txt" >>"$VC_DIR/main.txt"
cat >>"$VC_DIR/main.txt" <<SCRIPT
vc refresh
vc wait 5000
vc status
key e
vc wait 5000
vc status
open-file b.txt 1 1
key C-x
key v
key =
vc wait 5000
vc status
vc open status
vc wait 5000
vc status
vc open log
vc wait 5000
vc status
vc open info
vc wait 5000
vc status
key C-x
key v
key q
vc status
key C-x
key v
key =
vc wait 5000
vc status
key Escape
vc status
key C-c d
vc wait 5000
vc status
key C-c s
vc wait 5000
vc status
describe-key open
describe-key key C-x v =
describe-key open
describe-key key C-x v v
describe-key open
describe-key key C-x v l
describe-key open
describe-key key C-x v r
describe-key open
describe-key key C-x v o
describe-key open
describe-key key C-x v n
describe-key open
describe-key key C-x v p
describe-key open
describe-key key C-x v o
describe-key open
describe-key key C-x v q
describe-key open
describe-key key C-x v g
describe-key open
describe-key key C-x v b
describe-key open
describe-key key C-x v c
describe-key open
describe-key key C-x v w
describe-key open
describe-key key C-x v i
describe-key open
describe-key key C-x v m
describe-key open
describe-key key C-x v u
describe-key open
describe-key key C-x v h
describe-key open
describe-key key C-x v H
describe-key open
describe-key key C-x v R
describe-key open
key Escape
open-file a.txt 1 1
vc open diff $VC_NOGIT_FILE
vc wait 5000
vc status
key Escape
describe-key open
describe-key key C-x v L
describe-key open
describe-key key C-x v S
describe-key open
describe-key key C-x v s
key C-x
key v
key L
vc wait 5000
vc status
SCRIPT

run_vc_host main "$VC_DIR/main.txt" "$VC_STEPS" --profile-config "$VC_CFG"

VC_DIR="$VC_DIR" VC_WORK="$VC_WORK" VC_TOKEN_VALUE="$VC_TOKEN_VALUE" \
VC_SECRET="$VC_SECRET" VC_REMOTE_SECRET="$VC_REMOTE_SECRET" \
VC_NOGIT_FILE="$VC_NOGIT_FILE" node - "$VC_DIR/main.out" <<'NODE'
const fs = require('fs')
const outFile = process.argv[2]
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(msg) { console.error('test: vc ' + msg); process.exit(1) }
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
// Command registry entries.
for (const [ name, key, desc ] of [
  [ 'vc diff', '', 'Diff current file or buffer against Git' ],
  [ 'vc equal', 'C-x v =', 'Diff working tree across all changed files' ],
  [ 'vc equal branch', '', 'Diff working tree against merge base origin/main' ],
  [ 'vc status', 'C-x v v', 'Show Git working tree status' ],
  [ 'vc log', 'C-x v L', 'Show full Git commit log' ],
  [ 'vc log one-line', 'C-x v l', 'Show one-line Git commit log' ],
  [ 'vc log search', 'C-x v S', 'Search full Git commit log' ],
  [ 'vc log search one-line', 'C-x v s', 'Search one-line Git commit log' ],
  [ 'vc refresh', '', 'Refresh the current VC/Git view' ],
  [ 'vc next commit', '>', 'Show next/newer commit patch' ],
  [ 'vc next hunk', 'C-x v n', 'Jump to next diff hunk' ],
  [ 'vc prev hunk', '', 'Jump to previous diff hunk' ],
  [ 'vc previous commit', '<', 'Show previous/older commit patch' ],
  [ 'vc open', '', 'Open source file at selected diff hunk line' ],
  [ 'vc close', 'C-x v q', 'Close the VC/Git view' ],
  [ 'vc push', 'C-x v p', 'Push current branch to remote' ],
  [ 'vc annotate', 'C-x v g', 'Annotate current file with Git blame' ],
  [ 'vc branch', 'C-x v b', 'List Git branches' ],
  [ 'vc commit', 'C-x v c', 'Commit tracked changes with a message' ],
  [ 'vc reset', 'C-x v r', 'Reset Git dir to previous commit' ],
  [ 'vc stash', 'C-x v w', 'Stash changes including untracked files' ],
  [ 'vc stash apply', 'C-x v a', 'Apply top stash and reset index' ],
  [ 'vc stash drop', 'C-x v d', 'Drop top stash' ],
  [ 'vc stash enumerate', 'C-x v e', 'List stashes' ],
  [ 'vc stash pop', 'C-x v o', 'Pop top stash' ],
  [ 'vc show', 'C-x v i', 'Show HEAD commit patch' ],
  [ 'vc main', 'C-x v m', 'Switch to main or master branch' ],
  [ 'vc pull', 'C-x v u', 'Pull current branch from upstream remote' ],
  [ 'vc hub', 'C-x v h', 'Show GitHub notifications hub' ],
  [ 'vc prs', 'C-x v H', 'Show authored GitHub PRs' ],
  [ 'vc review', 'C-x v R', 'Start a code review for the current PR branch' ],
]) {
  has(new RegExp('^info host_command_list index=\\d+ name="' + name + '" key="' + key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '" contexts=service description="' + desc + '" modes=global$'), 'command list ' + name)
}
// A-x / profile / command executions.
has(/^info execute_overlay active=1 .*needle="vc diff".*command="vc diff"/, 'A-x vc diff overlay')
has(/^info host_command kind=execute command="vc diff" source=prompt context=service ok=1/, 'A-x execute vc diff')
has(/^info vc_request id=v\d+ op=vc ok=1 action=diff has_path=1 mode=head scope=file has_commit=0 untracked=-1 limit=0 timeout_ms=5000 source=prompt$/, 'A-x vc diff request')
has(/^info host_command kind=execute command="vc equal" source=key .* ok=1 /, 'key vc equal command')
has(/^info host_command kind=execute command="vc status" source=key .* ok=1 /, 'key vc status command')
has(/^info host_command kind=execute command="vc log one-line" source=key .* ok=1 /, 'key vc log one-line command')
has(/^info host_command kind=execute command="vc next hunk" source=key .* ok=1 /, 'key vc next hunk command')
has(/^info vc_hunk action=prev index=0 count=4 .* source=key$/, 'VC view p key prev hunk')
has(/^info host_command kind=execute command="vc close" source=key .* ok=1 /, 'key vc close command')
// Pending C-x and C-x v prefix tokens.
has(/^info core pending=C-x$/, 'pending C-x')
has(/^info core pending=C-x v$/, 'pending C-x v')
// Requests and results for all actions.
has(/^info vc_request id=v\d+ op=vc ok=1 action=diff has_path=1 mode=head scope=worktree has_commit=0 untracked=1 limit=0 timeout_ms=5000 source=key$/, 'C-x v = equal request')
has(/^info vc_shell action=vc_status ok=1 response_ok=1 code= source=key$/, 'C-x v v status shell')
has(/^info window_request .* op=shell-run .*"command":"git status"/, 'C-x v v git status request')
has(/^info service_output .*surface=shell command="git status" .*status=exited exit=0 running=0 /, 'C-x v v git status output')
has(/^info vc_request id=v\d+ op=vc ok=1 action=log .* limit=0 format=one-line has_search=0 has_range=0 timeout_ms=5000 source=key$/, 'C-x v l one-line log request')
has(/^info vc_result id=v\d+ ok=1 action=log status=ok .* format=one-line search=0 log_lines=1 limit=0 .* source=poll$/, 'one-line log result')
has(/^info vc_request id=v\d+ op=vc ok=1 action=log .* limit=0 format=full has_search=0 has_range=0 timeout_ms=5000 source=key$/, 'C-x v L full log request')
has(/^info vc_result id=v\d+ ok=1 action=log status=ok .* format=full search=0 log_lines=7 limit=0 .* source=poll$/, 'full log result')
has(/^info vc_request id=v\d+ op=vc ok=1 action=log .* source=refresh$/, 'C-x v r refresh log request')
has(/^info vc_refresh action=log .* source=key$/, 'refresh log line')
has(/^info vc_refresh action=diff has_path=1 mode=head limit=0 scope=worktree has_commit=0 source=script$/, 'script vc refresh line')
has(/^info vc_wait ok=1 pending=0 timeout_ms=5000 source=script$/, 'vc wait')
has(/^info vc_result id=v\d+ ok=1 action=diff status=ok files=2 file_count=2 commits=0 commit_count=0 lines=\d+ line_count=\d+ hunks=4 hunk_count=4 truncated=0 binary=0 large=0 .* scope=worktree .*hunk_index=0 source=poll$/, 'equal tree result')
has(/^info vc_result id=v\d+ ok=1 action=status status=ok files=3 file_count=3 commits=0 .*dirty=1 /, 'status result')
has(/^info vc_result id=v\d+ ok=1 action=log status=ok files=0 .* commits=1 commit_count=1 /, 'log result')
has(/^info vc_result id=v\d+ ok=1 action=info status=ok .*files=0 file_count=3.*commits=0.*dirty=1 /, 'info result')
has(/^info vc_status active=1 kind= .* have_result=1 ok=1 action=diff status=ok lines=\d+ line_count=\d+ line_index=0 hunks=4 hunk_index=0 files=2 commits=0 /, 'equal status')
has(/^info vc_status active=1 .* ok=1 action=status status=ok .* files=3 commits=0 .*/, 'status status')
has(/^info vc_status active=1 .* ok=1 action=log status=ok .* files=0 commits=1 /, 'log status')
has(/^info host_status text="VC: equal  2 files  hunk 1\/4 /, 'equal visible status')
has(/^info host_status text="VC: status  3 changed" theme=/, 'status visible clean')
has(/^info host_status text="VC: log one-line  1 commits" theme=/, 'one-line log visible clean')
has(/^info host_status text="VC: log  1 commits" theme=/, 'full log visible clean')
has(/^info host_status text="VC: repository  dirty" theme=/, 'info visible clean')
// VC status/title info is in the pane modeline (no in-content title row).
has(/^info host_modeline surface=vc .* label="VC: equal\s+2 files\s+hunk 1\/4\s+lines \d+-\d+ of \d+"/, 'equal modeline label')
has(/^info host_modeline surface=vc .* label="VC: status\s+.*3 changed"/, 'status modeline label')
has(/^info host_modeline surface=vc .* label="VC: log one-line\s+.*1 commits"/, 'one-line log modeline label')
has(/^info host_modeline surface=vc .* label="VC: log\s+.*1 commits"/, 'full log modeline label')
has(/^info host_modeline surface=vc .* label="VC:\s+.*dirty"/, 'info modeline label')
// Todo 104: one concise footer summary row (no second key-hint row) and no
// removed key legends in any visible/log render text.
has(/^info host_ui_text kind=vc-footer text="Hunk 1\/4  -[0-9]+,[0-9]+ \+[0-9]+,[0-9]+  open line [0-9]+"/, 'equal clean footer')
has(/^info host_ui_text kind=vc-footer text="Staged 1  Unstaged 1  Untracked 1  Conflicted 0"/, 'status clean footer')
has(/^info host_ui_text kind=vc-footer text="Commits 1 \(all\)"/, 'log clean footer')
has(/^info host_ui_text kind=vc-footer text="Repository info"/, 'info clean footer')
none(/footer_keys/, 'removed footer_keys hit/log region')
for (const l of lines) {
  if (/n\/p hunk|Enter open|g refresh|q bury|Esc close|Esc\/C-g cancel/.test(l))
    fail('removed key hint/legend leaked in log: ' + l)
}
// Hunk navigation and scroll.
has(/^info vc_hunk action=next index=1 count=4 /, 'hunk next')
has(/^info vc_hunk action=prev index=0 count=4 /, 'hunk prev')
has(/^info vc_hunk action=next index=1 count=4 .* source=script$/, 'vc next script')
has(/^info vc_hunk action=prev index=0 count=4 .* source=script$/, 'vc prev script')
has(/^info vc_hunk action=select index=2 count=4 /, 'vc hunk 2')
has(/^info vc_hunk action=select index=0 count=4 /, 'vc hunk 0')
has(/^info vc_scroll action=page-down .* source=key$/, 'Page_Down scroll')
has(/^info vc_scroll action=page-up .* source=key$/, 'Page_Up scroll')
has(/^info vc_scroll action=page-down .* source=key$/, 'Space scroll')
has(/^info vc_scroll action=page-up .* source=key$/, 'Backspace scroll')
has(/^info vc_cursor action=down .* source=key$/, 'Down cursor move')
has(/^info vc_cursor action=up .* source=key$/, 'Up cursor move')
has(/^info vc_scroll action=top .* source=key$/, 'Home top')
has(/^info vc_scroll action=bottom .* source=key$/, 'End bottom')
// Scrolling/clamping keeps the selected patch line inside the viewport so
// subsequent cursor/hunk navigation continues from the visible selection.
{
  const patchScrolls = lines.filter(l => /^info vc_scroll action=(page-down|page-up|top|bottom) .*line_count=39 /.test(l))
  if (!patchScrolls.length) fail('missing patch vc_scroll lines')
  for (const l of patchScrolls) {
    const m = l.match(/line_index=(\d+) .* rows=(\d+) .* cursor_line=(-?\d+) /)
    if (!m) fail('patch vc_scroll missing selection fields: ' + l)
    const top = Number(m[1])
    const rows = Number(m[2])
    const cursor = Number(m[3])
    if (cursor < top || cursor >= top + rows)
      fail('patch scroll left selection outside viewport: ' + l)
  }
}
// Pointer cursor/click hit-testing.
has(/^info host_cursor kind=pointer .* source=probe /, 'pointer cursor over hunk')
has(/^info host_cursor kind=default .* source=probe /, 'default cursor over non-hunk first body line')
has(/^info vc_pointer action=select source=pointer region=body hunk_index=\d+ hunk_count=4 /, 'hunk click select')
// The old in-content VC title row is gone: content row 0 is body line 0
// (the diff --git header, not inside a hunk), while the pane modeline owns
// the VC status/title text.
has(/^info vc_pointer action=noop source=pointer region=body reason=no_hunk /, 'first body line click noop')
none(/region=header/, 'removed VC in-content title/header region')
has(/^info vc_pointer action=noop source=pointer region=footer_info reason=footer /, 'footer click noop')
// Open source via open-file, close/cancel, status/log/info script actions.
has(/^info vc_open_source ok=1 action=open-file path_len=\d+ line=\d+ hunk_index=\d+ hunk_count=4 response_ok=1 source=key$/, 'vc open source')
has(/^info window_request id=w\d+ op=open-file .*"path":"a\.txt","line":\d+,"col":1/, 'open-file source line request')
has(/^info vc_cancel kind=vc-view in_flight=0 ok=1 source=service$/, 'open-source auto-close')
has(/^info vc_cancel kind=vc-view in_flight=0 ok=1 source=key$/, 'Escape close key')
has(/^info vc_request .* action=status .* source=script$/, 'vc open status request')
has(/^info vc_request .* action=log .* source=script$/, 'vc open log request')
has(/^info vc_request .* action=info .* source=script$/, 'vc open info request')
// Profile binding and describe-key.
has(/^info profile_binding key="C-c d" command="vc diff" source=key$/, 'profile binding vc diff')
has(/^info profile_binding key="C-c s" command="vc status" source=key$/, 'profile binding vc status')
for (const [ key, cmd ] of [
  [ 'C-x v =', 'vc equal' ], [ 'C-x v v', 'vc status' ], [ 'C-x v L', 'vc log' ],
  [ 'C-x v l', 'vc log one-line' ], [ 'C-x v S', 'vc log search' ],
  [ 'C-x v s', 'vc log search one-line' ],
  [ 'C-x v n', 'vc next hunk' ],
  [ 'C-x v p', 'vc push' ], [ 'C-x v q', 'vc close' ],
  [ 'C-x v r', 'vc reset' ], [ 'C-x v o', 'vc stash pop' ],
  [ 'C-x v g', 'vc annotate' ], [ 'C-x v b', 'vc branch' ],
  [ 'C-x v c', 'vc commit' ], [ 'C-x v w', 'vc stash' ],
  [ 'C-x v i', 'vc show' ], [ 'C-x v m', 'vc main' ],
  [ 'C-x v u', 'vc pull' ], [ 'C-x v h', 'vc hub' ],
  [ 'C-x v H', 'vc prs' ], [ 'C-x v R', 'vc review' ],
]) {
  const esc = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(new RegExp('^info describe_key key="' + esc + '" command="' + cmd + '" .*found=1$'), 'describe-key ' + key)
}
// Non-git error UX.
has(/^info vc_result .* ok=0 action=.* status=error .* code=not_repository /, 'non-git result')
has(/^info host_status text="VC: not a git repository"/, 'non-git visible status')
has(/^info host_modeline surface=vc .* label="VC: not a git repository"/, 'non-git modeline label')
// Persistent VC builtin lifecycle ops may mutate seq (open/close/scroll/
// select); before editor open-source only those lifecycle requests appear,
// never text apply mutations.
const openIdx = lines.findIndex(l => l.startsWith('info vc_open_source '))
const beforeOpen = lines.slice(0, openIdx)
for (const l of beforeOpen) {
  if (l.startsWith('info window_request ') &&
      !/ op=(open-file|builtin|view-scroll|close-buffer|bury|shell-run) /.test(l))
    fail('vc unexpected request before open source: ' + l)
  if (l.startsWith('info window_event ') && !/ type=resize /.test(l))
    fail('vc read operation emitted apply event: ' + l)
}
// No raw diff content/secret/remote URL/token in logs.
for (const line of lines) {
  if (line.includes(process.env.VC_SECRET)) fail('diff line content leaked: ' + line)
  if (line.includes(process.env.VC_REMOTE_SECRET) || line.includes('https://user:'))
    fail('remote URL/credential leaked: ' + line)
  if (line.includes(process.env.VC_TOKEN_VALUE)) fail('token leaked')
}
console.log('  vc main assertions PASS')
NODE

cat >"$VC_DIR/split.txt" <<'SCRIPT'
open-file a.txt 1 1
vc open diff
vc wait 5000
vc status
pane split vertical
vc status
pane max
vc status
key Escape
vc status
SCRIPT
run_vc_host split "$VC_DIR/split.txt" "$VC_DIR/split-steps"
grep -q '^info script_step index=5 command=pane split vertical .* panes=2 .*' "$VC_DIR/split.out" || {
  echo "test: 138 vc pane split did not create split panes" >&2
  grep '^info script_step ' "$VC_DIR/split.out" >&2 || true
  exit 1
}
grep -q '^info vc_status active=1 kind= .* have_result=1 ok=1 action=diff ' "$VC_DIR/split.out" || {
  echo "test: 138 vc view did not survive pane split/max" >&2
  grep '^info vc_status ' "$VC_DIR/split.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=7 command=pane max .* panes=1 .*' "$VC_DIR/split.out" || {
  echo "test: 138 vc pane max did not restore single pane" >&2
  grep '^info script_step ' "$VC_DIR/split.out" >&2 || true
  exit 1
}

check_ppm_ink "$VC_STEPS/step-07.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-22.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-27.ppm" 800 400 100
if cmp -s "$VC_STEPS/step-32.ppm" "$VC_STEPS/step-33.ppm"; then
  echo "test: 138 vc hunk navigation PPM unchanged" >&2
  exit 1
fi
if cmp -s "$VC_STEPS/step-40.ppm" "$VC_STEPS/step-41.ppm"; then
  echo "test: 138 vc scroll PPM unchanged" >&2
  exit 1
fi
if cmp -s "$VC_STEPS/step-07.ppm" "$VC_STEPS/step-17.ppm"; then
  echo "test: 138 vc diff/status PPM identical" >&2
  exit 1
fi

# ---- timeout/cancel/stale isolation against a slow fake git log ----------
VC_FAKEBIN="$VC_DIR/bin"
mkdir -p "$VC_FAKEBIN"
REAL_GIT=$(command -v git)
cat >"$VC_FAKEBIN/git" <<SH
#!/bin/sh
for a in "\$@"; do
  if [ "\$a" = "log" ]; then
    sleep 5
    exit 0
  fi
done
exec "$REAL_GIT" "\$@"
SH
chmod +x "$VC_FAKEBIN/git"
VC_SLOW_RT="$VC_DIR/slow-runtime"
VC_SLOW_SOCK="$VC_SLOW_RT/context.sock"
mkdir -p "$VC_SLOW_RT"
chmod 700 "$VC_SLOW_RT"
PATH="$VC_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$VC_SLOW_RT" --work "$VC_WORK" --context-id ctx-host-vc-slow \
  --role command --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$VC_DIR/slow-svc.out" 2>"$VC_DIR/slow-svc.err" &
SLOW_SVC_PID=$!
i=0
while [ ! -S "$VC_SLOW_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SLOW_SVC_PID" 2>/dev/null || { cat "$VC_DIR/slow-svc.err" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$VC_SLOW_SOCK" ] || { cat "$VC_DIR/slow-svc.err" >&2; exit 1; }
cat >"$VC_DIR/slow.txt" <<'SCRIPT'
open-file a.txt 1 1
vc timeout 120
vc open log
vc wait 5000
vc status
vc timeout 5000
vc open log
vc wait 500
vc cancel
vc wait 5000
vc status
key C-x
key v
key l
key Escape
vc wait 5000
vc status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$VC_SLOW_SOCK" --token-file "$VC_SLOW_RT/token" --role edit \
  --work "$VC_WORK" --no-syntax --exit-after-ready \
  --script "$VC_DIR/slow.txt" --ppm-step-dir "$VC_DIR/slow-steps" \
  --width 800 --height 400 \
  >"$VC_DIR/slow.out" 2>"$VC_DIR/slow.err"
rc=$?
set -e
kill -TERM "$SLOW_SVC_PID" 2>/dev/null || true
wait "$SLOW_SVC_PID" 2>/dev/null || true
[ "$rc" -eq 0 ] || {
  echo "test: 138 vc slow host exited $rc" >&2
  cat "$VC_DIR/slow.out" "$VC_DIR/slow.err" >&2 || true
  exit 1
}
grep -q '^info vc_option timeout_ms=120 event=script$' "$VC_DIR/slow.out" || {
  echo "test: 138 vc timeout option missing" >&2; exit 1
}
grep -q '^info vc_result .* action=log status=timed_out .* timed_out=1 cancelled=0 timeout_ms=120 ' "$VC_DIR/slow.out" || {
  echo "test: 138 vc timed_out result missing" >&2; grep '^info vc_result' "$VC_DIR/slow.out" >&2 || true; exit 1
}
grep -q '^info host_status text="VC: timed out"' "$VC_DIR/slow.out" || {
  echo "test: 138 vc timed_out visible status missing" >&2; exit 1
}
grep -q '^info vc_cancel kind=vc-view in_flight=1 ok=1 source=script$' "$VC_DIR/slow.out" || {
  echo "test: 138 vc cancel script log missing" >&2; grep 'vc_cancel' "$VC_DIR/slow.out" >&2 || true; exit 1
}
grep -q '^info vc_cancel_request id=v[0-9]* ok=1 response_ok=1 ' "$VC_DIR/slow.out" || {
  echo "test: 138 vc cancel request missing" >&2; grep 'vc_cancel_request' "$VC_DIR/slow.out" >&2 || true; exit 1
}
grep -q '^info service_vc_response .* ok=1 action=log status=cancelled .* timed_out=0 cancelled=1 ' "$VC_DIR/slow.out" || {
  echo "test: 138 vc cancelled service response missing" >&2; grep '^info service_vc_response' "$VC_DIR/slow.out" >&2 || true; exit 1
}
grep -q '^info vc_stale ' "$VC_DIR/slow.out" || {
  echo "test: 138 vc stale isolation log missing" >&2; grep '^info vc_' "$VC_DIR/slow.out" >&2 || true; exit 1
}
if grep -q '^info service_response .*ok=0' "$VC_DIR/slow.out"; then
  echo "test: 138 vc slow service error" >&2
  exit 1
fi

# ---- light/dark/scale + partial-vs-full redraw parity ---------------------
run_parity_case() {
  pname=$1
  shift
  rt="$VC_DIR/par-runtime-$pname"
  mkdir -p "$rt" "$VC_DIR/steps-$pname"
  chmod 700 "$rt"
  "$GO_WRAPPER" --service socket --runtime-dir "$rt" --work "$VC_WORK" \
    --context-id "ctx-vc-par-$pname" --role command --subscribe-queue 8 \
    --response-queue 64 --dir-watch-interval 0 \
    >"$VC_DIR/par-$pname.svc.out" 2>"$VC_DIR/par-$pname.svc.err" &
  ps=$!
  i=0
  while [ ! -S "$rt/context.sock" ] && [ "$i" -lt 300 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$rt/context.sock" ] || {
    echo "test: 138 parity service $pname socket missing" >&2
    exit 1
  }
  cat >"$VC_DIR/par-$pname.txt" <<'SCRIPT'
open-file a.txt 1 1
vc open diff
vc wait 5000
vc next
vc scroll page-down
key C-x
key v
key v
shell-wait 5000
vc open log
vc wait 5000
theme light
theme dark
key C-=
key C--
SCRIPT
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$rt/context.sock" --token-file "$rt/token" --role edit \
    --work "$VC_WORK" --no-syntax --exit-after-ready \
    --script "$VC_DIR/par-$pname.txt" \
    --ppm-step-dir "$VC_DIR/steps-$pname" --ppm "$VC_DIR/par-$pname.ppm" \
    --width 800 --height 180 "$@" \
    >"$VC_DIR/par-$pname.out" 2>"$VC_DIR/par-$pname.err"
  prc=$?
  set -e
  kill -TERM "$ps" 2>/dev/null || true
  wait "$ps" 2>/dev/null || true
  [ "$prc" -eq 0 ] || {
    echo "test: 138 parity host $pname exited $prc" >&2
    cat "$VC_DIR/par-$pname.out" "$VC_DIR/par-$pname.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$VC_DIR/par-$pname.err" || {
    echo "test: 138 parity host $pname missing ready stage" >&2
    exit 1
  }
}
run_parity_case partial
run_parity_case full --full-redraw
if ! grep -q '^info redraw .*full=0 ' "$VC_DIR/par-partial.out"; then
  echo "test: 138 vc dirty-row partial redraw never used" >&2
  grep 'info redraw' "$VC_DIR/par-partial.out" >&2 || true
  exit 1
fi
if grep -q '^info redraw .*full=0 ' "$VC_DIR/par-full.out"; then
  echo "test: 138 vc --full-redraw emitted partial redraw" >&2
  exit 1
fi
for ppm in "$VC_DIR"/steps-partial/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$VC_DIR/steps-full/$base"; then
    echo "test: 138 vc partial/full PPM differs: $base" >&2
    exit 1
  fi
done
for st in 02 04 08 10 12; do
  [ -e "$VC_DIR/steps-partial/step-$st.ppm" ] || continue
  check_ppm_ink "$VC_DIR/steps-partial/step-$st.ppm" 800 180 50
done
if cmp -s "$VC_DIR/steps-partial/step-08.ppm" "$VC_DIR/steps-partial/step-09.ppm"; then
  echo "test: 138 vc light theme PPM unchanged" >&2
  exit 1
fi
if cmp -s "$VC_DIR/steps-partial/step-10.ppm" "$VC_DIR/steps-partial/step-11.ppm"; then
  echo "test: 138 vc zoom PPM unchanged" >&2
  exit 1
fi
echo "test: PASS vc partial/full redraw parity and light/dark/scale"

# ---- vc push (Bred C-x v p) runs push helper in shell output view -------
PUSH_DIR="$VC_DIR/push"
PUSH_WORK="$PUSH_DIR/work"
PUSH_RT="$PUSH_DIR/runtime"
PUSH_SOCK="$PUSH_RT/context.sock"
mkdir -p "$PUSH_WORK" "$PUSH_RT"
chmod 700 "$PUSH_RT"
git init -q --bare "$PUSH_DIR/remote.git"
git -C "$PUSH_WORK" init -q -b main
git -C "$PUSH_WORK" config user.name "VC Push Test"
git -C "$PUSH_WORK" config user.email "vc-push@example.test"
printf 'one\n' >"$PUSH_WORK/f.txt"
git -C "$PUSH_WORK" add f.txt
git -C "$PUSH_WORK" commit -q -m "first"
git -C "$PUSH_WORK" remote add origin "$PUSH_DIR/remote.git"
git -C "$PUSH_WORK" push -q -u origin main
printf 'two\n' >"$PUSH_WORK/f.txt"
git -C "$PUSH_WORK" commit -q -am "second"
printf 'untracked\n' >"$PUSH_WORK/untracked.txt"
PUSH_HEAD=$(git -C "$PUSH_WORK" rev-parse main)
mkdir -p "$PUSH_DIR/bin"
cat >"$PUSH_DIR/bin/push" <<'SH'
#!/bin/sh
exec git push "$@"
SH
chmod +x "$PUSH_DIR/bin/push"
PATH="$PUSH_DIR/bin:$PATH" "$GO_WRAPPER" --service socket --runtime-dir "$PUSH_RT" \
  --work "$PUSH_WORK" --context-id ctx-host-vc-push --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$PUSH_DIR/svc.out" 2>"$PUSH_DIR/svc.err" &
PUSH_SVC_PID=$!
i=0
while [ ! -S "$PUSH_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$PUSH_SVC_PID" 2>/dev/null || { cat "$PUSH_DIR/svc.err" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PUSH_SOCK" ] || { cat "$PUSH_DIR/svc.err" >&2; exit 1; }
cat >"$PUSH_DIR/push.txt" <<'SCRIPT'
open-file f.txt 1 1
key C-x
key v
key p
shell-wait 5000
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$PUSH_SOCK" --token-file "$PUSH_RT/token" --role edit \
  --work "$PUSH_WORK" --no-syntax --exit-after-ready \
  --script "$PUSH_DIR/push.txt" --width 800 --height 400 \
  >"$PUSH_DIR/push.out" 2>"$PUSH_DIR/push.err"
push_rc=$?
set -e
kill -TERM "$PUSH_SVC_PID" 2>/dev/null || true
wait "$PUSH_SVC_PID" 2>/dev/null || true
[ "$push_rc" -eq 0 ] || {
  echo "test: 138 vc push host exited $push_rc" >&2
  cat "$PUSH_DIR/push.out" "$PUSH_DIR/push.err" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="vc push" source=key .* ok=1 .*response_ok=1 ' "$PUSH_DIR/push.out" || {
  echo "test: 138 vc push command did not dispatch" >&2
  grep 'vc push\|host_command' "$PUSH_DIR/push.out" >&2 || true
  exit 1
}
grep -q '^info window_request .* op=shell-run .*"surface":"shell","action":"run","command":"push"' "$PUSH_DIR/push.out" || {
  echo "test: 138 vc push shell-run request missing" >&2
  grep 'shell-run\|vc_push' "$PUSH_DIR/push.out" >&2 || true
  exit 1
}
grep -q '^info vc_push ok=1 response_ok=1 code= source=key$' "$PUSH_DIR/push.out" || {
  echo "test: 138 vc push log missing" >&2
  grep 'vc_push' "$PUSH_DIR/push.out" >&2 || true
  exit 1
}
grep -q '^info service_output .*surface=shell command="push" .*status=exited exit=0 running=0 ' "$PUSH_DIR/push.out" || {
  echo "test: 138 vc push shell output did not exit 0" >&2
  grep 'service_output' "$PUSH_DIR/push.out" >&2 || true
  exit 1
}
PUSH_REMOTE=$(git -C "$PUSH_DIR/remote.git" rev-parse main)
if [ "$PUSH_REMOTE" != "$PUSH_HEAD" ]; then
  echo "test: 138 vc push did not update local remote ($PUSH_REMOTE != $PUSH_HEAD)" >&2
  exit 1
fi
[ -f "$PUSH_WORK/untracked.txt" ] || {
  echo "test: 138 vc push removed untracked file" >&2; exit 1; }
if git -C "$PUSH_WORK" ls-files --error-unmatch untracked.txt >/dev/null 2>&1; then
  echo "test: 138 vc push staged or altered untracked file" >&2
  git -C "$PUSH_WORK" status --porcelain >&2; exit 1
fi
case "$(git -C "$PUSH_WORK" status --porcelain)" in
  *"?? untracked.txt"*) ;;
  *) echo "test: 138 vc push hid untracked file from status" >&2; exit 1 ;;
esac
if grep -q 'Untracked files must be added first' "$PUSH_DIR/push.out"; then
  echo "test: 138 vc push emitted untracked refusal" >&2; exit 1
fi
echo "test: PASS vc push local remote shell output"

# ---- vc equal opens focused patch buffer immediately while git diff runs ---
IMM_DIR="$VC_DIR/immediate"
IMM_WORK="$IMM_DIR/work"
IMM_RT="$IMM_DIR/runtime"
IMM_SOCK="$IMM_RT/context.sock"
IMM_FAKEBIN="$IMM_DIR/bin"
mkdir -p "$IMM_WORK" "$IMM_RT" "$IMM_FAKEBIN"
chmod 700 "$IMM_RT"
git -C "$IMM_WORK" init -q -b main
git -C "$IMM_WORK" config user.name "VC Immediate Test"
git -C "$IMM_WORK" config user.email "vc-immediate@example.test"
printf 'one\ntwo\nthree\n' >"$IMM_WORK/f.txt"
git -C "$IMM_WORK" add f.txt
git -C "$IMM_WORK" commit -q -m "first"
printf 'one\nTWO changed\nthree\nfour\n' >"$IMM_WORK/f.txt"
cat >"$IMM_FAKEBIN/git" <<SH
#!/bin/sh
for a in "\$@"; do
  if [ "\$a" = "diff" ]; then
    sleep 1
    break
  fi
done
exec "$REAL_GIT" "\$@"
SH
chmod +x "$IMM_FAKEBIN/git"
PATH="$IMM_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$IMM_RT" --work "$IMM_WORK" --context-id ctx-host-vc-imm \
  --role command --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 >"$IMM_DIR/svc.out" 2>"$IMM_DIR/svc.err" &
IMM_SVC_PID=$!
i=0
while [ ! -S "$IMM_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$IMM_SVC_PID" 2>/dev/null || { cat "$IMM_DIR/svc.err" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$IMM_SOCK" ] || { cat "$IMM_DIR/svc.err" >&2; exit 1; }
cat >"$IMM_DIR/imm.txt" <<'SCRIPT'
open-file f.txt 1 1
key C-x
key v
key =
vc status
key x
vc status
vc wait 5000
vc status
key Space
key Backspace
key q
vc status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$IMM_SOCK" --token-file "$IMM_RT/token" --role edit \
  --work "$IMM_WORK" --no-syntax --exit-after-ready \
  --script "$IMM_DIR/imm.txt" --width 800 --height 400 \
  >"$IMM_DIR/imm.out" 2>"$IMM_DIR/imm.err"
imm_rc=$?
set -e
kill -TERM "$IMM_SVC_PID" 2>/dev/null || true
wait "$IMM_SVC_PID" 2>/dev/null || true
[ "$imm_rc" -eq 0 ] || {
  echo "test: 138 vc immediate host exited $imm_rc" >&2
  cat "$IMM_DIR/imm.out" "$IMM_DIR/imm.err" >&2 || true
  exit 1
}
node - "$IMM_DIR/imm.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 138 vc immediate ' + m); process.exit(1) }
function has(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
const bi = lines.findIndex(l => /^info window_request .* op=builtin .*"action":"open","surface":"vc"/.test(l))
if (bi < 0) fail('immediate builtin vc open request missing')
const vr = lines.findIndex(l => /^info vc_result .* action=diff /.test(l))
if (vr < 0) fail('vc equal result missing')
if (!(bi < vr)) fail('vc builtin open did not precede vc result (' + bi + ' >= ' + vr + ')')
const loading = lines.findIndex((l, i) => i > bi && i < vr &&
  /^info vc_status active=1 .*in_flight=1 pending=1 have_result=0 .*status=loading /.test(l))
if (loading < 0) fail('vc loading state not visible before result')
has(/^info host_status text="VC: loading\.\.\."/, 'loading host_status')
has(/^info host_modeline surface=vc .* label="VC: loading\.\.\."/, 'loading modeline label')
const absorbed = lines.findIndex((l, i) => i > bi && i < vr &&
  /^info host_key_empty seq="x" /.test(l))
if (absorbed < 0) fail('typed key during loading was not absorbed by VC view')
has(/^info vc_scroll action=page-down .* source=key$/, 'Space scrolls VC patch view')
has(/^info vc_scroll action=page-up .* source=key$/, 'Backspace scrolls VC patch view')
has(/^info host_bury action=bury source=key .* /, 'q buries VC patch view')
NODE
echo "test: PASS vc equal immediate focused loading view"

# ---- safe logs / no secret or token or raw-line leaks ---------------------
for f in "$VC_DIR"/*.out "$VC_DIR"/*.err "$VC_DIR"/svc.* "$VC_DIR"/slow-svc.* "$VC_DIR"/par-*.svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$VC_TOKEN_VALUE" "$f"; then
    echo "test: 138 vc capability token leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_SECRET" "$f"; then
    echo "test: 138 vc raw diff line leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_REMOTE_SECRET" "$f" || grep -Fq "https://user:" "$f"; then
    echo "test: 138 vc remote URL/credential leaked into $f" >&2
    exit 1
  fi
done
if grep -Fq "$VC_TOKEN_VALUE" "$VC_DIR"/*.ppm "$VC_DIR"/*/step-*.ppm 2>/dev/null; then
  echo "test: 138 vc token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS vc host integration (todo 039)"
