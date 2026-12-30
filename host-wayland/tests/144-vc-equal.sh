#!/bin/sh
# weight: 3000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 144. Todo 103 native VC equal parity:
#   - C-x v = / vc equal diffs the whole working tree across all changed files
#     (modified/staged/deleted/renamed/untracked; large untracked skip note),
#     not just the focused file;
#   - per-file hunk path mapping opens source lines across files;
#   - < / > and vc previous/next commit walk HEAD~n and log picks with
#     Start/End-of-log structured yells and return to the working-tree diff;
#   - C-u C-x v = / vc equal branch diffs against origin/main merge base;
#   - vc diff explicit path/mode single-file behavior remains available;
#   - PPM/ink + log evidence, read-only/no secret or commit-subject leaks.

VC_DIR="$TMP/vc-equal"
VC_RUNTIME="$VC_DIR/runtime"
VC_WORK="$VC_DIR/work"
VC_SOCK="$VC_RUNTIME/context.sock"
VC_TOKEN="$VC_RUNTIME/token"
VC_STEPS="$VC_DIR/steps"
VC_SECRET="VC_EQUAL_SECRET_LINE_4f9a1"
VC_COMMIT_SECRET="SECRET_COMMIT_SUBJECT_103"
VC_REMOTE_SECRET="VC_EQUAL_REMOTE_7c2d"
mkdir -p "$VC_RUNTIME" "$VC_WORK" "$VC_STEPS"
chmod 700 "$VC_RUNTIME"

if ! command -v git >/dev/null 2>&1; then
  echo "test: 144 vc equal requires git" >&2
  exit 1
fi
git -C "$VC_WORK" init -q -b main
git -C "$VC_WORK" config user.name "VC Equal Test"
git -C "$VC_WORK" config user.email "vc-equal@example.test"
i=1
: >"$VC_WORK/a.txt"
while [ "$i" -le 60 ]; do
  if [ "$i" -eq 5 ]; then
    printf 'original line %02d %s\n' "$i" "$VC_SECRET" >>"$VC_WORK/a.txt"
  else
    printf 'original line %02d\n' "$i" >>"$VC_WORK/a.txt"
  fi
  i=$((i + 1))
done
printf 'alpha\nbeta\n' >"$VC_WORK/b.txt"
mkdir -p "$VC_WORK/sub"
printf 'nested one\nnested two\n' >"$VC_WORK/sub/c.txt"
python3 - "$VC_WORK/bin.dat" <<'PY'
import sys
open(sys.argv[1], 'wb').write(b'abc\x00def')
PY
git -C "$VC_WORK" add a.txt b.txt sub/c.txt bin.dat
git -C "$VC_WORK" commit -q -m "initial equal commit"
BASE_HASH=$(git -C "$VC_WORK" rev-parse HEAD)
git -C "$VC_WORK" update-ref refs/remotes/origin/main "$BASE_HASH"
git -C "$VC_WORK" remote add origin "https://user:${VC_REMOTE_SECRET}@example.com/repo.git"
python3 - "$VC_WORK/sub/c.txt" <<'PY2'
import sys
path = sys.argv[1]
lines = open(path).read().splitlines()
lines[1] = 'nested second commit change'
open(path, 'w').write('\n'.join(lines) + '\n')
PY2
git -C "$VC_WORK" commit -q -am "second commit $VC_COMMIT_SECRET"
python3 - "$VC_WORK/a.txt" <<'PY3'
import sys
path = sys.argv[1]
lines = open(path).read().splitlines()
lines[4] = 'changed equal line 05'
open(path, 'w').write('\n'.join(lines) + '\n')
PY3
printf 'alpha\nbeta equal staged\n' >"$VC_WORK/b.txt"
git -C "$VC_WORK" add b.txt
python3 - "$VC_WORK/bin.dat" <<'PY4'
import sys
open(sys.argv[1], 'wb').write(b'abc\x00changed')
PY4
printf 'new equal untracked one\nnew equal untracked two\n' >"$VC_WORK/new.txt"
printf 'nested untracked equal\n' >"$VC_WORK/sub/nested-new.txt"
python3 - "$VC_WORK/big.log" <<'PY5'
import sys
open(sys.argv[1], 'w').write('big-equal-line\n' * 90000)
PY5

"$GO_WRAPPER" --service socket --runtime-dir "$VC_RUNTIME" \
  --work "$VC_WORK" --context-id ctx-host-vc-equal --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$VC_DIR/svc.out" 2>"$VC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$VC_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 144 vc equal service exited early" >&2
    cat "$VC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$VC_SOCK" ] || {
  echo "test: 144 vc equal socket did not appear" >&2
  cat "$VC_DIR/svc.err" >&2 || true
  exit 1
}
VC_TOKEN_VALUE=$(cat "$VC_TOKEN")

cat >"$VC_DIR/main.txt" <<'SCRIPT'
command list
open-file a.txt 1 1
key C-x v =
vc wait 5000
vc status
vc hunk 0
key Down
vc status
key Enter
vc wait 5000
vc status
key C-x v =
vc wait 5000
vc hunk 1
key Enter
vc wait 5000
vc status
key C-x v =
vc wait 5000
vc hunk 0
key p
vc status
vc hunk 2
key n
vc status
vc hunk 0
key C-x v =
vc wait 5000
key <
vc wait 5000
vc status
key g
vc wait 5000
vc status
key <
vc wait 5000
vc status
key <
vc wait 5000
vc status
key <
vc wait 5000
vc status
key >
vc wait 5000
vc status
key >
vc wait 5000
vc status
vc open log
vc wait 5000
key Enter
vc wait 5000
vc status
key >
vc wait 5000
key <
vc wait 5000
key <
vc wait 5000
vc status
key Escape
vc status
open-file a.txt 1 1
key C-u
key C-x
key v
key =
vc wait 5000
vc status
key C-x
key v
key v
vc wait 5000
vc status
key C-x
key v
key l
vc wait 5000
vc hunk 1
key Enter
vc wait 5000
vc status
open-file a.txt 1 1
key C-x v =
vc wait 5000
key <
vc wait 5000
vc status
vc hunk 0
key a
vc wait 5000
vc status
key n
vc status
open-file a.txt 1 1
key C-x v =
vc wait 5000
vc status
vc hunk 0
key a
vc wait 5000
vc status
key y
vc wait 5000
vc status
key C-h
key B
describe-bindings status
describe-bindings close
key o
vc wait 5000
vc status
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$VC_SOCK" --token-file "$VC_TOKEN" --role edit \
  --work "$VC_WORK" --no-syntax --exit-after-ready --script "$VC_DIR/main.txt" \
  --ppm-step-dir "$VC_STEPS" --ppm "$VC_DIR/main.ppm" \
  --width 800 --height 400 \
  >"$VC_DIR/main.out" 2>"$VC_DIR/main.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 144 vc equal host exited $rc" >&2
  cat "$VC_DIR/main.out" "$VC_DIR/main.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$VC_DIR/main.err" || {
  echo "test: 144 vc equal host missing ready stage" >&2
  cat "$VC_DIR/main.err" >&2 || true
  exit 1
}

if grep -q 'changed equal line 05' "$VC_WORK/a.txt" || ! grep -q "$VC_SECRET" "$VC_WORK/a.txt"; then
  echo "test: 144 vc equal apply hunk did not revert working file" >&2
  grep -E 'vc_apply|vc_request .*action=apply|host_prompt.*vc-apply|host_yell|vc_result .*action=apply' "$VC_DIR/main.out" >&2 || true
  exit 1
fi

VC_WORK="$VC_WORK" node - "$VC_DIR/main.out" <<'NODE'
const fs = require('fs')
const outFile = process.argv[2]
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(msg) { console.error('test: 144 vc equal ' + msg); process.exit(1) }
function has(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
function hasAll(re, desc) {
  const found = lines.filter(l => re.test(l))
  if (!found.length) fail(desc + ' missing ' + re)
  return found
}
// Command registry / key mappings.
for (const [ name, key, desc ] of [
  [ 'vc diff', '', 'Diff current file or buffer against Git' ],
  [ 'vc equal', 'C-x v =', 'Diff working tree across all changed files' ],
  [ 'vc equal branch', '', 'Diff working tree against merge base origin/main' ],
  [ 'vc next commit', '>', 'Show next/newer commit patch' ],
  [ 'vc previous commit', '<', 'Show previous/older commit patch' ],
]) {
  const esc = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(new RegExp('^info host_command_list index=\\d+ name="' + name + '" key="' + esc + '" contexts=service description="' + desc + '" modes=global$'), 'command list ' + name)
}
has(/^info host_command kind=execute command="vc equal" source=key .* ok=1 /, 'C-x v = executes vc equal')
has(/^info host_command_list index=\d+ name="vc apply hunk" key="a" contexts=service description="Apply selected diff hunk" modes=global$/, 'command list vc apply hunk')
has(/^info vc_request id=v\d+ op=vc ok=1 action=diff has_path=1 mode=head scope=worktree has_commit=0 untracked=1 limit=0 timeout_ms=5000 source=key$/, 'equal worktree request')
// Bred parity: whole-tree equal diffs unstaged tracked + untracked files; the
// staged-only b.txt change is excluded from equal (still in status).
has(/^info vc_result id=v\d+ ok=1 action=diff status=ok files=4 file_count=4 commits=0 commit_count=0 lines=\d+ line_count=\d+ hunks=3 hunk_count=3 truncated=0 binary=0 large=0 .* scope=worktree .*source=poll$/, 'equal tree result 4 files 3 hunks')
has(/^info host_status text="VC: equal  4 files  hunk 1\/3 /, 'equal visible header files/hunks')
has(/^info host_modeline surface=vc .* label="VC: equal\s+4 files\s+hunk 1\/3\s+lines \d+-\d+ of \d+"/, 'equal modeline label')
has(/^info host_ui_text kind=vc-footer text="Hunk 1\/3  -[0-9]+,[0-9]+ \+[0-9]+,[0-9]+  open line [0-9]+"/, 'equal footer hunk')
has(/^info vc_cursor action=down line=\d+ line_count=\d+ hunk_index=0 source=key$/, 'diff line cursor Down')
has(/^info vc_open_source ok=1 action=open-file path_len=\d+ line=2 hunk_index=0 hunk_count=3 response_ok=1 source=key$/, 'open source a.txt cursor-mapped line')
has(/^info window_request id=w\d+ op=open-file .*"path":"[^"]*\/a\.txt","line":2,"col":1/, 'open a.txt absolute path/line 2')
has(/^info vc_open_source ok=1 action=open-file path_len=\d+ line=1 hunk_index=1 hunk_count=3 response_ok=1 source=key$/, 'open source new.txt hunk')
has(/^info window_request id=w\d+ op=open-file .*"path":"[^"]*\/new\.txt","line":1,"col":1/, 'open new.txt multi-file path')
// Hunk navigation does not wrap around.
has(/^info vc_hunk action=prev index=0 count=3 .*result=boundary source=key$/, 'hunk prev boundary non-wrap')
has(/^info vc_hunk action=next index=2 count=3 .*result=boundary source=key$/, 'hunk next boundary non-wrap')
// Working-tree commit navigation: < HEAD, g returns to worktree, < older
// HEAD~1, < End of log; > newer, > back to worktree.
has(/^info vc_commit action=previous ok=1 target=head_num num=0 source=key$/, 'worktree < HEAD')
has(/^info vc_request id=v\d+ op=vc ok=1 action=show has_path=1 mode= scope=commit has_commit=1 untracked=-1 limit=0 timeout_ms=5000 source=key$/, 'show HEAD request')
has(/^info vc_result id=v\d+ ok=1 action=show status=ok files=1 file_count=1 .* scope=commit commit_short=[0-9a-f]+ .*source=poll$/, 'show HEAD commit patch result')
has(/^info host_status text="VC: show [0-9a-f]+  1 files  hunk 1\/1 /, 'show header commit target')
has(/^info host_modeline surface=vc .* label="VC: show [0-9a-f]+\s+1 files\s+hunk 1\/1\s+lines \d+-\d+ of \d+"/, 'show modeline label')
has(/^info host_ui_text kind=vc-footer text="Commit [0-9a-f]+  Hunk 1\/1 /, 'show footer commit target')
has(/^info vc_commit action=previous ok=1 target=head_num num=1 source=key$/, 'HEAD < older HEAD~1')
has(/^info vc_result id=v\d+ ok=1 action=show status=ok files=4 file_count=4 .* scope=commit /, 'show older commit files')
has(/^info vc_commit action=previous ok=0 result=end_of_log source=key$/, 'older than oldest boundary')
has(/^info host_yell source=key .* text="End of log"/, 'End of log yell')
has(/^info vc_commit action=next ok=1 target=head_num num=0 source=key$/, 'older > newer')
has(/^info vc_commit action=next ok=1 target=worktree source=key$/, 'HEAD~0 > back to worktree')
has(/^info vc_request id=v\d+ op=vc ok=1 action=diff has_path=1 mode=head scope=worktree has_commit=0 untracked=1 limit=0 timeout_ms=5000 source=key$/, 'returned worktree request')
has(/^info vc_equal_key action=worktree source=key$/, 'g in patch reruns vc equal worktree')
// Log picks open commit patches; < / > walk the originating log list with boundaries.
has(/^info vc_commit action=open ok=1 index=0 count=2 source=key$/, 'log Enter picks HEAD')
has(/^info vc_commit action=next ok=0 result=start_of_log index=0 count=2 source=key$/, 'log newest > Start of log')
has(/^info host_yell source=key .* text="Start of log"/, 'Start of log yell')
has(/^info vc_commit action=previous ok=1 target=log index=1 count=2 source=key$/, 'log < older commit')
has(/^info vc_commit action=previous ok=0 result=end_of_log index=1 count=2 source=key$/, 'log oldest < End of log')
// C-u C-x v = branch mode versus origin/main merge base.
has(/^info pending_sequence .*seq="C-u"/, 'C-u universal arg prefix')
has(/^info pending_sequence .*seq="C-u C-x v"/, 'C-u C-x v prefix')
has(/^info host_command kind=execute command="vc equal branch" source=key .* ok=1 /, 'C-u C-x v = executes vc equal branch')
has(/^info vc_request id=v\d+ op=vc ok=1 action=diff has_path=1 mode=head scope=branch has_commit=0 untracked=0 limit=0 timeout_ms=5000 source=key$/, 'equal branch request')
has(/^info vc_result id=v\d+ ok=1 action=diff status=ok files=4 file_count=4 .* hunks=3 hunk_count=3 .* scope=branch /, 'equal branch result excludes untracked')
has(/^info host_status text="VC: equal branch  4 files  hunk 1\/3 /, 'equal branch visible header')
has(/^info host_modeline surface=vc .* label="VC: equal branch\s+4 files\s+hunk 1\/3\s+lines \d+-\d+ of \d+"/, 'equal branch modeline label')
has(/^info vc_hunk action=select index=1 count=2 .*log_index=1 .*source=script$/, 'log hunk select commit row')
has(/^info vc_commit action=open ok=1 index=1 count=2 source=key$/, 'log second commit pick')
// Show HEAD commit patch hunk is already in the worktree: `a` asks to reverse.
has(/^info vc_apply id=v\d+ ok=1 action=apply status=already_applied applied=0 reverse=0 source=key$/, 'apply already-applied result')
has(/^info host_prompt active=1 kind=vc-apply-reverse .*event=open$/, 'reverse prompt opened')
has(/^info host_prompt_dialog_action active=1 kind=vc-apply-reverse action=cancel choice=no .*source=key$/, 'reverse prompt cancelled with n')
// Worktree hunk is already applied to disk, so `a` prompts then reverse-applies.
has(/^info vc_apply_request id=v\d+ op=vc ok=1 action=apply hunk=0 old_start=\d+ new_start=\d+ reverse=0 timeout_ms=5000 source=key$/, 'apply hunk request')
has(/^info host_prompt_dialog_action active=1 kind=vc-apply-reverse action=submit choice=yes .*source=key$/, 'reverse prompt confirmed with y')
has(/^info vc_apply_request id=v\d+ op=vc ok=1 action=apply hunk=0 old_start=\d+ new_start=\d+ reverse=1 timeout_ms=5000 source=prompt$/, 'reverse apply request')
has(/^info vc_apply id=v\d+ ok=1 action=apply status=ok applied=1 reverse=1 source=prompt$/, 'reverse apply success')
has(/^info host_yell source=prompt .* text="Reversed hunk"/, 'reversed hunk yell')
has(/^info vc_refresh action=diff has_path=1 mode=head limit=0 scope=worktree has_commit=0 source=apply$/, 'apply refresh equal')
has(/^info window_request id=w\d+ op=open-file .*"open_in":"split"/, 'o opens source in other pane')
// C-h B in VC: VC mode keys (<, >, a) are Mode rows, not Global rows.
{
  const dbLines = lines.filter(l => l.startsWith('info describe_bindings_line '))
  const idx = re => {
    const l = dbLines.find(x => re.test(x))
    const m = l && l.match(/index=(\d+) /)
    return m ? Number(m[1]) : -1
  }
  const mode = idx(/text="Mode"/)
  const glob = idx(/text="Global"/)
  const prev = idx(/text="< +vc previous commit /)
  const next = idx(/text="> +vc next commit /)
  const apply = idx(/text="a +vc apply hunk /)
  if (mode < 0 || glob < 0) fail('C-h B VC Mode/Global sections missing')
  if (!(mode < prev && prev < glob) || !(mode < next && next < glob) ||
      !(mode < apply && apply < glob))
    fail('VC mode keys not under Mode: mode=' + mode + ' prev=' + prev +
         ' next=' + next + ' apply=' + apply + ' global=' + glob)
  for (const l of dbLines) {
    if (/text="[<>] +vc (next|previous) commit /.test(l)) {
      const m = l.match(/index=(\d+) /)
      const k = m ? Number(m[1]) : -1
      if (!(mode < k && k < glob))
        fail('VC commit key outside Mode section: ' + k)
    }
  }
}
// Read-only VC service requests never mutate seq; persistent builtin open/close
// lifecycle may bump seq outside the vc request itself.
{
  let lastSeq = -1
  const pending = new Map()
  const lifecycle = new Set()
  let vcCount = 0
  const applyIdx = lines.findIndex(l => l.startsWith('info vc_apply_request '))
  const readLines = applyIdx >= 0 ? lines.slice(0, applyIdx) : lines
  for (const l of readLines) {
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
          fail('vc equal read-only request mutated seq: ' + sr[1] + ' ' + want + ' -> ' + sr[2])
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
  if (vcCount === 0) fail('missing vc requests')
}
console.log('  vc equal assertions PASS')
NODE

# PPM/log evidence: equal tree, hunk selection, older patch, branch views all
# draw ink and differ meaningfully (tabs removed: same VC hunk-0 state renders
# byte-identically across reopen, so compare distinct hunk/branch states); no
# raw diff/secret/subject/token leaks.
check_ppm_ink "$VC_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-14.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-20.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-23.ppm" 800 400 100
check_ppm_ink "$VC_STEPS/step-53.ppm" 800 400 100
if cmp -s "$VC_STEPS/step-05.ppm" "$VC_STEPS/step-14.ppm"; then
  echo "test: 144 vc equal hunk selection PPM identical" >&2
  exit 1
fi
if ! cmp -s "$VC_STEPS/step-05.ppm" "$VC_STEPS/step-20.ppm"; then
  echo "test: 144 vc equal hunk-0 reopen PPM changed without state change" >&2
  exit 1
fi
if cmp -s "$VC_STEPS/step-20.ppm" "$VC_STEPS/step-23.ppm"; then
  echo "test: 144 vc equal commit patch PPM unchanged on <" >&2
  exit 1
fi
if cmp -s "$VC_STEPS/step-05.ppm" "$VC_STEPS/step-53.ppm"; then
  echo "test: 144 vc equal worktree/branch PPM identical" >&2
  exit 1
fi

for f in "$VC_DIR"/*.out "$VC_DIR"/*.err "$VC_DIR"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$VC_SECRET" "$f"; then
    echo "test: 144 vc equal raw diff line leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_COMMIT_SECRET" "$f"; then
    echo "test: 144 vc equal commit subject leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_REMOTE_SECRET" "$f" || grep -Fq "https://user:" "$f"; then
    echo "test: 144 vc equal remote credential leaked into $f" >&2
    exit 1
  fi
  if grep -Fq "$VC_TOKEN_VALUE" "$f"; then
    echo "test: 144 vc equal capability token leaked into $f" >&2
    exit 1
  fi
done
if grep -Fq "$VC_TOKEN_VALUE" "$VC_DIR"/*.ppm "$VC_STEPS"/step-*.ppm 2>/dev/null; then
  echo "test: 144 vc equal token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS vc equal full-tree/branch/commit navigation (todo 103)"
