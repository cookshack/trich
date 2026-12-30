#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 154. Todo 106 per-buffer current directory in the native host:
#   - Dir buffer current dir = listed directory; C-x C-f prompt displays,
#     completes and opens relative files there; open-dir prompt resolves
#     relative directories there;
#   - editable file buffer current dir = parent; C-x C-f/save-as default to
#     that parent and save-as resolves/saves relative target there;
#   - split panes with different current dirs resolve independently;
#   - switching/burying preserves each buffer's current dir;
#   - Dir buffers in two git repos: vc status/C-x v v git status, C-x v =
#     equal, vc log and
#     vc info target the active Dir repository, not startup --work;
#   - Assist Dir footer and additive current_dir logs/script hook agree;
#   - PPM evidence and token/path non-leak.

WD="$TMP/buffer-cwd"
WD_RUNTIME="$WD/runtime"
WD_WORK="$WD/work"
WD_REPO_B="$WD/repoB"
WD_SOCK="$WD_RUNTIME/context.sock"
WD_TOKEN="$WD_RUNTIME/token"
WD_STEPS="$WD/steps"
WD_SECRET="BUFFER_CWD_SECRET_106a9"
mkdir -p "$WD_RUNTIME" "$WD_WORK/sub/child" "$WD_WORK/other" "$WD_REPO_B" "$WD_STEPS"
chmod 700 "$WD_RUNTIME"

printf 'root file\n' >"$WD_WORK/root.txt"
printf 'relative file\n' >"$WD_WORK/sub/rel.txt"
printf 'inner file\n' >"$WD_WORK/sub/child/inner.txt"
printf 'other file\n' >"$WD_WORK/other/b.txt"

if ! command -v git >/dev/null 2>&1; then
  echo "test: 154 buffer-cwd requires git" >&2
  exit 1
fi
# Startup --work repo (repoA): one changed tracked file.
git -C "$WD_WORK" init -q -b main
git -C "$WD_WORK" config user.name "Buffer CWD Test"
git -C "$WD_WORK" config user.email "buffer-cwd@example.test"
git -C "$WD_WORK" add root.txt sub/rel.txt sub/child/inner.txt other/b.txt
git -C "$WD_WORK" commit -q -m "repoA commit"
printf 'root changed in repoA\n' >"$WD_WORK/root.txt"
# Active Dir repo (repoB): two changed files and two commits.
git -C "$WD_REPO_B" init -q -b main
git -C "$WD_REPO_B" config user.name "Buffer CWD Test"
git -C "$WD_REPO_B" config user.email "buffer-cwd@example.test"
printf 'b one\n' >"$WD_REPO_B/b.txt"
printf 'c one\n' >"$WD_REPO_B/c.txt"
git -C "$WD_REPO_B" add b.txt c.txt
git -C "$WD_REPO_B" commit -q -m "repoB commit 1"
printf 'b two\n' >"$WD_REPO_B/b.txt"
git -C "$WD_REPO_B" commit -q -am "repoB commit 2"
printf 'b two changed\n' >"$WD_REPO_B/b.txt"
printf 'c two changed\n' >"$WD_REPO_B/c.txt"
git -C "$WD_REPO_B" remote add origin "https://user:${WD_SECRET}@example.com/repo.git"

"$GO_WRAPPER" --service socket --runtime-dir "$WD_RUNTIME" \
  --work "$WD_WORK" --context-id ctx-host-buffer-cwd --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$WD/svc.out" 2>"$WD/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$WD_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 154 buffer-cwd service exited early" >&2
    cat "$WD/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$WD_SOCK" ] || {
  echo "test: 154 buffer-cwd socket did not appear" >&2
  cat "$WD/svc.err" >&2 || true
  exit 1
}
WD_TOKEN_VALUE=$(cat "$WD_TOKEN")

cat >"$WD/script.txt" <<SCRIPT
open-dir sub
current-dir
key C-x C-f
text rel
key Tab
key Enter
current-dir
key C-x C-f
key Escape
command run save as
keys C-a C-k
text saved.txt
key Enter
current-dir
open-file ../other/b.txt 1 1 split horizontal
current-dir
key C-x C-f
text new2.txt
key Enter
current-dir
command run pane next
current-dir
key C-x C-f
text new1.txt
key Enter
assist on
assist status
bury
focus $WD_WORK/sub/saved.txt
current-dir
assist status
focus ../other/b.txt
current-dir
key C-x C-d
text ../../repoB
key Enter
current-dir
open-dir .
current-dir
vc run status
vc wait 5000
vc status
key C-x v q
open-dir ../repoB
current-dir
vc run info
vc wait 5000
vc status
key C-x v q
vc run status
vc wait 5000
vc status
key C-x v q
open-dir ../repoB
current-dir
key C-x v v
shell-wait 5000
key q
key C-x v =
vc wait 5000
vc status
key C-x v q
key C-x v L
vc wait 5000
vc status
key C-x v q
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$WD_SOCK" --token-file "$WD_TOKEN" --role edit \
  --work "$WD_WORK" --exit-after-ready --script "$WD/script.txt" \
  --ppm-step-dir "$WD_STEPS" --ppm "$WD/buffer-cwd.ppm" \
  --width 800 --height 400 >"$WD/run.out" 2>"$WD/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 154 buffer-cwd host exited $rc" >&2
  cat "$WD/run.out" "$WD/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$WD/run.err" || {
  echo "test: 154 buffer-cwd host missing ready stage" >&2
  cat "$WD/run.err" >&2 || true
  exit 1
}
bad=$(grep 'script_step .*response_ok=0' "$WD/run.out" || true)
if [ -n "$bad" ]; then
  echo "test: 154 buffer-cwd host rejected a script action" >&2
  printf '%s\n' "$bad" >&2
  exit 1
fi
grep -q '^info host_current_dir' "$WD/run.out" || {
  echo "test: 154 current-dir script/log hook missing" >&2
  exit 1
}

[ -f "$WD_WORK/sub/saved.txt" ] || {
  echo "test: 154 relative save-as did not write sub/saved.txt" >&2
  exit 1
}
[ ! -e "$WD_WORK/saved.txt" ] || {
  echo "test: 154 save-as wrote workspace root instead of parent" >&2
  exit 1
}
[ -f "$WD_WORK/other/new2.txt" ] || {
  echo "test: 154 split pane 2 relative open-file create missing other/new2.txt" >&2
  exit 1
}
[ -f "$WD_WORK/sub/new1.txt" ] || {
  echo "test: 154 split pane 1 relative open-file create missing sub/new1.txt" >&2
  exit 1
}

WD_TOKEN_VALUE="$WD_TOKEN_VALUE" WD_SECRET="$WD_SECRET" WD_WORK="$WD_WORK" WD_REPO_B="$WD_REPO_B" node - "$WD/run.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const work = process.env.WD_WORK
const repoB = process.env.WD_REPO_B
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
function fail(m) { console.error('test: 154 buffer-cwd ' + m); process.exit(1) }
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing: ' + re) }
function count(re) { return lines.filter(l => re.test(l)).length }
const steps = lines.filter(l => l.startsWith('info script_step '))
if (steps.length < 30) fail('script steps too low: ' + steps.length)

// Dir sub current dir drives completion/open and open-dir prompt.
has(new RegExp('host_current_dir kind=open-file .*current_dir="' + esc(work + '/sub') + '".*event=open'), 'open-file prompt current dir log')
has(/host_prompt_suggest kind=open-file text="rel".*dir="\." partial="rel" count=1 .*candidates="rel\.txt"/, 'subdir completion suggestion')
has(/host_prompt_result kind=open-file action=submit path="rel\.txt" ok=1 response_ok=1/, 'relative open-file open result')
has(/info script_step .* active_kind=editable active_title="rel\.txt"/, 'relative open opened rel.txt from sub cwd')
has(new RegExp('host_current_dir kind=open-file .*current_dir="' + esc(work + '/sub') + '".*source=host event=edit'), 'editable parent prompt log')
has(/host_prompt_suggest kind=open-file text="" dir="\." partial="" count=2 .*candidates="child\/\|rel\.txt"/, 'editable parent suggestions')

// Editable file parent drives save-as default + relative target.
has(new RegExp('host_save_as_action action=open ok=1 view=view-\\d+ default="rel\\.txt" default_dir="' + esc(work + '/sub') + '"'), 'save-as parent default')
has(/host_prompt active=1 kind=save-as .*text="rel\.txt" event=open/, 'save-as prefilled basename')
has(new RegExp('host_prompt_result kind=save-as action=submit path="saved\\.txt" ok=1 response_ok=1 .*active_title="' + esc(work + '/sub/saved.txt') + '"'), 'save-as relative result')
has(new RegExp('info script_step .* active_kind=editable active_title="' + esc(work + '/sub/saved.txt') + '"'), 'save-as active relative title')

// Split panes resolve independently (other/new2 then sub/new1).
has(new RegExp('host_current_dir kind=open-file .*current_dir="' + esc(work + '/other') + '".*event=open'), 'split pane other prompt log')
has(/host_prompt_result kind=open-file action=submit path="new2\.txt" ok=1 response_ok=1/, 'other pane relative create')
has(/info script_step .* active_kind=editable active_title="new2\.txt"/, 'other pane created active title')
has(new RegExp('host_current_dir kind=open-file .*current_dir="' + esc(work + '/sub') + '".*event=open'), 'split pane sub prompt log')
has(/host_prompt_result kind=open-file action=submit path="new1\.txt" ok=1 response_ok=1/, 'sub pane relative create')
has(/info script_step .* active_kind=editable active_title="new1\.txt"/, 'sub pane created active title')

// Relative open-dir prompt from active current dir resolves there.
has(/host_prompt_result kind=open-dir action=submit path="\.\.\/\.\.\/repoB" ok=1 response_ok=1/, 'relative open-dir prompt result')
has(new RegExp('info script_step .* active_kind=listing active_title="Dir ' + esc(repoB) + '"'), 'relative open-dir opened repoB')
has(new RegExp('info host_current_dir kind=listing .*current_dir="' + esc(repoB) + '".*source=script'), 'Dir repoB current_dir log')

// Bury/focus switching preserves each buffer current dir.
has(new RegExp('info host_current_dir kind=editable .*current_dir="' + esc(work + '/sub') + '".*source=script event=script'), 'focus sub current_dir')
has(new RegExp('info host_current_dir kind=editable .*current_dir="' + esc(work + '/other') + '".*source=script event=script'), 'focus other current_dir')

// Assist Dir footer uses the same current-dir field (file parent sub length 3).
has(new RegExp('info host_assist .* surface=document .*dir_footer=1 .*dir_footer_scope=file dir_path_len=' + Buffer.byteLength(work + '/sub') + ' '), 'Assist file footer sub')
has(new RegExp('info host_assist .* surface=dir .*dir_footer=1 .*dir_footer_scope=listing dir_path_len=' + Buffer.byteLength(work + '/sub') + ' '), 'Assist Dir footer sub')

// Active Dir repoB drives vc status/info/equal/log, not startup repoA.
const vc = lines.filter(l => l.startsWith('info vc_result '))
const statuses = vc.filter(l => / action=status /.test(l))
const infos = vc.filter(l => / action=info /.test(l))
const diffs = vc.filter(l => / action=diff /.test(l) && / scope=worktree /.test(l))
const logs = vc.filter(l => / action=log /.test(l))
if (statuses.some(l => / file_count=4 /.test(l)))
  fail('vc status targeted startup repoA instead of active Dir repoB: ' + JSON.stringify(statuses.slice(0, 3)))
if (!statuses.some(l => / file_count=2 /.test(l)))
  fail('active Dir repoB vc status should see 2 changed files: ' + JSON.stringify(statuses))
if (!infos.some(l => / file_count=2 /.test(l)))
  fail('active Dir repoB vc info should see 2 changed files: ' + JSON.stringify(infos))
if (!diffs.some(l => / file_count=2 /.test(l)))
  fail('active Dir repoB vc equal worktree should see 2 changed files: ' + JSON.stringify(diffs))
if (!logs.some(l => / commit_count=2 /.test(l)))
  fail('active Dir repoB vc log should see 2 commits: ' + JSON.stringify(logs))
if (count(/^info script_step .* active_kind=builtin .*active_title="VC"/) < 3)
  fail('persistent VC builtin view not active for active Dir repoB queries')
has(/^info vc_shell action=vc_status ok=1 response_ok=1 code= source=key$/, 'C-x v v git status shell')
if (!lines.some(l => /^info service_output .*surface=shell command="git status" cwd=/.test(l) &&
    l.includes('cwd=' + repoB + ' ') && l.includes('status=exited exit=0')))
  fail('C-x v v git status did not run in active Dir repoB: ' +
       JSON.stringify(lines.filter(l => /git status|vc_shell action=vc_status/.test(l)).slice(-10)))

// No secret/token leakage in host/service logs or output.
const tok = process.env.WD_TOKEN_VALUE || ''
const secret = process.env.WD_SECRET || ''
for (const l of lines) {
  if (!l.startsWith('info ')) continue
  if (tok && l.includes(tok)) fail('token leaked into host log')
  if (secret && l.includes(secret)) fail('secret content leaked into host log')
}
console.log('  host per-buffer cwd prompt/save-as/split/bury/Assist/VC assertions PASS')
NODE
check_ppm_ink "$WD/buffer-cwd.ppm" 800 400 100
for st in 02 04 08 12 20; do
  [ -f "$WD_STEPS/step-$st.ppm" ] && check_ppm_ink "$WD_STEPS/step-$st.ppm" 800 400 50
done

# Stop service cleanly and verify cleanup/no token leak in service files.
cat >"$WD/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$WD_SOCK" --token-file "$WD_TOKEN" --role command \
  --session ses_wd_quit <"$WD/quit.jsonl" >"$WD/quit.out" 2>"$WD/quit.err"
set +e
wait "$SVC_PID"
qrc=$?
set -e
SVC_PID=""
[ "$qrc" -eq 0 ] || {
  echo "test: 154 buffer-cwd service quit rc=$qrc" >&2
  cat "$WD/quit.err" >&2 || true
  exit 1
}
[ ! -e "$WD_SOCK" ] && [ ! -e "$WD_TOKEN" ] || {
  echo "test: 154 buffer-cwd service cleanup incomplete" >&2
  exit 1
}
if [ -n "$WD_TOKEN_VALUE" ] &&
   grep -Fq "$WD_TOKEN_VALUE" "$WD"/*.out "$WD"/*.err "$WD_WORK"/* "$WD_WORK"/sub/* \
     "$WD_WORK"/other/* "$WD_REPO_B"/* 2>/dev/null; then
  echo "test: 154 buffer-cwd capability token leaked" >&2
  exit 1
fi
echo "test: PASS per-buffer current directory prompts/save-as/split/bury/Assist/VC under Weston"
