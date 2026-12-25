#!/bin/sh
# weight: 3000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 172. Todo 147: `A-g e` / `goto trich` under the 106 per-buffer current-dir
# model. The host resolves the Trich checkout/app directory from its own
# executable path, and must open that exact absolute directory from every
# focused surface/current-dir: editable in a repo subdir, Dir in repo, Dir and
# file under ~/tmp (outside --work), outside-workspace Dir, profile `go tmp`
# place, @home alias Dir, split panes, Markdown, shell output and Code. Old
# host_goto_open_dir emitted a host_file_root-relative "."/suffix that the
# service resolved against the active buffer cwd, landing in tmp/sub instead of
# the checkout. Also verifies `A-g t` still lands in tmp, `A-g h` stays on
# @home, `command run open dir` opens the workspace root (not active cwd) and
# goto trich works through command run / A-x execute, with log/token/secret/
# absolute-temp-path non-leak, listing marker entries and PPM ink.
GT_DIR="$TMP/gt147"
GT_RUNTIME="$GT_DIR/rt"
GT_APP="$GT_DIR/app"
GT_HOME="$GT_DIR/h"
GT_TMP="$GT_HOME/t"
GT_OUT="$GT_DIR/o"
GT_SOCK="$GT_RUNTIME/context.sock"
GT_TOKEN="$GT_RUNTIME/token"
GT_CFG="$GT_DIR/profile-config.json"
GT_STEPS="$GT_DIR/steps"
GT_SECRET="GOTO_TRICH_SECRET_147a"
GT_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$GT_RUNTIME" "$GT_APP/host-wayland" "$GT_APP/sub" "$GT_TMP" \
  "$GT_OUT" "$GT_STEPS"
chmod 700 "$GT_RUNTIME"
printf '{"name":"goto-trich-fixture"}\n' >"$GT_APP/package.json"
printf 'checkout marker\n' >"$GT_APP/checkout-marker.txt"
printf '# sample\n' >"$GT_APP/sample.md"
printf 'alpha\n' >"$GT_APP/sub/a.txt"
printf '# sub markdown\n' >"$GT_APP/sub/sample.md"
printf 'tmp place marker\n' >"$GT_TMP/place.txt"
printf 'outside marker\n' >"$GT_OUT/out-marker.txt"
cp -p "$REAL_HOST" "$GT_APP/host-wayland/trich-host"
cat >"$GT_CFG" <<JSON
{"schema":"trich-init/v1","profile":"GotoTrich","init_file":"$GT_DIR/init.mjs","options":{"auth.secret":"$GT_SECRET"},"commands":[{"name":"go tmp","kind":"go","key":"A-g t","description":"Open place tmp","path":":tmp/","resolved_path":"$GT_TMP","place":true}],"bindings":[{"key":"A-g t","command":"go tmp"}],"places":[{"name":"tmp","path":":tmp/","resolved_path":"$GT_TMP"}],"roots":["$GT_APP","$GT_HOME"],"warnings":[]}
JSON
chmod 600 "$GT_CFG"

HOME="$GT_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$GT_RUNTIME" \
  --work "$GT_APP" --context-id ctx-host-goto-trich-cwd --role command \
  --profile-config "$GT_CFG" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --opencode-fixture "$GT_FIXTURE" \
  >"$GT_DIR/svc.out" 2>"$GT_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$GT_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$GT_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$GT_SOCK" ] || { cat "$GT_DIR/svc.err" >&2; exit 1; }
GT_TOKEN_VALUE=$(cat "$GT_TOKEN")

cat >"$GT_DIR/script.txt" <<SCRIPT
open-file sub/a.txt 1 1
key A-g
key e
current-dir
open-dir sub
key A-g
key e
current-dir
open-dir $GT_TMP
key A-g
key e
current-dir
open-file $GT_TMP/place.txt 1 1
key A-g
key e
current-dir
open-dir $GT_OUT
key A-g
key e
current-dir
key A-g
key t
current-dir
key A-g
key e
current-dir
key A-g
key h
current-dir
key A-g
key e
current-dir
open-dir sub
open-dir $GT_OUT split vertical
key C-o
key A-g
key e
current-dir
key C-o
key A-g
key e
current-dir
open-markdown sub/sample.md
key A-g
key e
current-dir
open-dir $GT_TMP
command run shell command in buffer
text printf 'goto-trich-output\n'
key Enter
shell-wait 5000
key A-g
key e
current-dir
focus ses_main
key A-g
key e
current-dir
open-dir $GT_TMP
command run open dir
current-dir
open-dir $GT_TMP
command run goto trich
current-dir
open-dir $GT_TMP
key A-x
text goto trich
key Enter
current-dir
SCRIPT

set +e
(cd "$GT_APP" && HOME="$GT_HOME" XDG_RUNTIME_DIR="$RUNTIME" \
  WAYLAND_DISPLAY=wayland-test timeout 50 \
  "$GT_APP/host-wayland/trich-host" \
  --socket "$GT_SOCK" --token-file "$GT_TOKEN" --role edit \
  --profile-config "$GT_CFG" --exit-after-ready \
  --script "$GT_DIR/script.txt" --ppm-step-dir "$GT_STEPS" \
  --ppm "$GT_DIR/run.ppm" --width 800 --height 400) \
  >"$GT_DIR/run.out" 2>"$GT_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 172 goto-trich-cwd host rc=$rc" >&2
  cat "$GT_DIR/run.out" "$GT_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$GT_DIR/run.err" || {
  echo "test: 172 goto-trich-cwd missing ready stage" >&2
  cat "$GT_DIR/run.err" >&2 || true
  exit 1
}

GT_DIR="$GT_DIR" GT_APP="$GT_APP" GT_HOME="$GT_HOME" GT_TMP="$GT_TMP" \
GT_OUT="$GT_OUT" GT_TOKEN_VALUE="$GT_TOKEN_VALUE" GT_SECRET="$GT_SECRET" \
node - "$GT_DIR/run.out" <<'NODE'
const fs = require('fs')
const path = require('path')
const out = process.argv[2]
const app = fs.realpathSync(process.env.GT_APP)
const home = fs.realpathSync(process.env.GT_HOME)
const tmp = fs.realpathSync(process.env.GT_TMP)
const outside = fs.realpathSync(process.env.GT_OUT)
const token = process.env.GT_TOKEN_VALUE
const secret = process.env.GT_SECRET
const lines = fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: 172 ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: pending }
      pending = []
    }
  } else if (line.startsWith('info ') || line.startsWith('key source='))
    pending.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-12)))
}
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function dirRaw(n) {
  const hit = step(n).logs.find(l => l.startsWith('info host_current_dir '))
  if (!hit) fail('missing host_current_dir log in step ' + n + ' logs=' + JSON.stringify(step(n).logs.slice(-8)))
  const m = hit.match(/current_dir="([^"]*)"/)
  if (!m) fail('host_current_dir missing current_dir in step ' + n + ': ' + hit)
  return m[1]
}
function absDir(raw) {
  if (raw === '') return ''
  if (raw.startsWith('@')) return raw
  return fs.realpathSync(path.resolve(app, raw))
}
function assertDir(n, want, desc) {
  const raw = dirRaw(n)
  let got
  try { got = absDir(raw) } catch (e) { fail(desc + ': bad current_dir ' + raw + ' (' + e.message + ')') }
  if (got !== want) fail(desc + ': active current_dir resolved ' + got + ' (raw ' + raw + ') want ' + want)
  if (!step(n).line.includes('active_title="Dir ' + want + '"'))
    fail(desc + ': active title not Dir ' + want + ': ' + step(n).line)
}
function assertGoto(n, desc, sourceRe) {
  const p = esc(app)
  has(n, new RegExp('^info host_goto command="goto trich" target=trich key="A-g e" path="' + p + '" ok=1 response_ok=1 result=ok context=service mode=\\w+ source=' + sourceRe + '$'), desc + ' host_goto')
  has(n, new RegExp('^info window_request .* op=open-dir .*fields="path":"' + p + '","replace":true'), desc + ' open-dir absolute')
  if (!step(n).line.includes('active_kind=listing active_title="Dir ' + app + '"'))
    fail(desc + ': active Dir title not checkout: ' + step(n).line)
  has(n, new RegExp('^info service_listing view=\\S+ path=' + p + ' .*entries=[5-9]'), desc + ' listing checkout entries')
}

// 1 editable in repo subdir -> 2 key A-g -> 3 key e -> 4 current-dir.
assertGoto(3, 'editable in repo sub', 'key')
assertDir(4, app, 'editable in repo sub')
// 5 Dir sub -> 6/7 A-g e -> 8 current-dir.
assertGoto(7, 'Dir in repo sub', 'key')
assertDir(8, app, 'Dir in repo sub')
// 9 Dir in ~/tmp -> 10/11 A-g e -> 12 current-dir.
assertGoto(11, 'Dir in home tmp', 'key')
assertDir(12, app, 'Dir in home tmp')
// 13 editable file in ~/tmp -> 14/15 A-g e -> 16 current-dir.
assertGoto(15, 'editable in home tmp', 'key')
assertDir(16, app, 'editable in home tmp')
// 17 outside-workspace Dir -> 18/19 A-g e -> 20 current-dir.
assertGoto(19, 'outside workspace Dir', 'key')
assertDir(20, app, 'outside workspace Dir')
// 21/22 A-g t profile go tmp -> 23 current-dir tmp -> 24/25 A-g e -> 26 app.
has(22, /^info profile_binding key="A-g t" command="go tmp" source=key$/, 'A-g t profile binding')
has(22, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, 'A-g t profile go ok')
assertDir(23, tmp, 'A-g t still lands tmp profile place')
assertGoto(25, 'from profile go tmp', 'key')
assertDir(26, app, 'after profile go tmp')
// 27/28 A-g h goto @home alias -> 29 Dir ~ -> 30/31 A-g e -> 32 app.
has(28, /^info host_goto command="goto home" target=home key="A-g h" path="~" ok=1 response_ok=1 result=ok files=\d+ context=service mode=\w+ source=key$/, 'A-g h goto home')
if (!step(29).line.includes('active_title="Dir ~"')) fail('A-g h did not land Dir ~: ' + step(29).line)
assertGoto(31, 'from @home alias Dir', 'key')
assertDir(32, app, '@home alias Dir')
// 33 Dir sub, 34 split outside; 35 C-o; 36/37 A-g e -> 38 app; 39 C-o; 40/41 -> 42 app.
assertGoto(37, 'split pane 1', 'key')
assertDir(38, app, 'split pane 1')
assertGoto(41, 'split pane 2', 'key')
assertDir(42, app, 'split pane 2')
// 43 Markdown in tmp -> 44/45 A-g e -> 46 app.
assertGoto(45, 'Markdown in home tmp', 'key')
assertDir(46, app, 'Markdown in home tmp')
// 47 Dir tmp -> 48-51 shell output in tmp -> 52/53 A-g e -> 54 app.
assertGoto(53, 'shell output view', 'key')
assertDir(54, app, 'shell output view')
// 55 focus Code -> 56/57 A-g e -> 58 app.
assertGoto(57, 'Code view', 'key')
assertDir(58, app, 'Code view')
// 59 Dir tmp -> 60 command run open dir (workspace root) -> 61 app.
has(60, /^info host_command kind=execute command="open dir" source=direct context=service ok=1 result=ok /, 'open dir command')
has(60, /^info window_request .* op=open-dir .*fields="path":"\.","replace":true,"base":"workspace"$/, 'open dir workspace base request')
// The service legacy workspace base returns relative listing path "."; the
// active current dir still resolves to the workspace root, never tmp.
{
  const dirs = step(61).logs.filter(l => l.startsWith('info host_current_dir '))
  const raw = (dirs.length && (dirs[dirs.length - 1].match(/ current_dir="([^"]*)"/) || [])[1]) || ''
  if (absDir(raw) !== app) fail('open dir workspace base current_dir=' + raw + ' want ' + app)
}
// 62 Dir tmp -> 63 command run goto trich -> 64 app.
has(63, /^info host_command kind=execute command="goto trich" .* ok=1 result=ok /, 'command run goto trich')
assertGoto(63, 'command run goto trich', 'direct')
assertDir(64, app, 'command run goto trich')
// 65 Dir tmp -> 66 A-x, 67 text goto trich, 68 Enter -> 69 app.
assertGoto(68, 'A-x execute goto trich', 'prompt')
assertDir(69, app, 'A-x execute goto trich')

// Log-level redaction / non-leak: no secret/token and no absolute temp path in
// host_goto lines (the app path itself is the only absolute path logged, as in
// the existing outside-workspace host_goto policy).
if (lines.some(l => l.includes(secret))) fail('profile secret leaked in host log')
if (lines.some(l => l.includes(token))) fail('capability token leaked in host log')
const gotos = lines.filter(l => l.startsWith('info host_goto command="goto trich"'))
if (gotos.length < 12) fail('expected >=12 goto trich host_goto lines, got ' + gotos.length)
if (gotos.some(l => l.includes(tmp) || l.includes(outside) || l.includes(home)))
  fail('goto trich log leaked non-checkout temp/home path')
if (gotos.some(l => / path="\./.test(l)))
  fail('goto trich logged relative path: ' + JSON.stringify(gotos.filter(l => / path="\./.test(l))))
console.log('  goto trich per-buffer-cwd matrix assertions PASS')
NODE

for st in 03 11 25 31 37 41 45 53 57 63 68 69; do
  check_ppm_ink "$GT_STEPS/step-$st.ppm" 800 400 100
done
check_ppm_ink "$GT_DIR/run.ppm" 800 400 100
for f in "$GT_DIR"/*.out "$GT_DIR"/*.err "$GT_DIR"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$GT_TOKEN_VALUE" "$f" || grep -Fq "$GT_SECRET" "$f"; then
    echo "test: 172 token/secret leaked into $f" >&2
    exit 1
  fi
done
# Restored relative/absolute split Dir with mismatched focus: A-g e from each
# restored pane still opens the resolved checkout (not the relative Dir).
cat >"$GT_DIR/main-quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$GT_SOCK" --token-file "$GT_TOKEN" --role command \
  --session ses_gt_main_quit <"$GT_DIR/main-quit.jsonl" \
  >"$GT_DIR/main-quit.out" 2>"$GT_DIR/main-quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 172 main service quit rc=$rc" >&2
  cat "$GT_DIR/svc.err" >&2 || true
  exit 1
}
GT_RESTORE="$GT_DIR/restore.json"
cat >"$GT_DIR/build.jsonl" <<EOF
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"$GT_APP/sub"}}
{"op":"raw","request":{"op":"open-dir","path":"$GT_OUT","open_in":"split","orientation":"vertical"}}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
EOF
HOME="$GT_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$GT_RUNTIME" \
  --work "$GT_APP" --context-id ctx-host-goto-trich-restore --role command \
  --profile-config "$GT_CFG" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --restore-file "$GT_RESTORE" \
  >"$GT_DIR/svc-build.out" 2>"$GT_DIR/svc-build.err" &
SVC_PID=$!
i=0
while [ ! -S "$GT_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$GT_DIR/svc-build.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$GT_SOCK" ] || { cat "$GT_DIR/svc-build.err" >&2; exit 1; }
set +e
node "$AGENT_CLI" --socket "$GT_SOCK" --token-file "$GT_TOKEN" --role command \
  --session ses_gt_build <"$GT_DIR/build.jsonl" \
  >"$GT_DIR/build.out" 2>"$GT_DIR/build.err"
arc=$?
set -e
[ "$arc" -eq 0 ] || {
  echo "test: 172 restore build agent-cli rc=$arc" >&2
  cat "$GT_DIR/build.out" "$GT_DIR/build.err" "$GT_DIR/svc-build.err" >&2 || true
  kill "$SVC_PID" 2>/dev/null || true
  exit 1
}
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 172 restore build service rc=$rc" >&2; cat "$GT_DIR/svc-build.err" >&2 || true; exit 1; }
[ -s "$GT_RESTORE" ] || { echo "test: 172 restore file missing" >&2; exit 1; }
node - "$GT_RESTORE" "$GT_APP" "$GT_OUT" <<'NODE'
const fs = require('fs')
const [ file, app, outside ] = process.argv.slice(2)
const r = JSON.parse(fs.readFileSync(file, 'utf8'))
function walk(n, out) {
  if (!n) return out
  if (n.kind === 'pane') out.push(n)
  for (const c of n.children || []) walk(c, out)
  return out
}
const panes = walk(r.layout.root, [])
const dirs = r.views.filter(v => v.kind === 'listing' && v.listing)
const subView = dirs.find(v => v.listing.path === app + '/sub')
const outView = dirs.find(v => v.listing.path === outside)
if (!subView || !outView || panes.length < 2)
  throw new Error('restore fixture mismatch: ' + JSON.stringify({ dirs: dirs.map(v => v.listing.path), panes: panes.length }))
subView.listing.path = 'sub'
subView.title = 'Dir sub'
outView.title = 'Dir ' + outside
let subPane = null
for (const p of panes) if (p.view === subView.id) subPane = p
if (!subPane) throw new Error('no restored pane showing sub view')
r.layout.active_pane = subPane.id
r.layout.focus = outView.id
if (r.layout.tabs && r.layout.tabs[r.layout.active_tab_index || 0]) {
  const tab = r.layout.tabs[r.layout.active_tab_index || 0]
  if (tab.active_pane !== undefined) tab.active_pane = subPane.id
  if (tab.focus !== undefined) tab.focus = outView.id
}
fs.writeFileSync(file, JSON.stringify(r), { mode: 0o600 })
NODE
HOME="$GT_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$GT_RUNTIME" \
  --work "$GT_APP" --context-id ctx-host-goto-trich-restore --role command \
  --profile-config "$GT_CFG" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --restore-file "$GT_RESTORE" \
  >"$GT_DIR/svc-rest.out" 2>"$GT_DIR/svc-rest.err" &
SVC_PID=$!
i=0
while [ ! -S "$GT_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$GT_DIR/svc-rest.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$GT_SOCK" ] || { cat "$GT_DIR/svc-rest.err" >&2; exit 1; }
cat >"$GT_DIR/restore-script.txt" <<'SCRIPT'
current-dir
key A-g
key e
current-dir
key C-o
current-dir
key A-g
key e
current-dir
SCRIPT
set +e
(cd "$GT_APP" && HOME="$GT_HOME" XDG_RUNTIME_DIR="$RUNTIME" \
  WAYLAND_DISPLAY=wayland-test timeout 45 \
  "$GT_APP/host-wayland/trich-host" \
  --socket "$GT_SOCK" --token-file "$GT_TOKEN" --role edit \
  --profile-config "$GT_CFG" --exit-after-ready \
  --script "$GT_DIR/restore-script.txt" --ppm "$GT_DIR/rest.ppm" \
  --width 800 --height 400) \
  >"$GT_DIR/rest.out" 2>"$GT_DIR/rest.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 172 restore host rc=$rc" >&2
  cat "$GT_DIR/rest.out" "$GT_DIR/rest.err" >&2 || true
  exit 1
}
GT_APP="$GT_APP" node - "$GT_DIR/rest.out" "$GT_APP/sub" "$GT_OUT" <<'NODE'
const fs = require('fs')
const path = require('path')
const [ out, , outsideRaw ] = process.argv.slice(2)
const app = fs.realpathSync(process.env.GT_APP)
const subWant = fs.realpathSync(path.resolve(app, 'sub'))
const outside = fs.realpathSync(outsideRaw)
const lines = fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(m) { console.error('test: 172 restore ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  } else if (line.startsWith('info ') || line.startsWith('key source=')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-10)))
}
function rawDir(n) {
  const dirs = step(n).logs.filter(l => l.startsWith('info host_current_dir '))
  if (!dirs.length) fail('missing current dir step ' + n)
  return ((dirs[dirs.length - 1].match(/ current_dir="([^"]*)"/) || [])[1]) || ''
}
function absDir(raw) {
  if (!raw) return ''
  return fs.realpathSync(path.resolve(app, raw))
}
if (absDir(rawDir(1)) !== subWant) fail('restored active Dir=' + rawDir(1) + ' want sub')
has(3, new RegExp('^info host_goto command="goto trich" target=trich key="A-g e" path="' + app.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '" ok=1 response_ok=1 result=ok '), 'restored pane1 goto trich')
if (!step(3).line.includes('active_title="Dir ' + app + '"')) fail('restored pane1 did not open app: ' + step(3).line)
if (absDir(rawDir(4)) !== app) fail('restored pane1 current_dir=' + rawDir(4))
has(5, /^info window_request .* op=focus /, 'C-o focuses restored second pane')
if (absDir(rawDir(6)) !== outside) fail('restored second pane Dir=' + rawDir(6) + ' want outside')
has(8, new RegExp('^info host_goto command="goto trich" target=trich key="A-g e" path="' + app.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '" ok=1 response_ok=1 result=ok '), 'restored pane2 goto trich')
if (!step(8).line.includes('active_title="Dir ' + app + '"')) fail('restored pane2 did not open app: ' + step(8).line)
if (absDir(rawDir(9)) !== app) fail('restored pane2 current_dir=' + rawDir(9))
console.log('  goto trich restored-Dir split/focus-mismatch assertions PASS')
NODE
check_ppm_ink "$GT_DIR/rest.ppm" 800 400 100
if grep -Fq "$GT_TOKEN_VALUE" "$GT_DIR"/*.out "$GT_DIR"/*.err "$GT_DIR"/svc.* 2>/dev/null; then
  echo "test: 172 restore capability token leaked" >&2
  exit 1
fi
if grep -Fq "$GT_SECRET" "$GT_DIR"/*.out "$GT_DIR"/*.err "$GT_DIR"/svc.* 2>/dev/null; then
  echo "test: 172 restore secret leaked" >&2
  exit 1
fi
echo "test: PASS goto trich opens resolved checkout Dir from every active cwd (todo 147)"
