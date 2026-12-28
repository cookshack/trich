#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 140. Assist sidebar VC/Git branch context + bottom Dir footer (todo 040):
#   cached async 039 vc info snapshot (no host git/synchronous subprocess),
#   branch/head/dirty/detached/unborn/non-git/not-loaded states, focus/repo
#   switch updates, explicit refresh + save-induced dirty update, VC viewer
#   info/status/log result mirroring, branch/head row clickable vc-status/
#   vc-log actions, cursor/hover consistency, bottom Dir footer across
#   editable/Dir/Code/Man/special modes with listing/file/workspace/cwd
#   scopes, bounded path display, small-window scroll reachability and
#   footer/VC pointer hit-testing, PPM/log evidence, bounded safe logs and
#   token/remote-URL/branch/buffer-content non-leak.

# Short temp dir keeps multi-segment Dir footer links inside the Bred-parity
# inset text column budget (outer 0.5rem + body 0.25rem padding).
A_DIR="$TMP/av"
A_RUNTIME="$A_DIR/runtime"
A_WORK="$A_DIR/work"
A_BIN="$A_DIR/bin"
A_SOCK="$A_RUNTIME/context.sock"
A_TOKEN="$A_RUNTIME/token"
A_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
A_CFG="$A_DIR/profile.json"
A_SECRET="ASSIST_VC_SECRET_CONTENT_44b9e7"
A_BRANCH_MARKER="feature-assist-branch-secret-77a1"
A_REMOTE_SECRET="ASSIST_VC_REMOTE_TOKEN_2f9d"
A_EDIT_MARKER="X_EDIT_DIRTY_MARKER_c31f"
A_NESTED_MARKER="NESTEDBRANCHMARKERSECRET_"
A_NESTED_BRANCH="${A_NESTED_MARKER}$(printf '%0120d' 0 | tr '0' 'x')"
mkdir -p "$A_RUNTIME" "$A_WORK" "$A_BIN" "$A_DIR/steps-main" \
  "$A_DIR/steps-refresh" "$A_DIR/steps-small" "$A_DIR/steps-pointer"
chmod 700 "$A_RUNTIME"

if ! command -v git >/dev/null 2>&1; then
  echo "test: 140 assist vc requires git" >&2
  exit 1
fi

# Non-git work root with nested repositories to exercise focus/repo switching
# inside one service, plus detached/unborn/non-repo targets.
mkdir -p "$A_WORK/main/sub" "$A_WORK/nested" "$A_WORK/detached" \
  "$A_WORK/unborn" "$A_WORK/plain"
printf 'root file\n' >"$A_WORK/root.txt"
printf 'plain content\n' >"$A_WORK/plain/file.txt"
for spec in main nested detached; do
  case "$spec" in
    main) branch="$A_BRANCH_MARKER" ;;
    nested) branch="$A_NESTED_BRANCH" ;;
    detached) branch="detached-temp" ;;
  esac
  git -C "$A_WORK/$spec" init -q -b "$branch"
  git -C "$A_WORK/$spec" config user.name "Assist VC Test"
  git -C "$A_WORK/$spec" config user.email "assist-vc@example.test"
done
printf 'clean line one\nclean line two %s\n' "$A_SECRET" >"$A_WORK/main/clean.txt"
printf 'clean child\n' >"$A_WORK/main/sub/child.txt"
git -C "$A_WORK/main" add clean.txt sub/child.txt
git -C "$A_WORK/main" commit -q -m "main clean baseline"
git -C "$A_WORK/main" remote add origin "https://user:${A_REMOTE_SECRET}@example.com/repo.git"
printf 'nested content\n' >"$A_WORK/nested/nested.txt"
git -C "$A_WORK/nested" add nested.txt
git -C "$A_WORK/nested" commit -q -m "nested baseline"
printf 'detached content\n' >"$A_WORK/detached/clean.txt"
git -C "$A_WORK/detached" add clean.txt
git -C "$A_WORK/detached" commit -q -m "detached baseline"
git -C "$A_WORK/detached" checkout -q --detach HEAD
# Tracked clean pages file in the main repo so the Pages section overflows a
# small window and pushes the bottom footer below the fold.
python3 - "$A_WORK/main/pages.txt" <<'PY'
import sys
lines = ["cover title\n"]
for i in range(1, 41):
    lines.append("\f\n")
    lines.append("page %02d body\n" % i)
open(sys.argv[1], "w").write("".join(lines))
PY
git -C "$A_WORK/main" add pages.txt
git -C "$A_WORK/main" commit -q -m "pages baseline"
git -C "$A_WORK/unborn" init -q -b unborn-branch
printf 'unborn untracked\n' >"$A_WORK/unborn/file.txt"
cp "$A_WORK/main/clean.txt" "$A_DIR/clean.orig"

cat >"$A_BIN/man" <<'MANSH'
#!/bin/sh
if [ "$1" = "-w" ]; then
  printf '/fake/man1/body.1.gz\n'
  exit 0
fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - sidebar man test page\n\nSYNOPSIS\n       body [OPTIONS]\n\nSECTION A\n       first section\n\nSECTION B\n       second section\n'
MANSH
chmod +x "$A_BIN/man"
cat >"$A_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"AssistVC","options":{},"commands":[],"bindings":[{"key":"C-c a","command":"assist"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$A_CFG"

PATH="$A_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$A_RUNTIME" --work "$A_WORK" \
  --context-id ctx-host-assist-vc --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$A_FIXTURE" \
  >"$A_DIR/svc.out" 2>"$A_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$A_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 140 service exited early" >&2
    cat "$A_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$A_SOCK" ] || {
  echo "test: 140 context socket did not appear" >&2
  cat "$A_DIR/svc.err" >&2 || true
  exit 1
}
A_TOKEN_VALUE=$(cat "$A_TOKEN")

run_a_host() {
  name=$1
  script=$2
  width=$3
  height=$4
  shift 4
  set +e
  TRICH_SECRET_TOKEN="$A_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
    PATH="$A_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$A_SOCK" --token-file "$A_TOKEN" --role edit --work "$A_WORK" \
    --no-syntax --exit-after-ready --profile-config "$A_CFG" \
    --script "$script" --ppm "$A_DIR/$name.ppm" \
    --width "$width" --height "$height" "$@" \
    >"$A_DIR/$name.out" 2>"$A_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 140 host $name exited $rc" >&2
    cat "$A_DIR/$name.out" "$A_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$A_DIR/$name.err" || {
    echo "test: 140 host $name missing ready stage" >&2
    cat "$A_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$A_DIR/$name.out"; then
    echo "test: 140 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$A_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Focus/repo switches + all modes + footer presence -----------------
cat >"$A_DIR/main.txt" <<SCRIPT
assist on
assist width 62
open-file $A_WORK/main/clean.txt 1 1
assist vc-wait 5000
assist status
assist sections
open-file $A_WORK/nested/nested.txt 1 1
assist vc-wait 5000
assist status
open-file $A_WORK/detached/clean.txt 1 1
assist vc-wait 5000
assist status
open-file $A_WORK/unborn/file.txt 1 1
assist vc-wait 5000
assist status
open-file $A_WORK/plain/file.txt 1 1
assist vc-wait 5000
assist status
open-dir $A_WORK/main
assist vc-wait 5000
assist status
assist sections
focus ses_main
assist vc-wait 5000
assist status
about open
assist vc-wait 5000
assist status
man open body 1
man wait 5000
assist vc-wait 5000
assist status
SCRIPT
run_a_host main "$A_DIR/main.txt" 800 400 \
  --ppm-step-dir "$A_DIR/steps-main"
A_MAIN_LEN=$(printf %s "$A_BRANCH_MARKER" | wc -c | tr -d ' ')
A_NESTED_LEN=128
A_UNBORN_LEN=$(printf %s unborn-branch | wc -c | tr -d ' ')
A_WORK="$A_WORK" node - "$A_DIR/main.out" "$A_MAIN_LEN" "$A_NESTED_LEN" "$A_UNBORN_LEN" <<'NODE'
const fs = require('fs')
const [ outFile, mainLen, nestedLen, unbornLen ] = process.argv.slice(2)
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 main ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
const sections = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
const vcEvents = lines.filter(l => l.startsWith('info host_assist_vc ')).map(fields)
if (statuses.length < 8) fail('missing mode status logs: ' + statuses.length)
const mode = (s) => statuses.find(f => f.mode === s)
const onLog = lines.find(l => l.startsWith('info host_assist ') && / source=script event=on /.test(l)) || ''
if (!/ visible=1 enabled=1 /.test(onLog)) fail('assist on log missing')
if (!/vc_state=(loading|not_loaded)/.test(onLog))
  fail('on log did not start loading: ' + onLog)
// Every mode status line must carry a pinned bottom footer with consistent
// content vs footer geometry; footer lines are not counted as content scroll.
for (const s of statuses) {
  const rows = Number(s.rows), ftRows = Number(s.footer_rows);
  const ftLines = Number(s.footer_lines), cTotal = Number(s.content_total);
  const cRows = Number(s.content_rows);
  if (s.dir_footer !== '1') fail('missing dir_footer in ' + JSON.stringify(s))
  if (s.total !== s.content_total)
    fail('total should be content line count: ' + JSON.stringify(s))
  if (s.footer_first_line !== s.content_total)
    fail('footer_first_line mismatch: ' + JSON.stringify(s))
  if (!(ftLines >= 2 && ftLines <= 3)) fail('footer_lines: ' + ftLines)
  if (!(ftRows >= 1 && ftRows <= ftLines && ftRows <= rows))
    fail('footer_rows out of bounds: ' + JSON.stringify(s))
  if (ftRows !== ftLines)
    fail('footer should fit in default window: ' + JSON.stringify(s))
  if (cRows !== rows - ftRows)
    fail('content_rows + footer_rows != rows: ' + JSON.stringify(s))
  if (Number(s.footer_first_row) !== cRows)
    fail('footer_first_row != content_rows: ' + JSON.stringify(s))
  if (!(Number(s.footer_y) > Number(s.y0) && Number(s.footer_y) <= Number(s.y1)))
    fail('footer_y not pinned inside pane: ' + JSON.stringify(s))
  if (Number(s.dir_footer_line) !== cTotal + ftLines - 1)
    fail('Dir footer not at combined footer bottom: ' + JSON.stringify(s))
  // Bred-parity spacing makes content taller than line slots, so scroll_max
  // is a row index bounded by the last content line (never the footer lines).
  if (!(Number(s.scroll_max) >= 0 &&
        Number(s.scroll_max) <= Math.max(0, cTotal - 1)))
    fail('scroll_max counts footer as content: ' + JSON.stringify(s))
  if (Number(s.dir_footer_len) <= 0 || Number(s.dir_footer_len) > 186)
    fail('Dir footer len out of bounds: ' + JSON.stringify(s))
  if (!(Number(s.footer_cells) >= 1 && Number(s.footer_dir_segments) >= 1))
    fail('footer link cell geometry missing: ' + JSON.stringify(s))
}
// Mode summary text / sections preserved from card 027.
if (!statuses.some(s => s.mode === 'text' && s.text === 'Assist Text: File'))
  fail('editable text changed')
if (!statuses.some(s => s.mode === 'dir' && s.sections === '4' &&
    s.text === 'Assist Dir: Directory, Listing, Marks, Code Sessions'))
  fail('Dir summary changed')
if (!statuses.some(s => s.mode === 'code' && s.sections === '5' &&
    s.text === 'Assist Code: Session, Code Sessions, Subagents, Subsessions, Pending'))
  fail('Code summary changed')
if (!statuses.some(s => s.mode === 'man' && s.sections === '2' &&
    s.text === 'Assist Man: Page, Sections'))
  fail('Man summary changed')
if (!statuses.some(s => s.mode === 'about' && s.text === 'Assist About: View'))
  fail('About special summary changed')
// Editable repo states: main branch clean + nested branch clean + detached +
// unborn + non-git fallback.
const repoStatuses = statuses.filter(s => s.mode === 'text')
const mainS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === mainLen && s.vc_head_len === '12' && s.vc_dirty === '0' && s.vc_detached === '0' && s.vc_no_head === '0')
if (!mainS) fail('main repo VC snapshot missing: ' + JSON.stringify(repoStatuses.map(s => [s.vc_state, s.vc_branch_len, s.vc_head_len, s.vc_dirty, s.dir_path_len])))
if (mainS.dir_footer_scope !== 'file' || mainS.dir_path_len !== String(W + 5))
  fail('main editable Dir footer scope/path: ' + JSON.stringify(mainS))
if (mainS.actions !== '3' || mainS.footer_cells !== '8' ||
    mainS.footer_dir_segments !== '5' || mainS.footer_dir_links !== '5')
  fail('main repo footer link cells wrong: ' + JSON.stringify(mainS))
const nestedS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === nestedLen && s.vc_head_len === '12' && s.vc_dirty === '0')
if (!nestedS) fail('nested repo branch snapshot missing')
if (nestedS.hash === mainS.hash) fail('main/nested content hash did not change')
if (nestedS.vc_fp === mainS.vc_fp) fail('main/nested VC fp did not change')
const detachedS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === '0' && s.vc_head_len === '12' && s.vc_detached === '1')
if (!detachedS) fail('detached snapshot missing')
const unbornS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === unbornLen && s.vc_head_len === '0' && s.vc_no_head === '1' && s.vc_dirty === '1')
if (!unbornS) fail('unborn snapshot missing')
const plainS = repoStatuses.find(s => s.dir_footer_scope === 'file' && s.dir_path_len === String(W + 6) && s.vc_state === 'not_repository')
if (!plainS) fail('non-git fallback snapshot missing')
if (plainS.vc_loaded !== '1' || plainS.vc_branch_len !== '0' || plainS.vc_head_len !== '0')
  fail('non-git fallback fields wrong: ' + JSON.stringify(plainS))
if (plainS.actions !== '1' || plainS.footer_cells !== '5' ||
    plainS.footer_dir_segments !== '5' || plainS.footer_dir_links !== '5')
  fail('non-git VC fallback row should be non-actionable (Dir only): ' +
       JSON.stringify(plainS))
// Focus changes sent coalesced async info requests per target/repo.
const reqs = vcEvents.filter(e => e.event === 'request')
const results = vcEvents.filter(e => e.event === 'result')
if (reqs.length < 6) fail('focus/repo requests missing: ' + reqs.length)
if (!results.some(e => e.ok === '0' && e.state === 'not_repository')) fail('not_repository result log missing')
if (!results.some(e => e.ok === '1' && e.state === 'ok' && e.detached === '1'))
  fail('detached result log missing')
if (!results.some(e => e.ok === '1' && e.no_head === '1' && e.dirty === '1'))
  fail('unborn result log missing')
// No branch/remote/content/secret text in assist logs.
for (const l of lines) {
  if (!l.startsWith('info host_assist')) continue
  if (l.includes('feature-assist-branch-secret-77a1') ||
      l.includes('NESTEDBRANCHMARKERSECRET_') || l.includes('unborn-branch'))
    fail('branch name leaked into log: ' + l)
  if (l.includes('https://user:') || l.includes('ASSIST_VC_REMOTE_TOKEN_2f9d'))
    fail('remote URL/secret leaked: ' + l)
  if (l.includes('ASSIST_VC_SECRET_CONTENT_44b9e7'))
    fail('buffer content leaked: ' + l)
}
// Dir listing footer uses listing path (main, scope listing) and repo VC.
const dirS = statuses.find(s => s.mode === 'dir')
if (dirS.vc_state !== 'ok' || dirS.vc_branch_len !== mainLen)
  fail('Dir listing repo VC missing: ' + JSON.stringify([dirS.vc_state, dirS.vc_branch_len]))
if (dirS.dir_footer_scope !== 'listing' || dirS.dir_path_len !== String(W + 5))
  fail('Dir footer listing scope/path: ' + JSON.stringify(dirS))
let lastDirStart = -1
for (let i = 0; i < sections.length; i++)
  if (sections[i].key === 'dir-counts') lastDirStart = i
if (lastDirStart < 0) fail('Dir dir-counts section missing')
const dslice = sections.slice(lastDirStart, lastDirStart + 4)
if (dslice.map(s => s.key).join(',') !== 'dir-counts,code-sessions,vc,dir')
  fail('Dir footer ordering wrong: ' + JSON.stringify(dslice.map(s => s.key)))
const dirSecVc = dslice[2], dirSecDir = dslice[3]
if (dirSecVc.rows !== '2' || dirSecVc.action_rows !== '2' ||
    dirSecDir.rows !== '1' || dirSecDir.action_rows !== '1')
  fail('Dir vc/dir section metadata wrong')
if (Number(dirSecVc.first_row_line) !==
      Number(dirS.dir_footer_line) - Number(dirS.footer_lines) + 1 ||
    Number(dirSecDir.first_row_line) !== Number(dirS.dir_footer_line))
  fail('Dir footer section line indices wrong')
// Code/About/Man footers use workspace scope and non-repo VC fallback.
for (const m of ['code', 'about', 'man']) {
  const s = mode(m)
  if (!s) fail(m + ' status missing')
  if (s.dir_footer_scope !== 'workspace')
    fail(m + ' footer scope expected workspace: ' + s.dir_footer_scope)
  if (s.vc_state !== 'not_repository')
    fail(m + ' VC fallback expected not_repository: ' + s.vc_state)
}
const lastKey = sections.length ? sections[sections.length - 1].key : ''
if (lastKey !== 'dir') fail('last footer section is not dir: ' + lastKey)
console.log('  Assist VC focus/repo/mode/Dir-footer/section-order assertions PASS')
NODE
for st in 04 08 12 16 20 26 28 30 32; do
  [ -f "$A_DIR/steps-main/step-$st.ppm" ] && \
    check_ppm_ink "$A_DIR/steps-main/step-$st.ppm" 800 400 50
done

# ---- 2. Refresh + dirty update through save, VC viewer interactions ------
cat >"$A_DIR/refresh.txt" <<SCRIPT
assist on
assist width 62
open-file $A_WORK/main/clean.txt 1 1
assist vc-wait 5000
assist status
assist sections
vc open info
vc wait 5000
vc status
key Escape
vc open status
vc wait 5000
vc status
key Escape
vc open log
vc wait 5000
vc status
key Escape
assist row vc 0
vc wait 5000
vc status
key Escape
assist refresh
assist vc-wait 5000
assist status
open-file $A_WORK/main/clean.txt 1 1
text $A_EDIT_MARKER
save
assist refresh
assist vc-wait 5000
assist status
theme light
assist status
key C-=
assist status
theme dark
key C--
assist status
SCRIPT
run_a_host refresh "$A_DIR/refresh.txt" 800 400 \
  --ppm-step-dir "$A_DIR/steps-refresh"
A_WORK="$A_WORK" node - "$A_DIR/refresh.out" <<'NODE'
const fs = require('fs')
const [ outFile ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 refresh ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 3) fail('missing refresh status logs: ' + statuses.length)
const before = statuses[0]
const afterRefresh = statuses.find(s => s.hash === before.hash)
if (!afterRefresh) fail('refresh status unchanged hash missing')
if (before.vc_state !== 'ok' || before.vc_dirty !== '0')
  fail('initial clean repo state wrong: ' + JSON.stringify(before))
const dirty = statuses[statuses.length - 1]
if (dirty.vc_state !== 'ok' || dirty.vc_dirty !== '1')
  fail('save+refresh did not update dirty state: ' + JSON.stringify(dirty))
if (dirty.vc_head_len !== '12' || dirty.vc_branch_len !== before.vc_branch_len)
  fail('dirty update lost branch/head')
if (dirty.vc_fp === before.vc_fp) fail('dirty update did not change VC fp')
if (dirty.hash === before.hash) fail('dirty update did not change content hash')
if (dirty.dir_footer !== '1' ||
    dirty.dir_footer_line !== String(Number(dirty.content_total) +
                                     Number(dirty.footer_lines) - 1))
  fail('dir footer missing after dirty refresh')
if (dirty.footer_rows !== dirty.footer_lines)
  fail('dirty refresh footer no longer pinned/fitting')
if (!statuses.some(s => s.theme === 'light' && s.vc_dirty === '1'))
  fail('light theme dirty VC status missing')
if (!statuses.some(s => s.theme === 'dark' && s.vc_dirty === '1'))
  fail('dark theme dirty VC status missing')
const viewer = lines.filter(l => l.startsWith('info host_assist_vc ') &&
  / event=viewer_result /.test(l)).map(fields)
if (viewer.length < 3) fail('VC viewer_result mirror logs missing: ' + viewer.length)
for (const act of ['info', 'status', 'log']) {
  if (!lines.some(l => l.startsWith('info vc_result ') &&
      new RegExp(' action=' + act + ' ').test(l)))
    fail('vc ' + act + ' viewer result missing')
}
if (!viewer.some(v => v.ok === '1' && v.loaded === '1' && v.state === 'ok' &&
    v.dirty === '0'))
  fail('viewer result did not preserve/mirror dirty=0')
if (!lines.some(l => l.startsWith('info host_assist_vc ') &&
    / event=request .* source=script$/.test(l)))
  fail('assist refresh request log missing')
if (!lines.some(l => l.startsWith('info host_assist ') &&
    / source=script event=refresh /.test(l)))
  fail('assist refresh event log missing')
if (!lines.some(l => l.startsWith('info host_assist_vc ') &&
    / event=result .* dirty=1 /.test(l)))
  fail('refresh result dirty=1 log missing')
if (!lines.some(l => /^info host_assist_action action=activate .* kind=vc-status section=vc row=0 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('branch row vc-status action log missing')
if (!lines.some(l => /^info host_assist_footer event=activate .*kind=vc-status.*section=vc row=0 .*target_len=0 target_fp=0 scope=vc result=opened ok=1 no_mutation=1/.test(l)))
  fail('branch footer link safe action log missing: ' + JSON.stringify(lines.filter(l => l.startsWith('info host_assist_footer')).slice(-8)))
if (!lines.some(l => /^info vc_request .* action=status .* source=assist$/.test(l)))
  fail('branch row did not request vc status')
for (const l of lines) {
  if (!l.startsWith('info host_assist')) continue
  if (l.includes('X_EDIT_DIRTY_MARKER_c31f')) fail('edit content leaked')
}
console.log('  Assist VC refresh/save-dirty/viewer-mirror/action assertions PASS')
NODE
# Compare the clean vs dirty status PPM steps (24 clean, 30 dirty).
if cmp -s "$A_DIR/steps-refresh/step-24.ppm" "$A_DIR/steps-refresh/step-30.ppm"; then
  echo "test: 140 dirty refresh PPM did not change" >&2
  exit 1
fi
for st in 04 24 30 32 34 37; do
  check_ppm_ink "$A_DIR/steps-refresh/step-$st.ppm" 800 400 50
done
# Restore the tracked file so the next run starts from a clean repo.
cp "$A_DIR/clean.orig" "$A_WORK/main/clean.txt"

# ---- 3. Small window scroll reachability + footer/VC pointer actions -----
cat >"$A_DIR/small.txt" <<SCRIPT
assist on
assist width 62
open-file $A_WORK/main/pages.txt 1 1
assist vc-wait 5000
assist status
assist sections
assist scroll bottom
assist footer
assist status
assist sections
SCRIPT
run_a_host small "$A_DIR/small.txt" 800 200 \
  --ppm-step-dir "$A_DIR/steps-small"
A_WORK="$A_WORK" node - "$A_DIR/small.out" "$A_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 small ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 2) fail('missing small status logs')
const topS = statuses[0]
const bottomS = statuses[1]
if (Number(topS.content_total) <= Number(topS.content_rows))
  fail('pages content did not overflow content area: ' +
       JSON.stringify([topS.content_total, topS.content_rows]))
if (Number(topS.footer_rows) < 1 ||
    Number(topS.footer_rows) + Number(topS.content_rows) !== Number(topS.rows))
  fail('pinned footer geometry wrong at top: ' + JSON.stringify(topS))
if (Number(topS.dir_footer_line) !==
      Number(topS.content_total) + Number(topS.footer_lines) - 1)
  fail('Dir footer not at combined footer bottom in small window')
if (bottomS.scroll === '0') fail('assist scroll bottom did not scroll content')
if (bottomS.scroll !== bottomS.scroll_max)
  fail('scroll bottom did not reach content scroll_max: ' +
       JSON.stringify([bottomS.scroll, bottomS.scroll_max]))
if (Number(bottomS.dir_footer_line) !==
      Number(bottomS.content_total) + Number(bottomS.footer_lines) - 1)
  fail('footer line index changed after scroll')
if (bottomS.footer_y !== topS.footer_y || bottomS.footer_rows !== topS.footer_rows ||
    bottomS.content_rows !== topS.content_rows || bottomS.dir_footer_line !== topS.dir_footer_line)
  fail('footer scrolled or moved with content: ' +
       JSON.stringify([topS.footer_y, bottomS.footer_y, topS.footer_rows, bottomS.footer_rows]))
if (!(Number(bottomS.scroll_max) >= 0 &&
      Number(bottomS.scroll_max) <=
        Math.max(0, Number(bottomS.content_total) - 1)))
  fail('small scroll_max includes footer lines')
if (bottomS.vc_state !== 'ok' || bottomS.dir_footer_scope !== 'file')
  fail('small window VC/footer state wrong')
if (bottomS.footer_cells !== '8' || bottomS.footer_dir_links !== '5' ||
    bottomS.footer_dir_segments !== '5')
  fail('small footer link cells wrong: ' + JSON.stringify(bottomS))
const vp = lines.filter(l => l.startsWith('info viewport ')).pop() || ''
const vpMatch = vp.match(/ scale=(\d+) .* line_h=(\d+)/)
if (!vpMatch) fail('viewport geometry missing')
const scale = Number(vpMatch[1])
let lastPages = -1, lastVc = -1, lastDir = -1
const secs = lines.filter(l => l.startsWith('info host_assist_section ')).map(fields)
for (let i = 0; i < secs.length; i++) {
  if (secs[i].key === 'pages') lastPages = i
  if (secs[i].key === 'vc') lastVc = i
  if (secs[i].key === 'dir') lastDir = i
}
if (!(lastPages >= 0 && lastVc > lastPages && lastDir > lastVc))
  fail('pages/vc/dir ordering wrong: ' + JSON.stringify([lastPages, lastVc, lastDir]))
const vcSec = secs[lastVc]
const dirSec = secs[lastDir]
if (vcSec.rows !== '2' || vcSec.action_rows !== '2' ||
    dirSec.rows !== '1' || dirSec.action_rows !== '1')
  fail('small footer section metadata wrong')
const vcLine = Number(vcSec.first_row_line)
const dirLine = Number(dirSec.first_row_line)
if (vcLine !== Number(bottomS.content_total) ||
    dirLine !== Number(bottomS.dir_footer_line))
  fail('footer section line indices wrong: ' + JSON.stringify([vcLine, dirLine]))
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell')).map(fields)
const vis = cells.filter(c => c.visible === '1')
const pick = (section, row, action, style) =>
  vis.find(c => c.section === section && c.row === String(row) &&
                c.action === action && (!style || c.style === style))
const iconCell = pick('vc', 0, 'vc-branch', 'branch-icon')
const branchCell = pick('vc', 0, 'vc-status', 'link')
const headCell = pick('vc', 1, 'vc-log', 'link')
const dirCell = vis.find(c => c.section === 'dir' && c.action === 'open-dir' &&
                              c.style === 'link' && c.target_len === String(W + 5))
if (!iconCell || !branchCell || !headCell || !dirCell)
  fail('footer link cell metadata missing: ' + JSON.stringify(vis))
const f = (n) => Number(n).toFixed(3)
const center = c => ({ x: (Number(c.x0) + Number(c.x1)) / 2, y: Number(c.y) })
const percol = (Number(iconCell.x1) - Number(iconCell.x0)) / Number(iconCell.cols)
const branchCenter = center(branchCell), iconCenter = center(iconCell)
const headCenter = center(headCell), dirCenter = center(dirCell)
const blankX = Number(iconCell.x0) + percol * 1.5
const blankY = Number(iconCell.y)
const borderY = (Number(bottomS.footer_y) + 0.1) / scale
fs.writeFileSync(Path.join(dir, 'small-pointer.txt'), [
  'assist on',
  'assist width 62',
  'open-file ' + process.env.A_WORK + '/main/pages.txt 1 1',
  'assist vc-wait 5000',
  'assist status',
  'pointer-move ' + f(dirCenter.x) + ' ' + f(dirCenter.y),
  'axis-source wheel',
  'axis vertical 1',
  'assist status',
  'cursor-probe ' + f(blankX) + ' ' + f(blankY),
  'click-at ' + f(blankX) + ' ' + f(blankY),
  'click-at ' + f(branchCenter.x) + ' ' + f(borderY),
  'cursor-probe ' + f(iconCenter.x) + ' ' + f(iconCenter.y),
  'click-at ' + f(iconCenter.x) + ' ' + f(iconCenter.y),
  'vc wait 5000',
  'vc status',
  'key Escape',
  'cursor-probe ' + f(branchCenter.x) + ' ' + f(branchCenter.y),
  'click-at ' + f(branchCenter.x) + ' ' + f(branchCenter.y),
  'vc wait 5000',
  'vc status',
  'key Escape',
  'cursor-probe ' + f(headCenter.x) + ' ' + f(headCenter.y),
  'click-at ' + f(headCenter.x) + ' ' + f(headCenter.y),
  'vc wait 5000',
  'vc status',
  'key Escape',
  'cursor-probe ' + f(dirCenter.x) + ' ' + f(dirCenter.y),
  'click-at ' + f(dirCenter.x) + ' ' + f(dirCenter.y),
  'assist status',
].join('\n') + '\n')
console.log('  small-window pinned-footer/scroll/link-cell assertions PASS')
NODE
run_a_host pointer "$A_DIR/small-pointer.txt" 800 200 \
  --ppm-step-dir "$A_DIR/steps-pointer"
A_WORK="$A_WORK" node - "$A_DIR/pointer.out" <<'NODE'
const fs = require('fs')
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 140 pointer ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const cursors = lines.filter(l => /^info host_cursor /.test(l))
if (!cursors.some(l => / kind=default .* source=probe /.test(l)))
  fail('default cursor over footer blank/space missing: ' + JSON.stringify(cursors))
if (cursors.filter(l => / kind=pointer .* source=probe /.test(l)).length < 4)
  fail('pointer cursor over all footer link cells missing: ' + JSON.stringify(cursors))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 3) fail('missing pointer run status logs: ' + statuses.length)
if (statuses[0].scroll !== '0') fail('pointer start scroll not zero')
if (!(Number(statuses[1].scroll) > 0 && statuses[1].scroll ===
      String(Number(statuses[1].scroll))))
  fail('wheel over footer did not scroll content: ' + JSON.stringify(statuses[1]))
if (statuses[1].footer_y !== statuses[0].footer_y ||
    statuses[1].footer_rows !== statuses[0].footer_rows)
  fail('wheel over footer moved pinned footer')
if (!lines.some(l => /^info host_assist_scroll action=down delta=1 .*moved=1.*source=axis$/.test(l)))
  fail('wheel-over-footer scroll log missing')
if (!(Number(statuses[0].content_total) > Number(statuses[0].content_rows)))
  fail('wheel test content not overflowing')
const blankClicks = lines.filter(l => /^info host_assist_footer event=click source=pointer.*kind=none.*cell=-1.*result=no_action ok=0 no_mutation=1 code=blank$/.test(l))
if (blankClicks.length < 2)
  fail('blank/border footer clicks consumed no-op logs missing: ' + blankClicks.length)
const firstNoAction = lines.findIndex(l => l.startsWith('info host_assist_footer event=click') && /result=no_action/.test(l))
const lastNoAction = lines.map((l, i) => l.startsWith('info host_assist_footer event=click') && /result=no_action/.test(l) ? i : -1).filter(i => i >= 0).pop()
const firstVcReq = lines.findIndex(l => l.startsWith('info vc_request '))
const firstOpenReq = lines.findIndex(l => /^info window_request .* op=open-dir /.test(l))
if (!(firstNoAction >= 0 && lastNoAction >= 0 &&
      (firstVcReq < 0 || lastNoAction < firstVcReq) &&
      (firstOpenReq < 0 || lastNoAction < firstOpenReq)))
  fail('blank/border footer click triggered an action')
if (!lines.some(l => /^info host_assist_footer event=click source=pointer kind=vc-branch .* result=hit ok=1 no_mutation=1/.test(l)) ||
    !lines.some(l => /^info host_assist_footer event=activate source=pointer kind=vc-branch section=vc row=0 .* target_len=0 target_fp=0 scope=vc result=opened ok=1 no_mutation=1/.test(l)))
  fail('branch icon vc-branch/info click logs missing')
if (!lines.some(l => /^info vc_request .* action=info .* source=assist$/.test(l)))
  fail('branch icon click did not request vc info')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=vc-branch section=vc row=0 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('branch icon action log missing')
if (!lines.some(l => /^info host_assist_footer event=activate source=pointer kind=vc-status section=vc row=0 .* target_len=0 target_fp=0 scope=vc result=opened ok=1 no_mutation=1/.test(l)))
  fail('VC branch pointer click status footer log missing')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=vc-status section=vc row=0 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('VC branch pointer click status log missing')
if (!lines.some(l => /^info vc_request .* action=status .* source=assist$/.test(l)))
  fail('branch pointer click did not request status')
if (!lines.some(l => /^info host_assist_footer event=activate source=pointer kind=vc-log section=vc row=1 .* target_len=0 target_fp=0 scope=vc result=opened ok=1 no_mutation=1/.test(l)))
  fail('VC head pointer click log action footer log missing')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=vc-log section=vc row=1 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('VC head pointer click log action missing')
if (!lines.some(l => /^info vc_request .* action=log .* source=assist$/.test(l)))
  fail('head pointer click did not request log')
if (!lines.some(l => /^info host_assist_footer event=click source=pointer kind=open-dir section=dir row=0 .* result=hit ok=1 no_mutation=1/.test(l)) ||
    !lines.some(l => new RegExp('^info host_assist_footer event=activate source=pointer kind=open-dir section=dir row=0 .* target_len=' + (W + 5) + ' target_fp=[0-9a-f]+ scope=file result=opened ok=1 no_mutation=1').test(l)))
  fail('Dir segment open-dir click safe logs missing: ' + JSON.stringify(lines.filter(l => l.startsWith('info host_assist_footer') || /op=open-dir/.test(l)).slice(-14)))
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=open-dir section=dir row=0 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('Dir segment open-dir action log missing')
if (!lines.some(l => l.includes('op=open-dir') && l.includes('fields="path":"' + work + '/main","replace":true')))
  fail('Dir segment click did not send open-dir request')
if (!statuses.some(s => s.surface === 'dir' && s.dir_footer_scope === 'listing' && s.dir_path_len === String(W + 5)))
  fail('Dir segment click did not open directory view')
if (lines.some(l => /^info window_request .* op=focus /.test(l)))
  fail('footer/VC/Dir assist click sent focus request')
console.log('  footer link cursors/wheel/blank/branch/head/dir click assertions PASS')
NODE
check_ppm_ink "$A_DIR/small.ppm" 800 200 20
for st in 02 04 06; do
  [ -f "$A_DIR/steps-pointer/step-$st.ppm" ] && \
    check_ppm_ink "$A_DIR/steps-pointer/step-$st.ppm" 800 200 20
done

# ---- 4. Multi-segment Dir links, non-git fallback, tiny clamp, home ~ -----
cat >"$A_DIR/dirlinks-probe.txt" <<SCRIPT
assist on
assist width 62
open-file $A_WORK/main/sub/child.txt 1 1
assist vc-wait 5000
assist refresh
assist vc-wait 5000
assist status
assist footer
SCRIPT
run_a_host dirlinks-probe "$A_DIR/dirlinks-probe.txt" 1000 400
A_WORK="$A_WORK" node - "$A_DIR/dirlinks-probe.out" "$A_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 dirlinks-probe ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (!statuses.length) fail('missing status log')
const s = statuses[0]
if (s.dir_footer_scope !== 'file' || s.dir_path_len !== String(W + 9) ||
    s.footer_dir_segments !== '6' || s.footer_dir_links !== '6' ||
    s.footer_cells !== '9' || s.actions !== '3')
  fail('multi-segment Dir footer metadata wrong: ' + JSON.stringify(s))
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell')).map(fields)
  .filter(c => c.visible === '1' && c.section === 'dir' && c.action === 'open-dir')
if (cells.length !== 6) fail('expected 6 visible Dir segment cells: ' + cells.length)
cells.sort((a, b) => Number(a.col) - Number(b.col))
const mainCell = cells.find(c => c.target_len === String(W + 5))
const subCell = cells.find(c => c.target_len === String(W + 9))
if (!mainCell || !subCell || mainCell.style !== 'link' || subCell.style !== 'link')
  fail('Dir segment target lengths/styles wrong: ' + JSON.stringify(cells))
const percol = (Number(mainCell.x1) - Number(mainCell.x0)) / Number(mainCell.cols)
const center = c => ({ x: (Number(c.x0) + Number(c.x1)) / 2, y: Number(c.y) })
const mainC = center(mainCell), subC = center(subCell)
const slash = { x: Number(mainCell.x1) + percol * 0.5, y: Number(mainCell.y) }
const f = n => Number(n).toFixed(3)
fs.writeFileSync(Path.join(dir, 'dirlinks.txt'), [
  'assist on',
  'assist width 62',
  'open-file ' + process.env.A_WORK + '/main/sub/child.txt 1 1',
  'assist vc-wait 5000',
  'assist refresh',
  'assist vc-wait 5000',
  'click-at ' + f(slash.x) + ' ' + f(slash.y),
  'assist status',
  'click-at ' + f(mainC.x) + ' ' + f(mainC.y),
  'assist status',
  'open-file ' + process.env.A_WORK + '/main/sub/child.txt 1 1',
  'assist vc-wait 5000',
  'assist refresh',
  'assist vc-wait 5000',
  'click-at ' + f(subC.x) + ' ' + f(subC.y),
  'assist status',
].join('\n') + '\n')
console.log('  multi-segment Dir link cell geometry PASS')
NODE
run_a_host dirlinks "$A_DIR/dirlinks.txt" 1000 400 \
  --ppm-step-dir "$A_DIR/steps-dirlinks"
A_WORK="$A_WORK" node - "$A_DIR/dirlinks.out" <<'NODE'
const fs = require('fs')
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 140 dirlinks ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 3) fail('missing dirlinks statuses: ' + statuses.length)
if (!lines.some(l => /^info host_assist_footer event=click source=pointer kind=none .* result=no_action ok=0 no_mutation=1 code=blank$/.test(l)))
  fail('slash separator blank click not consumed no-op')
const opens = lines.filter(l => /^info window_request .* op=open-dir /.test(l))
if (opens.length !== 2) fail('expected 2 open-dir requests, got ' + JSON.stringify(opens))
if (!opens.some(l => l.includes('fields="path":"' + work + '/main","replace":true')) ||
    !opens.some(l => l.includes('fields="path":"' + work + '/main/sub","replace":true')))
  fail('open-dir paths wrong: ' + JSON.stringify(opens))
if (!lines.some(l => new RegExp('^info host_assist_footer event=activate source=pointer kind=open-dir section=dir row=0 .* target_len=' + (W + 5) + ' target_fp=[0-9a-f]+ scope=file result=opened ok=1 no_mutation=1').test(l)) ||
    !lines.some(l => new RegExp('^info host_assist_footer event=activate source=pointer kind=open-dir section=dir row=0 .* target_len=' + (W + 9) + ' target_fp=[0-9a-f]+ scope=file result=opened ok=1 no_mutation=1').test(l)))
  fail('multi-segment open-dir activate logs missing')
if (lines.some(l => /^info vc_request /.test(l)))
  fail('Dir segment click triggered VC action')
if (!statuses.some(s => s.surface === 'dir' && s.dir_footer_scope === 'listing' && s.dir_path_len === String(W + 5)))
  fail('main segment did not open main directory')
if (!statuses.some(s => s.surface === 'dir' && s.dir_footer_scope === 'listing' && s.dir_path_len === String(W + 9)))
  fail('sub segment did not open main/sub directory')
if (lines.some(l => /^info window_request .* op=focus /.test(l)))
  fail('Dir segment click sent focus request')
console.log('  multi-segment Dir open-dir segment assertions PASS')
NODE
check_ppm_ink "$A_DIR/dirlinks.ppm" 1000 400 50

cat >"$A_DIR/fallback-probe.txt" <<SCRIPT
assist on
assist width 62
open-file $A_WORK/plain/file.txt 1 1
assist vc-wait 5000
assist refresh
assist vc-wait 5000
assist status
assist footer
SCRIPT
run_a_host fallback-probe "$A_DIR/fallback-probe.txt" 800 400
A_WORK="$A_WORK" node - "$A_DIR/fallback-probe.out" "$A_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 fallback-probe ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const s = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)[0]
if (!s) fail('missing status log')
if (s.vc_state !== 'not_repository' || s.footer_lines !== '2' ||
    s.actions !== '1' || s.footer_cells !== '5' ||
    s.dir_footer_scope !== 'file' || s.dir_path_len !== String(W + 6))
  fail('non-git fallback footer metadata wrong: ' + JSON.stringify(s))
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell')).map(fields)
  .filter(c => c.visible === '1' && c.section === 'dir')
if (cells.length !== 5 || !cells.every(c => c.action === 'open-dir'))
  fail('fallback Dir cells wrong: ' + JSON.stringify(cells))
cells.sort((a, b) => Number(a.col) - Number(b.col))
const targetCell = cells.find(c => c.target_len === String(W + 6))
if (!targetCell) fail('fallback Dir target cell missing: ' + JSON.stringify(cells))
const vp = lines.filter(l => l.startsWith('info viewport ')).pop() || ''
const vpm = vp.match(/ scale=(\d+) .* line_h=(\d+)/)
if (!vpm) fail('viewport geometry missing')
const scale = Number(vpm[1]), lineH = Number(vpm[2])
const percol = (Number(cells[0].x1) - Number(cells[0].x0)) / Number(cells[0].cols)
const bodyX = Number(cells[0].x0) - Number(cells[0].col) * percol
const vcY = (Number(s.footer_y) + 0.5 * lineH) / scale
const dirC = { x: (Number(targetCell.x0) + Number(targetCell.x1)) / 2, y: Number(targetCell.y) }
const f = n => Number(n).toFixed(3)
fs.writeFileSync(Path.join(dir, 'fallback.txt'), [
  'assist on',
  'assist width 62',
  'open-file ' + process.env.A_WORK + '/plain/file.txt 1 1',
  'assist vc-wait 5000',
  'assist refresh',
  'assist vc-wait 5000',
  'cursor-probe ' + f(bodyX + percol * 1.5) + ' ' + f(vcY),
  'click-at ' + f(bodyX + percol * 1.5) + ' ' + f(vcY),
  'click-at ' + f(dirC.x) + ' ' + f(dirC.y),
  'assist status',
].join('\n') + '\n')
console.log('  non-git fallback footer cells PASS')
NODE
run_a_host fallback "$A_DIR/fallback.txt" 800 400
A_WORK="$A_WORK" node - "$A_DIR/fallback.out" <<'NODE'
const fs = require('fs')
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 140 fallback ' + m); process.exit(1) }
if (!lines.some(l => /^info host_cursor kind=default .* source=probe /.test(l)))
  fail('VC fallback row should have default cursor')
if (!lines.some(l => /^info host_assist_footer event=click source=pointer kind=none section=vc row=0 .* result=no_action ok=0 no_mutation=1 code=blank$/.test(l)))
  fail('VC fallback click no-op log missing')
if (lines.some(l => /^info host_assist_footer event=activate .* kind=(vc-branch|vc-status|vc-log) /.test(l)))
  fail('VC fallback row should not be clickable')
if (lines.some(l => /^info vc_request /.test(l)))
  fail('VC fallback click sent vc request')
if (!lines.some(l => new RegExp('^info host_assist_footer event=activate source=pointer kind=open-dir section=dir row=0 .* target_len=' + (W + 6) + ' .* scope=file result=opened ok=1 no_mutation=1').test(l)))
  fail('fallback Dir link click did not open directory')
if (!lines.some(l => l.includes('op=open-dir') && l.includes('fields="path":"' + work + '/plain","replace":true')))
  fail('fallback Dir click open-dir request missing')
console.log('  non-git VC fallback no-op + Dir link assertions PASS')
NODE

cat >"$A_DIR/tiny.txt" <<SCRIPT
assist on
assist width 62
open-file $A_WORK/main/clean.txt 1 1
assist vc-wait 5000
assist refresh
assist vc-wait 5000
assist status
assist footer
assist row dir 0
assist status
SCRIPT
run_a_host tiny "$A_DIR/tiny.txt" 800 80
A_WORK="$A_WORK" node - "$A_DIR/tiny.out" <<'NODE'
const fs = require('fs')
const work = process.env.A_WORK
const W = Buffer.byteLength(work, 'utf8')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 140 tiny ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 2) fail('missing tiny status logs: ' + statuses.length)
const s = statuses[0]
if (s.rows !== '3' || s.content_rows !== '1' || s.footer_lines !== '3' ||
    s.footer_rows !== '2' || s.footer_first_row !== '1')
  fail('tiny window footer clamping wrong: ' + JSON.stringify(s))
if (Number(s.footer_rows) > Number(s.rows) - 1 || Number(s.footer_y) <= Number(s.y0))
  fail('tiny footer overlaps content/negative area: ' + JSON.stringify(s))
if (Number(s.dir_footer_line) !== Number(s.content_total) + Number(s.footer_lines) - 1)
  fail('tiny Dir footer index wrong')
if (s.footer_cells !== '7' || s.footer_dir_links !== '5' || s.footer_dir_segments !== '5')
  fail('tiny visible footer cells wrong: ' + JSON.stringify(s))
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell')).map(fields)
const head = cells.find(c => c.section === 'vc' && c.action === 'vc-log')
const dirCell = cells.find(c => c.section === 'dir' && c.action === 'open-dir' &&
                              c.target_len === String(W + 5))
if (!head || head.visible !== '0') fail('clamped head row cell should be hidden: ' + JSON.stringify(cells))
if (!dirCell || dirCell.visible !== '1') fail('clamped Dir row cell should remain visible: ' + JSON.stringify(cells))
if (!lines.some(l => new RegExp('^info host_assist_footer event=activate source=script kind=open-dir section=dir row=0 .* target_len=' + (W + 5) + ' .* scope=file result=opened ok=1 no_mutation=1').test(l)))
  fail('clamped tiny Dir link click failed')
if (!lines.some(l => l.includes('op=open-dir') && l.includes('fields="path":"' + work + '/main","replace":true')))
  fail('clamped tiny Dir link did not send open-dir')
if (!statuses.some(x => x.surface === 'dir' && x.dir_footer_scope === 'listing'))
  fail('clamped tiny Dir link did not open directory')
console.log('  tiny-window footer clamp assertions PASS')
NODE
check_ppm_ink "$A_DIR/tiny.ppm" 800 80 20

cat >"$A_DIR/home.txt" <<'SCRIPT'
assist on
assist width 62
about open
assist vc-wait 5000
assist refresh
assist vc-wait 5000
assist status
assist footer
assist row dir 0 0
assist status
SCRIPT
set +e
HOME="$A_WORK" TRICH_SECRET_TOKEN="$A_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
  PATH="$A_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$A_SOCK" --token-file "$A_TOKEN" --role edit --work "$A_WORK" \
  --no-syntax --exit-after-ready --profile-config "$A_CFG" \
  --script "$A_DIR/home.txt" --ppm "$A_DIR/home.ppm" \
  --width 800 --height 400 \
  >"$A_DIR/home.out" 2>"$A_DIR/home.err"
HOME_RC=$?
set -e
[ "$HOME_RC" -eq 0 ] || {
  echo "test: 140 home host exited $HOME_RC" >&2
  cat "$A_DIR/home.out" "$A_DIR/home.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$A_DIR/home.err" || {
  echo "test: 140 home host missing ready stage" >&2
  cat "$A_DIR/home.err" >&2 || true
  exit 1
}
node - "$A_DIR/home.out" "$A_WORK" <<'NODE'
const fs = require('fs')
const [ outFile, work ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 home ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 2) fail('missing home statuses')
const s = statuses[0]
if (s.dir_footer_scope !== 'workspace' || s.footer_dir_segments !== '1' ||
    s.footer_dir_links !== '1' || s.dir_footer_len !== '6' ||
    s.dir_path_len !== String(Buffer.byteLength(work, 'utf8')))
  fail('home ~ shortening mismatch (expected Dir: ~): ' + JSON.stringify(s))
const cells = lines.filter(l => l.startsWith('info host_assist_footer event=cell')).map(fields)
  .filter(c => c.visible === '1' && c.section === 'dir')
if (cells.length !== 1 || cells[0].target_len !== String(Buffer.byteLength(work, 'utf8')) ||
    cells[0].scope !== 'workspace')
  fail('home ~ resolved target length wrong: ' + JSON.stringify(cells))
if (!lines.some(l => l.includes('op=open-dir') && l.includes('"path":"' + work + '","replace":true')) ||
    !lines.some(l => l.startsWith('info host_assist_footer event=activate ') &&
      /kind=open-dir section=dir row=0 /.test(l) &&
      /scope=workspace result=opened ok=1 no_mutation=1/.test(l)))
  fail('home ~ open-dir click did not resolve/open directory')
console.log('  home ~ display + resolved target open-dir assertions PASS')
NODE
check_ppm_ink "$A_DIR/home.ppm" 800 400 50

# ---- 5. Token / remote URL / branch / content / path non-leak everywhere ---
for f in "$A_DIR"/*.out "$A_DIR"/*.err "$A_DIR"/svc.out "$A_DIR"/svc.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$A_TOKEN_VALUE" "$f"; then
    echo "test: 140 capability token leaked into $f" >&2
    exit 1
  fi
  if grep -Eq '^info host_assist(_vc)? .*'"$A_BRANCH_MARKER" "$f"; then
    echo "test: 140 branch name leaked into $f" >&2
    exit 1
  fi
  if grep -Eq '^info host_assist(_vc)? .*'"$A_REMOTE_SECRET" "$f" ||
     grep -Eq '^info host_assist(_vc)? .*https://user:' "$f"; then
    echo "test: 140 remote URL/secret leaked into $f" >&2
    exit 1
  fi
  if grep -Eq '^info host_assist(_vc|_footer|_action)? .*'"$A_SECRET" "$f"; then
    echo "test: 140 buffer content secret leaked into $f" >&2
    exit 1
  fi
  if grep -Eq '^info host_assist_footer .*'"$A_WORK" "$f" ||
     grep -Eq '^info host_assist_footer .*main/sub' "$f"; then
    echo "test: 140 raw Dir path leaked into footer log $f" >&2
    exit 1
  fi
  if grep -Eq '^info host_assist_footer .*'"$A_BRANCH_MARKER" "$f"; then
    echo "test: 140 raw branch leaked into footer log $f" >&2
    exit 1
  fi
done
for f in "$A_DIR"/*.ppm "$A_DIR"/steps-*/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$A_TOKEN_VALUE" "$f"; then
    echo "test: 140 capability token leaked into $f" >&2
    exit 1
  fi
done
node - "$A_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const dir = process.argv[2]
const fails = []
for (const name of fs.readdirSync(dir)) {
  if (!name.endsWith('.out')) continue
  const lines = fs.readFileSync(Path.join(dir, name), 'utf8').split('\n')
  for (const l of lines) {
    if (l.startsWith('info host_assist ')) {
      if (l.includes(' action=click ')) continue
      const m = l.match(/ text="([^"]*)"/)
      if (!m) { fails.push(name + ': missing text= ' + l); continue }
      if (m[1].length > 160) fails.push(name + ': text unbounded')
      if (!/^Assist/.test(m[1])) fails.push(name + ': text unsafe ' + m[1])
      if (l.length > 1400) fails.push(name + ': host_assist line unbounded ' + l.length)
    }
    if (l.startsWith('info host_assist_vc ')) {
      if (l.length > 400) fails.push(name + ': host_assist_vc line unbounded')
      if (!/^info host_assist_vc event=(request|result|viewer_result) ok=[01] /.test(l))
        fails.push(name + ': host_assist_vc shape ' + l)
    }
    if (l.startsWith('info host_assist_action ')) {
      if (l.length > 400) fails.push(name + ': action log unbounded')
    }
    if (l.startsWith('info host_assist_footer ')) {
      if (l.length > 420) fails.push(name + ': footer log unbounded')
      if (!/^info host_assist_footer event=(summary|cell|click|activate) /.test(l))
        fails.push(name + ': footer log shape ' + l)
      if (l.includes('feature-assist-branch-secret-77a1') ||
          l.includes('NESTEDBRANCHMARKERSECRET_') || l.includes('unborn-branch') ||
          l.includes('/tmp/trich-wayland-test') || l.includes('main/sub'))
        fails.push(name + ': footer log leaked raw branch/path')
    }
  }
}
if (fails.length) {
  console.error('test: 140 log safety: ' + fails.slice(0, 4).join('; '))
  process.exit(1)
}
console.log('  host_assist/VC safe bounded logs/non-leak PASS')
NODE

echo "test: PASS Assist sidebar VC context/bottom Dir footer/refresh/pointer/non-leak"
echo "test: ALL PASS"
