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

A_DIR="$TMP/assist-vc"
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
cat >"$A_DIR/main.txt" <<'SCRIPT'
assist on
open-file main/clean.txt 1 1
assist vc-wait 5000
assist status
assist sections
open-file nested/nested.txt 1 1
assist vc-wait 5000
assist status
open-file detached/clean.txt 1 1
assist vc-wait 5000
assist status
open-file unborn/file.txt 1 1
assist vc-wait 5000
assist status
open-file plain/file.txt 1 1
assist vc-wait 5000
assist status
open-dir main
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
node - "$A_DIR/main.out" "$A_MAIN_LEN" "$A_NESTED_LEN" "$A_UNBORN_LEN" <<'NODE'
const fs = require('fs')
const [ outFile, mainLen, nestedLen, unbornLen ] = process.argv.slice(2)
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
// Every mode status line must carry a trailing Dir footer at total-1.
for (const s of statuses) {
  if (s.dir_footer !== '1') fail('missing dir_footer in ' + JSON.stringify(s))
  if (s.dir_footer_line !== String(Number(s.total) - 1))
    fail('Dir footer not at bottom: ' + JSON.stringify(s))
  if (Number(s.dir_footer_len) <= 0 || Number(s.dir_footer_len) > 186)
    fail('Dir footer len out of bounds: ' + JSON.stringify(s))
  if (!(Number(s.scroll) <= Number(s.dir_footer_line) &&
        Number(s.dir_footer_line) < Number(s.scroll) + Number(s.rows)))
    fail('Dir footer not visible in fits window: ' + JSON.stringify(s))
}
// Mode summary text / sections preserved from card 027.
if (!statuses.some(s => s.mode === 'text' && s.text === 'Assist Text: File'))
  fail('editable text changed')
if (!statuses.some(s => s.mode === 'dir' && s.sections === '4' &&
    s.text === 'Assist Dir: Directory, Listing, Marks, Code Sessions'))
  fail('Dir summary changed')
if (!statuses.some(s => s.mode === 'code' && s.sections === '4' &&
    s.text === 'Assist Code: Session, Subagents, Subsessions, Pending'))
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
if (mainS.dir_footer_scope !== 'file' || mainS.dir_path_len !== '4')
  fail('main editable Dir footer scope/path: ' + JSON.stringify(mainS))
if (mainS.actions !== '2') fail('main repo VC rows not actionable: ' + mainS.actions)
const nestedS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === nestedLen && s.vc_head_len === '12' && s.vc_dirty === '0')
if (!nestedS) fail('nested repo branch snapshot missing')
if (nestedS.hash === mainS.hash) fail('main/nested content hash did not change')
if (nestedS.vc_fp === mainS.vc_fp) fail('main/nested VC fp did not change')
const detachedS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === '0' && s.vc_head_len === '12' && s.vc_detached === '1')
if (!detachedS) fail('detached snapshot missing')
const unbornS = repoStatuses.find(s => s.vc_state === 'ok' && s.vc_branch_len === unbornLen && s.vc_head_len === '0' && s.vc_no_head === '1' && s.vc_dirty === '1')
if (!unbornS) fail('unborn snapshot missing')
const plainS = repoStatuses.find(s => s.dir_footer_scope === 'file' && s.dir_path_len === '5' && s.vc_state === 'not_repository')
if (!plainS) fail('non-git fallback snapshot missing')
if (plainS.vc_loaded !== '1' || plainS.vc_branch_len !== '0' || plainS.vc_head_len !== '0')
  fail('non-git fallback fields wrong: ' + JSON.stringify(plainS))
if (plainS.actions !== '0') fail('non-git VC row should not be actionable')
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
if (dirS.dir_footer_scope !== 'listing' || dirS.dir_path_len !== '4')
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
    dirSecDir.rows !== '1' || dirSecDir.action_rows !== '0')
  fail('Dir vc/dir section metadata wrong')
if (Number(dirSecDir.first_row_line) !== Number(dirS.total) - 1)
  fail('Dir footer section not last line')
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
open-file main/clean.txt 1 1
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
open-file main/clean.txt 1 1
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
node - "$A_DIR/refresh.out" <<'NODE'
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
    dirty.dir_footer_line !== String(Number(dirty.total) - 1))
  fail('dir footer missing after dirty refresh')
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
cat >"$A_DIR/small.txt" <<'SCRIPT'
assist on
open-file main/pages.txt 1 1
assist vc-wait 5000
assist status
assist sections
assist scroll bottom
assist status
assist sections
SCRIPT
run_a_host small "$A_DIR/small.txt" 800 200 \
  --ppm-step-dir "$A_DIR/steps-small"
node - "$A_DIR/small.out" "$A_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 140 small ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const statuses = lines.filter(l => l.startsWith('info host_assist ') && / event=status /.test(l)).map(fields)
if (statuses.length < 2) fail('missing small status logs')
const topS = statuses[0]
const bottomS = statuses[1]
if (Number(topS.total) <= Number(topS.rows))
  fail('pages content did not overflow small window: ' + JSON.stringify([topS.total, topS.rows]))
if (Number(topS.dir_footer_line) < Number(topS.scroll) + Number(topS.rows))
  fail('footer should be below fold at top: ' + JSON.stringify([topS.dir_footer_line, topS.rows]))
if (bottomS.scroll === '0') fail('assist scroll bottom did not scroll')
if (bottomS.dir_footer_line !== String(Number(bottomS.total) - 1))
  fail('footer not last line in small window')
if (!(Number(bottomS.scroll) <= Number(bottomS.dir_footer_line) &&
      Number(bottomS.dir_footer_line) < Number(bottomS.scroll) + Number(bottomS.rows)))
  fail('footer not reachable after scroll bottom')
if (bottomS.vc_state !== 'ok' || bottomS.dir_footer_scope !== 'file')
  fail('small window VC/footer state wrong')
const vp = lines.filter(l => l.startsWith('info viewport ')).pop() || ''
const vpMatch = vp.match(/ scale=(\d+) .* line_h=(\d+)/)
if (!vpMatch) fail('viewport geometry missing')
const scale = Number(vpMatch[1])
const lineH = Number(vpMatch[2])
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
    dirSec.rows !== '1' || dirSec.action_rows !== '0')
  fail('small footer section metadata wrong')
const vcLine = Number(vcSec.first_row_line)
const dirLine = Number(dirSec.first_row_line)
if (dirLine !== Number(bottomS.total) - 1) fail('footer not flat last line')
const x0 = Number(bottomS.x0), x1 = Number(bottomS.x1)
const y0 = Number(bottomS.y0)
const scroll = Number(bottomS.scroll)
if (!(x1 > x0 && lineH > 0 && scale > 0)) fail('bad pointer geometry')
const cx = ((x0 + x1) / 2) / scale
const rowY = (idx) => (y0 + ((idx - scroll) + 0.5) * lineH) / scale
const f = (n) => n.toFixed(3)
fs.writeFileSync(Path.join(dir, 'small-pointer.txt'), [
  'assist on',
  'open-file main/pages.txt 1 1',
  'assist vc-wait 5000',
  'assist scroll bottom',
  'cursor-probe ' + f(cx) + ' ' + f(rowY(dirLine)),
  'click-at ' + f(cx) + ' ' + f(rowY(dirLine)),
  'assist sections',
  'cursor-probe ' + f(cx) + ' ' + f(rowY(vcLine)),
  'click-at ' + f(cx) + ' ' + f(rowY(vcLine)),
  'vc wait 5000',
  'vc status',
  'key Escape',
  'assist scroll bottom',
  'cursor-probe ' + f(cx) + ' ' + f(rowY(vcLine + 1)),
  'click-at ' + f(cx) + ' ' + f(rowY(vcLine + 1)),
  'vc wait 5000',
  'vc status',
  'key Escape',
].join('\n') + '\n')
console.log('  small-window scroll/ordering/reachability assertions PASS')
NODE
run_a_host pointer "$A_DIR/small-pointer.txt" 800 200 \
  --ppm-step-dir "$A_DIR/steps-pointer"
node - "$A_DIR/pointer.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 140 pointer ' + m); process.exit(1) }
const cursors = lines.filter(l => /^info host_cursor /.test(l))
if (!cursors.some(l => / kind=default .* source=probe /.test(l)))
  fail('default cursor over Dir footer missing: ' + JSON.stringify(cursors))
if (!cursors.some(l => / kind=pointer .* source=probe /.test(l)))
  fail('pointer cursor over VC row missing')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=none section=dir row=0 .* result=no_action ok=0 no_mutation=1$/.test(l)))
  fail('footer click safe no-op log missing')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=vc-status section=vc row=0 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('VC branch pointer click status log missing')
if (!lines.some(l => /^info host_assist_action action=activate source=pointer kind=vc-log section=vc row=1 .* result=opened ok=1 no_mutation=1$/.test(l)))
  fail('VC head pointer click log action missing')
if (!lines.some(l => /^info vc_request .* action=status .* source=assist$/.test(l)))
  fail('branch pointer click did not request status')
if (!lines.some(l => /^info vc_request .* action=log .* source=assist$/.test(l)))
  fail('head pointer click did not request log')
if (lines.some(l => /^info window_request .* op=focus /.test(l)))
  fail('footer/VC assist click sent focus request')
console.log('  footer/VC pointer cursors + click actions assertions PASS')
NODE
check_ppm_ink "$A_DIR/small.ppm" 800 200 20
for st in 02 04 06; do
  [ -f "$A_DIR/steps-pointer/step-$st.ppm" ] && \
    check_ppm_ink "$A_DIR/steps-pointer/step-$st.ppm" 800 200 20
done

# ---- 4. Token / remote URL / branch / content non-leak everywhere -------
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
  if grep -Eq '^info host_assist(_vc)? .*'"$A_SECRET" "$f"; then
    echo "test: 140 buffer content secret leaked into $f" >&2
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
