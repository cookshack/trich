#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 232. Bred VC parity: annotate, branch, show, stash, commit (incl. untracked
# add y/n confirmation), reset confirm, pull, log universal range.

D="$TMP/vc-bred"
RT="$D/runtime"
WORK="$D/work"
SOCK="$RT/context.sock"
mkdir -p "$RT" "$WORK" "$D/steps" "$D/helperbin"
# Deterministic PATH stand-in for Bred's git-pull-with-name helper (C-x v u).
echo '#!/bin/sh' >"$D/helperbin/git-pull-with-name"
cat >>"$D/helperbin/git-pull-with-name" <<'HELPER'
printf 'called\n' >"$VC_PULL_TEST_MARK"
b=$(git rev-parse --abbrev-ref HEAD | tr -d '\n')
echo "BRANCH: $b"
if [ -z "$b" ] || [ "$b" = HEAD ]; then echo "Failed to get branch"; exit 1; fi
r=$(git for-each-ref --format='%(upstream:remotename)' "$(git symbolic-ref -q HEAD)")
echo "REMOTE: $r"
if [ -z "$r" ]; then echo "Failed to get remote"; exit 1; fi
echo "git pull $r $b"
git pull "$r" "$b"
HELPER
chmod +x "$D/helperbin/git-pull-with-name"
chmod 700 "$RT"

git -C "$WORK" init -q -b main
git -C "$WORK" config user.name "VC Bred Test"
git -C "$WORK" config user.email "vc-bred@example.test"
printf 'line one\nline two\nline three\n' >"$WORK/a.txt"
printf 'other\n' >"$WORK/b.txt"
printf 'commit file\n' >"$WORK/c.txt"
git -C "$WORK" add a.txt b.txt c.txt
git -C "$WORK" commit -q -m "initial commit"
printf 'line one\nline two changed\nline three\n' >"$WORK/a.txt"
git -C "$WORK" add a.txt
git -C "$WORK" commit -q -m "second commit"
printf 'line one\nline two changed again\nline three\n' >"$WORK/a.txt"

cat >"$D/profile.json" <<JSON
{"schema":"trich-init/v1","profile":"VCBred","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$D/profile.json"

PATH="$D/helperbin:$PATH" VC_PULL_TEST_MARK="$D/pull-helper-called" \
"$GO_WRAPPER" --service socket --runtime-dir "$RT" \
  --work "$WORK" --context-id ctx-vc-bred --role command \
  --profile-config "$D/profile.json" \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
trap 'kill -TERM "$SVC_PID" 2>/dev/null || true; cleanup' EXIT INT TERM
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then cat "$D/svc.err" >&2; exit 1; fi
  sleep 0.02; i=$((i + 1))
done
[ -S "$SOCK" ] || { cat "$D/svc.err" >&2; exit 1; }

run_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$D/steps-$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout -k 2 45 "$BIN" \
    --socket "$SOCK" --token-file "$RT/token" --role edit \
    --work "$WORK" --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$D/steps-$name" --ppm "$D/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$D/$name.out" 2>"$D/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 234 host $name exited $rc" >&2
    tail -60 "$D/$name.out" >&2 || true
    cat "$D/$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$D/$name.err" || { cat "$D/$name.err" >&2; exit 1; }
  if grep -q 'response_ok=0' "$D/$name.out"; then
    echo "test: 234 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$D/$name.out" >&2 || true
    exit 1
  fi
}

# ---- annotate / branch / show / stash / log range -------------------------
cat >"$D/local.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-x
key v
key g
vc wait 5000
vc status
key Down
key e
vc wait 5000
vc status
open-file a.txt 1 1
key C-x
key v
key g
vc wait 5000
key =
vc wait 5000
vc status
open-file a.txt 1 1
key C-x
key v
key b
vc wait 5000
vc status
key +
text topic
key Enter
shell-wait 5000
open-file a.txt 1 1
key C-x
key v
key b
vc wait 5000
key m
key s
shell-wait 5000
open-file a.txt 1 1
key C-x
key v
key b
vc wait 5000
key u
shell-wait 5000
open-file a.txt 1 1
key C-x
key v
key m
shell-wait 5000
key C-x
key v
key i
vc wait 5000
vc status
key C-x
key v
key w
shell-wait 5000
key C-x
key v
key e
vc wait 5000
vc status
key Enter
vc wait 5000
vc status
key C-x
key v
key e
vc wait 5000
key a
shell-wait 5000
key C-x
key v
key e
vc wait 5000
key d
shell-wait 5000
key C-x
key v
key e
vc wait 5000
vc status
key C-x
key v
key w
shell-wait 5000
key C-x
key v
key o
shell-wait 5000
open-file a.txt 1 1
key C-u
key C-x
key v
key L
vc wait 5000
vc status
SCRIPT
run_host local "$D/local.txt"

node - "$D/local.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 234 local ' + m); process.exit(1) }
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
has(/^info vc_result .* ok=1 action=annotate status=ok .* lines=\d+ line_count=\d+/, 'annotate result')
has(/^info vc_cursor action=down line=\d+ line_count=\d+ source=key$/, 'annotate line cursor')
has(/^info vc_open_source ok=1 action=open-file kind=annotate /, 'annotate open source')
has(/^info vc_result .* ok=1 action=show .* line_count=\d+ hunks=\d+/, 'annotate show commit')
has(/^info vc_result .* ok=1 action=branch status=ok .* lines=\d+ line_count=\d+/, 'branch result')
has(/^info vc_shell action=vc_branch_switch .* response_ok=1/, 'branch switch')
has(/^info vc_shell action=vc_branch_update .* response_ok=1/, 'branch update')
has(/^info vc_shell action=vc_main .* response_ok=1/, 'vc main')
has(/^info vc_result .* ok=1 action=show .* commit_short=/, 'vc show head')
has(/^info vc_shell action=vc_stash .* response_ok=1/, 'vc stash all')
has(/^info vc_result .* ok=1 action=stash status=ok .* lines=\d+ line_count=\d+/, 'stash list')
has(/^info vc_shell action=vc_stash_apply .* response_ok=1/, 'stash apply selected')
has(/^info vc_shell action=vc_stash_drop .* response_ok=1/, 'stash drop selected')
has(/^info vc_shell action=vc_stash_pop .* response_ok=1/, 'stash pop')
has(/^info host_modeline surface=vc .* label="VC: annotate /, 'annotate modeline label')
has(/^info host_modeline surface=vc .* label="VC: branch /, 'branch modeline label')
has(/^info host_modeline surface=vc .* label="VC: stash /, 'stash modeline label')
has(/^info host_modeline surface=vc .* label="VC: show /, 'show modeline label')
has(/^info vc_request .* action=log .* has_range=1 /, 'log universal range')
has(/^info vc_request .* action=log .* has_range=1 .* source=key$/, 'C-u C-x v L request')
NODE
[ "$(git -C "$WORK" branch --show-current)" = "main" ] || {
  echo "test: 234 current branch not main: $(git -C "$WORK" branch --show-current)" >&2; exit 1; }
[ "$(git -C "$WORK" stash list | wc -l)" -eq 0 ] || {
  echo "test: 234 stash not empty" >&2; git -C "$WORK" stash list >&2; exit 1; }

# ---- commit success (no untracked files; no confirm prompt) ---------------
cat >"$D/commit.txt" <<'SCRIPT'
open-file c.txt 1 1
key End
text brewed commit change
key C-x
key C-s
key C-x
key v
key c
text brewed commit
key Enter
shell-wait 5000
SCRIPT
run_host commit "$D/commit.txt"
node - "$D/commit.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 234 commit ' + m); process.exit(1) }
if (!lines.some(l => /^info vc_commit_prompt active=1 source=key/.test(l)))
  fail('commit prompt missing')
if (!lines.some(l => /^info vc_commit_check_request .* ok=1 action=status /.test(l)))
  fail('commit preflight request missing')
if (!lines.some(l => /^info vc_commit_check ok=1 action=status untracked=0 shown=0 /.test(l)))
  fail('commit preflight no-untracked result missing')
if (lines.some(l => /vc-commit-add-confirm/.test(l)))
  fail('commit with no untracked files opened confirm prompt')
if (!lines.some(l => /^info vc_shell action=vc_commit .* response_ok=1/.test(l)))
  fail('commit shell missing')
if (!lines.some(l => /^info host_prompt active=1 kind=vc-commit .* event=submit/.test(l)))
  fail('commit prompt submit missing')
NODE
[ "$(git -C "$WORK" log --format=%s -1)" = "brewed commit" ] || {
  echo "test: 234 commit subject missing" >&2; git -C "$WORK" log --oneline -3 >&2; exit 1; }

# ---- commit untracked confirmation: n/Escape cancel with no mutation ------
printf 'untracked\n' >"$WORK/untracked.txt"
printf 'ignored\n' >"$WORK/ignored.log"
printf 'ignored.log\n' >>"$WORK/.git/info/exclude"
printf 'disk change\n' >>"$WORK/c.txt"
BEFORE=$(git -C "$WORK" rev-parse HEAD)
cat >"$D/confirm-cancel.txt" <<'SCRIPT'
open-file c.txt 1 1
key C-x
key v
key c
text should cancel
key Enter
vc wait 5000
key n
key C-x
key v
key c
text should cancel too
key Enter
vc wait 5000
key Escape
SCRIPT
run_host confirm-cancel "$D/confirm-cancel.txt"
node - "$D/confirm-cancel.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 234 cancel ' + m); process.exit(1) }
function count(re) { return lines.filter(l => re.test(l)).length }
if (count(/^info vc_commit_check ok=1 action=status untracked=1 shown=1 /) !== 2)
  fail('two untracked preflight results missing')
if (count(/^info host_prompt active=1 kind=vc-commit-add-confirm .*event=open$/) !== 2)
  fail('two confirm prompts missing')
if (count(/^info host_prompt_dialog_list active=1 kind=vc-commit-add-confirm items=1 shown=1 list_lines=1/) !== 2)
  fail('confirm list rows missing')
if (count(/^info vc_commit_add action=cancel choice=no files=1 .*no_mutation=1/) !== 2)
  fail('two cancel actions missing')
if (lines.some(l => /^info vc_shell action=vc_commit/.test(l)))
  fail('cancel ran commit shell')
NODE
AFTER=$(git -C "$WORK" rev-parse HEAD)
[ "$BEFORE" = "$AFTER" ] || {
  echo "test: 234 cancel mutated HEAD" >&2; exit 1; }
[ -z "$(git -C "$WORK" diff --cached --name-only)" ] || {
  echo "test: 234 cancel staged files" >&2; git -C "$WORK" diff --cached --name-only >&2; exit 1; }
[ -f "$WORK/untracked.txt" ] || { echo "test: 234 cancel removed untracked file" >&2; exit 1; }

# ---- commit untracked confirmation: y adds listed files and commits ------
printf 'with space\n' >"$WORK/with space.txt"
cat >"$D/confirm-yes.txt" <<'SCRIPT'
open-file c.txt 1 1
key C-x
key v
key c
text with untracked
key Enter
vc wait 5000
key y
shell-wait 5000
SCRIPT
run_host confirm-yes "$D/confirm-yes.txt"
node - "$D/confirm-yes.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 234 confirm-yes ' + m); process.exit(1) }
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc) }
has(/^info vc_commit_check ok=1 action=status untracked=2 shown=2 truncated=0 /, 'untracked preflight 2 files')
has(/^info host_prompt_dialog_list active=1 kind=vc-commit-add-confirm items=2 shown=2 list_lines=2/, 'confirm list two rows')
has(/^info vc_commit_add action=submit choice=yes files=2 source=prompt$/, 'confirm yes log')
has(/^info vc_shell action=vc_commit .* response_ok=1/, 'commit shell after confirm')
has(/^info service_output .*surface=shell command="ROOT=.*xargs -0 git add --.*status=exited exit=0 /, 'commit output ok')
NODE
[ "$(git -C "$WORK" log --format=%s -1)" = "with untracked" ] || {
  echo "test: 234 confirm-yes commit subject missing" >&2; git -C "$WORK" log --oneline -3 >&2; exit 1; }
COMMITTED=$(git -C "$WORK" show --name-only --format= HEAD | sort)
printf 'c.txt\nuntracked.txt\nwith space.txt\n' | sort >"$D/expected-files.txt"
[ "$COMMITTED" = "$(cat "$D/expected-files.txt")" ] || {
  echo "test: 234 confirm-yes committed wrong files: $COMMITTED" >&2; exit 1; }
if git -C "$WORK" ls-files --error-unmatch ignored.log >/dev/null 2>&1; then
  echo "test: 234 confirm-yes added ignored file" >&2; exit 1; fi
[ -f "$WORK/ignored.log" ] || { echo "test: 234 confirm-yes removed ignored file" >&2; exit 1; }
[ -z "$(git -C "$WORK" status --porcelain)" ] || {
  echo "test: 234 confirm-yes left working tree dirty" >&2; git -C "$WORK" status --porcelain >&2; exit 1; }
rm -f "$WORK/with space.txt" "$WORK/ignored.log"

# ---- reset confirm --------------------------------------------------------
cat >"$D/reset.txt" <<'SCRIPT'
open-file c.txt 1 1
key C-x
key v
key r
key y
shell-wait 5000
SCRIPT
run_host reset "$D/reset.txt"
node - "$D/reset.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 234 reset ' + m); process.exit(1) }
if (!lines.some(l => /^info vc_reset_prompt active=1 source=key/.test(l)))
  fail('reset prompt missing')
if (!lines.some(l => /^info vc_shell action=vc_reset .* response_ok=1/.test(l)))
  fail('reset shell missing')
NODE
[ "$(git -C "$WORK" log --format=%s -1)" = "brewed commit" ] || {
  echo "test: 234 reset did not return to brewed commit" >&2; git -C "$WORK" log --oneline -3 >&2; exit 1; }
git -C "$WORK" checkout -q -- . 2>/dev/null || true

# ---- pull from local origin ----------------------------------------------
git init -q --bare -b main "$D/origin.git"
git -C "$WORK" remote add origin "$D/origin.git"
git -C "$WORK" push -q -u origin main
git clone -q "$D/origin.git" "$D/peer"
git -C "$D/peer" config user.name "Peer"
git -C "$D/peer" config user.email "peer@example.test"
printf 'remote line\n' >"$D/peer/r.txt"
git -C "$D/peer" add r.txt
git -C "$D/peer" commit -q -m "remote change"
git -C "$D/peer" push -q origin main
cat >"$D/pull.txt" <<'SCRIPT'
open-file b.txt 1 1
key C-x
key v
key u
shell-wait 5000
SCRIPT
run_host pull "$D/pull.txt"
grep -q '^info vc_shell action=vc_pull .* response_ok=1' "$D/pull.out" || {
  echo "test: 234 vc pull request missing" >&2; exit 1; }
[ -f "$D/pull-helper-called" ] || {
  echo "test: 234 vc pull did not run git-pull-with-name helper" >&2; exit 1; }
[ "$(git -C "$WORK" log --format=%s -1)" = "remote change" ] || {
  echo "test: 234 vc pull did not fast-forward" >&2; git -C "$WORK" log --oneline -3 >&2; exit 1; }

echo "test: PASS vc bred local parity"
