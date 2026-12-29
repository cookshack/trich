#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 168. Todo 140 profile go/place (A-g t -> go tmp) from every Dir buffer kind:
# editable baseline, workspace Dir, Dir subdir, outside-work Dir, @home and
# @samples alias Dirs, split-pane Dir, restored relative/absolute Dir and a
# restored focus/active-pane mismatch. Absolute resolved targets from alias
# Dirs no longer depend on a current-dir base; missing targets fail explicitly
# with host_profile_command ok=0; open-file go targets still work; PPM/log
# evidence and token/secret/path redaction hold.
DPG_DIR="$TMP/dir-profile-go"
DPG_RUNTIME="$DPG_DIR/runtime"
DPG_WORK="$DPG_DIR/work"
DPG_HOME="$DPG_DIR/home"
DPG_OUT="$DPG_DIR/outside"
DPG_SAMPLES="$DPG_DIR/samples"
DPG_TMP="$DPG_HOME/tmp"
DPG_SOCK="$DPG_RUNTIME/context.sock"
DPG_TOKEN="$DPG_RUNTIME/token"
DPG_CFG="$DPG_DIR/profile-config.json"
DPG_STEPS="$DPG_DIR/steps"
DPG_SECRET="DIR_PROFILE_GO_SECRET_140a"
mkdir -p "$DPG_RUNTIME" "$DPG_WORK/sub" "$DPG_TMP" "$DPG_OUT" "$DPG_SAMPLES" "$DPG_STEPS"
chmod 700 "$DPG_RUNTIME"
printf 'alpha\n' >"$DPG_WORK/a.txt"
printf 'inner\n' >"$DPG_WORK/sub/inner.txt"
printf 'placed marker\n' >"$DPG_TMP/placed.txt"
printf 'outside\n' >"$DPG_OUT/out.txt"
printf 'package main\n' >"$DPG_SAMPLES/go.go"
cat >"$DPG_CFG" <<JSON
{"schema":"trich-init/v1","profile":"DirGo","init_file":"$DPG_DIR/init.json","options":{"auth.secret":"$DPG_SECRET"},"commands":[{"name":"go tmp","kind":"go","key":"A-g t","description":"Open place tmp","path":":tmp/","resolved_path":"$DPG_TMP","place":true},{"name":"go marker","kind":"go","key":"A-g m","description":"Open placed marker","path":":tmp/placed.txt","resolved_path":"$DPG_TMP/placed.txt","place":false},{"name":"go missing","kind":"go","key":"A-g n","description":"Open missing place","path":":missing/","resolved_path":"$DPG_DIR/does-not-exist","place":true}],"bindings":[{"key":"A-g t","command":"go tmp"},{"key":"A-g m","command":"go marker"},{"key":"A-g n","command":"go missing"}],"places":[{"name":"tmp","path":":tmp/","resolved_path":"$DPG_TMP"}],"roots":["$DPG_WORK","$DPG_HOME","$DPG_OUT","$DPG_SAMPLES"],"warnings":[]}
JSON
chmod 600 "$DPG_CFG"

HOME="$DPG_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$DPG_RUNTIME" \
  --work "$DPG_WORK" --context-id ctx-dir-profile-go --role command \
  --profile-config "$DPG_CFG" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 >"$DPG_DIR/svc.out" 2>"$DPG_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$DPG_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$DPG_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$DPG_SOCK" ] || { cat "$DPG_DIR/svc.err" >&2; exit 1; }
DPG_TOKEN_VALUE=$(cat "$DPG_TOKEN")

cat >"$DPG_DIR/script.txt" <<SCRIPT
open-file a.txt 1 1
key A-g t
current-dir
open-dir $DPG_WORK
key A-g t
current-dir
open-dir $DPG_WORK/sub
key A-g t
current-dir
open-dir $DPG_OUT
key A-g t
current-dir
key A-g h
current-dir
key A-g t
current-dir
samples open
current-dir
key A-g t
current-dir
open-dir $DPG_WORK/sub
key A-g m
current-dir
focus a.txt
key A-g n
current-dir
open-dir $DPG_WORK/sub
open-dir $DPG_OUT split vertical
key C-o
current-dir
key A-g t
current-dir
SCRIPT

set +e
HOME="$DPG_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$DPG_SOCK" --token-file "$DPG_TOKEN" --role edit \
  --work "$DPG_WORK" --profile-config "$DPG_CFG" \
  --samples-dir "$DPG_SAMPLES" --exit-after-ready \
  --script "$DPG_DIR/script.txt" --ppm-step-dir "$DPG_STEPS" \
  --ppm "$DPG_DIR/run.ppm" --width 800 --height 400 \
  >"$DPG_DIR/run.out" 2>"$DPG_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 168 dir profile-go host rc=$rc" >&2
  cat "$DPG_DIR/run.out" "$DPG_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$DPG_DIR/run.err" || {
  echo "test: 168 missing ready stage" >&2
  cat "$DPG_DIR/run.err" >&2 || true
  exit 1
}

DPG_RUN="$DPG_DIR/run.out" DPG_WORK="$DPG_WORK" DPG_HOME="$DPG_HOME" \
DPG_OUT="$DPG_OUT" DPG_TMP="$DPG_TMP" DPG_SAMPLES="$DPG_SAMPLES" \
DPG_TOKEN_VALUE="$DPG_TOKEN_VALUE" DPG_SECRET="$DPG_SECRET" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const out = process.env.DPG_RUN
const work = fs.realpathSync(process.env.DPG_WORK)
const home = fs.realpathSync(process.env.DPG_HOME)
const outside = fs.realpathSync(process.env.DPG_OUT)
const tmp = fs.realpathSync(process.env.DPG_TMP)
const markerFile = path.join(tmp, 'placed.txt')
const samples = fs.realpathSync(process.env.DPG_SAMPLES)
const lines = fs.readFileSync(out, 'utf8').split('\n')
function fail(m) { console.error('test: 168 ' + m); process.exit(1) }
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing: ' + re) }
function count(re) { return lines.filter(l => re.test(l)).length }

// Parse script_step logs into per-step buckets (preceding logs belong to step).
const steps = []
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: pending }
      pending = []
      continue
    }
  }
  if (line.startsWith('info ') || line.startsWith('key source=')) pending.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function stepHas(n, re, desc) {
  if (!step(n).logs.some(l => re.test(l))) {
    fail(desc + ' missing ' + re + ' at step ' + n + ': ' + JSON.stringify(step(n).logs.slice(-12)))
  }
}
function stepCount(n, re) { return step(n).logs.filter(l => re.test(l)).length }
function dirLine(n, activeOnly) {
  const pat = activeOnly
    ? /^info host_current_dir kind=active .* current_dir="([^"]*)"/
    : null
  const ls = step(n).logs.filter(l => l.startsWith('info host_current_dir '))
  if (!ls.length) fail('step ' + n + ' missing host_current_dir logs')
  if (pat) {
    const hit = ls.map(l => l.match(pat)).find(Boolean)
    if (!hit) fail('step ' + n + ' missing active host_current_dir: ' + JSON.stringify(ls))
    return hit[1]
  }
  return ls
}
function absDir(raw) {
  if (raw === '') return ''
  if (raw.startsWith('@')) return raw
  return fs.realpathSync(path.resolve(work, raw))
}
function assertTargetAt(n, want, desc) {
  const raw = dirLine(n, true)
  let got
  try { got = absDir(raw) } catch (e) { fail(desc + ': bad current_dir ' + raw + ' (' + e.message + ')') }
  if (got !== want) fail(desc + ': active current_dir resolved ' + got + ' (raw ' + raw + ') want ' + want)
}
// Step 1 open-file a.txt, 2 key A-g t, 3 current-dir (editable baseline).
stepHas(2, /^info profile_binding key="A-g t" command="go tmp" source=key$/, 'A-g t profile binding')
stepHas(2, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, 'editable A-g t ok=1')
stepHas(2, /^info window_request .* op=open-dir .*fields="path":"[^"]+","replace":true/, 'editable A-g t open-dir replace')
assertTargetAt(3, tmp, 'editable A-g t lands tmp')

// Step 4 open-dir work, 5 key A-g t, 6 current-dir (workspace Dir).
stepHas(5, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, 'workspace Dir A-g t ok=1')
assertTargetAt(6, tmp, 'workspace Dir A-g t lands tmp')

// Step 7 open-dir work/sub, 8 key A-g t, 9 current-dir (Dir subdir).
stepHas(8, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, 'subdir A-g t ok=1')
stepHas(8, /^info window_request .* op=open-dir .*fields="path":"[^"]+","replace":true/, 'subdir A-g t replace')
assertTargetAt(9, tmp, 'subdir A-g t lands tmp')

// Step 10 open-dir outside, 11 key A-g t, 12 current-dir (outside-work Dir).
stepHas(11, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, 'outside Dir A-g t ok=1')
assertTargetAt(12, tmp, 'outside Dir A-g t lands tmp')

// Step 13 key A-g h goto @home alias, 14 current-dir, 15 key A-g t, 16 current-dir.
stepHas(15, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, '@home alias A-g t ok=1')
assertTargetAt(16, tmp, '@home alias A-g t lands tmp')

// Step 17 samples open external @samples alias, 18 current-dir, 19 key A-g t, 20 current-dir.
stepHas(17, /^info samples_open ok=1 active=1 mode=dir/, 'samples open @samples')
stepHas(19, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, '@samples alias A-g t ok=1')
assertTargetAt(20, tmp, '@samples alias A-g t lands tmp')

// Step 21 open-dir work/sub, 22 key A-g m open-file target, 23 current-dir.
stepHas(22, /^info host_profile_command name="go marker" kind=go action=open-file target="[^"]+" ok=1$/, 'open-file go target ok=1')
stepHas(22, /^info window_request .* op=open-file .*fields="path":"[^"]+","line":1,"col":1,"replace":true/, 'open-file go replace')
{
  const raw = dirLine(23, true)
  let got
  try { got = fs.realpathSync(path.resolve(work, raw)) } catch (e) { fail('open-file target bad dir ' + raw) }
  // Marker file exists at placed.txt; editable current_dir is its parent.
  if (got !== fs.realpathSync(path.dirname(markerFile))) fail('open-file target current_dir ' + got)
}

// Step 24 focus a.txt, 25 key A-g n missing target, 26 current-dir.
stepHas(25, /^info host_profile_command name="go missing" kind=go action=open-dir target="[^"]+" ok=0 reason=request_failed$/, 'missing target explicit ok=0')
stepHas(25, /^info service_response .* ok=0 .*code=event_failed/, 'missing target service error')
{
  const raw = dirLine(26, true)
  let got
  try { got = fs.realpathSync(path.resolve(work, raw)) } catch (e) { fail('missing target changed dir: ' + raw) }
  if (got !== work) fail('missing target should stay in work Dir, got ' + got)
}

// Step 27 open-dir work/sub, 28 open-dir outside split, 29 key C-o focus other pane,
// 30 current-dir, 31 key A-g t, 32 current-dir.
stepHas(29, /^info window_request .* op=focus .*fields="pane":"pane-/, 'C-o focus split pane')
stepHas(31, /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/, 'split pane Dir A-g t ok=1')
assertTargetAt(32, tmp, 'split pane Dir A-g t lands tmp')
{
  const panes = step(32).logs.filter(l => /^info host_current_dir kind=listing .*source=script event=script_pane/.test(l))
  if (panes.length < 2) fail('split pane current-dir logs missing: ' + JSON.stringify(panes))
  const active = panes.filter(l => / active=1 /.test(l))
  const inactive = panes.filter(l => / active=0 /.test(l))
  if (active.length !== 1) fail('split pane active count ' + active.length)
  if (!inactive.length || !inactive.some(l => l.includes('current_dir="' + outside + '"')))
    fail('split inactive pane did not keep outside Dir: ' + JSON.stringify(panes))
}

// Log-level matrix counts/redaction.
const prof = lines.filter(l => l.startsWith('info host_profile_command '))
if (prof.length < 9) fail('expected >=9 host_profile_command lines, got ' + prof.length)
const okTmp = prof.filter(l => /name="go tmp".*action=open-dir.*ok=1$/.test(l)).length
if (okTmp < 7) fail('expected >=7 successful go tmp (editable/workspace/subdir/outside/@home/@samples/split), got ' + okTmp)
if (lines.some(l => /name="go tmp".*ok=0/.test(l))) fail('go tmp failed unexpectedly')
if (count(/^info profile_binding key="A-g t" command="go tmp" source=key$/) < 7)
  fail('A-g t binding dispatch count low')
if (lines.some(l => l.includes(process.env.DPG_SECRET))) fail('secret leaked in host log')
if (lines.some(l => l.includes(process.env.DPG_TOKEN_VALUE))) fail('token leaked in host log')
console.log('  dir profile-go matrix assertions PASS')
NODE

# PPM ink evidence at key steps (editable, outside Dir, alias, split, failure).
for st in 02 11 15 19 31; do
  check_ppm_ink "$DPG_STEPS/step-$st.ppm" 800 400 100
done
check_ppm_ink "$DPG_DIR/run.ppm" 800 400 100

# Stop the main service cleanly before the restore-file scenarios reuse the
# same runtime directory.
cat >"$DPG_DIR/main-quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$DPG_SOCK" --token-file "$DPG_TOKEN" --role command \
  --session ses_dpg_main_quit <"$DPG_DIR/main-quit.jsonl" \
  >"$DPG_DIR/main-quit.out" 2>"$DPG_DIR/main-quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 168 main service quit rc=$rc" >&2; cat "$DPG_DIR/svc.err" >&2 || true; exit 1; }

# Restored Dir coverage: save a context with a workspace-relative and an
# outside absolute Dir plus a split layout, then rewrite the restore file to
# exercise relative Dir current_dir and a mismatched layout.focus.
DPG_RESTORE="$DPG_DIR/restore.json"
cat >"$DPG_DIR/build.jsonl" <<EOF
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"$DPG_WORK/sub"}}
{"op":"raw","request":{"op":"open-dir","path":"$DPG_OUT","open_in":"split","orientation":"vertical"}}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
EOF
HOME="$DPG_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$DPG_RUNTIME" \
  --work "$DPG_WORK" --context-id ctx-dir-profile-go-restore --role command \
  --profile-config "$DPG_CFG" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --restore-file "$DPG_RESTORE" \
  >"$DPG_DIR/svc-build.out" 2>"$DPG_DIR/svc-build.err" &
SVC_PID=$!
i=0
while [ ! -S "$DPG_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$DPG_DIR/svc-build.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$DPG_SOCK" ] || { cat "$DPG_DIR/svc-build.err" >&2; exit 1; }
set +e
node "$AGENT_CLI" --socket "$DPG_SOCK" --token-file "$DPG_TOKEN" --role command \
  --session ses_dpg_build <"$DPG_DIR/build.jsonl" \
  >"$DPG_DIR/build.out" 2>"$DPG_DIR/build.err"
arc=$?
set -e
[ "$arc" -eq 0 ] || {
  echo "test: 168 restore build agent-cli rc=$arc" >&2
  cat "$DPG_DIR/build.out" "$DPG_DIR/build.err" "$DPG_DIR/svc-build.err" >&2 || true
  kill "$SVC_PID" 2>/dev/null || true
  exit 1
}
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 168 restore build service rc=$rc" >&2; cat "$DPG_DIR/svc-build.err" >&2 || true; exit 1; }
[ -s "$DPG_RESTORE" ] || { echo "test: 168 restore file missing" >&2; cat "$DPG_DIR/build.out" >&2 || true; exit 1; }

node - "$DPG_RESTORE" "$DPG_WORK" "$DPG_OUT" <<'NODE'
const fs = require('fs')
const [ file, work, outside ] = process.argv.slice(2)
const r = JSON.parse(fs.readFileSync(file, 'utf8'))
function walk(n, out) {
  if (!n) return out
  if (n.kind === 'pane') out.push(n)
  for (const c of n.children || []) walk(c, out)
  return out
}
const panes = walk(r.layout.root, [])
if (panes.length < 2) throw new Error('expected split restore panes: ' + JSON.stringify(r.layout))
const dirs = r.views.filter(v => v.kind === 'listing' && v.listing)
if (dirs.length < 2) throw new Error('expected two restored Dir views: ' + JSON.stringify(r.views))
let subView = null
let outView = null
for (const v of dirs) {
  if (v.listing.path === work + '/sub') subView = v
  if (v.listing.path === outside) outView = v
}
if (!subView || !outView) throw new Error('expected sub/outside restored Dir views: ' + JSON.stringify(dirs.map(v => v.listing.path)))
subView.listing.path = 'sub'
subView.title = 'Dir sub'
outView.title = 'Dir ' + outside
let subPane = null
for (const p of panes) {
  if (p.view === subView.id) subPane = p
}
if (!subPane) throw new Error('no pane showing restored sub view: ' + JSON.stringify(panes))
r.layout.active_pane = subPane.id
r.layout.focus = outView.id
if (r.layout.tabs && r.layout.tabs[r.layout.active_tab_index || 0]) {
  const tab = r.layout.tabs[r.layout.active_tab_index || 0]
  if (tab.active_pane !== undefined) tab.active_pane = subPane.id
  if (tab.focus !== undefined) tab.focus = outView.id
}
fs.writeFileSync(file, JSON.stringify(r), { mode: 0o600 })
NODE

HOME="$DPG_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$DPG_RUNTIME" \
  --work "$DPG_WORK" --context-id ctx-dir-profile-go-restore --role command \
  --profile-config "$DPG_CFG" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --restore-file "$DPG_RESTORE" \
  >"$DPG_DIR/svc-rest.out" 2>"$DPG_DIR/svc-rest.err" &
SVC_PID=$!
i=0
while [ ! -S "$DPG_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$DPG_DIR/svc-rest.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$DPG_SOCK" ] || { cat "$DPG_DIR/svc-rest.err" >&2; exit 1; }
mkdir -p "$DPG_DIR/rest-steps"
cat >"$DPG_DIR/restore-script.txt" <<SCRIPT
current-dir
key A-g t
current-dir
key C-o
current-dir
key A-g t
current-dir
SCRIPT
set +e
HOME="$DPG_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$DPG_SOCK" --token-file "$DPG_TOKEN" --role edit \
  --work "$DPG_WORK" --profile-config "$DPG_CFG" --exit-after-ready \
  --script "$DPG_DIR/restore-script.txt" --ppm-step-dir "$DPG_DIR/rest-steps" \
  --ppm "$DPG_DIR/rest.ppm" --width 800 --height 400 \
  >"$DPG_DIR/rest.out" 2>"$DPG_DIR/rest.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 168 restored Dir profile-go host rc=$rc" >&2
  cat "$DPG_DIR/rest.out" "$DPG_DIR/rest.err" >&2 || true
  exit 1
}
DPG_REST_OUT="$DPG_DIR/rest.out" DPG_WORK="$DPG_WORK" DPG_TMP="$DPG_TMP" \
DPG_OUT="$DPG_OUT" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const lines = fs.readFileSync(process.env.DPG_REST_OUT, 'utf8').split('\n')
const work = fs.realpathSync(process.env.DPG_WORK)
const tmp = fs.realpathSync(process.env.DPG_TMP)
const outside = fs.realpathSync(process.env.DPG_OUT)
const sub = fs.realpathSync(path.join(work, 'sub'))
function fail(m) { console.error('test: 168 restore ' + m); process.exit(1) }
const dirs = lines.filter(l => l.startsWith('info host_current_dir kind=active '))
if (dirs.length < 4) fail('missing restored current-dir logs: ' + JSON.stringify(dirs))
function rawFrom(l) { const m = l.match(/ current_dir="([^"]*)"/); return m ? m[1] : '' }
function abs(raw) { return raw.startsWith('@') ? raw : fs.realpathSync(path.resolve(work, raw)) }
// 1: restored relative Dir sub active while layout.focus points at the other
// (outside) view; 2: go tmp resolves against active pane, not mismatched focus.
if (abs(rawFrom(dirs[0])) !== sub) fail('restored initial active Dir = ' + abs(rawFrom(dirs[0])) + ' want ' + sub)
if (abs(rawFrom(dirs[1])) !== tmp) fail('restored relative Dir A-g t = ' + abs(rawFrom(dirs[1])) + ' want ' + tmp)
// 3: C-o focuses the other restored absolute outside Dir; 4: go tmp from it.
if (abs(rawFrom(dirs[2])) !== outside) fail('restored split outside Dir = ' + abs(rawFrom(dirs[2])) + ' want ' + outside)
if (abs(rawFrom(dirs[3])) !== tmp) fail('restored absolute Dir A-g t = ' + abs(rawFrom(dirs[3])) + ' want ' + tmp)
if (lines.filter(l => /^info host_profile_command name="go tmp" kind=go action=open-dir target="[^"]+" ok=1$/.test(l)).length < 2)
  fail('restored Dir A-g t host_profile_command ok=1 missing')
if (lines.filter(l => /^info window_request .* op=open-dir .*fields="path":"[^"]+","replace":true/.test(l)).length < 2)
  fail('restored Dir A-g t open-dir replace missing')
if (lines.some(l => /name="go tmp".*ok=0/.test(l))) fail('restored go tmp failed')
console.log('  restored relative/absolute Dir + mismatched focus profile-go PASS')
NODE
check_ppm_ink "$DPG_DIR/rest.ppm" 800 400 100

# Stop restored service and verify cleanup/token non-leak.
cat >"$DPG_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$DPG_SOCK" --token-file "$DPG_TOKEN" --role command \
  --session ses_dpg_quit <"$DPG_DIR/quit.jsonl" \
  >"$DPG_DIR/quit.out" 2>"$DPG_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 168 restored service quit rc=$rc" >&2; cat "$DPG_DIR/svc-rest.err" >&2 || true; exit 1; }
if [ -n "${DPG_TOKEN_VALUE:-}" ] && \
   grep -Fq "$DPG_TOKEN_VALUE" "$DPG_DIR"/*.out "$DPG_DIR"/*.err "$DPG_DIR"/run.ppm "$DPG_DIR"/rest.ppm 2>/dev/null; then
  echo "test: 168 capability token leaked" >&2
  exit 1
fi
if grep -Fq "$DPG_SECRET" "$DPG_DIR"/*.out "$DPG_DIR"/*.err "$DPG_DIR"/run.ppm "$DPG_DIR"/rest.ppm 2>/dev/null; then
  echo "test: 168 secret leaked" >&2
  exit 1
fi
echo "test: PASS Dir profile-go matrix + restored Dir/focus + explicit failure"
